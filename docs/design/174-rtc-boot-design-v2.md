# #174 RTC 開機還原＋App 給初始時間 — 設計 v2

- 單：winson3QQ/Batman#174（上層 #75 v2.0 成果二）。相關：#395（GNSS／1PPS）、#90（GPS 授時，換 chrony）、#502（時間不可信時誠實顯示）、#411（I2C1 共用匯流排）、#239（batpower）。
- 狀態：**第 2 輪審查（本專案上限 2 輪）**。v1 第 1 輪：A REJECT（9 design MAJOR）、B REJECT（6 design MAJOR），審查檔 `Desktop/Batman/174-rtc/review-v1-A.md`、`review-v1-B.md`。§0 逐條對照 v1 的發現。
- 附檔：狀態模型 `174-rtc-state-model.md`（v1 工作檔，v2 的改動以本文為準）、狀態圖 `174-rtc-states.svg`（v2）、階梯圖 `174-rtc-ladders.mmd`（v2，L1–L8）。
- 原始碼依據：Batman `853d7e31`（`feed/batman-prov/src` 下的 Go 檔省略前綴）；firmware WSL `~/firmware-2710` `711dcfe6`（kernel `linux-6.6.138`、busybox 1.36.1）。
- 上機證據（47ee）：硬體段（讀、斷電保持、負對照、與 608B 共存、漂移 −1.15～−1.3 ppm）與 v2 前三項量測（sysfs 建裝置＋hctosys、`adjtimex` UNSYNC 1 s 內回來、OTA 不帶 config.txt），見 #174 留言 7556167874、7557963296、7567649029、7568571686、7571365710。

## 0. v1 審查發現對照

| v1 發現 | v2 怎麼處理 | 位置 |
|---|---|---|
| A1／B3 稽核在 R 裡沒有位置 | 不進 R；寫 p6 `log/time.log`（R119 的節點紀錄），先寫「requested」再寫結果 | D5、§13 |
| A2／B16 provd 讀不到 V8 | V8 放 RUNDIR，由 helper `status.get` 讀，provd 照舊轉送整數鍵 | D4、D6 |
| A3／B1 「NTP 已同步」判斷 | 量測證實 `STA_UNSYNC` 1 s 內回來 → 不用它；不拒絕擁有者（R113，使用者決定 2026-12-10），只回警告 | D5、D7 |
| A4 自動送規則與需求相反 | 時間未知或差距 > 120 s 就自動送（近期 NTP 除外） | D8 |
| A5 電池沒電 probe 失敗 | batclock 先辨識、probe 失敗重試一次、記成 `probe-failed`；`time.set` 遇到時再重建一次；電池座空著寫成已知限制 | D1、§11 |
| A6 overlay 經 OTA 到不了 | 不用 overlay；S11 `batclock` 用 sysfs `new_device`（47ee 實測可用） | D1 |
| A7／B6 V8 判定沒有輸入 | 判定表：batclock 結果檔＋`/sys/class/rtc/rtc0/hctosys`＋faketime restore 結果檔 | D4 |
| A8／B5 漏列的讀者（OTS／TAK、autocommit、reconcile、halow-status） | 依賴表逐一列出；能改 uptime 的列進本單清單；OTS 寫成殘餘風險與擁有者提示 | §12 |
| A9 Bluetooth CTS | 加入先前技術與平台對照；來源欄位照 CTS 的 time source 精神 | §2、§3、D6 |
| B2 NTP 的新權力、新邊界 | NTP 不 `--force`；新邊界 B17（ntpd → procd hotplug）；hotplug 只讀 `ACTION`、`stratum` | D7、§16、§17 |
| B4 第二個下限（/etc mtime） | sysfixtime 開機改用映像 build 時間，不用 `/etc` mtime | D3、§11 C6 |
| A11／B7 下限檔多寫入者、TOCTOU | faketime `save` 加 flock、清 tmp；helper 檢查＋寫入持 `time.lock` | D5、D9 |
| A12／B8 p6 沒掛上仍回成功 | `save --strict` 回非 0；回覆帶 `floor_saved` | D5、D9 |
| A13／B14 CEIL 2035 | 一份常數檔，CEIL 改 2100-01-01 | D9 |
| A10／B10 閘門表 | 列出 knownTypes／allowed／forward／rVerbs／stateChanging 與 App 的 sent-list | D5、D8 |
| A14／B12 影響到別的板子、rtc0 編號 | kmod 只進 ekh-bcm2711；batclock 只在沒有 rtc0 時建 DS3231 | D1 |
| A15／B15 生命週期列錯／缺 | 回滾列改正；補 autocommit、sysupgrade、元件活著不服務、靜默 | §8 |
| A16／B9 手機時間過期 | App 收到 nonce 後才蓋時間；helper 再補「nonce 發出後的單調時間」 | D5 |
| A17 R116、R119、S3、專利範圍 | 補 R116 表、R119 紀錄內容、`ntp` 標示未驗證、寫明專利調查範圍 | §2、§18、§19 |
| A18 成員攜帶的節點 | 寫進範圍：不給成員 `time/set` | §1 |
| B11 冪等不看 RTC、RTC 寫失敗 | 冪等要「|Δ|<2 s 且 RTC ok」；回覆帶 `rtc` 結果 | D5 |
| B13 狀態列缺 | §9 補 S-p6、S-helper-idle、S-bypass、S-root、F9 | §9 |

## 1. 需求與範圍

1. 節點開機時，系統時鐘從 RTC 來，而且早於任何用到牆上時間的程式（S11，早於 batdata-mount 與 faketime）。
2. RTC 失效（OSF=1）時不採用它；**只有外部真實時間（App、NTP）會寫 RTC**，猜的時間（下限、build 時間）不寫。
3. **App 提供初始時間**（使用者決定 2026-12-10）：擁有者連線時，時間未知或差距 > 120 s 就自動送手機時間；節點頁有手動「校正時間」。
4. 來源：NTP ＞ App ＞ RTC ＞ 下限，但 NTP **不擋**擁有者（使用者決定 2026-12-10：允許但警告，R113）。GPS 本單不做（#90）。
5. 節點把時間來源告訴 App（#502 誠實顯示），`ntp` 標示「未驗證」。

**不處理（明說）**：
- 成員攜帶、擁有者很少連線的節點：沒有 NTP 時，時間會停在 RTC／下限，不給成員 `time/set`（範圍決定，R41：不靠時鐘做安全判斷）。
- 電池座空著（VBAT 懸空）：第一次讀 I/O error（`nc-battery.txt`），可能 probe 兩次都失敗 → `probe-failed`，App 顯示「時鐘電池可能沒裝」；時間仍可由 App 設系統時鐘，但存不進 RTC。
- 建在時鐘上的安全判斷（O-13、R41）；GPS（#90）；1PPS（#395，本單只讓 `kmod-pps-gpio` 跟著 build）。

## 2. Prior art（先前技術）

