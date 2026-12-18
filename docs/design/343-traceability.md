# #343 mesh PTT 追溯表（設計 v5，2026-12-17 凍結）

> 上一層：`343-mesh-ptt-design-v5.md`（凍結版）←#343←#75。審查紀錄（五輪）在私有紀錄。基準文件的變更：`255-threat-model.md`、`security-architecture.md`（#572 一起改），節點狀態圖在私有紀錄。
> 規則：每個狀態、轉移、失敗原因、介面契約、擁有權規則、安全主張，各佔一列，對到證明它的測項，或標「不在這一版」並寫理由。**沒有測項的列就是缺口**：要先把測項寫好，並在現有系統上記錄負對照，才寫產品程式。設計一改，先改這張表。
> 程式與測試在公開的 Batman（#572、#574）與 firmware 的 board patch 0018；審查紀錄與攻擊細節在私有紀錄。
> 狀態欄：⬜ 還沒寫；🧪 已寫，負對照已記錄；✅ 已在實作上通過。

## 1. 狀態（comms，§7.2）

| 列 | 內容 | 測項 | 負對照（在今天的系統或拿掉補丁） | 狀態 |
|---|---|---|---|---|
| ST-S0/S1 | 沒電；openmanetd 啟動中 | T1、T3 | 沒有補丁的映像：comms 是關的 | ⬜ |
| ST-S2 | `disabled`、`unsupported`、`invalid` | T16（unsupported 用單元測試）、T11b（`maxTxSeconds` 超出範圍 → 120） | 刪掉狀態檔 → INFO「unknown」 | ⬜ |
| ST-S3 | `waiting(原因)`，退避最多 60 秒 | T3、T6、T6b | 沒有 P3：一直停在錯誤 | ⬜ |
| ST-S3p | `backoff_panic`，10 分鐘 | T12 | 沒有 P3：整個程序倒掉 | ⬜ |
| ST-S4 | `up` 閒置 | T3、T4 | 拿掉 `batman_input` 那一行：收不到 | ⬜ |
| ST-S5 | 收聽中（floor 已鎖定） | T13 | 沒有 P2：聲音亂掉 | ⬜ |
| ST-S6 | 發射中 | T4、T5、T13 | — | ⬜ |
| ST-S7 | 逾時，還按著 | T11 | 沒有 P1：一直發 | ⬜ |
| ST-S9 | procd 放棄（重啟次數用完） | 不另寫測項：沿用既有的 procd 行為；halow-status 原有的檢查會顯示 | — | 不在這一版：這是上游既有行為，v5 沒有改它 |

## 2. 轉移（§7.2）

| 列 | 從 → 到 / 條件 | 測項 | 狀態 |
|---|---|---|---|
| TR-1 | S1 → S2（不支援、關、設定錯） | T16、T11b | ⬜ |
| TR-2 | S1 → S4 或 S3 | T3 | ⬜ |
| TR-3 | S3 → S4，或 S3 → S3（退避加倍） | T3、T6 | ⬜ |
| TR-4 | 10 分鐘內第 5 次 panic → S3p → 10 分鐘後 | T12（在播放回呼和 goroutine 裡各注入一次） | ⬜ |
| TR-5 | S4 → S5，S5 → S4（400 ms） | T13 | ⬜ |
| TR-6 | S5 收到別的 SSRC → 丟掉並計數 | T13 | ⬜ |
| TR-7 | S5 按下 PTT → 拒絕 | T13 | ⬜ |
| TR-8 | S4 → S6：要沒有逾時記號，而且已經看過一次放開 | T11c、T11d（R3-A2：讀初始狀態） | ⬜ |
| TR-9 | S6 收到別人的封包 → 撞頻音（每次發射一次） | T13 | ⬜ |
| TR-10 | S6 → S4（放開），S6 → S7（到上限），S7 → S4 | T11 | ⬜ |
| TR-11 | S4–S7 → S3（位址不見、介面不見、HID 錯誤、panic） | T15、T6b、T12 | ⬜ |
| TR-12 | 任何狀態 → S1（VLM 插拔、`bat0` up） | T6 | ⬜ |

