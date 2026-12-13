# #255 App 的換金鑰第二段：`network/switch`（設計 v3）

> 狀態：**v3，已凍結（擁有者 2026-12-12 決定「1a, 2a」，見 §19）**。第一輪（v1）兩位都判 APPROVE-WITH-CHANGES，6 個 design MAJOR → v2 改結構（§17）。第二輪（v2）兩位仍判 APPROVE-WITH-CHANGES，3 個 design MAJOR，審查者判斷「補契約列、規則列與測試即可，不需要新機制」→ 本版已補（§18）。v1、v2 這兩個審查過程的版本與完整的審查紀錄在私有 repo，不在這裡。專案規定設計審查最多兩輪，所以沒有第三輪；v3 補進去的內容沒有被獨立審過，由實作的測試（§16）與真機把關。
> **2026-12-12 起，隊員的路徑由 `255-member-switch-design-v3.md` 規定。** 本文件裡下列句子因此不再成立，以那份文件為準：§0 範圍表「隊員的連線不送第一段」；§3.4 整節（`MemberCannot`）；§9 的 B 列「怎麼結束」與「隊員不能送」五列；§10 L5 第二點；§12「switch 物件只在記憶體」；§13 第一列 E 欄；§14 的四句（隊員的手機拿不到新東西、實體取得少一種情況、攻擊面「更新包與 mnet 不變」、「隊員的節點」整段）；§16 的 T-M1／T-M2／T-N6；§19-2。隊長的路徑（§3.1–§3.3、§5、負向測試、「打勾的安全含意」）不變。
> 上游：#255（成果二，⑦ 的 App 一輪）→ `255-sl3-write-side.md` §6（兩段式換金鑰，已凍結、節點端已合併）→ `255-radio-owner-design-v3.md` §10b。
> 圖：`255-app-switch-states.svg`（狀態）、`255-app-switch-ladders.mmd`（階梯圖 L1–L5）。
> 這份設計**只改 App**（Rust `batman-proto`／`bridge`、Kotlin 的簽章白名單；Dart 幾乎不動）。節點的協定、provd、helper 一行不改。

## 0. 要解決什麼、範圍、一句話的做法

**現象（2026-12-12 真機，6c89 `2.0.2-wsl.15`）**：隊長排除一台節點後按「把新密碼送給節點」，畫面回「沒有換成功，可再試」；節點 log 是 `network/update: version 9 pending (R)`。

**原因**：v2.0 的節點把換金鑰做成兩段（`255-sl3-write-side.md:95-102`）：`network/update` 只把新版本存成 pending，現用不變；要再收到管理員簽的 `network/switch` 才換。App 只有第一段（`app/rust/batman-proto/src/updflow.rs:295-326`），送完用「info 鍵 9 有沒有變」判斷成敗，所以在 v2.0 節點上永遠是 `NotChanged`。App 的 Rust 原始碼裡沒有任何 `network/switch`。

**一句話的做法**：使用者仍然只按一次「送出」。`SendUpdate` 這個既有流程在同一次連線裡多做兩步——簽並送 `network/switch`，再讀一次 info；節點的現用版本（鍵 9）等於手機的版本，就是既有的結果「已換成新密碼」。**沒有新的畫面、沒有背景輪詢、沒有新的存下來的值**；既有的句子與分類（`rekeyEnd`）照舊，所以所有顯示這個結果的頁面都不用改。

**v1 → v2 最大的差別**：v1 在節點收下之後還要「等節點回報無線電起來了才打勾」，為此加了一個背景輪詢。兩位審查者的 6 個重大發現有 4 個出在它身上（搶連線、把「走遠了連不上」當成「卡住」、其他頁面沒有輪詢者、失敗狀態走不出去）。v2 把它拿掉，理由是事實本身：節點一收下切換，新版本就已經是它的現用版本，而且不會退回（§11 A3、`255-radio-owner-design-v3.md:270`）；之後無線電有沒有起來、有沒有鄰居，是那台節點的健康狀態，首頁與節點頁本來就在顯示。「已換成新密碼」這一句在一段式時代的意思也正是「現用版本＝手機的版本」（`254-app-remove-member.md:160`）。

**範圍**

| | 內容 | 驗得到的地方 |
|---|---|---|
| 這份設計（一個 PR） | 隊長的手機：`SendUpdate` 加第二段；Kotlin 白名單加一個標籤；`op_state` 認得 `ok(silent)`；隊員路徑暫時不送（見下） | 實驗台現況（手機紀錄第 9 版、6c89 有 pending、47ee 還在第 8 版） |
| **不在這份設計**：隊員的手機轉送切換指令 | 要改更新包與 mnet 的格式，另寫設計（§19-2）。在那之前，隊員的連線**不送第一段**（不把新金鑰留在一台切不過去的節點上），得到一句中性的「這一版還不能從隊員的手機換這台的密碼」（§3.4） | — |
| **不做** | 經 mesh 分發兩段（#116）；自動切換或退回（`255-sl3-write-side.md:99`）；「已換好 M／N 台」的彙總列（清單頁每一列本來就各有結果）；改節點回覆的形狀 | — |

## 1. 現成平台對照（Prior art）

| 平台／標準 | 它怎麼換全網金鑰 | 我們照用的 |
|---|---|---|
| Bluetooth Mesh「Key Refresh Procedure」 <https://nrfconnectdocs.nordicsemi.com/ncs/latest/nrf/protocols/bt/bt_mesh/node_removal.html> | 三個階段：先把新金鑰發給留下的節點（階段 1），再下指令讓它們改用新金鑰（階段 2），最後作廢舊的（階段 3）。佈建者逐台問 `Key Refresh Phase Get` 才知道誰換了 | 「先發、再切」的兩段；**誰換好了要問那一台，不是送出就算** |
| Silicon Labs BT Mesh API <https://docs.silabs.com/btmesh/7.0.2/bluetooth-mesh-api/sl-btmesh-evt-prov-key-refresh-phase-update> | 一個階段完成的事件，是「所有節點都到了，或逾時被排出這次程序」 | 逐台顯示結果；逾時的那台單獨標出，不擋別台 |
| Zigbee Trust Center 換網路金鑰 <https://docs.silabs.com/zigbee/8.0.0/zigbee-af-api/trust-center-nwk-key-update-unicast> | 先逐台單播新金鑰（存成備用），全部送完才廣播 switch key；「多快送 switch 由應用決定」 | 節點把新金鑰存成 pending；switch 是另一個指令 |
| TI Zigbee（論壇說明） <https://e2e.ti.com/support/wireless-connectivity/zigbee-thread-group/zigbee-and-thread/f/zigbee-thread-forum/876287/cc2652r-updating-network-key> | 新金鑰先存成 alternate key，不立刻用 | 同上 |
| iOS 設定 ▸ Wi-Fi（觀察） | 點一下：那一列轉圈 → 打勾；失敗才出一句話 | 顯示的形狀（既有的清單頁已經是這樣） |

**和它們不同的地方，以及為什麼**：BT Mesh 與 Zigbee 都有一個隨時連得到全網的控制者，可以「全部發完再一起切」。我們的 v2.0 沒有：管理員拿手機用 BLE 一台一台走到旁邊（`255-sl3-write-side.md:98`「同一次到場送第 1 段再送第 2 段」），所以每一台是發完立刻切，切換途中已切與未切暫時是兩群。這個代價是使用者早就接受的（`254-app-remove-member.md:17`「接受暫時分裂」）。兩段分開、由遠到近經 mesh 送，協定已經支援，排在 #116。

**結論**：**照** BT Mesh／Zigbee 的兩段模型（節點端已經是這個模型），App 端**採用**「逐台問那一台、以它自己回答的現用版本為準」的做法；不自己發明新的程序。節點端的 prior art 與專利比對在 `255-sl3-write-side.md` §0（由維護者保管的紀錄）。

**專利**：這次調查沒有遇到新的專利。節點端設計當時比對過的結論不變（指令觸發、不帶時間或倒數，`255-sl3-write-side.md:22`）；App 這一側只是送出已定義的兩個請求並顯示結果，沒有新增排程、延遲或倒數的機制。

