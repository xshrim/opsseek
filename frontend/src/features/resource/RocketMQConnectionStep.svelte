<script lang="ts">
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import { parseRocketMQNameServers } from './resourceWorkflow';

  export let accessMode: 'direct' | 'agent' = 'direct';
  export let nameServers = '';
  export let brokerAddress = '';
  export let namespace = '';
  export let accessKey = '';
  export let secretKey = '';
  export let timeoutSeconds = 10;
  export let configurationAttempted = false;
  export let onConfigurationChange: () => void = () => {};

  $: nameServersInvalid =
    configurationAttempted &&
    (accessMode === 'direct' || Boolean(nameServers.trim())) &&
    !parseRocketMQNameServers(nameServers).length;
</script>

<div class="docker-form-grid">
  <FormField
    label="NameServer 地址"
    className="rocketmq-nameserver-field"
    required={accessMode === 'direct'}
    invalid={nameServersInvalid}
    ><TextInput
      bind:value={nameServers}
      required={accessMode === 'direct'}
      invalid={nameServersInvalid}
      placeholder="多个 NameServer 地址用空格或逗号分隔"
      on:input={onConfigurationChange}
    /></FormField
  >
  <FormField label="Broker 地址"
    ><TextInput
      bind:value={brokerAddress}
      placeholder="例如 broker-a:10911"
      on:input={onConfigurationChange}
    /></FormField
  >
  <FormField label="Namespace"
    ><TextInput
      bind:value={namespace}
      placeholder="可选"
      on:input={onConfigurationChange}
    /></FormField
  >
  <FormField label="Access Key"
    ><TextInput
      bind:value={accessKey}
      on:input={onConfigurationChange}
    /></FormField
  >
  <FormField label="Secret Key"
    ><PasswordInput
      bind:value={secretKey}
      ariaLabel="Secret Key"
      on:input={onConfigurationChange}
    /></FormField
  >
  <FormField label="超时时间（秒）"
    ><TextInput
      type="number"
      min="1"
      max="300"
      bind:value={timeoutSeconds}
      on:input={onConfigurationChange}
    /></FormField
  >
</div>
