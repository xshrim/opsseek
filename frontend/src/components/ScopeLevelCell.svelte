<script lang="ts">
  import ScopeLevelBadge from './ScopeLevelBadge.svelte';

  export let level: string;
  export let name: string;
  export let inherited = false;

  const labels = {
    platform: '平台',
    team: '团队',
    project: '项目',
    scope: '范围'
  };
  let type: keyof typeof labels;
  $: type =
    level === 'platform' || level === 'team' || level === 'project'
      ? level
      : 'scope';
</script>

<span
  class="scope-level-cell"
  data-tooltip={`${inherited ? '继承自 ' : ''}${labels[type]} · ${name}`}
>
  <ScopeLevelBadge {type} label={labels[type]} />
  <small>{name}</small>
</span>

<style>
  .scope-level-cell {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-items: start;
    gap: 3px;
    max-width: 90px;
  }
  small {
    max-width: 100%;
    overflow: hidden;
    color: var(--theme-fg-muted);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
