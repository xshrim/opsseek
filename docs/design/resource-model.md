# 组织、资源与拓扑模型

## 文档状态

资源目录、凭据密文边界、关系约束、默认解析和有限拓扑查询已实现；资源管理控制台、Project/Application 映射、具体资源授权、Kubernetes/Prometheus/Loki Connector 和受控执行记录已实现。Provider、Engine、Skill、Expert 已从通用资源目录中拆分为独立领域对象，边界见[大模型领域对象](llm-domains.md)。Kubernetes Discovery 和受控 Operation 已由 0068 迁移移除。

## 1. 设计原则

资源的类型和作用域是两个独立维度。例如：

- 独立领域对象通常是平台级，但团队可以维护团队专属 Provider、Engine、Skill 或 Expert，项目也可拥有项目级对象。
- Kubernetes 集群通常是团队级，但公共基础设施集群可以是平台级，项目独占集群可以是项目级。
- Redis 通常是团队共享资源，但也可以是平台公共服务或项目独享实例。
- 可观测平台通常是平台级或团队级，也允许项目拥有独立监控平台。

因此资源模型统一引用 `scope_id` 表达归属，作用域类型由 Scope 节点确定，不为每种资源预设固定层级。

## 2. 作用域与组织模型

```text
scopes(id, tenant_id, scope_type, parent_scope_id, status)
platforms(id, scope_id, name, icon)
teams(id, scope_id, platform_id, name, description, icon, labels, owner_ids)
projects(id, scope_id, platform_id, team_id, name, description, icon, labels, importance_level, technical_owner_ids, operations_owner_ids)
applications(id, project_id, name, description, runtime_kind, critical, technical_owner_ids, operations_owner_ids)
```

`Scope` 是统一的权限和资源归属节点，平台、团队、项目是它的三种业务表现。资源、角色绑定、巡检任务、诊断会话和审计记录统一引用 `scope_id`，不再分别保存多态组织外键。

### 对象身份字段

业务对象只使用文本 `id` 作为该对象类型中的全局唯一标识，不因团队、项目、Scope、租户或可见范围而重复；UUID 也以文本形式存储。需要用户提供稳定标识的对象由调用方填写 `id`，不要求用户提供时由平台生成 UUID 文本。`name` 统一表示展示名称，不再为同一对象身份或名称另设 `identifier`、`code`、`username` 或 `display_name`。API 和外键关联都传递目标对象的 `id`；`scope_id`、`project_id`、`user_id` 等关系字段继续表达对应对象 ID。

数据库中业务对象的 `id` 是文本主键；没有按 Scope 复用对象 ID 的主键或唯一键。部分 `(id, scope_id)` 复合唯一键仅供复合外键同时校验对象身份与范围归属，`UNIQUE(scope_id)` 则表达组织对象与 Scope 一对一的关系，都不构成 Scope 内 ID 唯一性模型。名称的 Scope 内唯一约束只约束展示名，不影响全局 ID。

Skill 目录同样遵循此规则：目录 `id` 对应标准 `SKILL.md` frontmatter 的 `name`，目录 `name` 对应 `metadata.display`。导入表单的值在确认导入时写回技能包。发现同类型对象的 `id` 冲突时拒绝导入；存在预览确认步骤的，在最终确认时报告冲突。

登录请求中的 `identifier` 是账号选择器，可接受用户 ID、邮箱或电话；它不是用户对象字段。资源类型 Schema 的 `display_name`、连接配置中的凭据 `username`、API 错误码 `code` 也各自是独立业务字段，不作对象身份使用。Provider 配置中的模型条目沿用上游模型名作为调用名，不是独立平台实体。

```text
platform scope
└── team scope
    └── project scope
```

约束：

