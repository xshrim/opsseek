// Package toolcatalog exposes the protocol-neutral documentation for built-in
// tools. Connection adapters consume these contracts but do not own them.
package toolcatalog

import (
	"encoding/json"
	"strings"
	"sync"

	resourcetool "opsseek/backend/tool"
	"opsseek/backend/tool/elasticsearch"
	"opsseek/backend/tool/host"
	"opsseek/backend/tool/kafka"
	"opsseek/backend/tool/kubernetes"
	"opsseek/backend/tool/minio"
	"opsseek/backend/tool/mongodb"
	"opsseek/backend/tool/mysql"
	"opsseek/backend/tool/nacos"
	"opsseek/backend/tool/nats"
	"opsseek/backend/tool/nginx"
	"opsseek/backend/tool/oceanbase"
	"opsseek/backend/tool/oracle"
	"opsseek/backend/tool/postgresql"
	"opsseek/backend/tool/rabbitmq"
	"opsseek/backend/tool/redis"
	"opsseek/backend/tool/repository"
	"opsseek/backend/tool/rocketmq"
	"opsseek/backend/tool/tonghttpserver"
	"opsseek/backend/tool/tongrds"
)

type Tool = resourcetool.Definition

type Group struct {
	Object string `json:"object"`
	Tools  []Tool `json:"tools"`
}

func catalogTool(object, name, short string, schema json.RawMessage) Tool {
	schema = DocumentInputSchema(schema)
	return Tool{
		Name: name, ShortDescription: shortToolDescription(short),
		Description: resourcetool.StandardDescription(short),
		InputSchema: schema, ReadOnly: true,
	}
}

func LookupObject(kind, name string) (Tool, bool) {
	ensureToolContracts()
	groupName := objectName(kind)

	item, ok := toolContracts.byGroup[groupName][name]
	return cloneTool(item), ok
}

func Lookup(name string) (Tool, bool) {
	ensureToolContracts()
	item, ok := toolContracts.byName[name]
	return cloneTool(item), ok
}

// HealthToolName returns the canonical health probe exposed by a resource
// tool set. Direct and Agent verification use this same contract.
func HealthToolName(kind string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "host":
		return "host_health", true
	case "docker":
		return "docker_health", true
	case "kubernetes":
		return "kubernetes_health", true
	case "nacos":
		return "nacos_health", true
	case "postgresql":
		return "postgresql_health", true
	case "mysql":
		return "mysql_health", true
	case "oracle":
		return "oracle_health", true
	case "oceanbase":
		return "oceanbase_health", true
	case "redis":
		return "redis_health", true
	case "tongrds":
		return "tongrds_health", true
	case "mongodb":
		return "mongodb_health", true
	case "kafka":
		return "kafka_health", true
	case "artifact":
		return "artifact_health", true
	case "nginx":
		return nginx.Health, true
	case "tonghttpserver":
		return tonghttpserver.Health, true
	case "rocketmq":
		return "rocketmq_health", true
	case "rabbitmq":
		return "rabbitmq_health", true
	case "nats":
		return "nats_health", true
	case "elasticsearch":
		return "elasticsearch_health", true
	case "minio":
		return "minio_health", true
	case "prometheus":
		return "prometheus_health", true
	case "loki":
		return "loki_health", true
	case "tempo":
		return "tempo_health", true
	case "jaeger":
		return "jaeger_health", true
	case "skywalking":
		return "skywalking_health", true
	case "alertmanager":
		return "alertmanager_health", true
	default:
		return "", false
	}
}

var toolContracts struct {
	sync.Once
	groups  []Group
	byGroup map[string]map[string]Tool
	byName  map[string]Tool
}

func cloneTool(item Tool) Tool {
	item.InputSchema = append(json.RawMessage(nil), item.InputSchema...)
	return item
}

func ensureToolContracts() {
	toolContracts.Do(func() {
		toolContracts.groups = buildToolCatalog()
		toolContracts.byGroup = make(map[string]map[string]Tool, len(toolContracts.groups))
		toolContracts.byName = make(map[string]Tool)
		for _, group := range toolContracts.groups {
			toolContracts.byGroup[group.Object] = make(map[string]Tool, len(group.Tools))
			for _, item := range group.Tools {
				toolContracts.byGroup[group.Object][item.Name] = item
				toolContracts.byName[item.Name] = item
			}
		}
	})
}

func List() []Group {
	ensureToolContracts()
	groups := make([]Group, len(toolContracts.groups))
	for i, group := range toolContracts.groups {
		groups[i] = Group{Object: group.Object, Tools: make([]Tool, len(group.Tools))}
		for j, item := range group.Tools {
			groups[i].Tools[j] = cloneTool(item)
		}
	}
	return groups
}

