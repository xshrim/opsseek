# I0012 Bundle 首次创建性能优化

## 验收与封板

**已封板**　2027-01-01，基线 `main@e955fe6`，包含 `fix/execution-and-notification-reliability` 工作区的本轮回归。按用户要求完成本迭代 1 项需求的交付验收。

`TestBundlePublishTiming` 使用本地 main 生成的 9,720,467 字节 Bundle，三次创建耗时分别为 178.37、97.81、107.16 毫秒。仅计同机创建路由，未测试 S3 或上传耗时。

[统一验证记录](../../../README.md#本次迭代验收)列出命令及环境。未覆盖的外部验证见[后续事项](../../../backlog.md#当前事项)。

## 交付范围

原始性能对照以 b835abd 为基线，在隔离 PostgreSQL 16 上验证。

| 需求 | 任务 | 目标与退出条件 |
| --- | --- | --- |
| [R001](R001-requirement.md) | T01–T03 | 首次发布复用草稿，事务与本地性能验证已完成 |

依赖草稿预览和正式仓库的版本缓存。[R001 验收记录](R001-requirement-acceptance.md) 已更新。
