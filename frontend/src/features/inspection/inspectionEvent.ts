import type { InspectionEvent } from '../../lib/api';
type EventField = Exclude<keyof InspectionEvent, 'notification_status'>;
export const fieldLabels: Record<EventField, string> = {
  level: '事件级别',
  task: '任务名称',
  labels: '任务标签',
  scope: '范围级别',
  sname: '范围对象',
  pid: '项目编号',
  project: '项目名称',
  gid: '团队编号',
  team: '团队名称',
  trigger: '触发方式',
  uid: '触发人 ID',
  actor: '触发人名称',
  ctime: '产生时间',
  duration: '耗时（毫秒）',
  status: '执行状态',
  unchecked: '未核实项',
  content: '结果内容',
  evidence: '证据摘要',
  knowledge: '知识摘要',
  reason: '分级依据',
  id: '事件 ID',
  tid: '任务 ID',
  sid: '范围 ID'
};
export const eventKeys = Object.keys(fieldLabels) as EventField[];
