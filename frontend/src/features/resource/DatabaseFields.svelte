<script lang="ts">
  import SqlConnectionFields from './SqlConnectionFields.svelte';
  import MongoDBConnectionStep from './MongoDBConnectionStep.svelte';
  import OracleConnectionStep from './OracleConnectionStep.svelte';
  import OceanBaseConnectionStep from './OceanBaseConnectionStep.svelte';
  import type { EditorGroup } from './resourceEditorRegistry';
  export let editor: EditorGroup<'database'>;
  export let savedCredential: boolean;
  function resetCheck() {
    editor.state.draftTest = null;
  }
</script>

{#if editor.kind === 'PostgreSQL' || editor.kind === 'MySQL'}
  <SqlConnectionFields
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:database={editor.state.database}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    editing={Boolean(editor.state.editingResourceId)}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'MongoDB'}
  <MongoDBConnectionStep
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:authSource={editor.state.authSource}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    editing={Boolean(editor.state.editingResourceId)}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Oracle'}
  <OracleConnectionStep
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:serviceName={editor.state.serviceName}
    bind:sid={editor.state.sid}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:tls={editor.state.tls}
    configurationAttempted={editor.state.configurationAttempted}
    editing={Boolean(editor.state.editingResourceId)}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'OceanBase'}
  <OceanBaseConnectionStep
    bind:mode={editor.state.mode}
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:database={editor.state.database}
    bind:serviceName={editor.state.serviceName}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    editing={Boolean(editor.state.editingResourceId)}
    credentialConfigured={savedCredential}
    onConfigurationChange={resetCheck}
  />
{/if}
