# #174 RTC 開機還原 — 狀態模型（design-state-model 工作檔，設計稿 `174-rtc-boot-design-v1.md` 的輸入）

狀態：草稿 2026-12-10。App 送時間的階梯圖（Step 5）等 App↔provd↔helper 的原始碼調查回來才補。
依據的事實都附 `file:line`；firmware 樹 = WSL `~/firmware-2710` `711dcfe6`，kernel `linux-6.6.138`。

## Step 1 — 保存的值

| # | 值 | 存在哪 | 壽命 | 今天的寫入者 | 這次之後的寫入者 |
|---|---|---|---|---|---|
| V1 | RTC 時間暫存器 | DS3231 0x00–0x06 | 持久（電池撐住時） | K90 `sysfixtime stop` → `hwclock -w`（`sysfixtime:24-26,33`）；kernel SYSTOHC，NTP 同步中每 11 min（`kernel/time/ntp.c:579-603,629`）；LuCI `setLocaltime` → `sysfixtime restart`（rpcd ucode `luci:75-83`；節點上沒有 web server，#465，待確認是否還叫得到） | **只剩外部真實時間**：kernel SYSTOHC（NTP）、App 送時間（新）、bench 工具。**拿掉 sysfixtime 的 `hwclock_save`** |
| V2 | RTC OSF（0x0F bit7） | DS3231 | 持久（電池撐住時）；振盪器停過就由硬體設 1 | 硬體設 1；**今天沒人清**（`rtc-ds1307.c:371-390` 的 set_time 沒有 `ds_3231`） | 硬體設 1；backport 上游 `a091e1ba3b68` 之後，**set_time 會清 OSF** → 只有 V1 的合法寫入者會清 |
| V3 | faketime 下限 | p6 `/opt/batdata/.faketime`（`batman-faketime:14`） | 持久 | `batman-faketime save`：每 1800 s、關機 K09；只往前（`:31`），除非 `--force`（`:30`） | 同左；App 送時間時要不要 `save --force`（可以往回）→ 見 C3 |
| V4 | `/etc` 最新檔案時間 | rootfs overlay | 持久 | 任何寫 `/etc` 的程式 | 不變（只被 sysfixtime S00 讀） |
| V5 | 有沒有 RTC（硬體＋overlay＋驅動 probe 成功） | 硬體／`distroconfig.txt`／kmod | 映像／硬體 | — | 新：ekh-bcm2711 映像帶 `kmod-rtc-ds1307` 和 `dtoverlay=i2c-rtc,ds3231` |
| V6 | 系統時鐘 | kernel | 每次開機 | S00 sysfixtime `date -s @maxtime`（`:15`）；S10 kernel hctosys（模組註冊時，`class.c:430-432`）；S12 faketime `date -s`（`:46`）；S98 ntpd | 加上 App 送時間 |
| V7 | kernel NTP 已同步（`STA_UNSYNC` 沒設） | kernel | 每次開機 | busybox ntpd `STA_PLL`（`ntpd.c:1650,1733`） | 不變 |
| V8 | 時間來源標記（新） | `/tmp`（每次開機） | 每次開機 | — | 新：開機時記下系統時鐘是從哪來的（rtc／floor／no-rtc），App 或 NTP 改時間時更新。給 App 顯示（#502「誠實顯示」）與測試用 |

## Step 2 — 狀態圖

圖檔：`174-rtc-states.svg`（黑＝今天就有、藍＝這次新增或改變）。

**統一定義**：每個狀態 =「電源 × RTC 紀錄（V1＋V2）× 系統時鐘目前的來源（V8）」。

| 狀態 | 電源 | RTC（V2／V1） | 系統時鐘來源 |
|---|---|---|---|
| OFF-K | 斷 | 在走、OSF=0 | — |
| OFF-L | 斷 | 失效（OSF=1，或沒電池） | — |
| OFF-N | 斷 | 沒有 RTC | — |
| BOOT | 開機中 | 任一 | 會分岔 |
| R1 | 運作 | 沒有 RTC | 下限（faketime／`/etc`）——**今天的唯一狀態** |
| R2 | 運作 | 失效 OSF=1 | 下限，**RTC 不被採用、也不被回寫** |
| R3 | 運作 | 有效 OSF=0，RTC ≥ 下限 | RTC（連續性） |
| R5 | 運作 | 有效 OSF=0，但 RTC < 下限 | 下限（faketime 在 S12 往前推過 RTC） |
| R4 | 運作 | 已被外部真實時間寫過（OSF=0） | 外部（NTP 或 App） |
| R6 | 運作 | 沒有 RTC | 外部（NTP 或 App），只撐到下次開機 |

