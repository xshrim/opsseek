<script lang="ts">
  import { freeSearchQuery } from '../../components/searchInput';
  import { onDestroy } from 'svelte';
  import {
    BookOpen,
    ChevronLeft,
    ChevronRight,
    Eye,
    Download,
    Copy,
    Pencil,
    Power,
    PowerOff,
    Plus,
    RefreshCw,
    Trash2
  } from 'lucide-svelte';
  import {
    api,
    type Resource,
    type SkillCatalogItem,
    type SkillVersion
  } from '../../lib/api';
  import { errorMessage } from '../../lib/errorMessage';
  import { formatDate, formatFileSize } from '../../lib/format';
  import { renderSkillMarkdown } from './skillMarkdown';
  import type { ScopeChoice } from '../../lib/scope';
  import SearchInput from '../../components/SearchInput.svelte';
  import Tag from '../../components/Tag.svelte';
  import ExpandableTable from '../../components/ExpandableTable.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import { deleteSelected } from '../../lib/deleteSelected';
  import Pagination from '../../components/Pagination.svelte';
  import { pageSizePreference } from '../../lib/paginationPreferences';
  import SkillImportDialog from './SkillImportDialog.svelte';
  type WorkspaceDraft = {
    files: { path: string; content: string }[];
    action: 'draft' | 'publish';
    releaseNote?: string;
  };
  export let skills: SkillCatalogItem[] = [];
  export let resources: Resource[] = [];
  export let scopeId = '';
  export let scopeName: (id: string) => string;
  export let manageScopes: ScopeChoice[] = [];
  export let onReload: () => void | Promise<void> = () => {};
  export let onNotice: (message: string) => void;
  export let onError: (message: string) => void;
  let query = '';
  let skillPage = 1;
  $: skillPageSize = $pageSizePreference;
  let skillPageItems: SkillCatalogItem[] = [];
  let skillPageTotal = 0;
  let skillRequestGeneration = 0;
  let skillPageLoading = false;
  let skillPageError = '';
  let previousSkillFilterSignature = '';
  let selectedUsageTags: string[] = [];
  const usageTags = ['诊断', '巡检', '监控', '维护', '优化'];
  $: usageTagCounts = Object.fromEntries(
    usageTags.map((tag) => [
      tag,
      skills.filter((skill) => skill.tags.includes(tag)).length
    ])
  );
  let searchFields: Record<string, string> = {};
  let selectedSkillId = '';
  let selectedVersion: SkillVersion | null = null;
  let versions: SkillVersion[] = [];
  let loading = false;
  let detailError = '';
  let busy = false;
  let selectedPath = 'SKILL.md';
  let fileText = '';
  let binary = false;
  let imageURL = '';
  let fileView: 'read' | 'source' = 'read';
  let fileLoading = false;
  let fileController: AbortController | null = null;
  let timeline: HTMLDivElement;
  let propertiesOpen = false;
  let generation = 0;
  let uploadMode: '' | 'new' = '';
  let lastScopeId = scopeId;
  let editing = false;
  let editorError = '';
  let editorFiles: { path: string; content: string }[] = [];
  let dialog: '' | 'copy' | 'delete' | 'delete-version' | 'disable' = '';
  let dialogError = '';
  let selectedSkillIds: string[] = [];
  let skillDeleteTargets: SkillCatalogItem[] = [];
  let copyScope = '';
  let copyName = '';
  let editorVersionId = '';
  let editorSourceVersionId = '';
  let configSkillId = '';
  let configStatus = 'active';
  let referenceDetail: {
    name: string;
    items: { kind: string; id: string; name: string }[];
  } | null = null;
  const referenceLabels: Record<string, string> = {
    expert: '专家版本',
    expert_group: '专家组版本',
    inspection_task: '巡检任务',
    inspection_run: '巡检执行',
    diagnosis_session: '诊断会话',
    scope_default: '范围默认',
    workflow: '工作流',
    execution: '历史执行'
  };
  const columns = [
    { key: 'name', label: '名称', width: '22%' },
    { key: 'objects', label: '对象', width: '12%' },
    { key: 'tags', label: '标签', width: '18%' },
    { key: 'description', label: '描述' },
    { key: 'version', label: '版本', width: '88px' },
    { key: 'references', label: '引用', width: '64px' },
    { key: 'status', label: '状态', width: '72px' },
    { key: 'actions', label: '操作', width: '132px' }
  ];
  const searchOptions = [
    { key: 'name', label: '名称', placeholder: '输入技能名称' },
    { key: 'object', label: '对象', placeholder: '输入适用对象' },
    { key: 'tag', label: '标签', placeholder: '输入技能标签' },
    { key: 'description', label: '描述', placeholder: '输入技能描述' }
  ];
  $: freeQuery = freeSearchQuery(query, searchOptions).toLocaleLowerCase();
  $: filteredSkills = skillPageItems;
  $: skillFilterSignature = `${scopeId}|${query}|${selectedUsageTags.join('|')}|${JSON.stringify(searchFields)}|${skillPageSize}`;
  $: if (skillFilterSignature !== previousSkillFilterSignature) {
    previousSkillFilterSignature = skillFilterSignature;
    skillPage = 1;
  }
  $: skillPageCount = Math.max(1, Math.ceil(skillPageTotal / skillPageSize));
  $: if (skillPage > skillPageCount) skillPage = skillPageCount;
  $: pagedSkills = skillPageItems;
  $: skillRequestQuery = [freeQuery, ...Object.values(searchFields)]
    .filter(Boolean)
    .join(' ');
  $: skillRequestSignature = `${scopeId}|${skillPage}|${skillPageSize}|${skillRequestQuery}|${selectedUsageTags.join('|')}`;
  let previousSkillRequestSignature = '';
  $: if (scopeId && skillRequestSignature !== previousSkillRequestSignature) {
    previousSkillRequestSignature = skillRequestSignature;
    selectedSkillIds = [];
    skillDeleteTargets = [];
    void loadSkillPage();
  }

  async function loadSkillPage() {
    const generation = ++skillRequestGeneration;
    skillPageLoading = true;
    skillPageError = '';
    skillPageItems = [];
    try {
      const result = await api.skills(
        scopeId,
        skillRequestQuery,
        selectedUsageTags,
        skillPage,
        skillPageSize
      );
      if (generation !== skillRequestGeneration) return;
      skillPageItems = result.items;
      selectedSkillIds = selectedSkillIds.filter((id) =>
        result.items.some((item) => item.id === id && canModifyRow(item))
      );
      skillPageTotal = result.total ?? result.items.length;
    } catch (error) {
      if (generation === skillRequestGeneration) {
        skillPageError = errorMessage(error, '技能列表加载失败');
        onError(errorMessage(error, '技能列表加载失败'));
      }
    } finally {
      if (generation === skillRequestGeneration) skillPageLoading = false;
    }
  }
  $: selectedSkill = skills.find((s) => s.id === selectedSkillId) ?? null;
  $: if (selectedSkill && selectedSkill.id !== configSkillId) {
    configSkillId = selectedSkill.id;
    configStatus = selectedSkill.status;
  }
  $: canEdit =
    !!selectedSkill &&
    selectedSkill.source !== 'built-in' &&
    manageScopes.some((s) => s.id === selectedSkill?.scope_id);
  $: canModifySkill = canEdit && (selectedSkill?.reference_count ?? 0) === 0;
  $: scopeOptions = manageScopes.map((s) => ({
    value: s.id,
    label: s.name,
    icon:
      s.type === 'platform'
        ? 'lucide:Building2'
        : s.type === 'team'
          ? 'lucide:Building'
          : 'lucide:FolderKanban'
  }));
  $: mcpResources = resources.filter((resource) => resource.kind === 'MCP');
  $: if (selectedSkillId && !skills.some((s) => s.id === selectedSkillId))
    closeDetail();
  $: if (lastScopeId !== scopeId) {
    lastScopeId = scopeId;
    closeDetail();
    uploadMode = '';
  }
  onDestroy(() => {
    generation++;
    fileController?.abort();
    if (imageURL) URL.revokeObjectURL(imageURL);
  });
  function sourceLabel(source: string) {
    return source === 'built-in'
      ? '内置 · 只读'
      : source === 'imported'
        ? '导入'
        : '自建';
  }
  function statusLabel(status: string) {
    return status === 'published'
      ? '已发布'
      : status === 'disabled'
        ? '已停用'
        : '草稿';
  }
  function skillStatusLabel(status: string) {
    return status === 'active'
      ? '启用'
      : status === 'disabled'
        ? '停用'
        : status;
  }
  function skillLabel(item: SkillCatalogItem) {
    return item.name;
  }
  function canManageRow(item: SkillCatalogItem) {
    return (
      item.source !== 'built-in' &&
      manageScopes.some((scope) => scope.id === item.scope_id)
    );
  }
  function canModifyRow(item: SkillCatalogItem) {
    return canManageRow(item) && (item.reference_count ?? 0) === 0;
  }
  async function runRowAction(
    item: SkillCatalogItem,
    action: 'copy' | 'edit' | 'delete'
  ) {
    if (busy) return;
    await selectSkill(item);
    if (selectedSkillId !== item.id || !selectedVersion) return;
    if (action === 'copy') openDialog('copy');
    else if (action === 'edit') await startEdit();
    else if (action === 'delete') openDialog('delete');
  }
  async function toggleSkillStatus(item: SkillCatalogItem) {
    if (busy || !canManageRow(item) || (item.reference_count ?? 0) > 0) return;
    busy = true;
    const status = item.status === 'active' ? 'disabled' : 'active';
    try {
      await api.updateSkill(item.id, { status });
      await onReload();
      onNotice(status === 'active' ? '技能已启用。' : '技能已停用。');
    } catch (error) {
      onError(errorMessage(error, '更新技能状态失败'));
    } finally {
      busy = false;
    }
  }
  function requestSelectedSkillsDelete() {
    skillDeleteTargets = selectedSkillIds
      .map((id) => skillPageItems.find((item) => item.id === id))
      .filter((item): item is SkillCatalogItem =>
        Boolean(item && canModifyRow(item))
      );
  }
  async function deleteSelectedSkills() {
    const targets = skillDeleteTargets;
    if (!targets.length || busy) return;
    busy = true;
    try {
      const references = await Promise.all(
        targets.map(async (item) => ({
          item,
          refs: await api.capabilityReferences('skills', item.id)
        }))
      );
      const blocked = references.filter(({ refs }) => refs.length);
      if (blocked.length) {
        throw new Error(
          `以下技能存在引用，无法删除：${blocked.map(({ item }) => item.name).join('、')}`
        );
      }
      if (targets !== skillDeleteTargets) return;
      const { removed, failedIds, failure } = await deleteSelected(
        targets,
        (item) => api.deleteSkill(item.id)
      );
      if (removed.has(selectedSkillId)) closeDetail();
      selectedSkillIds = failedIds;
      skillDeleteTargets = [];
      await Promise.all([onReload(), loadSkillPage()]);
      if (failure) onError(failure);
      else onNotice(`已删除 ${targets.length} 个技能。`);
    } catch (error) {
      skillDeleteTargets = [];
      onError(errorMessage(error, '批量删除技能失败'));
    } finally {
      busy = false;
    }
  }
  function closeDetail() {
    generation++;
    fileController?.abort();
    if (imageURL) URL.revokeObjectURL(imageURL);
    imageURL = '';
    selectedSkillId = '';
    selectedVersion = null;
    versions = [];
    editing = false;
    loading = false;
    propertiesOpen = false;
  }
  function onSkillRowToggle(item: SkillCatalogItem, expanded: boolean) {
    if (expanded) void selectSkill(item);
    else if (selectedSkillId === item.id) closeDetail();
  }
  async function selectSkill(item: SkillCatalogItem) {
    const current = ++generation;
    fileController?.abort();
    selectedSkillId = item.id;
    selectedVersion = null;
    versions = [];
    loading = true;
    detailError = '';
    editing = false;
    propertiesOpen = false;
    try {
      const list = await api.skillVersions(item.id);
      if (current !== generation) return;
      versions = list;
      const id = list[0]?.id;
      if (id) await selectVersion(id, current);
    } catch (e) {
      if (current === generation)
        detailError = errorMessage(e, '技能版本加载失败');
    } finally {
      if (current === generation) loading = false;
    }
  }
  async function selectVersion(id: string, current = ++generation) {
    loading = true;
    detailError = '';
    fileController?.abort();
    fileText = '';
    if (imageURL) URL.revokeObjectURL(imageURL);
    imageURL = '';
    try {
      const v = await api.skillVersion(id);
      if (current !== generation) return;
      selectedVersion = v;
      versions = versions.map((version) => (version.id === v.id ? v : version));
      editing = false;
      propertiesOpen = false;
      await readFile('SKILL.md', v.id);
    } catch (e) {
      if (current === generation) detailError = errorMessage(e, '版本加载失败');
    } finally {
      if (current === generation) loading = false;
    }
  }
  async function readFile(path: string, versionId = selectedVersion?.id) {
    if (!versionId) return;
    fileController?.abort();
    const c = new AbortController();
    fileController = c;
    selectedPath = path;
    fileText = '';
    binary = false;
    fileView = 'read';
    if (imageURL) URL.revokeObjectURL(imageURL);
    imageURL = '';
    fileLoading = true;
    detailError = '';
    try {
      const blob = await api.skillFile(versionId, path, c.signal);
      const bytes = new Uint8Array(await blob.arrayBuffer());
      if (c.signal.aborted) return;
      if (isImage(path)) {
        const extension = path.split('.').pop()!.toLowerCase();
        const type =
          (
            { svg: 'image/svg+xml', jpg: 'image/jpeg' } as Record<
              string,
              string
            >
          )[extension] || `image/${extension}`;
        imageURL = URL.createObjectURL(new Blob([bytes], { type }));
      }
      try {
        fileText = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
        binary = fileText.includes('\0');
      } catch {
        binary = true;
      }
    } catch (e) {
      if (!c.signal.aborted) detailError = errorMessage(e, '文件读取失败');
    } finally {
      if (fileController === c) fileLoading = false;
    }
  }
  function base64(bytes: Uint8Array) {
    let text = '';
    for (let i = 0; i < bytes.length; i += 8192)
      text += String.fromCharCode(...bytes.subarray(i, i + 8192));
    return btoa(text);
  }
  function skillVersionLabel(version: SkillVersion) {
    return (
      version.document.frontmatter.metadata?.version || `v${version.version}`
    );
  }
  function isImage(path: string) {
    return /\.(?:avif|bmp|gif|jpe?g|png|svg|webp)$/i.test(path);
  }
  function isMarkdown(path: string) {
    return /\.(?:md|mdx|markdown)$/i.test(path) || path === 'SKILL.md';
  }
  function versionAuthor(version: SkillVersion) {
    return (
      version.published_by ||
      (version.origin === 'builtin' ? '平台内置' : '未记录')
    );
  }
  function versionDate(version: SkillVersion) {
    return formatDate(version.published_at || version.created_at);
  }
  function versionSource(version: SkillVersion) {
    return version.source_version_id
      ? `基于 ${sourceSkillVersionLabel(version.source_version_id)}`
      : '初始版本';
  }
  function versionObjects(version: SkillVersion) {
    return version.document.frontmatter.metadata?.objects || '未指定';
  }
  function versionTags(version: SkillVersion) {
    return version.document.frontmatter.metadata?.tags || '未设置';
  }
  function versionFiles(version: SkillVersion, directory: string) {
    if (directory === 'SKILL.md')
      return version.files.filter((file) => file.path === 'SKILL.md');
    return version.files.filter((file) =>
      file.path.startsWith(`${directory}/`)
    );
  }
  function scrollTimeline(direction: -1 | 1) {
    timeline?.scrollBy({
      left: direction * 280,
      behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches
        ? 'instant'
        : 'smooth'
    });
  }
  function sourceSkillVersionLabel(versionID: string) {
    const version = versions.find((item) => item.id === versionID);
    return version ? skillVersionLabel(version) : '历史版本';
  }
  function nextSkillVersion(source: string) {
    return source.replace(
      /^(\s*version:\s*)["']?(\d+)\.(\d+)\.(\d+)["']?\s*$/m,
      (_, prefix, major, minor, patch) =>
        `${prefix}${major}.${minor}.${Number(patch) + 1}`
    );
  }
  async function loadEditor(version: SkillVersion, newVersion = false) {
    busy = true;
    editorError = '';
    selectedSkillId = version.skill_id;
    selectedVersion = version;
    const id = version.id;
    const current = generation;
    try {
      const fullVersion = await api.skillVersion(id);
      if (current !== generation) return;
      selectedVersion = fullVersion;
      const files: { path: string; content: string }[] = [];
      for (const file of fullVersion.files) {
        const blob = await api.skillFile(id, file.path);
        const bytes = new Uint8Array(await blob.arrayBuffer());
        files.push({ path: file.path, content: base64(bytes) });
      }
      if (newVersion) {
        const skillFile = files.find((file) => file.path === 'SKILL.md');
        if (skillFile) {
          const source = new TextDecoder('utf-8', { fatal: true }).decode(
            Uint8Array.from(atob(skillFile.content), (char) =>
              char.charCodeAt(0)
            )
          );
          skillFile.content = base64(
            new TextEncoder().encode(nextSkillVersion(source))
          );
        }
      }
      if (current === generation && selectedVersion?.id === id) {
        editorFiles = files;
        editorVersionId = newVersion ? '' : id;
        editorSourceVersionId = newVersion
          ? id
          : (selectedVersion.source_version_id ?? '');
        editing = true;
      }
    } catch (e) {
      detailError = errorMessage(e, '读取编辑所需文件失败');
    } finally {
      busy = false;
    }
  }
  async function startEdit(newVersion = false) {
    if (!canEdit || !selectedSkill || loading) return;
    if (newVersion) {
      const draft = versions.find((item) => item.status === 'draft');
      const base =
        draft ?? versions.find((item) => item.status === 'published');
      if (!base) return;
      await loadEditor(base, !draft);
      return;
    }
    if (
      !canModifySkill ||
      !selectedVersion ||
      selectedVersion.status !== 'draft'
    )
      return;
    await loadEditor(selectedVersion);
  }
  async function startImportedEdit(versions: SkillVersion[]) {
    if (!versions.length) return;
    await loadEditor(versions[0]);
  }
  async function saveDraft(draft: WorkspaceDraft) {
    if (!canEdit || busy) return;
    busy = true;
    editorError = '';
    const action = draft.action;
    try {
      const body = {
        files: draft.files,
        release_note: editorVersionId
          ? (draft.releaseNote ?? selectedVersion?.release_note)
          : undefined,
        source_version_id: editorSourceVersionId || undefined
      };
      const v = editorVersionId
        ? await api.updateSkillVersion(selectedSkillId, editorVersionId, body)
        : await api.createSkillVersion(selectedSkillId, body);
      const wasExisting = !!editorVersionId;
      editorVersionId = v.id;
      versions = versions.some((item) => item.id === v.id)
        ? versions.map((item) => (item.id === v.id ? v : item))
        : [v, ...versions];
      const result =
        action === 'publish'
          ? await api.publishSkillVersion(
              selectedSkillId,
              v.id,
              draft.releaseNote ?? ''
            )
          : v;
      versions = versions.map((item) =>
        item.id === result.id ? result : item
      );
      editing = false;
      await selectVersion(result.id);
      await onReload();
      onNotice(
        result.status === 'published'
          ? '技能已发布。'
          : wasExisting
            ? '版本已保存。'
            : '已创建新草稿，原版本与附件保持不变。'
      );
    } catch (e) {
      editorError = errorMessage(e, '保存草稿失败');
    } finally {
      busy = false;
    }
  }
  async function saveConfig() {
    if (!canEdit || !selectedSkill || busy) return;
    busy = true;
    detailError = '';
    try {
      await api.updateSkill(selectedSkill.id, {
        status: configStatus
      });
      await onReload();
      onNotice('技能平台配置已保存。');
    } catch (e) {
      detailError = errorMessage(e, '保存技能平台配置失败');
    } finally {
      busy = false;
    }
  }
  async function setDefault() {
    if (!selectedVersion || busy) return;
    busy = true;
    detailError = '';
    try {
      await api.setSkillDefault({
        scope_id: scopeId,
        skill_id: selectedSkillId,
        skill_version_id: selectedVersion.id
      });
      onNotice('当前范围默认技能已更新。');
    } catch (e) {
      detailError = errorMessage(e, '设置默认技能失败');
    } finally {
      busy = false;
    }
  }
  async function download() {
    if (!selectedVersion) return;
    busy = true;
    try {
      const blob = await api.exportSkill(selectedVersion.id);
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = selectedVersion.document.frontmatter.name + '.zip';
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (e) {
      detailError = errorMessage(e, '导出失败');
    } finally {
      busy = false;
    }
  }
  function openDialog(kind: 'copy' | 'delete' | 'delete-version' | 'disable') {
    dialog = kind;
    dialogError = '';
    copyScope =
      manageScopes.find((s) => s.id === scopeId)?.id ??
      manageScopes[0]?.id ??
      '';
    copyName = (selectedSkill?.name || 'skill') + '-copy';
  }
  async function confirmDialog() {
    if (!selectedSkill || busy) return;
    busy = true;
    dialogError = '';
    try {
      if (dialog === 'copy' && selectedVersion) {
        await api.copySkill(selectedVersion.id, copyScope, copyName);
        onNotice('已复制为可编辑草稿。');
      } else if (dialog === 'delete-version') {
        const refs = await api.capabilityReferences(
          'skills',
          selectedSkillId,
          selectedVersion!.id
        );
        if (refs.length)
          throw new Error(
            `当前版本被引用：${refs.map((r) => r.name).join('、')}`
          );
        await api.deleteCapability(
          'skills',
          selectedSkillId,
          selectedVersion!.id
        );
        await selectSkill(selectedSkill!);
        await onReload();
      } else if (dialog === 'delete') {
        const refs = await api.capabilityReferences('skills', selectedSkillId);
        if (refs.length)
          throw new Error(`技能被引用：${refs.map((r) => r.name).join('、')}`);
        await api.deleteSkill(selectedSkillId);
        closeDetail();
        onNotice('技能已删除，历史版本仍保留。');
      } else if (dialog === 'disable' && selectedVersion) {
        const v = await api.disableSkillVersion(
          selectedSkillId,
          selectedVersion.id
        );
        selectedVersion = v;
        versions = versions.map((x) => (x.id === v.id ? v : x));
        onNotice('技能版本已停用。');
      }
      dialog = '';
      await onReload();
    } catch (e) {
      dialogError = errorMessage(e, '操作失败');
    } finally {
      busy = false;
    }
  }
  async function imported(importedVersions: SkillVersion[], scope: string) {
    uploadMode = '';
    await onReload();
    if (importedVersions.some((item) => item.status === 'draft')) {
      await startImportedEdit(importedVersions);
      onNotice(`技能已暂存到 ${scopeName(scope)}，可继续编辑后发布。`);
      return;
    }
    onNotice(`技能已发布到 ${scopeName(scope)}。`);
  }
  async function showReferences(item: SkillCatalogItem) {
    try {
      referenceDetail = {
        name: skillLabel(item),
        items: await api.capabilityReferences('skills', item.id)
      };
    } catch (error) {
      onError(errorMessage(error, '引用详情加载失败'));
    }
  }
</script>

<section class="skill-page">
  <div class="skill-stat-grid">
    {#each [['技能总数', skills.length], ['内置只读', skills.filter((s) => s.source === 'built-in').length], ['已有发布版本', skills.filter((s) => s.default_version_id).length]] as stat}
      <article class="skill-stat-card">
        <span>{stat[0]}</span><strong>{stat[1]}</strong>
      </article>
    {/each}
  </div>
  <section class="skill-list-panel panel">
    <div class="skill-list-toolbar">
      <div class="skill-list-title">
        <h2>技能工坊 <small>SKILLS</small></h2>
        <small>{filteredSkills.length} 个可见技能</small>
      </div>
      <div class="skill-list-toolbar-actions">
        <div class="skill-usage-filters" role="group" aria-label="技能用途筛选">
          {#each usageTags as tag}<button
              class:active={selectedUsageTags.includes(tag)}
              type="button"
              aria-pressed={selectedUsageTags.includes(tag)}
              on:click={() =>
                (selectedUsageTags = selectedUsageTags.includes(tag)
                  ? selectedUsageTags.filter((value) => value !== tag)
                  : [...selectedUsageTags, tag])}
              >{tag} <span>{usageTagCounts[tag]}</span></button
            >{/each}
        </div>
        <SearchInput
          className="skill-search"
          bind:value={query}
          fieldSearchable
          fieldOptions={searchOptions}
          width="min(320px, 22vw)"
          height="34px"
          placeholder="搜索技能或输入 name:"
          ariaLabel="搜索技能"
          on:fields={(event) => (searchFields = event.detail)}
        />
        <button
          class="secondary"
          type="button"
          data-tooltip="刷新技能列表"
          aria-label="刷新技能列表"
          on:click={async () => {
            try {
              await onReload();
            } catch (e) {
              onError(errorMessage(e, '刷新失败'));
            }
          }}><RefreshCw size={15} />刷新</button
        >
        {#if manageScopes.length}<button
            class="danger-button"
            type="button"
            disabled={busy || skillPageLoading || selectedSkillIds.length === 0}
            on:click={requestSelectedSkillsDelete}
            ><Trash2 size={15} />删除技能</button
          >{/if}
        {#if manageScopes.length}<button
            class="primary"
            type="button"
            on:click={() => (uploadMode = 'new')}
            ><Plus size={16} />新增技能</button
          >{/if}
      </div>
    </div>
    <ExpandableTable
      {columns}
      rows={pagedSkills}
      expandable
      selectable={manageScopes.length > 0}
      selectedIds={selectedSkillIds}
      canSelectRow={canModifyRow}
      onSelectionChange={(ids) => (selectedSkillIds = ids)}
      singleExpand
      onRowToggle={onSkillRowToggle}
      emptyText={skillPageLoading
        ? '正在加载技能…'
        : skillPageError ||
          (skills.length
            ? '没有匹配的技能，请调整筛选条件。'
            : '尚无技能，可导入标准技能包或新建技能。')}
    >
      <svelte:fragment slot="cell" let:row let:column let:expanded let:toggle>
        {#if column.key === 'name'}<button
            class="skill-name-cell"
            disabled={busy}
            on:click|stopPropagation={toggle}
            ><BookOpen size={17} class="skill-row-icon" /><span
              ><strong>{row.name}</strong><small>{row.id}</small></span
            ></button
          >
        {:else if column.key === 'objects'}<small class="skill-object-cell"
            >{row.objects || '未指定'}</small
          >
        {:else if column.key === 'tags'}<span class="skill-tag-list"
            >{#each row.tags as tag, index}<Tag
                value={tag}
                colorScheme="theme"
                distinguishKeyOnly={false}
                textMode="full"
                className={`skill-tag-color-${index % 4}`}
              />{:else}<small>未设置</small>{/each}</span
          >
        {:else if column.key === 'description'}<span class="skill-description"
            >{row.description}</span
          >
        {:else if column.key === 'version'}{row.version || '—'}
        {:else if column.key === 'status'}{skillStatusLabel(row.status)}
        {:else if column.key === 'references'}{#if manageScopes.some((s) => s.id === row.scope_id)}<button
              class="text-link"
              aria-label={`查看 ${skillLabel(row)} 的引用`}
              on:click|stopPropagation={() => showReferences(row)}
              >{row.reference_count ?? 0}</button
            >{:else}{row.reference_count ?? 0}{/if}
        {:else}<div class="skill-list-actions">
            <button
              class="icon-button"
              disabled={busy}
              aria-label={`查看 ${skillLabel(row)}`}
              data-tooltip="查看"
              aria-expanded={expanded}
              on:click|stopPropagation={toggle}><Eye size={15} /></button
            ><button
              class="icon-button"
              disabled={busy || !manageScopes.length}
              aria-label={`复制 ${skillLabel(row)}`}
              data-tooltip="复制"
              on:click|stopPropagation={() => void runRowAction(row, 'copy')}
              ><Copy size={15} /></button
            ><button
              class="icon-button"
              disabled={busy || !canModifyRow(row)}
              aria-label={`编辑 ${skillLabel(row)}`}
              data-tooltip="编辑"
              on:click|stopPropagation={() => void runRowAction(row, 'edit')}
              ><Pencil size={15} /></button
            ><button
              class="icon-button"
              disabled={busy ||
                !canManageRow(row) ||
                (row.reference_count ?? 0) > 0}
              aria-label={row.status === 'active'
                ? `停用 ${skillLabel(row)}`
                : `启用 ${skillLabel(row)}`}
              data-tooltip={row.status === 'active' ? '停用' : '启用'}
              on:click|stopPropagation={() => void toggleSkillStatus(row)}
              ><svelte:component
                this={row.status === 'active' ? PowerOff : Power}
                size={15}
              /></button
            ><button
              class="icon-button delete-action"
              disabled={busy || !canModifyRow(row)}
              aria-label={`删除 ${skillLabel(row)}`}
              data-tooltip="删除"
              on:click|stopPropagation={() => void runRowAction(row, 'delete')}
              ><Trash2 size={15} /></button
            >
          </div>{/if}
      </svelte:fragment>
      <svelte:fragment slot="details" let:row>
        {#if selectedSkill?.id === row.id}<section
            class="skill-row-details"
            aria-label="技能详情"
          >
            {#if detailError}<div
                class="skill-detail-section theme-status-danger"
                role="alert"
              >
                {detailError}<button
                  class="secondary"
                  disabled={busy}
                  on:click={() => selectSkill(row)}>重试</button
                >
              </div>{/if}
            {#if loading && !selectedVersion}<div
                class="skill-detail-section"
                role="status"
              >
                正在加载版本…
              </div>{:else if !selectedVersion}<div
                class="skill-detail-section"
              >
                此技能暂无版本。
                {#if canEdit}<button
                    class="secondary"
                    disabled={busy}
                    on:click={() => openDialog('delete')}>删除技能</button
                  >{/if}
              </div>{:else}
              <section
                class="skill-version-timeline"
                aria-label="技能版本时间轴"
                aria-busy={loading}
              >
                <button
                  class="skill-timeline-nav"
                  type="button"
                  aria-label="查看较新的版本"
                  data-tooltip="查看较新的版本"
                  disabled={busy}
                  on:click={() => scrollTimeline(-1)}
                  ><ChevronLeft size={18} /></button
                >
                <div class="skill-timeline-scroll" bind:this={timeline}>
                  <div class="skill-timeline-rail">
                    {#each versions as version}<button
                        class="skill-timeline-node"
                        class:selected={selectedVersion.id === version.id}
                        type="button"
                        disabled={busy}
                        aria-current={selectedVersion.id === version.id
                          ? 'true'
                          : undefined}
                        on:click={() => selectVersion(version.id)}
                        ><span class="skill-timeline-dot" aria-hidden="true"
                        ></span>
                        <span class="skill-timeline-version"
                          >{skillVersionLabel(version)}<Tag
                            value={statusLabel(version.status)}
                            colorScheme="theme"
                            distinguishKeyOnly={false}
                            className={`skill-version-status skill-version-status-${version.status}`}
                          /></span
                        ><small
                          >{versionDate(version)} · {versionAuthor(
                            version
                          )}</small
                        ><small
                          class="skill-timeline-note"
                          data-tooltip={version.release_note ||
                            '未填写版本说明'}
                          >{version.release_note || '未填写版本说明'}</small
                        ></button
                      >{/each}
                  </div>
                </div>
                <button
                  class="skill-timeline-nav"
                  type="button"
                  aria-label="查看较早的版本"
                  data-tooltip="查看较早的版本"
                  disabled={busy}
                  on:click={() => scrollTimeline(1)}
                  ><ChevronRight size={18} /></button
                >
              </section>
              <section class="skill-version-details" aria-label="版本详情">
                <header class="skill-version-details-header">
                  <div>
                    <h2>版本详情</h2>
                    <small>{versionSource(selectedVersion)}</small>
                  </div>
                  <div>
                    <button
                      class="secondary"
                      type="button"
                      disabled={busy}
                      on:click={() => (propertiesOpen = true)}>全部属性</button
                    ><button
                      class="secondary"
                      type="button"
                      disabled={busy}
                      on:click={download}
                      ><Download size={14} />导出技能包</button
                    >
                  </div>
                </header>
                <p
                  class="skill-version-description"
                  data-tooltip={selectedVersion.document.frontmatter
                    .description}
                >
                  {selectedVersion.document.frontmatter.description}
                </p>
                <div class="skill-version-facts">
                  <span
                    ><small>适用</small>{versionObjects(selectedVersion)}</span
                  >
                  <span><small>标签</small>{versionTags(selectedVersion)}</span>
                  <span
                    ><small>许可</small>{selectedVersion.document.frontmatter
                      .license || '未声明'}</span
                  >
                  <span
                    ><small>兼容</small>{selectedVersion.document.frontmatter
                      .compatibility || '未声明额外环境要求'}</span
                  >
                  <span class="skill-version-tools"
                    ><small>允许工具</small><b
                      data-tooltip={selectedVersion.document.frontmatter
                        .allowed_tools || '未指定'}
                      >{selectedVersion.document.frontmatter.allowed_tools ||
                        '未指定'}</b
                    ></span
                  >
                </div>
              </section>
              <div class="skill-detail-scroll">
                <section
                  class="skill-package-workspace"
                  aria-label="技能包内容"
                >
                  <nav class="skill-package-tree" aria-label="技能包目录">
                    <small>技能包 · {selectedVersion.files.length} 个文件</small
                    >
                    {#each versionFiles(selectedVersion, 'SKILL.md') as file}<button
                        class:selected={selectedPath === file.path}
                        type="button"
                        aria-current={selectedPath === file.path
                          ? 'true'
                          : undefined}
                        on:click={() => readFile(file.path)}
                        ><span>{file.path}</span><small
                          >{formatFileSize(file.size)}</small
                        ></button
                      >{/each}
                    {#each ['references', 'assets', 'scripts', 'examples'] as directory}
                      {@const files = versionFiles(selectedVersion, directory)}
                      {#if files.length}<details open>
                          <summary
                            >{directory}/ <small>{files.length}</small></summary
                          >
                          {#each files as file}<button
                              class:selected={selectedPath === file.path}
                              type="button"
                              aria-current={selectedPath === file.path
                                ? 'true'
                                : undefined}
                              on:click={() => readFile(file.path)}
                              ><span
                                >{file.path.slice(directory.length + 1)}</span
                              ><small>{formatFileSize(file.size)}</small
                              ></button
                            >{/each}
                        </details>{/if}
                    {/each}
                  </nav>
                  <section
                    class="skill-package-viewer"
                    aria-label="技能文件预览"
                  >
                    <header>
                      <code>{selectedPath}</code>
                      {#if isMarkdown(selectedPath)}<div>
                          <button
                            class:active={fileView === 'read'}
                            type="button"
                            aria-pressed={fileView === 'read'}
                            on:click={() => (fileView = 'read')}>阅读</button
                          ><button
                            class:active={fileView === 'source'}
                            type="button"
                            aria-pressed={fileView === 'source'}
                            on:click={() => (fileView = 'source')}>源码</button
                          >
                        </div>{/if}
                    </header>
                    <div class="skill-package-file-content">
                      {#if loading || fileLoading}<p role="status">
                          正在读取文件…
                        </p>
                      {:else if imageURL}<img
                          src={imageURL}
                          alt={selectedPath}
                          class="skill-package-image"
                        />
                      {:else if binary}<div class="skill-package-binary">
                          <strong>二进制文件</strong><code>{selectedPath}</code
                          ><small
                            >{formatFileSize(
                              selectedVersion.files.find(
                                (file) => file.path === selectedPath
                              )?.size ?? 0
                            )}</small
                          ><small
                            >SHA-256：{selectedVersion.files.find(
                              (file) => file.path === selectedPath
                            )?.sha256}</small
                          ><small
                            >不提供内容预览；可导出技能包后使用对应工具查看。</small
                          >
                        </div>
                      {:else if fileView === 'read' && isMarkdown(selectedPath)}<article
                          class="skill-markdown-preview"
                        >
                          {@html renderSkillMarkdown(
                            fileText,
                            selectedPath === 'SKILL.md'
                          )}
                        </article>{:else}<pre
                          class="skill-file-preview">{fileText}</pre>{/if}
                    </div>
                  </section>
                </section>
              </div>
              <footer class="skill-detail-footer">
                {#if selectedVersion.status === 'published' && manageScopes.some((s) => s.id === scopeId)}<button
                    class="secondary"
                    disabled={busy}
                    on:click={setDefault}>设为范围默认</button
                  >{/if}
                {#if manageScopes.length}<button
                    class="secondary"
                    disabled={busy}
                    on:click={() => openDialog('copy')}
                    ><Copy size={14} />复制</button
                  >{/if}
                {#if canEdit}<button
                    class="secondary"
                    disabled={busy ||
                      !canModifySkill ||
                      selectedVersion.status !== 'draft'}
                    on:click={() => startEdit()}
                    ><Pencil size={14} />编辑技能</button
                  ><button
                    class="secondary"
                    disabled={busy ||
                      loading ||
                      selectedVersion.id !== versions[0]?.id}
                    on:click={() => startEdit(true)}
                    ><Plus size={14} />新版本</button
                  ><button
                    class="secondary"
                    disabled={busy ||
                      !canModifySkill ||
                      selectedVersion.status !== 'draft'}
                    on:click={() => openDialog('delete-version')}
                    >删除版本</button
                  >{#if selectedVersion.status === 'published'}<button
                      class="secondary"
                      disabled={busy}
                      on:click={() => openDialog('disable')}>停用</button
                    >{/if}<button
                    class="icon-button delete-action"
                    disabled={busy || !canModifySkill}
                    aria-label="删除技能"
                    data-tooltip="删除技能"
                    on:click={() => openDialog('delete')}
                    ><Trash2 size={15} /></button
                  >{/if}
              </footer>
            {/if}
          </section>{/if}
      </svelte:fragment>
    </ExpandableTable>
    <Pagination
      page={skillPage}
      total={skillPageTotal}
      onPageChange={(page) => (skillPage = page)}
    />
  </section>
</section>
{#if skillDeleteTargets.length}
  <DeleteConfirmationDialog
    title={skillDeleteTargets.length === 1
      ? `删除技能“${skillDeleteTargets[0].name}”？`
      : `删除 ${skillDeleteTargets.length} 个技能？`}
    name={skillDeleteTargets.length === 1
      ? skillDeleteTargets[0].name
      : `删除 ${skillDeleteTargets.length} 个技能`}
    description={skillDeleteTargets.length === 1
      ? '删除后技能及其版本将无法用于新任务。'
      : `即将删除所选的 ${skillDeleteTargets.length} 个技能及其版本。`}
    impact="存在引用的技能无法删除，此操作不可撤销。"
    {busy}
    onCancel={() => (skillDeleteTargets = [])}
    onConfirm={deleteSelectedSkills}
  />
{/if}
{#if propertiesOpen && selectedSkill && selectedVersion}<ModalDialog
    title="版本完整属性"
    message={detailError}
    confirmLabel="关闭"
    onConfirm={() => {
      propertiesOpen = false;
    }}
    onCancel={() => (propertiesOpen = false)}
    ><section class="skill-properties-dialog">
      <h3>
        {skillVersionLabel(selectedVersion)} · {statusLabel(
          selectedVersion.status
        )}
      </h3>
      <dl>
        <div>
          <dt>技能名称</dt>
          <dd>
            {selectedVersion.document.frontmatter.metadata?.display ||
              selectedSkill.name}
          </dd>
        </div>
        <div>
          <dt>技能标识</dt>
          <dd>{selectedVersion.document.frontmatter.name}</dd>
        </div>
        <div>
          <dt>技能范围</dt>
          <dd>{scopeName(selectedSkill.scope_id)}</dd>
        </div>
        <div>
          <dt>技能来源</dt>
          <dd>{sourceLabel(selectedSkill.source)}</dd>
        </div>
        <div>
          <dt>创建时间</dt>
          <dd>{formatDate(selectedVersion.created_at)}</dd>
        </div>
        <div>
          <dt>导入来源</dt>
          <dd>{selectedVersion.origin || '手动创建'}</dd>
        </div>
        <div>
          <dt>来源版本</dt>
          <dd>{versionSource(selectedVersion)}</dd>
        </div>
        <div>
          <dt>发布者</dt>
          <dd>{versionAuthor(selectedVersion)}</dd>
        </div>
        <div>
          <dt>发布时间</dt>
          <dd>
            {selectedVersion.published_at
              ? formatDate(selectedVersion.published_at)
              : '未发布'}
          </dd>
        </div>
        <div>
          <dt>版本说明</dt>
          <dd>{selectedVersion.release_note || '未填写'}</dd>
        </div>
        <div>
          <dt>适用对象</dt>
          <dd>{versionObjects(selectedVersion)}</dd>
        </div>
        <div>
          <dt>技能标签</dt>
          <dd>{versionTags(selectedVersion)}</dd>
        </div>
        <div>
          <dt>许可类型</dt>
          <dd>{selectedVersion.document.frontmatter.license || '未声明'}</dd>
        </div>
        <div>
          <dt>兼容说明</dt>
          <dd>
            {selectedVersion.document.frontmatter.compatibility ||
              '未声明额外环境要求'}
          </dd>
        </div>
        <div class="wide">
          <dt>允许工具</dt>
          <dd>
            {selectedVersion.document.frontmatter.allowed_tools || '未指定'}
          </dd>
        </div>
        <div class="wide">
          <dt>技能描述</dt>
          <dd>{selectedVersion.document.frontmatter.description}</dd>
        </div>
        <div class="wide">
          <dt>内容 SHA-256</dt>
          <dd>{selectedVersion.content_sha256}</dd>
        </div>
        <div class="wide">
          <dt>原始元数据</dt>
          <dd>
            <pre class="skill-file-preview">{JSON.stringify(
                selectedVersion.document.frontmatter.fields,
                null,
                2
              )}</pre>
          </dd>
        </div>
      </dl>
      <p class="skill-hint">
        允许工具是技能的使用声明，不会提升调用者权限；脚本不会在平台自动执行。
      </p>
      {#if selectedVersion.issues.length}<h3>校验提示</h3>
        {#each selectedVersion.issues as issue}<p
            class:theme-status-danger={issue.severity === 'error'}
            class:theme-status-warning={issue.severity === 'warning'}
          >
            {issue.path}：{issue.message}
          </p>{/each}{/if}
      {#if canEdit}<FormField label="启用状态" asLabel={false}
          ><DropdownSelect
            options={[
              { value: 'active', label: '启用' },
              { value: 'disabled', label: '停用' }
            ]}
            value={configStatus}
            ariaLabel="技能启用状态"
            disabled={busy}
            on:change={(event) => (configStatus = String(event.detail))}
          />
          ></FormField
        ><button class="primary" disabled={busy} on:click={saveConfig}
          >保存平台配置</button
        >{/if}
    </section></ModalDialog
  >{/if}
{#if referenceDetail}<ModalDialog
    title={`${referenceDetail.name} · 引用详情`}
    confirmLabel="关闭"
    onConfirm={() => {
      referenceDetail = null;
    }}
    onCancel={() => (referenceDetail = null)}
    ><p>按引用来源去重统计；候选匹配和独立副本不计入，历史执行记录保留。</p>
    <ul>
      {#each referenceDetail.items as ref}<li>
          {referenceLabels[ref.kind] ?? ref.kind}：{ref.name}
        </li>{:else}<li>暂无引用，可按权限编辑或删除。</li>{/each}
    </ul></ModalDialog
  >{/if}
{#if uploadMode === 'new'}<SkillImportDialog
    {scopeId}
    scopes={manageScopes}
    create
    onCancel={() => (uploadMode = '')}
    onImported={imported}
  />{/if}
{#if editing}<SkillImportDialog
    scopeId={selectedSkill?.scope_id ?? scopeId}
    scopes={manageScopes}
    workspace={{
      key:
        editorSourceVersionId ||
        editorVersionId ||
        selectedVersion?.id ||
        selectedSkillId,
      title: '编辑技能',
      message: editorError,
      scopeId: selectedSkill?.scope_id ?? scopeId,
      files: editorFiles,
      mcpResources: mcpResources.map(({ id, name }) => ({ id, name })),
      scopeReadonly: true,
      nameReadonly: true
    }}
    onCancel={() => {
      editing = false;
      editorVersionId = '';
      editorSourceVersionId = '';
    }}
    onWorkspaceSave={saveDraft}
  />{/if}
{#if dialog}<ModalDialog
    title={dialog === 'copy'
      ? '复制技能'
      : dialog === 'delete' || dialog === 'delete-version'
        ? dialog === 'delete'
          ? '删除技能'
          : '删除技能版本'
        : '停用版本'}
    {busy}
    message={dialogError}
    confirmLabel="确认"
    confirmVariant={dialog === 'copy' ? 'primary' : 'danger'}
    onCancel={() => (dialog = '')}
    onConfirm={confirmDialog}
  >
    {#if dialog === 'copy'}<div class="skill-import-form">
        <FormField label="目标范围" required asLabel={false}
          ><DropdownSelect
            options={scopeOptions}
            value={copyScope}
            ariaLabel="复制目标范围"
            showIcons
            iconTone="scope"
            on:change={(e) => (copyScope = String(e.detail))}
          /></FormField
        ><FormField label="新技能标识" required
          ><TextInput
            bind:value={copyName}
            ariaLabel="复制后的技能标识"
            placeholder="例如：my-skill"
          /></FormField
        >
      </div>
    {:else if dialog === 'delete' || dialog === 'delete-version'}<p>
        删除{dialog === 'delete-version'
          ? '当前版本'
          : `技能“${selectedSkill?.name}”`}后不能再用于新任务。有配置引用或执行记录时禁止删除；独立副本不受影响。
      </p>{:else if dialog === 'disable'}<p>
        停用此版本后，新任务不能再选择它。已有执行记录不会删除。
      </p>{/if}
  </ModalDialog>{/if}
