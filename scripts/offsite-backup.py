#!/usr/bin/env python3
"""Archive a verified Flopwire backup in an initialized restic repository, or fetch one back."""
import argparse
import contextlib
import datetime
import fcntl
import json
import os
from pathlib import Path
import re
import shutil
import signal
import stat
import subprocess
import sys
import uuid

RUN_TAG = 'flopwire-run-'
PART_TAG = 'flopwire-part-'
RUN_FILE = 'offsite-run.json'
CHILD_EXIT_SECONDS = 600
# A stop takes at most INTERRUPT + 3 * CHILD_STOP + UNLOCK seconds plus file removal.
# Keep that well inside TimeoutStopSec in flopwire-backup.service.d/batches.conf.
INTERRUPT_SECONDS = 45
CHILD_STOP_SECONDS = 20
UNLOCK_SECONDS = 30


def now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


class Stopped(Exception):
    """The operator or the service manager asked this run to stop."""


@contextlib.contextmanager
def stoppable():
    """Turn the first SIGTERM or SIGINT into Stopped, so a stopped batched run cleans up like a failed one."""
    def stop(*_):
        for number in previous:
            signal.signal(number, lambda *_: None)
        raise Stopped('stopped by signal')
    previous = {number: signal.getsignal(number) for number in (signal.SIGTERM, signal.SIGINT)}
    try:
        for number in previous:
            signal.signal(number, stop)
        yield
    finally:
        for number in previous:
            signal.signal(number, lambda *_: None)


def run(command, phase, *, cwd=None, capture=False, timeout=None):
    with subprocess.Popen(command, cwd=cwd, stdout=subprocess.PIPE if capture else subprocess.DEVNULL,
                          stderr=subprocess.DEVNULL, text=True) as child:
        try:
            output, _ = child.communicate(timeout=timeout)
        except Stopped:
            # restic 0.16.4 removes its repository lock on SIGINT only.
            child.send_signal(signal.SIGINT)
            try:
                child.wait(timeout=INTERRUPT_SECONDS)
            except subprocess.TimeoutExpired:
                child.kill()
            raise
        except BaseException:
            child.kill()  # As subprocess.run does. Leaving the block reaps the child.
            raise
    if child.returncode:
        # Child errors can contain database URLs or object names. Keep the journal private-data free.
        raise RuntimeError(f"{phase} failed (exit {child.returncode})")
    return output


def write_status(path, state):
    temporary = path.with_suffix('.tmp')
    with temporary.open('w') as out:
        json.dump(state, out, indent=2)
        out.write('\n')
        out.flush()
        os.fsync(out.fileno())
    os.replace(temporary, path)


def argv(config, key, default=None):
    value = config.get(key, default)
    if not isinstance(value, list) or not value or not all(isinstance(v, str) for v in value):
        raise ValueError(f'{key} must be a nonempty argv array')
    return value


def upload(restic, config, tags, paths, cwd):
    """Store paths as one restic snapshot and return its summary."""
    command = restic + ['backup', '--json', '--quiet', '--force', '--host', config.get('host', 'flopwire-server')]
    for tag in tags:
        command += ['--tag', tag]
    output = run(command + ['--'] + paths, 'upload', cwd=cwd, capture=True)
    lines = [json.loads(line) for line in output.splitlines() if line.strip()]
    summaries = [v for v in lines if v.get('message_type') == 'summary' and v.get('snapshot_id')]
    if len(summaries) != 1:
        raise RuntimeError('upload did not return exactly one completed snapshot')
    return summaries[0]


def full_id(summary):
    if not re.fullmatch('[0-9a-f]{64}', summary['snapshot_id']):
        raise RuntimeError('upload did not return a full snapshot id: restic 0.16.4 or later is required')
    return summary['snapshot_id']


@contextlib.contextmanager
def private_paths(message):
    """Replace file errors, whose text names object paths, with a fixed message."""
    try:
        yield
    except OSError:
        raise RuntimeError(message) from None


def object_files(objects):
    """List every regular file below objects as (path, size)."""
    def fail(error):
        raise error
    files = []
    with private_paths('object staging could not be read'):
        for directory, names, leaves in os.walk(objects, onerror=fail):
            for name in names + leaves:
                path = Path(directory, name)
                info = path.lstat()
                if stat.S_ISREG(info.st_mode):
                    files.append((path, info.st_size))
                elif not stat.S_ISDIR(info.st_mode):
                    raise RuntimeError('object staging holds something other than files and directories')
    return files


def remove_files(files):
    with private_paths('uploaded batch could not be removed from staging'):
        for path, _ in files:
            path.unlink()


