package backup

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// allocationUnit is the smallest space a file takes on common filesystems.
// Batches count whole units, so many tiny objects cannot exceed the bound.
const allocationUnit = 4096

// maxAcknowledgement bounds one line read from the batch driver.
const maxAcknowledgement = 256

// removalGrace is how long removed files may stay visible to this process.
var removalGrace = 10 * time.Second

// ErrBatchAborted reports that the driver closed its input or sent anything
// but the expected acknowledgement. The backup fails without a manifest.
var ErrBatchAborted = errors.New("backup aborted: batch was not acknowledged")

// Batch describes the object files currently under <output>/objects. Number
// starts at 1. Bytes is the sum of the stored object sizes.
type Batch struct {
	Number  int   `json:"batch"`
	Objects int   `json:"objects"`
	Bytes   int64 `json:"bytes"`
}

// BatchSummary is the last line of a completed batched backup.
type BatchSummary struct {
	Status  string `json:"status"`
	Batches int    `json:"batches"`
	Objects int    `json:"objects"`
	Bytes   int64  `json:"bytes"`
}

// PlanBatches returns the end index of each batch, in entry order. A batch
// stays within limit bytes on disk; a larger object gets its own batch.
func PlanBatches(entries []Entry, limit int64) []int {
	var ends []int
	var used int64
	for i, entry := range entries {
		size := (entry.Size + allocationUnit - 1) / allocationUnit * allocationUnit
		if used > 0 && size > limit-used {
			ends = append(ends, i)
			used = 0
		}
		used += size
	}
	if len(entries) > 0 {
		ends = append(ends, len(entries))
	}
	return ends
}

// SummarizeBatches describes a manifest that was copied with PlanBatches.
func SummarizeBatches(manifest Manifest, limit int64) BatchSummary {
	summary := BatchSummary{Status: "complete", Batches: len(PlanBatches(manifest.Objects, limit)), Objects: len(manifest.Objects)}
	for _, entry := range manifest.Objects {
		summary.Bytes += entry.Size
	}
	return summary
}

// copyBatches copies one batch, reads it back from disk, and hands it over.
// The next batch starts only when the handed-over files are gone, so at most
// one batch is on disk at any time.
func copyBatches(ctx context.Context, output string, entries []Entry, workers int, limit int64,
	copy func(context.Context, Entry) (string, error), handoff func(context.Context, Batch) error) error {
	if err := validateKeys(entries); err != nil {
		return err
	}
	start := 0
	for i, end := range PlanBatches(entries, limit) {
		batch := entries[start:end]
		start = end
		if err := copyObjects(ctx, batch, workers, copy); err != nil {
			return err
		}
		if err := copyObjects(ctx, batch, workers, func(_ context.Context, entry Entry) (string, error) {
			return entry.SHA256, verifyObjectFile(output, entry)
		}); err != nil {
			return err
		}
		described := Batch{Number: i + 1, Objects: len(batch)}
		for _, entry := range batch {
			described.Bytes += entry.Size
		}
		if err := handoff(ctx, described); err != nil {
			return err
		}
		if err := awaitRemoval(ctx, output, batch); err != nil {
			return fmt.Errorf("acknowledged batch %d: %w", described.Number, err)
		}
	}
	return nil
}

// awaitRemoval requires every object file of an acknowledged batch to be gone.
// A directory shared into a virtual machine can show removed files briefly.
func awaitRemoval(ctx context.Context, output string, batch []Entry) error {
	deadline := time.Now().Add(removalGrace)
	for _, entry := range batch {
		for {
			_, err := os.Lstat(objectPath(output, entry))
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			if err != nil {
				return fmt.Errorf("check removed object file: %w", err)
			}
			if time.Now().After(deadline) {
				return errors.New("object files remain in staging")
			}
			select {
			case <-ctx.Done():
				return context.Cause(ctx)
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	return nil
}

// BatchHandoff connects Create to a driver process. The returned handoff
// writes one JSON line per batch to out and waits for "ok <batch>" on in.
// The returned context ends as soon as in closes, so a backup whose driver is
// gone stops during a copy or a dump too, not only at the next handoff.
func BatchHandoff(parent context.Context, in io.Reader, out io.Writer) (context.Context, func(context.Context, Batch) error) {
	ctx, cancel := context.WithCancelCause(parent)
	lines := make(chan string)
	go func() {
		scanner := bufio.NewScanner(in)
		scanner.Buffer(make([]byte, maxAcknowledgement), maxAcknowledgement)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
			case <-ctx.Done():
				return
			}
		}
		cancel(ErrBatchAborted)
	}()
	return ctx, func(ctx context.Context, batch Batch) error {
		raw, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		if _, err = out.Write(append(raw, '\n')); err != nil {
			return fmt.Errorf("%w: %v", ErrBatchAborted, err)
		}
		select {
		case line := <-lines:
			if line != fmt.Sprintf("ok %d", batch.Number) {
				return ErrBatchAborted
			}
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

func objectPath(output string, entry Entry) string {
	return filepath.Join(output, "objects", filepath.FromSlash(entry.Key))
}

func verifyObjectFile(output string, entry Entry) error {
	sums, err := fileSums(objectPath(output, entry), entry.RawSize)
	if err != nil {
		return err
	}
	if sums.sha256 != entry.SHA256 || sums.blake3 != entry.BLAKE3 || sums.size != entry.Size {
		return fmt.Errorf("object verification failed: %s", entry.Key)
	}
	return nil
}
