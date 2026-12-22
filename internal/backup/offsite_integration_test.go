package backup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
	return single, batched
}
