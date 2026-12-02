#!/bin/sh
#
# depersonalise.sh - turn a fully-provisioned OpenMANET 1.8.0 node into a redistributable
# "golden" image. Run this ON the golden node, once, immediately before you power it off and
# read its SD card (docs/golden-image.md). It bakes the mesh baseline, strips per-device
# identity and the maintainer's secrets, and installs the first-boot hooks + runtime services
# so every card flashed from the image comes up unique and self-provisioned.
#
#   depersonalise.sh [--mesh-key K] [--ap-key K] [--mesh-id ID] [--channel N] [--country CC] [--bench]
#
# 1.8.0 layout: HaLow = the `morse` wifi-device (radio1 on a Pi 4), LAN = the `ahwlan` bridge
# (eth + bat0 + onboarding APs). Older releases (radio3 / setup-node2.sh) are not supported.
#
# Keys are a management-plane asset (#13): give the deployment's batch key with --mesh-key/--ap-key
# so the cards come up on the air. Without them the public placeholder CHANGE-ME-NOW is baked, and only the node's
# own guard keeps placeholder-key radios DOWN until `halow-setkey` is run over Ethernet: batconverge (#255, carried
# keys) in a v2.0 rom, or a halow-keyguard (#103) already on the node. This script no longer installs a guard, so on
# a node with neither (a stock OpenMANET rom) it refuses to bake the placeholder (security re-review #455 A M1).
#
# Addressing is OpenMANET's two-stage scheme (#11 decision): the image carries only a bootstrap
# 10.41.254.x; each card's openmanetd reserves a mesh-unique IP on first boot and reboots once.
# Find nodes by <hostname>.local, never by IP.
#
# --bench keeps the maintainer's authorized_keys and SSH enabled so a test flash stays reachable.
#   It stamps /etc/BENCH-IMAGE; never publish such an image.
#
# After it finishes: power off (do NOT reboot this node) and image the card.
set -e

MESH_KEY='CHANGE-ME-NOW'      # SAE mesh key   (same on every node of a deployment, >= 8 ch)
AP_KEY='CHANGE-ME-NOW'        # onboarding AP PSK
MESH_ID='openmanet1'          # 802.11s mesh id (same on every node)
CHANNEL='40'                  # S1G ch 40 = 922 MHz @ 4 MHz (42 = 2 MHz)
COUNTRY='US'                  # regdomain - installer MUST set their region (#92)
BENCH=0
while [ $# -gt 0 ]; do
	case "$1" in
		--mesh-key) MESH_KEY=$2; shift 2;; --ap-key) AP_KEY=$2; shift 2;; --mesh-id) MESH_ID=$2; shift 2;;
		--channel) CHANNEL=$2; shift 2;; --country) COUNTRY=$2; shift 2;; --bench) BENCH=1; shift;;
		*) echo "unknown arg $1"; exit 2;;
	esac
done

# The placeholder key is public: never baked without a guard on the node that keeps those radios down.
if { [ "$MESH_KEY" = CHANGE-ME-NOW ] || [ "$AP_KEY" = CHANGE-ME-NOW ]; } &&
	[ ! -e "${DEPERSONALISE_ROOT:-}/etc/init.d/batconverge" ] && [ ! -e "${DEPERSONALISE_ROOT:-}/etc/init.d/halow-keyguard" ]; then
	echo "refusing: the public placeholder key would go on the air — this node has no guard (no batconverge, no halow-keyguard)."
	echo "Give the deployment keys: --mesh-key K --ap-key K"
	exit 2
fi

HERE=$(cd "$(dirname "$0")" && pwd)
PROV="$HERE/../deploy/provisioning"
for f in meshpoint-1.8.0.sh halow-setkey batpower batpower.init flightrec flightrec.init joinwatch joinwatch.init meshjoin.sh rundir.sh wireless-settle.sh halow-status www/status www/bundle www/mesh www/index.html uci-defaults/95-batman-storage uci-defaults/96-batman-config-migrate batman-config-save; do
	[ -f "$PROV/$f" ] || { echo "missing $PROV/$f — stage the repo on the node (scripts/ + deploy/)"; exit 1; }
