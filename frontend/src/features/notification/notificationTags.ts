import type { InspectionNotificationRule } from '../../lib/api';

type Target = InspectionNotificationRule['targets'][number];
export type TargetDraft = Omit<Target, 'tags'> & { tagsText: string };

export function targetDraft({ tags, ...target }: Target): TargetDraft {
  return {
    ...target,
    recipients: [...target.recipients],
    tagsText: Object.entries(tags ?? {})
      .map(([key, value]) => `${key}: ${value}`)
      .join('\n')
  };
}

// Only split outside Go actions. A key can contain assignments and quoted colons.
function separator(line: string) {
  let action = false;
  let quote = '';
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (!action) {
      if (ch === ':' || ch === '：') return i;
      if (line.startsWith('{{', i)) {
        action = true;
        i++;
      }
    } else if (quote) {
      if (ch === '\\' && quote !== '`') i++;
      else if (ch === quote) quote = '';
    } else if (ch === '"' || ch === "'" || ch === '`') quote = ch;
    else if (line.startsWith('}}', i)) {
      action = false;
      i++;
    }
  }
  return -1;
}

export function parseNotificationTags(text: string) {
  const tags = new Map<string, string>();
  for (const [index, line] of text.split(/\r?\n/).entries()) {
    if (!line.trim()) continue;
    const pos = separator(line);
    const key = line.slice(0, pos).trim();
    const value = line.slice(pos + 1).trim();
    const prefix = `第 ${index + 1} 行`;
    let error = '';
    if (pos < 1 || !key || !value) error = prefix + '请填写完整的 key:value';
    else if (tags.has(key)) error = prefix + '的标签键重复';
    else if (tags.size >= 32) error = '每个目标最多 32 个标签';
    else if ([...key].length > 200 || [...value].length > 2000)
      error = prefix + '的键最多 200 字符，值最多 2000 字符';
    if (error) return { error, tags: {} };
    tags.set(key, value);
  }
  return { error: '', tags: Object.fromEntries(tags) };
}