## 3. 失敗原因（`waiting` 的原因）

| 列 | 原因 | 測項 | 狀態 |
|---|---|---|---|
| FR-no_iface | 沒入網，或在 F5 | T3 | ⬜ |
| FR-no_openvlm | 沒插 VLM；log 不能洗版 | T6 | ⬜ |
| FR-no_openvlm-false | 插著有 strap 的 VLM 卻停在 `no_openvlm`（2026-12-18 實機：sysfs symlink，firmware#55） | DV T17（#582）；`TestBatman343_DiscoverFollowsSysfsSymlinks` | ✅ 負對照：沒修的 openmanetd `FAIL T17 … [waiting/no_openvlm]`，修正版 PASS |
| FR-hid | HID 錯誤 | T6b | ⬜ |
| FR-listen | port 被佔（V4） | T9b（V4，見私有紀錄） | ⬜ |
| FR-panic | panic 太多 → S3p | T12 | ⬜ |
| FR-unsupported | CM4 | T16（單元測試） | ⬜ |

## 4. 介面契約（§5）

| 列 | 介面 | 另一側的讀者與測項 | 狀態 |
|---|---|---|---|
| IC-1 | `comms.maxTxSeconds` | comms：T11、T11b | ⬜ |
| IC-2 | 語音 RTP（PT 111，1..400 bytes） | comms：T4、T5、T13、T14 | ⬜ |
| IC-3 | `comms-status`（15 秒內更新過才算有效；不能是 symlink；0600、資料夾 0700，非 root 讀不到） | halow-status：T16；openmanetd 狀態檔測試（0600／0700）；DV T16 以 nobody 開檔被拒（#585） | ⬜ |
| IC-4 | halow-status 的 `voice` 檢查 | `node/status_test.go` 兩個案例（verdict 不變；鍵 15 帶 `voice`，超過 200 bytes 就截斷）；`tests/prov-p1/halow-status-txn.sh`；T16 | ⬜ |
| IC-5 | 鍵 15 的 `voice` 欄位 | App：**缺口**，由 #219 的 PR 補上（App 讀到並顯示）。節點端由 `node/status_test.go` 測；隊員的回覆裡不能有這個欄位（R3-B-D16-1） | ⬜（App 那一側：#219） |
| IC-6 | `batctl bbt -H` → 共用有線的提示 | halow-status：T25；單元測試：只有表頭、讀不到 → 不顯示提示 | ⬜ |
| IC-7 | `batman_fw_ok` 新增兩項 | `tests/463/fwcheck-463.sh`、`tests/w439/fwcheck-439.sh` 各加一個案例；T8 | ⬜ |
| IC-8 | `batman-comms.nft` 和 fw4 載入（ruleset-post，F24） | T21（`nft -c`，CI）、T22（節點上載入與規則數） | ⬜ |

## 5. 擁有權（§4）

| 列 | 規則 | 測項 | 狀態 |
|---|---|---|---|
| OW-1 | `config.yml` 只有既有的兩個寫入者，本設計不新增 | code review：P0–P7 裡沒有新的寫入；T18（A/B 更新後仍是開） | ⬜ |
| OW-2 | 監督狀態只由監督迴圈寫（atomic） | Go race 單元測試（CI） | ⬜ |
| OW-3 | 狀態檔只由 P4 寫；寫法是暫存檔加 rename | T16 加上中斷表 IT-1 | ⬜ |
| OW-4 | 三張 nft 表是 rom 檔，執行中沒有任何程式寫它們 | T22（`fw4 reload` 三次與重開機後，規則數不變） | ⬜ |
| OW-5 | `ALSA_CARD` 每一輪先清再設；openvlm 模式只有 `SelectOpenVLMCard` 寫（2026-12-18 起 mixer 與音效恢復都不寫，firmware#55） | `TestBatman343_MixerCardDetector`、`TestBatman343_RecoveryNeverDetectsCardInOpenVLMMode`（舊條件 FAIL）；T20b（普通 CM108 加 VLM，在重啟期間呼叫 mixer）仍要上機 | 🧪 單元測試 |
| OW-6 | 空中時間沒有單一擁有者；上限由量測定出 | T19（M1–M5）；✅ M4 已在 2026-12-17 通過（§12a） | ⬜（M4 已有） |

