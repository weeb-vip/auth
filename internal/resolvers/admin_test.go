package resolvers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/weeb-vip/auth/config"
	"github.com/weeb-vip/auth/graph/model"
	"github.com/weeb-vip/auth/http/handlers/requestinfo"
	"github.com/weeb-vip/auth/internal/entities"
	"github.com/weeb-vip/auth/internal/services/account"
	CredentialModels "github.com/weeb-vip/auth/internal/services/credential/models"
	PasswordResetModels "github.com/weeb-vip/auth/internal/services/passwordreset/models"
	"github.com/weeb-vip/auth/mocks"
)

func adminCtx(userID string) context.Context {
	info := requestinfo.RequestInfo{Roles: []string{"admin"}}
	if userID != "" {
		info.UserID = &userID
	}

	return requestinfo.WithRequestInfo(context.Background(), info)
}

func svcErr(code string) error {
	return &entities.ServiceError{Code: code, Message: strings.ToLower(code)}
}

func sampleAccount(userID string) *account.Account {
	return &account.Account{
		UserID:    userID,
		Username:  userID + "@example.com",
		Active:    true,
		CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600)),
		Roles:     []string{"admin"},
	}
}

func TestToAdminAccount(t *testing.T) {
	t.Run("maps every field", func(t *testing.T) {
		got := toAdminAccount(sampleAccount("user_1"))
		assert.Equal(t, "user_1", got.ID)
		assert.Equal(t, "user_1@example.com", got.Username)
		require.NotNil(t, got.Email)
		assert.Equal(t, "user_1@example.com", *got.Email)
		assert.True(t, got.EmailVerified)
		assert.Equal(t, []string{"admin"}, got.Roles)
		assert.False(t, got.Disabled)
		require.NotNil(t, got.CreatedAt)
		assert.Equal(t, "2026-01-02T02:04:05Z", *got.CreatedAt)
	})

	t.Run("non-email usernames have no email; zero createdAt is null; roles never null", func(t *testing.T) {
		got := toAdminAccount(&account.Account{UserID: "user_2", Username: "plainname", Disabled: true})
		assert.Nil(t, got.Email)
		assert.Nil(t, got.CreatedAt)
		assert.NotNil(t, got.Roles)
		assert.Empty(t, got.Roles)
		assert.True(t, got.Disabled)
	})

	t.Run("display-name addresses are not treated as an email", func(t *testing.T) {
		assert.Nil(t, emailOf("Bob <bob@example.com>"))
		assert.NotNil(t, emailOf("bob@example.com"))
	})

	t.Run("nil stays nil", func(t *testing.T) {
		assert.Nil(t, toAdminAccount(nil))
	})
}

func TestAdminAccounts(t *testing.T) {
	ctrl := gomock.NewController(t)

	t.Run("passes search and paging through", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		search := "bob"
		svc.EXPECT().ListAccounts(gomock.Any(), "bob", 2, 50).Return(&account.AccountPage{
			Items: []*account.Account{sampleAccount("user_2"), sampleAccount("user_1")},
			Total: 52, Page: 2, Limit: 50,
		}, nil)

		page, err := AdminAccounts(adminCtx("user_1"), svc, &search, 2, 50)
		require.NoError(t, err)
		assert.Equal(t, 52, page.Total)
		assert.Equal(t, 2, page.Page)
		assert.Equal(t, 50, page.Limit)
		require.Len(t, page.Items, 2)
		assert.Equal(t, "user_2", page.Items[0].ID)
	})

	t.Run("nil search is empty", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().ListAccounts(gomock.Any(), "", 1, 500).Return(&account.AccountPage{Page: 1, Limit: 100}, nil)

		page, err := AdminAccounts(adminCtx("user_1"), svc, nil, 1, 500)
		require.NoError(t, err)
		assert.Equal(t, 100, page.Limit)
		assert.NotNil(t, page.Items)
	})

	t.Run("internal errors are hidden", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().ListAccounts(gomock.Any(), "", 1, 10).Return(nil, svcErr(account.ErrCodeInternal))

		_, err := AdminAccounts(adminCtx("user_1"), svc, nil, 1, 10)
		assert.Equal(t, account.ErrCodeInternal, gqlCode(t, err))
		assert.Contains(t, err.Error(), "internal error")
		assert.NotContains(t, err.Error(), "internal_error")
	})
}

