# #13 回歸測試對照表：預設金鑰擋板與 I-1 到 I-4、I-12

需求：#13 的兩格（「首開守衛的回歸測試」「§5 的已出貨保護 I-1 到 I-4、I-12 各有回歸測試」），上層是 `security-architecture.md` §5 與 §14（#13 那一列）。
這份表只加測試，**不改產品程式**。基準：main eb3588b（產品檔案同 d376ce9）。

「反向對照」欄：把產品裡那一項檢查拿掉（只在本機的工作目錄改，跑完還原），測試必須失敗；括號內是失敗時印出的那一行。

| 保護 | 要證明的事 | 測試 | 反向對照 |
|---|---|---|---|
| I-1 加入不在其中的網路要擁有者當場簽 | 不是擁有者簽的（陌生人、該網路的管理員）→ 拒絕；完全沒有擁有者簽章、只有存下來的物件 → 拒絕；第一版不能走更新那條路；擁有者自己簽的加入請求在離網之後原封重送 → 拒絕；每次拒絕後 R 沒有變 | 新 `TestI1JoinNeedsTheOwnerNow`（`node/i13_test.go`）；既有 `TestOwnerOpRules`、`TestOwnerOpSignedOverAnotherSessionsH`、`TestS4JoinResendC9`、`TestS5NotAMember` | 不檢查擁有者簽章（`sl3verbs.go` `ownerOpR`）→ FAIL（「join signed by the network's admin: code 0」） |
| I-2 已在網路裡只收下一版 | 不是現用版本的管理員簽的 → 拒絕；新版自己列一位新管理員並由他簽 → 拒絕；同一版再送、較舊的編號、跳號、接在別的設定後面、別的網路 id → 拒絕；R 沒有變、沒有存下待換版本 | 新 `TestI2OnlyTheNextVersionFromTheAdmins`；既有 `TestS5ForkRefusedN59`、`TestS5ChainThroughPendingN71`、`TestS5SwitchResendAndReplayN57` | 不檢查版本編號與上一版雜湊（`sl3net.go` `verifyChain`）→ FAIL（「the live version again: code 0」）；改成用新版自己列的管理員驗章 → FAIL（「v2 that names its own (new) admin … code 0」） |
| I-3 密碼包只給這一台、這個網路、這一版 | 寄給別台、別的網路 id、別的版本、不是管理員簽的 → 加入與更新都拒絕；R 沒有變 | 新 `TestI3SecretsOnlyForThisNodeNetworkAndVersion` | 不檢查目標節點（`secrets.go`）→ FAIL；不檢查網路 id 與版本（`node.go` `openSecrets`）→ FAIL；不驗密碼包的簽章 → FAIL（各自印出「join with secrets … was accepted」） |
| I-4 提交是原子的；試用開機期間不改狀態 | 提交的每一步斷電都只留下舊的或新的一份；試用中所有會改狀態的請求被拒 | 既有 `TestCommitCutAtEveryStep`、`TestCommitCutTwice`（`rstore`）、`TestTrialBusy`、`TestTrialRefusesEverything`；`tests/sl3/commit-lost-writes-255.sh` | 記在 `255-state-layout-trace.md`（S-pwr、N48、N53 各列）。真機：斷電 16 / 16（同表 S-pwr 列）、#461 |
| I-12 預設金鑰擋板 | R 不接受佔位值；判定不是 valid 時無線一律關；無線只在 converge 驗過設定之後才起 | 既有 `TestAuthRejectsInjection`、`TestDecodeValidatesRawCBOR`、`TestSL3RejectsBadValues`（`rstore`）、`TestNonValidIsLocked`、`TestNonValidIgnoresR`（`ckeys`）、`tests/sl2/wireless-gate-255.sh`；新的真機單元 `chk_key_guard_13`（每日驗證的 `key-guard-13`） | 真機單元的對照：把要找的字換成每台無線都有的 `ssid`（`DV_KG_WORD=ssid`）→ 兩項檢查都 FAIL。離線測試的對照記在 `255-state-layout-trace.md` |

## 在哪裡跑

- Go 測試：CI 的 prov-p1 工作（`go test ./...`），每個 PR 都跑。
- `chk_key_guard_13`：`scripts/daily-validation.sh` 的 `key-guard-13`，每台節點、不改狀態。它檢查的是「佔位金鑰沒有上線」：執行中的 hostapd / wpa_supplicant 設定檔沒有它；無線介面起來的節點，無線設定檔裡沒有它；判定不是 valid 的節點沒有無線介面起來。金鑰本身不會被印出來，只印數量。

## 這次沒有做的

- I-1 到 I-3 的真機黑箱（用測試金鑰從 BLE 送不合法的請求）：#254 時代的每日驗證單元在 #255 映像上要重做，列在 #255 ⑧；協定層的拒絕由上面的 Go 測試經同一個分派入口證明。
- 把佔位金鑰實際放到一台節點上看它不上線：R 本身就不接受（上表 I-12 的離線測試），真機上做不出這個狀態而不破壞節點；真機單元檢查的是結果。
- 「密碼只加密給通過當場證明的節點」（#13 的另一格）：等 #255 ⑥ 的晶片身分，不在這兩格。
- #13 原文的「確認 legacy 節點升級後仍在網路」：不再適用（`security-architecture.md` v5.4 §7：#255 映像不產生 legacy 節點，v1.6 的節點不升級到 v2.0）。
