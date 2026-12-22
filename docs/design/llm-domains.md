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

通用资源页面不包含 Provider、Skill 或 Expert。管理入口分别位于“模型”（渠道、引擎）、“技能”和“专家”页面。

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

首问和模型首次输出非空文字前的追问直接显示在对话中。当前执行尝试首次输出非空文字后，直至本轮结束，追问均进入引导队列，包括中途调用工具、等待结果和恢复推理期间。服务端在追加消息的事务内判断，并用消息元数据 `guidance_for` 记录当时的运行 ID。快照中的 `messages` 与 `queued_messages` 互斥，原回答结束后引导消息回到对话中。

交互式诊断保留模型原文。引用紧跟相关数值、短语或句子，允许出现在句中。没有引用的语句、段落、列表项和表格行不加标注。引擎校验实际出现的引用，拒绝不存在、无权读取、来源不符或采集不完整的引用。需要来源的整轮回答没有引用或部分检查未完成时，报告状态为 `warning`，正文不追加提示。通用提示词不规定栏目，具体格式由任务、技能和输出 Schema 决定。巡检和结构化证据报告继续严格校验。

任意 Server 都可以接收追问。每个用户问题在同一个 PostgreSQL 事务中创建消息、排队中的 `diagnosis_runs` 记录和 `message.created` 事件，并固定这一轮的资源 ID 和协作配置。队列负责唤醒会话。取得槽位的执行副本按轮次序号领取最早未完成的问题，同一会话最多有一轮处于运行中。领取后才记录该轮开始时间。模型上下文只包含此前成功的轮次和当前问题。

每次领取都生成独立租约令牌，并递增 `attempt`。同一轮最多允许 3 次执行尝试，下一次领取只写入恢复失败状态。释放仍在运行的轮次时按指数退避，正常完成后立即允许领取下一轮。保存结果时在 5 秒内最多尝试提交 3 次，租约冲突、记录不存在和输入无效立即返回。提交重试不重新调用模型。

诊断、调查、因果链、巡检批次和 Workflow 模型节点按业务轮次、执行尝试、节点路径和节点尝试区分执行 ID。模型请求内部重试使用 `model_attempt`。执行副本中断后，接管者复用原 `run_id`，使用新的 Engine 执行 ID。过期执行者不能再写入结果，报告和因果链只使用当前尝试的证据。用户主动停止会取消该会话正在执行和排队的所有问题，并丢弃未提交的回答。单轮执行失败只结束该轮。普通对话中断可以保留标为 `partial` 的回答，需核验证据时不保留未核验的回答。

回答、报告、轮次状态、会话状态和结束事件在同一个事务提交。`answer_message_id` 关联回答，`run_id` 和 `attempt` 区分不同轮次和重试。`report.ready` 携带 `chain_pending` 时，前端可以先显示回答，继续接收 `causal_chain.ready` 或 `causal_chain.failed`。会话租约覆盖因果链生成，释放后其他副本才可启动下一轮。

SSE 可连接任意 Server。服务端按事件 ID 读取，每批最多 200 条。每批用同一条查询读取会话访问字段与事件，即使空闲也重新检查共享状态。本地通知立即唤醒读取，跨副本轮询从 300 毫秒开始，空闲时逐步延长至 2 秒。会话行锁保证同一会话的事件 ID 顺序和提交顺序一致。断线后从游标继续读取。

会话快照使用只读可重复读事务，默认读取最近 50 轮的消息、窗口内最近 5000 条事件和证据摘要。最早未完成的问题在窗口之外时额外保留这一轮。响应包含 `before_sequence` 时，用同名查询参数读取更早的轮次。前端按消息 ID 配对，按当前轮次和尝试恢复流式内容。诊断阶段由轮次和事件推导。展开证据时按会话及证据 ID 调用 `GET /diagnosis-sessions/{sessionID}/evidence/{evidenceID}`，重新检查会话和资源读权限。

### 模型流和巡检恢复

模型请求按有效内容更新空闲超时，心跳和纯空白片段不延长等待。Chat Completions 和 Anthropic 单次 SSE 流的大小上限为 32 MiB。已向调用方输出内容后禁止自动重放。诊断首段文本立即发送，后续短片段在新片段到达且距上次发送超过 50 毫秒、累计达到 1 KiB、其他事件到达或执行返回时刷新。长请求定期续租 Provider 并发配额，失去租约时中止请求。

巡检在每批采集结束后提交带有执行 ID 和证据的成功目标，接管者跳过这些目标。批次提交前中断仍可能触发重复采集。重试成功后采用最终报告的级别和通知决定，保留历史事件、用量和证据引用。手动运行和调试即使失败也不发送通知。缺失报告时，执行副本再次核验原执行、资源和证据的归属与当前权限，使用完整的成功观测摘要生成报告。恢复报告阶段禁用工具。空报告、未完成报告或缺失必要引用的结果不能标记为成功。

### 部署顺序

诊断轮次、消息和报告关联已包含在 `0001_initial.sql` 中。基线仅支持新库初始化。切换旧部署前需先暂停新任务、排空旧执行副本并备份数据库，具体要求见[部署指南](../guides/deployment.md)。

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

统一运行时审计表为 `engine_execution_events` 和 `engine_execution_tool_calls`。执行时的引擎绑定和实际解析出的模型分别记录在 `engine_executions` 和 `engine_execution_models` 中。
