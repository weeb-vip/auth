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
	"github.com/weeb-vip/auth/internal/services/audit"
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

	t.Run("profile is a user-service reference keyed by the user id", func(t *testing.T) {
		got := toAdminAccount(sampleAccount("user_1"))
		require.NotNil(t, got.Profile)
		assert.Equal(t, &model.PublicUser{ID: "user_1"}, got.Profile)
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
	run    func(ctx context.Context, svc account.AccountServiceImpl, rec audit.Recorder) (interface{}, error)
	// What the audit trail should record on success.
	action string
	detail map[string]string
}

// recordingAudit is an audit.Recorder that keeps what it is given.
type recordingAudit struct {
	entries []audit.Entry
	err     error
}

func (r *recordingAudit) Record(_ context.Context, entry audit.Entry) error {
	r.entries = append(r.entries, entry)

	return r.err
}

func adminMutations() []mutation {
	return []mutation{
		{
			name: "grant role",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().GrantRole(gomock.Any(), "user_1", "user_2", "admin")
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl, rec audit.Recorder) (interface{}, error) {
				return AdminGrantRole(ctx, svc, rec, "user_2", "admin")
			},
			action: audit.ActionGrantRole, detail: map[string]string{"role": "admin"},
		},
		{
			name: "revoke role",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().RevokeRole(gomock.Any(), "user_1", "user_2", "admin")
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl, rec audit.Recorder) (interface{}, error) {
				return AdminRevokeRole(ctx, svc, rec, "user_2", "admin")
			},
			action: audit.ActionRevokeRole, detail: map[string]string{"role": "admin"},
		},
		{
			name: "disable",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().SetDisabled(gomock.Any(), "user_1", "user_2", true)
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl, rec audit.Recorder) (interface{}, error) {
				return AdminSetDisabled(ctx, svc, rec, "user_2", true)
			},
			action: audit.ActionDisableAccount,
		},
		{
			name: "enable",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().SetDisabled(gomock.Any(), "user_1", "user_2", false)
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl, rec audit.Recorder) (interface{}, error) {
				return AdminSetDisabled(ctx, svc, rec, "user_2", false)
			},
			action: audit.ActionEnableAccount,
		},
		{
			name: "mark email verified",
			expect: func(svc *mocks.MockAccountServiceImpl) *gomock.Call {
				return svc.EXPECT().MarkEmailVerified(gomock.Any(), "user_2")
			},
			run: func(ctx context.Context, svc account.AccountServiceImpl, rec audit.Recorder) (interface{}, error) {
				return AdminMarkEmailVerified(ctx, svc, rec, "user_2")
			},
			action: audit.ActionMarkEmailVerified,
		},
	}
}

