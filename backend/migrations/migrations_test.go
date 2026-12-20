package migrations

import (
	"strings"
	"testing"
)

func TestLoadOrderedMigrations(t *testing.T) {
	items, err := load()
	if err != nil {
		t.Fatalf("load() error = %v", err)
	}
	if len(items) != 25 {
		t.Fatalf("load() returned %d migrations, want baseline and twenty-four forward migrations", len(items))
	}
	if items[0].version != 1 || items[0].name != "initial" {
		t.Fatalf("loaded migrations = %#v, want initial baseline", items)
	}
	if items[1].version != 2 || items[1].name != "inspection_target_states" {
		t.Fatalf("second migration = %#v, want inspection target states", items[1])
	}
	if items[2].version != 3 || items[2].name != "engine_execution_evidence" {
		t.Fatalf("third migration = %#v, want Engine execution evidence", items[2])
	}
	if items[3].version != 4 || items[3].name != "knowledge_index" {
		t.Fatalf("fourth migration = %#v, want knowledge index", items[3])
	}
	if items[4].version != 5 || items[4].name != "knowledge_source_metadata" {
		t.Fatalf("fifth migration = %#v, want knowledge source metadata", items[4])
	}
	if items[5].version != 6 || items[5].name != "knowledge_document_title" {
		t.Fatalf("sixth migration = %#v, want knowledge document title", items[5])
	}
	if items[6].version != 7 || items[6].name != "knowledge_source_types" {
		t.Fatalf("seventh migration = %#v, want knowledge source types", items[6])
	}
	if items[7].version != 8 || items[7].name != "knowledge_source_version" {
		t.Fatalf("eighth migration = %#v, want knowledge source version", items[7])
	}
	if items[8].version != 9 || items[8].name != "remove_diagnosis_full_coverage" {
		t.Fatalf("ninth migration = %#v, want diagnosis full coverage removal", items[8])
	}
	if items[9].version != 10 || items[9].name != "inspection_events" {
		t.Fatalf("tenth migration = %#v, want inspection event terminology", items[9])
	}
	if items[10].version != 11 || items[10].name != "inspection_event_cursor" {
		t.Fatalf("eleventh migration = %#v, want inspection event cursor indexes", items[10])
	}
	if items[11].version != 12 || items[11].name != "inspection_history_cursor" {
		t.Fatalf("twelfth migration = %#v, want inspection history cursor indexes", items[11])
	}
	for index, expected := range []string{"authorization_cache_invalidation", "application_endpoint_freshness", "remove_provider_legacy_fields", "remove_workflow_conditions", "user_page_size_preference", "user_auto_load_more_preference", "workflow_run_lease", "resource_access_revision", "inspection_next_run", "task_queue", "diagnosis_turns"} {
		item := items[index+12]
		if item.name != expected {
			t.Fatalf("migration %d = %#v, want %s", item.version, item, expected)
		}
	}
	for _, expected := range []string{"CREATE TABLE task_queue", "PRIMARY KEY (kind, task_id)", "task_queue_available_idx", "'queued'"} {
		if !strings.Contains(items[21].sql, expected) {
			t.Errorf("task queue migration missing %q", expected)
		}
	}
	for _, expected := range []string{"ADD COLUMN next_run_at timestamptz", "inspection_tasks_due_idx", "WHERE status = 'active' AND deleted_at IS NULL"} {
		if !strings.Contains(items[20].sql, expected) {
			t.Errorf("inspection schedule migration missing %q", expected)
		}
	}
	for _, expected := range []string{
		"inspection_runs_scope_cursor_idx",
		"inspection_runs_task_scope_cursor_idx",
		"inspection_run_notifications_rule_cursor_idx",
	} {
		if !strings.Contains(items[11].sql, expected) {
			t.Errorf("inspection history cursor migration missing %q", expected)
		}
	}
	for _, expected := range []string{
		"DROP INDEX inspection_events_scope_created_idx",
		"CREATE INDEX inspection_events_scope_created_idx",
		"CREATE INDEX inspection_events_scope_level_cursor_idx",
		"(scope_id, created_at DESC, id DESC)",
		"(scope_id, level, created_at DESC, id DESC)",
	} {
		if !strings.Contains(items[10].sql, expected) {
			t.Errorf("inspection event cursor migration missing %q", expected)
		}
	}
	for _, expected := range []string{
		"ALTER TABLE inspection_alerts RENAME TO inspection_events",
		"RENAME COLUMN severity TO level",
		"UPDATE inspection_events SET level = 'notice' WHERE level = 'reminder'",
		"result_level = 'notice' WHERE result_level = 'reminder'",
		"'notice'::text",
	} {
		if !strings.Contains(items[9].sql, expected) {
			t.Errorf("inspection events migration missing %q", expected)
		}
	}
	for _, expected := range []string{"knowledge_source_hash", "knowledge_embedding_provider_id", "knowledge_embedding_model", "knowledge_document_count", "resources_knowledge_source_metadata"} {
		if !strings.Contains(items[4].sql, expected) {
			t.Errorf("knowledge source metadata migration missing %q", expected)
		}
	}
	for _, expected := range []string{"CREATE TABLE knowledge_indexes", "CREATE TABLE knowledge_index_jobs", "CREATE TABLE knowledge_chunks", "public.vector(1536)", "USING hnsw", "USING gin"} {
		if !strings.Contains(items[3].sql, expected) {
			t.Errorf("knowledge index migration missing %q", expected)
		}
	}
	for _, item := range items {
		if item.sql == "" || item.checksum == "" {
			t.Fatalf("migration is missing SQL or checksum: %#v", item)
		}
		if item.checksum != migrationChecksum([]byte(item.sql)) {
			t.Fatalf("migration checksum does not match SQL: %#v", item)
		}
	}
}

