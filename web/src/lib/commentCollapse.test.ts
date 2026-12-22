import { describe, expect, it } from 'vitest';
import { collapseCommentGraph } from './commentCollapse';

const nodes = [
  { id: 'ISSUE-1', kind: 'issue' },
  { id: 'ISSUE-2', kind: 'issue' },
  { id: 'ISSUE-3', kind: 'issue' },
  { id: 'COMMENT-1', kind: 'issue_comment' },
  { id: 'COMMENT-2', kind: 'pr_comment' },
];
const edges = [
  { source_id: 'COMMENT-1', target_id: 'ISSUE-1', source_kind: 'issue_comment', edge_type: 'parent', origin: 'stored_link' },
  { source_id: 'COMMENT-1', target_id: 'ISSUE-2', source_kind: 'issue_comment', edge_type: 'mention', origin: 'extracted_text' },
  { source_id: 'COMMENT-1', target_id: 'ISSUE-1', source_kind: 'issue_comment', edge_type: 'mention', origin: 'extracted_text' },
  { source_id: 'COMMENT-2', target_id: 'ISSUE-1', source_kind: 'pr_comment', edge_type: 'parent', origin: 'stored_link' },
  { source_id: 'COMMENT-2', target_id: 'ISSUE-2', source_kind: 'pr_comment', edge_type: 'mention', origin: 'extracted_text' },
  { source_id: 'ISSUE-1', target_id: 'ISSUE-3', source_kind: 'issue', edge_type: 'mention', origin: 'extracted_text' },
  { source_id: 'ISSUE-3', target_id: 'ISSUE-3', source_kind: 'issue', edge_type: 'mention', origin: 'extracted_text' },
];

describe('comment collapse', () => {
  it('replaces comments with weighted parent→mention edges and keeps direct edges', () => {
    const result = collapseCommentGraph(nodes, edges, true);
    expect(result.nodes.map((node) => node.id)).toEqual(['ISSUE-1', 'ISSUE-2', 'ISSUE-3']);
    expect(result.removedComments).toBe(2);
    expect(result.derivedEdges).toBe(1);
    const derived = result.edges.find((edge) => edge.origin === 'comment_collapsed');
    expect(derived).toMatchObject({
      source_id: 'ISSUE-1', target_id: 'ISSUE-2', source_kind: 'issue',
      edge_type: 'mention', origin: 'comment_collapsed', weight: 2,
    });
    expect(result.edges.some((edge) => edge.source_id === 'ISSUE-1' && edge.target_id === 'ISSUE-3')).toBe(true);
    expect(result.edges.some((edge) => edge.edge_type === 'parent')).toBe(false);
    expect(result.edges.some((edge) => edge.source_id === edge.target_id)).toBe(false);
  });

  it('is a no-op when collapse is disabled', () => {
    const result = collapseCommentGraph(nodes, edges, false);
    expect(result.nodes).toBe(nodes);
    expect(result.nodes).toHaveLength(nodes.length);
    expect(result.removedComments).toBe(0);
    expect(result.derivedEdges).toBe(0);
  });
});
