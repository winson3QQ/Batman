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
| R10 | §3.3 步驟 3–4；§11 | 回覆 `{5, 6}`；排了重開（5 秒） | FR-G1（正例）；向量 FR-A1 | Go、向量 | 已寫：`node` `TestResetCommitsAndReportsUnclaimed`；`provd` `TestResetProtocolVector`（App 端：A1） |
| R11 | §3.3 照實回報；§11 | 提交後 `info.state` 回未認領、世代 0，`info.owners` 空，`psks.get` 空 | FR-G12 | Go | 已寫：`node` `TestResetCommitsAndReportsUnclaimed`；`provd` `TestRealHelperResetThenClaimRefused` |
| R12 | §3.3 R1 的規則；§4 問題 1；安全 | `HEAD=factory` 且判定 `valid` → `stateChanging` ∪ `ownerOpType` 的每個動詞被拒（清單由表產生），含維護模式開著時。負對照：拿掉規則 → 認領成功、`HEAD` 回到 gen、`reset-progress` 留著 | FR-G4 | Go | 已寫：`node` `TestNothingChangesStateBetweenResetAndReboot`、`TestResetInMaintenanceMode` |
| R13 | §3.3；§10；§13 | `HEAD=factory` 時背景寫入都不寫（延續值、重開失敗的紀錄、稽核、關閉、ota-gate、維護模式到期），`HEAD` 維持 factory | FR-G13 | Go | 已寫：`rwrite` `TestNothingWritesAfterReset`（store 的每個背景寫入口：關閉、補寫、稽核、延續值、開機回報）；`node` `TestResetInMaintenanceMode`（ota-gate、維護模式到期） |
| R14 | §3.3 補排重開；§4 R1→R1；§6 | helper 啟動、`factory｜valid` → 補排重開，早於第二段迴圈與身分載入；身分載入失敗時也排。負對照：沒有這條 → 不重開 | FR-G9 | Go | 已寫：helper `TestResetStartupReschedulesTheReboot`、`TestResetStartupOnlyBetweenCommitAndReboot` |
| R15 | §3.3；§4 R1 停住 | 重開兩次都失敗 → 放棄、寫一行 log、之後不再試 | FR-G9；FR-N9 | Go、真機 | Go 已寫：`rwrite` `TestResetRebootFailsTwice`、helper `TestResetStartupGivesUp`；真機：N9 通過 |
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
| R41 | §6 動詞第 2 步之後 | 提交後中斷（行程被結束）→ 再啟動補排重開；斷電 → R2 收尾 | FR-G9；FR-N5、FR-N11 | Go、真機 | Go 已寫：helper `TestResetStartupReschedulesTheReboot`；真機：N5、N11 (a) 通過。第二次真機確認（2026-12-06，47ee）：一輪中斷的測試把節點留在「由該次執行的金鑰擁有」，不重燒卡的復原方式是在 p5 上手寫 R1 狀態（停 helper、p5 掛成可寫、寫 `v2/reset-progress` 與 `v2/HEAD` 的 `factory <gen>` + `sum`、tmp+rename+sync、卸載、再啟動 helper）→ helper 照 §6 第 2 步補排重開（log「rebooting in 5s」）→ 收尾 → `f1`；使用者的 p6 備份雜湊不變。也就是說提交後只要 `reset-progress` 與 factory `HEAD` 在，重開一定被補排，不需要原本那次的行程還活著。**第三次確認（2026-12-06，第三台晶片節點）**：同樣的手寫救回了一台「被一把已不存在的金鑰擁有」的晶片節點——擁有者在 App 裡認領成功後把節點從 App 刪掉，擁有者金鑰隨之消失，而重掃標籤必然被拒（認領只在 verdict `f1` 放行）。手寫 `reset-progress` + `HEAD`（`factory 10`）後起 helper，它印 `a factory reset was committed this boot and has not rebooted yet: rebooting in 5s` → 收尾 → `f1`，晶片與 p6 都沒碰。兩點要記下來：(1) `HEAD` 的世代行是 `gen <N> <64-hex>`（數字後面帶根雜湊），而重置寫的是只有數字的 `factory <N>`；寫入前先用節點自己現有的 `HEAD` 反推 `sum` 當閘門，對不上就不寫。(2) 這條救援路要 root 進得去節點，正式出貨的節點沒有這條路——**App 刪除已認領的節點前應該警告或要求先恢復出廠**，列在 #255 |
| R42 | §6 殘留掛載 | helper 啟動時 p5 還掛著可寫 → 在第二段迴圈之前卸載、之後照常。負對照：今天的程式 → 唯讀掛載失敗 | FR-G11；FR-N11 | Go、真機 | Go 已寫：helper `TestP5MountLeftoverIsCleared`；真機：N11 (b) 手動模擬通過 |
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
| A7 | §3.6；§5 | 認領時對未認領節點收到 `E_REJECTED` → 「還沒準備好…」 | FR-A7 | App | 已寫：bridge `api::claim::tests::a7_begin_rejected_says_not_ready_yet`、`a7_finish_rejected_says_not_ready_yet`（真機 N9 發現：R1 / R2 的節點接受 `claim/begin`、在 `claim/finish` 回 `E_REJECTED`，原本顯示「忙碌或結果不明」）；`batman-proto/tests/flow.rs` `claim_finish_rows`。負對照 MB5、MB6（拿掉 `claim/finish` 的 `E_REJECTED` 那一支）→ 測試失敗。真機：N4、N9 |
| A8 | §5 R3 | 節點已被別的手機認領：兩種握手都不成立 → 「不確定」+ 手動移除的說明 | FR-A8 | App | 已寫：`reset_page_test.dart`「A8: …」、「A5 / A8: …」；`reset_flow_test.dart`「A5 / A8: …」；`reset_check_test.dart`「strangers get no handshake」（別的手機的已認領節點）。負對照 MW3、ME1 → 測試失敗 |
| A9 | §15 假設 A5；§7 的限制 | 假節點守真節點的限制（關連線的時機、nonce、握手每分鐘 20 次、`id/prove` 每連線一次、匿名閒置 30 秒），每個值註明出處；找法 5 秒一次 | 假節點自己的測試 | App | 部分：`reset_check_test.dart` 的假節點守：握手每分鐘 20 次（`provd/server.go:37`）、一次一條連線、連線中不廣播；找法 5 秒一次有斷言（負對照 ME3、ME4 → 失敗）。假節點沒有守的：nonce 一次性、`id/prove` 每連線一次、匿名閒置 30 秒、斷線後約 5 秒不廣播——App 這段每條連線只送一次握手與一次 `id/prove`、最長 18 秒就關；這四項由真機 N1、N3、N8 涵蓋（已做，見各列） |
| A10 | §3.6 | 確認對話框、完成畫面、說明頁的文字（「這不是清除」、拔電提示） | 畫面測試（既有的文字快照方式） | App | 已寫：`reset_page_test.dart`「A10: the question says …」、「A10: the help page …」；`test/flows/reset_src_test.dart`（完成句與「不確定」句和 Rust 同一份）。負對照 MW4、MW6 → 測試失敗 |

