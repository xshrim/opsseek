<script lang="ts">
  import { CircleCheck, Clock3, X } from 'lucide-svelte';
  import { onDestroy, tick } from 'svelte';
  import {
    api,
    type SkillCatalogItem,
    type SkillPackage,
    type SkillVersion
  } from '../../lib/api';
  import type { ScopeChoice } from '../../lib/scope';
  import { errorMessage } from '../../lib/errorMessage';
  import { formatFileSize } from '../../lib/format';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import FileUpload from '../../components/FileUpload.svelte';
  import FormField from '../../components/FormField.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import MarkdownEditor from '../../components/MarkdownEditor.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import ExpandableTable from '../../components/ExpandableTable.svelte';
  import SkillToolCatalog from './SkillToolCatalog.svelte';
  import { createSkillPackage } from './skillPackage';

  type SkillWorkspaceFile = { path: string; content: string };
  type SkillWorkspace = {
    key: string;
    title: string;
    description?: string;
    confirmLabel?: string;
    message?: string;
    scopeId: string;
    files: SkillWorkspaceFile[];
    mcpResources?: { id: string; name: string }[];
    scopeReadonly?: boolean;
    nameReadonly?: boolean;
  };
  type SkillWorkspaceDraft = {
    files: SkillWorkspaceFile[];
    action: 'draft' | 'publish';
    releaseNote?: string;
  };
  export let scopeId = '';
  export let scopes: ScopeChoice[] = [];
  export let create = false;
  export let workspace: SkillWorkspace | null = null;
  export let onWorkspaceSave:
    ((draft: SkillWorkspaceDraft) => void | Promise<void>) | null = null;
  export let onCancel: () => void;
  export let onImported: (
    versions: SkillVersion[],
    scope: string
  ) => void | Promise<void> = () => {};
  let targetScope = scopes.some((s) => s.id === scopeId)
    ? scopeId
    : (scopes[0]?.id ?? '');
  let file: File | null = null;
  let createName = 'my-skill';
  let createDisplayName = createName;
  let createDisplayNameCustomized = false;
  let createApplicableObjects = '';
  let createDescription = '描述此技能能做什么，以及应在什么任务或场景下使用。';
  let createLicense = 'MIT';
  let createCompatibility = '';
  let createAllowedTools = '';
  let createSkillVersion = '1.0.0';
  let createTags = '';
  type CreateFile = {
    path: string;
    content: string | File;
    persisted: boolean;
  };
  const createDirectories = [
    'references',
    'assets',
    'scripts',
    'examples'
  ] as const;
  let createFiles: CreateFile[] = [];
  let createSelectedPath = 'SKILL.md';
  let createFileMenu = '';
  let createNewFileDirectory = '';
  let createNewFilePath = '';
  let createFileDraft = '';
  let createFileDraftBinary: File | null = null;
  let createFilePreparing = false;
  let createFilePreparationProgress: number | null = null;
  let createImagePreview = '';
  let createImagePreviewFile: File | null = null;
  let createImagePreviewPath = '';
  let createEditorFullscreen = false;
  let createMetadataExpanded = false;
  let createTabs: HTMLElement;
  let workspaceKey = '';
  let workspaceMode = false;
  let source = `---\nname: my-skill\ndescription: ${JSON.stringify(createDescription)}\nmetadata:\n  display: my-skill\n  version: 1.0.0\n  objects: ""\n  tags: ""\nlicense: MIT\ncompatibility: ""\nallowed-tools: ""\n---\n\n# [技能中文/英文标题]\n\n## 1. 目标与适用范围\n\n- **核心目标**：用一句话说明该技能要解决的最终问题。\n- **适用场景**：列出适合触发该技能的典型任务。\n- **非适用边界**：说明哪些情况不应使用本技能或需要转交其他流程。\n\n## 2. 安全与执行红线\n\n1. **权限边界**：明确只读操作与写操作限制；未经用户明确确认，不执行变更、删除、重启等高危动作。\n2. **敏感信息保护**：禁止在日志或输出中明文打印密码、Token、私钥或敏感业务数据。\n3. **失败降级**：缺少非核心依赖、权限不足或部分数据源不可用时，记录原因并继续完成其余可用检查。\n\n## 3. 输入与输出约定\n\n- **输入参数（可选）**：说明 target、mode、threshold 等参数的含义、默认值和自动探测策略。\n- **输出交付物**：明确报告、JSON 或文件等交付形式，以及必须包含的模块。\n\n## 4. 标准执行工作流\n\n1. **前置探活与信息采集**：检查运行环境、依赖工具与目标可用性；关键参数无法推断时先向用户简短确认。\n2. **核心处理 / 数据收集**：执行分析、脚本调用或规则校验，优先复用包内 references/ 与 scripts/ 的既有逻辑。\n3. **诊断关联与分级判定**：归纳结果、去噪并进行严重程度分级。\n4. **结果校验与报告输出**：核对输出完整性、准确性和安全边界，再输出最终结论。\n\n## 5. 判定规则与参考映射\n\n| 检查项 / 维度 | 正常标准 | 警告阈值 | 严重阈值 | 常见根因方向 |\n| :--- | :--- | :--- | :--- | :--- |\n| 指标 A | 说明正常标准 | 说明警告条件 | 说明严重条件 | 说明常见触发原因 |\n| 指标 B | 说明正常标准 | 说明警告条件 | 说明严重条件 | 说明常见触发原因 |\n\n> 较长规则或命令可放入 references/，并在此处链接说明。\n\n## 6. 输出报告模板\n\n### 核心结论\n- **整体状态**：正常 / 存在隐患 / 需立即处理\n- **一句话摘要**：概括最关键的发现或执行结果。\n\n### 异常与风险明细\n- **[严重程度] 问题标题**：现象与指标、可能根因、影响范围。\n\n### 关键数据 / 执行摘要\n- 列出核心指标快照、处理统计或变更清单。\n\n### 下一步建议\n1. **立即处理（高优先级）**：给出可直接执行的排查或止血动作。\n2. **长期优化（中低优先级）**：给出预防、自动化或配置优化建议。`;
  let lastSource = source;
  let candidates: SkillPackage[] = [];
  let selected: string[] = [];
  let targets: Record<string, string> = {};
  let displayNames: Record<string, string> = {};
  let applicableObjects: Record<string, string> = {};
  let skillTags: Record<string, string> = {};
  let descriptions: Record<string, string> = {};
  let licenses: Record<string, string> = {};
  let compatibilities: Record<string, string> = {};
  let allowedTools: Record<string, string> = {};
  let skillVersions: Record<string, string> = {};
  let catalog: SkillCatalogItem[] = [];
  let message = '';
  let fieldError = '';
  let publishValidationRequested = false;
  let publishConfirmation = false;
  let releaseNote = '';
  let createdDraft: SkillVersion | null = null;
  let previewing = false;
  let importing = false;
  let controller: AbortController | null = null;
  let snapshot: File | null = null;
  let workspaceImportFile: File | null = null;
  const columns = [
    { key: 'name', label: '技能', width: '28%' },
    { key: 'report', label: '兼容性报告' },
    { key: 'target', label: '导入方式', width: '30%' }
  ];
  const applicableObjectOptions = [
    'Application',
    'Host',
    'Docker',
    'Kubernetes',
    'MCP',
    'Repository',
    'Artifact',
    'KnowledgeBase',
    'PostgreSQL',
    'MySQL',
    'Oracle',
    'OceanBase',
    'MongoDB',
    'Redis',
    'TongRDS',
    'Elasticsearch',
    'MinIO',
    'Nacos',
    'Nginx',
    'TongHttpServer',
    'Kafka',
    'RabbitMQ',
    'Prometheus'
  ];
  $: scopeOptions = scopes.map((s) => ({
    value: s.id,
    label: s.name,
    icon:
      s.type === 'platform'
        ? 'lucide:Building2'
        : s.type === 'team'
          ? 'lucide:Building'
          : 'lucide:FolderKanban'
  }));
  $: updateOptions = [
    { value: '', label: '新建技能' },
    ...catalog
      .filter((s) => s.scope_id === targetScope && s.source !== 'built-in')
      .map((s) => ({ value: s.id, label: `新增版本：${s.name}` }))
  ];
  $: targetScopeLabel =
    scopeOptions.find((option) => option.value === targetScope)?.label ?? '';
  $: createNameError = skillNameError(createName);
  $: createSkillVersionError = skillVersionError(createSkillVersion);
  $: createEditingFile = createFiles.find(
    (file) => file.path === createSelectedPath
  );
  $: createFileDirty = Boolean(
    !createEditingFile ||
    createNewFilePath.trim() !== createEditingFile.path ||
    (typeof createEditingFile.content === 'string'
      ? createFileDraft !== createEditingFile.content
      : createFileDraftBinary !== createEditingFile.content)
  );
  $: workspaceMode = create || Boolean(workspace);
  $: if (workspace && workspace.key !== workspaceKey) loadWorkspace(workspace);
  $: if (workspaceMode && source !== lastSource) {
    lastSource = source;
    syncCreateFormFromSource();
  }
  $: {
    const file = createFileDraftBinary;
    const path = createSelectedPath;
    if (file !== createImagePreviewFile || path !== createImagePreviewPath) {
      if (createImagePreview) URL.revokeObjectURL(createImagePreview);
      createImagePreviewFile = file;
      createImagePreviewPath = path;
      const type = file ? attachmentMime(path, file) : '';
      createImagePreview =
        file && type.startsWith('image/')
          ? URL.createObjectURL(new Blob([file], { type }))
          : '';
    }
  }

  function resetPreview() {
    controller?.abort();
    controller = null;
    previewing = false;
    candidates = [];
    selected = [];
    snapshot = null;
    message = '';
    fieldError = '';
  }
  function cancel() {
    resetPreview();
    onCancel();
  }
  function base64Bytes(value: string) {
    const raw = atob(value);
    const bytes = new Uint8Array(raw.length);
    for (let index = 0; index < raw.length; index++)
      bytes[index] = raw.charCodeAt(index);
    return bytes;
  }
  function base64(value: Uint8Array) {
    let output = '';
    for (const byte of value) output += String.fromCharCode(byte);
    return btoa(output);
  }
  const imageMimeTypes: Record<string, string> = {
    apng: 'image/apng',
    avif: 'image/avif',
    gif: 'image/gif',
    jpeg: 'image/jpeg',
    jpg: 'image/jpeg',
    png: 'image/png',
    svg: 'image/svg+xml',
    webp: 'image/webp'
  };
  function fileExtension(path: string) {
    return path.split('/').pop()?.split('.').pop()?.toLowerCase() ?? '';
  }
  function attachmentMime(path: string, file?: File) {
    return (
      file?.type ||
      imageMimeTypes[fileExtension(path)] ||
      'application/octet-stream'
    );
  }
  function workspaceFile(path: string, content: string): CreateFile {
    const bytes = base64Bytes(content);
    try {
      const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
      if (!text.includes('\0')) return { path, content: text, persisted: true };
    } catch {
      // Binary files remain binary in the shared workspace.
    }
    return {
      path,
      content: new File([bytes], path.split('/').pop() || 'file', {
        type: attachmentMime(path)
      }),
      persisted: true
    };
  }
  function loadWorkspace(value: SkillWorkspace) {
    const skill = value.files.find((file) => file.path === 'SKILL.md');
    if (!skill) return;
    workspaceKey = value.key;
    targetScope = value.scopeId;
    source = new TextDecoder('utf-8', { fatal: true }).decode(
      base64Bytes(skill.content)
    );
    lastSource = source;
    createFiles = value.files
      .filter((file) => file.path !== 'SKILL.md')
      .map((file) => workspaceFile(file.path, file.content));
    createSelectedPath = 'SKILL.md';
    createNewFileDirectory = '';
    createNewFilePath = '';
    createFileDraft = '';
    createFileDraftBinary = null;
    createMetadataExpanded = false;
    syncCreateFormFromSource();
  }
  async function importWorkspace(file: File | null) {
    if (!workspaceMode || !file || importing) return;
    importing = true;
    fieldError = '';
    message = '';
    try {
      const body = new FormData();
      body.append('file', file);
      const result = await api.extractSkillImport(targetScope, body);
      const skill = result.item.files.find((item) => item.path === 'SKILL.md');
      if (!skill) throw new Error('技能包中缺少 SKILL.md。');
      source = new TextDecoder('utf-8', { fatal: true }).decode(
        base64Bytes(skill.content)
      );
      lastSource = source;
      createFiles = result.item.files
        .filter((item) => item.path !== 'SKILL.md')
        .map((item) => workspaceFile(item.path, item.content));
      createSelectedPath = 'SKILL.md';
      createNewFileDirectory = '';
      createNewFilePath = '';
      createFileDraft = '';
      createFileDraftBinary = null;
      publishValidationRequested = false;
      syncCreateFormFromSource();
    } catch (error) {
      message = errorMessage(error, '技能包导入失败');
    } finally {
      workspaceImportFile = null;
      importing = false;
    }
  }
  onDestroy(() => {
    controller?.abort();
    if (createImagePreview) URL.revokeObjectURL(createImagePreview);
  });
  function formData() {
    const body = new FormData();
    if (snapshot) body.append('file', snapshot);
    return body;
  }
  function values(value: string) {
    return value
      .split(/[,，;；]/)
      .map((item) => item.trim())
      .filter(Boolean);
  }
  function skillNameError(value: string) {
    const name = value.trim();
    if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(name) || name.length > 64)
      return '技能名称须为 1–64 位小写字母、数字或单个连字符。';
    if (name.endsWith('-builtin')) return '技能名称不能使用 -builtin 后缀。';
    return '';
  }
  function skillVersionError(value: string) {
    return /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(value.trim())
      ? ''
      : '技能版本必须使用 x.x.x 格式，例如 1.2.3。';
  }
  function selectOptions(base: string[], selected: string[]) {
    return [...new Set([...base, ...selected])].map((value) => ({
      value,
      label: value
    }));
  }
  function selectedValue(value: string | string[]) {
    return Array.isArray(value) ? value.join(', ') : value;
  }
  function normalizedApplicableValue(value: string | string[]) {
    return [...new Set(Array.isArray(value) ? value : values(value))].join(
      ', '
    );
  }
  function changeTarget(root: string, target: string) {
    targets = { ...targets, [root]: target };
  }
  function sourceValue(key: string) {
    const match = source.match(new RegExp(`^\\s*${key}:\\s*(.*)$`, 'm'));
    if (!match) return '';
    const value = match[1].trim();
    try {
      return value.startsWith('"') ? String(JSON.parse(value)) : value;
    } catch {
      return value;
    }
  }
  function syncCreateFormFromSource() {
    const name = sourceValue('name');
    if (name) createName = name;
    const displayName = sourceValue('display');
    createDisplayName = displayName || createName;
    createDisplayNameCustomized = Boolean(
      displayName && displayName !== createName
    );
    createApplicableObjects = normalizedApplicableValue(sourceValue('objects'));
    createDescription = sourceValue('description');
    createLicense = sourceValue('license') || 'MIT';
    createCompatibility = sourceValue('compatibility');
    createAllowedTools = sourceValue('allowed-tools');
    createSkillVersion = sourceValue('version');
    createTags = sourceValue('tags');
  }
  function differs(value: string, original: string) {
    return values(value).join(',') !== values(original).join(',');
  }
  function createSource() {
    const match = source.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$/);
    if (!match) return source;
    const lines = match[1].split(/\r?\n/);
    const setScalar = (key: string, value: string, keepEmpty = true) => {
      const index = lines.findIndex((line) => line.startsWith(`${key}:`));
      if (value.trim() || keepEmpty) {
        if (index >= 0)
          lines[index] = `${key}: ${JSON.stringify(value.trim())}`;
        else lines.unshift(`${key}: ${JSON.stringify(value.trim())}`);
      } else if (index >= 0) lines.splice(index, 1);
    };
    setScalar('name', createName);
    setScalar('description', createDescription);
    setScalar('license', createLicense);
    setScalar('compatibility', createCompatibility);
    setScalar('allowed-tools', createAllowedTools);
    let metadata = lines.findIndex((line) => line.trim() === 'metadata:');
    if (metadata < 0) {
      lines.push('metadata:');
      metadata = lines.length - 1;
    }
    const end = () => {
      let index = metadata + 1;
      while (index < lines.length && /^\s/.test(lines[index])) index++;
      return index;
    };
    const setMetadata = (key: string, value: string, keepEmpty = false) => {
      const stop = end();
      const index = lines.findIndex(
        (line, position) =>
          position > metadata &&
          position < stop &&
          line.trimStart().startsWith(`${key}:`)
      );
      if (value.trim() || keepEmpty) {
        const line = `  ${key}: ${JSON.stringify(value.trim())}`;
        if (index >= 0) lines[index] = line;
        else lines.splice(stop, 0, line);
      } else if (index >= 0) lines.splice(index, 1);
    };
    setMetadata('objects', createApplicableObjects, true);
    setMetadata('display', createDisplayName);
    setMetadata('version', createSkillVersion, true);
    setMetadata('tags', createTags, true);
    return `---\n${lines.join('\n')}\n---\n${match[2]}`;
  }
  function validCreatePath(value: string, currentPath = '') {
    const path = value.trim().replaceAll('\\', '/');
    if (!path) throw new Error('请输入文件名。');
    if (
      !createNewFileDirectory ||
      !path.startsWith(`${createNewFileDirectory}/`)
    )
      throw new Error(`文件路径须以 ${createNewFileDirectory}/ 开头。`);
    const parts = path.split('/');
    if (parts.some((part) => !part || part === '.' || part === '..'))
      throw new Error('文件路径不能包含空目录、. 或 ..。');
    if (
      createFiles.some(
        (file) =>
          file.path !== currentPath &&
          file.path.toLowerCase() === path.toLowerCase()
      )
    )
      throw new Error('已存在相同路径的附属文件。');
    return path;
  }
  function directoryFiles(directory: string) {
    return createFiles.filter((file) => file.path.startsWith(`${directory}/`));
  }
  function selectCreateFile(path: string) {
    const selected = createFiles.find((file) => file.path === path);
    createSelectedPath = path;
    createFileMenu = '';
    createNewFileDirectory = path.split('/')[0];
    createNewFilePath = path;
    createFileDraft =
      typeof selected?.content === 'string' ? selected.content : '';
    createFileDraftBinary =
      selected?.content instanceof File ? selected.content : null;
    void tick().then(() => {
      const tab = path === 'SKILL.md' ? path : path.split('/')[0];
      createTabs
        ?.querySelector<HTMLButtonElement>(`[data-file-tab="${tab}"]`)
        ?.focus();
    });
  }
  function closeCreateFileMenu(event: MouseEvent) {
    if (
      createFileMenu &&
      createTabs &&
      !createTabs.contains(event.target as Node)
    )
      createFileMenu = '';
  }
  function startCreateFile(directory: string) {
    createFileMenu = '';
    createNewFileDirectory = directory;
    let number = 1;
    let path = `${directory}/new.md`;
    while (
      createFiles.some((file) => file.path.toLowerCase() === path.toLowerCase())
    ) {
      number += 1;
      path = `${directory}/new-${number}.md`;
    }
    createFiles = [...createFiles, { path, content: '', persisted: false }];
    createNewFilePath = path;
    createSelectedPath = path;
    createFileDraft = '';
    createFileDraftBinary = null;
    fieldError = '';
  }
  async function prepareCreateFile(file: File) {
    const reader = file.stream().getReader();
    let loaded = 0;
    let displayedProgress = -1;
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      loaded += value.byteLength;
      const progress = Math.min(100, Math.round((loaded / file.size) * 100));
      if (progress === displayedProgress) continue;
      displayedProgress = progress;
      createFilePreparationProgress = progress;
      await tick();
    }
  }
  function saveCreateFile() {
    const existing = createFiles.find(
      (file) => file.path === createSelectedPath
    );
    if (!createNewFileDirectory) {
      fieldError = '';
      return;
    }
    try {
      const path = validCreatePath(createNewFilePath, existing?.path);
      createFiles = existing
        ? createFiles.map((file) =>
            file.path === existing.path
              ? {
                  ...file,
                  path,
                  content: createFileDraftBinary ?? createFileDraft
                }
              : file
          )
        : [
            ...createFiles,
            {
              path,
              content: createFileDraftBinary ?? createFileDraft,
              persisted: false
            }
          ];
      createSelectedPath = path;
      createNewFileDirectory = path.split('/')[0];
      createNewFilePath = path;
      fieldError = '';
    } catch (error) {
      fieldError = errorMessage(error, '附属文件路径无效');
    }
  }
  async function addUploadedCreateFile(directory: string, file: File | null) {
    if (!file) return;
    try {
      createFileMenu = '';
      createNewFileDirectory = directory;
      createNewFilePath = `${directory}/${file.name}`;
      createSelectedPath = createNewFilePath;
      createFileDraft = '';
      createFileDraftBinary = file;
      validCreatePath(createNewFilePath);
      createFilePreparing = true;
      createFilePreparationProgress = 0;
      fieldError = '';
      await tick();
      await prepareCreateFile(file);
      const targetPath = validCreatePath(createNewFilePath);
      createFiles = [
        ...createFiles,
        { path: targetPath, content: file, persisted: false }
      ];
      createSelectedPath = targetPath;
      createNewFileDirectory = targetPath.split('/')[0];
      createNewFilePath = targetPath;
    } catch (error) {
      fieldError = errorMessage(error, '附属文件路径无效');
    } finally {
      createFilePreparing = false;
      createFilePreparationProgress = null;
    }
  }
  function removeCreateFile(path: string) {
    createFiles = createFiles.filter((file) => file.path !== path);
    if (createSelectedPath === path) {
      createSelectedPath = 'SKILL.md';
      createNewFileDirectory = '';
      createNewFilePath = '';
      createFileDraft = '';
      createFileDraftBinary = null;
    }
  }
  async function createUpload(validate = true) {
    const content = createSource();
    if (validate && !targetScope) {
      fieldError = '请选择有管理权限的范围。';
      return null;
    }
    if (validate && createNameError) {
      fieldError = createNameError;
      return null;
    }
    if (validate && createSkillVersionError) {
      fieldError = createSkillVersionError;
      return null;
    }
    if (validate && !/^---\r?\n[\s\S]*?\r?\n---/.test(content)) {
      fieldError = 'SKILL.md 必须以 YAML frontmatter 开始。';
      return null;
    }
    if (validate && !sourceValue('description')) {
      fieldError = 'SKILL.md 必须包含 description。';
      return null;
    }
    const upload = createFiles.length
      ? new File(
          [
            await createSkillPackage([
              { path: 'SKILL.md', content },
              ...createFiles
            ])
          ],
          `${createName}.zip`,
          { type: 'application/zip' }
        )
      : new File([content], 'SKILL.md', { type: 'text/markdown' });
    if (validate && upload.size > 16 * 1024 * 1024) {
      fieldError = '上传文件不能超过 16 MiB。';
      return null;
    }
    return upload;
  }
  async function saveCreate(
    action: 'draft' | 'publish' = 'draft',
    publishNote = ''
  ) {
    if (importing) return;
    publishValidationRequested = action === 'publish';
    fieldError = '';
    message = '';
    const upload = await createUpload(action === 'publish');
    if (!upload) {
      if (action === 'publish' && fieldError) message = fieldError;
      return;
    }
    importing = true;
    try {
      const body = new FormData();
      body.append('file', upload);
      body.append(
        'selections',
        JSON.stringify([
          {
            root: '.',
            status: action === 'draft' ? 'disabled' : 'active',
            name: createDisplayName || '',
            description: createDescription,
            compatibility: createCompatibility,
            version: createSkillVersion,
            objects: values(createApplicableObjects),
            tags: values(createTags)
          }
        ])
      );
      const itemsToSave = createdDraft
        ? [
            await api.updateSkillVersion(
              createdDraft.skill_id,
              createdDraft.id,
              {
                files: await workspaceFiles(createSource())
              }
            )
          ]
        : (await api.importSkills(targetScope, body)).items;
      createdDraft = itemsToSave[0] ?? null;
      const items =
        action === 'publish'
          ? await Promise.all(
              itemsToSave.map((item) =>
                api.publishSkillVersion(item.skill_id, item.id, publishNote)
              )
            )
          : itemsToSave;
      await onImported(items, targetScope);
    } catch (error) {
      message = errorMessage(error, '保存失败，请检查 SKILL.md 与技能名称。');
    } finally {
      importing = false;
    }
  }
  async function saveWorkspace(
    action: 'draft' | 'publish' = 'draft',
    publishNote = ''
  ) {
    if (!workspace || !onWorkspaceSave || importing) return;
    const content = createSource();
    publishValidationRequested = action === 'publish';
    message = '';
    if (action === 'publish' && !targetScope) {
      fieldError = '请选择有管理权限的范围。';
      message = fieldError;
      return;
    }
    if (action === 'publish' && createNameError) {
      fieldError = createNameError;
      message = fieldError;
      return;
    }
    if (action === 'publish' && createSkillVersionError) {
      fieldError = createSkillVersionError;
      message = fieldError;
      return;
    }
    if (action === 'publish' && !/^---\r?\n[\s\S]*?\r?\n---/.test(content)) {
      fieldError = 'SKILL.md 必须以 YAML frontmatter 开始。';
      message = fieldError;
      return;
    }
    if (action === 'publish' && !sourceValue('description')) {
      fieldError = 'SKILL.md 必须包含 description。';
      message = fieldError;
      return;
    }
    importing = true;
    try {
      const files = await workspaceFiles(content);
      await onWorkspaceSave({
        files,
        action,
        releaseNote: publishNote
      });
    } catch (error) {
      message = errorMessage(error, '保存技能失败');
    } finally {
      importing = false;
    }
  }
  async function workspaceFiles(
    content: string
  ): Promise<SkillWorkspaceFile[]> {
    const files = [
      { path: 'SKILL.md', content: base64(new TextEncoder().encode(content)) }
    ];
    for (const file of createFiles) {
      const bytes =
        typeof file.content === 'string'
          ? new TextEncoder().encode(file.content)
          : new Uint8Array(await file.content.arrayBuffer());
      files.push({ path: file.path, content: base64(bytes) });
    }
    return files;
  }
  function requestPublish() {
    if (importing) return;
    publishConfirmation = true;
  }
  async function confirmPublish() {
    publishConfirmation = false;
    if (workspace) await saveWorkspace('publish', releaseNote);
    else await saveCreate('publish', releaseNote);
  }
  async function preview() {
    resetPreview();
    if (!targetScope) {
      fieldError = '请选择有管理权限的范围。';
      return;
    }
    const upload = file;
    if (!upload || !upload.size) {
      fieldError = '请选择技能文件，或填写 SKILL.md。';
      return;
    }
    if (upload.size > 16 * 1024 * 1024) {
      fieldError = '上传文件不能超过 16 MiB。';
      return;
    }
    snapshot = upload;
    previewing = true;
    const abort = new AbortController();
    controller = abort;
    try {
      const [report, skills] = await Promise.all([
        api.previewSkillImport(targetScope, formData(), abort.signal),
        api.skillOptions(targetScope)
      ]);
      if (abort.signal.aborted) return;
      candidates = report.items;
      catalog = skills;
      selected = candidates
        .filter((p) => !p.issues.some((i) => i.severity === 'error'))
        .map((p) => p.root);
      targets = {};
      displayNames = Object.fromEntries(
        candidates.map((p) => [
          p.root,
          p.document.frontmatter.metadata?.['display'] ??
            p.document.frontmatter.name
        ])
      );
      applicableObjects = Object.fromEntries(
        candidates.map((p) => [
          p.root,
          normalizedApplicableValue(
            p.document.frontmatter.metadata?.['objects'] ?? ''
          )
        ])
      );
      skillTags = Object.fromEntries(
        candidates.map((p) => [
          p.root,
          p.document.frontmatter.metadata?.tags ?? ''
        ])
      );
      descriptions = Object.fromEntries(
        candidates.map((p) => [p.root, p.document.frontmatter.description])
      );
      compatibilities = Object.fromEntries(
        candidates.map((p) => [
          p.root,
          p.document.frontmatter.compatibility ?? ''
        ])
      );
      licenses = Object.fromEntries(
        candidates.map((p) => [p.root, p.document.frontmatter.license ?? 'MIT'])
      );
      allowedTools = Object.fromEntries(
        candidates.map((p) => [
          p.root,
          p.document.frontmatter.allowed_tools ?? ''
        ])
      );
      skillVersions = Object.fromEntries(
        candidates.map((p) => [
          p.root,
          p.document.frontmatter.metadata?.version ?? ''
        ])
      );
    } catch (error) {
      if (!abort.signal.aborted)
        message = errorMessage(error, '技能包预览失败');
    } finally {
      if (controller === abort) {
        previewing = false;
        controller = null;
      }
    }
  }
  async function confirmImport() {
    if (importing || !snapshot || !selected.length) return;
    importing = true;
    message = '';
    try {
      const body = formData();
      body.append(
        'selections',
        JSON.stringify(
          selected.map((root) => ({
            root,
            skill_id: targets[root] || undefined,
            name: displayNames[root] || '',
            description: descriptions[root] || '',
            license: licenses[root] || '',
            compatibility: compatibilities[root] || '',
            allowed_tools: allowedTools[root] || '',
            version: skillVersions[root] || '',
            objects: values(applicableObjects[root] || ''),
            tags: values(skillTags[root] || '')
          }))
        )
      );
      const result = await api.importSkills(targetScope, body);
      await onImported(result.items, targetScope);
    } catch (error) {
      message = errorMessage(
        error,
        '导入失败，请检查技能名称是否重复及目标范围权限。'
      );
    } finally {
      importing = false;
    }
  }
