package httpapi

import (
	"net/http"
	"strings"

	"opsseek/backend/pagination"
)

func parseListRequest(writer http.ResponseWriter, request *http.Request) (pagination.Request, bool) {
	parsed, err := pagination.Parse(request.URL.Query())
	if err == nil {
		return parsed, true
	}
	writeError(writer, request, http.StatusBadRequest, "invalid_request", err.Error())
	return pagination.Request{}, false
}

func parsePageRequest(writer http.ResponseWriter, request *http.Request) (pagination.Request, bool) {
	parsed, ok := parseListRequest(writer, request)
	if !ok {
		return pagination.Request{}, false
	}
	if parsed.Mode == pagination.All {
		return pagination.Request{Mode: pagination.Page, Page: 1, PageSize: 50}, true
	}
	if parsed.Mode == pagination.Page {
		return parsed, true
	}
	writeError(writer, request, http.StatusBadRequest, "invalid_request", "this list supports page and page_size parameters")
	return pagination.Request{}, false
}

func pageResponse[T any](items []T, total int64, request pagination.Request) pagination.Result[T] {
	return pagination.PageResult(items, total, request)
}

func parseCursorRequest(w http.ResponseWriter, r *http.Request) (pagination.Request, bool) {
	req, ok := parseListRequest(w, r)
	if !ok {
		return req, false
	}
	if req.Mode == pagination.All {
		return pagination.Request{Mode: pagination.Cursor, Limit: 50}, true
	}
	if req.Mode != pagination.Cursor {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "this list supports limit and cursor parameters")
		return req, false
	}
	return req, true
}

func historyRequest(w http.ResponseWriter, r *http.Request) (int, *pagination.Position, bool) {
	req, ok := parseCursorRequest(w, r)
	if !ok || req.Cursor == "" {
		return req.Limit, nil, ok
	}
	pos, err := pagination.DecodeCursor[pagination.Position](req.Cursor)
	if err != nil || pos.CreatedAt.IsZero() || strings.TrimSpace(pos.ID) == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "cursor is invalid")
		return 0, nil, false
	}
	return req.Limit, &pos, true
}

// Stores read one extra row to establish whether a continuation exists.
func writeHistory[T any, C any](w http.ResponseWriter, r *http.Request, items []T, limit int, position func(T) C) {
	writeCursorPage(w, r, items[:min(limit, len(items))], len(items) > limit, position)
}

func writeCursorPage[T, C any](w http.ResponseWriter, r *http.Request, items []T, more bool, position func(T) C) {
	var next *string
	if more && len(items) > 0 {
		token, err := pagination.EncodeCursor(position(items[len(items)-1]))
		if err != nil {
			writeInternalError(w, r, "encode cursor", err)
			return
		}
		next = &token
	}
	writeJSON(w, http.StatusOK, pagination.CursorResult(items, next != nil, next))
}

func collection[T any](items []T) pagination.Result[T] { return pagination.Collection(items) }
