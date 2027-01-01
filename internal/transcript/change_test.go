package transcript

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// failReader fails the test if Decide reads anything.
type failReader struct{ t *testing.T }

func (f failReader) ReadAt([]byte, int64) (int, error) {
	f.t.Fatal("Decide read the file although the tuple was unchanged")
	return 0, errors.New("unreachable")
}

// indexFile parses path to its last complete line and returns the watermark,
// as the device agent does after a parse.
func indexFile(t *testing.T, path string) Watermark {
	t.Helper()
	id, err := StatIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	sampled := time.Now()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lr := NewLineReader(f, 0, 0, id.Size, LineReaderOptions{})
	for {
		if _, err := lr.Next(); err != nil {
			break
		}
	}
	w, err := NewWatermark(f, id, sampled, Cursor{Offset: lr.Offset(), LineNo: lr.LineNo()})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func decide(t *testing.T, w *Watermark, path string) Change {
	t.Helper()
	id, err := StatIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c, err := Decide(w, id, f)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeAt overwrites bytes in place without changing the inode.
func writeAt(t *testing.T, path string, off int64, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteAt([]byte(s), off); err != nil {
		t.Fatal(err)
	}
}

func appendFile(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

// tick waits past the coarsest ctime granularity CI kernels use.
func tick() { time.Sleep(30 * time.Millisecond) }

// lines builds n JSONL lines of roughly width bytes each.
func lines(prefix string, n, width int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(`{"id":"` + prefix + `","pad":"` + strings.Repeat("p", width) + "\"}\n")
	}
	return b.String()
}

func TestDecideNoWatermarkIsRewrite(t *testing.T) {
	c, err := Decide(nil, Identity{Size: 10}, bytes.NewReader(nil))
	if err != nil || c.Decision != Rewrite {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestDecideUnchangedTupleReadsNothing(t *testing.T) {
	w := &Watermark{Identity: Identity{ID: FileID{1, 2}, Size: 100, CTime: 1_000}, SampledAt: 1_000 + int64(time.Hour), Offset: 100}
	c, err := Decide(w, w.Identity, failReader{t})
	if err != nil || c.Decision != Unchanged || c.Verified {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestDecideRacyUnchangedIsVerified(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, lines("a", 3, 10))
	w := indexFile(t, path) // just written: ctime is within RacyWindow
	if !w.Racy() {
		t.Skip("filesystem ctime not racy relative to wall clock")
	}
	c := decide(t, &w, path)
	if c.Decision != Unchanged || !c.Verified {
		t.Fatalf("got %+v", c)
	}
}

func TestDecideAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, lines("a", 3, 10)+`{"partial":`)
	w := indexFile(t, path)
	tick()
	appendFile(t, path, "1}\n"+lines("b", 2, 10))
	if c := decide(t, &w, path); c.Decision != Append {
		t.Fatalf("got %+v", c)
	}
	// Resuming at the watermark yields the completed partial line first.
	f, _ := os.Open(path)
	defer f.Close()
	fi, _ := f.Stat()
	lr := NewLineReader(f, w.Offset, w.LineNo, fi.Size(), LineReaderOptions{})
	l, err := lr.Next()
	if err != nil || string(l.Data) != `{"partial":1}` || l.No != 4 {
		t.Fatalf("first resumed line = %+v, %v", l, err)
	}
}

func TestDecideSameSizeRewrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	body := lines("a", 2000, 60) // > head + anchor windows
	writeFile(t, path, body)
	w := indexFile(t, path)
	tick()
	mid := int64(len(body) / 2)
	writeAt(t, path, mid, "Z") // middle byte, outside head and anchor
	fi, _ := os.Stat(path)
	if err := os.Chtimes(path, fi.ModTime(), fi.ModTime()); err != nil { // restore mtime: must not matter
		t.Fatal(err)
	}
	c := decide(t, &w, path)
	if c.Decision != Rewrite || !strings.Contains(c.Reason, "without growing") {
		t.Fatalf("same-size rewrite: got %+v", c)
	}
}

func TestDecideEditLastLineThenAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	body := lines("a", 500, 60)
	writeFile(t, path, body)
	w := indexFile(t, path)
	tick()
	writeAt(t, path, int64(len(body))-5, "X") // failed streaming line rewritten in place
	appendFile(t, path, lines("b", 3, 10))    // then the file grows
	c := decide(t, &w, path)
	if c.Decision != Rewrite || !strings.Contains(c.Reason, "before offset") {
		t.Fatalf("got %+v", c)
	}
}

func TestDecideHeadEditThenAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	body := lines("a", 2000, 60)
	writeFile(t, path, body)
	w := indexFile(t, path)
	tick()
	writeAt(t, path, 10, "Q") // compaction cleanup rewrites the head
	appendFile(t, path, lines("b", 3, 10))
	c := decide(t, &w, path)
	if c.Decision != Rewrite || !strings.Contains(c.Reason, "4KB") {
		t.Fatalf("got %+v", c)
	}
}

