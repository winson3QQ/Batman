# #174 RTC 開機還原＋App 給初始時間 — 追溯表

設計：[`174-rtc-boot-design-v5.md`](174-rtc-boot-design-v5.md)（2026-12-10 凍結）。狀態圖：[`174-rtc-states.svg`](174-rtc-states.svg)；階梯圖：[`174-rtc-ladders.mmd`](174-rtc-ladders.mmd)。
上一層：#174（#75 v2.0 成果二）。審查紀錄：#174 留言（v1–v5 五輪，擁有者決定 O1–O6）。

每一列：設計的一條規則、狀態轉移、失敗原因、介面契約、擁有權規則或安全宣稱 → 證明它的測試 → 負對照（在今天的 main `853d7e31`／今天的映像上應該 FAIL 的理由）。
**狀態欄：全部「未寫」**。依規定，測試先寫、先在今天的系統上跑出負對照，再寫產品程式。

測試位置（實作 PR 建立）：
- `tests/rtc174/*.sh`：busybox 腳本測試（batclock、timesrc、faketime、sysfixtime）。在 CI 用 busybox 1.36.1 跑，裝置上再跑一次。
- `feed/batman-prov/src/cmd/batman-provhelper/timeset_test.go`、`node/*_test.go`：helper `time.set` 與閘門表。
- `app/rust/bridge/src/api/owner.rs` 測試：App 自動送規則。
- `scripts/daily-validation.sh` `bchk_174*`：47ee（有 DS3231）與晶片節點 6c89（沒有 RTC）上的裝置測試。
- `firmware`：build 斷言腳本（kernel `.config`）。

## 1. 狀態與轉移（§11）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| S1 | TB → T3：有效 RTC（OSF=0、`since_epoch` ≥ BUILD）開機由 hctosys 設時鐘，S12 不推下限 | T1（47ee 冷開機，`date` 與 RTC 差 < 2 s，`faketime-restore=unchanged`） | 今天的映像沒有 `rtc0` → 時鐘＝下限 | 未寫 |
| S2 | TB → T1：OSF=1 不採用 | T2（bench 設 OSF=1 後冷開機：`hctosys=0`、時鐘 ≥ 下限） | 沒有 backport 的 kernel → 時鐘被撥回 2000 | 未寫 |
| S3 | TB → T1：RTC 早於 BUILD → `present-stale`、時鐘＝BUILD（O6） | T33（bench 把 RTC 設到 2024，含 `rtc0` 在 S00 前已存在的情況） | 沒有 O6 → 時鐘被撥回 2024 | 未寫 |
| S4 | TB → T1：沒有 RTC → `absent`，開機時間不變 | T4（晶片節點 6c89、Pi 3A+；開機到 S13 的時間與今天相差 < 2 s） | —（行為保留；記錄今天的開機時間當基準） | 未寫 |
| S5 | T1／T3 → T4：`time/set` 寫 RTC→時鐘→下限→V8 | T5 | 今天沒有 `time/set` → unknown type | 未寫 |
| S6 | → T6：沒有 RTC 或寫失敗 → `rtc=failed`，再送會真的寫 | T5（注入 `EBUSY`） | 同上 | 未寫 |
| S7 | T4 冪等：系統時鐘、RTC 都在 2 s 內且 rtc ok 且 NTP 已關 → 不寫 | T5（連送兩次，第二次 `applied=false`、p6 log 沒有新行） | 同上 | 未寫 |
| S8 | NTP 只改系統時鐘，不是轉移（手機校正前） | T8（本地 NTP 伺服器給 +1 天：RTC 不動） | 今天 SYSTOHC 開著 → 見 X1 | 未寫 |
| S9 | 任一 T → OFF：關機不寫 RTC | T3（正常關機前後讀 RTC） | 原版 sysfixtime K90 會 `hwclock -w` | 未寫 |
| S10 | V9 設定後 NTP 不起；恢復原廠清 V9，第一次開機 NTP 就回來 | T27、T32 | 今天沒有 V9 → ntpd 一直跑 | 未寫 |

## 2. 迴圈與上限（§11）

