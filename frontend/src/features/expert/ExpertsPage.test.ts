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
  vi.spyOn(api, 'expertGroups').mockResolvedValue({ items: [group] });
  vi.spyOn(api, 'expertsPage').mockResolvedValue({
    items: [expert],
    total: 1,
    page: 1,
    page_size: 10
  });
  vi.spyOn(api, 'expertGroupsPage').mockResolvedValue({
    items: [
      {
        ...group
      }
    ],
    total: 1,
    page: 1,
    page_size: 10
  });
  component = mount(ExpertsPage, {
    target: document.body,
    props: {
      profiles: [expert],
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
  expect(document.body.textContent).toContain('测试专家');
  expect(document.body.textContent).toContain('测试专家组');
});
