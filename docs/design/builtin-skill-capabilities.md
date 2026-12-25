# 内置技能能力清单

这是 I008-R002 与 R006 的实现清单。资源类型使用数据库中的规范值（例如 `Elasticsearch`），技能名称使用标准小写连字符。每种类型与 Application 均有两个内置包：`<type>-diagnosis-builtin` 和 `<type>-inspection-builtin`；资源形态差异写在同一资源层中。

所有平台内置技能均为单文件中文 `SKILL.md`。诊断包使用问题驱动的取证与根因报告结构；巡检包使用固定检查、风险分级和覆盖报告结构。二者都采用“目标与适用范围、安全与执行红线、输入与输出约定、标准执行工作流、判定规则与参考映射、输出报告模板”组织。完整 Schema 和实际别名只从本轮 Tool Catalog 获取。

## 1. 类型、接入与工具来源

| 资源类型 | 内置技能标识 | Direct / 原生能力 | Agent / 动态能力 | 工具与结果的实现来源 |
|---|---|---|---|---|
| Host | host-diagnosis-builtin<br>host-inspection-builtin | Linux 本地/SSH，主机、进程、监听、文件日志 | MCP Host 固定允许列表（含进程监听） | `backend/connector/host_tools.go`、`backend/mcp/engine_tools.go`、`backend/tool/host/` |
| Docker | docker-diagnosis-builtin<br>docker-inspection-builtin | dockerd API；containerd gRPC 有限适配 | MCP Docker 固定允许列表（含容器监听）；仍受 daemon 能力限制 | `backend/connector/docker_tools.go`、`backend/mcp/engine_tools.go`、`backend/tool/docker/` |
| Kubernetes | kubernetes-diagnosis-builtin<br>kubernetes-inspection-builtin | API、工作负载、Pod、事件、日志与 Metrics API | MCP Kubernetes 固定允许列表 | `backend/connector/kubernetes_tools.go`、`backend/tool/kubernetes/` |
| PostgreSQL | postgresql-diagnosis-builtin<br>postgresql-inspection-builtin | 固定诊断与有界只读 SELECT/WITH 查询 | MCP 同名工具目录 | `backend/connector/postgresql_tools.go`、`backend/tool/postgresql/` |
| MySQL | mysql-diagnosis-builtin<br>mysql-inspection-builtin | 固定诊断与有界只读 SELECT/WITH 查询 | MCP 同名工具目录 | `backend/connector/mysql_tools.go`、`backend/tool/mysql/` |
| Oracle | oracle-diagnosis-builtin<br>oracle-inspection-builtin | 固定诊断与有界只读 SELECT/WITH 查询 | MCP 同名工具目录 | `backend/connector/oracle_tools.go`、`backend/tool/oracle/` |
| OceanBase | oceanbase-diagnosis-builtin<br>oceanbase-inspection-builtin | MySQL/Oracle 租户模式诊断与有界只读 SELECT/WITH 查询 | MCP 同名工具目录 | `backend/connector/oceanbase_tools.go`、`backend/tool/oceanbase/` |
| MongoDB | mongodb-diagnosis-builtin<br>mongodb-inspection-builtin | 统计、集合、索引、有限字段采样与受限集合查询 | 发现服务须提供 MongoDB 同名工具；仓库尚无独立 MongoDB MCP 启动程序 | `backend/connector/mongodb_tools.go`、`backend/tool/mongodb/` |
| Redis | redis-diagnosis-builtin<br>redis-inspection-builtin | INFO、慢日志与白名单只读命令 | MCP 同名工具目录 | `backend/connector/redis_tools.go`、`backend/tool/redis/` |
| TongRDS | tongrds-diagnosis-builtin<br>tongrds-inspection-builtin | Redis 兼容协议的健康、内存、客户端、复制、慢日志、键空间与白名单只读命令 | Direct 与同名 MCP 工具目录 | `backend/connector/tongrds_tools.go`、`backend/tool/tongrds/` |
| Nacos | nacos-diagnosis-builtin<br>nacos-inspection-builtin | 服务、实例、配置元数据及内容 | MCP 同名工具目录 | `backend/connector/nacos_tools.go`、`backend/tool/nacos/` |
| Kafka | kafka-diagnosis-builtin<br>kafka-inspection-builtin | 元数据、分区、消费组、积压 | MCP 同名工具目录 | `backend/connector/kafka_tools.go`、`backend/tool/kafka/` |
| RocketMQ | rocketmq-diagnosis-builtin<br>rocketmq-inspection-builtin | NameServer 连通性、Topic、指定 Topic 路由和已配置 Broker 的订阅组 | MCP 同名工具目录 | `backend/connector/rocketmq_tools.go`、`backend/tool/rocketmq/` |
| RabbitMQ | rabbitmq-diagnosis-builtin<br>rabbitmq-inspection-builtin | Management API 有界查询 | MCP 同名工具目录 | `backend/connector/rabbitmq_tools.go`、`backend/tool/rabbitmq/` |
| NATS | nats-diagnosis-builtin<br>nats-inspection-builtin | Core NATS 连通性、服务器信息、可选连接摘要与 JetStream Stream/Consumer | MCP 同名工具目录 | `backend/connector/nats_tools.go`、`backend/tool/nats/` |
| Elasticsearch | elasticsearch-diagnosis-builtin<br>elasticsearch-inspection-builtin | 集群、节点、索引、分片、mapping 与受限 Query DSL 检索 | MCP 同名工具目录 | `backend/connector/elasticsearch_tools.go`、`backend/tool/elasticsearch/` |
| MinIO | minio-diagnosis-builtin<br>minio-inspection-builtin | S3 桶、对象元数据、版本和生命周期 | MCP 同名工具目录 | `backend/connector/minio_tools.go`、`backend/tool/minio/` |
| Repository | repository-diagnosis-builtin<br>repository-inspection-builtin | Git/Bundle 只读固定版本快照 | MCP Repository 目录，接口版本以发现结果为准 | `backend/connector/repository_tools.go`、`backend/tool/repository/` |
| Prometheus | prometheus-diagnosis-builtin<br>prometheus-inspection-builtin | `prometheus_query_metrics`、`prometheus_get_alerts` | 只有发现同名工具才可用 | `backend/connector/engine_tools.go`、`backend/connector/prometheus.go` |
| Loki | loki-diagnosis-builtin<br>loki-inspection-builtin | `loki_query_logs` | 只有发现同名工具才可用 | `backend/connector/engine_tools.go`、`backend/connector/loki.go` |
| MCP | mcp-diagnosis-builtin<br>mcp-inspection-builtin | 不适用 | 运行时发现并授权的工具，无固定静态清单 | `backend/mcp/engine_tools.go`、`backend/mcp/resource_service.go` |
| Artifact | artifact-diagnosis-builtin<br>artifact-inspection-builtin | 无原生仓库检索/制品读取工具 | 无专用 Agent 映射 | 配置关系；可使用已授权运行时、代码库或动态 MCP 的相关证据，但不能虚构制品下载工具 |
| KnowledgeBase | knowledgebase-diagnosis-builtin<br>knowledgebase-inspection-builtin | Engine KnowledgeRetriever：Local 索引、Dify API；Agent 通过 MCP `knowledge_search` 契约 | 知识检索层内部按 KnowledgeBase form 分派，不向模型暴露任意 MCP 工具 | 检索结果提供文档标题、来源地址、片段位置和 Evidence ID |
| Nginx | nginx-diagnosis-builtin<br>nginx-inspection-builtin | `nginx_health`、`nginx_config`、`nginx_logs`、`nginx_stub_status`，Direct 通过 SSH 副本 | 通过关联 MCP Server 使用同名工具 | `backend/connector/webserver.go`、`backend/tool/nginx/` |
| TongHttpServer | tong-http-server-diagnosis-builtin<br>tong-http-server-inspection-builtin | `tonghttpserver_health`、`tonghttpserver_config`、`tonghttpserver_logs`、`tonghttpserver_stub_status`，Direct 通过 SSH 副本 | 通过关联 MCP Server 使用独立同名前缀工具 | `backend/connector/webserver.go`、`backend/tool/tonghttpserver/` |
| Tempo | tempo-diagnosis-builtin<br>tempo-inspection-builtin | `tempo_health`、`tempo_trace` | 发现并授权同名工具后使用 | `backend/connector/engine_tools.go`、`backend/connector/observability_health.go` |
| Jaeger | jaeger-diagnosis-builtin<br>jaeger-inspection-builtin | `jaeger_health`、`jaeger_trace` | 发现并授权同名工具后使用 | `backend/connector/engine_tools.go`、`backend/connector/observability_health.go` |
| Skywalking | skywalking-diagnosis-builtin<br>skywalking-inspection-builtin | `skywalking_health`、`skywalking_trace` | 发现并授权同名工具后使用 | `backend/connector/engine_tools.go`、`backend/connector/observability_health.go` |
| Alertmanager | alertmanager-diagnosis-builtin<br>alertmanager-inspection-builtin | `alertmanager_health`、`alertmanager_get_alerts`，不覆盖静默/抑制/路由/投递 | 发现并授权同名工具后使用 | `backend/connector/engine_tools.go`、`backend/connector/observability_health.go` |