| 列 | 迴圈 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| C1 | RTC 失效 → App 自動送寫 RTC 清 OSF | T9＋T2 | — | 未寫 |
| C3 | 下限在未來 → `--force` 修正 | T5（先把下限設到 +1 年） | 今天沒有 `time/set` | 未寫 |
| C7 | faketime save 與 `--force` 競爭 → 鎖 | T25b（`run` 拿著 `faketime.lock` 時送 `time/set` → `floor_saved=false`，5 s 內回覆） | 今天沒有鎖 | 未寫 |
| C8 | 電池座空著 → 每次登入一次 | T18 | — | 未寫 |
| C9 | 假 NTP 只到手機第一次校正 | T29 | v3 規則：下限蓋過 RTC | 未寫 |
| C12 | 標記名稱被佔住 → 先刪再建 | T15c（p6 `state/time-phone-set` 預先是目錄或 symlink） | 沒有 `unlinkat` → 每次登入重送 | 未寫 |

## 3. 失敗原因與分類

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| F1 | batclock：兩次讀失敗 → `absent`；欄位不合法兩次 → `probe-failed`；合法 → `new_device`；`new_device` 失敗兩次 → `probe-failed` | `tests/rtc174/batclock.sh`（fake i2ctransfer：NACK、EREMOTEIO、壞欄位、好欄位）；T18（電池拔掉冷開機 ×5） | 今天沒有 batclock | 未寫 |
| F2 | 判定表每一列（含 `*-stale`、`build`、缺檔、不認得） | `tests/rtc174/timesrc-boot.sh` T19 每列一例 | 今天沒有 timesrc | 未寫 |
| F3 | `time/set` 拒絕：非擁有者、F1、F5、試用、恢復中、範圍外（< BUILD、≥ CEIL）、鎖忙 | T6；`timeset_test.go` | 今天 unknown type | 未寫 |
| F4 | 閘門表都有 `time.set`（knownTypes、allowed、forward、rVerbs、dispatchR、ownerOpType、stateChanging） | 照 `reset_test.go:51-55` 的「每張表都有」測試 | 缺一張 → 測試 FAIL | 未寫 |
| F5 | helper 鎖 5 s 拿不到 → `EBusy`，不寫 | `timeset_test.go`（另一個 fd 先鎖住） | — | 未寫 |
| F6 | p6 沒掛上 → `logged=false`、`floor_saved=false`、鍵 7 `runtime` | T5（卸載 p6） | — | 未寫 |

## 4. 介面契約（§6）

| 列 | 介面 | 讀者的測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| I1 | `RUNDIR/rtc` 六個值 → timesrc、helper、faketime | `timesrc-boot.sh`、`faketime-restore.sh`、`timeset_test.go`；缺檔 → faketime 當無效（fail-closed） | — | 未寫 |
| I2 | `RUNDIR/faketime-restore` → timesrc | `timesrc-boot.sh` | — | 未寫 |
| I3 | V8 `RUNDIR/time` → helper status 鍵 14 | T13（`status_test`：缺、壞、各值） | 今天 status 沒有鍵 14 | 未寫 |
| I4 | `RUNDIR/ntp` → 鍵 14 欄 5 | T13 | 同上 | 未寫 |
| I5 | timesrc `--locked` fd 3：`-ef`＋`flock -n 3` | T25（對的 fd 成功；沒帶、別的檔、沒鎖住 → exit 2、不寫）在 busybox 1.36.1 上 | — | 未寫 |
| I6 | 鍵 14 → App（舊 App 忽略未知鍵；新 App 自動送規則） | T9（owner.rs 測試：每個條件一例、`ntp=on`、RTT > 2 s 重來、舊節點） | 今天 App 不送 | 未寫 |
| I7 | `time/set` 請求／回覆七欄 | T5、T9 | — | 未寫 |
| I8 | faketime 不讀環境變數 | T20（`FAKETIME_FLOOR=1`、`FAKETIME_CEIL=…` 設在環境：下限不往回） | 今天的 faketime 會往回 | 未寫 |
| I9 | `system.ntp.enabled` ← timesrc；`/tmp/.uci/system` 非空不 commit | T27；`tests/rtc174/ntp-off.sh`（先 `uci set system.x=y` 不 commit） | 沒有檢查 → 別人的變更被一起 commit | 未寫 |
| I10 | p6 `state/time-phone-set` 存在的定義（p6 掛載點＋一般檔），helper 與 timesrc 一致 | `timeset_test.go`＋`timesrc-boot.sh` 同一組情境（一般檔、symlink、目錄、FIFO、沒掛上） | — | 未寫 |
| I11 | `bchk_174` 新斷言（開機事實） | `daily-validation.sh` 在 47ee 與 6c89 上跑 | 今天的 `bchk_174` 斷言「≥ 下限」 | 未寫 |