func TestAdminMutations(t *testing.T) {
	ctrl := gomock.NewController(t)

	for _, m := range adminMutations() {
		t.Run(m.name+" succeeds with the caller as actor", func(t *testing.T) {
			svc := mocks.NewMockAccountServiceImpl(ctrl)
			m.expect(svc).Return(sampleAccount("user_2"), nil)
			rec := &recordingAudit{}

			got, err := m.run(adminCtx("user_1"), svc, rec)
			require.NoError(t, err)
			assert.Equal(t, "user_2", got.(*model.AdminAccount).ID)
			require.Len(t, rec.entries, 1)
			assert.Equal(t, audit.Entry{ActorID: "user_1", Action: m.action, TargetID: "user_2", Detail: m.detail}, rec.entries[0])
		})

		t.Run(m.name+" still succeeds when the audit write fails", func(t *testing.T) {
			svc := mocks.NewMockAccountServiceImpl(ctrl)
			m.expect(svc).Return(sampleAccount("user_2"), nil)

			_, err := m.run(adminCtx("user_1"), svc, &recordingAudit{err: errors.New("db down")})
			require.NoError(t, err)
		})

		t.Run(m.name+" passes through coded errors", func(t *testing.T) {
			for _, c := range []string{account.ErrCodeNotFound, account.ErrCodeInvalidRole, account.ErrCodeSelfLockout} {
				svc := mocks.NewMockAccountServiceImpl(ctrl)
				m.expect(svc).Return(nil, svcErr(c))
				rec := &recordingAudit{}

				_, err := m.run(adminCtx("user_1"), svc, rec)
				assert.Equal(t, c, gqlCode(t, err))
				assert.Empty(t, rec.entries, "failed actions are not audited")
			}
		})

		t.Run(m.name+" without a caller is UNAUTHORIZED", func(t *testing.T) {
			svc := mocks.NewMockAccountServiceImpl(ctrl)
			_, err := m.run(adminCtx(""), svc, &recordingAudit{})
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

	_, err := AdminRevokeRole(ctx, svc, &recordingAudit{}, "user_1", "admin")
	assert.Equal(t, account.ErrCodeSelfLockout, gqlCode(t, err))

	_, err = AdminSetDisabled(ctx, svc, &recordingAudit{}, "user_1", true)
	assert.Equal(t, account.ErrCodeSelfLockout, gqlCode(t, err))

	_, err = AdminGrantRole(ctx, svc, &recordingAudit{}, "user_2", "owner")
	assert.Equal(t, account.ErrCodeInvalidRole, gqlCode(t, err))

	_, err = AdminRevokeRole(ctx, svc, &recordingAudit{}, "user_2", "owner")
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
		rec := &recordingAudit{}
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(sampleAccount("user_2"), nil)
		creds := &credentialByUsername{}
		resets := &recordingResets{}
		mailer := &recordingMail{}

		ok, err := AdminSendPasswordReset(adminCtx("user_1"), svc, rec, creds, resets, mailer, cfg, "user_2")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, []string{"user_2@example.com"}, creds.asked)
		assert.Equal(t, []string{"credential_2"}, resets.credentialIDs)
		assert.Equal(t, []string{"user_2@example.com"}, mailer.to)
		assert.Equal(t, "reset-password.mjml", mailer.template)
		assert.Contains(t, mailer.values["token_url"], "token=secret-ott")
		require.Len(t, rec.entries, 1)
		assert.Equal(t, audit.Entry{ActorID: "user_1", Action: audit.ActionSendPasswordReset, TargetID: "user_2"}, rec.entries[0])
	})

	t.Run("unknown account", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		rec := &recordingAudit{}
		svc.EXPECT().GetAccount(gomock.Any(), "user_x").Return(nil, nil)
		_, err := AdminSendPasswordReset(adminCtx("user_1"), svc, rec, &credentialByUsername{}, &recordingResets{}, &recordingMail{}, cfg, "user_x")
		assert.Equal(t, account.ErrCodeNotFound, gqlCode(t, err))
	})

	t.Run("account without an email address", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		rec := &recordingAudit{}
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(&account.Account{UserID: "user_2", Username: "plain"}, nil)
		resets := &recordingResets{}
		_, err := AdminSendPasswordReset(adminCtx("user_1"), svc, rec, &credentialByUsername{}, resets, &recordingMail{}, cfg, "user_2")
		assert.Equal(t, ErrCodeNoEmail, gqlCode(t, err))
		assert.Empty(t, resets.credentialIDs)
	})

	t.Run("lookup error", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		rec := &recordingAudit{}
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(nil, svcErr(account.ErrCodeInternal))
		_, err := AdminSendPasswordReset(adminCtx("user_1"), svc, rec, &credentialByUsername{}, &recordingResets{}, &recordingMail{}, cfg, "user_2")
		assert.Equal(t, account.ErrCodeInternal, gqlCode(t, err))
	})

	t.Run("mail failure is an error", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		rec := &recordingAudit{}
		svc.EXPECT().GetAccount(gomock.Any(), "user_2").Return(sampleAccount("user_2"), nil)
		ok, err := AdminSendPasswordReset(adminCtx("user_1"), svc, rec, &credentialByUsername{}, &recordingResets{}, &recordingMail{err: errors.New("smtp down")}, cfg, "user_2")
		assert.False(t, ok)
		assert.Equal(t, account.ErrCodeInternal, gqlCode(t, err))
		assert.NotContains(t, err.Error(), "secret-ott")
		assert.Empty(t, rec.entries)
	})

	t.Run("without a caller is UNAUTHORIZED", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		rec := &recordingAudit{}
		_, err := AdminSendPasswordReset(adminCtx(""), svc, rec, &credentialByUsername{}, &recordingResets{}, &recordingMail{}, cfg, "user_2")
		assert.Equal(t, "UNAUTHORIZED", gqlCode(t, err))
	})
}

