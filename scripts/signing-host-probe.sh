#!/bin/sh
# shellcheck disable=SC2012,SC2015  # ls -n for owner and mode (portable); item() never fails
# signing-host-probe.sh — read-only probe of the owner's signing computer before the signing tool is used there
# (#405 B group design §14, order 0; trace B-P1). It changes nothing: it reads, runs version queries, and uses one
# temporary directory (removed at exit) for the openssl and shell checks the firmware gates rely on.
#
#   scripts/signing-host-probe.sh [--daily-account NAME] [--fw <firmware clone> --batman <Batman clone>
#                                  --records <records clone> --artifacts DIR]
#
# Output: "== section", then "  item: value" lines, and "PROBLEM <what> — <what it means>" for each finding; a
# summary at the end. rc 0 = no PROBLEM, 1 = at least one. Paste the whole output into the private records (it names
# accounts and paths of this computer; it never prints a secret).
# A PROBLEM that the design (§14) calls a design question: Python only from a place another account can write; the
# daily account in the admin group. Openssl or shell behaving differently is a firmware change.
set -u
daily=; fw=; bm=; rec=; art=
while [ $# -gt 0 ]; do
	case "$1" in
		--daily-account) daily=$2; shift ;;
		--fw) fw=$2; shift ;; --batman) bm=$2; shift ;; --records) rec=$2; shift ;; --artifacts) art=$2; shift ;;
		-h|--help) sed -n '2,13p' "$0"; exit 0 ;;
		*) echo "signing-host-probe: unknown argument $1" >&2; exit 2 ;;
	esac
	shift