## 6. 生命週期（§6）與重開、等待（§6a）

| 列 | 路徑 | 測項 | 狀態 |
|---|---|---|---|
| LC-1 | 安裝、首次開機 | T1 | ⬜ |
| LC-2 | 開機、在同一次開機裡入網、重開（60 秒內 `up`） | T3 | ⬜ |
| LC-3 | 位址重選（5 秒內恢復） | T15 | ⬜ |
| LC-4 | A/B 更新、退回、降版 | T18 | ⬜ |
| LC-5 | autocommit 沒看到兩張新表 → 不提交 | T8 | ⬜ |
| LC-6 | comms 失敗、panic | T12 | ⬜ |
| LC-6b | 停止 comms（結束一輪、SIGTERM）不會 stack overflow（2026-12-18 實機，firmware#55） | `TestBatman343_StartHardwareAudioDoesNotCallItsOwnResult`、`TestBatman343_AudioCleanupRunsOnce`；節點上語音 up 後停止 | ✅ 負對照：沒修的 7 秒、procd SIGKILL；修正版 2 秒乾淨結束 |
| LC-7 | fw4 重啟 | T21、T22 | ⬜ |
| LC-8 | VLM 重啟；重啟後要先放開才能再發射 | T6、T11c | ⬜ |
| LC-9 | HaLow 卡住、無線電靜默 | T10 | ⬜ |
| LC-10 | HID 不回應 | T6b | ⬜ |
| LC-11 | 多台共用有線網路（D21） | T25（要第三台節點，節點 C 要不要換新卡由擁有者決定） | ⬜ |
| LC-12 | CM4 | T16（單元測試）；CM4 映像出現時再上機（#413） | 只有部分在這一版：CM4 映像還沒有 |
| LC-13 | 斷電、恢復出廠 | 沒有持久的東西：用 IT-2 確認 | ⬜ |
| LC-14 | 按下 PTT 到送出 ≤ 400 ms（單跳） | M5（T19） | ⬜ |
| LC-15 | 上游 openmanetd 升級時，補丁要重新套用並檢查（R3-B2） | `check-board-patches.sh` 加上 Batman-Witness | ⬜ |
| LC-16 | mesh 換金鑰時，以及 USB 音效活著但不送音框（R3-B2） | T5b（新增：換金鑰的那段時間和之後都能通話）、T6c（新增：注入「音效裝置不送音框」→ 狀態看得到） | ⬜ |

## 7. 依賴元件在每個狀態做什麼（§8）

| 列 | 狀態 × 依賴者 | 測項 | 狀態 |
|---|---|---|---|
| DP-1 | S2 unsupported × 本機 | T16 | ⬜ |
| DP-2 | S3 × 中繼節點、VLM 使用者 | T3、T6 | ⬜ |
| DP-3 | S3p × VLM 使用者 | T12 | ⬜ |
| DP-4 | S5 × 本機使用者；S5（有心人）× 全隊 | T13、T14b（記錄 V1 的現況） | ⬜ |
| DP-5 | S6 × 第二個講話者、HaLow 通道 | T13、T19 | ⬜ |
| DP-6 | S7 × 講話者 | T11 | ⬜ |
| DP-7 | 共用有線 × 那幾台節點的使用者 | T25 | ⬜ |
| DP-8 | 任何狀態 × `eth0`、手機 AP 上的裝置 | T7；其餘＝V7（D22 接受） | 本機 ✅／其餘已接受 |
| DP-9 | `batman_comms` 沒載入 × 手機 AP、`eth0`（fail-open → WARN、不提交） | T8 | ⬜ |
| DP-10 | 擁有者看到什麼：v2.1 的客戶版看不到 `voice` | 不在這一版：App 的畫面在 #219 | — |

