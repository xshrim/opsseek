import { mount } from 'svelte';
import '../../src/app.css';
import '../../src/components/components.css';
import ModalDialog from '../../src/components/ModalDialog.svelte';

const target = location.hash === '#target';
mount(ModalDialog, {
  target: document.getElementById('fixture')!,
  props: {
    title: 'Dialog',
    coverage: target ? 'target' : 'page',
    positionTarget: target ? 'aside' : '',
    inertTarget: target ? 'aside' : '',
    widthTargetRatio: 0.9
  }
});
