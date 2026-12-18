# #255 執行中套用（電台單一管理）— 設計 v3

2026-12-11。狀態：**已凍結（擁有者 2026-12-11：「接受，往下做」）。** 兩輪審查＋一次只核對修改的核對輪；核對輪之後的最後一次修改（§19 D6）沒有再送審。凍結後只有實作揭露設計層問題時才重開。追溯表：`255-radio-owner-trace.md`。程式還沒寫。

> **第二輪審查（v2，兩位獨立審查者）**：A（正確性）APPROVE-WITH-CHANGES — 0 BLOCKER、3 MAJOR、11 MINOR；B（安全）APPROVE-WITH-CHANGES — 0 BLOCKER、4 MAJOR、13 MINOR。
> 兩位都從源碼走查，沒有找到 fail-open；約 70 處行號只有 2 處偏幾行。七個 MAJOR 都不動結構，我逐項回程式確認成立，v3 的修改在 §18b。
> v3 另外併入 App 端的顯示契約（§10b；擁有者 2026-12-11 的原則：連線穩定迅速、畫面就是實情、不贅述、延續 iPhone 的使用經驗）。
> 報告在本機 `v20/radio-owner/reviews/review-v2-A.md`、`review-v2-B.md`（含未修的弱點，不放公開 repo）。

v1（`255-radio-owner-design-v1.md`）第一輪：A REJECT（1 BLOCKER、5 MAJOR、12 MINOR）、B APPROVE-WITH-CHANGES（0／8／9）。
兩位都判斷結構對、錯在對**我們自己程式**的陳述，都沒有找到 fail-open。v2 與 v1 的差別：

1. **範圍改成全部「開／改」動詞**（擁有者 2026-12-11：「都放，不要只挑簡單的做」）：`claim.verify`、`net.apply`（join、switch）、`settings.set`（AP、國碼）、`silence.exit`。
2. 第一輪每一項 BLOCKER／MAJOR／MINOR 的回應在 §18；每一項對程式的陳述都重新從產生它的程式讀過（行號在各節）。
3. 多了第三批真機量測 Q1–Q9（`255-radio-owner-probes.md`）：執行中開 AP、原地改 AP、開 mesh、換 mesh 金鑰、放下電台。
4. 拿掉三樣 v1 的東西：`RUNDIR/apply-tried`、`last_op.mode`、「帶結果的 SetVerdict」。新增的東西列在 §0 末。

前置文件：盤點（`255-radio-owner-inventory.md`，含待查的項目，放私有 repo）、`255-radio-owner-prior-art.md`、`255-radio-owner-probes.md`（Q1–Q9）、
同目錄的 `255-live-apply-probes.md`（P1–P28；原先只在一個沒有推上來的本機分支，2026-12-11 補上 main）。圖：`255-radio-owner-states.svg`、`255-radio-owner-ladders.mmd`（兩個都已改成 v2）。
v1 時期的狀態模型草稿（`255-radio-owner-state-model.md`）已被本文 §8–§11 取代，不進 repo。
以下源碼路徑省略 `feed/batman-prov/src/`；`helper/`＝`cmd/batman-provhelper/`；行號對 origin/main `85981b4d`。

## 0. 要解決什麼、範圍、一句話的做法

**需求**（擁有者 2026-12-07、12-11）：用 App 改設定之後節點不要重開機。今天每個「開／改」都是「提交 R → 重開 → S11 套用 → 回報」，App 端約 54 s 才讀得到節點。

**做法**：R 的提交照今天（HEAD rename 是唯一提交點、一定寫 `last_op` pending），而且**提交當下就把重開上膛**（既有的 `Change.Delay`，當保險）。
回覆送出後，helper 裡一個常駐的套用者把**開機那一組函式**（stage 1 → `Keys` → `readBack`）當場再跑一次，再讓 netifd 重載、確認電台，
最後由同一個函式的尾端公布判定。全部通過並寫完回報 → 解除上膛、不重開。任何一步不過 → 不放寬、提前擊發，走今天已凍結的「重開 → S11 → 回報」。

**不變的**：R 的格式、提交點、C4／C5／C7／C9、S11 的整個流程、「關」類的做法、無線閘門、服務閘門表。試用槽與 OTA 已 arm 時不接受開／改（C7）。

**範圍內的動詞與各自會動到什麼**（來源：`node/sl3.go:153-199`、`node/sl3verbs.go:262-349`、`node/sl3net.go:205-262`、`ckeys/desired.go:66-96`、`ckeys/uci.go:258-349`）：

| 動詞（`last_op.kind`） | 起點判定 | R 改什麼 | 承載鍵的差異 | 電台 | ok 的判斷（`sl3Judge`，`helper/sl3.go:47-88`） |
|---|---|---|---|---|---|
| `claim.verify`（claim） | f1 | 第一代：record、root、ssh 金鑰、主機金鑰；cfg＝現在的國碼／頻道 | root 欄、authorized_keys、主機金鑰；無線通常不變（**認領不寫 AP**：`Auth` 沒有 `APKey`、cfg 沒有 AP） | 不變：mesh 電台 disabled；AP 那支電台**啟用但沒有介面**（`uci.go:338-344`；Q 的 M1 開頭 `r0: up=true … if=`），所以 E＝{AP 那支電台} | 閘門放行的服務都在跑 |
| `net.apply` join（join） | valid | record→成員、`auth.mesh` | mesh 介面的 key／mesh_id／encryption、去掉 disabled；mesh 電台去掉 disabled、channel | **mesh 從關到開**（Q5：約 2 s） | mesh 介面起來且是設定的 mesh id；120 s 內 joinwatch JOINED → ok，否則 isolated |
| `net.apply` switch（switch） | valid | record←pending、`auth.mesh` | mesh key（及 id／channel） | **mesh 原地換金鑰**（Q5：1–2 s，`wpa_supplicant_s1g` 換行程） | 靜默中 → ok(silent)；否則同 join |
| `settings.set` AP（settings） | valid | `cfg.AP`、`auth.ap_key` | AP 介面 ssid／key／encryption、去掉 disabled | **AP 從關到開**（Q1：約 4 s）或**原地改**（Q2：1–5 s，hostapd 行程不換） | 每支沒被停用的電台都 up |
| `settings.set` 國碼（settings） | valid，只限非成員（`sl3verbs.go:309-311`） | `cfg.country` | 每支電台的 country | 非成員的 mesh 電台本來就 disabled（`uci.go:340`），所以**只有 AP 那支在空中時會被重設**；HaLow 不會在空中換國碼 | 同上 |
| `silence.exit`（silence-exit） | valid | `auth.emcon=false` | 每支電台去掉 disabled（靜默若是這次開機才進入，uci 沒改過，檔案不變） | 被 `wifi down` 過的電台要逐支 `wifi up`（P6：reload 拉不回來） | 成員同 join；非成員同 settings |

**不做**：吸收外來寫入者、整檔產生無線設定、候選／執行中資料庫分離（理由在 prior-art §6）。「關」類（撤銷、進入靜默、離開）的做法不變。

**新增的東西（全部）**：(1) helper 裡一個套用者函式與一把行程內的判定鎖；(2) `rwrite.Store` 的兩個方法（延長上膛、提前擊發）與「回報成功即解除」；
(3) `converge` 套件裡一個執行中交易函式，尾端是唯一能放寬判定的地方；(4) stage-1 子行程的 `--live-id` 參數；(5) 回覆鍵 8；
(6) helper 啟動時「身分載不起來」分支的補排重開；(7) `SetVerdict` 與手動 `--converge` 各多一個拒絕條件。沒有新的持久檔、沒有新的 RUNDIR 檔、R 格式不變。

## 1. 現成平台對照（Prior art）

完整調查：`255-radio-owner-prior-art.md`（2026-12-11 重做，Q1–Q8）與私有 `Batman-P/design/255-sl2-wireless/sl2-prior-art.md`（2026-12-01）。

| 平台／標準 | 它提供什麼 | 它涵蓋而我們沒有的 | 來源 |
|---|---|---|---|
| Android Wi-Fi 架構 | 一個常駐系統服務獨佔 Wi-Fi；App 只能經 API | 核心強制的權限邊界 | <https://source.android.com/docs/core/connect/wifi-overview> |
| Apple SystemConfiguration | 偏好設定＋鎖；「提交」與「套用」分開，configd 收通知後套用 | 同上（沙盒） | <https://opensource.apple.com/source/configd/configd-963/SystemConfiguration.fproj/SCPreferences.h.auto.html> |
| NetworkManager | 常駐程式＋D-Bus；檢查點與逾時自動回滾 | 未確認自動回滾 | <https://networkmanager.dev/docs/api/latest> |
| OpenWrt netifd＋rpcd | netifd 擁有執行中的無線狀態；rpcd `uci apply`／`confirm`／`rollback` | 候選設定與未確認回滾 | 本機映像 `/rom/sbin/wifi:21,40-55`；<https://openwrt.org/docs/guide-developer/ubus/uci> |
| NETCONF（RFC 6241）confirmed-commit | 候選／執行中資料庫、確認式提交、逾時未確認則撤回 | 標準化的候選資料庫 | <https://datatracker.ietf.org/doc/html/rfc6241#section-8.4> |

**結論：照這些平台共同的模型（一份期望狀態、一個常駐套用者、一個強制點、交易式提交、逾時的保險），用我們已有的部件組成，不採用其中任何一個的實作。**
- 不直接採用的理由（需求）：(1) R 是擁有者簽章、存在 p5、綁晶片身分的期望狀態（#423 I-1、I-4），rpcd／NETCONF 的資料庫沒有這個授權模型；
  (2) 上鎖方向不能回滾（撤銷的秘密不能被放回去），所以 NetworkManager／confirmed-commit 的「逾時自動回到舊設定」不能整套拿——
  我們的逾時保險是**往前**（重開、由 S11 套用已提交的那一代），不是往回；(3) OpenWrt 沒有核心強制的寫入隔離，強制點用既有的無線閘門（參考監視器）。
- 照用的平台部件：netifd 當資料面唯一擁有者（只下 `network reload`、逐支 `wifi up`、讀 `network.wireless status`）；uci commit；procd 啟停服務。
- 與 v1 不同的一點是 prior art 本來就有的：**提交時就上膛的計時器**（confirmed-commit、NetworkManager checkpoint 的 rollback timeout、看門狗）。v1 把「排重開」延後，結果卡住的套用沒有退路（A-M4）。
- **使用者決定 2026-12-11：結構 A（電台單一管理），照上述模型用既有部件自建**（#255 comment 7602385949）；判定規則改為跟著 R 的世代走（comment 7603543075）；範圍為全部開／改動詞（同日）。

**專利**：調查時碰到 US 11,184,404 B1、US 11,310,283 B1（同一位發明人，標題都是掃描並修正裝置的組態設定）。**2026-12-11 讀了兩件的請求項**（取自 Google Patents，轉述，未逐字核對正式公告本、未讀申請歷程）：
兩件的每個獨立請求項都要求「把設定狀態對應到多套資安標準的對應資訊」，以及針對第一套、第二套標準的動作（合規程度、兩套標準的重疊；或依標準選政策子集、判斷並跳過豁免）。本設計與今天的開機套用都沒有資安標準、對應資訊、合規程度、豁免。
與請求項有交集的只有「回應一個請求、用檢查兼修正的同一個操作套用設定、不論先前狀態」，而這一點今天的開機套用就有——所以**執行中套用沒有改變我們與這兩件的距離**；凍結基準與本文先前版本靠的「只在開機套用、不持續掃描」不是分界（獨立項不要求持續掃描），在此更正。
設計時避開的三件（成本很小）：不做「依某套資安標準套用或檢查」、不做「對某套標準的合規量測」、不做「對個別政策設豁免」。`network/switch` 的延遲仍是節點常數（`sl3net.go:28-29` 的專利註記不變）。
逐條對照在私有 repo（`patent-claims-comparison.md`）。**這不是法律意見；freedom-to-operate 由擁有者（與律師）判斷**（D3，§19）。沒有碰到其他專利，也沒有做新的檢索。

## 2. 擁有權（Ownership）

| 資源 | 唯一擁有者 | 其他人 |
|---|---|---|
| R（HEAD、世代、`last_op`） | helper 的 `rwrite.Store`（每個方法自己拿 `helper.flock`） | S11、stage-1 子行程唯讀 |
| 重開的上膛計時（新的說法；既有的 `schedule` goroutine） | `rwrite.Store`：`Apply` 上膛、`Extend` 延長、`RebootNow` 擊發、`Report` 成功即解除 | 套用者只能呼叫這三個方法 |
| 承載鍵（無線檔的承載選項、shadow root 欄、authorized_keys、主機金鑰、hostname、dropbear／system／rpcd 的承載選項） | **套用交易**（`converge` 套件）。開機：S11 行程。執行中：helper 常駐行程的套用者，握著判定鎖。兩者不同時存在（S89 在 S11 之後才啟動；手動 `--converge` 在這次開機已有 verdict 時拒絕執行，§14 NT-k） | 「關」類的 `ApplyAccess`（既有，只收掉存取，不變）；其餘唯讀 |
| `RUNDIR/verdict`、`RUNDIR/converged` | 開機：S11。執行中：helper 常駐行程，**握著判定鎖 `verdictMu`（行程內 mutex，新）**；兩個入口：`SetVerdict`（只變嚴，既有）與執行中交易的尾端（放寬，新）。兩者都在 `converge` 套件 | 閘門、joinwatch、meshled、batman-slot、autocommit、halow-status 唯讀 |
| `RUNDIR/wireless-verified`、`RUNDIR/r/` | `readBack`／`readR`（由上面兩個擁有者呼叫） | 無線閘門、joinwatch、autocommit 唯讀；`r/` 的讀者只有 helper 自己（`helper/converge.go:188`、`helper/sl3.go:116`，全樹 grep 無其他） |
| 電台執行狀態 | netifd | 套用者與既有的 `radioDown` 只下指令並讀狀態 |
| 行程內旗標 `applying` | 套用者（`node.Node` 的一個 atomic 欄位：handler 在回覆前設、套用者在公布或失敗時清） | `dispatch` 唯讀；C9 的 `Dup` 判斷在它之前（同一個請求重送得到同一個回覆，含鍵 8） |
| root 的 authorized_keys、shadow root 欄（執行中的其他寫入者，既有） | `ssh_keys.set` 的新增與「關」類經 `Access`（`sl3verbs.go` `access()`／`closeR`）；它們都是狀態變更動詞，`applying` 為真時被拒，所以不與套用者同時寫 | — |

