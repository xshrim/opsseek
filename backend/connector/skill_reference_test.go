package connector

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opsseek/backend/engine"
	"opsseek/backend/resource"
)

// Synthetic credentials only register closures; no tool or network call is executed.
type skillReferenceReader struct{}

func (skillReferenceReader) Get(context.Context, string) (resource.Resource, error) {
	return resource.Resource{}, fmt.Errorf("reference generation must not read resources")
}
func (skillReferenceReader) RevealSecret(context.Context, string) ([]byte, error) {
	return []byte(`{"username":"fixture","password":"fixture"}`), nil
}

// TestBuiltinSkillToolGuidance keeps each single-file built-in skill aligned
// with its native Direct registration without duplicating runtime schemas.
func TestBuiltinSkillToolGuidance(t *testing.T) {
	s := &Service{resources: skillReferenceReader{}}
	type addTool = engineToolAdder
	type resolver = func(context.Context, engine.ContextResource, addTool) error
	resolvers := map[string]resolver{
		"Host": s.resolveHostTools, "Docker": s.resolveDockerTools,
		"Kubernetes": s.resolveKubernetesTools, "PostgreSQL": s.resolvePostgreSQLTools,
		"MySQL": s.resolveMySQLTools, "Oracle": s.resolveOracleTools,
		"OceanBase": s.resolveOceanBaseTools, "MongoDB": s.resolveMongoDBTools,
		"Redis": s.resolveRedisTools, "TongRDS": s.resolveTongRDSTools, "Nacos": s.resolveNacosTools,
		"Kafka": s.resolveKafkaTools, "RocketMQ": s.resolveRocketMQTools, "RabbitMQ": s.resolveRabbitMQTools, "NATS": s.resolveNATSTools,
		"Elasticsearch": s.resolveElasticsearchTools, "MinIO": s.resolveMinIOTools,
		"Repository": func(ctx context.Context, item engine.ContextResource, add addTool) error {
			return s.resolveRepositoryTools(ctx, item, add, func(close func() error) {
				t.Cleanup(func() {
					if err := close(); err != nil {
						t.Error(err)
					}
				})
			})
		},
		"Prometheus": func(_ context.Context, _ engine.ContextResource, add addTool) error {
			add("prometheus_health", nil)
			add("connector.query_metrics", nil)
			add("connector.get_alerts", nil)
			return nil
		},
		"Loki": func(_ context.Context, _ engine.ContextResource, add addTool) error {
			add("loki_health", nil)
			add("connector.query_logs", nil)
			return nil
		},
	}
	for kind, resolve := range resolvers {
		t.Run(kind, func(t *testing.T) {
			item := engine.ContextResource{ID: "reference-only", Kind: kind, Form: "Direct", Config: map[string]any{
				"url": "http://127.0.0.1:1", "host": "127.0.0.1", "database": "fixture", "service_name": "fixture",
			}}
			if kind == "Repository" {
				item.Form = "Git"
				item.Config["url"] = "https://example.invalid/fixture.git"
			}
			definitions := map[string]struct{}{}
			add := engineToolAdder(func(name string, _ func(context.Context, map[string]any) (engine.ToolResult, error)) {
				if _, ok := definitions[name]; ok {
					t.Fatalf("duplicate tool %s", name)
				}
				definitions[name] = struct{}{}
			})
			if err := resolve(context.Background(), item, add); err != nil {
				t.Fatal(err)
			}
			if len(definitions) == 0 {
				t.Fatal("empty native tool reference")
			}
			filename := filepath.Join("..", "skill", "builtin", "packages", strings.ToLower(kind)+"-builtin", "SKILL.md")
			got, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			for name := range definitions {
				if !strings.Contains(string(got), "`"+name+"`") {
					t.Errorf("%s does not document native tool %s", kind, name)
				}
			}
		})
	}
}
