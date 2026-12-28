import { expect, it } from 'vitest';
import { parseLabels, labelEntries } from './inspectionTargets';
it('round trips labels and preserves embedded equals signs', () => {
  const labels = { env: 'prod', token: 'a=b', 类: '值' };
  expect(parseLabels([' env = prod ', 'token=a=b', '类=值'])).toEqual({
    labels,
    error: ''
  });
  expect(parseLabels(labelEntries(labels)).labels).toEqual(labels);
});
it('rejects invalid or duplicate keys without submitting a partial selection', () => {
  for (const entries of [
    ['env'],
    [' =prod'],
    ['env=  '],
    ['env=prod', ' env =test'],
    ['😀'.repeat(121) + '=a'],
    ['env=' + 'a'.repeat(501)],
    Array.from({ length: 65 }, (_, i) => i + '=x')
  ]) {
    expect(parseLabels(entries)).toEqual({
      labels: {},
      error: expect.any(String)
    });
    expect(parseLabels(entries).error).toBeTruthy();
  }
  expect(parseLabels(['😀'.repeat(120) + '=' + 'x'.repeat(500)]).error).toBe(
    ''
  );
  expect(parseLabels([]).error).toBe('');
});
