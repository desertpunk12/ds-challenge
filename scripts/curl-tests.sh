#!/usr/bin/env bash
set -uo pipefail

base_url="${BASE_URL:-http://localhost:8080}"
todo_id=''
deleted_id=''
failed=0
skipped=0
status=''
body=''

command -v curl >/dev/null 2>&1 || {
  echo "curl is required" >&2
  exit 1
}

cleanup() {
  if [[ -n "$todo_id" ]]; then
    curl -sS -o /dev/null -X DELETE "$base_url/todos/$todo_id" || true
  fi
}
trap cleanup EXIT

print_command() {
  local arg
  printf '$ curl'
  for arg in "$@"; do
    case "$arg" in
      *[[:space:]]* | *\'* | *\"*) printf " '%s'" "${arg//\'/\'\\\'\'}" ;;
      *) printf ' %s' "$arg" ;;
    esac
  done
  printf '\n'
}

request() {
  local method=$1 path=$2 data=${3-} ctype=${4:-application/json}
  local -a args=()
  if [[ "$method" != GET ]]; then
    args+=(-X "$method")
  fi
  args+=("$base_url$path")
  if [[ $# -ge 3 ]]; then
    args+=(-H "Content-Type: $ctype" -d "$data")
  fi

  echo
  print_command "${args[@]}"

  local output
  if ! output=$(curl -sS -w '\n%{http_code}' "${args[@]}"); then
    status=000
    body='curl request failed'
    printf '%s\n' "$body"
    return
  fi
  status=${output##*$'\n'}
  body=${output%$'\n'*}
  if [[ -n "$body" ]]; then
    printf '%s\n' "$body"
  else
    printf '(no body)\n'
  fi
}

report() {
  local result=$1 name=$2 detail=${3-}
  case "$result" in
    PASS) return ;;
    FAIL) failed=$((failed + 1)) ;;
    SKIP) skipped=$((skipped + 1)) ;;
  esac
  printf '%-4s %s\n' "$result" "$name"
  if [[ -n "$detail" ]]; then
    printf '       %s\n' "$detail"
  fi
}

assert_status() {
  local name=$1 expected=$2
  if [[ "$status" == "$expected" ]]; then
    report PASS "$name"
  else
    report FAIL "$name" "expected HTTP $expected, got $status"
  fi
}

assert_contains() {
  local name=$1 needle=$2
  if [[ "$body" == *"$needle"* ]]; then
    report PASS "$name"
  else
    report FAIL "$name" "expected the body to contain \"$needle\""
  fi
}

assert_not_contains() {
  local name=$1 needle=$2
  if [[ "$body" != *"$needle"* ]]; then
    report PASS "$name"
  else
    report FAIL "$name" "expected the body not to contain \"$needle\""
  fi
}

request GET /health
assert_status "GET /health returns 200" 200
assert_contains "GET /health reports ready" '"status":"ready"'

request GET /health/live
assert_status "GET /health/live returns 200" 200
assert_contains "GET /health/live reports live" '"status":"live"'

request GET /health/ready
assert_status "GET /health/ready returns 200" 200

request GET /todos
assert_status "GET /todos returns 200" 200

request POST /todos '{"title":"curl-tests.sh","completed":false}'
assert_status "POST /todos creates a todo (201)" 201
if [[ "$body" =~ \"id\":\"([^\"]+)\" ]]; then
  todo_id=${BASH_REMATCH[1]}
fi

request POST /todos '{"completed":true}'
assert_status "POST /todos without a title returns 400" 400
assert_contains "POST /todos without a title names the problem" '"title is required"'

request POST /todos '{"title":'
assert_status "POST /todos with invalid JSON returns 400" 400

request POST /todos '{"title":"x"}' text/plain
assert_status "POST /todos with text/plain returns 415" 415

if [[ -z "$todo_id" ]]; then
  report SKIP "todo lifecycle (list, update, delete)" "POST /todos did not return an id"
else
  request GET /todos
  assert_status "GET /todos still returns 200" 200
  assert_contains "GET /todos lists the created todo" "\"id\":\"$todo_id\""

  request PUT "/todos/$todo_id" '{"title":"curl-tests.sh updated","completed":true}'
  assert_status "PUT /todos/:id updates the todo (200)" 200
  assert_contains "PUT /todos/:id returns the new values" '"title":"curl-tests.sh updated","completed":true'

  request PUT "/todos/$todo_id" '{}'
  assert_status "PUT /todos/:id with an empty body returns 400" 400

  request PUT /todos/does-not-exist '{"completed":false}'
  assert_status "PUT /todos/:id for an unknown id returns 404" 404

  request DELETE "/todos/$todo_id"
  assert_status "DELETE /todos/:id deletes the todo (204)" 204
  deleted_id=$todo_id
  todo_id=''

  request DELETE "/todos/$deleted_id"
  assert_status "DELETE /todos/:id for an unknown id returns 404" 404

  request GET /todos
  assert_status "GET /todos still returns 200" 200
  assert_not_contains "GET /todos no longer lists the deleted todo" "\"id\":\"$deleted_id\""
fi

if (( failed > 0 )); then
  echo
  printf '%d failed, %d skipped\n' "$failed" "$skipped"
  exit 1
fi
