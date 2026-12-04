# 審查 A — chip-backend-design-v1.md（#255 ⑥ 晶片後端接到 R）

日期：2026-12-04。審查者：獨立審查 A（重點：與現有 state layout 程式的接縫、每個宣稱的行為有沒有負向對照）。
唯讀：沒有改任何 repo、沒有碰節點。原始碼讀的是 WSL `~/Batman`，分支 `fix/255-se608-prelock-writes`（HEAD `9911c0cb`，`c00da9d7` 之上兩個只動 se608 / 文件的 commit）。

**結論：REJECT（v1 照現在的文字不能凍結；要出 v2 再審一次）。**
結構本身（卡上不放身分快取、R 只留 `node_id`、S11 用晶片比對、沒有新的判定名稱）我認為是對的，prior art 與現成平台對照都有。問題集中在三處：一個狀態機的出口實際上不存在（BLOCKER-1）、一個生命週期路徑沒有畫（MAJOR-1）、一個基準契約掛在已被拿掉的快取上（MAJOR-2）；另有一個測試接縫到不了 S11（MAJOR-3）。改動都是局部的，不需要新機制。

計數：BLOCKER 1、MAJOR 3、MINOR 11。

---

## 0. 我怎麼走的

從實際使用出發逐條走：新卡第一次開機、已認領節點開機、未認領的卡換到另一台、已認領的卡換到另一台、晶片在 S11 不回應一次、晶片在 S89 不回應、兩個方向的 OTA、恢復出廠、`se-burn` 與常駐 helper 同時存在、斷電。每一條都對原始碼。

設計裡標 ✅ 而我對過成立的：`rstore.Stage1` 只在有效世代呼叫 `liveID`（`rstore/rstore.go:96-98, 160-165, 208-224`）；`f5` 不提交（`batman-autocommit:537-539`、`batman-slot:1029-1034`）；SL-7 只對 `too-new` / `broken` 換槽（`batman-autocommit:380`）；沒有身分就不開 socket、`provd-stable` 不寫（`main.go:309-313, 374-377`、`batman-autocommit:574-578`）；試用槽與判定的閘門（`node/node.go:243-253`）；`OpenI2C` 今天是不阻塞獨占鎖（`se608/i2c_linux.go:27-39`）；`EnsureIdentity` 只在不存在時寫（`rstore/identity.go:14-21`）。

我沒有驗證的（標明）：節點上的量測（A4、A6）；firmware repo 的 `distroconfig.txt`；v1.6 映像在晶片節點上的行為；`stable.go` 刪除 `provd-stable` 的那段（基準 §2.4，未實作）；app 端。

---

## 1. BLOCKER

### BLOCKER-1（design）S4 的自動出口不存在：`f5 identity-lost` 時 joinwatch 不會重開

**情境**：已認領、已提交的晶片節點在野外開機。S11 讀槽 1 公鑰的 3 次嘗試（總共約 0.6 秒的視窗）都失敗——匯流排一次雜訊、`/dev/i2c-1` 比 S11 晚出現（A4 只量過一台一次）、晶片喚醒慢。判定 `f5 identity-lost`：mesh 不起、上鎖。設計 §4 說這個狀態靠「joinwatch 有上限的自動重開」回到開機中（轉移表第 11 列、迴圈表第 1 列、SVG 右上的箭頭）。

**證據**：
- `feed/batman-provision/files/usr/bin/joinwatch:148-163` `reboot_helps`：#255 映像上只有三種情況回「重開有用」——這次開機沒有 settled 判定、`f5 internal`、`valid` 但無線沒通過驗證。其餘一律走 `verdict_locked && return 1`（`:142-147`：不是 `valid` 就算上鎖）。`f5 identity-lost` 落在這裡 → `:228-229` 寫 `NOREBOOT | a reboot cannot fix`。
- 節點狀態圖（固定輸入）自己也這樣寫：`lifecycle-states-v3.md:89`（v4.5 `:145`）「S-joinwatch：F1 / F5 時不觸發自動重開」。
- 設計引用的 `s89.go:3-5` 那句「joinwatch's bounded automatic reboot brings the next S11」講的是 converge 失敗（`f5 internal`），不是 `identity-lost`。A8 標了 ⚠️「沒有重讀 joinwatch」——重讀的結果是假設不成立。
- 節點狀態圖對「晶片沒回應」的要求是 S-chip：「重試；恢復後回到原狀態」（v3 `:71, :85`；v4.5 `:121, :141`）。設計 §5 的對照表沒有 S-chip 這一列。
- 威脅模型 T-SE14（`255-threat-model.md:382-389`）把「因為晶片有一次沒回應就把健康的節點拿下來」列為要避免的結果之一；R101（`:1201`）要求行為「已決定、已說明、已測試」。

