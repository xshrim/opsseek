<script lang="ts">
  import { collaborationOptions } from '../../lib/collaboration';
  import { changedFields } from '../../lib/changes';
  import { scopeContains, type ScopeChoice } from '../../lib/scope';
  import { tick } from 'svelte';
  import {
    providerModelGroups,
    defaultProviderModel
  } from '../../lib/workspace';
  import { applicationRuntimeLabel } from '../../lib/applicationRuntime';
  import InspectionSchedule from './InspectionSchedule.svelte';
  import { describePlan } from './inspectionSchedule';
  import InspectionDebug from './InspectionDebug.svelte';
  import MarkdownEditor from '../../components/MarkdownEditor.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import InspectionTargets from './InspectionTargets.svelte';
  import { labelEntries, parseLabels } from './inspectionTargets';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import {
    api,
    type Application,
    type ExpertCatalogItem,
    type ExpertGroupCatalogItem,
    type InspectionTask,
    type Project,
    type Resource,
    type SkillCatalogItem,
    type Team
  } from '../../lib/api';

  import { onMount, onDestroy } from 'svelte';
  import { CalendarClock, ChevronDown, ChevronRight } from 'lucide-svelte';
  export let editingTask: InspectionTask | undefined;
  export let ownerOptions: {
    value: string;
    label: string;
    description: string;
  }[];
  export let onClose: () => void;
  export let onSaved: (status: string) => void;
  export let describeError: (error: unknown, fallback: string) => string;
  export let canExecute: Set<string>;
  export let scopeId = '';
  export let scopes: ScopeChoice[] = [];
  export let executableTargets: Resource[] = [];
  export let teams: Team[] = [];
  export let projects: Project[] = [];

  export let scopeName: (id: string) => string;
  export let onError: (message: string) => void;

  let scopeMessage = '';
  let owner =
    editingTask?.scope_id ??
    ownerOptions.find((o) => o.value === scopeId)?.value ??
    ownerOptions[0]?.value ??
    '';
  const editingId = editingTask?.id;
  let refreshVersions = false;
  let disposed = false;
  onDestroy(() => {
    disposed = true;
    modelGeneration++;
  });
  onMount(() => {
    void loadModels();
  });
  let name = editingTask?.name ?? '';
  let description = editingTask?.description ?? '';
  let scheduleOpen = false;
  let cron = editingTask?.cron ?? '0 * * * *';
  let targetScopeIds = editingTask?.target_scope_ids ?? [];
  let targetIds = editingTask?.target_resource_ids ?? [];
  let applicationIds = editingTask?.target_application_ids ?? [];
  let selectedTargets = [
    ...targetScopeIds.map((id) => 'scope:' + id),
    ...targetIds.map((id) => 'resource:' + id),
    ...applicationIds.map((id) => 'application:' + id)
  ];
  let expertId = editingTask?.expert_id ?? '';
  let expertGroupId = editingTask?.expert_group_id ?? '';
  let expertChoice = expertId
    ? 'expert:' + expertId
    : expertGroupId
      ? 'group:' + expertGroupId
      : '';
  let providerId = editingTask?.provider_id ?? '';
  let modelName = editingTask?.model_name ?? '';
  let skillId = editingTask?.skill_id ?? '';
  let taskLabels = labelEntries(editingTask?.labels);
  $: parsedTask = parseLabels(taskLabels);
  $: invalidLabels = Boolean(parsedTask.error);
  let timeoutSeconds = editingTask?.timeout_seconds ?? 300;
  let retries = editingTask?.retries ?? 1;
  const levels = collaborationOptions.map((option) => ({
    ...option,
    value: String(option.value)
  }));
  let collaboration = String(editingTask?.collaboration ?? 2);
  let maxToolCalls = editingTask?.max_tool_calls ?? 64;
  let maxTokens = editingTask?.max_tokens ?? 1000000;
  let providers: ReturnType<typeof providerModelGroups> = [];
  let modelsLoading = false;
  let modelsError = false;
  let modelGeneration = 0;
  $: unavailableModel =
    Boolean(providerId) &&
    !providers.some(
      (p) =>
        p.value === providerId && p.options.some((m) => m.value === modelName)
    );

  let localSkills: SkillCatalogItem[] = [];
  let localExperts: ExpertCatalogItem[] = [];
  let localGroups: ExpertGroupCatalogItem[] = [];
  let localApps: Application[] = [];
  $: missingRequired =
    invalidLabels ||
    !name.trim() ||
    !cron.trim() ||
    !owner ||
    !modelName ||
    !providerId ||
    modelsLoading ||
    unavailableModel;
  async function loadModels(changed = false) {
    const generation = ++modelGeneration;
    modelsLoading = true;
    modelsError = false;
    scopeMessage = '';
    providers = [];
    const id = owner;
    const [models, apps, availableSkills, availableExperts, availableGroups] =
      await Promise.allSettled([
        api.availableProviders(id, 'inspection'),
        api.inspectionApplications(id),
        api.skillOptions(id),
        api.expertOptions(id),
        api.expertGroupOptions(id)
      ]);
    if (generation !== modelGeneration) return;
    if (models.status === 'fulfilled')
      providers = providerModelGroups(models.value);
    else modelsError = true;
    localApps = apps.status === 'fulfilled' ? apps.value : [];
    localSkills =
      availableSkills.status === 'fulfilled' ? availableSkills.value : [];
    localExperts =
      availableExperts.status === 'fulfilled' ? availableExperts.value : [];
    localGroups =
      availableGroups.status === 'fulfilled' ? availableGroups.value : [];
    if (
      [apps, availableSkills, availableExperts, availableGroups].some(
        (r) => r.status === 'rejected'
      )
    )
      scopeMessage = '部分选项加载失败，请检查权限或重试。';
    await tick();
    if (generation !== modelGeneration) return;
    if (changed) {
      const removed: string[] = [];
      if (unavailableModel) {
        providerId = '';
        modelName = '';
        removed.push('巡检模型');
      }
      const valid = selectedTargets.filter((v) =>
        targetOptions.some((t) => t.value === v)
      );
      if (valid.length !== selectedTargets.length) {
        updateTargets(valid);
        removed.push('巡检目标');
      }
      if (skillId && !skillOptions.some((o) => o.value === skillId)) {
        skillId = '';
        removed.push('技能');
      }
      if (
        expertChoice &&
        !expertChoiceOptions.some((o) => o.value === expertChoice)
      ) {
        updateExpertChoice('');
        removed.push('专家（组）');
      }
      if (removed.length)
        scopeMessage +=
          '新范围内已移除不可用的' + removed.join('、') + '，请重新确认。';
    }
    if (!providerId && models.status === 'fulfilled') {
      ({ providerId, modelName } = defaultProviderModel(models.value));
    }
    modelsLoading = false;
  }
  $: hasTargets = selectedTargets.length > 0;
  $: canSaveDraft =
    !invalidLabels &&
    !!owner &&
    !!name.trim() &&
    (!editingId || editingTask?.status === 'draft');
  let busy = false;
  let debugging = false;
  let advancedOpen = false;
  const descriptionTemplate = `## 业务目标
了解所选对象当前的运行状态，生成一份有证据支撑的状态报告。

## 调查重点
根据对象类型选择可用只读工具，按业务目标选取相关资源和指标。需要逐项检查时写明对象和检查项。

## 判断口径
以实际采集结果和已知业务约束判断。没有明确阈值时不要自造阈值或将猜测当成故障。无法核实的事项和原因写入 unchecked。

## 报告格式
通知正文 content 使用简洁的中文，每个对象一行，格式为「对象名称｜当前状态｜关键指标」。证据摘要写入 evidence，知识摘要写入 knowledge，正文中不添加引用标记。

## 事件分级
按已确认的影响和紧迫性分级。无明确关注事项为信息，值得关注为提示，需要处理为警告，重大影响或紧迫风险为严重。分级依据单独写入 reason。`;
  $: expertOptions = localExperts
    .filter((item) => item.status === 'active')
    .map((item) => ({
      value: item.id,
      label: item.name,
      description: scopeName(item.scope_id)
    }));
  $: expertGroupOptions = localGroups
    .filter((item) => item.status === 'active')
    .map((item) => ({
      value: item.id,
      label: item.name,
      description: scopeName(item.scope_id)
    }));
  $: skillOptions = localSkills
    .filter((item) => item.default_version_id)
    .map((item) => ({
      value: item.id,
      label: item.name,
      description: item.description
    }));
  $: targetOptions = [
    ...selectableTeams.map((team) => ({
      value: `scope:${team.scope.id}`,
      label: team.name,
      description: '团队',
      searchFields: {
        name: team.name,
        type: '团队',
        level: '团队',
        label: Object.entries(team.labels ?? {})
          .map(([key, value]) => `${key}=${value}`)
          .join(' ')
      }
    })),
    ...selectableProjects.map((project) => ({
      value: `scope:${project.scope.id}`,
      label: project.name,
      description: '项目',
      searchFields: {
        name: project.name,
        type: '项目',
        level: '项目',
        label: Object.entries(project.labels ?? {})
          .map(([key, value]) => `${key}=${value}`)
          .join(' ')
      }
    })),
    ...executableTargets
      .filter((target) => scopeContains(scopes, owner, target.scope_id))
      .map((target) => ({
        value: `resource:${target.id}`,
        label: target.name,
        description: `资源 · ${target.kind}`,
        searchFields: {
          name: target.name,
          type: `资源 ${target.kind} ${target.form ?? ''}`,
          level: scopeName(target.scope_id),
          endpoint: [
            target.config.endpoint,
            target.config.url,
            target.config.host,
            ...(Array.isArray(target.config.brokers)
              ? target.config.brokers
              : [])
          ]
            .filter((item) => typeof item === 'string')
            .join(' '),
          label: Object.entries(target.labels ?? {})
            .map(([key, value]) => `${key}=${value}`)
            .join(' ')
        }
      })),
    ...localApps.map((application) => ({
      value: `application:${application.id}`,
      label: application.name,
      description: `应用 · ${applicationRuntimeLabel(application.runtime_kind)}`,
      searchFields: {
        name: application.name,
        type: `应用 ${applicationRuntimeLabel(application.runtime_kind)} ${application.runtime_kind}`,
        level: '应用',
        endpoint: application.instances
          .flatMap((instance) => instance.endpoints ?? [])
          .join(' '),
        label: Object.entries(application.labels ?? {})
          .map(([key, value]) => `${key}=${value}`)
          .join(' ')
      }
    }))
  ];
  $: expertChoiceOptions = [
    ...expertOptions.map((item) => ({
      ...item,
      value: `expert:${item.value}`,
      description: `专家 · ${item.description}`
    })),
    ...expertGroupOptions.map((item) => ({
      ...item,
      value: `group:${item.value}`,
      description: `专家组 · ${item.description}`
    }))
  ];
  $: selectableTeams = teams.filter((t) =>
    scopeContains(scopes, owner, t.scope.id)
  );
  $: selectableProjects = projects.filter((p) =>
    scopeContains(scopes, owner, p.scope.id)
  );
  function updateTargets(values: string[]) {
    selectedTargets = values;
    targetScopeIds = values
      .filter((value) => value.startsWith('scope:'))
      .map((value) => value.slice(6));
    targetIds = values
      .filter((value) => value.startsWith('resource:'))
      .map((value) => value.slice(9));
    applicationIds = values
      .filter((value) => value.startsWith('application:'))
      .map((value) => value.slice(12));
  }
  function updateExpertChoice(value: string) {
    expertChoice = value;
    expertId = value.startsWith('expert:') ? value.slice(7) : '';
    expertGroupId = value.startsWith('group:') ? value.slice(6) : '';
  }
  function taskBody(status: string) {
    return {
      scope_id: owner,
      provider_id: providerId,
      model_name: modelName,
      status,
      name,
      description: description || undefined,
      cron,
      target_scope_ids: targetScopeIds,
      target_resource_ids: targetIds,
      target_application_ids: applicationIds,
      labels: parsedTask.labels,
      expert_id: expertId || undefined,
      expert_group_id: expertGroupId || undefined,
      skill_id: skillId || undefined,
      timeout_seconds: timeoutSeconds,
      retries,
      collaboration: Number(collaboration),
      max_tool_calls: maxToolCalls,
      max_tokens: maxTokens
    };
  }
  async function createTask(
    status = editingTask?.status === 'disabled' ? 'disabled' : 'active'
  ) {
    if (
      debugging ||
      busy ||
      (status === 'draft' ? !canSaveDraft : missingRequired || !hasTargets)
    )
      return;
    busy = true;
    onError('');

    try {
      const body = taskBody(status);
      if (editingId)
        await api.updateInspectionTask(editingId, {
          ...changedFields(editingTask ?? {}, {
            ...body,
            description,
            skill_id: skillId,
            expert_id: expertId,
            expert_group_id: expertGroupId
          }),
          scope_id: owner,
          ...(refreshVersions
            ? {
                refresh_versions: true,
                skill_id: skillId,
                expert_id: expertId,
                expert_group_id: expertGroupId
              }
            : {}),
          revision: editingTask?.revision
        });
      else await api.createInspectionTask(body);
      if (!disposed) onSaved(status);
    } catch (error) {
      if (!disposed) onError(describeError(error, '保存巡检任务失败'));
    } finally {
      busy = false;
    }
  }
