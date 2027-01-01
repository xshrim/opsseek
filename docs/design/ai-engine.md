# 历史：Provider 与 Engine 设计

> 本文保留 I003 的运行契约说明。当前实现以[大模型领域对象](llm-domains.md)为准：Provider、Skill、Expert 均为独立领域对象，运行时统一称为 Engine。

**状态：** I003 实施版本
**适用范围：** I003 后续 Engine 改造
**最后更新：** 2026-10-15

## 1. 设计结论

第一版只保留两个核心概念：

```text
Provider（渠道与模型目录）
        |
Engine（统一执行、工具、上下文、流式响应和审计）
```

不再保留 `AIEndpoint`。业务调用方可以直接选择一个 Provider 和其中的模型；未显式选择时，Engine 根据当前 Scope 和执行场景的默认标签解析 Provider，并负责校验标签对应的能力要求和执行预算。

`Provider` 的中文名为**渠道**，`Engine` 的中文名为**引擎**。Provider 下的单个模型没有独立资源 ID，不维护 `id`、`display_name` 或 `version` 属性；模型的唯一标识就是发送给上游服务的 `name`。

## 2. 目标与边界

### 2.1 目标

- 前端 AI 诊断可以按“渠道 -> 模型”直接选择模型。
- 默认、诊断、巡检和工作流是 Scope 级 Provider 默认标签，不是模型或 Provider 的用途许可。
- 所有模型调用、上下文加载、Connector/MCP 工具调用和 Skill/Agent 执行均经过 Engine。
- Engine 固定本次执行的 Provider 和模型，避免执行过程中出现不可解释的模型漂移。
- 支持同步结果、流式响应、取消、超时、预算、断线续读和完整审计。
- 模型能力显式声明，并在执行前校验，而不是依赖上游错误后才发现能力不足。

### 2.2 非目标

- 第一版不把每个模型建成独立 Resource。
- 第一版不做跨 Provider 的自动模型聚合和隐式路由。
- 第一版不允许业务绕过 Engine 直接访问 Provider 地址或凭据。
- 第一版不把任意 Provider 请求参数原样透传给上游。

### 2.3 Engine 强制执行能力

以下能力是 Engine 的必选契约，而不是某个诊断页面或特定模型的可选增强。任何
新的业务适配器（对话、诊断、巡检或工作流）都必须复用同一套语义；适配器不得把
执行降级为“单次模型请求 -> 单次工具调用 -> 最终回答”。

1. **ReAct（Reasoning and Acting）。** 每轮执行按
   `Reasoning summary -> Action -> Observation` 交替推进。Reasoning summary 是
   面向用户的、脱敏且限长的阶段摘要；Action 是经过授权和策略检查的工具调用；
   Observation 是工具返回的结果、错误、超时或环境事实。只有在 Observation 完成
   后才能开始依赖该结果的下一轮推理。
2. **智能体循环（Agentic Loop / Multi-turn Tool-Use Loop）。** Runtime 必须持续
   驱动模型回合和工具回合，直到模型给出无待执行工具的最终回答，或触发明确终止
   信号（`stop`、取消、超时、预算耗尽或受控错误）。不得在第一轮工具返回后强制
   结束，也不得在没有终止信号时静默截断。
3. **流式阶段性输出（Progress Streaming）。** 在模型回合开始、阶段摘要、工具
   请求、工具开始、工具完成/失败、Observation 汇总和下一轮恢复等边界，Runtime
   必须按实际发生顺序持久化并通过 SSE 推送事件。耗时工具前后都要有可消费的进度
   反馈，客户端无需等待最终回答即可看到执行过程。
4. **动态规划与自我纠错（Dynamic Planning & Self-Correction）。** 每个工具
   Observation 都必须进入下一轮模型输入。模型可根据错误、空结果、部分结果、权限
   拒绝、超时或环境变化改换工具、修正参数、缩小范围、重试或说明无法完成；Runtime
   不得吞掉错误、伪造结果或无条件沿用旧计划。
5. **长程/多轮任务执行（Long-horizon Execution）。** Runtime 必须支持数十乃至
   上百次连续的“推理-行动-反馈”步骤，并以 `MaxIterations`、`MaxToolCalls`、
   Token、输出大小、总耗时和取消信号实施硬上限。达到任一上限时要发出带原因的预算
   事件和终态，且不得再发起新的工具副作用。
6. **环境反馈驱动推理（Environment-driven Reasoning）。** 代码运行、编译器和
   测试输出、Git 状态、容器/集群状态、实例指标以及 Connector/MCP 返回值都是后续
   决策的主要输入。静态 Prompt 只规定角色、目标和边界；最新环境 Observation 优先
   于过时的 Prompt 假设。所有环境事实必须可追溯到对应事件和工具审计记录。

7. **专家按需委派（On-demand Investigation）。** 技能加载、工具调用、知识检索、目标管理、证据采集和专家按需委派是同一层级的 Engine 原生能力。业务适配器可以授权使用，不能自行执行子智能体或维护第二套调度机制。

上述能力必须在同步和流式执行中保持一致。`Request.Stream=false` 只改变传输方式，
不改变循环、终止、纠错、预算或审计语义。

## 3. 核心概念

### 3.1 Provider

Provider 是一个可连接的模型服务配置，包含服务地址、协议、独立领域对象自身的连接密文、服务级限制和模型目录。Provider 本身不生成回答，具体回答由其目录中的某个模型完成。

### 3.2 Model

Model 是 Provider 配置中的一个目录条目，不是独立资源。`name` 是上游 API 使用的模型名称，也是该 Provider 内的唯一键。

### 3.3 Engine

Engine 是唯一的业务调用入口，负责：

- 解析 Scope、用途、Provider 和模型；
- 组装 Prompt、Skill、Agent、知识和上下文；
- 执行推理循环和 Tool Calling；
- 输出同步结果或 SSE 事件；
- 管理超时、取消、预算和失败策略；
- 持久化执行事件和 Tool Call 审计。

### 3.4 执行运行时与场景适配器

Engine 内部只有一个通用 Agent 执行运行时，负责模型调用、推理循环、上下文工具、预算、取消、流式事件和输出契约。业务场景通过适配器把自己的输入转换为 `engine.Request`：

```text
Diagnosis Adapter     Inspection Adapter     Workflow Adapter
       \                    |                    /
                    Engine Runtime
             (Agent Loop + Tool Gateway + Audit)
                              |
                         Provider + Model
```

Skill 不是执行运行时。Skill 只提供可选的专家指令、工具声明、输入/输出 Schema 和目标资源约束；`SkillService.ResolvePlan` 将已发布版本解析为只读 `ExecutionPlan`，由 Runtime 注入请求。Skill 不持有模型客户端、Connector、ADK Runner 或执行 Store。未指定 Skill 的诊断、对话和巡检仍直接使用 Expert 或内置指令进入 Engine。这样所有场景共享同一套模型固定、推理循环、Tool Calling、预算、取消、流式事件和审计行为，不会因为是否使用 Skill 产生两套执行语义。

代码分层约束：

- `backend/engine` 持有唯一的通用 `AgentRunner` 和 `Runtime`；它不依赖 Skill、Diagnosis 或具体 Connector。
- `backend/skill` 只实现独立 Skill/版本解析，并输出 `engine.ExecutionPlan`；不得依赖模型、Connector、执行 Store，也不得定义 Runner 或执行入口。
- `backend/diagnosis` 只负责会话、诊断轮次、Evidence 和报告，并直接依赖 `engine.Engine`。
- `backend/inspection` 和 `backend/engine/workflow_service.go` 同样通过 `engine.Engine` 执行 Agent，不直接访问模型客户端。巡检任务可以选择单个专家或一个专家组。未选择时使用内置巡检解释契约，不再把 Skill 作为必选执行依赖。

当前实现由 `engine.Runtime` 统一管理生命周期、上下文、取消和计划解析：无 Skill 的请求直接进入 Agent Runner；带 `skill_id` 或 `skill_version_id` 的请求先经 `PlanResolver` 注入执行计划，然后仍进入同一个 Runner。Diagnosis、Inspection 和 Workflow 都直接使用该路径；巡检未配置 Expert 时使用内置契约。不存在 Skill Runner 回退路径或第二套 Agent Loop。

#### 共用执行规则

诊断、巡检和委派任务共用以下规则。

- `CapabilityResolver` 校验技能、专家及专家组的对象和发布版本。指定版本必须精确匹配，组成员必须有明确的专家版本。诊断在执行每个问题时解析当前发布版本，巡检使用冻结的版本，刷新由任务管理入口发起。
- `Result.AssessEvidence` 按证据编号去重，分开统计资源和知识。资源核实要求有持久化编号、成功状态和完整结果。只加载目标上下文、查询知识、工具失败或结果截断均不能完成核实。诊断可纳入动态发现的目标，巡检限定本次获准的候选，委派限定任务子集。同一目标的有效证据来自多个执行时，汇总归入主执行，原证据保留各自来源。
- Engine 发布工具与知识事件时统一调用编号，清理展示目的中的敏感信息。模型提供的 `_purpose` 只用于展示，调用前剥离。巡检调试通过 `ProgressPayload.Project` 投影事件，诊断继续使用实时流和会话事件。单个工具失败不会终止整个执行。
- `Result.Interruption` 统一中断分类。允许保留的部分输出在独立的三秒期限内复核证据访问权。失权、事件落库失败、证据落库失败或排队超时均禁止恢复本次正文。诊断仅保留公开片段，巡检仅从具备有效候选证据的主模型草稿中提取报告内容。

#### 租约接管计量

业务层持有租约行锁时，`RecoverAttempt` 按用途、作用域、执行人和物理执行编号读取上次尝试，向仍在运行的旧执行请求取消。只统计主执行与当次委派，不计诊断因果链和父执行转发的进度。每个模型回合取重试等待快照和完成事件的最大用量，各回合之和再与本执行终态累计量取较大值。工具和知识调用取计费序号或终态计数的最大值，目标管理操作独立计数。任一来源含估算值时保留估算标识。

