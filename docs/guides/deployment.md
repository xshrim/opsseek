# 部署指南

## 1. 制品

使用根目录 Makefile 构建，Compose 不负责 build：

默认使用 `deploy/Dockerfile`：先在本地构建制品，再复制到精简运行镜像；Docker 内不安装源码依赖、不执行编译，也不携带 Go/Node 工具链。后端使用 Alpine，仅安装 CA 证书，以非 root 用户运行；Git 仓库、Bundle 与 SSH 均由 Go 库处理，运行镜像不包含 Git 或 OpenSSH。前端使用 Nginx Alpine Slim，提供静态文件和 API 代理。本地需准备 Go、Node 和前端依赖（首次执行 `make deps`）。

代码仓库支持 HTTPS 用户名/访问令牌，以及 SSH 密码、默认私钥或 SSH Agent；SSH 连接必须提供可信 `known_hosts`。容器使用 SSH 仓库时，须只读挂载对应凭据至 `/home/nonroot/.ssh`，或显式挂载 Agent socket。不会执行 `GIT_SSH_COMMAND`、Git hooks、外部凭据助手或 SSH `ProxyCommand`；需要这些外部程序的部署应改用可直连地址。Bundle 支持 SHA-1 格式的 v2/v3 全量与增量上传；SHA-256 或不支持的 Bundle capability 会明确报错。诊断正则检索使用 Go 正则语法，不支持反向引用和环视。

```bash
# 运行发布前检查
make quality
# 构建 Server、Worker、Scheduler、Frontend、App 五个服务镜像
make image IMAGE_REPOSITORY=registry.example.com/opsseek IMAGE_TAG=v0.1.0
# 保留的生产多阶段链路：在容器内完成依赖安装、源码编译和打包
make image DOCKERFILE=deploy/Dockerfile.prd IMAGE_REPOSITORY=registry.example.com/opsseek IMAGE_TAG=v0.1.0
```

`*-image` 和 `mcp-image` 均支持上述 `DOCKERFILE` 选择。快速链路自动使用 `GOOS=linux`、`CGO_ENABLED=0`；默认架构为宿主机架构，跨架构时必须让 `GOARCH` 与 Docker 的目标平台一致。直接执行 `docker build -f deploy/Dockerfile` 前，需自行准备对应的 Linux 二进制及 `frontend/dist`。快速链路仅传入制品和 Nginx 配置，生产链路继续使用根目录 `.dockerignore` 排除本地制品。

生成五个同版本镜像：

```text
opsseek-server        # 非嵌入前端的 API
opsseek-worker     # 与 server 相同二进制，默认 worker 角色
opsseek-scheduler  # 与 server 相同二进制，默认 scheduler 角色
opsseek-frontend   # Nginx 静态前端
opsseek-app        # 嵌入前端的单进程服务
```

发布应记录每个镜像 digest，不使用 `latest`。构建阶段不读取运行时 Secret。

所有角色只有一个源码入口 `backend/cmd/server`。`OPSK_SERVICE_ROLES` 支持 `server`（HTTP/API 与诊断）、`scheduler`（到期调度）和 `worker`（巡检执行与通知），多个角色用逗号分隔并允许两侧空格；为空或未设置时默认三者全开。未知角色与空列表项使启动失败，重复角色去重。`server` 比 `master/controller` 更准确，不表示主从或控制面选主。App 与 Server 的区别仅为是否嵌入前端，不是执行能力差异；两者都支持任意角色组合。

```dotenv
OPSK_SERVICE_ROLES=server,scheduler,worker
```

Compose 显式固定 server/scheduler/worker 服务的单角色，App 固定全角色，不被根 `.env` 中的全角色配置意外覆盖。角色镜像名称仅便于发布，worker/scheduler 镜像继承 Server 制品，不维护独立程序；也可直接复用同一镜像并覆盖角色变量。不要同时运行 App 全角色和拆分 Server 占用同一宿主端口。拆分时各进程使用同一个业务库、同一加密密钥、同一个可访问的仓库存储；Worker 必须具备实际资源网络、凭据和 socket 访问能力。

