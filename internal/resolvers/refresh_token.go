package resolvers

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/weeb-vip/auth/config"
	"github.com/weeb-vip/auth/graph/model"
	"github.com/weeb-vip/auth/http/handlers/responsecontext"
	"github.com/weeb-vip/auth/internal/jwt"
	"github.com/weeb-vip/auth/internal/services/account"
	"github.com/weeb-vip/auth/internal/services/refresh_token"
	"github.com/weeb-vip/auth/internal/services/session"
	"github.com/weeb-vip/auth/internal/xerrors"
)

func RefreshToken(ctx context.Context, sessionService session.Session, accountService account.AccountServiceImpl, refreshTokenService refresh_token.RefreshToken, jwtTokenizer jwt.Tokenizer, config *config.Config, token string) (*model.SigninResult, error) {

	refreshToken, err := refreshTokenService.GetToken(token)
	if err != nil {
		return nil, err
	}
	if refreshToken == nil {
		return nil, fmt.Errorf("refresh token not found")
	}
	// A token without an owner must never mint credentials: it would issue a
	// JWT with an empty subject that every service reads as signed out, and a
	// new ownerless refresh token, so the client stays stuck "signed in" as
	// nobody. Treat it, and an expired one, exactly like an unknown token.
	if refreshToken.UserID == "" {
		return nil, fmt.Errorf("refresh token not found")
	}
	if refreshToken.Expiry < time.Now().Unix() {
		return nil, fmt.Errorf("refresh token expired")
	}

	// Read roles and the disabled flag fresh, so a grant, revoke or disable
	// takes effect at the next refresh rather than when the refresh token
	// expires.
	access, err := accountService.SessionAccess(ctx, refreshToken.UserID)
	if err != nil {
		return nil, err
	}
	if access.Disabled {
		disabled := account.ErrAccountDisabled()

		return nil, xerrors.ServiceError(disabled.Message, disabled.Code)
	}

	session, err := sessionService.CreateSession(ctx, refreshToken.UserID)
	if err != nil {
		return nil, err
	}

	subject := session.UserID

	refreshToken, err = refreshTokenService.CreateToken(subject)
	if err != nil {
		return nil, err
	}

	token, err = jwtTokenizer.Tokenize(jwt.Claims{
		Subject:      &subject,
		TTL:          nil,
		Purpose:      nil,
		RefreshToken: &refreshToken.Token,
		Roles:        access.Roles,
	})

	if err != nil {
		return nil, err
	}

	// Set access token as HTTP-only cookie
	responseWriter := responsecontext.FromContext(ctx)

	accessTokenCookie := &http.Cookie{
		Name:     "access_token",
		Value:    token,
		Path:     "/",
		Domain:   config.APPConfig.CookieDomain,
		HttpOnly: true,
		Secure:   true, // Allow non-HTTPS for development
		SameSite: http.SameSiteNoneMode,
		MaxAge:   int((time.Minute * 15).Seconds()), // 15 minutes
	}

	refreshTokenCookie := &http.Cookie{
		Name:     "refresh_token",
		Value:    refreshToken.Token,
		Path:     "/",
		Domain:   config.APPConfig.CookieDomain,
		HttpOnly: true,
		Secure:   true, // Allow non-HTTPS for development
		SameSite: http.SameSiteNoneMode,
		MaxAge:   int((time.Hour * 24 * 7).Seconds()), // 7 days
	}

	http.SetCookie(responseWriter, accessTokenCookie)
	http.SetCookie(responseWriter, refreshTokenCookie)

	return &model.SigninResult{
		ID: session.ID,
		Credentials: &model.Credentials{
			Token:        &token,
			RefreshToken: &refreshToken.Token,
		},
	}, nil
}
