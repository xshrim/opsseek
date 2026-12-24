<script lang="ts">
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';

  export let host = '';
  export let port = 27017;
  export let authSource = 'admin';
  export let username = '';
  export let password = '';
  export let timeoutSeconds = 10;
  export let configurationAttempted = false;
  export let editing = false;
  export let credentialConfigured = false;
  export let onConfigurationChange: () => void = () => {};
  $: credentialInvalid =
    configurationAttempted && Boolean(username.trim()) !== Boolean(password);
</script>

<div class="sql-connection-fields">
  <FormField
    label="数据库主机"
    required
    invalid={configurationAttempted && !host.trim()}
  >
    <TextInput
      bind:value={host}
      required
      invalid={configurationAttempted && !host.trim()}
      on:input={onConfigurationChange}
      placeholder="例如 mongodb.example.com"
    />
  </FormField>
  <FormField label="端口" required>
    <TextInput
      type="number"
      min="1"
      max="65535"
      bind:value={port}
      required
      on:input={onConfigurationChange}
    />
  </FormField>
  <FormField
    label="数据库名"
    labelNote="该数据库用于 MongoDB 用户认证，通常是 admin。"
  >
    <TextInput
      bind:value={authSource}
      on:input={onConfigurationChange}
      placeholder="admin"
    />
  </FormField>
  <FormField label="用户名" invalid={credentialInvalid}>
    <TextInput
      bind:value={username}
      invalid={credentialInvalid}
      placeholder={editing && credentialConfigured
        ? '留空以保留已配置凭据'
        : '可选'}
      on:input={onConfigurationChange}
    />
  </FormField>
  <FormField label="密码" invalid={credentialInvalid}>
    <PasswordInput
      bind:value={password}
      placeholder={editing && credentialConfigured
        ? '留空以保留已配置凭据'
        : '可选'}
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

<style>
  .sql-connection-fields {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 12px;
  }
  @media (max-width: 640px) {
    .sql-connection-fields {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
