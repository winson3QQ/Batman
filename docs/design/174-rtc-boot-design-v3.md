# #174 RTC 開機還原＋App 給初始時間 — 設計 v3

- 單：winson3QQ/Batman#174（上層 #75 v2.0 成果二）。相關：#395（GNSS／1PPS）、#90（GPS 授時，換 chrony）、#502（時間不可信時誠實顯示）、#411（I2C1 共用匯流排）、#239（batpower）。
- 狀態：**第 3 輪審查**。第 2 輪兩位都 REJECT（A：1 個 design MAJOR；B：3 個 design MAJOR），三個都出在 v2 新增的「NTP hotplug 寫 RTC」路徑（B17）與節點內腳本共用的鎖、環境變數。依本專案兩輪上限交回擁有者；**擁有者決定 2026-12-10：選 A——拿掉 NTP 寫 RTC 的路徑，改完再送一輪**（#174）。§0 逐條對照第 2 輪發現。
- 擁有者同時定的原則：**外部時間來源（NTP、日後的 GPS）只寫系統時鐘；RTC 只由 `time/set`、bench 工具寫入**；NTP／GPS 寫回 RTC 留給 #90（chrony `rtcsync`）。
- 附檔：狀態圖 `174-rtc-states.svg`（v3）、階梯圖 `174-rtc-ladders.mmd`（v3，L1–L8）。v1 工作檔 `174-rtc-state-model.md` 只當歷史，以本文為準。
- 原始碼依據：Batman `853d7e31`（`feed/batman-prov/src` 下的 Go 檔省略前綴）；firmware WSL `~/firmware-2710` `711dcfe6`（kernel `linux-6.6.138`、busybox 1.36.1、procd 2026.03.14）。
- 上機證據（47ee）：硬體段（讀、斷電保持、負對照、與 608B 共存、漂移 −1.15～−1.3 ppm）、sysfs `new_device`＋hctosys、`adjtimex` UNSYNC 1 s 內回來、OTA 不帶 config.txt，見 #174 留言 7556167874、7557963296、7567649029、7568571686、7571365710。

## 0. 第 2 輪發現對照

| 第 2 輪發現 | v3 怎麼處理 | 位置 |
|---|---|---|
| A#1／B M-1 `time.lock` 巢狀自鎖、hotplug 無逾時、`/dev/rtc0` 獨佔開啟 | hotplug 拿掉。`time.lock` 只有兩個持有者：S13 `timesrc boot`（此時 helper 還沒啟動）與 helper `time.set`（最外層）；helper 用 `ExtraFiles` 把已上鎖的 fd 傳給 `timesrc set --locked`，timesrc 以 `flock -n 3` 驗證是同一個開啟描述；helper 取鎖上限 5 s → `EBusy`。執行期開 `/dev/rtc0` 的只剩 helper（在鎖內）；`EBUSY` 重試 3 次 → `rtc=failed` | D4、D5、§5、§13、L1、L8 |
| B M-2 被攻破的 ntpd 經環境變數讓下限往回 | B17 不存在了（沒有 hotplug）。另外 D9 拿掉 `batman-faketime` 的 `FAKETIME_FLOOR／CEIL／INTERVAL` 環境覆寫，只讀常數檔；helper 子行程本來就用乾淨環境（`cmd/batman-provhelper/main.go:76,87`） | D9、§17 |
| A#6／B M-3 「擁有者會自動修正假 NTP」與 D8 矛盾 | D8 不再看來源是不是 NTP（節點也不再標 `ntp`）：|Δ| > 120 s 就自動送。假 NTP 可達期間會和 App 互相改回，每次登入一次；照實寫進 C9、§18 | D8、§11、§18 |
| B M-4 `step`／`unsync` 一律帶 `stratum=16` | 不適用（沒有 hotplug） | — |
| A#2／B m-3 電池座空著時辨識讀取 I/O error → `absent` | 辨識分三種：位址 NACK → `absent`；讀取錯誤或內容不符 → 100 ms 後重試一次，仍錯 → `probe-failed`；符合 → `new_device` | D1 |
| A#3 系統時鐘跑快時下限蓋過正確 RTC、跨開機累積 | `restore` 在 `hctosys=1` 時，只有「下限 − 時鐘 > 3600 s」才往前推 | D9、§10、判定表 |
| A#4／B m-4 判定表缺列、缺檔規則未定、init `restart` 會蓋掉 | 補 `nofloor` 列；壞值、`date -s` 失敗、缺檔都定義；timesrc init 只有 `boot()`，`start()` 空 | D4 |
| A#5／B m-1 V8 `rtc` 欄位開機後沒人寫；rebind 語意 | `timesrc set app --rtc <結果>`；`batclock rebind` 定義為「只在 `RUNDIR/rtc`＝`probe-failed`：delete→辨識→new，結果寫回 `RUNDIR/rtc`」；`rtc=other` 時 helper 不寫 RTC | D1、D4、D5 |
| A#7／B m-2 V8 停在 `ntp` | 不適用（不再有 `ntp` 來源） | — |
| A#8 rebind 會在執行中再跑 hctosys | helper 在 rebind **之前**讀 old 與 delta；中斷表加一列 | D5、§13 |
| A#9 稽核 fail-open 未說明；p6 log 開檔 | §18 寫明 fail-open 與理由（R41）；`O_NOFOLLOW|O_APPEND|O_CREAT 0600`，截斷用 `O_EXCL|O_NOFOLLOW` tmp＋rename（照 `node/updwork.go:116,145`） | D5、§18 |
| A#10 hotplug 的 `step` 死碼、faketime save 多餘 | 不適用（沒有 hotplug） | — |
| A#11／B m-6 兩種補償疊算 | 選一種：App 照今天在送 `op/nonce` 前蓋時間（不改 App 流程），helper 補「現在 − nonce 發出」的單調時間；誤差上限＝`op/nonce` 請求的單程上傳時間 | D5 |
| A#12 驅動綁定後 `i2cset` 回 `EBUSY` | batclock 辨識與 bench 工具一律用 `i2ctransfer`（`I2C_RDWR`，不經 `I2C_SLAVE` 檢查）；rebind 先 `delete_device` 再辨識 | D1、§21 |
| A#13 sysfixtime 也改到 Pi 3A+；build 時間來源 | §8 平台列照實寫 Pi 3A+；build 時間來源列入實作清單（附測試） | D3、§8、§21 |
| A#14 I2C-1 被 DS3231 卡住 → 608B 身分 → F5 | §12 補一列＋bench 測試 T24；執行期碰 DS3231 的只剩開機 hctosys、`time.set`（不再每 11 min） | §12 |
| A#15 手機時間是手動或錯的 | 自動送多一個條件：Android 只在 `AUTO_TIME` 開啟時自動送；iOS 讀不到 → 自動送前顯示手機時間讓擁有者看到（⚠️ iOS API 未確認） | D8 |
| B m-5 漏了 `ownerOpType`、`dispatchR` | D5 閘門清單補齊，照 `reset_test.go:51-55` 加「每張表都有」測試 | D5 |
| B m-7 R119 被拒的嘗試；恢復原廠清 log | §18 照實寫既有缺口（被拒只進 syslog，隨 #255 v2.2）；§9 F6 寫明 `log/time.log` 會被清 | §9、§18 |
| B m-8 事件洪流打 I2C-1 | 不適用（沒有 hotplug）；`time/set` 受 nonce 每小時 4 個限制 | §17 |
| B m-9 A14 可從源碼回答 | A14 改為「源碼 ✅＋T15 實機」 | §15 |

## 1. 需求與範圍

1. 節點開機時，系統時鐘從 RTC 來，而且早於任何用到牆上時間的程式（S11，早於 batdata-mount 與 faketime）。
2. RTC 失效（OSF=1）時不採用它。**RTC 只由 App（`time/set`）與 bench 工具寫入**；猜的時間（下限、build 時間）不寫，外部來源（NTP、GPS）也不寫（擁有者決定 2026-12-10；寫回交 #90 chrony `rtcsync`）。
3. **App 提供初始時間**（使用者決定 2026-12-10）：擁有者連線時，時間未知或差距 > 120 s 就自動送手機時間；節點頁有手動「校正時間」。
4. 優先順序：NTP ＞ App ＞ RTC ＞ 下限。實際落法：NTP 在場時 ntpd 照今天調整系統時鐘，會蓋過 App 設的值；App 不被擋（R113：允許、提示）。GPS 本單不做（#90）。
5. 節點把時間來源告訴 App（#502 誠實顯示）。節點不知道 busybox ntpd 是否已同步（實測 `STA_UNSYNC` 1 s 內回來，ntpd 沒有狀態查詢），所以只報「ntpd 正在執行」，App 照實寫「可能跟隨 NTP（未驗證）」。

