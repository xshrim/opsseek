import type { InspectionEvent } from '../../lib/api';
export const fieldLabels: Record<keyof InspectionEvent, string> = {
  level: '事件级别',
  task: '任务名称',
  labels: '任务标签',
  scope: '范围级别',
  sname: '范围对象',
  trigger: '触发方式',
  uid: '触发人 ID',
  actor: '触发人名称',
  ctime: '产生时间',
  duration: '耗时（毫秒）',
  status: '执行状态',
  unchecked: '未核实项',
  content: '结果内容',
  notify: '请求通知',
  reason: '通知原因',
  id: '事件 ID',
  tid: '任务 ID',
  sid: '范围 ID'
};
export const eventKeys = Object.keys(fieldLabels) as (keyof InspectionEvent)[];
