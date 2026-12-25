---
name: alertmanager-builtin
description: 通过 Alertmanager 资源工具调查告警，并严格区分 Prometheus 活跃告警与路由、静默、抑制和通知投递状态。
metadata:
  display: Alertmanager 告警管理
  version: 1.0.0
  objects: Alertmanager
  tags: 诊断,巡检,报告,优化
license: MIT
compatibility: ""
allowed-tools: ""
---

# Alertmanager 运维

Alertmanager 资源提供 `alertmanager_health` 和 `alertmanager_get_alerts`，用于读取当前告警。当前工具不覆盖静默、抑制、路由或通知投递状态，不能把 Prometheus 告警状态误写成 Alertmanager 内部状态。

`alertmanager_health` 用于确认 Alertmanager 服务可连接。它不证明路由、静默、抑制或通知投递已正常执行。

## 适用范围

本技能可用于诊断排障、定期巡检、报告和优化分析。以当前任务目标为准按需取证，不要求必须发现故障，也不将检查项固化为必走流程。

适用于调查某个告警是否可见、是否可能影响关联应用，以及本轮是否存在已授权的 Alertmanager 动态工具。它不创建或解除静默，不修改路由、接收器、抑制规则或通知配置。

## 调查路径

先确认告警所关联的应用、资源和时间范围。用 `alertmanager_get_alerts` 读取 Alertmanager 当前告警，并用 `prometheus_get_alerts`、`prometheus_query_metrics`、运行时状态或日志交叉验证告警对应的现象。

不要为了完整性虚构静默、抑制或投递查询，应把问题收敛为“可验证的告警现象”和“尚不能直接验证的 Alertmanager 控制面”。

## 工具协同

`alertmanager_get_alerts` 和 Prometheus 的 `prometheus_get_alerts` 提供告警背景，`prometheus_query_metrics` 和关联日志/运行时工具用于验证同一时间窗口的实际信号。对象和参数必须来自资源绑定或前一步结果。

## 证据边界

Prometheus 活跃告警不等于 Alertmanager 已路由、未被静默、未被抑制或已成功通知。查询失败、目录为空、权限拒绝、无匹配和未接入工具应分别表达。没有告警也不能证明不存在故障或规则覆盖完整。

## 巡检要点

巡检可检查 Alertmanager 当前告警、关联 Prometheus 告警、对应指标或运行时异常。应明确不覆盖路由、静默、抑制和投递成功率。

## 报告口径

报告注明告警来源、对象、时间窗口和直接/间接证据。将活跃告警、指标事实、Alertmanager 控制面推断和无法验证项分开表述。
