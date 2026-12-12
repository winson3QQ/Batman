#!/bin/bash
# t2.sh — #405 T2 (48 MiB part): paired tryboot timing of slot A, 24 MiB vs 48 MiB boot.img, alternating.
# Runs from slot B. Every boot of A is a tryboot (power loss clears it). Stops at the first boot that does not return.
cd /c/src/v203/exp || exit 1
H='fe80::da3a:ddff:fef8:45d7%17'; B="-6 -o BatchMode=yes -o LogLevel=ERROR"
KB=/c/src/v203/kh-45d7; KA=/c/src/v203/kh-45d7-A
declare -A IMG=([24]=boot-ab.img [48]=boot-48.img)
declare -A SHA=([24]=164875ca6ca45877d43b253848fd2aeeeaada89caeabbb0e90b4aa7ea99fe6c7 [48]=6be8fbdad2ba3c5f076fd4eced57155a29c94d2076fd8c14bcb2a90161c03065)
now() { date +%s.%N; }
poll() { # $1 known_hosts; prints seconds waited, or STUCK after 240 s
	local t0=$2 t
	while :; do
		t=$(now); awk -v a="$t" -v b="$t0" 'BEGIN{exit !(a-b>240)}' && { echo STUCK; return 1; }
		ssh $B -o ConnectTimeout=1 -o UserKnownHostsFile=$1 root@"$H" true 2>/dev/null && { awk -v a="$(now)" -v b="$t0" 'BEGIN{printf "%.1f", a-b}'; return 0; }
		ping -n 2 127.0.0.1 >/dev/null
	done
}
facts='echo "up=$(cut -d" " -f1 /proc/uptime) $(grep -o "batman_slot=[AB]" /proc/cmdline) part=$(hexdump -v -e "1/1 \"%02x\"" /proc/device-tree/chosen/bootloader/partition) try=$(hexdump -v -e "1/1 \"%02x\"" /proc/device-tree/chosen/bootloader/tryboot) img=$(ls -l /boot/boot.img | awk "{print \$5}")"'
for round in 1 2 3; do
	for v in 48 24; do
		ssh $B -o ConnectTimeout=6 -o UserKnownHostsFile=$KB root@"$H" 'cat > /tmp/t2.img' < "${IMG[$v]}" || { echo "upload failed"; exit 2; }
		ssh $B -o ConnectTimeout=6 -o UserKnownHostsFile=$KB root@"$H" "set -e; [ \"\$(sha256sum /tmp/t2.img | cut -d' ' -f1)\" = ${SHA[$v]} ]; touch /tmp/batman-autocommit.hold; rm /boot/boot.img; cp /tmp/t2.img /boot/boot.img; sync; [ \"\$(sha256sum /boot/boot.img | cut -d' ' -f1)\" = ${SHA[$v]} ]; vcmailbox 0x00038064 4 4 1 >/dev/null; (sleep 1; reboot) >/dev/null 2>&1 &" || { echo "install $v failed"; exit 2; }
		t0=$(now); w=$(poll $KA "$t0") || { echo "round $round ${v}MiB: STUCK at $(date -u +%H:%M:%SZ)"; exit 3; }
		f=$(ssh $B -o ConnectTimeout=6 -o UserKnownHostsFile=$KA root@"$H" "$facts")
		echo "round $round ${v}MiB: ssh_after=${w}s $f"
		ssh $B -o ConnectTimeout=6 -o UserKnownHostsFile=$KA root@"$H" '(sleep 1; reboot) >/dev/null 2>&1 &'
		t0=$(now); w=$(poll $KB "$t0") || { echo "return to B: STUCK at $(date -u +%H:%M:%SZ)"; exit 3; }
		echo "  back on B after ${w}s: $(ssh $B -o ConnectTimeout=6 -o UserKnownHostsFile=$KB root@"$H" "$facts")"
	done
done
echo "final slot A image: $(ssh $B -o ConnectTimeout=6 -o UserKnownHostsFile=$KB root@"$H" 'sha256sum /boot/boot.img; rm -f /tmp/t2.img')"
date -u +"T2 done %H:%M:%SZ"
