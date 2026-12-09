#!/usr/bin/env bash
# Runs the PAM module tests against a fake agent. Test-only.
# usage: run_tests.sh PATH_TO_test_request_BINARY
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
BIN=${1:?usage: run_tests.sh PATH_TO_test_request_BINARY}
PY=${PYTHON:-python3}
TMP=$(mktemp -d)
SERVER_PID=""
PASS=0
FAIL=0

cleanup() {
  stop_server
  rm -rf "$TMP"
}
trap cleanup EXIT

stop_server() {
  if [ -n "$SERVER_PID" ]; then
    kill "$SERVER_PID" 2>/dev/null
    wait "$SERVER_PID" 2>/dev/null
    SERVER_PID=""
  fi
}

# start_server BEHAVIOUR -> sets SOCK and LOG
start_server() {
  stop_server
  SOCK="$TMP/pam.sock"
  LOG="$TMP/requests.log"
  rm -f "$SOCK" "$LOG"
  : >"$LOG"
  "$PY" -I "$HERE/fake_agent.py" "$SOCK" "$1" "$LOG" &
  SERVER_PID=$!
  local i
  for i in $(seq 1 100); do
    [ -S "$SOCK" ] && return 0
    sleep 0.05
  done
  echo "fake agent did not start" >&2
  exit 1
}

check() { # check NAME CONDITION-RESULT(0=ok) [DETAIL]
  if [ "$2" -eq 0 ]; then
    PASS=$((PASS + 1))
    printf 'ok   %s\n' "$1"
  else
    FAIL=$((FAIL + 1))
    printf 'FAIL %s %s\n' "$1" "${3:-}"
  fi
}

field() { # field NAME LINE -> value of NAME=value (up to next space, or [..] for reply)
  case "$1" in
    reply) printf '%s\n' "$2" | sed -n 's/.*reply=\[\(.*\)\]$/\1/p' ;;
    *) printf '%s\n' "$2" | tr ' ' '\n' | sed -n "s/^$1=//p" | head -n1 ;;
  esac
}

# expect_req NAME BEHAVIOUR TIMEOUT USER UIDDELTA EXPECTED_RC MIN_MS MAX_MS [REPLY]
expect_req() {
  local name=$1 beh=$2 to=$3 user=$4 delta=$5 rc_exp=$6 min=$7 max=$8 reply_exp=${9-}
  start_server "$beh"
  local out rc ms reply
  out=$("$BIN" req "$SOCK" "$to" "$user" "$delta" 2>/dev/null)
  rc=$(field rc "$out"); ms=$(field ms "$out"); reply=$(field reply "$out")
  local ok=0
  [ "$rc" = "$rc_exp" ] || ok=1
  [ -n "$ms" ] && [ "$ms" -ge "$min" ] && [ "$ms" -le "$max" ] || ok=1
  if [ -n "${9+x}" ] && [ "$reply" != "$reply_exp" ]; then ok=1; fi
  check "$name" "$ok" "(got: $out)"
}

echo "== unit tests"
"$BIN" unit
check "unit assertions" $?

USER_NAME=$(id -un)

echo "== ll_request() against a fake agent"
LL_OK=0; LL_DENY=1; LL_UNAVAIL=2

expect_req "OK reply"                     ok            5 "$USER_NAME" 0 $LL_OK      0 1500 "OK"
grep -qx "UNLOCK $USER_NAME 5" "$LOG"
check "request line is 'UNLOCK <user> <timeout>'" $? "(log: $(cat "$LOG"))"

