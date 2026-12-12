// Package audit records the admin audit trail: who did what to which account.
package audit

import (
	"context"
	"encoding/json"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/weeb-vip/auth/internal/services/audit/models"
	"github.com/weeb-vip/auth/internal/services/audit/repositories"
	"github.com/weeb-vip/auth/internal/tracing"
	"github.com/weeb-vip/auth/internal/ulid"
)

// Actions written to the trail.
const (
	ActionGrantRole         = "grant_role"
	ActionRevokeRole        = "revoke_role"
	ActionDisableAccount    = "disable_account"
	ActionEnableAccount     = "enable_account"
	ActionMarkEmailVerified = "mark_email_verified"
	ActionSendPasswordReset = "send_password_reset"
)

const (
	// MaxListLimit caps the page size of List.
	MaxListLimit = 100
	// DefaultListLimit is used when the caller asks for a page size below 1.
	DefaultListLimit = 20
)

// Entry is one admin action.
type Entry struct {
	ID       string
	At       time.Time
	ActorID  string
	Action   string
	TargetID string
	// Detail holds the action's extra facts, e.g. {"role": "admin"}.
	Detail map[string]string
}

// Recorder writes admin actions to the trail.
type Recorder interface {
	Record(ctx context.Context, entry Entry) error
}

// AuditServiceImpl writes and reads the admin audit trail.
type AuditServiceImpl interface {
	Recorder
	// List returns entries newest first. before is the id of the last entry
	// of the previous page ("" for the first page); limit is capped at
	// MaxListLimit.
	List(ctx context.Context, limit int, before string) ([]*Entry, error)
}

type AuditService struct {
	Repository repositories.AuditRepositoryImpl
	Now        func() time.Time
}

func NewAuditService(repository repositories.AuditRepositoryImpl) AuditServiceImpl {
	return &AuditService{Repository: repository, Now: time.Now}
}

func (s *AuditService) start(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	attrs = append(attrs, attribute.String("service", "audit"))

	return tracing.GetTracer(ctx).Start(ctx, "AuditService."+name,
		trace.WithAttributes(attrs...),
		tracing.GetEnvironmentAttribute(),
	)
}

func (s *AuditService) Record(ctx context.Context, entry Entry) error {
	ctx, span := s.start(ctx, "Record", attribute.String("audit.action", entry.Action))
	defer span.End()

	detail := entry.Detail
	if detail == nil {
		detail = map[string]string{}
	}

	encoded, err := json.Marshal(detail)
	if err != nil {
		return err
	}

	row := &models.AdminAudit{
		ID:      entry.ID,
		ActorID: entry.ActorID,
		Action:  entry.Action,
		Detail:  string(encoded),
		At:      entry.At,
	}
	if row.ID == "" {
		row.ID = ulid.New("admin_audit")
	}

	if row.At.IsZero() {
		row.At = s.Now()
	}

	if entry.TargetID != "" {
		target := entry.TargetID
		row.TargetID = &target
	}

	return s.Repository.Insert(ctx, row)
}

func (s *AuditService) List(ctx context.Context, limit int, before string) ([]*Entry, error) {
	ctx, span := s.start(ctx, "List", attribute.Int("limit", limit))
	defer span.End()

	if limit < 1 {
		limit = DefaultListLimit
	}

	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	rows, err := s.Repository.List(ctx, limit, before)
	if err != nil {
		return nil, err
	}

	out := make([]*Entry, 0, len(rows))

	for i := range rows {
		out = append(out, toEntry(&rows[i]))
	}

	return out, nil
}

func toEntry(row *models.AdminAudit) *Entry {
	entry := &Entry{
		ID:      row.ID,
		At:      row.At,
		ActorID: row.ActorID,
		Action:  row.Action,
		Detail:  map[string]string{},
	}

	if row.TargetID != nil {
		entry.TargetID = *row.TargetID
	}

	// Detail is written by Record, so it is always an object of strings; a
	// row edited by hand into something else just loses its detail.
	_ = json.Unmarshal([]byte(row.Detail), &entry.Detail)

	return entry
}