**轉移**（`[條件] / 動作`）：

| 從 | 條件 | 動作 | 到 |
|---|---|---|---|
| OFF-K／OFF-L／OFF-N | 上電 | 開機 | BOOT |
| OFF-K | 電池沒電或被拔 | 硬體設 OSF=1 | OFF-L |
| BOOT | 沒有 `/dev/rtc0`（沒焊、probe 失敗、I2C 錯誤） | S00 `/etc` 下限；S12 faketime 下限 | R1 |
| BOOT | `rtc0` 存在、OSF=1 | **新**：backport 後 read_time 回 `-EINVAL` → S10 hctosys 不設時間（`class.c:68-72` 的 err 分支）；S12 faketime 下限 | R2 |
| BOOT | `rtc0`、OSF=0、RTC ≥ 下限 | S10 hctosys 用 RTC 設時間；S12 faketime 不動（`batman-faketime:45`） | R3 |
| BOOT | `rtc0`、OSF=0、RTC < 下限 | S10 hctosys 設成 RTC；S12 faketime 往前推到下限 | R5 |
| R1 | NTP 同步 | ntpd 設時間 | R6 |
| R1 | App 送時間（新） | helper 設系統時鐘 | R6 |
| R2／R3／R5 | NTP 同步 | ntpd 設時間；SYSTOHC 11 min 內寫 RTC（backport 後連 OSF 一起清） | R4 |
| R2／R3／R5 | App 送時間且被接受（新） | helper 設系統時鐘、寫 RTC（清 OSF）、更新下限 | R4 |
| 任一 R | 正常關機 | **新**：K90 不再 `hwclock -w`；K09 faketime save | OFF-K／OFF-L（依 V2）／OFF-N |
| 任一 R | 斷電、當機 | 無 | OFF-K／OFF-L（依 V2）／OFF-N |

**今天（沒有這次的改變）有、這次要拿掉的兩條**：
- BOOT →[OSF=1] → 系統時鐘被 S10 hctosys 撥回 2000-01-01（`rtc-ds1307.c:250-290` 沒檢查 `ds_3231`），S11 batdata-mount 的開機紀錄寫進 2000 年（`95-batman-storage:376,706`），S12 才被 faketime 推回來。
- R2 →[正常關機] → K90 把「下限」寫進 RTC。backport 之後還會順便清掉 OSF → 下次開機變成 R3，但時間是猜的（**把「未知」洗成「看起來有效」**）。

## Step 3 — 閉環檢查

| 循環 | 什麼讓它停下來 | 上限 |
|---|---|---|
| C1：BOOT → R2 → OFF-L → BOOT（RTC 失效、一直沒有外部時間） | 沒有自動出口；要外部時間（App／NTP）或人換電池後再給時間 | 無上限，但**不造成傷害**（每次都退回下限，和今天的 R1 一樣）。是「停留狀態」，見死角 |
| C2：BOOT → R5 → OFF-K → BOOT（RTC 落後下限，例如 RTC 被往回撥或下限被推到未來） | 沒有自動出口；外部時間寫入後結束 | 無上限，傷害同 C1（RTC 沒用到）。**找到的問題**：R5 的原因可能是下限被毒化（推到未來），見 C3 |
| C3：App 把時間設到很遠的未來 → faketime 存了未來的下限 → 之後 App 送正確時間 → 如果 helper 不用 `save --force`，下限還留在未來 → 每次開機 S12 又把時鐘推到未來（R5）→ App 再改 → … | 若 App 送時間時用 `save --force` 讓下限跟著權威時間走（可以往回），一次就結束 | **設計規則**：App／NTP 寫入時下限一律跟著寫（`--force`）。代價：拿著已驗證 App 的人可以把下限往回撥；架構本來就不靠時鐘做安全判斷（O-13、D4、R41），所以接受，寫進資安章節 |
| C4：NTP 和 App 給的時間不同 | 最後寫的一方贏；沒有重複觸發 | 一次 |
| C5：SYSTOHC 與 App 同時寫 RTC | 兩者都是外部真實時間；最後寫的贏 | 一次 |

