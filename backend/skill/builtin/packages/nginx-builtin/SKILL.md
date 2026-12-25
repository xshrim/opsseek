---
name: nginx-builtin
description: 通过 Nginx 资源工具、关联运行时、日志和指标调查 Nginx 相关证据。
metadata:
  display: Nginx 运维
  version: 1.0.0
  objects: Nginx
  tags: 诊断,巡检,报告,优化
license: MIT
compatibility: ""
allowed-tools: ""
---

# Nginx 运维

Nginx 资源提供 `nginx_health`、`nginx_config`、`nginx_logs` 和 `nginx_stub_status` 四个只读工具。Direct 资源通过配置的 SSH 副本执行，Agent 资源通过关联 MCP Server 执行。工具只访问资源声明的副本和路径，不猜测配置路径或日志格式。

## 适用范围

本技能可用于诊断排障、定期巡检、报告和优化分析。以当前任务目标为准按需取证，不要求必须发现故障，也不将检查项固化为必走流程。

适用于反向代理或 Web 服务的进程/容器/Pod 状态、监听地址、日志、指标和已发现控制面能力问题。它不重载配置、不修改 upstream、不变更证书或流量规则。

## 调查路径

先确认 Nginx 资源的副本和服务路径，再按需调用健康、配置、日志或 stub_status 工具。错误、超时和访问问题优先查同窗口的日志与指标，运行时资源用于补充进程、容器或 Pod 背景。

配置文件、状态页、模块和日志路径必须来自绑定、运行时发现或工具返回，不能使用常见默认路径替代现场事实。

## 工具协同

`nginx_health` 用于服务状态，`nginx_config` 用于配置文件，`nginx_logs` 用于访问和错误日志，`nginx_stub_status` 用于已启用的 stub_status 统计。`loki_query_logs` 和 `prometheus_query_metrics` 用于同时间窗口的外部日志与指标，应按具体副本关联。

## 证据边界

监听存在不等于路由、TLS、upstream 或业务请求成功。配置读取失败、日志路径未配置和 stub_status 未启用都应单独报告，不能用运行时关系或时间接近替代直接证据。

## 巡检要点

巡检可关注副本可定位性、服务状态、配置、异常日志、关键错误指标和 stub_status 统计。未提供相应路径或未启用 stub_status 时，应说明对应内部状态未覆盖。

## 报告口径

报告注明承载运行时、实例对象、时间窗口和直接证据来源。将代理层现象、后端服务事实与配置推断分开表达。