另有 `application-diagnosis-builtin` 与 `application-inspection-builtin`，分别负责应用→实例→运行时、资源绑定和依赖的取证路由，以及应用范围的可重复健康检查；二者都不重复资源工具手册。

内置技能按任务用途拆分，避免同一包同时承担诊断与巡检契约。内置文件的版本元数据包含 `objects` 与 `tags`，前者筛选当前授权对象，后者的“诊断”或“巡检”主用途决定自动选择池，其余标签再结合问题排序。`objects` 可以包含具体 MCP 实例的稳定标识 `MCP·<资源ID>`，多个对象按“或”匹配。只有数据库来源为 `built-in` 的技能参与通用自动选择；用户技能仅在精确绑定的 MCP 已进入上下文时作为实例候选预加载。诊断、子智能体和巡检共用此规则，详见 [技能激活](skills-and-experts.md#7-技能激活)。

## 2. 接入共同边界

- 内置技能将操作方法、工具用途、参数来源、结果含义和调查边界直接写入单一中文 `SKILL.md`；不再保留 `references/tools.md`。工具名、输入 Schema、输出契约仍以已注册的 Tool Catalog 为准，技能不复制整份 Schema。
- 模型看到的是绑定资源后的业务参数 Schema，不是独立 MCP 服务的全部连接参数。Direct 与 Agent 均由适配器注入资源凭据，不要求模型提供密码或连接令牌。
- Agent 的工具必须同时存在于远端发现结果、资源类型允许列表和本次授权中；“程序支持该工具”不代表某一远端已部署它。动态 MCP 元数据也不证明工具只读。
- 工具别名、冲突消解后的实际名称及 Schema 以本次 Engine 目录为准；技能正文中的稳定业务名用于定位，不可跳过目录直接调用。
- `allowed-tools` 不是授权。内置资源技能不把潜在工具目录写成静态白名单，避免阻断按关系继续取证或误授予能力。
- 不执行技能脚本，不增加 shell、SQL 任意执行或未批准的资源适配器；数据库查询均受具体资源工具的语法、事务、结果上限和凭据权限约束。

## 3. 各类参数与结果语义

### 运行时

- Host：`host_info`、`host_metrics`、`host_processes`、`host_process_listeners`、`host_file_logs`、`host_health`。进程使用已知 PID 或 `keyword` 表达式定位，默认最多 20、上限 100；监听工具需要具体 PID。`sample_seconds` 最大 10。日志 `path` 必须为普通文件路径，输出最多 200 行；`stdout` 不等于宿主文件，无法通过文件日志工具抓取任意进程输出。结果类型在 `backend/tool/host/contract.go`，带采集时间、目标与实际字段。
- Docker：`docker_info/images/containers/container_inspect/container_listeners/container_stats/container_logs/container_file`。`container_id` 仅实际容器 ID，名称放 `container_name`；平台 UUID 不可冒充容器 ID。日志有 tail、时间、keyword，最终有界输出；文件最大 1 MiB。containerd 当前仅注册 info/images/containers/inspect；不承诺日志、文件、统计和监听功能，不通过读取宿主文件补齐。结果 DTO 在 `backend/tool/docker/dto.go`，引擎信息不是容器状态。
- Kubernetes：先用 `kubernetes_workload_pods` 将工作负载定位到 Pod，再按问题选择 Pod 状态、日志、指标。支持 Deployment/StatefulSet/DaemonSet 及 CafeDeployment；CRD 以发现结果为准。列表使用 `namespace`、`filters`、`limit`、`continue`，上限 500；名称查询使用 `object_name`。Pod/Node 指标层级不同，Metrics API 缺失不是资源用量为零。配置端口不是操作系统实测监听端口；Pod 文件工具可能需要 exec 权限和容器内命令，不能因只读目的忽略权限要求。

### 数据库

连接默认库是诊断账户的入口，应用绑定库是业务目标；两者不同不是配置错误。目标库/Service/SID 由 `engine.DatabaseConnectionTarget` 解析，账户仍来自资源凭据；多应用目标冲突必须先缩小目标，不能回退默认库冒充业务查询。统计可能是实例/租户范围，不能直接归因于一个应用。

- 关系库：health/database_info 定位；connection_stats/active_queries/lock_waits 检查并发和阻塞；slow_queries 查询历史聚合；tables/table_columns/table_structure 读取结构。`schema` 与 `table` 要来自绑定或发现。`*_query` 接受按方言检查的单条只读 SELECT/WITH，以及 PostgreSQL/MySQL 支持的受限 SHOW；允许普通注释和末尾一个分号，不允许写入、锁、可执行注释、多语句或未知函数。最多返回 500 行和 256 KiB，且建立只读事务；Oracle 驱动使用事务内的 `SET TRANSACTION READ ONLY`，设置失败即停止。凭据仍应使用数据库侧只读角色；具体支持边界见 [查询保护](intelligent-inspection-v2.md#查询保护)。慢查询 `limit`、`min_total_ms` 的单位和限制以 Schema 为准。共享结果在 `backend/tool/relational/diagnostics.go`：`available/reason`、`capacity_known`、`queries/waits`、`total_exec_ms/mean_exec_ms` 等。`available=false` 不是“没有慢查询”；容量未知不能报告使用率为 0。
- PostgreSQL：Schema 与数据库不同；可通过 table_schema_lookup 定位同名表，不能固定假定 public。慢查询依赖 pg_stat_statements；explain 为受限 SELECT 计划，不执行 ANALYZE。vacuum 工具读取配置/统计，不执行 VACUUM。
- MySQL：schema 对应库名；慢查询依赖可用的 performance_schema 统计，累积计数不是瞬时速率。`mysql_query` 仅用于已确认对象的有界只读数据读取，不是任意 SQL 入口。
- Oracle：Service Name/SID 是连接定位符，schema 是对象 owner；动态视图需要相应权限，SQL 游标累计耗时不等于本次调用耗时。
- OceanBase：先识别 MySQL/Oracle 租户模式；SQL Audit、进程及锁视图依版本/权限而异。慢查询是最近 30 分钟 SQL ID 聚合，不承诺完整历史；兼容模式不等于上游数据库所有视图都可用。
- MongoDB：`mongodb_health/database_info/collections/collection_stats/indexes/collection_schema/mongodb_query`。集合字段来自绑定或已返回列表；`mongodb_query` 仅为指定集合的有界 find，支持 filter/projection/sort/limit，不提供任意命令。schema 是有界顶层样本推断，结果 `sample_size/fields[].types/count` 不能视为完整 Schema。auth_source 是认证库，不等于业务 database；无慢查询或连接统计工具时明确缺口。
- Redis：`redis_health`、`redis_memory`、`redis_clients`、`redis_replication`、`redis_slowlog`、`redis_database_info`、`redis_query`。database 是逻辑编号，INFO/内存/复制常为实例级；不把整体数据算作该应用专属占用。`redis_query` 仅允许白名单读取命令及有界范围，不扫描全量键、不执行 Lua。slowlog 是有界最近记录。
- TongRDS：`tongrds_health`、`tongrds_memory`、`tongrds_clients`、`tongrds_replication`、`tongrds_slowlog`、`tongrds_database_info`、`tongrds_query`。它使用 Redis 兼容协议，但工具名称保持 TongRDS 前缀；`tongrds_query` 仅允许与 Redis 相同的白名单读取命令及有界范围，不扫描全量键、不执行 Lua。

### 微服务、检索与对象存储

- Nacos：namespaces→services/service_instances 或 configs/config_detail。使用 namespace_id（不是显示名）、group_name、service_name 或 data_id；列表 page/page_size。JSONOutput.data 保留服务原始结构，配置内容可能含敏感信息。注册健康状态不是端到端请求成功。
- Kafka：health/brokers/topics/consumer_groups/consumer_lag/cluster_info/topic_partitions。分区查询必须指定 topic；积压 limit 最大 1000。返回 group/topic/partition/current_offset/end_offset/lag，应先比较分区，再结合消费者状态；不消费或提交消息，不重置 offset。当前积压工具并不提供应用专属筛选参数。
- RocketMQ：health/topics/topic_routes/subscription_groups。Direct 通过 NameServer 读取元数据，订阅组查询必须额外配置 Broker 地址；未配置时明确为未覆盖。结果仅反映 NameServer/Broker 的只读管理数据，不代表消息投递、消费积压或端到端可用性；不发送或消费消息，也不创建、删除 Topic 或订阅组。
- RabbitMQ：health/overview/nodes/queues/exchanges/connections/channels/consumers/vhosts。当前工具业务入参为空，结果是有界 Management API 数据，不假设存在 vhost/queue 服务端筛选。应用目标在返回结果内匹配并报告截断；不能发布/消费消息、删除队列或修改绑定。
- NATS：health/server_info/connections/jetstream_status/streams/stream_info/consumers/consumer_info。Core NATS 可单独通过 health 验证连通性；没有启用 JetStream 时在结果中明确标记为不可用，而不是将连接判定为失败。connections 依赖单独配置的 HTTP 监控端点；Stream 和 Consumer 工具需要精确名称且结果有界，不发布或消费消息、不创建或删除 JetStream 对象。
- Elasticsearch：health/cluster_info/nodes/indices/shards/settings/index_mapping/query；mapping 和 query 均需精确 `index`。`elasticsearch_query` 仅支持有界 Query DSL 检索，要求 query 对象，禁止通配索引、脚本和运行时映射，最多返回 500 个文档和 256 KiB。索引统计不是检索结果；yellow 不等于集群不可读，要核对主副本分配。HTTP 原始 JSON/数组按实际返回解释。
- MinIO：health/buckets/bucket_objects/object_stat/bucket_versioning/bucket_lifecycle。桶和对象分别用 bucket/object，列表 prefix/limit；对象清单是有界结果，没有通用 continuation 参数，不承诺完整。返回 ObjectInfo 包含 key/size/last_modified/etag/version_id 等，不读取对象正文或修改生命周期。

### 仓库、监控与动态扩展

- Repository：branches/status/metadata 定位快照，tree/file/search 按需查询。`repository_path` 是仓库相对目录，可省略代表根；不是平台资源 ID。绑定 directory、branch、commit_id 由服务解析。树/搜索使用 start_offset/page_size，文件使用 byte_offset/max_bytes；跟随 next_offset，只有 done 且 search.complete 为真才算读完。报告 pinned revision、范围与截断；源码事实不能冒充线上事实。
- Prometheus：`prometheus_query_metrics` 必填 query/start/end/step_seconds；时间是 RFC3339，步长秒；结果 Evidence.data 保留 Prometheus envelope，summary 含 result_type/series_count。计数器需按窗口求速率，单位由指标定义，空序列不等于零。`prometheus_get_alerts` 当前不实际按 active_only 过滤，不能承诺参数效果。
- Loki：`loki_query_logs` 必填 query/start/end/limit；RFC3339 时间由适配器转为纳秒，不能将毫秒数直接填入。结果 Evidence 含 source_resource_id/collected_at/window/summary/data/partial，日志按 backward 返回；limit 是条目上限，不是完整日志承诺。先按绑定标签缩小范围，不猜应用标签名。
- Tempo / Jaeger / Skywalking：`*_trace` 按 Trace ID 查询链路。Tempo 和 Jaeger 使用资源 API，Skywalking 使用 GraphQL 适配器。健康工具只证明端点可连接，链路结果仍受采样、权限、时间和服务端返回限制。
- Alertmanager：`alertmanager_get_alerts` 读取 `/api/v2/alerts` 的当前告警。它不覆盖静默、抑制、路由和通知投递，Prometheus 告警只能作为交叉证据。
- MCP：使用运行时发现的 schema、描述及本次策略，结果可能是 content/structuredContent 或业务 JSON；没有固定输出 Schema。发现失败、空工具目录、工具执行失败分别说明。远端写操作不因“诊断”名称自动获授权。

## 4. 旧提示词归属

| 当前来源 | 保留或迁移目的地 | 切换时机 |
|---|---|---|
| `backend/diagnosis/response_contract.go` 的通用诊断规则 | 保留运行层：证据、安全、历史、自然进度、输出格式 | 不包装成可选技能 |
| 同文件应用诊断段 | `application-diagnosis-builtin/SKILL.md`：对象层级、绑定和按问题取证 | R004 接通激活后移除硬编码入口，避免过渡期丢能力 |
| 同文件仓库诊断段 | `repository-diagnosis-builtin/SKILL.md`：固定版本、相对路径和源码边界 | 同上 |
| `backend/diagnosis/scope_tools.go` | 参数 Schema/可信范围约束留工具层，项目调查组织由通用诊断契约与自动上下文技能承担 | R004/R005，不复制到每个资源技能 |
| SQL 中旧简短技能正文及 Go definitions | R001 已删除；后续仅嵌入标准包并按内容摘要安装 | R002；不会从 SQL 再写第二份正文 |
| Engine 预算、取消、子智能体结果 Schema | 保留执行协议 | 不迁入可覆盖技能 |

## 5. 验证约束

内置包必须由标准解析器逐包检查；工具参考应从真实注册路径采集，更新文档后比较 Schema 漂移。捕获目录只注册闭包，不调用工具或读取现场凭据。结果结构没有统一 Schema 时保留实际业务类型说明，不自动生成虚假的标准结果。

Agent 缺口、运行时能力差异及无原生类型应在技能中可见。安装只更新平台内置来源，遇到同标识用户对象应报冲突，不覆盖；重复安装同摘要不得增版本，变更新增版本且保留历史。