done
here=$(cd "$(dirname "$0")" && pwd -P)
os=$(uname -s)
nprob=0
sec(){ printf '\n== %s\n' "$1"; }
item(){ printf '  %s: %s\n' "$1" "$2"; }
problem(){ nprob=$((nprob + 1)); printf 'PROBLEM %s — %s\n' "$1" "$2"; }
owner(){ ls -ldn -- "$1" 2>/dev/null | awk '{print $1, "uid=" $3, "gid=" $4}'; }
resolve(){ r=$1; n=0; while [ -L "$r" ] && [ $n -lt 40 ]; do l=$(readlink "$r"); case "$l" in /*) r=$l ;; *) r=$(dirname "$r")/$l ;; esac; n=$((n+1)); done; printf '%s' "$r"; }
# safe <program>: run it only if it and its directory are root's or ours and writable by nobody else — running a
# program another account can change would run that account's code as this one (what the probe looks for)
safe(){
	r=$(resolve "$1")
	for f in "$r" "$(dirname "$r")"; do
		# shellcheck disable=SC2046,SC2012
		set -- $(ls -ldn -- "$f" 2>/dev/null | awk '{print $1, $3}')
		[ $# -eq 2 ] || return 1
		{ [ "$2" = 0 ] || [ "$2" = "$(id -u)" ]; } || { why="$f is owned by uid $2"; return 1; }
		case "$1" in ?????w*|????????w*) why="$f is writable by others ($1)"; return 1 ;; esac
	done
	return 0
}
# gh writes $HOME/.local/state/gh/device-id on every run (2.108: telemetry) and may check for updates: the probe
# writes nothing in HOME and sends nothing extra, so both are off for every gh it runs
GH_TELEMETRY=0 GH_NO_UPDATE_NOTIFIER=1 GH_NO_EXTENSION_UPDATE_NOTIFIER=1
export GH_TELEMETRY GH_NO_UPDATE_NOTIFIER GH_NO_EXTENSION_UPDATE_NOTIFIER
T=$(mktemp -d "${TMPDIR:-/tmp}/signing-host-probe.XXXXXX") || exit 2
trap 'rm -rf "$T"' EXIT INT TERM HUP

sec "system"
item uname "$(uname -srm)"
[ "$os" = Darwin ] && item macOS "$(sw_vers -productVersion 2>/dev/null) ($(sw_vers -buildVersion 2>/dev/null))"
item "/bin/sh" "$(ls -l /bin/sh 2>/dev/null | awk '{print $NF}')$( [ -L /private/var/select/sh ] && printf ' -> %s' "$(readlink /private/var/select/sh)")"
item shell-version "$(/bin/sh -c 'echo ${BASH_VERSION:-not bash}')"

sec "account"
me=$(id -un)
item user "$me (uid $(id -u))"
item groups "$(id -Gn)"
if [ "$os" = Darwin ]; then
	adm=$(dscl . -read /Groups/admin GroupMembership 2>/dev/null | sed 's/^GroupMembership: *//')
	item admin-members "${adm:-?}"
	if dseditgroup -o checkmember -m "$me" admin >/dev/null 2>&1; then
		item this-account-admin yes
	else item this-account-admin no; fi
	if [ -n "$daily" ]; then
		if dseditgroup -o checkmember -m "$daily" admin >/dev/null 2>&1; then
			problem "the daily account $daily is in the admin group" "it can change root/admin-owned files the signing depends on; the design assumes it is not an admin (§14: a design question for the owner)"
		else item "daily account $daily admin" no; fi
	fi
	item "home ACL" "$(ls -led "$HOME" 2>/dev/null | sed -n '2,$p' | tr '\n' ';')"
else
	item sudo-group "$(getent group sudo 2>/dev/null | cut -d: -f4)"
fi
item home "$(owner "$HOME")"
item store "$(owner "$HOME/.batman-release" || echo absent)"
[ -f "$HOME/.batman-release/writers" ] && item writers "$(tr '\n' ';' < "$HOME/.batman-release/writers")"

# the signing tool's audit runs once, here, before anything else is run: it owns the rule for who may write the
# signing venv's Python (the writers file lets a listed group write it, as python.org's framework is root:admin 775),
# so the python section below follows its verdict for that one interpreter; its output is printed in its own section
arc=; a=; aargs=
if [ -x "$here/release-sign.sh" ] || [ -f "$here/release-sign.sh" ]; then
	set -- audit
	[ -n "$fw" ] && set -- "$@" --fw "$fw"; [ -n "$bm" ] && set -- "$@" --batman "$bm"
	[ -n "$rec" ] && set -- "$@" --records "$rec"; [ -n "$art" ] && set -- "$@" --artifacts "$art"
	aargs=$*
	a=$(sh "$here/release-sign.sh" "$@" 2>&1); arc=$?
fi

sec "python"
clt=yes
if [ "$os" = Darwin ] && ! xcode-select -p >/dev/null 2>&1; then
	clt=no; item command-line-tools "not installed (so /usr/bin/python3, git and others are stubs; not run here)"
fi
cands="$HOME/.batman-release/venv/bin/python"
for p in /Library/Frameworks/Python.framework/Versions/*/bin/python3 /opt/homebrew/bin/python3 /usr/local/bin/python3; do
	[ -e "$p" ] && cands="$cands $p"; done
[ "$clt" = yes ] && cands="$cands /usr/bin/python3"
for p in $cands; do
	[ -x "$p" ] || { [ "$p" = "$HOME/.batman-release/venv/bin/python" ] && item "$p" "absent (the signing tool falls back to python3 on its PATH)"; continue; }
	why=; if ! safe "$p"; then
		if [ "$p" = "$HOME/.batman-release/venv/bin/python" ] && [ "$arc" = 0 ]; then
			item "$p" "${why:-unreadable} ($(owner "$(resolve "$p")")): accepted by the signing tool's audit (writers)"
		else
			item "$p" "not run: ${why:-unreadable} ($(owner "$(resolve "$p")"))"
			[ "$p" = "$HOME/.batman-release/venv/bin/python" ] && problem "the signing venv's python: $why" "Python from a place another account can write (§14: a design question for the owner)"
			continue
		fi
	fi
	info=$("$p" -I -c '
import sys, os, fcntl
r = os.path.realpath(sys.executable)
try:
    import lzma; lz = "yes"
except Exception as x: lz = "NO (%s)" % x
try:
    import cbor2, cryptography; cb = "yes (cbor2 %s, cryptography %s)" % (cbor2.__version__ if hasattr(cbor2, "__version__") else "?", cryptography.__version__)
except Exception: cb = "no"
print("%s|%s|%s|%s|%s|%s" % (sys.version.split()[0], r, sys.base_prefix, lz, hasattr(fcntl, "F_FULLFSYNC"), cb))' 2>&1)
	IFS='|' read -r ver real base lz ffs cb <<EOF
$info
EOF
	item "$p" "Python $ver; real $real ($(owner "$real")); base $base ($(owner "$base")); lzma $lz; F_FULLFSYNC $ffs; cbor2+cryptography $cb"
	case "$p" in "$HOME/.batman-release/venv/bin/python")
		[ "$lz" = yes ] || problem "the signing venv has no lzma" "rsread cannot read xz root.squashfs"
		case "$cb" in yes*) ;; *) problem "the signing venv lacks cbor2 / cryptography" "install them (hash-pinned) into the venv" ;; esac
		[ "$os" = Darwin ] && [ "$ffs" != True ] && problem "F_FULLFSYNC missing" "the record bundle falls back to fsync" ;;
	esac
done

sec "tools"
for t in git openssl gh yubico-piv-tool shasum sha256sum xxd bash; do
	p=$(command -v "$t" 2>/dev/null) || { item "$t" absent; continue; }
	case "$t" in git|openssl|bash) [ "$os" = Darwin ] && [ "$clt" = no ] && [ "$p" = "/usr/bin/$t" ] && { item "$t" "$p (stub, not run)"; continue; } ;; esac
	r=$(resolve "$p")
	why=; if ! safe "$p"; then item "$t" "$p -> $r ($(owner "$r")); not run: $why"
		problem "$t ($p) can be changed by another account: $why" "the signing tool would refuse it (E1); install it where only root or this account can write"
		continue; fi
	v=$("$p" --version 2>&1 | head -1); [ "$t" = openssl ] && v=$("$p" version 2>&1)
	[ "$t" = yubico-piv-tool ] && v=$("$p" --version 2>&1 | head -1)
	[ "$t" = shasum ] || [ "$t" = sha256sum ] || [ "$t" = xxd ] && v=present
	item "$t" "$p -> $r ($(owner "$r")); $v"
done
for d in "$HOME/.batman-release/bin" /opt/homebrew /usr/local/Homebrew /usr/local/bin; do
	[ -e "$d" ] && item "owner of $d" "$(owner "$d")"; done
why=; if command -v gh >/dev/null 2>&1 && safe "$(command -v gh)"; then
	gv=$(gh --version 2>/dev/null | sed -n 's/^gh version \([0-9][0-9.]*\).*/\1/p')
	case "$gv" in
		'') problem "gh version unreadable" "fetch refuses gh it cannot check (CVE-2024-54132 needs >= 2.63.1)" ;;
		*) old=$(printf '%s\n2.63.1\n' "$gv" | sort -t. -k1,1n -k2,2n -k3,3n | head -1)
		   [ "$old" = 2.63.1 ] || [ "$gv" = 2.63.1 ] || problem "gh $gv is older than 2.63.1" "fetch refuses it (CVE-2024-54132)" ;;
	esac
	item "gh auth" "$(gh auth status 2>&1 | grep -iE 'logged in|token scopes|keyring|error' | sed 's/^ *//' | tr '\n' ';')"
