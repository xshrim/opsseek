UPDATE resource_schemas
SET schema = jsonb_set(
    schema,
    '{properties}',
    (schema->'properties') - 'scheme' - 'context_path' || jsonb_build_object(
        'host', jsonb_build_object(
            'type', 'string',
            'title', '服务地址',
            'format', 'uri',
            'minLength', 1
        ),
        'tls_insecure', jsonb_build_object(
            'type', 'boolean',
            'title', '跳过 TLS 校验',
            'default', false
        )
    )
)
WHERE kind = 'Nacos' AND version = 1;