**不處理（明說）**：
- NTP／GPS 寫回 RTC（#90）。後果：有 NTP 的節點 RTC 不會被 NTP 校正；開機到 NTP 同步之間的時間誤差 ≈ RTC 漂移（實測約 −1.2 ppm，一年約 38 s），之後 ntpd 修正系統時鐘；誤差 > 120 s 時 App 會補送。
- 成員攜帶、擁有者很少連線的節點：沒有 NTP 時時間停在 RTC／下限，不給成員 `time/set`（範圍決定，R41）。
- 電池座空著（VBAT 懸空）：可能辨識兩次都失敗 → `probe-failed`，App 顯示「時鐘電池可能沒裝」；時間仍可由 App 設系統時鐘，rebind 也失敗時存不進 RTC。
- 建在時鐘上的安全判斷（O-13、R41）；1PPS（#395，本單只讓 `kmod-pps-gpio` 跟著 build）。

## 2. Prior art（先前技術）

| 做法 | 內容 | 來源 |
|---|---|---|
| OpenWrt sysfixtime | S00 若有 `/dev/rtc0` 就 `hwclock -s`；關機 `hwclock -w`；用 `/etc` 最新 mtime 當下限並回寫 RTC。RTC 驅動是模組時 S00 還沒有 `rtc0`；論壇做法是之後再從 rc.local 補 | https://forum.openwrt.org/t/how-to-install-rtc-hardware-clock-pcf8563-i2c/43566 、 https://git.openwrt.org/fa08d900d4ec3bf0c2440b336a75f2b9bda29845 |
| Linux RTC class | 6.6：RTC 註冊時 hctosys（模組也一樣，`drivers/rtc/class.c:430-432`），結果在 `/sys/class/rtc/rtc0/hctosys`（`drivers/rtc/sysfs.c:106-125`）；SYSTOHC 只在 `ntp_synced()` 時（`kernel/time/ntp.c:629`）。i2c 裝置可由 sysfs `new_device` 建立 | https://access.redhat.com/solutions/6998990 、 https://www.kernel.org/doc/html/latest/i2c/instantiating-devices.html |
| busybox ntpd | 不設 `ADJ_MAXERROR`（`ntpd.c:1638,1731-1732`）→ 核心 1 s 內設回 `STA_UNSYNC`（47ee 實測）→ SYSTOHC 不會發生；有 hotplug `periodic`「Useful for updating battery-backed RTC」（`ntpd.c:2587-2591`）——**v3 不用**（第 2 輪：新信任邊界 B17、環境變數、鎖，見 §0） | 源碼（firmware build_dir busybox-1.36.1） |
| chrony `rtcsync`／`rtcfile` | 由 NTP 守護程式自己決定何時寫 RTC、追蹤 RTC 漂移；GPS／PPS refclock 同一套設定 | https://www.mail-archive.com/chrony-users@chrony.tuxfamily.org/msg01402.html 、 https://chrony-project.org/doc/4.5/chrony.conf.html |
| Linux rtc-ds1307 OSF 修正 | 上游 `a091e1ba3b68`：DS1337／1339／3231 在 OSF=1 時 read_time 回 `-EINVAL`、set_time 清 OSF；5.15 stable 有 backport，6.6 未確認 | https://lkml.iu.edu/2606.3/01650.html 、 https://patchew.org/linux/20260508032518.3696705-2-ronan.dalton@alliedtelesis.co.nz/mbox |
| systemd clock-epoch／timesyncd | 下限只往前；epoch 檔或上次存的時間 | https://www.freedesktop.org/software/systemd/man/255/systemd-timesyncd.service.html |
| Bluetooth Current Time Service（CTS，GATT 0x1805） | 手機當時間來源、裝置當用戶端；選用的 Reference Time Information 帶來源、精度、距上次更新多久。⚠️ 來源列舉值**未逐字核對** | https://www.bluetooth.com/specifications/specs/current-time-service-1-1/ |
| Raspberry Pi OS | `dtoverlay=i2c-rtc,ds3231`、移除 fake-hwclock | https://learn.adafruit.com/adding-a-real-time-clock-to-raspberry-pi/set-rtc-time-2 |

**專利**：沒有做正式的專利資料庫檢索。調查來源只有上表的郵件列表、論壇、官方文件與源碼，過程中**沒有遇到任何專利**。⚠️ 手機經 BLE 給裝置時間是專利密集的領域（穿戴裝置），本設計沒有照任何特定專利方法，只用公開的核心機制、上游補丁與既有 owner-op 協定；是否要做檢索與 FTO 判斷交給使用者與法律顧問（已標記在 #174）。

## 3. 現成平台對照

| 平台／標準 | 提供什麼 | 我們缺的它有沒有 | 來源 |
|---|---|---|---|
| Linux kernel RTC class＋i2c sysfs | 開機 hctosys、`hctosys` 結果、`new_device` 建裝置 | 有：開機設時間、得知來源、不靠 config.txt 建裝置 | https://www.kernel.org/doc/html/latest/i2c/instantiating-devices.html |
| busybox ntpd | 調系統時鐘；hotplug 事件 | 調時鐘：照今天用。寫 RTC：有掛鉤，但要自建 root 腳本、新信任邊界 → 不用，等 chrony | 源碼 `ntpd.c:2587-2591` |
| chrony（#90） | NTP＋GPS＋PPS＋`rtcsync`＋同步狀態查詢（`chronyc tracking`） | 有：NTP／GPS 寫 RTC、誠實的同步狀態。本單不換（#90 範圍） | chrony.conf 文件 |
| OpenWrt sysfixtime | 開機讀、關機寫、`/etc` 下限 | 部分：關機寫與 `/etc` 下限違反需求 §1-2 | git.openwrt.org 上述 commit |
| systemd timesyncd | 下限 | 已有等價：batman-faketime | freedesktop 文件 |
| Bluetooth CTS | 手機給裝置時間、來源欄位 | 結構相同，但沒有應用層授權（需 R44 擁有者簽章）、要另開 GATT 服務（繞過 B5 的 Noise 通道） | bluetooth.com |

**結論**：開機設時間**採用**核心 hctosys；建裝置**採用**核心 i2c `new_device`；RTC 失效判斷**採用上游** backport `a091e1ba3b68`；sysfixtime **照 OpenWrt 模型**改（需求 §1-2）；下限**沿用** batman-faketime；NTP **照今天**只調系統時鐘，NTP／GPS 寫 RTC **採用 chrony `rtcsync`**（#90，不自建）；手機給時間**照 CTS 的模型**（手機是來源、帶來源欄位），但**自建**成 owner-op 動詞，因為「擁有者簽章、走既有 B5 通道」CTS 不符。
**使用者決定**：2026-12-10 照結論（#174 comment 7570893121）；同日選 A，拿掉 NTP 寫 RTC（本文 §0）。

## 4. 設計

- **D1 建立 RTC（`batclock`）**：
  - 映像：`kmod-rtc-ds1307` 只加進 ekh-bcm2711 的 board diffconfig（`=y`，`--update-lock`；不動 `boards/common`，bcm2710 不變）。`kmod-pps-gpio` 同樣只進 ekh-bcm2711（只產出，不載入設定）。
  - 新 init `/etc/init.d/batclock`（batman-provision 套件），`START=11`，只有 `boot()`；rc.d 字母序 `S11batclock` 在 `S10boot`（kmodloader）之後、`S11batdata-mount` 之前。
  - `boot` 動作：已經有 `/sys/class/rtc/rtc0` → 寫 `other-rtc`，什麼都不做（單一 RTC 政策；HAT v2 的 RV-3028 走它自己的路）。否則用 `i2ctransfer` 讀 0x68 的 0x00–0x12、確認 0x13 NACK：
    - 位址 NACK → `absent`；
    - 讀取錯誤或內容不符 → 100 ms 後重試一次，仍錯 → `probe-failed`；
    - 符合 → `new_device ds3231 0x68`；1 s 內沒有 `rtc0` → `delete_device` 再試一次，仍失敗寫 `probe-failed` 並 `delete_device`；成功寫 `present`。
  - `rebind`（只由 helper 在鎖內呼叫）：只在 `RUNDIR/rtc`＝`probe-failed` 時動作：`delete_device`（若有）→ 同上辨識 → `new_device`；結果寫回 `RUNDIR/rtc`，exit 0＝`present`。其他狀態 → exit 2、不動。
  - 結果寫 `RUNDIR/rtc`（`/tmp/run/batman/rtc`，`rundir.sh` 的 root-only 目錄，tmp＋mv）。
  - 不用 overlay，所以 OTA 會帶到（47ee 實測 `new_device` 後 `registered as rtc0`、`setting system clock …`、`hctosys=1`）。
- **D2 核心補丁**：firmware 加 backport `a091e1ba3b68`（`target/linux/generic/backport-6.6/`，檔頭記上游 commit 與來源）。OSF=1 → read `-EINVAL` → hctosys 不設時間、`hctosys=0`。
- **D3 sysfixtime**：firmware 改 `package/base-files/files/etc/init.d/sysfixtime`（所有板子共用，Pi 3A+ 也受影響，見 §8）：
  - `stop()`、`boot()` 都不再 `hwclock_save`。
  - `boot()` 的往前推改用**映像 build 時間**，不再用 `/etc` 最新 mtime。理由：`/etc` mtime 是第二個只往前、沒人能往回撥的下限；build 時間不會被執行中的寫入推到未來。來源（`SOURCE_DATE_EPOCH` 寫進映像的固定檔，或 `/rom` 固定檔 mtime）在實作時選定並寫測試（§21）。
