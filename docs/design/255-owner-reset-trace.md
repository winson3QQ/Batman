# #255 ⑦ 擁有者恢復出廠（最小）：追溯表（255-owner-reset-trace）

設計：`docs/design/255-owner-reset.md`（凍結 v3，2026-12-05）。每一列是設計裡的一個狀態、轉移、失敗原因、介面契約、擁有權規則或安全宣稱，對到證明它的測試，或標「不在本版」與原因。**測試先於產品程式**：標「待寫」的測試在對應的產品程式之前寫，並先在現在的系統上記錄負對照（沒有這個改動時它失敗）。表裡的測試編號（FR-…）就是設計 §19 的編號。

層：**Go** = `go test`（`feed/batman-prov/src`）；**App** = Dart / Rust 測試（`app/`）；**向量** = 協定測試向量（節點與 App 同一筆）；**真機** = bench 節點（47ee 檔案節點、第三台晶片節點），結果進私有 repo。狀態：待寫／已有／不在本版。

分批（先做一條垂直的）：**切片 1** = 節點端（動詞、提交、R1 的規則、開機收尾、第二段、拿掉見證）；**切片 2** = provd 的轉送與碼；**切片 3** = App；最後是真機測試。切片 1 做完就能在 47ee 上用測試工具走完整條路。

還沒修的弱點相關的列（殘留清單、被接受的殘餘風險）在私有 repo 的追溯表附錄；這裡只留指向。

## 切片 1：節點端

### 動詞與提交（設計 §3.1–§3.3）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| R1 | §3.1 | helper 認得 `reset`：在 `stateChanging`、`ownerOpType`、`rVerbs` 三張表裡，envelope 型別是 `reset` | FR-G1（表的一致性一例） | Go | 已寫：`node` `TestResetIsInTheVerbTables` |
| R2 | §3.2 第 1 列 | 試用槽 → `EBusy`，p5 沒有被寫 | FR-G2 | Go | 已寫：`rwrite` `TestResetRefusals` |
| R3 | §3.2 第 2 列 | 判定不是 `valid` → `EState`，沒有寫 | FR-G2 | Go | 已寫：`node` `TestResetRefusals` |
| R4 | §3.2 第 3 列；安全 | 沒有簽章、錯的簽章、重放的 nonce、過期的 nonce、不是擁有者的金鑰 → `EForbidden`，沒有寫。負對照：拿掉驗簽 → 失敗 | FR-G1 | Go | 已寫：`node` `TestResetNeedsTheOwner`、`provd` `TestRealHelperResetThenClaimRefused`（過期的 nonce 沒有另寫一例） |
| R5 | §3.2 第 4 列 | 紀錄是 `Member` → `EForbidden`，沒有寫 | FR-G2 | Go | 已寫：`node` `TestResetRefusals` |
| R6 | §3.2 第 5 列 | 靜默中 → `EState`，沒有寫 | FR-G2 | Go | 已寫：`node` `TestResetRefusals` |
| R7 | §3.2 第 6 列 | 更新待套用、變更等重開 → `EBusy`，沒有寫 | FR-G2 | Go | 已寫：`rwrite` `TestResetRefusals` |
| R8 | §3.2 第 7 列 | p5 掛不成可寫 → `EStorage` | FR-G2 | Go | 已寫：`rwrite` `TestResetRefusals` |
| R9 | §3.3 步驟 1–2；§4 R0→R0′→R1 | 順序是先 `reset-progress` 再 `HEAD`；`HEAD` 第二行變成 `factory N`、`sum` 正確；store 的紀錄清空 | FR-G1（正例）+ FR-G7 的中斷點 | Go | 已寫：`rstore` `TestResetCommit`、`TestResetCommitCutAtEveryStep`；`rwrite` `TestResetCommitsAndReboots` |
| R10 | §3.3 步驟 3–4；§11 | 回覆 `{5, 6}`；排了重開（5 秒） | FR-G1（正例）；向量 FR-A1 | Go、向量 | 已寫：`node` `TestResetCommitsAndReportsUnclaimed`；`provd` `TestResetProtocolVector`（App 端 FR-A1 待寫） |
| R11 | §3.3 照實回報；§11 | 提交後 `info.state` 回未認領、世代 0，`info.owners` 空，`psks.get` 空 | FR-G12 | Go | 已寫：`node` `TestResetCommitsAndReportsUnclaimed`；`provd` `TestRealHelperResetThenClaimRefused` |
| R12 | §3.3 R1 的規則；§4 問題 1；安全 | `HEAD=factory` 且判定 `valid` → `stateChanging` ∪ `ownerOpType` 的每個動詞被拒（清單由表產生），含維護模式開著時。負對照：拿掉規則 → 認領成功、`HEAD` 回到 gen、`reset-progress` 留著 | FR-G4 | Go | 已寫：`node` `TestNothingChangesStateBetweenResetAndReboot`、`TestResetInMaintenanceMode` |
| R13 | §3.3；§10；§13 | `HEAD=factory` 時背景寫入都不寫（延續值、重開失敗的紀錄、稽核、關閉、ota-gate、維護模式到期），`HEAD` 維持 factory | FR-G13 | Go | 已寫：`rwrite` `TestNothingWritesAfterReset`（store 的每個背景寫入口：關閉、補寫、稽核、延續值、開機回報）；`node` `TestResetInMaintenanceMode`（ota-gate、維護模式到期） |
| R14 | §3.3 補排重開；§4 R1→R1；§6 | helper 啟動、`factory｜valid` → 補排重開，早於第二段迴圈與身分載入；身分載入失敗時也排。負對照：沒有這條 → 不重開 | FR-G9 | Go | 已寫：helper `TestResetStartupReschedulesTheReboot`、`TestResetStartupOnlyBetweenCommitAndReboot` |
| R15 | §3.3；§4 R1 停住 | 重開兩次都失敗 → 放棄、寫一行 log、之後不再試 | FR-G9；FR-N9 | Go、真機 | Go 已寫：`rwrite` `TestResetRebootFailsTwice`、helper `TestResetStartupGivesUp`；真機待做 |
| R16 | §3.3 第 2 步 | 提交後 store 的 `unp` 與 `unpersisted.cbor` 被清 | FR-G13 | Go | 已寫：`rwrite` `TestResetCommitsAndReboots` |

