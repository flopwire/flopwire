#!/bin/sh
# Exercises landing/install.sh against a fake release served from a local
# directory: a good install, a checksum mismatch, a pinned version, and
# stubbed macOS launchd reload paths (run on both Linux CI and macOS).
set -eu
repo=$(cd -- "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/flopwire-install-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

case "$(uname -s)" in Darwin) os=darwin ;; *) os=linux ;; esac
case "$(uname -m)" in arm64 | aarch64) arch=arm64 ;; *) arch=amd64 ;; esac
name="flopwire_${os}_${arch}.tar.gz"

# A release holds a fake flopwire that prints its version.
release() { # dir version asset_name
  mkdir -p "$1/src"
  printf '#!/bin/sh\necho %s\n' "$2" >"$1/src/flopwire"
  chmod 0755 "$1/src/flopwire"
  tar -czf "$1/$3" -C "$1/src" flopwire
  (cd "$1" && { sha256sum "$3" 2>/dev/null || shasum -a 256 "$3"; } >SHA256SUMS)
}
release "$tmp/latest/download" v9.9.9 "$name"
release "$tmp/download/v9.9.8" v9.9.8 "$name"

# curl -o with a file:// URL serves the fake release.
# FLOPWIRE_NO_RESTART keeps the test off this machine's real device agent.
export FLOPWIRE_DOWNLOAD_BASE="file://$tmp" FLOPWIRE_INSTALL_DIR="$tmp/bin" HOME="$tmp/home" FLOPWIRE_NO_RESTART=1
mkdir -p "$HOME"

out=$(sh "$repo/landing/install.sh")
case "$out" in *"installed flopwire v9.9.9 to $tmp/bin/flopwire"*) ;; *) echo "latest: unexpected output: $out" >&2; exit 1 ;; esac
test "$("$tmp/bin/flopwire")" = v9.9.9

out=$(FLOPWIRE_VERSION=v9.9.8 sh "$repo/landing/install.sh")
case "$out" in *"installed flopwire v9.9.8"*) ;; *) echo "pinned: unexpected output: $out" >&2; exit 1 ;; esac
test "$("$tmp/bin/flopwire")" = v9.9.8

printf 'tampered' >>"$tmp/latest/download/$name"
if err=$(sh "$repo/landing/install.sh" 2>&1); then
  echo "tampered archive installed: $err" >&2
  exit 1
fi
case "$err" in *"checksum mismatch"*) ;; *) echo "tampered: unexpected error: $err" >&2; exit 1 ;; esac
test "$("$tmp/bin/flopwire")" = v9.9.8

# Cross-platform launchd reload tests using stubbed uname, plutil, and launchctl.
release "$tmp/darwin/download/v9.9.8" v9.9.8 flopwire_darwin_arm64.tar.gz
mkdir -p "$tmp/stubbin" "$tmp/launchd/My Agents"
plist_spaced="$tmp/launchd/My Agents/com.flopwire.agent.plist"
cat >"$plist_spaced" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>com.flopwire.agent</string></dict></plist>
PLIST

cat >"$tmp/stubbin/uname" <<'STUB'
#!/bin/sh
case "${1:-}" in
  -s) echo Darwin ;;
  -m) echo arm64 ;;
  *) echo "Darwin arm64" ;;
esac
STUB
chmod 0755 "$tmp/stubbin/uname"

cat >"$tmp/stubbin/plutil" <<'STUB'
#!/bin/sh
if [ "${PLUTIL_FAIL:-0}" = 1 ]; then
  echo "invalid plist syntax" >&2
  exit 1
fi
echo "$2: OK"
STUB
chmod 0755 "$tmp/stubbin/plutil"

cat >"$tmp/stubbin/launchctl" <<'STUB'
#!/bin/sh
set -eu
printf '%s\n' "$*" >>"$LAUNCHCTL_LOG"
mode="${LAUNCHCTL_MODE:-reload}"
print_count=0
[ -f "$LAUNCHCTL_STATE/print_count" ] && print_count=$(cat "$LAUNCHCTL_STATE/print_count")
bootstrapped=0
[ -f "$LAUNCHCTL_STATE/bootstrapped" ] && bootstrapped=1