**擁有者決定**：擁有者 2026-12-12 同意先寫這份設計（原話「可以，開始寫設計」）；照上面的模型做、以及 §19 的兩個待決點，等擁有者看過這份文件後決定。

## 2. 擁有權（Ownership）

| 資源 | 唯一的寫入者 | 只讀的 |
|---|---|---|
| 節點的 `auth.pending`、`auth.record`（現用版本）、`last_op` | helper（既有；`node/sl3net.go:189-204, 247-258`） | provd、App（經 info／status） |
| 手機的網路紀錄 `net/<id>` | 移除／排除流程 `Rekey`（既有） | **這次的流程只讀**：`SendUpdate` 從來不寫紀錄（`updflow.rs:92-99` 的 Action 沒有 Persist） |
| 隊長金鑰（Android Keystore `ADMIN_SIGN`） | Keystore；能簽什麼由 `SignAllowList.kt:11` 決定 | Rust 只拿到簽章 |
| 清單頁每一列的結果（記憶體） | 那一頁（既有） | — |
| BLE 連線的 lease | `OpSession`（既有，一次一個） | — |

沒有一個資源有兩個寫入者。App 不新增任何存下來的值，也不新增任何常駐的工作。

## 3. 契約（Contracts）

### 3.1 `network/switch` 請求（App → provd → helper；格式已凍結，這次只是第一次有 App 當寫入者）

| 項目 | 內容 | 出處 |
|---|---|---|
| 請求 | `{1: sign1}`，一般請求，**不是** owner-op（沒有 `op/nonce`、沒有鍵 31） | `provd/session.go:101-102, 694-695`；`node/sl3verbs.go:137-138` |
| 物件 | COSE_Sign1，content type `batman/network-switch`，external_aad `batman-network-switch-v1`，payload `{1: net_id(16 B), 2: version, 3: pending_hash(32 B)}` | `cose/cose.go:24`；`proto/proto.go:36`；`219-protocol.cddl:289-295` |
| `pending_hash` | pending 那份 netcfg 的 OBJECT_HASH。節點不提供它（`node/sl3net.go:285-291`），App 從自己剛送的最後一步 netcfg 算：`cose::object_hash` | `app/rust/batman-proto/src/cose.rs:303-310` |
| 誰簽 | pending 那份 netcfg 的管理員（鍵 8） | `node/sl3net.go:233` |
| 成功的回覆 | 就地：`{1, 4, 6: 150, 8: 350}`；重開模式：`{1, 4, 5: 20, 6: 150}`；去重：`{1, 4, 5: 0, 6}` | `node/sl3verbs.go:208-215`；`rwrite/rwrite.go:320-334` |

**App 怎麼讀回覆**：只分「Ok」與「拒絕碼」。**Ok 的內容一個鍵都不用**（鍵 1、4、5、6、8 都不讀）；成敗只看接著讀的 info 鍵 9。所以三種回覆形狀對 App 沒有差別，被接管的節點在回覆裡放什麼數字也沒有作用。

### 3.2 拒絕與 App 的結果（provd 轉給 App 的是協定碼；內容一律是空的，`provd/session.go:603-618`）

「之後的 info」＝既有的「不論回應都再讀一次 info」（`updflow.rs:225-226`）。

| 哪一步 | App 看到 | 之後的 info 鍵 9 | 結果（Rust `End`） | 句子 |
|---|---|---|---|---|
| update | Ok | == 之前的版本 | 繼續送 switch | — |
| update | Ok | == 手機的版本 | `Updated`（既有；一段式的舊節點） | 既有「已換成新密碼」 |
| update | 任何回覆 | == 手機的版本 | `Updated`（鍵 9 優先；例：一段式舊節點逾時回 7 但其實已換） | 既有 |
| update | 5 | 沒變 | ★`OtherPending`，不送 switch | 「沒有送出：這台的版本和這支手機接不上（可能有別人送的待切換版本）；請讓它離開網路再重新加入」 |
| update | 7 | 沒變 | ★`Busy`，不送 switch | 「沒有送出：節點正在處理別的變更，等一下再按」 |
| update | 11 `{2: 14}` | 沒變 | `AppBug`（既有） | 既有 |
| update | 其他 | 沒變 | `NotChanged`（既有） | 既有「沒有換成功，可再試」 |
| switch | Ok | == 手機的版本 | ★`Switched` | 「[UPDATED] 節點 …XXXX 已收下新密碼，約半分鐘後換過去」（擁有者 2026-12-12 決定 1a；歸 `current`，隊長打勾） |
| switch | Ok | 沒變 | `NotChanged`（節點說收下卻沒換：不打勾） | 既有 |
| switch | 7 | == 手機的版本 | ★`Switched`（上一次的切換正在套用；現用版本已是手機的） | 同上 |
| switch | 7 | 沒變 | ★`Busy` | 同上「節點正在處理別的變更…」 |
| switch | 11 | == 手機的版本 | ★`Switched` | 同上 |
| switch | 11／其他 | 沒變 | `NotChanged` | 既有 |
| switch | 4 | 沒變 | `AppBug`（技術段帶實際的代碼 4，不沿用寫死的「代碼 11，原因 14」） | 既有「⚠️ 節點沒有接受（App 的問題，請回報）」 |
| switch | Ok | 讀不到（重讀 3 次仍沒有鍵 9） | ★`SentUnread` | 「已送出，但讀不到這台現在的版本；再按一次確認」（不打勾；不說「沒有送出」） |
| switch | 10 | 沒變 | ★`Storage` | 「沒有換成功：節點的儲存有問題」 |
| update 或 switch 已寫出 | 沒有回答（連線斷、逾時） | — | 既有的「結果不明」（`sendUnclearLine`）——**靠下面的 `sent` 契約** | 既有；再按一次從 info 重新判斷 |
| 簽 switch | 簽章失敗 | — | ★`SwitchSignFailed`，不送 switch | 「還沒換成：手機的管理者金鑰無法簽章，再按一次」（update 已送，不能說「沒有送出」） |

**`sent` 契約（Rust → Dart；第二輪審查的 MAJOR）**：Dart 靠 `OwnerStep.sent` 分辨「還沒送出」與「送出了但沒有回答」（`member_ui.dart:312`、`owner_console.dart:391-393`）。今天 `St::Update` 的寫入從不設 `sent`（`owner.rs:1360`；預設 false，`owner.rs:416`），所以連線在 update／switch 之後斷掉會顯示「連線失敗，還沒有寫入或送出」——在節點可能已經切換時這是假話。改成：帶 `network/update` 與 `network/switch` 的寫入標 `sent = true`，info／status 的寫入不標。寫入者 Rust `updflow`／bridge `update_step`；讀者 Dart `OwnerConsole._ask`。Dart 的假 session（`test/flows/owner_console_test.dart:86` 目前一律回 `sent: true`）改成和真的一致。

新結果的句子都以 `[REQ_FAIL]` 開頭，`rekeyEnd` 會把它們歸成 `failed`（`rekey_send.dart:24-33`，不認得的一律 failed），不打勾。

### 3.3 一開始鍵 9 就等於手機版本的那條路（既有的 `AlreadyCurrent`）

今天：直接回「已是新密碼」並打勾。**加一個檢查**（第一輪安全審查的重大發現，細節在私有紀錄）：版本號相同不代表內容是這支手機的那一版。擁有者連線多讀一次 status（scope 0）：

| status 鍵 10（`last_op`） | 結果 |
|---|---|
| `kind == "switch"` 而且鍵 4（簽署者雜湊）**不是**手機這一版 netcfg 任何一位管理員公鑰的 SHA-256 | ★`NotOurs`：「⚠️ 這台的版本號相同，但不是這支手機送的版本；請讓它離開網路再重新加入」（`[REQ_FAIL]`，不打勾） |
| `kind == "switch"`、簽署者是這一版的管理員、result 以 `failed(` 開頭 | ★`SwitchFailed`：既有的 `stuckLine`「請將節點斷電重開。」，不打勾（節點收下了新版本，但回報沒有換成；重開後它會照新版本起並重新回報） |
| `kind == "switch"`、簽署者是這一版的管理員、result 是 `pending`／`ok`／`isolated`／`ok(silent)` | `AlreadyCurrent` |
| 鍵 10 的形狀不對（不是 map、kind 不是字串、鍵 4 不是位元組）| `Unknown`，不打勾；kind 是 switch 而鍵 4 是空的 → `NotOurs` |
| `kind` 是別的、沒有鍵 10（一段式的舊節點）、或連線是隊員（看不到 kind 與簽署者） | `AlreadyCurrent`（既有行為；見下面的限制） |
| status 回 12（太頻繁） | 既有的 `Wait` 1 s 再問一次；仍然不行 → `Unknown`（既有「讀不到節點的網路狀態，稍後再試」，不打勾） |
| status 讀不到 | `Unknown` |

