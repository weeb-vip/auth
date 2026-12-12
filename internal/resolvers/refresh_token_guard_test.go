package resolvers

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/weeb-vip/auth/config"
	"github.com/weeb-vip/auth/http/handlers/responsecontext"
	RefreshTokenModels "github.com/weeb-vip/auth/internal/services/refresh_token/models"
	"go.uber.org/mock/gomock"
)

// stubRefreshTokens returns a fixed lookup result and records whether a new
// token was minted.
type stubRefreshTokens struct {
	MockRefreshTokenService
	found   *RefreshTokenModels.RefreshToken
	created bool
}

func (s *stubRefreshTokens) GetToken(string) (*RefreshTokenModels.RefreshToken, error) {
	return s.found, nil
}

func (s *stubRefreshTokens) CreateToken(userID string) (*RefreshTokenModels.RefreshToken, error) {
	s.created = true
	return s.MockRefreshTokenService.CreateToken(userID)
}

func TestRefreshTokenRejectsUnusableTokens(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	cfg := &config.Config{APPConfig: config.AppConfig{CookieDomain: ".weeb.vip"}}
	future := time.Now().Add(time.Hour).Unix()

	cases := map[string]*RefreshTokenModels.RefreshToken{
		"unknown token":      nil,
		"token with no user": {Token: "t", UserID: "", Expiry: future},
		"expired token":      {Token: "t", UserID: "user_123", Expiry: time.Now().Add(-time.Minute).Unix()},
	}
	for name, found := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx := responsecontext.WithResponseWriter(context.Background(), recorder)
			tokens := &stubRefreshTokens{found: found}

			result, err := RefreshToken(ctx, NewMockSessionService(ctrl), noRolesAccountService(), tokens, NewMockJWTTokenizer(ctrl), cfg, "t")

			if err == nil || result != nil {
				t.Fatalf("expected an error and no result, got result=%v err=%v", result, err)
			}
			if tokens.created {
				t.Error("a replacement refresh token was minted")
			}
			if len(recorder.Result().Cookies()) != 0 {
				t.Error("cookies were set")
			}
		})
	}
}

// RefreshTokenModelsFixture is a valid, unexpired refresh token for user_123.
var RefreshTokenModelsFixture = RefreshTokenModels.RefreshToken{
	Token:  "t",
	UserID: "user_123",
	Expiry: time.Now().Add(time.Hour).Unix(),
}
