# shellcheck shell=sh disable=SC3043   # busybox ash has local
# /usr/lib/batman/p6.sh — the data partition (p6, /opt/batdata): mount, repair, access limits, and the
# "cannot be used" verdict. #255 SL-4, docs/design/255-sl4-p6-crit.md.
#
# Sourced by 95-batman-storage (first boot of a slot, S10) and by the batdata-mount init it generates (every
# boot, S11): ONE copy of this code for both. Functions take arguments only; the one thing they share with
# the caller is the root-only run dir (rundir.sh, sourced here).
#
#   p6_has_fs DEV              ext4 superblock magic present?
#   p6_crit REASON             this boot's verdict "the data partition cannot be used": one line in
#                              RUNDIR/batman-storage.crit (+ kernel log). Readers: the helper's stage 2 (f5
#                              p6-broken on a factory-pending node), batman-autocommit (not healthy), halow-status,
#                              meshled. Valid for this boot only (tmpfs); every boot decides again.
#   p6_recover DEV [DISK]      no ext4 magic: re-read, then e2fsck (primary and backup superblocks). Never mkfs.
#                              rc 0 = a filesystem is there now; rc 1 = not (crit written).
#   p6_mount DEV MOUNT [DISK]  the ONLY place that mounts the data partition on MOUNT. rc 0 = mounted with
#                              nodev,nosuid and state/ log/ crash/ are root 0700; rc 1 = not usable (crit written).
#
# DISK = the sysfs name of the disk DEV is on (mmcblk0), for the "did the card report I/O errors" check; derived
# from DEV when omitted. Unknown disk = treated as I/O errors (no repair is run over reads we cannot judge).
# shellcheck source=/dev/null
[ -r /usr/lib/batman/rundir.sh ] && . /usr/lib/batman/rundir.sh

P6_OPTS=nodev,nosuid
P6_LED=/sys/class/leds/PWR

_p6_rd(){ type batman_rundir >/dev/null 2>&1 && batman_rundir 2>/dev/null; }
_p6_say(){ logger -t batman-storage "$*" 2>/dev/null; echo "batman-storage: $*" > /dev/kmsg 2>/dev/null; echo "batman-storage: $*"; }
_p6_up(){ cut -d. -f1 /proc/uptime 2>/dev/null || echo 0; }
_p6_mode(){ ls -ld "$1" 2>/dev/null | cut -c1-10; }
_p6_mounted(){ awk -v m="$1" '$2==m{f=1} END{exit !f}' /proc/mounts 2>/dev/null; }

p6_has_fs(){ [ "$(hexdump -s 1080 -n 2 -e '2/1 "%02x"' "$1" 2>/dev/null)" = "53ef" ]; }

p6_crit(){
	local r
	# exactly one line: control characters (a multi-line mount error) become spaces
	r=$(printf '%s' "$*" | tr '\000-\037\177' ' ' | cut -c1-200)
	[ -n "$r" ] || r="data partition unusable"
	logger -t batman-storage "!!! $r" 2>/dev/null
	echo "<2>batman-storage: $r" > /dev/kmsg 2>/dev/null
	echo "batman-storage: !!! $r"
	_p6_rd && printf '%s\n' "$r" > "$RUNDIR/batman-storage.crit"
}
_p6_uncrit(){ _p6_rd && rm -f "$RUNDIR/batman-storage.crit"; }

