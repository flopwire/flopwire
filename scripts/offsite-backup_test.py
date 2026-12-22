#!/usr/bin/env python3
import contextlib
import fcntl
import importlib.util
import io
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('offsite', Path(__file__).with_name('offsite-backup.py'))
job = importlib.util.module_from_spec(spec)
spec.loader.exec_module(job)


class ArchiveTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.root.chmod(0o700)
        self.config = {'encrypted_staging': True, 'staging_dir': str(self.root),
                       'flopwire_command': ['flopwire'], 'restic_command': ['restic']}
        self.calls = []

    def fake(self, command, phase, **kwargs):
        self.calls.append((command, phase))
        if phase == 'backup':
            (self.root / 'snapshot').mkdir()
            (self.root / 'snapshot' / 'manifest.json').write_text('{}')
        if phase == 'upload':
            return '{"message_type":"summary","snapshot_id":"12345678"}\n'
        if phase == 'verify-snapshot':
            return '[{"id":"12345678abcdef"}]'
        return ''

    def execute(self, fake=None):
        with patch.object(job, 'run', side_effect=fake or self.fake), contextlib.redirect_stdout(io.StringIO()):
            job.archive(self.config)

    def test_complete_requires_remote_verification_and_never_prunes(self):
        self.execute()
        state = json.loads((self.root / 'status.json').read_text())
        self.assertEqual(state['status'], 'complete')
        self.assertEqual(state['snapshot_id'], '12345678abcdef')
        self.assertEqual([p for _, p in self.calls], ['backup', 'verify-local', 'upload', 'verify-remote', 'verify-snapshot'])
        self.assertFalse((self.root / 'snapshot').exists())
        self.assertFalse(any('forget' in c or 'prune' in c for c, _ in self.calls))

    def test_failure_preserves_previous_success_and_cleans_staging(self):
        for failed_phase in ['backup', 'verify-local', 'upload', 'verify-remote', 'verify-snapshot']:
            with self.subTest(phase=failed_phase):
                (self.root / 'status.json').write_text('{"last_success":"previous","snapshot_id":"old"}')
                def fail(command, phase, **kwargs):
                    result = self.fake(command, phase, **kwargs)
                    if phase == failed_phase:
                        raise RuntimeError('synthetic failure')
                    return result
                with self.assertRaises(RuntimeError):
                    self.execute(fail)
                state = json.loads((self.root / 'status.json').read_text())
                self.assertEqual(state['status'], 'failed')
                self.assertEqual(state['last_success'], 'previous')
                self.assertEqual(state['snapshot_id'], 'old')
                self.assertFalse((self.root / 'snapshot').exists())

    def test_refuses_leftover_without_deleting_it(self):
        (self.root / 'snapshot').mkdir()
        (self.root / 'snapshot' / 'evidence').write_text('keep')
        with self.assertRaisesRegex(RuntimeError, 'stale'):
            self.execute()
        self.assertEqual((self.root / 'snapshot' / 'evidence').read_text(), 'keep')
        self.assertFalse(self.calls)

    def test_concurrent_run_cannot_remove_active_snapshot(self):
        with (self.root / 'job.lock').open('a') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            (self.root / 'snapshot').mkdir()
            with self.assertRaises(BlockingIOError):
                self.execute()
            self.assertTrue((self.root / 'snapshot').exists())
        self.assertFalse(self.calls)

    def test_rejects_unacknowledged_or_public_staging(self):
        self.config['encrypted_staging'] = False
        with self.assertRaises(ValueError):
            self.execute()
        self.config['encrypted_staging'] = True
        self.root.chmod(0o755)
        with self.assertRaises(ValueError):
            self.execute()
        self.assertFalse(self.calls)

    def test_incomplete_restic_snapshot_is_failure(self):
        with self.assertRaisesRegex(RuntimeError, 'exit 3'):
            job.run(['sh', '-c', 'echo "{}"; exit 3'], 'upload', capture=True)

    def test_age_check_rejects_stale_and_failed_backups(self):
        status = self.root / 'status.json'
        status.write_text(json.dumps({'status': 'complete', 'last_success': job.now()}))
        with contextlib.redirect_stdout(io.StringIO()):
            job.check_age(self.config, 36)
        for state in [
            {'status': 'complete', 'last_success': '2020-01-01T00:00:00+00:00'},
            {'status': 'failed', 'last_success': job.now()},
        ]:
            status.write_text(json.dumps(state))
            with self.assertRaises(RuntimeError):
                job.check_age(self.config, 36)

    def test_recovery_files_are_included_and_missing_files_fail(self):
        recovery = self.root / 'deployment.env'
        recovery.write_text('synthetic deployment settings')
        self.config['recovery_paths'] = [str(recovery)]
        self.execute()
        upload = next(command for command, phase in self.calls if phase == 'upload')
        self.assertEqual(upload[-3:], ['--', 'snapshot', str(recovery)])
        self.assertTrue(recovery.exists())
        recovery.unlink()
        with self.assertRaises(ValueError):
            self.execute()

    def test_state_survives_replacement_of_temporary_staging(self):
        state_dir = self.root / 'persistent'
        state_dir.mkdir(mode=0o700)
        self.config['state_dir'] = str(state_dir)
        self.execute()
        self.assertTrue((state_dir / 'status.json').exists())
        self.assertFalse((self.root / 'status.json').exists())
        self.config['staging_dir'] = str(self.root / 'unmounted')
        with contextlib.redirect_stdout(io.StringIO()):
            job.check_age(self.config, 36)

    def test_missing_snapshot_id_is_failure(self):
        def fake(command, phase, **kwargs):
            return '{}' if phase == 'upload' else self.fake(command, phase, **kwargs)
        with self.assertRaisesRegex(RuntimeError, 'exactly one'):
            self.execute(fake)
        self.assertEqual(json.loads((self.root / 'status.json').read_text())['status'], 'failed')


