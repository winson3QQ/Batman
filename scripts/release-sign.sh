#!/bin/sh
# release-sign.sh — the owner's pre-signing checks and the release signature (#405 design §2.7, trace §12; #405 B
# group: records, interruptions, root classes, the tool and environment checks).
# The checks and their order live in scripts/lib/release_sign.py (its docstring is the usage); --complete finishes
# a signing that was interrupted after the signature was taken; `fetch --run <id> --to <dir>.noindex` downloads a
# release run; `audit [--fw … --batman … --records … --artifacts …] [--drill]` runs only the checks below (E1, E3) and
# says "audit ok" (Python does not run); `k-setup --batman <clone> --out <existing dir> [--drill]` makes K on a
# factory YubiKey, `k-setup --check --expect <64 hex> <folder>` / `k-setup --show <folder>` look at its result
# (#405 B signing host §3.5); `drill-root new|endorse|show|end-check …` runs scripts/drill-root.py (the drill root and
# its endorsement of the drill K; the same audit, no test seam). This release has no signing host (#115): --signer piv
# and k-setup take --drill only.
# rc 0 signed (or audit ok), 1 refused, 2 nothing to check.
#
# Before Python starts (a changed Python could make any check in Python lie; B group design §4.4):
#  E1  a configuration audit — nothing the signing depends on may be writable by anyone but root, the user running
#      this, or a group listed in $HOME/.batman-release/writers ("group <name> <member>,<member>…", the members must
#      equal the system's list): this scripts/ directory, the venv and the interpreter it resolves to, the clones and
#      artifacts named by --fw --batman --records --artifacts, $HOME/.gitconfig, the store, the PATH directories, and
#      every ancestor of each. A root-owned sticky directory (/tmp) is allowed as an ancestor. An ACL that lets
#      anyone write is refused (where it cannot be read, any ACL is). On macOS a tree on the sealed, read-only
#      system volume is accepted whoever owns its files (/usr/bin/uux belongs to _uucp). The real defence is the
#      file permissions of a separate, non-admin daily account; this catches a wrong installation (e.g. a tool owned
#      by another user). Also $HOME/.ssh (a directory of mode 0700 owned by the user) and $HOME/.config/gh; for
#      k-setup also --out, the folder of --check / --show and both stores.
#  E3  $HOME/.gitconfig must not set safe.directory=*, core.sshCommand, core.hooksPath, core.fsmonitor, include /
#      includeIf, any url.* key (insteadOf, pushInsteadOf), or a credential helper (on macOS only osxkeychain is
#      allowed; on Linux none); $HOME/.config/git/config must not exist.
#  E2  Python runs under `env -i` with a fixed PATH ($HOME/.batman-release/bin first), GIT_CONFIG_NOSYSTEM=1,
#      GIT_TERMINAL_PROMPT=0 and `python -I`: nothing of the caller's environment (PYTHONPATH, DYLD_*, LD_*, GIT_*,
#      OPENSSL_CONF, a gh named by a variable) reaches it. Python: $HOME/.batman-release/venv/bin/python, else python3
#      on that PATH. The tools it runs come from $HOME/.batman-release/bin (a link to gh; its target is audited) and
#      the system directories. gh runs with GH_TELEMETRY=0 (else gh 2.108 writes $HOME/.local/state/gh/device-id and
#      sends telemetry from the signing computer) and its update notifiers off.
#  E4  the test seams RELEASE_SIGN_FAIL_AT / _TRACE_READS / _TRACE_GATES / _NET_TIMEOUT / _CARD pass only with
#      --signer test; k-setup and drill-root take no seam at all (RELEASE_SIGN_CARD or any variable whose name holds
#      _CA: rc 2).
here=$(cd "$(dirname "$0")" && pwd -P) || exit 2
signer=piv; drill=0; mode=sign; prev=; paths=; kout=; kview=0; first=1
[ "${1:-}" = fetch ] && mode=fetch
[ "${1:-}" = audit ] && mode=audit   # E1 and E3 alone, then exit (the signing computer's probe, design §14)
[ "${1:-}" = k-setup ] && mode=ksetup
[ "${1:-}" = drill-root ] && mode=drillroot   # scripts/drill-root.py; show / end-check write nothing
case "$mode:${2:-}" in drillroot:show|drillroot:end-check) kview=1 ;; esac
for a in "$@"; do
	case "$prev" in
		--signer) signer=$a ;;
		--fw|--batman|--records|--artifacts) paths="$paths