诊断根据同一问题的历史尝试重新计算剩余预算。巡检在接管事务内一次写入过期尝试并累加到运行。两者通过 `Budget.Remaining` 扣减工具调用数与 Token，不改变每次尝试的超时。接管时没有落库的用量无法准确恢复。

#### 原生专家委派

`Request.Investigation` 是仅供服务端设置的策略。Runtime 先解析授权版本和目标登记表，再按策略提供内部工具 `investigate` 和成员目录 `investigation_experts`。模型根据简单任务、独立分支和成员职责决定是否使用。每项调查填写目标编号 `targets`、问题 `objective`、理由 `reason`、预期证据 `expected` 和成员引用 `expert`。不向模型提供数据库标识或授权选择权。

| 场景 | 可选调查者 | 每次主执行的上限 | 业务约束 |
| --- | --- | --- | --- |
| 诊断 | 内置调查、所选专家或组内成员 | 默认 8 项，同时 4 项 | 可使用当前轮次新增的授权目标，沿用会话证据存储 |
| 巡检 | 仅冻结组版本的成员 | 4 项，同时 2 项 | 仅冻结候选中仍获授权的目标，按子执行保存证据 |

Engine 按批验证参数、登记编号和权限。子任务复用模型、执行身份、用途、绑定和取消链，通过同一 Runtime 执行。子任务只持有分配的目标子集，无法再次委派。主子共享一次执行准入、回合、工具、Token 与观察结果预算。子任务保留主模型最后一轮和上轮提示词估算量，另留总 Token 上限的四分之一，最多额外留 8192 Token。实际上下文增长仍可能耗尽预算。

子任务返回事实、推断、未核实项和建议。引擎向主任务传递证据引用和目标状态，主模型检查冲突并独立完成最终回答。没有有效证据的子任务不能声明已核实。父执行记录 `investigation.updated` 和 `investigation.progress`，子执行保留独立事件流。单次执行计量只含自身，`Result.Totals()` 提供包含子任务的累计消耗。诊断会话与巡检调试复用相同的任务引用。观测按运行、尝试和子执行编号分组。

### 3.5 统一对话与可选资源上下文

AI 诊断工作台不再根据用户文本把会话拆分为“普通对话”与“诊断模式”，也不维护第二个 Runner 或通用聊天 Agent。每一条消息都由同一个 Engine Runtime 执行；工作台请求使用 `PurposeDiagnosis` 仅用于按当前 Scope 解析该场景的默认 Provider，而不强制模型输出诊断报告。

资源上下文可以由用户显式选择，也可以由用户选中的应用自动带入其当前可使用的运行时和业务资源；用户仍可在会话中取消不需要的资源。未选择资源且未绑定应用时，Engine 直接完成普通问答；存在资源上下文时，只有当前用户具备 `resource:use` 权限且资源处于活动状态的资源才会被解析为受控只读工具。模型根据问题自主决定是否调用工具。应用诊断配置会以有界的 `application_context` 快照描述应用、实例、承载运行时、selector、业务资源依赖和应用上下游关系；该快照不是实时状态，实时事实必须通过工具获取。范围内的团队、项目和应用清单不再整棵树预加载，而由 `diagnosis_scope_teams`、`diagnosis_scope_projects`、`diagnosis_scope_applications` 和 `diagnosis_application_context` 按需查询。后端在会话创建、上下文解析和每次工具调用时都再次执行资源权限校验；共享会话的只读读取还会按目标资源重新校验 `resource:read`，以应对绕过界面、权限在会话期间撤销或历史会话保留资源绑定的情形。

解析出的资源工具实现只绑定到当前 Engine 执行，不写入共享的会话级工具实现注册表；这样同一代码仓库被不同应用以不同目录关联时，并发诊断不会串用目录 binding。代码仓库工具按需创建执行级临时快照：第一次真正读取时才 clone 或物化，之后同一执行复用该快照，并在执行结束时清理。默认读取会固定该快照的 HEAD；应用关联的 `revision` 或 `branch` 会在服务端注入，模型不能把源码读取切换到另一个 revision。

诊断、协同子调查和巡检均允许无引用输出。系统自动保存采集记录，按实际记录检查权限和目标覆盖情况。引用标记可以按需放在对应内容旁边。

### 3.6 Expert

Expert 是独立领域中的可复用专家智能体配置，不是通用 Resource，也不直接保存
Provider 地址或凭据。它包含版本、专家指令、适用资源类型、所需模型能力、工具白名单
以及可选的输入/输出 JSON Schema，并使用独立的 `expert:read` 与 `expert:use` 权限。

一次执行可以选择只使用 Skill、只使用 Expert，或同时使用 Skill 和 Expert。
组合执行时，Expert 指令作为专家约束放在 Skill 指令之前，二者都必须满足输入和
输出契约；Expert 的工具白名单是最终限制，模型能力要求与执行场景要求取并集。
只使用 Expert 时，Engine 使用其指令和契约创建临时执行，不伪造 Skill 版本记录，
但仍经过统一的模型解析、上下文工具策略、生命周期事件和审计链路。

Expert 的创建、更新、启用和停用使用独立 Expert API，
但复用平台统一的 Scope、RBAC 和审计机制；执行请求只传递
`expert_id`，不会把提示词或工具白名单直接从客户端注入运行时。

Expert 的契约快照通过以下版本 API 管理：

- `POST/GET /api/v1/experts/{profileID}/versions`：创建或查询版本；
- `POST /api/v1/experts/{profileID}/versions/{versionID}/publish`：发布版本；
- `POST /api/v1/experts/{profileID}/versions/{versionID}/disable`：停用版本。

执行时只使用 Expert 的已发布版本；没有已发布版本即拒绝执行。版本发布后不可修改，新的变更必须创建新版本。

#### 专家组

专家组是带有自身指令、范围约束和固定成员版本的复合专家。它在一次执行开始时解析为已发布的组版本及其成员 Expert 版本；成员职责用于指导调查和汇总，不形成旧的管理者/执行者委派层级，也不会自动授予成员未声明的工具或资源权限。组和成员均继续受到 Scope、RBAC、对象绑定、工具策略和执行预算约束。

平台不引入专家图、递归委派或另一套工作流运行时。需要多专业视角时，由用户显式选择专家组，Engine 在统一的执行、事件和审计链路中使用其冻结版本。

## 4. Provider 数据模型

### 4.1 Provider 配置

Provider 作为独立领域对象保存在 `providers` 表中。连接密文保存在 Provider 的加密字段中，API 响应不得返回密钥明文；Provider 不登记到通用 Resource 目录。

```json
{
  "provider_type": "openai_compatible",
  "protocol": "chat_completions",
  "base_url": "https://api.example.com/v1",
  "timeout_seconds": 60,
  "max_concurrency": 8,
  "rate_limit_per_minute": 600,
  "default_model": "deepseek-chat",
  "models": [
    {
      "name": "deepseek-chat",
      "context_window_tokens": 128000,
      "max_output_tokens": 128000,
      "temperature": 0.7,
      "temperature_mutable": true,
      "tags": [
        "text",
        "tool_calling",
        "structured_output",
        "stream"
      ],
      "status": "active"
    }
  ]
}
```

### 4.2 Provider 属性

| 属性 | 必填 | 说明 |
|---|---:|---|
| `provider_type` | 是 | 服务商类型，如 `openai`、`anthropic`、`gemini`、`openai_compatible` |
| `protocol` | 是 | 请求协议适配器。目前支持 `chat_completions`（OpenAI 与 OpenAI 兼容渠道）和 `anthropic_messages`（仅 Anthropic 渠道）；服务端会校验渠道类型与协议组合。 |
| `base_url` | 是 | 服务地址；禁止由业务请求覆盖 |
| `timeout_seconds` | 否 | Provider 默认请求超时 |
| `max_concurrency` | 否 | Provider 级并发上限 |
| `rate_limit_per_minute` | 否 | Provider 级速率限制 |
| `default_model` | 否 | Provider 默认模型，必须存在于 `models[]` 且 status 为 `active` |
| `models` | 是 | 模型目录，至少一个条目 |

Provider 本身不保存诊断、巡检或工作流标签。标签属于 Scope 与 Provider 的绑定关系，表示某个场景下的默认选择；同一个 Provider 可以在同一个 Scope 同时拥有多个场景标签。

### 4.3 Model 属性

模型条目只使用以下属性，不增加 `id`、`display_name` 和 `version`：

| 属性 | 必填 | 说明 |
|---|---:|---|
| `name` | 是 | 上游实际模型名称，Provider 内唯一 |
| `context_window_tokens` | 是 | 输入上下文和输出预算可使用的总窗口 |
| `max_output_tokens` | 否 | 模型允许的最大输出 Token；未填写时默认 `128000`，仍受 Provider 实际模型能力和上下文窗口约束 |
| `temperature` | 否 | 模型默认温度，建议范围 0-2 |
| `temperature_mutable` | 否 | 是否允许执行请求覆盖温度 |
| `tags` | 是 | 模型能力集合 |
| `status` | 是 | `active` 或 `disabled`；只有 active 模型可被新执行选择 |
| `priority` | 否 | 仅在显式开启故障切换或候选排序时使用 |

模型能力使用可扩展集合，而不是为每项能力增加数据库列：

```json
[
  "text",
  "vision",
  "audio_input",
  "audio_output",
  "tool_calling",
  "structured_output",
  "stream",
  "deep_thinking",
  "long_context"
]
```

第一版公共能力定义如下：

| 能力 | 含义 |
|---|---|
| `text` | 文本输入和文本输出 |
| `vision` | 图片输入 |
| `audio_input` | 音频输入 |
| `audio_output` | 音频输出 |
| `tool_calling` | 函数或工具调用 |
| `structured_output` | JSON 或 JSON Schema 结构化输出 |
| `stream` | 流式输出 |
| `deep_thinking` | 深度思考或推理模式 |
| `long_context` | 超长上下文支持 |

