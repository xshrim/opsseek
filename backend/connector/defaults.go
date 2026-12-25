package connector

import "net/http"

func DefaultRegistry(limits Limits) (*Registry, error) {
	registry := NewRegistry()
	client := &http.Client{CheckRedirect: sameHostRedirect}
	registrations := []struct {
		kind    string
		factory Factory
	}{
		{kind: "Artifact", factory: newArtifactAdapter}, {kind: "Nginx", factory: newWebAdapter}, {kind: "TongHttpServer", factory: newWebAdapter},
		{kind: "Docker", factory: func(target Target) (Adapter, error) {
			return newDockerAdapter(target), nil
		}},
		{kind: "Host", factory: func(target Target) (Adapter, error) {
			return newHostAdapter(target)
		}},
		{kind: "Kubernetes", factory: func(target Target) (Adapter, error) {
			return newKubernetesAdapter(target, limits)
		}},
		{kind: "Prometheus", factory: func(target Target) (Adapter, error) {
			return newPrometheusAdapter(target, client, limits)
		}},
		{kind: "Loki", factory: func(target Target) (Adapter, error) {
			return newLokiAdapter(target, client, limits)
		}},
		{kind: "Tempo", factory: func(target Target) (Adapter, error) {
			return newObservabilityHealthAdapter("Tempo", "/ready", target, client, limits)
		}},
		{kind: "Jaeger", factory: func(target Target) (Adapter, error) {
			return newObservabilityHealthAdapter("Jaeger", "/", target, client, limits)
		}},
		{kind: "Skywalking", factory: func(target Target) (Adapter, error) {
			return newObservabilityHealthAdapter("Skywalking", "/healthCheck", target, client, limits)
		}},
		{kind: "Alertmanager", factory: func(target Target) (Adapter, error) {
			return newObservabilityHealthAdapter("Alertmanager", "/-/ready", target, client, limits)
		}},
		{kind: "PostgreSQL", factory: func(target Target) (Adapter, error) {
			return newPostgreSQLAdapter(target, limits)
		}},
		{kind: "Redis", factory: func(target Target) (Adapter, error) {
			return newRedisAdapter(target, limits)
		}},
		{kind: "TongRDS", factory: func(target Target) (Adapter, error) {
			return newTongRDSAdapter(target, limits)
		}},
		{kind: "MongoDB", factory: func(target Target) (Adapter, error) {
			return newMongoDBAdapter(target, limits)
		}},
		{kind: "MySQL", factory: func(target Target) (Adapter, error) {
			return newMySQLAdapter(target, limits)
		}},
		{kind: "Oracle", factory: func(target Target) (Adapter, error) {
			return newOracleAdapter(target, limits)
		}},
		{kind: "OceanBase", factory: func(target Target) (Adapter, error) {
			return newOceanBaseAdapter(target, limits)
		}},
		{kind: "RabbitMQ", factory: func(target Target) (Adapter, error) { return newRabbitMQAdapter(target, limits) }},
		{kind: "NATS", factory: func(target Target) (Adapter, error) { return newNATSAdapter(target, limits) }},
		{kind: "MinIO", factory: func(target Target) (Adapter, error) { return newMinIOAdapter(target, limits) }},
		{kind: "Nacos", factory: func(target Target) (Adapter, error) { return newNacosAdapter(target, limits) }},
		{kind: "Elasticsearch", factory: newElasticsearchAdapter},
		{kind: "Kafka", factory: func(target Target) (Adapter, error) {
			return newKafkaAdapter(target, limits)
		}},
		{kind: "RocketMQ", factory: func(target Target) (Adapter, error) {
			return newRocketMQAdapter(target, limits)
		}},
	}
	for _, registration := range registrations {
		if err := registry.Register(registration.kind, registration.factory); err != nil {
			return nil, err
		}
	}
	return registry, nil
}
