# #255 v1.6 驗證單元退役對照（第 2 批）

上層：#255（成果二），`255-state-layout-trace.md` §11.4（v1.6 測項在 v2.0 上的去留）。

## 為什麼

v2.0 拿掉了 v1.6 的佈建機制：`batman-config-save`、v1 的 `.txn` 交易、overlay 的佈建紀錄、`halow-setkey` 寫 p5，以及只為它們存在的 7 個斷點（`seam` 的 `Txn1`…`ClaimBeforeShadow`）。舊的 DV 單元（`scripts/dv/*-254.sh` 等）都從 `pr_begin` 開始，而 `pr_begin` 要讀 `/etc/batman-prov/prov.meta`。v2 不寫這個檔（`provstore.WriteOverlay` 在產品程式裡沒有呼叫者），所以這些單元在 v2.0 節點上會在前置條件就失敗，不管它們要測的行為還在不在。不能跑的測試不能算覆蓋。

**擁有者的做法（2026-12-14）**：每支舊單元，用它檔頭說的用途對照現行追溯表：
- 有列涵蓋 → 退役；
- 沒有列涵蓋 → 加一條追溯列，加上一個新測試或指到既有測試；
- 然後拿掉這些單元。

範圍選 A（擁有者 2026-12-14）：`seam` 套件與 `-wbox` 變體當測試基礎設施留下，因為 H1 的晶片 DV 要用 `seam.Dir` 的 `se-fail` 縫與 wbox 晶片映像。只拿掉 7 個斷點和對照好的單元。

## 結果

102 列：47 支 v1.6 單元、`chain1`、`h4-onsite.md` 3 節，加上清單外另外判定的 51 支。

| 判定 | 數量 |
|---|---|
| 退役：現行追溯表已涵蓋（其中 25 列是部分涵蓋，缺的部分見 V 列與「留下的缺口」） | 41 |
| 缺：行為還在、但沒有追溯列或沒有測試 → 下面 V1–V9 | 9 |
| 不是測項（函式庫、工具、harness、自我測試、流程） | 48 |
| 仍有效、留下（`prov-sock-254`、`prov-sec-254`、`prov-provd-254`；`fault-injection.sh` 去掉 case p5） | 4 |

完整的逐支對照在附錄 A、B，是這次清理的依據。附錄是兩次唯讀調查的原文，行號是調查當時的 HEAD（`265c11ad`、`2264bad8`）。

## 新加的追溯列

| 列 | 行為（舊單元） | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| V1 | 成員不能改國碼：`settings.set` 鍵 2 與 `network/update` 鏈上的國碼（不同或沒有）都回 `EReject`＋理由 14，R 不變；同一條鏈帶現用國碼就收（`prov-country-join`、`prov-settings` ST15） | 新 `node/country_test.go` `TestCountryKeptWhileMember` | 拿掉 `sl3net.go` `verifyChain` 的國碼比對 → FAIL「network/update with another country: code 0 reason 2」；拿掉 `sl3verbs.go` `settingsR` 的 `rec.Net != nil` 檢查 → FAIL「settings.set country JP while a member: code 0 reason 0」 | ✅ 離線 |
| V2 | provd 與 helper socket 對惡意客戶端的上限：連線槽、握手速率、frame 大小、socket 目錄的擁有者與連結、錯的 peer（`prov-provd-wbox`） | 既有 Go：`provd` `TestSlots`、`TestGlobalHandshakeRate`、`TestHTTPHandshakeRate`、`TestHTTPHandshakeOwnQuota`、`TestReassemblerAborts`、`TestStatusPerSessionRate`、`TestIDProveOncePerConnection`；`sock` `TestOversizeAndMalformedClose`、`TestPrepareDirRefusals`、`TestFifthConnectionClosed`、`TestAcceptRate`、`TestWrongPeerClosed`、`TestIdleConnectionClosed`；`cmd/batman-provd` `TestFrameLimit*` | ⚠️ 用各測試自己 PR 的負對照，這次沒有重跑 | ✅ 離線；真機只看到 helper 的接受速率生效（6c89 2026-12-14 log「connection closed: more than 5 new connections a second」，見 `255-radio-owner-probes.md` 第 1 批 E14）。provd 被反覆結束 → ROT F3 T15（既有，缺） |
| V3 | 整隊狀態：鍵 8 自己的 MAC、鍵 9 鄰居、回答大小；`status.get` 與節點實況一致（`prov-status-diag` SD1、SD6） | 既有 Go：`node/peers_test.go` 20 個（`TestPeersFromRealCaptures`、`TestPeersAnswerSize`、`TestPeersNeverListsItself` …）；`provd` `TestStatusOwnerMemberAnon`、`TestStatusScopeAndErrors` | ⚠️ 同 V2 | ✅ 離線；❌ 兩台真機互看沒有單獨驗，排進第 3 批的 ⑧ |
| V4 | 惡意更新包：連結、路徑穿越、清單外的檔、多一段 gzip、尾巴資料、大小與中介資料不符、解壓上限（`prov-update` UD8） | 既有 Go：`node/updwork_test.go` `TestUpdateMaliciousPayloads`（17 種）、`TestUpdateDecompressionBound`、`TestUpdateRootLargerThanSlot` | ⚠️ 同 V2 | ✅ 離線。寫入中被結束（UD9）屬 `405-trace.md` L5、L19（#405 的列，待寫） |
| V5 | 試用的健康條件：helper 啟用卻沒在跑 → 不認定；helper 停用 → 認定＋警告；provd 沒有本次開機的 `provd-stable` → 不認定；provd 停用 → 認定＋警告；沒有 `inet fw4` → 不認定；BLE 不健康只警告一次、不擋（`prov-autocommit-p3` AC3／AC6／AC8、`prov-ac-flap` (a)、`prov-ac-ble`） | 新 `tests/sl2/autocommit-health-255.sh`（14 例，從真的 `batman-autocommit` 抽出 `health_ok` 與 BLE 那一段） | 七個突變各自 FAIL：拿掉 helper 在跑的檢查、fw4 檢查、provd-stable 檢查；BLE 改成會擋；BLE 不寫警告；拿掉 BLE 健康行的 60 秒新鮮度；拿掉「同一次開機只警告一次」的閂鎖 | ✅ 離線 |
| V6 | 只有真的 OTA 會寫 `ota-armed.mesh`（不是 procd 呼叫、沒有 `upgraded`、沒有正在跑的 sysupgrade → 不寫；舊檔一律先刪）（`prov-ac-forge`） | 既有 CI `dv-sbx … armmesh`（`tests/prov-p1/sbx/cases/armmesh.sh`） | 既有突變 `armmesh:no-joined`（CI 同一步） | ✅ CI |
| V7 | 真 BLE 上的分框：MTU、畸形與超大 frame、未配對中央（`prov-gatt`） | 既有 Go：`TestFrameLimitFollowsAcquireNotifyMTU`、`TestFrameLimitFixedAtSubscription`、`TestFrameLimitPerDevice`、`TestReassemblerAborts`、`TestSplitVector` | ⚠️ 同 V2 | ✅ 離線；❌ 真 BLE 排在到場那次（和「上鎖節點的 BLE」一起） |
| V8 | 藍牙壞掉時改走 8095（HTTP 後備）與恢復後收回（`prov-http`） | 既有 Go：`TestHTTPFallback`、`TestHTTPListenGate`；`439-web-services-trace.md` #6、#18 | ⚠️ 同 V2 | ✅ 離線；❌ 真機的時間點（藍牙停 300 s 才聽）排在到場那次 |
| V9 | 不能移除最後一位擁有者；移除開啟者會結束維護模式（`prov-owner`；N65） | 既有 Go：`TestS4Owners`、`TestS6OpenerRemoved` | ⚠️ 同 V2 | ✅ 離線；✅ N65 真機 2026-12-14（6c89，見 `255-state-layout-trace.md` N65 列） |

## 留下的東西

- `seam` 套件：`Dir`（晶片 `se-fail` 縫）、`Marker`（`--version` 第 2 行，韌體建置靠它認 prov_test 映像）、`Enabled`、`SafeForTests`。只拿掉 7 個斷點與 `seam.Arm`。
- `-wbox` 的建置、lint、產品裡的 `wbox_gate_*` 與卡片 stamp：H1 晶片 DV 要用。
- **跨 repo 的讀取者（對照表漏列，2026-12-14 審查 B1 才找到）**：韌體的 `scripts/check-prov-test-gate.sh:97,138` 與它的自我測試 `scripts/test-prov-test-gate.sh`，要求 prov_test 版的 helper 帶有 `killpoint …: armed` 字串。這個字串隨斷點一起沒了，所以下一次 `-wbox` 建置會被閘門擋下（是擋下，不是放過）。
  - 一般建置不受影響：release helper 的 killpoint 字串 0 次。
  - 修法跟第 3 批的韌體 repin 同一個 PR：閘門改成要求標記（晶片變體再加 `se-fail seam`），自我測試用新的 feed 重建，再做一次 `--wbox test` 建置。在那之前不做任何 `-wbox` 建置。
- 三支仍有效的單元：`prov-sock-254`（helper socket 的權限與 PEERCRED，補 ROT G8 的測項欄）、`prov-sec-254`（helper uid、socket 目錄、金鑰檔權限）、`prov-provd-254`（provd 開機、重生、依賴重啟、dbus 權限、RPA、廣播內容）。它們需要的 `prov-254.sh` 函式與節點端函式庫也留下。

## 留下的單元在真機上（2026-12-14）

三支單元原本只在節點 04 上跑，04 已不在台架上，所以 v2.0 上從沒跑過。這次直接以 `NODE`／`PEER` 呼叫（和 `bchk_prov_254` 的呼叫方式相同）；整套驗證的預檢沒有用，因為它會擋「兩台韌體 commit 不同」（feed 都是 `d0159d2`）。

| 受測 → 中央 | prov-sock | prov-sec | boot-provd | respawn | dep-restart | sec-dbus |
|---|---|---|---|---|---|---|
| 47ee（檔案）→ 6c89，手機 App 開著 | 4／1 FAIL ⚠️ | 11 PASS | 25／2 FAIL／2 INV | 12／1 INV | 50／8 FAIL／1 INV | 14／2 FAIL |
| 47ee → 6c89，App 停掉（`am force-stop`），其他不變 | 5 PASS | 11 PASS | **38 PASS** | **16 PASS** | **57 PASS** | **17 PASS** |
| 6c89（晶片）→ 47ee，App 停掉 | 5 PASS | 9／2 FAIL → 修正後 10 PASS＋1 INVALID（key-perms 交給 H1） | 31／2 INV ❓ | 12／1 INV ❓ | 57 PASS | 17 PASS |