## 8. 中斷表（§9）

| 列 | 中斷 | 測項 | 狀態 |
|---|---|---|---|
| IT-1 | P4 在 rename 之前被中斷 | 單元測試：留下暫存檔，下一次覆蓋；讀的一方不會讀到暫存檔 | ⬜ |
| IT-2 | 監督的一輪被 TERM、INT、HUP、PIPE，或斷電 | T11c（重啟）；斷電後重開 → 正常 `up`，沒有要清的東西 | ⬜ |
| IT-3 | openmanetd 寫 `config.yml` 寫到一半（既有） | 不在這一版：既有風險，建議上游改；v5 沒有新增寫入 | — |

## 9. 安全主張（§14、§14a）

| 列 | 主張 | 測項（負向） | 狀態 |
|---|---|---|---|
| SC-1 | （D22 收窄）網路線、手機 AP 送不進**本機的 comms**，本機語音也不從這兩個口送出；沒有開關（D19）。其餘範圍＝V7（見私有紀錄），擁有者已接受 | T7 本機部分：✅ 實機 2026-12-17（eth0 進來 20 個全擋於 bridge input；節點 A 往 AP 的那份擋於 bridge output）；其餘：記錄現況（見私有紀錄） | ✅（本機）／已接受（其餘） |
| SC-2 | 非 root 送不出語音（B15） | T9 | ⬜ |
| SC-3 | 格式錯的封包不會讓頻道變忙（P6） | T14 | ⬜ |
| SC-4 | 大小與速率上限（只防意外，R103） | T14；數值依 T4、T13 校正 | ⬜ |
| SC-5 | 表沒載入：WARN、不提交、DV FAIL | T8 | ⬜ |
| SC-6 | 狀態檔：要是 root 擁有，不能是 symlink | T16 | ⬜ |
| SC-7 | 鍵 15 的 `voice` 只在擁有者的回覆裡 | `node/status_test.go`（R3-B-D16-1） | ⬜ |
| SC-8 | `/tmp/bat-hosts`：讀之前檢查擁有者，名稱先清理（R3-A5） | 單元測試：擁有者不是 root、名稱帶控制字元 → 不使用 | ⬜ |
| SC-9 | 無線電靜默時不會發射 | T10 | ⬜ |
| SC-V1 | V1（已接受；描述見私有紀錄） | T14b 記錄現況，不判 PASS 或 FAIL | 已接受，只記錄 |
| SC-V2 | V2（已接受；描述見私有紀錄） | 實作 PR 的映像要用 `opkg` 讀一次版本 | 已接受 |
| SC-V3 | V3（已接受；描述見私有紀錄） | 沿用既有行為 | 已接受 |
| SC-V4 | V4（已接受；描述見私有紀錄） | 見私有紀錄 | 已接受，只確認看得到 |
| SC-V5 | V5（已接受；描述見私有紀錄） | — | 已接受；加密在 #52 |
| SC-V6 | V6（已接受；描述見私有紀錄） | 見私有紀錄 | 已接受，只確認範圍 |

## 10. 實作細節清單（§16）裡要另外加的測項

| 列 | 項目 | 測項 | 狀態 |
|---|---|---|---|
| ID-1 | R3-A9：P7 要放在 P2 之前 | 單元測試：發射中收到別人的封包 → 先響撞頻音，再丟掉 | ⬜ |
| ID-2 | R3-B-D16-2：`voice` 只有一個合併的檢查，提示放在「最近的講話者」之後 | `halow-status-txn.sh` 加上截斷案例 | ⬜ |
| ID-3 | `playbackLatencyMs: 20` 會不會欠載、爆音 | T13、M5 加上聽感記錄 | ⬜ |
| ID-4 | 掉包時 floor 會不會提早放掉（400 ms） | M4 已過（0% 掉包），所以先不調；T13 再看 | ⬜ |
| ID-5 | 帶 VLAN 標記的封包不會被過濾（和 #463 相同） | T7b（新增：在 `eth0` 送帶 VLAN 標記的語音 → 記錄現況） | ⬜ |
| ID-6 | T22 的 `fw-badinclude` 只在 wbox 映像上做，而且要擁有者同意 | T22 的執行前檢查 | ⬜ |
| ID-7 | 實驗台：跑 T4、T5、T13 前先拔掉一台的網路線 | 每個測項的前置檢查：`batctl bbt -H` 沒有任何一行，否則 FAIL | ⬜ |

