<script lang="ts">
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import TlsCredentialFields from './TlsCredentialFields.svelte';
  import {
    dockerTLSValueValid,
    minioEndpointSupportsTLS
  } from './resourceWorkflow';

  export let endpoint = '';
  export let accessKey = '';
  export let secretKey = '';
  export let sessionToken = '';
  export let region = '';
  export let caBase64 = '';
  export let certBase64 = '';
  export let keyBase64 = '';
  export let skipTLSVerify = false;
  export let timeoutSeconds = 10;
  export let credentialConfigured = false;
  export let configurationAttempted = false;
  export let onConfigurationChange: () => void = () => {};
</script>

<div class="docker-form-grid minio-form-grid">
  <FormField
    label="服务地址"
    required
    invalid={configurationAttempted && !endpoint.trim()}
    ><TextInput
      bind:value={endpoint}
      required
      invalid={configurationAttempted && !endpoint.trim()}
      on:input={onConfigurationChange}
      placeholder="例如 https://minio.example.com:9000"
    /></FormField
  >
  <FormField label="Access Key"
    ><TextInput
      bind:value={accessKey}
      on:input={onConfigurationChange}
    /></FormField
  >
  <FormField label="Secret Key"
    ><PasswordInput
      bind:value={secretKey}
      on:input={onConfigurationChange}
      ariaLabel="Secret Key"
    /></FormField
  >
  <FormField label="Session Token"
    ><PasswordInput
      bind:value={sessionToken}
      on:input={onConfigurationChange}
      ariaLabel="Session Token"
    /></FormField
  >
  <FormField label="区域"
    ><TextInput
      bind:value={region}
      on:input={onConfigurationChange}
    /></FormField
  >
  <FormField label="超时时间（秒）"
    ><TextInput
      type="number"
      min="1"
      max="300"
      bind:value={timeoutSeconds}
      on:input={onConfigurationChange}
    /></FormField
  >
</div>

<div class="tls-fields-wrapper">
  <TlsCredentialFields
    bind:ca={caBase64}
    bind:cert={certBase64}
    bind:key={keyBase64}
    bind:skipVerify={skipTLSVerify}
    {configurationAttempted}
    {credentialConfigured}
    disabled={!minioEndpointSupportsTLS(endpoint)}
    validate={dockerTLSValueValid}
    help={minioEndpointSupportsTLS(endpoint)
      ? 'CA 证书、客户端证书和私钥支持粘贴 PEM 文本或 Base64 编码，也支持导入 PEM 文件。客户端证书和私钥必须成对。'
      : '当前服务地址不是 HTTPS，TLS 客户端配置不可用。请输入 HTTPS 地址后再配置。'}
    legend="TLS 客户端配置（可选）"
    onChange={onConfigurationChange}
  />
</div>