func TestAdminAccount(t *testing.T) {
	ctrl := gomock.NewController(t)

	t.Run("found", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(sampleAccount("user_2"), nil)
		got, err := AdminAccount(adminCtx("user_1"), svc, "user_2")
		require.NoError(t, err)
		assert.Equal(t, "user_2", got.ID)
	})

	t.Run("not found is null", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccount(gomock.Any(), "user_x").Return(nil, nil)
		got, err := AdminAccount(adminCtx("user_1"), svc, "user_x")
		assert.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("unknown errors are hidden", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(nil, errors.New("boom"))
		_, err := AdminAccount(adminCtx("user_1"), svc, "user_2")
		assert.Equal(t, account.ErrCodeInternal, gqlCode(t, err))
	})
}

// mutation runs one admin mutation for the role/disable/verify table tests.
type mutation struct {
	name   string
	expect func(svc *mocks.MockAccountServiceImpl) *gomock.Call
	run    func(ctx context.Context, svc account.AccountServiceImpl) (interface{}, error)
}

func adminMutations() []mutation {
	return []mutation{
		{
			name: "grant role",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().GrantRole(gomock.Any(), "user_1", "user_2", "admin")
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl) (interface{}, error) {
				return AdminGrantRole(ctx, svc, "user_2", "admin")
			},
		},
		{
			name: "revoke role",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().RevokeRole(gomock.Any(), "user_1", "user_2", "admin")
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl) (interface{}, error) {
				return AdminRevokeRole(ctx, svc, "user_2", "admin")
			},
		},
		{
			name: "disable",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().SetDisabled(gomock.Any(), "user_1", "user_2", true)
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl) (interface{}, error) {
				return AdminSetDisabled(ctx, svc, "user_2", true)
			},
		},
		{
			name: "enable",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().SetDisabled(gomock.Any(), "user_1", "user_2", false)
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl) (interface{}, error) {
				return AdminSetDisabled(ctx, svc, "user_2", false)
			},
		},
		{
			name: "mark email verified",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().MarkEmailVerified(gomock.Any(), "user_2")
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl) (interface{}, error) {
				return AdminMarkEmailVerified(ctx, svc, "user_2")
			},
		},
	}
}

func TestAdminMutations(t *testing.T) {
	ctrl := gomock.NewController(t)

	for _, m := range adminMutations() {
		t.Run(m.name+" succeeds with the caller as actor", func(t *testing.T) {
			svc := mocks.NewMockAccountServiceImpl(ctrl)
			m.expect(svc).Return(sampleAccount("user_2"), nil)

			got, err := m.run(adminCtx("user_1"), svc)
			require.NoError(t, err)
			assert.Equal(t, "user_2", got.(*model.AdminAccount).ID)
		})

		t.Run(m.name+" passes through coded errors", func(t *testing.T) {
			for _, c := range []string{account.ErrCodeNotFound, account.ErrCodeInvalidRole, account.ErrCodeSelfLockout} {
				svc := mocks.NewMockAccountServiceImpl(ctrl)
				m.expect(svc).Return(nil, svcErr(c))

				_, err := m.run(adminCtx("user_1"), svc)
				assert.Equal(t, c, gqlCode(t, err))
			}
		})

		t.Run(m.name+" without a caller is UNAUTHORIZED", func(t *testing.T) {
			svc := mocks.NewMockAccountServiceImpl(ctrl)
			_, err := m.run(adminCtx(""), svc)
			assert.Equal(t, "UNAUTHORIZED", gqlCode(t, err))
		})
	}
}

// Self-lockout and the allowlist end to end through the real service.
func TestAdminSafetyRules(t *testing.T) {
	ctrl := gomock.NewController(t)
	accounts := mocks.NewMockAccountRepositoryImpl(ctrl)
	roleRepo := mocks.NewMockRoleRepositoryImpl(ctrl)
	svc := account.NewAccountService(accounts, roleRepo)
	ctx := adminCtx("user_1")

	_, err := AdminRevokeRole(ctx, svc, "user_1", "admin")
	assert.Equal(t, account.ErrCodeSelfLockout, gqlCode(t, err))

	_, err = AdminSetDisabled(ctx, svc, "user_1", true)
	assert.Equal(t, account.ErrCodeSelfLockout, gqlCode(t, err))

	_, err = AdminGrantRole(ctx, svc, "user_2", "owner")
	assert.Equal(t, account.ErrCodeInvalidRole, gqlCode(t, err))

	_, err = AdminRevokeRole(ctx, svc, "user_2", "owner")
	assert.Equal(t, account.ErrCodeInvalidRole, gqlCode(t, err))
}

