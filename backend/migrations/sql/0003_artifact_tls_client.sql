UPDATE resource_schemas
SET schema = jsonb_set(
    jsonb_set(
        jsonb_set(
            jsonb_set(
                schema,
                '{required}',
                '["url", "provider", "namespace"]'::jsonb
            ),
            '{properties,url,title}',
            '"仓库地址"'::jsonb
        ),
        '{properties,token,title}',
        '"Access Token"'::jsonb
    ),
    '{properties,tls_insecure}',
    '{"type":"boolean","title":"跳过 TLS 校验","default":false}'::jsonb
)
WHERE kind = 'Artifact' AND version = 1;