| 做法 | 內容 | 來源 |
|---|---|---|
| OpenWrt sysfixtime | S00 若有 `/dev/rtc0` 就 `hwclock -s`；關機 `hwclock -w`；用 `/etc` 最新 mtime 當下限並回寫 RTC。RTC 驅動是模組時 S00 還沒有 `rtc0`；論壇做法是之後再從 rc.local 補 | https://forum.openwrt.org/t/how-to-install-rtc-hardware-clock-pcf8563-i2c/43566 、 https://git.openwrt.org/fa08d900d4ec3bf0c2440b336a75f2b9bda29845 |
| Linux RTC class | 6.6：RTC 註冊時 hctosys（模組也一樣，`drivers/rtc/class.c:430-432`），結果在 `/sys/class/rtc/rtc0/hctosys`（`drivers/rtc/sysfs.c:106-125`）；SYSTOHC 只在 `ntp_synced()` 時（`kernel/time/ntp.c:629`）。i2c 裝置可由 sysfs `new_device` 建立 | https://access.redhat.com/solutions/6998990 、 https://www.kernel.org/doc/html/latest/i2c/instantiating-devices.html |
| busybox ntpd | 不設 `ADJ_MAXERROR`（`ntpd.c:1638,1731-1732`）→ 核心 1 s 內設回 `STA_UNSYNC`（47ee 實測）；它自己提供 hotplug `periodic`「Useful for updating battery-backed RTC」（`ntpd.c:2587-2591`） | 源碼（firmware build_dir busybox-1.36.1） |
| Linux rtc-ds1307 OSF 修正 | 上游 `a091e1ba3b68`：DS1337／1339／3231 在 OSF=1 時 read_time 回 `-EINVAL`、set_time 清 OSF；5.15 stable 有 backport，6.6 未確認 | https://lkml.iu.edu/2606.3/01650.html 、 https://patchew.org/linux/20260508032518.3696705-2-ronan.dalton@alliedtelesis.co.nz/mbox |
| systemd clock-epoch／timesyncd | 下限只往前；epoch 檔或上次存的時間 | https://www.freedesktop.org/software/systemd/man/255/systemd-timesyncd.service.html |
| chrony rtcsync／rtcfile | 二擇一 | https://www.mail-archive.com/chrony-users@chrony.tuxfamily.org/msg01402.html |
| Bluetooth Current Time Service（CTS，GATT 0x1805） | 手機當時間來源、裝置當用戶端的標準 GATT 服務；選用的 Reference Time Information 特徵帶時間來源、精度、距上次更新多久。⚠️ 來源的列舉值（unknown／NTP／GPS／radio／manual／atomic／cellular）是審查者 A 與作者憑記憶寫的，規格頁存在已確認、列舉值**未逐字核對** | https://www.bluetooth.com/specifications/specs/current-time-service-1-1/ |
| Raspberry Pi OS | `dtoverlay=i2c-rtc,ds3231`、移除 fake-hwclock | https://learn.adafruit.com/adding-a-real-time-clock-to-raspberry-pi/set-rtc-time-2 |

**專利**：沒有做正式的專利資料庫檢索。調查來源只有上表的郵件列表、論壇、官方文件與源碼，過程中**沒有遇到任何專利**。⚠️ 手機經 BLE 給裝置時間是專利密集的領域（穿戴裝置），本設計沒有照任何特定專利方法，只用公開的核心機制、上游補丁與既有 owner-op 協定；是否要做檢索與自由實施（FTO）判斷，交給使用者與法律顧問（已標記在 #174）。

## 3. 現成平台對照

| 平台／標準 | 提供什麼 | 我們缺的它有沒有 | 來源 |
|---|---|---|---|
| Linux kernel RTC class＋i2c sysfs | 開機 hctosys、`hctosys` 結果、`new_device` 建裝置 | 有：開機設時間、得知來源、不靠 config.txt 建裝置 | https://www.kernel.org/doc/html/latest/i2c/instantiating-devices.html |
| busybox ntpd hotplug | `step`／`stratum`／`periodic`／`unsync` 事件 | 有：NTP 寫 RTC 的時機（`periodic`） | 源碼 `ntpd.c:2587-2591` |
| OpenWrt sysfixtime | 開機讀、關機寫、`/etc` 下限 | 部分：關機寫與 `/etc` 下限違反需求 §1-2 | https://git.openwrt.org/fa08d900d4ec3bf0c2440b336a75f2b9bda29845 |
| systemd timesyncd | 下限 | 已有等價：batman-faketime | https://www.freedesktop.org/software/systemd/man/255/systemd-timesyncd.service.html |
| Bluetooth CTS | 手機給裝置時間、來源欄位 | 結構相同，但不符需求：沒有應用層授權（需 R44 擁有者簽章）、要另開一個 GATT 服務（新攻擊面，繞過 B5 的 Noise 通道） | https://www.bluetooth.com/specifications/specs/current-time-service-1-1/ |
| chrony | 多來源、GPS | #90 才需要 | https://www.mail-archive.com/chrony-users@chrony.tuxfamily.org/msg01402.html |

**結論**：開機設時間**採用**核心 hctosys；建裝置**採用**核心 i2c `new_device`；RTC 失效判斷**採用上游** backport `a091e1ba3b68`；NTP 寫 RTC **採用** busybox `periodic` 掛鉤；sysfixtime **照 OpenWrt 模型**改（需求 §1-2）；下限**沿用** batman-faketime；手機給時間**照 CTS 的模型**（手機是來源、帶來源欄位），但**自建**成 owner-op 動詞，因為需求「擁有者簽章、走既有 B5 通道」CTS 不符。
**使用者決定 2026-12-10：照結論**（#174 comment 7570893121；NTP 不擋擁有者、允許但警告：comment 7571299960）。

## 4. 設計

- **D1 建立 RTC（`batclock`）**：
  - 映像：`kmod-rtc-ds1307` 只加進 ekh-bcm2711 的 board diffconfig（`=y`，`--update-lock`；不動 `boards/common`，bcm2710 不變）。`kmod-pps-gpio` 同樣只進 ekh-bcm2711（只產出，不載入設定）。
  - 新 init `/etc/init.d/batclock`（batman-provision 套件），`START=11`；rc.d 字母序 `S11batclock` 在 `S10boot`（kmodloader）之後、`S11batdata-mount` 之前。
  - 動作：已經有 `/sys/class/rtc/rtc0` → 寫 `other-rtc`，什麼都不做（單一 RTC 政策；HAT v2 的 RV-3028 走它自己的路）。否則讀 0x68 的 0x00–0x12、確認 0x13 NACK（DS3231 特徵，47ee 實測）→ 不符寫 `absent`；符合 → `new_device ds3231 0x68`，1 s 內沒有 `rtc0` 就 `delete_device` 再試一次，仍失敗寫 `probe-failed` 並 `delete_device`，成功寫 `present`。
  - 結果寫 `RUNDIR/rtc`（`/tmp/run/batman/rtc`，`rundir.sh` 的 root-only 目錄，tmp＋mv）。
  - 不用 overlay，所以 OTA 會帶到（47ee 實測 `new_device` 後 `registered as rtc0`、`setting system clock …`、`hctosys=1`）。
