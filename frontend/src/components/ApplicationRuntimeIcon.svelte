<script lang="ts">
  import IconValue from './IconValue.svelte';
  import { runtimeIcon } from '../features/project/projectTypes';

  export let runtimeKind = '';
  export let size = 18;
  export let className = '';
</script>

<span class={`application-runtime-icon-fixed ${className}`.trim()}>
  <IconValue value={runtimeIcon(runtimeKind)} {size} />
</span>
