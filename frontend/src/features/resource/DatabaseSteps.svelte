<script lang="ts">
  import type { Resource } from '../../lib/api';
  import type {
    PostgreSQLState,
    MySQLState,
    OracleState,
    OceanBaseState
  } from './resourceDrafts';
  import { reviewStatus } from './draftConnection';

  import PostgreSQLConnectionStep from './PostgreSQLConnectionStep.svelte';
  import PostgreSQLReviewStep from './PostgreSQLReviewStep.svelte';
  import MySQLConnectionStep from './MySQLConnectionStep.svelte';
  import MySQLReviewStep from './MySQLReviewStep.svelte';
  import OracleConnectionStep from './OracleConnectionStep.svelte';
  import OracleReviewStep from './OracleReviewStep.svelte';
  import OceanBaseConnectionStep from './OceanBaseConnectionStep.svelte';
  import OceanBaseReviewStep from './OceanBaseReviewStep.svelte';
  export let resourceKind: string;
  export let resourceAddStep: number;
  export let resourceName: string;
  export let resources: Resource[];
  export let dockerMCPs: Resource[];
  export let confirmResourceWorkflow: () => void;
  export let hasSavedResourceCredential: (id: string) => boolean;
  export let postgresqlState: PostgreSQLState;
  export let mysqlState: MySQLState;
  export let oracleState: OracleState;
  export let oceanBaseState: OceanBaseState;
</script>

{#if resourceKind === 'PostgreSQL' && resourceAddStep === 2}
  <PostgreSQLConnectionStep
    accessMode={postgresqlState.accessMode}
    bind:host={postgresqlState.host}
    bind:port={postgresqlState.port}
    bind:database={postgresqlState.database}
    bind:username={postgresqlState.username}
    bind:password={postgresqlState.password}
    bind:timeoutSeconds={postgresqlState.timeoutSeconds}
    bind:mcpServerResourceId={postgresqlState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={postgresqlState.configurationAttempted}
    editing={Boolean(postgresqlState.editingResourceId)}
    credentialConfigured={hasSavedResourceCredential(
      postgresqlState.editingResourceId
    )}
    onConfigurationChange={() => (postgresqlState.draftTest = null)}
  />
{:else if resourceKind === 'PostgreSQL' && resourceAddStep === 3}
  <PostgreSQLReviewStep
    {resourceName}
    accessMode={postgresqlState.accessMode}
    host={postgresqlState.host}
    database={postgresqlState.database}
    mcpServerName={resources.find((r) => r.id === postgresqlState.mcpResourceId)
      ?.name ?? ''}
    credentialConfigured={Boolean(
      postgresqlState.username.trim() && postgresqlState.password
    ) || hasSavedResourceCredential(postgresqlState.editingResourceId)}
    {...reviewStatus(postgresqlState.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if resourceKind === 'MySQL' && resourceAddStep === 2}
  <MySQLConnectionStep
    accessMode={mysqlState.accessMode}
    bind:host={mysqlState.host}
    bind:port={mysqlState.port}
    bind:database={mysqlState.database}
    bind:username={mysqlState.username}
    bind:password={mysqlState.password}
    bind:timeoutSeconds={mysqlState.timeoutSeconds}
    bind:mcpServerResourceId={mysqlState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={mysqlState.configurationAttempted}
    editing={Boolean(mysqlState.editingResourceId)}
    credentialConfigured={hasSavedResourceCredential(
      mysqlState.editingResourceId
    )}
    onConfigurationChange={() => (mysqlState.draftTest = null)}
  />
{:else if resourceKind === 'MySQL' && resourceAddStep === 3}
  <MySQLReviewStep
    {resourceName}
    accessMode={mysqlState.accessMode}
    host={mysqlState.host}
    database={mysqlState.database}
    mcpServerName={resources.find((r) => r.id === mysqlState.mcpResourceId)
      ?.name ?? ''}
    credentialConfigured={Boolean(
      mysqlState.username.trim() && mysqlState.password
    ) || hasSavedResourceCredential(mysqlState.editingResourceId)}
    {...reviewStatus(mysqlState.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if resourceKind === 'Oracle' && resourceAddStep === 2}
  <OracleConnectionStep
    accessMode={oracleState.accessMode}
    bind:host={oracleState.host}
    bind:port={oracleState.port}
    bind:serviceName={oracleState.serviceName}
    bind:sid={oracleState.sid}
    bind:username={oracleState.username}
    bind:password={oracleState.password}
    bind:timeoutSeconds={oracleState.timeoutSeconds}
    bind:tls={oracleState.tls}
    bind:mcpServerResourceId={oracleState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={oracleState.configurationAttempted}
    editing={Boolean(oracleState.editingResourceId)}
    credentialConfigured={hasSavedResourceCredential(
      oracleState.editingResourceId
    )}
    onConfigurationChange={() => (oracleState.draftTest = null)}
  />
{:else if resourceKind === 'Oracle' && resourceAddStep === 3}
  <OracleReviewStep
    {resourceName}
    accessMode={oracleState.accessMode}
    host={oracleState.host}
    serviceName={oracleState.serviceName}
    sid={oracleState.sid}
    mcpServerName={resources.find((r) => r.id === oracleState.mcpResourceId)
      ?.name ?? ''}
    credentialConfigured={Boolean(
      oracleState.username.trim() && oracleState.password
    ) || hasSavedResourceCredential(oracleState.editingResourceId)}
    {...reviewStatus(oracleState.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if resourceKind === 'OceanBase' && resourceAddStep === 2}
  <OceanBaseConnectionStep
    accessMode={oceanBaseState.accessMode}
    bind:mode={oceanBaseState.mode}
    bind:host={oceanBaseState.host}
    bind:port={oceanBaseState.port}
    bind:database={oceanBaseState.database}
    bind:serviceName={oceanBaseState.serviceName}
    bind:username={oceanBaseState.username}
    bind:password={oceanBaseState.password}
    bind:timeoutSeconds={oceanBaseState.timeoutSeconds}
    bind:mcpServerResourceId={oceanBaseState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={oceanBaseState.configurationAttempted}
    editing={Boolean(oceanBaseState.editingResourceId)}
    credentialConfigured={hasSavedResourceCredential(
      oceanBaseState.editingResourceId
    )}
    onConfigurationChange={() => (oceanBaseState.draftTest = null)}
  />
{:else if resourceKind === 'OceanBase' && resourceAddStep === 3}
  <OceanBaseReviewStep
    {resourceName}
    accessMode={oceanBaseState.accessMode}
    mode={oceanBaseState.mode}
    host={oceanBaseState.host}
    database={oceanBaseState.database}
    serviceName={oceanBaseState.serviceName}
    mcpServerName={resources.find((r) => r.id === oceanBaseState.mcpResourceId)
      ?.name ?? ''}
    credentialConfigured={Boolean(
      oceanBaseState.username.trim() && oceanBaseState.password
    ) || hasSavedResourceCredential(oceanBaseState.editingResourceId)}
    {...reviewStatus(oceanBaseState.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{/if}