- **D2 核心補丁**：firmware 加 backport `a091e1ba3b68`（`target/linux/generic/backport-6.6/`，檔頭記上游 commit 與來源）。OSF=1 → read `-EINVAL` → hctosys 不設時間、`hctosys=0`。
- **D3 sysfixtime**：firmware 改 `package/base-files/files/etc/init.d/sysfixtime`：
  - `stop()`、`boot()` 都不再 `hwclock_save`。
  - `boot()` 的往前推改用**映像 build 時間**（`/etc/batman-build` 的 `BATMAN_BUILD_DATE` 或 rootfs 內 `/rom` 某固定檔的 mtime，實作時二擇一並寫進測試），不再用 `/etc` 最新 mtime。理由：`/etc` mtime 是第二個只往前、沒人能往回撥的下限（B4）；build 時間不會被執行中的寫入推到未來。
- **D4 時間來源 V8**：`/usr/sbin/batman-timesrc`（batman-provision），唯一寫 `RUNDIR/time` 的程式（tmp＋mv，持 `RUNDIR/time.lock` 的 flock）。
  - `boot`（新 init `S13`）依判定表寫初值：

    | `RUNDIR/rtc` | `rtc0/hctosys` | faketime restore | → source | → rtc |
    |---|---|---|---|---|
    | `present` | 1 | `unchanged` | `rtc` | `ok` |
    | `present` | 1 | `advanced` | `floor`（RTC 落後下限，R5） | `ok` |
    | `present` | 0 | 任一 | `floor` | `invalid` |
    | `probe-failed` | — | 任一 | `floor` | `probe-failed` |
    | `absent` | — | 任一 | `floor` | `none` |
    | `other-rtc` | 1／0 | 同上兩列 | 同上 | `other` |
    | 缺檔 | — | — | `unknown` | `unknown` |

  - `set app|ntp|ntp-lost`：helper 與 ntp hotplug 呼叫；`set` 時記 uptime（`age_s` 用）。
  - 格式：一行 `source=<s> rtc=<r> set_uptime=<n>`。
- **D5 `time/set`（新的不重開擁有者動詞）**：
  - 協定：provd `knownTypes`、`allowed[RoleOwner]`、`forward["time/set"]="time.set"`（`provd/session.go:60-104`）；helper `rVerbs`（`node/sl3.go:69-71`）、`dispatchR` 新 case、**加進 `stateChanging`**（`node/node.go:231-233`，I-10：狀態不明時凍結會改狀態的動詞）→ 試用、F5、factory-pending 拒絕。BLE 與 HTTP 都可（不帶秘密）。
  - 請求：`{1: unix_ms uint, 31: owner-op}`。App 在**收到 nonce 之後**才蓋 `unix_ms`。
  - helper 程序（持 `RUNDIR/time.lock`）：驗 owner-op（`verifyOwnerOp`，`node.go:583-624`）→ 套用時間＝`unix_ms`＋（現在單調時間 − nonce 發出時的單調時間）→ 範圍 [FLOOR, CEIL)（D9）→ 冪等：|套用時間 − 節點| < 2 s **且** `rtc=ok` → `applied=false` 結束 → p6 `log/time.log` 追加「requested signer old new」→ 寫 RTC（`unix.IoctlSetRTCTime` on `/dev/rtc0`；`rtc=probe-failed` 時先呼叫 `batclock rebind` 再試；沒有 `rtc0` 則 `none`）→ `settimeofday` → `batman-faketime save --force --strict` → `batman-timesrc set app` → p6 log 追加「result」。
  - 回覆：`{1: applied bool, 2: 之前的 source, 3: delta_ms int, 4: rtc ok|failed|none, 5: floor_saved bool, 6: logged bool, 7: ntp_warn bool}`。`ntp_warn`＝之前的 source 是 `ntp`（使用者決定：允許但警告）。
  - RTC 寫入失敗不中止：系統時鐘照設，回覆 `rtc=failed`；下次 `status` 顯示 `rtc=invalid` → App 會再送。
- **D6 status 時間欄位**：helper `status.get`（`node/readonly.go`）讀 `RUNDIR/time`，回一個新整數鍵（`219-protocol.cddl` status-resp 下一個空號）＝`{1: source, 2: rtc, 3: node_unix_s, 4: age_s（上次外部設定至今的秒數，uptime 算；沒有則省略）}`。provd 照今天轉送整數鍵（`provd/session.go:919-965`），**provd 不讀任何新檔**。source 值參照 CTS：`unknown`／`ntp`（標未驗證）／`app`（＝manual）／`rtc`／`floor`／`ntp-lost`。
- **D7 NTP 掛鉤（新邊界 B17）**：`/etc/hotplug.d/ntp/30-batman-time`，以 root 由 procd 執行。
  - 輸入當成「非 root、網路面」：只讀 `ACTION` 與 `stratum`，`ACTION ∈ {step, stratum, periodic, unsync}` 嚴格比對、`stratum` 必須是 0–15 的整數；其他變數一律不用。
  - `step`、`periodic`（且 stratum 0–15）→ `hwclock -w -u -f /dev/rtc0`（有 `rtc0` 才做）、`batman-timesrc set ntp`、`batman-faketime save`（**不** `--force`，下限只往前）。
  - `stratum`（0–15）→ `timesrc set ntp`。`unsync` → `timesrc set ntp-lost`。
  - 不擋擁有者。
- **D8 App**：
  - 擁有者登入後讀 status 時間欄位。自動送條件：source ≠ `ntp`，且（source ∈ {`floor`,`unknown`,`ntp-lost` 且 rtc≠ok} 或 |手機 − 節點| > 120 s）。120 s：漂移實測約 1.3 ppm（每年約 41 s），留餘裕。
  - 手動「校正時間」永遠可按；source=`ntp` 時先警告「節點正在跟隨 NTP（未驗證），可能被改回」。
  - |Δ| > 1 天時另外提示「時間大幅變動：OTS／TAK 憑證可能要重新產生」（§12）。
  - `TIME_SET` 加進 `owner.rs:968-970` 的 sent-list（斷線＝結果未知）。自動送用 `flow_busy`（`owner.rs:1020-1023`），使用者同時按別的動作 → 提示忙碌。
  - 舊節點：status 沒有時間鍵 → 不自動送、顯示「節點不支援」；`time/set` 回 unknown type → 同上。
- **D9 共用常數與 faketime 修正**：
  - `/usr/share/batman/time-bounds`（`FLOOR=1735689600` 2025-01-01、`CEIL=4102444800` 2100-01-01），faketime 與 helper 都讀這一份；helper 讀不到就用編譯時的同值並在 log 記一行。
  - `batman-faketime save`：加 `flock`（`/opt/batdata/.faketime.lock`）包住「讀時鐘 → rename」；開頭清 `"$FILE".tmp.*`；`--strict` 時任何略過都回非 0。`restore` 把結果寫 `RUNDIR/faketime-restore`（`advanced <from> <to>`／`unchanged`／`nofloor`）。

## 5. 擁有權

