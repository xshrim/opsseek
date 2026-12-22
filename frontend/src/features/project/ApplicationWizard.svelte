<script lang="ts">
  import {
    ArrowRight,
    ChevronDown,
    ListChecks,
    ListX,
    Plus,
    RefreshCw,
    Search,
    Server,
    Trash2,
    X
  } from 'lucide-svelte';
  import { onDestroy, onMount } from 'svelte';
  import ApplicationEndpoints from './ApplicationEndpoints.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import ApplicationRuntimeIcon from '../../components/ApplicationRuntimeIcon.svelte';
  import Combobox, {
    type ComboboxOption
  } from '../../components/Combobox.svelte';
  import FormField from '../../components/FormField.svelte';
  import ResourceBrandIcon from '../../components/ResourceBrandIcon.svelte';
  import ScopeLevelBadge from '../../components/ScopeLevelBadge.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import Tabs from '../../components/Tabs.svelte';
  import ResourceBindingPicker from './ResourceBindingPicker.svelte';
  import { databaseBindingFields } from './databaseBindingFields';
  import ReadonlyTable from '../../components/ReadonlyTable.svelte';
  import type { ReadonlyTableColumn } from '../../components/ReadonlyTable.svelte';
  import { formatLabels, parseLabels } from '../../lib/labels';
  import { randomId } from '../../lib/randomId';
  import type { Application, Resource, User } from '../../lib/api';
  import { api } from '../../lib/api';
  import {
    resourcesForRuntime,
    runtimeLabel,
    runtimeIcon,
    javaArtifactFromCommandLine,
    normalizeRepositoryBinding,
    slugify,
    preserveConfiguredValue,
    type ApplicationResourceCreationResult,
    type ApplicationDraft,
    type ApplicationInstanceDraft,
    type ApplicationRuntimeKind,
    type RuntimeResourceKind
  } from './projectTypes';
  import {
    resourceCatalogTagClass,
    resourceCatalogTagsFor,
    resourceFormFor
  } from '../resource/resourceCatalog';

  export let resources: Resource[] = [];
  export let resourceScopeTypes: Record<string, string> = {};
  export let users: User[] = [];
  export let applications: Application[] = [];
  export let projects: Array<{ id: string; name: string; icon?: string }> = [];
  export let initialApplication: Application | null = null;
  export let projectId = '';
  export let initialRuntimeKind = '';
  export let initialTab: 'basic' | 'bindings' | 'applications' = 'basic';
  export let topology: import('../../lib/api').ProjectTopology | null = null;
  export let onSave: (applications: ApplicationDraft[]) => Promise<void> | void;
  export let onUpdate: (
    application: Application,
    draft: ApplicationDraft
  ) => Promise<void> | void = () => {};
  export let onCancel: () => void;
  export let onResourceCreated: (resource: Resource) => void = () => {};
  export let onRequestResourceCreate: (
    kind: RuntimeResourceKind,
    instanceId?: string
  ) => void = () => {};
  export let resourceCreationResult: ApplicationResourceCreationResult | null =
    null;

  type CandidateInstance = {
    name: string;
    target_resource_id: string;
    selector: Record<string, unknown>;
    log_binding?: Record<string, unknown>;
    status?: string;
  };
  type Candidate = {
    key: string;
    identity: string;
    runtime_kind: string;
    name: string;
    detail?: string;
    kind?: string;
    namespace?: string;
    replicas: number;
    ready_replicas?: number;
    ambiguous?: boolean;
    instances: CandidateInstance[];
  };
  type CandidateDraft = {
    name: string;
    id: string;
    description: string;
    icon: string;
    labels: string;
    critical: boolean;
    technicalOwnerIds: string[];
    operationsOwnerIds: string[];
    logPath: string;
    resourceBindings: ResourceBindingDraft[];
    applicationRelations: ApplicationRelationDraft[];
  };
  type ResourceBindingDraft = {
    key: string;
    resourceId: string;
    dependencyKind: string;
    binding: Record<string, string>;
    required: boolean;
  };
  function emptyResourceBinding(): ResourceBindingDraft {
    return {
      key: randomId(),
      resourceId: '',
      dependencyKind: 'other',
      binding: {},
      required: true
    };
  }
  type ApplicationRelationDraft = {
    targetApplicationId: string;
    projectId?: string;
    projectText?: string;
    applicationText?: string;
    endpoint?: string;
    description?: string;
    relationKind: 'depends_on';
  };
  const runtimeChoices: Array<{
    kind: ApplicationRuntimeKind;
    label: string;
    subtitle: string;
    description: string;
  }> = [
    {
      kind: 'virtual_machine',
      label: 'Host',
      subtitle: '虚拟机',
      description: '按进程关键字初筛'
    },
    {
      kind: 'containerized',
      label: 'Docker',
      subtitle: '容器化',
      description: '按容器名称初筛'
    },
    {
      kind: 'cloud_native',
      label: 'Kubernetes',
      subtitle: '云原生',
      description: '按命名空间和标签筛选'
    }
  ];
  const applicationDependencyColumns: ReadonlyTableColumn[] = [
    { key: 'project', label: '依赖项目', width: '23%' },
    { key: 'application', label: '依赖应用', width: '23%' },
    { key: 'endpoint', label: '端点', width: '22%' },
    { key: 'description', label: '描述', width: '24%' },
    {
      key: 'actions',
      label: '操作',
      width: '8%',
      className: 'application-dependency-actions'
    }
  ];

  let step = 0;
  let runtimeKind: ApplicationRuntimeKind = 'virtual_machine';
  let runtimeChosen = false;
  let runtimeResourceIds: string[] = [];
  let processKeyword = '';
  let containerKeyword = '';
  let namespace = '';
  let namespaceOptions: Array<{ value: string; label: string }> = [];
  let namespaceLoading = false;
  let labelSelector = '';
  let discoveredWorkloads: Candidate[] = [];
  let selectedCandidateKeys: string[] = [];
  let candidates: Candidate[] = [];
  let candidateDrafts: Record<string, CandidateDraft> = {};
  let activeCandidateKey = '';
  let loading = false;
  let saving = false;
  let submitAttempted = false;
  let error = '';
  let createdResources: Resource[] = [];
  let handledResourceCreationRequestId = '';
  let editInitialized = false;
  let initializedApplicationId = '';
  let bindingsCleared = false;
  let namespaceRequestId = 0;
  let discoveryRequestId = 0;
  let workloadRequestId = 0;
  let workloadTimer: ReturnType<typeof setTimeout> | undefined;
  let candidateSearch = '';
  let applicationTab: 'basic' | 'bindings' | 'applications' = initialTab;
  let collapsedBindingKeys = new Set<string>();
  let applicationCatalog: Array<Application & { project_name?: string }> = [];
  let conflictCandidateKeys = new Set<string>();
  let applicationProjectOptions: ComboboxOption[] = [];

  $: availableResources = [...resources, ...createdResources].filter(
    (resource, index, all) =>
      all.findIndex((item) => item.id === resource.id) === index
  );
  $: runtimeResources = resourcesForRuntime(availableResources, runtimeKind);
  $: runtimeResourceOptions = [
    ...runtimeResources.map((resource) => ({
      value: resource.id,
      label: resource.name
    })),
    {
      value: '__add_runtime_resource__',
      label: `新增 ${runtimeLabel(runtimeKind)} 资源`
    }
  ];
  $: ownerOptions = users
    .filter((user) => user.status === 'active')
    .map((user) => ({
      value: user.id,
      label: user.name,
      description: user.id
    }));
  $: applicationProjectOptions = projects.map((project) => ({
    value: project.id,
    label: project.name,
    iconKind: 'Project',
    icon: project.icon || 'lucide:FolderKanban'
  }));
  $: if (!initialApplication) {
    editInitialized = false;
    initializedApplicationId = '';
  }
  $: if (
    initialApplication &&
    (!editInitialized || initializedApplicationId !== initialApplication.id)
  ) {
    initializedApplicationId = initialApplication.id;
    initializeEdit(initialApplication);
  }
  // Keep the current application visible if an async candidate refresh clears the list.
  $: if (
    initialApplication &&
    editInitialized &&
    !bindingsCleared &&
    !loading &&
    candidates.length === 0
  ) {
    if (initialApplication.instances.length === 0)
      setUnboundCandidate(initialApplication);
    else
      setEditCandidate(
        initialApplication,
        parseExternalWorkloadIdentity(initialApplication.external_uid)
      );
  }
  $: activeCandidate = candidates.find(
    (candidate) => candidate.key === activeCandidateKey
  );
  $: activeDraft = activeCandidate
    ? candidateDrafts[activeCandidate.key]
    : undefined;
  $: normalizedCandidateSearch = candidateSearch.trim().toLocaleLowerCase();
  $: visibleCandidates = normalizedCandidateSearch
    ? candidates.filter((candidate) =>
        [
          candidate.name,
          candidate.detail ?? '',
          candidate.identity,
          candidate.kind ?? '',
          candidate.namespace ?? ''
        ].some((value) =>
          value.toLocaleLowerCase().includes(normalizedCandidateSearch)
        )
      )
    : candidates;
  $: allCandidatesSelected =
    candidates.length > 0 &&
    candidates.every((candidate) =>
      selectedCandidateKeys.includes(candidate.key)
    );
  $: conflictCandidateKeys = findApplicationCodeConflicts(
    candidates,
    selectedCandidateKeys,
    candidateDrafts,
    applicationCatalog,
    projectId,
    initialApplication,
    activeCandidateKey
  );
  $: runtimeLocked =
    Boolean(initialApplication?.instances.length) && !bindingsCleared;

  $: if (
    resourceCreationResult &&
    resourceCreationResult.requestId !== handledResourceCreationRequestId
  ) {
    handledResourceCreationRequestId = resourceCreationResult.requestId;
    handleResourceCreated(resourceCreationResult.resource);
  }

  onDestroy(() => {
    clearTimeout(workloadTimer);
    namespaceRequestId++;
    discoveryRequestId++;
    workloadRequestId++;
  });

  onMount(() => {
    void loadApplicationCatalog();
    if (initialRuntimeKind && !initialApplication)
      selectRuntime(initialRuntimeKind as ApplicationRuntimeKind);
  });

  async function loadApplicationCatalog() {
    const current = applications.map((item) => ({
      ...item,
      project_name: projects.find((project) => project.id === item.project_id)
        ?.name
    }));
    const missingProjects = projects.filter(
      (project) => project.id !== current[0]?.project_id
    );
    const results = await Promise.allSettled(
      missingProjects.map((project) => api.applicationOptions(project.id))
    );
    const remote = results.flatMap((result, index) =>
      result.status === 'fulfilled'
        ? result.value.map((item) => ({
            ...item,
            project_name: missingProjects[index].name
          }))
        : []
    );
    applicationCatalog = [...current, ...remote].filter(
      (item, index, all) =>
        all.findIndex((candidate) => candidate.id === item.id) === index
    );
  }

  async function refreshProjectApplications() {
    if (!projectId) return;
    const result = await api.applicationOptions(projectId);
    applicationCatalog = [
      ...applicationCatalog.filter((item) => item.project_id !== projectId),
      ...result
    ];
  }

  function findApplicationCodeConflicts(
    candidates: Candidate[],
    selectedCandidateKeys: string[],
    candidateDrafts: Record<string, CandidateDraft>,
    applicationCatalog: Array<Application & { project_name?: string }>,
    projectId: string,
    initialApplication: Application | null,
    activeCandidateKey: string
  ) {
    const selected = initialApplication
      ? candidates.filter((candidate) => candidate.key === activeCandidateKey)
      : candidates.filter((candidate) =>
          selectedCandidateKeys.includes(candidate.key)
        );
    const counts = new Map<string, string[]>();
    for (const candidate of selected) {
      const id = candidateDrafts[candidate.key]?.id.trim().toLowerCase();
      if (!id) continue;
      const keys = counts.get(id) ?? [];
      keys.push(candidate.key);
      counts.set(id, keys);
    }
    const conflicts = new Set<string>();
    for (const [id, keys] of counts) {
      if (keys.length > 1) keys.forEach((key) => conflicts.add(key));
      if (
        applicationCatalog.some(
          (item) =>
            item.project_id === projectId &&
            item.id !== initialApplication?.id &&
            item.id.toLowerCase() === id
        )
      )
        keys.forEach((key) => conflicts.add(key));
    }
    return conflicts;
  }

  function initializeEdit(application: Application) {
    editInitialized = true;
    bindingsCleared = false;
    candidateSearch = '';
    runtimeKind = application.runtime_kind as ApplicationRuntimeKind;
    const externalWorkload =
      runtimeKind === 'cloud_native'
        ? parseExternalWorkloadIdentity(application.external_uid)
        : null;
    runtimeChosen = application.instances.length > 0;
    step = runtimeChosen ? 1 : 0;
    const first = application.instances[0];
    runtimeResourceIds = [
      ...new Set(
        application.instances.map((instance) => instance.target_resource_id)
      )
    ];
    if (runtimeResourceIds.length === 0 && externalWorkload)
      runtimeResourceIds = [externalWorkload.resourceId];
    if (runtimeKind === 'virtual_machine') {
      const stored = String(first?.selector.process_command_line ?? '');
      processKeyword = stored.trim().split(/\s+/)[0]?.slice(0, 128) ?? '';
    } else if (runtimeKind === 'containerized') {
      containerKeyword = String(first?.selector.container_name ?? '');
    } else if (runtimeKind === 'cloud_native' && (first || externalWorkload)) {
      namespace = String(
        first?.selector.namespace ?? externalWorkload?.namespace ?? ''
      );
      void loadNamespaces(
        first?.target_resource_id ?? externalWorkload!.resourceId
      );
    }
    if (application.instances.length === 0) setUnboundCandidate(application);
    else setEditCandidate(application, externalWorkload);
  }

  function setEditCandidate(
    application: Application,
    externalWorkload: ReturnType<typeof parseExternalWorkloadIdentity>
  ) {
    const first = application.instances[0];
    const candidate: Candidate = {
      key: 'edit-application',
      identity: existingIdentity(application),
      runtime_kind: runtimeKind,
      name: application.name,
      kind:
        runtimeKind === 'cloud_native'
          ? String(
              first?.selector.workload_kind ?? externalWorkload?.kind ?? ''
            )
          : undefined,
      namespace:
        runtimeKind === 'cloud_native'
          ? String(
              first?.selector.namespace ?? externalWorkload?.namespace ?? ''
            )
          : undefined,
      replicas: application.instances.length,
      instances: application.instances.map((instance) => ({
        name: instance.name,
        target_resource_id: instance.target_resource_id,
        selector: instance.selector,
        log_binding: instance.log_binding,
        status: instance.status
      }))
    };
    candidates = [candidate];
    selectedCandidateKeys = [candidate.key];
    activeCandidateKey = candidate.key;
    candidateDrafts = {
      ...candidateDrafts,
      [candidate.key]: draftFromApplication(application)
    };
    collapsedBindingKeys = new Set(
      candidateDrafts[candidate.key].resourceBindings
        .filter((binding) => binding.resourceId)
        .map((binding) => binding.key)
    );
  }

  function draftFromApplication(application: Application): CandidateDraft {
    return {
      name: application.name,
      id: application.id,
      description: application.description,
      icon: runtimeIcon(application.runtime_kind),
      labels: formatLabels(application.labels),
      critical: application.critical,
      technicalOwnerIds: [...application.technical_owner_ids],
      operationsOwnerIds: [...application.operations_owner_ids],
      logPath: String(
        application.instances[0]?.log_binding?.path ??
          (runtimeKind === 'virtual_machine' ? '' : 'stdout')
      ),
      resourceBindings: [
        ...(application.dependencies ?? []).map((dependency) => {
          const binding = Object.fromEntries(
            Object.entries(dependency.binding ?? {}).map(([key, value]) => [
              key === 'path' && dependency.dependency_kind === 'repository'
                ? 'directory'
                : key,
              String(value)
            ])
          );
          return {
            key: randomId(),
            resourceId: dependency.target_resource_id,
            dependencyKind: dependency.dependency_kind,
            binding:
              dependency.dependency_kind === 'repository'
                ? normalizeRepositoryBinding(binding)
                : binding,
            required: dependency.required
          };
        }),
        emptyResourceBinding()
      ],
      applicationRelations: [
        ...(application.relations ?? []).map((relation) => ({
          targetApplicationId: relation.target_application_id,
          relationKind: 'depends_on' as const
        })),
        ...(topology?.nodes ?? [])
          .filter(
            (node) =>
              node.kind === 'annotation' &&
              node.metadata?.dependency_source_application_id === application.id
          )
          .map((node) => ({
            targetApplicationId: '',
            projectText: String(
              node.metadata?.project_name ??
                node.metadata?.dependency_project_name ??
                ''
            ),
            applicationText: String(
              node.metadata?.application_name ??
                node.metadata?.description ??
                node.name
            ),
            endpoint: String(node.metadata?.endpoint ?? ''),
            description: String(
              node.metadata?.application_name
                ? (node.metadata?.description ?? '')
                : ''
            ),
            relationKind: 'depends_on' as const
          }))
      ]
    };
  }

  function setUnboundCandidate(application: Application) {
    const key = 'unbound-application';
    candidates = [
      {
        key,
        identity: key,
        runtime_kind: runtimeKind,
        name: application.name,
        replicas: 0,
        instances: []
      }
    ];
    selectedCandidateKeys = [key];
    activeCandidateKey = key;
    candidateDrafts = {
      ...candidateDrafts,
      [key]: draftFromApplication(application)
    };
    collapsedBindingKeys = new Set(
      candidateDrafts[key].resourceBindings
        .filter((binding) => binding.resourceId)
        .map((binding) => binding.key)
    );
  }

  function setNewUnboundCandidate() {
    const key = 'unbound-new-application';
    candidates = [
      {
        key,
        identity: key,
        runtime_kind: runtimeKind,
        name: '未命名应用',
        replicas: 0,
        instances: []
      }
    ];
    selectedCandidateKeys = [key];
    activeCandidateKey = key;
    candidateDrafts = {
      ...candidateDrafts,
      [key]: candidateDrafts[key] ?? {
        name: '',
        id: '',
        description: '',
        icon: runtimeIcon(runtimeKind),
        labels: '',
        critical: false,
        technicalOwnerIds: [],
        operationsOwnerIds: [],
        logPath: runtimeKind === 'virtual_machine' ? '' : 'stdout',
        resourceBindings: [emptyResourceBinding()],
        applicationRelations: []
      }
    };
  }

  function clearExistingBindings() {
    if (!initialApplication) return;
    clearTimeout(workloadTimer);
    workloadRequestId++;
    namespaceRequestId++;
    discoveryRequestId++;
    loading = false;
    namespaceLoading = false;
    bindingsCleared = true;
    runtimeChosen = false;
    runtimeResourceIds = [];
    namespace = '';
    namespaceOptions = [];
    discoveredWorkloads = [];
    selectedCandidateKeys = [];
    candidates = [];
    activeCandidateKey = '';
    error = '';
    step = 0;
  }

  function toggleAllCandidates() {
    selectedCandidateKeys = allCandidatesSelected
      ? []
      : candidates.map((candidate) => candidate.key);
  }

  function refreshCandidates() {
    void discoverRuntimeCandidates();
  }

  function selectRuntime(kind: ApplicationRuntimeKind) {
    if (runtimeLocked) return;
    const changed = !runtimeChosen || kind !== runtimeKind;
    runtimeKind = kind;
    runtimeChosen = true;
    error = '';
    if (!changed) return;
    clearTimeout(workloadTimer);
    workloadRequestId++;
    namespaceRequestId++;
    loading = false;
    namespaceLoading = false;
    runtimeResourceIds = [];
    const first = resourcesForRuntime(availableResources, kind)[0];
    if (first) runtimeResourceIds = [first.id];
    processKeyword = '';
    containerKeyword = '';
    namespace = '';
    labelSelector = '';
    namespaceOptions = [];
    selectedCandidateKeys = [];
    candidates = [];
    activeCandidateKey = '';
    if (initialApplication) {
      setUnboundCandidate(initialApplication);
    } else {
      candidateDrafts = {};
    }
    if (kind === 'cloud_native' && first) void loadNamespaces(first.id);
  }

  function changeRuntimeResources(value: string | string[]) {
    const selected = Array.isArray(value) ? value : value ? [value] : [];
    if (selected.includes('__add_runtime_resource__')) {
      onRequestResourceCreate(runtimeLabel(runtimeKind) as RuntimeResourceKind);
      return;
    }
    if (runtimeKind !== 'cloud_native' && selected.length === 0) return;
    if (initialApplication && selected.length === 0) bindingsCleared = true;
    runtimeResourceIds = selected;
    if (runtimeKind === 'cloud_native') {
      const id = selected[0] ?? '';
      namespace = '';
      if (id) void loadNamespaces(id);
      else {
        clearTimeout(workloadTimer);
        workloadRequestId++;
        namespaceRequestId++;
        loading = false;
        namespaceLoading = false;
        namespaceOptions = [];
        namespace = '';
      }
    }
    error = '';
  }

  function handleResourceCreated(resource: Resource) {
    createdResources = [
      resource,
      ...createdResources.filter((item) => item.id !== resource.id)
    ];
    onResourceCreated(resource);
    if (resource.kind !== runtimeLabel(runtimeKind)) return;
    runtimeResourceIds =
      runtimeKind === 'cloud_native'
        ? [resource.id]
        : [...new Set([...runtimeResourceIds, resource.id])];
    if (runtimeKind === 'cloud_native') {
      namespace = '';
      void loadNamespaces(resource.id);
    }
  }

  async function loadNamespaces(resourceId: string) {
    const requestId = ++namespaceRequestId;
    namespaceLoading = true;
    namespaceOptions = [];
    try {
      const result = await api.kubernetesNamespaces(resourceId);
      if (requestId !== namespaceRequestId) return;
      namespaceOptions = result.items.map((item) => ({
        value: item.name,
        label: item.name
      }));
      const names = namespaceOptions.map((item) => item.value);
      if (!namespace.trim())
        namespace = names.includes('default') ? 'default' : (names[0] ?? '');
      if (namespace) queueWorkloadDiscovery();
    } catch {
      // Namespace choices are suggestions; permission failures must not block manual input.
    } finally {
      if (requestId === namespaceRequestId) namespaceLoading = false;
    }
  }

  function queueWorkloadDiscovery() {
    clearTimeout(workloadTimer);
    const requestId = ++workloadRequestId;
    const resourceId = runtimeResourceIds[0] ?? '';
    const selectedNamespace = namespace.trim();
    discoveredWorkloads = [];
    selectedCandidateKeys = [];
    if (!resourceId || !selectedNamespace) return;
    loading = true;
    error = '';
    workloadTimer = setTimeout(() => {
      void discoverKubernetesWorkloads(
        resourceId,
        selectedNamespace,
        labelSelector.trim(),
        requestId
      );
    }, 250);
  }

  async function discoverKubernetesWorkloads(
    resourceId: string,
    selectedNamespace: string,
    filters: string,
    requestId: number
  ) {
    try {
      const result = await api.applicationCandidates({
        runtime_kind: 'cloud_native',
        resource_ids: [resourceId],
        namespace: selectedNamespace,
        filters,
        ...(initialApplication && runtimeLocked
          ? { exact_identity: existingIdentity(initialApplication) }
          : {})
      });
      if (requestId !== workloadRequestId) return;
      if (result.truncated) {
        error = '工作负载数量超过读取上限，请缩小筛选范围。';
        return;
      }
      discoveredWorkloads = result.items;
      if (initialApplication && runtimeLocked) {
        const identity = existingIdentity(initialApplication);
        selectedCandidateKeys = result.items
          .filter((item) => item.identity === identity)
          .map((item) => item.key);
      } else {
        selectedCandidateKeys = result.items.map((item) => item.key);
      }
      ensureDrafts(result.items);
    } catch (cause) {
      if (requestId === workloadRequestId)
        error = cause instanceof Error ? cause.message : '工作负载读取失败。';
    } finally {
      if (requestId === workloadRequestId) loading = false;
    }
  }

  function kubernetesIdentity(
    namespaceValue: string,
    kind: string,
    name: string
  ) {
    return namespaceValue && kind && name
      ? `${namespaceValue}/${kind}/${name}`
      : '';
  }

  function existingIdentity(application: Application) {
    const instance = application.instances[0];
    if (!instance)
      return (
        parseExternalWorkloadIdentity(application.external_uid)?.identity ?? ''
      );
    if (application.runtime_kind === 'virtual_machine')
      return String(instance.selector.process_command_line ?? '');
    if (application.runtime_kind === 'containerized')
      return String(instance.selector.container_name ?? '');
    return kubernetesIdentity(
      String(instance.selector.namespace ?? ''),
      String(instance.selector.workload_kind ?? ''),
      String(instance.selector.workload_name ?? '')
    );
  }

  function parseExternalWorkloadIdentity(value = '') {
    const separator = value.indexOf(':');
    if (separator <= 0) return null;
    const resourceId = value.slice(0, separator).trim();
    const identity = value.slice(separator + 1).trim();
    const [namespaceValue, kind, name] = identity.split('/');
    if (!resourceId || !namespaceValue || !kind || !name) return null;
    return { resourceId, identity, namespace: namespaceValue, kind };
  }

  function ensureDrafts(items: Candidate[]) {
    const next = { ...candidateDrafts };
    items.forEach((candidate) => {
      if (next[candidate.key]) return;
      if (
        initialApplication &&
        (candidate.identity === existingIdentity(initialApplication) ||
          items.length === 1)
      ) {
        next[candidate.key] = draftFromApplication(initialApplication);
      } else {
        next[candidate.key] = {
          name: candidate.name,
          id: slugify(candidate.name),
          description: '',
          icon: runtimeIcon(runtimeKind),
          labels: '',
          critical: false,
          technicalOwnerIds: [],
          operationsOwnerIds: [],
          logPath: runtimeKind === 'virtual_machine' ? '' : 'stdout',
          resourceBindings: [emptyResourceBinding()],
          applicationRelations: []
        };
      }
    });
    candidateDrafts = next;
  }

  function updateDraft<K extends keyof CandidateDraft>(
    key: string,
    field: K,
    value: CandidateDraft[K]
  ) {
    const current = candidateDrafts[key];
    if (current)
      candidateDrafts = {
        ...candidateDrafts,
        [key]: { ...current, [field]: value }
      };
  }

  function bindingFields(
    kind: string,
    resource: Resource
  ): Array<{ key: string; label: string; placeholder: string }> {
    if (kind === 'database')
      return databaseBindingFields(
        resource.kind,
        String(resource.config?.mode ?? '')
      );
    if (kind === 'messaging')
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
    if (kind === 'configuration')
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
    if (kind === 'registry')
      return [
        {
          key: 'namespace',
          label: '命名空间（可选）',
          placeholder: '例如 production'
        }
      ];
    if (kind === 'cache')
      return [
        { key: 'database', label: '数据库编号', placeholder: '例如 0' },
        {
          key: 'key_prefix',
          label: 'Key 前缀（可选）',
          placeholder: '例如 orders:'
        }
      ];
    if (kind === 'storage')
      return [
        { key: 'bucket', label: 'Bucket', placeholder: '例如 production' },
        {
          key: 'prefix',
          label: '对象前缀（可选）',
          placeholder: '例如 orders/'
        }
      ];
    if (kind === 'repository')
      return [
        {
          key: 'directory',
          label: '关联目录（可选）',
          placeholder: '例如 services/orders'
        },
        {
          key: 'branch',
          label: '分支（可选）',
          placeholder: '例如 main'
        },
        {
          key: 'commit_id',
          label: 'Commit ID（可选）',
          placeholder: '输入完整或缩写的 commit ID'
        }
      ];
    if (kind === 'observability')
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
        label: '对象标识（可选）',
        placeholder: '填写资源内的具体对象'
      }
    ];
  }

  function dependencyKindForResource(resource: Resource | undefined) {
    if (!resource) return 'other';
    if (['PostgreSQL', 'MySQL', 'Oracle', 'OceanBase'].includes(resource.kind))
      return 'database';
    if (['Kafka', 'RocketMQ', 'RabbitMQ'].includes(resource.kind))
      return 'messaging';
    if (resource.kind === 'Redis') return 'cache';
    if (resource.kind === 'Nacos') return 'configuration';
    if (resource.kind === 'Repository') return 'repository';
    if (resource.kind === 'MinIO') return 'storage';
    if (
      [
        'Prometheus',
        'Loki',
        'Tempo',
        'Jaeger',
        'Skywalking',
        'Alertmanager'
      ].includes(resource.kind)
    )
      return 'observability';
    return 'other';
  }

  function resourceScopeType(
    scopeId: string
  ): 'platform' | 'team' | 'project' | 'scope' {
    const type = resourceScopeTypes[scopeId];
    return type === 'platform' || type === 'team' || type === 'project'
      ? type
      : 'scope';
  }

  function resourceScopeLabel(scopeId: string) {
    const type = resourceScopeTypes[scopeId];
    if (type === 'platform') return '平台';
    if (type === 'team') return '团队';
    if (type === 'project') return '项目';
    return '其他范围';
  }

  function updateBinding(
    key: string,
    bindingKey: string,
    field: string,
    value: string
  ) {
    const draft = candidateDrafts[key];
    if (!draft) return;
    updateDraft(
      key,
      'resourceBindings',
      draft.resourceBindings.map((item) =>
        item.key === bindingKey
          ? { ...item, binding: { ...item.binding, [field]: value } }
          : item
      )
    );
  }

  function removeResourceBinding(key: string, bindingKey: string) {
    const draft = candidateDrafts[key];
    if (draft) {
      const remaining = draft.resourceBindings.filter(
        (item) => item.key !== bindingKey
      );
      updateDraft(
        key,
        'resourceBindings',
        remaining.some((item) => !item.resourceId)
          ? remaining
          : [...remaining, emptyResourceBinding()]
      );
    }
    collapsedBindingKeys.delete(bindingKey);
    collapsedBindingKeys = new Set(collapsedBindingKeys);
  }

  function selectResourceBinding(
    key: string,
    bindingKey: string,
    resourceId: string
  ) {
    const draft = candidateDrafts[key];
    const resource = availableResources.find((item) => item.id === resourceId);
    if (!draft || !resource) return;
    const next = draft.resourceBindings.map((item) =>
      item.key === bindingKey
        ? {
            ...item,
            resourceId,
            dependencyKind: dependencyKindForResource(resource),
            binding: {}
          }
        : item
    );
    const nextBindings = next.some((item) => !item.resourceId)
      ? next
      : [...next, emptyResourceBinding()];
    updateDraft(key, 'resourceBindings', nextBindings);
    collapsedBindingKeys = new Set(
      nextBindings
        .filter((item) => item.key !== bindingKey)
        .map((item) => item.key)
    );
  }

  function toggleResourceBinding(bindingKey: string) {
    if (collapsedBindingKeys.has(bindingKey)) {
      collapsedBindingKeys = new Set(
        candidateDrafts[activeCandidateKey]?.resourceBindings
          .map((item) => item.key)
          .filter((key) => key !== bindingKey) ?? []
      );
    } else {
      collapsedBindingKeys = new Set([...collapsedBindingKeys, bindingKey]);
    }
  }

  function addApplicationDependency(key: string) {
    const draft = candidateDrafts[key];
    if (!draft) return;
    updateDraft(key, 'applicationRelations', [
      ...draft.applicationRelations,
      { targetApplicationId: '', relationKind: 'depends_on' }
    ]);
  }

  function updateApplicationDependency(
    key: string,
    index: number,
    field: 'project' | 'application' | 'endpoint' | 'description',
    value: string
  ) {
    const draft = candidateDrafts[key];
    if (!draft) return;
    updateDraft(
      key,
      'applicationRelations',
      draft.applicationRelations.map((item, itemIndex) =>
        itemIndex === index
          ? field === 'endpoint' || field === 'description'
            ? { ...item, [field]: value }
            : field === 'project'
              ? {
                  ...item,
                  projectId: projects.some((project) => project.id === value)
                    ? value
                    : '',
                  projectText: projects.some((project) => project.id === value)
                    ? ''
                    : value,
                  targetApplicationId: '',
                  applicationText: ''
                }
              : {
                  ...item,
                  targetApplicationId: applicationCatalog.some(
                    (application) => application.id === value
                  )
                    ? value
                    : '',
                  applicationText: applicationCatalog.some(
                    (application) => application.id === value
                  )
                    ? ''
                    : value
                }
          : item
      )
    );
  }

  function dependencyProjectId(dependency: ApplicationRelationDraft) {
    return (
      dependency.projectId ??
      applicationCatalog.find(
        (item) => item.id === dependency.targetApplicationId
      )?.project_id ??
      ''
    );
  }

  function removeApplicationDependency(key: string, index: number) {
    const draft = candidateDrafts[key];
    if (!draft) return;
    updateDraft(
      key,
      'applicationRelations',
      draft.applicationRelations.filter((_, itemIndex) => itemIndex !== index)
    );
  }

  function toggleCandidate(key: string) {
    const selected = new Set(selectedCandidateKeys);
    if (selected.has(key)) selected.delete(key);
    else selected.add(key);
    selectedCandidateKeys = [...selected];
  }

  function removeSelectedCandidates() {
    const removed = new Set(selectedCandidateKeys);
    candidates = candidates.filter((candidate) => !removed.has(candidate.key));
    selectedCandidateKeys = [];
    if (!candidates.some((candidate) => candidate.key === activeCandidateKey)) {
      activeCandidateKey = candidates[0]?.key ?? '';
    }
  }

  function selectCandidate(key: string) {
    if (
      initialApplication &&
      activeCandidateKey &&
      key !== activeCandidateKey
    ) {
      const current = candidateDrafts[activeCandidateKey];
      const next = candidateDrafts[key];
      if (current && next)
        candidateDrafts = {
          ...candidateDrafts,
          [key]: {
            ...next,
            ...current,
            name: preserveConfiguredValue(current.name, next.name),
            id: preserveConfiguredValue(current.id, next.id),
            logPath: preserveConfiguredValue(current.logPath, next.logPath)
          }
        };
    }
    activeCandidateKey = key;
    collapsedBindingKeys = new Set(
      (candidateDrafts[key]?.resourceBindings ?? [])
        .filter((binding) => binding.resourceId)
        .map((binding) => binding.key)
    );
  }

  function resourceNamesForCandidate(candidate: Candidate) {
    const names = [
      ...new Set(
        candidate.instances
          .map(
            (instance) =>
              availableResources.find(
                (resource) => resource.id === instance.target_resource_id
              )?.name || instance.target_resource_id
          )
          .filter(Boolean)
      )
    ];
    return names.join('、') || '未绑定资源';
  }

  function candidateLocator(candidate: Candidate) {
    const selector = candidate.instances[0]?.selector ?? {};
    if (runtimeKind === 'virtual_machine')
      return String(selector.process_command_line ?? candidate.identity ?? '—');
    if (runtimeKind === 'containerized')
      return String(selector.container_name ?? candidate.identity ?? '—');
    return String(
      selector.workload_name ?? candidate.identity?.split('/').at(-1) ?? '—'
    );
  }

  function candidateArtifact(candidate: Candidate) {
    return runtimeKind === 'virtual_machine' &&
      candidate.name.toLowerCase() === 'java'
      ? javaArtifactFromCommandLine(candidate.detail ?? '')
      : '';
  }

  async function continueFromRuntimeStep() {
    submitAttempted = true;
    error = '';
    if (!runtimeChosen) {
      error = '请先选择运行时类型。';
      return;
    }
    if (runtimeResourceIds.length === 0) {
      if (initialApplication) setUnboundCandidate(initialApplication);
      else setNewUnboundCandidate();
      step = 1;
      return;
    }
    if (
      runtimeKind === 'virtual_machine' &&
      !runtimeLocked &&
      !processKeyword.trim()
    ) {
      error = '请填写 Host 进程初筛关键字。';
      return;
    }
    if (runtimeKind === 'cloud_native') {
      if (!namespace.trim()) {
        error = '请选择 Kubernetes 命名空间。';
        return;
      }
      if (loading) {
        error = '正在读取 Kubernetes 工作负载，请稍候。';
        return;
      }
    }

    // Kubernetes workload discovery already applied the namespace and label
    // filters. Keep only the workloads the user selected instead of querying
    // the full list again and silently replacing that selection.
    if (runtimeKind === 'cloud_native') {
      const selected = discoveredWorkloads.filter(
        (candidate) =>
          selectedCandidateKeys.includes(candidate.key) ||
          (runtimeLocked &&
            candidate.identity === existingIdentity(initialApplication!))
      );
      candidates = selected;
      ensureDrafts(candidates);
      if (candidates.length === 0) {
        if (initialApplication && runtimeLocked) {
          error = '当前筛选条件没有找到已绑定的工作负载。';
          return;
        }
        if (initialApplication) setUnboundCandidate(initialApplication);
        else setNewUnboundCandidate();
      }
      activeCandidateKey = chooseActiveCandidate(candidates);
      step = 1;
      return;
    }

    await discoverRuntimeCandidates();
    if (error) return;
    activeCandidateKey = chooseActiveCandidate(candidates);
    step = 1;
  }

  async function discoverRuntimeCandidates() {
    const requestId = ++discoveryRequestId;
    loading = true;
    candidates = [];
    activeCandidateKey = '';
    try {
      const body = {
        runtime_kind: runtimeKind,
        resource_ids: runtimeResourceIds,
        keyword:
          runtimeKind === 'virtual_machine'
            ? processKeyword.trim()
            : containerKeyword.trim(),
        ...(runtimeKind === 'cloud_native'
          ? { namespace: namespace.trim(), filters: labelSelector.trim() }
          : {}),
        ...(initialApplication && runtimeLocked
          ? { exact_identity: existingIdentity(initialApplication) }
          : {})
      };
      const result = await api.applicationCandidates(body);
      if (requestId !== discoveryRequestId) return;
      if (result.truncated) {
        error = '匹配结果过多，无法保证完整筛选；请缩小初筛条件后重试。';
        return;
      }
      candidates = result.items;
      selectedCandidateKeys = candidates.map((candidate) => candidate.key);
      ensureDrafts(candidates);
      if (candidates.length === 0) {
        if (initialApplication && runtimeLocked)
          error = '当前筛选条件没有找到已绑定的运行目标。';
        else if (initialApplication) setUnboundCandidate(initialApplication);
        else setNewUnboundCandidate();
      }
    } catch (cause) {
      if (requestId === discoveryRequestId)
        error = cause instanceof Error ? cause.message : '应用候选读取失败。';
    } finally {
      if (requestId === discoveryRequestId) loading = false;
    }
  }

  function chooseActiveCandidate(items: Candidate[]) {
    if (initialApplication) {
      const match = items.find(
        (item) => item.identity === existingIdentity(initialApplication!)
      );
      if (match) return match.key;
      if (items.length === 1) return items[0].key;
    }
    return items[0]?.key ?? '';
  }

  function runtimeCandidateDraft(candidate: Candidate): ApplicationDraft {
    const draft = candidateDrafts[candidate.key];
    const instances: ApplicationInstanceDraft[] = candidate.instances.map(
      (instance, index) => ({
        id: randomId(),
        name: instance.name || `instance-${index + 1}`,
        targetResourceId: instance.target_resource_id,
        selector: instance.selector,
        logBinding: {
          ...(instance.log_binding ?? {}),
          ...(draft.logPath.trim() ? { path: draft.logPath.trim() } : {})
        },
        ...(instance.status ? { status: instance.status } : {})
      })
    );
    if (initialApplication) {
      for (const instance of instances) {
        const prior = initialApplication.instances.find(
          (item) =>
            item.target_resource_id === instance.targetResourceId &&
            Object.keys(instance.selector).every(
              (key) =>
                String(item.selector[key] ?? '') ===
                String(instance.selector[key] ?? '')
            )
        );
        if (prior?.status) instance.status = prior.status;
        if (prior?.log_binding) {
          instance.logBinding = {
            ...prior.log_binding,
            ...(draft.logPath.trim() ? { path: draft.logPath.trim() } : {})
          };
        }
      }
    }
    return {
      name: draft.name.trim(),
      id: draft.id.trim(),
      description: draft.description.trim(),
      icon: runtimeIcon(runtimeKind),
      labels: parseLabels(draft.labels),
      runtimeKind,
      externalUid:
        runtimeKind === 'cloud_native' && candidate.kind
          ? `${runtimeResourceIds[0]}:${candidate.identity}`
          : '',
      critical: draft.critical,
      technicalOwnerIds: draft.technicalOwnerIds,
      operationsOwnerIds: draft.operationsOwnerIds,
      dependencies: draft.resourceBindings
        .filter((binding) => binding.resourceId)
        .map((binding) => ({
          dependency_kind: binding.dependencyKind,
          target_resource_id: binding.resourceId,
          binding: binding.binding,
          required: binding.required
        })),
      relations: draft.applicationRelations
        .filter((relation) => Boolean(relation.targetApplicationId))
        .map((relation) => ({
          target_application_id: relation.targetApplicationId,
          relation_kind: relation.relationKind,
          status: 'active'
        })),
      externalDependencies: draft.applicationRelations
        .filter(
          (relation) =>
            !relation.targetApplicationId &&
            Boolean(
              relation.projectText?.trim() || relation.applicationText?.trim()
            )
        )
        .map((relation) => ({
          projectName:
            relation.projectText?.trim() ||
            projects.find((project) => project.id === relation.projectId)
              ?.name ||
            '',
          applicationName: relation.applicationText?.trim() || '',
          endpoint: relation.endpoint?.trim() || '',
          description: relation.description?.trim() || ''
        })),
      instances
    };
  }

  function validateDrafts() {
    const selected = initialApplication
      ? candidates.filter((candidate) => candidate.key === activeCandidateKey)
      : candidates.filter((candidate) =>
          selectedCandidateKeys.includes(candidate.key)
        );
    if (selected.length === 0) return '没有可保存的应用候选。';
    if (
      selected.some(
        (candidate) =>
          !candidateDrafts[candidate.key]?.name.trim() ||
          !candidateDrafts[candidate.key]?.id.trim()
      )
    )
      return '请填写应用名称和应用 ID。';
    if (selected.some((candidate) => conflictCandidateKeys.has(candidate.key)))
      return '请处理左侧标记为“标识冲突”的应用。';
    return '';
  }

  async function save() {
    submitAttempted = true;
    error = validateDrafts();
    if (error) return;
    saving = true;
    try {
      if (initialApplication) {
        const candidate = candidates.find(
          (item) => item.key === activeCandidateKey
        );
        if (!candidate) throw new Error('没有找到可编辑的应用候选。');
        await onUpdate(initialApplication, runtimeCandidateDraft(candidate));
      } else {
        const selected = candidates.filter((candidate) =>
          selectedCandidateKeys.includes(candidate.key)
        );
        await onSave(selected.map(runtimeCandidateDraft));
      }
    } catch (cause) {
      if (
        cause instanceof Error &&
        /application identity already exists|应用标识.*(冲突|重复|存在)/i.test(
          cause.message
        )
      ) {
        try {
          await refreshProjectApplications();
        } catch {
          // The existing list still marks conflicts already known to the page.
        }
      }
      error =
        cause instanceof Error
          ? cause.message
          : '保存应用失败，请检查表单内容。';
    } finally {
      saving = false;
    }
  }