**鎖與持有範圍**（A-M1、B-MAJOR-8）：
- `n.mu`（既有）：handler 從進來到回覆；提交在裡面（今天就是）。套用者**不拿** `n.mu`。
- `verdictMu`（新，行程內）：套用者從步驟 A1 到公布或失敗；S89 的 `setVerdict` 也拿它。
- `helper.flock`（既有，不可重入，`helper/sl3.go:171-189`）：**只包住碰 p5 的步驟**——`Apply`、`Report`、`Extend`、`RebootNow`（Store 方法自己拿）與步驟 A5（stage 1：掛 p5＋子行程，上限 8 s）。
  等安定、`uci`、電台、服務、判斷都**不握** `helper.flock`，所以經 `Snapshot()` 的唯讀動詞（`info.state`、`info.owners`、`adv.id`，`rwrite.go:662-669`）最多被擋 A5 的 8 s 加卸載（約 1 s）；`status.get` 的 `last_op` 用不拿鎖的 `Effective()`（`node/sl3net.go:269`），不被擋。都低於 provd 的 `CtlWait` 10 s（`provd/server.go:23`）。
- 順序固定：`n.mu → helper.flock`、`verdictMu → helper.flock`；沒有反向、`n.mu` 與 `verdictMu` 不巢狀。
- 視窗內的互斥不靠鎖：靠 `applying` 旗標（狀態變更動詞回 `EBusy`）、判定閘（`converged` 不在 → `node.go:247-253`）與 C7（`waitingReboot()`，`rwrite.go:177-180`）。

兩個寫入者的檢查：沒有資源有兩個擁有者。v1 的問題（`converged` 同時被套用程序與 `SetVerdict` 寫、沒有共同的鎖）由 `verdictMu` 與 §5.3 的 `SetVerdict` 新條件關掉。

## 3. 契約（Contracts）

| 介面 | 寫 | 讀（跨元件的讀者，逐一列名） | 何時有效／格式 | 缺、舊、壞 | 誰寫得到 | 讀者的測試 |
|---|---|---|---|---|---|---|
| `RUNDIR/verdict` `v1 <boot_id> <code> [reason]` | S11；helper（判定鎖內） | `gate.sh` `_bg_code`、joinwatch `jw_settled`、meshled、batman-slot、autocommit `sl7_committed_boot`、halow-status、helper `ReadSettled` | 格式不變。**語意改**：同一次開機內可以 f1→valid 或 valid→valid（重寫同值），只在執行中交易的尾端 | 缺／別次開機／格式錯 → f5（fail closed，不變） | root | 既有各讀者的測試；新增 T7（每個讀者在同開機放寬後的行為，真機） |
| `RUNDIR/converged` `<boot_id>` | 同上 | `gate.sh`、`ReadSettled`（provd 經 helper、S89、OTA 閘門）、autocommit、batman-slot | 不在＝「承載鍵正在改」（`converge.go:10`）。**視窗有界**：提交後 T_WIN＝120 s 內不是寫回就是重開（上膛的計時器，§5.2） | 不在 → 受閘服務拒新的啟動、狀態變更動詞拒（fail closed） | root | T3、T4（真機；P18 量過一次） |
| `RUNDIR/wireless-verified` `<boot_id> <sha256>` | `readBack` | 無線閘門、joinwatch `jw_unverified`、autocommit | 不變 | 不變（拒絕） | root | 既有＋T5 |
| 回覆鍵 8 `apply_max_s`（新，uint 秒） | helper | provd（`claim/finish` 整包轉送，`provd/session.go:870-872`；其他動詞經 `withSL3` 白名單 `:731-742`，**要加 8**）、App（`flow.rs`、`claim.dart`、`ui_state.dart`） | 只在執行中模式的提交回覆裡（C9 重送的回覆也帶），值＝起跑延遲＋T_WIN＋T_JUDGE（0／3／20＋120＋210＝330／333／350）：到這個秒數，`last_op` 不是已定案就是節點已在重開。App 把它夾在 [30,600]。此時**不帶鍵 5**，仍帶鍵 4（op）、鍵 6（`expected_down_s`，退回重開時用） | 沒有鍵 8 → 今天的行為（鍵 5／6，重開模式）。有鍵 8 的 App 行為在 §10b。鍵 8 過後仍 pending 或連不上 → 再等鍵 6 的秒數（重開與它的重試）才顯示「請將節點斷電重開」 | helper | **缺**：T9（Rust `flow`＋Dart 畫面，field／dev／team-write 三個建置）、T10（provd 兩條路徑各一：`claim/finish`、`withSL3`），都在實作 PR |
| `status.get` 鍵 10 `last_op`（`sl3net.go:268-283`：result、kind、gen、signer） | helper | App（**今天完全不讀 `last_op`**，是新的讀者） | 格式不變。**新**：可在提交的那次開機內由 pending 變 ok／failed(…)／isolated。限流（既有）：provd 每條連線 1 次／s（`provd/session.go:935-942`）、helper 每條連線與全域配額（`node/status.go:314-318`）；App 每 2 s 問一次，在配額內；收到 `E_RATE` → 下一個 tick 再問，不算失敗 | App 讀不到（斷線）→ 既有的「正在重開」流程，用鍵 6 | helper | T9（假節點帶這兩個限流） |
| `settings.get`、`status.get` 的讀取快取（既有，1 s ticker 更新） | helper | App（完成畫面顯示的值，§10b） | **新的要求**：`last_op` 離開 pending 之前，套用者先讓這兩個快取重讀一次，所以 App 在看到 ok 之後讀到的一定是套用後的值 | 讀不到 → App 繼續轉圈，不顯示成功 | helper | T9、T17 |
| 狀態變更動詞在視窗內的拒絕碼 | helper `dispatch` | provd（原樣轉送）、App | `applying` 為真 → **`EBusy`**（「a change is being applied」）。helper 重啟後旗標不在而 `converged` 不在 → 既有的 `EState`（此時重開已排定） | — | helper | T4、NT-g；App 的假節點帶這兩個碼 |
| stage-1 子行程 `--stage1 <root> <work> --live-id <hex>`（新的第三個參數） | helper 常駐行程（當下從晶片重讀） | `batman-provhelper --stage1` | 只在執行中帶；S11 不帶，子行程自己開晶片（今天的行為，`helper/liveid_se.go`） | 格式錯 → 子行程 rc 2 → 父行程當 stage 1 失敗 → F | 能執行 helper 的本機 root | T6、NT-i、NT-j |
| `Store.Extend(op, d)`、`Store.RebootNow(op)`（新，行程內 API） | — | 套用者 | op 必須等於目前 pending 的 `last_op.op`，否則不做事 | — | helper 行程內 | 單元 T13 |

改到既有介面格式或語意的只有第一列與第五列。verdict 語意改變後每個既有讀者做什麼：

| 讀者 | 今天的假設 | 同開機放寬後它做什麼 | 要改嗎 |
|---|---|---|---|
| `gate.sh` `_bg_code` | 每次被問都重讀 | 服務下一次啟動照新判定 | 否 |
| helper `nodeServices`（`s89.go:185-193`） | 判定變了就照閘門 start／stop | 由公布者呼叫；每個 exec 加 20 s 期限（§5.2 A10） | 是（期限） |
| S89 迴圈 `s89Step` | f1／valid／f5 都回 done（`s89.go:39-89`）：f1 時迴圈已結束，**不會**替後來的 valid 補啟動 guardian | 由 A10 用同一個 `GuardiansToStart` 補 | 是 |
| `batman-ots-firstload` `boot()`（`init.d/batman-ots-firstload:45-49`） | 只在開機問一次閘門；f1 時「not loading」 | f1→valid 後由 A10 以同一個入口（`/etc/init.d/batman-ots-firstload boot`）脫離執行一次 | 是（呼叫；腳本不改）⚠️ A16 |
| `batman-autocommit` `sl7_committed_boot`（`:361-378`） | 對這次開機第一個已定案的判定做一次 `boot-tidy`；只有 `f5 too-new/broken` 才 try-other（2026-12-18 起由 `boot-tidy` 在同一次拿鎖內做，autocommit 不再另外呼叫 `tryboot-other`；`405-tidy-lock-design-v5.md` §4.1） | 不需要再做（整理與判定值無關；試另一槽只看這次開機已定案的判定） | 否 |
| p6 `prov-state` 第 4、6 欄（`helper/sl3.go:396-412`，讀者 `batman-autocommit:463` `prov_read`，要求第 1 欄＝這次開機） | helper 啟動時寫一次 | 這次開機剩下的時間是舊值。讀者只在 OTA 試用開機用它，而試用開機是**另一次開機**（那時重寫）；試用槽不進執行中套用 | 否（寫明理由） |
| joinwatch | 每個 tick 重讀 verdict；一次開機一個重開決定（`decided`） | §9 | 否 |
| meshled、halow-status | 每次重讀 | 顯示新狀態 | 否 |
| batman-slot（commit／try 要 `converged`，`:1038,1058`） | 每次重讀 | 視窗內 `die`，之後照常 | 否 |
| tailscale、rpcd（web 類）、dockerd、payload guardian | 開機時被閘門拒（f1） | A10 的 `nodeServices` 全新啟動 | 否 |
| openmanetd（om 類，**f1 就在跑**，`gate.sh:19,96`） | — | `start` 是 no-op；`OMAuth`／terminal／setup 在 f1 與 valid 相同（`desired.go:53,84`），設定檔不變 | 否；T17 驗「files 不含 openmanetd」 |
| dropbear（bench rom 在 f1 就在跑） | — | 每條連線重讀主機金鑰與 authorized_keys（P24）；密碼登入選項 f1 與 valid 相同 | 否 |
| helper 的延續提交 `ccRound`（`helper/carry.go:55-72`：一次開機一次，等 `ReadSettled` 是 valid） | f1 開機時一直不做 | 執行中變 valid 後它會在同一次開機做它的那一次提交（多一代，不帶 `last_op`；pending 期間它自己回 `ErrBusy` 稍後再試，`carry.go:33-35`）。這是它在 valid 開機本來就做的事 | 否；T17 記錄 |
| `batman-provhelper qr`（`backend_file.go:43`）、`resetStartup`（`reset.go:441`）讀 `ReadSettled` | 當下讀 | 視窗內讀成 f5：`qr` 拒絕、`resetStartup` 只在 helper 啟動時跑 | 否 |
| meshled 讀封印（`meshled:235`）、`RUNDIR/closed`（`:228`；全樹沒有寫入者，P22） | 每次取樣重讀 | §9 | 否 |
| helper `sl3Report`（`sl3.go:137-166`，`Awaiting()` 排除本次開機，`report.go:43`） | 一次開機一次、只報上一次開機提交的 | 不變。執行中的回報是套用者自己呼叫 `Report(op, res)`（`report.go:53-77` 不看 boot id） | 否（新的呼叫者） |

## 4. 指令 × 欄位（每個儲存欄位的每個寫入者）

| 欄位 | 秘密 | 寫入者（今天） | 寫入者（之後） | 可退回 |
|---|---|---|---|---|
| R `auth.record`、`auth.mesh`、`auth.ap_key`、`auth.emcon`、`cfg` | 含秘密 | 六個開／改動詞（`rwrite.Apply`）、「關」（`Close`） | 不變 | 否（SL-3：沒有退回） |
| R `auth.last_op` | 否 | `Apply`（pending）、`sl3Report`→`Report`（下一次開機）、`rebootFailed` | 加：套用者呼叫同一個 `Report`（同一次開機） | 否 |
| R `auth.cont`、`auth.last_maint` | 否 | `Carry`（pending 時 `ErrBusy`，`carry.go:33-35`）、`Audit`（pending 時仍可寫，`rwrite.go:617-641`） | 不變。`Audit` 可能在提交與 stage 1 之間多提交一代——§5.3 的世代規則已涵蓋 | — |
| `/etc/config/wireless` 承載選項 | 是 | S11 `ApplyUCI` | 加：執行中的同一個 `ApplyUCI` | 否 |
| `/etc/config/{dropbear,system,rpcd,network}` 的承載選項 | 否 | S11 `ApplyUCI`（同一個 batch，`ckeys/uci.go:137-177`） | 同上 | 否 |
| shadow root、authorized_keys、主機金鑰、hostname | 是 | S11；「關」的 `ApplyAccess` | 加：執行中的 `Keys` | 否 |
| `RUNDIR/verdict`、`converged` | 否 | S11、`SetVerdict` | §2 | — |
| 封印、`RUNDIR/r/` | 否 | S11 | 加：執行中交易 | — |
| 上膛計時、`applying` | 否 | `Apply`（今天：5 s 或 20 s 後重開） | §2 | 重開就沒了 |

## 4b. 功能 × 功能