- 平台 Scope 没有父节点，团队 Scope 的父节点必须是平台，项目 Scope 的父节点必须是团队。
- 团队必须属于当前平台。
- 项目必须属于一个团队，并冗余 `platform_id` 方便过滤和完整性校验。
- 项目 `id` 在所有项目中全局唯一；团队和项目 Scope 用于归属与权限，不参与对象身份的唯一性判定。项目名称在各自 Scope 内唯一。
- 团队负责人、项目技术负责人和项目运维负责人均保存为有序的活动用户 ID 列表；第一个为主岗，后续为副岗或备岗。
- 项目重要级别固定为 `ITP1` 至 `ITP4`，数字越小表示重要性越高；Application 的 `critical` 标记用于标识关键应用。
- `scopes.status` 是组织启用状态的唯一持久化事实来源；组织 API 返回的 `status` 从对应 Scope 派生，不在组织表重复保存。
- 停用父 Scope 后，其后代在授权和新建业务中视为无效，即使后代自身仍为 `active`；T04 实现完整的祖先状态判定。
- 组织删除采用停用和软删除，不允许遗留无归属资源。

## 3. 统一资源模型

所有资源必须使用同一套结构，不得因为 Direct、Agent 或其他资源形态创建不同资源结构体。`form` 是接入方式的权威字段，Agent 关联通过统一的 `agent_ref` 字段表达；连接参数统一放入 `config`。`config` 为空对象或 null 表示未配置资源级连接覆盖；非空时其中的字段按该资源工具的公共参数传递。资源的 Direct/Agent 接入语义、MCP 关联、公共工具和 Engine 解析规则以[统一资源接入设计](resource-access.md)为准。

```text
resources {
  id, tenant_id,
  scope_id,
  kind,
  form,
  agent_ref,
  name,
  external_uid,
  source_resource_id,
  labels,
  schema_version,
  config,
  status,
  credential_ciphertext,
  credential_key_version,
  credential_purpose,
  updated_by, updated_by_name,
  created_at, updated_at, deleted_at
}
```

`updated_by` 记录资源最后一次写入时的操作者用户 ID，`updated_by_name` 保存当时的名称快照；两者由后端从可信授权上下文自动取得，不接受表单或 API 请求指定。创建、编辑、发现导入、Bundle 更新及组织删除引发的资源范围迁移均更新此记录；无用户上下文的系统操作记录为“系统”。用户改名或删除不改写已记录的名称，用户删除时仅清空关联 ID。连接测试、读取和仓库只读预览不改写此记录。

资源展开区域统一以“最近更新”展示 `时间 · 更新人`，并通过 Tooltip 提供完整文本。状态与延迟组件紧跟列名、顶部对齐其他属性值；此紧凑布局仅作用于展开区域，不改变资源列表中的连接测试组件。

首批可登记的 `kind`：

| 分类 | 资源类型 |
|---|---|
| 基础设施 | Kubernetes |
| 业务 | Application |
| 微服务 | PostgreSQL、Redis、Kafka、RabbitMQ、NATS、Elasticsearch、GenericMiddleware |
| AI 接入 | MCP |
| 可观测平台 | Prometheus、Loki、Tempo、Jaeger、Elastic、Datadog、GenericAPI |
| 开发交付 | Repository、Artifact |
| 运维支撑 | NotificationChannel、Runbook |

Kubernetes 的 Namespace 映射为 Project，Deployment、StatefulSet、DaemonSet、Job 和 CronJob 映射为 Application。Pod 副本映射为 Application 内的 Instance；Service、Ingress 和 Endpoint 信息也聚合在 Application 配置中。这些 Kubernetes 对象都不单独登记或维护为资源。Provider、Engine、Skill、Expert 和 LLM 的具体 Model 都不登记为资源；Model 是 Provider 的配置字段，Provider 的连接密文保存在独立 `providers` 表中。资源连接密文直接保存在资源行中，不把 Credential 当作资源登记。

Kubernetes 来源的 Application 在 `kubernetes.workload_kind` 中保留 Deployment、StatefulSet、DaemonSet、Job 或 CronJob 类型。该字段描述来源工作负载，不改变资源类型，也不产生新的权限层级。