| 資源 | 唯一擁有者（可寫） | 唯讀者 |
|---|---|---|
| DS3231 時間＋OSF | 核心 RTC 驅動；呼叫它寫入：`time.set`（helper）、`30-batman-time`（NTP，hotplug root）、bench 工具；root（S-root，持有者可做） | hctosys、helper、bench `rtcprobe.py` |
| RTC 裝置存在（`rtc0`） | `batclock`（S11 建立；`rebind` 只由 helper 呼叫） | timesrc、helper |
| 系統時鐘 | 核心；呼叫寫入依開機順序：S00 sysfixtime（build 時間）、S11 hctosys、S12 faketime（下限）；之後 ntpd、`time.set` | 所有程式 |
| faketime 下限 | `batman-faketime`（持 `.faketime.lock`）；`--force` 只由 `time.set` 呼叫 | `restore` |
| V8 `RUNDIR/time` | `batman-timesrc`（持 `time.lock`） | helper `status.get` |
| `RUNDIR/rtc`、`RUNDIR/faketime-restore` | 各自的 batclock、faketime | timesrc |
| p6 `log/time.log` | helper | 人（bundle）、測試 |
| 常數 `time-bounds` | 映像（唯讀 squashfs） | faketime、helper |
| sysfixtime | firmware（base-files 補丁） | — |

`time.set` 的「檢查＋寫入」與 hotplug 的寫入以 `time.lock` 串起來：最後寫的贏，順序由鎖決定，不會出現「檢查通過、寫入前被 NTP 改掉、卻記成 app」。

## 6. 契約

| 介面 | 寫入者 → 讀取者 | 何時有效、格式 | 缺／舊／壞時 | 誰能寫（信任邊界） | 讀者的測試 |
|---|---|---|---|---|---|
| `/dev/rtc0` 時間 | 驅動 → hctosys、helper、hotplug | OSF=0；backport 後 OSF=1 讀回 `-EINVAL` | 沒有 `rtc0` → 下限；`-EINVAL` → 下限，fail-closed | root（B7／B15） | T1、T2 |
| `RUNDIR/rtc` | batclock → timesrc | 每次開機 S11；`present|probe-failed|absent|other-rtc` | 缺 → V8 `unknown` | root（RUNDIR root-only） | T4、T18 |
| `RUNDIR/faketime-restore` | faketime → timesrc | S12；`advanced <from> <to>|unchanged|nofloor` | 缺 → 視同 `unchanged`，V8 不會誤標 `rtc`：hctosys=1 且缺檔時標 `rtc` 但 `age_s` 省略（⚠️ 擇一，實作時寫進測試） | root | T19 |
| `RUNDIR/time`（V8） | timesrc → helper `status.get` | S13 起；一行三欄 | 缺 → status 回 `unknown` → App 自動送（最多多設一次時間）；壞 → 同缺 | root | T13 |
| status 時間鍵 | helper → provd → App | 每次 status | 舊節點沒有 → App 不自動送 | helper（B6、B5） | T9、T13 |
| `time/set` 請求 | App → provd → helper | owner-op 有效、nonce 60 s | ESchema／簽章錯／nonce 過期 → 拒絕 | 已驗證擁有者（B5、B6） | T5、T6、T16 |
| `time/set` 回覆 | helper → provd → App | `{1..7}` | 缺（斷線）→ App「結果未知」，下次讀 status | helper | T9 |
| ntp hotplug 事件 | ntpd（jail）→ ubus → procd → `30-batman-time` | 只讀 `ACTION`、`stratum` | 其他值 → 什麼都不做 | **user ntp 可觸發（B17）** | T8、T20 |
| faketime `save --force --strict` | helper → faketime | 值在 [FLOOR, CEIL) | 略過 → 非 0 → `floor_saved=false` | root | T5 |
| p6 `log/time.log` | helper → bundle | 每行：uptime、signer hash、stated、old、new、result | p6 沒掛上 → `logged=false`；檔超過 64 KiB 保留後半 | root | T5、T21 |

**改到既有介面的讀者**：status-resp 多一個鍵（既有 App 版本忽略未知鍵，`owner.rs` status 解碼：⚠️ 實作時確認並寫測試）；faketime 新增 `--strict`、restore 結果檔（既有呼叫者 K09／`run` 行為不變）；sysfixtime 行為改變（讀者：無程式讀它的結果）。

## 7. 指令 × 欄位

| 指令／事件 | RTC | OSF | 系統時鐘 | 下限 | V8 | 秘密？ | 網路來的？ | 可還原？ |
|---|---|---|---|---|---|---|---|---|
| S00 sysfixtime | — | — | build 時間（若較晚） | — | — | 否 | 否 | — |
| S11 batclock＋hctosys | — | — | RTC（OSF=0） | — | — | 否 | 否 | — |
| S12 faketime restore | — | — | 下限（若較晚） | — | — | 否 | 否 | — |
| S13 timesrc boot | — | — | — | — | 寫 | 否 | 否 | 每次開機 |
| K90 sysfixtime | **不再寫** | — | — | — | — | 否 | 否 | — |
| NTP step／periodic | 寫（hotplug） | 清 | ntpd 寫 | 只往前 | `ntp` | 否 | **是**（未驗證，B11／B12→B17） | App 自動送（|Δ|>120 s）可修正 |
| NTP unsync | — | — | — | — | `ntp-lost` | 否 | 是 | — |
| `time/set` | 寫 | 清 | 寫 | `--force` | `app` | 否 | 是（App，已驗證擁有者） | 擁有者再送；NTP |
| bench `rtcprobe.py set` | 寫 | 清 | — | — | — | 否 | 否 | 是 |

## 8. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 第一次開機（新卡、首次認領） | 時鐘＝`/etc` mtime → 下限 | 有效 RTC → S11 正確；認領後 App 自動送 | T1、T9 |
| 一般開機（啟動） | 同上 | S11 由 RTC 設時間 | T1 |
| 正常關機（停止） | K90 寫 RTC | 不寫 | T3 |
| 重開（reboot） | 同上 | 同上 | T3 |
| OTA 升級（已部署節點，舊卡） | — | rootfs 帶 batclock、kmod、補丁 → 開機就有 `rtc0`（不需 config.txt，`docs/boards-and-builds.md:135`） | T22（舊版卡 OTA 後 `rtc0` 存在） |
| OTA 回滾／降版到舊映像 | — | 舊映像沒有 kmod、沒有 batclock → 沒有 `rtc0` → R1；舊 K90 因 `[ -e /dev/rtc0 ]` 不成立不寫 RTC（`sysfixtime:33`）；RTC 不受影響。`time/set` 消失 → App 顯示不支援。**不碰 R，所以沒有 schema 問題** | T14 |
| sysupgrade stage 1／2 | — | 不涉及（RTC、下限在硬體與 p6，不在 rootfs） | 不適用：stage 不讀寫時間 |
| autocommit 提交／退回 | 用 uptime（`batman-autocommit:68,440`） | 試用中 `time/set` 被拒（stateChanging）；S11 的 hctosys 在 autocommit 之前；NTP 可能在試用中跳 → 見 §12 | T6 |
| 當機／當機迴圈 | — | 開機只讀；`time.set` 中途見 §13 | T7 |
| 斷電 | RTC 靠電池 | 同；OSF=1 不採用 | H3（已做）、T2 |
| 依賴重啟（helper／provd respawn、ntpd 重啟） | — | V8 在 RUNDIR，respawn 不影響；`time.lock` 由核心在行程結束時釋放；回覆遺失 → L3 | T13 |
| 元件活著但不服務 | — | **helper 不服務（S-helper-idle）**：status 沒有時間鍵、`time/set` 送不出，RTC 開機還原照常；**ntpd 活著但連不到伺服器**：沒有事件，V8 保持開機值，App 照規則送；**I2C 被佔住**：batclock 辨識失敗 → `absent`／`probe-failed`，回下限 | T23 |
| 靜默（EMCON） | — | `time/set` 不發射無線電 → 允許 | T6 |
| 平台 | Pi 4 ekh-bcm2711 | 只開 Pi 4（kmod 只進 ekh-bcm2711）；Pi 3A+ 不變；CM4／HAT v2（RV-3028）有自己的 `rtc0` → batclock 寫 `other-rtc` 不動作 | T4、T18 |