Compose 使用根目录 `.env` 作为配置源。`make env` 每次都会把根目录的 `.env` 和 `.env.example` 强制复制到 `deploy/compose/`，确保两处文件同步。模板列出全部支持的变量及说明，实际 `.env` 只保留需要覆盖默认值的项目。Compose 不使用 `env_file`，每个服务在自己的 `environment` 列表中只声明所需变量，未设置的变量不会注入容器，由后端配置默认值处理。Scheduler 不接收资源密钥和 S3 凭据。Server、Worker、Scheduler 和 App 的内部监听端口与宿主映射端口统一使用 `OPSK_LISTEN_PORT`，避免端口配置分裂。内置 PostgreSQL 使用 Compose DNS 的 `postgres:5432`，需要外部数据库时通过 `.env` 覆盖；遥测地址也只在 `.env` 显式设置后注入。独立 Nginx 前端仍使用 `/opsseek` 路径，自定义路径优先采用 App 或同时调整 Nginx 配置。

授权缓存通过 `OPSK_CACHE_BACKEND` 选择 `memory`、`postgres` 或 `redis`，默认 `postgres`。选择 Redis 时还需为 Server/App/Worker 设置 `OPSK_REDIS_URL`；Helm 部署通过 `existingSecret` 提供该变量，并按 Redis 地址设置 `networkPolicy.redisCIDR` 和 `networkPolicy.redisPort`。

注意：此前未透传的 `OPSK_CREDENTIAL_KEY` 现在会生效。已有容器若一直使用默认开发密钥，不可在重启时随意换成新密钥，否则旧凭据无法解密。首次部署生产环境应设置并妥善保存稳定密钥。`local` 仓库存储还需要自行为 Server/App/Worker 挂载同一可读写目录（UID 65532）；只设置目录变量不会自动共享容器磁盘，默认 PostgreSQL 存储无需额外卷。

MCP 制品与服务制品分开构建，不会被 `make build` 或 `make image` 隐式带入：

```bash
# 构建 Docker、Host、Kubernetes、NATS MCP 二进制
make mcp-build
# 只构建一个 MCP 镜像
make docker-mcp-image IMAGE_REPOSITORY=registry.example.com/opsseek IMAGE_TAG=v0.1.0
# 构建四个 MCP 镜像
make mcp-image IMAGE_REPOSITORY=registry.example.com/opsseek IMAGE_TAG=v0.1.0
```

对应镜像为 `opsseek-docker-mcp`、`opsseek-host-mcp`、`opsseek-kubernetes-mcp`、`opsseek-nats-mcp`。它们默认分别监听 `8811`、`8813`、`8812`、`8819`，运行时必须单独提供 Bearer Token 和所需访问能力。Docker MCP 需要显式挂载可访问的 Docker socket；Host MCP 在容器中只会观察容器自身，除非按部署边界额外挂载主机资源；Kubernetes MCP 需要提供集群网络和凭据；NATS MCP 需要提供目标 NATS 网络可达性及其 `NATS_MCP_*` 连接变量。不要把这些高权限挂载、连接凭据或令牌写入镜像。

## 2. Compose

准备根目录 `.env`，然后启动默认单进程模式：

```bash
make env
make app-image
# 直接使用 Compose 时，为非 root 服务加入宿主机 Docker Socket 所属组
export DOCKER_SOCKET_GID=$(stat -c '%g' /var/run/docker.sock)
docker compose -f deploy/compose/docker-compose.yml --env-file deploy/compose/.env \
  up -d --wait --wait-timeout 180 postgres app
```

拆分服务模式：

```bash
make server-up
make worker-up
make scheduler-up
make frontend-up
```

默认 `OPSK_MQ_BACKEND=postgres`，诊断、巡检、Workflow、通知和知识索引统一通过 PostgreSQL 任务队列派发。需要 NATS 时设置 `OPSK_MQ_BACKEND=nats`、`OPSK_NATS_URL` 和唯一的 `OPSK_NATS_PREFIX`，并提供外部 NATS JetStream 服务。内置 Compose 不再启动 NATS 容器。`memory` 后端仅用于单进程，测试也必须遵循显式后端配置。生产和测试未设置该变量时均使用 PostgreSQL，不自动降级。

业务记录、执行租约、消息、重试和结果始终保存在 PostgreSQL。发布器每秒补齐待执行任务，消息采用至少一次投递。`OPSK_MQ_POLL_INTERVAL` 默认 `1s`，控制空队列领取与失败重试循环的间隔。`OPSK_ENGINE_MAX_CONCURRENCY` 默认 `16`，限制每个执行副本同时执行的完整任务树数量，三个各配置为 16 的执行副本合计容量为 48。排队不消耗执行超时。Helm 分别通过 `messageQueue.backend`、`messageQueue.pollInterval` 和 `engine.maxConcurrency` 设置这些值。

