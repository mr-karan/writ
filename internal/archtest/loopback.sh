#!/bin/sh
# Runs a command where no network exists but loopback, as the user who
# called it: loopback.sh COMMAND [ARGS].
#
# just check runs go test in it, and so every test binary, so a test whose
# stand-in was missed cannot reach a real cloud host: twice one
# reached AWS. Run any other code that builds requests to a cloud API the
# same way, such as a scratch probe or a shim of old code.
#
# The outer user namespace maps root, which may make the network and mount
# namespaces and bring loopback up. In a user namespace every directory of
# the host, / among them, belongs to the overflow uid, and internal/tofu
# refuses a scratch root under a directory of another user. So the command
# gets its own root, a tmpfs with the host's directories bound in, and a
# TMPDIR on it: both belong to the caller. The inner namespace maps the
# caller back, with no capability, so the command sees its own uid, as
# initdb requires. WRIT_TEST_HOST_TMPDIR names the caller's own temporary
# directory, for a test that hands work to a process outside these
# namespaces, such as a unit that systemd starts.
# Needs unshare with unprivileged user namespaces, ip and pivot_root.
set -eu
[ "$#" -gt 0 ] || { echo "usage: loopback.sh COMMAND [ARGS]" >&2; exit 2; }
uid="$(id -u)" gid="$(id -g)"
WRIT_TEST_LOOPBACK=1 WRIT_TEST_HOST_TMPDIR="${TMPDIR:-/tmp}" exec unshare --user --map-root-user --net --mount -- sh -eu -c '
	ip link set lo up
	uid="$1" gid="$2" cwd="$3"
	shift 3
	base="$(mktemp -d)"
	root="$base/root"
	mkdir -m 0700 "$root" "$base/tmp"
	mount -t tmpfs -o mode=0755 tmpfs "$root"
	for entry in /*; do
		if [ -L "$entry" ]; then
			ln -s "$(readlink "$entry")" "$root$entry"
		elif [ -d "$entry" ]; then
			mkdir "$root$entry"
			mount --rbind "$entry" "$root$entry"
		fi
	done
	# On disk and not in the tmpfs: the tests of one go test run share it,
	# and together they write several gigabytes.
	mkdir "$root/test-tmp"
	mount --bind "$base/tmp" "$root/test-tmp"
	cd "$root"
	pivot_root . .
	umount -l .
	cd "$cwd"
	TMPDIR=/test-tmp exec unshare --user --map-user="$uid" --map-group="$gid" -- "$@"
' sh "$uid" "$gid" "$PWD" "$@"
