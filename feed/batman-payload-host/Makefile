# Batman payload-host meta-package (#159) — bakes the Docker engine into the image so a
# payload-host node gets a container runtime from the image, not from a manual 43-package
# offline opkg install (the bench expedient proven on manet01 during #98). One dependency
# closure, one tracked toggle.
#
# Two packages from this Makefile (#209 S4-4):
#   batman-payload-host  Docker engine closure + dockerd data-root + the tenant-agnostic
#                        first-boot image loader. BOTH SoCs (Pi 4 bcm2711, Pi 3A+ bcm2710).
#   batman-payload-ots   the OpenTAKServer tenant's baked golden config. Pi 4 ONLY: the OTS
#                        core stack idles at ~620 MiB (deploy/ots/README.md) and a Pi 3A+ has
#                        512 MB. Pulled in automatically on bcm2711 by a conditional DEPENDS of
#                        batman-payload-host, so existing Pi 4 build configs (which select only
#                        batman-payload-host) keep shipping it without a firmware-repo change.
# bcm2710 additionally needs memcg in its kernel bootargs (firmware repo, #209 S4-6), or
# batman-autocommit's docker gate refuses to commit ("no memcg controller").
#
# WHY a meta-package (review M3): selecting the 43 packages as loose CONFIG_PACKAGE_*=y
# lines had the "kmod stays =m" trap — a kmod dragged in only as a transitive dep does
# not flip to =y and is left out of the squashfs. A meta-package with an explicit DEPENDS
# closure forces every one of them into the image and gives a single audited toggle.
#
# The DEPENDS set is the runtime closure captured on manet01 and recorded in
# deploy/payload-host-packages.txt, MINUS two categories:
#   1. cgroupfs-mount (see below, review B1).
#   2. ABI-versioned auto-split libraries (libmount1, liblzo2, libxtables12,
#      libiptext0, libiptext6-0, libiptext-nft0). These are NOT buildable package
#      symbols — opkg auto-generates them (with the soname version suffix) from their
#      source packages (util-linux, lzo, iptables). They cannot be DEPENDS targets and
#      are pulled in transitively when btrfs-progs / dockerd / iptables-nft are selected.
#   Everything else — top-level userspace AND every kmod (the "=m trap" packages) — is
#   listed explicitly. scripts/check-payload-host-sync.sh treats those two categories as
#   the allowed delta between this DEPENDS set and payload-host-packages.txt.
#
#   cgroupfs-mount is deliberately NOT installed (review B1). Its init swaps procd's
#   cgroup-v2 hierarchy for a v1 layout at S01; with no CONFIG_CGROUP_DEVICE in this
#   kernel, dockerd then dies with "Devices cgroup isn't mounted." Docker uses cgroup v2
#   here, so the mount script must be absent, not merely disabled. dockerd's DEPENDS does
#   NOT pull cgroupfs-mount (it is only referenced in dockerd/Config.in), so leaving it
#   out of this closure keeps it out of the image.
#
# scripts/check-payload-host-sync.sh (CI) asserts this DEPENDS set == payload-host-packages.txt
# minus cgroupfs-mount, so the two repos (firmware seed vs this feed) cannot drift (review M2).
#
# memcg: enabling the memory cgroup controller is NOT done here — it is a kernel DTB fix
# in the firmware fork (patch 950-1446, drops cgroup_disable=memory from the bcm2711
# bootargs). See docs/design and issue #109/#98.

include $(TOPDIR)/rules.mk

PKG_NAME:=batman-payload-host
PKG_VERSION:=1.0.0
PKG_RELEASE:=8
PKG_MAINTAINER:=Batman project
PKG_LICENSE:=MIT
# #405 A (owner decision 4, design 405-card-ots-design-v8.md §4.4a): the package is re-prepared (and its install, with
# the consistency check below, re-run) when deploy/ots or the check itself changes — OpenWrt otherwise looks only at
# this package directory (include/package.mk STAMP_PREPARED / Build/Autoclean) and an incremental build would ship
# a stale snapshot.
PKG_FILE_DEPENDS:=$(CURDIR)/../../deploy/ots $(CURDIR)/../../scripts/ci/ots-check/ots-images-consistent.sh

include $(INCLUDE_DIR)/package.mk

