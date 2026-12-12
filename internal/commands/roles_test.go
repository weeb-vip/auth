package commands

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/weeb-vip/auth/internal/services/account"
	"github.com/weeb-vip/auth/internal/services/account/models"
	"github.com/weeb-vip/auth/mocks"
)

func runRoles(t *testing.T, svc account.AccountServiceImpl, args ...string) (string, error) {
	t.Helper()
	cmd := newRolesCommand(func() account.AccountServiceImpl { return svc })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())

	return out.String(), err
}

func TestRolesGrant(t *testing.T) {
	ctrl := gomock.NewController(t)

	t.Run("grants by username, recording the CLI as granter", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccountByUsername(gomock.Any(), "me@weeb.vip").
			Return(&account.Account{UserID: "user_1", Username: "me@weeb.vip"}, nil)
		svc.EXPECT().GrantRole(gomock.Any(), "cli", "user_1", "Admin").
			Return(&account.Account{UserID: "user_1", Username: "me@weeb.vip", Roles: []string{"admin"}}, nil)

		out, err := runRoles(t, svc, "grant", "me@weeb.vip", "Admin")
		require.NoError(t, err)
		assert.Contains(t, out, "granted admin to me@weeb.vip (user_1); roles now: admin")
	})

	t.Run("unknown username", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccountByUsername(gomock.Any(), "nobody").Return(nil, nil)

		_, err := runRoles(t, svc, "grant", "nobody", "admin")
		assert.EqualError(t, err, `no account with username "nobody"`)
	})

	t.Run("lookup error", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccountByUsername(gomock.Any(), "me").Return(nil, errors.New("db down"))

		_, err := runRoles(t, svc, "grant", "me", "admin")
		assert.EqualError(t, err, "db down")
	})

	t.Run("service refuses (e.g. role not allowed)", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccountByUsername(gomock.Any(), "me").Return(&account.Account{UserID: "user_1"}, nil)
		svc.EXPECT().GrantRole(gomock.Any(), "cli", "user_1", "root").Return(nil, errors.New("unknown role"))

		_, err := runRoles(t, svc, "grant", "me", "root")
		assert.EqualError(t, err, "unknown role")
	})

	t.Run("needs two args", func(t *testing.T) {
		_, err := runRoles(t, mocks.NewMockAccountServiceImpl(ctrl), "grant", "me")
		assert.Error(t, err)
	})
}

func TestRolesRevoke(t *testing.T) {
	ctrl := gomock.NewController(t)

	t.Run("revokes with no actor, so no self-lockout applies", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccountByUsername(gomock.Any(), "me").Return(&account.Account{UserID: "user_1", Username: "me"}, nil)
		svc.EXPECT().RevokeRole(gomock.Any(), "", "user_1", "admin").
			Return(&account.Account{UserID: "user_1", Username: "me"}, nil)

		out, err := runRoles(t, svc, "revoke", "me", "admin")
		require.NoError(t, err)
		assert.Contains(t, out, "revoked admin from me (user_1)")
	})

	t.Run("unknown username", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccountByUsername(gomock.Any(), "x").Return(nil, nil)
		_, err := runRoles(t, svc, "revoke", "x", "admin")
		assert.Error(t, err)
	})

	t.Run("service error", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccountByUsername(gomock.Any(), "me").Return(&account.Account{UserID: "user_1"}, nil)
		svc.EXPECT().RevokeRole(gomock.Any(), "", "user_1", "admin").Return(nil, errors.New("db down"))
		_, err := runRoles(t, svc, "revoke", "me", "admin")
		assert.EqualError(t, err, "db down")
	})
}

func TestRolesList(t *testing.T) {
	ctrl := gomock.NewController(t)

	t.Run("prints a table", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		by := "cli"
		at := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
		svc.EXPECT().ListRoleGrants(gomock.Any()).Return([]models.AccountRole{
			{UserID: "user_1", Role: "admin", GrantedAt: at, GrantedBy: &by},
			{UserID: "user_gone", Role: "admin", GrantedAt: at},
		}, nil)
		svc.EXPECT().GetAccount(gomock.Any(), "user_1").Return(&account.Account{UserID: "user_1", Username: "me@weeb.vip"}, nil)
		svc.EXPECT().GetAccount(gomock.Any(), "user_gone").Return(nil, nil)

		out, err := runRoles(t, svc, "list")
		require.NoError(t, err)
		assert.Contains(t, out, "USERNAME")
		assert.Regexp(t, `me@weeb\.vip\s+user_1\s+admin\s+2026-12-12T10:00:00Z\s+cli`, out)
		assert.Regexp(t, `\?\s+user_gone\s+admin\s+2026-12-12T10:00:00Z\s+-`, out)
	})

	t.Run("error", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().ListRoleGrants(gomock.Any()).Return(nil, errors.New("db down"))
		_, err := runRoles(t, svc, "list")
		assert.EqualError(t, err, "db down")
	})
}