</script>

<ModalDialog
  dialogClass="project-dialog application-wizard-dialog"
  size="wide"
  coverage="page"
  overflowMode="expand"
  title={initialApplication ? '编辑应用' : '新增应用'}
  description={initialApplication
    ? '调整应用配置与运行实例。'
    : '选择运行时并批量配置匹配到的应用。'}
  confirmLabel={step === 0 ? '下一步' : initialApplication ? '保存' : '创建'}
  busyLabel={initialApplication ? '保存中…' : '创建中…'}
  busy={saving || loading}
  message={error}
  {onCancel}
  onConfirm={step === 0 ? continueFromRuntimeStep : save}
>
  <nav class="application-steps" aria-label="新增应用步骤">
    <button
      class:active={step === 0}
      class:done={step > 0}
      type="button"
      on:click={() => (step = 0)}><span>1</span>运行时类型</button
    >
    <button
      class:active={step === 1}
      type="button"
      disabled={!runtimeChosen}
      on:click={() => runtimeChosen && (step = 1)}
      ><span>2</span>应用与实例</button
    >
  </nav>

  <div class="project-dialog-content">
    {#if step === 0}
      <div class="runtime-choice-grid">
        {#each runtimeChoices as option}
          <button
            class:selected={runtimeChosen && runtimeKind === option.kind}
            class:locked={runtimeLocked}
            type="button"
            disabled={runtimeLocked}
            on:click={() => selectRuntime(option.kind)}
          >
            <span class="project-runtime-icon"
              ><ResourceBrandIcon
                resource={{ kind: option.label }}
                size={26}
              /></span
            >
            <strong
              >{option.label}<small class="runtime-choice-kind"
                >{option.subtitle}</small
              ></strong
            >
            <small>{option.description}</small>
          </button>
        {/each}
      </div>

      {#if runtimeChosen}
        <div
          class:cloud-native-runtime-fields={runtimeKind === 'cloud_native'}
          class="runtime-binding-fields"
        >
          <div class="runtime-binding-fields-grid">
            {#if runtimeKind !== 'cloud_native'}
              <FormField label="运行资源" required>
                <DropdownSelect
                  value={runtimeResourceIds}
                  options={runtimeResourceOptions}
                  multiple
                  taggedSelection
                  searchable
                  placeholder={`选择 ${runtimeLabel(runtimeKind)} 资源`}
                  ariaLabel="运行资源"
                  invalid={submitAttempted && runtimeResourceIds.length === 0}
                  invalidMode="bubble"
                  invalidMessage="请至少选择一个运行资源"
                  on:change={(event) => changeRuntimeResources(event.detail)}
                />
              </FormField>
              {#if runtimeKind === 'virtual_machine'}
                <FormField label="初筛关键字" required>
                  <TextInput
                    bind:value={processKeyword}
                    placeholder="多个关键字以逗号分隔，如：java,pay.jar"
                    invalid={submitAttempted && !processKeyword.trim()}
                    invalidMode="bubble"
                    invalidMessage="请填写 Host 进程初筛关键字"
                  />
                </FormField>
              {:else}
                <FormField label="初筛关键字"
                  ><TextInput
                    bind:value={containerKeyword}
                    placeholder="可选，如：payments-api"
                  /></FormField
                >
              {/if}
            {:else}
              <div class="kubernetes-runtime-half">
                <FormField label="运行资源" required>
                  <DropdownSelect
                    value={runtimeResourceIds[0] ?? ''}
                    options={runtimeResourceOptions}
                    searchable
                    disabled={runtimeLocked}
                    placeholder="选择 Kubernetes 资源"
                    ariaLabel="Kubernetes 运行资源"
                    invalid={submitAttempted && runtimeResourceIds.length !== 1}
                    invalidMode="bubble"
                    invalidMessage="请选择一个 Kubernetes 运行资源"
                    on:change={(event) =>
                      changeRuntimeResources(String(event.detail))}
                  />
                </FormField>
                <FormField
                  label="命名空间"
                  required
                  invalid={submitAttempted && !namespace}
                  invalidMessage="请选择 Kubernetes 命名空间"
                >
                  <Combobox
                    value={namespace}
                    options={namespaceOptions}
                    disabled={!runtimeResourceIds[0] || runtimeLocked}
                    placeholder={namespaceLoading
                      ? '读取选项中，也可手动输入'
                      : '输入或选择命名空间'}
                    ariaLabel="Kubernetes 命名空间"
                    on:change={(event) => {
                      namespace = String(event.detail);
                      queueWorkloadDiscovery();
                    }}
                  />
                </FormField>
              </div>
              <div
                class="kubernetes-runtime-half kubernetes-runtime-filter-half"
              >
                <FormField label="标签选择器">
                  <TextInput
                    bind:value={labelSelector}
                    disabled={runtimeLocked}
                    placeholder="可选，如：app.kubernetes.io/part-of=payments"
                    on:value={queueWorkloadDiscovery}
                  />
                </FormField>
                <button
                  class="runtime-continue-button"
                  type="button"
                  aria-label="进入应用与实例配置"
                  data-tooltip="进入应用与实例配置"
                  on:click={continueFromRuntimeStep}
                  ><ArrowRight size={18} /></button
                >
              </div>
            {/if}
          </div>
          {#if runtimeKind !== 'cloud_native'}<button
              class="runtime-continue-button"
              type="button"
              aria-label="进入应用与实例配置"
              data-tooltip="进入应用与实例配置"
              on:click={continueFromRuntimeStep}
              ><ArrowRight size={18} /></button
            >{/if}
        </div>
      {/if}
    {:else if step === 1}
      {#if loading}<div
          class="kubernetes-discovery-status application-discovery-status"
        >
          正在读取运行目标…
        </div>{/if}
      <div class="kubernetes-batch-layout">
        <aside class="application-candidate-pane" aria-label="应用列表">
          <div class="application-candidate-pane-heading">
            <div class="application-candidate-pane-title">
              <strong>应用</strong><small>{candidates.length} 个应用</small>
            </div>
            <SearchInput
              className="application-candidate-search"
              bind:value={candidateSearch}
              width="100%"
              height="36px"
              placeholder="搜索应用"
              ariaLabel="搜索应用"
            />
            <div class="application-candidate-pane-actions">
              <button
                class="icon-button"
                type="button"
                data-tooltip={allCandidatesSelected ? '清空选择' : '全选应用'}
                aria-label={allCandidatesSelected ? '清空选择' : '全选应用'}
                on:click={toggleAllCandidates}
                ><svelte:component
                  this={allCandidatesSelected ? ListX : ListChecks}
                  size={15}
                /></button
              >
              <button
                class="icon-button danger-action"
                type="button"
                data-tooltip="删除所选应用"
                aria-label="删除所选应用"
                disabled={!selectedCandidateKeys.length ||
                  Boolean(initialApplication)}
                on:click={removeSelectedCandidates}><Trash2 size={15} /></button
              >
              <button
                class="icon-button"
                type="button"
                data-tooltip="刷新应用列表"
                aria-label="刷新应用列表"
                disabled={loading}
                on:click={refreshCandidates}
                ><RefreshCw size={15} class={loading ? 'spin' : ''} /></button
              >
            </div>
          </div>
          <div class="application-candidate-list">
            {#each normalizedCandidateSearch ? visibleCandidates : candidates as candidate}
              <button
                class="application-candidate"
                class:active={activeCandidateKey === candidate.key}
                class:conflict={conflictCandidateKeys.has(candidate.key)}
                type="button"
                on:click={() => selectCandidate(candidate.key)}
              >
                {#if !initialApplication}
                  <input
                    class="application-candidate-check"
                    type="checkbox"
                    checked={selectedCandidateKeys.includes(candidate.key)}
                    aria-label={`选择 ${candidate.name}`}
                    on:click|stopPropagation
                    on:change={() => toggleCandidate(candidate.key)}
                  />
                {/if}
                <ApplicationRuntimeIcon
                  runtimeKind={candidate.runtime_kind || runtimeKind}
                  size={17}
                  className="project-application-node-icon"
                />
                <span
                  ><span class="application-candidate-name"
                    ><strong>{candidate.name}</strong
                    >{#if candidateArtifact(candidate)}<small
                        class="application-candidate-artifact"
                        >{candidateArtifact(candidate)}</small
                      >{/if}{#if conflictCandidateKeys.has(candidate.key)}<em
                        >标识冲突</em
                      >{/if}</span
                  ><small
                    ><span class="application-runtime-icon"
                      ><ResourceBrandIcon
                        resource={{ kind: runtimeLabel(runtimeKind) }}
                        size={12}
                      /></span
                    >{resourceNamesForCandidate(candidate)} · {candidate.replicas}
                    个实例</small
                  ></span
                >
              </button>
            {/each}
            {#if (normalizedCandidateSearch ? visibleCandidates : candidates).length === 0}<div
                class="application-candidate-empty"
              >
                <Search size={15} />没有匹配的应用
              </div>{/if}
          </div>
          {#if initialApplication && !bindingsCleared}
            <button
              class="text-button application-clear-bindings"
              type="button"
              on:click={clearExistingBindings}>清除所有实例绑定</button
            >
          {/if}
        </aside>
        <section class="kubernetes-application-pane" aria-label="应用配置">
          {#if activeCandidate && activeDraft}
            <div class="kubernetes-application-heading">
              <ApplicationRuntimeIcon {runtimeKind} size={20} />
              <div>
                <h3>{activeDraft.name || activeCandidate.name}</h3>
                <p>
                  <span class="application-runtime-icon"
                    ><ResourceBrandIcon
                      resource={{ kind: runtimeLabel(runtimeKind) }}
                      size={12}
                    /></span
                  >{runtimeLabel(runtimeKind)} · {activeCandidate.replicas} 个实例
                  <span
                    class="application-candidate-locator"
                    data-tooltip={candidateLocator(activeCandidate)}
                    >{candidateLocator(activeCandidate)}</span
                  >
                </p>
              </div>
              <span class="kubernetes-inclusion-state included"
                >{initialApplication ? '编辑中' : '待新增'}</span
              >
            </div>
            <Tabs
              className="application-config-tabs"
              items={[
                { value: 'basic', label: '基础信息' },
                { value: 'bindings', label: '资源关联' },
                { value: 'applications', label: '应用依赖' }
              ]}
              value={applicationTab}
              onChange={(value) =>
                (applicationTab = value as
                  'basic' | 'bindings' | 'applications')}
              ariaLabel="应用配置分区"
            />
            {#if applicationTab === 'basic'}<div
                class="application-config-panel application-form-grid"
              >
                <div class="application-identity-row">
                  <div class="application-identity-half">
                    <FormField label="应用 ID" required
                      ><TextInput
                        value={activeDraft.id}
                        placeholder="payments-api"
                        invalid={submitAttempted && !activeDraft.id.trim()}
                        invalidMode="bubble"
                        invalidMessage="请填写应用标识"
                        on:value={(event) =>
                          updateDraft(
                            activeCandidate.key,
                            'id',
                            String(event.detail)
                          )}
                      /></FormField
                    >
                    <FormField
                      label="应用名称"
                      required
                      className="application-name-field"
                      ><TextInput
                        value={activeDraft.name}
                        placeholder="支付 API"
                        invalid={submitAttempted && !activeDraft.name.trim()}
                        invalidMode="bubble"
                        invalidMessage="请填写应用名称"
                        on:value={(event) =>
                          updateDraft(
                            activeCandidate.key,
                            'name',
                            String(event.detail)
                          )}
                      /></FormField
                    >
                  </div>
                  <div
                    class="application-identity-half application-labels-half"
                  >
                    <FormField label="应用标签" asLabel={false}
                      ><TextInput
                        value={activeDraft.labels}
                        tagged
                        placeholder="填写 key=value，按回车确认"
                        autocomplete="off"
                        on:value={(event) =>
                          updateDraft(
                            activeCandidate.key,
                            'labels',
                            String(event.detail)
                          )}
                      /></FormField
                    >
                    <div class="critical-radio-field">
                      <span class="form-field-label">关键</span>
                      <div class="critical-radio-group">
                        <button
                          class="critical-radio-toggle"
                          type="button"
                          role="radio"
                          aria-label="关键"
                          aria-checked={activeDraft.critical}
                          class:checked={activeDraft.critical}
                          on:click={() =>
                            updateDraft(
                              activeCandidate.key,
                              'critical',
                              !activeDraft.critical
                            )}
                        ></button>
                      </div>
                    </div>
                  </div>
                </div>
                <div class="owner-fields-row">
                  <FormField label="技术负责人" asLabel={false}
                    ><DropdownSelect
                      options={ownerOptions}
                      value={activeDraft.technicalOwnerIds}
                      multiple
                      taggedSelection
                      reorderableSelection
                      searchable
                      placeholder="选择负责人(主备排序)"
                      ariaLabel="选择技术负责人"
                      on:change={(event) =>
                        updateDraft(
                          activeCandidate.key,
                          'technicalOwnerIds',
                          Array.isArray(event.detail) ? event.detail : []
                        )}
                    /></FormField
                  >
                  <FormField label="运维负责人" asLabel={false}
                    ><DropdownSelect
                      options={ownerOptions}
                      value={activeDraft.operationsOwnerIds}
                      multiple
                      taggedSelection
                      reorderableSelection
                      searchable
                      placeholder="选择负责人(主备排序)"
                      ariaLabel="选择运维负责人"
                      on:change={(event) =>
                        updateDraft(
                          activeCandidate.key,
                          'operationsOwnerIds',
                          Array.isArray(event.detail) ? event.detail : []
                        )}
                    /></FormField
                  >
                </div>
                <FormField label="应用日志路径" className="full-field"
                  ><TextInput
                    value={activeDraft.logPath}
                    placeholder={runtimeKind === 'virtual_machine'
                      ? 'Host 日志路径（可选）'
                      : 'stdout'}
                    on:value={(event) =>
                      updateDraft(
                        activeCandidate.key,
                        'logPath',
                        String(event.detail)
                      )}
                  /></FormField
                >
                <FormField label="实例端点" className="full-field">
                  {#if initialApplication}<ApplicationEndpoints
                      instances={initialApplication.instances}
                    />
                  {:else}<span>保存后按实例自动获取</span>{/if}
                </FormField>
                <FormField label="应用描述" className="full-field"
                  ><TextArea
                    value={activeDraft.description}
                    rows={2}
                    placeholder="应用职责和运行边界"
                    on:input={(event) =>
                      updateDraft(
                        activeCandidate.key,
                        'description',
                        (event.currentTarget as HTMLTextAreaElement).value
                      )}
                  /></FormField
                >
              </div>{:else if applicationTab === 'bindings'}
              <div
                class="application-config-panel application-relations-panel application-bindings-panel"
              >
                <p>
                  自定义添加具体资源，并填写应用实际使用的库、Topic、命名空间或其他对象。
                </p>
                <div class="application-binding-list">
                  {#each activeDraft.resourceBindings as binding (binding.key)}
                    {@const resource = availableResources.find(
                      (item) => item.id === binding.resourceId
                    )}
                    <div class="application-binding-detail">
                      <div
                        class="application-binding-detail-heading"
                        role="button"
                        tabindex="0"
                        aria-expanded={!collapsedBindingKeys.has(binding.key)}
                        on:click={() => toggleResourceBinding(binding.key)}
                        on:keydown={(event) => {
                          if (event.key === 'Enter' || event.key === ' ') {
                            event.preventDefault();
                            toggleResourceBinding(binding.key);
                          }
                        }}
                      >
                        <span class="application-binding-heading-main">
                          <ResourceBindingPicker
                            resources={availableResources.filter(
                              (item) =>
                                item.id === binding.resourceId ||
                                !activeDraft.resourceBindings.some(
                                  (other) =>
                                    other.key !== binding.key &&
                                    other.resourceId === item.id
                                )
                            )}
                            {resourceScopeTypes}
                            selectedResourceId={binding.resourceId}
                            onSelect={(resourceId) =>
                              selectResourceBinding(
                                activeCandidate.key,
                                binding.key,
                                resourceId
                              )}
                          />
                          {#if resource}
                            {@const tag =
                              resourceCatalogTagsFor(resource)[0] ?? '资源'}
                            {@const tagClass = resourceCatalogTagClass(tag)}
                            <strong>{resource.name}</strong>
                            <span
                              class={`resource-catalog-tag resource-catalog-tag-${tagClass}`}
                              >{tag}</span
                            >
                          {:else}
                            <strong class="application-binding-unselected"
                              >选择资源</strong
                            >
                          {/if}
                        </span>
                        <span class="application-binding-heading-meta">
                          {#if resource}
                            <small
                              >{resource.kind} · {resourceFormFor(
                                resource
                              )}</small
                            >
                            <ScopeLevelBadge
                              className="resource-binding-level-badge"
                              type={resourceScopeType(resource.scope_id)}
                              label={resourceScopeLabel(resource.scope_id)}
                            />
                          {/if}
                          <button
                            class="icon-button"
                            type="button"
                            aria-label="移除资源关联"
                            data-tooltip="移除资源关联"
                            on:click|stopPropagation={() =>
                              removeResourceBinding(
                                activeCandidate.key,
                                binding.key
                              )}><X size={14} /></button
                          >
                          <ChevronDown
                            class={`application-binding-collapse-icon${collapsedBindingKeys.has(binding.key) ? ' collapsed' : ''}`}
                            size={15}
                          />
                        </span>
                      </div>
                      {#if !collapsedBindingKeys.has(binding.key)}
                        {#if resource}
                          <div class="application-binding-fields">
                            {#each bindingFields(binding.dependencyKind, resource) as field}
                              <FormField label={field.label}
                                ><TextInput
                                  value={binding.binding[field.key] ?? ''}
                                  placeholder={field.placeholder}
                                  on:value={(event) =>
                                    updateBinding(
                                      activeCandidate.key,
                                      binding.key,
                                      field.key,
                                      String(event.detail)
                                    )}
                                /></FormField
                              >
                            {/each}
                          </div>
                        {:else}
                          <div class="application-binding-empty-state">
                            点击左上角图标选择资源
                          </div>
                        {/if}
                      {/if}
                    </div>
                  {:else}
                    <div class="application-binding-list-empty">
                      尚未添加资源关联
                    </div>
                  {/each}
                </div>
              </div>
            {:else}
              <div
                class="application-config-panel application-relations-panel application-relations-config"
              >
                <p>配置当前应用依赖的应用。每条依赖可跨项目选择。</p>
                <div class="application-dependency-table">
                  <ReadonlyTable
                    columns={applicationDependencyColumns}
                    rows={activeDraft.applicationRelations.map(
                      (dependency, index) => ({
                        ...dependency,
                        index,
                        projectId: dependencyProjectId(dependency)
                      })
                    )}
                    emptyText="尚未配置应用依赖"
                  >
                    <svelte:fragment slot="cell" let:row let:column>
                      {#if column.key === 'project'}
                        <Combobox
                          options={applicationProjectOptions}
                          value={row.projectId || row.projectText || ''}
                          allowEmpty
                          placeholder="选择或输入项目（可留空）"
                          ariaLabel="依赖项目"
                          on:change={(event) =>
                            updateApplicationDependency(
                              activeCandidate.key,
                              row.index,
                              'project',
                              String(event.detail)
                            )}
                        />
                      {:else if column.key === 'application'}
                        <Combobox
                          options={applicationCatalog
                            .filter(
                              (item) =>
                                item.id !== initialApplication?.id &&
                                (!row.projectId ||
                                  item.project_id === row.projectId)
                            )
                            .map((item) => ({
                              value: item.id,
                              label: item.name,
                              description: item.project_name || item.id,
                              iconKind: 'Application',
                              runtimeKind: item.runtime_kind
                            }))}
                          value={row.targetApplicationId ||
                            row.applicationText ||
                            ''}
                          placeholder="选择或输入依赖应用"
                          ariaLabel="依赖应用"
                          on:change={(event) =>
                            updateApplicationDependency(
                              activeCandidate.key,
                              row.index,
                              'application',
                              String(event.detail)
                            )}
                        />
                      {:else if column.key === 'endpoint'}
                        {#if !row.targetApplicationId && (row.projectText || row.applicationText)}
                          <TextInput
                            value={row.endpoint || ''}
                            placeholder="https://service.example.com"
                            ariaLabel="依赖端点"
                            on:value={(event) =>
                              updateApplicationDependency(
                                activeCandidate.key,
                                row.index,
                                'endpoint',
                                String(event.detail)
                              )}
                          />
                        {:else}<span>—</span>{/if}
                      {:else if column.key === 'description'}
                        {#if !row.targetApplicationId && (row.projectText || row.applicationText)}
                          <TextInput
                            value={row.description || ''}
                            placeholder="依赖说明（可选）"
                            ariaLabel="依赖描述"
                            on:value={(event) =>
                              updateApplicationDependency(
                                activeCandidate.key,
                                row.index,
                                'description',
                                String(event.detail)
                              )}
                          />
                        {:else}<span>—</span>{/if}
                      {:else}
                        <button
                          class="icon-button danger-action"
                          type="button"
                          aria-label="移除应用依赖"
                          data-tooltip="移除应用依赖"
                          on:click={() =>
                            removeApplicationDependency(
                              activeCandidate.key,
                              row.index
                            )}><X size={14} /></button
                        >
                      {/if}
                    </svelte:fragment>
                  </ReadonlyTable>
                  <button
                    class="application-dependency-add-row"
                    type="button"
                    on:click={() =>
                      addApplicationDependency(activeCandidate.key)}
                    ><ChevronDown size={14} />新增依赖</button
                  >
                </div>
              </div>
            {/if}
          {:else}
            <div class="kubernetes-application-empty">
              <Server size={18} /><span
                >选择左侧应用候选，配置其名称、负责人、标签与描述。</span
              >
            </div>
          {/if}
        </section>
      </div>
    {:else}
      <div class="kubernetes-batch-empty">
        <Server size={18} /><span
          >{loading
            ? '正在读取运行目标…'
            : initialApplication
              ? '当前筛选没有找到可编辑的唯一运行目标，请返回调整条件。'
              : '没有在所有选定运行资源中匹配到共同目标，请返回调整初筛条件。'}</span
        >
      </div>
    {/if}
  </div>
</ModalDialog>