def stop_child(child):
    """End and reap the backup command. Closing its input makes it abort on its own,
    also inside a container that outlives its client; signals are the fallback."""
    with contextlib.suppress(OSError):
        child.stdin.close()
    try:
        for signal_child in (None, child.terminate, child.kill):
            if signal_child:
                signal_child()
            with contextlib.suppress(subprocess.TimeoutExpired):
                child.wait(timeout=CHILD_STOP_SECONDS)
                return
        child.wait()
    finally:
        child.stdout.close()


def read_message(child):
    """Read one JSON line, or None when the child closed its output."""
    line = child.stdout.readline(65536)
    if not line:
        return None
    try:
        message = json.loads(line)
    except ValueError:
        message = None
    if not isinstance(message, dict):
        raise RuntimeError('backup command broke the batch protocol')
    return message


def upload_batches(command, restic, config, run_id, root, state):
    """Run the batched backup command and store each batch as one part."""
    objects = root / 'snapshot' / 'objects'
    parts = []
    # stderr is discarded, not piped: nothing here would drain it during an upload.
    child = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
    try:
        while True:
            state['phase'] = 'backup'
            message = read_message(child)
            if message is None or message.get('status') == 'complete':
                break
            number, count, size = (message.get(k) for k in ('batch', 'objects', 'bytes'))
            if number != len(parts) + 1:
                raise RuntimeError('backup command broke the batch protocol')
            files = object_files(objects)
            if len(files) != count or sum(length for _, length in files) != size:
                raise RuntimeError('staged batch does not match its description')
            state['phase'] = 'upload'
            summary = upload(restic, config, [RUN_TAG + run_id, f'{PART_TAG}{number:04d}'], ['snapshot/objects'], root)
            if summary.get('total_files_processed') != count or summary.get('total_bytes_processed') != size:
                raise RuntimeError('uploaded part does not hold every byte of its batch')
            parts.append({'part': number, 'snapshot_id': full_id(summary), 'objects': count, 'bytes': size})
            remove_files(files)
            state['phase'] = 'backup'
            # A dead child surfaces as end of output, with its exit code, on the next read.
            with contextlib.suppress(BrokenPipeError):
                child.stdin.write(f'ok {number}\n')
                child.stdin.flush()
        with contextlib.suppress(BrokenPipeError):
            child.stdin.close()
        try:
            code = child.wait(timeout=CHILD_EXIT_SECONDS)
        except subprocess.TimeoutExpired:
            raise RuntimeError('backup command did not exit') from None
        if code:
            raise RuntimeError(f'backup failed (exit {code})')
        if message is None or message.get('batches') != len(parts) or message.get('objects') != sum(p['objects'] for p in parts) \
                or message.get('bytes') != sum(p['bytes'] for p in parts):
            raise RuntimeError('backup command ended without completing every batch')
        if object_files(objects):
            raise RuntimeError('object files remain after the last batch')
    finally:
        stop_child(child)
    return parts


def list_run(restic, run_id):
    return json.loads(run(restic + ['snapshots', '--json', '--tag', RUN_TAG + run_id], 'verify-snapshot', capture=True)) or []


def check_run(snapshots, run_id, final_id, parts):
    """Require exactly the recorded parts and the final snapshot. Return the part ids in this repository.

    restic copy and restic tag give a snapshot a new id and record its first id as original."""
    if [p['part'] for p in parts] != list(range(1, len(parts) + 1)) or len({p['snapshot_id'] for p in parts}) != len(parts):
        raise RuntimeError('backup run record is inconsistent')
    found = {s['id']: s for s in snapshots}
    wanted = [(p['snapshot_id'], f"{PART_TAG}{p['part']:04d}") for p in parts] + [(final_id, 'flopwire')]
    matches = [[i for i, s in found.items() if recorded in (i, s.get('original'))] for recorded, _ in wanted]
    missing = sum(not m for m in matches)
    if missing:
        raise RuntimeError(f'backup run is incomplete: {missing} of {len(wanted)} snapshots are missing')
    if any(len(m) > 1 for m in matches):
        raise RuntimeError('backup run is ambiguous: the repository holds a snapshot and its copy')
    ids = [m[0] for m in matches]
    if len(set(ids)) != len(ids) or set(ids) != found.keys():
        raise RuntimeError('backup run holds snapshots that do not belong to it')
    for snapshot_id, (_, role) in zip(ids, wanted):
        # Tags that an operator added do not matter.
        tags = {t for t in found[snapshot_id].get('tags') or [] if t == 'flopwire' or t.startswith((RUN_TAG, PART_TAG))}
        if tags != {RUN_TAG + run_id, role}:
            raise RuntimeError('backup run holds snapshots that do not belong to it')
    return ids[:-1]


