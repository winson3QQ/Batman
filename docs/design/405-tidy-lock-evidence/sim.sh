#!/bin/sh
# runs ON the node: restart provhelper, then like autocommit run boot-tidy D s later; record lock holders meanwhile
D=${1:-2}
( e=$(( $(cut -d. -f1 /proc/uptime) + 12 )); while [ "$(cut -d. -f1 /proc/uptime)" -lt $e ]; do
  for p in /proc/[0-9]*; do for fd in $p/fd/*; do case "$(readlink $fd 2>/dev/null)" in *batman-slot.flock) echo "  $(cut -d' ' -f1 /proc/uptime) holder pid=${p#/proc/} cmd=$(tr '\0' ' ' < $p/cmdline 2>/dev/null)";; esac; done; done
  sleep 0.2; done ) > /tmp/sim-holders &
t0=$(cut -d' ' -f1 /proc/uptime); /etc/init.d/batman-provhelper restart; echo "restart at $t0"
sleep $D; t1=$(cut -d' ' -f1 /proc/uptime); batman-slot boot-tidy >/dev/null 2>/tmp/bt.err; rc=$?
echo "boot-tidy at $t1 rc=$rc $(tail -1 /tmp/bt.err)"
wait; sort -u /tmp/sim-holders | awk '{k=$3" "$4" "$5" "$6" "$7; if(!(k in f)){f[k]=$1} l[k]=$1} END{for(k in f) print "  "f[k]" .. "l[k]"  "k}' | sort -n
