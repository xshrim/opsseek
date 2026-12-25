package toolcatalog

import (
	"encoding/json"

	dockertool "opsseek/backend/tool/docker"
	"opsseek/backend/tool/host"
	"opsseek/backend/tool/kubernetes"
	"opsseek/backend/tool/minio"
	"opsseek/backend/tool/nacos"
	"opsseek/backend/tool/repository"
)

func hostDirectSchema(extra map[string]any) json.RawMessage {
	schema := host.InputSchema(extra)
	if properties, ok := schema["properties"].(map[string]any); ok {
		for _, name := range []string{"host", "port", "username", "auth_method", "password", "private_key", "passphrase", "known_hosts", "timeout_seconds"} {
			delete(properties, name)
		}
	}
	encoded, _ := json.Marshal(schema)
	return encoded
}

func directDockerSchema(extra map[string]any) json.RawMessage {
	schema := dockertool.InputSchema(extra)
	if properties, ok := schema["properties"].(map[string]any); ok {
		for _, name := range []string{"daemon_type", "namespace", "host", "timeout", "tls_ca", "tls_cert", "tls_key", "skip_tls_verify"} {
			delete(properties, name)
		}
	}
	encoded, _ := json.Marshal(schema)
	return encoded
}

func directKubernetesSchema(extra map[string]any) json.RawMessage {
	schema := kubernetes.InputSchema(extra)
	if properties, ok := schema["properties"].(map[string]any); ok {
		for _, name := range []string{"kubeconfig", "connection_mode", "profile", "server", "ca", "token", "client_cert", "client_key", "skip_tls_verify"} {
			delete(properties, name)
		}
		properties["context"] = map[string]any{"type": "string", "description": "本次调用使用的 Kubeconfig context；默认使用资源配置的 context 或 kubeconfig 当前 context。"}
	}
	encoded, _ := json.Marshal(schema)
	return encoded
}

func minioSchema(extra map[string]any) json.RawMessage {
	schema := minio.InputSchema(extra)
	if properties, ok := schema["properties"].(map[string]any); ok {
		for _, name := range []string{"endpoint", "access_key", "secret_key", "session_token", "region", "tls_ca", "tls_cert", "tls_key", "tls_insecure", "timeout_seconds", "__required"} {
			delete(properties, name)
		}
	}
	if required, ok := extra["__required"]; ok {
		schema["required"] = required
	}
	encoded, _ := json.Marshal(schema)
	return encoded
}

func nacosSchema(extra map[string]any) json.RawMessage {
	schema := nacos.InputSchema(extra)
	if properties, ok := schema["properties"].(map[string]any); ok {
		for _, name := range []string{"host", "username", "password", "access_token", "tls_ca", "tls_cert", "tls_key", "tls_insecure", "timeout_seconds", "__required"} {
			delete(properties, name)
		}
	}
	if required, ok := extra["__required"]; ok {
		schema["required"] = required
	}
	encoded, _ := json.Marshal(schema)
	return encoded
}

func repoSchema(extra map[string]any) json.RawMessage {
	schema := repository.InputSchema(extra)
	properties, _ := schema["properties"].(map[string]any)
	for _, name := range []string{"path", "url", "branch", "username", "password", "timeout_seconds", "storage_backend", "storage_key", "s3_endpoint", "s3_bucket", "s3_prefix"} {
		delete(properties, name)
	}
	if required, ok := extra["__required"]; ok {
		schema["required"] = required
	}
	delete(properties, "__required")
	encoded, _ := json.Marshal(schema)
	return encoded
}

func databaseReadOnlyQuerySchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["query"],"properties":{"query":{"type":"string","minLength":1,"maxLength":10000,"description":"只读 SQL 查询。仅允许该数据库方言支持的 SELECT、WITH 或元数据 SHOW；可带普通注释和一个结尾分号，禁止写入、锁定、可执行注释和未知函数。最大 10000 UTF-8 字节。"},"max_rows":{"type":"integer","minimum":1,"maximum":500,"description":"最多返回的数据行数。"},"max_bytes":{"type":"integer","minimum":1024,"maximum":262144,"description":"最多返回的结果字节数。"}},"additionalProperties":false}`)
}

func mongodbDirectSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false}`)
}
func mongodbCollectionSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"collection":{"type":"string","minLength":1,"maxLength":255,"description":"MongoDB 集合名称；配置了应用关联时可省略并使用关联集合。"}},"additionalProperties":false}`)
}
func mongodbQuerySchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["collection"],"properties":{"collection":{"type":"string","minLength":1,"maxLength":255,"description":"要查询的集合名称。"},"filter":{"type":"object","additionalProperties":true,"description":"MongoDB 只读查询过滤条件。"},"projection":{"type":"object","additionalProperties":true,"description":"要返回的字段投影。"},"sort":{"type":"object","additionalProperties":true,"description":"查询结果排序规则。"},"limit":{"type":"integer","minimum":1,"maximum":500,"description":"最多返回的文档数。"}},"additionalProperties":false}`)
}

func mysqlDirectSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false}`)
}
func oracleDirectSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false}`)
}
func oceanBaseDirectSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false}`)
}
func redisDirectSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false}`)
}
func rmqSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false}`)
}

func mysqlColumnsSchema() json.RawMessage  { return relationalColumnsSchema("") }
func oracleColumnsSchema() json.RawMessage { return relationalColumnsSchema("最长 128 个字符。") }
func oceanBaseColumnsSchema() json.RawMessage {
	return relationalColumnsSchema("最长 128 个字符。")
}
func relationalColumnsSchema(extra string) json.RawMessage {
	description := "数据库 Schema 名称。"
	if extra != "" {
		description += extra
	}
	return json.RawMessage(`{"type":"object","required":["schema","table"],"properties":{"schema":{"type":"string","minLength":1,"maxLength":128,"description":"` + description + `"},"table":{"type":"string","minLength":1,"maxLength":128,"description":"数据库表名称。"}},"additionalProperties":false}`)
}
func mysqlSlowQueriesSchema() json.RawMessage     { return slowQueriesSchema() }
func oracleSlowQueriesSchema() json.RawMessage    { return slowQueriesSchema() }
func oceanBaseSlowQueriesSchema() json.RawMessage { return slowQueriesSchema() }
func slowQueriesSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","minimum":1,"maximum":100,"description":"最多返回的慢查询数。"},"min_total_ms":{"type":"number","minimum":0,"description":"累计执行时间的最小毫秒数。"}},"additionalProperties":false}`)
}

func postgreSQLColumnsSchema() json.RawMessage     { return relationalColumnsSchema("") }
func postgreSQLSlowQueriesSchema() json.RawMessage { return slowQueriesSchema() }
func postgreSQLExplainSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["query"],"properties":{"schema":{"type":"string","description":"可选的 PostgreSQL Schema 名称。"},"query":{"type":"string","minLength":1,"maxLength":10000,"description":"需要解释的只读 SQL 查询。"}},"additionalProperties":false}`)
}
func postgreSQLDirectSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false}`)
}

func redisQuerySchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["command","arguments"],"properties":{"command":{"type":"string","description":"要执行的只读 Redis 命令。","enum":["GET","MGET","HGET","HMGET","HLEN","HEXISTS","SCARD","SISMEMBER","ZCARD","ZSCORE","LLEN","LINDEX","LRANGE","ZRANGE","STRLEN","TTL","PTTL","TYPE","EXISTS"]},"arguments":{"type":"array","items":{"type":"string","minLength":1},"minItems":1,"maxItems":101,"description":"命令参数列表，不包含命令名称。"}},"additionalProperties":false}`)
}

func esSchema(name string) json.RawMessage {
	switch name {
	case "elasticsearch_index_mapping":
		return json.RawMessage(`{"type":"object","required":["index"],"properties":{"index":{"type":"string","minLength":1,"description":"Elasticsearch 索引名称。"}},"additionalProperties":false}`)
	case "elasticsearch_query":
		return json.RawMessage(`{"type":"object","required":["index","query"],"properties":{"index":{"type":"string","minLength":1,"maxLength":255,"description":"Elasticsearch 索引名称。"},"query":{"type":"object","minProperties":1,"additionalProperties":true,"description":"Elasticsearch Query DSL 查询对象。"},"source":{"type":"array","items":{"type":"string"},"maxItems":100,"description":"需要返回的字段列表。"},"sort":{"type":"array","items":{},"maxItems":20,"description":"查询排序规则。"},"limit":{"type":"integer","minimum":1,"maximum":500,"description":"最多返回的文档数。"}},"additionalProperties":false}`)
	default:
		return json.RawMessage(`{"type":"object","additionalProperties":false}`)
	}
}

func kafkaSchema(name string) json.RawMessage {
	switch name {
	case "kafka_topic_partitions":
		return json.RawMessage(`{"type":"object","required":["topic"],"properties":{"topic":{"type":"string","minLength":1,"description":"Kafka 主题名称。"}},"additionalProperties":false}`)
	case "kafka_consumer_lag":
		return json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","minimum":1,"maximum":1000,"description":"最多返回的消费者组数。"}},"additionalProperties":false}`)
	default:
		return json.RawMessage(`{"type":"object","additionalProperties":false}`)
	}
}

func rocketMQSchema(name string) json.RawMessage {
	switch name {
	case "rocketmq_topic_routes":
		return json.RawMessage(`{"type":"object","required":["topic"],"properties":{"topic":{"type":"string","minLength":1,"description":"RocketMQ Topic 名称。"}},"additionalProperties":false}`)
	default:
		return json.RawMessage(`{"type":"object","additionalProperties":false}`)
	}
}

func natsSchema(name string) json.RawMessage {
	switch name {
	case "nats_streams":
		return json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","minimum":1,"maximum":100,"description":"最多返回的 Stream 数。"}},"additionalProperties":false}`)
	case "nats_stream_info":
		return json.RawMessage(`{"type":"object","required":["stream"],"properties":{"stream":{"type":"string","minLength":1,"description":"JetStream 中的确切 Stream 名称。"}},"additionalProperties":false}`)
	case "nats_consumers":
		return json.RawMessage(`{"type":"object","required":["stream"],"properties":{"stream":{"type":"string","minLength":1,"description":"JetStream 中的确切 Stream 名称。"},"limit":{"type":"integer","minimum":1,"maximum":100,"description":"最多返回的 Consumer 数。"}},"additionalProperties":false}`)
	case "nats_consumer_info":
		return json.RawMessage(`{"type":"object","required":["stream","consumer"],"properties":{"stream":{"type":"string","minLength":1,"description":"JetStream 中的确切 Stream 名称。"},"consumer":{"type":"string","minLength":1,"description":"该 Stream 下的确切 Consumer 名称。"}},"additionalProperties":false}`)
	default:
		return json.RawMessage(`{"type":"object","additionalProperties":false}`)
	}
}
