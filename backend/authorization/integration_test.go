//go:build integration

package authorization_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"opsseek/backend/authorization"
	"opsseek/backend/identity"
	"opsseek/backend/migrations"
	"opsseek/backend/organization"
)

func TestPostgresScopeCacheRoundTrip(t *testing.T) {
	pool := authorizationIntegrationPool(t)
	cache := authorization.NewPostgresScopeCache(pool)
	ctx := context.Background()
	want := authorization.ScopeFilter{SubjectID: "cache-user", Permission: authorization.OrganizationRead, ScopeIDs: []string{"scope-a", "scope-b"}}
	if err := cache.Set(ctx, "authorization-cache-integration", want, time.Minute); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	got, found, err := cache.Get(ctx, "authorization-cache-integration")
	if err != nil || !found || got.SubjectID != want.SubjectID || len(got.ScopeIDs) != 2 || got.ScopeIDs[1] != "scope-b" {
		t.Fatalf("Get() = %#v, %v, %v", got, found, err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM cache_entries WHERE cache_key=$1", "opsseek:authorization:current-cache-integration-user:organization:read"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO cache_entries(cache_key,value,expires_at) VALUES('opsseek:authorization:' || (SELECT revision::text FROM authorization_revision WHERE id=true) || ':current-cache-integration-user:organization:read',$1::jsonb,now()+interval '1 minute')`, `{"SubjectID":"current-cache-integration-user","Permission":"organization:read","ScopeIDs":["scope-current"]}`); err != nil {
		t.Fatal(err)
	}
	currentRevision, current, found, err := cache.GetCurrent(ctx, "current-cache-integration-user", authorization.OrganizationRead)
	if err != nil || !found || currentRevision <= 0 || current.SubjectID != "current-cache-integration-user" || len(current.ScopeIDs) != 1 || current.ScopeIDs[0] != "scope-current" {
		t.Fatalf("GetCurrent() = %d, %#v, %v, %v", currentRevision, current, found, err)
	}
}

func TestRedisScopeCacheRoundTrip(t *testing.T) {
	raw := os.Getenv("OPSK_REDIS_URL")
	if raw == "" {
		t.Skip("OPSK_REDIS_URL is required")
	}
	options, err := redis.ParseURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(options)
	t.Cleanup(func() { _ = client.Close() })
	cache := authorization.NewRedisScopeCache(client)
	ctx := context.Background()
	key := fmt.Sprintf("opsseek:test:authorization:%d", time.Now().UnixNano())
	want := authorization.ScopeFilter{SubjectID: "cache-user", Permission: authorization.OrganizationRead, ScopeIDs: []string{"scope-a"}}
	if err := cache.Set(ctx, key, want, time.Minute); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	got, found, err := cache.Get(ctx, key)
	if err != nil || !found || got.SubjectID != want.SubjectID || len(got.ScopeIDs) != 1 || got.ScopeIDs[0] != "scope-a" {
		t.Fatalf("Get() = %#v, %v, %v", got, found, err)
	}
	if err := client.Del(ctx, key).Err(); err != nil {
		t.Fatalf("delete test key: %v", err)
	}
}

func TestRoleInheritanceAndOrganizationFiltering(t *testing.T) {
	pool := authorizationIntegrationPool(t)
	ctx := context.Background()
	organizationService := organization.NewService(organization.NewStore(pool))
	platform, err := organizationService.GetPlatform(ctx)
	if err != nil {
		t.Fatalf("GetPlatform() error = %v", err)
	}
	teamA, err := organizationService.CreateTeam(ctx, organization.CreateTeamInput{Name: "Team A"})
	if err != nil {
		t.Fatalf("CreateTeam(A) error = %v", err)
	}
	teamB, err := organizationService.CreateTeam(ctx, organization.CreateTeamInput{Name: "Team B"})
	if err != nil {
		t.Fatalf("CreateTeam(B) error = %v", err)
	}
	projectA, err := organizationService.CreateProject(ctx, organization.CreateProjectInput{TeamID: teamA.ID, Name: "Project A", ID: "project-a", ImportanceLevel: "ITP4"})
	if err != nil {
		t.Fatalf("CreateProject(A) error = %v", err)
	}
	const projectBID = "febb64c1-6c42-4d03-991b-faecb678ac8e"
	projectB, err := organizationService.CreateProject(ctx, organization.CreateProjectInput{TeamID: teamB.ID, Name: "Project B", ID: projectBID, ImportanceLevel: "ITP4"})
	if err != nil {
		t.Fatalf("CreateProject(B) error = %v", err)
	}

	teamUser := insertUser(t, pool, "team-viewer@example.com")
	bindRole(t, pool, teamUser, "TeamViewer", teamA.Scope.ID)
	service := authorization.NewService(authorization.NewStore(pool, authorization.NewMemoryScopeCache()))
	filter, err := service.ScopeFilter(ctx, authorization.Subject{UserID: teamUser}, authorization.OrganizationRead)
	if err != nil {
		t.Fatalf("ScopeFilter(team viewer) error = %v", err)
	}
	if !filter.Allows(platform.Scope.ID) || !filter.Allows(teamA.Scope.ID) || !filter.Allows(projectA.Scope.ID) || filter.Allows(teamB.Scope.ID) || filter.Allows(projectB.Scope.ID) {
		t.Fatalf("team viewer scope filter = %#v", filter.ScopeIDs)
	}
	if err := service.Authorize(ctx, authorization.Subject{UserID: teamUser}, authorization.OrganizationRead, projectA.Scope.ID); err != nil {
		t.Fatalf("Authorize(project A) error = %v", err)
	}
	if err := service.Authorize(ctx, authorization.Subject{UserID: teamUser}, authorization.OrganizationRead, projectB.Scope.ID); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("Authorize(project B) error = %v", err)
	}

	filteredContext := authorization.WithScopeFilter(ctx, filter)
	page, err := organizationService.ListTeams(filteredContext, organization.Pagination{})
	if err != nil {
		t.Fatalf("ListTeams(filtered) error = %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != teamA.ID {
		t.Fatalf("filtered teams = %#v", page)
	}
	if _, err := organizationService.GetTeam(filteredContext, teamB.ID); !errors.Is(err, organization.ErrNotFound) {
		t.Fatalf("GetTeam(out of scope) error = %v", err)
	}
	if _, err := organizationService.GetProject(filteredContext, projectBID); !errors.Is(err, organization.ErrNotFound) {
		t.Fatalf("GetProject(out of scope) error = %v", err)
	}

	if _, err := pool.Exec(ctx, "UPDATE scopes SET status = 'disabled' WHERE id = $1::text", platform.Scope.ID); err != nil {
		t.Fatalf("disable platform scope: %v", err)
	}
	filter, err = service.ScopeFilter(ctx, authorization.Subject{UserID: teamUser}, authorization.OrganizationRead)
	if err != nil {
		t.Fatalf("ScopeFilter(disabled ancestor) error = %v", err)
	}
	if len(filter.ScopeIDs) != 0 {
		t.Fatalf("disabled ancestor filter = %#v, want empty", filter.ScopeIDs)
	}
	if _, err := pool.Exec(ctx, "UPDATE scopes SET status = 'active' WHERE id = $1::text", platform.Scope.ID); err != nil {
		t.Fatalf("restore platform scope: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE scopes SET status = 'disabled' WHERE id = $1::text", teamA.Scope.ID); err != nil {
		t.Fatalf("disable bound team scope: %v", err)
	}
	filter, err = service.ScopeFilter(ctx, authorization.Subject{UserID: teamUser}, authorization.OrganizationRead)
	if err != nil {
		t.Fatalf("ScopeFilter(disabled bound scope) error = %v", err)
	}
	if len(filter.ScopeIDs) != 0 {
		t.Fatalf("disabled bound scope filter = %#v, want empty", filter.ScopeIDs)
	}
}

func TestBootstrapAdminReceivesPlatformAdminBinding(t *testing.T) {
	pool := authorizationIntegrationPool(t)
	ctx := context.Background()
	identityService := identity.NewService(identity.NewStore(pool), 15*time.Minute, 7*24*time.Hour)
	admin, err := identityService.BootstrapAdmin(ctx, identity.BootstrapInput{ID: "bootstrap", Email: "bootstrap@example.com", Password: "T04 integration password"})
	if err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	service := authorization.NewService(authorization.NewStore(pool, authorization.NewMemoryScopeCache()))
	if err := service.EnsureBootstrapAdmin(ctx, admin.ID); err != nil {
		t.Fatalf("EnsureBootstrapAdmin() error = %v", err)
	}
	filter, err := service.ScopeFilter(ctx, authorization.Subject{UserID: admin.ID}, authorization.TeamManage)
	if err != nil {
		t.Fatalf("ScopeFilter(bootstrap admin) error = %v", err)
	}
	if len(filter.ScopeIDs) != 1 {
		t.Fatalf("bootstrap admin team scope filter = %#v", filter.ScopeIDs)
	}
}

func TestRoleSeedAndBindingScopeConstraint(t *testing.T) {
	pool := authorizationIntegrationPool(t)
	ctx := context.Background()
	var roleCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM roles WHERE builtin").Scan(&roleCount); err != nil {
		t.Fatalf("count builtin roles: %v", err)
	}
	if roleCount != 15 {
		t.Fatalf("builtin roles = %d, want 15", roleCount)
	}
	var permissionCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM role_permissions").Scan(&permissionCount); err != nil {
		t.Fatalf("count role permissions: %v", err)
	}
	if permissionCount < 20 {
		t.Fatalf("role permissions = %d, want at least 20", permissionCount)
	}
	var platformScopeID string
	if err := pool.QueryRow(ctx, "SELECT scope_id::text FROM platforms WHERE id = 'default'").Scan(&platformScopeID); err != nil {
		t.Fatalf("find platform scope: %v", err)
	}
	userID := insertUser(t, pool, "scope-constraint@example.com")
	_, err := pool.Exec(ctx, `
		INSERT INTO role_bindings (subject_type, subject_id, role_id, scope_id)
		SELECT 'user', $1::text, role.id, $2::text FROM roles role WHERE role.name = 'ProjectViewer'`, userID, platformScopeID)
	if err == nil {
		t.Fatal("ProjectViewer binding accepted at platform scope")
	}
}

