---
name: jaeger-builtin
description: 通过 Jaeger 资源工具调查 Jaeger 追踪，并保留查询范围、采样与接入缺口。
metadata:
  display: Jaeger 链路追踪
  version: 1.0.0
  objects: Jaeger
  tags: 诊断,巡检,报告,优化
license: MIT
compatibility: ""
allowed-tools: ""
---

# Jaeger 运维

Jaeger 资源提供 `jaeger_health` 和 `jaeger_trace`。`jaeger_trace` 根据 Trace ID 读取调用链，不能把配置和名称当作真实调用链。

`jaeger_health` 用于确认 Jaeger 服务可连接。它只能证明本次服务端点可访问，不能证明查询权限、采样覆盖或调用链完整。

## 适用范围

本技能可用于诊断排障、定期巡检、报告和优化分析。以当前任务目标为准按需取证，不要求必须发现故障，也不将检查项固化为必走流程。

适用于调查服务调用、延迟、错误跨度和 trace 可见性问题。它不修改采样、索引或保留策略，也不构造不存在的 trace ID、服务名、标签或查询语法。

## 调查路径

先确认应用、实例、时间窗口及可用的 Trace ID，再按 `jaeger_trace` 的输入 Schema 查询。使用关联运行时事实、日志中的请求/关联标识和同窗口指标建立有限的交叉证据。

日志时间接近或服务名相同只能提示相关性，不能直接宣称已追踪到完整调用链。

## 工具协同

`jaeger_trace` 返回的服务、跨度、时间和采样范围应与日志/指标对照。运行时与 Loki/Prometheus 证据可帮助定位时间和实例，但不替代 trace 查询。

## 证据边界

发现失败、空目录、查询无匹配、采样缺失、权限拒绝和未接入工具是不同事实。无 trace 结果不等于请求没有发生；有局部 trace 也不等于完整链路已覆盖。

## 巡检要点

巡检可检查关键 Trace ID 在指定窗口的可见性，以及与日志/指标相互印证的异常线索。应明确不能覆盖链路完整性、采样率和跨度属性。

## 报告口径

报告注明服务、trace/跨度范围、时间窗口、查询能力和采样限制。区分直接 trace 事实、日志/指标交叉证据和待验证的调用链环节。