### 開機與收尾（設計 §3.4、§3.5）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| R20 | §3.4 開頭；§4 MB→R2 | S11：`HEAD=factory` + `reset-progress` → `factory-pending`、`ResetPending`、上鎖計畫 | FR-G6；`rstore` 既有測試 | Go | 既有 + 已寫：helper `TestS89FinishesTheResetThenOpens` |
| R21 | §4 MB→R0′ | `HEAD=gen` + `reset-progress` → `valid`；下一次提交刪掉殘留 | FR-G6 | Go | 已寫：`rstore` `TestResetCommitRefuses`、既有 `commit_test.go` |
| R22 | §3.4 第 0 步；I-4 | 試用槽：收尾不做、不判定 | FR-G8 | Go | 已寫：helper `TestResetFinishNotOnATrialSlot` |
| R23 | §3.4 第 1 步 | 鎖下回收全部 `gen-*`、`.stage`、`HEAD.tmp`、`reset-progress.tmp`；p5 掛不上 → 這一輪到此為止 | FR-G7、FR-G8 | Go | 已寫：`rstore` `TestResetReclaim`；helper `TestResetFinish` |
| R24 | §3.4 第 2 步 | p6 掛上：`log/`、`crash/` 的內容與三個標記被刪，其他位置不動 | FR-G7 | Go | 已寫：helper `TestResetFinish` |
| R25 | §3.4 第 2 步；安全 | 不跟符號連結、不跨掛載點；`factory-reset.log` 預先是符號連結或硬連結 → 目標沒被動 | FR-G10 | Go | 已寫：helper `TestResetFinishFollowsNoLinks` |
| R26 | §3.4 第 2 步 | 開到的目錄不在 p6 上（`st_dev` 不同）→ 當成沒掛上、不刪記號 | FR-G8c | Go | 已寫：helper `TestResetFinishDirsNotOnP6` |
| R27 | §3.4 第 2 步 | 一個刪除失敗 → 不刪 `reset-progress`、不判定 | FR-G8b | Go | 已寫：helper `TestResetFinishDeleteFails` |
| R28 | §3.4 第 2 步 | `factory-reset.log` 寫不進去 → 第 3 步照做 | FR-G8b | Go | 已寫：helper `TestResetFinishLogLineFails` |
| R29 | §3.4 第 3–4 步；§4 R2→R2′→R3 | `reset-progress` 最後才刪；刪完 → `factory-pending` → `f1` | FR-G7 | Go | 已寫：helper `TestResetFinishEveryStepCanBeDoneAgain`、`TestS89FinishesTheResetThenOpens` |
| R30 | §3.4 crit；§4 R2→R2c | p6 有 crit → 第 1 步照做、`reset-progress` **還在**、判 `f5 p6-broken`；下一次開機沒有 crit → 做完、`f1`。負對照：crit 時刪記號 → 第二次開機 `f1` 而日誌還在 | FR-G8 | Go | 已寫：helper `TestResetFinishCritKeepsTheMarker` |
| R31 | §3.4 先後 | crit 而且 p5 掛不上 → 仍判 `f5 p6-broken`；收尾沒做完的那一輪不呼叫 `stage2.Decide` | FR-G8c | Go | 已寫：helper `TestResetFinishCritAndNoP5` |
| R32 | §3.4 第二段的順序 | `stage2.Decide`：crit 先於 `ResetPending` | FR-G8（`stage2` 的表測試改一列） | Go | 已寫：`stage2` `TestTable` |
| R33 | §3.4 identity；§4 R2x | 旗標在收尾做完之前舉 → `f5 identity`、記號還在；之後舉 → `f5 identity`、沒有記號 | FR-G8b | Go | 已寫：helper `TestS89IdentityFlagBeforeTheFinisher`（之前舉）；既有 `TestS89AppliesIdentityFlag`（之後舉：出廠待確認、沒有記號） |
| R34 | §3.4；§14 | helper 不服務（身分載入失敗）時收尾照做；與身分載入並行不會掛載失敗 | FR-G14 | Go | 已寫：helper `TestResetFinishWaitsForHelperFlock`（同一把 `helper.flock`）；helper 不服務時照做 = `daemon()` 先起第二段迴圈再載入身分，真機 FR-N 一併看 |
| R35 | §3.5；§14 | 第二段不讀 `prov-state`：claimed / member / 壞掉 / 不存在都是 `f1`，含沒有 `/v2/HEAD` 的 v1.6 卡（今天前三種是 `f5 factory-untrusted`：負對照） | FR-G3 | Go | 已寫：helper `TestS89WitnessIsNotRead`；`stage2` `TestNoWitnessInput` |
| R36 | §3.5 | `SetLastKnown` 與 `prov_last_known_state` 拿掉；`writeProvState` 與 autocommit 的讀取不變 | 既有 `255-sl7-trace.md` M3、M4 的測試照過 | Go、sh | 已有 |
| R38 | §5 R2、R2c；§11 RUNDIR `reset-pending` | R2、R2c：會改狀態的動詞一律被拒；收尾沒做完時第二段不判 `f1`；`reset-pending` 在 = 收尾中 | FR-G5 | Go | 已寫：`node` `TestNothingChangesStateBetweenResetAndReboot`；helper `TestS89FinishesTheResetThenOpens` |
| R37 | §4 R2′；§5 | 出廠待確認：p6 沒掛上 → 等；crit → `f5`（既有） | `stage2` 既有測試 | Go | 已有 |

