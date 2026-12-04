# 審查 B（安全）— chip-backend-design-v1.md

日期：2026-12-04。審查者：獨立審查 B（重點：安全）。唯讀審查，沒有碰任何節點、沒有改任何 repo。
對象：`v20/state-layout/chip-backend-design-v1.md`（整份）。基準 `255-608b-impl.md` v5、`255-608b-config.md` v7 沒有重審，只查新文字依賴它們的地方。
原始碼對到 WSL `~/Batman`（HEAD `9911c0cb`）。路徑以 `feed/batman-prov/src/` 為根，另標者除外。

**結論：APPROVE-WITH-CHANGES。** BLOCKER 0、MAJOR 3（都是 design）、MINOR 9。
結構本身（卡上不放身分快取、只留 `node_id`、用 main 既有的 `checkIdentity`）是對的，prior art 一節也成立（802.1AR / TCG 的「引用、不複製」），沒有發現專利問題。三個 MAJOR 都不需要新機制，改的是狀態表、一個不成立的出口、和一條沒有證據的安全宣稱。

標記：✅ 我自己對過原始碼；⚠️ 我沒有驗證（需要節點或沒有讀到）。

---

## 0. 先看實際使用，再看作者的清單

我照「一台晶片節點從上電到報廢會遇到什麼」走了一遍，對照節點狀態圖（brief 指定 `lifecycle-states-v3.md`；設計引用的是 v4.5，兩份我都看了）。設計的 §4 狀態表宣稱「開機中離開的條件互斥且涵蓋全部」，實際上有三個到得了的組合不在表裡（MAJOR-2），而表裡最主要的一個自動出口在原始碼裡不存在（MAJOR-1）。

---

## 1. 發現

### MAJOR-1（design）S4 `f5 identity-lost` 沒有自動出口；設計寫的「joinwatch 有上限的自動重開」在原始碼裡不成立，而且和節點狀態圖的 S-chip、S-joinwatch 相反

**情境**：無人看守的晶片節點冷開機。S11 讀晶片的預算是 3 次、每次間隔 300 ms（§3.2），也就是大約 1 秒（加鎖等待最多約 7 秒）。這一秒內晶片沒回應（接觸不良、`/dev/i2c-1` 節點還沒建好、匯流排被別的裝置拉住）→ `f5 identity-lost` → 上鎖、mesh 不起、dropbear 不開（量產 rom）。設計說接下來由 joinwatch 有上限地自動重開（§4 轉移表「S4 → 開機中」、迴圈表第一列、狀態圖 SVG 的箭頭）。

**證據**：
- ✅ `feed/batman-provision/files/usr/bin/joinwatch:148-160` `reboot_helps()`：只有 `"f5 internal"`、沒有 settled verdict、以及 `valid` 但無線沒驗過這三種回 0；其他任何 f5 走到 `verdict_locked && return 1`（`:142-147`），結果是 `NOREBOOT | a reboot cannot fix`（`:228-229`）。`f5 identity-lost` **不會**觸發自動重開。
- ✅ `cmd/batman-provhelper/s89.go:3-5` 的註解說的是「A failed converge」（= `f5 internal`，`converge/converge.go:256-259`），不是 `identity-lost`。設計 A8 自己標了 ⚠️「沒有重讀 joinwatch」；讀了就是不成立。
- ✅ 節點狀態圖（固定輸入）寫的也相反：`lifecycle-states-v3.md` §4「S-joinwatch：F1 / F5 時不觸發自動重開」；§3「晶片沒回應 → S-chip：重試；恢復後回到原狀態」、§4「S-chip：凍結、不寫、重試」（v4.5:121、141、145 相同，並註明 S-chip 由「#255 PR 2」實作，也就是這份設計）。設計 §5 說「晶片後端不加節點狀態」，但沒有提 S-chip，實際上是把「重試、恢復後回到原狀態」改成「這次開機不再重判、也不重開」。
- ✅ 威脅模型 `255-threat-model.md:382-389` T-SE14 明列三個危險結果，第三個就是「a healthy network is taken down because one chip did not answer once」。現在的設計在 S11 正好是這個結果，而且要人到場斷電才回得來。
- ✅ `converge.SetVerdict`（`converge/converge.go:533-545`）也不允許執行期把判定改寬，所以這次開機內沒有別的路。