$a" ;;
		--out) [ "$mode" = ksetup ] && { kout=$a; paths="$paths
$a"; }
			# drill-root: the folder the new root folder or E goes into
			[ "$mode" = drillroot ] && paths="$paths
$(dirname "$a")" ;;
		--root) [ "$mode" = drillroot ] && paths="$paths
$a" ;;
		--expect) ;;
		*)  # k-setup --check / --show <folder>: audited like the clones
			case "$mode:$first:$a" in ksetup:0:-*|ksetup:1:*) ;; ksetup:*) paths="$paths
$a" ;; esac ;;
	esac
	case "$a" in
		--drill) drill=1 ;;
		--signer=*) signer=${a#--signer=} ;;
		--fw=*|--batman=*|--records=*|--artifacts=*) paths="$paths
${a#*=}" ;;
		--out=*) [ "$mode" = ksetup ] && { kout=${a#--out=}; paths="$paths
$kout"; }
			[ "$mode" = drillroot ] && paths="$paths
$(dirname "${a#--out=}")" ;;
		--root=*) [ "$mode" = drillroot ] && paths="$paths
${a#--root=}" ;;
		--check|--show) kview=1 ;;
	esac
	prev=$a; first=0
done
[ "$mode" = fetch ] && signer=fetch
[ "$mode" = audit ] && signer=audit
[ "$mode" = ksetup ] && signer=k-setup
[ "$mode" = drillroot ] && signer=drill-root
base=$HOME/.batman-release
# the store's bin/ (a link to gh, made when the signing computer is set up) and the system
# directories only (design §4.4, A-F4): /usr/local/bin is another account's Homebrew on some machines, and writable
# by everyone on others (GitHub's runner)
PATHX="$base/bin:/usr/bin:/bin:/usr/sbin:/sbin"
NL='
'
refuse(){ echo "release-sign: REFUSE $1: $2" >&2; exit 1; }
nothing(){ echo "release-sign: NOTHING TO CHECK: $1" >&2; exit 2; }

# ---- E4: test seams
# k-setup and drill-root take none (signing host design §5.1): not the card seam, nor anything that could name
# another CA
if [ "$mode" = ksetup ] || [ "$mode" = drillroot ]; then
	for v in $(env | sed -n 's/^\([A-Za-z_][A-Za-z0-9_]*\)=.*/\1/p'); do
		case "$v" in *_CA*) nothing "$v is set: $signer takes no test seam and no other CA (unset it)" ;; esac
	done
fi
seam_fail=; seam_reads=; seam_gates=; seam_net=; seam_card=
if [ -n "${RELEASE_SIGN_FAIL_AT:-}${RELEASE_SIGN_TRACE_READS:-}${RELEASE_SIGN_TRACE_GATES:-}${RELEASE_SIGN_NET_TIMEOUT:-}${RELEASE_SIGN_CARD:-}" ]; then
	if [ "$signer" != test ]; then
		for v in RELEASE_SIGN_FAIL_AT RELEASE_SIGN_TRACE_READS RELEASE_SIGN_TRACE_GATES RELEASE_SIGN_NET_TIMEOUT RELEASE_SIGN_CARD; do
			eval "val=\${$v:-}"
			how="--signer $signer"; case "$signer" in fetch|audit|k-setup|drill-root) how=$signer ;; esac
			[ -n "$val" ] && nothing "$v is a test seam; not accepted with $how"
		done
	fi
	seam_fail=${RELEASE_SIGN_FAIL_AT:-}; seam_reads=${RELEASE_SIGN_TRACE_READS:-}; seam_gates=${RELEASE_SIGN_TRACE_GATES:-}
	seam_net=${RELEASE_SIGN_NET_TIMEOUT:-}; seam_card=${RELEASE_SIGN_CARD:-}
fi
# k-setup writes its folder into --out, which must already exist (it is audited below with its ancestors)
if [ "$mode" = ksetup ] && [ "$kview" = 0 ]; then
	[ -n "$kout" ] || nothing "k-setup needs --out <an existing directory>"
	[ -d "$kout" ] && [ ! -L "$kout" ] || nothing "k-setup --out $kout is not an existing directory"
