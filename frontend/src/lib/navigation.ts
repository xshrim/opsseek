export type NavigationView =
  | 'overview'
  | 'project'
  | 'resource'
  | 'llm'
  | 'observability'
  | 'skill'
  | 'expert'
  | 'diagnosis'
  | 'inspection'
  | 'notification'
  | 'access';

const titles: Record<NavigationView, string> = {
  overview: '平台总览',
  project: '项目管理',
  resource: '资源管理',
  llm: '模型引擎',
  observability: '运行观测',
  skill: '技能编排',
  expert: '专家协同',
  diagnosis: '智能诊断',
  inspection: '智能巡检',
  notification: '通知中心',
  access: '权限审计'
};

const breadcrumbs: Record<NavigationView, string> = {
  overview: '总览',
  project: '项目',
  resource: '资源',
  llm: '模型',
  observability: '观测',
  skill: '技能',
  expert: '专家',
  diagnosis: '诊断',
  inspection: '巡检',
  notification: '通知',
  access: '权限'
};

export function viewTitle(view: NavigationView) {
  if (view === 'access') return '权限审计';
  return titles[view];
}

export function viewBreadcrumb(view: NavigationView) {
  return view === 'access' ? '智能运维平台 / 权限' : breadcrumbs[view];
}