**影響**：可用性（D）。一次約 1 秒的晶片暫時失敗 = 節點離線到有人去斷電重開。試用槽上同一件事會讓一個好的 OTA 退回（v5 §2.4 的原則是「一次短暫的錯誤不會讓好的 OTA 回退」）。

**改法**（都用既有機制，擇一由作者定、寫進狀態表與節點狀態圖）：
1. 把 S11 的讀晶片預算放大到和失敗的代價相稱（stage 1 子程序本來就有 60 秒的時限，`converge/converge.go:48`；S89 給了 60 秒，S11 只給 1 秒，代價卻是 S11 大得多）；並且
2. 明確決定 S4 的出口，二選一：(a) 把 `f5 identity-lost` 加進 `joinwatch` `reboot_helps` 的可重開清單（一行；上限沿用 `reboot_gap_boots` / `unjoined_boots_max`），同步改 S-joinwatch 的文字；或 (b) 照實寫「S4 沒有自動出口，等人」，從迴圈表拿掉第一列，並在 §5、§14 寫明擁有者看到什麼。
3. 不論選哪個，節點狀態圖的 S-chip 一列要跟著改（設計改了它的語意，就要先改那份圖，這是 owner 的規則）。

**負向對照**：白箱映像 `se-fail` 讓 S11 連續失敗 N 次 → 記錄 (i) 判定、(ii) `join.log` 的 AUTOREBOOT / NOREBOOT 行、(iii) 下一次開機回到 `valid`。同一個測試在今天的 joinwatch 上會顯示 NOREBOOT，這就是對照組。冷開機 `/dev/i2c-1` 的時序（A4 只量了一台一次）用同一個節點冷開機 20 次的 `converge.log` 來定預算。

---

### MAJOR-2（design）狀態表不完整：三個到得了的組合不在 §3.3 / §4，其中兩個讓 §7、§14 的宣稱和測試預期變成錯的

設計 §4 說「互斥且涵蓋全部」。對原始碼走一遍，缺這三個：

**(a) R 是未認領（`factory` HEAD）但已有 `node_id`，而且和晶片不同。**
- 怎麼發生：兩台晶片節點（47ee 與之後第 2、3 顆）在認領前互換卡；或 §3.7 真機測試用「改 R 的 `node_id` 代替第 3 顆晶片」而那張卡還沒認領。
- ✅ `rstore/rstore.go:96-98, 149-154`：`factory` 分支直接回 `FactoryPending`，**不呼叫** `checkIdentity`／`liveID`；只有 `gen` 分支會比對（`:163`）。所以 S11 的判定是 `factory-pending` → 第二段改成 `f1`，**不是** `f5 identity`。
- 設計寫錯的地方：§3.3 第 6 列「（S11 已判 `f5 identity`）」；§4 S3「判定 `f5 identity`、上鎖、燈號 F5」；§7 契約「`node_id` 缺 → `f5 identity`」（新卡缺 `node_id` 是正常狀態，判定是 `f1`）；§14 負向測試 2「改 `node_id` 後開機 → `f5 identity`」沒有限定「已認領」。
- 實際行為（照 §3.3 第 6 列的 helper 規則）：判定 `f1`、openmanetd 會起（`gate.sh` `om:f1`）、helper 不服務、不能認領、沒有任何 F5 的顯示。出口只有把卡放回或重燒。這是關閉的（好），但它是一個沒有畫出來、擁有者看起來像「一台不廣播的新機」的狀態。