### 中斷（設計 §6）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| R40 | §6 動詞第 0–1 步 | 在 `reset-progress` 的 tmp 或完成後中斷 → 節點照舊是已認領；tmp 被之後的清理刪掉 | FR-G7 | Go | 已寫：`rstore` `TestResetCommitCutAtEveryStep` |
| R41 | §6 動詞第 2 步之後 | 提交後中斷（行程被結束）→ 再啟動補排重開；斷電 → R2 收尾 | FR-G9；FR-N5、FR-N11 | Go、真機 | Go 已寫：helper `TestResetStartupReschedulesTheReboot`；真機待做 |
| R42 | §6 殘留掛載 | helper 啟動時 p5 還掛著可寫 → 在第二段迴圈之前卸載、之後照常。負對照：今天的程式 → 唯讀掛載失敗 | FR-G11；FR-N11 | Go、真機 | Go 已寫：helper `TestP5MountLeftoverIsCleared`；真機待做 |
| R43 | §6 收尾各步 | 收尾每一步之後中斷再跑 → 結果相同；沒有「記成做完但其實沒做」 | FR-G7 | Go | 已寫：helper `TestResetFinishEveryStepCanBeDoneAgain` |
| R44 | §6 第 3 步之後 | p5 已無記號、RUNDIR 還有 `reset-pending` → helper 啟動時對帳刪掉 | FR-G9 | Go | 已寫：helper `TestResetStartupReconcilesRundir` |

