<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import {
    Bold,
    Code2,
    CodeXml,
    Eraser,
    Eye,
    Heading2,
    Image,
    Italic,
    List,
    ListOrdered,
    ListTodo,
    Link,
    Maximize2,
    Minimize2,
    Minus,
    Quote,
    Strikethrough,
    Subscript,
    Superscript,
    Table2,
    Underline
  } from 'lucide-svelte';
  import hljs from 'highlight.js/lib/common';
  import Vditor from 'vditor';
  import 'vditor/dist/index.css';
  import TextArea from './TextArea.svelte';

  export let value = '';
  export let rows = 10;
  export let ariaLabel = 'Markdown 编辑器';
  export let placeholder = '';
  export let disabled = false;
  export let required = false;
  export let preserveFrontmatter = false;
  export let expanded = false;
  export let fillHeight = false;
  let visual = false;
  let editorSurface: HTMLDivElement;
  let visualHost: HTMLDivElement;
  let visualEditor: Vditor | undefined;
  let visualReady = false;
  let lastValue = '';
  let lastVisualBody = '';
  let frontmatter = '';
  let sourceElement: HTMLTextAreaElement;
  let activeCodeBlock: HTMLElement | undefined;
  let activeCodeLanguage = '';
  let codeLanguagePicker: HTMLLabelElement;
  let codeLanguagePickerStyle = '';
  let visualClickListener: ((event: MouseEvent) => void) | undefined;
  let visualFocusOutListener: (() => void) | undefined;
  let visualCodeObserver: MutationObserver | undefined;
  let visualScrollListener: (() => void) | undefined;
  let visualResizeListener: (() => void) | undefined;
  const codeHighlightRanges = new Map<string, Range[]>();
  const codeLanguages = [
    ['plaintext', '纯文本'],
    ['bash', 'Bash'],
    ['c', 'C'],
    ['cpp', 'C++'],
    ['css', 'CSS'],
    ['dockerfile', 'Dockerfile'],
    ['go', 'Go'],
    ['html', 'HTML'],
    ['java', 'Java'],
    ['javascript', 'JavaScript'],
    ['json', 'JSON'],
    ['markdown', 'Markdown'],
    ['python', 'Python'],
    ['sql', 'SQL'],
    ['typescript', 'TypeScript'],
    ['xml', 'XML'],
    ['yaml', 'YAML']
  ] as const;

  function splitFrontmatter(source: string) {
    if (!preserveFrontmatter) return { frontmatter: '', body: source };
    const match = source.match(
      /^(---\r?\n[\s\S]*?\r?\n---(?:\r?\n)*)([\s\S]*)$/
    );
    return match
      ? { frontmatter: match[1], body: match[2] }
      : { frontmatter: '', body: source };
  }

  function joinFrontmatter(body: string) {
    return frontmatter ? frontmatter + body : body;
  }

  function vditorCdn() {
    const base =
      document.querySelector<HTMLBaseElement>('base[data-opsk-runtime-base]')
        ?.href ?? window.location.href;
    return new URL('vditor', base).toString().replace(/\/$/, '');
  }

  async function insertSource(before: string, after = '') {
    const start = sourceElement?.selectionStart ?? value.length;
    const end = sourceElement?.selectionEnd ?? value.length;
    const selected = value.slice(start, end);
    value =
      value.slice(0, start) + before + selected + after + value.slice(end);
    await tick();
    sourceElement?.focus();
    sourceElement?.setSelectionRange(
      start + before.length,
      start + before.length + selected.length
    );
  }

  function insertVisual(markdown: string) {
    if (!visualEditor || !visualReady) return;
    visualEditor.focus();
    visualEditor.insertMD(markdown);
    queueMicrotask(renderCodeBlocks);
  }

  function insertMarkdown(before: string, after = '', visualMarkdown = before) {
    if (visual) insertVisual(visualMarkdown);
    else void insertSource(before, after);
  }

  function clearEditor() {
    if (visual && visualEditor && visualReady) {
      visualEditor.setValue('');
      frontmatter = '';
      value = '';
      lastValue = '';
      lastVisualBody = '';
      queueMicrotask(renderCodeBlocks);
      return;
    }
    value = '';
  }

  function codeBlockFrom(target: EventTarget | null) {
    const element =
      target instanceof Element
        ? target
        : target instanceof Node
          ? target.parentElement
          : null;
    return (
      element?.closest<HTMLElement>(
        '.vditor-wysiwyg__block[data-type="code-block"]'
      ) ?? null
    );
  }

  function codeElement(block: HTMLElement | null | undefined) {
    return block?.querySelector<HTMLElement>('pre code') ?? undefined;
  }

  function clearCodeHighlights() {
    codeHighlightRanges.forEach((ranges, name) => {
      const highlight = window.CSS?.highlights?.get(name);
      ranges.forEach((range) => highlight?.delete(range));
      if (highlight?.size === 0) window.CSS.highlights.delete(name);
    });
    codeHighlightRanges.clear();
  }

  function codeTokenName(element: Element, inherited = '') {
    const classes = element.classList;
    if (classes.contains('hljs-comment') || classes.contains('hljs-quote'))
      return 'opsk-code-comment';
    if (
      classes.contains('hljs-keyword') ||
      classes.contains('hljs-literal') ||
      classes.contains('hljs-built_in')
    )
      return 'opsk-code-keyword';
    if (
      classes.contains('hljs-string') ||
      classes.contains('hljs-number') ||
      classes.contains('hljs-attr') ||
      classes.contains('hljs-params')
    )
      return 'opsk-code-string';
    if (
      classes.contains('hljs-title') ||
      classes.contains('hljs-function') ||
      classes.contains('hljs-class')
    )
      return 'opsk-code-title';
    return inherited;
  }

  function tokenRanges(source: string, language: string) {
    const preview = document.createElement('div');
    preview.innerHTML = hljs.highlight(source, {
      language,
      ignoreIllegals: true
    }).value;
    const ranges: { name: string; start: number; end: number }[] = [];
    let offset = 0;
    const visit = (node: Node, inherited = '') => {
      if (node.nodeType === Node.TEXT_NODE) {
        const length = node.textContent?.length ?? 0;
        if (inherited && length)
          ranges.push({ name: inherited, start: offset, end: offset + length });
        offset += length;
        return;
      }
      const name =
        node instanceof Element ? codeTokenName(node, inherited) : inherited;
      node.childNodes.forEach((child) => visit(child, name));
    };
    preview.childNodes.forEach((node) => visit(node));
    return ranges;
  }

  function rangeAtOffsets(code: HTMLElement, start: number, end: number) {
    const walker = document.createTreeWalker(code, NodeFilter.SHOW_TEXT);
    let offset = 0;
    let startNode: Text | undefined;
    let endNode: Text | undefined;
    let startOffset = 0;
    let endOffset = 0;
    let node = walker.nextNode();
    while (node) {
      const text = node as Text;
      const length = text.data.length;
      if (!startNode && start >= offset && start <= offset + length) {
        startNode = text;
        startOffset = start - offset;
      }
      if (end >= offset && end <= offset + length) {
        endNode = text;
        endOffset = end - offset;
        break;
      }
      offset += length;
      node = walker.nextNode();
    }
    if (!startNode || !endNode) return;
    const range = document.createRange();
    range.setStart(startNode, startOffset);
    range.setEnd(endNode, endOffset);
    return range;
  }

  function renderCodeBlocks() {
    if (!visual || !visualEditor || !visualReady) return;
    const nextRanges = new Map<string, Range[]>();
    visualHost
      ?.querySelectorAll<HTMLElement>(
        '.vditor-wysiwyg__block[data-type="code-block"]'
      )
      .forEach((block) => {
        const code = codeElement(block);
        if (!code) return;
        const language = code.className.match(/(?:^|\s)language-([^\s]+)/)?.[1];
        if (!language || !hljs.getLanguage(language)) {
          delete code.dataset.opskCodeLanguage;
          return;
        }
        code.dataset.opskCodeLanguage = language;
        // Paint tokens without changing Vditor's editable DOM or selection.
        if (!window.CSS?.highlights || typeof Highlight === 'undefined') return;
        for (const token of tokenRanges(code.textContent ?? '', language)) {
          const range = rangeAtOffsets(code, token.start, token.end);
          if (!range) continue;
          const ranges = nextRanges.get(token.name) ?? [];
          ranges.push(range);
          nextRanges.set(token.name, ranges);
        }
      });
    nextRanges.forEach((ranges, name) => {
      const highlight = window.CSS.highlights.get(name) ?? new Highlight();
      ranges.forEach((range) => highlight.add(range));
      window.CSS.highlights.set(name, highlight);
    });
    clearCodeHighlights();
    nextRanges.forEach((ranges, name) => codeHighlightRanges.set(name, ranges));
    positionCodeLanguagePicker();
  }

  function positionCodeLanguagePicker() {
    if (activeCodeBlock && !visualHost?.contains(activeCodeBlock)) {
      const selectedBlock = codeBlockFrom(
        window.getSelection()?.anchorNode ?? null
      );
      activeCodeBlock =
        selectedBlock && visualHost?.contains(selectedBlock)
          ? selectedBlock
          : undefined;
    }
    if (!activeCodeBlock || !editorSurface) {
      codeLanguagePickerStyle = '';
      return;
    }
    const block = activeCodeBlock.getBoundingClientRect();
    const surface = editorSurface.getBoundingClientRect();
    codeLanguagePickerStyle = `top: ${Math.max(4, block.top - surface.top + 4)}px; left: ${Math.max(4, block.right - surface.left - 92)}px;`;
  }

  function updateActiveCodeBlock(target: EventTarget | null) {
    const block = codeBlockFrom(target);
    activeCodeBlock = block ?? undefined;
    const code = codeElement(activeCodeBlock);
    activeCodeLanguage =
      code?.className.match(/(?:^|\s)language-([^\s]+)/)?.[1] ?? '';
    void tick().then(positionCodeLanguagePicker);
  }

  function changeCodeLanguage() {
    const code = codeElement(activeCodeBlock);
    if (!code || !visualEditor) return;
    code.classList.forEach((name) => {
      if (name.startsWith('language-')) code.classList.remove(name);
    });
    if (activeCodeLanguage)
      code.classList.add('language-' + activeCodeLanguage);
    const markdown = visualEditor.getValue();
    value = joinFrontmatter(markdown);
    lastValue = value;
    lastVisualBody = markdown;
    activeCodeBlock = undefined;
    codeLanguagePickerStyle = '';
    renderCodeBlocks();
    queueMicrotask(renderCodeBlocks);
  }

  function destroyVisual() {
    const editor = visualEditor;
    visualEditor = undefined;
    const ready = visualReady;
    visualReady = false;
    clearCodeHighlights();
    activeCodeBlock = undefined;
    codeLanguagePickerStyle = '';
    if (visualClickListener) {
      visualHost?.removeEventListener('click', visualClickListener);
      visualClickListener = undefined;
    }
    if (visualFocusOutListener) {
      visualHost?.removeEventListener('focusout', visualFocusOutListener);
      visualFocusOutListener = undefined;
    }
    visualCodeObserver?.disconnect();
    visualCodeObserver = undefined;
    if (visualScrollListener) {
      visualHost?.removeEventListener('scroll', visualScrollListener, true);
      visualScrollListener = undefined;
    }
    if (visualResizeListener) {
      window.removeEventListener('resize', visualResizeListener);
      visualResizeListener = undefined;
    }
    if (!editor) return;
    if (ready) {
      value = joinFrontmatter(editor.getValue());
      lastValue = value;
    }
    editor.destroy();
  }

  function mountVisual() {
    if (visualEditor || !visualHost) return;
    const parsed = splitFrontmatter(value);
    frontmatter = parsed.frontmatter;
    const instance = new Vditor(visualHost, {
      mode: 'wysiwyg',
      value: parsed.body,
      height: '100%',
      minHeight: fillHeight ? 0 : 192,
      placeholder,
      lang: 'zh_CN',
      theme:
        document.documentElement.dataset.theme === 'dark' ? 'dark' : 'classic',
      icon: 'ant',
      cdn: vditorCdn(),
      cache: { enable: false },
      toolbarConfig: { hide: true },
      typewriterMode: false,
      preview: {
        markdown: { codeBlockPreview: false },
        hljs: {
          enable: true,
          style:
            document.documentElement.dataset.theme === 'dark'
              ? 'github-dark'
              : 'github'
        }
      },
      input: (markdown) => {
        if (visualEditor !== instance || !visualReady) return;
        value = joinFrontmatter(markdown);
        lastValue = value;
        lastVisualBody = markdown;
      },
      after: () => {
        if (visualEditor !== instance) return;
        visualReady = true;
        visualClickListener = (event) => updateActiveCodeBlock(event.target);
        // Vditor replaces text nodes while typing; refresh ranges before paint.
        visualCodeObserver = new MutationObserver(renderCodeBlocks);
        visualCodeObserver.observe(visualHost, {
          childList: true,
          characterData: true,
          subtree: true
        });
        visualFocusOutListener = () => {
          window.setTimeout(() => {
            if (
              activeCodeBlock &&
              !activeCodeBlock.contains(document.activeElement) &&
              !codeLanguagePicker?.contains(document.activeElement)
            ) {
              activeCodeBlock = undefined;
              codeLanguagePickerStyle = '';
              renderCodeBlocks();
            }
          });
        };
        visualHost.addEventListener('click', visualClickListener);
        visualHost.addEventListener('focusout', visualFocusOutListener);
        visualScrollListener = positionCodeLanguagePicker;
        visualResizeListener = positionCodeLanguagePicker;
        visualHost.addEventListener('scroll', visualScrollListener, true);
        window.addEventListener('resize', visualResizeListener);
        queueMicrotask(renderCodeBlocks);
        if (disabled) instance.disabled();
      }
    });
    visualEditor = instance;
    lastValue = value;
    lastVisualBody = parsed.body;
    if (disabled) instance.disabled();
  }

  async function showVisual() {
    if (sourceOnly || visual) return;
    visual = true;
    await tick();
    mountVisual();
    renderCodeBlocks();
  }

  function showSource() {
    if (visualEditor && visualReady) {
      const markdown = visualEditor.getValue();
      value = joinFrontmatter(markdown);
      lastValue = value;
      lastVisualBody = markdown;
    }
    visual = false;
    clearCodeHighlights();
    activeCodeBlock = undefined;
    codeLanguagePickerStyle = '';
  }

  // Preserve constructs that are not safe to round-trip through a visual editor.
  $: sourceOnly = /<\/?(?!(?:u|sup|sub)\b)[A-Za-z][^>]*>|^\[\^[^\]]+\]:/m.test(
    splitFrontmatter(value).body
  );
  $: if (sourceOnly && visual) showSource();
  $: if (visualEditor && visualReady && value !== lastValue) {
    const parsed = splitFrontmatter(value);
    frontmatter = parsed.frontmatter;
    lastValue = value;
    if (parsed.body !== lastVisualBody) {
      lastVisualBody = parsed.body;
      visualEditor.setValue(parsed.body);
      queueMicrotask(renderCodeBlocks);
    }
  }
  $: if (visualEditor && visualReady) {
    if (disabled) visualEditor.disabled();
    else visualEditor.enable();
  }

  onDestroy(destroyVisual);