## 真機（設計 §19；結果進私有 repo）

| # | 設計 | 要證明的 | 測試 | 節點 | 狀態 |
|---|---|---|---|---|---|
| N1 | §4 整條路；§14 | 手機 App 走完整流程 → `f1`、p5 沒有 `gen-*`、p6 `log/` 只有新檔、joinwatch 與 autocommit 沒有錯誤 → 同一張 QR 再認領 | FR-N1 | 47ee | 通過（2026-12-05，47ee）：App 約 57 秒顯示完成、紀錄移除；節點 `f1`、p5 只剩 `HEAD` 與 `identity`、`HEAD` 是 `factory 8`、p6 `log/` 只有 `factory-reset.log`、joinwatch 與 autocommit 沒有錯誤；同一張 QR 再認領成功。47ee：檔案映像 `2.0.2-wsl.7+f1054ae`；第三台：晶片映像 `2.0.2-wsl.8+f1054ae`；手機 App 由分支建置。**同一條路現在也由日常驗證的破壞性單元 `reset-owner-255` 走**（tier B，`scripts/dv/owner-reset-255.sh` 的 `chk_reset_owner_255`，金鑰由該次執行自己產生）：2026-12-06 在 47ee 上 **18 PASS / 0 FAIL**——未認領基準 → 認領 code 0 → 重開回 `valid` → 擁有者 `reset` code 0 → helper 在重開前記下提交 → 重開後 `f1` → 紀錄沒有擁有者 → p6 `log/` 裡沒有比這次開機更舊的檔 → `factory-reset.log` 多一行 `kind=owner` → helper 記下收尾 → 第二位擁有者再認領 code 0 → 再 `reset` code 0 → 節點留在未認領；擁有者的 p6 備份前後 sha256 相同。單元自己的三個缺陷由前兩輪真機抓出並修掉：verdict 的字是第 3 欄不是第 2 欄；節點 `/tmp` 是 tmpfs，每次重開都要重新上傳工具，否則「工具不在」會被誤讀成「請求被拒」；「p6 `log/` 只有 `factory-reset.log`」不成立——節點會在重開後一分鐘內用同樣檔名重寫，所以判定改看檔案年齡（不得有比這次開機更舊的檔），而年齡用 `date -r` 取，因為節點的 BusyBox ash **沒有 `stat`** |
| N2 | §15 A1、A10 | 同上，晶片節點；p6 先放幾萬個檔，量到 `serving` 與 `f1` 的秒數 | FR-N2 | 第三台 | 通過（2026-12-05，第三台，晶片）：p6 先放 30,000 + 20,000 個檔；重開後 helper 約 35 秒開始服務、38 秒 `f1`，檔案全清；App 75 秒完成；身分仍由晶片決定。~~沒做：再認領（晶片節點的認領碼只在標籤上，要使用者掃）~~ → **2026-12-06 在新映像 `2.0.2-wsl.10+b81fa45` 上整輪重做，含再認領，通過**（第三台，晶片；擁有者操作 App，節點側由唯讀觀測器打時間戳）：認領（標籤 QR）→ `claim committed to R generation 11`、重開後約 30 秒回 `valid`；App 送出擁有者的 `reset` → `factory reset committed: the node has no owner; rebooting in 5s`（節點時間 17:22:51）→ 重開 → `factory reset finished`（17:23:12，**提交到收尾完成 21 秒**）→ `f1`、新 boot id `83720ae1`；p6 `log/` 只剩 `factory-reset.log`，最後一行是這次開機寫的 `kind=owner`（比這一輪的基準行新，所以不是看到舊紀錄）；App 畫面在約 30 秒內顯示完成（擁有者觀察）。**再認領：同一張標籤 QR → `claim committed to R generation 13`、約 29 秒回 `valid`** —— 晶片節點的認領碼不隨恢復出廠改變，節點自己在收尾那一刻印 `identity: chip d8a528e1fd8ba25b63 is R's node_id`。標籤的來源要記一筆：晶片映像的 `provhelper qr` 不支援（`backend_se.go`），標籤內容是燒錄時 `se-sign` 寫進燒錄紀錄的 `<serial>.claim-qr.hex`，實體標籤一直沒做，這一輪是從那個紀錄把 QR 畫到螢幕上掃的 |
| N3 | §5 R1；§15 A9 | R1 的 5 秒內送認領 → 拒絕；App 做 20 次，記下 OK 送到幾次，每次都走到完成 | FR-N3 | 47ee | 通過，過程中找到一個缺陷並修掉：20 次裡 OK 都送到（20/20）；19 次第一輪就完成（58–66 秒）；第 7 次 App 開紀錄時丟例外就結束搜尋（已修：搜尋期間重試，`fcf9245`，負對照 ME5），用「再確認一次」完成。R1 的 5 秒內認領被拒這一半由 N9 涵蓋（停在 R1 時 helper 記 `claim.verify refused: code 22`） |
| N4 | §5 R2 | 收尾停在 R2（p6 暫時不掛）→ 未認領廣播、認領得到「還沒準備好」、joinwatch 不重開、掛上後 60 秒內 `f1` | FR-N4 | 47ee | 通過（2026-12-06）：下一次開機不掛 p6 → `factory-pending`、p6 沒掛、沒有 crit；App 59 秒確認並移除紀錄；此時手機認領顯示「節點還沒準備好，約一分鐘後再試；一直不行請拔電再上電」（helper：`claim.verify refused: code 22`）；joinwatch 沒有重開（同一個 boot id）；手動掛上後 23 秒到 `f1` |
| N5 | §6 | 提交後 2 秒內斷電 → 上電 → 收尾 → `f1` | FR-N5 | 47ee（Shelly） | 通過（2026-12-06）：節點記下提交後約 1 秒由插座斷電、12 秒後上電；`get_rsts=1000`（上電重置）；收尾完成、`f1`、`log/` 只有 `factory-reset.log`；App 74 秒完成。斷電前先用 CPU 負載確認插座對應的是 47ee（2.9 → 5.3 W） |
| N6 | §4 R2c | p6 crit → `f5 p6-broken`、記號還在；復原後重開 → `f1`、日誌已清。破壞性：先列副作用、問使用者 | FR-N6 | 47ee | 通過（2026-12-06）：把 p6 根目錄改成其他人可寫 → 開機判 `p6 layout`、不掛載 → `f5 p6-broken`、log 有「p6 cannot be repaired this boot: not cleaned, reset-progress kept」、p5 上 `reset-progress` 還在、`HEAD` 是 `factory 64`；改回 0755 後重開 → `f1`、`log/` 的舊檔與 5 個標記檔都清掉；使用者的備份檔雜湊不變 |
| N7 | 安全 | 沒有金鑰的工具送 `reset` → 拒絕、節點不變 | FR-N7 | 47ee | 通過（2026-12-05）：不是這台擁有者的金鑰（bench H0）簽的 `reset` → `code=3`；世代與 `HEAD` 不變、判定仍 `valid` |
| N8 | §7 L3 | 送出後立刻關藍牙 → 「不確定」→「再確認一次」→ 問過之後移除 | FR-N8 | 47ee + 手機 | 通過（2026-12-05）：送出後 2 秒關藍牙（OK 已送到）→ 159 秒後「節點回報已恢復出廠，但還沒確認到…」與手動移除的提示、紀錄保留；開藍牙後節點頁「再確認一次」→ 6 秒確認 → 先問 → 移除 |
| N9 | §4 R1 停住；§15 A6 | 讓重開失敗 → 兩次後放棄、未認領廣播、認領被拒、燈號不變、log 有那一行；復原後重開 → `f1` | FR-N9 | 47ee | 通過，過程中找到兩個缺陷並修掉（`b81fa45`）：重開的替身讓 `batman-slot reboot` 失敗 → helper 試兩次（間隔 10 秒）後放棄、log 有那一行、判定仍 `valid`。(1) provd 的廣播仍帶著前擁有者的識別欄位（godbus 的屬性存 map 是合併不是取代），App 因此跳過這台、150 秒後「還沒確認到」；修正後同一情境 7 秒確認、顯示完成與「燈號沒有變化的話請拔電再上電」（對照：只換 provd，其餘相同）。單元測試 `TestAdvPropsFieldIsReplaced`，負對照（改回合併）失敗。(2) 此時認領：節點在 `claim/finish` 拒絕（`code 22`），App 原本顯示「忙碌或結果不明」，修正後顯示「還沒準備好」（見 A7）。復原：重開 → 收尾 → `f1`；之後再認領成功。修正先以換檔驗證，之後在裝好的映像 `2.0.2-wsl.9+b81fa45` 上整個重做一次（2026-12-06）：App 13 秒顯示完成、節點 log 有放棄那一行、重開後 `f1` |
| N10 | 安全（清單在私有附錄） | 用真的值搜整張卡，兩次（收尾後、認領後）；每個命中都對得到清單的一項。負對照：不做收尾第 1 步 → 第一次搜尋失敗 | FR-N10 | 47ee | 做了一部分（2026-12-05 – 12-06，47ee）：掃描器在節點上跑，檔案層約 910 個檔、原始層整張卡 31.6 GB，讀取錯誤 0。負對照（收尾第 1 步還沒做時搜）→ 在 p5 的世代裡找到該找的值。R3 時檔案層：世代裡的值一個都沒有。再認領後：新世代沒有沿用前一任的秘密；紀錄裡的認領次數從頭算。命中的位置與對照表在私有 repo（結果不公開）。**2026-12-06 中午補做「加入過網路再離開」那一半**（47ee，使用者指定他手機上既有的一個網路，在 bench 操作 App）：認領 → 加入 → 離開 → 只重開的對照 → 擁有者恢復出廠，五個時間點各搜一次（檔案層 919 → 911 個檔、0 錯誤；原始層 p1–p5 共 3,892,314,112 bytes、0 錯誤）。結論：**mesh 密碼在 `network/leave` 當下就離開 R（`ckeys/plan.go` 的 leave 只關無線電、不改寫 uci），下一次開機離開槽上的設定；恢復出廠後不在任何現存檔案裡**；**網路識別（`mesh_id`）恢復出廠後仍留在目前槽的設定裡**。原始層的殘留照 K2 只做紀錄。擁有者公鑰、三把 32B 金鑰、root 雜湊、紀錄本體在檔案層一個都沒有，與第一輪相同；使用者的 p6 備份檔雜湊前後不變。命中的位置與對照表在私有 repo（結果不公開）。**2026-12-06 下午補完擁有者 SSH 公鑰那一列**（47ee，探針自己認領、自己重置，11 PASS / 0 FAIL）：負對照（`ssh_keys.set` 之前 `authorized_keys` 裡沒有那把金鑰）→ `ssh_keys.set code=0 persisted=true`，`authorized_keys` 變成實驗室金鑰 + 擁有者那把 → 擁有者恢復出廠 → 回到 `f1` 之後**只剩實驗室金鑰，擁有者那把不見了**，紀錄回到 unclaimed。先前寫「bench 映像看不出來」的理由是錯的：實驗室金鑰只在判定**不是** valid 時由 rom 帶上（`ckeys/desired.go` `labKeys`），已認領的節點 `authorized_keys` 完全照 R 的清單寫（同檔 + `rstore/authcfg.go`），所以擁有者加的金鑰在這張卡上是分得出來的。**bench 卡仍驗不到**的只有「production rom 恢復出廠後這個檔是空的」（`labKeys` 在 production rom 回 nil），那一條由單元測試守著（`ckeys/desired_test.go`「lab keys on a bench rom only」、`desired_s9_test.go`），不是真機測試。沒做：這一輪原始層沒有掃 p6（上一輪掃過，且 p6 的 log 已被恢復出廠清空） |
| N11 | §6 | helper 在三個點各被 TERM 一次 → 行為照 §6；提交後那次用手機送，App 收到 `E_BUSY` → 找法 → 完成 | FR-N11 | 47ee | 通過，一點是模擬、一點沒做到（2026-12-06）：(a) 提交後立刻 TERM：helper 約 5 秒後由 procd 再啟動（`serving` 2 → 3）、節點隨後重開並收尾；App 收到的是 OK 不是 `E_BUSY`（`E_BUSY` 那一支只有單元測試 A2）。(b) 寫完 `reset-progress` 後被結束：**手動模擬**（停 helper、手動把 p5 掛成可寫並放 `reset-progress`、再啟動）→ log「a p5 mount left by an earlier helper was unmounted」、p5 掛載 0、節點仍是已認領、沒有重開；下一次重置照常。(c) 收尾刪到一半 TERM（`log/` 40,005 個檔，剩 31,448 時）：helper 再啟動後重做、`f1`、填充檔 0。**(d) `E_BUSY` 真機（2026-12-06，47ee）：撞到了，但不是在設計想的那個視窗。** 從程式讀出 `reset` 在到 store 之前有兩道閘門（`node/node.go` `dispatch`）：試用槽 → `EBusy`；`verdict != "valid"` → `EState`（只有 `claim.verify` 可在 `f1` 通過）。因此 **(i)** 認領的重開視窗內送 `reset` 回 `code 22`（節點：`verb reset refused: code 22 (#255 verdict "f1" — reset refused)`），**(ii)** 提交後再送一次 `reset` 也回 `code 22`（`dispatchR` 自己那道：factory HEAD + 本次開機 verdict 仍 `valid`）——也就是說「提交後的第二個請求」在真機上回的是 `E_REJECTED`（11）而不是 `E_BUSY`，App 走同一支分支。真正的 `code 7` 來自 `rwrite.Store.Reset()` 的 `Trial() || OTAArmed() || waitingReboot()`，要讓前兩道都過才到得了：**認領 → `valid` → `net.apply`（入網，提交後等重開）→ `network.leave`（立即生效，紀錄回到 `claimed`）→ 在那個等重開的視窗內送 `reset` → `RESULT reset code=7`，節點自己的話是 `verb reset refused: code 7 (rwrite: busy)`**（探針 `v20/state-layout/probes/fr-busy4-47ee.sh`）。同一個視窗裡第二個 `net.apply` 也回 7。入網的視窗內直接送 `reset` 回的是 `code 3`（`reset: the node is in a network — leave it first`，紀錄一提交就已在網路裡）。另一種 `E_BUSY`（提交後 helper 連線斷掉、由 provd 代答）是微秒級的競態，節點外驅不動，維持只有單元測試 A2；試用槽那一道也沒在這一輪驅動。每一輪前後都檢查擁有者的 p6 備份 sha256（不變），節點最後留在未認領 `f1`、不在任何網路 |

