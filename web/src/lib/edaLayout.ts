export interface EdaNode {
  id: string;
  x: number;
  y: number;
}

export interface EdaEdge {
  source_id: string;
  target_id: string;
}

export interface EdaLayoutResult {
  columns: number;
  rows: number;
  cell: number;
  twlBefore: number;
  twlAfter: number;
  swaps: number;
}

interface FlowEdge {
  to: number;
  reverse: number;
  capacity: number;
  cost: number;
}

interface Candidate {
  cell: number;
  cost: number;
}

function twl(nodes: EdaNode[], edges: EdaEdge[]): number {
  const byId = new Map(nodes.map((node) => [node.id, node]));
  let total = 0;
  for (const edge of edges) {
    if (edge.source_id === edge.target_id) continue;
    const source = byId.get(edge.source_id);
    const target = byId.get(edge.target_id);
    if (!source || !target) continue;
    total += Math.hypot(source.x - target.x, source.y - target.y);
  }
  return total;
}

function nearestCells(
  idealX: number,
  idealY: number,
  columns: number,
  rows: number,
  limit: number,
): Candidate[] {
  const candidates: Candidate[] = [];
  for (let row = 0; row < rows; row++) {
    for (let column = 0; column < columns; column++) {
      const cost = (column - idealX) ** 2 + (row - idealY) ** 2;
      if (candidates.length < limit) {
        candidates.push({ cell: row * columns + column, cost });
        candidates.sort((a, b) => a.cost - b.cost || a.cell - b.cell);
      } else if (cost < candidates[candidates.length - 1].cost) {
        candidates[candidates.length - 1] = { cell: row * columns + column, cost };
        candidates.sort((a, b) => a.cost - b.cost || a.cell - b.cell);
      }
    }
  }
  return candidates;
}

function minCostAssignment(
  nodes: EdaNode[],
  columns: number,
  rows: number,
  candidateLimit: number,
): Int32Array | null {
  const count = nodes.length;
  const cellCount = columns * rows;
  const source = 0;
  const nodeOffset = 1;
  const cellOffset = nodeOffset + count;
  const sink = cellOffset + cellCount;
  const vertexCount = sink + 1;
  const graph: FlowEdge[][] = Array.from({ length: vertexCount }, () => []);
  const addEdge = (from: number, to: number, capacity: number, cost: number): void => {
    const forward: FlowEdge = { to, reverse: graph[to].length, capacity, cost };
    const reverse: FlowEdge = { to: from, reverse: graph[from].length, capacity: 0, cost: -cost };
    graph[from].push(forward);
    graph[to].push(reverse);
  };

  let minX = Infinity;
  let maxX = -Infinity;
  let minY = Infinity;
  let maxY = -Infinity;
  for (const node of nodes) {
    minX = Math.min(minX, node.x);
    maxX = Math.max(maxX, node.x);
    minY = Math.min(minY, node.y);
    maxY = Math.max(maxY, node.y);
  }
  const spanX = maxX - minX || 1;
  const spanY = maxY - minY || 1;
  for (let i = 0; i < count; i++) {
    const node = nodes[i];
    addEdge(source, nodeOffset + i, 1, 0);
    const idealX = columns > 1 ? ((node.x - minX) / spanX) * (columns - 1) : 0;
    const idealY = rows > 1 ? ((node.y - minY) / spanY) * (rows - 1) : 0;
    for (const candidate of nearestCells(idealX, idealY, columns, rows, candidateLimit)) {
      addEdge(nodeOffset + i, cellOffset + candidate.cell, 1, candidate.cost);
    }
  }
  for (let cell = 0; cell < cellCount; cell++) addEdge(cellOffset + cell, sink, 1, 0);

  const potentials = new Float64Array(vertexCount);
  const previousVertex = new Int32Array(vertexCount);
  const previousEdge = new Int32Array(vertexCount);
  const distance = new Float64Array(vertexCount);
  let flow = 0;
  while (flow < count) {
    distance.fill(Infinity);
    distance[source] = 0;
    previousVertex.fill(-1);
    const heap: Array<[number, number]> = [];
    const push = (item: [number, number]): void => {
      heap.push(item);
      let index = heap.length - 1;
      while (index > 0) {
        const parent = (index - 1) >> 1;
        if (heap[parent][0] <= item[0]) break;
        heap[index] = heap[parent];
        index = parent;
      }
      heap[index] = item;
    };
    const pop = (): [number, number] => {
      const first = heap[0];
      const last = heap.pop()!;
      if (heap.length > 0) {
        let index = 0;
        while (true) {
          const left = index * 2 + 1;
          if (left >= heap.length) break;
          const right = left + 1;
          const child = right < heap.length && heap[right][0] < heap[left][0] ? right : left;
          if (heap[child][0] >= last[0]) break;
          heap[index] = heap[child];
          index = child;
        }
        heap[index] = last;
      }
      return first;
    };
    push([0, source]);
    while (heap.length > 0) {
      const [currentDistance, vertex] = pop();
      if (currentDistance !== distance[vertex]) continue;
      for (let edgeIndex = 0; edgeIndex < graph[vertex].length; edgeIndex++) {
        const edge = graph[vertex][edgeIndex];
        if (edge.capacity === 0) continue;
        const nextDistance = distance[vertex] + edge.cost + potentials[vertex] - potentials[edge.to];
        if (nextDistance < distance[edge.to] - 1e-12) {
          distance[edge.to] = nextDistance;
          previousVertex[edge.to] = vertex;
          previousEdge[edge.to] = edgeIndex;
          push([nextDistance, edge.to]);
        }
      }
    }
    if (!Number.isFinite(distance[sink])) return null;
    for (let vertex = 0; vertex < vertexCount; vertex++) {
      if (Number.isFinite(distance[vertex])) potentials[vertex] += distance[vertex];
    }
    let vertex = sink;
    while (vertex !== source) {
      const from = previousVertex[vertex];
      if (from < 0) return null;
      const edge = graph[from][previousEdge[vertex]];
      edge.capacity -= 1;
      graph[vertex][edge.reverse].capacity += 1;
      vertex = from;
    }
    flow += 1;
  }

  const assignment = new Int32Array(count);
  assignment.fill(-1);
  for (let i = 0; i < count; i++) {
    for (const edge of graph[nodeOffset + i]) {
      if (edge.to < cellOffset || edge.to >= cellOffset + cellCount) continue;
      if (edge.capacity === 0) {
        assignment[i] = edge.to - cellOffset;
        break;
      }
    }
    if (assignment[i] < 0) return null;
  }
  return assignment;
}

