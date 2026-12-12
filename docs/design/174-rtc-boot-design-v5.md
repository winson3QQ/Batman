# #174 RTC 開機還原＋App 給初始時間 — 設計 v5

- 單：winson3QQ/Batman#174（上層 #75 v2.0 成果二）。相關：#395（GNSS／1PPS）、#90（GPS 授時，換 chrony-nts）、#502（時間不可信時誠實顯示）、#411（I2C1 共用匯流排）、#239（batpower）。
- 狀態：**已凍結（擁有者 2026-12-10「凍結」；v5 核對審查 APPROVE-WITH-CHANGES，§0.6 已併入）。** 經過：第 3 輪兩位 REJECT → 擁有者決定 O1–O3（v4）；v4 核對審查 REJECT（`174-rtc/review-v4.md`，#174 comment 7575680118）→ 擁有者 2026-12-10 再決定 O4–O6。**本版（v5）照 O1–O6 改寫，並修 v4 審查的其餘發現（§0.5）。**
- 附檔：狀態圖 `174-rtc-states.svg`（v5）、階梯圖 `174-rtc-ladders.mmd`（v5，L1–L8）；歷史版 `*-v2-history.*`、`*-v3-history.*`、`*-v4-history.*`、`174-rtc-state-model-v1-history.md`。
- 原始碼依據：Batman `853d7e31`（`feed/batman-prov/src` 下的 Go 檔省略前綴）；firmware WSL `~/firmware-2710` `711dcfe6`（kernel `linux-6.6.138`、busybox 1.36.1、procd 2026.03.14）。
- 上機證據（47ee）：硬體段（讀、斷電保持、負對照、與 608B 共存、漂移 −1.15～−1.3 ppm）、sysfs `new_device`＋hctosys、`adjtimex` UNSYNC 1 s 內回來、OTA 不帶 config.txt，見 #174 留言 7556167874、7557963296、7567649029、7568571686、7571365710。

## 0. 三輪的共同點與擁有者的決定

### 0.1 擁有者決定（2026-12-10，#174）

| # | 決定 | 白話 |
|---|---|---|
| O1 | **RTC 有效時，開機相信 RTC，不用下限推它** | 「RTC 有效」＝RTC 從上次被設定後一直有電、沒停過（OSF=0）。下限只在沒有 RTC 或 RTC 停過時用 |
| O2 | **手機時間一律自動送**，不需要按 | 時間未知、RTC 無效、或與手機差 > 120 s，App 就自動送 |
| O3 | **手機優先於 NTP**；ntpd **在手機第一次校正之前照舊**，校正成功後關掉 | 使用者只認得手機，不知道 NTP。出廠／未認領時連得上網路仍可用 NTP |
| O4 | **關掉 kernel 的 SYSTOHC**（`CONFIG_RTC_SYSTOHC`） | kernel 不會自己把 NTP 時間寫進 RTC（v4 審查 #1） |
| O5 | **RTC 無效（或沒有）的節點，手機校正後也照樣關 NTP**，時間等手機來修 | 量產 RV-3028 靠超級電容約 2 天（HAT v2 §5.3），放超過 2 天開機就是 RTC 無效；這段時間時鐘停在下限／build 時間，擁有者登入時 App 自動修正。擁有者理由：NTP 本來就不可信 |
| O6 | **build 時間是硬下限**：RTC 雖然 OSF=0，但早於映像 build 時間 → 當作無效 | 早於 build 的時間一定是錯的（v4 審查 #12） |
| — | （先前）外部來源（NTP、GPS）不寫 RTC | NTP／GPS 寫 RTC、驗證 NTP（NTS）交 #90 chrony-nts |

### 0.2 三輪的共同點（停止規則要求寫出）

每一個 design MAJOR 都是：**未驗證的時間，經由某個寫入者，進到下一次開機會信任的存放處**（v1：K90 把系統時鐘洗進 RTC；v2：NTP hotplug 寫 RTC；v3：`faketime run` 把假 NTP 的時間存成下限，開機蓋過 RTC；App 自動送手機網路時間）。v4 用 §5.1 的「持久值 × 寫入者 × 信任 × 開機誰贏」表把它一次寫清楚。

### 0.3 重做的調查（針對假時間；來源見 §2）

業界擋假 NTP 的做法：NTS（RFC 8915，chrony 4.0+、OpenWrt `chrony-nts`）、多來源投票、限制跳動（原版 ntpd panic 1000 s；busybox 把它註解掉，`ntpd.c:184`）、Roughtime（IETF 草案）、build 時間下限（Android `time_detector`）、不靠時鐘做安全判斷。開機信任 RTC、不用下限推它＝chrony／Raspberry Pi OS 加 RTC 的做法（O1）；有 RTC 也推下限＝systemd-timesyncd 的做法。Android 本身的自動時間也是未驗證的 NTP／NITZ，只用 build 時間擋太舊的值——O2 接受同樣的風險。沒有遇到專利。

### 0.4 第 3 輪發現對照（v4 處理；v4 審查核對結果見 §0.5）

| 第 3 輪發現 | v4 | 位置 |
|---|---|---|
| A#1／B M-1 假 NTP → 下限 → 開機蓋過 RTC | O1：RTC 有效時 `restore` 不推；O3：手機校正後 ntpd 關掉 | D9、D7 |
| B M-2 手機網路時間未驗證 | O2：擁有者接受（同 Android）；寫進殘餘風險與 threat model | D8、§18、§19 |
| A#2／B m-2 busybox `flock` 沒有 `-w`、沒有小數 `sleep`、沒有 `timeout` | 輪詢 `flock -n`，`sleep 1`，最多 5 次 | D4、D9 |
| A#13／B m-1 `flock -n 3` 驗不出是不是同一把鎖 | 先比 fd 3 與 `time.lock` 的 dev:inode，再 `flock -n 3` | D4 |
| A#14／B m-8 `.faketime.lock` 放 p6 會跟隨 symlink／FIFO | 改 `RUNDIR/faketime.lock` | D9 |
| A#3 bcm2835 位址／資料 NACK 同 errno；「0x13 NACK」**沒有證據**（作者的錯：v2、v3 寫成實測，實際沒量過） | 辨識不再用 0x13 NACK、也不分 NACK 與錯誤；改成「讀 0x00–0x12 兩次、欄位合法」；分類只看結果；`i2ctransfer` 或 `/dev/i2c-1` 不存在 → `absent` | D1、T26 |
| A#5／B m-3 `ntp_running` 永遠 true | 拿掉；改報 `ntp=on|off`（O3 的開關，由 timesrc 寫的值） | D6 |
| A#6／B m-5 `rtc=other`（RV-3028）沒有寫入者 | helper 寫任何現有的 `rtc0`（`RTC_SET_TIME` 是通用介面）；RV-3028 的失效旗標行為 ⚠️ 在 HAT v2 上驗（清單） | D5、§21 |
| A#7 probe-failed 每次登入送一次；回覆缺 `probe-failed` | C8 照實寫；回覆鍵 4 補上 | D5、§11 |
| A#8 冪等只比系統時鐘 | 冪等＝系統時鐘與 RTC 都在 2 s 內且 rtc ok | D5 |
| A#9 「每小時 4 個 nonce」誤讀 | 改成「每個連線雜湊同時最多 4 個未用」（`node.go:269,288`），沒有每小時限制 | §14、§17 |
| A#10 漏列的寫入者 | §5 補 rebind hctosys、`sysfixtime start`、`faketime restart／clear`、K09、root 手動 | §5 |
| A#11／B m-9 §9 缺狀態；R1–R6 與威脅模型 R-n 撞名 | §9 補列；時間子系統狀態改名 **T-** 開頭（TB、T1…T5） | §9、§11 |
| A#12／B m-6 `n.mu` 最壞時間 | 照實寫約 150 s（< provd 330 s） | §14 |
| A#4／B m-7 補償漏掉 nonce 發出前的延遲；被攻破的 provd 壓住 | App 量 `op/nonce` 來回時間，> 2 s 丟掉重來（最多 2 次） | D5、D8 |
| A#15 測試替身與真實限制 | §15.1 列出 | §15 |
| B m-4 既有讀者 `bchk_174` | §6 列入，改斷言 | §6 |
| B m-10 rebind 失敗時鍵 4 | `probe-failed` | D5 |
| B m-11 `i2ctransfer` 不是 busybox | i2c-tools 已在映像（`batman-config.lock:5811`）；不存在 → `absent` | D1 |

### 0.5 v4 審查發現對照

| v4 審查 | v5 | 位置 |
|---|---|---|
| #1 MAJOR kernel SYSTOHC 會寫 RTC（已核對：bcm2711 kernel `.config:5069` `CONFIG_RTC_SYSTOHC=y`；`timekeeping.c:2481` `ntp_notify_cmos_timer()`；`ntp.c:600-672` `sync_hw_clock`）。**更正**：v1–v4 寫「UNSYNC 1 s 內回來 → SYSTOHC 不會寫」是推論，47ee 那次 `rtc0` 沒綁，不是證據 | O4：ekh-bcm2711 kernel config 關 `CONFIG_RTC_SYSTOHC`；T30 負對照 | D2、§5.1 |
| #2 MAJOR 無有效 RTC 的節點 NTP 永久關 | O5：照樣關，後果寫明 | §1、D7、§12 |
| #3 恢復原廠後第一次開機 NTP 還沒回來 | timesrc 看到 `RUNDIR/reset-pending`（S11 寫，`reset.go:49`）→ 當作標記不存在 | D7 |
| #4 時間正確的已認領節點不會自動送 → 標記永遠不建 | D8 自動送條件加「`ntp=on`」 | D8 |
| #5 鍵 7 不含 `ntp-off` 結果；中斷後不重做 | 第 9 步改成「`RUNDIR/ntp`≠`off` 就做」；鍵 7＝`persisted|runtime|failed` | D5 |
| #6 `uci` 預設暫存 `/tmp/.uci` 被殺會卡住 `settings.set` | timesrc 一律 `uci -t RUNDIR/uci-time`（私有暫存目錄） | D7 |
| #7 busybox 沒有 `stat`、`usleep`（已核對 `.config`） | fd 檢查用 `[ /proc/self/fd/3 -ef "$RUNDIR/time.lock" ]`（busybox `test` 有 `-ef`，`test.c:351`）＋`flock -n 3`；重試一律 `sleep 1` | D1、D4 |
| #8 helper 與 timesrc 對標記「存在」判斷不同 | 統一：p6 是掛載點 **且** `lstat` 為一般檔；其他（symlink、目錄、沒掛上）＝不存在 | D7 |
| #9 `S11batclock` 變成第一個建 RUNDIR 的程式 | 一律經 `batman_rundir`（`rundir.sh`）建立 | D1、§5 |
| #10 證據：`96-batman-config-migrate` 已在 `17bf5389` 刪除；state-model 檔是 v1；V9 不是單調；`i2c-tools` 行號；L1 誤差；判定表缺列 | 證據改正（S13 每次重算，不依賴 config 怎麼跨槽）；舊檔改名 history；V9 寫成「只有恢復原廠、B8、p6 重建會清」；`batman-config.lock:5811`；誤差 ≤ RTT；補「restore 結果不認得」列 | D7、§11、§14 |
| #11 `bchk_174` 新斷言在 NTP 開著時誤報；`web-doors-439` 是允許清單不用改 | `bchk_174` 斷言只在 `ntp=off` 且 rtc ok 時做；`web-doors` 不改 | §6 |
| #12 有效 RTC 早於 build 時間 | O6 | D1、D4、D9 |

