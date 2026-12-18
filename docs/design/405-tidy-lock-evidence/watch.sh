#!/bin/sh
# runs ON the node: every 0.5 s until uptime 45, list every process with batman-slot.flock open + its cmdline
while :; do
  u=$(cut -d' ' -f1 /proc/uptime); i=${u%.*}; [ "$i" -ge 45 ] && break
  for p in /proc/[0-9]*; do
    for fd in $p/fd/*; do
      case "$(readlink $fd 2>/dev/null)" in *batman-slot.flock) echo "$u pid=${p#/proc/} ppid=$(awk '/^PPid/{print $2}' $p/status) cmd=$(tr '\0' ' ' < $p/cmdline)";; esac
    done
  done
  sleep 0.5
done