</script>

<svelte:window on:click={closeCreateFileMenu} />

<ModalDialog
  title={workspace ? workspace.title : create ? '新增技能' : '导入技能'}
  description={workspace
    ? (workspace.description ?? '编辑技能包的属性、文件和工具使用说明。')
    : create
      ? '创建可复用的技能包及其附属文件。'
      : '导入标准 SKILL.md 或技能包归档。'}
  size="wide"
  dialogClass={`skill-workspace-dialog ${createEditorFullscreen ? 'skill-editor-fullscreen' : ''}`}
  contentClass="modal-dialog-content-fill"
  fullscreen={createEditorFullscreen}
  autoHeight={false}
  resizable={!createEditorFullscreen}
  message={message || workspace?.message || ''}
  busy={importing}
  busyLabel={workspaceMode
    ? workspace?.confirmLabel === '发布'
      ? '正在发布…'
      : '正在保存…'
    : '正在导入…'}
  confirmLabel={workspaceMode
    ? (workspace?.confirmLabel ?? '保存')
    : candidates.length
      ? '确认导入'
      : '校验并预览'}
  confirmDisabled={workspaceMode
    ? importing
    : previewing || (candidates.length > 0 && !selected.length)}
  showConfirm={!workspaceMode}
  onCancel={cancel}
  onConfirm={workspace
    ? saveWorkspace
    : create
      ? saveCreate
      : candidates.length
        ? confirmImport
        : preview}
