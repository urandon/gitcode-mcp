export interface CommunityEdge {
  source_id: string;
  target_id: string;
  weight?: number;
}

export interface CommunityResult {
  byId: Map<string, number>;
  count: number;
}

/**
 * Deterministic Louvain local-moving pass for the visible weighted graph.
 * It gives the clustered force variant coarse semantic groups without an
 * external graph library.
 */
export function detectCommunities(nodeIds: string[], edges: CommunityEdge[], resolution = 1): CommunityResult {
  const ids = [...new Set(nodeIds)].sort();
  const adjacency = new Map<string, Map<string, number>>();
  const degree = new Map<string, number>();
  for (const id of ids) {
    adjacency.set(id, new Map());
    degree.set(id, 0);
  }
  let totalWeighted = 0;
  for (const edge of edges) {
    if (edge.source_id === edge.target_id) continue;
    if (!adjacency.has(edge.source_id) || !adjacency.has(edge.target_id)) continue;
    const weight = Math.max(1, edge.weight ?? 1);
    const source = adjacency.get(edge.source_id)!;
    const target = adjacency.get(edge.target_id)!;
    source.set(edge.target_id, (source.get(edge.target_id) ?? 0) + weight);
    target.set(edge.source_id, (target.get(edge.source_id) ?? 0) + weight);
    degree.set(edge.source_id, (degree.get(edge.source_id) ?? 0) + weight);
    degree.set(edge.target_id, (degree.get(edge.target_id) ?? 0) + weight);
    totalWeighted += weight * 2;
  }
  if (ids.length === 0) return { byId: new Map(), count: 0 };
  if (totalWeighted === 0) {
    return { byId: new Map(ids.map((id, index) => [id, index])), count: ids.length };
  }

  const community = new Map<string, number>(ids.map((id, index) => [id, index]));
  const totals = new Map<number, number>(ids.map((id, index) => [index, degree.get(id) ?? 0]));
  for (let iteration = 0; iteration < 30; iteration++) {
    let moved = false;
    for (const id of ids) {
      const nodeDegree = degree.get(id) ?? 0;
      if (nodeDegree === 0) continue;
      const old = community.get(id)!;
      totals.set(old, (totals.get(old) ?? 0) - nodeDegree);
      const neighborWeights = new Map<number, number>();
      for (const [neighbor, weight] of adjacency.get(id) ?? []) {
        const candidate = community.get(neighbor)!;
        neighborWeights.set(candidate, (neighborWeights.get(candidate) ?? 0) + weight);
      }
      let best = old;
      let bestGain = (neighborWeights.get(old) ?? 0) - resolution * (totals.get(old) ?? 0) * nodeDegree / totalWeighted;
      for (const [candidate, weight] of neighborWeights) {
        if (candidate === old) continue;
        const gain = weight - resolution * (totals.get(candidate) ?? 0) * nodeDegree / totalWeighted;
        if (gain > bestGain + 1e-9 || (Math.abs(gain - bestGain) <= 1e-9 && candidate < best)) {
          best = candidate;
          bestGain = gain;
        }
      }
      community.set(id, best);
      totals.set(best, (totals.get(best) ?? 0) + nodeDegree);
      if (best !== old) moved = true;
    }
    if (!moved) break;
  }

  const labels = new Map<number, number>();
  const byId = new Map<string, number>();
  for (const id of ids) {
    const label = community.get(id)!;
    let compact = labels.get(label);
    if (compact === undefined) {
      compact = labels.size;
      labels.set(label, compact);
    }
    byId.set(id, compact);
  }
  return { byId, count: labels.size };
}

export function convexHull(points: Array<{ x: number; y: number }>): Array<{ x: number; y: number }> {
  if (points.length < 3) return points;
  const sorted = [...points].sort((a, b) => a.x - b.x || a.y - b.y);
  const cross = (origin: { x: number; y: number }, a: { x: number; y: number }, b: { x: number; y: number }) =>
    (a.x - origin.x) * (b.y - origin.y) - (a.y - origin.y) * (b.x - origin.x);
  const lower: Array<{ x: number; y: number }> = [];
  for (const point of sorted) {
    while (lower.length >= 2 && cross(lower[lower.length - 2], lower[lower.length - 1], point) <= 0) lower.pop();
    lower.push(point);
  }
  const upper: Array<{ x: number; y: number }> = [];
  for (let index = sorted.length - 1; index >= 0; index--) {
    const point = sorted[index];
    while (upper.length >= 2 && cross(upper[upper.length - 2], upper[upper.length - 1], point) <= 0) upper.pop();
    upper.push(point);
  }
  return [...lower.slice(0, -1), ...upper.slice(0, -1)];
}
