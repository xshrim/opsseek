<script lang="ts">
  import FormField from '../../components/FormField.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import DockerConnectionStep from './DockerConnectionStep.svelte';
  import KubernetesConnectionStep from './KubernetesConnectionStep.svelte';
  import HostConnectionStep from './HostConnectionStep.svelte';
  import type { EditorGroup } from './resourceEditorRegistry';

  export let editor: EditorGroup<'managed'>;
  export let savedCredential: boolean;
  function resetCheck() {
    editor.state.draftTest = null;
  }
</script>

{#if editor.kind === 'Docker'}
  <DockerConnectionStep
    bind:daemonType={editor.state.daemonType}
    bind:namespace={editor.state.namespace}
    bind:host={editor.state.host}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:caBase64={editor.state.caBase64}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    configurationAttempted={editor.state.configurationAttempted}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Kubernetes'}
  <KubernetesConnectionStep
    bind:connectionMode={editor.state.connectionMode}
    bind:server={editor.state.server}
    bind:caBase64={editor.state.caBase64}
    bind:token={editor.state.token}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:kubeconfig={editor.state.kubeconfig}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    configurationAttempted={editor.state.configurationAttempted}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{:else}
  {#if editor.kind !== 'Host'}
    <div class="docker-form-grid proxy-settings">
      <FormField label="服务单元名" required
        ><TextInput
          bind:value={editor.state.serviceName}
          placeholder="nginx"
          required
        /></FormField
      >
      <FormField label="主配置文件" required
        ><TextInput bind:value={editor.state.configPath} required /></FormField
      >
      <FormField
        label="Stub 状态地址"
        labelNote="仅支持目标机回环地址。未启用 stub_status 时留空。"
        ><TextInput
          bind:value={editor.state.stubURL}
          placeholder="127.0.0.1:8080/status"
        /></FormField
      >
      <FormField label="访问日志" required
        ><TextInput bind:value={editor.state.accessLog} required /></FormField
      >
      <FormField label="错误日志" required
        ><TextInput bind:value={editor.state.errorLog} required /></FormField
      >
    </div>
  {/if}
  <HostConnectionStep
    proxy={editor.kind !== 'Host'}
    accessMode={editor.state.accessMode}
    connectionOverride={editor.state.connectionOverride}
    mcpServerResourceId={editor.state.mcpResourceId}
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:username={editor.state.username}
    bind:authMethod={editor.state.authMethod}
    bind:password={editor.state.password}
    bind:privateKey={editor.state.privateKey}
    bind:passphrase={editor.state.passphrase}
    bind:knownHosts={editor.state.knownHosts}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{/if}

<style>
  .proxy-settings {
    margin-bottom: 12px;
  }
</style>