done
[ -f "$HERE/meshled.1.8.0" ] && [ -f "$HERE/meshled.init" ] || { echo "missing scripts/meshled.1.8.0 or meshled.init"; exit 1; }

echo "==> 1. mesh baseline (Mesh Point, bridge, ${CHANNEL} ${COUNTRY}, mesh_id ${MESH_ID})"
sh "$PROV/meshpoint-1.8.0.sh" -i "$MESH_ID" -k "$MESH_KEY" -c "$CHANNEL" -C "$COUNTRY"
# every card must reserve its own address: re-arm stage 2 and reset the bootstrap
uci set openmanetd.config.dhcpconfigured='0'
uci set network.ahwlan.ipaddr='10.41.254.1'      # first-boot hook randomises this
uci set dhcp.ahwlan.start='100'; uci set dhcp.ahwlan.limit='150'; uci -q delete dhcp.ahwlan.force

echo "==> 2. onboarding APs -> deployment key (placeholder unless --ap-key), low indoor 5 GHz profile"
for s in $(uci show wireless | sed -n "s/^wireless\.\([^.]*\)\.mode='ap'$/\1/p"); do
	uci set "wireless.$s.key=$AP_KEY"
	uci set "wireless.$s.ssid=halow-setup"     # first-boot hook renames to the card's hostname
	echo "    $s -> key $([ "$AP_KEY" = CHANGE-ME-NOW ] && echo PLACEHOLDER || echo set)"
done
# The 5 GHz AP only serves nearby phones (not the mesh): battery-friendly indoor profile;
# deployers run 'apower field' for range.
for r in $(uci show wireless | sed -n "s/^wireless\.\([^.]*\)\.band='5g'$/\1/p"); do
	uci set "wireless.$r.txpower=21"; uci set "wireless.$r.htmode=VHT20"
done

echo "==> 3. comms (PTT) -> enabled, web control source"
# openmanetd voice comms ON by default in web mode: browser/phone PTT over the mesh, no extra
# audio hardware needed (multicast 239.192.41.1). Edit only the enable/controlSource lines
# inside the comms: block of openmanetd's own config.
OMCFG=/etc/openmanetd/config.yml
if [ -f "$OMCFG" ]; then
	awk '
	/^[A-Za-z]/ { sec=$1 }
	{ if (sec=="comms:" && $1=="enable:")        { print "  enable: true"; next }
	  if (sec=="comms:" && $1=="controlSource:") { print "  controlSource: web"; next }
	  print }
	' "$OMCFG" > "$OMCFG.tmp" && mv "$OMCFG.tmp" "$OMCFG"
	echo "    comms enabled (web); PTT at https://<node>:8081"
fi

echo "==> 4. root password -> EMPTY (factory style; user MUST set one on first login)"
sed -i 's|^root:[^:]*:|root::|' /etc/shadow

if [ "$BENCH" = 1 ]; then
	echo "==> 5. --bench: keeping authorized_keys + SSH enabled (NOT for release)"
	uci set dropbear.main.enable='1'
	echo "bench image built $(date) — do not publish" > /etc/BENCH-IMAGE
else
	echo "==> 5. removing maintainer authorized_keys"
	rm -f /etc/dropbear/authorized_keys /root/.ssh/authorized_keys /etc/BENCH-IMAGE
fi
# Do NOT delete the SSH host keys here: on a live node being imaged over the network that kills
# dropbear mid-dd. The first-boot hook drops them so each card regenerates its own.
rm -f /etc/uhttpd.crt /etc/uhttpd.key 2>/dev/null || true   # self-signed TLS regenerates

echo "==> 6. hostname -> sentinel (first boot derives a unique one)"
uci set system.@system[0].hostname='halow-node'
uci commit

