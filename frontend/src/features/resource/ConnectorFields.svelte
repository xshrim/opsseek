<script lang="ts">
  import KafkaConnectionStep from './KafkaConnectionStep.svelte';
  import RocketMQConnectionStep from './RocketMQConnectionStep.svelte';
  import ElasticsearchConnectionStep from './ElasticsearchConnectionStep.svelte';
  import RabbitMQConnectionStep from './RabbitMQConnectionStep.svelte';
  import NATSConnectionStep from './NATSConnectionStep.svelte';
  import MinIOConnectionStep from './MinIOConnectionStep.svelte';
  import RedisConnectionStep from './RedisConnectionStep.svelte';
  import NacosConnectionStep from './NacosConnectionStep.svelte';
  import ObservabilityConnectionStep from './ObservabilityConnectionStep.svelte';
  import type { EditorGroup } from './resourceEditorRegistry';
  export let editor: EditorGroup<'connector'>;
  export let credentialConfigured = false;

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
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:accessToken={editor.state.accessToken}
    bind:caBase64={editor.state.caBase64}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'Kafka'}
  <KafkaConnectionStep
    bind:brokers={editor.state.brokers}
    bind:tlsServerName={editor.state.tlsServerName}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:caBase64={editor.state.caBase64}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    {credentialConfigured}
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
    bind:caBase64={editor.state.caBase64}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    {credentialConfigured}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if editor.kind === 'RabbitMQ'}
  <RabbitMQConnectionStep
    bind:url={editor.state.url}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:caBase64={editor.state.caBase64}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    {credentialConfigured}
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
    bind:caBase64={editor.state.caBase64}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    {credentialConfigured}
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
    bind:caBase64={editor.state.caBase64}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    {credentialConfigured}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{:else if ['Prometheus', 'Loki', 'Tempo', 'Jaeger', 'Skywalking', 'Alertmanager'].includes(editor.kind)}
  <ObservabilityConnectionStep
    kind={editor.kind}
    bind:url={editor.state.url}
    bind:tenantId={editor.state.tenantId}
    bind:accessToken={editor.state.accessToken}
    bind:username={editor.state.username}
    bind:password={editor.state.password}
    bind:caBase64={editor.state.caBase64}
    bind:certBase64={editor.state.certBase64}
    bind:keyBase64={editor.state.keyBase64}
    bind:skipTLSVerify={editor.state.skipTLSVerify}
    bind:timeoutSeconds={editor.state.timeoutSeconds}
    {credentialConfigured}
    configurationAttempted={editor.state.configurationAttempted}
    onConfigurationChange={resetCheck}
  />
{/if}
