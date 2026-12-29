package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
)

type store struct{ pool *pgxpool.Pool }

var _ Store = (*store)(nil)

func NewStore(pool *pgxpool.Pool) Store { return &store{pool: pool} }

const appSelect = `SELECT a.id::text, a.project_id::text, p.scope_id::text,
       a.name, a.description,
       CASE
         WHEN a.status = 'disabled' THEN 'disabled'
         WHEN NOT EXISTS (SELECT 1 FROM application_instances missing_instance WHERE missing_instance.application_id = a.id) THEN 'unknown'
         WHEN EXISTS (SELECT 1 FROM application_instances unhealthy_instance WHERE unhealthy_instance.application_id = a.id AND unhealthy_instance.status NOT IN ('active', 'healthy', 'normal', 'up')) THEN 'warning'
         ELSE 'active'
	       END, a.runtime_kind,
	       a.external_uid, a.labels, a.critical,
	       a.technical_owner_ids, a.operations_owner_ids, a.created_at, a.updated_at,COALESCE(a.created_by,''),COALESCE(a.updated_by,'')
` + appFrom

const appFrom = ` FROM applications a
  JOIN projects p ON p.id = a.project_id
  JOIN scopes s ON s.id = p.scope_id
 WHERE a.deleted_at IS NULL AND p.deleted_at IS NULL AND s.deleted_at IS NULL`

type rowScanner interface{ Scan(...any) error }

func scanApp(row rowScanner) (Application, error) {
	var item Application
	var labels []byte
	if err := row.Scan(&item.ID, &item.ProjectID, &item.ProjectScopeID, &item.Name,
		&item.Description, &item.Status, &item.RuntimeKind, &item.ExternalUID,
		&labels, &item.Critical,
		&item.TechnicalOwnerIDs, &item.OperationsOwnerIDs, &item.CreatedAt, &item.UpdatedAt, &item.CreatedBy, &item.UpdatedBy); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Application{}, ErrNotFound
		}
		return Application{}, fmt.Errorf("scan application: %w", err)
	}
	if err := json.Unmarshal(labels, &item.Labels); err != nil {
		return Application{}, fmt.Errorf("decode application labels: %w", err)
	}
	if item.Labels == nil {
		item.Labels = map[string]string{}
	}
	return item, nil
}

func visibleApplications(query string, args []any, ctx context.Context) (string, []any) {
	filter, restricted := authorization.ScopeFilterFromContext(ctx)
	if !restricted {
		return query, args
	}
	if len(filter.ScopeIDs) == 0 {
		return query + " AND FALSE", args
	}
	position := strconv.Itoa(len(args) + 1)
	return query + " AND p.scope_id = ANY($" + position + ")", append(args, filter.ScopeIDs)
}

func (s *store) projectExists(ctx context.Context, projectID string) error {
	query, args := visibleApplications(`SELECT 1 FROM projects p JOIN scopes s ON s.id = p.scope_id WHERE p.id = $1::text AND p.deleted_at IS NULL AND s.deleted_at IS NULL`, []any{projectID}, ctx)
	var exists int
	if err := s.pool.QueryRow(ctx, query, args...).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return mapStoreError(err)
	}
	return nil
}

func (s *store) Create(ctx context.Context, input CreateInput) (Application, error) {
	applications, err := s.CreateMany(ctx, []CreateInput{input})
	if err != nil {
		return Application{}, err
	}
	return applications[0], nil
}