- **手機 App 的 BLE 連線**：App 開著時，provd 一廣播，4 秒內就有中央連上（`adv withdrawn reason=connect`），廣播的檢查因此 FAIL。翻轉測試：只把 App 停掉 → 全部 PASS。我試過兩種開頭的自動偵測，都抓不到 App 的間歇連線，所以沒有放進單元；daily-validation 那一段的說明寫明，跑之前要先停掉附近的 App。
- **prov-sock 的 1 個 FAIL**：用錯的 uid 連進來時，helper 有拒絕（log「refused: peer uid 65534」）。但 provclient 在重試連線時寫入失敗（`write: broken pipe`），直接結束，沒有印出 `CONN-CLOSED`。之後兩次（App 停掉，47ee 和 6c89 各一次）都 PASS；App 只影響 BLE，不碰 helper socket，所以判斷是時序競爭。provclient 已改成「寫入時發現連線已被關」也算 `CONN-CLOSED`。新的 `tests/tools/provclient/closed_test.go` 用一個 accept 後立刻關閉的 socket 穩定重現這個情況：舊寫法下測試程式以「write: broken pipe」結束（就是真機上那一行），新寫法 PASS。
- **prov-sec 在晶片節點**：原本的判定只看檔案後端的身分檔，晶片節點沒有 `identity/`，所以 2 個 FAIL。修正後，判定先讀 `/rom/etc/batman-build` 的 `BATMAN_PROV_BACKEND`：
  - 晶片映像改查「沒有 `node.key`／`ecdh.key` 私鑰檔」。key-perms 那段在晶片上沒有判，單元因此是 INVALID、不是 PASS（第二輪審查 MAJOR 1：DV 總表只看 UNIT 那個字）；`/dev/i2c-1` 權限的晶片版判定排在 H1。
  - 跑的時候若有設 `DV_CHIP_NODES`，主機端會核對它和節點 `/rom` 戳記說的後端是否一致，不一致就 FAIL（負對照：把 47ee 列成晶片節點 → FAIL）。
  - 負對照的綁定若沒有回 `BOUND`，判 FAIL，不再把判定的 FAIL 當成負對照通過。
  - 這是 2026-12-14 審查的 M1、M2：原本的做法是登記已知失敗，但那條在 log 裡比對不到，而且若生效，也會蓋掉檔案節點上真的身分檔 FAIL。已撤回。
  - 修正後：6c89 為 10 PASS＋1 INVALID；47ee 為 12 PASS，負對照確實綁上、判定 FAIL。
  - 47ee 第一次重跑多了一個「provd 收尾 15 秒內沒有廣播」：App 那時又開著，停掉後再跑 → 11 PASS。
- ❓ **6c89 受測時 boot-provd／respawn 的 INVALID**：47ee 當中央時報「AMBIGUOUS 2 advertisers」，可以重現（2 次）。但同一段時間從兩邊單獨掃描，都只看到 1 個帶 UUID 的廣播者。試過「掃描前清掉 bluez 快取」，沒有改善，已撤回。原因未查明，留在 #255 的待辦。
- prov-sec 每次會在 `/tmp/run/batman-dv/wbox/` 留下一個空的暫存目錄（tmpfs，重開就沒了），也記在 #255 的待辦。
- `prov-rpa-254`（約 50 分鐘）屬於破壞性整套，排在第 3 批 ⑧。

## 留下的缺口（部分取代的那幾列，沒有新測試）

這些列的舊單元只有一部分被涵蓋，剩下的部分都要真機或到場才能做，記在 #255 的到場清單或既有的「缺」列：
- 認領提交的真機斷電（SLT「認領提交被切」，❌ 既有）。
- 執行中套用的兩台入網：ROT T1-join、T8-join、B4 T4（既有，缺）。
- bluetoothd、dbus 重啟後 BLE 回來：由留下的 `prov-provd-254` 的 dep-restart 測。dropbear 重啟後的金鑰登入：沒有列，⚠️ 由每天用 ssh 間接看到，不算測試。
- 試用中經 BLE 讀到 STATUS 鍵 4 = updating：到場 BLE。

## 第 3 批補記（2026-12-15，最終映像 `2.0.2-wsl.21` 上的 ⑧）

第 2 批附錄 B 末尾寫著「❌ `setsid-race-254.sh`、`addr-defer-reconcile-254.sh` 沒有判定」，那時沒追完就合併了。第 3 批的 ⑧ 把兩支都跑成 FAIL，判定如下：

| 單元 | ⑧ 的結果（main `221b9cbc` 的 harness） | 判定 | 依據 | 測試 |
|---|---|---|---|---|
| `setsid-race-254` | `FAIL pre-claim-lock image: … (no batman-prov-lock)` | **留下，修判斷**：它測的 `addr_defer_release` 仍在 v2 的 `batman-slot commit` 裡（`feed/batman-provision/files/usr/sbin/batman-slot:872, 880-893`），壞的只是 `cl_fixed` 認舊映像的方法；改成和 tier A 一樣認 `batconverge`（`scripts/dv/claim-lock-254.sh:15`） | 原始碼 | 47ee wsl.21：`RESULT setsid-race-254 PASS`（映像寫法負載下 100/100；對照 nodetach 0/30、old-delay 0/30）；負對照＝⑧ 的 FAIL |
| `adr-reconcile-254` | `FAIL not at rest: want=defer env=present openmanetd=up` | **退役**：它要求靜止時 `want=stock`（`scripts/node/addr-defer-reconcile-254.sh:72`），#463 O1 之後一律 `defer`（`batman-addr-defer:16,57-59,73`），和已退役的 `pty-commit-254` 同一個原因 | 原始碼＋⑧ 的節點回報 | 沒有新測試：需求已不存在（同 `pty-commit` 那一列） |

另外，同一天最終映像上的完整 ⑧ 讓兩項過時的單元現形（#439 之後、#274 之後），一併處理：

| 單元 | 結果 | 判定 | 依據 |
|---|---|---|---|
| `soak-http-mesh` | 6c89 經 mesh 讀 47ee 的 :8098：ok=0 fail=168 | **退役**：#439 之後節點只放行 `tcp dport { 22, 53, 8095 }`（`feed/batman-prov/files/batman-input.nft:22`），承載容器的 port 由 #167 仲裁打開；harness 臨時起的 :8098 依設計被擋。⚠️ **沒有替代**：`soak-cot-289` 的產生器在 OTS_NODE 自己的容器裡、連自己的 8089，流量不經 mesh（審查 2026-12-16 更正我原先「改由 soak-cot-289 負責」的錯誤說法）；這個兩台共用網路線的 bench 上也沒有任何負載能保證走 mesh。**v2.0 的 soak 不測 mesh 上的負載**，列在 #255 待辦，要一個兩台之間沒有共用網路線的 bench | 實測＋原始碼 |
| `drift-detect-156` | `verify-profile.sh not found` | **留下，修路徑**：通用檢查程式自 #274 起隨映像出貨在 `/usr/lib/batman/verify-profile.sh`；照 `deploy/ots/verify-profile-ots.sh` 的找法 | 修後 47ee：假容器 `rc=1`（DRIFT）PASS |

⚠️ 沒查：`addr_defer_release` 在 #463 之後還會不會改變 openmanetd 的環境（`want` 一律 `defer` 時，重新 `start` 可能不再有差別）。若它已沒有作用，是產品的死碼問題，不屬於這份退役對照；記在 #255 的清單。

## 附錄 A：47 支 v1.6 單元的對照（第一次調查）

（以下是調查原文，未改寫；之後的更正在附錄 B §3。）

#### 0. 先驗清單本身（§11.4 表 SLT:327-333 對 v16units.txt）

- §11.4 點名的單元都在清單裡，**除了**：
  - `prov-chain1` → 清單沒有；實際檔名是 `scripts/dv/chain1-254.sh`（已補進下表）。
  - 「6 支離線自我測試」→ 表上沒有列名字。用 `batman-config-save|\.txn|killpoint|txn-[1-5]|wtxn` 搜 `test-*.sh` 只找到 **5 支**：`scripts/dv/test-bench-p5-254.sh`、`scripts/dv/test-h4-undo.sh`、`scripts/dv/test-prov-update-254.sh`（CI `ci.yml:130`）、`scripts/test-prov-p1-stubs.sh`（`daily-validation.sh:246,248`）、`tests/judges/h4/test-undo-ud-254.sh`。⚠️ 第 6 支無法確定；候選：`scripts/dv/test-acflap-254.sh`（ac-flap 判定的離線測試）、`test-slot-guard-254.sh` / `test-dut-254.sh`（引用 chain0、chain1、sshkeys-cut 等名字）。
- 清單多出 3 支 §11.4 沒點名的（檔名比對帶進來）：`scripts/dv/prov-base-254.sh`、`scripts/dv/prov-netjoin-fleet-254.sh`、`scripts/node/prov-misc-254.sh`。都依賴 `prov-254.sh`／`-wbox`，一併列入。
- ⚠️ **§11.4 清查不完整**：`scripts/dv/prov-dv-254.sh:52-111` 的 `PROV_B_UNITS` 還排了 47 支以外的單元，而且它們都 source `prov-254.sh`：`prov-ac-noarm`、`prov-ac-forge`、`prov-ac-ble`、`prov-downgrade`、`prov-downgrade-left`、`prov-forget-orphan`、`prov-gatt`、`prov-provd`（rpa）、`prov-p3-verbs`、`prov-settings`、`prov-owner`、`prov-bundle-gate`、`prov-autocommit-p3`、`prov-http`；tier A 的 `prov-sock`、`prov-sec`、`prov-boot-provd`、`prov-respawn`、`prov-dep-restart`、`prov-sec-dbus`（`daily-validation.sh:324-330`）；另有 `fresh-254.sh`、`claim-lock-254.sh`、`pty-commit-254.sh`、`slot-guard-254.sh`、`eh13-pre-254.sh`、`eh15-ethsim-254.sh`、`prov-normalise-254.sh`、`link-grace-329.sh`（被 prov-254.sh source）。拿掉 `prov-254.sh` / `prov-dv-254.sh` 會一起弄壞這些；它們沒有在這份表裡判定。

#### 1. 對照表

