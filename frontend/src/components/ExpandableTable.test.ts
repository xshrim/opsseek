import { afterEach, expect, it } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import ExpandableTable from './ExpandableTable.svelte';

let component: ReturnType<typeof mount> | undefined;

afterEach(async () => {
  if (component) await unmount(component);
  component = undefined;
  document.body.innerHTML = '';
});

it('omits the empty row divider when configured', () => {
  component = mount(ExpandableTable, {
    target: document.body,
    props: {
      columns: [{ key: 'name', label: '任务' }],
      rows: [],
      emptyText: '当前作用域还没有巡检任务。',
      emptyRowBorder: false
    }
  });
  flushSync();

  expect(
    document
      .querySelector('.expandable-table-empty')
      ?.classList.contains('no-border')
  ).toBe(true);
});
