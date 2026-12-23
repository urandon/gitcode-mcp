import { describe, expect, it } from 'vitest';
import { convexHull, detectCommunities } from './graphCommunities';

describe('graph community detection', () => {
  it('separates two dense clusters joined by one bridge edge', () => {
    const ids = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'];
    const edges = [
      ['a', 'b'], ['a', 'c'], ['b', 'c'], ['c', 'd'], ['a', 'd'], ['b', 'd'],
      ['e', 'f'], ['e', 'g'], ['f', 'g'], ['g', 'h'], ['e', 'h'], ['f', 'h'],
    ].map(([source_id, target_id]) => ({ source_id, target_id }));
    edges.push({ source_id: 'd', target_id: 'e' });
    const result = detectCommunities(ids, edges);
    expect(result.count).toBe(2);
    expect(new Set(['a', 'b', 'c', 'd'].map((id) => result.byId.get(id))).size).toBe(1);
    expect(new Set(['e', 'f', 'g', 'h'].map((id) => result.byId.get(id))).size).toBe(1);
    expect(result.byId.get('a')).not.toBe(result.byId.get('e'));
  });

  it('handles isolated nodes and computes a convex hull', () => {
    const result = detectCommunities(['b', 'a'], []);
    expect(result.count).toBe(2);
    expect(result.byId.get('a')).toBe(0);
    const hull = convexHull([{ x: 0, y: 0 }, { x: 1, y: 0 }, { x: 1, y: 1 }, { x: 0, y: 1 }, { x: 0.5, y: 0.5 }]);
    expect(hull).toHaveLength(4);
    expect(hull).toEqual(expect.arrayContaining([{ x: 0, y: 0 }, { x: 1, y: 0 }, { x: 1, y: 1 }, { x: 0, y: 1 }]));
  });
});
