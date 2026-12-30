<script lang="ts">
  import { changedFields } from '../../lib/changes';
  import EmptyState from '../../components/EmptyState.svelte';
  import { tick } from 'svelte';
  import {
    ArrowLeft,
    Boxes,
    Cpu,
    Plus,
    Pencil,
    X,
    RefreshCw,
    Save,
    Trash2
  } from 'lucide-svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import ConnectionTest from '../../components/ConnectionTest.svelte';
  import ScopeLevelBadge from '../../components/ScopeLevelBadge.svelte';
  import FieldLabel from '../../components/FieldLabel.svelte';
  import IconPicker from '../../components/IconPicker.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import IconValue from '../../components/IconValue.svelte';
  import MessageBanner from '../../components/MessageBanner.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import Switch from '../../components/Switch.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import { providerTypeOptions } from './providerCatalog';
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
  let engineWidth = 0;
  let showCatalog = false;
  let engineInfo: EngineCatalogItem | undefined;
  let showMobileList = true;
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
  let capabilityInput: SearchInput;
  let capabilityTerms: string[] = [...fallbackCapabilityTerms];
  let providerDraft: ProviderDraft = emptyProvider();
  let modelEditorList: HTMLDivElement;
  let engineErrors: Record<string, string> = {};
  let providerErrors: Record<string, string> = {};
  let sourceProviders: Provider[] = providers;
  let providerSearch = '';
  let requestedScopeId = '';
  let providerListState: 'loading' | 'ready' | 'error' = 'loading';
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
    icon: providerBrandIconValue(option.value)
  }));

  type ProviderDraft = {
    id?: string;
    name: string;
    status: string;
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
  function channelStatus(provider: Provider) {
    if (provider.status !== 'active') return '已停用';
    const test = provider.last_connection_test;
    if (!test) return '未测试';
    return test.status === 'succeeded' ? `${test.latency_ms} ms` : '连接失败';
  }
  function modelCapabilityLabels(model: ProviderModel | undefined) {
    return (model ? modelTagsOf(model) : []).map(
      (tag) => modelTags.find((item) => item.value === tag)?.label ?? tag
    );
  }
  function providerMatches(provider: Provider, query: string) {
    const modelValues = (provider.config.models ?? []).flatMap((model) => [
      model.name,
      ...modelTagsOf(model),
      ...modelCapabilityLabels(model)
    ]);
    return [
      provider.name,
      provider.config.provider_type,
      providerTypeLabel(provider.config.provider_type),
      provider.config.base_url,
      ...modelValues
    ].some((value) =>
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
  $: drawerProviderType = editingProvider
    ? providerDraft.providerType
    : selectedProvider?.config.provider_type;
  $: providerDraftTest = providerDraft.id
    ? (providerDraftTestOverride ??
      sourceProviders.find((item) => item.id === providerDraft.id)
        ?.last_connection_test)
    : undefined;
  $: providerQuery = providerSearch.trim().toLowerCase();
  $: filteredProviders = providerQuery
    ? sourceProviders.filter((provider) =>
        providerMatches(provider, providerQuery)
      )
    : sourceProviders;
  $: primaryEngine =
    engines.find((item) => item.tags?.includes('general')) ?? engines[0];
  $: compactEngines =
    engines.length > 1 &&
    engines.length <= 4 &&
    engineWidth >= engines.length * 268;
  $: selectedEngine = engines.find((item) => item.id === selectedEngineId);
  $: if (scopeId && scopeId !== requestedScopeId) {
    requestedScopeId = scopeId;
    void loadCatalog(scopeId);
  }

  async function loadCatalog(catalogScopeId: string) {
    providerListState = 'loading';
    try {
      const [engineResult, bindingResult, providerResult, termResult] =
        await Promise.all([
          api.engines(catalogScopeId),
          api.engineBindings(catalogScopeId),
          api.providers(catalogScopeId),
          api.engineCapabilityTerms()
        ]);
      if (scopeId !== catalogScopeId) return;
      engines = engineResult.items;
      bindings = bindingResult;
      capabilityTerms = termResult.items.length
        ? termResult.items
        : [...fallbackCapabilityTerms];
      sourceProviders = providerResult.items;
      providerListState = 'ready';
      onProvidersChanged(providerResult.items);
      providerSearch = '';
      showMobileList = true;
      selectedProviderId = sourceProviders[0]?.id ?? '';
      drawerOpen = Boolean(sourceProviders[0]);
    } catch (error) {
      if (scopeId !== catalogScopeId) return;
      providerListState = 'error';
      onError(describeError(error, '大模型目录加载失败'));
    }
  }
  async function reloadProviders(): Promise<Provider[]> {
    const result = await api.providers(scopeId);
    sourceProviders = result.items;
    providerListState = 'ready';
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
    showMobileList = false;
    selectedProviderId = provider.id;
    drawerOpen = true;
    editingProvider = false;
    providerDraftTestOverride = undefined;
    clearProviderEditorMessage();
    providerDraft = toDraft(provider);
  }
  function toDraft(provider: Provider): ProviderDraft {
    const config = provider.config;
    return {
      id: provider.id,
      name: provider.name,
      status: provider.status,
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
    showMobileList = false;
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
    if (!canManageEngine) return;
    engineInfo = undefined;
    showCatalog = false;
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
  async function addModel() {
    providerDraft.models = [...providerDraft.models, emptyModel()];
    await tick();
    modelEditorList?.lastElementChild
      ?.querySelector<HTMLInputElement>('.model-name-field input')
      ?.focus();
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
  async function saveEngine() {
    if (!canManageEngine || !selectedEngine || busy) return;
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
      const changes = changedFields(selectedEngine, body);
      const saved = Object.keys(changes).length
        ? await api.updateEngine(selectedEngine.id, changes)
        : selectedEngine;
      await syncEngineBindings(saved.id, engineDraft.tags);
      await reloadEngineCatalog();
      selectedEngineId = saved.id;
      engineErrors = {};
      cancelEngineEdit();
      onNotice('引擎已保存，场景已同步');
    } catch (error) {
      setEngineEditorMessage(describeError(error, '保存引擎失败'), 'error');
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

{#snippet tags(values: string[] | undefined)}
  {#each scenarioTags.filter((tag) => isBound(values, tag.value)) as tag}
    <span class={`tag-chip active ${capabilityTagClass(tag.value)}`}
      >{tag.label}</span
    >
  {/each}
{/snippet}

{#snippet identity(engine: EngineCatalogItem)}
  <button
    type="button"
    class="engine-select"
    title={engine.description || engine.name}
    on:click={() =>
      canManageEngine ? openEditEngine(engine) : (engineInfo = engine)}
  >
    <span class="engine-icon"
      ><IconValue value={engine.icon || 'lucide:Cpu'} size={20} /></span
    >
    <strong>{engine.name}</strong>
  </button>
  <span class="service-state" class:healthy={engine.status === 'active'}
    >{engine.status === 'active' ? '运行中' : '已停用'}</span
  >
{/snippet}

{#snippet engineActions(engine: EngineCatalogItem)}
  <div class="engine-actions">
    <button
      type="button"
      class="engine-count"
      on:click={() => (engineInfo = engine)}
      >{engineCapabilities(engine).length} 项能力</button
    >
    {#if canManageEngine}<button
        class="icon-action edit-action"
        type="button"
        aria-label="编辑引擎"
        data-tooltip="编辑引擎"
        on:click={() => openEditEngine(engine)}><Pencil size={15} /></button
      >{/if}
  </div>
{/snippet}

{#snippet engineDetails(engine: EngineCatalogItem)}
  <p>{engine.description || '未填写引擎说明'}</p>
  <div class="engine-capabilities" aria-label="引擎能力">
    {#each engineCapabilities(engine) as term}<span>{term}</span>{:else}<span
        >暂无能力</span
      >{/each}
  </div>
{/snippet}

{#snippet engineCards(full: boolean)}
  <div class="engine-directory" class:full>
    {#each engines as engine (engine.id)}
      <article class="engine-card">
        <div class="engine-line">{@render identity(engine)}</div>
        {#if full}{@render engineDetails(engine)}{/if}
        <div class="engine-line">
          <div class="tag-row">{@render tags(engine.tags)}</div>
          {@render engineActions(engine)}
        </div>
      </article>
    {/each}
  </div>
{/snippet}

{#snippet providerLogo(type: string | undefined, size: number)}
  <span class="provider-logo"
    ><IconValue value={providerBrandIconValue(type)} {size} /></span
  >
{/snippet}

<section class="llm-page">
  <section
    class="engine-section"
    aria-label="引擎"
    bind:clientWidth={engineWidth}
  >
    {#if compactEngines}
      {@render engineCards(false)}
    {:else}
      <div class="engine-frame">
        <h2>引擎 <small>ENGINE</small></h2>
        {#if primaryEngine}
          {@render identity(primaryEngine)}
          <div class="tag-row">{@render tags(primaryEngine.tags)}</div>
          {#if engines.length > 1}
            <button
              class="engine-count catalog-button"
              type="button"
              on:click={() => (showCatalog = true)}
              ><Boxes size={15} />全部引擎 ({engines.length})</button
            >
          {:else}
            {@render engineActions(primaryEngine)}
          {/if}
        {:else}<span class="service-state">当前级别暂无引擎</span>{/if}
      </div>
    {/if}
    {#if engineInfo}
      {@const engine = engineInfo}
      <ModalDialog
        title={engine.name}
        showConfirm={canManageEngine}
        confirmLabel="编辑引擎"
        cancelLabel={showCatalog ? '返回' : '关闭'}
        onCancel={() => (engineInfo = undefined)}
        onConfirm={() => openEditEngine(engine)}
      >
        <div class="engine-info">
          {@render engineDetails(engine)}
          <div class="tag-row">场景绑定 {@render tags(engine.tags)}</div>
        </div>
      </ModalDialog>
    {:else if showCatalog}
      <ModalDialog
        title={`全部引擎 · ${engines.length}`}
        size="large"
        showConfirm={false}
        cancelLabel="关闭"
        onCancel={() => (showCatalog = false)}
      >
        {@render engineCards(true)}
      </ModalDialog>
    {:else if editingEngine}
      <ModalDialog
        title="编辑引擎"
        size="large"
        confirmLabel="保存引擎"
        confirmForm="engine-editor"
        message={engineEditorMessage}
        messageTone={engineEditorMessageTone}
        {busy}
        onCancel={cancelEngineEdit}
      >
        <form
          id="engine-editor"
          class="engine-editor"
          novalidate
          on:submit|preventDefault={saveEngine}
        >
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
                      <SearchInput
                        bind:this={capabilityInput}
                        bind:value={capabilitySearch}
                        literal
                        width="100%"
                        height="28px"
                        on:keydown={handleCapabilityKeydown}
                        placeholder="筛选或输入"
                        ariaLabel="筛选或输入新能力词条"
                      />
                      <div class="capability-inline-options">
                        {#each filteredCapabilityTerms as term}<button
                            type="button"
                            role="option"
                            aria-selected="false"
                            on:click={() => selectCapability(term)}
                            >{term}</button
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
      </ModalDialog>
    {/if}
  </section>

  <section class="provider-section" aria-label="渠道">
    <div
      class="provider-workspace"
      class:mobile-list={showMobileList || !drawerOpen}
    >
      <section class="provider-list panel">
        <div class="list-toolbar">
          <div class="provider-heading">
            <h2>渠道 <small>PROVIDERS</small></h2>
            <span>{filteredProviders.length} 个大模型渠道</span>
          </div>
          <SearchInput
            bind:value={providerSearch}
            width="100%"
            height="31px"
            placeholder="搜索渠道或模型"
            ariaLabel="搜索渠道"
          />
          <button
            class="icon-button"
            type="button"
            on:click={reloadProviders}
            aria-label="刷新渠道"
            data-tooltip="刷新渠道"><RefreshCw size={15} /></button
          >
          {#if canManageProvider}<button
              class="icon-button"
              type="button"
              on:click={openNewProvider}
              data-tooltip="新增渠道"
              aria-label="新增渠道"><Plus size={16} /></button
            >{/if}
        </div>
        <div class="provider-list-scroll compact-scrollbar">
          {#each filteredProviders as provider (provider.id)}
            {@const status = channelStatus(provider)}
            {@const test = provider.last_connection_test}
            {@const level = scopeType(provider.scope_id)}
            {@const defaultModel =
              provider.config.default_model?.trim() || '无默认模型'}
            <button
              type="button"
              class="provider-row"
              aria-pressed={provider.id === selectedProviderId &&
                (!editingProvider || !!providerDraft.id)}
              on:click={() => selectProvider(provider)}
            >
              {@render providerLogo(provider.config.provider_type, 22)}
              <span class="provider-copy">
                <span class="provider-line">
                  <strong title={provider.name}>{provider.name}</strong>
                  <ScopeLevelBadge
                    type={level === 'platform' ||
                    level === 'team' ||
                    level === 'project'
                      ? level
                      : 'scope'}
                    label={scopeLevelLabel(level)}
                  />
                  <span
                    class="service-state"
                    title={status}
                    class:healthy={provider.status === 'active' &&
                      test?.status === 'succeeded'}
                    class:failed={provider.status === 'active' &&
                      test?.status === 'failed'}>{status}</span
                  >
                </span>
                <span class="provider-line provider-meta">
                  <small class="provider-default-model" title={defaultModel}
                    >{defaultModel}</small
                  >
                  <span class="provider-model-summary">
                    <small>{provider.config.models.length} 个模型</small>
                    {@render tags(provider.tags)}
                  </span>
                </span>
              </span>
            </button>
          {:else}
            <EmptyState>
              {#if providerListState === 'loading'}
                正在加载渠道…
              {:else if providerListState === 'error'}
                渠道加载失败，请刷新重试。
              {:else if providerQuery}
                没有匹配的渠道。
              {:else}
                <span>当前级别暂无渠道。</span>
                {#if canManageProvider}
                  <button
                    class="primary provider-add"
                    type="button"
                    on:click={openNewProvider}
                  >
                    <Plus
                      size={15}
                      strokeWidth={2}
                      aria-hidden="true"
                    />新增渠道
                  </button>
                {/if}
              {/if}
            </EmptyState>
          {/each}
        </div>
      </section>
      <button
        type="button"
        class="mobile-back"
        on:click={() => (showMobileList = true)}
        ><ArrowLeft size={15} />渠道列表</button
      >
      {#if drawerOpen}
        <aside class="provider-drawer panel">
          <header class="drawer-heading">
            <div class="drawer-title">
              {@render providerLogo(drawerProviderType, 24)}
              <div>
                <h2>
                  {editingProvider
                    ? providerDraft.id
                      ? providerDraft.name || '编辑渠道'
                      : '新增渠道'
                    : selectedProvider?.name}
                </h2>
                {#if editingProvider || selectedProvider}<small
                    >{`${providerTypeLabel(drawerProviderType ?? '').toLowerCase()} · ${editingProvider ? providerDraft.defaultModel || providerDraft.models[0]?.name || '未设置默认模型' : selectedProvider?.config.default_model || selectedProvider?.config.models?.[0]?.name || '未设置默认模型'}`}</small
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
                    class="danger-button"
                    type="button"
                    on:click={() =>
                      selectedProvider && void deleteProvider(selectedProvider)}
                    ><Trash2 size={15} aria-hidden="true" />删除</button
                  ><button
                    class="primary"
                    type="button"
                    on:click={openEditProvider}
                    ><Pencil size={15} aria-hidden="true" />编辑</button
                  >{/if}
              </div>{/if}
          </header>
          <div
            class="provider-drawer-scroll compact-scrollbar"
            class:previewing={!editingProvider && !!selectedProvider}
          >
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
                  <div class="provider-basic-grid">
                    <label class="provider-name-field"
                      ><FieldLabel
                        text="名称"
                        required
                        invalid={Boolean(providerErrors.name)}
                      /><TextInput
                        bind:value={providerDraft.name}
                        invalid={Boolean(providerErrors.name)}
                        invalidMode="bubble"
                        invalidMessage={validationMessage(providerErrors.name)}
                        required
                        placeholder="名称"
                      /></label
                    >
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
                          providerDraft.id && testingProviders[providerDraft.id]
                        )}
                        disabled={!providerDraft.id}
                        onTest={() => void testProvider()}
                      />
                    </div>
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
                <div class="drawer-section model-section">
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
                  <div
                    class="model-editor-list compact-scrollbar"
                    bind:this={modelEditorList}
                  >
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
                <div class="provider-basic-grid">
                  <div class="provider-preview-field">
                    <FieldLabel text="名称" required /><strong
                      class="provider-preview-value"
                      >{selectedProvider.name}</strong
                    >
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
                  <div
                    class="provider-preview-field provider-preview-connection-test"
                  >
                    <FieldLabel text="连接" /><ConnectionTest
                      status={selectedProvider.last_connection_test?.status ===
                      'succeeded'
                        ? 'succeeded'
                        : selectedProvider.last_connection_test
                          ? 'failed'
                          : ''}
                      latencyMs={selectedProvider.last_connection_test
                        ?.latency_ms ?? 0}
                      message={selectedProvider.last_connection_test?.message ??
                        ''}
                      checkedAt={selectedProvider.last_connection_test
                        ?.checked_at ?? ''}
                      busy={Boolean(testingProviders[selectedProvider.id])}
                      onTest={() => void testProvider()}
                    />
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
                        ><IconValue
                          value={providerBrandIconValue(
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
              <div
                class="drawer-section provider-preview-section model-section"
              >
                <div class="section-title">
                  <h3>模型能力</h3>
                </div>
                <div class="model-editor-list compact-scrollbar">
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
    grid-template-rows: auto minmax(0, 1fr);
    flex: 1 1 0;
    min-height: 0;
    min-width: 0;
    gap: var(--summary-content-gap);
    padding-top: var(--page-content-top-gap);
  }
  .drawer-heading,
  .list-toolbar,
  .section-title,
  .model-editor-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 16px;
  }
  button.primary[type='submit'],
  .section-title-action,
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
  button.primary[type='submit'],
  .section-title-action,
  button.secondary {
    min-height: 37px;
    padding: 0 14px;
    font-size: 12px;
    font-weight: 700;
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
  .engine-section {
    min-width: 0;
  }
  .engine-directory {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 255px), 1fr));
    gap: 10px;
  }
  .engine-directory.full {
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 270px), 1fr));
  }
  .engine-frame,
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
  .engine-frame,
  .engine-line,
  .engine-select,
  .engine-actions,
  .engine-count,
  .service-state,
  .provider-line,
  .provider-row,
  .mobile-back {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .engine-frame {
    min-height: 64px;
    padding: 9px 16px;
    gap: 16px;
  }
  .engine-frame h2,
  .provider-heading h2 {
    font-size: 14px;
    white-space: nowrap;
  }
  .engine-frame h2 {
    flex: none;
    padding-right: 20px;
    border-right: 1px solid var(--theme-border);
  }
  .provider-heading > span {
    display: block;
    font-size: 11px;
    color: var(--theme-fg-muted);
    margin-top: 3px;
  }
  .engine-frame small,
  .provider-heading small {
    color: var(--theme-fg-muted);
    font-size: 11px;
    font-weight: 500;
    margin-left: 4px;
  }
  .engine-card,
  .engine-info {
    display: grid;
    min-width: 0;
    gap: 10px;
    align-content: start;
  }
  .engine-card {
    padding: 10px 13px;
    gap: 6px;
  }
  .engine-card p,
  .engine-info p,
  .engine-info .tag-row {
    color: var(--theme-fg-muted);
    font-size: 12px;
    overflow-wrap: anywhere;
    align-items: center;
  }
  .engine-line {
    justify-content: space-between;
    gap: 5px;
  }
  .engine-select,
  .engine-count,
  .mobile-back {
    background: transparent;
    border: 0;
    color: var(--theme-fg-strong);
    padding: 0;
    font-size: 14px;
  }
  .engine-select strong,
  .provider-line strong {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-weight: 600;
  }
  .engine-select:hover,
  .engine-count:hover,
  .mobile-back:hover {
    color: var(--theme-action);
  }
  .engine-icon,
  .provider-logo {
    display: grid;
    place-items: center;
    flex: none;
    border-radius: 6px;
  }
  .engine-icon {
    width: 34px;
    height: 34px;
    color: var(--theme-action);
    background: var(--theme-bg-accent-soft);
  }
  .engine-card .engine-icon {
    width: 28px;
    height: 28px;
  }
  .engine-actions,
  .catalog-button {
    margin-left: auto;
    flex: none;
  }
  .engine-count,
  .mobile-back {
    min-height: 28px;
    white-space: nowrap;
    color: var(--theme-fg-muted);
    font-size: 12px;
  }
  .engine-line .engine-count {
    font-size: 11px;
  }
  .service-state {
    font-size: 11px;
    white-space: nowrap;
    flex: none;
    gap: 5px;
    color: var(--theme-fg-muted);
  }
  .service-state::before {
    content: '';
    width: 6px;
    height: 6px;
    background: currentColor;
    border-radius: 50%;
  }
  .service-state.healthy {
    color: var(--theme-success);
  }
  .service-state.failed {
    color: var(--theme-danger);
  }
  .engine-capabilities,
  .tag-row,
  .model-tags {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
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
  .engine-line .tag-row,
  .provider-model-summary {
    gap: 4px;
  }
  .engine-line .tag-chip,
  .provider-meta .tag-chip {
    min-height: 20px;
    font-size: 10px;
    padding: 0 4px;
    white-space: nowrap;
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
  .provider-section {
    container-type: inline-size;
    display: grid;
    min-width: 0;
    min-height: 0;
  }
  .provider-workspace {
    display: grid;
    grid-template-columns: minmax(310px, 1fr) minmax(0, 3fr);
    gap: 12px;
    min-height: 0;
    min-width: 0;
  }
  .provider-list,
  .provider-drawer {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
  }
  .provider-list-scroll {
    container-type: inline-size;
    min-height: 0;
    flex: 1;
    overflow-y: auto;
    padding: 6px 9px 10px;
  }
  .provider-add {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
  }
  .list-toolbar {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto auto;
    align-items: center;
    gap: 5px;
    min-height: 59px;
    padding: 9px 11px;
    color: var(--theme-fg-strong);
    border-bottom: 1px solid var(--theme-divider);
    font-size: 13px;
  }
  .list-toolbar :global(.search-input) {
    min-width: 0;
  }
  .list-toolbar :global(input) {
    font-size: 11px;
  }
  .list-toolbar .icon-button {
    height: 29px;
    width: 29px;
    min-width: 29px;
    min-height: 29px;
    padding: 0;
    background: transparent;
    border: 0;
    color: var(--theme-fg-muted);
  }
  .list-toolbar .icon-button:is(:hover,:active) { background:var(--action-icon-bg,var(--theme-bg-accent-soft)); }
  .provider-row:hover {
    background: var(--theme-bg-hover);
  }
  .provider-row {
    width: 100%;
    gap: 10px;
    text-align: left;
    padding: 12px 10px;
    border: 1px solid transparent;
    border-radius: 6px;
    background: transparent;
    margin: 3px 0;
    color: var(--theme-fg);
  }
  .provider-row[aria-pressed='true'] {
    background: var(--theme-bg-accent-soft);
    border-color: var(--theme-border-focus);
  }
  .provider-logo {
    width: 32px;
    height: 32px;
    background: transparent;
    border: 1px solid var(--theme-border);
    color: var(--theme-icon-fg);
  }
  .provider-copy {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 5px;
    flex: 1;
    min-width: 0;
  }
  .provider-line {
    gap: 5px;
    font-size: 13px;
    line-height: 20px;
  }
  .provider-line :global(.scope-level-badge) {
    flex: none;
  }
  .provider-line .service-state {
    margin-left: auto;
  }
  .provider-default-model {
    min-width: 55px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .provider-model-summary {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    margin-left: auto;
    flex: none;
    max-width: calc(100% - 60px);
    flex-wrap: wrap;
  }
  .provider-meta small {
    font-size: 11px;
    color: var(--theme-fg-muted);
    white-space: nowrap;
  }
  @container (max-width: 330px) {
    .provider-row {
      padding: 8px;
      gap: 8px;
    }
    .provider-model-summary {
      gap: 2px;
    }
    .provider-meta .tag-chip {
      padding-inline: 1px;
    }
  }
  .mobile-back {
    display: none;
  }
  .provider-drawer-scroll {
    min-height: 0;
    flex: 1 1 0;
    overflow-y: auto;
  }
  .provider-drawer-scroll.previewing,
  .drawer-form {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto auto minmax(160px, 1fr);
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
    gap: 8px;
    margin-left: auto;
  }
  .drawer-heading-actions > button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
    white-space: nowrap;
  }
  .drawer-heading-message {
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
  .drawer-heading-message :global(.message-banner) {
    width: fit-content;
    max-width: 100%;
  }
  .drawer-title {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
  }
  .drawer-title > div {
    min-width: 0;
  }
  .drawer-title h2,
  .drawer-title small {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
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
  }
  .drawer-section + .drawer-section {
    border-top: 1px solid var(--theme-divider);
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
  .provider-basic-grid,
  .provider-connection-row {
    display: grid;
    align-items: start;
    gap: 10px;
  }
  .provider-basic-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr)) 80px;
  }
  .provider-connection-row {
    grid-template-columns: repeat(2, minmax(0, 2fr) minmax(0, 3fr));
  }
  .provider-basic-grid > *,
  .provider-connection-row > * {
    min-width: 0;
  }
  .provider-basic-grid > label,
  .provider-connection-row > label {
    grid-template-columns: minmax(0, 1fr);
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
    > .provider-preview-value:not(.provider-preview-switch-value) {
    height: 35px;
    min-height: 35px;
    justify-content: flex-start;
    padding-right: 0;
    padding-left: 0;
    padding-top: 0;
    padding-bottom: 0;
    text-align: left;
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
  .provider-preview-status,
  .provider-connection-test,
  .provider-preview-connection-test {
    display: grid;
    gap: 5px;
    justify-items: center;
    grid-template-rows: auto 35px;
    align-items: center;
  }
  .provider-preview-switch-value {
    justify-content: center;
    padding: 0;
  }
  .provider-basic-grid :global(.connection-test) {
    height: 35px;
    min-height: 35px;
  }
  .provider-preview-type {
    gap: 7px;
  }
  .provider-preview-provider-icon {
    display: inline-flex;
    flex: 0 0 auto;
    color: var(--theme-fg-muted);
  }
  .provider-tag-editor {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 5px;
  }
  .provider-preview-tags .tag-row,
  .provider-tag-editor .tag-row,
  .model-capability-editor .tag-row {
    min-height: 35px;
    align-items: center;
    align-content: center;
    justify-content: flex-start;
  }
  .preview-tag-hidden {
    display: none;
  }
  .provider-level-field :global(.field-label) {
    text-align: left;
  }
  .model-primary-row,
  .model-columns-header {
    display: grid;
    grid-template-columns:
      minmax(130px, 1fr) minmax(0, 325px) repeat(3, 90px)
      36px 36px;
    align-items: center;
    column-gap: 8px;
    min-width: 0;
  }
  .model-primary-row {
    row-gap: 6px;
    min-height: 52px;
  }
  .model-columns-header {
    position: sticky;
    top: 0;
    z-index: 3;
    min-height: 28px;
    padding: 0 37px 0 13px;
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
    display: grid;
    gap: 5px;
    width: 180px;
    max-width: 100%;
  }
  .capability-inline-options {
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
    height: 100%;
  }
  .muted-chip {
    padding: 5px 7px;
    color: var(--theme-fg-muted);
    background: var(--theme-bg-subtle);
    border-radius: 4px;
    font-size: 10px;
  }
  .model-section {
    container-type: inline-size;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto 1fr;
    min-height: min-content;
    min-width: 0;
  }
  .model-editor-list {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    grid-auto-rows: max-content;
    scroll-padding-top: 37px;
    gap: 9px;
  }
  .model-editor-list:has(.model-card + .model-card) {
    min-height: 140px;
    overflow: hidden auto;
  }
  .model-editor {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 9px;
    padding: 5px 36px 5px 12px;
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
    top: calc(50% - 16px);
    right: 2px;
    width: 32px;
    height: 32px;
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
    min-height: 0;
    color: var(--theme-fg-muted);
    font-size: 12px;
  }
  .empty-state {
    padding: 28px 16px;
    color: var(--theme-fg-muted);
    text-align: center;
    font-size: 12px;
  }
  @container (max-width: 920px) {
    .provider-workspace {
      grid-template-columns: minmax(0, 1fr);
      gap: 5px;
    }
    .provider-workspace.mobile-list .provider-drawer,
    .drawer-placeholder,
    .provider-workspace:not(.mobile-list) .provider-list {
      display: none;
    }
    .provider-workspace:not(.mobile-list) {
      grid-template-rows: auto minmax(0, 1fr);
    }
    .provider-workspace:not(.mobile-list) .mobile-back {
      display: flex;
      justify-self: start;
    }
  }
  @media (max-width: 950px) {
    .engine-frame h2,
    .engine-frame .tag-row {
      display: none;
    }
    .engine-frame {
      gap: 10px;
    }
    .provider-row {
      gap: 6px;
    }
    .provider-line .service-state {
      font-size: 0;
      gap: 0;
    }
  }
  @media (max-width: 720px) {
    .llm-page {
      gap: 10px;
      padding-top: 12px;
    }
    .engine-frame {
      min-height: 50px;
      padding: 7px 10px;
      gap: 6px;
    }
    .engine-frame .service-state {
      font-size: 0;
      gap: 0;
    }
    .engine-frame .engine-icon {
      height: 26px;
      width: 26px;
    }
    .engine-select {
      font-size: 12px;
    }
    .engine-editor-identity-row,
    .engine-editor-content {
      grid-template-columns: 1fr;
    }
  }
  @media (max-height: 560px) {
    .engine-frame {
      min-height: 42px;
      padding-block: 4px;
    }
    .llm-page {
      gap: 7px;
      padding-top: 8px;
    }
  }
  @container (max-width: 640px) {
    .provider-basic-grid,
    .provider-connection-row {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @container (max-width: 420px) {
    .provider-basic-grid,
    .provider-connection-row {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  @container (max-width: 690px) {
    .model-editor-list:has(.model-card + .model-card) {
      min-height: 300px;
    }
    .model-editor-list {
      scroll-padding-top: 0;
    }
    .model-columns-header {
      display: none;
    }
    .model-editor {
      padding: 10px 12px;
    }
    .model-primary-row {
      grid-template-columns: repeat(3, minmax(0, 1fr)) 36px 36px;
    }
    .model-primary-row :global(.field-label) {
      display: block;
    }
    .model-name-field {
      grid-column: span 2;
      grid-template-columns: minmax(0, 1fr);
    }
    .model-capability-editor {
      grid-column: span 3;
      padding-right: 24px;
    }
    .model-remove {
      top: 2px;
    }
  }
  @container (max-width: 460px) {
    .model-primary-row {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
    .model-name-field,
    .model-capability-editor {
      grid-column: 1 / -1;
    }
    .model-name-field {
      padding-right: 24px;
    }
    .model-capability-editor {
      padding-right: 0;
    }
    .model-runtime-field,
    .model-runtime-field :global(.text-input-wrap input),
    .model-runtime-field .provider-preview-value {
      min-width: 0;
      width: 100%;
    }
  }
</style>
