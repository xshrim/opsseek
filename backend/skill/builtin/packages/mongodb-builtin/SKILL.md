---
name: mongodb-builtin
description: 使用只读 MongoDB 工具调查连接、业务库、集合、索引、容量和有界字段样本，明确认证库与业务库边界。
metadata:
  display: MongoDB 运维
  version: 1.0.0
  objects: MongoDB
  tags: 诊断,巡检,报告,优化,数据库,查询,连接,慢查询
license: MIT
compatibility: ""
allowed-tools: ""
---

# MongoDB 运维

此技能用于 MongoDB 的数据库和集合元数据调查。资源中的“数据库名”用于 MongoDB 用户认证，不等于待分析的业务 database。应用绑定提供业务库和集合等目标范围。

## 适用范围

本技能可用于诊断排障、定期巡检、报告和优化分析。以当前任务目标为准按需取证，不要求必须发现故障，也不将检查项固化为必走流程。

适用于服务健康、数据库信息、集合清单、集合统计、索引和有限字段结构样本。`mongodb_query` 只支持指定集合的有界 `find` 查询，可提供 filter、projection、sort 和 limit；不支持任意 MongoDB 命令、聚合写入、慢查询或写入能力。Agent 只有远端实际发现并授权同名能力时才可能等价。

## 调查路径

先用 `mongodb_health`、`mongodb_database_info` 确认可达性与业务库。结构或容量问题先列出 `mongodb_collections`，再针对明确集合读取 `mongodb_collection_stats`、`mongodb_indexes` 或 `mongodb_collection_schema`。

字段问题应把 `mongodb_collection_schema` 当作有限顶层样本观察：先确认集合，再说明 sample_size、字段类型与出现次数。需要业务状态数据时，先以 `mongodb_collections` 确认集合，再用最小 filter、projection 和 limit 调用 `mongodb_query`。不要从样本或查询返回推断完整 Schema 或全部文档内容。

## 工具协同

`mongodb_collections` 是集合定位入口，`mongodb_collection_stats` 说明集合级容量与统计，`mongodb_indexes` 用于索引事实，`mongodb_collection_schema` 提供有限样本中的字段形态。数据库和集合名须来自绑定、用户问题或前一步结果。

集合级结果不能直接等同于某个业务功能的实时行为；需要性能、连接或数据内容证据时，应说明目前工具没有该能力或使用已授权的其他资源交叉取证。

## 证据边界

字段类型与计数来自有界样本，不是完整约束；数据库与集合统计也可能是共享资源范围。空集合、权限不足、采样不足或无法列出集合，不应写成应用无数据或运行正常。

不要输出连接凭据、无关文档正文或敏感字段值；`mongodb_query` 应优先 projection 排除敏感字段，并在返回截断时说明不能代表完整集合。认证库与业务库不一致时，应明确这是正常的鉴权与目标分离。

## 巡检要点

巡检应检查服务可达性、目标业务库可见性、集合与索引是否可读取、集合规模或结构样本中的明显风险线索。对连接、慢查询和文档内容等不可见项，应明确未覆盖。

## 报告口径

报告注明认证范围与业务库范围、集合名、样本规模和采集时间。把集合统计、索引事实、样本观察和需要进一步验证的性能问题分开说明。
