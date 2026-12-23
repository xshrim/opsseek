# 三级权限与安全设计

## 1. 权限目标

权限系统同时回答三个问题：用户能在哪个范围内操作、能操作哪个具体资源、能执行什么动作。

```text
Permission = Subject + Role + Scope + Conditions
```

- Subject：用户或用户组。
- Role：角色包含的权限集合。
- Scope：平台、团队或项目。
- Conditions：可选的资源类型、标签、环境或风险级别限制。

组织权限始终保持 platform、team、project 三级 Scope，不为 Application 增加第四级 Scope。需要把项目成员限制到某个具体 Application 或其他资源时，使用资源角色绑定。

权限页面新增团队成功后，以服务端返回的完整团队对象更新共享团队列表，不额外串行重载团队列表，也不自动切换全局团队或项目范围。当前为平台范围时，已有团队与新团队一并可见；当前为某团队或项目范围时，继续保留该范围的筛选。创建请求未成功前不添加团队，失败时保留弹窗与原列表。团队创建仍由后端校验平台管理员身份，不通过前端扩大可见性或授予权限。

## 2. 作用域继承

角色绑定在指定范围生效，并向下继承：

- 平台角色可覆盖平台及其全部团队和项目。
- 团队角色覆盖本团队及其项目，不影响其他团队。
- 项目角色只覆盖当前项目。
- 下级授权不能赋予超出授权人自身范围和权限的能力。

继承只扩大用户可操作的数据范围，不改变资源所有权。团队管理员不能修改平台资源，除非另有平台级授权。

## 3. 内置角色

| 角色 | 绑定范围 | 主要权限 |
|---|---|---|
| PlatformAdmin | 平台 | 全局组织、资源连接密文、权限和策略管理 |
| PlatformOperator | 平台 | 全局查看、诊断、巡检和审批，不管理平台权限 |
| PlatformViewer | 平台 | 全局只读和审计查看 |
| TeamAdmin | 团队 | 团队成员、团队资源、项目及团队策略管理 |
| TeamOperator | 团队 | 团队及项目资源查看、诊断和巡检执行 |
| TeamViewer | 团队 | 团队及其项目只读 |
| ProjectAdmin | 项目 | 项目成员、项目资源和项目策略管理 |
| ProjectOperator | 项目 | 项目诊断、巡检和低风险工具执行 |
| ProjectViewer | 项目 | 项目资源和报告只读 |

平台还应支持自定义角色，但自定义角色只能组合系统定义的权限点，不能创建任意脚本权限。

### 3.1 授权管理边界

- PlatformAdmin 可以在平台及任意下级范围授予角色。
- TeamAdmin 可以在本团队及其项目授予团队级或项目级角色，不能授予平台角色。
- ProjectAdmin 只能在当前项目授予项目级角色。
- 授权人不能授予自己不具备的权限，也不能把角色绑定到自身管辖范围之外。
- 一个用户可以在不同范围拥有多个角色。例如用户可以是 Team A 的 TeamOperator，同时是 Team B 某个项目的 ProjectViewer。

MVP 采用仅允许、无显式拒绝的模型。同一目标上的有效权限取所有适用角色的并集，以保持继承和故障排查简单；如以后增加拒绝规则，必须明确拒绝优先级并提供权限解释器。

## 4. 权限点

权限采用 `domain:action` 命名：

```text
organization:read
team:manage
project:manage
member:grant
resource:read
resource:create
resource:update
resource:delete
resource:use
relation:manage
engine:read
engine:manage
engine:use
provider:read
provider:manage
provider:use
skill:read
skill:manage
skill:execute
expert:read
expert:manage
expert:use
diagnosis:start
diagnosis:read
inspection:manage
inspection:execute
audit:read
```

权限说明：

| 权限 | 含义 |
|---|---|
| `organization:read` | 查看组织、平台和 Scope 信息 |
| `team:manage` | 创建、编辑和停用团队 |
| `project:manage` | 创建、编辑和停用项目 |
| `member:grant` | 管理用户、用户组和角色授权 |
| `resource:read` | 查看资源列表、配置和详情 |
| `resource:create` | 创建资源 |
| `resource:update` | 编辑资源配置 |
| `resource:delete` | 删除或停用资源 |
| `resource:use` | 使用资源执行连接测试或业务调用 |
| `relation:manage` | 管理资源之间的关联关系 |
| `engine:read` / `engine:manage` / `engine:use` | 查看、管理和使用独立 Engine |
| `provider:read` / `provider:manage` / `provider:use` | 查看、管理和使用独立 Provider 及其模型 |
| `skill:read` / `skill:manage` / `skill:execute` | 查看、管理和执行独立 Skill |
| `expert:read` / `expert:manage` / `expert:use` | 查看、管理和使用独立 Expert |
| `diagnosis:start` | 启动 诊断 |
| `diagnosis:read` | 查看诊断记录和结果 |
| `inspection:manage` | 管理巡检策略 |
| `inspection:execute` | 执行巡检 |
| `audit:read` | 查看审计日志 |