func objectName(kind string) string {
	switch kind {
	case "Repository":
		return "代码库"
	}
	return kind
}
func ListObject(object string) []Tool {
	object = objectName(object)
	ensureToolContracts()
	for _, group := range toolContracts.groups {
		if group.Object == strings.TrimSpace(object) {
			items := make([]Tool, len(group.Tools))
			for i, item := range group.Tools {
				items[i] = cloneTool(item)
			}
			return items
		}
	}
	return nil
}

func shortToolDescription(description string) string {
	description = strings.TrimSpace(description)
	if end := strings.IndexAny(description, ".。！？!?\n"); end >= 40 {
		description = description[:end]
	}
	runes := []rune(description)
	if len(runes) > 160 {
		description = string(runes[:157]) + "…"
	}
	return description
}

func catalogGroup(object string, tools ...Tool) Group {
	return Group{Object: object, Tools: tools}
}

var parameterDescriptions = map[string]string{
	"arguments":          "命令的参数列表；每一项对应一个参数值，不包含命令名称。",
	"byte_offset":        "文件内容的零起始字节偏移；续读时使用上一段返回的 next_offset。",
	"collection":         "MongoDB 集合名称；省略时按应用关联信息中配置的集合处理。",
	"command":            "要执行的只读命令；仅允许该工具列出的命令。",
	"container_name":     "目标容器名称；名称应填写在此字段，不要填入 container_id。",
	"continue":           "Kubernetes 分页续传令牌；继续读取时使用上一页返回的令牌。",
	"data_id":            "Nacos 配置中心中的确切配置 Data ID。",
	"file_path":          "代码仓库根目录内的相对文件路径。",
	"filter":             "MongoDB 查询过滤条件，采用查询文档格式；仅执行只读查询。",
	"filters":            "用于缩小返回范围的过滤条件；格式按该工具支持的筛选方式填写。",
	"group_name":         "Nacos 服务或配置所属的分组名称。",
	"healthy_only":       "是否仅返回健康状态的服务实例。",
	"ignore_case":        "是否忽略英文字母大小写。",
	"index":              "Elasticsearch 索引名称。",
	"limit":              "本次最多返回的条目数；有效范围以参数 Schema 标注为准。",
	"max_bytes":          "本次最多返回的内容字节数；有效范围以参数 Schema 标注为准。",
	"max_rows":           "本次最多返回的数据行数；有效范围以参数 Schema 标注为准。",
	"min_total_ms":       "仅返回累计执行时间不低于此毫秒数的查询记录。",
	"namespace":          "Kubernetes 命名空间；省略时按工具说明中的集群或默认范围查询。",
	"namespace_id":       "Nacos 命名空间标识；填写 Nacos 中可见的命名空间 ID。",
	"node":               "目标 Kubernetes 节点名称。",
	"page":               "分页页码，从 1 开始。",
	"page_size":          "每页最多返回的条目数；有效范围以参数 Schema 标注为准。",
	"path":               "目标资源中的文件绝对路径。",
	"pod":                "目标 Kubernetes Pod 名称。",
	"prefix":             "用于筛选对象键的可选前缀。",
	"projection":         "MongoDB 字段投影文档，用于限定查询返回的字段。",
	"query":              "查询内容；表达式、语句或对象结构须符合该工具描述的格式和只读限制。",
	"regular_expression": "是否将 search_pattern 按扩展正则表达式解释；为 false 时按普通文本匹配。",
	"repository_path":    "代码仓库内的相对路径；省略时按工具说明中的默认仓库范围处理。",
	"revision":           "要读取的分支、标签或提交；省略时使用本次执行固定的版本。",
	"schema":             "数据库 Schema 名称。",
	"search":             "用于筛选配置项的关键词。",
	"search_pattern":     "要查找的普通文本或扩展正则表达式。",
	"service_name":       "Nacos 注册中心中的确切服务名称。",
	"sort":               "MongoDB 或 Elasticsearch 查询的排序规则，按对应数据库查询格式填写。",
	"source":             "Elasticsearch 查询需要返回的字段列表；省略时使用索引默认返回字段。",
	"start_offset":       "从零开始的分页偏移量；续页时使用上一页返回的 next_offset。",
	"table":              "数据库中的确切表名称。",
	"tail":               "从日志末尾读取的行数或工具支持的时间范围。",
	"timestamps":         "是否在日志结果中包含时间戳。",
	"topic":              "Kafka 中的确切主题名称。",
	"stream":             "JetStream 中的确切 Stream 名称；必须来自前序列举或明确上下文。",
	"consumer":           "JetStream 中指定 Stream 下的确切 Consumer 名称；必须来自前序列举或明确上下文。",
	"until":              "日志查询窗口的结束时间。",
	"workload_kind":      "Kubernetes 工作负载类型，例如 Deployment、StatefulSet 或 CafeDeployment。",
	"workload_name":      "Kubernetes 工作负载的确切名称。",
	"keyword":            "用于筛选目标对象或日志内容的关键词；语法限制见工具说明。",
	"since":              "日志查询窗口的起始时间或工具支持的相对时长。",
	"pid":                "目标 Linux 进程号；必须使用前序进程查询返回的确切 PID。",
	"resource":           "目标 Kubernetes API 资源类型或资源名称，按工具说明填写。",
	"object_name":        "目标 Kubernetes 对象的确切名称。",
	"step_seconds":       "指标时间序列的采样步长，单位为秒；不得低于工具规定的最小步长。",
	"start":              "查询时间窗口的开始时间，使用 RFC3339 时间戳。",
	"end":                "查询时间窗口的结束时间，使用 RFC3339 时间戳，且必须晚于开始时间。",
	"active_only":        "是否仅请求活跃告警；仍需核对返回记录中的实际状态。",
}

