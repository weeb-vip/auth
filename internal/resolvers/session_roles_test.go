package resolvers

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"go.uber.org/mock/gomock"

	"github.com/weeb-vip/auth/config"
	"github.com/weeb-vip/auth/graph/model"
	"github.com/weeb-vip/auth/http/handlers/responsecontext"
	"github.com/weeb-vip/auth/internal/jwt"
	"github.com/weeb-vip/auth/internal/keypair"
	"github.com/weeb-vip/auth/internal/services/account"
	SessionModels "github.com/weeb-vip/auth/internal/services/session/models"
)

// stubAccountService answers SessionAccess from a queue (the last answer
// repeats) and records which user ids were asked about. Other methods are
// not used by the session resolvers.
type stubAccountService struct {
	account.AccountServiceImpl
	answers []*account.SessionAccess
	err     error
	asked   []string
}

func (s *stubAccountService) SessionAccess(_ context.Context, userID string) (*account.SessionAccess, error) {
	s.asked = append(s.asked, userID)
	if s.err != nil {
		return nil, s.err
	}
	answer := s.answers[0]
	if len(s.answers) > 1 {
		s.answers = s.answers[1:]
	}

	return answer, nil
}

func noRolesAccountService() *stubAccountService {
	return &stubAccountService{answers: []*account.SessionAccess{{}}}
}

// recordingSessions counts sessions created.
type recordingSessions struct{ created int }

func (r *recordingSessions) CreateSession(_ context.Context, userID string) (*SessionModels.Session, error) {
	r.created++

	return &SessionModels.Session{UserID: userID}, nil
}

type rotatingKey struct{ key keypair.SigningKey }

func (r rotatingKey) Rotate()                          {}
func (r rotatingKey) RotateInBackground(time.Duration) {}
func (r rotatingKey) GetLatest() keypair.SigningKey    { return r.key }

// realTokenizers returns a signer and a verifier over one fresh key pair.
func realTokenizers(t *testing.T) (jwt.Tokenizer, jwt.Tokenizer) {
	t.Helper()
	pair, err := keypair.GenerateKeyPair()
	require.NoError(t, err)

	return jwt.New(rotatingKey{keypair.SigningKey{Key: pair.PrivateKey, ID: "k"}}),
		jwt.New(rotatingKey{keypair.SigningKey{Key: pair.PublicKey, ID: "k"}})
}

func testCtx() (context.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	ctx := responsecontext.WithResponseWriter(context.Background(), recorder)
	ctx = graphql.WithResponseContext(ctx, graphql.DefaultErrorPresenter, graphql.DefaultRecover)

	return ctx, recorder
}

func gqlCode(t *testing.T, err error) string {
	t.Helper()
	var gqlErr *gqlerror.Error
	require.True(t, errors.As(err, &gqlErr), "expected a gqlerror, got %v", err)

	return gqlErr.Extensions["code"].(string)
}

var testCfg = &config.Config{APPConfig: config.AppConfig{CookieDomain: ".weeb.vip"}}

