package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/engine"
	kclient "opsseek/backend/mcpserver/kubernetes/client"
	kt "opsseek/backend/tool/kubernetes"
	"strings"
)

func (s *Service) resolveKubernetesTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("Kubernetes agent resources must use the MCP provider")
	}
	connection, err := s.kubernetesConnection(ctx, item)
	if err != nil {
		return err
	}
	register := func(name string, fn func(context.Context, kclient.ConnectionInput, map[string]any) (any, error)) {
		add(name, func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			if err := rejectKubernetesInternalLocators(args); err != nil {
				return engine.ToolResult{}, err
			}
			out, callErr := fn(runCtx, kubernetesToolConnection(connection, args), args)
			if callErr != nil {
				return engine.ToolResult{}, callErr
			}
			return engine.ToolResult{Output: out, Untrusted: true}, nil
		})
	}
	register("kubernetes_cluster_info", func(c context.Context, connection kclient.ConnectionInput, _ map[string]any) (any, error) {
		return kt.ClusterInfo(c, connection)
	})
	register("kubernetes_api_resources", func(c context.Context, connection kclient.ConnectionInput, _ map[string]any) (any, error) {
		return kt.APIResources(c, connection)
	})
	register("kubernetes_resource_search", func(c context.Context, connection kclient.ConnectionInput, a map[string]any) (any, error) {
		return kt.Search(c, connection, stringArg(a, "resource"), stringArg(a, "namespace"), stringArg(a, "filters"), stringArg(a, "keyword"), int(int64Arg(a, "limit")))
	})
	for _, tool := range kt.ListTools() {
		item := tool
		register(item.Name, func(c context.Context, connection kclient.ConnectionInput, a map[string]any) (any, error) {
			return kt.List(c, connection, item.Resource, stringArg(a, "namespace"), stringArg(a, "filters"), stringArg(a, "continue"), int(int64Arg(a, "limit")))
		})
	}
	register("kubernetes_workloads", func(c context.Context, connection kclient.ConnectionInput, a map[string]any) (any, error) {
		return kt.Workloads(c, connection, stringArg(a, "namespace"), stringArg(a, "filters"), stringArg(a, "continue"), int(int64Arg(a, "limit")))
	})
	register("kubernetes_workload_pods", func(c context.Context, connection kclient.ConnectionInput, a map[string]any) (any, error) {
		return kt.WorkloadPods(c, connection, stringArg(a, "workload_kind"), stringArg(a, "namespace"), stringArg(a, "workload_name"), int(int64Arg(a, "limit")))
	})
	register("kubernetes_pod_stat", func(c context.Context, connection kclient.ConnectionInput, a map[string]any) (any, error) {
		return kt.PodStats(c, connection, stringArg(a, "namespace"), stringArg(a, "pod"), stringArg(a, "filters"), stringArg(a, "continue"), int(int64Arg(a, "limit")))
	})
	register("kubernetes_node_stat", func(c context.Context, connection kclient.ConnectionInput, a map[string]any) (any, error) {
		return kt.NodeStats(c, connection, stringArg(a, "node"), stringArg(a, "filters"), stringArg(a, "continue"), int(int64Arg(a, "limit")))
	})
	register("kubernetes_pod_logs", func(c context.Context, connection kclient.ConnectionInput, a map[string]any) (any, error) {
		return kt.PodLogs(c, connection, stringArg(a, "namespace"), stringArg(a, "pod"), stringArg(a, "container_name"), int64Arg(a, "tail"), boolArg(a, "timestamps", false))
	})
	register("kubernetes_pod_file", func(c context.Context, connection kclient.ConnectionInput, a map[string]any) (any, error) {
		return kt.PodFile(c, connection, stringArg(a, "namespace"), stringArg(a, "pod"), stringArg(a, "container_name"), stringArg(a, "path"))
	})
	register("kubernetes_resource_get", func(c context.Context, connection kclient.ConnectionInput, a map[string]any) (any, error) {
		return kt.Get(c, connection, stringArg(a, "resource"), stringArg(a, "namespace"), stringArg(a, "object_name"))
	})
	register("kubernetes_health", func(c context.Context, connection kclient.ConnectionInput, _ map[string]any) (any, error) {
		return kt.Health(c, connection)
	})
	return nil
}
func rejectKubernetesInternalLocators(arguments map[string]any) error {
	for _, key := range []string{"namespace", "workload_name", "pod", "object_name", "node", "container_name"} {
		value, ok := arguments[key].(string)
		if !ok {
			continue
		}
		if err := engine.RejectInternalIdentifier(key, value); err != nil {
			return err
		}
	}
	return nil
}
func kubernetesToolConnection(base kclient.ConnectionInput, arguments map[string]any) kclient.ConnectionInput {
	if requested, ok := arguments["context"].(string); ok && strings.TrimSpace(requested) != "" {
		base.Context = strings.TrimSpace(requested)
	}
	return base
}
func (s *Service) kubernetesConnection(ctx context.Context, item engine.ContextResource) (kclient.ConnectionInput, error) {
	c := kclient.ConnectionInput{}
	setKubernetesConnection(&c, item.Config)
	secret, configured, err := s.resourceSecret(ctx, item.ID)
	if err != nil {
		return c, err
	}
	if !configured {
		return c, nil
	}
	var values map[string]any
	if json.Unmarshal(secret, &values) == nil {
		setKubernetesConnectionEmpty(&c, values)
		if c.ConnectionMode != "endpoint" && c.Kubeconfig == "" {
			c.Kubeconfig = stringValue(values, "kubeconfig")
		}
	}
	return c, nil
}
func setKubernetesConnection(c *kclient.ConnectionInput, v map[string]any) {
	if c == nil {
		return
	}
	c.Kubeconfig = stringValue(v, "kubeconfig")
	c.ConnectionMode = stringValue(v, "connection_mode")
	c.Context = stringValue(v, "context")
	c.Profile = stringValue(v, "profile")
	c.Server = stringValue(v, "server")
	c.CA = stringValue(v, "ca")
	c.Token = stringValue(v, "token")
	c.ClientCert = stringValue(v, "client_cert")
	c.ClientKey = stringValue(v, "client_key")
	c.SkipTLSVerify = boolValue(v, "skip_tls_verify")
}
func setKubernetesConnectionEmpty(c *kclient.ConnectionInput, v map[string]any) {
	if c.ConnectionMode != "endpoint" && c.Kubeconfig == "" {
		c.Kubeconfig = stringValue(v, "kubeconfig")
	}
	if c.ConnectionMode == "" {
		c.ConnectionMode = stringValue(v, "connection_mode")
	}
	if c.Context == "" {
		c.Context = stringValue(v, "context")
	}
	if c.Profile == "" {
		c.Profile = stringValue(v, "profile")
	}
	if c.Server == "" {
		c.Server = stringValue(v, "server")
	}
	if c.CA == "" {
		c.CA = stringValue(v, "ca")
	}
	if c.Token == "" {
		c.Token = stringValue(v, "token")
	}
	if c.ClientCert == "" {
		c.ClientCert = stringValue(v, "client_cert")
	}
	if c.ClientKey == "" {
		c.ClientKey = stringValue(v, "client_key")
	}
	if !c.SkipTLSVerify {
		c.SkipTLSVerify = boolValue(v, "skip_tls_verify")
	}
}