### 4.4 参数归属原则

| 参数 | 归属 | 原因 |
|---|---|---|
| 服务地址、协议、连接密文 | Provider | 同一资源连接使用 |
| Provider 并发、限流和请求超时 | Provider | 账号或服务地址级限制 |
| 模型名称 | Model | 上游模型唯一标识 |
| 上下文窗口 | Model | 不同模型通常不同 |
| 最大输出长度 | Model | 不同模型限制不同 |
| 默认温度 | Model | 不同模型的推荐值不同 |
| 支持文本、视觉、音频、工具、流式和深度思考 | Model | 能力属于具体模型 |
| 当前执行温度、输出预算 | Engine Request | 运行时参数，受模型和权限约束 |

## 5. Scope 场景默认标签

Provider 的 `default_model` 和模型能力保存在 Provider；`default`、`diagnosis`、`inspection`、`workflow` purpose 保存在 Scope 与 Provider 的绑定关系中（数据库列名为 `tag`）。Purpose 表示该场景的默认 Provider，不表示模型用途许可。

默认 Provider 按级别逐级回退：先检查当前级别的具体标签，再检查当前级别的 `default` 标签；当前级别两者都没有时，才检查上级级别的具体标签和 `default` 标签。

建议新增表：

```sql
CREATE TABLE scope_provider_bindings (
    scope_id uuid NOT NULL REFERENCES scopes(id),
    provider_id uuid NOT NULL REFERENCES providers(id),
    tag text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (scope_id, tag, provider_id),
    CHECK (tag IN ('default', 'diagnosis', 'inspection', 'workflow'))
);
```

每个 Scope 的每个标签最多只能出现在一个 Provider 上。数据库使用唯一索引保证约束：

```sql
CREATE UNIQUE INDEX scope_provider_one_tagged_provider
    ON scope_provider_bindings(scope_id, tag);
```

同一个 Provider 可以拥有多个标签，例如：

```text
项目 A / Provider X: default, diagnosis
项目 A / Provider Y: inspection
项目 A / Provider Z: workflow
```

标签能力要求由 Engine 固定定义：

| 标签 | 默认模型必须具备的能力 |
|---|---|
| `default` | `text` |
| `diagnosis` | `text`、`tool_calling`、`stream` |
| `inspection` | `text`、`tool_calling` |
| `workflow` | `text`、`tool_calling`、`structured_output` |

管理员添加或修改标签时，后端读取 Provider 的 `default_model`，确认该模型存在、状态为 `active` 并满足标签能力要求；不满足时拒绝保存并返回缺失能力列表。Provider 修改 `default_model` 或模型标签时，也必须重新校验已有标签，不能让绑定进入失效状态。

解析顺序：

```text
请求显式 Provider
  -> 当前 Scope 对应场景标签的 Provider
  -> 父级 Scope 对应场景标签的 Provider
  -> 平台级对应场景标签的 Provider
```

显式 Provider 必须满足：

- 当前 Actor 对该 Provider 具有 `provider:use`；
- Provider 的 `status` 为 `active`；
- 目标模型存在、`status` 为 `active` 且 `tags` 满足当前执行的能力要求。

## 6. Engine 请求契约

```go
type Request struct {
    ExecutionID          string
    ActorID              string
    ScopeID              string
    Purpose                Purpose
    ProviderID string
    ModelName            string
    ModelOverride        string
    Task                 string
    Messages             []Message
    Context              ContextRequest
    SkillID      string
    AgentID              string
    KnowledgeBaseID      string
    WorkflowID           string
    Parameters           GenerationParameters
    Budget               Budget
    Stream               bool
}

type GenerationParameters struct {
    Temperature      *float64
    MaxOutputTokens  *int
    ReasoningEffort  string
}
```

`Purpose` 表示本次执行场景（`default`、`diagnosis`、`inspection` 或 `workflow`），用于选择 Scope 默认 Provider 和确定能力要求。`ProviderID` 可以为空；为空时按“当前级别具体 purpose -> 当前级别 `default` -> 上级级别具体 purpose -> 上级级别 `default`”解析，不为空时只使用指定 Provider，不要求该 Provider 拥有当前场景 purpose。资源中的 `credential_purpose` 表示该资源密文用途说明，两者语义不同。

`ModelName` 是用户明确选择的模型；为空时按以下顺序解析：

```text
请求中的 ModelName
  -> Provider.default_model
  -> Provider.models[] 中唯一 `status=active` 模型
```

如果 `ModelOverride` 由受控内部流程传入，仍然必须经过同样的模型存在性和能力校验。模型一旦固定，本次执行不得因为普通错误或流式中断而静默切换。

## 7. 模型参数和能力校验

Engine 在调用模型前生成一份不可变的选择快照：

```json
{
  "provider_id": "provider-id",
  "provider_type": "openai_compatible",
  "protocol": "chat_completions",
  "model_name": "deepseek-chat",
  "context_window_tokens": 128000,
  "temperature": 0.7,
  "capabilities": ["text", "tool_calling", "stream"],
  "selection_reason": "scope_default_diagnosis"
}
```

校验规则：

1. 请求温度为空时使用模型默认温度；请求温度不为空时必须满足 `temperature_mutable` 和合法范围。
2. 请求输出预算不能超过模型 `max_output_tokens`，也不能使输入和输出总量超过 `context_window_tokens`。
3. 需要工具时模型必须声明 `tool_calling`。
4. 需要 SSE 时模型必须声明 `stream`。
5. 需要图片或音频时分别要求对应多媒体能力。
6. 显式要求模型原生结构化输出时检查 `structured_output`。巡检通过提示词指定 JSON Schema，由引擎校验最终报告。
7. 深度思考请求必须要求 `deep_thinking`，并由协议适配器决定实际的 `reasoning_effort` 参数。

能力不足属于确定性配置错误，不触发 Provider 或模型自动切换。

## 8. 执行生命周期

```text
接收 Request
  -> 校验 Actor、Scope、Purpose 和 Provider 使用权限
  -> 解析 Provider 和 Model
  -> 固定选择快照
  -> 解析上下文资源
  -> 注册 Connector、MCP、Skill、知识库和工作流工具
  -> 编排 Prompt
  -> 执行 Agent Loop
       -> 模型响应
       -> 工具调用策略检查
       -> 执行工具并记录审计
       -> 将工具结果回传模型
       -> 直到完成、取消、超时或预算耗尽
  -> 返回结果或 SSE 事件
  -> 持久化完成/失败/取消事件
```

生命周期事件至少包括：

```text
execution.started
execution.plan.resolved (可选)
expert.resolved (可选)
context.loaded (有上下文时)
model.started
assistant.delta
assistant.progress
tool.requested
tool.started
tool.completed
tool.failed
model.resumed
assistant.completed
execution.completed
execution.failed
execution.cancelled
```

每个事件包含 `execution_id`、单调递增 `sequence`、事件时间、状态和脱敏 Payload。诊断会话的每一轮 `diagnosis_run` 使用独立的 `execution_id`，不能在追问时复用会话级 ID；取消请求写入执行元数据，执行进程据此停止本地运行，支持多进程部署。

#### 执行 ID 与取消状态边界

- `diagnosis_session.id` 只表示会话归属和上下文，不是 Engine 执行 ID。每条发起执行的
  `diagnosis_run` 都必须生成独立且不可复用的 `execution_id`；追问、因果链和受控调查
  子任务也必须使用各自的执行 ID。所有事件、工具调用和取消请求都按执行 ID 关联。
- 取消是执行级操作。取消接口先在持久化执行元数据中写入取消请求，运行该执行的进程
  再观察该状态并取消本地 Context；因此多进程部署中请求可以由任意实例接收。会话级
  固定取消标记、通过会话快照传播取消状态，或用上一次执行的取消状态影响下一轮执行，
  都不属于受支持的实现。
- 执行结束后保留事件、终态和取消原因用于审计与断线续读；清理运行时内存中的活动执行
  不得删除或复用已持久化的执行状态。新的诊断轮次必须从新的执行元数据开始。

### 8.1 Agentic Loop 与 ReAct 执行契约

Engine 的 AgentRunner 必须以可持续推进的 **Agentic Loop（多轮 Tool-Use Loop）** 为基本执行模型，而不是把一次模型请求和一次工具调用拼接成固定流程。每一轮都必须遵循以下状态转换：

```text
Reasoning summary（阶段性分析摘要）
  -> Action（选择一个或多个已授权工具及参数）
  -> Observation（接收工具结果、错误或超时）
  -> 重新评估目标与上下文
  -> 下一轮 Reasoning / Action
  -> 明确完成信号后 Final Answer
```

运行时要求：

1. **交替循环。** 模型每次产生工具调用后，Engine 必须先完成工具策略校验和执行，再把脱敏的工具结果作为下一轮模型输入；在收到工具结果之前不得生成最终完成状态。一次模型响应包含多个彼此独立的工具调用时，可以并行执行，不要求在每个工具之间插入额外模型回合；但每个调用都必须有独立的开始、完成或失败事件，并在该批调用全部返回后以一个批次级 Observation 边界进入下一轮模型决策。
2. **明确终止。** 循环只能在模型返回无待执行工具的最终回答、达到取消/超时/预算上限，或触发受控错误时结束。`execution.completed` 只能在最终回答已经产生并持久化之后发送。
3. **动态规划与纠错。** 工具错误、部分结果、空结果、权限拒绝、超时和环境状态变化都必须作为 Observation 回传模型。模型可以据此更换工具、修正参数、缩小范围、重试或明确告知无法完成；运行时不得把失败结果静默吞掉，也不得无条件沿用原计划。
4. **环境反馈优先。** 代码运行结果、编译器/测试输出、Git 状态、容器或集群状态、Connector/MCP 返回值等外部环境事实，是后续推理的主要输入。静态 Prompt 只定义角色、边界和目标，不得替代最新环境观察。Context Resolver 在资源解析阶段得到的初始快照会以脱敏、限长的 `environment_facts` 字段注入首轮输入；后续事实必须以工具 Observation 为准。
5. **长程任务。** 循环必须支持数十乃至上百次连续的“分析-行动-观察”步骤。`MaxIterations`、`MaxToolCalls`、Token、输出大小、超时和取消是硬上限；达到上限时发送可解释的预算事件和终态，不得悄悄截断或继续调用工具。
6. **可恢复性。** 每个阶段和工具步骤都要持久化事件，客户端可用事件游标续读；断线重连不得重复展示事件，也不得在没有幂等保护时重复产生工具副作用。