- **D4 時間來源 V8**：`/usr/sbin/batman-timesrc`（batman-provision），唯一寫 `RUNDIR/time` 的程式（tmp＋mv）。
  - 鎖 `RUNDIR/time.lock`：`timesrc boot` 自己拿（`flock -w 5`）；`timesrc set` **只接受 `--locked`**：呼叫者把已上鎖的 fd 放在 fd 3，timesrc 以 `flock -n 3` 驗證（同一個開啟描述 → 成功；沒有 fd 3 或不是同一把鎖 → exit 2、不寫）。
  - 新 init `batman-timesrc`，`START=13`，只有 `boot()`，`start()` 空（`/etc/init.d/batman-timesrc restart` 不會用開機判定蓋掉 `app`）。
  - `boot` 依判定表寫初值（列互斥且涵蓋全部）：

    | `RUNDIR/rtc` | `rtc0/hctosys` | `RUNDIR/faketime-restore` | → source | → rtc |
    |---|---|---|---|---|
    | `present` | 1 | `unchanged`、`nofloor`、缺檔 | `rtc` | `ok` |
    | `present` | 1 | `advanced` | `floor`（下限比 RTC 晚 > 1 h，R5） | `ok` |
    | `present` | 0 或讀不到 | 任一 | `floor` | `invalid` |
    | `probe-failed` | — | 任一 | `floor` | `probe-failed` |
    | `absent` | — | 任一 | `floor` | `none` |
    | `other-rtc` | 1 | 不是 `advanced` | `rtc` | `other` |
    | `other-rtc` | 1 | `advanced` | `floor` | `other` |
    | `other-rtc` | 0 或讀不到 | 任一 | `floor` | `other` |
    | 缺檔或內容不認得 | — | — | `unknown` | `unknown` |

  - `set app --locked --rtc <ok|failed|none|other|probe-failed>`：只由 helper 呼叫；記 uptime（`age_s` 用）。
  - 格式：一行 `source=<unknown|rtc|floor|app> rtc=<ok|invalid|probe-failed|none|other|failed|unknown> set_uptime=<n>`。
- **D5 `time/set`（新的不重開擁有者動詞）**：
  - 閘門表全部要加：provd `knownTypes`、`allowed[RoleOwner]`、`forward["time/set"]="time.set"`（`provd/session.go:60-104`）；helper `rVerbs`（`node/sl3.go:69-71`）、`dispatchR` 的 case 清單（`sl3.go:132-134`）、`ownerOpType`（`node.go:635`，比對在 `sl3verbs.go:140`、factory-head 閘門 `sl3.go:102`）、**`stateChanging`**（`node.go:231-233`，I-10）→ 試用、F5、factory-pending 拒絕。照 `reset_test.go:51-55` 加「`time.set` 在每張表」測試。App：`verb_text`／`error_text`（`owner.rs:777`）。BLE 與 HTTP 都可（不帶秘密）。
  - 請求：`{1: unix_ms uint, 31: owner-op}`。App 照今天的 `owner_op` 流程在送 `op/nonce` **之前**組 body、蓋 `unix_ms`（`owner.rs:1020-1033`，不改流程）。
  - helper 程序：
    1. 開 `RUNDIR/time.lock`，`LOCK_EX|LOCK_NB` 每 100 ms 重試、上限 5 s → 失敗回 `EBusy`（不寫、不記 log）。
    2. 驗 owner-op（`verifyOwnerOp`，`node.go:583-624`；改成回傳命中的 nonce 的發出時間＝`exp − 60 s`，`node.go:296`）。
    3. 套用時間＝`unix_ms`＋（現在單調時間 − nonce 發出單調時間）。誤差上限＝`op/nonce` 請求的單程上傳時間（BLE 約數百 ms）。範圍 [FLOOR, CEIL)（D9）→ 不符拒絕。
    4. 讀 old（系統時鐘）、算 delta；讀 V8。冪等：|delta| < 2 s **且** V8 `rtc=ok` → `applied=false`，放鎖結束。
    5. p6 `log/time.log` 追加「requested」（開檔 `O_NOFOLLOW|O_APPEND|O_CREAT, 0600`；超過 64 KiB 時保留後半，用 `O_EXCL|O_NOFOLLOW` tmp＋rename，照 `node/updwork.go:116,145`）。
    6. RTC：V8 `rtc=probe-failed` → `batclock rebind`；`rtc=other` → 不寫（HAT v2 走自己的路），結果 `other`；有 DS3231 `rtc0` → 開 `/dev/rtc0`、`RTC_SET_TIME`（`unix.IoctlSetRTCTime`），`EBUSY` 每 100 ms 重試 3 次 → 仍失敗 `failed`；沒有 `rtc0` → `none`。
    7. `settimeofday`。
    8. `batman-faketime save --force --strict`（子行程，乾淨環境 `cleanEnv`，`main.go:76`）。
    9. `batman-timesrc set app --locked --rtc <第 6 步結果>`（`ExtraFiles` 傳鎖 fd 為 fd 3）。
    10. p6 log 追加「result」；放鎖。
    - 子行程用 `provstore.ExecSplit`（`Opts` 加 `ExtraFiles`），逾時 10 s。
  - 回覆：`{1: applied bool, 2: 之前的 source, 3: delta_ms int, 4: rtc ok|failed|none|other, 5: floor_saved bool, 6: logged bool, 7: ntp_running bool}`。
  - RTC 寫入失敗不中止：系統時鐘照設，回覆與 V8 都是 `rtc=failed` → 下次 status 顯示 → App 依 D8 再送；冪等因 `rtc≠ok` 不成立，會真的再寫。
- **D6 status 時間欄位**：helper `status.get`（`node/status.go:310-344`）讀 `RUNDIR/time`，回新整數鍵 14（`219-protocol.cddl:291-317`，13、15 已用）＝`{1: source, 2: rtc, 3: node_unix_s, 4: age_s（上次 App 設定至今，uptime 算；沒有則省略）, 5: ntp_running bool}`。`ntp_running`：掃 `/proc/*/comm` 是否有 `ntpd`（status 路徑不跑子行程，`node/status.go:3`；只讀 procfs）。意思只是「ntpd 在跑，同步與否不知道」。provd 照今天轉送整數鍵（`provd/session.go:943-962`），**provd 不讀任何新檔**。source 值參照 CTS：`unknown`／`app`（＝manual）／`rtc`／`floor`。
- **D7（v2 的 NTP 掛鉤）：刪除。** 不加 `/etc/hotplug.d/ntp/*`，沒有 B17。ntpd、sysntpd 不改。
- **D8 App**：
  - 擁有者登入後讀 status 鍵 14。**自動送**條件＝手機時間可信 **且** 下列任一：
    - source ∈ {`unknown`, `floor`}；
    - rtc ∈ {`invalid`, `failed`, `probe-failed`}；
    - |手機 − 節點| > 120 s（漂移實測約 1.3 ppm，每年約 41 s，留餘裕）。
  - 手機時間可信：Android `Settings.Global.AUTO_TIME`＝1；iOS 沒有公開 API（⚠️ 未確認）→ 自動送前在畫面顯示「將以手機時間 hh:mm:ss 校正」並可取消（5 s）。不可信 → 只提示、不自動送。
  - `ntp_running`＝true 時，節點頁顯示「節點也在跑 NTP（未驗證）；若連得上，時間會跟隨 NTP」，送出後回覆 7 為 true 時同一句再顯示一次。R113「警告、不阻擋」。
  - 手動「校正時間」永遠可按。|Δ| > 1 天時另外提示「時間大幅變動：OTS／TAK 憑證可能要重新產生」（§12）。
  - `TIME_SET` 加進 `owner.rs:968-970` 的 sent-list（斷線＝結果未知）。自動送用 `flow_busy`（`owner.rs:1020-1023`），使用者同時按別的動作 → 提示忙碌。
  - 舊節點：status 沒有鍵 14 → 不自動送、顯示「節點不支援」；`time/set` 回 unknown type → 同上。
- **D9 共用常數與 faketime 修正**：
  - `/usr/share/batman/time-bounds`（`FLOOR=1735689600` 2025-01-01、`CEIL=4102444800` 2100-01-01），faketime 與 helper 都讀這一份；helper 讀不到就用編譯時的同值並在 log 記一行。
  - `batman-faketime`：**拿掉 `FAKETIME_FLOOR`／`FAKETIME_CEIL`／`FAKETIME_INTERVAL` 環境覆寫**（今天 `batman-faketime:16-18`），上下界只讀常數檔，INTERVAL 寫死 1800；測試改用真實常數設時鐘。
  - `save`：`flock -w 5 /opt/batdata/.faketime.lock` 包住「讀時鐘 → rename」，拿不到鎖 → 略過（`--strict` 時回非 0）；開頭清 `"$FILE".tmp.*`；`--strict` 時任何略過都回非 0。
  - `restore`：
    - `rtc0/hctosys`＝1（RTC 有效）時，只有「下限 − 時鐘 > 3600 s」才往前推；否則維持 RTC 的值（解 A#3：系統時鐘跑快不會一點一點蓋過 RTC）。
    - 結果寫 `RUNDIR/faketime-restore`：`advanced <from> <to>`／`unchanged`／`nofloor`。p6 沒掛上、沒有下限檔、存的值壞掉 → `nofloor`；`date -s` 失敗 → `unchanged`。
  - 鎖的順序固定：`time.lock` → `.faketime.lock`；faketime 從不拿 `time.lock`，所以不會互鎖。

