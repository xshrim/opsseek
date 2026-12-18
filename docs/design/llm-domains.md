# 大模型领域对象

## 状态

本文描述当前实现。I005 历史阶段已按用户确认归档；标准技能包、专家与专家组的重新设计见 [技能、专家与专家组](skills-and-experts.md)，由 [I008](../iterations/I008-skills-experts/iteration.md) 实施。下方的既有模型描述在相应任务交付时更新。

## 边界

Provider（厂商）、Skill（技能）和 Expert（专家）是独立于通用 Resource 的领域对象；Engine（引擎）是统一的大模型运行时，不是可配置的 Resource。

- Provider 保存上游模型服务配置、模型目录和加密凭据。
- Skill 保存可版本化的执行计划、输入输出契约和工具白名单。
- Expert 保存可版本化的专家指令和输出契约。
- Engine 统一负责模型调用、上下文、工具调用、预算、取消、流式事件和审计。

Provider、Skill、Expert 都使用 `scope_id` 归属平台、团队或项目，并沿用 Scope RBAC 的继承和可见性规则；不增加专用 `resource_level` 字段，也不把级别或归属编码进 `id`。对象身份统一规则见[资源与对象模型](resource-model.md#对象身份字段)。

通用资源页面不包含 Provider、Skill 或 Expert。历史资源行由 0067 硬切迁移清理；新的管理入口分别位于“大模型”（渠道、引擎）、“技能”和“专家”页面。

## 权限

独立领域对象使用独立权限前缀：

| 对象 | 读取 | 管理 | 使用/执行 |
| --- | --- | --- | --- |
| Engine | `engine:read` | `engine:manage` | `engine:use` |
| Provider | `provider:read` | `provider:manage` | `provider:use` |
| Skill | `skill:read` | `skill:manage` | `skill:execute` |
| Expert | `expert:read` | `expert:manage` | `expert:use` |

首版权限仍由平台、团队、项目角色通过 Scope 继承授予，不新增对象级授权表。版本记录从属于各自的独立对象，执行时固定已发布版本并写入 Engine 审计。

## API 与数据

独立目录接口为 `/api/v1/engines`、`/api/v1/providers`、`/api/v1/skills` 和 `/api/v1/experts`；版本接口分别使用对应对象 ID。数据库中的独立主表为 `engines`、`providers`、`skills` 和 `experts`，绑定表为 `engine_scope_bindings`、`provider_scope_bindings`，版本表为 `skill_versions` 和 `expert_versions`。

## 大模型工作区

生产页面采用“引擎分层目录 + 厂商详情抽屉”组合布局。引擎位于页面上方，厂商位于下方；厂商抽屉同时承担详情查看和编辑，不再区分两个页面模式。引擎和厂商都支持图标选择。

引擎与厂商的场景标签固定为 `general`（通用）、`diagnosis`（诊断）、`inspection`（巡检）和 `workflow`（工作流）。数据库和 API 仍使用稳定的 `tag` 字段及英文值，中文“场景标签”仅作为用户界面和文档术语。每个 scope 内同一标签只有一个默认绑定，子 scope 查询时优先使用本级绑定，没有本级绑定则继承父 scope；没有场景专用绑定时由 `general` 绑定兜底。绑定只能由对应 scope 的管理权限写入。Provider 的模型能力也使用固定标签列表（文本、流式、工具、结构化输出、推理、向量、音频、视觉、生图），Provider 能力取默认模型能力。结构化输出是模型的基础契约能力，不作为场景默认标签要求；“生图”使用稳定值 `image_generation`。

Engine 内置能力词条使用中文 Agent 能力术语：智能体循环、上下文编排、工具调用、工具网关、技能编排、专家路由、结构化输出、检索增强、工作流编排和流式事件。能力词条目录允许由有权限的管理员持续扩展。

## Engine 运行时适配现状

当前项目已经有一层通用运行时契约：`engine.Engine` 负责统一的执行、流式事件和取消接口，`engine.Runner`/`StreamingRunner` 负责一次执行，`ModelBuilder` 将 Provider/Model 解析隔离在 `llm` 包之外。这样可以让诊断、技能、巡检和工作流只依赖统一的 Engine，不直接依赖某个厂商 SDK。

但当前还不是“可选择多个 Agent 框架”的完整实现。生产实例目前只有一个 `Runtime`，其默认 `AgentRunner` 将 Google ADK Go 的 Agent Loop、工具调用、流式响应和结构化输出直接接入 `backend/engine/runner.go`。Provider 层已经可以适配多个模型厂商和 OpenAI-compatible 接口，但这属于模型接入多样化，不等于 Agent 引擎框架可切换。

后续如果需要多引擎，建议保持上层 `engine.Engine` 契约不变，增加 Engine Adapter/Factory：每个实际框架实现统一的 `Runner` 和 `StreamingRunner`，由 Engine 配置选择 `adk`、`eino`、`ingenimax` 或其他适配器；工具策略、Scope 权限、上下文解析、预算、审计和事件格式仍由 OpsSeek 外层控制，避免被某个框架重新接管。四个候选框架、整体迁移与双引擎共存的详细评估见 [Engine 多 Agent Runtime 候选方案](ai-engine.md#19-多-agent-runtime-候选方案)。

该多引擎方案已经完成设计确认，实施规划由 [I0010 统一运行时协议与双引擎验证](../iterations/I0010-runtime-protocol/iteration.md) 跟踪。当前仍未新增 Runtime Adapter、候选框架依赖或执行数据库结构；I0010 必须先完成质量基线和必要性判断，再冻结契约、进行 ADK Adapter 化，并以 Ingenimax 实验性验证决定是否继续。

## Engine 多副本执行调度

诊断、巡检和 Workflow 共用一套任务传输与本地执行槽位机制。业务记录先提交到 PostgreSQL，发布器再将任务类型和业务 ID 投递到 `taskqueue.Queue`。执行副本先取得本地 Engine 槽位，再从队列领取任务，并从共享数据库恢复授权、输入和业务状态。完整执行树结束后释放槽位，嵌套技能、专家、子 Agent 和 Workflow DAG 节点沿用父级槽位。

- `OPSK_MQ_BACKEND` 在生产和测试环境均默认 `postgres`，支持 `memory`、`postgres`、`nats`。三种后端使用同一任务契约，实际任务领取由选定后端完成。
- PostgreSQL 后端使用 `task_queue` 和 `FOR UPDATE SKIP LOCKED` 分发任务。NATS 后端使用 JetStream 持久化任务引用与共享 durable pull consumer。Memory 后端仅面向单进程，不提供跨副本协调。
- `OPSK_ENGINE_MAX_CONCURRENCY` 默认 `16`，有效范围 `1–128`，表示每个执行副本的顶层任务树容量。三个执行副本各设置 `16` 时，集群最多同时执行 `48` 棵任务树。纯 Scheduler 不贡献 Engine 执行容量。
- 诊断和 Workflow 可以由 Server 或 Worker 执行，巡检由 Worker 执行。这些业务在同一进程内共享 Engine 容量。通知和知识索引使用同一消息后端及各自消费者，不占 Agent 执行槽位。
- 消息传输采用至少一次投递。任务引用在待领取和执行期间按类型与业务 ID 合并，业务租约和状态转换进一步阻止重复执行。传输租约为 60 秒，每 20 秒续租，处理失败后延迟 2 秒重投。业务重试次数和退避由各业务表维护。
- PostgreSQL 和 NATS 的传输队列最多保留 100000 个不同任务引用，Memory 最多保留 4096 个。容量满时业务记录仍保留，后续发布自动重试。每秒按独立游标扫描各业务待执行记录，每批最多 200 条，修复提交业务记录后、发布任务前进程退出的间隙。
- 排队阶段明确使用 `queued` 状态，尚未占用业务执行租约和执行超时。取得本地槽位并领取业务任务后才开始本轮执行计时。
- Workflow 启动和审批恢复接口提交任务后返回 HTTP 202。审批决定在入队前持久化，DAG、节点状态及显式输出引用保留。执行前重新校验权限及定义版本，定义已更改或禁用时结束该次执行，要求重新提交。
- 进程停止或传输租约续租失败时取消执行上下文，未完成任务保持可恢复。其他副本在租约到期后可以重新领取。用户主动取消则写入共享业务状态，执行副本通过本地通知或业务租约检查停止执行。

### 诊断消息与事件的跨副本处理

诊断会话不绑定固定执行副本。HTTP 请求可由任意 Server 接收，消息保存到共享 PostgreSQL。追问与终态会话重新排队在同一事务中提交，当前轮执行期间收到的追问在该轮收尾时重新排队。下一轮可由任意有空闲槽位的 Server 或 Worker 领取。

会话租约覆盖整个执行树，包括最终报告之后的补充处理。当前副本释放租约前，其他副本不能启动该会话下一轮。新执行副本从共享消息、会话配置和授权状态重建上下文，执行中新增的消息进入下一轮处理。

SSE 可连接任意 Server。服务端从 `diagnosis_events` 按事件 ID 读取，使用本地通知加速，并每 300 毫秒轮询补齐其他副本产生的事件。每个会话的事件写入通过数据库行锁保持分配顺序与提交顺序一致，重连从游标继续读取。前端遇到上一轮终态事件时会检查是否还有追问或新执行，并在需要时重新打开事件流。

业务数据库始终是执行状态、消息和结果的共享存储。切换消息后端不会移除这一依赖。分布式租约依赖执行器响应 Go context 取消，已经提交到外部系统的操作仍需要工具自身提供幂等或取消能力，不能承诺外部副作用恰好执行一次。缓存后端继续由独立的 `OPSK_CACHE_BACKEND` 决定。

## Go 生态候选

| 项目 | 类型 | 与当前 Engine 的关系 | 结论 |
| --- | --- | --- | --- |
| Google ADK Go | Agent 框架 | 当前已经使用，且与 Google GenAI/ADK 模型接口衔接 | 继续作为首个内置适配器 |
| CloudWeGo Eino | Go 原生 Agent/Graph 框架 | 可作为第二个 Agent Adapter，适合图编排、工具和多 Agent | 最值得优先评估的替代框架 |
| LangChainGo | Go Agent/Chain/RAG 框架 | 能覆盖链、工具、检索和 Agent，但需要额外收敛其运行状态与事件模型 | 适合快速验证和集成较多第三方组件 |
| Google Genkit Go | Flow/Tool/Model 应用框架 | 更偏应用流程和可观测性，可作为轻量流程型适配器 | 适合工作流场景，不宜直接替代核心 Agent Loop |
| OpenAI Go SDK | 厂商模型 SDK | 负责 Responses/Chat 等模型 API，不提供 OpsSeek 所需的完整 Agent 运行时 | 作为 Provider Adapter，不作为 Engine 框架 |
| Anthropic Go SDK | 厂商模型 SDK | 负责 Claude Messages 等模型 API，不负责 Scope、工具策略和审计 | 作为 Provider Adapter，不作为 Engine 框架 |
| Vercel AI SDK | TypeScript/JavaScript SDK | 主要面向 JS/TS 服务和前端流式协议，暂无同等定位的官方 Go Agent Runtime | 不建议作为 Go Engine 依赖，可参考其流式协议 |

因此，当前答案是：项目已经支持“统一 Engine 抽象下接入多个模型 Provider”，但尚未支持“运行时可配置地选择多个 Agent 框架”。后续落地多引擎时，ADK Go 继续作为默认和兼容基线；Ingenimax/agent-sdk-go 在版本和行为稳定后优先作为功能型第二适配器；Eino 作为 Go 原生图编排候选，Microsoft Agent Framework Go 作为工作流、检查点和人工审批候选。OpenAI 和 Anthropic 应放在 Provider/Model 适配层，而不是与这些 Agent 框架并列的 Engine Runtime。集成应采用 `ai-engine.md` 第 19 节定义的 Adapter-first 方案，不允许不同框架各自接管权限、工具审计或执行主状态。

Provider 的创建和更新接口为 `POST/PATCH /api/v1/providers`，凭据单独加密保存；Engine 的创建和更新接口为 `POST/PATCH /api/v1/engines`。

统一运行时审计表为 `engine_execution_events` 和 `engine_execution_tool_calls`。历史迁移文件和已经应用的迁移名称保留原名，0060 迁移负责把运行数据和版本关系迁移到独立领域表。
