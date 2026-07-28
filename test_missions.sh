#!/usr/bin/env bash
#
# test_missions.sh — Mission Control demonstration suite
#
# Orchestrates three scenarios against the docker compose stack:
#   1. Single Mission Flow      : submit → QUEUED → COMPLETED/FAILED
#   2. Concurrency Test         : burst of missions processed in parallel
#   3. Auth & Rotation Test     : token expires, worker rotates, missions continue
#
# Usage:
#   ./test_missions.sh                # run all tests (starts the stack if needed)
#   SKIP_COMPOSE_UP=1 ./test_missions.sh   # assume stack is already running
#
# Exits non-zero if any scenario fails.
#
# Dependencies: bash, curl, docker compose. (No jq required.)

set -uo pipefail

# ─── Configuration ────────────────────────────────────────────────────────────

BASE_URL="${BASE_URL:-http://localhost:8080}"
COMPOSE="${COMPOSE:-docker compose}"
TOKEN_TTL_SECONDS="${TOKEN_TTL_SECONDS:-30}"

STARTUP_TIMEOUT=60        # seconds to wait for the Commander API to come up
MISSION_TIMEOUT=45        # seconds to wait for a single mission to finish
CONCURRENT_MISSIONS=100   # burst size for the concurrency test
POLL_INTERVAL=1           # seconds between status polls

# Must match docker-compose.yml + soldier's env. Used to size the
# concurrency budget dynamically.
SOLDIER_COUNT="${SOLDIER_COUNT:-3}"
SOLDIER_WORKER_POOL="${SOLDIER_WORKER_POOL:-4}"
MAX_DELAY_SECONDS="${MAX_DELAY_SECONDS:-15}"

# ─── Pretty printing ──────────────────────────────────────────────────────────

RED=$'\033[0;31m'; GREEN=$'\033[0;32m'; YELLOW=$'\033[0;33m'
BLUE=$'\033[0;34m'; BOLD=$'\033[1m'; NC=$'\033[0m'

PASS_COUNT=0
FAIL_COUNT=0

# Test 2 writes the concurrency-scenario outcome distribution here so the
# summary can distinguish "assertions that failed" from "missions that
# ended in FAILED status" — the two are easy to confuse.
CONCURRENCY_COMPLETED=0
CONCURRENCY_FAILED=0

header()  { printf '\n%s%s══ %s ══%s\n' "$BOLD" "$BLUE" "$1" "$NC"; }
info()    { printf '   %s\n' "$1"; }
pass()    { printf '   %s✔ PASS%s %s\n' "$GREEN" "$NC" "$1"; PASS_COUNT=$((PASS_COUNT + 1)); }
fail()    { printf '   %s✘ FAIL%s %s\n' "$RED" "$NC" "$1"; FAIL_COUNT=$((FAIL_COUNT + 1)); }
warn()    { printf '   %s⚠%s %s\n' "$YELLOW" "$NC" "$1"; }

# ─── JSON helpers (grep/sed only — no jq dependency) ──────────────────────────

json_field() {
    # json_field <field_name>  : extracts a string field value from JSON on stdin
    sed -nE "s/.*\"$1\"[[:space:]]*:[[:space:]]*\"([^\"]+)\".*/\1/p" | head -n1
}

# ─── API helpers ──────────────────────────────────────────────────────────────

submit_mission() {
    # submit_mission <objective>  →  prints "<http_code>|<body>"
    local objective="$1"
    local response
    response=$(curl -s -w '\n%{http_code}' -X POST "$BASE_URL/missions" \
        -H "Content-Type: application/json" \
        -d "{\"objective\": \"$objective\", \"priority\": \"HIGH\"}")
    local http_code body
    http_code=$(printf '%s' "$response" | tail -n1)
    body=$(printf '%s' "$response" | sed '$d')
    printf '%s|%s' "$http_code" "$body"
}

get_mission_status() {
    # get_mission_status <mission_id>  →  prints status string (e.g. COMPLETED)
    curl -s "$BASE_URL/missions/$1" | json_field "status"
}

wait_for_terminal_status() {
    # wait_for_terminal_status <mission_id> <timeout_seconds>
    # → prints final status; returns 1 on timeout
    local mission_id="$1" timeout="$2" elapsed=0 status=""
    while [ "$elapsed" -lt "$timeout" ]; do
        status=$(get_mission_status "$mission_id")
        case "$status" in
            COMPLETED|FAILED) printf '%s' "$status"; return 0 ;;
        esac
        sleep "$POLL_INTERVAL"
        elapsed=$((elapsed + POLL_INTERVAL))
    done
    printf '%s' "${status:-UNKNOWN}"
    return 1
}