## 切片 2：provd（設計 §3.1、§3.2、§11）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P1 | §3.1；安全 | `reset` 只有擁有者連線可以送（匿名、成員、管理員各一例被拒，helper 沒收到）；經 8095 通道一例；原封轉給 helper。既有 `route_test.go` 期待 `E_UNSUPPORTED` 的那一例改掉 | FR-P1 | Go | 已寫：`provd` `TestResetOnlyTheOwnerAndTheWholeEnvelope`、`TestResetOverHTTP`、`TestResetWithAnIdemKey`、`TestTypeAndIdemRules` |
| P2 | §3.2；§11 | 碼的轉換：helper 的每個碼對到 App 看到的碼（`EState` → `E_REJECTED` 無原因） | FR-P2 | Go | 已寫：`provd` `TestResetCodeMapping` |
| P3 | §3.3；§5 R1；§11 | 真的 node + store 接真的 provd：提交後改以未認領廣播、擁有者握手不成立、`claim/finish` 得到 `E_REJECTED`。負對照：拿掉 R1 的規則 → `claim/finish` 成功 | FR-G12 | Go | 已寫：`provd` `TestRealHelperResetThenClaimRefused` |
| P4 | §11；§9 | 協定文件、CDDL、向量的 `reset` 列（請求與回覆的形狀） | 向量一筆 + `vectors-219` | 向量 | 已寫：`219-protocol.md`、CDDL `reset-req`、向量 `request_reset` / `response_reset` 與兩筆反例；`vectors-219` 271 項；`provd` `TestResetProtocolVector`；Rust `tests/vectors.rs` |

