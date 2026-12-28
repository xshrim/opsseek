export function labelEntries(labels: Record<string, string> = {}) {
  return Object.entries(labels).map(([key, value]) => key + '=' + value);
}

export function parseLabels(entries: string[]): {
  labels: Record<string, string>;
  error: string;
} {
  const invalid = (error: string) => ({ labels: {}, error });
  if (entries.length > 64) return invalid('最多添加 64 个标签。');
  const pairs = new Map<string, string>();
  for (const entry of entries) {
    const separator = entry.indexOf('=');
    const key = entry.slice(0, separator).trim();
    const value = entry.slice(separator + 1).trim();
    if (separator < 1 || !key || !value)
      return invalid('请使用 key=value，键和值均不能为空。');
    if ([...key].length > 120 || [...value].length > 500)
      return invalid('标签键最多 120 个字符，值最多 500 个字符。');
    if (pairs.has(key)) return invalid('标签键重复，请保留一个相同的键。');
    pairs.set(key, value);
  }
  return { labels: Object.fromEntries(pairs), error: '' };
}