## 5. 擁有權（§5、§5.1）

| 列 | 規則 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| O1 | 執行期寫 RTC 的只有 helper | T30（SYSTOHC 關）、T8（NTP 不寫） | 見 X1 | 未寫 |
| O2 | `system.ntp.enabled` 只有 timesrc 寫；手改下次開機蓋回 | T27（手改成 1 後重開 → 0） | — | 未寫 |
| O3 | V8 只有 timesrc 寫 | T25 | — | 未寫 |
| O4 | 鎖順序 `time.lock` → `faketime.lock`；faketime 不拿 `time.lock` | `tests/rtc174/faketime-save.sh`（grep 加執行：faketime 只開 `faketime.lock`） | — | 未寫 |

## 6. 安全宣稱（§17、§18）

| 列 | 宣稱 | 負向測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| X1 | kernel 不會把 NTP 時間寫進 RTC（O4） | build 斷言（`.config` 沒有 `CONFIG_RTC_SYSTOHC=y`）；T30（47ee 綁 `rtc0`、ntpd 開、RTC 不被拉到系統時鐘） | 今天 `.config:5069`＝`y` → 斷言 FAIL；T30 在今天的 kernel 上 RTC 被拉動（待量，漂移 run3 結束後） | 未寫 |
| X2 | 非擁有者送不了 `time/set` | T6、T16（重放） | — | 未寫 |
| X3 | 非 root 碰不到 `/dev/rtc0`、`/dev/i2c-1`、RUNDIR、p6 `state/` | T15（以 nobody 執行） | — | 未寫 |
| X4 | 容器拿不到 `/dev/rtc0`、`SYS_TIME` | T15（`docker inspect`） | — | 未寫 |
| X5 | p6 `log/time.log` 是 symlink → 拒寫、目標不變 | T15b | 沒有 `O_NOFOLLOW` → 寫到目標 | 未寫 |
| X6 | 被攻破的 provd 壓住 nonce → App 丟掉 | T9（注入 3 s 延遲） | 沒有 RTT 檢查 → 送出舊時間 | 未寫 |
| X7 | 假 NTP（手機校正前）不會讓有效 RTC 節點重開後時間錯 | T29（本地 NTP +2 天、等下限存檔、斷 NTP 重開） | v3 規則：被下限蓋過 | 未寫 |
| X8 | p6 稽核 fail-open（R41） | T5（p6 卸載：時間照設、`logged=false`） | — | 未寫 |

## 7. 生命週期（§8）

| 列 | 路徑 | 測試 | 狀態 |
|---|---|---|---|
| L1 | 第一次開機、認領 | T1、T9、T27 | 未寫 |
| L2 | OTA 升級（舊卡） | T22 | 未寫 |
| L3 | 回滾／降版 | T14 | 未寫 |
| L4 | 當機（寫完 RTC 後殺 helper） | T7 | 未寫 |
| L5 | 斷電保持 | T12（H3 已做：11 min、5h53m） | ✅ 硬體段已量 |
| L6 | 依賴不服務（helper、ntpd、faketime 鎖、I2C） | T23 | 未寫 |
| L7 | 恢復原廠 | T28、T32 | 未寫 |
| L8 | 平台：Pi 4 有／沒 RTC、Pi 3A+ | T4 | 未寫 |
| L9 | I2C-1 被 DS3231 拉住時 608B | T24（bench） | 未寫 |
| L10 | RTC 無效＋NTP 關（O5） | T31 | 未寫 |
| L11 | OTS 在跑時 ±1 年校正 | T17 | 未寫 |
| L12 | 新 overlay 的第一次開機（OTA 後新槽、新卡）：batdata-mount 在 S10 的 uci-defaults 裡就跑（`95-batman-storage` 第 5 步），開機紀錄要在 RTC 設好時鐘之後才寫（§22-5） | `batclock-174` B12、B13（離線）；T34（真機） | 離線 ✅；真機未跑 |