| 組合 | 規則 |
|---|---|
| 執行中套用 × OTA 試用槽／OTA 已 arm | 不進：`dispatch` 與 `Apply` 既有的 `EBusy`（`node.go:244-246`、`rwrite.go:206-208`） |
| × 另一個開／改 | 視窗內 `EBusy`（旗標）；公布後、回報前 `EBusy`（C7，pending） |
| × 「關」類 | 從 H4 設 `applying` 起到公布或失敗為止回 `EBusy`：**上限是起跑延遲＋T_WIN＝120／123／140 s（switch）**，典型值數秒；公布後照常允許。與今天比：今天在提交後、重開前的 5 s（switch 20 s）內「關」是被接受而且立即生效的（`rwrite.go:383-391` 只拒試用槽），之後節點重開約 54 s 連不上。所以「開」之後緊接著的「關」：今天不是 5 s 內送到就是等約一分鐘；之後是等數秒（最壞兩分鐘）。**那 5 s 內立即生效的能力沒有了**——這是一個改變，寫明並交擁有者（§19 D5）。我選擇不在提交與 stage 1 之間接受「關」，因為那會多出「關」的執行中部分（`wifi down`）與套用者的電台步驟交錯的情形（Q6／Q7）。公布後、回報前的「關」會讓 HEAD 超過 `r/gen` → 既有的 `sl3Judge` 回 `failed(converge)`（`sl3.go:48`）——SL-3 §5 寫的是 `superseded`，**今天就沒實作**（⚠️ 既有落差，§19） |
| × 維護模式 | `maint.enter` 在 pending 時被拒（`maint.go:141-146`）；視窗內是 `EBusy` |
| × 擁有者恢復出廠 | `reset` 在視窗內 `EBusy`，pending 時 `Reset()` 回 `ErrBusy`（`rwrite.go:280`） |
| × 靜默中（`auth.emcon`） | 計畫把每支電台寫成 disabled；E 是空的，A8 第 4 點的 AP／mesh 檢查**只對 E 裡的電台做**，並確認沒有任何電台在空中。switch 在靜默中的結果是 `ok(silent)`（既有）；靜默中改 AP 的結果是 ok（沒有該開的電台） |
| × degraded 開機（`unpersisted.cbor` 壞了，這次開機只靜默，`rwrite.go:169-171`） | 有效狀態的 `emcon` 被強制為真 → `silence.exit` 的計畫仍是靜默 → 套用後電台不開、結果照 `sl3Judge`。與今天重開後不同（重開後 degraded 消失）。處理：H2 多一個條件 `Store.Degraded()` → 重開模式 |
| × `silence.enter` 延後 3 s 的 `down`（`sl3verbs.go:596-606`） | `silence.enter` 在 `applying` 時被拒；它若在開／改**之前**剛被接受，延後的 `down` 可能落在 A2 之後：A8 第 5 點以核心為準收掉（計畫裡 emcon 已是真） |
| × 這次開機稍早的 leave／silence.enter（電台被 `wifi down`、uci 沒改） | A8：reload 之後「該開而沒起來」的電台逐支 `wifi up` |
| × S89 變嚴（identity 旗標、stage 2） | 同一把 `verdictMu`。實情：S89 迴圈在判定到 f1／valid／f5 時就結束，identity 旗標只在 helper 啟動時決定（`s89.go:39-106`、`main.go:287-299`），所以服務開始後沒有競爭者；鎖與 §5.3 的條件是防未來的呼叫者 |
| × joinwatch 的重開決定 | §9；最壞是多一次重開＝今天的行為 |
| × hotplug／mesh11sd 的 `wifi up` | 封印對不上的那一段（步驟 A4–A7，典型 1 s）被閘門拒並留 latch；A8 逐支 `wifi up` 收掉（P16） |
| × bypass 開機 | 不進（判定 f5，開／改被拒） |
| × `time.set`（#174：擁有者把手機時間給節點，owner-op；程式在 #174 的分支 `feat/174-rtc`，還沒進 main）**〔凍結後補列，2026-12-11：兩輪審查讀到的基準文件早於 #174 的修訂，沒有看到這個動詞〕** | 它是狀態變更類的 owner-op：`applying` 為真時回 `EBusy`。App 在登入時自動送，今天收到 `EBusy` 顯示「節點忙碌中」而且這次登入不再送；#174 那邊會改成下一個 tick 再送（已通知，列在 #174 的清單）。它不動承載鍵、不提交 R 的「開／改」，與執行中交易沒有其他交互。測試：T9 加一列（套用中登入 → 送時間被延後、之後成功） |
| × `network/update`（存 pending，不重開） | 不變；它不是執行中套用（不動承載鍵） |

## 5. 程序

### 5.1 Handler（在 `n.mu` 內；H1 之外都是新的）

| 步 | 做什麼 | 失敗 |
|---|---|---|
| H1 | 既有的全部：授權、body、C9（`Dup`）、C7（`Busy`）、動詞自己的狀態檢查、C4 | 既有的拒絕 |
| H2 | **決定模式**（提交之前）：(a) `/tmp/.uci` **存在**、是 root 的 0700 目錄、裡面沒有暫存。不存在時 helper 先建（root、0700）再檢查——既有的 `uciStagedIn` 把「不存在」當乾淨（`helper/status.go:55-57`），那會讓非 root 程序在檢查之後才建出這個目錄；目錄先由 root 建好，`/tmp` 的 sticky 位元就讓別人換不掉它。(b) 不是 degraded 開機 | 不過 → **重開模式**：照今天提交、今天的 delay、回覆鍵 5／6。結束 |
| H3 | `Store.Apply(Change{Reboot:true, Delay: 起跑延遲＋T_WIN})`：提交、`last_op` pending、**重開上膛** | 今天的錯誤回覆，R 不變 |
| H4 | 設 `applying`（在 handler 裡、C9 的 `Dup` 之後，`node/sl3verbs.go:220-223`；`dispatch` 入口另有一個只看旗標的檢查，放在判定閘之前，擋的是其他狀態變更動詞）。起跑延遲：**C4 試算的計畫會改到無線檔的任何選項時等 3 s**（I12：讓回覆先離開——手機可能正連著節點的 AP，而「reload 只改 mesh 那支時不動有人連著的 AP」沒量過）；計畫不動無線檔時 0；switch 用 `switchDelay` 20 s（同今天）。要改的既有程式：`ckeys.Plan` 今天只回 error（`ckeys/plan.go:22-29`），要帶出 `Changed`；`AfterReply` 今天沒接（`node/sl3.go:35`、`sl3verbs.go:602-605`），0 s 的觸發點定義為「handler 返回、回覆已寫進給 provd 的 socket 之後」，接不上時退回固定 3 s。回覆 `{…, 4: op, 6, 8}` | — |

### 5.2 套用者（helper 的一個 goroutine；整段包 `recover`，panic＝失敗）

T_WIN＝120 s（提交到公布的上限）；T_JUDGE＝210 s（公布到回報）。每一步有自己的期限，計時器是套用者卡住時的保險。

| 步 | 做什麼 | 用既有的什麼 | 期限 | 失敗 |
|---|---|---|---|---|
| A1 | 拿 `verdictMu`。記 V0＝原始 verdict（`ReadVerdict`）；要求 V0∈{f1, valid}、`converged` 是這次開機的 | `converge.ReadVerdict`／`ReadSettled` | — | F0 |
| A2 | 等每支電台 netifd 安定（`pending=false`）；Q6／Q7：setup 在飛時動電台會留下 netifd 不知道的介面 | `wl_wait_settled` 的同一個判準 | 20 s | F0 |
| A3 | 晶片映像：經常駐行程握著的 `se608.Dev` 重讀公鑰 → `nodeIDOfPub`（`se608/cmds.go:36`、`helper/chipid.go:50-53`；`keystore.SE` 要加一個方法）。檔案映像：無（live id 就是 R 自己的 `node_id`，既有的恆真，`helper/converge.go:253-260`） | — | 既有的晶片重試 | F0；晶片讀取失敗會觸發既有的 fault hook（掉 `provd-stable`） |
| A4 | 移除 `converged` → 移除封印。**視窗開始** | `boot` 的同一個順序（`converge.go:88`） | — | F0 |
| A5 | 握 `helper.flock`：stage 1 **在子行程**跑一次（帶 `--live-id`，`Pdeathsig=SIGTERM`），成功才把 `RUNDIR/r` 換成新的工作副本。卸載照 `p5Mount.unmount` 的做法重試再 lazy detach（`helper/sl3.go:271-287`；`readInto` 自己的卸載不重試，`converge.go:251`，殘留的 `p5.*` 會讓 A12 掛不上） | `readInto`（`converge.go:224-262`，自己的 `p5.*` 掛載點）＋`readR` 的換目錄（`:200-212`）；只試一次 | 8 s＋卸載約 1 s | 回的不是 valid（含身分不符：`f5 identity`）、逾時、當機、掛不上 → F1 |
| A6 | 再查一次 `/tmp/.uci`（同 H2 的 (a)）；**不過 → F0**（還沒寫任何東西；不上鎖，因為上鎖的 commit 會把暫存一起寫進檔案）。然後 `Keys(valid)`：`ApplyUCI`（一個 batch；batch 前既有的 overlay 剩餘空間檢查，`ckeys/uci.go:520-529`）＋檔案類 | S11 的同一個 `Env.Keys`（`helper/converge.go:78-117`） | uci 每個呼叫 30 s（既有） | 暫存不過 → F0；`Keys` 失敗 → F1 |
| A7 | 讀回：四個述詞（整個 `/tmp/.uci` 無暫存、閘門檔等於 /rom、計畫為空、無線檔前後兩次雜湊相同）→ 全過才寫封印 | `readBack` 迴圈的**第一段**（`converge.go:128-138`，抽成一個函式，開機與執行中共用）。**不用它後面的上鎖迴圈**：那個迴圈會 `uci commit`（把暫存寫進檔案）、會寫「上鎖設定」的封印並回 `(f5 internal, true)` | 30 s | 任何一項不過 → F1 |
| A8 | **電台**（§5.4） | `ubus network reload`、`/sbin/wifi up <radio>`、`network.wireless status`、`iw` | 30 s | F2 |
| A9 | **公布**（§5.3 的尾端），順序固定：(1) 自己重驗 (a)–(f)，之後再取一次無線檔雜湊；(2) `Store.Extend(op, T_JUDGE)`——在 Store 的鎖內確認計時器還沒擊發才延長，每個 op 只接受一次；已擊發 → 回 false → 套用者到此為止，不公布；(3) 立刻寫 verdict valid → 寫回 `converged`（兩次 RUNDIR 寫入，沒有 exec）。清 `applying`、放 `verdictMu`。所以 `converged` 不在的時間仍以 T_WIN 為界：延長發生在重驗之後、寫入之前 | — | 重驗 30 s | 重驗不過 → F2 |
| A10 | 照開機的順序：(1) `batman-payload-*` **以外**的受閘服務照閘門 start／stop（含 dockerd）；(2) V0 是 f1 時脫離執行一次 firstload（它 START=95，負責有 tar 的租戶的 guardian，`batman-ots-firstload:9-18,62-69`）；(3) 其餘的 guardian：`nodeServices` 對有 S link 的 `batman-payload-*`（`helper/s89.go:151-159,170-174`）與 `GuardiansToStart`（跳過有 latch 的，`stage2/guardians.go:32-37`） | `nodeServices`、`/etc/init.d/batman-ots-firstload boot`、`stage2.GuardiansToStart` | 每個 exec 20 s，逾時就殺掉、記 log、繼續；整步上限 60 s | 不算失敗（結果由 A11 判） |
| A11 | 判斷：`sl3Judge` 同一個函式，**每 1 s 一次**（開機路徑的 5 s 不變），最多 120 s；`joined` 要求 joinwatch 的 JOINED 時戳晚於 A8 結束（狀態檔是 `JOINED <uptime> …`，`joinwatch:218`）。`sl3Judge` 的「work == head」在執行中改由呼叫者給：工作副本內含這個 op（§5.3）就當相等——否則 A5 之後插進來的 `Audit` 或公布後的「關」會讓它回 `failed(converge)`（`helper/sl3.go:48`）。它讀事實用的 exec（`ubus`、`meshjoin_radio_up`，今天沒有期限，`sl3.go:433-434`）各加 10 s 期限。**120 s 用牆上時間算**（既有迴圈只累計睡眠，`helper/sl3.go:145-150`；每輪有十來個 exec），所以 A10 的 60 s＋A11 的 120 s 低於 T_JUDGE 210 s。副作用（既有落差的另一面）：公布後緊接的「關」把電台放下時，結果會等滿 120 s 報 `failed(radio)`，不是 `superseded`（§19） | `sl3Judge`、`servicesUp`、`meshjoin_radio_up`、`radiosUp` | 120 s | — |
| A12 | 先讓 `settings.get`／`status.get` 的快取重讀一次（helper 行程內呼叫既有的重讀函式，不是新的對外入口），再 `Store.Report(op, 結果)`；**成功就解除上膛**。計時器已擊發（重開已下令）→ `Report` 拒絕，留給下一次開機回報。完成 | `Report`（`report.go:53-77`；它會再提交一代，今天開機路徑也是） | — | `ErrStorage` 等：不解除 → T_JUDGE 到時重開 → 下一次開機照既有的路徑回報（記 `sl3-report … storage-ro`，既有） |

**失敗**（全部都是「不放寬判定、不寫回 `converged`、清 `applying`、放鎖、`Store.RebootNow(op)`」；差別只在承載鍵留下什麼）：

| 名稱 | 發生在 | 承載鍵 | 說明 |
|---|---|---|---|
| F0 | A1–A4、A6 的暫存檢查 | 沒動（第 N 代的） | 視窗可能剛開 |
| F1 | A5–A7 | **存取檔上鎖**：套用者自己把 shadow 的 root 欄寫成 `!`、authorized_keys 寫成上鎖計畫的內容（`Keys(f5)` 的**檔案那一半**，`ckeys.Node.Apply`；`helper/converge.go:99-104` 的既有規則：上鎖時檔案一定寫）。**不做 uci 那一半**：執行中的失敗路徑不下任何 `uci commit`（commit 會把此刻的暫存寫進檔案，P17）。無線檔留在 A6 寫到的地方、**封印不在** → 無線閘門拒絕任何新的 setup。完整的上鎖由 5 s 後的 S11 做（`/tmp` 重開即清）。這是凍結基準「valid 的套用是全有全無，失敗就上鎖」（`255-state-layout.md:63`）在執行中的做法；與 `boot` 的差別（`boot` 在 `(valid,false)` 時不上鎖，`converge.go:104-113`）是更嚴 | 套用者不動空中的電台、不 reload（舊設定留到重開，Q3）。這不是保證：這幾秒內別人的 reload 會把設定有變的電台拆掉，而且封印不在、起不來——方向是更嚴。存取檔的上鎖自己失敗 → 記 log、照樣 `RebootNow`。從 F1 進 S5′ 時擁有者的 ssh 也鎖著（bench rom 的 lab 金鑰仍在） |
| F2 | A8–A9 | 第 N+1 代的、已讀回、已封印 | 電台在未知狀態；重開後由 netifd 重新起 |

`RebootNow`＝既有的 C6：5 s 後 `batman-slot reboot committed`，失敗 10 s 後再試一次，指令成功後 60 s 還活著也算失敗 → `last_op = failed(reboot)`（`rwrite.go:420-490`）。
F 之後的回報由下一次開機的 `sl3Report` 寫（`Awaiting`：不同開機）。失敗原因記在 helper 的 log（鍵名與步驟，不含值）。