## 不在本版

| 設計 | 內容 | 原因 |
|---|---|---|
| §14 降版 | 舊映像在 R2 開機會一直等 | v3.0 前不對外，場上沒有舊映像；寫明 |
| §14 平台 | CM4、Pi 3 | CM4 在 v2.3；Pi 3 不支援 |
| §20 | 清 overlay、另一槽、按鍵、轉讓畫面、找回被移除的紀錄、誰有權、晶片端 | 使用者 2026-12-05 的範圍；#426、#95、#256 |
| §9 | 公開基準文件與協定文件的更新 | 隨實作的 PR（P4 那一列） |

## 設計的每一節都有列嗎

§3.1（R1、P1）；§3.2（R2–R8、P2）；§3.3（R9–R16、P3）；§3.4（R20–R34）；§3.5（R35、R36）；§3.6（A1–A10）；§4 狀態與轉移（R9、R12、R14、R15、R20–R33、R37）；§4 迴圈與死路（R15、R27、R30、R33、N4、N6、N9）；§5 依賴元件（R38、P3、A3、A7、A8、N3、N4、N9）；§6（R40–R44）；§7 階梯 L1–L6（N1、A2、N8、N11、P1 / R4、A7）；§10 擁有權（R13、R34）；§11 契約（R10、R11、P2、P4、A1、A4）；§13（R2、R6、R7、R13、R22、R34）；§14（R35、N1、N2、N5、不在本版）；§15 假設（N2、N3、N9、A9）；安全宣稱（R4、R12、R25、R30、P1、A4、N7、N10）。
