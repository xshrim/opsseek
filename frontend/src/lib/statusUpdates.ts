import { onDestroy } from 'svelte';
import { writable } from 'svelte/store';

type Status = 'active' | 'disabled';

// Keep proposed values out of the catalog until the server accepts the change.
// Each page owns one store per object type, including rows temporarily off screen.
export function createStatusUpdates(scope: () => string) {
  const pending = new Map<string, boolean>();
  const { subscribe, set } = writable<ReadonlyMap<string, boolean>>(pending);
  let disposed = false;
  onDestroy(() => {
    disposed = true;
  });

  async function toggle<T>(
    item: { id: string; status: string },
    save: (status: Status) => Promise<T>,
    commit: (result: T, status: Status) => void,
    fail: (error: unknown) => void
  ) {
    const { id } = item;
    if (pending.has(id) || disposed) return;
    const workspace = scope();
    const status = item.status === 'active' ? 'disabled' : 'active';
    pending.set(id, status === 'active');
    set(pending);
    try {
      const result = await save(status);
      if (!disposed && workspace === scope()) commit(result, status);
    } catch (error) {
      if (!disposed && workspace === scope()) fail(error);
    } finally {
      pending.delete(id);
      set(pending);
    }
  }

  return { subscribe, toggle };
}

// PATCH responses need not include list-only metadata (permissions, references, etc.).
export function withStatus<T extends { id: string; status: string }>(
  items: T[],
  updated: Pick<T, 'id' | 'status'>
): T[] {
  return items.map((item) =>
    item.id === updated.id ? { ...item, status: updated.status } : item
  );
}
