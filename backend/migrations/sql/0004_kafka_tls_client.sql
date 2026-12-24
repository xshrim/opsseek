UPDATE resource_schemas
SET schema = jsonb_set(
    schema,
    '{properties}',
    ((schema->'properties') - 'tls') || jsonb_build_object(
        'tls_insecure', jsonb_build_object(
            'type', 'boolean',
            'title', '跳过 TLS 校验',
            'default', false
        )
    )
)
WHERE kind = 'Kafka' AND version = 1;
