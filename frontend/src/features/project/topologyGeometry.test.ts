import { expect, test } from 'vitest';
import {
  layoutPositions,
  dropPosition,
  detailPlacement,
  edgePath,
  pointerPath
} from './topologyGeometry';

test('reserve existing nodes before placing new and conflicting nodes', () => {
  const node = (id: string) => ({ id, kind: 'annotation', name: id });
  const point = { x: 32, y: 48 };
  const previous = new Map([
    ['a', point],
    ['removed', { x: 286, y: 48 }]
  ]);
  const next = layoutPositions(
    [
      { ...node('new'), position: point },
      node('b'),
      { ...node('a'), position: { x: 40, y: 80 } }
    ],
    previous,
    640
  );
  expect(next.get('a')).toEqual(point);
  expect(next.has('removed')).toBe(false);
  expect(next.get('new')).toEqual(
    dropPosition(new Map([['a', point]]), 640, point)
  );
  expect(new Set([...next.values()].map((p) => JSON.stringify(p))).size).toBe(
    3
  );
});

test('free pointer uses the pressed anchor and a snapped edge uses facing anchors', () => {
  const a = { x: 32, y: 48 },
    b = { x: 286, y: 48 };
  expect(pointerPath(a, 'top', b)).toMatch(/^M 132 48 /);
  expect(edgePath(a, b)).toMatch(/^M 232 84 C .* 286 84$/);
  expect(edgePath(a, { x: 32, y: 168 })).toMatch(/^M 132 120 C .* 132 168$/);
});

test('node detail avoids a zoomed and translated card in a narrow canvas', () => {
  const box = detailPlacement(
    { width: 320, height: 350 },
    { x: -20, y: -24 },
    1.5,
    { x: 20, y: 50 }
  );
  expect(box.top).toBeGreaterThanOrEqual(159);
  expect(box.maxHeight).toBeGreaterThan(100);
  expect(box.top + box.maxHeight).toBeLessThanOrEqual(350);
});