func TestCreateSessionRoles(t *testing.T) {
	ctrl := gomock.NewController(t)
	input := &model.LoginInput{Username: "u", Password: "p"}

	t.Run("puts the account's roles in the token", func(t *testing.T) {
		signer, verifier := realTokenizers(t)
		accounts := &stubAccountService{answers: []*account.SessionAccess{{Roles: []string{"admin"}}}}
		ctx, _ := testCtx()

		result, err := CreateSession(ctx, NewMockCredentialService(ctrl), accounts, &recordingSessions{},
			NewMockRefreshTokenService(ctrl), signer, testCfg, input)
		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Equal(t, []string{"user_123"}, accounts.asked)

		claims, err := verifier.GetClaims(*result.Credentials.Token)
		require.NoError(t, err)
		assert.Equal(t, []string{"admin"}, claims.Roles)
		assert.Equal(t, "user_123", *claims.Subject)
	})

	t.Run("no roles means no roles claim", func(t *testing.T) {
		signer, verifier := realTokenizers(t)
		ctx, _ := testCtx()

		result, err := CreateSession(ctx, NewMockCredentialService(ctrl), noRolesAccountService(), &recordingSessions{},
			NewMockRefreshTokenService(ctrl), signer, testCfg, input)
		require.NoError(t, err)

		claims, err := verifier.GetClaims(*result.Credentials.Token)
		require.NoError(t, err)
		assert.Nil(t, claims.Roles)
	})

	t.Run("guests are not looked up", func(t *testing.T) {
		signer, verifier := realTokenizers(t)
		accounts := noRolesAccountService()
		ctx, _ := testCtx()

		result, err := CreateSession(ctx, NewMockCredentialService(ctrl), accounts, &recordingSessions{},
			NewMockRefreshTokenService(ctrl), signer, testCfg, nil)
		require.NoError(t, err)
		assert.Empty(t, accounts.asked)

		claims, err := verifier.GetClaims(*result.Credentials.Token)
		require.NoError(t, err)
		assert.Nil(t, claims.Roles)
	})

	t.Run("a disabled account is refused with ACCOUNT_DISABLED", func(t *testing.T) {
		accounts := &stubAccountService{answers: []*account.SessionAccess{{Roles: []string{"admin"}, Disabled: true}}}
		sessions := &recordingSessions{}
		ctx, recorder := testCtx()

		result, err := CreateSession(ctx, NewMockCredentialService(ctrl), accounts, sessions,
			NewMockRefreshTokenService(ctrl), NewMockJWTTokenizer(ctrl), testCfg, input)
		assert.NoError(t, err) // reported through the response, like other sign-in errors
		assert.Nil(t, result)
		assert.Zero(t, sessions.created)
		assert.Empty(t, recorder.Result().Header.Values("Set-Cookie"))

		errs := graphql.GetErrors(ctx)
		require.Len(t, errs, 1)
		assert.Equal(t, account.ErrCodeAccountDisabled, errs[0].Extensions["code"])
	})

	t.Run("a failed access lookup fails sign-in", func(t *testing.T) {
		accounts := &stubAccountService{err: errors.New("db down")}
		ctx, _ := testCtx()

		result, err := CreateSession(ctx, NewMockCredentialService(ctrl), accounts, &recordingSessions{},
			NewMockRefreshTokenService(ctrl), NewMockJWTTokenizer(ctrl), testCfg, input)
		assert.NoError(t, err)
		assert.Nil(t, result)
		assert.Len(t, graphql.GetErrors(ctx), 1)
	})
}

func TestRefreshTokenRoles(t *testing.T) {
	ctrl := gomock.NewController(t)

	t.Run("each refresh reads roles fresh, so grants and revokes apply", func(t *testing.T) {
		signer, verifier := realTokenizers(t)
		accounts := &stubAccountService{answers: []*account.SessionAccess{
			{},                         // first refresh: no roles yet
			{Roles: []string{"admin"}}, // granted
			{},                         // revoked
		}}

		var got [][]string
		for i := 0; i < 3; i++ {
			ctx, _ := testCtx()
			result, err := RefreshToken(ctx, NewMockSessionService(ctrl), accounts, NewMockRefreshTokenService(ctrl), signer, testCfg, "t")
			require.NoError(t, err)
			claims, err := verifier.GetClaims(*result.Credentials.Token)
			require.NoError(t, err)
			got = append(got, claims.Roles)
		}

		assert.Equal(t, [][]string{nil, {"admin"}, nil}, got)
		assert.Equal(t, []string{"user_123", "user_123", "user_123"}, accounts.asked)
	})

	t.Run("a disabled account cannot refresh", func(t *testing.T) {
		accounts := &stubAccountService{answers: []*account.SessionAccess{{Disabled: true}}}
		tokens := &stubRefreshTokens{found: &RefreshTokenModelsFixture}
		ctx, recorder := testCtx()

		result, err := RefreshToken(ctx, NewMockSessionService(ctrl), accounts, tokens, NewMockJWTTokenizer(ctrl), testCfg, "t")
		assert.Nil(t, result)
		assert.Equal(t, account.ErrCodeAccountDisabled, gqlCode(t, err))
		assert.False(t, tokens.created, "no replacement refresh token is minted")
		assert.Empty(t, recorder.Result().Cookies())
	})

	t.Run("a failed access lookup fails the refresh", func(t *testing.T) {
		accounts := &stubAccountService{err: errors.New("db down")}
		ctx, _ := testCtx()

		result, err := RefreshToken(ctx, NewMockSessionService(ctrl), accounts, NewMockRefreshTokenService(ctrl), NewMockJWTTokenizer(ctrl), testCfg, "t")
		assert.Nil(t, result)
		assert.Error(t, err)
	})
}
