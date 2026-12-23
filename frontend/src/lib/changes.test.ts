import { it, expect } from 'vitest';
import { changedFields, configChanges } from './changes';
it('preserves explicit clears and ignores equivalent settings', () => {
  expect(
    changedFields(
      {
        active: true,
        count: 2,
        labels: { a: '1', b: '2' },
        list: ['a'],
        description: 'demo'
      },
      {
        active: false,
        count: 0,
        labels: { b: '2', a: '1' },
        list: [],
        description: ''
      }
    )
  ).toEqual({ active: false, count: 0, list: [], description: '' });
  expect(
    configChanges(
      { headers: { remove: 'x', keep: 'y' }, list: [1] },
      { headers: { keep: 'y' }, list: [] }
    )
  ).toEqual({ headers: { remove: null }, list: [] });
});