def archive_batches(command, restic, config, recovery, mapped, root, state):
    """Archive one run as several object parts plus one final snapshot that marks it complete."""
    run_id = uuid.uuid4().hex
    parts = upload_batches(command + ['backup', '--encrypted-destination', '--object-workers', str(config.get('object_workers', 4)),
                                      '--object-batch-bytes', str(config['object_batch_bytes']), '--output', str(mapped / 'snapshot')],
                           restic, config, run_id, root, state)
    write_status(root / 'snapshot' / RUN_FILE, {'version': 1, 'run_id': run_id, 'parts': parts})
    state['phase'] = 'upload'
    final_id = full_id(upload(restic, config, ['flopwire', RUN_TAG + run_id], ['snapshot'] + recovery, root))
    state['phase'] = 'verify-remote'
    run(restic + ['check'], 'verify-remote')
    check_run(list_run(restic, run_id), run_id, final_id, parts)
    return {'snapshot_id': final_id, 'run_id': run_id, 'part_snapshot_ids': [p['snapshot_id'] for p in parts]}


def archive_single(command, restic, config, recovery, mapped, root, state):
    """Archive one run as one restic snapshot."""
    run(command + ['backup', '--encrypted-destination', '--object-workers',
                   str(config.get('object_workers', 4)), '--output', str(mapped / 'snapshot')], 'backup')
    state['phase'] = 'verify-local'
    run(command + ['backup-verify', '--input', str(mapped / 'snapshot')], 'verify-local')
    state['phase'] = 'upload'
    uploaded = upload(restic, config, ['flopwire'], ['snapshot'] + recovery, root)['snapshot_id']
    state['phase'] = 'verify-remote'
    # Check repository metadata before declaring off-site success. Full byte reads and
    # application restores belong to the periodic recovery drill, not each nightly run.
    run(restic + ['check'], 'verify-remote')
    snapshots = json.loads(run(restic + ['snapshots', '--json', uploaded], 'verify-snapshot', capture=True))
    if len(snapshots) != 1 or not snapshots[0]['id'].startswith(uploaded):
        raise RuntimeError('uploaded snapshot was not found in repository')
    return {'snapshot_id': snapshots[0]['id']}