**(b) 已認領、`node_id` = 晶片、晶片讀得到，但不是「已燒錄（S4）」——槽 8 的憑證壞了或被覆寫。**
- ✅ `255-608b-config.md:131`：bench 上槽 8 不個別鎖定，「有 root 的人能覆寫槽 8」；設計 A10 也確認鎖定後整塊寫入可行。匯流排上接線的人同樣寫得到（B7）。
- S11 只讀槽 1 公鑰 → `valid`、mesh 起；S89 依 §3.3 第 7 列「未燒錄 → 不服務」。這是一個**永久的** S5（不是 6 次重試後的 S5），重開也不會好。
- 而且沒有修復的路：§3.5 規定 `se-burn` 只在新卡動作，已認領的卡上它拒絕；恢復出廠要經 helper，helper 不服務。唯一出口是重燒卡後再 `se-burn cert`、重新認領。v5 的對應狀態是 `identity-mismatch`（凍結、上鎖）；v1 變成「mesh 在、管不到」。
- 這個狀態也是拿掉快取之後唯一變「比較開」的地方（見 §3 的問題三）。

**(c) R 是檔案節點的（有 `/v2/identity/file/`）而且未認領。**
- §3.3 第 1 列括號說「S11 也會判 `f5 identity`」；同 (a)，未認領時 S11 不比對，判定是 `f1`。helper 拒絕服務是對的，只是括號裡的理由與 §4「S3（R 是檔案節點的）」的判定欄不成立。47ee 從檔案節點轉成晶片節點時走的就是這條（要重燒卡，設計沒有寫這一步）。

**改法**：不加機制。把 §3.3、§4 的表按「R 的種類（新卡無 `node_id`／未認領有 `node_id`／已認領）× 晶片（相符且 S4／相符但非 S4／不符／讀不到）」重排一次，每格寫判定、helper、擁有者看到什麼、出口；改正 §7 的「缺 → `f5 identity`」與 §14 測試 2 的前提；(b) 要決定是照實列為「沒有自動出口、重燒卡」還是讓 `se-burn cert` 在這一格可用（那是 §3.5 閘門的一個條件，不是新機制）。追溯表從這張表出，所以現在缺的格子就是之後缺的測試。

**負向對照**：Go（假晶片）每格一個測試；真機至少做 (a)：未認領的卡改 `node_id` → 判定 `f1`、`helper.sock` 不存在、`claim.verify` 送不進去、R 逐位元組不變；對照組是同一張卡不改時可以認領。

---

### MAJOR-3（design，安全）R101「不得產生或退回軟體身分」在降版路徑上沒有證據；§3.6 的粗體標題與 §14 的「都退回」對第三列不成立

**情境**：晶片節點（已認領）被推了一個 #255 之前的映像（操作員選錯檔，或 App 推錯）。

**證據**：
- 設計 §3.6 第三列自己寫：「⚠️ 讀不懂 R 的舊映像行為沒有在晶片節點上試過；bench 上不做這個更新」；§10「降版」列「第三列不做」；§15 再列一次。但 §3.6 的標題是「**後端不符的更新都會退回**」，§14 寫「把晶片映像裝到檔案節點、反過來裝 → 都退回」。
- ✅ 版本下限擋不住：`feed/batman-provision/files/usr/sbin/batman-slot:1020-1025` `floor_gate_target` 只要求目標 ≥ 這個映像的下限；設計自己寫下限還是 1.5.0。
- ✅ 判定閘門也擋不住舊映像：`batman-autocommit:528-540` `sl2_health` 第一行「沒有 batconverge 的映像 return 0」——舊映像沒有 S11 判定，這一關對它不存在。它的 helper 會不會自己產生一個檔案身分、開 socket、寫 `provd-stable` 而被提交，沒有人驗過（v5 當時的說法是「→ `identity-lost`」，那是 v5 的快取版面之下的推論，卡上的版面已經換了）。⚠️ 我也沒有驗，這要節點。
- `255-threat-model.md:1201` R101 的 NT 要求每一種情況都「ends in the documented state, with no new identity file and no accepted change」。owner 的規則要求生命週期表裡「降版到沒有這項改動的版本」有行為與測試。

**為什麼是 MAJOR 而不是 MINOR**：最壞的結果是一台有晶片的節點被提交在一個帶軟體身分的映像上，這正是 P2（建置決定後端）要排除的結果；而擋住它只需要一個既有的值。

