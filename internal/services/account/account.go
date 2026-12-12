package account

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/weeb-vip/auth/internal/roles"
	"github.com/weeb-vip/auth/internal/services/account/models"
	"github.com/weeb-vip/auth/internal/services/account/repositories"
	credentialModels "github.com/weeb-vip/auth/internal/services/credential/models"
	"github.com/weeb-vip/auth/internal/tracing"
)

const (
	// MaxPageLimit caps the page size of ListAccounts.
	MaxPageLimit = 100
	// DefaultPageLimit is used when the caller asks for a page size below 1.
	DefaultPageLimit = 20
	// MaxStatsDays caps the sign-up window of Stats.
	MaxStatsDays = 90
)

type AccountService struct {
	Accounts repositories.AccountRepositoryImpl
	Roles    repositories.RoleRepositoryImpl
	Now      func() time.Time
}

func NewAccountService(accounts repositories.AccountRepositoryImpl, roleRepo repositories.RoleRepositoryImpl) AccountServiceImpl {
	return &AccountService{Accounts: accounts, Roles: roleRepo, Now: time.Now}
}

func (s *AccountService) start(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	attrs = append(attrs, attribute.String("service", "account"))

	return tracing.GetTracer(ctx).Start(ctx, "AccountService."+name,
		trace.WithAttributes(attrs...),
		tracing.GetEnvironmentAttribute(),
	)
}

func (s *AccountService) SessionAccess(ctx context.Context, userID string) (*SessionAccess, error) {
	ctx, span := s.start(ctx, "SessionAccess", attribute.String("user.id", userID))
	defer span.End()

	// Guests have no account row and can never hold a role.
	if userID == "" || strings.HasPrefix(userID, "guest_") {
		return &SessionAccess{}, nil
	}

	cred, err := s.Accounts.FindByUserID(ctx, userID)
	if err != nil {
		return nil, errInternal(err)
	}

	userRoles, err := s.Roles.ListByUserID(ctx, userID)
	if err != nil {
		return nil, errInternal(err)
	}

	return &SessionAccess{
		Roles:    normalizeAll(userRoles),
		Disabled: cred != nil && cred.Disabled,
	}, nil
}

func (s *AccountService) ListAccounts(ctx context.Context, search string, page, limit int) (*AccountPage, error) {
	ctx, span := s.start(ctx, "ListAccounts", attribute.Int("page", page), attribute.Int("limit", limit))
	defer span.End()

	if page < 1 {
		page = 1
	}

	if limit < 1 {
		limit = DefaultPageLimit
	}

	if limit > MaxPageLimit {
		limit = MaxPageLimit
	}

	creds, total, err := s.Accounts.Search(ctx, search, (page-1)*limit, limit)
	if err != nil {
		return nil, errInternal(err)
	}

	ids := make([]string, 0, len(creds))
	for i := range creds {
		ids = append(ids, creds[i].UserID)
	}

	roleMap, err := s.Roles.ListByUserIDs(ctx, ids)
	if err != nil {
		return nil, errInternal(err)
	}

	items := make([]*Account, 0, len(creds))
	for i := range creds {
		items = append(items, toAccount(&creds[i], roleMap[creds[i].UserID]))
	}

	return &AccountPage{Items: items, Total: int(total), Page: page, Limit: limit}, nil
}

func (s *AccountService) GetAccount(ctx context.Context, userID string) (*Account, error) {
	ctx, span := s.start(ctx, "GetAccount", attribute.String("user.id", userID))
	defer span.End()

	cred, err := s.Accounts.FindByUserID(ctx, userID)
	if err != nil {
		return nil, errInternal(err)
	}

	return s.withRoles(ctx, cred)
}

func (s *AccountService) GetAccountByUsername(ctx context.Context, username string) (*Account, error) {
	ctx, span := s.start(ctx, "GetAccountByUsername")
	defer span.End()

	cred, err := s.Accounts.FindByUsername(ctx, username)
	if err != nil {
		return nil, errInternal(err)
	}

	return s.withRoles(ctx, cred)
}

func (s *AccountService) withRoles(ctx context.Context, cred *credentialModels.Credential) (*Account, error) {
	if cred == nil || cred.UserID == "" {
		return nil, nil
	}

	userRoles, err := s.Roles.ListByUserID(ctx, cred.UserID)
	if err != nil {
		return nil, errInternal(err)
	}

	return toAccount(cred, userRoles), nil
}

// mustGet loads an account that an admin action targets.
func (s *AccountService) mustGet(ctx context.Context, userID string) (*Account, error) {
	acc, err := s.GetAccount(ctx, userID)
	if err != nil {
		return nil, err
	}

	if acc == nil {
		return nil, errNotFound()
	}

	return acc, nil
}

func validRole(role string) (string, error) {
	normalized := roles.Normalize(role)
	if !roles.IsAllowed(normalized) {
		return "", newError(ErrCodeInvalidRole,
			fmt.Sprintf("unknown role %q (allowed: %s)", role, strings.Join(roles.Allowed(), ", ")))
	}

	return normalized, nil
}

