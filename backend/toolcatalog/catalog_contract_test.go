package toolcatalog

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestToolCatalogDocumentsAvailableToolGroups(t *testing.T) {
	groups := List()
	groupNames := make(map[string]bool, len(groups))
	toolNames := make(map[string]bool)
	wantGroups := []string{"Application", "Host", "Docker", "Kubernetes", "Prometheus", "Loki", "PostgreSQL", "MySQL", "Oracle", "OceanBase", "MongoDB", "Redis", "TongRDS", "Nacos", "代码库", "Kafka", "RocketMQ", "RabbitMQ", "NATS", "Elasticsearch", "MinIO"}
	for _, group := range groups {
		if group.Object == "" || groupNames[group.Object] {
			t.Fatalf("empty or duplicate tool group %q", group.Object)
		}
		groupNames[group.Object] = true
		if len(group.Tools) == 0 {
			t.Errorf("tool group %q is empty", group.Object)
		}
		for _, item := range group.Tools {
			if item.Name == "" || toolNames[item.Name] {
				t.Errorf("empty or duplicate tool name %q", item.Name)
			}
			toolNames[item.Name] = true
			if item.ShortDescription == "" || len([]rune(item.ShortDescription)) > 160 || strings.ContainsAny(item.ShortDescription, "\n\r") {
				t.Errorf("tool %s has a non-brief label %q", item.Name, item.ShortDescription)
			}
			for _, section := range []string{"简短描述：", "出参说明：", "使用方法：", "其他说明："} {
				if !strings.Contains(item.Description, section) {
					t.Errorf("tool %s description is missing %s", item.Name, section)
				}
			}
			var schema struct {
				Required   []string                  `json:"required"`
				Properties map[string]map[string]any `json:"properties"`
			}
			if err := json.Unmarshal(item.InputSchema, &schema); err != nil {
				t.Errorf("tool %s has invalid input schema: %v", item.Name, err)
				continue
			}
			for name, property := range schema.Properties {
				if name == "__required" {
					t.Errorf("tool %s leaks an internal required-fields marker", item.Name)
				}
				if strings.TrimSpace(name) == "" || strings.TrimSpace(anyString(property["description"])) == "" {
					t.Errorf("tool %s input %q needs a parameter description", item.Name, name)
				}
			}
		}
	}
	for _, test := range []struct {
		tool, required string
	}{
		{tool: "repository_file", required: "file_path"},
		{tool: "nacos_config_detail", required: "data_id"},
	} {
		found := false
		for _, group := range groups {
			for _, item := range group.Tools {
				if item.Name != test.tool {
					continue
				}
				found = true
				var schema struct {
					Required []string `json:"required"`
				}
				if err := json.Unmarshal(item.InputSchema, &schema); err != nil {
					t.Fatal(err)
				}
				if !slices.Contains(schema.Required, test.required) {
					t.Errorf("tool %s required fields = %v, want %s", item.Name, schema.Required, test.required)
				}
			}
		}
		if !found {
			t.Errorf("tool catalog missing %s", test.tool)
		}
	}
	for _, name := range wantGroups {
		if !groupNames[name] {
			t.Errorf("tool catalog is missing group %q", name)
		}
	}
}

func TestCatalogOutputDescriptionIsExplicitAndLanguageNeutral(t *testing.T) {
	var tools []Tool
	for _, group := range List() {
		tools = append(tools, group.Tools...)
	}
	byName := make(map[string]Tool, len(tools))
	for _, item := range tools {
		byName[item.Name] = item
	}
	for name, expected := range map[string]string{
		"host_file_logs":           "调用结果为结构化数据",
		"host_metrics":             "调用结果为结构化数据",
		"prometheus_query_metrics": "调用结果为结构化数据",
		"loki_query_logs":          "调用结果为结构化数据",
	} {
		item, ok := byName[name]
		if !ok || !strings.Contains(item.Description, "出参说明："+expected) {
			t.Errorf("tool %q must have explicit output documentation %q: %q", name, expected, item.Description)
		}
	}
}

func anyString(value any) string {
	text, _ := value.(string)
	return text
}
