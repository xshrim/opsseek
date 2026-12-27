import { EditorState } from '@codemirror/state';
import { expect, it } from 'vitest';
import { composerPreview } from './composerPreview';

function draft(doc: string) {
  return EditorState.create({
    doc,
    selection: { anchor: doc.length },
    extensions: [composerPreview]
  });
}

it('keeps markdown source intact as the caret moves through formatting', () => {
  const source = '当前**状态：**正常\n\n```sql\n  SELECT 1\n```';
  const state = draft(source);
  const editing = state.update({ selection: { anchor: 5 } }).state;
  expect(editing.field(composerPreview).decorations.size).toBeLessThan(
    state.field(composerPreview).decorations.size
  );
  expect(editing.doc.toString()).toBe(source);
});

it('distinguishes paths and mentions in code from composer shortcuts', () => {
  expect(draft('```sh\n/usr/bin').field(composerPreview).inCode).toBe(true);
  expect(draft('```txt\n@user').field(composerPreview).inCode).toBe(true);
  expect(draft('```txt\n@user\n```\n@').field(composerPreview).inCode).toBe(
    false
  );
  expect(draft('问题\n/').field(composerPreview).inCode).toBe(false);
});
