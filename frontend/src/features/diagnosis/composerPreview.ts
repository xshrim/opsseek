import { EditorState, StateField, type Range } from '@codemirror/state';
import { Decoration, EditorView, WidgetType } from '@codemirror/view';
import type { Token } from 'marked';
import {
  createDiagnosisMarkdown,
  renderDiagnosisMarkdown
} from './diagnosisMarkdown';

const markdown = createDiagnosisMarkdown();

class TablePreview extends WidgetType {
  constructor(readonly source: string) {
    super();
  }
  eq(other: TablePreview) {
    return this.source === other.source;
  }
  toDOM(view: EditorView) {
    const table = document.createElement('div');
    table.className = 'diagnosis-markdown composer-table';
    table.innerHTML = renderDiagnosisMarkdown(this.source);
    table.addEventListener('mousedown', (event) => {
      event.preventDefault();
      view.dispatch({ selection: { anchor: view.posAtDOM(table) + 1 } });
      view.focus();
    });
    return table;
  }
}

function preview(state: EditorState) {
  const source = state.doc.toString();
  const { head } = state.selection.main;
  let inCode = false;
  const ranges: Range<Decoration>[] = [];
  function mark(from: number, to: number, name: string, tagName = 'span') {
    if (to > from)
      ranges.push(Decoration.mark({ class: name, tagName }).range(from, to));
  }
  function hide(from: number, to: number) {
    if (to > from) ranges.push(Decoration.replace({}).range(from, to));
  }
  function line(pos: number, name: string) {
    ranges.push(
      Decoration.line({ class: name }).range(state.doc.lineAt(pos).from)
    );
  }
  function walk(tokens: Token[], start: number, limit: number) {
    let offset = start;
    for (const token of tokens) {
      // Block prefixes such as list bullets are not part of their inline tokens.
      const raw = token.raw;
      if (!raw) continue;
      const from = source.indexOf(raw, offset);
      const to = from + raw.length;
      if (from < 0 || to > limit) continue;
      offset = to;
      const editing = head > from && head < to;
      let inner = from;
      switch (token.type) {
        case 'code': {
          if (
            head >= from &&
            (head < to || (head === to && !raw.endsWith('\n')))
          )
            inCode = true;
          const last = from + raw.trimEnd().length;
          const firstLine = state.doc.lineAt(from);
          const lastLine = state.doc.lineAt(last);
          const fence = raw.match(/^ {0,3}(`{3,}|~{3,})/);
          for (let n = firstLine.number; n <= lastLine.number; n++) {
            const current = state.doc.line(n);
            line(current.from, 'composer-code-block');
            const marker =
              fence &&
              (n === firstLine.number ||
                (n === lastLine.number &&
                  current.text.trim().startsWith(fence[1]) &&
                  /^(`+|~+)$/.test(current.text.trim())));
            if (marker && !(head >= current.from && head < current.to))
              hide(current.from, current.to);
          }
          continue;
        }
        case 'table': {
          const end = from + raw.trimEnd().length;
          if (head <= from || head >= end)
            ranges.push(
              Decoration.replace({
                widget: new TablePreview(raw),
                block: true
              }).range(from, end)
            );
          continue;
        }
        case 'list':
          walk(token.items, from, to);
          continue;
        case 'list_item':
        case 'heading':
        case 'blockquote': {
          const prefix = raw.match(/^ *(?:#{1,6}|>|[-+*]|\d+[.)])\s+/)?.[0];
          if (prefix) {
            inner += prefix.length;
            if (token.type === 'heading') line(from, 'composer-heading');
            if (token.type === 'blockquote') line(from, 'composer-quote');
            if (token.type === 'list_item' && /\d/.test(prefix))
              mark(from, inner, 'composer-number');
            else if (!(head > from && head < inner)) {
              hide(from, inner);
              if (token.type === 'list_item') line(from, 'composer-bullet');
            }
          }
          break;
        }
        case 'strong':
        case 'del':
        case 'em':
        case 'codespan': {
          const code = token.type === 'codespan';
          if (code && editing) inCode = true;
          const size = code
            ? raw.match(/^`+/)![0].length
            : token.type === 'em'
              ? 1
              : token.type === 'del'
                ? raw.match(/^~+/)![0].length
                : 2;
          inner += size;
          if (!editing) {
            hide(from, inner);
            hide(to - size, to);
          }
          mark(
            inner,
            to - size,
            'composer-' + token.type,
            code ? 'code' : token.type
          );
          break;
        }
        case 'link': {
          const end = raw.lastIndexOf('](');
          if (raw.startsWith('[') && end > 0) {
            inner++;
            if (!editing) {
              hide(from, inner);
              hide(from + end, to);
            }
            mark(inner, from + end, 'composer-link');
          } else mark(from, to, 'composer-link');
          break;
        }
        case 'text':
          if (!token.tokens) {
            for (const match of raw.matchAll(/(?:^|\s)([\/@][^\s]+)/g)) {
              const end = from + match.index + match[0].length;
              mark(
                end - match[1].length,
                end,
                match[1].startsWith('/')
                  ? 'composer-skill-token'
                  : 'composer-expert-token'
              );
            }
          }
      }
      if ('tokens' in token && token.tokens) walk(token.tokens, inner, to);
    }
  }
  walk(markdown.lexer(source), 0, source.length);
  return { decorations: Decoration.set(ranges, true), inCode };
}

export const composerPreview = StateField.define<ReturnType<typeof preview>>({
  create: preview,
  update(value, tr) {
    return tr.docChanged || tr.selection ? preview(tr.state) : value;
  },
  provide: (field) =>
    EditorView.decorations.from(field, (value) => value.decorations)
});