fi

store=$base; { [ "$drill" = 1 ] || [ "$mode" = drillroot ]; } && store=$HOME/.batman-release-drill
# audit and k-setup --check / --show change nothing
[ "$mode" = audit ] || [ "$kview" = 1 ] || { mkdir -p "$store" && chmod 700 "$store"; } || exit 2

# ---- E1: who may write
me=$(id -u)
os=$(uname -s)
gids=0
if [ -f "$base/writers" ]; then
	while read -r kw name want; do
		case "$kw" in ''|'#'*) continue ;; group) ;; *) refuse E1 "$base/writers: unknown line '$kw $name'" ;; esac
		if [ "$os" = Darwin ]; then
			gid=$(dscl . -read "/Groups/$name" PrimaryGroupID 2>/dev/null | awk '{print $2}')
			have=$(dscl . -read "/Groups/$name" GroupMembership 2>/dev/null | sed 's/^GroupMembership://' | tr ' ' '\n')
		else
			ent=$(getent group "$name") || ent=
			gid=$(printf '%s' "$ent" | cut -d: -f3)
			have=$(printf '%s' "$ent" | cut -d: -f4 | tr ',' '\n')
		fi
		[ -n "$gid" ] || refuse E1 "$base/writers names group $name, which does not exist"
		have=$(printf '%s\n' "$have" | sed '/^$/d' | sort | tr '\n' ',')
		want=$(printf '%s\n' "$want" | tr ',' '\n' | sed '/^$/d' | sort | tr '\n' ',')
		[ "$have" = "$want" ] || refuse E1 "group $name has members '${have%,}', $base/writers says '${want%,}'"
		gids="$gids $gid"
	done < "$base/writers"
fi

# acl_bad <path> [-R]: prints a line if an ACL lets someone write (or the ACL cannot be read)
acl_bad(){
	if [ "$os" = Darwin ]; then
		{ if [ -n "${2:-}" ]; then ls -leR "$1"; else ls -led "$1"; fi; } 2>/dev/null | grep -E '^ *[0-9]+: .* allow .*(write|append|add_file|add_subdirectory|delete|chown|writesecurity)' | head -1
	elif command -v getfacl >/dev/null 2>&1; then
		getfacl ${2:+-R} -s -p "$1" 2>/dev/null | grep -E '^(user|group):[^:]+:.w' | head -1
	else
		{ if [ -n "${2:-}" ]; then ls -lAR "$1"; else ls -ld "$1"; fi; } 2>/dev/null | grep -E '^[-dlcbps][rwxsStT-]{9}\+' | head -1
	fi
}

# ent <path>: one entry (no recursion)
ent(){
	# mode, uid, gid as numbers (ls -n is POSIX; stat differs between GNU and BSD)
	# shellcheck disable=SC2046,SC2012
	set -- "$1" $(ls -ldn -- "$1" 2>/dev/null | awk '{print $1, $3, $4}')
	[ -n "${2:-}" ] || return 0
	case "$2" in l*) return 0 ;; esac
	[ "$3" = 0 ] || [ "$3" = "$me" ] || refuse E1 "$1 is owned by uid $3 (allowed: root, uid $me)"
	case "$2" in
		????????w*)
			case "$3:$2" in
				0:d????????t*|0:d????????T*) ;;   # a root-owned sticky directory (/tmp): others cannot replace our entries
				*) refuse E1 "$1 is writable by everyone ($2)" ;;
			esac ;;
	esac
	case "$2" in
		?????w*) case " $gids " in *" $4 "*) ;; *) refuse E1 "$1 is writable by group $4, not listed in $base/writers ($2)" ;; esac ;;
	esac
	case "$2" in ??????????+*|??????????@*)
		bad=$(acl_bad "$1"); [ -z "$bad" ] || refuse E1 "$1 has an ACL that lets someone write: $bad" ;;
	esac
	return 0
}

# up <path>: every ancestor up to /
up(){ p=$1; while [ "$p" != / ] && [ -n "$p" ]; do p=$(dirname "$p"); ent "$p"; done; }