**後果**：S4 實際上是沒有自動出口的死路，出口只有人去重開機；而上鎖的節點 mesh 不起，遠端也進不去。設計自己寫了「晶片讓這個迴圈比較容易發生」。整個 §4 的閉環檢查在這個新增的主要故障狀態上是錯的；§10 生命週期、§13 的 D 欄也跟著錯。

**修法**（都不需要新機制；要擁有者決定走哪一個，因為這是產品行為）：
- (a) joinwatch 的 `reboot_helps` 把 `f5 identity-lost` 納入「一次有上限的重開」（既有的上限：`reboot_gap_boots` 5、`unjoined_boots_max` 3、要 p6 掛得上才記錄，`joinwatch:227-249`）。這改的是 joinwatch 的規則與節點狀態圖的 S-joinwatch，要寫進擁有權／契約表（判定原因字串是 joinwatch 的輸入），並補測試。
- (b) 維持不自動重開：把 S4 改畫成沒有自動出口的狀態（出口 = 人重開機），寫明擁有者看到什麼，並把 S11 的重試預算拉長到合理的秒數（上限受 `converge.DefaultTimeout` 60 秒約束，`converge/converge.go:48`；S11 會擋住 rcS）。
- 不論哪個，§5 要補 S-chip 這一列，並說明設計與「恢復後回到原狀態」的差別（這次開機不重判是 SL-2 §6.1 的既定規則）。

**負向對照（真機，bench 就能定案，不需要再審一輪）**：晶片節點的卡插到沒有晶片的 02、放著超過 `t_reboot`（或測試時調小），看 `join.log` 是 `NOREBOOT` 還是 `AUTOREBOOT`。今天的 main 會是 `NOREBOOT`——這就是對照組。

---

## 2. MAJOR

### MAJOR-1（design）未認領（factory-pending）的 R 上，S11 不比對身分：「卡換到另一台」在 F1 沒有被畫出來

**情境**：新卡在晶片節點 A 開過一次機（helper 寫了 `node_id` = A，尚未認領），之後卡被插到晶片節點 B——備品互換、在一台上先燒好測過再裝到另一台、bench 上很常見。或同一張卡回到 A 但晶片不回應。

**證據**：`rstore/rstore.go:149-154`——`factory` 的 HEAD 直接回 `FactoryPending`，不呼叫 `checkIdentity`；只有 `gen` 才比對（`:160-165`）。設計 §3.2 自己也寫了「新卡的 S11 不碰晶片」。所以：
- 判定是 `factory-pending` → 第二段判成 `f1`，**不是** `f5 identity`；燈號與閘門是「未認領」，不是 F5。
- helper 依 §3.3 第 6 列「id 不同 → 錯誤，不服務」，括號裡的「S11 已判 `f5 identity`」在這裡不成立。
- 結果是一個設計沒有列的狀態：`node_id` ≠ 晶片｜`f1`｜helper 不服務。擁有者看到的是一台「未認領、但 App 掃不到、也認領不了」的節點，沒有 F5 的提示；出口只有把卡放回去或重燒（`EnsureIdentity` 不覆寫，`rstore/identity.go:20-21`）。
- 同樣地，「有 `node_id`、未認領、晶片讀不到」不會到 S4（S11 沒讀晶片），而是 S89 重試 6 次後停住、判定 `f1`——S5 的表格寫的是 `valid`。

