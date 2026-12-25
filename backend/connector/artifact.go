package connector

import (
	"context"
	"net/http"
	"opsseek/backend/engine"
	"strings"
)

type artifactAdapter struct {
	executor *httpExecutor
	path     string
}

func newArtifactAdapter(target Target) (Adapter, error) {
	e, err := newHTTPExecutor(target, nil, 1<<16)
	if err != nil {
		return nil, err
	}
	path := ""
	switch configString(target.Resource.Config, "provider") {
	case "oci", "docker", "harbor":
		if !strings.HasSuffix(e.baseURL, "/v2") {
			path = "v2/"
		}
	case "npm":
		path = "-/ping"
	}
	return &artifactAdapter{e, path}, nil
}
func (*artifactAdapter) Kind() string               { return "Artifact" }
func (*artifactAdapter) Capabilities() []Capability { return []Capability{"artifact_health"} }
func (a *artifactAdapter) Test(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.executor.baseURL+"/"+a.path, nil)
	if err != nil {
		return err
	}
	a.executor.authorize(req)
	resp, err := a.executor.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return statusError("check artifact repository", resp.StatusCode, "")
	}
	return nil
}
func (s *Service) artifactHealth(ctx context.Context, id string) (engine.ToolResult, error) {
	item, err := s.resources.Get(ctx, id)
	if err != nil {
		return engine.ToolResult{}, err
	}
	adapter, err := s.prepare(ctx, item)
	if err != nil {
		return engine.ToolResult{}, err
	}
	err = adapter.Test(ctx)
	return engine.ToolResult{Output: map[string]any{"reachable": err == nil}}, err
}
