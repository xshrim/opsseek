import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import ExpertsPage from './ExpertsPage.svelte';
import {
  api,
  type ExpertCatalogItem,
  type ExpertGroupCatalogItem
} from '../../lib/api';

let component: ReturnType<typeof mount>;
afterEach(async () => {
  if (component) await unmount(component);
  document.body.innerHTML = '';
  vi.restoreAllMocks();
});

it('shows all experts and groups when no kind filters are selected', async () => {
  const expert: ExpertCatalogItem = {
    id: 'expert-id',
    scope_id: 'scope',
    source: 'user',
    name: '测试专家',
    description: '',
    tags: [],
    config: { version: '1.0.0' },
    status: 'active'
  };
  const group: ExpertGroupCatalogItem = {
    id: 'group-id',
    scope_id: 'scope',
    source: 'user',
    name: '测试专家组',
    description: '',
    tags: [],
    config: { version: '1.0.0' },
    status: 'active'
  };
  vi.spyOn(api, 'expertGroups').mockResolvedValue({
    items: [group],
    total: 1,
    has_more: false,
    next: null
  });
  vi.spyOn(api, 'experts').mockResolvedValue({
    items: [expert],
    total: 1,
    has_more: false,
    next: null
  });
  vi.spyOn(api, 'expertGroups').mockResolvedValue({
    items: [
      {
        ...group
      }
    ],
    total: 1,
    has_more: false,
    next: null
  });
  component = mount(ExpertsPage, {
    target: document.body,
    props: {
      scopeId: 'scope',
      scopeName: () => '平台',
      onNotice: () => {},
      onError: () => {}
    }
  });
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('测试专家组')
  );

  const filters = document.querySelectorAll<HTMLButtonElement>(
    '.expert-kind-filters button'
  );
  filters[0].click();
  filters[1].click();
  flushSync();

  expect(filters[0].getAttribute('aria-pressed')).toBe('false');
  expect(filters[1].getAttribute('aria-pressed')).toBe('false');
  await vi.waitFor(() => {
    expect(document.body.textContent).toContain('测试专家');
    expect(document.body.textContent).toContain('测试专家组');
  });
});

it('appends the next server page to the expert card grid', async () => {
  const expert = (id: string, name: string): ExpertCatalogItem => ({
    id,
    scope_id: 'scope',
    source: 'user',
    name,
    description: '',
    tags: [],
    config: { version: '1.0.0' },
    status: 'active'
  });
  vi.spyOn(api, 'expertGroups').mockResolvedValue({
    items: [],
    total: 0,
    has_more: false,
    next: null
  });
  vi.spyOn(api, 'experts').mockImplementation(async (_scope, _query, page) => ({
    items:
      page === 1
        ? [expert('expert-1', '第一位专家')]
        : [expert('expert-2', '第二位专家')],
    total: 11,
    has_more: page === 1,
    next: page === 1 ? 'next' : null
  }));
  vi.spyOn(api, 'expertGroups').mockResolvedValue({
    items: [],
    total: 0,
    has_more: false,
    next: null
  });
  component = mount(ExpertsPage, {
    target: document.body,
    props: {
      scopeId: 'scope',
      scopeName: () => '平台',
      onNotice: () => {},
      onError: () => {}
    }
  });

  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('第一位专家')
  );
  document
    .querySelector<HTMLButtonElement>('.expert-load-more button')
    ?.click();
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('第二位专家')
  );

  expect(document.body.textContent).toContain('第一位专家');
  expect(api.experts).toHaveBeenCalledTimes(2);
});