受影響的文字：§4「開機中離開的條件互斥且涵蓋全部」不成立；轉移表「[有 `node_id`] 且 [晶片的 id 不同] → S3」與「→ S4」只在已認領時成立；§3.6 第一列（晶片映像裝到**未認領**的檔案節點：判定是 `f1` 不是 `f5`，退回靠的是 `provd-stable` 沒寫，不是 A2）；§14 負向測試 2（「把 `node_id` 改掉後開機 → `f5 identity`」在未認領的 R 上會 FAIL）；節點狀態圖 T18 / T19 寫的是「任何 → F5（身分不符）」（v3 `:113-114`），F1 出發時今天做不到。

**修法**（擇一，寫進狀態表、SVG、§5、§10、追溯表）：
- 照實加兩個狀態（未認領 × 不符、未認領 × 讀不到），寫明判定、擁有者看到什麼、出口；測試 2 註明要在已認領的 R 上做，另加一個未認領的版本。
- 或：helper 在這個情況用既有的 `converge.SetVerdict` 把 `f1` 改嚴成 `f5 identity`（`converge/converge.go:541` 已允許 `f1 → f5`，第二段判定就是這樣用的，`s89.go:39-52`），讓它和已認領時的 S3 同一個樣子。這不是新機制，但多一個呼叫點，要進擁有權表（判定的第二個改嚴者）。
- 「未認領時直接改寫 `node_id`」我不建議：違反一次寫入，而且沒有實際需要（重燒卡就好）。

**負向對照**：Go（假晶片 + factory HEAD + 不符的 `node_id`）斷言判定與 helper 行為；真機用「改 R 的 `node_id`」在未認領的卡上做一次。

### MAJOR-2（design）`se-burn cert` 的前提掛在已經拿掉的身分快取上；`se-burn` 與服務中的 helper 可以同時存在

**情境**：bench 上換開發根或重簽憑證（晶片設定 §5.3）；或 S3 的晶片補寫憑證時 helper 已經在跑。

**證據**：
- 基準把槽 8 的寫入條件定成「覆蓋層與 p5 都還沒有身分快取」：`255-608b-config.md:127, 132, 157, 171`、`255-608b-impl.md:104`（另外兩個拒絕條件：常駐程式在跑＝拿不到晶片鎖、試用開機）。v1 把快取拿掉、把終生持鎖拿掉，卻在開頭宣告晶片設定 §5.2 與 v5 的 P8「沒有改」。比對表自己把這一列標成未決：`sa423/reconcile-impl-v5.md:162`（2.5b「which place is meant」）。
- v1 §3.5 給的新條件只有三個：拿得到 `helper.flock`（不阻塞）、判定是新卡、不是試用槽，外加「S4 的晶片無事可做」。`helper.flock` 只在 `ensureIdentity` 與每次提交期間被持有（`identity.go:40-44`、`sl3.go:176-189`），所以 helper 在 F1 **服務中**時 `se-burn` 拿得到。「新卡」（factory-pending）包含已寫 `node_id`、正在服務的 F1。
- helper 的憑證是啟動時讀進記憶體的（§3.1、§7 最後一列）。若 `se-burn cert` 在這時改了槽 8，helper 送出去的 `node_cert` 用的是舊憑證，直到重啟；v5 用「快取 ≠ 槽 8 → 凍結」偵測這件事，v1 沒有對應的說明（app 釘住整張憑證是唯一剩下的檢查）。
- 「S4 無事可做」與晶片設定 §5.3 的換憑證流程（重燒卡後對 S4 的晶片 `se-burn cert`）互相矛盾：v1 的 helper 在重燒卡後第一次開機就自動寫 `node_id` 並開始服務，§5.3 寫的「停 helper → 重燒卡 → `se-burn cert` → 開機寫出快取」的順序不再有意義。

