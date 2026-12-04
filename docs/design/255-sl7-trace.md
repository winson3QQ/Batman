# #255 ⑤ SL-7 追溯表（換槽、版本下限、OTA 閘門）

設計：[`255-sl7-slots.md`](255-sl7-slots.md)（2026-12-04 凍結）。狀態圖：[`255-sl7-state-diagram.svg`](255-sl7-state-diagram.svg)。
上一層：#255 ⑤；基準 [`255-state-layout.md`](255-state-layout.md) §11、§14；#405「防降版」三項、#133「換槽試一次」。

每一列：設計的一條規則、狀態轉移、失敗原因、介面契約或安全宣稱 → 證明它的測試 → 在 main 89466d1（本單之前）的負向對照。
測試都在程式之前寫好；「main 上」一欄是寫好當下在 main 上跑的結果。

## 1. 離線（CI）

| 列 | 設計 | 測試 | main 上 |
|---|---|---|---|
| T1 | 只在 `f5 too-new` / `f5 broken` 試另一槽；其他 f5 原因、valid、f1、factory-pending 不試（使用者 2026-12-04「縮」） | `tests/sl7/slot-floor-255.sh` T1（2 個試、11 個不試） | FAIL（沒有子命令） |
| T1b | 判定要是這次開機、已定案（`converged`）；別次開機的、沒定案的、沒有的 → 不試 | 同上 T1 的 3 例 | FAIL |
| T2 | 試用開機、開錯槽、執行中的槽不是 `[all]`、`[tryboot]` 沒指向另一槽 → 不試 | 同上 T2 的 4 例 | FAIL |
| T3 | 另一槽 BAD、低於下限、低於執行中版本、和執行中版本排不出先後、版本讀不懂、沒有戳記、不是 squashfs、wbox、執行中映像沒有下限檔、欠壓、p6 沒掛 → 不試 | 同上 T3 的 13 例 | FAIL |
| T4 | 標記已在 → 不再試（防迴圈） | 同上 T4 | FAIL |
| T5 | 順序：`ota-armed.mesh` → 設旗標並讀回 → 寫標記 → 重開 | 同上 T1（成功時四樣都在）、T6（每一步失敗時後面的都沒發生） | FAIL |
| T6 | p6 唯讀 → 旗標從沒設；韌體沒照做（讀回 0）→ 沒標記、沒重開；旗標設了但標記寫不進去 → 解除旗標（`SET 1` 之後 `SET 0`，讀回 0）、沒重開 | 同上 T6 的 3 例 | FAIL |
| V1 | helper `--version-ge <版本> <下限>`：只比 X.Y.Z；`--version-cmp <a> <b>`：完整版本比較；rc 0 / 1 / 2 加一個字 ge / lt / undecided | `slot-floor-255.sh` 開頭 9 例；`release/floor_test.go` `TestSL7FloorOK` | FAIL（編譯不過 / 未知旗標） |
| F1 | 規則 1：`rollback` 到低於下限、版本讀不懂、沒有戳記的槽 → 拒絕；在下限以上 → 照做 | `slot-floor-255.sh` F1 的 4 例 | 低於下限、讀不懂的 2 例 FAIL；沒有戳記、在下限以上 2 例 PASS（既有行為保留） |
| F2 | 規則 2：另一槽的下限高於這一版 → 不准認定；另一槽讀不到 → 不加限制；認定時清標記 | 同上 F2 的 3 例 | 下限較高、清標記 2 例 FAIL；讀不到 1 例 PASS（既有） |
| C1 | 判定 f5 的槽不准認定；#255 映像上沒有已定案的判定 → 不准認定；舊映像（沒有 batconverge）照舊 | 同上 C1 的 3 例 | 前 2 例 FAIL；舊映像 1 例 PASS（既有） |
| F3 | 規則 3：已認定的槽開機時，另一槽明確低於下限 → 停用（cmdline 指向不存在的 root + `BATMAN-BAD` 原因 below-floor），可重複執行；同版、較高、讀不懂、沒戳記、不是 squashfs → 不動；試用、開錯槽、執行中不是 `[all]`、欠壓 → 不動；valid / f1 清標記，f5 / factory-pending 保留 | 同上 F3 的 15 例 | FAIL |
| F4 | 規則 4：更新的版本低於下限 → 拒絕（理由 6），簽章清單 key 6 的允許降版也越不過；下限讀不到或格式不對 → 拒絕 | `release/floor_test.go` `TestSL7DecideWithFloor`、`TestSL7LoadFloor` | 編譯不過 |
| F4b | 規則 4 接在 App 更新路徑上（`node/update.go`） | node 套件的更新測試（實作時寫，先紅後綠） | — |
| A1 | autocommit 只在「已是認定的預設槽」的分支呼叫 SL-7 | `tests/sl7/autocommit-sl7-255.sh` A1 | FAIL（沒有函式） |
| A2 | 已定案的判定 → 呼叫 `boot-tidy` | 同上 A2 的 3 例 | FAIL |
| A3 | 只有 too-new / broken 再呼叫 `tryboot-other` | 同上 A3 的 9 例 | FAIL |
| A4 | 等判定定案，上限 120 秒（測試用 3 秒）；沒定案、別次開機、沒有判定 → 都不呼叫；等待中定案 → 照做 | 同上 A4 的 5 例 | FAIL |
| A5 | dry run（每日驗證）不呼叫 | 同上 A5 | FAIL |
| B1 | build：有戳記的 rootfs 必須有下限檔，一行 X.Y.Z、不高於自己的 X.Y.Z；沒戳記的舊 rootfs 照舊 | `tests/sl7/min-version-build-255.sh` B1 的 11 例 | 6 例 FAIL（該拒絕的都放行）；5 例 PASS（該放行的） |
| B2 | CI：下限檔存在、X.Y.Z、不低於 main 上的值；main 上還沒有 = 第一次加入 | 同上 B2 的 7 例 | FAIL（沒有腳本） |
| G1 | OTA 閘門表：f1、factory-pending、各種 f5、空白、格式不對 → 拒絕 | `node/sl7_test.go` `TestSL7OTAGateVerdictRows` | PASS（既有行為，之前沒有測試）；突變對照：把判定條件改成也放行 f1 → FAIL |
| G2 | OTA 閘門表其餘各列 | 既有測試：`tests/sl3/ota-gate-255.sh`、`TestS6OTAGate`、`tests/prov-p1/*`（設計 §4.3 逐列標了測試名） | 既有 |
| M1 | §4.6：`arm_mesh_record` 寫 joined / radio；p6 沒掛不寫 | `tests/sl7/arm-mesh-255.sh` M1 的 3 例 | FAIL（沒有函式） |
| M2 | `cmd_arm` 在設旗標前呼叫；`tryboot-other` 用同一個函式 | 同上 M2 的 2 例；`slot-floor-255.sh` T1 | FAIL |
| M3 | #255、沒有 prov-state、有標記：radio（上一次開機、這一槽）→ 不要求鄰居；joined / 沒有 / 別次 / 別槽 / 格式錯 → 要求；沒有標記 → 不要求 | 同上 M3 的 7 例 | 6 例 FAIL；沒有標記 1 例 PASS（既有） |
| M4 | 舊映像（沒有 batconverge）沒有 prov-state → 只看標記（不變） | 同上 M4；`tests/wbox/test-derive-misc.sh`（v1.6 成員分支的突變對照 8/8） | PASS（既有） |
| R | 拿掉 `rollback_lock_gate` 與它的測試、CI 行 | CI 全綠；`slot-floor-255.sh` F1 取代 | — |