emit_svc() {
  state="${1:-running}"
  props="${2:-runatload | inferred program}"
  prog="${3:-$LAUNCHCTL_PROGRAM}"
  pl="${4:-$LAUNCHCTL_PLIST}"
  reason="${5:-}"
  code="${6:-}"
  printf 'gui/501/com.flopwire.agent = {\n'
  [ -n "$pl" ] && printf '\tpath = %s\n' "$pl"
  printf '\tprogram = %s\n' "$prog"
  printf '\tstate = %s\n' "$state"
  [ -n "$reason" ] && printf '\tlast exit reason = %s\n' "$reason"
  [ -n "$code" ] && printf '\tlast exit code = %s\n' "$code"
  printf '\tproperties = %s\n' "$props"
  printf '}\n'
}

case "${1:-}" in
  print)
    print_count=$((print_count + 1))
    printf '%s\n' "$print_count" >"$LAUNCHCTL_STATE/print_count"
    case "$mode" in
      mismatch)
        emit_svc running "runatload" "/other/flopwire" "$LAUNCHCTL_PLIST"
        exit 0
        ;;
      no_runatload)
        if [ "$print_count" -eq 1 ] || [ "$bootstrapped" -eq 1 ]; then
          emit_svc running "inferred program"
          exit 0
        fi
        echo "Could not find service" >&2
        exit 113
        ;;
      fallback_ok | fallback_fail)
        emit_svc running "runatload" "$LAUNCHCTL_PROGRAM" ""
        exit 0
        ;;
      invalid_plist | unload_timeout)
        emit_svc running "runatload"
        exit 0
        ;;
      not_running)
        if [ "$bootstrapped" -eq 1 ]; then
          emit_svc "spawn scheduled" "runatload" "$LAUNCHCTL_PROGRAM" "$LAUNCHCTL_PLIST" "OS_REASON_CODESIGNING" "-9"
          exit 0
        fi
        if [ "$print_count" -eq 1 ]; then
          emit_svc running "runatload"
          exit 0
        fi
        echo "Could not find service" >&2
        exit 113
        ;;
      already_loaded)
        if [ "$print_count" -eq 2 ]; then
          echo "Could not find service" >&2
          exit 113
        fi
        emit_svc running "runatload"
        exit 0
        ;;
      perm_bootstrap_fail)
        if [ "$print_count" -eq 1 ]; then
          emit_svc running "runatload"
          exit 0
        fi
        echo "Could not find service" >&2
        exit 113
        ;;
      reload | pgroup_sigint)
        if [ "$bootstrapped" -eq 1 ] || [ "$print_count" -le 2 ]; then
          emit_svc running "runatload | inferred program"
          exit 0
        fi
        echo "Could not find service" >&2
        exit 113
        ;;
    esac
    ;;
  bootout)
    exit 0
    ;;
  bootstrap)
    bc=0
    [ -f "$LAUNCHCTL_STATE/bootstrap_count" ] && bc=$(cat "$LAUNCHCTL_STATE/bootstrap_count")
    bc=$((bc + 1))
    printf '%s\n' "$bc" >"$LAUNCHCTL_STATE/bootstrap_count"
    case "$mode" in
      reload)
        if [ "$bc" -eq 1 ]; then
          echo "Bootstrap failed: 5: Input/output error" >&2
          exit 5
        fi
        : >"$LAUNCHCTL_STATE/bootstrapped"
        exit 0
        ;;
      pgroup_sigint)
        : >"$LAUNCHCTL_STATE/marker"
        sleep 0.25
        : >"$LAUNCHCTL_STATE/bootstrapped"
        exit 0
        ;;
      no_runatload | not_running)
        : >"$LAUNCHCTL_STATE/bootstrapped"
        exit 0
        ;;
      already_loaded)
        echo "Bootstrap failed: 5: Input/output error" >&2
        exit 5
        ;;
      perm_bootstrap_fail)
        echo "Bootstrap failed: 13: Permission denied" >&2
        exit 13
        ;;
    esac
    ;;
  kickstart)
    if [ "$mode" = fallback_fail ]; then
      echo "Could not kickstart service" >&2
      exit 3
    fi
    exit 0
    ;;
  *)
    echo "unexpected launchctl call: $*" >&2
    exit 1
    ;;
esac
STUB
chmod 0755 "$tmp/stubbin/launchctl"

