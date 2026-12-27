<script lang="ts">
  import { onMount } from 'svelte';
  import { EditorState } from '@codemirror/state';
  import { EditorView, keymap, placeholder } from '@codemirror/view';
  import { history, historyKeymap, insertNewline } from '@codemirror/commands';
  import { composerPreview } from './composerPreview';

  export let value: string;
  export let onInput: (value: string, cursor: number, inCode: boolean) => void;
  export let onKeydown: (event: KeyboardEvent) => void;
  export let onScroll: () => void;
  let host: HTMLDivElement;
  let editor: EditorView;

  export function cursor() {
    return editor.state.selection.main.head;
  }
  export function caret() {
    const rect = editor.coordsAtPos(cursor());
    return rect && new DOMRect(rect.left, rect.top, 0, rect.bottom - rect.top);
  }
  export function focusAt(position: number) {
    editor.dispatch({
      selection: { anchor: Math.min(position, editor.state.doc.length) },
      scrollIntoView: true
    });
    editor.focus();
  }

  function stateFor(doc: string) {
    return EditorState.create({
      doc,
      selection: { anchor: doc.length },
      extensions: [
        EditorView.contentAttributes.of({
          'aria-label': '输入诊断问题',
          'aria-multiline': 'true'
        }),
        placeholder(
          '描述问题，Enter 发送 · Shift + Enter 换行 · @选择专家或专家组 · /选择技能'
        ),
        EditorView.lineWrapping,
        composerPreview,
        history(),
        keymap.of([
          ...historyKeymap,
          { key: 'Shift-Enter', run: insertNewline }
        ]),
        EditorState.changeFilter.of(
          (tr) =>
            !tr.docChanged ||
            tr.newDoc.length <= 16000 ||
            tr.newDoc.length < tr.startState.doc.length
        ),
        EditorView.domEventHandlers({
          keydown(event, view) {
            if (event.isComposing || event.keyCode === 229 || view.composing)
              return false;
            onKeydown(event);
            return event.defaultPrevented;
          },
          scroll() {
            onScroll();
          }
        }),
        EditorView.updateListener.of((update) => {
          if (update.docChanged)
            onInput(
              update.state.doc.toString(),
              update.state.selection.main.head,
              update.state.field(composerPreview).inCode
            );
        })
      ]
    });
  }
  onMount(() => {
    editor = new EditorView({ parent: host, state: stateFor(value) });
    return () => editor.destroy();
  });

  // Replacing a draft must not carry undo history into another conversation.
  $: if (editor && editor.state.doc.toString() !== value)
    editor.setState(stateFor(value));
</script>

<div class="diagnosis-composer-editor" bind:this={host}></div>