# Stands in for `flopwire backup --object-batch-bytes` with one 4-byte object per batch.
FAKE_FLOPWIRE = """
import json, os, signal, sys, time
from pathlib import Path
base, mode, count = Path(sys.argv[1]), sys.argv[2], int(sys.argv[3])
(base / 'pid').write_text(str(os.getpid()))
(base / 'argv').write_text(json.dumps(sys.argv[4:]))
output = Path(sys.argv[sys.argv.index('--output') + 1])
(output / 'objects').mkdir(parents=True)
(output / 'postgres.dump').write_text('dump')
sys.stderr.write('private transcript path' * 20000)
if mode == 'wedged':
    signal.signal(signal.SIGTERM, signal.SIG_IGN)
objects = []
for number in range(1, count + 1):
    key = f'chunks/a{number}/object'
    path = output / 'objects' / key
    path.parent.mkdir(parents=True)
    path.write_text(f'{number:04d}')
    objects.append({'key': key, 'size': 4})
    if mode == 'symlink':
        path.with_name('link').symlink_to(path)
    print(json.dumps({'batch': number, 'objects': 2 if mode == 'miscount' else 1, 'bytes': 4}), flush=True)
    if mode == 'garbage':
        print('private transcript path', flush=True)
    if mode == 'dies' and number == 2:
        os._exit(7)
    line = sys.stdin.readline()
    if mode == 'wedged' and not line:
        time.sleep(60)
    if line != f'ok {number}\\n':
        (base / 'aborted').write_text(line)
        sys.exit(1)
    if path.exists():
        sys.exit(9)
if mode == 'quits':
    sys.exit(0)
(output / 'state.json').write_text('{}')
(output / 'manifest.json').write_text(json.dumps({'objects': objects or None}))
print(json.dumps({'status': 'complete', 'batches': count, 'objects': count, 'bytes': 4 * count}), flush=True)
if mode == 'late-failure':
    sys.exit(5)
"""