</script>

<div
  class="markdown-editor"
  class:expanded
  class:fill-height={fillHeight}
  style={fillHeight ? 'height: 100%; min-height: 0;' : undefined}
>
  <div class="editor-surface" bind:this={editorSurface}>
    <div class="editor-toolbar" role="toolbar" aria-label="Markdown 编辑工具">
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="插入二级标题"
        data-tooltip="插入二级标题"
        {disabled}
        on:click={() => insertMarkdown('## ')}><Heading2 size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="加粗"
        data-tooltip="加粗"
        {disabled}
        on:click={() => insertMarkdown('**', '**', '**加粗文本**')}
        ><Bold size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="斜体"
        data-tooltip="斜体"
        {disabled}
        on:click={() => insertMarkdown('*', '*', '*斜体文本*')}
        ><Italic size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="下划线"
        data-tooltip="下划线"
        {disabled}
        on:click={() => insertMarkdown('<u>', '</u>', '<u>下划线文本</u>')}
        ><Underline size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="删除线"
        data-tooltip="删除线"
        {disabled}
        on:click={() => insertMarkdown('~~', '~~', '~~删除线文本~~')}
        ><Strikethrough size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="上标"
        data-tooltip="上标"
        {disabled}
        on:click={() => insertMarkdown('<sup>', '</sup>', '<sup>上标</sup>')}
        ><Superscript size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="下标"
        data-tooltip="下标"
        {disabled}
        on:click={() => insertMarkdown('<sub>', '</sub>', '<sub>下标</sub>')}
        ><Subscript size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="引用"
        data-tooltip="引用"
        {disabled}
        on:click={() => insertMarkdown('> ')}><Quote size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="插入列表"
        data-tooltip="插入列表"
        {disabled}
        on:click={() => insertMarkdown('- 列表项')}><List size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="插入有序列表"
        data-tooltip="插入有序列表"
        {disabled}
        on:click={() => insertMarkdown('1. 列表项')}
        ><ListOrdered size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="插入任务列表"
        data-tooltip="插入任务列表"
        {disabled}
        on:click={() => insertMarkdown('- [ ] 待办事项')}
        ><ListTodo size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="插入代码块"
        data-tooltip="插入代码块"
        {disabled}
        on:click={() => insertMarkdown('```\n', '\n```', '```\n代码\n```')}
        ><Code2 size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="插入表格"
        data-tooltip="插入表格"
        {disabled}
        on:click={() =>
          insertMarkdown('| 列 1 | 列 2 |\n| --- | --- |\n| 内容 | 内容 |')}
        ><Table2 size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="插入链接"
        data-tooltip="插入链接"
        {disabled}
        on:click={() =>
          insertMarkdown('[链接文本](', ')', '[链接文本](https://)')}
        ><Link size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="插入图片"
        data-tooltip="插入图片"
        {disabled}
        on:click={() =>
          insertMarkdown('![图片描述](', ')', '![图片描述](https://)')}
        ><Image size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="插入分隔线"
        data-tooltip="插入分隔线"
        {disabled}
        on:click={() => insertMarkdown('\n---\n')}><Minus size={15} /></button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        aria-label="清空内容"
        data-tooltip="清空内容"
        {disabled}
        on:click={clearEditor}><Eraser size={15} /></button
      >
      <span class="editor-toolbar-separator"></span>
      <button
        type="button"
        class="editor-toolbar-button"
        class:active={visual}
        aria-label={visual ? '切换至 Markdown 源码' : '切换至所见即所得'}
        data-tooltip={visual ? '切换至 Markdown 源码' : '切换至所见即所得'}
        disabled={sourceOnly && !visual}
        on:click={() => (visual ? showSource() : void showVisual())}
        >{#if visual}<CodeXml size={15} />{:else}<Eye size={15} />{/if}</button
      >
      <button
        type="button"
        class="editor-toolbar-button"
        class:active={expanded}
        aria-label={expanded ? '退出全页面编辑' : '全页面编辑'}
        data-tooltip={expanded ? '退出全页面编辑' : '全页面编辑'}
        on:click={() => (expanded = !expanded)}
        >{#if expanded}<Minimize2 size={15} />{:else}<Maximize2
            size={15}
          />{/if}</button
      >
    </div>
    {#if sourceOnly && !visual}<small class="editor-source-warning"
        >内容含原始 HTML 或脚注，请使用 Markdown 模式编辑，以保留原始内容。</small
      >{/if}
    <TextArea
      bind:value
      bind:element={sourceElement}
      className={`markdown-editor-source ${visual ? 'editor-mode-hidden' : ''}`}
      {rows}
      {ariaLabel}
      {placeholder}
      {disabled}
      {required}
    />
    <div
      class="vditor-editor"
      class:editor-mode-hidden={!visual}
      bind:this={visualHost}
    ></div>
    {#if activeCodeBlock}<label
        class="code-language-picker"
        bind:this={codeLanguagePicker}
        style={codeLanguagePickerStyle}
        data-tooltip="当前代码块语言"
        ><select
          aria-label="当前代码块语言"
          bind:value={activeCodeLanguage}
          {disabled}
          on:change={changeCodeLanguage}
        >
          <option value="">未指定</option
          >{#each codeLanguages as [value, label]}<option {value}
              >{label}</option
            >{/each}
        </select></label
      >{/if}
  </div>
</div>

<style>
  .markdown-editor {
    min-width: 0;
    width: 100%;
    min-height: 12rem;
    max-height: calc(100vh - 180px);
    overflow: auto;
    resize: vertical;
  }
  .editor-surface {
    position: relative;
    display: flex;
    flex-direction: column;
    min-height: 0;
    height: 100%;
  }
  .editor-toolbar {
    position: relative;
    z-index: 3;
    display: flex;
    flex: 0 0 auto;
    width: 100%;
    max-width: none;
    gap: 2px;
    padding: 2px;
    box-sizing: border-box;
    overflow-x: auto;
    border: 1px solid var(--theme-border-strong);
    border-bottom: 0;
    border-radius: 4px 4px 0 0;
    background: var(--theme-bg-surface);
  }
  .editor-toolbar-button {
    display: grid;
    width: 26px;
    height: 26px;
    padding: 0;
    place-items: center;
    border: 0;
    background: transparent;
  }
  .editor-toolbar-button:hover:not(:disabled),
  .editor-toolbar-button.active {
    color: var(--theme-icon-fg);
    background: var(--theme-bg-subtle);
  }
  .editor-toolbar-separator {
    width: 1px;
    margin: 3px 1px;
    background: var(--theme-border);
  }
  .code-language-picker {
    position: absolute;
    z-index: 5;
    display: block;
    margin: 0;
    padding: 0;
    width: 88px;
    height: 22px;
    background: transparent;
    border: 0;
  }
  .code-language-picker select {
    display: block !important;
    width: 88px !important;
    min-width: 88px !important;
    height: 22px !important;
    min-height: 22px !important;
    padding: 0 20px 0 6px !important;
    color: var(--theme-fg);
    font-size: 10px !important;
    line-height: 20px !important;
    background: var(--theme-bg-input);
    border: 1px solid var(--theme-border);
    border-radius: 3px;
    box-sizing: border-box;
  }
  .editor-source-warning {
    position: absolute;
    z-index: 2;
    top: 7px;
    left: 10px;
    max-width: calc(100% - 210px);
    color: var(--theme-fg-muted);
    font-size: 11px;
    pointer-events: none;
  }
  .vditor-editor {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    height: min(32rem, calc(100vh - 260px));
    min-height: 12rem;
    --border-color: var(--theme-border-strong);
    --second-color: var(--theme-fg-muted);
    --panel-background-color: var(--theme-bg-surface);
    --toolbar-background-color: var(--theme-bg-surface);
    --toolbar-icon-color: var(--theme-fg-muted);
    --toolbar-icon-hover-color: var(--theme-fg);
    --textarea-background-color: var(--theme-bg-input);
    --textarea-text-color: var(--theme-fg);
    --heading-border-color: var(--theme-border);
    --blockquote-color: var(--theme-fg-muted);
    --blockquote-border-color: var(--theme-border);
    --blockquote-text-color: var(--theme-fg-muted);
    --ir-heading-color: var(--theme-fg);
    --ir-title-color: var(--theme-fg);
    --ir-bi-color: var(--theme-fg);
    --ir-link-color: var(--theme-fg);
    --ir-bracket-color: var(--theme-fg);
    --ir-paren-color: var(--theme-fg);
    --editor-bottom: 0px;
    border: 1px solid var(--theme-border-strong);
    border-radius: 0 0 4px 4px;
    background: var(--theme-bg-input);
  }
  .editor-mode-hidden,
  .markdown-editor :global(.editor-mode-hidden) {
    display: none !important;
  }
  .markdown-editor.expanded .vditor-editor {
    height: calc(100vh - 250px);
    max-height: none;
  }
  .vditor-editor :global(.vditor-toolbar) {
    display: none;
  }
  .vditor-editor :global(.vditor-content) {
    flex: 1 1 auto;
    height: 100%;
    min-height: 0;
  }
  .vditor-editor :global(.vditor-wysiwyg) {
    height: 100%;
    box-sizing: border-box;
    min-height: 0;
    overflow: hidden;
    padding: 6px 4px;
    color: var(--theme-fg);
    background: var(--theme-bg-input);
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 12px;
    line-height: 1.45;
  }
  .vditor-editor :global(.vditor-wysiwyg:focus) {
    outline: none;
  }
  .vditor-editor :global(.vditor-wysiwyg > .vditor-reset) {
    height: 100%;
    min-height: 0;
    margin: 0;
    overflow: auto;
    font-size: 12px !important;
    line-height: 1.45 !important;
    color: inherit;
    background: transparent;
    padding: 0 4px !important;
  }
  .vditor-editor :global(.vditor-wysiwyg strong) {
    color: var(--theme-fg-strong);
    font-weight: 700 !important;
  }
  .vditor-editor :global(.vditor-wysiwyg [data-type='strong']) {
    color: var(--theme-fg-strong);
    font-weight: 700 !important;
  }
  .vditor-editor :global(.vditor-wysiwyg em),
  .vditor-editor :global(.vditor-wysiwyg [data-type='em']) {
    font-style: italic !important;
  }
  .vditor-editor :global(.vditor-wysiwyg p),
  .vditor-editor :global(.vditor-wysiwyg li),
  .vditor-editor :global(.vditor-wysiwyg blockquote) {
    font-size: 12px !important;
    line-height: 1.45 !important;
  }
  .vditor-editor :global(.vditor-wysiwyg h1) {
    font-size: 18px;
  }
  .vditor-editor :global(.vditor-wysiwyg h2) {
    font-size: 17px;
  }
  .vditor-editor :global(.vditor-wysiwyg h3) {
    font-size: 16px;
  }
  .vditor-editor :global(.vditor-wysiwyg h4) {
    font-size: 15px;
  }
  .vditor-editor :global(.vditor-wysiwyg h5) {
    font-size: 14px;
  }
  .vditor-editor :global(.vditor-wysiwyg h6) {
    font-size: 13px;
  }
  .vditor-editor :global(.vditor-wysiwyg code[data-marker='`']) {
    padding: 1px 4px;
    color: var(--theme-fg);
    background: var(--theme-bg-subtle);
    border: 1px solid var(--theme-border);
    border-radius: 3px;
  }
  .vditor-editor :global(.vditor-wysiwyg pre:not(.vditor-reset)) {
    padding: 5px 6px !important;
    color: var(--theme-fg);
    background: var(--theme-bg-subtle);
    border: 1px solid var(--theme-border);
    border-radius: 4px;
  }
  .vditor-editor :global(.vditor-wysiwyg__block pre),
  .vditor-editor :global(.vditor-wysiwyg__block pre code),
  .vditor-editor :global(.vditor-wysiwyg__block code[data-type='code-block']) {
    box-sizing: border-box;
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 11px !important;
    line-height: 1.45;
  }
  .vditor-editor :global(.vditor-wysiwyg__block pre) {
    max-width: 100%;
    overflow-x: auto;
  }
  .vditor-editor :global(.vditor-wysiwyg__block pre code) {
    display: block;
    position: relative;
    min-width: 0;
    color: var(--theme-fg);
  }
  .vditor-editor
    :global(.vditor-wysiwyg__block pre code[data-opsk-code-language]::after) {
    position: absolute;
    right: 4px;
    bottom: 3px;
    content: attr(data-opsk-code-language);
    color: var(--theme-fg-muted);
    background: var(--theme-bg-subtle);
    font-family: inherit;
    padding: 1px 3px;
    font-size: 8px;
    font-style: normal;
    font-weight: 500;
    line-height: 1;
    opacity: 0.72;
    pointer-events: none;
  }
  :global(::highlight(opsk-code-comment)) {
    color: var(--theme-fg-muted);
  }
  :global(::highlight(opsk-code-keyword)),
  :global(::highlight(opsk-code-title)) {
    color: var(--theme-code-keyword);
  }
  :global(::highlight(opsk-code-string)) {
    color: var(--theme-code-string);
  }
  .vditor-editor :global(.vditor-panel) {
    display: none !important;
  }
  .vditor-editor :global(#vditorExportIframe) {
    display: none !important;
  }
  .vditor-editor :global(.vditor-wysiwyg div.vditor-wysiwyg__block::before) {
    display: none;
  }
  .vditor-editor :global(.vditor-wysiwyg > .vditor-reset::after) {
    height: 0 !important;
  }
  .markdown-editor :global(.markdown-editor-source) {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    min-height: 0;
  }
  .markdown-editor :global(.markdown-editor-source textarea) {
    flex: 1 1 auto;
    resize: none;
    padding-top: 8px;
    border-radius: 0 0 4px 4px;
  }
  .markdown-editor.fill-height,
  .markdown-editor.fill-height .editor-surface,
  .markdown-editor.fill-height :global(.textarea-wrap),
  .markdown-editor.fill-height .vditor-editor,
  .markdown-editor.fill-height .vditor-editor :global(.vditor) {
    height: 100%;
    min-height: 0;
  }
  .markdown-editor.fill-height {
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  .markdown-editor.fill-height .editor-surface {
    flex: 1 1 auto;
    height: auto;
  }
  .markdown-editor.fill-height .vditor-editor {
    flex: 1 1 auto;
    height: auto !important;
  }
  .markdown-editor.fill-height .vditor-editor :global(.vditor) {
    display: flex;
    flex-direction: column;
    height: 100% !important;
  }
  .markdown-editor.fill-height :global(.markdown-editor-source textarea) {
    height: 100%;
    box-sizing: border-box;
  }
  .markdown-editor.fill-height :global(.textarea-wrap) {
    flex: 1 1 auto;
  }
</style>
