<script lang="ts">
  export let title: string;
  export let className = '';
  export let showTest = true;
  export let busy = false;
  export let disabled = false;
  export let succeeded = false;
  export let message = '';
  export let tooltip = '';
  export let onTest: () => void = () => {};
</script>

<div class={`connection-test-heading ${className}`.trim()}>
  <h3>{title}</h3>
  {#if showTest}
    <output
      class:failed={!succeeded}
      data-tooltip={message || undefined}
      aria-live="polite">{message}</output
    >
    <button
      class="primary modal-action"
      type="button"
      disabled={disabled || busy}
      data-tooltip={tooltip || undefined}
      on:click={onTest}>{busy ? '测试中…' : '连接测试'}</button
    >
  {/if}
</div>

<style>
  .connection-test-heading {
    --modal-action-height: 30px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    min-height: var(--modal-action-height);
  }
  .modal-action {
    flex: none;
    white-space: nowrap;
  }
  output {
    min-width: 0;
    margin-left: auto;
    overflow-x: auto;
    scrollbar-width: thin;
    white-space: nowrap;
    color: var(--theme-success);
    font-size: 12px;
    line-height: 20px;
  }
  output.failed {
    color: var(--theme-danger);
  }
  h3 {
    flex: none;
    margin: 0;
    color: var(--theme-fg-strong);
    font-size: 14px;
    line-height: 20px;
  }
  @container (max-width: 460px) {
    .connection-test-heading {
      flex-wrap: wrap;
      gap: 6px;
    }
    h3 {
      flex: 1 1 0;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    output {
      order: 1;
      width: 100%;
      white-space: normal;
      overflow-wrap: anywhere;
    }
    output:empty {
      display: none;
    }
  }
</style>
