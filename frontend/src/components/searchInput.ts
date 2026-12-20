import type { SearchFieldOption } from './SearchInput.svelte';

// Keep quoted field values intact when expanding the shared keyword field.
export function expandKeyword(query: string) {
  return query.replace(/(?:^|\s)[\w.-]+:(?:"[^"]*"|'[^']*'|\S*)/g, (token) =>
    token.replace(
      /^(\s?)q:(.*)$/,
      (_, space, value: string) => space + value.replace(/^(["'])(.*)\1$/, '$2')
    )
  );
}

export function parseSearchFields(query: string, options: SearchFieldOption[]) {
  const configured = new Set(options.map((field) => field.key));
  const parsed: Record<string, string> = {};
  const pattern = /(?:^|\s)([\w.-]+):("[^"]*"|'[^']*'|\S+)/g;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(query))) {
    if (!configured.has(match[1])) continue;
    parsed[match[1]] = match[2].replace(/^(["'])|(["'])$/g, '');
  }
  return parsed;
}

export function freeSearchQuery(query: string, options: SearchFieldOption[]) {
  const keys = new Set(options.map((field) => field.key));
  return query
    .replace(
      /(?:^|\s)([\w.-]+):(?:"[^"]*"|'[^']*'|\S*)/g,
      (token, key: string) => (keys.has(key) ? ' ' : token)
    )
    .trim();
}