`resource:use` 与 `resource:read` 分离。Engine 执行时直接使用有权限的 Provider 和模型；Provider 的地址和凭据仍不向业务请求暴露。

## 5. 授权数据模型

```text
users(id, ...)
groups(id, ...)
group_members(group_id, user_id)
roles(id, name, builtin, scope_levels)
role_permissions(role_id, permission, conditions)
role_bindings(id, subject_type, subject_id, role_id, scope_id)
resource_roles(id, name, builtin)
resource_role_permissions(role_id, permission)
resource_role_bindings(id, subject_type, subject_id, role_id, resource_id)
```

`scope_id` 指向统一 Scope 树。角色绑定、资源、诊断会话和巡检策略使用同一种祖先关系判断，不分别实现三套鉴权逻辑。

资源读取与操作的最终过滤结果是“Scope 角色允许的全部资源”与“资源角色显式允许的资源”的并集。平台、团队和项目观察员默认只能读取自己可见的资源：平台资源向团队和项目可见，团队资源向项目可见；观察员不因可见而自动获得 `resource:use`。只有对具体资源追加 `ResourceViewer`、`ResourceOperator` 或 `ResourceAdmin` 后，主体才获得该资源对应的附加权限。观察员可追加自己可见范围内的资源，包括来自上级 Scope 的资源；服务端要求目标主体在与资源存在祖先/后代关系的 Scope 上拥有对应的 `PlatformViewer`、`TeamViewer` 或 `ProjectViewer`。

管理员和操作员默认具有本级及上级可见资源的读取/使用权限。仅凭项目级角色不能修改团队或平台资源。资源授权仍由具备 `member:grant` 的管理员创建，不能绕过 Scope 边界。

项目拓扑的资源范围限定为当前项目、所属团队和所属平台。即使用户能管理多个项目，也不能将其他项目或其他团队的资源拖入当前项目。组件列表和画布均按此范围过滤。

| 项目拓扑操作 | 所需权限 |
| --- | --- |
| 查看画布 | 项目的 `organization:read`，资源按 `resource:read` 过滤 |
| 拖入已有资源 | 目标项目的 `project:manage` 和资源的 `resource:read` |
| 移动节点、移除共享资源节点 | 目标项目的 `project:manage` |
| 创建或替换应用实例、资源依赖 | 目标项目的 `project:manage` 和相关资源的 `resource:use` |
| 建立资源之间的关系 | 沿用资源关系接口的 `relation:manage` |

项目自身的资源自动显示在拓扑中。拖入共享资源仅记录拓扑成员和位置，二者在同一事务中提交，重复拖入会更新位置。拖入不会改变资源归属、配置或凭据，也不会自动建立应用依赖。替换实例或依赖集合时，服务端会同时检查新旧集合，防止不可见的关联被覆盖。

资源页面的范围选择只筛选可见资源。每条资源的操作取决于当前用户在该资源上的有效权限。切换到项目后，用户仍可管理已获授权的团队或平台资源。编辑和启停要求 `resource:update`，删除和批量勾选要求 `resource:delete`，连接测试要求 `resource:use`。变更资源归属时还要检查目标 Scope 的更新权限，保留原归属时无需额外授权。

鉴权过程：

1. 根据用户和用户组取得全部角色绑定。
2. 判断绑定范围是否是目标资源范围的祖先或自身。
3. 判断角色是否包含所需权限点。
4. 判断资源类型、标签、环境和操作风险等条件。
5. 对敏感操作执行二次校验或审批。

Scope filter 结果支持 Memory、PostgreSQL 和 Redis 缓存，默认使用 PostgreSQL；每次解析先读取 PostgreSQL 的授权 revision，并将 revision 纳入缓存键，因此其他实例发生授权变化后不会命中旧 revision 的结果。缓存读写失败时回源 PostgreSQL 重新计算权限，数据库始终是组织归属和授权事实来源。

