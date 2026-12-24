<script lang="ts">
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import TlsCredentialFields from './TlsCredentialFields.svelte';
  import {
    artifactURLSupportsTLS,
    dockerTLSValueValid
  } from './resourceWorkflow';

  export let values: Record<string, string> = {};
  export let sensitiveValues: Record<string, string> = {};
  export let caBase64 = '';
  export let certBase64 = '';
  export let keyBase64 = '';
  export let skipTLSVerify = false;
  export let credentialConfigured = false;
  export let configurationAttempted = false;
  export let onConfigurationChange: () => void = () => {};

  const providerOptions = [
    { value: 'oci', label: 'OCI' },
    { value: 'harbor', label: 'Harbor' },
    { value: 'docker', label: 'Docker' },
    { value: 'maven', label: 'Maven' },
    { value: 'npm', label: 'npm' },
    { value: 'generic', label: 'Generic' }
  ];

  $: tlsSupported = artifactURLSupportsTLS(values.url ?? '');
</script>

<div class="docker-form-grid artifact-form-grid">
  <FormField
    label="仓库地址"
    required
    invalid={configurationAttempted && !(values.url ?? '').trim()}
  >
    <TextInput
      bind:value={values.url}
      type="text"
      required
      invalid={configurationAttempted && !(values.url ?? '').trim()}
      placeholder="例如 https://registry.example.com"
      on:input={onConfigurationChange}
    />
  </FormField>
  <FormField
    label="仓库类型"
    required
    invalid={configurationAttempted && !(values.provider ?? '').trim()}
  >
    <DropdownSelect
      bind:value={values.provider}
      options={providerOptions}
      placeholder="请选择仓库类型"
      ariaLabel="仓库类型"
      invalid={configurationAttempted && !(values.provider ?? '').trim()}
      on:change={onConfigurationChange}
    />
  </FormField>
  <FormField
    label="命名空间"
    required
    invalid={configurationAttempted && !(values.namespace ?? '').trim()}
  >
    <TextInput
      bind:value={values.namespace}
      required
      invalid={configurationAttempted && !(values.namespace ?? '').trim()}
      placeholder="例如 team/project"
      on:input={onConfigurationChange}
    />
  </FormField>
  <FormField label="用户名">
    <TextInput
      bind:value={sensitiveValues.username}
      autocomplete="username"
      on:input={onConfigurationChange}
    />
  </FormField>
  <FormField label="密码">
    <PasswordInput
      bind:value={sensitiveValues.password}
      autocomplete="new-password"
      ariaLabel="密码"
      on:input={onConfigurationChange}
    />
  </FormField>
  <FormField label="Access Token">
    <PasswordInput
      bind:value={sensitiveValues.token}
      autocomplete="new-password"
      ariaLabel="Access Token"
      secretLabel="Access Token"
      on:input={onConfigurationChange}
    />
  </FormField>
</div>

<div class="artifact-tls-fields tls-fields-wrapper">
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
      : '当前仓库地址不是 HTTPS，TLS 客户端配置不可用。请输入 HTTPS 地址后再配置。'}
    legend="TLS 客户端配置（可选）"
    onChange={onConfigurationChange}
  />
</div>
