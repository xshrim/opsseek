package inspection

import (
	"context"
	"github.com/jackc/pgx/v5"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
)

func recipientKey(kind string) string {
	switch kind {
	case "mail", "mailgun", "mailtrap", "sendgrid":
		return "receivers"
	case "twilio", "plivo", "textmagic":
		return "to"
	case "webhook":
		return "__recipient"
	case "telegram":
		return "chat_id"
	case "slack", "discord":
		return "channel_id"
	case "rocketchat":
		return "channel"
	case "googlechat":
		return "space"
	case "wechat", "viber":
		return "user_id"
	case "pagerduty":
		return "service_id"
	case "matrix":
		return "room_id"
	case "pushbullet":
		return "device"
	}
	return ""
}

var phonePattern = regexp.MustCompile(`^\+?[0-9]{3,32}$`)

func automatic(value string) bool {
	switch value {
	case "@actor", "@technical", "@operations", "@team":
		return true
	}
	return false
}
func validateRecipients(kind string, values []string) error {
	key := recipientKey(kind)
	for _, v := range values {
		if key == "" {
			return invalid("该通道仅支持固定接收终端")
		}
		if automatic(v) {
			if key != "receivers" && key != "to" && key != "__recipient" {
				return invalid("该通道需要填写原生接收对象 ID")
			}
			continue
		}
		if len(v) > 320 || strings.ContainsAny(v, "\r\n,\x00") {
			return invalid("通知对象格式无效")
		}
		switch key {
		case "receivers":
			addr, err := mail.ParseAddress(v)
			if err != nil || addr.Address != v {
				return invalid("请填写有效邮箱地址")
			}
		case "to":
			if !phonePattern.MatchString(v) {
				return invalid("请填写有效手机号码")
			}
		case "chat_id":
			if _, err := strconv.ParseInt(v, 10, 64); err != nil {
				return invalid("Telegram 接收对象必须是数字 ID")
			}
		}
	}
	return nil
}

type contact struct{ id, email, phone string }
type contacts map[string][]contact

func eventContacts(ctx context.Context, tx pgx.Tx, event Event) (contacts, error) {
	rows, err := tx.Query(ctx, `WITH roles AS (
 SELECT '@actor' AS role,$1::text AS uid
 UNION ALL SELECT '@technical',unnest(technical_owner_ids) FROM projects WHERE id=$2 AND team_id=$3 AND deleted_at IS NULL
 UNION ALL SELECT '@operations',unnest(operations_owner_ids) FROM projects WHERE id=$2 AND team_id=$3 AND deleted_at IS NULL
 UNION ALL SELECT '@team',unnest(owner_ids) FROM teams WHERE id=$3 AND deleted_at IS NULL
 ) SELECT role,coalesce(u.id,''),coalesce(email,''),coalesce(phone,'') FROM roles
 LEFT JOIN users u ON u.id=roles.uid AND u.status='active' AND u.deleted_at IS NULL ORDER BY role,uid`, event.ActorID, event.ProjectID, event.TeamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := contacts{}
	for rows.Next() {
		var role string
		var c contact
		if err := rows.Scan(&role, &c.id, &c.email, &c.phone); err != nil {
			return nil, err
		}
		result[role] = append(result[role], c)
	}
	return result, rows.Err()
}
func (c contacts) resolve(t NotificationTarget) ([]string, []string) {
	if len(t.Recipients) == 0 {
		return []string{""}, nil
	}
	var values, missing []string
	for _, v := range t.Recipients {
		if !automatic(v) {
			values = append(values, v)
			continue
		}
		if len(c[v]) == 0 {
			missing = append(missing, v)
		}
		for _, user := range c[v] {
			value := user.id
			switch recipientKey(t.ChannelKind) {
			case "receivers":
				value = user.email
			case "to":
				value = user.phone
			}
			if value == "" || validateRecipients(t.ChannelKind, []string{value}) != nil {
				missing = append(missing, v)
				continue
			}
			values = append(values, value)
		}
	}
	return distinctIDs(values), distinctIDs(missing)
}
