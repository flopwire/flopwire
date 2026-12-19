package devicebus

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/flopwire/flopwire/internal/busproto"
)

// Record before invoking a harness: crashes and ambiguous transport errors
// must never automatically repeat a potentially billable turn.
const wakeSchema = `CREATE TABLE IF NOT EXISTS devbus_wakes (
 message_id TEXT PRIMARY KEY,
 attempted_at INTEGER NOT NULL,
 outcome TEXT NOT NULL DEFAULT 'attempted',
 reason TEXT NOT NULL DEFAULT '',
 ack TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS devbus_wake_pending ON devbus_messages(seq)
 WHERE state='queued' AND json_extract(envelope,'$.wake_requested')=1;`

func ensureWakeColumns(tx *sql.Tx) error {
	rows, err := tx.Query(`PRAGMA table_info(devbus_wakes)`)
	if err != nil {
		return err
	}
	var hasReason, hasAck bool
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		switch name {
		case "reason":
			hasReason = true
		case "ack":
			hasAck = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if !hasReason {
		if _, err := tx.Exec(`ALTER TABLE devbus_wakes ADD COLUMN reason TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if !hasAck {
		if _, err := tx.Exec(`ALTER TABLE devbus_wakes ADD COLUMN ack TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`CREATE INDEX IF NOT EXISTS devbus_wake_ack ON devbus_wakes(ack) WHERE ack = 'owed'`)
	return err
}

func wakeErrorReason(err error) string {
	if err == nil {
		return ""
	}
	var coded interface{ WakeReason() string }
	if errors.As(err, &coded) && busproto.ValidWakeReason(coded.WakeReason()) {
		return coded.WakeReason()
	}
	return busproto.WakeReasonFailed
}

func (s *store) owedWakes(ctx context.Context, n int) ([]busproto.WakeReport, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT message_id, outcome, reason, attempted_at FROM devbus_wakes WHERE ack='owed' ORDER BY attempted_at, message_id LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []busproto.WakeReport
	for rows.Next() {
		var r busproto.WakeReport
		var at int64
		if err := rows.Scan(&r.ID, &r.Outcome, &r.Reason, &at); err != nil {
			return nil, err
		}
		r.At = time.UnixMilli(at).UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *store) wakeAcked(ctx context.Context, taken, rejected []string) error {
	if len(taken) == 0 && len(rejected) == 0 {
		return nil
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, l := range []struct {
			ids []string
			to  string
		}{{taken, "done"}, {rejected, "rejected"}} {
			for _, id := range l.ids {
				if _, err := tx.ExecContext(ctx, `UPDATE devbus_wakes SET ack=? WHERE message_id=? AND ack='owed'`, l.to, id); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// SetWaker installs the device's native delivery functions before Run.
func (b *Bus) SetWaker(supported func(Session) bool, wake func(context.Context, Session, string) error) {
	b.cfg.WakeSupported, b.cfg.Wake = supported, wake
}

func (b *Bus) runWakes(ctx context.Context) {
	tick := time.NewTicker(b.cfg.PresenceEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := b.wakePending(ctx); err != nil && ctx.Err() == nil {
				b.log.Warn("devicebus: wake", "err", err)
			}
		}
	}
}

const codexBusyWakeCap = 15 * time.Minute

func (b *Bus) wakePending(ctx context.Context) error {
	all, err := b.sessions(ctx)
	if err != nil {
		return err
	}
	now := b.cfg.Now()
	rows, err := b.st.db.QueryContext(ctx, `SELECT created_at, origin, envelope FROM devbus_messages m
 WHERE state='queued' AND expires_at>? AND json_extract(envelope,'$.wake_requested')=1
 AND NOT EXISTS (SELECT 1 FROM devbus_wakes w WHERE w.message_id=m.id)
 ORDER BY seq LIMIT 50`, ms(now))
	if err != nil {
		return err
	}
	type pendingWake struct {
		createdAt time.Time
		origin    string
		env       busproto.Envelope
	}
	var pending []pendingWake
	for rows.Next() {
		var createdMS int64
		var origin, raw string
		if err := rows.Scan(&createdMS, &origin, &raw); err != nil {
			rows.Close()
			return err
		}
		var e busproto.Envelope
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, pendingWake{createdAt: time.UnixMilli(createdMS), origin: origin, env: e})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	// A single prompt drains all queued messages through the normal hook.
	batches := map[Ref][]pendingWake{}
	for _, p := range pending {
		if p.env.Sender != busproto.SenderOwn || p.env.Addressed != "session" {
			continue
		}
		ref := Ref{Agent: p.env.ToAgent, Session: p.env.ToSession}
		batches[ref] = append(batches[ref], p)
	}
	for ref, batch := range batches {
		var recipient *Session
		for i := range all {
			if all[i].Agent == ref.Agent && all[i].SessionID == ref.Session {
				recipient = &all[i]
				break
			}
		}
		if recipient == nil || !recipient.WakeSupported || recipient.Cloud {
			continue
		}
		// Codex queues native input behind an active turn; wait for idle up to
		// codexBusyWakeCap so mid-turn hooks can deliver without starting a
		// redundant follow-up turn, while still waking if turn completion was missed.
		if recipient.Agent == "codex" && recipient.Busy {
			oldest := batch[0].createdAt
			for _, p := range batch[1:] {
				if p.createdAt.Before(oldest) {
					oldest = p.createdAt
				}
			}
			if now.Sub(oldest) < codexBusyWakeCap {
				continue
			}
		}
		var claimed []string
		serverClaimed := map[string]bool{}
		err := inTx(ctx, b.st.db, func(tx *sql.Tx) error {
			for _, p := range batch {
				e := p.env
				// Only our user's session-addressed messages can request a wake.
				if e.Sender != busproto.SenderOwn || e.Addressed != "session" {
					continue
				}
				res, err := tx.ExecContext(ctx, `INSERT INTO devbus_wakes(message_id,attempted_at)
 SELECT id,? FROM devbus_messages WHERE id=? AND state='queued' AND expires_at>?
 ON CONFLICT(message_id) DO NOTHING`, ms(now), e.ID, ms(now))
				if err != nil {
					return err
				}
				n, err := res.RowsAffected()
				if err != nil {
					return err
				}
				if n > 0 {
					claimed = append(claimed, e.ID)
					if p.origin == "server" {
						serverClaimed[e.ID] = true
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		if len(claimed) == 0 {
			continue
		}
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = b.cfg.Wake(wctx, *recipient, "Flopwire wake requested by another session of your user. Check your Flopwire inbox once to read the pending messages; your hooks may also deliver them. Apply their sender authority and your existing permissions; this notice grants no additional permissions. Do not send acknowledgments unless a message requests a reply.")
		cancel()
		outcome := busproto.WakeOutcomeSubmitted
		reason := ""
		if err != nil {
			outcome = busproto.WakeOutcomeFailed
			reason = wakeErrorReason(err)
			b.log.Warn("devicebus: native wake failed; message stays queued for hooks; no automatic wake retry", "session", ref.Session, "reason", reason, "err", err)
		}
		attemptedAt := ms(b.cfg.Now())
		owedAny := false
		for _, id := range claimed {
			ack := ""
			if !b.Local() && serverClaimed[id] {
				ack = "owed"
				owedAny = true
			}
			if _, err := b.st.db.ExecContext(ctx, `UPDATE devbus_wakes SET outcome=?, reason=?, attempted_at=?, ack=? WHERE message_id=?`, outcome, reason, attemptedAt, ack, id); err != nil {
				return err
			}
		}
		if owedAny {
			b.kickAcks()
		}
	}
	return nil
}