**修法**：在 v1 明寫 `se-burn`（尤其 `se-burn cert`）的前提，取代「沒有身分快取」：例如「R 沒有任何世代（未認領）且 helper 沒有在服務；寫完一律重開機」，並說明對 S4 晶片重寫槽 8 准不准；§6 擁有權表補「helper 記憶體裡的憑證副本何時失效」；§15 或開頭把晶片設定 §5.2 / §5.3 列為「受這次改動影響、要同步改版」，不要寫成沒有改。

**負向對照**：Go（假晶片）：helper 服務中執行 `se-burn cert` → 被拒；已認領的 R → 被拒；對照組是未認領、helper 未服務時成功。

### MAJOR-3（implementation detail，但沒有可行的測試就不能延後）`se-fail` 接縫到不了 S11

**情境**：§3.7 的每日驗證列「`se-fail`（白箱映像）讓 S11 與 S89 各讀不到一次」，是 S11 重試（3 次）在真機上唯一的負向對照。

**證據**：
- killpoint 檔在 tmpfs：`seam/seam_provtest.go`（`Dir = "/tmp/run/batman-prov-test"`），而且只有常駐程式在啟動時讀一次（`main.go:303` `seam.Arm`）。S11 的 `--stage1` 子程序是另一個行程（`cmd/batman-provhelper/converge.go:273-278` → `converge.Stage1Child`），不呼叫 `seam.Arm`。
- 要測 S11 就要重開機，重開機後 tmpfs 是空的；`se608.FailSequences` 的計數器又是行程內的變數（`se608/fail_provtest.go:10-13`），常駐程式設了也傳不到子程序。
- S89 那一半可行（`seam.Arm` 在 `ensureIdentity` 之前，`main.go:303-306`）。

**後果**：「S11 失敗一次後成功 → 仍判 `valid`」與「3 次都失敗 → `identity-lost`」在真機上沒有注入路徑；剩下的只有 Go 假晶片，和換卡到 02（只涵蓋 3 次全失敗，而且 02 上是 `/dev/i2c-1` 不存在，不是晶片不回應）。

**修法**：寫明 S11 的注入怎麼做（白箱映像才有、重開機後還在、S11 讀得到的位置；它是 S11 以 root 讀的新輸入，要進 §14 的攻擊面並說明只在 `prov_test` × `prov_se` 建置存在），或明講 S11 的重試只有 Go 層的測試、真機不測，並在追溯表標成「部分」。現在的文字讓人以為每日驗證會涵蓋它。

---

## 3. MINOR