| 舊單元（路徑） | 用途（檔頭一行，自己的話，≤ 25 字） | 綁著的已拿掉機制 | 對應的追溯表列（檔名 + 列號/編號 + 該列的測項名） | 判定 |
|---|---|---|---|---|
| `scripts/dv/eh12-push-provd-254.sh` | 探針：bind 上去的 provd 會不會變成 jail 內那支 | `-wbox` test payload | — （量的是 harness 能力 E-H12，不是產品行為） | 不是測項（harness 探針） |
| `scripts/dv/prov-254.sh` | prov tier-B 單元的主機端函式庫 | `-wbox`、killpoint、`.txn` 檢查 | — | 不是測項（函式庫）；⚠️ 另有 20 多支非清單單元依賴它（§0） |
| `scripts/dv/prov-ac-flap-254.sh` | helper 一直結束的試用不可提交、期限退回 | `-wbox helper-flap` | PV2:209「autocommit 試用中 沒有 `provd-stable` → UNHEALTHY → 期限到 REVERT」（真機 S4）；PV2:187 S4；SLT:149 `tests/sl2/autocommit-sl2-255.sh` | 退役：已由上一欄取代（部分：(b) provd 不穩定這一半有真機；(a)「`svc batman-provhelper down`」這一條健康條件沒有列） |
| `scripts/dv/prov-ac-fleetchan-254.sh` | 試用的入網閘門雙向（入網→HELD；頻道錯→退回） | `-wbox chan` | SL7 M3（`tests/sl7/arm-mesh-255.sh`，要求／不要求鄰居 7 例）；SL7 D9、D10（真機：radio 模式認定；連著 mesh 設旗標、單獨試用 → 退回） | 退役：已由上一欄取代（部分：「試用頻道和 R 不同」這個突變沒有對應列） |
| `scripts/dv/prov-ac-radio1off-254.sh` | HaLow 關掉的試用即使 hold 也會退回 | `-wbox radio1-off` | SL7 D10 的對照（設旗標時連著 mesh → 單獨試用 → 571 s 退回「mesh not joined/reachable」）；SL7 M3 | 退役：已由上一欄取代（部分：「hold 不擋退回」只有 `fault-injection.sh` R4，不在追溯表） |
| `scripts/dv/prov-base-254.sh` | 快照／還原機制自己的正負對照 | p5 overrides、overlay 紀錄的快照 | — （測 harness） | 不是測項（harness 自我測試） |
| `scripts/dv/prov-bench-s0-254.sh` | 建 bench 基準狀態 S0（fresh／restore／slota／toa） | `batman-config-save`、v1 認領紀錄 | — | 不是測項（bench 工具） |
| `scripts/dv/prov-bootfinish-retry-254.sh` | 開機時 forget 失敗由 helper 有界重試補完 | v1 `.txn`、`halow-setkey --forget-mesh` | SLT:134「S11 暫時性失敗重來最多 2 次」`TestBootRetriesTransientStage1`、`TestBootTransientStage1Bounded`；ROT A3（失敗 → 重開 → S11 → 回報，F2 真機 n=1） | 退役：已由上一欄取代（v2 沒有 `.txn`，開機由 R 收斂） |
| `scripts/dv/prov-chain0-254.sh` | bypass 開機不建立、不寫任何佈建狀態 | `batman-config-save --save` 的拒絕 | SLT:31 bypass：**N4b** `TestBootBypass` + 真機 build 46（`f5 bypass`、p5 寫入 0） | 退役：已由上一欄取代 |
| `scripts/dv/chain1-254.sh`（§11.4 寫 `prov-chain1`） | 新卡試用、未認領 OTA、認領後 OTA 整條鏈 | v1 `.seeded`／stage-1 閘門、`batman-config-save` | SLT:11/54 N18（第一次開機，新）；SLT:200 N75（新卡 OTA，真機 ✅）；SLT:202 N78、SLT:253 N80（認領後 OTA 身分與設定不變，真機 ✅） | 退役：已由上一欄取代（部分：試用中 02 經 BLE 讀到 STATUS「updating、後四碼」沒有列） |
| `scripts/dv/prov-claim-254.sh` | 認領後上鎖、replay／重設輪替、拒絕、日誌無秘密 | `batman-config-save`、v1 shadow 密碼回傳 | ROT A1 T1-claim（真機 n=1）；PV2 P50/P51（真機認領、登入）；SLT:184 N60 `TestS4RootResetTwice`；PV2 P31/P34/P36；13R I-1；SLT:138 `chk_sl_login_255`；PV2 P44 `scripts/test-mac-canary-255.sh` | 退役：已由上一欄取代（部分：真節點上「重新認領／改名被拒」與檔案節點 `claim/replay` 沒有做，PV2:96 寫明）。⚠️ **循環引用**：SLT:14 F3-li「既有 claim.replay 測項」、SLT:55 T3「既有 claim 系列」、PV2:88 P44「`prov-claim-254.sh` 第 8 步」指的就是這支，退役時這三列的測項欄要改寫 |
| `scripts/dv/prov-claim-kp-254.sh` | 認領寫進 p5 後斷電；空 authorized_keys 拒絕；ClientChal 負對照 | killpoint `claim-after-persist`、`-wbox helper-clientchal` | SLT:299「認領提交被切」（離線 `TestCommitCutAtEveryStep`／`CutTwice`／`LostWrites` 涵蓋；真機 ❌）；PV2 P31/P34/P36（錯的證明被拒） | 退役：已由上一欄取代（部分：認領的真機斷電仍 ❌；「空 authorized_keys 拒絕認領」是 v1 legacy 營運者金鑰的規則，⚠️ 推斷 v2 已無此情境：`node/`、`cmd/batman-provhelper/` 找不到這條檢查） |
| `scripts/dv/prov-country-join-254.sh` | network/update 換國碼要被拒、其他照套 | R 載具的 v1 紀錄（`prov.cbor`、`.txn`） | 無。產品碼仍有這條：`node/sl3net.go:86`、`node/sl3verbs.go:365`（`ReasonCountryJoin=14`，`node/settingsset.go:20`）；`*_test.go` 搜不到對應測試 | 缺：規格沒寫到的現場情境 —「成員換國碼（update 或 settings.set）被拒、R 不變」；應進 13R I-2（只收下一版的規則旁）或 SLT §9 S5 列 |
| `scripts/dv/prov-dv-254.sh` | 把 prov 單元排成 daily-validation 的 suite | 清單裡的 killpoint 單元 | — | 不是測項（suite 清單）；`daily-validation.sh:169-170` source 它 |
| `scripts/dv/prov-leave-after-join-254.sh` | 入網後立刻離網，電台確實關、沒有孤兒 | v1 setkey／netifd 視窗、`.txn` | SLT:177 **N70**（入網 → 離網 → 開機 valid，`TestS4LeaveKeepsCfgN70`，真機 build 53）；SLT:131 讀回確認、SLT:136 N40 無線閘門 | 退役：已由上一欄取代（部分：真機上「離網後空中沒有 mesh」沒有獨立一列） |
| `scripts/dv/prov-leave-ota-254.sh` | 已離網的節點 OTA 試用不被 mesh 擋 | `-wbox helper-noleave`、p6 mesh 標記 | SL7 M3（radio／沒有標記 → 不要求鄰居）；SL7 D9 | 退役：已由上一欄取代（部分：「離網過的節點」本身沒有真機列，D9/D10 是沒鄰居、曾入網） |
| `scripts/dv/prov-legacy-upgrade-254.sh` | 沒佈建過的舊節點升到 V 仍是 legacy | `-wbox rc9-unclaimed`、v1 p5 | SLT:17/30/69 F7/T16「v2.0 不做（使用者 2026-12-01 拿掉 v1.6 轉換）」；13R:26「#255 映像不產生 legacy 節點，v1.6 的節點不升級」 | 退役：已由上一欄取代（需求已取消） |
| `scripts/dv/prov-lock-failsecure-254.sh` | 認領後、寫 shadow 前斷電 → 回來仍上鎖 | killpoint `claim-before-shadow`、`-wbox helper-exit1` | SLT:102 F1/F5 拿不到存取（N12、N4）；SLT:106「一律 fail-closed」（N9、N20、N21、N28）；439 #3（判定缺／過期／格式錯 → 拒絕）；SLT:299（認領提交被切，真機 ❌） | 退役：已由上一欄取代（部分：認領提交的真機斷電沒做） |
| `scripts/dv/prov-misc-254.sh` | autocommit 乾跑各分支、helper／bluetoothd／dbus／dropbear 重啟 | `-wbox misc-l38/l38r/l42/l43/l51` | L38/L42/L43/L51 → SL7 M1–M4（`tests/sl7/arm-mesh-255.sh`；**M4 引用 `tests/wbox/test-derive-misc.sh`**）；L11 → SLT:192（helper respawn，N19、N50、N52）；L3 → `ota-trace.md` §7 boot-reasons | 退役：已由上一欄取代（部分：L9/L10 bluetoothd／dbus 重啟後 BLE 回來、L27 dropbear 重啟後金鑰登入，追溯表沒有列 → 見 §2） |
| `scripts/dv/prov-netjoin-254.sh` | 入網要擁有者操作、套用值正確、長動詞不擋唯讀 | release／`-wbox helper-nojoinop`、v1 overlay 紀錄 | 13R I-1（擁有者當場簽，Go）；ROT B4 T4（唯讀動詞最多被擋約 9 s，節點，**測試未寫**）；ROT A1 T1-join（缺，等 47ee）；ROT G11、PV2 P44（金鑰不進 log） | 退役：已由上一欄取代（部分：真機入網 T1-join 與 B4 都還沒有測試） |
| `scripts/dv/prov-netjoin-fleet-254.sh` | 兩台同時佈建進同一網路、mesh 不斷 | v1 net-apply、overlay 紀錄 | SLT:195 S7 真機回歸（兩台 R 金鑰 mesh、ok(joined)、S5 兩台換鑰）；ROT A1 T1-join、F9 T8-join（兩台，缺） | 退役：已由上一欄取代（部分：執行中套用的兩台入網還沒做） |
| `scripts/dv/prov-netupdate-254.sh` | 交易中 on-join 讓路、txn-3 斷電、舊 secrets 被拒 | killpoint `txn-3`、`batman-config-save --on-join` | 斷電 → SLT:291-297 N6/N48（`TestCommitCutAtEveryStep`、真機 Shelly 33+6 次）；舊 secrets → 13R I-3 `TestI3SecretsOnlyForThisNodeNetworkAndVersion`、SLT:179 N59；on-join → 機制已不存在（SLT:93 N39：rootfs 沒有 `batman-config-save`） | 退役：已由上一欄取代 |
| `scripts/dv/prov-ota-254.sh` | 成員 OTA 把佈建帶到新槽 | `-wbox 96-noprov`、96 的 v1 複製 | SLT:202 N78（OTA 新槽同一身分，真機 ✅）；SLT:253 N80（OTA 前後設定逐鍵相同，真機 ✅）；SLT:195 N26 | 退役：已由上一欄取代 |
| `scripts/dv/prov-overlay-corrupt-254.sh` | overlay 佈建紀錄壞了由 p5 重建 | `-wbox helper-norebuild`、v1 overlay 紀錄 | SLT:94 N5/N22「converge 是承載鍵最終寫入者」（真機 `bchk_sl_drift_255` 6/6）；SLT:202 N78「overlay 每次由 R 蓋回」 | 退役：已由上一欄取代（v2 的 overlay 不是紀錄） |
| `scripts/dv/prov-overlay-wipe-254.sh` | overlay 清掉後仍是同一台、同一份佈建 | `-wbox 96-norestore` | SLT:146 **N42**（新 overlay 第一次開機頻道 = R，真機 ✅）；SLT:202 N78；SLT:94 N5/N22 | 退役：已由上一欄取代（部分：認領後 `firstboot -y` 沒有真機列；新 overlay 由 OTA 新槽驗過） |
| `scripts/dv/prov-powerloss-254.sh` | network/update 每個交易點斷電，開機補完 | killpoint `txn-1..5`、`.txn`、`batman-config-save --save` | SLT:291-297 N6/N48/N49（離線每步切、切兩次、寫入遺失；真機 50 次）；13R I-4；ROT E7 T14（執行中套用每步斷電，節點，缺） | 退役：已由上一欄取代 |
| `scripts/dv/prov-powerloss-legacyjoin-254.sh` | legacy 節點首次入網斷電 → 還回營運者設定 | killpoint `txn-2`、`.txn` 快照 | legacy 情境不存在（13R:26、SLT:17 F7）；斷電本身 SLT:291 N48 | 退役：已由上一欄取代 |
| `scripts/dv/prov-powerloss-rejoin-254.sh` | 離網後再入網時斷電 → 再次 forget | killpoint `txn-2`、`.txn` | SLT:291-294 N48（提交點前 = 沒做，R 仍是「離網」那一代）；SLT:177 N70 | 退役：已由上一欄取代 |
| `scripts/dv/prov-provd-wbox-254.sh` | provd 受攻擊時的限制（DoS、連線數、frame 大小、握手速率、sockdir） | `-wbox test`（prov_test provd） | 部分：PV2 P11（`E_RATE`，helper 端）；ORT A9（只在**假節點**守這些限制）；ROT F3 T15（provd 重啟，節點，缺）。Go 測試存在但不在任何追溯表：`provd/route_test.go:569 TestGlobalHandshakeRate`、`provd/http_test.go:391 TestHTTPHandshakeRate` | 缺：規格沒寫到的現場情境 — 惡意 BLE／sock 客戶（佔滿連線、超大 frame、握手洪水、sockdir 被換成連結、provd 被反覆殺）；應進 PV2（或新的 provd 安全段），列現有 Go 測試並補真機 |
| `scripts/dv/prov-sshkeys-cut-254.sh` | ssh_keys.set 跨斷電／save 失敗仍被追蹤 | `batman-config-save` hook、v1 `--save` | SLT:174 **N52**（`TestCloseReadOnlyP5SurvivesRespawn`、`TestS4SSHKeys`，真機 build 53）；SLT:291 N48 | 退役：已由上一欄取代 |
| `scripts/dv/prov-status-diag-254.sh` | status.get 與節點一致、診斷包無秘密、整隊狀態 | `batman-config-save --check`（p5_saved） | SD4 → SLT:313 E13（診斷包搜 7 個秘密 0 命中，真機 ✅）；SLT:352 T22（`status.get` 的 health／storage）；SD6 整隊狀態：Go `node/peers_test.go`（20 多個）但**沒有追溯表列** | 缺：規格沒寫到的現場情境 — SD6「整隊狀態（鍵 8 自己的 MAC、鍵 9 鄰居 ≤ 30 s、回答 ≤ 8112 B）在兩台真機互相看得到」與 SD1「status.get 與節點實況一致」；應進 PV2 或 SLT §9（status 契約） |
| `scripts/dv/prov-trial-busy-254.sh` | 試用中不收任何改狀態的動詞 | `-wbox helper-notrial` | SLT:176 **N53** `TestTrialRefusesEverything`（真機 build 53：code 7）；13R I-4；ORT R2 | 退役：已由上一欄取代 |
| `scripts/dv/prov-update-254.sh` | 更新：測試金鑰清單被拒、鎖釋放、17 個 UD 拒絕／寫入／中斷 | bench wsl.36（v1 映像）、`batman-config-save` | 部分：SLT:187/190 N65/N26（維護模式 OTA，真機 ✅）；SLT:188 N72；SL7 F4/D6（低於下限拒絕）；405 P1–P3（包內容格式，待寫）；405 K5（開發信任不被客戶機器信任，待寫）；SLT:211 I7（ota-gate 鎖） | 缺：規格沒寫到的現場情境 — UD8 惡意更新包（路徑穿越、連結、裝置檔的 tar）、UD9 寫入中被殺；應進 405（payload 契約）。⚠️ 405:109 C7 把這支列為 `bootinfo` 的讀者，退役時要改 C7 |
| `scripts/dv/prov-wbox-nocommit-254.sh` | 節點自己絕不把 -wbox 映像變成已提交槽 | `-wbox 96-noprov`、`nohold` | SL7 T3（`tests/sl7/slot-floor-255.sh`：另一槽是 wbox → 不試）；CI `tests/prov-p1/wbox-gate.sh`（`ci.yml:154`，不在追溯表） | 退役：已由上一欄取代（部分：若 `-wbox` 變體整個拿掉，產品閘門 `wbox_gate_*` 要一起決定留或拿；留就保留 CI 的 wbox-gate.sh） |
| `scripts/fault-injection.sh` | payload／autocommit／guardian 的破壞性故障注入 | 只有 case `p5`（`:538` 起，`batman-config-save --check`、`halow-setkey --ap` 持久化） | case p5（reflash 後設定還在）→ SLT:253 N80、SLT:202 N78（真機 ✅） | 仍有效、不綁已拿掉機制（F1/F2/R1–R4/S1/C1/C2 測 payload 與 autocommit，沒用到已拿掉機制；只退役 case p5 與 `daily-validation.sh:2317,2322-2323` 的 `reflash-survives-config-202`） |
| `scripts/node/p5-follows-202.sh` | p5 在一個 tick 內跟上執行中設定 | `batman-config-save --on-join／--check`、joinwatch 存 p5 | SLT:93 N39（只有 helper 寫 p5；rootfs 沒有 `batman-config-save`）；SLT:165/194 N14（普通開機 p5 寫入 0）；SLT:244 N82 | 退役：已由上一欄取代（需求反過來：v2 的 p5 不跟 overlay） |
| `scripts/node/p5-onjoin-263.sh` | on-join 每次變更最多掛 p5 一次 | `batman-config-save --on-join` | SLT:194 N14；SLT:244 N82（R 每次開機最多被 CC 寫一次，真機 ✅） | 退役：已由上一欄取代 |
| `scripts/node/prov-base-254.sh` | 節點端快照／比對／還原 | p5 overrides、overlay 紀錄、config-save 鎖 | — | 不是測項（函式庫；CI `ci.yml:166-169` 的 4 支 prov-base 測試在測它） |
| `scripts/node/prov-lease-254.sh` | prov lease 與 deadman | stage `prov-wbox-254.sh` | — | 不是測項（函式庫）；⚠️ `scripts/node/ble-lib-254.sh:12,208`、`prov-ethsim-254.sh`、`ud9-watch-254.sh` 也用它 |
| `scripts/node/prov-misc-254.sh` | prov-misc 乾跑分支的節點端 | 同 dv/prov-misc | — | 不是測項（dv/prov-misc 的節點端） |
| `scripts/node/prov-p1-254.sh` | P1 helper 的唯讀判定（tier A） | v1 `prov.meta`、`batman-config-save`、sysupgrade backup 清單 | SLT:12/13/77 `sl-verdict`（`chk_sl_verdict_255`）；PV2:126 記錄它在 v2 映像上已 5 項 FAIL | 退役：已由上一欄取代。⚠️ PV2:88 P44 引用它的第 6 步（log 洩漏），改指 `scripts/test-mac-canary-255.sh` |
| `scripts/node/prov-p9-254.sh` | preflight P9：殘留、-wbox 槽 | `-wbox` 槽、killpoint 殘留 | — | 不是測項（preflight）；CI `ci.yml:58-59` `tests/prov-p1/p9-judge.sh`；`dv-preflight.sh:111-128`；405:109 C7 列為 `bootinfo` 讀者 |
| `scripts/node/prov-rbarm-254.sh` | wbox-nocommit 的 rollback arm（節點端） | `-wbox` 槽 | — | 不是測項（wbox-nocommit 的節點端；CI `ci.yml:68` `tests/prov-p1/rbarm.sh`） |
| `scripts/node/prov-rbarm-launch-254.sh` | 分離啟動 rollback arm | 同上 | — | 不是測項（同上） |
| `scripts/node/prov-sampler-254.sh` | leave-after-join 的 1 Hz 取樣 | v1 setkey 視窗 | — | 不是測項（leave-after-join 的節點端） |
| `scripts/node/prov-undo-lib-254.sh` | undo 執行器 | killpoint 解除（segment 1） | — | 不是測項（函式庫；`tests/judges/h4/test-undo-lib.sh`、`test-undo-ud-254.sh` 測它） |
| `scripts/node/prov-wbox-254.sh` | 測試 helper bind 與 killpoint | killpoint、`-wbox` payload | — | 不是測項（函式庫） |
| `scripts/node/setkey-persists-202.sh` | 金鑰／頻道檢查、立即持久化到 p5 | `halow-setkey` 寫 p5、`batman-config-save` | SLT:199 **N74**（要求持久化被拒，`tests/prov-p1/setkey-checkonly-txn.sh`）；13R I-12 `TestSL3RejectsBadValues`（R 拒收壞值） | 退役：已由上一欄取代（部分：⚠️「頻道對國碼不合法被拒」在 v2 的寫入路徑有沒有測試沒查到） |
| `docs/validation/h4-onsite.md` §5 | §7 探針：nft v7 規則下 8095 只從手機 AP 進 | （P3 v7 規則；不綁本次拿掉的機制） | 439 #6（lo 以外：22、8095 通；80/443/… 不通，N1b/N1c、W2）、#24（三側到不了管理介面，到場 D1）、#25 | 退役：已由上一欄取代（⚠️ 需求已改：439 讓 8095 從所有非 lo 介面通，h4 的「mesh/eth 上擋 8095」不再是規則） |
| `docs/validation/h4-onsite.md` §6 | E-H13 壞 rootfs → panic → 回原槽 | （不綁） | SL7 D2（開進被停用的槽 → panic 紀錄、108 s 回到預設槽，真機 ✅） | 退役：已由上一欄取代 |
| `docs/validation/h4-onsite.md` §7 | 收工：s0_assert、P9 乾淨、回填 | — | — | 不是測項（流程步驟） |

