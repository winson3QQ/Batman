# Batman mesh-node provisioning, config-survival + observability — baked into the image
# instead of installed at deploy time onto a live node (the pre-v2.0 golden-node model in
# scripts/depersonalise.sh). Files-only package: everything is a shipped script/hook, no compile.
#
# Selected into an image with a diffconfig entry (CONFIG_PACKAGE_batman-provision=y) on
# boards/ekh-bcm2711 and boards/ekh-bcm2710. Lands in the read-only squashfs /rom, so the
# first-boot hooks (94/95/96/97/99) re-run once per fresh overlay — i.e. once per A/B slot
# flash, which is exactly what config-survival (#88/#89) needs and the deploy-time model
# cannot give.
#
# 3b RESOLVED (2026-09-13, verified on real hardware — Build #1 booted on a fresh A/B slot on
# manet01): the mesh BASELINE (deploy/provisioning/meshpoint-1.8.0.sh, shipped here as
# /usr/bin/meshpoint-1.8.0) IS baked as 94-batman-baseline, a uci-default numbered BEFORE 96 so
# 96's restored per-node delta overrides this baseline's placeholder values on a slot switch.
# The earlier open question ("does uci_apply_defaults run before wifi-device detection?") was
# answered by reading /etc/init.d/boot's actual source: `/sbin/wifi config` (hardware-detects
# the morse wifi-device into /etc/config/wireless) runs BEFORE `uci_apply_defaults` in the same
# boot() call — so wireless.$RADIO already exists when 94-batman-baseline runs. Confirmed by
# booting Build #1 (this package, pre-94) on manet01's A/B card slot B and reading the real
# init script; 94 itself is untested end-to-end pending Build #2.

include $(TOPDIR)/rules.mk

PKG_NAME:=batman-provision
PKG_VERSION:=1.0.0
PKG_RELEASE:=21
PKG_MAINTAINER:=Batman project
PKG_LICENSE:=MIT

include $(INCLUDE_DIR)/package.mk

define Package/batman-provision
  SECTION:=utils
  CATEGORY:=Utilities
  TITLE:=Batman mesh-node provisioning, config-survival & observability
  # parted + e2fsprogs: 95-batman-storage carves/mkfs the data partition.
  # sgdisk + resize2fs: 95-batman-storage step 1b/3b grows a pre-made GPT p6 to fill the card (#201);
  #   e2fsprogs alone does not ship resize2fs, and sgdisk (gdisk) is not in a minimal image.
  # block-mount: mount helpers. dropbear: dropbearkey used by 96 to fingerprint restored keys.
  # The mesh/observability tools (batctl, iw, uhttpd, logger, wget) are in the OpenMANET base.
  DEPENDS:=+parted +e2fsprogs +resize2fs +sgdisk +block-mount +dropbear +uci +blkid +batman-reboot
  PKGARCH:=all
endef

