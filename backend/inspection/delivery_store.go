package inspection

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *store) createRunNotifications(ctx context.Context, tx pgx.Tx, runID string) error {
	event, err := scanEvent(tx.QueryRow(ctx, eventSelect+" WHERE id=$1", runID))
	if err != nil {
		return mapError(err)
	}
	fields := event.fields()
	ids, reason, err := matchNotificationRules(ctx, tx, event, fields)
	if err != nil {
		return err
	}
	var people contacts
	data := templateData(event, fields)
	// Bound template and batch memory without splitting the event transaction.
	for group := range slices.Chunk(ids, 32) {
		rows, err := tx.Query(ctx, ruleSelect+" WHERE rule.id=ANY($1::text[]) ORDER BY rule.id,route.position", group)
		if err != nil {
			return mapError(err)
		}
		rules, err := scanNotificationRules(rows)
		rows.Close()
		if err != nil {
			return err
		}
		batch := &pgx.Batch{}
		flush := func() error {
			if batch.Len() == 0 {
				return nil
			}
			err := tx.SendBatch(ctx, batch).Close()
			batch = &pgx.Batch{}
			return err
		}
		for _, rule := range rules {
			for i, target := range rule.Targets {
				if !target.Enabled {
					continue
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				if people == nil && slices.ContainsFunc(target.Recipients, automatic) {
					people, err = eventContacts(ctx, tx, event)
					if err != nil {
						return err
					}
				}
				subject, body, tags, templateErr := s.renderNotificationTemplate(target, data)
				values, missing := people.resolve(target)
				problem := ""
				if templateErr != nil {
					values = nil
					problem = "模板渲染失败或内容为空"
					if errors.Is(templateErr, errNotificationTags) {
						problem = errNotificationTags.Error()
					}
				} else if len(missing) > 0 {
					roleNames := map[string]string{"@actor": "事件触发者", "@technical": "项目技术负责人", "@operations": "项目运维负责人", "@team": "团队负责人"}
					for j, role := range missing {
						missing[j] = roleNames[role]
					}
					problem = "未找到有效接收对象或联系方式：" + strings.Join(missing, "、")
				}
				if problem != "" {
					values = append(values, "")
				}
				// One channel lookup and one copy of the rendered body per target.
				batch.Queue(`WITH candidate AS MATERIALIZED (
 SELECT id,name,kind,config_version,ch.status='active' AND ch.deleted_at IS NULL AND ch.delivery_updated_at<=$14
 AND notification_channel_allows(ch,$2) AND notification_channel_allows(ch,$13) AS usable
 FROM notification_channels ch WHERE ch.id=$4
 ) INSERT INTO inspection_run_notifications(run_id,scope_id,rule_id,channel_id,subject,message,body_format,tags,max_attempts,rule_name,rule_conditions,channel_name,channel_kind,config_version,target_position,recipient_position,recipients,status,error_message,completed_at)
 SELECT $1,$2,$3,id,CASE WHEN usable THEN $5 ELSE '' END,CASE WHEN usable THEN $6 ELSE '' END,$7,CASE WHEN usable THEN coalesce($15::jsonb,'{}'::jsonb) ELSE '{}'::jsonb END,3,$8,$9,
 name,kind,config_version,$10,pos,CASE WHEN usable AND recipient<>'' THEN ARRAY[recipient] ELSE '{}'::text[] END,
 CASE WHEN NOT usable THEN 'skipped' WHEN recipient='' AND $12::text<>'' THEN 'failed' ELSE 'queued' END,
 CASE WHEN NOT usable THEN '通道不可用、配置已变更或不在事件适用范围内' WHEN recipient='' THEN $12 ELSE '' END,
 CASE WHEN NOT usable OR (recipient='' AND $12<>'') THEN now() END
 FROM candidate CROSS JOIN unnest($11::text[]) WITH ORDINALITY AS recipients(recipient,pos)
 WHERE usable OR pos=1
 ON CONFLICT(run_id,rule_id,channel_id,target_position,recipient_position) DO NOTHING`, runID, event.ScopeID, rule.ID, target.ChannelID, subject, body, target.BodyFormat, rule.Name, rule.Conditions, i+1, values, problem, rule.ScopeID, event.CreatedAt, tags)
				if batch.Len() >= 32 {
					if err := flush(); err != nil {
						return err
					}
				}
			}
		}
		if err := flush(); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		reason = "没有在事件范围内可用且已启用的通知目标。"
	}
	_, err = tx.Exec(ctx, `UPDATE inspection_runs SET notification_skip_reason=$2 WHERE id=$1 AND NOT EXISTS (SELECT 1 FROM inspection_run_notifications WHERE run_id=$1)`, runID, reason)
	return mapError(err)
}

func (s *store) ClaimNotification(ctx context.Context, id, owner string, lease time.Duration) (NotificationJob, bool, error) {
	var j NotificationJob
	err := s.pool.QueryRow(ctx, `WITH next AS (
 SELECT id, status='leased' AND NOT coalesce(delivery_attempts->-1->>'generation'=lease_generation::text AND delivery_attempts->-1->>'completed_at' IS NOT NULL,false) AS interrupted
 FROM inspection_run_notifications WHERE id=$3 AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<=now())) FOR UPDATE SKIP LOCKED
 ), state AS (
 SELECT n.id,n.interrupted, j.attempt>=j.max_attempts OR j.interruptions-j.interruption_base+n.interrupted::int>=3 AS exhausted FROM next n JOIN inspection_run_notifications j ON n.id=j.id
 ), claimed AS (
 UPDATE inspection_run_notifications job SET
 status=CASE WHEN exhausted THEN 'failed' ELSE 'leased' END,
 lease_generation=lease_generation+1,interruptions=interruptions+interrupted::int,
 lease_owner=CASE WHEN exhausted THEN '' ELSE $1 END,
 lease_expires_at=CASE WHEN NOT exhausted THEN now()+$2::interval END,
 completed_at=CASE WHEN exhausted THEN now() END,
 error_message=CASE WHEN exhausted THEN '投递租约失效，已达重试上限' ELSE '' END,updated_at=now()
 FROM state WHERE job.id=state.id RETURNING job.*
 ) SELECT id,scope_id,channel_id,subject,message,body_format,tags,attempt+1,max_attempts,config_version,recipients,lease_generation,interruptions FROM claimed WHERE status='leased'`,
		owner, lease.String(), id).Scan(&j.ID, &j.ScopeID, &j.ChannelID, &j.Subject, &j.Message, &j.BodyFormat, &j.Tags, &j.Attempt, &j.MaxAttempts, &j.ConfigVersion, &j.Recipients, &j.Generation, &j.Interruptions)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationJob{}, false, nil
	}
	return j, err == nil, mapError(err)
}