echo "==> 7. clearing per-device state"
rm -f /tmp/meshled.* /tmp/bat-hosts /root/.ash_history /etc/halow-keyguard.blocked
rm -f /etc/config/network.ula 2>/dev/null || true   # ULA regenerates
logread -c 2>/dev/null || true
# openmanetd's peer/reservation DB must not be inherited by the cards (stale peers, stale IP rows)
/etc/init.d/openmanetd stop 2>/dev/null || true
rm -f /etc/openmanetd/openmanetd.db /etc/openmanetd/openmanetd.db-wal /etc/openmanetd/openmanetd.db-shm

echo "==> 8. installing first-boot hooks"
cp "$PROV/uci-defaults/95-batman-storage" /etc/uci-defaults/95-batman-storage && chmod 0755 /etc/uci-defaults/95-batman-storage
echo "    /etc/uci-defaults/95-batman-storage (#88/#61)"
cp "$PROV/uci-defaults/96-batman-config-migrate" /etc/uci-defaults/96-batman-config-migrate && chmod 0755 /etc/uci-defaults/96-batman-config-migrate
cp "$PROV/batman-config-save" /usr/bin/batman-config-save && chmod 0755 /usr/bin/batman-config-save
echo "    /etc/uci-defaults/96-batman-config-migrate + /usr/bin/batman-config-save (#88/#89 config survival)"
echo "    NOTE: p5 is seeded per-card at deployment (batman-config-save --seed), not baked into the image (needs the card's p5)"
cat > /etc/uci-defaults/99-halow-identity <<'FIRSTBOOT'
#!/bin/sh
# 99-halow-identity — runs once on the card's first boot, then OpenWrt deletes it.
# Personalises the card so many nodes off one image do not collide.
# If 96-batman-config-migrate restored this slot's identity from a seeded p5 (an A/B slot switch,
# not a fresh card), do NOT re-personalise: deleting the host keys / resetting hostname, IP and
# dhcpconfigured below would undo the restore and change identity across the switch (#88/#89).
[ -f /etc/.batman-p5-restored ] && { rm -f /etc/.batman-p5-restored; echo "99-halow-identity: identity restored from p5 — skipping personalisation"; exit 0; }
# 1. unique hostname with OpenMANET's own scheme (e.g. BCM2711-47ee from the MAC label / eth0)
. /lib/functions/morse.sh 2>/dev/null
host=$(morse_generate_default_hostname 2>/dev/null)
if [ -z "$host" ]; then
	mac=$(cat /sys/class/net/eth0/address 2>/dev/null)
	sfx=$(echo "$mac" | sed 's/://g' | cut -c 9-12); [ -n "$sfx" ] || sfx=$(cut -c1-4 /proc/sys/kernel/random/uuid)
	host="halow-$sfx"
fi
uci set system.@system[0].hostname="$host"
echo "$host" > /proc/sys/kernel/hostname 2>/dev/null || true
# 2. onboarding AP SSID = hostname (stock behaviour), so a phone can tell nodes apart
for s in $(uci show wireless | sed -n "s/^wireless\.\([^.]*\)\.mode='ap'$/\1/p"); do
	uci set "wireless.$s.ssid=$host"
done
# 3. addressing: bootstrap only. openmanetd reserves the real IP after boot and reboots once (#11).
b=$(hexdump -n1 -e '1/1 "%u"' /dev/urandom 2>/dev/null || echo 7)
uci set network.ahwlan.ipaddr="10.41.254.$(( b % 253 + 2 ))"
uci set openmanetd.config.dhcpconfigured='0'
uci commit
# 4. unique SSH host keys: drop the master's; dropbear regenerates fresh ones when it starts
rm -f /etc/dropbear/dropbear_*_host_key
exit 0
FIRSTBOOT
chmod +x /etc/uci-defaults/99-halow-identity
echo "    /etc/uci-defaults/99-halow-identity (hostname, AP ssid, bootstrap IP, host keys)"