这里的 Reasoning summary 是面向用户的、经过脱敏和长度限制的阶段性进展（例如“正在确认可用工具”“已获得容器清单，继续查询目标容器日志”），不是模型的私有 Chain-of-Thought。Engine 不得要求或展示隐藏思维链、逐 token 的内部推理或敏感 Prompt；模型未提供安全可展示摘要时，运行时应发送稳定的阶段状态文本。

### 8.2 阶段性流式输出

当 `Request.Stream=true` 时，Engine 必须在循环过程中实时发出可消费的中间事件，而不是等所有工具完成后一次性返回。事件至少覆盖：

| 阶段 | 事件 | Payload 最低要求 |
|---|---|---|
| 执行启动 | `execution.started` | profile、执行时间 |
| 执行计划 | `execution.plan.resolved`（可选） | 计划资源、版本、工具数量 |
| Expert 配置 | `expert.resolved`（可选） | 配置对象、版本、能力和工具数量 |
| 上下文加载 | `context.loaded`（有上下文时） | 资源、工具和事实数量 |
| 阶段变更 | `phase.changed` | `phase`、可选 `detail`、`elapsed_ms` |
| 模型回合开始 | `model.started` | iteration、目标摘要、`elapsed_ms` |
| 阶段性文本 | `assistant.delta` / `assistant.progress` | 脱敏文本、iteration、`kind`、动作计数 |
| 工具决策 | `tool.requested` | 工具名、资源、脱敏参数、iteration、动作计数 |
| 工具执行 | `tool.started` | 工具名、资源、调用序号、`started_at`、动作计数 |
| 环境观察 | `tool.completed` / `tool.failed` | 状态、脱敏结果或错误、`duration_ms`、`elapsed_ms`、动作计数 |
| 上下文治理 | `context.compacted` | 被裁掉的消息和 Observation 数量、脱敏摘要与 `observation_id`、`duration_ms` |
| 回合继续 | `model.resumed` | iteration、观察摘要、`elapsed_ms`；并行批次包含全部工具结果 |
| 最终回答 | `assistant.completed` | 最终文本 |
| 执行终止 | `execution.completed` / `execution.failed` / `execution.cancelled` | 终态、错误/预算原因 |

事件必须按实际发生顺序写入持久化 Store 并通过 SSE 推送。前端应按 `sequence` 将阶段文本、工具决策、工具结果和下一轮分析合并为一条时间线；不得把工具记录统一移动到最终回答之后，也不得用轮询快照覆盖已经收到的更新事件。耗时工具开始前应先推送进度，完成或失败后应立即推送观察摘要，然后才允许进入下一轮模型请求。

最终回答的唯一完成信号是 `assistant.completed`。该事件只在最终输出完成校验后发出，并且每次执行最多发出一次。普通 Provider 的流式 token 在工具调用被确认前可能仍属于工具决策说明，因此客户端不得根据首个增量文本、模型回合切换或其他阶段事件推断最终回答。需要折叠执行过程的客户端应等待该完成事件；需要逐字显示的客户端仍应继续消费 `assistant.delta`。

阶段事件中涉及动作进度时，统一使用以下字段（字段缺省时按事件类型推导）：

| 字段 | 类型 | 语义 |
|---|---|---|
| `action_index` | integer | 当前动作在本次执行中的 1-based 序号 |
| `action_count` | integer | 已请求或已完成的动作总数，包含并行批次中的每个工具调用 |
| `remaining_actions` | integer/null | 运行时已知、尚未结束的动作数；未知时为 `null`，不得伪造精确值 |
| `duration_ms` | integer | 当前模型回合或工具调用的耗时；仅在完成/失败后稳定 |
| `elapsed_ms` | integer | 从 `execution.started` 到当前事件的单调耗时 |
| `iteration` | integer | 当前模型回合序号，从 1 开始 |
| `kind` | string | `analysis`、`tool_decision`、`observation` 或 `budget`；最终回答使用 `assistant.completed` 事件表示 |

`action_count` 和 `remaining_actions` 必须以服务端事件为准，前端不得通过本地轮询猜测。并行工具调用时，所有 `tool.requested`/`tool.started`/`tool.completed` 事件共享同一个 `iteration`，但每个调用拥有独立的 `action_index`、调用序号和耗时；只有该批次全部结束后，才能发送带汇总 Observation 的 `model.resumed`。

### 8.3 诊断页面验收契约

诊断页面订阅 `model.started`、`assistant.progress`、`assistant.delta`、`tool.*` 和 `model.resumed` 事件，并在同一条“实时执行过程”时间线上按事件 ID 展示。模型回合开始、工具决策、工具执行、Observation 和下一轮分析必须能够在页面上逐步出现；连续或同一并行批次的工具调用默认聚合为一个可折叠批次，收起时只显示最新动作、批次数量、状态和耗时，展开批次后再逐个展开单个动作的脱敏入参和出参，避免大量相同工具调用平铺占用回答区域。工具明细不得等最终回答持久化后才首次出现。页面刷新快照时须合并本地已收到的 SSE 事件，只有确认终态或新的助手消息已经持久化后才能清理实时占位内容。主动取消以 `execution.cancelled` 和 `diagnosis.cancelled` 结束，超时和其他失败以 `execution.failed` 和 `diagnosis.failed` 结束；成功则在报告持久化后发送 `report.ready`。

主动停止、引导新问题、模型连接中断或执行超时时，已生成的公开正文以一条 `partial: true` 的助手消息保存，中断原因单独展示。优先使用引擎返回的正文。若缺少正文，只从当前运行、当前尝试的 `assistant.delta` 按事件顺序恢复，模型回合之间保留段落分隔，合并后再次脱敏。标记为工具决策的回合只有在 `in_answer: true` 时才纳入正文。证据访问复核失败时清除草稿，事件或证据写入失败时不从增量恢复。无公开文字时不创建空消息。中断不生成成功报告，页面重连或刷新后以持久化消息替换实时草稿。

### 8.4 诊断进度叙事与前端展示契约

引擎统一提供面向用户的回答风格指引。语气自然、专业，先回应用户的问题。简单回答保持简短，较长内容按需使用小标题、列表、表格和加粗，图标或 emoji 仅辅助表达状态和重点。任务和技能可指定具体格式。请求或专家指定输出 Schema 时，引擎仅注入 JSON 格式约束，省略通用排版建议。

交互式诊断允许连续调用工具。工具事件提供可折叠的调用明细、用途、执行状态和耗时，`model.resumed` 记录整批工具返回情况。模型给出公开说明时，`assistant.progress` 可补充阶段目标和决策依据。以下示例展示模型主动说明排查方向和发现时的效果。

```text
我先看看数据库里有没有耗时特别长的查询。

postgresql_e9483c86__getCurrentActiveQueries 已完成 982ms · 还有 4 个动作 · 总耗时 1.02s

这段时间没查到慢查询。请求也可能在等连接，我再看看连接占用和锁等待。

postgresql_e9483c86__pg_core_connection_saturation 已完成 1.6s · 还有 5 个动作 · 总耗时 2.73s

数据库连接只用了 18%，采样时也没有锁等待。我接下来会对照超时日志，看看应用侧的连接池有没有排队。
```

对应的部分事件如下。

```text
assistant.progress  {kind:"tool_decision", text:"我先看看数据库里有没有耗时特别长的查询。", iteration:1,
                     action_count:0, remaining_actions:6, elapsed_ms:120}
tool.requested      {tool:"postgresql…getCurrentActiveQueries", action_index:1,
                     action_count:1, remaining_actions:6, iteration:1}
tool.started        {tool:"postgresql…getCurrentActiveQueries", action_index:1,
                     action_count:1, remaining_actions:6, iteration:1}
tool.completed      {tool:"postgresql…getCurrentActiveQueries", duration_ms:982,
                     elapsed_ms:1102, action_index:1, action_count:1,
                     remaining_actions:4, iteration:1}
model.resumed       {iteration:1, kind:"observation", observations:[…],
                     action_count:1, remaining_actions:4, elapsed_ms:1110}
assistant.progress  {kind:"tool_decision", text:"这段时间没查到慢查询。请求也可能在等连接，我再看看连接占用和锁等待。",
                     iteration:2, action_count:1, remaining_actions:5, elapsed_ms:1180}
```

文本约束：

- 可以展示阶段摘要、工具用途、环境观察摘要、耗时和动作计数，但不得展示隐藏 Chain-of-Thought、逐 token 推理、系统 Prompt、凭据或未脱敏工具参数/结果。
- 复杂排障可在开始时简述方向。后续仅在有新发现、排除重要原因、改变方向或遇到影响结论的具体限制时，简述可验证的依据和影响。最后一轮直接回答。
- 模型只发出工具调用时，交互式诊断不生成 `tool_decision` 进度文本。无论上批调用成功、部分失败或全部失败，均保留工具事件和 `model.resumed`。已进入正文的说明通过 `in_answer` 标记去重。
- `总耗时` 使用 `elapsed_ms`，`已完成` 使用当前工具的 `duration_ms`；两者不能互换。
- `还有 N 个动作` 仅在运行时确实知道 N 时展示；否则显示“后续动作待评估”，避免把动态规划误报成预先固定的计划。
- 工具失败时标明失败状态，在可折叠明细中保留脱敏后的错误分类和 Observation。若失败限制了结论，回答中应明确说明无法核验的内容。

