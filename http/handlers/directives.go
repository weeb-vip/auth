package handlers

import (
	"context"

	"github.com/99designs/gqlgen/graphql"

	"github.com/weeb-vip/auth/http/handlers/requestinfo"
	"github.com/weeb-vip/auth/internal/roles"
	"github.com/weeb-vip/auth/internal/xerrors"
)

func signedIn(info requestinfo.RequestInfo) bool {
	return info.UserID != nil && *info.UserID != ""
}

// AuthenticatedDirective implements @Authenticated: the caller must be signed in.
func AuthenticatedDirective(ctx context.Context, _ interface{}, next graphql.Resolver) (interface{}, error) {
	if !signedIn(requestinfo.FromContext(ctx)) {
		return nil, xerrors.Unauthorized("Access denied")
	}

	return next(ctx)
}

// HasRoleDirective implements @hasRole(role): the caller must be signed in
// and hold role. Roles come from x-user-roles, which the gateway sets only
// from a verified token.
func HasRoleDirective(ctx context.Context, _ interface{}, next graphql.Resolver, role string) (interface{}, error) {
	info := requestinfo.FromContext(ctx)
	if !signedIn(info) {
		return nil, xerrors.Unauthorized("Access denied")
	}

	if !roles.Contains(info.Roles, role) {
		return nil, xerrors.Forbidden("Forbidden: requires role " + roles.Normalize(role))
	}

	return next(ctx)
}
