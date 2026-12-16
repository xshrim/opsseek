import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import MarkdownEditor from './MarkdownEditor.svelte';

const { MockVditor } = vi.hoisted(() => ({
  MockVditor: class {
    static instances = 0;
    static lastPreview:
      | {
          markdown?: { codeBlockPreview?: boolean };
          hljs?: { enable?: boolean };
        }
      | undefined;
    private value: string;
    private readonly content: HTMLDivElement;
    private readonly input?: (value: string) => void;

    constructor(
      host: HTMLElement,
      options: {
        value?: string;
        preview?: {
          markdown?: { codeBlockPreview?: boolean };
          hljs?: { enable?: boolean };
        };
        input?: (value: string) => void;
        after?: () => void;
      }
    ) {
      MockVditor.instances += 1;
      this.value = options.value ?? '';
      this.input = options.input;
      MockVditor.lastPreview = options.preview;
      this.content = document.createElement('div');
      this.content.className = 'vditor-wysiwyg';
      this.content.contentEditable = 'true';
      this.content.textContent = this.value;
      this.content.addEventListener('input', () => {
        this.value = this.content.textContent ?? '';
        this.input?.(this.value);
      });
      host.append(this.content);
      queueMicrotask(() => options.after?.());
    }

    getValue() {
      return this.value;
    }
    setValue(value: string) {
      this.value = value;
      this.content.textContent = value;
    }
    insertValue(value: string) {
      this.setValue(this.value + value);
      this.input?.(this.value);
    }
    focus() {}
    disabled() {}
    enable() {}
    destroy() {
      this.content.remove();
    }
  }
}));

vi.mock('vditor', () => ({ default: MockVditor }));

let component: ReturnType<typeof mount>;
afterEach(async () => {
  if (component) await unmount(component);
  MockVditor.instances = 0;
  document.body.innerHTML = '';
});

it('keeps source intact when switching modes and preserves tables and code after visual edits', async () => {
  const source =
    '# 中文标题\n\n| 项目 | 状态 |\n| --- | --- |\n| 数据库 | 正常 |\n\n```sql\nSELECT count(*) FROM orders\n```\n\n- [x] 已检查';
  component = mount(MarkdownEditor, {
    target: document.body,
    props: { value: source }
  });
  flushSync();
  const click = (label: string) => {
    const button = document.querySelector<HTMLButtonElement>(
      `button[aria-label="${label}"]`
    )!;
    button.click();
    flushSync();
  };
  click('切换至所见即所得');
  await new Promise((resolve) => setTimeout(resolve, 0));
  flushSync();
  expect(document.querySelector('.vditor-wysiwyg')?.textContent).toContain(
    '数据库'
  );
  expect(document.querySelector('.vditor-wysiwyg')?.textContent).toContain(
    'SELECT count(*)'
  );
  click('切换至 Markdown 源码');
  expect(document.querySelector('textarea')!.value).toBe(source);
  click('切换至所见即所得');
  await new Promise((resolve) => setTimeout(resolve, 0));
  flushSync();
  const editor = document.querySelector('.vditor-wysiwyg')!;
  editor.textContent = source.replace('# 中文标题', '# 修改标题');
  editor.dispatchEvent(new InputEvent('input', { bubbles: true }));
  await new Promise((resolve) => setTimeout(resolve, 20));
  flushSync();
  click('切换至 Markdown 源码');
  expect(MockVditor.instances).toBe(1);
  const updated = document.querySelector('textarea')!.value;
  expect(updated).toContain('修改标题');
  expect(updated).toContain('数据库');
  expect(updated).toContain('```sql\nSELECT count(*) FROM orders');
});

it('retains unsupported Markdown in source mode instead of dropping it', () => {
  const source =
    '![证据][attachment]\n\n[attachment]: evidence.png\n\n<div>原始内容</div>';
  component = mount(MarkdownEditor, {
    target: document.body,
    props: { value: source }
  });
  flushSync();
  expect(
    document.querySelector<HTMLButtonElement>(
      'button[aria-label="切换至所见即所得"]'
    )?.disabled
  ).toBe(true);
  expect(document.querySelector('textarea')!.value).toBe(source);
});

