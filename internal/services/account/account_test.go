package account_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/weeb-vip/auth/internal/entities"
	"github.com/weeb-vip/auth/internal/services/account"
	"github.com/weeb-vip/auth/internal/services/account/models"
	"github.com/weeb-vip/auth/internal/services/account/repositories"
	credentialModels "github.com/weeb-vip/auth/internal/services/credential/models"
	"github.com/weeb-vip/auth/mocks"
)

var errDB = errors.New("db down")

type fixture struct {
	accounts *mocks.MockAccountRepositoryImpl
	roles    *mocks.MockRoleRepositoryImpl
	svc      account.AccountServiceImpl
	now      time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := &fixture{
		accounts: mocks.NewMockAccountRepositoryImpl(ctrl),
		roles:    mocks.NewMockRoleRepositoryImpl(ctrl),
		now:      time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC),
	}
	f.svc = &account.AccountService{Accounts: f.accounts, Roles: f.roles, Now: func() time.Time { return f.now }}

	return f
}

func cred(userID, username string) *credentialModels.Credential {
	c := &credentialModels.Credential{UserID: userID, Username: username, Active: true}
	c.ID = "credential_" + userID
	c.CreatedAt = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	return c
}

func code(t *testing.T, err error) string {
	t.Helper()
	var se *entities.ServiceError
	require.True(t, errors.As(err, &se), "expected a ServiceError, got %v", err)

	return se.Code
}

// expectGet makes one GetAccount call find the account with the given roles.
func (f *fixture) expectGet(c *credentialModels.Credential, roles ...string) {
	f.accounts.EXPECT().FindByUserID(gomock.Any(), c.UserID).Return(c, nil)
	f.roles.EXPECT().ListByUserID(gomock.Any(), c.UserID).Return(roles, nil)
}

func TestNewAccountService(t *testing.T) {
	assert.NotNil(t, account.NewAccountService(nil, nil))
}

func TestSessionAccess(t *testing.T) {
	ctx := context.Background()

	t.Run("guests and empty ids skip the database", func(t *testing.T) {
		f := newFixture(t)
		for _, id := range []string{"", "guest_abc"} {
			access, err := f.svc.SessionAccess(ctx, id)
			require.NoError(t, err)
			assert.Empty(t, access.Roles)
			assert.False(t, access.Disabled)
		}
	})

	t.Run("reads roles and disabled flag fresh", func(t *testing.T) {
		f := newFixture(t)
		c := cred("user_1", "a@b.c")
		c.Disabled = true
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_1").Return(c, nil)
		f.roles.EXPECT().ListByUserID(gomock.Any(), "user_1").Return([]string{"ADMIN"}, nil)

		access, err := f.svc.SessionAccess(ctx, "user_1")
		require.NoError(t, err)
		assert.Equal(t, []string{"admin"}, access.Roles)
		assert.True(t, access.Disabled)
	})

	t.Run("unknown account gets no roles and is not disabled", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_x").Return(nil, nil)
		f.roles.EXPECT().ListByUserID(gomock.Any(), "user_x").Return(nil, nil)

		access, err := f.svc.SessionAccess(ctx, "user_x")
		require.NoError(t, err)
		assert.Empty(t, access.Roles)
		assert.False(t, access.Disabled)
	})

	t.Run("account lookup error", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_1").Return(nil, errDB)
		_, err := f.svc.SessionAccess(ctx, "user_1")
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})

	t.Run("role lookup error", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_1").Return(cred("user_1", "u"), nil)
		f.roles.EXPECT().ListByUserID(gomock.Any(), "user_1").Return(nil, errDB)
		_, err := f.svc.SessionAccess(ctx, "user_1")
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})
}