echo "==> 9. installing runtime services"
cp "$PROV/halow-setkey" /usr/bin/halow-setkey && chmod 0755 /usr/bin/halow-setkey
cp "$HERE/meshled.1.8.0" /usr/bin/meshled && chmod 0755 /usr/bin/meshled
cp "$HERE/meshled.init" /etc/init.d/meshled && chmod 0755 /etc/init.d/meshled && /etc/init.d/meshled enable
cp "$PROV/batpower" /usr/bin/batpower && chmod 0755 /usr/bin/batpower
cp "$PROV/batpower.init" /etc/init.d/batpower && chmod 0755 /etc/init.d/batpower && /etc/init.d/batpower enable
rm -f /etc/config/batpower   # the init writes defaults on first start (source=mock until the INA226 is fitted)
cp "$PROV/flightrec" /usr/bin/flightrec && chmod 0755 /usr/bin/flightrec
cp "$PROV/flightrec.init" /etc/init.d/flightrec && chmod 0755 /etc/init.d/flightrec && /etc/init.d/flightrec enable
mkdir -p /usr/lib/batman && cp "$PROV/meshjoin.sh" /usr/lib/batman/meshjoin.sh   # joinwatch sources it (#209 S5 review R5)
cp "$PROV/rundir.sh" /usr/lib/batman/rundir.sh   # #280: every component's root-only run dir
cp "$PROV/wireless-settle.sh" /usr/lib/batman/wireless-settle.sh   # #254 §19: netifd's word on the radio (halow-setkey, chanfix)
cp "$PROV/joinwatch" /usr/bin/joinwatch && chmod 0755 /usr/bin/joinwatch
cp "$PROV/joinwatch.init" /etc/init.d/joinwatch && chmod 0755 /etc/init.d/joinwatch && /etc/init.d/joinwatch enable
rm -f /etc/config/joinwatch   # the init writes defaults on first start
cp "$PROV/halow-status" /usr/bin/halow-status && chmod 0755 /usr/bin/halow-status
mkdir -p /www/cgi-bin
cp "$PROV/www/status" /www/cgi-bin/status && chmod 0755 /www/cgi-bin/status
cp "$PROV/www/bundle" /www/cgi-bin/bundle && chmod 0755 /www/cgi-bin/bundle
cp "$PROV/www/mesh" /www/cgi-bin/mesh && chmod 0755 /www/cgi-bin/mesh          # #14 L1 all-nodes console
cp "$PROV/www/index.html" /www/index.html                                     # root landing: status / mesh / LuCI
echo "    halow-setkey · meshled (1.8.0) · batpower (S95, #122) · flightrec (S99, #105)"
echo "    joinwatch (S98, #127) · halow-status (health roll-up) · verdict-first /cgi-bin/status · #14 /cgi-bin/mesh · root landing (phone on the AP -> http://<node-ip>/)"

echo "==> 10. no steady-state SD writes (#104): openmanetd DB -> tmpfs; ramoops console capture on"
# openmanetd's SQLite (peer gossip rows, rebuilt from alfred after boot) was the only steady
# writer on the rootfs overlay (~1.8-37 MiB/h). Its top-level `dbFile:` is configurable: keep
# it in RAM. Rewrite-or-insert (an existing on-overlay dbFile is replaced, not kept).
if [ -f "$OMCFG" ]; then
	awk 'BEGIN{v="dbFile: /tmp/run/openmanetd.db"} /^dbFile:/{print v; f=1; next} {print} END{if(!f) print v}' "$OMCFG" > "$OMCFG.tmp" && mv "$OMCFG.tmp" "$OMCFG"
	echo "    $(grep -E '^dbFile' "$OMCFG")"
else
	echo "    WARN: $OMCFG missing — openmanetd DB stays wherever the daemon defaults to"
fi
# rolling kernel console into the ramoops region (survives a watchdog reset): single owner of
# that edit is fix-ramoops-dtbo.sh (step 1 needs no dtc)
sh "$PROV/fix-ramoops-dtbo.sh" --console-only | sed 's/^/    /'

sync
echo
echo "DONE. Power this node OFF now (do NOT reboot) and image its card — docs/golden-image.md §2."
[ "$BENCH" = 1 ] && echo "BENCH image: maintainer SSH key kept. Do not publish."
[ "$MESH_KEY" = CHANGE-ME-NOW ] && echo "NOTE: mesh key is the placeholder — cards will boot with radios DOWN until halow-setkey."
exit 0
