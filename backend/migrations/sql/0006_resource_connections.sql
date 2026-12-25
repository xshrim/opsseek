-- Direct URL requirements are enforced by the resource service. An Agent
-- can rely on the MCP server's connection without an endpoint override.
UPDATE resource_schemas
SET schema = jsonb_set((schema - 'required') #- '{properties,secure}', '{properties,tls_insecure}',
    '{"type":"boolean","title":"跳过 TLS 校验","default":false}'::jsonb)
WHERE kind IN ('Prometheus','Loki','Tempo','Jaeger','Skywalking','Alertmanager','MinIO') AND version = 1;

UPDATE resource_schemas SET schema = schema #- '{properties,port}' WHERE kind = 'Nacos' AND version = 1;
UPDATE resources SET config = config - 'database' - 'auth_database' WHERE kind = 'MongoDB' AND config ?| ARRAY['database','auth_database'];
UPDATE resources SET config = config - 'tls' WHERE kind = 'Kafka' AND config ? 'tls';
UPDATE resources SET config = (config - 'secure') || jsonb_build_object('endpoint',
    CASE WHEN config->>'endpoint' ~* '^https?://' THEN config->>'endpoint'
         WHEN config->>'secure' = 'true' THEN 'https://' || (config->>'endpoint')
         ELSE 'http://' || (config->>'endpoint') END)
WHERE kind = 'MinIO' AND config ? 'secure' AND config ? 'endpoint';
UPDATE resources SET config = config - 'secure' WHERE kind = 'MinIO' AND config ? 'secure';

WITH addresses AS (
    SELECT id, config, regexp_match(config->>'host', '^(https?://)?(\[[^]]+\]|[^:/]+)(:[0-9]+)?(/.*)?$', 'i') AS parts
    FROM resources WHERE kind = 'Nacos' AND config ? 'host'
)
UPDATE resources r SET config = (a.config - 'port' - 'scheme' - 'context_path') ||
  jsonb_build_object('host', coalesce(a.parts[1], nullif(a.config->>'scheme','') || '://', 'http://') ||
    a.parts[2] || coalesce(a.parts[3], ':' || (a.config->>'port'), '') ||
    coalesce(a.parts[4], '/' || ltrim(a.config->>'context_path','/'), ''))
FROM addresses a WHERE r.id = a.id AND a.parts IS NOT NULL;
UPDATE resources SET config = config - 'port' - 'scheme' - 'context_path' WHERE kind = 'Nacos' AND NOT config ? 'host';

INSERT INTO resource_schemas
SELECT id, kind, 1, '{"type":"object","additionalProperties":false,"properties":{
    "hosts":{"type":"array","minItems":1,"maxItems":16,"uniqueItems":true,"items":{"type":"string","minLength":1}},
    "replica_refs":{"type":"array","maxItems":15,"uniqueItems":true,"items":{"type":"string","minLength":1}},"port":{"type":"integer","minimum":1,"maximum":65535},
    "username":{"type":"string"},"auth_method":{"enum":["key","password"]},
    "timeout_seconds":{"type":"integer","minimum":1,"maximum":300},
    "service_name":{"type":"string"},"config_path":{"type":"string"},"access_log":{"type":"string"},
    "error_log":{"type":"string"},"stub_url":{"type":"string"}
}}'::jsonb, 'active', now(), kind, '通过 SSH 或本机 MCP 只读采集服务状态、配置、日志和 stub_status。', icon
FROM (VALUES
    ('7f42fbf3-244e-465d-a2ad-110751231b31','Nginx','iconify:simple-icons:nginx'),
    ('7f42fbf3-244e-465d-a2ad-110751231b32','TongHttpServer','lucide:Server')
) AS definitions(id,kind,icon);