# ─── Stack management ─────────────────────────────────────────────────────────

start_stack() {
    if [ "${SKIP_COMPOSE_UP:-0}" = "1" ]; then
        info "SKIP_COMPOSE_UP=1 — assuming the stack is already running."
        return
    fi
    info "Starting the stack: $COMPOSE up --build -d"
    $COMPOSE up --build -d
}

wait_for_commander() {
    info "Waiting for the Commander API at $BASE_URL (timeout ${STARTUP_TIMEOUT}s)…"
    local elapsed=0
    while [ "$elapsed" -lt "$STARTUP_TIMEOUT" ]; do
        # Any HTTP response (even 404) means the server is up.
        if curl -s -o /dev/null "$BASE_URL/missions/healthcheck-probe"; then
            info "Commander is up (after ${elapsed}s)."
            return 0
        fi
        sleep 2
        elapsed=$((elapsed + 2))
    done
    printf '%sCommander did not become ready within %ss. Aborting.%s\n' "$RED" "$STARTUP_TIMEOUT" "$NC"
    $COMPOSE ps || true
    exit 1
}

# ─── Test 1: Single Mission Flow ──────────────────────────────────────────────

test_single_mission_flow() {
    header "Test 1 — Single Mission Flow"

    local result http_code body mission_id initial_status final_status
    result=$(submit_mission "Secure the bridge")
    http_code="${result%%|*}"
    body="${result#*|}"

    if [ "$http_code" = "202" ]; then
        pass "POST /missions returned 202 Accepted"
    else
        fail "POST /missions returned HTTP $http_code (expected 202). Body: $body"
        return
    fi

    mission_id=$(printf '%s' "$body" | json_field "mission_id")
    if [ -n "$mission_id" ]; then
        pass "Received mission_id: $mission_id"
    else
        fail "Response did not contain a mission_id. Body: $body"
        return
    fi

    initial_status=$(printf '%s' "$body" | json_field "status")
    if [ "$initial_status" = "QUEUED" ]; then
        pass "Initial status is QUEUED"
    else
        fail "Initial status was '$initial_status' (expected QUEUED)"
    fi

    info "Tracking mission to a terminal state (timeout ${MISSION_TIMEOUT}s)…"
    if final_status=$(wait_for_terminal_status "$mission_id" "$MISSION_TIMEOUT"); then
        pass "Mission reached terminal state: $final_status"
    else
        fail "Mission did not reach COMPLETED/FAILED within ${MISSION_TIMEOUT}s (last: $final_status)"
    fi
}

# ─── Test 2: Concurrency ──────────────────────────────────────────────────────

