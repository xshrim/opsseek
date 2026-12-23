<script lang="ts">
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
{:else if editor.kind === 'Host'}
  <HostConnectionStep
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
