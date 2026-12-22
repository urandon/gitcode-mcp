import { describe, expect, it } from 'vitest';
import { legalizeEdaLayout } from './edaLayout';

describe('EDA-like grid legalizer', () => {
  it('assigns one distinct cell per node and preserves a clean corner placement', () => {
    const nodes = [
      { id: 'a', x: 0, y: 0 },
      { id: 'b', x: 10, y: 0 },
      { id: 'c', x: 0, y: 10 },
      { id: 'd', x: 10, y: 10 },
    ];
    const result = legalizeEdaLayout(nodes, []);
    expect(result).not.toBeNull();
    expect(result?.columns).toBe(2);
    expect(result?.rows).toBe(2);
    expect(new Set(nodes.map((node) => `${node.x},${node.y}`)).size).toBe(4);
    expect(nodes.map((node) => [node.x, node.y])).toEqual([
      [-21, -21], [21, -21], [-21, 21], [21, 21],
    ]);
  });

  it('keeps coincident nodes distinct and is deterministic for a connected sample', () => {
    const initial = Array.from({ length: 9 }, (_, index) => ({ id: `n${index}`, x: 0, y: 0 }));
    const edges = Array.from({ length: 8 }, (_, index) => ({ source_id: `n${index}`, target_id: `n${index + 1}` }));
    const first = legalizeEdaLayout(initial, edges);
    const second = legalizeEdaLayout(Array.from({ length: 9 }, (_, index) => ({ id: `n${index}`, x: 0, y: 0 })), edges);
    expect(first).not.toBeNull();
    expect(second).not.toBeNull();
    expect(new Set(initial.map((node) => `${node.x},${node.y}`)).size).toBe(initial.length);
    expect(second?.twlAfter).toBe(first?.twlAfter);
    expect(second?.swaps).toBe(first?.swaps);
  });
});
