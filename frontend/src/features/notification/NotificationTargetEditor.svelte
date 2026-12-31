<script lang="ts">
  import { labelTags } from '../../lib/labels';
  import { notificationProviderIcon } from '../../lib/iconifyIcons';
  import { tick } from 'svelte';
  import { Trash2 } from 'lucide-svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import { fieldLabels, eventKeys } from '../inspection/inspectionEvent';
  import type {
    NotificationChannel,
    NotificationProvider,
    InspectionNotificationRule
  } from '../../lib/api';
  import { scopeContains, scopeName, type ScopeChoice } from '../../lib/scope';
  export let target: InspectionNotificationRule['targets'][number];
  export let channels: NotificationChannel[];
  export let providers: NotificationProvider[] = [];
  export let scopes: ScopeChoice[] = [];
  export let targetScopeId = '';
  export let index: number;
  export let remove: () => void;
  const roles = [
    ['@actor', '事件触发者'],
    ['@technical', '项目技术负责人'],
    ['@operations', '项目运维负责人'],
    ['@team', '团队负责人']
  ];
  const formats = [
    { value: 'markdown', label: 'Markdown' },
    { value: 'plain', label: '纯文本' },
    { value: 'html', label: 'HTML' }
  ];
  $: kind = channels.find((c) => c.id === target.channel_id)?.kind ?? '';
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
  function channelScopeLabel(id: string | undefined) {
    return id ? scopeName(scopes, id) : '未指定级别';
  }
  let rawRecipients = target.recipients
    .filter((v) => !roles.some(([key]) => v === key))
    .join(', ');
  function selectChannel(id: string) {
    if (target.channel_id === id) return;
    rawRecipients = '';
    target.channel_id = id;
    target.recipients = [];
  }
  const isRole = (v: string) => roles.some(([id]) => id === v);
  function changeRecipients(raw: string) {
    rawRecipients = raw;
    target.recipients = [
      ...target.recipients.filter(isRole),
      ...raw
        .split(/[,，;；\n]/)
        .map((x) => x.trim())
        .filter((x) => x && !isRole(x))
    ];
  }
  function toggle(id: string) {
    target.recipients = target.recipients.includes(id)
      ? target.recipients.filter((v) => v !== id)
      : [...target.recipients, id];
  }
  let title: HTMLInputElement, body: HTMLTextAreaElement;
  let subject = false;
  async function insert(key: string) {
    const input = subject ? title : body;
    const text = '{{.' + key + '}}';
    const start = input.selectionStart ?? input.value.length;
    const next =
      input.value.slice(0, start) +
      text +
      input.value.slice(input.selectionEnd ?? start);
    if (subject) target.subject_template = next;
    else target.body_template = next;
    await tick();
    input.focus();
    input.setSelectionRange(start + text.length, start + text.length);
  }
</script>