1. **（implementation detail：證據錯）§3.5 的理由不成立。** 「helper 的 S89 之後還會叫出 `--stage1` 子程序（`s89.go:79`）」——`nodeS89Env` 確實填了 `Stage1`（`s89.go:77-83`），但這個 Env 只給 `converge.SetVerdict` 用（`s89.go:102`），`SetVerdict` 不呼叫 `e.Stage1`（`converge/converge.go:533-558`）。`e.Stage1` 唯一的呼叫點是 `readInto`（`:246`）← `Boot` ← `--converge`（`cmd/…/converge.go:244`），也就是只有 S11。「每次使用才拿鎖」的決定仍然可以成立（helper 重啟、`se-burn`、helper 內多條連線），但理由與 §4「這一輪找到並改掉的」第 3 點要改；「兩個程序搶鎖」的 Go 測試要對到真的會發生的組合（helper 連線之間、`se-burn` 對 helper），對照組 = 今天的 `LOCK_NB` 讓第二個立刻 `ErrBusy`。順帶：重試的等待若留在 `ensureIdentity` 裡，會在 `helper.flock`（阻塞鎖，`sl3.go:176-189`）之下睡 60 秒；等待要放在鎖外。
2. **（design：擁有權）`node_id` 在 main 上還有第二個寫入點。** 認領的提交帶 `Identity: n.KS.DeviceID()`（`node/sl3.go:163`），`rwrite/rwrite.go:242-246` 在提交前呼叫 `rstore.EnsureIdentity`。同一個行程、同一把 `helper.flock`、只在不存在時寫，值也相同（晶片的 id），所以無害；但 §6 寫「唯一的寫者是 `ensureIdentity`」、§8 的 `claim.verify` 列寫「不寫」都不完整，追溯表會漏一列。
3. **（design）不要在這份設計裡替 ⑦ 決定「恢復出廠清掉 `node_id`」。** 同一顆晶片算出同一個 id，清掉沒有得到任何東西，卻多一個寫者、破壞一次寫入（`rstore/identity.go:10-11`；`rstore/commit.go:168` 寫明提交從不動 `identity/`），還多一個視窗：`reset-progress` 還在而 `node_id` 已清 → §3.3 第 4 列「不是新卡 → 不服務」。建議寫成「⑦ 不動 `node_id`，除非 ⑦ 的設計提出需要」，並把 §4 轉移表最後一列、§6、§9 對齊。
4. **（design：擁有權文字）§6「匯流排同一時間只有持鎖的那個程序」不對。** `batpower` 用同一條 bus 1（`etc/init.d/batpower:19-21`，INA226 @0x40）而且不 `flock`；基準 `255-608b-impl.md:67, 118` 寫的是「鎖只擋會 `flock` 的程式；`batpower` 在程式裡拒絕 0x60」。照基準的說法改，並把 A6 的 E0b 確認列為這一列的證據（對應 B15 / R102）。
5. **（design）§5 節點狀態圖對照缺旁支狀態，而且引用的版本不是固定輸入。** 缺 S-chip（見 BLOCKER-1）、S-joinwatch、S-p6（新卡 + p6 壞 → `f5 p6-broken` 時 helper 還寫不寫 `node_id`？照 §3.3 會寫，因為那時 S11 的判定還是 `factory-pending`；寫明即可）、S-bypass（`batman_bypass=1`：判定 `f5 bypass`，helper 讀不讀晶片）。設計引用 `lifecycle-states-v4.5.md`，brief 的固定輸入是 v3；兩版對 `identity-lost` 的出路不同（v3 `:69`「不換槽」，v4.5 `:119`「tryboot 一次」），設計 §3.2 採的是不換槽，請註明依據。
6. **（design：擁有者能做什麼）helper 不服務的狀態下不能 OTA。** `select {}`（`main.go:309-313`）在 `listenRoot`（`:371`）之前，`--ota-gate` 連不上，`batman-slot` 會拒絕（fail closed）。S1、S5、MAJOR-1 的新狀態都是如此；「沒有自動出口的狀態」表的「擁有者看到」欄應寫出來（S5 的出口「重開機」仍成立）。
7. **（implementation detail）S11 的時間預算與 `internal` 的交界。** 一次嘗試的最壞時間（等鎖 2 秒 + 喚醒 + 輪詢逾時；SDA 被拉住時每筆交易要等介面卡逾時）× 3 必須明顯小於 60 秒，否則父行程殺掉子程序，原因變成 `f5 internal`（`converge/converge.go:245-259`），而且會再整個重跑最多 3 次（`:184-199`，最壞約 3 分鐘卡在 S11）——出口路徑也不同（`internal` 會被 joinwatch 重開）。A4 的餘裕只有重試的 0.6 秒。測試：Go 用會卡住的假匯流排斷言原因仍是 `identity-lost`；真機在 47ee 冷開機 10 次看 `converge.log`。
8. **（design：安全，殘餘風險）§3.6 第三列對 R101 的缺口要寫成殘餘風險並連到下限。** #255 之前的映像不認得 R；若它在晶片節點的試用槽上自己產生軟體身分並通過舊的提交條件，就違反 R101「絕不產生軟體身分」。我沒有讀 v1.6 的程式（未驗證），設計也標了 ⚠️。目前靠的是「bench 不做這個更新」。請在 §15 寫明：擋住它的既有機制是版本下限（SL-7），下限在第一次對外發行前提高（#256），在那之前是已知風險。
9. **（implementation detail）`qr` 模式。** `main.go:283-297` 讀覆蓋層的 `claim.secret`；基準 `255-608b-impl.md:106` 說晶片映像回「不支援」，比對表 `:163` 標了「前提變了」。v1 §3.3 只提到常駐程式的 `keystore.Load`；把 `qr` 列進 `prov_se` 要分開的地方，並加一個 Go 測試（晶片映像的 `qr` → 不支援、不讀任何檔案）。
10. **（implementation detail）負向對照要在寫產品程式前先在 main 上錄一次。** §14 的測試 2、3 本身就是好的對照（今天的 `fileNodeID` 拿 R 自己比自己，`cmd/…/converge.go:253-260`，改 `node_id` 仍判 `valid`）；請在追溯表每一列寫明「沒有這次改動時的結果」，§14 最後一句的「對照組：相符時成功」是正向對照，不是這個。
11. **（design：prior art 的範圍）** 802.1AR、TCG、CryptoAuthLib 涵蓋了「金鑰留在晶片、卡上不存副本」。沒有涵蓋的是這次改動最容易出事的那一半：安全元件開機時不回應該等多久、之後怎麼恢復。修 BLOCKER-1 時補一兩個來源（例如主流 Linux 開機流程對 TPM 裝置晚出現的處理方式），再決定 (a) 或 (b)。沒有遇到專利問題；設計沒有任何一段貼近特定專利方法。

