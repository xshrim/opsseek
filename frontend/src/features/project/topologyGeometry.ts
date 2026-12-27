import type { ProjectTopology } from '../../lib/api';

export type Point = { x: number; y: number };
export const NODE_WIDTH = 200;
export const NODE_HEIGHT = 72;
export const anchorSides = ['top', 'right', 'bottom', 'left'] as const;
export type AnchorSide = (typeof anchorSides)[number];

export function layoutPositions(
  nodes: ProjectTopology['nodes'],
  previous: ReadonlyMap<string, Point>,
  width: number
) {
  const next = new Map<string, Point>();
  // Reserve every existing position before placing additions, regardless of response order.
  for (const node of nodes) {
    const point = previous.get(node.id);
    if (point) next.set(node.id, point);
  }
  for (const node of nodes) {
    if (!next.has(node.id) && node.position && available(next, node.position))
      next.set(node.id, node.position);
  }
  const vacant = freeSlots(next, width);
  for (const node of nodes) {
    if (!next.has(node.id)) next.set(node.id, vacant.next().value);
  }
  return next;
}

function available(occupied: ReadonlyMap<string, Point>, point: Point) {
  for (const other of occupied.values()) {
    if (
      Math.abs(point.x - other.x) < NODE_WIDTH + 24 &&
      Math.abs(point.y - other.y) < NODE_HEIGHT + 24
    )
      return false;
  }
  return true;
}
function* freeSlots(
  occupied: ReadonlyMap<string, Point>,
  width: number
): Generator<Point, never> {
  const columns = Math.max(1, Math.floor((width - 10) / (NODE_WIDTH + 54)));
  for (let slot = 0; ; slot++) {
    const point = {
      x: 32 + (slot % columns) * (NODE_WIDTH + 54),
      y: 48 + Math.floor(slot / columns) * (NODE_HEIGHT + 48)
    };
    if (available(occupied, point)) yield point;
  }
}

export function dropPosition(
  occupied: ReadonlyMap<string, Point>,
  width: number,
  point: Point
) {
  const rounded = { x: Math.round(point.x), y: Math.round(point.y) };
  return available(occupied, rounded)
    ? rounded
    : freeSlots(occupied, width).next().value;
}

const direction: Record<AnchorSide, Point> = {
  right: { x: 1, y: 0 },
  left: { x: -1, y: 0 },
  bottom: { x: 0, y: 1 },
  top: { x: 0, y: -1 }
};
function anchor(point: Point, side: AnchorSide): Point {
  return {
    x: point.x + ((1 + direction[side].x) * NODE_WIDTH) / 2,
    y: point.y + ((1 + direction[side].y) * NODE_HEIGHT) / 2
  };
}
type Curve = [Point, Point, Point, Point];
function curve(
  start: Point,
  from: AnchorSide,
  end: Point,
  to?: AnchorSide
): Curve {
  const length = Math.max(
    36,
    Math.min(
      120,
      (Math.abs(end.x - start.x) + Math.abs(end.y - start.y)) * 0.38
    )
  );
  const control = (p: Point, side: AnchorSide) => ({
    x: p.x + direction[side].x * length,
    y: p.y + direction[side].y * length
  });
  return [start, control(start, from), to ? control(end, to) : end, end];
}

function route(source: Point, target: Point) {
  const dx = target.x - source.x,
    dy = target.y - source.y;
  const horizontal = Math.abs(dx) >= Math.abs(dy);
  const from = horizontal
    ? dx >= 0
      ? 'right'
      : 'left'
    : dy >= 0
      ? 'bottom'
      : 'top';
  const to = horizontal
    ? dx >= 0
      ? 'left'
      : 'right'
    : dy >= 0
      ? 'top'
      : 'bottom';
  return curve(anchor(source, from), from, anchor(target, to), to);
}
function path([start, a, b, end]: Curve) {
  return `M ${start.x} ${start.y} C ${a.x} ${a.y}, ${b.x} ${b.y}, ${end.x} ${end.y}`;
}
export function edgePath(source?: Point, target?: Point) {
  return source && target ? path(route(source, target)) : '';
}
export function pointerPath(source: Point, side: AnchorSide, pointer: Point) {
  return path(curve(anchor(source, side), side, pointer));
}