## 2. 真機（兩台 bench；harness PR 先進）

| 列 | 設計 | 測試 | 狀態 |
|---|---|---|---|
| D1 | 下限調高的映像認定後，下一次開機停用另一槽、`halow-status` 有那一行；`rollback` 拒絕。對照：下限沒調高 → 不停用、`rollback` 照做 | S7-D1（兩顆 REL 不同的測試映像） | 未做 |
| D2 | 指定分割區開進被停用的槽 → 留下那一槽核心的 panic 紀錄、5 分鐘內回到預設槽；沒有那筆紀錄 = FAIL。對照：那一槽沒停用 → 開得起來 | S7-D2 | 量測已做（02，2026-12-04，強制 panic 16 次裡 1 次落到停用的槽、約一分鐘回來；紀錄在私有 repo）；單元未做 |
| D3 | 下一次更新重建被停用的槽，可試用、認定 | S7-D3 | 未做 |
| D4 | 執行中的槽讀不懂 R（只懂舊格式的測試映像）、另一槽正常 → 自動試另一槽 → 認定；標記清掉；`halow-status` 說明換過槽 | S7-D4 | 未做 |
| D5 | 兩槽都讀不懂 → 試一次、退回、不再試（重開 3 次）；`halow-status` 顯示已試過 | S7-D5 | 未做 |
| D6 | 擁有者 OTA 推一顆低於下限、簽章有效的映像 → 拒絕，理由 6 | S7-D6 | 未做 |
| D7 | 每日驗證既有的 OTA、autocommit、SL 單元在最終映像上重跑 | S7-D7 | 未做 |
| D8 | `rollback` 到讀不懂現有 R 的槽 → 判定失敗 → 自動開回原槽並認定（取代基準 §14 的 `r-format-max`） | S7-D8 | 未做 |
| D9 | 成員節點、沒有鄰居時的換槽試用仍被認定 | S7-D9（§4.6 修正後重做） | 第一次 ✗：#255 上 autocommit 不讀 radio 模式（§4.6 的發現）|
| D10 | §4.6：曾經入網的節點單獨時 App 更新 → 認定；對照：設旗標時連著 mesh（joined）→ 單獨試用要退回 | S7-D10 | 修正前重現 ✅（02 退回，571 s）；修正後未做 |

## 3. 這一版不測

| 項目 | 理由 |
|---|---|
| 晶片身分下的換槽 | bench 映像用檔案身分；晶片後端是成果二（#255 ⑥） |
| 量產 rom | 還沒有量產 rom（#255 ⑧） |
| 試用到一半斷電，那一次被用掉 | 設計接受（§16）；離線 T6 驗了每一步斷電留下什麼，試用中斷電是既有的退回路徑 |
| pi3 上 `tryboot-other` 拒絕 | Pi 3 不是支援的平台（2026-11 平台決定）；這一條是一行版面檢查，離線要另建 Pi 3 混合 MBR 卡才測得到，不建 |