run_launchd_case() { # name mode plist plutil_fail
  case_name="$1"
  case_mode="$2"
  case_plist="$3"
  case_plutil_fail="$4"
  case_dir="$tmp/launchd/$case_name"
  mkdir -p "$case_dir"
  (
    unset FLOPWIRE_NO_RESTART
    # Keep $tmp/bin off PATH so PATH hint output can be verified.
    PATH="$tmp/stubbin:/usr/bin:/bin" \
      FLOPWIRE_DOWNLOAD_BASE="file://$tmp/darwin" \
      FLOPWIRE_VERSION=v9.9.8 \
      FLOPWIRE_LAUNCHD_POLL_SEC=0.01 \
      FLOPWIRE_LAUNCHD_UNLOAD_MAX=3 \
      FLOPWIRE_LAUNCHD_BOOTSTRAP_MAX=3 \
      FLOPWIRE_LAUNCHD_RUN_MAX=3 \
      LAUNCHCTL_LOG="$case_dir/calls" \
      LAUNCHCTL_STATE="$case_dir" \
      LAUNCHCTL_PLIST="$case_plist" \
      LAUNCHCTL_PROGRAM="$tmp/bin/flopwire" \
      LAUNCHCTL_MODE="$case_mode" \
      PLUTIL_FAIL="$case_plutil_fail" \
      sh "$repo/landing/install.sh"
  )
}

# 1. Normal reload: bootout -> delayed unload -> transient bootstrap EIO -> running.
out=$(run_launchd_case reload reload "$plist_spaced" 0)
case "$out" in *"restarted the device agent (launchd com.flopwire.agent)"*) ;; *) echo "reload: $out" >&2; exit 1 ;; esac
grep -q '^bootout gui/.*/com\.flopwire\.agent$' "$tmp/launchd/reload/calls"
test "$(cat "$tmp/launchd/reload/bootstrap_count")" -eq 2
if grep -q '^kickstart ' "$tmp/launchd/reload/calls"; then
  echo "reload: unexpected kickstart: $(cat "$tmp/launchd/reload/calls")" >&2
  exit 1
fi

# 2. Program mismatch: quoted plist path, no mutating calls.
out=$(run_launchd_case mismatch mismatch "$plist_spaced" 0)
case "$out" in *"launchctl bootout"*"launchctl bootstrap"*"'$plist_spaced'"*) ;; *) echo "mismatch: $out" >&2; exit 1 ;; esac
if grep -Eq '^(bootout|bootstrap|kickstart) ' "$tmp/launchd/mismatch/calls"; then
  echo "mismatch: unexpected mutating call" >&2
  exit 1
fi

# 3. Missing RunAtLoad: calls kickstart (without -k) after bootstrap.
out=$(run_launchd_case no_runatload no_runatload "$plist_spaced" 0)
case "$out" in *"restarted the device agent (launchd com.flopwire.agent)"*) ;; *) echo "no_runatload: $out" >&2; exit 1 ;; esac
grep -q '^kickstart gui/.*/com\.flopwire\.agent$' "$tmp/launchd/no_runatload/calls"
if grep -q '^kickstart -k ' "$tmp/launchd/no_runatload/calls"; then
  echo "no_runatload: unexpected -k" >&2
  exit 1
fi

# 4a. Missing-plist fallback success.
out=$(run_launchd_case fallback_ok fallback_ok "" 0)
case "$out" in *"via kickstart -k (plist path unavailable"* ) ;; *) echo "fallback_ok: $out" >&2; exit 1 ;; esac
grep -q '^kickstart -k gui/.*/com\.flopwire\.agent$' "$tmp/launchd/fallback_ok/calls"

# 4b. Missing-plist fallback failure prints PATH hint and fails cleanly.
if out=$(run_launchd_case fallback_fail fallback_fail "" 0 2>&1); then
  echo "fallback_fail: expected failure: $out" >&2
  exit 1
fi
case "$out" in *"add $tmp/bin to your PATH"*"kickstart -k"*"plist path unavailable"*) ;; *) echo "fallback_fail: $out" >&2; exit 1 ;; esac

# 5. Invalid plist fails before bootout and still prints PATH hint.
if out=$(run_launchd_case invalid_plist invalid_plist "$plist_spaced" 1 2>&1); then
  echo "invalid_plist: expected failure: $out" >&2
  exit 1
fi
case "$out" in *"add $tmp/bin to your PATH"*"invalid launchd plist"*"left untouched"*) ;; *) echo "invalid_plist: $out" >&2; exit 1 ;; esac
if grep -q '^bootout ' "$tmp/launchd/invalid_plist/calls"; then
  echo "invalid_plist: bootout should not have run" >&2
  exit 1
fi

# 6. Already loaded on bootstrap exit 5 succeeds in 1 attempt.
out=$(run_launchd_case already_loaded already_loaded "$plist_spaced" 0)
case "$out" in *"restarted the device agent (launchd com.flopwire.agent)"*) ;; *) echo "already_loaded: $out" >&2; exit 1 ;; esac
test "$(cat "$tmp/launchd/already_loaded/bootstrap_count")" -eq 1