#### 2. 「缺」的列（含「部分」留下的缺口）

判定為「缺」的 4 列：
1. `prov-country-join-254` — 成員換國碼（network/update 或 settings.set）被拒、R 不變。產品有（`node/sl3net.go:86`、`sl3verbs.go:365`），測試與追溯列都沒有。→ 13R I-2 旁或 SLT §9。
2. `prov-provd-wbox-254` — provd 面對惡意客戶的限制（2 個連線槽、10 s 握手、513 B／8192 B、每分鐘 20 次握手、sockdir 擁有者／連結、`nojail`、CTRL 加密讀、provd 被反覆 SIGKILL 時試用仍健康）。Go 測試部分存在、沒有追溯列、沒有 v2 真機。→ PV2。
3. `prov-status-diag-254` — SD6 整隊狀態兩台真機互看、SD1 status.get 與節點一致。Go `node/peers_test.go` 有、沒有追溯列。→ PV2 或 SLT §9。
4. `prov-update-254` — UD8 惡意更新包 tar、UD9 寫入中被殺、UD-T1 release 映像拒絕測試金鑰清單（405 K5 待寫）。→ 405。

「部分取代」留下、建議寫進對應追溯表的小缺口：
- `prov-misc` L9/L10/L27：bluetoothd／dbus／dropbear 重啟後 BLE 與 ssh 回來 → SLT:192「依賴重啟」列只列 helper、provd、joinwatch、batpower。（目前只有非清單的 v1.6 單元 `prov-dep-restart-254` 在測。）
- `prov-ac-flap`：健康條件 (a)「helper 不在」→ SLT:149 autocommit 列。
- `chain1`：試用中 STATUS 鍵 4 updating 經 BLE 讀到。
- `prov-claim`／`claim-kp`／`lock-failsecure`：認領提交的真機斷電（SLT:299 ❌）；真機重新認領／改名被拒；檔案節點 `claim/replay`。
- `prov-netjoin`／`netjoin-fleet`：ROT T1-join、T8-join、B4 T4 都還是「缺」（等 47ee）。
- `prov-leave-after-join`／`leave-ota`：離網後空中沒有 mesh、離網節點 OTA 試用，沒有獨立列。
- `setkey-persists-202`：頻道對國碼不合法的拒絕。

#### 3. 判定計數（51 列 = 47 支 + chain1 + 現場 3 節）

| 判定 | 數量 |
|---|---|
| 退役：已由上一欄取代（含標「部分」者 22 列） | 31 |
| 缺：規格沒寫到的現場情境 | 4 |
| 不是測項（函式庫／框架／harness／流程） | 15 |
| 仍有效、不綁已拿掉機制 | 1（`fault-injection.sh`，只退役 case p5） |

另：「6 支離線自我測試」不在 51 列內；找到的 5 支見 §0，都測 harness 的 v1 路徑，隨單元一起退役（`test-prov-update-254.sh` 在 CI `ci.yml:130`、`test-prov-p1-stubs.sh` 在 `daily-validation.sh:246,248`，要一起拿掉呼叫）。

#### 4. 要跟著單元一起拿掉（或改）的東西

##### 4.1 `seam` 套件 — ⚠️ 不能整包刪
- 7 個點：`feed/batman-prov/src/seam/points.go:8-18`（`Txn1`…`ClaimBeforeShadow`）；`seam_provtest.go:138-183` `Arm`、`:187-191` `At`；`seam_release.go:14` `Arm`、`:17` `At`；`hook_provtest.go:13` `ArmForTest`、`:25` `Names`；測試 `seam_provtest_test.go`（280 行）、`seam_release_test.go`。
- helper 的呼叫：`feed/batman-prov/src/cmd/batman-provhelper/main.go:284` `seam.Arm(logf)`。
- **仍在用、要留下的**：`seam.Dir` — 晶片後端的 se-fail 縫 `cmd/batman-provhelper/sefail_s11_provtest.go:25`（及 `sefail_provtest_test.go:20-47`）；`seam.Marker` — `main.go:281-282`、`:403-404`（`--version` 第 2 行，firmware build gate 靠它認 prov_test 映像）；`seam.Enabled` — `version_test.go:24`；`seam.SafeForTests`／`IsSafeForTests` — `node/main_provtest_test.go:14`、`cmd/batman-provhelper/safe_provtest_test.go:14`。結論：只拿掉 killpoint（points、Arm、At、ArmForTest、Names、`main.go:284`），套件留著。
- 註解過時：`feed/batman-prov/src/se608/fail_provtest.go:7-8` 說 se-fail 由 `seam.Arm` 讀 killpoint 檔，實際是 `sefail_s11_provtest.go:25` 讀獨立的 `se-fail` 檔。
- CI：`ci.yml:199-201`「prov_test seams（killpoints, version marker）」那一步要改說明。