## 切片 3：App（設計 §3.6）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| A1 | §3.6；§11 | `reset` 的請求與 OK 的編解碼，與節點端同一筆向量 | FR-A1 | App（Rust）、向量 | 已寫：Rust `batman-proto/tests/reset.rs` `a1_protocol_vector`（與 provd `TestResetProtocolVector` 同一筆向量） |
| A2 | §3.6 | 五個碼各一句；`E_BUSY`、`E_REJECTED`、不認得的碼先跑找法。負對照：把 `E_BUSY` 當成沒發生 → 已提交的假節點案例失敗 | FR-A2 | App | 已寫：Rust `batman-proto/tests/reset.rs` `a2_every_code_has_its_outcome`、`not_sent_never_searches`；bridge `api::owner::reset_tests::a2_codes`、`not_sent_never_searches`；Dart `test/flows/reset_flow_test.dart`「A2: …」三項、`owner_console_reset_test.dart`。負對照 MB2、MD2（把 `E_BUSY` 當成沒發生）→ 測試失敗 |
| A3 | §3.6 | 只憑 OK 不移除；證據成立才走既有的移除；時間到 → 紀錄不動。負對照：只憑 OK 就移除 → 失敗 | FR-A3 | App | 已寫：bridge `reset_tests::a3_ok_is_a_search_never_a_removal`、`a_broken_link_after_the_write_is_no_reply`；Dart `reset_flow_test.dart`「A3: …」三項、`test/ui/reset_page_test.dart`「A3: sent, the node proved itself …」。負對照 MB1、MB3、MD1（只憑 OK 就移除）、MD4（沒找到也移除）→ 測試失敗 |
| A4 | §3.6 三個證據；安全 | 正例 + 負例：只有後四碼相同、仍以已認領廣播、DAC 不同、`id/prove` 不對 | FR-A4 | App | 已寫：Rust `batman-proto/tests/resetprobe.rs`（正例檔案型與晶片型；負例：後四碼相同的別台、仍已認領、DAC 不同、重放憑證配別的靜態金鑰、`id/prove` 不對、`id/prove` 被拒、亂碼）；Dart `test/flows/reset_check_test.dart`（誰拿得到握手）。負對照 MP1–MP4、ME1、ME2 → 測試失敗 |
| A5 | §3.6 | 節點頁「再確認一次」：先問才移除；移除失敗 → 既有的句子、紀錄不動 | FR-A5 | App | 已寫：Dart `reset_flow_test.dart`「A5: …」三項、`reset_page_test.dart`「A5: …」三項與節點頁按鈕兩項。負對照 MD3、MW2（不問就移除）、MW5（節點頁沒有按鈕）→ 測試失敗 |
| A6 | §3.6；§8 F4 | 成員節點：不送請求、顯示「請先離開網路」 | FR-A6 | App | 已寫：`reset_page_test.dart`「A6: a node that is in a network …」。負對照 MW1 → 測試失敗 |
| A7 | §3.6；§5 | 認領時對未認領節點收到 `E_REJECTED` → 「還沒準備好…」 | FR-A7 | App | 已寫：bridge `api::claim::tests::a7_begin_rejected_says_not_ready_yet`。負對照 MB5 → 測試失敗 |
| A8 | §5 R3 | 節點已被別的手機認領：兩種握手都不成立 → 「不確定」+ 手動移除的說明 | FR-A8 | App | 已寫：`reset_page_test.dart`「A8: …」、「A5 / A8: …」；`reset_flow_test.dart`「A5 / A8: …」；`reset_check_test.dart`「strangers get no handshake」（別的手機的已認領節點）。負對照 MW3、ME1 → 測試失敗 |
| A9 | §15 假設 A5；§7 的限制 | 假節點守真節點的限制（關連線的時機、nonce、握手每分鐘 20 次、`id/prove` 每連線一次、匿名閒置 30 秒），每個值註明出處；找法 5 秒一次 | 假節點自己的測試 | App | 部分：`reset_check_test.dart` 的假節點守：握手每分鐘 20 次（`provd/server.go:37`）、一次一條連線、連線中不廣播；找法 5 秒一次有斷言（負對照 ME3、ME4 → 失敗）。假節點沒有守的：nonce 一次性、`id/prove` 每連線一次、匿名閒置 30 秒、斷線後約 5 秒不廣播——App 這段每條連線只送一次握手與一次 `id/prove`、最長 18 秒就關；這四項由真機 N1、N3、N8 涵蓋（待做） |
| A10 | §3.6 | 確認對話框、完成畫面、說明頁的文字（「這不是清除」、拔電提示） | 畫面測試（既有的文字快照方式） | App | 已寫：`reset_page_test.dart`「A10: the question says …」、「A10: the help page …」；`test/flows/reset_src_test.dart`（完成句與「不確定」句和 Rust 同一份）。負對照 MW4、MW6 → 測試失敗 |

## 真機（設計 §19；結果進私有 repo）

