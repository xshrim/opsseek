<script lang="ts">
  import type { Resource } from '../../lib/api';
  import { reviewStatus } from './draftConnection';

  import PostgreSQLConnectionStep from './PostgreSQLConnectionStep.svelte';
  import PostgreSQLReviewStep from './PostgreSQLReviewStep.svelte';
  import MySQLConnectionStep from './MySQLConnectionStep.svelte';
  import MySQLReviewStep from './MySQLReviewStep.svelte';
  import OracleConnectionStep from './OracleConnectionStep.svelte';
  import OracleReviewStep from './OracleReviewStep.svelte';
  import OceanBaseConnectionStep from './OceanBaseConnectionStep.svelte';
  import OceanBaseReviewStep from './OceanBaseReviewStep.svelte';
  import type { EditorGroup } from './resourceEditorRegistry';
  export let editor: EditorGroup<'database'>;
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

{#if editor.kind === 'PostgreSQL' && resourceAddStep === 2}
  <PostgreSQLConnectionStep
    accessMode={editor.state.accessMode}
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:database={editor.state.database}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    editing={Boolean(editor.state.editingResourceId)}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'PostgreSQL' && resourceAddStep === 3}
  <PostgreSQLReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    host={editor.state.host}
    database={editor.state.database}
    mcpServerName={serverName}
    credentialConfigured={Boolean(
      editor.state.username.trim() && editor.state.password
    ) || savedCredential}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if editor.kind === 'MySQL' && resourceAddStep === 2}
  <MySQLConnectionStep
    accessMode={editor.state.accessMode}
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:database={editor.state.database}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    editing={Boolean(editor.state.editingResourceId)}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'MySQL' && resourceAddStep === 3}
  <MySQLReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    host={editor.state.host}
    database={editor.state.database}
    mcpServerName={serverName}
    credentialConfigured={Boolean(
      editor.state.username.trim() && editor.state.password
    ) || savedCredential}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if editor.kind === 'Oracle' && resourceAddStep === 2}
  <OracleConnectionStep
    accessMode={editor.state.accessMode}
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:serviceName={editor.state.serviceName}
    bind:sid={editor.state.sid}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:tls={editor.state.tls}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    editing={Boolean(editor.state.editingResourceId)}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Oracle' && resourceAddStep === 3}
  <OracleReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    host={editor.state.host}
    serviceName={editor.state.serviceName}
    sid={editor.state.sid}
    mcpServerName={serverName}
    credentialConfigured={Boolean(
      editor.state.username.trim() && editor.state.password
    ) || savedCredential}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if editor.kind === 'OceanBase' && resourceAddStep === 2}
  <OceanBaseConnectionStep
    accessMode={editor.state.accessMode}
    bind:mode={editor.state.mode}
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:database={editor.state.database}
    bind:serviceName={editor.state.serviceName}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    editing={Boolean(editor.state.editingResourceId)}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'OceanBase' && resourceAddStep === 3}
  <OceanBaseReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    mode={editor.state.mode}
    host={editor.state.host}
    database={editor.state.database}
    serviceName={editor.state.serviceName}
    mcpServerName={serverName}
    credentialConfigured={Boolean(
      editor.state.username.trim() && editor.state.password
    ) || savedCredential}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{/if}
