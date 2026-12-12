package handlers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/weeb-vip/auth/http/handlers"
	"github.com/weeb-vip/auth/http/handlers/requestinfo"
)

func ctxWith(userID string, roleList ...string) context.Context {
	info := requestinfo.RequestInfo{Roles: roleList}
	if userID != "" {
		info.UserID = &userID
	}

	return requestinfo.WithRequestInfo(context.Background(), info)
}

func errCode(t *testing.T, err error) string {
	t.Helper()
	var gqlErr *gqlerror.Error
	require.True(t, errors.As(err, &gqlErr), "expected a gqlerror, got %v", err)

	return gqlErr.Extensions["code"].(string)
}

func next(called *bool) func(context.Context) (interface{}, error) {
	return func(context.Context) (interface{}, error) {
		*called = true

		return "ok", nil
	}
}

func TestHasRoleDirective(t *testing.T) {
	t.Run("no user is UNAUTHORIZED", func(t *testing.T) {
		called := false
		_, err := handlers.HasRoleDirective(ctxWith("", "admin"), nil, next(&called), "admin")
		assert.Equal(t, "UNAUTHORIZED", errCode(t, err))
		assert.False(t, called)
	})

	t.Run("signed in without the role is FORBIDDEN", func(t *testing.T) {
		called := false
		_, err := handlers.HasRoleDirective(ctxWith("user_1", "mod"), nil, next(&called), "admin")
		assert.Equal(t, "FORBIDDEN", errCode(t, err))
		assert.False(t, called)
	})

	t.Run("signed in with no roles is FORBIDDEN", func(t *testing.T) {
		called := false
		_, err := handlers.HasRoleDirective(ctxWith("user_1"), nil, next(&called), "admin")
		assert.Equal(t, "FORBIDDEN", errCode(t, err))
		assert.False(t, called)
	})

	t.Run("signed in with the role resolves", func(t *testing.T) {
		called := false
		res, err := handlers.HasRoleDirective(ctxWith("user_1", "mod", "admin"), nil, next(&called), "Admin")
		require.NoError(t, err)
		assert.Equal(t, "ok", res)
		assert.True(t, called)
	})
}

func TestAuthenticatedDirective(t *testing.T) {
	t.Run("no user is UNAUTHORIZED", func(t *testing.T) {
		called := false
		_, err := handlers.AuthenticatedDirective(ctxWith(""), nil, next(&called))
		assert.Equal(t, "UNAUTHORIZED", errCode(t, err))
		assert.False(t, called)
	})

	t.Run("signed in resolves", func(t *testing.T) {
		called := false
		_, err := handlers.AuthenticatedDirective(ctxWith("user_1"), nil, next(&called))
		require.NoError(t, err)
		assert.True(t, called)
	})
}