##### 4.2 `-wbox` 變體在哪裡定義
- 建置：firmware repo 的 `build-board.sh --wbox <name>`（不在本 repo；`docs/design/254-h23-harness.md:106`），讀 `tests/wbox/helpers.list` 的 tag；`feed/batman-prov/Makefile:24` 有對應註解。
- 變體本身：`tests/wbox/*.patch`（11 個：test 以外 helper-clientchal、helper-exit1、helper-flap、helper-notrial、radio1-off、misc-l38、misc-l38r、misc-l42、misc-l43、misc-l51）、`tests/wbox/helpers.list`、`tests/wbox/gen/{gen.sh,edits.pl}`。
- 工具與 lint：`scripts/lint-wbox.sh`、`tests/wbox/test-lint-wbox.sh`（CI `ci.yml:39,71-72`）；`scripts/lib/wbox-derive.sh`、`tests/wbox/test-derive-misc.sh`（CI `ci.yml:148`）；`scripts/dv-prov-tools.sh`；`tests/wbox/test-wslx-retry.sh`；`scripts/lib/protected-set.txt`。
- ⚠️ **SL7 M4 的測項就是 `tests/wbox/test-derive-misc.sh`**（`255-sl7-trace.md:39`）：拿掉前先改 M4 的測項欄。
- 產品內的閘門（是否一起拿掉要決定）：`feed/batman-provision/files/usr/sbin/batman-slot:862,895-924,938,964-970,1067`（`wbox_stamp`／`wbox_gate_self`／`wbox_gate_target`）；`feed/batman-provision/files/usr/bin/batman-autocommit:612-619,659`；卡片寫入工具 `scripts/lib/wbox-stamp.sh`，被 `scripts/build-ab-image.sh:37-38,121-122`、`scripts/build-gpt-ab-card.sh:19-20,61-62` 使用；CI `ci.yml:137,153-155`（`tests/prov-p1/wbox-gate.sh`、`card-wbox.sh`）。SL7 T3 也把「wbox」列為不試的條件。
- provd 測試建置：`feed/batman-prov/files/batman-provd-test.init`、`cmd/batman-provd/testenv_provtest.go`（provd-wbox、eh12 用）。

##### 4.3 `rstore/commit_test.go` 的 lkg／wtxn 段
- `feed/batman-prov/src/rstore/commit_test.go:88-119` `TestCommitCleansAndKeeps`：`:88-89` 註解、`:93` 寫 `lkg`、`:97` 寫 `wtxn`、`:108` 斷言 `lkg`、`wtxn` 沒被碰。這個檔裡沒有 `.txn`。
- 同一件事的其他地方：`rstore/commit.go:168` 註解（「identity/, wtxn and .t16-progress are never touched」）；`rstore/sl3_test.go:206-211`（stray lkg）；`node/sl3net.go:11` 註解「The v1 path (netUpdate, wtxn) stays for a v1 helper until S7」（過時）。

#### 5. 誰在呼叫這些單元（拿掉前要改的呼叫者）

- `scripts/daily-validation.sh`：`:169-170` source `prov-dv-254.sh`；`:318-330` 2f2 段（`PROV_B_UNITS`、tier A prov 單元）；`:365,372,374` `CL_B` 的 `prov-claim-254`、`chain1-254`；`:277` 註解提 `prov-provd-wbox-254`；`:972,2285-2286` `p5-onjoin-263`；`:2118-2120,2299-2301` `p5-follows-202`；`:2136-2145` setkey D2 區塊 source `fault-injection.sh` 的函式；`:2156,2187,2316,2319-2320` `setkey-persists-202`；`:2309` suite 名單含 `p5-follows-config`；`:2317,2322-2323` `reflash-survives-config-202`（= fault-injection case p5）；`:246,248` `test-prov-p1-stubs.sh`。`fault-injection.sh` 的其他 case（`:425-466` 等）保留。
- `.github/workflows/ci.yml`：`:39,71-72` lint-wbox；`:58-59` `p9-judge.sh` + `prov-p9-254.sh`；`:60-65` `test-ud9-watch-254.sh`、`test-ud-recover-254.sh`（real prov-254.sh）；`:67-68` `tests/prov-p1/rbarm.sh`；`:69-70` `tests/prov-p1/misc-dry.sh`；`:71-` prov-254 host helpers 離線；`:125-130` `test-prov-update-254.sh`；`:137-155` wbox derive／gate／card-wbox；`:165-169` prov-base 四支（`scripts/node/prov-base-254.sh`）；`:199-201` prov_test seams；`:316-318` `p3-update-shape-string.sh`（`prov-254.sh pr_cddl_nu`）；`:350-356` dv-sbx（`prov-unit-96`、prov_test seams）。`:280-290` 的 `setkey-checkonly-txn.sh` 是 **N74 現行測項，要留**。
- `tests/`：`tests/prov-p1/{p9-judge,rbarm,misc-dry,prov-base-statecmp,prov-base-mask,prov-base-stateset,prov-base-names,p5-restore-ns,p3-update-shape-string,lib-host}.sh`、`tests/judges/{h3-judges,sd6-judge,gatt-judges}.sh`、`tests/judges/h4/{test-undo-lib,test-undo-ud-254}.sh`、`tests/wbox/*`、`tests/tools/provclient/{net.go:45,239, blackbox.sh:6}`、`tests/tools/peer/gattjudge.py:413`（後兩者只在註解提單元名）。
- 其他腳本：`scripts/dv-preflight.sh:111-128`（P9）；`scripts/dv/bench-254.sh:3,8`；`scripts/dv/fresh-254.sh`；`scripts/dv/claim-lock-254.sh:8,11,44,49-53`；`scripts/dv/test-slot-guard-254.sh`、`test-dut-254.sh`、`test-pr02-254.sh`、`test-restore-254.sh`；資料檔 `scripts/dv/data/{slot-sites.tsv,slot-sites-converted.txt,p3-how.tsv,p3-units.tsv,ud-recover-v*.txt}`；`scripts/validation-known-failures.txt:11,19-26,34-35,46,50`；`scripts/tmp-trust-allowlist.txt`（多行）；`scripts/rundir-paths.txt:102`。
- Makefile：4 個（`feed/batman-{payload-host,prov,provision,reboot}/Makefile`）沒有引用任何單元；只有 `feed/batman-prov/Makefile:24` 提到 `-wbox` 建置。
- 追溯表本身引用這些單元（要改測項欄）：SLT:14、SLT:55-56、SLT:59、SLT:67、SLT:157（「既有 v1.6 測項…在 v2.0 映像上全部重跑」）；PV2:88 P44、PV2:96 P50（「DV 的 prov 單元」）；405:109 C7、405:305-306；SL7:39 M4。

#### 6. 方法與限制

- ✅ 依據：每支單元的檔頭（`awk` 取開頭註解）；追溯表以 `grep` 關鍵字找列後讀該列（截到每行約 300 字）；產品碼與呼叫者以 `git grep` 查，行號是 `265c11ad` 的。
- ⚠️ 推斷：「空 authorized_keys 拒絕認領」已無此情境、h4 §5 的 8095 規則已被 439 取代、country 拒絕沒有測試、第 6 支自我測試是哪支——都是以 grep 找不到為依據，沒有讀完整份設計。
- ❌ 沒做：沒有跑任何腳本或測試；沒有判定 §0 列出的 20 多支非清單單元。

## 附錄 B：清單外 51 支的對照（第二次調查）

#### 0. 範圍怎麼找的

- `git grep -l -E 'prov-254\.sh|prov-lib|prov-wbox-254|prov-lease-254|prov-base-254|prov-dv-254'`，扣掉 `v16units.txt` 的 47 支、扣掉 `docs/`（設計與審查紀錄）與 `scripts/dv/data/`（資料檔）→ 下表 51 列。
- 第一份 §0 已提過、這裡不重判：`scripts/dv/test-prov-update-254.sh`、`scripts/test-prov-p1-stubs.sh`、`scripts/dv/test-h4-undo.sh`（屬於那「5 支離線自我測試」，隨 prov 單元退役）。
- `scripts/dv/owner-reset-255.sh` 被 grep 帶進來，但只在註解（`:43`）提到 `prov-254.sh pr_pc`；它只 source `mac-255.sh`（`:39`）。**不依賴**，不列。
- `scripts/test-dv-ble-254.sh`（suite `harness-ble-254`）不 source 這些函式庫，但呼叫 `link-grace-329.sh`、`tests/judges/{gatt,h3}-judges.sh`；列在那幾列的呼叫者。

##### 0.1 一個決定性的事實：`pr_begin` 在 v2.0 節點上跑不起來
- `pr_begin`（`scripts/dv/prov-254.sh:752`）在快照前讀 `pr_meta_state` = `/etc/batman-prov/prov.meta` 的 `state=`（`:543`），讀不到就「start prov state unreadable」結束（`:772-773`）；預設還會跑 `pr_make_legacy`（`:788`，靠 v1 helper 的「case 9 legacy」）。
- v2.0 不寫這個檔：`provstore.WriteOverlay`（`feed/batman-prov/src/provstore/provstore.go:389`）在非測試程式裡**沒有呼叫者**（✅ `git grep`）；`rstore/rstore.go:110-125` 只在沒有 `/v2/HEAD` 時讀 p5 上的 v1 `prov.meta`，當成 factory-pending。PV2:126 也記錄了 `prov-p1-254.sh` 在 v2 映像上因為找 `prov.meta` 而 5 項 FAIL。
- ⚠️ 推斷（沒跑）：所以**每一支呼叫 `pr_begin` 的單元在 v2.0 節點上都會在前置條件就 FAIL**，不論它測的行為還在不在。下表「仍有效」只給不經 `pr_begin` 的單元。
- 同一個原因也打到 `prov-provd-254.sh` 的 `last4()`（`:81-87`，讀 `prov.meta`），見 §1 該列。

#### 1. 對照表

欄位同 `v16map.md` §1，多一欄「呼叫者」。

##### 1.1 `PROV_B_UNITS` 多出來的 tier-B 單元（`scripts/dv/prov-dv-254.sh:52-111`）