## 9. 上下文、Tool Calling、Skill 和 Agent

### 9.1 长程执行上下文治理

长程诊断不能把所有历史消息和原始工具输出无限累积到下一次请求。Engine 对每次模型请求执行以下治理策略：

1. **上下文窗口感知。** Provider Model 的 `context_window_tokens` 和 `max_output_tokens` 会随模型解析结果传入运行时；`BeforeModelCallback` 在每轮调用前按序列化请求大小估算输入 Token，动态压缩上下文并计算本轮可用输出上限。
2. **滑动窗口与历史压缩。** 保留系统约束、初始任务和最近的完整回合；较早普通文本和工具响应被替换为压缩标记。模型调用与函数响应按成对消息保留，避免裁剪出非法的 Tool Calling 历史。每次实际裁掉历史时，Engine 发送 `context.compacted`，让诊断过程显示“压缩执行上下文”及裁掉的消息/Observation 数量。
3. **Observation 压缩。** 工具结果先递归脱敏，再限制文本字段和整体字节数；错误、状态、统计等结构化字段优先保留，超大日志不会原样复制到每一轮 Prompt。
4. **带引用的观察摘要。** 裁剪较早回合时保留工具名、采集状态、脱敏摘要、证据 ID 和 `observation_id`。摘要标注来源并可通过 `read_observation` 回查。事实、推断、待核实项与建议写入最终报告，引用在报告提交前由 Engine 校验。
5. **Observation 按需回读。** 完整脱敏结果保存在执行级 Observation Store；模型只收到 `observation_id` 与摘要。具备长上下文窗口的模型可通过受控 `read_observation(observation_id, offset, limit)` 分页读取精确内容，读取动作同样计入工具预算和审计事件。
6. **分层预算。** `MaxOutputTokens` 是单轮输出上限，`context_window_tokens` 是 Provider 输入/输出总窗口，`MaxTokens` 是执行累计 Token 上限；`MaxIterations`、`MaxToolCalls`、`MaxOutputBytes` 和 `Timeout` 分别约束回合、工具、最终文本和总耗时。任一硬上限触发时发送带原因的终态事件。

这些限制用于保护 Provider 上下文容量、避免单次异常日志耗尽预算、控制成本并保证 SSE 事件和审计记录可持续写入；它们不会把长程任务降级成单轮执行，因为历史压缩与 Observation 回读为后续推理保留了可追溯路径。

诊断和巡检统一调用 `Runtime.Execute`。ADK Go v2.9.2 的 `llmagent.Toolsets` 按模型步骤刷新声明。Engine 用 `tool.FilterToolset` 保留当前授权目标的原生函数和 Schema，用 `platform.WithTaskRunner` 限制同轮工具并发。目标切换在同一 Agent Flow 内发生。诊断和巡检由业务层冻结目标，使用相同的有界分批调度，每批在同一个执行入口下分析。平台根据持久化的目标与证据记录计算覆盖，模型撰写结论。

Engine 对数据库、容器或 MCP Server 的运维查询通过 Context Resolver 和 Tool Gateway 执行。

当一次执行选择了多个资源，而这些资源暴露了同名工具时，Context Resolver 保留每个资源自己的工具实现；AgentRunner 只在模型声明侧为冲突名称生成稳定的资源限定别名（例如 `query_logs__resource_2`）。网关、审计记录、Observation 和前端时间线继续使用规范工具名及 `resource_id`，因此别名不会改变权限边界或隐藏实际调用目标。

- PostgreSQL、Redis、Kafka、Kubernetes、Prometheus、Loki 等 Connector 提供受限工具；
- 远程 MCP Server 先发现工具，再通过 MCP Service 调用；
- 工具执行前校验 Actor、Scope、资源 `provider:use`、工具白名单和策略；
- 工具执行受并发、超时和响应大小预算约束；
- Connector/MCP 返回内容被视为不可信数据，不能改变系统权限或 Prompt 规则；
- 指定 Skill 或 Agent 只负责 Prompt 和工具契约，实际模型调用仍由 Engine 完成；
- 知识库检索和工作流节点以受控工具形式接入，不允许绕过审计。

T05 的基础契约已经在 `backend/engine` 建立：`KnowledgeQuery` 强制携带
Scope 和检索词，`KnowledgeRetriever` 返回不可信知识片段及可追溯引用；`Workflow`
以版本化节点和有向边表示，写入或执行前进行节点类型、引用、重试/超时边界和 DAG
无环校验。`WorkflowRun` 使用显式的 pending/running/waiting_approval/succeeded/
failed/cancelled 状态迁移，为后续持久化快照、审批恢复和断点续跑提供状态机边界。

KnowledgeBase 资源的 `form` 独立决定检索路径：`Direct` 由受控的来源适配器检索，`Agent`
由知识检索层调用关联 MCP 的 `knowledge_search` 工具；模型始终只看到 Engine 的统一知识检索工具。
`config.source_type` 选择 `local` 或 `dify` 来源。Local 使用 PostgreSQL/pgvector 索引；Dify
Direct 调用 Dataset Retrieve API。Agent MCP 工具接收 `knowledge_base_id`、`source_type`、`source_id`、
`query`、`top_k` 和 `metadata_filters`，返回 `chunks`（每项含 `document_id`、`title`、`content`、可选
`source_uri` 和 `score`）或等价 `records`。适配层将两者归一化到同一证据契约并校验授权库范围。
知识检索在 Engine 事件中使用 `knowledge.*` 生命周期，和 `tool.*` 运维工具调用分开展示。
结论可选用 `[evidence:ID]` 引用工具证据，或用 `[knowledge:ID]` 引用知识片段。界面从本次执行证据中读取文档标题和来源地址，来源地址缺失时不推造链接。

当前最小管理 API：

```text
POST /api/v1/knowledge-bases/{id}/search
GET  /api/v1/knowledge-bases/{id}/index
POST /api/v1/knowledge-bases/{id}/index
POST /api/v1/workflows/{id}/runs
GET  /api/v1/workflows/{id}/runs
GET  /api/v1/workflow-runs/{id}
GET  /api/v1/workflow-runs/{id}/events
POST /api/v1/workflow-runs/{id}/start
POST /api/v1/workflow-runs/{id}/resume
POST /api/v1/workflow-runs/{id}/cancel
```

KnowledgeBase 和 Workflow 本体使用 Resource API 管理；当前初始化 Schema 位于
`0001_initial.sql`，包含巡检目标状态、Engine 执行证据、知识索引和知识库源元数据。
知识库源哈希、Provider、模型、来源类型和文档数在配置写入时由数据库触发器
更新；查询索引状态仅读取这些元数据，Worker 重建时才加载文档配置。WorkflowRun 保存
工作流版本、执行 ID、当前节点、尝试次数、
输入和状态快照。运行 API 在每次操作前重新读取 Workflow Resource 并检查资源权限，
因此不能通过猜测运行 ID 跨 Scope 访问数据。`WorkflowService` 将 Agent/Skill 节点转换为
统一 `engine.Request`，Tool 节点强制经过 `PolicyGateway`，Retrieval 节点强制经过
`KnowledgeRetriever`。数据库按状态、版本和尝试次数原子领取运行。租约为 30 秒，每 10 秒续约，
过期后可通过 `start` 重新领取。旧执行者不能再写入快照。只有 `resume` 可以恢复审批等待中的运行。
DAG 同时最多执行 8 个已就绪的普通节点。调度器合并脱敏后的输出并保存进度，下游通过 `$ref` 引用上游结果。
遇到审批节点时先等待已启动的节点结束，再进入 `waiting_approval`。节点重试耗尽后取消同批仍在执行的节点。
外部操作成功至写入快照之间发生进程崩溃时，恢复可能重试该操作，带副作用的工具仍需自行保证幂等。
并行节点使用
配置中的 `branches` 声明式分支，每次最多 32 个分支，并传播取消。所有工作流生命周期和
节点状态事件会写入 Engine 事件存储。

知识库索引由 `knowledge_indexes` 保存状态、内容哈希和当前 generation，`knowledge_index_jobs`
以 PostgreSQL 租约队列调度。Worker 按文档和固定 chunk 批次调用已授权 Provider 的 embedding
接口，写入 pgvector、关键词 terms、元数据和原文位置；提交时在单一事务内切换 generation，旧代
只在切换成功后清理。中断任务保留已提交 chunk 游标并有限退避重试。索引 API 只读状态需要
`resource:use`，手动重建需要 `resource:update`。

检索会分别取关键词和向量候选，以 Reciprocal Rank Fusion 合并，再按查询覆盖率、标题命中和短语
命中做确定性轻量重排。该重排是词项特征排序，不是 cross-encoder 语义模型；是否引入更重的重排器
应由代表性标注集的 Recall@K、MRR、延迟与成本对照决定。当前自动评估集用于来源位置和关键词策略
回归，尚不足以证明线上语义质量提升。

节点配置只允许引用 Provider/模型、资源 ID、Skill/Agent ID 或检索参数，禁止注入 Provider
地址、凭据或任意代码。当前工作流仅支持依赖边，不支持条件节点或条件边。

节点输入可通过 `$ref` 显式读取上游节点输出，结构为
`{"$ref":{"node":"fetch","path":["items",0,"name"]}}`。`node` 必须是当前节点的上游依赖；
`path` 可省略（引用完整输出），也可由对象键和数组下标组成。引用在调用节点执行器前解析，
若来源输出、对象键或数组下标不存在，该节点失败并按其有限重试策略处理。节点输出以脱敏值保存在
`state.node_outputs`，该机制保留 DAG 的依赖关系和并行分支语义，不要求工作流退化为顺序任务。