func TestAdminAccountStats(t *testing.T) {
	ctrl := gomock.NewController(t)

	t.Run("maps the stats", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().Stats(gomock.Any(), 7).Return(&account.AccountStats{
			Total: 10, Unverified: 3, Disabled: 1, Admins: 2,
			SignupsPerDay: []account.DailyCount{{Date: "2026-12-11", Count: 4}, {Date: "2026-12-12", Count: 0}},
		}, nil)

		got, err := AdminAccountStats(adminCtx("user_1"), svc, 7)
		require.NoError(t, err)
		assert.Equal(t, 10, got.Total)
		assert.Equal(t, 3, got.Unverified)
		assert.Equal(t, 1, got.Disabled)
		assert.Equal(t, 2, got.Admins)
		require.Len(t, got.SignupsPerDay, 2)
		assert.Equal(t, model.AdminDailyCount{Date: "2026-12-11", Count: 4}, *got.SignupsPerDay[0])
	})

	t.Run("internal errors are hidden", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().Stats(gomock.Any(), 7).Return(nil, svcErr(account.ErrCodeInternal))

		_, err := AdminAccountStats(adminCtx("user_1"), svc, 7)
		assert.Equal(t, account.ErrCodeInternal, gqlCode(t, err))
	})
}

type fakeAuditList struct {
	recordingAudit
	entries   []*audit.Entry
	err       error
	gotLimit  int
	gotBefore string
}

func (f *fakeAuditList) List(_ context.Context, limit int, before string) ([]*audit.Entry, error) {
	f.gotLimit, f.gotBefore = limit, before

	return f.entries, f.err
}

func TestAdminAuditLog(t *testing.T) {
	ctrl := gomock.NewController(t)
	at := time.Date(2026, 12, 12, 11, 42, 0, 0, time.FixedZone("x", 3600))

	t.Run("resolves actor and target usernames in one lookup", func(t *testing.T) {
		log := &fakeAuditList{entries: []*audit.Entry{
			{ID: "a2", At: at, ActorID: "user_1", Action: audit.ActionGrantRole, TargetID: "user_2", Detail: map[string]string{"role": "admin"}},
			{ID: "a1", At: at, ActorID: "user_1", Action: audit.ActionDisableAccount, TargetID: "user_gone"},
			{ID: "a0", At: at, ActorID: "user_gone", Action: audit.ActionMarkEmailVerified},
		}}
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().UsernamesByIDs(gomock.Any(), []string{"user_1", "user_2", "user_gone"}).
			Return(map[string]string{"user_1": "james", "user_2": "mika"}, nil)
		before := "a3"

		got, err := AdminAuditLog(adminCtx("user_1"), log, svc, 8, &before)
		require.NoError(t, err)
		assert.Equal(t, 8, log.gotLimit)
		assert.Equal(t, "a3", log.gotBefore)
		require.Len(t, got, 3)

		assert.Equal(t, "a2", got[0].ID)
		assert.Equal(t, "2026-12-12T10:42:00Z", got[0].At)
		assert.Equal(t, "james", *got[0].ActorUsername)
		assert.Equal(t, "user_2", *got[0].TargetID)
		assert.Equal(t, "mika", *got[0].TargetUsername)
		assert.JSONEq(t, `{"role":"admin"}`, got[0].Detail)

		assert.Equal(t, "user_gone", *got[1].TargetID)
		assert.Nil(t, got[1].TargetUsername, "deleted accounts have no username")
		assert.JSONEq(t, `{}`, got[1].Detail)

		assert.Nil(t, got[2].ActorUsername)
		assert.Nil(t, got[2].TargetID)
	})

	t.Run("no cursor is the first page", func(t *testing.T) {
		log := &fakeAuditList{}
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		svc.EXPECT().UsernamesByIDs(gomock.Any(), []string{}).Return(map[string]string{}, nil)

		got, err := AdminAuditLog(adminCtx("user_1"), log, svc, 20, nil)
		require.NoError(t, err)
		assert.Equal(t, "", log.gotBefore)
		assert.NotNil(t, got)
		assert.Empty(t, got)
	})

	t.Run("errors are hidden", func(t *testing.T) {
		svc := mocks.NewMockAccountServiceImpl(ctrl)
		_, err := AdminAuditLog(adminCtx("user_1"), &fakeAuditList{err: errors.New("db down")}, svc, 20, nil)
		assert.Equal(t, account.ErrCodeInternal, gqlCode(t, err))

		svc.EXPECT().UsernamesByIDs(gomock.Any(), gomock.Any()).Return(nil, svcErr(account.ErrCodeInternal))
		_, err = AdminAuditLog(adminCtx("user_1"), &fakeAuditList{entries: []*audit.Entry{{ID: "a", ActorID: "u"}}}, svc, 20, nil)
		assert.Equal(t, account.ErrCodeInternal, gqlCode(t, err))
	})
}
