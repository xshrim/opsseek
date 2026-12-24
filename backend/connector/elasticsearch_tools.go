package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/engine"
	es "opsseek/backend/tool/elasticsearch"
	"strings"
)

func (s *Service) resolveElasticsearchTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(item.Form, "agent") {
		return fmt.Errorf("Elasticsearch agent resources must use the MCP provider")
	}
	in := es.ConnectionInput{URL: stringValue(item.Config, "url"), TLSInsecure: configBool(item.Config, "tls_insecure"), TimeoutSeconds: intValue(item.Config, "timeout_seconds")}
	raw, configured, err := s.resourceSecret(ctx, item.ID)
	if err != nil {
		return err
	}
	if configured {
		var v map[string]any
		_ = json.Unmarshal(raw, &v)
		in.Username = stringValue(v, "username")
		in.Password = stringValue(v, "password")
		in.TLSCA = stringValue(v, "tls_ca")
		in.TLSCert = stringValue(v, "tls_cert")
		in.TLSKey = stringValue(v, "tls_key")
	}
	c, e := es.New(in)
	if e != nil {
		return e
	}
	for _, t := range es.ListTools() {
		name := t.Name
		add(name, func(rc context.Context, a map[string]any) (engine.ToolResult, error) {
			var out any
			var er error
			switch name {
			case "elasticsearch_health":
				out, er = c.Health(rc)
			case "elasticsearch_cluster_info":
				out, er = c.ClusterInfo(rc)
			case "elasticsearch_nodes":
				out, er = c.Nodes(rc)
			case "elasticsearch_indices":
				out, er = c.Indices(rc)
			case "elasticsearch_shards":
				out, er = c.Shards(rc)
			case "elasticsearch_settings":
				out, er = c.Settings(rc)
			case "elasticsearch_index_mapping":
				out, er = c.IndexMapping(rc, stringArg(a, "index"))
			case "elasticsearch_query":
				var input es.QueryInput
				raw, marshalErr := json.Marshal(a)
				if marshalErr != nil {
					return engine.ToolResult{}, marshalErr
				}
				if unmarshalErr := json.Unmarshal(raw, &input); unmarshalErr != nil {
					return engine.ToolResult{}, unmarshalErr
				}
				out, er = c.Query(rc, input)
			}
			if er != nil {
				return engine.ToolResult{}, fmt.Errorf("%s: %w", name, er)
			}
			return engine.ToolResult{Output: out, Untrusted: true}, nil
		})
	}
	return nil
}