# 7. Permanent bootstrap failure fails fast in 1 attempt with quoted recovery command.
if out=$(run_launchd_case perm_bootstrap_fail perm_bootstrap_fail "$plist_spaced" 0 2>&1); then
  echo "perm_bootstrap_fail: expected failure: $out" >&2
  exit 1
fi
case "$out" in *"Permission denied"*"'$plist_spaced'"*) ;; *) echo "perm_bootstrap_fail: $out" >&2; exit 1 ;; esac
test "$(cat "$tmp/launchd/perm_bootstrap_fail/bootstrap_count")" -eq 1

# 8. Unload timeout advises waiting until launchctl print reports unloaded.
if out=$(run_launchd_case unload_timeout unload_timeout "$plist_spaced" 0 2>&1); then
  echo "unload_timeout: expected failure: $out" >&2
  exit 1
fi
case "$out" in *"still loaded"*"wait until 'launchctl print"*"'$plist_spaced'"*) ;; *) echo "unload_timeout: $out" >&2; exit 1 ;; esac

# 9. Post-bootstrap non-running state reports last exit reason and bootout+bootstrap recovery.
if out=$(run_launchd_case not_running not_running "$plist_spaced" 0 2>&1); then
  echo "not_running: expected failure: $out" >&2
  exit 1
fi
case "$out" in *"OS_REASON_CODESIGNING"*"flopwire-agent.log"*"launchctl bootout"*"launchctl bootstrap"*"'$plist_spaced'"*) ;; *) echo "not_running: $out" >&2; exit 1 ;; esac

# 10. Process-group SIGINT/SIGHUP during child launchctl bootstrap still completes reload.
if command -v python3 >/dev/null 2>&1; then
  mkdir -p "$tmp/launchd/pgroup_sigint"
  python3 - "$repo/landing/install.sh" "$tmp/launchd/pgroup_sigint" "$tmp/stubbin" "$tmp/darwin" "$plist_spaced" "$tmp/bin/flopwire" <<'PY'
import os, signal, subprocess, sys, time

script, case_dir, stubbin, dl_base, plist, prog = sys.argv[1:]
marker = os.path.join(case_dir, "marker")
env = os.environ.copy()
env.pop("FLOPWIRE_NO_RESTART", None)
env.update({
    "PATH": f"{stubbin}:/usr/bin:/bin",
    "FLOPWIRE_DOWNLOAD_BASE": f"file://{dl_base}",
    "FLOPWIRE_VERSION": "v9.9.8",
    "FLOPWIRE_LAUNCHD_POLL_SEC": "0.01",
    "FLOPWIRE_LAUNCHD_UNLOAD_MAX": "3",
    "FLOPWIRE_LAUNCHD_BOOTSTRAP_MAX": "3",
    "FLOPWIRE_LAUNCHD_RUN_MAX": "3",
    "LAUNCHCTL_LOG": os.path.join(case_dir, "calls"),
    "LAUNCHCTL_STATE": case_dir,
    "LAUNCHCTL_PLIST": plist,
    "LAUNCHCTL_PROGRAM": prog,
    "LAUNCHCTL_MODE": "pgroup_sigint",
    "PLUTIL_FAIL": "0",
})
proc = subprocess.Popen(
    [os.environ.get("TEST_SHELL", "sh"), script],
    env=env,
    stdout=subprocess.PIPE,
    stderr=subprocess.STDOUT,
    text=True,
    start_new_session=True,
)
deadline = time.monotonic() + 5.0
while not os.path.exists(marker):
    if time.monotonic() > deadline or proc.poll() is not None:
        out = proc.communicate()[0]
        raise SystemExit(f"pgroup_sigint: marker never appeared (rc={proc.returncode}): {out}")
    time.sleep(0.01)
os.killpg(proc.pid, signal.SIGINT)
os.killpg(proc.pid, signal.SIGHUP)
out = proc.communicate(timeout=10)[0]
if proc.returncode != 0:
    raise SystemExit(f"pgroup_sigint: rc={proc.returncode}: {out}")
if "restarted the device agent (launchd com.flopwire.agent)" not in out:
    raise SystemExit(f"pgroup_sigint: unexpected output: {out}")
if not os.path.exists(os.path.join(case_dir, "bootstrapped")):
    raise SystemExit(f"pgroup_sigint: bootstrap did not finish: {out}")
PY
fi

echo "install_test: ok"