## 5. 擁有權

| 資源 | 唯一擁有者（可寫） | 唯讀者 |
|---|---|---|
| DS3231 時間＋OSF | 核心 RTC 驅動；執行期呼叫它寫入的**只有** helper `time.set`（持 `time.lock`）；另有 bench 工具與 root 手動（S-root，持有者可做） | hctosys、helper、bench `rtcprobe.py` |
| RTC 裝置存在（`rtc0`） | `batclock`（S11 `boot`；`rebind` 只由 helper 在鎖內呼叫） | timesrc、helper |
| 系統時鐘 | 核心；呼叫寫入依開機順序：S00 sysfixtime（build 時間）、S11 hctosys、S12 faketime（下限）；之後 ntpd（照今天）、helper `time.set` | 所有程式 |
| faketime 下限 | `batman-faketime`（持 `.faketime.lock`）；`--force` 只由 `time.set` 呼叫 | `restore` |
| V8 `RUNDIR/time` | `batman-timesrc`（`boot` 自己持鎖；`set` 只在呼叫者持鎖時） | helper `status.get` |
| `RUNDIR/time.lock` | 持有者只有 S13 `timesrc boot` 與 helper `time.set`（helper 在 S89 才啟動，`batman-provhelper.init:4`） | — |
| `RUNDIR/rtc` | batclock | timesrc、helper |
| `RUNDIR/faketime-restore` | faketime `restore` | timesrc |
| p6 `log/time.log` | helper | 人（bundle）、測試 |
| 常數 `time-bounds` | 映像（唯讀 squashfs） | faketime、helper |
| sysfixtime | firmware（base-files 補丁） | — |

ntpd 寫系統時鐘不在 `time.lock` 內：ntpd 在 helper 寫入前後隨時可能 step。後果只是「V8 說 `app`、時鐘被 NTP 改了」，這正是 NTP ＞ App 的預期；`ntp_running` 讓 App 照實說「可能跟隨 NTP」。

## 6. 契約

| 介面 | 寫入者 → 讀取者 | 何時有效、格式 | 缺／舊／壞時 | 誰能寫（信任邊界） | 讀者的測試 |
|---|---|---|---|---|---|
| `/dev/rtc0` 時間 | 驅動 → hctosys、helper | OSF=0；backport 後 OSF=1 讀回 `-EINVAL` | 沒有 `rtc0` → 下限；`-EINVAL` → 下限，fail-closed | root（B7／B15） | T1、T2 |
| `RUNDIR/rtc` | batclock → timesrc、helper | 每次開機 S11；rebind 後更新；`present|probe-failed|absent|other-rtc` | 缺或不認得 → V8 `unknown` | root（RUNDIR root-only） | T4、T18 |
| `RUNDIR/faketime-restore` | faketime → timesrc | S12；`advanced <from> <to>|unchanged|nofloor` | 缺 → 視同 `unchanged`（判定表） | root | T19 |
| `RUNDIR/time`（V8） | timesrc → helper `status.get` | S13 起；一行三欄 | 缺或壞 → status source=`unknown` → App 自動送（最多多設一次時間） | root | T13 |
| `RUNDIR/time.lock` | helper／timesrc boot | flock，不存內容 | 取不到 5 s → helper `EBusy`、timesrc boot 略過寫入（V8 缺 → `unknown`） | root | T5、T25 |
| timesrc `set --locked` fd 3 | helper → timesrc | fd 3＝已上鎖的 `time.lock` | 沒有或不是同一把 → exit 2、不寫；helper 回覆照填，V8 不變並記 log | root | T25 |
| status 鍵 14 | helper → provd → App | 每次 status；`{1..5}` | 舊節點沒有 → App 不自動送 | helper（B6、B5） | T9、T13 |
| `time/set` 請求 | App → provd → helper | owner-op 有效、nonce 60 s | ESchema／簽章錯／nonce 過期 → 拒絕 | 已驗證擁有者（B5、B6） | T5、T6、T16 |
| `time/set` 回覆 | helper → provd → App | `{1..7}` | 缺（斷線）→ App「結果未知」，下次讀 status | helper | T9 |
| faketime `save --force --strict` | helper → faketime | 值在 [FLOOR, CEIL) | 略過（含拿不到鎖）→ 非 0 → `floor_saved=false` | root，乾淨環境 | T5 |
| faketime 環境變數 | （刪除） | — | 設了也不讀 | — | T20 |
| p6 `log/time.log` | helper → bundle | 每行：uptime、signer hash、stated、old、new、result | p6 沒掛上或是 symlink → `logged=false`（fail-open，§18） | root | T5、T15、T21 |

**改到既有介面的讀者**：status-resp 多鍵 14（`219-protocol.cddl` 的 `* uint => any ; unknown keys ignored`；既有 App 版本的解碼仍要 T9 確認）；faketime 新增 `--strict`、restore 結果檔、`restore` 在 RTC 有效時的 1 h 門檻、拿掉環境覆寫（既有呼叫者：`init.d/batman-faketime` 的 boot `restore`、`run`、K09 `save`——都不設這些變數，行為不變；`grep FAKETIME_ feed deploy tools` 在實作時確認沒有其他使用者）；sysfixtime 行為改變（讀者：無程式讀它的結果）。

## 7. 指令 × 欄位

| 指令／事件 | RTC | OSF | 系統時鐘 | 下限 | V8 | 秘密？ | 網路來的？ | 可還原？ |
|---|---|---|---|---|---|---|---|---|
| S00 sysfixtime | — | — | build 時間（若較晚） | — | — | 否 | 否 | — |
| S11 batclock＋hctosys | — | — | RTC（OSF=0） | — | — | 否 | 否 | — |
| S12 faketime restore | — | — | 下限（RTC 無效時若較晚；RTC 有效時晚 > 1 h 才推） | — | — | 否 | 否 | — |
| S13 timesrc boot | — | — | — | — | 寫 | 否 | 否 | 每次開機 |
| K90 sysfixtime | **不再寫** | — | — | — | — | 否 | 否 | — |
| NTP step／slew（照今天） | **不寫** | — | ntpd 寫 | `run` 迴圈每 1800 s 只往前（照今天） | 不變 | 否 | 是（未驗證，B11／B12） | App |Δ|>120 s 自動送 |
| `time/set` | 寫 | 清 | 寫 | `--force` | `app`＋rtc 結果 | 否 | 是（App，已驗證擁有者） | 擁有者再送；NTP |
| bench `rtcprobe.py set` | 寫 | 清 | — | — | — | 否 | 否 | 是 |

## 8. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 第一次開機（新卡、首次認領） | 時鐘＝`/etc` mtime → 下限 | 有效 RTC → S11 正確（`nofloor` → source `rtc`）；認領後若需要 App 自動送 | T1、T9、T19 |
| 一般開機（啟動） | 同上 | S11 由 RTC 設時間 | T1 |
| 正常關機（停止） | K90 寫 RTC | 不寫 | T3 |
| 重開（reboot） | 同上 | 同上 | T3 |
| OTA 升級（已部署節點，舊卡） | — | rootfs 帶 batclock、kmod、補丁 → 開機就有 `rtc0`（不需 config.txt，`docs/boards-and-builds.md:135`） | T22 |
| OTA 回滾／降版到舊映像 | — | 舊映像沒有 kmod、沒有 batclock → 沒有 `rtc0` → R1；舊 K90 因 `[ -e /dev/rtc0 ]` 不成立不寫 RTC（`sysfixtime:33`）；RTC 不受影響；舊 faketime 讀環境覆寫（沒人設，無差別）。`time/set` 消失 → App 顯示不支援。不碰 R，沒有 schema 問題 | T14 |
| sysupgrade stage 1／2 | — | 不涉及（RTC、下限在硬體與 p6） | 不適用：stage 不讀寫時間 |
| autocommit 提交／退回 | 用 uptime（`batman-autocommit:68,440`） | 試用中 `time/set` 被拒（stateChanging）；NTP 在試用中跳 → 照今天（§12） | T6 |
| 當機／當機迴圈 | — | 開機只讀；`time.set` 中途見 §13 | T7 |
| 斷電 | RTC 靠電池 | 同；OSF=1 不採用 | H3（已做）、T2 |
| 依賴重啟：helper／provd respawn | — | V8 在 RUNDIR，不受影響；`time.lock` 由核心在行程結束時釋放；回覆遺失 → L3 | T13 |
| 依賴重啟：ntpd 重啟／停掉 | — | 不影響本設計任何保存值；`ntp_running` 跟著變 | T23 |
| 元件活著但不服務 | — | **helper 不服務（S-helper-idle）**：status 沒有鍵 14、`time/set` 送不出，RTC 開機還原照常；**ntpd 活著但連不到伺服器**：`ntp_running=true`、時鐘不變 → |Δ| > 120 s 時 App 照規則送（提示「可能跟隨 NTP」）；**faketime `run` 持鎖卡住**：helper `save` 5 s 拿不到 → `floor_saved=false`；**I2C 被佔住**：batclock 辨識失敗 → `probe-failed`，回下限；608B 見 §12 | T23 |
| 靜默（EMCON） | — | `time/set` 不發射無線電 → 允許 | T6 |
| 平台 | Pi 4 ekh-bcm2711、Pi 3A+ ekh-bcm2710 | Pi 4：全部。**Pi 3A+**：kmod 不進；sysfixtime 補丁在 base-files 共用 → S00 往前推改用 build 時間、K90 不寫（本來就沒有 `rtc0`，不寫）；其餘不變。CM4／HAT v2（RV-3028）有自己的 `rtc0` → batclock 寫 `other-rtc`、helper 不寫 RTC | T4（Pi 4 晶片節點與 Pi 3A+ 各一次）、T18 |

