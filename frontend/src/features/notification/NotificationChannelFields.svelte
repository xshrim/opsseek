<script lang="ts">
  import TlsCredentialFields from '../resource/TlsCredentialFields.svelte';
  import { dockerTLSValueValid } from '../resource/resourceWorkflow';
  import {
    channelTLS,
    channelPairIncomplete,
    tlsError,
    providerConfig
  } from './channelTLS';
  import ConnectionTestHeading from '../../components/ConnectionTestHeading.svelte';
  import { api } from '../../lib/api';
  import { errorMessage } from '../../lib/errorMessage';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import { notificationProviderIcon } from '../../lib/iconifyIcons';
  import type {
    NotificationProvider,
    NotificationProviderField
  } from '../../lib/api';

  export let channelRate = 1000;
  export let tls = channelTLS();
  export let tlsEnabled = false;
  export let editingChannelId = '';
  export let editingRevision = 0;
  $: editing = Boolean(editingChannelId);
  export let canTest = false;
  export let busy = false;
  export let testing = false;
  export let providers: NotificationProvider[] = [];
  export let ownerOptions: {
    value: string;
    label: string;
    tooltip: string;
    searchFields: { path: string };
  }[] = [];
  export let channelName = '';
  export let channelKind = '';
  export let channelScopeId = '';
  export let channelLabels = '';
  export let channelConfig: Record<string, string> = {};

  $: selectedProvider = providers.find(
    (provider) => provider.kind === channelKind
  );
  $: rows = providerRows(selectedProvider);
  $: pairIncomplete = channelPairIncomplete(tls, tlsEnabled);

  let providerSection: HTMLElement;
  let testMessage = '';
  let succeeded = false;
  let revision = 0;
  $: showTest =
    canTest && ownerOptions.some(({ value }) => value === channelScopeId);
  // Ignore responses for a previous selection, even after switching back.
  $: if (channelKind && channelScopeId && channelConfig && tls && showTest)
    resetTest();

  function resetTest() {
    revision++;
    testMessage = '';
    succeeded = false;
  }

  async function testConnection() {
    if (busy || testing || !showTest || !selectedProvider || pairIncomplete)
      return;
    resetTest();
    const missing = selectedProvider.fields.find(
      (field) =>
        field.required &&
        !(editing && field.secret) &&
        !channelConfig[field.name]?.trim()
    );
    const invalid = providerSection.querySelector<
      HTMLInputElement | HTMLTextAreaElement
    >('input:invalid, textarea:invalid');
    if (missing || invalid) {
      testMessage = missing ? `请填写 ${missing.label}` : '请检查连接参数格式';
      invalid?.reportValidity();
      return;
    }
    const issue = tlsError(tls, tlsEnabled);
    if (issue) {
      testMessage = issue;
      return;
    }
    const current = revision;
    const start = performance.now();
    testing = true;
    try {
      await api.testNotificationChannelDraft(
        channelScopeId,
        channelKind,
        providerConfig(channelConfig, tls, tlsEnabled),
        editingChannelId
          ? {
              channel_id: editingChannelId,
              revision: editingRevision,
              clear_tls: tls.clear
            }
          : undefined
      );
      if (current !== revision) return;
      const ms = Math.round(performance.now() - start);
      succeeded = true;
      testMessage = `测试通知已发送 · ${ms >= 1000 ? ms / 1000 + 's' : ms + 'ms'}`;
    } catch (error) {
      if (current === revision)
        testMessage = errorMessage(error, '连接测试失败', {
          forbidden: '当前级别没有通知通道测试权限'
        });
    } finally {
      testing = false;
    }
  }

  // Keep the API descriptor authoritative, including any newly added fields.
  const layouts: Record<string, string[][]> = {
    mail: [
      ['smtp_host', 'smtp_port', 'smtp_user', 'smtp_password'],
      ['sender_address', 'receivers']
    ],
    sendgrid: [
      ['api_key', 'sender_name'],
      ['sender_address', 'receivers']
    ],
    mailtrap: [['api_key'], ['sender_address', 'receivers']],
    googlechat: [['credentials_json'], ['space']],
    fcm: [['credentials_json'], ['project_id', 'device_token']],
    wechat: [
      ['app_id', 'app_secret'],
      ['token', 'encoding_aes_key'],
      ['user_id']
    ],
    pagerduty: [['token'], ['from_address', 'service_id']],
    textmagic: [['username', 'api_key'], ['to']]
  };

  function providerRows(provider?: NotificationProvider) {
    if (!provider) return [];
    const available = new Map(
      provider.fields.map((field) => [field.name, field])
    );
    const rows: NotificationProviderField[][] = [];
    for (const names of layouts[provider.kind] ?? []) {
      const row: NotificationProviderField[] = [];
      for (const name of names) {
        const field = available.get(name);
        if (field) row.push(field);
        available.delete(name);
      }
      if (row.length) rows.push(row);
    }
    const remaining = [...available.values()];
    for (let i = 0; i < remaining.length; i += 2)
      rows.push(remaining.slice(i, i + 2));
    return rows;
  }

  function selectProvider(kind: string) {
    if (channelKind === kind) return;
    channelKind = kind;
    channelConfig = {};
    tls = channelTLS();
  }

  function fieldPlaceholder(
    field: NotificationProviderField,
    keepSecret: boolean
  ) {
    if (keepSecret) return '留空保留原值';
    if (field.name === 'credentials_json') return '粘贴服务账号 JSON';
    if (field.name === 'receivers') return '多个地址用逗号分隔';
    if (channelKind === 'webhook' && field.name === 'url')
      return 'http:// 或 https://';
    return field.type === 'url' ? 'https://' : '';
  }

  function providerFieldType(type: string) {
    if (
      type === 'password' ||
      type === 'email' ||
      type === 'url' ||
      type === 'number'
    )
      return type;
    return 'text';
  }
