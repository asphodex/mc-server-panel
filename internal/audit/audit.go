package audit

import (
	"context"
	"encoding/json"
	"log"
	"time"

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

// List returns a page of audit entries (newest first) plus the total count.
func (l *Logger) List(ctx context.Context, limit, offset int) ([]models.AuditEntry, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	if err := l.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := l.pool.Query(ctx,
		`SELECT id, ts, actor, action, target, details FROM audit_log ORDER BY ts DESC LIMIT $1 OFFSET $2`,
		limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []models.AuditEntry
	for rows.Next() {
		var e models.AuditEntry
		var raw []byte
		if err := rows.Scan(&e.ID, &e.TS, &e.Actor, &e.Action, &e.Target, &raw); err != nil {
			return nil, 0, err
		}
		_ = json.Unmarshal(raw, &e.Details)
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// Clear deletes audit entries. If olderThanDays > 0 only entries older than that
// many days are removed; otherwise the whole log is cleared. Returns the count.
func (l *Logger) Clear(ctx context.Context, olderThanDays int) (int64, error) {
	if olderThanDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -olderThanDays)
		ct, err := l.pool.Exec(ctx, `DELETE FROM audit_log WHERE ts < $1`, cutoff)
		if err != nil {
			return 0, err
		}
		return ct.RowsAffected(), nil
	}
	ct, err := l.pool.Exec(ctx, `DELETE FROM audit_log`)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}