| 舊單元（路徑） | 用途（≤ 25 字） | 綁著的已拿掉機制 | 對應的追溯表列 | 判定 | 呼叫者 |
|---|---|---|---|---|---|
| `scripts/dv/prov-ac-noarm-254.sh` | 成員試用沒有 arm 紀錄 → 要鄰居 | v1 `prov-state` 的 `member:*` 分支（`batman-autocommit:478-482`）；`pr_begin`／`pr_member`（v1 net-apply） | SL7:38 **M3**（`tests/sl7/arm-mesh-255.sh`：沒有／別次／別槽 → 要求鄰居，7 例）；SL7:57-58 D9、D10（真機） | 退役：已由上一欄取代（#255 映像走 `armed_mode_rule`，`batman-autocommit:493-500`） | `prov-dv-254.sh:57`；`prov-chain0-254.sh:7`（註解） |
| `scripts/dv/prov-ac-forge-254.sh` | 只有真的 OTA 能寫 radio 模式 | `pr_begin`、`pr_ota_b`（只是 harness）；**測的機制還在** | 無。SL7:36-38 M1–M3 只測 `batman-slot` 的 `arm_mesh_record`；`platform-ab.sh:85,104-121` `_ab_arm_mesh`（root sysupgrade 路徑的第二個寫入者，`batman-slot:1001-1003` 註解寫明兩者並存）的「非 root／非 procd 呼叫不寫」沒有任何列 | 缺：規格沒寫到的現場情境 — 本機程序偽造 `ota-armed.mesh` 的 radio 模式讓試用免鄰居；應進 SL7 §4.6（M 段）。單元本身要換掉 `pr_begin` 才能跑 | `prov-dv-254.sh:58` |
| `scripts/dv/prov-ac-ble-254.sh` | 試用中 BLE 不健康只 WARN 不擋 | `pr_begin`、`pr_ota_b`、prov-base `state-set ble-ok`（harness）；**測的機制還在**（`batman-autocommit:633-641`；`ble-ok` 由 `health/health.go:217` 寫） | 無（SLT:149 autocommit 列只寫 verdict／f5） | 缺：規格沒寫到的現場情境 —「ble-ok 在、BLE 壞 → 只 WARN 一次、照樣認定」；應進 SLT:149 autocommit 列（或 PV2 S4 的依賴表） | `prov-dv-254.sh:59` |
| `scripts/dv/prov-downgrade-254.sh` | 已認領節點降回 v1.5 仍上鎖 | v1 `prov.meta`、`identity/prov`、`lock-status`；舊映像 1.5.12-wsl.9 | SLT:191 **N17**（舊映像遇到較新的 R → 拒絕、不改寫，真機 ✅）；SLT:265 使用者 2026-12-03「降版用 v2.0 的映像測，不測 v1.6」 | 退役：已由上一欄取代。⚠️ `docs/design/255-608b-impl.md:225,296,298` 把它列為晶片／檔案映像互換的測項（H1），退役時要改那三列 | `prov-dv-254.sh:62` |
| `scripts/dv/prov-downgrade-left-254.sh` | 舊 helper 讀含 Left 的 v1 紀錄 | v1 紀錄的 key 12 `Left`、v1 helper | SLT:191 N17 | 退役：已由上一欄取代（v1 紀錄格式不存在了） | `prov-dv-254.sh:63` |
| `scripts/dv/prov-forget-orphan-254.sh` | forget 遇孤兒 mesh 介面的升級處理 | `halow-setkey --forget-mesh`（v1 wireless txn 的離網；v2 的 Go 程式不呼叫 halow-setkey，只剩 v1 路徑 `node/settingsset.go:31-42`） | SLT:177 N70（入網→離網，真機）；ROT F4 T16（netifd 重啟／不回，節點，缺） | 退役：已由上一欄取代（部分：⚠️「孤兒 mesh netdev」在 v2 的執行中套用路徑會不會出現沒查；ROT F4 T16 還是缺）。節點端 `scripts/node/prov-orphan-254.sh` 一起退 | `prov-dv-254.sh:65-66` |
| `scripts/dv/prov-gatt-254.sh` | 04 provd 的 GATT 分框回歸 | `pr_begin`（含 `pr_make_legacy`）；**測的機制還在**（provd BLE 分框、MTU、管線、未配對的連線） | 部分：Go `cmd/batman-provd/bluez_framelimit_test.go:25,59,78`（`TestFrameLimit*`）、PV2:84 P40（假節點 `tests/tools/peer` 的 selftest）— 都不是真機、MTU 以外沒有追溯列 | 缺：規格沒寫到的現場情境 — 真 BLE 上惡意／畸形分框（Q1–Q7）、8192 B 訊息、1000 筆管線、未配對中央的讀寫；應進 PV2（BLE 傳輸段）。單元要換掉 `pr_begin`（⚠️ 未認領狀態對 E2 的必要性沒查） | `prov-dv-254.sh:71`；`daily-validation.sh:277`（註解）；離線 `tests/judges/gatt-judges.sh`（`test-dv-ble-254.sh:86`）、`ci.yml:111` |
| `scripts/dv/prov-p3-verbs-254.sh` | P3 新動詞存在（W 對照） | P3 的 helper 動詞表、pre-P3 映像辨識 | PV2 整張（proto v2 的動詞與錯誤碼）；SLT:203 N79 | 退役：已由上一欄取代（判 pre-P3 映像的 harness 檢查） | `prov-dv-254.sh:94` |
| `scripts/dv/prov-settings-254.sh` | settings.get／set 各列（ST） | `pr_begin`（PR_BASE=member）、v1 settings 錯誤碼對照（`hERejectR` 24） | ST4 → ROT:14 A1 **T1-ap**（不重開生效）；ST10 → 13R I-12 `TestSL3RejectsBadValues`、`TestS4SettingsSet`（`node/sl3_s4_test.go:473`）；ST13 → ROT:46/51 D1、D6、G4（暫存的 uci，`TestRuntimeStagedBeforeKeysIsF0`）；ST15 → 見 §3（Go 有、追溯表沒有） | 退役：已由上一欄取代（部分：ST15「成員改國碼被拒」只有 Go、沒有追溯列 — 與 `prov-country-join-254` 同一個缺口；ST17 改名 E_UNSUPPORTED 沒查 v2 行為 ⚠️） | `prov-dv-254.sh:95` |
| `scripts/dv/prov-owner-254.sh` | 不能移除最後一位擁有者 | `pr_begin`（PR_BASE=member） | Go `TestS4Owners`（`node/sl3_s4_test.go:571-573`：最後一位 → `EForbidden`）；產品 `node/sl3verbs.go:630-637`（找不到 → `EForbidden`；只剩一位 → `EForbidden`）。**沒有追溯列**（grep `TestS4Owners`、「最後一位」0 筆） | 退役：已由上一欄取代（部分：`TestS4Owners` 應補進 SLT 的 S4 擁有者列；OW5「移除不存在的擁有者」v2 在 R 待寫時改走 `flushR`，Go 沒看到這一支的測試 ⚠️） | `prov-dv-254.sh:97` |
| `scripts/dv/prov-bundle-gate-254.sh` | 已認領節點 `/cgi-bin/bundle` 403 | p6 `prov-state` 給 CGI 判斷、`/etc/batman-dev-open` | 439:22 **#6**（lo 以外 80／443 不通 → 主機根本到不了 CGI）；SLT:140 `TestDevOpenIgnoredOn255`（dev-open 不開門）；SLT:313 E13（診斷包內容） | 退役：已由上一欄取代（BG4「status 仍 200」在 439 規則下本來就不成立） | `prov-dv-254.sh:99` |
| `scripts/dv/prov-autocommit-p3-254.sh` | 試用健康：helper、provd、fw4 | `pr_begin`（PR_BASE=member）；**測的機制還在**（`batman-autocommit:565`「no firewall」、`:568-572` helper down／disabled、`:575-577` `provd-stable`） | 部分：PV2:209 S4（沒有 `provd-stable` → UNHEALTHY → REVERT，真機）；SLT:149（只有 verdict／f5） | 缺：規格沒寫到的現場情境 — AC3「helper 停了 → 不認定」、AC6「provd 被停用 → 認定＋WARN」、AC8「`inet fw4` 不在 → 不認定」；應進 SLT:149 autocommit 列（第一份 `prov-ac-flap` 的「(a) helper 不在」缺口同一列） | `prov-dv-254.sh:100`；`prov-ac-flap-254.sh:16`（註解） |
| `scripts/dv/prov-http-254.sh` | BLE 壞 5 分鐘 → 8095 後備 | `pr_begin`（PR_BASE=member）；**測的機制還在**（provd HTTP 後備；`feed/batman-prov/files/batman-http.nft:9-20`） | 部分：Go `provd/http_test.go:259` `TestHTTPFallback`、`:236` `TestHTTPListenGate`；439:22 #6、439:34 #18（防火牆重載後結果相同，W4／W10／W8）；ORT:72 P1（經 8095 一例）。「藍牙停 300 s 才聽、恢復後 50–120 s 關」與 HT13 nft 表重載後各一份沒有真機列 | 缺：規格沒寫到的現場情境 — 藍牙死掉時 App 改走 8095 的時間點與收回；應進 PV2 或 439（#18 旁） | `prov-dv-254.sh:102` |

##### 1.2 tier A（`daily-validation.sh:324-330`，每次跑，不經 `pr_begin`）

| 舊單元（路徑） | 用途（≤ 25 字） | 綁著的已拿掉機制 | 對應的追溯表列 | 判定 | 呼叫者 |
|---|---|---|---|---|---|
| `scripts/dv/prov-sock-254.sh` | 誰能連 helper 的 socket | 無 | ROT:100 **G8**「非 root 碰不到 RUNDIR、helper socket」→ 測項 NT-o，**欄位是「—」（沒有測試）**；Go `sock/sock_test.go:42,67,102`（`TestAllowedPeer`、`TestWrongPeerClosed`、`TestPrepareDirRefusals`）不在任何追溯表 | **仍有效**：真節點上的 socket 權限與 PEERCRED（`sock/sock.go:210` 的 log 行 v2 還在）。可以直接當 ROT G8 的真機測項。用到 `prov-254.sh` 的：頂層設定（`DUT`／`dut mac`／`bench_ip`、`NODE`、`SSHO`、`PCD`、`TOOLS`）、`ok`／`no`、`q`、`qr`、`pr_pc_place`（`:863`）、`pr_result`（`:694`）；外加 `bench-254.sh` 的 `dut`／`bench_ip` 與 provclient 的 `sock-as`（`tests/tools/provclient/main.go:599`） | `daily-validation.sh:324`（只在 `is_node04`） |
| `scripts/dv/prov-sec-254.sh` | helper uid、socket 目錄、金鑰權限 | 無（`pw bind`／`unbind-all` 是通用的 bind，不是 killpoint） | SLT:254 N81（以 nobody 嘗試 26 項，真機 ✅ — 有 RUNDIR、p5、主機金鑰，沒有 helper socket 目錄與 `identity/*.key`）；SLT:188 N72（root socket 0600、471 讀不到 RUNDIR）；Go `TestPrepareDirRefusals` | **仍有效**（檔案節點）：v2 的覆蓋層仍有 `identity/{node.key,ecdh.key,claim.secret,sn}`（`keystore/keystore.go:31`、`identity.go:18`）。晶片節點沒有 `node.key` → 依 `255-608b-impl.md:221` 改判 `/dev/i2c-1`。用到：`pr_lock`、`pr_acquire`（→ `pr_stage`、`pl`、`pr_undo_others`）、`pr_release`、`pr_on_exit`、`pr_pc_place`、`pw`（`prep`、`bind`、`unbind-all`）、`mono`、`q`、`qr`、`say`、`ok`／`no`、`pr_result`；節點端 `scripts/node/prov-sec-254.sh`、`ble-lib-254.sh`、`prov-lease-254.sh`、`prov-undo-lib-254.sh`、`prov-wbox-254.sh`（只用 prep／bind／unbind-all）。⚠️ judge 的「socket 目錄裡只有 helper.sock」沒在 v2 上確認 | `daily-validation.sh:325` |
| `scripts/dv/prov-provd-254.sh`（6 個 arm：`boot-provd`、`respawn`、`dep-restart`、`sec-dbus`、`rpa`、`adv-data`） | provd 開機、重生、依賴重啟、dbus 政策、RPA | 無已拿掉的產品機制；**但 `last4()`（`:81-87`）讀 v1 `/etc/batman-prov/prov.meta`** → v2 上 boot-provd／respawn／rpa（`:134,193,295`）會 FAIL「prov state unreadable」，sec-dbus（`:269`）會略過有 02 那一半 ⚠️ 推斷；`dep-restart` 不呼叫，照跑。`ADVID_PUSH`（`:102-124`）推 prov_test 二進位，只限兩個舊映像 | PV2:201 **把 `prov-p2-254.sh helper-down`（本單元 dep-restart 的節點判定）列為現行測項**（helper 的 socket 目錄 × provd）；SLT:192「依賴重啟」列（N19、N50、N52，只有 helper／provd 轉送／joinwatch／batpower）；ROT:80 F3 **T15**（provd 重啟，節點，缺）；Go `cmd/batman-provd/bluez_n1_test.go:94` `TestT2_StaleAfterGraceLoggedOnce`（#329 N1 30 s 斷線）、`provd/helperlog_test.go:14`（退避）。bluetoothd／dbus 重啟、dbus 政策、RPA 輪替**沒有列**（第一份 §2 `prov-misc` L9/L10/L27 同一缺口） | **仍有效**：測的是 v2 節點上活著的 provd／BLE 行為，PV2 S4 還引用它。要改：`last4()` 改用 `provclient info` 的 `state=`（或 STATUS 本身）判斷要不要對 key 5；拿掉 `ADVID_PUSH`。用到 `prov-254.sh` 的：`field`、`inv`、`ok`／`no`、`say`、`mono`、`q`、`qr`、`pw`（`prep`、`push-helper`、`push-provd`、`set-provd-env` — 只在 `ADVID_PUSH`）、`pr_lock`、`pr_acquire`、`pr_lease_renew`、`pr_release`、`pr_on_exit`、`pr_pc_place`、`pr_result`、`lg_mark`、`lg_log`、`lg_guard`、`lg_age_say`（＋ `link-grace-329.sh` 的 `lg_judge`／`LG_LINE`／`lg_last_w`／`lg_age`）。節點端：`scripts/node/prov-p2-254.sh`、`prov-p2-central-254.sh`（02）、`ble-lib-254.sh`、lease 一組。晶片節點：`identity/sn` 不在，見 `255-608b-impl.md:216` | `daily-validation.sh:326-329`（boot-provd、respawn、dep-restart、sec-dbus）；`prov-dv-254.sh:73`（`prov-rpa-254` = `prov-provd-254.sh rpa`）；`advid-judge-329.sh:4,96`；`tests/judges/h3-judges.sh:6,49` |