### 0.6 v5 核對審查（`174-rtc/review-v5.md`：APPROVE-WITH-CHANGES，沒有 design BLOCKER／MAJOR）

| v5 審查 | 處理 | 位置 |
|---|---|---|
| #3 design：marker 在、NTP 已關但不冪等時，鍵 7 沒定義 | 鍵 7 一律報第 9 步之後的狀態 | D5 |
| #5 design：marker 名稱被 symlink／目錄／FIFO 佔住 → `O_EXCL` 永遠失敗、每次登入重送 | 先 `unlinkat`（不跟隨，照 `reset.go:197-205`）再建；§11 C12 | D5、§11 |
| #6 design：§5／§6 沒跟上 O6；`RUNDIR/rtc` 缺檔且 `hctosys=1` 時 faketime 不推＝fail-open | 格式補 `*-stale`；讀者補 faketime `restore`；`time-bounds` 四個讀者；faketime 只在 `RUNDIR/rtc`＝`present`／`other-rtc` 時才當有效（缺檔 → 當無效，fail-closed） | D9、§5、§6 |
| #7 design：helper 範圍下限 FLOOR 早於 BUILD | 範圍改 [BUILD, CEIL) | D5 |
| #1 impl：O4 寫不進 board diffconfig（`config/Config-kernel.in` 沒有 RTC 選項，已核對） | `patches/ekh-bcm2711/` 補丁改 `target/linux/bcm27xx/bcm2711/config-6.6`＋build 斷言 `.config` 沒有 `CONFIG_RTC_SYSTOHC=y`（負對照：今天 `.config:5069`） | D2、§21 |
| #2 impl：O6 用 `date` 比會被 S00 推過的時鐘騙 | 改比 `/sys/class/rtc/rtc0/since_epoch` | D1、§21 |
| #4 impl：`uci -t` 只換寫入位置，`/tmp/.uci/system` 有別人 staged 的變更會一起 commit | `/tmp/.uci/system` 非空 → 不 commit、`ntp-off` 回 `failed` | D7、§21 |
| #8 impl：`bchk_174` 的「≥ build」抓不到 | 改斷言開機事實：`RUNDIR/rtc=present`、`hctosys=1`、`faketime-restore=unchanged`、V8 `source=rtc`、`since_epoch` ≥ BUILD | §6、§21 |
| （補）busybox `flock FILE` 要帶命令 | `exec 3>"$f"; flock -n 3` | §21 |

已核對：`reset-pending` 由 S11 converge 寫（`converge/converge.go:262-270`）；`config/Config-kernel.in` 沒有任何 RTC 選項；`bcm2711/config-6.6` 沒有 SYSTOHC 行（繼承 generic）。

## 1. 需求與範圍

1. 節點開機時，系統時鐘從 RTC 來，早於任何用到牆上時間的程式（S11）。
2. RTC 停過（OSF=1）或早於 build 時間（O6）時不採用它。**RTC 只由 App（`time/set`）與 bench 工具寫入**；猜的時間（下限、build 時間）與外部來源（NTP、GPS）都不寫，**kernel 的 SYSTOHC 也關掉**（O4）。
3. **RTC 有效時開機相信 RTC**，下限不推它（O1）。
4. **App 自動送手機時間**：時間未知、RTC 無效、或差距 > 120 s（O2）。
5. **手機優先於 NTP**（O3）：手機第一次校正成功後，ntpd 關掉，直到恢復原廠；之前照 OpenWrt 預設（pool＋DHCP 給的伺服器）。**不論有沒有有效 RTC 都關**（O5）。
6. 節點把時間來源與 NTP 開關告訴 App（#502）。

**不處理（明說）**：
- NTP／GPS 寫 RTC、驗證 NTP（NTS）：#90 chrony-nts。
- 手機時間本身的正確性（未驗證的網路時間或手動設定）：擁有者接受（O2），與 Android 自己的做法同級。
- 成員攜帶、擁有者很少連線的節點：時間靠 RTC（有效時）或下限；不給成員 `time/set`（R41）。
- 電池座空著：可能一直是 `probe-failed`；系統時鐘仍可由 App 設，存不進 RTC。
- **RTC 無效或沒有、且手機已校正過的節點**（例如量產機放超過 2 天）：開機後時鐘停在下限或 build 時間，**連得上 NTP 也不修**，直到擁有者登入 App 自動送（O5，擁有者接受）。這段時間的 log 時間不準。
- 建在時鐘上的安全判斷（O-13、R41）；1PPS（#395，只讓 `kmod-pps-gpio` 跟著 build）。

## 2. Prior art（先前技術）

| 做法 | 內容 | 來源 |
|---|---|---|
| OpenWrt sysfixtime | S00 有 `/dev/rtc0` 就 `hwclock -s`；關機 `hwclock -w`；`/etc` 最新 mtime 當下限並回寫 RTC。RTC 驅動是模組時 S00 還沒有 `rtc0` | https://git.openwrt.org/fa08d900d4ec3bf0c2440b336a75f2b9bda29845 、 https://forum.openwrt.org/t/how-to-install-rtc-hardware-clock-pcf8563-i2c/43566 |
| Linux RTC class | 註冊時 hctosys（`drivers/rtc/class.c:430-432`），結果在 `/sys/class/rtc/rtc0/hctosys`（`sysfs.c:106-125`）；SYSTOHC 只在 `ntp_synced()`（`ntp.c:629`）；i2c `new_device` | https://www.kernel.org/doc/html/latest/i2c/instantiating-devices.html |
| busybox ntpd | 不設 `ADJ_MAXERROR` → UNSYNC 1 s 內回來（47ee 實測）；沒有 panic 門檻（`ntpd.c:184` 註解掉）；不驗證來源 | firmware `dl/busybox-1.36.1.tar.bz2` |
| chrony／chrony-nts | NTS、多來源、`makestep`／`maxchange`、`rtcsync`；開機信任 RTC | https://openwrt.org/packages/pkgdata/chrony-nts 、 https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/10/html/configuring_time_synchronization/overview-of-network-time-security-nts-in-chrony |
| systemd-timesyncd | clock 檔：同步時更新，開機時鐘落後就往前推（有 RTC 也推） | https://www.freedesktop.org/software/systemd/man/255/systemd-timesyncd.service.html |
| Android time_detector | 自動時間來源優先序 NTP ＞ NITZ（Android 12+），build 時間當下限 | https://source.android.com/docs/core/connect/time-source |
| Roughtime | 簽章的時間回覆、可舉證伺服器說謊；IETF 草案 | https://www.ietf.org/archive/id/draft-ietf-ntp-roughtime-19.html |
| rtc-ds1307 OSF 修正 | 上游 `a091e1ba3b68`：OSF=1 時 read 回 `-EINVAL`、set 清 OSF | https://lkml.iu.edu/2606.3/01650.html |
| Bluetooth CTS | 手機當時間來源的 GATT 服務；來源欄位 ⚠️ 列舉值未逐字核對 | https://www.bluetooth.com/specifications/specs/current-time-service-1-1/ |
| Raspberry Pi OS | `dtoverlay=i2c-rtc,ds3231`、移除 fake-hwclock（開機信任 RTC） | https://learn.adafruit.com/adding-a-real-time-clock-to-raspberry-pi/set-rtc-time-2 |

**專利**：沒有做正式檢索；調查來源（上表）中沒有遇到專利。⚠️ 手機經 BLE 給裝置時間是專利密集的領域；本設計只用公開核心機制、上游補丁與既有 owner-op 協定；FTO 判斷交使用者與法律顧問（#174 已標記）。

## 3. 現成平台對照

| 平台／標準 | 提供什麼 | 我們缺的它有沒有 | 來源 |
|---|---|---|---|
| kernel RTC class＋i2c sysfs | 開機 hctosys、`hctosys` 結果、`new_device` | 有 | https://www.kernel.org/doc/html/latest/i2c/instantiating-devices.html |
| chrony-nts（#90） | 驗證 NTP、多來源、跳動限制、`rtcsync`、同步狀態 | 有，但本單不換（#90 範圍；本單只讓它日後能接） | https://openwrt.org/packages/pkgdata/chrony-nts |
| busybox ntpd | 調系統時鐘 | 照用到手機第一次校正為止（O3） | https://openwrt.org/docs/guide-user/services/ntp/client-server |
| OpenWrt sysfixtime | 開機讀、關機寫、`/etc` 下限 | 部分：關機寫與 `/etc` 下限違反需求 §1-2 | https://git.openwrt.org/fa08d900d4ec3bf0c2440b336a75f2b9bda29845 |
| systemd-timesyncd | 下限 | 已有等價：batman-faketime；但有 RTC 也推下限，O1 不採 | https://www.freedesktop.org/software/systemd/man/255/systemd-timesyncd.service.html |
| Bluetooth CTS | 手機給時間 | 結構相同，但沒有擁有者簽章、要另開 GATT 服務繞過 B5 | https://www.bluetooth.com/specifications/specs/current-time-service-1-1/ |

**結論**：開機設時間**採用**核心 hctosys；建裝置**採用** i2c `new_device`；RTC 失效判斷**採用上游** backport；開機信任 RTC **照 chrony／Pi OS**；下限**沿用** batman-faketime（只在沒有有效 RTC 時）；手機給時間**照 CTS 的模型**但**自建**成 owner-op 動詞；NTP 驗證與寫 RTC **採用 chrony-nts**（#90）。
**使用者決定 2026-12-10：照結論**（#174 comment 7570893121）；同日 O1–O3（§0.1）：手機給時間照 CTS 的模型自建成 owner-op 動詞，因為要擁有者簽章、走既有 B5 通道。

## 4. 設計

