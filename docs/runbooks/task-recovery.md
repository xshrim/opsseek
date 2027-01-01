# Worker、Scheduler 与缓存故障恢复

1. 检查 PostgreSQL readiness、配置的缓存后端状态、Worker/Scheduler Pod 重启和 `opsseek.errors` 指标。
2. 缓存后端不可用时，授权缓存会回源 PostgreSQL；不要为恢复缓存而放宽授权。后端恢复后允许缓存自然重建。
3. Worker 中断时不直接修改运行状态。等待租约过期，由新 Worker 通过 `SKIP LOCKED` 重新领取。
4. Scheduler 恢复后根据幂等调度窗口补建运行；不手工复制任务行。
5. 通知失败由持久化投递记录重试。复核幂等键后再处理最终失败，避免重复 Webhook。

验证完成条件：无超过两个租约周期的 `running` 任务，新调度窗口只有一条运行，通知幂等键无重复成功记录。

## 诊断与巡检的接管计量

接管后按运行 ID 和尝试序号核对观测记录。诊断的单个问题和巡检的单次运行各自累计工具与 Token 用量。巡检在 `inspection_attempts` 中将失联尝试标为 `lease_expired`，恢复值已计入 `inspection_runs`。请勿再次手工累加。若后续尝试因 `budget_exhausted` 结束，即使未出现新模型节点，也应先核对此前消耗。

核对时按[接管计量规则](../design/ai-engine.md#租约接管计量)区分主执行、子执行及其转发事件。部分执行缺少终态时，账面用量只覆盖接管时已经写入的事件。提供商账单可能包含尚未写入的调用。重试时重新复核权限，失联尝试的草稿不能作为已完成报告发送。

## 通知分发与历史数据核对

通知创建失败时先查 `notification-dispatch` 的积压和最后错误。待处理行由 Worker 自动接管。报告已成功的运行无需重新发起巡检。分发次数耗尽时，排除故障后在“巡检 → 巡检事件 → 通知记录”点击“重新分发”。仅未创建过投递记录的失败事件提供此入口，详见[巡检通知机制](../design/intelligent-inspection-v2.md)。投递任务创建后由 `notification` 负责发送，人工重试仍以实际失败的投递尝试和原配置有效性为准。

以下只读查询用于核对积压、历史记录和空间占用。精确统计建议在低峰或只读副本执行。候选记录数不代表可删除数量。清理前需确认归档周期、分支引用、执行追溯及审计要求。

```sql
SELECT count(*) AS pending, min(available_at) AS earliest,
       count(*) FILTER (WHERE attempts > 0) AS retrying
FROM inspection_notification_outbox;

SELECT count(*) AS dispatch_failed
FROM inspection_runs WHERE notification_dispatch_failed;

SELECT relname, n_live_tup AS estimated_rows,
       pg_size_pretty(pg_total_relation_size(relid)) AS total_size
FROM pg_stat_user_tables
WHERE schemaname = current_schema() AND relname IN (
    'engine_execution_events', 'engine_execution_evidence',
    'diagnosis_events', 'diagnosis_evidence', 'diagnosis_runs',
    'inspection_runs', 'inspection_attempts', 'inspection_run_notifications',
    'notification_channel_versions'
)
ORDER BY pg_total_relation_size(relid) DESC;

SELECT 'superseded_turns' AS category, count(*) FROM diagnosis_runs WHERE superseded
UNION ALL SELECT 'finished_debug_runs', count(*) FROM inspection_runs
    WHERE trigger='debug' AND completed_at IS NOT NULL
UNION ALL SELECT 'previous_channel_configs', count(*) FROM notification_channel_versions v
    JOIN notification_channels c ON c.id=v.channel_id WHERE v.version<>c.credential_version;
```

## 历史清理

0038 迁移后由 Scheduler 执行。默认关闭。先用 `OPSK_HISTORY_MODE=preview` 重启含 scheduler 角色的进程，观察一个配置时段。预演只写统计记录。核对备份、保留要求和预演后，设置为 `apply` 才会删除数据。设置 `off` 并重启即可停止后续批次。已经删除的行只能从备份恢复。

| 环境变量 | Helm 的 historyRetention 子项 | 默认值 | 含义 |
| --- | --- | --- | --- |
| OPSK_HISTORY_MODE | mode | off | off、preview 或 apply |
| OPSK_HISTORY_HOUR_UTC | hourUTC | 19 | UTC 小时 0 至 23，默认北京时间次日 03 时 |
| OPSK_HISTORY_BATCH | batch | 500 | 每类每批 1 至 5000 行 |
| OPSK_HISTORY_DEBUG_DAYS | debugDays | 7 | 调试过程明细保留天数 |
| OPSK_HISTORY_CREDENTIAL_DAYS | credentialDays | 30 | 旧密文从被替换时算起的保留天数 |
| OPSK_HISTORY_JOB_DAYS | jobDays | 30 | 成功队列作业保留天数 |

天数可设 1 至 3650。指定小时内每五分钟检查一次，各副本共用事务级咨询锁和数据库 UTC 日期。每种模式每天最多提交一批。同一时段从预演切到执行会重新筛选，可能当天执行。每批最长 30 秒，任一类别出错时整批回滚。检查后台健康项 `history-retention` 和服务日志确认失败原因。

```sql
SELECT day, mode, started_at, completed_at, summary
FROM history_retention_runs ORDER BY started_at DESC LIMIT 20;
```

`candidates` 是本批可处理行数，`deleted` 是实际删除数，`more` 表示本批之后仍发现候选。遇锁跳过，后续批次再检查。统计不含密文、输出和用户内容。

- `debug_events` 只处理已结束调试运行名下、执行和事件范围一致的终态执行。移除文本分片、过程提示、委派进度及工具和知识完成事件的副本。过期调试回放会缺少过程细节。保留主报告、执行身份、计量、能力使用、证据及工具审计。
- `credentials` 只处理被替换且没有对应投递配置引用的旧版本。检查两次凭据变更之间的全部投递版本，保留当前密文、缺少当前密文的通道以及未过期版本。
- `jobs` 只处理运行与作业均已成功且租约已释放的巡检队列行。保留失败、在途、通知投递和所有执行历史。调度去重仍由运行窗口负责。
