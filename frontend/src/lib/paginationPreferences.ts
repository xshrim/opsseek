import { writable, type Writable } from 'svelte/store';

export const pageSizePreference = writable(20);
export const autoLoadMorePreference = writable(false);
export const pageSizeOptions = [10, 20, 50, 100] as const;
export const paginationPreferencesContext = Symbol('user-preferences');

export interface PaginationPreferencesContext {
  pageSize: Writable<number>;
  autoLoadMore: Writable<boolean>;
  savePageSize: (pageSize: number) => Promise<boolean>;
  saveAutoLoadMore: (enabled: boolean) => Promise<boolean>;
}