fi

sec "what the firmware gates and the tool run (in a temporary directory)"
why=; if command -v openssl >/dev/null 2>&1 && safe "$(command -v openssl)" && ! { [ "$os" = Darwin ] && [ "$clt" = no ] && [ "$(command -v openssl)" = /usr/bin/openssl ]; }; then
	printf 'probe data\n' > "$T/data"
	if openssl genrsa -out "$T/k.pem" 2048 >/dev/null 2>&1 && openssl rsa -in "$T/k.pem" -pubout -out "$T/pub.pem" >/dev/null 2>&1 \
		&& openssl dgst -sha256 -sign "$T/k.pem" -out "$T/sig" "$T/data" >/dev/null 2>&1; then
		if openssl dgst -sha256 -verify "$T/pub.pem" -signature "$T/sig" "$T/data" >/dev/null 2>&1; then
			item "openssl dgst -sha256 -verify (gate G1)" ok
		else problem "openssl dgst -sha256 -verify fails on a good signature" "the boot gate (G1) needs a firmware change"; fi
		printf 'x' >> "$T/data"
		openssl dgst -sha256 -verify "$T/pub.pem" -signature "$T/sig" "$T/data" >/dev/null 2>&1 \
			&& problem "openssl dgst -verify accepts a changed file" "the boot gate (G1) cannot be trusted here"
		if openssl pkey -pubin -in "$T/pub.pem" -outform DER > "$T/pub.der" 2>/dev/null && [ -s "$T/pub.der" ]; then
			item "openssl pkey -pubin -outform DER (R17)" "ok ($(wc -c < "$T/pub.der" | tr -d ' ') bytes)"
		else problem "openssl pkey -pubin -outform DER fails" "R17 (the boot key fingerprint) needs a change"; fi
		d=$(openssl dgst -sha256 -r < "$T/pub.der" 2>/dev/null | cut -d' ' -f1)
		case "$d" in [0-9a-f]*) item "openssl dgst -sha256 -r" ok ;; *) item "openssl dgst -sha256 -r" "unusable ($d)" ;; esac
	else problem "openssl cannot make a test key" "the openssl checks did not run"; fi