## 11. 測項進度（2026-12-17，實作前）

公開的 Batman 分支 `feat/343-ptt`（draft PR winson3QQ/Batman#572，commit `86ff6b44`），以及 openmanetd 的測試（之後隨 firmware 的 board patch 0018 放進 `901-batman-343-comms.patch`）。

| 測試檔 | 涵蓋的列 | 負對照 |
|---|---|---|
| `tests/343/comms-filter-343.sh` | SC-1、SC-2、SC-4、DP-8、T7、T9（CI 部分） | 等 #572 的 CI（需要 bridge family） |
| `tests/343/fwcheck-343.sh` | IC-7、IC-8（T21）、SC-5、LC-5（CI 部分） | 等 #572 的 CI |
| `tests/343/halow-status-voice-343.sh` | IC-3、IC-6（單元）、SC-6、SC-8、ID-2、T16（CI 部分） | ✅ main `2eab44dd`：23 項中 21 FAIL；「verdict 不變」本來就成立 |
| `node/status_test.go` `TestStatusVoiceLine` | IC-4、IC-5（節點端）、SC-7 | ✅ main `2eab44dd`：FAIL |
| `internal/comms/batman343_tx_test.go` | IC-1、ST-S7、TR-8、TR-10、LC-8、T11、T11b、T11c、T11d（單元） | ⚠️ 1.3.10 上是編譯失敗（新函式不存在）；行為的負對照等實作後用翻轉測試補 |
| `internal/comms/batman343_rx_test.go` | IC-2、SC-3、ST-S5、TR-5、TR-6、TR-9、ID-1、T13、T14（單元） | ⚠️ 同上 |
| `internal/comms/batman343_sup_test.go` | ST-S2、ST-S3、ST-S3p、TR-1..TR-4、FR-no_openvlm/no_iface/panic、OW-3、IT-1、T3、T6、T12（單元） | ⚠️ 同上；OW-2 要用 `-race` 跑 |
| `internal/comms/control/batman343_strap_test.go` | FR-no_openvlm、OW-5、T20、T20b（單元） | ⚠️ 同上 |

還沒寫：節點上的 DV suite（T1、T3、T16、T22、T8 的節點部分；要先進 main 的 harness PR，依 #290），兩台的 T4、T5、T13、T19，要 VLM 與擁有者在場的 T6、T10、T11、T13 聽感、M5，以及下面三項私有的。

### 私有測項

T9b、T14b 與 T25 的一個子項只在私有紀錄（擁有者 2026-12-17）。

## 12. 實機結果（2026-12-17，節點 A + 節點 B，`2.0.2-wsl.21` 換上 #343 檔案：openmanetd `c9ee9e64`（901 補丁）、#572 的 halow-status、fwcheck、batman-input.nft、batman-comms.nft）