## 9. 節點狀態圖對照

依 `v20/state-layout/lifecycle-states.md`（現行唯一一份）§2、§4。

| 狀態 | RTC 開機還原（D1–D4） | `time/set`（D5） | 擁有者看到／能做 |
|---|---|---|---|
| F1 未認領 | 照常 | 拒絕：沒有擁有者（`sl3verbs.go:143-145`） | 認領完成後 App 自動送 |
| F3 已認領 | 照常 | 接受 | 自動或手動校正 |
| F3-li 上鎖未完成 | 照常 | 接受（verdict valid） | 同 F3 |
| F4 網路成員 | 照常 | 擁有者接受；成員拒絕（`session.go:86`） | 成員看得到來源，不能改 |
| F5 無效（凍結） | 照常 | 拒絕：stateChanging → EState（`node.go:247-253`） | 現有 F5 畫面；時間仍顯示來源 |
| F6 恢復原廠中 | 照常；恢復原廠**留**下限與 RTC（`reset.go:148` `cleanP6` 只清 log／crash／三個標記；`255-owner-reset.md:117`）。理由：時間不是前任的秘密，留著比 2025 準 | 拒絕：factory-pending → EState（`node.go:247-253`） | 新擁有者認領後若差距 > 120 s，App 自動修正（前任設錯的 RTC 也會被修） |
| F9 暫停（#13） | 尚未存在，不適用 | — | — |
| 試用槽（OTA trial，S-slot） | 照常 | 拒絕：EBusy（`node.go:244-246`）；I-4「試用不改狀態」 | 提交後下次連線自動 |
| S-p6 | 下限讀不到／存不了（faketime 略過） | 接受；`floor_saved=false`、`logged=false` | App 顯示「節點資料分割區異常，時間只到下次開機」 |
| S-helper-idle | 照常 | 送不出 | App 顯示 helper 不服務（現有） |
| S-bypass | 照常 | 拒絕（不讀 R） | 現有畫面 |
| S-root | 照常；root 可 `hwclock -w`／`date -s`（持有者可做，S3） | — | — |

## 10. 功能 × 功能

| 功能 A | 功能 B | 互動與規則 |
|---|---|---|
| NTP | `time/set` | 不擋（R113）；`ntp_warn`；兩者都寫 RTC，`time.lock` 定順序，最後寫的贏 |
| NTP | 下限 | NTP 只讓下限往前；只有 `time/set` 能往回 |
| GPS（#90，未來） | 本設計 | chrony 後：只有外部來源寫 RTC、更新 V8；`--force` 只給已驗證來源 |
| faketime 下限 | RTC | RTC ≥ 下限 → RTC；RTC < 下限 → 下限往前推（source `floor`），不回寫 RTC |
| `time/set` | owner-op nonce | Go 單調讀數，settimeofday 不影響到期（A6，T10） |
| `time/set` | 試用／F5／恢復原廠 | 拒絕（§9） |
| `time/set` | maint（維護模式） | 互不影響；不寫 R |
| 時鐘跳動 | §12 的讀者 | 見 §12 |
| RTC | 608B（I2C-1） | 0x68／0x60；H4 1000 輪零錯誤；batclock 的辨識讀取只讀 0x68 |
| 1PPS（#395） | 本設計 | 只讓 `kmod-pps-gpio` 進同一次 build |

## 11. 機制狀態機與閉環檢查

圖 `174-rtc-states.svg`（v2）。**保存的值**：V1 RTC 時間、V2 OSF、V3 下限、V5 `rtc0`／`RUNDIR/rtc`、V6 系統時鐘、V8 來源；V4（`/etc` mtime）不再是輸入（D3）；V7（kernel NTP 狀態）不再當判斷依據（實測 1 s 內回 UNSYNC）。
**狀態定義**：電源 × RTC 紀錄（V1＋V2）× 系統時鐘來源（V8）。**初始狀態**＝未上電的 OFF-K／OFF-L／OFF-N。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| OFF-K／OFF-L／OFF-N | [上電] / 開機 | BOOT |
| OFF-K | [電池沒電／被拔] / 硬體設 OSF | OFF-L |
| BOOT | [batclock: absent／probe-failed／other-rtc 無效] / S00 build 時間、S12 下限 | R1 |
| BOOT | [present, OSF=1] / hctosys 不設（`hctosys=0`）、S12 下限 | R2 |
| BOOT | [present, OSF=0, RTC ≥ 下限] / hctosys 設 | R3 |
| BOOT | [present, OSF=0, RTC < 下限] / hctosys 後 S12 往前推 | R5 |
| R1 | [NTP step 或 `time/set`] / 設時鐘（`probe-failed` 時 `time.set` 先 rebind，成功則寫 RTC） | R6（或 R4） |
| R2／R3／R5 | [NTP step／periodic] / hotplug 寫 RTC、下限只往前 | R4 |
| R2／R3／R5 | [`time/set` 接受] / 寫 RTC → 時鐘 → 下限 `--force` | R4 |
| R4 | [NTP unsync] / V8=`ntp-lost` | R4（來源標記改變） |
| 任一 R | [斷電／當機／正常關機] / 不寫 RTC | OFF-K／OFF-L／OFF-N |

**迴圈（cycle，每一個都問靠什麼停）**：

| 迴圈 | 靠什麼停 | 上限 |
|---|---|---|
| C1 BOOT→R2→OFF-L→BOOT（RTC 失效、沒有外部時間） | App 自動送（source=floor、rtc=invalid）／NTP／換電池 | 下次擁有者連線；無害 |
| C2 BOOT→R5→OFF-K→BOOT（RTC 落後下限） | App 自動送（source=floor） | 同上 |
| C3 下限被推到未來 → 正確時間每次開機被蓋 | `time/set` 的 `--force`（只有它能往回） | 一趟 |
| C6 `/etc` mtime 在未來 → S00 推回未來（v1 B4） | D3：S00 不再用 `/etc` mtime | 不存在了 |
| C7 faketime 週期 save 與 `--force` 競爭（v1 A11） | `.faketime.lock` 串起來 | 一趟 |
| C8 R1 節點每次登入都自動送 | 每次只設一次；不寫 R；p6 log 有上限 64 KiB | 每次登入一次；無害 |
| C9 假 NTP 寫 RTC → 擁有者修正 → 假 NTP 再寫 | 擁有者每次登入修正（|Δ|>120 s）；根治要換到有驗證的 NTP（NTS／chrony，#90） | 不自動結束；記為殘餘風險（R41，§18） |

