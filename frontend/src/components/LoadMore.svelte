<script lang="ts">
  import { getContext } from 'svelte';
  import {
    autoLoadMorePreference,
    paginationPreferencesContext,
    type PaginationPreferencesContext
  } from '../lib/paginationPreferences';

  export let label = '加载更多';
  export let loading = false;
  export let loadingLabel = '正在加载';
  export let failed = false;
  export let shownCount = 0;
  export let onClick: () => void = () => {};

  const preferences = getContext<PaginationPreferencesContext | undefined>(
    paginationPreferencesContext
  );
  let savingPreference = false;
  let requestedCount: number | undefined;

  function loadNext() {
    if (loading) return;
    requestedCount = shownCount;
    onClick();
  }

  function observeEnd(node: HTMLElement, enabled: boolean) {
    if (typeof IntersectionObserver === 'undefined') return;
    // The viewport also clips against nested scrollers such as inspection events.
    const observer = new IntersectionObserver((entries) => {
      if (
        enabled &&
        entries.at(-1)?.isIntersecting &&
        requestedCount !== shownCount
      ) {
        loadNext();
      }
    });
    function update(active: boolean) {
      enabled = active;
      observer.disconnect();
      if (active) observer.observe(node);
    }
    update(enabled);
    return { update, destroy: () => update(false) };
  }

  async function toggleAutoLoadMore() {
    if (savingPreference) return;
    savingPreference = true;
    const enabled = !$autoLoadMorePreference;
    try {
      if (preferences) await preferences.saveAutoLoadMore(enabled);
      else autoLoadMorePreference.set(enabled);
    } finally {
      savingPreference = false;
    }
  }
</script>

<div class="load-more-row">
  <button
    use:observeEnd={$autoLoadMorePreference &&
      !savingPreference &&
      !loading &&
      !failed &&
      requestedCount !== shownCount}
    class="load-more-link"
    type="button"
    aria-busy={loading}
    disabled={loading}
    on:click={loadNext}
  >
    {#if loading}<span class="loading-spinner" aria-hidden="true"></span>{/if}
    <span>{loading ? loadingLabel : label}</span>
  </button>
  <span class="load-more-count">已显示 {shownCount}</span>
  <button
    class="auto-load-toggle"
    type="button"
    role="switch"
    aria-checked={$autoLoadMorePreference}
    aria-label="自动滚动加载更多"
    disabled={savingPreference}
    on:click={toggleAutoLoadMore}
  >
    <span class="toggle-track" aria-hidden="true"><span></span></span>
    <span>自动滚动</span>
  </button>
</div>

<style>
  .load-more-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: center;
    gap: 10px;
    color: var(--theme-fg-muted);
    font-size: 12px;
  }
  .load-more-link,
  .auto-load-toggle {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 7px;
    min-height: 34px;
    padding: 4px 2px;
    border: 0;
    border-radius: 0;
    color: var(--theme-fg-muted);
    background: transparent;
    font-size: 12px;
    cursor: pointer;
  }
  .load-more-link {
    color: var(--theme-action);
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  .load-more-link:hover:not(:disabled) {
    color: var(--theme-accent);
    background: transparent;
  }
  .load-more-link:disabled {
    color: var(--theme-fg-muted);
    cursor: default;
  }
  .auto-load-toggle {
    gap: 6px;
    white-space: nowrap;
  }
  .auto-load-toggle:disabled {
    cursor: wait;
  }
  .toggle-track {
    position: relative;
    display: inline-flex;
    align-items: center;
    width: 28px;
    height: 16px;
    padding: 2px;
    border-radius: 999px;
    background: var(--theme-border-strong);
    transition: background-color 140ms ease;
  }
  .toggle-track > span {
    width: 12px;
    height: 12px;
    border-radius: 50%;
    background: var(--theme-bg-surface);
    box-shadow: var(--theme-shadow-soft);
    transition: transform 140ms ease;
  }
  .auto-load-toggle[aria-checked='true'] .toggle-track {
    background: var(--theme-action);
  }
  .auto-load-toggle[aria-checked='true'] .toggle-track > span {
    transform: translateX(12px);
  }
  .auto-load-toggle:focus-visible {
    outline: 2px solid var(--theme-focus-strong);
    outline-offset: 2px;
  }
  .load-more-count {
    color: inherit;
    font-size: inherit;
  }
  .loading-spinner {
    width: 13px;
    height: 13px;
    border: 2px solid var(--theme-border);
    border-top-color: var(--theme-action);
    border-radius: 50%;
    animation: load-more-spin 700ms linear infinite;
  }
  @keyframes load-more-spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .loading-spinner {
      animation-duration: 1800ms;
    }
    .toggle-track,
    .toggle-track > span {
      transition-duration: 0ms;
    }
  }
</style>
