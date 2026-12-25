import { it, expect } from 'vitest';
import type { ResourceSchema } from '../../lib/api';
import { resourceToolsFor } from './resourceTools';
it('displays the tools declared by the matching resource schema', () => {
  const tools = [{ name: 'mongodb_query', description: '查询' }];
  const schemas = [{ kind: 'MongoDB', tools }] as ResourceSchema[];
  expect(resourceToolsFor('MongoDB', schemas)).toEqual(tools);
  expect(resourceToolsFor('Redis', schemas)).toEqual([]);
});