**死角**：
- R2（RTC 失效、沒有外部時間）：只能等 App／NTP，或換電池後再給時間。**使用者要看得到**：App 顯示「節點時間未知（RTC 失效）」→ 依賴表 D-1。
- R1／R6（沒有 RTC）：和今天一樣。
- OFF-L：人換電池。

**成對條件**：BOOT 分岔的四個條件（無 rtc0／OSF=1／OSF=0 且 ≥ 下限／OSF=0 且 < 下限）互斥且涵蓋全部。⚠️ 「I2C 讀取錯誤」落在「無 rtc0」（probe 失敗）或「OSF=1 讀失敗」（read_time 回錯誤 → hctosys 不設，`class.c:68-72`），兩者結果都是「用下限」，一致。

## Step 3b — 依賴元件在每個狀態做什麼（初稿）

| 狀態 | 依賴元件 | 這段期間做什麼 | 使用者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| R2、R5 | App（新） | 讀到時間來源＝下限／RTC 失效 → 提示並提供「用手機時間校正」 | 「節點時間未知」 | App 送時間 → R4 | 待定 |
| R2、R5、R1 | `meshled`（`meshled:100-101` 年份 ≥ 2020 才算時鐘正常） | 下限 ≥ 2025，所以不報錯 | 燈號正常 | — | 既有 |
| BOOT（S10–S12） | batdata-mount 開機紀錄（`95-batman-storage:376,706`） | **今天** OSF=1 時寫 2000 年；**之後**寫 S00 的 `/etc` 下限 | 紀錄時間偏舊但不是 2000 | S12 | 新：OSF=1 開機後讀 boot-reasons |
| 任一 R 的時間跳動（R5 在 S12 往前跳、App 設時間） | `batpower`（`:74-109` 用 `date +%s` 算經過時間） | 時鐘一跳，算出的經過時間就錯一次 | 可能一次錯的電量估算 | 下一次寫入 | 待查：是否要改用 `/proc/uptime` |
| 任一 R | joinwatch、halow-status、logs | 時間只當裝飾（`joinwatch:15-17`） | — | — | 不需要 |
| 任一 R | uhttpd 自簽憑證（`uhttpd:59`） | #465 之後節點沒有 web server；**待確認 uhttpd 根本不跑** | — | — | 待確認 |

## Step 4 — 中斷表（初稿）

**App 送時間的 helper 程序**（暫定順序：寫 RTC → 設系統時鐘 → 存下限）：

| 做完哪一步 | 被中斷時留下什麼 | 下一次開機或下一次執行 |
|---|---|---|
| 尚未開始 | 無 | App 重送 |
| 寫完 RTC（OSF 清掉） | RTC 新、系統時鐘舊、下限舊 | 開機 S10 用新的 RTC → R3（下限 < RTC，S12 不動）✅ |
| 設完系統時鐘 | RTC 新、系統新、下限舊 | 同上 ✅ |
| 存完下限 | 全部新 | ✅ |

→ 先寫 RTC：任何一步中斷，結果都是「下次開機用新時間」，沒有「記成已完成但沒做」。faketime 的 save 本身是 tmp＋sync＋mv（`batman-faketime:33-37`）。中斷包括斷電、helper 被 TERM、provd 重啟；這個程序不留鎖、不留暫存檔（save 的 tmp 由下一次 save 覆蓋——**待確認**）。

**開機（S10–S12）**：只讀不寫（hctosys 只設系統時鐘），斷電後重來，不留任何東西。
**關機**：拿掉 K90 的 `hwclock -w` 之後，關機不寫 RTC，沒有中斷問題。

## Step 5 — 跨元件對話（初稿；原始碼事實來自 Batman-174 `853d7e31`，路徑相對 `feed/batman-prov/src`）

