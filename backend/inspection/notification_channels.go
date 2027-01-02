package inspection

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"opsseek/backend/authorization"
)

func (s *store) CreateConfiguredChannel(ctx context.Context, item NotificationChannel, ciphertext []byte, keyVersion, configHash string) (NotificationChannel, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return NotificationChannel{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO notification_channels(scope_id,name,kind,status,labels,rate_limit_per_minute,created_by,updated_by) VALUES($1::text,$2,$3,$4,$5,$7,NULLIF($6,'')::text,NULLIF($6,'')::text) RETURNING id::text`, item.ScopeID, item.Name, item.Kind, item.Status, item.Labels, authorization.ActorID(ctx), item.RateLimitPerMinute).Scan(&id)
	if err != nil {
		return NotificationChannel{}, mapError(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO notification_channel_versions(scope_id,channel_id,version,provider_config_ciphertext,provider_config_hash,key_version) VALUES($1::text,$2::text,1,$3,$4,$5)`, item.ScopeID, id, ciphertext, configHash, keyVersion); err != nil {
		return NotificationChannel{}, mapError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return NotificationChannel{}, err
	}
	item.ID = id
	item.ConfigVersion = 1
	item.Revision = 1
	item.CreatedBy = authorization.ActorID(ctx)
	item.UpdatedBy = item.CreatedBy
	return item, nil
}

const configuredChannelSelect = "SELECT false, " + configuredChannelFields
const configuredChannelFields = `channel.id::text,channel.scope_id::text,channel.name,channel.kind,channel.status,channel.labels,channel.rate_limit_per_minute,channel.config_version,channel.revision,version.provider_config_ciphertext,version.key_version,COALESCE(channel.created_by,''),COALESCE(channel.updated_by,''),channel.last_connection_test FROM notification_channels channel JOIN notification_channel_versions version ON version.channel_id=channel.id AND version.scope_id=channel.scope_id AND version.version=channel.credential_version`

func scanChannel(row pgx.Row, item *encryptedChannel) error {
	return row.Scan(&item.Channel.Inherited, &item.Channel.ID, &item.Channel.ScopeID, &item.Channel.Name, &item.Channel.Kind, &item.Channel.Status, &item.Channel.Labels, &item.Channel.RateLimitPerMinute, &item.Channel.ConfigVersion, &item.Channel.Revision, &item.Ciphertext, &item.KeyVersion, &item.Channel.CreatedBy, &item.Channel.UpdatedBy, &item.Channel.LastConnectionTest)
}

