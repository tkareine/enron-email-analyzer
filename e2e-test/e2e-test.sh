#!/usr/bin/env bash
#
# End-to-end test: runs the app and Postgres with Docker Compose,
# analyzes a small archive over HTTP, and checks the results.
#
# Requires Docker Compose, curl, and jq.

set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

readonly ARCHIVE=e2e-test-re-archive-v1.tar.gz
readonly ANALYSIS_TIMEOUT_SECS=30

# Set the project name explicitly, because the COMPOSE_PROJECT_NAME
# environment variable would take precedence over the name in the file,
# and the cleanup could then remove the containers of another project.
do_docker_compose() {
    docker compose \
        --project-name enron-email-analyzer-e2e-test \
        --file compose.yaml \
        --file e2e-test/compose.e2e-test.yaml \
        "$@"
}

remove_docker_containers() {
    do_docker_compose down --volumes --remove-orphans
}

do_curl() {
    curl --silent --show-error --fail-with-body --max-time 5 "$@"
}

fail() {
    echo "FAIL: $*" >&2
    exit 1
}

# assert_json DESCRIPTION EXPECTED ACTUAL
assert_json() {
    diff -u <(jq --sort-keys . <<<"$2") <(jq --sort-keys . <<<"$3") >&2 || fail "$1: expected (-) differs from actual (+)"
    echo "ok: $1"
}

cleanup() {
    local original_exit_status=$?
    trap - EXIT
    if ((original_exit_status != 0)); then
        do_docker_compose logs >&2 || true
    fi
    remove_docker_containers || true
    exit "$original_exit_status"
}

trap cleanup EXIT

# An earlier run may have been killed before its cleanup
remove_docker_containers

do_docker_compose up --build --detach

base_url="http://$(do_docker_compose port analyzer-api 8080)"

do_curl --retry 30 --retry-delay 1 --retry-all-errors "$base_url/health/ready" >/dev/null || fail "API is not ready"

echo "ok: API is ready at $base_url"

actual_start_response="$(do_curl --json "{\"filename\": \"$ARCHIVE\"}" "$base_url/start")" || fail "POST /start: $actual_start_response"
analysis_id="$(jq --exit-status --raw-output .id <<<"$actual_start_response")" || fail "POST /start: no id in response: $actual_start_response"

read -r -d '' expected_start_response <<END || true
{
  "id": "$analysis_id",
  "filename": "$ARCHIVE",
  "analysis_state": "ANALYZING"
}
END

assert_json "POST /start starts the analysis" "$expected_start_response" "$actual_start_response"

deadline=$((SECONDS + ANALYSIS_TIMEOUT_SECS))

while true; do
    actual_status_response="$(do_curl "$base_url/status?analysis_id=$analysis_id")" || fail "GET /status: $actual_status_response"
    state="$(jq --raw-output '.analyses[0].analysis_state' <<<"$actual_status_response")"
    [[ "$state" == ANALYZING ]] || break
    ((SECONDS < deadline)) || fail "analysis not finished in ${ANALYSIS_TIMEOUT_SECS}s: $actual_status_response"
    sleep 0.1
done

read -r -d '' expected_status_response_without_times <<END || true
{
  "analyses": [
    {
      "id": "$analysis_id",
      "filename": "$ARCHIVE",
      "analysis_state": "COMPLETED",
      "messages_processed": 7,
      "messages_skipped": 0,
      "error": null
    }
  ]
}
END

assert_json \
    "GET /status shows the completed analysis" \
    "$expected_status_response_without_times" \
    "$(jq 'del(.analyses[] | .created_at, .finished_at)' <<<"$actual_status_response")"

actual_top_senders_response="$(do_curl "$base_url/top-senders?analysis_id=$analysis_id")" || fail "GET /top-senders: $actual_top_senders_response"

read -r -d '' expected_top_senders_response <<END || true
{
  "analysis_id": "$analysis_id",
  "filename": "$ARCHIVE",
  "senders": [
    {"sender": "ada@re.invalid", "message_count": 3},
    {"sender": "albert@umbrella.invalid", "message_count": 3},
    {"sender": "ashley@re.invalid", "message_count": 1}
  ]
}
END

assert_json "GET /top-senders ranks the senders" "$expected_top_senders_response" "$actual_top_senders_response"

echo "PASS"
