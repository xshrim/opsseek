package migrations

import (
	"strings"
	"testing"
)

func TestSingleBaseline(t *testing.T) {
	items, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].version != 1 || items[0].name != "initial" {
		t.Fatal("expected only 0001_initial.sql")
	}
	sql := items[0].sql
	if items[0].checksum != migrationChecksum([]byte(sql)) {
		t.Fatal("incorrect baseline checksum")
	}
	for _, required := range []string{
		"CREATE TABLE task_queue", "PRIMARY KEY (kind, task_id)", "task_queue_available_idx",
		"next_run_at timestamp with time zone", "inspection_tasks_due_idx",
		"inspection_runs_scope_cursor_idx", "inspection_runs_task_scope_cursor_idx", "inspection_run_notifications_rule_cursor_idx",
		"inspection_events_scope_created_idx", "inspection_events_scope_level_cursor_idx", "(scope_id, level, created_at DESC, id DESC)", "'notice'::text",
		"knowledge_source_hash", "knowledge_embedding_provider_id", "knowledge_embedding_model", "knowledge_document_count", "resources_knowledge_source_metadata",
		"CREATE TABLE knowledge_indexes", "CREATE TABLE knowledge_index_jobs", "CREATE TABLE knowledge_chunks", "public.vector(1536)", "USING hnsw", "USING gin",
		"CREATE TABLE engine_execution_models", "CREATE TABLE builtin_skill_catalog", "CREATE TRIGGER observation_event", "diagnosis_causal_chain_jobs",
	} {
		if !strings.Contains(sql, required) {
			t.Errorf("baseline missing %q", required)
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
	end := strings.Index(sql[start:], "\n);")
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
