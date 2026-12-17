-- The executor supports dependency edges only. Remove the unused edge
-- condition and condition-node type from the active workflow resource schema.
UPDATE resource_schemas
SET schema = jsonb_set(
    schema #- '{properties,edges,items,properties,condition}',
    '{properties,nodes,items,properties,type,enum}',
    COALESCE((
        SELECT jsonb_agg(value)
        FROM jsonb_array_elements(schema #> '{properties,nodes,items,properties,type,enum}') AS values(value)
        WHERE value <> '"condition"'::jsonb
    ), '[]'::jsonb)
)
WHERE kind = 'Workflow';

UPDATE resource_schemas
SET description = '由 Agent、Skill、Tool、检索、并行和审批节点组成的版本化 DAG。'
WHERE kind = 'Workflow';
