package account

import (
	"context"
	"time"

	"github.com/weeb-vip/auth/internal/services/account/models"
)

// Account is the admin view of one account. It never carries the password hash.
type Account struct {
	UserID     string
	Username   string
	Active     bool // email verified
	Disabled   bool
	DisabledAt *time.Time
	CreatedAt  time.Time
	Roles      []string
}

// AccountPage is one page of an account search.
type AccountPage struct {
	Items []*Account
	Total int
	Page  int
	Limit int
}

// DailyCount is the number of sign-ups on one UTC day.
type DailyCount struct {
	Date  string // YYYY-MM-DD
	Count int
}

// AccountStats is the account summary of the admin overview.
type AccountStats struct {
	Total      int
	Unverified int
	Disabled   int
	Admins     int
	// SignupsPerDay has one entry per UTC day, oldest first, ending today.
	SignupsPerDay []DailyCount
}

// SessionAccess is what a new session needs to know about its account.
type SessionAccess struct {
	Roles    []string
	Disabled bool
}

// AccountServiceImpl manages roles and the disabled flag of accounts.
type AccountServiceImpl interface {
	// SessionAccess reads the account's current roles and disabled flag.
	// Unknown accounts (and guests) get no roles and are not disabled.
	SessionAccess(ctx context.Context, userID string) (*SessionAccess, error)
	// ListAccounts searches usernames (case-insensitive substring), newest
	// first. page is 1-based; limit is capped at MaxPageLimit.
	ListAccounts(ctx context.Context, search string, page, limit int) (*AccountPage, error)
	// GetAccount returns nil, nil when there is no such account.
	GetAccount(ctx context.Context, userID string) (*Account, error)
	// GetAccountByUsername returns nil, nil when there is no such account.
	GetAccountByUsername(ctx context.Context, username string) (*Account, error)
	// GrantRole gives userID a role; actorID is recorded as the granter.
	GrantRole(ctx context.Context, actorID, userID, role string) (*Account, error)
	// RevokeRole removes a role. An actor cannot revoke their own admin role.
	RevokeRole(ctx context.Context, actorID, userID, role string) (*Account, error)
	// SetDisabled disables or re-enables an account. An actor cannot disable themselves.
	SetDisabled(ctx context.Context, actorID, userID string, disabled bool) (*Account, error)
	// MarkEmailVerified activates the account as if it had verified its email.
	MarkEmailVerified(ctx context.Context, userID string) (*Account, error)
	// ListRoleGrants lists every role grant.
	ListRoleGrants(ctx context.Context) ([]models.AccountRole, error)
	// Stats counts accounts and the sign-ups of the last days UTC days
	// (including today); days is clamped to 1..MaxStatsDays.
	Stats(ctx context.Context, days int) (*AccountStats, error)
	// UsernamesByIDs maps each known user id to its username.
	UsernamesByIDs(ctx context.Context, userIDs []string) (map[string]string, error)
}
