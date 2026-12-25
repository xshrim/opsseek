package toolcatalog

import (
	"strings"
	"testing"
)

func TestProxyToolsAreSeparate(t *testing.T) {
	for kind, other := range map[string]string{"Nginx": "TongHttpServer", "TongHttpServer": "Nginx"} {
		tools := ListObject(kind)
		if len(tools) != 4 {
			t.Fatalf("%s tool count %d", kind, len(tools))
		}
		for _, tool := range tools {
			if !strings.HasPrefix(tool.Name, strings.ToLower(kind)+"_") {
				t.Fatal(tool.Name)
			}
			if _, ok := LookupObject(other, tool.Name); ok {
				t.Fatalf("%s exposed under %s", tool.Name, other)
			}
		}
		if name, ok := HealthToolName(kind); !ok || name != strings.ToLower(kind)+"_health" {
			t.Fatal(name)
		}
	}
}
