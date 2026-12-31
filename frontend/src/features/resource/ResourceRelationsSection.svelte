<script lang="ts">
  import { X } from 'lucide-svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import type { Relation, Resource, TopologyNode } from '../../lib/api';

  import { onMount, onDestroy } from 'svelte';
  import { loadResourceRelations } from './resourceData';
  import {
    createResourceRelation,
    removeResourceRelation,
    describeResourceError
  } from './resourceActions';
  export let resource: Resource;
  export let resources: Resource[] = [];
  export let busy = false;
  export let onNotice: (message: string) => void;
  export let onError: (message: string) => void;
  let relationBusy = false;
  let target = '';
  let relationType = 'depends_on';
  let relations: Relation[] = [];
  let topology: TopologyNode[] = [];
  const controller = new AbortController();
  onDestroy(() => controller.abort());
  onMount(() => {
    void load();
  });
  async function load() {
    relationBusy = true;
    try {
      const result = await loadResourceRelations(
        resource.id,
        controller.signal
      );
      if (!controller.signal.aborted) ({ relations, topology } = result);
    } catch (error) {
      if (!controller.signal.aborted)
        onError(describeResourceError(error, '资源关系加载失败'));
    } finally {
      relationBusy = false;
    }
  }
  async function change(relation?: Relation) {
    if (busy || relationBusy || (!relation && !target)) return;
    relationBusy = true;
    try {
      if (relation) await removeResourceRelation(resource.id, relation);
      else await createResourceRelation(resource.id, target, relationType);
      if (controller.signal.aborted) return;
      if (!relation) target = '';
      onNotice(relation ? '资源关系已删除' : '资源关系已建立');
      await load();
    } catch (error) {
      if (!controller.signal.aborted)
        onError(describeResourceError(error, '资源关系更新失败'));
    } finally {
      relationBusy = false;
    }
  }
  $: targetOptions = resources
    .filter((item) => item.id !== resource.id)
    .map((item) => ({ value: item.id, label: `${item.name} · ${item.kind}` }));
  const relationOptions = [
    { value: 'depends_on', label: 'depends_on' },
    { value: 'contains', label: 'contains' },
    { value: 'deployed_on', label: 'deployed_on' },
    { value: 'exposes', label: 'exposes' },
    { value: 'uses_provider', label: 'uses_provider' }
  ];
</script>

<div class="relation-section">
  <div class="subheading">
    <h3>关系与拓扑</h3>
    <span>{relations.length} 条关系 · {topology.length} 个节点</span>
  </div>
  <form class="relation-form" on:submit|preventDefault={() => change()}>
    <FormField label="目标资源" required asLabel={false}
      ><DropdownSelect
        bind:value={target}
        options={targetOptions}
        placeholder="选择目标资源"
        ariaLabel="目标资源"
      /></FormField
    >
    <DropdownSelect
      bind:value={relationType}
      options={relationOptions}
      ariaLabel="关系类型"
    />
    <button class="secondary" disabled={busy || relationBusy}>建立关系</button>
  </form>
  {#if relations.length}<div class="relation-list">
      {#each relations as relation}
        {@const relatedId =
          relation.source_resource_id === resource.id
            ? relation.target_resource_id
            : relation.source_resource_id}
        <div class="relation-row">
          <span
            ><strong>{relation.relation_type}</strong><small
              >{resources.find((item) => item.id === relatedId)?.name ??
                '关联资源'}</small
            ></span
          ><button
            class="icon-button delete-action"
            type="button"
            data-tooltip="删除关系"
            aria-label="删除关系"
            disabled={busy || relationBusy}
            on:click={() => change(relation)}
            ><X size={15} aria-hidden="true" /></button
          >
        </div>
      {/each}
    </div>{/if}
  {#if topology.length}<div class="topology-list">
      {#each topology as node}<span
          class="topology-node"
          style={`--depth: ${node.depth}`}
          >{node.depth} · {node.resource.name}</span
        >{/each}
    </div>{/if}
</div>
