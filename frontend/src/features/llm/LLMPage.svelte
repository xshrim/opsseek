<script lang="ts">
  import { changedFields } from '../../lib/changes';
  import EmptyState from '../../components/EmptyState.svelte';
  import { tick } from 'svelte';
  import { Cpu, Plus, Pencil, X, RefreshCw, Save, Trash2 } from 'lucide-svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import ConnectionTest from '../../components/ConnectionTest.svelte';
  import EntityBrandIcon from '../../components/EntityBrandIcon.svelte';
  import FieldLabel from '../../components/FieldLabel.svelte';
  import IconPicker from '../../components/IconPicker.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import ScopeLevelBadge from '../../components/ScopeLevelBadge.svelte';
  import IconValue from '../../components/IconValue.svelte';
  import MessageBanner from '../../components/MessageBanner.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import Switch from '../../components/Switch.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import { providerTypeOptions } from './providerCatalog';
  import ProviderBrandIcon from './ProviderBrandIcon.svelte';
  import { providerBrandIconValue } from '../../lib/iconifyIcons';
  import {
    api,
    type EngineCatalogItem,
    type Provider,
    type ProviderConfig,
    type ProviderModel,
    type AIConnectionResult
  } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';
  import type { ScopeChoice } from '../../lib/scope';

  export let providers: Provider[] = [];
  export let scopeId = '';
  export let scopeName: (id: string) => string;
  export let scopeType: (id: string) => string = () => 'platform';
  export let scopeChoices: ScopeChoice[] = [];
  export let providerManageScopeOptions: ScopeChoice[] = [];
  export let canManageProvider = false;
  export let canManageEngine = false;
  export let onProvidersChanged: (items: Provider[]) => void = () => {};
  export let onNotice: (message: string) => void = () => {};
  export let onError: (message: string) => void = () => {};

  type ScenarioTag = { value: string; label: string; hint: string };
  const scenarioTags: ScenarioTag[] = [
    { value: 'general', label: '通用', hint: '默认执行' },
    { value: 'diagnosis', label: '诊断', hint: '故障分析' },
    { value: 'inspection', label: '巡检', hint: '定时检查' },
    { value: 'workflow', label: '工作流', hint: '流程执行' }
  ];
  const modelTags = [
    { value: 'text', label: '文本' },
    { value: 'stream', label: '流式' },
    { value: 'tool_calling', label: '工具' },
    { value: 'reasoning', label: '推理' },
    { value: 'embedding', label: '向量' },
    { value: 'audio', label: '音频' },
    { value: 'vision', label: '视觉' },
    { value: 'image_generation', label: '生图' }
  ];
  const defaultModelTags = ['text', 'stream', 'tool_calling'];
  const fallbackCapabilityTerms = [
    '智能体循环',
    '上下文编排',
    '工具调用',
    '工具网关',
    '技能编排',
    '专家路由',
    '结构化输出',
    '检索增强',
    '工作流编排',
    '流式事件'
  ];

  let engines: EngineCatalogItem[] = [];
  let bindings: Array<{ scope_id: string; engine_id: string; tag: string }> =
    [];
  let selectedEngineId = '';
  let selectedProviderId = '';
  let drawerOpen = false;
  let editingProvider = false;
  let editingEngine = false;
  let busy = false;
  let testingProviders: Record<string, boolean> = {};
  let engineDraft: {
    name: string;
    description: string;
    icon: string;
    capabilities: string[];
    tags: string[];
    status: string;
  } = {
    name: '',
    description: '',
    icon: 'lucide:Cpu',
    capabilities: [],
    tags: [],
    status: 'active'
  };
  let capabilityMenuOpen = false;
  let capabilitySearch = '';
  let capabilityInput: HTMLInputElement;
  let capabilityTerms: string[] = [...fallbackCapabilityTerms];
  let providerDraft: ProviderDraft = emptyProvider();
  let engineErrors: Record<string, string> = {};
  let providerErrors: Record<string, string> = {};
  let sourceProviders: Provider[] = providers;
  let providerSearch = '';
  let loadedScopeId = '';
  let providerEditorMessage = '';
  let providerEditorMessageTone: 'success' | 'error' = 'success';
  let providerEditorMessageTimer: number | null = null;
  let providerDraftTestOverride:
    NonNullable<Provider['last_connection_test']> | undefined;
  let engineEditorMessage = '';
  let engineEditorMessageTone: 'success' | 'error' = 'success';
  let engineEditorMessageTimer: number | null = null;
  // Keep the shared scopeName prop for the page contract; the drawer subtitle no longer renders scope text.
  $: void scopeName;
  $: providerSelectOptions = providerTypeOptions.map((option) => ({
    value: option.value,
    label: option.label,
    icon: providerBrandIconValue(option.value) || 'lucide:Bot'
  }));

  type ProviderDraft = {
    id?: string;
    name: string;
    status: string;
    icon: string;
    tags: string[];
    scopeId: string;
    providerType: string;
    protocol: string;
    baseUrl: string;
    apiKey: string;
    timeoutSeconds: number;
    maxConcurrency: number;
    rateLimitPerMinute: number;
    defaultModel: string;
    models: DraftModel[];
  };
  type DraftModel = ProviderModel & { tags: string[] };

  function emptyModel(): DraftModel {
    return {
      name: '',
      context_window_tokens: 128000,
      max_output_tokens: 128000,
      temperature: 0.2,
      temperature_mutable: true,
      tags: [...defaultModelTags],
      status: 'active',
      priority: 1
    };
  }
  function emptyProvider(): ProviderDraft {
    return {
      name: '',
      status: 'active',
      icon: 'lucide:Bot',
      tags: ['general'],
      scopeId: '',
      providerType: 'openai_compatible',
      protocol: 'chat_completions',
      baseUrl: '',
      apiKey: '',
      timeoutSeconds: 60,
      maxConcurrency: 5,
      rateLimitPerMinute: 0,
      defaultModel: '',
      models: [emptyModel()]
    };
  }
  function modelTagsOf(model: ProviderModel) {
    const tags = model.tags;
    return tags.filter((tag) => tag !== 'structured_output');
  }
  function engineCapabilities(engine: EngineCatalogItem) {
    return Array.isArray(engine.config?.capabilities)
      ? engine.config.capabilities.map(String).filter(Boolean)
      : [];
  }
  function capabilityValues() {
    return engineDraft.capabilities.map((item) => item.trim()).filter(Boolean);
  }
  function capabilityTagClass(tag: string) {
    return `tag-${tag}`;
  }
  function setEngineDraft(engine: EngineCatalogItem | null) {
    const capabilities = engine
      ? engineCapabilities(engine)
      : [...fallbackCapabilityTerms];
    const missingTerms = capabilities.filter(
      (term) =>
        !capabilityTerms.some(
          (item) => item.toLowerCase() === term.toLowerCase()
        )
    );
    if (missingTerms.length)
      capabilityTerms = [...capabilityTerms, ...missingTerms];
    engineDraft = {
      name: engine?.name ?? '',
      description: engine?.description ?? '',
      icon: engine?.icon || 'lucide:Cpu',
      capabilities,
      tags: engine?.tags?.length ? [...engine.tags] : ['general'],
      status: engine?.status === 'disabled' ? 'disabled' : 'active'
    };
    capabilitySearch = '';
    capabilityMenuOpen = false;
  }
  $: filteredCapabilityTerms = capabilityTerms.filter(
    (term) =>
      !engineDraft.capabilities.some(
        (value) => value.toLowerCase() === term.toLowerCase()
      ) &&
      (!capabilitySearch.trim() ||
        term.toLowerCase().includes(capabilitySearch.trim().toLowerCase()))
  );
  function defaultModelOf(provider: Provider): ProviderModel | undefined {
    return (
      provider.config.models?.find(
        (model) => model.name === provider.config.default_model
      ) ?? provider.config.models?.[0]
    );
  }
  function providerModelSummary(provider: Provider) {
    const models = [...(provider.config.models ?? [])];
    const defaultName = provider.config.default_model || models[0]?.name;
    const defaultIndex = models.findIndex(
      (model) => model.name === defaultName
    );
    if (defaultIndex > 0) {
      const [defaultModel] = models.splice(defaultIndex, 1);
      models.unshift(defaultModel);
    }
    return {
      visible: models.slice(0, 2),
      hidden: Math.max(0, models.length - 2)
    };
  }
  function modelCapabilityLabels(model: ProviderModel | undefined) {
    return (model ? modelTagsOf(model) : []).map(
      (tag) => modelTags.find((item) => item.value === tag)?.label ?? tag
    );
  }
  function providerMatches(provider: Provider) {
    const query = providerSearch.trim().toLowerCase();
    if (!query) return true;
    const modelValues = (provider.config.models ?? []).flatMap((model) => [
      model.name,
      ...modelTagsOf(model),
      ...modelCapabilityLabels(model)
    ]);
    return [provider.name, provider.config.base_url, ...modelValues].some(
      (value) =>
        String(value ?? '')
          .toLowerCase()
          .includes(query)
    );
  }
  function scopeLevelLabel(type: string) {
    return (
      (
        { platform: '平台', team: '团队', project: '项目' } as Record<
          string,
          string
        >
      )[type] ?? '当前级别'
    );
  }
  function scopeLevelIcon(type: string) {
    return (
      (
        {
          platform: 'lucide:PanelsTopLeft',
          team: 'lucide:Building',
          project: 'lucide:Boxes'
        } as Record<string, string>
      )[type] ?? 'lucide:PanelsTopLeft'
    );
  }
  function providerScopeDropdownOptions(currentScopeId: string) {
    const scopes = providerManageScopeOptions.some(
      (item) => item.id === currentScopeId
    )
      ? providerManageScopeOptions
      : [
          ...providerManageScopeOptions,
          ...scopeChoices.filter((item) => item.id === currentScopeId)
        ];
    return scopes.map((scope) => ({
      value: scope.id,
      label: `${scopeLevelLabel(scope.type)} · ${scope.name}`,
      icon: scopeLevelIcon(scope.type)
    }));
  }
  $: if (providers !== sourceProviders) {
    sourceProviders = providers;
    if (!selectedProviderId && providers[0]) {
      selectedProviderId = providers[0].id;
      if (!editingProvider) drawerOpen = true;
    }
  }
  $: selectedProvider = sourceProviders.find(
    (item) => item.id === selectedProviderId
  );
  $: providerDraftTest = providerDraft.id
    ? (providerDraftTestOverride ??
      sourceProviders.find((item) => item.id === providerDraft.id)
        ?.last_connection_test)
    : undefined;
  $: filteredProviders = sourceProviders.filter(providerMatches);
  $: selectedEngine =
    engines.find((item) => item.id === selectedEngineId) ?? engines[0];
  $: if (scopeId && scopeId !== loadedScopeId) {
    loadedScopeId = scopeId;
    void loadCatalog();
  }

  async function loadCatalog() {
    try {
      const [engineResult, bindingResult, providerResult, termResult] =
        await Promise.all([
          api.engines(scopeId),
          api.engineBindings(scopeId),
          api.providers(scopeId),
          api.engineCapabilityTerms()
        ]);
      if (scopeId !== loadedScopeId) return;
      engines = engineResult.items;
      bindings = bindingResult;
      capabilityTerms = termResult.items.length
        ? termResult.items
        : [...fallbackCapabilityTerms];
      sourceProviders = providerResult.items;
      onProvidersChanged(providerResult.items);
      providerSearch = '';
      selectedEngineId =
        engines.find((item) => item.tags?.includes('general'))?.id ??
        engines[0]?.id ??
        '';
      selectedProviderId = sourceProviders[0]?.id ?? '';
      drawerOpen = Boolean(sourceProviders[0]);
    } catch (error) {
      onError(describeError(error, '大模型目录加载失败'));
    }
  }
  async function reloadProviders(): Promise<Provider[]> {
    const result = await api.providers(scopeId);
    sourceProviders = result.items;
    onProvidersChanged(result.items);
    if (!selectedProviderId && result.items[0]) {
      selectedProviderId = result.items[0].id;
      if (!editingProvider) drawerOpen = true;
    }
    return result.items;
  }
  function describeError(error: unknown, fallback: string) {
    return formatErrorMessage(error, fallback, {
      forbidden: '当前账号没有管理权限。'
    });
  }
  function clearProviderEditorMessage() {
    if (providerEditorMessageTimer !== null) {
      window.clearTimeout(providerEditorMessageTimer);
      providerEditorMessageTimer = null;
    }
    providerEditorMessage = '';
    onNotice('');
    onError('');
  }
  function setProviderEditorMessage(
    message: string,
    tone: 'success' | 'error'
  ) {
    if (providerEditorMessageTimer !== null) {
      window.clearTimeout(providerEditorMessageTimer);
    }
    providerEditorMessage = message;
    providerEditorMessageTone = tone;
    providerEditorMessageTimer = window.setTimeout(() => {
      providerEditorMessage = '';
      providerEditorMessageTimer = null;
    }, 5_000);
  }
  function providerEditorNotice(message: string) {
    if (editingProvider) {
      setProviderEditorMessage(message, 'success');
      onNotice('');
      onError('');
      return;
    }
    onNotice(message);
  }
  function providerEditorError(message: string) {
    if (editingProvider) {
      setProviderEditorMessage(message, 'error');
      onNotice('');
      onError('');
      return;
    }
    onError(message);
  }
  function selectProvider(provider: Provider) {
    selectedProviderId = provider.id;
    drawerOpen = true;
    editingProvider = false;
    providerDraftTestOverride = undefined;
    clearProviderEditorMessage();
    providerDraft = toDraft(provider);
  }
  function editProviderFromList(provider: Provider) {
    if (!canManageProvider) return;
    selectProvider(provider);
    openEditProvider();
  }
  function toDraft(provider: Provider): ProviderDraft {
    const config = provider.config;
    return {
      id: provider.id,
      name: provider.name,
      status: provider.status,
      icon: config.icon || 'lucide:Bot',
      tags: provider.tags?.length ? [...provider.tags] : ['general'],
      scopeId: provider.scope_id,
      providerType: config.provider_type || 'openai_compatible',
      protocol: config.protocol || 'chat_completions',
      baseUrl: config.base_url || '',
      apiKey: '',
      timeoutSeconds: config.timeout_seconds || 60,
      maxConcurrency: config.max_concurrency || 5,
      rateLimitPerMinute: config.rate_limit_per_minute || 0,
      defaultModel: config.default_model || config.models?.[0]?.name || '',
      models: config.models.map((model) => ({
        ...model,
        tags: [...model.tags]
      }))
    };
  }
  function openNewProvider() {
    if (editingProvider && !providerDraft.id) return;
    providerDraft = { ...emptyProvider(), scopeId };
    providerDraftTestOverride = undefined;
    providerErrors = {};
    clearProviderEditorMessage();
    editingProvider = true;
    drawerOpen = true;
  }
  function openEditProvider() {
    if (selectedProvider) {
      providerDraft = toDraft(selectedProvider);
      providerDraftTestOverride = undefined;
      providerErrors = {};
      clearProviderEditorMessage();
      editingProvider = true;
      drawerOpen = true;
    }
  }
  function cancelProviderEdit() {
    providerErrors = {};
    providerDraftTestOverride = undefined;
    clearProviderEditorMessage();
    editingProvider = false;
    if (selectedProvider) providerDraft = toDraft(selectedProvider);
    else drawerOpen = false;
  }
  function toggleProviderTag(tag: string) {
    if (!canManageProvider || busy) return;
    providerDraft = {
      ...providerDraft,
      tags: isBound(providerDraft.tags, tag)
        ? providerDraft.tags.filter((item) => item !== tag)
        : [...providerDraft.tags, tag]
    };
  }
  function openEditEngine(engine: EngineCatalogItem) {
    selectedEngineId = engine.id;
    setEngineDraft(engine);
    engineErrors = {};
    clearEngineEditorMessage();
    editingEngine = true;
  }
  function clearEngineEditorMessage() {
    if (engineEditorMessageTimer !== null) {
      window.clearTimeout(engineEditorMessageTimer);
      engineEditorMessageTimer = null;
    }
    engineEditorMessage = '';
    onNotice('');
    onError('');
  }
  function setEngineEditorMessage(message: string, tone: 'success' | 'error') {
    if (engineEditorMessageTimer !== null) {
      window.clearTimeout(engineEditorMessageTimer);
    }
    engineEditorMessage = message;
    engineEditorMessageTone = tone;
    engineEditorMessageTimer = window.setTimeout(() => {
      engineEditorMessage = '';
      engineEditorMessageTimer = null;
    }, 5_000);
  }
  function engineEditorNotice(message: string) {
    if (editingEngine) {
      setEngineEditorMessage(message, 'success');
      onNotice('');
      onError('');
      return;
    }
    onNotice(message);
  }
  function engineEditorError(message: string) {
    if (editingEngine) {
      setEngineEditorMessage(message, 'error');
      onNotice('');
      onError('');
      return;
    }
    onError(message);
  }
  function cancelEngineEdit() {
    clearEngineEditorMessage();
    editingEngine = false;
  }
  function selectCapability(term: string) {
    const value = term.trim();
    if (!value) return;
    if (
      !capabilityTerms.some(
        (item) => item.toLowerCase() === value.toLowerCase()
      )
    )
      capabilityTerms = [...capabilityTerms, value];
    if (
      !engineDraft.capabilities.some(
        (item) => item.toLowerCase() === value.toLowerCase()
      )
    ) {
      engineDraft = {
        ...engineDraft,
        capabilities: [...engineDraft.capabilities, value]
      };
    }
    capabilitySearch = '';
    capabilityMenuOpen = false;
  }
  function toggleCapability(term: string) {
    const selected = engineDraft.capabilities.some(
      (item) => item.toLowerCase() === term.toLowerCase()
    );
    engineDraft = {
      ...engineDraft,
      capabilities: selected
        ? engineDraft.capabilities.filter(
            (item) => item.toLowerCase() !== term.toLowerCase()
          )
        : [...engineDraft.capabilities, term]
    };
  }
  function handleCapabilityKeydown(event: KeyboardEvent) {
    if (event.key === 'Enter') {
      event.preventDefault();
      const term = capabilitySearch.trim();
      if (term) selectCapability(term);
    }
    if (event.key === 'Escape') capabilityMenuOpen = false;
  }
  function openCapabilityMenu() {
    capabilitySearch = '';
    capabilityMenuOpen = !capabilityMenuOpen;
    if (capabilityMenuOpen) void tick().then(() => capabilityInput?.focus());
  }
  async function persistCapabilityTerms(values: string[]) {
    for (const term of values) {
      const result = await api.createEngineCapabilityTerm(term);
      if (
        !capabilityTerms.some(
          (item) => item.toLowerCase() === result.term.toLowerCase()
        )
      )
        capabilityTerms = [...capabilityTerms, result.term].sort((a, b) =>
          a.localeCompare(b)
        );
    }
  }
  function toggleModelTag(model: DraftModel, tag: string) {
    model.tags = model.tags.includes(tag)
      ? model.tags.filter((item) => item !== tag)
      : [...model.tags, tag];
    providerDraft.models = providerDraft.models;
  }
  function addModel() {
    providerDraft.models = [...providerDraft.models, emptyModel()];
  }
  function removeModel(index: number) {
    if (providerDraft.models.length > 1)
      providerDraft.models = providerDraft.models.filter(
        (_, item) => item !== index
      );
  }
  function setDraftDefault(model: DraftModel) {
    providerDraft.defaultModel = model.name;
  }
  function renameDraftModel(model: DraftModel, value: string) {
    const previousName = model.name;
    model.name = value;
    if (providerDraft.defaultModel === previousName)
      providerDraft.defaultModel = value;
    providerDraft.models = [...providerDraft.models];
  }
  function providerConfig(): ProviderConfig {
    return {
      provider_type: providerDraft.providerType,
      protocol: providerDraft.protocol,
      base_url: providerDraft.baseUrl,
      timeout_seconds: providerDraft.timeoutSeconds,
      max_concurrency: providerDraft.maxConcurrency,
      rate_limit_per_minute: providerDraft.rateLimitPerMinute,
      default_model:
        providerDraft.defaultModel || providerDraft.models[0]?.name,
      icon: providerDraft.icon,
      models: providerDraft.models.map((model) => ({
        ...model,
        tags: [...model.tags]
      }))
    };
  }
  function providerTypeLabel(value: string) {
    return (
      providerTypeOptions.find((option) => option.value === value)?.label ??
      'OpenAI 兼容'
    );
  }
  function selectProviderType(value: string) {
    const option = providerTypeOptions.find((item) => item.value === value);
    providerDraft = {
      ...providerDraft,
      providerType: value,
      protocol:
        value === 'anthropic' ? 'anthropic_messages' : 'chat_completions',
      baseUrl: option?.baseURL ?? ''
    };
  }
  function parseNumber(value: unknown) {
    if (value === '' || value === null || value === undefined) return null;
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : null;
  }
  function validBaseURL(value: string) {
    try {
      const url = new URL(value.trim());
      return (
        (url.protocol === 'http:' || url.protocol === 'https:') &&
        Boolean(url.hostname)
      );
    } catch {
      return false;
    }
  }
  function validateEngineDraft() {
    const errors: Record<string, string> = {};
    if (!engineDraft.name.trim()) errors.name = 'required';
    return errors;
  }
  function validationMessage(error: string | undefined) {
    if (error === 'required') return '此项为必填项。';
    if (error === 'duplicate') return '不能与其他模型名称重复。';
    if (error === 'invalid') return '请检查填写值或格式。';
    return '请检查此项填写内容。';
  }
  function validateProviderDraft() {
    const errors: Record<string, string> = {};
    if (!providerDraft.name.trim()) errors.name = 'required';
    if (
      !providerTypeOptions.some(
        (option) => option.value === providerDraft.providerType
      )
    )
      errors.providerType = 'invalid';
    if (!providerDraft.baseUrl.trim()) errors.baseUrl = 'required';
    else if (!validBaseURL(providerDraft.baseUrl)) errors.baseUrl = 'invalid';

    const timeout = parseNumber(providerDraft.timeoutSeconds);
    if (timeout === null || timeout < 0 || timeout > 300)
      errors.timeoutSeconds = 'invalid';
    const concurrency = parseNumber(providerDraft.maxConcurrency);
    if (concurrency === null || concurrency < 1)
      errors.maxConcurrency = 'invalid';
    const rateLimit = parseNumber(providerDraft.rateLimitPerMinute);
    if (rateLimit === null || rateLimit < 0)
      errors.rateLimitPerMinute = 'invalid';

    if (providerDraft.models.length === 0) {
      errors.models = 'required';
    }
    const seenNames = new Map<string, number>();
    providerDraft.models.forEach((model, index) => {
      const name = model.name.trim();
      const nameKey = name.toLowerCase();
      if (!name) errors[`models.${index}.name`] = 'required';
      else if (seenNames.has(nameKey))
        errors[`models.${index}.name`] = 'duplicate';
      else seenNames.set(nameKey, index);

      const contextWindow = parseNumber(model.context_window_tokens);
      if (contextWindow === null || contextWindow <= 0)
        errors[`models.${index}.context`] = 'invalid';
      const maxOutput = parseNumber(model.max_output_tokens);
      if (maxOutput !== null && maxOutput <= 0)
        errors[`models.${index}.maxOutput`] = 'invalid';
      const temperature = parseNumber(model.temperature);
      if (temperature === null || temperature < 0 || temperature > 2)
        errors[`models.${index}.temperature`] = 'invalid';
    });
    if (
      providerDraft.defaultModel.trim() &&
      !providerDraft.models.some(
        (model) =>
          model.name === providerDraft.defaultModel && model.status === 'active'
      )
    ) {
      errors.defaultModel = 'invalid';
    }
    return errors;
  }
  async function saveProvider() {
    providerErrors = validateProviderDraft();
    clearProviderEditorMessage();
    if (Object.keys(providerErrors).length > 0) {
      return;
    }
    busy = true;
    try {
      const selectedTags = [...providerDraft.tags];
      const body = {
        scope_id: providerDraft.scopeId || scopeId,
        name: providerDraft.name.trim(),
        status: providerDraft.status,
        config: providerConfig(),
        ...(providerDraft.apiKey.trim()
          ? { api_key: providerDraft.apiKey.trim() }
          : {})
      };
      const changes = changedFields(selectedProvider ?? {}, body);
      if (changes.config) {
        const config = changedFields(
          selectedProvider?.config ?? {},
          body.config
        );
        if (Object.keys(config).length) Object.assign(changes, { config });
        else delete changes.config;
      }
      const saved =
        providerDraft.id && selectedProvider
          ? Object.keys(changes).length
            ? await api.updateProvider(providerDraft.id, changes)
            : selectedProvider
          : await api.createProvider(body);
      await syncProviderBindings(
        saved.id,
        providerDraft.status === 'active' ? selectedTags : [],
        providerDraft.scopeId || scopeId
      );
      const refreshedProviders = await reloadProviders();
      selectedProviderId = saved.id;
      providerDraft = toDraft(
        refreshedProviders.find((item) => item.id === saved.id) ?? saved
      );
      providerDraftTestOverride = undefined;
      providerErrors = {};
      providerEditorNotice('渠道已保存');
      editingProvider = false;
      void testProvider(
        refreshedProviders.find((item) => item.id === saved.id) ?? saved
      );
    } catch (error) {
      providerEditorError(describeError(error, '保存渠道失败'));
    } finally {
      busy = false;
    }
  }
  async function deleteProvider(provider: Provider) {
    if (!canManageProvider || busy) return;
    if (
      typeof window !== 'undefined' &&
      !window.confirm(`确定删除渠道“${provider.name}”吗？`)
    )
      return;
    busy = true;
    try {
      await api.deleteProvider(provider.id);
      const remaining = providers.filter((item) => item.id !== provider.id);
      onProvidersChanged(remaining);
      if (selectedProviderId === provider.id) {
        selectedProviderId = remaining[0]?.id ?? '';
        drawerOpen = Boolean(selectedProviderId);
        editingProvider = false;
      }
      onNotice(`渠道“${provider.name}”已删除`);
    } catch (error) {
      onError(describeError(error, '删除渠道失败'));
    } finally {
      busy = false;
    }
  }
  async function syncEngineBindings(engineId: string, selectedTags: string[]) {
    const selected = new Set(selectedTags);
    const localBindings = bindings.filter(
      (item) => item.engine_id === engineId && item.scope_id === scopeId
    );
    for (const tag of scenarioTags) {
      if (selected.has(tag.value)) {
        await api.setEngineBinding(scopeId, tag.value, engineId);
      } else if (localBindings.some((item) => item.tag === tag.value)) {
        await api.removeEngineBinding(scopeId, tag.value, engineId);
      }
    }
  }
  async function syncProviderBindings(
    providerId: string,
    selectedTags: string[],
    bindingScopeId: string
  ) {
    const selected = new Set(selectedTags);
    const localBindings = await api.providerBindings(bindingScopeId);
    for (const tag of scenarioTags) {
      if (selected.has(tag.value)) {
        await api.setProviderBinding(bindingScopeId, tag.value, providerId);
      } else if (
        localBindings.some(
          (item) => item.tag === tag.value && item.provider_id === providerId
        )
      ) {
        await api.removeProviderBinding(bindingScopeId, tag.value);
      }
    }
  }
  async function reloadEngineCatalog() {
    const [engineResult, bindingResult] = await Promise.all([
      api.engines(scopeId),
      api.engineBindings(scopeId)
    ]);
    engines = engineResult.items;
    bindings = bindingResult;
  }
  async function toggleProviderStatus(provider: Provider) {
    const status = provider.status === 'active' ? 'disabled' : 'active';
    try {
      const updated = await api.updateProvider(provider.id, { status });
      sourceProviders = sourceProviders.map((item) =>
        item.id === updated.id ? updated : item
      );
      onProvidersChanged(sourceProviders);
      onNotice(status === 'active' ? '渠道已启用。' : '渠道已停用。');
    } catch (error) {
      onError(describeError(error, '更新渠道状态失败'));
    }
  }
  async function saveEngine() {
    engineErrors = validateEngineDraft();
    clearEngineEditorMessage();
    if (Object.keys(engineErrors).length > 0) {
      return;
    }
    busy = true;
    try {
      const capabilities = capabilityValues();
      await persistCapabilityTerms(capabilities);
      const body = {
        name: engineDraft.name.trim(),
        description: engineDraft.description.trim(),
        icon: engineDraft.icon,
        status: engineDraft.status,
        config: { capabilities }
      };
      const changes = changedFields(selectedEngine ?? {}, body);
      const saved =
        selectedEngineId && selectedEngine
          ? Object.keys(changes).length
            ? await api.updateEngine(selectedEngineId, changes)
            : selectedEngine
          : await api.createEngine({ scope_id: scopeId, ...body });
      await syncEngineBindings(saved.id, engineDraft.tags);
      await reloadEngineCatalog();
      selectedEngineId = saved.id;
      engineErrors = {};
      engineEditorNotice('引擎已保存，场景已同步');
    } catch (error) {
      engineEditorError(describeError(error, '保存引擎失败'));
    } finally {
      busy = false;
    }
  }
  async function bindEngine(tag: string) {
    if (!canManageEngine || !selectedEngine) return;
    busy = true;
    try {
      await api.setEngineBinding(scopeId, tag, selectedEngine.id);
      engines = (await api.engines(scopeId)).items;
      bindings = await api.engineBindings(scopeId);
      engineEditorNotice(
        `已将${scenarioTags.find((item) => item.value === tag)?.label}默认引擎切换为 ${selectedEngine.name}`
      );
    } catch (error) {
      engineEditorError(describeError(error, '更新引擎默认场景失败'));
    } finally {
      busy = false;
    }
  }
  async function bindProvider(tag: string) {
    if (!canManageProvider || !selectedProvider) return;
    busy = true;
    try {
      await api.setProviderBinding(scopeId, tag, selectedProvider.id);
      await reloadProviders();
      onNotice(
        `已将${scenarioTags.find((item) => item.value === tag)?.label}默认渠道切换为 ${selectedProvider.name}`
      );
    } catch (error) {
      onError(describeError(error, '更新渠道默认场景失败'));
    } finally {
      busy = false;
    }
  }
  function providerIsTesting(providerId: string | undefined) {
    return providerId ? Boolean(testingProviders[providerId]) : false;
  }
  async function testProvider(provider = selectedProvider) {
    if (!provider || providerIsTesting(provider.id)) return;
    testingProviders = { ...testingProviders, [provider.id]: true };
    try {
      const testingDraft = Boolean(
        editingProvider && provider.id === providerDraft.id && providerDraft.id
      );
      const model = testingDraft
        ? providerDraft.defaultModel || providerDraft.models[0]?.name || ''
        : provider.config.default_model ||
          provider.config.models[0]?.name ||
          '';
      const result: AIConnectionResult = testingDraft
        ? await api.testProviderDraft({
            provider_id: provider.id,
            scope_id: providerDraft.scopeId || scopeId,
            provider_type: providerDraft.providerType,
            protocol: providerDraft.protocol,
            base_url: providerDraft.baseUrl,
            model_name: model,
            api_key: providerDraft.apiKey.trim(),
            timeout_seconds: providerDraft.timeoutSeconds,
            context_window:
              providerDraft.models.find((item) => item.name === model)
                ?.context_window_tokens ?? 128000,
            temperature:
              providerDraft.models.find((item) => item.name === model)
                ?.temperature ?? 0.2,
            capabilities: providerDraft.models.find(
              (item) => item.name === model
            )?.tags ?? [...defaultModelTags],
            stream: true
          })
        : await api.testProvider(provider.id, {
            scope_id: scopeId,
            model_name: model,
            stream: true
          });
      if (testingDraft) {
        providerDraftTestOverride = {
          status: result.status,
          message: result.message,
          latency_ms: result.latency_ms,
          checked_at: new Date().toISOString()
        };
        return;
      }
      const refreshed = await reloadProviders();
      const checkedAt = new Date().toISOString();
      const updated = refreshed.map((item) =>
        item.id === provider.id
          ? {
              ...item,
              last_connection_test: {
                status: result.status,
                message: result.message,
                latency_ms: result.latency_ms,
                checked_at: checkedAt
              }
            }
          : item
      );
      sourceProviders = updated;
      onProvidersChanged(updated);
    } catch {
      await reloadProviders().catch(() => undefined);
    } finally {
      const next = { ...testingProviders };
      delete next[provider.id];
      testingProviders = next;
    }
  }
  function isBound(tags: string[] | undefined, tag: string) {
    return tags?.includes(tag) ?? false;
  }
