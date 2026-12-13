#!/usr/bin/env bash
# scripts/mutate.sh — run a list of mutation checks against HEAD.
#
# A mutation check changes one piece of code on purpose and expects
# named tests to fail; if they pass, the tests do not pin that code
# (docs/product/process.md § Verification, Mutation checks).
#
# Usage:
#   scripts/mutate.sh <checks-file> [id...]
#
# Run from the repository root. With ids, only those checks run. The
# checks run in a temporary git worktree of HEAD, removed afterwards, so
# the working tree is never touched; uncommitted changes are therefore
# not tested, and the script says so when there are any.
#
# The checks file has one check per line; blank lines and lines starting
# with # are ignored:
#
#   <id> | <file> | <sed expression> | <expected failing tests>
#
#   S1 | internal/pkgstate/state.go | s/return "", Unknown{ReadReview, s.ReviewErr}/return lifecycle.NotReviewed, Unknown{}/ | TestState/review_unreadable TestActions/review_unreadable
#
# Fields are separated by " | " (space, bar, space). The expression is
# everything between the second separator and the last, so it may itself
# contain "|" or "||". It is given to `sed -i -e` as written: match text,
# never a line number. The expected tests are names as `go test -v`
# prints them (subtests with "/", spaces as "_"), separated by spaces.
#
# For each check: apply the expression, require that the file changed and
# that the code still builds, run the tests, and require that every
# expected test failed. Then the file is restored. Results:
#
#   killed          every expected test failed
#   SURVIVED        no test failed: the tests do not pin this code
#   WRONG TESTS     tests failed, but not all the expected ones (when a
#                   test panicked, the ones after it did not run: the
#                   script says so)
#   NO CHANGE       the expression matched nothing
#   NO BUILD        the mutated code does not build
#
# Exits 0 only when every check is killed.
#
# Environment:
#   MUTATE_PKGS       packages to test (default ./...)
#   MUTATE_TESTFLAGS  extra `go test` flags, e.g. -skip TestX
#
# Requires: bash, git, go, GNU sed.
set -euo pipefail

die() { printf 'error: %s\n' "$*" >&2; exit 2; }

[[ $# -ge 1 ]] || die "usage: $0 <checks-file> [id...]"
CHECKS=$(realpath "$1") || die "cannot read $1"
shift
[[ -f $CHECKS ]] || die "no such file: $CHECKS"
ONLY=("$@")

ROOT=$(git rev-parse --show-toplevel) || die "not in a git repository"
cd "$ROOT"
if [[ -n $(git status --porcelain --untracked-files=no) ]]; then
	printf 'note: uncommitted changes are not tested; the checks run against HEAD (%s)\n' "$(git rev-parse --short HEAD)"
fi

WT=$(mktemp -d "${TMPDIR:-/tmp}/mutate.XXXXXX")
cleanup() { git -C "$ROOT" worktree remove --force "$WT" >/dev/null 2>&1 || rm -rf "$WT"; }
trap cleanup EXIT
git worktree add --quiet --detach "$WT" HEAD
cd "$WT"

read -r -a PKGS <<<"${MUTATE_PKGS:-./...}"
read -r -a TESTFLAGS <<<"${MUTATE_TESTFLAGS:-}"

wanted() {
	[[ ${#ONLY[@]} -eq 0 ]] && return 0
	local id
	for id in "${ONLY[@]}"; do [[ $id == "$1" ]] && return 0; done
	return 1
}

total=0
bad=0
lineno=0
while IFS= read -r line || [[ -n $line ]]; do
	lineno=$((lineno + 1))
	[[ -z ${line//[[:space:]]/} || $line =~ ^[[:space:]]*# ]] && continue

	rest=$line
	id=${rest%% | *}
	rest=${rest#* | }
	file=${rest%% | *}
	rest=${rest#* | }
	expected=${rest##* | }
	expr=${rest% | *}
	if [[ $id == "$line" || $file == "$rest" || $expr == "$rest" || -z $expected ]]; then
		die "$CHECKS:$lineno: want '<id> | <file> | <sed expression> | <expected tests>'"
	fi
	id=${id//[[:space:]]/}
	wanted "$id" || continue
	total=$((total + 1))
	[[ -f $file ]] || die "$CHECKS:$lineno: no such file: $file"

	sed -i -e "$expr" "$file"
	if git diff --quiet -- "$file"; then
		printf '%-6s NO CHANGE\n' "$id"
		bad=$((bad + 1))
		continue
	fi

	result=
	test_out=$(go test -v "${TESTFLAGS[@]}" "${PKGS[@]}" 2>&1) || true
	if grep -qE '\[(build|setup) failed\]' <<<"$test_out"; then
		result="NO BUILD"
		# Not a pipe into head: under pipefail, grep's SIGPIPE would stop
		# the script.
		detail=$(grep -vE '^[[:space:]]*(ok|\?|---|===|FAIL|PASS)' <<<"$test_out" | sed -n 1,5p) || true
	else
		failed=$(printf '%s\n' "$test_out" | sed -n 's/^[[:space:]]*--- FAIL: \([^ ]*\).*/\1/p' | sort -u)
		missing=
		for t in $expected; do
			grep -qxF -- "$t" <<<"$failed" || missing+=" $t"
		done
		if [[ -z $failed ]]; then
			result=SURVIVED
		elif [[ -n $missing ]]; then
			result="WRONG TESTS"
			detail="expected to fail but passed:$missing"$'\n'"failed: $(tr '\n' ' ' <<<"$failed")"
			# A panic ends the test binary: the tests after it never ran,
			# so "passed" may mean "not run".
			if grep -q '^panic: ' <<<"$test_out"; then
				detail+=$'\n'"a test panicked, so later tests in its package did not run"
			fi
		else
			result=killed
		fi
	fi
	git checkout --quiet -- "$file"

	printf '%-6s %s\n' "$id" "$result"
	if [[ $result != killed ]]; then
		bad=$((bad + 1))
		[[ -n ${detail:-} ]] && printf '%s\n' "$detail" | sed 's/^/       /'
	fi
	detail=
done <"$CHECKS"

[[ $total -gt 0 ]] || die "no checks run"
printf '\n%d checks, %d killed, %d not\n' "$total" $((total - bad)) "$bad"
[[ $bad -eq 0 ]]