## 8. 不在本次範圍（理由）

| 項目 | 理由 |
|---|---|
| NTP／GPS 寫 RTC、驗證 NTP | 擁有者決定交 #90（chrony-nts） |
| 手機時間本身的正確性 | 擁有者接受（O2；threat model §10-18） |
| HAT v2 RV-3028 的失效旗標行為（A23） | 硬體還沒有；HAT v2 上做 |
| T26 DS3231 讀 0x13 的行為 | 只記錄，不判斷（設計不再依賴） |

## 9. 實作進度（2026-12-10，分支 `feat/174-rtc`；firmware `feat/174-rtc`）

離線測試都已寫好，並在今天的 main（`85981b4d`）上跑出負對照，再寫產品碼讓它們通過。真機結果見 §10。

| 測試檔 | 涵蓋的列 | main 上（負對照） | 實作後 |
|---|---|---|---|
| `tests/rtc174/harness-174.sh`（harness 自我測試：節點沒有的 applet、busybox flock 只有 `-sxnu`、fake 優先） | 測試環境本身 | — | 8／8 |
| `tests/rtc174/faketime-174.sh` | I1、I2、I8（T20）、C7、S1–S3 離線部分、O1／O6 | 17 FAIL／4 ok（ok＝既有行為；E1 證實環境變數能讓下限往回） | 21／21 |
| `tests/rtc174/timesrc-174.sh` | F2（T19）、I5（T25）、I9、I10、S10（T27 離線、T32）、O2、O3 | 沒有腳本 → FAIL | 41／41 |
| `tests/rtc174/batclock-174.sh` | F1、S3（T33 離線）、I1 寫入端、L12（B12、B13） | 沒有腳本 → FAIL；B12／B13 在修正前 5 FAIL（同一次開機跑兩次 → `other-rtc`／`other-stale` 並再設一次時鐘；第 5 步沒有 batclock） | 17／17 |
| `node/timeset_test.go`（13） | S5–S7、F3–F6、X2、X8、I3、I4、F4 閘門表 | 編不過（`TimeOps` 不存在） | 13／13 |
| `provd/timeset_test.go` | F4（provd 表）、X2、I7 | unknown type | 1／1 |
| `cmd/batman-provhelper/timeops_test.go`（6；含真 busybox 跑 timesrc 經 fd 3 的整合 T25） | I5、I10、X5、C12、O3 | 編不過 | 6／6 |
| `cmd/batman-provhelper/reset_test.go`（擴充） | L7（恢復原廠清 `time-phone-set`） | 4 FAIL | 全過 |
| `app/rust/bridge/src/api/clock_tests.rs`（7）＋ `owner.rs` `time_set_tests`（3） | I6、I7、X6；回覆文字（真機發現，見 §10） | `clock` 模組不存在 → 編不過；第 7 項在 `d27903cb` 之前的程式上失敗 | 10／10 |
| `app/test/flows/time_set_test.dart`（2） | I6（自動送一次、不新鮮不送） | `TimeAuto` 不存在 | 2／2 |
| firmware `scripts/test-sysfixtime-174.sh` | S9（T3 離線）、O6 | 3 FAIL／2 ok | 5／5 |
| firmware `scripts/check-kernel-rtc.sh`（build 斷言） | X1（O4） | FAIL：`CONFIG_RTC_SYSTOHC=y`、沒有 backport | build 11 通過；翻 SYSTOHC 的 wbox build 被擋（T30 負對照另用 gate 修改過的副本） |

既有測試的回歸：Go 全套、bridge 121、Flutter 2407、protocol vectors 271、`s5-lock-lint`、`lint-install(-mode)`、`check-tmp-trust` 都已重跑（結果附在 PR）。