**改法**（既有機制，不是新機制）：晶片映像的 rom 版本下限（`release-min-version`，SL-7）設成第一個 #255 晶片映像的版本。這樣第三列在安裝時就被 `floor_gate_target` 拒絕，不必猜舊映像的行為。把第三列改成「閘門拒絕」，並加負向測試：對晶片節點推一個低於下限的映像 → 拒絕、槽沒有被標成預設；對照組：同版映像可以推。若作者不想動下限，就要把這一列實測一次（一張可以重燒的卡），不能留 ⚠️ 凍結——沒有測試的安全項不能延後。

附帶（同一節第二列）：檔案映像裝到晶片節點時，唯一擋住提交的是 `provd-stable`（判定是 `valid`）。✅ `batman-autocommit` 的那一段在 provd 被停用時只 WARN 不擋（「a disabled provd is not required」）。設計應寫明這個前提（provd 啟用），或在真機測試裡註明。

---

### MINOR-1（design，失效模式）S5：判定 `valid` 但 helper 不服務——可以接受，但 §14「全部是關閉」要改寫，而且「和檔案節點今天相同」只對位置成立

- 我的判斷：S5 不洩漏、不接受任何東西（✅ `main.go:309-313` `select {}` 在 `listenRoot`（`:371`）與 `srv.Listen`（`:377`）之前，所以 `helper.sock` 與 root 通道都不存在；OTA 閘門因此也是關的）。它是「偏向可用」而不是安全洞。
- 但設計沒有寫擁有者**失去**什麼：無線電靜默（`silence.enter`）、維護模式、移除、換金鑰、恢復出廠、OTA 全部送不進去，而 mesh 還在發射。§9「無線電靜默 × 晶片：不相干」在 S5 不成立——靜默的指令要經 helper。
- 「和檔案節點今天身分載入失敗相同」：位置相同，機率不同。檔案節點在 S11 `valid` 之後載入失敗幾乎不會發生；晶片節點每次 helper 啟動（含 procd 重啟）都有一次機會。
- ✅ `wireR`（`main.go:320`）也在 `select {}` 之後：S5 時上一次變更的 S89 回報（`sl3Report`）、carried commit、`prov-state` 都不會跑。設計沒有列。
- 改法：不必加自動重開。把 S89 的「6 次後永遠停住」改成沿用 S89 既有的 60 秒節奏繼續試（`s89.go` 的 `s89Wait`），晶片回來就載入並服務——這是一個有出口的等待狀態，不是迴圈；或維持現狀但在 §4、§5、§14 照實寫出上面失去的項目。負向測試：S5 時 uid 471 連 `helper.sock` → ENOENT／ECONNREFUSED，沒有任何簽章產生；對照組 S2。

### MINOR-2（design，介面）基準 `255-608b-config.md` v7 還在用「身分快取」當 `se-burn cert` 的閘門，設計說那份「沒有改」

- ✅ `255-608b-config.md:127`（「覆蓋層與 p5 都還沒有身分快取」）、`:157`（擁有權表「只在沒有身分快取時」）、`:171`（契約「已有身分快取 → 不寫」）；`255-608b-impl.md` §2.5 同文。v1 拿掉快取後這個條件永遠成立，閘門變成空的；v1 §3.5 實際上用「新卡、非試用、`helper.flock`、晶片狀態 S4 無事可做」取代了它。
- 這是對凍結基準的更動，要在設計開頭的「改了哪些」列出這三處，並寫出新閘門的完整條件：R 有 `node_id` 或有 `/v2/identity/file/` 時要不要拒絕（否則在一張帶別人 `node_id` 的未認領卡上燒完一顆晶片，結果直接落進 MAJOR-2 (a)）；`factory-pending` 且 reset 進行中算不算新卡。
- §3.5 改了閘門卻沒有列它的負向測試：已認領的 R、試用槽、`helper.flock` 被持有、序號不符，各一個拒絕測試（Go，假晶片）。

### MINOR-3（design，安全）「R 的 `node_id` = 晶片的 id」是防呆，不是防複製；§7、§14 的措辭會讓人誤以為它是安全綁定

