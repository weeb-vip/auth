package audit_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/weeb-vip/auth/internal/services/audit"
	"github.com/weeb-vip/auth/internal/services/audit/models"
	"github.com/weeb-vip/auth/mocks"
)

func newService(t *testing.T) (*audit.AuditService, *mocks.MockAuditRepositoryImpl, time.Time) {
	t.Helper()
	repo := mocks.NewMockAuditRepositoryImpl(gomock.NewController(t))
	now := time.Date(2026, 12, 12, 11, 42, 0, 0, time.UTC)

	return &audit.AuditService{Repository: repo, Now: func() time.Time { return now }}, repo, now
}

func TestNewAuditService(t *testing.T) {
	assert.NotNil(t, audit.NewAuditService(nil))
}

func TestRecord(t *testing.T) {
	ctx := context.Background()

	t.Run("fills id and time, encodes detail, keeps the target", func(t *testing.T) {
		svc, repo, now := newService(t)
		var got *models.AdminAudit
		repo.EXPECT().Insert(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, row *models.AdminAudit) error {
			got = row

			return nil
		})

		err := svc.Record(ctx, audit.Entry{ActorID: "u1", Action: audit.ActionGrantRole, TargetID: "u2", Detail: map[string]string{"role": "admin"}})
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(got.ID, "admin_audit_"), got.ID)
		assert.Equal(t, now, got.At)
		assert.Equal(t, "u1", got.ActorID)
		assert.Equal(t, audit.ActionGrantRole, got.Action)
		require.NotNil(t, got.TargetID)
		assert.Equal(t, "u2", *got.TargetID)
		assert.JSONEq(t, `{"role":"admin"}`, got.Detail)
	})

	t.Run("no target is null and no detail is an empty object", func(t *testing.T) {
		svc, repo, _ := newService(t)
		var got *models.AdminAudit
		repo.EXPECT().Insert(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, row *models.AdminAudit) error {
			got = row

			return nil
		})

		require.NoError(t, svc.Record(ctx, audit.Entry{ActorID: "u1", Action: "x"}))
		assert.Nil(t, got.TargetID)
		assert.Equal(t, "{}", got.Detail)
	})

	t.Run("passes write errors up", func(t *testing.T) {
		svc, repo, _ := newService(t)
		repo.EXPECT().Insert(gomock.Any(), gomock.Any()).Return(errors.New("db down"))
		assert.Error(t, svc.Record(ctx, audit.Entry{ActorID: "u1", Action: "x"}))
	})
}

func TestList(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 12, 9, 58, 0, 0, time.UTC)
	target := "u2"

	t.Run("maps rows and passes the cursor", func(t *testing.T) {
		svc, repo, _ := newService(t)
		repo.EXPECT().List(gomock.Any(), 8, "a9").Return([]models.AdminAudit{
			{ID: "a2", ActorID: "u1", Action: audit.ActionGrantRole, TargetID: &target, Detail: `{"role":"admin"}`, At: at},
			{ID: "a1", ActorID: "u1", Action: audit.ActionMarkEmailVerified, Detail: `not json`, At: at},
		}, nil)

		got, err := svc.List(ctx, 8, "a9")
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, &audit.Entry{ID: "a2", At: at, ActorID: "u1", Action: audit.ActionGrantRole, TargetID: "u2",
			Detail: map[string]string{"role": "admin"}}, got[0])
		assert.Equal(t, "", got[1].TargetID)
		assert.NotNil(t, got[1].Detail)
	})

	t.Run("clamps the limit", func(t *testing.T) {
		for _, tc := range []struct{ in, want int }{{0, audit.DefaultListLimit}, {1000, audit.MaxListLimit}} {
			svc, repo, _ := newService(t)
			repo.EXPECT().List(gomock.Any(), tc.want, "").Return(nil, nil)
			got, err := svc.List(ctx, tc.in, "")
			require.NoError(t, err)
			assert.NotNil(t, got)
		}
	})

	t.Run("passes read errors up", func(t *testing.T) {
		svc, repo, _ := newService(t)
		repo.EXPECT().List(gomock.Any(), 8, "").Return(nil, errors.New("db down"))
		_, err := svc.List(ctx, 8, "")
		assert.Error(t, err)
	})
}
