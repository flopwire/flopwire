package backup

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/syncproto"
	"github.com/minio/minio-go/v7"
)

// batchObjects returns entries whose stored objects differ in size, with a
// downloader that writes them, as copyObject sees them in a real backup.
func batchObjects(t *testing.T, rawSizes ...int) ([]Entry, objectDownloader) {
	t.Helper()
	stored := map[string][]byte{}
	var entries []Entry
	for i, size := range rawSizes {
		raw := make([]byte, size)
		state := uint32(i + 1)
		for j := range raw { // incompressible, so stored sizes track raw sizes
			state ^= state << 13
			state ^= state >> 17
			state ^= state << 5
			raw[j] = byte(state)
		}
		z := syncproto.Compress(nil, raw)
		key := fmt.Sprintf("chunks/%02d/object", i)
		stored[key] = z
		entries = append(entries, Entry{Key: key, Size: int64(len(z)), RawSize: int64(size), BLAKE3: syncproto.Sum(raw).String()})
	}
	return entries, fakeDownloader(func(_ context.Context, _, key, path string, _ minio.GetObjectOptions) error {
		return os.WriteFile(path, stored[key], 0600)
	})
}

func stagedBytes(t *testing.T, output string) (total int64) {
	t.Helper()
	err := filepath.WalkDir(output, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			total += info.Size()
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
	return total
}

func removeStagedObjects(t *testing.T, output string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(output, "objects")); err != nil {
		t.Error(err)
	}
}

