#!/bin/bash
# tests/463/addr-defer-463.sh <batman-addr-defer> — #463 design v3 §5.7, trace O1.
# The address reservation of openmanetd never runs: the decider defers in EVERY state, and `why` never answers "-".
# Same stubbed sandbox as tests/prov-p1/addr-defer.sh (no root, no node).
# Negative control on main 970a2e91: tryboot=0 with marker 0, absent or 2 -> stock (why "-").
set -u
DEC=$1; INIT=${2:-}; T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/run"; chmod 700 "$T/run"; fails=0
ok(){ echo "ok   $*"; }; no(){ echo "FAIL $*"; fails=$((fails+1)); }
# stubs driven by files: $T/dt (tryboot byte), $T/ubus.out, $T/pidof.rc
cat > "$T/bin/hexdump" <<EOF
#!/bin/sh
cat $T/dt
EOF
cat > "$T/bin/ubus" <<EOF
#!/bin/sh
[ "\$1" = -t ] || exit 1          # a call without a timeout is wrong (A12-m5)
[ -f $T/ubus.fail ] && exit 1
cat $T/ubus.out
EOF
cat > "$T/bin/pidof" <<EOF
#!/bin/sh
exit \$(cat $T/pidof.rc)
EOF
printf '#!/bin/sh\necho "$*" >> %s/logger.out\n' "$T" > "$T/bin/logger"
printf '#!/bin/sh\nexec "$@"\n' > "$T/bin/setsid"
# uci stub (#439): `uci -q get openmanetd.config.dhcpconfigured` prints the value and rc 0, or nothing and rc 1 (the
# real tool's answer for a missing key AND for a failure: the decider must not rely on the rc)
cat > "$T/bin/uci" <<EOF
#!/bin/sh
[ "\$1 \$2 \$3" = "-q get openmanetd.config.dhcpconfigured" ] || exit 1
[ -s $T/uci.val ] || exit 1
cat $T/uci.val
EOF
# the fake init: records a start; hangs while $T/hang exists
cat > "$T/omd.init" <<EOF
#!/bin/sh
echo "\$1 \$\$ LEAK=\${BATMAN_FAULT_INJECT:-none}" >> $T/starts
while [ -f $T/hang ]; do sleep 1; done
EOF
chmod +x "$T"/bin/* "$T/omd.init"
printf 'batman_rundir(){ [ -f %s/nornd ] && return 1; return 0; }\nbatman_tmp(){ mktemp %s/run/t.XXXXXX; }\nRUNDIR=%s/run\n' "$T" "$T" "$T" > "$T/rundir.sh"
sed -e "s#/usr/lib/batman/rundir.sh#$T/rundir.sh#g" -e "s#^OMCFG=.*#OMCFG=$T/omcfg#" -e "s#/etc/init.d/openmanetd#$T/omd.init#g" -e "s#env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin #env -i PATH=$T/bin:/usr/bin:/bin #" "$DEC" > "$T/dec"; chmod +x "$T/dec"
D="$T/dec"; export PATH="$T/bin:$PATH"
tryboot(){ printf '%s' "$1" > "$T/dt"; }
envp(){ case "$1" in present) printf '{"openmanetd":{"instances":{"instance1":{"running":true,"pid":5,"env":{"ALFRED.DATATYPES.ADDRESSRESERVATION":"false"}}}}}' > "$T/ubus.out";;
	absent) printf '{"openmanetd":{"instances":{"instance1":{"running":true,"pid":5}}}}' > "$T/ubus.out";;
	noinst) printf '{"openmanetd":{}}' > "$T/ubus.out";; esac; rm -f "$T/ubus.fail"; }
reset(){ rm -f "$T/run"/* "$T/starts" "$T/hang" "$T/nornd" "$T/logger.out"; echo 0 > "$T/pidof.rc"; echo cfg > "$T/omcfg"; chmod 600 "$T/omcfg"; echo 0 > "$T/uci.val"; }
marker(){ case "$1" in absent) : > "$T/uci.val" ;; nofile) rm -f "$T/omcfg" ;; *) echo "$1" > "$T/uci.val" ;; esac; }


dec(){ "$D" >/dev/null 2>&1; [ $? = 0 ] && echo defer || echo stock; }
for tb in 00000000 00000001; do
  for m in 0 absent 1 2 nofile; do
    for committed in no yes; do
      reset; tryboot $tb; marker $m; [ $committed = yes ] && : > "$T/run/slot-committed"
      w=$("$D" why); d=$(dec)
      if [ "$d" = defer ] && [ "$w" != "-" ] && [ -n "$w" ]; then ok "463 tryboot=$tb marker=$m committed=$committed -> defer (why $w)"
      else no "463 tryboot=$tb marker=$m committed=$committed -> $d (why '$w'), want defer"; fi
    done
  done
done
# the plain case (committed boot, nothing reserved) names the new reason
reset; tryboot 00000000; marker 0; [ "$("$D" why)" = ours ] && ok "463 committed, unreserved -> why ours" || no "463 committed, unreserved: why '$("$D" why)', want ours"
# reconcile never starts openmanetd stock any more
reset; tryboot 00000000; marker 0; envp present; "$D" reconcile >/dev/null 2>&1; sleep 1; [ ! -f "$T/starts" ] && ok "463 reconcile leaves the deferred instance alone" || no "463 reconcile restarted openmanetd"
echo "fails=$fails"; [ $fails = 0 ]