- **D1 建立 RTC（`batclock`）**：
  - 映像：`kmod-rtc-ds1307` 只加進 ekh-bcm2711 board diffconfig（`=y`，`--update-lock`；bcm2710 不變）；`kmod-pps-gpio` 同樣（只產出）。`i2c-tools` 已在映像（`boards/ekh-bcm2711/batman-config.lock:5811`）。
  - 新 init `/etc/init.d/batclock`，`START=11`，只有 `boot()`；`S11batclock` 在 `S10boot`（kmodloader）之後、`S11batdata-mount` 之前。
  - RUNDIR 一律經 `batman_rundir`（`rundir.sh`）建立，不自己 `mkdir`。
  - `boot`：已有 `/sys/class/rtc/rtc0` → `other-rtc`。沒有 `i2ctransfer` 或 `/dev/i2c-1` → `absent`。否則用 `i2ctransfer`（`I2C_RDWR`，不受驅動綁定影響）讀 0x68 的 0x00–0x12：
    - 讀取失敗 → `sleep 1` 後再讀（busybox 沒有 `usleep`、沒有小數 `sleep`）；兩次都失敗 → `absent`（bcm2835 對位址 NACK 與其他錯誤回同一個 errno，`i2c-bcm2835.c:499-502`，分不出來；沒焊 RTC 的板子一定落這裡）。
    - 讀到但欄位不合法（BCD、月 1–12、日 1–31、時制位元、0x0E／0x0F 保留位元）→ 再讀一次，仍不合法 → `probe-failed`。
    - 合法 → `new_device ds3231 0x68`；1 s 內沒有 `rtc0` → `delete_device` 再試一次，仍失敗 → `probe-failed` 並 `delete_device`；成功 → `present`。
    - **O6**：`rtc0` 註冊後若 `hctosys`＝1 但 `/sys/class/rtc/rtc0/since_epoch` < build 時間（`time-bounds` 的 `BUILD`；不用 `date`，因為 S00 可能已把時鐘推過）→ `date -s @BUILD`，寫 `present-stale`（RTC 當無效）。`other-rtc` 同樣檢查，寫 `other-stale`。
    - ⚠️ 電池座空著時第一次讀取是 I/O error（`nc-battery.txt`），所以可能落 `absent` 而不是 `probe-failed`：兩者對擁有者的處理相同（系統時鐘可由 App 設），差別只在顯示文字，T18 定案。
  - `rebind`（只由 helper 在鎖內呼叫）：只在 `RUNDIR/rtc` ∈ {`probe-failed`, `absent`} 且 `/dev/i2c-1` 存在時：`delete_device`（若有）→ 同上辨識 → `new_device`；結果寫回 `RUNDIR/rtc`，`present` → exit 0。其他 → exit 2、不動。
  - 結果寫 `RUNDIR/rtc`（root-only RUNDIR，tmp＋mv）。不用 overlay，OTA 會帶到。
- **D2 核心補丁與設定**：backport `a091e1ba3b68`（`target/linux/generic/backport-6.6/`）。OSF=1 → read `-EINVAL` → hctosys 不設、`hctosys=0`。**O4**：ekh-bcm2711 的 kernel config 設 `# CONFIG_RTC_SYSTOHC is not set`（今天來自 `target/linux/generic/config-6.6:5151`，實際 `.config:5069` 為 `y`）；`--update-lock`。bcm2710 不變（沒有 `rtc0`）。
- **D3 sysfixtime**（base-files，所有板子）：`stop()`、`boot()` 不再 `hwclock_save`；`boot()` 往前推改用映像 build 時間（來源在實作時選定，§21）。
- **D4 時間來源 V8**：`/usr/sbin/batman-timesrc`，唯一寫 `RUNDIR/time` 與 `system.ntp.enabled`（D7）的程式。
  - 鎖 `RUNDIR/time.lock`。`boot`：`flock -n` 每 1 s 試一次、最多 5 次，拿不到 → 不寫 V8（缺 → `unknown`），但仍套用 D7。`set`／`ntp-off` **只接受 `--locked`**：`[ /proc/self/fd/3 -ef "$RUNDIR/time.lock" ]`（同一個檔，busybox `test -ef`）**且** `flock -n 3` 成功；否則 exit 2、不寫。
  - init `batman-timesrc`，`START=13`，只有 `boot()`，`start()` 空。
  - `boot` 判定表（列互斥且涵蓋全部）：

    | `RUNDIR/rtc` | `rtc0/hctosys` | → source | → rtc |
    |---|---|---|---|
    | `present` | 1 | `rtc` | `ok` |
    | `present-stale`（O6） | 1 | `build`／`floor` | `invalid` |
    | `present` | 0 或讀不到 | `floor`（或 `build`，見下） | `invalid` |
    | `probe-failed` | — | 同上 | `probe-failed` |
    | `absent` | — | 同上 | `none` |
    | `other-rtc` | 1 | `rtc` | `ok` |
    | `other-rtc` | 0 或讀不到 | `floor`／`build` | `invalid` |
    | `other-stale`（O6） | 1 | `floor`／`build` | `invalid` |
    | 缺檔或不認得 | — | `unknown` | `unknown` |

    沒有有效 RTC 時的 source 看 `RUNDIR/faketime-restore`：`advanced` → `floor`；`unchanged`／`nofloor`／缺檔／內容不認得 → `build`（時鐘是 S00 的 build 時間或更晚的開機值）。`floor` 與 `build` 對 App 的意思相同：時間不可信，自動送。
  - `set app --locked --rtc <ok|failed|none|probe-failed>`：只由 helper 呼叫；記 uptime。
  - 格式：一行 `source=<unknown|rtc|floor|build|app> rtc=<ok|invalid|probe-failed|none|failed|unknown> set_uptime=<n>`。
- **D5 `time/set`（不重開擁有者動詞）**：
  - 閘門表全部要加：provd `knownTypes`、`allowed[RoleOwner]`、`forward`（`provd/session.go:60-104`）；helper `rVerbs`（`node/sl3.go:69-71`）、`dispatchR`（`sl3.go:132-134`）、`ownerOpType`（`node.go:635-640`；比對 `sl3verbs.go:140`、factory-head `sl3.go:102-104`）、**`stateChanging`**（`node.go:231-233`）。照 `reset_test.go:51-55` 加「每張表都有」測試。App `verb_text`／`error_text`（`owner.rs:777`）。
  - 請求：`{1: unix_ms uint, 31: owner-op}`。App 照今天在送 `op/nonce` 之前組 body（`owner.rs:1020-1033`）；**量 `op/nonce` 的來回時間，> 2 s 就丟掉重來，最多 2 次**（擋 provd 壓住 nonce 請求，也把 helper 端 `n.mu` 排隊算進誤差）。
  - helper 程序：
    1. 開 `RUNDIR/time.lock`，`LOCK_EX|LOCK_NB` 每 100 ms 重試，上限 5 s → `EBusy`（不寫、不記 p6 log）。
    2. 驗 owner-op（`verifyOwnerOp`，`node.go:583-624`；回傳命中 nonce 的發出時間＝`exp − 60 s`）。
    3. 套用時間＝`unix_ms`＋（現在單調 − nonce 發出單調）；範圍 **[BUILD, CEIL)** 否則拒絕（早於 build 的時間 O6 認定一定錯）。
    4. 讀 old（系統時鐘）、RTC（有 `rtc0` 就 `RTC_RD_TIME`）、V8、`RUNDIR/ntp`。冪等：|套用 − 系統時鐘| < 2 s **且** |套用 − RTC| < 2 s **且** V8 `rtc=ok` **且** `RUNDIR/ntp`＝`off` → `applied=false`，放鎖結束。
    5. p6 `log/time.log` 追加「requested」（`O_NOFOLLOW|O_APPEND|O_CREAT, 0600`；> 64 KiB 保留後半，`O_EXCL|O_NOFOLLOW` tmp＋rename，照 `node/updwork.go:116,145`）。p6 沒掛上 → 不寫，`logged=false`。
    6. RTC：V8 `rtc` ∈ {`probe-failed`, `none`} → `batclock rebind`（rebind 可能觸發 hctosys，old 已在第 4 步讀好）。有 `rtc0`（DS3231 或其他）→ 開 `/dev/rtc0`、`RTC_SET_TIME`；`EBUSY` 每 100 ms 重試 3 次 → `failed`。沒有 `rtc0` → `none`（rebind 失敗時 `probe-failed`）。
    7. `settimeofday`。
    8. `batman-faketime save --force --strict`。
    9. 標記不存在（D7 的判斷）→ 名稱若被非一般檔佔住（symlink、目錄、FIFO）先 `unlinkat`（不跟隨，照 `reset.go:197-205`），再建立（`O_CREAT|O_EXCL|O_NOFOLLOW`，0600，內容 uptime）；**`RUNDIR/ntp`≠`off` 就** `batman-timesrc ntp-off --locked`（D7）——所以上一次中途被打斷的也會補做。鍵 7 一律報**第 9 步之後**的狀態：標記在且 `RUNDIR/ntp`＝`off` → `persisted`；標記不在但 `RUNDIR/ntp`＝`off` → `runtime`（只到這次開機）；`RUNDIR/ntp`≠`off` → `failed`。
    10. `batman-timesrc set app --locked --rtc <第 6 步結果>`。
    11. p6 log「result」；放鎖。
    - 子行程用 `provstore.ExecSplit`（`Opts` 加 `ExtraFiles`，鎖 fd 放 fd 3），環境 `cleanEnv`（`main.go:76`），逾時 10 s。
  - 回覆：`{1: applied bool, 2: 之前的 source, 3: delta_ms int, 4: rtc ok|failed|none|probe-failed, 5: floor_saved bool, 6: logged bool, 7: ntp_off persisted|runtime|failed}`。
  - RTC 寫入失敗不中止：系統時鐘照設，回覆與 V8 都是 `rtc=failed` → 下次 status → App 自動再送；冪等因 `rtc≠ok` 不成立，會真的再寫。
