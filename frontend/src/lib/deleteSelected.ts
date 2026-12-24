import { errorMessage } from './errorMessage';

export async function deleteSelected<T extends { id: string }>(
  targets: T[],
  remove: (item: T) => Promise<unknown>,
  describeError: (error: unknown, fallback: string) => string = errorMessage
) {
  const results = await Promise.allSettled(
    targets.map(async (item) => remove(item))
  );
  const removed = new Set<string>();
  const failedIds: string[] = [];
  let reason = '';
  results.forEach((result, index) => {
    const id = targets[index].id;
    if (result.status === 'fulfilled') removed.add(id);
    else {
      failedIds.push(id);
      reason ||= describeError(result.reason, '请刷新列表后重试。');
    }
  });
  const failure = failedIds.length
    ? `已删除 ${removed.size} 项，${failedIds.length} 项删除失败。${reason}`
    : '';
  return { removed, failedIds, failure };
}