## 9. 節點狀態圖對照

依 `v20/state-layout/lifecycle-states.md`（現行唯一一份）§2、§4。

| 狀態 | RTC 開機還原（D1–D4） | `time/set`（D5） | 擁有者看到／能做 |
|---|---|---|---|
| F1 未認領 | 照常 | 拒絕：沒有擁有者（`sl3verbs.go:143-145`） | 認領完成後 App 依 D8 自動送 |
| F3 已認領 | 照常 | 接受 | 自動或手動校正 |
| F3-li 上鎖未完成 | 照常 | 接受（verdict valid） | 同 F3 |
| F4 網路成員 | 照常 | 擁有者接受；成員拒絕（`session.go:86`） | 成員看得到來源，不能改 |
| F5 無效（凍結） | 照常 | 拒絕：stateChanging → EState（`node.go:247-253`） | 現有 F5 畫面；時間仍顯示來源 |
| F6 恢復原廠中 | 照常；恢復原廠**留**下限與 RTC，**清** `log/time.log`（`reset.go:148-160` `cleanP6` 清整個 `log/`）。理由：時間不是前任的秘密，留著比 2025 準；紀錄屬於前任 | 拒絕：factory-pending → EState | 新擁有者認領後若差距 > 120 s，App 自動修正 |
| F9 暫停（#13） | 尚未存在，不適用 | — | — |
| 試用槽（OTA trial，S-slot） | 照常 | 拒絕：EBusy（`node.go:244-246`）；I-4 | 提交後下次連線自動 |
| S-p6 | 下限讀不到／存不了（`nofloor`） | 接受；`floor_saved=false`、`logged=false` | App 顯示「節點資料分割區異常，時間只到下次開機（RTC 有效時除外）」 |
| S-helper-idle | 照常 | 送不出 | App 顯示 helper 不服務（現有） |
| S-bypass | 照常 | 拒絕（不讀 R） | 現有畫面 |
| S-root | 照常；root 可 `hwclock -w`／`date -s`（持有者可做，S3） | — | — |

## 10. 功能 × 功能

| 功能 A | 功能 B | 互動與規則 |
|---|---|---|
| NTP | `time/set` | 不擋（R113）；NTP 會在之後改回系統時鐘（NTP ＞ App），RTC 留 App 的值；`ntp_running` 提示 |
| NTP | RTC | **不寫**（擁有者決定 2026-12-10；#90 chrony `rtcsync`） |
| NTP | 下限 | 照今天：`run` 迴圈把系統時鐘只往前存；只有 `time/set` 能往回 |
| GPS（#90，未來） | 本設計 | 與 NTP 同角色：只寫系統時鐘；寫 RTC 由 chrony `rtcsync` |
| faketime 下限 | RTC | RTC 有效：下限晚 > 1 h 才往前推（source `floor`）；RTC 無效：下限較晚就推；都不回寫 RTC |
| `time/set` | owner-op nonce | Go 單調讀數，settimeofday 不影響到期（`main.go:213`、`node.go:279,296`，T10） |
| `time/set` | 試用／F5／恢復原廠 | 拒絕（§9） |
| `time/set` | maint（維護模式） | 互不影響；不寫 R |
| 時鐘跳動 | §12 的讀者 | 見 §12 |
| RTC | 608B（I2C-1） | 0x68／0x60；H4 1000 輪零錯誤；batclock 的辨識只讀 0x68；匯流排卡住見 §12 |
| 1PPS（#395） | 本設計 | 只讓 `kmod-pps-gpio` 進同一次 build |

## 11. 機制狀態機與閉環檢查

圖 `174-rtc-states.svg`（v3）。**保存的值**：V1 RTC 時間、V2 OSF、V3 下限（p6）、V5 `rtc0`／`RUNDIR/rtc`、V6 系統時鐘、V8 `RUNDIR/time`（source＋rtc）。V4（`/etc` mtime）不再是輸入（D3）；V7（kernel NTP 狀態）不當判斷依據（實測 1 s 內回 UNSYNC）。
**狀態定義**：電源 × RTC 紀錄（V1＋V2）× V8（source＋rtc）。**初始狀態**＝未上電的 OFF-K／OFF-L／OFF-N。**NTP 不改任何狀態維度**（只改 V6 的值），所以在圖上是每個 R 的自環註記，不是轉移。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| OFF-K／OFF-L／OFF-N | [上電] / 開機 | BOOT |
| OFF-K | [電池沒電／被拔] / 硬體設 OSF | OFF-L |
| BOOT | [batclock: absent／probe-failed] / S00 build 時間、S12 下限 | R1 |
| BOOT | [present, OSF=1] / hctosys 不設（`hctosys=0`）、S12 下限 | R2 |
| BOOT | [present, OSF=0, 下限 ≤ RTC＋1 h] / hctosys 設 | R3 |
| BOOT | [present, OSF=0, 下限 > RTC＋1 h] / hctosys 後 S12 往前推 | R5 |
| BOOT | [other-rtc] / 照該 RTC 的 hctosys 落 R3／R5／R2 之一，rtc=`other` | R3／R5／R2 |
| R1 | [`time/set` 接受，rebind 成功且寫 RTC ok] / 寫 RTC → 時鐘 → 下限 `--force` | R4 |
| R1 | [`time/set` 接受，沒有 RTC 或寫失敗] / 時鐘 → 下限 `--force` | R6 |
| R2／R3／R5 | [`time/set` 接受，RTC 寫入 ok] / 寫 RTC → 時鐘 → 下限 `--force` | R4 |
| R2／R3／R5 | [`time/set` 接受，RTC 寫入失敗] / 時鐘 → 下限 `--force`，rtc=`failed` | R6 |
| R6 | [`time/set` 接受，RTC 寫入 ok] | R4 |
| R4 | [`time/set` |Δ|<2 s 且 rtc ok] / 冪等，不寫 | R4 |
| 任一 R | [NTP step／slew] / 只改系統時鐘 | 同一個 R（自環） |
| 任一 R | [斷電／當機／正常關機] / 不寫 RTC | OFF-K／OFF-L／OFF-N（依 OSF 與有無 RTC） |

**迴圈（每一個都問靠什麼停）**：

| 迴圈 | 靠什麼停 | 上限 |
|---|---|---|
| C1 BOOT→R2→OFF-L→BOOT（RTC 失效、沒有外部時間） | App 自動送（rtc=invalid）→ 寫 RTC 清 OSF；或換電池 | 下次擁有者連線；無害 |
| C2 BOOT→R5→OFF-K→BOOT（下限比 RTC 晚 > 1 h） | App 自動送（source=floor）→ `--force` 把下限設成正確時間 | 同上 |
| C3 下限被推到未來 → 正確時間每次開機被蓋 | `time/set` 的 `--force`（只有它能往回） | 一趟 |
| C6 `/etc` mtime 在未來 → S00 推回未來 | D3：S00 不再用 `/etc` mtime | 不存在了 |
| C7 faketime 週期 save 與 `--force` 競爭 | `.faketime.lock`，上限 5 s | 一趟 |
| C8 R1／R6 節點每次登入都自動送 | 每次登入一次；V8 變 `app` 後只有 |Δ|>120 s 才再送；p6 log 上限 64 KiB | 每次登入一次；無害 |
| C9 假 NTP（B11／B12，含 DHCP 給的伺服器）改系統時鐘 → 擁有者登入 App 自動送（|Δ|>120 s）→ 假 NTP 下一次 step 又改回 | 擁有者登入次數（人）；假 NTP 碰不到 RTC，離開它或重開後 RTC 仍是 App 的值；根治要有驗證的 NTP（#90 chrony／NTS） | 每次登入一個來回；假 NTP 可達期間不會結束 → 殘餘風險（R41，§18） |
| C10 系統時鐘跑快 → 下限一點一點超過 RTC（v2 審查 A#3） | D9：RTC 有效時 1 h 門檻；下限 ≤ RTC＋1 h 時 RTC 贏，`run` 迴圈只往前所以差距不會因 RTC 而變大 | 要累積 1 h 才觸發（Pi 石英以 ±50 ppm 估算約 830 天連續開機） |

