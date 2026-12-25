---
name: tempo-builtin
description: 通过 Tempo 资源工具和可相互印证的运行时、日志和指标证据调查 Tempo 追踪。
metadata:
  display: Tempo 链路追踪
  version: 1.0.0
  objects: Tempo
  tags: 诊断,巡检,报告,优化
license: MIT
compatibility: ""
allowed-tools: ""
---

# Tempo 运维

Tempo 资源提供 `tempo_health` 和 `tempo_trace`。`tempo_trace` 根据 Trace ID 读取调用链，查询失败或返回不完整时仍需保留采样、权限和时间范围限制。

`tempo_health` 用于确认 Tempo 服务可连接。它只能证明本次健康端点可访问，不能证明某个服务的链路、采样或跨度数据完整。

## 适用范围

本技能可用于诊断排障、定期巡检、报告和优化分析。以当前任务目标为准按需取证，不要求必须发现故障，也不将检查项固化为必走流程。

适用于服务调用、trace 可见性、延迟和错误关联问题。它不修改采样、保留策略或数据，也不编造 trace ID、service 标签、查询语言或 Tempo API。

## 调查路径

先确定应用、实例、时间窗口和已知 Trace ID，再按 `tempo_trace` 的 Schema 查询。使用实际运行时状态、日志中的关联标识与 Prometheus 指标建立交叉证据，但不把旁路证据描述为完整追踪。

## 工具协同

`tempo_trace` 产生的 trace/跨度事实应与同一对象和窗口的日志、指标对照；运行时工具确认实例与部署背景。每一步输入必须来自绑定或前一步结果，不能通过名称猜测或自行生成标识。

## 证据边界

日志时间接近、服务名相似或错误指标上升都不能单独证明调用链。无结果可能是采样、标签、时间窗口、权限或工具缺失；部分 trace 不代表调用链完整。

## 巡检要点

巡检可检查 Trace ID 的可见性以及 trace 与日志/指标的交叉异常线索。应明确不覆盖 trace 完整性、采样率和跨度属性。

## 报告口径

报告区分实际 trace 查询结果、旁路关联证据和无法验证项，标明服务、时间窗口、工具能力和采样/截断限制。