func TestListAccounts(t *testing.T) {
	ctx := context.Background()

	t.Run("pages, attaches roles in one query", func(t *testing.T) {
		f := newFixture(t)
		rows := []credentialModels.Credential{*cred("user_2", "b@x.io"), *cred("user_1", "a@x.io")}
		f.accounts.EXPECT().Search(gomock.Any(), "x.io", 10, 10).Return(rows, int64(12), nil)
		f.roles.EXPECT().ListByUserIDs(gomock.Any(), []string{"user_2", "user_1"}).
			Return(map[string][]string{"user_1": {"admin"}}, nil)

		page, err := f.svc.ListAccounts(ctx, "x.io", 2, 10)
		require.NoError(t, err)
		assert.Equal(t, 12, page.Total)
		assert.Equal(t, 2, page.Page)
		assert.Equal(t, 10, page.Limit)
		require.Len(t, page.Items, 2)
		assert.Equal(t, "user_2", page.Items[0].UserID)
		assert.Empty(t, page.Items[0].Roles)
		assert.Equal(t, []string{"admin"}, page.Items[1].Roles)
	})

	t.Run("caps limit at 100", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().Search(gomock.Any(), "", 0, 100).Return(nil, int64(0), nil)
		f.roles.EXPECT().ListByUserIDs(gomock.Any(), []string{}).Return(map[string][]string{}, nil)

		page, err := f.svc.ListAccounts(ctx, "", 1, 1000)
		require.NoError(t, err)
		assert.Equal(t, 100, page.Limit)
		assert.Empty(t, page.Items)
	})

	t.Run("page below 1 and limit below 1 fall back to defaults", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().Search(gomock.Any(), "", 0, account.DefaultPageLimit).Return(nil, int64(0), nil)
		f.roles.EXPECT().ListByUserIDs(gomock.Any(), gomock.Any()).Return(map[string][]string{}, nil)

		page, err := f.svc.ListAccounts(ctx, "", 0, 0)
		require.NoError(t, err)
		assert.Equal(t, 1, page.Page)
		assert.Equal(t, account.DefaultPageLimit, page.Limit)
	})

	t.Run("search error", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().Search(gomock.Any(), "", 0, 10).Return(nil, int64(0), errDB)
		_, err := f.svc.ListAccounts(ctx, "", 1, 10)
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})

	t.Run("roles error", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().Search(gomock.Any(), "", 0, 10).Return([]credentialModels.Credential{*cred("user_1", "u")}, int64(1), nil)
		f.roles.EXPECT().ListByUserIDs(gomock.Any(), gomock.Any()).Return(nil, errDB)
		_, err := f.svc.ListAccounts(ctx, "", 1, 10)
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})
}

func TestGetAccount(t *testing.T) {
	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		f := newFixture(t)
		c := cred("user_1", "a@b.c")
		f.expectGet(c, "admin")

		acc, err := f.svc.GetAccount(ctx, "user_1")
		require.NoError(t, err)
		assert.Equal(t, "user_1", acc.UserID)
		assert.Equal(t, "a@b.c", acc.Username)
		assert.True(t, acc.Active)
		assert.Equal(t, c.CreatedAt, acc.CreatedAt)
		assert.Equal(t, []string{"admin"}, acc.Roles)
	})

	t.Run("not found is nil, nil", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_x").Return(nil, nil)
		acc, err := f.svc.GetAccount(ctx, "user_x")
		assert.NoError(t, err)
		assert.Nil(t, acc)
	})

	t.Run("lookup error", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_1").Return(nil, errDB)
		_, err := f.svc.GetAccount(ctx, "user_1")
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})

	t.Run("roles error", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_1").Return(cred("user_1", "u"), nil)
		f.roles.EXPECT().ListByUserID(gomock.Any(), "user_1").Return(nil, errDB)
		_, err := f.svc.GetAccount(ctx, "user_1")
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})

	t.Run("by username", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUsername(gomock.Any(), "a@b.c").Return(cred("user_1", "a@b.c"), nil)
		f.roles.EXPECT().ListByUserID(gomock.Any(), "user_1").Return(nil, nil)
		acc, err := f.svc.GetAccountByUsername(ctx, "a@b.c")
		require.NoError(t, err)
		assert.Equal(t, "user_1", acc.UserID)
	})

	t.Run("by username error", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUsername(gomock.Any(), "a@b.c").Return(nil, errDB)
		_, err := f.svc.GetAccountByUsername(ctx, "a@b.c")
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})
}

