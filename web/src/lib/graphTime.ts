import { Hsluv } from 'hsluv';

export interface TimedGraphNode {
  id: string;
  kind: string;
  status: string;
  created_at?: string;
  updated_at?: string;
}

export type LifecycleClass = 'non-terminal' | 'terminal' | 'unknown';
export type NodeShape = 'circle' | 'diamond' | 'square';

export interface HsluvColor {
  h: number;
  s: number;
  l: number;
}

/**
 * The node encoding stays consistent across layouts: hue and shape identify
 * kind, while lightness distinguishes the exact lifecycle status. A closed
 * pull request is therefore not the same visual outcome as a merged one.
 */
export const KIND_HUES: Readonly<Record<string, number>> = {
  issue: 212,
  pull_request: 157,
  milestone: 43,
  issue_comment: 229,
  pr_comment: 176,
  wiki: 274,
  label: 88,
};

export const STATUS_LIGHTNESS: Readonly<Record<string, number>> = {
  open: 72,
  merged: 56,
  closed: 38,
};

export function kindHue(kind: string): number {
  return KIND_HUES[kind] ?? 214;
}

export function nodeShape(kind: string): NodeShape {
  if (kind === 'pull_request') return 'diamond';
  if (kind === 'milestone') return 'square';
  return 'circle';
}

export function statusLightness(status: string): number {
  return STATUS_LIGHTNESS[status.trim().toLowerCase()] ?? 62;
}

export function graphNodeFill(node: Pick<TimedGraphNode, 'kind' | 'status'>): string {
  return `hsl(${kindHue(node.kind)}, 72%, ${statusLightness(node.status)}%)`;
}

/**
 * Terminal is kind-specific: an issue is terminal only when closed, while a
 * pull request has distinct merged and closed terminal outcomes. Do not infer
 * one kind's lifecycle from another kind's status vocabulary.
 */
export function lifecycleClass(node: Pick<TimedGraphNode, 'kind' | 'status'>): LifecycleClass {
  const status = node.status.trim().toLowerCase();
  if (node.kind === 'pull_request') {
    if (status === 'open') return 'non-terminal';
    if (status === 'closed' || status === 'merged') return 'terminal';
    return 'unknown';
  }
  if (node.kind === 'issue' || node.kind === 'milestone') {
    if (status === 'open') return 'non-terminal';
    if (status === 'closed') return 'terminal';
    return 'unknown';
  }
  if (status === 'open') return 'non-terminal';
  if (status === 'closed' || status === 'merged') return 'terminal';
  return 'unknown';
}

export function createdAtMs(node: Pick<TimedGraphNode, 'created_at'>): number | null {
  if (!node.created_at) return null;
  const parsed = Date.parse(node.created_at);
  return Number.isFinite(parsed) ? parsed : null;
}

export function updatedAtMs(node: Pick<TimedGraphNode, 'updated_at'>): number | null {
  if (!node.updated_at) return null;
  const parsed = Date.parse(node.updated_at);
  return Number.isFinite(parsed) ? parsed : null;
}

export function orderByCreation<T extends TimedGraphNode>(nodes: readonly T[]): T[] {
  return [...nodes].sort((left, right) =>
    (createdAtMs(left) ?? Number.POSITIVE_INFINITY) - (createdAtMs(right) ?? Number.POSITIVE_INFINITY)
    || left.id.localeCompare(right.id));
}

/** Return the Hilbert index-to-point mapping for a power-of-two square. */
export function hilbertIndexToXY(side: number, index: number): [number, number] {
  if (!Number.isInteger(side) || side < 1 || (side & (side - 1)) !== 0) {
    throw new RangeError('Hilbert side must be a positive power of two.');
  }
  if (!Number.isInteger(index) || index < 0 || index >= side * side) {
    throw new RangeError('Hilbert index is outside the square.');
  }
  let x = 0;
  let y = 0;
  let t = index;
  for (let step = 1; step < side; step *= 2) {
    const rx = 1 & (t / 2);
    const ry = 1 & (t ^ rx);
    if (ry === 0) {
      if (rx === 1) {
        x = step - 1 - x;
        y = step - 1 - y;
      }
      [x, y] = [y, x];
    }
    x += step * rx;
    y += step * ry;
    t = Math.floor(t / 4);
  }
  return [x, y];
}

