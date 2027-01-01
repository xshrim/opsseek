# 文档总览

文档按“当前事实、可执行步骤、强制规则、历史证据”分层。一个事实只保留一个权威位置，其他地方只链接，不复制完整规则。

## 从哪里开始

| 目标 | 入口 |
| --- | --- |
| 本地开发、测试、环境变量和镜像 | [guides/development.md](guides/development.md) |
| 构建、Compose、Helm、迁移、发布和回滚 | [guides/deployment.md](guides/deployment.md) |
| 管理员、用户、巡检、通知和运行检查 | [guides/operations.md](guides/operations.md) |
| MCP、资源接入、内置 Skill 和关系型诊断 | [guides/integrations.md](guides/integrations.md)、[guides/diagnostics.md](guides/diagnostics.md) |
| 故障恢复 | [runbooks/](runbooks/) |
| 当前架构和领域设计 | [design/](design/) |
| 编码、UI、日志、Git 和文档规则 | [standards/](standards/) |
| 长期决策 | [adr/README.md](adr/README.md) |
| 迭代范围和验收记录 | [iterations/](iterations/) |

## 当前迭代

[I0010 统一运行时协议与双引擎验证](iterations/I0010-runtime-protocol/iteration.md) 尚在规划中。现行引擎使用 ADK，Ingenimax 尚未接入。详见[候选方案](design/ai-engine.md#19-多-agent-runtime-候选方案)。

当前设计见[技能与专家](design/skills-and-experts.md)、[智能巡检](design/intelligent-inspection-v2.md)和 [Bundle 首次创建](design/resource-model.md#bundle-首次创建)。

## 最近验收

2027-01-02 完成以下三个迭代的验收与归档，共 3 项需求、13 项任务。基线为 `main@e955fe6`。

| 迭代 | 范围 | 验收记录 |
|---|---|---|
| [I0019](iterations/archived/I0019-execution-recovery/iteration.md) | 执行与通知异常恢复 | [5 项任务](iterations/archived/I0019-execution-recovery/R001-requirement-acceptance.md) |
| [I0020](iterations/archived/I0020-engine-investigation/iteration.md) | 引擎原生委派、巡检协同倾向与历史清理 | [4 项任务](iterations/archived/I0020-engine-investigation/R001-requirement-acceptance.md) |
| [I0021](iterations/archived/I0021-engine-execution/iteration.md) | 诊断与巡检执行能力统一 | [4 项任务](iterations/archived/I0021-engine-execution/R001-requirement-acceptance.md) |

## 2027-01-01 迭代验收

2027-01-01 按用户要求完成以下 10 个已交付迭代的验收与归档。基线为 `main@e955fe6`，验证包含当前修复分支的工作区改动。共 42 项需求，其中 [I0018-R002](iterations/archived/I0018-resource-inspection/R002-requirement-acceptance.md) 补录本轮可靠性修复。

| 迭代 | 范围 | 需求数 |
|---|---|---:|
| [I008](iterations/archived/I008-skills-experts/iteration.md) | 标准技能与专家体系 | 9 |
| [I009](iterations/archived/I009-intelligent-inspection-v2/iteration.md) | 智能巡检第二版 | 14 |
| [I0011](iterations/archived/I0011-dynamic-context-coverage/iteration.md) | 诊断与巡检动态上下文 | 1 |
| [I0012](iterations/archived/I0012-bundle-publish/iteration.md) | Bundle 首次创建性能优化 | 1 |
| [I0013](iterations/archived/I0013-inspection/iteration.md) | 巡检结果与通知治理 | 1 |
| [I0014](iterations/archived/I0014-model-channels/iteration.md) | 模型渠道 | 3 |
| [I0015](iterations/archived/I0015-project-workspace/iteration.md) | 项目工作区 | 3 |
| [I0016](iterations/archived/I0016-diagnosis-progress/iteration.md) | 诊断进展反馈 | 6 |
| [I0017](iterations/archived/I0017-observability-canvas/iteration.md) | 观测运行流程画布 | 2 |
| [I0018](iterations/archived/I0018-resource-inspection/iteration.md) | 资源加载展示与巡检通知正文 | 2 |

- `make quality` 通过，含 Go 测试、静态检查、Helm 检查和前后端构建。前端 394 项单测通过，类型检查无错误和警告。
- 在 `frontend` 执行 `npm run test:e2e -- --workers=3`。首次 102 项通过，修复编辑器切换模式后的残留高亮并同步旧用例的页面入口、控件和模拟数据后，111 项全部通过。浏览器使用模拟业务接口。
- 隔离 PostgreSQL 16 和 pgvector 环境下，`make backend-integration-test` 的 18 个包通过。另在 `backend` 执行 `go test -tags=integration -count=1 ./application ./httpapi`，覆盖拓扑和 Bundle 发布。数据库、Redis 及 PostgreSQL MCP 的可选用例在专用实例上补测通过。Kafka 未配置。
- 未在业务库应用迁移，未调用真实大模型或发送外部通知。部署和性能验证见[后续事项](backlog.md#当前事项)。本记录不表示已经合并、推送或发布。

## 早期归档

[I001](iterations/archived/I001-initial/iteration.md)、[I002](iterations/archived/I002-ui-function-optimization/iteration.md)、[I003](iterations/archived/I003-ai-engine/iteration.md)、[I004](iterations/archived/I004-unified-resource-access/iteration.md)、[I005](iterations/archived/I005-skill-intelligent-inspection/iteration.md)、[I006](iterations/archived/I006-notification-mechanism/iteration.md)、[I007](iterations/archived/I007-project-application-creation/iteration.md)。

I002 至 I007 按当时用户确认完成文档验收。原始记录及其未验收事项保留在对应迭代内。

## 目录职责

```text
docs/
├── README.md             # 本索引
├── design/               # 当前系统设计和领域边界
├── guides/               # 可执行步骤，按场景合并维护
├── runbooks/             # 生产故障、恢复和应急处置
├── standards/            # 必须遵守的工程规则
├── adr/                  # 长期技术决策及其历史
├── iterations/           # 当前迭代；封板后移入 archived/
├── templates/            # 迭代、需求和验收模板
├── backlog.md            # 尚未形成完整范围的事项
└── known-limitations.md  # 当前限制和容量边界
```

## 维护规则

- 设计文档只描述当前实现或已确认的目标边界，不写临时计划。
- 指南只保留能直接执行的步骤；配置和命令以 Makefile、Compose、Helm 为准。
- Runbook 只描述故障处置，不重复部署指南。
- ADR 记录为什么作出决定；若决定改变，新增或更新 ADR，并同步当前设计文档。
- 迭代文档记录范围和验收证据，不作为日常使用手册。
- 已封板迭代只读；新范围创建新迭代或进入 `backlog.md`。
- 移动、合并或删除文档后，必须更新全仓库链接并运行链接检查。