### 5.3 判定的規則（D1 的閂；B-MAJOR-2、A-M3）

- **「判定所屬的世代」＝`RUNDIR/r/gen`**（stage 1 讀 HEAD 時的世代）。HEAD ≥ `r/gen` 是常態：回報、每個「關」、`Carry`、`Audit` 都只推進 HEAD、不動 `r`（今天開機路徑也一樣）。
  D1 的文字因此是：**只有把一個「內含這個 op」的世代套用完、讀回通過，才公布新判定；其餘時候判定只會變嚴；失敗不放寬。**「內含這個 op」＝工作副本的 `auth.last_op.op` 等於這個 op 且是 pending（不用世代號相等，因為 `Audit` 可能插一代）。
- **放寬只存在於執行中交易函式的尾端**（`converge` 套件裡與 `boot` 並列的一個函式，A4–A9 是它的身體）。沒有「帶著結果去呼叫的 SetVerdict」。
- 允許的轉移明列：**f1 → valid、valid → valid**。其他起點（`factory-pending`、f5、缺）一律拒絕。
- **寫入前它自己從儲存值重驗**（不相信上一步的回傳值）：(a) 原始 verdict 仍是這次開機的 V0；(b) `converged` 不在；(c) 封印是這次開機的，而且等於無線檔**此刻**的 sha256；
  (d) `LoadWork(RUNDIR/r)` 的 `last_op` 是這個 op、pending；(e) `/tmp/.uci` 可信、無暫存；(f) **自己再呼叫一次既有的 `Verify(valid)`**（計畫為空）——(a)–(e) 分不出「valid 讀回通過」與「上鎖設定被封印」，(f) 可以。任何一項不符 → 不寫，F2。
- **`SetVerdict`（只變嚴的那個）多一個拒絕條件**：進來時 `converged` 不在（`ReadSettled` 的理由是 `not-converged`）→ 回錯誤、什麼都不寫。
  今天它在這種情況會把 `cur` 讀成 f5、允許 `f5→f5`、並**把 `converged` 寫回去**（`converge.go:537-552`）——在視窗內或 F 之後這會讓「f5＋已定案」蓋在已經寫了 valid 承載鍵的節點上。它也要先拿 `verdictMu`。
- **手動 `batman-provhelper --converge`**：這次開機的 verdict 檔已存在（S11 跑過）→ 拒絕、不寫任何東西（今天它會整個再跑一次 `boot()`，是第二個判定寫入者）。

### 5.4 電台步驟 A8（Q1–Q9 的結論）

1. 無線檔的 sha 與 A4 之前相同 → 不 reload。不同 → `ubus call network reload`（＝`wifi reload`）。舊設定在空中到新設定接手為止（Q2、Q3、Q5）；**成功路徑上不下 `wifi down`**。
2. E＝計畫留著沒有 disabled 的電台（由 `ckeys.Compute` 的結果算，不取 netifd 套用前的狀態）。等 netifd 安定。
3. E 裡還沒起來的（`up=false` 或 `retry_setup_failed=true`：這次開機被 `wifi down` 過、或視窗內被閘門拒過）→ 逐支 `/sbin/wifi up <radio>`（P6、P16、Q4）。
4. 通過的條件，30 s 內全部成立：E 裡每一支 `up=true、pending=false、retry_setup_failed=false`；**AP 那支電台在 E 裡而且計畫有 AP 時**，AP 介面在核心的 SSID 等於計畫的 SSID（`iw dev <if> info`）；
   **mesh 那支電台在 E 裡而且計畫有 mesh 時** `meshjoin_radio_up`（mesh id 相符、`wpa_state=COMPLETED`，`meshjoin.sh:30-41`）**而且 mesh 介面已是 batman-adv 的 hardif**（沒接上的話重開後會接上、執行中只會得到 isolated——與今天不同，所以算失敗 → F2）。
   **新的秘密真的在用**：這次套用改到某支電台的金鑰類選項時（`UCIResult.Changed` 裡的名字），要有那支電台 setup 重跑過的證據——產生的設定檔（`hostapd-phyN.conf`／`wpa_supplicant-<if>.conf`）雜湊與套用前不同（Q2、Q5 用的同一個量法）。沒有 → 對那支下一次 `wifi up` 再看；還是沒有 → F2。⚠️ 「只改金鑰、不改 SSID」沒量過（A21）。
5. 不在 E 裡的電台：**以核心為準**確認它沒有 UP 的介面（Q6／Q7：`wifi down` 在 setup 在飛時 4 次有 3 次留在空中而 netifd 回報 `up=false`）。
   有 → 用量過的補救（`ubus call network.wireless down` → `ip link set <dev> down` → morse 再 `iw dev <dev> del`，Q8：3/3）；補救後還在 → F2。
6. E 是空的（靜默中）也要做第 5 點；認領時 E＝{AP 那支電台}（沒有介面），照第 2–4 點驗它 `up`。「沒有東西可驗就算過」不存在。

### 5.5 helper 啟動時的補排（A-B1）

`main.go` 的 `daemon()`：`loadIdentity` 失敗、進 `stayUp()` **之前**，多跑一步（照既有的 `resetStartup` 的做法，`helper/reset.go:384-421`：拿 `helper.flock`、清殘留的 p5 掛載、唯讀掛 p5、不需要身分）：
HEAD 的 `last_op` 是 pending 而且 `commit_boot_id` 是這次開機 → `RebootOrFail`（5 s、重試一次）。兩次都失敗只記 log（這條分支沒有 Store，寫不了 `failed(reboot)`）。
身分載得起來的分支不變：`wireR` → `rwrite.Open` 自己補排（`rwrite.go:120-122`）。兩個分支互斥，不會下兩次重開指令。
為什麼需要：晶片映像的 `ensureIdentitySE` 在判定讀成 f5 時拒絕載入身分（`identity_se.go:92-94`），而 `converged` 不在時 `ReadSettled` 就是 f5——視窗內重啟的 helper 走不到 `rwrite.Open`。

## 6. 生命週期（Lifecycle）

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 新卡第一次開機／install | S11 套用出廠狀態 → F1 | 不變（執行中套用只由 op 觸發） | 既有 |
| 一般開機（start） | S11 套用 HEAD | 不變 | 既有 |
| 六個開／改動詞 | 提交 → 重開 → S11 → 回報 | 提交＋上膛 → 執行中套用 → 回報 → 解除；失敗退回今天 | T1（每個動詞一次，真機＋手機 App）、T2（每個失敗類 F0／F1／F2 各注入一次 → 重開 → 結果正確） |
| 乾淨關機／停止（clean stop；helper 收到 TERM） | 等重開中被停 → 下次開機 S11 套用 | 套用中被停 → 同（§9 中斷表）；helper 被重新啟動 → 補排重開（§5.5 或 `Open`） | T11（兩種映像；A5 中、A8 中、A11 中各殺一次） |
| 重開（restart／reboot） | S11 | 不變 | 既有 |
| 升級與退回（upgrade／OTA） | 試用槽不接受開／改 | 不變。升到有本設計的版本：R 格式不變 | T12（試用槽內被拒，既有） |
| 降版（downgrade）到沒有本設計的版本 | — | R 格式沒變、沒有新的持久檔 → 舊版照常讀；舊版的動詞照舊重開。App 看不到鍵 8 → 重開模式的畫面 | 既有的 R 相容測試；說明即可 |
| 當機／crash loop | helper 當在提交後 → 重啟後補排重開 | 同，並涵蓋套用中（含晶片映像，§5.5）。helper 每次活不到 5 s → 排不成 → S5′（§8） | T11、T13（單元：`RebootOrFail`、§5.5 的負對照） |
| 斷電（power loss） | S11 套用已提交的 HEAD（R110） | 任何一步斷電 → 同 | T14（真機斷電：47ee 的 Shelly；6c89 不在可切換的插座上） |
| 網路斷線（手機走開，或手機正連在被改的那個 AP 上） | App 重連後讀回報 | 同；`last_op` 在 R。回覆先送出（H4 的延遲）才動 AP | T9、T1-AP（手機連在節點 AP 上改 AP） |
| 每個依賴（dependency）重啟：provd | 重連後重抓 | 不變；套用不依賴 provd | T15 |
| 依賴重啟：netifd／`network restart`、procd respawn | — | A2 或 A8 等不到安定／電台沒起來 → F0／F2 | T16 |
| 依賴在跑但不服務：晶片不回應 | 開機：`f5 identity-lost` | A3 讀不到 → F0 → 重開 → S11 的既有判定 | T6 |
| 依賴在跑但不服務：p5 掛不上／唯讀 | 提交失敗（C5） | H3 失敗＝不進；A5 掛不上 → F1；A12 寫不進 → 計時器到時重開 | 單元＋NT-l |
| 依賴在跑但不服務：netifd／ubus 不回 | — | A2 逾時 → F0；A8 逾時 → F2 | T16 |
| 平台（platform） | Pi 4 晶片映像、Pi 4 檔案映像 | 兩者都支援，差在 A3 與 §5.5。Pi 3 不支援（既有決定）；CM4 屬 v2.3 | T1 兩種節點（檔案節點等 47ee 可用） |

## 7. 節點狀態圖對照（Node state diagram）

基準：`v20/state-layout/lifecycle-states.md`（只有這一份）。

| 節點狀態 | 這次變更在這個狀態做什麼 | 擁有者看到／能做什麼 |
|---|---|---|
| F1 未認領 | T3 認領走執行中套用：F1 →（視窗）→ F3，不經重開 | 「正在套用」數秒後「已新增」；失敗時是既有的「正在重開」 |
| F3 已認領 | `settings.set`、`net.apply` join、`silence.exit` 走執行中套用 | 同上 |
| F3-li 上鎖未完成 | 不變（`claim.replay` 是「關」類的補完；視窗內 `EBusy`） | 同今天 |
| F4 網路成員 | `net.apply` switch、`settings.set` AP、`silence.exit` 走執行中套用 | 同上；換金鑰時 mesh 中斷 1–2 s（Q5），今天是約 54 s |
| F5 無效 | 不進（開／改本來就被拒） | 同今天 |
| F6 恢復原廠中 | 不進（`FactoryHead` 的拒絕，`node/sl3.go:102-105`） | 同今天 |
| MM 維護模式 | pending／視窗內 `maint.enter` 被拒；公布並回報後才進得去 | 稍後再試（既有訊息） |
| 試用槽（S-slot，OTA 試用） | 不進（C7 `EBusy`） | 同今天 |
| S-helper-idle（晶片映像而身分載不起來） | **新的進入路徑**：視窗內 helper 重啟。§5.5 讓它排定重開後才停在這裡，重開後回到正常 | 節點重開一次 |
| S-bench（bench rom，dropbear 在 f1 就在跑） | 不受視窗影響（閘門只在啟動時問）；已連的與新的 ssh 都照常 | — |
| S-p6（p6 不可用） | payload 類仍被閘門拒；claim 的 ok 只看閘門放行的服務（`servicesUp`，`sl3.go:323-337`） | 同今天 |
| S-chip（執行中換晶片板） | A3 抓到 → F0 → 重開 → `f5 identity`（＝今天重開後的結果） | 同今天 |
| S-joinwatch | §9 | — |
| S-stage | 不變：斷電或 helper 重啟 → 對齊 HEAD（重開後 S11 套用已提交的一代） | — |
| S-pwr | 不變：任何一步斷電 → 最後一次提交的 HEAD（R110） | — |
| S-time（#174） | 不碰：套用不讀時鐘；上膛與期限用單調時間 | — |
| S-root | `root_password.reset`、`ssh_keys.set` 在 `applying` 時 `EBusy`；其餘 root 操作（手動 `uci`、`--converge`）見 L8 | 稍後再試 |

## 8. 機制狀態機與閉環檢查

圖：`255-radio-owner-states.svg`（黑＝今天，藍＝這次）。初始狀態 S0＝沒電（未上電）。
儲存值：持久＝R 的 HEAD（世代、`last_op{op,result,commit_boot_id}`）、承載鍵；這次開機＝`verdict`、`converged`、封印、`r/gen`；行程內（helper 死就沒了）＝上膛計時、`applying`、`verdictMu`。
狀態的統一定義：（`last_op` 是否 pending 且本次開機提交、`converged` 在不在、原始 verdict、上膛與否）。

| 從 | [條件]／動作 | 到 |
|---|---|---|
| S0 沒電 | [上電] | S1 開機中 |
| S1 | [S11 完成]／寫 verdict、套用、讀回、寫 `converged`；之後 S89 回報上一次開機的 pending | S2 已定案（無本次開機的 pending） |
| S2 | [開／改，H2 不過]／提交、今天的 delay 上膛 | S4 等重開 |
| S2 | [開／改，H2 過]／提交、T_WIN 上膛、回覆鍵 8 | **S3a 已提交、視窗未開**（`converged` 在） |
| S3a | [A1–A4 過]／移除 `converged`、封印 | **S3 視窗**（`converged` 不在） |
| S3 | [A5–A9 過]／公布、寫回 `converged`、延長上膛 | **S3j 已公布、等回報**（pending、`converged` 在、verdict valid） |
| S3j | [A12 寫成]／解除上膛 | S2 |
| S3a、S3、S3j | [任何一步失敗]／`RebootNow` | S4 |
| S3a、S3、S3j | [套用者卡住；計時到]／擊發 | S4 |
| S3a、S3、S3j | [helper 死掉又起來]／§5.5 或 `Open`：5 s 後重開 | S4 |
| S4 | [重開指令生效] | S1 |
| S4 | [重開失敗兩次，Store 在]／`last_op = failed(reboot)` | S5（`converged` 在）或 **S5′（`converged` 不在）** |
| S4 | [重開失敗兩次，Store 不在（§5.5 的分支）]／只記 log | S5′（`last_op` 仍 pending） |
| S5、S5′ | [任何原因的開機] | S1 |
| 任何 | [斷電] | S0 |

**循環**：

