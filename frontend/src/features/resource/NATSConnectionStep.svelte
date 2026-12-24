<script lang="ts">
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import TlsCredentialFields from './TlsCredentialFields.svelte';
  import { dockerTLSValueValid } from './resourceWorkflow';

  export let url = '';
  export let monitoringURL = '';
  export let username = '';
  export let password = '';
  export let token = '';
  export let caBase64 = '';
  export let certBase64 = '';
  export let keyBase64 = '';
  export let skipTLSVerify = false;
  export let timeoutSeconds = 10;
  export let credentialConfigured = false;
  export let configurationAttempted = false;
  export let onConfigurationChange: () => void = () => {};
</script>

<div class="docker-form-grid nats-form-grid">
  <FormField
    label="NATS 地址"
    required
    invalid={configurationAttempted && !url.trim()}
  >
    <TextInput
      bind:value={url}
      placeholder="例如 nats://nats:4222 或 tls://nats.example.com:4222"
      on:input={onConfigurationChange}
    />
  </FormField>
  <FormField
    label="监控地址"
    labelNote="仅用于读取连接摘要；未配置时，其他 NATS 与 JetStream 工具仍可使用。"
  >
    <TextInput
      bind:value={monitoringURL}
      placeholder="可选，例如 http://nats:8222"
      on:input={onConfigurationChange}
    />
  </FormField>
  <FormField label="Token">
    <PasswordInput
      bind:value={token}
      ariaLabel="Token"
      on:input={onConfigurationChange}
    />
  </FormField>
  <FormField label="用户名">
    <TextInput bind:value={username} on:input={onConfigurationChange} />
  </FormField>
  <FormField label="密码">
    <PasswordInput
      bind:value={password}
      ariaLabel="密码"
      on:input={onConfigurationChange}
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

<div class="nats-tls-fields tls-fields-wrapper">
  <TlsCredentialFields
    bind:ca={caBase64}
    bind:cert={certBase64}
    bind:key={keyBase64}
    bind:skipVerify={skipTLSVerify}
    {configurationAttempted}
    {credentialConfigured}
    validate={dockerTLSValueValid}
    help="CA 证书、客户端证书和私钥支持粘贴 PEM 文本或 Base64 编码，也支持导入 PEM 文件。客户端证书和私钥必须成对。"
    legend="TLS 客户端配置（可选）"
    onChange={onConfigurationChange}
  />
</div>
