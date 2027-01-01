# I0019-R001 异常恢复及重复逻辑精简验收记录

## 需求级结论

2027-01-01 自动化验证通过，2027-01-02 验收通过。对应[需求与任务](R001-requirement.md)。

## 验收环境和范围

在 `fix/execution-and-notification-reliability` 的工作区验证，基线为 `main@e955fe6`，含此前已验收的未提交改动。

- 仓库根目录运行 `make quality` 通过。前端 60 个测试文件共 395 项通过，类型检查无错误和警告。Go 测试、静态检查、Helm 检查、嵌入式测试和构建通过。
- 在 `frontend` 运行 `npm run test:e2e -- --workers=3`，首次 109 项通过，追问和引导两项失败。修正重连期间的发送限制后，完整重跑 111 项通过。使用 Chrome 和模拟业务接口。
- 使用隔离 PostgreSQL 16 和 pgvector，运行 `make backend-integration-test` 及在 `backend` 运行 `go test -tags=integration -count=1 ./application ./httpapi`，共 20 个包通过。增加批量用例后再次运行 `go test -tags=integration -count=1 ./engine ./diagnosis ./inspection ./migrations ./process ./httpapi` 通过。
- 在 `backend` 运行 `go test -race -count=1 ./engine ./diagnosis ./inspection ./notification ./process ./httpapi ./llm ./observability`，8 个包通过。

## 任务验收汇总

| 任务 | 结果 | 关键证据 |
|---|---|---|
| T01 引擎计量 | 通过 | TestAgentRunnerRetriesEmptyModelTurn、TestBilledEmptyResponseStopsRetryAtBudget |
| T02 诊断恢复 | 通过 | TestQueueAndExecutionContext、diagnosisSessionController.test.ts、console.spec.ts |
| T03 部分报告 | 通过 | TestInspectionTimeoutRechecksPreviousReport、TestInspectionReportRequiresCurrentEvidenceAccess |
| T04 分发与投递 | 通过 | TestNotificationUpgradeAndPartialRouting、TestDispatchMultipleBatchesAndRecipients、TestNotificationAccessAndRetryAudit、InspectionEvents.test.ts |
| T05 编辑冲突与模板 | 通过 | TestNotificationPermissionsAndInheritance、TestEventTemplateFields、TestTemplateIsolation、console.spec.ts |

## T01 引擎计量

模拟首个请求的累计用量从 3 增至 7，后续请求消耗 11。最终用量与共享计数均为 18，预留释放。预算为 7 时只调用一次。缺失用量估算用例独立通过。

## T02 诊断恢复

立即引导后初始资源和动态资源的已采集状态仍在。模拟连续九次快照失败后停止本地生成指示，保留后台运行，重新同步后恢复订阅。短时重连期间可继续追问和引导。

## T03 部分报告

已过期的巡检上下文能启动限时复核。拒绝授权、缺失资源和不可访问应用均不能沿用旧内容。

## T04 分发与投递

隔离库执行迁移回退与升级、超时退避、重试耗尽、重复提交、恢复分发和权限校验。33 条规则跨批产生 66 条可投递记录与 33 条联系人缺失记录。两次历史中断后，手动重试能领取第二次实际发送。浏览器组件测试验证连续点击只入队一次。

## T05 编辑冲突与模板

元数据更新递增编辑版本，过期表单被拒绝，已有投递配置版本不变。启停不复制凭据。编辑界面提交打开表单时的版本。模板用例覆盖字段校验、渲染隔离和 HTML 转义。

## 遗留事项和用户确认

未接入真实大模型、外部通知或生产数据库。升级需执行[迁移与协调切换](../../../runbooks/upgrade-rollback.md)。巡检专家组按需委派与历史数据清理已在 [I0020](../I0020-engine-investigation/iteration.md) 中落实。

2027-01-02 用户要求完成验收并合并至 main。T01 至 T05 验收通过，R001 已完成，迭代已封板。