</script>

<section class="llm-page">
  <section class="engine-section">
    <div class="section-heading">
      <div>
        <h2>引擎 <small class="heading-code">ENGINE</small></h2>
        <p>
          引擎决定诊断、巡检和工作流的执行能力；场景由当前级别管理员维护，并自动继承上层级别。
        </p>
      </div>
    </div>
    <div class="engine-directory">
      {#each engines as engine}
        <article
          class="engine-card"
          class:selected={selectedEngineId === engine.id}
        >
          <button
            class="engine-select"
            type="button"
            on:click={() => (selectedEngineId = engine.id)}
          >
            <span class="entity-icon engine-icon"
              ><IconValue value={engine.icon || 'lucide:Cpu'} size={20} /></span
            ><span class="engine-copy"
              ><strong>{engine.name}</strong><small
                >{engine.description || '未填写引擎说明'}</small
              ></span
            ><span class="engine-state"
              >{engine.status === 'active' ? '运行中' : '已停用'}</span
            >
          </button>
          <div class="engine-capabilities">
            {#each engineCapabilities(engine) as capability}<span
                >{capability}</span
              >{/each}
          </div>
          <div class="engine-tag-line">
            <div class="tag-row">
              {#each scenarioTags.filter( (tag) => isBound(engine.tags, tag.value) ) as tag}<button
                  type="button"
                  class={`tag-chip active ${capabilityTagClass(tag.value)}`}
                  disabled={!canManageEngine || busy}
                  on:click={() => bindEngine(tag.value)}>{tag.label}</button
                >{/each}
            </div>
            {#if canManageEngine}<button
                class="icon-action provider-models-action edit-action"
                type="button"
                data-tooltip="编辑引擎"
                aria-label="编辑引擎"
                on:click={() => openEditEngine(engine)}
                ><Pencil size={14} /></button
              >{/if}
          </div>
        </article>
      {:else}<EmptyState>当前级别暂无引擎。</EmptyState>{/each}
    </div>
    {#if editingEngine}
      <form
        class="engine-editor panel"
        novalidate
        on:submit|preventDefault={saveEngine}
      >
        <div class="editor-heading">
          <div>
            <p class="eyebrow">ENGINE EDITOR</p>
            <h3>编辑引擎</h3>
          </div>
          {#if engineEditorMessage}<div class="editor-heading-message">
              <MessageBanner
                message={engineEditorMessage}
                tone={engineEditorMessageTone}
              />
            </div>{/if}
          <div class="editor-heading-actions">
            <button class="secondary" type="button" on:click={cancelEngineEdit}
              ><X size={14} />取消</button
            ><button class="primary" type="submit" disabled={busy}
              >保存引擎<Save size={14} /></button
            >
          </div>
        </div>
        <div class="engine-editor-identity-row">
          <div class="engine-icon-field">
            <FieldLabel text="引擎图标" /><IconPicker
              value={engineDraft.icon}
              onSelect={(icon) => (engineDraft.icon = icon)}
              ariaLabel="选择引擎图标"
            />
          </div>
          <label class="engine-name-field"
            ><FieldLabel
              text="引擎名称"
              required
              invalid={Boolean(engineErrors.name)}
            /><TextInput
              bind:value={engineDraft.name}
              ariaLabel="引擎名称"
              invalid={Boolean(engineErrors.name)}
              invalidMode="bubble"
              invalidMessage={validationMessage(engineErrors.name)}
              placeholder="引擎名称"
              required
            /></label
          >
          <div class="engine-tag-editor">
            <FieldLabel text="场景" />
            <div class="tag-row">
              {#each scenarioTags as tag}<button
                  class={`tag-chip ${capabilityTagClass(tag.value)}`}
                  class:active={isBound(engineDraft.tags, tag.value)}
                  type="button"
                  on:click={() =>
                    (engineDraft.tags = isBound(engineDraft.tags, tag.value)
                      ? engineDraft.tags.filter((item) => item !== tag.value)
                      : [...engineDraft.tags, tag.value])}>{tag.label}</button
                >{/each}
            </div>
          </div>
          <div class="engine-status-switch">
            <FieldLabel text="状态" /><Switch
              checked={engineDraft.status === 'active'}
              ariaLabel="启用引擎"
              on:change={(event) =>
                (engineDraft.status = event.detail ? 'active' : 'disabled')}
            />
          </div>
        </div>
        <div class="engine-editor-content">
          <div class="capability-field">
            <FieldLabel text="引擎能力" />
            <div class="capability-picker">
              <div class="capability-chip-list" aria-label="引擎能力词条">
                {#each capabilityTerms as term}<button
                    class="capability-chip"
                    class:active={engineDraft.capabilities.includes(term)}
                    type="button"
                    aria-pressed={engineDraft.capabilities.includes(term)}
                    on:click={() => toggleCapability(term)}>{term}</button
                  >{/each}{#if capabilityMenuOpen}<div
                    class="capability-inline-add"
                    role="listbox"
                    aria-label="新增能力词条"
                  >
                    <input
                      bind:this={capabilityInput}
                      value={capabilitySearch}
                      on:input={(event) => {
                        capabilitySearch = (
                          event.currentTarget as HTMLInputElement
                        ).value;
                      }}
                      on:keydown={handleCapabilityKeydown}
                      placeholder="筛选或输入"
                      aria-label="筛选或输入新能力词条"
                    />
                    <div class="capability-inline-options">
                      {#each filteredCapabilityTerms as term}<button
                          type="button"
                          role="option"
                          aria-selected="false"
                          on:click={() => selectCapability(term)}>{term}</button
                        >{/each}{#if capabilitySearch.trim() && !capabilityTerms.some((term) => term.toLowerCase() === capabilitySearch
                              .trim()
                              .toLowerCase())}<button
                          class="capability-create"
                          type="button"
                          role="option"
                          aria-selected="false"
                          on:click={() => selectCapability(capabilitySearch)}
                          >新增“{capabilitySearch.trim()}”</button
                        >{:else if filteredCapabilityTerms.length === 0}<span
                          class="capability-empty"
                          >没有匹配词条，可直接输入新词条</span
                        >{/if}
                    </div>
                  </div>{:else}<button
                    class="capability-add"
                    type="button"
                    aria-label="新增能力词条"
                    data-tooltip="新增能力词条"
                    on:click={openCapabilityMenu}><Plus size={14} /></button
                  >{/if}
              </div>
            </div>
          </div>
          <label class="engine-description-field"
            ><FieldLabel text="描述" /><TextArea
              bind:value={engineDraft.description}
              rows={1}
              placeholder="可选，说明引擎的运行定位"
            /></label
          >
        </div>
      </form>
    {/if}
  </section>

  <section class="provider-section">
    <div class="section-heading">
      <div>
        <h2>渠道 <small class="heading-code">PROVIDER</small></h2>
        <p>
          渠道负责协议、凭据、模型和限流；点击列表项后，详情抽屉直接进入编辑状态。
        </p>
      </div>
      <div class="section-actions">
        {#if canManageProvider}<button
            class="primary"
            type="button"
            on:click={openNewProvider}><Plus size={14} />新增渠道</button
          >{/if}
      </div>
    </div>
    <div class="provider-workspace" class:drawer-open={drawerOpen}>
      <section class="provider-list panel">
        <div class="list-toolbar">
          <strong>{filteredProviders.length} 个渠道</strong><span
            class="list-toolbar-actions"
            ><SearchInput
              className="provider-search"
              bind:value={providerSearch}
              width="100%"
              height="30px"
              placeholder="搜索渠道、模型或能力"
              ariaLabel="搜索渠道"
            /><button
              class="icon-button"
              type="button"
              on:click={reloadProviders}
              data-tooltip="刷新渠道"><RefreshCw size={14} /></button
            >{#if canManageProvider}<button
                class="icon-button"
                type="button"
                on:click={openNewProvider}
                data-tooltip="新增渠道"
                aria-label="新增渠道"><Plus size={14} /></button
              >{/if}
          </span>
        </div>
        <div class="provider-list-scroll">
          {#each filteredProviders as provider}
            {@const isTesting = Boolean(testingProviders[provider.id])}
            {@const test = provider.last_connection_test}
            {@const modelSummary = providerModelSummary(provider)}
            <div
              class="provider-row"
              class:selected={provider.id === selectedProviderId}
              class:provider-disabled={provider.status !== 'active'}
              tabindex="0"
              role="button"
              on:click={() => selectProvider(provider)}
              on:keydown={(event) =>
                event.key === 'Enter' && selectProvider(provider)}
            >
              <span class="provider-row-head">
                <span class="provider-title">
                  <EntityBrandIcon
                    kind="AIProvider"
                    fallback={provider.config.icon ||
                      providerBrandIconValue(provider.config.provider_type) ||
                      'lucide:Bot'}
                    size={24}
                    className="provider-icon"
                  />
                  <span class="provider-title-copy">
                    <span class="provider-name-line">
                      <strong>{provider.name}</strong>
                      <span class="provider-scenario-tags">
                        {#each scenarioTags.filter( (tag) => isBound(provider.tags, tag.value) ) as tag}
                          <span
                            class={`tag-chip ${capabilityTagClass(tag.value)} active`}
                            >{tag.label}</span
                          >
                        {/each}
                      </span>
                    </span>
                    <small
                      data-tooltip={provider.config.base_url ||
                        '未填写 Base URL'}
                      >{provider.config.base_url || '未填写 Base URL'}</small
                    >
                  </span>
                </span>
              </span>
              <span class="provider-row-top-meta">
                <ScopeLevelBadge
                  type={scopeType(provider.scope_id) as
                    'platform' | 'team' | 'project'}
                  label={scopeLevelLabel(scopeType(provider.scope_id))}
                />
                <Switch
                  checked={provider.status === 'active'}
                  disabled={!canManageProvider}
                  ariaLabel={provider.status === 'active'
                    ? '停用渠道'
                    : '启用渠道'}
                  on:change={() => void toggleProviderStatus(provider)}
                />
              </span>
              <span class="provider-row-foot">
                <span class="provider-default-capabilities">
                  {#each modelCapabilityLabels(defaultModelOf(provider)) as capability}
                    <span class="tag-chip active">{capability}</span>
                  {/each}
                </span>
                <span class="provider-health"
                  ><ConnectionTest
                    status={test?.status === 'succeeded'
                      ? 'succeeded'
                      : test
                        ? 'failed'
                        : ''}
                    latencyMs={test?.latency_ms ?? 0}
                    message={test?.message ?? ''}
                    checkedAt={test?.checked_at ?? ''}
                    busy={busy || isTesting}
                    onTest={() => void testProvider(provider)}
                  /></span
                >
              </span>
              <span class="provider-row-models">
                {#each modelSummary.visible as model}
                  {@const isDefaultModel =
                    (provider.config.default_model ||
                      provider.config.models?.[0]?.name) === model.name}
                  <span class:default-model={isDefaultModel} class="model-chip"
                    ><span class="model-chip-name">{model.name}</span
                    >{#if isDefaultModel}<em>默认</em>{/if}</span
                  >
                {/each}
                {#if modelSummary.hidden > 0}<span
                    class="model-chip model-overflow"
                    >+{modelSummary.hidden}</span
                  >{/if}
                {#if canManageProvider}<span
                    class="icon-action provider-models-action edit-action"
                    role="button"
                    tabindex="0"
                    aria-label={`编辑${provider.name}`}
                    data-tooltip={`编辑${provider.name}`}
                    on:click|stopPropagation={() =>
                      editProviderFromList(provider)}
                    on:keydown|stopPropagation={(event) => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault();
                        editProviderFromList(provider);
                      }
                    }}><Pencil size={14} /></span
                  ><span
                    class="icon-action provider-models-action provider-delete-action delete-action"
                    role="button"
                    tabindex="0"
                    aria-label={`删除${provider.name}`}
                    data-tooltip={`删除${provider.name}`}
                    on:click|stopPropagation={() =>
                      void deleteProvider(provider)}
                    on:keydown|stopPropagation={(event) => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault();
                        void deleteProvider(provider);
                      }
                    }}><Trash2 size={14} /></span
                  >{/if}
              </span>
            </div>{:else}<EmptyState
              >{#if providerSearch.trim()}没有匹配的渠道。{:else}当前级别暂无渠道，添加一个渠道开始配置。{/if}</EmptyState
            >{/each}
        </div>
      </section>
      {#if drawerOpen}
        <aside class="provider-drawer panel">
          <header class="drawer-heading">
            <div class="drawer-title">
              <div>
                <h2>
                  {editingProvider
                    ? providerDraft.id
                      ? providerDraft.name || '编辑渠道'
                      : '新增渠道'
                    : selectedProvider?.name}
                </h2>
                {#if editingProvider || selectedProvider}<small
                    >{`${(editingProvider ? providerTypeLabel(providerDraft.providerType) : providerTypeLabel(selectedProvider?.config.provider_type ?? '')).toLowerCase()} · ${editingProvider ? providerDraft.defaultModel || providerDraft.models[0]?.name || '未设置默认模型' : selectedProvider?.config.default_model || selectedProvider?.config.models?.[0]?.name || '未设置默认模型'}`}</small
                  >{/if}
              </div>
            </div>
            {#if providerEditorMessage}<div class="drawer-heading-message">
                <MessageBanner
                  message={providerEditorMessage}
                  tone={providerEditorMessageTone}
                />
              </div>{/if}
            {#if editingProvider}<div class="drawer-heading-actions">
                <button
                  class="secondary"
                  type="button"
                  on:click={cancelProviderEdit}><X size={14} />取消</button
                ><button
                  class="primary"
                  type="submit"
                  form="provider-editor"
                  disabled={busy}
                  ><Save size={14} />{providerDraft.id
                    ? '保存'
                    : '创建'}</button
                >
              </div>{:else if selectedProvider}<div
                class="drawer-heading-actions"
              >
                {#if canManageProvider}<button
                    class="secondary"
                    type="button"
                    on:click={openEditProvider}><Pencil size={14} />编辑</button
                  ><button
                    class="secondary danger-action"
                    type="button"
                    on:click={() =>
                      selectedProvider && void deleteProvider(selectedProvider)}
                    ><Trash2 size={14} />删除</button
                  >{/if}
              </div>{/if}
          </header>
          <div class="provider-drawer-scroll">
            {#if editingProvider}
              <form
                id="provider-editor"
                class="drawer-form"
                novalidate
                on:submit|preventDefault={saveProvider}
              >
                <div class="drawer-section">
                  <div class="section-title">
                    <h3>基本信息</h3>
                  </div>
                  <div class="provider-identity-row">
                    <div class="provider-identity-primary">
                      <div class="provider-identity-name">
                        <div class="provider-icon-field">
                          <FieldLabel text="图标" /><IconPicker
                            value={providerDraft.icon}
                            onSelect={(icon) => (providerDraft.icon = icon)}
                            ariaLabel="选择图标"
                          />
                        </div>
                        <label class="provider-name-field"
                          ><FieldLabel
                            text="名称"
                            required
                            invalid={Boolean(providerErrors.name)}
                          /><TextInput
                            bind:value={providerDraft.name}
                            invalid={Boolean(providerErrors.name)}
                            invalidMode="bubble"
                            invalidMessage={validationMessage(
                              providerErrors.name
                            )}
                            required
                            placeholder="名称"
                          /></label
                        >
                      </div>
                      <label class="provider-level-field"
                        ><FieldLabel text="级别" /><DropdownSelect
                          bind:value={providerDraft.scopeId}
                          options={providerScopeDropdownOptions(
                            providerDraft.scopeId || scopeId
                          )}
                          showIcons
                          iconTone="scope"
                          placeholder="请选择级别"
                          ariaLabel="渠道级别"
                          disabled={!canManageProvider || busy}
                        /></label
                      >
                    </div>
                    <div class="provider-identity-secondary">
                      <div class="provider-tag-editor">
                        <FieldLabel text="场景" />
                        <div class="tag-row">
                          {#each scenarioTags as tag}<button
                              class={`tag-chip ${capabilityTagClass(tag.value)}`}
                              class:active={isBound(
                                providerDraft.tags,
                                tag.value
                              )}
                              type="button"
                              disabled={!canManageProvider || busy}
                              on:click={() => toggleProviderTag(tag.value)}
                              >{tag.label}</button
                            >{/each}
                        </div>
                      </div>
                      <div class="provider-connection-test">
                        <FieldLabel text="连接" /><ConnectionTest
                          status={providerDraftTest?.status === 'succeeded'
                            ? 'succeeded'
                            : providerDraftTest
                              ? 'failed'
                              : ''}
                          latencyMs={providerDraftTest?.latency_ms ?? 0}
                          message={providerDraftTest?.message ?? ''}
                          checkedAt={providerDraftTest?.checked_at ?? ''}
                          busy={Boolean(
                            providerDraft.id &&
                            testingProviders[providerDraft.id]
                          )}
                          disabled={!providerDraft.id}
                          onTest={() => void testProvider()}
                        />
                      </div>
                      <div class="provider-status-switch">
                        <FieldLabel text="状态" /><Switch
                          checked={providerDraft.status === 'active'}
                          className="llm-status-toggle"
                          ariaLabel="启用渠道"
                          on:change={(event) => {
                            const enabled = event.detail;
                            providerDraft.status = enabled
                              ? 'active'
                              : 'disabled';
                          }}
                        />
                      </div>
                    </div>
                  </div>
                  <div class="provider-runtime-grid">
                    <label
                      class:invalid={Boolean(providerErrors.timeoutSeconds)}
                      ><FieldLabel
                        text="超时（秒）"
                        invalid={Boolean(providerErrors.timeoutSeconds)}
                      /><TextInput
                        bind:value={providerDraft.timeoutSeconds}
                        invalid={Boolean(providerErrors.timeoutSeconds)}
                        invalidMode="bubble"
                        invalidMessage={validationMessage(
                          providerErrors.timeoutSeconds
                        )}
                        type="number"
                        min="1"
                        max="300"
                      /></label
                    >
                    <label
                      class:invalid={Boolean(providerErrors.maxConcurrency)}
                      ><FieldLabel
                        text="最大并发"
                        invalid={Boolean(providerErrors.maxConcurrency)}
                      /><TextInput
                        bind:value={providerDraft.maxConcurrency}
                        invalid={Boolean(providerErrors.maxConcurrency)}
                        invalidMode="bubble"
                        invalidMessage={validationMessage(
                          providerErrors.maxConcurrency
                        )}
                        type="number"
                        min="1"
                      /></label
                    >
                    <label
                      class:invalid={Boolean(providerErrors.rateLimitPerMinute)}
                      ><FieldLabel
                        text="限流（请求 / 分钟）"
                        invalid={Boolean(providerErrors.rateLimitPerMinute)}
                      /><TextInput
                        bind:value={providerDraft.rateLimitPerMinute}
                        invalid={Boolean(providerErrors.rateLimitPerMinute)}
                        invalidMode="bubble"
                        invalidMessage={validationMessage(
                          providerErrors.rateLimitPerMinute
                        )}
                        type="number"
                        min="0"
                      /></label
                    >
                  </div>
                </div>
                <div class="drawer-section">
                  <div class="section-title">
                    <h3>连接凭据</h3>
                  </div>
                  <div class="provider-connection-row">
                    <label class:invalid={Boolean(providerErrors.providerType)}
                      ><FieldLabel
                        text="类型"
                        required
                        invalid={Boolean(providerErrors.providerType)}
                      />
                      <DropdownSelect
                        options={providerSelectOptions}
                        value={providerDraft.providerType}
                        showIcons
                        searchable
                        invalid={Boolean(providerErrors.providerType)}
                        invalidMode="bubble"
                        invalidMessage={validationMessage(
                          providerErrors.providerType
                        )}
                        ariaLabel="连接凭据类型"
                        on:change={(event) =>
                          selectProviderType(String(event.detail))}
                      />
                    </label><label
                      class:invalid={Boolean(providerErrors.baseUrl)}
                      ><FieldLabel
                        text="Base URL"
                        required
                        invalid={Boolean(providerErrors.baseUrl)}
                      /><TextInput
                        bind:value={providerDraft.baseUrl}
                        invalid={Boolean(providerErrors.baseUrl)}
                        invalidMode="bubble"
                        invalidMessage={validationMessage(
                          providerErrors.baseUrl
                        )}
                        required
                        placeholder="https://api.example.com/v1"
                      /></label
                    >
                  </div>
                  <div class="provider-connection-row">
                    <label
                      ><FieldLabel text="协议" /><DropdownSelect
                        options={providerDraft.providerType === 'anthropic'
                          ? [
                              {
                                value: 'anthropic_messages',
                                label: 'Anthropic Messages API'
                              }
                            ]
                          : [
                              {
                                value: 'chat_completions',
                                label: 'Chat Completions'
                              }
                            ]}
                        bind:value={providerDraft.protocol}
                        ariaLabel="协议"
                      /></label
                    ><label
                      ><FieldLabel text="API Key" /><PasswordInput
                        bind:value={providerDraft.apiKey}
                        placeholder={providerDraft.id
                          ? '留空表示保持现有凭据'
                          : '输入 API Key'}
                        autocomplete="new-password"
                        ariaLabel="API Key"
                        secretLabel="API Key"
                      /></label
                    >
                  </div>
                </div>
                <div class="drawer-section">
                  <div class="section-title">
                    <h3>模型能力</h3>
                    <button
                      class="primary section-title-action"
                      type="button"
                      on:click={addModel}
                    >
                      <Plus size={13} />新增模型
                    </button>
                  </div>
                  <div class="model-editor-list">
                    <div class="model-columns-header" aria-hidden="true">
                      <span
                        >模型<i class="required-mark" aria-hidden="true">*</i
                        ></span
                      ><span>能力</span><span
                        >上下文<i class="required-mark" aria-hidden="true">*</i
                        ></span
                      ><span>最大输出</span><span>温度</span><span>默认</span
                      ><span>状态</span>
                    </div>
                    {#each providerDraft.models as model, index}<div
                        class="model-editor model-card"
                        class:is-default={providerDraft.defaultModel ===
                          model.name}
                      >
                        <div class="model-primary-row">
                          <label
                            class="model-name-field"
                            class:invalid={Boolean(
                              providerErrors[`models.${index}.name`]
                            )}
                            ><FieldLabel
                              text="模型"
                              required
                              invalid={Boolean(
                                providerErrors[`models.${index}.name`]
                              )}
                            /><TextInput
                              value={model.name}
                              on:value={(event) =>
                                renameDraftModel(
                                  model,
                                  String(event.detail ?? '')
                                )}
                              invalid={Boolean(
                                providerErrors[`models.${index}.name`]
                              )}
                              invalidMode="bubble"
                              invalidMessage={validationMessage(
                                providerErrors[`models.${index}.name`]
                              )}
                              required
                            /></label
                          >
                          <div class="model-capability-editor">
                            <FieldLabel text="能力" />
                            <div class="tag-row">
                              {#each modelTags as tag}<button
                                  class={`tag-chip ${capabilityTagClass(tag.value)}`}
                                  class:active={model.tags.includes(tag.value)}
                                  type="button"
                                  on:click={() =>
                                    toggleModelTag(model, tag.value)}
                                  >{tag.label}</button
                                >{/each}
                            </div>
                          </div>
                          <label
                            class="model-runtime-field"
                            class:invalid={Boolean(
                              providerErrors[`models.${index}.context`]
                            )}
                            ><FieldLabel
                              text="上下文"
                              required
                              invalid={Boolean(
                                providerErrors[`models.${index}.context`]
                              )}
                            /><TextInput
                              bind:value={model.context_window_tokens}
                              invalid={Boolean(
                                providerErrors[`models.${index}.context`]
                              )}
                              invalidMode="bubble"
                              invalidMessage={validationMessage(
                                providerErrors[`models.${index}.context`]
                              )}
                              required
                              type="number"
                              min="1"
                            /></label
                          ><label
                            class="model-runtime-field"
                            class:invalid={Boolean(
                              providerErrors[`models.${index}.maxOutput`]
                            )}
                            ><FieldLabel
                              text="最大输出"
                              invalid={Boolean(
                                providerErrors[`models.${index}.maxOutput`]
                              )}
                            /><TextInput
                              bind:value={model.max_output_tokens}
                              invalid={Boolean(
                                providerErrors[`models.${index}.maxOutput`]
                              )}
                              invalidMode="bubble"
                              invalidMessage={validationMessage(
                                providerErrors[`models.${index}.maxOutput`]
                              )}
                              type="number"
                              min="1"
                            /></label
                          ><label
                            class="model-runtime-field"
                            class:invalid={Boolean(
                              providerErrors[`models.${index}.temperature`]
                            )}
                            ><FieldLabel
                              text="温度"
                              invalid={Boolean(
                                providerErrors[`models.${index}.temperature`]
                              )}
                            /><TextInput
                              bind:value={model.temperature}
                              invalid={Boolean(
                                providerErrors[`models.${index}.temperature`]
                              )}
                              invalidMode="bubble"
                              invalidMessage={validationMessage(
                                providerErrors[`models.${index}.temperature`]
                              )}
                              type="number"
                              min="0"
                              max="2"
                              step={0.1}
                            /></label
                          ><label class="model-default-control"
                            ><FieldLabel text="默认" /><input
                              type="radio"
                              name="default-model"
                              checked={providerDraft.defaultModel ===
                                model.name}
                              on:change={() => setDraftDefault(model)}
                            /></label
                          ><label class="model-enabled-control"
                            ><FieldLabel text="状态" /><Switch
                              checked={model.status === 'active'}
                              className="llm-status-toggle"
                              ariaLabel="启用模型"
                              on:change={(event) => {
                                model.status = event.detail
                                  ? 'active'
                                  : 'disabled';
                                providerDraft.models = providerDraft.models;
                              }}
                            /></label
                          >
                        </div>
                        <button
                          class="icon-action model-remove"
                          type="button"
                          data-tooltip="删除模型"
                          aria-label="删除模型"
                          on:click={() => removeModel(index)}
                          disabled={providerDraft.models.length === 1}
                          ><X size={14} /></button
                        >
                      </div>{/each}
                  </div>
                </div>
              </form>
            {:else if selectedProvider}
              <div class="drawer-section provider-preview-section">
                <div class="section-title">
                  <h3>基本信息</h3>
                </div>
                <div class="provider-preview-identity-row">
                  <div class="provider-preview-primary">
                    <div class="provider-preview-name">
                      <div class="provider-preview-field">
                        <FieldLabel text="图标" /><span
                          class="provider-preview-value provider-preview-icon"
                          ><IconValue
                            value={selectedProvider.config.icon || 'lucide:Bot'}
                            size={18}
                          /></span
                        >
                      </div>
                      <div class="provider-preview-field">
                        <FieldLabel text="名称" required /><strong
                          class="provider-preview-value"
                          >{selectedProvider.name}</strong
                        >
                      </div>
                    </div>
                    <div
                      class="provider-preview-field provider-preview-level-field"
                    >
                      <FieldLabel text="级别" /><strong
                        class="provider-preview-value provider-preview-plain"
                        >{scopeLevelLabel(scopeType(selectedProvider.scope_id))} ·
                        {scopeName(selectedProvider.scope_id)}</strong
                      >
                    </div>
                  </div>
                  <div class="provider-preview-secondary">
                    <div class="provider-preview-field provider-preview-tags">
                      <FieldLabel text="场景" /><span class="tag-row"
                        >{#each scenarioTags as tag}<span
                            class={`tag-chip ${capabilityTagClass(tag.value)}`}
                            class:active={isBound(
                              selectedProvider.tags,
                              tag.value
                            )}
                            class:preview-tag-hidden={!isBound(
                              selectedProvider.tags,
                              tag.value
                            )}
                            aria-hidden={!isBound(
                              selectedProvider.tags,
                              tag.value
                            )}>{tag.label}</span
                          >{/each}</span
                      >
                    </div>
                    <div
                      class="provider-preview-field provider-preview-connection-test"
                    >
                      <FieldLabel text="连接" /><ConnectionTest
                        status={selectedProvider.last_connection_test
                          ?.status === 'succeeded'
                          ? 'succeeded'
                          : selectedProvider.last_connection_test
                            ? 'failed'
                            : ''}
                        latencyMs={selectedProvider.last_connection_test
                          ?.latency_ms ?? 0}
                        message={selectedProvider.last_connection_test
                          ?.message ?? ''}
                        checkedAt={selectedProvider.last_connection_test
                          ?.checked_at ?? ''}
                        busy={Boolean(testingProviders[selectedProvider.id])}
                        onTest={() => void testProvider()}
                      />
                    </div>
                    <div class="provider-preview-field provider-preview-status">
                      <FieldLabel text="状态" /><span
                        class="provider-preview-value provider-preview-switch-value"
                        ><Switch
                          checked={selectedProvider.status === 'active'}
                          disabled
                          className="llm-status-toggle"
                          ariaLabel="渠道状态"
                        /></span
                      >
                    </div>
                  </div>
                </div>
                <div class="provider-runtime-grid">
                  <div class="provider-preview-field">
                    <FieldLabel text="超时（秒）" /><strong
                      class="provider-preview-value"
                      >{selectedProvider.config.timeout_seconds ?? 60}</strong
                    >
                  </div>
                  <div class="provider-preview-field">
                    <FieldLabel text="最大并发" /><strong
                      class="provider-preview-value"
                      >{selectedProvider.config.max_concurrency ??
                        '未限制'}</strong
                    >
                  </div>
                  <div class="provider-preview-field">
                    <FieldLabel text="限流（请求 / 分钟）" /><strong
                      class="provider-preview-value"
                      >{selectedProvider.config.rate_limit_per_minute ??
                        0}</strong
                    >
                  </div>
                </div>
              </div>
              <div class="drawer-section provider-preview-section">
                <div class="section-title">
                  <h3>连接凭据</h3>
                </div>
                <div class="provider-connection-row">
                  <div class="provider-preview-field">
                    <FieldLabel text="类型" required /><strong
                      class="provider-preview-value provider-preview-type"
                      ><span class="provider-preview-provider-icon"
                        ><ProviderBrandIcon
                          providerType={selectedProvider.config.provider_type}
                          label={providerTypeLabel(
                            selectedProvider.config.provider_type
                          )}
                          size={16}
                        /></span
                      ><span
                        >{providerTypeLabel(
                          selectedProvider.config.provider_type
                        )}</span
                      ></strong
                    >
                  </div>
                  <div class="provider-preview-field">
                    <FieldLabel text="Base URL" required /><strong
                      class="provider-preview-value mono"
                      >{selectedProvider.config.base_url}</strong
                    >
                  </div>
                </div>
                <div class="provider-connection-row">
                  <div class="provider-preview-field">
                    <FieldLabel text="协议" /><strong
                      class="provider-preview-value"
                      >{selectedProvider.config.protocol ||
                        'Chat Completions'}</strong
                    >
                  </div>
                  <div class="provider-preview-field">
                    <FieldLabel text="API Key" /><strong
                      class="provider-preview-value">服务端加密保存</strong
                    >
                  </div>
                </div>
              </div>
              <div class="drawer-section provider-preview-section">
                <div class="section-title">
                  <h3>模型能力</h3>
                </div>
                <div class="model-editor-list">
                  <div class="model-columns-header" aria-hidden="true">
                    <span
                      >模型<i class="required-mark" aria-hidden="true">*</i
                      ></span
                    ><span>能力</span><span
                      >上下文<i class="required-mark" aria-hidden="true">*</i
                      ></span
                    ><span>最大输出</span><span>温度</span><span>默认</span
                    ><span>状态</span>
                  </div>
                  {#each selectedProvider.config.models ?? [] as model}
                    {@const selectedModelTags = new Set(modelTagsOf(model))}
                    <div
                      class="model-editor model-card model-preview"
                      class:is-default={(selectedProvider.config
                        .default_model ||
                        selectedProvider.config.models[0]?.name) === model.name}
                    >
                      <div class="model-primary-row">
                        <div class="model-name-field provider-preview-field">
                          <FieldLabel text="模型" required /><strong
                            class="provider-preview-value">{model.name}</strong
                          >
                        </div>
                        <div class="model-capability-editor">
                          <FieldLabel text="能力" />
                          <div class="tag-row">
                            {#each modelTags as tag}<span
                                class="tag-chip"
                                class:active={selectedModelTags.has(tag.value)}
                                class:preview-tag-hidden={!selectedModelTags.has(
                                  tag.value
                                )}
                                aria-hidden={!selectedModelTags.has(tag.value)}
                                >{tag.label}</span
                              >{/each}
                          </div>
                        </div>
                        <div class="model-runtime-field provider-preview-field">
                          <FieldLabel text="上下文" required /><strong
                            class="provider-preview-value"
                            >{model.context_window_tokens?.toLocaleString()}</strong
                          >
                        </div>
                        <div class="model-runtime-field provider-preview-field">
                          <FieldLabel text="最大输出" /><strong
                            class="provider-preview-value"
                            >{model.max_output_tokens?.toLocaleString() ||
                              '未限制'}</strong
                          >
                        </div>
                        <div class="model-runtime-field provider-preview-field">
                          <FieldLabel text="温度" /><strong
                            class="provider-preview-value"
                            >{model.temperature ?? 0.2}</strong
                          >
                        </div>
                        <div class="model-default-control">
                          <FieldLabel text="默认" /><input
                            type="radio"
                            name="preview-default-model"
                            checked={(selectedProvider.config.default_model ||
                              selectedProvider.config.models[0]?.name) ===
                              model.name}
                            disabled
                            tabindex="-1"
                            aria-label="默认模型"
                          />
                        </div>
                        <div class="model-enabled-control">
                          <FieldLabel text="状态" /><Switch
                            checked={model.status === 'active'}
                            disabled
                            className="llm-status-toggle"
                            ariaLabel="模型状态"
                          />
                        </div>
                      </div>
                    </div>{/each}
                </div>
              </div>
            {:else}<EmptyState>选择一个渠道查看详情。</EmptyState>{/if}
          </div>
        </aside>
      {:else}<div class="drawer-placeholder">
          <Cpu size={22} /><span>选择渠道打开详情抽屉</span>
        </div>{/if}
    </div>
  </section>
</section>

<style>
  .llm-page {
    display: grid;
    gap: 28px;
    padding-top: var(--page-content-top-gap);
  }
  .section-heading,
  .drawer-heading,
  .list-toolbar,
  .editor-heading,
  .section-title,
  .model-editor-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 16px;
  }
  .eyebrow {
    margin: 0 0 7px;
    color: var(--theme-accent);
    font-size: 10px;
    font-weight: 800;
  }
  .engine-section,
  .provider-section {
    display: grid;
    gap: 14px;
  }
  .provider-section {
    order: 1;
  }
  .engine-section {
    order: 2;
  }
  .section-heading {
    align-items: end;
  }
  .section-heading h2 {
    color: var(--theme-fg-strong);
    font-size: 16px;
  }
  .heading-code {
    margin-left: 5px;
    color: var(--theme-fg-muted);
    font-size: 12px;
    font-weight: 600;
    letter-spacing: 0.04em;
    vertical-align: middle;
  }
  .section-heading p:not(.eyebrow) {
    max-width: 760px;
    margin: 5px 0 0;
    color: var(--theme-fg-muted);
    font-size: 12px;
    line-height: 1.5;
  }
  .section-actions {
    display: flex;
    gap: 8px;
  }
  button.primary,
  button.secondary,
  .quiet-button,
  .icon-action,
  .text-button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
  }
  button.primary,
  button.secondary {
    min-height: 37px;
    padding: 0 14px;
    font-size: 12px;
    font-weight: 700;
  }
  button.primary {
    color: var(--theme-accent-contrast);
    background: var(--color-primary);
    border-color: var(--color-primary);
  }
  button.primary:hover {
    background: var(--color-primary-hover);
  }
  button.secondary {
    color: var(--theme-fg);
    background: var(--theme-bg-surface);
  }
  button.secondary:hover,
  .quiet-button:hover,
  .icon-action:hover {
    color: var(--action-icon-fg, var(--theme-accent));
    border-color: var(--theme-border-focus);
  }
  .engine-directory {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 10px;
  }
  .engine-card,
  .provider-list,
  .provider-drawer,
  .engine-editor,
  .drawer-placeholder {
    color: var(--theme-fg);
    background: var(--theme-bg-surface);
    border: 1px solid var(--theme-border);
    border-radius: 7px;
    box-shadow: var(--theme-shadow-soft);
  }
  .engine-card {
    display: grid;
    gap: 12px;
    min-width: 0;
    padding: 14px;
  }
  .engine-card.selected {
    border-color: var(--theme-accent);
    box-shadow:
      inset 3px 0 0 var(--theme-accent),
      var(--theme-shadow-soft);
  }
  .engine-select {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: start;
    gap: 9px;
    padding: 0;
    color: inherit;
    background: transparent;
    border: 0;
    text-align: left;
  }
  .entity-icon {
    display: inline-grid;
    place-items: center;
    flex: 0 0 auto;
    width: 36px;
    height: 36px;
    color: var(--theme-icon-fg);
    background: var(--theme-icon-bg);
    border-radius: 7px;
  }
  .provider-icon {
    color: var(--theme-fg-muted);
    background: var(--theme-bg-surface);
  }
  .engine-copy {
    min-width: 0;
  }
  .engine-copy strong {
    display: block;
    overflow: hidden;
    color: var(--theme-fg-strong);
    font-size: 13px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .engine-copy small {
    display: block;
    margin-top: 4px;
    overflow: hidden;
    color: var(--theme-fg-muted);
    font-size: 10px;
    line-height: 1.4;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .engine-state {
    color: var(--theme-success);
    font-size: 10px;
    white-space: nowrap;
  }
  .engine-capabilities,
  .tag-row,
  .model-tags {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }
  .engine-capabilities {
    max-height: 53px;
    overflow: hidden;
    align-content: flex-start;
  }
  .engine-capabilities span {
    min-width: 0;
    overflow: hidden;
    padding: 4px 6px;
    color: var(--theme-fg-muted);
    background: var(--theme-bg-subtle);
    border-radius: 4px;
    font-size: 10px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tag-chip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    min-height: 24px;
    padding: 0 7px;
    color: var(--theme-fg-muted);
    background: var(--theme-bg-subtle);
    border: 1px solid transparent;
    border-radius: 4px;
    font-size: 10px;
  }
  .tag-chip:hover:not(:disabled),
  .tag-chip.active {
    color: var(--theme-action);
    background: var(--theme-bg-accent-soft);
    border-color: var(--theme-border-focus);
  }
  .tag-chip.tag-general.active {
    color: var(--theme-tag-general-fg);
    background: var(--theme-tag-general-bg);
    border-color: var(--theme-tag-general-border);
  }
  .tag-chip.tag-diagnosis.active {
    color: var(--theme-tag-diagnosis-fg);
    background: var(--theme-tag-diagnosis-bg);
    border-color: var(--theme-tag-diagnosis-border);
  }
  .tag-chip.tag-inspection.active {
    color: var(--theme-tag-inspection-fg);
    background: var(--theme-tag-inspection-bg);
    border-color: var(--theme-tag-inspection-border);
  }
  .tag-chip.tag-workflow.active {
    color: var(--theme-tag-workflow-fg);
    background: var(--theme-tag-workflow-bg);
    border-color: var(--theme-tag-workflow-border);
  }
  .tag-chip:disabled {
    cursor: not-allowed;
    opacity: 0.65;
  }
  .engine-tag-line {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-width: 0;
  }
  .icon-action,
  .quiet-button {
    width: 30px;
    height: 30px;
    padding: 0;
    color: var(--action-icon-fg, var(--theme-fg-muted));
    background: var(--action-icon-bg, transparent);
    border: 0;
  }
  .panel {
    padding: 0;
  }
  .provider-workspace {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 3fr);
    gap: 11px;
    align-items: stretch;
  }
  .provider-list {
    display: flex;
    flex-direction: column;
    min-width: 0;
    height: min(600px, calc(100vh - 32px));
    min-height: 0;
    overflow: hidden;
    padding: 0;
  }
  .provider-list-scroll {
    min-height: 0;
    flex: 1 1 auto;
    overflow-y: auto;
    padding: 0 17px 14px;
  }
  .list-toolbar {
    align-items: center;
    height: 60px;
    min-height: 60px;
    overflow: hidden;
    padding: 10px 17px;
    margin: 0;
    color: var(--theme-fg-strong);
    border-bottom: 1px solid var(--theme-divider);
    font-size: 12px;
  }
  .list-toolbar-actions {
    display: flex;
    flex: 1 1 auto;
    align-items: center;
    gap: 2px;
    min-width: 0;
    margin-left: auto;
  }
  .list-toolbar-actions .icon-button {
    width: 29px;
    min-width: 29px;
    height: 29px;
    min-height: 29px;
    padding: 0;
    border: 0;
    background: var(--action-icon-bg, transparent);
    color: var(--action-icon-fg, var(--theme-fg-muted));
  }
  .list-toolbar-actions .icon-button:hover {
    color: var(--action-icon-fg, var(--theme-accent));
    background: var(--action-icon-bg, var(--theme-bg-hover));
  }
  :global(:root[data-theme='dark']) .list-toolbar-actions .icon-button:hover {
    color: var(--action-icon-fg, var(--theme-icon-fg));
    background: var(--action-icon-bg, var(--theme-bg-accent-soft));
  }
  .provider-search {
    flex: 1 1 auto;
    width: auto;
    min-width: 100px;
    max-width: none;
    color: var(--theme-fg);
    border-radius: 4px;
    font-size: 11px;
  }
  .provider-search:focus {
    border-color: var(--theme-border-focus);
    outline: none;
  }
  .provider-search {
    min-height: 30px;
    padding: 0 8px;
    border: 0;
    background: transparent;
  }
  .provider-search :global(input) {
    font-size: 11px;
  }
  .list-toolbar strong {
    display: block;
    flex: 0 0 auto;
    font-size: 15px;
    line-height: 18px;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
  }
  .list-toolbar strong::after {
    display: block;
    margin-top: 4px;
    color: var(--theme-fg-muted);
    content: '点击查看详情';
    font-size: 11px;
    font-weight: 400;
    line-height: 12px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .provider-list-scroll > .provider-row {
    width: 100%;
    margin-top: 7px;
  }
  .provider-row {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr) max-content;
    align-items: stretch;
    gap: 12px;
    width: 100%;
    min-height: 0;
    padding: 13px 12px 5px;
    color: var(--theme-fg);
    background: var(--theme-bg-surface);
    border: 1px solid var(--theme-border);
    border-radius: 7px;
    text-align: left;
  }
  .provider-row:hover,
  .provider-row.selected {
    background: var(--theme-bg-surface);
    border-color: var(--theme-accent);
  }
  .provider-row.selected::before {
    position: absolute;
    top: 6px;
    bottom: 6px;
    left: -1px;
    width: 4px;
    border-radius: 0 2px 2px 0;
    background: var(--theme-action);
    content: '';
  }
  .provider-row.provider-disabled .entity-icon {
    filter: grayscale(1);
    opacity: 0.58;
  }
  .provider-row .entity-icon {
    width: 40px;
    height: 40px;
    background: transparent;
    border: 0;
    border-radius: 0;
  }
  .provider-row .provider-icon {
    color: var(--theme-icon-fg);
  }
  .provider-title {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    width: 100%;
    min-width: 0;
  }
  .provider-title > span:last-child {
    min-width: 0;
  }
  .provider-title-copy {
    display: grid;
    flex: 1 1 auto;
    gap: 3px;
    min-width: 0;
    width: 100%;
  }
  .provider-name-line {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    max-width: 100%;
    width: 100%;
  }
  .provider-title strong {
    display: block;
    min-width: 0;
    overflow: hidden;
    color: var(--theme-fg-strong);
    font-size: 13px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .provider-title small {
    display: block;
    overflow: hidden;
    color: var(--theme-fg-muted);
    font-size: 10px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .provider-scenario-tags {
    display: flex;
    flex: 0 1 auto;
    flex-wrap: nowrap;
    gap: 4px;
    min-width: 0;
    overflow: hidden;
  }
  .provider-scenario-tags .tag-chip {
    flex: 0 0 auto;
    min-height: 20px;
    padding: 0 6px;
  }
  .provider-row-head {
    display: grid;
    width: 100%;
    min-width: 0;
    gap: 8px;
  }
  .provider-row-top-meta {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    width: max-content;
    max-width: 100%;
    min-width: 0;
    padding-top: 1px;
    white-space: nowrap;
  }
  .provider-row-top-meta :global(.switch-control) {
    flex: 0 0 36px;
  }
  .provider-health {
    display: block;
    flex: none;
  }
  .provider-row-foot {
    display: flex;
    grid-column: 1 / -1;
    align-items: center;
    justify-content: space-between;
    gap: 9px;
    min-width: 0;
    padding-top: 2px;
  }
  .provider-default-capabilities {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    min-width: 0;
  }
  .provider-default-capabilities .tag-chip {
    min-height: 22px;
    padding: 0 6px;
  }
  .provider-row-models {
    display: flex;
    grid-column: 1 / -1;
    align-items: center;
    flex-wrap: nowrap;
    gap: 5px;
    min-height: 0;
    min-width: 0;
    overflow: visible;
    padding-top: 5px;
    border-top: 1px solid var(--theme-divider);
  }
  .provider-row-models .model-chip {
    flex: 0 1 auto;
    max-width: min(230px, 40%);
  }
  .provider-row-models .model-overflow {
    flex: 0 0 auto;
    max-width: none;
  }
  .provider-row-models > .provider-models-action {
    margin-left: 0;
  }
  .provider-row-models > .provider-models-action:not(.provider-delete-action) {
    margin-left: auto;
  }
  .provider-models-action {
    flex: 0 0 30px;
    margin-left: auto;
  }
  .provider-models-action:hover,
  .provider-models-action:focus,
  .provider-models-action:focus-visible,
  .provider-models-action:active {
    color: var(--action-icon-fg, var(--theme-accent));
    background: var(--action-icon-bg, transparent);
    border-color: transparent;
    outline: none;
    box-shadow: none;
  }
  :global(:root[data-theme='dark']) .provider-models-action:hover,
  :global(:root[data-theme='dark']) .provider-models-action:focus,
  :global(:root[data-theme='dark']) .provider-models-action:focus-visible,
  :global(:root[data-theme='dark']) .provider-models-action:active {
    color: var(--action-icon-fg, var(--theme-icon-fg));
    background: var(--action-icon-bg, var(--theme-bg-accent-soft));
  }
  .model-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-height: 22px;
    max-width: 100%;
    padding: 0 7px;
    overflow: hidden;
    color: var(--theme-icon-fg);
    background: var(--theme-bg-selected);
    border-radius: 5px;
    font-size: 10px;
    font-weight: 700;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .model-chip.default-model {
    min-width: 54px;
  }
  .model-chip-name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .model-chip em {
    flex: 0 0 auto;
    white-space: nowrap;
    color: var(--theme-fg-muted);
    font-style: normal;
    font-weight: 400;
  }
  .provider-drawer {
    position: sticky;
    top: 16px;
    display: flex;
    flex-direction: column;
    min-width: 0;
    height: min(600px, calc(100vh - 32px));
    min-height: 0;
    overflow: hidden;
  }
  .provider-drawer-scroll {
    min-height: 0;
    flex: 1 1 auto;
    overflow-y: auto;
  }
  .drawer-heading {
    position: relative;
    align-items: center;
    height: 60px;
    min-height: 60px;
    padding: 12px 15px;
    border-bottom: 1px solid var(--theme-divider);
  }
  .drawer-heading-actions {
    display: flex;
    align-items: center;
    gap: 7px;
    margin-left: auto;
  }
  .drawer-heading-message,
  .editor-heading-message {
    position: absolute;
    z-index: 2;
    top: 50%;
    left: 50%;
    display: grid;
    width: fit-content;
    max-width: min(680px, calc(100% - 160px));
    place-items: center;
    transform: translate(-50%, -50%);
  }
  .drawer-heading-message :global(.message-banner),
  .editor-heading-message :global(.message-banner) {
    width: fit-content;
    max-width: 100%;
  }
  .drawer-title {
    display: flex;
    align-items: center;
    gap: 0;
    min-width: 0;
  }
  .drawer-title h2 {
    color: var(--theme-fg-strong);
    font-size: 15px;
    line-height: 1.25;
  }
  .drawer-title small {
    display: block;
    margin-top: 4px;
    color: var(--theme-fg-muted);
    font-size: 11px;
  }
  .drawer-section {
    padding: 15px 17px;
    border-bottom: 1px solid var(--theme-divider);
  }
  .section-title {
    align-items: baseline;
    margin-bottom: 10px;
  }
  .section-title h3 {
    color: var(--theme-fg-strong);
    font-size: 13px;
  }
  .section-title-action {
    min-height: 29px !important;
    height: 29px;
    padding: 0 10px !important;
    font-size: 11px !important;
    line-height: 1;
  }
  .form-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }
  label {
    display: grid;
    gap: 5px;
    color: var(--theme-fg-muted);
    font-size: 10px;
  }
  .full {
    grid-column: 1 / -1;
  }
  label input {
    width: 100%;
    min-height: 35px;
    padding: 7px 9px;
    color: var(--theme-fg);
    background: var(--theme-bg-input);
    border: 1px solid var(--theme-border);
    border-radius: 4px;
    font-size: 11px;
  }
  .drawer-form label > input,
  .drawer-form .provider-type-trigger {
    justify-self: start;
    margin-left: 0;
    text-align: left;
  }
  .provider-identity-row {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    align-items: start;
    column-gap: 10px;
    row-gap: 12px;
    min-height: 58px;
    min-width: 0;
  }
  .provider-identity-primary {
    display: contents;
  }
  .provider-identity-secondary {
    display: grid;
    grid-column: 3;
    grid-template-columns: minmax(0, 1fr) 80px 46px;
    min-width: 0;
    gap: 10px;
  }
  .provider-identity-name {
    display: grid;
    grid-column: 1;
    grid-template-columns: 35px minmax(0, 1fr);
    gap: 10px;
  }
  .provider-identity-primary > .provider-level-field {
    grid-column: 2;
  }
  .provider-preview-identity-row {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    align-items: start;
    column-gap: 10px;
    row-gap: 12px;
    min-height: 58px;
    min-width: 0;
  }
  .provider-preview-primary {
    display: contents;
  }
  .provider-preview-secondary {
    display: grid;
    grid-column: 3;
    grid-template-columns: minmax(0, 1fr) 80px 46px;
    min-width: 0;
    gap: 10px;
  }
  .provider-preview-name {
    display: grid;
    grid-column: 1;
    grid-template-columns: 35px minmax(0, 1fr);
    gap: 10px;
  }
  .provider-preview-primary > .provider-preview-level-field {
    grid-column: 2;
  }
  .provider-preview-field {
    display: grid;
    min-width: 0;
    min-height: 55px;
    gap: 5px;
    color: var(--theme-fg-muted);
    font-size: 10px;
  }
  .provider-preview-field :global(.field-label) {
    margin-bottom: 0;
  }
  .provider-preview-value {
    display: flex;
    align-items: center;
    width: 100%;
    min-height: 35px;
    min-width: 0;
    padding: 7px 9px;
    overflow: hidden;
    color: var(--theme-fg);
    background: transparent;
    border: 1px solid transparent;
    border-radius: 4px;
    font-size: 11px;
    font-weight: 400;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .provider-preview-field
    > .provider-preview-value:not(.provider-preview-icon):not(
      .provider-preview-switch-value
    ) {
    height: 35px;
    min-height: 35px;
    justify-content: flex-start;
    padding-right: 0;
    padding-left: 0;
    padding-top: 0;
    padding-bottom: 0;
    text-align: left;
  }
  .provider-preview-icon {
    justify-content: center;
    width: 35px;
    min-height: 35px;
    padding: 0;
    color: var(--theme-icon-fg);
    background: transparent;
    border-color: transparent;
    transform: none;
  }
  .provider-preview-plain {
    padding-right: 3px;
    padding-left: 3px;
  }
  .provider-preview-level-field {
    justify-items: start;
  }
  .provider-preview-level-field :global(.field-label) {
    text-align: left;
  }
  .provider-status-switch,
  .provider-preview-status {
    display: grid;
    grid-template-rows: auto 42px;
    align-items: start;
    align-self: end;
    justify-items: center;
    gap: 5px;
    width: 46px;
    min-width: 46px;
    min-height: 63px;
  }
  .provider-status-switch :global(.field-label),
  .provider-preview-status :global(.field-label) {
    align-self: stretch;
    width: 100%;
    text-align: center;
  }
  .provider-preview-switch-value {
    justify-content: center;
    width: 46px;
    min-width: 46px;
    height: 42px;
    min-height: 42px;
    padding: 0;
    transform: translateY(-7px);
  }
  .provider-preview-connection-test {
    width: 80px;
    min-width: 80px;
  }
  .provider-preview-connection-test :global(.field-label) {
    text-align: center;
  }
  .provider-preview-type {
    gap: 7px;
  }
  .provider-preview-provider-icon {
    display: inline-flex;
    flex: 0 0 auto;
    color: var(--theme-fg-muted);
  }
  .provider-preview-provider-icon :global(.provider-brand-monogram) {
    color: var(--theme-fg-muted);
    background: transparent;
  }
  .provider-preview-tags {
    justify-self: stretch;
    width: 100%;
  }
  .provider-preview-tags .tag-row {
    min-height: 35px;
    align-items: center;
    justify-content: flex-start;
    flex-wrap: nowrap;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: thin;
  }
  .provider-preview-tags .tag-chip,
  .provider-tag-editor .tag-chip {
    flex: 0 0 auto;
  }
  .provider-preview-tags .tag-row::-webkit-scrollbar,
  .provider-tag-editor .tag-row::-webkit-scrollbar,
  .model-capability-editor .tag-row::-webkit-scrollbar {
    height: 4px;
  }
  .provider-preview-tags .tag-row::-webkit-scrollbar-thumb,
  .provider-tag-editor .tag-row::-webkit-scrollbar-thumb,
  .model-capability-editor .tag-row::-webkit-scrollbar-thumb {
    background: var(--theme-scrollbar-thumb);
    border-radius: 999px;
  }
  .preview-tag-hidden {
    visibility: hidden;
    pointer-events: none;
  }
  .provider-preview-section
    .provider-connection-row
    + .provider-connection-row {
    margin-top: 10px;
  }
  .model-preview .model-capability-editor .tag-row {
    justify-content: flex-start;
  }
  .provider-icon-field,
  .provider-name-field,
  .provider-tag-editor,
  .provider-level-field,
  .provider-status-switch {
    min-width: 0;
  }
  .provider-icon-field :global(.icon-picker-trigger) {
    width: 35px;
    height: 35px;
  }
  .provider-icon-field,
  .provider-tag-editor,
  .provider-level-field,
  .provider-connection-test {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .provider-tag-editor .tag-row {
    min-height: 35px;
    align-items: center;
    justify-content: flex-start;
    flex-wrap: nowrap;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: thin;
  }
  .provider-tag-editor {
    justify-self: start;
  }
  .provider-level-field {
    justify-self: stretch;
    width: 100%;
    min-width: 0;
  }
  .provider-level-field :global(.field-label) {
    text-align: left;
  }
  .provider-status-switch :global(.switch-control) {
    align-self: center;
    justify-self: center;
    transform: translateY(-7px);
  }
  .provider-connection-test {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 5px;
    width: 80px;
    min-width: 80px;
  }
  .provider-connection-test :global(.field-label) {
    text-align: center;
  }
  .provider-runtime-grid,
  .provider-connection-row {
    display: grid;
    gap: 10px;
  }
  .provider-runtime-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
    margin-top: 10px;
    min-height: 55px;
  }
  .provider-connection-row {
    grid-template-columns: minmax(0, 1fr) minmax(0, 2fr);
  }
  .provider-connection-row > label,
  .provider-connection-row > .provider-preview-field {
    min-height: 55px;
  }
  .provider-connection-row + .provider-connection-row {
    margin-top: 10px;
  }
  .provider-type-picker {
    position: relative;
  }
  .model-primary-row {
    display: grid;
    grid-template-columns:
      minmax(130px, 1fr)
      minmax(0, 325px)
      repeat(3, 90px)
      36px 36px;
    align-items: center;
    column-gap: 8px;
    row-gap: 6px;
    min-height: 52px;
    min-width: 0;
  }
  .model-columns-header {
    display: grid;
    grid-template-columns:
      minmax(130px, 1fr)
      minmax(0, 325px)
      repeat(3, 90px)
      36px 36px;
    align-items: center;
    column-gap: 8px;
    min-height: 28px;
    padding: 0 12px;
    color: var(--theme-fg-subtle);
    background: var(--theme-bg-subtle);
    border-bottom: 1px solid var(--theme-divider);
    font-size: 10px;
    font-weight: 600;
  }
  .model-columns-header span:nth-last-child(-n + 2) {
    text-align: center;
  }
  .model-columns-header i {
    margin-left: 3px;
    color: var(--theme-required);
    font-style: normal;
  }
  .model-primary-row :global(.field-label) {
    display: none;
  }
  .model-name-field,
  .model-capability-editor,
  .model-runtime-field,
  .model-default-control,
  .model-enabled-control {
    min-width: 0;
  }
  .model-runtime-field {
    display: grid;
    gap: 5px;
    width: 90px;
    min-width: 90px;
    max-width: 90px;
    transform: translateY(-2px);
  }
  .model-runtime-field + .model-runtime-field {
    margin-left: 0;
  }
  .model-capability-editor + .model-runtime-field {
    margin-left: 0;
  }
  .model-runtime-field :global(.text-input-wrap input),
  .model-runtime-field .provider-preview-value {
    width: 90px;
    max-width: 90px;
    height: 35px;
    min-height: 35px;
    justify-self: start;
    align-self: center;
  }
  .model-runtime-field :global(.field-label) {
    margin-bottom: 0;
    text-align: left;
  }
  .model-capability-editor .tag-row {
    min-height: 35px;
    align-items: center;
    justify-content: flex-start;
    flex-wrap: nowrap;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: thin;
  }
  .model-capability-editor {
    display: grid;
    gap: 5px;
    align-self: stretch;
    justify-self: stretch;
    max-width: 100%;
    margin-right: 0;
    overflow: hidden;
  }
  .model-capability-editor .tag-chip {
    flex: 0 0 auto;
    min-height: 24px;
  }
  .model-capability-editor .tag-chip:not(.active) {
    color: var(--theme-fg-muted);
    background: var(--theme-bg-input);
    border-color: var(--theme-border);
  }
  .model-default-control,
  .model-enabled-control {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 5px;
    align-self: center;
    height: 52px;
    min-height: 52px;
    width: 36px;
    min-width: 36px;
    max-width: 36px;
  }
  .model-default-control,
  .model-enabled-control {
    justify-self: center;
  }
  .model-default-control {
    margin-left: 0;
  }
  .model-enabled-control {
    margin-left: 0;
  }
  .model-enabled-control :global(.field-label) {
    width: 100%;
    text-align: center;
  }
  .model-default-control input,
  .model-enabled-control :global(.switch-control) {
    flex: 0 0 auto;
    align-self: center;
  }
  .model-default-control input {
    width: 16px;
    min-height: 16px;
    height: 16px;
    margin: 0;
    padding: 0;
    appearance: none;
    position: relative;
    background: transparent;
    border: 2px solid var(--color-primary);
    border-radius: 50%;
  }
  .model-default-control input::after {
    position: absolute;
    top: 2px;
    left: 2px;
    width: 8px;
    height: 8px;
    background: var(--color-primary);
    border-radius: 50%;
    content: '';
    transform: scale(0);
    transition: transform 0.12s ease;
  }
  .model-default-control input:checked::after {
    transform: scale(1);
  }
  .model-default-control input:disabled {
    opacity: 1;
  }
  .model-default-control input[type='radio']:focus,
  .model-default-control input[type='radio']:focus-visible {
    outline: none;
    box-shadow: none;
  }
  :global(.llm-status-toggle) {
    align-self: center;
    justify-self: center;
    flex: 0 0 36px;
    width: 36px;
    min-width: 36px;
    height: 20px;
    min-height: 20px;
    padding: 0;
    border-radius: 999px;
  }
  :global(.llm-status-toggle > span) {
    width: 16px;
    height: 16px;
    margin: 2px;
    border-radius: 50%;
  }
  .engine-editor {
    display: grid;
    gap: 16px;
    padding: 16px;
  }
  .editor-heading {
    position: relative;
    align-items: center;
  }
  .editor-heading h3 {
    color: var(--theme-fg-strong);
  }
  .editor-heading-actions {
    display: flex;
    align-items: center;
    gap: 7px;
  }
  .engine-editor-identity-row {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto auto;
    align-items: start;
    gap: 12px;
    min-width: 0;
  }
  .engine-icon-field,
  .engine-name-field,
  .engine-tag-editor,
  .engine-status-switch {
    min-width: 0;
  }
  .engine-icon-field,
  .engine-tag-editor,
  .engine-status-switch {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .engine-editor-identity-row .field-label {
    margin-bottom: 0;
  }
  .engine-name-field :global(.text-input-wrap input) {
    min-width: 0;
  }
  .field-label {
    display: block;
    margin-bottom: 5px;
    color: var(--theme-fg-muted);
    font-size: 10px;
  }
  .capability-field {
    display: flex;
    min-width: 0;
    flex-direction: column;
  }
  .capability-picker {
    position: relative;
    display: flex;
    min-width: 0;
    flex: 1;
  }
  .capability-chip-list {
    display: flex;
    flex: 1;
    flex-wrap: wrap;
    align-content: flex-start;
    gap: 6px;
    min-height: 35px;
    padding: 8px;
    background: var(--theme-bg-input);
    border: 1px solid var(--theme-border);
    border-radius: 4px;
  }
  .capability-chip {
    min-height: 24px;
    padding: 0 8px;
    color: var(--theme-fg-muted);
    background: var(--theme-bg-subtle);
    border: 1px solid var(--theme-border);
    border-radius: 4px;
    font-size: 10px;
  }
  .capability-chip:hover,
  .capability-chip.active {
    color: var(--theme-action);
    background: var(--theme-bg-accent-soft);
    border-color: var(--theme-border-focus);
  }
  .capability-add {
    display: inline-grid;
    place-items: center;
    width: 24px;
    height: 24px;
    padding: 0;
    color: var(--theme-accent);
    background: transparent;
    border: 1px dashed var(--theme-border-focus);
    border-radius: 4px;
  }
  .capability-add:hover {
    background: var(--theme-bg-accent-soft);
  }
  .engine-description-field {
    display: flex;
    min-width: 0;
    min-height: 0;
    flex-direction: column;
  }
  .engine-editor-content {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    align-items: stretch;
    gap: 12px;
    min-width: 0;
  }
  .capability-field,
  .engine-description-field {
    min-width: 0;
  }
  .capability-inline-add {
    position: relative;
    z-index: 8;
    display: grid;
    width: 180px;
    flex: 0 0 180px;
  }
  .capability-inline-add > input {
    width: 100%;
    min-height: 24px;
    padding: 6px 8px;
    color: var(--theme-fg);
    background: var(--theme-bg-input);
    border: 1px solid var(--theme-border);
    border-radius: 4px;
    font-size: 11px;
  }
  .capability-inline-options {
    position: absolute;
    z-index: 1;
    top: calc(100% + 4px);
    right: 0;
    left: 0;
    display: grid;
    max-height: 190px;
    overflow: auto;
    padding: 5px;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border-strong);
    border-radius: 5px;
    box-shadow: var(--theme-shadow);
  }
  .capability-inline-options button {
    padding: 7px 8px;
    color: var(--theme-fg);
    background: transparent;
    border: 0;
    border-radius: 3px;
    text-align: left;
    font-size: 11px;
  }
  .capability-inline-options button:hover {
    color: var(--theme-accent-contrast);
    background: var(--theme-action);
  }
  .capability-inline-options .capability-create {
    color: var(--theme-action);
    border-top: 1px solid var(--theme-divider);
  }
  .capability-inline-options .capability-empty {
    padding: 9px 8px;
    color: var(--theme-fg-muted);
    font-size: 10px;
  }
  .engine-status-switch {
    display: grid;
    grid-template-rows: auto 35px;
    align-items: start;
    justify-items: end;
    gap: 5px;
    min-width: 34px;
  }
  .engine-status-switch :global(.field-label) {
    align-self: stretch;
    text-align: right;
  }
  .engine-status-switch :global(.switch-control) {
    align-self: center;
  }
  .engine-tag-editor {
    min-width: 0;
  }
  .engine-tag-editor .tag-row {
    min-height: 35px;
    align-items: center;
  }
  .drawer-form {
    display: grid;
  }
  .muted-chip {
    padding: 5px 7px;
    color: var(--theme-fg-muted);
    background: var(--theme-bg-subtle);
    border-radius: 4px;
    font-size: 10px;
  }
  .model-editor-list {
    display: grid;
    gap: 9px;
  }
  .model-editor {
    position: relative;
    display: grid;
    gap: 9px;
    padding: 0 12px;
    background: var(--theme-bg-surface);
    border: 1px solid var(--theme-border);
    border-radius: 5px;
  }
  .model-card {
    min-width: 0;
    overflow: visible;
  }
  .model-card.is-default {
    border-color: var(--theme-border);
    box-shadow: none;
  }

  .model-preview .model-name-field,
  .model-preview .model-runtime-field {
    min-height: 35px;
    align-self: center;
    align-content: center;
  }
  .model-preview .model-name-field .provider-preview-value,
  .model-preview .model-runtime-field .provider-preview-value {
    align-self: center;
  }
  .model-preview .model-capability-editor .tag-row {
    transform: none;
  }
  .model-editor-head {
    align-items: center;
    color: var(--theme-fg-strong);
    font-size: 11px;
  }
  .default-mark {
    display: inline-flex;
    margin-left: 6px;
    padding: 3px 5px;
    color: var(--theme-success);
    background: var(--theme-bg-success-soft);
    border-radius: 3px;
    font-size: 9px;
  }
  .model-tags {
    align-items: center;
  }
  .text-button {
    padding: 3px 5px;
    color: var(--theme-accent);
    background: transparent;
    border-color: transparent;
    font-size: 10px;
  }
  .model-remove {
    position: absolute;
    z-index: 2;
    top: -4px;
    right: -4px;
    background: transparent;
    border: 0;
    box-shadow: none;
  }
  .model-remove:hover:not(:disabled),
  .model-remove:focus,
  .model-remove:focus-visible,
  .model-remove:active,
  .model-remove:hover:focus,
  .model-remove:hover:focus-visible {
    color: var(--theme-accent);
    background: transparent;
    border: 0;
    box-shadow: none;
  }
  .model-remove:focus-visible {
    outline: 2px solid var(--theme-focus);
    outline-offset: 1px;
  }
  .mono {
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  }
  .drawer-placeholder {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    min-height: 360px;
    color: var(--theme-fg-muted);
    font-size: 12px;
  }
  .empty-state {
    padding: 28px 16px;
    color: var(--theme-fg-muted);
    text-align: center;
    font-size: 12px;
  }
  @media (max-width: 1100px) {
    .engine-directory {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .provider-workspace {
      grid-template-columns: minmax(0, 1fr) minmax(0, 3fr);
    }
  }
  @media (max-width: 420px) {
    .section-heading {
      align-items: stretch;
      flex-direction: column;
    }
    .engine-directory,
    .provider-workspace {
      grid-template-columns: 1fr;
    }
    .provider-drawer {
      position: static;
      height: auto;
      min-height: 0;
      max-height: none;
      overflow: visible;
    }
    .provider-list {
      height: auto;
      min-height: 0;
      overflow: visible;
    }
    .provider-list-scroll,
    .provider-drawer-scroll {
      flex: none;
      overflow: visible;
    }
    .provider-row {
      grid-template-columns: 1fr;
    }
    .provider-row-top-meta {
      min-width: 0;
    }
    .provider-search {
      width: auto;
    }
    .provider-workspace.drawer-open .provider-list {
      min-height: 0;
    }
    .form-grid,
    .provider-preview-identity-row,
    .engine-editor-identity-row,
    .engine-editor-content,
    .provider-identity-row,
    .provider-identity-primary,
    .provider-identity-secondary,
    .provider-identity-name,
    .provider-preview-primary,
    .provider-preview-secondary,
    .provider-preview-name,
    .provider-runtime-grid,
    .provider-connection-row,
    .provider-level-field,
    .model-primary-row {
      grid-template-columns: 1fr;
    }
    .provider-identity-primary,
    .provider-identity-secondary,
    .provider-identity-name,
    .provider-preview-primary,
    .provider-preview-secondary,
    .provider-preview-name {
      grid-column: auto;
    }
    .provider-identity-primary > .provider-level-field,
    .provider-preview-primary > .provider-preview-level-field {
      grid-column: auto;
    }
    .model-columns-header {
      display: none;
    }
    .model-editor {
      padding: 11px;
    }
    .model-primary-row :global(.field-label) {
      display: block;
    }
    .full {
      grid-column: auto;
    }
    .editor-heading {
      flex-wrap: wrap;
    }
    .editor-heading-actions {
      margin-left: auto;
    }
    .provider-status-switch {
      justify-items: center;
      width: auto;
      min-width: 0;
    }
    .provider-connection-test,
    .provider-preview-connection-test {
      width: auto;
      min-width: 0;
    }
    .provider-level-field,
    .provider-preview-status {
      width: auto;
      min-width: 0;
    }
    .provider-status-switch :global(.field-label) {
      text-align: center;
    }
    .model-default-control {
      justify-self: center;
    }
    .model-enabled-control {
      justify-self: center;
    }
    .model-runtime-field {
      width: 90px;
      min-width: 90px;
      max-width: 90px;
    }
    .model-runtime-field :global(.text-input-wrap input),
    .model-runtime-field .provider-preview-value {
      width: 90px;
      max-width: 90px;
    }
    .model-capability-editor + .model-runtime-field,
    .model-runtime-field + .model-runtime-field {
      margin-left: 0;
    }
    .model-default-control,
    .model-enabled-control {
      margin-left: 0;
    }
  }
</style>