- **D6 status 時間欄位**：helper `status.get`（`node/status.go:310-344`，不跑子行程）讀 `RUNDIR/time` 與 `RUNDIR/ntp`（D7 寫），回鍵 14（`219-protocol.cddl:291-317`）＝`{1: source, 2: rtc, 3: node_unix_s, 4: age_s（上次 App 設定至今；沒有則省略）, 5: ntp on|off}`。provd 照轉整數鍵（`provd/session.go:943-962`），不讀新檔。
- **D7 NTP 開關（O3）**：
  - 持久值：p6 `state/time-phone-set`（只有 helper 建立，第 9 步；恢復原廠刪除）。**「存在」的定義（helper 與 timesrc 共用，各有測試）**：p6 是掛載點 **且** `lstat` 為一般檔；symlink、目錄、FIFO、p6 沒掛上 → 不存在。`RUNDIR/reset-pending` 存在（S11 寫，`reset.go:49`；恢復原廠進行中）→ timesrc 一律當不存在。
  - `system.ntp.enabled` 的**唯一寫入者是 `batman-timesrc`**，一律用私有暫存目錄 `uci -t RUNDIR/uci-time`（不碰預設 `/tmp/.uci`，避免中途被殺時留下的 staged 變更讓 `settings.set` 回 E_BUSY，`status.go:46`、`carry.go:66-75`）：`boot`（S13，早於 S98 sysntpd）每次開機依標記重算：標記在 → `0`；不在 → `1`；只在值不同時 `uci set`＋`uci commit system`。結果寫 `RUNDIR/ntp`（`on|off`）。
  - `ntp-off --locked`（helper 第 9 步呼叫）：`/tmp/.uci/system` 非空（別人有 staged 變更，`uci -t` 仍會讀到）→ 不 commit、exit 非 0（鍵 7 `failed`）；否則`uci set system.ntp.enabled=0`、`commit`、`/etc/init.d/sysntpd restart`（`enabled=0` → sysntpd 不啟動 ntpd，`sysntpd:49`；之後網路介面事件觸發的 reload 也一樣不啟動）、寫 `RUNDIR/ntp=off`。
  - 每次開機重算，所以 OTA 換槽後 `/etc/config/system` 是什麼值都沒關係（`96-batman-config-migrate` 已在 `17bf5389` 刪除；不論 config 怎麼跨槽，S13 都蓋回）；標記在 p6，跨槽保留。
  - 恢復原廠：`cleanP6` 的 state 標記清單加 `time-phone-set`（`reset.go:188`）→ 下次開機 NTP 回來。
- **D8 App**：
  - 擁有者登入讀鍵 14。**自動送**（O2，不需要按）＝下列任一：source ∈ {`unknown`, `floor`, `build`}；rtc ∈ {`invalid`, `failed`, `probe-failed`}；|手機 − 節點| > 120 s；**`ntp`＝`on`**（讓已認領、時間又正確的節點也建立標記、關 NTP）。
  - 送之前量 `op/nonce` 來回（> 2 s 重來，最多 2 次，仍超過 → 不送，下次登入再試）。
  - 手動「校正時間」永遠可按（強制送，不看冪等以外的條件）。|Δ| > 1 天時提示「OTS／TAK 憑證可能要重新產生」。`ntp=on` 時節點頁顯示「出廠 NTP 對時中，手機校正後改以手機為準」。
  - `TIME_SET` 加進 sent-list（`owner.rs:968-970`）；自動送用 `flow_busy`（`owner.rs:1020-1023`）。
  - 舊節點：沒有鍵 14 → 不自動送、顯示「節點不支援」。
- **D9 常數與 faketime**：
  - `/usr/share/batman/time-bounds`（`FLOOR=1735689600`、`CEIL=4102444800`、`BUILD=<映像 build 時間，建置時寫入>`；`BUILD` 也是 D3 sysfixtime 與 O6 用的那一個值），faketime、helper、batclock、sysfixtime 都讀；helper 讀不到用編譯時同值並記 log。
  - `batman-faketime`：拿掉 `FAKETIME_FLOOR`／`CEIL`／`INTERVAL` 環境覆寫（`batman-faketime:16-18`，唯一一處）；INTERVAL 寫死 1800。
  - `save`：鎖 `RUNDIR/faketime.lock`（tmpfs，root-only），`flock -n` 每 1 s 試、最多 5 次，拿不到 → 略過（`--strict` 回非 0）；開頭清 `"$FILE".tmp.*`。
  - `restore`（O1、O6）：`/sys/class/rtc/rtc0/hctosys`＝1 **且** `RUNDIR/rtc` ∈ {`present`, `other-rtc`}（RTC 有效）→ **不推**，寫 `unchanged`。其他（含 `RUNDIR/rtc` 缺檔、`*-stale`）→ 當無效，照今天（下限較晚就推）——fail-closed。結果寫 `RUNDIR/faketime-restore`：`advanced <from> <to>`／`unchanged`／`nofloor`（p6 沒掛上、沒有下限檔、值壞掉）；`date -s` 失敗 → `unchanged`。
  - 下限仍照今天每 1800 s 只往前存（沒有有效 RTC 的節點、與 RTC 日後失效時用）。
  - 鎖順序：`time.lock` → `faketime.lock`；faketime 從不拿 `time.lock`。

## 5. 擁有權

| 資源 | 唯一擁有者（可寫） | 其他會改到它的（都列出） | 唯讀者 |
|---|---|---|---|
| RTC 時間＋OSF | 核心驅動；執行期只有 helper `time.set`（持 `time.lock`）呼叫寫入 | bench 工具、root 手動（S-root）。**kernel SYSTOHC：關掉（O4）**，不再是寫入者 | hctosys、helper |
| `rtc0` 存在 | `batclock`（S11 `boot`；`rebind` 只由 helper） | root 手動 sysfs | timesrc、helper |
| 系統時鐘 | 核心 | S00 sysfixtime（build 時間；`/etc/init.d/sysfixtime start` 手動再跑也是）、S11 hctosys、rebind 觸發的 hctosys、S12 faketime restore（`restart` 手動再跑也是）、ntpd（只到手機第一次校正）、helper `time.set` | 所有程式 |
| 下限 `/opt/batdata/.faketime` | `batman-faketime`（持 `RUNDIR/faketime.lock`） | `run` 每 1800 s、K09、`--force`（只由 `time.set`）、`clear`（root 手動） | `restore` |
| V8 `RUNDIR/time` | `batman-timesrc` | — | helper `status.get` |
| `RUNDIR/time.lock` | 持有者只有 S13 `timesrc boot` 與 helper `time.set`（helper S89 才啟動，`batman-provhelper.init:4`） | root 手動再跑 `timesrc boot`（會等鎖） | — |
| `system.ntp.enabled`、`RUNDIR/ntp` | `batman-timesrc`（`boot`、`ntp-off`） | root 手動 uci／LuCI（下次開機被重算蓋回） | sysntpd、helper |
| p6 `state/time-phone-set` | helper `time.set` 建立；`cleanP6` 刪除 | B8 離線改卡 | timesrc、helper |
| `RUNDIR/rtc` | batclock | — | timesrc、helper |
| `RUNDIR/faketime-restore` | faketime `restore` | — | timesrc |
| p6 `log/time.log` | helper | `cleanP6` 清 | 人（bundle）、測試 |
| `time-bounds` | 映像 | — | faketime、helper、batclock、sysfixtime |

### 5.1 持久值 × 寫入者 × 信任 × 開機誰贏（O1–O3 的總表）

| 持久值 | 寫入者 | 寫進去的時間來自 | 信任 | 開機時 |
|---|---|---|---|---|
| RTC | helper `time.set` | 擁有者手機（簽章；手機時間本身未驗證，O2 接受） | 擁有者 | **有效就贏**（O1） |
| RTC | bench 工具、root | 人 | 持有者（S3） | 同上 |
| RTC | ~~kernel SYSTOHC~~（O4 關掉） | 手機校正前的 NTP（未驗證） | — | 不存在 |
| 下限 | `faketime run`／K09 | 系統時鐘：可能來自 RTC、手機、**手機校正前的 NTP（未驗證）**、下限本身 | 低 | **只在沒有有效 RTC 時**往前推 |
| 下限 | `faketime save --force` | 擁有者手機 | 擁有者 | 同上 |
| `time-phone-set` | helper | — | 擁有者 | 決定 ntpd 開不開 |

結論：未驗證的 NTP 只能進「下限」（SYSTOHC 關掉後也進不了 RTC），而下限在有有效 RTC 的節點開機時不贏；手機校正後 NTP 也不再跑。早於 build 時間的 RTC 不算有效（O6）。

## 6. 契約

| 介面 | 寫入者 → 讀取者 | 何時有效、格式 | 缺／舊／壞時 | 誰能寫（信任邊界） | 讀者的測試 |
|---|---|---|---|---|---|
| `/dev/rtc0` 時間 | 驅動 → hctosys、helper | OSF=0；OSF=1 讀回 `-EINVAL` | 沒有 → 下限；`-EINVAL` → 下限（fail-closed） | root（B7／B15） | T1、T2 |
| `RUNDIR/rtc` | batclock → timesrc、helper、faketime `restore` | S11；rebind 更新；`present|present-stale|probe-failed|absent|other-rtc|other-stale` | 缺或不認得 → timesrc `unknown`、faketime 當無效（推下限） | root | T4、T18、T26、T33 |
| `RUNDIR/faketime-restore` | faketime → timesrc | S12；`advanced …|unchanged|nofloor` | 缺 → `build` | root | T19 |
| `RUNDIR/time`（V8） | timesrc → helper | S13 起；一行三欄 | 缺或壞 → `unknown` → App 自動送 | root | T13 |
| `RUNDIR/ntp` | timesrc → helper | S13 起；`on|off` | 缺 → 鍵 14 省略欄 5 | root | T13 |
| `RUNDIR/time.lock`、`RUNDIR/faketime.lock` | helper／timesrc／faketime | flock | 拿不到 → EBusy／略過（有界） | root | T5、T25 |
| timesrc `--locked` fd 3 | helper → timesrc | 同 dev:inode 且 `flock -n 3` 成功 | 否 → exit 2、不寫 | root | T25 |
| `system.ntp.enabled` | timesrc → sysntpd | 每次開機 S13 重算；`ntp-off` | sysntpd 照 OpenWrt 預設 1；被人改 → 下次開機蓋回 | root | T27 |
| p6 `state/time-phone-set` | helper → timesrc | 存在＝手機已校正過 | p6 沒掛上 → 視同不存在（NTP 開；這次開機已關的維持關） | root；B8 可離線建／刪（只影響 NTP 開關） | T27 |
| status 鍵 14 | helper → provd → App | `{1..5}` | 舊節點沒有 → App 不自動送 | helper（B6、B5） | T9、T13 |
| `time/set` 請求 | App → provd → helper | owner-op、nonce 60 s | 拒絕 | 擁有者（B5、B6） | T5、T6、T16 |
| `time/set` 回覆 | helper → provd → App | `{1..7}` | 缺 → App「結果未知」 | helper | T9 |
| faketime `save --force --strict` | helper → faketime | [FLOOR, CEIL) | 略過 → 非 0 → `floor_saved=false` | root，乾淨環境 | T5 |
| p6 `log/time.log` | helper → bundle | uptime、signer hash、stated、old、new、result | 沒掛上／symlink → `logged=false`（fail-open，§18） | root | T5、T15、T21 |

