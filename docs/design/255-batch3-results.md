# #255 第 3 批：最終映像的驗證結果（⑧ 與 App 實機）

> 範圍：v2.0 成果二的最終映像 `2.0.2-wsl.21+221b9cb.fw5a736bc.bench`（Batman main `221b9cbc`，firmware `5a736bcb`；檔案版與晶片版）在兩台 bench 上的完整驗證。
> 鏈：需求 #255 → 設計（各 SL 段、`255-v16-retire.md`）→ 本文 → harness 修正 #561、#562、firmware#51。

## 受測環境

| | 47ee（檔案版） | 6c89（晶片版，608B 晶片 2） |
|---|---|---|
| 映像 | `2.0.2-wsl.21`（檔案版） | `2.0.2-wsl.21`（`BATMAN_PROV_BACKEND=se`） |
| 上機方式 | 手機 App OTA（全程：選檔、傳送 121.6 MB、套用、試用、提交） | root OTA（App 要求先設節點的手機 Wi-Fi，密碼不由代理輸入） |
| 位址 | `10.41.72.239`（恢復出廠後依 #463 由 MAC 決定） | `10.41.109.138` |
| 角色 | MESH／OTS／DESTRUCTIVE／BLE 被測端 | BENCH／IPERF_PEER／BLE 中央端 |

兩台由手機認領、在同一個網路；兩台都接同一個有線網段（見「沒測到的」）。附近第三台 provd 廣播者（45d7）在 ⑧ 期間關機。

## ⑧ 全套（`daily-validation.sh`，AB 與 feature 都 destructive）

第一次（2026-12-15，main `221b9cbc` 的 harness）跑到故障注入時停下：18 個 FAIL 全是 harness／bench 問題，修正在 #561。

完整一次：**2026-12-15 22:05 → 12-16 07:32，main `89da1342`：125 PASS、25 SKIP、4 FAIL。**

| 結果 | 測項 | 歸因（證據） | 之後 |
|---|---|---|---|
| FAIL | drift-detect-156 | harness 找舊路徑；檢查程式自 #274 起在映像的 `/usr/lib/batman/verify-profile.sh` | #562 修，真機 PASS（假容器 `rc=1` DRIFT） |
| FAIL | web-reach-439 | 電腦第一次連線失敗，97 ms 後同一探測就通、ssh 也通；**第一次失敗的原因未查明（❓）** | #562 加一次重試，真機 PASS ×2 |
| FAIL | crash-274（案例 4） | 試算只給 60 s；v2.0 第一次判定要約 86 s。翻轉：健康節點 60 s → REVERT、300 s → COMMIT | #562 改 300 s，真機 PASS（`NOT committed … drift not OK`） |
| FAIL | mesh-tput-iperf | 930455 Kbit/s：兩台共用有線網段，流量沒走 HaLow | #562 憑 fdb 證據判 SKIP；**HaLow 吞吐量沒量到** |
| SKIP | 17 項 #264（overlay） | 設計：47ee 跑 gateway 版，#264 overlay 測項不適用，由 #289 接手（#289 全 PASS） | — |
| SKIP | reset-owner-255、timeset-owner-174、timeset-kill-174 | 需要未認領的節點 | 47ee 恢復出廠的空檔跑：10/0、8/0、rc 0 PASS |
| SKIP | soak-http-local／-mesh | 預設 image 不在 v2.0 節點上 | local：#562 改用 OTS image，PASS（2646/0）；mesh：依 #439 退役（:8098 依設計被擋 0/168） |
| SKIP | hold-261 ×2 | 要一台 Pi 3，bench 沒有 | — |
| SKIP | ab-card-invariants | OTA 節點上沒有卡片映像 | — |

**沒有一個 FAIL 指向產品。** 測項讀的 harness 自測 `test-s5-node-254` 有一個偶發案例（main 1/13、分支 3/13，同一案例），與改動無關，記在 #255。

## App 實機（2026-12-15，S20 dev App，兩台）

只記錄，不設門檻（擁有者決定）。「不重開」＝操作前後 boot_id 相同。

| 操作 | 47ee | 6c89 |
|---|---|---|
| 無線電靜默：進入 | 不重開；App 約 14 s 顯示 | 不重開；約 14 s |
| 無線電靜默：結束 | 不重開；無線電 ≤16 s 回來，App 30 s 顯示正常 | 不重開；≤6 s，App 20 s |
| 校正時間（先把時鐘調快 5 分鐘） | 不重開；校正 −300 s | 不重開；校正 −298 s（重新整理時自動校正） |
| 離開網路 | 不重開；5–8 s | 不重開；7–8 s |
| 恢復出廠 → 未認領（設計上會重開） | 94–103 s | 91–93 s |
| 認領：App 進到取名 | 8–10 s | 6–9 s |
| 認領：節點變 valid | 9–11 s，不重開 | 9–13 s，不重開 |
| 入網：HaLow 起來 | 14–22 s | 14–17 s |
| 入網：App 顯示完成 | 35–42 s | 31–41 s |

循環輪數：47ee 6 輪（含 1 輪只做認領與入網、1 輪在三項測項之後），6c89 5 輪，全部成功。
冷啟動讀狀態（App 從啟動到顯示，10 次）：藍牙連上 0.3–0.9 s，連上到讀完約 2 s。⚠️ **App 冷啟動時先猜哪個廣播者是哪一台，10 次猜錯 5 次**（被拒登入、無安全問題），兩台全部顯示從約 5 s 拉長到約 10 s——記在 #255，不在這一批改。

## 沒測到的（照實列出）

- **mesh 上的負載與 HaLow 吞吐量**：bench 兩台共用有線網段，`br-ahwlan` 同時橋接 eth0 與 mesh，流量走有線；`soak-cot-289` 的流量不離開 OTS_NODE。要一個兩台之間沒有共用網路線的 bench。
- **手機連節點 Wi-Fi 的時間**、**「更新中途多等 10 秒」**：要先在 App 設節點的手機 Wi-Fi 密碼（不由代理輸入）；恢復出廠也會清掉這組設定。
- **hold-261 ×2**（要 Pi 3）、**ab-card-invariants**（要卡片映像）。
- 要人到場的項目（換卡、正式 rom、GPS 位置多播、斷電）不屬於這次全套，在 #255 的清單。

## 原始資料

⑧ 的報告與每項的 log、兩台節點的 `log/` 封存、循環與冷啟動的原始輸出存在擁有者的電腦上（`b3/dv-final/`、`b3/dv-fix*/`、`b3/evidence/`、`b3/nodelogs-1215/`），不放進公開 repo。
