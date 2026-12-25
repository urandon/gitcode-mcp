<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte';
  import { Maximize2, Minimize2, Search } from '@lucide/svelte';
  import { select } from 'd3-selection';
  import { forceCenter, forceCollide, forceLink, forceManyBody, forceSimulation, forceX, forceY, type SimulationLinkDatum, type SimulationNodeDatum } from 'd3-force';
  import { zoom, zoomIdentity, type ZoomBehavior, type ZoomTransform } from 'd3-zoom';
  import { collapseCommentGraph, COMMENT_KINDS } from './commentCollapse';
  import { convexHull, detectCommunities } from './graphCommunities';
  import {
    TIME_FIELD_ALPHA,
    allocateTimelineLaneHeights,
    createdAtMs,
    formatTimelineDate,
    formatTimelineTick,
    graphNodeFill,
    hilbertIndexToXY,
    hilbertSideForCount,
    lifecycleClass,
    nodeShape,
    orderByCreation,
    timeFieldCss,
    timeFieldRgb,
    timelineLaneHeaderHeight,
    updatedAtMs,
    type LifecycleClass,
    type TimedGraphNode,
  } from './graphTime';

  interface Props {
    cacheRef: string;
    repoId: string;
    csrfToken: string;
    lastSync?: string;
    onOpenMaintenance: () => void;
    focusMode?: boolean;
    onFocusChange?: (focused: boolean) => void;
  }

  interface GraphFacet {
    name: string;
    count: number;
  }

  interface GraphCounts {
    nodes: number;
    edges: number;
    self_mentions: number;
    nodes_by_kind: GraphFacet[];
    edges_by_type: GraphFacet[];
    edges_by_origin: GraphFacet[];
    mention_backfill: string;
    mention_backfill_scanned: number;
    mention_backfill_limited: number;
  }

  interface GraphNode extends TimedGraphNode {
    title: string;
    path: string;
  }

  interface GraphEdge {
    source_id: string;
    target_id: string;
    source_kind: string;
    edge_type: string;
    origin: string;
    weight?: number;
  }

  interface GraphPayload {
    schema_version: string;
    repo_id: string;
    revision: string;
    generated_at: string;
    mode: string;
    state: string;
    counts: GraphCounts;
    nodes?: GraphNode[];
    edges?: GraphEdge[];
    next_cursor?: string;
  }

  interface DrawNode extends GraphNode, SimulationNodeDatum {
    degree: number;
    uniqueNeighborDegree: number;
    mentionIn: number;
    mentionOut: number;
    storedIn: number;
    storedOut: number;
    radius: number;
    baseRadius: number;
    x: number;
    y: number;
  }

  interface Incident {
    edge: GraphEdge;
    otherId: string;
    direction: 'in' | 'out';
  }

  interface NeighborGroup {
    node: DrawNode;
    relations: string[];
  }

  const CORE_KINDS = new Set(['issue', 'pull_request', 'milestone']);
  const DEFAULT_LAYERS: Record<string, boolean> = { mention: true, parent: true, milestone: true };
  const KIND_META: Record<string, { label: string }> = {
    issue: { label: 'issue' },
    pull_request: { label: 'pull request' },
    milestone: { label: 'milestone' },
    issue_comment: { label: 'issue comment' },
    pr_comment: { label: 'PR comment' },
    wiki: { label: 'wiki' },
    label: { label: 'label' },
  };
  const EDGE_COLORS: Record<string, string> = { mention: '#6d85a0', parent: '#8f75b2', milestone: '#26836a' };
  const LAYER_ORDER = ['mention', 'parent', 'milestone'];
  const PAGED_NODE_LIMIT = 2000;
  const PAGED_EDGE_LIMIT = 5000;
  const LABEL_LIMIT = 14;
  const COMPONENT_CELL = 34;
  const COMPONENT_GAP = 72;
  const EDA_CELL = 42;
  const EDA_NODE_LIMIT = 2000;
  const TIME_FIELD_LEGEND_STOPS = Array.from({ length: 9 }, (_, index) => {
    const [red, green, blue] = timeFieldRgb(index / 8);
    return `rgb(${red}, ${green}, ${blue})`;
  });

  type LayoutMode = 'components' | 'force' | 'eda' | 'clustered' | 'timeline' | 'hilbert';

  interface TimelineLaneVisual {
    key: LifecycleClass;
    label: string;
    detail: string;
    top: number;
    bottom: number;
    count: number;
  }

  interface TimelineLayoutVisual {
    kind: 'timeline';
    canvasWidth: number;
    left: number;
    right: number;
    top: number;
    bottom: number;
    scaleMin: number;
    scaleMax: number;
    minTime: number;
    maxTime: number;
    lanes: TimelineLaneVisual[];
    ticks: Array<{ time: number; label: string }>;
  }

  interface HilbertLayoutVisual {
    kind: 'hilbert';
    side: number;
    left: number;
    top: number;
    box: number;
    step: number;
    block: number;
    blockSize: number;
    field: number[];
  }

  type TimeLayoutVisual = TimelineLayoutVisual | HilbertLayoutVisual;

  interface GraphBounds {
    minX: number;
    minY: number;
    maxX: number;
    maxY: number;
  }

  let { cacheRef, repoId, csrfToken, lastSync = '', onOpenMaintenance, focusMode = false, onFocusChange = () => {} }: Props = $props();

  let phase = $state<'loading' | 'paging' | 'layout' | 'ready' | 'empty' | 'error'>('loading');
  let loadError = $state('');
  let progress = $state('');
  let notice = $state('');
  let payload = $state.raw<GraphPayload | null>(null);
  let allNodes = $state.raw<DrawNode[]>([]);
  let edgeList = $state.raw<GraphEdge[]>([]);
  let byId = $state.raw(new Map<string, DrawNode>());
  let adjacency = $state.raw(new Map<string, Incident[]>());
  let selectedId = $state<string | null>(null);
  let hoveredId = $state<string | null>(null);
  let scope = $state<'core' | 'all' | 'ego'>('core');
  let kindFilter = $state('');
  let layers = $state<Record<string, boolean>>({ ...DEFAULT_LAYERS });
  let searchText = $state('');
  let labelsShown = $state(0);
  let layoutMode = $state<LayoutMode>('force');
  let clusterHulls: Array<{ points: Array<{ x: number; y: number }>; hue: number }> = [];
  let clusterByNode: Map<string, number> = new Map();
  let forceSnapshot: Map<string, { x: number; y: number }> = new Map();
  let forceLayoutRuns = $state(0);
  let layoutNotice = $state('');
  let timeLayout = $state.raw<TimeLayoutVisual | null>(null);
  let fitBounds = $state.raw<GraphBounds | null>(null);
  let edaRequestSequence = 0;
  let edaRequestController: AbortController | null = null;
  let collapseComments = $state(true);
  let commentStats = $state({ removed: 0, derived: 0 });
  let rawNodes: GraphNode[] = [];
  let rawEdges: GraphEdge[] = [];
  let neighborLimit = $state(40);
  let liveMessage = $state('');
  let zoomPercent = $state(100);
  let keyCandidate = $state(-1);
  let canvas = $state<HTMLCanvasElement | null>(null);
  let stage = $state<HTMLDivElement | null>(null);
  let searchInput = $state<HTMLInputElement | null>(null);
  let zoomBehavior: ZoomBehavior<HTMLCanvasElement, unknown> | undefined;
  let transform: ZoomTransform = zoomIdentity;
  let userAdjustedView = false;
  let width = 0;
  let height = 0;
  let lastResizeWidth = 0;
  let lastResizeHeight = 0;
  let resizeLayoutTimer: number | undefined;
  let dpr = 1;
  let gestureStartScale = 1;
  let gestureStartZoom = 1;
  let drawQueued = false;
  let loadSequence = 0;
  let loadKey = '';
  let activeRequest: AbortController | undefined;
  let destroyed = false;

  const numberFormat = new Intl.NumberFormat();
  const num = (value: number) => numberFormat.format(value || 0);
  const humanTime = (value: string) => {
    const date = new Date(value);
    return Number.isNaN(date.valueOf()) ? value : date.toLocaleString();
  };

  let counts = $derived(payload?.counts);
  let selectedNode = $derived(selectedId ? byId.get(selectedId) ?? null : null);
  let hoveredNode = $derived(hoveredId ? byId.get(hoveredId) ?? null : null);
  let layerNames = $derived.by(() => {
    const keys = Object.keys(layers);
    return [...LAYER_ORDER.filter((name) => keys.includes(name)), ...keys.filter((name) => !LAYER_ORDER.includes(name)).sort()];
  });
  let kindOptions = $derived((payload?.counts.nodes_by_kind ?? []).filter((option) =>
    !collapseComments || !COMMENT_KINDS.has(option.name)));
  let coreCount = $derived(allNodes.filter((node) => CORE_KINDS.has(node.kind)).length);
  let searchResults = $derived.by(() => {
    const query = searchText.trim().toLowerCase();
    if (!query) return [];
    const matches = allNodes.filter((node) =>
      node.id.toLowerCase().includes(query) || (node.title || '').toLowerCase().includes(query));
    return matches
      .sort((a, b) => {
        const aExact = a.id.toLowerCase() === query ? 0 : 1;
        const bExact = b.id.toLowerCase() === query ? 0 : 1;
        if (aExact !== bExact) return aExact - bExact;
        if (a.degree !== b.degree) return b.degree - a.degree;
        return a.id.localeCompare(b.id);
      })
      .slice(0, 10);
  });
  let visibleNodeIds = $derived.by(() => {
    if (scope === 'ego' && selectedId) {
      const visible = new Set<string>([selectedId]);
      for (const incident of adjacency.get(selectedId) ?? []) {
        if (layers[incident.edge.edge_type] && incident.otherId !== selectedId) visible.add(incident.otherId);
      }
      if (kindFilter) {
        for (const id of [...visible]) {
          if (id !== selectedId && byId.get(id)?.kind !== kindFilter) visible.delete(id);
        }
      }
      return visible;
    }
    const base = scope === 'core' ? allNodes.filter((node) => CORE_KINDS.has(node.kind)) : allNodes;
    return new Set((kindFilter ? base.filter((node) => node.kind === kindFilter) : base).map((node) => node.id));
  });
  let visibleNodes = $derived.by(() => allNodes.filter((node) => visibleNodeIds.has(node.id)));
  let visibleEdges = $derived.by(() => edgeList.filter((edge) =>
    edge.source_id !== edge.target_id &&
    layers[edge.edge_type] !== false &&
    visibleNodeIds.has(edge.source_id) &&
    visibleNodeIds.has(edge.target_id)));
  let visibleLayerCounts = $derived.by(() => {
    const result: Record<string, number> = {};
    for (const edge of visibleEdges) result[edge.edge_type] = (result[edge.edge_type] ?? 0) + 1;
    return result;
  });
  let hiddenEnabledLayers = $derived.by(() => layerNames.filter((name) =>
    layers[name] !== false && layerCount(name) > 0 && (visibleLayerCounts[name] ?? 0) === 0));
  let parentEdgesAreCommentSourced = $derived.by(() => {
    if (!payload) return false;
    const parents = rawEdges.filter((edge) => edge.edge_type === 'parent');
    if (parents.length === 0) return false;
    const kinds = new Map(rawNodes.map((node) => [node.id, node.kind]));
    return parents.every((edge) => COMMENT_KINDS.has(kinds.get(edge.source_id) ?? ''));
  });
  let lifecycleCounts = $derived.by(() => {
    const result: Record<LifecycleClass, number> = { 'non-terminal': 0, terminal: 0, unknown: 0 };
    for (const node of visibleNodes) result[lifecycleClass(node)] += 1;
    return result;
  });
  let statusCounts = $derived.by(() => {
    const result: Record<string, number> = {};
    for (const node of visibleNodes) {
      const status = node.status.trim().toLowerCase() || 'unknown';
      result[status] = (result[status] ?? 0) + 1;
    }
    return result;
  });
  let visibleTimeRange = $derived.by(() => {
    const times = visibleNodes.map((node) => createdAtMs(node)).filter((value): value is number => value !== null);
    return times.length ? { min: Math.min(...times), max: Math.max(...times) } : null;
  });
  let timelineSummaryText = $derived.by(() => {
    const range = visibleTimeRange
      ? `${formatTimelineDate(visibleTimeRange.min)} to ${formatTimelineDate(visibleTimeRange.max)}`
      : 'creation range unavailable';
    return `Lifecycle timeline · ${num(visibleNodes.length)} nodes · ${range}. Non-terminal ${num(lifecycleCounts['non-terminal'])} · terminal ${num(lifecycleCounts.terminal)} · unknown ${num(lifecycleCounts.unknown)}. Open ${num(statusCounts.open ?? 0)} · merged ${num(statusCounts.merged ?? 0)} · closed ${num(statusCounts.closed ?? 0)}. Terminal means issue closed or pull request merged/closed; PR closed and merged remain distinct by lightness.`;
  });
  let timelineNodesContained = $derived.by(() => {
    if (timeLayout?.kind !== 'timeline') return true;
    for (const node of visibleNodes) {
      const lane = timeLayout.lanes.find((candidate) => candidate.key === lifecycleClass(node));
      if (!lane) return false;
      const extent = node.radius * 1.14;
      if (node.y - extent < lane.top - 0.01 || node.y + extent > lane.bottom + 0.01) return false;
    }
    return true;
  });
  let timelineMinNodeRadius = $derived.by(() => {
    if (timeLayout?.kind !== 'timeline' || visibleNodes.length === 0) return 0;
    return Math.min(...visibleNodes.map((node) => node.radius));
  });
  let rankedVisible = $derived.by(() => [...visibleNodes].sort((a, b) =>
    b.degree - a.degree || a.id.localeCompare(b.id)));
  let topConnected = $derived.by(() => [...allNodes].sort((a, b) =>
    b.degree - a.degree || a.id.localeCompare(b.id)).slice(0, 6));
  let neighborGroups = $derived.by((): NeighborGroup[] => {
    if (!selectedNode) return [];
    const groups = new Map<string, { node: DrawNode; relations: Set<string> }>();
    for (const incident of adjacency.get(selectedNode.id) ?? []) {
      if (!layers[incident.edge.edge_type] || incident.otherId === selectedNode.id) continue;
      const other = byId.get(incident.otherId);
      if (!other) continue;
      if (kindFilter && other.kind !== kindFilter) continue;
      let group = groups.get(other.id);
      if (!group) groups.set(other.id, group = { node: other, relations: new Set<string>() });
      group.relations.add(relationLabel(incident.edge, incident.direction));
    }
    return [...groups.values()]
      .map((group) => ({ node: group.node, relations: [...group.relations].sort() }))
      .sort((a, b) => b.node.degree - a.node.degree || a.node.id.localeCompare(b.node.id));
  });

  function relationLabel(edge: GraphEdge, direction: 'in' | 'out'): string {
    const relation = direction === 'out' ? 'outgoing' : 'incoming';
    const origin = edge.origin === 'extracted_text'
      ? 'extracted text'
      : edge.origin === 'comment_collapsed'
        ? `collapsed comment${edge.weight && edge.weight > 1 ? ` ×${edge.weight}` : ''}`
        : 'stored link';
    return `${relation} ${edge.edge_type} · ${origin}`;
  }

  function kindLabel(kind: string): string {
    return KIND_META[kind]?.label ?? kind;
  }

  function layerCount(layer: string): number {
    return payload?.counts.edges_by_type.find((facet) => facet.name === layer)?.count ?? 0;
  }

  async function queryGraph(body: Record<string, unknown>, signal?: AbortSignal): Promise<GraphPayload> {
    const response = await fetch('/api/admin/v1/graph/query', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken },
      body: JSON.stringify({ cache_ref: cacheRef, repo_id: repoId, ...body }),
      signal,
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) {
      const error = (data as { error?: { message?: string; code?: string } }).error;
      throw new Error(error?.message ? `${error.message}${error.code ? ` (${error.code})` : ''}` : `Graph query failed (${response.status}).`);
    }
    return (data as { result?: { graph?: GraphPayload } }).result?.graph as GraphPayload;
  }

  function rebuildGraphView(): void {
    const rebuilt = collapseCommentGraph(rawNodes, rawEdges, collapseComments);
    const nodes = rebuilt.nodes.map((node) => ({
      ...node,
      degree: 0,
      uniqueNeighborDegree: 0,
      mentionIn: 0,
      mentionOut: 0,
      storedIn: 0,
      storedOut: 0,
      radius: 3,
      baseRadius: 3,
      x: Number.NaN,
      y: Number.NaN,
    }));
    const map = new Map<string, DrawNode>();
    for (const node of nodes) map.set(node.id, node);
    const links = new Map<string, Incident[]>();
    for (const node of nodes) links.set(node.id, []);
    const neighbors = new Map<string, Set<string>>();
    for (const node of nodes) neighbors.set(node.id, new Set());
    for (const edge of rebuilt.edges) {
      const source = map.get(edge.source_id);
      const target = map.get(edge.target_id);
      if (!source || !target) continue;
      links.get(source.id)?.push({ edge, otherId: target.id, direction: 'out' });
      links.get(target.id)?.push({ edge, otherId: source.id, direction: 'in' });
      if (source.id === target.id) continue;
      source.degree += 1;
      target.degree += 1;
      neighbors.get(source.id)?.add(target.id);
      neighbors.get(target.id)?.add(source.id);
      if (edge.edge_type === 'mention') {
        source.mentionOut += 1;
        target.mentionIn += 1;
      }
      if (edge.origin === 'stored_link') {
        source.storedOut += 1;
        target.storedIn += 1;
      }
    }
    for (const node of nodes) {
      node.uniqueNeighborDegree = neighbors.get(node.id)?.size ?? 0;
      node.radius = Math.min(26, 2.8 + Math.sqrt(node.degree) * 1.05);
      node.baseRadius = node.radius;
    }
    allNodes = nodes;
    edgeList = rebuilt.edges;
    byId = map;
    adjacency = links;
    commentStats = { removed: rebuilt.removedComments, derived: rebuilt.derivedEdges };
  }

  function installGraph(data: GraphPayload): void {
    payload = data;
    rawNodes = data.nodes ?? [];
    rawEdges = data.edges ?? [];
    layers = Object.fromEntries(
      Object.keys(layers)
        .concat(data.counts.edges_by_type.map((facet) => facet.name))
        .filter((name, index, names) => names.indexOf(name) === index)
        .map((name) => [name, layers[name] ?? true]),
    );
    rebuildGraphView();
  }

  function layoutForce(nodes: DrawNode[], edges: GraphEdge[]): void {
    if (nodes.length === 0) return;
    const linkData: SimulationLinkDatum<DrawNode>[] = edges
      .filter((edge) => edge.source_id !== edge.target_id)
      .map((edge) => ({ source: edge.source_id, target: edge.target_id }));
    const simulation = forceSimulation<DrawNode>(nodes)
      .stop()
      .alphaDecay(0.1)
      .velocityDecay(0.42)
      .force('link', forceLink<DrawNode, SimulationLinkDatum<DrawNode>>(linkData).id((node) => node.id).distance(26).strength(0.04))
      .force('charge', forceManyBody<DrawNode>().strength(-12).theta(0.9))
      .force('center', forceCenter(0, 0).strength(0.03))
      .force('x', forceX(0).strength(0.02))
      .force('y', forceY(0).strength(0.02));
    const ticks = nodes.length > 5000 ? 35 : 65;
    for (let i = 0; i < ticks; i++) simulation.tick();
    simulation.stop();
    for (const node of nodes) {
      if (!Number.isFinite(node.x)) node.x = 0;
      if (!Number.isFinite(node.y)) node.y = 0;
    }
  }

  function layoutComponents(nodes: DrawNode[], edges: GraphEdge[]): void {
    if (nodes.length === 0) return;
    const nodeMap = new Map(nodes.map((node) => [node.id, node]));
    const neighbors = new Map<string, string[]>();
    for (const node of nodes) neighbors.set(node.id, []);
    for (const edge of edges) {
      if (edge.source_id === edge.target_id) continue;
      if (!nodeMap.has(edge.source_id) || !nodeMap.has(edge.target_id)) continue;
      neighbors.get(edge.source_id)!.push(edge.target_id);
      neighbors.get(edge.target_id)!.push(edge.source_id);
    }
    const ordered = [...nodes].sort((a, b) => b.degree - a.degree || a.id.localeCompare(b.id));
    const visited = new Set<string>();
    const components: DrawNode[][] = [];
    for (const seed of ordered) {
      if (visited.has(seed.id)) continue;
      const queue = [seed];
      visited.add(seed.id);
      for (let i = 0; i < queue.length; i++) {
        const current = queue[i];
        const next = (neighbors.get(current.id) ?? [])
          .filter((id) => !visited.has(id))
          .sort((left, right) => (nodeMap.get(right)?.degree ?? 0) - (nodeMap.get(left)?.degree ?? 0) || left.localeCompare(right));
        for (const id of next) {
          if (visited.has(id)) continue;
          visited.add(id);
          const node = nodeMap.get(id);
          if (node) queue.push(node);
        }
      }
      components.push(queue);
    }
    components.sort((a, b) => b.length - a.length || a[0].id.localeCompare(b[0].id));
    const maxWidth = Math.max(720, Math.sqrt(nodes.length) * COMPONENT_CELL * 1.5);
    let cursorX = 0;
    let cursorY = 0;
    let rowHeight = 0;
    for (const component of components) {
      const columns = Math.ceil(Math.sqrt(component.length));
      const rows = Math.ceil(component.length / columns);
      const blockWidth = Math.max(0, (columns - 1) * COMPONENT_CELL);
      const blockHeight = Math.max(0, (rows - 1) * COMPONENT_CELL);
      if (cursorX > 0 && cursorX + blockWidth > maxWidth) {
        cursorX = 0;
        cursorY += rowHeight + COMPONENT_GAP;
        rowHeight = 0;
      }
      for (let i = 0; i < component.length; i++) {
        component[i].x = cursorX + (i % columns) * COMPONENT_CELL;
        component[i].y = cursorY + Math.floor(i / columns) * COMPONENT_CELL;
      }
      cursorX += blockWidth + COMPONENT_GAP;
      rowHeight = Math.max(rowHeight, blockHeight);
    }
    let centerX = 0;
    let centerY = 0;
    for (const node of nodes) {
      centerX += node.x;
      centerY += node.y;
    }
    centerX /= nodes.length;
    centerY /= nodes.length;
    for (const node of nodes) {
      node.x -= centerX;
      node.y -= centerY;
    }
  }

  function layoutClustered(): void {
    if (visibleNodes.length === 0) return;
    const communities = detectCommunities(visibleNodes.map((node) => node.id), visibleEdges, 0.2);
    clusterByNode = communities.byId;
    const groups: DrawNode[][] = Array.from({ length: communities.count }, () => []);
    for (const node of visibleNodes) groups[communities.byId.get(node.id) ?? 0]?.push(node);
    const clusters = groups
      .map((group, id) => ({ id, group, size: group.length }))
      .filter((cluster) => cluster.size > 0)
      .sort((a, b) => b.size - a.size || a.id - b.id);
    const maxWidth = Math.max(900, Math.sqrt(visibleNodes.length) * 75);
    const anchors = new Map<number, { x: number; y: number; radius: number }>();
    let cursorX = 0;
    let cursorY = 0;
    let rowHeight = 0;
    for (const cluster of clusters) {
      const side = Math.max(80, Math.sqrt(cluster.size) * 54);
      if (cursorX > 0 && cursorX + side > maxWidth) {
        cursorX = 0;
        cursorY += rowHeight + 60;
        rowHeight = 0;
      }
      anchors.set(cluster.id, { x: cursorX + side / 2, y: cursorY + side / 2, radius: side * 0.42 });
      cursorX += side + 60;
      rowHeight = Math.max(rowHeight, side);
    }
    let minAnchorX = Infinity;
    let maxAnchorX = -Infinity;
    let minAnchorY = Infinity;
    let maxAnchorY = -Infinity;
    for (const anchor of anchors.values()) {
      minAnchorX = Math.min(minAnchorX, anchor.x - anchor.radius);
      maxAnchorX = Math.max(maxAnchorX, anchor.x + anchor.radius);
      minAnchorY = Math.min(minAnchorY, anchor.y - anchor.radius);
      maxAnchorY = Math.max(maxAnchorY, anchor.y + anchor.radius);
    }
    const shiftX = (minAnchorX + maxAnchorX) / 2;
    const shiftY = (minAnchorY + maxAnchorY) / 2;
    for (const anchor of anchors.values()) {
      anchor.x -= shiftX;
      anchor.y -= shiftY;
    }
    for (const cluster of clusters) {
      const anchor = anchors.get(cluster.id)!;
      cluster.group.sort((a, b) => b.degree - a.degree || a.id.localeCompare(b.id));
      for (let i = 0; i < cluster.size; i++) {
        const node = cluster.group[i];
        const radius = cluster.size === 1 ? 0 : Math.sqrt((i + 0.5) / cluster.size) * anchor.radius;
        const angle = i * 2.399963 + cluster.id * 0.73;
        node.x = anchor.x + Math.cos(angle) * radius;
        node.y = anchor.y + Math.sin(angle) * radius;
        node.vx = 0;
        node.vy = 0;
      }
    }
    const anchorOf = (node: DrawNode) => anchors.get(communities.byId.get(node.id) ?? 0) ?? { x: 0, y: 0 };
    const linkData: SimulationLinkDatum<DrawNode>[] = visibleEdges
      .filter((edge) => communities.byId.get(edge.source_id) === communities.byId.get(edge.target_id))
      .map((edge) => ({ source: edge.source_id, target: edge.target_id }));
    const simulation = forceSimulation<DrawNode>(visibleNodes)
      .stop()
      .alphaDecay(0.1)
      .velocityDecay(0.42)
      .force('link', forceLink<DrawNode, SimulationLinkDatum<DrawNode>>(linkData).id((node) => node.id).distance(28).strength(0.025))
      .force('charge', forceManyBody<DrawNode>().strength(-14).theta(0.9))
      .force('collide', forceCollide<DrawNode>().radius((node) => Math.max(5, node.radius * 0.9)).strength(0.75).iterations(1))
      .force('x', forceX<DrawNode>((node) => anchorOf(node).x).strength(0.42))
      .force('y', forceY<DrawNode>((node) => anchorOf(node).y).strength(0.42))
      .force('center', forceCenter(0, 0).strength(0.008));
    const ticks = visibleNodes.length > 5000 ? 45 : 75;
    for (let i = 0; i < ticks; i++) simulation.tick();
    simulation.stop();
    for (const node of visibleNodes) {
      if (!Number.isFinite(node.x)) node.x = anchorOf(node).x;
      if (!Number.isFinite(node.y)) node.y = anchorOf(node).y;
    }
    clusterHulls = clusters.slice(0, 24).flatMap((cluster) => {
      if (cluster.size < 3) return [];
      const hull = convexHull(cluster.group.map((node) => ({ x: node.x, y: node.y })));
      return hull.length < 3 ? [] : [{ points: hull, hue: (cluster.id * 137.508) % 360 }];
    });
    layoutNotice = `Clustered force (experimental): ${communities.count} communities · ${num(visibleNodes.length)} nodes · ${ticks} ticks.`;
  }

  function layoutEgoRadial(centerId: string): void {
    const center = byId.get(centerId);
    if (!center) return;
    center.x = 0;
    center.y = 0;
    const neighbors = visibleNodes
      .filter((node) => node.id !== centerId)
      .sort((a, b) => b.degree - a.degree || a.id.localeCompare(b.id));
    let radius = 120;
    let ring = 0;
    for (let start = 0; start < neighbors.length; ring += 1, radius += 56) {
      const capacity = Math.max(12, Math.floor((2 * Math.PI * radius) / 36));
      const count = Math.min(capacity, neighbors.length - start);
      for (let i = 0; i < count; i++) {
        const angle = ((i + 0.5 * ring) / count) * Math.PI * 2;
        neighbors[start + i].x = Math.cos(angle) * radius;
        neighbors[start + i].y = Math.sin(angle) * radius;
      }
      start += count;
    }
  }

  function timelineX(layout: TimelineLayoutVisual, time: number): number {
    return layout.left + ((time - layout.scaleMin) / Math.max(1, layout.scaleMax - layout.scaleMin)) * (layout.right - layout.left);
  }

  function timelineTicks(layout: TimelineLayoutVisual): Array<{ time: number; label: string }> {
    const candidates = new Set<number>([layout.minTime, layout.maxTime]);
    const first = new Date(layout.minTime);
    let boundary = Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 1);
    while (boundary < layout.maxTime) {
      if (boundary > layout.minTime) candidates.add(boundary);
      const date = new Date(boundary);
      boundary = Date.UTC(date.getUTCFullYear(), date.getUTCMonth() + 1, 1);
    }
    const selected: Array<{ time: number; label: string }> = [];
    for (const time of [...candidates].sort((left, right) => left - right)) {
      const x = timelineX(layout, time);
      if (selected.length === 0 || x - timelineX(layout, selected[selected.length - 1].time) >= 48) {
        selected.push({ time, label: formatTimelineTick(time) });
      }
    }
    const last = selected[selected.length - 1];
    if (last && last.time !== layout.maxTime) {
      if (timelineX(layout, layout.maxTime) - timelineX(layout, last.time) < 36) selected.pop();
      selected.push({ time: layout.maxTime, label: formatTimelineTick(layout.maxTime) });
    }
    return selected;
  }

  function layoutTimeline(): void {
    if (visibleNodes.length === 0) return;
    const canvasWidth = Math.max(320, width || 720);
    const canvasHeight = Math.max(360, height || 560);
    const left = Math.min(150, Math.max(112, canvasWidth * 0.2));
    const right = canvasWidth - 16;
    const top = 48;
    const bottom = canvasHeight - 16;
    const laneDefinitions: Array<{ key: LifecycleClass; label: string; detail: string }> = [
      { key: 'non-terminal', label: 'NON-TERMINAL', detail: 'open' },
      { key: 'terminal', label: 'TERMINAL', detail: 'closed · merged' },
      { key: 'unknown', label: 'UNKNOWN STATUS', detail: 'other status' },
    ];
    const lanes = laneDefinitions
      .map((definition) => ({
        ...definition,
        members: visibleNodes.filter((node) => lifecycleClass(node) === definition.key),
      }))
      .filter((lane) => lane.key !== 'unknown' || lane.members.length > 0);
    const gap = 14;
    const laneHeights = allocateTimelineLaneHeights(
      lanes.map((lane) => lane.members.length),
      bottom - top,
      gap,
    );
    const visualLanes: TimelineLaneVisual[] = [];
    let cursorY = top;
    for (let index = 0; index < lanes.length; index += 1) {
      const height = laneHeights[index];
      visualLanes.push({
        key: lanes[index].key,
        label: lanes[index].label,
        detail: lanes[index].detail,
        top: cursorY,
        bottom: cursorY + height,
        count: lanes[index].members.length,
      });
      cursorY += height + gap;
    }

    const createdTimes = visibleNodes.map((node) => createdAtMs(node));
    if (createdTimes.some((time) => time === null)) return;
    const minTime = Math.min(...(createdTimes as number[]));
    const maxTime = Math.max(...(createdTimes as number[]));
    const activityMax = Math.max(maxTime, ...visibleNodes.map((node) => updatedAtMs(node) ?? 0));
    const day = 86_400_000;
    const scaleMin = Math.floor(minTime / day) * day;
    const scaleMax = Math.max(scaleMin + day, Math.ceil((activityMax + 1) / day) * day);
    const layout: TimelineLayoutVisual = {
      kind: 'timeline',
      canvasWidth,
      left,
      right,
      top,
      bottom,
      scaleMin,
      scaleMax,
      minTime,
      maxTime,
      lanes: visualLanes,
      ticks: [],
    };
    const maxDayWidth = Math.max(1, timelineX(layout, scaleMax) - timelineX(layout, scaleMin));

    for (const lane of visualLanes) {
      const members = lanes.find((candidate) => candidate.key === lane.key)?.members ?? [];
      const byDay = new Map<string, DrawNode[]>();
      for (const node of members) {
        const timestamp = createdAtMs(node);
        if (timestamp === null) continue;
        const key = new Date(timestamp).toISOString().slice(0, 10);
        const group = byDay.get(key);
        if (group) group.push(node);
        else byDay.set(key, [node]);
      }
      const headerHeight = timelineLaneHeaderHeight(lane.bottom - lane.top);
      const usableHeight = Math.max(1, lane.bottom - lane.top - headerHeight);
      for (const [dayKey, group] of [...byDay.entries()].sort(([left], [right]) => left.localeCompare(right))) {
        group.sort((leftNode, rightNode) =>
          (createdAtMs(leftNode) ?? 0) - (createdAtMs(rightNode) ?? 0) || leftNode.id.localeCompare(rightNode.id));
        const dayStart = Date.parse(`${dayKey}T00:00:00Z`);
        const dayWidth = Math.min(maxDayWidth, Math.max(1, (day / Math.max(1, scaleMax - scaleMin)) * (right - left)));
        const columns = Math.max(1, Math.min(6, Math.round(dayWidth / 7)));
        const rows = Math.ceil(group.length / columns);
        const slotHeight = usableHeight / Math.max(1, rows);
        // Retain a visibility floor for sparse wide-range timelines, but cap it
        // by the row's containment budget (including the diamond's 1.14×
        // extent). Very dense same-day rows zoom for detail instead.
        const boundedRadius = Math.min(9, slotHeight * 0.4, dayWidth / columns * 0.42);
        const radius = Math.min(slotHeight * 0.4, Math.max(1.4, boundedRadius));
        const xStart = timelineX(layout, dayStart);
        for (let index = 0; index < group.length; index += 1) {
          const node = group[index];
          node.x = xStart + ((index % columns) + 0.5) * dayWidth / columns;
          node.y = lane.top + headerHeight + (Math.floor(index / columns) + 0.5) * slotHeight;
          node.vx = 0;
          node.vy = 0;
          node.radius = Math.min(node.baseRadius, radius);
        }
      }
    }
    layout.ticks = timelineTicks(layout);
    timeLayout = layout;
    fitBounds = { minX: 0, minY: 0, maxX: canvasWidth, maxY: canvasHeight };
    layoutNotice = 'Lifecycle timeline: x follows creation-day buckets from created_at; faint bars extend to updated_at. Terminal is defined per kind.';
  }

  function layoutHilbert(): void {
    if (visibleNodes.length === 0) return;
    const canvasWidth = Math.max(320, width || 720);
    const canvasHeight = Math.max(360, height || 560);
    const side = hilbertSideForCount(visibleNodes.length);
    const cellCount = side * side;
    const ordered = orderByCreation(visibleNodes);
    const top = 44;
    const box = Math.max(120, Math.min(canvasWidth - 32, canvasHeight - top - 26));
    const left = (canvasWidth - box) / 2;
    const step = box / side;
    // Keep roughly 8×8 field regions on large squares while still exposing a
    // regional creation-time field on small graphs (where a fixed 8×8-cell
    // block would collapse the whole square to one color).
    const block = Math.min(8, Math.max(1, Math.floor(side / 8)));
    const blocksPerSide = side / block;
    const maxRadius = Math.min(10.5, step * 0.42);
    ordered.forEach((node, index) => {
      const cellIndex = Math.min(cellCount - 1, Math.floor((index + 0.5) * cellCount / ordered.length));
      const [column, row] = hilbertIndexToXY(side, cellIndex);
      node.x = left + (column + 0.5) * step;
      node.y = top + (row + 0.5) * step;
      node.vx = 0;
      node.vy = 0;
      node.radius = Math.min(node.baseRadius, maxRadius);
    });

    const createdTimes = ordered.map((node) => createdAtMs(node) as number);
    const minTime = Math.min(...createdTimes);
    const maxTime = Math.max(...createdTimes);
    const fractions = Array.from({ length: cellCount }, (_, index) => {
      if (minTime === maxTime || ordered.length === 1) return 0.5;
      const position = ((index + 0.5) / cellCount) * (ordered.length - 1);
      const lower = Math.floor(position);
      const upper = Math.min(ordered.length - 1, lower + 1);
      const time = createdTimes[lower] + (createdTimes[upper] - createdTimes[lower]) * (position - lower);
      return (time - minTime) / Math.max(1, maxTime - minTime);
    });
    const sums = new Array<number>(blocksPerSide * blocksPerSide).fill(0);
    const counts = new Array<number>(blocksPerSide * blocksPerSide).fill(0);
    for (let index = 0; index < cellCount; index += 1) {
      const [column, row] = hilbertIndexToXY(side, index);
      const blockIndex = Math.floor(column / block) + Math.floor(row / block) * blocksPerSide;
      sums[blockIndex] += fractions[index];
      counts[blockIndex] += 1;
    }
    timeLayout = {
      kind: 'hilbert',
      side,
      left,
      top,
      box,
      step,
      block,
      blockSize: block * step,
      field: sums.map((sum, index) => sum / Math.max(1, counts[index])),
    };
    fitBounds = { minX: left - 12, minY: top - 24, maxX: left + box + 12, maxY: top + box + 20 };
    layoutNotice = `Hilbert curve: ${num(visibleNodes.length)} nodes in created_at order (id tie-break) · ${side}×${side} cells · ${block}×${block}-cell creation-time field in HSLuv (alpha ${TIME_FIELD_ALPHA}; edges 0.28+).`;
  }

  function runForceLayout(): void {
    for (const node of allNodes) {
      node.x = Number.NaN;
      node.y = Number.NaN;
      node.vx = 0;
      node.vy = 0;
    }
    layoutForce(allNodes, edgeList);
    forceLayoutRuns += 1;
    forceSnapshot = new Map(allNodes.map((node) => [node.id, { x: node.x, y: node.y }]));
  }

  function restoreForceSnapshot(): boolean {
    if (forceSnapshot.size !== allNodes.length) return false;
    for (const node of allNodes) {
      const position = forceSnapshot.get(node.id);
      if (!position) {
        forceSnapshot = new Map();
        return false;
      }
      node.x = position.x;
      node.y = position.y;
      node.vx = 0;
      node.vy = 0;
    }
    return true;
  }

  function invalidateEdaRequest(): void {
    edaRequestSequence += 1;
    edaRequestController?.abort();
    edaRequestController = null;
  }

  function layoutEdaOverview(sequence: number): void {
    if (visibleNodes.length === 0) return;
    for (const node of visibleNodes) {
      node.x = Number.NaN;
      node.y = Number.NaN;
      node.vx = 0;
      node.vy = 0;
    }
    layoutForce(visibleNodes, visibleEdges);
    const requestNodes = visibleNodes.map((node) => ({ id: node.id, x: node.x, y: node.y }));
    const requestEdges = visibleEdges.map((edge) => ({ source_id: edge.source_id, target_id: edge.target_id, weight: edge.weight ?? 1 }));
    const controller = new AbortController();
    edaRequestController = controller;
    layoutNotice = 'EDA-like (experimental): computing the grid legalizer in the Go backend…';
    void (async () => {
      try {
        const response = await fetch('/api/admin/v1/graph/layout', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken },
          body: JSON.stringify({ cache_ref: cacheRef, repo_id: repoId, nodes: requestNodes, edges: requestEdges, cell: EDA_CELL }),
          signal: controller.signal,
        });
        if (sequence !== edaRequestSequence) return;
        const data = await response.json().catch(() => ({}));
        if (sequence !== edaRequestSequence) return;
        if (!response.ok) {
          const message = (data as { error?: { message?: string } }).error?.message;
          throw new Error(message || `Layout request failed (${response.status}).`);
        }
        const layout = (data as {
          result?: { layout?: { columns: number; rows: number; twl_before: number; twl_after: number; swaps: number; rounds?: number; crossings_before?: number; crossings_after?: number; crossings_measured?: boolean; nodes: Array<{ id: string; x: number; y: number }> } };
        }).result?.layout;
        if (!layout || !Array.isArray(layout.nodes) || layout.nodes.length !== requestNodes.length) {
          throw new Error('The layout response was incomplete.');
        }
        for (const point of layout.nodes) {
          const node = byId.get(point.id);
          if (!node) throw new Error('The layout response named an entity outside the visible graph.');
          node.x = point.x;
          node.y = point.y;
          node.vx = 0;
          node.vy = 0;
        }
        const crossings = layout.crossings_measured && typeof layout.crossings_before === 'number' && typeof layout.crossings_after === 'number'
          ? ` · crossings ${num(layout.crossings_before)} → ${num(layout.crossings_after)}`
          : '';
        layoutNotice = `EDA-like (experimental) · Go backend: Force placement → grid legalization → TWL swaps · ${layout.columns}×${layout.rows} grid · TWL ${num(Math.round(layout.twl_before))} → ${num(Math.round(layout.twl_after))} · ${layout.rounds ?? 1} placement passes · ${num(layout.swaps)} swaps${crossings}.`;
        scheduleDraw();
        fitView();
      } catch (error) {
        if (sequence !== edaRequestSequence || controller.signal.aborted) return;
        const message = error instanceof Error ? error.message : String(error);
        layoutNotice = `EDA-like Go backend request failed: ${message} Kept the Force placement.`;
      } finally {
        if (edaRequestController === controller) edaRequestController = null;
      }
    })();
  }

  function layoutCurrentView(): void {
    invalidateEdaRequest();
    clusterHulls = [];
    clusterByNode = new Map();
    if (allNodes.length === 0) return;
    layoutNotice = '';
    timeLayout = null;
    fitBounds = null;
    for (const node of allNodes) node.radius = node.baseRadius;
    if (scope === 'ego' && selectedId && byId.has(selectedId)) {
      layoutEgoRadial(selectedId);
    } else if (layoutMode === 'force') {
      if (!restoreForceSnapshot()) runForceLayout();
    } else if (layoutMode === 'clustered') {
      layoutClustered();
    } else if (layoutMode === 'eda') {
      if (visibleNodes.length > EDA_NODE_LIMIT) {
        layoutNotice = `EDA-like prototype supports up to ${num(EDA_NODE_LIMIT)} visible nodes; showing Force instead. Narrow the scope or filter the graph.`;
        if (!restoreForceSnapshot()) runForceLayout();
      } else {
        layoutEdaOverview(edaRequestSequence);
      }
    } else if (layoutMode === 'timeline' || layoutMode === 'hilbert') {
      if (visibleNodes.some((node) => createdAtMs(node) === null)) {
        const missing = visibleNodes.filter((node) => createdAtMs(node) === null).length;
        layoutNotice = `${layoutMode === 'timeline' ? 'Lifecycle timeline' : 'Hilbert curve'} needs a valid created_at for every visible entity; ${num(missing)} missing or invalid. Showing Force instead.`;
        if (!restoreForceSnapshot()) runForceLayout();
      } else if (layoutMode === 'timeline') {
        layoutTimeline();
      } else {
        layoutHilbert();
      }
    } else {
      layoutComponents(visibleNodes, visibleEdges);
    }
  }

  async function loadGraph(sequence: number, attempt = 0): Promise<void> {
    invalidateEdaRequest();
    activeRequest?.abort();
    const controller = new AbortController();
    activeRequest = controller;
    phase = 'loading';
    loadError = '';
    progress = 'Reading the bounded graph snapshot…';
    notice = '';
    payload = null;
    allNodes = [];
    edgeList = [];
    byId = new Map();
    adjacency = new Map();
    forceSnapshot = new Map();
    selectedId = null;
    hoveredId = null;
    scope = 'core';
    kindFilter = '';
    searchText = '';
    neighborLimit = 40;
    keyCandidate = -1;
    layers = { ...DEFAULT_LAYERS };
    try {
      let result = await queryGraph({ mode: 'snapshot' }, controller.signal);
      if (sequence !== loadSequence) return;
      let pageCount = 0;
      if (result.state === 'too_large') {
        phase = 'paging';
        progress = 'The snapshot exceeds 10,000 nodes / 25,000 edges; loading bounded pages…';
        const nodes: GraphNode[] = [];
        const edges: GraphEdge[] = [];
        const seen = new Set<string>();
        let cursor = '';
        for (;;) {
          const page = await queryGraph({ mode: 'nodes', limit: PAGED_NODE_LIMIT, cursor }, controller.signal);
          if (sequence !== loadSequence) return;
          if (page.revision !== result.revision) throw new Error('The cached graph changed while pages were loading. Reload to get a new revision.');
          nodes.push(...(page.nodes ?? []));
          pageCount += 1;
          progress = `Loading node page ${pageCount}: ${num(nodes.length)} / ${num(result.counts.nodes)} nodes…`;
          cursor = page.next_cursor ?? '';
          if (!cursor) break;
          if (seen.has(cursor)) throw new Error('The graph cursor repeated; reload the view.');
          seen.add(cursor);
        }
        seen.clear();
        cursor = '';
        for (;;) {
          const page = await queryGraph({ mode: 'edges', limit: PAGED_EDGE_LIMIT, cursor }, controller.signal);
          if (sequence !== loadSequence) return;
          if (page.revision !== result.revision) throw new Error('The cached graph changed while pages were loading. Reload to get a new revision.');
          edges.push(...(page.edges ?? []));
          pageCount += 1;
          progress = `Loading edge page ${pageCount}: ${num(edges.length)} / ${num(result.counts.edges)} typed edges…`;
          cursor = page.next_cursor ?? '';
          if (!cursor) break;
          if (seen.has(cursor)) throw new Error('The graph cursor repeated; reload the view.');
          seen.add(cursor);
        }
        if (nodes.length !== result.counts.nodes || edges.length !== result.counts.edges) {
          throw new Error('Bounded graph pages did not cover the advertised revision. Reload the view.');
        }
        notice = `The snapshot was too large for one response; loaded ${num(nodes.length)} nodes and ${num(edges.length)} typed edges in ${pageCount} bounded pages.`;
        result = { ...result, state: 'ready', nodes, edges };
      }
      if (result.state === 'changed') throw new Error('The cache changed while the snapshot was read. Reload the view.');
      installGraph(result);
      if (allNodes.length === 0) {
        phase = 'empty';
        progress = '';
        return;
      }
      phase = 'layout';
      progress = `Laying out ${num(allNodes.length)} cached entities…`;
      await tick();
      await new Promise<void>((resolve) => setTimeout(resolve, 0));
      if (sequence !== loadSequence) return;
      if (coreCount === 0) scope = 'all';
      layoutCurrentView();
      allNodes = [...allNodes];
      phase = 'ready';
      progress = '';
      await tick();
      resizeCanvas();
      fitView();
    } catch (error) {
      if (sequence !== loadSequence) return;
      const message = error instanceof Error ? error.message : String(error);
      const racedSnapshot = /snapshot changed|graph changed while|changed while the snapshot/i.test(message);
      if (racedSnapshot && attempt < 1) {
        loadSequence += 1;
        void loadGraph(loadSequence, attempt + 1);
        return;
      }
      phase = 'error';
      progress = '';
      loadError = message;
    }
  }

  $effect(() => {
    const key = `${cacheRef}\u0000${repoId}\u0000${csrfToken}`;
    if (key === loadKey) return;
    loadKey = key;
    loadSequence += 1;
    void loadGraph(loadSequence);
  });

  $effect(() => {
    void visibleNodes.length;
    void visibleEdges.length;
    void selectedId;
    void hoveredId;
    scheduleDraw();
  });

  function retry(): void {
    loadSequence += 1;
    void loadGraph(loadSequence);
  }

  function selectNode(id: string, moveView = false): void {
    const node = byId.get(id);
    if (!node) return;
    const previousScope = scope;
    const previousKindFilter = kindFilter;
    if (scope === 'core' && !CORE_KINDS.has(node.kind)) scope = 'all';
    if (kindFilter && node.kind !== kindFilter) kindFilter = '';
    selectedId = id;
    hoveredId = null;
    keyCandidate = -1;
    neighborLimit = 40;
    liveMessage = `Selected ${node.id}: ${node.title}`;
    if (scope === 'ego' || scope !== previousScope || kindFilter !== previousKindFilter) {
      invalidateEdaRequest();
      void tick().then(() => {
        layoutCurrentView();
        scheduleDraw();
        if (moveView && scope !== 'ego') zoomToNode(node);
        else fitView();
      });
    } else if (moveView) {
      void tick().then(() => zoomToNode(node));
    }
  }

  function clearSelection(): void {
    invalidateEdaRequest();
    selectedId = null;
    hoveredId = null;
    keyCandidate = -1;
    neighborLimit = 40;
    if (scope === 'ego') scope = 'core';
    liveMessage = 'Selection cleared.';
    void tick().then(() => {
      layoutCurrentView();
      scheduleDraw();
      fitView();
    });
  }

  function setScope(next: 'core' | 'all' | 'ego'): void {
    invalidateEdaRequest();
    scope = next;
    hoveredId = null;
    keyCandidate = -1;
    if (next === 'core' && selectedNode && !CORE_KINDS.has(selectedNode.kind)) selectedId = null;
    void tick().then(() => {
      layoutCurrentView();
      scheduleDraw();
      fitView();
    });
  }

  function toggleEgo(): void {
    if (!selectedNode) return;
    invalidateEdaRequest();
    if (scope === 'ego') scope = CORE_KINDS.has(selectedNode.kind) ? 'core' : 'all';
    else scope = 'ego';
    neighborLimit = 40;
    keyCandidate = -1;
    liveMessage = scope === 'ego'
      ? `Showing the neighborhood of ${selectedNode.id}.`
      : 'Returned to the previous scope.';
    void tick().then(() => {
      layoutCurrentView();
      scheduleDraw();
      fitView();
    });
  }

  function resetView(): void {
    invalidateEdaRequest();
    selectedId = null;
    hoveredId = null;
    keyCandidate = -1;
    kindFilter = '';
    scope = 'core';
    layers = Object.fromEntries(layerNames.map((name) => [name, true]));
    neighborLimit = 40;
    liveMessage = 'Graph filters reset.';
    void tick().then(() => {
      layoutCurrentView();
      scheduleDraw();
      fitView();
    });
  }

  function onLayoutModeChange(): void {
    if (phase !== 'ready') return;
    invalidateEdaRequest();
    void tick().then(() => {
      layoutCurrentView();
      scheduleDraw();
      fitView();
    });
  }

  function onCollapseCommentsChange(): void {
    if (phase !== 'ready') return;
    invalidateEdaRequest();
    hoveredId = null;
    keyCandidate = -1;
    neighborLimit = 40;
    if (kindFilter && COMMENT_KINDS.has(kindFilter)) kindFilter = '';
    if (selectedId && COMMENT_KINDS.has(byId.get(selectedId)?.kind ?? '')) {
      selectedId = null;
      if (scope === 'ego') scope = 'core';
    }
    rebuildGraphView();
    forceSnapshot = new Map();
    void tick().then(() => {
      layoutCurrentView();
      scheduleDraw();
      fitView();
    });
  }

  function showCommentSources(): void {
    if (phase !== 'ready') return;
    scope = 'all';
    kindFilter = '';
    collapseComments = false;
    layers = { ...layers, parent: true };
    invalidateEdaRequest();
    hoveredId = null;
    keyCandidate = -1;
    neighborLimit = 40;
    rebuildGraphView();
    forceSnapshot = new Map();
    liveMessage = 'Showing comment sources: All scope, comment collapse off, and the parent layer enabled.';
    void tick().then(() => {
      layoutCurrentView();
      scheduleDraw();
      fitView();
    });
  }

  function chooseSearchResult(id: string): void {
    selectNode(id, true);
    searchText = '';
  }

  function onSearchKeyDown(event: KeyboardEvent): void {
    if (event.key === 'Enter' && searchResults.length > 0) {
      event.preventDefault();
      chooseSearchResult(searchResults[0].id);
    } else if (event.key === 'Escape') {
      searchText = '';
      event.preventDefault();
    }
  }

  function resetKeyCandidate(): void {
    invalidateEdaRequest();
    keyCandidate = -1;
    hoveredId = null;
    if (phase === 'ready' && (layoutMode !== 'force' || scope === 'ego')) {
      void tick().then(() => {
        layoutCurrentView();
        scheduleDraw();
        fitView();
      });
    }
  }

  function onCanvasKeyDown(event: KeyboardEvent): void {
    if (event.key === 'Escape') {
      clearSelection();
      event.preventDefault();
      return;
    }
    if (event.key === 'Enter' || event.key === ' ') {
      if (rankedVisible.length > 0) {
        const candidate = rankedVisible[Math.max(0, keyCandidate) % rankedVisible.length];
        selectNode(candidate.id, true);
      }
      event.preventDefault();
      return;
    }
    if (!['ArrowRight', 'ArrowDown', 'ArrowLeft', 'ArrowUp'].includes(event.key)) return;
    if (rankedVisible.length === 0) return;
    event.preventDefault();
    const step = event.key === 'ArrowRight' || event.key === 'ArrowDown' ? 1 : -1;
    keyCandidate = (keyCandidate + step + rankedVisible.length) % rankedVisible.length;
    const candidate = rankedVisible[keyCandidate];
    hoveredId = candidate.id;
    liveMessage = `Candidate ${candidate.id}: ${candidate.title}. Press Enter to select.`;
  }

  function fitView(): void {
    if (!visibleNodes.length || width < 2 || height < 2) return;
    let minX = fitBounds?.minX ?? Infinity;
    let minY = fitBounds?.minY ?? Infinity;
    let maxX = fitBounds?.maxX ?? -Infinity;
    let maxY = fitBounds?.maxY ?? -Infinity;
    if (!fitBounds) {
      for (const node of visibleNodes) {
        minX = Math.min(minX, node.x - node.radius);
        minY = Math.min(minY, node.y - node.radius);
        maxX = Math.max(maxX, node.x + node.radius);
        maxY = Math.max(maxY, node.y + node.radius);
      }
    }
    const pad = 46;
    const k = Math.min(1.7, Math.max(0.03, Math.min(
      (width - pad * 2) / Math.max(1, maxX - minX),
      (height - pad * 2) / Math.max(1, maxY - minY),
    )));
    const target = zoomIdentity
      .translate(width / 2, height / 2)
      .scale(k)
      .translate(-(minX + maxX) / 2, -(minY + maxY) / 2);
    setTransform(target);
    userAdjustedView = false;
  }

  function fitGraphToView(): void {
    if (phase === 'ready' && timeLayout) layoutCurrentView();
    fitView();
  }

  function setTransform(target: ZoomTransform): void {
    if (canvas && zoomBehavior) {
      select(canvas).call(zoomBehavior.transform, target);
    } else {
      transform = target;
      scheduleDraw();
    }
  }

  function zoomBy(factor: number): void {
    userAdjustedView = true;
    if (canvas && zoomBehavior) select(canvas).call(zoomBehavior.scaleBy, factor);
  }

  function zoomToNode(node: DrawNode): void {
    if (width < 2 || height < 2) return;
    const k = Math.max(transform.k, 1.15);
    userAdjustedView = true;
    setTransform(zoomIdentity.translate(width / 2, height / 2).scale(k).translate(-node.x, -node.y));
  }

  function resizeCanvas(): void {
    if (!stage || !canvas) return;
    const rect = stage.getBoundingClientRect();
    width = Math.max(1, Math.round(rect.width));
    height = Math.max(1, Math.round(rect.height));
    dpr = Math.min(window.devicePixelRatio || 1, 2);
    const pixelWidth = Math.round(width * dpr);
    const pixelHeight = Math.round(height * dpr);
    if (canvas.width !== pixelWidth || canvas.height !== pixelHeight) {
      canvas.width = pixelWidth;
      canvas.height = pixelHeight;
    }
    const resized = width !== lastResizeWidth || height !== lastResizeHeight;
    lastResizeWidth = width;
    lastResizeHeight = height;
    scheduleDraw();
    if (resized && phase === 'ready') scheduleResizeReflow();
  }

  function scheduleResizeReflow(): void {
    if (resizeLayoutTimer !== undefined) window.clearTimeout(resizeLayoutTimer);
    resizeLayoutTimer = window.setTimeout(() => {
      resizeLayoutTimer = undefined;
      if (destroyed || phase !== 'ready') return;
      if (userAdjustedView) return;
      if (timeLayout) layoutCurrentView();
      scheduleDraw();
      fitView();
    }, 80);
  }

  function scheduleDraw(): void {
    if (drawQueued || destroyed) return;
    drawQueued = true;
    requestAnimationFrame(() => {
      drawQueued = false;
      draw();
    });
  }

  function screenRadius(node: DrawNode, k: number): number {
    const minimum = 1.25 / Math.sqrt(Math.max(k, 0.01));
    if (timeLayout?.kind === 'timeline') {
      return Math.max(node.radius * 0.85, Math.min(minimum, node.radius));
    }
    return Math.max(node.radius * 0.85, minimum);
  }

  function traceNodeShape(context: CanvasRenderingContext2D, node: DrawNode, radius: number): void {
    context.beginPath();
    if (nodeShape(node.kind) === 'diamond') {
      context.moveTo(node.x, node.y - radius * 1.14);
      context.lineTo(node.x + radius * 1.14, node.y);
      context.lineTo(node.x, node.y + radius * 1.14);
      context.lineTo(node.x - radius * 1.14, node.y);
      context.closePath();
    } else if (nodeShape(node.kind) === 'square') {
      context.rect(node.x - radius, node.y - radius, radius * 2, radius * 2);
    } else {
      context.arc(node.x, node.y, radius, 0, Math.PI * 2);
    }
  }

  function drawTimelineBackdrop(
    context: CanvasRenderingContext2D,
    layout: TimelineLayoutVisual,
    textColor: string,
  ): void {
    const k = transform.k;
    context.save();
    for (const lane of layout.lanes) {
      context.globalAlpha = lane.key === 'terminal' ? 0.022 : 0.04;
      context.fillStyle = textColor;
      context.fillRect(12, lane.top, layout.canvasWidth - 24, lane.bottom - lane.top);
      context.globalAlpha = 0.09;
      context.strokeStyle = textColor;
      context.lineWidth = Math.max(0.5, 1 / k);
      context.strokeRect(12, lane.top, layout.canvasWidth - 24, lane.bottom - lane.top);
    }

    context.textBaseline = 'top';
    context.fillStyle = textColor;
    context.font = `600 ${10 / k}px Inter, system-ui, -apple-system, sans-serif`;
    for (const tick of layout.ticks) {
      const x = timelineX(layout, tick.time);
      context.globalAlpha = 0.12;
      context.strokeStyle = textColor;
      context.lineWidth = Math.max(0.5, 1 / k);
      context.beginPath();
      context.moveTo(x, layout.top - 9);
      context.lineTo(x, layout.bottom);
      context.stroke();
      context.globalAlpha = 0.58;
      context.textAlign = tick.time === layout.maxTime ? 'right' : 'left';
      context.fillText(tick.label, x + (tick.time === layout.maxTime ? -3 : 3), 21);
    }

    context.textAlign = 'left';
    for (const lane of layout.lanes) {
      const labelWidth = Math.max(10, layout.left - 32);
      context.globalAlpha = 0.78;
      context.font = `700 ${10 / k}px Inter, system-ui, -apple-system, sans-serif`;
      context.fillText(lane.label, 22, lane.top + 8, labelWidth);
      if (lane.bottom - lane.top > 32) {
        context.globalAlpha = 0.5;
        context.font = `500 ${9 / k}px ui-monospace, SFMono-Regular, Menlo, monospace`;
        context.fillText(`${num(lane.count)} · ${lane.detail}`, 22, lane.top + 21, labelWidth);
      }
    }

    for (const node of visibleNodes) {
      const start = createdAtMs(node);
      const end = updatedAtMs(node);
      if (start === null || end === null || end <= start) continue;
      context.globalAlpha = 0.14;
      context.strokeStyle = graphNodeFill(node);
      context.lineWidth = Math.max(0.5, (0.55 + Math.min(1, Math.log2(Math.max(1, node.degree) + 1) * 0.12)) / k);
      context.beginPath();
      context.moveTo(node.x, node.y);
      context.lineTo(timelineX(layout, end), node.y);
      context.stroke();
    }
    context.restore();
  }

  function drawHilbertField(context: CanvasRenderingContext2D, layout: HilbertLayoutVisual, textColor: string): void {
    const sideBlocks = layout.side / layout.block;
    for (let row = 0; row < sideBlocks; row += 1) {
      for (let column = 0; column < sideBlocks; column += 1) {
        const fraction = layout.field[column + row * sideBlocks] ?? 0;
        context.fillStyle = timeFieldCss(fraction);
        context.fillRect(
          layout.left + column * layout.blockSize,
          layout.top + row * layout.blockSize,
          layout.blockSize,
          layout.blockSize,
        );
      }
    }
    context.save();
    context.globalAlpha = 0.18;
    context.strokeStyle = textColor;
    context.lineWidth = Math.max(0.5, 1 / transform.k);
    context.strokeRect(layout.left, layout.top, layout.box, layout.box);
    context.restore();
  }

  function draw(): void {
    if (!canvas || phase !== 'ready') return;
    const context = canvas.getContext('2d');
    if (!context) return;
    const styles = getComputedStyle(document.documentElement);
    const textColor = styles.getPropertyValue('--text').trim() || '#18201e';
    const surfaceColor = styles.getPropertyValue('--surface').trim() || '#fbfaf7';
    const accent = styles.getPropertyValue('--accent').trim() || '#207f72';
    const k = transform.k;
    context.setTransform(dpr, 0, 0, dpr, 0, 0);
    context.clearRect(0, 0, width, height);
    context.save();
    context.translate(transform.x, transform.y);
    context.scale(k, k);

    if (timeLayout?.kind === 'timeline') drawTimelineBackdrop(context, timeLayout, textColor);
    else if (timeLayout?.kind === 'hilbert') drawHilbertField(context, timeLayout, textColor);

    for (const hull of clusterHulls) {
      context.beginPath();
      context.moveTo(hull.points[0].x, hull.points[0].y);
      for (let i = 1; i < hull.points.length; i++) context.lineTo(hull.points[i].x, hull.points[i].y);
      context.closePath();
      context.fillStyle = `hsla(${hull.hue}, 68%, 55%, 0.09)`;
      context.strokeStyle = `hsla(${hull.hue}, 68%, 52%, 0.24)`;
      context.lineWidth = Math.max(0.8, 1.2 / k);
      context.fill();
      context.stroke();
    }

    const byLayer = new Map<string, { type: string; cross: boolean; edges: GraphEdge[] }>();
    for (const edge of visibleEdges) {
      const cross = layoutMode === 'clustered' && clusterByNode.size > 0
        && clusterByNode.get(edge.source_id) !== clusterByNode.get(edge.target_id);
      const key = `${edge.edge_type}:${cross ? 'cross' : 'local'}`;
      const group = byLayer.get(key);
      if (group) group.edges.push(edge);
      else byLayer.set(key, { type: edge.edge_type, cross, edges: [edge] });
    }
    for (const { type, cross, edges } of byLayer.values()) {
      context.beginPath();
      for (const edge of edges) {
        const source = byId.get(edge.source_id);
        const target = byId.get(edge.target_id);
        if (!source || !target) continue;
        context.moveTo(source.x, source.y);
        context.lineTo(target.x, target.y);
      }
      context.globalAlpha = cross ? 0.07 : type === 'milestone' ? 0.6 : 0.28;
      context.strokeStyle = EDGE_COLORS[type] || '#8192a8';
      context.lineWidth = Math.max(0.55, ((type === 'milestone' ? 1.15 : 0.75) * (cross ? 0.8 : 1)) / k);
      context.setLineDash(type === 'parent' ? [2.4 / k, 2.7 / k] : []);
      context.stroke();
    }
    context.setLineDash([]);
    context.globalAlpha = 1;

    const weightedComments = new Map<number, GraphEdge[]>();
    for (const edge of visibleEdges) {
      if (edge.origin !== 'comment_collapsed' || (edge.weight ?? 1) <= 1) continue;
      if (layoutMode === 'clustered' && clusterByNode.size > 0
        && clusterByNode.get(edge.source_id) !== clusterByNode.get(edge.target_id)) continue;
      const bucket = Math.min(8, Math.ceil(Math.log2(edge.weight ?? 1)));
      const group = weightedComments.get(bucket);
      if (group) group.push(edge);
      else weightedComments.set(bucket, [edge]);
    }
    for (const [bucket, group] of weightedComments) {
      context.beginPath();
      for (const edge of group) {
        const source = byId.get(edge.source_id);
        const target = byId.get(edge.target_id);
        if (!source || !target) continue;
        context.moveTo(source.x, source.y);
        context.lineTo(target.x, target.y);
      }
      context.globalAlpha = 0.4;
      context.strokeStyle = EDGE_COLORS.mention;
      context.lineWidth = Math.max(0.75, (0.55 + bucket * 0.35) / k);
      context.stroke();
    }
    context.globalAlpha = 1;

    if (selectedId) {
      context.beginPath();
      for (const edge of visibleEdges) {
        if (edge.source_id !== selectedId && edge.target_id !== selectedId) continue;
        const source = byId.get(edge.source_id);
        const target = byId.get(edge.target_id);
        if (!source || !target) continue;
        context.moveTo(source.x, source.y);
        context.lineTo(target.x, target.y);
      }
      context.globalAlpha = 0.82;
      context.strokeStyle = accent;
      context.lineWidth = Math.max(1.3, 1.8 / k);
      context.stroke();
      context.globalAlpha = 1;
    }

    for (const node of visibleNodes) {
      const radius = screenRadius(node, k);
      traceNodeShape(context, node, radius);
      context.fillStyle = graphNodeFill(node);
      context.fill();
      context.globalAlpha = 0.55;
      context.strokeStyle = textColor;
      context.lineWidth = Math.max(0.4, 0.55 / k);
      context.stroke();
      context.globalAlpha = 1;
    }

    for (const id of [selectedId, hoveredId]) {
      if (!id) continue;
      const node = byId.get(id);
      if (!node || !visibleNodeIds.has(id)) continue;
      context.beginPath();
      context.arc(node.x, node.y, screenRadius(node, k) + Math.max(1.8, 3 / k), 0, Math.PI * 2);
      context.strokeStyle = id === selectedId ? accent : '#8290a0';
      context.lineWidth = Math.max(1.4, 1.8 / k);
      context.stroke();
    }
    context.restore();

    context.save();
    context.font = '600 11px Inter, system-ui, -apple-system, sans-serif';
    context.textBaseline = 'top';
    context.lineJoin = 'round';
    const placed: Array<{ x: number; y: number; right: number; bottom: number }> = [];
    const attempted = new Set<string>();
    let drawn = 0;
    const placeLabel = (node: DrawNode): void => {
      if (drawn >= LABEL_LIMIT || attempted.has(node.id) || !visibleNodeIds.has(node.id)) return;
      attempted.add(node.id);
      const screenX = transform.applyX(node.x);
      const screenY = transform.applyY(node.y);
      if (screenX < 0 || screenX > width || screenY < 0 || screenY > height) return;
      const text = node.kind === 'milestone' ? node.title || node.id : node.id;
      const textWidth = context.measureText(text).width;
      const x = screenX + Math.max(4, screenRadius(node, k) * k + 4);
      const y = screenY - 6;
      if (x < 4 || x + textWidth > width - 4 || y < 2 || y + 15 > height - 2) return;
      if (placed.some((box) => !(x + textWidth <= box.x || x >= box.right || y + 15 <= box.y || y >= box.bottom))) return;
      placed.push({ x, y, right: x + textWidth, bottom: y + 15 });
      drawn += 1;
      context.strokeStyle = surfaceColor;
      context.lineWidth = 3;
      context.strokeText(text, x, y);
      context.fillStyle = textColor;
      context.fillText(text, x, y);
    };
    if (selectedNode) placeLabel(selectedNode);
    if (hoveredNode) placeLabel(hoveredNode);
    for (const node of rankedVisible) {
      if (drawn >= LABEL_LIMIT) break;
      placeLabel(node);
    }
    context.restore();
    if (labelsShown !== drawn) labelsShown = drawn;
  }

  function hitTest(clientX: number, clientY: number): DrawNode | null {
    if (!canvas) return null;
    const rect = canvas.getBoundingClientRect();
    const px = clientX - rect.left;
    const py = clientY - rect.top;
    let best: DrawNode | null = null;
    let bestDistance = Infinity;
    const k = transform.k;
    for (const node of visibleNodes) {
      const dx = transform.applyX(node.x) - px;
      const dy = transform.applyY(node.y) - py;
      const distance = dx * dx + dy * dy;
      const limit = screenRadius(node, k) * k + 5;
      if (distance <= limit * limit && distance < bestDistance) {
        best = node;
        bestDistance = distance;
      }
    }
    return best;
  }

  function onCanvasClick(event: MouseEvent): void {
    const node = hitTest(event.clientX, event.clientY);
    if (node) selectNode(node.id);
  }

  function onCanvasPointerMove(event: PointerEvent): void {
    if (event.buttons !== 0) return;
    const node = hitTest(event.clientX, event.clientY);
    if (hoveredId !== (node?.id ?? null)) hoveredId = node?.id ?? null;
  }

  $effect(() => {
    const currentCanvas = canvas;
    if (!currentCanvas) return;
    zoomBehavior = zoom<HTMLCanvasElement, unknown>()
      .scaleExtent([0.03, 18])
      .on('zoom', (event) => {
        transform = event.transform;
        zoomPercent = Math.round(event.transform.k * 100);
        if (event.sourceEvent) userAdjustedView = true;
        scheduleDraw();
      });
    select(currentCanvas).call(zoomBehavior).on('dblclick.zoom', null);
    const observer = new ResizeObserver(() => resizeCanvas());
    if (stage) observer.observe(stage);
    const themeObserver = new MutationObserver(() => scheduleDraw());
    themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
    const onGestureStart = (event: Event) => {
      event.preventDefault();
      const gesture = event as Event & { scale?: number };
      gestureStartScale = gesture.scale || 1;
      gestureStartZoom = transform.k;
    };
    const onGestureChange = (event: Event) => {
      event.preventDefault();
      const behavior = zoomBehavior;
      if (!behavior) return;
      userAdjustedView = true;
      const gesture = event as Event & { scale?: number; clientX?: number; clientY?: number };
      const factor = (gesture.scale || 1) / gestureStartScale;
      const rect = currentCanvas.getBoundingClientRect();
      const point: [number, number] = [
        gesture.clientX === undefined ? rect.width / 2 : gesture.clientX - rect.left,
        gesture.clientY === undefined ? rect.height / 2 : gesture.clientY - rect.top,
      ];
      const zoom = Math.min(18, Math.max(0.03, gestureStartZoom * factor));
      select(currentCanvas).call(behavior.scaleTo, zoom, point);
    };
    const onGestureEnd = (event: Event) => event.preventDefault();
    currentCanvas.addEventListener('gesturestart', onGestureStart, { passive: false });
    currentCanvas.addEventListener('gesturechange', onGestureChange, { passive: false });
    currentCanvas.addEventListener('gestureend', onGestureEnd, { passive: false });
    resizeCanvas();
    return () => {
      observer.disconnect();
      themeObserver.disconnect();
      currentCanvas.removeEventListener('gesturestart', onGestureStart);
      currentCanvas.removeEventListener('gesturechange', onGestureChange);
      currentCanvas.removeEventListener('gestureend', onGestureEnd);
      select(currentCanvas).on('.zoom', null);
      zoomBehavior = undefined;
    };
  });

  onMount(() => {
    const onKey = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      const editable = target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT' || target.isContentEditable);
      if (event.key.toLowerCase() === 'f' && !event.repeat && !event.metaKey && !event.ctrlKey && !event.altKey && !editable) {
        event.preventDefault();
        onFocusChange(!focusMode);
        return;
      }
      if (event.key !== '/' || event.metaKey || event.ctrlKey || event.altKey) return;
      if (editable) return;
      event.preventDefault();
      searchInput?.focus();
      searchInput?.select();
    };
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
    };
  });

  onDestroy(() => {
    destroyed = true;
    if (resizeLayoutTimer !== undefined) window.clearTimeout(resizeLayoutTimer);
    loadSequence += 1;
    invalidateEdaRequest();
    activeRequest?.abort();
  });
