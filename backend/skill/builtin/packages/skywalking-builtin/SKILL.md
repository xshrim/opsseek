---
name: skywalking-builtin
description: 通过 SkyWalking 资源工具和相互印证的运行时、日志和指标证据调查链路，不把配置关系当作已观测拓扑。
metadata:
  display: SkyWalking 观测
  version: 1.0.0
  objects: Skywalking
  tags: 诊断,巡检,报告,优化
license: MIT
compatibility: ""
allowed-tools: ""
---

# SkyWalking 运维

SkyWalking 资源提供 `skywalking_health` 和 `skywalking_trace`。链路查询使用资源适配器支持的 GraphQL 请求，不虚构服务地图、调用链、告警或拓扑事实。

`skywalking_health` 用于确认 SkyWalking 服务可连接。它不能证明服务拓扑、指标、告警或调用链查询能力已经可用。

## 适用范围

本技能可用于诊断排障、定期巡检、报告和优化分析。以当前任务目标为准按需取证，不要求必须发现故障，也不将检查项固化为必走流程。

适用于服务、调用、延迟、错误和观测覆盖问题。它不修改采样、告警、服务配置或指标规则，不假定任何 GraphQL 查询、服务名或时间格式。

## 调查路径

先确定目标应用、实例与时间窗口和 Trace ID，再按 `skywalking_trace` 的输入和返回结构查询。从运行时、Loki 日志和 Prometheus 指标中收集同窗口证据，说明这只是旁路验证。

## 工具协同

`skywalking_trace` 的输入和结果以 Tool Catalog 为准；运行时工具帮助确认实例存在，日志和指标帮助验证错误、延迟或资源压力。不同来源只能在对象和时间范围一致时交叉印证。

## 证据边界

资源配置、应用拓扑或服务名称不等于 SkyWalking 已采集到的服务地图或调用链。无匹配、采样不足、目录为空、权限不足和查询失败分别记录。没有 trace 证据时，不能从日志时间相近推断具体父子调用关系。

## 巡检要点

巡检可检查关键服务/实例在明确窗口中的链路可见性，以及日志指标中的异常是否与已观测信号一致。仍应明确未覆盖完整拓扑和告警细节。

## 报告口径

报告注明直接工具或旁路证据、服务/实例范围、时间窗口、采样与权限限制。区分观测事实、交叉推断和需进一步获取的链路信息。
