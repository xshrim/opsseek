<script lang="ts">
  import type { Resource } from '../../lib/api';
  import { reviewStatus } from './draftConnection';
  import { parseRocketMQNameServers } from './resourceWorkflow';
  import KafkaConnectionStep from './KafkaConnectionStep.svelte';
  import KafkaReviewStep from './KafkaReviewStep.svelte';
  import RocketMQConnectionStep from './RocketMQConnectionStep.svelte';
  import RocketMQReviewStep from './RocketMQReviewStep.svelte';
  import ElasticsearchConnectionStep from './ElasticsearchConnectionStep.svelte';
  import ElasticsearchReviewStep from './ElasticsearchReviewStep.svelte';
  import RabbitMQConnectionStep from './RabbitMQConnectionStep.svelte';
  import RabbitMQReviewStep from './RabbitMQReviewStep.svelte';
  import NATSConnectionStep from './NATSConnectionStep.svelte';
  import NATSReviewStep from './NATSReviewStep.svelte';
  import MinIOConnectionStep from './MinIOConnectionStep.svelte';
  import MinIOReviewStep from './MinIOReviewStep.svelte';
  import RedisConnectionStep from './RedisConnectionStep.svelte';
  import RedisReviewStep from './RedisReviewStep.svelte';
  import NacosConnectionStep from './NacosConnectionStep.svelte';
  import NacosReviewStep from './NacosReviewStep.svelte';
  import type { EditorGroup } from './resourceEditorRegistry';
  export let editor: EditorGroup<'connector'>;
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

{#if (editor.kind === 'Redis' || editor.kind === 'TongRDS') && resourceAddStep === 2}
  <RedisConnectionStep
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
    resourceLabel={editor.kind}
    onConfigurationChange={resetCheck}
  />
{:else if (editor.kind === 'Redis' || editor.kind === 'TongRDS') && resourceAddStep === 3}
  <RedisReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    host={editor.state.host}
    database={editor.state.database}
    mcpServerName={serverName}
    credentialConfigured={Boolean(
      editor.state.password.trim() || savedCredential
    )}
    resourceLabel={editor.kind}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if editor.kind === 'Nacos' && resourceAddStep === 2}
  <NacosConnectionStep
    accessMode={editor.state.accessMode}
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:scheme={editor.state.scheme}
    bind:contextPath={editor.state.contextPath}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:accessToken={editor.state.accessToken}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Nacos' && resourceAddStep === 3}
  <NacosReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    host={editor.state.host}
    port={editor.state.port}
    mcpServerName={serverName}
    credentialConfigured={Boolean(
      editor.state.username.trim() ||
      editor.state.password ||
      editor.state.accessToken ||
      savedCredential
    )}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if editor.kind === 'Kafka' && resourceAddStep === 2}
  <KafkaConnectionStep
    accessMode={editor.state.accessMode}
    bind:brokers={editor.state.brokers}
    bind:tls={editor.state.tls}
    bind:tlsServerName={editor.state.tlsServerName}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Kafka' && resourceAddStep === 3}
  <KafkaReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    brokers={editor.state.brokers}
    mcpServerName={serverName}
    {...reviewStatus(editor.state.draftTest)}
  />
{:else if editor.kind === 'RocketMQ' && resourceAddStep === 2}
  <RocketMQConnectionStep
    accessMode={editor.state.accessMode}
    bind:nameServers={editor.state.nameServers}
    bind:brokerAddress={editor.state.brokerAddress}
    bind:namespace={editor.state.namespace}
    bind:accessKey={editor.state.accessKey}
    bind:secretKey={editor.state.secretKey}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'RocketMQ' && resourceAddStep === 3}
  <RocketMQReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    nameServers={parseRocketMQNameServers(editor.state.nameServers).join(', ')}
    mcpServerName={serverName}
    {...reviewStatus(editor.state.draftTest)}
  />
{:else if editor.kind === 'Elasticsearch' && resourceAddStep === 2}
  <ElasticsearchConnectionStep
    accessMode={editor.state.accessMode}
    bind:url={editor.state.url}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:tlsInsecure={editor.state.tlsInsecure}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Elasticsearch' && resourceAddStep === 3}
  <ElasticsearchReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    url={editor.state.url}
    mcpServerName={serverName}
    {...reviewStatus(editor.state.draftTest)}
  />
{:else if editor.kind === 'RabbitMQ' && resourceAddStep === 2}
  <RabbitMQConnectionStep
    accessMode={editor.state.accessMode}
    bind:url={editor.state.url}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:tlsInsecure={editor.state.tlsInsecure}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'RabbitMQ' && resourceAddStep === 3}
  <RabbitMQReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    url={editor.state.url}
    mcpServerName={serverName}
    {...reviewStatus(editor.state.draftTest)}
  />
{:else if editor.kind === 'NATS' && resourceAddStep === 2}
  <NATSConnectionStep
    accessMode={editor.state.accessMode}
    bind:url={editor.state.url}
    bind:monitoringURL={editor.state.monitoringURL}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:token={editor.state.token}
    bind:tlsInsecure={editor.state.tlsInsecure}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'NATS' && resourceAddStep === 3}
  <NATSReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    url={editor.state.url}
    mcpServerName={serverName}
    {...reviewStatus(editor.state.draftTest)}
  />
{:else if editor.kind === 'MinIO' && resourceAddStep === 2}
  <MinIOConnectionStep
    accessMode={editor.state.accessMode}
    bind:endpoint={editor.state.endpoint}
    bind:accessKey={editor.state.accessKey}
    bind:secretKey={editor.state.secretKey}
    bind:sessionToken={editor.state.sessionToken}
    bind:region={editor.state.region}
    bind:secure={editor.state.secure}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:mcpServerResourceId={editor.state.mcpResourceId}
    {mcpServers}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'MinIO' && resourceAddStep === 3}
  <MinIOReviewStep
    {resourceName}
    accessMode={editor.state.accessMode}
    endpoint={editor.state.endpoint}
    mcpServerName={serverName}
    {...reviewStatus(editor.state.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{/if}