`OPSK_NATS_PREFIX` 决定 Stream、Subject 和 durable consumer 的命名，内置 Compose 使用 `opsseek`，接入共享外部 NATS 时为每个部署设置唯一前缀。Helm 默认从 release fullname 派生该前缀。所有副本需连接同一业务数据库和同一消息后端，缓存后端由 `OPSK_CACHE_BACKEND` 独立配置。

`server`、`worker`、`scheduler`、`frontend` 属于 `svc` profile；`app` 为默认服务。服务不使用 `condition`，程序自身负责依赖重试。Compose 文件只引用镜像，不包含 `build`。每个 Go 角色进程均监听健康端口（默认 8080）；后台单角色只暴露健康接口，不开放业务 API/页面，Compose 不向宿主机发布它们的端口。

App/Server/Worker 始终挂载宿主机 `/var/run/docker.sock`；宿主机存在 `/run/containerd/containerd.sock` 时，`make up`、`make app-up` 和 `make server-up` 还会自动加载 `docker-compose.containerd.yml`，并将 containerd Socket 的 GID 设为容器主组，无需 root 或重复的 supplementary group。直接使用 Compose 时，需要在基础文件后追加 `-f deploy/compose/docker-compose.containerd.yml`，并导出 `CONTAINERD_SOCKET_GID=$(stat -c '%g' /run/containerd/containerd.sock)`。连接测试时，请确认资源选择了 `containerd`、地址与容器内挂载路径一致，并填写实际 containerd namespace（常见为 `k8s.io`）。Unix socket 是 gRPC 通道，不能用 `cat` 验证；权限错误可能表现为 gRPC 重试直至连接超时。可在宿主机用 `stat -c '%A %u:%g %n' /run/containerd/containerd.sock` 查看权限。只有 Docker 的环境不加载该 override，因此不要求安装 containerd。

Docker socket 访问权限基本等同于宿主机管理员权限，仅向可信服务开放；它不只是只读监控接口。

停止和清理：

```bash
make down       # 停止 PostgreSQL 和 App
make clean      # 删除 Compose 数据卷
```

## 3. Helm

生产部署使用 `deploy/helm/opsseek`。默认只创建一个 Server 工作负载，使用嵌入前端的 `opsseek-app`，角色为 `server,scheduler,worker`。拆分部署时仍复用同一 App 镜像和入口，只有角色变量不同；所有角色均有启动、存活、就绪探针。后台探针端口无需公开 Service。

```yaml
server:
  roles: server
  replicas: 2
worker:
  enabled: true
  roles: worker
  replicas: 2
scheduler:
  enabled: true
  roles: scheduler
  replicas: 1
nats:
  enabled: true
messageQueue:
  backend: nats
```

调度复用 PostgreSQL advisory lock 与运行幂等键；Worker 使用现有租约、心跳和 `SKIP LOCKED` 领取。全角色多副本不会另起第二套业务逻辑；共享存储、权限和模型配额仍需按实际容量配置。Chart 默认一副本不代表高可用，PDB 默认最少可用一副本会阻止主动驱逐最后一个实例。

创建运行时 Secret（示例值不要提交）：

```bash
kubectl -n opsseek create secret generic opsseek-runtime \
  --from-literal=OPSK_DB_HOST='<database-host:5432>' \
  --from-literal=OPSK_DB_NAME='opsseek' \
  --from-literal=OPSK_DB_USER='<application-user>' \
  --from-literal=OPSK_DB_PASSWORD='<application-password>' \
  --from-literal=OPSK_CREDENTIAL_KEY='<32-byte-or-base64-key>'
```

准备 values：

```yaml
image:
  repository: registry.example.com/opsseek
  digest: sha256:<digest>
basePath: /opsseek
existingSecret: opsseek-runtime
ingress:
  enabled: true
  host: ops.example.com
  tlsSecretName: opsseek-tls
```

部署和验证：

```bash
helm lint deploy/helm/opsseek
helm upgrade --install opsseek deploy/helm/opsseek \
  --namespace opsseek --create-namespace --atomic --timeout 15m \
  -f production-values.yaml
kubectl -n opsseek wait --for=condition=available \
  deployment/opsseek-opsseek-server --timeout=5m
curl --fail --silent https://ops.example.com/opsseek/health/ready
```

## 4. 迁移与权限

本次更名不兼容旧部署：数据库和账号默认改为 `opsseek`，访问前缀改为 `/opsseek`，镜像、容器、二进制和 Helm Chart 均使用新名称；环境变量名仍使用 `OPSK_`。请使用新数据库初始化，不要将旧迁移记录直接交给新版本；开发环境默认凭据加密密钥也已更换，旧密文不能直接复用。更名前的数据应单独备份，需要保留的业务配置须重新导入并填写凭据。