define Package/batman-payload-host
  SECTION:=utils
  CATEGORY:=Utilities
  TITLE:=Batman payload-host (Docker engine) meta-package [#159]
  URL:=https://github.com/winson3QQ/Batman
  # Raspberry Pi targets: Pi 4 (bcm2711) and Pi 3A+ (bcm2710, #209). The OTS tenant config is
  # a separate package that only bcm2711 pulls in (conditional dependency below).
  DEPENDS:=@(TARGET_bcm27xx_bcm2711||TARGET_bcm27xx_bcm2710) \
    +TARGET_bcm27xx_bcm2711:batman-payload-ots \
    +btrfs-progs \
    +ca-certificates \
    +containerd \
    +docker \
    +dockerd \
    +ip6tables-nft \
    +iptables-mod-extra \
    +iptables-nft \
    +kmod-br-netfilter \
    +kmod-crypto-blake2b \
    +kmod-crypto-xxhash \
    +kmod-fs-btrfs \
    +kmod-ip6tables \
    +kmod-ipt-conntrack \
    +kmod-ipt-core \
    +kmod-ipt-extra \
    +kmod-ipt-nat \
    +kmod-ipt-nat6 \
    +kmod-ipt-physdev \
    +kmod-lib-raid6 \
    +kmod-lib-xor \
    +kmod-lib-xxhash \
    +kmod-lib-zlib-deflate \
    +kmod-lib-zlib-inflate \
    +kmod-lib-zstd \
    +kmod-nf-ipt \
    +kmod-nf-ipt6 \
    +kmod-nf-ipvs \
    +kmod-nf-nat6 \
    +kmod-nft-compat \
    +kmod-veth \
    +libseccomp \
    +mount-utils \
    +runc \
    +tini \
    +xtables-nft
  PKGARCH:=all
endef

define Package/batman-payload-host/description
 Meta-package that pulls the full Docker engine closure (dockerd/containerd/runc +
 iptables-nft + kernel modules) into the image, so a payload-host node ships with a
 container runtime instead of needing a manual offline opkg install. Pi 4 and Pi 3A+.
 Ships a uci-default that points dockerd's data-root at the persistent data partition
 (/opt/batdata/docker) and enables the service, plus the tenant-agnostic first-boot
 image loader. See #159 #119 #98 #68 #209.
endef

define Package/batman-payload-ots
  SECTION:=utils
  CATEGORY:=Utilities
  TITLE:=Batman OpenTAKServer tenant golden config [#162]
  URL:=https://github.com/winson3QQ/Batman
  # Pi 4 only (RAM: OTS idles at ~620 MiB, a Pi 3A+ has 512 MB). No "+batman-payload-host":
  # batman-payload-host already selects this package on bcm2711, and a select in both directions
  # is a Kconfig recursive dependency. It is only ever pulled in through batman-payload-host.
  DEPENDS:=@TARGET_bcm27xx_bcm2711
  PKGARCH:=all
endef

define Package/batman-payload-ots/description
 The OpenTAKServer tenant's declarative, non-secret config baked read-only into the
 image (docs/design/payload-config-golden.md); batdata-mount refreshes an existing p6
 tenant from it on every boot. Pi 4 (bcm2711) only.
endef

# files-only meta-package: the value is the DEPENDS closure + the data-root uci-default.
define Build/Prepare
endef
define Build/Compile
endef

define Package/batman-payload-host/install
	$(INSTALL_DIR) $(1)/etc/uci-defaults
	$(INSTALL_BIN) ./files/etc/uci-defaults/99-batman-payload-docker $(1)/etc/uci-defaults/99-batman-payload-docker
	# #159/#216 flash-and-go first-boot payload image bootstrap (generalized over tenants). Ship the
	# init script (0755) AND its S95 rc.d link so the service is ENABLED in the built image — the PR
	# added these under files/ but the install rule must copy them (a from-feed build omitted them
	# otherwise; the firmware-fork overlay had masked the gap).
	$(INSTALL_DIR) $(1)/etc/init.d $(1)/etc/rc.d
	$(INSTALL_BIN) ./files/etc/init.d/batman-ots-firstload $(1)/etc/init.d/batman-ots-firstload
	$(LN) ../init.d/batman-ots-firstload $(1)/etc/rc.d/S95batman-ots-firstload
endef

define Package/batman-payload-ots/install
	# #405 A (owner decision 4): the image tags this firmware wants (ots.manifest) must be the image set it carries
	# (deploy/ots/images.*), or the BUILD fails here — never found on a node. No images.* yet: only the legacy tags.
	sh ../../scripts/ci/ots-check/ots-images-consistent.sh ../../deploy/ots
	# the signed preload list (not payload-golden: nothing on the node reads it; card405.sh, R11 and record() do)
	if [ -f ../../deploy/ots/images.sha256 ]; then \
		$(INSTALL_DIR) $(1)/usr/share/batman/payload-images/opentakserver || exit 1; \
		for f in sha256 size source tags; do \
			$(INSTALL_DATA) ../../deploy/ots/images.$$$$f $(1)/usr/share/batman/payload-images/opentakserver/images.$$$$f || exit 1; \
		done; \
	fi
	# payload config golden (docs/design/payload-config-golden.md): bake the OTS tenant's declarative,
	# non-secret config as the read-only source of truth. batdata-mount refreshes p6 from this on every
	# boot (refresh-existing-only), so an A/B reflash converges the p6 manifest to the image (unless-stopped)
	# with zero intervention. Copied AT BUILD TIME from the single source deploy/ots (NOT a committed 2nd
	# copy — review B1); cwd here is the package dir (same as ./files above), so ../../deploy/ots is the
	# repo's deploy/ots (feed = full Batman repo). check-payload-manifest.sh cmp-gates the two in CI.
	# Executable config (.sh/.init/.fw4.uci) installed 0755 so cp -p on-node preserves +x (review M1);
	# the rest 0644. Images and secrets are NOT baked (they stay on p6).
	$(INSTALL_DIR) $(1)/usr/share/batman/payload-golden/opentakserver
	$(INSTALL_BIN)  ../../deploy/ots/batman-payload-opentakserver.init $(1)/usr/share/batman/payload-golden/opentakserver/batman-payload-opentakserver.init
	$(INSTALL_BIN)  ../../deploy/ots/ots.fw4.uci                        $(1)/usr/share/batman/payload-golden/opentakserver/ots.fw4.uci
	$(INSTALL_BIN)  ../../deploy/ots/reconcile-resources.sh             $(1)/usr/share/batman/payload-golden/opentakserver/reconcile-resources.sh
	$(INSTALL_BIN)  ../../deploy/ots/verify-profile-ots.sh              $(1)/usr/share/batman/payload-golden/opentakserver/verify-profile-ots.sh
	$(INSTALL_DATA) ../../deploy/ots/ots.manifest                       $(1)/usr/share/batman/payload-golden/opentakserver/ots.manifest
	$(INSTALL_DATA) ../../deploy/ots/ots.net.alloc                      $(1)/usr/share/batman/payload-golden/opentakserver/ots.net.alloc
	$(INSTALL_DATA) ../../deploy/ots/ots-db.hardening.env               $(1)/usr/share/batman/payload-golden/opentakserver/ots-db.hardening.env
	$(INSTALL_DATA) ../../deploy/ots/ots.hardening.env                  $(1)/usr/share/batman/payload-golden/opentakserver/ots.hardening.env
	$(INSTALL_DATA) ../../deploy/ots/ots_eud_gateway.hardening.env      $(1)/usr/share/batman/payload-golden/opentakserver/ots_eud_gateway.hardening.env
	$(INSTALL_DATA) ../../deploy/ots/rabbitmq.hardening.env             $(1)/usr/share/batman/payload-golden/opentakserver/rabbitmq.hardening.env
	$(INSTALL_DATA) ../../deploy/ots/rabbitmq-extra.conf                $(1)/usr/share/batman/payload-golden/opentakserver/rabbitmq-extra.conf
	$(INSTALL_DATA) ../../deploy/ots/rabbitmq-definitions.json          $(1)/usr/share/batman/payload-golden/opentakserver/rabbitmq-definitions.json
	# #289: the EUD gateway as ONE regular file (payload-run's MOUNT rule), built reproducibly from
	# deploy/ots/gateway by build-pyz.sh (CI: eud-gateway.yml compares the committed file with a rebuild);
	# bind-mounted ro at /app/eud-gateway.pyz by the manifest; refreshed to p6 at boot like every golden file.
	# It overlays no upstream file, so there is no MOUNTSHA. The record check runs under the guardian next
	# to verify-profile-ots.sh (same glob, design M10).
	$(INSTALL_DATA) ../../deploy/ots/eud-gateway.pyz                    $(1)/usr/share/batman/payload-golden/opentakserver/eud-gateway.pyz
	$(INSTALL_BIN)  ../../deploy/ots/verify-profile-ots-record.sh       $(1)/usr/share/batman/payload-golden/opentakserver/verify-profile-ots-record.sh
	# #274 §12 D7-7: the generic checker the golden verify-profile-ots.sh runs, shipped in the image. NOT in the
	# golden set: a revert to an image whose refresh prunes golden files it does not know would delete the p6
	# copy its own wrapper needs (E38).
	$(INSTALL_DIR) $(1)/usr/lib/batman
	$(INSTALL_BIN)  ../../scripts/verify-profile.sh                    $(1)/usr/lib/batman/verify-profile.sh
endef

$(eval $(call BuildPackage,batman-payload-host))
$(eval $(call BuildPackage,batman-payload-ots))