func (s *store) CreateMany(ctx context.Context, inputs []CreateInput) ([]Application, error) {
	if len(inputs) == 0 {
		return nil, ErrInvalid
	}
	projectID := inputs[0].ProjectID
	for _, input := range inputs {
		if input.ProjectID != projectID {
			return nil, ErrInvalid
		}
	}
	if err := s.projectExists(ctx, projectID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin create applications: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	ids := make([]string, 0, len(inputs))
	for _, input := range inputs {
		if err := ValidateResourceBindings(ctx, tx, projectID, input.Instances, input.Dependencies); err != nil {
			return nil, err
		}
		if err := validateActiveUsers(ctx, tx, input.TechnicalOwnerIDs, input.OperationsOwnerIDs); err != nil {
			return nil, err
		}
		labels, err := json.Marshal(normalizeLabels(input.Labels))
		if err != nil {
			return nil, fmt.Errorf("encode application labels: %w", err)
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO applications(project_id,name,id,description,runtime_kind,external_uid,labels,critical,technical_owner_ids,operations_owner_ids,created_by,updated_by)
VALUES($1::text,$2,$3,$4,$5,$6,$7,$8,$9::text[],$10::text[],NULLIF($11,'')::text,NULLIF($11,'')::text) RETURNING id::text`, input.ProjectID, input.Name, input.ID,
			input.Description, input.RuntimeKind, input.ExternalUID, labels, input.Critical, input.TechnicalOwnerIDs, input.OperationsOwnerIDs, authorization.ActorID(ctx)).Scan(&id); err != nil {
			return nil, mapStoreError(err)
		}
		if err := insertInstances(ctx, tx, id, input.Instances); err != nil {
			return nil, err
		}
		if err := insertDependencies(ctx, tx, id, input.Dependencies); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	for index, input := range inputs {
		if err := insertRelations(ctx, tx, ids[index], input.Relations); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit create applications: %w", err)
	}
	applications := make([]Application, 0, len(ids))
	for _, id := range ids {
		item, err := s.Get(ctx, projectID, id)
		if err != nil {
			return nil, err
		}
		applications = append(applications, item)
	}
	return applications, nil
}

func (s *store) Get(ctx context.Context, projectID, applicationID string) (Application, error) {
	args := []any{applicationID}
	query := appSelect + ` AND a.id=$1::text`
	if strings.TrimSpace(projectID) != "" {
		args = append(args, projectID)
		query += ` AND a.project_id=$2::text`
	}
	query, args = visibleApplications(query, args, ctx)
	item, err := scanApp(s.pool.QueryRow(ctx, query, args...))
	if err != nil {
		return Application{}, err
	}
	item.Instances, err = s.listInstances(ctx, item.ID)
	if err != nil {
		return Application{}, err
	}
	item.Dependencies, err = s.listDependencies(ctx, item.ID)
	if err != nil {
		return Application{}, err
	}
	item.Relations, err = s.listRelations(ctx, item.ID)
	if err != nil {
		return Application{}, err
	}
	return item, nil
}

func (s *store) ListPage(ctx context.Context, projectID string, page, size int) ([]Application, int64, error) {
	query, args := visibleApplications("SELECT count(*)"+appFrom+` AND a.project_id=$1::text`, []any{projectID}, ctx)
	var total int64
	if err := s.pool.QueryRow(ctx, query, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count applications: %w", err)
	}
	if int64((page-1)*size) >= total {
		return []Application{}, total, nil
	}
	items, err := s.projectApplications(ctx, projectID, size, (page-1)*size)
	return items, total, err
}

// Topology needs all nodes, while the directory hydrates only one page.
func (s *store) projectApplications(ctx context.Context, projectID string, limit, offset int) ([]Application, error) {
	query, args := visibleApplications(appSelect+` AND a.project_id=$1::text`, []any{projectID}, ctx)
	query += ` ORDER BY a.name, a.id`
	if limit > 0 {
		query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
		args = append(args, limit, offset)
	}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list applications: %w", err)
	}
	defer rows.Close()
	items := make([]Application, 0)
	for rows.Next() {
		item, err := scanApp(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s.attachApplicationDetails(ctx, items, true)
}

// DiagnosticCandidates intentionally has a scope-oriented contract. A user
// may start a diagnosis without organization:read, so its caller supplies the
// diagnosis:start authorization filter through ctx.
func (s *store) DiagnosticCandidates(ctx context.Context, scopeID string) ([]Application, error) {
	query, args := visibleApplications(appSelect+` AND resource_scope_contains($1::text, p.scope_id)`, []any{scopeID}, ctx)
	query += ` ORDER BY a.name, a.id`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list diagnosis application candidates: %w", err)
	}
	defer rows.Close()
	items := make([]Application, 0)
	for rows.Next() {
		item, err := scanApp(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s.attachApplicationDetails(ctx, items, false)
}

func (s *store) attachApplicationDetails(ctx context.Context, items []Application, includeRelations bool) ([]Application, error) {
	if len(items) == 0 {
		return items, nil
	}
	ids := applicationIDs(items)
	instances, err := s.listInstancesMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	dependencies, err := s.listDependenciesMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	var relations map[string][]Relation
	if includeRelations {
		relations, err = s.listRelationsMany(ctx, ids)
		if err != nil {
			return nil, err
		}
	}
	for index := range items {
		items[index].Instances = instances[items[index].ID]
		items[index].Dependencies = dependencies[items[index].ID]
		if includeRelations {
			items[index].Relations = relations[items[index].ID]
		}
	}
	return items, nil
}

func (s *store) listTopologyApplications(ctx context.Context, projectID string) ([]Application, error) {
	query, args := visibleApplications(appSelect+` AND a.project_id=$1::text`, []any{projectID}, ctx)
	query += ` ORDER BY a.name, a.id`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list topology applications: %w", err)
	}
	defer rows.Close()
	items := make([]Application, 0)
	for rows.Next() {
		item, err := scanApp(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s.attachApplicationDetails(ctx, items, true)
}

func applicationIDs(items []Application) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

func (s *store) diagnosticScopeType(ctx context.Context, scopeID string) (string, error) {
	var scopeType string
	if err := s.pool.QueryRow(ctx, `SELECT scope_type FROM scopes WHERE id=$1::text AND deleted_at IS NULL`, scopeID).Scan(&scopeType); err != nil {
		return "", mapStoreError(err)
	}
	return scopeType, nil
}

func diagnosticScopePageBounds(offset, limit int) (int, int) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	return max(offset, 0), limit
}

func (p *DiagnosticScopePage[T]) setNextOffset() {
	next := p.Offset + len(p.Items)
	if next < p.Total {
		p.NextOffset = &next
	}
}

func (s *store) DiagnosticScopeTeams(ctx context.Context, scopeID string, offset, limit int) (DiagnosticScopePage[DiagnosticScopeTeam], error) {
	offset, limit = diagnosticScopePageBounds(offset, limit)
	page := DiagnosticScopePage[DiagnosticScopeTeam]{Items: []DiagnosticScopeTeam{}, Offset: offset, Limit: limit}
	scopeType, err := s.diagnosticScopeType(ctx, scopeID)
	if err != nil {
		return DiagnosticScopePage[DiagnosticScopeTeam]{}, err
	}
	query := `SELECT team.name, team_scope.status, count(DISTINCT project.id)::int, count(*) OVER()::int
  FROM teams team
  JOIN scopes team_scope ON team_scope.id=team.scope_id AND team_scope.deleted_at IS NULL
  LEFT JOIN projects project ON project.team_id=team.id AND project.deleted_at IS NULL
 WHERE team.deleted_at IS NULL
   AND (($2='platform' AND team_scope.parent_scope_id=$1::text) OR ($2='team' AND team_scope.id=$1::text))`
	args := []any{scopeID, scopeType}
	if filter, restricted := authorization.ScopeFilterFromContext(ctx); restricted {
		if len(filter.ScopeIDs) == 0 {
			return page, nil
		}
		query += fmt.Sprintf(" AND team_scope.id = ANY($%d::text[])", len(args)+1)
		args = append(args, filter.ScopeIDs)
	}
	query += ` GROUP BY team.id, team.name, team_scope.status ORDER BY team.name, team.id`
	query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return DiagnosticScopePage[DiagnosticScopeTeam]{}, fmt.Errorf("list diagnostic scope teams: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item DiagnosticScopeTeam
		if err := rows.Scan(&item.Name, &item.Status, &item.ProjectCount, &page.Total); err != nil {
			return DiagnosticScopePage[DiagnosticScopeTeam]{}, fmt.Errorf("scan diagnostic scope team: %w", err)
		}
		page.Items = append(page.Items, item)
	}
	page.setNextOffset()
	return page, rows.Err()
}

func (s *store) DiagnosticScopeProjects(ctx context.Context, scopeID, teamName string, offset, limit int) (DiagnosticScopePage[DiagnosticScopeProject], error) {
	offset, limit = diagnosticScopePageBounds(offset, limit)
	page := DiagnosticScopePage[DiagnosticScopeProject]{Items: []DiagnosticScopeProject{}, Offset: offset, Limit: limit}
	query := `SELECT team.name, project.name, project.id, project_scope.status, count(application.id)::int, count(*) OVER()::int
  FROM projects project
  JOIN teams team ON team.id=project.team_id AND team.deleted_at IS NULL
  JOIN scopes project_scope ON project_scope.id=project.scope_id AND project_scope.deleted_at IS NULL
  LEFT JOIN applications application ON application.project_id=project.id AND application.deleted_at IS NULL
 WHERE project.deleted_at IS NULL
   AND resource_scope_contains($1::text, project.scope_id)
   AND ($2='' OR team.name=$2)`
	args := []any{scopeID, teamName}
	if filter, restricted := authorization.ScopeFilterFromContext(ctx); restricted {
		if len(filter.ScopeIDs) == 0 {
			return page, nil
		}
		query += fmt.Sprintf(" AND project.scope_id = ANY($%d::text[])", len(args)+1)
		args = append(args, filter.ScopeIDs)
	}
	query += ` GROUP BY team.id,team.name,project.id,project.name,project_scope.status ORDER BY team.name,project.name,project.id`
	query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return DiagnosticScopePage[DiagnosticScopeProject]{}, fmt.Errorf("list diagnostic scope projects: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item DiagnosticScopeProject
		if err := rows.Scan(&item.TeamName, &item.Name, &item.ID, &item.Status, &item.ApplicationCount, &page.Total); err != nil {
			return DiagnosticScopePage[DiagnosticScopeProject]{}, fmt.Errorf("scan diagnostic scope project: %w", err)
		}
		page.Items = append(page.Items, item)
	}
	page.setNextOffset()
	return page, rows.Err()
}

func (s *store) DiagnosticScopeContext(ctx context.Context, scopeID string) (DiagnosticScopeContext, error) {
	var item DiagnosticScopeContext
	err := s.pool.QueryRow(ctx, `SELECT current_scope.scope_type, COALESCE(team.name, project_team.name, ''),
	       COALESCE(project.id::text, ''), COALESCE(project.name, '')
  FROM scopes current_scope
  LEFT JOIN teams team ON team.scope_id=current_scope.id AND team.deleted_at IS NULL
  LEFT JOIN projects project ON project.scope_id=current_scope.id AND project.deleted_at IS NULL
  LEFT JOIN teams project_team ON project_team.id=project.team_id AND project_team.deleted_at IS NULL
 WHERE current_scope.id=$1::text AND current_scope.deleted_at IS NULL`, scopeID).
		Scan(&item.ScopeType, &item.TeamName, &item.ProjectID, &item.ProjectName)
	if err != nil {
		return DiagnosticScopeContext{}, fmt.Errorf("get diagnostic scope context: %w", err)
	}
	return item, nil
}

func (s *store) DiagnosticScopeApplications(ctx context.Context, scopeID, teamName, projectName, projectID string, offset, limit int) (DiagnosticScopePage[DiagnosticScopeApplication], error) {
	offset, limit = diagnosticScopePageBounds(offset, limit)
	query := `SELECT team.name, project.id, project.name, application.id, application.name, application.runtime_kind, application.status,
       application.critical, count(instance.id)::int, count(*) OVER()::int
  FROM applications application
  JOIN projects project ON project.id=application.project_id AND project.deleted_at IS NULL
  JOIN teams team ON team.id=project.team_id AND team.deleted_at IS NULL
  LEFT JOIN application_instances instance ON instance.application_id=application.id
 WHERE application.deleted_at IS NULL
   AND resource_scope_contains($1::text, project.scope_id)
   AND ($2='' OR team.name=$2)
   AND ($3='' OR project.name=$3)
   AND ($4='' OR project.id=$4)
 GROUP BY team.id,team.name,project.id,project.name,application.id,application.name,application.runtime_kind,application.status,application.critical
 ORDER BY application.name,application.id
 LIMIT $5 OFFSET $6`
	args := []any{scopeID, teamName, projectName, projectID, limit, offset}
	if filter, restricted := authorization.ScopeFilterFromContext(ctx); restricted {
		if len(filter.ScopeIDs) == 0 {
			return DiagnosticScopePage[DiagnosticScopeApplication]{Items: []DiagnosticScopeApplication{}, Offset: offset, Limit: limit}, nil
		}
		query = strings.Replace(query, "   AND ($4='' OR project.id=$4)", "   AND ($4='' OR project.id=$4)\n   AND project.scope_id = ANY($7::text[])", 1)
		args = append(args, filter.ScopeIDs)
	}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return DiagnosticScopePage[DiagnosticScopeApplication]{}, fmt.Errorf("list diagnostic scope applications: %w", err)
	}
	defer rows.Close()
	page := DiagnosticScopePage[DiagnosticScopeApplication]{Items: make([]DiagnosticScopeApplication, 0, limit), Offset: offset, Limit: limit}
	for rows.Next() {
		var item DiagnosticScopeApplication
		var total int
		var instanceCount int
		if err := rows.Scan(&item.TeamName, &item.ProjectID, &item.ProjectName, &item.ID, &item.Name, &item.RuntimeKind, &item.Status, &item.Critical, &instanceCount, &total); err != nil {
			return DiagnosticScopePage[DiagnosticScopeApplication]{}, fmt.Errorf("scan diagnostic scope application: %w", err)
		}
		item.InstanceCount = instanceCount
		page.Items = append(page.Items, item)
		page.Total = total
	}
	page.setNextOffset()
	return page, rows.Err()
}

func (s *store) DiagnosticApplicationContextByLocator(ctx context.Context, scopeID, name, id string) (DiagnosticContext, error) {
	name = strings.TrimSpace(name)
	id = strings.TrimSpace(id)
	if name == "" && id == "" {
		return DiagnosticContext{}, ErrInvalid
	}
	query := `SELECT application.id::text, project.scope_id::text
  FROM applications application
  JOIN projects project ON project.id=application.project_id AND project.deleted_at IS NULL
 WHERE application.deleted_at IS NULL
   AND resource_scope_contains($1::text, project.scope_id)
   AND (($2<>'' AND application.name=$2) OR ($3<>'' AND application.id=$3))`
	args := []any{scopeID, name, id}
	if filter, restricted := authorization.ScopeFilterFromContext(ctx); restricted {
		if len(filter.ScopeIDs) == 0 {
			return DiagnosticContext{}, ErrNotFound
		}
		query += fmt.Sprintf(" AND project.scope_id = ANY($%d::text[])", len(args)+1)
		args = append(args, filter.ScopeIDs)
	}
	query += ` ORDER BY application.name, application.id LIMIT 2`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return DiagnosticContext{}, fmt.Errorf("resolve diagnostic application: %w", err)
	}
	defer rows.Close()
	var applicationID, applicationScopeID string
	count := 0
	for rows.Next() {
		count++
		if count == 1 {
			if err := rows.Scan(&applicationID, &applicationScopeID); err != nil {
				return DiagnosticContext{}, err
			}
		} else {
			var ignoredID, ignoredScope string
			if err := rows.Scan(&ignoredID, &ignoredScope); err != nil {
				return DiagnosticContext{}, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return DiagnosticContext{}, err
	}
	if count == 0 {
		return DiagnosticContext{}, ErrNotFound
	}
	if count > 1 {
		return DiagnosticContext{}, fmt.Errorf("application locator is ambiguous")
	}
	items, err := s.DiagnosticContexts(ctx, []string{applicationID})
	if err != nil {
		return DiagnosticContext{}, err
	}
	if items[0].Project.ScopeID != applicationScopeID {
		return DiagnosticContext{}, ErrNotFound
	}
	return items[0], nil
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *store) Update(ctx context.Context, projectID, applicationID string, input UpdateInput) (Application, error) {
	current, err := s.Get(ctx, projectID, applicationID)
	if err != nil {
		return Application{}, err
	}
	if input.Name != nil {
		current.Name = *input.Name
	}
	if input.Description != nil {
		current.Description = *input.Description
	}
	if input.Status != nil {
		current.Status = *input.Status
	}
	if input.RuntimeKind != nil {
		current.RuntimeKind = *input.RuntimeKind
	}
	if input.ExternalUID != nil {
		current.ExternalUID = *input.ExternalUID
	}
	if input.Labels != nil {
		current.Labels = normalizeLabels(*input.Labels)
	}
	if input.Critical != nil {
		current.Critical = *input.Critical
	}
	if input.TechnicalOwnerIDs != nil {
		current.TechnicalOwnerIDs = *input.TechnicalOwnerIDs
	}
	if input.OperationsOwnerIDs != nil {
		current.OperationsOwnerIDs = *input.OperationsOwnerIDs
	}
	if err := validateActiveUsers(ctx, s.pool, current.TechnicalOwnerIDs, current.OperationsOwnerIDs); err != nil {
		return Application{}, err
	}
	labels, err := json.Marshal(normalizeLabels(current.Labels))
	if err != nil {
		return Application{}, fmt.Errorf("encode application labels: %w", err)
	}
	args := []any{applicationID, current.Name, current.Description, current.Status, current.RuntimeKind, current.ExternalUID, labels, current.Critical, current.TechnicalOwnerIDs, current.OperationsOwnerIDs}
	query, args := applicationUpdateQuery(ctx, projectID, args)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Application{}, fmt.Errorf("begin update application: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var updatedID string
	if err := tx.QueryRow(ctx, query, args...).Scan(&updatedID); err != nil {
		return Application{}, mapStoreError(err)
	}
	if input.Instances != nil || input.Dependencies != nil {
		if err := checkResourceBindings(ctx, tx, current.ProjectID, updatedID, input.Instances, input.Dependencies); err != nil {
			return Application{}, err
		}
	}
	if input.Instances != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM application_instances WHERE application_id=$1::text`, updatedID); err != nil {
			return Application{}, fmt.Errorf("replace application instances: %w", err)
		}
		if err := insertInstances(ctx, tx, updatedID, *input.Instances); err != nil {
			return Application{}, err
		}
	}
	if input.Instances != nil || input.RuntimeKind != nil {
		if _, err := tx.Exec(ctx, `UPDATE application_instances SET endpoints='{}',endpoints_pending=true,endpoints_checked_at=NULL WHERE application_id=$1::text`, updatedID); err != nil {
			return Application{}, fmt.Errorf("reset application listener address: %w", err)
		}
	}
	if input.Dependencies != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM application_dependencies WHERE application_id=$1::text`, updatedID); err != nil {
			return Application{}, fmt.Errorf("replace application dependencies: %w", err)
		}
		if err := insertDependencies(ctx, tx, updatedID, *input.Dependencies); err != nil {
			return Application{}, err
		}
	}
	if input.Relations != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM application_relations WHERE application_id=$1::text`, updatedID); err != nil {
			return Application{}, fmt.Errorf("replace application relations: %w", err)
		}
		if err := insertRelations(ctx, tx, updatedID, *input.Relations); err != nil {
			return Application{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Application{}, fmt.Errorf("commit update application: %w", err)
	}
	return s.Get(ctx, projectID, updatedID)
}

func (s *store) SetInstanceEndpoints(ctx context.Context, applicationID string, updatedAt time.Time, instanceAddresses map[string][]string) error {
	for _, addresses := range instanceAddresses {
		sortInstanceEndpoints(addresses)
	}
	encoded, err := json.Marshal(instanceAddresses)
	if err != nil {
		return fmt.Errorf("encode instance listener addresses: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin listener address update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	query := `SELECT a.id FROM applications a, projects p
WHERE a.id=$1::text AND a.project_id=p.id AND a.updated_at=$2 AND a.deleted_at IS NULL AND p.deleted_at IS NULL`
	query, args := visibleApplications(query, []any{applicationID, updatedAt}, ctx)
	var lockedID string
	err = tx.QueryRow(ctx, query+" FOR UPDATE OF a", args...).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock application for endpoint update: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE application_instances i SET endpoints=ARRAY(SELECT jsonb_array_elements_text(entry.value)),endpoints_pending=false
FROM jsonb_each($2::jsonb) entry WHERE i.application_id=$1::text AND i.id::text=entry.key`, applicationID, encoded); err != nil {
		return fmt.Errorf("save instance listener addresses: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE application_instances SET endpoints_pending=false,endpoints_checked_at=now() WHERE application_id=$1::text`, applicationID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func applicationUpdateQuery(ctx context.Context, projectID string, args []any) (string, []any) {
	query := `UPDATE applications a SET name=$2,description=$3,status=$4,runtime_kind=$5,external_uid=$6,labels=$7,critical=$8,technical_owner_ids=$9::text[],operations_owner_ids=$10::text[]`
	if strings.TrimSpace(projectID) != "" {
		args = append(args, projectID)
		query += `,updated_by=NULLIF($12,'')::text,updated_at=now()
FROM projects p
		WHERE a.id=$1::text AND a.project_id=p.id AND a.deleted_at IS NULL AND p.deleted_at IS NULL AND a.project_id=$11::text`
	} else {
		query += `,updated_by=NULLIF($11,'')::text,updated_at=now()
FROM projects p
WHERE a.id=$1::text AND a.project_id=p.id AND a.deleted_at IS NULL AND p.deleted_at IS NULL`
	}
	args = append(args, authorization.ActorID(ctx))
	query, args = visibleApplications(query, args, ctx)
	return query + ` RETURNING a.id`, args
}

type activeUserQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func validateActiveUsers(ctx context.Context, db activeUserQuerier, ownerLists ...[]string) error {
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for _, owners := range ownerLists {
		for _, id := range owners {
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM users WHERE id = ANY($1::text[]) AND status = 'active' AND deleted_at IS NULL`, ids).Scan(&count); err != nil {
		return fmt.Errorf("validate responsible users: %w", err)
	}
	if count != len(ids) {
		return ErrInvalid
	}
	return nil
}

func (s *store) Delete(ctx context.Context, projectID, applicationID string) error {
	// Delete the application graph in one transaction. Instances and dependency
	// rows are application-owned bindings; target resources are never deleted.
	current, err := s.Get(ctx, projectID, applicationID)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete application: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM application_dependencies WHERE application_id=$1::text`, current.ID); err != nil {
		return fmt.Errorf("delete application dependencies: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM application_relations WHERE application_id=$1::text OR target_application_id=$1::text`, current.ID); err != nil {
		return fmt.Errorf("delete application relations: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM application_instances WHERE application_id=$1::text`, current.ID); err != nil {
		return fmt.Errorf("delete application instances: %w", err)
	}
	command, err := tx.Exec(ctx, `UPDATE applications SET deleted_at=now(),status='disabled',updated_at=now() WHERE id=$1::text AND deleted_at IS NULL`, current.ID)
	if err != nil {
		return mapStoreError(err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete application: %w", err)
	}
	return nil
}

func (s *store) CreateInstance(ctx context.Context, projectID, applicationID string, input CreateInstanceInput) (Instance, error) {
	app, err := s.Get(ctx, projectID, applicationID)
	if err != nil {
		return Instance{}, err
	}
	selector, err := json.Marshal(normalizeObject(input.Selector))
	if err != nil {
		return Instance{}, fmt.Errorf("encode application selector: %w", err)
	}
	logs, err := json.Marshal(normalizeObject(input.LogBinding))
	if err != nil {
		return Instance{}, fmt.Errorf("encode application log binding: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Instance{}, fmt.Errorf("begin create application instance: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := ValidateResourceBindings(ctx, tx, app.ProjectID, []CreateInstanceInput{input}, nil); err != nil {
		return Instance{}, err
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO application_instances(application_id,name,runtime_kind,target_resource_id,selector,log_binding,status)
VALUES($1::text,$2,$3,$4::text,$5::jsonb,$6::jsonb,COALESCE(NULLIF($7,''),'active')) RETURNING id::text`, applicationID,
		input.Name, input.RuntimeKind, input.TargetResourceID, selector, logs, input.Status).Scan(&id); err != nil {
		return Instance{}, mapStoreError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE applications SET updated_at=now() WHERE id=$1::text`, applicationID); err != nil {
		return Instance{}, fmt.Errorf("mark application listener address pending: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Instance{}, fmt.Errorf("commit create application instance: %w", err)
	}
	return s.getInstance(ctx, projectID, applicationID, id)
}

func (s *store) getInstance(ctx context.Context, projectID, applicationID, instanceID string) (Instance, error) {
	args := []any{instanceID, applicationID}
	query := `SELECT i.id::text,i.application_id::text,i.name,i.runtime_kind,i.target_resource_id::text,
       r.name,r.kind,i.selector,i.log_binding,i.status,i.endpoints,i.endpoints_pending,i.endpoints_checked_at
  FROM application_instances i
  JOIN applications a ON a.id=i.application_id
  JOIN projects p ON p.id=a.project_id
  JOIN resources r ON r.id=i.target_resource_id
 WHERE i.id=$1::text AND i.application_id=$2::text AND a.deleted_at IS NULL AND p.deleted_at IS NULL AND r.deleted_at IS NULL`
	if strings.TrimSpace(projectID) != "" {
		args = append(args, projectID)
		query += ` AND a.project_id=$3::text`
	}
	query, args = visibleApplications(query, args, ctx)
	query, args = appendResourceScopeVisibility(query, args, ctx, "r")
	var item Instance
	var selector, logs []byte
	if err := s.pool.QueryRow(ctx, query, args...).Scan(&item.ID, &item.ApplicationID, &item.Name, &item.RuntimeKind,
		&item.TargetResourceID, &item.TargetResourceName, &item.TargetResourceKind, &selector, &logs, &item.Status, &item.Endpoints, &item.EndpointsPending, &item.EndpointsCheckedAt); err != nil {
		return Instance{}, mapStoreError(err)
	}
	sortInstanceEndpoints(item.Endpoints)
	if err := json.Unmarshal(selector, &item.Selector); err != nil {
		return Instance{}, fmt.Errorf("decode application selector: %w", err)
	}
	if err := json.Unmarshal(logs, &item.LogBinding); err != nil {
		return Instance{}, fmt.Errorf("decode application log binding: %w", err)
	}
	return item, nil
}

func (s *store) listInstances(ctx context.Context, applicationID string) ([]Instance, error) {
	query, args := appendResourceScopeVisibility(`SELECT i.id::text,i.application_id::text,i.name,i.runtime_kind,i.target_resource_id::text,
       r.name,r.kind,i.selector,i.log_binding,i.status,i.endpoints,i.endpoints_pending,i.endpoints_checked_at
  FROM application_instances i JOIN resources r ON r.id=i.target_resource_id
 WHERE i.application_id=$1::text AND r.deleted_at IS NULL`, []any{applicationID}, ctx, "r")
	query += ` ORDER BY i.name,i.id`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list application instances: %w", err)
	}
	defer rows.Close()
	items := make([]Instance, 0)
	for rows.Next() {
		var item Instance
		var selector, logs []byte
		if err := rows.Scan(&item.ID, &item.ApplicationID, &item.Name, &item.RuntimeKind, &item.TargetResourceID,
			&item.TargetResourceName, &item.TargetResourceKind, &selector, &logs, &item.Status, &item.Endpoints, &item.EndpointsPending, &item.EndpointsCheckedAt); err != nil {
			return nil, fmt.Errorf("scan application instance: %w", err)
		}
		sortInstanceEndpoints(item.Endpoints)
		if err := json.Unmarshal(selector, &item.Selector); err != nil {
			return nil, fmt.Errorf("decode application selector: %w", err)
		}
		if err := json.Unmarshal(logs, &item.LogBinding); err != nil {
			return nil, fmt.Errorf("decode application log binding: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) listInstancesMany(ctx context.Context, applicationIDs []string) (map[string][]Instance, error) {
	result := make(map[string][]Instance, len(applicationIDs))
	query, args := appendResourceScopeVisibility(`SELECT i.id::text,i.application_id::text,i.name,i.runtime_kind,i.target_resource_id::text,
       r.name,r.kind,i.selector,i.log_binding,i.status,i.endpoints,i.endpoints_pending,i.endpoints_checked_at
  FROM application_instances i JOIN resources r ON r.id=i.target_resource_id
	WHERE i.application_id=ANY($1::text[]) AND r.deleted_at IS NULL`, []any{applicationIDs}, ctx, "r")
	query += ` ORDER BY i.application_id,i.name,i.id`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list application instances: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item Instance
		var selector, logs []byte
		if err := rows.Scan(&item.ID, &item.ApplicationID, &item.Name, &item.RuntimeKind, &item.TargetResourceID,
			&item.TargetResourceName, &item.TargetResourceKind, &selector, &logs, &item.Status, &item.Endpoints, &item.EndpointsPending, &item.EndpointsCheckedAt); err != nil {
			return nil, fmt.Errorf("scan application instance: %w", err)
		}
		sortInstanceEndpoints(item.Endpoints)
		if err := json.Unmarshal(selector, &item.Selector); err != nil {
			return nil, fmt.Errorf("decode application selector: %w", err)
		}
		if err := json.Unmarshal(logs, &item.LogBinding); err != nil {
			return nil, fmt.Errorf("decode application log binding: %w", err)
		}
		result[item.ApplicationID] = append(result[item.ApplicationID], item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *store) DeleteInstance(ctx context.Context, projectID, applicationID, instanceID string) error {
	if _, err := s.Get(ctx, projectID, applicationID); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete application instance: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var deletedID string
	if err := tx.QueryRow(ctx, `DELETE FROM application_instances WHERE id=$1::text AND application_id=$2::text RETURNING id::text`, instanceID, applicationID).Scan(&deletedID); err != nil {
		return mapStoreError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE applications SET updated_at=now() WHERE id=$1::text`, applicationID); err != nil {
		return fmt.Errorf("reset application listener address: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete application instance: %w", err)
	}
	return nil
}

func (s *store) listDependencies(ctx context.Context, applicationID string) ([]Dependency, error) {
	query, args := appendResourceScopeVisibility(`SELECT d.id::text,d.application_id::text,d.target_resource_id::text,r.name,r.kind,
       d.dependency_kind,d.binding,d.status,d.direction
  FROM application_dependencies d JOIN resources r ON r.id=d.target_resource_id
	WHERE d.application_id=$1::text AND r.deleted_at IS NULL`, []any{applicationID}, ctx, "r")
	query += ` ORDER BY d.dependency_kind,r.name,d.id`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list application dependencies: %w", err)
	}
	defer rows.Close()
	items := make([]Dependency, 0)
	for rows.Next() {
		var item Dependency
		var binding []byte
		if err := rows.Scan(&item.ID, &item.ApplicationID, &item.TargetResourceID, &item.TargetResourceName,
			&item.TargetResourceKind, &item.DependencyKind, &binding, &item.Status, &item.Direction); err != nil {
			return nil, fmt.Errorf("scan application dependency: %w", err)
		}
		if err := json.Unmarshal(binding, &item.Binding); err != nil {
			return nil, fmt.Errorf("decode application binding: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) listDependenciesMany(ctx context.Context, applicationIDs []string) (map[string][]Dependency, error) {
	result := make(map[string][]Dependency, len(applicationIDs))
	query, args := appendResourceScopeVisibility(`SELECT d.id::text,d.application_id::text,d.target_resource_id::text,r.name,r.kind,
       d.dependency_kind,d.binding,d.status,d.direction
  FROM application_dependencies d JOIN resources r ON r.id=d.target_resource_id
	WHERE d.application_id=ANY($1::text[]) AND r.deleted_at IS NULL`, []any{applicationIDs}, ctx, "r")
	query += ` ORDER BY d.application_id,d.dependency_kind,r.name,d.id`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list application dependencies: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item Dependency
		var binding []byte
		if err := rows.Scan(&item.ID, &item.ApplicationID, &item.TargetResourceID, &item.TargetResourceName,
			&item.TargetResourceKind, &item.DependencyKind, &binding, &item.Status, &item.Direction); err != nil {
			return nil, fmt.Errorf("scan application dependency: %w", err)
		}
		if err := json.Unmarshal(binding, &item.Binding); err != nil {
			return nil, fmt.Errorf("decode application binding: %w", err)
		}
		result[item.ApplicationID] = append(result[item.ApplicationID], item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// GetMetadataMany preserves selection order and fails closed if any application is no longer visible.
func (s *store) GetMetadataMany(ctx context.Context, ids []string) ([]Application, error) {
	if len(ids) == 0 {
		return []Application{}, nil
	}
	query, args := visibleApplications(appSelect+" AND a.id=ANY($1::text[])", []any{ids}, ctx)
	query += " ORDER BY array_position($1,a.id)"
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read selected applications: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Application, error) { return scanApp(row) })
	if err != nil {
		return nil, err
	}
	if len(items) != len(ids) {
		return nil, ErrNotFound
	}
	return items, nil
}

func (s *store) DiagnosticContexts(ctx context.Context, ids []string) ([]DiagnosticContext, error) {
	if len(ids) == 0 {
		return []DiagnosticContext{}, nil
	}
	items, err := s.GetMetadataMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	items, err = s.attachApplicationDetails(ctx, items, false)
	if err != nil {
		return nil, err
	}

	query, args := visibleApplications("SELECT DISTINCT p.id,p.scope_id,p.name,p.description,p.labels"+appFrom+" AND a.id=ANY($1::text[])", []any{ids}, ctx)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read diagnostic projects: %w", err)
	}
	projects, err := pgx.CollectRows(rows, pgx.RowToStructByPos[DiagnosticProject])
	if err != nil {
		return nil, err
	}
	byID := make(map[string]DiagnosticProject, len(projects))
	for _, project := range projects {
		byID[project.ID] = project
	}

	resources, err := s.diagnosticResources(ctx, ids)
	if err != nil {
		return nil, err
	}
	contexts := make([]DiagnosticContext, len(items))
	for i, item := range items {
		project, ok := byID[item.ProjectID]
		if !ok || project.ScopeID != item.ProjectScopeID {
			return nil, ErrNotFound
		}
		contexts[i] = diagnosticContext(item, project, resources[item.ID])
	}
	if err := s.attachDiagnosticReferences(ctx, contexts, ids); err != nil {
		return nil, err
	}
	return contexts, nil
}

func diagnosticContext(item Application, project DiagnosticProject, allowedResources map[string]diagnosticResourceMetadata) DiagnosticContext {
	resources := make([]DiagnosticResource, 0, len(item.Instances)+len(item.Dependencies))
	for _, instance := range item.Instances {
		resource, ok := allowedResources[instance.TargetResourceID]
		if !ok {
			continue
		}
		resources = append(resources, DiagnosticResource{
			ID: instance.TargetResourceID, Type: diagnosticResourceType(resource.Kind, resource.SchemaName), Name: resource.Name, Kind: resource.Kind,
			Domain: diagnosticResourceDomain(resource.Kind), Tags: diagnosticResourceTags(resource.Kind, resource.SchemaName),
			Relation: "runtime", RuntimeKind: instance.RuntimeKind, Status: instance.Status,
			Binding: sanitizeInstanceSelector(instance.RuntimeKind, instance.Selector), LogBinding: sanitizeInstanceLogBinding(instance.LogBinding),
		})
	}
	for _, dependency := range item.Dependencies {
		resource, ok := allowedResources[dependency.TargetResourceID]
		if !ok {
			continue
		}
		resources = append(resources, DiagnosticResource{
			ID: dependency.TargetResourceID, Type: diagnosticResourceType(resource.Kind, resource.SchemaName), Name: resource.Name, Kind: resource.Kind,
			Domain: diagnosticResourceDomain(resource.Kind), Tags: diagnosticResourceTags(resource.Kind, resource.SchemaName),
			Relation: "association", Status: dependency.Status, Binding: sanitizeBinding(dependency.DependencyKind, dependency.Binding),
		})
	}
	return DiagnosticContext{
		Application: DiagnosticApplication{
			ID: item.ID, ProjectID: item.ProjectID, Name: item.Name,
			Description: item.Description, RuntimeKind: item.RuntimeKind, Status: item.Status,
			Critical: item.Critical, Labels: cloneLabels(item.Labels),
			Instances: diagnosticInstances(item.Instances, allowedResources), ResourceDependencies: diagnosticDependencies(item.Dependencies, allowedResources),
		},
		Project: project, Resources: resources, Dependencies: []DiagnosticApplicationReference{}, Dependents: []DiagnosticApplicationReference{},
	}
}

func diagnosticInstances(items []Instance, allowed map[string]diagnosticResourceMetadata) []DiagnosticInstance {
	result := make([]DiagnosticInstance, 0, len(items))
	for _, item := range items {
		if _, ok := allowed[item.TargetResourceID]; !ok {
			continue
		}
		result = append(result, DiagnosticInstance{
			Endpoints: item.Endpoints, EndpointsPending: item.EndpointsPending,
			ID: item.ID, Type: diagnosticResourceType(allowed[item.TargetResourceID].Kind, allowed[item.TargetResourceID].SchemaName), Name: item.Name, RuntimeKind: item.RuntimeKind, TargetResourceID: item.TargetResourceID,
			TargetResourceName: item.TargetResourceName, TargetResourceKind: item.TargetResourceKind,
			TargetResourceDomain: diagnosticResourceDomain(allowed[item.TargetResourceID].Kind), TargetResourceTags: diagnosticResourceTags(allowed[item.TargetResourceID].Kind, allowed[item.TargetResourceID].SchemaName),
			Selector: sanitizeInstanceSelector(item.RuntimeKind, item.Selector), LogBinding: sanitizeInstanceLogBinding(item.LogBinding), Status: item.Status,
		})
	}
	return result
}

func diagnosticDependencies(items []Dependency, allowed map[string]diagnosticResourceMetadata) []DiagnosticDependency {
	result := make([]DiagnosticDependency, 0, len(items))
	for _, item := range items {
		if _, ok := allowed[item.TargetResourceID]; !ok {
			continue
		}
		result = append(result, DiagnosticDependency{
			ID: item.ID, Type: diagnosticResourceType(allowed[item.TargetResourceID].Kind, allowed[item.TargetResourceID].SchemaName), TargetResourceID: item.TargetResourceID, TargetResourceName: item.TargetResourceName,
			TargetResourceKind: item.TargetResourceKind, TargetResourceDomain: diagnosticResourceDomain(allowed[item.TargetResourceID].Kind), TargetResourceTags: diagnosticResourceTags(allowed[item.TargetResourceID].Kind, allowed[item.TargetResourceID].SchemaName), DependencyKind: item.DependencyKind,
			Binding: sanitizeBinding(item.DependencyKind, item.Binding), Direction: item.Direction, Status: item.Status,
		})
	}
	return result
}

type diagnosticResourceMetadata struct {
	Name       string
	Kind       string
	SchemaName string
}

func (s *store) diagnosticResources(ctx context.Context, ids []string) (map[string]map[string]diagnosticResourceMetadata, error) {
	query, args := appendResourceScopeVisibility(`SELECT link.application_id,r.id,r.name,r.kind,COALESCE(NULLIF(rs.name,''),r.kind)
 FROM (
 SELECT application_id,target_resource_id FROM application_instances WHERE application_id=ANY($1::text[])
 UNION
 SELECT application_id,target_resource_id FROM application_dependencies WHERE application_id=ANY($1::text[])
 ) link
 JOIN applications a ON a.id=link.application_id
 JOIN projects p ON p.id=a.project_id
 JOIN resources r ON r.id=link.target_resource_id
 LEFT JOIN resource_schemas rs ON rs.kind=r.kind AND rs.version=r.schema_version
 WHERE r.deleted_at IS NULL AND resource_scope_contains(r.scope_id,p.scope_id)`, []any{ids}, ctx, "r")
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list diagnostic application resources: %w", err)
	}
	defer rows.Close()
	result := make(map[string]map[string]diagnosticResourceMetadata, len(ids))
	for rows.Next() {
		var appID, id string
		var metadata diagnosticResourceMetadata
		if err := rows.Scan(&appID, &id, &metadata.Name, &metadata.Kind, &metadata.SchemaName); err != nil {
			return nil, err
		}
		if result[appID] == nil {
			result[appID] = make(map[string]diagnosticResourceMetadata)
		}
		result[appID][id] = metadata
	}
	return result, rows.Err()
}

func (s *store) attachDiagnosticReferences(ctx context.Context, contexts []DiagnosticContext, ids []string) error {
	query, args := appendApplicationScopeFilter(`WITH links AS (
 SELECT application_id AS owner,target_application_id AS related,status,direction <> 'forward' AS incoming,direction <> 'reverse' AS outgoing
 FROM application_relations WHERE application_id=ANY($1::text[])
 UNION ALL
 SELECT target_application_id,application_id,status,direction <> 'reverse',direction <> 'forward'
 FROM application_relations WHERE target_application_id=ANY($1::text[])
 )
 SELECT links.owner,links.incoming,links.outgoing,a.id,a.project_id,p.name,a.name,a.description,a.runtime_kind,a.status,links.status
 FROM links JOIN applications a ON a.id=links.related
 JOIN projects p ON p.id=a.project_id
 WHERE a.deleted_at IS NULL AND p.deleted_at IS NULL`, []any{ids}, "p", ctx)
	rows, err := s.pool.Query(ctx, query+" ORDER BY a.name,a.id", args...)
	if err != nil {
		return fmt.Errorf("list diagnostic application references: %w", err)
	}
	defer rows.Close()
	owners := make(map[string]*DiagnosticContext, len(contexts))
	for i := range contexts {
		owners[contexts[i].Application.ID] = &contexts[i]
	}
	for rows.Next() {
		var id string
		var incoming, outgoing bool
		item := DiagnosticApplicationReference{Type: "应用", RelationKind: "depends_on"}
		if err := rows.Scan(&id, &incoming, &outgoing, &item.ID, &item.ProjectID, &item.ProjectName, &item.Name, &item.Description, &item.RuntimeKind, &item.Status, &item.LinkStatus); err != nil {
			return err
		}
		owner := owners[id]
		if incoming {
			owner.Dependents = append(owner.Dependents, item)
		}
		if outgoing {
			owner.Dependencies = append(owner.Dependencies, item)
		}
	}
	return rows.Err()
}

func appendApplicationScopeFilter(query string, args []any, alias string, ctx context.Context) (string, []any) {
	filter, restricted := authorization.ScopeFilterFromContext(ctx)
	if !restricted {
		return query, args
	}
	if len(filter.ScopeIDs) == 0 {
		return query + " AND FALSE", args
	}
	position := strconv.Itoa(len(args) + 1)
	return query + " AND " + alias + ".scope_id = ANY($" + position + ")", append(args, filter.ScopeIDs)
}

func appendResourceScopeVisibility(query string, args []any, ctx context.Context, alias string) (string, []any) {
	filter, restricted := authorization.ResourceReadFilterFromContext(ctx)
	if _, resourceRoute := authorization.ResourceFilterFromContext(ctx); resourceRoute || !restricted {
		filter, restricted = authorization.ResourceUseFilterFromContext(ctx)
	}
	if !restricted {
		filter, restricted = authorization.ResourceFilterFromContext(ctx)
	}
	if !restricted {
		if scopeFilter, ok := authorization.ScopeFilterFromContext(ctx); ok {
			filter.ScopeIDs = scopeFilter.ScopeIDs
			restricted = true
		}
	}
	if !restricted {
		return query, args
	}
	if len(filter.ScopeIDs) == 0 && len(filter.ResourceIDs) == 0 {
		return query + " AND FALSE", args
	}
	scopePosition := len(args) + 1
	resourcePosition := len(args) + 2
	clause := fmt.Sprintf(` AND (%s.id = ANY($%d::text[]) OR %s.scope_id = ANY($%d::text[]) OR EXISTS (
        WITH RECURSIVE ancestors(id) AS (
            SELECT unnest($%d::text[])
            UNION
            SELECT scope.parent_scope_id FROM scopes scope JOIN ancestors ON ancestors.id=scope.id WHERE scope.parent_scope_id IS NOT NULL
        ) SELECT 1 FROM ancestors WHERE ancestors.id=%s.scope_id
    ))`, alias, resourcePosition, alias, scopePosition, scopePosition, alias)
	return query + clause, append(args, filter.ScopeIDs, filter.ResourceIDs)
}

func cloneLabels(value map[string]string) map[string]string {
	if value == nil {
		return nil
	}
	result := make(map[string]string, len(value))
	for key, item := range value {
		result[key] = item
	}
	return result
}

// InspectionLocator applies the same allowlist used for diagnostic target details.
func InspectionLocator(instance bool, kind string, value map[string]any) map[string]any {
	if instance {
		return sanitizeInstanceSelector(kind, value)
	}
	return sanitizeBinding(kind, value)
}

func sanitizeBinding(kind string, value map[string]any) map[string]any {
	if value == nil {
		return nil
	}
	result := make(map[string]any, len(value))
	for key, item := range value {
		key = strings.TrimSpace(key)
		if !allowedDependencyBindingField(kind, key) {
			continue
		}
		if kind == "repository" && key == "path" {
			if _, exists := result["directory"]; exists {
				continue
			}
			key = "directory"
		}
		switch typed := item.(type) {
		case string:
			result[key] = safeBindingText(typed)
		case bool, float64, int, int64:
			result[key] = typed
		}
	}
	return result
}

// Runtime selectors are configuration facts that help a diagnosis focus on
// the application's concrete workload. Keep only the fields understood by
// the application binding validator; selectors must never expose arbitrary
// user-provided JSON to the model.
func sanitizeInstanceSelector(kind string, value map[string]any) map[string]any {
	if value == nil {
		return nil
	}
	allowed := map[string]struct{}{}
	switch kind {
	case RuntimeHost:
		allowed["process_command_line"] = struct{}{}
	case RuntimeDocker:
		allowed["container_name"] = struct{}{}
	case RuntimeKubernetes:
		for _, key := range []string{"workload_name", "namespace", "workload_kind"} {
			allowed[key] = struct{}{}
		}
	default:
		return nil
	}
	result := make(map[string]any, len(value))
	for key, item := range value {
		key = strings.TrimSpace(key)
		if _, ok := allowed[key]; !ok {
			continue
		}
		switch typed := item.(type) {
		case string:
			result[key] = safeBindingText(typed)
		case bool, float64, int, int64:
			result[key] = typed
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func sanitizeInstanceLogBinding(value map[string]any) map[string]any {
	path, ok := value["path"].(string)
	if !ok || strings.TrimSpace(path) == "" {
		return nil
	}
	return map[string]any{"path": safeBindingText(path)}
}

func safeBindingText(value string) string {
	value = strings.TrimSpace(value)
	if len([]rune(value)) > 512 {
		return string([]rune(value)[:512])
	}
	return value
}

func (s *store) Workspace(ctx context.Context, projectID string) (Workspace, error) {
	if err := s.projectExists(ctx, projectID); err != nil {
		return Workspace{}, err
	}
	apps, err := s.listTopologyApplications(ctx, projectID)
	if err != nil {
		return Workspace{}, err
	}
	resources, err := s.workspaceResources(ctx, projectID)
	if err != nil {
		return Workspace{}, err
	}
	events, err := s.workspaceEvents(ctx, projectID)
	if err != nil {
		return Workspace{}, err
	}
	summary := ProjectSummary{ProjectID: projectID, Applications: len(apps), Resources: len(resources), Events: len(events)}
	for _, item := range apps {
		summary.Instances += len(item.Instances)
		summary.Dependencies += len(item.Dependencies)
	}
	return Workspace{Summary: summary, Resources: resources, Events: events, Applications: apps}, nil
}

func (s *store) WorkspaceEndpoints(ctx context.Context, projectID string) ([]WorkspaceEndpoint, error) {
	query, args := visibleApplications(`
SELECT instance.application_id::text,instance.id::text,instance.name,instance.endpoints,instance.endpoints_pending
  FROM application_instances instance
  JOIN applications application ON application.id=instance.application_id
  JOIN projects p ON p.id=application.project_id AND p.deleted_at IS NULL
  JOIN resources resource ON resource.id=instance.target_resource_id
 WHERE application.project_id=$1::text AND application.deleted_at IS NULL AND resource.deleted_at IS NULL`, []any{projectID}, ctx)
	query, args = appendResourceScopeVisibility(query, args, ctx, "resource")
	rows, err := s.pool.Query(ctx, query+` ORDER BY instance.application_id,instance.name,instance.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list project workspace endpoints: %w", err)
	}
	defer rows.Close()
	items := make([]WorkspaceEndpoint, 0)
	for rows.Next() {
		var item WorkspaceEndpoint
		if err := rows.Scan(&item.ApplicationID, &item.InstanceID, &item.Name, &item.Endpoints, &item.Pending); err != nil {
			return nil, fmt.Errorf("scan project workspace endpoint: %w", err)
		}
		sortInstanceEndpoints(item.Endpoints)
		items = append(items, item)
	}
	return items, rows.Err()
}

func instanceEndpointGroups(instances []Instance) []InstanceEndpoints {
	groups := make([]InstanceEndpoints, 0, len(instances))
	for _, instance := range instances {
		groups = append(groups, InstanceEndpoints{ID: instance.ID, Name: instance.Name, Endpoints: instance.Endpoints, EndpointsPending: instance.EndpointsPending})
	}
	return groups
}

func (s *store) Topology(ctx context.Context, projectID string) (Topology, error) {
	if err := s.projectExists(ctx, projectID); err != nil {
		return Topology{}, err
	}
	var project TopologyNode
	var projectScopeType string
	if err := s.pool.QueryRow(ctx, `SELECT project.id::text,project.name,project.scope_id::text,scope.scope_type
  FROM projects project JOIN scopes scope ON scope.id=project.scope_id
 WHERE project.id=$1::text AND project.deleted_at IS NULL`, projectID).Scan(&project.ID, &project.Name, &project.ScopeID, &projectScopeType); err != nil {
		return Topology{}, mapStoreError(err)
	}
	project.Kind = "project"
	project.Metadata = map[string]any{"scope_type": projectScopeType}
	nodes := []TopologyNode{project}
	edges := make([]TopologyEdge, 0)
	apps, err := s.projectApplications(ctx, projectID, 0, 0)
	if err != nil {
		return Topology{}, err
	}
	appIDs := make([]string, 0, len(apps))
	appSet := make(map[string]struct{}, len(apps))
	for _, app := range apps {
		appIDs = append(appIDs, app.ID)
		appSet[app.ID] = struct{}{}
		nodes = append(nodes, TopologyNode{ID: app.ID, Kind: "application", Name: app.Name, ProjectID: projectID, ProjectName: project.Name, Instances: instanceEndpointGroups(app.Instances), Metadata: map[string]any{"id": app.ID, "runtime_kind": app.RuntimeKind, "description": app.Description, "status": app.Status, "critical": app.Critical, "labels": app.Labels, "instance_count": len(app.Instances)}})
		nodes[len(nodes)-1].Metadata["technical_owner_ids"] = app.TechnicalOwnerIDs
		nodes[len(nodes)-1].Metadata["operations_owner_ids"] = app.OperationsOwnerIDs
		edges = append(edges, TopologyEdge{ID: "contains:" + app.ID, SourceID: projectID, TargetID: app.ID, Relation: "contains"})
	}
	resourceQuery, resourceArgs := appendResourceScopeVisibility(`SELECT DISTINCT r.id::text,r.scope_id::text,r.name,r.kind,r.form,r.labels,r.config,
  COALESCE((SELECT c.status FROM resource_connection_checks c WHERE c.resource_id=r.id ORDER BY c.checked_at DESC,c.id DESC LIMIT 1),''),
  EXISTS (SELECT 1 FROM project_topology_resources ptr WHERE ptr.project_id=$2::text AND ptr.resource_id=r.id),resource_scope.scope_type,
  COALESCE(resource_platform.name, resource_team.name, resource_project.name, '')
  FROM resources r
	JOIN scopes resource_scope ON resource_scope.id=r.scope_id
	LEFT JOIN platforms resource_platform ON resource_platform.scope_id=r.scope_id AND resource_platform.deleted_at IS NULL
	LEFT JOIN teams resource_team ON resource_team.scope_id=r.scope_id AND resource_team.deleted_at IS NULL
	LEFT JOIN projects resource_project ON resource_project.scope_id=r.scope_id AND resource_project.deleted_at IS NULL
	JOIN projects current_project ON current_project.id=$2::text
	-- Project resources are always topology nodes; visible platform/team resources need an explicit topology membership or application binding.
	WHERE r.deleted_at IS NULL AND resource_scope.deleted_at IS NULL AND resource_scope_contains(r.scope_id,current_project.scope_id)
	AND (r.scope_id=current_project.scope_id OR EXISTS (SELECT 1 FROM project_topology_resources topology_resource WHERE topology_resource.project_id=$2::text AND topology_resource.resource_id=r.id) OR EXISTS (SELECT 1 FROM application_instances i WHERE i.application_id=ANY($1::text[]) AND i.target_resource_id=r.id)
		OR EXISTS (SELECT 1 FROM application_dependencies d WHERE d.application_id=ANY($1::text[]) AND d.target_resource_id=r.id))`, []any{appIDs, projectID}, ctx, "r")
	resourceRows, err := s.pool.Query(ctx, resourceQuery, resourceArgs...)
	if err != nil {
		return Topology{}, fmt.Errorf("list application topology resources: %w", err)
	}
	resourceSet := make(map[string]struct{})
	for resourceRows.Next() {
		var node TopologyNode
		var form, status string
		var rawLabels, rawConfig []byte
		var topologyMember bool
		var scopeType string
		var scopeName string
		if err := resourceRows.Scan(&node.ID, &node.ScopeID, &node.Name, &node.ResourceKind, &form, &rawLabels, &rawConfig, &status, &topologyMember, &scopeType, &scopeName); err != nil {
			resourceRows.Close()
			return Topology{}, fmt.Errorf("scan application topology resource: %w", err)
		}
		node.Kind = "resource"
		labels := map[string]string{}
		if err := json.Unmarshal(rawLabels, &labels); err != nil {
			resourceRows.Close()
			return Topology{}, fmt.Errorf("decode application topology resource labels: %w", err)
		}
		config := map[string]any{}
		if err := json.Unmarshal(rawConfig, &config); err != nil {
			resourceRows.Close()
			return Topology{}, fmt.Errorf("decode application topology resource config: %w", err)
		}
		node.Metadata = map[string]any{"form": form, "labels": labels, "status": status, "endpoint": topologyEndpoint(config), "external": node.ScopeID != project.ScopeID, "topology_member": topologyMember, "scope_type": scopeType, "scope_name": scopeName}
		nodes = append(nodes, node)
		resourceSet[node.ID] = struct{}{}
	}
	if err := resourceRows.Err(); err != nil {
		resourceRows.Close()
		return Topology{}, err
	}
	resourceRows.Close()
	instanceRows, err := s.pool.Query(ctx, `SELECT i.id::text,i.application_id::text,i.target_resource_id::text FROM application_instances i WHERE i.application_id=ANY($1::text[])`, appIDs)
	if err != nil {
		return Topology{}, fmt.Errorf("list application topology instances: %w", err)
	}
	for instanceRows.Next() {
		var id, source, target string
		if err := instanceRows.Scan(&id, &source, &target); err != nil {
			instanceRows.Close()
			return Topology{}, err
		}
		if _, ok := resourceSet[target]; ok {
			edges = append(edges, TopologyEdge{ID: "instance:" + id, SourceID: source, TargetID: target, Relation: "runs_on"})
		}
	}
	instanceRows.Close()
	dependencyRows, err := s.pool.Query(ctx, `SELECT d.id::text,d.application_id::text,d.target_resource_id::text,d.dependency_kind,d.binding,d.direction FROM application_dependencies d WHERE d.application_id=ANY($1::text[])`, appIDs)
	if err != nil {
		return Topology{}, fmt.Errorf("list application topology bindings: %w", err)
	}
	for dependencyRows.Next() {
		var id, source, target, kind, direction string
		var binding []byte
		if err := dependencyRows.Scan(&id, &source, &target, &kind, &binding, &direction); err != nil {
			dependencyRows.Close()
			return Topology{}, err
		}
		if _, ok := resourceSet[target]; ok {
			var metadata map[string]any
			_ = json.Unmarshal(binding, &metadata)
			edges = append(edges, TopologyEdge{ID: "binding:" + id, SourceID: source, TargetID: target, Relation: "uses", Metadata: map[string]any{"kind": kind, "direction": direction, "binding": sanitizeBinding(kind, metadata)}})
		}
	}
	dependencyRows.Close()
	resourceIDs := make([]string, 0, len(resourceSet))
	for resourceID := range resourceSet {
		resourceIDs = append(resourceIDs, resourceID)
	}
	if len(resourceIDs) > 0 {
		relationRows, err := s.pool.Query(ctx, `SELECT id::text,source_resource_id::text,target_resource_id::text,relation_type,attributes
  FROM resource_relations
 WHERE source_resource_id=ANY($1::text[]) AND target_resource_id=ANY($1::text[])`, resourceIDs)
		if err != nil {
			return Topology{}, fmt.Errorf("list project resource topology relations: %w", err)
		}
		for relationRows.Next() {
			var id, source, target, relation string
			var rawAttributes []byte
			if err := relationRows.Scan(&id, &source, &target, &relation, &rawAttributes); err != nil {
				relationRows.Close()
				return Topology{}, fmt.Errorf("scan project resource topology relation: %w", err)
			}
			attributes := map[string]any{}
			if err := json.Unmarshal(rawAttributes, &attributes); err != nil {
				relationRows.Close()
				return Topology{}, fmt.Errorf("decode project resource topology relation: %w", err)
			}
			edges = append(edges, TopologyEdge{ID: "resource_relation:" + id, SourceID: source, TargetID: target, Relation: relation, Metadata: attributes})
		}
		if err := relationRows.Err(); err != nil {
			relationRows.Close()
			return Topology{}, err
		}
		relationRows.Close()
	}
	relationQuery, relationArgs := appendApplicationScopeFilter(`SELECT relation.id::text,
	       source.id::text,source.name,source.runtime_kind,source.status,source.project_id::text,source_project.name,
	       target.id::text,target.name,target.runtime_kind,target.status,target.project_id::text,target_project.name,relation.status,relation.direction
  FROM application_relations relation
  JOIN applications source ON source.id=relation.application_id
  JOIN projects source_project ON source_project.id=source.project_id
  JOIN applications target ON target.id=relation.target_application_id
  JOIN projects target_project ON target_project.id=target.project_id
	WHERE (relation.application_id=ANY($1::text[]) OR relation.target_application_id=ANY($1::text[]))
	  AND source.deleted_at IS NULL AND source_project.deleted_at IS NULL
	  AND target.deleted_at IS NULL AND target_project.deleted_at IS NULL`, []any{appIDs}, "source_project", ctx)
	relationQuery, relationArgs = appendApplicationScopeFilter(relationQuery, relationArgs, "target_project", ctx)
	relationRows, err := s.pool.Query(ctx, relationQuery, relationArgs...)
	if err != nil {
		return Topology{}, fmt.Errorf("list application topology relations: %w", err)
	}
	projectSet := map[string]struct{}{projectID: {}}
	ensureProject := func(id, name string) {
		if _, ok := projectSet[id]; ok {
			return
		}
		nodes = append(nodes, TopologyNode{ID: id, Kind: "project", Name: name, Metadata: map[string]any{"external": true}})
		projectSet[id] = struct{}{}
	}
	ensureApplication := func(id, name, runtimeKind, status, owningProjectID, owningProjectName string) {
		ensureProject(owningProjectID, owningProjectName)
		if _, ok := appSet[id]; ok {
			return
		}
		nodes = append(nodes, TopologyNode{ID: id, Kind: "application", Name: name, ProjectID: owningProjectID, ProjectName: owningProjectName, Metadata: map[string]any{"runtime_kind": runtimeKind, "status": status, "external": owningProjectID != projectID}})
		appSet[id] = struct{}{}
		edges = append(edges, TopologyEdge{ID: "contains:" + id, SourceID: owningProjectID, TargetID: id, Relation: "contains"})
	}
	for relationRows.Next() {
		var id, sourceID, sourceName, sourceRuntime, sourceStatus, sourceProjectID, sourceProjectName string
		var targetID, targetName, targetRuntime, targetStatus, targetProjectID, targetProjectName, status, direction string
		if err := relationRows.Scan(&id, &sourceID, &sourceName, &sourceRuntime, &sourceStatus, &sourceProjectID, &sourceProjectName,
			&targetID, &targetName, &targetRuntime, &targetStatus, &targetProjectID, &targetProjectName, &status, &direction); err != nil {
			relationRows.Close()
			return Topology{}, err
		}
		ensureApplication(sourceID, sourceName, sourceRuntime, sourceStatus, sourceProjectID, sourceProjectName)
		ensureApplication(targetID, targetName, targetRuntime, targetStatus, targetProjectID, targetProjectName)
		edges = append(edges, TopologyEdge{ID: "relation:" + id, SourceID: sourceID, TargetID: targetID, Relation: "depends_on", Metadata: map[string]any{"status": status, "direction": direction}})
	}
	if err := relationRows.Err(); err != nil {
		return Topology{}, err
	}
	relationRows.Close()
	externalNodeIndex := make(map[string]int)
	externalIDs := make([]string, 0)
	for index := range nodes {
		if nodes[index].Kind == "application" && nodes[index].ProjectID != projectID {
			externalNodeIndex[nodes[index].ID] = index
			externalIDs = append(externalIDs, nodes[index].ID)
			nodes[index].Instances = []InstanceEndpoints{}
		}
	}
	if len(externalIDs) > 0 {
		details, err := s.pool.Query(ctx, `SELECT id::text,description,labels,technical_owner_ids::text[],operations_owner_ids::text[]
FROM applications WHERE id=ANY($1::text[]) AND deleted_at IS NULL`, externalIDs)
		if err != nil {
			return Topology{}, err
		}
		for details.Next() {
			var id, description string
			var labels map[string]string
			var technical, operations []string
			if err := details.Scan(&id, &description, &labels, &technical, &operations); err != nil {
				details.Close()
				return Topology{}, err
			}
			meta := nodes[externalNodeIndex[id]].Metadata
			meta["description"], meta["labels"] = description, labels
			meta["technical_owner_ids"], meta["operations_owner_ids"] = technical, operations
		}
		details.Close()
		if err := details.Err(); err != nil {
			return Topology{}, err
		}
		endpointQuery, endpointArgs := appendResourceScopeVisibility(`SELECT i.application_id::text,i.id::text,i.name,i.endpoints,i.endpoints_pending
FROM application_instances i JOIN resources r ON r.id=i.target_resource_id
WHERE i.application_id=ANY($1::text[]) AND r.deleted_at IS NULL`, []any{externalIDs}, ctx, "r")
		rows, err := s.pool.Query(ctx, endpointQuery+" ORDER BY i.name,i.id", endpointArgs...)
		if err != nil {
			return Topology{}, err
		}
		for rows.Next() {
			var applicationID string
			var instance InstanceEndpoints
			if err := rows.Scan(&applicationID, &instance.ID, &instance.Name, &instance.Endpoints, &instance.EndpointsPending); err != nil {
				rows.Close()
				return Topology{}, err
			}
			sortInstanceEndpoints(instance.Endpoints)
			index := externalNodeIndex[applicationID]
			nodes[index].Instances = append(nodes[index].Instances, instance)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return Topology{}, err
		}
		for _, index := range externalNodeIndex {
			nodes[index].Metadata["instance_count"] = len(nodes[index].Instances)
		}
	}
	annotationQuery, annotationArgs := appendApplicationScopeFilter(`SELECT annotation.id::text,annotation.name,annotation.metadata
  FROM project_topology_annotations annotation
  JOIN projects annotation_project ON annotation_project.id=annotation.project_id
 WHERE annotation.project_id=$1::text AND annotation_project.deleted_at IS NULL`, []any{projectID}, "annotation_project", ctx)
	annotationRows, err := s.pool.Query(ctx, annotationQuery, annotationArgs...)
	if err != nil {
		return Topology{}, fmt.Errorf("list project topology annotations: %w", err)
	}
	for annotationRows.Next() {
		var node TopologyNode
		var metadata []byte
		if err := annotationRows.Scan(&node.ID, &node.Name, &metadata); err != nil {
			annotationRows.Close()
			return Topology{}, fmt.Errorf("scan project topology annotation: %w", err)
		}
		if err := json.Unmarshal(metadata, &node.Metadata); err != nil {
			annotationRows.Close()
			return Topology{}, fmt.Errorf("decode project topology annotation: %w", err)
		}
		node.Kind = "annotation"
		node.ProjectID = projectID
		nodes = append(nodes, node)
	}
	if err := annotationRows.Err(); err != nil {
		annotationRows.Close()
		return Topology{}, err
	}
	annotationRows.Close()
	nodeSet := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		nodeSet[node.ID] = struct{}{}
	}
	manualEdgeRows, err := s.pool.Query(ctx, `SELECT id::text,source_node_id::text,target_node_id::text,relation,metadata
  FROM project_topology_edges WHERE project_id=$1::text ORDER BY created_at,id`, projectID)
	if err != nil {
		return Topology{}, fmt.Errorf("list project topology edges: %w", err)
	}
	for manualEdgeRows.Next() {
		var edge TopologyEdge
		var metadata []byte
		if err := manualEdgeRows.Scan(&edge.ID, &edge.SourceID, &edge.TargetID, &edge.Relation, &metadata); err != nil {
			manualEdgeRows.Close()
			return Topology{}, fmt.Errorf("scan project topology edge: %w", err)
		}
		if _, ok := nodeSet[edge.SourceID]; !ok {
			continue
		}
		if _, ok := nodeSet[edge.TargetID]; !ok {
			continue
		}
		if err := json.Unmarshal(metadata, &edge.Metadata); err != nil {
			manualEdgeRows.Close()
			return Topology{}, fmt.Errorf("decode project topology edge: %w", err)
		}
		edge.ID = "topology:" + edge.ID
		edges = append(edges, edge)
	}
	if err := manualEdgeRows.Err(); err != nil {
		manualEdgeRows.Close()
		return Topology{}, err
	}
	manualEdgeRows.Close()
	positionRows, err := s.pool.Query(ctx, `SELECT node_id::text,position_x,position_y FROM project_topology_positions WHERE project_id=$1::text`, projectID)
	if err != nil {
		return Topology{}, fmt.Errorf("list project topology positions: %w", err)
	}
	positions := make(map[string]TopologyPositionInput)
	for positionRows.Next() {
		var id string
		var position TopologyPositionInput
		if err := positionRows.Scan(&id, &position.X, &position.Y); err != nil {
			positionRows.Close()
			return Topology{}, fmt.Errorf("scan project topology position: %w", err)
		}
		positions[id] = position
	}
	if err := positionRows.Err(); err != nil {
		positionRows.Close()
		return Topology{}, err
	}
	positionRows.Close()
	for index := range nodes {
		if position, ok := positions[nodes[index].ID]; ok {
			nodes[index].Position = &TopologyPosition{X: position.X, Y: position.Y}
		}
	}
	return Topology{Nodes: nodes, Edges: edges}, nil
}

func (s *store) SetTopologyPosition(ctx context.Context, projectID, nodeID string, input TopologyPositionInput) error {
	if err := s.projectExists(ctx, projectID); err != nil {
		return err
	}
	topology, err := s.Topology(ctx, projectID)
	if err != nil {
		return err
	}
	found := false
	for _, node := range topology.Nodes {
		if node.ID == nodeID {
			found = true
			break
		}
	}
	if !found {
		return ErrNotFound
	}
	return saveTopologyPosition(ctx, s.pool, projectID, nodeID, input)
}

func saveTopologyPosition(ctx context.Context, db interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, projectID, nodeID string, input TopologyPositionInput) error {
	_, err := db.Exec(ctx, `INSERT INTO project_topology_positions(project_id,node_id,position_x,position_y)
VALUES($1::text,$2::text,$3,$4) ON CONFLICT(project_id,node_id) DO UPDATE SET position_x=EXCLUDED.position_x,position_y=EXCLUDED.position_y,updated_at=now()`, projectID, nodeID, input.X, input.Y)
	if err != nil {
		return fmt.Errorf("save project topology position: %w", err)
	}
	return nil
}

func (s *store) CreateTopologyAnnotation(ctx context.Context, projectID string, input TopologyAnnotationInput) (TopologyNode, error) {
	if err := s.projectExists(ctx, projectID); err != nil {
		return TopologyNode{}, err
	}
	metadataFields := map[string]any{
		"project_name":     input.ProjectName,
		"application_name": input.ApplicationName,
		"endpoint":         input.Endpoint,
		"description":      input.Description,
	}
	if input.SourceApplicationID != "" {
		metadataFields["dependency_source_application_id"] = input.SourceApplicationID
	}
	metadata, err := json.Marshal(metadataFields)
	if err != nil {
		return TopologyNode{}, fmt.Errorf("encode topology annotation metadata: %w", err)
	}
	var node TopologyNode
	name := topologyAnnotationName(input)
	if err := s.pool.QueryRow(ctx, `INSERT INTO project_topology_annotations(project_id,name,metadata)
VALUES($1::text,$2,$3::jsonb) RETURNING id::text,name,metadata`, projectID, name, metadata).Scan(&node.ID, &node.Name, &node.Metadata); err != nil {
		return TopologyNode{}, fmt.Errorf("create project topology annotation: %w", err)
	}
	node.Kind = "annotation"
	node.ProjectID = projectID
	return node, nil
}

func nonEmptyStrings(values ...string) []string {
	items := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			items = append(items, value)
		}
	}
	return items
}

func topologyAnnotationName(input TopologyAnnotationInput) string {
	return strings.Join(nonEmptyStrings(input.ProjectName, input.ApplicationName), " / ")
}

func topologyEndpoint(config map[string]any) string {
	for _, key := range []string{"endpoint", "url", "base_url", "address"} {
		if value, ok := config[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	host, _ := config["host"].(string)
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	switch port := config["port"].(type) {
	case string:
		if strings.TrimSpace(port) != "" {
			return host + ":" + strings.TrimSpace(port)
		}
	case float64:
		return host + ":" + strconv.FormatInt(int64(port), 10)
	}
	return host
}

func (s *store) AddTopologyResource(ctx context.Context, projectID string, input TopologyResourceInput) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin topology resource update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	query, args := visibleApplications(`SELECT p.scope_id FROM projects p
		JOIN scopes s ON s.id=p.scope_id
		WHERE p.id=$1 AND p.deleted_at IS NULL AND s.deleted_at IS NULL`, []any{projectID}, ctx)
	var projectScopeID string
	if err := tx.QueryRow(ctx, query+" FOR SHARE OF p, s", args...).Scan(&projectScopeID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrTopologyProject
		}
		return mapStoreError(err)
	}
	query, args = appendResourceScopeVisibility(`SELECT r.scope_id=$2, resource_scope_contains(r.scope_id,$2)
		FROM resources r JOIN scopes s ON s.id=r.scope_id
		WHERE r.id=$1 AND r.deleted_at IS NULL AND s.deleted_at IS NULL`, []any{input.ResourceID, projectScopeID}, ctx, "r")
	var local, inScope bool
	if err := tx.QueryRow(ctx, query+" FOR SHARE OF r, s", args...).Scan(&local, &inScope); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrResourceRead
		}
		return mapStoreError(err)
	}
	if !inScope {
		return ErrResourceScope
	}
	if !local {
		if _, err := tx.Exec(ctx, `INSERT INTO project_topology_resources(project_id,resource_id)
			VALUES($1,$2) ON CONFLICT DO NOTHING`, projectID, input.ResourceID); err != nil {
			return fmt.Errorf("add resource to project topology: %w", err)
		}
	}
	if input.Position != nil {
		if err := saveTopologyPosition(ctx, tx, projectID, input.ResourceID, *input.Position); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *store) RemoveTopologyResource(ctx context.Context, projectID, resourceID string) error {
	if err := s.projectExists(ctx, projectID); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM project_topology_resources WHERE project_id=$1::text AND resource_id=$2::text`, projectID, resourceID)
	if err != nil {
		return fmt.Errorf("remove resource from project topology: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *store) DeleteTopologyAnnotation(ctx context.Context, projectID, annotationID string) error {
	if err := s.projectExists(ctx, projectID); err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM project_topology_edges WHERE project_id=$1::text AND (source_node_id=$2::text OR target_node_id=$2::text)`, projectID, annotationID); err != nil {
		return fmt.Errorf("delete topology annotation edges: %w", err)
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM project_topology_annotations WHERE project_id=$1::text AND id=$2::text`, projectID, annotationID)
	if err != nil {
		return fmt.Errorf("delete project topology annotation: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *store) CreateTopologyEdge(ctx context.Context, projectID string, input TopologyEdgeInput) (TopologyEdge, error) {
	if err := s.projectExists(ctx, projectID); err != nil {
		return TopologyEdge{}, err
	}
	topology, err := s.Topology(ctx, projectID)
	if err != nil {
		return TopologyEdge{}, err
	}
	validNodes := make(map[string]struct{}, len(topology.Nodes))
	for _, node := range topology.Nodes {
		validNodes[node.ID] = struct{}{}
	}
	if _, ok := validNodes[input.SourceID]; !ok {
		return TopologyEdge{}, ErrNotFound
	}
	if _, ok := validNodes[input.TargetID]; !ok {
		return TopologyEdge{}, ErrNotFound
	}
	if input.Metadata == nil {
		input.Metadata = map[string]any{}
	}
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return TopologyEdge{}, fmt.Errorf("encode project topology edge metadata: %w", err)
	}
	var edge TopologyEdge
	if err := s.pool.QueryRow(ctx, `INSERT INTO project_topology_edges(project_id,source_node_id,target_node_id,relation,metadata)
VALUES($1::text,$2::text,$3::text,$4,$5::jsonb) RETURNING id::text,source_node_id::text,target_node_id::text,relation,metadata`, projectID, input.SourceID, input.TargetID, strings.TrimSpace(input.Relation), metadata).Scan(&edge.ID, &edge.SourceID, &edge.TargetID, &edge.Relation, &edge.Metadata); err != nil {
		return TopologyEdge{}, fmt.Errorf("create project topology edge: %w", err)
	}
	edge.ID = "topology:" + edge.ID
	return edge, nil
}

func (s *store) UpdateTopologyEdge(ctx context.Context, projectID, edgeID, direction string) error {
	if err := s.projectExists(ctx, projectID); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE project_topology_edges SET metadata=jsonb_set(metadata, '{direction}', to_jsonb($3::text))
WHERE project_id=$1::text AND id=$2::text`, projectID, edgeID, direction)
	if err != nil {
		return fmt.Errorf("update project topology edge: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *store) DeleteTopologyEdge(ctx context.Context, projectID, edgeID string) error {
	if err := s.projectExists(ctx, projectID); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM project_topology_edges WHERE project_id=$1::text AND id=$2::text`, projectID, edgeID)
	if err != nil {
		return fmt.Errorf("delete project topology edge: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *store) workspaceResources(ctx context.Context, projectID string) ([]RelatedResource, error) {
	query, args := appendResourceScopeVisibility(`WITH project_scope AS (
  SELECT project.scope_id FROM projects project WHERE project.id=$1::text
), project_resources AS (
  SELECT resource.id
    FROM resources resource JOIN project_scope scope ON resource_scope_contains(resource.scope_id,scope.scope_id)
   WHERE resource.deleted_at IS NULL
), application_resource_references AS (
  SELECT app_refs.target_resource_id,COUNT(DISTINCT app_refs.application_id)::integer AS reference_count
    FROM (
      SELECT instance.target_resource_id,instance.application_id
        FROM application_instances instance
        JOIN applications application ON application.id=instance.application_id
       WHERE application.project_id=$1::text AND application.deleted_at IS NULL
      UNION
      SELECT dependency.target_resource_id,dependency.application_id
        FROM application_dependencies dependency
        JOIN applications application ON application.id=dependency.application_id
       WHERE application.project_id=$1::text AND application.deleted_at IS NULL
    ) app_refs
   GROUP BY app_refs.target_resource_id
)
SELECT r.id::text,r.name,r.kind,resource_scope.scope_type,COALESCE(reference.reference_count,0)
  FROM resources r
  JOIN scopes resource_scope ON resource_scope.id=r.scope_id
  JOIN project_resources bound_resource ON bound_resource.id=r.id
  LEFT JOIN application_resource_references reference ON reference.target_resource_id=r.id
 WHERE r.deleted_at IS NULL`, []any{projectID}, ctx, "r")
	rows, err := s.pool.Query(ctx, query+` ORDER BY resource_scope.scope_type,r.name,r.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list project workspace resources: %w", err)
	}
	defer rows.Close()
	items := make([]RelatedResource, 0)
	for rows.Next() {
		var item RelatedResource
		if err := rows.Scan(&item.ID, &item.Name, &item.Kind, &item.ScopeType, &item.ApplicationReferenceCount); err != nil {
			return nil, fmt.Errorf("scan project workspace resource: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) workspaceEvents(ctx context.Context, projectID string) ([]Event, error) {
	query, args := appendResourceScopeVisibility(`
WITH project_scope AS (
  SELECT project.scope_id FROM projects project WHERE project.id=$1::text
), project_resources AS (
  SELECT resource.id
    FROM resources resource JOIN project_scope scope ON resource_scope_contains(resource.scope_id,scope.scope_id)
   WHERE resource.deleted_at IS NULL
)
SELECT event.id::text,array_agg(target.resource_id ORDER BY target.resource_id),event.level,event.task,
       'warning'::text
  FROM inspection_events event
  JOIN inspection_run_targets target ON target.run_id=event.id AND target.status='succeeded'
	JOIN project_resources project_resource ON project_resource.id=target.resource_id
	JOIN resources bound_resource ON bound_resource.id=target.resource_id
 WHERE bound_resource.deleted_at IS NULL AND event.level<>'normal'`, []any{projectID}, ctx, "bound_resource")
	rows, err := s.pool.Query(ctx, query+` GROUP BY event.id,event.ctime,event.level,event.task ORDER BY event.ctime DESC,event.id DESC LIMIT 200`, args...)
	if err != nil {
		return nil, fmt.Errorf("list project workspace events: %w", err)
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var item Event
		if err := rows.Scan(&item.ID, &item.TargetResourceIDs, &item.Level, &item.Title, &item.Status); err != nil {
			return nil, fmt.Errorf("scan project workspace event: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func insertInstances(ctx context.Context, tx pgx.Tx, applicationID string, instances []CreateInstanceInput) error {
	for _, input := range instances {
		selector, err := json.Marshal(normalizeObject(input.Selector))
		if err != nil {
			return fmt.Errorf("encode application selector: %w", err)
		}
		logs, err := json.Marshal(normalizeObject(input.LogBinding))
		if err != nil {
			return fmt.Errorf("encode application log binding: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO application_instances(application_id,name,runtime_kind,target_resource_id,selector,log_binding,status)
VALUES($1::text,$2,$3,$4::text,$5::jsonb,$6::jsonb,COALESCE(NULLIF($7,''),'active'))`, applicationID,
			input.Name, input.RuntimeKind, input.TargetResourceID, selector, logs, input.Status); err != nil {
			return mapStoreError(err)
		}
	}
	return nil
}

func insertDependencies(ctx context.Context, tx pgx.Tx, applicationID string, dependencies []CreateDependencyInput) error {
	for _, input := range dependencies {
		binding, err := json.Marshal(normalizeObject(input.Binding))
		if err != nil {
			return fmt.Errorf("encode application dependency binding: %w", err)
		}
		status := input.Status
		if status == "" {
			status = "unknown"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO application_dependencies(application_id,target_resource_id,dependency_kind,binding,status,direction)
VALUES($1::text,$2::text,$3,$4::jsonb,$5,COALESCE(NULLIF($6,''),'forward'))`, applicationID, input.TargetResourceID, input.DependencyKind, binding, status, input.Direction); err != nil {
			return mapStoreError(err)
		}
	}
	return nil
}

func insertRelations(ctx context.Context, tx pgx.Tx, applicationID string, relations []CreateRelationInput) error {
	for _, input := range relations {
		var valid bool
		query := `SELECT EXISTS (
  SELECT 1 FROM applications source
		JOIN applications target ON target.id=$2::text
		JOIN projects target_project ON target_project.id=target.project_id
 WHERE source.id=$1::text AND source.deleted_at IS NULL
   AND target.deleted_at IS NULL AND target_project.deleted_at IS NULL`
		args := []any{applicationID, input.TargetApplicationID}
		query, args = appendApplicationScopeFilter(query, args, "target_project", ctx)
		query += ")"
		if err := tx.QueryRow(ctx, query, args...).Scan(&valid); err != nil {
			return fmt.Errorf("validate application relation target: %w", err)
		}
		if !valid {
			return ErrInvalid
		}
		status := input.Status
		if status == "" {
			status = "active"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO application_relations(application_id,target_application_id,status,direction)
VALUES($1::text,$2::text,$3,COALESCE(NULLIF($4,''),'forward'))`, applicationID, input.TargetApplicationID, status, input.Direction); err != nil {
			return mapStoreError(err)
		}
	}
	return nil
}

func (s *store) listRelations(ctx context.Context, applicationID string) ([]Relation, error) {
	query := `SELECT relation.id::text,relation.application_id::text,relation.target_application_id::text,
       target.name,'depends_on',relation.status,relation.direction
  FROM application_relations relation
  JOIN applications target ON target.id=relation.target_application_id
	JOIN projects target_project ON target_project.id=target.project_id
 WHERE relation.application_id=$1::text AND target.deleted_at IS NULL AND target_project.deleted_at IS NULL`
	query, args := appendApplicationScopeFilter(query, []any{applicationID}, "target_project", ctx)
	query += ` ORDER BY target.name,relation.id`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list application relations: %w", err)
	}
	defer rows.Close()
	items := make([]Relation, 0)
	for rows.Next() {
		var item Relation
		if err := rows.Scan(&item.ID, &item.ApplicationID, &item.TargetApplicationID, &item.TargetApplicationName, &item.RelationKind, &item.Status, &item.Direction); err != nil {
			return nil, fmt.Errorf("scan application relation: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) listRelationsMany(ctx context.Context, applicationIDs []string) (map[string][]Relation, error) {
	query := `SELECT relation.id::text,relation.application_id::text,relation.target_application_id::text,
       target.name,'depends_on',relation.status,relation.direction
  FROM application_relations relation
  JOIN applications target ON target.id=relation.target_application_id
	JOIN projects target_project ON target_project.id=target.project_id
 WHERE relation.application_id=ANY($1::text[]) AND target.deleted_at IS NULL AND target_project.deleted_at IS NULL`
	query, args := appendApplicationScopeFilter(query, []any{applicationIDs}, "target_project", ctx)
	query += ` ORDER BY relation.application_id,target.name,relation.id`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list application relations: %w", err)
	}
	defer rows.Close()
	result := make(map[string][]Relation, len(applicationIDs))
	for rows.Next() {
		var item Relation
		if err := rows.Scan(&item.ID, &item.ApplicationID, &item.TargetApplicationID, &item.TargetApplicationName, &item.RelationKind, &item.Status, &item.Direction); err != nil {
			return nil, fmt.Errorf("scan application relation: %w", err)
		}
		result[item.ApplicationID] = append(result[item.ApplicationID], item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func normalizeObject(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

func normalizeLabels(value map[string]string) map[string]string {
	if value == nil {
		return map[string]string{}
	}
	return value
}

func mapStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23503":
			return ErrNotFound
		case "23505":
			return fmt.Errorf("%w: application identity already exists", ErrInvalid)
		case "23514", "22P02":
			return fmt.Errorf("%w: application relation is invalid", ErrInvalid)
		}
	}
	return fmt.Errorf("application store: %w", err)
}
