<script lang="ts">
  import { tick } from 'svelte';
  import { Check, ChevronDown, Users, X } from 'lucide-svelte';

  export let kind: string;
  export let recipients: string[];
  const roles = new Map([
    ['@actor', '事件触发者'],
    ['@technical', '项目技术负责人'],
    ['@operations', '项目运维负责人'],
    ['@team', '团队负责人']
  ]);
  $: mail = ['mail', 'mailgun', 'mailtrap', 'sendgrid'].includes(kind);
  $: sms = ['twilio', 'plivo', 'textmagic'].includes(kind);
  $: dynamic = mail || sms || kind === 'webhook';
  $: fixed =
    !dynamic &&
    ![
      'slack',
      'discord',
      'telegram',
      'wechat',
      'viber',
      'rocketchat',
      'googlechat',
      'pagerduty',
      'matrix',
      'pushbullet'
    ].includes(kind);
  $: placeholder = !kind
    ? '请先选择渠道'
    : fixed
      ? '通道固定终端'
      : (mail ? '邮箱' : sms ? '手机号' : '接收对象 ID') +
        '，多个用逗号分隔，留空使用通道默认值';

  let draft = '';
  let open = false;
  let input: HTMLInputElement;
  let menu: HTMLDivElement;

  function commit(raw: string) {
    const items = raw
      .split(/[,，;；\n]/)
      .map((item) => item.trim())
      .filter(Boolean);
    if (items.length) recipients = [...new Set([...recipients, ...items])];
    draft = '';
    input.value = '';
  }
  function toggle(id: string) {
    recipients = recipients.includes(id)
      ? recipients.filter((item) => item !== id)
      : [...recipients, id];
  }
  function dismiss(event: KeyboardEvent) {
    if (event.key !== 'Escape' || !open) return;
    event.stopPropagation();
    event.preventDefault();
    input.focus();
    open = false;
  }
  async function keydown(event: KeyboardEvent) {
    dismiss(event);
    if (event.isComposing) return;
    if (event.key === 'Enter') {
      event.preventDefault();
      commit(draft);
      open = false;
    } else if (event.key === 'ArrowDown' && dynamic) {
      event.preventDefault();
      open = true;
      await tick();
      menu?.querySelector('button')?.focus();
    } else if (event.key === 'Backspace' && !draft) {
      recipients = recipients.slice(0, -1);
    }
  }
</script>

<div
  class="recipients"
  class:fixed
  role="group"
  aria-label="通知对象设置"
  on:focusout={(event) => {
    if (
      !event.currentTarget.contains(
        event.relatedTarget instanceof Node ? event.relatedTarget : null
      )
    )
      open = false;
  }}
>
  <div class="tokens">
    {#each recipients as item (item)}
      {@const role = roles.get(item)}
      <span class="token" class:automatic={role}>
        {#if role}<Users size={12} aria-hidden="true" />{/if}
        <span>{role ?? item}</span>
        <button
          type="button"
          aria-label={'移除' + (role ?? item)}
          on:click={() => toggle(item)}><X size={12} /></button
        >
      </span>
    {/each}
    <input
      bind:this={input}
      type="text"
      aria-label="通知对象"
      disabled={fixed}
      placeholder={recipients.length ? '继续输入' : placeholder}
      autocomplete="off"
      value={draft}
      on:focus={() => (open = dynamic)}
      on:click={() => (open = dynamic)}
      on:keydown={keydown}
      on:input={(event) => {
        draft = event.currentTarget.value;
        if (
          !(event instanceof InputEvent && event.isComposing) &&
          /[,，;；]/.test(draft)
        )
          commit(draft);
      }}
      on:paste={(event) => {
        const text = event.clipboardData?.getData('text');
        if (!text?.includes('\n')) return;
        event.preventDefault();
        commit(draft + text);
      }}
      on:blur={() => commit(draft)}
    />
  </div>
  {#if dynamic}
    <button
      class="trigger"
      type="button"
      aria-label="选择通知对象"
      on:keydown={dismiss}
      aria-expanded={open}
      on:click={() => (open = !open)}><ChevronDown size={14} /></button
    >
    {#if open}
      <div class="options" bind:this={menu}>
        {#each roles as [id, label]}
          <button
            type="button"
            on:keydown={dismiss}
            aria-pressed={recipients.includes(id)}
            on:click={() => toggle(id)}
          >
            {label}
            {#if recipients.includes(id)}<Check
                size={14}
                aria-hidden="true"
              />{/if}
          </button>
        {/each}
      </div>
    {/if}
  {/if}
</div>

<style>
  .recipients,
  .tokens,
  .token,
  button {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }
  .recipients {
    position: relative;
    min-height: 34px;
    padding: 4px 7px;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    background: var(--theme-bg-raised);
    color: var(--theme-fg);
  }
  .recipients:focus-within {
    border-color: var(--theme-focus);
  }
  .fixed {
    background: var(--theme-bg-subtle);
  }
  .tokens {
    flex: 1;
    flex-wrap: wrap;
  }
  .tokens input {
    flex: 1 1 90px;
    width: 0;
    min-width: 0;
    height: 24px;
    padding: 0;
    border: 0;
    outline: 0;
    background: transparent;
    color: inherit;
    font-size: 12px;
  }
  .token {
    max-width: 100%;
    padding: 3px 5px;
    border-radius: 4px;
    background: var(--theme-bg-subtle);
    font-size: 12px;
  }
  .token span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .automatic,
  .options button[aria-pressed='true'] {
    background: var(--theme-bg-accent-soft);
    color: var(--theme-action);
  }
  button {
    flex-shrink: 0;
    padding: 0;
    border: 0;
    border-radius: 4px;
    background: transparent;
    color: inherit;
    font: inherit;
    cursor: pointer;
  }
  .trigger {
    padding: 4px;
    color: var(--theme-fg-muted);
  }
  .options {
    position: absolute;
    z-index: 10;
    top: calc(100% + 5px);
    inset-inline: -1px;
    display: grid;
    gap: 2px;
    padding: 5px;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    background: var(--theme-bg-raised);
    box-shadow: var(--theme-shadow);
  }
  .options button {
    justify-content: space-between;
    padding: 7px 8px;
  }
  button:hover,
  button:focus-visible {
    background: var(--theme-bg-hover);
    color: var(--theme-action);
  }
</style>
