package repositories_test

// These tests run the repositories against a real Postgres, migrated with the
// service's own migrations. They are skipped unless AUTH_TEST_DATABASE_DSN is
// set, e.g.
//
//	docker run --rm -d -p 55432:5432 -e POSTGRES_PASSWORD=postgres postgres:16.4
//	AUTH_TEST_DATABASE_DSN="host=localhost port=55432 user=postgres password=postgres dbname=postgres sslmode=disable" \
//	  go test ./internal/services/account/repositories/

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/weeb-vip/auth/internal/migrations"
	"github.com/weeb-vip/auth/internal/services/account/repositories"
	credentialModels "github.com/weeb-vip/auth/internal/services/credential/models"
)

type testDB struct{ db *gorm.DB }

func (t testDB) GetDB() *gorm.DB { return t.db }

func setup(t *testing.T) testDB {
	t.Helper()

	dsn := os.Getenv("AUTH_TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_DSN not set")
	}

	gdb, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)

	m, err := migrations.New(gdb, "__migrations_auth_test")
	require.NoError(t, err)
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}

	require.NoError(t, gdb.Exec("TRUNCATE credentials, account_roles").Error)

	return testDB{db: gdb}
}

func seed(t *testing.T, d testDB, n int) {
	t.Helper()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		c := credentialModels.Credential{
			Username: fmt.Sprintf("user%02d@Example.com", i),
			UserID:   fmt.Sprintf("user_%02d", i),
			Value:    "hash",
			Type:     credentialModels.PasswordCredential,
		}
		c.ID = fmt.Sprintf("credential_%02d", i)
		c.CreatedAt = base.Add(time.Duration(i) * time.Hour)
		c.UpdatedAt = c.CreatedAt
		require.NoError(t, d.db.Create(&c).Error)
	}
}

func TestAccountRepository(t *testing.T) {
	d := setup(t)
	ctx := context.Background()
	repo := repositories.NewAccountRepository(d)
	seed(t, d, 25)

	t.Run("search is newest first and paginated", func(t *testing.T) {
		rows, total, err := repo.Search(ctx, "", 0, 10)
		require.NoError(t, err)
		assert.EqualValues(t, 25, total)
		require.Len(t, rows, 10)
		assert.Equal(t, "user_24", rows[0].UserID)
		assert.Equal(t, "user_15", rows[9].UserID)

		rows, _, err = repo.Search(ctx, "", 20, 10)
		require.NoError(t, err)
		require.Len(t, rows, 5)
		assert.Equal(t, "user_00", rows[4].UserID)
	})

	t.Run("search is a case-insensitive substring match", func(t *testing.T) {
		rows, total, err := repo.Search(ctx, "USER1", 0, 100)
		require.NoError(t, err)
		assert.EqualValues(t, 10, total)
		assert.Len(t, rows, 10)

		_, total, err = repo.Search(ctx, "example.COM", 0, 100)
		require.NoError(t, err)
		assert.EqualValues(t, 25, total)
	})

	t.Run("LIKE wildcards in the search match literally", func(t *testing.T) {
		_, total, err := repo.Search(ctx, "%", 0, 100)
		require.NoError(t, err)
		assert.EqualValues(t, 0, total)

		_, total, err = repo.Search(ctx, "user_", 0, 100)
		require.NoError(t, err)
		assert.EqualValues(t, 0, total)
	})

	t.Run("find by user id and username", func(t *testing.T) {
		c, err := repo.FindByUserID(ctx, "user_03")
		require.NoError(t, err)
		require.NotNil(t, c)
		assert.Equal(t, "user03@Example.com", c.Username)

		c, err = repo.FindByUsername(ctx, "user04@Example.com")
		require.NoError(t, err)
		require.NotNil(t, c)
		assert.Equal(t, "user_04", c.UserID)

		c, err = repo.FindByUserID(ctx, "user_nope")
		assert.NoError(t, err)
		assert.Nil(t, c)

		c, err = repo.FindByUserID(ctx, "")
		assert.NoError(t, err)
		assert.Nil(t, c)
	})

	t.Run("set disabled and back", func(t *testing.T) {
		at := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
		require.NoError(t, repo.SetDisabled(ctx, "user_05", true, at))
		c, err := repo.FindByUserID(ctx, "user_05")
		require.NoError(t, err)
		assert.True(t, c.Disabled)
		require.NotNil(t, c.DisabledAt)
		assert.True(t, at.Equal(*c.DisabledAt))

		require.NoError(t, repo.SetDisabled(ctx, "user_05", false, at))
		c, err = repo.FindByUserID(ctx, "user_05")
		require.NoError(t, err)
		assert.False(t, c.Disabled)
		assert.Nil(t, c.DisabledAt)
	})

	t.Run("mark email verified", func(t *testing.T) {
		c, err := repo.FindByUserID(ctx, "user_06")
		require.NoError(t, err)
		assert.False(t, c.Active)

		require.NoError(t, repo.MarkEmailVerified(ctx, "user_06"))
		c, err = repo.FindByUserID(ctx, "user_06")
		require.NoError(t, err)
		assert.True(t, c.Active)
	})
}

