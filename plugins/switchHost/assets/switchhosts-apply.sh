#!/bin/sh
# switchhosts-apply — write a staged hosts file over /etc/hosts as root.
#
# Installed by the Switch Hosts toolBox plugin so that applying hosts stops
# asking for a password. The sudoers rule that allows this script does NOT
# restrict arguments, so the script itself is the security boundary: it accepts
# exactly one regular file inside the invoking user's private staging directory
# and only ever writes /etc/hosts.
set -eu

die() { echo "switchhosts-apply: $*" >&2; exit 1; }

[ "$#" -eq 1 ] || die "expected exactly one argument"
src=$1

# Must be invoked through sudo, so we can learn the real (non-root) caller.
uid=${SUDO_UID:?must be invoked through sudo}
dir="/tmp/switchhosts-$uid"

case "$src" in
	"$dir"/*.hosts) ;;
	*) die "source must be $dir/<name>.hosts" ;;
esac

[ -d "$dir" ] || die "staging directory $dir is missing"
[ "$(stat -f %u "$dir")" = "$uid" ] || die "$dir is not owned by the caller"
[ "$(stat -f %Lp "$dir")" = "700" ] || die "$dir must be mode 700"

[ -f "$src" ] || die "source is not a regular file"
[ ! -L "$src" ] || die "source must not be a symlink"
[ "$(stat -f %u "$src")" = "$uid" ] || die "source is not owned by the caller"

/bin/cp -f "$src" /etc/hosts
/bin/chmod 644 /etc/hosts
/usr/bin/dscacheutil -flushcache 2>/dev/null || true
/usr/bin/killall -HUP mDNSResponder 2>/dev/null || true