export function hilbertSideForCount(count: number): number {
  let side = 1;
  while (side * side < Math.max(1, count)) side *= 2;
  return side;
}

export function timelineLaneHeaderHeight(laneHeight: number): number {
  return Math.max(0, Math.min(30, laneHeight * 0.45));
}

/**
 * Reserve enough height for each lane's label and at least one node before
 * distributing the remaining height by sqrt(count). Skewed groups must never
 * get a lane shorter than the fixed header offset that used to place nodes.
 */
export function allocateTimelineLaneHeights(
  counts: readonly number[],
  usableHeight: number,
  gap: number,
  minimumHeight = 72,
): number[] {
  if (counts.length === 0) return [];
  const available = Math.max(counts.length, usableHeight - gap * (counts.length - 1));
  const floor = Math.min(minimumHeight, available / counts.length);
  const remainder = Math.max(0, available - floor * counts.length);
  const weights = counts.map((count) => Math.max(1, Math.sqrt(Math.max(0, count))));
  const totalWeight = weights.reduce((total, weight) => total + weight, 0);
  return counts.map((_, index) => floor + remainder * weights[index] / totalWeight);
}

/**
 * Four HSLuv anchors interpolated in HSLuv coordinates. Lightness rises
 * linearly from 38 to 80 so the creation-time field has monotonic perceptual
 * lightness, rather than an HSL lightness ramp with uneven perception.
 */
export const TIME_FIELD_STOPS: readonly (HsluvColor & { at: number })[] = [
  { at: 0, h: 232, s: 70, l: 38 },
  { at: 1 / 3, h: 244, s: 76, l: 52 },
  { at: 2 / 3, h: 282, s: 74, l: 66 },
  { at: 1, h: 326, s: 70, l: 80 },
];

/** Stronger than the 0.09 prototype and still below the 0.28 mention edge. */
export const TIME_FIELD_ALPHA = 0.16;

export function timeFieldHsluv(fraction: number): HsluvColor {
  const t = Math.min(1, Math.max(0, Number.isFinite(fraction) ? fraction : 0));
  let left = TIME_FIELD_STOPS[0];
  let right = TIME_FIELD_STOPS[TIME_FIELD_STOPS.length - 1];
  for (let index = 0; index < TIME_FIELD_STOPS.length - 1; index += 1) {
    if (t <= TIME_FIELD_STOPS[index + 1].at) {
      left = TIME_FIELD_STOPS[index];
      right = TIME_FIELD_STOPS[index + 1];
      break;
    }
  }
  const mix = t <= left.at ? 0 : Math.min(1, (t - left.at) / Math.max(0.000001, right.at - left.at));
  return {
    h: left.h + (right.h - left.h) * mix,
    s: left.s + (right.s - left.s) * mix,
    l: left.l + (right.l - left.l) * mix,
  };
}

export function timeFieldRgb(fraction: number): [number, number, number] {
  const hsluv = timeFieldHsluv(fraction);
  const color = new Hsluv();
  color.hsluv_h = hsluv.h;
  color.hsluv_s = hsluv.s;
  color.hsluv_l = hsluv.l;
  color.hsluvToRgb();
  const channel = (value: number) => Math.round(Math.min(1, Math.max(0, value)) * 255);
  return [channel(color.rgb_r), channel(color.rgb_g), channel(color.rgb_b)];
}

export function timeFieldCss(fraction: number, alpha = TIME_FIELD_ALPHA): string {
  const [red, green, blue] = timeFieldRgb(fraction);
  return `rgba(${red}, ${green}, ${blue}, ${alpha})`;
}

const timelineDateFormatter = new Intl.DateTimeFormat('en-US', {
  month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC',
});
const timelineTickFormatter = new Intl.DateTimeFormat('en-US', {
  month: 'short', day: 'numeric', timeZone: 'UTC',
});

export function formatTimelineDate(milliseconds: number): string {
  return timelineDateFormatter.format(new Date(milliseconds));
}

export function formatTimelineTick(milliseconds: number): string {
  return timelineTickFormatter.format(new Date(milliseconds));
}