**限制**：這個檢查有已知的限制，不能當成可靠的內容比對（細節在私有紀錄）。v2.0 靠的是「一個網路只有一把管理員金鑰」這個前提（§11 A8）；多位管理員是 v2.5（#52），那時要由節點提供可比對的內容雜湊（做法的要求在私有紀錄），這個殘餘（`255-sl3-write-side.md:102`）一起解。

**同一次連線送出的那條路不做這個檢查**：update 回 Ok 代表節點的 pending 接在這支手機的鏈上（`node/sl3net.go:158-178, 193-194`），而在 v2.0 能簽這條鏈的只有這支手機的管理員金鑰（A8）。

### 3.4 隊員的連線（這份設計的暫行做法）

`SendUpdate` 的隊員路徑（`member == true`）：既有的檢查（`NoSecrets`、`TooFar` 等，`updflow.rs:263-281`）照舊在前；通過之後若鍵 9 小於手機的版本，**不送 update**，結果 ★`MemberCannot`：「沒有送出：這一版還不能從隊員的手機換這台的密碼，請找隊長」。鍵 9 等於手機的版本 → 既有的 `AlreadyCurrent`（隊員連線不讀 status）。

為什麼是這一句而不是「請離開網路再重新加入」（v2 的寫法，第二輪審查指出的問題）：隊員名下不是主節點的那幾台，離開之後自己加不回來（`join2flow.rs:378-384`），那一句會把節點留在網外。隊長端怎麼處理這些節點，是 §19-2 要擁有者決定的事。

**這個狀態會持續到隊員路徑的設計做完**。它的依賴者（引導隊員去按「送出」的既有文字與頁面）列在 §9；這個 PR 不改那些文字，理由與風險寫在 §19-2。

### 3.5 Kotlin 白名單

`SignAllowList.kt:11` 的 `ADMIN_LABELS` 加 `"batman-network-switch-v1"`。讀者：`Keys.sign`（`Keys.kt:109-118`）。比對是 external_aad 完全相等、Sig_structure 後面不得有多餘位元組（`SignAllowList.kt:37, 58-68`）；跨物件混淆不成立，因為驗章端同時要求 content type 與標籤（`cose/cose.go:57-61`；`cose.rs:319-330`）。

### 3.6 `flow::op_state` 多認一個字串

節點會寫 `ok(silent)`（`cmd/batman-provhelper/sl3.go:81-84`），`op_state` 目前把它當 `Unknown`（`flow.rs:403-411`），第一批已合併的 Wi-Fi／國碼頁在靜默中的節點上會一直轉圈到「請將節點斷電重開」。改成 `Ok`。這是第一輪審查順帶找到的既有錯誤，和這份設計同一個 PR 修。

## 4. 指令 × 欄位（每個儲存欄位的每個寫入者）

| 欄位 | 寫入者 | 秘密？ | 來自網路？ | 可退回？ |
|---|---|---|---|---|
| 節點 `auth.pending` | `network/update`（App 送，helper 寫）；`network/switch`／離開清除（`sl3verbs.go:66`） | 是（含新金鑰） | 是 | 否 |
| 節點 `auth.record`、`auth.mesh` | `network/switch`（helper） | 是 | 是 | 否（凍結的設計：不退回） |
| 節點 `last_op` | helper | 否 | 否 | — |
| 手機的任何紀錄 | 這次不寫 | — | — | — |

## 4b. 功能 × 功能

| 組合 | 行為 | 依據 |
|---|---|---|
| 切換 × 另一個就地套用正在跑／更新試用中 | update 回 7 → `Busy` | `node/node.go:248-258` |
| 切換 × 無線電靜默 | 照切換；App 的結果不看 last_op，所以一樣是「已換成新密碼」 | `255-sl3-write-side.md:100` |
| 切換 × 離開網路 | 離開清掉 pending；之後得到既有的「這台不在網路裡，請按加入網路」 | `updflow.rs:244-247` |
| 切換 × 入網後自動送（`net_run.dart:323-338`） | 同一個 `SendUpdate`，結果是既有的 `Updated` → `current`，NetRun 的既有分支照走；新結果都是 `failed` →「已加入，新密碼沒有換成」 | `owner.rs:1786-1788` |
| 切換 × 一段式的舊節點 | update 之後 info 鍵 9 已等於手機的版本 → `Updated`，**不送 switch** | `updflow.rs:317` |
| 切換 × 第一批的「套用中」頁面 | 切換提交後約 20 s 才開始換、最長 350 s 內別的改狀態請求回 7；Wi-Fi／國碼／校時頁第一批已做成不出錯誤句 | `node/sl3net.go:29`；`sl3verbs.go:219-233` |
| 兩台先後切換 | 第一台切完暫時沒有鄰居，首頁那一列是既有的「附近沒有收到其他節點的訊號」直到下一台切完（§19 的已知不足） | `cmd/batman-provhelper/sl3.go:51-59` |

## 5. 程序

### 5.1 `SendUpdate` 的步驟（Rust，`updflow.rs`；★＝新增，其餘既有）

1. info（最多 3 次，既有的各種結束）。
2. 鍵 9 == 手機的版本 → ★ 擁有者連線：讀 status，照 §3.3；隊員連線：`AlreadyCurrent`。
3. ★ 隊員連線：先跑既有的檢查；通過而鍵 9 較小 → `MemberCannot`（§3.4），結束。
4. 算鏈、簽 secrets、送 `network/update`（既有）。
5. 讀 info（既有）。照 §3.2 的 update 那幾列：鍵 9 已等於手機的版本 → `Updated`；update 被拒 → 對應的結束；update 回 Ok 而鍵 9 沒變 → 第 6 步。
6. ★ `pending_hash = object_hash(鏈最後一步的 netcfg)`；`SignAdmin`（`sign1_tbs(CT_SWITCH, LABEL_SWITCH, {1: net_id, 2: 版本, 3: pending_hash})`）；送 `network/switch`。
7. ★ 讀 info，照 §3.2 的 switch 那幾列結束。

一次「送出」的請求序列（v2.0 節點、正常）：`info, network/update, info, network/switch, info`。簽章兩次（secrets、switch）。

### 5.2 顯示

不新增畫面元件、不新增句子的分類。清單頁（`remove_pages.dart` 8.4）、「把新密碼送給節點」（`send_key.dart`）、入網後自動送（`net_run.dart`）、隊員的 8.5 頁（`join_pages.dart`）都經既有的 `rekeyEnd` → `RekeyResult`：

- 「已換成新密碼」（一段式舊節點）、「已是新密碼」、★「已收下新密碼，約半分鐘後換過去」（`Switched`）→ `current` → 隊長打勾（隊員那一側從不打勾，`rekey_result.dart:47-48`，不變）。`rekeyEnd` 的正規式加上第三個句子（`rekey_send.dart:27`）；Rust 與 Dart 兩邊的釘住測試一起改。
- 新句子（`OtherPending`、`Busy`、`Storage`、`NotOurs`、`MemberCannot`、`SentUnread`、`SwitchSignFailed`、`SwitchFailed`）→ `failed` → 顯示句子、不打勾。

`kRekeyDoneRule` 的開頭改成「每台都要看到『已是新密碼』才算換好。看到『已收下新密碼』的，一分鐘後再按一次『送出』確認。」；後半「看到『正在套用』或『還有沒完成的變更』時…」不動（為一段式的舊節點保留，`End::Applying`／`Unfinished` 仍在）。

送出前的確認框沿用既有的「包都交給隊員了嗎？你的節點一換，就和還沒換的人斷線…」（`team_deps.dart:47-50`）。

## 6. 生命週期（Lifecycle）