func TestDecideTruncation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, lines("a", 10, 10))
	w := indexFile(t, path)
	tick()
	if err := os.Truncate(path, 20); err != nil {
		t.Fatal(err)
	}
	if c := decide(t, &w, path); c.Decision != Rewrite {
		t.Fatalf("got %+v", c)
	}
}

func TestDecideNewInode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	body := lines("a", 10, 10)
	writeFile(t, path, body)
	w := indexFile(t, path)
	if w.Identity.ID.IsZero() {
		t.Skip("no file identity on this platform")
	}
	// Atomic replace with identical content plus an append: only the inode tells.
	tmp := filepath.Join(dir, "s.tmp")
	writeFile(t, tmp, body+lines("b", 1, 10))
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	if c := decide(t, &w, path); c.Decision != Rewrite || !strings.Contains(c.Reason, "identity") {
		t.Fatalf("got %+v", c)
	}
}

// mutableFile is an in-memory file a test can rewrite between reads.
type mutableFile struct{ b []byte }

func (m *mutableFile) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(m.b)) {
		return 0, io.EOF
	}
	n := copy(p, m.b[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func scanAll(t *testing.T, r io.ReaderAt, cur Cursor, size int64) Cursor {
	t.Helper()
	next, err := ScanJSONL(context.Background(), Input{R: r, Size: size}, cur, LineReaderOptions{}, func(*LineReader, *Line) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return next
}

// A rewrite that lands after the parse read the bytes but before the
// watermark is taken must still be detected (P2): the watermark hashes the
// bytes the parse consumed, not the file as it is afterwards.
func TestReadRecorderWatermarkSeesRewriteDuringParse(t *testing.T) {
	var lines []string
	for i := range 3000 {
		lines = append(lines, fmt.Sprintf(`{"n":%d,"pad":"%s"}`, i, strings.Repeat("p", 40)))
	}
	orig := []byte(strings.Join(lines, "\n") + "\n")
	for _, start := range []int{0, len(orig) / 2} {
		f := &mutableFile{b: bytes.Clone(orig)}
		id := Identity{ID: FileID{1, 1}, Size: int64(len(orig)), CTime: 1}
		cur := Cursor{}
		if start > 0 {
			cur = scanAll(t, f, Cursor{}, int64(start)) // an earlier pass
		}
		rec, err := NewReadRecorder(f, cur.Offset)
		if err != nil {
			t.Fatal(err)
		}
		next := scanAll(t, rec, cur, id.Size)
		if next.Offset != int64(len(orig)) {
			t.Fatalf("parsed to %d of %d", next.Offset, len(orig))
		}
		// The harness rewrites the tail in place (same size), then appends.
		rewritten := bytes.Clone(orig)
		copy(rewritten[len(rewritten)-30:], strings.Repeat("Z", 29))
		f.b = append(rewritten, []byte(`{"n":"new"}`+"\n")...)

		stale, err := NewWatermark(f, id, time.Unix(0, 1e12), next)
		if err != nil {
			t.Fatal(err)
		}
		grown := Identity{ID: id.ID, Size: int64(len(f.b)), CTime: 2}
		if c, _ := Decide(&stale, grown, f); c.Decision != Append {
			t.Fatalf("start %d: post-parse watermark decided %v, the bug this test guards against is gone?", start, c.Decision)
		}
		wm, err := rec.Watermark(id, time.Unix(0, 1e12), next)
		if err != nil {
			t.Fatal(err)
		}
		if c, _ := Decide(&wm, grown, f); c.Decision != Rewrite {
			t.Fatalf("start %d: recorded watermark decided %v (%s), want rewrite", start, c.Decision, c.Reason)
		}
		// Without a rewrite the recorded watermark equals the file's.
		f.b = orig
		clean, _ := NewWatermark(f, id, time.Unix(0, 1e12), next)
		wm2, _ := rec.Watermark(id, time.Unix(0, 1e12), next)
		if start == 0 {
			if !wm2.Equal(clean) {
				t.Fatalf("start %d: recorded watermark differs from the file's on an unchanged file", start)
			}
		} else {
			wm2NoHash := clean
			wm2NoHash.ContentHash = [32]byte{}
			wm2NoHash.HashState = nil
			if !wm2.Equal(wm2NoHash) {
				t.Fatalf("start %d: legacy recorded watermark differs from the file's on an unchanged file", start)
			}
		}
		// Nothing new to read: the primed window still covers the anchor.
		rec2, _ := NewReadRecorderFrom(f, &clean)
		again := scanAll(t, rec2, next, id.Size)
		if wm3, _ := rec2.Watermark(id, time.Unix(0, 1e12), again); !wm3.Equal(clean) {
			t.Fatalf("start %d: primed-only watermark differs", start)
		}
	}
}

func TestDecideMetadataOnlyTouchUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	body := lines("a", 2000, 60) // > head + anchor windows
	writeFile(t, path, body)
	w := indexFile(t, path)
	if len(w.HashState) == 0 {
		t.Fatal("expected HashState to be populated")
	}
	tick()
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	c := decide(t, &w, path)
	if c.Decision != Unchanged || !c.Verified {
		t.Fatalf("metadata-only touch: got %+v, want verified Unchanged", c)
	}
}

func TestDecideLegacyWatermarkWithoutContentHashRewritesOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	body := lines("a", 2000, 60)
	writeFile(t, path, body)
	w := indexFile(t, path)
	w.ContentHash = [32]byte{}
	w.HashState = nil
	tick()
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	c := decide(t, &w, path)
	if c.Decision != Rewrite || !strings.Contains(c.Reason, "without growing") {
		t.Fatalf("legacy watermark ctime change: got %+v, want Rewrite", c)
	}
}

func TestDecideIncompleteTrailingLineStillRewrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	body := lines("a", 2000, 60) + `{"partial":`
	writeFile(t, path, body)
	w := indexFile(t, path)
	if w.Offset >= w.Identity.Size {
		t.Fatalf("expected offset %d < size %d", w.Offset, w.Identity.Size)
	}
	tick()
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	c := decide(t, &w, path)
	if c.Decision != Rewrite || !strings.Contains(c.Reason, "without growing") {
		t.Fatalf("incomplete trailing line with ctime change: got %+v, want Rewrite", c)
	}
}