</script>

<div class="channel-fields">
  <div class="field-row basics">
    <FormField label="通道名称" required>
      <TextInput
        bind:value={channelName}
        required
        maxlength={120}
        placeholder="例如：生产值守群"
        ariaLabel="通道名称"
      />
    </FormField>
    <FormField label="Provider" required>
      <DropdownSelect
        showIcons
        searchable
        menuWidth="260px"
        options={providers
          .filter((p) => p.supported)
          .map(({ kind, name }) => ({
            value: kind,
            label: name,
            icon: notificationProviderIcon(kind)
          }))}
        disabled={editing}
        value={channelKind}
        placeholder="选择 Provider"
        ariaLabel="通知 Provider"
        on:change={(event) => selectProvider(String(event.detail))}
      />
    </FormField>
    <FormField label="每分钟上限" required>
      <TextInput
        ariaLabel="每分钟上限"
        type="number"
        required
        min="1"
        max="2147483647"
        step={1}
        bind:value={channelRate}
      />
    </FormField>
    <FormField
      label="所属级别"
      required
      labelNoteTone="muted"
      labelNote={editing
        ? '已有通道的所属级别不可修改。'
        : '通道可供所属级别及全部下级使用。'}
    >
      <DropdownSelect
        bind:value={channelScopeId}
        options={ownerOptions}
        disabled={editing}
        searchable={ownerOptions.length > 6}
        menuWidth="260px"
        ariaLabel="通道所属级别"
        placeholder="选择所属级别"
      />
    </FormField>
  </div>
  <div class="channel-labels">
    <FormField
      label="通道标签"
      labelNoteTone="muted"
      labelNote="填写 key=value、key:value 或 key，按回车确认。标签对可查看通道的用户可见。"
    >
      <TextInput
        tagged
        bind:value={channelLabels}
        placeholder={channelLabels ? '' : '输入标签后回车'}
        autocomplete="off"
        ariaLabel="通道标签"
      />
    </FormField>
  </div>
  {#if selectedProvider && rows.length}
    <section class="provider-fields" bind:this={providerSection}>
      <ConnectionTestHeading
        title={`${selectedProvider.name} 配置`}
        {showTest}
        busy={testing}
        disabled={busy || pairIncomplete}
        {succeeded}
        message={testMessage}
        tooltip="向当前配置的接收目标发送一条测试通知，不保存通道"
        onTest={testConnection}
      />
      {#key channelKind}
        {#each rows as row}
          <div
            class="field-row"
            class:smtp={channelKind === 'mail' && row.length === 4}
          >
            {#each row as field (field.name)}
              {@const keepSecret = editing && field.secret}
              {@const required = field.required && !keepSecret}
              <FormField label={field.label} {required}>
                {#if field.type === 'textarea'}
                  <TextArea
                    rows={4}
                    {required}
                    ariaLabel={field.label}
                    placeholder={fieldPlaceholder(field, keepSecret)}
                    bind:value={channelConfig[field.name]}
                  />
                {:else}
                  <TextInput
                    type={providerFieldType(field.type)}
                    {required}
                    autocomplete={field.secret ? 'new-password' : 'off'}
                    placeholder={fieldPlaceholder(field, keepSecret)}
                    value={channelConfig[field.name] ?? ''}
                    ariaLabel={field.label}
                    on:value={(event) =>
                      (channelConfig[field.name] = String(event.detail))}
                  />
                {/if}
              </FormField>
            {/each}
          </div>
        {/each}
        {#if selectedProvider.tls_endpoint}
          <div class="channel-tls">
            {#if editing && (tls.savedCA || tls.savedPair || tls.savedSkip)}
              <label class="clear-tls"
                ><input type="checkbox" bind:checked={tls.clear} />清除已保存的
                TLS 配置</label
              >
            {/if}
            <TlsCredentialFields
              bind:ca={tls.ca}
              bind:cert={tls.cert}
              bind:key={tls.key}
              bind:skipVerify={tls.skipVerify}
              disabled={!tlsEnabled || tls.clear}
              credentialConfigured={tls.savedCA || tls.savedPair}
              configurationAttempted={tlsEnabled && !tls.clear}
              validate={dockerTLSValueValid}
              help={tlsEnabled
                ? '支持 PEM 或 Base64。'
                : channelKind === 'webhook' &&
                    channelConfig.url
                      ?.trim()
                      .toLowerCase()
                      .startsWith('http://')
                  ? 'HTTP 明文传输，建议仅在可信内网使用。使用 HTTPS 可配置 TLS。'
                  : '填写 HTTPS 服务地址后可配置 TLS。'}
            />
            {#if tlsError(tls, tlsEnabled)}
              <small role="alert">{tlsError(tls, tlsEnabled)}</small>
            {/if}
          </div>
        {/if}
      {/key}
    </section>
  {/if}
</div>

<style>
  .channel-fields {
    container-type: inline-size;
    min-width: 0;
    padding-block: 2px 6px;
  }
  .field-row,
  .provider-fields {
    display: grid;
    align-items: start;
    gap: 12px;
    min-width: 0;
  }
  .field-row {
    grid-auto-flow: column;
    grid-auto-columns: minmax(0, 1fr);
  }
  .channel-tls {
    display: grid;
    gap: 8px;
    min-width: 0;
  }
  .channel-tls small {
    color: var(--theme-danger);
  }
  .clear-tls {
    display: flex;
    gap: 6px;
    align-items: center;
    justify-self: end;
    color: var(--theme-fg-muted);
    font-size: 12px;
  }
  .channel-labels {
    margin-top: 12px;
  }
  .field-row.smtp {
    grid-template-columns: minmax(0, 1.3fr) minmax(0, 0.7fr) repeat(
        2,
        minmax(0, 1fr)
      );
  }
  .provider-fields {
    border-top: 1px solid var(--theme-divider);
    margin-top: 16px;
    padding-top: 14px;
  }
  @container (max-width: 600px) {
    .channel-tls :global(.docker-tls-certificate-row) {
      grid-template-columns: minmax(0, 1fr);
    }
    .field-row.basics,
    .field-row.smtp {
      grid-auto-flow: row;
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @container (max-width: 380px) {
    .field-row,
    .field-row.basics,
    .field-row.smtp {
      grid-auto-flow: row;
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