test_concurrency() {
    header "Test 2 — Concurrency ($CONCURRENT_MISSIONS missions in rapid succession)"

    # Submit the burst in parallel — sequential curl would take tens of
    # seconds just to send them, distorting the "rapid succession" premise.
    local tmpdir
    tmpdir=$(mktemp -d)
    local i
    for i in $(seq 1 "$CONCURRENT_MISSIONS"); do
        (submit_mission "Concurrent op #$i" > "$tmpdir/resp-$i") &
    done
    wait

    local mission_ids=() result body mission_id
    for i in $(seq 1 "$CONCURRENT_MISSIONS"); do
        result=$(cat "$tmpdir/resp-$i")
        body="${result#*|}"
        mission_id=$(printf '%s' "$body" | json_field "mission_id")
        if [ -z "$mission_id" ]; then
            fail "Burst submission #$i failed. Body: $body"
            rm -rf "$tmpdir"
            return
        fi
        mission_ids+=("$mission_id")
    done
    rm -rf "$tmpdir"
    pass "Submitted $CONCURRENT_MISSIONS missions in rapid succession"

    # Dynamic budget: with N missions, W total worker slots, and up to
    # MAX_DELAY_SECONDS per mission, the theoretical worst case is
    # ceil(N/W) * MAX_DELAY_SECONDS. We add a 30s buffer for the ramp-up
    # and any token-rotation stalls.
    local total_workers=$((SOLDIER_COUNT * SOLDIER_WORKER_POOL))
    local batches=$(( (CONCURRENT_MISSIONS + total_workers - 1) / total_workers ))
    local overall_timeout=$(( batches * MAX_DELAY_SECONDS + 30 ))
    info "Overall budget: ${overall_timeout}s (ceil($CONCURRENT_MISSIONS/$total_workers)×${MAX_DELAY_SECONDS}s + 30s buffer)"
    info "Observing worker concurrency and outcome distribution…"

    local max_in_progress=0 elapsed=0 in_progress completed failed status id
    while [ "$elapsed" -lt "$overall_timeout" ]; do
        in_progress=0; completed=0; failed=0
        for id in "${mission_ids[@]}"; do
            status=$(get_mission_status "$id")
            case "$status" in
                IN_PROGRESS) in_progress=$((in_progress + 1)) ;;
                COMPLETED)   completed=$((completed + 1)) ;;
                FAILED)      failed=$((failed + 1)) ;;
            esac
        done
        [ "$in_progress" -gt "$max_in_progress" ] && max_in_progress=$in_progress
        [ "$((completed + failed))" -eq "$CONCURRENT_MISSIONS" ] && break
        sleep "$POLL_INTERVAL"
        elapsed=$((elapsed + POLL_INTERVAL))
    done

    local terminal=$((completed + failed))

    if [ "$max_in_progress" -ge 2 ]; then
        pass "Observed up to $max_in_progress missions IN_PROGRESS simultaneously — concurrent processing confirmed"
    else
        fail "Never observed >1 mission IN_PROGRESS at once — processing appears sequential"
    fi

    if [ "$terminal" -eq "$CONCURRENT_MISSIONS" ]; then
        pass "All $CONCURRENT_MISSIONS missions reached a terminal state in ${elapsed}s"
    else
        fail "Only $terminal/$CONCURRENT_MISSIONS missions finished within ${overall_timeout}s"
        return
    fi

    # Outcome distribution — SUCCESS_PROBABILITY defaults to 0.9, so out
    # of 100 missions we expect ≈10 FAILED. The tight assertion is a wide
    # binomial band [3, 20], which is ~99.99% coverage around a
    # binomial(100, 0.1) distribution. That's loose enough not to flake
    # on legitimate variance but tight enough to catch a broken
    # success/failure path (e.g. probability constant flipped).
    local pct=$(( failed * 100 / CONCURRENT_MISSIONS ))
    info "Outcome distribution: COMPLETED=$completed FAILED=$failed (${pct}% failure rate; spec target ≈10%)"

    # Publish for the summary block.
    CONCURRENCY_COMPLETED=$completed
    CONCURRENCY_FAILED=$failed

    local lo=3 hi=20
    if [ "$failed" -ge "$lo" ] && [ "$failed" -le "$hi" ]; then
        pass "Failure count $failed is within the expected [$lo, $hi] band for ~10% failure rate"
    else
        fail "Failure count $failed is outside the expected [$lo, $hi] band — check SUCCESS_PROBABILITY or the failure branch"
    fi
}

# ─── Test 3: Authentication & Token Rotation ──────────────────────────────────

test_auth_rotation() {
    header "Test 3 — Authentication & Token Rotation (TTL: ${TOKEN_TTL_SECONDS}s)"

    # Submit a pre-rotation mission so workers are demonstrably active
    # both before and after the token expires.
    local result body pre_id post_id final_status
    result=$(submit_mission "Pre-rotation recon")
    body="${result#*|}"
    pre_id=$(printf '%s' "$body" | json_field "mission_id")
    if [ -n "$pre_id" ]; then
        pass "Pre-rotation mission submitted: $pre_id"
    else
        fail "Pre-rotation submission failed. Body: $body"
        return
    fi

    local wait_time=$((TOKEN_TTL_SECONDS + 5))
    info "Waiting ${wait_time}s for the soldier token to expire and rotate…"
    sleep "$wait_time"

    # Post-rotation missions must still be processed successfully.
    result=$(submit_mission "Post-rotation strike")
    body="${result#*|}"
    post_id=$(printf '%s' "$body" | json_field "mission_id")
    if [ -n "$post_id" ]; then
        pass "Post-rotation mission submitted: $post_id"
    else
        fail "Post-rotation submission failed. Body: $body"
        return
    fi

    info "Tracking post-rotation mission to a terminal state…"
    if final_status=$(wait_for_terminal_status "$post_id" "$MISSION_TIMEOUT"); then
        pass "Post-rotation mission processed successfully: $final_status — no interruption from token expiry"
    else
        fail "Post-rotation mission stalled (last status: $final_status) — worker may not have re-authenticated"
    fi

    # Verify rotation is visible in the logs of BOTH services, as required.
    info "Checking service logs for rotation evidence…"
    local soldier_logs commander_logs
    soldier_logs=$($COMPOSE logs soldier 2>/dev/null || true)
    commander_logs=$($COMPOSE logs commander 2>/dev/null || true)

    if printf '%s' "$soldier_logs" | grep -qiE "token (rotated|refreshed|renewed)"; then
        pass "Soldier logs show token rotation"
    else
        fail "No token rotation entries found in soldier logs"
    fi

    local issued_count
    issued_count=$(printf '%s' "$commander_logs" | grep -ciE "token issued" || true)
    if [ "${issued_count:-0}" -ge 2 ]; then
        pass "Commander logs show $issued_count token issuances (initial + rotation)"
    else
        fail "Commander logs show fewer than 2 token issuances (found: ${issued_count:-0})"
    fi
}

