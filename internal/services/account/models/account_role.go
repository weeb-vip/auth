package models

import "time"

// AccountRole is one role granted to one account.
type AccountRole struct {
	UserID    string    `gorm:"primaryKey;column:user_id"`
	Role      string    `gorm:"primaryKey;column:role"`
	GrantedAt time.Time `gorm:"column:granted_at"`
	// GrantedBy is the admin's user id, or "cli" for grants made with the CLI.
	GrantedBy *string `gorm:"column:granted_by"`
}

func (AccountRole) TableName() string {
	return "account_roles"
}