| 循環 | 靠什麼停 | 上限 |
|---|---|---|
| S2→S3a→S3→S3j→S2（成功，一個 op 一圈） | 每一圈要擁有者簽章的新 op（nonce） | 人 |
| S2→S3*→S4→S1→S2（失敗退回） | 重開後 `commit_boot_id` 不是這次開機 → 不再套用，只回報；一個 op 最多一次執行中嘗試、一次重開 | 1 |
| S3*↔helper 重啟 | 新的 helper 不重試套用（`applying` 不在、`waitingReboot` → 只排重開） | 1 次重開 |
| S1（S11 也失敗）→ f5 internal → joinwatch 重開 → S1 | 既有：帳本每 5 次開機最多一次（`joinwatch:20`） | 既有 |
| S4→S5 | `RebootOrFail` 只試兩次 | 2 |

**死路**：
- S5（既有）：重開排不成、`converged` 在、服務照舊、`last_op = failed(reboot)`。任何一次開機都會套用。
- **S5′（新）**：從 S3 來而重開排不成 → `converged` 不在：受閘服務不接受新的啟動、狀態變更動詞（含「關」）被拒，直到有人重開（拔電；reset 長按重開，`255-state-layout.md:84` ⚠️ A17）。
  承載鍵是 F0／F1／F2 留下的那一種，電台留在原樣。重開後 S11 套用已提交的一代。App：`failed(reboot)`，或（§5.5 分支）一直 pending／連不上 → 鍵 8 的秒數過後顯示「請將節點斷電重開」。
  **（2026-12-14 補，真機發現）**S5／S5′ 之後的那一次開機，S89 把前一次開機寫的 `failed(reboot)` 跟 `pending` 一樣判定、寫回結果（`rwrite/report.go` `owed`）；寫的那一次開機不回報；回報寫回之前，狀態鍵 10 把它說成 `pending`（套用中），`Facts` 也算成等回報（否則剛斷電重開的節點在判定的 120 秒內仍叫人斷電）。之前沒有寫回，`last_op` 一直是 `failed(reboot)`，App 在節點已重開後仍寫「請將節點斷電重開」（追溯表 E6b）。
  進入條件都是雙重故障：套用失敗或 helper 死掉，**而且**下列之一——`batman-slot reboot` 連續失敗兩次；重開指令本身卡住不返回（今天沒有期限；執行中給它 30 s）；helper 重啟後讀不到 R（`Open` 每 60 s 重試、不排重開，`helper/sl3.go:386-392`；§5.5 的分支掛不上 p5）。
  這段期間節點留在失敗當時的電台設定上（可能是舊金鑰），不能靜默、離開、撤銷。擁有者要知道有這個狀態（§19 D5）。
  `RebootNow` 在 op 已不是 pending 時不重開（`rebootFailed` 的同一個條件）；`Extend` 每個 op 只接受一次，只由 A9 在重驗通過之後、寫 verdict 之前呼叫。

**成對條件**（進得去／留得住）：進入執行中套用的條件（H2）與退回的條件（任何失敗）指向同一個目的地（S4→S1→S11），沒有「過去又被丟回來」的路徑：重開後不會再嘗試執行中套用。

## 9. 依賴元件在每個狀態做什麼、中斷表

### 依賴元件在每個狀態做什麼

| 狀態（最長） | 依賴元件 | 這段期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| S3a（起跑延遲 0／3 s；switch 20 s；＋A2 ≤20 s） | 全部 | 與 S4 今天相同：照舊判定運作 | 「正在套用」 | A4 或 F0 | T4 |
| S3（≤T_WIN；典型數秒） | 服務閘門 | 新的啟動被拒；已在跑的不動（含 ssh 連線） | — | A9 或重開 | T3 |
| S3 | 無線閘門 | A4–A7 之間封印不在 → 新的 `setup` 被拒、留 latch；空中的電台不動 | — | A7 寫封印；A8 收 latch | T5 |
| S3a、S3 | provd | 狀態變更動詞得到 `EBusy`；唯讀照答（`info.state` 最多被 A5 擋約 9 s，< `CtlWait` 10 s；`status.get` 不被擋） | — | A9 | T4（把 A5 拖到上限，量 `info.state`、`status.get` 與 ctl 重連次數） |
| S3、S3j | App | 每 2 s 讀 `status.get` 等 `last_op` 離開 pending；斷線 → 既有的「正在重開」（鍵 6）；鍵 8 的秒數到了還連著、還 pending → 「請將節點斷電重開」 | 「正在套用」→ 結果 | `last_op` 定案／斷線／鍵 8 到時 | T9 |
| S3 | OTA／batman-slot、autocommit | commit／try `die`；`sl7_committed_boot` 等 `converged`（它自己上限 120 s，之後跳過這次開機的 boot-tidy——只在開機後頭兩分鐘內剛好碰上視窗時） | 更新稍後 | A9 | T3 |
| S3 | joinwatch（poll 15 s，一次開機一個決定） | 讀原始 verdict。起點 f1：`verdict_locked` → 不重開。起點 valid：若決定的那個 tick（未入網滿 `t_reboot` 3600 s）剛好落在封印對不上的那一秒 → `jw_unverified` → 可能自動重開一次（帳本有界）＝等同視窗中斷電 → S11 套用新一代 | 最壞多一次重開 | — | T8（讀碼已確認 `joinwatch:132-166,228-262`；真機量視窗內的 `joinwatch.state`） |
| S3j（join／switch 之後） | joinwatch | 開機未滿一小時、之前沒做過決定的節點：決定的 tick 若落在「剛套用完、plink 還沒起來」→ `reboot_helps` 可能為真 → 一次有界的自動重開（＝今天的行為：今天一定重開）。開機超過一小時的非成員已做過 `NOREBOOT` 決定（Q9 量到），不會 | 最壞多一次重開 | JOINED 或決定 | T8-join（兩台節點） |
| S3 | meshled（約 5 s 取樣） | 封印對不上超過幾秒才會記 `FAULT DARK wireless-refused`（Q9）；成功路徑上那一段約 1 s。mesh 介面起落時在幾種樣式間跳 | 燈號可能閃 | — | T8（記錄，不改） |
| S3 | hotplug、mesh11sd | 它們的 `wifi up` 在 A4–A7 被拒；mesh 介面出現／消失時 mesh11sd 自己重啟（Q9） | — | A8 | T5 |
| S3j（≤T_JUDGE） | 全部 | 判定已是 valid、`converged` 在：一切照常；另一個開／改 `EBusy`（C7）；「關」允許 | 「正在套用」（等回報） | A12 或計時到 | T1 |
| S4（≤5 s＋關機） | 全部 | 同今天等重開；若從 S3 來，服務閘門仍關 | 「正在重開」 | 重開 | T2 |
| S5′（到有人重開） | 全部 | 同 S3；「關」也被拒 | `failed(reboot)` 或鍵 8 逾時的指引 | 人 | T13、NT-g |
| S2（由執行中進入，V0＝f1） | rpcd、tailscale、dockerd、guardian、firstload | A10 全新啟動，讀到新設定 | 已生效 | — | T1、NT-n |
| S2（由執行中進入） | 本來就在跑的：dropbear（bench）、openmanetd、network、wpad、mesh11sd、provd | §3 的讀者表；無線由 netifd 重載 | — | — | T17（每個有差異的承載鍵：寫入後由誰、何時讀） |

### 中斷表

中斷包括：斷電；結束 helper 的訊號（TERM：procd 停服務或關機，`main.go:368` 直接 `os.Exit(0)`；INT 同；HUP、PIPE：常駐行程沒有控制終端與管線輸出，不適用）；
panic；套用者卡住（計時器）；第二個實例（手動 `--converge`：§5.3 拒絕）。
留下的東西除了儲存值，還有：`p5.*` 掛載與掛載點（A5）、`r.new.*`、stage-1 子行程、`helper.flock`（隨行程結束釋放）、`/tmp/.uci` 的 0 bytes 檔、行程內的計時與旗標（消失）。

| 中斷在 | 留下 | 斷電後的開機 | helper 死掉又起來 | 套用者卡住 |
|---|---|---|---|---|
| H3 之前 | 無 | 無事 | 無事；App 重送 | — |
| H3 之後、A4 之前（S3a） | R＝N+1 pending | S11 套用 N+1、回報 | 補排重開（5 s） | 計時到 → 重開 |
| A4 之後 | ＋`converged`、封印不在 | 同 | 同（晶片映像走 §5.5） | 同 |
| A5 中 | ＋`r.new.*` 或 `r` 已換；`p5.*` 掛著；子行程 | tmpfs 清空 | 子行程收到 SIGTERM（`Pdeathsig`）；若它沒死，`readInto` 之後見到 `p5.*` 會拒絕再掛（`converge.go:226-229`），但新的 helper 不再跑 stage 1，只排重開；關機時卸載 | 8 s 期限殺子行程 → F1 |
| A6 中 | ＋承載鍵寫了一部分 | S11 重新計畫、補寫（冪等） | 排重開。這 5 s 內承載鍵是半套（判定未放寬、服務閘門關） | uci 30 s 期限 → F1（上鎖） |
| A7 之後 | ＋封印＝新 sha | 同 | 同 | 同 |
| A8 中 | ＋電台可能已在新設定上空中、判定仍舊 | 同 | 同（保守：服務仍鎖） | 30 s → F2 |
| A9 之後（S3j） | 判定新、`converged` 在、pending | S11；回報 | **仍排重開**（不推斷「其實做完了」）：多一次重開，不會錯 | 計時 T_JUDGE 到 → 重開 → 下一次開機回報 |
| A12 之後 | 定案 | 一般開機 | 一般啟動 | — |

## 10. 跨元件對話（階梯圖）

檔案：`255-radio-owner-ladders.mmd`。線：App ─**B5**─ provd ─**B6**─ helper（root）─ netifd／閘門／晶片（**B7**）；本機其他程式對 RUNDIR、`/tmp/.uci`、helper 的 CLI 是 **B15**；手機連節點 AP 是 **B11**。

每條線的限制與來源：
- App：等 `last_op` 最長＝鍵 8（330 s）；退回重開時的搜尋視窗＝鍵 6 夾在 [30,600] s、缺鍵預設 150 s（`app/rust/batman-proto/src/flow.rs:326-343`）。
- provd：等 helper 的一個 ops 請求最長 330 s（`provd/server.go:24`）；ctl 請求 10 s 無回應就重連、60 s 無成功算不新鮮（`:23,27`）；回覆鍵白名單 4–7（`provd/session.go:731-742`）；一次只有一個 ops 請求在途（`:861`）。
- helper：起跑延遲 0（計畫不動無線檔）／3 s（`sl3verbs.go:30`）／switch 20 s（`sl3net.go:29`）；T_WIN 120 s、T_JUDGE 210 s（新）；重開 5 s、重試 10 s、判失敗 60 s（`rwrite.go:34-35`、`helper/sl3.go:361`）；A5 8 s；判斷牆上時間 120 s、執行中每 1 s（開機路徑 5 s，`helper/sl3.go:30-33`）。
- netifd：A2 20 s、A8 30 s（量到：開 AP 4 s、原地改 1–5 s、mesh 1–2 s，Q1–Q5）。joinwatch：poll 15 s、`t_reboot` 3600 s（`joinwatch:20`）。

| 階梯 | 情況 | 結束時各方以為的 vs 實際 |
|---|---|---|
| L1 | 改 AP（valid 起點），成功。回覆 `{4, 6, 8}`；helper 每個回答的內容與 App 怎麼用都畫出 | App「已生效」；實際 S2、valid、`last_op=ok`。一致 |
| L2 | 認領（f1 起點），成功；服務在公布後才起 | 一致 |
| L3 | 套用失敗 → 提前重開。App 的 `status.get` 仍是 pending，接著斷線 → 「正在重開」→ 重連後讀到 `ok`／`failed(…)` | 斷線前的幾秒 App 以為「正在套用」、實際「即將重開」：畫面在斷線時更正。一致 |
| L4 | **拒絕**：視窗內第二個請求（開或關）→ `EBusy`；helper 重啟後 → `EState` | App 顯示稍後再試。一致 |
| L5 | **不回答／中途重啟**：helper 在 A5–A8 死掉。provd 的 ops 請求早已回完；ctl 斷線重連；helper 起來後 5 s 重開（晶片映像：§5.5，helper 不服務 → provd 無廣播 → App 看到節點消失） | App「正在重開」；實際重開。一致。重開也失敗 → S5′：App 等到鍵 8 的秒數 → 「請斷電重開」。一致 |
| L6 | 手機連在被改的 AP 上（B11＋B5 的 HTTP）：回覆先到（3 s）→ hostapd 換設定 → 手機斷線 → App 走既有的重連（BLE 或新的 AP） | App「正在重開／重新連線」；實際節點沒重開、新 AP 在空中。**不一致的一格**：字句說重開而其實沒有——重連後讀到 `last_op=ok` 即更正；T9 改成「正在重新連線」 |
| L7 | 另一邊是**惡意**的（B6：被攻破的 provd）：重放舊請求、在視窗內連發、改回覆鍵 8、丟掉回覆 | helper：owner-op 綁 nonce 與 body 雜湊（R44）、認領證明由晶片比對；視窗內一律 `EBusy`；套用的內容只來自已提交的 R。provd 能做到的只有讓 App 的畫面錯（既有殘餘）與丟回覆（App 以為失敗，實際已套用——`status.get` 也經 provd，同一個殘餘） |
| L8 | 另一邊是**惡意**的（B15：本機 root 在 H2 之後暫存 uci、在視窗內改無線檔、呼叫 `--stage1 --live-id`、`--converge`；本機**非 root** 想建 `/tmp/.uci`） | A6 的第二次檢查 → F0（不 commit，delta 不落地）；A6 之後才暫存 → A7 → F1（不 commit）；改檔 → 兩次雜湊不同或 A9 的重驗 → F；子行程只印一行、不寫權威狀態；`--converge` 被拒；非 root：目錄已由 root 建好，建不出也換不掉 |
| L9 | helper 對本機的三個對象**不回答／拒絕／中途重啟**：netifd（`ubus` 不回 → A2／A8 逾時 → F0／F2；`network restart` → 電台沒起來 → F2）、stage-1 子行程（不結束 → 8 s 殺掉 → F1；輸出不是一行 → F1）、procd（init 指令卡住 → 20 s 殺掉、繼續；服務沒起來 → A11 報 `failed(services)`） | helper 以為的＝它自己讀到的狀態；沒有一格靠對方的說法 |

## 10b. App 端的顯示契約