| 測項 | 結果 | 數字 |
|---|---|---|
| DV `ptt-343`（T1、T8、T9、T16） | ✅ 兩台 24/24 PASS（換檔前同一套在 節點 A 是 FAIL：負對照） | （原始輸出在私有紀錄） |
| DV `ptt-fw-343`（T22、OW-4） | ✅ 節點 A：fw4 reload 三次，規則數 `[11 3]` 不變，fwcheck rc 0 | |
| T7 本機部分 | ✅ PC（eth0 側）送 20 個 → 兩台 bridge input 的「not bat0」各擋 20 個 | counter 0→20 |
| T7 其餘部分 | 已接受（V7、D22），數字見私有紀錄 | |
| T4（經 HaLow，節點 A 拔線） | ✅ 節點 A root 送 249 個 → 節點 B bat0 收到 249 個 | |
| T5 其餘部分 | 已接受（V7、D22），數字見私有紀錄 | |
| T9 端到端 | ✅ 節點 A 用 nobody 送 5 個 → non-root 規則算 5、節點 B bat0 收到 0 | |
| T25 部分（兩台） | ✅ 節點 A 拔線後 節點 B `bbt` 變 0 行，共用有線的提示消失 | |

更正：當天前幾次用 `timeout tcpdump` 抓封包的「0 個」不算數——節點沒有 `timeout`，tcpdump 根本沒跑；節點 A eth0 的自動恢復計時中途把線接回，那段的診斷也不採用。上表只用 eth0 確實關著時的乾淨重測。

## 13. 實機結果（2026-12-18，節點 A + 節點 B，build 27 卡片映像 `2.0.2-wsl.27+93c9767.fw4402ae3.bench`，擁有者在場）

兩台的 EEPROM 都是 2026-11-17，重燒卡片、重新認領、加入同一個網路；其中一台拔掉網路線（D21／F23）。原始輸出在私有紀錄。

| 測項 | 結果 |
|---|---|
| DV `ptt-343`、`ptt-fw-343` | ✅ 兩台 38 PASS / 0 FAIL（含 T16 0600／0700、T17） |
| T4、T5 雙向通話 | ✅ 擁有者兩邊都聽到「很清楚」；一個方向 522 送 522 收 |
| T11 | ✅ 第 120 秒停止，放開再按能講；120 秒內 12902 個封包掉 6 個。❌ 預警音擁有者判定「太小太不明顯」（提示音只有一個 20 ms 的音框，#343 清單） |
| T13 | ✅ 兩台都記到撞頻（collisions=4）。❌ 撞頻音擁有者沒聽到（同上） |
| T6 | ✅ 拔掉：`no_openvlm`，24 秒內 1 行 log；插回：自動恢復，擁有者聽得到 |
| T15 | ✅ 講話中換位址：聽的一方約 2 秒恢復（擁有者感覺 1～2 秒）。更正（2026-12-19）：這是聽的一方；換位址的那台若正在講，按住的 PTT 會被忽略，要放開再按（設計 v5 §P1「P3 重啟後要先放開」），見 §15 |
| #571 T12（晶片節點冷開機 5 次） | ✅ 5/5 valid、仍在網路、語音 up；`.ck-*` 測試檔每次都被清掉，晶片讀取沒有重試紀錄 |
| DV `ptt-mcast-343`（新，T4 自動化） | ✅ 兩個方向各 5/5 送到對方的 `bat0`；負對照：改從 `eth0` 送 → 兩個方向 0/5，FAIL |
| 共用有線網路（F23） | 兩台都接同一個交換器時互相聽不到，halow-status 有提示；拔掉一台的線後約 1 分鐘恢復（`docs/343-ptt-operations.md` §1） |

## 14. 提示音（設計 v5 P7 之後的勘誤，2026-12-18）

先寫測試、再寫程式。單元測試在 openmanetd 的 board patch 901（firmware repo），負對照是用舊的單一音框產生器跑同一組測試。

