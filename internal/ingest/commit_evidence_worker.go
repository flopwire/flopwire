package ingest

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CommitEvidenceWorker drains the durable projection backlog independently of
// reads. One transaction and one connection bound its concurrency and memory.
type CommitEvidenceWorker struct {
	Pool    *pgxpool.Pool
	Log     *slog.Logger
	Timeout time.Duration

	paced map[string]evidencePace // conversations that wait; used by one goroutine
}

// A projection reads the whole conversation, and every new message makes a
// live one dirty again and clears its durable retry_after. Without a pause a
// large live conversation is therefore read back to back. A projection that
// takes evidencePaceFloor or longer makes its conversation wait
// evidencePaceFactor times as long, so it occupies at most about 5% of the
// worker. A rewritten message deletes its conversation's evidence, and lookups
// miss those commits until the next projection: such a conversation waits a
// fifth as long. Each timeout in a row doubles the wait. A timeout also doubles the
// conversation's own limit, up to evidenceTimeoutGrowth times the base, and
// the limit stays until a run finishes in half the base. The conversation row
// is locked meanwhile, and uploads and hiding wait for it, which bounds the
// growth: a conversation that needs more is never projected.
const (
	evidencePaceFloor     = 250 * time.Millisecond
	evidencePaceFactor    = 20
	evidencePaceMax       = 30 * time.Minute
	evidenceLostShare     = 5 // the part of the wait after losing evidence
	evidenceTimeoutGrowth = 2
	evidencePacedMax      = 10000 // remembered conversations
)

type evidencePace struct {
	until    time.Time
	lost     time.Time     // the end of the wait if the evidence is lost
	timeouts int           // in a row
	limit    time.Duration // of the next attempt; 0 is the base timeout
	evidence bool          // the last projection stored evidence
}

func (w *CommitEvidenceWorker) base() time.Duration {
	if w.Timeout > 0 {
		return w.Timeout
	}
	return 2 * time.Second
}

// waiting lists the conversations still paced at now, and which of them need
// not wait longer if they lost their evidence. It forgets those whose wait ended long enough ago that a new
// attempt has had its chance, but keeps a raised limit for the next attempt.
func (w *CommitEvidenceWorker) waiting(now time.Time) (ids, evidence []string) {
	ids, evidence = []string{}, []string{}
	for id, p := range w.paced {
		switch {
		case now.Before(p.until):
			ids = append(ids, id)
			if p.evidence && !now.Before(p.lost) {
				evidence = append(evidence, id)
			}
		case now.Sub(p.until) > evidencePaceMax && (p.limit == 0 || len(w.paced) > evidencePacedMax):
			delete(w.paced, id)
		}
	}
	return ids, evidence
}

// pace records an attempt on conv that took d and ended in err. evidence
// reports that it stored some.
func (w *CommitEvidenceWorker) pace(conv string, now time.Time, d time.Duration, evidence bool, err error) {
	last := w.paced[conv]
	next := evidencePace{limit: last.limit, evidence: evidence}
	if err != nil {
		next.evidence = last.evidence
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		next.timeouts = last.timeouts + 1
		next.limit = min(max(last.limit, w.base())*2, w.base()*evidenceTimeoutGrowth)
	case err == nil && d < w.base()/2:
		next.limit = 0
	}
	if d >= evidencePaceFloor {
		wait := min(d*evidencePaceFactor<<min(max(next.timeouts-1, 0), 10), evidencePaceMax)
		next.until, next.lost = now.Add(wait), now.Add(wait/evidenceLostShare)
	} else if next.limit == 0 {
		delete(w.paced, conv)
		return
	}
	if w.paced == nil {
		w.paced = map[string]evidencePace{}
	}
	w.paced[conv] = next
}

func (w *CommitEvidenceWorker) Run(ctx context.Context) {
	recent := true
	after := ""
	for ctx.Err() == nil {
		worked, err := w.step(ctx, recent, &after)
		recent = !recent
		if err != nil && ctx.Err() == nil && w.Log != nil {
			w.Log.Warn("commit evidence projection retry", "error", err)
		}
		delay := time.Second
		if worked && err == nil {
			delay = 100 * time.Millisecond
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (w *CommitEvidenceWorker) step(ctx context.Context, recent bool, after *string) (bool, error) {
	work, cancel := context.WithTimeout(ctx, w.base())
	defer cancel()
	waiting, evidence := w.waiting(time.Now())
	tx, err := w.Pool.Begin(work)
	if err != nil {
		return false, err
	}
	defer rollbackCommitEvidence(tx)
	var conv string
	var revision int64
	order := "c.id"
	bookmark := *after
	if recent {
		order = "p.parsed_at DESC NULLS LAST,c.id"
		bookmark = ""
	}
	selectNext := func() error {
		where := ` AND (c.id<>ALL($1::uuid[]) OR c.id=ANY($2::uuid[])
  AND NOT EXISTS (SELECT 1 FROM commit_evidence e WHERE e.conversation_id=c.id))`
		args := []any{waiting, evidence}
		if bookmark != "" {
			where += " AND c.id>$3::uuid"
			args = append(args, bookmark)
		}
		return tx.QueryRow(work, `SELECT c.id::text,d.revision FROM conversations c JOIN commit_evidence_dirty d ON d.conversation_id=c.id
 LEFT JOIN source_parse_state p ON p.source_id=c.source_id
 WHERE c.hidden_at IS NULL AND NOT d.limited AND (d.retry_after IS NULL OR d.retry_after<=now())
 `+where+` ORDER BY `+order+` FOR UPDATE OF c SKIP LOCKED LIMIT 1`, args...).Scan(&conv, &revision)
	}
	err = selectNext()
	if errors.Is(err, pgx.ErrNoRows) && !recent && bookmark != "" {
		bookmark = ""
		*after = ""
		err = selectNext()
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !recent {
		// Advance even when projection fails or a concurrent mutation clears
		// its retry delay. Hot or poisoned UUIDs cannot pin historical work.
		*after = conv
	}
	started := time.Now()
	project, projectCancel := context.WithTimeout(ctx, max(w.paced[conv].limit, w.base()))
	defer projectCancel()
	stored := false
	err = RefreshCommitEvidence(project, tx, conv)
	if err == nil {
		err = tx.QueryRow(project, `SELECT EXISTS (SELECT 1 FROM commit_evidence WHERE conversation_id=$1)`, conv).Scan(&stored)
	}
	if err == nil {
		err = tx.Commit(project)
	}
	if ctx.Err() == nil {
		w.pace(conv, time.Now(), time.Since(started), stored, err)
	}
	if err == nil {
		return true, nil
	}
	// Roll back before retry bookkeeping; never expose a partial projection.
	rollbackCommitEvidence(tx)
	if ctx.Err() != nil {
		return true, err
	}
	retry, retryCancel := context.WithTimeout(ctx, time.Second)
	defer retryCancel()
	// A newer mutation must keep its fresh work eligible. Guard the revision.
	_, deferErr := w.Pool.Exec(retry, `UPDATE commit_evidence_dirty SET retry_after=now()+interval '30 seconds' WHERE conversation_id=$1 AND revision=$2`, conv, revision)
	return true, errors.Join(err, deferErr)
}

func rollbackCommitEvidence(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}
