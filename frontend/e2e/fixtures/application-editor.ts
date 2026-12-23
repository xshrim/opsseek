import { mount } from 'svelte';
import ApplicationEditor from '../../src/features/project/ApplicationEditor.svelte';
mount(ApplicationEditor, {
  target: document.getElementById('fixture')!,
  props: {
    onCancel() {},
    onUpdate() {},
    onSave(items) {
      document.body.dataset.saved = JSON.stringify(items);
    }
  }
});