##### 1.3 任務點名的其他檔案

| 舊單元（路徑） | 用途（≤ 25 字） | 綁著的已拿掉機制 | 對應的追溯表列 | 判定 | 呼叫者 |
|---|---|---|---|---|---|
| `scripts/dv/fresh-254.sh` | 新槽節點的主機端共用函式 | `prov-base-254.sh p5-restore`／`overlay-restore`（`:137,154-155,165,176`）、v1 認領 | — | 不是測項（函式庫）；它的兩個使用者 `chain1-254`、`prov-bench-s0-254` 都在第一份判退役 → 一起退。`lint-mac-255.sh:16` 把它算成 4 個簽章迴圈之一 | `chain1-254.sh:42-43,80`；`prov-bench-s0-254.sh:48,125-126,143`；`test-dut-254.sh`、`test-restore-254.sh`、`test-slot-guard-254.sh:107-117` |
| `scripts/dv/claim-lock-254.sh` | claim-lock 修正的 suite 檔 | `batman-prov-lock`（v2 換成 `batconverge`；feed 裡已沒有 `etc/init.d/batman-prov-lock`） | tier A `chk_prov_lock_rest_254`：在 #255 映像上直接印 PASS「replaced by batconverge」（`:28-29`），實際檢查在 SLT `sl-verdict`（`chk_sl_verdict_255`） | 不是測項（suite 檔）。⚠️ 在 v2 上：`bchk_setsid_race_254`、`bchk_prov_claim_254` 先過 `cl_fixed`（`:20-21`，要 `batman-prov-lock`）→ **永遠 FAIL「pre-claim-lock image」**；`bchk_adr_reconcile_254`、`bchk_pty_commit_254` 測的位址延遲釋放已被 #463 改掉（見 pty-commit 列）。整支連同 `setsid-race-254.sh`、`addr-defer-reconcile-254.sh`（不在本次範圍，沒判）一起處理 | `daily-validation.sh:157-158`（source）、`:358`（prov-lock-rest）、`:365-375`（CL_B 五支）；`test-slot-guard-254.sh:358-359` |
| `scripts/dv/pty-commit-254.sh` | PTY 下 commit 仍釋放位址延遲 | `addr_defer_release` 期待 commit 後 `want=stock`（`:9-11`） | 463:71 **O1**（`batman-addr-defer why` 一律 `ours`、任何狀態都 defer，綠；產品 `feed/batman-provision/files/usr/libexec/batman-addr-defer:16,57-59,73`） | 退役：已由上一欄取代（需求反過來：#463 之後 commit 不再回到 stock，這支的「20 s 內 want=stock」在現行 main 上必 FAIL ⚠️ 推斷，沒跑）。不 source `prov-254.sh`，只 source `slot-guard-254.sh` | `claim-lock-254.sh:48` ← `daily-validation.sh:375`；`test-slot-guard-254.sh:332-348`（抽它的程式做 lint） |
| `scripts/dv/slot-guard-254.sh` | 每個 rollback／重開都在節點再驗一次 | 無 | — | 不是測項（函式庫）；**要留**：現行單元也用它 — `timeset-kill-174.sh`、`bt-uart-305.sh:18-19`、`ble-254.sh:9`、`brewrite-254.sh:13`、`fault-injection.sh`、`addr-defer-reconcile-254.sh:8`；`daily-validation.sh:2375` | 見左；離線測試 `test-slot-guard-254.sh` |
| `scripts/dv/eh13-pre-254.sh` | E-H13 前置：壞 rootfs 的 apply | `pr_begin`、`pr_end wrote-b` | SL7:50 **D2**（開進被停用的槽 → panic → 108 s 回預設槽，真機 ✅）；`ci.yml:337`（stage-root stdout，真卡 24 例） | 退役：已由上一欄取代（一次性的到場前置步驟；第一份已把 h4 §6 E-H13 判退役） | 無（只有 `scripts/lib/slotlock-254.sh:3`、`test-slotlock-254.sh:181` 的註解） |
| `scripts/dv/eh15-ethsim-254.sh` | E-H15：eth 端模擬的 harness 探針 | 無產品機制（量 harness 能力） | — | 不是測項（harness 探針） | 無（手動） |
| `scripts/dv/prov-normalise-254.sh` | prov 區塊開頭：04 回 A 已提交 | `pr_normalise`（p6 `dv-prov-normalising` 標記、wbox 檢查） | — | 不是測項（harness 步驟）；隨 `PROV_B_UNITS` 退 | `prov-dv-254.sh:47`；`daily-validation.sh:336,339,342` |
| `scripts/dv/link-grace-329.sh` | provd 30 s 無 session 斷線的判讀 | 無 | （#329 N1；Go `TestT2_StaleAfterGraceLoggedOnce`） | 不是測項（判讀函式庫）；`prov-provd`／`prov-gatt` 留著就要留；離線測試在 `test-dv-ble-254.sh:191-233` | `prov-254.sh:93`；`prov-provd-254.sh:162`；`test-dv-ble-254.sh` |

##### 1.4 其他 source／引用這幾個函式庫的檔案

| 舊單元（路徑） | 用途（≤ 25 字） | 綁著的已拿掉機制 | 對應的追溯表列 | 判定 | 呼叫者 |
|---|---|---|---|---|---|
| `scripts/dv/prov-lib-254.sh` | prov-claim 的準備／還原半邊 | prov-base 快照、v1 legacy 狀態 | — | 不是測項（函式庫）；唯一使用者 `prov-claim-254` 已判退役 → 一起退 | `prov-claim-254.sh:11-12`；`test-slot-guard-254.sh:305,550`；`lint-mac-255.sh:16` |
| `scripts/dv/bench-254.sh` | 讀 bench 成員紀錄、DUT 身分 | 紀錄由 `prov-bench-s0`（退役）寫 | — | 不是測項（函式庫）。`prov-254.sh` 頂層靠它的 `dut`／`bench_ip` 決定 `NODE`／`MAC`；保留 tier A 三支時，要嘛留它的 `dut()`，要嘛改成只吃 `NODE` | `prov-254.sh:27`；`chain1-254.sh:22-26`；`prov-dv-254.sh:5-10`；`test-bench-p5-254.sh`、`test-dut-254.sh`、`test-restore-254.sh` |
| `scripts/dv/wsl-rootfs.sh` | 在 WSL 讀 payload 的 rootfs 檔 | 為 `pr_payload`／`pr_ota_b`／-wbox 工具服務 | — | 不是測項（工具）；隨 `prov-254.sh` 的 OTA 部分與 `dv-prov-tools.sh` 退 | `prov-254.sh:38,270,276`；`dv-prov-tools.sh:21-22,52`；`test-ud-recover-254.sh:126` |
| `scripts/dv-prov-tools.sh` | 從 -wbox payload 取出測試 helper | `-wbox` 變體 | — | 不是測項（工具）；隨 `-wbox` 退（第一份 §4.2） | `daily-validation.sh:322`（註解）；`prov-254.sh:808,814`；`prov-misc-254.sh`；`test-h4-offline-254.sh:39`；`tests/wbox/test-wslx-retry.sh` |
| `scripts/lint-wbox.sh` | -wbox patch 的格式 lint | `-wbox` 變體 | — | 不是測項（lint）；隨 `-wbox` 退（第一份 §4.2 已列） | `ci.yml:39,71-72` |
| `scripts/lint-mac-255.sh` | 每個簽章迴圈都轉送 MAC 行 | 無（#255 H0） | — | 不是測項（lint），**要改**：`:16` 要求至少 4 個迴圈（prov-lib、prov-254、fresh、prov-bench-s0），四個都退役後只剩 `owner-reset-255.sh` → 會 FAIL「only n signer loops」。改下限與名單 | `ci.yml:78` |
| `scripts/node/ble-lib-254.sh` | BLE suite 的節點端共用函式 | 無（lease 機制是通用的） | — | 不是測項（函式庫）；**要留**：`ble-254`、`bt-uart-305`、`ble-periph/central/privacy-254` 都用 | `prov-254.sh:202-206`（pr_stage）、`:164`（pr_p9）；`scripts/node/ble-*.sh`、`bt-uart-305.sh`；`dv-preflight.sh` |
| `scripts/node/prov-ethsim-254.sh` | 04 上的 eth 端模擬（netns） | 無 | — | 不是測項（工具）；`pr_stage` 把它當必要檔案推上去（`prov-254.sh:204-206`），縮小函式庫時從 stage 名單拿掉即可 | `eh15-ethsim-254.sh:14`；`prov-254.sh:204-206`；`prov-lease-254.sh:39-41` |
| `scripts/node/ud9-watch-254.sh` | UD9 寫入位置監看 | v1.6 group 4 UD9（prov-update） | — | 不是測項（`prov-update-254` 的節點端，已判缺）；`pr_stage`／`pr_release`／`pr_p9` 裡的 UD9 檢查一起拿 | `prov-update-254.sh:301-671`；`prov-254.sh:204-206,589-592,719`；`ci.yml:64` |
| `tests/dnode-block.sh` | NEEDS-PERSON 擋住後續 D suite | 無 | — | 不是測項（harness 自我測試）；`dnode_blocked` 在 `prov-dv-254.sh`，`suite()` 會用它。`prov-dv-254.sh` 拿掉時把 `dnode_blocked` 搬到 `daily-validation.sh`（`pty-commit` 等也寫同一個檔） | `ci.yml:86` |
| `scripts/dv/test-dut-254.sh` | DUT 04／47 身分解析（離線） | 抽 `prov-bench-s0`、`prov-254`、`prov-dv-254`、`chain1` 的程式 | — | 不是測項（harness 自我測試）；被抽的檔案退了它就失效 → 一起退或只留 `bench-254.sh dut` 那一段 | `test-h4-offline-254.sh:34` |
| `scripts/dv/test-pr02-254.sh` | 02 的槽契約（離線） | `pr_begin` | — | 不是測項；隨 `pr_begin` 退 | `test-h4-offline-254.sh:42` |
| `scripts/dv/test-restore-254.sh` | 還原／finish 路徑（離線） | `pr_finish_snap`（v1 `prov.meta`）、`fresh-254 a_back`、bench-s0 | — | 不是測項；一起退 | `test-h4-offline-254.sh:32` |
| `scripts/dv/test-slot-guard-254.sh` | rb_guarded 與全 harness 的 lint | 抽 `prov-chain0`（`:138`）、`prov-254 back_to_a`（`:169`）、`pty-commit`、`claim-lock`、`prov-lib` 的程式 | — | 不是測項（lint＋自我測試），**要留但要改**：它也守現行單元（`timeset-kill-174`、`bt-uart-305`、`fault-injection`）的 rollback 都走 guard；被抽的檔案拿掉後，抽取那幾段與允許清單要刪 | `test-h4-offline-254.sh:29`；`gen-slot-sites.sh:3,18`；`test-slot-lint-negctl-254.sh` |
| `scripts/dv/test-slot-lint-negctl-254.sh` | slot lint 的一次性負向對照 | 對 b885a2c 的匯出跑 | — | 不是測項（一次性的 PR 證明，檔頭自己說不在每日套件）；退 | `test-slot-guard-254.sh:439`（註解） |
| `scripts/dv/test-ud-recover-254.sh` | P9 的手動復原區塊（離線） | UD9、`prov-p9-254.sh` | — | 不是測項；隨 prov-update／P9 退 | `ci.yml:65`；`test-h4-offline-254.sh:59` |
| `scripts/test-h4-offline-254.sh` | H4 離線測試一次跑完 | 包含 undo、judges、test-ud-recover、test-pr02、test-restore、test-dut、p5-restore-ns | — | 不是測項（套件）；要改成只跑留下的那幾支（undo 執行器、peer／netobj／nodecert 等主機工具 selftest 與 #255 無關的部分留） | `daily-validation.sh:227`（suite `harness-h4-254`） |
| `scripts/test-s5-dv-254.sh` | S5 主機端判讀（離線） | source 整支 `prov-254.sh`；`pr_t_fpr`、UD-T1、pre-CDDL | — | 不是測項；判的是 `prov-update`／`pr_cddl_nu`（退役） → 一起退 | `ci.yml:46`；`daily-validation.sh:240`（suite `harness-s5-dv-254`） |
| `tests/judges/gatt-judges.sh` | prov-gatt 殼層片段的負向對照 | 抽 `prov-lease-254.sh dm_rm_scratch` 等 | — | 不是測項；`prov-gatt` 移植時跟著留 | `test-dv-ble-254.sh:86`；`prov-p2-central-254.sh:137`（註解） |
| `tests/judges/h3-judges.sh` | H3 修正的負向對照（pr_release 等） | 抽 `prov-254.sh pr_release` | — | 不是測項；`prov-provd` 留著就要留（抽的函式要跟著搬到新函式庫） | `test-dv-ble-254.sh:76-77` |
| `tests/judges/h4/test-undo-lib.sh` | undo 執行器（namespace，離線） | killpoint 解除是 segment 1 的一部分 | — | 不是測項；lease／undo 留著就要留（tier A 三支會用到 undo） | `test-h4-offline-254.sh:22`；`test-deadman-254.sh:12` |
| `tests/prov-p1/lib-host.sh` | pr_wait_held、pr_lock（離線） | source 整支 `prov-254.sh` | — | 不是測項；`pr_lock` 會留，`pr_wait_held`（OTA hold）不留 → 改寫 | `ci.yml:88` |
| `tests/prov-p1/p3-update-shape-string.sh` | 「update shape」字串兩端對得上 | `pr_cddl_nu`（判 pre-CDDL helper） | — | 不是測項；隨 `pr_cddl_nu` 退（第一份 §5 已列） | `ci.yml:316-318` |
| `tests/prov-p1/p5-restore-ns.sh` | prov-base p5-restore（namespace） | prov-base p5 還原 | — | 不是測項；隨 prov-base 退 | `test-h4-offline-254.sh:43` |
| `tests/prov-p1/p9-judge.sh` | preflight P9 的節點判定（fixture） | `prov-p9-254.sh`（`-wbox` 槽、killpoint 殘留、dirty flag） | — | 不是測項；隨 P9 退（第一份 §5 已列） | `ci.yml:58-59`；`test-dv-preflight.sh:76`；`test-ud-recover-254.sh:13,169-170` |
| `tests/prov-p1/prov-base-{mask,names,statecmp,stateset}.sh` | prov-base 的遮罩、檔名、p6 比對、state-set | prov-base 快照 | — | 不是測項；隨 prov-base 退（第一份 §5 已列） | `ci.yml:166-169`；`test-prov-p1-stubs.sh:34,62-64` |
| `tests/wbox/test-lint-wbox.sh` | lint-wbox 的自我測試 | `-wbox` | — | 不是測項；隨 `-wbox` 退 | `ci.yml:72` |