expect_req "DENY with reason"             deny          5 "$USER_NAME" 0 $LL_DENY    0 1500 "DENY phone refused"
expect_req "bare DENY"                    deny-bare     5 "$USER_NAME" 0 $LL_DENY    0 1500 "DENY"
expect_req "UNAVAILABLE reply"            unavailable   5 "$USER_NAME" 0 $LL_UNAVAIL 0 1500 "UNAVAILABLE no phone connected"
expect_req "reply split across packets"   split         5 "$USER_NAME" 0 $LL_OK      500 2500 "OK"
expect_req "CRLF line ending"             crlf          5 "$USER_NAME" 0 $LL_OK      0 1500 "OK"
expect_req "bytes after the first line ignored" ok-with-junk 5 "$USER_NAME" 0 $LL_OK 0 1500 "OK"
expect_req "OKAY is not OK"               okx           5 "$USER_NAME" 0 $LL_UNAVAIL 0 1500 "OKAY"
expect_req "NUL byte in reply rejected"   nul           5 "$USER_NAME" 0 $LL_UNAVAIL 0 1500
expect_req "over-long reply rejected"     garbage-long  5 "$USER_NAME" 0 $LL_UNAVAIL 0 1500 "reply line too long"
expect_req "server closes without reply"  close         5 "$USER_NAME" 0 $LL_UNAVAIL 0 1500
expect_req "peer uid mismatch"            ok            5 "$USER_NAME" 1 $LL_UNAVAIL 0 1500 "peer uid mismatch"
grep -q . "$LOG" && check "mismatching peer receives no request" 1 || check "mismatching peer receives no request" 0
expect_req "user name with space refused" ok            5 "bad user"   0 $LL_UNAVAIL 0 1500 "invalid user name"
expect_req "user name with newline refused" ok          5 "$(printf 'a\nb')" 0 $LL_UNAVAIL 0 1500 "invalid user name"

echo "== timeouts (these take a few seconds)"
# timeout=1: wait is bounded by timeout + 1 s margin, never more than timeout + 2 s.
expect_req "silent server, timeout=1"     silent        1 "$USER_NAME" 0 $LL_UNAVAIL 1000 2900
expect_req "silent server, timeout=0 clamps to 1" silent 0 "$USER_NAME" 0 $LL_UNAVAIL 1000 2900
expect_req "byte-dripping server cannot stretch the wait" drip 1 "$USER_NAME" 0 $LL_UNAVAIL 1000 2900

echo "== connection failures"
stop_server
out=$("$BIN" req "$TMP/does-not-exist.sock" 5 "$USER_NAME" 0 2>/dev/null)
[ "$(field rc "$out")" = "$LL_UNAVAIL" ] && [ "$(field ms "$out")" -lt 1000 ]
check "missing socket is UNAVAIL and immediate" $? "(got: $out)"

# stale socket file: bound once, then the server is gone
"$PY" -I -c '
import socket, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.bind(sys.argv[1])
s.close()
' "$TMP/stale.sock"
out=$("$BIN" req "$TMP/stale.sock" 5 "$USER_NAME" 0 2>/dev/null)
[ "$(field rc "$out")" = "$LL_UNAVAIL" ] && [ "$(field ms "$out")" -lt 1000 ]
check "stale socket file is UNAVAIL and immediate" $? "(got: $out)"

echo "== pam_sm_authenticate() through the PAM entry point"
PAM_SUCCESS=0; PAM_AUTH_ERR=7; PAM_AUTHINFO_UNAVAIL=9

expect_pam() { # NAME BEHAVIOUR TIMEOUT EXPECTED [USER]
  start_server "$2"
  local out
  out=$("$BIN" auth "$SOCK" "$3" ${5:+"$5"} 2>"$TMP/stderr.txt")
  [ "$(field pam "$out")" = "$4" ]
  check "$1" $? "(got: $out)"
}
expect_pam "pam: OK -> PAM_SUCCESS"                ok          5 $PAM_SUCCESS
expect_pam "pam: DENY -> PAM_AUTH_ERR"             deny        5 $PAM_AUTH_ERR
expect_pam "pam: UNAVAILABLE -> PAM_AUTHINFO_UNAVAIL" unavailable 5 $PAM_AUTHINFO_UNAVAIL
grep -q 'syslog\[4\].*unavailable' "$TMP/stderr.txt"
check "pam: failure is logged at LOG_WARNING" $? "(stderr: $(cat "$TMP/stderr.txt"))"
expect_pam "pam: unknown user -> PAM_AUTHINFO_UNAVAIL" ok      5 $PAM_AUTHINFO_UNAVAIL no-such-user-laptoplink
expect_pam "pam: bad user name -> PAM_AUTHINFO_UNAVAIL" ok     5 $PAM_AUTHINFO_UNAVAIL "bad user"

start_server silent
out=$("$BIN" auth "$SOCK" 1 2>/dev/null)
ms=$(field ms "$out")
[ "$(field pam "$out")" = "$PAM_AUTHINFO_UNAVAIL" ] && [ "$ms" -ge 1000 ] && [ "$ms" -le 2900 ]
check "pam: silent agent with timeout=1 -> UNAVAIL within 3 s" $? "(got: $out)"

echo
echo "passed: $PASS  failed: $FAIL"
[ "$FAIL" -eq 0 ]
