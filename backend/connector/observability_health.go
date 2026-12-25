package connector

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
)

type observabilityHealthAdapter struct {
	kind       string
	executor   *httpExecutor
	healthPath string
}

func newObservabilityHealthAdapter(kind, healthPath string, target Target, client *http.Client, limits Limits) (Adapter, error) {
	executor, err := newHTTPExecutor(target, client, limits.MaxResponseBytes, limits.Timeout)
	if err != nil {
		return nil, err
	}
	return &observabilityHealthAdapter{kind: kind, executor: executor, healthPath: healthPath}, nil
}

func (a *observabilityHealthAdapter) Kind() string { return a.kind }

func (*observabilityHealthAdapter) Capabilities() []Capability { return nil }

func (a *observabilityHealthAdapter) Test(ctx context.Context) error {
	_, err := a.executor.get(ctx, "test "+a.kind+" connection", a.healthPath, nil)
	return err
}

var traceIDPattern = regexp.MustCompile("^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,127}$")

func (a *observabilityHealthAdapter) query(ctx context.Context, id string) (json.RawMessage, error) {
	var payload []byte
	path := "/api/v2/alerts"
	if a.kind != "Alertmanager" {
		if !traceIDPattern.MatchString(id) {
			return nil, errors.New("invalid trace ID")
		}
		path = "/api/traces/" + id
		if a.kind == "Skywalking" {
			path = "/graphql"
			payload, _ = json.Marshal(map[string]any{"query": "query Trace($id: ID!) { queryTrace(traceId: $id) { spans { traceId segmentId spanId parentSpanId startTime endTime endpointName isError } } }", "variables": map[string]string{"id": id}})
		}
	}
	data, err := a.executor.request(ctx, "query "+a.kind, path, nil, payload)
	if err != nil {
		return nil, err
	}
	if !json.Valid(data) {
		return nil, errors.New("invalid observability response")
	}
	if a.kind == "Skywalking" {
		var result struct {
			Errors []json.RawMessage
			Data   json.RawMessage
		}
		if json.Unmarshal(data, &result) != nil || len(result.Errors) != 0 || len(result.Data) == 0 {
			return nil, errors.New("SkyWalking trace query failed")
		}
	}
	return data, nil
}