手工创建的 Application 必须归属于 Project Scope；从平台或团队视图发起时，界面必须先选择团队下的项目。其接入方式只能为虚拟机、容器化或云原生，允许暂时没有运行时实例；没有实例时应用状态展示为未知。虚拟机实例关联 Host，并以完整命令行唯一定位进程（初筛关键字不作为最终定位条件）；容器化实例关联 Docker 与容器名称；云原生实例关联 Kubernetes 与命名空间及合并显示的“工作负载类型 · 名称”，后端仍分别保存工作负载类型和名称。实例日志来源可以是受控文件路径或已关联日志平台的查询语句；容器化和云原生未指定文件路径时使用标准输出。关联资源可以是 Direct 或 Agent，Application 不保存或判断该接入方式。

`resource_schemas` 同时保存 `display_name`、`description` 和 `icon`，前端据此展示中文名称、说明和类型图标。`config` 使用 JSONB 保存非敏感类型字段，并由每种资源的版本化 JSON Schema 校验；资源保存实际使用的 `schema_version`。

敏感字段按照类型定义进入资源连接密文，例如：

| 资源类型 | 非敏感配置 | 资源连接密文 |
|---|---|---|
| Kubernetes | Context、API Server | kubeconfig |
| PostgreSQL | Host、Port、Database、Username | Password |
| Redis | Host、Port、Database、Username | Password |
| Kafka | Brokers、TLS | Username、Password |
| NATS | URL、Monitoring URL、TLS、Timeout | Username、Password、Token |
| Repository | URL、Provider、默认分支 | Username、Token、SSH 私钥 |
| Artifact | URL、Provider、Namespace | Username、Password、Token |
| Prometheus | URL | Username、Password、Token |
| Loki | URL、Tenant ID | Username、Password、Token |

登录用户密码哈希直接保存在 `users.password_hash`；资源连接密文直接保存在所属 `resources` 行，两者都不使用独立凭据表。前端使用类型化表单收集资源字段，提交时由 API 将非敏感字段写入 `config`，将敏感字段加密后写入同一资源行；用户不需要手写配置 JSON。

Connector 不是新的资源类型。注册表按资源 `kind` 解析适配器；Resource Catalog 按 `kind + schema_version` 校验配置形状。适配器读取资源配置和资源自身的连接密文，并声明该资源支持的查询能力。连接测试结果独立保存在 `resource_connection_checks`，资源本身仍是配置和授权的权威对象。新资源版本若尚未改变连接语义，复用该 kind 的适配器；只有真实协议或连接语义分叉时才新增显式适配器策略。

### Bundle 首次创建

完整 Bundle 在空仓库中导入并预览成功后，服务端将根目录预览保存在草稿的 `validated_preview`。默认 PostgreSQL 存储下，创建请求在事务中锁定本人未过期、未领取且未绑定资源的草稿，复核大小限制和资源创建权限，将原始 Bundle 在库内转存并写入资源配置。事务失败保留草稿，提交成功后尝试将空闲的本地草稿缓存移到正式版本。缓存缺失时可从正式文件恢复。

没有预览记录的历史草稿、直接文件上传、已有资源的增量更新以及本地和 S3 存储沿用原导入流程。保存后的连接测试仍异步执行。

### 连接测试

新增和编辑弹窗按当前配置手动测试。草稿测试不保存资源，也不覆盖清单中的测试记录。创建或保存成功后，前端异步发起一次已保存资源测试，暂存时跳过。清单可手动重测。测试失败保留已保存的配置，并展示错误原因。

| 对象 | 测试内容 |
|---|---|
| Git | 读取远端分支，选定分支后检查其存在性，不克隆仓库 |
| Bundle | 校验当前用户上传的草稿或已保存的仓库及分支，测试不消耗草稿 |
| Direct 本地知识库 | 按授权范围检查向量模型，用一条短文本验证向量维度，不提交文档或建立索引 |
| Direct Dify | 使用数据集凭据发起一次最多返回一条结果的检索，空列表也算成功 |
| Agent 知识库 | 通过关联 MCP 调用 `knowledge_search`。新增本地知识库尚无资源 ID，先验证 MCP 及工具可用性，保存后再实际检索 |

Git 和 Dify 变更服务地址时需要重新提供凭据或明确移除旧凭据。测试通过只表示上述检查成功，不能保证所有文档已索引或所有提交都能读取。

## 4. 可见性与引用规则

资源可见范围遵循从上到下继承：