</script>

<ModalDialog
  title={editingId ? '编辑巡检任务' : '新增巡检'}
  description="任务按运行环境时区执行；调试会立即运行，不使用定时计划。"
  confirmLabel={editingTask?.status === 'draft'
    ? '保存并启用'
    : editingId
      ? '保存'
      : '创建'}
  confirmForm="inspection-task-form"
  dialogClass="inspection-task-dialog"
  size="wide"
  autoHeight={false}
  {busy}
  confirmDisabled={debugging ||
    missingRequired ||
    !hasTargets ||
    (!description.trim() && !skillId && !expertChoice)}
  onCancel={onClose}
  ><svelte:fragment slot="actions">
    {#if !editingId || editingTask?.status === 'draft'}<button
        class="secondary"
        type="button"
        disabled={busy || debugging || !canSaveDraft}
        on:click={() => createTask('draft')}>暂存</button
      >{/if}
  </svelte:fragment>
  <form
    id="inspection-task-form"
    class="stack-form inspection-task-form"
    on:submit|preventDefault={() => createTask()}
  >
    <div class="form-grid inspection-primary-fields">
      <FormField label="任务名称" required
        ><TextInput bind:value={name} required maxlength={200} /></FormField
      >
      <FormField label="定时计划" required asLabel={false}>
        <button
          type="button"
          class="schedule-trigger"
          aria-haspopup="dialog"
          aria-label={'定时计划，' + describePlan(cron)}
          data-tooltip={cron || undefined}
          disabled={busy || debugging}
          on:click={() => (scheduleOpen = true)}
        >
          <CalendarClock size={15} /><span>{describePlan(cron)}</span
          ><ChevronDown size={14} />
        </button>
      </FormField>
      <FormField label="巡检模型" required>
        <DropdownSelect
          groups={providers}
          showIcons
          group={providerId}
          value={unavailableModel ? '__unavailable__' : modelName}
          ariaLabel="巡检模型"
          disabled={busy || modelsLoading || !providers.length}
          placeholder={modelsLoading
            ? '正在加载可用模型'
            : modelName
              ? modelName + '（不可用）'
              : providers.length
                ? '请选择巡检模型'
                : '暂无可用模型'}
          on:groupedchange={({ detail }) => {
            providerId = detail.group;
            modelName = detail.value;
          }}
        />
        {#if modelsError}<span role="alert">可用模型加载失败</span>{/if}
      </FormField>
      <FormField label="任务级别" required asLabel={false}>
        <DropdownSelect
          options={ownerOptions}
          value={owner}
          ariaLabel="任务级别"
          placeholder="请选择任务级别"
          disabled={busy ||
            debugging ||
            Boolean(editingId) ||
            ownerOptions.length < 2}
          searchable
          on:change={({ detail }) => {
            if (owner !== detail) {
              owner = String(detail);
              void loadModels(true);
            }
          }}
        />
      </FormField>
    </div>
    <InspectionTargets
      {targetOptions}
      {selectedTargets}
      {updateTargets}
      taskLabelError={parsedTask.error}
      bind:taskLabels
    />
    {#if scopeMessage}<span role="status">{scopeMessage}</span>{/if}
    <div class="form-grid inspection-assignment-fields">
      <FormField label="使用技能"
        ><DropdownSelect
          bind:value={skillId}
          options={skillOptions}
          searchable
          placeholder="选择技能（可选）"
          ariaLabel="使用技能"
        /></FormField
      >
      <FormField label="使用专家（组）"
        ><DropdownSelect
          value={expertChoice}
          options={expertChoiceOptions}
          searchable
          placeholder="选择专家或专家组（可选）"
          ariaLabel="使用专家或专家组"
          on:change={(event) => updateExpertChoice(String(event.detail))}
        /></FormField
      >
      <FormField label="协同倾向">
        <DropdownSelect
          value={expertGroupId ? collaboration : ''}
          options={levels}
          showIcons
          disabled={!expertGroupId || busy || debugging}
          ariaLabel="协同倾向"
          placeholder="选择专家组后可用"
          on:change={(event) => (collaboration = String(event.detail))}
        />
      </FormField>
    </div>
    {#if editingId && (skillId || expertChoice)}<label class="version-option"
        ><input
          type="checkbox"
          bind:checked={refreshVersions}
          disabled={busy || debugging}
        />将所选技能和专家（组）更新到最新发布版本</label
      >{/if}
    <FormField
      label="任务描述（可选）"
      labelNote="描述、技能、专家或专家组至少填写一项。"
      asLabel={false}
    >
      <button
        slot="headingAction"
        type="button"
        class="inspection-template-link"
        disabled={busy}
        on:click={() =>
          (description = description
            ? `${description}\n\n${descriptionTemplate}`
            : descriptionTemplate)}>插入模板</button
      >
      <MarkdownEditor
        rows={12}
        bind:value={description}
        ariaLabel="任务描述"
        disabled={busy}
      />
    </FormField>
    <div class="inspection-advanced-heading">
      <button
        type="button"
        class="advanced-toggle"
        aria-expanded={advancedOpen}
        aria-controls="inspection-advanced-fields"
        on:click={() => (advancedOpen = !advancedOpen)}
      >
        <ChevronRight size={14} />高级设置
      </button>
      <InspectionDebug
        bind:debugging
        scopeId={owner}
        disabled={busy ||
          missingRequired ||
          !hasTargets ||
          !canExecute.has(owner) ||
          (!description.trim() && !skillId && !expertChoice)}
        submit={() =>
          api.debugInspectionTask({
            ...taskBody('active'),
            task_id: editingId,
            refresh_versions: refreshVersions,
            revision: editingTask?.revision
          })}
      />
    </div>
    <div id="inspection-advanced-fields" hidden={!advancedOpen}>
      <div class="form-grid advanced-fields">
        <FormField label="超时（秒）"
          ><TextInput
            type="number"
            min="1"
            max="3600"
            bind:value={timeoutSeconds}
          /></FormField
        ><FormField label="重试次数"
          ><TextInput
            type="number"
            min="0"
            max="10"
            bind:value={retries}
          /></FormField
        ><FormField label="工具预算"
          ><TextInput
            type="number"
            min="1"
            max="100"
            bind:value={maxToolCalls}
          /></FormField
        ><FormField label="Token 预算"
          ><TextInput
            type="number"
            min="1000"
            max="1000000"
            bind:value={maxTokens}
          />
        </FormField>
      </div>
    </div>
  </form></ModalDialog
>

{#if scheduleOpen}
  <InspectionSchedule
    value={cron}
    onCancel={() => (scheduleOpen = false)}
    onApply={(value) => {
      cron = value;
      scheduleOpen = false;
    }}
  />
{/if}

<style>
  .schedule-trigger {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: 8px;
    width: 100%;
    height: 36px;
    padding: 0 10px;
    background: var(--theme-bg-input);
    border: 1px solid var(--theme-border-strong);
    border-radius: 4px;
    color: var(--theme-fg-muted);
    font-size: 12px;
    text-align: left;
  }
  .schedule-trigger:is(:hover, :focus-visible) {
    border-color: var(--theme-border-focus);
  }
  .schedule-trigger span {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--theme-fg);
  }

  .version-option {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--theme-fg-muted);
  }
  .advanced-fields {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
  .inspection-task-form {
    gap: 14px;
  }
  .inspection-primary-fields {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
  .inspection-assignment-fields {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  .inspection-advanced-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .advanced-toggle {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    font-size: 13px;
  }
  .advanced-toggle[aria-expanded='true'] :global(svg) {
    transform: rotate(90deg);
  }
  .inspection-template-link {
    margin-left: auto;
    white-space: nowrap;
    font-size: inherit;
    line-height: 1.4;
    padding: 0;
    border: 0;
    color: var(--theme-action);
    background: transparent;
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  :global(.dialog.inspection-task-dialog) {
    width: min(960px, calc(100vw - 32px));
    max-height: min(800px, calc(100vh - 32px));
  }
  @media (max-width: 760px) {
    .inspection-primary-fields {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .inspection-assignment-fields {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .advanced-fields {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @media (max-width: 640px) {
    .inspection-primary-fields {
      grid-template-columns: 1fr;
    }
    .inspection-assignment-fields {
      grid-template-columns: 1fr;
    }
    .advanced-fields {
      grid-template-columns: 1fr;
    }
  }
</style>