</script>

<section class="repository-section graph-explorer" class:graph-focus={focusMode} aria-labelledby="graph-title"
  data-layout-mode={layoutMode} data-force-layout-runs={forceLayoutRuns}
  data-time-layout={timeLayout?.kind ?? 'none'}
  data-time-field={timeLayout?.kind === 'hilbert' ? 'hsluv' : 'none'}
  data-hilbert-side={timeLayout?.kind === 'hilbert' ? timeLayout.side : undefined}
  data-timeline-nodes-contained={timeLayout?.kind === 'timeline' ? timelineNodesContained : undefined}
  data-timeline-min-node-radius={timeLayout?.kind === 'timeline' ? timelineMinNodeRadius.toFixed(2) : undefined}>
  <div class="section-heading">
    <div>
      <p class="section-kicker">BOUNDED CACHE GRAPH</p>
      <h2 id="graph-title">Entity connectivity</h2>
      <p class="graph-intro">Inspect typed relationships between cached entities. Direction is source → target; extracted mentions and stored links stay separate. Opening this view makes no GitCode request.</p>
    </div>
    {#if payload}
      <dl class="graph-stats" aria-label="Graph counts">
        <div><dt>Nodes</dt><dd>{num(counts?.nodes ?? 0)}</dd></div>
        <div><dt>Typed edges</dt><dd>{num(counts?.edges ?? 0)}</dd></div>
        <div><dt>Self-mentions excluded</dt><dd>{num(counts?.self_mentions ?? 0)}</dd></div>
      </dl>
    {/if}
  </div>

  <div class="graph-focus-bar">
    {#if focusMode}<p class="helper">Focus graph hides Admin navigation and the entity inspector. Filters, selection, and layout stay. A view you have zoomed or panned keeps that view when the canvas changes size.</p>{/if}
    <button type="button" class="graph-focus-toggle" aria-pressed={focusMode} aria-controls="graph-canvas-region"
      title={focusMode ? 'Exit focus graph (F)' : 'Focus graph (F)'} onclick={() => onFocusChange(!focusMode)}>
      {#if focusMode}<Minimize2 size={14} aria-hidden="true" /> Exit focus{:else}<Maximize2 size={14} aria-hidden="true" /> Focus graph{/if}
    </button>
  </div>

  {#if phase === 'loading' || phase === 'paging' || phase === 'layout'}
    <div class="graph-state" role="status" aria-live="polite">
      <span class="graph-spinner" aria-hidden="true"></span>
      <div><strong>{phase === 'layout' ? 'Laying out the graph' : phase === 'paging' ? 'Continuing by bounded pages' : 'Reading cached graph'}</strong><span>{progress}</span></div>
    </div>
  {:else if phase === 'error'}
    <div class="action-result error graph-error" role="alert">
      <div><strong>Graph observation unavailable</strong><span>{loadError}</span></div>
      <button type="button" class="primary-action" onclick={retry}>Retry graph read</button>
    </div>
  {:else if phase === 'empty'}
    <div class="empty-state"><h3>No cached entities to graph</h3><p>This repository binding has no cached source records yet. Use the existing bounded maintenance and sync controls to populate the cache.</p></div>
  {:else if payload}
    {#if notice}<div class="historical-note"><div><strong>Bounded page fallback</strong><p>{notice}</p></div></div>{/if}
    <div class="graph-freshness">
      <div>
        <strong>Cache snapshot</strong>
        <span>Revision <code>{payload.revision}</code> · generated {humanTime(payload.generated_at)} · mention backfill {payload.counts.mention_backfill} ({num(payload.counts.mention_backfill_scanned)} scanned, {num(payload.counts.mention_backfill_limited)} limited).</span>
        <span>{lastSync ? `Last retained sync: ${humanTime(lastSync)}.` : 'No retained sync event is available.'} Remote coverage is unknown.</span>
      </div>
      <button type="button" class="text-action" onclick={onOpenMaintenance}>Open maintenance controls</button>
    </div>

    <div class="graph-controls">
      <div class="graph-search">
        <label for="graph-search">Search by stable ID or title</label>
        <div class="graph-search-box">
          <Search size={15} aria-hidden="true" />
          <input id="graph-search" bind:this={searchInput} bind:value={searchText} onkeydown={onSearchKeyDown}
            type="search" autocomplete="off" spellcheck="false" placeholder="ISSUE-42 or a title word"
            aria-controls="graph-search-results" aria-describedby="graph-search-hint" />
        </div>
        <p id="graph-search-hint" class="helper">Case-insensitive substring search; up to 10 matches. Press <kbd>/</kbd> to focus.</p>
        {#if searchText.trim()}
          <div class="graph-search-results" id="graph-search-results" role="region" aria-label="Search results">
            {#if searchResults.length === 0}
              <p class="helper">No cached entity matches “{searchText.trim()}”.</p>
            {:else}
              <span class="helper">{searchResults.length} matching cached {searchResults.length === 1 ? 'entity' : 'entities'}</span>
              <ul>
                {#each searchResults as result}
                  <li>
                    <button type="button" onclick={() => chooseSearchResult(result.id)} aria-label={`Select ${result.id}, ${kindLabel(result.kind)}, ${result.title}`}>
                      <strong>{result.id}</strong><span>{result.title || '(no title)'}</span><small>{kindLabel(result.kind)} · {num(result.degree)} neighbors</small>
                    </button>
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        {/if}
      </div>

      <fieldset class="graph-scope">
        <legend>Graph scope</legend>
        <div class="graph-segmented">
          <button type="button" class:active={scope === 'core'} aria-pressed={scope === 'core'} onclick={() => setScope('core')}>Core <small>{num(coreCount)}</small></button>
          <button type="button" class:active={scope === 'all'} aria-pressed={scope === 'all'} onclick={() => setScope('all')}>All <small>{num(allNodes.length)}</small></button>
        </div>
        <p class="helper">{scope === 'core' ? 'Issue, pull request, and milestone nodes.' : scope === 'ego' ? 'Selected entity and its enabled-layer neighbors.' : collapseComments ? 'All cached sources except comment nodes; comment mentions become weighted edges.' : 'All cached sources, including comments, wiki, and labels.'}</p>
      </fieldset>

      <fieldset class="graph-filters">
        <legend>Edge layers <span class="graph-layer-count-explainer">visible / total</span></legend>
        <div class="graph-layer-list">
          {#each layerNames as layer}
            <label>
              <input type="checkbox" bind:checked={layers[layer]} onchange={resetKeyCandidate} />
              <span>{layer}</span><small title="Visible edges in this view / total typed edges in the cache">{num(visibleLayerCounts[layer] ?? 0)} / {num(layerCount(layer))}</small>
            </label>
          {/each}
        </div>
        {#if hiddenEnabledLayers.length > 0}
          <div class="graph-hidden-layers" role="status">
            <strong>No visible edges: {hiddenEnabledLayers.join(', ')}</strong>
            <span>Only edges whose source and target nodes pass the scope, kind, and comment-collapse filters are drawn.</span>
            {#if hiddenEnabledLayers.includes('parent') && parentEdgesAreCommentSourced}
              <span>Parent edges in this graph come from comment nodes. Show comments to draw them.</span>
              <button type="button" class="text-action" onclick={showCommentSources}>Show comment sources (All + no collapse)</button>
            {/if}
          </div>
        {/if}
        <label class="graph-kind-filter" for="graph-kind">Node kind
          <select id="graph-kind" bind:value={kindFilter} onchange={resetKeyCandidate}>
            <option value="">All kinds</option>
            {#each kindOptions as option}<option value={option.name}>{kindLabel(option.name)} ({num(option.count)})</option>{/each}
          </select>
        </label>
      </fieldset>

      <div class="graph-view-controls">
        <label class="graph-collapse-toggle">
          <input type="checkbox" bind:checked={collapseComments} onchange={onCollapseCommentsChange} />
          <span>Collapse comments into weighted edges</span>
        </label>
        {#if collapseComments}
          <p class="helper">{num(commentStats.removed)} comment nodes → {num(commentStats.derived)} weighted edges</p>
        {/if}
        <label class="graph-layout-picker" for="graph-layout-mode">Overview layout
          <select id="graph-layout-mode" bind:value={layoutMode} onchange={onLayoutModeChange}>
            <option value="force">Force (d3, default)</option>
            <option value="clustered">Clustered force (experimental)</option>
            <option value="components">Components + BFS (experimental)</option>
            <option value="eda">EDA-like (experimental)</option>
            <option value="timeline">Lifecycle timeline</option>
            <option value="hilbert">Hilbert curve — HSLuv time field</option>
          </select>
        </label>
        {#if layoutNotice}<p class="helper graph-layout-notice" role="status">{layoutNotice}</p>{/if}
        <button type="button" class="text-action" onclick={resetView}>Reset filters and view</button>
      </div>
    </div>

    <div class="graph-legend" aria-label="Graph encoding legend">
      <span class="graph-legend-title">Encoding</span>
      <span class="graph-legend-item"><i class="graph-legend-shape issue" aria-hidden="true"></i>issue · circle</span>
      <span class="graph-legend-item"><i class="graph-legend-shape pr" aria-hidden="true"></i>pull request · diamond</span>
      <span class="graph-legend-item"><i class="graph-legend-shape milestone" aria-hidden="true"></i>milestone · square</span>
      <span class="graph-legend-divider" aria-hidden="true"></span>
      <span class="graph-legend-title">Exact status · lightness</span>
      <span class="graph-legend-item"><i class="graph-legend-status status-open" aria-hidden="true"></i>open {num(statusCounts.open ?? 0)}</span>
      <span class="graph-legend-item"><i class="graph-legend-status status-merged" aria-hidden="true"></i>merged {num(statusCounts.merged ?? 0)}</span>
      <span class="graph-legend-item"><i class="graph-legend-status status-closed" aria-hidden="true"></i>closed {num(statusCounts.closed ?? 0)}</span>
    </div>

    {#if timeLayout?.kind === 'timeline'}
      <p class="graph-time-summary" role="status">{timelineSummaryText}</p>
    {/if}
    {#if timeLayout?.kind === 'hilbert'}
      <div class="graph-time-legend" role="group" aria-label="Creation-time field legend">
        <span>Creation-time field · HSLuv lightness</span>
        <span class="graph-time-ramp">
          <svg class="graph-time-gradient" viewBox="0 0 100 10" preserveAspectRatio="none" aria-hidden="true">
            <defs>
              <linearGradient id="graph-time-field-gradient" x1="0" y1="0" x2="1" y2="0">
                {#each TIME_FIELD_LEGEND_STOPS as color, index}
                  <stop offset={`${index / (TIME_FIELD_LEGEND_STOPS.length - 1) * 100}%`} stop-color={color}></stop>
                {/each}
              </linearGradient>
            </defs>
            <rect width="100" height="10" fill="url(#graph-time-field-gradient)"></rect>
          </svg>
          <span class="graph-time-extent"><span>earlier</span><span>later</span></span>
        </span>
        <span class="graph-time-hilbert">Hilbert cells {timeLayout.side} × {timeLayout.side} · background alpha {TIME_FIELD_ALPHA} · edges 0.28+</span>
      </div>
    {/if}

    <div class="graph-layout">
      <div class="graph-stage-column">
        <div class="graph-stage" id="graph-canvas-region" bind:this={stage}>
          <!-- The canvas is a custom keyboard widget with explicit arrow/Enter handling and a text-described procedure. -->
          <!-- svelte-ignore a11y_no_interactive_element_to_noninteractive_role -->
          <canvas bind:this={canvas} class="graph-canvas" tabindex="0" role="application" data-labels-shown={labelsShown}
            aria-label={`Interactive cached entity graph. ${num(visibleNodes.length)} visible nodes and ${num(visibleEdges.length)} visible typed edges. Click a node for detail, use arrow keys to move a candidate and Enter to select.`}
            aria-describedby="graph-canvas-help"
            onclick={onCanvasClick} onpointermove={onCanvasPointerMove} onpointerleave={() => hoveredId = null} onkeydown={onCanvasKeyDown}></canvas>
          <div class="graph-overlay graph-overlay-top" aria-live="polite">{num(visibleNodes.length)} nodes · {num(visibleEdges.length)} edges visible</div>
          <div class="graph-overlay graph-overlay-bottom" aria-hidden="true">{hoveredNode ? `${hoveredNode.id} · ${hoveredNode.title}` : 'Click a node to inspect it. Drag to pan, wheel to zoom.'}</div>
          <div class="graph-zoom" role="group" aria-label="Graph zoom">
            <button type="button" aria-label="Zoom in" onclick={() => zoomBy(1.35)}>+</button>
            <button type="button" aria-label="Zoom out" onclick={() => zoomBy(1 / 1.35)}>−</button>
            <button type="button" aria-label="Fit graph to view" onclick={fitGraphToView}>Fit</button>
          </div>
          <span class="graph-zoom-readout" aria-hidden="true">{zoomPercent}%</span>
        </div>
        <p id="graph-canvas-help" class="helper">The canvas is keyboard-operable: use arrow keys to move the candidate ring, Enter to select, and Escape to clear. Drag the background to pan and use the mouse wheel, trackpad pinch, or zoom buttons to zoom. With comment collapse on, issue-comment and PR-comment nodes become weighted mention edges from their parent issue or PR; wider mention edges mean more comments cite the same target. The default Force overview is a one-shot deterministic d3-force layout. Clustered force uses Louvain local-moving communities, per-cluster packing anchors, collision, and translucent community hulls; Components + BFS packs weak components as BFS-ordered grids. The EDA-like overview starts from Force, then alternates neighbor-centroid LSAP grid legalization rounds with bounded TWL swap passes and reports crossing counts for bounded edge sets (straight edges, no router). The Lifecycle timeline uses created_at for horizontal position and updated_at for faint lifetime bars, with separate non-terminal, terminal, and (when present) unknown-status lanes. The Hilbert curve is the only space-filling layout: nodes follow created_at order with an id tie-break through a Hilbert traversal, and its background field averages creation time per block using an HSLuv lightness ramp. Kind uses hue and shape; exact status uses lightness. Missing or invalid creation timestamps fall back to Force with a visible notice. The neighborhood view places the selected entity at the center with its neighbors on radial rings. Positions are not a semantic coordinate system or saved layout. Self-mentions are excluded from connectivity. Parent and mention edges with the same endpoints remain distinct.</p>
        {#if visibleNodes.length === 0}
          <p class="graph-no-visible" role="status">No nodes match the current scope, kind, and layer filters. Reset filters or choose “All”.</p>
        {/if}
      </div>

      <aside class="graph-detail" aria-label="Entity detail">
        {#if selectedNode}
          <div class="graph-detail-heading">
            <div><span class="section-kicker">ENTITY CARD</span><span class="graph-kind-badge">{kindLabel(selectedNode.kind)}</span></div>
            <button type="button" class="text-action" onclick={clearSelection}>Clear selection</button>
          </div>
          <h3>{selectedNode.title || selectedNode.id}</h3>
          <code>{selectedNode.id}</code>
          <dl class="graph-detail-meta">
            <div><dt>Status</dt><dd>{selectedNode.status || 'unknown'}</dd></div>
            <div><dt>Path</dt><dd>{selectedNode.path || '—'}</dd></div>
            <div><dt>Connectivity degree</dt><dd>{num(selectedNode.degree)}</dd></div>
            <div><dt>Unique neighbors</dt><dd>{num(selectedNode.uniqueNeighborDegree)}</dd></div>
            <div><dt>Mention in / out</dt><dd>{num(selectedNode.mentionIn)} / {num(selectedNode.mentionOut)}</dd></div>
            <div><dt>Stored in / out</dt><dd>{num(selectedNode.storedIn)} / {num(selectedNode.storedOut)}</dd></div>
          </dl>
          <div class="graph-detail-actions">
            <button type="button" class="primary-action" aria-pressed={scope === 'ego'} onclick={toggleEgo}>{scope === 'ego' ? 'Exit neighborhood' : 'Show neighborhood'}</button>
            <button type="button" onclick={() => zoomToNode(selectedNode)}>Zoom to entity</button>
          </div>
          <h4>Neighbors <span>{num(neighborGroups.length)}</span></h4>
          <p class="helper">← incoming / → outgoing is relative to the selected entity. Disabled layers are omitted.</p>
          {#if neighborGroups.length === 0}
            <p class="helper">No enabled-layer neighbors for this entity.</p>
          {:else}
            <div class="graph-neighbors">
              {#each neighborGroups.slice(0, neighborLimit) as group}
                <button type="button" class="graph-neighbor" onclick={() => selectNode(group.node.id, true)} aria-label={`Select neighbor ${group.node.id}, ${kindLabel(group.node.kind)}, ${group.node.title}`}>
                  <strong>{group.node.id}</strong>
                  <span>{group.node.title || '(no title)'}</span>
                  <small>{group.relations.join(' · ')}</small>
                </button>
              {/each}
            </div>
            {#if neighborGroups.length > neighborLimit}
              <button type="button" class="text-action" onclick={() => neighborLimit += 40}>Show more neighbors ({num(neighborGroups.length - neighborLimit)} remaining)</button>
            {/if}
          {/if}
        {:else}
          <span class="section-kicker">ENTITY CARD</span>
          <h3>Select an entity</h3>
          <p class="helper">Choose a node on the canvas, a search result, or one of the most connected entities below. Keyboard users can cycle canvas candidates with arrow keys and press Enter.</p>
          <h4>Most connected</h4>
          <div class="graph-neighbors">
            {#each topConnected as node}
              <button type="button" class="graph-neighbor" onclick={() => selectNode(node.id, true)} aria-label={`Select ${node.id}, ${kindLabel(node.kind)}, ${node.title}`}>
                <strong>{node.id}</strong><span>{node.title || '(no title)'}</span><small>{kindLabel(node.kind)} · {num(node.degree)} neighbors</small>
              </button>
            {/each}
          </div>
        {/if}
      </aside>
    </div>
    <div class="sr-only" aria-live="polite">{liveMessage}</div>
  {/if}
</section>

<style>
  .graph-explorer { min-width: 0; }
  .graph-intro { max-width: 760px; margin: 8px 0 0; color: var(--muted); font-size: 12px; line-height: 1.55; }
  .graph-stats { display: flex; flex-wrap: wrap; gap: 22px; margin: 0; }
  .graph-stats div { min-width: 76px; }
  .graph-stats dt { color: var(--muted); font-size: 10px; text-transform: uppercase; letter-spacing: .05em; }
  .graph-stats dd { margin: 3px 0 0; font: 650 17px ui-monospace, SFMono-Regular, Menlo, monospace; }
  .graph-state { min-height: 190px; display: flex; align-items: center; justify-content: center; gap: 14px; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); }
  .graph-state div { display: grid; gap: 5px; }
  .graph-state span:not(.graph-spinner) { color: var(--muted); font-size: 12px; }
  .graph-spinner { width: 21px; height: 21px; border: 2px solid var(--line); border-top-color: var(--accent); border-radius: 50%; animation: graph-spin .8s linear infinite; }
  .graph-error { margin-top: 16px; display: flex; align-items: center; justify-content: space-between; gap: 16px; }
  .graph-error > div { display: grid; gap: 4px; }
  .graph-freshness { display: flex; align-items: flex-start; justify-content: space-between; gap: 18px; margin: 18px 0 0; padding: 12px 14px; border: 1px solid var(--line-soft); border-radius: 8px; background: color-mix(in srgb, var(--accent-soft) 38%, var(--surface)); color: var(--muted); font-size: 11px; line-height: 1.55; }
  .graph-freshness div { display: grid; gap: 3px; }
  .graph-freshness strong { color: var(--text); font-size: 12px; }
  .graph-freshness code, .graph-detail code, .graph-neighbor small { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
  .graph-freshness .text-action { flex: none; }
  .graph-focus-bar { display: flex; align-items: center; justify-content: flex-end; gap: 12px; margin-top: 10px; }
  .graph-focus-bar .helper { flex: 1; margin: 0; }
  .graph-focus-toggle { min-height: 32px; padding: 0 11px; border: 1px solid var(--line); border-radius: 6px; display: inline-flex; align-items: center; gap: 6px; background: var(--surface); color: var(--text); cursor: pointer; font-size: 11px; font-weight: 650; }
  .graph-focus-toggle:hover { border-color: var(--accent); }
  .graph-explorer.graph-focus { margin-top: 0; }
  .graph-focus .section-heading, .graph-focus .graph-freshness { display: none; }
  .graph-focus .graph-focus-bar { margin-top: 0; margin-bottom: 7px; }
  .graph-focus .graph-controls { display: flex; align-items: center; margin-top: 0; padding: 10px 12px; }
  .graph-focus .graph-controls > :not(.graph-view-controls) { display: none; }
  .graph-focus .graph-view-controls { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 8px 14px; }
  .graph-focus .graph-view-controls .graph-collapse-toggle,
  .graph-focus .graph-view-controls > .helper:not(.graph-layout-notice) { display: none; }
  .graph-focus .graph-layout-picker { display: flex; align-items: center; gap: 8px; flex: none; }
  .graph-focus .graph-layout-picker select { width: auto; max-width: 320px; }
  .graph-focus .graph-layout-picker + .graph-layout-notice { flex: 1 1 360px; margin: 0; }
  .graph-focus .graph-view-controls .text-action { flex: none; }
  .graph-focus .graph-layout { grid-template-columns: minmax(0, 1fr); }
  .graph-focus .graph-detail { display: none; }
  .graph-focus .graph-stage { height: max(520px, calc(100vh - 312px)); }
  .graph-controls { display: grid; grid-template-columns: minmax(250px, 1.25fr) minmax(180px, .75fr) minmax(250px, 1fr) minmax(170px, .7fr); gap: 18px; margin-top: 16px; padding: 15px; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); }
  .graph-controls > * { min-width: 0; }
  .graph-controls label, .graph-controls legend { color: var(--text); font-size: 11px; font-weight: 650; }
  .graph-controls fieldset { min-width: 0; margin: 0; padding: 0; border: 0; }
  .graph-search { position: relative; min-width: 0; }
  .graph-search-box { display: flex; align-items: center; gap: 7px; padding: 0 9px; margin-top: 6px; border: 1px solid var(--line); border-radius: 6px; background: var(--page); color: var(--muted); }
  .graph-search-box input { width: 100%; min-height: 34px; border: 0; outline: 0; background: transparent; color: var(--text); font: inherit; }
  .graph-search-box:focus-within { outline: 2px solid color-mix(in srgb, var(--accent) 55%, transparent); outline-offset: 2px; }
  .graph-search-results { position: absolute; z-index: 5; top: calc(100% + 5px); left: 0; right: 0; max-height: 390px; overflow: auto; padding: 10px; border: 1px solid var(--line); border-radius: 7px; background: var(--surface); box-shadow: 0 10px 28px rgba(0, 0, 0, .16); }
  .graph-search-results ul { display: grid; gap: 4px; margin: 7px 0 0; padding: 0; list-style: none; }
  .graph-search-results button { width: 100%; display: grid; gap: 2px; padding: 8px; border: 0; border-radius: 5px; background: transparent; color: var(--text); text-align: left; cursor: pointer; }
  .graph-search-results button:hover, .graph-search-results button:focus-visible { background: var(--accent-soft); }
  .graph-search-results button strong { font: 650 12px ui-monospace, SFMono-Regular, Menlo, monospace; }
  .graph-search-results button span { overflow: hidden; color: var(--text); font-size: 12px; text-overflow: ellipsis; white-space: nowrap; }
  .graph-search-results button small { color: var(--muted); font-size: 10px; }
  .helper { margin: 6px 0 0; color: var(--muted); font-size: 11px; line-height: 1.45; }
  kbd { padding: 1px 4px; border: 1px solid var(--line); border-radius: 3px; background: var(--page); font: 11px ui-monospace, monospace; }
  .graph-segmented { display: grid; grid-template-columns: 1fr 1fr; gap: 4px; margin-top: 6px; padding: 3px; border: 1px solid var(--line); border-radius: 7px; background: var(--page); }
  .graph-segmented button { min-height: 33px; border: 0; border-radius: 5px; background: transparent; color: var(--muted); cursor: pointer; font-size: 12px; }
  .graph-segmented button.active { background: var(--accent-soft); color: var(--accent-dark); font-weight: 650; }
  .graph-segmented small { color: var(--muted); font-size: 10px; }
  .graph-layer-list { display: flex; flex-wrap: wrap; gap: 8px 12px; margin-top: 6px; }
  .graph-layer-list label { display: inline-flex; align-items: center; gap: 5px; padding: 4px 0; cursor: pointer; font-size: 11px; }
  .graph-layer-list small { color: var(--muted); font: 10px ui-monospace, monospace; }
  .graph-layer-count-explainer { color: var(--muted); font-size: 10px; font-weight: 400; }
  .graph-hidden-layers { display: grid; gap: 4px; margin-top: 8px; padding: 8px; border: 1px solid color-mix(in srgb, var(--warning) 40%, var(--line)); border-radius: 5px; background: color-mix(in srgb, var(--warning-soft) 62%, transparent); color: var(--muted); font-size: 10px; line-height: 1.45; }
  .graph-hidden-layers strong { color: var(--warning-text); font-size: 11px; }
  .graph-hidden-layers .text-action { justify-self: start; font-size: 10px; }
  .graph-kind-filter { display: grid; gap: 5px; margin-top: 8px; }
  .graph-kind-filter select { min-height: 32px; padding: 0 6px; border: 1px solid var(--line); border-radius: 5px; background: var(--page); color: var(--text); font: inherit; }
  .graph-view-controls { display: grid; align-content: start; gap: 6px; }
  .graph-collapse-toggle { display: flex; align-items: center; gap: 6px; cursor: pointer; color: var(--text); font-size: 11px; font-weight: 650; }
  .graph-layout-picker { display: grid; gap: 5px; color: var(--muted); font-size: 11px; font-weight: 650; }
  .graph-layout-picker select { width: 100%; min-width: 0; max-width: 100%; min-height: 32px; padding: 0 6px; border: 1px solid var(--line); border-radius: 5px; background: var(--page); color: var(--text); font: inherit; }
  .graph-legend { display: flex; flex-wrap: wrap; align-items: center; gap: 7px 13px; margin-top: 14px; padding: 9px 12px; border: 1px solid var(--line-soft); border-radius: 7px; background: var(--surface); color: var(--muted); font-size: 10px; line-height: 1.4; }
  .graph-legend-title { color: var(--text); font-size: 10px; font-weight: 700; }
  .graph-legend-item { display: inline-flex; align-items: center; gap: 5px; white-space: nowrap; }
  .graph-legend-shape { width: 10px; height: 10px; display: inline-block; flex: none; }
  .graph-legend-shape.issue, .graph-legend-status { width: 10px; height: 10px; display: inline-block; flex: none; border-radius: 50%; }
  .graph-legend-shape.issue { background: hsl(212, 72%, 60%); }
  .graph-legend-status.status-open { background: hsl(212, 72%, 72%); }
  .graph-legend-status.status-merged { background: hsl(212, 72%, 56%); }
  .graph-legend-status.status-closed { background: hsl(212, 72%, 38%); }
  .graph-legend-shape.pr { background: hsl(157, 72%, 50%); transform: rotate(45deg); }
  .graph-legend-shape.milestone { background: hsl(43, 72%, 52%); border-radius: 1px; }
  .graph-legend-divider { width: 1px; height: 15px; flex: none; background: var(--line); }
  .graph-time-summary { margin: 10px 0 0; color: var(--muted); font-size: 11px; line-height: 1.5; }
  .graph-time-legend { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 14px; margin-top: 10px; color: var(--muted); font-size: 10px; line-height: 1.4; }
  .graph-time-ramp { display: grid; gap: 2px; width: min(250px, 100%); }
  .graph-time-gradient { display: block; width: 100%; height: 10px; overflow: hidden; border: 1px solid color-mix(in srgb, var(--text) 18%, transparent); border-radius: 3px; }
  .graph-time-extent { display: flex; justify-content: space-between; color: var(--subtle); font-size: 9px; }
  .graph-time-hilbert { flex-basis: 100%; color: var(--subtle); }
  .graph-layout { display: grid; grid-template-columns: minmax(0, 1fr) 292px; gap: 16px; margin-top: 16px; align-items: start; }
  .graph-stage-column { min-width: 0; }
  .graph-stage { position: relative; height: min(67vh, 650px); min-height: 410px; overflow: hidden; border: 1px solid var(--line); border-radius: 9px; background-color: var(--surface); background-image: radial-gradient(var(--line-soft) 1px, transparent 1px); background-size: 19px 19px; }
  .graph-canvas { width: 100%; height: 100%; display: block; touch-action: none; cursor: crosshair; }
  .graph-canvas:focus-visible { outline: 3px solid color-mix(in srgb, var(--accent) 65%, transparent); outline-offset: -4px; }
  .graph-overlay { position: absolute; z-index: 2; pointer-events: none; padding: 6px 9px; border: 1px solid var(--line-soft); border-radius: 5px; background: color-mix(in srgb, var(--surface) 91%, transparent); color: var(--muted); font-size: 10px; }
  .graph-overlay-top { top: 10px; left: 10px; }
  .graph-overlay-bottom { bottom: 10px; left: 10px; max-width: calc(100% - 120px); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .graph-zoom { position: absolute; z-index: 3; top: 10px; right: 10px; display: flex; gap: 3px; }
  .graph-zoom button { min-width: 31px; height: 31px; padding: 0 7px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface); color: var(--text); cursor: pointer; font-size: 12px; }
  .graph-zoom-readout { position: absolute; z-index: 2; right: 12px; bottom: 12px; color: var(--muted); font: 10px ui-monospace, monospace; }
  .graph-no-visible { margin: 12px 0 0; padding: 12px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--muted); font-size: 12px; }
  .graph-detail { min-width: 0; max-height: 715px; overflow: auto; padding: 16px; border: 1px solid var(--line); border-radius: 9px; background: var(--surface); box-shadow: var(--shadow); }
  .graph-detail-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; }
  .graph-detail-heading > div { display: grid; gap: 6px; }
  .graph-detail h3 { margin: 10px 0 5px; color: var(--text); font-size: 17px; line-height: 1.25; }
  .graph-detail h4 { margin: 20px 0 3px; font-size: 12px; }
  .graph-detail h4 span { color: var(--muted); font-weight: 400; }
  .graph-detail > code { display: block; overflow-wrap: anywhere; color: var(--accent-dark); font-size: 11px; }
  .graph-kind-badge { display: inline-block; padding: 3px 6px; border-radius: 4px; background: var(--accent-soft); color: var(--accent-dark); font-size: 10px; font-weight: 650; }
  .graph-detail-meta { display: grid; grid-template-columns: 1fr 1fr; gap: 9px 12px; margin: 15px 0 0; }
  .graph-detail-meta div:last-child { grid-column: 1 / -1; }
  .graph-detail-meta dt { color: var(--muted); font-size: 10px; }
  .graph-detail-meta dd { margin: 3px 0 0; overflow-wrap: anywhere; font-size: 11px; }
  .graph-detail-actions { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 14px; }
  .graph-detail-actions button { min-height: 32px; border: 1px solid var(--line); border-radius: 5px; background: var(--page); color: var(--text); cursor: pointer; font-size: 11px; }
  .graph-detail-actions .primary-action { border-color: var(--accent); background: var(--accent); color: #fff; }
  .graph-neighbors { display: grid; gap: 4px; margin-top: 9px; }
  .graph-neighbor { width: 100%; display: grid; gap: 2px; padding: 8px; border: 1px solid var(--line-soft); border-radius: 5px; background: var(--page); color: var(--text); text-align: left; cursor: pointer; }
  .graph-neighbor:hover, .graph-neighbor:focus-visible { border-color: var(--accent); background: var(--accent-soft); }
  .graph-neighbor strong { font: 650 11px ui-monospace, SFMono-Regular, Menlo, monospace; }
  .graph-neighbor span { overflow: hidden; color: var(--muted); font-size: 11px; text-overflow: ellipsis; white-space: nowrap; }
  .graph-neighbor small { color: var(--muted); font-size: 9px; line-height: 1.5; overflow-wrap: anywhere; }
  .text-action { padding: 0; border: 0; background: transparent; color: var(--accent-dark); cursor: pointer; font: inherit; text-decoration: underline; text-underline-offset: 2px; }
  .sr-only { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0, 0, 0, 0); white-space: nowrap; border: 0; }
  @keyframes graph-spin { to { transform: rotate(360deg); } }
  @media (max-width: 1150px) {
    .graph-controls { grid-template-columns: 1fr 1fr; }
    .graph-layout { grid-template-columns: minmax(0, 1fr) 260px; }
  }
  @media (max-width: 850px) {
    .graph-layout { grid-template-columns: 1fr; }
    .graph-detail { max-height: none; }
    .graph-stage { height: 58vh; min-height: 360px; }
    .graph-freshness, .graph-error { align-items: flex-start; flex-direction: column; }
  }
  @media (max-width: 560px) {
    .graph-controls { grid-template-columns: 1fr; }
    .graph-stats { gap: 14px; }
    .graph-overlay-bottom { display: none; }
  }
  @media (prefers-reduced-motion: reduce) {
    .graph-spinner { animation: none; }
    *, *::before, *::after { scroll-behavior: auto !important; transition: none !important; animation: none !important; }
  }
</style>
