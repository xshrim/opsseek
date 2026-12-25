<script lang="ts">
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import TlsCredentialFields from './TlsCredentialFields.svelte';
  import {
    dockerTLSValueValid,
    httpAddressSupportsTLS
  } from './resourceWorkflow';
  import type { ObservabilityKind } from './resourceDrafts';

  export let kind: ObservabilityKind;
  export let url = '';
  export let tenantId = '';
  export let accessToken = '';
  export let username = '';
  export let password = '';
  export let caBase64 = '';
  export let certBase64 = '';
  export let keyBase64 = '';
  export let skipTLSVerify = false;
  export let timeoutSeconds = 10;
  export let credentialConfigured = false;
  export let configurationAttempted = false;
  export let onConfigurationChange: () => void = () => {};

  $: hasTenant = kind === 'Loki';
  $: tlsSupported = httpAddressSupportsTLS(url);
</script>

<div
  class:has-tenant={hasTenant}
  class="docker-form-grid observability-form-grid"
>
  <FormField
    label="服务地址"
    required
    className="observability-url-field"
    invalid={configurationAttempted && !url.trim()}
  >
    <TextInput
      bind:value={url}
      required
      invalid={configurationAttempted && !url.trim()}
      placeholder="例如 https://prometheus.example.com"
      on:input={onConfigurationChange}
    />
  </FormField>
  {#if hasTenant}
    <FormField label="租户 ID">
      <TextInput bind:value={tenantId} on:input={onConfigurationChange} />
    </FormField>
  {/if}
  <FormField label="Access Token">
    <PasswordInput
      bind:value={accessToken}
      on:input={onConfigurationChange}
      ariaLabel="Access Token"
    />
  </FormField>
  <FormField label="用户名">
    <TextInput bind:value={username} on:input={onConfigurationChange} />
  </FormField>
  <FormField label="密码">
    <PasswordInput
      bind:value={password}
      on:input={onConfigurationChange}
      ariaLabel="密码"
    />
  </FormField>
  <FormField label="超时时间（秒）">
    <TextInput
      type="number"
      min="1"
      max="300"
      bind:value={timeoutSeconds}
      on:input={onConfigurationChange}
    />
  </FormField>
</div>

<div class="observability-tls-fields tls-fields-wrapper">
  <TlsCredentialFields
    bind:ca={caBase64}
    bind:cert={certBase64}
    bind:key={keyBase64}
    bind:skipVerify={skipTLSVerify}
    {configurationAttempted}
    {credentialConfigured}
    disabled={!tlsSupported}
    validate={dockerTLSValueValid}
    help={tlsSupported
      ? 'CA 证书、客户端证书和私钥支持粘贴 PEM 文本或 Base64 编码，也支持导入 PEM 文件。客户端证书和私钥必须成对。'
      : '当前服务地址不是 HTTPS，TLS 客户端配置不可用。请输入 HTTPS 地址后再配置。'}
    onChange={onConfigurationChange}
  />
</div>
