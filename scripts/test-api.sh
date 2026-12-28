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

records="${CONSISTENCY_RECORDS:-50}"
rounds="${CONSISTENCY_ROUNDS:-10}"
for value in "$records" "$rounds"; do
  [[ "$value" =~ ^[0-9]+$ ]] || {
    echo "CONSISTENCY_RECORDS and CONSISTENCY_ROUNDS must be non-negative integers" >&2
    exit 1
  }
done

expected=()

curl_api() {
  local body
  if ! body=$(curl -sSf "$@"); then
    echo "curl request failed: curl -sSf $*" >&2
    exit 1
  fi
  printf '%s' "$body"
}

todos_to_lines() {
  local body=$1 part id
  body=${body#'['}
  body=${body%']'}
  [[ -n "$body" ]] || return 0
  IFS='}' read -ra parts <<< "$body"
  for part in "${parts[@]}"; do
    [[ "$part" =~ \"id\":\"([^\"]+)\" ]] || continue
    id=${BASH_REMATCH[1]}
    [[ "$part" =~ \"title\":\"([^\"]*)\" ]] || continue
    printf '%s\t%s\n' "$id" "${BASH_REMATCH[1]}"
  done
}

expected_pairs() {
  printf '%s\n' "${expected[@]}" | LC_ALL=C sort
}

check_rounds() {
  local mode=$1 label r body bad failures=0
  for ((r = 1; r <= rounds; r++)); do
    body=$(curl_api "$base_url/todos")
    if [[ "$mode" == missing ]]; then
      bad=$(LC_ALL=C comm -23 <(expected_pairs) <(todos_to_lines "$body" | LC_ALL=C sort))
      label="missing"
    else
      bad=$(LC_ALL=C comm -12 <(expected_pairs) <(todos_to_lines "$body" | LC_ALL=C sort))
      label="still present"
    fi
    if [[ -z "$bad" ]]; then
      printf '  fetch %2d/%d: ok\n' "$r" "$rounds"
    else
      printf '  fetch %2d/%d: %d record(s) %s:\n' "$r" "$rounds" \
        "$(printf '%s' "$bad" | awk 'END { print NR }')" "$label"
      awk -F '\t' '{ printf "    %s  %s\n", $1, $2 }' <<< "$bad"
      failures=$((failures + 1))
    fi
  done
  (( failures == 0 ))
}

if (( records == 0 )); then
  echo
  echo "consistency check skipped (CONSISTENCY_RECORDS=0)"
else
  tag="$(date +%s)-$$"
  echo
  echo "consistency check: creating $records records"
  for ((i = 1; i <= records; i++)); do
    title="consistency $tag $i/$records"
    body=$(curl_api -X POST "$base_url/todos" \
      -H 'Content-Type: application/json' \
      -d "{\"title\":\"$title\",\"completed\":false}")
    [[ "$body" =~ \"id\":\"([^\"]+)\" ]] || {
      echo "Could not find the id in the POST response for record $i: $body" >&2
      exit 1
    }
    expected+=("${BASH_REMATCH[1]}"$'\t'"$title")
    printf '.'
  done
  echo " created $records records (tagged '$tag')"

  echo "fetching $rounds times; every fetch must return all $records records"
  if ! check_rounds missing; then
    echo "consistency check FAILED after creation; the records tagged '$tag' were left in place for inspection" >&2
    exit 1
  fi

  echo "deleting all $records records"
  for line in "${expected[@]}"; do
    curl_api -X DELETE "$base_url/todos/${line%%$'\t'*}" >/dev/null
    printf '.'
  done
  echo " deleted"

  echo "fetching $rounds times; no fetch may return any of them"
  if ! check_rounds returned; then
    echo "consistency check FAILED after deletion; some records tagged '$tag' are still visible" >&2
    exit 1
  fi
  echo "consistency check passed"
fi