---

## 4. STRIDE（每個邊界／流程）

設計碰到的：B6、B7、B8、B9、B15；流程 F11；新資料流「晶片 → `liveID` → S11 判定」。DFD 沒有新的程序或檔案（成立）。

| 邊界／流程 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B7 root ↔ SE（S11 讀公鑰） | 假晶片回原公鑰 → 判定通過，但做不出槽 0 簽章（R1）；mesh 金鑰本來就明文在 R（B8，既有）。成立 | CRC 擋不了刻意竄改；結果同左。成立 | 判定寫在 `converge.log` / kmsg。可 | 只有公鑰。成立 | **晶片一次不回應 → 上鎖且沒有自動出口（BLOCKER-1）**；T-SE14 點名的結果 | 無（讀取者是 root） |
| B7（常駐 helper 簽章／ECDH／比對） | 基準，未改 | 基準 | — | ECDH 結果只在 helper 內。基準 | 暫時失敗、不閂鎖。成立；試用中刪 `provd-stable` 的路徑未實作，未驗證 | 驅動政策擋 Write / Lock。基準 |
| B7（`se-burn`） | — | **服務中改槽 8，helper 記憶體的憑證過期（MAJOR-2）** | — | 秘密經 stdin。基準 | 與 helper 搶鎖 → 2 秒逾時 → 暫時失敗。可 | 前提拿掉 `/etc/batman-dev-open` 與「常駐在跑就拒絕」後，新前提不完整（MAJOR-2） |
| B8 卡 ↔ 持卡人（`node_id`） | 改成別顆晶片的 id 再插過去：沒有得到新東西。成立 | 已認領：`f5 identity`。**未認領：判定不變、helper 不服務，沒有 F5 提示（MAJOR-1）** | — | 公開值；卡上不再有身分秘密（比檔案節點好） | 刪或改 `node_id` → 上鎖／不服務；持卡人本來就能做 | 無 |
| B6 provd ↔ helper | 不變 | — | — | 不變 | 每條連線一次 `id/prove`。基準 | provd 開不了 `/dev/i2c-1`；有負向測試 |
| B15 本機其他程式 ↔ SE 裝置 | uid 471 / 容器開不了裝置。有負向測試 | — | — | — | `batpower` 共用 bus 1、不 `flock`（MINOR-4）；E0b 待確認不碰 0x60 | — |
| B9 工廠／維修 | 不變（bench） | `se-burn cert` 規則（MAJOR-2） | — | — | — | — |
| F11 恢復出廠／轉售 | 同一顆晶片同一個 id；機身 QR 仍有效 → 看過 QR 的前任持有者可在重置或重燒後再認領（T-SE5，既有、bench 接受） | — | — | 卡上沒有身分秘密 | — | 同 S 欄 |
| 新流程：晶片 → `liveID` → 判定 | 同 B7 第一列 | 同上 | — | — | 子程序超過 60 秒 → 原因變 `internal`（MINOR-7） | — |

## 5. R-n 覆蓋