**不能掛在 `settings/set`**：它在執行中不套用，寫進 R 後重開（`node/sl3verbs.go:4-6,296-330`；`cmd/batman-provhelper/sl3.go:358-361` `batman-slot reboot`，5 s 後）。→ 新動詞照「不重開的擁有者指令」走：`maint/enter`（`node/maint.go:134-170`，執行中寫 RUNDIR 檔＋R 稽核紀錄，回 `{1: idle_s}`）。

**三條線**：App ─B5─ provd ─B6─ helper（root）─ kernel／DS3231（節點內，同一信任區）

| 線 | 限制（來源） |
|---|---|
| App | 先 `op/nonce` 再送簽章請求（`app/rust/bridge/src/api/owner.rs:1020-1033`）；斷線時標成「結果未知」（`owner.rs:968-970`） |
| provd（uid 471） | 只有 RoleOwner 可呼叫擁有者動詞（`provd/session.go:76-88,660-661`）；BLE 握手 20/min（`server.go:37`）、HTTP 10/min（`http.go:32`）；同時只有一個請求在 ops 上（`helper.go:212-214`）；訊息 8192 B（`frame.go:15`）；等 helper 最多 330 s（`server.go:24`） |
| helper（root） | 不信任 provd 的角色：信封類型必須等於 `ownerOpType[verb]`（`sl3verbs.go:140-141`）、節點要 Claimed／Member（`:143-145`）、`verifyOwnerOp` 驗 key 31 的簽章，nonce 綁 h、60 s（`node.go:279-298,583-624`）；試用槽→EBusy、verdict 非 valid→EState（`node.go:244-253`） |

**對話（正常）**：App `op/nonce` → provd → helper 發 nonce（60 s）→ App 送 `time/set {1: phone_unix_ms, 31: owner-op}`（簽章涵蓋 body 的雜湊，`proto/proto.go:85,95`）→ provd 轉 `time.set` → helper：驗簽、驗範圍、比對目前來源（V8）→ 寫 RTC（`ioctl RTC_SET_TIME`，backport 後清 OSF）→ `settimeofday` → `batman-faketime save --force` → 更新 V8 → 回 `{1: applied, 2: 之前的來源, 3: delta_ms}`。

**要畫的其他情況**：nonce 過期（Go `time.Time` 帶單調時鐘，`exp = now.Add(60s)` 比較走單調值 → settimeofday 不影響 nonce 到期；⚠️ 依 Go 文件推論，要用測試確認）；helper 忙（E_BUSY）；送到一半斷線（App 標「結果未知」，重送：同一時間再送一次是冪等的嗎？→ 要用 idem 或「差距小於 N 秒就不改」）；provd 重啟；**對方是惡意的**：已驗證的擁有者送很遠的未來或過去 → 只檢查範圍 [2025-01-01, 2035-01-01]（和 faketime 的 FLOOR／CEIL 一致），不擋方向；依 R41／R113／T-ND11(c)，不靠時鐘做安全判斷，所以接受、記稽核。

**時間來源給 App（節點 → App）**：目前 `info`／`status` 都沒有時鐘欄位（cddl:197-216,291-313）。新增一個欄位帶 V8（來源）與 RTC 狀態，App 才能判斷要不要送、要不要顯示「時間未知」（#502）。

- kernel ↔ DS3231（I2C）：同一個信任區（節點內），但 I2C-1 也接著 608B；H4 已量 1000 輪無干擾。

## 這次找到的問題

1. **F-1**：DS3231 失效時，S10 hctosys 把系統時鐘撥回 2000 年 → backport 上游 `a091e1ba3b68`。
2. **F-2**：K90 `hwclock -w` 把猜的時間寫進 RTC；backport 之後還會清 OSF → 拿掉 sysfixtime 的 `hwclock_save`（擁有者是 base-files，要用 firmware 補丁）。
3. **F-3**（C3）：下限被推到未來後，App 的正確時間在下次開機被 faketime 蓋掉 → App／NTP 寫入時，下限跟著 `--force`。
4. **F-4**：R2／R5 的使用者看不到「時間未知」→ 新增 V8 時間來源標記，App 顯示。
5. **F-5**（待查）：batpower 用牆上時鐘算經過時間，時鐘跳動會錯一次。
