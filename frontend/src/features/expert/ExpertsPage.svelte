<script lang="ts">
  import { createStatusUpdates, withStatus } from '../../lib/statusUpdates';
  import {
    Bot,
    ChevronDown,
    ChevronRight,
    Edit3,
    Plus,
    RefreshCw,
    ShieldCheck,
    Users,
    X
  } from 'lucide-svelte';
  import Switch from '../../components/Switch.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import FormActions from '../../components/FormActions.svelte';
  import FormField from '../../components/FormField.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import MarkdownEditor from '../../components/MarkdownEditor.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import LoadMore from '../../components/LoadMore.svelte';
  import {
    api,
    type ExpertCatalogItem,
    type ExpertGroupCatalogItem,
    type ExpertGroupMember,
    type ExpertGroupVersion,
    type ExpertVersion,
    type Resource,
    type SkillCatalogItem,
    type SkillVersion
  } from '../../lib/api';
  import type { ScopeChoice } from '../../lib/scope';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';
  import {
    resourceCatalogDomains,
    resourceCatalogTagOptions
  } from '../resource/resourceCatalog';

  export let resources: Resource[] = [];
  export let skills: SkillCatalogItem[] = [];
  export let scopeId = '';
  const expertUpdates = createStatusUpdates(() => scopeId);
  const groupUpdates = createStatusUpdates(() => scopeId);
  export let scopeName: (id: string) => string;
  export let expertManageScopes: ScopeChoice[] = [];
  export let expertGroupManageScopes: ScopeChoice[] = [];
  export let onReload: () => void | Promise<void> = () => {};
  export let onNotice: (message: string) => void;
  export let onError: (message: string) => void;

  let showExperts = true;
  let showGroups = true;
  let query = '';
  let selectedId = '';
  let selectedVersionId = '';
  let versions: ExpertVersion[] = [];
  let expertSelectionProfiles: ExpertCatalogItem[] = [];
  let expertSelectionScope = '';
  let expertSelectionGeneration = 0;
  let pageProfiles: ExpertCatalogItem[] = [];
  let pageGroups: ExpertGroupCatalogItem[] = [];
  let expertResultTotal = 0;
  let groupResultTotal = 0;
  let expertListGeneration = 0;
  let expertPageLoading = false;
  let expertPageError = '';
  let expertHasMore = false;
  let selectedGroupId = '';
  let groupVersions: ExpertGroupVersion[] = [];
  let selectedGroupVersionId = '';
  let busy = false;
  let editor: 'expert' | 'group' | null = null;
  let editorMode: 'create' | 'version' = 'create';
  let deletion: { kind: 'expert' | 'group'; version: boolean } | null = null;
  let lifecycleError = '';
  let memberVersionIds: Record<string, string> = {};
  let id = '';
  let name = '';
  let description = '';
  let tags: string[] = [];
  let instruction = '';
  let versionNumber = 1;
  let capabilities = 'text, tool_calling, stream';
  let allowedTools = '';
  let selectedSkillIds: string[] = [];
  let selectedSkillVersions: Record<string, string> = {};
  let skillVersionsByID: Record<string, SkillVersion[]> = {};
  let selectedAuxiliaryResourceIDs: string[] = [];
  let selectedMemberIds: string[] = [];
  let memberResponsibilities: Record<string, string> = {};
  let previousDirectoryScope = '';

  $: allExpertKinds =
    (!showExperts && !showGroups) || (showExperts && showGroups);
  $: filteredProfiles = allExpertKinds || showExperts ? pageProfiles : [];
  $: filteredGroups = allExpertKinds || showGroups ? pageGroups : [];
  $: if (scopeId && scopeId !== previousDirectoryScope) {
    previousDirectoryScope = scopeId;
    selectedId = '';
    selectedGroupId = '';
    selectedVersionId = '';
    selectedGroupVersionId = '';
    versions = [];
    groupVersions = [];
    expertSelectionProfiles = [];
    expertSelectionScope = '';
    expertSelectionGeneration += 1;
  }
  let expertPage = 1;
  const expertPageSize = 10;
  let previousExpertFilterSignature = '';
  $: expertFilterSignature = `${scopeId}|${query}|${showExperts}|${showGroups}`;
  $: if (expertFilterSignature !== previousExpertFilterSignature) {
    previousExpertFilterSignature = expertFilterSignature;
    expertPage = 1;
    pageProfiles = [];
    pageGroups = [];
    expertResultTotal = 0;
    groupResultTotal = 0;
    expertHasMore = false;
  }
  $: expertRequestSignature = `${scopeId}|${query}|${showExperts}|${showGroups}|${expertPage}`;
  let previousExpertRequestSignature = '';
  $: if (scopeId && expertRequestSignature !== previousExpertRequestSignature) {
    previousExpertRequestSignature = expertRequestSignature;
    void loadExpertPage();
  }

  async function loadExpertPage() {
    const generation = ++expertListGeneration;
    expertPageLoading = true;
    expertPageError = '';
    try {
      const [expertResult, groupResult] = await Promise.all([
        allExpertKinds || showExperts
          ? api.experts(scopeId, query, expertPage, expertPageSize)
          : Promise.resolve({
              items: [],
              total: 0,
              page: expertPage,
              page_size: expertPageSize
            }),
        allExpertKinds || showGroups
          ? api.expertGroups(scopeId, query, expertPage, expertPageSize)
          : Promise.resolve({
              items: [],
              total: 0,
              page: expertPage,
              page_size: expertPageSize
            })
      ]);
      if (generation !== expertListGeneration) return;
      pageProfiles = mergeByID(pageProfiles, expertResult.items);
      pageGroups = mergeByID(pageGroups, groupResult.items);
      expertResultTotal = expertResult.total ?? expertResult.items.length;
      groupResultTotal = groupResult.total ?? groupResult.items.length;
      expertHasMore =
        ((showExperts || allExpertKinds) &&
          expertPage * expertPageSize < expertResultTotal) ||
        ((showGroups || allExpertKinds) &&
          expertPage * expertPageSize < groupResultTotal);
    } catch (error) {
      if (generation === expertListGeneration) {
        expertPageError = describeError(error, '专家目录加载失败');
        onError(describeError(error, '专家目录加载失败'));
      }
    } finally {
      if (generation === expertListGeneration) expertPageLoading = false;
    }
  }

  function mergeByID<T extends { id: string }>(current: T[], next: T[]): T[] {
    const items = new Map(current.map((item) => [item.id, item]));
    for (const item of next) items.set(item.id, item);
    return [...items.values()];
  }

  async function reloadExpertCards() {
    expertPage = 1;
    pageProfiles = [];
    pageGroups = [];
    expertResultTotal = 0;
    groupResultTotal = 0;
    expertHasMore = false;
    const signature = `${scopeId}|${query}|${showExperts}|${showGroups}|1`;
    previousExpertRequestSignature = signature;
    await loadExpertPage();
  }
  $: selectedProfile =
    pageProfiles.find((item) => item.id === selectedId) ?? null;
  $: selectedVersion =
    versions.find((item) => item.id === selectedVersionId) ?? null;
  $: latestExpertVersion =
    versions.find((item) => item.status === 'published') ?? null;
  $: selectedGroup =
    pageGroups.find((item) => item.id === selectedGroupId) ?? null;
  $: selectedGroupVersion =
    groupVersions.find((item) => item.id === selectedGroupVersionId) ?? null;
  $: latestGroupVersion =
    groupVersions.find((item) => item.status === 'published') ?? null;
  $: auxiliaryResourceOptions = resources
    .filter((item) => ['MCP', 'KnowledgeBase'].includes(item.kind))
    .map((item) => ({
      value: item.id,
      label: item.name,
      meta: item.kind === 'MCP' ? 'MCP' : '知识库',
      icon: 'box'
    }));
  $: expertTagOptions = [
    ...new Set([
      ...Object.keys(resourceCatalogDomains),
      ...Object.values(resourceCatalogDomains),
      ...resourceCatalogTagOptions
    ])
  ].map((value) => ({ value, label: value }));
  $: skillOptions = skills.map((item) => ({
    value: item.id,
    label: item.name,
    meta: item.default_version_id ? '已发布版本' : '无默认版本',
    icon: 'sparkles',
    disabled: !item.default_version_id
  }));
  $: expertOptions = expertSelectionProfiles
    .filter((item) => item.status === 'active')
    .map((item) => ({
      value: item.id,
      label: item.name,
      meta: item.id,
      icon: 'bot'
    }));
  $: canManageExperts = expertManageScopes.some((item) => item.id === scopeId);
  $: canManageGroups = expertGroupManageScopes.some(
    (item) => item.id === scopeId
  );
  $: canManageSelectedExpert =
    !!selectedProfile &&
    expertManageScopes.some((item) => item.id === selectedProfile.scope_id);
  $: canManageSelectedGroup =
    !!selectedGroup &&
    expertGroupManageScopes.some((item) => item.id === selectedGroup.scope_id);

  async function loadExpertSelectionProfiles() {
    if (!scopeId || expertSelectionScope === scopeId) return true;
    const requestedScope = scopeId;
    const generation = ++expertSelectionGeneration;
    try {
      const result = await api.expertOptions(requestedScope);
      if (
        generation !== expertSelectionGeneration ||
        requestedScope !== scopeId
      )
        return false;
      expertSelectionProfiles = result;
      expertSelectionScope = requestedScope;
      return true;
    } catch (error) {
      onError(describeError(error, '专家组加载失败'));
      return false;
    }
  }
  function describeError(error: unknown, fallback: string) {
    return formatErrorMessage(error, fallback, {
      forbidden: '当前账号没有执行此操作的权限。',
      unauthorized: '会话已过期，请重新登录。',
      invalidJson: '配置必须是有效的 JSON 对象。'
    });
  }
  function resetEditor() {
    memberVersionIds = {};
    id = '';
    name = '';
    description = '';
    tags = [];
    instruction = '';
    capabilities = 'text, tool_calling, stream';
    allowedTools = '';
    selectedSkillIds = [];
    selectedSkillVersions = {};
    selectedAuxiliaryResourceIDs = [];
    versionNumber = 1;
    selectedMemberIds = [];
    memberResponsibilities = {};
  }
  async function startCreate(kind: 'expert' | 'group') {
    if (kind === 'group' && !(await loadExpertSelectionProfiles())) return;
    resetEditor();
    editor = kind;
    editorMode = 'create';
  }
  function setCreateKind(kind: 'expert' | 'group') {
    resetEditor();
    editor = kind;
    editorMode = 'create';
  }
  async function startVersion(kind: 'expert' | 'group') {
    if (kind === 'group' && !(await loadExpertSelectionProfiles())) return;
    resetEditor();
    editor = kind;
    editorMode = 'version';
    const current = kind === 'expert' ? selectedProfile : selectedGroup;
    id = current?.id ?? '';
    name = current?.name ?? '';
    tags = [...(current?.tags ?? [])];
    const config =
      kind === 'expert'
        ? latestExpertVersion?.config
        : latestGroupVersion?.config;
    instruction = String(config?.description ?? '');
    const history = kind === 'expert' ? versions : groupVersions;
    versionNumber = Math.max(0, ...history.map((item) => item.version)) + 1;
    capabilities = Array.isArray(config?.capabilities)
      ? config.capabilities.join(', ')
      : String(config?.capabilities ?? capabilities);
    allowedTools = Array.isArray(config?.allowed_tools)
      ? config.allowed_tools.join(', ')
      : String(config?.allowed_tools ?? '');
    const bindings: unknown[] = Array.isArray(config?.skill_bindings)
      ? config.skill_bindings
      : [];
    const normalizedBindings = bindings.map((item) => {
      if (typeof item === 'string')
        return { skillID: item, skillVersionID: '' };
      if (!item || typeof item !== 'object' || Array.isArray(item))
        return { skillID: String(item ?? ''), skillVersionID: '' };
      const binding = item as Record<string, unknown>;
      return {
        skillID: String(binding.skill_id ?? ''),
        skillVersionID: String(binding.skill_version_id ?? '')
      };
    });
    selectedSkillIds = normalizedBindings.map((item) => item.skillID);
    selectedSkillVersions = Object.fromEntries(
      normalizedBindings.map(({ skillID, skillVersionID }) => {
        return [
          skillID,
          String(
            skillVersionID ||
              (skills.find((skill) => skill.id === skillID)
                ?.default_version_id ??
                '')
          )
        ];
      })
    );
    void loadSkillVersions(selectedSkillIds);
    selectedAuxiliaryResourceIDs = Array.isArray(config?.auxiliary_resource_ids)
      ? config.auxiliary_resource_ids.map(String)
      : [];
    if (kind === 'group') {
      memberVersionIds = Object.fromEntries(
        (selectedGroupVersion?.members ?? []).map((m) => [
          m.expert_id,
          m.expert_version_id
        ])
      );
      selectedMemberIds = (selectedGroupVersion?.members ?? []).map(
        (item) => item.expert_id
      );
      memberResponsibilities = Object.fromEntries(
        (selectedGroupVersion?.members ?? []).map((item) => [
          item.expert_id,
          item.responsibility
        ])
      );
    }
  }
  async function selectExpert(item: ExpertCatalogItem) {
    selectedId = item.id;
    selectedVersionId = '';
    try {
      versions = await api.expertVersions(item.id);
      selectedVersionId =
        versions.find((version) => version.status === 'published')?.id ??
        versions[0]?.id ??
        '';
    } catch (error) {
      onError(describeError(error, '专家版本加载失败'));
    }
  }
  async function selectGroup(item: ExpertGroupCatalogItem) {
    selectedGroupId = item.id;
    selectedGroupVersionId = '';
    try {
      groupVersions = await api.expertGroupVersions(item.id);
      selectedGroupVersionId =
        groupVersions.find((version) => version.status === 'published')?.id ??
        groupVersions[0]?.id ??
        '';
    } catch (error) {
      onError(describeError(error, '专家组版本加载失败'));
    }
  }
  function versionConfig() {
    return {
      version: versionNumber,
      description: instruction.trim(),
      capabilities: capabilities
        .split(',')
        .map((item) => item.trim())
        .filter(Boolean),
      allowed_tools: allowedTools
        .split(',')
        .map((item) => item.trim())
        .filter(Boolean),
      skill_bindings: selectedSkillIds.map((skillId) => ({
        skill_id: skillId,
        skill_version_id:
          selectedSkillVersions[skillId] ??
          skills.find((item) => item.id === skillId)?.default_version_id ??
          ''
      })),
      auxiliary_resource_ids: selectedAuxiliaryResourceIDs,
      enabled: true
    };
  }
  function skillVersionOptions(skillID: string) {
    return (skillVersionsByID[skillID] ?? [])
      .filter((version) => version.status === 'published')
      .map((version) => ({
        value: version.id,
        label: `v${version.version}`,
        meta: version.published_at ? '已发布' : '已发布版本'
      }));
  }
  async function loadSkillVersions(skillIDs: string[]) {
    const missing = skillIDs.filter((skillID) => !skillVersionsByID[skillID]);
    if (!missing.length) return;
    const results = await Promise.allSettled(
      missing.map((skillID) => api.skillVersions(skillID))
    );
    const next = { ...skillVersionsByID };
    for (const [index, result] of results.entries()) {
      if (result.status === 'fulfilled') next[missing[index]] = result.value;
    }
    skillVersionsByID = next;
    selectedSkillVersions = Object.fromEntries(
      selectedSkillIds.map((skillID) => [
        skillID,
        selectedSkillVersions[skillID] ??
          skills.find((skill) => skill.id === skillID)?.default_version_id ??
          skillVersionOptions(skillID)[0]?.value ??
          ''
      ])
    );
  }
  function updateSelectedSkills(value: string | string[]) {
    selectedSkillIds = (Array.isArray(value) ? value : [value]).filter(Boolean);
    selectedSkillVersions = Object.fromEntries(
      selectedSkillIds.map((skillID) => [
        skillID,
        selectedSkillVersions[skillID] ??
          skills.find((skill) => skill.id === skillID)?.default_version_id ??
          ''
      ])
    );
    void loadSkillVersions(selectedSkillIds).catch((error) =>
      onError(describeError(error, '技能版本加载失败'))
    );
  }
  function updateSelectedSkillVersion(skillID: string, versionID: string) {
    selectedSkillVersions = { ...selectedSkillVersions, [skillID]: versionID };
  }
  async function groupMembers() {
    const members: ExpertGroupMember[] = [];
    for (const [position, expertId] of selectedMemberIds.entries()) {
      const versions = await api.expertVersions(expertId);
      const version = versions.find((item) => item.status === 'published');
      if (version)
        members.push({
          position,
          expert_id: expertId,
          expert_version_id: version.id,
          responsibility: memberResponsibilities[expertId]?.trim() || '参与分析'
        });
    }
    return members;
  }
  async function saveEditor() {
    if (!scopeId || !instruction.trim()) return;
    busy = true;
    onError('');
    try {
      if (editor === 'expert' && editorMode === 'create') {
        const item = await api.createExpert({
          scope_id: scopeId,
          id: id.trim(),
          name: name.trim(),
          description: '',
          tags,
          config: versionConfig(),
          status: 'active'
        });
        const created = await api.expertVersions(item.id);
        const latest = created[0];
        if (!latest) throw new Error('专家版本创建失败');
        await api.publishExpertVersion(item.id, latest.id);
        editor = null;
        await onReload();
        await selectExpert(item);
        onNotice(`专家“${item.name}”已发布`);
      } else if (editor === 'expert') {
        const version = await api.createExpertVersion(
          selectedId,
          versionConfig()
        );
        await api.publishExpertVersion(selectedId, version.id);
        editor = null;
        await selectExpert(selectedProfile!);
        selectedVersionId = version.id;
        onNotice('专家新版本已发布');
      } else if (editor === 'group' && editorMode === 'create') {
        const group = await api.createExpertGroup({
          scope_id: scopeId,
          id: id.trim(),
          name: name.trim(),
          description: '',
          tags,
          config: versionConfig(),
          status: 'active'
        });
        const version = await api.createExpertGroupVersion(
          group.id,
          versionConfig(),
          await groupMembers()
        );
        await api.publishExpertGroupVersion(group.id, version.id);
        editor = null;
        await selectGroup(group);
        selectedGroupVersionId = version.id;
        onNotice(`专家组“${group.name}”已发布`);
      } else if (editor === 'group') {
        const members = await groupMembers();
        const version = await api.createExpertGroupVersion(
          selectedGroupId,
          versionConfig(),
          members
        );
        await api.publishExpertGroupVersion(selectedGroupId, version.id);
        editor = null;
        await selectGroup(selectedGroup!);
        selectedGroupVersionId = version.id;
        onNotice('专家组新版本已发布');
      }
      await reloadExpertCards();
    } catch (error) {
      onError(
        describeError(
          error,
          editor === 'group' ? '保存专家组失败' : '保存专家失败'
        )
      );
    } finally {
      busy = false;
    }
  }

  function toggleCatalogStatus(
    kind: 'expert' | 'group',
    item: ExpertCatalogItem | ExpertGroupCatalogItem
  ) {
    if (item.source === 'built-in') return;
    const updates = kind === 'expert' ? expertUpdates : groupUpdates;
    void updates.toggle(
      item,
      (status) =>
        kind === 'expert'
          ? api.updateExpert(item.id, { status })
          : api.updateExpertGroup(item.id, { status }),
      (updated, status) => {
        if (kind === 'expert') {
          pageProfiles = withStatus(pageProfiles, updated);
          expertSelectionProfiles = withStatus(
            expertSelectionProfiles,
            updated
          );
        } else pageGroups = withStatus(pageGroups, updated);
        onNotice(status === 'active' ? '已启用。' : '已停用。');
      },
      (error) => onError(formatErrorMessage(error, '更新状态失败'))
    );
  }
  async function deleteSelected() {
    if (!deletion || busy) return;
    busy = true;
    lifecycleError = '';
    try {
      const kind = deletion.kind === 'expert' ? 'experts' : 'expert-groups';
      const id = deletion.kind === 'expert' ? selectedId : selectedGroupId;
      const versionId = deletion.version
        ? deletion.kind === 'expert'
          ? selectedVersionId
          : selectedGroupVersionId
        : '';
      const refs = await api.capabilityReferences(kind, id, versionId);
      if (refs.length)
        throw new Error(
          `无法删除，仍被引用：${refs.map((r) => r.name).join('、')}`
        );
      await api.deleteCapability(kind, id, versionId);
      if (deletion.kind === 'expert') {
        if (deletion.version) await selectExpert(selectedProfile!);
        else {
          selectedId = '';
          versions = [];
        }
        await onReload();
      } else {
        if (deletion.version) await selectGroup(selectedGroup!);
        else {
          selectedGroupId = '';
          groupVersions = [];
        }
      }
      await reloadExpertCards();
      deletion = null;
      onNotice('已删除。');
    } catch (error) {
      lifecycleError = describeError(error, '删除失败');
    } finally {
      busy = false;
    }
  }
  async function refresh() {
    await onReload();
    await reloadExpertCards();
  }
  function loadMoreExperts() {
    if (expertPageLoading) return;
    if (expertPageError) {
      void loadExpertPage();
      return;
    }
    if (!expertHasMore) return;
    expertPage += 1;
  }