**死角**：R2（等 App）；OFF-L（換電池）；R1 `probe-failed` 且 rebind 也失敗（電池座空著）→ 擁有者看到「時鐘電池可能沒裝」，人處理。**成對條件**：BOOT 的條件以 batclock 結果 × `hctosys` × restore 結果劃分，判定表互斥且涵蓋全部（不認得 → `unknown`）。
**這一趟（v3）新找到並處理的**：C10；C9 的上限照實寫（v2 寫錯）；R6 的出口（rtc=failed 讓冪等不成立、App 會再送）。

## 12. 依賴元件在每個狀態做什麼

| 狀態／事件 | 依賴元件 | 這段期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| R1、R2、R5、R6（source floor／unknown，或 rtc 不 ok） | App（D8） | 手機時間可信時自動送 `time/set` | 「已用手機時間校正」或原因 | 接受 → R4（或 R6） | T9 |
| R2 | helper status | rtc=`invalid` | 「時鐘電池可能沒電」 | 換電池＋送時間 | T13 |
| R1（probe-failed） | helper status、`time.set` | rtc=`probe-failed`；`time.set` 先 rebind | 「時鐘電池可能沒裝」 | rebind 成功／人處理 | T18 |
| R6（rtc failed） | App | 下次登入依 rtc=`failed` 再送 | 「時鐘寫入失敗，已重試」 | 寫入成功 → R4 | T5 |
| 任一 R，ntpd 在跑 | App | `ntp_running` → 提示「可能跟隨 NTP（未驗證）」 | 該提示；|Δ| > 120 s 時照樣自動送 | ntpd 停 | T9、T23 |
| 開機 S11–S12 | batdata-mount 開機紀錄（`95-batman-storage:376,706`） | S11 之後用 RTC 時間；R1／R2 用 build 時間 | 紀錄時間偏舊但合理 | S12 | T2 |
| 時鐘往前／往回跳（`time/set`、NTP step、S12） | OTS／TAK 憑證簽發（`batman-ots-firstload`，START=95）與 OTS gateway（`289-eud-gateway.md:463`） | 跳動前簽的憑證效期以舊時鐘為準；往回跳 → notBefore 在未來；往前跳 → 可能已過期 | |Δ|>1 天時 App 提示「OTS／TAK 憑證可能要重新產生」（D8） | 擁有者照既有流程重簽；本單不自動重簽 | T17 |
| 時鐘跳動 | autocommit 新鮮度 `-mmin -1`（`batman-autocommit:605`）、dry-run 鎖 `-mmin +1`（`:266`） | 試用中 `time/set` 被拒；NTP 在試用中跳（今天就會）→ 一輪判 stale 或鎖不被接手 | 試用可能多等一輪 | 下一輪／期限 | 既有行為；清單：改用 uptime |
| 時鐘跳動 | halow-status guardian `-mmin -2`（`halow-status:123`） | 往前跳 → 一次 WARN | 一次警告 | 下一次寫入 | 清單 |
| 時鐘往回跳 | OTS reconcile 暫停 TTL（`deploy/ots/reconcile-resources.sh:30`） | 暫停在跳動幅度內不失效 | OTS 資源修正暫停過久 | 人或下一次暫停 | 清單：改用 uptime；T17 一併觀察 |
| 時鐘跳動 | batpower（`batpower:74-109`） | 經過時間錯一次（目前沒焊 INA226） | — | — | 交 #239 |
| I2C-1 被 DS3231 拉住 SDA（主機在交易中途重開或斷電；⚠️ 推論，DS3231 datasheet 的重新同步做法未逐字核對） | 608B 身分讀取（S11，晶片節點）、batclock | 608B 讀不到 → `f5 identity-lost`；joinwatch 重開一次不一定放開 SDA；batclock → `probe-failed` | F5 畫面 | 斷電（含電池側）或 SCL 脈衝重新同步 | **T24**（bench：47ee 迴圈 `hwclock -r` 時硬重開 ×N，記開機後 0x60／0x68 是否可讀）；能重現才決定是否在 batclock 辨識前送 9 個 SCL 脈衝。執行期碰 DS3231 的只剩開機 hctosys 與 `time.set`（v2 的每 11 min `hwclock -w` 已拿掉） |
| 任一 | meshled（年份 ≥ 2020）、joinwatch、halow-status `:6`、日誌 | 不受影響（下限 ≥ 2025；uptime） | — | — | 既有 |

## 13. 中斷表

**`time.set`（helper；鎖＋最多 6 次寫入）**。中斷＝斷電、helper 收到 TERM／INT／HUP、provd 斷開導致 PIPE（helper 寫回覆時）、子行程 10 s 逾時、第二個請求（ops 一次一個，`helper.go:212-214`；再加 `time.lock`）：

| 做完哪一步 | 留下什麼 | 下一次 |
|---|---|---|
| 拿到 `time.lock` | 鎖（行程結束時核心自動釋放） | — |
| p6 log「requested」 | 一行 requested、沒有 result | App 讀 status 再判斷；讀 log 的人把沒有 result 的 requested 當成「結果未知」 |
| `batclock rebind`（只在 probe-failed） | `rtc0` 可能已建立、hctosys 可能已把時鐘撥到 RTC 值（`class.c:430-432`）；`RUNDIR/rtc` 已更新或仍舊 | old／delta 已在 rebind 前讀好；不重開 → V8 仍 `probe-failed` → App 再送 → rebind 看到 `rtc0` 已在：`RUNDIR/rtc` 若已是 `present` 就直接寫 RTC |
| 寫 RTC | RTC 新、OSF=0；其他舊 | 開機 S11 用新 RTC → R3 ✅；不重開 → V8 舊 → App 再送（rtc 非 ok 或 |Δ|>120 s 時）或冪等 |
| settimeofday | RTC、時鐘新 | ✅ |
| faketime `--force`（鎖、tmp＋sync＋mv；開頭清舊 tmp） | 下限新；中斷時可能留一個 tmp（下一次 save 清） | ✅ |
| timesrc set（tmp＋mv） | V8 新 | ✅ |
| p6 log「result」 | 完整 | — |

- 子行程（faketime、timesrc、batclock rebind）由 `provstore.ExecSplit` 以 Setpgid 啟動、逾時整組殺掉（`provstore/exec.go:19-50`），環境只有 `cleanEnv`；不留掛載。鎖 fd 經 `ExtraFiles` 傳給 timesrc：timesrc 被殺不會放掉 helper 的鎖（同一個開啟描述，helper 仍持有），helper 結束時才放。順序理由：先寫 RTC，任何中斷都落在「下次開機用新時間」。
- **batclock（S11）**：`new_device` 後斷電 → 下次開機重來（sysfs 裝置在 RAM）；中途被 TERM → `rtc0` 可能已建立但結果檔沒寫 → S13 看到缺檔 → `unknown` → App 送（無害）。
- **timesrc boot（S13）**：拿不到鎖或中途被殺 → V8 缺或舊的 tmp → `unknown`；tmp 在 tmpfs，下次開機消失。
- **開機 S00–S13**：只讀 RTC、只設系統時鐘；結果檔在 RUNDIR（tmpfs）；不留東西。
- **關機**：K90 不寫 RTC；K09 faketime save（持鎖、原子）。

## 14. 跨元件對話（階梯圖）

圖檔：`174-rtc-ladders.mmd`（L1–L8）。線：App ─B5─ provd ─B6─ helper(root)；節點內 kernel／DS3231、batclock、faketime、timesrc；ntpd 只對 kernel。

**各線的限制（來源）**：
- App：`owner_op` 先組 body 再 `op/nonce`、簽章、送出（`app/rust/bridge/src/api/owner.rs:1020-1033`，不改）；斷線＝結果未知（`owner.rs:968-970`，加 TIME_SET）；一次一個 owner-op（`flow_busy`）。
- provd：RoleOwner（`session.go:76-88,660-661`）；BLE 握手 20/min（`server.go:37`）、HTTP 10/min（`http.go:32`）；status 1 次／秒（`session.go:935-942`）；ops 一次一個（`helper.go:212-214`）；訊息 8192 B（`frame.go:15`）；等 helper 330 s（`server.go:24`）。
- helper：`ownerOpType` 比對（`sl3verbs.go:140-141`）；Claimed／Member（`:143-145`）；nonce 60 s、每 h 4 個（`node.go:288-298`）；stateChanging（`node.go:231-253`）；socket 5 連線/s、最多 4 條（`sock/sock.go:27-31`）；status 全域 2/s（`status.go:31`）；整個動詞在 `n.mu` 下（`node.go:220-223`）→ `time.lock` 上限 5 s、子行程 10 s 讓最壞情況有界（約 5＋3×10＋0.3 s）。
- timesrc／faketime：鎖上限各 5 s；faketime 不拿 `time.lock`。
- kernel：`/dev/rtc0` 獨佔開啟（`drivers/rtc/dev.c:28-29`）；`STA_UNSYNC` 在 busybox ntpd 下 1 s 內回來（47ee 實測 2026-12-10）。