func DocumentInputSchema(raw json.RawMessage) json.RawMessage {
	var schema map[string]any
	if json.Unmarshal(raw, &schema) != nil {
		return raw
	}
	var visit func(map[string]any)
	visit = func(node map[string]any) {
		properties, _ := node["properties"].(map[string]any)
		for name, rawProperty := range properties {
			property, ok := rawProperty.(map[string]any)
			if !ok {
				continue
			}
			if strings.TrimSpace(schemaString(property["description"])) == "" {
				if description := parameterDescriptions[name]; description != "" {
					property["description"] = description
				}
			}
			visit(property)
		}
		if item, ok := node["items"].(map[string]any); ok {
			visit(item)
		}
	}
	visit(schema)
	encoded, err := json.Marshal(schema)
	if err != nil {
		return raw
	}
	return encoded
}

func schemaString(value any) string {
	text, _ := value.(string)
	return text
}

// buildToolCatalog defines business arguments only. Direct and MCP adapters
// add their transport-specific connection fields separately.
func buildToolCatalog() []Group {
	groups := []Group{catalogGroup("Artifact", catalogTool("Artifact", "artifact_health", "检查制品仓库地址与认证响应。", hostDirectSchema(nil)))}
	proxySchema := func(properties map[string]any) json.RawMessage {
		if properties == nil {
			properties = map[string]any{}
		}
		properties["replica"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 16, "description": "可选副本序号，从 1 开始。省略时查询全部副本。"}
		return hostDirectSchema(properties)
	}
	logSchema := func() json.RawMessage {
		return proxySchema(map[string]any{"log": map[string]any{"type": "string", "enum": []string{"access", "error"}, "description": "日志类别，默认 error。"}, "lines": map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "末尾行数，默认 50。"}})
	}
	groups = append(groups,
		catalogGroup("Nginx",
			catalogTool("Nginx", nginx.Health, "查看 Nginx 运行状态、主进程和启动时间。", proxySchema(nil)),
			catalogTool("Nginx", nginx.Config, "读取 Nginx 主配置文件，最多返回 64 KiB。", proxySchema(nil)),
			catalogTool("Nginx", nginx.Logs, "读取 Nginx 近期访问日志或错误日志。", logSchema()),
			catalogTool("Nginx", nginx.StubStatus, "读取 Nginx 已配置的 stub_status 连接和请求计数。", proxySchema(nil)),
		),
		catalogGroup("TongHttpServer",
			catalogTool("TongHttpServer", tonghttpserver.Health, "查看 TongHttpServer 运行状态、主进程和启动时间。", proxySchema(nil)),
			catalogTool("TongHttpServer", tonghttpserver.Config, "读取 TongHttpServer 主配置文件，最多返回 64 KiB。", proxySchema(nil)),
			catalogTool("TongHttpServer", tonghttpserver.Logs, "读取 TongHttpServer 近期访问日志或错误日志。", logSchema()),
			catalogTool("TongHttpServer", tonghttpserver.StubStatus, "读取 TongHttpServer 已配置的 stub_status 连接和请求计数。", proxySchema(nil)),
		),
	)
	hostTools := []Tool{
		catalogTool("Host", "host_info", "读取 Linux 主机标识和系统信息。", hostDirectSchema(nil)),
		catalogTool("Host", "host_health", "检查 Linux 主机健康状况和可用性。", hostDirectSchema(nil)),
		catalogTool("Host", "host_metrics", "读取整台 Linux 主机的 CPU 和内存指标；这些不是单个进程的用量。", hostDirectSchema(map[string]any{"sample_seconds": map[string]any{"type": "integer", "minimum": 0, "maximum": host.MaxSampleSeconds, "description": "采样时长，单位为秒；0 表示读取单次快照。"}})),
		catalogTool("Host", "host_processes", "读取匹配到的 Linux 进程标识、启动时间、状态、命令行、CPU 和内存详情。", hostDirectSchema(map[string]any{"pid": map[string]any{"type": "integer", "minimum": 1, "description": "由本工具或前序结果返回的操作系统进程号。"}, "keyword": map[string]any{"type": "string", "description": "按进程命令行匹配的关键词；支持 & 表示且、| 表示或，逗号和空格表示且。"}, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": host.MaxProcessLimit, "description": "最多返回的进程数。"}})),
		catalogTool("Host", "host_process_listeners", "读取指定 Linux 进程拥有的 TCP 和 UDP 监听端口。", hostDirectSchema(map[string]any{"pid": map[string]any{"type": "integer", "minimum": 1, "description": "必须使用 host_processes 返回的确切进程号。"}})),
		catalogTool("Host", "host_file_logs", "读取 Linux 主机普通文件中的有界日志；不会采集进程 stdout 输出流。", hostDirectSchema(map[string]any{"path": map[string]any{"type": "string", "description": "目标主机上的绝对普通文件路径，不要填写 stdout 等流名称。"}, "tail": map[string]any{"type": "string", "description": "读取末尾日志的行数或该工具支持的时间范围。"}, "since": map[string]any{"type": "string", "description": "日志起始时间或相对时长。"}, "until": map[string]any{"type": "string", "description": "日志结束时间。"}, "keyword": map[string]any{"type": "string", "description": "可选关键词，用于缩小返回日志。"}, "timestamps": map[string]any{"type": "boolean", "description": "是否在日志行中包含时间戳。"}})),
	}
	groups = append(groups, catalogGroup("Host", hostTools...))

	dockerTools := []Tool{
		catalogTool("Docker", "docker_health", "检查容器 daemon 是否可连接并读取基础运行信息。", directDockerSchema(nil)),
		catalogTool("Docker", "docker_info", "读取容器 daemon 版本、模式和基本信息；不包含单个容器的状态或用量。", directDockerSchema(nil)),
		catalogTool("Docker", "docker_images", "列出容器镜像，可使用 Docker 过滤条件。", directDockerSchema(map[string]any{"all": map[string]any{"type": "boolean", "description": "是否包括中间镜像和悬空镜像。"}, "filters": map[string]any{"type": "string", "description": "可选 Docker 过滤条件，使用 key:value 或 key=value 格式。"}})),
		catalogTool("Docker", "docker_containers", "列出容器及其状态；后续查询单个容器时，应复用本工具返回的 ID 或名称。", directDockerSchema(map[string]any{"all": map[string]any{"type": "boolean", "description": "是否包括已停止的容器。"}, "limit": map[string]any{"type": "integer", "minimum": 0, "maximum": 500, "description": "最多返回容器数；0 使用引擎默认值。"}, "filters": map[string]any{"type": "string", "description": "可选 Docker 过滤条件，使用 key:value 或 key=value 格式。"}})),
		catalogTool("Docker", "docker_container_inspect", "检查一个具体容器实例，包括状态、配置和网络信息。", directDockerSchema(dockerContainerLocatorSchema())),
		catalogTool("Docker", "docker_container_stats", "读取一个 Docker 容器的单次 CPU、内存和网络用量快照。", directDockerSchema(dockerContainerLocatorSchema())),
		catalogTool("Docker", "docker_container_logs", "读取一个 Docker 容器中有界的日志，不持续跟随日志流。", directDockerSchema(map[string]any{"container_id": map[string]any{"type": "string", "description": "容器 ID；仅填写工具返回的十六进制 ID，不要填写名称。"}, "container_name": map[string]any{"type": "string", "description": "容器名称；名称应填写在此字段而不是 container_id。"}, "tail": map[string]any{"type": "string", "description": "请求的末尾行数，最终输出最多 200 行。"}, "since": map[string]any{"type": "string", "description": "日志起始时间或相对时长。"}, "until": map[string]any{"type": "string", "description": "日志结束时间。"}, "keyword": map[string]any{"type": "string", "description": "可选关键词；& 表示同一行均需匹配，| 表示任一匹配。"}, "timestamps": map[string]any{"type": "boolean", "description": "是否包含时间戳。"}, "details": map[string]any{"type": "boolean", "description": "是否包含额外日志属性。"}})),
		catalogTool("Docker", "docker_container_file", "读取一个 Docker 容器中的有界普通文件。", directDockerSchema(map[string]any{"container_id": map[string]any{"type": "string", "description": "容器 ID；仅填写工具返回的十六进制 ID，不要填写名称。"}, "container_name": map[string]any{"type": "string", "description": "容器名称；名称应填写在此字段而不是 container_id。"}, "path": map[string]any{"type": "string", "description": "容器内普通文件的绝对路径。"}})),
		catalogTool("Docker", "docker_container_listeners", "读取 Docker 报告的单个容器可访问端口映射。", directDockerSchema(dockerContainerLocatorSchema())),
	}
	groups = append(groups, catalogGroup("Docker", dockerTools...))

	kubernetesTools := make([]Tool, 0)
	for _, item := range kubernetes.AvailableTools() {
		var schema json.RawMessage
		switch item.Name {
		case "kubernetes_resource_search":
			schema = directKubernetesSchema(kubernetes.SearchInputProperties())
		case "kubernetes_pods", "kubernetes_services", "kubernetes_namespaces", "kubernetes_nodes", "kubernetes_configmaps", "kubernetes_ingresses", "kubernetes_endpoint_slices", "kubernetes_events", "kubernetes_workloads":
			schema = directKubernetesSchema(kubernetes.ListInputProperties())
		case "kubernetes_workload_pods":
			schema = directKubernetesSchema(kubernetes.WorkloadPodsInputProperties())
		case "kubernetes_pod_stat":
			schema = directKubernetesSchema(kubernetes.PodStatsInputProperties())
		case "kubernetes_node_stat":
			schema = directKubernetesSchema(kubernetes.NodeStatsInputProperties())
		case "kubernetes_pod_logs":
			schema = directKubernetesSchema(kubernetes.PodLogsInputProperties())
		case "kubernetes_pod_file":
			schema = directKubernetesSchema(kubernetes.PodFileInputProperties())
		case "kubernetes_resource_get":
			schema = directKubernetesSchema(kubernetes.GetInputProperties())
		default:
			schema = directKubernetesSchema(nil)
		}
		kubernetesTools = append(kubernetesTools, catalogTool("Kubernetes", item.Name, item.Description, schema))
	}
	groups = append(groups, catalogGroup("Kubernetes", kubernetesTools...))

	groups = append(groups,
		catalogGroup("Application",
			catalogTool("Application", "diagnosis_scope_topology", "读取当前项目的结构化拓扑，包括应用、运行时、关联资源和依赖关系。", json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)),
			catalogTool("Application", "diagnosis_scope_teams", "列出当前诊断范围可见的团队及其项目数量。", json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)),
			catalogTool("Application", "diagnosis_scope_projects", "列出当前诊断范围可见的项目，可按确切团队名称筛选。", json.RawMessage(`{"type":"object","properties":{"team_name":{"type":"string","maxLength":200,"description":"团队名称（不是项目名称），用于缩小项目范围；不是数据库内部 ID。"}},"additionalProperties":false}`)),
			catalogTool("Application", "diagnosis_scope_applications", "分页列出某团队或项目中的应用摘要；填写对应的团队名或项目名，不要使用内部 ID。", json.RawMessage(`{"type":"object","properties":{"team_name":{"type":"string","maxLength":200,"description":"团队名称。列出某团队有哪些应用时填写团队名；绝不能填写项目名。"},"project_name":{"type":"string","maxLength":200,"description":"项目名称。列出某项目有哪些应用时填写项目名；绝不能填写团队名。"},"project_id":{"type":"string","maxLength":100,"description":"项目编码，可与 project_name 组合过滤；不是数据库内部 ID。"},"offset":{"type":"integer","minimum":0,"maximum":1000000,"description":"从零开始的分页偏移量；使用上一页返回的 next_offset 继续。"},"limit":{"type":"integer","minimum":1,"maximum":100,"description":"本页最多返回的应用数量，最大为 100。"}},"additionalProperties":false}`)),
			catalogTool("Application", "diagnosis_application_context", "按确切名称或编码读取一个已知应用的上下文；此工具不会列出应用。", json.RawMessage(`{"type":"object","properties":{"application_name":{"type":"string","maxLength":200,"description":"应用名称；仅用于查一个已知应用，不能填写团队、项目或资源名称。"},"application_id":{"type":"string","maxLength":100,"description":"应用编码；仅用于查一个已知应用。"}},"anyOf":[{"required":["application_name"]},{"required":["application_id"]}],"additionalProperties":false}`)),
		),
		catalogGroup("Prometheus",
			catalogTool("Prometheus", "prometheus_health", "检查 Prometheus 服务是否可连接。", json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)),
			catalogTool("Prometheus", "prometheus_query_metrics", "在明确的时间范围内使用 PromQL 查询有界的 Prometheus 时序指标。", metricsCatalogSchema()),
			catalogTool("Prometheus", "prometheus_get_alerts", "读取已连接 Prometheus 资源的告警记录。", alertsCatalogSchema()),
		),
		catalogGroup("Loki",
			catalogTool("Loki", "loki_health", "检查 Loki 服务是否可连接。", json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)),
			catalogTool("Loki", "loki_query_logs", "在明确的时间范围内使用 LogQL 查询有界的 Loki 日志条目。", logsCatalogSchema()),
		),
		catalogGroup("Tempo",
			catalogTool("Tempo", "tempo_health", "检查 Tempo 服务是否可连接。", json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)),
			catalogTool("Tempo", "tempo_trace", "根据 Trace ID 查询 Tempo 调用链。", traceSchema()),
		),
		catalogGroup("Jaeger",
			catalogTool("Jaeger", "jaeger_health", "检查 Jaeger 服务是否可连接。", json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)),
			catalogTool("Jaeger", "jaeger_trace", "根据 Trace ID 查询 Jaeger 调用链。", traceSchema()),
		),
		catalogGroup("Skywalking",
			catalogTool("Skywalking", "skywalking_health", "检查 SkyWalking 服务是否可连接。", json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)),
			catalogTool("Skywalking", "skywalking_trace", "根据 Trace ID 查询 Skywalking 调用链。", traceSchema()),
		),
		catalogGroup("Alertmanager",
			catalogTool("Alertmanager", "alertmanager_health", "检查 Alertmanager 服务是否可连接。", json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)),
			catalogTool("Alertmanager", "alertmanager_get_alerts", "读取 Alertmanager 当前告警。", hostDirectSchema(nil)),
		),
		toolInfoGroup("Nacos", nacos.ListTools(), func(item nacos.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage {
			switch name {
			case "nacos_services":
				return nacosSchema(map[string]any{"namespace_id": stringProperty(), "group_name": stringProperty(), "page": integerProperty("页码，从 1 开始。"), "page_size": integerProperty("每页最大结果数。")})
			case "nacos_service_instances":
				return nacosSchema(map[string]any{"service_name": requiredStringProperty("注册中心中的确切服务名。"), "group_name": stringProperty(), "namespace_id": stringProperty(), "healthy_only": boolProperty("是否仅返回健康实例。"), "__required": []string{"service_name"}})
			case "nacos_configs":
				return nacosSchema(map[string]any{"namespace_id": stringProperty(), "group_name": stringProperty(), "search": stringProperty(), "page": integerProperty("页码，从 1 开始。"), "page_size": integerProperty("每页最大结果数。")})
			case "nacos_config_detail":
				return nacosSchema(map[string]any{"data_id": requiredStringProperty("配置中心中的确切配置 Data ID。"), "group_name": stringProperty(), "namespace_id": stringProperty(), "__required": []string{"data_id"}})
			default:
				return nacosSchema(nil)
			}
		}),
		toolInfoGroup("代码库", repository.ListTools(), func(item repository.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage {
			switch name {
			case "repository_tree":
				return repoSchema(map[string]any{"repository_path": map[string]any{"type": "string", "description": "仓库根目录内的相对目录；省略或空值表示整个仓库。"}, "start_offset": map[string]any{"type": "integer", "minimum": 0, "description": "零起始文件偏移；续页使用前一页 next_offset。"}, "page_size": map[string]any{"type": "integer", "minimum": 1, "maximum": 1000, "default": 200, "description": "本页最多文件数，省略时默认 200，最大 1000；必须使用 next_offset 继续，直到 done=true。"}, "revision": stringProperty()})
			case "repository_file":
				return repoSchema(map[string]any{"file_path": requiredStringProperty("仓库根目录内的相对文件路径。"), "byte_offset": map[string]any{"type": "integer", "minimum": 0, "description": "零起始字节偏移；续读使用前一段返回的 next_offset。"}, "max_bytes": map[string]any{"type": "integer", "minimum": 1, "maximum": 1048576, "description": "本次最多读取的 UTF-8 字节数，最大 1 MiB。"}, "revision": stringProperty(), "__required": []string{"file_path"}})
			case "repository_search":
				return repoSchema(map[string]any{"search_pattern": requiredStringProperty("要查找的文本或扩展正则表达式。"), "repository_path": stringProperty(), "start_offset": map[string]any{"type": "integer", "minimum": 0, "description": "零起始匹配结果偏移；续页使用前一页 next_offset。"}, "page_size": map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "本页最多匹配数，最大 100。"}, "regular_expression": boolProperty("为 true 时按 grep -E 扩展正则解释 search_pattern；否则按普通文本匹配。"), "ignore_case": boolProperty("是否忽略英文字母大小写。"), "revision": stringProperty(), "__required": []string{"search_pattern"}})
			default:
				return repoSchema(nil)
			}
		}),
		toolInfoGroup("Redis", redis.ListTools(), func(item redis.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage {
			if name == "redis_query" {
				return redisQueryCatalogSchema()
			}
			return redisDirectSchema()
		}),
		toolInfoGroup("TongRDS", tongrds.ListTools(), func(item tongrds.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage {
			if name == "tongrds_query" {
				return redisQueryCatalogSchema()
			}
			return redisDirectSchema()
		}),
		toolInfoGroup("MongoDB", mongodb.ListTools(), func(item mongodb.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage {
			switch name {
			case "mongodb_query":
				return mongodbQuerySchema()
			case "mongodb_collection_stats", "mongodb_indexes", "mongodb_collection_schema":
				return mongodbCollectionSchema()
			default:
				return mongodbDirectSchema()
			}
		}),
		databaseCatalogGroup("PostgreSQL", postgresql.ListTools(), func(item postgresql.ToolInfo) (string, string) { return item.Name, item.Description }, "postgresql"),
		databaseCatalogGroup("MySQL", mysql.ListTools(), func(item mysql.ToolInfo) (string, string) { return item.Name, item.Description }, "mysql"),
		databaseCatalogGroup("Oracle", oracle.ListTools(), func(item oracle.ToolInfo) (string, string) { return item.Name, item.Description }, "oracle"),
		databaseCatalogGroup("OceanBase", oceanbase.ListTools(), func(item oceanbase.ToolInfo) (string, string) { return item.Name, item.Description }, "oceanbase"),
		toolInfoGroup("Kafka", kafka.ListTools(), func(item kafka.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage { return kafkaSchema(name) }),
		toolInfoGroup("RocketMQ", rocketmq.ListTools(), func(item rocketmq.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage { return rocketMQSchema(name) }),
		toolInfoGroup("RabbitMQ", rabbitmq.ListTools(), func(item rabbitmq.ToolInfo) (string, string) { return item.Name, item.Description }, func(string) json.RawMessage { return rmqSchema() }),
		toolInfoGroup("NATS", nats.ListTools(), func(item nats.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage { return natsSchema(name) }),
		toolInfoGroup("Elasticsearch", elasticsearch.ListTools(), func(item elasticsearch.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage { return esSchema(name) }),
		toolInfoGroup("MinIO", minio.ListTools(), func(item minio.ToolInfo) (string, string) { return item.Name, item.Description }, func(name string) json.RawMessage {
			switch name {
			case "minio_bucket_objects":
				return minioSchema(map[string]any{"bucket": requiredStringProperty("目标存储桶名称。"), "prefix": stringProperty(), "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 1000, "description": "最多返回对象数。"}, "__required": []string{"bucket"}})
			case "minio_object_stat":
				return minioSchema(map[string]any{"bucket": requiredStringProperty("目标存储桶名称。"), "object": requiredStringProperty("存储桶内的确切对象键。"), "__required": []string{"bucket", "object"}})
			case "minio_bucket_versioning", "minio_bucket_lifecycle":
				return minioSchema(map[string]any{"bucket": requiredStringProperty("目标存储桶名称。"), "__required": []string{"bucket"}})
			default:
				return minioSchema(nil)
			}
		}),
	)
	return groups
}

func toolInfoGroup[T any](object string, items []T, read func(T) (string, string), schema func(string) json.RawMessage) Group {
	tools := make([]Tool, 0, len(items))
	for _, item := range items {
		name, description := read(item)
		tools = append(tools, catalogTool(object, name, description, schema(name)))
	}
	return catalogGroup(object, tools...)
}

func databaseCatalogGroup[T any](object string, items []T, read func(T) (string, string), dialect string) Group {
	tools := make([]Tool, 0, len(items))
	for _, item := range items {
		name, description := read(item)
		var schema json.RawMessage
		switch {
		case name == dialect+"_query":
			schema = databaseReadOnlyQuerySchema()
		case name == "postgresql_explain":
			schema = postgreSQLExplainSchema()
		case name == dialect+"_table_columns" || name == dialect+"_table_structure":
			switch dialect {
			case "postgresql":
				schema = postgreSQLColumnsSchema()
			case "mysql":
				schema = mysqlColumnsSchema()
			case "oracle":
				schema = oracleColumnsSchema()
			default:
				schema = oceanBaseColumnsSchema()
			}
		case name == dialect+"_slow_queries":
			switch dialect {
			case "postgresql":
				schema = postgreSQLSlowQueriesSchema()
			case "mysql":
				schema = mysqlSlowQueriesSchema()
			case "oracle":
				schema = oracleSlowQueriesSchema()
			default:
				schema = oceanBaseSlowQueriesSchema()
			}
		default:
			switch dialect {
			case "postgresql":
				schema = postgreSQLDirectSchema()
			case "mysql":
				schema = mysqlDirectSchema()
			case "oracle":
				schema = oracleDirectSchema()
			default:
				schema = oceanBaseDirectSchema()
			}
		}
		tools = append(tools, catalogTool(object, name, description, schema))
	}
	return catalogGroup(object, tools...)
}

func dockerContainerLocatorSchema() map[string]any {
	return map[string]any{"container_id": map[string]any{"type": "string", "description": "工具返回的十六进制容器 ID；名称请使用 container_name。"}, "container_name": map[string]any{"type": "string", "description": "工具返回的容器名称。"}}
}

func requiredStringProperty(description string) map[string]any {
	return map[string]any{"type": "string", "minLength": 1, "description": description}
}
func stringProperty() map[string]any { return map[string]any{"type": "string"} }
func integerProperty(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}
func boolProperty(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func redisQueryCatalogSchema() json.RawMessage { return redisQuerySchema() }

func metricsCatalogSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["query","start","end","step_seconds"],"properties":{"query":{"type":"string","minLength":1,"description":"PromQL 表达式。需使用已确认的指标名和标签，不要猜测应用标签。"},"start":{"type":"string","format":"date-time","description":"查询窗口起始时间，RFC3339 时间戳。"},"end":{"type":"string","format":"date-time","description":"查询窗口结束时间，RFC3339 时间戳，且必须晚于 start。"},"step_seconds":{"type":"integer","minimum":15,"description":"时间序列采样步长，单位为秒；不得低于连接器配置的最小步长。"}},"additionalProperties":false}`)
}

func logsCatalogSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","required":["query","start","end","limit"],"properties":{"query":{"type":"string","minLength":1,"description":"LogQL 表达式。优先使用已确认的标签和较窄的对象范围。"},"start":{"type":"string","format":"date-time","description":"查询窗口起始时间，RFC3339 时间戳。"},"end":{"type":"string","format":"date-time","description":"查询窗口结束时间，RFC3339 时间戳，且必须晚于 start。"},"limit":{"type":"integer","minimum":1,"maximum":1000,"description":"最多返回的日志条目数，受连接器上限限制。"}},"additionalProperties":false}`)
}

func alertsCatalogSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"active_only":{"type":"boolean","description":"请求仅返回活跃告警；当前适配器可能不执行服务端过滤，应以返回记录中的状态为准。"}},"additionalProperties":false}`)
}

// Description returns the complete Chinese model-facing documentation for a
// built-in tool. Unknown tools intentionally receive no generated text.
func Description(name string) string {
	tool, ok := Lookup(name)
	if !ok {
		return ""
	}
	return tool.Description
}

// MCPInputSchema keeps transport-only connection fields from an MCP handler
// while replacing business parameters with the canonical contract.
func MCPInputSchema(name string, existing map[string]any) map[string]any {
	tool, ok := Lookup(name)
	if !ok {
		return existing
	}
	var canonical map[string]any
	if err := json.Unmarshal(tool.InputSchema, &canonical); err != nil {
		return existing
	}
	encoded, _ := json.Marshal(existing)
	var schema map[string]any
	if json.Unmarshal(encoded, &schema) != nil {
		schema = map[string]any{"type": "object"}
	}
	properties, _ := schema["properties"].(map[string]any)
	if properties == nil {
		properties = map[string]any{}
	}
	canonicalProperties, _ := canonical["properties"].(map[string]any)
	for key, value := range canonicalProperties {
		properties[key] = value
	}
	schema["properties"] = properties

	canonicalNames := make(map[string]bool, len(canonicalProperties))
	for name := range canonicalProperties {
		canonicalNames[name] = true
	}
	required, _ := schema["required"].([]any)
	filtered := required[:0]
	seen := make(map[string]bool, len(required))
	for _, value := range required {
		name, ok := value.(string)
		if ok && !canonicalNames[name] && !seen[name] {
			filtered = append(filtered, name)
			seen[name] = true
		}
	}
	if canonicalRequired, ok := canonical["required"].([]any); ok {
		for _, value := range canonicalRequired {
			name, ok := value.(string)
			if ok && !seen[name] {
				filtered = append(filtered, name)
				seen[name] = true
			}
		}
	}
	if len(filtered) == 0 {
		delete(schema, "required")
	} else {
		schema["required"] = filtered
	}
	schema["type"] = "object"
	schema["additionalProperties"] = false
	return schema
}

func traceSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"trace_id":{"type":"string","minLength":1,"maxLength":128,"description":"从日志或上游调用获取的 Trace ID。"}},"required":["trace_id"],"additionalProperties":false}`)
}
