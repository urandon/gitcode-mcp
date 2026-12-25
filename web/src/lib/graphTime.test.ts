import { describe, expect, it } from 'vitest';
import {
  TIME_FIELD_ALPHA,
  allocateTimelineLaneHeights,
  createdAtMs,
  graphNodeFill,
  hilbertIndexToXY,
  hilbertSideForCount,
  lifecycleClass,
  nodeShape,
  orderByCreation,
  statusLightness,
  timeFieldHsluv,
  timeFieldRgb,
  timeFieldCss,
  timelineLaneHeaderHeight,
} from './graphTime';

const linear = (channel: number) => {
  const srgb = channel / 255;
  return srgb <= 0.04045 ? srgb / 12.92 : ((srgb + 0.055) / 1.055) ** 2.4;
};
const luminance = (rgb: readonly [number, number, number]) =>
  0.2126 * linear(rgb[0]) + 0.7152 * linear(rgb[1]) + 0.0722 * linear(rgb[2]);

describe('graph lifecycle encoding', () => {
  it('keeps kind and terminal state separate for issues and pull requests', () => {
    expect(lifecycleClass({ kind: 'issue', status: 'open' })).toBe('non-terminal');
    expect(lifecycleClass({ kind: 'issue', status: 'closed' })).toBe('terminal');
    expect(lifecycleClass({ kind: 'pull_request', status: 'open' })).toBe('non-terminal');
    expect(lifecycleClass({ kind: 'pull_request', status: 'merged' })).toBe('terminal');
    expect(lifecycleClass({ kind: 'pull_request', status: 'closed' })).toBe('terminal');
    expect(lifecycleClass({ kind: 'issue', status: 'merged' })).toBe('unknown');
    expect(lifecycleClass({ kind: 'issue', status: 'draft' })).toBe('unknown');
    expect(statusLightness('merged')).toBeGreaterThan(statusLightness('closed'));
    expect(statusLightness('closed')).toBeLessThan(statusLightness('open'));
    expect(graphNodeFill({ kind: 'pull_request', status: 'merged' }))
      .not.toBe(graphNodeFill({ kind: 'pull_request', status: 'closed' }));
    expect(nodeShape('issue')).toBe('circle');
    expect(nodeShape('pull_request')).toBe('diamond');
    expect(nodeShape('milestone')).toBe('square');
  });

  it('orders by creation timestamp and then stable id, rejecting invalid time', () => {
    const nodes = [
      { id: 'ISSUE-3', kind: 'issue', status: 'open', created_at: '2026-11-03T00:00:00Z' },
      { id: 'ISSUE-2', kind: 'issue', status: 'open', created_at: '2026-11-02T00:00:00Z' },
      { id: 'ISSUE-1', kind: 'issue', status: 'open', created_at: '2026-11-02T00:00:00Z' },
    ];
    expect(orderByCreation(nodes).map((node) => node.id)).toEqual(['ISSUE-1', 'ISSUE-2', 'ISSUE-3']);
    expect(createdAtMs({ created_at: 'not-a-date' })).toBeNull();
    expect(createdAtMs({})).toBeNull();
  });
});

describe('Hilbert traversal and creation-time field', () => {
  it('visits every cell once with unit steps between consecutive indices', () => {
    for (const side of [2, 4, 8]) {
      const points = Array.from({ length: side * side }, (_, index) => hilbertIndexToXY(side, index));
      expect(new Set(points.map(([x, y]) => `${x},${y}`)).size).toBe(side * side);
      for (let index = 1; index < points.length; index += 1) {
        const step = Math.abs(points[index][0] - points[index - 1][0]) + Math.abs(points[index][1] - points[index - 1][1]);
        expect(step).toBe(1);
      }
    }
    expect(hilbertSideForCount(3)).toBe(2);
    expect(hilbertSideForCount(1025)).toBe(64);
    expect(hilbertSideForCount(1455)).toBe(64);
  });

  it('interpolates in HSLuv with monotonic perceptual lightness and stronger-but-subordinate alpha', () => {
    const fractions = Array.from({ length: 21 }, (_, index) => index / 20);
    const colors = fractions.map((fraction) => timeFieldHsluv(fraction));
    for (let index = 1; index < colors.length; index += 1) {
      expect(colors[index].l).toBeGreaterThan(colors[index - 1].l);
    }
    const luminances = fractions.map((fraction) => luminance(timeFieldRgb(fraction)));
    for (let index = 1; index < luminances.length; index += 1) {
      expect(luminances[index]).toBeGreaterThanOrEqual(luminances[index - 1]);
    }
    expect(luminances.at(-1)!).toBeGreaterThan(luminances[0]);
    expect(TIME_FIELD_ALPHA).toBeGreaterThan(0.09);
    expect(TIME_FIELD_ALPHA).toBeLessThan(0.28);
    expect(timeFieldCss(0.5)).toContain(String(TIME_FIELD_ALPHA));
    expect(timeFieldRgb(0.5).every((channel) => channel >= 0 && channel <= 255)).toBe(true);
  });
});

describe('timeline lane geometry', () => {
  it('reserves label space before a skewed single-node lane can receive nodes', () => {
    const available = 544;
    const gap = 14;
    const counts = [1, 500];
    const heights = allocateTimelineLaneHeights(counts, available, gap);
    expect(heights.reduce((total, height) => total + height, 0) + gap).toBeCloseTo(available);
    expect(Math.min(...heights)).toBeGreaterThanOrEqual(72);
    expect(heights[0]).toBeLessThan(heights[1]);
    expect(timelineLaneHeaderHeight(17)).toBeLessThanOrEqual(17);
    expect(timelineLaneHeaderHeight(72)).toBe(30);
  });

  it('degrades safely when the usable height cannot contain every minimum lane', () => {
    const heights = allocateTimelineLaneHeights([1, 500, 0], 90, 14);
    expect(heights).toHaveLength(3);
    expect(heights.every((height) => height >= 1)).toBe(true);
    expect(heights.reduce((total, height) => total + height, 0) + 28).toBeCloseTo(90);
  });
});
