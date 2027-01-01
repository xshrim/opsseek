# I0021-R001 执行能力收敛验收报告

## 1. 需求级验收结论

四项共用能力已接入 Engine，自动验证通过，需求已完成。诊断保留会话和动态目标，巡检保留冻结候选、主模型报告和通知边界。未新增数据库迁移。

## 2. 验收环境和范围

在 `fix/execution-and-notification-reliability` 工作区执行以下验证。

- `make quality` 通过，包括 Go 测试与静态检查、Svelte 检查、396 项前端单测、Helm、前端和普通及嵌入版后端构建。
- 隔离的 PostgreSQL 16 和 pgvector 上执行 `make backend-integration-test`，并在 backend 目录执行 `go test -tags=integration -count=1 ./application ./httpapi`，共 20 个包通过。
- 在 backend 目录执行 `go test -race -count=1 ./engine ./diagnosis ./inspection ./notification ./process ./httpapi ./llm ./observability`，8 个包通过。
- 在 frontend 目录执行 `npm run test:e2e -- --workers=3`，111 项模拟接口的浏览器用例通过。

## 3. 任务验收汇总

| 任务 | 自动验证 | 用户确认 |
| --- | --- | --- |
| T01 版本解析 | 通过 | 通过 |
| T02 证据和目标 | 通过 | 通过 |
| T03 执行进度和中断 | 通过 | 通过 |
| T04 接管计量 | 通过 | 通过 |

## 4. 任务验收报告

### T01 版本解析

`engine/execution_contract_test.go` 的 `TestCapabilityPinsCheckPublishedIdentity` 覆盖错误对象、错误版本、缺失组成员版本、互斥选项和授权错误。巡检编辑及版本刷新测试覆盖保存指定版本与显式更新。

### T02 证据与目标

`TestEvidenceSummarySeparatesCandidateObservations` 和 `TestKnowledgeCannotSatisfyResourceCoverage` 验证动态目标、空选择、重复证据、混合来源、知识、截断和失败的区别。`process/inspection_test.go` 验证候选范围外证据不能支撑报告、候选无须全部检查，通知正文保留任务指定格式。

### T03 进度与中断

`TestLiveAndReplayedActionProgress` 验证实时和回放动作的调用编号及脱敏。`TestInterruptedDiagnosisAnswer` 覆盖租约变更、超时、停止、失权、排队及落库失败。`TestInterruptedInspectionKeepsVerifiedDraft` 验证中断草稿。失败和取消终态均保留本执行的用量。

### T04 接管计量

`TestInspectionReclaimRestoresOnlyUncommittedUsage` 模拟两次租约过期。首次恢复 600 Token 和 3 次调用，计入主任务和委派用量，排除重复回合、管理操作、转发进度和其他执行人的记录。第二次新增 400 Token 和 1 次调用，耗尽预算后未再次调用模型。报告正文和来源保持为空。

`TestRecoveryFencesExpiredWorkerAndCancellationClosesQueue` 验证诊断接管只计主执行和子执行，排除因果链并拒绝过期 Worker 提交。`TestDiagnosisBuildUsesOnlyRemainingRunBudget` 验证重试扣减和耗尽处理。

## 5. 遗留事项

接管仅能恢复已持久化的用量，详见[运行手册](../../../runbooks/task-recovery.md#诊断与巡检的接管计量)。未连接真实模型、外部工具或通知接收方，未操作业务数据库。

## 6. 用户确认和最终结论

2027-01-02 用户要求完成验收并合并至 main。T01 至 T04 验收通过，R001 已完成，迭代已封板。
