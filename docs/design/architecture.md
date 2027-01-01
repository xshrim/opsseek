# OpsSeek 总体架构设计

## 文档状态

技能、专家和专家组的新目标边界见 [专项设计](skills-and-experts.md)，交付记录由 [I008](../iterations/archived/I008-skills-experts/iteration.md) 跟踪。本文下方的已有实现描述在对应任务交付时同步更新，不将目标设计视为已实现。

本文同时维护已经验收的架构事实和已经确定的目标边界，但二者必须明确区分：

- **当前实现**：截至最近一次已完成任务，仓库中已经存在并通过验收的能力；T15 已实现但仍等待真实 Kubernetes 环境验收的内容会单独标注。
- **目标设计**：尚未实现的设计约束，必须标注对应任务编号；任务获批前不代表已经交付。
- 任务状态、实施细节和验收边界以对应迭代目录中的 `iteration.md`、需求文档和需求验收报告为准；I001 的历史记录见 [I001 封板说明](../iterations/archived/I001-initial/iteration.md)。

## 1. 建设目标

OpsSeek 以业务项目为最终运维对象，以团队为基础设施和共享中间件的管理边界，以平台为公共能力和治理边界，为线上服务提供资源管理、智能诊断、自动巡检和运维审计能力。

平台重点管理：

- 部署在 Kubernetes 上的业务应用和工作负载。
- 可接入部署在任意环境中的 PostgreSQL、Redis、Kafka 等外部中间件资源。
- Prometheus、Loki、Tempo、Elastic 等外部可观测平台。
- Provider、MCP Server、Skill、Expert 等大模型运维能力。
- 平台、团队和项目三级用户、角色及授权关系。

首版按单平台部署设计，数据模型预留 `tenant_id`，但不在首版暴露多租户能力。

## 2. 组织层级

```text
Platform
├── Team A
│   ├── Project A1
│   └── Project A2
└── Team B
    └── Project B1
```

- 平台：全局治理边界，承载公共 Provider、Engine、Skill、Expert、监控平台和平台管理员。
- 团队：人员及基础设施共享边界，通常拥有独立 Kubernetes 集群、共享中间件和监控数据源。
- 项目：业务系统边界，承载业务应用、服务、工作负载及其依赖关系。
- 一个项目只能直属一个团队。资源归属层级由资源实例的共享范围决定，而不是由资源类型硬编码决定。

## 3. 目标总体架构

下图描述当前系统形态。Browser、嵌入式 Web、Go API、PostgreSQL、组织与授权、资源目录、发现、Connector、诊断、巡检、MCP、受控执行和审批均已实现。T15 的生产部署与可观测配置已经入库，仍需在干净 Kubernetes 环境完成部署验收。

```mermaid
flowchart LR
    UI[Browser] <--> API[Go API Server + Embedded Svelte Web]
    API --> Auth[Scope RBAC]
    API --> Catalog[Resource Catalog]
    API --> AI[Engine Runtime]
    API --> PG[(PostgreSQL)]
    API --> Cache[Authorization cache: Memory / PostgreSQL / Redis]
    Scheduler[Inspection Scheduler] --> Jobs[PostgreSQL Job Queue]
    Jobs --> Worker[Worker Pool]
    Worker --> Profiles[Expert Resolver]
    AI --> Gateway[Engine Tool Gateway]
    Gateway --> K8S[Kubernetes APIs]
    Gateway --> Middleware[Middleware APIs]
    Gateway --> Observability[Metrics Logs Traces]
    Gateway --> MCP[MCP Servers]
    AI --> LLM[Engine / Provider]
    AI --> Skills[Optional Skill Plan Resolver]
    AI --> Profiles
    Worker --> PG
```

## 4. 技术架构