# sealed <path>: on macOS, the path is on a volume that `mount` lists as sealed and read-only (the signed system
# volume: /usr/bin, /bin, /usr/sbin, /sbin). Nobody can change it while the system runs, whoever owns its files
# (/usr/bin/uux belongs to _uucp). If df or mount cannot tell, it is not (the checks run).
sealed(){
	[ "$os" = Darwin ] || return 1
	mp=$(df -P "$1" 2>/dev/null | awk 'NR == 2 { print $NF }') && [ -n "$mp" ] || return 1
	mount 2>/dev/null | awk -v m="$mp" '
		index($0, " on " m " (") { o = substr($0, index($0, " on " m " (") + length(m) + 6); sub(/\).*/, "", o)
			n = split(o, a, /, */); s = 0; r = 0
			for (i = 1; i <= n; i++) { if (a[i] == "sealed") s = 1; if (a[i] == "read-only") r = 1 }
			if (s && r) f = 1 }
		END { exit !f }'
}

# tree <path> [maxdepth]: the path, its ancestors, and everything below it
tree(){
	[ -e "$1" ] || [ -L "$1" ] || return 0
	t=$(cd -P "$1" 2>/dev/null && pwd -P) || t=$1
	sealed "$t" && return 0
	ent "$t"; up "$t"
	d=; [ -n "${2:-}" ] && d="-maxdepth $2"
	gnot=; for g in $gids; do gnot="$gnot ! -group $g"; done
	# shellcheck disable=SC2086
	x=$(find "$t" $d ! -type l ! -user 0 ! -user "$me" -print 2>/dev/null | head -1)
	[ -z "$x" ] || refuse E1 "$x is owned by someone else (allowed: root, uid $me)"
	# shellcheck disable=SC2086
	x=$(find "$t" $d ! -type l -perm -0002 -print 2>/dev/null | head -1)
	[ -z "$x" ] || refuse E1 "$x is writable by everyone"
	# shellcheck disable=SC2086
	x=$(find "$t" $d ! -type l -perm -0020 $gnot -print 2>/dev/null | head -1)
	[ -z "$x" ] || refuse E1 "$x is writable by a group not listed in $base/writers"
	if [ -z "${2:-}" ]; then bad=$(acl_bad "$t" R); [ -z "$bad" ] || refuse E1 "an ACL under $t lets someone write: $bad"; fi
}

# real <file>: follow symbolic links
real(){
	f=$1; n=0
	while [ -L "$f" ] && [ $n -lt 40 ]; do
		l=$(readlink "$f"); case "$l" in /*) f=$l ;; *) f=$(dirname "$f")/$l ;; esac; n=$((n+1))
	done
	echo "$(cd -P "$(dirname "$f")" && pwd -P)/$(basename "$f")"
}

py=$base/venv/bin/python
if [ -x "$py" ]; then
	v=$(cd -P "$base/venv" && pwd -P)
	ent "$v"; up "$v"
	[ -e "$v/pyvenv.cfg" ] && ent "$v/pyvenv.cfg"
	for f in "$v"/bin/python*; do [ -e "$f" ] && ent "$f"; done
	for l in "$v"/lib/python3*; do tree "$l"; done
else
	py=$(PATH=$PATHX command -v python3) || nothing "no python3 (and no $base/venv)"
fi
# interp <python>: the interpreter file, its ancestors, and its standard library
interp(){
	rp=$(real "$1")
	ent "$rp"; up "$rp"
	fr=$(dirname "$(dirname "$rp")")
	if [ -e "$fr/Python" ]; then tree "$fr"       # a macOS framework: Versions/3.x holds the library and the stdlib
	else for l in "$fr"/lib/python3*; do tree "$l"; done
	fi
}
interp "$py"
# a venv takes its standard library from the Python that pyvenv.cfg names (`home`, `executable`): with
# --copies that is not where bin/python resolves to
if [ -f "${v:-}/pyvenv.cfg" ]; then
	for key in home executable; do
		val=$(sed -n "s/^$key *= *//p" "$v/pyvenv.cfg" | head -1)
		[ -n "$val" ] || continue
		if [ "$key" = home ]; then
			[ -d "$val" ] || refuse E1 "$v/pyvenv.cfg: home $val is not a directory"
			tree "$val" 1
			for f in "$val"/python3*; do [ -e "$f" ] && interp "$f"; done
		else
			[ -e "$val" ] && interp "$val"
		fi
	done
fi
tree "$here"
tree "$store"
# k-setup holds both stores' locks (signing host design §3.5 step 0): both are audited
[ "$mode" = ksetup ] && { tree "$base"; tree "$HOME/.batman-release-drill"; }
# git's and gh's credentials (signing host design §3.9): $HOME/.ssh is the user's own, mode 0700
tree "$HOME/.ssh"
tree "$HOME/.config/gh"
if [ -e "$HOME/.ssh" ] || [ -L "$HOME/.ssh" ]; then
	[ -d "$HOME/.ssh" ] && [ ! -L "$HOME/.ssh" ] || refuse E1 "$HOME/.ssh is not a directory"
	# shellcheck disable=SC2012
	m=$(ls -ldn -- "$HOME/.ssh" 2>/dev/null | awk '{print $1, $3}')
	case "$m" in "drwx------ $me"|"drwx------"?" $me") ;; *) refuse E1 "$HOME/.ssh must be mode 0700 and owned by uid $me ($m)" ;; esac
