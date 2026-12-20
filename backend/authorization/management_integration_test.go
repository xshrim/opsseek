//go:build integration

package authorization_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/identity"
	"opsseek/backend/organization"
	"opsseek/backend/resource"
)

func TestGroupRoleBindingAndEscalationBoundary(t *testing.T) {
	pool := authorizationIntegrationPool(t)
	ctx := context.Background()
	org := organization.NewService(organization.NewStore(pool))
	platform, err := org.GetPlatform(ctx)
	if err != nil {
		t.Fatalf("GetPlatform() error = %v", err)
	}
	team, err := org.CreateTeam(ctx, organization.CreateTeamInput{Name: "Managed Team"})
	if err != nil {
		t.Fatalf("CreateTeam() error = %v", err)
	}
	project, err := org.CreateProject(ctx, organization.CreateProjectInput{TeamID: team.ID, Name: "Managed Project", ID: "managed-project", ImportanceLevel: "ITP4"})
	if err != nil {
		t.Fatalf("CreateProject() error = %v", err)
	}

	identityService := identity.NewService(identity.NewStore(pool), 15*time.Minute, 7*24*time.Hour)
	admin, err := identityService.BootstrapAdmin(ctx, identity.BootstrapInput{ID: "t05-platform", Email: "t05-platform@example.com", Password: "T05 integration password"})
	if err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	authorizationService := authorization.NewService(authorization.NewStore(pool, authorization.NewMemoryScopeCache()))
	if err := authorizationService.EnsureBootstrapAdmin(ctx, admin.ID); err != nil {
		t.Fatalf("EnsureBootstrapAdmin() error = %v", err)
	}
	managedUser := insertUser(t, pool, "t05-managed@example.com")
	teamAdmin := insertUser(t, pool, "t05-team-admin@example.com")
	bindRole(t, pool, teamAdmin, "TeamAdmin", team.Scope.ID)

	auditService := audit.NewService(audit.NewStore(pool))
	management := authorization.NewManagementService(authorization.NewManagementStore(pool), authorizationService, auditService)
	group, err := management.CreateGroup(ctx, admin.ID, authorization.CreateGroupInput{ScopeID: team.Scope.ID, Name: "Read only", Description: "T05 group"}, authorizationEvent(admin.ID))
	if err != nil {
		t.Fatalf("CreateGroup() error = %v", err)
	}
	if _, err := management.AddGroupMember(ctx, admin.ID, group.ID, managedUser, authorizationEvent(admin.ID)); err != nil {
		t.Fatalf("AddGroupMember() error = %v", err)
	}
	roles, err := management.ListRoles(ctx, admin.ID)
	if err != nil {
		t.Fatalf("ListRoles() error = %v", err)
	}
	var teamViewerID string
	for _, role := range roles {
		if role.Name == "TeamViewer" {
			teamViewerID = role.ID
		}
	}
	if teamViewerID == "" {
		t.Fatal("TeamViewer role was not returned")
	}
	beforeBinding, err := authorizationService.ScopeFilter(ctx, authorization.Subject{UserID: managedUser}, authorization.OrganizationRead)
	if err != nil {
		t.Fatalf("ScopeFilter(before binding) error = %v", err)
	}
	if len(beforeBinding.ScopeIDs) != 0 {
		t.Fatalf("before binding filter = %#v, want empty", beforeBinding.ScopeIDs)
	}
	if _, err := management.CreateRoleBinding(ctx, admin.ID, authorization.GrantRoleInput{SubjectType: "group", SubjectID: group.ID, RoleID: teamViewerID, ScopeID: team.Scope.ID}, authorizationEvent(admin.ID)); err != nil {
		t.Fatalf("CreateRoleBinding() error = %v", err)
	}
	for _, test := range []struct {
		page   int
		search string
		want   int64
		count  int
	}{{1, "", 2, 1}, {2, "", 2, 1}, {3, "", 2, 0}, {1, "T05-MANAGED", 1, 1}} {
		page, total, err := management.ListManagedUsers(ctx, teamAdmin, test.search, test.page, 1)
		if err != nil || total != test.want || len(page) != test.count {
			t.Fatalf("query %+v returned %v total=%d err=%v", test, page, total, err)
		}
		if len(page) == 1 && page[0].CanManage != (page[0].ID == managedUser) {
			t.Fatalf("unexpected management grant: %+v", page)
		}
	}
	if canManage, err := management.CanManageUser(ctx, teamAdmin, managedUser); err != nil || !canManage {
		t.Fatalf("CanManageUser(team admin, managed user) = %v, %v; want true", canManage, err)
	}
	if canManage, err := management.CanManageUser(ctx, teamAdmin, teamAdmin); err != nil || canManage {
		t.Fatalf("CanManageUser(team admin, self) = %v, %v; want false", canManage, err)
	}
	filter, err := authorizationService.ScopeFilter(ctx, authorization.Subject{UserID: managedUser}, authorization.OrganizationRead)
	if err != nil {
		t.Fatalf("ScopeFilter(group member) error = %v", err)
	}
	if !filter.Allows(platform.Scope.ID) || !filter.Allows(team.Scope.ID) || !filter.Allows(project.Scope.ID) {
		t.Fatalf("group member filter = %#v", filter.ScopeIDs)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET status = 'disabled' WHERE id = $1::text", managedUser); err != nil {
		t.Fatalf("disable grouped user: %v", err)
	}
	filter, err = authorizationService.ScopeFilter(ctx, authorization.Subject{UserID: managedUser}, authorization.OrganizationRead)
	if err != nil {
		t.Fatalf("ScopeFilter(disabled grouped user) error = %v", err)
	}
	if len(filter.ScopeIDs) != 0 {
		t.Fatalf("disabled grouped user filter = %#v, want empty", filter.ScopeIDs)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET status = 'active' WHERE id = $1::text", managedUser); err != nil {
		t.Fatalf("restore grouped user: %v", err)
	}

	var platformAdminRoleID string
	for _, role := range roles {
		if role.Name == "PlatformAdmin" {
			platformAdminRoleID = role.ID
		}
	}
	if _, err := management.CreateRoleBinding(ctx, teamAdmin, authorization.GrantRoleInput{SubjectType: "user", SubjectID: managedUser, RoleID: platformAdminRoleID, ScopeID: platform.Scope.ID}, authorizationEvent(teamAdmin)); !errors.Is(err, authorization.ErrGrantNotAllowed) {
		t.Fatalf("team admin platform grant error = %v, want ErrGrantNotAllowed", err)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE action IN ('group.create', 'group.member.add', 'role_binding.create')").Scan(&auditCount); err != nil {
		t.Fatalf("count management audit events: %v", err)
	}
	if auditCount != 3 {
		t.Fatalf("management audit events = %d, want 3", auditCount)
	}
	// A higher role inherited through another group must block both list and single-user management.
	privileged, err := management.CreateGroup(ctx, admin.ID, authorization.CreateGroupInput{ScopeID: platform.Scope.ID, Name: "Platform operators"}, authorizationEvent(admin.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := management.AddGroupMember(ctx, admin.ID, privileged.ID, managedUser, authorizationEvent(admin.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := management.CreateRoleBinding(ctx, admin.ID, authorization.GrantRoleInput{SubjectType: "group", SubjectID: privileged.ID, RoleID: platformAdminRoleID, ScopeID: platform.Scope.ID}, authorizationEvent(admin.ID)); err != nil {
		t.Fatal(err)
	}
	users, total, err := management.ListManagedUsers(ctx, teamAdmin, "t05-managed", 1, 1)
	if err != nil || total != 1 || len(users) != 1 || users[0].CanManage {
		t.Fatalf("inherited platform access not protected: %+v %d %v", users, total, err)
	}
	if allowed, err := management.CanManageUser(ctx, teamAdmin, managedUser); err != nil || allowed {
		t.Fatalf("single user access = %v, %v", allowed, err)
	}
}

func TestResourceRoleRequiresProjectAccessAndInvalidatesCache(t *testing.T) {
	pool := authorizationIntegrationPool(t)
	ctx := context.Background()
	organizations := organization.NewService(organization.NewStore(pool))
	team, err := organizations.CreateTeam(ctx, organization.CreateTeamInput{Name: "Resource Team"})
	if err != nil {
		t.Fatalf("CreateTeam() error = %v", err)
	}
	project, err := organizations.CreateProject(ctx, organization.CreateProjectInput{TeamID: team.ID, Name: "Resource Project", ID: "resource-project", ImportanceLevel: "ITP4"})
	if err != nil {
		t.Fatalf("CreateProject() error = %v", err)
	}
	managedResource, err := resource.NewService(resource.NewStore(pool), nil).Create(ctx, resource.CreateInput{
		ScopeID: project.Scope.ID,
		Kind:    "Host",
		Name:    "orders",
		Config:  map[string]any{"host": "127.0.0.1", "port": 22, "username": "root", "auth_method": "password", "password": "test"},
	})
	if err != nil {
		t.Fatalf("Create(Host) error = %v", err)
	}
	platform, err := organizations.GetPlatform(ctx)
	if err != nil {
		t.Fatalf("GetPlatform() error = %v", err)
	}
	platformResource, err := resource.NewService(resource.NewStore(pool), nil).Create(ctx, resource.CreateInput{
		ScopeID: platform.Scope.ID,
		Kind:    "Host",
		Name:    "platform-tooling",
		Config:  map[string]any{"host": "127.0.0.1", "port": 22, "username": "root", "auth_method": "password", "password": "test"},
	})
	if err != nil {
		t.Fatalf("Create(platform Host) error = %v", err)
	}
	teamResource, err := resource.NewService(resource.NewStore(pool), nil).Create(ctx, resource.CreateInput{
		ScopeID: team.Scope.ID,
		Kind:    "Host",
		Name:    "team-tooling",
		Config:  map[string]any{"host": "127.0.0.1", "port": 22, "username": "root", "auth_method": "password", "password": "test"},
	})
	if err != nil {
		t.Fatalf("Create(team Host) error = %v", err)
	}

	identityService := identity.NewService(identity.NewStore(pool), 15*time.Minute, 7*24*time.Hour)
	admin, err := identityService.BootstrapAdmin(ctx, identity.BootstrapInput{ID: "resource-admin", Email: "resource-admin@example.com", Password: "T08 integration password"})
	if err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	authorizationService := authorization.NewService(authorization.NewStore(pool, authorization.NewMemoryScopeCache()))
	if err := authorizationService.EnsureBootstrapAdmin(ctx, admin.ID); err != nil {
		t.Fatalf("EnsureBootstrapAdmin() error = %v", err)
	}
	memberID := insertUser(t, pool, "resource-member@example.com")
	platformViewerID := insertUser(t, pool, "resource-platform-viewer@example.com")
	teamViewerID := insertUser(t, pool, "resource-team-viewer@example.com")
	management := authorization.NewManagementService(authorization.NewManagementStore(pool), authorizationService, audit.NewService(audit.NewStore(pool)))

	resourceRoles, err := management.ListResourceRoles(ctx, admin.ID)
	if err != nil {
		t.Fatalf("ListResourceRoles() error = %v", err)
	}
	resourceOperatorID := findResourceRoleID(t, resourceRoles, "ResourceOperator")
	grant := authorization.GrantResourceRoleInput{SubjectType: "user", SubjectID: memberID, RoleID: resourceOperatorID, ResourceID: managedResource.ID}
	if _, err := management.CreateResourceRoleBinding(ctx, admin.ID, grant, authorizationEvent(admin.ID)); !errors.Is(err, authorization.ErrInvalidInput) {
		t.Fatalf("resource grant without project viewer error = %v, want ErrInvalidInput", err)
	}

	roles, err := management.ListRoles(ctx, admin.ID)
	if err != nil {
		t.Fatalf("ListRoles() error = %v", err)
	}
	for _, role := range roles {
		if role.Name == "ProjectMember" {
			t.Fatal("ProjectMember role was returned after migration")
		}
	}
	projectViewerID := findRoleID(t, roles, "ProjectViewer")
	platformViewerRoleID := findRoleID(t, roles, "PlatformViewer")
	teamViewerRoleID := findRoleID(t, roles, "TeamViewer")
	if _, err := management.CreateRoleBinding(ctx, admin.ID, authorization.GrantRoleInput{
		SubjectType: "user", SubjectID: memberID, RoleID: projectViewerID, ScopeID: project.Scope.ID,
	}, authorizationEvent(admin.ID)); err != nil {
		t.Fatalf("CreateRoleBinding(ProjectViewer) error = %v", err)
	}
	if _, err := management.CreateRoleBinding(ctx, admin.ID, authorization.GrantRoleInput{
		SubjectType: "user", SubjectID: platformViewerID, RoleID: platformViewerRoleID, ScopeID: platform.Scope.ID,
	}, authorizationEvent(admin.ID)); err != nil {
		t.Fatalf("CreateRoleBinding(PlatformViewer) error = %v", err)
	}
	if _, err := management.CreateRoleBinding(ctx, admin.ID, authorization.GrantRoleInput{
		SubjectType: "user", SubjectID: teamViewerID, RoleID: teamViewerRoleID, ScopeID: team.Scope.ID,
	}, authorizationEvent(admin.ID)); err != nil {
		t.Fatalf("CreateRoleBinding(TeamViewer) error = %v", err)
	}
	if _, err := management.CreateResourceRoleBinding(ctx, admin.ID, authorization.GrantResourceRoleInput{
		SubjectType: "user", SubjectID: platformViewerID, RoleID: resourceOperatorID, ResourceID: platformResource.ID,
	}, authorizationEvent(admin.ID)); err != nil {
		t.Fatalf("CreateResourceRoleBinding(platform viewer) error = %v", err)
	}
	if _, err := management.CreateResourceRoleBinding(ctx, admin.ID, authorization.GrantResourceRoleInput{
		SubjectType: "user", SubjectID: teamViewerID, RoleID: resourceOperatorID, ResourceID: teamResource.ID,
	}, authorizationEvent(admin.ID)); err != nil {
		t.Fatalf("CreateResourceRoleBinding(team viewer) error = %v", err)
	}
	if _, err := management.CreateResourceRoleBinding(ctx, admin.ID, authorization.GrantResourceRoleInput{
		SubjectType: "user", SubjectID: memberID, RoleID: resourceOperatorID, ResourceID: platformResource.ID,
	}, authorizationEvent(admin.ID)); err != nil {
		t.Fatalf("platform resource grant to project viewer error = %v", err)
	}
	before, err := authorizationService.ResourceFilter(ctx, authorization.Subject{UserID: memberID}, authorization.ResourceUpdate)
	if err != nil || len(before.ScopeIDs) != 0 || len(before.ResourceIDs) != 0 {
		t.Fatalf("resource update filter before explicit grant = %#v, %v", before, err)
	}
	binding, err := management.CreateResourceRoleBinding(ctx, admin.ID, grant, authorizationEvent(admin.ID))
	if err != nil {
		t.Fatalf("CreateResourceRoleBinding() error = %v", err)
	}
	readFilter, err := authorizationService.ResourceFilter(ctx, authorization.Subject{UserID: memberID}, authorization.ResourceRead)
	if err != nil || !readFilter.Allows(project.Scope.ID, managedResource.ID) {
		t.Fatalf("project viewer read filter = %#v, %v", readFilter, err)
	}
	afterCreate, err := authorizationService.ResourceFilter(ctx, authorization.Subject{UserID: memberID}, authorization.ResourceUpdate)
	if err != nil || len(afterCreate.ScopeIDs) != 0 || len(afterCreate.ResourceIDs) != 0 {
		t.Fatalf("resource update filter after operator grant = %#v, %v", afterCreate, err)
	}
	viewerUse, err := authorizationService.ResourceFilter(ctx, authorization.Subject{UserID: memberID}, authorization.ResourceUse)
	if err != nil || !viewerUse.Allows(platform.Scope.ID, platformResource.ID) || !viewerUse.Allows(project.Scope.ID, managedResource.ID) {
		t.Fatalf("project viewer resource use filter = %#v, %v", viewerUse, err)
	}
	hot := authorization.NewService(authorization.NewStore(pool, authorization.NewPostgresScopeCache(pool)))
	subject := authorization.Subject{UserID: memberID}
	if _, err := hot.ResourceFilter(ctx, subject, authorization.ResourceUse); err != nil {
		t.Fatal(err)
	}
	n := pool.Stat().AcquireCount()
	got, err := hot.ResourceFilter(ctx, subject, authorization.ResourceUse)
	if err != nil || !got.Allows(project.Scope.ID, managedResource.ID) || pool.Stat().AcquireCount()-n != 1 {
		t.Fatalf("hot resource filter: %v, error %v, acquisitions %d", got, err, pool.Stat().AcquireCount()-n)
	}
	resourceAdminID := findResourceRoleID(t, resourceRoles, "ResourceAdmin")
	if _, err := management.CreateResourceRoleBinding(ctx, admin.ID, authorization.GrantResourceRoleInput{
		SubjectType: "user", SubjectID: memberID, RoleID: resourceAdminID, ResourceID: managedResource.ID,
	}, authorizationEvent(admin.ID)); !errors.Is(err, authorization.ErrGrantNotAllowed) {
		t.Fatalf("project viewer resource admin grant = %v, want ErrGrantNotAllowed", err)
	}
	if err := management.DeleteResourceRoleBinding(ctx, admin.ID, binding.ID, authorizationEvent(admin.ID)); err != nil {
		t.Fatalf("DeleteResourceRoleBinding() error = %v", err)
	}
	revoked, err := hot.ResourceFilter(ctx, subject, authorization.ResourceUse)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got.ResourceIDs, managedResource.ID) || slices.Contains(revoked.ResourceIDs, managedResource.ID) {
		t.Fatalf("explicit resource grant not invalidated: %v -> %v", got.ResourceIDs, revoked.ResourceIDs)
	}
	afterDelete, err := authorizationService.ResourceFilter(ctx, authorization.Subject{UserID: memberID}, authorization.ResourceUpdate)
	if err != nil || len(afterDelete.ScopeIDs) != 0 || len(afterDelete.ResourceIDs) != 0 {
		t.Fatalf("resource update filter after delete = %#v, %v", afterDelete, err)
	}
}

func TestRoleGrantHierarchy(t *testing.T) {
	pool := authorizationIntegrationPool(t)
	ctx := context.Background()
	org := organization.NewService(organization.NewStore(pool))
	platform, err := org.GetPlatform(ctx)
	if err != nil {
		t.Fatalf("GetPlatform() error = %v", err)
	}
	team, err := org.CreateTeam(ctx, organization.CreateTeamInput{Name: "Hierarchy Team"})
	if err != nil {
		t.Fatalf("CreateTeam() error = %v", err)
	}
	project, err := org.CreateProject(ctx, organization.CreateProjectInput{TeamID: team.ID, Name: "Hierarchy Project", ID: "hierarchy-project", ImportanceLevel: "ITP4"})
	if err != nil {
		t.Fatalf("CreateProject() error = %v", err)
	}

	identityService := identity.NewService(identity.NewStore(pool), 15*time.Minute, 7*24*time.Hour)
	platformAdmin, err := identityService.BootstrapAdmin(ctx, identity.BootstrapInput{ID: "hierarchy-platform", Email: "hierarchy-platform@example.com", Password: "Hierarchy integration password"})
	if err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	authorizationService := authorization.NewService(authorization.NewStore(pool, authorization.NewMemoryScopeCache()))
	if err := authorizationService.EnsureBootstrapAdmin(ctx, platformAdmin.ID); err != nil {
		t.Fatalf("EnsureBootstrapAdmin() error = %v", err)
	}
	teamAdmin := insertUser(t, pool, "hierarchy-team@example.com")
	projectAdmin := insertUser(t, pool, "hierarchy-project@example.com")
	bindRole(t, pool, teamAdmin, "TeamAdmin", team.Scope.ID)
	bindRole(t, pool, projectAdmin, "ProjectAdmin", project.Scope.ID)
	management := authorization.NewManagementService(authorization.NewManagementStore(pool), authorizationService, nil)
	roles, err := management.ListRoles(ctx, platformAdmin.ID)
	if err != nil {
		t.Fatalf("ListRoles() error = %v", err)
	}
	platformViewer := findRoleID(t, roles, "PlatformViewer")
	teamViewer := findRoleID(t, roles, "TeamViewer")
	projectViewer := findRoleID(t, roles, "ProjectViewer")

	for _, grant := range []struct {
		roleID  string
		scopeID string
	}{{platformViewer, platform.Scope.ID}, {teamViewer, team.Scope.ID}, {projectViewer, project.Scope.ID}} {
		if err := management.ValidateRoleGrants(ctx, platformAdmin.ID, grant.scopeID, []string{grant.roleID}); err != nil {
			t.Fatalf("platform administrator grant at %s = %v", grant.scopeID, err)
		}
	}
	if err := management.ValidateRoleGrants(ctx, teamAdmin, team.Scope.ID, []string{teamViewer}); err != nil {
		t.Fatalf("team administrator team grant = %v", err)
	}
	if err := management.ValidateRoleGrants(ctx, teamAdmin, project.Scope.ID, []string{projectViewer}); err != nil {
		t.Fatalf("team administrator project grant = %v", err)
	}
	if err := management.ValidateRoleGrants(ctx, teamAdmin, platform.Scope.ID, []string{platformViewer}); !errors.Is(err, authorization.ErrGrantNotAllowed) {
		t.Fatalf("team administrator platform grant = %v, want ErrGrantNotAllowed", err)
	}
	if err := management.ValidateRoleGrants(ctx, projectAdmin, project.Scope.ID, []string{projectViewer}); err != nil {
		t.Fatalf("project administrator viewer grant = %v", err)
	}
	if err := management.ValidateRoleGrants(ctx, projectAdmin, team.Scope.ID, []string{teamViewer}); !errors.Is(err, authorization.ErrGrantNotAllowed) {
		t.Fatalf("project administrator team grant = %v, want ErrGrantNotAllowed", err)
	}
}

func TestReadableHierarchyIncludesAllRoleLevels(t *testing.T) {
	pool := authorizationIntegrationPool(t)
	ctx := context.Background()
	org := organization.NewService(organization.NewStore(pool))
	platform, err := org.GetPlatform(ctx)
	if err != nil {
		t.Fatalf("GetPlatform() error = %v", err)
	}
	teamA, err := org.CreateTeam(ctx, organization.CreateTeamInput{Name: "Readable Team A"})
	if err != nil {
		t.Fatalf("CreateTeam(A) error = %v", err)
	}
	teamB, err := org.CreateTeam(ctx, organization.CreateTeamInput{Name: "Readable Team B"})
	if err != nil {
		t.Fatalf("CreateTeam(B) error = %v", err)
	}
	projectA, err := org.CreateProject(ctx, organization.CreateProjectInput{TeamID: teamA.ID, Name: "Readable Project A", ID: "readable-project-a", ImportanceLevel: "ITP4"})
	if err != nil {
		t.Fatalf("CreateProject(A) error = %v", err)
	}
	projectB, err := org.CreateProject(ctx, organization.CreateProjectInput{TeamID: teamB.ID, Name: "Readable Project B", ID: "readable-project-b", ImportanceLevel: "ITP4"})
	if err != nil {
		t.Fatalf("CreateProject(B) error = %v", err)
	}

	platformActors := []string{
		insertUser(t, pool, "readable-platform-admin@example.com"),
		insertUser(t, pool, "readable-platform-operator@example.com"),
		insertUser(t, pool, "readable-platform-viewer@example.com"),
	}
	for index, roleName := range []string{"PlatformAdmin", "PlatformOperator", "PlatformViewer"} {
		bindRole(t, pool, platformActors[index], roleName, platform.Scope.ID)
	}
	teamActors := []string{
		insertUser(t, pool, "readable-team-admin@example.com"),
		insertUser(t, pool, "readable-team-operator@example.com"),
		insertUser(t, pool, "readable-team-viewer@example.com"),
	}
	for index, roleName := range []string{"TeamAdmin", "TeamOperator", "TeamViewer"} {
		bindRole(t, pool, teamActors[index], roleName, teamA.Scope.ID)
	}
	projectActors := []string{
		insertUser(t, pool, "readable-project-admin@example.com"),
		insertUser(t, pool, "readable-project-operator@example.com"),
		insertUser(t, pool, "readable-project-viewer@example.com"),
	}
	for index, roleName := range []string{"ProjectAdmin", "ProjectOperator", "ProjectViewer"} {
		bindRole(t, pool, projectActors[index], roleName, projectA.Scope.ID)
	}
	teamBMember := insertUser(t, pool, "readable-team-b-member@example.com")
	bindRole(t, pool, teamBMember, "TeamViewer", teamB.Scope.ID)

	authorizationService := authorization.NewService(authorization.NewStore(pool, authorization.NewMemoryScopeCache()))
	for _, actorID := range platformActors {
		filter, filterErr := authorizationService.ScopeFilter(ctx, authorization.Subject{UserID: actorID}, authorization.ResourceRead)
		if filterErr != nil || !filter.Allows(platform.Scope.ID) || !filter.Allows(teamA.Scope.ID) || !filter.Allows(projectA.Scope.ID) || !filter.Allows(teamB.Scope.ID) || !filter.Allows(projectB.Scope.ID) {
			t.Fatalf("platform readable scope filter = %#v, %v", filter, filterErr)
		}
	}
	for _, actorID := range teamActors {
		filter, filterErr := authorizationService.ScopeFilter(ctx, authorization.Subject{UserID: actorID}, authorization.ResourceRead)
		if filterErr != nil || !filter.Allows(teamA.Scope.ID) || !filter.Allows(projectA.Scope.ID) || filter.Allows(teamB.Scope.ID) || filter.Allows(projectB.Scope.ID) {
			t.Fatalf("team readable scope filter = %#v, %v", filter, filterErr)
		}
	}
	for _, actorID := range projectActors {
		filter, filterErr := authorizationService.ScopeFilter(ctx, authorization.Subject{UserID: actorID}, authorization.ResourceRead)
		if filterErr != nil || !filter.Allows(projectA.Scope.ID) || filter.Allows(teamA.Scope.ID) || filter.Allows(projectB.Scope.ID) {
			t.Fatalf("project readable scope filter = %#v, %v", filter, filterErr)
		}
	}

	management := authorization.NewManagementService(authorization.NewManagementStore(pool), authorizationService, nil)
	for _, actorID := range platformActors {
		roles, roleErr := management.ListRoles(ctx, actorID)
		if roleErr != nil || !hasRoleNamed(roles, "PlatformViewer") || !hasRoleNamed(roles, "TeamViewer") || !hasRoleNamed(roles, "ProjectViewer") {
			t.Fatalf("platform role catalog = %#v, %v", roles, roleErr)
		}
	}
	for _, actorID := range teamActors {
		roles, roleErr := management.ListRoles(ctx, actorID)
		if roleErr != nil || hasRoleNamed(roles, "PlatformViewer") || !hasRoleNamed(roles, "TeamViewer") || !hasRoleNamed(roles, "ProjectViewer") {
			t.Fatalf("team role catalog = %#v, %v", roles, roleErr)
		}
	}
	for _, actorID := range projectActors {
		roles, roleErr := management.ListRoles(ctx, actorID)
		if roleErr != nil || hasRoleNamed(roles, "PlatformViewer") || hasRoleNamed(roles, "TeamViewer") || !hasRoleNamed(roles, "ProjectViewer") {
			t.Fatalf("project role catalog = %#v, %v", roles, roleErr)
		}
	}
	visibleUsers, _, err := management.ListManagedUsers(ctx, platformActors[2], "", 1, 200)
	if err != nil || !containsUserID(visibleUsers, teamBMember) {
		t.Fatalf("platform viewer visible users = %#v, %v", visibleUsers, err)
	}
	visibleUsers, _, err = management.ListManagedUsers(ctx, teamActors[2], "", 1, 200)
	if err != nil || containsUserID(visibleUsers, teamBMember) || containsUserID(visibleUsers, platformActors[2]) {
		t.Fatalf("team viewer visible users = %#v, %v", visibleUsers, err)
	}
	visibleUsers, _, err = management.ListManagedUsers(ctx, projectActors[2], "", 1, 200)
	if err != nil || containsUserID(visibleUsers, teamActors[2]) || containsUserID(visibleUsers, platformActors[2]) {
		t.Fatalf("project viewer visible users = %#v, %v", visibleUsers, err)
	}
}

func containsUserID(userIDs []authorization.ManagedUser, target string) bool {
	for _, userID := range userIDs {
		if userID.ID == target {
			return true
		}
	}
	return false
}

func hasRoleNamed(roles []authorization.RoleDefinition, target string) bool {
	for _, role := range roles {
		if role.Name == target {
			return true
		}
	}
	return false
}

func findRoleID(t *testing.T, roles []authorization.RoleDefinition, name string) string {
	t.Helper()
	for _, role := range roles {
		if role.Name == name {
			return role.ID
		}
	}
	t.Fatalf("role %q was not returned", name)
	return ""
}

func findResourceRoleID(t *testing.T, roles []authorization.ResourceRoleDefinition, name string) string {
	t.Helper()
	for _, role := range roles {
		if role.Name == name {
			return role.ID
		}
	}
	t.Fatalf("resource role %q was not returned", name)
	return ""
}

func authorizationEvent(actorID string) audit.Event {
	return audit.Event{ActorUserID: actorID, RequestID: "t05-test", ClientIP: "192.0.2.50"}
}
