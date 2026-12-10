#!/bin/sh
# tests/rtc174/gen-applets.sh <firmware tree> — regenerate openwrt-busybox-applets.txt from the firmware .config
# (CONFIG_BUSYBOX_DEFAULT_<APPLET>=y). Run after a busybox config change in the firmware; never hand-edit the list.
set -eu
FW=${1:?usage: gen-applets.sh <firmware tree>}
OUT=$(dirname "$0")/openwrt-busybox-applets.txt
{
echo "# busybox 1.36.1 applets enabled in the node image (ekh-bcm2711), generated from the firmware .config"
echo "# (CONFIG_BUSYBOX_DEFAULT_<APPLET>=y) by tests/rtc174/gen-applets.sh; each name in both _ and - spelling. Do not hand-edit."
echo "# Not there: stat, usleep, timeout, mountpoint, realpath. ash is also /bin/sh; test is also [ and [[."
grep -E "^CONFIG_BUSYBOX_DEFAULT_[A-Z0-9_]+=y" "$FW/.config" | sed "s/CONFIG_BUSYBOX_DEFAULT_//;s/=y//" \
 | grep -v "^FEATURE_\|^ASH_\|^SH_\|^LONG_OPTS\|^PLATFORM\|^INCLUDE_\|^STATIC\|^LFS\|^SHOW_\|^USE_\|^INSTALL\|^BUSYBOX\|^VERBOSE\|^DESKTOP\|^UNICODE\|^LAST_\|^SUID\|^NO_\|^EXTRA\|^CROSS\|^DEBUG\|^WERROR\|^PIE\|^NOMMU\|^BUILD\|^MD5_\|^SHA[0-9]*_\|^FLOAT\|^SYSLOG\|^PID_\|^IOCTL\|^HWCLOCK_\|^DEFAULT\|^LOCALE\|^HAVE_\|^EXPR_\|^LOGIN_\|^TRY_\|^MONOTONIC\|^TEST[12]\|^BASH_\|^SEAMLESS\|^PREFER_\|^NETMSG\|^LOCK\b" \
 | tr "A-Z" "a-z" | while read -r a; do echo "$a"; case "$a" in *_*) echo "$a" | tr _ -;; esac; done \
 | sort -u | tr "\n" " " | fold -s -w 110
echo; echo "sh [ [["
} > "$OUT"
