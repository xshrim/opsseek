<script lang="ts">
  import { AlertTriangle, CircleDot, CircleX } from 'lucide-svelte';
  import { projectNodeStatus, projectNodeStatusLabel } from './projectTypes';

  export let status = '';
  export let eventCount = 0;
  export let iconOnly = false;

  $: tone = projectNodeStatus(status, eventCount);
  $: Icon =
    tone === 'danger'
      ? CircleX
      : tone === 'warning'
        ? AlertTriangle
        : CircleDot;
  $: label = projectNodeStatusLabel(status, eventCount);
</script>

<span class="project-node-status {tone}">
  <Icon size={iconOnly ? 12 : 13} aria-hidden="true" />
  {#if iconOnly}<span class="sr-only">{label}</span>{:else}{label}{/if}
</span>

<style>
  .project-node-status {
    display: inline-flex;
    align-items: center;
    flex: none;
    gap: 4px;
    white-space: nowrap;
  }
  .success {
    color: var(--theme-success);
  }
  .warning {
    color: var(--theme-warning);
  }
  .danger {
    color: var(--theme-danger);
  }
</style>