| 路徑 | 今天 | 改完之後 | 測試 |
|---|---|---|---|
| 第一次開機／新卡／認領 | 節點不在網路 →「請按加入網路」 | 不變 | 既有 `t5_every_branch` |
| 一般啟動（App 開啟、進清單頁） | 列出每台與「送出」 | 不變；不自動送任何東西 | 既有畫面測試 |
| 停止（App 被關、離開頁面） | 送到一半就停 | 節點停在 A／B／C 之一（§8）；再按「送出」從 info 重新判斷 | T-S6、T-S7 |
| 重開（節點在切換後重開、或走重開模式） | — | 新版本已是現用；開機照它起。App 那一次的結果在重開前就定了（鍵 9）；重開期間首頁是既有的「正在找節點…」 | T-S8；真機 D1 |
| 升級（App 升級到有這個改動的版本） | 「沒有換成功」 | 留在 B 的節點再按一次就完成 | T-S6；真機 D1（6c89 現在就在 B） |
| 升級與退回（節點 OTA 試用中） | 回 7 | `Busy` | T-S4 |
| 降版（App 降回沒有這個改動的版本） | — | 舊版照舊送第一段、顯示「沒有換成功」；節點留著 pending，無害；新版再送即可 | T-S6 |
| 降版（節點降到一段式的版本） | — | update 之後鍵 9 == 手機的版本 → `Updated`，不送 switch | T-S9 |
| 當機／當機迴圈（App） | — | 流程沒有存下來的進度，等於「離開頁面」 | T-S6 |
| 斷電或斷網（節點、BLE） | 「結果不明」 | 同一句；再按從 info 判斷（L2） | T-S5 |
| 每個依賴重啟（helper respawn、provd 重啟） | 連線斷 | 同上；helper 重啟後重送 switch 得到 11，由鍵 9 決定 | T-S3 |
| 依賴活著但不服務（helper 不服務） | info 讀不到 → `Unknown` | 不變；不送任何東西 | 既有 |
| 每個平台 | — | 晶片節點與檔案節點走同一段程式；App 只有 Android | 真機 D1（6c89 晶片）、D2（47ee 檔案） |

## 7. 節點狀態圖對照（Node state diagram）

基準：`lifecycle-states.md`（`v20/state-layout/`，一份）。這次不新增節點狀態、不新增轉移；換金鑰早已列在「開／改」的轉移裡。

| 節點狀態 | 按「送出」會怎樣 | 擁有者看到 |
|---|---|---|
| F1 未認領 | 連不上擁有者連線；清單頁沒有這台 | 不適用 |
| F3 已認領、不在網路 | 既有的「這台不在網路裡，請按『加入網路』」 | 那一句 |
| F3-li 上鎖未完成 | 同 F3 | 同 F3 |
| F4 網路成員 | **這次的流程**：A → B → C（§8） | 轉圈 → 打勾與「已換成新密碼」 |
| F5 無效（凍結） | verdict 不是 valid → update 回 11 →「沒有換成功，可再試」 | 那一句（不誤導成已換）；節點頁另有它自己的狀態句 |
| F6 恢復原廠中 | 回 11，同上；之後這台不再屬於這支手機 | 同上 |
| 試用槽（OTA 試用中，S-slot） | 回 7 →「節點正在處理別的變更，等一下再按」 | 那一句 |

## 8. 機制狀態機與閉環檢查

**存下來的值**（全部在節點，既有）：現用版本、pending、last_op（都在 R，persistent）；`applying`（helper 記憶體）。**App 沒有自己存的值。**

**狀態的定義（一種）**：一台節點相對於「手機紀錄的版本 V」＝（現用版本、有沒有 pending）。圖：`255-app-switch-states.svg`（黑＝既有，藍＝這次；圖上 D／E／S5′ 是節點切換之後的健康狀態，屬節點端既有，不由這個流程顯示）。

| 從 | [條件]／動作 | 到 |
|---|---|---|
| 未上電（初始） | [上電，節點在這個網路] | A 舊版本（現用 < V，沒有 pending） |
| A | [按「送出」，update 回 Ok]／節點存 pending | B 待切換 |
| A | [別人先送了接不上的版本] | X 別人的 pending |
| B | [同一次連線，switch 回 Ok]／record←pending | C 已換（現用 = V） |
| B | [App 被關、連線斷、再按「送出」]／update 冪等回 `{1: V}` | B（不變），接著送 switch |
| C | [再按「送出」]／只讀 info（與 status） | C（不變） |
| X | [主人讓它離開網路再入網]／離開清掉 pending，入網拿到 V | C |
| B（pending V） | [手機又前進到 V+1，按「送出」]／鏈經過 pending，節點把 pending 換成 V+1（`node/sl3net.go:167-180`），switch 指的是 V+1 | C（現用 V+1） |
| A／B | [節點的 pending 版本比手機的新] ／update 回 5 | X |

**每一圈靠什麼停**

| 圈 | 靠什麼停 | 上限 |
|---|---|---|
| B → B（重送 update） | 節點對同一個物件冪等、不寫任何東西（`node/sl3net.go:177-178`）；App 只在使用者按下時送，一次按下最多一趟 | 每按一次一趟 |
| C → C（再按） | 不送改狀態的請求 | 每按一次一趟 |
| info 重讀 | 既有：最多 3 次、間隔 2 s（`updflow.rs` `INFO_READS`） | 3 次 |
| status 遇 12 重問 | 只重問 1 次 | 1 次 |
| A → B → C | 版本只會變大，到 V 之後不再送 | 一趟 |

流程裡沒有輪詢、沒有自動重連、沒有計時器（info 與 status 的那兩個固定次數除外）。

**死路**：X——出路是主人離開網路再入網，App 明說。`NotOurs`（§3.3）——同一個出路，App 明說。B 不是死路：再按一次。

**畫圖與第一輪審查找到並已改進設計的事**

1. v1 等節點回報才打勾，為此加的背景輪詢帶來四個重大問題 → 拿掉，成敗只看現用版本。
2. update 與 switch 之間要保留既有的那次 info，否則一段式的舊節點會被多送一個它不認得的請求（v1 的步驟與自己的測試互相矛盾）。
3. 版本號相同不代表內容相同 → §3.3 的簽署者檢查，並把它的限制寫明。
4. 隊員的路徑若只送第一段，會把新金鑰留在切不過去的節點上 → 暫時不送，改請離開再入網。

## 9. 依賴元件在每個狀態做什麼、中斷表

### 依賴元件在每個狀態做什麼

| 狀態 | 依賴的元件 | 這個狀態持續時它做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| B 待切換（可以無限久：App 被關、舊版 App 送的） | 節點的 mesh、同網路的別台 | 仍用舊金鑰，照常通 | 清單頁那一列沒有打勾；節點頁正常 | 再按「送出」 | T-S6；真機 D1（6c89 現在就是） |
| B | 之後更新的版本 | 只接受接在 pending 後面的；接不上回 5 | `OtherPending` 的句子 | 離開再入網 | T-S2 |
| B | 首頁／節點頁 | 不顯示「有待切換的版本」 | 沒有提示（已知不足，§19） | — | 缺：沒有測試，也不在這個 PR；列在 §19 |
| C（切換提交後最長 350 s 內節點在套用） | App 的其他操作（改 Wi-Fi、校時…） | 節點回 7；第一批已做成不出錯誤句並自己等 | 那些頁面的轉圈 | 節點套用完 | 已合併的 `settings_pages_test`「busy while the node applies another change」、`node_time_busy_test` |
| C | 再按「送出」 | 鍵 9 == V → `AlreadyCurrent`（status 的 kind 是 switch、簽署者是自己） | 「已是新密碼」 | — | T-S7 |
| C、第一台（別台還沒切，可以很久） | 首頁那一列 | 既有的「附近沒有收到其他節點的訊號…」 | 首頁是「有問題」直到下一台切完 | 切完其他台 | 真機 D1 的觀察；句子偏重，§19 |
| X | 清單頁 | 每次按都得到同一句 | `OtherPending` | 離開再入網 | T-S2 |
| **隊員不能送**（App 的持續狀態，到隊員路徑的設計做完為止） | 匯入更新包成功的句子（`bridge rekey.rs:426`「…再到狀態頁按『把新密碼送給節點』」） | 照舊顯示；隊員照做會得到 `MemberCannot` | 兩句話前後不一致（已知，§19-2） | 隊員路徑的設計 | T-M1：按下去得到 `MemberCannot`、沒有任何 update 送出 |
| 隊員不能送 | 隊員節點頁的提示卡（`bridge rekey.rs:479` `update_hint_of`，出「把新密碼送給節點」按鈕）、8.5 頁（`join_pages.dart:566, 763-776`） | 按鈕照舊在；按下去得到 `MemberCannot` 與既有的 `kMemberRekeyRule` | 同上 | 同上 | T-M1 |
| 隊員不能送 | 隊員入網後自動送（`net_run.dart:321-337`，只在節點已是成員而落後時） | 「已加入，新密碼沒有送出」＋`MemberCannot` 的句子 | 知道這台還在舊密碼 | 同上 | T-M2（Dart） |
| 隊員不能送 | 隊長端的句子（`bridge rekey.rs:171, 239`「他們用自己的 App 匯入，他們的節點才會換」） | 照舊顯示；在 v2.0 節點上不成立 | 隊長以為隊員能自己換（已知，§19-2） | 同上 | 沒有測試：這個 PR 不改這兩句 |

