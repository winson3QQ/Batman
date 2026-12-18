# shellcheck shell=bash
# scripts/dv/slot-floor-255.sh — #255 SL-7 suites (docs/design/255-sl7-slots.md §4; trace docs/design/255-sl7-trace.md
# rows D1-D9 for the device side, V1 / F3 / T1 for the parts a running node can show without changing anything), sourced
# by daily-validation.sh after state-layout-255.sh (it uses sl_ssh / sl_tag). Each function prints PASS / FAIL lines
# and returns non-zero on any FAIL (or on no PASS).
#   tier A (no state change):
#     chk_slot_floor_255 <node...>  on each node: the image carries its version floor (one line X.Y.Z, at or below its
#                                   own release); the helper answers both comparisons (ge / lt / undecided);
#                                   `batman-slot boot-tidy` on the committed slot exits 0 and leaves [all] alone; a
#                                   `tryboot-other` on a node whose verdict is not f5 too-new / broken is refused on
#                                   purpose (rc != 0, no flag, no marker, no reboot); halow-status has its SLOTS line.
#                                   #405 tidy-lock (405-tidy-lock-design-v5.md §4.7): on an f5 too-new / broken node
#                                   neither is run (boot-tidy now tries the other slot and reboots); boot-tidy may wait
#                                   180 s for the slot lock, so this section's ssh limit is 300 s; a boot-tidy that gives
#                                   up on the lock (rc 14) is a FAIL "slot lock held"; a tryboot-other refused by the lock
#                                   (rc 14) is a FAIL, only a refusal on the verdict passes.
# A pre-SL-7 image (no /rom/usr/share/batman/release-min-version) makes the suite print ONE line
# "FAIL pre-SL-7 image: <node> runs <version>" and do nothing else (KNOWN #255 ⑤ until it ships).
# The scenario tests (D1-D9: test images, an OTA, a disabled slot, R a slot cannot read) change the node and need
# test-signed images: they are run by hand from the private runbook, not by this unit.
sl7_fixed() {   # $1 node
	local v; v=$(sl_ssh "$1" 20 'sed -n "s/^BATMAN_VERSION=//p" /etc/batman-build; [ -r /rom/usr/share/batman/release-min-version ] && echo FIXED')
	grep -q FIXED <<< "$v" && return 0; echo "FAIL pre-SL-7 image: $1 runs $(head -1 <<< "$v") (no release-min-version)"; return 1; }

chk_slot_floor_255() {
	local n r=0
	for n in "$@"; do
		sl7_fixed "$n" || { r=1; continue; }
		sl_ssh "$n" 300 '
			# 1. the floor: one line X.Y.Z, not above this image'"'"'s release X.Y.Z
			f=/rom/usr/share/batman/release-min-version; v=$(sed -n "s/^BATMAN_VERSION=//p" /rom/etc/batman-build)
			if [ -f "$f" ] && [ ! -L "$f" ] && [ "$(grep -c "" "$f")" = 1 ] && head -n 1 "$f" | grep -Eqx "[0-9]+\.[0-9]+\.[0-9]+"; then
				fl=$(head -n 1 "$f")
				a=$(batman-provhelper --version-ge "$v" "$fl" 2>/dev/null); rc=$?
				[ "$rc:$a" = "0:ge" ] && echo "PASS floor $fl, this release $v is not below it" || echo "FAIL floor $fl vs this release $v: helper said rc $rc [$a]"
			else echo "FAIL $f is missing or not one line X.Y.Z"; fi
			# 2. the helper answers both comparisons with a word (an older helper only exits non-zero)
			o=$(batman-provhelper --version-ge 1.5.13 1.5.14; echo "rc=$?"; batman-provhelper --version-cmp 1.5.20-rel.1 1.5.20-wsl.1; echo "rc=$?")
			[ "$(echo $o)" = "lt rc=1 undecided: not comparable rc=2" ] && echo "PASS helper --version-ge / --version-cmp answer (lt / undecided)" || echo "FAIL helper comparisons answered [$(echo $o)]"
			# the verdict of this boot: the run dir as the node defines it (rundir.sh), a regular file (the read of chk_sl_verdict_255)
			. /usr/lib/batman/rundir.sh; R=$RUNDIR; vd=""; [ -f $R/verdict ] && [ ! -L $R/verdict ] && vd=$(head -n 1 $R/verdict | cut -d" " -f3-)
			# 3. boot-tidy on the committed slot: rc 0, [all] unchanged; never on an f5 too-new / broken node (#405: it
			# would try the other slot and reboot); rc 14 = the slot lock stayed held for its whole bound (180 s)
			ab0=$(cat /boot/autoboot.txt 2>/dev/null | md5sum)
			case "$vd" in "f5 too-new"|"f5 broken") echo "PASS boot-tidy not run: this node IS $vd (it would try the other slot and reboot)" ;;
			*)	if batman-slot is-trial >/dev/null 2>&1; [ $? = 1 ]; then
					o=$(batman-slot boot-tidy 2>&1); rc=$?
					if [ "$rc" = 14 ]; then echo "FAIL boot-tidy rc 14: slot lock held for the whole bound: $(echo "$o" | tail -1 | cut -c1-90)"
					elif [ "$rc" = 0 ] && [ "$(cat /boot/autoboot.txt | md5sum)" = "$ab0" ]; then echo "PASS boot-tidy rc 0, [all] unchanged ($(echo "$o" | tail -1 | cut -c1-90))"
					else echo "FAIL boot-tidy rc $rc or autoboot.txt changed: $(echo "$o" | tail -2 | tr "\n" " ")"; fi
				else echo "PASS boot-tidy not run: this boot is a trial (it would do nothing)"; fi ;;
			esac
			# 4. tryboot-other on a node that is not f5 too-new / broken: refused on purpose (on the verdict, not on the
			# slot lock: rc 14 is not a pass), nothing armed or written
			case "$vd" in "f5 too-new"|"f5 broken") echo "PASS tryboot-other not probed: this node IS $vd (the scenario test covers it)" ;;
			*)	mk0=$([ -e /boot/BATMAN-TRYOTHER ] && echo yes || echo no)
				o=$(batman-slot tryboot-other 2>&1); rc=$?
				g=$(vcmailbox 0x00030064 4 4 0 2>/dev/null | awk "{print \$6}")
				mk1=$([ -e /boot/BATMAN-TRYOTHER ] && echo yes || echo no)
				if [ "$rc" = 14 ]; then echo "FAIL tryboot-other refused by the slot lock (rc 14), not by the verdict [$vd]: $(echo "$o" | tail -1 | cut -c1-90)"
				elif [ "$rc" != 0 ] && ! echo "$o" | grep -qi usage && [ "$(( ${g:-0} ))" = 0 ] && [ "$mk1" = "$mk0" ]; then echo "PASS tryboot-other refused on verdict [$vd]: $(echo "$o" | tail -1 | cut -c1-100)"
				else echo "FAIL tryboot-other on verdict [$vd]: rc $rc flag [$g] marker $mk0->$mk1: $(echo "$o" | tail -1)"; fi ;;
			esac
			# 5. halow-status reports the slot story
			halow-status 2>/dev/null | grep -q "^SLOTS " && echo "PASS halow-status has its SLOTS line: $(halow-status 2>/dev/null | sed -n "s/^SLOTS *//p" | cut -c1-90)" || echo "FAIL halow-status has no SLOTS line"
			echo SLDONE' | sl_tag "$n" || r=1
	done
	return $r
}
