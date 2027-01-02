<script lang="ts">
  import { Copy, LayersPlus, Pencil, Trash2 } from 'lucide-svelte';
  import IconValue from '../../components/IconValue.svelte';
  import ScopeLevelBadge from '../../components/ScopeLevelBadge.svelte';
  import Switch from '../../components/Switch.svelte';
  import type { NotificationChannel } from '../../lib/api';
  import { notificationProviderIcon } from '../../lib/iconifyIcons';
  import { labelTags } from '../../lib/labels';

  export let channel: NotificationChannel;
  export let level: string;
  export let owner: string;
  export let providerName: string;
  export let canManage: boolean;
  export let canTest: boolean;
  export let busy: boolean;
  export let testing: boolean;
  export let pending: boolean | undefined;
  export let onTest: () => void;
  export let onToggle: () => void;
  export let onEdit: () => void;
  export let onCopy: () => void;
  export let onDelete: () => void;

  $: active = channel.status === 'active';
  $: rate = channel.rate_limit_per_minute ?? 1000;
  $: test = channel.last_connection_test;
  $: status = testing
    ? '测试中'
    : !active
      ? '已停用'
      : !test
        ? '未测试'
        : test.status === 'succeeded'
          ? `${test.latency_ms} ms`
          : '连接失败';
  $: testable = canTest && !channel.inherited && active;
  $: detail = [
    test && active
      ? `${test.message} · ${new Date(test.checked_at).toLocaleString()}`
      : '',
    testable ? '点击进行连接测试，将发送一条真实测试通知' : status
  ]
    .filter(Boolean)
    .join('\n');
  $: disabled = busy || testing || pending !== undefined;
  let scope: 'platform' | 'team' | 'project' | 'scope';
  $: scope =
    level === 'team' || level === 'project' || level === 'platform'
      ? level
      : 'scope';
</script>

<article class="channel-row">
  <div class="channel-title">
    <strong
      data-tooltip={[channel.name, ...labelTags(channel.labels)].join(' · ')}
      >{channel.name}</strong
    >
    <span
      class="owner"
      data-tooltip={(channel.inherited ? '继承自 ' : '') + owner}
    >
      <ScopeLevelBadge
        type={scope}
        label={{
          platform: '平台',
          team: '团队',
          project: '项目',
          scope: '范围'
        }[scope]}
      />
    </span>
    <span
      class="service-state"
      class:healthy={active && !testing && test?.status === 'succeeded'}
      class:failed={active && !testing && test?.status === 'failed'}
    >
      {#if testable}
        <button
          type="button"
          class="test"
          aria-label={`测试通道 ${channel.name}，${status}`}
          aria-busy={testing}
          {disabled}
          data-tooltip={testing ? '连接测试中' : detail}
          on:click={onTest}>{status}</button
        >
      {:else}
        <span data-tooltip={detail}>{status}</span>
      {/if}
    </span>
  </div>
  <div class="channel-meta">
    <span
      class="provider"
      role="img"
      aria-label={providerName}
      data-tooltip={providerName}
    >
      <IconValue value={notificationProviderIcon(channel.kind)} size={17} />
    </span>
    <small data-tooltip={`发送限额：${rate} 次/分钟`}
      >{rate}<span class="unit"> 次/分钟</span></small
    >
    <div class="inline-actions">
      <Switch
        checked={pending ?? active}
        pending={pending !== undefined}
        disabled={busy || testing || channel.inherited || !canManage}
        ariaLabel={`${active ? '停用' : '启用'}通道 ${channel.name}`}
        tooltip={active ? '停用通道' : '启用通道'}
        on:change={onToggle}
      />
      {#if canManage && !channel.inherited}
        <button
          type="button"
          class="icon-button list-action"
          {disabled}
          aria-label={`克隆通道 ${channel.name}`}
          data-tooltip="克隆通道，密钥和证书需重新填写"
          on:click={onCopy}
        >
          <LayersPlus size={15} />
        </button>
        <button
          type="button"
          class="icon-button edit-action"
          {disabled}
          aria-label={`编辑通道 ${channel.name}`}
          data-tooltip="编辑通道"
          on:click={onEdit}
        >
          <Pencil size={15} />
        </button>
        <button
          type="button"
          class="icon-button delete-action"
          {disabled}
          aria-label={`删除 ${channel.name}`}
          data-tooltip="删除通道"
          on:click={onDelete}
        >
          <Trash2 size={15} />
        </button>
      {:else if canManage && channel.inherited}
        <button
          type="button"
          class="icon-button list-action"
          {disabled}
          aria-label={`复制通道 ${channel.name} 到当前级别`}
          data-tooltip="复制通道类型，需重新填写配置"
          on:click={onCopy}
        >
          <Copy size={15} />
        </button>
      {/if}
    </div>
  </div>
</article>

<style>
  .channel-row {
    display: grid;
    gap: 7px;
    min-width: 0;
    padding: 8px 9px;
    border: 1px solid var(--theme-border);
    border-radius: 6px;
    background: var(--theme-bg-raised);
  }
  .channel-row:hover {
    border-color: var(--theme-border-strong);
    box-shadow: var(--theme-shadow-soft);
  }
  .channel-title,
  .channel-meta,
  .inline-actions,
  .owner,
  .provider,
  .test,
  .service-state,
  .service-state > span {
    display: flex;
    align-items: center;
    gap: 5px;
  }
  .channel-title,
  .channel-meta {
    min-width: 0;
    font-size: 13px;
    line-height: 20px;
  }
  strong,
  small {
    white-space: nowrap;
    text-overflow: ellipsis;
    overflow: hidden;
  }
  .owner,
  .provider,
  .inline-actions,
  .service-state {
    flex: none;
  }
  .service-state,
  .inline-actions {
    margin-left: auto;
  }
  .service-state,
  small {
    color: var(--theme-fg-muted);
    white-space: nowrap;
    font-size: 11px;
  }
  .service-state > span::before,
  .test::before {
    content: '';
    width: 6px;
    height: 6px;
    background: currentColor;
    border-radius: 50%;
  }
  .healthy {
    color: var(--theme-success);
  }
  .failed {
    color: var(--theme-danger);
  }
  .test {
    padding: 0;
    background: transparent;
    border: 0;
    color: inherit;
    font: inherit;
    cursor: pointer;
  }
  .test:enabled:is(:hover, :focus-visible) {
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  .test:disabled {
    cursor: default;
  }
  .test[aria-busy='true'] {
    cursor: progress;
  }
  .provider {
    justify-content: center;
    width: 23px;
    height: 23px;
    color: var(--theme-icon-fg);
  }
  .inline-actions {
    gap: 2px;
  }
  .inline-actions :global(.switch-control) {
    margin-right: 4px;
  }
  .inline-actions .icon-button {
    width: 22px;
    height: 22px;
    min-width: 22px;
    min-height: 22px;
    padding: 0;
  }
  @container (max-width: 254px) {
    .channel-row {
      padding-inline: 6px;
    }
    .channel-title,
    .channel-meta {
      gap: 3px;
    }
    .provider {
      width: 17px;
    }
    .inline-actions {
      gap: 1px;
    }
    .inline-actions :global(.switch-control) {
      margin-right: 0;
    }
    .inline-actions .icon-button {
      width: 20px;
      min-width: 20px;
    }
  }
  @container (max-width: 225px) {
    .channel-row {
      padding-inline: 4px;
    }
    .channel-meta {
      gap: 2px;
    }
    .unit {
      display: none;
    }
    small::after {
      content: '/分';
    }
  }
  @container (max-width: 190px) {
    small::after {
      content: none;
    }
  }
</style>