# Stands in for restic: a directory per snapshot, and the staged object bytes seen by each upload.
FAKE_RESTIC = """
import hashlib, json, os, shutil, signal, sys, time
from pathlib import Path
base, command, args = Path(sys.argv[1]), sys.argv[2], sys.argv[3:]
repo = base / 'repo'
repo.mkdir(exist_ok=True)
with (base / 'calls').open('a') as out:
    out.write(command + '\\n')
def load(path):
    return json.loads((path / 'meta').read_text())
def tagged():
    found = [load(p) for p in sorted(repo.iterdir())]
    if '--tag' in args:
        return [s for s in found if args[args.index('--tag') + 1] in s['tags']]
    return [s for s in found if s['id'].startswith(args[-1])]
if command == 'backup':
    number = len(list(repo.iterdir())) + 1
    if (base / 'fail-upload').exists() and int((base / 'fail-upload').read_text()) == number:
        sys.stderr.write('private transcript path')
        sys.exit(3)
    if (base / 'hang-upload').exists() and int((base / 'hang-upload').read_text()) == number:
        def interrupted(*_):
            (base / 'interrupted').touch()
            sys.exit(130)
        signal.signal(signal.SIGINT, interrupted)
        (base / 'hanging').touch()
        time.sleep(60)
    paths = args[args.index('--') + 1:]
    staged = sum(p.stat().st_size for p in Path('snapshot/objects').rglob('*') if p.is_file())
    with (base / 'staged').open('a') as out:
        out.write(f'{staged}\\n')
    snapshot = hashlib.sha256(str(number).encode()).hexdigest()
    tree = repo / snapshot / 'tree'
    for path in paths:
        if Path(path).is_dir():
            shutil.copytree(path, tree / path)
    files = [p.stat().st_size for p in tree.rglob('*') if p.is_file()]
    tags = [args[i + 1] for i, v in enumerate(args[:args.index('--')]) if v == '--tag']
    (repo / snapshot / 'meta').write_text(json.dumps({'id': snapshot, 'tags': tags, 'paths': paths}))
    print(json.dumps({'message_type': 'summary', 'snapshot_id': snapshot, 'total_files_processed': len(files),
                      'total_bytes_processed': sum(files) - (base / 'short-upload').exists()}))
elif command == 'unlock':
    state = json.loads((base / 'stage' / 'status.json').read_text())
    (base / 'unlock').write_text(json.dumps([os.getpid(), state['status'], (base / 'stage' / 'snapshot').exists()]))
    if (base / 'hang-unlock').exists():
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        time.sleep(60)
elif command == 'check':
    sys.exit((base / 'fail-check').exists())
elif command == 'snapshots':
    print(json.dumps(tagged()))
elif command == 'dump':
    sys.stdout.write((repo / args[0] / 'tree' / args[1].lstrip('/')).read_text())
elif command == 'restore':
    shutil.copytree(repo / args[0] / 'tree', args[args.index('--target') + 1], dirs_exist_ok=True)
else:
    sys.exit(f'unexpected {command}')
"""


class BatchTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.root = self.base / 'stage'
        self.root.mkdir(mode=0o700)
        self.target = self.base / 'restored'
        self.target.mkdir(mode=0o700)
        (self.base / 'flopwire.py').write_text(FAKE_FLOPWIRE)
        (self.base / 'restic.py').write_text(FAKE_RESTIC)
        self.config = {'encrypted_staging': True, 'staging_dir': str(self.root), 'object_batch_bytes': 4,
                       'restic_command': [sys.executable, str(self.base / 'restic.py'), str(self.base)]}
        self.mode()

    def mode(self, name='normal', count=3):
        self.config['flopwire_command'] = [sys.executable, str(self.base / 'flopwire.py'), str(self.base), name, str(count)]

    def execute(self):
        with contextlib.redirect_stdout(io.StringIO()):
            job.archive(self.config)

    def restore(self, snapshot):
        with contextlib.redirect_stdout(io.StringIO()):
            job.restore(self.config, snapshot, str(self.target))

    def status(self):
        return json.loads((self.root / 'status.json').read_text())

    def snapshots(self):
        return [json.loads(p.read_text()) for p in (self.base / 'repo').glob('*/meta')]

    def calls(self):
        return (self.base / 'calls').read_text().split()

    def fails(self, message):
        """Run a failing backup after a success; the recovery point and the clean staging must survive."""
        before = {'last_success': 'previous', 'snapshot_id': 'old', 'run_id': 'old-run', 'part_snapshot_ids': ['old-part']}
        (self.root / 'status.json').write_text(json.dumps(before))
        with self.assertRaisesRegex(RuntimeError, message) as raised:
            self.execute()
        self.assertNotIn('private', str(raised.exception))
        self.assertNotIn(str(self.base), str(raised.exception))
        state = self.status()
        self.assertEqual(state['status'], 'failed')
        self.assertEqual({k: state[k] for k in before}, before)
        self.assertFalse((self.root / 'snapshot').exists())
        with self.assertRaises(ProcessLookupError):
            os.kill(int((self.base / 'pid').read_text()), 0)
        return state

    def test_parts_and_final_snapshot_form_one_run(self):
        self.execute()
        state = self.status()
        self.assertEqual((state['status'], state['phase']), ('complete', 'complete'))
        stored = {s['id']: s for s in self.snapshots()}
        run_tag = 'flopwire-run-' + state['run_id']
        self.assertEqual([stored[i]['tags'] for i in state['part_snapshot_ids']],
                         [[run_tag, f'flopwire-part-000{n}'] for n in (1, 2, 3)])
        self.assertEqual({tuple(stored[i]['paths']) for i in state['part_snapshot_ids']}, {('snapshot/objects',)})
        self.assertEqual(stored[state['snapshot_id']]['tags'], ['flopwire', run_tag])
        self.assertEqual(len(stored), 4)
        final = self.base / 'repo' / state['snapshot_id'] / 'tree' / 'snapshot'
        self.assertEqual({p.name for p in final.iterdir()}, {'objects', 'postgres.dump', 'state.json', 'manifest.json', 'offsite-run.json'})
        record = json.loads((final / 'offsite-run.json').read_text())
        self.assertEqual((record['run_id'], [p['snapshot_id'] for p in record['parts']]), (state['run_id'], state['part_snapshot_ids']))
        self.assertEqual((self.base / 'staged').read_text().split(), ['4', '4', '4', '0'])
        self.assertEqual(self.calls(), ['backup'] * 4 + ['check', 'snapshots'])
        self.assertFalse((self.root / 'snapshot').exists())
        argv = json.loads((self.base / 'argv').read_text())
        self.assertEqual(argv[argv.index('--object-batch-bytes') + 1], '4')

    def test_part_with_missing_bytes_is_failure(self):
        (self.base / 'short-upload').touch()
        self.fails('does not hold every byte')

    def stop(self, ready):
        """Start the script, stop it with SIGTERM once ready exists, and return its status."""
        program = ('import importlib.util, sys; spec = importlib.util.spec_from_file_location("offsite", sys.argv.pop(1)); '
                   'job = importlib.util.module_from_spec(spec); spec.loader.exec_module(job); job.UNLOCK_SECONDS = 2; sys.exit(job.main())')
        config = self.base / 'config.json'
        config.write_text(json.dumps(self.config))
        with subprocess.Popen([sys.executable, '-c', program, job.__file__, '--config', str(config)], stdout=subprocess.DEVNULL,
                              stderr=subprocess.PIPE, text=True) as script:
            deadline = time.monotonic() + 30
            while not ready.exists() and time.monotonic() < deadline:
                time.sleep(0.02)
            script.send_signal(signal.SIGTERM)
            _, stderr = script.communicate(timeout=30)
        self.assertEqual((script.returncode, stderr), (1, 'offsite backup: stopped by signal\n'))
        self.assertFalse((self.root / 'snapshot').exists())
        with self.assertRaises(ProcessLookupError):
            os.kill(int((self.base / 'pid').read_text()), 0)
        return self.status()

    def test_stop_during_an_upload_cleans_up_and_the_next_run_succeeds(self):
        (self.base / 'hang-upload').write_text('2')
        state = self.stop(self.base / 'hanging')
        self.assertEqual((state['status'], state['phase'], state['error']), ('failed', 'upload', 'stopped by signal'))
        self.assertNotIn('last_success', state)
        self.assertTrue((self.base / 'interrupted').exists())
        self.assertEqual((self.base / 'aborted').read_text(), '')
        self.assertEqual(self.calls(), ['backup', 'backup', 'unlock'])
        (self.base / 'hang-upload').unlink()
        self.execute()
        self.assertEqual(self.status()['status'], 'complete')

    def test_stop_with_an_unreachable_repository_is_bounded_and_the_next_run_starts(self):
        (self.base / 'hang-upload').write_text('2')
        (self.base / 'hang-unlock').touch()
        state = self.stop(self.base / 'hanging')
        self.assertEqual((state['status'], state['error']), ('failed', 'stopped by signal'))
        unlock, status_then, staging_then = json.loads((self.base / 'unlock').read_text())
        self.assertEqual((status_then, staging_then), ('failed', False))
        with self.assertRaises(ProcessLookupError):
            os.kill(unlock, 0)
        (self.base / 'hang-upload').unlink()
        self.execute()
        self.assertEqual(self.status()['status'], 'complete')

    def test_stop_budget_fits_the_service_timeout(self):
        dropin = Path(job.__file__).parent.parent / 'deploy/systemd/flopwire-backup.service.d/batches.conf'
        self.assertIn('TimeoutStopSec=5min', dropin.read_text())
        self.assertLessEqual(job.INTERRUPT_SECONDS + 3 * job.CHILD_STOP_SECONDS + job.UNLOCK_SECONDS, 150)

    def test_without_batches_signals_keep_their_default_effect(self):
        del self.config['object_batch_bytes']
        config = self.base / 'config.json'
        self.config['flopwire_command'] = ['sh', '-c', 'mkdir "$0"; exec sleep 60', str(self.root / 'snapshot')]
        config.write_text(json.dumps(self.config))
        for number, code in ((signal.SIGTERM, -signal.SIGTERM), (signal.SIGINT, -signal.SIGINT)):
            with self.subTest(signal=number), subprocess.Popen([sys.executable, job.__file__, '--config', str(config)],
                                                              stderr=subprocess.DEVNULL, start_new_session=True) as script:
                try:
                    deadline = time.monotonic() + 20
                    while not (self.root / 'snapshot').exists() and time.monotonic() < deadline:
                        time.sleep(0.02)
                    script.send_signal(number)
                    self.assertEqual(script.wait(timeout=20), code)
                finally:
                    with contextlib.suppress(ProcessLookupError):
                        os.killpg(script.pid, signal.SIGKILL)
                # As before batches: SIGTERM leaves the directory, Ctrl-C removes it.
                self.assertEqual((self.root / 'snapshot').exists(), number == signal.SIGTERM)
                shutil.rmtree(self.root / 'snapshot', ignore_errors=True)

    def copy_repository(self):
        """Give every snapshot a new id and record the old one, as restic copy does."""
        for meta in (self.base / 'repo').glob('*/meta'):
            snapshot = json.loads(meta.read_text())
            copied = 'c' + snapshot['id'][1:]
            meta.write_text(json.dumps({**snapshot, 'id': copied, 'original': snapshot['id'], 'tags': snapshot['tags'] + ['extra']}))
            meta.parent.rename(meta.parent.with_name(copied))
            if 'flopwire' in snapshot['tags']:
                final = copied
        return final

    def test_restore_follows_original_ids_in_a_copied_repository(self):
        self.execute()
        kept = self.base / 'repo' / self.status()['part_snapshot_ids'][0]
        shutil.copytree(kept, self.base / 'kept')
        final = self.copy_repository()
        (self.base / 'kept').rename(kept)
        with self.assertRaisesRegex(RuntimeError, 'ambiguous'):
            self.restore(final)
        shutil.rmtree(kept)
        self.restore(final)
        self.assertEqual(len(list((self.target / 'snapshot' / 'objects').rglob('object'))), 3)

    def test_check_run_refuses_inconsistent_runs(self):
        tag = 'flopwire-run-r'
        final = {'id': 'f', 'tags': ['flopwire', tag]}
        one, two = ({'id': str(n), 'tags': [tag, f'flopwire-part-000{n}']} for n in (1, 2))
        parts = [{'part': 1, 'snapshot_id': '1'}, {'part': 2, 'snapshot_id': '2'}]
        self.assertEqual(job.check_run([two, final, one], 'r', 'f', parts), ['1', '2'])
        copied = {**one, 'id': 'c', 'original': '1'}
        self.assertEqual(job.check_run([two, final, copied], 'r', 'f', parts), ['c', '2'])
        for name, snapshots, record, message in [
            ('missing part', [final, one], parts, 'missing'),
            ('missing final', [one, two], parts, 'missing'),
            ('extra part', [final, one, two, {'id': '3', 'tags': [tag, 'flopwire-part-0003']}], parts, 'do not belong'),
            ('part and its copy', [final, one, two, copied], parts, 'ambiguous'),
            ('two copies', [final, two, copied, {**copied, 'id': 'd'}], parts, 'ambiguous'),
            ('swapped parts', [final, one, two], [{'part': 1, 'snapshot_id': '2'}, {'part': 2, 'snapshot_id': '1'}], 'do not belong'),
            ('one snapshot for two parts', [final, {**one, 'original': '2'}], parts, 'do not belong'),
            ('part of another run', [final, one, {**two, 'tags': ['flopwire-run-q', 'flopwire-part-0002']}], parts, 'do not belong'),
            ('part marked final', [final, one, {**two, 'tags': two['tags'] + ['flopwire']}], parts, 'do not belong'),
            ('repeated id in record', [final, one], [parts[0], {'part': 2, 'snapshot_id': '1'}], 'inconsistent'),
            ('gap in record', [final, two], [parts[1]], 'inconsistent'),
        ]:
            with self.subTest(name=name), self.assertRaisesRegex(RuntimeError, message):
                job.check_run(snapshots, 'r', 'f', record)

    def test_zero_objects_need_only_the_final_snapshot(self):
        self.mode(count=0)
        self.execute()
        self.assertEqual(self.status()['part_snapshot_ids'], [])
        self.assertEqual(len(self.snapshots()), 1)
        self.restore(self.status()['snapshot_id'])

    def test_upload_failure_aborts_and_reaps_the_backup_command(self):
        (self.base / 'fail-upload').write_text('2')
        self.assertEqual(self.fails('upload failed .exit 3')['phase'], 'upload')
        self.assertEqual((self.base / 'aborted').read_text(), '')
        self.assertFalse(any('flopwire' in s['tags'] for s in self.snapshots()))

    def test_final_upload_and_check_failures_keep_the_previous_recovery_point(self):
        (self.base / 'fail-upload').write_text('4')
        self.fails('upload failed')
        (self.base / 'fail-upload').unlink()
        (self.base / 'fail-check').touch()
        self.assertEqual(self.fails('verify-remote failed')['phase'], 'verify-remote')

    def test_command_that_ignores_a_closed_pipe_and_sigterm_is_killed(self):
        self.mode('wedged')
        (self.base / 'fail-upload').write_text('1')
        with patch.object(job, 'CHILD_STOP_SECONDS', 0.3):
            self.fails('upload failed')

    def test_backup_command_failures(self):
        for mode, message in [('dies', 'backup failed .exit 7'), ('quits', 'without completing'), ('late-failure', 'exit 5'),
                              ('garbage', 'broke the batch protocol'), ('miscount', 'does not match'), ('symlink', 'other than files')]:
            with self.subTest(mode=mode):
                shutil.rmtree(self.base / 'repo', ignore_errors=True)
                self.mode(mode)
                self.fails(message)
                self.assertFalse(any('flopwire' in s['tags'] for s in self.snapshots()) if (self.base / 'repo').exists() else False)

    def test_part_missing_from_the_repository_is_not_success(self):
        real = job.run
        def lose(command, phase, **kwargs):
            if phase == 'verify-remote':
                part = next(p for p in (self.base / 'repo').glob('*') if 'flopwire-part-0002' in (p / 'meta').read_text())
                shutil.rmtree(part)
            return real(command, phase, **kwargs)
        with patch.object(job, 'run', side_effect=lose):
            self.fails('1 of 4 snapshots are missing')

    def test_restore_rebuilds_one_run_and_ignores_others(self):
        self.execute()
        first = self.status()
        self.mode(count=2)
        self.execute()
        self.restore(first['snapshot_id'])
        objects = self.target / 'snapshot' / 'objects'
        self.assertEqual({p.read_text() for p in objects.rglob('object')}, {'0001', '0002', '0003'})
        with self.assertRaisesRegex(ValueError, 'empty'):
            self.restore(first['snapshot_id'])

    def test_restore_refuses_missing_mixed_and_partial_runs(self):
        self.execute()
        state = self.status()
        part = self.base / 'repo' / state['part_snapshot_ids'][1]
        with self.assertRaisesRegex(RuntimeError, 'not a complete backup'):
            self.restore(state['part_snapshot_ids'][0])
        part.rename(self.base / 'lost')
        with self.assertRaisesRegex(RuntimeError, '1 of 4 snapshots are missing'):
            self.restore(state['snapshot_id'])
        (self.base / 'lost').rename(part)
        extra = self.base / 'repo' / ('f' * 64)
        extra.mkdir()
        (extra / 'meta').write_text(json.dumps({'id': 'f' * 64, 'tags': ['flopwire-run-' + state['run_id'], 'flopwire-part-0004']}))
        with self.assertRaisesRegex(RuntimeError, 'do not belong'):
            self.restore(state['snapshot_id'])
        self.assertEqual(list(self.target.iterdir()), [])
        shutil.rmtree(extra)
        next((part / 'tree').rglob('object')).unlink()
        with self.assertRaisesRegex(RuntimeError, 'do not match the manifest'):
            self.restore(state['snapshot_id'])

    def test_single_snapshot_backup_restores_and_replaces_run_details(self):
        self.execute()
        del self.config['object_batch_bytes']
        def single(command, phase, **kwargs):
            if phase == 'backup':
                (self.root / 'snapshot' / 'objects').mkdir(parents=True)
                (self.root / 'snapshot' / 'objects' / 'one').write_text('1')
                (self.root / 'snapshot' / 'manifest.json').write_text('{"objects":[{"key":"one","size":1}]}')
                return ''
            return '' if phase == 'verify-local' else self.real(command, phase, **kwargs)
        self.real = job.run
        with patch.object(job, 'run', side_effect=single):
            self.execute()
        self.assertNotIn('run_id', self.status())
        self.assertNotIn('part_snapshot_ids', self.status())
        self.restore(self.status()['snapshot_id'])
        self.assertTrue((self.target / 'snapshot' / 'objects' / 'one').exists())

    def test_rejects_invalid_bound(self):
        for bound in (0, -1, True, '4', None, 1.5):
            self.config['object_batch_bytes'] = bound
            with self.subTest(bound=bound), self.assertRaisesRegex(ValueError, 'positive integer'):
                self.execute()
        self.assertFalse((self.base / 'pid').exists())


if __name__ == '__main__':
    unittest.main()