所有角色在运行循环和监听端口前自动迁移，并通过 PostgreSQL advisory lock 防止并发执行；单独先启动 Scheduler/Worker 也可初始化空库。运行账号只需要本平台业务数据库的迁移权限，不需要 PostgreSQL 实例级超级用户权限，也不需要独立 Migration Job。

`backend/migrations/sql/0001_initial.sql` 定义初始结构与内置数据。新库按版本顺序执行基线和后续增量，已有匹配基线的数据库仅执行未应用的版本。旧增量和回退脚本已清理，历史版本可从 Git 查阅。此基线收敛不提供旧库自动升级；已有库必须先备份，再另行迁移或经确认重建。迁移器仍校验已执行版本的名称与校验和，不要手工删除迁移记录或修改校验和来强行启动。

以后正式部署的结构演进应采用前向兼容的 Expand/Contract 方式。建议发布顺序为（同版空库部署不依赖该启动顺序）：

1. 发布 Server/App，等待迁移和 readiness 成功。
2. 发布 Worker 和 Scheduler。
3. 验证登录、只读资源、诊断、巡检和通知。

迁移失败时停止发布；不要在生产环境执行反向迁移。

应用关联数据库时，资源中的数据库名是默认连接库，关联中的数据库名是本次应用诊断的业务目标。Direct 和 Agent 均使用资源保存的诊断凭据连接业务目标，不改写资源默认值；关联中的应用用户名不是登录凭据。无需在关联中重复保存密码：诊断账号需具备目标库的连接、统计及所需对象的只读权限，失败时不会静默退回默认库。同一资源关联不同业务目标时，先选定一个应用再诊断。数据库统计仍以工具实际支持的数据库或实例范围为准，不等同于应用独占统计。

## 5. 回滚

1. 保留当前和目标镜像 digest、Chart 版本及数据库备份校验和。
2. 应用失败时回滚到与当前 Schema 兼容的旧镜像。
3. Schema 不兼容时前滚修复，不执行 `down` migration。
4. 回滚后检查 readiness、任务租约、通知幂等和错误率。

完整故障处置见 [runbooks/](../runbooks/)。

## 6. 后台健康与退出

`/opsseek/health/ready` 的 `checks.background.details` 返回本进程的模块状态和数据库全局队列积压：`running/busy/last_started/last_completed/last_success/failed`，以及巡检/通知队列的 queued、leased、failed 和最早到期积压秒数。只暴露运行统计，不返回任务内容、凭据和原始后台错误。循环失败、停止或超过允许执行时间未更新时，就绪返回 503；成功重试后恢复。健康入口不要求登录，应限制网络可达范围。

每个角色进程通过 OTLP 导出 `opsseek.background.running`、`opsseek.background.failed`、`opsseek.background.last_success`（最近成功 Unix 秒）、`opsseek.background.queue`（队列/状态标签）和 `opsseek.background.queue.oldest_age`。最近调度时间看 scheduler 模块；队列监测独立每 15 秒采样，不被长巡检阻塞。进程状态是本地的，不冒充其他节点在线；拆分部署应采集全部角色，针对指标缺失、最近调度超时、失败及积压持续增长设告警。没有配置 OTLP 时仍可查就绪详情。HTTP 存活只说明进程能响应，不能单独代表任务正常。

指标资源带唯一的 `service.instance.id`，多副本应按实例判断存活；队列统计是全库快照，多副本聚合不要重复求和。`last_success` 是最近一次成功轮询时间（包括空队列），不代表最近完成了一次业务巡检。Chart 保持根文件系统只读，并给 `/tmp` 提供临时卷，用于代码库解包等运行操作。

收到 SIGTERM/SIGINT 时停止领取新任务并取消后台执行，HTTP 优雅关闭和后台循环等待分别受 `OPSK_SHUTDOWN_TIMEOUT` 限制，部署终止宽限期需额外留出数据收尾时间。后台循环退出后再关闭消息连接和数据库连接。执行中断使用独立的可恢复原因，不将进程退出当作用户取消，未完成任务在传输与业务租约到期后由其他副本重新领取。通知与知识索引有独立消费者，Agent 长任务不会占用其消费循环。业务状态与租约防止并行执行，但重试可能重复外部操作，工具和外部系统仍需提供幂等保障。

### 历史保留配置

Compose 的 scheduler 和 app 服务及 Helm 的 `historyRetention` 支持配置过期数据清理。默认关闭。升级到 0038 后按[清理手册](../runbooks/task-recovery.md#历史清理)预演并核对保留边界。
