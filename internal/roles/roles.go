// Package roles holds the set of account roles the auth service knows about.
//
// It is the single place to add a role: the admin API and the CLI both
// validate against Allowed, and role names are always stored and compared in
// their normalized (trimmed, lowercase) form.
package roles

import (
	"sort"
	"strings"
)

// Admin grants access to the admin user-management API.
const Admin = "admin"

// allowed lists every role that may be granted.
var allowed = map[string]struct{}{ //nolint:gochecknoglobals
	Admin: {},
}

// Normalize returns the canonical form of a role name.
func Normalize(role string) string {
	return strings.ToLower(strings.TrimSpace(role))
}

// IsAllowed reports whether role (in any case) may be granted.
func IsAllowed(role string) bool {
	_, ok := allowed[Normalize(role)]

	return ok
}

// Allowed returns the grantable role names, sorted.
func Allowed() []string {
	out := make([]string, 0, len(allowed))
	for role := range allowed {
		out = append(out, role)
	}

	sort.Strings(out)

	return out
}

// ParseList splits a comma-separated role list (as sent in the x-user-roles
// header), normalizing each entry and dropping empties and duplicates.
func ParseList(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}

	seen := map[string]struct{}{}
	out := []string{}

	for _, part := range strings.Split(value, ",") {
		role := Normalize(part)
		if role == "" {
			continue
		}

		if _, dup := seen[role]; dup {
			continue
		}

		seen[role] = struct{}{}
		out = append(out, role)
	}

	if len(out) == 0 {
		return nil
	}

	return out
}

// Contains reports whether list holds role, comparing normalized names.
func Contains(list []string, role string) bool {
	want := Normalize(role)
	for _, have := range list {
		if Normalize(have) == want {
			return true
		}
	}

	return false
}