| 列 | 規格 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| TN-1 | 預警：3 個脈衝，每個 160 ms、間隔 100 ms，基頻 1000 Hz；在 `max − 10` 與 `max − 5` 秒各一次 | `TestBatman343WarnTonePattern`、`TestBatman343WarnTwice` | 舊產生器：1 個 20 ms 音框 → FAIL | ✅ firmware#59 |
| TN-2 | 超時：持續低音（基頻 200 Hz）一直排入，直到 PTTUp；PTT 已放開時不排入；這一輪結束時停 | `TestBatman343TimeoutToneUntilRelease`、`TestBatman343TimeoutToneStopsOnRoundEnd` | 舊程式只排入一次 → FAIL | ✅ firmware#59 |
| TN-3 | 撞頻：5 個脈衝，每個 80 ms、間隔 40 ms，1000／800 Hz 交替；每次發射一次 | `TestBatman343CollisionTonePattern` | 舊產生器 → FAIL | ✅ firmware#59 |
| TN-4 | 三種音都帶基頻以外的諧波（至少 3 個，到 4 kHz 以內） | `TestBatman343TonesHaveHarmonics` | 純正弦 → FAIL | ✅ firmware#59 |
| TN-5 | 音量 0.5 滿刻度（擁有者 2026-12-18 選定），峰值不超過 0.55 | `TestBatman343_AlertToneLevel` | 常數改回 0.2 → FAIL | ✅ firmware#59 |
| T11、T13（重聽） | 擁有者在新映像上聽得出預警、超時、撞頻音 | 現場，擁有者 | 舊映像：聽不到（2026-12-18） | ✅ §15 |
| M5 | 延遲量測 | **擁有者 2026-12-18 決定跳過** | — | 不做 |

## 15. 實機結果（2026-12-19，節點 A + 節點 B，卡片映像 `2.0.2-wsl.27+93c9767.fw676e54f.bench`，含提示音，擁有者在場）

兩台都用 `sysupgrade -n` 從 build 27 換上新映像（實驗台映像的維護模式旁路）：節點 A 走有線，晶片節點只走 HaLow mesh（128 MB 約 120 秒）；兩台都在 slot B、已 commit、valid，openmanetd 與 firmware#59 實機試過的二進位檔相同。原始輸出在私有紀錄。

| 測項 | 結果 |
|---|---|
| DV `ptt-343`、`ptt-fw-343` | ✅ 兩台 38 PASS / 0 FAIL |
| DV `ptt-mcast-343` | ✅ 兩個方向各 5/5 |
| T4、T5 雙向通話 | ✅ 擁有者兩邊都聽到「很清楚」；一個方向 1770 送、1776 收（含 RTCP），另一方向 1588 送、1602 收 |
| T11 | ✅ 發送開始後 120 秒 log 記 `transmit limit reached`；擁有者聽到兩次預警（第 110、115 秒）與超時低音，音量夠 |
| T13 | ✅ 兩台 collisions 0 → 4；兩邊都聽到撞頻音。只有雙方都還沒收到對方第一個封包就開講時才會撞頻；對方已在講時，按 PTT 會被半雙工檢查忽略（`transmit.go` `PTTDown ignored; channel busy`），不算撞頻、沒有提示音 |
| T6（拔插晶片節點的 VLM） | ✅ 拔掉：`no_openvlm` 16 秒；插回：1 秒內 `up`；熱插拔腳本照設計重啟 openmanetd 兩次；插回時按著的 PTT 被忽略（要先放開） |
| T15（App 上換位址，晶片節點講話中） | ✅ openmanetd pid 不變（firmware#57）、語音 `up`；對方先收舊位址、再收新位址的封包。按住的 PTT 在換位址後被忽略，放開再按才能講（設計 v5 §P1），擁有者確認是設計 |
| #571 T12（晶片節點冷開機 5 次，Shelly 斷電） | ✅ 5/5 valid、仍在網路、語音 `up`；每次 3 個 `.ck-*` 測試檔都被清掉；開機到檢查 102–123 秒 |
| 觀察 | ⚠️ 晶片節點只走 HaLow 時，openmanetd 的遺失估計一度到約 28%，FEC 自動調高；擁有者聽感沒有問題，沒有另外量 |
| T25 | 不在這一版：擁有者 2026-12-19 決定延到有第三台節點時再做 |
| M5 | 擁有者 2026-12-18 決定跳過 |

按 PTT 被忽略時（頻道忙、重啟後還按著）目前沒有提示音：屬於設計 v5 的現有行為；擁有者 2026-12-19 決定先不加。
