package patch

import (
	"reflect"
	"testing"
)

func TestConfig(t *testing.T) {
	original := map[string]any{"nested": map[string]any{"remove": "old", "keep": true}, "list": []string{"old"}}
	result := Config(original, map[string]any{"nested": map[string]any{"remove": nil, "enabled": false, "count": 0}, "list": []string{}})
	expected := map[string]any{"nested": map[string]any{"keep": true, "enabled": false, "count": 0}, "list": []string{}}
	if !reflect.DeepEqual(expected, result) || original["nested"].(map[string]any)["remove"] != "old" {
		t.Fatal(result, original)
	}
}
