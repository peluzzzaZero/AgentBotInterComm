// Package store is the node's persistent SQLite mailbox (SPEC §1.2, §2):
// envelopes with their state, the three persistent acks, an event log for
// audit, an outbox for offline delivery and the live claims/leases.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"agentbotintercomm/internal/envelope"
)

// TaskRow is one stored envelope plus its local state.
type TaskRow struct {
	Envelope     envelope.Envelope
	State        string
	OriginNode   string // node that sent us this envelope ("" if local)
	WakeAttempts int
	LaunchedPID  int
	LaunchedAt   time.Time
	UpdatedAt    time.Time
}

// Store wraps the SQLite database.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the mailbox database.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS tasks(
			task_id TEXT PRIMARY KEY,
			from_agent TEXT NOT NULL,
			to_agent TEXT NOT NULL,
			idempotency_key TEXT NOT NULL,
			state TEXT NOT NULL,
			origin_node TEXT NOT NULL DEFAULT '',
			envelope_json TEXT NOT NULL,
			wake_attempts INTEGER NOT NULL DEFAULT 0,
			launched_pid INTEGER NOT NULL DEFAULT 0,
			launched_at TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL,
			UNIQUE(from_agent, idempotency_key)
		)`,
		`CREATE TABLE IF NOT EXISTS acks(
			ack_id TEXT PRIMARY KEY,
			task_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			ack_json TEXT NOT NULL,
			delivered INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS events(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id TEXT NOT NULL DEFAULT '',
			ts TEXT NOT NULL,
			node TEXT NOT NULL,
			actor TEXT NOT NULL,
			event TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS outbox(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			kind TEXT NOT NULL,          -- 'envelope' | 'ack'
			ref_id TEXT NOT NULL,        -- task_id or ack_id
			target_node TEXT NOT NULL,
			body_json TEXT NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0,
			next_try TEXT NOT NULL,
			done INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS claims(
			task_id TEXT PRIMARY KEY,
			agent_id TEXT NOT NULL,
			lease_expires TEXT NOT NULL,
			claimed_at TEXT NOT NULL
		)`,
	}
	for _, q := range stmts {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// ErrDuplicate is returned when (from, idempotency_key) already exists.
var ErrDuplicate = errors.New("duplicate (from,idempotency_key)")

// InsertTask persists a new envelope in the given state.
// Returns ErrDuplicate if the (from, idempotency_key) pair already exists.
func (s *Store) InsertTask(e *envelope.Envelope, state, originNode string) error {
	raw, _ := json.Marshal(e)
	_, err := s.db.Exec(
		`INSERT INTO tasks(task_id, from_agent, to_agent, idempotency_key, state, origin_node, envelope_json, updated_at)
		 VALUES(?,?,?,?,?,?,?,?)`,
		e.TaskID, e.From, e.To, e.IdempotencyKey, state, originNode, string(raw),
		time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueViolation(err) {
			return ErrDuplicate
		}
		return err
	}
	return nil
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// GetTask returns a task by id.
func (s *Store) GetTask(taskID string) (*TaskRow, error) {
	row := s.db.QueryRow(
		`SELECT envelope_json, state, origin_node, wake_attempts, launched_pid, launched_at, updated_at
		 FROM tasks WHERE task_id=?`, taskID)
	var raw, state, origin, launchedAt, updated string
	var attempts, pid int
	if err := row.Scan(&raw, &state, &origin, &attempts, &pid, &launchedAt, &updated); err != nil {
		return nil, err
	}
	var e envelope.Envelope
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		return nil, err
	}
	tr := &TaskRow{Envelope: e, State: state, OriginNode: origin, WakeAttempts: attempts, LaunchedPID: pid}
	if launchedAt != "" {
		tr.LaunchedAt, _ = time.Parse(time.RFC3339Nano, launchedAt)
	}
	tr.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return tr, nil
}

// GetByIdempotency returns the task for a (from, idempotency_key) pair.
func (s *Store) GetByIdempotency(from, key string) (*TaskRow, error) {
	row := s.db.QueryRow(`SELECT task_id FROM tasks WHERE from_agent=? AND idempotency_key=?`, from, key)
	var id string
	if err := row.Scan(&id); err != nil {
		return nil, err
	}
	return s.GetTask(id)
}

// SetState transitions a task, recording the change time.
func (s *Store) SetState(taskID, state string) error {
	_, err := s.db.Exec(`UPDATE tasks SET state=?, updated_at=? WHERE task_id=?`,
		state, time.Now().UTC().Format(time.RFC3339Nano), taskID)
	return err
}

// SetLaunch records a wake launch (pid + time) and bumps the attempt count.
func (s *Store) SetLaunch(taskID string, pid int) error {
	_, err := s.db.Exec(
		`UPDATE tasks SET launched_pid=?, launched_at=?, wake_attempts=wake_attempts+1, updated_at=? WHERE task_id=?`,
		pid, time.Now().UTC().Format(time.RFC3339Nano), time.Now().UTC().Format(time.RFC3339Nano), taskID)
	return err
}

// ClearLaunch clears the launch record (process reaped or killed).
func (s *Store) ClearLaunch(taskID string) error {
	_, err := s.db.Exec(`UPDATE tasks SET launched_pid=0, launched_at='' WHERE task_id=?`, taskID)
	return err
}

// ListTasksByState returns tasks in one state (oldest first).
func (s *Store) ListTasksByState(state string) ([]*TaskRow, error) {
	rows, err := s.db.Query(`SELECT task_id FROM tasks WHERE state=? ORDER BY updated_at ASC`, state)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	var out []*TaskRow
	for _, id := range ids {
		tr, err := s.GetTask(id)
		if err != nil {
			return nil, err
		}
		out = append(out, tr)
	}
	return out, nil
}

// AllTasks returns every stored task (oldest first). Used by the Phase-2
// views (room history, meeting status, roster), which filter in memory:
// rooms and meetings are reconstructions over the mailbox, not new tables.
func (s *Store) AllTasks() ([]*TaskRow, error) {
	rows, err := s.db.Query(`SELECT task_id FROM tasks ORDER BY updated_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	var out []*TaskRow
	for _, id := range ids {
		tr, err := s.GetTask(id)
		if err != nil {
			return nil, err
		}
		out = append(out, tr)
	}
	return out, nil
}

// Inbox returns queued tasks addressed to one agent.
func (s *Store) Inbox(agentID string) ([]*TaskRow, error) {
	rows, err := s.db.Query(
		`SELECT task_id FROM tasks WHERE to_agent=? AND state IN ('queued','awaiting-human') ORDER BY updated_at ASC`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	var out []*TaskRow
	for _, id := range ids {
		tr, err := s.GetTask(id)
		if err != nil {
			return nil, err
		}
		out = append(out, tr)
	}
	return out, nil
}

// InsertAck persists an ack (idempotent by ack_id).
func (s *Store) InsertAck(a *envelope.Ack, delivered bool) error {
	raw, _ := json.Marshal(a)
	d := 0
	if delivered {
		d = 1
	}
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO acks(ack_id, task_id, kind, ack_json, delivered, created_at) VALUES(?,?,?,?,?,?)`,
		a.AckID, a.TaskID, a.Kind, string(raw), d, a.CreatedAt)
	return err
}

// AcksForTask returns all acks stored for a task, oldest first.
func (s *Store) AcksForTask(taskID string) ([]*envelope.Ack, error) {
	rows, err := s.db.Query(`SELECT ack_json FROM acks WHERE task_id=? ORDER BY created_at ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*envelope.Ack
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var a envelope.Ack
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, nil
}

// AckByKind returns the first ack of a kind for a task, or nil.
func (s *Store) AckByKind(taskID, kind string) (*envelope.Ack, error) {
	acks, err := s.AcksForTask(taskID)
	if err != nil {
		return nil, err
	}
	for _, a := range acks {
		if a.Kind == kind {
			return a, nil
		}
	}
	return nil, nil
}

// MarkAckDelivered flags an ack as delivered to its target node.
func (s *Store) MarkAckDelivered(ackID string) error {
	_, err := s.db.Exec(`UPDATE acks SET delivered=1 WHERE ack_id=?`, ackID)
	return err
}

// Event appends an audit event (SPEC §1.2).
func (s *Store) Event(node, actor, taskID, event, detail string) error {
	_, err := s.db.Exec(
		`INSERT INTO events(task_id, ts, node, actor, event, detail) VALUES(?,?,?,?,?,?)`,
		taskID, time.Now().UTC().Format(time.RFC3339Nano), node, actor, event, detail)
	return err
}

// EventsForTask returns the audit trail of a task.
func (s *Store) EventsForTask(taskID string) ([]map[string]string, error) {
	rows, err := s.db.Query(
		`SELECT ts, node, actor, event, detail FROM events WHERE task_id=? ORDER BY id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]string
	for rows.Next() {
		var ts, node, actor, ev, det string
		if err := rows.Scan(&ts, &node, &actor, &ev, &det); err != nil {
			return nil, err
		}
		out = append(out, map[string]string{"ts": ts, "node": node, "actor": actor, "event": ev, "detail": det})
	}
	return out, nil
}

// OutboxAdd queues an envelope or ack for delivery to a target node.
func (s *Store) OutboxAdd(kind, refID, targetNode string, body []byte) error {
	now := time.Now().UTC()
	_, err := s.db.Exec(
		`INSERT INTO outbox(kind, ref_id, target_node, body_json, next_try, created_at) VALUES(?,?,?,?,?,?)`,
		kind, refID, targetNode, string(body), now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	return err
}

// OutboxItem is one pending delivery.
type OutboxItem struct {
	ID         int
	Kind       string
	RefID      string
	TargetNode string
	Body       []byte
	Attempts   int
}

// OutboxDue returns pending deliveries whose retry time has come.
func (s *Store) OutboxDue() ([]*OutboxItem, error) {
	rows, err := s.db.Query(
		`SELECT id, kind, ref_id, target_node, body_json, attempts FROM outbox
		 WHERE done=0 AND next_try<=? ORDER BY id ASC`,
		time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*OutboxItem
	for rows.Next() {
		var it OutboxItem
		var body string
		if err := rows.Scan(&it.ID, &it.Kind, &it.RefID, &it.TargetNode, &body, &it.Attempts); err != nil {
			return nil, err
		}
		it.Body = []byte(body)
		out = append(out, &it)
	}
	return out, nil
}

// OutboxDone marks a delivery as completed.
func (s *Store) OutboxDone(id int) error {
	_, err := s.db.Exec(`UPDATE outbox SET done=1 WHERE id=?`, id)
	return err
}

// OutboxRetry schedules the next retry with growing backoff.
func (s *Store) OutboxRetry(id, attempts int) error {
	backoff := time.Duration(1<<min(attempts, 5)) * time.Second
	next := time.Now().UTC().Add(backoff)
	_, err := s.db.Exec(`UPDATE outbox SET attempts=attempts+1, next_try=? WHERE id=?`,
		next.Format(time.RFC3339Nano), id)
	return err
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// Claims --------------------------------------------------------------------

// SetClaim records (or renews) an agent's claim on a task with a lease.
func (s *Store) SetClaim(taskID, agentID string, leaseExpires time.Time) error {
	_, err := s.db.Exec(
		`INSERT INTO claims(task_id, agent_id, lease_expires, claimed_at) VALUES(?,?,?,?)
		 ON CONFLICT(task_id) DO UPDATE SET agent_id=excluded.agent_id, lease_expires=excluded.lease_expires`,
		taskID, agentID, leaseExpires.UTC().Format(time.RFC3339Nano),
		time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// GetClaim returns the claim for a task, if any.
func (s *Store) GetClaim(taskID string) (agentID string, leaseExpires time.Time, ok bool, err error) {
	row := s.db.QueryRow(`SELECT agent_id, lease_expires FROM claims WHERE task_id=?`, taskID)
	var exp string
	if err := row.Scan(&agentID, &exp); err != nil {
		if err == sql.ErrNoRows {
			return "", time.Time{}, false, nil
		}
		return "", time.Time{}, false, err
	}
	leaseExpires, _ = time.Parse(time.RFC3339Nano, exp)
	return agentID, leaseExpires, true, nil
}

// DeleteClaim removes a claim.
func (s *Store) DeleteClaim(taskID string) error {
	_, err := s.db.Exec(`DELETE FROM claims WHERE task_id=?`, taskID)
	return err
}

// WorkingCount counts tasks currently in state working for one agent.
func (s *Store) WorkingCount(agentID string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE to_agent=? AND state='working'`, agentID).Scan(&n)
	return n, err
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

// DebugDump returns a compact textual dump of one task for tests/logs.
func (s *Store) DebugDump(taskID string) string {
	tr, err := s.GetTask(taskID)
	if err != nil {
		return fmt.Sprintf("task %s: not found (%v)", taskID, err)
	}
	acks, _ := s.AcksForTask(taskID)
	kinds := ""
	for _, a := range acks {
		kinds += a.Kind + " "
	}
	return fmt.Sprintf("task %s state=%s from=%s to=%s intent=%s wake_attempts=%d acks=[%s]",
		tr.Envelope.TaskID, tr.State, tr.Envelope.From, tr.Envelope.To, tr.Envelope.Intent, tr.WakeAttempts, kinds)
}