擁有者的原則（2026-12-11）：連線穩定、迅速；畫面顯示就是實情；不繁複贅述；延續 iPhone App 的使用經驗，不自創。

**照哪個既有做法**：

| 來源 | 它怎麼做 | 我們照用的 |
|---|---|---|
| Apple HIG「Loading」 <https://developer.apple.com/design/human-interface-guidelines/loading> | 最好的載入是使用者沒察覺就結束；超過一兩下才顯示進度 | 套用典型數秒：不換頁、不跳視窗，原地顯示 |
| Apple HIG「Progress indicators」 <https://developer.apple.com/design/human-interface-guidelines/progress-indicators> | 知道多久用有刻度的，不知道用轉圈；避免「loading」這類空話 | 套用中＝轉圈；只有重開（節點給了秒數）才顯示倒數 |
| Apple HIG「Feedback」 <https://developer.apple.com/design/human-interface-guidelines/feedback> | 狀態放在它描述的東西旁邊 | 結果顯示在那一列本身 |
| Apple HIG「Alerts」 <https://developer.apple.com/design/human-interface-guidelines/alerts> | 不要用警示視窗只為了告知 | 成功不跳視窗、不加一頁 |
| iOS 設定 ▸ Wi-Fi（觀察，非文件） | 點一個網路：那一列轉圈 → 打勾；失敗才出一句話 | 同一個形狀 |

App 已有的部件，直接用，不新增元件：`StatusHero(look, text, next)`、`Look.busy`（`app/lib/ui/widgets.dart:8`）、首頁每台節點那一列的句子與「讀取於 hh:mm」（`home_logic.dart:225-255`）、
取名頁的狀態列（`add_pages.dart:74-82`）、Wi-Fi 頁的「目前的名稱」列與既有的斷線提醒（`settings_pages.dart` `WifiPage`）。按鈕的字從 `Btn` 表來、每個畫面最多一個實心按鈕（既有的畫面測試會擋）。

**三條規則**：
1. **原地、一個地方。** 套用中：那一列轉圈，舊的值留著。完成：那一列換成新的值。沒有成功視窗、沒有多出來的頁。
2. **顯示的值一定是套用之後從節點讀回來的**（§3 的快取契約），不是 App 送出去的值。讀不到就繼續轉圈，不先說成功。
3. **字越少越好。** 套用中不寫句子；只有需要使用者做事、或結果不是他預期的，才出一行字。倒數只在重開時出現。

| 操作 | 顯示在哪 | 完成時那一列顯示（讀回的事實） | 例外才出現的一行 |
|---|---|---|---|
| 認領 | 取名頁上方的狀態列；之後首頁那一列 | 「已加入這支手機：後四碼 XXXX」（既有）；首頁顯示節點自己的狀態句。有鍵 8 時不顯示「節點正在重開」那一句 | 退回重開：既有的「重開中，約 N 秒後回來」 |
| 改 AP | Wi-Fi 頁「目前的名稱」列 | 節點讀回的新名稱 | 送出前既有的那一句斷線提醒，不加新的 |
| 改國碼 | 國碼頁目前值那一列 | 讀回的新國碼 | — |
| 入網 | 節點頁／首頁那一列 | 「已連上 N 個節點」（既有的 `link_state`，資料必須比入網新，`flow.rs:300-322`） | 附近沒人（isolated）：「已設定，附近還沒有其他節點」，不是失敗 |
| 換 mesh 金鑰 | 既有的換密碼結果頁（`255-app-switch-design-v3.md` §3.2、§5.2） | 「已收下新密碼，約半分鐘後換過去」；再按一次：「已是新密碼」 | 節點回報沒有換成：「請將節點斷電重開。」 |
| 結束靜默 | 節點頁／首頁那一列（App 入口尚無，P23） | 節點的狀態句 | — |

共同的例外：連線斷了（改 AP 時手機正連著它）→ 那一列顯示「重新連線中」並自己重連，重連後照上表；節點回 `EBusy` → 按鈕暫時不能按，不出錯誤句；
`E_RATE` → 下一個 tick 再問；鍵 8 加鍵 6 的秒數過了仍沒有結果 →「請將節點斷電重開」。

實作時的補充（#551，擁有者 2026-12-13 同意）：上面那一句是「等結果的那一頁」說的。離開那一頁之後，首頁與節點頁只知道「該回來的時間過了、沒再讀到」，分不出節點是卡住還是使用者走遠，所以那一列寫「重開後還沒回來」，下一行「節點就在旁邊仍然如此：請將節點斷電重開。」，10 分鐘後回到一般字句；節點自己回報 `failed(reboot)` 時才直接寫「請將節點斷電重開」。重開或套用期間，恢復出廠、移除、重新認領都關著；節點給的秒數在 App 端有上限。

測試（T9）：每一列一個 Rust `flow` 測試（從假節點的回答得到要顯示的事實）＋一個 Dart 畫面測試（三個建置）；假節點帶 §11 列的拒絕與限流。
⚠️ 入網、結束靜默、換金鑰三個頁面現在的元件與字句只讀了一部分，實作前逐頁讀過再定。

## 11. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | 每次電台 `setup` 都問閘門，teardown 不問；閘門不讀 verdict／`converged` | `/rom/lib/netifd/netifd-wireless.sh:438-446`（6c89）；`gate.sh:117-140` |
| A2 | 封印對不上時被拒的電台留 latch；重新封印不解除；逐支 `wifi up` 解除 | 真機 P16；Q4 |
| A3 | `converged` 不在時受閘服務、OTA、狀態變更動詞都拒 | 真機 P18；`gate.sh:63-64`；`batman-slot:1038,1058`；`node.go:247-253` |
| A4 | 第三方暫存的 delta 會被我們的 commit 帶進檔案；只有 root 能在可信的目錄暫存 | 真機 P17；`helper/status.go:53-80` |
| A5 | overlay 滿時 `uci commit` 回 0 而截檔；batch 前有剩餘空間檢查（256 KiB） | 真機 P19；`ckeys/uci.go:454,520-529` |
| A6 | 改了檔、重新封印後 `network reload` 讓電台換上新設定；舊設定在那之前留在空中；AP 的 hostapd 行程不換、mesh 的 supplicant 換 | 真機 Q1–Q5 |
| A7 | `wifi down` 在 setup 在飛時會留下 netifd 不知道的介面；等安定後不會；量過的補救有效 | 真機 Q6–Q8（AP 與 mesh 各 4＋4 次） |
| A8 | 握著晶片的常駐行程可以重讀公鑰 | `se608/cmds.go:36`、`se608/dev.go:38,70`（`Dev.Do` 有 mutex）、`helper/chipid.go:50-53`。⚠️ **真機沒做過**：T6 |
| A9 | stage-1 子行程自己開晶片會撞常駐行程的鎖；stage 1 可以收注入的身分 | 真機 P26；`rstore/rstore.go:98`、`converge/child.go:17` |
| A10 | 認領在 6c89 上可以整條在執行中完成（被駁回的 12-07 分支程式量到，量測成立） | 真機 P27 |
| A11 | joinwatch 一次開機一個決定；讀原始 verdict；`since` 從第一次看到未入網起算 | `joinwatch:132-166,200-235`；Q9 |
| A12 | 要人操作的無線寫入門已在源頭關掉 | `255-state-layout.md:83`、追溯表 `:142-143`；openmanetd 執行檔裡的拒絕字串。⚠️ firmware fork 的 patch 與按鍵測試我沒讀；設計對它的依賴只有「視窗內沒有別人改檔」，那由 `h1==h2` 與 A9 的重驗兜底 |
| A13 | `Report` 不看 boot id、會再提交一代；`Awaiting` 排除本次開機；回報後 `rebootFailed` 不再動它 | `rwrite/report.go:43,54-77`、`rwrite.go:461-490` |
| A14 | `RUNDIR/r` 的讀者只有 helper 自己 | grep：`helper/converge.go:188`、`helper/sl3.go:116`；腳本裡沒有 |
| A15 | 國碼只在非成員時能改，而非成員的 mesh 電台是 disabled → HaLow 不會在空中換國碼 | `sl3verbs.go:309-311`、`ckeys/uci.go:340`。⚠️ AP 那支（brcmfmac）在空中換國碼**沒量**：T1-country（只動 5 GHz AP） |
| A16 | `batman-ots-firstload boot` 可以在開機之後執行一次（它等 docker 引擎、有自己的 latch） | `init.d/batman-ots-firstload:30-60` 只讀了開頭。⚠️ **未證**：NT-n 在有 baked tar 的卡上做；不成立時的退路是「payload 的首次載入等下一次重開」並寫進 App 文案 |
| A17 | reset 長按可以把 S5′ 的節點重開 | `255-state-layout.md:84`。⚠️ 未驗：T13 真機 |
| A18 | mesh 介面在執行中出現後，mesh11sd 與 batman-adv 會接上 | Q5／Q9：介面 2 s 起來、mesh11sd 重啟一次、`peers=0`（沒有第二台）。⚠️ **兩台節點真的連上沒量**：T1-join（47ee＋6c89） |
| A19 | `uci commit` 重建無線檔時保持 0600 | 真機 Q13：commit 是寫暫存檔 `.wireless.uci-XXXXXX` 再換名，暫存檔與結果都是 0600，呼叫者 umask 022 時也是（6 次 commit、抓到 4 個暫存檔） |
| A21 | 只改金鑰（SSID／mesh id 不變）時 `network reload` 會重跑那支電台的 setup、舊金鑰的連線被踢掉 | 真機 Q10：AP 只改金鑰，`hostapd-phy1.conf` 的雜湊在 reload 與 `wifi up` 兩種做法下都變、沒改時不變（Q11）；mesh 換金鑰 supplicant 換行程（Q5）。⚠️ 舊密碼連著的手機有沒有被踢掉**沒量**：NT-s |
| A22 | libuci 會不會讀非 root 建的 savedir | 真機 Q12：**會讀**（目錄與 delta 屬 uid 65534、755 或 777 時 `uci get` 照樣讀到暫存）。所以 H2／A6 先確保目錄是 root 的 0700 是必要的 |
| A23 | 平常節點上 `/tmp/.uci` 是 root 0700、裡面只有 0 bytes 的檔（H2 會通過） | 6c89，2026-12-11 唯讀看一次：`drwx------ root`，`firewall`／`mesh11sd`／`wireless` 都是 0 bytes。n=1；T1 每次記錄 H2 的結果 |
| A20 | 沒有已發行的 App 需要相容（v3.0 之前不發行、不實際部署） | 擁有者決定（v2.0 state layout plan）；bench 的手機 App 與節點同一個 repo |

**測試替身**：App 測試用的假節點要帶真節點的這些拒絕與限制——視窗內 `EBusy`、helper 重啟後 `EState`、C7 `EBusy`、ops 330 s、`status.get` 最多延遲 8 s、回覆鍵 8＝330。
每個值的來源如上。假節點不模擬的：`network reload` 的實際時間、手機在 AP 上斷線——由 T1-AP 在真機涵蓋。

## 12. DFD／信任邊界

碰到的邊界：**B5**（App↔provd：回覆多鍵 8；`last_op` 可在同一次開機內定案）、**B6**（provd↔helper：同一個新鍵；沒有新動詞；視窗內的 `EBusy`）、
**B7**（root↔晶片：套用時多讀一次公鑰）、**B11**（手機連的 AP 在執行中被改）、**B15**（本機其他程式↔RUNDIR、`/tmp/.uci`、helper 的 `--stage1 --live-id` 與 `--converge`）、**B8**（SD 卡：R 格式不變）。
碰到的流程：**F1**（認領）、**F6**（換 mesh 密碼＝switch）、**F11**（恢復出廠後再認領）、**F12**（成員看狀態）、**F14**（更新：視窗內不能 commit）。
DFD 新增的元素：沒有新行程、socket、持久儲存、RUNDIR 檔；新增一個子行程參數、一個回覆鍵、helper 行程內的一個 goroutine。

## 13. STRIDE

| 邊界／流程／元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 回覆鍵 8、同開機的 `last_op` | provd 可偽造（既有殘餘）→ App 畫面錯，節點狀態不受影響 | 同左 | `last_op` 在 R，有 signer_hash（認領為空，既有） | 鍵 8 不含秘密 | 丟回覆 → App 以為失敗；`claim.replay` 在視窗內 `EBusy`、之後可用 | 鍵 8 不授權任何事 |
| B6 helper 的套用者 | 冒充擁有者 → owner-op／認領證明由 helper 驗（R44） | 改 body → 簽章不符 | 同上 | 視窗內 `status.get` 沒有新欄位 | 連發請求 → `EBusy`，不佔鎖；視窗有計時器 | provd 觸發不了套用以外的寫入；套用內容只來自已提交的 R |
| B7 晶片（A3） | 開機後被換掉的晶片 → 當下重讀、id 不符 → 重開 → `f5 identity`（R101）。I2C 模擬器回放公鑰：與開機相同的既有弱點 | 只讀 | 失敗記一筆 helper log；重開後 `last_op=failed(converge)`（R119） | 公鑰不是秘密 | 不回 → F0 → 重開 | — |
| B11 手機連的 AP | — | — | — | 新 AP 的金鑰是 R 裡擁有者給的值；A8 之後、A9 之前新 AP 已在空中而服務閘門仍關（保守） | 手機斷線（L6） | — |
| B15 本機非 root | — | RUNDIR 0700 碰不到。`/tmp/.uci`：helper 在 H2 與 A6 都先確保它是 root 的 0700 目錄；非 root 在 helper 之前就建好 → 判為不可信 → 重開模式（＝今天）；之後建不出、換不掉（`/tmp` 是 root 的 `drwxrwxrwt`：6c89 2026-12-11 的 `ls -la /tmp/.uci` 的 `..` 一列）。實作：單層 `Mkdir` 之後一律 `Lstat` 檢查，不跟符號連結 | — | 讀不到 | 搶先建目錄可以逼每次都走重開（＝今天的行為） | — |
| B15 本機 root（我們自己的錯、其他 root 腳本） | root 已是全部 | H2 前暫存（任何 config）→ 重開模式，S11 的讀回再擋；H2 與 A6 之間暫存 → F0；A6 的檢查到 `uci batch` 之間（數十次 `uci get` 的時間，不是毫秒）暫存的東西會被我們的 commit 帶進檔案——A7 之後才出現的由 A7／A9 的暫存檢查擋，剛好在 commit 前出現而被吃掉的是殘餘（只有 root 做得到；root 可以直接改檔，那由雜湊擋）；視窗內改無線檔 → `h1≠h2` 或 A9 重驗 | — | 無線檔在 commit 當中的權限（A19、NT-f） | 反覆暫存 → 永遠重開模式 | 手動 `--converge` → 拒絕；`--stage1 --live-id` 不寫權威狀態 |
| F1 認領 | 拍到 QR 的人先認領（既有殘餘）。新的只有「不重開」——少了一段可被旁人察覺的消失 | 視窗內斷電 → R110：下次開機不是舊的就是完整的新狀態 | `last_op` | 密碼先到手機、之後才生效；R 一旦提交就不會有「永遠不會被寫進去的密碼」 | S5′ | 判定的放寬只在 §5.3 的尾端 |
| F6 換 mesh 密碼 | switch 物件由 pending 的 admins 簽（既有） | 斷電 → S11 套用新金鑰 | `last_op{switch}` | 舊金鑰在空中到新金鑰接手（1–2 s） | 失敗是**往前**（重開套用新的），不回到舊金鑰——R60 的「回到先前可用狀態」在這裡的意思見 §14 | — |
| F14 更新 | — | — | — | — | 視窗內 commit／try 被拒（有界） | — |
| 新元素：S3、S3j、S5′ | — | 視窗內變嚴的 `SetVerdict` 被拒而不寫回 `converged`（§5.3） | — | — | S5′：「關」被拒到有人重開 | F1／F2 之後承載鍵的狀態明列（§5.2） |

