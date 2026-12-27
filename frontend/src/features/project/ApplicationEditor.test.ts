import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import { api, type Application, type Resource } from '../../lib/api';
import ApplicationEditor from './ApplicationEditor.svelte';

let dialog: ReturnType<typeof mount>;
function open(initialApplication: Application | null = null) {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  );
  Object.defineProperty(HTMLDialogElement.prototype, 'showModal', {
    configurable: true,
    value: vi.fn()
  });
  const onSave = vi.fn();
  dialog = mount(ApplicationEditor, {
    target: document.body,
    props: {
      initialApplication,
      resources: [{ id: 'k', kind: 'Kubernetes', name: 'cluster' } as Resource],
      onSave,
      onCancel: vi.fn()
    }
  });
  flushSync();
  return onSave;
}
afterEach(async () => {
  await unmount(dialog);
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function click(selector: string) {
  document.querySelector<HTMLButtonElement>(selector)!.click();
  flushSync();
}

it('keeps manual creation separate from discovery and checks only the first result', async () => {
  vi.spyOn(api, 'kubernetesNamespaces').mockResolvedValue({
    items: [{ name: 'default' }],
    total: 1,
    has_more: false,
    next: null
  });
  const items = ['orders', 'billing'].map((name) => ({
    key: name,
    name,
    identity: name,
    runtime_kind: 'cloud_native',
    replicas: 0,
    instances: []
  }));
  vi.spyOn(api, 'applicationCandidates')
    .mockResolvedValueOnce({ items, count: items.length })
    .mockResolvedValueOnce({ items: [], count: 0 });
  const onSave = open();
  expect(document.body.textContent).not.toContain('实例端点');
  expect(document.body.textContent).not.toContain('保存后按实例自动获取');
  expect(
    document.querySelector('.runtime-choice-grid .selected')?.textContent
  ).toContain('Kubernetes');
  expect(document.querySelector('.application-candidate')).toBeNull();
  click('[aria-label="Kubernetes 运行资源"]');
  click('.dropdown-select-option');
  await vi.waitFor(() =>
    expect(
      document.querySelector<HTMLInputElement>(
        '[aria-label="Kubernetes 命名空间"]'
      )?.value
    ).toBe('default')
  );
  click('[aria-label="发现应用"]');
  const checked = () =>
    Array.from(
      document.querySelectorAll<HTMLInputElement>(
        '.application-candidate-check'
      ),
      (node) => node.checked
    );
  await vi.waitFor(() => expect(checked()).toEqual([true, false]));
  click('.modal-dialog-actions .primary');
  expect(onSave).toHaveBeenCalledWith([
    expect.objectContaining({ name: 'orders' })
  ]);
  await vi.waitFor(() =>
    expect(
      document.querySelector('.modal-dialog-actions .primary:enabled')
    ).not.toBeNull()
  );
  click('[aria-label="选择 billing"]');
  expect(checked()).toEqual([true, true]);
  click('[aria-label="发现应用"]');
  expect(api.applicationCandidates).toHaveBeenCalledTimes(2);
  await vi.waitFor(() => expect(checked()).toEqual([]));
  expect(document.querySelector('.application-candidate')).toBeNull();
  for (const [placeholder, value] of [
    ['payments-api', 'manual-app'],
    ['支付 API', '手工应用']
  ]) {
    const input = document.querySelector<HTMLInputElement>(
      `input[placeholder="${placeholder}"]`
    )!;
    input.value = value;
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
  }
  click('.modal-dialog-actions .primary');
  expect(onSave).toHaveBeenLastCalledWith([
    expect.objectContaining({ name: '手工应用', instances: [] })
  ]);
});

it('keeps the stored runtime and name when editing an application without instances', () => {
  open({
    id: 'orders',
    name: '订单',
    runtime_kind: 'containerized',
    project_id: 'shop',
    description: '',
    status: 'active',
    critical: false,
    dependencies: [],
    relations: [],
    created_at: '',
    updated_at: '',
    instances: [],
    labels: {},
    technical_owner_ids: [],
    operations_owner_ids: []
  });
  expect(
    document.querySelector('.runtime-choice-grid .selected')?.textContent
  ).toContain('Docker');
  expect(document.body.textContent).not.toContain('实例端点');
  expect(
    document.querySelector('.application-candidate')?.textContent
  ).toContain('订单');
});