- 兩邊誰寫得到：`node_id` —— root，以及任何拿到卡的人（B8，明文、無簽章，✅ `rstore/identity.go:14-38` 只是寫一個檔）；晶片的 id —— 只有燒錄。
- 攻擊：拿到已認領的卡 A，插到自己的晶片節點 B，把 `node_id` 改成 B 的 id → S11 `valid`、helper 服務、B 帶著 A 的擁有者紀錄與 mesh 金鑰上線。App 會因憑證釘選不符而不認 B，但 mesh 那一側進得去。
- 這**不是** v1 造成的退步：拿到卡的人本來就讀得到 R 裡的 mesh 金鑰（B8、`lifecycle-states-v3.md` §6「p5 明文」），v5 的快取同樣可以改。所以不是 MAJOR。
- 要改的是文字：§7「（關閉；因為猜一個 id 等於讓複製的卡通過）」與 §14 把「這張卡的 R 屬於這顆晶片」列為資產，都暗示它擋得住持卡者。請寫明：這個比對擋的是換錯卡、換 HAT、晶片沒回應（我們自己的錯誤與自然故障），對持卡者沒有作用，那一塊靠 R 的加密（#111）與撤銷（#95）。§13 B8 的 S 欄「沒有得到新的東西」也請補上「除了卡上本來就有的 mesh 金鑰」。

### MINOR-4（design，失效模式）§3.3「R 讀不到時，晶片讀得到就服務」跳過了第 1、4、6 列的檢查

- 檔案映像的同一個分支（✅ `identity.go:49-56`）讓覆蓋層副本服務，那份副本先前對過 R。晶片映像沒有副本，這個分支等於「沒看過 R 就服務」。
- 判定是 f5 時沒事（`dispatch` 全擋）。但 S11 掛得上、S89 掛不上（✅ `sl3.go` `p5Mount` 的註解記了 47ee 上真的出現過短暫 EBUSY）而判定是 `f1` 時，`claim.verify` 是放行的（✅ `node/node.go:246-253`）：在 MAJOR-2 (a) 或 (c) 的卡上，認領會提交（`rwrite/rwrite.go:242-246` 的 `EnsureIdentity` 對已存在的 `node_id` 是 no-op），下一次開機 `gen` 分支比對 → `f5 identity`，擁有者剛認領完節點就鎖死。
- 兩個故障要同時發生，所以是 MINOR。改法是刪減：這個分支在 `f1` / `factory-pending` 時不服務（或在 6 次重試裡一併重試掛載）；並把它列成 §3.3 的一列，才會進追溯表。

### MINOR-5（design，擁有權）`node_id` 的寫入點列少了，⑦ 的「清掉 `node_id`」和 §3.3 第 4 列會互卡

- ✅ 第三個呼叫點：認領提交 `node/sl3.go:163`（`Identity: n.KS.DeviceID()`）→ `rwrite/rwrite.go:242-246` → `rstore.EnsureIdentity`。它和 `ensureIdentity` 同一個程序、同在 `helper.flock` 下、只在缺少時寫，所以不是衝突，但 §6 的表要列。
- ⑦（恢復出廠）被列為 `node_id` 的第二個寫者，設計還沒寫。先提醒一個會卡住的組合：reset 進行中（`reset-progress` 在）而 `node_id` 已清 → §3.3 第 4 列「沒有 `node_id`、不是新卡 → 不服務」。如果 ⑦ 收尾需要 helper 的服務路徑，這就是死結。晶片節點重置後 id 不會變，最簡單的規則是 ⑦ 在晶片節點上**不動** `node_id`（少一個寫者、少一個視窗）。請在這份設計裡定下來或明確留給 ⑦ 並註明這個限制。

### MINOR-6（design，安全）`CheckMac` 改成 `(bool, error)` 的分類規則沒有寫，也沒有負向測試

- 「晶片錯誤不計入每小時失敗次數」是對的（v5 審查 M2）。但分類錯一格就是無限次猜認領秘密：晶片回 `status_01`（比對不符，✅ `255-608b-config.md:334` 實測）**必須**是 `false` 且計數；只有逾時、CRC、喚醒失敗、鎖逾時、其他狀態碼才是 error。
- 請把這條寫進 §7 的契約列，並加測試：假晶片回 `01` → 計數加一、第 11 次被擋；回逾時 → 不計數。兩個方向互為對照。

### MINOR-7（implementation detail）§3.5 的理由引用不成立，結論不受影響

