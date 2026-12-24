<script lang="ts">
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import TlsCredentialFields from './TlsCredentialFields.svelte';
  import { dockerTLSValueValid } from './resourceWorkflow';

  export let brokers = '';
  export let tlsServerName = '';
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
</script>

<div class="docker-form-grid kafka-form-grid">
  <div class="kafka-broker-fields">
    <FormField
      label="Broker 地址"
      required
      invalid={configurationAttempted && !brokers.trim()}
      ><TextInput
        bind:value={brokers}
        placeholder="例如 kafka-1:9092 kafka-2:9092，多个地址用空格或逗号分隔"
        on:input={onConfigurationChange}
      /></FormField
    >
    <FormField label="TLS Server Name"
      ><TextInput
        bind:value={tlsServerName}
        on:input={onConfigurationChange}
      /></FormField
    >
  </div>
  <div class="kafka-credential-fields">
    <FormField label="用户名"
      ><TextInput
        bind:value={username}
        on:input={onConfigurationChange}
      /></FormField
    >
    <FormField label="密码"
      ><PasswordInput
        bind:value={password}
        on:input={onConfigurationChange}
        ariaLabel="密码"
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
</div>

<div class="kafka-tls-fields tls-fields-wrapper">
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
