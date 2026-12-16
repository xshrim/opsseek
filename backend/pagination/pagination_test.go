package pagination

import (
	"encoding/json"
	"net/url"
	"reflect"
	"testing"
)

func TestParseModes(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  Request
		bad   bool
	}{
		{name: "all", want: Request{Mode: All}},
		{name: "page", query: "page=3&page_size=25", want: Request{Mode: Page, Page: 3, PageSize: 25}},
		{name: "cursor first page", query: "limit=50", want: Request{Mode: Cursor, Limit: 50}},
		{name: "cursor continuation", query: "limit=50&cursor=opaque", want: Request{Mode: Cursor, Limit: 50, Cursor: "opaque"}},
		{name: "offset", query: "offset=75&limit=25", want: Request{Mode: Offset, Offset: 75, Limit: 25}},
		{name: "page and cursor mixed", query: "page=1&page_size=20&limit=20", bad: true},
		{name: "partial page rejected", query: "page=1", bad: true},
		{name: "missing limit rejected", query: "cursor=opaque", bad: true},
		{name: "mode parameter rejected", query: "mode=page&page=1&page_size=20", bad: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Parse(url.Values(mustParseQuery(t, test.query)))
			if test.bad {
				if err == nil {
					t.Fatal("Parse() succeeded, expected invalid request")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("Parse() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestPageResult(t *testing.T) {
	page := PageResult([]string{"a", "b"}, 5, Request{Mode: Page, Page: 1, PageSize: 2})
	if !page.HasMore || page.Next == nil || *page.Next != "2" || page.Total == nil || *page.Total != 5 {
		t.Fatalf("page result = %+v", page)
	}
	offset := PageResult([]string{"c", "d"}, 5, Request{Mode: Offset, Offset: 2, Limit: 2})
	if !offset.HasMore || offset.Next == nil || *offset.Next != "4" {
		t.Fatalf("offset result = %+v", offset)
	}
	all := PageResult([]string{"a"}, 1, Request{Mode: All})
	if all.HasMore || all.Next != nil || all.Total == nil || *all.Total != int64(len(all.Items)) {
		t.Fatalf("all result = %+v", all)
	}
	empty := NewResult[string](nil, nil, false, nil)
	if empty.Items == nil || empty.Total != nil || empty.Next != nil {
		t.Fatalf("empty result = %+v", empty)
	}
	payload, err := json.Marshal(empty)
	if err != nil || string(payload) != `{"items":[],"total":null,"has_more":false,"next":null}` {
		t.Fatalf("empty response = %s, err=%v", payload, err)
	}
}

func TestCursorResult(t *testing.T) {
	next := "opaque"
	result := CursorResult([]string{"a"}, true, &next)
	if result.Total != nil || !result.HasMore || result.Next == nil || *result.Next != next {
		t.Fatalf("cursor result = %+v", result)
	}
	result = CursorResult([]string{"a"}, false, &next)
	if result.HasMore || result.Next != nil {
		t.Fatalf("terminal cursor result = %+v", result)
	}
	result = CursorResult([]string{"a"}, true, nil)
	if result.HasMore || result.Next != nil {
		t.Fatalf("cursor without continuation = %+v", result)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	type cursor struct {
		At string `json:"at"`
		ID string `json:"id"`
	}
	want := cursor{At: "2026-12-17T10:30:00Z", ID: "id-1"}
	token, err := EncodeCursor(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeCursor[cursor](token)
	if err != nil || got != want {
		t.Fatalf("DecodeCursor() = %+v, %v; want %+v", got, err, want)
	}
	if _, err := DecodeCursor[cursor]("not-a-token"); err == nil {
		t.Fatal("DecodeCursor() accepted invalid token")
	}
}

func mustParseQuery(t *testing.T, raw string) map[string][]string {
	t.Helper()
	parsed, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