- 設計說終生持鎖會讓「helper 的 S89 之後叫出的 `--stage1` 子程序」拿不到鎖（引 `s89.go:79`）。✅ `s89.go:80` 只是把 `ChildStage1` 放進 `Env`；執行期唯一用到這個 `Env` 的是 `converge.SetVerdict`（`converge/converge.go:533-558`），它不呼叫 `Stage1`。`Stage1` 只在 `converge.Boot`（`--converge`，S11）裡跑（`converge.go:246`）。
- 每次使用才拿鎖仍然是對的（`se-burn` 與常駐程式交接、helper 重啟、不必處理遺留的鎖）；請把理由改成成立的那幾個。順帶：stage 1 逾時或當掉會被 `readR` 重跑最多 3 次（`converge.go:184-199`），所以 S11 讀晶片的上限是 3 × 3 次，不是 3 次——有上限，寫對即可。
- 測試：Go 兩個程序搶鎖（設計已有）。

### MINOR-8（design，R101 的涵蓋）「開機後晶片死掉」的文件化狀態沒有寫完整

- R101 的 NT 第一項是「remove the chip after boot … no accepted change」。§3.4 只寫了碰晶片的三個呼叫回暫時失敗。不碰晶片的動詞（`owner.add`、`net.apply`、`settings.set`、`silence.*`，都是擁有者簽章、軟體驗）helper 仍然會接受；擋住它們的只有「誠實的 App 先要 `id/prove`，拿不到就不往下送」。
- 這不一定要改行為（擁有者簽的變更不是新的權威），但 R101 要求「decided, stated and tested」：請在 §14 的 R101 一段寫明這個決定與理由，並把「開機後 `se-fail` 持續 → `claim.verify` / `claim.replay` 回可重試錯誤、沒有任何認領被接受」列進測試。T-SE14 的 Res（「晶片死掉的節點在下一次換金鑰時掉出去」）可以直接引用。

### MINOR-9（implementation detail／紀錄）幾個小的不一致

1. 設計依據的節點狀態圖是 `lifecycle-states-v4.5.md`，審查 brief 指定的是 v3；兩份對 `identity-lost` 的出路寫法不同（v3：不換槽；v4.5:119：tryboot 一次）。設計選的是不換槽（與 `batman-autocommit:379-381` ✅ 一致），請在 §5 註明以哪一份為準，並把那份圖的 S-chip 列一起更新（見 MAJOR-1）。
2. §5 的節點狀態對照缺旁支狀態：S-chip、S-joinwatch（MAJOR-1）、S-bypass（✅ `converge.go:172-176` bypass 時 stage 1 不跑、不碰晶片；但 `ensureIdentity` 不看 bypass，新卡在 bypass 開機仍會寫 `node_id`——既有行為，與「S-bypass：不寫 R」的文字不合，照實記一行即可）、F3-li（`claim.replay` 走 CheckMac，適用 §3.4）。
3. 行號：`s89.go:79` → `:80`；`main.go:305-313` 實際是 `:306-313`；`node/node.go:230-232` 那一組不是 EBusy（EBusy 在 `:243-245`）。
4. §4 S1「節點不出現在 App」是 ⚠️ 推論（設計已標）；S1 時判定是 `f1`、openmanetd 會起，請一併寫進「擁有者看到」。
5. `/dev/i2c-1` 0600 的證據是 47ee 一台（設計已標）；負向測試 1 會守住，保留即可。A6（`batpower` 不碰 0x60）仍是 ⚠️，v5 §2.7 說的「程式裡拒絕 0x60」我沒有去找實作，PR 2 前要有 file:line。

---

## 2. 逐個行為者攻擊（摘要）