## 14. 安全

- **資產**：節點的控制權（擁有者、root 存取）、無線秘密（AP／mesh 金鑰）、可用性（留在網上、可管理）、判定的完整性。
- **攻擊者逐一**：
  - 遠端攻擊者（RF 範圍內）：沒有新的對外輸入；新 AP／新 mesh 金鑰是擁有者簽章提交的值。
  - 本機無特權程序：見 §13 B15；helper socket 的對端檢查不變。
  - 被攻破的元件（provd、openmanetd、租戶容器）：provd 見 L7；openmanetd 是 root、f1 就在跑：它暫存或改檔 → B15 root 那一列；容器碰不到 RUNDIR，f1 時不存在。
  - 被移除的成員／管理員：開／改都要現任擁有者或 pending 的 admins 簽；套用期間「關」（撤銷、靜默）被回 `EBusy`，上限與今天的差別見 §4b。S5′ 期間無限期被拒＝殘餘風險（§19 D5）。
  - 實體取得（節點、SD 卡、晶片板）：R 格式與卡上內容不變；換晶片 → A3；拔晶片 → 認領的 `CheckMac` 在提交前就失敗。
  - 供應鏈：沒有新的相依套件。
  - 我們自己的錯誤：實作時丟掉讀回結果 → §5.3 的尾端自己重驗，不靠紀律（NT-a、NT-b）；手動 `--converge` → 拒絕。
- **攻擊面變化**：新的輸入只有 `--stage1` 的 `--live-id`（本機 root 才給得出；格式錯 → rc 2）。回覆鍵 8 是輸出。沒有新的埠、動詞、設定鍵、環境變數。
- **特權**：套用者以 root 跑在 helper 常駐行程裡（本來就是 root）。它不對較低權限者可寫的路徑做事：RUNDIR 與 `/tmp/.uci` 的擁有者與權限在使用前檢查（`checkRunDir`、`uciStagedIn`）；
  無線檔的雜湊取前後兩次，公布前再取一次（TOCTOU）。被攻破的 provd 能讓它做的只有「套用已由擁有者簽章提交的那一代」。
- **秘密**：沒有新的秘密與存放位置；路徑與 S11 相同（R → RUNDIR 工作副本 0700 → `uci batch` 的 stdin → 無線檔 0600）。不進 log（只記鍵名，`helper/converge.go:111-115`）、不進 URL、不進 argv（`--live-id` 是節點 id，非秘密）。
- **失敗模式**：fail-secure。任何失敗 → 判定不放寬、`converged` 不寫回、F1 把存取檔上鎖並讓封印不在、重開由 S11 重新判定；執行中的失敗路徑不下 `uci commit`。唯一留在原樣的是電台（F1／F2 之後到重開前仍在空中，用的是擁有者授權過的舊或新設定）——理由：為了幾秒去動電台會引入 Q6／Q7 的風險；這一項列進放行表（`security-architecture.md:255` K14）。
- **R60**（中途失敗回到先前可用狀態）：本設計的失敗是「往前」——重開後 S11 套用已提交的新一代；這與今天相同（今天每次都這樣）。R 沒有退回機制（SL-3 凍結）。
- **驗證（負向測試；每一條在沒有對應控制時必須失敗）**：
  - NT-a：測試縫讓 `readBack` 回 `(valid, false)`、回 `(f5 internal, true)`：都不公布 valid、都重開。負對照＝12-08 分支的程式在同一個縫下公布了 valid。
  - NT-b：直接呼叫公布的尾端而封印不在／封印 sha ≠ 現檔／工作副本的 `last_op` 不是這個 op／`/tmp/.uci` 有暫存／**承載鍵是上鎖的而封印對得上**（(f) 的負對照）：一律拒絕。
  - NT-c：起點 `factory-pending`、f5 要求放寬：拒絕。視窗內或 F 之後呼叫 `SetVerdict(f5)`：拒絕、`converged` 仍不在（負對照：今天的 `SetVerdict` 會寫回）。
  - NT-d：**在 valid 的成員節點上**（上鎖計畫一定會改無線檔的情形）。root 在 H2 之前暫存 `system`、`dropbear`、`network`、`wireless` 各一次：重開模式、四個檔的 sha 在重開前不變。H2 之後、A6 之前暫存一個 `mode=sta` 的介面（測試縫）：F0，重開前與重開後無線檔都不含它。batch 之後、A7 之前才暫存：F1，同樣不含（負對照：F1 呼叫完整的 `lockDown` → 重開後那個介面在檔案裡）。
  - NT-e：先刪掉 `/tmp/.uci`，由非 root 在 helper 檢查前建立（一次放 delta、一次是空目錄）：重開模式，`/etc/config/*` 不含該 delta；在 A6 之後嘗試建立：建不出（負對照：helper 不先建目錄 → 建得出，記錄 libuci 有沒有讀它）。
  - NT-f：改 AP 的那次，用 inotify（或 strace uci）看無線檔與它的暫存檔在 commit 當中的模式，不曾對 group／other 可讀。不成立 → uci 的子行程設 umask 077（只對那個 exec）。
  - NT-g：視窗內送 `silence.enter`、`owner.remove`、`reset`、`claim.replay`、另一個 `settings.set`：`EBusy`；helper 重啟後：`EState`；假節點用同樣的碼。
  - NT-h：A6 中途失敗（overlay 低於門檻；一個 config 讀不到）：重開前 shadow 的 root 欄是 `!`、判定始終沒放寬。
  - NT-i：先用測試縫（重讀公鑰回另一顆的 id）：不公布、重開後照 S11 的判定、有 log。帶電換晶片板有硬體風險，不做；拔掉晶片後認領（斷電拔）：提交前被拒。
  - NT-j：S11 的 stage-1 子行程不帶 `--live-id`；給它錯的 `--live-id` → stage 1 回 f5 → F1。
  - NT-k：S11 之後手動 `--converge`：拒絕，verdict／`converged`／無線檔不變。
  - NT-l：A12 的 `Report` 寫不進（p5 唯讀的測試縫）：計時到重開，下一次開機回報；期間另一個開／改 `EBusy`。
  - NT-m：讓一個 init 腳本卡住（A10）：20 s 後被殺、其餘服務照起、回報照寫。讓 `uci` 卡住（A6）：F1。讓套用者整個卡住（測試縫）：T_WIN 到時重開（負對照：不上膛 → 節點停在 `converged` 不在）。
  - NT-n：執行中認領後 firstload、guardian、tailscale、rpcd、openmanetd、`prov-state` 各自的狀態等於 §3 的表。
  - NT-o：非 root 程序寫 RUNDIR、連 helper socket 送開／改：失敗。
  - NT-p：晶片映像，A5–A8 之間殺 helper：5 s 後重開、重開後是新的一代、重開前判定沒放寬（負對照：沒有 §5.5 → 停在 S-helper-idle）。
    ⚠️ 6c89 不在可切換的插座上：先在單元測試證明 §5.5，並先確認 bench rom 上 `converged` 不在時**新的** ssh 連線仍進得來（dropbear 已在跑，閘門只在啟動時問），再做真機。
  - NT-q：靜默中改 AP、靜默中 switch（T1-switch-silent）：**沒有重開**、`last_op` 是 ok／`ok(silent)`、A8 之後沒有任何電台介面是 UP（以核心為準）。負對照：先讓一支電台留在空中（Q6 的做法）再做 → 第 5 點把它收掉。
  - NT-r：mesh 介面起來但沒被 batman-adv 接上（測試縫）：F2、重開後接上。
  - NT-s：AP 只改密碼：產生的設定檔雜湊改變（Q10 已量）、**已用舊密碼連著的手機被斷線**、用舊密碼連不上；讓 reload 不重跑 setup（測試縫）→ 補一次 `wifi up`，仍不變 → F2。
- PR 前另外跑 `/security-review`；它不取代這一節。

## 15. 基準文件更新

設計**凍結時**一起改（公開複本隨合併設計的 PR；追溯表先改、測試跟著改）：

| 基準 | 改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | 改成：`:148`「判定在一次開機裡只會變嚴」→ §5.3 的 D1 文字（定義在 `r/gen` 上）；§5 T3 與各開／改轉移的提交點／斷電欄加「執行中套用；失敗退回重開」；S-helper-idle（`:179`）加進入路徑與 §5.5；S-joinwatch（`:184`）加 §9 的兩列；新增 S5′；修改紀錄一筆 |
| 威脅模型 `255-threat-model.md` | 新增：R101 的執行中情況（A3）、R110 的視窗內斷電、B15 的 `--live-id`／`--converge`、R116 表加這兩個 root CLI 入口；§10 殘餘風險加「S5′：已套用或半套用、服務關、不能做任何『關』，到有人重開」與「F 之後到重開前電台留在原樣」；R60 加一句「開／改的失敗是往前」 |
| 安全架構 `security-architecture.md` | 改成：擁有權表 `:228`（R 的讀者加「helper 的執行中交易，唯讀」）、`:231`（「helper 在運作中只做『關』」→ 加「與執行中套用」）、`:232`（無線密碼「運作中不寫」→「運作中只由執行中交易寫」）；I-4 的 #255 列加「套用可發生在執行中，提交點不變」；放行表 `:255` 加 K14 的一筆（F 之後電台不動） |
| 元件階梯圖 | 新增 L1–L8；既有的開／改階梯標成「重開模式」 |
| `255-state-layout.md` §6／§6.1：`:62`、`:63`（全有全無：執行中同樣適用）、`:64`、`:71`、`:80`、`:81`（「關：立即」加「視窗內最長 T_WIN 回 `EBusy`」）、`:82`（開／改 → 加執行中的路徑）、`:83` | 明文改寫 |
| `255-sl3-write-side.md`：C6（`:58`）、§4 回覆（鍵 8）、§5 第 1 步與第 3 步表（`:80-88`）、`superseded`（`:90`，標成未實作或實作它，§19）、`:183`、N50（`:267`）；`255-state-layout-trace.md:135`（`TestSetVerdictOnlyStricter`、`TestS89NoRuntimeRetry`）、`:172` | 明文改寫；測試的斷言先改 |
| 程式註解：`converge/converge.go:10`、`:427-430`、`:529-532`；`helper/s89.go:3-5`、`:147-150`；`gate.sh:27-31`；`node/node.go:238-241`；`node/sl3verbs.go:3-12`；`node/sl3.go:153-155` | 隨實作 PR |
| openmanetd 的拒絕訊息（firmware fork 的 patch：「they apply after a reboot」） | 改字句 |

## 16. 追溯與測試的順序

凍結後、寫產品碼之前建立追溯表：§2 每條擁有權規則、§3 每個契約與每個讀者、§5 每一步與每個失敗類、§6 每條路徑、§8 每個狀態與轉移、§9 每一列、§14 每個主張，各對到 T／NT。
**先在現行系統上記下負對照**（T1 的六個動詞今天都重開；NT-a…NT-q 在沒有對應控制時的結果），再寫程式。

**驗收數字**（A-m12；今天 App 端約 54 s；以下是上限，不是量到的）：在晶片節點上，從 App 按下到那一列顯示讀回的結果——認領、結束靜默 **≤ 10 s**；改 AP、改國碼 **≤ 20 s**（起跑 3 s）；
我的估計（未量）：認領 1–3 s、入網到電台起來 3–5 s、改 AP 6–10 s；
`converged` 不在的時間 p95 **≤ 10 s**；join **≤ 20 s 到 mesh 介面起來**，之後「已連上」取決於有沒有鄰居（上限 120 s，否則 isolated，同今天）；switch 另加既有的 20 s。
每個數字 n ≥ 5，原始輸出附在 PR。

需要兩台節點的：T1-join、T1-switch、T8-join（47ee＋6c89；47ee 現在由 #174 的 session 使用）。需要手機的：T1 全部、T1-AP、T9。只能真機的都列在這裡，沒有用模擬代替的。

## 17. 12-08 兩份審查的 12 個 BLOCKER 對照

| BLOCKER | 本設計 |
|---|---|
| A-B1、B-3 讀回失敗後公布 valid／失敗沒有上鎖 | A7 檢查 `(valid, true)`；§5.3 的尾端自己重驗；F1 上鎖；NT-a、NT-b、NT-h |
| A-B2、B-1 第二個判定寫入者、繞過 `converged` 視窗 | §2：一把 `verdictMu`、兩個入口都在 `converge`；A4 一定移除 `converged`；NT-c、NT-k |
| A-B3 提交與套用之間當機 | 提交時就上膛；helper 重啟補排（含晶片映像 §5.5）；NT-p |
| A-B4 失敗時刪掉 `RUNDIR/r` 而判定仍 valid | `r` 的讀者只有套用者自己（A14）；F 之後 `converged` 不在、5 s 內重開 |
| A-B5、B-6 「不寫無線」是從一台節點讀來的 | 沒有這個前提：每次都是完整交易；也不再有相反的前提（認領不寫 AP，§0） |
| A-B6 退路的重開也失敗 | S5／S5′，fail closed，明列 |
| B-2 身分用快取 | A3 當下重讀；NT-i、NT-j |
| B-4 掛 p5 沒拿鎖 | A5 握 `helper.flock`；鎖的範圍明列（§2） |
| B-5 暫存夾帶 | 整個 `/tmp/.uci`、H2 與 A6 兩次、公布前第三次；NT-d、NT-e |

