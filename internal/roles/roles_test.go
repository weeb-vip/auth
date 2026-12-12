package roles_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/weeb-vip/auth/internal/roles"
)

func TestNormalize(t *testing.T) {
	assert.Equal(t, "admin", roles.Normalize("  AdMiN "))
	assert.Equal(t, "", roles.Normalize("   "))
}

func TestIsAllowed(t *testing.T) {
	assert.True(t, roles.IsAllowed("admin"))
	assert.True(t, roles.IsAllowed(" ADMIN "))
	assert.False(t, roles.IsAllowed("superuser"))
	assert.False(t, roles.IsAllowed(""))
}

func TestAllowed(t *testing.T) {
	assert.Equal(t, []string{"admin"}, roles.Allowed())
}

func TestParseList(t *testing.T) {
	cases := map[string][]string{
		"":                      nil,
		"   ":                   nil,
		",, ,":                  nil,
		"admin":                 {"admin"},
		" Admin , MOD,,admin ,": {"admin", "mod"},
		"editor,viewer":         {"editor", "viewer"},
	}
	for in, want := range cases {
		assert.Equal(t, want, roles.ParseList(in), "input %q", in)
	}
}

func TestContains(t *testing.T) {
	assert.True(t, roles.Contains([]string{"mod", "Admin"}, "admin"))
	assert.False(t, roles.Contains([]string{"mod"}, "admin"))
	assert.False(t, roles.Contains(nil, "admin"))
}