def archive(config):
    if config.get('encrypted_staging') is not True:
        raise ValueError('encrypted_staging must acknowledge an actually encrypted staging filesystem')
    root = Path(config['staging_dir'])
    if not root.is_absolute() or root.is_symlink() or not root.is_dir():
        raise ValueError('staging_dir must be an existing absolute directory, not a symlink')
    if root.stat().st_mode & 0o077:
        raise ValueError('staging_dir must be private (mode 0700)')
    state_root = Path(config.get('state_dir', str(root)))
    if not state_root.is_absolute() or state_root.is_symlink() or not state_root.is_dir() or state_root.stat().st_mode & 0o077:
        raise ValueError('state_dir must be an existing private absolute directory, not a symlink')
    command = argv(config, 'flopwire_command')
    restic = argv(config, 'restic_command', ['restic'])
    batch_bytes = config.get('object_batch_bytes')
    if 'object_batch_bytes' in config and (type(batch_bytes) is not int or batch_bytes <= 0):
        raise ValueError('object_batch_bytes must be a positive integer')
    recovery = config.get('recovery_paths', [])
    if not isinstance(recovery, list) or not all(isinstance(v, str) and Path(v).is_absolute() and Path(v).exists() for v in recovery):
        raise ValueError('recovery_paths must list existing absolute files or directories')
    mapped = Path(config.get('command_staging_dir', str(root)))
    if not mapped.is_absolute():
        raise ValueError('command_staging_dir must be absolute')
    # Hold one lock through creation, upload, verification and cleanup.
    with (state_root / 'job.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        snapshot = root / 'snapshot'
        if snapshot.exists() or snapshot.is_symlink():
            raise RuntimeError('stale snapshot directory: inspect and remove it before retrying')
        status_path = state_root / 'status.json'
        state = json.loads(status_path.read_text()) if status_path.exists() else {}
        state.update(status='running', started_at=now(), phase='backup')
        write_status(status_path, state)
        stopped = False
        try:
            if batch_bytes is None:
                # No signal handling: a containerized backup command can outlive its client
                # and keep writing, so a stopped run must leave its directory for inspection.
                recovery_point = archive_single(command, restic, config, recovery, mapped, root, state)
            else:
                with stoppable():
                    recovery_point = archive_batches(command, restic, config, recovery, mapped, root, state)
            for key in ('run_id', 'part_snapshot_ids'):
                state.pop(key, None)
            state.update(recovery_point, status='complete', phase='complete', last_success=now())
            state.pop('error', None)
        except Exception as error:
            stopped = isinstance(error, Stopped)
            state.update(status='failed', error=str(error))
            raise
        finally:
            state['finished_at'] = now()
            write_status(status_path, state)
            # This run alone created snapshot after the lock and absence check. Never prune
            # the repository, and never remove a leftover directory from another run.
            if snapshot.is_dir() and not snapshot.is_symlink():
                shutil.rmtree(snapshot)
            if stopped:
                # A restic stopped as it starts can leave its lock, which fails every later
                # check. unlock removes only stale locks. It comes last because the
                # repository may be unreachable.
                with contextlib.suppress(Exception):
                    run(restic + ['unlock'], 'unlock', timeout=UNLOCK_SECONDS)
        print(json.dumps({'status': 'complete', 'snapshot_id': state['snapshot_id']}))


def restore(config, snapshot_id, target):
    """Rebuild one backup, from one or several restic snapshots, below target."""
    restic = argv(config, 'restic_command', ['restic'])
    target = Path(target)
    if not target.is_absolute() or target.is_symlink() or not target.is_dir() or target.stat().st_mode & 0o077 or any(target.iterdir()):
        raise ValueError('restore target must be an existing, empty, private absolute directory')
    snapshots = json.loads(run(restic + ['snapshots', '--json', snapshot_id], 'find-snapshot', capture=True)) or []
    if len(snapshots) != 1:
        raise RuntimeError('snapshot was not found in repository')
    final_id, tags = snapshots[0]['id'], snapshots[0].get('tags') or []
    if 'flopwire' not in tags:
        raise RuntimeError('snapshot is not a complete backup: choose one tagged flopwire')
    run_ids = [tag[len(RUN_TAG):] for tag in tags if tag.startswith(RUN_TAG)]
    parts = []
    if run_ids:
        record = json.loads(run(restic + ['dump', final_id, f'/snapshot/{RUN_FILE}'], 'read-run-record', capture=True))
        if record.get('version') != 1 or run_ids != [record.get('run_id')]:
            raise RuntimeError('backup run record does not match its snapshot')
        parts = check_run(list_run(restic, run_ids[0]), run_ids[0], final_id, record['parts'])
    # The final snapshot holds manifest.json. Restoring it last keeps an interrupted restore invalid.
    for part in parts + [final_id]:
        run(restic + ['restore', part, '--target', str(target), '--verify'], 'restore')
    objects = target / 'snapshot' / 'objects'
    manifest = json.loads((target / 'snapshot' / 'manifest.json').read_text())
    if {str(path.relative_to(objects)): size for path, size in object_files(objects)} != {e['key']: e['size'] for e in manifest['objects'] or []}:
        raise RuntimeError('restored objects do not match the manifest')
    # Names and sizes match. Only backup-verify checks the content of every object and the dump.
    print(json.dumps({'status': 'restored-unverified', 'snapshot_id': final_id, 'parts': len(parts), 'input': str(target / 'snapshot'),
                      'next': 'this recovery is unproven until flopwire backup-verify --input passes on it'}))


def check_age(config, hours):
    if hours <= 0:
        raise ValueError('maximum backup age must be positive')
    state = json.loads((Path(config.get('state_dir', config['staging_dir'])) / 'status.json').read_text())
    last = datetime.datetime.fromisoformat(state['last_success'])
    age = (datetime.datetime.now(datetime.timezone.utc) - last).total_seconds() / 3600
    if age < 0 or age > hours or state['status'] == 'failed':
        raise RuntimeError('offsite backup is failed or stale')
    print(json.dumps({'status': 'healthy', 'age_hours': round(age, 2)}))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--config', help='JSON configuration; optional with --restore')
    action = parser.add_mutually_exclusive_group()
    action.add_argument('--check-age-hours', type=float, help='check last off-site success without creating a backup')
    action.add_argument('--restore', metavar='SNAPSHOT_ID', help='rebuild this backup below --target without creating a backup')
    parser.add_argument('--target', help='existing empty private directory for --restore')
    args = parser.parse_args()
    if (args.restore is None) != (args.target is None):
        parser.error('--restore and --target go together')
    if args.config is None and args.restore is None:
        parser.error('--config is required')
    os.umask(0o077)
    try:
        config = json.loads(Path(args.config).read_text()) if args.config else {}
        if args.restore is not None:
            restore(config, args.restore, args.target)
        elif args.check_age_hours is not None:
            check_age(config, args.check_age_hours)
        else:
            archive(config)
    except Exception as error:
        print(f'offsite backup: {error}', file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())