type recordingResets struct {
	credentialIDs []string
}

func (r *recordingResets) PasswordResetRequest(_ context.Context, credentialID string) (*PasswordResetModels.PasswordReset, error) {
	r.credentialIDs = append(r.credentialIDs, credentialID)

	return &PasswordResetModels.PasswordReset{CredentialID: credentialID, OTT: "secret-ott"}, nil
}

func (r *recordingResets) ValidateAndConsumeToken(context.Context, string, string) error { return nil }

type recordingMail struct {
	to       []string
	template string
	values   map[string]string
	err      error
}

func (m *recordingMail) SendMail(_ context.Context, to []string, _ string, template string, values map[string]string) error {
	m.to = to
	m.template = template
	m.values = values

	return m.err
}

type credentialByUsername struct {
	MockCredentialService
	asked []string
}

func (c *credentialByUsername) GetCredentials(_ context.Context, username string) (*CredentialModels.Credential, error) {
	c.asked = append(c.asked, username)
	cred := &CredentialModels.Credential{UserID: "user_2", Username: username}
	cred.ID = "credential_2"

	return cred, nil
}

func TestAdminSendPasswordReset(t *testing.T) {
	ctrl := gomock.NewController(t)
	cfg := &config.Config{APPConfig: config.AppConfig{PasswordResetBaseURL: "https://weeb.vip/auth/password-reset"}}

	t.Run("runs the normal reset flow and returns only true", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(sampleAccount("user_2"), nil)
		creds := &credentialByUsername{}
		resets := &recordingResets{}
		mailer := &recordingMail{}

		ok, err := AdminSendPasswordReset(adminCtx("user_1"), svc, creds, resets, mailer, cfg, "user_2")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, []string{"user_2@example.com"}, creds.asked)
		assert.Equal(t, []string{"credential_2"}, resets.credentialIDs)
		assert.Equal(t, []string{"user_2@example.com"}, mailer.to)
		assert.Equal(t, "reset-password.mjml", mailer.template)
		assert.Contains(t, mailer.values["token_url"], "token=secret-ott")
	})

	t.Run("unknown account", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccount(gomock.Any(), "user_x").Return(nil, nil)
		_, err := AdminSendPasswordReset(adminCtx("user_1"), svc, &credentialByUsername{}, &recordingResets{}, &recordingMail{}, cfg, "user_x")
		assert.Equal(t, account.ErrCodeNotFound, gqlCode(t, err))
	})

	t.Run("account without an email address", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(&account.Account{UserID: "user_2", Username: "plain"}, nil)
		resets := &recordingResets{}
		_, err := AdminSendPasswordReset(adminCtx("user_1"), svc, &credentialByUsername{}, resets, &recordingMail{}, cfg, "user_2")
		assert.Equal(t, ErrCodeNoEmail, gqlCode(t, err))
		assert.Empty(t, resets.credentialIDs)
	})

	t.Run("lookup error", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(nil, svcErr(account.ErrCodeInternal))
		_, err := AdminSendPasswordReset(adminCtx("user_1"), svc, &credentialByUsername{}, &recordingResets{}, &recordingMail{}, cfg, "user_2")
		assert.Equal(t, account.ErrCodeInternal, gqlCode(t, err))
	})

	t.Run("mail failure is an error", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(sampleAccount("user_2"), nil)
		ok, err := AdminSendPasswordReset(adminCtx("user_1"), svc, &credentialByUsername{}, &recordingResets{}, &recordingMail{err: errors.New("smtp down")}, cfg, "user_2")
		assert.False(t, ok)
		assert.Equal(t, account.ErrCodeInternal, gqlCode(t, err))
		assert.NotContains(t, err.Error(), "secret-ott")
	})

	t.Run("without a caller is UNAUTHORIZED", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		_, err := AdminSendPasswordReset(adminCtx(""), svc, &credentialByUsername{}, &recordingResets{}, &recordingMail{}, cfg, "user_2")
		assert.Equal(t, "UNAUTHORIZED", gqlCode(t, err))
	})
}
