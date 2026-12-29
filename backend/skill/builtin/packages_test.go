package builtin

import (
	"slices"
	"strings"
	"testing"
)

func TestPackagesCoverApplicationAndEveryResourceKind(t *testing.T) {
	packages, err := Packages()
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(packages))
	for _, pkg := range packages {
		if pkg.HasErrors() || pkg.Document.Body == "" {
			t.Fatalf("invalid built-in package %s: %#v", pkg.Root, pkg.Issues)
		}
		if len(pkg.Files) != 1 || pkg.Files[0].Path != "SKILL.md" {
			t.Errorf("%s must contain only SKILL.md, got %#v", pkg.Document.FrontMatter.Name, pkg.Files)
		}
		for _, key := range []string{"display", "version", "objects", "tags"} {
			if strings.TrimSpace(pkg.Document.FrontMatter.Metadata[key]) == "" {
				t.Errorf("%s must provide routing metadata %s", pkg.Document.FrontMatter.Name, key)
			}
		}
		if pkg.Document.FrontMatter.License != "MIT" {
			t.Errorf("%s must use the MIT license", pkg.Document.FrontMatter.Name)
		}
		for _, key := range []string{"compatibility", "allowed-tools"} {
			if _, exists := pkg.Document.FrontMatter.Fields[key]; !exists {
				t.Errorf("%s must include %s", pkg.Document.FrontMatter.Name, key)
			}
		}
		headings := []string{"1. 目标与适用范围", "2. 安全与执行红线", "3. 输入与输出约定", "4. 标准执行工作流", "5. 判定规则与参考映射", "6. 输出报告建议"}
		if strings.HasSuffix(pkg.Document.FrontMatter.Name, "-inspection-builtin") {
			headings = []string{"适用范围", "巡检要点", "报告口径"}
		}
		for _, heading := range headings {
			if !strings.Contains(pkg.Document.Body, "\n## "+heading+"\n") {
				t.Errorf("%s must document %s", pkg.Document.FrontMatter.Name, heading)
			}
		}
		isDiagnosis := strings.HasSuffix(pkg.Document.FrontMatter.Name, "-diagnosis-builtin")
		isInspection := strings.HasSuffix(pkg.Document.FrontMatter.Name, "-inspection-builtin")
		display := pkg.Document.FrontMatter.Metadata["display"]
		if strings.ContainsAny(display, " \t\n") || strings.Contains(display, "運維") {
			t.Errorf("%s has an unsuitable display name %q", pkg.Document.FrontMatter.Name, display)
		}
		if !isDiagnosis && !isInspection {
			t.Errorf("%s must declare a diagnostic or inspection layer", pkg.Document.FrontMatter.Name)
		}
		tags := pkg.Document.FrontMatter.Metadata["tags"]
		if isDiagnosis && (!strings.Contains(tags, "诊断") || strings.Contains(tags, "巡检")) {
			t.Errorf("%s must only route as a diagnosis skill, tags=%q", pkg.Document.FrontMatter.Name, tags)
		}
		if isInspection && (!strings.Contains(tags, "巡检") || strings.Contains(tags, "诊断")) {
			t.Errorf("%s must only route as an inspection skill, tags=%q", pkg.Document.FrontMatter.Name, tags)
		}
		got = append(got, pkg.Document.FrontMatter.Name)
	}
	slices.Sort(got)
	bases := []string{"alertmanager", "application", "artifact", "docker", "elasticsearch", "host", "jaeger", "kafka", "knowledgebase", "kubernetes", "loki", "mcp", "minio", "mongodb", "mysql", "nacos", "nats", "nginx", "oceanbase", "oracle", "postgresql", "prometheus", "rabbitmq", "redis", "repository", "rocketmq", "skywalking", "tempo", "tong-http-server", "tongrds"}
	want := make([]string, 0, len(bases)*2)
	for _, base := range bases {
		want = append(want, base+"-diagnosis-builtin", base+"-inspection-builtin")
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("built-in skills mismatch\n got: %v\nwant: %v", got, want)
	}
}
