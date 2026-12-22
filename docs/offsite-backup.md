# Off-site disaster recovery

`scripts/offsite-backup.py` wraps the existing coordinated backup command
with restic upload and repository verification. The Flopwire backup format
is unchanged. Each run adds one dated recovery point; restic deduplicates
repeated content. The script never runs `forget` or `prune`. Older snapshots retain
content that was later deleted or redacted on the server.

The job reads the full application state each time. Remote deduplication
reduces upload and stored bytes, not local disk requirements. Uploads from
devices continue while the application backup runs; physical purges wait for
its shared lock.

## Staging space

The `object_batch_bytes` config key selects how much the job stages.

| `object_batch_bytes` | Peak staging use | Restic snapshots per run |
| --- | --- | --- |
| Not set | Database dump, manifest and all referenced objects | 1 |
| Set | Database dump, manifest and one batch of objects | 1 per batch, plus 1 |

The example config sets 4294967296 (4 GiB). A batch stays within the bound,
counted in whole 4 KiB blocks. An object larger than the bound gets its own
batch, so allow for the largest object when it exceeds the bound. Batches need
the `--object-batch-bytes` flag in the Flopwire binary that `flopwire_command`
runs, and restic 0.16.4 or later.

A batched run works as follows:

1. The backup command takes its Postgres snapshot, holds the shared purge lock
   until it exits, and writes the database dump.
2. It copies one batch of objects, syncs it, and verifies it from disk. It
   prints one JSON line and waits on its input.
3. The script uploads the batch as one restic snapshot, checks the result,
   deletes the batch files, and acknowledges the batch. Steps 2 and 3 repeat.
4. The backup command verifies the dump again and publishes `manifest.json`.
5. The script uploads the final snapshot: the dump, manifest, state, recovery
   paths, and `offsite-run.json`, which lists the run id and every part.
6. The script checks the repository and requires every part to be listed.
   Only then does `status.json` name the new recovery point.

If the script stops before the last batch is acknowledged, the closed input
makes the backup command abort without a manifest, also inside a container. A
stop after the final dump check can leave a complete local manifest. It is never
uploaded. Until the final upload finishes, no snapshot of the run carries the
`flopwire` tag. A stop after that, but before the repository check ends, can
leave a tagged snapshot that `status.json` does not name. `flopwire_command` must pass standard input
through and must not allocate a terminal. `docker compose run -T` does both.
`docker run` needs `-i`.

All snapshots of a run carry the tag `flopwire-run-<run id>`. Parts also carry
`flopwire-part-<number>`. Only the final snapshot carries `flopwire`. A failed
run can leave parts behind. They are not recovery points, and the next run
reuses their content.

## Redactions and purges during a backup

The backup command holds the shared purge lock until it exits. In a batched run
that includes every batch upload, but not the upload of the final snapshot.
During that time:

- Conversation deletions are accepted, and their physical purge waits.
- The deletion worker queues for the exclusive lock every second, even with no
  deletion to do. Postgres then refuses new shared requests, so a server message
  redaction fails with `archive changed during rewrite; retry`. Nothing is
  redacted, and a retry fails until the backup command exits.

To redact urgently during a batched run:

1. Run `systemctl stop flopwire-backup.service`.
2. Check that `status.json` has the status `failed` and the error
   `stopped by signal`, and that the staging directory holds no `snapshot`.
3. Run the redaction. If it reports the same error, run it again.
4. Run `systemctl start flopwire-backup.service`. The new run reuses the
   content that is already in the repository.

The script handles SIGTERM and SIGINT in a batched run. It interrupts restic,
closes the backup command's input, and waits for both. It writes the failed
status and removes its staging directory. Then it runs `restic unlock` for at
most 30 seconds, which removes stale repository locks only. Each wait has a
limit, and together they stay under three minutes. If the repository was not
reachable during the stop and a later run fails at `verify-remote`, run
`restic unlock`.

The `batches.conf` drop-in sets `KillMode=mixed`, so that only the script gets
the signal and can stop its children in this order. It also allows five minutes
for the stop.

Without `object_batch_bytes`, the script does not handle a stop: systemd
signals every process in the unit. It is not verified that this ends a backup
command in a container. After such a stop, check that the backup container is
gone before you rely on the purge lock being free. Then inspect and remove a
leftover `snapshot` directory.

## Retention and replicas

The job never removes snapshots. Do not run `restic forget` with a retention
policy on batched runs. With the default grouping by host and paths, a policy
such as `--keep-daily 7` keeps final snapshots and removes most of their parts.
Those recovery points cannot be restored. `--group-by tags` keeps every batched
run whole, but only because each snapshot is then its own group: it never
removes an old run.

Remove old runs one at a time:

1. List the run with `restic snapshots --tag flopwire-run-RUN_ID`. It shows
   every part and one snapshot tagged `flopwire`.
