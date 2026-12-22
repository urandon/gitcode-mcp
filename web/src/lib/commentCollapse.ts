export const COMMENT_KINDS = new Set(['issue_comment', 'pr_comment']);

export interface CollapseNode {
  id: string;
  kind: string;
}

export interface CollapseEdge {
  source_id: string;
  target_id: string;
  source_kind: string;
  edge_type: string;
  origin: string;
  weight?: number;
}

export interface CollapsedGraph<T extends CollapseNode, E extends CollapseEdge> {
  nodes: T[];
  edges: Array<E & { weight?: number }>;
  removedComments: number;
  derivedEdges: number;
}

/**
 * Replace comment source nodes with weighted mention edges from their parent
 * issue/PR to the entities mentioned by the comment. Comments without a
 * mention do not invent a replacement edge. Multiple comments connecting the
 * same parent and target aggregate into one edge whose `weight` is the number
 * of comment mentions.
 */
export function collapseCommentGraph<T extends CollapseNode, E extends CollapseEdge>(
  nodes: T[],
  edges: E[],
  collapse: boolean,
): CollapsedGraph<T, E> {
  if (!collapse) {
    return { nodes, edges: edges as Array<E & { weight?: number }>, removedComments: 0, derivedEdges: 0 };
  }
  const nodeById = new Map(nodes.map((node) => [node.id, node]));
  const comments = new Set(nodes.filter((node) => COMMENT_KINDS.has(node.kind)).map((node) => node.id));
  const keptNodes = nodes.filter((node) => !comments.has(node.id));
  const keptIds = new Set(keptNodes.map((node) => node.id));
  const keptEdges = edges.filter((edge) =>
    keptIds.has(edge.source_id) && keptIds.has(edge.target_id) && edge.source_id !== edge.target_id);
  const parents = new Map<string, string[]>();
  for (const edge of edges) {
    if (edge.edge_type !== 'parent' || !comments.has(edge.source_id) || !keptIds.has(edge.target_id)) continue;
    const targets = parents.get(edge.source_id);
    if (targets) targets.push(edge.target_id);
    else parents.set(edge.source_id, [edge.target_id]);
  }
  const aggregated = new Map<string, E & { weight: number }>();
  for (const edge of edges) {
    if (edge.edge_type !== 'mention' || !comments.has(edge.source_id) || !keptIds.has(edge.target_id)) continue;
    for (const parentId of parents.get(edge.source_id) ?? []) {
      if (parentId === edge.target_id) continue;
      const parent = nodeById.get(parentId);
      const target = nodeById.get(edge.target_id);
      if (!parent || !target) continue;
      const key = `${parentId}\u0000${edge.target_id}`;
      const existing = aggregated.get(key);
      if (existing) {
        existing.weight += 1;
      } else {
        aggregated.set(key, {
          source_id: parentId,
          target_id: edge.target_id,
          source_kind: parent.kind,
          edge_type: 'mention',
          origin: 'comment_collapsed',
          weight: 1,
        } as unknown as E & { weight: number });
      }
    }
  }
  return {
    nodes: keptNodes,
    edges: [...keptEdges, ...aggregated.values()],
    removedComments: comments.size,
    derivedEdges: aggregated.size,
  };
}
