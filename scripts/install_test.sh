#!/bin/sh
# Exercises landing/install.sh against a fake release served from a local
# directory: a good install, a checksum mismatch, and a pinned version.
set -eu
repo=$(cd -- "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/flopwire-install-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

case "$(uname -s)" in Darwin) os=darwin ;; *) os=linux ;; esac
case "$(uname -m)" in arm64 | aarch64) arch=arm64 ;; *) arch=amd64 ;; esac
name="flopwire_${os}_${arch}.tar.gz"

# A release holds a fake flopwire that prints its version.
release() { # dir version
  mkdir -p "$1/src"
  printf '#!/bin/sh\necho %s\n' "$2" >"$1/src/flopwire"
  chmod 0755 "$1/src/flopwire"
  tar -czf "$1/$name" -C "$1/src" flopwire
  (cd "$1" && { sha256sum "$name" 2>/dev/null || shasum -a 256 "$name"; } >SHA256SUMS)
}
release "$tmp/latest/download" v9.9.9
release "$tmp/download/v9.9.8" v9.9.8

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

if [ "$os" = darwin ]; then
  mkdir -p "$tmp/stubbin" "$tmp/launchd"
  cat >"$tmp/launchd/com.flopwire.agent.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>com.flopwire.agent</string></dict></plist>
PLIST
  cat >"$tmp/stubbin/launchctl" <<'STUB'
#!/bin/sh
set -eu
printf '%s\n' "$*" >>"$LAUNCHCTL_LOG"
case "${1:-}" in
  print)
    count=0
    [ -f "$LAUNCHCTL_STATE/print_count" ] && count=$(cat "$LAUNCHCTL_STATE/print_count")
    count=$((count + 1))
    printf '%s\n' "$count" >"$LAUNCHCTL_STATE/print_count"
    if [ "${LAUNCHCTL_MODE:-reload}" = mismatch ]; then
      printf 'gui/501/com.flopwire.agent = {\n\tpath = %s\n\tprogram = /other/flopwire\n\tproperties = runatload\n}\n' "$LAUNCHCTL_PLIST"
      exit 0
    fi
    if [ "$count" -le 2 ]; then
      printf 'gui/501/com.flopwire.agent = {\n\tpath = %s\n\tprogram = %s\n\tproperties = runatload | inferred program\n}\n' "$LAUNCHCTL_PLIST" "$LAUNCHCTL_PROGRAM"
      exit 0
    fi
    echo "Could not find service" >&2
    exit 113
    ;;
  bootout)
    exit 0
    ;;
  bootstrap)
    count=0
    [ -f "$LAUNCHCTL_STATE/bootstrap_count" ] && count=$(cat "$LAUNCHCTL_STATE/bootstrap_count")
    count=$((count + 1))
    printf '%s\n' "$count" >"$LAUNCHCTL_STATE/bootstrap_count"
    if [ "$count" -eq 1 ]; then
      echo "Bootstrap failed: 5: Input/output error" >&2
      exit 5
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

  # Normal reload path: bootout -> delayed unload -> transient bootstrap EIO -> success.
  mkdir -p "$tmp/launchd/reload"
  out=$(
    unset FLOPWIRE_NO_RESTART
    FLOPWIRE_VERSION=v9.9.8 \
    PATH="$tmp/stubbin:$PATH" \
      LAUNCHCTL_LOG="$tmp/launchd/reload/calls" \
      LAUNCHCTL_STATE="$tmp/launchd/reload" \
      LAUNCHCTL_PLIST="$tmp/launchd/com.flopwire.agent.plist" \
      LAUNCHCTL_PROGRAM="$tmp/bin/flopwire" \
      LAUNCHCTL_MODE=reload \
      sh "$repo/landing/install.sh"
  )
  case "$out" in *"restarted the device agent (launchd com.flopwire.agent)"*) ;; *) echo "reload: unexpected output: $out" >&2; exit 1 ;; esac
  grep -q '^bootout gui/.*/com\.flopwire\.agent$' "$tmp/launchd/reload/calls"
  test "$(grep -c '^bootstrap gui/.* '"$tmp/launchd/com.flopwire.agent.plist"'$' "$tmp/launchd/reload/calls")" -eq 2
  if grep -q '^kickstart ' "$tmp/launchd/reload/calls"; then
    echo "reload: unexpected kickstart call: $(cat "$tmp/launchd/reload/calls")" >&2
    exit 1
  fi

  # Program mismatch path: report advice without calling bootout/bootstrap/kickstart.
  mkdir -p "$tmp/launchd/mismatch"
  out=$(
    unset FLOPWIRE_NO_RESTART
    FLOPWIRE_VERSION=v9.9.8 \
    PATH="$tmp/stubbin:$PATH" \
      LAUNCHCTL_LOG="$tmp/launchd/mismatch/calls" \
      LAUNCHCTL_STATE="$tmp/launchd/mismatch" \
      LAUNCHCTL_PLIST="$tmp/launchd/com.flopwire.agent.plist" \
      LAUNCHCTL_PROGRAM="$tmp/bin/flopwire" \
      LAUNCHCTL_MODE=mismatch \
      sh "$repo/landing/install.sh"
  )
  case "$out" in *"launchctl bootout"*"launchctl bootstrap"*) ;; *) echo "mismatch: unexpected output: $out" >&2; exit 1 ;; esac
  if grep -Eq '^(bootout|bootstrap|kickstart) ' "$tmp/launchd/mismatch/calls"; then
    echo "mismatch: unexpected mutating call: $(cat "$tmp/launchd/mismatch/calls")" >&2
    exit 1
  fi
fi

echo "install_test: ok"