2. Remove all of them in one command:
   `restic forget --prune SNAPSHOT_ID SNAPSHOT_ID ...`.
3. Restore a remaining recovery point as in the [recovery drill](#recovery-drill).

`restic copy` gives each snapshot a new id. Copy all snapshots of a run.
`--restore` finds the parts through the original ids that restic records. Pass
it the id that the replica lists for the final snapshot, not the id in
`status.json`.

## Provision

Use a private bucket in a separate account/provider from the server, with
no automatic expiration of current repository objects. Backblaze B2 through
its S3-compatible endpoint works with restic. Scope credentials to the backup
bucket. Restic needs to create and remove its repository locks; a bucket-wide
Object Lock rule can prevent normal operation. This job retains snapshots
but does not provide protection against a compromised credential deleting
them. Configure provider immutability separately if that protection is needed.

Install Python 3, restic, and the production Flopwire binary or Compose image.
Keep the deployed Flopwire version available for recovery. Save the restic
password, bucket details, and independent recovery credentials in your password
manager. Losing the password makes the repository unrecoverable.

1. Mount encrypted storage at `/mnt/flopwire-backup` and set its directory mode
   to `0700`. Verify the encryption and reboot mount behavior. The
   `encrypted_staging` setting acknowledges encryption; it does not create it.
2. Install the script at `/opt/flopwire-backup/offsite-backup.py` and copy
   `deploy/systemd/flopwire-backup.config.example.json` to
   `/etc/flopwire-backup/config.json`. Adjust the Compose project directory,
   staging mount, and command arguments to the actual deployment. Use only
   trusted, administrator-owned configuration.
3. Add `recovery_paths` to the JSON config: an array of absolute host paths for
   deployment configuration, required secrets, and the TLS certificate/key
   devices pin. Restic includes these alongside the coordinated snapshot.
   Do not include live Postgres or object-store data directories. Keep recovery
   passwords independently available rather than only inside their own backup.
4. Create `/etc/flopwire-backup/restic.env` with mode `0600`:

   ```sh
   RESTIC_REPOSITORY=s3:https://s3.REGION.backblazeb2.com/BUCKET/flopwire
   AWS_ACCESS_KEY_ID=BUCKET_SCOPED_KEY_ID
   AWS_SECRET_ACCESS_KEY=BUCKET_SCOPED_APPLICATION_KEY
   RESTIC_PASSWORD_FILE=/etc/flopwire-backup/repository-password
   ```

   Write the repository password to the named file with mode `0600`. Load
   these variables into the operator shell before running restic manually.
5. Run `restic init` once, then run the script with `--config` and perform
   the recovery drill below before enabling the timer.
6. Install `deploy/systemd/flopwire-backup.service` and
   `deploy/systemd/flopwire-backup.timer` in `/etc/systemd/system`. If the
   config sets `object_batch_bytes`, as the example does, also install
   `deploy/systemd/flopwire-backup.service.d/batches.conf` in
   `/etc/systemd/system/flopwire-backup.service.d`. Do not install it without
   that key. Then run:

   ```sh
   systemctl daemon-reload
   systemctl enable --now flopwire-backup.timer
   systemctl list-timers flopwire-backup.timer
   ```

The timer runs nightly at 04:00 UTC, with up to 15 minutes of jitter, and
catches up after downtime. The service requires the staging mount. Ensure the
mount is actually encrypted before enabling it; a directory alone does not
establish that fact.

## Optional temporary encrypted staging on Linux

`deploy/systemd/prepare-backup-staging.sh` and
`flopwire-backup-staging.service` create encrypted scratch space with a fresh
random key each boot. The key stays in the kernel and is never saved. Closing
the mapping discards access to its contents. Only use this filesystem for
replaceable staging; completed backups live in the remote restic repository.

Install the script in `/opt/flopwire-backup/` and the unit in
`/etc/systemd/system/`. It requires cryptsetup, util-linux and e2fsprogs. The
script reserves a 32 GiB image at `/var/lib/flopwire-backup/staging.img` and
requires another 8 GiB to remain free for the server. Adjust that reserve with
`FLOPWIRE_BACKUP_MIN_FREE_BYTES`. It refuses insufficient space before allocating
and removes a partial image if allocation fails. Size the image from the peak
in [Staging space](#staging-space), with room for growth. To use 64 GiB,
add a `flopwire-backup-staging.service.d/size.conf` drop-in:

```ini
[Service]
Environment=FLOPWIRE_BACKUP_STAGING_BYTES=68719476736
```

Set this before creating the image. Changing it does not resize an existing
image: stop the staging service, confirm it contains only disposable staging,
remove the managed image, and restart the service. A separate backing disk
can be selected with `FLOPWIRE_BACKUP_STATE_DIR`; add `RequiresMountsFor` for
that disk to the staging unit. Keep the backup job's persistent `state_dir`
outside disposable staging.

The script refuses an existing image without its ownership marker and refuses
an interrupted, unmounted mapping until inspected.

Set `state_dir` to `/var/lib/flopwire-backup` in the backup JSON config. Add a
`flopwire-backup.service.d/staging.conf` drop-in:

```ini
[Unit]
Requires=flopwire-backup-staging.service
After=flopwire-backup-staging.service
```

Run `systemctl daemon-reload`, start `flopwire-backup-staging.service`, and
verify that `/mnt/flopwire-backup` is mounted from
`/dev/mapper/flopwire-backup-staging` before starting the backup. The timer
starts the required staging service after reboot. The production server does
not depend on this staging mount.

## Monitor

The job writes private `status.json` in `state_dir`, which defaults to the
staging directory. For temporary encrypted staging, set `state_dir` to a
separate persistent directory with mode `0700`; its status and process lock
then survive replacement of the staging filesystem. `last_success`
and `snapshot_id` change only after every upload succeeds, restic checks
repository metadata, and every new snapshot can be listed. For a batched run,
`snapshot_id` is the final snapshot, and `run_id` and `part_snapshot_ids` name
the rest. A failed attempt preserves the
previous successful recovery point. Exit code 3 from restic, which indicates
an incomplete backup, is a failure.

Connect the following command to your existing monitoring system with an alert
on nonzero exit or missing host heartbeat:

```sh
python3 /opt/flopwire-backup/offsite-backup.py \
  --config /etc/flopwire-backup/config.json --check-age-hours 36
```

Installing the timer does not configure external alerts. The console's
`backup.complete` audit event records the local application backup only; it
does not establish off-site success. Inspect failures with
`systemctl status flopwire-backup.service`. The job reports the failed phase
and exit code without printing child output that may include credentials or
transcript paths. Reproduce that phase in a private operator terminal for
more detail.

A process lock prevents overlapping runs. Normal failures clean the temporary
snapshot. After a power loss or forced termination, the job refuses a leftover
`snapshot` directory. Confirm no job is running, inspect it, and remove that
local staging directory before retrying. Remote snapshots are unaffected.

## Recovery drill

Run this before relying on the backup and periodically afterward. Use a
separate encrypted recovery directory and empty, isolated Postgres and object
storage targets. Never run the drill against production targets.

```sh
restic check --read-data
restic snapshots --tag flopwire
install -d -m 0700 /mnt/encrypted-recovery/run
python3 offsite-backup.py --restore SNAPSHOT_ID --target /mnt/encrypted-recovery/run
```

The `flopwire` tag lists recovery points only. `--restore` accepts a batched or
a single-snapshot recovery point. For a batched run it reads
`offsite-run.json`, requires exactly the listed parts, restores them into the
one target, restores the final snapshot last, and compares the object files
with the manifest. It fails when a part is missing, duplicated or belongs to another run.
A successful `--restore` prints `restored-unverified`: names and sizes match,
but the recovery is unproven until `flopwire backup-verify` passes.
The target must be empty and private. After a failure, empty it and start
again. The command needs the restic variables and no config file; pass
`--config` to use its `restic_command`. A plain `restic restore` is enough for a
single-snapshot recovery point, but restores a batched run without its objects.

The application backup is restored at `/mnt/encrypted-recovery/run/snapshot`.
Additional absolute recovery paths are reconstructed below the recovery
target. Use the matching Flopwire release:

```sh
flopwire backup-verify --input RESTORED_SNAPSHOT_DIRECTORY
flopwire restore --input RESTORED_SNAPSHOT_DIRECTORY
```

Set `DATABASE_URL` and the `S3_*` variables to the empty recovery targets
before `restore`. Restore configuration and TLS files to the replacement host,
start the server in isolation, and run a known provenance search. Check the
restored users, devices, and object inventory. Record which snapshot and
release passed. A successful restic upload or metadata check alone does not
prove application recovery.

## Synthetic validation

`make test` runs failure-path tests for the operator script. With isolated
Postgres/S3 test variables configured and restic, Python, `pg_dump`, and
`pg_restore` available, run:

```sh
FLOPWIRE_TEST_RESTIC=1 go test -race ./internal/backup \
  -run TestBackupVerifyRestoreRoundTrip -count=1 -v
```

This runs the actual script twice without batches and twice with one object per
batch, in one repository. It checks that every recovery point and part remains
and that the batched run stores no object again. It then reads all repository
bytes, retrieves the first run of each mode after staging cleanup, and restores
their databases and objects into empty test targets. It also restores from a
`restic copy` replica, applies retention policies, removes one whole run, and
stops a run during an upload. Its repository is
local and its data is synthetic; this does not test B2 connectivity or the
production server's scheduler.