| # | 設計 | 要證明的 | 測試 | 節點 | 狀態 |
|---|---|---|---|---|---|
| N1 | §4 整條路；§14 | 手機 App 走完整流程 → `f1`、p5 沒有 `gen-*`、p6 `log/` 只有新檔、joinwatch 與 autocommit 沒有錯誤 → 同一張 QR 再認領 | FR-N1 | 47ee | 待做 |
| N2 | §15 A1、A10 | 同上，晶片節點；p6 先放幾萬個檔，量到 `serving` 與 `f1` 的秒數 | FR-N2 | 第三台 | 待做 |
| N3 | §5 R1；§15 A9 | R1 的 5 秒內送認領 → 拒絕；App 做 20 次，記下 OK 送到幾次，每次都走到完成 | FR-N3 | 47ee | 待做 |
| N4 | §5 R2 | 收尾停在 R2（p6 暫時不掛）→ 未認領廣播、認領得到「還沒準備好」、joinwatch 不重開、掛上後 60 秒內 `f1` | FR-N4 | 47ee | 待做 |
| N5 | §6 | 提交後 2 秒內斷電 → 上電 → 收尾 → `f1` | FR-N5 | 47ee（Shelly） | 待做 |
| N6 | §4 R2c | p6 crit → `f5 p6-broken`、記號還在；復原後重開 → `f1`、日誌已清。破壞性：先列副作用、問使用者 | FR-N6 | 47ee | 待做 |
| N7 | 安全 | 沒有金鑰的工具送 `reset` → 拒絕、節點不變 | FR-N7 | 47ee | 待做 |
| N8 | §7 L3 | 送出後立刻關藍牙 → 「不確定」→「再確認一次」→ 問過之後移除 | FR-N8 | 47ee + 手機 | 待做 |
| N9 | §4 R1 停住；§15 A6 | 讓重開失敗 → 兩次後放棄、未認領廣播、認領被拒、燈號不變、log 有那一行；復原後重開 → `f1` | FR-N9 | 47ee | 待做 |
| N10 | 安全（清單在私有附錄） | 用真的值搜整張卡，兩次（收尾後、認領後）；每個命中都對得到清單的一項。負對照：不做收尾第 1 步 → 第一次搜尋失敗 | FR-N10 | 47ee | 待做 |
| N11 | §6 | helper 在三個點各被 TERM 一次 → 行為照 §6；提交後那次用手機送，App 收到 `E_BUSY` → 找法 → 完成 | FR-N11 | 47ee | 待做 |

## 不在本版

| 設計 | 內容 | 原因 |
|---|---|---|
| §14 降版 | 舊映像在 R2 開機會一直等 | v3.0 前不對外，場上沒有舊映像；寫明 |
| §14 平台 | CM4、Pi 3 | CM4 在 v2.3；Pi 3 不支援 |
| §20 | 清 overlay、另一槽、按鍵、轉讓畫面、找回被移除的紀錄、誰有權、晶片端 | 使用者 2026-12-05 的範圍；#426、#95、#256 |
| §9 | 公開基準文件與協定文件的更新 | 隨實作的 PR（P4 那一列） |

## 設計的每一節都有列嗎

§3.1（R1、P1）；§3.2（R2–R8、P2）；§3.3（R9–R16、P3）；§3.4（R20–R34）；§3.5（R35、R36）；§3.6（A1–A10）；§4 狀態與轉移（R9、R12、R14、R15、R20–R33、R37）；§4 迴圈與死路（R15、R27、R30、R33、N4、N6、N9）；§5 依賴元件（R38、P3、A3、A7、A8、N3、N4、N9）；§6（R40–R44）；§7 階梯 L1–L6（N1、A2、N8、N11、P1 / R4、A7）；§10 擁有權（R13、R34）；§11 契約（R10、R11、P2、P4、A1、A4）；§13（R2、R6、R7、R13、R22、R34）；§14（R35、N1、N2、N5、不在本版）；§15 假設（N2、N3、N9、A9）；安全宣稱（R4、R12、R25、R30、P1、A4、N7、N10）。
