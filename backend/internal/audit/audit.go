// Package audit writes the append-only audit log. Every state change records an
// event in the same transaction as the change itself.
package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/httpx"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
)

// Actor types.
const (
	ActorUser      = "user"
	ActorSystem    = "system"
	ActorAnonymous = "anonymous"
)

// Event is one audit record. Data must never contain secrets or PII such as
// passwords, tokens, bank details or government ids.
type Event struct {
	Action     string // e.g. "tenant.created"
	EntityType string // e.g. "tenant"
	EntityID   uuid.UUID
	Data       map[string]any
	// ActorID overrides the actor taken from the request principal (for example
	// the user who just logged in, or the admin created during registration).
	ActorID *uuid.UUID
}

// Recorder writes audit events.
type Recorder struct {
	clock clock.Clock
}

// NewRecorder returns a Recorder.
func NewRecorder(c clock.Clock) *Recorder { return &Recorder{clock: c} }

// Record inserts e within tx. The tenant comes from the transaction context.
func (r *Recorder) Record(ctx context.Context, tx pgx.Tx, e Event) error {
	tenantID, ok := db.TenantID(ctx)
	if !ok {
		return db.ErrNoTenant
	}
	actorType, actorID := ActorAnonymous, (*uuid.UUID)(nil)
	if p, ok := authz.FromContext(ctx); ok {
		actorType, actorID = ActorUser, &p.UserID
	}
	if e.ActorID != nil {
		actorType, actorID = ActorUser, e.ActorID
	}
	if authz.IsSystem(ctx) && actorID == nil {
		actorType = ActorSystem
	}
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("audit: marshal data: %w", err)
	}
	var entityID *uuid.UUID
	if e.EntityID != uuid.Nil {
		entityID = &e.EntityID
	}
	var reqID *string
	if id := httpx.RequestIDFrom(ctx); id != "" {
		reqID = &id
	}
	return store.New(tx).InsertAuditEvent(ctx, store.InsertAuditEventParams{
		ID: ids.New(), TenantID: tenantID, OccurredAt: r.clock.Now(),
		ActorType: actorType, ActorID: actorID, Action: e.Action,
		EntityType: e.EntityType, EntityID: entityID, RequestID: reqID, Data: raw,
	})
}
