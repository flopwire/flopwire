package backup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Exercise the operator script with real pg_dump, object storage and restic.
// It archives twice in each mode and downloads the first run of each. Those
// results then go through the existing application restore test. changeSource
// runs between two runs, so a first run is distinct from the second.
func offsiteRoundTrip(t *testing.T, databaseURL, bucket string, objects int, changeSource func()) (single, batched string) {
	t.Helper()
	for _, tool := range []string{"restic", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	stage := filepath.Join(work, "stage")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(work, "flopwire")
	build := exec.Command("go", "build", "-o", binary, "./cmd/flopwire")
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, output)
	}
	env := append(os.Environ(),
		"DATABASE_URL="+databaseURL,
		"S3_ENDPOINT="+os.Getenv("FLOPWIRE_TEST_S3_ENDPOINT"),
		"S3_ACCESS_KEY="+os.Getenv("FLOPWIRE_TEST_S3_ACCESS_KEY"),
		"S3_SECRET_KEY="+os.Getenv("FLOPWIRE_TEST_S3_SECRET_KEY"),
		"S3_SECURE=false", "S3_BUCKET="+bucket,
		"RESTIC_REPOSITORY="+filepath.Join(work, "repository"), "RESTIC_PASSWORD=synthetic-restic-test-password",
	)
	run := func(name string, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Env = env
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", name, err, output)
		}
		return output
	}
	run("restic", "init")
	script := filepath.Join(root, "scripts/offsite-backup.py")
	archive := func(batchBytes int) (id string) {
		t.Helper()
		config := map[string]any{"encrypted_staging": true, "staging_dir": stage, "flopwire_command": []string{binary}}
		wantParts := 0
		if batchBytes > 0 {
			config["object_batch_bytes"], wantParts = batchBytes, objects
		}
		raw, _ := json.Marshal(config)
		configPath := filepath.Join(work, "config.json")
		if err := os.WriteFile(configPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		run("python3", script, "--config", configPath)
		raw, err := os.ReadFile(filepath.Join(stage, "status.json"))
		if err != nil {
			t.Fatal(err)
		}
		var status struct {
			Status string   `json:"status"`
			ID     string   `json:"snapshot_id"`
			Parts  []string `json:"part_snapshot_ids"`
		}
		if err := json.Unmarshal(raw, &status); err != nil || status.Status != "complete" || len(status.Parts) != wantParts {
			t.Fatalf("status %s: %v", raw, err)
		}
		if _, err := os.Stat(filepath.Join(stage, "snapshot")); !os.IsNotExist(err) {
			t.Fatal("staging backup remains after upload")
		}
		return status.ID
	}
	dataBlobs := func() int { return strings.Count("\n"+string(run("restic", "list", "blobs")), "\ndata ") }

	singleID := archive(0)
	archive(0)
	before := dataBlobs()
	batchedID := archive(1) // one object per part
	// The dump, manifest, state and run record are new. Objects are not.
	if added := dataBlobs() - before; added != 4 {
		t.Fatalf("batched run added %d data blobs, want 4 and no object", added)
	}
	changeSource()
	archive(1)

	count := func(args ...string) int {
		t.Helper()
		var snapshots []map[string]any
		if err := json.Unmarshal(run("restic", append([]string{"snapshots", "--json"}, args...)...), &snapshots); err != nil {
			t.Fatal(err)
		}
		return len(snapshots)
	}
	if got := count("--tag", "flopwire"); got != 4 {
		t.Fatalf("recovery points=%d, want 4", got)
	}
	if got := count(); got != 4+2*objects {
		t.Fatalf("snapshots=%d, want 4 recovery points and %d parts", got, 2*objects)
	}
	run("restic", "check", "--read-data")
	// Recover the older runs after later ones, without the staging files.
	fetch := func(name string, download func(target string)) string {
		t.Helper()
		target := filepath.Join(work, name)
		if err := os.Mkdir(target, 0700); err != nil {
			t.Fatal(err)
		}
		download(target)
		recovered := filepath.Join(target, "snapshot")
		run(binary, "backup-verify", "--input", recovered)
		return recovered
	}
	single = fetch("single", func(target string) { run("restic", "restore", singleID, "--target", target, "--verify") })
	batched = fetch("batched", func(target string) { run("python3", script, "--restore", batchedID, "--target", target) })

	repository := filepath.Join(work, "repository")
	inRepository := func(path string, extra ...string) func(wantFailure string, name string, args ...string) []byte {
		return func(wantFailure, name string, args ...string) []byte {
			t.Helper()
			cmd := exec.Command(name, args...)
			cmd.Env = append(slices.Clone(env), append([]string{"RESTIC_REPOSITORY=" + path}, extra...)...)
			output, err := cmd.CombinedOutput()
			if (err != nil) != (wantFailure != "") || !strings.Contains(string(output), wantFailure) {
				t.Fatalf("%s: err=%v, want failure %q: %s", name, err, wantFailure, output)
			}
			return output
		}
	}
	type snapshot struct {
		ID       string   `json:"id"`
		Original string   `json:"original"`
		Tags     []string `json:"tags"`
	}
	list := func(raw []byte) (snapshots []snapshot) {
		t.Helper()
		if err := json.Unmarshal(raw, &snapshots); err != nil {
			t.Fatal(err)
		}
		return snapshots
	}

	// A replica made by restic copy has new snapshot ids and restores.
	replicaPath := filepath.Join(work, "replica")
	replica := inRepository(replicaPath)
	replica("", "restic", "init")
	inRepository(replicaPath, "RESTIC_FROM_REPOSITORY="+repository, "RESTIC_FROM_PASSWORD=synthetic-restic-test-password")("", "restic", "copy")
	replicaID := ""
	for _, s := range list(replica("", "restic", "snapshots", "--json")) {
		if s.Original == batchedID {
			replicaID = s.ID
		}
	}
	if replicaID == "" || replicaID == batchedID {
		t.Fatalf("replica id=%q", replicaID)
	}
	fetch("from-replica", func(target string) {
		replica("", "python3", script, "--restore", replicaID, "--target", target)
	})

	forget := func(name string, args ...string) (func(string, string, ...string) []byte, []snapshot) {
		t.Helper()
		path := filepath.Join(work, name)
		if err := os.CopyFS(path, os.DirFS(repository)); err != nil {
			t.Fatal(err)
		}
		in := inRepository(path)
		in("", "restic", append([]string{"forget", "--prune"}, args...)...)
		return in, list(in("", "restic", "snapshots", "--json"))
	}
	var runTag, otherFinal string
	var runIDs []string
	all := list(run("restic", "snapshots", "--json"))
	for _, s := range all {
		if s.ID == batchedID {
			runTag = s.Tags[slices.IndexFunc(s.Tags, func(tag string) bool { return strings.HasPrefix(tag, "flopwire-run-") })]
		}
	}
	for _, s := range all {
		if slices.Contains(s.Tags, runTag) {
			runIDs = append(runIDs, s.ID)
		} else if slices.Contains(s.Tags, "flopwire") && len(s.Tags) == 2 {
			otherFinal = s.ID
		}
	}

	// Default grouping keeps a final snapshot and drops its parts.
	pruned, left := forget("default-grouping", "--keep-last", "1")
	if !slices.ContainsFunc(left, func(s snapshot) bool { return s.ID == otherFinal }) {
		t.Fatalf("final snapshot is gone, so the test proves nothing: %+v", left)
	}
	refused := filepath.Join(work, "refused")
	if err := os.Mkdir(refused, 0700); err != nil {
		t.Fatal(err)
	}
	pruned("snapshots are missing", "python3", script, "--restore", otherFinal, "--target", refused)
	if entries, err := os.ReadDir(refused); err != nil || len(entries) != 0 {
		t.Fatalf("refused restore wrote files: %v %v", entries, err)
	}

	// Tag grouping keeps every batched run whole, because each snapshot is its
	// own group. Only the older of the two single-snapshot backups goes.
	if _, left := forget("tag-grouping", "--keep-last", "1", "--group-by", "tags"); len(left) != len(all)-1 {
		t.Fatalf("tag grouping left %d of %d snapshots", len(left), len(all))
	}

	// Removing every id of one run leaves the other run restorable.
	removed, left := forget("one-run-removed", runIDs...)
	if len(runIDs) != objects+1 || len(left) != len(all)-len(runIDs) {
		t.Fatalf("removed %d ids, %d of %d snapshots left", len(runIDs), len(left), len(all))
	}
	removed("", "restic", "check", "--read-data")
	fetch("after-removal", func(target string) {
		removed("", "python3", script, "--restore", otherFinal, "--target", target)
	})

	stopDuringUpload(t, script, stage, binary, databaseURL, env)
	return single, batched
}

