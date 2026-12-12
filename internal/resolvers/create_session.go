package resolvers

import (
	"context"
	"fmt"
	"time"

	"github.com/weeb-vip/auth/config"
	"github.com/weeb-vip/auth/graph/model"
	"github.com/weeb-vip/auth/http/handlers/responsecontext"
	"github.com/weeb-vip/auth/internal/jwt"
	"github.com/weeb-vip/auth/internal/logger"
	"github.com/weeb-vip/auth/internal/metrics"
	"github.com/weeb-vip/auth/internal/services/account"
	"github.com/weeb-vip/auth/internal/services/refresh_token"

	"github.com/weeb-vip/auth/internal/services/credential"
	"github.com/weeb-vip/auth/internal/services/session"
	SessionModels "github.com/weeb-vip/auth/internal/services/session/models"
	"github.com/weeb-vip/auth/internal/ulid"
)

func CreateSession( // nolint
	ctx context.Context,
	credentialService credential.Credential,
	accountService account.AccountServiceImpl,
	sessionService session.Session,
	refreshTokenService refresh_token.RefreshToken,
	jwtTokenizer jwt.Tokenizer,
	config *config.Config,
	input *model.LoginInput,
) (*model.SigninResult, error) {
	startTime := time.Now()
	log := logger.FromCtx(ctx)

	var username string
	if input != nil {
		username = input.Username
	}

	log.Info().
		Str("username", username).
		Msg("CreateSession started")

	createdSession, access, err := createSession(ctx, input, sessionService, credentialService, accountService)

	if err != nil {
		metrics.GetAppMetrics().AuthRequestMetric("create_session", metrics.Error)
		metrics.GetAppMetrics().SessionOperationMetric("create", metrics.Error)

		log.Error().
			Err(err).
			Str("username", username).
			Dur("duration", time.Since(startTime)).
			Msg("CreateSession failed")

		_, err := handleError(ctx, "null", err)
		return nil, err
	}

	subject := createdSession.UserID

	refreshToken, err := refreshTokenService.CreateToken(subject)
	if err != nil {
		return nil, err
	}

	token, err := jwtTokenizer.Tokenize(jwt.Claims{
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

	// Manually construct Set-Cookie headers to preserve leading dot in domain
	// Go's http.SetCookie normalizes domains by removing leading dots
	accessTokenCookieStr := fmt.Sprintf(
		"access_token=%s; Path=/; Domain=%s; Max-Age=%d; HttpOnly; Secure; SameSite=None",
		token,
		config.APPConfig.CookieDomain, // Preserves leading dot if present
		int((time.Minute * 15).Seconds()),
	)

	refreshTokenCookieStr := fmt.Sprintf(
		"refresh_token=%s; Path=/; Domain=%s; Max-Age=%d; HttpOnly; Secure; SameSite=None",
		refreshToken.Token,
		config.APPConfig.CookieDomain, // Preserves leading dot if present
		int((time.Hour * 24 * 7).Seconds()),
	)

	// Set cookies manually to bypass Go's domain normalization
	responseWriter.Header().Add("Set-Cookie", accessTokenCookieStr)
	responseWriter.Header().Add("Set-Cookie", refreshTokenCookieStr)

	metrics.GetAppMetrics().AuthRequestMetric("create_session", metrics.Success)
	metrics.GetAppMetrics().SessionOperationMetric("create", metrics.Success)

	log.Info().
		Str("username", username).
		Str("user_id", createdSession.UserID).
		Dur("duration", time.Since(startTime)).
		Msg("CreateSession completed successfully")

	return &model.SigninResult{
		ID: createdSession.UserID,
		Credentials: &model.Credentials{
			Token:        &token,
			RefreshToken: &refreshToken.Token,
		},
	}, nil
}

func createSession(ctx context.Context,
	input *model.LoginInput,
	sessionService session.Session,
	credentialService credential.Credential,
	accountService account.AccountServiceImpl,
) (*SessionModels.Session, *account.SessionAccess, error) {
	if input == nil {
		guest, err := sessionService.CreateSession(ctx, ulid.New("guest"))

		return guest, &account.SessionAccess{}, err
	}

	return createUserSession(ctx, sessionService, credentialService, accountService, *input)
}

func createUserSession(
	ctx context.Context,
	sessionService session.Session,
	credentialService credential.Credential,
	accountService account.AccountServiceImpl,
	input model.LoginInput,
) (*SessionModels.Session, *account.SessionAccess, error) {
	result, err := credentialService.SignIn(ctx, input.Username, input.Password)

	if err != nil {
		return nil, nil, err
	}

	// Roles and the disabled flag are read fresh on every sign-in, after the
	// password check so a wrong password never reveals that an account is
	// disabled.
	access, err := accountService.SessionAccess(ctx, result.UserID)
	if err != nil {
		return nil, nil, err
	}

	if access.Disabled {
		return nil, nil, account.ErrAccountDisabled()
	}

	created, err := sessionService.CreateSession(ctx, result.UserID)
	if err != nil {
		return nil, nil, err
	}

	return created, access, nil
}