**畫了哪些情況**：L1 正常；L2 **拒絕**（非擁有者、試用／F5／恢復中、範圍外、鎖忙）；L3 **沒有回覆**（斷線、provd 重啟、逾時）；L4 helper **中途重開**／斷電；L5 **惡意**擁有者；L6 開機（節點內同一個信任區，不跨信任邊界）；L7 NTP 在場（ntpd 只對 kernel，不和我們的元件對話；與 App 互相改回）；L8 helper 與 timesrc／faketime 的鎖（節點內同一個信任區：都是 root；timesrc 被叫錯、faketime 鎖忙、`/dev/rtc0` 被佔）。

**跨信任邊界的箭頭**：App→provd **B5**；provd→helper **B6**；NTP 伺服器→ntpd **B11／B12**（只到 kernel）；helper→DS3231 **B7**；本機其他程式→`/dev/rtc0`、RUNDIR、helper socket **B15**。**沒有新增邊界**（v2 的 B17 拿掉）。
**惡意的一方**：L5（擁有者送極端時間：只擋範圍，記 p6 log，下次真擁有者登入自動修正）；被攻破的 provd 偽造 `time.set` → helper 驗 owner-op（R44），偽造不了；provd 謊報 status → 只影響 App 送不送（可用性），App 簽的 `time/set` 綁 nonce，不能轉用；L7 假 NTP／被攻破的 ntpd → 只能改系統時鐘（今天就能），碰不到 RTC、V8、下限往回（`run` 只往前）。

**對話結束時各方以為 vs 實際**：
- L1：App 以為節點時間＝手機（誤差 ≤ 上傳單程）；實際相同（V8=app、RTC 寫入、下限已存）。
- L2：拒絕（含鎖忙 EBusy）→ App 以為沒套用；實際沒寫任何東西、也沒有 log 行。
- L3：App 先「未知」，再讀到 `app`；實際已套用。
- L4：App 以為未知；實際 RTC 已新，重開後 source=rtc、|Δ| 小 → App 不送，一致。
- L5：雙方都以為 2099；實際 2099（惡意）；下次真擁有者登入修正。
- L7：App 以為「已校正、可能被 NTP 改回」；實際：NTP 可達就被改回系統時鐘，RTC 留 App 值——與提示一致。
- L8：helper 以為的就是回覆寫的（`rtc`、`floor_saved`、`logged`），與實際相同。唯一不一致：timesrc 驗不到鎖（只會是 helper 自己的程式錯）→ V8 沒更新，直到下一次 `time/set`；helper 把 exit code 寫進 p6 log，T25 在實作階段抓這個錯。

## 15. 假設與證據

| # | 假設 | 證據 | 狀態 |
|---|---|---|---|
| A1 | 驅動 S10 載入 | `package/kernel/linux/modules/rtc.mk:18`；`etc/init.d/boot:4,44` | 讀源碼 ✅ |
| A2 | 註冊時 hctosys、`hctosys` sysfs | `drivers/rtc/class.c:430-432,59-90`；`sysfs.c:106-125`；47ee 實測 | ✅ 實測 |
| A3 | 6.6 驅動不看 DS3231 OSF | `rtc-ds1307.c:250-290,371-390,1823-1825` | 讀源碼 ✅（兩輪審查者都核對） |
| A4 | busybox ntpd 下 STA_UNSYNC 1 s 內回來、SYSTOHC 不會寫 RTC | `ntpd.c:1638,1731-1732`；`ntp.c:459-462,629`；47ee 實測 | ✅ 實測 |
| A5 | （v2：hotplug 環境）不再需要 | — | — |
| A6 | settimeofday 不影響 nonce | `cmd/batman-provhelper/main.go:213`；`node.go:279,298` | 讀源碼；T10 |
| A7 | 沒焊 RTC 的板子：batclock 辨識 NACK → `absent`、不拖慢開機 | 辨識只讀 0x68 | **未驗證**：T4（晶片節點） |
| A8 | `settings/set` 會重開，不能用 | `node/sl3verbs.go:4-6`；`cmd/batman-provhelper/sl3.go:358-361` | ✅ |
| A9 | 漂移 ±2 ppm 以內 | 47ee −1.15～−1.3 ppm | 量測中（run3 24 h，12-11 結束） |
| A10 | Batman 只有 faketime 設時鐘 | grep `feed/`、`deploy/` | ✅ |
| A11 | OTA 不帶 config.txt | `docs/boards-and-builds.md:135` | ✅ |
| A12 | sysfs `new_device` 可建 DS3231 | 47ee 實測 | ✅ 實測 |
| A13 | 既有 App 忽略 status 未知整數鍵 | `219-protocol.cddl` `unknown keys ignored` | 規格 ✅；**T9 實測** |
| A14 | 容器拿不到 `/dev/rtc0`、`CAP_SYS_TIME` | `deploy/ots/profile.yaml:19,24,26`（uid 1000、`devices: []`、非 privileged）；docker 預設能力集沒有 `SYS_TIME` | 源碼 ✅；T15 實機 `docker inspect` |
| A15 | 電池快沒電（2.6 V）時晶片開機後正常回應 | `h3-cut10min.txt`、15:54Z | ✅ 實測 |
| A16 | 子行程拿到 helper 的乾淨環境 | `main.go:76,87`；`exec.go:26,87` | 讀源碼 ✅ |
| A17 | 同一個開啟描述再 `flock` 會成功（fd 3 驗證可行） | flock(2)：鎖屬於 open file description | 文件；**T25 實測**（busybox `flock -n 3`） |
| A18 | busybox i2ctransfer 讀取不受驅動綁定影響 | `drivers/i2c/i2c-dev.c:180-188,401-407`（只有 `I2C_SLAVE` 檢查） | 讀源碼（審查 A）；T18 |

## 16. DFD

- 觸及的信任邊界：**B5**、**B6**、**B7**、**B11／B12**（只是說明：NTP 行為不變）、**B15**。**沒有新邊界。**
- 流程：新增 **F16「擁有者把手機時間給節點」**；**F12**（成員看 status：多了時間來源，可讀不可寫）；**F14**（更新／降版：本設計不碰 R，降版只讓 `time/set` 消失）。
- 新元素：`batclock`、`batman-timesrc`、V8 與兩個結果檔、`time.lock`（RUNDIR）、helper `time.set`、p6 `log/time.log`、`time-bounds`。

## 17. STRIDE

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 `time/set`（F16） | 冒充擁有者 → owner-op＋nonce（R44）；被盜擁有者手機被接受（殘餘 §10-8） | 改時間值 → 簽章涵蓋 body（`proto.go:85,95`） | p6 log 記 signer、stated、old、new、result（R119）；fail-open 見 §18 | 時間不是秘密 | 每 h 4 個 nonce；provd 速率限制；helper 最壞約 35 s（§14） | 成員／匿名 → `allowed` 只給 RoleOwner；helper 再驗（`ownerOpType`）；stateChanging |
| B5 status 鍵 14（F12） | — | 被攻破的 provd 謊報 → 只影響送不送 | — | 成員看得到節點時間與 ntpd 是否在跑：可接受 | 謊報讓 App 不自動送（手動仍可） | — |
| B6 helper | 被攻破的 provd 冒充 → helper 驗 owner-op | 改 raw body → 簽章失敗 | helper log | — | 壓到 nonce 到期才送 → 補償用單調時間，誤差 ≤ 上傳單程 | provd 不能寫 RTC、不能拿 `time.lock`（RUNDIR root 700） |
| B11／B12 NTP（含 DHCP 給的伺服器） | 假 NTP → 改系統時鐘（今天就能；R41 接受） | 同左 | — | — | 與 App 來回（C9），每次登入一次 | **不再**能存進 RTC、下限只往前（照今天） |
| B7／B15 `/dev/rtc0`、`/dev/i2c-1`、RUNDIR、`time.lock` | — | root 可直接改（S3） | root 寫入無紀錄（接受） | 不是秘密 | I2C 卡住 → batclock 回下限；608B 見 §12 T24；root 持 `time.lock` 不放 → helper 5 s 後 EBusy（root 本來就能做任何事） | 非 root：`/dev/rtc0` 0600（實測）、`/dev/i2c-1` 0600（`se608/policy.go:18`）、RUNDIR 0700（`rundir.sh:20-34`）→ T15；容器 A14 |
| B8 SD 卡離線改寫 | — | 植入 `log/time.log` symlink → `O_NOFOLLOW` 拒寫，`logged=false`；改 `.faketime` → 只影響下限（既有，S3） | 可刪 log（既有殘餘） | — | — | — |

## 18. 安全