### 中斷表

一次「送出」寫節點兩次（update、switch）。App 端不寫任何東西，所以 App 被訊號結束（Android 回收行程、使用者滑掉、來電把 BLE 搶走）與斷電的效果相同：連線斷了。App 沒有鎖檔、暫存檔、子行程、掛載；BLE 的 lease 由 `OpSession` 在結束時歸還（既有）。

| 在哪一步之後中斷（App 被關／訊號／連線斷／節點斷電） | 留下什麼 | 下一次按「送出」 |
|---|---|---|
| info 之後、簽章之後 | 什麼都沒有（簽章只在記憶體） | 從頭 |
| update 送出、沒收到回答 | A 或 B | update 冪等：兩種都得到 Ok，接著送 switch |
| update 回 Ok 之後、switch 之前 | B | 同上 |
| switch 送出、沒收到回答 | B 或 C | 鍵 9 == V → 照 §3.3；否則重送兩段 |
| 簽 switch 失敗（Keystore 拒絕、使用者取消） | B | `SwitchSignFailed`；再按一次 |
| switch 回 Ok 之後、最後一次 info 之前 | C | 鍵 9 == V → `AlreadyCurrent` |
| 節點在 C 斷電 | 新版本已在 R；開機照它起 | 同上 |

## 10. 跨元件對話（階梯圖）

檔案：`255-app-switch-ladders.mmd`。元件：App、provd、helper；App↔provd 跨 **B5**（BLE，Noise），provd↔helper 跨 **B6**（unix socket）。

| 線 | 上限 | 出處 |
|---|---|---|
| App | 一次一個 lease；登入最長 60 s；info 重讀最多 3 次；status 遇 12 只重問 1 次；每一次寫入之後等回答最長 `joinWait` 360 s（每次寫入重新起算，沒有整體上限；大於 provd 的 330 s）；離開頁面後 lease 420 s 收回 | `app/lib/src/nodelink/node_link.dart:460`；`app/lib/src/nodelink/lease.dart:135-136`；`app/lib/src/flows/owner_console.dart:381-389, 423, 542-549`；`app/lib/member_ui.dart:230`；`lease.dart:80-81, 101` |
| provd | status 每條連線 1 次/秒（否則 12）；一個請求最多 8 個 chunk、65400 B；等 helper 最多 330 s，逾時回 7；全域握手 20 次/分；登入後閒置 300 s | `provd/session.go:941-949, 111-114, 620-621`；`provd/server.go:24, 32, 37` |
| helper | 套用中與試用中，改狀態的請求回 EBusy（在去重之前）；switch 起跑延遲 20 s；status 全域 2 次/秒 | `node/node.go:248-258`；`node/sl3net.go:29`；`node/status.go:32` |

這個流程一次連線只送 5 個請求、最多 1 次 status（擁有者、鍵 9 一開始就等於 V 的那條路），不靠輪詢，所以握手與 status 的頻率上限碰不到；status 那一次可能緊接在 NodeLink 自己的讀取之後（同一條停放的連線），所以遇 12 要等 1 s 重問一次。

| 階梯 | 情況 | 結束時 App 以為 | 節點實際 | 相符？ |
|---|---|---|---|---|
| L1 | 正常 | 這台已換成第 V 版 | 現用 V | 是 |
| L2 | **不回答**（switch 後連線斷） | 「結果不明」；不記「送過」 | B 或 C | 是（App 沒有自己的看法；再按從 info 判斷） |
| L3 | **拒絕**（update 的 5／7；switch 的 7／11／4／10） | 依之後的 info 鍵 9 | 同左 | 是 |
| L4 | **對話中途重開**（節點在 switch 與最後一次 info 之間重開，或 helper 重啟） | 「結果不明」或讀不到 → `Unknown` | C | 是；再按 → `AlreadyCurrent` |
| L5 | **對方有惡意或被接管** | 見下 | — | 殘餘 |

**L5（跨 B5 的惡意對方）**：
- 被接管的節點回格式正確的假回覆：switch 回覆的內容 App 一個鍵都不讀；謊報鍵 9 == V → App 會打勾。這是**既有的殘餘**（一段式也只憑鍵 9），App 不因此改手機的紀錄、不影響別台的列。
- 別的手機重放 switch 物件：節點先驗章、再比 pending；沒有那個 pending 或已切換 → 11（`node/sl3net.go:228-245`）。
- 版本號相同而內容不同的節點：§3.3 的簽署者檢查與它寫明的限制。

## 11. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | v2.0 節點的 `network/update` 只存 pending、不改現用、不重開 | `node/sl3net.go:189-204`；真機 2026-12-12 6c89 log `network/update: version 9 pending (R)` |
| A2 | 同一個物件再送一次是冪等的，鏈從比 pending 舊的版本起算也成立 | `node/sl3net.go:158-178`；`node/sl3_s5_test.go:104-110, 150-168`。注意：套用中與試用槽的 EBusy 在更前面（`node/node.go:248-258`），那時回的是 7 |
| A3 | switch 提交的那一刻現用版本就變了（info 鍵 9 立刻是 V，兩種模式都是） | `node/sl3net.go:247-258` → `rwrite/rwrite.go:253` → `node/readonly.go:195-204` → `provd/server.go:628-652`（每次都問，不是快取）。⚠️ 真機還沒看過 → D1 的第一個檢查 |
| A4 | 節點不提供 pending 的雜湊 | `node/sl3net.go:285-291`；`219-protocol.cddl:331` |
| A5 | App 的 `object_hash` 與節點的 `ObjHash` 同一個算法 | `cose.rs:303-310` 對 `cose/cose.go:86-87`。⚠️ 對 switch 沒驗過 → T-S1 用節點 Go 測試的向量（`node/sl3_s5_test.go:45-63` 的 `switchObj`） |
| A6 | 拒絕的內容是空的，EState／EApply 到 App 是 11 | `provd/session.go:603-618`；`node/sl3_s5_test.go:185-218` |
| A7 | Kotlin 只簽白名單上的 external_aad | `SignAllowList.kt:11, 37, 58-68`；`Keys.kt:109-118` |
| A8 | v2.0 裡一個網路只有一把管理員金鑰 | 建立時 admins 是 `[admin_pub]`（`joinflow.rs:157`）；換版原樣複製鍵 8（`rekey.rs:141-153`）；移除流程要求 admins 恰好是這支手機（`rekey.rs:102-103`）；金鑰在 Keystore 內產生、不可匯出（`Keys.kt:88-98`）；App 不備份、不轉移（`AndroidManifest.xml:29-30`） |
| A9 | status 鍵 10 給擁有者 `{1 result, 2 kind, 3 gen, 4 signer_hash}`，簽署者雜湊是簽 switch 的那把公鑰的 SHA-256 | `node/sl3net.go:246-247, 274-283`。⚠️ 公鑰的編碼（65 B 未壓縮）要用向量對過 → T-S7 |
| A10 | 12-02 用測試工具在兩台真機跑通過兩段（重開模式） | #255 內文 S5 那一項 |
| A12 | App 的 `cose.rs` 還沒有 switch 的 content type 與標籤；`object_hash`／`label_of` 不認得它 | `cose.rs:17-29, 275-285`（要新增 `CT_SWITCH`、`LABEL_SWITCH`） |
| A11 | 假節點（`tests/rekey.rs` 的 `Node`）目前對不認得的請求回 2，沒有 pending | `app/rust/batman-proto/tests/rekey.rs:383-396`。→ 改成兩段式，強制 §3.2 的每個拒絕、同物件冪等、「套用中回 7」；每個數值引用 `sl3net.go`／`session.go` 的行號 |

