#!/bin/sh
# Installs the flopwire CLI from a GitHub release.
#
#   curl -fsSL https://flopwire.com/install.sh | sh
#
# Picks the archive for this OS and CPU, verifies it against the release's
# SHA256SUMS, and puts `flopwire` in ~/.local/bin. Re-run it to upgrade: a
# running launchd device agent is restarted on the new binary.
#
#   FLOPWIRE_VERSION=v0.2.0      install that release instead of the latest
#   FLOPWIRE_INSTALL_DIR=/path   install there instead of ~/.local/bin
#   FLOPWIRE_NO_RESTART=1        leave a running device agent alone
#
# Served from the flopwire repository: landing/install.sh.
set -eu

fail() {
  printf 'install.sh: %s\n' "$*" >&2
  exit 1
}

shell_quote() {
  printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")"
}

# Extract a top-level field from `launchctl print` output while ignoring
# nested blocks such as LWCR, arguments, or coalitions.
launchd_field() {
  printf '%s\n' "$1" | awk -v key="$2" '
    { line=$0; sub(/^[[:space:]]+/, "", line) }
    line == "}" && depth > 0 { depth-- }
    depth <= 1 && index(line, key " = ") == 1 {
      sub("^" key " = ", "", line)
      print line
      exit
    }
    line ~ /(=|=>) \{$/ { depth++ }
  '
}

verify_launchd_running() {
  rd_run_max="${FLOPWIRE_LAUNCHD_RUN_MAX:-15}"
  rd_poll="${FLOPWIRE_LAUNCHD_POLL_SEC:-0.2}"
  rd_status_err=""
  rd_last_state=""
  rd_last_reason=""
  rd_last_code=""
  rd_k=0
  while :; do
    if rd_out=$(launchctl print "$rd_target" 2>/dev/null); then
      rd_last_state=$(launchd_field "$rd_out" "state")
      rd_last_reason=$(launchd_field "$rd_out" "last exit reason")
      rd_last_code=$(launchd_field "$rd_out" "last exit code")
      rd_state_lc=$(printf '%s' "$rd_last_state" | tr '[:upper:]' '[:lower:]')
      if [ "$rd_state_lc" = "running" ]; then
        return 0
      fi
    fi
    rd_k=$((rd_k + 1))
    if [ "$rd_k" -ge "$rd_run_max" ]; then
      rd_status_err="state = ${rd_last_state:-unknown}"
      [ -n "$rd_last_reason" ] && rd_status_err="$rd_status_err, last exit reason = $rd_last_reason"
      [ -n "$rd_last_code" ] && rd_status_err="$rd_status_err, last exit code = $rd_last_code"
      return 1
    fi
    sleep "$rd_poll"
  done
}

# Reload a launchd device agent via bootout + bootstrap so launchd refreshes
# its LWCR cdhash for the replaced ad-hoc-signed binary (kickstart -k alone
# leaves the agent failing with OS_REASON_CODESIGNING on macOS).
restart_launchd() {
  rd_domain="gui/$(id -u)"
  rd_target="$rd_domain/com.flopwire.agent"
  rd_plist="$1"
  rd_props="$2"
  rd_poll="${FLOPWIRE_LAUNCHD_POLL_SEC:-0.2}"
  rd_unload_max="${FLOPWIRE_LAUNCHD_UNLOAD_MAX:-75}"
  rd_bootstrap_max="${FLOPWIRE_LAUNCHD_BOOTSTRAP_MAX:-25}"

  if [ -n "$rd_plist" ] && [ -f "$rd_plist" ]; then
    rd_plist_q=$(shell_quote "$rd_plist")
    if command -v plutil >/dev/null 2>&1; then
      if ! rd_err=$(plutil -lint "$rd_plist" 2>&1); then
        fail "invalid launchd plist $rd_plist_q (running agent left untouched): $rd_err"
      fi
    fi

    # Ignore termination signals between bootout and bootstrap. Children
    # (launchctl, sleep) inherit ignored signals, so process-group
    # SIGINT/SIGHUP cannot leave the agent unloaded mid-reload.
    trap '' HUP INT TERM

    rd_unloaded=0
    if rd_err=$(launchctl bootout "$rd_target" 2>&1); then
      :
    else
      rd_err_lc=$(printf '%s' "$rd_err" | tr '[:upper:]' '[:lower:]')
      case "$rd_err_lc" in
        *"in progress"*) ;;
        *)
          if launchctl print "$rd_target" >/dev/null 2>&1; then
            trap 'exit 130' HUP INT TERM
            fail "launchctl bootout $rd_target failed: $rd_err"
          fi
          rd_unloaded=1
          ;;
      esac
    fi

    if [ "$rd_unloaded" -eq 0 ]; then
      rd_i=0
      while launchctl print "$rd_target" >/dev/null 2>&1; do
        rd_i=$((rd_i + 1))
        if [ "$rd_i" -ge "$rd_unload_max" ]; then
          trap 'exit 130' HUP INT TERM
          fail "launchctl bootout $rd_target: service still loaded; wait until 'launchctl print $rd_target' reports unloaded, then run: launchctl bootstrap $rd_domain $rd_plist_q"
        fi
        sleep "$rd_poll"
      done
    fi

    rd_i=0
    while :; do
      rd_rc=0
      rd_err=$(launchctl bootstrap "$rd_domain" "$rd_plist" 2>&1) || rd_rc=$?
      if [ "$rd_rc" -eq 0 ]; then
        break
      fi
      # launchd returns exit 5 (EIO) for already-loaded services as well as
      # missing plists; check whether it is loaded before retrying.
      if launchctl print "$rd_target" >/dev/null 2>&1; then
        break
      fi
      if [ ! -f "$rd_plist" ]; then
        trap 'exit 130' HUP INT TERM
        fail "launchctl bootstrap $rd_domain $rd_plist_q failed: plist disappeared; recover with: launchctl bootstrap $rd_domain $rd_plist_q"
      fi
      rd_err_lc=$(printf '%s' "$rd_err" | tr '[:upper:]' '[:lower:]')
      rd_retry=0
      case "$rd_err_lc" in
        *"input/output error"* | *"in progress"*) rd_retry=1 ;;
      esac
      case "$rd_rc" in
        5 | 36 | 37) rd_retry=1 ;;
      esac
      rd_i=$((rd_i + 1))
      if [ "$rd_retry" -eq 0 ] || [ "$rd_i" -ge "$rd_bootstrap_max" ]; then
        trap 'exit 130' HUP INT TERM
        fail "launchctl bootstrap $rd_domain $rd_plist_q failed: $rd_err; recover with: launchctl bootstrap $rd_domain $rd_plist_q"
      fi
      sleep "$rd_poll"
    done

    rd_props_lc=$(printf '%s' "$rd_props" | tr '[:upper:]' '[:lower:]')
    case "|$(printf '%s' "$rd_props_lc" | tr -d '[:space:]')|" in
      *"|runatload|"*) ;;
      *)
        if ! rd_err=$(launchctl kickstart "$rd_target" 2>&1); then
          trap 'exit 130' HUP INT TERM
          fail "launchctl kickstart $rd_target failed: $rd_err"
        fi
        ;;
    esac

    trap 'exit 130' HUP INT TERM
    if ! verify_launchd_running; then
      fail "device agent ($rd_target) did not reach running state ($rd_status_err); check ~/Library/Logs/flopwire-agent.log, then reload with: launchctl bootout $rd_target && launchctl bootstrap $rd_domain $rd_plist_q"
    fi
    printf 'restarted the device agent (launchd com.flopwire.agent)\n'
  else
    if ! rd_err=$(launchctl kickstart -k "$rd_target" 2>&1); then
      fail "launchctl kickstart -k $rd_target failed: $rd_err (plist path unavailable for full bootout/bootstrap reload)"
    fi
    if ! verify_launchd_running; then
      fail "device agent ($rd_target) did not reach running state after kickstart -k ($rd_status_err) (plist path unavailable for full bootout/bootstrap reload)"
    fi
    printf 'restarted the device agent (launchd com.flopwire.agent) via kickstart -k (plist path unavailable for full bootout/bootstrap reload)\n'
  fi
}