**改到既有介面的讀者**：
- status-resp 鍵 14：既有 App（`219-protocol.cddl` `unknown keys ignored`；T9 實測）。
- faketime：既有呼叫者 `init.d/batman-faketime`（boot `restore`、`run`、K09 `save`）都不設環境變數 → 行為不變；`restore` 在 RTC 有效時不推是新行為 → **`scripts/daily-validation.sh:2379` `bchk_174`**（斷言「重開後時鐘 ≥ 下限」）要改成斷言不受 NTP 影響的開機事實：有有效 RTC 的節點 `RUNDIR/rtc=present`、`hctosys=1`、`faketime-restore=unchanged`、V8 `source=rtc`、`since_epoch` ≥ BUILD；沒有有效 RTC 的照舊（≥ 下限）。
- sysntpd：讀 `system.ntp.enabled`（`sysntpd:49`）；`scripts/dv/web-doors-439.sh:41` 是允許清單，ntpd 不在也通過，不用改。
- sysfixtime：無程式讀它的結果。

## 7. 指令 × 欄位

| 指令／事件 | RTC | 系統時鐘 | 下限 | V8 | NTP 開關 | 網路來的？ |
|---|---|---|---|---|---|---|
| S00 sysfixtime | — | build 時間（若較晚） | — | — | — | 否 |
| S11 batclock＋hctosys | — | RTC（OSF=0） | — | — | — | 否 |
| S12 faketime restore | — | 只在沒有有效 RTC 時推到下限 | — | — | — | 否 |
| S13 timesrc boot | — | — | — | 寫 | 依標記重算 | 否 |
| K90 sysfixtime | **不再寫** | — | — | — | — | 否 |
| NTP（手機校正前） | **不寫** | ntpd 寫 | `run` 只往前（照今天） | 不變 | — | 是（未驗證） |
| `time/set` | 寫 | 寫 | `--force` | `app`＋rtc 結果 | 第一次 → 關 | 是（擁有者） |
| 恢復原廠 | — | — | 留 | — | 標記刪 → 下次開機開 | 是（擁有者） |
| bench `rtcprobe.py set` | 寫 | — | — | — | — | 否 |

## 8. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 第一次開機（新卡、未認領） | `/etc` mtime → 下限 → NTP | 有效 RTC → S11 正確；否則 build 時間／下限；NTP 照預設開著 | T1、T19 |
| 認領 | — | App 自動送 → 寫 RTC、關 NTP（持久） | T9、T27 |
| 一般開機 | 同上 | 有效 RTC → RTC；NTP 依標記 | T1、T27 |
| 正常關機、重開 | K90 寫 RTC | 不寫 | T3 |
| OTA 升級（舊卡） | — | rootfs 帶 batclock、kmod、補丁；標記在 p6；S13 重算 NTP 開關 | T22、T27 |
| OTA 回滾／降版 | — | 舊映像沒有 kmod／batclock → 沒有 `rtc0`；舊 K90 不寫（沒有 `rtc0`）；`system.ntp.enabled` 是 config 帶過去的值（0 或 1，都可以）；`time/set` 消失 → App 顯示不支援 | T14 |
| sysupgrade stage 1／2 | — | 不涉及 | 不適用 |
| autocommit 提交／退回 | uptime | 試用中 `time/set` 被拒；試用中 NTP 跳 → 照今天 | T6 |
| 當機／當機迴圈 | — | 開機只讀；`time.set` 中途見 §13 | T7 |
| 斷電 | RTC 靠電池 | 同；OSF=1 不採用 | H3、T2 |
| 依賴重啟：helper／provd | — | V8、標記不受影響；鎖由核心釋放 | T13 |
| 依賴重啟：ntpd／sysntpd | — | 標記在 → `enabled=0`，重啟也不起來 | T27 |
| 依賴活著不服務 | — | helper 不服務：沒有鍵 14、送不出，開機還原照常；ntpd 連不到伺服器（手機校正前）：時鐘不變，App 照規則送；faketime 鎖忙：`floor_saved=false`；I2C 被佔：batclock `absent`／`probe-failed`，608B 見 §12 | T23 |
| 恢復原廠（F6） | — | 留 RTC、下限；清 log、標記 → NTP 回來 | T28 |
| 靜默（EMCON） | — | `time/set` 不發射 → 允許；ntpd 本來就受靜默管（不改） | T6 |
| 平台 | Pi 4、Pi 3A+ | Pi 4 全部；Pi 3A+：沒有 kmod，sysfixtime 改 build 時間、K90 不寫（本來就沒 `rtc0`），D7 NTP 開關照樣生效；CM4／HAT v2：`other-rtc`，helper 照樣寫（⚠️ RV-3028 失效旗標待驗） | T4（Pi 4 晶片節點、Pi 3A+） |

## 9. 節點狀態圖對照

依 `v20/state-layout/lifecycle-states.md`（現行唯一一份）。

| 狀態 | RTC 開機還原 | `time/set` | NTP 開關 | 擁有者看到／能做 |
|---|---|---|---|---|
| F1 未認領 | 照常 | 拒絕（`sl3verbs.go:143-145`） | 開（預設） | 認領後 App 自動送 |
| F2 重燒後仍屬原主人（[2.3]） | 照常 | 尚不存在，不適用 | 標記在 p6 → 關 | — |
| F3／F3-li | 照常 | 接受 | 第一次後關 | 自動或手動 |
| F4 網路成員 | 照常 | 擁有者接受；成員拒絕 | 同上 | 成員只能看 |
| F5 無效 | 照常 | 拒絕（stateChanging） | 依標記 | 現有 F5 畫面 |
| F6 恢復原廠中 | 照常；留 RTC、下限；清 `log/time.log`、標記（`reset.go:148-160,188`） | 拒絕 | 下次開機開 | 新擁有者認領後自動送 |
| F7／F8 格式升級（[2.0]） | 照常 | 不碰 R，不受影響 | 依標記 | — |
| F9 暫停、FM 維修模式（[2.3]） | 尚不存在，不適用 | — | — | — |
| MM 維護模式 | 照常；MM 用 uptime 計時（`maint.go:24-48`），不受時鐘跳動影響 | 接受（MM 不在 stateChanging 的拒絕條件內） | 依標記 | — |
| S-slot 試用槽 | 照常 | 拒絕（EBusy） | 依標記 | 提交後下次連線自動 |
| S-ota | 照常 | 與 OTA 互不阻擋（不同動詞，ops 一次一個） | 依標記 | — |
| S-stage、S-pwr | 不碰 R | 不碰 R | — | — |
| S-p6 | `nofloor`；有效 RTC 不受影響 | 接受；`floor_saved=false`、`logged=false`、鍵 7＝`runtime` | 標記讀不到 → 開；這次開機已關的維持 | App 顯示 p6 異常 |
| S-chip | 照常；608B 與 DS3231 同一條 I2C-1（§12） | 照常 | — | — |
| S-joinwatch | 照常 | — | — | I2C 被拉住 → `f5 identity-lost` → joinwatch 重開一次（§12） |
| S-helper-idle | 照常 | 送不出 | 依標記 | 現有 |
| S-bypass | 照常 | 拒絕 | — | 現有 |
| S-bench | 照常 | 照常 | 照常 | — |
| S-root | root 可 `hwclock -w`、`date -s`、改 uci（下次開機蓋回） | — | — | — |

## 10. 功能 × 功能

| A | B | 規則 |
|---|---|---|
| NTP | `time/set` | 手機第一次校正前 NTP 照舊；校正後 NTP 關（O3） |
| NTP | RTC | 不寫（#90） |
| NTP | 下限 | 手機校正前照今天 `run` 只往前；有效 RTC 的節點開機不用下限（O1） |
| GPS（#90） | 本設計 | 與 NTP 同角色；#90 要決定與「手機優先」的關係（清單） |
| 下限 | RTC | RTC 有效 → RTC；否則下限（較晚才推） |
| `time/set` | nonce | 單調時間；App 來回 > 2 s 重來 |
| `time/set` | 試用／F5／恢復原廠 | 拒絕 |
| `time/set` | MM、OTA | 互不影響 |
| 時鐘跳動 | §12 讀者 | 見 §12 |
| RTC | 608B（I2C-1） | H4 1000 輪零錯誤；匯流排被拉住見 §12 |
| 1PPS | 本設計 | 只讓 `kmod-pps-gpio` 進 build |

## 11. 機制狀態機與閉環檢查

圖 `174-rtc-states.svg`（v5）。**保存的值**：V1 RTC 時間、V2 OSF、V3 下限（p6）、V5 `rtc0`／`RUNDIR/rtc`、V6 系統時鐘、V8 `RUNDIR/time`、V9 p6 `time-phone-set`（＋由它重算的 `system.ntp.enabled`）。
**狀態定義**：電源 × RTC 紀錄（V1＋V2）× V8 × V9。**初始狀態**＝未上電 OFF-K／OFF-L／OFF-N。時間子系統狀態用 **T-** 開頭，避免與威脅模型 R-n 撞名。**NTP 只改 V6**，不是轉移，是 V9 未設時每個狀態的自環。

| 狀態 | 意思 |
|---|---|
| TB | 開機中（S00–S13） |
| T1 | 沒有有效 RTC（absent／probe-failed／invalid），時鐘＝下限或 build |
| T3 | 時鐘＝有效 RTC |
| T4 | source=app，RTC 已寫、OSF=0 |
| T6 | source=app，RTC 沒寫（none／failed／probe-failed） |
| 每個狀態 × V9 | V9 未設：NTP 開；V9 已設：NTP 關 |

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| OFF-* | [上電] | TB |
| OFF-K | [電池沒電／被拔] / OSF | OFF-L |
| TB | [沒有有效 RTC] / S00 build、S12 下限（較晚才推） | T1 |
| TB | [有效 RTC（hctosys=1）] / hctosys；S12 不推 | T3 |
| T1／T3／T6 | [`time/set` 接受，RTC 寫入 ok] / 寫 RTC→時鐘→下限 `--force`；V9 未設 → 設、關 NTP | T4（V9 設） |
| T1／T3 | [`time/set` 接受，沒有 RTC 或寫失敗] / 時鐘→下限 `--force`；V9 同上 | T6（V9 設） |
| T4 | [冪等] / 不寫 | T4 |
| 任一 T，V9 未設 | [NTP step] / 只改系統時鐘 | 同一個 T |
| 任一 T | [斷電／當機／關機] / 不寫 RTC | OFF-* |
| 任一 | [恢復原廠] / 清 V9 | 同一個 T（V9 未設），下次開機 NTP 開 |