工作流节点配置示例：

```json
{
  "id": "diagnose",
  "type": "agent",
  "name": "诊断摘要",
  "config": {
    "purpose": "diagnosis",
    "expert_id": "profile-resource-id",
    "task": "根据前置节点证据生成诊断摘要",
    "context": {"resource_ids": ["postgres-resource-id"]},
    "stream": false
  }
}
```

`tool` 节点的配置为 `resource_id`、`name` 和可选 `arguments`；`retrieval` 节点的配置
为 `knowledge_base_ids`、`query` 和可选 `top_k`；`parallel` 节点的配置为 `branches` 数组，
每个分支使用同样的节点契约。Agent/Skill 节点执行结果、工具输出和检索引用都会写入
WorkflowRun 的脱敏 `state.node_outputs` 快照。

审批节点不能放在 `parallel` 分支中。审批等待状态需要记录多个并行分支的完成状态，当前
WorkflowRun 只支持单一 `CurrentNodeID`，因此遇到这种配置会在启动任何分支前明确失败。

## 10. 流式响应和断线续读

Engine 提供：

```text
GET  /api/v1/ai-executions/{id}/events
```

执行和取消通过诊断、巡检、工作流各自的业务 API 完成；各业务服务调用同一个 Engine 实例，
并由对应入口建立业务需要的对象读取状态或目标覆盖状态、证据和授权契约。诊断读取状态用于说明实际加载过哪些对象，巡检覆盖状态用于验证冻结目标集合是否逐项执行。通用 Engine HTTP API 只提供执行记录读取。

SSE 使用事件 `id` 作为游标，支持：

- `Last-Event-ID` 请求头；
- `after` 查询参数；
- 断线后从持久化事件表继续读取；
- 已发送事件不重复返回；
- 执行结束后发送完成或失败事件并关闭连接。

停止请求只设置执行取消信号，不删除已产生的事件和审计记录。

## 11. Tool Call 审计

每次工具调用持久化：

```text
execution_id
sequence
provider_id
model_name
resource_id
tool_name
arguments
output
status
error
started_at
completed_at
duration_ms
```

审计表同时保存实际 Provider 和模型，避免在多模型配置下无法判断调用来源。
SSE 在发送终态事件后关闭连接；客户端通过 `Last-Event-ID` 或 `after` 从下一个序号继续读取，
不会重复已发送事件。

入参、出参和错误信息递归脱敏：

- `api_key`、`token`、`password`、`secret`、`authorization` 等字段替换为 `[REDACTED]`；
- 嵌套对象和数组继续递归处理；
- 明文凭据不进入事件、日志、审计和 API 响应；
- 审计查询只返回当前用户有权限查看的执行和资源。

## 12. 权限模型

第一版继续复用资源权限：

| 权限 | 作用 |
|---|---|
| `provider:read` | 查看 Provider 非敏感配置和模型目录 |
| `provider:use` | 使用 Provider 和其 `status=active` 模型进行测试或 Engine 执行 |
| `provider:manage` | 创建 Provider |
| `provider:manage` | 修改 Provider 配置和模型目录 |
| `provider:manage` | 删除或停用 Provider |
| `diagnosis:start` | 启动诊断执行 |
| `diagnosis:read` | 查看诊断事件和审计 |
| `inspection:manage` | 配置巡检场景标签和 Scope 默认 Provider |

Scope 默认 Provider 的修改必须同时满足对应 Scope 的管理权限和 `provider:use`；下级管理员不能修改上级 Scope 的默认绑定。

## 13. HTTP API

### Provider 管理

Provider 使用独立目录接口。增加或明确以下接口：

```text
POST /api/v1/providers/{id}/test
POST /api/v1/providers/test-draft
GET  /api/v1/providers/available?purpose=diagnosis&scope_id=...
```

`available` 只返回当前用户可使用、且模型标签满足该场景要求的 Provider 和 `status=active` 模型摘要；不返回地址、凭据或敏感配置。`purpose` 仅用于能力筛选和标记当前 Scope 的默认 Provider，不作为 Provider 的用途许可字段。

### Scope 默认绑定

```text
GET   /api/v1/scopes/{scopeID}/provider-bindings
PUT   /api/v1/scopes/{scopeID}/provider-bindings/{tag}
DELETE /api/v1/scopes/{scopeID}/provider-bindings/{tag}
```

### Engine 执行

```text
GET  /api/v1/ai-executions/{executionID}/events
GET  /api/v1/ai-executions/{executionID}/tool-calls
```

业务请求只传 Provider ID、模型名称、诊断上下文和任务，不得传 `base_url`、API Key 或任意上游请求头。

## 14. 前端页面

### 引擎页面

当前版本通过独立的“模型”页面管理 Provider（渠道）和 Engine（引擎）。诊断、巡检和工作流由各自的业务入口调用统一 Engine；AI 诊断和 Skill 页面只展示可用的 Provider/模型选择器。页面包含：

1. **渠道列表**：展示 Provider、服务地址摘要、场景默认标签、模型数量和健康状态。
2. **模型目录详情**：每个模型单行展示名称、温度、上下文窗口、能力标签和状态。
3. **引擎能力**：展示 Agent 执行、Tool Calling、推理循环、Prompt 编排、流式响应、知识库、工作流和审计能力。
4. **Scope 默认绑定**：按 `default`、`diagnosis`、`inspection` 和 `workflow` 标签设置 Provider；同一 Scope 每个标签最多绑定一个 Provider。

### 创建渠道

创建流程：

1. **服务商信息**：服务商类型、协议、服务地址和凭据。
2. **模型目录**：逐行添加模型名称、温度、上下文窗口、最大输出和能力标签；添加前执行真实连接测试。
3. **默认与策略**：设置 Provider 默认模型、请求超时、并发和限流。
4. **发布总结**：展示 Provider、模型目录、能力、Scope 场景标签和连接测试结果。

AI 诊断对话框使用级联选择器：

```text
渠道 -> 模型
```

巡检任务使用相同的 Provider/Model 选择器，并优先选中当前 Scope 的 `inspection` 标签 Provider；用户显式选择其他有权限且能力满足的 Provider 时仍然允许执行。

## 15. 失败和切换策略

第一版默认不自动切换 Provider 或模型。以下错误直接失败并记录真实原因：

- 凭据错误；
- 模型不存在；
- 能力不满足；
- 参数非法；
- 权限不足；
- 上下文超限；
- 工具被拒绝。

如果后续启用显式故障切换，必须在 Request 或场景策略中明确候选 Provider/Model，并在事件中记录完整切换链。已经产生模型输出或工具副作用后不得静默切换。

## 16. 数据库契约

当前数据库只保留 Provider、Scope 场景绑定、Skill/Expert 版本和
Engine 统一事件/工具审计表。Skill 不拥有执行表；历史版本中的旧 AI 资源和
Skill 专属执行表由硬切迁移删除，运行时不再读取或写入这些结构。

一次 Engine 执行的生命周期事件写入 `engine_execution_events`，每次工具调用写入
`engine_execution_tool_calls`。事件和工具审计都保存最终 Provider、模型、状态、耗时和
错误信息，并对入参/出参递归脱敏。

## 17. 非功能要求

- **可解释性：** 每次执行固定 Provider 和模型，并保存选择快照。
- **安全性：** Provider 地址和凭据不能由业务请求覆盖，所有敏感值递归脱敏。
- **隔离性：** 每次执行重新校验 Actor、Scope、Provider、模型和上下文资源权限。
- **可恢复性：** SSE 事件持久化，客户端可按游标续读。
- **可控性：** 执行支持最大迭代、最大工具调用、最大 Token、最大输出、超时和取消。
- **可观测性：** 记录执行状态、模型、工具、耗时、错误分类和 Token 使用量。
- **扩展性：** Provider 协议通过适配器扩展，模型能力使用集合扩展，不修改表结构。
- **一致性：** 同一模型在页面测试、诊断、Skill 和巡检中使用统一 Provider Adapter。

## 18. 第一版验收标准

1. 可以创建一个带多个模型的 Provider，每个模型具有独立温度、上下文窗口和能力集合。
2. Engine 可以按显式 Provider/Model 或 Scope 默认绑定执行。
3. AI 诊断和自动巡检未显式选择 Provider 时使用对应场景标签的默认 Provider；显式选择时只要求有权限且模型具备所需能力。
4. Engine 可以自动加载授权的数据库、Connector 和 MCP 上下文，并通过 Tool Gateway 调用工具。
5. 工具调用全过程记录入参、出参、状态、耗时和错误，审计结果完成递归脱敏。
6. 同步、SSE、取消、超时、预算、失败原因和断线续读测试通过。
7. 执行记录能够明确回答“使用了哪个 Provider 的哪个模型”。
8. 业务 API、前端和后台 Worker 均只依赖 Provider、模型名称和 Engine 统一执行契约。
9. 真实或模拟模型执行能够完成至少两轮“Reasoning summary -> Action -> Observation -> 下一轮 Reasoning”，并证明工具结果进入了下一轮模型输入。
10. 工具调用前后和每轮模型回合均能通过 SSE 实时收到有序阶段事件；前端按事件序列展示分析摘要、工具调用、工具结果和后续分析，不把工具过程延迟到最终回答之后。
11. 工具返回错误、空结果、部分结果、权限拒绝或超时后，模型能够基于 Observation 修正工具或参数，或输出明确的不可完成原因；错误不得被静默忽略。
12. 在配置的迭代、工具、Token、输出大小和时间预算内，执行可持续完成长程任务；达到任一硬上限时返回明确的预算终止事件和原因。
13. 执行过程中产生的环境反馈（命令、测试、编译、Git、容器、集群、Connector/MCP 结果）可追溯到对应 Observation，并参与后续模型决策。
14. 事件断线续读、取消和失败恢复测试通过；重连不重复展示事件，且不会在无幂等保护时重复产生工具副作用。
15. 诊断流式事件能够呈现“阶段摘要 -> 工具动作 -> Observation -> 下一轮分析”的连续叙事；每个动作提供稳定的动作序号、完成耗时和执行总耗时，剩余动作未知时明确标记为待评估而不是猜测。
16. 诊断前端能够按事件 `sequence` 实时展示阶段性文本、并行工具动作、成功/失败 Observation 和纠错后的下一步；示例中的“已完成 982ms、还有 N 个动作、总耗时”均来自服务端事件字段，不由客户端拼接或轮询推断。