# ─── Test 4: Negative Paths (API rejection behaviour) ────────────────────────

# assert_status <label> <expected_code> <curl-args...>
# Runs curl silently, captures the HTTP status, and pass/fail based on match.
assert_status() {
    local label="$1" expected="$2"
    shift 2
    local actual
    actual=$(curl -s -o /dev/null -w '%{http_code}' "$@")
    if [ "$actual" = "$expected" ]; then
        pass "[$expected] $label"
    else
        fail "[$expected≠$actual] $label"
    fi
}

test_negative_paths() {
    header "Test 4 — Negative Paths (API rejection behaviour)"
    info "Verifying that malformed requests, unauthorized calls, and unknown routes are correctly rejected."

    # POST /missions — bad bodies must return 400
    assert_status "POST /missions with malformed JSON body → 400" 400 \
        -X POST "$BASE_URL/missions" -H 'Content-Type: application/json' -d '{"objective":'
    assert_status "POST /missions with empty body → 400" 400 \
        -X POST "$BASE_URL/missions" -H 'Content-Type: application/json' -d ''
    assert_status "POST /missions with neither name nor objective → 400" 400 \
        -X POST "$BASE_URL/missions" -H 'Content-Type: application/json' -d '{"priority":"HIGH"}'
    assert_status "POST /missions with a JSON array (wrong shape) → 400" 400 \
        -X POST "$BASE_URL/missions" -H 'Content-Type: application/json' -d '[1,2,3]'

    # GET /missions/{id} — unknown mission must return 404
    assert_status "GET /missions/<unknown-uuid> → 404" 404 \
        "$BASE_URL/missions/00000000-0000-0000-0000-000000000000"

    # POST /auth/token — bad body / bad credentials
    assert_status "POST /auth/token with wrong bootstrap_secret → 401" 401 \
        -X POST "$BASE_URL/auth/token" -H 'Content-Type: application/json' \
        -d '{"soldier_id":"attacker","bootstrap_secret":"WRONG"}'
    assert_status "POST /auth/token with empty soldier_id → 400" 400 \
        -X POST "$BASE_URL/auth/token" -H 'Content-Type: application/json' \
        -d '{"soldier_id":"","bootstrap_secret":"anything"}'
    assert_status "POST /auth/token with malformed JSON → 400" 400 \
        -X POST "$BASE_URL/auth/token" -H 'Content-Type: application/json' -d '{"soldier_id":'

    # Routing rejections — wrong method or unknown path
    assert_status "GET /missions (missing {id}) → 405" 405 \
        "$BASE_URL/missions"
    assert_status "DELETE /missions → 405" 405 \
        -X DELETE "$BASE_URL/missions"
    assert_status "GET /nonexistent-route → 404" 404 \
        "$BASE_URL/nonexistent-route"

    info "11 negative-path scenarios asserted. The system should never accept these — a PASS here means the correct rejection code was returned."
}

# ─── Main ─────────────────────────────────────────────────────────────────────

main() {
    printf '%s%s╔════════════════════════════════════════╗%s\n' "$BOLD" "$BLUE" "$NC"
    printf '%s%s║   Mission Control — Test Suite         ║%s\n' "$BOLD" "$BLUE" "$NC"
    printf '%s%s╚════════════════════════════════════════╝%s\n' "$BOLD" "$BLUE" "$NC"

    start_stack
    wait_for_commander

    test_single_mission_flow
    test_concurrency
    test_auth_rotation
    test_negative_paths

    header "Summary"
    printf '   %sSuite assertions:%s   %s%d passed%s, %s%d failed%s\n' \
        "$BOLD" "$NC" \
        "$GREEN" "$PASS_COUNT" "$NC" \
        "$RED" "$FAIL_COUNT" "$NC"
    printf '   %sMission outcomes (Test 2):%s   %s%d COMPLETED%s, %s%d FAILED%s   (spec target ≈10%% FAILED)\n' \
        "$BOLD" "$NC" \
        "$GREEN" "$CONCURRENCY_COMPLETED" "$NC" \
        "$YELLOW" "$CONCURRENCY_FAILED" "$NC"

    if [ "$FAIL_COUNT" -gt 0 ]; then
        printf '\n%sMISSION DEBRIEF: some checks failed.%s\n' "$RED" "$NC"
        exit 1
    fi
    printf '\n%sMISSION ACCOMPLISHED: all checks passed.%s\n' "$GREEN" "$NC"
    exit 0
}

main "$@"