fi
# what the links in the store's bin/ point to is what runs (the tree above does not follow links)
for f in "$base"/bin/*; do [ -L "$f" ] && { t=$(real "$f"); ent "$t"; up "$t"; }; done
OLDIFS=$IFS; IFS=$NL
for p in $paths; do IFS=$OLDIFS; tree "$p"; IFS=$NL; done
IFS=:
for d in $PATHX; do IFS=$OLDIFS; [ -d "$d" ] && tree "$d" 1; IFS=:; done
IFS=$OLDIFS
# ---- E3
# git also reads $XDG_CONFIG_HOME/git/config as global settings; the signing account keeps them in one file
xdg=$HOME/.config/git/config
if [ -e "$xdg" ] || [ -L "$xdg" ]; then
	refuse E3 "$xdg exists: keep the signing account's git settings in $HOME/.gitconfig only (remove it)"
fi
gc=$HOME/.gitconfig
if [ -e "$gc" ] || [ -L "$gc" ]; then
	ent "$gc"; up "$gc"
	cfg=$(env -i HOME="$HOME" PATH="$PATHX" GIT_CONFIG_NOSYSTEM=1 git config --global --list 2>/dev/null) \
		|| refuse E3 "$gc cannot be read by git"
	# a credential helper: on macOS only osxkeychain; on Linux none (the records go over SSH, design §3.9). url.*
	# rewrites (insteadOf, pushInsteadOf) could send a fetch or a push somewhere else.
	bad=$(printf '%s\n' "$cfg" | awk -F= -v os="$os" '
		$1 == "safe.directory" && $2 == "*" { print; exit }
		$1 == "core.sshcommand" || $1 == "core.hookspath" || $1 == "core.fsmonitor" { print; exit }
		$1 == "include.path" || ($1 ~ /^includeif\..*\.path$/) { print; exit }
		$1 ~ /^url\./ { print; exit }
		($1 == "credential.helper" || $1 ~ /^credential\..*\.helper$/) && (os != "Darwin" || ($2 != "osxkeychain" && $2 != "")) { print; exit }')
	[ -z "$bad" ] || refuse E3 "$gc sets '$bad' (not allowed for the signing account)"
fi

if [ "$mode" = audit ]; then
	echo "release-sign: audit ok — python $py ($(real "$py")); tool $here; store $store; PATH $PATHX${paths:+; clones/artifacts:$(printf '%s' "$paths" | tr '\n' ' ')}"
	exit 0
fi
nobc=; [ "$kview" = 1 ] && nobc=-B   # k-setup --check / --show write nothing, not even bytecode
prog=$here/lib/release_sign.py
[ "$mode" = drillroot ] && { prog=$here/drill-root.py; shift; }
exec env -i HOME="$HOME" PATH="$PATHX" LANG=C GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0 \
	GH_TELEMETRY=0 GH_NO_UPDATE_NOTIFIER=1 GH_NO_EXTENSION_UPDATE_NOTIFIER=1 \
	RELEASE_SIGN_FAIL_AT="$seam_fail" RELEASE_SIGN_TRACE_READS="$seam_reads" RELEASE_SIGN_TRACE_GATES="$seam_gates" \
	RELEASE_SIGN_NET_TIMEOUT="$seam_net" RELEASE_SIGN_CARD="$seam_card" \
	"$py" -I $nobc -X pycache_prefix="$store/pycache" "$prog" "$@"