## 19. 多 Agent Runtime 候选方案

### 19.1 评估背景

当前项目已经具备统一的 `engine.Engine` 执行契约，但生产实现仍主要由 Google ADK Go
驱动。Provider/Model 可以接入多个模型渠道，这与 Agent Runtime 可切换是两个不同的
问题：前者决定“调用哪个模型服务”，后者决定“由哪个 Agent 框架驱动模型、工具和工作流”。

项目希望同时保留当前实现和更完整的 Agent 框架实现，并允许在不改变诊断、巡检、技能和
工作流业务代码的情况下自由切换。因此候选框架必须被视为 **Engine Runtime 的实现方案**，
而不是新的 Provider、Skill 或 Resource 类型。框架选择不能改变以下平台边界：

- Provider、模型凭据和模型能力由 OpsSeek 的 Provider/Model 领域管理；
- Scope、RBAC、工具白名单、审批、预算、取消和资源上下文由 OpsSeek 管理；
- Tool Gateway 是唯一的外部资源访问入口，框架不能直接连接 Connector、MCP Server 或资源凭据；
- 执行事件、工具审计、脱敏和断线续读继续写入 OpsSeek 的统一 Store；
- 框架自带的 Skill、Session、Memory、多租户和持久化只有在完成边界映射后才能使用，不能自动成为平台第二套主数据。

### 19.2 候选框架对比

| 候选 | 定位 | 主要优势 | 主要风险 | 对 OpsSeek 的建议 |
|---|---|---|---|---|
| **Google ADK Go** | 当前已使用的 Agent Runtime | 与现有 AgentRunner、模型适配、工具调用和流式事件已经打通；改造风险最低 | 当前 Runner 仍包含较多 ADK 细节，切换运行时前需要抽出框架无关边界 | 继续作为默认和兼容基线，先完成 Adapter 化 |
| **CloudWeGo Eino** | Go 原生 Agent/Graph 框架 | 图编排、工具和多 Agent 组合灵活，Go 生态集成成本较低 | 需要由 OpsSeek 自己补齐统一的权限、审计、预算、恢复和事件语义 | 作为第二个 Go 原生候选，适合验证图编排和流式能力 |
| **Ingenimax/agent-sdk-go** | 功能完整的可嵌入 Agent SDK | 原生覆盖 Skills、Session、Memory、后台任务、取消、多 Agent、Graph、Hooks/Plugins、MCP、A2A 和 Evaluation；适合快速获得完整 Agent 能力 | `0.x` API 仍可能变化；功能面与 OpsSeek 的 Skill、Session、Audit、Run、Memory 和多租户边界大量重叠；依赖面和社区规模需要持续审查 | 当版本和行为相对稳定后，优先作为功能型 Runtime 集成；必须禁用或映射其平台治理能力，不直接接管 OpsSeek 数据模型 |
| **Covoyage Covonaut** | Go 原生、可嵌入的完整 Agent Runtime | 覆盖 Agent Loop、工具调用、流式响应、上下文压缩、重试、结构化输出、Checkpoint、MCP、A2A、Graph、Workflow 和 OpenTelemetry；MIT 许可证，Go 1.25+ 与项目兼容 | 功能面与 OpsSeek 的 Skill、Session、Store、MCP、审计和多租户边界重叠；事件语义和 Provider 接口需要适配；内置 Shell、Browser、Filesystem 等工具存在安全边界风险；项目较新，API 稳定性需要锁定版本验证 | 纳入第五个候选 Runtime，先以实验性 Adapter 和离线契约测试验证；固定 `v1.1.6` 或经核验的提交，不作为默认 Runtime，不启用内置危险工具和平台型主数据 |
| **Microsoft Agent Framework Go** | 面向生产工作流和治理的 Agent Framework | Workflow、Checkpoint、Restartability、Human-in-the-loop、Middleware、OpenTelemetry、MCP、A2A 和 AG-UI 方向与巡检、诊断编排较匹配 | Go SDK 仍是 public preview；与 Python/.NET 能力不同步，部分工作流、Foundry 和声明式能力尚未完成，版本变化较快 | 作为工作流、检查点和人工审批 PoC 候选；在 Go 版本稳定前不作为默认 Runtime |

Ingenimax 的价值在于可以较快补足当前基于 ADK 拼装的 Skills、Session、后台运行和多 Agent
能力；Covonaut 的价值在于提供较完整的 Go 原生 Agent Loop、工具、流式和上下文运行时；Microsoft Agent Framework Go 的价值在于工作流治理、检查点和人工介入。三者都不是
Provider 的替代品，也不能因为具备 MCP、A2A 或多租户能力就绕开 OpsSeek 的策略边界。

Covonaut 的验证基线为 `v1.1.6`（或固定提交
`7d24f700b0f5b482bfb8c50374a6ea89f7122087`）。它的 `agentcore.Tool` 可以包装
OpsSeek 已授权的 `ToolInvoker`，`agentcore.Provider` 可以承载框架无关的模型调用端口；
但 Covonaut 的 `Store`、`Session`、`Checkpoint`、Skill Extension、MCP Extension 和内置
工具不能直接成为平台主路径。其内置 Shell、Browser、Filesystem 等工具必须禁用，所有
资源和 MCP 调用必须先经过 OpsSeek Tool Gateway、RBAC、审计和脱敏。

候选框架的版本、提交号和已验证能力必须在适配器注册表中固定。文档或 README 的能力
宣称不等于 OpsSeek 的可用能力；只有通过本项目的契约测试、权限测试和事件测试后，能力
才可以出现在 Engine 页面并用于默认绑定。

### 19.3 集成路线评估

#### 方案 A：以当前 Engine 契约为核心，增加 Runtime Adapter（推荐）

保留现有 `engine.Engine`、Request/Result/Event、Tool Gateway 和事件 Store，把当前 ADK
Runner 重构为 `ADK Adapter`，再增加一个或多个候选 Runtime Adapter（例如 `Ingenimax Adapter` 或 `Covonaut Adapter`）。业务层只依赖统一 Engine；页面
选择的是 Engine 实例或 Scope 场景标签，Engine 实例内部再绑定 `runtime_kind` 和固定版本。

```text
Diagnosis / Inspection / Skill / Workflow
                    |
             OpsSeek Engine Contract
                    |
        Runtime Factory + Capability Check
             /                       \
       ADK Adapter       Candidate Runtime Adapter(s)
             \                       /
       Provider/Model + Tool Gateway + EventSink
```

该方案的关键不是把多个 SDK 的 API 做一层同名包装，而是把执行职责拆成三层：

1. **平台控制层。** 解析 Scope、Provider/Model、Expert/Skill、资源上下文、工具策略、预算、取消、审计和持久化事件；
2. **统一 Engine 契约。** 定义模型回合、工具请求、Observation、最终输出、错误和终态事件的规范语义；
3. **Runtime Adapter。** 负责把规范请求和受控工具转换成 ADK 或候选框架的调用，并把框架事件转换回规范事件。

适配器不应从数据库读取权限或直接创建资源工具。它只能接收一次执行的不可变快照和依赖，
例如已解析的模型描述、工具定义、`ToolInvoker`、`EventSink`、预算和取消信号。这样
候选框架的 Hooks、Plugins 或 Middleware 可以映射到平台回调，但不能成为第二个 Policy Enforcement Point。

Covonaut 的同进程集成可行性较高，但前提是先完成 ADK Adapter 化和框架无关的模型入口。
当前 `ModelBuildResult` 仍携带 ADK 专属的 `model.LLM`，不能直接把该句柄传给 Covonaut；
需要由 OpsSeek 解析 Provider、模型、能力、限制和一次性凭据，再由各 Adapter 构造自己的
模型客户端。Covonaut 的事件（如 `agent_start`、`turn_start`、`message_delta`、
`tool_call_start`、`tool_call_end`、`compaction_*`）必须映射为统一的 Engine 事件，不能
让框架事件直接写入平台 Store。

#### 方案 B：以候选 Runtime 为核心，再把当前 ADK 包装成适配器

该方案可以较快获得候选框架的完整能力，并让 ADK 作为另一种 Runtime。但它会把当前
已验收的事件、工具和诊断语义迁移到一个仍处于 `0.x` 的 SDK 上，且需要决定如何映射
候选框架的 Session、Memory、Skill、后台任务和多租户模型。迁移期间容易同时维护两套
执行状态和审计语义，回滚成本也高。

只有在某个候选框架已通过完整的兼容性、性能、故障恢复和安全测试，并且项目明确决定以它的
运行模型作为长期基础时，才考虑该方案。当前不建议作为第一步。

#### 方案 C：两个框架使用独立 Worker 或 Sidecar

将 ADK 和候选 Runtime 分别部署为独立进程，由 API/Worker 通过内部协议调用。该方案可以隔离
依赖、崩溃和资源消耗，但增加部署、版本发布、网络超时、事件回传、取消和调试复杂度。两套
运行时仍然需要共享 Provider 解析、工具授权、审计和执行状态，不能因为进程隔离而省略统一
契约。

只有当某个框架的依赖无法在同一 Go 进程共存，或需要独立的资源配额和故障隔离时，才使用
Sidecar。作为当前阶段的默认实现成本过高。

