<script lang="ts">
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import {
    hostConnectionConfigurationValid,
    type HostAccessMode
  } from './resourceWorkflow';

  export let accessMode: HostAccessMode = 'direct';
  export let host = '';
  export let proxy = false;
  export let port = 22;
  export let username = '';
  export let authMethod: 'password' | 'key' = 'password';
  export let password = '';
  export let privateKey = '';
  export let passphrase = '';
  export let knownHosts = '';
  export let timeoutSeconds = 30;
  export let mcpServerResourceId = '';
  export let connectionOverride = false;
  export let configurationAttempted = false;
  export let credentialConfigured = false;
  export let onConfigurationChange: () => void = () => {};

  type CredentialField = 'privateKey' | 'knownHosts';
  let selectedFileNames: Record<CredentialField, string> = {
    privateKey: '',
    knownHosts: ''
  };
  let fileErrors: Record<CredentialField, string> = {
    privateKey: '',
    knownHosts: ''
  };
  let privateKeyFileInput: HTMLInputElement;
  let knownHostsFileInput: HTMLInputElement;

  function openFilePicker(input: HTMLInputElement) {
    input?.click();
  }

  async function importCredentialFile(event: Event, field: CredentialField) {
    const input = event.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    fileErrors = { ...fileErrors, [field]: '' };
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      if (!bytes.length) throw new Error('文件为空');
      const value = new TextDecoder('utf-8', { fatal: true })
        .decode(bytes)
        .trim();
      if (!value) throw new Error('文件为空');
      if (field === 'privateKey') privateKey = value;
      else knownHosts = value;
      selectedFileNames = {
        ...selectedFileNames,
        [field]: file.webkitRelativePath || file.name
      };
      onConfigurationChange();
    } catch (error) {
      fileErrors = {
        ...fileErrors,
        [field]: error instanceof Error ? error.message : '文件读取失败'
      };
      selectedFileNames = { ...selectedFileNames, [field]: '' };
    } finally {
      input.value = '';
    }
  }

  $: valid = hostConnectionConfigurationValid({
    accessMode,
    host,
    port,
    username,
    authMethod,
    password,
    privateKey,
    passphrase,
    knownHosts,
    timeoutSeconds,
    mcpServerResourceId,
    connectionOverride,
    credentialConfigured
  });
  $: sshMode = Boolean(host.trim());
  $: if (authMethod === 'password') privateKey = '';
  $: if (authMethod === 'key') password = '';
</script>

<form
  id="host-create-form"
  class="docker-connection-form"
  on:submit|preventDefault