type Bounds = { left: number; right: number; top: number; bottom: number };
function midpoint(a: Point, b: Point) {
  return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
}
// Each cubic lies inside its control hull. Subdivision leaves room beside diagonal edges.
function curveBounds(points: Curve, depth = 4): Bounds[] {
  if (!depth) {
    const xs = points.map((p) => p.x),
      ys = points.map((p) => p.y);
    return [
      {
        left: Math.min(...xs),
        right: Math.max(...xs),
        top: Math.min(...ys),
        bottom: Math.max(...ys)
      }
    ];
  }
  const [start, a, b, end] = points;
  const l = midpoint(start, a),
    m = midpoint(a, b),
    r = midpoint(b, end);
  const u = midpoint(l, m),
    v = midpoint(m, r),
    center = midpoint(u, v);
  return [
    ...curveBounds([start, l, u, center], depth - 1),
    ...curveBounds([center, v, r, end], depth - 1)
  ];
}

export function detailPlacement(
  viewport: { width: number; height: number },
  pan: Point,
  zoom: number,
  source: Point,
  target?: Point
) {
  const screen = (p: Point) => ({
    x: pan.x + p.x * zoom,
    y: pan.y + p.y * zoom
  });
  const origin = screen(source);
  const nodeBounds = (p: Point) => ({
    left: p.x,
    right: p.x + NODE_WIDTH * zoom,
    top: p.y,
    bottom: p.y + NODE_HEIGHT * zoom
  });
  const bounds = nodeBounds(origin);
  const cards = [bounds];
  let blocks: Bounds[] = [];
  let center = midpoint(origin, { x: bounds.right, y: bounds.bottom });
  if (target) {
    const [a, b, c, d] = route(source, target);
    cards.push(nodeBounds(screen(target)));
    blocks = curveBounds([screen(a), screen(b), screen(c), screen(d)]);
    center = midpoint(screen(a), screen(d));
  }
  const margin = 8,
    gap = 10;
  const preferred = target ? 224 : 244;
  const height = target ? 142 : 256;
  const clamp = (value: number, min: number, max: number) =>
    Math.max(min, Math.min(max, value));
  let best = { left: 0, top: 0, width: 0, maxHeight: 0 },
    score = -Infinity;
  for (const width of new Set(
    [preferred, 180, 132].map((w) =>
      Math.min(w, Math.max(1, viewport.width - margin * 2))
    )
  )) {
    const leftLimit = viewport.width - margin - width;
    const xs = [
      ...cards.flatMap((card) => [card.right + gap, card.left - gap - width]),
      center.x - width / 2,
      margin,
      leftLimit
    ];

    for (const x of xs) {
      const left = clamp(x, margin, leftLimit);
      const hits = [...cards, ...blocks].filter(
        (b) => b.right + gap > left && b.left - gap < left + width
      );
      const above = Math.min(...hits.map((b) => b.top - gap));
      const below = Math.max(...hits.map((b) => b.bottom + gap));
      const bottom = viewport.height - margin;
      for (const [low, high] of [
        [margin, Math.min(bottom, above)],
        [Math.max(margin, below), bottom]
      ]) {
        const room = Math.floor(high - low);
        if (room <= 0) continue;
        const top = clamp(
          target ? center.y - height / 2 : origin.y,
          low,
          high - height
        );
        const distance = Math.hypot(
          left + width / 2 - center.x,
          top + Math.min(room, height) / 2 - center.y
        );
        const value = (Math.min(room, height) * width) / 20 - distance;
        if (value > score) {
          score = value;
          best = { left, top, width, maxHeight: room };
        }
      }
    }
  }
  return best;
}
