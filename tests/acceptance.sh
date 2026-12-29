#!/usr/bin/env bash
# Runs every acceptance test against a bloodkeep executable:
#   tests/acceptance.sh path/to/bloodkeep [FILTER]
# FILTER runs only the tests whose names contain it.
# Works with Bash 3.2 (macOS) and Git Bash (Windows).
set -u

if [ $# -lt 1 ] || [ $# -gt 2 ]; then
  echo "usage: tests/acceptance.sh path/to/bloodkeep [FILTER]" >&2
  exit 2
fi
if [ ! -f "$1" ] || [ ! -x "$1" ]; then
  echo "not an executable: $1" >&2
  exit 2
fi
BLOODKEEP=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
filter=${2:-}

here=$(cd "$(dirname "$0")" && pwd)
. "$here/acceptance/lib.sh"
for file in "$here"/acceptance/*_test.sh; do . "$file"; done

root=$(mktemp -d "${TMPDIR:-/tmp}/bloodkeep-tests.XXXXXX") || exit 1
trap 'rm -rf "$root"' EXIT
isolate_git "$root"
build_fake_agent "$root" "$here/acceptance" || exit 1
hide_real_claude || exit 1

passed=0
failed=0
for name in $(compgen -A function test_); do
  case $name in *"$filter"*) ;; *) continue ;; esac
  mkdir "$root/$name"
  # Not part of an `if` or `||`: Bash would ignore `set -e` inside the test.
  (set -e; cd "$root/$name"; test_dir=$PWD; "$name") >"$root/$name.log" 2>&1
  status=$?
  if [ $status -eq 0 ]; then
    passed=$((passed + 1))
    echo "PASS  ${name#test_}"
  else
    failed=$((failed + 1))
    echo "FAIL  ${name#test_}"
    sed 's/^/      /' "$root/$name.log"
  fi
done

echo "$passed passed, $failed failed"
[ $failed -eq 0 ] && [ $passed -gt 0 ]