<section class="target" aria-label={'通知目标 ' + (index + 1)}>
  <div class="target-head">
    <strong>目标 {index + 1}</strong>
    <label
      ><input
        type="checkbox"
        bind:checked={target.enabled}
        aria-label={'启用目标 ' + (index + 1)}
      />{target.enabled ? '启用' : '停用'}</label
    >
    <button
      type="button"
      class="icon-button delete-action"
      on:click={remove}
      data-tooltip="删除目标"
      aria-label={'删除目标 ' + (index + 1)}><Trash2 size={15} /></button
    >
  </div>
  <div class="pair">
    <FormField label="通知渠道" required
      ><DropdownSelect
        ariaLabel="通知渠道"
        searchable
        showIcons
        value={target.channel_id}
        on:change={(e) => selectChannel(String(e.detail))}
        options={channels
          .filter(
            (c) =>
              c.status === 'active' &&
              (!scopes.length ||
                !targetScopeId ||
                scopeContains(scopes, c.scope_id, targetScopeId))
          )
          .map((c) => {
            const tags = labelTags(c.labels);
            const scope = c.inherited
              ? `继承自${channelScopeLabel(c.scope_id)}`
              : `当前级别 · ${channelScopeLabel(c.scope_id)}`;
            return {
              value: c.id,
              label:
                c.name +
                ' · ' +
                (providers.find((p) => p.kind === c.kind)?.name || c.kind),
              icon: notificationProviderIcon(c.kind),
              description: [
                scope,
                ...tags.slice(0, 2),
                ...(tags.length > 2 ? ['+' + (tags.length - 2)] : [])
              ].join(' · '),
              searchFields: { provider: c.kind, labels: tags.join(' ') },
              tooltip: tags.length ? [scope, ...tags].join(' · ') : ''
            };
          })}
        placeholder="选择通道"
      /></FormField
    >
    <FormField label="通知对象"
      ><input
        type="text"
        aria-label="通知对象"
        disabled={fixed}
        placeholder={fixed
          ? '通道固定终端'
          : (mail ? '邮箱' : sms ? '手机号' : '接收对象 ID') +
            '，多个用逗号分隔，留空使用通道默认值'}
        value={rawRecipients}
        on:input={(e) => changeRecipients(e.currentTarget.value)}
      /></FormField
    >
  </div>
  {#if dynamic}<div class="roles">
      {#each roles as [id, label]}<label
          ><input
            type="checkbox"
            checked={target.recipients.includes(id)}
            on:change={() => toggle(id)}
          />{label}</label
        >{/each}
    </div>{/if}
  <div class="pair title">
    <FormField label="通知标题" required
      ><input
        type="text"
        aria-label="通知标题"
        required
        maxlength="500"
        bind:this={title}
        on:focus={() => (subject = true)}
        bind:value={target.subject_template}
      /></FormField
    >
    <FormField label="内容格式"
      ><DropdownSelect
        bind:value={target.body_format}
        options={formats}
        ariaLabel="内容格式"
      /></FormField
    >
  </div>
  <div class="content">
    <FormField label="通知内容" required
      ><textarea
        aria-label="通知内容"
        rows="8"
        required
        maxlength="20000"
        bind:this={body}
        on:focus={() => (subject = false)}
        bind:value={target.body_template}
      ></textarea></FormField
    >
    <div class="fields">
      <strong>事件字段</strong>
      <div>
        {#each eventKeys as key}<button
            type="button"
            data-tooltip={'{{.' + key + '}}'}
            on:click={() => insert(key)}>{fieldLabels[key]}</button
          >{/each}
      </div>
    </div>
  </div>
</section>

<style>
  .target {
    display: grid;
    gap: 10px;
    min-width: 0;
    padding: 0 12px 12px;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border-strong);
    border-radius: 5px;
  }
  .target :global(+ .target) {
    margin-top: 14px;
  }
  .target-head {
    margin: 0 -12px;
    padding: 2px 6px 2px 12px;
    background: var(--theme-bg-subtle);
    border-bottom: 1px solid var(--theme-divider);
    border-radius: 4px 4px 0 0;
  }
  .target-head,
  .roles,
  label {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
  }
  .target-head strong {
    margin-right: auto;
  }
  .roles {
    flex-wrap: wrap;
    column-gap: 14px;
  }
  .pair,
  .content {
    display: grid;
    gap: 12px;
    grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
  }
  .title,
  .content {
    grid-template-columns: minmax(0, 1fr) 224px;
  }
  input[type='text'],
  textarea {
    width: 100%;
    min-width: 0;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    background: var(--theme-bg-raised);
    color: var(--theme-fg);
    padding: 7px 9px;
    font-size: 12px;
  }
  input[type='text'] {
    height: 34px;
  }
  textarea {
    font-family: monospace;
    line-height: 1.6;
    resize: vertical;
    min-height: 175px;
  }
  .fields {
    font-size: 12px;
    min-width: 0;
  }
  .fields > div {
    display: grid;
    gap: 4px;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    margin-top: 7px;
  }
  .fields button {
    padding: 4px 0;
    font-size: 11px;
    border: 0;
    background: var(--theme-bg-subtle);
    color: var(--theme-fg);
    border-radius: 4px;
    cursor: pointer;
  }
  .fields button:hover {
    background: var(--theme-bg-accent-soft);
    color: var(--theme-action);
  }
  @container (max-width: 610px) {
    .pair,
    .content {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