func TestGrantRole(t *testing.T) {
	ctx := context.Background()

	t.Run("grants a normalized allowed role and records the granter", func(t *testing.T) {
		f := newFixture(t)
		c := cred("user_2", "b@x.io")
		f.expectGet(c)
		f.roles.EXPECT().Grant(gomock.Any(), "user_2", "admin", "user_1", f.now).Return(nil)
		f.expectGet(c, "admin")

		acc, err := f.svc.GrantRole(ctx, "user_1", "user_2", " Admin ")
		require.NoError(t, err)
		assert.Equal(t, []string{"admin"}, acc.Roles)
	})

	t.Run("rejects roles outside the allowlist", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.GrantRole(ctx, "user_1", "user_2", "superuser")
		assert.Equal(t, account.ErrCodeInvalidRole, code(t, err))
	})

	t.Run("unknown account", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_x").Return(nil, nil)
		_, err := f.svc.GrantRole(ctx, "user_1", "user_x", "admin")
		assert.Equal(t, account.ErrCodeNotFound, code(t, err))
	})

	t.Run("lookup error", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_2").Return(nil, errDB)
		_, err := f.svc.GrantRole(ctx, "user_1", "user_2", "admin")
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})

	t.Run("store error", func(t *testing.T) {
		f := newFixture(t)
		f.expectGet(cred("user_2", "b"))
		f.roles.EXPECT().Grant(gomock.Any(), "user_2", "admin", "user_1", f.now).Return(errDB)
		_, err := f.svc.GrantRole(ctx, "user_1", "user_2", "admin")
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})
}

func TestRevokeRole(t *testing.T) {
	ctx := context.Background()

	t.Run("revokes", func(t *testing.T) {
		f := newFixture(t)
		c := cred("user_2", "b")
		f.expectGet(c, "admin")
		f.roles.EXPECT().Revoke(gomock.Any(), "user_2", "admin").Return(nil)
		f.expectGet(c)

		acc, err := f.svc.RevokeRole(ctx, "user_1", "user_2", "ADMIN")
		require.NoError(t, err)
		assert.Empty(t, acc.Roles)
	})

	t.Run("an admin cannot revoke their own admin role", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.RevokeRole(ctx, "user_1", "user_1", "Admin")
		assert.Equal(t, account.ErrCodeSelfLockout, code(t, err))
	})

	t.Run("the CLI (no actor) may revoke anyone", func(t *testing.T) {
		f := newFixture(t)
		c := cred("user_1", "a")
		f.expectGet(c, "admin")
		f.roles.EXPECT().Revoke(gomock.Any(), "user_1", "admin").Return(nil)
		f.expectGet(c)

		_, err := f.svc.RevokeRole(ctx, "", "user_1", "admin")
		assert.NoError(t, err)
	})

	t.Run("rejects roles outside the allowlist", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.RevokeRole(ctx, "user_1", "user_2", "root")
		assert.Equal(t, account.ErrCodeInvalidRole, code(t, err))
	})

	t.Run("unknown account", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_x").Return(nil, nil)
		_, err := f.svc.RevokeRole(ctx, "user_1", "user_x", "admin")
		assert.Equal(t, account.ErrCodeNotFound, code(t, err))
	})

	t.Run("store error", func(t *testing.T) {
		f := newFixture(t)
		f.expectGet(cred("user_2", "b"), "admin")
		f.roles.EXPECT().Revoke(gomock.Any(), "user_2", "admin").Return(errDB)
		_, err := f.svc.RevokeRole(ctx, "user_1", "user_2", "admin")
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})
}

