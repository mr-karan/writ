#!/usr/bin/env bash
# Gives each file and directory of a clean checkout a modification time
# taken from its Git hash. go test keeps a package's result until a file
# the tests opened changes, and it compares modification times, which a
# checkout sets to now. With these, the same content has the same time on
# every runner, and changed content has another.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
git ls-tree -r -t -z --format='%(objectname) %(path)' HEAD |
	while IFS=' ' read -r -d '' hash path; do
		touch --no-dereference --date="@$((16#${hash:0:7} + 1000000000))" -- "$path"
	done