**死角**：R2（等 App／NTP）；OFF-L（換電池）；`probe-failed` 且 rebind 也失敗（電池座空著）→ 擁有者看到「時鐘電池可能沒裝」，人處理。**成對條件**：BOOT 的條件以 batclock 結果×`hctosys`×restore 結果劃分，互斥且涵蓋全部（缺檔 → `unknown`）。
**這一趟（v2）新找到並處理的**：C6、C7、C9；`probe-failed` 的出路（rebind）。

## 12. 依賴元件在每個狀態做什麼

| 狀態／事件 | 依賴元件 | 這段期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| R1、R2、R5（source floor／unknown） | App（D8） | 自動送 `time/set` | 「已用手機時間校正」或原因 | 接受 → R4／R6 | T9 |
| R2 | helper status | rtc=`invalid` | 「時鐘電池可能沒電」 | 換電池＋送時間 | T13 |
| R1（probe-failed） | helper status、`time.set` | rtc=`probe-failed`；`time.set` 先 rebind | 「時鐘電池可能沒裝」 | rebind 成功／人處理 | T18 |
| 開機 S11–S12 | batdata-mount 開機紀錄（`95-batman-storage:376,706`） | S11 之後用 RTC 時間；R1／R2 用 build 時間 | 紀錄時間偏舊但合理 | S12 | T2 |
| 時鐘往前／往回跳（`time/set`、NTP step、S12） | OTS／TAK 憑證簽發（`batman-ots-firstload`，START=95）與 OTS gateway（`289-eud-gateway.md:463`） | 跳動前簽的憑證效期以舊時鐘為準；往回跳 → EUD 看到 notBefore 在未來；往前跳 → 可能已過期 | |Δ|>1 天時 App 提示「OTS／TAK 憑證可能要重新產生」（D8） | 擁有者照既有流程重簽（runbook）；本單不自動重簽 | T17（OTS 在跑時 ±1 年校正，記錄 TAK 用戶端行為） |
| 時鐘跳動 | autocommit 新鮮度 `-mmin -1`（`batman-autocommit:605`）、dry-run 鎖 `-mmin +1`（`:266`） | 試用中 `time/set` 被拒；NTP 在試用中跳 → 一輪判「stale」或鎖不被接手 | 試用可能多等一輪或退回 | 下一輪／期限 | 既有行為（NTP 今天就會跳）；記在本單清單：改用 uptime |
| 時鐘跳動 | halow-status guardian `-mmin -2`（`halow-status:123`） | 往前跳 → 一次 WARN「stale」 | 一次警告 | 下一次寫入 | 清單 |
| 時鐘往回跳 | OTS reconcile 暫停 TTL（`deploy/ots/reconcile-resources.sh:30`） | 暫停在跳動幅度內不失效 | OTS 資源修正暫停過久 | 人或下一次暫停 | 清單：改用 uptime；T17 一併觀察 |
| 時鐘跳動 | batpower（`batpower:74-109`） | 經過時間錯一次（目前沒焊 INA226） | — | — | 交 #239 |
| R4（source ntp） | App | 不自動送；手動送前警告 | 「跟隨 NTP（未驗證）」 | `ntp-lost` | T6、T9 |
| 任一 | meshled（年份 ≥ 2020）、joinwatch、halow-status `:6`、日誌 | 不受影響（下限 ≥ 2025；uptime） | — | — | 既有 |

## 13. 中斷表

**`time.set`（helper；鎖＋6 次寫入）**。中斷＝斷電、helper 收到 TERM／INT／HUP、provd 斷開導致 PIPE（helper 寫回覆時）、`Exec` 60 s 逾時、第二個請求（被 ops 一次一個與 `time.lock` 排除）：

| 做完哪一步 | 留下什麼 | 下一次 |
|---|---|---|
| 拿到 `time.lock` | 鎖（行程結束時核心自動釋放，flock） | — |
| p6 log「requested」 | 一行 requested、沒有 result | App 讀 status 再判斷；log 讀者把沒有 result 的 requested 當成「結果未知」 |
| 寫 RTC | RTC 新、OSF=0；其他舊 | 開機 S11 用新 RTC → R3 ✅；不重開 → status 顯示舊 source → App 再送（rtc ok 且 |Δ|<2 s → 冪等不寫） |
| settimeofday | RTC、時鐘新 | ✅ |
| faketime `--force`（tmp＋sync＋mv；開頭清舊 tmp） | 下限新；中斷時可能留一個 tmp（下一次 save 開頭清掉） | ✅ |
| timesrc set app（tmp＋mv） | V8 新 | ✅ |
| p6 log「result」 | 完整 | — |

- 子行程（faketime、timesrc、batclock rebind）由 `provstore.Exec` 以 Setpgid 啟動、逾時整組殺掉（`provstore/exec.go:24-50`）；不留掛載、不持其他鎖。順序理由：先寫 RTC，任何中斷都落在「下次開機用新時間」。
- **batclock（S11）**：`new_device` 後斷電 → 下次開機重來（sysfs 裝置在 RAM）；中途被 TERM → `rtc0` 可能已建立但結果檔沒寫 → S13 看到缺檔 → `unknown` → App 送（無害）。
- **開機 S00–S13**：只讀 RTC、只設系統時鐘；結果檔在 RUNDIR（tmpfs）；不留東西。
- **關機**：K90 不寫 RTC；K09 faketime save（持鎖、原子）。
- **NTP 掛鉤**：`hwclock -w`、timesrc、faketime 三個寫入各自原子；中斷後下一個 ntpd 事件再做；多個事件同時（`step` 與 `stratum` 相隔數 ms，`ntpd.c:977-983,1014-1017` spawn 不等待）以 `time.lock` 串起。

## 14. 跨元件對話（階梯圖）

圖檔：`174-rtc-ladders.mmd`（L1–L8）。線：App ─B5─ provd ─B6─ helper(root)；節點內 kernel／DS3231、batclock、faketime、timesrc；ntpd ─B17─ procd hotplug(root)。

**各線的限制（來源）**：
- App：先 `op/nonce` 再蓋時間、簽章、送出（`app/rust/bridge/src/api/owner.rs:1020-1033`，改成收到 nonce 後才蓋時間）；斷線＝結果未知（`owner.rs:968-970`，加 TIME_SET）；一次一個 owner-op（`flow_busy`）。
- provd：RoleOwner（`session.go:76-88,660-661`）；BLE 握手 20/min（`server.go:37`）、HTTP 10/min（`http.go:32`）；status 1 次／秒（`session.go:935-942` ERate）；ops 一次一個（`helper.go:212-214`）；訊息 8192 B（`frame.go:15`）；等 helper 330 s 逾時（`server.go:24`）。
- helper：`ownerOpType` 比對（`sl3verbs.go:140-141`）；Claimed／Member（`:143-145`）；nonce 60 s、每 h 4 個（`node.go:288-298`）；stateChanging 閘門（`node.go:231-253`）；socket 5 連線/s、最多 4 條（`sock/sock.go:27-31`）；`Exec` 60 s（`provstore/exec.go`）。
- ntpd：ujail、user ntp、`CAP_SYS_TIME`；hotplug 經 ubus，ACL 允許 `hotplug.ntp`；procd 只濾 `LD_*`／`PATH`（`hotplug-dispatch.c:228-249`）；`step`／`stratum` 可相隔數 ms 連發。
- kernel：`STA_UNSYNC` 在 busybox ntpd 下 1 s 內回來（47ee 實測 2026-12-10，`probe-adjtimex/result-47ee.txt`）。

