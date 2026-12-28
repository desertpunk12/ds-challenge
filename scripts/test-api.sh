#!/usr/bin/env bash
set -euo pipefail

base_url="${BASE_URL:-http://localhost:8080}"
last_response=""

command -v curl >/dev/null 2>&1 || {
  echo "curl is required" >&2
  exit 1
}

print_command() {
  printf '$'
  printf ' %q' "$@"
  printf '\n'
}

run_curl() {
  local -a curl_args=(-sS -i "$@")
  local response_file

  echo
  print_command curl "${curl_args[@]}"
  echo "--- raw response ---"

  response_file=$(mktemp)
  if ! curl "${curl_args[@]}" -o "$response_file"; then
    rm -f "$response_file"
    echo "curl request failed" >&2
    exit 1
  fi

  cat "$response_file"
  printf '\n'
  last_response=$(cat "$response_file")
  rm -f "$response_file"
}

run_curl "$base_url/health"
run_curl "$base_url/todos"
run_curl -X POST "$base_url/todos" \
  -H 'Content-Type: application/json' \
  -d '{"title":"Bash smoke test","completed":false}'

if [[ "$last_response" =~ \"id\":\"([^\"]+)\" ]]; then
  todo_id="${BASH_REMATCH[1]}"
else
  echo "Could not find the created todo id in the POST response" >&2
  exit 1
fi

run_curl -X PUT "$base_url/todos/$todo_id" \
  -H 'Content-Type: application/json' \
  -d '{"title":"Bash smoke test updated","completed":true}'
run_curl "$base_url/todos"
run_curl -X DELETE "$base_url/todos/$todo_id"
run_curl "$base_url/todos"