**迴圈**：

| 迴圈 | 靠什麼停 | 上限 |
|---|---|---|
| C1 TB→T1→OFF-L→TB（RTC 失效） | App 自動送寫 RTC 清 OSF；換電池 | 下次擁有者連線 |
| C3 下限在未來 → 沒有有效 RTC 的節點每次開機被推到未來 | `time/set --force` | 一趟 |
| C6 `/etc` mtime 在未來 | D3：不用 | 不存在 |
| C7 faketime save 與 `--force` 競爭 | `faketime.lock`，有界 | 一趟 |
| C8 電池座空著（T6，probe-failed／none）每次登入自動送＋rebind | 每次登入一次；無害（p6 log 一行＋一次 I2C 讀）；換電池後 rebind 成功 → T4 | 每次登入一次 |
| C9 假 NTP（手機校正前）改系統時鐘 | 手機第一次校正 → NTP 關。V9 只有恢復原廠、B8 離線改卡、p6 重建會清（不是嚴格單調；清掉＝回到出廠狀態，下次手機校正再設） | 一趟；假 NTP 留下的下限只影響沒有有效 RTC 的節點，`--force` 修 |
| C11 手機時間錯（手動、NITZ 錯）→ 自動寫進 RTC → 另一台手機登入又改回 | 人（擁有者用的手機）；O2 接受；早於 build 的被 [BUILD, CEIL) 擋掉 | 每次登入一次；殘餘風險 |
| C12 標記名稱被非一般檔佔住（B8）→ 建不了 → `ntp=on` → 每次登入自動送 | 第 9 步先 `unlinkat` 再建 | 一趟 |

**死角**：OFF-L（換電池）；T6 且 rebind 一直失敗（電池座空著）→ 人處理。**成對條件**：TB 只分「有效 RTC／沒有」，互斥且涵蓋。
**這一趟（v4）**：R5、C2、C10 消失（O1）；C9 有界（O3）；C11 新列（O2 的殘餘）。

## 12. 依賴元件在每個狀態做什麼

| 狀態／事件 | 依賴元件 | 這段期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| T1、T6、source unknown／floor／build | App | 自動送 | 「已用手機時間校正」或原因 | T4 | T9 |
| T1（invalid） | status | rtc=`invalid` | 「時鐘電池可能沒電」 | 換電池＋送 | T13 |
| T6（probe-failed／none） | status、`time.set` | 每次登入送＋rebind | 「時鐘讀不到（電池可能沒裝）」 | rebind 成功 | T18 |
| V9 未設 | sysntpd／ntpd | 照 OpenWrt 預設對時 | 「出廠 NTP 對時中」 | 手機校正（App 因 `ntp=on` 自動送） | T27 |
| V9 已設、沒有有效 RTC（O5；量產機放 > 2 天） | sysntpd、日誌、OTS | NTP 不跑；時鐘停在下限／build | 登入前看不到；登入時 App 自動送 | 擁有者登入 | T31 |
| V9 已設 | sysntpd | 不啟動 ntpd（介面事件也不） | — | 恢復原廠 | T27 |
| 開機 S11–S12 | batdata-mount 開機紀錄（`95-batman-storage:376,706`） | S11 後用 RTC；沒有有效 RTC 用 build 時間 | 紀錄時間合理 | S12 | T2 |
| 時鐘跳動（`time/set`、NTP、S12） | OTS／TAK 憑證（`batman-ots-firstload`）、OTS gateway | 跳動前簽的憑證以舊時鐘為準 | |Δ|>1 天提示重新產生 | 擁有者照既有流程 | T17 |
| 時鐘跳動 | autocommit `-mmin`（`batman-autocommit:266,605`）、halow-status `:123`、OTS reconcile TTL（`reconcile-resources.sh:30`）、batpower（`:74-109`） | 一次判斷錯 | 一次警告／多等一輪 | 下一輪 | 清單：改用 uptime |
| I2C-1 被 DS3231 拉住 SDA（⚠️ 推論） | 608B 身分（S11，晶片節點）、batclock | `f5 identity-lost`；joinwatch 重開一次不一定放開 | F5 畫面 | 斷電（含電池側）或 SCL 重新同步 | **T24** bench；能重現才加 9 個 SCL 脈衝。執行期碰 DS3231 的只有開機 hctosys 與 `time.set` |
| 任一 | meshled、joinwatch、日誌 | 不受影響（下限 ≥ 2025；uptime） | — | — | 既有 |

## 13. 中斷表

**`time.set`**。中斷＝斷電、helper 收到 TERM／INT／HUP、provd 斷開（PIPE）、子行程 10 s 逾時、第二個請求（ops 一次一個＋`time.lock`）：

| 做完哪一步 | 留下什麼 | 下一次 |
|---|---|---|
| 拿到鎖 | 鎖（行程結束時核心釋放） | — |
| p6 log「requested」 | 一行沒有 result | 讀者當「結果未知」 |
| rebind | `rtc0` 可能已建、hctosys 可能已撥時鐘到 RTC 值；`RUNDIR/rtc` 新或舊 | old 已先讀；App 再送時看到 `rtc0` 已在就直接寫 |
| 寫 RTC | RTC 新 | 開機 → T3 ✅；不重開 → App 依 rtc／|Δ| 再送或冪等 |
| settimeofday | RTC、時鐘新 | ✅ |
| faketime `--force` | 下限新；可能留 tmp（下次清） | ✅ |
| 建 `time-phone-set` | 標記在、NTP 可能還開著（`ntp-off` 沒跑） | 下次開機 S13 依標記關；這次開機剩下的時間 NTP 可能仍會改系統時鐘（RTC 已是手機時間，重開即回） |
| `ntp-off` | uci 已改、sysntpd 可能還沒 restart | 下次開機或下次 `time.set` |
| timesrc set | V8 新 | ✅ |
| p6 log「result」 | 完整 | — |

- 子行程 `ExecSplit` Setpgid、逾時整組殺（`exec.go:19-50`）；`cleanEnv`；鎖 fd 經 `ExtraFiles` 傳下去，子行程被殺不會放掉 helper 的鎖。
- **batclock（S11）**、**timesrc boot（S13）**：中斷 → 結果檔缺 → `unknown`／NTP 開關下次開機重算；tmpfs 不留東西。`uci commit` 中斷：uci 寫 tmp 再 rename（⚠️ 實作時確認 uci 的原子性；最壞是 `/etc/config/system` 舊值，下次開機重算）。
- **開機 S00–S13**：只讀 RTC、只設系統時鐘。**關機**：K90 不寫 RTC；K09 faketime save（持鎖、原子）。

## 14. 跨元件對話（階梯圖）

圖檔：`174-rtc-ladders.mmd`（L1–L8）。線：App ─B5─ provd ─B6─ helper(root)；節點內 kernel／DS3231、batclock、faketime、timesrc、sysntpd；ntpd 只對 kernel。

**各線的限制（來源）**：
- App：`owner_op` 先組 body 再 `op/nonce`（`owner.rs:1020-1033`）；量來回 > 2 s 重來最多 2 次（新）；sent-list（`:968-970`）；`flow_busy`。
- provd：RoleOwner（`session.go:76-88,660-661`）；BLE 握手 20/min（`server.go:37`）、HTTP 10/min（`http.go:32`）；status 1/s（`session.go:935-942`）；ops 一次一個（`helper.go:212-214`）；8192 B（`frame.go:15`）；等 helper 330 s（`server.go:24`）。
- helper：`ownerOpType`（`sl3verbs.go:140-141`）；nonce 60 s、**每個連線雜湊同時最多 4 個未用**（`node.go:269,288`；沒有每小時限制）；stateChanging；socket 5 連線/s、最多 4 條（`sock/sock.go:27-31`）；status 2/s（`status.go:31`）；動詞在 `n.mu` 下（`node.go:220-223`）。最壞：鎖 5 s＋4 個子行程各 10 s 逾時＋`stopGroup` 最多 40 s（`exec.go:139-149`）≈ 205 s；RTC ioctl 受 I2C adapter 逾時限制（⚠️ 實作時量）；< provd 330 s。
- busybox：`flock` 只有 `-sxnu`（`flock.c:49`），沒有 `timeout`、`stat`、`usleep`、小數 `sleep`；`test -ef` 有（`test.c:351`）。
- kernel：`/dev/rtc0` 獨佔開啟（`dev.c:28-29`）；sysntpd `enabled=0` 不啟動 ntpd（`sysntpd:49`）。

**畫了哪些情況**：L1 正常（含第一次關 NTP）；L2 拒絕（非擁有者、試用／F5／恢復中、範圍外、鎖忙）；L3 沒有回覆；L4 helper 中途重開／斷電；L5 惡意擁有者；L6 開機（同一信任區）；L7 手機校正前後的 NTP（B11／B12 只到 kernel）；L8 helper 與 timesrc／faketime 的鎖與 fd 驗證（同一信任區）。

**跨信任邊界**：App→provd **B5**；provd→helper **B6**；NTP→ntpd **B11／B12**（只到 kernel，且只到手機校正前）；helper→DS3231 **B7**；本機其他程式→`/dev/rtc0`、RUNDIR、helper socket **B15**；SD 卡離線改寫 p6 標記 **B8**。**沒有新邊界**。
**惡意的一方**：L5 擁有者送極端時間（範圍、p6 log、真擁有者下次登入修正）；被攻破的 provd：偽造不了 owner-op；壓住 nonce 請求 → App 來回 > 2 s 丟掉；L7 假 NTP／被攻破的 ntpd：手機校正前只能改系統時鐘（今天就能）並把下限往前推（只影響沒有有效 RTC 的節點），校正後 ntpd 不跑；B8：離線刪 `time-phone-set` → NTP 回來（等同恢復原廠前的狀態）、離線建 → NTP 關（只影響可用性）。

**對話結束時各方以為 vs 實際**：L1 App 以為節點＝手機（誤差 ≤ RTT ≤ 2 s）且 NTP 已關；實際相同（鍵 7＝`persisted`）。L2 拒絕 → 沒寫任何東西。L3 先未知，再讀到 `app`。L4 未知；重開後 source=rtc、|Δ| 小，一致。L5 雙方 2099；真擁有者修正。L7 校正後 App 以為手機優先；實際 ntpd 不再啟動，一致。L8 helper 以為的就是回覆寫的；timesrc 驗不到鎖（只會是 helper 自己的錯）→ V8 沒更新直到下次 `time/set`，T25 抓。

## 15. 假設與證據

