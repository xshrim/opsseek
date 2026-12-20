export function collection<T>(items: T[]) {
  return { items, total: items.length, has_more: false, next: null };
}
