import { expect, it } from 'vitest';
import {
  expandKeyword,
  freeSearchQuery,
  parseSearchFields
} from './searchInput';

it('supports the shared q field without requiring a field menu', () => {
  expect(expandKeyword('q:数据库')).toBe('数据库');
  expect(expandKeyword('slow q:"acme cloud" provider:gpt')).toBe(
    'slow acme cloud provider:gpt'
  );
  expect(expandKeyword('https://example.com provider:"a q:test"')).toBe(
    'https://example.com provider:"a q:test"'
  );
});

const fields = [
  { key: 'provider', label: '渠道' },
  { key: 'model', label: '模型' }
];

it('parses manually entered field queries alongside ordinary keywords', () => {
  const query = 'slow request provider:"Acme Cloud" model:gpt';

  expect(parseSearchFields(query, fields)).toEqual({
    provider: 'Acme Cloud',
    model: 'gpt'
  });
  expect(freeSearchQuery(query, fields)).toBe('slow request');
});

it('matches only literal field names and leaves unknown quoted fields intact', () => {
  const options = [{ key: 'meta.id', label: 'ID' }, ...fields];
  const query = 'term metaXid:1 note:"a provider:test" meta.id:42';
  expect(parseSearchFields(query, options)).toEqual({ 'meta.id': '42' });
  expect(freeSearchQuery(query, options)).toBe(
    'term metaXid:1 note:"a provider:test"'
  );
});

it('leaves ordinary keyword searches unchanged', () => {
  expect(parseSearchFields('slow database request', fields)).toEqual({});
  expect(freeSearchQuery('slow database request', fields)).toBe(
    'slow database request'
  );
});