| # | 假設 | 證據 | 狀態 |
|---|---|---|---|
| A1 | 驅動 S10 載入 | `rtc.mk:18`；`etc/init.d/boot:4,44` | ✅ 源碼 |
| A2 | 註冊時 hctosys、`hctosys` sysfs | `class.c:430-432`；`sysfs.c:106-125`；47ee 實測 | ✅ 實測 |
| A3 | 6.6 驅動不看 OSF | `rtc-ds1307.c:1822-1825` | ✅ 源碼（三輪審查者核對） |
| A4 | busybox ntpd UNSYNC 1 s 內回來 | 47ee 實測 | ✅ |
| A6 | settimeofday 不影響 nonce | `main.go:213`；`node.go:279,296` | ✅ 源碼；T10 |
| A7 | 沒焊 RTC：兩次讀失敗 → `absent`、開機不變慢（約 100 ms） | — | **未驗證**：T4 |
| A9 | 漂移 ±2 ppm | 47ee −1.15～−1.3 ppm | run3 量測中 |
| A11 | OTA 不帶 config.txt；`/etc/config/system` 跨槽後的值不重要（S13 每次重算） | `boards-and-builds.md:135`；`96-batman-config-migrate` 已在 `17bf5389` 刪除 | ✅ |
| A12 | `new_device` 可建 DS3231 | 47ee 實測 | ✅ |
| A13 | 既有 App 忽略未知鍵 | cddl | 規格；T9 |
| A14 | 容器拿不到 `/dev/rtc0`、`SYS_TIME` | `deploy/ots/profile.yaml:19,24,26` | 源碼；T15 |
| A16 | helper 子行程乾淨環境 | `main.go:76,87`；`exec.go:26,87` | ✅ |
| A17 | fd 3 dev:inode＋`flock -n 3` 可驗證同一把鎖 | flock(2) 語意；busybox `flock.c` | **T25 實測** |
| A18 | `i2ctransfer` 不受驅動綁定影響 | `i2c-dev.c:180-188,401-407` | 源碼；T18 |
| A19 | sysntpd `enabled=0` 不啟動 ntpd，reload 也不 | `sysntpd:49` | 源碼 ✅；**T27 實測** |
| A20 | **DS3231 讀 0x13 的行為** | **沒有證據**（v2、v3 寫「實測」是錯的） | 不再依賴；T26 量一次記錄 |
| A21 | 電池座空著時第一次讀 I/O error | `nc-battery.txt` 22:46:12Z | ✅ 實測一次；T18 ×5 |
| A22 | `uci commit` 原子（tmp＋rename） | — | **未驗證**：實作時讀 uci 源碼 |
| A23 | RV-3028 驅動 set_time 清失效旗標 | — | **未驗證**：HAT v2 上（清單） |

### 15.1 測試替身與它要強制的真實限制

| 替身 | 用在 | 必須強制的真實限制（來源） | 沒強制的 → 實機測試 |
|---|---|---|---|
| fake RTC（Go 單元測試，`/dev/rtc0` 介面） | helper `time.set` | 獨佔開啟回 `EBUSY`（`dev.c:28-29`）；OSF=1 時 read `-EINVAL`（backport） | I2C 逾時 → T5 實機 |
| fake timesrc／faketime（shell stub，PATH） | helper | exit code、10 s 逾時、拿不到鎖時回非 0 | busybox `flock` 選項 → T25 實機 |
| busybox 腳本測試 | timesrc、faketime、batclock | 只用 busybox 1.36.1 的選項（`flock -sxnu`、無 `timeout`／`stat`／`usleep`、整數 `sleep`、有 `test -ef`） | 在節點上跑 T19、T25 |
| fake i2c（batclock 測試） | 辨識 | 位址 NACK 與其他錯誤同 errno（`i2c-bcm2835.c:499-502`） | T18、T26 實機 |

## 16. DFD

- 觸及的邊界：B5、B6、B7、B8（p6 標記）、B11／B12（說明：只到手機校正前）、B15。**沒有新邊界。**
- 流程：新增 **F16「擁有者把手機時間給節點」**（含手機時間來自未驗證網路時間：擁有者接受，O2）；F12（成員看 status）；F14（更新／降版）。
- 新元素：`batclock`、`batman-timesrc`、V8、`RUNDIR/ntp`、兩個結果檔、兩把鎖、p6 `state/time-phone-set`、`log/time.log`、`time-bounds`、helper `time.set`。

## 17. STRIDE

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 `time/set`（F16） | owner-op＋nonce（R44）；被盜手機被接受（殘餘 §10-8） | 簽章涵蓋 body（`proto.go:85,95`）；手機時間本身錯（C11，O2 接受） | p6 log（R119）；fail-open §18 | 不是秘密 | 每連線雜湊 4 個未用 nonce；provd 速率；helper 有界（§14） | RoleOwner＋helper 再驗；stateChanging |
| B5 status 鍵 14（F12） | — | 被攻破的 provd 謊報 → 只影響送不送 | — | 成員看得到時間與 NTP 開關：可接受 | 謊報讓 App 不送（手動仍可） | — |
| B6 helper | 偽造不了 owner-op | 簽章 | helper log | — | 壓住 nonce 請求 → App 來回 > 2 s 丟掉 | provd 碰不到 RUNDIR 鎖與 p6 標記 |
| B11／B12 NTP | 假 NTP 改系統時鐘（**只到手機第一次校正**） | 同左；下限往前（只影響沒有有效 RTC 的節點） | — | — | 不給 NTP → 靠 RTC／手機 | 不寫 RTC；校正後 ntpd 不跑 |
| B7／B15 `/dev/rtc0`、`/dev/i2c-1`、RUNDIR | — | root 可改（S3） | 接受 | — | I2C 卡住 → `absent`／`probe-failed`；608B 見 §12 | 非 root：0600／0700（實測、`se608/policy.go:18`、`rundir.sh:20-34`）→ T15 |
| B8 SD 卡離線 | — | `log/time.log` symlink → `O_NOFOLLOW` 拒寫；`.faketime` → 只影響沒有有效 RTC 的節點；`time-phone-set` 建／刪 → NTP 開關（可用性） | 可刪 log（既有） | — | — | — |

## 18. 安全

- **資產**：節點時間的可用性與連續性；**沒有**秘密。
- **行為者**：
  - **遠端攻擊者**：假 NTP（含 DHCP 指定）在**手機第一次校正前**能改系統時鐘、把下限往前推；不能寫 RTC；有效 RTC 的節點重開後回到 RTC（O1）；校正後 ntpd 不跑。經 B5 沒有擁有者金鑰送不了 `time/set`。能影響手機網路時間的攻擊者（例如假基地台的 NITZ）→ 經 O2 自動送進節點與 RTC：**殘餘風險 C11，擁有者接受（2026-12-10）**，和 Android 自己的自動時間同級；擋法（驗證過的時間）交 #90。
  - **本機無特權程式**：碰不到 `/dev/rtc0`、`/dev/i2c-1`、RUNDIR（含兩把鎖、`ntp`）、helper socket、p6 `state/`（root 700）→ T15。
  - **被攻破的元件**：provd → 偽造不了 owner-op、壓住 nonce 被 App 丟掉；ntpd → 只能改系統時鐘、只到校正前；容器 → A14。
  - **實體取得**：拔電池、改下限、改 `time-phone-set`、寫 RTC（S3、T-ND11(c)）→ 時間不可信，沒有決策依賴它（R41）。
  - **供應鏈**：backport 照原樣、檔頭記來源；kernel bump 時檢查。
  - **我們自己的錯**：v1 K90、v2 hotplug、v3 下限蓋 RTC、「0x13 NACK 實測」的錯誤宣稱——都由審查找到；v4 加 §5.1 總表與 §15.1 替身限制。
- **攻擊面變化**：新輸入 `time/set`（B5，擁有者）；status 鍵 14（輸出）；batclock 的 I2C 讀；helper 寫 `system.ntp.enabled`（經 timesrc）；p6 新標記。**減少**：faketime 不讀環境變數；手機校正後 ntpd 不再對網路開 socket。
- **特權**：helper（root）`settimeofday`、`RTC_SET_TIME`、建 p6 標記、呼叫 timesrc／faketime／batclock（乾淨環境）；timesrc（root）`uci commit system`、`sysntpd restart`。
- **失敗時**：
  - fail-closed：RTC 讀失敗／OSF=1／辨識失敗 → 不採用；`time/set` 檢查失敗 → 拒絕；鎖拿不到 → EBusy；timesrc 驗不到鎖 → 不寫。
  - fail-safe：V8 缺 → `unknown` → App 送。p6 標記讀不到 → NTP 開（＝今天的行為）。
  - **fail-open（一處）**：p6 稽核寫不進時間照套用，`logged=false`。理由：時間不是安全決策（R41），擋住只會讓節點停在錯的時間；擁有者從回覆看得到。**請擁有者確認。**
- **R119**：成功有 p6 紀錄；被拒的嘗試沿用 helper syslog（`node.go:225`，沒有 signer）——既有缺口，隨 #255 v2.2。恢復原廠清 `log/time.log`。
- **負向測試**：T6（拒絕各情況）、T15（非 root、容器、p6 symlink）、T16（重放）、T20（faketime 環境注入；負對照＝今天的 faketime 會往回）、T25（fd 3 錯誤 → 不寫）、T27（校正後 `ifup`／`sysntpd restart` → ntpd 不起來；負對照＝沒有 D7）、T2（OSF=1；負對照＝沒有 backport）、T29（假 NTP +2 天、等下限存檔、斷 NTP 重開 → 有效 RTC 的節點時鐘＝RTC；負對照＝v3 規則被下限蓋過）。
- **R-n**：R41 維持；R44；R113（NTP 在手機校正前照舊、未驗證，節點頁說明）；R116 加 `time/set`；R119 見上；I-10。威脅 S3、T-PH7、T-ND2、T-ND11(c)。

## 19. 基準文件更新

| 基準 | 改什麼 | 何時 |
|---|---|---|
| `lifecycle-states.md` | 主狀態不改；§4 旁支加「時間子系統 T1–T6 與 NTP 開關（V9）」；S-root 加「改 uci 下次開機蓋回」 | 凍結時 |
| `255-threat-model.md` | 新增 F16（含手機時間未驗證）；R116 加 `time/set`；S3、T-ND11(c) 改「已有 RTC；擁有者與持有者能設；NTP 只在手機校正前、只改系統時鐘」；§10 殘餘風險加 C11（手機網路時間）；B8 加 `time-phone-set`；B7 註記 I2C-1 共用。**不新增邊界** | 凍結時（公開副本隨 PR） |
| `security-architecture.md` | 原則不改；`:430` #174 列更新為「RTC、App 時間；手機優先於 NTP；NTP 驗證與寫 RTC 交 #90」 | 凍結時 |
| 元件間階梯圖 | 尚無統一檔；L1–L5 寫成可併入格式 | 有基準檔時 |