| 层次 | 技术选型 | 状态 | 说明 |
|---|---|---|---|
| 前端基础 | Svelte 5、TypeScript、Vite | 已实现，T01-T14 | 独立开发，生产时嵌入 Go API |
| 前端数据访问 | 类型化 API 客户端 | 已实现，T07-T14 | 统一处理 base path、会话刷新和结构化错误；查询库按实际复杂度引入 |
| 后端基础 | Go、`chi`、`pgx` | 已实现，T01-T15 | REST API、健康检查、迁移和模块化业务能力 |
| 查询生成 | `sqlc` | 候选，按真实复杂度引入 | 不作为所有 Store 的强制前置条件 |
| Kubernetes 客户端 | `client-go` | 已实现，T08 | 集群发现、Project/Application 导入 |
| Agent 与 Runner | Google ADK Go `v2.9.2` | 已实现，T10-T14 | `llmagent`、Runner 和 Function Tool 为执行内核；外层保留 OpsSeek 权限、预算、审批和审计 |
| OpenAI-compatible | 项目内 Chat Completions Adapter | 已实现，T10 | 实现 ADK `model.LLM`，支持文本、SSE、usage 和 Tool Calling；来源归属见根目录 `THIRD_PARTY_NOTICES.md` |
| MCP | Model Context Protocol 官方 Go SDK | 已实现，T14 | MCP 连接、能力发现和 Tool 调用，不自行实现协议栈 |
| 数据库 | PostgreSQL 16 + pgvector | 已实现，T01-T15 | 保存组织、身份、授权、审计、资源、诊断、巡检、审批和任务数据；默认 Compose 镜像包含并启用 `vector` 扩展 |
| 授权缓存 | Memory / PostgreSQL / Redis | 默认 PostgreSQL | 通过 `OPSK_CACHE_BACKEND` 选择；每次解析先读取 PostgreSQL revision，revision 变化后旧键不再命中 |
| Bundle 存储 | Local / PostgreSQL | 默认 PostgreSQL；按配置切换 | Repository Bundle 以 Git Bundle 原始二进制写入 PostgreSQL `bytea`，不额外套 FlatBuffers；也可写本地磁盘 |
| 实时交互 | SSE | 已实现，T11 | 推送诊断过程和工具调用事件 |
| 日志 | `slog` + 项目日志 Handler（`json`/`text`/`raw`） | 规范已确定，待统一接入 | 全部 Go 进程遵循[后端日志规范](../standards/backend-logging.md) |
| 指标和链路 | OpenTelemetry OTLP/HTTP | 已实现，T15，待环境验收 | HTTP 链路以及任务、Connector、LLM Token 和错误等低基数指标；未配置端点时本地无外部依赖 |
| 本地部署 | Docker Compose | 已实现 | `make up` 默认启动全角色 App 与 PostgreSQL；数据库、默认 PostgreSQL 授权缓存和 Bundle 存储共用该实例 |
| 生产部署 | Server/App、Worker、Scheduler 镜像，Kubernetes、Helm、Ingress | Chart 已实现，T15，待干净集群验收 | 同一程序多角色；默认全角色单体，可拆分扩容；所有角色迁移 |