func TestPlanBatches(t *testing.T) {
	const unit = allocationUnit
	for _, tc := range []struct {
		name  string
		sizes []int64
		limit int64
		want  []int
	}{
		{"no objects", nil, unit, nil},
		{"exact fit", []int64{unit, unit, unit}, 2 * unit, []int{2, 3}},
		{"oversize alone", []int64{unit, 5 * unit, unit}, 2 * unit, []int{1, 2, 3}},
		{"oversize first and last", []int64{5 * unit, 1, 5 * unit}, 2 * unit, []int{1, 2, 3}},
		{"tiny objects count as allocated", []int64{1, 1, 1}, 2 * unit, []int{2, 3}},
		{"bound below one unit", []int64{1, 1}, 1, []int{1, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var entries []Entry
			for _, size := range tc.sizes {
				entries = append(entries, Entry{Size: size})
			}
			if got := PlanBatches(entries, tc.limit); !slices.Equal(got, tc.want) {
				t.Fatalf("ends=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestCopyBatchesBoundsStagingAndKeepsEveryHash(t *testing.T) {
	const limit = 3 * allocationUnit
	entries, download := batchObjects(t, 4000, 4000, 4000, 4000, 9000, 100, 4*allocationUnit, 4000)
	output := t.TempDir()
	var peak atomic.Int64
	var batches []Batch
	seen := map[string]bool{}
	err := copyBatches(t.Context(), output, entries, 4, limit, func(ctx context.Context, entry Entry) (string, error) {
		sum, err := copyObject(ctx, download, "synthetic", output, entry, syncFileAndDir)
		size := stagedBytes(t, output)
		for old := peak.Load(); size > old && !peak.CompareAndSwap(old, size); old = peak.Load() {
		}
		return sum, err
	}, func(_ context.Context, batch Batch) error {
		staged := stagedBytes(t, output)
		if staged != batch.Bytes || (staged > limit && batch.Objects != 1) {
			t.Errorf("batch %+v holds %d bytes", batch, staged)
		}
		for _, entry := range entries {
			if _, err := os.Stat(objectPath(output, entry)); err == nil {
				if seen[entry.Key] {
					t.Errorf("object %s staged twice", entry.Key)
				}
				seen[entry.Key] = true
			}
		}
		batches = append(batches, batch)
		removeStagedObjects(t, output)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, entry := range entries {
		total += entry.Size
		if len(entry.SHA256) != 64 {
			t.Errorf("object %s has no stored hash", entry.Key)
		}
	}
	oversize := entries[6].Size
	if oversize <= limit || total <= 2*oversize {
		t.Fatalf("fixture too small: oversize=%d total=%d", oversize, total)
	}
	t.Logf("peak staging %d bytes, bound %d, largest object %d, all objects %d", peak.Load(), limit, oversize, total)
	if peak.Load() != oversize {
		t.Fatalf("peak=%d, want only the oversize object's %d bytes", peak.Load(), oversize)
	}
	if len(seen) != len(entries) || len(batches) != 6 || batches[5].Number != 6 {
		t.Fatalf("objects=%d batches=%+v", len(seen), batches)
	}
}

func TestCopyBatchesStopsOnFailure(t *testing.T) {
	grace := removalGrace
	removalGrace = 100 * time.Millisecond
	defer func() { removalGrace = grace }()
	refused := errors.New("synthetic upload failure")
	for _, tc := range []struct {
		name    string
		mutate  func(output string, entries []Entry)
		handoff func(output string) error
		want    string
		handed  int
	}{
		{name: "corrupt object", mutate: func(_ string, e []Entry) { e[1].BLAKE3 = "bad" }, want: "snapshot object mismatch", handed: 1},
		{name: "unsafe key in a later batch", mutate: func(_ string, e []Entry) { e[2].Key = "../escape" }, want: "unsafe object key", handed: 0},
		{name: "handoff refused", handoff: func(string) error { return refused }, want: refused.Error(), handed: 1},
		{name: "files left after acknowledgement", handoff: func(string) error { return nil }, want: "object files remain", handed: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries, download := batchObjects(t, 4000, 4000, 4000)
			output := t.TempDir()
			if tc.mutate != nil {
				tc.mutate(output, entries)
			}
			handed := 0
			err := copyBatches(t.Context(), output, entries, 2, allocationUnit, func(ctx context.Context, entry Entry) (string, error) {
				return copyObject(ctx, download, "synthetic", output, entry, syncFileAndDir)
			}, func(context.Context, Batch) error {
				handed++
				if tc.handoff != nil {
					return tc.handoff(output)
				}
				removeStagedObjects(t, output)
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) || handed != tc.handed {
				t.Fatalf("handed=%d err=%v", handed, err)
			}
		})
	}
}

func TestCopyBatchesReadsObjectsBackBeforeHandoff(t *testing.T) {
	entries, download := batchObjects(t, 4000)
	output := t.TempDir()
	err := copyBatches(t.Context(), output, entries, 1, allocationUnit, func(ctx context.Context, entry Entry) (string, error) {
		sum, err := copyObject(ctx, download, "synthetic", output, entry, syncFileAndDir)
		if err == nil {
			err = os.WriteFile(objectPath(output, entry), []byte("rotted after the copy"), 0600)
		}
		return sum, err
	}, func(context.Context, Batch) error {
		t.Error("handed over a corrupt batch")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "object verification failed") {
		t.Fatalf("err=%v", err)
	}
}

func TestBatchHandoffProtocol(t *testing.T) {
	for _, tc := range []struct{ name, answer string }{
		{"wrong batch", "ok 2\n"},
		{"bad acknowledgement", "failed\n"},
		{"unterminated other text", "ok"},
		{"oversize line", strings.Repeat("x", maxAcknowledgement+1) + "\n"},
		{"end of input", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, handoff := BatchHandoff(t.Context(), strings.NewReader(tc.answer), io.Discard)
			if err := handoff(ctx, Batch{Number: 1}); !errors.Is(err, ErrBatchAborted) {
				t.Fatalf("err=%v", err)
			}
		})
	}

	in, answer := io.Pipe()
	var out bytes.Buffer
	ctx, handoff := BatchHandoff(t.Context(), in, &out)
	for number := 1; number <= 2; number++ {
		go fmt.Fprintf(answer, "ok %d\n", number)
		if err := handoff(ctx, Batch{Number: number, Objects: 3, Bytes: 40}); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := out.String(), `{"batch":1,"objects":3,"bytes":40}`+"\n"+`{"batch":2,"objects":3,"bytes":40}`+"\n"; got != want {
		t.Fatalf("output=%q", got)
	}
	// The driver disappears while no acknowledgement is awaited.
	_ = answer.Close()
	receive(t, ctx.Done())
	if !errors.Is(context.Cause(ctx), ErrBatchAborted) {
		t.Fatalf("cause=%v", context.Cause(ctx))
	}
}

func TestBatchHandoffFailsWhenOutputIsClosed(t *testing.T) {
	in, answer := io.Pipe()
	defer answer.Close()
	reader, out := io.Pipe()
	_ = reader.Close()
	ctx, handoff := BatchHandoff(t.Context(), in, out)
	if err := handoff(ctx, Batch{Number: 1}); !errors.Is(err, ErrBatchAborted) {
		t.Fatalf("err=%v", err)
	}
}

func TestCreateRejectsInvalidBatchOptionsBeforeOutputMutation(t *testing.T) {
	handoff := func(context.Context, Batch) error { return nil }
	for _, opts := range []Options{{BatchBytes: -1}, {BatchBytes: 1}, {Handoff: handoff}, {BatchBytes: -1, Handoff: handoff}} {
		opts.EncryptedDestination = true
		output := filepath.Join(t.TempDir(), "backup")
		if _, err := Create(t.Context(), "unused", nil, "unused", output, opts); err == nil {
			t.Fatalf("accepted %+v", opts)
		}
		if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("output mutated: %v", err)
		}
	}
}

func TestVerifyDumpStopsAnAbortedBackupBeforePublication(t *testing.T) {
	output := t.TempDir()
	path := filepath.Join(output, "postgres.dump")
	if err := os.WriteFile(path, []byte("synthetic dump"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{DatabaseFile: "postgres.dump"}
	var err error
	if manifest.DatabaseSHA256, manifest.DatabaseSize, err = fileHash(path); err != nil {
		t.Fatal(err)
	}
	if err = verifyDump(t.Context(), output, manifest); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(ErrBatchAborted)
	if err = verifyDump(ctx, output, manifest); !errors.Is(err, ErrBatchAborted) {
		t.Fatalf("aborted: err=%v", err)
	}
	if err = os.WriteFile(path, []byte("synthetic rot!"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = verifyDump(t.Context(), output, manifest); err == nil || !strings.Contains(err.Error(), "verification failed") {
		t.Fatalf("changed dump: err=%v", err)
	}
}

// batchedCreateFailures needs a source with at least two objects. A driver
// that disappears or refuses must leave a failed state and no manifest.
func batchedCreateFailures(t *testing.T, sourceURL string, objects *minio.Client, bucket string) {
	t.Helper()
	for _, tc := range []struct {
		name  string
		drive func(output string, lines *bufio.Reader, answer *io.PipeWriter)
	}{
		{"end of input before the first batch", func(_ string, _ *bufio.Reader, answer *io.PipeWriter) { _ = answer.Close() }},
		{"end of input after an acknowledgement", func(output string, lines *bufio.Reader, answer *io.PipeWriter) {
			_, _ = lines.ReadString('\n')
			removeStagedObjects(t, output)
			_, _ = io.WriteString(answer, "ok 1\n")
			_ = answer.Close()
		}},
		{"refused batch", func(_ string, lines *bufio.Reader, answer *io.PipeWriter) {
			_, _ = lines.ReadString('\n')
			_, _ = io.WriteString(answer, "failed\n")
		}},
	} {
		output := filepath.Join(t.TempDir(), "backup")
		in, answer := io.Pipe()
		lines, out := io.Pipe()
		ctx, handoff := BatchHandoff(t.Context(), in, out)
		go tc.drive(output, bufio.NewReader(lines), answer)
		_, err := Create(ctx, sourceURL, objects, bucket, output, Options{EncryptedDestination: true, ObjectWorkers: 2, BatchBytes: 1, Handoff: handoff})
		_ = answer.Close()
		_ = lines.Close()
		if !errors.Is(err, ErrBatchAborted) {
			t.Fatalf("%s: err=%v", tc.name, err)
		}
		if _, err = os.Stat(filepath.Join(output, "manifest.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: manifest published: %v", tc.name, err)
		}
		raw, err := os.ReadFile(filepath.Join(output, "state.json"))
		if err != nil || !strings.Contains(string(raw), `"failed"`) || !strings.Contains(string(raw), `"batch_aborted"`) {
			t.Fatalf("%s: state=%s err=%v", tc.name, raw, err)
		}
	}
}
