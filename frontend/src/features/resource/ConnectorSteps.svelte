<script lang="ts">
  import type { Resource } from '../../lib/api';
  import type {
    KafkaState,
    RocketMQState,
    ElasticsearchState,
    RabbitMQState,
    NATSState,
    MinIOState,
    RedisState,
    NacosState
  } from './resourceDrafts';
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
  export let resourceKind: string;
  export let resourceAddStep: number;
  export let resourceName: string;
  export let resources: Resource[];
  export let dockerMCPs: Resource[];
  export let confirmResourceWorkflow: () => void;
  export let hasSavedResourceCredential: (id: string) => boolean;
  export let kafkaState: KafkaState;
  export let rocketMQState: RocketMQState;
  export let elasticsearchState: ElasticsearchState;
  export let rabbitMQState: RabbitMQState;
  export let natsState: NATSState;
  export let minIOState: MinIOState;
  export let redisState: RedisState;
  export let nacosState: NacosState;
</script>

{#if (resourceKind === 'Redis' || resourceKind === 'TongRDS') && resourceAddStep === 2}
  <RedisConnectionStep
    accessMode={redisState.accessMode}
    bind:host={redisState.host}
    bind:port={redisState.port}
    bind:database={redisState.database}
    bind:username={redisState.username}
    bind:password={redisState.password}
    bind:timeoutSeconds={redisState.timeoutSeconds}
    bind:mcpServerResourceId={redisState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={redisState.configurationAttempted}
    resourceLabel={resourceKind}
    onConfigurationChange={() => (redisState.draftTest = null)}
  />
{:else if (resourceKind === 'Redis' || resourceKind === 'TongRDS') && resourceAddStep === 3}
  <RedisReviewStep
    {resourceName}
    accessMode={redisState.accessMode}
    host={redisState.host}
    database={redisState.database}
    mcpServerName={resources.find((r) => r.id === redisState.mcpResourceId)
      ?.name ?? ''}
    credentialConfigured={Boolean(
      redisState.password.trim() ||
      hasSavedResourceCredential(redisState.editingResourceId)
    )}
    resourceLabel={resourceKind}
    {...reviewStatus(redisState.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if resourceKind === 'Nacos' && resourceAddStep === 2}
  <NacosConnectionStep
    accessMode={nacosState.accessMode}
    bind:host={nacosState.host}
    bind:port={nacosState.port}
    bind:scheme={nacosState.scheme}
    bind:contextPath={nacosState.contextPath}
    bind:username={nacosState.username}
    bind:password={nacosState.password}
    bind:accessToken={nacosState.accessToken}
    bind:timeoutSeconds={nacosState.timeoutSeconds}
    bind:mcpServerResourceId={nacosState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={nacosState.configurationAttempted}
    onConfigurationChange={() => (nacosState.draftTest = null)}
  />
{:else if resourceKind === 'Nacos' && resourceAddStep === 3}
  <NacosReviewStep
    {resourceName}
    accessMode={nacosState.accessMode}
    host={nacosState.host}
    port={nacosState.port}
    mcpServerName={resources.find((r) => r.id === nacosState.mcpResourceId)
      ?.name ?? ''}
    credentialConfigured={Boolean(
      nacosState.username.trim() ||
      nacosState.password ||
      nacosState.accessToken ||
      hasSavedResourceCredential(nacosState.editingResourceId)
    )}
    {...reviewStatus(nacosState.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{:else if resourceKind === 'Kafka' && resourceAddStep === 2}
  <KafkaConnectionStep
    accessMode={kafkaState.accessMode}
    bind:brokers={kafkaState.brokers}
    bind:tls={kafkaState.tls}
    bind:tlsServerName={kafkaState.tlsServerName}
    bind:username={kafkaState.username}
    bind:password={kafkaState.password}
    bind:timeoutSeconds={kafkaState.timeoutSeconds}
    bind:mcpServerResourceId={kafkaState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={kafkaState.configurationAttempted}
    onConfigurationChange={() => (kafkaState.draftTest = null)}
  />
{:else if resourceKind === 'Kafka' && resourceAddStep === 3}
  <KafkaReviewStep
    {resourceName}
    accessMode={kafkaState.accessMode}
    brokers={kafkaState.brokers}
    mcpServerName={resources.find((r) => r.id === kafkaState.mcpResourceId)
      ?.name ?? ''}
    {...reviewStatus(kafkaState.draftTest)}
  />
{:else if resourceKind === 'RocketMQ' && resourceAddStep === 2}
  <RocketMQConnectionStep
    accessMode={rocketMQState.accessMode}
    bind:nameServers={rocketMQState.nameServers}
    bind:brokerAddress={rocketMQState.brokerAddress}
    bind:namespace={rocketMQState.namespace}
    bind:accessKey={rocketMQState.accessKey}
    bind:secretKey={rocketMQState.secretKey}
    bind:timeoutSeconds={rocketMQState.timeoutSeconds}
    bind:mcpServerResourceId={rocketMQState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={rocketMQState.configurationAttempted}
    onConfigurationChange={() => (rocketMQState.draftTest = null)}
  />
{:else if resourceKind === 'RocketMQ' && resourceAddStep === 3}
  <RocketMQReviewStep
    {resourceName}
    accessMode={rocketMQState.accessMode}
    nameServers={parseRocketMQNameServers(rocketMQState.nameServers).join(', ')}
    mcpServerName={resources.find((r) => r.id === rocketMQState.mcpResourceId)
      ?.name ?? ''}
    {...reviewStatus(rocketMQState.draftTest)}
  />
{:else if resourceKind === 'Elasticsearch' && resourceAddStep === 2}
  <ElasticsearchConnectionStep
    accessMode={elasticsearchState.accessMode}
    bind:url={elasticsearchState.url}
    bind:username={elasticsearchState.username}
    bind:password={elasticsearchState.password}
    bind:tlsInsecure={elasticsearchState.tlsInsecure}
    bind:timeoutSeconds={elasticsearchState.timeoutSeconds}
    bind:mcpServerResourceId={elasticsearchState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={elasticsearchState.configurationAttempted}
    onConfigurationChange={() => (elasticsearchState.draftTest = null)}
  />
{:else if resourceKind === 'Elasticsearch' && resourceAddStep === 3}
  <ElasticsearchReviewStep
    {resourceName}
    accessMode={elasticsearchState.accessMode}
    url={elasticsearchState.url}
    mcpServerName={resources.find(
      (r) => r.id === elasticsearchState.mcpResourceId
    )?.name ?? ''}
    {...reviewStatus(elasticsearchState.draftTest)}
  />
{:else if resourceKind === 'RabbitMQ' && resourceAddStep === 2}
  <RabbitMQConnectionStep
    accessMode={rabbitMQState.accessMode}
    bind:url={rabbitMQState.url}
    bind:username={rabbitMQState.username}
    bind:password={rabbitMQState.password}
    bind:timeoutSeconds={rabbitMQState.timeoutSeconds}
    bind:tlsInsecure={rabbitMQState.tlsInsecure}
    bind:mcpServerResourceId={rabbitMQState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={rabbitMQState.configurationAttempted}
    onConfigurationChange={() => (rabbitMQState.draftTest = null)}
  />
{:else if resourceKind === 'RabbitMQ' && resourceAddStep === 3}
  <RabbitMQReviewStep
    {resourceName}
    accessMode={rabbitMQState.accessMode}
    url={rabbitMQState.url}
    mcpServerName={resources.find((r) => r.id === rabbitMQState.mcpResourceId)
      ?.name ?? ''}
    {...reviewStatus(rabbitMQState.draftTest)}
  />
{:else if resourceKind === 'NATS' && resourceAddStep === 2}
  <NATSConnectionStep
    accessMode={natsState.accessMode}
    bind:url={natsState.url}
    bind:monitoringURL={natsState.monitoringURL}
    bind:username={natsState.username}
    bind:password={natsState.password}
    bind:token={natsState.token}
    bind:tlsInsecure={natsState.tlsInsecure}
    bind:timeoutSeconds={natsState.timeoutSeconds}
    bind:mcpServerResourceId={natsState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={natsState.configurationAttempted}
    onConfigurationChange={() => (natsState.draftTest = null)}
  />
{:else if resourceKind === 'NATS' && resourceAddStep === 3}
  <NATSReviewStep
    {resourceName}
    accessMode={natsState.accessMode}
    url={natsState.url}
    mcpServerName={resources.find(
      (resource) => resource.id === natsState.mcpResourceId
    )?.name ?? ''}
    {...reviewStatus(natsState.draftTest)}
  />
{:else if resourceKind === 'MinIO' && resourceAddStep === 2}
  <MinIOConnectionStep
    accessMode={minIOState.accessMode}
    bind:endpoint={minIOState.endpoint}
    bind:accessKey={minIOState.accessKey}
    bind:secretKey={minIOState.secretKey}
    bind:sessionToken={minIOState.sessionToken}
    bind:region={minIOState.region}
    bind:secure={minIOState.secure}
    bind:timeoutSeconds={minIOState.timeoutSeconds}
    bind:mcpServerResourceId={minIOState.mcpResourceId}
    mcpServers={dockerMCPs}
    configurationAttempted={minIOState.configurationAttempted}
    onConfigurationChange={() => (minIOState.draftTest = null)}
  />
{:else if resourceKind === 'MinIO' && resourceAddStep === 3}
  <MinIOReviewStep
    {resourceName}
    accessMode={minIOState.accessMode}
    endpoint={minIOState.endpoint}
    mcpServerName={resources.find((r) => r.id === minIOState.mcpResourceId)
      ?.name ?? ''}
    {...reviewStatus(minIOState.draftTest)}
    onSubmit={confirmResourceWorkflow}
  />
{/if}