**畫了哪些情況**：L1 正常；L2 **拒絕**（非擁有者、試用／F5／恢復中、範圍外）與 NTP 時只警告；L3 **沒有回覆**（斷線、provd 重啟、逾時）；L4 helper **中途重開**／斷電；L5 **惡意**擁有者；L6 開機（節點內同一個信任區，不跨信任邊界）；L7 NTP（B11／B12 → B17）；L8 **被攻破的 ntpd** 冒充 hotplug 事件。

**跨信任邊界的箭頭**：App→provd **B5**；provd→helper **B6**；ntpd→procd hotplug **B17（新）**；NTP 伺服器→ntpd **B11／B12**；helper／hotplug→DS3231 **B7**；本機其他程式→`/dev/rtc0`、RUNDIR、helper socket **B15**。
**惡意的一方**：L5（擁有者送極端時間：只擋範圍，記 p6 log，下次真擁有者登入自動修正）；被攻破的 provd 偽造 `time.set` → helper 驗 owner-op（R44），偽造不了；provd 謊報 status 的 source → 只影響 App 送不送（可用性），App 簽的 `time/set` 綁 nonce，不能轉用；L8 被攻破的 ntpd → 只能觸發已知動作，新增的權力只是「把它本來就能設的時鐘存進 RTC」，下限只往前。

**對話結束時各方以為 vs 實際**：
- L1：App 以為節點時間＝手機（±2 s）；實際相同（V8=app、RTC 寫入、下限已存）。
- L2：拒絕 → App 以為沒套用；實際沒寫任何東西、也沒有 log 行。NTP 警告 → App 以為已套用但可能被改回；實際如此。
- L3：App 先「未知」，再讀到 `app`；實際已套用。
- L4：App 以為未知；實際 RTC 已新，重開後 source=rtc、|Δ| 小 → App 不送，一致。
- L5：雙方都以為 2099；實際 2099（惡意）；下次真擁有者登入修正。
- L7：ntpd 以為已同步；實際時鐘已校、RTC 已寫、下限只往前。
- L8：ntpd（攻擊者）以為能改下限往回、改 V8 任意值；實際只能觸發四個已知動作。

## 15. 假設與證據

| # | 假設 | 證據 | 狀態 |
|---|---|---|---|
| A1 | 驅動 S10 載入 | `package/kernel/linux/modules/rtc.mk:18`；`etc/init.d/boot:4,44` | 讀源碼 ✅ |
| A2 | 註冊時 hctosys、`hctosys` sysfs | `drivers/rtc/class.c:430-432,59-90`；`sysfs.c:106-125`；47ee 實測 `setting system clock …`、`hctosys=1` | ✅ 實測 |
| A3 | 6.6 驅動不看 DS3231 OSF | `rtc-ds1307.c:250-290,371-390,1823-1825` | 讀源碼 ✅（兩位審查者也核對） |
| A4 | busybox ntpd 下 STA_UNSYNC 1 s 內回來、SYSTOHC 不可靠 | `ntpd.c:1638,1731-1732`；`ntp.c:459-462,629`；47ee 實測（`probe-adjtimex/result-47ee.txt`） | ✅ 實測 |
| A5 | `/etc/hotplug.d/ntp/*` 由 procd 以 root 執行、只濾 `LD_*`／`PATH` | `ntpd-hotplug:5-10`；`hotplug-dispatch.c:228-249`（審查 A、B 讀過）；47ee 有 `25-dnsmasqsec` | 讀源碼；真機 T8 |
| A6 | settimeofday 不影響 nonce | `cmd/batman-provhelper/main.go:213`；`node.go:279,298` | 讀源碼；T10 |
| A7 | 沒焊 RTC 的板子：batclock 辨識失敗、不建裝置、不拖慢開機 | 辨識只讀 0x68（無裝置時 NACK） | **未驗證**：T4（晶片節點） |
| A8 | `settings/set` 會重開，不能用 | `node/sl3verbs.go:4-6`；`cmd/batman-provhelper/sl3.go:358-361` | ✅ |
| A9 | 漂移 ±2 ppm 以內 | 47ee −1.15～−1.3 ppm（`h2-drift-*.csv`） | 量測中 |
| A10 | Batman 只有 faketime 設時鐘 | grep `feed/`、`deploy/` | ✅ |
| A11 | OTA 不帶 config.txt | `docs/boards-and-builds.md:135` | ✅ |
| A12 | sysfs `new_device` 可建 DS3231 | 47ee 實測 `new_device rc=0`、`registered as rtc0` | ✅ 實測 |
| A13 | 既有 App 忽略 status 的未知整數鍵 | — | **未驗證**：T9 |
| A14 | 容器（OTS／docker）拿不到 `/dev/rtc0`、`CAP_SYS_TIME` | — | **未驗證**：T15 一併檢查 `docker inspect` |
| A15 | 電池快沒電（2.6 V）時晶片開機後正常回應 | 兩次斷電後第一次讀成功（`h3-cut10min.txt`、15:54Z） | ✅ 實測（開機 10 s 時的時間點待 T2） |

## 16. DFD

- 觸及的信任邊界：**B5**、**B6**、**B7**、**B11／B12**、**B15**，以及新增 **B17「ntpd（user ntp，ujail，網路面）→ procd hotplug（root）」**（凍結時加進 `255-threat-model.md` §2）。
- 流程：新增 **F16「擁有者把手機時間給節點」**；**F12**（成員看 status：多了時間來源，可讀不可寫）；**F14**（更新／降版：本設計不碰 R，降版只讓 `time/set` 消失）。
- 新元素：`batclock`、`batman-timesrc`、V8 與兩個結果檔（RUNDIR）、`30-batman-time`、helper `time.set`、p6 `log/time.log`、`time-bounds`。

## 17. STRIDE

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 `time/set`（F16） | 冒充擁有者 → owner-op＋nonce（R44）；被盜擁有者手機被接受（殘餘 §10-8） | 改時間值 → 簽章涵蓋 body（`proto.go:85,95`） | p6 log 記 signer、stated、old、new（R119） | 時間不是秘密 | 每次登入最多一次；provd 速率限制 | 成員／匿名 → `allowed` 只給 RoleOwner；helper 再驗；stateChanging |
| B5 status 時間鍵（F12） | — | 被攻破的 provd 謊報 source → 只影響送不送 | — | 成員看得到節點時間：可接受 | 謊報 `ntp` 讓 App 不自動送（手動仍可） | — |
| B6 helper | 被攻破的 provd 冒充 → helper 驗 owner-op | 改 raw body → 簽章失敗 | helper log | — | 壓到 nonce 到期才送 → 時間補償用單調時間，誤差 ≤ 傳送時間 | provd 不能寫 RTC |
| B17 ntpd → hotplug（新） | user ntp 可冒充事件 | 環境變數 → 只讀 `ACTION`、`stratum`，嚴格比對 | hotplug 寫 syslog 一行 | — | 事件洪流 → 每次最多寫 RTC＋V8，下限只往前；`time.lock` | ntp 觸發 root 寫 RTC：新權力只限「存它本來就能設的時鐘」；不 `--force`、不碰 R |
| B11／B12 NTP（含 DHCP 給的伺服器） | 假 NTP → 改時鐘、存進 RTC（R41 接受；殘餘 C9） | 同左 | — | — | 不給 NTP → 留在 RTC／App | 只動時鐘與 RTC |
| B7／B15 `/dev/rtc0`、RUNDIR、`/dev/i2c-1` | — | root 可直接改（S3） | root 寫入無紀錄（接受） | 不是秘密 | I2C 卡住 → batclock 回下限（fail-closed） | 非 root 程式：`/dev/rtc0` root 0600（實測）、RUNDIR root-only（`rundir.sh`）→ T15 負向；容器 A14 |

