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
	err = tx.QueryRow(ctx, `INSERT INTO notification_channels(scope_id,name,kind,webhook_url,status,rate_limit_per_minute,share_with_children,created_by,updated_by) VALUES($1::text,$2,$3,'configured',$4,$5,$6,NULLIF($7,'')::text,NULLIF($7,'')::text) RETURNING id::text`, item.ScopeID, item.Name, item.Kind, item.Status, item.RateLimitPerMinute, item.ShareWithChildren, authorization.ActorID(ctx)).Scan(&id)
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
	item.CreatedBy = authorization.ActorID(ctx)
	item.UpdatedBy = item.CreatedBy
	return item, nil
}
func (s *store) ListConfiguredChannels(ctx context.Context, scopeID string) ([]encryptedChannel, error) {
	rows, err := s.pool.Query(ctx, `SELECT channel.id::text,channel.scope_id::text,channel.name,channel.kind,channel.status,channel.rate_limit_per_minute,channel.share_with_children,channel.config_version,version.provider_config_ciphertext,version.key_version,COALESCE(channel.created_by,''),COALESCE(channel.updated_by,'') FROM notification_channels channel JOIN notification_channel_versions version ON version.channel_id=channel.id AND version.scope_id=channel.scope_id AND version.version=channel.config_version WHERE channel.deleted_at IS NULL AND (channel.scope_id=$1::text OR (channel.share_with_children AND resource_scope_contains(channel.scope_id,$1::text))) ORDER BY lower(channel.name),channel.id`, scopeID)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	items := []encryptedChannel{}
	for rows.Next() {
		var item encryptedChannel
		if err := rows.Scan(&item.Channel.ID, &item.Channel.ScopeID, &item.Channel.Name, &item.Channel.Kind, &item.Channel.Status, &item.Channel.RateLimitPerMinute, &item.Channel.ShareWithChildren, &item.Channel.ConfigVersion, &item.Ciphertext, &item.KeyVersion, &item.Channel.CreatedBy, &item.Channel.UpdatedBy); err != nil {
			return nil, err
		}
		item.Channel.Inherited = item.Channel.ScopeID != scopeID
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *store) ListConfiguredChannelsPage(ctx context.Context, scopeID, query string, page, pageSize int) (Page[encryptedChannel], error) {
	paged := page != 0 || pageSize != 0
	if paged && (page < 1 || pageSize < 1 || pageSize > 200) {
		return Page[encryptedChannel]{}, invalid("page must be positive and page_size must be between 1 and 200")
	}
	where := `channel.deleted_at IS NULL AND (channel.scope_id=$1::text OR (channel.share_with_children AND resource_scope_contains(channel.scope_id,$1::text)))`
	args := []any{scopeID}
	for _, term := range strings.Fields(query) {
		args = append(args, "%"+term+"%")
		position := fmt.Sprint(len(args))
		where += ` AND (channel.name ILIKE $` + position + ` OR channel.kind ILIKE $` + position + ` OR channel.status ILIKE $` + position + `)`
	}
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM notification_channels channel WHERE `+where, args...).Scan(&total); err != nil {
		return Page[encryptedChannel]{}, mapError(err)
	}
	queryText := `SELECT channel.id::text,channel.scope_id::text,channel.name,channel.kind,channel.status,channel.rate_limit_per_minute,channel.share_with_children,channel.config_version,version.provider_config_ciphertext,version.key_version,COALESCE(channel.created_by,''),COALESCE(channel.updated_by,'') FROM notification_channels channel JOIN notification_channel_versions version ON version.channel_id=channel.id AND version.scope_id=channel.scope_id AND version.version=channel.config_version WHERE ` + where + ` ORDER BY lower(channel.name),channel.id`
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
		if err := rows.Scan(&item.Channel.ID, &item.Channel.ScopeID, &item.Channel.Name, &item.Channel.Kind, &item.Channel.Status, &item.Channel.RateLimitPerMinute, &item.Channel.ShareWithChildren, &item.Channel.ConfigVersion, &item.Ciphertext, &item.KeyVersion, &item.Channel.CreatedBy, &item.Channel.UpdatedBy); err != nil {
			return Page[encryptedChannel]{}, err
		}
		item.Channel.Inherited = item.Channel.ScopeID != scopeID
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return Page[encryptedChannel]{}, err
	}
	if page == 0 {
		page, pageSize = 1, len(items)
	}
	return Page[encryptedChannel]{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
}
func (s *store) GetConfiguredChannel(ctx context.Context, id, scopeID string) (encryptedChannel, error) {
	var item encryptedChannel
	err := s.pool.QueryRow(ctx, `SELECT channel.id::text,channel.scope_id::text,channel.name,channel.kind,channel.status,channel.rate_limit_per_minute,channel.share_with_children,channel.config_version,version.provider_config_ciphertext,version.key_version,COALESCE(channel.created_by,''),COALESCE(channel.updated_by,'') FROM notification_channels channel JOIN notification_channel_versions version ON version.channel_id=channel.id AND version.scope_id=channel.scope_id AND version.version=channel.config_version WHERE channel.id=$1::text AND channel.scope_id=$2::text AND channel.deleted_at IS NULL`, id, scopeID).Scan(&item.Channel.ID, &item.Channel.ScopeID, &item.Channel.Name, &item.Channel.Kind, &item.Channel.Status, &item.Channel.RateLimitPerMinute, &item.Channel.ShareWithChildren, &item.Channel.ConfigVersion, &item.Ciphertext, &item.KeyVersion, &item.Channel.CreatedBy, &item.Channel.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return encryptedChannel{}, ErrNotFound
	}
	return item, mapError(err)
}
func (s *store) GetAccessibleConfiguredChannel(ctx context.Context, id, scopeID string) (encryptedChannel, error) {
	var item encryptedChannel
	err := s.pool.QueryRow(ctx, `SELECT channel.id::text,channel.scope_id::text,channel.name,channel.kind,channel.status,channel.rate_limit_per_minute,channel.share_with_children,channel.config_version,version.provider_config_ciphertext,version.key_version,COALESCE(channel.created_by,''),COALESCE(channel.updated_by,'') FROM notification_channels channel JOIN notification_channel_versions version ON version.channel_id=channel.id AND version.scope_id=channel.scope_id AND version.version=channel.config_version WHERE channel.id=$1::text AND channel.deleted_at IS NULL AND (channel.scope_id=$2::text OR (channel.share_with_children AND resource_scope_contains(channel.scope_id,$2::text)))`, id, scopeID).Scan(&item.Channel.ID, &item.Channel.ScopeID, &item.Channel.Name, &item.Channel.Kind, &item.Channel.Status, &item.Channel.RateLimitPerMinute, &item.Channel.ShareWithChildren, &item.Channel.ConfigVersion, &item.Ciphertext, &item.KeyVersion, &item.Channel.CreatedBy, &item.Channel.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return encryptedChannel{}, ErrNotFound
	}
	return item, mapError(err)
}
func (s *store) UpdateConfiguredChannel(ctx context.Context, item NotificationChannel, ciphertext []byte, keyVersion, configHash string) (NotificationChannel, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return NotificationChannel{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var version int
	err = tx.QueryRow(ctx, `UPDATE notification_channels SET name=$3,status=$4,rate_limit_per_minute=$5,share_with_children=$6,config_version=config_version+1,updated_by=NULLIF($7,'')::text,updated_at=now() WHERE id=$1::text AND scope_id=$2::text AND deleted_at IS NULL RETURNING config_version`, item.ID, item.ScopeID, item.Name, item.Status, item.RateLimitPerMinute, item.ShareWithChildren, authorization.ActorID(ctx)).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationChannel{}, ErrNotFound
	}
	if err != nil {
		return NotificationChannel{}, mapError(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO notification_channel_versions(scope_id,channel_id,version,provider_config_ciphertext,provider_config_hash,key_version) VALUES($1::text,$2::text,$3,$4,$5,$6)`, item.ScopeID, item.ID, version, ciphertext, configHash, keyVersion); err != nil {
		return NotificationChannel{}, mapError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return NotificationChannel{}, err
	}
	item.ConfigVersion = version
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
func (s *store) ReserveChannelTest(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO notification_channel_test_limits(channel_id,scope_id,window_started_at,attempts) SELECT id,scope_id,now(),1 FROM notification_channels WHERE id=$1::text ON CONFLICT(channel_id) DO UPDATE SET attempts=notification_channel_test_limits.attempts+1`, id)
	return mapError(err)
}
