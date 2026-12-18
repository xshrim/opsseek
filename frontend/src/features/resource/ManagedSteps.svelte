<script lang="ts">
  import type { Resource } from '../../lib/api';
  import { reviewStatus } from './draftConnection';
  import DockerConnectionStep from './DockerConnectionStep.svelte';
  import DockerReviewStep from './DockerReviewStep.svelte';
  import KubernetesConnectionStep from './KubernetesConnectionStep.svelte';
  import KubernetesReviewStep from './KubernetesReviewStep.svelte';
  import HostConnectionStep from './HostConnectionStep.svelte';
  import HostReviewStep from './HostReviewStep.svelte';
  import type { EditorGroup } from './resourceEditorRegistry';
  export let subtype: string;
  export let scopeSummary: string;
  export let labelsConfigured: boolean;
  export let onAddMCP: () => void;

  export let editor: EditorGroup<'managed'>;
  export let resourceAddStep: number;
  export let resourceName: string;
  export let mcpServers: Resource[];
  export let savedCredential: boolean;
  export let confirmResourceWorkflow: () => void;
  $: serverName =
    mcpServers.find((server) => server.id === editor.state.mcpResourceId)
      ?.name ?? '';
  function resetCheck() {
    editor.state.draftTest = null;
  }
</script>

{#if editor.kind === 'Docker' && resourceAddStep === 2}
  <DockerConnectionStep
    accessMode={editor.state.accessMode}
    bind:daemonType={editor.state.daemonType}
    bind:namespace={editor.state.namespace}
    bind:host={editor.state.host}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:caBase64={editor.state.caBase64}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    bind:connectionOverride={editor.state.agentConnectionOverride}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    allowAddMCP={!editor.state.editingResourceId}
    configurationAttempted={editor.state.configurationAttempted}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
    {onAddMCP}
  />
{:else if editor.kind === 'Docker' && resourceAddStep === 3}
  <DockerReviewStep
    accessMode={editor.state.accessMode}
    connectionOverride={editor.state.agentConnectionOverride}
    host={editor.state.host}
    skipTLSVerify={editor.state.skipTLSVerify}
    mcpServerName={serverName}
    credentialConfigured={savedCredential ||
      Boolean(
        editor.state.caBase64.trim() ||
        editor.state.certBase64.trim() ||
        editor.state.keyBase64.trim()
      )}
    {scopeSummary}
    {labelsConfigured}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if editor.kind === 'Kubernetes' && resourceAddStep === 2}
  <KubernetesConnectionStep
    isAgent={subtype === 'Agent'}
    bind:connectionOverride={editor.state.connectionOverride}
    bind:connectionMode={editor.state.connectionMode}
    bind:server={editor.state.server}
    bind:caBase64={editor.state.caBase64}
    bind:token={editor.state.token}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:kubeconfig={editor.state.kubeconfig}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    allowAddMCP={!editor.state.editingResourceId}
    configurationAttempted={editor.state.configurationAttempted}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
    {onAddMCP}
  />
{:else if editor.kind === 'Kubernetes' && resourceAddStep === 3}
  <KubernetesReviewStep
    {resourceName}
    isAgent={subtype === 'Agent'}
    connectionOverride={editor.state.connectionOverride}
    connectionMode={editor.state.connectionMode}
    server={editor.state.server}
    mcpServerName={serverName}
    credentialConfigured={savedCredential ||
      Boolean(
        editor.state.kubeconfig.trim() ||
        editor.state.token.trim() ||
        editor.state.caBase64.trim() ||
        editor.state.certBase64.trim() ||
        editor.state.keyBase64.trim()
      )}
    {scopeSummary}
    {labelsConfigured}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if editor.kind === 'Host' && resourceAddStep === 2}
  <HostConnectionStep
    accessMode={editor.state.accessMode}
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:username={editor.state.username}
    bind:authMethod={editor.state.authMethod}
    bind:password={editor.state.password}
    bind:privateKey={editor.state.privateKey}
    bind:passphrase={editor.state.passphrase}
    bind:knownHosts={editor.state.knownHosts}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    bind:connectionOverride={editor.state.connectionOverride}
    {mcpServers}
    allowAddMCP={!editor.state.editingResourceId}
    configurationAttempted={editor.state.configurationAttempted}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
    {onAddMCP}
  />
{:else if editor.kind === 'Host' && resourceAddStep === 3}
  <HostReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    connectionOverride={editor.state.connectionOverride}
    host={editor.state.host}
    authMethod={editor.state.authMethod}
    credentialConfigured={savedCredential ||
      Boolean(
        editor.state.password.trim() ||
        editor.state.privateKey.trim() ||
        editor.state.knownHosts.trim()
      )}
    mcpServerName={serverName}
    {scopeSummary}
    {labelsConfigured}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{/if}
