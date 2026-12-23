package application

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
)

// ValidateResourceBindings also covers applications created within a new project.
func ValidateResourceBindings(ctx context.Context, tx pgx.Tx, projectID string, instances []CreateInstanceInput, dependencies []CreateDependencyInput) error {
	if len(instances)+len(dependencies) == 0 {
		return nil
	}
	return checkResourceBindings(ctx, tx, projectID, "", &instances, &dependencies)
}

func checkResourceBindings(ctx context.Context, tx pgx.Tx, projectID, appID string, instances *[]CreateInstanceInput, dependencies *[]CreateDependencyInput) error {
	var ids []string
	if instances != nil {
		for _, item := range *instances {
			ids = append(ids, item.TargetResourceID)
		}
	}
	if dependencies != nil {
		for _, item := range *dependencies {
			ids = append(ids, item.TargetResourceID)
		}
	}
	// Replacing a collection also deletes bindings hidden by the caller's read filter.
	rows, err := tx.Query(ctx, `WITH targets(id) AS (
		SELECT unnest($1::text[])
		UNION SELECT target_resource_id FROM application_instances WHERE $2 AND application_id=$3
		UNION SELECT target_resource_id FROM application_dependencies WHERE $4 AND application_id=$3
	)
	SELECT t.id, COALESCE(r.scope_id,''),resource_scope_contains(r.scope_id,p.scope_id)
	FROM targets t JOIN projects p ON p.id=$5
	LEFT JOIN resources r ON r.id=t.id AND r.deleted_at IS NULL`, ids, instances != nil, appID, dependencies != nil, projectID)
	if err != nil {
		return fmt.Errorf("check application resource bindings: %w", err)
	}
	defer rows.Close()
	use, restricted := authorization.ResourceUseFilterFromContext(ctx)
	for rows.Next() {
		var id, scopeID string
		var inScope bool
		if err := rows.Scan(&id, &scopeID, &inScope); err != nil {
			return err
		}
		if scopeID == "" || (restricted && !use.Allows(scopeID, id)) {
			return ErrResourceUse
		}
		if !inScope {
			return ErrResourceScope
		}
	}
	return rows.Err()
}
