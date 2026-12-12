package repositories_test

// Runs against a real Postgres when AUTH_TEST_DATABASE_DSN is set; see
// internal/services/account/repositories/repositories_test.go.

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/weeb-vip/auth/internal/migrations"
	"github.com/weeb-vip/auth/internal/services/audit/models"
	"github.com/weeb-vip/auth/internal/services/audit/repositories"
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

	require.NoError(t, gdb.Exec("TRUNCATE admin_audit").Error)

	return testDB{db: gdb}
}

func TestAuditRepository(t *testing.T) {
	d := setup(t)
	ctx := context.Background()
	repo := repositories.NewAuditRepository(d)
	base := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	target := "user_2"

	// a and b share a timestamp, so the id breaks the tie.
	for _, row := range []models.AdminAudit{
		{ID: "a", ActorID: "user_1", Action: "grant_role", TargetID: &target, Detail: `{"role":"admin"}`, At: base},
		{ID: "b", ActorID: "user_1", Action: "disable_account", TargetID: &target, Detail: `{}`, At: base},
		{ID: "c", ActorID: "user_1", Action: "mark_email_verified", Detail: `{}`, At: base.Add(time.Hour)},
	} {
		row := row
		require.NoError(t, repo.Insert(ctx, &row))
	}

	ids := func(rows []models.AdminAudit) []string {
		out := []string{}
		for _, r := range rows {
			out = append(out, r.ID)
		}

		return out
	}

	rows, err := repo.List(ctx, 10, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"c", "b", "a"}, ids(rows))
	assert.JSONEq(t, `{"role":"admin"}`, rows[2].Detail)
	require.NotNil(t, rows[2].TargetID)
	assert.Nil(t, rows[0].TargetID)
	assert.True(t, base.Equal(rows[2].At))

	rows, err = repo.List(ctx, 1, "c")
	require.NoError(t, err)
	assert.Equal(t, []string{"b"}, ids(rows))

	rows, err = repo.List(ctx, 10, "b")
	require.NoError(t, err)
	assert.Equal(t, []string{"a"}, ids(rows))

	rows, err = repo.List(ctx, 10, "nope")
	require.NoError(t, err)
	assert.Empty(t, rows)
}
