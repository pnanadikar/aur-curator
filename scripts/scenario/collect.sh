#!/usr/bin/env bash
# scripts/scenario/collect.sh <rootPath> <run-dir> [<repositoryPath>]
#
# Copies the logs of a finished run from <rootPath>/.aur-curator/ into
# <run-dir>, then normalizes them into <run-dir>/norm/.
# v1 (errors, activity, trace): a missing log is collected as an empty
# file, so runs compare cleanly. v2 (aur-curator, debug; #601): copied
# when aur-curator.log exists, and normalize.py then reads those.
set -euo pipefail
if [[ $# -lt 2 ]]; then
	echo "usage: collect.sh <rootPath> <run-dir> [<repositoryPath>]" >&2
	exit 2
fi
root=${1%/}
run=$2
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$run"
# Say which logs the run wrote: a v1 binary on PATH writes the v1 files,
# and comparing those with a v1 baseline proves nothing about v2.
if [[ -f $root/.aur-curator/aur-curator.log ]]; then
	echo "collect: v2 logs (aur-curator.log, debug.log)" >&2
	cp "$root/.aur-curator/aur-curator.log" "$run/"
	if [[ -f $root/.aur-curator/debug.log ]]; then
		cp "$root/.aur-curator/debug.log" "$run/"
	else
		echo "collect: no debug.log: was AUR_CURATOR_DEBUG=1 set (or --debug given)?" >&2
		: >"$run/debug.log"
	fi
else
	echo "collect: v1 logs (errors.log, activity.log, trace.log): no aur-curator.log" >&2
fi
for f in errors activity trace; do
	src="$root/.aur-curator/$f.log"
	if [[ -f $src ]]; then
		cp "$src" "$run/$f.log"
	else
		: >"$run/$f.log"
	fi
done
python3 -I "$here/normalize.py" "$run" "$root" ${3:+"$3"}