func insertUser(t *testing.T, pool *pgxpool.Pool, email string) string {
	t.Helper()
	var userID string
	if err := pool.QueryRow(context.Background(), "INSERT INTO users (id, email, name, password_hash, password_changed_at) VALUES (gen_random_uuid()::text, $1, $2, 'unused', now()) RETURNING id::text", email, email).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	return userID
}

func bindRole(t *testing.T, pool *pgxpool.Pool, userID, roleName, scopeID string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO role_bindings (subject_type, subject_id, role_id, scope_id)
		SELECT 'user', $1::text, role.id, $3::text FROM roles role WHERE role.name = $2`, userID, roleName, scopeID); err != nil {
		t.Fatalf("bind role: %v", err)
	}
}

func authorizationIntegrationPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("OPSK_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("OPSK_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect integration database: %v", err)
	}
	schema := fmt.Sprintf("authorization_test_%d", time.Now().UnixNano())
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		adminPool.Close()
		t.Fatalf("create integration schema: %v", err)
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		adminPool.Close()
		t.Fatalf("parse integration database config: %v", err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.MaxConns = 6
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		adminPool.Close()
		t.Fatalf("connect integration schema: %v", err)
	}
	if err := migrations.Apply(ctx, pool); err != nil {
		pool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("apply migrations: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = adminPool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
	})
	return pool
}

func TestNotificationRoleGrants(t *testing.T) {
	pool := authorizationIntegrationPool(t)
	ctx := t.Context()
	var root string
	if err := pool.QueryRow(ctx, "SELECT scope_id FROM platforms WHERE id='default'").Scan(&root); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO scopes(id,scope_type,parent_scope_id) VALUES('team','team',$1),('project','project','team'),('other','team',$1)`, root); err != nil {
		t.Fatal(err)
	}
	service := authorization.NewService(authorization.NewStore(pool, nil))
	permissions := []authorization.Permission{
		authorization.NotificationRead, authorization.NotificationChannelManage, authorization.NotificationChannelUse,
		authorization.NotificationRuleManage, authorization.NotificationTest, authorization.NotificationDeliveryRead, authorization.NotificationRetry,
	}
	cases := map[string][]authorization.Permission{
		"TeamAdmin":                      permissions,
		"TeamOperator":                   {authorization.NotificationRead, authorization.NotificationTest, authorization.NotificationDeliveryRead},
		"TeamViewer":                     {authorization.NotificationRead, authorization.NotificationDeliveryRead},
		"TeamNotificationChannelManager": {authorization.NotificationRead, authorization.NotificationChannelManage, authorization.NotificationTest},
		"TeamNotificationRuleManager":    {authorization.NotificationRead, authorization.NotificationChannelUse, authorization.NotificationRuleManage, authorization.NotificationDeliveryRead},
	}
	for name, want := range cases {
		user := insertUser(t, pool, name+"@example.test")
		bindRole(t, pool, user, name, "team")
		for _, permission := range permissions {
			grant, err := service.ScopeFilter(ctx, authorization.Subject{UserID: user}, permission)
			if err != nil {
				t.Fatal(err)
			}
			expected := slices.Contains(want, permission)
			if grant.Allows("team") != expected || grant.Allows("project") != expected || grant.Allows(root) || grant.Allows("other") {
				t.Errorf("%s %s scopes %v", name, permission, grant.ScopeIDs)
			}
		}
	}
}
