package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"opsseek/backend/engine"
	rmq "opsseek/backend/tool/rocketmq"
)

func (s *Service) resolveRocketMQTools(ctx context.Context, item engine.ContextResource, add engineToolAdder) error {
	if strings.EqualFold(strings.TrimSpace(item.Form), "agent") {
		return fmt.Errorf("RocketMQ agent resources must use the MCP provider")
	}
	in := rmq.ConnectionInput{NameServerAddrs: brokerAddresses(item.Config["namesrv_addrs"]), BrokerAddr: stringValue(item.Config, "broker_addr"), Namespace: stringValue(item.Config, "namespace"), TimeoutSeconds: intValue(item.Config, "timeout_seconds")}
	raw, configured, err := s.resourceSecret(ctx, item.ID)
	if err != nil {
		return err
	}
	if configured {
		var secret map[string]any
		if err = json.Unmarshal(raw, &secret); err != nil {
			return err
		}
		in.AccessKey, in.SecretKey = stringValue(secret, "access_key"), stringValue(secret, "secret_key")
	}
	for _, tool := range rmq.ListTools() {
		name := tool.Name
		add(name, func(runCtx context.Context, args map[string]any) (engine.ToolResult, error) {
			var output any
			var callErr error
			switch name {
			case "rocketmq_health":
				output, callErr = rmq.Health(runCtx, in)
			case "rocketmq_topics":
				output, callErr = rmq.Topics(runCtx, in)
			case "rocketmq_topic_routes":
				output, callErr = rmq.TopicRoutes(runCtx, in, rmq.TopicRouteInput{Topic: stringArg(args, "topic")})
			case "rocketmq_subscription_groups":
				output, callErr = rmq.SubscriptionGroups(runCtx, in)
			}
			if callErr != nil {
				return engine.ToolResult{}, rocketMQError(name, callErr)
			}
			return engine.ToolResult{Output: output, Untrusted: true}, nil
		})
	}
	return nil
}