func TestReadRecorderFromIncrementalHashMatchesFull(t *testing.T) {
	var allLines []string
	for i := range 6000 {
		allLines = append(allLines, fmt.Sprintf(`{"n":%d,"pad":"%s"}`, i, strings.Repeat("q", 55)))
	}
	part1 := strings.Join(allLines[:3000], "\n") + "\n" + `{"partial":`
	part2 := `1}` + "\n" + strings.Join(allLines[3000:], "\n") + "\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	writeFile(t, path, part1)

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id1, _ := StatIdentity(path)
	rec1, err := NewReadRecorderFrom(f, nil)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	cur1 := scanAll(t, rec1, Cursor{}, id1.Size)
	wm1, err := rec1.Watermark(id1, time.Unix(0, 1e12), cur1)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	want1 := sha256.Sum256([]byte(part1[:cur1.Offset]))
	if wm1.ContentHash != want1 || len(wm1.HashState) == 0 {
		t.Fatalf("initial incremental hash mismatch: got %x, want %x", wm1.ContentHash, want1)
	}

	// Append completing the partial line plus > recordWindow bytes.
	appendFile(t, path, part2)
	id2, _ := StatIdentity(path)
	f, err = os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	rec2, err := NewReadRecorderFrom(f, &wm1)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	cur2 := scanAll(t, rec2, cur1, id2.Size)
	// Simulate an oversized-line re-read of an earlier span inside the file.
	re := make([]byte, 4096)
	_, _ = rec2.ReadAt(re, 1024)
	wm2, err := rec2.Watermark(id2, time.Unix(0, 2e12), cur2)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	full := part1 + part2
	want2 := sha256.Sum256([]byte(full[:cur2.Offset]))
	if wm2.ContentHash != want2 || len(wm2.HashState) == 0 {
		t.Fatalf("appended incremental hash mismatch: got %x, want %x", wm2.ContentHash, want2)
	}

	// Subsequent metadata-only touch must decide Unchanged.
	tick()
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	c := decide(t, &wm2, path)
	if c.Decision != Unchanged || !c.Verified {
		t.Fatalf("after incremental append, chtimes got %+v, want verified Unchanged", c)
	}
}