| R-n | 設計的效果 | 說明 |
|---|---|---|
| R101（SE 不在／不回應／暫時失敗／空白／不是原來那顆） | **部分**：五種情況都有決定的行為，也不產生軟體身分；但「暫時失敗」的恢復出口寫錯（BLOCKER-1）、「卡換到另一台」在未認領時沒有說明（MAJOR-1）、S11 的真機注入不可行（MAJOR-3）、舊映像降版未驗證（MINOR-8） | R101 的 NT 五項：拔晶片（開機後）→ §3.4 / S5；開機時拉住匯流排 → S4；換 HAT、換卡 → S3；空白晶片 → S1 或 `identity-lost`。都要在追溯表各有一列 |
| R102（只有 root 的授權元件能用 SE；別人不能佔住匯流排） | 維持（非 root）；root 之間沒有保護（既有，B7） | `batpower` 的敘述要改（MINOR-4） |
| R100（授權資料缺少／過期時拒絕；例外要列出） | 維持 | 例外兩個都列了：S5（判定後晶片才失敗，mesh 留著）、R 讀不到時由晶片服務但拒絕狀態變更（`node/node.go:246-253`） |
| R1、R2、R3、R5、R14、R84 | 不變 | 由基準的協定與晶片設定負責，這份設計沒有動 |
| R66 / R67（重置後前任持有者不能再進來；買家可驗證） | 不變，仍未滿足（bench 接受） | 認領秘密在晶片裡不會變；§12 已寫。若照 MINOR-3 不清 `node_id`，沒有變差 |
| I-4（試用槽不寫 R） | 維持 | §3.3 第 3 列；有負向測試 7 |
| §10 殘餘風險 | 讓「一顆晶片不回應 → 一台節點離線」變得比檔案節點容易發生（設計已承認）；其餘沒有變差 | 取決於 BLOCKER-1 的決定 |

---

## 6. 逐個行為者

- **遠端攻擊者**：沒有新的網路輸入；到得了的只有經 provd 的簽章／ECDH／比對請求。晶片錯誤不計入認領失敗次數——晶片錯誤時沒有比對結果，不洩漏任何東西；可接受。
- **本機無特權程式／容器**：`/dev/i2c-1` 0600 root（設計的量測，我未在節點上驗證）；有負向測試。
- **被攻破的 provd**：與基準相同（可要求簽章，拿不到金鑰、開不了裝置）。
- **被移除的成員／管理員**：這份設計不涉及。
- **實體取得（卡）**：卡上只剩 `node_id`；複製卡插到別的晶片節點 → S3。複製卡插到**檔案映像**的機器上會判 `valid`（檔案映像拿 R 自己比自己）並用 R 裡的明文 mesh 金鑰上線——這是 B8 既有的結果，不是這份設計造成的，但 §13 的 B8 列可以補一句。
- **供應鏈**：bench 晶片、開發根；不變。
- **我們自己的錯誤**：後端不符的 OTA 兩個方向都會退回（對過 A2、A3）；未認領檔案節點那一格的理由要改（MAJOR-1）；`se-burn` 在不該跑的時候跑（MAJOR-2）。

---

## 7. v2 要帶的東西

1. BLOCKER-1 的擁有者決定（joinwatch 納入 `identity-lost`，或 S4 照實畫成死路並調整 S11 重試），連同 S-chip 的對照。
2. 狀態表與 SVG 補上未認領 × 不符／讀不到（MAJOR-1），修正「互斥且涵蓋全部」那一段。
3. `se-burn` / `se-burn cert` 的前提與晶片設定 §5.2、§5.3 的同步（MAJOR-2）。
4. S11 的故障注入做法，或明寫只在 Go 層測（MAJOR-3）。
5. MINOR 1–11 逐項進設計或進實作 PR 的檢查表（各自的測試已寫在該項）。

可以用 bench 定案、不必等下一輪審查的：BLOCKER-1 的對照組（02 + 晶片節點的卡，看 `join.log`）、MINOR-7 的冷開機 10 次、A6 的 E0b。
