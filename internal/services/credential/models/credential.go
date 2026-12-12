package models

import (
	"time"

	"github.com/weeb-vip/auth/internal/db"
)

const PasswordCredential CredentialTypes = "password"
const TokenCredential CredentialTypes = "token" // nolint

type CredentialTypes string

type Credential struct {
	db.BaseModel
	Username string          `json:"username"`
	UserID   string          `column:"user_id"`
	Value    string          `json:"password"`
	Type     CredentialTypes `json:"type"`
	Active   bool            `json:"active" default:"true"`
	// Disabled accounts cannot sign in or refresh. Set by an admin.
	Disabled   bool       `json:"disabled" gorm:"not null;default:false"`
	DisabledAt *time.Time `json:"disabled_at"`
}
