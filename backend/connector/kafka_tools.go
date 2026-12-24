package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"opsseek/backend/engine"
	kt "opsseek/backend/tool/kafka"
	"strings"
)

func (s *Service) resolveKafkaTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("Kafka agent resources must use the MCP provider")
	}
	in := kt.ConnectionInput{
		Brokers:        brokerAddresses(item.Config["brokers"]),
		TLSServerName:  stringValue(item.Config, "tls_server_name"),
		TLSInsecure:    configBool(item.Config, "tls_insecure"),
		TimeoutSeconds: intValue(item.Config, "timeout_seconds"),
	}
	raw, configured, e := s.resourceSecret(ctx, item.ID)
	if e != nil {
		return e
	}
	if configured {
		var v map[string]any
		if e = json.Unmarshal(raw, &v); e != nil {
			return e
		}
		in.Username, in.Password = stringValue(v, "username"), stringValue(v, "password")
		in.TLSCA = stringValue(v, "tls_ca")
		in.TLSCert = stringValue(v, "tls_cert")
		in.TLSKey = stringValue(v, "tls_key")
	}
	for _, t := range kt.ListTools() {
		name := t.Name
		add(name, func(rc context.Context, args map[string]any) (engine.ToolResult, error) {
			var out any
			var e error
			switch name {
			case "kafka_health":
				out, e = kt.Health(rc, in)
			case "kafka_brokers":
				out, e = kt.Brokers(rc, in)
			case "kafka_topics":
				out, e = kt.Topics(rc, in)
			case "kafka_consumer_groups":
				out, e = kt.ConsumerGroups(rc, in)
			case "kafka_cluster_info":
				out, e = kt.ClusterInfo(rc, in)
			case "kafka_consumer_lag":
				var a kt.ConsumerLagInput
				b, _ := json.Marshal(args)
				_ = json.Unmarshal(b, &a)
				out, e = kt.ConsumerLag(rc, in, a)
			case "kafka_topic_partitions":
				var a kt.TopicPartitionsInput
				b, _ := json.Marshal(args)
				_ = json.Unmarshal(b, &a)
				out, e = kt.TopicPartitions(rc, in, a)
			}
			if e != nil {
				return engine.ToolResult{}, fmt.Errorf("%s: %w", name, e)
			}
			return engine.ToolResult{Output: out, Untrusted: true}, nil
		})
	}
	return nil
}