func TestSetDisabled(t *testing.T) {
	ctx := context.Background()

	t.Run("disables", func(t *testing.T) {
		f := newFixture(t)
		c := cred("user_2", "b")
		f.expectGet(c)
		f.accounts.EXPECT().SetDisabled(gomock.Any(), "user_2", true, f.now).Return(nil)
		disabled := *c
		disabled.Disabled = true
		disabled.DisabledAt = &f.now
		f.expectGet(&disabled)

		acc, err := f.svc.SetDisabled(ctx, "user_1", "user_2", true)
		require.NoError(t, err)
		assert.True(t, acc.Disabled)
		assert.Equal(t, f.now, *acc.DisabledAt)
	})

	t.Run("an admin cannot disable themselves", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.SetDisabled(ctx, "user_1", "user_1", true)
		assert.Equal(t, account.ErrCodeSelfLockout, code(t, err))
	})

	t.Run("re-enabling yourself is allowed", func(t *testing.T) {
		f := newFixture(t)
		c := cred("user_1", "a")
		f.expectGet(c)
		f.accounts.EXPECT().SetDisabled(gomock.Any(), "user_1", false, f.now).Return(nil)
		f.expectGet(c)

		_, err := f.svc.SetDisabled(ctx, "user_1", "user_1", false)
		assert.NoError(t, err)
	})

	t.Run("unknown account", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_x").Return(nil, nil)
		_, err := f.svc.SetDisabled(ctx, "user_1", "user_x", true)
		assert.Equal(t, account.ErrCodeNotFound, code(t, err))
	})

	t.Run("store error", func(t *testing.T) {
		f := newFixture(t)
		f.expectGet(cred("user_2", "b"))
		f.accounts.EXPECT().SetDisabled(gomock.Any(), "user_2", true, f.now).Return(errDB)
		_, err := f.svc.SetDisabled(ctx, "user_1", "user_2", true)
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})
}

func TestMarkEmailVerified(t *testing.T) {
	ctx := context.Background()

	t.Run("activates", func(t *testing.T) {
		f := newFixture(t)
		c := cred("user_2", "b")
		c.Active = false
		f.expectGet(c)
		f.accounts.EXPECT().MarkEmailVerified(gomock.Any(), "user_2").Return(nil)
		f.expectGet(cred("user_2", "b"))

		acc, err := f.svc.MarkEmailVerified(ctx, "user_2")
		require.NoError(t, err)
		assert.True(t, acc.Active)
	})

	t.Run("unknown account", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().FindByUserID(gomock.Any(), "user_x").Return(nil, nil)
		_, err := f.svc.MarkEmailVerified(ctx, "user_x")
		assert.Equal(t, account.ErrCodeNotFound, code(t, err))
	})

	t.Run("store error", func(t *testing.T) {
		f := newFixture(t)
		f.expectGet(cred("user_2", "b"))
		f.accounts.EXPECT().MarkEmailVerified(gomock.Any(), "user_2").Return(errDB)
		_, err := f.svc.MarkEmailVerified(ctx, "user_2")
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})
}

func TestListRoleGrants(t *testing.T) {
	ctx := context.Background()

	t.Run("lists", func(t *testing.T) {
		f := newFixture(t)
		rows := []models.AccountRole{{UserID: "user_1", Role: "admin"}}
		f.roles.EXPECT().ListAll(gomock.Any()).Return(rows, nil)
		got, err := f.svc.ListRoleGrants(ctx)
		require.NoError(t, err)
		assert.Equal(t, rows, got)
	})

	t.Run("error", func(t *testing.T) {
		f := newFixture(t)
		f.roles.EXPECT().ListAll(gomock.Any()).Return(nil, errDB)
		_, err := f.svc.ListRoleGrants(ctx)
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})
}

func TestErrAccountDisabled(t *testing.T) {
	err := account.ErrAccountDisabled()
	assert.Equal(t, account.ErrCodeAccountDisabled, err.Code)
	assert.Equal(t, "account is disabled", err.Error())
}