#### 2. 計數

| 判定 | 數量 | 哪些 |
|---|---|---|
| 退役：已由上一欄取代（含「部分」） | 10 | ac-noarm、downgrade、downgrade-left、forget-orphan（部分）、p3-verbs、settings（部分）、owner（部分）、bundle-gate、pty-commit、eh13-pre |
| 缺：規格沒寫到的現場情境 | 5 | ac-forge、ac-ble、gatt、autocommit-p3、http |
| 不是測項（函式庫、工具、harness、自我測試） | 33 | §1.3 的 6 支（fresh、claim-lock、slot-guard、eh15、normalise、link-grace）＋ §1.4 的 27 列 |
| 仍有效 | 3 | prov-sock、prov-sec、prov-provd |
| 合計 | 51 | |

「缺」的 5 支有一個共同點：**它們測的產品行為還在 v2.0 上，只是 harness（`pr_begin` 快照、`pr_ota_b` sysupgrade＋hold）綁在 v1 紀錄上**。補法是兩件事：追溯表加列、單元換掉 `pr_begin`。

#### 3. 查證第一份的一條主張：「成員改國碼被拒」有沒有 Go 測試

第一份 §1 `prov-country-join-254` 列寫「`*_test.go` 搜不到對應測試」。**這句不完全對，要更正：**

規則的程式路徑（✅ 讀程式，HEAD `2264bad8`）：
1. **`settings.set`**：`feed/batman-prov/src/node/sl3verbs.go:350` `settingsR` → `:361-363` 先擋 legacy（`ReasonLegacy`）→ `:364-366` **`if key == 2 && rec.Net != nil`** → `failR(EReject, ReasonCountryJoin, "settings.set: the country changes only while not in a network")`。條件：設定鍵 2（國碼）且紀錄裡有網路（＝成員）。
2. **`network/update`**：`node/sl3net.go:140` `netUpdateR` → `:149` `liveBase(rec)`（`:108-116`，從現用 net_config 的 key 5 取國碼 `cc`／`hasCC`）→ `:163` `verifyChain` → `:83-86` 鏈上**每一版**的 net_config key 5 必須是字串、現用版本也要有國碼（`hasCC`）、而且相等，否則 `failR(EReject, ReasonCountryJoin, "network/update: …")`。
3. 常數：`node/settingsset.go:20` `ReasonCountryJoin = 14`。
4. `network/join`：v2 程式裡**沒有**國碼比對（`node/sl3*.go` 的 country 只出現在上面兩處與註解）。`prov-254.sh:320` 註解說「P3 的 join 拒絕別的國碼（254-p3 D9）」是 v1.6 的行為 ⚠️（只 grep，沒讀 join 全程）。

測試（✅ `git grep`）：
- `settings.set` 這一支**有** Go 測試：`node/sl3_s4_test.go:499-501`（`TestS4SettingsSet` 的最後一段：入網後送 `cbor.M(2, "JP")` → 期待 `EReject`）。只斷言錯誤碼，**沒有**斷言 reason 14、也沒有斷言 R 不變；這個測試名不在任何追溯表（grep `TestS4SettingsSet` 0 筆）。
- `network/update` 這一支**沒有**測試：測試輔助 `node/testhelpers_test.go:60-61` 有 `cc`、`noCC` 兩個覆寫欄位（`mkNet` 在 `:77-79,86` 讀它們），但整個 repo 沒有任何測試設定它們（grep `cc:`、`.cc =`、`noCC` 只有定義與讀取）→ `sl3net.go:83-86` 這條拒絕沒有被測到。
- 結論：第一份對 `prov-country-join-254` 的判定「缺」仍成立，但缺口改寫成：「`network/update` 改國碼被拒、R 不變（沒有測試）」＋「`settings.set` 成員改國碼（Go 有 `TestS4SettingsSet`，未斷言 reason 與 R 不變，沒有追溯列）」。建議位置不變（13R I-2 旁或 SLT §9）。

#### 4. 仍有效的三支：拿掉 `prov-254.sh` 後要留下的最小函式庫

三支（prov-sock、prov-sec、prov-provd）合起來用到 `prov-254.sh` 的：
- 頂層設定：`DUT`／`DUTMAC`／`NODE`／`PEER`（`bench-254.sh` 的 `dut`、`bench_ip`）、`SSHO`、`RUN`、`PRD`、`PCD`、`TOOLS`、`LOCKD`、`fails`／`invalid`／`notjudged`、`PR_UNIT` 檢查；source `link-grace-329.sh`（prov-provd）。`slot-guard-254.sh`、`mac-255.sh`、`slotlock-254.sh` 這三支不需要。
- 函式：`say`、`ok`、`no`、`inv`、`mono`、`field`、`q`、`qr`、`pl`、`pw`、`pr_lock`、`pr_unlock`、`pr_stage`、`pr_acquire`、`pr_undo_others`、`pr_lease_renew`、`pr_release`、`pr_on_exit`、`pr_pc_place`、`pr_result`、`lg_mark`、`lg_log`、`lg_guard`、`lg_age_say`。
- 要從這些函式裡拿掉的 v1／wbox 部分：`pr_stage` 的 `ud9-watch-254.sh`、`prov-ethsim-254.sh`（stage 名單與 stage-check）；`pr_release` 的 UD9 段（`prov-254.sh:589-592`）、`pr_p9` 的 UD9 段（`:719`）；`pr_on_exit` 呼叫 `pr_abort`（只在 `PR_SNAPPED=1`，這三支永遠是 0，可以拿掉那一支）。
- 節點端要留：`ble-lib-254.sh`、`prov-lease-254.sh`、`prov-undo-lib-254.sh`、`prov-wbox-254.sh` 的 `prep`／`bind`／`unbind-all`（killpoint、`push-helper`、`upper-helper` 可拿）、`prov-sec-254.sh`（node）、`prov-p2-254.sh`、`prov-p2-central-254.sh`。
- 單元本身要改：`prov-provd-254.sh` 的 `last4()` 不再讀 `prov.meta`；拿掉 `ADVID_PUSH`。`prov-sec-254.sh` 晶片節點版照 `255-608b-impl.md:221`。
- 跟著留的離線測試：`tests/judges/h3-judges.sh`（抽 `pr_release`）、`tests/judges/h4/test-undo-lib.sh`、`tests/prov-p1/lib-host.sh` 的 `pr_lock` 段、`scripts/test-dv-ble-254.sh` 的 link-grace 段。
- 呼叫者：`daily-validation.sh:324-330` 這段目前包在 `is_node04 "$DNODE0"` 裡（04 已由 47ee／第三台取代），要改成對現行 bench 節點跑；`:319` 的說明。

#### 5. 方法與限制

- ✅ 依據：每支的檔頭、`git grep` 的呼叫者與函式使用（用 `prov-254.sh` 的函式名單逐支比對）、上面引用的產品程式行（`provstore.go`、`rstore.go`、`sl3verbs.go`、`sl3net.go`、`batman-autocommit`、`platform-ab.sh`、`batman-slot`、`batman-addr-defer`、`sock.go`、`keystore.go`）。
- ⚠️ 推斷、沒有在節點上跑：`pr_begin` 與 `last4()` 在 v2 上失敗（由「沒有人寫 overlay `prov.meta`」推得）；`pty-commit` 在 #463 之後必 FAIL（由 `why` 一律 `ours` 推得）；`claim-lock` 的 setsid-race／prov-claim 永遠 FAIL（由 `cl_fixed` 與 feed 裡沒有 `batman-prov-lock` init 推得）；prov-sock／prov-sec／prov-provd 的其他判定在 v2 上會過（沒跑）；forget-orphan 的孤兒情境、ST17、OW5 的 v2 行為。
- ❌ 沒做：沒有跑任何腳本或測試；`setsid-race-254.sh`、`addr-defer-reconcile-254.sh`（被 `claim-lock-254.sh` 呼叫、不 source 這些函式庫）沒有判定；`docs/` 與 `scripts/dv/data/` 裡對這些單元的引用沒有逐筆列出（追溯表裡的引用：PV2:201、`255-608b-impl.md:216,221,224-225,289,296,298` 要跟著改）。