func TestExtendWatermarkIncrementalMatchesFull(t *testing.T) {
	part1 := lines("a", 1500, 60)
	part2 := lines("b", 1500, 60)
	full := []byte(part1 + part2)

	wm1, err := NewWatermark(bytes.NewReader([]byte(part1)), Identity{ID: FileID{1, 2}, Size: int64(len(part1)), CTime: 1}, time.Unix(0, 1e12), Cursor{Offset: int64(len(part1)), LineNo: 1500})
	if err != nil {
		t.Fatal(err)
	}
	id2 := Identity{ID: FileID{1, 2}, Size: int64(len(full)), CTime: 2}
	cur2 := Cursor{Offset: int64(len(full)), LineNo: 3000}
	ext, err := ExtendWatermark(&wm1, bytes.NewReader(full), id2, time.Unix(0, 2e12), cur2)
	if err != nil {
		t.Fatal(err)
	}
	want, err := NewWatermark(bytes.NewReader(full), id2, time.Unix(0, 2e12), cur2)
	if err != nil {
		t.Fatal(err)
	}
	if !ext.Equal(want) {
		t.Fatalf("ExtendWatermark mismatch:\ngot:  %x (state %d bytes)\nwant: %x (state %d bytes)", ext.ContentHash, len(ext.HashState), want.ContentHash, len(want.HashState))
	}
}

type countingReaderAt struct {
	r         io.ReaderAt
	totalRead int64
	maxRead   int
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(p, off)
	c.totalRead += int64(n)
	if n > c.maxRead {
		c.maxRead = n
	}
	return n, err
}

func TestNewReadRecorderFromBoundedPrime(t *testing.T) {
	const totalLen = (2 << 20) + 4096
	data := make([]byte, totalLen)
	for i := range data {
		data[i] = byte('a' + (i*31+i/97)%26)
	}
	id := Identity{ID: FileID{1, 2}, Size: totalLen, CTime: 2}
	sampledAt := time.Unix(0, 2e12)
	want, err := NewWatermark(bytes.NewReader(data), id, sampledAt, Cursor{Offset: totalLen})
	if err != nil {
		t.Fatal(err)
	}

	starts := []int64{
		0,
		HeadHashLen / 2,
		HeadHashLen + 100,
		AnchorLen + 100,
		2 << 20,
	}
	for _, start := range starts {
		t.Run(fmt.Sprintf("start=%d", start), func(t *testing.T) {
			var prev *Watermark
			if start > 0 {
				w, err := NewWatermark(bytes.NewReader(data[:start]), Identity{ID: FileID{1, 2}, Size: start, CTime: 1}, time.Unix(0, 1e12), Cursor{Offset: start})
				if err != nil {
					t.Fatal(err)
				}
				prev = &w
			}

			cr := &countingReaderAt{r: bytes.NewReader(data)}
			rec, err := NewReadRecorderFrom(cr, prev)
			if err != nil {
				t.Fatal(err)
			}
			if cr.totalRead > HeadHashLen+AnchorLen {
				t.Errorf("prime totalRead=%d exceeds HeadHashLen+AnchorLen=%d", cr.totalRead, HeadHashLen+AnchorLen)
			}
			if cr.maxRead > AnchorLen {
				t.Errorf("prime maxRead=%d exceeds AnchorLen=%d", cr.maxRead, AnchorLen)
			}

			cr.totalRead, cr.maxRead = 0, 0
			buf := make([]byte, 64<<10)
			for off := start; off < totalLen; {
				chunk := buf[:min(len(buf), int(totalLen-off))]
				n, err := rec.ReadAt(chunk, off)
				if err != nil && !errors.Is(err, io.EOF) {
					t.Fatal(err)
				}
				if n == 0 {
					t.Fatalf("short read at offset %d", off)
				}
				off += int64(n)
			}
			got, err := rec.Watermark(id, sampledAt, Cursor{Offset: totalLen})
			if err != nil {
				t.Fatal(err)
			}
			if !got.Equal(want) {
				t.Fatalf("watermark mismatch:\ngot:  %+v\nwant: %+v", got, want)
			}
			if cr.totalRead != totalLen-start {
				t.Errorf("suffix+watermark totalRead=%d, want %d", cr.totalRead, totalLen-start)
			}
		})
	}
}
