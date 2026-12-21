package connector

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
)

type Category string

const (
	CategoryConfiguration    Category = "configuration"
	CategoryAuthentication   Category = "authentication"
	CategoryTimeout          Category = "timeout"
	CategoryRateLimited      Category = "rate_limited"
	CategoryResponseTooLarge Category = "response_too_large"
	CategoryUpstream         Category = "upstream"
	CategoryUnsupported      Category = "unsupported"
	CategoryInternal         Category = "internal"
)

var (
	ErrNotFound         = errors.New("connection check not found")
	ErrInvalid          = errors.New("invalid connector request")
	ErrUnsupported      = errors.New("connector is not supported")
	ErrRateLimited      = errors.New("connector concurrency limit reached")
	ErrResponseTooLarge = errors.New("connector response exceeds size limit")
)

type Error struct {
	Category  Category
	Operation string
	Temporary bool
	Err       error
}

func (e *Error) Error() string {
	if e.Operation == "" {
		return e.Err.Error()
	}
	return e.Operation + ": " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

func connectorError(category Category, operation string, temporary bool, err error) error {
	if err == nil {
		err = errors.New(string(category))
	}
	return &Error{Category: category, Operation: operation, Temporary: temporary, Err: err}
}

func classify(err error) (Category, bool) {
	if err == nil {
		return "", false
	}
	var connectorErr *Error
	if errors.As(err, &connectorErr) {
		return connectorErr.Category, connectorErr.Temporary
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return CategoryTimeout, true
	}
	if errors.Is(err, ErrRateLimited) {
		return CategoryRateLimited, true
	}
	if errors.Is(err, ErrResponseTooLarge) {
		return CategoryResponseTooLarge, false
	}
	if errors.Is(err, ErrUnsupported) {
		return CategoryUnsupported, false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return CategoryUpstream, netErr.Timeout()
	}
	return CategoryInternal, false
}

func statusError(operation string, status int, detail ...string) error {
	reason := fmt.Sprintf("upstream returned HTTP %d", status)
	if len(detail) > 0 && strings.TrimSpace(detail[0]) != "" {
		reason += ": " + strings.TrimSpace(detail[0])
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return connectorError(CategoryAuthentication, operation, false, errors.New(reason))
	case http.StatusTooManyRequests:
		return connectorError(CategoryRateLimited, operation, true, errors.New(reason))
	default:
		return connectorError(CategoryUpstream, operation, status >= 500, errors.New(reason))
	}
}

func publicMessage(err error) string {
	category, _ := classify(err)
	prefix := "连接测试失败"
	switch category {
	case CategoryConfiguration:
		prefix = "连接配置无效"
	case CategoryAuthentication:
		prefix = "认证失败"
	case CategoryTimeout:
		prefix = "连接超时"
	case CategoryRateLimited:
		prefix = "连接请求受到限流"
	case CategoryResponseTooLarge:
		prefix = "上游响应超过允许大小"
	case CategoryUnsupported:
		prefix = "该资源类型尚无可用 Connector"
	case CategoryUpstream:
		prefix = "连接失败"
	}
	detail := safeErrorDetail(err)
	if detail == "" {
		return prefix
	}
	return prefix + "：" + detail
}

var sensitiveConnectionPattern = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://[^/@\s]+:[^/@\s]+@[^\s,;\)\]}]+)|(authorization|api[-_ ]?key|token|secret(?:[-_ ]?key)?|password|bearer|private[-_ ]?key|passphrase|known[-_ ]?hosts|dsn|connection[-_ ]?string)(\s*(?:[:=]|\s)\s*)[^\s,;\)\]}]+`)

func safeErrorDetail(err error) string {
	if err == nil {
		return ""
	}
	var connectorErr *Error
	if errors.As(err, &connectorErr) {
		parts := make([]string, 0, 2)
		if strings.TrimSpace(connectorErr.Operation) != "" {
			parts = append(parts, connectorErr.Operation)
		}
		if connectorErr.Err != nil {
			parts = append(parts, connectorErr.Err.Error())
		}
		err = errors.New(strings.Join(parts, ": "))
	}
	detail := strings.Join(strings.Fields(strings.TrimSpace(err.Error())), " ")
	detail = sensitiveConnectionPattern.ReplaceAllString(detail, "<redacted>")
	if len([]rune(detail)) > 400 {
		detail = string([]rune(detail)[:400]) + "..."
	}
	return detail
}

func invalid(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalid, strings.TrimSpace(message))
}