// stopDuringUpload stops the script as the service manager does. The purge
// lock must be free and the staging clean, so redactions and the next run work.
func stopDuringUpload(t *testing.T, script, stage, binary, databaseURL string, env []string) {
	t.Helper()
	work := t.TempDir()
	marker, configPath := filepath.Join(work, "uploading"), filepath.Join(work, "config.json")
	raw, _ := json.Marshal(map[string]any{"encrypted_staging": true, "staging_dir": stage, "flopwire_command": []string{binary},
		"object_batch_bytes": 1, "restic_command": []string{"sh", "-c", `[ "$1" = backup ] || exec restic "$@"; touch "$0"; exec sleep 120`, marker}})
	if err := os.WriteFile(configPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(t.Context())
	purgeLockFree := func() (free bool) {
		t.Helper()
		if err := conn.QueryRow(t.Context(), `SELECT pg_try_advisory_lock($1)`, purgeLockID).Scan(&free); err != nil {
			t.Fatal(err)
		}
		return free
	}
	cmd := exec.Command("python3", script, "--config", configPath)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("upload did not start")
		}
	}
	if purgeLockFree() {
		t.Error("purge lock is free during an upload")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Error("stopped run reported success")
	}
	if !purgeLockFree() {
		t.Error("stopped run left the purge lock held")
	}
	status, err := os.ReadFile(filepath.Join(stage, "status.json"))
	if err != nil || !strings.Contains(string(status), `"stopped by signal"`) || !strings.Contains(string(status), `"failed"`) {
		t.Errorf("status %s: %v", status, err)
	}
	if _, err := os.Stat(filepath.Join(stage, "snapshot")); !os.IsNotExist(err) {
		t.Error("stopped run left its staging directory")
	}
}
