package audit

import (
	"context"
	"encoding/json"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"
	"mc-server-panel/internal/events"
	"mc-server-panel/internal/models"
)

// Logger records audit entries to the database and emits them on the event bus
// for live transparency in the UI.
type Logger struct {
	pool *pgxpool.Pool
	bus  *events.Bus
}

func New(pool *pgxpool.Pool, bus *events.Bus) *Logger {
	return &Logger{pool: pool, bus: bus}
}

// Log writes an audit record. Failures are logged but never block the caller.
func (l *Logger) Log(ctx context.Context, actor, action, target string, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	js, _ := json.Marshal(details)
	var id int64
	var ts any
	err := l.pool.QueryRow(ctx,
		`INSERT INTO audit_log(actor,action,target,details) VALUES($1,$2,$3,$4) RETURNING id, ts`,
		actor, action, target, js).Scan(&id, &ts)
	if err != nil {
		log.Printf("audit: %v", err)
		return
	}
	l.bus.Publish("audit", models.AuditEntry{
		ID: id, Actor: actor, Action: action, Target: target, Details: details,
	})
}

// List returns the most recent audit entries (newest first).
func (l *Logger) List(ctx context.Context, limit int) ([]models.AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := l.pool.Query(ctx,
		`SELECT id, ts, actor, action, target, details FROM audit_log ORDER BY ts DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.AuditEntry
	for rows.Next() {
		var e models.AuditEntry
		var raw []byte
		if err := rows.Scan(&e.ID, &e.TS, &e.Actor, &e.Action, &e.Target, &raw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &e.Details)
		out = append(out, e)
	}
	return out, rows.Err()
}