it('allows Markdown comment examples to switch modes without losing their text', async () => {
  const marker =
    '<!-- inspection-result: normal|notice|warning|critical; notify|skip; reason -->';
  component = mount(MarkdownEditor, {
    target: document.body,
    props: { value: `## Result\n\n\`${marker}\`` }
  });
  flushSync();
  const visualButton = document.querySelector<HTMLButtonElement>(
    'button[aria-label="切换至所见即所得"]'
  )!;
  expect(visualButton.disabled).toBe(false);
  visualButton.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
  flushSync();
  document
    .querySelector<HTMLButtonElement>(
      'button[aria-label="切换至 Markdown 源码"]'
    )!
    .click();
  flushSync();
  expect(document.querySelector('textarea')!.value).toContain(marker);
});

it('preserves SKILL.md frontmatter while visually editing its Markdown body', async () => {
  const frontmatter =
    '---\nname: demo-skill\ndescription: 检查服务\nmetadata:\n  display: 演示技能\n---\n\n';
  component = mount(MarkdownEditor, {
    target: document.body,
    props: { value: frontmatter + '# 原始标题', preserveFrontmatter: true }
  });
  flushSync();
  document
    .querySelector<HTMLButtonElement>('button[aria-label="切换至所见即所得"]')!
    .click();
  await new Promise((resolve) => setTimeout(resolve, 0));
  flushSync();
  const editor = document.querySelector('.vditor-wysiwyg')!;
  editor.textContent = '# 更新标题';
  editor.dispatchEvent(new InputEvent('input', { bubbles: true }));
  await new Promise((resolve) => setTimeout(resolve, 20));
  flushSync();
  document
    .querySelector<HTMLButtonElement>(
      'button[aria-label="切换至 Markdown 源码"]'
    )!
    .click();
  flushSync();
  expect(document.querySelector('textarea')!.value).toContain(frontmatter);
  expect(document.querySelector('textarea')!.value).toContain('更新标题');
});

it('keeps formatting actions and mode controls in the editor toolbar', () => {
  component = mount(MarkdownEditor, {
    target: document.body,
    props: { value: '# 标题' }
  });
  flushSync();
  expect(document.querySelectorAll('.editor-toolbar-button')).toHaveLength(19);
  expect(
    document.querySelector('select[aria-label="当前代码块语言"]')
  ).toBeNull();
  const expand = document.querySelector<HTMLButtonElement>(
    'button[aria-label="全页面编辑"]'
  )!;
  expand.click();
  flushSync();
  expect(document.querySelector('.markdown-editor')?.classList).toContain(
    'expanded'
  );
  expect(
    document.querySelector('button[aria-label="退出全页面编辑"]')
  ).not.toBeNull();
});

it('uses a single Vditor code block and component highlighting in visual mode', async () => {
  component = mount(MarkdownEditor, {
    target: document.body,
    props: { value: '```go\nfmt.Println("ok")\n```' }
  });
  flushSync();
  document
    .querySelector<HTMLButtonElement>('button[aria-label="切换至所见即所得"]')!
    .click();
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(MockVditor.lastPreview?.markdown?.codeBlockPreview).toBe(false);
  expect(MockVditor.lastPreview?.hljs?.enable).toBe(true);
});

it('shows the language picker only for the selected code block', async () => {
  component = mount(MarkdownEditor, {
    target: document.body,
    props: { value: '```\ncode\n```' }
  });
  flushSync();
  document
    .querySelector<HTMLButtonElement>('button[aria-label="切换至所见即所得"]')!
    .click();
  await new Promise((resolve) => setTimeout(resolve, 0));
  const editor = document.querySelector('.vditor-wysiwyg')!;
  const block = document.createElement('div');
  block.className = 'vditor-wysiwyg__block';
  block.dataset.type = 'code-block';
  block.innerHTML =
    '<pre><code class="language-bash">if true; then echo "$name"; fi</code></pre>';
  editor.append(block);
  block.dispatchEvent(new MouseEvent('click', { bubbles: true }));
  flushSync();
  expect(
    document.querySelector<HTMLSelectElement>(
      'select[aria-label="当前代码块语言"]'
    )?.value
  ).toBe('bash');
  document
    .querySelector<HTMLSelectElement>('select[aria-label="当前代码块语言"]')!
    .dispatchEvent(new Event('change', { bubbles: true }));
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(block.querySelector('code')?.dataset.opskCodeLanguage).toBe('bash');
  expect(block.querySelector('.hljs-keyword, .hljs-built_in')).toBeNull();
});
