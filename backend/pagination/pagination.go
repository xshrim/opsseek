package pagination

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"
)

type Mode string

const (
	All      Mode = "all"
	Page     Mode = "page"
	Cursor   Mode = "cursor"
	MaxLimit      = 200
)

type Request struct {
	Mode     Mode
	Page     int
	PageSize int
	Limit    int
	Cursor   string
}

type Position struct {
	CreatedAt time.Time `json:"created_at"`
	ID        string    `json:"id"`
}

func (p *Position) Values() (any, any) {
	if p == nil {
		return nil, nil
	}
	return p.CreatedAt, p.ID
}

type Result[T any] struct {
	Items   []T     `json:"items"`
	Total   *int64  `json:"total"`
	HasMore bool    `json:"has_more"`
	Next    *string `json:"next"`
}

// PageEnvelope is the common offset/page-number response used by management catalogs.
// Cursor-based APIs use Result instead.
type PageEnvelope[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

func Parse(values url.Values) (Request, error) {
	for _, k := range []string{"page", "page_size", "limit", "cursor", "offset", "mode"} {
		if len(values[k]) > 1 {
			return Request{}, errors.New("duplicate pagination parameter")
		}
	}
	if hasAny(values, "mode", "offset") {
		return Request{}, errors.New("mode and offset are not supported")
	}
	if hasAny(values, "page", "page_size") {
		if hasAny(values, "cursor", "limit") {
			return Request{}, errors.New("cannot mix page and cursor pagination")
		}
		page, err := parseBounded(values.Get("page"), 1, 1_000_000)
		if err != nil {
			return Request{}, err
		}
		size, err := parseBounded(values.Get("page_size"), 1, MaxLimit)
		return Request{Mode: Page, Page: page, PageSize: size}, err
	}
	if hasAny(values, "cursor", "limit") {
		limit, err := parseBounded(values.Get("limit"), 1, MaxLimit)
		return Request{Mode: Cursor, Limit: limit, Cursor: values.Get("cursor")}, err
	}
	return Request{Mode: All}, nil
}

func Collection[T any](items []T) Result[T] {
	total := int64(len(items))
	return NewResult(items, &total, false, nil)
}

func NewResult[T any](items []T, total *int64, hasMore bool, next *string) Result[T] {
	if items == nil {
		items = []T{}
	}
	return Result[T]{Items: items, Total: total, HasMore: hasMore, Next: next}
}

func PageResult[T any](items []T, total int64, request Request) Result[T] {
	more := request.Mode == Page && int64(request.Page*request.PageSize) < total
	var next *string
	if more {
		value := strconv.Itoa(request.Page + 1)
		next = &value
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

func parseBounded(value string, minimum, maximum int) (int, error) {
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, errors.New("pagination parameter is out of range")
	}
	return parsed, nil
}
