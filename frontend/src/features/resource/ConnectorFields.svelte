<script lang="ts">
  import KafkaConnectionStep from './KafkaConnectionStep.svelte';
  import RocketMQConnectionStep from './RocketMQConnectionStep.svelte';
  import ElasticsearchConnectionStep from './ElasticsearchConnectionStep.svelte';
  import RabbitMQConnectionStep from './RabbitMQConnectionStep.svelte';
  import NATSConnectionStep from './NATSConnectionStep.svelte';
  import MinIOConnectionStep from './MinIOConnectionStep.svelte';
  import RedisConnectionStep from './RedisConnectionStep.svelte';
  import NacosConnectionStep from './NacosConnectionStep.svelte';
  import type { EditorGroup } from './resourceEditorRegistry';
  export let editor: EditorGroup<'connector'>;

  function resetCheck() {
    editor.state.draftTest = null;
  }
</script>

{#if editor.kind === 'Redis' || editor.kind === 'TongRDS'}
  <RedisConnectionStep
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:database={editor.state.database}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    resourceLabel={editor.kind}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Nacos'}
  <NacosConnectionStep
    bind:host={editor.state.host}
    bind:port={editor.state.port}
    bind:scheme={editor.state.scheme}
    bind:contextPath={editor.state.contextPath}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:accessToken={editor.state.accessToken}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Kafka'}
  <KafkaConnectionStep
    bind:brokers={editor.state.brokers}
    bind:tls={editor.state.tls}
    bind:tlsServerName={editor.state.tlsServerName}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'RocketMQ'}
  <RocketMQConnectionStep
    accessMode={editor.state.accessMode}
    bind:nameServers={editor.state.nameServers}
    bind:brokerAddress={editor.state.brokerAddress}
    bind:namespace={editor.state.namespace}
    bind:accessKey={editor.state.accessKey}
    bind:secretKey={editor.state.secretKey}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Elasticsearch'}
  <ElasticsearchConnectionStep
    bind:url={editor.state.url}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:tlsInsecure={editor.state.tlsInsecure}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'RabbitMQ'}
  <RabbitMQConnectionStep
    bind:url={editor.state.url}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    bind:tlsInsecure={editor.state.tlsInsecure}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'NATS'}
  <NATSConnectionStep
    bind:url={editor.state.url}
    bind:monitoringURL={editor.state.monitoringURL}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:token={editor.state.token}
    bind:tlsInsecure={editor.state.tlsInsecure}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'MinIO'}
  <MinIOConnectionStep
    bind:endpoint={editor.state.endpoint}
    bind:accessKey={editor.state.accessKey}
    bind:secretKey={editor.state.secretKey}
    bind:sessionToken={editor.state.sessionToken}
    bind:region={editor.state.region}
    bind:secure={editor.state.secure}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{/if}
