package connector

import (
	"context"
	"errors"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
	"opsseek/backend/tool/host"
	"opsseek/backend/tool/nginx"
	"opsseek/backend/tool/tonghttpserver"
	"opsseek/backend/toolcatalog"
	"strings"
)

type webAdapter struct {
	execute func(context.Context, host.WebServer, *host.ConnectionInput, string, host.WebQuery) (map[string]any, error)
	kind    string
	nodes   []string
	ssh     host.ConnectionInput
	service host.WebServer
}

func newWebAdapter(target Target) (Adapter, error) {
	if strings.EqualFold(strings.TrimSpace(target.Resource.Form), "agent") {
		return nil, errors.New("web server Agent resources use the MCP provider")
	}
	c := target.Resource.Config
	a := webAdapter{kind: target.Resource.Kind, service: host.WebServer{Service: stringValue(c, "service_name"), Config: stringValue(c, "config_path"), Access: stringValue(c, "access_log"), Error: stringValue(c, "error_log"), Stub: stringValue(c, "stub_url")}}
	switch a.kind {
	case "Nginx":
		a.execute = nginx.Execute
	case "TongHttpServer":
		a.execute = tonghttpserver.Execute
	default:
		return nil, ErrUnsupported
	}
	setHostInput(&a.ssh, c)
	fields := secretFields(target.Secret)
	a.ssh.Password, a.ssh.PrivateKey, a.ssh.Passphrase, a.ssh.KnownHosts = fields["password"], fields["private_key"], fields["passphrase"], fields["known_hosts"]
	nodes, err := resource.ProxyNodes(c, nil)
	if err != nil {
		return nil, err
	}
	a.nodes = nodes
	if a.ssh.Username == "" {
		return nil, errors.New("SSH host and username required")
	}
	return a, a.service.Validate()
}
func (a webAdapter) Kind() string               { return a.kind }
func (a webAdapter) Capabilities() []Capability { return []Capability{"web_service_inspect"} }
func (a webAdapter) Test(ctx context.Context) error {
	return host.CheckReplicas(ctx, a.nodes, func(c context.Context, node string) error {
		in := a.ssh
		in.Host = node
		name, _ := toolcatalog.HealthToolName(a.kind)
		_, err := a.execute(c, a.service, &in, name, host.WebQuery{})
		return err
	})
}

func (s *Service) resolveWebTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	saved, err := s.resources.Get(ctx, item.ID)
	if err != nil {
		return err
	}
	adapter, err := s.prepare(ctx, saved)
	if err != nil {
		return err
	}
	a, ok := adapter.(webAdapter)
	if !ok {
		return ErrUnsupported
	}
	for _, tool := range toolcatalog.ListObject(item.Kind) {
		add(tool.Name, func(ctx context.Context, args map[string]any) (engine.ToolResult, error) {
			out, err := host.ReadReplicas(ctx, a.nodes, intValue(args, "replica"), func(c context.Context, node string) (any, error) {
				in := a.ssh
				in.Host = node
				return a.execute(c, a.service, &in, tool.Name, host.WebQuery{Log: stringValue(args, "log"), Lines: intValue(args, "lines")})
			})
			return engine.ToolResult{Output: out, Untrusted: true}, err
		})
	}
	return nil
}
