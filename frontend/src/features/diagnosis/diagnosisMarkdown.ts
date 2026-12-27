import markedCjkFriendly from 'marked-cjk-friendly';
import hljs from 'highlight.js/lib/common';
import { Marked, type RendererObject } from 'marked';

export type DiagnosisMarkdownOptions = {
  renderMermaid?: boolean;
  citations?: Record<string, DiagnosisMarkdownCitation>;
};

export type DiagnosisMarkdownCitation = {
  title: string;
  href?: string;
  kind?: 'evidence' | 'knowledge';
};

export function createDiagnosisMarkdown(renderer?: RendererObject) {
  return new Marked({ gfm: true, breaks: true, renderer }, markedCjkFriendly());
}

function escapeHTML(text: string) {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

/**
 * Keep the provider text byte-for-byte intact. Markdown is parsed only; the
 * client must not infer headings, insert line breaks, or close delimiters.
 * This same identity function is used for live and persisted messages.
 */
export function normalizeDiagnosisMarkdown(value: string) {
  return String(value ?? '');
}

function renderCode(
  source: string,
  language = '',
  renderMermaid = false
): string {
  const normalized = language
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_+-]/g, '');
  if (normalized === 'mermaid' && renderMermaid) {
    const encoded = escapeHTML(encodeURIComponent(source));
    return `<div class="diagnosis-mermaid" data-mermaid-source="${encoded}" aria-label="Mermaid 图"><div class="diagnosis-mermaid-fallback">${renderCode(source, '')}</div></div>`;
  }
  let rendered = escapeHTML(source);
  if (normalized && normalized !== 'mermaid' && hljs.getLanguage(normalized)) {
    try {
      rendered = hljs.highlight(source, {
        language: normalized,
        ignoreIllegals: true
      }).value;
    } catch {
      // Unknown language: keep a safe plain-text block.
    }
  }
  const encoded = encodeURIComponent(source);
  return `<div class="diagnosis-code-wrap"><button class="diagnosis-code-copy" type="button" data-code-copy="${encoded}" aria-label="复制代码" data-tooltip="复制代码"><span class="diagnosis-code-copy-icon" aria-hidden="true">⧉</span><span class="diagnosis-code-copied-icon" aria-hidden="true">✓</span></button><pre class="diagnosis-code-block"><code${normalized ? ` class="language-${normalized} hljs"` : ' class="hljs"'}>${rendered}</code></pre></div>`;
}

export function renderDiagnosisMarkdown(
  value: string,
  options: DiagnosisMarkdownOptions = {}
) {
  const renderer: RendererObject = {
    code: ({ text, lang }) => {
      const source = String(text ?? '');
      return source.trim()
        ? renderCode(source, lang ?? '', options.renderMermaid === true)
        : '';
    },
    html: ({ text }) => escapeHTML(text),
    text(token) {
      // Tight list items wrap inline formatting in a block-level text token.
      if ('tokens' in token && token.tokens)
        return this.parser.parseInline(token.tokens);
      const source = String(token.text ?? '');
      const pattern = /\[(evidence|knowledge):([A-Za-z0-9_-]+)\]/g;
      let output = '';
      let offset = 0;
      for (const match of source.matchAll(pattern)) {
        const index = match.index ?? 0;
        output += escapeHTML(source.slice(offset, index));
        const markerKind = (match[1] ?? 'evidence') as 'evidence' | 'knowledge';
        const id = match[2] ?? '';
        const citation = options.citations?.[id];
        const kind = citation?.kind ?? markerKind;
        const externalKnowledgeLink =
          kind === 'knowledge' &&
          Boolean(
            citation?.href && /^(?:https?:|mailto:)/i.test(citation.href)
          );
        const href = externalKnowledgeLink
          ? (citation?.href ?? '')
          : `#evidence-${encodeURIComponent(id)}`;
        const label = kind === 'knowledge' ? '知' : '证';
        const tooltip =
          kind === 'knowledge'
            ? `知识：${citation?.title?.trim() || id.slice(0, 8)} · 编号：${id}`
            : `证据: ${id.slice(0, 8)}`;
        output += `<a class="diagnosis-citation diagnosis-citation-${kind}" href="${escapeHTML(href)}" data-evidence-id="${escapeHTML(id)}" data-citation-kind="${kind}"${externalKnowledgeLink ? ' target="_blank" rel="noreferrer"' : ''} data-tooltip="${escapeHTML(tooltip)}" aria-label="${escapeHTML(tooltip)}">${label}</a>`;
        offset = index + match[0].length;
      }
      return output + escapeHTML(source.slice(offset));
    },
    link({ href, title, tokens }) {
      const safeHref = /^(?:https?:|mailto:)/i.test(href) ? href : '#';
      const label = this.parser.parseInline(tokens);
      const titleAttr = title ? ` data-tooltip="${escapeHTML(title)}"` : '';
      return `<a href="${escapeHTML(safeHref)}"${titleAttr} target="_blank" rel="noreferrer">${label}</a>`;
    }
  };
  const parser = createDiagnosisMarkdown(renderer);
  try {
    return parser.parse(normalizeDiagnosisMarkdown(value), {
      async: false
    }) as string;
  } catch {
    return `<p>${escapeHTML(String(value ?? ''))}</p>`;
  }
}