define Package/batman-provision/description
 First-boot hooks (95-batman-storage data partition, 99-halow-identity
 personalisation; #255: R on p5 is the state, applied by batconverge), and runtime
 observability services (joinwatch #127,
 halow-status health roll-up, meshled, batpower #122, flightrec #105) plus the
 verdict-first /cgi-bin/status, #14 /cgi-bin/mesh and root landing page, plus
 batman-faketime (#174): offline monotonic wall-clock persistence (no RTC/NTP).
 See docs/design/p5-config-partition.md and issues #88 #89 #127 #130 #14 #174.
endef

# files-only: nothing to build
define Build/Prepare
endef
define Build/Compile
endef

define Package/batman-provision/install
	$(INSTALL_DIR) $(1)/etc/uci-defaults $(1)/etc/init.d $(1)/usr/bin $(1)/usr/sbin $(1)/usr/lib/batman $(1)/usr/libexec $(1)/www/cgi-bin
	$(INSTALL_BIN) ./files/usr/libexec/batman-addr-defer $(1)/usr/libexec/batman-addr-defer
	# first-boot hooks (0755)
	$(INSTALL_BIN) ./files/etc/uci-defaults/94-batman-baseline        $(1)/etc/uci-defaults/94-batman-baseline
	$(INSTALL_BIN) ./files/etc/uci-defaults/92-batman-ramoops-fix        $(1)/etc/uci-defaults/92-batman-ramoops-fix
	$(INSTALL_BIN) ./files/etc/uci-defaults/95-batman-storage        $(1)/etc/uci-defaults/95-batman-storage
	$(INSTALL_BIN) ./files/etc/uci-defaults/97-batman-landing        $(1)/etc/uci-defaults/97-batman-landing
	$(INSTALL_BIN) ./files/etc/uci-defaults/98-batman-sysupgrade      $(1)/etc/uci-defaults/98-batman-sysupgrade
	$(INSTALL_BIN) ./files/etc/uci-defaults/99-halow-identity        $(1)/etc/uci-defaults/99-halow-identity
	$(INSTALL_BIN) ./files/etc/uci-defaults/99-batman-chanfix        $(1)/etc/uci-defaults/99-batman-chanfix
	# services
	$(INSTALL_BIN) ./files/etc/init.d/batconverge    $(1)/etc/init.d/batconverge
	$(INSTALL_BIN) ./files/etc/init.d/batpower       $(1)/etc/init.d/batpower
	$(INSTALL_BIN) ./files/etc/init.d/flightrec      $(1)/etc/init.d/flightrec
	$(INSTALL_BIN) ./files/etc/init.d/joinwatch      $(1)/etc/init.d/joinwatch
	$(INSTALL_BIN) ./files/etc/init.d/meshled        $(1)/etc/init.d/meshled
	$(INSTALL_BIN) ./files/etc/init.d/batman-faketime $(1)/etc/init.d/batman-faketime
	$(INSTALL_BIN) ./files/etc/init.d/batman-autocommit $(1)/etc/init.d/batman-autocommit
	$(INSTALL_BIN) ./files/etc/init.d/batman-reboot   $(1)/etc/init.d/batman-reboot
	$(INSTALL_BIN) ./files/etc/init.d/batman-omd-db $(1)/etc/init.d/batman-omd-db
	$(INSTALL_BIN) ./files/etc/init.d/batman-prestop-payload $(1)/etc/init.d/batman-prestop-payload
	# tools
	$(INSTALL_BIN) ./files/usr/bin/batman-version     $(1)/usr/bin/batman-version
	$(INSTALL_BIN) ./files/etc/uci-defaults/93-batman-version-banner $(1)/etc/uci-defaults/93-batman-version-banner
	$(INSTALL_BIN) ./files/usr/sbin/chpasswd         $(1)/usr/sbin/chpasswd
	$(INSTALL_BIN) ./files/usr/bin/halow-setkey       $(1)/usr/bin/halow-setkey
	$(INSTALL_BIN) ./files/usr/bin/halow-status       $(1)/usr/bin/halow-status
	$(INSTALL_BIN) ./files/usr/bin/joinwatch          $(1)/usr/bin/joinwatch
	$(INSTALL_BIN) ./files/usr/bin/batpower           $(1)/usr/bin/batpower
	$(INSTALL_BIN) ./files/usr/bin/flightrec          $(1)/usr/bin/flightrec
	$(INSTALL_BIN) ./files/usr/bin/meshled            $(1)/usr/bin/meshled
	$(INSTALL_BIN) ./files/usr/bin/meshpoint-1.8.0    $(1)/usr/bin/meshpoint-1.8.0
	$(INSTALL_BIN) ./files/usr/bin/meshtest           $(1)/usr/bin/meshtest
	# generic payload manager (#167): orchestrator + arbiter + shared guardian logic. Per-tenant
	# state (manifest/net.alloc/hardening.env/fw4 + the 4-line guardian init) lives on p6 under
	# apps/<tenant>/ and is restored after A/B flash by 95-batman-storage's #192 glob — NOT baked here.
	$(INSTALL_BIN) ./files/usr/bin/payload-run        $(1)/usr/bin/payload-run
	$(INSTALL_BIN) ./files/usr/bin/payload-arbiter    $(1)/usr/bin/payload-arbiter
	$(INSTALL_BIN) ./files/usr/bin/payload-teardown   $(1)/usr/bin/payload-teardown
	$(INSTALL_DATA) ./files/usr/lib/batman/payload-guardian.sh $(1)/usr/lib/batman/payload-guardian.sh
	# #274 §12: the guardian's supervised body, the shared container allowlist, and the stub template that
	# restore_payload_guardians renders (a p6 .init is never installed)
	$(INSTALL_DATA) ./files/usr/lib/batman/payload-guardian-run.sh $(1)/usr/lib/batman/payload-guardian-run.sh
	$(INSTALL_DATA) ./files/usr/lib/batman/payload-lib.sh $(1)/usr/lib/batman/payload-lib.sh
	$(INSTALL_DIR) $(1)/usr/share/batman
	$(INSTALL_DATA) ./files/usr/share/batman/payload-guardian.init.in $(1)/usr/share/batman/payload-guardian.init.in
	# #274: graceful tiered stop, shared by the guardian (K09) and batman-prestop-payload (K08)
	$(INSTALL_DATA) ./files/usr/lib/batman/payload-stop.sh $(1)/usr/lib/batman/payload-stop.sh
	# shared "in the mesh" test (joinwatch + batman-autocommit OTA gate, #209 S4-5)
	$(INSTALL_DATA) ./files/usr/lib/batman/meshjoin.sh $(1)/usr/lib/batman/meshjoin.sh
	$(INSTALL_DATA) ./files/usr/lib/batman/rundir.sh $(1)/usr/lib/batman/rundir.sh
	$(INSTALL_DATA) ./files/usr/lib/batman/p6.sh $(1)/usr/lib/batman/p6.sh
	$(INSTALL_DATA) ./files/usr/lib/batman/gate.sh $(1)/usr/lib/batman/gate.sh
	$(INSTALL_DATA) ./files/usr/lib/batman/fwcheck.sh $(1)/usr/lib/batman/fwcheck.sh
	$(INSTALL_DATA) ./files/usr/lib/batman/wireless-settle.sh $(1)/usr/lib/batman/wireless-settle.sh
	$(INSTALL_DATA) ./files/usr/lib/batman/prov-lock.sh $(1)/usr/lib/batman/prov-lock.sh
	$(INSTALL_DIR) $(1)/etc/sysctl.d
	$(INSTALL_DATA) ./files/etc/sysctl.d/90-batman.conf $(1)/etc/sysctl.d/90-batman.conf
	$(INSTALL_DATA) ./files/usr/lib/batman/otatrace.sh $(1)/usr/lib/batman/otatrace.sh
	$(INSTALL_DATA) ./files/usr/lib/batman/bootfacts.sh $(1)/usr/lib/batman/bootfacts.sh
	# offline monotonic wall-clock (#174): restore@S12 (after batdata-mount S11), save@K09 + periodic
	$(INSTALL_BIN) ./files/usr/sbin/batman-faketime   $(1)/usr/sbin/batman-faketime
	# #174 RTC (docs/design/174-rtc-boot-design-v5.md D1, D4, D9): batclock (S11) registers the DS3231, batman-timesrc
	# (S13) records where the clock came from and the NTP switch; time-bounds is the one constants file. BUILD (the hard
	# floor, O6) is 00:00 UTC of the image's build day: BATMAN_BUILD_DATE of the firmware stamp (files/etc/batman-build,
	# written by scripts/stamp-batman-build.sh before make). SOURCE_DATE_EPOCH is not used: OpenWrt takes it from the
	# base tree's version.date (2025-06 on OpenMANET 1.8.0), far older than the image. No stamp, or an unparsable or
	# implausible date = the build fails rather than ship a weak floor. A package not rebuilt keeps its older BUILD
	# (older = weaker, never later than the image).
	$(INSTALL_BIN) ./files/usr/sbin/batclock          $(1)/usr/sbin/batclock
	$(INSTALL_BIN) ./files/usr/sbin/batman-timesrc    $(1)/usr/sbin/batman-timesrc
	$(INSTALL_BIN) ./files/etc/init.d/batclock        $(1)/etc/init.d/batclock
	$(INSTALL_BIN) ./files/etc/init.d/batman-timesrc  $(1)/etc/init.d/batman-timesrc
	$(INSTALL_DIR) $(1)/usr/share/batman
	D=$$$$(sed -n 's/^BATMAN_BUILD_DATE=//p' $(TOPDIR)/files/etc/batman-build 2>/dev/null); B=$$$$([ -n "$$$$D" ] && date -u -d "$$$$D" +%s 2>/dev/null); [ -n "$$$$B" ] && [ "$$$$B" -gt 1735689600 ] && [ "$$$$B" -le "$$$$(date -u +%s)" ] || { echo "rtc-174: no usable BATMAN_BUILD_DATE in $(TOPDIR)/files/etc/batman-build [$$$$D]" >&2; exit 1; }; printf 'FLOOR=1735689600\nCEIL=4102444800\nBUILD=%s\n' "$$$$B" > $(1)/usr/share/batman/time-bounds
	# A/B slot operator (#89): the one audited place for slot apply/commit/rollback, shared with
	# scripts/ab-selftest.sh and /lib/upgrade/platform.sh. See docs/design/ab-sysupgrade-platform.md.
	$(INSTALL_BIN) ./files/usr/sbin/batman-slot       $(1)/usr/sbin/batman-slot
	# Pi 3 (bcm2710) firmware allow-list (#209 v4.3 D4): read by batman-slot apply on the node and by
	# the card builders in the repo (scripts/lib/pi3-fwpart.sh) — one copy, so they cannot drift.
	$(INSTALL_DIR) $(1)/usr/share/batman
	$(INSTALL_DATA) ./files/usr/share/batman/firmware-allowlist-bcm2710.sha256 $(1)/usr/share/batman/firmware-allowlist-bcm2710.sha256
	# #255 SL-7: the version floor (one line X.Y.Z; raised by the publisher only — scripts/check-min-version.sh)
	$(INSTALL_DATA) ./files/usr/share/batman/release-min-version $(1)/usr/share/batman/release-min-version
	# #405 §2.5 / §2.6: the A/B layout (one source for batman-slot, the card tools, make-boot-img.sh) and the verified
	# bootloader list ("<timestamp> <sha256 of the config lines>"; only grows, release-sign.sh row 11)
	$(INSTALL_DATA) ./files/usr/share/batman/ab-layout $(1)/usr/share/batman/ab-layout
	$(INSTALL_DATA) ./files/usr/share/batman/eeprom-verified $(1)/usr/share/batman/eeprom-verified
	# #211 health-gated auto-commit of an A/B trial slot (companion to batman-slot)
	$(INSTALL_BIN) ./files/usr/bin/batman-autocommit  $(1)/usr/bin/batman-autocommit
	# A/B platform.sh override (installed over /lib/upgrade/platform.sh by 98-batman-sysupgrade,
	# first boot; the feed cannot ship /lib/upgrade/platform.sh directly — base file clash).
	$(INSTALL_BIN) ./files/usr/lib/batman/platform-ab.sh $(1)/usr/lib/batman/platform-ab.sh
	# web
	$(INSTALL_BIN) ./files/www/cgi-bin/status $(1)/www/cgi-bin/status
	$(INSTALL_BIN) ./files/www/cgi-bin/bundle $(1)/www/cgi-bin/bundle
	$(INSTALL_BIN) ./files/www/cgi-bin/mesh   $(1)/www/cgi-bin/mesh
	# NOT /www/index.html — luci-base owns that path (build-time file clash); ship it under a
	# distinct name and let 97-batman-landing copy it over /www/index.html on first boot.
	$(INSTALL_DATA) ./files/www/index-batman.html $(1)/www/index-batman.html
endef

# Enable the runtime services in the built image. On a squashfs image build this runs with
# $${IPKG_INSTROOT} set (offline root); enable respects it and creates the rc.d symlinks at each
# init script's own START= number (batconverge S11, batman-omd-db S88, batpower S95, joinwatch S98,
# flightrec/meshled S99). VERIFY in CI that the symlinks land in the image.
define Package/batman-provision/postinst
#!/bin/sh
for s in batconverge batman-omd-db batpower flightrec joinwatch meshled batman-faketime batman-autocommit batman-reboot batman-prestop-payload; do
	if [ -x "$${IPKG_INSTROOT}/etc/init.d/$$s" ]; then
		"$${IPKG_INSTROOT}/etc/init.d/$$s" enable 2>/dev/null
	fi
done
[ -n "$${IPKG_INSTROOT}" ] || {
	for s in batpower flightrec joinwatch meshled batman-faketime; do   # batconverge: boot only (#255)
		/etc/init.d/$$s start 2>/dev/null
	done
}
exit 0
endef

$(eval $(call BuildPackage,batman-provision))
