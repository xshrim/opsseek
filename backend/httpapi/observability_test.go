package httpapi

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestObservabilityPage(t *testing.T) {
	for _, tc := range []struct {
		query      string
		page, size int
	}{
		{"", 1, 30}, {"page=2", 2, 30}, {"page_size=100", 1, 100}, {"page=0", 0, 0}, {"page=999999999999999999", 0, 0}, {"page_size=101", 0, 0}, {"page=1&page=2", 0, 0}, {"limit=2", 0, 0}, {"cursor=bad", 0, 0},
	} {
		page, size, err := observabilityPage(httptest.NewRequest("GET", "/?"+tc.query, nil))
		if page != tc.page || size != tc.size || (err != nil) != (tc.page == 0) {
			t.Errorf("query %q: %d %d %v", tc.query, page, size, err)
		}
	}
}

func TestObservabilityListFilter(t *testing.T) {
	request := httptest.NewRequest("GET", "/?scope_id=scope-1&kind=diagnosis&kind=workflow&status=failed&q=slow&channel=Pager&model=gpt&engine=diagnostic&from=2026-12-01&to=2026-12-17", nil)
	filter, err := observabilityListFilter(request)
	if err != nil {
		t.Fatal(err)
	}
	if filter.ScopeID != "scope-1" || filter.Status != "failed" || filter.Search != "slow" || filter.Channel != "Pager" || filter.Model != "gpt" || filter.Engine != "diagnostic" {
		t.Fatalf("filter = %+v", filter)
	}
	if len(filter.Kinds) != 2 || filter.Kinds[0] != "diagnosis" || filter.Kinds[1] != "workflow" {
		t.Fatalf("kinds = %#v", filter.Kinds)
	}
	if filter.From == nil || !filter.From.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("from = %v", filter.From)
	}
	if filter.To == nil || !filter.To.Equal(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("to (exclusive) = %v", filter.To)
	}
}

func TestObservabilityTimeFilters(t *testing.T) {
	filter, err := observabilityListFilter(httptest.NewRequest("GET", "/?recent_seconds=300", nil))
	if err != nil || filter.Recent != 5*time.Minute || filter.From != nil || filter.To != nil {
		t.Fatalf("recent filter = %+v, err = %v", filter, err)
	}
	filter, err = observabilityListFilter(httptest.NewRequest("GET", "/?from=2026-12-01T08:00:05%2B08:00&to=2026-12-01T00:00:05.000Z", nil))
	start := time.Date(2026, 12, 1, 0, 0, 5, 0, time.UTC)
	if err != nil || filter.From == nil || filter.To == nil || !filter.From.Equal(start) || !filter.To.Equal(start.Add(time.Second)) {
		t.Fatalf("single second filter = %+v, err = %v", filter, err)
	}
}

func TestObservabilityListFilterRejectsInvalidRange(t *testing.T) {
	for _, target := range []string{
		"/?recent_seconds=0",
		"/?recent_seconds=2.5",
		"/?recent_seconds=4294967296",
		"/?recent_seconds=30&from=2026-12-01",
		"/?recent_seconds=30&to=2026-12-01",
		"/?from=2026-12-01T00:00:01Z&to=2026-12-01T00:00:00Z",
		"/?kind=other",
		"/?from=2026-12-01x",
		"/?from=2026-12-18&to=2026-12-17",
	} {
		if _, err := observabilityListFilter(httptest.NewRequest("GET", target, nil)); err == nil {
			t.Errorf("observabilityListFilter(%q) succeeded", target)
		}
	}
}
