package inspection

import (
	"context"
	"slices"

	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
)

// InspectionBindings merges shared bindings for the available resources.
func InspectionBindings(apps []RunApplication, resources []string) engine.BindingOptions {
	selected := make(map[string]bool, len(resources))
	for _, id := range resources {
		selected[id] = true
	}
	options := engine.BindingOptions{}
	for _, app := range apps {
		runtime := map[string]string{application.RuntimeHost: "Host", application.RuntimeDocker: "Docker", application.RuntimeKubernetes: "Kubernetes"}[app.RuntimeKind]
		name := app.ProjectName + " / " + app.Name
		if runtime != "" {
			name += " (" + runtime + ")"
		}
		for _, b := range app.Bindings {
			if selected[b.ResourceID] {
				options.Add(b.ResourceID, b.Locator, name)
			}
		}
	}
	return options
}

type runSnapshot struct {
	DebugTaskID string `json:"debug_task_id,omitempty"`
	Task
	Applications []RunApplication `json:"resolved_applications"`
}

type targetSelection struct {
	resources    []string
	applications []RunApplication
}

func (t targetSelection) empty() bool { return len(t.resources) == 0 && len(t.applications) == 0 }

func (s *store) ResolveTargets(ctx context.Context, task Task) ([]string, error) {
	selection, err := resolveTargets(ctx, s.pool, task)
	return selection.resources, err
}

// One statement fixes membership and locators at the same database snapshot.
// Keep an application even when none of its active links resolve.
func resolveTargets(ctx context.Context, q taskTargetQueryer, task Task) (targetSelection, error) {
	var result targetSelection
	use, restricted := authorization.ResourceUseFilterFromContext(ctx)
	rows, err := q.Query(ctx, activeScheduleScopes+`, selected_scopes AS (
		SELECT id FROM active_scopes WHERE id=ANY($3::text[])
	), owned AS (
		SELECT id, EXISTS (SELECT 1 FROM selected_scopes s WHERE resource_scope_contains(s.id,a.id)) AS selected
		FROM active_scopes a WHERE resource_scope_contains($1,a.id)
	), apps AS (
		SELECT a.id,a.name,a.runtime_kind,p.scope_id,p.name AS project_name
		FROM applications a JOIN projects p ON p.id=a.project_id JOIN owned o ON o.id=p.scope_id
		WHERE a.deleted_at IS NULL AND a.status<>'disabled' AND p.deleted_at IS NULL
		AND (NOT $5 OR p.scope_id=ANY($6::text[]))
		AND (o.selected OR a.id=ANY($4::text[]))
	), links AS (
		SELECT application_id,target_resource_id,true AS instance,runtime_kind AS kind,selector AS locator
		FROM application_instances WHERE status<>'disabled'
		UNION ALL
		SELECT application_id,target_resource_id,false,dependency_kind,binding FROM application_dependencies WHERE status<>'disabled'
	), usable AS (
		SELECT l.* FROM links l JOIN apps a ON a.id=l.application_id
		JOIN resources r ON r.id=l.target_resource_id AND r.deleted_at IS NULL AND r.status<>'disabled'
		WHERE resource_scope_contains(r.scope_id,a.scope_id)
		AND (NOT $5 OR r.scope_id=ANY($6::text[]) OR r.id=ANY($7::text[]))
	)
	SELECT r.id AS resource_id,'' AS app_id,'','','','',false,'',NULL::jsonb
	FROM resources r JOIN owned o ON o.id=r.scope_id
	WHERE r.deleted_at IS NULL AND r.status<>'disabled'
	AND (NOT $5 OR r.scope_id=ANY($6::text[]) OR r.id=ANY($7::text[]))
	AND (o.selected OR r.id=ANY($2::text[]))
	UNION ALL
	SELECT COALESCE(l.target_resource_id,''),a.id,a.name,a.runtime_kind,a.scope_id,a.project_name,
		COALESCE(l.instance,false),COALESCE(l.kind,''),l.locator
	FROM apps a LEFT JOIN usable l ON l.application_id=a.id
	ORDER BY app_id,resource_id,7,8,9`, task.ScopeID, task.TargetResourceIDs, task.TargetScopeIDs, task.TargetApplicationIDs, restricted, use.ScopeIDs, use.ResourceIDs)
	if err != nil {
		return result, mapError(err)
	}
	defer rows.Close()
	result.applications = []RunApplication{}
	seen := map[string]bool{}
	for rows.Next() {
		var app RunApplication
		var id, kind string
		var instance bool
		var locator map[string]any
		if err := rows.Scan(&id, &app.ID, &app.Name, &app.RuntimeKind, &app.ProjectScopeID, &app.ProjectName, &instance, &kind, &locator); err != nil {
			return result, err
		}
		if id != "" && !seen[id] {
			seen[id] = true
			result.resources = append(result.resources, id)
		}
		if app.ID == "" {
			continue
		}
		n := len(result.applications)
		if n == 0 || result.applications[n-1].ID != app.ID {
			result.applications = append(result.applications, app)
		}
		if id != "" {
			current := &result.applications[len(result.applications)-1]
			current.Bindings = append(current.Bindings, RunBinding{ResourceID: id, Locator: application.InspectionLocator(instance, kind, locator)})
		}
	}
	slices.Sort(result.resources)
	return result, rows.Err()
}