假節點要多強制兩個真實的行為（第二輪審查）：info 在節點忙或限流時不帶鍵 9／10／11（`provd/server.go:637-641`）；update 逾時回 7 而其實已換。假節點**不強制**的上限：provd 的 status 1 次/秒（另有案例直接讓它回 12，一次與連兩次）、握手頻率（流程不輪詢）。真機 D1／D2 涵蓋。

## 12. DFD／信任邊界

- 碰到的邊界：**B5**（手機↔provd）多一種請求類型由 App 送出（節點端早已接受）；**B6** 不變；**B13**（App 更新通道）不變。
- 碰到的流程（`255-threat-model.md` §5.6）：**F5**「移除節點／人」的後半段（換金鑰）。沒有新的流程編號。
- 新元件：沒有。新的資料：switch 物件（公開、簽過，只在記憶體）。新的簽章用途：隊長金鑰多簽一種標籤。

## 13. STRIDE

（S 冒充、T 竄改、R 否認、I 洩漏、D 阻斷、E 提權）

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| App 送 switch（B5） | 連線是既有的 Noise＋節點身分驗證；switch 由隊長金鑰簽，節點驗章 | payload 被改 → 驗章失敗（4） | 節點 `last_op` 記簽署者雜湊 | switch 物件不含秘密；`pending_hash` 是公開物件的雜湊 | 惡意節點一直回 7 → 那一列說「等一下再按」，不影響別台 | 隊員不能簽，這份設計裡也不轉送 |
| Kotlin 白名單多一個標籤 | — | 只有 external_aad 完全等於新標籤的 Sig_structure 會被簽 | — | — | — | 行程內呼叫者能要到的最多是一個 switch 簽章，比已在白名單上的 netcfg 簽章弱（能簽 netcfg 就能自造 pending 再切） |
| 節點的回覆（B5，回程） | 被接管的節點謊報鍵 9 → 既有殘餘 | switch 回覆的內容不被讀取 | — | — | 不回 → 「結果不明」 | — |
| status 的簽署者檢查 | 被接管的節點可以回任何簽署者 → 檢查對它無效（它本來就能謊報鍵 9） | — | — | 簽署者雜湊是公鑰的雜湊，不是秘密 | status 讀不到 → `Unknown`，不打勾 | — |

## 14. 安全

- **資產**：全隊的 mesh 金鑰（機密性與「被移除的節點真的被擋在外面」）、隊長金鑰的簽章能力、網路可用性。
- **行為者**
  - 遠端攻擊者：沒有新的入口（沒有新的監聽、連接埠、URL）。
  - 本機無特權行程（手機上的別的 App）：碰不到 Keystore 的隊長金鑰（既有的 Keystore 隔離）。
  - 被攻破（被接管）的元件：節點可謊報現用版本（既有殘餘，L5）。隊員的手機在這份設計裡拿不到任何新東西（不轉送 switch）。
  - 實體取得（撿到節點）：停在 B 的節點上有新金鑰——節點端既有的性質。App 的含意：被排除的那一台不在清單頁的「我的節點」裡（既有的 `netPeople(...).isSelf`），不會被送到；隊員的路徑不再送第一段（§3.4），少一種把新金鑰留在節點上的情況。
  - 供應鏈：沒有新的相依套件。
  - 我們自己的錯：最可能的是「顯示已換好但其實沒有」。對策：打勾只來自節點自己回答的現用版本；每一條判斷不出來的路都落在不打勾的結果（§3.2 的表逐列）。
- **攻擊面的變化**：App 多送一種請求；Kotlin 多簽一種標籤。更新包、mnet、任何存下來的格式都不變。
- **權限**：沒有新的權限；簽章仍在 Keystore 內。
- **秘密**：switch 物件與 `pending_hash` 不是秘密，也不進 log。新金鑰的處理路徑不變。
- **打勾的安全含意（第二輪安全審查的 MAJOR）**：同一次連線的那個結果說的是「節點已收下新版本、不會退回」，**不是**「無線電已經換到新金鑰」。一般情況兩者相差約 20 秒到兩分多鐘。少數情況（套用失敗而且退回的重開也沒發生）節點會一直留在舊金鑰上，直到有人把它斷電重開；這時被排除的節點仍和它在同一個 mesh。對策：(1) 句子說實話（§19-1 的建議）；(2) 再按一次「送出」會讀到節點的回報，失敗就顯示「請將節點斷電重開。」而不打勾（§3.3）；(3) 節點頁的狀態句是既有的。
- **隊員的節點**：這一版沒有任何東西讓隊員名下的節點換金鑰；隊長把自己的節點都換完之後，隊員的節點仍和被排除的節點同在舊金鑰的那一群，直到隊員路徑做完或隊長另行處理（§19-2）。這比現況（壞掉的 v2.0：同樣不會換，而且新金鑰還留在節點的 pending 裡）好，比一段式的時代差。
- **失效模式**：fail-secure。算不出 `pending_hash`、簽章失敗、status 讀不到 → 不送第二段或不打勾。
- **負向測試**（每一條拿掉對應的檢查都會變紅）
  - T-N1（Kotlin）：external_aad 是 switch 標籤多一個位元組 → 拒簽；用 OWNER 金鑰簽 switch 標籤 → 拒簽。
  - T-N2：節點對 switch 回 Ok 但鍵 9 沒變 → `NotChanged`，不打勾。
  - T-N3：鍵 9 == V、status 的 kind 是 switch、簽署者不是這一版的管理員 → `NotOurs`，不打勾。
  - T-N4：鍵 9 == V、status 讀不到 → `Unknown`，不打勾。
  - T-N5：update 回 5 → 沒有任何 switch 送出。
  - T-N6：隊員連線、鍵 9 較小 → 沒有任何 update 送出，也沒有任何 `SignAdmin`。
  - T-N7：鍵 9 == V、status 是 switch＋自己的簽署者＋`failed(reboot)` → `SwitchFailed`，不打勾。
  - T-N8：鍵 10 形狀不對 → `Unknown`；kind 是 switch 而簽署者是空的 → `NotOurs`。
  - T-N9：update 回 4、7、11（鍵 9 沒變）→ `got` 裡都沒有 switch。
  - T-N10：switch 之後鍵 9 大於 V、或鍵 10 是別的 net_id → 不打勾。
  - T-N11：被接管的節點在 update 的回覆裡放別的版本 → 簽出去的 switch 仍是手機的 V 與手機自己算的雜湊。

實作 PR 送出前另跑一次 `/security-review`。第一輪安全審查的完整報告在私有 repo（內含尚未修的弱點的細節，依專案規則不公開）。

## 15. 基準文件更新

| 基準 | 這份設計改什麼 | 何時 |
|---|---|---|
| `lifecycle-states.md`（節點狀態圖） | 不改：沒有新的節點狀態或轉移 | — |
| `255-threat-model.md` | 新增：F5 的說明加一句「v2.0 起換金鑰的第二段由隊長的 App 送出」；R35 的殘餘加一句「v2.0 靠單一管理員的前提；多管理員時要由節點提供可比對的內容雜湊」 | 設計凍結時，隨合併設計的 PR |
| `security-architecture.md` | 不改：信任模型與金鑰用途沒有變 | — |
| `254-app-remove-member.md` §3.2 | 加一段：步驟 4 之後在 v2.0 節點上接第二段；隊員路徑改成請離開再入網 | 同上 |
| `255-radio-owner-design-v3.md` | §10b 的表「換 mesh 金鑰」那一列指到本文件；`:106`「C9 重送也帶鍵 8」更正為「不帶」；`:86, :177, :624`「C9 在 applying 之前」更正為「applying 的 EBusy 在前」（`node/node.go:257`） | 同上 |
| `329-pr5-plan.md` R14 | 不改分類；補五個新句子都屬 `failed` | 同上 |
| 階梯圖的基準 | 專案還沒有統一的一份；L1–L5 寫成可以直接併入的形式 | 有基準時併入 |