實作時發現、已修的介面差異（設計文字未改，記在這裡）：
- provd 對 owner-op 的回覆預設只轉送鍵 4–7（`withSL3`），`time/set` 的 1–7 要整個轉送 → `session.go` 加 `case "time/set"`（`provd/timeset_test.go` 抓到）。
- `/tmp/.uci` 只在它是 root 0700 目錄時才讀，其他一律當成「有別人的暫存變更」而拒絕（照 halow-setkey／helper 的既有規則；`check-tmp-trust` 抓到）。
- faketime 的鎖改用 fd 7（fd 9 是 slot lock 的慣例；`s5-lock-lint` 抓到）。

離線部分當時還沒做的 backport、`--update-lock`、build 都已完成（build 11，見 §10）。

## 10. 真機結果（47ee：Pi 4＋DS3231＋608B，build 11 `2.0.2-wsl.11+45773a5.fw64f5897.bench`，2026-12-10／11；2026-12-11／12 補跑在 build 14 `2.0.2-wsl.14+e40168c` 與 build 15 `2.0.2-wsl.15+73ca7ed`）

證據都在 #174 留言（下表「留言」欄是留言編號的後四碼：…0632＝7600950632）；bench 原始紀錄在私有 bench 資料夾。需要斷電、第二個槽、本機 NTP 或改開機分割區的項目，做法在 `tests/rtc174/bench/README.md`；其餘進了 `daily-validation`（`rtc-local-174`、`ntp-switch-174`、`timeset-owner-174`、`timeset-kill-174`、`faketime-174`）。這五個 suite：`faketime-174`、`ntp-switch-174`、`rtc-local-174` 在 build 15 雙節點（47ee＋6c89）PASS（…4385）；`timeset-owner-174`、`timeset-kill-174` 用 build 11 的結果（擁有者 2026-12-12 接受：build 11→15 的 time/set 程式沒有改動）。全套 DV 只在 MVP 完成時跑（擁有者 2026-12-12）。