>
  <div slot="actions">
    {#if workspaceMode}<button
        class="secondary"
        disabled={importing}
        on:click={() =>
          void (workspace ? saveWorkspace('draft') : saveCreate('draft'))}
        >暂存</button
      ><button
        class="primary skill-publish"
        disabled={importing}
        on:click={requestPublish}>发布</button
      >{:else if previewing}<button class="secondary" on:click={resetPreview}
        >停止预览</button
      >
    {:else if candidates.length}<button
        class="secondary"
        disabled={importing}
        on:click={resetPreview}>重新选择</button
      >{/if}
  </div>
  <div
    class="skill-import-form"
    class:skill-create-import-form={workspaceMode && !candidates.length}
  >
    {#if !workspaceMode}<FormField label="技能范围" required asLabel={false}>
        <DropdownSelect
          options={scopeOptions}
          value={targetScope}
          ariaLabel="技能范围"
          showIcons
          iconTone="scope"
          disabled={previewing || importing || candidates.length > 0}
          on:change={(e) => {
            targetScope = String(e.detail);
            resetPreview();
          }}
        />
      </FormField>{/if}
    {#if !candidates.length}
      {#if workspaceMode}<div class="skill-editor-form">
          <div class="skill-section-heading skill-metadata-heading">
            <div class="skill-section-title">
              <h3>属性</h3>
              <span class="skill-metadata-note"
                >表单字段与 SKILL.md字段自动联动</span
              >
            </div>
            <div class="skill-metadata-heading-actions">
              <button
                class="skill-metadata-toggle"
                class:collapsed={!createMetadataExpanded}
                type="button"
                aria-label={createMetadataExpanded
                  ? '收起元数据'
                  : '展开元数据'}
                aria-expanded={createMetadataExpanded}
                on:click={() =>
                  (createMetadataExpanded = !createMetadataExpanded)}
                >{createMetadataExpanded ? '收起' : '展开'}</button
              >
              <div class="skill-metadata-scope">
                <DropdownSelect
                  options={scopeOptions}
                  value={targetScope}
                  ariaLabel="技能范围"
                  showIcons
                  iconTone="scope"
                  disabled={previewing ||
                    Boolean(workspace?.scopeReadonly) ||
                    !!createdDraft}
                  on:change={(e) => (targetScope = String(e.detail))}
                />
              </div>
            </div>
          </div>
          <div
            class="skill-metadata-fields"
            class:collapsed={!createMetadataExpanded}
          >
            <div class="skill-field-row skill-identification-row">
              <FormField
                label="技能名称"
                className="skill-form-display"
                labelNote={sourceValue('display') !== createDisplayName
                  ? '与 SKILL.md 不一致，校验时以表单值为准。'
                  : ''}
                ><TextInput
                  value={createDisplayName}
                  ariaLabel="技能名称"
                  placeholder="默认与技能标识一致"
                  disabled={previewing}
                  on:value={(e) => {
                    createDisplayName = String(e.detail);
                    createDisplayNameCustomized = true;
                    source = createSource();
                  }}
                /></FormField
              >
              <FormField
                label="技能标识"
                className="skill-form-name"
                required
                error={publishValidationRequested ? createNameError : ''}
                labelNote={sourceValue('name') !== createName
                  ? '与 SKILL.md 不一致，校验时以表单值为准。'
                  : ''}
                ><TextInput
                  value={createName}
                  ariaLabel="技能标识"
                  disabled={previewing}
                  readonly={Boolean(workspace?.nameReadonly) || !!createdDraft}
                  on:value={(e) => {
                    createName = String(e.detail);
                    if (!createDisplayNameCustomized)
                      createDisplayName = createName;
                    source = createSource();
                  }}
                /></FormField
              >
              <FormField
                label="技能版本"
                required
                className="skill-form-version"
                error={publishValidationRequested
                  ? createSkillVersionError
                  : ''}
                labelNote={sourceValue('version') !== createSkillVersion
                  ? '与 SKILL.md 不一致，校验时以表单值为准。'
                  : ''}
                ><TextInput
                  value={createSkillVersion}
                  ariaLabel="技能版本"
                  placeholder="例如 1.2.3"
                  disabled={previewing}
                  on:value={(e) => {
                    createSkillVersion = String(e.detail);
                    source = createSource();
                  }}
                /></FormField
              >
              <FormField
                label="技能标签"
                className="skill-form-tags"
                labelNote={differs(createTags, sourceValue('tags'))
                  ? '与 SKILL.md 不一致，校验时以表单值为准。'
                  : ''}
                asLabel={false}
                ><DropdownSelect
                  options={selectOptions(
                    [
                      '诊断',
                      '巡检',
                      '监控',
                      '报告',
                      '优化',
                      '维护',
                      ...catalog.flatMap((skill) => skill.tags)
                    ],
                    values(createTags)
                  )}
                  value={values(createTags)}
                  multiple
                  taggedSelection
                  compactTags
                  searchable
                  allowCustom
                  placeholder="选择或输入技能标签"
                  ariaLabel="技能标签"
                  disabled={previewing}
                  on:value={(e) => {
                    createTags = selectedValue(e.detail);
                    source = createSource();
                  }}
                /></FormField
              >
              <FormField
                label="适用对象"
                className="skill-form-objects"
                labelNote={differs(
                  createApplicableObjects,
                  sourceValue('objects')
                )
                  ? '与 SKILL.md 不一致，校验时以表单值为准。'
                  : ''}
                asLabel={false}
                ><DropdownSelect
                  options={selectOptions(
                    applicableObjectOptions,
                    values(createApplicableObjects)
                  )}
                  value={values(createApplicableObjects)}
                  multiple
                  taggedSelection
                  compactTags
                  searchable
                  allowCustom
                  placeholder="选择或输入适用对象"
                  ariaLabel="技能适用对象"
                  disabled={previewing}
                  on:value={(e) => {
                    createApplicableObjects = normalizedApplicableValue(
                      e.detail
                    );
                    source = createSource();
                  }}
                /></FormField
              >
            </div>
            <div class="skill-field-row skill-details-fields">
              <FormField
                label="技能描述"
                required
                className="skill-form-description"
                labelNote={createDescription !== sourceValue('description')
                  ? '与 SKILL.md 不一致，校验时以表单值为准。'
                  : ''}
                ><TextInput
                  value={createDescription}
                  ariaLabel="技能描述"
                  placeholder="描述此技能的用途，以及适合在什么任务中使用"
                  disabled={previewing}
                  on:value={(e) => {
                    createDescription = String(e.detail);
                    source = createSource();
                  }}
                /></FormField
              >
              <FormField
                label="兼容说明"
                className="skill-form-compatibility"
                labelNote={createCompatibility !== sourceValue('compatibility')
                  ? '与 SKILL.md 不一致，校验时以表单值为准。'
                  : ''}
                ><TextInput
                  value={createCompatibility}
                  ariaLabel="兼容说明"
                  placeholder="例如需要特定运行环境或版本"
                  disabled={previewing}
                  on:value={(e) => {
                    createCompatibility = String(e.detail);
                    source = createSource();
                  }}
                /></FormField
              >
              <FormField
                label="许可类型"
                className="skill-form-license"
                labelNote={createLicense !== sourceValue('license')
                  ? '与 SKILL.md 不一致，校验时以表单值为准。'
                  : ''}
                ><TextInput
                  value={createLicense}
                  ariaLabel="许可类型"
                  placeholder="例如 MIT"
                  disabled={previewing}
                  on:value={(e) => {
                    createLicense = String(e.detail);
                    source = createSource();
                  }}
                /></FormField
              >
              <FormField
                label="允许工具"
                className="skill-form-allowed-tools"
                labelNote={createAllowedTools !== sourceValue('allowed-tools')
                  ? '与 SKILL.md 不一致，校验时以表单值为准。'
                  : ''}
                ><TextInput
                  value={createAllowedTools}
                  ariaLabel="允许工具"
                  placeholder="填写允许工具名，以空格分隔；留空表示未声明"
                  disabled={previewing}
                  on:value={(e) => {
                    createAllowedTools = String(e.detail);
                    source = createSource();
                  }}
                /></FormField
              >
            </div>
          </div>
          <div class="skill-section-heading skill-workspace-heading">
            <h3>技能</h3>
            <div class="skill-workspace-heading-actions">
              <FileUpload
                file={workspaceImportFile}
                className="skill-workspace-import"
                accept=".md,.zip,.tar.gz,.tgz,.skill"
                ariaLabel="导入技能包"
                placeholder="导入技能包"
                disabled={importing || previewing}
                on:change={(event) => void importWorkspace(event.detail)}
              />
            </div>
          </div>
          <div class="skill-create-layout">
            <div
              class="skill-create-editor"
              class:has-file-draft={Boolean(createNewFileDirectory)}
            >
              <nav
                class="skill-create-tabs"
                aria-label="技能包文件"
                bind:this={createTabs}
              >
                <button
                  class:active={createSelectedPath === 'SKILL.md'}
                  data-file-tab="SKILL.md"
                  type="button"
                  on:click={() => selectCreateFile('SKILL.md')}>SKILL.md</button
                >
                {#each createDirectories as directory}
                  <div class="skill-create-folder-tab">
                    <button
                      class:active={createSelectedPath.startsWith(
                        `${directory}/`
                      )}
                      data-file-tab={directory}
                      type="button"
                      aria-expanded={createFileMenu === directory}
                      on:click={() =>
                        (createFileMenu =
                          createFileMenu === directory ? '' : directory)}
                      >{directory}<small
                        >{directoryFiles(directory).length}</small
                      ></button
                    >
                    {#if createFileMenu === directory}<div
                        class="skill-create-file-menu"
                      >
                        {#each directoryFiles(directory) as item}
                          <div class="skill-create-file-menu-file">
                            <button
                              type="button"
                              on:click={() => selectCreateFile(item.path)}
                              >{item.path.slice(directory.length + 1)}</button
                            >{#if item.persisted}<CircleCheck
                                class="skill-create-file-status"
                                size={14}
                                aria-label="已持久化"
                                data-tooltip="已持久化"
                              />{:else}<Clock3
                                class="skill-create-file-status"
                                size={14}
                                aria-label="未持久化"
                                data-tooltip="未持久化"
                              />{/if}<button
                              class="icon-button delete-action"
                              type="button"
                              aria-label={`删除 ${item.path}`}
                              data-tooltip="删除文件"
                              disabled={previewing || importing}
                              on:click={() => removeCreateFile(item.path)}
                              ><X size={14} /></button
                            >
                          </div>
                        {/each}
                        <div class="skill-create-file-menu-actions">
                          <button
                            class="skill-create-file-menu-action"
                            type="button"
                            disabled={previewing || importing}
                            on:click={() => startCreateFile(directory)}
                            >新增文件</button
                          >
                          <span
                            class="skill-create-file-menu-action-separator"
                            aria-hidden="true">|</span
                          >
                          <label
                            class:disabled={previewing ||
                              importing ||
                              createFilePreparing}
                            class="skill-create-file-menu-action skill-create-file-menu-upload"
                          >
                            <span>上传文件</span>
                            <input
                              type="file"
                              aria-label={`上传 ${directory} 文件`}
                              disabled={previewing ||
                                importing ||
                                createFilePreparing}
                              on:change={(event) =>
                                void addUploadedCreateFile(
                                  directory,
                                  event.currentTarget.files?.[0] ?? null
                                )}
                            />
                          </label>
                        </div>
                      </div>{/if}
                  </div>
                {/each}
              </nav>
              {#if createNewFileDirectory}<div class="skill-create-new-file">
                  <TextInput
                    value={createNewFilePath}
                    ariaLabel="新建技能文件路径"
                    placeholder={`例如：${createNewFileDirectory}/runbook.md`}
                    disabled={previewing || importing}
                    invalid={Boolean(fieldError)}
                    invalidMode="bubble"
                    invalidMessage={fieldError}
                    on:value={(event) => (
                      (createNewFilePath = String(event.detail)),
                      (fieldError = '')
                    )}
                  />
                  {#if createFilePreparing}<span
                      class="skill-create-file-preparing"
                      role="status"
                      aria-label={`文件准备进度 ${createFilePreparationProgress ?? 0}%`}
                      ><span
                        class="skill-create-file-progress"
                        aria-hidden="true"
                        ><span
                          style={`width: ${createFilePreparationProgress ?? 0}%`}
                        ></span><strong
                          >{createFilePreparationProgress ?? 0}%</strong
                        ></span
                      ></span
                    >{:else}<button
                      class="primary skill-create-file-save"
                      type="button"
                      disabled={previewing || importing || !createFileDirty}
                      on:click={saveCreateFile}>保存</button
                    >{#if createFiles.some((file) => file.path === createSelectedPath)}<button
                        class="skill-create-file-delete"
                        type="button"
                        aria-label={`删除 ${createSelectedPath}`}
                        disabled={previewing || importing}
                        on:click={() => removeCreateFile(createSelectedPath)}
                        >删除</button
                      >{/if}{/if}
                </div>{/if}
              <div class="skill-create-panel-body">
                {#if createSelectedPath === 'SKILL.md'}<MarkdownEditor
                    bind:value={source}
                    rows={20}
                    ariaLabel="SKILL.md 内容"
                    placeholder="填写标准 SKILL.md，包括 description、license、compatibility、allowed-tools 和 Markdown 正文"
                    disabled={previewing || importing}
                    preserveFrontmatter
                    fillHeight
                    bind:expanded={createEditorFullscreen}
                  />{:else if createFileDraftBinary}{#if createImagePreview}<div
                      class="skill-create-image-preview"
                    >
                      <img
                        src={createImagePreview}
                        alt={`预览 ${createSelectedPath}`}
                        on:error={() => {
                          URL.revokeObjectURL(createImagePreview);
                          createImagePreview = '';
                        }}
                      />
                    </div>{:else}<div class="skill-create-binary-file">
                      <dl>
                        <div>
                          <dt>文件名</dt>
                          <dd>{createFileDraftBinary.name}</dd>
                        </div>
                        <div>
                          <dt>路径</dt>
                          <dd>{createSelectedPath}</dd>
                        </div>
                        <div>
                          <dt>大小</dt>
                          <dd>{formatFileSize(createFileDraftBinary.size)}</dd>
                        </div>
                        <div>
                          <dt>类型</dt>
                          <dd>
                            {attachmentMime(
                              createSelectedPath,
                              createFileDraftBinary
                            )}
                          </dd>
                        </div>
                      </dl>
                      <FileUpload
                        file={createFileDraftBinary}
                        ariaLabel={`替换 ${createSelectedPath}`}
                        placeholder="选择替换文件"
                        disabled={previewing || importing}
                        on:change={(event) =>
                          (createFileDraftBinary = event.detail)}
                      />
                    </div>{/if}{:else}<MarkdownEditor
                    bind:value={createFileDraft}
                    rows={20}
                    ariaLabel={`编辑 ${createSelectedPath}`}
                    placeholder="填写文件内容"
                    disabled={previewing || importing}
                    fillHeight
                    bind:expanded={createEditorFullscreen}
                  />{/if}
              </div>
            </div>
            <div class="skill-create-tools-column">
              <FormField
                label="工具速览"
                labelNote="按对象查看工具说明。"
                labelNoteTone="muted"
                className="skill-tool-catalog-field"
                asLabel={false}
                ><div class="skill-create-panel-body">
                  <SkillToolCatalog
                    applicableObjects={values(createApplicableObjects)}
                    mcpResources={workspace?.mcpResources ?? []}
                  />
                </div></FormField
              >
            </div>
          </div>
        </div>
      {:else}<FormField
          label="技能包"
          required
          error={fieldError}
          asLabel={false}
          ><FileUpload
            bind:file
            accept=".md,.zip,.tar.gz,.tgz,.skill"
            ariaLabel="选择技能包"
            placeholder="SKILL.md / ZIP / tar.gz / .skill（可含 references、assets、scripts）"
            disabled={previewing}
            on:change={() => (fieldError = '')}
          /></FormField
        >{/if}
    {:else}
      <p class="skill-hint">
        已发现 {candidates.length} 个候选。Skill 名称全局唯一；同名内容不会自动覆盖，须明确选择“新增版本”或修改
        SKILL.md 的 name。导入后为草稿。
      </p>
      <ExpandableTable
        {columns}
        rows={candidates}
        rowKey={(p) => p.root}
        selectable
        selectedIds={selected}
        canSelectRow={(p) =>
          !importing &&
          !p.issues.some((i: { severity: string }) => i.severity === 'error')}
        onSelectionChange={(ids) => (selected = ids)}
      >
        <svelte:fragment slot="cell" let:row let:column>
          {#if column.key === 'name'}<strong
              >{row.document.frontmatter.name || '无法解析'}</strong
            >
            <p class="skill-hint">{row.root}</p>
            <p>{row.document.frontmatter.description}</p>
          {:else if column.key === 'report'}
            {#if !row.issues.length}<span
                >标准格式校验通过；运行权限仍由平台控制。</span
              >{/if}
            {#each row.issues as issue}<p
                class:theme-status-danger={issue.severity === 'error'}
                class:theme-status-warning={issue.severity === 'warning'}
              >
                {issue.path}：{issue.message}
              </p>{/each}
            {#if row.document.frontmatter.compatibility}<p>
                环境要求：{row.document.frontmatter.compatibility}
              </p>{/if}
          {:else}
            <FormField label="导入方式" asLabel={false}
              ><DropdownSelect
                options={updateOptions}
                value={targets[row.root] || ''}
                ariaLabel={`导入方式 ${row.root}`}
                disabled={importing}
                on:change={(e) => changeTarget(row.root, String(e.detail))}
              /></FormField
            >
            <div class="skill-field-row skill-import-identification-row">
              <FormField label="技能范围" required
                ><TextInput
                  value={targetScopeLabel}
                  ariaLabel={`技能范围 ${row.root}`}
                  readonly
                /></FormField
              >
              <FormField
                label="技能名称"
                className="skill-form-display"
                labelNote={(displayNames[row.root] || '') !==
                (row.document.frontmatter.metadata?.['display'] ??
                  row.document.frontmatter.name)
                  ? '与 SKILL.md 不一致，导入时以表单值为准。'
                  : ''}
                ><TextInput
                  value={displayNames[row.root] || ''}
                  ariaLabel={`技能名称 ${row.root}`}
                  placeholder="默认与技能标识一致"
                  disabled={importing}
                  on:value={(e) =>
                    (displayNames = {
                      ...displayNames,
                      [row.root]: String(e.detail)
                    })}
                /></FormField
              >
              <FormField label="技能标识" required className="skill-form-name"
                ><TextInput
                  value={row.document.frontmatter.name}
                  ariaLabel={`技能标识 ${row.root}`}
                  readonly
                /></FormField
              >
              <FormField
                label="技能版本"
                required
                className="skill-form-version"
                error={skillVersionError(skillVersions[row.root] || '')}
                labelNote={(skillVersions[row.root] || '') !==
                (row.document.frontmatter.metadata?.version ?? '')
                  ? '与 SKILL.md 不一致，导入时以表单值为准。'
                  : ''}
                ><TextInput
                  value={skillVersions[row.root] || ''}
                  ariaLabel={`技能版本 ${row.root}`}
                  placeholder="例如 1.2.3"
                  disabled={importing}
                  on:value={(e) =>
                    (skillVersions = {
                      ...skillVersions,
                      [row.root]: String(e.detail)
                    })}
                /></FormField
              >
              <FormField
                label="技能标签"
                className="skill-form-tags"
                labelNote={differs(
                  skillTags[row.root] || '',
                  row.document.frontmatter.metadata?.tags || ''
                )
                  ? '与 SKILL.md 不一致，导入时以表单值为准。'
                  : ''}
                asLabel={false}
                ><DropdownSelect
                  options={selectOptions(
                    [
                      '诊断',
                      '巡检',
                      '监控',
                      '报告',
                      '优化',
                      '维护',
                      ...catalog.flatMap((skill) => skill.tags)
                    ],
                    values(skillTags[row.root] || '')
                  )}
                  value={values(skillTags[row.root] || '')}
                  multiple
                  taggedSelection
                  compactTags
                  searchable
                  allowCustom
                  placeholder="选择或输入技能标签"
                  ariaLabel={`技能标签 ${row.root}`}
                  disabled={importing}
                  on:value={(e) =>
                    (skillTags = {
                      ...skillTags,
                      [row.root]: selectedValue(e.detail)
                    })}
                /></FormField
              >
              <FormField
                label="适用对象"
                className="skill-form-objects"
                labelNote={differs(
                  applicableObjects[row.root] || '',
                  row.document.frontmatter.metadata?.['objects'] || ''
                )
                  ? '与 SKILL.md 不一致，导入时以表单值为准。'
                  : ''}
                asLabel={false}
                ><DropdownSelect
                  options={selectOptions(
                    applicableObjectOptions,
                    values(applicableObjects[row.root] || '')
                  )}
                  value={values(applicableObjects[row.root] || '')}
                  multiple
                  taggedSelection
                  compactTags
                  searchable
                  allowCustom
                  placeholder="选择或输入适用对象"
                  ariaLabel={`适用对象 ${row.root}`}
                  disabled={importing}
                  on:value={(e) =>
                    (applicableObjects = {
                      ...applicableObjects,
                      [row.root]: normalizedApplicableValue(e.detail)
                    })}
                /></FormField
              >
            </div>
            <div class="skill-field-row skill-details-fields">
              <FormField
                label="技能描述"
                required
                className="skill-form-description"
                labelNote={(descriptions[row.root] || '') !==
                row.document.frontmatter.description
                  ? '与 SKILL.md 不一致，导入时以表单值为准。'
                  : ''}
                ><TextInput
                  value={descriptions[row.root] || ''}
                  ariaLabel={`技能描述 ${row.root}`}
                  placeholder="描述技能的用途和适用场景"
                  disabled={importing}
                  on:value={(e) =>
                    (descriptions = {
                      ...descriptions,
                      [row.root]: String(e.detail)
                    })}
                /></FormField
              >
              <FormField
                label="兼容说明"
                className="skill-form-compatibility"
                labelNote={(compatibilities[row.root] || '') !==
                (row.document.frontmatter.compatibility ?? '')
                  ? '与 SKILL.md 不一致，导入时以表单值为准。'
                  : ''}
                ><TextInput
                  value={compatibilities[row.root] || ''}
                  ariaLabel={`兼容说明 ${row.root}`}
                  placeholder="例如需要特定运行环境或版本"
                  disabled={importing}
                  on:value={(e) =>
                    (compatibilities = {
                      ...compatibilities,
                      [row.root]: String(e.detail)
                    })}
                /></FormField
              >
              <FormField
                label="许可类型"
                className="skill-form-license"
                labelNote={(licenses[row.root] || '') !==
                (row.document.frontmatter.license ?? '')
                  ? '与 SKILL.md 不一致，导入时以表单值为准。'
                  : ''}
                ><TextInput
                  value={licenses[row.root] || ''}
                  ariaLabel={`许可类型 ${row.root}`}
                  placeholder="例如 MIT"
                  disabled={importing}
                  on:value={(e) =>
                    (licenses = {
                      ...licenses,
                      [row.root]: String(e.detail)
                    })}
                /></FormField
              >
              <FormField
                label="允许工具"
                className="skill-form-allowed-tools"
                labelNote={(allowedTools[row.root] || '') !==
                (row.document.frontmatter.allowed_tools ?? '')
                  ? '与 SKILL.md 不一致，导入时以表单值为准。'
                  : ''}
                ><TextInput
                  value={allowedTools[row.root] || ''}
                  ariaLabel={`允许工具 ${row.root}`}
                  placeholder="填写允许工具名，以空格分隔；留空表示未声明"
                  disabled={importing}
                  on:value={(e) =>
                    (allowedTools = {
                      ...allowedTools,
                      [row.root]: String(e.detail)
                    })}
                /></FormField
              >
            </div>
          {/if}
        </svelte:fragment>
      </ExpandableTable>
    {/if}
    {#if previewing}<p role="status">正在读取并校验技能包…</p>{/if}
  </div>
</ModalDialog>
{#if publishConfirmation}<ModalDialog
    title="发布技能版本"
    description="发布时会自动记录当前用户为该版本的发布者。"
    confirmLabel="确认发布"
    size="small"
    onCancel={() => (publishConfirmation = false)}
    onConfirm={() => void confirmPublish()}
    ><FormField label="版本说明">
      <textarea
        class="skill-release-note"
        bind:value={releaseNote}
        maxlength="2000"
        placeholder="简要说明本版本新增、调整或修复的内容。"
        aria-label="版本说明"
      ></textarea>
    </FormField>
    <p class="skill-release-note-hint">
      仅用于平台版本追溯，不写入 SKILL.md 或导出的技能包。
    </p></ModalDialog
  >{/if}