func TestStats(t *testing.T) {
	ctx := context.Background()

	t.Run("fills every day of the window, oldest first, ending today", func(t *testing.T) {
		f := newFixture(t)
		f.now = time.Date(2026, 12, 12, 23, 30, 0, 0, time.FixedZone("x", -3600)) // 13 Dec 00:30 UTC
		f.accounts.EXPECT().Counts(gomock.Any()).Return(&repositories.AccountCounts{Total: 40, Unverified: 3, Disabled: 2}, nil)
		f.roles.EXPECT().CountUsersWithRole(gomock.Any(), "admin").Return(int64(2), nil)
		f.accounts.EXPECT().SignupsByDay(gomock.Any(), time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)).
			Return(map[string]int{"2026-12-11": 5, "2026-12-13": 1}, nil)

		stats, err := f.svc.Stats(ctx, 3)
		require.NoError(t, err)
		assert.Equal(t, 40, stats.Total)
		assert.Equal(t, 3, stats.Unverified)
		assert.Equal(t, 2, stats.Disabled)
		assert.Equal(t, 2, stats.Admins)
		assert.Equal(t, []account.DailyCount{
			{Date: "2026-12-11", Count: 5},
			{Date: "2026-12-12", Count: 0},
			{Date: "2026-12-13", Count: 1},
		}, stats.SignupsPerDay)
	})

	t.Run("clamps days", func(t *testing.T) {
		for _, tc := range []struct{ in, want int }{{0, 1}, {-5, 1}, {500, account.MaxStatsDays}} {
			f := newFixture(t)
			f.accounts.EXPECT().Counts(gomock.Any()).Return(&repositories.AccountCounts{}, nil)
			f.roles.EXPECT().CountUsersWithRole(gomock.Any(), "admin").Return(int64(0), nil)
			f.accounts.EXPECT().SignupsByDay(gomock.Any(), gomock.Any()).Return(map[string]int{}, nil)

			stats, err := f.svc.Stats(ctx, tc.in)
			require.NoError(t, err)
			assert.Len(t, stats.SignupsPerDay, tc.want)
		}
	})

	t.Run("errors are internal", func(t *testing.T) {
		f := newFixture(t)
		f.accounts.EXPECT().Counts(gomock.Any()).Return(nil, errDB)
		_, err := f.svc.Stats(ctx, 7)
		assert.Equal(t, account.ErrCodeInternal, code(t, err))

		f = newFixture(t)
		f.accounts.EXPECT().Counts(gomock.Any()).Return(&repositories.AccountCounts{}, nil)
		f.roles.EXPECT().CountUsersWithRole(gomock.Any(), "admin").Return(int64(0), errDB)
		_, err = f.svc.Stats(ctx, 7)
		assert.Equal(t, account.ErrCodeInternal, code(t, err))

		f = newFixture(t)
		f.accounts.EXPECT().Counts(gomock.Any()).Return(&repositories.AccountCounts{}, nil)
		f.roles.EXPECT().CountUsersWithRole(gomock.Any(), "admin").Return(int64(0), nil)
		f.accounts.EXPECT().SignupsByDay(gomock.Any(), gomock.Any()).Return(nil, errDB)
		_, err = f.svc.Stats(ctx, 7)
		assert.Equal(t, account.ErrCodeInternal, code(t, err))
	})
}

func TestUsernamesByIDs(t *testing.T) {
	ctx := context.Background()

	f := newFixture(t)
	f.accounts.EXPECT().UsernamesByUserIDs(gomock.Any(), []string{"u1", "u2"}).Return(map[string]string{"u1": "james"}, nil)
	names, err := f.svc.UsernamesByIDs(ctx, []string{"u1", "u2"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"u1": "james"}, names)

	f.accounts.EXPECT().UsernamesByUserIDs(gomock.Any(), []string{"u1"}).Return(nil, errDB)
	_, err = f.svc.UsernamesByIDs(ctx, []string{"u1"})
	assert.Equal(t, account.ErrCodeInternal, code(t, err))
}
