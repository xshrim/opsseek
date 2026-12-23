// Arrays are ordered, indivisible values. Omitted top-level fields stay untouched.
export function changedFields<T extends object>(
  before: object,
  after: T
): Partial<T> {
  return Object.fromEntries(
    Object.entries(after).filter(
      ([key, value]) =>
        value !== undefined && !equalValue(Reflect.get(before, key), value)
    )
  ) as Partial<T>;
}
function equalValue(left: unknown, right: unknown): boolean {
  if (left === right) return true;
  if (
    !left ||
    !right ||
    typeof left !== 'object' ||
    typeof right !== 'object' ||
    Array.isArray(left) !== Array.isArray(right)
  )
    return false;
  return (
    Object.keys(left).length === Object.keys(right).length &&
    Object.entries(left).every(
      ([key, value]) =>
        Object.hasOwn(right, key) && equalValue(value, Reflect.get(right, key))
    )
  );
}

export function configChanges(
  before: Record<string, unknown>,
  after: Record<string, unknown>
): Record<string, unknown> {
  const result: Record<string, unknown> = {};
  for (const key of new Set([...Object.keys(before), ...Object.keys(after)])) {
    const old = before[key],
      next = after[key];
    if (equalValue(old, next)) continue;
    const value =
      old &&
      next &&
      typeof old === 'object' &&
      typeof next === 'object' &&
      !Array.isArray(old) &&
      !Array.isArray(next)
        ? configChanges(
            old as Record<string, unknown>,
            next as Record<string, unknown>
          )
        : (next ?? null);
    Object.defineProperty(result, key, { value, enumerable: true });
  }
  return result;
}
