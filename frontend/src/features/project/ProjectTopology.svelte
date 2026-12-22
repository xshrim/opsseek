<script lang="ts">
  import ApplicationEndpoints from './ApplicationEndpoints.svelte';
  import ProjectNodeStatus from './ProjectNodeStatus.svelte';
  import {
    AppWindow,
    ArrowRight,
    Boxes,
    Check,
    CircleHelp,
    Cloud,
    Database,
    HardDrive,
    Link2,
    Maximize2,
    MousePointer2,
    PanelLeftClose,
    PanelLeftOpen,
    Pencil,
    Plus,
    Server,
    StickyNote,
    Trash2,
    X,
    ZoomIn,
    ZoomOut
  } from 'lucide-svelte';
  import { onMount } from 'svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import ApplicationRuntimeIcon from '../../components/ApplicationRuntimeIcon.svelte';
  import ResourceBrandIcon from '../../components/ResourceBrandIcon.svelte';
  import ScopeLevelBadge from '../../components/ScopeLevelBadge.svelte';
  import TagList from '../../components/TagList.svelte';
  import { labelTags } from '../../lib/labels';
  import type {
    Application,
    Project,
    ProjectTopology,
    Resource,
    User
  } from '../../lib/api';
  import { api } from '../../lib/api';
  import {
    instanceEndpointsTooltip,
    matchesSearchFields,
    preferredInstanceEndpoint,
    projectNodeStatusLabel,
    runtimeIcon
  } from './projectTypes';
  import {
    resourceCategoryFor,
    resourceCategoryIcon,
    resourceCategoryOptions,
    resourceDomainFor
  } from '../resource/resourceCatalog';

  export let project: Project;
  export let topology: ProjectTopology | null = null;
  export let applications: Application[] = [];
  export let resources: Resource[] = [];
  export let resourceScopeTypes: Record<string, string> = {};
  export let searchQuery = '';
  export let searchFields: Record<string, string> = {};
  export let loading = false;
  export let mode: 'browse' | 'edit' = 'browse';
  export let configurationOpen = false;
  export let pendingComponent: ComponentIntent | null = null;
  export let onRefresh: () => void = () => {};
  type Point = { x: number; y: number };
  type ComponentIntent = {
    kind: 'application' | 'resource' | 'annotation';
    id?: string;
    resourceKind?: string;
    runtimeKind?: string;
    position?: Point;
  };
  export let onConfigureNode: (intent: ComponentIntent) => void = () => {};
  export let onEditApplication: (application: Application) => void = () => {};
  export let onEditResourceBinding: (intent: {
    applicationId: string;
    resourceId: string;
    dependencyId?: string;
  }) => void = () => {};
  export let applicationEventCounts: Record<string, number> = {};
  export let resourceEventCounts: Record<string, number> = {};
  export let users: User[] = [];
  export let onSelectionChange: (selection: {
    node: ProjectTopology['nodes'][number] | null;
    edge: ProjectTopology['edges'][number] | null;
  }) => void = () => {};
  export let onNotice: (message: string) => void = () => {};
  export let onError: (message: string) => void = () => {};

  type Node = ProjectTopology['nodes'][number];
  type Edge = ProjectTopology['edges'][number];
  type AnchorSide = 'top' | 'right' | 'bottom' | 'left';
  const NODE_WIDTH = 200;
  const NODE_HEIGHT = 72;
  const resourceKinds = Object.keys(resourceCategoryOptions).filter(
    (kind) => kind !== '全部' && resourceDomainFor(kind) !== '运行时'
  );
  const applicationRuntimes = [
    { kind: 'virtual_machine', label: '虚拟机应用' },
    { kind: 'containerized', label: '容器化应用' },
    { kind: 'cloud_native', label: '云原生应用' }
  ];

  let viewportElement: HTMLElement;
  let viewport = { width: 1, height: 420 };
  let zoom = 1;
  let pan = { x: 0, y: 0 };
  let positions = new Map<string, Point>();
  let topologySnapshot: ProjectTopology | null = null;
  let selectedNodeID = '';
  let selectedEdgeID = '';
  let hoveredNodeID = '';
  let hoveredEdgeID = '';
  let hoverClearTimer: ReturnType<typeof setTimeout> | undefined;
  let nodeDrag: {
    id: string;
    origin: Point;
    start: Point;
    moved: boolean;
  } | null = null;
  let suppressNodeClickID = '';
  let panDrag: { start: Point; origin: Point } | null = null;
  let connectionSource = '';
  let connectionTargetID = '';
  let connectionPointer: Point | null = null;
  let connectionPointerID: number | null = null;
  let connectionAnchor: HTMLElement | null = null;
  let connectionDraft: { sourceID: string; targetID: string } | null = null;
  let editingEdgeID = '';
  let edgeKind = 'other';
  let edgeBinding = '';
  let applicationRelationKind: 'depends_on' = 'depends_on';
  let resourceRelationKind = 'depends_on';
  let busy = false;
  let deletingNode: Node | null = null;
  type DetailFloatKind = 'node' | 'edge';
  let detailDrag: {
    kind: DetailFloatKind;
    start: Point;
    originOffset: Point;
  } | null = null;
  let nodeDetailOffset: Point | null = null;
  let nodeDetailAnchor: Point | null = null;
  let nodeDetailHeight = 0;
  let endpointTooltipActive = false;
  let selectedNodeAnchor: Point | null = null;
  let edgeDetailOffset: Point | null = null;
  let paletteCollapsed = false;

  $: nodes = topology?.nodes ?? [];
  $: applicationsByID = new Map(
    applications.map((application) => [application.id, application])
  );
  $: userNames = new Map(users.map((user) => [user.id, user.name]));
  $: edges = topology?.edges ?? [];
  $: displayNodes = nodes.filter((node) => node.kind !== 'project');
  $: normalizedSearchQuery = searchQuery.trim().toLocaleLowerCase();
  $: hasSearch = Boolean(
    normalizedSearchQuery || Object.values(searchFields).some(Boolean)
  );
  $: matchingApplicationIDs = new Set(
    hasSearch
      ? displayNodes
          .filter((node) => {
            if (node.kind !== 'application') return false;
            const application = applicationsByID.get(node.id);
            const labels = Object.entries(
              (application?.labels ?? node.metadata?.labels ?? {}) as Record<
                string,
                string
              >
            )
              .map(([key, value]) => `${key}=${value}`)
              .join(' ');
            const searchable = {
              name: node.name,
              id: application?.id ?? String(node.metadata?.id ?? ''),
              runtime:
                application?.runtime_kind ??
                String(node.metadata?.runtime_kind ?? ''),
              status: projectNodeStatusLabel(
                application?.status ?? String(node.metadata?.status ?? ''),
                applicationEventCounts[node.id]
              ),
              label: labels
            };
            return matchesSearchFields(
              searchable,
              normalizedSearchQuery,
              searchFields
            );
          })
          .map((node) => node.id)
      : []
  );
  $: searchRelatedNodeIDs = new Set(
    hasSearch
      ? edges.reduce((related, edge) => {
          if (
            matchingApplicationIDs.has(edge.source_id) ||
            matchingApplicationIDs.has(edge.target_id)
          ) {
            related.add(edge.source_id);
            related.add(edge.target_id);
          }
          return related;
        }, new Set(matchingApplicationIDs))
      : []
  );
  $: if (topology !== topologySnapshot) {
    topologySnapshot = topology;
    positions = layoutPositions(displayNodes);
  }
  $: canvasWidth = Math.max(1, viewport.width / zoom);
  $: canvasHeight = Math.max(
    viewport.height / zoom,
    ...[
      ...positions.values(),
      ...(pendingComponent?.position ? [pendingComponent.position] : [])
    ].map((point) => point.y + NODE_HEIGHT + 32)
  );
  $: pendingPoint = pendingComponent?.position ?? null;
  $: pendingTitle =
    pendingComponent?.kind === 'application'
      ? '新建应用'
      : pendingComponent?.kind === 'resource'
        ? '新建资源'
        : '新建实体';
  $: pendingCategory =
    pendingComponent?.kind === 'application'
      ? '应用'
      : pendingComponent?.kind === 'annotation'
        ? '实体'
        : resourceDomainFor(pendingComponent?.resourceKind ?? '') === '运行时'
          ? '运行时'
          : '资源';
  $: hoverDetailActive = Boolean(hoveredNodeID || hoveredEdgeID);
  $: edgeDetailHoverOnly = Boolean(
    selectedEdge && hoveredEdgeID === selectedEdge.id
  );
  $: activeNodeID =
    connectionSource || connectionDraft
      ? ''
      : hoveredNodeID || (hoveredEdgeID ? '' : selectedNodeID);
  $: activeEdgeID =
    connectionSource || connectionDraft
      ? ''
      : hoveredEdgeID || (hoveredNodeID ? '' : selectedEdgeID);
  $: selectedNode = nodes.find((node) => node.id === activeNodeID) ?? null;
  $: selectedEdge = edges.find((edge) => edge.id === activeEdgeID) ?? null;
  $: displayEdges = edges.filter(
    (edge) => positions.has(edge.source_id) && positions.has(edge.target_id)
  );
  $: highlightedNodeIDs = selectedNode
    ? linkedNodes(selectedNode.id)
    : selectedEdge
      ? new Set([selectedEdge.source_id, selectedEdge.target_id])
      : new Set<string>();
  $: if (mode === 'browse') cancelConnection();

  onMount(() => {
    const observer = new ResizeObserver(([entry]) => {
      viewport = {
        width: entry.contentRect.width,
        height: Math.max(entry.contentRect.height, 420)
      };
    });
    observer.observe(viewportElement);
    return () => observer.disconnect();
  });

  function pointFor(index: number): Point {
    const gapX = 54;
    const gapY = 48;
    const columns = Math.max(
      3,
      Math.floor(Math.max(viewport.width - 64, 720) / (NODE_WIDTH + gapX))
    );
    return {
      x: 32 + (index % columns) * (NODE_WIDTH + gapX),
      y: 48 + Math.floor(index / columns) * (NODE_HEIGHT + gapY)
    };
  }
  function overlaps(first: Point, second: Point) {
    return (
      first.x < second.x + NODE_WIDTH + 24 &&
      first.x + NODE_WIDTH + 24 > second.x &&
      first.y < second.y + NODE_HEIGHT + 24 &&
      first.y + NODE_HEIGHT + 24 > second.y
    );
  }
  function layoutPositions(items: Node[]) {
    const next = new Map<string, Point>();
    const placed: Point[] = [];
    items.forEach((node, index) => {
      let point = node.position ?? positions.get(node.id) ?? pointFor(index);
      if (placed.some((other) => overlaps(point, other))) {
        for (let slot = 0; slot < items.length * 4; slot += 1) {
          const candidate = pointFor(slot);
          if (!placed.some((other) => overlaps(candidate, other))) {
            point = candidate;
            break;
          }
        }
      }
      next.set(node.id, point);
      placed.push(point);
    });
    return next;
  }
  function isRuntime(node: Node) {
    return (
      node.kind === 'resource' &&
      resourceDomainFor(node.resource_kind ?? '') === '运行时'
    );
  }
  function isExternal(node: Node) {
    return (
      node.kind === 'annotation' ||
      (node.kind === 'application' && node.project_id !== project.id) ||
      Boolean(node.metadata?.external)
    );
  }
  function scopeTypeLabel(type: unknown) {
    return type === 'platform'
      ? '平台'
      : type === 'team'
        ? '团队'
        : type === 'project'
          ? '项目'
          : '';
  }
  function nodeOwnershipLevel(node: Node) {
    if (node.kind === 'annotation') return '外部';
    const scopeLevel = scopeTypeLabel(node.metadata?.scope_type);
    if (scopeLevel) return scopeLevel;
    if (node.kind === 'application') {
      return node.project_id && node.project_id !== project.id
        ? '项目外'
        : '项目';
    }
    return isExternal(node) ? '外部' : '项目';
  }
  function nodeOwnershipBadgeType(
    node: Node
  ): 'platform' | 'team' | 'project' | 'scope' {
    const type = String(node.metadata?.scope_type ?? '');
    if (type === 'platform' || type === 'team' || type === 'project') {
      return type;
    }
    const ownershipLevel = nodeOwnershipLevel(node);
    return ownershipLevel === '项目' || ownershipLevel === '项目外'
      ? 'project'
      : 'scope';
  }
  function nodeConcreteType(node: Node, application?: Application) {
    if (node.kind !== 'application') return nodeType(node);
    const runtimeKind = String(
      application?.runtime_kind ?? node.metadata?.runtime_kind ?? ''
    );
    const runtimeLabels: Record<string, string> = {
      virtual_machine: 'Host',
      containerized: 'Docker',
      cloud_native: 'Kubernetes'
    };
    return runtimeLabels[runtimeKind] || runtimeKind || '应用';
  }
  function nodeType(node: Node) {
    if (node.kind === 'application') return '应用';
    if (node.kind === 'annotation') return '实体';
    return node.resource_kind ?? '资源';
  }
  function nodeCategory(node: Node) {
    if (node.kind === 'application') return '应用';
    if (node.kind === 'annotation') return '实体';
    return isRuntime(node) ? '运行时' : '资源';
  }
  function nodeCategoryLetters(category: string) {
    const letters = [...category];
    return letters.length === 2 ? [letters[0], '', letters[1]] : letters;
  }
  function nodeEndpoint(node: Node) {
    return String(node.metadata?.endpoint ?? '').trim();
  }
  function nodeInstances(node: Node, application?: Application) {
    return application?.instances ?? node.instances ?? [];
  }
  function ownerNames(ids: unknown, names: Map<string, string>) {
    return (
      (Array.isArray(ids)
        ? ids
            .map((id) => names.get(id))
            .filter(Boolean)
            .join('、')
        : '') || '—'
    );
  }
  function resourceOwnership(node: Node) {
    const type = node.metadata?.scope_type;
    const level =
      type === 'platform'
        ? '平台'
        : type === 'team'
          ? '团队'
          : type === 'project'
            ? '项目'
            : '';
    return (
      [level, nodeScopeObjectName(node)].filter(Boolean).join(' · ') || '—'
    );
  }
  function nodeScopeObjectName(node: Node) {
    if (node.kind === 'application') return node.project_name || project.name;
    return String(
      node.metadata?.scope_name ?? node.metadata?.project_name ?? ''
    ).trim();
  }
  function dependencyKindForResourceKind(kind: string | undefined) {
    if (
      ['PostgreSQL', 'MySQL', 'Oracle', 'OceanBase', 'TongRDS'].includes(
        kind ?? ''
      )
    )
      return 'database';
    if (['Kafka', 'RocketMQ', 'RabbitMQ'].includes(kind ?? ''))
      return 'messaging';
    if (kind === 'Redis') return 'cache';
    if (kind === 'Nacos') return 'configuration';
    if (kind === 'Repository') return 'repository';
    if (kind === 'MinIO') return 'storage';
    if (
      [
        'Prometheus',
        'Loki',
        'Tempo',
        'Jaeger',
        'Skywalking',
        'Elastic',
        'Datadog',
        'Alertmanager'
      ].includes(kind ?? '')
    )
      return 'observability';
    return 'other';
  }
  function nodeIcon(node: Node) {
    if (node.kind === 'annotation') return StickyNote;
    if (node.resource_kind === 'Host') return Server;
    if (node.resource_kind === 'Docker') return Boxes;
    if (node.resource_kind === 'Kubernetes') return Cloud;
    if (
      ['PostgreSQL', 'MySQL', 'Oracle', 'OceanBase'].includes(
        node.resource_kind ?? ''
      )
    )
      return Database;
    return HardDrive;
  }
  function edgeLabel(edge: Edge) {
    if (edge.relation === 'runs_on') return '运行于';
    if (edge.relation === 'uses')
      return String(edge.metadata?.kind ?? '资源关联');
    if (edge.relation === 'depends_on') return '依赖';
    if (edge.relation === 'external_dependency') return '外部依赖';
    if (edge.relation === 'contains') return '包含';
    return edge.relation.replaceAll('_', ' ');
  }
  function edgeDetailEntries(edge: Edge) {
    const metadata = edge.metadata ?? {};
    const binding = metadata.binding;
    const values =
      binding && typeof binding === 'object' && !Array.isArray(binding)
        ? Object.entries(binding as Record<string, unknown>)
        : edge.id.startsWith('resource_relation:')
          ? Object.entries(metadata).filter(([key]) => key !== 'kind')
          : [];
    if (values.length)
      return values.map(
        ([key, value]) =>
          `${key}=${typeof value === 'string' ? value : JSON.stringify(value)}`
      );
    if (metadata.status) return [`status=${String(metadata.status)}`];
    return [];
  }
  function linkedNodes(nodeID: string) {
    const linked = new Set([nodeID]);
    for (const edge of edges) {
      if (edge.source_id === nodeID) linked.add(edge.target_id);
      if (edge.target_id === nodeID) linked.add(edge.source_id);
    }
    return linked;
  }
  function edgePath(edge: Edge) {
    const source = positions.get(edge.source_id);
    const target = positions.get(edge.target_id);
    return source && target ? pathBetween(source, target) : '';
  }
  function anchorToward(source: Point, target: Point): AnchorSide {
    const dx = target.x + NODE_WIDTH / 2 - (source.x + NODE_WIDTH / 2);
    const dy = target.y + NODE_HEIGHT / 2 - (source.y + NODE_HEIGHT / 2);
    if (Math.abs(dx) >= Math.abs(dy)) return dx >= 0 ? 'right' : 'left';
    return dy >= 0 ? 'bottom' : 'top';
  }
  function oppositeAnchor(side: AnchorSide): AnchorSide {
    return side === 'top'
      ? 'bottom'
      : side === 'bottom'
        ? 'top'
        : side === 'left'
          ? 'right'
          : 'left';
  }
  function anchorPoint(point: Point, side: AnchorSide): Point {
    if (side === 'top') return { x: point.x + NODE_WIDTH / 2, y: point.y };
    if (side === 'bottom')
      return { x: point.x + NODE_WIDTH / 2, y: point.y + NODE_HEIGHT };
    if (side === 'left') return { x: point.x, y: point.y + NODE_HEIGHT / 2 };
    return { x: point.x + NODE_WIDTH, y: point.y + NODE_HEIGHT / 2 };
  }
  function anchorDirection(side: AnchorSide): Point {
    if (side === 'top') return { x: 0, y: -1 };
    if (side === 'bottom') return { x: 0, y: 1 };
    return { x: side === 'left' ? -1 : 1, y: 0 };
  }
  function curveBetween(
    source: Point,
    sourceSide: AnchorSide,
    target: Point,
    targetSide: AnchorSide
  ) {
    const start = anchorPoint(source, sourceSide);
    const end = anchorPoint(target, targetSide);
    const distance = Math.max(
      36,
      Math.min(
        120,
        (Math.abs(end.x - start.x) + Math.abs(end.y - start.y)) * 0.38
      )
    );
    const startDirection = anchorDirection(sourceSide);
    const endDirection = anchorDirection(targetSide);
    return `M ${start.x} ${start.y} C ${start.x + startDirection.x * distance} ${start.y + startDirection.y * distance}, ${end.x + endDirection.x * distance} ${end.y + endDirection.y * distance}, ${end.x} ${end.y}`;
  }
  function pathBetween(source: Point, target: Point) {
    const sourceSide = anchorToward(source, target);
    return curveBetween(source, sourceSide, target, oppositeAnchor(sourceSide));
  }
  function pathToPointer(source: Point, target: Point) {
    const sourceSide = anchorToward(source, target);
    const start = anchorPoint(source, sourceSide);
    const direction = anchorDirection(sourceSide);
    const distance = Math.max(
      36,
      Math.min(
        120,
        (Math.abs(target.x - start.x) + Math.abs(target.y - start.y)) * 0.38
      )
    );
    return `M ${start.x} ${start.y} C ${start.x + direction.x * distance} ${start.y + direction.y * distance}, ${target.x} ${target.y}, ${target.x} ${target.y}`;
  }
  function nearestNodeAnchor(position: Point, pointer: Point) {
    return (['top', 'right', 'bottom', 'left'] as AnchorSide[])
      .map((side) => anchorPoint(position, side))
      .reduce((nearest, point) =>
        Math.hypot(point.x - pointer.x, point.y - pointer.y) <
        Math.hypot(nearest.x - pointer.x, nearest.y - pointer.y)
          ? point
          : nearest
      );
  }
  function viewportPoint(event: PointerEvent | DragEvent): Point {
    const bounds = viewportElement.getBoundingClientRect();
    return {
      x: (event.clientX - bounds.left - pan.x) / zoom,
      y: (event.clientY - bounds.top - pan.y) / zoom
    };
  }
  function clampPoint(point: Point): Point {
    return {
      x: Math.max(0, Math.min(canvasWidth - NODE_WIDTH, point.x)),
      y: Math.max(0, Math.min(canvasHeight - NODE_HEIGHT, point.y))
    };
  }
  function selectNode(node: Node) {
    if (suppressNodeClickID === node.id) {
      suppressNodeClickID = '';
      return;
    }
    if (connectionSource && connectionSource !== node.id) {
      openConnection(connectionSource, node.id);
      void saveConnection();
      return;
    }
    clearHoverState();
    selectedNodeID = node.id;
    selectedEdgeID = '';
    nodeDetailOffset = null;
    nodeDetailAnchor = positions.get(node.id) ?? { x: 0, y: 0 };
    selectedNodeAnchor = nodeDetailAnchor;
    edgeDetailOffset = null;
    onSelectionChange({ node, edge: null });
  }
  function selectEdge(edge: Edge) {
    clearHoverState();
    selectedEdgeID = edge.id;
    selectedNodeID = '';
    nodeDetailOffset = null;
    nodeDetailAnchor = null;
    selectedNodeAnchor = null;
    edgeDetailOffset = null;
    onSelectionChange({ node: null, edge });
  }
  function restoreSelectedDetailAnchor() {
    nodeDetailAnchor = selectedNodeID ? selectedNodeAnchor : null;
  }
  function clearHoverState() {
    if (hoverClearTimer) clearTimeout(hoverClearTimer);
    hoverClearTimer = undefined;
    hoveredNodeID = '';
    hoveredEdgeID = '';
    endpointTooltipActive = false;
    restoreSelectedDetailAnchor();
  }
  function hoverNode(event: PointerEvent, node: Node) {
    if (
      event.pointerType === 'touch' ||
      nodeDrag ||
      panDrag ||
      detailDrag ||
      connectionSource ||
      configurationOpen
    )
      return;
    retainHoverDetail();
    endpointTooltipActive =
      event.target instanceof Element &&
      Boolean(
        event.target.closest(
          '.topology-node-endpoint[data-tooltip], .topology-instance-count'
        )
      );
    hoveredNodeID = node.id;
    hoveredEdgeID = '';
    nodeDetailAnchor = positions.get(node.id) ?? { x: 0, y: 0 };
  }
  function hoverEdge(edge: Edge) {
    if (hoverClearTimer) clearTimeout(hoverClearTimer);
    hoverClearTimer = undefined;
    hoveredEdgeID = edge.id;
    hoveredNodeID = '';
  }
  function scheduleHoverClear() {
    if (hoverClearTimer) clearTimeout(hoverClearTimer);
    hoverClearTimer = setTimeout(clearHoverState, 180);
  }
  function retainHoverDetail() {
    if (hoverClearTimer) clearTimeout(hoverClearTimer);
    hoverClearTimer = undefined;
  }
  function beginNodeDrag(event: PointerEvent, node: Node) {
    if (
      mode !== 'edit' ||
      event.button !== 0 ||
      (event.target as HTMLElement).closest('[data-topology-anchor]')
    )
      return;
    const point = positions.get(node.id);
    if (!point) return;
    clearHoverState();
    event.preventDefault();
    nodeDrag = {
      id: node.id,
      origin: point,
      start: viewportPoint(event),
      moved: false
    };
  }
  function moveNode(event: PointerEvent) {
    if (!nodeDrag) return;
    const pointer = viewportPoint(event);
    const dx = pointer.x - nodeDrag.start.x;
    const dy = pointer.y - nodeDrag.start.y;
    if (!nodeDrag.moved && Math.hypot(dx, dy) < 2) return;
    nodeDrag.moved = true;
    suppressNodeClickID = nodeDrag.id;
    positions = new Map(positions).set(
      nodeDrag.id,
      clampPoint({ x: nodeDrag.origin.x + dx, y: nodeDrag.origin.y + dy })
    );
  }
  async function finishNodeDrag() {
    const drag = nodeDrag;
    nodeDrag = null;
    if (!drag?.moved) return;
    const point = positions.get(drag.id);
    if (!point) return;
    try {
      await api.setProjectTopologyPosition(project.id, drag.id, {
        x: Math.round(point.x),
        y: Math.round(point.y)
      });
    } catch (error) {
      positions = new Map(positions).set(drag.id, drag.origin);
      onError(error instanceof Error ? error.message : '保存节点位置失败');
    }
    window.setTimeout(() => {
      if (suppressNodeClickID === drag.id) suppressNodeClickID = '';
    }, 0);
  }
  function beginPan(event: PointerEvent) {
    if (
      event.button !== 0 ||
      (event.target as HTMLElement).closest(
        '.topology-node-card,.topology-link-config,.topology-detail-float,.topology-zoom-controls'
      )
    )
      return;
    panDrag = { start: { x: event.clientX, y: event.clientY }, origin: pan };
  }
  function movePan(event: PointerEvent) {
    if (!panDrag) return;
    pan = {
      x: panDrag.origin.x + event.clientX - panDrag.start.x,
      y: panDrag.origin.y + event.clientY - panDrag.start.y
    };
  }
  function finishPan() {
    panDrag = null;
  }
  function adjustZoom(delta: number) {
    zoom = Math.max(0.55, Math.min(1.6, Number((zoom + delta).toFixed(2))));
  }
  function zoomCanvas(event: WheelEvent) {
    if (
      event.target instanceof Element &&
      event.target.closest('.topology-detail-float')
    )
      return;
    event.preventDefault();
    adjustZoom(event.deltaY < 0 ? 0.1 : -0.1);
  }
  function resetViewport() {
    zoom = 1;
    pan = { x: 0, y: 0 };
  }
  function beginConnection(event: PointerEvent, node: Node) {
    if (mode !== 'edit') return;
    event.preventDefault();
    event.stopPropagation();
    clearHoverState();
    connectionSource = node.id;
    connectionTargetID = '';
    connectionPointer = viewportPoint(event);
    connectionPointerID = event.pointerId;
    connectionAnchor =
      event.currentTarget instanceof HTMLElement ? event.currentTarget : null;
    connectionAnchor?.setPointerCapture?.(event.pointerId);
  }
  function moveConnection(event: PointerEvent) {
    if (
      connectionSource &&
      (connectionPointerID === null || event.pointerId === connectionPointerID)
    ) {
      const pointer = viewportPoint(event);
      const targetID = topologyNodeAtPoint(event)?.dataset.topologyNode ?? '';
      const targetPosition = positions.get(targetID);
      if (targetID && targetID !== connectionSource && targetPosition) {
        connectionTargetID = targetID;
        connectionPointer = nearestNodeAnchor(targetPosition, pointer);
      } else {
        connectionTargetID = '';
        connectionPointer = pointer;
      }
    }
  }
  function topologyNodeAtPoint(event: PointerEvent) {
    const pointTarget = document.elementFromPoint(event.clientX, event.clientY);
    return pointTarget?.closest<HTMLElement>('[data-topology-node]') ?? null;
  }
  function finishConnection(event: PointerEvent) {
    if (!connectionSource) return;
    if (connectionPointerID !== null && event.pointerId !== connectionPointerID)
      return;
    const target = topologyNodeAtPoint(event);
    const targetID = target?.dataset.topologyNode ?? connectionTargetID;
    const sourceID = connectionSource;
    cancelConnection();
    if (targetID && targetID !== sourceID) {
      openConnection(sourceID, targetID);
      void saveConnection();
    }
  }
  function openConnection(sourceID: string, targetID: string) {
    const source = nodes.find((node) => node.id === sourceID);
    const target = nodes.find((node) => node.id === targetID);
    if (!source || !target || sourceID === targetID) return;
    if (source.kind === 'resource' && target.kind === 'application')
      [sourceID, targetID] = [targetID, sourceID];
    cancelConnection();
    connectionDraft = { sourceID, targetID };
    editingEdgeID = '';
    edgeKind =
      source.kind === 'application' && target.kind === 'resource'
        ? dependencyKindForResourceKind(target.resource_kind)
        : 'other';
    edgeBinding = '';
    applicationRelationKind = 'depends_on';
    resourceRelationKind = 'depends_on';
  }
  function cancelConnection() {
    if (
      connectionAnchor &&
      connectionPointerID !== null &&
      connectionAnchor.hasPointerCapture?.(connectionPointerID)
    )
      connectionAnchor.releasePointerCapture(connectionPointerID);
    connectionSource = '';
    connectionTargetID = '';
    connectionPointer = null;
    connectionPointerID = null;
    connectionAnchor = null;
  }
  function closeNodeDetail() {
    clearHoverState();
    selectedNodeID = '';
    nodeDetailOffset = null;
    nodeDetailAnchor = null;
    selectedNodeAnchor = null;
    onSelectionChange({ node: null, edge: null });
  }
  function closeEdgeDetail() {
    clearHoverState();
    selectedEdgeID = '';
    edgeDetailOffset = null;
    onSelectionChange({ node: null, edge: null });
  }
  function dismissDetailOnOutside(event: PointerEvent) {
    const target = event.target;
    if (
      !(target instanceof Element) ||
      target.closest(
        '.topology-detail-float,.topology-node-card,.topology-edges path'
      )
    )
      return;
    if (selectedNodeID) closeNodeDetail();
    if (selectedEdgeID) closeEdgeDetail();
  }
  function beginDetailDrag(event: PointerEvent, kind: DetailFloatKind) {
    if (
      hoverDetailActive ||
      event.button !== 0 ||
      (event.target as HTMLElement).closest('button,input,select,textarea,a')
    )
      return;
    detailDrag = {
      kind,
      start: viewportPoint(event),
      originOffset:
        kind === 'node'
          ? (nodeDetailOffset ?? { x: 0, y: 0 })
          : (edgeDetailOffset ?? { x: 0, y: 0 })
    };
    (event.currentTarget as HTMLElement).setPointerCapture?.(event.pointerId);
    event.preventDefault();
    event.stopPropagation();
  }
  function moveDetailDrag(event: PointerEvent) {
    if (!detailDrag) return;
    const point = viewportPoint(event);
    const offset = {
      x: detailDrag.originOffset.x + point.x - detailDrag.start.x,
      y: detailDrag.originOffset.y + point.y - detailDrag.start.y
    };
    if (detailDrag.kind === 'node') nodeDetailOffset = offset;
    else edgeDetailOffset = offset;
  }
  function finishDetailDrag() {
    detailDrag = null;
  }
  function dropKind(event: DragEvent) {
    event.preventDefault();
    if (configurationOpen || mode !== 'edit') return;
    const raw = event.dataTransfer?.getData(
      'application/x-opsseek-topology-component'
    );
    if (!raw) return;
    try {
      onConfigureNode({
        ...JSON.parse(raw),
        position: clampPoint(viewportPoint(event))
      });
    } catch {
      onError('无法识别拖入的拓扑组件');
    }
  }
  function dragComponent(event: DragEvent, intent: ComponentIntent) {
    event.dataTransfer?.setData(
      'application/x-opsseek-topology-component',
      JSON.stringify(intent)
    );
    if (event.dataTransfer) event.dataTransfer.effectAllowed = 'copy';
  }
  function connectionDraftStyle() {
    const target = positions.get(connectionDraft?.targetID ?? '');
    if (!target) return '';
    const left =
      target.x + NODE_WIDTH + 10 > canvasWidth - 300
        ? Math.max(10, target.x - 300)
        : target.x + NODE_WIDTH + 10;
    const top = Math.max(8, Math.min(canvasHeight - 215, target.y));
    return `left:${left}px;top:${top}px;right:auto;bottom:auto;`;
  }
  function detailFloatStyle(node: Node, height: number) {
    const point = nodeDetailAnchor ?? positions.get(node.id) ?? { x: 0, y: 0 };
    const left =
      point.x + NODE_WIDTH + 10 > canvasWidth - 290
        ? Math.max(10, point.x - 300)
        : point.x + NODE_WIDTH + 10;
    const offset = nodeDetailOffset ?? { x: 0, y: 0 };
    return `left:${left + offset.x}px;top:${Math.max(8, Math.min(canvasHeight - height - 8, point.y)) + offset.y}px;right:auto;bottom:auto;max-height:${viewport.height / zoom - 16}px;`;
  }
  function edgeDetailFloatStyle(edge: Edge) {
    const source = positions.get(edge.source_id);
    const target = positions.get(edge.target_id);
    if (!source || !target) return '';
    const centerX = (source.x + NODE_WIDTH / 2 + target.x + NODE_WIDTH / 2) / 2;
    const centerY =
      (source.y + NODE_HEIGHT / 2 + target.y + NODE_HEIGHT / 2) / 2;
    const offset = edgeDetailOffset ?? { x: 0, y: 0 };
    const left = Math.max(8, Math.min(canvasWidth - 288, centerX + 18));
    const top = Math.max(8, Math.min(canvasHeight - 250, centerY - 90));
    return `left:${left + offset.x}px;top:${top + offset.y}px;right:auto;bottom:auto;`;
  }
  function applicationPayload(
    application: Application,
    relations = application.relations,
    dependencies = application.dependencies
  ) {
    return {
      name: application.name,
      description: application.description,
      icon: runtimeIcon(application.runtime_kind),
      runtime_kind: application.runtime_kind,
      external_uid: application.external_uid,
      labels: application.labels,
      critical: application.critical,
      technical_owner_ids: application.technical_owner_ids,
      operations_owner_ids: application.operations_owner_ids,
      relations: relations.map((item) => ({
        target_application_id: item.target_application_id,
        relation_kind: item.relation_kind,
        status: item.status
      })),
      dependencies: dependencies.map((item) => ({
        target_resource_id: item.target_resource_id,
        dependency_kind: item.dependency_kind,
        binding: item.binding,
        required: item.required,
        status: item.status
      })),
      instances: application.instances.map((item) => ({
        name: item.name,
        runtime_kind: item.runtime_kind,
        target_resource_id: item.target_resource_id,
        selector: item.selector,
        log_binding: item.log_binding,
        status: item.status
      }))
    };
  }
  function parseBinding(value: string) {
    return Object.fromEntries(
      value
        .split(',')
        .map((item) => item.trim())
        .filter(Boolean)
        .map((item) => {
          const split = item.indexOf('=');
          return split < 0
            ? [item, '']
            : [item.slice(0, split).trim(), item.slice(split + 1).trim()];
        })
    );
  }
  function canEditEdge(edge: Edge) {
    return (
      edge.id.startsWith('topology:') ||
      edge.id.startsWith('resource_relation:') ||
      edge.id.startsWith('binding:') ||
      edge.id.startsWith('relation:') ||
      edge.id.startsWith('instance:')
    );
  }
  async function editEdge(edge: Edge) {
    if (!canEditEdge(edge) || busy) return;
    busy = true;
    try {
      const source = nodes.find((node) => node.id === edge.source_id);
      const target = nodes.find((node) => node.id === edge.target_id);
      if (!source || !target) throw new Error('关系节点已不存在');
      if (edge.id.startsWith('instance:')) {
        const application =
          applications.find((item) => item.id === source.id) ??
          (await api.application(project.id, source.id));
        closeEdgeDetail();
        onEditApplication(application);
        return;
      }
      if (edge.id.startsWith('binding:')) {
        onEditResourceBinding({
          applicationId: source.id,
          resourceId: target.id,
          dependencyId: edge.id.slice('binding:'.length)
        });
        closeEdgeDetail();
        return;
      }
      connectionDraft = { sourceID: edge.source_id, targetID: edge.target_id };
      editingEdgeID = edge.id;
      edgeKind = String(edge.metadata?.kind ?? 'other');
      edgeBinding = Object.entries(
        (edge.metadata?.binding as Record<string, unknown> | undefined) ?? {}
      )
        .map(([key, value]) => `${key}=${String(value)}`)
        .join(', ');
      applicationRelationKind = 'depends_on';
      resourceRelationKind = edge.relation || 'depends_on';
      if (edge.id.startsWith('relation:') || edge.id.startsWith('binding:')) {
        const app = await api.application(project.id, source.id);
        if (edge.id.startsWith('relation:')) {
          applicationRelationKind =
            app.relations.find(
              (item) => item.id === edge.id.slice('relation:'.length)
            )?.relation_kind ?? 'depends_on';
        } else {
          const dependency = app.dependencies.find(
            (item) => item.id === edge.id.slice('binding:'.length)
          );
          if (dependency) {
            edgeKind = dependency.dependency_kind;
            edgeBinding = Object.entries(dependency.binding ?? {})
              .map(([key, value]) => `${key}=${String(value)}`)
              .join(', ');
          }
        }
      }
      closeEdgeDetail();
    } catch (error) {
      connectionDraft = null;
      editingEdgeID = '';
      onError(error instanceof Error ? error.message : '读取关系配置失败');
    } finally {
      busy = false;
    }
  }
  async function saveConnection() {
    if (!connectionDraft || busy) return;
    const source = nodes.find((node) => node.id === connectionDraft?.sourceID);
    const target = nodes.find((node) => node.id === connectionDraft?.targetID);
    if (!source || !target) return;
    busy = true;
    try {
      const editingEdge = editingEdgeID
        ? edges.find((item) => item.id === editingEdgeID)
        : null;
      if (editingEdge?.id.startsWith('topology:')) {
        await api.deleteProjectTopologyEdge(
          project.id,
          editingEdge.id.slice('topology:'.length)
        );
        await api.createProjectTopologyEdge(project.id, {
          source_id: source.id,
          target_id: target.id,
          relation: editingEdge.relation,
          metadata: editingEdge.metadata
        });
      } else if (editingEdge?.id.startsWith('resource_relation:')) {
        await api.deleteRelation(
          source.id,
          editingEdge.id.slice('resource_relation:'.length)
        );
        await api.createRelation(source.id, {
          target_resource_id: target.id,
          relation_type: resourceRelationKind,
          attributes: editingEdge.metadata ?? {},
          discovery_source: 'manual',
          confidence: 1,
          confirmed: true
        });
      } else if (editingEdge?.id.startsWith('relation:')) {
        const app = await api.application(project.id, source.id);
        await api.updateApplication(
          project.id,
          app.id,
          applicationPayload(
            app,
            app.relations.map((item) =>
              item.id === editingEdge.id.slice('relation:'.length)
                ? { ...item, relation_kind: applicationRelationKind }
                : item
            )
          )
        );
      } else if (editingEdge?.id.startsWith('binding:')) {
        const app = await api.application(project.id, source.id);
        await api.updateApplication(
          project.id,
          app.id,
          applicationPayload(
            app,
            app.relations,
            app.dependencies.map((item) =>
              item.id === editingEdge.id.slice('binding:'.length)
                ? {
                    ...item,
                    dependency_kind: edgeKind,
                    binding: parseBinding(edgeBinding)
                  }
                : item
            )
          )
        );
      } else if (source.kind === 'annotation' || target.kind === 'annotation') {
        await api.createProjectTopologyEdge(project.id, {
          source_id: source.id,
          target_id: target.id,
          relation: 'external_dependency'
        });
      } else if (
        source.kind === 'application' &&
        target.kind === 'application'
      ) {
        if (source.project_id !== project.id)
          throw new Error('只能从当前项目的应用建立依赖');
        const app = await api.application(project.id, source.id);
        await api.updateApplication(
          project.id,
          app.id,
          applicationPayload(app, [
            ...app.relations,
            {
              target_application_id: target.id,
              relation_kind: applicationRelationKind,
              status: 'active'
            } as Application['relations'][number]
          ])
        );
      } else if (source.kind === 'application' && target.kind === 'resource') {
        if (isRuntime(target))
          throw new Error(
            '运行时绑定请通过应用向导配置，以保留实例唯一定位校验'
          );
        const app = await api.application(project.id, source.id);
        if (
          app.dependencies.some((item) => item.target_resource_id === target.id)
        )
          throw new Error('该应用与资源已有关联');
        await api.updateApplication(
          project.id,
          app.id,
          applicationPayload(app, app.relations, [
            ...app.dependencies,
            {
              target_resource_id: target.id,
              dependency_kind: dependencyKindForResourceKind(
                target.resource_kind
              ),
              binding: {},
              required: false,
              status: 'active'
            } as Application['dependencies'][number]
          ])
        );
      } else if (source.kind === 'resource' && target.kind === 'resource') {
        await api.createRelation(source.id, {
          target_resource_id: target.id,
          relation_type: resourceRelationKind,
          attributes: {},
          discovery_source: 'manual',
          confidence: 1,
          confirmed: true
        });
      } else throw new Error('此节点组合暂不支持连线');
      connectionDraft = null;
      editingEdgeID = '';
      await onRefresh();
      onNotice('拓扑关系已保存');
    } catch (error) {
      if (!editingEdgeID) connectionDraft = null;
      onError(error instanceof Error ? error.message : '创建拓扑关系失败');
    } finally {
      busy = false;
    }
  }
  async function removeEdge(edge: Edge) {
    if (busy) return;
    busy = true;
    try {
      const targetNode = nodes.find((node) => node.id === edge.target_id);
      if (edge.id.startsWith('topology:'))
        await api.deleteProjectTopologyEdge(
          project.id,
          edge.id.slice('topology:'.length)
        );
      else if (edge.id.startsWith('resource_relation:'))
        await api.deleteRelation(
          edge.source_id,
          edge.id.slice('resource_relation:'.length)
        );
      else if (edge.id.startsWith('instance:')) {
        const app = await api.application(project.id, edge.source_id);
        const instance = app.instances.find(
          (item) => item.id === edge.id.slice('instance:'.length)
        );
        if (!instance) throw new Error('实例绑定已不存在');
        await api.deleteApplicationInstance(project.id, app.id, instance.id);
      } else {
        const app = await api.application(project.id, edge.source_id);
        if (edge.id.startsWith('binding:'))
          await api.updateApplication(
            project.id,
            app.id,
            applicationPayload(
              app,
              app.relations,
              app.dependencies.filter(
                (item) => item.id !== edge.id.slice('binding:'.length)
              )
            )
          );
        else if (edge.id.startsWith('relation:'))
          await api.updateApplication(
            project.id,
            app.id,
            applicationPayload(
              app,
              app.relations.filter(
                (item) => item.id !== edge.id.slice('relation:'.length)
              )
            )
          );
      }
      if (
        targetNode &&
        !edges.some(
          (item) =>
            item.id !== edge.id &&
            (item.source_id === targetNode.id ||
              item.target_id === targetNode.id)
        )
      ) {
        if (targetNode.kind === 'annotation')
          await api.deleteProjectTopologyAnnotation(project.id, targetNode.id);
        else if (
          targetNode.kind === 'resource' &&
          targetNode.metadata?.topology_member
        )
          await api.removeProjectTopologyResource(project.id, targetNode.id);
      }
      selectedEdgeID = '';
      edgeDetailOffset = null;
      await onRefresh();
      onNotice('拓扑连线已移除');
    } catch (error) {
      onError(error instanceof Error ? error.message : '移除拓扑连线失败');
    } finally {
      busy = false;
    }
  }
  async function confirmRemoveNode() {
    const node = deletingNode;
    if (!node || busy) return;
    busy = true;
    try {
      if (node.kind === 'application')
        await api.deleteApplication(project.id, node.id);
      else if (node.kind === 'resource')
        await api.removeProjectTopologyResource(project.id, node.id);
      else if (node.kind === 'annotation')
        await api.deleteProjectTopologyAnnotation(project.id, node.id);
      else throw new Error('项目节点不可删除');
      deletingNode = null;
      selectedNodeID = '';
      await onRefresh();
      onNotice('拓扑节点已删除');
    } catch (error) {
      onError(error instanceof Error ? error.message : '删除拓扑节点失败');
    } finally {
      busy = false;
    }
  }
