package notification

import (
	"sync"
	"testing"
)

func TestTemplateIsolation(t *testing.T) {
	var cache TemplateCache
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			escape := i%2 == 0
			want := "<p>"
			if escape {
				want = "&lt;p&gt;"
			}
			got, err := cache.Render("{{.content}}", escape, map[string]any{"content": "<p>"})
			if err != nil || got != want {
				t.Errorf("render %s %v", got, err)
			}
		})
	}
	wg.Wait()
	if _, err := cache.Render("{{.content}}", false, nil); err == nil {
		t.Fatal("missing data reused an earlier value")
	}
}
