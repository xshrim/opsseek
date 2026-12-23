<script lang="ts">
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import Switch from '../../components/Switch.svelte';

  export let url = '';
  export let monitoringURL = '';
  export let username = '';
  export let password = '';
  export let token = '';
  export let tlsInsecure = false;
  export let timeoutSeconds = 10;
  export let configurationAttempted = false;
  export let onConfigurationChange: () => void = () => {};
</script>

<div class="docker-form-grid">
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
  <FormField label="监控地址">
    <TextInput
      bind:value={monitoringURL}
      placeholder="可选，例如 http://nats:8222"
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
  <FormField label="Token">
    <PasswordInput
      bind:value={token}
      ariaLabel="Token"
      on:input={onConfigurationChange}
    />
  </FormField>
  <div class="checkbox-field">
    <span>跳过 TLS 校验</span><Switch
      bind:checked={tlsInsecure}
      ariaLabel="跳过 TLS 校验"
      on:change={onConfigurationChange}
    />
  </div>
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
<p class="form-hint">
  监控地址仅用于读取连接摘要；未配置时，其他 NATS 与 JetStream 工具仍可使用。
</p>