## 16. 追溯與測試的順序

先寫測試（在現行程式上是紅的），再寫產品程式。Rust 測試在 `app/rust/batman-proto/tests/rekey.rs`，除非另註。

| # | 追溯到 | 測試 | 在現行程式上（負對照） |
|---|---|---|---|
| T-S1 | §3.1、§5.1、A5 | 兩段式假節點（驗章＋比雜湊，用節點 Go 測試的同一組向量）：`got == [info, network/update, info, network/switch, info]`，結果 `Updated` | `NotChanged` |
| T-S2 | §3.2 | update 回 5 → `OtherPending`，`got` 裡沒有 switch | `NotChanged` |
| T-S3 | §3.2 | switch 回 11：鍵 9 == V → `Updated`；沒變 → `NotChanged` | 沒有 switch |
| T-S4 | §3.2 | update 回 7 → `Busy`；switch 回 7：鍵 9 == V → `Updated`，沒變 → `Busy` | `NotChanged` |
| T-S5 | L2 | 併入 T-X4（Rust 的流程本身沒有「連線斷」；要在 bridge 與 Dart 測） | — |
| T-S6 | 中斷表 | 節點已在 B：再送 → update 冪等 → switch → `Updated` | `NotChanged` |
| T-S7 | §3.3、A9 | 節點已在 C：不送改狀態的請求；status kind=switch＋自己的簽署者 → `AlreadyCurrent`；kind 是別的 → `AlreadyCurrent`；沒有鍵 10 → `AlreadyCurrent`；status 回 12 一次再 Ok → `AlreadyCurrent` 且 `waits == 1` | 現行不讀 status |
| T-S8 | §3.1 | switch 的三種 Ok 回覆形狀（就地、重開、去重）＋被接管的大數字 → 都是 `Updated`，沒有任何等待 | 沒有 switch |
| T-S9 | §4b | 一段式假節點（既有的）：update 後鍵 9 == V → `Updated`，`got` 裡沒有 switch | 拿掉 update 與 switch 之間的 info → 紅 |
| T-S10 | §3.2 | switch 回 4 → `AppBug`；回 10 → `Storage` | 沒有 switch |
| T-N1…N11 | §14 | 見 §14 | 各自 |
| T-X1 | §3.2、§5.2 | bridge：每個新 `End` 有句子、以 `[REQ_FAIL]` 開頭、不含十六進位——`every_update_end_has_words_and_no_hex` 的清單是手列的，改成由一個列舉所有 `End` 的函式產生，漏掉會紅；`rekey_texts_are_pinned` 釘住新句子；Dart：每個新句子經 `rekeyEnd` 都是 `failed` | 新的 End 沒進清單 → 紅 |
| T-X4 | §3.2 `sent` 契約 | bridge：一次正常的送出，各步的 `sent == [false, true, false, true, false]`；Dart：假 session 的 `sent` 與真的一致，switch 寫出後連線斷 → `unclear` | 現行：`notSentLine`（「連線失敗，還沒有寫入或送出」） |
| T-X5 | §3.2 | switch 回 Ok 而之後的 info 沒有鍵 9（重讀 3 次）→ `SentUnread`；簽 switch 失敗 → `SwitchSignFailed` 且沒有 switch；update 回 7 而鍵 9 == V（一段式逾時）→ `Updated` | 現行沒有這些分支 |
| T-K1 | §3.5、A7 | Kotlin：Rust 產生的 switch Sig_structure（固定向量）會簽 | 白名單沒有新標籤 → 拒簽 |
| T-M1、T-M2 | §3.4、§9 | 隊員連線：既有檢查在前（`k7: false`、`secrets: None` 的案例結果不變）；通過而鍵 9 較小 → `MemberCannot`，沒有 update；Dart `net_run` 的隊員入網後送 | 現行會送 update |
| T-X2 | §3.6 | `op_state("ok(silent)") == Ok`；其餘不認得的字仍是 `Unknown` | 現行 `Unknown` |
| T-X3 | §4b | Dart `net_run`：入網後自動送，假 session 回「已換成新密碼」→ 列是 OK；回新的失敗句 →「已加入，新密碼沒有換成」 | 既有測試擴充 |
| D1 | 真機 | 6c89（現況：現用 8、pending 9）：按「送出」→ 成功的那一句；之後看節點頁與首頁在切換失敗／成功時各顯示什麼（§0 的論證靠它）；A3：當下 info 的版本是 9；同一個 boot id；約 20 s 後 log `apply switch: published without a reboot` 與回報；這時它沒有鄰居（47ee 還在 8） | 修改前同一步是「沒有換成功，可再試」（2026-12-12 已錄） |
| D2 | 真機 | 47ee（現用 8、沒有 pending）：按「送出」→「已換成新密碼」；兩台互相看得到；兩台都沒重開；首頁回到「2 台都連上」 | — |
| D3 | 真機 | 兩台都換完後各再按一次「送出」→「已是新密碼」（走 §3.3，簽署者是自己） | — |

不在這個 PR、留到失敗注入那一輪的真機：切換提交後 20 s 內拔電；套用失敗退回重開。

## 17. 第一輪審查的處置（v1 → v2）

兩位審查者：A（接縫與生命週期）APPROVE-WITH-CHANGES，4 個 design MAJOR、3 個實作細節 MAJOR、10 個 MINOR；B（安全）APPROVE-WITH-CHANGES，2 個 design MAJOR、3 個 MINOR。兩位都逐條對過原始碼，確認 A1–A7 與回覆形狀、拒絕碼、冪等、上限等主張成立。完整報告在私有 repo。

| 發現 | 處置 |
|---|---|
| A-1 輪詢工作者讓不出連線、會擋住使用者的「送出」 | 拿掉輪詢（§0） |
| A-2 走遠了連不上被當成「卡住」，叫人把正常的節點斷電 | 拿掉輪詢與逾時句；這個流程不再顯示 `stuckLine` |
| A-3 新結果的其他讀者（`send_key`、`net_run`、8.5 頁、`rekeyEnd` 的正規式）沒有列 | 成功仍是既有的兩個句子，讀者不變；五個新句子都屬 `failed`（§3.2、§5.2、T-X1、T-X3） |
| A-4 「換了但無線電沒起來」是死路，圖上兩條箭頭與程式不符 | 這個流程不再顯示 last_op 的結果；圖上那幾個狀態標明屬節點端、不由這個流程顯示 |
| A-5 `ok(silent)` 與沒有 last_op 未定義 | 成敗不看 last_op；`op_state` 另外修（§3.6）；沒有鍵 10 → `AlreadyCurrent`（§3.3） |
| A-6 步驟與測試矛盾（update 與 switch 之間的 info） | 保留那次 info（§5.1-5、T-S1、T-S9） |
| A-7、B-2 同版本重新匯入補不進切換指令；匯入驗章用哪一版的管理員；舊的鍵 11 殘留 | 隊員的路徑移出這份設計（§3.4、§19-2）；這三點是那份設計的必答題 |
| A-8 重開模式的等待比回報短 | 不再等待 |
| A-9 status 可能撞到 1 次/秒 | 遇 12 等 1 s 重問一次（§3.3、T-S7） |
| A-10 上限表漏列；輪詢的握手數 | 表補齊（§10）；沒有輪詢 |
| A-11 A2 的措辭；update 被拒而沒送 switch 的格子 | §11 A2 改寫；§3.2 補列 |
| A-12 去重回覆這條流程碰不到；基準 `:86, :177, :624` 與程式不符 | 回覆內容不讀；§15 列入更正 |
| A-13 kind 的規則、失敗句指名無線電 | 不再有 |
| A-14 負對照不全 | §16 每列都有 |
| A-15 行號過時 | 已更正 |
| A-16 規則句與打勾 | `kRekeyDoneRule` 不改；註明隊員從不打勾（§5.2） |
| A-17 有不是自己送的 pending 時要告警 | update 回 5 的句子帶上「可能是別的管理員送的」（§3.2）；B 狀態在首頁沒有提示，列為已知不足 |
| B-1 版本號相同不代表內容相同 | §3.3 的簽署者檢查＋寫明的限制；v2.0 單一管理員的前提（A8）；節點提供現用雜湊列入 §19 |
| B-3 「switch 物件外流」的說法不準確 | 這份設計不把 switch 放進更新包；留給隊員路徑的設計 |
| B-4 沒問節點回報就打勾的一條路；`ok(silent)` | 打勾的定義改成現用版本（§0 的理由）；`ok(silent)` 見 §3.6 |
| B-5 負向測試測的不是保護本身 | T-N1 改在 Kotlin 測白名單；其餘重寫（§14） |