## 20. 測試清單（追溯表在凍結後展開）

T1 有效 RTC 開機（負對照：今天映像）；T2 OSF=1（負對照：無 backport）；T3 關機不寫 RTC；T4 無 RTC 的 Pi 4 晶片節點與 Pi 3A+；T5 `time/set` 接受：七欄、p6 log、下限、V8、端到端 < 5 s、注入 RTC `EBUSY` → `failed` 再送會寫、p6 卸載；T6 拒絕各情況；T7 寫 RTC 後殺 helper；T8 手機校正前 NTP 改時鐘、RTC 不動；T9 App 自動送條件、來回 > 2 s 重來、舊節點、未知鍵；T10 nonce；T11 OSF 保持；T12 斷電保持（H3 已做）；T13 status 鍵 14；T14 回滾；T15 本機無特權、容器、p6 symlink；T16 重放；T17 OTS ±1 年；T18 電池拔掉冷開機 ×5（記 `RUNDIR/rtc`、rebind）；T19 判定表每列（含 `build`）；T20 faketime 環境注入；T21 p6 log 上限；T22 舊卡 OTA；T23 依賴不服務；T24 I2C-1 被拉住時 608B（bench）；T25 timesrc fd 3 驗證；T26 DS3231 讀 0x13 的實際行為（記錄，不判斷）；T27 NTP 開關：第一次校正後 ntpd 停、重開後不起、介面事件不起、OTA 後仍關；T28 恢復原廠後 NTP 回來；T29 假 NTP +2 天 → 有效 RTC 節點重開回 RTC（負對照：v3 規則）；T30 SYSTOHC：47ee 綁 `rtc0`、手機校正前 NTP 開著，RTC 不被拉到系統時鐘（負對照：今天的 kernel，等漂移 run3 結束後做）；T31 RTC 無效＋標記在：開機時鐘＝下限／build、ntpd 不起、App 登入自動修正；T32 恢復原廠後**第一次**開機 NTP 就回來（`reset-pending`）；T33 有效 RTC 早於 build → `present-stale`、時鐘＝build（O6）。`bchk_174` 照 §6 改斷言。全部進 daily-validation（破壞性的標 DESTRUCTIVE）。

## 21. 本單檢查清單（不另外開單）

- [ ] autocommit `-mmin`、halow-status `:123`、OTS reconcile TTL 改用 uptime；batpower（#239）
- [ ] kernel bump 時檢查 `a091e1ba3b68`
- [ ] sysfixtime build 時間來源（`SOURCE_DATE_EPOCH` 固定檔或 `/rom` mtime）＋T4 Pi 3A+
- [ ] bench `rtcprobe.py` 寫入改用 `i2ctransfer`（驅動綁定後 `i2cset` 回 `EBUSY`）
- [ ] uci commit 原子性（A22）
- [ ] RV-3028 失效旗標（A23，HAT v2）
- [ ] `bchk_174` 改斷言開機事實：`RUNDIR/rtc=present`、`hctosys=1`、`faketime-restore=unchanged`、V8 `source=rtc`、`since_epoch` ≥ BUILD（不受 NTP 影響）
- [ ] O4：`patches/ekh-bcm2711/` 補丁改 `target/linux/bcm27xx/bcm2711/config-6.6`（board diffconfig 做不到）＋build 斷言 `.config` 不是 `CONFIG_RTC_SYSTOHC=y`；**先跑斷言**（負對照：今天 `.config:5069`）
- [ ] O6 比 `since_epoch` 不比 `date`（T33 含 `rtc0` 在 S00 前就存在的情況）
- [ ] `ntp-off` 在 `/tmp/.uci/system` 非空時不 commit（負對照：先 `uci set system.x=y` 不 commit，再跑 `ntp-off`）
- [ ] busybox `flock` 寫法 `exec 3>"$f"; flock -n 3`（`flock FILE` 要帶命令）
- [ ] #90 加：chrony-**nts**；NTP／GPS／1PPS 寫 RTC——chrony 的 `rtcsync` 就是 kernel 11 分鐘模式（SYSTOHC），O4 關掉後要改用 `rtcfile` 或重新決定；與「手機優先」（O3）怎麼共處
- [ ] HAT v2 規格（PR #303）§8 的時間來源順序「GNSS ＞ ntpd ＞ RTC ＞ faketime」與 O3 衝突 → #174 凍結後照本設計改
- [x] owner-reset 留下限與 RTC、清 log 與 `time-phone-set`
- [x] faketime tmp 名稱不固定 → 開頭清

## 22. 實作後附註（2026-12-11，真機測試後，擁有者決定）

本設計已凍結。下面幾條不改結構，只把真機上看到、擁有者決定「照現在的行為、寫進文件」的事寫清楚。證據在 #174 的留言與追溯表 §10。

1. **假 NTP 推高的下限（O5 的補充）。** 手機第一次校正之前，NTP 開著（O3）。如果這時連到一個時間錯、偏向未來的 NTP，`batman-faketime` 會把那個未來的時間存成下限（只往前）。之後若 RTC 也失效（電池沒電、OSF=1），開機時鐘會停在那個未來時間，直到 App 登入自動修正（O2）。
   - 範圍：只限「手機從沒校正過」的節點。手機一校正，`time.set` 會執行 `batman-faketime save --force`，用手機時間重設下限。
   - 真機：T29＋T31。T31 App 半的 `time.log` 是 `floor=true`。
   - 決定：不改程式，接受；這比 O5 原本寫的「停在過去」多一種「停在未來」的情況。

2. **`RUNDIR/rtc=present` 不代表 RTC 有效（§6 格式表的補充）。** `present` 的意思是 DS3231 有回應、`rtc0` 已註冊。OSF=1（停過振）時仍是 `present`，但 kernel 拒讀（`hctosys=0`）。
   - 判斷 RTC 能不能用，一律看 `hctosys` 與 V8 `RUNDIR/time` 的 `rtc=`（`ok`／`invalid`），這兩個讀者本來就這樣做（timesrc `decide`、faketime `rtc_valid`）。
   - 真機：T2、T18。
   - 決定：不新增 `present-invalid`，只寫進文件。

3. **手改 `system.ntp.enabled` 後，`RUNDIR/ntp` 到下次開機前可能不對（O2／D7 的補充）。** 擁有者 ssh 手動改 `enabled=1` 並 reload 後，ntpd 會起來；但 `RUNDIR/ntp` 只在開機與 `ntp-off` 時由 timesrc 寫，仍是 `off`，status 鍵 14 欄位 5 與 App 顯示也跟著錯。下次開機 timesrc 會把設定蓋回去，兩者又一致。
   - 範圍：只有手動 ssh 改設定才會碰到。
   - 真機：T27 正向對照。
   - 決定：不改程式，寫進文件。

4. **#255 套用設定期間的 E_BUSY（待做，跟 #255 的 App 改動一起）。** #255 的 runtime-apply 設計 v3，套用期間（幾秒，最長約 2 分鐘）對改狀態的動詞回 E_BUSY 7；`time/set` 也在內。現在 App 顯示「節點忙碌中…」，這次登入不重試，下次登入才再送。
   - 擁有者決定：改成「下一次讀狀態時靜默重送，不顯示錯誤」，在 #255 的 App 改動時一起做（#174 先合併，#255 疊在上面）。

5. **新 overlay 第一次開機時，開機紀錄比 RTC 早（實作細節，已修）。** §8 依賴表那列（batdata-mount 開機紀錄「S11 後用 RTC」）在第一次開機不成立：OpenWrt `/etc/init.d/boot` 先跑 kmodloader、再跑 uci-defaults，`95-batman-storage` 第 5 步在 S10 就執行 `batdata-mount boot`，比 S11 batclock 早，boot-reasons／ota-trace／autocommit 的 FW-OVERRIDE 行／crash 檔名拿到的是 build 時間。觸發：OTA 後每個新槽的第一次開機、新卡（恢復原廠待真機確認）。
   - 影響：只有紀錄的時間值。autocommit、joinwatch 依 boot_id 與行序，不看時間；halow-status 顯示錯的時間；診斷包用 `ls -t crash/*` 取最新 5 個，第一次開機搬進來的 crash 檔可能被擠掉。RTC 沒被寫（SYSTOHC 關）。
   - 真機：47ee build 13，boot 5a3f5f53 → `20261211-000010`，RTC 到 21.65 s 才設時鐘（#174 留言）。
   - 修正：第 5 步先跑 `batclock boot`（這時 rtc-ds1307 已載入）；`batclock boot` 每次開機只做一次（`RUNDIR/rtc` 已有結果就不再量測），否則 S11 第二次會看到自己的 `rtc0` 而寫成 `other-rtc`。介面、擁有權不變。
   - 測試：`batclock-174` B12、B13；真機 T34（追溯表 L12）。

6. **batclock 的開機 log 進不了 logread（實作細節，#532，已修）。** batclock 只用 `logger`。它在開機時跑的兩個時間點都在 logd（S12）之前：S11 每次開機都跑，第一次開機還會在 S10（第 5 步）先跑一次。所以它開機時的 log 每次都丟掉；`RUNDIR/rtc` 不受影響。
   - 真機：47ee build 15，boot 9667e352：`logread | grep -c batclock` = 0。同一次開機的 dmesg 裡有 DS3231 在 14.9 s 綁定的紀錄，`RUNDIR/rtc=present`。
   - 修正：`log()` 照 repo 既有的寫法（joinwatch、batpower、batman-autocommit、p6.sh、batdata-mount），另寫一份到 `/dev/kmsg`，兩邊的錯誤都忽略。logd 起來時會把 kernel log 讀進來，所以這份會出現在 logread。執行期的 `rebind` 會留兩份（`logger` 與 kernel 各一），和 joinwatch 一樣。
   - 介面、狀態、擁有權都沒變：沒有讀者解析 batclock 的 log 行，`RUNDIR/rtc` 仍是唯一的結果來源。因此照 §22-5 的前例當實作細節處理，不另做設計審查（擁有者 2026-12-12）。
   - 測試：
     - `batclock-174` B14：logger 失敗時，kmsg 仍有結果行，rc 與 `RUNDIR/rtc` 不變。
     - B15：logger 正常時兩份都有；第二次跑時，「already ran」也進 kmsg。
     - DV `faketime-174`：重開後 logread 有 `batclock: rtc:`。
     - 負對照：沒有修正的 batclock 上，B14、B15 FAIL；沒有修正的映像上，`faketime-174` 這項 FAIL。