| 行為者 | 我試的 | 結果 |
|---|---|---|
| 遠端 | 經 provd 高頻打 `id/prove`、`psks.get`、`claim.*` 佔住晶片或猜秘密 | 無新輸入；鎖是每次使用才拿，等待 2 秒。猜秘密取決於 MINOR-6 的分類規則 |
| 本機非特權程序 | 開 `/dev/i2c-1`、搶 flock、呼叫 `--stage1` | 都要 root（✅ flock 在裝置節點本身，`se608/i2c_linux.go:24-37`）。R102 靠負向測試 1 |
| 被攻破的 provd | 要求簽章、ECDH；誘發 S5 | 拿不到金鑰（基準結論）；S5 時 socket 不存在。沒有新東西 |
| 拿到卡的人 | 改／刪 `node_id`；把卡插到別台；把檔案映像寫進槽 | 見 MINOR-3：對節點是阻斷或「B 帶 A 的 R 上線」，都不超過卡上本來就有的。卡上不再有身分金鑰與認領秘密 ✅（這是 v1 相對檔案後端的實際收穫） |
| 拿到整台／匯流排接線 | 假晶片回原公鑰；覆寫槽 8；攔 CheckMac 回 OK | 假公鑰過得了 S11（設計已寫，登入證明做不出來）。覆寫槽 8 → MAJOR-2 (b)。攔 CheckMac 是 B7 的既有殘餘（基準 §2.1 的選擇，不是 v1 的變動），列在下面的表 |
| 供應鏈 | 晶片映像混進發行；沒帶 `prov_se` 的 helper 被當成晶片映像 | 基準 §2.8 的出貨閘門與 CI 哨兵，v1 沒動。R101 需要一個建置層的測試：`prov_se` 的 helper 連結不到 `keystore.Generate`（設計只寫「沒有這段程式」，沒寫誰檢查） |
| 我們自己的錯誤 | 錯的映像到錯的節點；燒錯晶片；未認領時換錯卡 | 晶片映像 → 檔案節點：`f5`，退回 ✅。檔案映像 → 晶片節點：靠 `provd-stable`（MAJOR-3 附帶）。舊映像 → 晶片節點：沒有證據（MAJOR-3）。燒錯晶片：stdin 的預期序號把關（基準）。未認領換錯卡：MAJOR-2 (a) |

## 3. 指定要查的幾點，直接回答

1. **晶片不在／沒回應／空白／被換／被冒充**：已認領的 R 上都落在 `f5`（關閉）✅；沒有任何路徑產生軟體身分 ✅（`prov_se` 沒有 `generate`，待建置測試）。問題在出口（MAJOR-1）與未認領 R 上判定不是 f5（MAJOR-2）。
2. **拿掉卡上快取有沒有打開基準關上的東西**：有一處——v5 用「快取的 `node.cert` ≠ 槽 8 → 凍結」偵測槽 8 被換；v1 沒有了。換成結構相符的憑證：由 App 的釘選擋（可接受）。換成壞的：MAJOR-2 (b)，而且從「上鎖」變成「mesh 在、管不到」。另外 `backend` 標記沒有了，檔案映像靠「有 `node_id`、沒有金鑰組、覆蓋層身分不等於它 → 報錯」擋（✅ `identity.go:99-102`），成立。
3. **`node_id` = 晶片 id 夠不夠、誰寫得到**：見 MINOR-3。夠當防呆；不是安全綁定。
4. **偏向可用的兩處**：S5 見 MINOR-1；檔案映像在晶片節點的 R 上，試用期間 mesh 開著、不提交 ✅，前提見 MAJOR-3 附帶。
5. **每次使用才拿的晶片鎖**：安全上沒有問題（能搶鎖的都已是 root）；理由引用錯了（MINOR-7）。
6. **每個安全宣稱有沒有會失敗的負向測試**：§14 的 7 項都有對照組 ✅。缺的：S4 的出口（MAJOR-1）、未認領 R 的不符（MAJOR-2）、降版閘門（MAJOR-3）、S5 不出簽章（MINOR-1）、`se-burn` 新閘門的拒絕（MINOR-2）、CheckMac 分類（MINOR-6）、開機後晶片死掉（MINOR-8）、`prov_se` 不含產生身分的程式。

## 4. STRIDE（每個邊界／流程）

