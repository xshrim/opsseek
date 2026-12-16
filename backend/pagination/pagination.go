package pagination

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
)

type Mode string

const (
	All      Mode = "all"
	Page     Mode = "page"
	Cursor   Mode = "cursor"
	Offset   Mode = "offset"
	MaxLimit      = 200
)

type Request struct {
	Mode     Mode
	Page     int
	PageSize int
	Offset   int
	Limit    int
	Cursor   string
}

func (r Request) Validate() error {
	switch r.Mode {
	case All:
		return nil
	case Page:
		if r.Page < 1 || r.PageSize < 1 || r.PageSize > MaxLimit {
			return errors.New("page must be positive and page_size must be between 1 and 200")
		}
	case Cursor:
		if r.Limit < 1 || r.Limit > MaxLimit {
			return errors.New("limit must be between 1 and 200")
		}
	case Offset:
		if r.Offset < 0 || r.Limit < 1 || r.Limit > MaxLimit {
			return errors.New("offset must be non-negative and limit must be between 1 and 200")
		}
	default:
		return errors.New("pagination mode is invalid")
	}
	return nil
}

func (r Request) Window() (offset, limit int, paged bool) {
	switch r.Mode {
	case Page:
		return (r.Page - 1) * r.PageSize, r.PageSize, true
	case Offset:
		return r.Offset, r.Limit, true
	case Cursor:
		return 0, r.Limit, true
	default:
		return 0, 0, false
	}
}

type Result[T any] struct {
	Items   []T     `json:"items"`
	Total   *int64  `json:"total"`
	HasMore bool    `json:"has_more"`
	Next    *string `json:"next"`
}

func Parse(values url.Values) (Request, error) {
	if hasAny(values, "mode") {
		return Request{}, errors.New("pagination mode is inferred from its parameters")
	}
	var mode Mode
	switch {
	case hasAny(values, "page", "page_size"):
		mode = Page
	case hasAny(values, "cursor"):
		mode = Cursor
	case hasAny(values, "offset"):
		mode = Offset
	case hasAny(values, "limit"):
		mode = Cursor
	default:
		return Request{Mode: All}, nil
	}

	request := Request{Mode: mode}
	var err error
	switch mode {
	case All:
		if hasAny(values, "page", "page_size", "cursor", "offset", "limit") {
			return Request{}, errors.New("all mode does not accept pagination parameters")
		}
	case Page:
		if hasAny(values, "cursor", "offset", "limit") || !hasAll(values, "page", "page_size") {
			return Request{}, errors.New("page mode requires page and page_size only")
		}
		request.Page, err = parseBounded(values.Get("page"), 1, 1_000_000)
		if err == nil {
			request.PageSize, err = parseBounded(values.Get("page_size"), 1, MaxLimit)
		}
	case Cursor:
		if hasAny(values, "page", "page_size", "offset") || !hasAll(values, "limit") {
			return Request{}, errors.New("cursor mode requires limit and accepts cursor")
		}
		request.Limit, err = parseBounded(values.Get("limit"), 1, MaxLimit)
		request.Cursor = values.Get("cursor")
	case Offset:
		if hasAny(values, "page", "page_size", "cursor") || !hasAll(values, "limit") {
			return Request{}, errors.New("offset mode requires limit and accepts offset")
		}
		request.Limit, err = parseBounded(values.Get("limit"), 1, MaxLimit)
		if err == nil && values.Get("offset") != "" {
			request.Offset, err = parseBounded(values.Get("offset"), 0, int(^uint(0)>>1))
		}
	default:
		return Request{}, errors.New("mode must be all, page, cursor, or offset")
	}
	if err != nil {
		return Request{}, err
	}
	if err := request.Validate(); err != nil {
		return Request{}, err
	}
	return request, nil
}

func NewResult[T any](items []T, total *int64, hasMore bool, next *string) Result[T] {
	if items == nil {
		items = []T{}
	}
	return Result[T]{Items: items, Total: total, HasMore: hasMore, Next: next}
}

func PageResult[T any](items []T, total int64, request Request) Result[T] {
	more := false
	var next *string
	switch request.Mode {
	case Page:
		more = int64(request.Page*request.PageSize) < total
		if more {
			value := strconv.Itoa(request.Page + 1)
			next = &value
		}
	case Offset:
		more = int64(request.Offset+len(items)) < total
		if more {
			value := strconv.Itoa(request.Offset + len(items))
			next = &value
		}
	}
	return NewResult(items, &total, more, next)
}

func CursorResult[T any](items []T, hasMore bool, next *string) Result[T] {
	if !hasMore || next == nil {
		hasMore = false
		next = nil
	}
	return NewResult(items, nil, hasMore, next)
}

func EncodeCursor(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func DecodeCursor[T any](value string) (T, error) {
	var result T
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return result, errors.New("invalid cursor")
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, errors.New("invalid cursor")
	}
	return result, nil
}

func hasAny(values url.Values, keys ...string) bool {
	for _, key := range keys {
		if _, ok := values[key]; ok {
			return true
		}
	}
	return false
}

func hasAll(values url.Values, keys ...string) bool {
	for _, key := range keys {
		if _, ok := values[key]; !ok {
			return false
		}
	}
	return true
}

func parseBounded(value string, minimum, maximum int) (int, error) {
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, errors.New("pagination parameter is out of range")
	}
	return parsed, nil
}