main() {

  repo="flopwire/flopwire"
  base="${FLOPWIRE_DOWNLOAD_BASE:-https://github.com/$repo/releases}"
  version="${FLOPWIRE_VERSION:-latest}"
  dir="${FLOPWIRE_INSTALL_DIR:-$HOME/.local/bin}"

  case "$(uname -s)" in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) fail "unsupported OS $(uname -s): releases cover macOS and Linux" ;;
  esac
  case "$(uname -m)" in
    arm64 | aarch64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) fail "unsupported CPU $(uname -m): releases cover arm64 and amd64" ;;
  esac

  if [ "$version" = latest ]; then
    url="$base/latest/download"
  else
    url="$base/download/$version"
  fi
  name="flopwire_${os}_${arch}.tar.gz"

  if command -v curl >/dev/null 2>&1; then
    fetch() { curl -fsSL --retry 3 -o "$2" "$1"; }
  elif command -v wget >/dev/null 2>&1; then
    fetch() { wget -q -O "$2" "$1"; }
  else
    fail "curl or wget is required"
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    digest() { sha256sum "$1" | cut -d' ' -f1; }
  elif command -v shasum >/dev/null 2>&1; then
    digest() { shasum -a 256 "$1" | cut -d' ' -f1; }
  else
    fail "sha256sum or shasum is required"
  fi

  tmp=$(mktemp -d "${TMPDIR:-/tmp}/flopwire-install.XXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 130' HUP INT TERM

  fetch "$url/$name" "$tmp/$name" || fail "download failed: $url/$name"
  fetch "$url/SHA256SUMS" "$tmp/SHA256SUMS" || fail "download failed: $url/SHA256SUMS"
  want=$(grep " $name\$" "$tmp/SHA256SUMS" | cut -d' ' -f1)
  [ -n "$want" ] || fail "SHA256SUMS has no entry for $name"
  got=$(digest "$tmp/$name")
  [ "$got" = "$want" ] || fail "checksum mismatch for $name: got $got, want $want"

  tar -xzf "$tmp/$name" -C "$tmp" flopwire
  chmod 0755 "$tmp/flopwire"
  "$tmp/flopwire" version >/dev/null </dev/null || fail "the downloaded binary does not run on this machine"

  mkdir -p "$dir"
  # Stage next to the target so the final step is a rename on one
  # filesystem: a running agent or hook keeps its old binary, and no hook
  # ever sees a half-written one.
  staged=$(mktemp "$dir/.flopwire.XXXXXX")
  cp "$tmp/flopwire" "$staged"
  chmod 0755 "$staged"
  mv -f "$staged" "$dir/flopwire"
  installed=$("$dir/flopwire" version </dev/null)
  printf 'installed flopwire %s to %s/flopwire\n' "$installed" "$dir"

  # Print PATH advice before reloading so a reload failure never hides it.
  case ":$PATH:" in
    *":$dir:"*) ;;
    *) printf 'add %s to your PATH, then run: flopwire setup\n' "$dir" ;;
  esac

  # Restart a launchd device agent so it runs the new binary, if it runs
  # this one.
  if [ -z "${FLOPWIRE_NO_RESTART:-}" ] && [ "$os" = darwin ] &&
    command -v launchctl >/dev/null 2>&1 &&
    svc=$(launchctl print "gui/$(id -u)/com.flopwire.agent" 2>/dev/null); then
    program=$(launchd_field "$svc" "program")
    plist=$(launchd_field "$svc" "path")
    props=$(launchd_field "$svc" "properties")
    if [ -z "$program" ] || [ "$program" = "$dir/flopwire" ]; then
      restart_launchd "$plist" "$props"
    else
      plist_hint="<plist>"
      [ -n "$plist" ] && plist_hint=$(shell_quote "$plist")
      printf 'the device agent (launchd com.flopwire.agent) runs %s, not the binary just installed; point its plist at %s/flopwire and run launchctl bootout gui/%s/com.flopwire.agent && launchctl bootstrap gui/%s %s\n' "$program" "$dir" "$(id -u)" "$(id -u)" "$plist_hint"
    fi
  fi
}

# Everything above is a definition, so a truncated download runs nothing.
main "$@"
