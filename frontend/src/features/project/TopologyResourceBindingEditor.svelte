<script lang="ts">
  import DependencyDirectionPicker from './DependencyDirectionPicker.svelte';
  import FormField from '../../components/FormField.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import type {
    Application,
    DependencyDirection,
    Resource
  } from '../../lib/api';
  import { databaseBindingFields } from './databaseBindingFields';

  export let application: Application;
  export let resource: Resource;
  export let dependencyId = '';
  export let onSave: (input: {
    applicationId: string;
    resourceId: string;
    dependencyId?: string;
    dependencyKind: string;
    values: Record<string, string>;
    direction: DependencyDirection;
  }) => Promise<void>;
  export let onCancel: () => void;

  const dependencyKindByResourceKind: Record<string, string> = {
    Database: 'database',
    MySQL: 'database',
    PostgreSQL: 'database',
    PostgreSQLCompatible: 'database',
    Oracle: 'database',
    OceanBase: 'database',
    MongoDB: 'database',
    TongRDS: 'database',
    Redis: 'cache',
    Kafka: 'messaging',
    RocketMQ: 'messaging',
    NATS: 'messaging',
    RabbitMQ: 'messaging',
    Nacos: 'configuration',
    MinIO: 'storage'
  };
  const dependencyKind =
    application.dependencies.find((item) => item.id === dependencyId)
      ?.dependency_kind ??
    dependencyKindByResourceKind[resource.kind] ??
    'other';
  const existing = application.dependencies.find(
    (item) => item.id === dependencyId
  );
  let values = { ...(existing?.binding ?? {}) } as Record<string, string>;
  let direction: DependencyDirection = existing?.direction ?? 'forward';
  let saving = false;
  let error = '';

  function fields() {
    if (dependencyKind === 'database')
      return databaseBindingFields(
        resource.kind,
        String(resource.config?.mode ?? '')
      );
    if (dependencyKind === 'messaging')
      return [
        {
          key: 'topic',
          label: 'Topic / 队列',
          placeholder: '例如 orders.events'
        },
        {
          key: 'group',
          label: '消费组（可选）',
          placeholder: '例如 orders-service'
        }
      ];
    if (dependencyKind === 'cache')
      return [
        { key: 'database', label: '数据库编号', placeholder: '例如 0' },
        {
          key: 'key_prefix',
          label: 'Key 前缀（可选）',
          placeholder: '例如 orders:'
        }
      ];
    if (dependencyKind === 'configuration')
      return [
        { key: 'namespace', label: '命名空间', placeholder: '例如 production' },
        {
          key: 'data_id',
          label: '配置文件 / Data ID',
          placeholder: '例如 application.yaml'
        },
        {
          key: 'group',
          label: '分组（可选）',
          placeholder: '例如 DEFAULT_GROUP'
        }
      ];
    if (dependencyKind === 'repository')
      return [
        {
          key: 'directory',
          label: '关联目录（可选）',
          placeholder: '例如 services/orders'
        },
        { key: 'branch', label: '分支（可选）', placeholder: '例如 main' },
        {
          key: 'commit_id',
          label: 'Commit ID（可选）',
          placeholder: '输入完整或缩写的 commit ID'
        }
      ];
    if (dependencyKind === 'storage')
      return [
        { key: 'bucket', label: 'Bucket', placeholder: '例如 production' },
        {
          key: 'prefix',
          label: '对象前缀（可选）',
          placeholder: '例如 orders/'
        }
      ];
    if (dependencyKind === 'registry')
      return [
        {
          key: 'namespace',
          label: '命名空间（可选）',
          placeholder: '例如 production'
        }
      ];
    if (dependencyKind === 'observability')
      return [
        {
          key: 'target',
          label: '对象标识（可选）',
          placeholder: '例如 orders-api'
        }
      ];
    return [
      {
        key: 'object',
        label: '对象（可选）',
        placeholder: '输入应用使用的对象'
      }
    ];
  }

  async function submit() {
    saving = true;
    error = '';
    try {
      await onSave({
        applicationId: application.id,
        resourceId: resource.id,
        ...(dependencyId ? { dependencyId } : {}),
        dependencyKind,
        values,
        direction
      });
    } catch (cause) {
      error = cause instanceof Error ? cause.message : '保存资源关联失败';
    } finally {
      saving = false;
    }
  }
</script>

<section class="panel topology-relation-editor" aria-label="编辑资源关联">
  <header>
    <strong>编辑关联</strong>
    <div class="modal-dialog-actions">
      <button
        class="secondary"
        type="button"
        disabled={saving}
        on:click={onCancel}>取消</button
      >
      <button class="primary" type="button" disabled={saving} on:click={submit}
        >{saving ? '保存中…' : '保存'}</button
      >
    </div>
  </header>
  <div class="topology-relation-fields">
    <DependencyDirectionPicker
      source={application.name}
      target={resource.name}
      bind:value={direction}
      disabled={saving}
    />
    {#each fields() as field (field.key)}
      <FormField label={field.label}>
        <TextInput
          value={values[field.key] ?? ''}
          placeholder={field.placeholder}
          on:value={(event) =>
            (values = { ...values, [field.key]: String(event.detail) })}
        />
      </FormField>
    {/each}
    {#if error}<p class="topology-relation-error">{error}</p>{/if}
  </div>
</section>

<style>
  .topology-relation-editor {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 16px;
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  .modal-dialog-actions {
    display: flex;
    gap: 8px;
  }
  header strong {
    font-size: 15px;
  }
  .topology-relation-fields {
    display: grid;
    gap: 12px;
  }
  .topology-relation-error {
    margin: 0;
    color: var(--theme-danger);
  }
</style>