</script>

<svelte:window
  on:pointerdown={dismissDetailOnOutside}
  on:pointermove={(event) => {
    moveNode(event);
    movePan(event);
    moveConnection(event);
    moveDetailDrag(event);
  }}
  on:pointerup={(event) => {
    finishConnection(event);
    void finishNodeDrag();
    finishPan();
    finishDetailDrag();
  }}
  on:pointercancel={cancelConnection}
/>

<section
  class="topology-session"
  style:--topology-node-width={NODE_WIDTH + 'px'}
>
  <div
    class:editing={mode === 'edit'}
    class:configuring={configurationOpen}
    class:palette-collapsed={paletteCollapsed}
    class="topology-workspace"
  >
    {#if mode === 'edit'}
      <aside class="topology-palette" class:collapsed={paletteCollapsed}>
        <div class="topology-palette-title">
          {#if !paletteCollapsed}<div class="topology-palette-heading">
              <strong>组件</strong>
              <small>拖拽添加到画布</small>
            </div>{/if}
          <button
            class="icon-button topology-palette-toggle"
            type="button"
            aria-label={paletteCollapsed ? '展开组件列表' : '收起组件列表'}
            data-tooltip={paletteCollapsed ? '展开组件列表' : '收起组件列表'}
            on:click={() => (paletteCollapsed = !paletteCollapsed)}
            ><svelte:component
              this={paletteCollapsed ? PanelLeftOpen : PanelLeftClose}
              size={15}
            /></button
          >
        </div>
        {#if !paletteCollapsed}<details class="topology-palette-section" open>
            <summary
              ><span class="topology-palette-category-icon entity-tone"
                ><StickyNote size={15} /></span
              >通用</summary
            ><button
              class="topology-palette-leaf"
              type="button"
              draggable="true"
              data-tooltip="拖入画布新增实体"
              on:dragstart={(event) =>
                dragComponent(event, { kind: 'annotation' })}
              ><span class="topology-palette-category-icon entity-tone"
                ><StickyNote size={14} /></span
              ><span>实体</span></button
            >
          </details>
          <details class="topology-palette-section" open>
            <summary
              ><span class="topology-palette-category-icon application-tone"
                ><AppWindow size={15} /></span
              >应用</summary
            >
            {#each applicationRuntimes as runtime (runtime.kind)}
              {@const runtimeApps = applications.filter(
                (application) => application.runtime_kind === runtime.kind
              )}
              <details class="topology-palette-subsection">
                <summary
                  draggable="true"
                  data-tooltip={`拖入画布新增${runtime.label}`}
                  on:dragstart|stopPropagation={(event) =>
                    dragComponent(event, {
                      kind: 'application',
                      runtimeKind: runtime.kind
                    })}
                  ><span class="topology-palette-category-icon application-tone"
                    >{#if runtime.kind === 'virtual_machine'}<Server
                        size={14}
                      />{:else}<ResourceBrandIcon
                        resource={{
                          kind:
                            runtime.kind === 'containerized'
                              ? 'Docker'
                              : 'Kubernetes'
                        }}
                        size={14}
                      />{/if}</span
                  ><span>{runtime.label}</span><small
                    >{runtimeApps.length}</small
                  ></summary
                >
                {#each runtimeApps as application (application.id)}
                  {@const added = nodes.some(
                    (node) =>
                      node.kind === 'application' && node.id === application.id
                  )}
                  <button
                    class="topology-palette-item application"
                    disabled={added}
                    draggable={!added}
                    on:dragstart={(event) =>
                      dragComponent(event, {
                        kind: 'application',
                        id: application.id,
                        runtimeKind: runtime.kind
                      })}
                    ><span class="topology-palette-icon"
                      ><ApplicationRuntimeIcon
                        runtimeKind={application.runtime_kind}
                        size={16}
                        className="project-application-node-icon"
                      /></span
                    ><span
                      ><strong>{application.name}</strong><small
                        >{application.id}</small
                      ></span
                    ></button
                  >
                {/each}
              </details>
            {/each}
          </details>
          <details class="topology-palette-section" open>
            <summary
              ><span class="topology-palette-category-icon resource-tone"
                ><HardDrive size={15} /></span
              >资源</summary
            >
            {#each resourceKinds as kind (kind)}
              {@const kindResources = resources.filter(
                (resource) => resourceCategoryFor(resource) === kind
              )}
              <details class="topology-palette-subsection">
                <summary
                  draggable="true"
                  data-tooltip={`拖入画布新增${kind}资源`}
                  on:dragstart|stopPropagation={(event) =>
                    dragComponent(event, {
                      kind: 'resource',
                      resourceKind: kind
                    })}
                  ><span
                    class="topology-palette-category-icon resource-tone"
                    class:runtime-tone={resourceDomainFor(kind) === '运行时'}
                    ><ResourceBrandIcon
                      resource={{ kind }}
                      fallback={resourceCategoryIcon(kind)}
                      size={14}
                      brandOnly
                    /></span
                  ><span>{kind}</span><small>{kindResources.length}</small
                  ></summary
                >
                {#each kindResources as resource (resource.id)}
                  {@const added = nodes.some(
                    (node) =>
                      node.kind === 'resource' && node.id === resource.id
                  )}
                  {@const scopeType =
                    resourceScopeTypes[resource.id] ||
                    (resource.scope_id === project.scope.id ? 'project' : '')}
                  {@const scopeLabel =
                    scopeType === 'platform'
                      ? '平台'
                      : scopeType === 'team'
                        ? '团队'
                        : scopeType === 'project'
                          ? '项目'
                          : ''}
                  <button
                    class="topology-palette-item resource"
                    class:runtime-tone={resourceDomainFor(resource.kind) ===
                      '运行时'}
                    disabled={added}
                    draggable={!added}
                    on:dragstart={(event) =>
                      dragComponent(event, {
                        kind: 'resource',
                        id: resource.id,
                        resourceKind: kind
                      })}
                    ><span class="topology-palette-icon"
                      ><ResourceBrandIcon
                        {resource}
                        fallback={resourceCategoryIcon(kind)}
                        size={16}
                        brandOnly
                      /></span
                    ><span
                      ><strong>{resource.name}</strong><small
                        >{resource.form || kind}</small
                      ></span
                    >{#if scopeLabel}<ScopeLevelBadge
                        className="topology-scope-badge"
                        type={scopeType as 'platform' | 'team' | 'project'}
                        label={scopeLabel}
                      />{/if}</button
                  >
                {/each}
              </details>
            {/each}
          </details>
        {/if}
      </aside>
    {/if}

    <main
      bind:this={viewportElement}
      class="topology-canvas-wrap"
      on:pointerdown={beginPan}
      on:wheel={zoomCanvas}
      on:dragover|preventDefault
      on:drop={dropKind}
    >
      {#if loading}<div class="topology-state">正在加载项目拓扑…</div>
      {:else if !displayNodes.length && !pendingComponent}<div
          class="topology-state"
        >
          <MousePointer2 size={18} /><span
            >{mode === 'edit'
              ? '拖入应用、资源或实体，开始构建项目拓扑'
              : '项目还没有拓扑节点'}</span
          >
        </div>
      {:else}
        <div class="topology-legend">
          <span class="application-key"><i></i>应用</span><span
            class="runtime-key"><i></i>运行时</span
          ><span class="resource-key"><i></i>资源</span><span class="entity-key"
            ><i></i>实体</span
          >
        </div>
        <div class="topology-zoom-controls" aria-label="画布缩放">
          <button
            class="icon-button"
            type="button"
            data-tooltip="缩小"
            on:click={() => adjustZoom(-0.1)}><ZoomOut size={14} /></button
          ><span>{Math.round(zoom * 100)}%</span><button
            class="icon-button"
            type="button"
            data-tooltip="放大"
            on:click={() => adjustZoom(0.1)}><ZoomIn size={14} /></button
          ><button
            class="icon-button"
            type="button"
            data-tooltip="重置视图"
            on:click={resetViewport}><Maximize2 size={14} /></button
          >
        </div>
        <div
          class="topology-surface"
          style={`width:${canvasWidth}px;height:${canvasHeight}px;transform:translate(${pan.x}px,${pan.y}px) scale(${zoom});`}
        >
          <svg
            class="topology-edges"
            width={canvasWidth}
            height={canvasHeight}
            aria-hidden="true"
          >
            <defs>
              <marker
                id="topology-arrow"
                markerWidth="8"
                markerHeight="8"
                refX="0"
                refY="4"
                orient="auto"
                markerUnits="userSpaceOnUse"
              >
                <path
                  d="M0,0 L8,4 L0,8 z"
                  fill="context-stroke"
                  stroke="context-stroke"
                  stroke-width="0.4"
                  stroke-linejoin="round"
                />
              </marker>
            </defs>
            {#each displayEdges as edge (edge.id)}
              {@const faded =
                (selectedNode &&
                  !highlightedNodeIDs.has(edge.source_id) &&
                  !highlightedNodeIDs.has(edge.target_id)) ||
                (selectedEdge && selectedEdge.id !== edge.id) ||
                (hasSearch &&
                  !searchRelatedNodeIDs.has(edge.source_id) &&
                  !searchRelatedNodeIDs.has(edge.target_id))}
              <path
                role="button"
                tabindex="0"
                aria-label={`${edgeLabel(edge)}关系`}
                marker-end="url(#topology-arrow)"
                class:dimmed={faded}
                class:selected={activeEdgeID === edge.id}
                class={`edge-${edge.relation}`}
                d={edgePath(edge)}
                on:pointerenter={() => hoverEdge(edge)}
                on:pointerleave={scheduleHoverClear}
                on:click|stopPropagation={() => selectEdge(edge)}
                on:keydown={(event) => {
                  if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault();
                    selectEdge(edge);
                  }
                }}
              />
            {/each}
            {#if connectionSource && connectionPointer}{@const source =
                positions.get(connectionSource)}{#if source}<path
                  class="connection-preview"
                  d={pathToPointer(source, connectionPointer)}
                />{/if}{/if}
          </svg>
          {#each displayNodes as node (node.id)}
            {@const point = positions.get(node.id) ?? { x: 0, y: 0 }}
            {@const Icon = nodeIcon(node)}
            {@const application = applicationsByID.get(node.id)}
            {@const instances = nodeInstances(node, application)}
            {@const ownershipLevel = nodeOwnershipLevel(node)}
            {@const concreteType = nodeConcreteType(node, application)}
            {@const endpoint =
              node.kind === 'application'
                ? preferredInstanceEndpoint(instances)
                : nodeEndpoint(node) || '—'}
            {@const faded =
              (selectedNode && !highlightedNodeIDs.has(node.id)) ||
              (selectedEdge &&
                selectedEdge.source_id !== node.id &&
                selectedEdge.target_id !== node.id) ||
              (hasSearch && !searchRelatedNodeIDs.has(node.id))}
            <article
              data-topology-node={node.id}
              class="topology-node-card"
              class:application-node={node.kind === 'application'}
              class:resource-node={node.kind === 'resource' && !isRuntime(node)}
              class:runtime-node={isRuntime(node)}
              class:entity-node={node.kind === 'annotation'}
              class:dimmed={faded}
              class:selected={activeNodeID === node.id ||
                matchingApplicationIDs.has(node.id)}
              class:connection-target={connectionTargetID === node.id}
              class:dragging={nodeDrag?.id === node.id}
              style={`left:${point.x}px;top:${point.y}px;`}
              on:pointerover={(event) => hoverNode(event, node)}
              on:pointerleave={scheduleHoverClear}
              on:pointerdown={(event) => beginNodeDrag(event, node)}
            >
              <button
                class="topology-node-main"
                type="button"
                on:click={() => selectNode(node)}
                ><span class="topology-node-type-rail" aria-hidden="true"
                  ><span class="topology-node-type-label"
                    >{#each nodeCategoryLetters(nodeCategory(node)) as letter}<span
                        >{letter || '　'}</span
                      >{/each}</span
                  ></span
                ><span class="topology-node-copy"
                  ><span class="topology-node-row topology-node-primary"
                    ><span class="topology-node-title"
                      ><span class="topology-node-icon"
                        >{#if node.kind === 'application'}<ApplicationRuntimeIcon
                            runtimeKind={application?.runtime_kind ??
                              String(node.metadata?.runtime_kind ?? '')}
                            size={15}
                          />{:else if node.kind === 'resource'}<ResourceBrandIcon
                            resource={{ kind: node.resource_kind ?? 'Host' }}
                            fallback={resourceCategoryIcon(
                              node.resource_kind ?? 'Host'
                            )}
                            size={15}
                            brandOnly
                          />{:else}<Icon size={15} />{/if}</span
                      ><strong>{node.name}</strong></span
                    ><small class="topology-node-type-name"
                      >{concreteType}</small
                    ><ProjectNodeStatus
                      iconOnly
                      status={application?.status ??
                        String(node.metadata?.status ?? '')}
                      eventCount={node.kind === 'application'
                        ? applicationEventCounts[node.id]
                        : resourceEventCounts[node.id]}
                    /></span
                  ><span class="topology-node-row topology-node-secondary">
                    <small class="topology-node-object"
                      >{nodeScopeObjectName(node) || '—'}</small
                    >
                    <ScopeLevelBadge
                      className="topology-scope-badge"
                      type={nodeOwnershipBadgeType(node)}
                      label={ownershipLevel}
                    />
                  </span><span class="topology-node-divider" aria-hidden="true"
                  ></span>
                  <span class="topology-node-row topology-node-endpoints">
                    <small
                      class="topology-node-endpoint"
                      data-tooltip={endpoint === '—' || endpoint === '获取中…'
                        ? undefined
                        : endpoint}>{endpoint}</small
                    >
                    {#if node.kind === 'application'}<small
                        class="topology-node-instances"
                        ><span
                          class="topology-instance-count"
                          data-tooltip={instanceEndpointsTooltip(instances)}
                          >{instances.length}</span
                        > 个实例</small
                      >{/if}
                  </span></span
                ></button
              >
              {#if mode === 'edit'}
                {#each ['top', 'right', 'bottom', 'left'] as side}
                  <button
                    class={`topology-anchor anchor-${side}`}
                    data-topology-anchor={node.id}
                    type="button"
                    aria-label={`从${node.name}${side === 'top' ? '上方' : side === 'right' ? '右侧' : side === 'bottom' ? '下方' : '左侧'}连线`}
                    on:pointerdown|preventDefault|stopPropagation={(event) =>
                      beginConnection(event, node)}
                    on:click|stopPropagation><span></span></button
                  >
                {/each}
              {/if}
            </article>
          {/each}
          {#if pendingComponent && pendingPoint}
            {@const PendingIcon =
              pendingComponent.kind === 'application'
                ? AppWindow
                : pendingComponent.kind === 'resource'
                  ? HardDrive
                  : StickyNote}
            <article
              class="topology-node-card pending-node"
              class:application-node={pendingComponent.kind === 'application'}
              class:resource-node={pendingComponent.kind === 'resource'}
              class:entity-node={pendingComponent.kind === 'annotation'}
              aria-label={`${pendingTitle}，正在配置`}
              style={`left:${pendingPoint.x}px;top:${pendingPoint.y}px;`}
            >
              <div class="topology-node-main">
                <span class="topology-node-type-rail" aria-hidden="true"
                  ><span class="topology-node-type-label"
                    >{#each nodeCategoryLetters(pendingCategory) as letter}<span
                        >{letter || '　'}</span
                      >{/each}</span
                  ></span
                ><span class="topology-node-copy"
                  ><span class="topology-node-row topology-node-primary"
                    ><span class="topology-node-title"
                      ><span class="topology-node-icon"
                        >{#if pendingComponent.kind === 'application'}<ApplicationRuntimeIcon
                            runtimeKind={pendingComponent.runtimeKind ??
                              'virtual_machine'}
                            size={15}
                          />{:else}<PendingIcon size={15} />{/if}</span
                      ><strong>{pendingTitle}</strong></span
                    ></span
                  ><span class="topology-node-row topology-node-secondary"
                  ></span>
                  <span class="topology-node-divider" aria-hidden="true"></span>
                  <span class="topology-node-row topology-node-endpoints"
                  ></span></span
                >
              </div>
            </article>
          {/if}
          {#if connectionDraft && editingEdgeID}
            {@const sourceNode = nodes.find(
              (node) => node.id === connectionDraft?.sourceID
            )}
            {@const targetNode = nodes.find(
              (node) => node.id === connectionDraft?.targetID
            )}
            <div class="topology-link-config" style={connectionDraftStyle()}>
              <div class="link-config-head">
                <Link2 size={15} /><strong
                  >{editingEdgeID ? '编辑关联' : '创建关联'}</strong
                ><button
                  class="icon-button"
                  type="button"
                  aria-label="取消"
                  on:click={() => {
                    connectionDraft = null;
                    editingEdgeID = '';
                  }}><X size={14} /></button
                >
              </div>
              <p>
                {sourceNode?.name}
                <ArrowRight size={13} />
                {targetNode?.name}
              </p>
              {#if sourceNode?.kind === 'annotation' || targetNode?.kind === 'annotation'}<small
                  >记录当前项目与实体之间的外部依赖。</small
                >
              {:else if sourceNode?.kind === 'application' && targetNode?.kind === 'application'}<span
                  class="topology-connection-fixed-value">关系：依赖</span
                >
              {:else if sourceNode?.kind === 'application' && targetNode?.kind === 'resource'}{#if isRuntime(targetNode)}<small
                    class="topology-inline-warning"
                    >运行时绑定需要唯一定位实例，请通过应用向导完成预览校验。</small
                  >{:else}<small
                    >关联类型：{dependencyKindForResourceKind(
                      targetNode.resource_kind
                    )}</small
                  ><label
                    >对象信息<input
                      bind:value={edgeBinding}
                      placeholder="database=orders, schema=public"
                    /></label
                  >{/if}
              {:else if sourceNode?.kind === 'resource' && targetNode?.kind === 'resource'}<label
                  >关系<select bind:value={resourceRelationKind}
                    ><option value="depends_on">依赖</option><option
                      value="deployed_on">部署于</option
                    ><option value="contains">包含</option><option
                      value="observed_by">由其观测</option
                    ><option value="exposes">暴露</option></select
                  ></label
                >{/if}
              <button
                class="primary"
                type="button"
                disabled={busy ||
                  (sourceNode?.kind === 'application' &&
                    targetNode?.kind === 'resource' &&
                    isRuntime(targetNode))}
                on:click={saveConnection}
                ><Check size={14} />{editingEdgeID
                  ? '保存修改'
                  : '保存关联'}</button
              >
            </div>
          {/if}
          {#if selectedNode && !endpointTooltipActive}
            {@const app = applicationsByID.get(selectedNode.id)}
            {@const meta = selectedNode.metadata}
            {@const instances = nodeInstances(selectedNode, app)}
            {@const id = app?.id ?? String(meta?.id ?? '')}
            <aside
              class="topology-detail-float topology-node-detail"
              class:hover-detail={hoverDetailActive}
              bind:offsetHeight={nodeDetailHeight}
              style={detailFloatStyle(selectedNode, nodeDetailHeight)}
            >
              <header
                role="group"
                aria-label="拖动节点详情"
                on:pointerdown={(event) => beginDetailDrag(event, 'node')}
              >
                <span><CircleHelp size={15} /><strong>节点详情</strong></span
                ><button
                  class="icon-button topology-detail-close"
                  class:hidden={hoverDetailActive}
                  type="button"
                  aria-label="关闭详情"
                  disabled={hoverDetailActive}
                  on:click={closeNodeDetail}><X size={14} /></button
                >
              </header>
              <div class="topology-detail-identity">
                <strong
                  class="topology-detail-name"
                  data-tooltip={selectedNode.name}>{selectedNode.name}</strong
                >
                {#if selectedNode.kind === 'application' && id}<small
                    data-tooltip={id}>{id}</small
                  >{/if}
              </div>
              <small>{nodeType(selectedNode)}</small
              >{#if selectedNode.kind === 'annotation'}<dl>
                  <dt>项目</dt>
                  <dd>{String(meta?.project_name || '—')}</dd>
                  <dt>应用</dt>
                  <dd>
                    {String(meta?.application_name || '—')}
                  </dd>
                  <dt>端点</dt>
                  <dd>{nodeEndpoint(selectedNode) || '—'}</dd>
                  <dt>描述</dt>
                  <dd>{String(meta?.description || '—')}</dd>
                </dl>{:else if selectedNode.kind === 'application'}<dl>
                  <dt>项目</dt>
                  <dd>{selectedNode.project_name || project.name}</dd>
                  <dt>实例</dt>
                  <dd>{instances.length}</dd>
                  <dt>端点</dt>
                  <dd>
                    <ApplicationEndpoints {instances} />
                  </dd>
                  <dt>负责</dt>
                  <dd>
                    <small>技术</small>
                    {ownerNames(
                      app?.technical_owner_ids ?? meta?.technical_owner_ids,
                      userNames
                    )} <small aria-hidden="true">|</small> <small>运维</small>
                    {ownerNames(
                      app?.operations_owner_ids ?? meta?.operations_owner_ids,
                      userNames
                    )}
                  </dd>
                  <dt>标签</dt>
                  <dd>
                    <TagList
                      tags={labelTags(
                        (app?.labels ?? meta?.labels) as Application['labels']
                      )}
                      emptyText="—"
                    />
                  </dd>
                  <dt>状态</dt>
                  <dd>
                    {projectNodeStatusLabel(
                      app?.status ?? String(meta?.status ?? ''),
                      applicationEventCounts[selectedNode.id]
                    )}
                  </dd>
                  <dt>描述</dt>
                  <dd>
                    {app?.description || String(meta?.description || '—')}
                  </dd>
                </dl>{:else}<dl>
                  <dt>资源</dt>
                  <dd>
                    {selectedNode.resource_kind} · {String(
                      meta?.form || 'Direct'
                    )}
                  </dd>
                  <dt>端点</dt>
                  <dd>{nodeEndpoint(selectedNode) || '—'}</dd>
                  <dt>归属</dt>
                  <dd>{resourceOwnership(selectedNode)}</dd>
                  <dt>标签</dt>
                  <dd>
                    <TagList
                      tags={labelTags(meta?.labels as Application['labels'])}
                      emptyText="—"
                    />
                  </dd>
                  <dt>状态</dt>
                  <dd>
                    {projectNodeStatusLabel(
                      String(meta?.status ?? ''),
                      resourceEventCounts[selectedNode.id]
                    )}
                  </dd>
                </dl>{/if}{#if !hoverDetailActive && mode === 'edit' && ((selectedNode.kind === 'application' && selectedNode.project_id === project.id) || selectedNode.kind === 'annotation' || (selectedNode.kind === 'resource' && selectedNode.metadata?.topology_member))}<div
                  class="topology-detail-actions"
                  class:single-action={selectedNode.kind !== 'application'}
                >
                  {#if selectedNode.kind === 'application' && selectedNode.project_id === project.id}<button
                      class="primary topology-detail-action"
                      type="button"
                      on:click={() =>
                        onEditApplication(
                          selectedNode as unknown as Application
                        )}><Pencil size={13} />编辑</button
                    >{/if}<button
                    class="danger-button topology-detail-action"
                    type="button"
                    on:click={() => (deletingNode = selectedNode)}
                    ><Trash2 size={13} />移除</button
                  >
                </div>{/if}
            </aside>{/if}
          {#if selectedEdge}<aside
              class="topology-detail-float topology-edge-detail"
              style={edgeDetailFloatStyle(selectedEdge)}
              on:pointerenter={retainHoverDetail}
              on:pointerleave={scheduleHoverClear}
            >
              <header
                role="group"
                aria-label="拖动关系详情"
                on:pointerdown={(event) => beginDetailDrag(event, 'edge')}
              >
                <span><Link2 size={15} /><strong>关联详情</strong></span><button
                  class="icon-button topology-detail-close"
                  class:hidden={edgeDetailHoverOnly}
                  type="button"
                  aria-label="关闭详情"
                  disabled={edgeDetailHoverOnly}
                  on:click={closeEdgeDetail}><X size={14} /></button
                >
              </header>
              <strong class="topology-detail-name"
                >{nodes.find((node) => node.id === selectedEdge?.source_id)
                  ?.name} → {nodes.find(
                  (node) => node.id === selectedEdge?.target_id
                )?.name}</strong
              ><small>{edgeLabel(selectedEdge)}</small>
              <div class="topology-edge-detail-fields">
                {#each edgeDetailEntries(selectedEdge) as entry (entry)}
                  <code>{entry}</code>
                {:else}<small>未填写关联字段</small>{/each}
              </div>
              {#if !edgeDetailHoverOnly && mode === 'edit'}<div
                  class="topology-detail-actions"
                >
                  <button
                    class="primary topology-detail-action"
                    type="button"
                    disabled={!canEditEdge(selectedEdge) || busy}
                    on:click={() => editEdge(selectedEdge)}
                    ><Pencil size={13} />编辑</button
                  ><button
                    class="danger-button topology-detail-action"
                    type="button"
                    on:click={() => removeEdge(selectedEdge)}
                    disabled={busy}><Trash2 size={14} />移除</button
                  >
                </div>{/if}
            </aside>{/if}
        </div>
      {/if}
    </main>
  </div>
</section>

{#if deletingNode}<DeleteConfirmationDialog
    title={deletingNode.kind === 'application'
      ? `删除应用“${deletingNode.name}”？`
      : deletingNode.kind === 'resource'
        ? `从拓扑移除资源“${deletingNode.name}”？`
        : `删除实体“${deletingNode.name}”？`}
    name={deletingNode.name}
    description={deletingNode.kind === 'application'
      ? '将删除该应用及其实例、资源关联和应用依赖。'
      : deletingNode.kind === 'resource'
        ? '仅移除此项目拓扑中的资源引用，不会删除资源本身。'
        : '将删除此未纳管实体及其拓扑关系。'}
    impact={deletingNode.kind === 'application'
      ? '此操作不可撤销。'
      : '此操作只影响当前项目拓扑。'}
    {busy}
    onCancel={() => (deletingNode = null)}
    onConfirm={confirmRemoveNode}
  />{/if}

<style>
  .topology-session {
    min-width: 0;
    height: 100%;
  }
  .topology-workspace {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    min-height: 520px;
    height: calc(100vh - 300px);
    max-height: 760px;
    overflow: hidden;
  }
  .topology-workspace.editing {
    grid-template-columns: 205px minmax(0, 1fr);
  }
  .topology-workspace.editing.palette-collapsed {
    grid-template-columns: 40px minmax(0, 1fr);
  }
  .topology-workspace.configuring .topology-palette {
    opacity: 0.5;
    pointer-events: none;
  }
  .topology-palette {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 8px 12px 12px;
    border-right: 1px solid var(--theme-divider);
    background: var(--theme-bg-subtle);
  }
  .topology-palette-title {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 0 2px 4px;
  }
  .topology-palette-heading {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
  }
  .topology-palette-toggle {
    flex: none;
    transform: translateX(3px);
  }
  .icon-button.topology-palette-toggle:is(
      :hover,
      :focus,
      :active,
      :focus-visible
    ) {
    color: var(--theme-success);
    background: transparent;
    border: 0;
    outline: none;
    box-shadow: none;
  }
  .topology-palette.collapsed {
    align-items: center;
    padding: 8px 3px;
  }
  .topology-palette.collapsed .topology-palette-title {
    justify-content: center;
    padding: 0;
  }
  .topology-palette-title strong {
    font-size: 12px;
  }
  .topology-palette-title small,
  .topology-palette-empty {
    color: var(--theme-fg-muted);
    font-size: 9px;
    line-height: 1.2;
  }
  .topology-palette-section,
  .topology-palette-subsection {
    display: grid;
    gap: 5px;
    min-width: 0;
  }
  .topology-palette-subsection {
    margin-left: 8px;
  }
  .topology-palette-section > summary,
  .topology-palette-subsection > summary {
    display: flex;
    align-items: center;
    gap: 7px;
    min-height: 28px;
    padding: 4px;
    color: var(--theme-fg-strong);
    background: transparent;
    border-radius: 4px;
    border: 0;
    cursor: pointer;
    list-style: none;
    outline: none;
    box-shadow: none;
  }
  .topology-palette-section > summary:is(:hover, :focus-visible, :active),
  .topology-palette-subsection > summary:is(:hover, :focus-visible, :active) {
    background: transparent;
    border: 0;
    outline: none;
    box-shadow: none;
  }
  .topology-palette-section > summary::-webkit-details-marker,
  .topology-palette-subsection > summary::-webkit-details-marker {
    display: none;
  }
  .topology-palette-section > summary::after,
  .topology-palette-subsection > summary::after {
    flex: none;
    margin-left: auto;
    margin-right: -8px;
    color: var(--theme-fg-muted);
    content: '▸';
    font-size: 12px;
    line-height: 1;
  }
  .topology-palette-section
    > summary:is(:hover, :focus-visible, :active)::after,
  .topology-palette-subsection
    > summary:is(:hover, :focus-visible, :active)::after,
  .topology-palette-section[open] > summary::after,
  .topology-palette-subsection[open] > summary::after {
    color: var(--theme-success);
  }
  .topology-palette-subsection > summary::after {
    margin-left: 4px;
  }
  .topology-palette-section[open] > summary::after,
  .topology-palette-subsection[open] > summary::after {
    content: '▾';
  }
  .topology-palette-section > summary {
    font-size: 11px;
  }
  .topology-palette-subsection > summary {
    color: var(--theme-fg-muted);
    font-size: 10px;
  }
  .topology-palette-subsection > summary[draggable='true'] {
    cursor: grab;
  }
  .topology-palette-subsection > summary[draggable='true']:active {
    cursor: grabbing;
  }
  .topology-palette-subsection > summary small {
    margin-left: auto;
    color: var(--theme-fg-subtle);
  }
  .topology-palette-subsection > .topology-palette-item {
    width: calc(100% - 10px);
    margin-left: 10px;
  }
  .topology-palette-category-icon,
  .topology-palette-icon {
    display: grid;
    flex: none;
    place-items: center;
    width: 22px;
    height: 22px;
    color: var(--topology-tone, var(--theme-fg-muted));
    background: transparent;
    border: 0;
  }
  .topology-palette-category-icon {
    width: 16px;
    height: 18px;
  }
  .topology-palette-category-icon :global(svg [fill]:not([fill='none'])),
  .topology-palette-icon :global(svg [fill]:not([fill='none'])) {
    fill: currentColor;
  }
  .topology-palette-category-icon.application-tone,
  .topology-palette-item.application {
    --topology-tone: var(--theme-action);
  }
  .topology-palette-category-icon.resource-tone,
  .topology-palette-item.resource {
    --topology-tone: var(--theme-topology-resource);
  }
  .topology-palette-category-icon.runtime-tone,
  .topology-palette-item.runtime-tone {
    --topology-tone: var(--theme-runtime);
  }
  .topology-palette-category-icon.entity-tone,
  .topology-palette-item.entity {
    --topology-tone: var(--theme-warning);
  }
  .topology-palette-item {
    --topology-tone: var(--theme-accent);
    display: inline-flex;
    align-items: center;
    gap: 7px;
    width: 100%;
    min-height: 40px;
    padding: 6px 8px;
    color: var(--theme-fg);
    text-align: left;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border);
    border-left: 3px solid var(--topology-tone);
    border-radius: 5px;
    cursor: grab;
  }
  .topology-palette-item > span:not(.topology-palette-icon) {
    display: grid;
    flex: 1;
    min-width: 0;
    gap: 2px;
  }
  .topology-palette-item strong,
  .topology-palette-item small {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .topology-palette-item strong {
    font-size: 11px;
  }
  .topology-palette-item small {
    color: var(--theme-fg-muted);
    font-size: 10px;
  }
  .topology-palette-item:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
  .topology-palette-item.application {
    --topology-tone: var(--theme-action);
  }
  .topology-palette-item.resource {
    --topology-tone: var(--theme-topology-resource);
  }
  .topology-palette-item.runtime-tone {
    --topology-tone: var(--theme-runtime);
  }
  .topology-palette-item.entity {
    --topology-tone: var(--theme-warning);
  }
  :global(.topology-palette .entity-icon),
  :global(.topology-node-icon .entity-icon) {
    width: auto;
    height: auto;
    color: var(--topology-tone, var(--theme-fg-muted));
    background: transparent;
    border: 0;
    border-radius: 0;
  }
  .topology-canvas-wrap {
    position: relative;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
    background: var(--theme-bg-page);
    touch-action: none;
  }
  .topology-legend {
    position: absolute;
    z-index: 5;
    top: 12px;
    left: 14px;
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    color: var(--theme-fg-muted);
    font-size: 10px;
    pointer-events: none;
  }
  .topology-legend span {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .topology-legend i {
    width: 7px;
    height: 7px;
    border-radius: 50%;
  }
  .topology-legend .application-key i {
    background: var(--theme-action);
  }
  .topology-legend .runtime-key i {
    background: var(--theme-runtime);
  }
  .topology-legend .resource-key i {
    background: var(--theme-topology-resource);
  }
  .topology-legend .entity-key i {
    background: var(--theme-warning);
  }
  .topology-zoom-controls {
    position: absolute;
    z-index: 6;
    right: 12px;
    bottom: 12px;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    box-shadow: var(--theme-shadow-soft);
  }
  .topology-zoom-controls span {
    min-width: 38px;
    color: var(--theme-fg-muted);
    font-size: 10px;
    text-align: center;
  }
  .topology-surface {
    position: absolute;
    inset: 0 auto auto 0;
    transform-origin: 0 0;
  }
  .topology-edges {
    position: absolute;
    inset: 0;
    overflow: visible;
    pointer-events: none;
  }
  .topology-edges path {
    --topology-edge-color: var(--theme-topology-edge);
    fill: none;
    stroke: var(--topology-edge-color);
    stroke-width: 2;
    pointer-events: stroke;
    cursor: pointer;
    outline: none;
    transition:
      opacity 0.16s,
      filter 0.16s;
  }
  .topology-edges path.edge-external_dependency {
    stroke-dasharray: 5 4;
  }
  .topology-edges path:focus {
    outline: none;
  }
  .topology-edges path.selected {
    stroke-width: 1.8;
    filter: drop-shadow(0 0 2px var(--topology-edge-color));
  }
  .topology-edges .dimmed,
  .topology-node-card.dimmed {
    opacity: 0.2;
  }
  .topology-edges .connection-preview {
    stroke: var(--theme-action);
    stroke-width: 2;
    stroke-dasharray: 8 5;
    filter: drop-shadow(0 0 1px var(--theme-action));
    pointer-events: none;
  }
  .topology-node-card {
    --topology-tone: var(--theme-accent);
    --topology-border: var(--theme-border);
    --topology-selected: var(--theme-topology-app-selected);
    --topology-divider: var(--theme-topology-app-divider);
    --topology-anchor: var(--theme-topology-app-anchor);
    position: absolute;
    z-index: 1;
    display: flex;
    align-items: center;
    width: var(--topology-node-width);
    height: 72px;
    overflow: hidden;
    border: 1px solid var(--topology-border);
    border-radius: 5px;
    background: var(--topology-background);
    box-shadow: var(--theme-shadow-soft);
  }
  .topology-workspace.editing .topology-node-card {
    cursor: grab;
  }
  .topology-node-card.dragging {
    z-index: 4;
    cursor: grabbing;
  }
  .topology-node-card.application-node {
    --topology-tone: var(--theme-action);
    --topology-background: var(--theme-topology-app-bg);
    --topology-border: var(--theme-topology-app-border);
    --topology-selected: var(--theme-topology-app-selected);
    --topology-divider: var(--theme-topology-app-divider);
    --topology-anchor: var(--theme-topology-app-anchor);
  }
  .topology-node-card.runtime-node {
    --topology-tone: var(--theme-runtime);
    --topology-background: var(--theme-topology-runtime-bg);
    --topology-border: var(--theme-topology-runtime-border);
    --topology-selected: var(--theme-topology-runtime-selected);
    --topology-divider: var(--theme-topology-runtime-divider);
    --topology-anchor: var(--theme-topology-runtime-anchor);
  }
  .topology-node-card.resource-node {
    --topology-tone: var(--theme-topology-resource);
    --topology-background: var(--theme-topology-resource-bg);
    --topology-border: var(--theme-topology-resource-border);
    --topology-selected: var(--theme-topology-resource-selected);
    --topology-divider: var(--theme-topology-resource-divider);
    --topology-anchor: var(--theme-topology-resource-anchor);
  }
  .topology-node-card.entity-node {
    --topology-tone: var(--theme-warning);
    --topology-background: var(--theme-topology-entity-bg);
    --topology-border: var(--theme-topology-entity-border);
    --topology-selected: var(--theme-topology-entity-selected);
    --topology-divider: var(--theme-topology-entity-divider);
    --topology-anchor: var(--theme-topology-entity-anchor);
  }
  .topology-node-card.pending-node {
    border: 1px dashed var(--topology-border);
    opacity: 0.62;
    box-shadow: none;
    pointer-events: none;
  }
  .topology-node-card.selected {
    box-shadow:
      0 0 0 2px var(--topology-selected),
      var(--theme-shadow-soft);
  }
  .topology-node-main {
    display: flex;
    align-items: center;
    gap: 5px;
    width: 100%;
    min-width: 0;
    height: 100%;
    padding: 0 7px 0 0;
    color: var(--theme-fg);
    text-align: left;
    background: transparent;
    border: 0;
    cursor: inherit;
  }
  .topology-node-type-rail {
    display: flex;
    align-self: stretch;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 22px;
    color: var(--theme-bg-raised);
    background: var(--topology-tone);
  }
  .topology-node-type-label {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    height: 3em;
    font-size: 10px;
    font-weight: 700;
    line-height: 1;
  }
  .topology-node-type-label span {
    display: block;
    width: 1em;
    height: 1em;
  }
  .topology-node-icon {
    display: grid;
    flex: none;
    place-items: center;
    width: 25px;
    height: 25px;
    color: var(--topology-tone);
  }
  .topology-node-copy {
    display: grid;
    grid-template-rows: 25px 20px 1px minmax(0, 1fr);
    align-self: stretch;
    min-width: 0;
    flex: 1;
    padding: 4px 0;
  }
  .topology-node-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 5px;
    min-width: 0;
  }
  .topology-node-primary,
  .topology-node-secondary,
  .topology-node-endpoints {
    min-height: 0;
  }
  .topology-node-primary {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
    column-gap: 5px;
  }
  .topology-node-secondary {
    padding-left: 0;
    padding-bottom: 4px;
    transform: translateY(-1px);
  }
  .topology-node-endpoints {
    padding-left: 0;
  }
  .topology-node-primary :global(.project-node-status) {
    width: 12px;
    min-width: 12px;
    justify-content: center;
    gap: 0;
    transform: translateY(-3px);
  }
  .topology-node-divider {
    background: linear-gradient(
      90deg,
      transparent,
      var(--topology-divider),
      transparent
    );
  }
  .topology-node-title {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }
  .topology-node-title strong {
    min-width: 0;
    flex: 1 1 auto;
  }
  .topology-node-type-name {
    min-width: 0;
    max-width: 76px;
    color: var(--theme-fg-muted);
    font-size: 8px;
    text-align: right;
    transform: translateY(-2px);
  }
  .topology-node-copy strong,
  .topology-node-copy small {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .topology-node-copy strong {
    font-size: 10px;
  }
  .topology-node-copy small {
    color: var(--theme-fg-muted);
    font-size: 9px;
  }
  .topology-node-object,
  .topology-node-endpoint {
    min-width: 0;
  }
  .topology-node-object {
    flex: 1 1 0;
  }
  .topology-node-instances {
    flex: none;
  }
  .topology-instance-count {
    color: var(--theme-icon-fg);
    text-decoration: underline;
    text-underline-offset: 2px;
    cursor: help;
  }
  :global(.topology-scope-badge) {
    min-height: 16px;
    padding: 1px 4px;
    font-size: 8px;
  }
  .topology-anchor {
    position: absolute;
    z-index: 3;
    display: grid;
    place-items: center;
    width: 16px;
    height: 16px;
    padding: 0;
    background: transparent;
    border: 0;
    cursor: crosshair;
    opacity: 0;
  }
  .topology-anchor span {
    width: 8px;
    height: 8px;
    background: var(--topology-tone);
    border: 1px solid var(--theme-bg-raised);
    border-radius: 50%;
    box-shadow: 0 0 0 1px var(--topology-anchor);
  }
  .anchor-top {
    top: -8px;
    left: 50%;
    transform: translateX(-50%);
  }
  .anchor-right {
    top: 50%;
    right: -8px;
    transform: translateY(-50%);
  }
  .anchor-bottom {
    bottom: -8px;
    left: 50%;
    transform: translateX(-50%);
  }
  .anchor-left {
    top: 50%;
    left: -8px;
    transform: translateY(-50%);
  }
  .topology-node-card:hover .topology-anchor,
  .topology-node-card.connection-target .topology-anchor,
  .topology-anchor:focus {
    opacity: 1;
  }
  .topology-node-card.connection-target .topology-anchor span {
    box-shadow: 0 0 0 2px var(--topology-anchor);
  }
  .topology-state {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    min-height: 360px;
    color: var(--theme-fg-muted);
    font-size: 12px;
    text-align: center;
  }
  .topology-detail-float,
  .topology-link-config {
    position: absolute;
    z-index: 8;
    display: grid;
    gap: 8px;
    width: 280px;
    padding: 12px;
    color: var(--theme-fg);
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border-strong);
    border-radius: 6px;
    box-shadow: var(--theme-shadow-soft);
  }
  .topology-detail-float header,
  .link-config-head,
  .topology-detail-float header span {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .topology-detail-float header {
    position: relative;
    min-height: 22px;
    padding-right: 24px;
    cursor: move;
    user-select: none;
  }
  .topology-detail-close {
    position: absolute;
    top: -5px;
    right: -5px;
    width: 24px;
    height: 24px;
  }
  .topology-detail-close.hidden {
    visibility: hidden;
  }
  .topology-detail-float.hover-detail {
    pointer-events: none;
  }
  .topology-node-detail {
    overflow: auto;
    align-content: start;
  }
  .topology-detail-float header span {
    justify-content: flex-start;
    color: var(--theme-fg-muted);
  }
  .topology-detail-float header strong,
  .link-config-head strong {
    color: var(--theme-fg);
    font-size: 12px;
  }
  .topology-detail-identity {
    display: flex;
    align-items: baseline;
    gap: 6px;
    min-width: 0;
  }
  .topology-detail-identity small {
    max-width: 48%;
  }
  .topology-detail-name,
  .topology-detail-identity small {
    overflow: hidden;
    font-size: 13px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .topology-edge-detail-fields {
    display: grid;
    gap: 3px;
    min-width: 0;
  }
  .topology-edge-detail-fields code {
    overflow-wrap: anywhere;
    color: var(--theme-fg-muted);
    font-size: 10px;
    line-height: 1.45;
  }
  .topology-detail-float > small,
  .topology-detail-identity small,
  .topology-detail-float dd small,
  .topology-link-config small {
    color: var(--theme-fg-muted);
    font-size: 10px;
    line-height: 1.45;
  }
  .topology-detail-float dl {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr);
    gap: 6px 8px;
    margin: 2px 0;
    font-size: 10px;
  }
  .topology-detail-float dt {
    color: var(--theme-fg-muted);
  }
  .topology-detail-float dd {
    overflow-wrap: anywhere;
    margin: 0;
  }
  .topology-detail-actions {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
  }
  .topology-detail-actions.single-action {
    display: flex;
    justify-content: flex-end;
  }
  .topology-detail-actions.single-action .topology-detail-action {
    width: auto;
    min-width: 88px;
  }
  .topology-detail-action,
  .topology-link-config .primary {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 7px;
    width: 100%;
    min-height: 30px;
    font-size: 11px;
  }
  .topology-link-config p {
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0;
    font-size: 11px;
  }
  .topology-link-config label {
    display: grid;
    gap: 4px;
    color: var(--theme-fg-muted);
    font-size: 10px;
  }
  .topology-link-config input,
  .topology-link-config select {
    width: 100%;
    min-height: 30px;
    padding: 5px 7px;
    color: var(--theme-fg);
    background: var(--theme-bg-input);
    border: 1px solid var(--theme-border-strong);
    border-radius: 4px;
  }
  .topology-inline-warning {
    color: var(--theme-warning) !important;
  }
  .topology-palette-leaf {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    min-height: 28px;
    margin-left: 8px;
    padding: 4px;
    color: var(--theme-fg-muted);
    text-align: left;
    background: transparent;
    border: 0;
    font-size: 11px;
    cursor: grab;
  }
  .topology-palette-leaf:active {
    cursor: grabbing;
  }
  @media (max-width: 780px) {
    .topology-workspace.editing {
      grid-template-columns: 1fr;
      height: auto;
      max-height: none;
    }
    .topology-workspace.editing.palette-collapsed {
      grid-template-columns: 1fr;
    }
    .topology-palette {
      max-height: 165px;
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      border-right: 0;
      border-bottom: 1px solid var(--theme-divider);
    }
    .topology-palette-title {
      grid-column: 1/-1;
    }
    .topology-palette.collapsed {
      display: block;
      width: 100%;
      height: 38px;
      max-height: 38px;
      box-sizing: border-box;
      padding: 6px 8px;
    }
    .topology-palette.collapsed .topology-palette-title {
      justify-content: flex-end;
    }
    .topology-canvas-wrap {
      min-height: 520px;
    }
  }
</style>