>
  <div class="docker-form-grid">
    <FormField
      label={proxy ? 'SSH 主机' : '目标主机'}
      required={proxy}
      labelNote={proxy
        ? '同组副本共用 SSH 账号、端口和采集路径，主机用空格或逗号分隔。'
        : '留空时采集当前运行环境的 Linux procfs。'}
      invalid={configurationAttempted && !valid}
      ><TextInput
        bind:value={host}
        on:input={onConfigurationChange}
        placeholder={proxy
          ? '例如 edge01, edge02'
          : '留空采集本机；填写主机名后使用 SSH'}
        autocomplete="off"
        ariaLabel="目标主机"
      /></FormField
    >
    <FormField label="SSH 端口" required={sshMode}
      ><TextInput
        bind:value={port}
        on:input={onConfigurationChange}
        min="1"
        max="65535"
        type="number"
        required={sshMode}
        disabled={!sshMode}
        ariaLabel="SSH 端口"
      /></FormField
    >
    <FormField label="SSH 用户" required={sshMode}
      ><TextInput
        bind:value={username}
        on:input={onConfigurationChange}
        placeholder="例如 opsseek"
        autocomplete="username"
        required={sshMode}
        disabled={!sshMode}
        ariaLabel="SSH 用户"
      /></FormField
    >
    <FormField label="超时时间（秒）"
      ><TextInput
        bind:value={timeoutSeconds}
        on:input={onConfigurationChange}
        min="1"
        max="300"
        type="number"
        ariaLabel="超时时间（秒）"
      /></FormField
    >
  </div>
  {#if sshMode}
    <div class="host-ssh-form-grid">
      <label class="host-auth-method">
        <span>认证方式<i class="required-mark" aria-hidden="true">*</i></span>
        <DropdownSelect
          bind:value={authMethod}
          options={[
            { value: 'password', label: '密码' },
            { value: 'key', label: '私钥' }
          ]}
          ariaLabel="认证方式"
          on:change={onConfigurationChange}
        />
      </label>
      {#if authMethod === 'password'}
        <FormField
          label="SSH 密码"
          required={!credentialConfigured}
          labelNote={credentialConfigured
            ? '凭据已导入并加密保存；留空会保留现有凭据，重新导入可替换。'
            : ''}
          className="host-password"
          asLabel={false}
        >
          <PasswordInput
            bind:value={password}
            on:input={onConfigurationChange}
            autocomplete="current-password"
            placeholder="不会回显"
            required={!credentialConfigured}
            ariaLabel="SSH 密码"
            secretLabel="SSH 密码"
          />
        </FormField>
        <label
          class="host-known-hosts"
          class:invalid={Boolean(fileErrors.knownHosts)}
        >
          <span class="docker-credential-label"
            ><span>{proxy ? 'known_hosts *' : 'known_hosts（可选）'}</span><span
              class="docker-file-picker"
              >{#if selectedFileNames.knownHosts}<small
                  >{selectedFileNames.knownHosts}</small
                >{/if}<input
                class="docker-file-input"
                bind:this={knownHostsFileInput}
                type="file"
                accept=".conf,.txt,text/plain"
                aria-label="选择 known_hosts 文件"
                on:change={(event) =>
                  void importCredentialFile(event, 'knownHosts')}
              /><button
                class="docker-file-import"
                type="button"
                aria-label="导入 known_hosts 文件"
                on:click|stopPropagation|preventDefault={() =>
                  openFilePicker(knownHostsFileInput)}>导入</button
              ></span
            ></span
          >
          <TextArea
            bind:value={knownHosts}
            on:input={onConfigurationChange}
            rows={4}
            placeholder="可选；填写后校验 SSH 主机密钥"
            spellcheck={false}
          />
          {#if fileErrors.knownHosts}<small class="field-error"
              >{fileErrors.knownHosts}</small
            >{/if}
        </label>
      {:else}
        <label class="host-passphrase">
          <span>私钥口令（可选）</span>
          <PasswordInput
            bind:value={passphrase}
            on:input={onConfigurationChange}
            autocomplete="off"
            placeholder="可选"
            ariaLabel="私钥口令"
            secretLabel="私钥口令"
          />
        </label>
        <FormField
          label="私钥"
          required={!credentialConfigured}
          labelNote={credentialConfigured
            ? '凭据已导入并加密保存；留空会保留现有凭据，重新导入可替换。'
            : ''}
          className="host-private-key"
          asLabel={false}
          invalid={Boolean(fileErrors.privateKey)}
          error={fileErrors.privateKey}
        >
          <span class="docker-credential-label"
            ><span class="docker-file-picker"
              >{#if selectedFileNames.privateKey}<small
                  >{selectedFileNames.privateKey}</small
                >{/if}<input
                class="docker-file-input"
                bind:this={privateKeyFileInput}
                type="file"
                accept=".pem,.key,.crt,text/plain,application/x-pem-file"
                aria-label="选择 SSH 私钥文件"
                on:change={(event) =>
                  void importCredentialFile(event, 'privateKey')}
              /><button
                class="docker-file-import"
                type="button"
                aria-label="导入 SSH 私钥文件"
                on:click|stopPropagation|preventDefault={() =>
                  openFilePicker(privateKeyFileInput)}>导入</button
              ></span
            ></span
          >
          <TextArea
            bind:value={privateKey}
            on:input={onConfigurationChange}
            rows={4}
            placeholder="粘贴 PEM 或 Base64 编码私钥"
            spellcheck={false}
            required={!credentialConfigured}
          />
        </FormField>
        <label
          class="host-known-hosts"
          class:invalid={Boolean(fileErrors.knownHosts)}
        >
          <span class="docker-credential-label"
            ><span>{proxy ? 'known_hosts *' : 'known_hosts（可选）'}</span><span
              class="docker-file-picker"
              >{#if selectedFileNames.knownHosts}<small
                  >{selectedFileNames.knownHosts}</small
                >{/if}<input
                class="docker-file-input"
                bind:this={knownHostsFileInput}
                type="file"
                accept=".conf,.txt,text/plain"
                aria-label="选择 known_hosts 文件"
                on:change={(event) =>
                  void importCredentialFile(event, 'knownHosts')}
              /><button
                class="docker-file-import"
                type="button"
                aria-label="导入 known_hosts 文件"
                on:click|stopPropagation|preventDefault={() =>
                  openFilePicker(knownHostsFileInput)}>导入</button
              ></span
            ></span
          >
          <TextArea
            bind:value={knownHosts}
            on:input={onConfigurationChange}
            rows={4}
            placeholder="可选；填写后校验 SSH 主机密钥"
            spellcheck={false}
          />
          {#if fileErrors.knownHosts}<small class="field-error"
              >{fileErrors.knownHosts}</small
            >{/if}
        </label>
      {/if}
    </div>
  {/if}
</form>