| 邊界／流程 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B7 root ↔ 晶片（新增：`--stage1` 子程序、每次使用的鎖） | 假晶片回原公鑰過 S11；CheckMac 可被匯流排上的人回 OK（基準殘餘） | 覆寫槽 8 → MAJOR-2 (b) | 無新增 | 只讀公開值 | **MAJOR-1**：1 秒讀不到 = 離線到有人來 | 無（都已是 root） |
| B8 持卡者 ↔ 卡（卡上只剩 `node_id`） | 改 `node_id` 讓 B 帶 A 的 R（MINOR-3） | 未認領卡改 `node_id` → 靜默不能認領（MAJOR-2 a） | 無 | 身分秘密不在卡上（改善） | 刪／改 `node_id` → 上鎖（既有等級） | 無新增 |
| B6 provd ↔ helper | 不變 | 不變 | 不變 | 不變 | S5 時整條通道不存在（MINOR-1） | 不變 |
| B9 燒錄 ↔ 節點（`se-burn` 閘門改了） | 不變 | 閘門條件沒寫完（MINOR-2） | 不變 | 秘密仍只經 stdin | 在帶別人 `node_id` 的卡上燒 → 落進 MAJOR-2 (a) | 不變 |
| F11 重燒卡／轉售 | QR 仍有效（已知、已記錄） | — | — | 舊卡上沒有身分秘密（改善）；mesh 金鑰仍在舊卡（既有） | ⑦ × `node_id`（MINOR-5） | 持 QR 者可在重燒後認領（已知） |
| OTA（T15）× 後端 | — | — | — | — | S11 一次暫時失敗讓好的 OTA 退回（MAJOR-1） | **MAJOR-3**：舊映像可能帶著軟體身分被提交 |

## 5. R-n 涵蓋

| R-n | 這份設計 | 說明 |
|---|---|---|
| R101（SE 不在／沒回應／暫時失敗／空白／不是原來那顆） | **部分** | 已認領 R 的五種情況有定義；缺：出口與 T-SE14 第三項（MAJOR-1）、未認領 R（MAJOR-2）、降版退回軟體身分（MAJOR-3）、開機後移除（MINOR-8）、「什麼還在運作要告訴使用者」在 S5（MINOR-1） |
| R102（只有 root 的權威元件能讓 SE 做事） | 維持 | 多了一個入口 `--stage1`，仍是 root；負向測試 1 保留。`batpower` 同匯流排仍 ⚠️（A6） |
| R5（認領秘密不可讀） | 維持，並改善 | 秘密不在卡上；分類規則見 MINOR-6 |
| R84（id = 身分公鑰的雜湊） | 維持 | `SHA-256(槽 1 公鑰)[:9]` |
| R2 / R3（身分金鑰不可匯出） | 維持 | 基準 |
| R66 / R67（重置與轉售） | 不變 | ⑦ 另寫；注意 MINOR-5 |
| §10 殘餘風險 | T-SE14 的 Res 不變；「一顆晶片一次沒回應就把健康的網路拿下來」在 MAJOR-1 修好前是**變差** | — |

## 6. 我對過、成立的假設

- A1 ✅ `rstore/rstore.go:96-98, 208-224`（但只對 `gen` 分支成立，見 MAJOR-2）。
- A2 ✅ `batman-autocommit:528-540`、`batman-slot:1029-1039`。
- A3 ✅ `main.go:309-313, 374-377`、`batman-autocommit` 的 `provd-stable` 段（前提：provd 啟用）。
- A9 ✅ `node/node.go:243-245`。
- SL-7 只對 `too-new` / `broken` 換槽 ✅ `batman-autocommit:379-381`。
- `ensureIdentity` 的新卡條件與試用槽不寫 ✅ `identity.go:72-78`。
- `SetVerdict` 只能改嚴 ✅ `converge/converge.go:533-545`。
- **A8 ✗ 不成立**（MAJOR-1）。
- 沒驗（要節點或沒讀）：A4、A5、A6、A10、`/dev/i2c-1` 權限、S1 時 provd 不廣播、舊映像在新版面上的行為。

## 7. 判定

**APPROVE-WITH-CHANGES。** 開著的 design MAJOR：3（MAJOR-1、2、3）。照 owner 的規則，改完後整份再審一輪；三項都是改表、改一個值、補測試，不需要新機制。MINOR 9 項中 MINOR-7、MINOR-9 的一部分是 implementation detail，其餘是 design（安全、擁有權、介面一律算 design）。