func TestInitialSkillCatalogUsesStandardSkillID(t *testing.T) {
	items, err := load()
	if err != nil {
		t.Fatal(err)
	}
	sql := items[0].sql
	for _, expected := range []string{
		"ALTER TABLE ONLY skills",
		"ADD CONSTRAINT skills_pkey PRIMARY KEY (id)",
	} {
		if !strings.Contains(sql, expected) {
			t.Errorf("initial skill catalog missing %q", expected)
		}
	}
	start := strings.Index(sql, "CREATE TABLE skills (")
	if start < 0 {
		t.Fatal("skills table definition is missing")
	}
	end := strings.Index(sql[start:], "\n);\n\nCREATE TABLE teams")
	if end < 0 {
		t.Fatal("skills table definition is incomplete")
	}
	if strings.Contains(sql[start:start+end], "identifier") {
		t.Error("skills table still defines obsolete identifier")
	}
}

func TestMongoDBResourceSchema(t *testing.T) {
	items, err := load()
	if err != nil {
		t.Fatal(err)
	}
	sql := items[0].sql
	mongoIndex := strings.Index(sql, "'MongoDB'")
	if mongoIndex < 0 {
		t.Fatal("MongoDB schema missing")
	}
	start := strings.LastIndex(sql[:mongoIndex], "INSERT INTO resource_schemas")
	if start < 0 {
		t.Fatal("MongoDB schema missing")
	}
	end := strings.Index(sql[start:], "\n")
	if end < 0 {
		t.Fatal("MongoDB schema missing")
	}
	mongo := sql[start : start+end]
	for _, expected := range []string{"\"port\": {\"type\": \"integer\", \"title\": \"端口\", \"default\": 27017", "\"username\": {\"type\": \"string\", \"title\": \"用户名\", \"sensitive\": true}", "\"password\": {\"type\": \"string\", \"title\": \"密码\", \"sensitive\": true}", "MongoDB 文档数据库资源，支持 Direct 和 Agent 只读诊断工具。"} {
		if !strings.Contains(mongo, expected) {
			t.Errorf("MongoDB schema missing %q", expected)
		}
	}
	if strings.Contains(mongo, "\"required\"") {
		t.Error("MongoDB schema still requires host")
	}
}

func TestEndpointResourceSchemasAllowTimeoutSeconds(t *testing.T) {
	items, err := load()
	if err != nil {
		t.Fatal(err)
	}
	sql := items[0].sql
	for _, kind := range []string{
		"Kubernetes", "Nacos", "Prometheus", "Loki", "Tempo", "Jaeger", "Skywalking", "Alertmanager",
		"PostgreSQL", "Oracle", "RabbitMQ", "NATS", "MinIO", "MySQL", "Redis", "Kafka", "RocketMQ",
	} {
		var schema string
		for _, line := range strings.Split(sql, "\n") {
			if strings.Contains(line, "INSERT INTO resource_schemas") && strings.Contains(line, "'"+kind+"', 1,") {
				schema = line
				break
			}
		}
		if schema == "" {
			t.Errorf("%s schema missing", kind)
			continue
		}
		if !strings.Contains(schema, "\"timeout_seconds\"") {
			t.Errorf("%s schema does not allow timeout_seconds", kind)
		}
	}
}

func TestBaselineDefinesLatestColumnsWithoutIncrementalChanges(t *testing.T) {
	items, err := load()
	if err != nil {
		t.Fatal(err)
	}
	sql := items[0].sql
	for _, forbidden := range []string{"ADD COLUMN", "DROP COLUMN", "Consolidated from", "UPDATE resource_schemas", "UPDATE resources", "UPDATE diagnosis_sessions", "listening_address"} {
		if strings.Contains(sql, forbidden) {
			t.Errorf("baseline contains historical change %q", forbidden)
		}
	}
	for _, expected := range []string{"CREATE TABLE project_topology_annotations", "CREATE TABLE project_topology_positions", "CREATE TABLE project_topology_edges", "scope_shared boolean", "collaboration smallint", "lease_owner text", "endpoints text[] DEFAULT '{}'::text[] NOT NULL", "endpoints_pending boolean DEFAULT true NOT NULL", "\"default\": 2883", "'Elasticsearch'", "Elasticsearch 文档数据库资源，支持集群、索引和分片诊断。", "'MongoDB'"} {
		if !strings.Contains(sql, expected) {
			t.Errorf("baseline missing final definition %q", expected)
		}
	}
}