## 18. 安全

- **資產**：節點時間的可用性與連續性（紀錄、OTS 憑證效期的合理性）；**沒有**秘密；裝置控制權不受影響。
- **行為者**：
  - **遠端攻擊者**：經 B11／B12 送假 NTP（含 DHCP 指定的伺服器）→ 能改時鐘、經 B17 存進 RTC；不能讓下限往回、不能擋擁有者（R113）。擁有者下次登入自動修正（|Δ|>120 s）。殘餘風險 C9 記在 §10-3 類（R41）。經 B5 沒有擁有者金鑰送不了 `time/set`。
  - **本機無特權程式**：不能寫 `/dev/rtc0`（root 0600，實測）、RUNDIR、helper socket（peer uid 471，`sock/sock.go:194-201`）；能否觸發 `hotplug.ntp` 由 ubus ACL 決定（只有 user ntp）→ 負向測試 T15、T20。
  - **被攻破的元件**：provd → 偽造不了 owner-op（R44），只能影響可用性；ntpd → B17 只能觸發四個已知動作；容器 → A14（T15 驗）；helper 本來就是 root。
  - **實體取得**：持有者可拔電池、改 p6 的下限檔、直接寫 RTC（S3、T-ND11(c)）→ 時間不可信，但沒有決策依賴它（R41）。
  - **供應鏈**：上游補丁 `a091e1ba3b68` 照原樣 backport、檔頭記來源；DS3231 模組沒有可程式部分；之後 kernel bump 時要檢查補丁是否已被上游 6.6 收進（記在清單）。
  - **我們自己的錯**：v1 的 K90 洗白、兩個下限、NTP 判斷錯誤都由設計與實測找到；常數只有一份（D9），避免 shell 與 Go 數字不同。
- **攻擊面變化**：新輸入 `time/set {1: unix_ms}`（B5，只有擁有者，範圍檢查）；status 新鍵（輸出）；`30-batman-time` 的 hotplug 環境（B17，只讀兩個變數）；batclock 的 I2C 辨識讀取；新 kmod。
- **特權**：helper（root）做 `settimeofday`、`RTC_SET_TIME`、呼叫 batclock rebind；hotplug 腳本以 root 跑（procd 決定）；provd 維持 uid 471，只轉送；batclock、timesrc 是 root init／工具。
- **秘密**：本設計不碰任何秘密。
- **失敗時（fail-secure）**：RTC 讀失敗、OSF=1、辨識失敗 → 不採用、回下限（fail-closed）；V8 缺 → `unknown` → App 送（fail-safe，最多多設一次時間）；`time/set` 檢查失敗 → 拒絕、不寫、不記 log；hotplug 未知輸入 → 什麼都不做。沒有 fail-open。
- **負向測試**：T6（成員、匿名、未認領、試用、F5、恢復中、範圍外被拒）、T15（非 root 寫 `/dev/rtc0`、RUNDIR、helper socket 被拒；容器裡沒有 `/dev/rtc0`、沒有 `CAP_SYS_TIME`）、T16（重放用過的 `time/set` 被拒）、T20（以 user ntp `ubus call hotplug.ntp call` 帶 `ACTION=step stratum=1 BOGUS=x` 與未知 ACTION：下限不往回、只做預期動作、未知 ACTION 不動）、T2（OSF=1 不被採用；負對照＝沒有 backport 會撥回 2000）。
- **R-n 對照**：R41 維持；R44（`time/set` 有簽章；NTP 路徑不給往回撥下限的權力）；R113 符合（NTP 不擋擁有者，`ntp` 標未驗證）；**R116** 授權表加一列 `time/set`（擁有者類，§19）；R119（p6 log 帶 signer、stated、old、new、result）；R120（不再碰 maint 稽核）；I-10（stateChanging）。威脅 S3、T-PH7、T-ND2、T-ND11(c)。

## 19. 基準文件更新

| 基準 | 這次改什麼 | 何時 |
|---|---|---|
| `lifecycle-states.md` | **不改**主狀態（F1–F9 不變）；§4 旁支加一段「時間子系統狀態 R1–R6，見 #174 設計」 | 設計凍結時 |
| `255-threat-model.md` | **新增** B17、F16；R116 授權表加 `time/set`；S3、T-ND11(c) 改成「已有 RTC（#174）；擁有者與持有者能設；NTP 未驗證也能存進 RTC」；B7 註記 RTC 共用 I2C-1 | 設計凍結時（公開副本隨合併本設計的 PR） |
| `security-architecture.md` | **不改**原則（O-13、D4）；`:430` #174 那一列更新為「RTC、App 時間、NTP 寫 RTC 已有，仍不依賴時鐘」 | 設計凍結時 |

## 20. 測試清單（追溯表在凍結後展開）

T1 有效 RTC 開機 S11 設時間（負對照：今天的映像）；T2 OSF=1 不撥回 2000（負對照：沒有 backport）；T3 正常關機不寫 RTC（負對照：原版 sysfixtime）；T4 無 RTC 的 Pi 4 行為同今天、開機時間不變；T5 `time/set` 接受，回覆七欄、p6 log、下限、V8，含 p6 卸載；T6 拒絕各情況與 NTP 警告；T7 寫完 RTC 後殺 helper → 下次開機用新時間；T8 NTP step／periodic → RTC 寫入、V8、下限只往前（本地 NTP 伺服器）；T9 App 自動送／不送／舊節點／未知鍵；T10 settimeofday 不影響 nonce；T11 OSF 一直保持；T12 斷電保持（H3 已做）；T13 helper status 讀 V8；T14 回滾到舊槽；T15 本機無特權與容器負向；T16 重放；T17 OTS 在跑時 ±1 年校正；T18 probe-failed 與 rebind（電池座空著）；T19 R5 判定（RTC 落後下限）；T20 hotplug 負向；T21 p6 log 上限；T22 舊卡 OTA 後 `rtc0` 存在；T23 helper 不服務、ntpd 連不到伺服器、I2C 被佔住。全部進 daily-validation（破壞性的標 DESTRUCTIVE）。

## 21. 本單檢查清單（不另外開單）

- [ ] autocommit `-mmin` 新鮮度與鎖、halow-status `:123`、OTS reconcile 暫停 TTL 改用 uptime
- [ ] batpower 改用 uptime（#239 一併）
- [ ] kernel bump 時檢查 `a091e1ba3b68` 是否已在上游 6.6
- [x] owner-reset 是否清下限：不清（`reset.go:148`，審查 A15、B13）
- [x] faketime tmp 名稱：不固定（`$FILE.tmp.$$`）→ D9 開頭清