## 5.1 T05 管理边界

- 平台管理员可以创建、查看和停用用户；用户创建必须同时写入 Argon2id 凭据，API 不返回密码或密码摘要。
- 组绑定一个 Scope，组成员继承组上的角色绑定；组成员变更会立即改变用户的有效权限。
- 平台、团队和项目管理员只能在自身 `member:grant` 范围内创建或撤销角色绑定。
- 授权人必须同时拥有被授予角色包含的每个权限点，不能把自身没有的权限转授给其他用户或组。
- 用户组、角色绑定和用户状态变更都写入安全审计；审计记录至少包含操作者、动作、目标、Scope、请求 ID、来源 IP、结果和时间。

资源权限和普通范围权限分别缓存。资源权限缓存包含可见范围、直接授权的资源 ID，以及读取和使用权限需要的祖先范围。PostgreSQL 在一条查询中读取当前版本和对应缓存，命中后无需再查资源授权和祖先。资源移动、软删除、恢复或删除会更新授权版本。

授权查询使用 PostgreSQL 中的 `authorization_revision` 单调版本号构造缓存键。影响授权的身份状态、Scope 层级、组状态、成员、角色权限或绑定变化会递增版本号。Memory 使用有界 LRU；PostgreSQL 和 Redis 使用 10 分钟 TTL。缓存未命中或缓存后端故障时回源 PostgreSQL，不复用可能过期的成功结果。

## 6. 数据隔离

- API 查询必须注入授权后的 scope filter，不能先查询全部数据再在内存过滤。
- PostgreSQL 可使用 RLS 作为纵深防御，但应用层仍需显式鉴权。
- 用户不能通过已知资源 ID 访问无权资源。
- 项目可见不等于项目内所有资源可见；列表、按 ID 查询、关系、拓扑和发现记录必须合并执行 Scope 与资源 ID 过滤。
- 诊断会话、巡检结果、证据和审计记录继承目标资源的作用域。
- 包含多个目标的任务，其作用域取所有目标的最近公共祖先，并要求用户对每个目标均有权限。

## 7. 凭据与敏感信息

- 资源连接密文直接保存在所属 `resources` 行，使用 AES-GCM 加密；登录用户密码哈希保存在 `users.password_hash` 中。
- 用户只能通过资源权限使用连接密文，API 不返回资源密文或明文。
- 资源连接密文不能跨资源共享或独立导出；资源更新与密文更新使用同一事务。
- 日志、模型上下文和工具响应进入持久化前执行 Token、密码、连接串等脱敏。
- 资源连接测试、轮换和使用都写入审计日志。

## 8. AI 与工具权限

Skill 声明所需能力和风险级别：

| 风险 | 示例 | 执行规则 |
|---|---|---|
| ReadOnly | 查询日志、指标、Pod 状态 | 有 Skill 执行权限即可 |
| Low | 创建临时诊断任务 | 可按团队策略自动执行 |
| Medium | 重启 Pod、调整副本 | 必须人工审批 |
| High | 删除资源、执行写 SQL | 默认禁止，需特权审批策略 |

LLM 本身无权直接访问基础设施。Skill 是独立领域对象，读取、执行、版本发布和管理分别使用 `skill:read`、`skill:execute`、`skill:manage`；SkillVersion 从属于 Skill，不单独作为授权主体。Expert、Skill Tool 调用和 Runner 执行内核统一经过 Engine；所有调用仍必须经过 OpsSeek Policy Enforcement Point，模型提出的操作参数需要结构化校验。Engine 负责通用编排，不替代 Scope、资源权限、预算、审批和审计。

## 9. 审计要求

审计记录至少包含用户、有效角色、作用域、目标资源、动作、请求 ID、来源 IP、前后摘要、结果和时间。

来源 IP 不直接信任客户端提交的转发头。API 只有在 TCP 直连来源属于 `OPSK_TRUSTED_PROXIES` 时才解析 `X-Forwarded-For` 或 `X-Real-IP`；未配置可信代理时始终使用连接来源。可信范围必须是受控代理节点地址，不能包含普通客户端网段。

模型相关审计还应记录 Provider、模型、Skill 版本、工具调用、Token 用量、脱敏输入摘要、证据 ID、审批人和最终结论。审计日志采用只追加写入策略，并设置独立保留周期。