</script>

<section class="expert-page">
  <header class="expert-directory-toolbar">
    <div class="expert-kind-filters" aria-label="显示类型">
      <button
        class:active={showExperts}
        type="button"
        aria-pressed={showExperts}
        on:click={() => (showExperts = !showExperts)}
        >专家 <span>{expertResultTotal}</span></button
      ><button
        class:active={showGroups}
        type="button"
        aria-pressed={showGroups}
        on:click={() => (showGroups = !showGroups)}
        >专家组 <span>{groupResultTotal}</span></button
      >
    </div>
    <div class="expert-toolbar">
      <SearchInput
        bind:value={query}
        width="min(360px, 100%)"
        height="36px"
        placeholder="搜索名称 / ID / 说明"
        ariaLabel="搜索专家和专家组"
      /><span class="expert-toolbar-count"
        >{filteredProfiles.length + filteredGroups.length} / {(showExperts ||
        allExpertKinds
          ? expertResultTotal
          : 0) + (showGroups || allExpertKinds ? groupResultTotal : 0)} 项</span
      >
    </div>
    <div class="expert-header-actions">
      <button class="secondary" type="button" on:click={refresh}
        ><RefreshCw size={15} />刷新</button
      >{#if canManageExperts || canManageGroups}<button
          class="primary"
          type="button"
          on:click={() =>
            void startCreate(canManageExperts ? 'expert' : 'group')}
          ><Plus size={16} />新增专家</button
        >{/if}
    </div>
  </header>
  <div class="expert-card-grid">
    {#each filteredProfiles as profile (profile.id)}
      <div
        class="expert-card"
        class:selected={profile.id === selectedId}
        tabindex="0"
        role="button"
        on:click={() => selectExpert(profile)}
        on:keydown|self={(event) =>
          event.key === 'Enter' && selectExpert(profile)}
      >
        <div class="expert-card-heading">
          <Bot size={17} />
          <div><strong>{profile.name}</strong><small>{profile.id}</small></div>
          <span class="expert-version-badge"
            >v{String(profile.config.version ?? '—')}</span
          >
          <ChevronDown size={14} aria-hidden="true" />
          <span class="expert-kind-tag expert-kind-tag-profile">专家</span>
          <span
            class="source-tag"
            class:source-built-in={profile.source === 'built-in'}
            >{profile.source === 'built-in' ? '内置' : '自定义'}</span
          >
        </div>
        {#if profile.id === selectedId}<select
            class="expert-version-select"
            value={selectedVersionId}
            aria-label="切换专家版本"
            on:click|stopPropagation
            on:change={(event) =>
              (selectedVersionId = (event.currentTarget as HTMLSelectElement)
                .value)}
            >{#each versions as version}<option value={version.id}
                >v{version.version} · {version.status}</option
              >{/each}</select
          >{/if}
        <p>{profile.description || '未填写说明'}</p>
        {#if profile.tags.length}<div class="expert-card-tags">
            {#each profile.tags.slice(0, 2) as tag}<span>{tag}</span>{/each}
            {#if profile.tags.length > 2}<span>+{profile.tags.length - 2}</span
              >{/if}
          </div>{/if}
        <div class="expert-card-meta">
          <span data-tooltip={scopeName(profile.scope_id)}
            >{scopeName(profile.scope_id)}</span
          >
          <Switch
            checked={$expertUpdates.get(profile.id) ??
              profile.status === 'active'}
            pending={$expertUpdates.has(profile.id)}
            disabled={profile.source === 'built-in'}
            ariaLabel={profile.status === 'active' ? '停用专家' : '启用专家'}
            tooltip={profile.status === 'active' ? '停用专家' : '启用专家'}
            on:change={() => void toggleCatalogStatus('expert', profile)}
          />
        </div>
      </div>
    {/each}
    {#each filteredGroups as group (group.id)}
      <div
        class="expert-card"
        class:selected={group.id === selectedGroupId}
        tabindex="0"
        role="button"
        on:click={() => selectGroup(group)}
        on:keydown|self={(event) => event.key === 'Enter' && selectGroup(group)}
      >
        <div class="expert-card-heading">
          <Users size={17} />
          <div><strong>{group.name}</strong><small>{group.id}</small></div>
          <span class="expert-version-badge"
            >v{String(group.config.version ?? '—')}</span
          >
          <ChevronDown size={14} aria-hidden="true" />
          <span class="expert-kind-tag expert-kind-tag-group">专家组</span>
          <span
            class="source-tag"
            class:source-built-in={group.source === 'built-in'}
            >{group.source === 'built-in' ? '内置' : '自定义'}</span
          >
        </div>
        {#if group.id === selectedGroupId}<select
            class="expert-version-select"
            value={selectedGroupVersionId}
            aria-label="切换专家组版本"
            on:click|stopPropagation
            on:change={(event) =>
              (selectedGroupVersionId = (
                event.currentTarget as HTMLSelectElement
              ).value)}
            >{#each groupVersions as version}<option value={version.id}
                >v{version.version} · {version.status}</option
              >{/each}</select
          >{/if}
        <p>{group.description || '未填写说明'}</p>
        {#if group.tags.length}<div class="expert-card-tags">
            {#each group.tags.slice(0, 2) as tag}<span>{tag}</span>{/each}
            {#if group.tags.length > 2}<span>+{group.tags.length - 2}</span
              >{/if}
          </div>{/if}
        <div class="expert-card-meta">
          <span data-tooltip={scopeName(group.scope_id)}
            >{scopeName(group.scope_id)}</span
          >
          <Switch
            checked={$groupUpdates.get(group.id) ?? group.status === 'active'}
            pending={$groupUpdates.has(group.id)}
            disabled={group.source === 'built-in'}
            ariaLabel={group.status === 'active' ? '停用专家组' : '启用专家组'}
            tooltip={group.status === 'active' ? '停用专家组' : '启用专家组'}
            on:change={() => void toggleCatalogStatus('group', group)}
          />
        </div>
      </div>
    {/each}
    {#if expertPageLoading && !expertHasMore}<div
        class="expert-empty"
        role="status"
      >
        正在加载专家目录…
      </div>{:else if expertPageError}<div class="expert-empty" role="alert">
        {expertPageError}
      </div>{:else if !filteredProfiles.length && !filteredGroups.length}<div
        class="expert-empty"
      >
        没有匹配的专家或专家组。
      </div>{/if}
  </div>
  {#if expertHasMore || expertPageError}<div class="expert-load-more">
      <LoadMore
        label={expertPageError ? '重试加载' : '加载更多专家'}
        loading={expertPageLoading}
        failed={!!expertPageError}
        loadingLabel="正在加载专家"
        shownCount={pageProfiles.length + pageGroups.length}
        onClick={loadMoreExperts}
      />
    </div>{/if}
  {#if selectedProfile}<aside class="expert-detail-panel">
      <div class="expert-detail-header">
        <div>
          <small>专家</small>
          <h2>{selectedProfile.name}</h2>
          <span
            >{selectedProfile.source === 'built-in'
              ? '平台内置，只读'
              : scopeName(selectedProfile.scope_id)}</span
          >
        </div>
        <button
          class="icon-button"
          type="button"
          aria-label="关闭"
          on:click={() => (selectedId = '')}><X size={17} /></button
        >
      </div>
      <div class="expert-detail-scroll">
        <section>
          <h3>当前版本</h3>
          {#if selectedVersion}<div class="version-row">
              <strong>v{selectedVersion.version}</strong><span
                >{selectedVersion.status}</span
              >
            </div>
            <p>
              {String(selectedVersion.config.description ?? '暂无描述。')}
            </p>{:else}<p>暂无版本。</p>{/if}
        </section>
        <section>
          <h3>能力与边界</h3>
          <pre>{JSON.stringify(
              {
                skills: selectedVersion?.config.skill_bindings ?? [],
                auxiliary_resources:
                  selectedVersion?.config.auxiliary_resource_ids ?? [],
                tools: selectedVersion?.config.allowed_tools ?? []
              },
              null,
              2
            )}</pre>
        </section>
        <section>
          <h3>版本历史</h3>
          {#each versions as version}<button
              class="version-option"
              class:selected={version.id === selectedVersionId}
              type="button"
              on:click={() => (selectedVersionId = version.id)}
              ><span>v{version.version} · {version.status}</span><ChevronRight
                size={14}
              /></button
            >{/each}
        </section>
      </div>
      {#if canManageSelectedExpert}<FormActions className="expert-detail-footer"
          ><button
            class="secondary"
            disabled={busy ||
              !selectedVersionId ||
              selectedProfile.source === 'built-in'}
            on:click={() => {
              lifecycleError = '';
              deletion = { kind: 'expert', version: true };
            }}>删除版本</button
          ><button
            class="secondary"
            disabled={busy || selectedProfile.source === 'built-in'}
            on:click={() => {
              lifecycleError = '';
              deletion = { kind: 'expert', version: false };
            }}>删除专家</button
          ><button
            class="primary"
            type="button"
            disabled={selectedProfile.source === 'built-in' ||
              selectedVersionId !== latestExpertVersion?.id}
            on:click={() => void startVersion('expert')}
            ><Edit3 size={14} />新版本</button
          ></FormActions
        >{/if}
    </aside>{/if}
  {#if selectedGroup}<aside class="expert-detail-panel">
      <div class="expert-detail-header">
        <div>
          <small>专家组</small>
          <h2>{selectedGroup.name}</h2>
          <span
            >{selectedGroup.source === 'built-in'
              ? '平台内置，只读'
              : scopeName(selectedGroup.scope_id)}</span
          >
        </div>
        <button
          class="icon-button"
          type="button"
          aria-label="关闭"
          on:click={() => (selectedGroupId = '')}><X size={17} /></button
        >
      </div>
      <div class="expert-detail-scroll">
        <section>
          <h3>当前版本</h3>
          {#if selectedGroupVersion}<div class="version-row">
              <strong>v{selectedGroupVersion.version}</strong><span
                >{selectedGroupVersion.status}</span
              >
            </div>
            <p>
              {String(selectedGroupVersion.config.description ?? '暂无描述。')}
            </p>
            <div class="member-list">
              {#each selectedGroupVersion.members as member}<div>
                  <strong
                    >{expertSelectionProfiles.find(
                      (item) => item.id === member.expert_id
                    )?.name ?? member.expert_id}</strong
                  ><span>{member.responsibility}</span>
                </div>{/each}
            </div>{:else}<p>暂无版本。</p>{/if}
        </section>
        <section>
          <h3>版本历史</h3>
          {#each groupVersions as version}<button
              class="version-option"
              class:selected={version.id === selectedGroupVersionId}
              type="button"
              on:click={() => (selectedGroupVersionId = version.id)}
              ><span>v{version.version} · {version.status}</span><ChevronRight
                size={14}
              /></button
            >{/each}
        </section>
      </div>
      {#if canManageSelectedGroup}<FormActions className="expert-detail-footer"
          ><button
            class="secondary"
            disabled={busy ||
              !selectedGroupVersionId ||
              selectedGroup.source === 'built-in'}
            on:click={() => {
              lifecycleError = '';
              deletion = { kind: 'group', version: true };
            }}>删除版本</button
          ><button
            class="secondary"
            disabled={busy || selectedGroup.source === 'built-in'}
            on:click={() => {
              lifecycleError = '';
              deletion = { kind: 'group', version: false };
            }}>删除专家组</button
          ><button
            class="primary"
            type="button"
            disabled={selectedGroup.source === 'built-in' ||
              selectedGroupVersionId !== latestGroupVersion?.id}
            on:click={() => void startVersion('group')}
            ><Edit3 size={14} />新版本</button
          ></FormActions
        >{/if}
    </aside>{/if}
  {#if editor}<ModalDialog
      dialogClass="expert-editor-dialog"
      title={editorMode === 'create'
        ? editor === 'expert'
          ? '新增专家'
          : '新增专家组'
        : `发布${editor === 'expert' ? '专家' : '专家组'}新版本`}
      description="发布后生成不可分叉的版本快照。"
      confirmLabel="发布"
      confirmForm="expert-editor-form"
      {busy}
      confirmDisabled={!instruction.trim() ||
        (editorMode === 'create' && (!id.trim() || !name.trim())) ||
        (editor === 'group' && selectedMemberIds.length === 0)}
      onCancel={() => (editor = null)}
      ><form
        id="expert-editor-form"
        class="expert-editor-form"
        on:submit|preventDefault={() => saveEditor()}
      >
        {#if editorMode === 'create' && canManageExperts && canManageGroups}<div
            class="expert-create-kind"
            role="group"
            aria-label="类型"
          >
            <button
              class:active={editor === 'expert'}
              type="button"
              on:click={() => setCreateKind('expert')}>专家</button
            >
            <button
              class:active={editor === 'group'}
              type="button"
              on:click={() => setCreateKind('group')}>专家组</button
            >
          </div>{/if}
        <div class="expert-editor-grid">
          <FormField label="专家标识" required
            ><TextInput
              bind:value={id}
              readonly={editorMode === 'version'}
              required
              placeholder="如 project-diagnosis"
            /></FormField
          ><FormField label="专家名称" required
            ><TextInput
              bind:value={name}
              readonly={editorMode === 'version'}
              required
              placeholder={editor === 'expert'
                ? '如项目诊断专家'
                : '如项目诊断专家组'}
            /></FormField
          >
          <FormField label="版本号" required>
            <TextInput
              type="number"
              bind:value={versionNumber}
              min="1"
              step={1}
              required
            />
          </FormField>
        </div>
        <FormField label="专家标签" asLabel={false}
          ><DropdownSelect
            value={tags}
            options={expertTagOptions}
            multiple
            allowCustom
            searchable
            taggedSelection
            compactTags
            placeholder="搜索资源类型、领域标签，或输入自定义标签"
            ariaLabel="专家标签"
            on:change={(event) => (tags = event.detail as string[])}
          /></FormField
        >
        <FormField label="专家描述" required asLabel={false}
          ><MarkdownEditor
            bind:value={instruction}
            rows={8}
            required
            placeholder="描述专家的专业领域、判断方法和输出要求。"
          /></FormField
        ><FormField label="辅助资源（MCP / 知识库）" asLabel={false}
          ><DropdownSelect
            bind:value={selectedAuxiliaryResourceIDs}
            options={auxiliaryResourceOptions}
            multiple
            taggedSelection
            searchable
            showIcons
            placeholder="选择可供专家参考的辅助资源"
          /></FormField
        >{#if editor === 'expert'}<FormField label="允许工具"
            ><TextInput
              bind:value={allowedTools}
              placeholder="可选，用逗号分隔工具名"
            /></FormField
          ><FormField label="技能版本" asLabel={false}
            ><DropdownSelect
              bind:value={selectedSkillIds}
              options={skillOptions}
              multiple
              taggedSelection
              searchable
              showIcons
              placeholder="选择已发布技能"
              on:change={(event) => updateSelectedSkills(event.detail)}
            /></FormField
          >
          {#each selectedSkillIds as skillId}<FormField
              label={`${skills.find((skill) => skill.id === skillId)?.name ?? skillId} 版本`}
              asLabel={false}
              ><DropdownSelect
                value={selectedSkillVersions[skillId] ?? ''}
                options={skillVersionOptions(skillId)}
                placeholder="选择已发布版本"
                on:change={(event) =>
                  updateSelectedSkillVersion(skillId, String(event.detail))}
              /></FormField
            >{/each}
        {:else}<FormField label="成员专家" asLabel={false}
            ><DropdownSelect
              bind:value={selectedMemberIds}
              options={expertOptions}
              multiple
              taggedSelection
              searchable
              showIcons
              placeholder="选择专家"
            /></FormField
          >{#each selectedMemberIds as memberId}<FormField
              label={expertSelectionProfiles.find(
                (item) => item.id === memberId
              )?.name ?? memberId}
              ><TextInput
                value={memberResponsibilities[memberId] ?? ''}
                on:input={(event) =>
                  (memberResponsibilities = {
                    ...memberResponsibilities,
                    [memberId]: (event.currentTarget as HTMLInputElement).value
                  })}
                placeholder="成员职责"
              /></FormField
            >{/each}{/if}
      </form></ModalDialog
    >{/if}
</section>
{#if deletion}<ModalDialog
    title={deletion.version ? '删除版本' : '删除对象'}
    message={lifecycleError}
    {busy}
    confirmLabel="删除"
    confirmVariant="danger"
    onConfirm={deleteSelected}
    onCancel={() => (deletion = null)}
    ><p>
      仅可删除没有配置引用和执行引用的版本或对象。已复制出的独立对象不受影响。
    </p></ModalDialog
  >{/if}