# the disk a block device is on (mmcblk0p6 -> mmcblk0); empty when it cannot be told (a dm mapper)
_p6_disk(){
	local n=${1##*/} p
	p=$(readlink -f "/sys/class/block/$n" 2>/dev/null) || return 1
	[ -d "$p" ] || return 1
	if [ -f "$p/partition" ]; then p=${p%/*}; echo "${p##*/}"; else echo "$n"; fi
}
_p6_ioerr(){ [ -n "$1" ] || return 0; dmesg 2>/dev/null | grep -qE "I/O error,? dev $1|Buffer I/O error on dev $1"; }

# a repair is running: the red LED blinks at 1 Hz (meshled's BOOTING pattern). meshled is not running yet at
# S10 / S11 and sets the LED from its own state once it starts (S99). No LED node (not a Pi, a build host): skip.
_p6_led_busy(){
	[ -w "$P6_LED/trigger" ] || return 0
	echo timer > "$P6_LED/trigger" 2>/dev/null
	echo 500 > "$P6_LED/delay_on" 2>/dev/null; echo 500 > "$P6_LED/delay_off" 2>/dev/null
	return 0
}
# a repair worked: this boot's marker (halow-status tells the owner) — "<seconds> <what was done>"
_p6_repaired(){
	local s=$(( $(_p6_up) - $1 )); [ "$s" -ge 0 ] 2>/dev/null || s=0
	_p6_rd && printf '%s %s\n' "$s" "$2" > "$RUNDIR/batdata-mount.repaired"
	_p6_say "data partition repaired in ${s}s: $2"
}
# ... and its line in the partition's own log, once it is mounted (kept across boots; the bundle carries it)
_p6_repair_log(){
	local m=$1 f=$1/log/storage.log b l
	_p6_rd && [ -s "$RUNDIR/batdata-mount.repaired" ] || return 0
	b=$(cut -c1-8 /proc/sys/kernel/random/boot_id 2>/dev/null)
	grep -q " boot=$b " "$f" 2>/dev/null && return 0
	l=$(head -n 1 "$RUNDIR/batdata-mount.repaired")
	( umask 077; echo "$(date +%Y%m%d-%H%M%S) boot=$b repaired seconds=${l%% *} ${l#* }" >> "$f" ) 2>/dev/null
	if [ "$({ wc -c < "$f"; } 2>/dev/null || echo 0)" -gt 65536 ]; then tail -n 200 "$f" > "$f.tmp" && mv "$f.tmp" "$f"; fi
	return 0
}

p6_recover(){
	local d=$1 dk=${2:-} n=0 bb t0
	[ -n "$dk" ] || dk=$(_p6_disk "$d")
	# a transient read must not be "repaired": re-read uncached a few times first
	while [ $n -lt 3 ]; do
		sync; echo 3 > /proc/sys/vm/drop_caches 2>/dev/null
		p6_has_fs "$d" && { _p6_say "$d: ext4 magic present on re-read — transient read, nothing repaired"; return 0; }
		sleep 1; n=$((n + 1))
	done
	# card I/O errors this boot: e2fsck -y over unreliable reads would destroy what is left
	if _p6_ioerr "$dk"; then
		p6_crit "$d: no ext4 magic AND the card reported I/O errors this boot (or its disk is unknown) — not running fsck, not formatting; replace/inspect the card"
		return 1
	fi
	if [ "$(hexdump -n 6 -e '6/1 "%02x"' "$d" 2>/dev/null)" = 4c554b53babe ]; then
		p6_crit "$d carries a LUKS header but this image has no dm-crypt — leaving it untouched (an image without encryption must not be OTA'd onto an encrypted node)"
		return 1
	fi
	command -v e2fsck >/dev/null 2>&1 || { p6_crit "$d: no ext4 magic and no e2fsck to repair it — not formatting"; return 1; }
	_p6_say "$d: no ext4 magic — trying e2fsck (it locates a backup superblock itself)"
	_p6_led_busy; t0=$(_p6_up)
	e2fsck -fy "$d" >/dev/null 2>&1
	p6_has_fs "$d" && { _p6_say "$d: ext4 recovered by e2fsck"; _p6_repaired "$t0" "e2fsck -fy (superblock)"; return 0; }
	for bb in 32768:4096 16384:2048 8193:1024; do
		e2fsck -fy -b "${bb%%:*}" -B "${bb##*:}" "$d" >/dev/null 2>&1
		p6_has_fs "$d" && { _p6_say "$d: ext4 recovered from backup superblock ${bb%%:*} (block ${bb##*:})"; _p6_repaired "$t0" "e2fsck -fy -b ${bb%%:*} (backup superblock)"; return 0; }
	done
	p6_crit "$d: ext4 unrecoverable (primary and backup superblocks) — NOT formatting; the data stays on the card for manual recovery"
	return 1
}

# the root of the mounted partition, then state/ log/ crash/: ours (root), a real directory, the root not
# group/other-writable (else a non-root user could swap the three under us). The card can be rewritten offline
# (threat model B8), so a wrong shape is refused, not corrected: prints what is wrong, rc 1.
_p6_layout(){
	local m=$1 n p
	{ [ -d "$m" ] && [ ! -L "$m" ] && [ -O "$m" ]; } || { echo "$m is not a directory owned by root"; return 1; }
	case "$(_p6_mode "$m")" in d????w????|d???????w?) echo "$m is group/other-writable"; return 1 ;; esac
	for n in state log crash; do
		p=$m/$n
		[ -e "$p" ] || [ -L "$p" ] || mkdir -m 700 "$p" 2>/dev/null || { echo "cannot create $p"; return 1; }
		[ ! -L "$p" ] || { echo "$p is a symlink"; return 1; }
		[ -d "$p" ] || { echo "$p is not a directory"; return 1; }
		[ -O "$p" ] || { echo "$p is not owned by root"; return 1; }
		chmod 700 "$p" 2>/dev/null || { echo "cannot set the mode of $p"; return 1; }
	done
	return 0
}

p6_mount(){
	local d=$1 m=$2 dk=${3:-} err o t0 r
	[ -b "$d" ] || { p6_crit "no data partition ($d is not a block device)"; return 1; }
	if ! _p6_mounted "$m"; then
		p6_has_fs "$d" || p6_recover "$d" "$dk" || return 1
		mkdir -p "$m"
		if ! err=$(mount -t ext4 -o "$P6_OPTS" "$d" "$m" 2>&1); then
			[ -n "$dk" ] || dk=$(_p6_disk "$d")
			if _p6_ioerr "$dk" || ! command -v e2fsck >/dev/null 2>&1; then
				p6_crit "mount $d on $m failed: $err"; return 1
			fi
			_p6_say "mount $d on $m failed ($err) — one e2fsck -p, then one more try"
			_p6_led_busy; t0=$(_p6_up)
			e2fsck -p "$d" >/dev/null 2>&1
			err=$(mount -t ext4 -o "$P6_OPTS" "$d" "$m" 2>&1) || { p6_crit "mount $d on $m failed after e2fsck -p: $err"; return 1; }
			_p6_repaired "$t0" "e2fsck -p (mount had failed)"
		fi
	fi
	# mounted (now, or by an earlier caller): the options are checked, not assumed
	o=$(awk -v m="$m" '$2==m{o=$4} END{print o}' /proc/mounts 2>/dev/null)
	case ",$o," in *,nodev,*) ;; *) o="" ;; esac
	case ",$o," in *,nosuid,*) ;; *) o="" ;; esac
	if [ -z "$o" ]; then
		mount -o "remount,$P6_OPTS" "$m" 2>/dev/null || { p6_crit "p6 options: cannot remount $m with $P6_OPTS"; return 1; }
	fi
	if ! r=$(_p6_layout "$m"); then
		p6_crit "p6 layout: $r — fix owner/mode as root then /etc/init.d/batdata-mount start, or re-flash"
		umount "$m" 2>/dev/null
		return 1
	fi
	_p6_uncrit
	_p6_repair_log "$m"
	return 0
}