- **資產**：節點時間的可用性與連續性（紀錄、OTS 憑證效期的合理性）；**沒有**秘密；裝置控制權不受影響。
- **行為者**：
  - **遠端攻擊者**：經 B11／B12 送假 NTP（含 DHCP 指定的伺服器）→ 能改系統時鐘（今天就能）；**不能**寫 RTC、不能讓下限往回、不能擋擁有者。擁有者登入時 |Δ| > 120 s 會自動送，但假 NTP 可達期間會再改回（C9，每次登入一個來回）；節點離開它或重開後，時鐘回到 RTC 裡的 App 值。殘餘風險：**假 NTP 可達期間節點時鐘由它決定**（今天就是這樣；本設計沒有讓它變大，v2 的「存進 RTC」已拿掉）。經 B5 沒有擁有者金鑰送不了 `time/set`。
  - **本機無特權程式**：不能寫 `/dev/rtc0`（root 0600，實測）、`/dev/i2c-1`（0600）、RUNDIR（含 `time.lock`）、helper socket（peer uid 471，`sock/sock.go:194-201`）→ 負向測試 T15。
  - **被攻破的元件**：provd → 偽造不了 owner-op（R44），只能影響可用性；ntpd → 只能改系統時鐘（`CAP_SYS_TIME`，今天就有），沒有新權力；容器 → A14；helper 本來就是 root。
  - **實體取得**：持有者可拔電池、改 p6 的下限檔與 log、直接寫 RTC（S3、T-ND11(c)）→ 時間不可信，但沒有決策依賴它（R41）。
  - **供應鏈**：上游補丁 `a091e1ba3b68` 照原樣 backport、檔頭記來源；DS3231 模組沒有可程式部分；kernel bump 時檢查補丁是否已在上游 6.6（清單）。
  - **我們自己的錯**：v1 的 K90 洗白、兩個下限、NTP 判斷錯誤；v2 的鎖巢狀、環境變數繼承——都由設計審查與實測找到。常數只有一份（D9）、環境覆寫拿掉、鎖只有一層持有者。
- **攻擊面變化**：新輸入 `time/set {1: unix_ms}`（B5，只有擁有者，範圍檢查）；status 鍵 14（輸出）；batclock 的 I2C 辨識讀取；新 kmod；**減少**：faketime 不再讀環境變數。
- **特權**：helper（root）做 `settimeofday`、`RTC_SET_TIME`、呼叫 batclock rebind／faketime／timesrc（乾淨環境）；provd 維持 uid 471，只轉送；batclock、timesrc 是 root init／工具。
- **秘密**：本設計不碰任何秘密。
- **失敗時**：
  - fail-closed：RTC 讀失敗、OSF=1、辨識失敗 → 不採用、回下限；`time/set` 檢查失敗 → 拒絕、不寫；鎖拿不到 → EBusy、不寫；timesrc 沒有鎖 → 不寫。
  - fail-safe：V8 缺 → `unknown` → App 送（最多多設一次時間）。
  - **fail-open（一處，理由）**：p6 稽核紀錄寫不進（S-p6、symlink）時，時間照樣套用，回覆 `logged=false`。理由：時間不是安全決策（R41），擋住只會讓節點停在錯的時間；擁有者從回覆看得到沒有紀錄。**請擁有者確認。**
- **R119 對照**：成功與結果有 p6 紀錄（signer、stated、old、new、result）；**被拒的嘗試**沿用既有做法只進 helper syslog（`node.go:225`，沒有 signer）——既有缺口，不符 R119，隨 #255 v2.2，本設計不擴大也不修。恢復原廠清掉 `log/time.log`（§9 F6）。
- **負向測試**：T6（成員、匿名、未認領、試用、F5、恢復中、範圍外被拒）、T15（非 root 寫 `/dev/rtc0`、RUNDIR、`time.lock`、helper socket 被拒；容器裡沒有 `/dev/rtc0`、沒有 `CAP_SYS_TIME`；`log/time.log` 預先是 symlink → 拒寫、目標不變）、T16（重放被拒）、T20（`FAKETIME_FLOOR=1`／`FAKETIME_CEIL=…` 設在環境裡呼叫 `batman-faketime save`：下限不往回；負對照＝今天的 faketime 會往回）、T25（不帶 fd 3 呼叫 `timesrc set` → 不寫）、T2（OSF=1 不被採用；負對照＝沒有 backport 會撥回 2000）。
- **R-n 對照**：R41 維持；R44（`time/set` 有簽章）；R113 符合（不擋擁有者；`ntp_running` 提示未驗證）；**R116** 授權表加 `time/set`（§19）；R119 見上；R120（不碰 maint 稽核）；I-10（stateChanging）。威脅 S3、T-PH7、T-ND2、T-ND11(c)。

## 19. 基準文件更新

| 基準 | 這次改什麼 | 何時 |
|---|---|---|
| `lifecycle-states.md` | **不改**主狀態（F1–F9 不變）；§4 旁支加一段「時間子系統狀態 R1–R6，見 #174 設計」 | 設計凍結時 |
| `255-threat-model.md` | **新增** F16；R116 授權表加 `time/set`；S3、T-ND11(c) 改成「已有 RTC（#174）；擁有者與持有者能設；NTP 只改系統時鐘、不寫 RTC」；§10 殘餘風險加 C9（假 NTP 可達期間時鐘由它決定，與擁有者互相改回）；B7 註記 RTC 共用 I2C-1。**不新增邊界**（v2 的 B17 撤回） | 設計凍結時（公開副本隨合併本設計的 PR） |
| `security-architecture.md` | **不改**原則（O-13、D4）；`:430` #174 那一列更新為「RTC、App 時間已有；NTP／GPS 寫 RTC 交 #90；仍不依賴時鐘」 | 設計凍結時 |
| 元件之間的階梯圖 | 專案還沒有統一的一份；本設計 `174-rtc-ladders.mmd` 的 L1–L5 寫成可直接併入的格式 | 有基準檔時併入 |

## 20. 測試清單（追溯表在凍結後展開）

T1 有效 RTC 開機 S11 設時間（負對照：今天的映像）；T2 OSF=1 不撥回 2000（負對照：沒有 backport）；T3 正常關機不寫 RTC（負對照：原版 sysfixtime）；T4 無 RTC 的 Pi 4 與 Pi 3A+ 行為同今天、開機時間不變；T5 `time/set` 接受：回覆七欄、p6 log、下限、V8、端到端 < 5 s（負對照：v2 字面的巢狀鎖 ≥ 60 s）、注入 RTC 寫失敗 → `rtc=failed`、再送會真的寫、p6 卸載；T6 拒絕各情況；T7 寫完 RTC 後殺 helper → 下次開機用新時間；T8（v2 NTP hotplug）刪除，改為：NTP 在場時 `time/set` 後 ntpd 改回系統時鐘、RTC 保持 App 值（本地 NTP 伺服器）；T9 App 自動送／不送／手機時間不可信／`ntp_running` 提示／舊節點／未知鍵；T10 settimeofday 不影響 nonce；T11 OSF 一直保持；T12 斷電保持（H3 已做）；T13 helper status 讀 V8；T14 回滾到舊槽；T15 本機無特權、容器、p6 symlink 負向；T16 重放；T17 OTS 在跑時 ±1 年校正；T18 probe-failed 與 rebind（電池拔掉冷開機 ×5；負對照：v2 字面的 D1 會出現 `absent`）；T19 判定表每一列（含 `nofloor`、缺檔、R5 的 1 h 門檻；負對照：v2 規則下系統時鐘快時出現 `advanced`）；T20 faketime 環境注入（負對照：今天的 faketime）；T21 p6 log 上限；T22 舊卡 OTA 後 `rtc0` 存在；T23 helper 不服務、ntpd 停／連不到伺服器、I2C 被佔住、faketime 鎖忙；T24 I2C-1 被 DS3231 拉住時 608B（bench）；T25 timesrc `--locked` fd 3 驗證（帶對的 fd 成功、沒帶或別的 fd 拒絕）。全部進 daily-validation（破壞性的標 DESTRUCTIVE）。

## 21. 本單檢查清單（不另外開單）

- [ ] autocommit `-mmin` 新鮮度與鎖、halow-status `:123`、OTS reconcile 暫停 TTL 改用 uptime
- [ ] batpower 改用 uptime（#239 一併）
- [ ] kernel bump 時檢查 `a091e1ba3b68` 是否已在上游 6.6
- [ ] sysfixtime build 時間來源選定（`SOURCE_DATE_EPOCH` 固定檔或 `/rom` mtime；`/etc/batman-build` 的 `BATMAN_BUILD_DATE` 是給人看的字串，busybox `date -d` 能否解析先確認）＋T4 在 Pi 3A+ 驗
- [ ] bench `rtcprobe.py` 改用 `i2ctransfer` 寫入（驅動綁定後 `i2cset` 回 `EBUSY`，`i2c-dev.c:180-188`）
- [ ] `grep FAKETIME_` 確認 faketime 環境覆寫沒有其他使用者
- [ ] iOS 能否讀「自動設定時間」：查 API；不能就用 D8 的 5 s 顯示
- [ ] #90 加一行：接手 NTP／GPS／1PPS 寫 RTC（chrony `rtcsync`）與誠實的同步狀態
- [x] owner-reset 是否清下限：不清（`reset.go:148`）；`log/time.log` 會被清
- [x] faketime tmp 名稱：不固定（`$FILE.tmp.$$`）→ D9 開頭清