func (s *store) ListConfiguredChannelsPage(ctx context.Context, scopeID, query string, page, pageSize int) (Page[encryptedChannel], error) {
	paged := page != 0 || pageSize != 0
	if paged && (page < 1 || pageSize < 1 || pageSize > 200) {
		return Page[encryptedChannel]{}, invalid("page must be positive and page_size must be between 1 and 200")
	}
	cte, allowed := visibleNotificationScopes(ctx)
	where := ` JOIN notification_scopes ns ON ns.id=channel.scope_id
 WHERE channel.deleted_at IS NULL`
	args := []any{scopeID, allowed}
	for _, term := range strings.Fields(query) {
		args = append(args, "%"+term+"%")
		position := fmt.Sprint(len(args))
		where += ` AND (channel.name ILIKE $` + position + ` OR channel.kind ILIKE $` + position + ` OR channel.status ILIKE $` + position + ` OR EXISTS (
 SELECT 1 FROM jsonb_each_text(channel.labels) AS label WHERE concat_ws('=',label.key,NULLIF(label.value,'')) ILIKE $` + position + `))`
	}
	var total int64
	if paged {
		if err := s.pool.QueryRow(ctx, cte+`SELECT count(*) FROM notification_channels channel`+where, args...).Scan(&total); err != nil {
			return Page[encryptedChannel]{}, mapError(err)
		}
	}
	queryText := cte + "SELECT ns.inherited, " + configuredChannelFields + where + ` ORDER BY lower(channel.name),channel.id`
	queryArgs := append([]any{}, args...)
	if paged {
		queryText += ` LIMIT $` + fmt.Sprint(len(args)+1) + ` OFFSET $` + fmt.Sprint(len(args)+2)
		queryArgs = append(queryArgs, pageSize, (page-1)*pageSize)
	}
	rows, err := s.pool.Query(ctx, queryText, queryArgs...)
	if err != nil {
		return Page[encryptedChannel]{}, mapError(err)
	}
	defer rows.Close()
	items := make([]encryptedChannel, 0)
	for rows.Next() {
		var item encryptedChannel
		if err := scanChannel(rows, &item); err != nil {
			return Page[encryptedChannel]{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return Page[encryptedChannel]{}, err
	}
	if !paged {
		total = int64(len(items))
		page, pageSize = 1, len(items)
	}
	return Page[encryptedChannel]{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
}
func (s *store) GetConfiguredChannel(ctx context.Context, id, scopeID string) (encryptedChannel, error) {
	var item encryptedChannel
	err := scanChannel(s.pool.QueryRow(ctx, configuredChannelSelect+` WHERE channel.id=$1::text AND channel.scope_id=$2::text AND channel.deleted_at IS NULL`, id, scopeID), &item)
	if errors.Is(err, pgx.ErrNoRows) {
		return encryptedChannel{}, ErrNotFound
	}
	return item, mapError(err)
}
func (s *store) GetAccessibleConfiguredChannel(ctx context.Context, id, scopeID string) (encryptedChannel, error) {
	var item encryptedChannel
	err := scanChannel(s.pool.QueryRow(ctx, configuredChannelSelect+` WHERE channel.id=$1::text AND channel.deleted_at IS NULL AND notification_channel_allows(channel,$2::text)`, id, scopeID), &item)
	if errors.Is(err, pgx.ErrNoRows) {
		return encryptedChannel{}, ErrNotFound
	}
	return item, mapError(err)
}

// A metadata edit must not invalidate queued sends or create a credential version.
func (s *store) UpdateChannelMetadata(ctx context.Context, item NotificationChannel) (NotificationChannel, error) {
	item.UpdatedBy = authorization.ActorID(ctx)
	tag, err := s.pool.Exec(ctx, `UPDATE notification_channels SET revision=revision+1,name=$3, labels=$4, rate_limit_per_minute=$5, updated_by=NULLIF($6,''),updated_at=now()
 WHERE id=$1 AND scope_id=$2 AND deleted_at IS NULL AND revision=$7`, item.ID, item.ScopeID, item.Name, item.Labels, item.RateLimitPerMinute, item.UpdatedBy, item.Revision)
	if err != nil {
		return NotificationChannel{}, mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return NotificationChannel{}, ErrConflict
	}
	item.Revision++
	return item, nil
}

func (s *store) UpdateConfiguredChannel(ctx context.Context, item NotificationChannel, ciphertext []byte, keyVersion, configHash string) (NotificationChannel, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return NotificationChannel{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var version int
	err = tx.QueryRow(ctx, `UPDATE notification_channels SET revision=revision+1,last_connection_test=NULL,name=$3,status=$4,labels=$5,rate_limit_per_minute=$8,delivery_updated_at=clock_timestamp(),credential_version=CASE WHEN $9 THEN config_version+1 ELSE credential_version END,config_version=config_version+1,updated_by=NULLIF($6,'')::text,updated_at=now() WHERE id=$1::text AND scope_id=$2::text AND deleted_at IS NULL AND revision=$7 RETURNING config_version`, item.ID, item.ScopeID, item.Name, item.Status, item.Labels, authorization.ActorID(ctx), item.Revision, item.RateLimitPerMinute, ciphertext != nil).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationChannel{}, ErrConflict
	}
	if err != nil {
		return NotificationChannel{}, mapError(err)
	}
	if ciphertext != nil {
		if _, err = tx.Exec(ctx, `INSERT INTO notification_channel_versions(scope_id,channel_id,version,provider_config_ciphertext,provider_config_hash,key_version) VALUES($1::text,$2::text,$3,$4,$5,$6)`, item.ScopeID, item.ID, version, ciphertext, configHash, keyVersion); err != nil {
			return NotificationChannel{}, mapError(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return NotificationChannel{}, err
	}
	item.LastConnectionTest = nil
	item.ConfigVersion = version
	item.Revision++
	item.UpdatedBy = authorization.ActorID(ctx)
	return item, nil
}
func (s *store) DeleteConfiguredChannel(ctx context.Context, id, scopeID string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE notification_channels SET status='disabled',deleted_at=now(),updated_at=now() WHERE id=$1::text AND scope_id=$2::text AND deleted_at IS NULL`, id, scopeID)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

const reserveAttemptSQL = ` DO UPDATE SET
 attempts=CASE WHEN limits.window_started_at<excluded.window_started_at THEN 1 ELSE limits.attempts+1 END,
 window_started_at=excluded.window_started_at
 WHERE limits.window_started_at<excluded.window_started_at OR
 (limits.window_started_at=excluded.window_started_at AND limits.attempts<`

// Every worker and channel test shares one atomic reservation per send.
func (s *store) reserveChannel(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id string) (bool, error) {
	var attempts int
	err := q.QueryRow(ctx, `INSERT INTO notification_channel_limits AS limits(channel_id,scope_id,window_started_at,attempts)
 SELECT id,scope_id,date_trunc('minute',clock_timestamp()),1 FROM notification_channels WHERE id=$1
 ON CONFLICT(channel_id)`+reserveAttemptSQL+`(SELECT rate_limit_per_minute FROM notification_channels WHERE id=$1)) RETURNING attempts`, id).Scan(&attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, mapError(err)
}
func (s *store) ReserveChannelTest(ctx context.Context, id string) error {
	ok, err := s.reserveChannel(ctx, s.pool, id)
	if err == nil && !ok {
		return ErrChannelLimit
	}
	return err
}

// Tests never change the edit revision or invalidate queued deliveries.
// A slow test must not overwrite a newer result or follow a configuration change.
func (s *store) RecordChannelTest(ctx context.Context, channel NotificationChannel, result ChannelConnectionTest) error {
	_, err := s.pool.Exec(ctx, `UPDATE notification_channels SET last_connection_test=$4
 WHERE id=$1 AND scope_id=$2 AND config_version=$3 AND deleted_at IS NULL AND status='active'
 AND (last_connection_test IS NULL OR (last_connection_test->>'checked_at')::timestamptz <= $5)`,
		channel.ID, channel.ScopeID, channel.ConfigVersion, result, result.CheckedAt)
	return mapError(err)
}

// Drafts of the same provider in a scope share a quota across replicas.
func (s *store) ReserveChannelDraftTest(ctx context.Context, scopeID, kind string) error {
	var attempts int
	err := s.pool.QueryRow(ctx, `INSERT INTO notification_draft_test_limits AS limits(scope_id,kind,window_started_at,attempts)
 VALUES($1,$3,date_trunc('minute',clock_timestamp()),1)
 ON CONFLICT(scope_id,kind)`+reserveAttemptSQL+`$2) RETURNING attempts`, scopeID, DefaultChannelRateLimit, kind).Scan(&attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrChannelLimit
	}
	return mapError(err)
}