fi
# the gate's hex -> bytes decoder (check-boot-img-405.sh G1), run by /bin/sh as the gate is
want=00ff7f80
got=$(/bin/sh -c 'printf "%b" "$(printf "%s" 00ff7f80 | awk '"'"'{ h = "0123456789abcdef"; for (i = 1; i < length($0); i += 2)
	printf "\\0%03o", (index(h, substr($0, i, 1)) - 1) * 16 + index(h, substr($0, i + 1, 1)) - 1 }'"'"')"' | od -An -tx1 | tr -d ' \n')
[ "$got" = "$want" ] && item "/bin/sh hex decoder (gate G1)" ok \
	|| problem "/bin/sh decodes the gate's hex to $got, not $want" "the boot gate (G1) needs a firmware change"
why=; if command -v bash >/dev/null 2>&1 && safe "$(command -v bash)"; then
	r=$(bash -c 'p=04ab; [[ $p =~ ^04[0-9a-f]{2}$ ]] && echo ok' 2>&1)
	[ "$r" = ok ] && item "bash [[ =~ ]] (release-key gate)" "ok ($(bash -c 'echo $BASH_VERSION'))" \
		|| problem "bash [[ =~ ]] does not match ($r)" "the release-key gate needs a firmware change (POSIX sh)"
fi

sec "YubiKey (read-only: status, and the slot 9c attestation if a key is there)"
why=; if command -v yubico-piv-tool >/dev/null 2>&1 && safe "$(command -v yubico-piv-tool)"; then
	st=$(yubico-piv-tool -a status 2>&1)
	item status "$(printf '%s\n' "$st" | grep -iE 'version|serial|pin tries|slot 9c|algorithm|subject' | sed 's/^[[:space:]]*//' | tr '\n' ';')"
	if yubico-piv-tool -a attest -s 9c > "$T/att.pem" 2>/dev/null && [ -s "$T/att.pem" ]; then
		item "9c attestation policy (1.3.6.1.4.1.41482.3.8: pin, touch)" \
			"$(openssl x509 -in "$T/att.pem" -noout -text 2>/dev/null | grep -A1 '41482.3.8' | tail -1 | tr -d ' ')"
	else item "9c attestation" "none (no key in 9c, or no YubiKey inserted)"; fi
else item yubico-piv-tool absent; fi

sec "the signing tool's own audit (release-sign.sh audit)"
if [ -n "$arc" ]; then
	item "release-sign.sh $aargs" "rc $arc: $a"
	[ "$arc" = 0 ] || problem "the signing tool's audit refuses this setup" "$a"
fi

sec "to check by hand (cannot be read by a script)"
item "fast user switching" "with the daily account logged in in the background, can it use the YubiKey? (expected: no)"
item "other sessions" "no other user session is logged in while signing"

printf '\n== summary: %d PROBLEM(s)\n' "$nprob"
[ $nprob = 0 ]