**结论：** 采用方案 A；方案 C 作为运行时隔离的后备部署方式；不直接采用方案 B 进行整体
迁移。这样可以同时保留 ADK 的稳定链路和候选框架的能力增量，也不会把项目绑定到某个
框架的 Session、Skill 或多租户实现。

### 19.4 推荐的多引擎架构

建议把 Engine 目录中的每个引擎实例分成“业务可见配置”和“运行时绑定”两部分：

```json
{
  "id": "engine-id",
  "name": "Ingenimax Agent",
  "runtime": {
    "kind": "ingenimax",
    "version": "v0.x.y",
    "experimental": true
  },
  "capabilities": [
    "智能体循环",
    "上下文编排",
    "工具调用",
    "技能编排",
    "流式事件"
  ]
}
```

`runtime.kind` 是适配器注册表中的稳定标识，不应包含 Scope、团队、项目或权限信息；
`runtime.version` 用于锁定经过验证的 SDK 版本。Engine 的场景标签仍然遵循同一 Scope
内互斥和向上继承规则，因此可以配置：

```text
平台 / diagnosis  -> ADK Engine
团队 A / diagnosis -> Ingenimax Engine
项目 B / diagnosis -> ADK Engine
```

在同一个 Scope 内，同一个场景标签只能解析到一个默认 Engine；业务请求仍允许在具有
`engine:use` 权限且能力兼容时显式选择其他 Engine。切换的是 Engine Runtime，不是 Provider
凭据，也不会改变本次执行已经固定的 Provider/Model。

建议新增或稳定以下适配器边界（名称可按代码风格调整）：

```go
type EngineAdapter interface {
    ID() string
    Version() string
    Capabilities() CapabilitySet
    Execute(context.Context, AdapterRequest, AdapterDeps) (AdapterResult, error)
    Stream(context.Context, AdapterRequest, AdapterDeps, EventSink) (AdapterResult, error)
}
```

其中 `AdapterRequest` 只包含已经完成授权和解析的任务、模型、上下文、工具和预算；
`AdapterDeps` 至少包含 `ToolInvoker`、`EventSink`、取消信号和审计回调。适配器不得接收
原始 API Key、未授权的资源 ID 或可改变 Scope 的配置。

当前 `ModelBuildResult` 仍包含 ADK 的 `model.LLM` 句柄。为了支持多个 Runtime，模型解析层
需要逐步抽象为框架无关的模型描述或 `ModelInvoker`：Provider/Model、协议、能力、限制和
一次性内存凭据由 OpsSeek 解析，ADK Adapter 可以构造 ADK 模型句柄，各候选 Adapter
可以构造自己的模型客户端，但凭据不能落入适配器持久化状态。这个改造应先以兼容字段实现，
待两个适配器的契约测试通过后再删除 ADK 专属字段。

### 19.5 能力、事件和状态的统一规则

#### 能力归一化

框架自己的能力名称不直接写入 Engine 页面。适配器需要把原生能力映射到项目的中文能力
词条和内部能力键，例如：

| 统一能力 | ADK | Ingenimax | Covonaut | 不满足时 |
|---|---|---|---|---|
| 智能体循环 | Agent/Runner Loop | Agent Loop | `agentcore.Agent` Loop | 拒绝选择该 Engine |
| 工具调用 | Function Tool Calling | Tool Registry/Execution | `agentcore.Tool`/Executor | 拒绝需要工具的请求 |
| 技能编排 | 由 OpsSeek Skill Plan 注入 | SDK Skill 可作为内部实现 | Skill Extension 仅可作为非权威内部实现 | 必须经过 OpsSeek Skill 解析 |
| 流式事件 | Runner Events/SSE | SDK Stream/Hook | `message_delta`/EventBus | 同步降级不能伪造流式能力 |
| 检查点恢复 | 由 OpsSeek Workflow Store | SDK Checkpoint 可适配 | Checkpoint 仅可作为非权威缓存 | 未验证前不宣称支持 |
| 人工审批 | OpsSeek Approval | Hook/Workflow 能力 | Hook/Middleware 仅作回调 | 必须由平台审批链决定 |

只有在适配器能保证同等语义时才标记能力为可用。候选框架的 Session 或 Checkpoint 即使
存在，也不能自动替代 OpsSeek 的执行事件和工作流快照。

#### 事件归一化

ADK 和候选 Runtime 的内部事件名称、粒度和顺序可能不同，适配器必须转换为当前统一事件：

```text
execution.started
model.started
assistant.progress / assistant.delta
tool.requested
tool.started
tool.completed / tool.failed
model.resumed
assistant.completed
execution.completed / execution.failed / execution.cancelled
```

工具调用必须先产生 `tool.requested`，经过 OpsSeek 策略后才能进入框架执行；框架内部
的工具结果、重试或并行信息不能绕过 `engine_execution_tool_calls`。不能因为切换 Runtime
而让同一诊断在页面上出现两种时间线语义。

#### 状态和持久化归属

OpsSeek 是执行状态和治理数据的唯一事实来源。候选 Runtime 的 Session、Memory、后台运行
和 Checkpoint 可以作为适配器内部的临时优化，但必须满足以下之一：

- 映射到 OpsSeek 已有的执行、工作流、Observation 和审计记录；或
- 明确标记为非权威缓存，并可在丢失后由 OpsSeek 状态恢复。

不得同时让 SDK 和 OpsSeek 都决定执行终态、工具是否允许、租户是否可见或凭据是否有效。

### 19.6 分阶段实施与切换策略

推荐按以下顺序落地，先保证多个 Runtime 可共存，再考虑默认引擎迁移：

1. **契约冻结。** 为 `Request`、`Result`、规范事件、工具调用、取消、预算和能力矩阵补充接口文档及表格化测试；将当前 ADK 行为作为基线快照。
2. **ADK Adapter 化。** 把 `backend/engine/runner.go` 中的 ADK 创建、回调和事件转换提取到 ADK Adapter，平台层保留上下文、策略、审计和生命周期控制。此阶段用户行为不变。
3. **框架无关模型入口。** 将 Provider 解析结果从 ADK 专属模型句柄扩展为统一模型描述/调用端口，保留兼容路径，避免一次性重写已验证的 Provider 适配器。
4. **候选 Runtime PoC。** 以实验性 Engine 注册，只允许测试 Scope 或显式 Engine 选择；优先验证 Covonaut 和 Ingenimax 的 Tool Gateway、流式事件、取消、预算、结构化输出、Skill 注入和审计，不先接管其 Memory、多租户和持久化。PoC 必须使用相同的 Mock Model、工具 Fixture 和 `Request`。
5. **一致性和故障测试。** 使用相同的 Mock Model、工具和 Request，对每个候选 Adapter 验证事件顺序、权限拒绝、工具错误后的重新规划、超时、取消、上下文压缩和终态幂等性。真实 Provider 测试另行验证协议差异。
6. **按 Scope 灰度。** 只有通过契约测试的 Runtime 才能被设置为场景标签默认引擎；先在团队或项目 Scope 灰度，保留上级 ADK 默认作为回退配置。
7. **逐步扩大能力。** 每个候选 Runtime 只有在某项能力通过验证后才点亮对应能力词条；发生不兼容时切回 ADK Engine，而不是在同一次执行中静默切换。

运行时切换的规则如下：

- 执行开始前可以按显式 Engine、当前 Scope 场景标签或上级 Scope 继承结果选择 Runtime；
- 一旦模型输出或工具副作用已经发生，本次执行不得自动切换 Runtime；
- 允许的故障回退只能发生在模型调用开始前，且必须记录选择失败和回退原因；默认关闭自动回退；
- Provider/Model 的故障切换与 Runtime 切换是两个独立策略，不能混为一个“自动换引擎”；
- Engine 升级、SDK 版本变更和能力变化必须记录在执行选择快照中，保证历史执行可追溯。

### 19.7 最终建议

**当前决策：** 采用“OpsSeek Engine 契约 + Runtime Adapter”作为多引擎长期架构。保留
当前 ADK Engine 作为生产默认和回滚基线；Ingenimax 和 Covonaut 均纳入候选 Runtime，
分别以独立 Adapter 和实验性 Engine 进行 PoC。Eino 和 Microsoft Agent Framework Go
继续保留为候选适配器，分别用于图编排和工作流治理方向的后续 PoC。

**实施状态：** 本方案当前仅完成设计确认，暂缓实现。当前不新增 Runtime Adapter，不引入
Ingenimax、Covonaut、Eino 或 Microsoft Agent Framework Go 依赖，不修改执行数据库结构，也不改变现有
ADK 诊断、巡检、技能和工作流链路。后续启动时必须先完成契约冻结和 ADK Adapter 化，再
进行候选 Runtime PoC，不允许直接把 SDK 接入业务层或替换现有默认运行时。

对于当前项目，最稳妥且能满足“多引擎、自由切换、保留现有能力”的实现是：

1. 保留当前 ADK Engine 作为生产默认和回滚基线；
2. 把 ADK 现有实现改造成第一个 Runtime Adapter，而不是继续让 ADK 细节扩散到业务层；
3. 在候选 Runtime 的版本和行为通过验证后，按同一契约增加 Covonaut 或 Ingenimax Adapter；
4. 让 Engine 目录、Scope 场景标签和 `engine:use` 权限决定可见和默认的运行时；
5. 由 OpsSeek 继续统一 Provider、资源上下文、工具策略、审计、预算、取消和执行状态；
6. 将 Eino 和 Microsoft Agent Framework Go 保留为候选适配器，分别在图编排和工作流治理场景完成 PoC 后再决定是否进入生产目录。

这条路线既不否定 Ingenimax 或 Covonaut 可能比当前 ADK 拼装实现更完整的判断，也不需要在
候选框架成熟前牺牲现有诊断链路。最终用户看到的是多个能力明确、可按 Scope 配置的 Engine，而不是被迫
理解不同 SDK 的内部差异。
