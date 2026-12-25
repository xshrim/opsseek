---
name: tong-http-server-builtin
description: 通过 TongHttpServer 资源工具、关联运行时、日志和指标调查 TongHttpServer，不假定其与 Nginx 兼容。
metadata:
  display: TongHttpServer 运维
  version: 1.0.0
  objects: TongHttpServer
  tags: 诊断,巡检,报告,优化
license: MIT
compatibility: ""
allowed-tools: ""
---

# TongHttpServer 运维

TongHttpServer 资源提供 `tonghttpserver_health`、`tonghttpserver_config`、`tonghttpserver_logs` 和 `tonghttpserver_stub_status` 四个独立的只读工具。Direct 资源通过配置的 SSH 副本执行，Agent 资源通过关联 MCP Server 执行。工具名称、配置路径和日志路径均属于 TongHttpServer 资源，不与 Nginx 共用。

## 适用范围

本技能可用于诊断排障、定期巡检、报告和优化分析。以当前任务目标为准按需取证，不要求必须发现故障，也不将检查项固化为必走流程。

适用于进程、容器、Pod、监听、日志、指标和已发现动态工具所能覆盖的服务问题。它不修改服务配置、证书、路由或生命周期。

## 调查路径

先确认 TongHttpServer 资源的副本和服务路径，再按需调用健康、配置、日志或 stub_status 工具。错误或性能问题应按同一副本和时间窗口读取日志、指标，运行时资源用于补充部署背景。

没有可用副本或工具返回错误时，说明无法直接验证服务状态，不以默认端口、默认路径或与 Nginx 的经验替代现场事实。

## 工具协同

`tonghttpserver_health` 用于服务状态，`tonghttpserver_config` 用于配置文件，`tonghttpserver_logs` 用于访问和错误日志，`tonghttpserver_stub_status` 用于已启用的 stub_status 统计。`loki_query_logs` 与 `prometheus_query_metrics` 用于收集同窗口现象，输入对象应来自同一资源副本。

## 证据边界

监听存在不等于请求成功，日志片段和指标趋势也不等于配置已验证。目录为空、权限拒绝、路径未配置和查询无结果分别报告。不得将 Nginx 术语、配置或接口扩展到 TongHttpServer。

## 巡检要点

巡检可检查副本可定位性、服务状态、配置、异常日志、关键错误/延迟指标和 stub_status 统计。产品内部路由、连接池和未配置路径对应的细节必须列为未覆盖。

## 报告口径

报告注明实际承载运行时、实例、时间窗口和证据来源，区分直接产品工具结果、运行时事实和基于日志/指标的有限推断。
