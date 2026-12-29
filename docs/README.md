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

## 当前设计与迭代

- [Bundle 首次创建](design/resource-model.md#bundle-首次创建) 的验证见 [I0012](iterations/I0012-bundle-publish/iteration.md)。

- [技能、专家与专家组设计](design/skills-and-experts.md)：已确认目标设计，实施状态见 [I008 标准技能与专家体系](iterations/I008-skills-experts/iteration.md)。
- [智能巡检第二版设计](design/intelligent-inspection-v2.md)：任务描述驱动、草稿与调试、只读查询及通用技能路由，实施与验证见 [I009 智能巡检第二版](iterations/I009-intelligent-inspection-v2/iteration.md) 和 [I0013 巡检结果与通知治理](iterations/I0013-inspection/iteration.md)。
- [Engine 多 Agent Runtime 候选方案](design/ai-engine.md#19-多-agent-runtime-候选方案)：ADK 默认、Ingenimax 实验性验证与外部 Harness 协议边界，实施规划见 [I0010 统一运行时协议与双引擎验证](iterations/I0010-runtime-protocol/iteration.md)。
- 已封板：[I001](iterations/archived/I001-initial/iteration.md)、[I002](iterations/archived/I002-ui-function-optimization/iteration.md)、[I003](iterations/archived/I003-ai-engine/iteration.md)、[I004](iterations/archived/I004-unified-resource-access/iteration.md)、[I005](iterations/archived/I005-skill-intelligent-inspection/iteration.md)、[I006](iterations/archived/I006-notification-mechanism/iteration.md)、[I007](iterations/archived/I007-project-application-creation/iteration.md)。
- I002–I007 本次依据用户确认进行文档验收与归档，未重新执行测试；历史验收证据与当时的未验收记录保留在各归档文件中。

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
