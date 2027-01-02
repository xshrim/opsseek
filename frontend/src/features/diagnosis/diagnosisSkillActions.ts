import type { DiagnosisEvent } from '../../lib/api';
import type { DiagnosisLiveTimelineItem } from './diagnosisTimelines';
import {
  diagnosisDurationMilliseconds,
  diagnosisJSONText
} from './diagnosisUtils';

const skipReasons: Record<string, string> = {
  'duplicate context skill': '上下文中已包含该技能',
  'higher-priority skill is already active': '已加载更高优先级的同一技能',
  'combined skill instruction budget exceeded': '技能正文总长度超出限制'
};

// The reader emits tool events around the activation. Only the tool events
// carry a call ID, while the activation identifies the skill by catalog ID.
export function createSkillActions() {
  const pending = new Map<
    string,
    { id: string; action: DiagnosisLiveTimelineItem }
  >();
  return function skillAction(
    event: DiagnosisEvent,
    type: string,
    detail: Record<string, unknown>
  ): DiagnosisLiveTimelineItem | undefined {
    const activated = type === 'execution.skill.activated';
    const skipped = type === 'execution.skill.skipped';
    const recommended = type === 'execution.skill.recommended';
    const reader =
      type.startsWith('tool.') && detail.tool === 'read_builtin_skill';
    if (!activated && !skipped && !recommended && !reader) return;

    const args = detail.arguments as
      { id?: string; reason?: string } | undefined;
    const output = detail.output as
      { id?: string; status?: string } | undefined;
    const key = [detail.iteration, detail.call_id || detail.call_sequence].join(
      ':'
    );
    const call = reader
      ? pending.get(key)
      : detail.activation === 'on_demand'
        ? [...pending.values()].find(
            (entry) =>
              entry.id === detail.id && entry.action.status === '执行中'
          )
        : undefined;
    const id = String(detail.id || args?.id || call?.id || output?.id || '');
    const action: DiagnosisLiveTimelineItem = call?.action ?? {
      id: event.id,
      kind: 'action',
      activity: 'skill',
      label: id
        ? `${recommended ? '建议加载技能' : '加载技能'} ${id}`
        : recommended
          ? '建议加载技能'
          : '加载技能',
      status: recommended ? '待确认' : '等待执行',
      duration: '—',
      createdAt: event.created_at
    };
    action.updatedAt = event.created_at;
    if (recommended) {
      action.purpose = String(detail.reason ?? '').trim() || action.purpose;
      action.status = '待确认';
      action.input = diagnosisJSONText({
        id: id || undefined,
        skill_version_id: detail.skill_version_id,
        score: detail.score
      });
      action.output = diagnosisJSONText({
        reason: action.purpose,
        status: '等待模型确认'
      });
    } else if (activated || skipped) {
      if (detail.activation !== 'on_demand')
        action.preloadDurationUs = Number(detail.duration_us ?? 0);
      const name = String(detail.name || id || detail.skill_id || '').trim();
      const reason = String(detail.reason ?? '').trim();
      action.label = name ? `加载技能 ${name}` : '加载技能';
      action.purpose =
        (skipped ? skipReasons[reason] || reason : reason) || action.purpose;
      action.status = skipped ? '已跳过' : '已完成';
      action.duration = diagnosisDurationMilliseconds(
        Number(detail.duration_us) / 1000
      );
      action.input = diagnosisJSONText({
        source: detail.source,
        activation: detail.activation,
        id: id || undefined,
        skill_id: detail.skill_id,
        reason: reason || undefined
      });
      action.output = diagnosisJSONText({
        name: name || undefined,
        skill_version_id: detail.skill_version_id,
        status: action.status
      });
    } else if (type === 'tool.requested' || type === 'tool.started') {
      pending.set(key, { id, action });
      action.purpose = String(
        args?.reason || action.purpose || detail.purpose || ''
      ).trim();
      action.input = diagnosisJSONText({ id, reason: action.purpose });
      if (type === 'tool.started') {
        action.startedAt = event.created_at;
        action.status = '执行中';
      }
    } else {
      pending.delete(key);
      if (action.duration === '—')
        action.duration = diagnosisDurationMilliseconds(
          Number(detail.duration_ms)
        );
      if (
        action.status === '已跳过' ||
        (action.status === '已完成' && type === 'tool.completed')
      )
        return action;
      const alreadyLoaded = output?.status === 'already_loaded';
      action.status =
        type === 'tool.failed'
          ? detail.error_code === 'cancelled'
            ? '已取消'
            : '已失败'
          : alreadyLoaded
            ? '已跳过'
            : '已完成';
      // Reader output may contain the full skill instructions.
      action.output = diagnosisJSONText({
        status: action.status,
        reason: alreadyLoaded ? '技能已加载' : detail.error
      });
    }
    return action;
  };
}

export function appendSkillAction(
  items: DiagnosisLiveTimelineItem[],
  action: DiagnosisLiveTimelineItem
) {
  const previous = items.at(-1);
  if (
    previous?.preloadDurationUs === undefined ||
    action.preloadDurationUs === undefined
  ) {
    items.push(action);
    return;
  }
  // Sum the raw durations before rounding sub-millisecond skill loads.
  const total = previous.preloadDurationUs + action.preloadDurationUs;
  const actions = previous.actions ?? [previous];
  actions.push(action);
  items[items.length - 1] = {
    id: previous.id,
    kind: 'action',
    activity: 'skill',
    label: '加载技能',
    status: previous.status === action.status ? action.status : '部分跳过',
    preloadDurationUs: total,
    duration: total > 0 ? diagnosisDurationMilliseconds(total / 1000) : '—',
    createdAt: previous.createdAt,
    updatedAt: action.updatedAt,
    actions
  };
}