func TestRoleRepository(t *testing.T) {
	d := setup(t)
	ctx := context.Background()
	repo := repositories.NewRoleRepository(d)
	at := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

	require.NoError(t, repo.Grant(ctx, "user_1", "admin", "cli", at))
	// Granting twice is a no-op, not an error.
	require.NoError(t, repo.Grant(ctx, "user_1", "admin", "user_9", at))
	require.NoError(t, repo.Grant(ctx, "user_2", "admin", "", at))

	got, err := repo.ListByUserID(ctx, "user_1")
	require.NoError(t, err)
	assert.Equal(t, []string{"admin"}, got)

	byUser, err := repo.ListByUserIDs(ctx, []string{"user_1", "user_2", "user_3"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"user_1": {"admin"}, "user_2": {"admin"}}, byUser)

	empty, err := repo.ListByUserIDs(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, empty)

	all, err := repo.ListAll(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2)
	for _, row := range all {
		if row.UserID == "user_1" {
			require.NotNil(t, row.GrantedBy)
			assert.Equal(t, "cli", *row.GrantedBy, "the first grant is kept")
		} else {
			assert.Nil(t, row.GrantedBy)
		}
	}

	require.NoError(t, repo.Revoke(ctx, "user_1", "admin"))
	require.NoError(t, repo.Revoke(ctx, "user_1", "admin"))

	got, err = repo.ListByUserID(ctx, "user_1")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestAccountRepositoryStats(t *testing.T) {
	d := setup(t)
	ctx := context.Background()
	repo := repositories.NewAccountRepository(d)
	seed(t, d, 25) // 2026-01-01 00:00 .. 2026-01-02 00:00 UTC, one an hour

	require.NoError(t, repo.MarkEmailVerified(ctx, "user_00"))
	require.NoError(t, repo.MarkEmailVerified(ctx, "user_01"))
	require.NoError(t, repo.SetDisabled(ctx, "user_02", true, time.Now()))

	// A second, later credential for user_03 is not a second account or sign-up.
	extra := credentialModels.Credential{Username: "user03@Example.com", UserID: "user_03", Value: "t", Type: credentialModels.TokenCredential}
	extra.ID = "credential_03b"
	extra.CreatedAt = time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	extra.UpdatedAt = extra.CreatedAt
	require.NoError(t, d.db.Create(&extra).Error)

	// Rows without a user id are not accounts.
	orphan := credentialModels.Credential{Username: "orphan", Value: "x", Type: credentialModels.PasswordCredential}
	orphan.ID = "credential_orphan"
	orphan.CreatedAt = time.Date(2026, 1, 1, 5, 0, 0, 0, time.UTC)
	orphan.UpdatedAt = orphan.CreatedAt
	require.NoError(t, d.db.Create(&orphan).Error)

	t.Run("counts", func(t *testing.T) {
		got, err := repo.Counts(ctx)
		require.NoError(t, err)
		assert.Equal(t, repositories.AccountCounts{Total: 25, Unverified: 23, Disabled: 1}, *got)
	})

	t.Run("sign-ups by UTC day from the first credential", func(t *testing.T) {
		got, err := repo.SignupsByDay(ctx, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"2026-01-01": 24, "2026-01-02": 1}, got)

		got, err = repo.SignupsByDay(ctx, time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"2026-01-01": 4, "2026-01-02": 1}, got, "user_03's later credential is not a sign-up")
	})

	t.Run("usernames by user id", func(t *testing.T) {
		got, err := repo.UsernamesByUserIDs(ctx, []string{"user_03", "user_04", "user_nope"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"user_03": "user03@Example.com", "user_04": "user04@Example.com"}, got)

		got, err = repo.UsernamesByUserIDs(ctx, nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("count users with a role", func(t *testing.T) {
		roles := repositories.NewRoleRepository(d)
		n, err := roles.CountUsersWithRole(ctx, "admin")
		require.NoError(t, err)
		assert.EqualValues(t, 0, n)

		at := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
		require.NoError(t, roles.Grant(ctx, "user_01", "admin", "cli", at))
		require.NoError(t, roles.Grant(ctx, "user_02", "admin", "cli", at))
		n, err = roles.CountUsersWithRole(ctx, "admin")
		require.NoError(t, err)
		assert.EqualValues(t, 2, n)
	})
}
