#!/bin/sh
# bench-only boot recorder (#405 tidy-lock T-R0): who HOLDS the slot flock (from /proc/locks) during the first 60 s
O=/tmp/w14.log; : > $O; f=/tmp/run/batman/batman-slot.flock; ino=""; last=""
while :; do
	u=$(cut -d' ' -f1 /proc/uptime); [ "${u%.*}" -ge 60 ] && break
	[ -z "$ino" ] && [ -e $f ] && ino=$(ls -i $f | awk '{print $1}') && echo "$u lockfile inode $ino" >> $O
	[ -n "$ino" ] || continue
	cur=$(grep ":$ino " /proc/locks | awk '{for(i=1;i<=NF;i++) if($i ~ /:.*:/){print $(i-1); break}}' | sort -u | tr '\n' ' ')
	if [ "$cur" != "$last" ]; then
		d=""; for q in /proc/[0-9]*; do for fd in $q/fd/*; do case "$(readlink $fd 2>/dev/null)" in *batman-slot.flock) d="$d [${q#/proc/} $(tr '\0' ' ' < $q/cmdline 2>/dev/null | cut -c1-60)]";; esac; done; done
		echo "$u lockpid=${cur:-none} fd-open:${d:- none}" >> $O; last=$cur
	fi
done
echo "$(cut -d' ' -f1 /proc/uptime) end" >> $O
