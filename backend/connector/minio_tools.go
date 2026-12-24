package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/engine"
	mt "opsseek/backend/tool/minio"
	"strings"
)

func (s *Service) resolveMinIOTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("MinIO agent resources must use the MCP provider")
	}
	in := mt.ConnectionInput{Endpoint: stringValue(item.Config, "endpoint"), Region: stringValue(item.Config, "region"), Secure: configBool(item.Config, "secure"), TimeoutSeconds: intValue(item.Config, "timeout_seconds")}
	raw, configured, err := s.resourceSecret(ctx, item.ID)
	if err != nil {
		return err
	}
	if configured {
		var v map[string]any
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		in.AccessKey, in.SecretKey, in.SessionToken = stringValue(v, "access_key"), stringValue(v, "secret_key"), stringValue(v, "session_token")
		in.TLSCA, in.TLSCert, in.TLSKey = stringValue(v, "tls_ca"), stringValue(v, "tls_cert"), stringValue(v, "tls_key")
		in.TLSInsecure, _ = v["tls_insecure"].(bool)
	}
	register := func(name string, fn func(context.Context, map[string]any) (any, error)) {
		add(name, func(c context.Context, args map[string]any) (engine.ToolResult, error) {
			out, err := fn(c, args)
			if err != nil {
				return engine.ToolResult{}, mt.Error(name, err)
			}
			return engine.ToolResult{Output: out, Untrusted: true}, nil
		})
	}
	for _, tool := range mt.ListTools() {
		switch tool.Name {
		case "minio_health":
			register(tool.Name, func(c context.Context, _ map[string]any) (any, error) {
				return mt.Health(c, in)
			})
		case "minio_buckets":
			register(tool.Name, func(c context.Context, _ map[string]any) (any, error) {
				return mt.Buckets(c, in)
			})
		case "minio_bucket_objects":
			register(tool.Name, func(c context.Context, a map[string]any) (any, error) {
				return mt.BucketObjects(c, in, stringValue(a, "bucket"), stringValue(a, "prefix"), intValue(a, "limit"))
			})
		case "minio_object_stat":
			register(tool.Name, func(c context.Context, a map[string]any) (any, error) {
				return mt.ObjectStat(c, in, stringValue(a, "bucket"), stringValue(a, "object"))
			})
		case "minio_bucket_versioning":
			register(tool.Name, func(c context.Context, a map[string]any) (any, error) {
				return mt.BucketVersioning(c, in, stringValue(a, "bucket"))
			})
		case "minio_bucket_lifecycle":
			register(tool.Name, func(c context.Context, a map[string]any) (any, error) {
				return mt.BucketLifecycle(c, in, stringValue(a, "bucket"))
			})
		}
	}
	return nil
}
