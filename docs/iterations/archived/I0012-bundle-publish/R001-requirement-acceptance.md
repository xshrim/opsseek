# R001 Bundle 首次创建验收记录

**验收结论**　已完成。按用户要求于 2027-01-01 完成[本迭代](iteration.md)的交付验收，范围与外部验证限制见[封板记录](iteration.md#验收与封板)。

## 原始验证记录

以下保留当时的结果和未完成项。最终状态以上述结论为准。

2026-12-28 在隔离 PostgreSQL 16 和 pgvector 上完成代码验证，待用户确认。

| 任务 | 验证结果 |
| --- | --- |
| T01 草稿预览 | 完整仓库预览通过，缺少基础提交的增量包被拒绝。0002 前滚、回退、再次前滚保留原有草稿。 |
| T02 事务发布 | 正式文件与上传字节一致，缓存复用和冷读取通过。模拟正式表插入失败后资源回滚，重试并发提交仅一次成功。 |
| T03 回归与计时 | 跨用户、过期、绑定其他资源、已领取、旧草稿分流、增量合并和新提交读取通过。 |

使用 b835abd 的 main 分支生成 8,414,586 字节的完整 Bundle。以 Go httptest 在同机执行创建路由，计时排除上传、浏览器和后续连接测试。原流程三次为 9173、9147、8994 ms，优化后为 121、162、123 ms。单个样本不代表所有环境的延迟。

验证命令在配置独立测试数据库后从仓库根执行。

```bash
make quality
go -C backend test -tags=integration ./httpapi ./migrations ./repository -run 'Test(Bundle|CreateAndUpload|ConcurrentApply|ApplyWaits)' -count=1
OPSK_TEST_BUNDLE=/absolute/path/main.bundle go -C backend test -tags=integration ./httpapi -run '^TestBundlePublishTiming$' -count=3 -v
```

部署使用增量迁移 0002，现有基线不变。回退时先停用依赖新字段的版本，再按迁移规约回退。未在真实用户环境及 S3 上测量。
