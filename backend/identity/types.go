package identity

import "time"

const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
	StatusLocked   = "locked"
)

type User struct {
	ID                 string    `json:"id"`
	Email              string    `json:"email"`
	Phone              string    `json:"phone"`
	Name               string    `json:"name"`
	Status             string    `json:"status"`
	MustChangePassword bool      `json:"must_change_password"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
	CreatedBy          string    `json:"created_by,omitempty"`
	UpdatedBy          string    `json:"updated_by,omitempty"`
}

type SessionMetadata struct {
	UserAgent string
	ClientIP  string
	RequestID string
}

type SessionTokens struct {
	AccessToken      string
	RefreshToken     string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
}

type BootstrapInput struct {
	ID       string
	Email    string
	Phone    string
	Name     string
	Password string
}

type UpdateUserInput struct {
	Name   *string
	Email  *string
	Phone  *string
	Status *string
}

type Preferences struct {
	Theme            string     `json:"theme"`
	SidebarMode      string     `json:"sidebar_mode"`
	SidebarCollapsed bool       `json:"sidebar_collapsed"`
	PageSize         int        `json:"page_size"`
	AutoLoadMore     bool       `json:"auto_load_more"`
	AvatarUpdatedAt  *time.Time `json:"avatar_updated_at,omitempty"`
}

type UpdatePreferencesInput struct {
	Theme            *string
	SidebarMode      *string
	SidebarCollapsed *bool
	PageSize         *int
	AutoLoadMore     *bool
}

type CreateUserInput struct {
	ID       string
	Email    string
	Phone    string
	Name     string
	Password string
}

type CreateUserResult struct {
	User            User
	OneTimePassword string
}
