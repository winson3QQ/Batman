#!/bin/sh
# ON the node: does procd's stop of an instance reach the instance's children? Uses a throwaway service, not autocommit.
cat > /tmp/bt14-svc.sh <<'X'
#!/bin/sh
sh -c 'trap "echo child-got-TERM >> /tmp/bt14-stop.log; exit 143" TERM; while :; do sleep 1; done' &
wait
X
chmod 755 /tmp/bt14-svc.sh; rm -f /tmp/bt14-stop.log
cat > /tmp/bt14.init <<'X'
#!/bin/sh /etc/rc.common
USE_PROCD=1
start_service() { procd_open_instance; procd_set_param command /tmp/bt14-svc.sh; procd_close_instance; }
X
chmod 755 /tmp/bt14.init
/tmp/bt14.init start; sleep 2
echo "before: $(ps w | grep -c '[w]hile :; do sleep 1')" children
/tmp/bt14.init stop; sleep 6
echo "after stop: $(ps w | grep -c '[w]hile :; do sleep 1') children alive; log: $(cat /tmp/bt14-stop.log 2>/dev/null)"
for p in $(ps w | grep '[w]hile :; do sleep 1' | awk '{print $1}'); do kill -TERM $p; done
rm -f /tmp/bt14.init /tmp/bt14-svc.sh
command -v timeout && timeout --help 2>&1 | head -3