## 18. 第一輪審查的回應

| 發現 | 回應 | 在哪 |
|---|---|---|
| A-B1 晶片映像 helper 重啟不排重開 | 身分失敗分支補排，照 `resetStartup`；狀態圖畫進去 | §5.5、§8、L5、NT-p |
| A-M1、B-MAJOR-8 鎖 | 三把鎖的範圍與順序；`helper.flock` 只包碰 p5 的步驟；唯讀最多延遲 8 s | §2 |
| A-M2、B-MAJOR-3 認領不寫 AP | 改掉前提；範圍擴到真的會寫無線的動詞；E 為空也要驗 | §0、§5.4 |
| A-M3、B-MAJOR-2(4)、B-MAJOR-8 `Report` 再提交一代 | D1 定義在 `r/gen` 與「內含這個 op」；回報用 `Report` 直接呼叫 | §5.3、A13 |
| A-M4 T_APPLY 沒有擁有者 | 提交時上膛（`Change.Delay`），`Store` 擁有；`Extend`／`RebootNow`／回報解除 | §2、§5.2 |
| A-M5 文件之間不一致 | 以本文為準；圖已重畫；`last_op.mode`、`reboot_in_s` in status、舊 App 條件都拿掉；拒絕碼照程式；`claim/finish` 的轉送路徑列入 T10；App 線的限制＝鍵 8 | §3、§10 |
| B-MAJOR-1 暫存檢查 | 整個目錄＋擁有者、兩次（＋公布前）；非 root 建目錄的行為照實寫 | §5.1 H2、A6、§13、NT-d、NT-e |
| B-MAJOR-2 D1 的閂 | 放寬只在交易尾端、明列轉移、自己重驗、讀原始 verdict、`SetVerdict` 新條件、S89 的實情 | §5.3、§4b |
| B-MAJOR-4 視窗內的拒絕 | `EBusy`（旗標）／重啟後 `EState`；「關」被拒、有界；S5′ 列為殘餘 | §3、§4b、§8、NT-g |
| B-MAJOR-5 依賴元件 | openmanetd 改對；firstload、guardian、autocommit、prov-state、tailscale 各一列 | §3 讀者表、§9、NT-n |
| B-MAJOR-6 F 的承載鍵 | F0／F1／F2 明列；F1 照 `boot` 上鎖 | §5.2 |
| B-MAJOR-7、A-m9 基準清單 | 補齊 | §15 |
| A-m1 `readBack` 自己上鎖 | 明寫，並成為 F1 的定義 | §5.2 |
| A-m2 暫存 TOCTOU | 同 B-MAJOR-1 | — |
| A-m3 `apply-tried` | 拿掉；循環的界限是 `commit_boot_id` 與 C7 | §8 |
| A-m4 openmanetd 在 f1 就在跑 | 改對 | §3 |
| A-m5 S4 的時間 | 用程式的數字（5 s＋10 s＋60 s） | §5.2、§10 |
| A-m6 prov-state、`auth.cont` | 各一列，不改的理由寫明 | §3、§4 |
| A-m7、B-MINOR-9 stage 1 的重用、子行程 | 只試一次、8 s、`readInto` 自己的掛載點、握 `helper.flock`、`Pdeathsig`、第三個參數 | §5.2 A5、§9 |
| A-m8、NT-l 回報寫不進 | 不解除上膛 → 重開 → 下一次開機回報 | §5.2 A12 |
| A-m10、B-MINOR-7 新的死路 | S5′ 明列、交擁有者（D5） | §8、§19 |
| A-m11 `SetVerdict` 讀 `ReadSettled` | §5.3 | — |
| A-m12 驗收數字 | §16 | — |
| B-MINOR-1 身分檢查 | 等價性照實寫；檔案節點是既有的恆真；fault hook、紀錄。**沒採納**「提交前也重讀一次」：結果與今天相同（重開後 `f5 identity`），少一個機制 | §5.2 A3、§13 |
| B-MINOR-2 手動 `--converge` | 這次開機已有 verdict → 拒絕 | §5.3、NT-k |
| B-MINOR-3 無線檔權限 | 量到 commit 後是 0600（A19）；commit 當中由 NT-f 量。**沒採納**全行程 umask 077：helper 還要建給 provd 群組的 socket 目錄 | §11、NT-f |
| B-MINOR-4 exec 沒有期限 | 每一步的期限；A10 每個 exec 20 s | §5.2、NT-m |
| B-MINOR-5 `mode` 欄位、能力宣告 | 都拿掉；R 格式不變 | §3 |
| B-MINOR-6 節點狀態圖沒走到的列 | 補齊 | §7 |
| B-MINOR-8 joinwatch 的計時起點 | §9 兩列；最壞多一次有界的重開，不加機制 | §9 |

## 18b. 第二輪審查的回應（v2 → v3）

| 發現 | 我的核對 | v3 的修改 | 在哪 |
|---|---|---|---|
| B-MAJOR-1 非 root 在檢查後才建 `/tmp/.uci` | 成立：`uciStagedIn` 把不存在當乾淨（`helper/status.go:55-57`）；檢查到 batch 之間有數十次 `uci get` | helper 先建好 root 0700 的目錄再檢查（H2、A6）；殘餘的描述改正 | §5.1 H2、§13、NT-e、A22 |
| A-M1 F1 的 `lockDown` 會 commit，把暫存寫進無線檔 | 成立：`lockDown`→`Keys(f5)`→`ApplyUCI`，commit 前不看暫存（`converge.go:157-164`、`ckeys/uci.go:137-177`）；`readBack` 的上鎖迴圈同樣 | **執行中的失敗路徑不下任何 `uci commit`**：A6 暫存不過 → F0；A7 只用讀回的第一段；F1 只上鎖存取檔、封印不在 | §5.2 A6／A7／F1、NT-d |
| B-MAJOR-2 尾端重驗分不出「上鎖後讀回通過」 | 成立（`converge.go:128-152`）。A7 不再用上鎖迴圈之後這條路已不存在，仍加一層 | 尾端自己再呼叫 `Verify(valid)` | §5.3 (f)、NT-b |
| B-MAJOR-3 A8 證明不了新秘密在用 | 成立：條件只看 up／SSID／mesh id | 改到金鑰的電台要有 setup 重跑的證據（設定檔雜湊），否則補 `wifi up`，再不行 F2 | §5.4 第 4 點、A21、NT-s |
| B-MAJOR-4 「關」被拒的界限寫錯 | 成立：`applying` 在 H4 設；今天提交後 5 s 內「關」立即生效（`rwrite.go:383-391`） | 寫真正的數字與改變了什麼；交擁有者（D5）。沒有改成「A1 才設」，理由在 §4b | §4b、§19 |
| A-M2 靜默中第 4 點不可能成立 | 成立（`desired.go:82-93`、`uci.go:338-342`） | 條件改成「那支電台在 E 裡」 | §5.4、NT-q |
| A-M3 缺讀者、限流、階梯、狀態的列 | 成立（`carry.go:55-72`、`session.go:935-942`、`status.go:314-318`） | 補 `ccRound`、`qr`、`resetStartup`、meshled、限流、L9、S-time／S-root／S-stage／S-pwr | §3、§7、§10 |
| A-m1 firstload 應先於 guardian | 照審查者引的行號改 | A10 的順序 | §5.2 |
| A-m2、B-m6 鍵 8 的值、Dup 回覆 | 成立 | 鍵 8＝起跑延遲＋T_WIN＋T_JUDGE；App 夾範圍、之後再等鍵 6；Dup 回覆帶鍵 8 | §3 |
| A-m4 認領時 E 不是空的 | 成立 | 改正 | §0、§5.4 |
| A-m5、B-m1 F1 的兩句不準 | 成立 | F1 重新定義（套用者自己上鎖存取檔） | §5.2 |
| A-m6、B-m4 S5′ 的進入條件與描述 | 成立 | 補齊；重開指令加期限 | §8、§19 |
| A-m7、B-m11 A5 的卸載與掛載衝突 | 成立（`converge.go:251`） | 卸載重試；掛不上 → F1（安全，多一次重開） | §5.2 A5 |
| A-m8、B-m12 `Audit` 插一代、計時器擊發後套用者才醒 | 成立（`helper/sl3.go:48`） | 執行中的 work==head 由「內含這個 op」決定；擊發後 `Extend`／`Report` 拒絕 | §5.2 A9／A11／A12 |
| A-m9 A18 失敗時沒有退路 | 成立 | mesh 介面沒被 batman-adv 接上 → F2；T1-join 排在這三個動詞實作之前 | §5.4、NT-r |
| B-m2 身分不符是 F0 還是 F1 | 兩處都可能：A3 讀不到 → F0；stage 1 判 `f5 identity` → F1 | 寫明 | §5.2 A3／A5 |
| B-m3 `Extend`／`RebootNow` 的條件 | 成立 | 寫明 | §8 |
| B-m5 缺的列（degraded、延後的 down、其他執行中寫入者） | 成立（`rwrite.go:169-171`） | 補；degraded → 重開模式 | §2、§4b、§5.1 |
| B-m7 NT-e／NT-f／NT-q 不是真的負對照；NT-i 的硬體風險 | 成立 | 各自改寫 | §14 |
| B-m8 期限加總 | 成立 | A10 整步上限 60 s；A7 30 s | §5.2 |
| A-m11、B-m9 行號 | 成立 | `gate.sh:63-64`、`carry.go:33-35` | — |
| B-m10 `--live-id` 在 argv | 節點 id 不是秘密（廣播裡就有）；不改 | — | §14 |
| A-m10 P22、P23 | 成立 | 列進 §19 | §19 |
| A-m3 C9 與 `applying` 的先後 | 成立 | C9 先 | §2 |

## 18c. 更正（2026-12-12，寫 `255-app-switch-design-v3.md` 時對過程式）

- §3 鍵 8 那一列說 C9 的重送回覆也帶鍵 8：**不帶**。`Store.Dup` 的回覆沒有 `ApplyMax`，重送得到的是 `{1, 4, 5: 0, 6}`（`rwrite/rwrite.go:320-334`；`node/sl3verbs.go:208-215`）。
- §2 的 `applying` 那一列、§5.1 H4、§18 的 A-m3 說「C9 的 `Dup` 在 `applying` 之前」：`dispatch` 入口的 `applying` 檢查在更前面（`node/node.go:257`），所以套用進行中的重送得到的是 EBusy，不是去重的回覆。
- 兩處都不影響已合併的行為；App 的 switch 流程不讀回覆的內容，也不依賴去重。

## 19. 待決與已知不足

- **D3 專利**：請求項對照已寫（§1）；**擁有者 2026-12-11：接受，往下做**。設計時避開 §1 列的三件事。
- **D5 兩件要擁有者知道的行為**（**擁有者 2026-12-11：兩件都接受**——以白話說明過兩件各自的代價與替代方案「鎖住時仍放行靜默」之後的決定；先前的建議是接受）：(1) 新的停留狀態 S5′：雙重故障才進得去，fail closed，重開即恢復；期間節點留在失敗當時的電台設定上，不能靜默、離開、撤銷，直到斷電。(2) 「開／改」送出後到套用完成前，「關」會被回 `EBusy`（典型數秒，最壞約兩分鐘）；今天在提交後的 5 s 內「關」是立即生效的。
- **D6**（擁有者 2026-12-11：照建議）：原來的兩位審查者只核對 §18b 的修改。結果：B APPROVE-WITH-CHANGES，0 BLOCKER／0 MAJOR／6 MINOR；A APPROVE-WITH-CHANGES，0／1／7。唯一的 MAJOR 是 v3 自己兩句互相矛盾（A9 的 `Extend` 順序與 §8 的條件），已照兩位一致的修法改正（先重驗、再延長、立刻寫入）；其餘 MINOR 也已改進本文。報告：`reviews/review-v3-A-check.md`、`review-v3-B-check.md`。這一版的最後一次修改沒有再送審。
- **第四批量測已做**（擁有者 2026-12-11 核准；`255-radio-owner-probes.md` Q10–Q13）：AP 只改密碼時設定檔雜湊會變、libuci 會讀非 root 的 save dir、commit 當中的檔案模式是 0600。還沒量的：舊密碼連著的手機有沒有被踢掉（要手機）、A18 兩台真的連上（要 47ee）。
- **〔2026-12-12 更新：P22、P23 由 `255-silence-design-v3.md` 處理〕** **`silence.exit` 沒有 App 入口**（P23）：節點端照做，App 的入口是 App 那一批的工作。`RUNDIR/closed` 沒有寫入者（P22）：既有，列進清單。
- **既有落差，這次不修、列進 #255 的清單**：(1) SL-3 §5 的 `superseded` 沒有實作——回報等待期間有「關」提交時，結果是 `failed(converge)`（`helper/sl3.go:48`）；執行中套用讓這個時段從「重開後」變成「套用後」，行為相同。
  (2) 讀程式與量測時另外看到一項「關」類的既有行為要查證，內容在私有清單；要先在真的路徑上重現再處理。
- **還沒有證據的假設**：A8（T6）、A15 的 AP 部分（T1-country）、A16（NT-n）、A17（T13）、A18（T1-join）、A19 的 commit 當中（NT-f）、A12（firmware fork）。每一項都有真機測試；A16 不成立時有寫明的退路。
- **沒量過的**：手機連在被改的 AP 上（T1-AP）、兩台節點真的連上（T1-join）、數字的 n 都很小（Q 批 n=1 或 4）。
- 這一版沒有新增任何「為了審查情境而加的機制」；比 v1 少三樣、多的七樣列在 §0 末，每一樣對應一個第一輪的 BLOCKER／MAJOR 或既有部件的延伸。