function refineWirelength(nodes: EdaNode[], edges: EdaEdge[]): number {
  const count = nodes.length;
  const index = new Map(nodes.map((node, position) => [node.id, position]));
  const neighbors: number[][] = Array.from({ length: count }, () => []);
  for (const edge of edges) {
    if (edge.source_id === edge.target_id) continue;
    const source = index.get(edge.source_id);
    const target = index.get(edge.target_id);
    if (source === undefined || target === undefined) continue;
    neighbors[source].push(target);
    neighbors[target].push(source);
  }
  const localCost = (position: number): number => {
    const node = nodes[position];
    let cost = 0;
    for (const neighbor of neighbors[position]) {
      const other = nodes[neighbor];
      cost += Math.hypot(node.x - other.x, node.y - other.y);
    }
    return cost;
  };
  let state = 0x9e3779b1;
  const random = (): number => {
    state = (Math.imul(state, 1664525) + 1013904223) >>> 0;
    return state / 0x100000000;
  };
  const attempts = Math.min(160000, Math.max(2000, count * 90));
  let swaps = 0;
  for (let attempt = 0; attempt < attempts; attempt++) {
    const left = Math.floor(random() * count);
    const right = Math.floor(random() * count);
    if (left === right) continue;
    const before = localCost(left) + localCost(right);
    const leftNode = nodes[left];
    const rightNode = nodes[right];
    [leftNode.x, rightNode.x] = [rightNode.x, leftNode.x];
    [leftNode.y, rightNode.y] = [rightNode.y, leftNode.y];
    const after = localCost(left) + localCost(right);
    if (after < before - 1e-9) {
      swaps += 1;
    } else {
      [leftNode.x, rightNode.x] = [rightNode.x, leftNode.x];
      [leftNode.y, rightNode.y] = [rightNode.y, leftNode.y];
    }
  }
  return swaps;
}

/**
 * EDA-inspired legalizer for an existing continuous placement.
 *
 * The input coordinates are the global-placement suggestion. A min-cost
 * maximum-flow linear assignment sends every node to a distinct grid cell
 * with squared-displacement cost; deterministic local swaps then improve
 * Euclidean total wirelength. This is a local experiment, not a proof of a
 * global TWL optimum.
 */
export function legalizeEdaLayout<T extends EdaNode>(
  nodes: T[],
  edges: EdaEdge[],
  cell = 42,
): EdaLayoutResult | null {
  if (nodes.length === 0) {
    return { columns: 0, rows: 0, cell, twlBefore: 0, twlAfter: 0, swaps: 0 };
  }
  const before = twl(nodes, edges);
  const columns = Math.max(1, Math.ceil(Math.sqrt(nodes.length)));
  const rows = Math.max(1, Math.ceil(nodes.length / columns));
  let candidateLimit = Math.min(columns * rows, 24);
  let assignment: Int32Array | null = null;
  for (let attempt = 0; attempt < 4 && !assignment; attempt++) {
    assignment = minCostAssignment(nodes, columns, rows, candidateLimit);
    candidateLimit = Math.min(columns * rows, candidateLimit * 2);
  }
  if (!assignment) return null;
  for (let i = 0; i < nodes.length; i++) {
    const cellIndex = assignment[i];
    nodes[i].x = (cellIndex % columns - (columns - 1) / 2) * cell;
    nodes[i].y = (Math.floor(cellIndex / columns) - (rows - 1) / 2) * cell;
  }
  const swaps = refineWirelength(nodes, edges);
  return {
    columns,
    rows,
    cell,
    twlBefore: before,
    twlAfter: twl(nodes, edges),
    swaps,
  };
}