## 18. 第二輪審查的處置（v2 → v3）

A（接縫與生命週期）：APPROVE-WITH-CHANGES，2 個 design MAJOR、1 個實作細節 MAJOR、9 個 MINOR；結論「重構站得住，沒有把第一輪的問題藏起來」。B（安全）：APPROVE-WITH-CHANGES，1 個 design MAJOR、5 個 MINOR；逐列確認除一條之外沒有任何路徑會在節點沒說「已是新版本」時打勾。完整報告在私有 repo。

| 發現 | 處置 |
|---|---|
| A2-1 MAJOR：「沒有回答 → 結果不明」在真的 bridge 上不成立（`sent` 從不設；假 session 與真的不一致） | §3.2 的 `sent` 契約；T-X4 |
| A2-2 MAJOR：「隊員不能送」是持續的狀態，引導隊員去按的文字與頁面沒有列 | §9 加五列依賴者；這個 PR 不改那些文字（§19-2 請擁有者決定） |
| A2-3：「請離開再重新加入」會把隊員的非主節點留在網外；判斷的位置 | 改成中性的 `MemberCannot`「請找隊長」，放在既有檢查之後（§3.4、T-M1） |
| A2-4 switch 之後 info 讀不到會說「沒有送出」 | `SentUnread`（§3.2、T-X5） |
| A2-5 update 回 5／7 之後仍要讀 info，鍵 9 優先 | §3.2 加一列（T-X5） |
| A2-6 `AppBug` 的代碼寫死 | 帶實際代碼（§3.2、T-S10） |
| A2-7 update 回 5 不只代表別人的 pending | 句子改中性（§3.2） |
| A2-8 等待上限的寫法 | §10 的表更正 |
| A2-9 缺測試的契約列 | T-X4、T-X5、T-K1、T-M1、T-N6 擴充、T-X1 改寫 |
| A2-10 狀態表與中斷表缺列、有誤 | §8、§9 補正 |
| A2-11 對基準 `255-sl3-write-side.md:98, :101` 的落差 | §19 的已知不足寫明 |
| A2-12 `resume()` 只處理 Info；`cose.rs` 沒有 switch 的常數 | A12；實作清單 |
| B2-1 MAJOR：打勾時無線電可能還在舊金鑰；再按一次時讀到失敗卻仍打勾 | §3.3 加 `SwitchFailed`；§14 寫明安全含意；T-N7；句子由擁有者決定（§19-1） |
| B2-2 隊員的節點沒有任何東西強制換金鑰；句子要照 `rejoin` | §14 寫明；句子改中性（§3.4） |
| B2-3 「update 回 Ok ⇒ 內容是手機的」論證不完整；A8 的證據 | §3.3 改寫；A8 補四項證據 |
| B2-4 status 鍵 10 形狀不對時未定義 | §3.3 加一列；T-N8 |
| B2-5 負向測試的缺口 | T-N7…N11 |
| B2-6 公開文件把一個檢查的限制寫得太細 | §3.3 的限制段縮成一句，細節在私有紀錄；§15 對 threat model 的更新同樣處理 |

## 19. 待決與已知不足

**擁有者的決定（2026-12-12，原話「1a, 2a」）**

1. **成功那一句說實話（1a）**：同一次連線送完兩段、節點的現用版本已是手機的版本 →「節點 …XXXX 已收下新密碼，約半分鐘後換過去」，打勾；規則句補「一分鐘後再按一次確認」。再按一次顯示「已是新密碼」，或節點回報失敗時「請將節點斷電重開。」。（沒選的 1b：沿用「已換成新密碼」。）
2. **隊員的節點：下一步就寫隊員路徑的設計（2a）**。這個 PR 不動那五處叫隊員去按「送出」的既有文字（§9）；隊員按下去得到 `MemberCannot`。隊員路徑的設計要回答的事在私有的審查紀錄裡。（沒選的 2b：這次順便改五處文字；2c：v2.0 不做隊員路徑。）

**已知不足**

- 換金鑰途中，已切的那台在首頁顯示既有的「附近沒有收到其他節點的訊號…請找維修人員」，對這個情境偏重。　→ **已處理（擁有者 2026-12-13 定的縮小範圍，同日真機測試後擴大到全網）**：從這支手機第一次讓某個網路的節點收下切換起，到它最後一次切換後 30 分鐘（`UiState.rekeySettleS`）為止，這個網路**每一台**節點「沒有連上其他節點」的判定都改說「正在換新密碼 — 全部節點都換好之後才會連上」、黃色——已切的與還沒切的都一樣，因為新舊金鑰的節點彼此連不上。每切一台就重新計時，所以長短跟著隊長在節點間走的時間，而不是固定的一段。其他判定（電台關、沒金鑰、故障、靜默、要斷電重開）照舊；換之前讀到的判定照原句。只在記憶體、只有送出切換的那支手機知道；不加輪詢、不加彙總列（§0 的「不做」不變）；8.4 多一列通往全隊狀態頁。
  - 為什麼是「最後一次切換後 30 分鐘」而不是「全部連回來就結束」：節點不回報自己的金鑰版本，手機看不出還有哪台沒切；一台還沒切的節點在別台剛切時，其鄰居紀錄可以再留約 4 分鐘（2026-12-13 真機：6c89 在 47ee 切走後 23:54:56 → 23:58:17 才清掉），「看起來都連著」會讓提示提早結束。
  - 這樣做的代價（開 PR 前的審查，2026-12-13；同日擴大後重寫）：①換金鑰最可能的真故障——某台換到不同的金鑰——在節點上的判定也正是「沒有連上其他節點」，最後一次切換後 30 分鐘內在這支手機上會被說成黃色句子；有界：30 分鐘、只限這個網路、首頁的警示句仍優先、全隊狀態頁不受影響。②App 重開後提示消失，回到節點自己的句子（安全的方向：說得重，不是說得輕）。③重開倒數的寬限固定用 20 秒（節點現在回 20），節點回更大的值時鎖會提早打開（安全的方向）。④送出途中租約被收回，即使節點收下了也不會有這句與倒數（回到節點自己的句子）。
- 基準 `255-sl3-write-side.md:98` 要的「已切換／還沒到」清單：目前就是清單頁每一列的結果，只在記憶體，離開頁面就沒了。
- 基準 `255-sl3-write-side.md:101` 要的「有不是我送的 pending 時告警」：只有按「送出」撞到拒絕時才有；停在 B 或 X 的節點在首頁與節點頁沒有提示。
- 節點走重開模式時，切換後會自己重開；首頁這段時間顯示的是「正在找節點…」而不是「重開中，約 N 秒後回來」。　→ **已處理**：切換的回覆帶鍵 5 時，流程把「幾秒後回來」（鍵 5＋鍵 6，各有上限）交給頁面倒數（`SendUpdate::switch_away_s`，電台單一管理設計 §10b）。送出的**結果**仍然只看節點自己的現用版本（§5.1、T-S8 不變），回覆的這兩個鍵只用來顯示。
- §3.3 的簽署者檢查有已知的限制（v2.0 靠單一管理員的前提）。
- 被接管的節點可以謊報已換（既有殘餘）。
- A3、A5、A9 還沒有真機／向量的證據，排在測試的第一批。
- 隊長金鑰一次送出要簽兩次；若 Keystore 每次簽章都要使用者驗證，第二次提示的等待時間要在 D1 量。
