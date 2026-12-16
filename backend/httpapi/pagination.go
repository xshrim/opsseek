package httpapi

import (
	"net/http"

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
	if parsed.Mode == pagination.All || parsed.Mode == pagination.Page {
		return parsed, true
	}
	writeError(writer, request, http.StatusBadRequest, "invalid_request", "this list supports page and page_size parameters")
	return pagination.Request{}, false
}

func pageResponse[T any](items []T, total int64, request pagination.Request) pagination.Result[T] {
	return pagination.PageResult(items, total, request)
}

func cursorResponse[T any](items []T, more bool, next *string) pagination.Result[T] {
	return pagination.CursorResult(items, more, next)
}
