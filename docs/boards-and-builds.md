# 板子、build 與共用 A/B 機制(正本)

**要 build、改 A/B 相關程式、或在 Pi 3A+ / Pi 4 上驗證之前,先讀這份。** 這份是正本;`CLAUDE.md`(本 repo 與 firmware fork 各一份)只放規則和指向這裡的連結。
來源:#209(Pi 3 A/B)S5,2026-10-02。設計細節見 `docs/design/209-ab-on-pi3.md`、`docs/design/ab-autocommit.md`、`docs/design/ab-sysupgrade-platform.md`。

> **2026-11-17 產品決定:Pi 3A+ 版本已排除**,產品只剩 Pi 4(`ekh-bcm2711`),只有 Pi 4 的 image 對外發布(#203、#208 關閉;見 `docs/roadmap.md` § Roadmap v4)。量產主機改 CM4 的規劃在 HAT v2 規格(PR #303),CM4 的板子段落由 #413(roadmap v5 的 v2.3)補上。
> **程式與 CI 還沒跟著改**:firmware fork 仍會 build `ekh-bcm2710`;下面的 Pi 3 版面、p7、firmware 白名單、共用 A/B 檔案清單,以及 CI `ab-shared-change` 要求的 `### bcm2710` 實測段落都照舊有效,直到另外決定移除 bcm2710 支援為止。v1.5.11 release note 記載 Pi 3 驗證節點 03 於 2026-10-15 硬體故障。

## 1. 板子矩陣

| board | SoC(OpenWrt subtarget)| 硬體 | 卡片版面(`batman-slot layout`)| 開機鏈 | OTS | 驗證節點 |
|---|---|---|---|---|---|---|
| `ekh-bcm2711` | bcm2711 | Pi 4(manet02、manet04 8GB) | `pi4`:GPT,bootA=p1 rootA=p2 bootB=p3 rootB=p4 p5 設定 p6 資料;`autoboot.txt` 在 bootA | EEPROM bootloader(缺 `start4.elf` 時會自己退回,**前提是 bootloader ≥ 2025-08-20**,見下) | 有(`batman-payload-ots`) | 02、04 |
| `ekh-bcm2710` | bcm2710(DT `bcm2837`)| Pi 3A+ 512 MB(manet03) | `pi3`:同一套 GPT,另加 **p7 firmware 分割**(FAT16,`bootcode.bin` + `autoboot.txt` + 空的 `config.txt`)與 **hybrid MBR** 四格:1=p7(active)2=bootA 3=bootB 4=ee | SD 上的 `bootcode.bin`(**沒有 EEPROM**;firmware 缺檔、`autoboot.txt` 壞掉都會卡死,要斷電或重燒)| **沒有**(#209 D6) | 03 |

Pi 3 的 firmware 必須 **≥ 1.20250915**。1.20250430 無法從 MBR 分割 4 開機(上游 firmware `0ea2874060`)。實際把關的是 sha256 白名單 `feed/batman-provision/files/usr/share/batman/firmware-allowlist-bcm2710.sha256`,builder 和節點端的 `batman-slot apply` 都讀這一份。

### Pi 4 的 EEPROM bootloader 必須 ≥ 2025-08-20(2026-10-02 起的需求)

〔#405：`405-signed-boot-design-v3.md`，2026-12-12 凍結、程式未寫〕新格式（從 `boot.img` 開機）把這條改成「**已驗證清單**」：rom 裡的 `/usr/share/batman/eeprom-verified`（timestamp 加設定的雜湊），有 2026-09-23 與 2026-11-17 兩版（2026-12-18 加入；擁有者決定三台 Pi 4 都換到 11-17），都是同一組設定；不在清單上 → `batman-slot` 拒絕寫槽（rc 21），不再只是警告。新版本要先在實驗機上跑過 `405-bootloader-experiments.md` 那一組才加進清單。燒卡前先讀那塊板子的版本。
A/B 的救援是分層的:Pi 提供 tryboot 一次性旗標,也就是「再重開一次就回預設 slot」;Batman 負責讓壞掉的試用重開或退回。其中「韌體層就開不了機」這一層只能靠 EEPROM 自己處理:

| 試用中的失敗 | 誰讓它回到預設 slot | Pi 4 | Pi 3A+ |
|---|---|---|---|
| 開機分割是 FAT、有 `config.txt`,但沒有有效的 `start*.elf` | 只有 EEPROM 的 `PARTITION_WALK` | **bootloader ≥ 2025-08-20 自動退回;較舊的會卡死**(4 短閃),要有人拔電 | 卡死,要拔電(E0g ⑥c) |
| 缺 kernel | 韌體 | 自動退回 | 自動退回(E0g ⑦) |
| rootfs 壞掉 → kernel panic | cmdline 的 `panic=10` | 自動 | 自動 |
| 系統卡死 | 硬體 watchdog | 自動 | 自動(E0g ⑧) |
| 系統活著但功能壞了(mesh / 服務) | `batman-autocommit` 的 watchdog revert | 自動 | 自動(S4-5) |

依據 rpi-eeprom 的 release notes:2025-02-11 新增 `PARTITION_WALK`;2025-08-13 改成預設開啟;**2025-08-20 修正「FAT 分割有 config.txt 但沒有有效韌體」這種情況**。實測:manet02(bootloader 2023-01-11)在 `ab-selftest` 的 fw-fallback 測試卡死,要拔電;manet04 與過去通過 18/18 的 manet01 都是 2026-01-09。

第一道防線一直是寫入後不經快取的讀回比對(不符就作廢、不 arm tryboot),所以正常 OTA 不會試用到韌體缺檔的 slot。EEPROM 的 fallback 是**最後一道保險**,舊 EEPROM 上這道保險不存在。因此:
- `platform_check_image` 和 `batman-slot apply` 在舊 EEPROM 上會印警告(不會擋);
- daily-validation 的 `eeprom-209` suite 會檢查每台看得到的 Pi 4;
- `ab-selftest` 在舊 EEPROM 上要 `ATTENDED=1` 才會跑 fw-fallback 測試。

**EEPROM 升級是機台韌體變更,部署角色的節點要先經使用者同意。** 做法(OpenWrt 沒有 `rpi-eeprom-update`,改用官方的 recovery 機制;manet02 2026-10-02 實際用過):
1. 從 [raspberrypi/rpi-eeprom](https://github.com/raspberrypi/rpi-eeprom) 取得 `firmware-2711/old/stable/pieeprom-2026-01-09.bin`、`firmware-2711/default/recovery.bin`,以及 repo 根目錄的 `rpi-eeprom-config`;用 git blob 雜湊核對 image。
2. 讀出節點現有的 `vcgencmd bootloader_config`,用 `rpi-eeprom-config --config <它> --out pieeprom.upd <image>` 把設定原樣寫進新 image。
3. 產生 `pieeprom.sig`:第一行是 `pieeprom.upd` 的 sha256,第二行是 `ts: <epoch>`。
4. 把 `pieeprom.upd`、`pieeprom.sig`、`recovery.bin` 放到 **p1(bootA)根目錄**。開機 ROM 只看第一個分割;放好後重開。
5. Pi 會自己燒錄(約 1 分鐘,**不能斷電**),`recovery.bin` 會被改名為 `RECOVERY.000`,然後再重開。
6. 驗證 `vcgencmd bootloader_version`(版本與 `update-time`)、`bootloader_config` 是否保留,最後刪掉 p1 上的 `pieeprom.*` 和 `RECOVERY.000`。

| 節點 | bootloader | 狀態 |
|---|---|---|
| manet02 | 2026-09-23(2026-10-02 由 2023-01-11 → 2026-01-09 → 2026-09-23) | ✅ |
| manet04 | 2026-09-23(2026-10-03 由 2026-01-09 升級) | ✅ |
| manet01 | 2026-01-09(依 #106 bench 紀錄) | ✅ |
| 45d7(第三塊 Pi 4) | 2026-11-17(2026-12-17 由 2026-09-23 升級,設定不變;#405) | ✅ |
| 47ee | 2026-01-09(v2.1 2026-12-17 讀;待換 11-17) | ⚠️ 不在清單上 |
| 6c89 | 2026-09-23,設定多 `NET_INSTALL_AT_POWER_ON`(v2.1 2026-12-17 讀;待換 11-17) | ⚠️ 設定不符 |

### 驗證角色(使用者 2026-10-02)
- **模擬已部署角色**:只用 `sysupgrade`(A/B OTA payload)更新,不重燒卡;破壞性測試要先問使用者。
- **bench 角色**:可以燒卡,用來驗燒卡 image(flash-and-go)。
- 角色會輪替:現在 Pi 4(02、04)是部署角色,Pi 3(03)是 bench 角色;Pi 3 驗完後也轉成部署角色。v1.1 開發期間,**每塊板的燒卡 image 都要在 bench 角色的機台上實燒驗證**。

## 2. 一棵樹、一個版本號

- 兩塊板都從 firmware fork(`winson3QQ/firmware`)的 **`main`** 分支 build(2026-11-29 前叫 `build-3aplus`,該分支暫留、不再推;Pi 3A+ 同日停止開發,不再驗證;**它自 2026-10-31 起就不能 build**:有 `batman-provd` 的映像必須帶 BlueZ 的 dbus 設定,`ekh-bcm2710` 配方沒有 BlueZ。要復用 3A+ 時先處理這點,另見 firmware#36)。舊的 `build-108-batman` 已刪除(2026-10-05);它的 commit 全部都在 `main` 歷史裡,最後的 head 留了 tag `fw-build-108-final`(`98e598be`)。
- **同一個 commit 出兩個 image,版本號相同**;板子是另一個欄位。版本字串規則見 `docs/VERSIONS.md`:`<M>.<m>.<p>-<channel>.<n>+<feed7>.fw<fw7>`。
- `/etc/batman-build` 由 firmware fork 的 `scripts/stamp-batman-build.sh` **在 build 時產生**,不再手動維護;它寫入 `BATMAN_BOARD` 和 `BATMAN_DIRTY`。build 完之後,`build-board.sh` 會從 rootfs 抽出戳記,斷言 board 與兩個 commit 都對。
  - **image 裡沒有戳記就永遠無法 commit**:`batman-autocommit` 把缺 `/etc/batman-build` 視為不健康,每次 OTA 都會被 revert。所以 CI 和本機 build 都必須產生戳記。
- 節點上用 `batman-version` 自報:版本、board、feed/firmware commit、DIRTY。

## 3. 怎麼 build(唯一入口)

```
# firmware fork(WSL:wsl -d Ubuntu-24.04 -u yello,樹在 /home/yello/firmware-2710)
scripts/build-board.sh ekh-bcm2710               # Pi 3A+:build + OTA payload(樹的擁有者身分)
scripts/build-board.sh ekh-bcm2711               # Pi 4
scripts/build-board.sh <board> --card-only       # 以 root 執行,build 完之後:燒卡 image + 卡片 invariants
```

`build-board.sh` 依序負責:
1. 該板的配方(`boards/<board>/batman-recipe`;Pi 3 包含 `-x payloadhost`);
   - setup:`feeds.conf.default` 裡**任何一條** `src-git ...^<sha>` 和 `feeds/<name>` 的 HEAD 不同(`scripts/check-feed-pins.sh`),就自動加 `-i` 重抓 feeds。以前只看 batman feed 的 pin,改 routing 等其他 pin 時舊樹會默默用舊 feed 編(#247)。戳記腳本也會拒絕過期的 pin。
   - setup 後跑 `scripts/check-batman-adv-source.sh`:batman-adv / batctl 必須**只從 routing feed(openwrt-24.10 維護線)裝一次**、版本 2024.3-13 / 2024.3-5、只選一個 batctl 變體、network coding 沒編進去。alfred 仍用 OpenMANET 的 2025.5。換 routing pin 時,這支腳本和 `check-image-manifest.sh` 的期望版本要一起改。設計:`docs/design/247-batman-adv-2024.3-backports.md`。
   - **Go(#252)**:`-i` 會把 OpenMANET 的 golang 建置規則(= 上游 openwrt-25.12 的)複製到 packages feed,讓 runc / containerd / dockerd / docker 和 openmanetd 一樣用 build 樹自建的 Go(`staging_dir/hostpkg/lib/go-<GO_DEFAULT_VERSION>`)。以前它們用的是 build 主機的系統 go 1.22.2。`scripts/check-golang-rules.sh` 檢查同步結果;不同步就自動 `-i`,setup 後仍不同步就拒絕。設計:`docs/design/252-golang-toolchain.md`。
2. `.config` 必須等於 `boards/<board>/batman-config.lock`;
3. 產生戳記;
4. build(平行編譯失敗時自動用 `-j1` 重試)。golang 規則或 staged Go 變了的話,先把所有選中的 Go 套件 `make package/<p>/clean`:OpenWrt 判斷要不要重編只看套件自己的目錄,不會因此重編(#252);
5. manifest gate(`check-image-manifest.sh`:兩板必含 brcmfmac / 43455 / mm6108 / batman-provision,禁 mm8108;Pi 4 必含 OTS,Pi 3 禁 OTS;mesh 核心版本**精確比對** `kmod-batman-adv 6.6.138.2024.3-r13`、`batctl-full 2024.3-r5`、`alfred 2025.5-r1`,#247;`runc 1.3.6-r1`,#247-2:24.10 的 runc 1.1.14 有三個 high 級容器逃逸 CVE,用 board patch `0010-runc-1.3.6-cves-247.patch` 升版,同一個 patch 也拿掉 dockerd 的 vendored runc 版本檢查,設計見 `docs/design/247-2-runc-1.3.6.md`)。接著跑 Go 版本閘 `check-go-toolchain.sh`:rootfs 裡每個 Go 程式都必須是 build 樹那版 Go 編的,而且必要的 Go 程式要齊全(#252;CI 的 build-firmware.yml 也跑);
6. 用 `scripts/pick-rootfs.sh` 選出 rootfs(見下),並斷言其中的戳記與 SoC;
7. OTA payload(之後以 root 執行 `--card-only` 做燒卡 image + invariants);
8. 印出 sha256。

**不要自己拼 `openmanet_setup.sh` 的參數,也不要裸跑 `make defconfig`。** 裸 defconfig 會默默丟掉 `kmod-brcmfmac` 和 mm6108 firmware,morse 就會掉到 radio0,OTA 後節點 stranded(1.4.12 事故)。

### rootfs:燒卡 image 和 OTA payload 必須是同一個檔案(2026-10-02)
OpenWrt 開了 `CONFIG_TARGET_PER_DEVICE_ROOTFS`,`build_dir/target-*/linux-bcm27xx_<sub>/` 底下有兩種 squashfs:
- `root.squashfs`:**target 通用版**,不含該裝置的 `DEVICE_PACKAGES`。
- `root.squashfs+pkg=<hash>`:**per-device 版**,也就是出貨 image p2 的內容。只有 per-device 套件與通用版不同時才會產生;Pi 3 沒有這個檔,因為它的通用版就等於裝置版。

過去在這件事上出過兩次事,教訓剛好相反:
1. **2026-09-16(manet02 卡片救援)**:用通用 `root.squashfs` 建卡,缺 `morse/mm6108.bin`,HaLow 起不來。當時 mm6108 韌體只是 `DEVICE_PACKAGES`。教訓是「改用 image 的 p2」。
2. **2026-09-25**:從 gunzip 後的 `.img.gz` 切出 p2,少了 268 bytes,squashfs 尾巴被截斷,開機 kernel panic。教訓是「改用 build_dir 的完整檔」。後來通用版剛好夠用,只是因為 `mm6108only_diffconfig` 把 mm6108 韌體強制設成 `=y`。

**規則**:一律用 `scripts/pick-rootfs.sh <board>`。它從 image p2 的前 4 KiB(squashfs superblock)認出是哪一個檔,交出的是 build_dir 裡完整的那一份,並驗證「檔案大小 = superblock 的 bytes_used」。燒卡 image、OTA payload、戳記檢查、CI 都用它。這樣一來,不會缺裝置套件,也不會被截斷。

產物與 release:release 只發「實機驗過的那一批」,以 sha256 為準。CI 的 A/B payload 步驟失敗時,整個 build 必須失敗。

## 4. 共用 vs 單板程式地圖

改到「兩板」那一欄的任何東西,**兩塊板都要實機驗證**;CI 檢查 `ab-shared-change` 會強制 PR body 附兩板的實測結果(§6)。

| 檔案(feed `batman-provision` 除非另註) | 兩板都會執行 | 只有 pi3 | 只有 pi4 |
|---|---|---|---|
| `usr/sbin/batman-slot` | `detect_layout`/`layout`(版面要對上 SoC)、`verify`(SoC 認不出來就拒絕)、`is-trial`、commit/rollback 流程、`apply`(先刪除殘留的 skip-once 標記、SHA256SUMS、寫入前先解除 tryboot 並作廢目標槽、寫後不經快取讀回、全部通過才清 BAD、arm tryboot + GET 讀回、busy 檔、寫入鎖、試用中拒寫)、`stage-root`、`precheck-node`、電壓不足延後(當下欠壓;Pi 3 commit 讀不到 vcgencmd 也延後;batpower CRIT/Pi 3 WARN)、SoC 認不出來一律拒絕、注入點 | `assert_mbr` / `mbr_entry`、由 MBR 推 `fw_part`、`write_autoboot_pi3`(p7 單一磁區原地覆寫)、firmware 白名單、GET 讀不到就硬失敗、`mbr-mismatch` 注入點 | 由 GPT 內 FAT 順序推 `fw_part`、bootA 上的 `autoboot.txt`、GET 讀不到只警告 |
| `usr/lib/batman/platform-ab.sh`(由 98 裝成 `/lib/upgrade/platform.sh`) | check_image:tar 清單、SHA256SUMS、試用中拒絕、`batman-slot precheck-node`、`/tmp` 容量、**SoC gate(fail-closed)**;do_upgrade:SoC gate(`-F` 下也擋)、rootfs 串流寫入、apply | `RAMFS_COPY_DATA` 白名單檔(只有 pi3 會讀) | — |
| `etc/uci-defaults/95-batman-storage` | `$DISKN`、#201 長滿卡(step 1b / 3b) | hybrid MBR 備份、驗證、寫回;**已佈建的 pi3 卡不長**(D2) | — |
| `usr/bin/batman-autocommit` | v2.2 全部:mesh 加入閘、獨立 watchdog revert、只在真 tryboot 才 revert、p6 逾時覆寫、hold-once、skip-once、`autocommit.log` | 預設逾時 900 s(bcm2837) | 預設逾時 600 s |
| `usr/lib/batman/meshjoin.sh`、`usr/bin/joinwatch`(mesh 標記)、`usr/bin/halow-status`(LAST OTA)、`usr/bin/batman-version` | 全部 | — | — |
| feed `batman-payload-host` | docker 引擎、data-root、通用 firstload | — | 帶入 `batman-payload-ots`(`+TARGET_bcm27xx_bcm2711`) |
| firmware fork:`package/kernel/bcm27xx-gpu-fw` | 版本 1.20250915 | `start*.elf` / `bootcode.bin` | `start4*.elf` / `fixup4*.dat`(**Pi 4 也換了**) |
| firmware fork:`target/linux/bcm27xx/image/boards/ekh01/distroconfig.txt` | 同一個檔案 | `[pi3]` 段(gpu_mem、core_freq_min、ramoops) | `[pi4]` 段(ramoops-pi4)— 位元組重排過,生效設定不變 |
| firmware fork:memcg DTS patch、cmdline-extra hook、`bcm2710trim` / `onboardradioonly` / `ptt` diffconfig、bcm2710 kernel config | — | 全部 | — |
| firmware fork:`target/linux/bcm27xx/patches-6.6/999-batman-bcm2835aux-autoflow-305.patch`、`999-batman-hci_bcm-close-flow-305.patch`(#305,1.5.13 起) | 兩板 kernel 都套用、都編(bcm2710 build 已驗) | mini UART 是 console,不設 CRTSCTS → CNTL 照舊(⚠️ 由程式碼推論,未上機) | 藍牙走 mini UART(`miniuart-bt`):termios CRTSCTS 時開 AUTOCTS/AUTORTS(CNTL 0xcf)、`bcm_close` 斷電前關流控(close 30 s → 120 ms);root-only sysfs witness `autoflow`;測試 = daily-validation `bt-uart-*-305` |
| 主機端:`scripts/ab-selftest.sh`、`scripts/daily-validation.sh`、`tests/ab-card-invariants.sh`、`scripts/build-gpt-ab-card.sh`、`scripts/build-ab-payload.sh` | 依 layout / SoC 分流 | pi3 分支 | pi4 分支 |

## 5. 1.4.14 之後 Pi 4 的行為變更(都來自 #209)

基準:1.4.14 = feed `8685c5a` + firmware `397e313`(注意:1.4.14 戳記裡寫的 `6763ed8` / `c19763a` 是錯的,§2 的戳記腳本就是為了修這個)。「驗證」欄在 S5-D 完成後回填:實機名稱 + 測試 + 結果。

| # | 來源 | Pi 4 上的行為變更 | 對應的實機驗證 | 狀態 |
|---|---|---|---|---|
| 1 | #230 | sysupgrade 的 SoC gate 移到 check_image,do_upgrade 再擋一次(`-F` 也擋) | §4 矩陣 165:Pi 3 payload 打 02 必須拒絕 | 待 S5-D |
| 2 | #233 | payload 必須有 SHA256SUMS(1.4.13 / 1.4.14 的舊 payload 會被拒) | 02 OTA 正常路徑;舊 payload 被拒 | ✅ OTA 部分(02,2026-10-02):1.4.14 的工具接受新 payload,OTA 成功;「舊 payload 被拒」待測 |
| 3 | #233 | 寫後不經快取讀回;不符就把槽作廢(cmdline 指向不存在的 PARTUUID + `panic=10` + BATMAN-BAD),不 arm tryboot | 147 / 158 / 159 在 02 上 | 待 S5-D |
| 4 | #233 | rootfs 由 sysupgrade 串流寫入(不在 /tmp 落地),`/tmp` 容量先檢查 | 02 / 04 OTA 正常路徑;160 stage2 log | ✅ 02 OTA ×2 正常路徑(1.4.14→1.5.0、1.5.0→1.5.0);160 stage2 log 待測 |
| 5 | #233 | 電壓不足時延後 commit / rollback | 記錄 throttled;02 正常 commit | 待 S5-D |
| 6 | #233 | tryboot arm 後 GET 讀回(Pi 4 若 firmware 不回應只警告) | `trybootget-209` suite;02 OTA | 待 S5-D |
| 7 | #234 | 95-batman-storage 的 `$DISKN` 重構;MBR 保護在 pi4 不會啟動 | 02 OTA 前後 GPT 與 MBR dump 一致;`p6grow-201` | ✅ 02:OTA 前後 MBR sector 0、GPT 主/備份、p1–p6 位置與大小**完全相同** |
| 8 | #235 | OTS 改成獨立套件 `batman-payload-ots`,由 bcm2711 條件依賴帶入 | manifest gate;04 OTS 全綠 | 待 S5-D |
| 9 | #236 | autocommit v2.2:節點預期在 mesh 時要加入 mesh 才 commit;watchdog 保證 revert;試用中拒絕 apply / sysupgrade;`autocommit.log` | 02 OTA commit + 刻意失敗 OTA 退回;04 docker tenant 路徑 | ✅ commit 部分:02 OTA #1 在 uptime ≈70 s commit B、OTA #2 ≈68 s commit A(mesh join required:1,3 次 mesh 取樣);刻意失敗 OTA、04 docker 路徑待測 |
| 10 | S5-A | 無法辨識的 SoC 改成拒絕;`batman-slot verify`;skip-once;注入點;`batman-version` 印 board | 165b;`slot-verify-209`;02 上 `ab-selftest` 正常路徑 | 待 S5-D |
| 11 | firmware `c68ddf4` | GPU firmware 1.20250915:Pi 4 的 `start4*` / `fixup4*` 換新 | 02 OTA:trial 在新 start4 上開機;記錄 EEPROM 版本;**Pi 4 燒卡 image 待 S5-F 實燒** | ✅ OTA 部分:02 trial 在新 start4 開機(`vcgencmd version` Aug 20 2025),舊 EEPROM 2023-01-11 也正常;`get_config str` 不變、`get_config int` 只多新韌體自報的 `disable_splash=1`、`second_boot=1`。燒卡 image 待 S5-F |
| 12 | firmware distroconfig | 檔案位元組重排,Pi 4 生效設定不變。**只影響燒卡 image**:OTA payload 不帶 `config.txt`、`distroconfig.txt`、`cmdline.txt`,已部署的節點保留自己的設定 | S5-B 差異審計 + S5-F 燒卡後 `vcgencmd get_config int` / `str` 比對 | 待 S5-F |
| 13 | rootfs 統一(2026-10-02) | 已部署的 Pi 4(1.4.12 / 1.4.14)跑的是通用 rootfs;1.5.0 改用 per-device rootfs,**多出 6 個 Pi 4 系列標準驅動**:`kmod-r8169`、`r8169-firmware`、`kmod-usb-net-lan78xx`、`kmod-phy-realtek`、`kmod-phy-microchip`、`kmod-i2c-brcmstb`。**更正(02 實測)**:OpenWrt 開機時會載入 `/etc/modules.d` 列出的全部模組,不管硬體在不在 —— 02 上 `r8169`、`lan78xx`、`realtek`、`microchip`、`i2c_brcmstb` 都載入了,共約 200 KB;沒有對應硬體所以功能上無作用 | 02 / 04 OTA 後 `lsmod` 對照、dmesg 無新錯誤、mesh 與 eth 正常 | 部分 ✅:02 載入如上、mesh 正常(3 鄰居);04 待測 |

S5-B 差異審計結果(1.5.0 Pi 4 payload 對 1.4.14 payload):
- 開機檔只有 `start4*` / `fixup4*`(gpu-fw)和 `kernel8.img` 改變。kernel `.config`、版本字串、大小相同,只差 40 個 build-id 類 bytes。bcm2711 DTB 和所有 overlay 完全相同。
- rootfs 套件差異 = `batman-*` 版本、`batman-payload-ots`(#235)、`gpu-fw`,以及第 13 項那 6 個驅動;沒有其他差異。
S5-D 觀察中(manet02,2026-10-02):1.5.0 的兩次開機各出現一次 HaLow SPI 傳輸失敗(`spi_master spi0: failed to transfer one message from queue`),1.4.14 剛開機時沒有;另有一行新的開機雜訊 `tr: write error: Broken pipe`。兩次不足以下結論,繼續累計每次開機的次數(冷開機根因見 #241)。

## 6. 改共用 A/B 程式的規則

- 「共用 A/B 檔案」= 一改就會影響兩塊板的 OTA、開機、slot 或 commit 閘門的檔案,清單如下。和 `.github/workflows/ab-shared-change.yml` 的 `paths`、`CLAUDE.md` 是同一份清單,改一處就要三處一起改:
  - feed `batman-provision`:
    - `usr/sbin/batman-slot`
    - `usr/lib/batman/platform-ab.sh`
    - `etc/uci-defaults/95-batman-storage`
    - `etc/uci-defaults/98-batman-sysupgrade`
    - `usr/bin/batman-autocommit`
    - `etc/init.d/batman-autocommit`
    - `usr/lib/batman/meshjoin.sh`
    - `usr/bin/joinwatch`(寫入 commit 閘門要讀的 mesh 標記)
    - `usr/share/batman/firmware-allowlist-bcm2710.sha256`
    - `usr/share/batman/ab-layout`、`usr/share/batman/eeprom-verified`(#405:佈局的唯一來源、已驗證的開機程式清單)
  - `deploy/provisioning/` 裡的複本:`uci-defaults/*`、`joinwatch`
  - feed `batman-payload-host/`
  - 建卡與打包:`scripts/build-ab-payload.sh`、`scripts/build-gpt-ab-card.sh`、`scripts/build-ab-image.sh`、`scripts/lib/pi3-fwpart.sh`、`scripts/lib/card405.sh`
- §4 裡 `halow-status`、`batman-version` 也是兩板都會執行,但只負責顯示,不影響 OTA,所以不在這份清單上。firmware fork 的改動(gpu-fw、distroconfig 等)不在這個 CI 的管轄範圍,由 firmware fork 的 config lock 和 `build-board.sh` 把關。
- PR 改到上面任一檔案時,CI 檢查 `ab-shared-change` 要求 PR body 同時有 `### bcm2711` 和 `### bcm2710` 兩個實測段落(寫哪台、做了什麼、原始輸出或數字;沒測就寫「未測」和原因)。**這個檢查只確認「有交代」,不確認「真的測了」**:review 的人要讀內容。不要把它設成 branch protection 的必要檢查,否則沒動到這些檔案的 PR 會永遠卡在 "Expected"。
- 故障注入點有兩種觸發方式:`BATMAN_FAULT_INJECT=<名稱>`(直接呼叫 `batman-slot` 時),或 **root 擁有**的旗標檔 `/tmp/batman-fault.<名稱>`(sysupgrade stage2 與 procd 服務收不到呼叫者的環境變數;/tmp 人人可寫,所以要求 root 擁有)。正式節點上兩者都不會出現。名稱:`mbr-mismatch`(只 pi3)、`tryboot-get`、`corrupt-after-write`、`die-mid-apply`、`soc-unknown`、`undervolt`;95 另有 `mbr-after-grow` 與測試用的 `BATMAN_STORAGE_PROBE` / `_STOP_AFTER_GROW` / `_STOP_AFTER_FS` / `_NO_LUKS`。
- 操作者覆寫同樣兩種形式:`BATMAN_ALLOW_UNSEEDED=1` / `BATMAN_ALLOW_TRIAL_APPLY=1`(直接呼叫),或 root 擁有的 `/tmp/batman-slot.allow-unseeded` / `/tmp/batman-slot.allow-trial-apply`(透過 sysupgrade 時只有旗標檔有效;#280:必須是 root 擁有、非 symlink、只有一個 link 的一般檔,否則忽略並在 halow-status 顯示 TAMPER)。
- **#405 起 Pi 4 卡改用新格式**(`docs/design/405-signed-boot-design-v3.md` §3.1):先關掉目標槽(`BOOT.IMG` 改名 `BOOTOFF.IMG` → 清 root 開頭 64 KiB → 寫 `BATMAN-BAD`)→ 寫 root → 就地覆寫 `BOOTOFF.IMG`、`boot.sig` 寫成 `BOOTNEW.SIG` → 不經快取驗證 → `BOOT.SIG` 就位 → 改名回 `BOOT.IMG` → 刪 B → 寫 `BATMAN-VERIFIED`。故障注入點另有 `die-after-<步驟>`(disarm、rename-off、clear-head、write-bad、write-root、overwrite、rename-sig、rename-on、del-bad)與 `write-hang`。開機程式(EEPROM)要在 `/rom/usr/share/batman/eeprom-verified` 上才寫槽(讀不到 rc 18、不在清單 rc 21)。下面這段是 Pi 3 卡(散檔格式)照舊的寫入順序。
- 寫入順序(#209 S5 review K3/W5):precheck → **解除 tryboot(讀回 0)→ 目標槽先作廢(cmdline 指向不存在的 rootfs + `BATMAN-BAD`)**→ 清空 → 寫入 → 不經快取驗證 → 才寫回真 cmdline、清 BAD → arm。中途任何中斷都留下被作廢的槽,commit/rollback 會拒絕。寫入類指令同時只能跑一個(`/tmp/run/batman/batman-slot.lock`;#280 起所有決策狀態都在 root-only 的 run dir,見 `docs/design/280-tmp-trust.md`)。
- sysupgrade 的 stage1 會先跑 `batman-slot precheck-node`(不需 payload 的節點檢查),拒絕時直接報錯、不重開。`sysupgrade -F` 會忽略 stage1 的失敗,這時只剩 stage2 的完整檢查,而 stage2 拒絕後一定會重開(回原槽),錯誤訊息隨 ramfs 消失。所以**一般 OTA 不要加 `-F`**。
- **Pi 3 firmware 升級(換 `start*.elf` / `fixup*.dat`)要分兩版發**:節點端 apply 用的是**正在跑的舊 image** 裡的白名單,新 firmware 不在舊白名單上就會被整個 fleet 拒絕。先發一版「舊 firmware + 新白名單」,所有節點都升上去之後,再發換 firmware 的版本。
- 部署角色的節點只用 sysupgrade 驗證。
- 新功能的回歸測試加進 `scripts/daily-validation.sh`;因 SoC 本來就不適用的 suite 用 `na`(會列出理由,但不算失敗),不要用 SKIP 偽裝。

## 7. 坑

- rootfs:一律用 `scripts/pick-rootfs.sh`,不要直接拿 build_dir 的 `root.squashfs`,也不要從 `.img.gz` 切 p2。原因見 §3 的兩次事故。
- 從 Windows 經 `\\wsl.localhost` 寫進 WSL 樹的檔案,擁有者會變成 root。Windows git 操作過 `.git` 之後,WSL 的 git 會寫不進去(`cannot lock ref`)。處理:`wsl -u root chown -R yello:yello <path>`。
- OpenWrt 平行編譯偶爾會有競態(例如 `toolchain/gcc/final`);改用 `-j1` 重跑就會過。`build-board.sh` 會自動重試。
- 開機檔要複製到 FAT(boot 分割、p7)時不要用 `cp -a`:FAT 沒有擁有者,非 root 擁有的檔案會出現 "failed to preserve ownership",在 `set -e` 下整個建卡就中止。`build-ab-image.sh` 已改用 `cp -r --preserve=mode,timestamps`。
- WSL 沒有 udev:`losetup -P` 之後,loop 的分割節點(`/dev/loopNpX`)是非同步出現的。`build-ab-image.sh` 現在最多等 10 秒;曾經有一次 Pi 3 建卡因為這樣失敗,重跑就過。

- WSL:`wsl bash -c '...'` 會吃掉 `$變數`,一律寫成腳本檔再執行;WSL 裡 `git push` 會卡在認證,改用 Windows git:`git -c safe.directory='*' -C //wsl.localhost/Ubuntu-24.04/home/yello/firmware-2710 push github <branch>`(PR 進 `main`)。
- 不要從 Windows 用 `Set-Content` / `>` 改開機分割的檔案(會變成 CRLF,#208)。
- busybox 沒有 `pkill`、`timeout`、`install`、`sleep 0.3`、`cat -n`。
- Pi 3:p7 的 `autoboot.txt` 一壞就永久卡死、要重燒;只能由 `batman-slot` 的單一磁區寫入去改。
- Pi 3 電源餘量很薄:長時間電壓不足時,HaLow SPI 會逾時;反覆 `wifi down/up` 會讓 morse 驅動卡在 D 狀態。紅燈 5 Hz 閃 = meshled 鎖存的「開機以來曾經電壓不足」(`meshled clear` 清除)。
- `sysupgrade` OTA 的那次開機目前會被記成 `prev=UNCLEAN`(ramfs 階段最後 `reboot -f`),已另開待辦。