业务状态、租约、重试和审计保存在 PostgreSQL。统一的 `taskqueue.Queue` 承载诊断、巡检、Workflow、通知和知识索引的任务引用，由 `OPSK_MQ_BACKEND=memory|postgres|nats` 选择实际后端，生产与测试均默认 `postgres`。PostgreSQL 和 NATS 支持多副本共享领取，Memory 面向单进程。执行副本先取得本地 Engine 槽位再领取任务，完整执行树共用一个槽位，每副本默认 16 个。业务记录发布器定期补齐未发布任务，消息至少一次投递，由业务状态和租约保护执行。`OPSK_NATS_PREFIX` 隔离不同部署的 Stream、Subject 和 durable consumer。详细流程见 [Engine 多副本执行调度](llm-domains.md#engine-多副本执行调度)。

平台自身的缓存、任务、检索、文档、时序、向量和二进制存储均遵循 [PostgreSQL First 规约](../standards/postgresql-first.md)。默认业务部署使用 App 与 PostgreSQL；仅运行基础依赖时使用 `make db-up`。Jaeger、OpenTelemetry Collector、Prometheus、Loki 和 Grafana 位于独立 `obs` profile，通过 `make obs-up` 启动。

## 5. 后端模块

代码采用模块化单体，部署采用一个入口的可组合角色，不提前拆分微服务：`backend/cmd/server` 通过 `OPSK_SERVICE_ROLES` 启用 Server、Scheduler、Worker，空值默认全开。调度、巡检适配、通知循环与生命周期装配集中在 `backend/process`；单体与分离部署共享同一业务实现。上图表示逻辑职责，不要求每个框都独立部署。

| 模块 | 核心职责 | 状态 |
|---|---|---|
| Organization | 平台、团队、项目及 Scope 关系 | 已实现，T02；T08 增加 Kubernetes 来源信息 |
| Identity | 用户、凭据、登录、会话和用户管理 | 已实现，T03-T05 |
| Authorization | 三级 Scope RBAC、资源角色、权限继承和数据范围校验 | 已实现，T04-T05；T08 增加具体资源授权 |
| Resource Catalog | 资源、连接密文、关系、标签、状态和拓扑查询 | 已实现，T06-T08 |
| Provider Catalog | Provider、Model、连接凭据、场景默认绑定和连接测试 | 已实现，I003/I005 独立领域拆分 |
| Expert Registry | Expert、版本和 Scope 可见性 | 已实现，I005 独立领域拆分 |
| Connector | Kubernetes、Prometheus、Loki 能力适配和连接检查 | 已实现并验收，T09；中间件 Connector 保持资源边界 |
| Skill Registry | Skill 定义、Scope、不可变版本、正文与工具使用约定 | 已实现，I008；可作为诊断与巡检的能力增强 |
| Engine Runtime | Scope 默认解析、唯一 Agent Loop、受控 Tool Calling、预算、执行事件和高风险审批 | 已实现，T10-T14 |
| Diagnosis | 对话会话、消息、工具调用、证据和诊断报告 | 已实现，T11-T12 |
| Inspection | 任务描述驱动的调度、目标冻结、主动取证、Markdown 报告与任务级通知 | 已实现，I009 |
| Notification | 可配置渠道、签名、限流与异步投递 | 已实现；通知条件由通知规则决定 |
| Audit | 管理操作、模型调用、工具调用、审批和保留记录 | 已实现，T05-T15；敏感字段脱敏，普通角色不能修改或删除，清理要求先导出并记录批次 |

后端代码默认按业务特性组织。每个特性包拥有自身的类型、业务规则、持久化实现和测试，并在同包内通过文件划分职责；不会把所有业务的数据库实现集中到全局 adapter 层。数据库连接生命周期、缓存客户端、消息传输和外部平台协议等真正跨特性的能力，才建立独立基础设施包。

包之间优先直接依赖清晰的具体类型。只有消费者需要测试替身、已经存在多个真实实现或边界需要稳定契约时，才定义小接口；不要求所有模块机械地通过接口调用。耗时任务进入 Worker，普通资源查询和管理请求由 API Server 直接处理。

完整约束见 [Go 编码与工程组织通用规范](../standards/go-coding-conventions.md)。

## 6. 目标前端信息架构

当前前端已实现登录、三级 Scope 导航、组织、资源、模型（Provider/Engine）、技能、专家、成员与角色、资源关系、AI 诊断、巡检和审计页面。集群导入、受控操作及其独立入口已移除。

| 页面 | 主要能力 |
|---|---|
| 平台总览 | 全局健康状态、异常趋势、团队分布和任务状态 |
| 团队工作台 | 团队资源、集群、中间件、项目及共享关系 |
| 项目工作台 | 应用拓扑、依赖、诊断入口、巡检结果和负责人 |
| 资源中心 | 按平台/团队/项目范围浏览、创建、测试和同步资源 |
| 模型中心 | Engine 目录、Provider 渠道、Model 能力、场景默认绑定和连接测试 |
| 技能中心 | Skill 元数据、正文、不可变版本和工具使用约定 |
| 专家中心 | Expert 配置、版本和模型能力契约 |
| AI 诊断 | 流式对话、资源选择、执行时间线、证据和审批 |
| 巡检中心 | 任务描述、目标、能力增强、运行报告与事件分级 |
| 权限中心 | 平台、团队、项目角色和成员授权 |
| 审计中心 | 登录、资源变更、诊断、工具执行和审批日志 |

用户进入团队或项目后，前端必须显示当前作用域，所有资源选择器默认限定在当前作用域可见范围内。

## 7. 核心 API 边界

所有公开页面、健康检查和业务 API 统一挂载在 `OPSK_BASE_PATH` 下，默认值是 `/opsseek`，也可以设置为根路径 `/`。以下示例使用默认值：

当前已实现健康检查、身份、组织、授权、资源、资源连接密文、关系、拓扑和 Kubernetes 发现 API。后续 API 按任务逐步增加：

| 路径示例 | 状态 |
|---|---|
| `/opsseek/health/live`、`/opsseek/health/ready` | 已实现，T01 |
| `/opsseek/api/v1/teams`、`/opsseek/api/v1/teams/{teamId}/projects` | 已实现，T02 |
| `/opsseek/api/v1/auth/login`、`/opsseek/api/v1/auth/refresh`、`/opsseek/api/v1/auth/logout`、`/opsseek/api/v1/auth/me` | 已实现，T03 |
| `/opsseek/api/v1/users`、`/opsseek/api/v1/groups`、`/opsseek/api/v1/roles`、`/opsseek/api/v1/role-bindings`、`/opsseek/api/v1/audit-logs` | 已实现基础管理能力，T05 |
| `/opsseek/api/v1/resources`、`/opsseek/api/v1/resources/{resourceId}/relations`、`/opsseek/api/v1/resources/{resourceId}/topology` | 已实现，T06 |
| `/opsseek/api/v1/resource-roles`、`/opsseek/api/v1/resource-role-bindings` | 已实现，T08 |
| `/opsseek/api/v1/resources/{id}/connection-tests`、`/opsseek/api/v1/resources/{id}/connection-tests/latest` | 已实现并验收，T09 |
| `/opsseek/api/v1/diagnosis-sessions`、`/opsseek/api/v1/diagnosis-sessions/{id}/events` | 已实现，T11 |
| `/opsseek/api/v1/inspection-tasks`、`/opsseek/api/v1/inspection-runs` | 已实现，I009 |
| `/opsseek/api/v1/engines`、`/opsseek/api/v1/engine-bindings` | 已实现，Engine 独立管理和场景绑定 |
| `/opsseek/api/v1/providers`、`/opsseek/api/v1/providers/{id}/test` | 已实现，Provider 渠道和模型配置、异步连接测试 |
| `/opsseek/api/v1/skills/{id}/versions` | 已实现；精确版本可作为诊断和巡检能力增强 |
| `/opsseek/api/v1/experts`、`/opsseek/api/v1/experts/{id}/versions` | 已实现，Expert 独立管理和版本接口 |
| `/opsseek/api/v1/providers/{id}/test` | Provider 与指定模型的连接测试 |

### 列表契约

集合响应统一使用 `{items,total,has_more,next}`。目录列表采用 `page` 和 `page_size`，必须同时提供或同时省略，默认每页 50 条，最大 200 条，`next` 为下一页页码。增长型历史采用不透明 `cursor` 和 `limit`，默认 50 条，最大 200 条，`total` 为 `null`，继续读取时同时提供 `cursor` 和 `limit`。页码参数和游标参数不能混用，`offset` 与旧 `mode` 参数不再接受。小型完整目录仍返回同一集合结构。单对象、异步任务标识、无响应体的 204 操作和统一错误对象保持各自语义。

`GET /resources/context` 保持全量读取，用于诊断上下文选择。它与分页资源目录 `GET /resources` 共用资源查询能力，同时保留各自的权限入口。

草稿连接检查统一通过 `POST /connection-tests/draft?kind={kind}` 提交类型化配置，支持 Docker、Kubernetes、Host、PostgreSQL、Redis、TongRDS、Nacos、MySQL、Oracle、OceanBase、RabbitMQ、NATS、Kafka、RocketMQ、Elasticsearch 和 MinIO。配置只通过请求体传输，响应不包含上游原始错误或凭据。已保存资源仍使用资源 ID 对应的连接测试接口。

巡检运行列表支持重复的 `run_id` 参数，每次最多指定 100 个 ID，沿用原有范围、权限、任务筛选与游标分页。巡检页每批跟踪最多 50 个未完成运行，结束后刷新统计和事件。展开报告或执行证据时才读取证据目录，同一范围内复用已加载的结果。

巡检通知按领取批次和租约有效期提交结果。过期重领计入尝试上限，耗尽后终止。Webhook 重试复用通知 ID 作为 `Idempotency-Key`，接收方需据此去重。外部发送成功后、写入投递结果前的进程中断仍可能造成重复投递。

知识检索先校验全部选定库的访问权限，再分库检索。工具通过 `issues` 标识未就绪、失败或超时的库，有命中时保留可用片段并标注 `partial`。外部引用使用库、文档及片段标识，缺少片段 ID 时使用内容摘要，缺少原文位置时省略偏移。诊断目标按条数和字节预算分页，超大单项通过已保存的观察记录回查。

巡检任务创建返回 `201 Created`，更新返回 `200 OK`。管理用户列表在数据库内完成可见性筛选、分页及管理权限计算。

这些分页和草稿接口调整会影响依赖旧返回体、无参数历史全量读取、offset 或按类型草稿路由的客户端。仓库没有外部消费者清单，因此外部集成方需要按新契约升级。

资源 ID 不代表访问权限。每个读取和写入请求都必须根据资源的实际作用域重新执行授权判断，禁止仅依赖前端或 URL 中的团队、项目参数。

## 8. 部署与可靠性

### 当前实现

- 前后端源码和依赖保持独立；本地既可使用 Go API 与 Vite 分离热更新，也可通过 `make app-run` 构建并嵌入前端后只运行 App。生产构建同时提供非嵌入的 `opsseek-server`、独立 `opsseek-frontend` 静态镜像，以及嵌入前端的 `opsseek-app` 镜像。
- 应用临时运行、二进制构建和最终镜像打包统一由根目录 Makefile 提供入口，不使用独立包装脚本。
- Server、Worker、Scheduler、Frontend 和 App 的镜像名称固定为 `opsseek-server`、`opsseek-worker`、`opsseek-scheduler`、`opsseek-frontend` 和 `opsseek-app`；所有角色启动时执行迁移，`OPSK_BASE_PATH` 只控制 API 的 HTTP 路径前缀。
- 各角色进程的日志格式由 `OPSK_LOG_FORMAT` 统一控制，支持 `json`、`text` 和 `raw`，默认使用 `raw`；字段顺序、Trace/Span 和 ReqID 规则遵循[后端日志规范](../standards/backend-logging.md)。
- API 默认不信任客户端转发头；只有 `OPSK_TRUSTED_PROXIES` 明确列出的直连代理才能提供客户端 IP，解析结果写入请求日志并供后续审计使用。
- 数据库迁移由所有角色共同启动阶段执行，使用 PostgreSQL advisory lock 防止并发；迁移完成前 API 不监听 HTTP 端口，Schema 演进遵循 Expand/Contract。
- Connector 调用统一使用超时、全局并发、有限重试、查询范围和最大响应大小限制；连接检查只持久化安全分类、公开消息、耗时和能力，不保存上游响应正文或凭据。
- T15 Helm Chart 已包含 Server/App、Worker、Scheduler、探针、资源限制、非 root 安全上下文、PDB、可选 HPA 和 NetworkPolicy；Chart 不生成或接管运行时 Secret。
- API 在生产环境启用 HSTS，并统一设置 CSP、点击劫持与内容嗅探防护、Permissions Policy；状态变更请求经过 Origin/Fetch Metadata 校验，并有 CORS、请求体上限和按客户端 IP 的进程内限流。
- Server/App、Worker 和 Scheduler 可通过 OTLP/HTTP 导出链路与指标；审计事件及保留批次采用数据库追加写保护，保留清理必须携带已验证导出引用和变更单。
- 生产配置拒绝开发数据库默认地址，并拒绝不安全 Cookie 以及非 HTTPS 跨域 Origin。

### 目标设计

- API Server 保持无状态，Chart 默认一个全角色副本；真实环境副本可用性仍需在 T15 集群验收确认。
- Scheduler 在 T13 使用 PostgreSQL advisory lock 保证单一调度主节点。
- Worker 在 T10-T13 使用任务租约、心跳和幂等键恢复中断任务。
- Connector 熔断和按目标隔离的配额在真实负载出现后评估；当前已经具备超时、全局并发、有限重试、查询范围和最大响应大小限制。
- PostgreSQL 备份、PITR 和高可用由部署环境提供，仓库提供恢复 Runbook；恢复目标和演练结果必须由每个生产环境单独验收。
- 诊断、巡检和工具执行保存输入摘要、证据、版本和结果，支持复现。

### 数据库权限边界

- PostgreSQL Cluster 管理员与 OpsSeek 业务数据库所有者必须是不同角色。管理员负责实例、角色和数据库生命周期，业务角色只拥有应用数据库，不具备超级用户、创建数据库或创建角色权限。
- 容器首次初始化时，`POSTGRES_*` 只定义基础设施管理员和管理连接数据库，`OPSK_DB_*` 由项目初始化脚本用于创建受限的业务角色和业务数据库。
- Server、Worker、Scheduler 和数据库迁移只允许使用业务角色连接，不得注入或回退使用 PostgreSQL 超级用户凭据。
- 初始化环境变量和 `/docker-entrypoint-initdb.d/` 脚本只对空数据目录生效；已有实例的角色、密码和所有权变更必须通过受控的数据库管理操作完成。

数据库迁移和自动化发布的完整流程见[部署指南](../guides/deployment.md)。

## 9. 交付阶段

交付顺序、审批状态和验收标准统一维护在对应迭代文档，本文不再维护另一套阶段编号。
