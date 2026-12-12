package resolvers

import (
	"context"
	"net/mail"
	"time"

	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/weeb-vip/auth/config"
	"github.com/weeb-vip/auth/graph/model"
	"github.com/weeb-vip/auth/http/handlers/requestinfo"
	"github.com/weeb-vip/auth/internal/logger"
	"github.com/weeb-vip/auth/internal/services/account"
	"github.com/weeb-vip/auth/internal/services/credential"
	mailService "github.com/weeb-vip/auth/internal/services/mail"
	"github.com/weeb-vip/auth/internal/services/passwordreset"
	"github.com/weeb-vip/auth/internal/xerrors"
)

// ErrCodeNoEmail is returned when a password reset is requested for an
// account whose username is not an email address.
const ErrCodeNoEmail = "NO_EMAIL"

// adminError turns a service error into a GraphQL error with a code. Internal
// errors are logged and replaced with a generic message.
func adminError(ctx context.Context, action string, err error) *gqlerror.Error {
	code := getCode(err)
	if code == account.ErrCodeInternal || code == "UNKNOWN_ERROR" {
		log := logger.FromCtx(ctx)
		log.Error().Err(err).Str("action", action).Msg("admin action failed")

		return xerrors.ServiceError("internal error", account.ErrCodeInternal)
	}

	return xerrors.ServiceError(err.Error(), code)
}

// actorID is the signed-in admin's user id. The @hasRole directive has
// already guaranteed one is present.
func actorID(ctx context.Context) (string, *gqlerror.Error) {
	req := requestinfo.FromContext(ctx)
	if req.UserID == nil || *req.UserID == "" {
		return "", xerrors.Unauthorized("Access denied")
	}

	return *req.UserID, nil
}

func auditLog(ctx context.Context, action, actor, target string) {
	log := logger.FromCtx(ctx)
	log.Info().Str("action", action).Str("actor_id", actor).Str("target_user_id", target).Msg("admin action")
}

// emailOf returns the account's email address. Accounts register with their
// email as the username; there is no separate email column.
func emailOf(username string) *string {
	addr, err := mail.ParseAddress(username)
	if err != nil || addr.Address != username {
		return nil
	}

	return &username
}

func toAdminAccount(acc *account.Account) *model.AdminAccount {
	if acc == nil {
		return nil
	}

	roleList := acc.Roles
	if roleList == nil {
		roleList = []string{}
	}

	out := &model.AdminAccount{
		ID:            acc.UserID,
		Username:      acc.Username,
		Email:         emailOf(acc.Username),
		EmailVerified: acc.Active,
		Roles:         roleList,
		Disabled:      acc.Disabled,
	}

	if !acc.CreatedAt.IsZero() {
		createdAt := acc.CreatedAt.UTC().Format(time.RFC3339)
		out.CreatedAt = &createdAt
	}

	return out
}

func AdminAccounts(
	ctx context.Context,
	accountService account.AccountServiceImpl,
	search *string,
	page int,
	limit int,
) (*model.AdminAccountPage, error) {
	term := ""
	if search != nil {
		term = *search
	}

	result, err := accountService.ListAccounts(ctx, term, page, limit)
	if err != nil {
		return nil, adminError(ctx, "list_accounts", err)
	}

	items := make([]*model.AdminAccount, 0, len(result.Items))
	for _, acc := range result.Items {
		items = append(items, toAdminAccount(acc))
	}

	return &model.AdminAccountPage{
		Items: items,
		Total: result.Total,
		Page:  result.Page,
		Limit: result.Limit,
	}, nil
}

func AdminAccount(ctx context.Context, accountService account.AccountServiceImpl, userID string) (*model.AdminAccount, error) {
	acc, err := accountService.GetAccount(ctx, userID)
	if err != nil {
		return nil, adminError(ctx, "get_account", err)
	}

	return toAdminAccount(acc), nil
}

func AdminGrantRole(
	ctx context.Context,
	accountService account.AccountServiceImpl,
	userID string,
	role string,
) (*model.AdminAccount, error) {
	actor, gqlErr := actorID(ctx)
	if gqlErr != nil {
		return nil, gqlErr
	}

	acc, err := accountService.GrantRole(ctx, actor, userID, role)
	if err != nil {
		return nil, adminError(ctx, "grant_role", err)
	}

	auditLog(ctx, "grant_role:"+role, actor, userID)

	return toAdminAccount(acc), nil
}

func AdminRevokeRole(
	ctx context.Context,
	accountService account.AccountServiceImpl,
	userID string,
	role string,
) (*model.AdminAccount, error) {
	actor, gqlErr := actorID(ctx)
	if gqlErr != nil {
		return nil, gqlErr
	}

	acc, err := accountService.RevokeRole(ctx, actor, userID, role)
	if err != nil {
		return nil, adminError(ctx, "revoke_role", err)
	}

	auditLog(ctx, "revoke_role:"+role, actor, userID)

	return toAdminAccount(acc), nil
}

func AdminSetDisabled(
	ctx context.Context,
	accountService account.AccountServiceImpl,
	userID string,
	disabled bool,
) (*model.AdminAccount, error) {
	actor, gqlErr := actorID(ctx)
	if gqlErr != nil {
		return nil, gqlErr
	}

	acc, err := accountService.SetDisabled(ctx, actor, userID, disabled)
	if err != nil {
		return nil, adminError(ctx, "set_disabled", err)
	}

	action := "enable_account"
	if disabled {
		action = "disable_account"
	}

	auditLog(ctx, action, actor, userID)

	return toAdminAccount(acc), nil
}

func AdminMarkEmailVerified(
	ctx context.Context,
	accountService account.AccountServiceImpl,
	userID string,
) (*model.AdminAccount, error) {
	actor, gqlErr := actorID(ctx)
	if gqlErr != nil {
		return nil, gqlErr
	}

	acc, err := accountService.MarkEmailVerified(ctx, userID)
	if err != nil {
		return nil, adminError(ctx, "mark_email_verified", err)
	}

	auditLog(ctx, "mark_email_verified", actor, userID)

	return toAdminAccount(acc), nil
}

// AdminSendPasswordReset sends the account the normal password-reset email by
// running the same flow as RequestPasswordReset. The token only ever goes into
// the email; it is never returned or logged.
func AdminSendPasswordReset( // nolint
	ctx context.Context,
	accountService account.AccountServiceImpl,
	credentialService credential.Credential,
	passwordResetService passwordreset.PasswordReset,
	mailer mailService.MailService,
	cfg *config.Config,
	userID string,
) (bool, error) {
	actor, gqlErr := actorID(ctx)
	if gqlErr != nil {
		return false, gqlErr
	}

	acc, err := accountService.GetAccount(ctx, userID)
	if err != nil {
		return false, adminError(ctx, "send_password_reset", err)
	}

	if acc == nil {
		return false, xerrors.ServiceError("account not found", account.ErrCodeNotFound)
	}

	email := emailOf(acc.Username)
	if email == nil {
		return false, xerrors.ServiceError("account has no email address", ErrCodeNoEmail)
	}

	ok, err := RequestPasswordReset(ctx, credentialService, passwordResetService, mailer, cfg, acc.Username, *email)
	if err != nil {
		return false, adminError(ctx, "send_password_reset", err)
	}

	auditLog(ctx, "send_password_reset", actor, userID)

	return ok, nil
}