| 当前上下文 | 可见资源 |
|---|---|
| 平台 | 平台级资源 |
| 团队 | 平台级资源、当前团队资源 |
| 项目 | 平台级资源、所属团队资源、当前项目资源 |

该表描述在某个目标作用域内创建资源、关系或策略时可以消费的资源集合，不限制管理员查看下级数据。具有后代读取权限的平台或团队角色仍可查询其管辖范围内的团队、项目及资源。

可见不等于可修改。下级用户对上级资源默认只有使用权，是否可查看配置、执行连接测试或管理资源由权限单独决定。

资源关联允许：

- 项目资源关联本项目、所属团队或平台资源。
- 团队资源关联本团队或平台资源。
- 平台资源关联平台资源。

默认禁止：

- 项目引用同团队的其他项目资源。
- 一个团队引用另一个团队的资源。
- 上级资源直接依赖某个下级范围资源。

确需跨团队共享时，应将资源提升到平台级，或以后引入显式 `ResourceShareGrant`，不能绕过作用域规则直接连边。

## 5. 资源关系模型

```text
resource_relations {
  id,
  source_resource_id,
  target_resource_id,
  relation_type,
  attributes,
  discovery_source,
  confidence,
  confirmed,
  created_by,
  created_at
}
```

关系类型包括：

| 关系 | 示例 |
|---|---|
| `deployed_on` | Application 部署在 Kubernetes 上 |
| `depends_on` | 业务应用依赖 Redis、Kafka |
| `observed_by` | 应用由 Prometheus、Loki 观测 |
| `exposes` | Service/Ingress 暴露应用 |
| `served_by_mcp` | Skill 通过 MCP Server 获取能力 |

创建关系时必须验证目标资源是否处于源资源允许引用的可见链上。Provider、Engine、Skill、Expert 不进入资源关系图；它们通过独立 API、Scope 默认绑定和执行快照引用资源上下文。自动发现的推测关系保存为 `confirmed=false`，并记录来源和置信度。

## 6. 同名资源和覆盖规则

下级资源可以与上级资源同名，但不做隐式覆盖。所有引用均保存资源 ID，界面展示名称时附带作用域标识，例如：

```text
redis-orders [项目]
redis-shared [团队: 支付团队]
prometheus-main [平台]
```

模型与 Skill/Expert 选择遵循显式指定优先，其次才是作用域默认配置：项目默认 > 团队默认 > 平台默认。AI 默认项固定 Scope + 场景标签对应的 Provider，执行时解析并固定模型；Skill 和 Expert 只提供可选 Prompt、工具和契约来源。巡检任务始终使用通用巡检契约，任务描述存在时优先约束业务目标。每次执行再次把最终解析结果写入执行记录，后续默认配置变化不影响历史审计。

## 7. 主要数据表

```text
platforms
teams
projects
scopes
resources
resource_relations
resource_schemas
providers
engines
engine_scope_bindings
skills
experts
skill_versions
expert_versions
inspection_tasks (可选 skill_id、expert_id、expert_group_id)
provider_scope_bindings
scope_defaults（仅保留资源默认项）
```

Engine 的统一执行事件与工具审计保存在 `engine_execution_events` 和
`engine_execution_tool_calls`；Skill 不拥有独立执行表。

`external_uid + source_resource_id + scope` 建立唯一约束，保证重复导入同一外部资源时更新而不是重复创建。导入是按需执行的写入操作，当前没有独立的后台同步状态表。独立大模型对象使用各自的 Scope 唯一约束；它们不共享资源目录的 `resource_schemas` 或资源关系。

## 8. 拓扑查询

首版使用 PostgreSQL 递归 CTE 查询资源拓扑，不引入图数据库。查询必须限制最大深度、节点数量和关系类型。

典型拓扑：

```text
Project
└── Application
    ├── deployed_on → Kubernetes [团队]
    ├── depends_on → Redis [团队]
    ├── depends_on → PostgreSQL [团队]
    └── observed_by → Prometheus [平台]
```

当资源移动作用域或项目转移团队时，系统必须先执行关系影响分析。存在迁移后不可见的关系时，禁止直接迁移并输出待处理关系清单。