func (s *AccountService) GrantRole(ctx context.Context, actorID, userID, role string) (*Account, error) {
	ctx, span := s.start(ctx, "GrantRole", attribute.String("user.id", userID), attribute.String("role", role))
	defer span.End()

	normalized, err := validRole(role)
	if err != nil {
		return nil, err
	}

	if _, err := s.mustGet(ctx, userID); err != nil {
		return nil, err
	}

	if err := s.Roles.Grant(ctx, userID, normalized, actorID, s.Now()); err != nil {
		return nil, errInternal(err)
	}

	return s.mustGet(ctx, userID)
}

func (s *AccountService) RevokeRole(ctx context.Context, actorID, userID, role string) (*Account, error) {
	ctx, span := s.start(ctx, "RevokeRole", attribute.String("user.id", userID), attribute.String("role", role))
	defer span.End()

	normalized, err := validRole(role)
	if err != nil {
		return nil, err
	}

	if actorID != "" && actorID == userID && normalized == roles.Admin {
		return nil, newError(ErrCodeSelfLockout, "you cannot revoke your own admin role")
	}

	if _, err := s.mustGet(ctx, userID); err != nil {
		return nil, err
	}

	if err := s.Roles.Revoke(ctx, userID, normalized); err != nil {
		return nil, errInternal(err)
	}

	return s.mustGet(ctx, userID)
}

func (s *AccountService) SetDisabled(ctx context.Context, actorID, userID string, disabled bool) (*Account, error) {
	ctx, span := s.start(ctx, "SetDisabled", attribute.String("user.id", userID), attribute.Bool("disabled", disabled))
	defer span.End()

	if disabled && actorID != "" && actorID == userID {
		return nil, newError(ErrCodeSelfLockout, "you cannot disable your own account")
	}

	if _, err := s.mustGet(ctx, userID); err != nil {
		return nil, err
	}

	if err := s.Accounts.SetDisabled(ctx, userID, disabled, s.Now()); err != nil {
		return nil, errInternal(err)
	}

	return s.mustGet(ctx, userID)
}

func (s *AccountService) MarkEmailVerified(ctx context.Context, userID string) (*Account, error) {
	ctx, span := s.start(ctx, "MarkEmailVerified", attribute.String("user.id", userID))
	defer span.End()

	if _, err := s.mustGet(ctx, userID); err != nil {
		return nil, err
	}

	if err := s.Accounts.MarkEmailVerified(ctx, userID); err != nil {
		return nil, errInternal(err)
	}

	return s.mustGet(ctx, userID)
}

func (s *AccountService) ListRoleGrants(ctx context.Context) ([]models.AccountRole, error) {
	ctx, span := s.start(ctx, "ListRoleGrants")
	defer span.End()

	rows, err := s.Roles.ListAll(ctx)
	if err != nil {
		return nil, errInternal(err)
	}

	return rows, nil
}

func (s *AccountService) Stats(ctx context.Context, days int) (*AccountStats, error) {
	ctx, span := s.start(ctx, "Stats", attribute.Int("days", days))
	defer span.End()

	if days < 1 {
		days = 1
	}

	if days > MaxStatsDays {
		days = MaxStatsDays
	}

	counts, err := s.Accounts.Counts(ctx)
	if err != nil {
		return nil, errInternal(err)
	}

	admins, err := s.Roles.CountUsersWithRole(ctx, roles.Admin)
	if err != nil {
		return nil, errInternal(err)
	}

	now := s.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	first := today.AddDate(0, 0, -(days - 1))

	byDay, err := s.Accounts.SignupsByDay(ctx, first)
	if err != nil {
		return nil, errInternal(err)
	}

	perDay := make([]DailyCount, 0, days)
	for day := first; !day.After(today); day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		perDay = append(perDay, DailyCount{Date: date, Count: byDay[date]})
	}

	return &AccountStats{
		Total:         int(counts.Total),
		Unverified:    int(counts.Unverified),
		Disabled:      int(counts.Disabled),
		Admins:        int(admins),
		SignupsPerDay: perDay,
	}, nil
}

func (s *AccountService) UsernamesByIDs(ctx context.Context, userIDs []string) (map[string]string, error) {
	ctx, span := s.start(ctx, "UsernamesByIDs", attribute.Int("ids", len(userIDs)))
	defer span.End()

	names, err := s.Accounts.UsernamesByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, errInternal(err)
	}

	return names, nil
}

func toAccount(cred *credentialModels.Credential, userRoles []string) *Account {
	return &Account{
		UserID:     cred.UserID,
		Username:   cred.Username,
		Active:     cred.Active,
		Disabled:   cred.Disabled,
		DisabledAt: cred.DisabledAt,
		CreatedAt:  cred.CreatedAt,
		Roles:      normalizeAll(userRoles),
	}
}

func normalizeAll(in []string) []string {
	out := make([]string, 0, len(in))

	for _, role := range in {
		if r := roles.Normalize(role); r != "" {
			out = append(out, r)
		}
	}

	return out
}
