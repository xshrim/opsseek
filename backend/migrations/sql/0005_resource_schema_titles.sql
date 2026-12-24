-- Keep resource schema display names in sync with the current resource forms.
-- The initial migration remains immutable because its checksum is part of the
-- migration history contract.
UPDATE resources
SET kind = 'Elasticsearch'
WHERE kind = 'ElasticSearch';

UPDATE resource_schemas
SET schema = jsonb_set(schema, '{properties,url,title}', to_jsonb('服务地址'::text), false)
WHERE schema #>> '{properties,url,title}' = '服务 URL';

UPDATE resource_schemas
SET schema = jsonb_set(schema, '{properties,url,title}', to_jsonb('Management API 地址'::text), false)
WHERE kind = 'RabbitMQ' AND schema #>> '{properties,url,title}' = 'Management API URL';

UPDATE resource_schemas
SET schema = jsonb_set(schema, '{properties,host,title}', to_jsonb('服务地址'::text), false)
WHERE kind = 'Nacos' AND schema #>> '{properties,host,title}' = '主机';

UPDATE resource_schemas
SET schema = jsonb_set(schema, '{properties,token,title}', to_jsonb('Access Token'::text), false)
WHERE schema #>> '{properties,token,title}' IN ('访问 Token', '访问令牌');

UPDATE resource_schemas
SET schema = jsonb_set(schema, '{properties,url,title}', to_jsonb('仓库地址'::text), false)
WHERE kind = 'Artifact' AND schema #>> '{properties,url,title}' = '仓库 URL';

UPDATE resource_schemas
SET schema = jsonb_set(schema, '{properties,url,title}', to_jsonb('仓库地址'::text), false)
WHERE kind = 'Repository' AND schema #>> '{properties,url,title}' = 'Git 仓库 URL';

UPDATE resource_schemas
SET schema = jsonb_set(
    jsonb_set(
        jsonb_set(schema, '{properties,base_url,title}', to_jsonb('服务地址'::text), false),
        '{properties,dataset_id,title}', to_jsonb('数据集 ID'::text), false
    ),
    '{properties,api_key,title}', to_jsonb('数据集 API Key'::text), false
)
WHERE kind = 'KnowledgeBase';

UPDATE resource_schemas
SET schema = jsonb_set(
    jsonb_set(
        schema #- '{properties,database}',
        '{properties,host,title}',
        to_jsonb('数据库主机'::text),
        false
    ),
    '{properties,auth_source,title}',
    to_jsonb('数据库名'::text),
    false
)
WHERE kind = 'MongoDB';