func notificationRetryDelay(attempt int, err error) time.Duration {
	delay := time.Second << (attempt - 1)
	var response *WebhookError
	if !errors.As(err, &response) {
		return delay
	}
	switch response.Status {
	case 408, 425, 429:
	default:
		if response.Status < 500 || response.Status >= 600 {
			return 0
		}
	}
	return max(delay, response.RetryAfter)
}

// Record the actual channel and masked targets before calling the provider.
// A lost lease leaves an attempt with unknown outcome, never a false success.
func (s *store) StartNotificationAttempt(ctx context.Context, job NotificationJob, owner, name, kind string, targets []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	ok, err := s.reserveChannel(ctx, tx, job.ChannelID)
	if err != nil {
		return err
	}
	if !ok {
		tag, err := tx.Exec(ctx, `UPDATE inspection_run_notifications SET status='queued',lease_owner='',lease_expires_at=NULL,available_at=date_trunc('minute',clock_timestamp())+interval '1 minute'
 WHERE id=$1 AND lease_owner=$2 AND lease_generation=$3 AND status='leased' AND lease_expires_at>clock_timestamp() AND attempt=$4-1`, job.ID, owner, job.Generation, job.Attempt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
		return ErrChannelLimit
	}
	tag, err := tx.Exec(ctx, `UPDATE inspection_run_notifications SET attempt=$3::int,
 delivery_attempts=delivery_attempts || jsonb_build_object('number',$3::int,'generation',$7::int,'started_at',clock_timestamp(),'channel_name',$4::text,'channel_kind',$5::text,'targets',$6::text[])
 WHERE id=$1 AND lease_owner=$2 AND attempt=$3-1 AND status='leased' AND lease_expires_at>clock_timestamp() AND lease_generation=$7
 AND EXISTS(SELECT 1 FROM notification_channels ch WHERE ch.id=channel_id AND ch.config_version=$8 AND ch.status='active' AND ch.deleted_at IS NULL AND notification_channel_allows(ch,inspection_run_notifications.scope_id))`, job.ID, owner, job.Attempt, name, kind, targets, job.Generation, job.ConfigVersion)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}

func (s *store) FinishNotification(ctx context.Context, job NotificationJob, owner string, sendErr error) error {
	status, delay := "succeeded", time.Duration(0)
	if sendErr != nil {
		status = "failed"
		if !errors.Is(sendErr, errChannelChanged) && !errors.Is(sendErr, ErrNotFound) {
			delay = notificationRetryDelay(job.Attempt, sendErr)
			if delay > 0 {
				status = "queued"
			}
		}
	}
	tag, err := s.pool.Exec(ctx, `WITH outcome AS (
 SELECT id,CASE WHEN $4::text='queued' AND
   (CASE WHEN attempt<$3 THEN interruptions-interruption_base+1>=3 ELSE attempt>=max_attempts END)
   THEN 'failed' ELSE $4 END AS next_status
 FROM inspection_run_notifications WHERE id=$1 FOR UPDATE
 ) UPDATE inspection_run_notifications n SET
		delivery_attempts=CASE WHEN (delivery_attempts->-1->>'number')::int=$3
 THEN jsonb_set(delivery_attempts,'{-1}',(delivery_attempts->-1) || jsonb_build_object('completed_at',now(),'error',$5::text))
 ELSE delivery_attempts END,
 interruptions=interruptions+(attempt<$3)::int,
		status=next_status,lease_owner='',lease_expires_at=NULL,error_message=$5,updated_at=now(),
		available_at=CASE WHEN next_status='queued' THEN now()+$6::interval ELSE available_at END,
		completed_at=CASE WHEN next_status<>'queued' THEN now() END
		FROM outcome WHERE n.id=outcome.id AND lease_owner=$2 AND lease_generation=$7 AND (attempt=$3 OR (attempt=$3-1 AND $5<>'')) AND status='leased' AND lease_expires_at>clock_timestamp()`,
		job.ID, owner, job.Attempt, status, deliveryError(sendErr), delay.String(), job.Generation)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

// Only a completed, failed provider attempt is eligible. Retain the frozen
// content, recipients, channel version and delivery ID across manual retries.
const retryEligible = `n.status='failed' AND n.attempt BETWEEN 1 AND 9
 AND n.delivery_attempts->-1->>'completed_at' IS NOT NULL
 AND n.delivery_attempts->-1->>'number'=n.attempt::text
 AND coalesce(n.delivery_attempts->-1->>'error','')<>''
 AND ch.status='active' AND ch.deleted_at IS NULL AND ch.config_version=n.config_version
 AND r.status='active' AND r.deleted_at IS NULL AND r.delivery_updated_at<=n.created_at
 AND notification_channel_allows(ch,n.scope_id) AND notification_channel_allows(ch,r.scope_id)`

func (s *store) RetryNotification(ctx context.Context, scopeID, id string, attempt int) error {
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_run_notifications n
 SET status='queued',max_attempts=n.attempt+1,interruption_base=n.interruptions,available_at=now(),completed_at=NULL,
 lease_owner='',lease_expires_at=NULL,error_message='',updated_at=now()
 FROM notification_channels ch,inspection_notification_rules r
 WHERE n.scope_id=$1 AND n.id=$2 AND n.attempt=$3 AND ch.id=n.channel_id AND r.id=n.rule_id AND `+retryEligible, scopeID, id, attempt)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
