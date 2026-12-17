# PostgreSQL First 规约

OpsSeek 平台自身的持久化、授权缓存和异步处理默认只依赖 PostgreSQL。授权缓存也可显式切换到有界进程内 Memory 或 Redis。不得为平台内部功能默认引入 Redis、Kafka/Redpanda、Elasticsearch、MongoDB、独立时序数据库或对象存储服务。NATS JetStream 是一个显式可选的轻量分发后端，只传递作业唤醒消息，不能保存业务真相或替代 PostgreSQL 作业表。

这条规则不限制资源目录接入和诊断用户已有的 Redis、Kafka、S3、Elasticsearch 等外部资源；它们不是 OpsSeek 自身的部署依赖。

## 1. 优先实现

| 需求 | 首选 PostgreSQL 能力 |
| --- | --- |
| 短期共享缓存 | `UNLOGGED` 表、TTL 和可重建数据 |
| 消息队列、任务队列、可靠投递 | Job/Outbox 表、事务、租约与 `FOR UPDATE SKIP LOCKED` |
| 全文检索 | 原生全文检索；需要中文分词时评估 `pg_textsearch` 或兼容扩展 |
| 文档数据 | `jsonb` 和 GIN 索引 |
| 时序数据 | TimescaleDB；不具备该扩展时使用原生分区表和时间索引 |
| 向量检索 | pgvector |
| 二进制对象 | `bytea`；仅在对象大小或吞吐超过数据库边界时评估 S3 |

引入独立中间件前，必须以容量、延迟、隔离或协议语义限制为依据建立 ADR，并说明 PostgreSQL 方案为何不足。

## 领域对象审计字段

支持用户创建或编辑的领域对象记录可空的 `created_by` 和 `updated_by` 用户 ID，并与 `created_at`、`updated_at` 配套。创建时写入 `created_by`；用户编辑时写入 `updated_by`。版本化对象的稳定对象和可编辑版本分别记录审计人。后台刷新、执行过程和系统维护动作不应覆盖最后一位人工编辑者。

这两个字段只用于审计。对象可见性、读取、编辑和执行授权继续由角色绑定及对应的范围或资源权限检查决定，禁止根据创建人或编辑人判断权限。

纯关联表、不可变事件与历史记录、执行记录、队列及租约状态不机械增加这两个字段。不可变关联记录可以保留已有的 `created_by` 来记录关系建立者；若通过删除旧关系并创建新关系完成修改，则无需增加 `updated_by`。

## 2. 当前替代状态

- 授权 Scope filter 默认使用 PostgreSQL 缓存表；也支持进程内 Memory LRU 或 Redis，通过 `OPSK_CACHE_BACKEND` 选择。revision 始终由 PostgreSQL 提供权威失效版本。
- S3/MinIO Repository Bundle 存储由 `repository_bundles.bundle` 的 `bytea` 替代，直接保存原始 Git Bundle，不使用 FlatBuffers。
- 任务与投递由 `inspection_jobs`、`inspection_run_notifications` 等 PostgreSQL 表保存，使用事务、租约和 `FOR UPDATE SKIP LOCKED`。可选 NATS JetStream 仅分发唤醒消息；重复、丢失或重投都由 PostgreSQL 领取逻辑补偿。
- 默认本地部署只启动含 pgvector 的 PostgreSQL；Redis、Redpanda、MinIO 均不是默认 Compose 服务。

Redis 授权缓存、S3-compatible 存储和 NATS JetStream 分发是显式配置的可选后端；启用它们同样需要在部署说明中记录理由。
