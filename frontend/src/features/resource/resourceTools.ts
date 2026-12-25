import type { ResourceSchema } from '../../lib/api';
export function resourceToolsFor(kind: string, schemas: ResourceSchema[]) {
  return schemas.find((schema) => schema.kind === kind)?.tools ?? [];
}
