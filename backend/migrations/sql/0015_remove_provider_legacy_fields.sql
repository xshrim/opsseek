-- Provider status and model status/tags are the sole lifecycle and capability
-- contracts. Remove the duplicate fields instead of translating them at read time.
UPDATE providers
SET config = jsonb_set(
    jsonb_set(
        config - 'enabled',
        '{icon}',
        to_jsonb(COALESCE(NULLIF(config->>'icon', ''), 'lucide:Bot')),
        true
    ),
    '{models}',
    COALESCE((
        SELECT jsonb_agg(
            jsonb_set(
                jsonb_set(
                    model - 'enabled' - 'capabilities',
                    '{tags}',
                    COALESCE(model->'tags', model->'capabilities', '[]'::jsonb),
                    true
                ),
                '{status}',
                to_jsonb(COALESCE(NULLIF(model->>'status', ''), CASE WHEN COALESCE((model->>'enabled')::boolean, true) THEN 'active' ELSE 'disabled' END)),
                true
            ) ORDER BY ord
        )
        FROM jsonb_array_elements(COALESCE(config->'models', '[]'::jsonb)) WITH ORDINALITY AS items(model, ord)
    ), '[]'::jsonb),
    true
)
;