| 列 | 結果 | 負對照／翻轉 | 留言 | 缺 |
|---|---|---|---|---|
| T1 有效 RTC 冷開機 | ✅；build 14 再冷開機 ×3（Shelly 斷電 20 s）：`hctosys=1`、`source=rtc`、與主機差 −3／−2／−2 s | — | 狀態塊、…7340 | — |
| T2 OSF=1 不採用 | ✅ EOSC＋斷電設出 OSF：`hctosys=0`、`source=floor rtc=invalid` | 同映像只翻 OSF：採用 RTC；無 backport 的 `rtc-ds1307`（832 反向，同一棵 kernel 樹，build 15）：OSF=1 仍 `hctosys=1`、時鐘＝慢 12 h 的 RTC | …7252、…0093 | — |
| T3 關機不寫 RTC | ✅（由 T29 紀錄：系統時鐘快 2 天時 reboot，RTC 不變） | — | …3472 | 不是專門跑的 |
| T5 `time/set` 接受 | ✅ App 自動送、p6 log、下限、V8、NTP 關；RTC `EBUSY`（由 T23）；p6 卸載（`umount -l`）：時鐘照設、`logged=false`、overlay 沒被寫 | — | …7310、…8209、…7340 | — |
| T8 NTP 改時鐘、RTC 不動 | ✅（T29、T30 紀錄） | T30 | …3472 | — |
| T9 App 自動送條件 | ✅ NTP 開、差 >120 s、RTC 無效 → 送；一致 → 不送；舊節點（6c89 wsl.10，沒有鍵 14）→ 不送、不顯示時間；舊節點按手動按鈕 → 「不支援」（真機） | 修正前的 App 顯示「code 2」 | …7310、…6532 | 來回 > 2 s 只有單元測試：節點上注入不了（沒有 `/proc/<pid>/io`、busybox `sleep` 只收整數秒，長時間 SIGSTOP 會讓每個 helper 回答都變慢） |
| T11 OSF 保持 | ✅（T31 對照組：warm reboot 後仍 0x88） | — | …3472 | — |
| T13 status 鍵 14 | ✅ App 讀到並顯示 | — | …7310 | — |
| T14 回滾到 build 9 | ✅ 舊映像無 rtc0、時鐘＝下限；hold-commit、902 s 自動退回，回 B 後正常 | — | …7310 | — |
| T15 X3 非 root | ✅ 20/20（`rtc-local-174`）；X4：OTS 5 個容器 `Privileged=false`、`CapDrop=[ALL]`、無 device、CapEff=0、看不到 rtc、`date -s` rc=1；T15b：`time.log` 是 symlink → 拒寫（ELOOP）、目標不變、`logged=false`；T15c：標記名被目錄／symlink 佔 → 換成一般檔、目標不變 | 正向對照：nobody 能寫 `/tmp`；主機 `SYS_TIME=1`、`date -s` rc=0 | …3472、…7340 | — |
| T17 OTS ±1 年 | ✅ OTS 在 47ee 跑：−1 年、+1 年兩向，App 顯示憑證提示並校正回來；容器沒重啟（StartedAt 不變、restarts=0）、DB／MQ 健康 | — | …7310、…7340 | — |
| T20 faketime 不讀環境變數 | ✅ | 離線 E1（舊 faketime 會往回） | …3472 | 真機負對照 |
| T23 依賴不服務 | 部分：faketime 鎖忙 → `floor=false`、4 s | — | …7310 | helper 不服務、I2C 被佔 |
| T24 I2C 被拉住時 608B | ✅ 讀取中斷電 ×10 全過 | — | …7310 | 風險未重現（依設計不加 SCL 脈衝） |
| T25 timesrc fd 3 | ✅ 四種拒絕＋正向 | — | …3472 | — |
| T26 0x13 行為 | 記錄：寫指標 0x13 → NACK；連讀過 0x12 繞回 0x00 | — | …5294 | — |
| T27 NTP 開關 | ✅ 節點部分（`ntp-switch-174`）＋App 第一次校正後 ntpd 停；OTA 後仍關：App 軟體更新 build 14→15 後 `ntp.enabled=0`、ntpd 沒跑、標記保留、`RUNDIR/ntp=off` | 正向對照：手改 1＋reload → ntpd 起 | …3472、…7310、…2044 | — |
| T29 假 NTP +2 天 | ✅ 有效 RTC 重開回 RTC；build 15 再做（下限 +2 天、重開）：`unchanged`、時鐘＝RTC | v3 規則（白箱拿掉 `rtc_valid` 那行）：`advanced`、時鐘 +2 天 | …5294、…0093 | — |
| T30 kernel 不寫 RTC | ✅ | SYSTOHC=y 的 wbox kernel 約 2 s 內把 RTC 拉回 | …7820 | — |
| T31 RTC 無效＋NTP 關 | ✅ 節點＋App 半 | 只拿掉標記 → NTP 修正時鐘 | …5294、…7310 | — |
| T33 RTC 早於 BUILD | ✅ 主情境＋變體（`other-rtc`／`other-stale`） | — | …3472、…7310 | — |
| T34 新映像第一次開機的紀錄時間 | ✅ 修正（#530）在 build 14：時間戳 `20261211-215458`＝RTC 時間、`RUNDIR/rtc=present` 寫於約 23 s 且 S11 後未改寫；發現（修正前，build 13）：boot 5a3f5f53 的 boot-reasons／ota-trace 是 `20261211-000010`（build 日期＋10 s），batdata-mount 20.66 s、RTC 21.65 s 才設時鐘；下一次開機正常；#532 後（wsl.18 首次開機）logread 直接看到 S10 `batclock: rtc: present`（25.02 s，早於 batdata-mount 25.10 s）與 S11 `batclock: boot: already ran this boot`（26.26 s） | 負對照：build 15（修正前）sysupgrade 與 App OTA 各一次，`20261211-000010`、`20261211-000014` | …7340、…2044 | — |
| T6 拒絕 | ✅ 未認領（22）、別的金鑰（3）、沒有 owner-op（20）、早於 BUILD（20，時鐘不變）（`timeset-owner-174`）；試用槽 → helper EBusy 7／協定 E_BUSY（`t22-ota-174`）；F5、恢復中 → 22；鎖忙 → 7 | 正向對照：擁有者送 → applied；commit 後同一節點 → 接受 | …6957、…6593、…8209 | — |
| T10 nonce 與時鐘 | ✅ nonce 後、送出前把時鐘撥快 1 h：`delta_ms=-3599048`，節點對 PC 的偏移前後都是 14 s（單調時鐘） | 判斷本身有區辨力：牆上時鐘的實作會得 delta≈0、節點留在 +1 h | …6957 | — |
| T16 重放 | ✅ 同一份 envelope 第二次被拒（3） | 第一次被接受 | …6957 | — |
| T28 恢復原廠留 RTC／下限 | ✅ App 恢復原廠：RTC 正確、下限只往前、`time.log` 與標記清掉 | — | …6957 | — |
| T32 恢復後第一次開機 NTP 回來 | ✅ `enabled=1`、ntpd 在跑、`ntp=on` | 前狀態：標記在、NTP off | …6957 | — |
| T7 寫完 RTC 後中斷 | ✅ 看門程式在 `batman-faketime save` 出現時 SIGKILL helper；下次開機 +301 s（RTC 的新時間）、`source=rtc rtc=ok`、NTP 仍開、無標記、log 只有 requested（`timeset-kill-174`） | 送的是 +300 s：沒寫進 RTC 的話會是 +0 | …6593 | — |
| T22 舊卡 OTA | ✅ build 9（commit、已認領）→ build 11：DS3231 被綁定採用、舊下限檔讀得到、NTP 開、無標記（`tests/rtc174/bench/t22-ota-174.sh`）；App 軟體更新流程本身在 T27 走過（build 14→15） | — | …6593、…2044 | 「#174 之前的舊映像經 App 更新」沒跑：舊映像在現在的 p6 上會 hold-commit 並退回（T14），要整張卡重燒 |
| T23 helper 不服務 | ✅ 節點不被寫、App 約 2 分鐘後說「連不到」，helper 回來後自動送成功；rtc0 被別的程序佔住 → 時鐘照設、`rtc=failed`、RTC 不動，放開後 `rtc=ok` | — | …6593、…8209 | I2C 線路被拉低沒測（軟體碰不到）；App 的「再確認一次」會導向「可能已恢復出廠／移除」（#255 的流程，已告知） |
| T18 拔電池冷開機 ×5＋C8 | ✅ 5/5（1 次拔電池時意外斷電、4 次 Shelly）：每次 OSF=1 → `hctosys=0`、`source=floor rtc=invalid`、正常開機；App 每次登入校正一次（2680 s、70 s）（`tests/rtc174/bench/t18-nobat-174.sh`） | — | …1312 | 沒電池＋頻繁斷電時時鐘停在同一個下限（30 分鐘才存一次）：既有限制，記錄 |
| T4 沒有 RTC 的 Pi 4 | ✅ 6c89（晶片節點）試開 build 12（`--se`，main `75fa81ea`）：`absent`、`source=build rtc=none`、NTP 開、自動退回 | — | …2484 | 6c89 的下限被試開存成 2026-12-11（已告知 #255） |

真機發現、已修：App `time/set` 回覆的秒數被包在技術資訊標記裡，主訊息只剩「調整　秒」（`d27903cb`）；App 的拒絕原因錯誤碼手寫且對錯（3／12 交錯、7 沒有），改用 `batman_proto::flow`（`7eca877f`）；舊節點回 E_UNKNOWN_TYPE 2 時顯示「不支援」（`13aa82c8`）。
真機發現、擁有者已決定（2026-12-11）：假 NTP 汙染下限後時鐘停在未來、OSF=1 時 `RUNDIR/rtc` 仍寫 `present`、手改 NTP 後 `RUNDIR/ntp` 到重開才更新 → 不改程式，寫進設計 §22（#525）；#255 套用設定期間 `time/set` 的 E_BUSY 靜默重送 → 移到 #255。
真機發現（2026-12-11／12，未歸因，#254／#255 的 App 流程，已記在 #174 …2044）：接續一個跨過節點重開的舊更新流程時顯示「節點正在處理另一個更新」（code 7），重新選檔即正常；App 更新傳完後手機沒有自動連回原本的 Wi-Fi。
