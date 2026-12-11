# #255 SL-3 寫入端設計（v6，2026-12-01 凍結）

本文是 `255-state-layout.md` 的 SL-3 部分（PR 3）。過程紀錄（prior art 原始調查、五輪雙審查、停止規則報告、專利比對、上機紀錄）由維護者保管；本文保留設計本身、決定與其依據的公開程式位置。

v5 → v6（凍結）：第 5 輪 A REJECT（2 design MAJOR）、B APPROVE-WITH-CHANGES（1 design MAJOR）（維護者保管的紀錄）、（維護者保管的紀錄）。使用者 12-01：OTA 試用中的「關」改回 `EBusy`（選項 a），不再送審。兩個 design MAJOR 的處置：OTA 試用 × 關 → 使用者選 (a)，C3 的 OTA 路徑消失；C10（內部錯誤上鎖時收擁有者的關）→ **拿掉**（前提與程式不符，`converge.go:39` 的 `internal` 也涵蓋讀取子程序當掉 / 逾時；拿掉後沒有未審的設計規則，開機上鎖改列重新佈建的殘餘）。design MINOR 照審查修正寫入本文；implementation detail 進 （維護者保管的紀錄）（每項附測試）。只剩 implementation detail → 依規則凍結。

（v4 → v5：第 4 輪 A REJECT（3 design MAJOR）、B APPROVE-WITH-CHANGES（1 design MAJOR）（維護者保管的紀錄）、（維護者保管的紀錄），處置見 §15。結構不變（停止規則後使用者同意的：沒有自動退回；pending 只能被延伸；v2.0 沒有經 mesh 的管理路徑）。本版的技術決定（使用者 12-01「繼續」）：v2.0 的換金鑰一次到場送兩段（協定保留兩段給 #116）；~~OTA 試用中的「關」只在執行中生效~~（v6 改回 `EBusy`）。）
背景：v3.0 之前不 release、不真部署（使用者 12-01）；設計涵蓋將來的狀態，實作只做必要的最小部分。

範圍：#255 ②。基準（凍結；對它的修訂只在 §14）：`docs/design/255-state-layout.md`（feat/255-pr2 4390afb）；`security-architecture.md`（main）§4、§5 I-1..I-13、§10 O-5、§16；`255-threat-model.md` v2.2；`219-field-provisioning.md` §6.5–6.6。

## 0. Prior art
| 機制 | 跟隨的做法 | 差異與理由 | 來源 |
|---|---|---|---|
| R 提交 | 不可變世代＋指標 rename＋上一代比對（git ref CAS） | — | （維護者保管的紀錄） |
| 開 / 改的生效 | 寫進持久設定 → 開機時套用（Ignition / Fedora CoreOS「只在開機套用，要改就重新佈建」）→ 回報；提交前先試算（Terraform plan、我們 converge 的「再計畫一次」） | 不做自動退回：業界的試用退回（Junos commit confirmed、OpenWrt rpcd、NetworkManager checkpoint、netplan try）都為了「變更可能切斷管理路徑」；v2.0 的管理路徑是 BLE 與本機 AP 的 8095（`batman-http.nft:20-25`），沒有經 mesh 的遠端改設定。開機套用失敗時的恢復＝Ignition 的「重新佈建」，加一條窄路（§4：內部錯誤上鎖時仍收擁有者的關） | （維護者保管的紀錄） §3、（維護者保管的紀錄） P1/P3、（維護者保管的紀錄） Q3 |
| 換 mesh 金鑰 | 先發下一把、再切換（P25、TETRA、Link 16、Wi-Fi GTK、BT Mesh KRP） | 單一 SAE 密碼不能新舊並存（`mesh_rsn.c:185, 201, 605`）；沒有可信時鐘 → 指令觸發；prior art 假設單一權威，我們的管理員集合含被移除者 → 殘餘歸 O-5 | （維護者保管的紀錄） |
| 維護模式 | 預設關、認證後打開、用完關（航空維護開關、UNECE R156 7.2.2、Android device-owner、Mender / kured 鎖逾時） | 開啟＝主人簽章請求，v2.0 只在現場 | （維護者保管的紀錄） |
| helper / root 通道 | 固定訊息表＋核心給的呼叫者身分（OpenSSH privsep、ubusd SO_PEERCRED） | 拿不到 peer cred 就拒絕 | （維護者保管的紀錄） |

**設計約束**（專利調查與工程比對由維護者保管；freedom-to-operate 由擁有者與律師判斷）：
1. `network.update` 與 `network.switch` 不帶時間、延遲或倒數；切換由指令觸發；重開延遲是節點常數。
2. SL-3 沒有自動退回設定的機制。
3. 維護模式不加虛擬化 guest OS 的韌體保護層；OTA manifest 不放傳輸方式優先序與回呼 URL；24 h 自動結束保留。

## 1. 現況（reality check；四輪審查補充的都已核對）
- 閘門依動詞名（`stateChanging`，`node.go:254-255`；試用槽 `EBusy`，`:265-267`；非 valid 拒絕所有改狀態動詞，`:268-276`）；`network/update` 在 p5 核對前派出（`:797-799`、`:812-823`）。
- provd 角色（`provd/session.go:29-34, 76-81`）：RoleAnon、RoleCandidate、RoleOwner、RoleMember、RoleReacquire。
- 8095 只收本機 AP 進來的封包（`batman-http.nft:20-25`）；經 mesh 分發是 #116。
- `ckeys` 在開機計畫時會拒絕「成員卻沒有 mesh 介面」等狀況（`ckeys/uci.go:250`）。
- 頻道 / txpower 不經 `settings.set`（`settingsset.go:105`）；國碼只在非成員時（`:126-128`）；`Cfg.valid()` 要求 country / channel 存在（`authcfg.go:127-132`）。
- `Commit` 在提交點之後的回收可能回錯（`commit.go:207-217`）。
- openmanetd 以 chpasswd 寫 shadow（47ee 上的唯讀檢查，維護者保管）。
- `batman-slot power_ok()`（`batman-slot:301-326`）是內部函式，沒有子命令。
- 基準裡依賴 `/v2/wtxn` 的地方：§2 表、§3 格式、§7 OTA 閘門、§8 reset 自查、§13 N13、§14 v1 `.txn` 那一條、§15 PR 3 範圍。
- 47ee：重開到 ssh 回來 82 s（47ee 實測紀錄，維護者保管）。

## 2. 資料歸屬（R 欄位；auth.cbor / cfg.cbor 檔內 schema = **2**）
| 欄位 | 放在 | 理由 |
|---|---|---|
| record（成員、管理員、網路設定與版本、owners、ClaimedCounter、AdvOwnerKey、RadioManaged、Left、SSHKeysAdded） | auth | 網路衍生、含秘密 |
| `pending = {netcfg, secRaw(封存值), version, net_id, obj_hash, signer_hash}` | auth | 兩段式第一段 |
| mesh key / id、頻道、國碼（成員） | 由 record 推導 | 一個來源 |
| emcon、root 雜湊、ssh 公鑰、hostkeys、延續類、AP 密碼 | auth | — |
| `last_op = {op, kind, result, gen, signer_hash, commit_boot_id}` | auth | 重開後回報 |
| `last_maint = {event, how, signer_hash}` | auth | 維護模式稽核（與 last_op 分開） |
| AP ssid / encryption、txpower、**非成員時用的國碼與頻道**（永遠存在） | cfg | 節點本地、非秘密；入網、離網都不寫 cfg |
- `kind` ∈ claim / join / leave / silence-enter / silence-exit / switch / settings / owner / ssh / root；`result` ∈ pending / ok / ok(silent) / failed(<原因>) / isolated / superseded / storage-ro。
- schema 從 1 升到 2：build 46 等 bench 映像寫的 schema 1 世代讀到時判 `ErrSchemaTooNew` 以外的明確結果（新映像遇 schema 1 → F5 broken，bench 重新佈建）；舊映像遇 schema 2 → `ErrSchemaTooNew` → F5 太新（基準 §11 的路徑），不是「讀錯」。R 格式 n 維持 1。
- 沒有 wtxn、SL-3 不設 lkg；T8 收尾刪 `lkg` 並回收全部 `gen-*`。txpower 正規化 `^(0|[1-9][0-9]{0,3})$`。`SSHKeysAdded` 與 auth.ssh 同一次提交；v1 `Generation` 不再用。

## 3. 寫入的共同規則
- **C1 判斷依據**：helper 啟動時在 `helper.flock` 下讀磁碟 HEAD 進記憶體（`persisted`），再疊上 RUNDIR `unpersisted.cbor`（見 C3）得到**有效狀態**；所有判斷用有效狀態；匿名請求不觸發 p5 掛載。每次 `Commit` 回錯（含提交點之後的回收錯誤，`commit.go:207-217`）→ 重新從磁碟讀 HEAD。
- **C2 上一代比對**：`rstore.Commit(root, base, a, c)`，`base` = 記憶體裡 `persisted` 的 HEAD 第 2 行；≠ 磁碟 → `ErrStale`。讀 → 算 → 提交在同一次 `helper.flock` 內。新內容由 `persisted` 計算，再疊上 `unpersisted` 裡仍有效的關（見 C3），所以一次成功的提交會把之前沒寫進去的關也寫進 R。
- **C3 未持久的關**（只在 p5 唯讀時；OTA 試用中的關回 `EBusy`，見 C7）：關照做在執行中（電台、shadow、authorized_keys、dropbear 連線），並寫進 RUNDIR `unpersisted.cbor`（helper 擁有、root 0600、在 0700 的 RUNDIR）；helper respawn 時讀回 → 有效狀態仍是「已關」；回 `persisted=false`。重開機 RUNDIR 清空 → 回到 R 的內容（app 已被告知「只維持到下次重開」）。之後任何一次成功提交會把它寫進 R（C2），然後從 `unpersisted.cbor` 移除。`unpersisted.cbor` 解不開 → 記錄、刪掉該檔、這次開機**只**做「進入靜默」（電台關、執行中，不寫 R；不改擁有者與金鑰），app 顯示需要現場處理。
- **C4 提交前試算**：每個要重開的開 / 改，提交前用同一份 `ckeys.Compute` 對新的 auth / cfg 算一次開機計畫；算不過（例如成員卻沒有 mesh 介面，`ckeys/uci.go:250`）→ `EState{plan}`、不提交。
- **C5 寫不進 p5**：開 / 改先檢查 → `EStorage`、不生效、不重開（在 C6 之前判斷，寫不進的請求不會留下 pending）。關 → C3。
- **C6 排定重開**：`helper.flock` 後呼叫 `batman-slot reboot committed`；失敗 → 10 s 後重試一次；仍失敗 → `last_op.result = failed(reboot)`（變更已在 R，下一次任何原因的開機生效），清排定標記，不擋後續請求。 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 執行中模式：提交時以 `Change.Delay`（起跑延遲＋T_WIN 120 s）上膛；公布前延長一次（T_JUDGE 210 s）；回報寫成即解除；失敗即擊發（之後同本條）。
- **C7 一次一個要重開的變更**：`last_op.result = pending` 且還沒重開、OTA 已 arm（tryboot armed 或 `otaBusy()`）→ 開 / 改回 `EBusy{retry_after}`；**OTA 試用中 → 開、改、關、存待生效全部 `EBusy{retry_after}`**（現有 `node.go:265-267`；使用者 12-01 選 a：OTA 只在維護模式、在基地做，試用 1–10 分鐘內不需要靜默或撤銷）。其餘時候關永遠可以（p5 唯讀時走 C3）。
- **C8 分類依信封類型**；新請求類型列進 `stateChanging`、`otaBusy` 檢查、provd socket allowlist（N12）與角色表：`network/switch` → RoleOwner、RoleMember（可轉送物件，驗章在 helper）；`silence/*`、`maint/*` → RoleOwner。
- **C9 冪等（範圍）**：授權通過之後才判斷。只對「會排定重開」的請求（認領、入網、`settings.set`、`silence.exit`、`network.switch`）與第一段 `network.update`：`op` = body 雜湊（owner-op 用 `proto.ArgsHash(body)`；`network.*` 用物件雜湊）；`op == last_op.op` 且 `result = pending` → 回目前狀態（不含任何密碼）、不重做。結果已定後再送同一請求 = 重試。`root_password.reset`、`claim.replay`、關類不去重。
- ~~C10~~（v6 拿掉，見開頭）。

## 4. 動詞分類
| 類 | 請求 | 生效 | 失敗時 |
|---|---|---|---|
| **關**（除 OTA 試用中外永遠允許；p5 唯讀走 C3） | `network.leave`、`silence.enter`、`owner.remove`、`ssh_keys.set` 中被移除的公鑰、`root_password.reset`、`claim.replay` | 執行中先改，再提交 R；回覆在 R 之後，帶 `persisted` | C3 |
| **開 / 改，要重開，回報** | `claim.verify`、`net.apply`（`network/join`，只限非成員）、`silence.exit`、`network.switch`、`settings.set`（AP ssid / encryption / 密碼、非成員國碼） | C4 試算 → 提交 → 重開 → §5 回報 | 不退回；`failed(<原因>)`；補救＝重試或關類；開機上鎖 → 重新佈建（殘餘） |
| **開，不重開** | `owner.add`、`ssh_keys.set` 新增的公鑰 | 提交 → helper 寫 authorized_keys（§7） | 提交失敗 `EStorage`；寫檔失敗 → 保留舊檔、回報、下次 S11 |
| **存待生效** | `net.apply` + `network/update` | §6 第 1 點 | — |
| **維護模式** | `maint.enter`、`maint.exit` | §10 | — |
| **時間（不改 R、不重開）**（#174 v5 D5） | `time.set` | 執行中寫 RTC、系統時鐘、下限（`--force`）、V8；第一次成功時建 p6 `state/time-phone-set` 並關 NTP | 拒絕時不寫；RTC 寫失敗照設系統時鐘並回報 `rtc=failed` |
| **不改 R** | `diag.bundle`、`bulk.*`、`status.get`、`psks.get`、`nonce`、`info.*`、`sign.*` | — | 任何時候 |
| **OTA** | `update.prepare` / `update.apply` | 只在維護模式中 | — |
- 授權（R116）：關、開、cfg、維護模式、時間（`time.set`，#174）= owner-op（I-1）；`network.update` = 版本鏈（I-2）；`network.switch` = pending 版本的管理員簽。`silence.exit` 必須是新鮮 owner-op；可轉送的 `network.*` 提交時複製 HEAD 的 emcon（R90、Q31：可重放的 switch 不能讓靜默中的節點發射）。速率沿用 provd bucket（`status.go:281`）。
- 認領、`root_password.reset`、`claim.replay`：回覆帶新密碼；提交成功、寫 shadow 失敗 → 仍回新密碼。
- 移除公鑰、`owner.remove`、`root_password.reset`、`claim.replay`：結束所有 root 的 dropbear 連線子程序（pidfd；`/proc/<pid>/exe` 是 dropbear、父程序是 dropbear 主程序、uid 0）；不解析日誌。

## 5. 開 / 改的生效與回報
1. **提交**（鎖內）：C4 試算 → 新內容 ＋ `last_op = {op, kind, result: pending, commit_boot_id: 這次開機}` → 排定重開（C6）→ 回覆 `{op, reboot_in_s, expected_down_s = 150}`。 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 執行中模式的回覆是 `{op, expected_down_s, 8: apply_max_s}`、不帶 `reboot_in_s`；接著由 helper 的套用者在同一次開機套用並回報（設計 v3 §5）。
2. **開機**：S11 照 HEAD 套用（基準不變）。
3. **S89 helper**：
| 條件 | 意義 | 動作 |
|---|---|---|
| `result ≠ pending` | 沒有待回報 | — |
| `pending` 且 `commit_boot_id == 這次開機` | 提交後還沒重開（helper respawn） | 補排定重開 |
| `pending`，boot_id 不同，OTA 試用中 | I-4 | 不判、不寫；OTA 結束後的下次開機再判 |
| `pending`，boot_id 不同 | 套用後的開機 | 監看 120 s（helper respawn → 重新開始監看，冪等）→ 鎖內提交結果 |
- **ok 的條件**（只決定回報，不觸發動作，與環境無關）：RUNDIR `converged` 記的世代 == HEAD 世代（S11 對這一代套用成功）**且**——認領：閘門放行的服務在跑；入網、結束靜默、切換：`meshjoin_radio_up`（鄰居只決定 ok 或 isolated）；AP：AP 介面在空中（`BulkSys.AP()`，`bulk.go:24-25`）；非成員國碼：各 radio up。
- **superseded**：回報時 HEAD 世代 > `last_op.gen` 且之後的提交改到同一個欄位（例如 pending 期間的「關」）→ `superseded`。 **〔2026-12-11 核對：這一條沒有實作——`helper/sl3.go:48` 在 HEAD 世代 ≠ 工作副本世代時回 `failed(converge)`。列在 #255 的清單。〕**
- 寫不進 p5 → 結果只進 RUNDIR 與開機紀錄（`storage-ro`）。
- 斷電在任何一步：提交點前 = 沒做；之後 = 下次開機照上表判。
- **套用後當機迴圈 / 開機上鎖**：已接受的殘餘：重新佈建（換卡或重刷），同 Ignition；C4 試算讓這種情況只剩「算得過、開機才失敗」（驅動、硬體）。v3.0 前不部署，bench 重刷即可。

## 6. 換 mesh 金鑰（兩段式協定；v2.0 一次到場送完）
1. **存待生效**：以有效狀態的 record 驗版本鏈（I-2）。**沒有 pending** → 物件須接在現用版本後；**已有 pending** → 物件須接在 pending 後：`prev_hash == pending.obj_hash` 且 `version == pending.version + 1`、由 pending 的管理員簽；一條經過 pending 的鏈（以 pending 為前綴）也接受；同物件重送 → 冪等。不能從現用版本另起分叉取代 pending。通過 → 提交 `auth.pending`。不改現用網路、不重開。
2. **切換** `network.switch`：COSE content type `batman/network-switch`，payload `{net_id, version, pending_hash}`，由 pending netcfg 的管理員簽；**先驗章**，通過後才比雜湊：相符 → 鎖內提交（record 換成 pending、清 pending、複製 emcon、`last_op=pending`）→ 固定延遲 `switch_delay_s`（節點常數 20 s）→ 排定重開 → §5 回報；不符 → `EState{pending_hash}`；沒有 pending → `EState`。
3. **v2.0 流程**：管理員 / 成員拿手機逐台到現場（BLE 或該台 AP），**同一次到場送第 1 段再送第 2 段**；app 顯示「已切換 / 還沒到」清單（R61）。切換途中已切與未切是兩群，直到最後一台（與 v1.6 一段式相同）。經 mesh 分發（兩段分開送、由遠到近）屬 #116，協定已支援。
4. 沒有自動切換、沒有退回；切換後找不到新金鑰鄰居 → `isolated`。
5. 靜默 × 切換：照切換、emcon 保持，`ok(silent)`。
6. **可見性**：`status.get` 帶出 pending 的 `{version, signer_hash}`；app 在「有 pending 但不是我送的」時告警（被移除的管理員可能在還被信任時先埋了 pending，審查 B 第 4 輪 m7）。
7. **殘餘（R35 在 v2.0 未達，歸 O-5 / v2.5 #52）**：現用版本的管理員集合含被移除的管理員；他若先把自己簽的 v+1′ 送到某台（v2.0 要人在現場），該台跟他走，合法管理員的 switch 在那台被拒、看得到對方的 pending；恢復＝主人在現場 `network.leave` 再入網。被移除的管理員在還被信任時先埋的 pending 也是同一類（第 6 點讓它可見）。

## 7. 運作中套用存取類（基準 §6 / §9 修訂 1）
- 只寫兩個檔：`/etc/shadow` 的 root 欄、root 的 `authorized_keys`；從**有效狀態**（C1，含 C3 的未持久的關）直接算，不讀 RUNDIR 工作副本、不呼叫 `keyAppliers.apply`、不碰 uci / wireless；`helper.flock`；tmp → fsync → rename。所以 p5 唯讀時被移除的公鑰也立刻失效。
- openmanetd 改密碼 / 精靈設密碼在 #255 映像回 `FailedPrecondition`；LuCI 與 `passwd` 只有 root（S-A）；rootfs lint 加「寫 `/etc/shadow` 的程式」清單。

## 8. 回報
- `last_op` 在 R；helper 由有效狀態帶進 `status.get`。**RoleOwner** 看得到 `last_op` 全部、pending 摘要（§6 第 6 點）、`last_maint`、維護模式；**RoleMember** 只看得到 `last_op.result` 與「有 / 沒有 pending」，不含任何 signer_hash（R125、F12）。pending 的可見性仍可被被入侵的 provd 藏起來（R60 殘餘）。
- `isolated`：joinwatch RUNDIR 檔（只信這次開機的）；不讀 p6 `join.log`。
- R60（新鮮證明推導回報）：provd 終結 Noise（B5），看得到明文、可偽造回覆；v2.0 不解決，追溯表 R60 對開類、換金鑰、關的回覆、開類失敗不退回都標「未達」。

## 9. root 通道
`helper-root.sock` 在 root 0700 的 RUNDIR、不掛進容器；0600；SO_PEERCRED uid 0（拿不到 → 拒絕）；SEQPACKET ≤ 4 KiB、CBOR v1；未知訊息 → 斷線（N38）。
| 訊息 | 呼叫者 | 回傳 | 寫 R |
|---|---|---|---|
| ~~`get-verdict`~~ | — | **S6 實作時拿掉（2026-12-02，`s6-maint-study.md` G8）**：halow-status 與 batman-autocommit 已讀 converge 的 `$RUNDIR/verdict`（SL-2），OTA 試用有 `batman-slot is-trial`；剩下的「有 pending」正是 R46 的匿名外流。root 通道只有 `ota-gate`，其餘訊息斷線 | — |
| `ota-gate` | batman-slot（node_checks、arm 前） | 准 / 不准 OTA 與原因：valid、在維護模式、沒有 pending 的 `last_op`、`batman-slot power-ok` 通過 | 否 |
- 讀記憶體，不掛 p5、不拿 `n.mu`。uid 分不出呼叫者，所以兩則訊息的回傳本身就只含該給的資訊。helper 不在或 respawn 中 → batman-slot fail-closed（不准 OTA）；helper 當機迴圈 → 無法 OTA，只能換卡或重刷（運維手冊）。
- `batman-slot` 加子命令 `power-ok`（包既有的 `power_ok()`，`batman-slot:301-326`），helper 與 `ota-gate` 都呼叫它。
- S6 實作（2026-12-02）：batman-slot 的 `node_checks` 先問 `batman-provhelper --ota-gate`（rc 0 准；其他含 helper 不在一律 rc 19 → 理由 26），再跑 `power_ok`（rc 20 → 理由 27）；sysupgrade 的 stage 2（ramfs，沒有 helper）只讀 stage 1 寫的 `$RUNDIR/ota-gate.rc`（≤ 600 s）；`allow-no-maint` 只在 bench rom 有效（I8）。§11 的「OTA 閘門用 `ota-gate`」提前到 S6：v1 的 p5 新鮮度閘門在 R 上永遠判 stale（47ee 實測 rc 12），`node_checks` 不再呼叫它。
- 拿掉 `setkey-persist`、`join-proof`、`ota-precheck`（`upgradeSave` 是 helper 程序內 v1.6 的 p5 補存，`main.go` 內部，不經 root 通道；SL-3 移除這條 p5 補存）。`halow-setkey --save` 在 #255 映像拒絕；提示字串改指向 app。

## 10. 維護模式
- **進入** `maint.enter`：owner-op（I-1，綁節點身分、nonce 防重放）；v2.0 只在現場（BLE / 本機 AP）。條件：判定 valid、`last_op` 不是 pending、`batman-slot power-ok` 通過。
- **狀態**：RUNDIR `maint = {since_uptime, last_ota_req_uptime, signer_hash}`（root 0600）；稽核進 R 的 `last_maint`（進入是一次提交；p5 唯讀 → `maint.enter` 回 `EStorage`，不進維護模式）。因重開而結束的不另寫紀錄：`status.get` 在 `last_maint.event = enter` 而 RUNDIR 沒有維護狀態時顯示「已因重開結束」。
- **結束**：任何重開（OTA 自己的重開：`update.apply` 在重開前提交 `last_maint = ota-reboot`）；`maint.exit`；開啟它的擁有者被 `owner.remove`；距最後一個**擁有者簽章的** OTA 請求（`update.prepare` / `update.apply`）24 h（uptime）——provd 轉來的上傳本身不算（不可信）。
- **只在維護模式中**：`update.prepare`、`update.apply`；套用前再跑一次 `power-ok`。
- **OTA 試用開機**：維護模式已隨重開結束；所有改 R 的請求 `EBusy`（含關）；§5 回報延後（I-4 不變）。
- **稽核位置**：R 的 `last_maint`（含 signer_hash）；p6 `boot-reasons.log`、kmsg 只寫「維護模式 開 / 關、原因」，不寫金鑰 id；helper 的 syslog 也不寫金鑰 id、signer_hash 或 pending 雜湊（診斷包的內容規則見維護者紀錄）。`status.get` 帶維護模式與韌體年齡。R119、R124：維護模式「誰開、何時關」記在 R，部分達成（沒有不可竄改的稽核鏈，S-A 可改）。
- 與 FM「維修模式」（v2.3）無關。

## 11. 外部寫入者改道
照 `pr3-plan.md` B6，加上：`batman-config-save` 所有寫入模式移除；`upgradeSave` 的 v1.6 p5 補存移除；`halow-setkey --save` 拒絕；openmanetd 改密碼拒絕；batman-slot 的 OTA 閘門用 `ota-gate`。v1 `.txn`：#255 映像不回放、不再讓 OTA 閘門看它；T8 收尾一併刪除。rootfs lint：除 helper 外沒有檔案以讀寫掛載 p5（N39）；寫 shadow 的程式清單。

**S7 實作（2026-12-02）**——照上面做完，另外實作時定下的（都在原設計範圍內，不是新機制）：
- **檔案節點的身分放進 R**（設計 v7 §3「p5:/v2/identity/ 檔案節點：第一次開機寫一次」）：以前新槽的 overlay 身分只靠 v1 開機協調與 96 從 p5 根目錄的 v1 `identity/` 還原；這些拿掉後改成 R 的 `/v2/identity/file/`（keystore 的檔案與 sha256 清單，整個目錄一次 rename 寫入、寫一次、不覆蓋），helper 每次啟動先用 R 的那份蓋回 overlay 再載入。只有在新卡（HEAD factory、沒有 `node_id`、已提交的槽、不在恢復出廠中）才產生；R 只有 `node_id`（S7 以前的 R）時只接受 DeviceID 相同的 overlay 身分；其他情況不產生、helper 不服務。試用槽不寫 R（I-4）。
- **唯讀動詞改讀 R**：`info.state` / `info.net` / `info.owners`、`adv.id` 與 `status.get` 經 store 的鎖讀 R 的有效紀錄（以前讀 v1 overlay 紀錄，R 認領後沒有人寫它）。R 還沒接上（helper 剛啟動）時，改變狀態的動詞一律 `EState`、要紀錄的唯讀動詞 `EStorage`，只有 `nonce` 回答。
- **p6 `prov-state`**：99zz 拿掉後，第 4、6 欄（判定、mesh_expect）由 helper 依這次開機的 R 判定與 R 紀錄寫入；第 3 欄（第二段的見證）照舊保留、不新建。autocommit 等這次開機的那一行最多 60 秒。
- **`halow-setkey`**：要求持久化的寫入（沒帶 `--no-persist`；P3 的 `--rollback` 模式一向會持久化）回 rc 2、什麼都不改；帶 `--no-persist` 的即時變更照舊，下次開機被 R 蓋回。
- **openmanetd 改密碼**：映像帶 `/usr/sbin/chpasswd`，一律拒絕；openmanetd 先找 chpasswd，所以改密碼頁與設定精靈回 HTTP 500「failed to change password」。⚠️ 與上面寫的 `FailedPrecondition` 不同：改密碼是 openmanetd 的 HTTP handler（只會回 422 / 500），要改 openmanetd 本身才拿得到別的碼。LuCI 與 `passwd` 仍是 root 自己的工具（S-A）。
- **batman-slot**：v1 新鮮度閘門與 #202 `.seeded` 互鎖整段拿掉——#255 新卡的 p5 只有 R、沒有 `.seeded`，OTA 會一律 rc 16。
- **T8 的「刪 lkg / gen-* / v1 `.txn`」不在 S7**：T8（擁有者下令恢復出廠）排在 SL-6，尚未實作，這一條跟著它。

## 12. 擁有權
| 資源 | 寫入者 | 讀者 |
|---|---|---|
| R（含 pending、last_op、last_maint） | helper | helper；S11 converge 唯讀 |
| RUNDIR `unpersisted.cbor` | helper | helper |
| RUNDIR 維護模式 | helper | helper（ota-gate、status.get） |
| shadow root 欄、root authorized_keys | S11 converge；運作中 helper（同一執行檔、`helper.flock`） | dropbear、login |
| helper 的排定重開 | helper，一次一個 | — |
| 其他重開者 | joinwatch AUTOREBOOT、`update.apply`、T8、autocommit watchdog（各自既有）；R 提交原子 | — |

## 12.1 指令 × 欄位
| 欄位 | 秘密 | 網路衍生 | 可退回 | 寫入者 |
|---|---|---|---|---|
| auth.record（含子欄） | Net.Secrets 是 | Net 是 | 否（沒有退回機制） | `claim.verify`、`net.apply`(join)、`network.switch`、`network.leave`、`owner.add/remove`、`ssh_keys.set`、T8 |
| auth.pending | 是（封存值） | 是 | 否 | `net.apply`(update)；switch / leave / T8 清除 |
| auth.emcon | 否 | 否 | 否 | `silence.enter/exit`；`network.*` 複製 |
| auth.root | 雜湊 | 否 | 否 | `claim.verify`、`claim.replay`、`root_password.reset` |
| auth.ssh | 否 | 否 | 否 | `ssh_keys.set` |
| auth.ap_key | 是 | 否 | 否 | `settings.set` AP |
| auth.hostkeys | 是 | 否 | 否 | `claim.verify` |
| auth.cont | 否 | 否 | 否 | B7 延續類（每次開機、限 valid、非 OTA 試用）。**S8 修訂（2026-12-02）**：形狀、寫入條件與檔內 schema 3 見 `255-s8-carried.md` §2、§4 |
| auth.last_op | 否 | 否 | 否 | helper |
| auth.last_maint | 否 | 否 | 否 | helper（`maint.enter/exit`、`update.apply` 重開前、結束原因） |
| cfg.ap（ssid、encryption） | 否 | 否 | 否 | `settings.set` AP |
| cfg.txpower | 否 | 否 | 否 | 目前沒有動詞；正規化 |
| cfg.country / cfg.channel（非成員時用） | 否 | 否 | 否 | `settings.set` 國碼（非成員）；入網、離網不寫 |
| RUNDIR `unpersisted.cbor` | 否 | 否 | — | helper（C3） |
- 每欄只有 helper 寫。

## 12.2 功能 × 功能
| A × B | 結果 |
|---|---|
| 任務中（非維護模式）× OTA | 拒絕 |
| OTA 試用 × 開 / 改 / 存待生效 / §5 回報 / B7 | `EBusy` / 延後（I-4） |
| OTA 試用 × 關 | `EBusy`（使用者 12-01 選 a） |
| OTA 已 arm × 開 / 改 | `EBusy`（arm 時 `reboot committed` 退成 plain reboot，`batman-slot:1035`） |
| 維護模式 × `owner.remove`（開啟者） | 結束維護模式 |
| `last_op` pending × 開 / 改 | `EBusy{retry_after}` |
| `last_op` pending × 關 | 允許；回報時 `superseded`（若改到同一欄位） **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 執行中交易進行期間回 `EBusy`；公布後允許 |
| 排定重開 × 關 | 重開等 `helper.flock` |
| 排定重開失敗 | `failed(reboot)`、清標記、不擋 |
| 靜默 × `network.switch` | 照切換、emcon 保持 |
| pending × leave / T8 | 清 pending |
| pending × 分叉 | 只能延伸；先到者勝 |
| 移除公鑰 / 重設密碼 × 已登入連線 | 結束所有 root dropbear 連線 |
| p5 唯讀 × 關 | C3；helper respawn 後仍生效（`unpersisted.cbor`） |
| p5 唯讀 × 開 / 改 | `EStorage`，不留 pending |
| 開機上鎖 × 任何請求 | 照基準全拒；重新佈建（殘餘） |
| 入網 / 離網 × cfg | 不寫 cfg；非成員時的 country / channel 一直在 cfg |
| T8 × lkg / 舊世代 | 刪 lkg、回收全部 gen-*、刪 v1 `.txn` |

## 12.3 契約
| 介面 | 寫 → 讀 | 有效、格式 | 缺 / 舊 / 壞 | 誰能寫 |
|---|---|---|---|---|
| `auth.last_op` | helper → helper、status.get | §2 列舉 | 缺 → 無待回報；壞 → auth 解碼失敗 → F5 | helper |
| `auth.pending` | helper → helper、status.get | §2；版本 > 現用 | 缺 → switch `EState`；壞 → F5 | helper（I-2） |
| `auth.last_maint` | helper → status.get | `{event, how, signer_hash}` | 缺 → 無紀錄 | helper |
| RUNDIR `unpersisted.cbor` | helper → helper | 未持久的關清單 | 缺 → 沒有；壞 → 記錄並當作「全部已關」（往關的方向） | root（RUNDIR 0700） |
| `network.switch` | app → provd → helper | `batman/network-switch`，`{net_id, version, pending_hash}` | 先驗章；不符 → 拒絕 | pending 的管理員 |
| `maint.enter/exit` | app（owner-op）→ helper | owner-op | 非 owner → `EForbidden`；`power-ok` 不過 → `EState{battery}` | 擁有者 |
| 關的回覆 | helper → app | 原欄位＋`persisted` | — | helper |
| `ota-gate` | helper → batman-slot | §9（`{1: "ota-gate"}` → `{1: ok, 2: reason}`） | helper 不在 → batman-slot fail-closed（rc 19） | uid 0 |
| `batman-slot power-ok` | batman-slot → helper | rc 0 / 非 0（既有規則） | — | root |
| joinwatch RUNDIR 檔 | joinwatch → helper | 只信這次開機的 | 缺 → 未加入 | root |

## 12.4 假設與證據
| # | 假設 | 證據 |
|---|---|---|
| E1 | 閘門依動詞名；試用槽 EBusy；非 valid 拒絕 | `node.go:254-255, 265-276` |
| E2 | provd 角色 | `provd/session.go:29-34, 76-81` |
| E3 | 8095 只收本機 AP 封包 | `batman-http.nft:20-25` |
| E4 | `ckeys` 會拒絕不合法的計畫 | `ckeys/uci.go:250` |
| E5 | `Cfg.valid()` 要求 country / channel | `authcfg.go:127-132` |
| E6 | Commit 提交點後的回收可能回錯 | `commit.go:207-217` |
| E7 | `power_ok` 是內部函式；`reboot committed`；arm 時 plain reboot | `batman-slot:301-326, 1029, 1035` |
| E8 | mesh SAE 一介面一密碼 | 本機 Morse 樹 `mesh.c:167-169`、`mesh_rsn.c:185, 201, 605` |
| E9 | 重開 82 s | （47ee 實測紀錄，維護者保管） |
| E10 | openmanetd 寫 shadow | （47ee 實測紀錄，維護者保管）:15-25`；⚠️ 實作時實測 |
| E11 | provd / BLE 在入網失敗、靜默、`f5 internal` 時可用 | 基準 §6 閘門表；⚠️ 實作時 47ee 實測 |
| E12 | 有鄰居時重開到加入 mesh 的時間 | ⚠️ 實作時 47ee + 02 |
| E13 | 診斷包的存取控制 | 維護者紀錄；實作時上機確認 |
| E14 | 基準依賴 wtxn 的位置 | `255-state-layout.md:14, 27, 88, 91, 124, 135, 140` |

## 12.5 DFD 增量與信任邊界（`255-threat-model.md` §2、§5.6）
- 邊界：**B5**（新請求、`persisted`、pending 摘要）、**B6**（provd 轉送、看得到明文）、**B8**（R：pending、last_op、last_maint）、**B11**（AP 密碼在 auth；本機 AP 是管理路徑之一）、**B12**（兩段式換金鑰）、**B14**（OTA 只在維護模式、`ota-gate`）、**B15**（root 通道；RUNDIR 的 joinwatch、unpersisted、維護模式）。
- 流程：**F4**、**F5**、**F6**、**F11**、**F12**、**F14**。
- 新元件：helper 的回報監看、維護模式計時、C4 試算；儲存——pending、last_op、last_maint、RUNDIR unpersisted / 維護模式；流程——root 通道（get-verdict、ota-gate）、`network.switch`、op-result、helper → shadow / authorized_keys、排定重開、batman-slot `power-ok`。
- 拿掉：wtxn、cfg 試用、lkg 的使用、`ota-precheck`、`upgradeSave` 的 p5 補存、syslog → helper、p6 日誌 → helper。

## 12.6 STRIDE（逐邊界 / 流程 / 新元件）
| 元素 | S | T | R | I | D | E | R-n | 處置 |
|---|---|---|---|---|---|---|---|---|
| B5 新請求 | owner-op / pending 管理員簽；角色表 | 簽章涵蓋 body | `last_op`、`last_maint` 的 signer_hash | 回覆不含秘密；去重回覆不含密碼 | 關永遠允許；bucket | 可轉送物件不能解除靜默 | R47、R90、R116、R119 | §3 C8、C9、§4 |
| B6 provd ↔ helper | 不能偽造 owner-op | 舊鏈重放 → C1 + C2 | — | provd 看得到明文 | 匿名請求不觸發 p5 掛載；provd 的上傳不延長維護模式 | 過期紀錄判斷 → C1 | R44、R51、R88 | §3、§10 |
| B8 R | S-A | S-A；壞 → F5 | — | pending 是封存值；T8 刪舊世代與 lkg | 寫不進 → C3 / C5 | — | R59、（S-A） | §2、§3 |
| B11 AP | — | AP 密碼在 auth | — | — | 改壞 AP → BLE 仍在 | — | R45、R59 | §2 |
| B12 / F6 換金鑰 | 分叉 / 預埋 pending（殘餘，R35 未達；pending 可見） | 只能延伸 pending | `last_op` | 每台公鑰加密 | 逐台現場；途中兩群（R112 v2.0 同 v1.6） | — | R35、R50、R61、R112 | §6 |
| B14 / F14 OTA | 只有擁有者能開維護模式 | 映像簽章 | `last_maint` | 稽核不含金鑰 id 在 p6 / kmsg | 任務中拒絕；`power-ok` | OTA 試用中所有改 R 的請求 EBusy（I-4） | R119、R123、R124 | §10 |
| B15 root 通道與 RUNDIR | SO_PEERCRED uid 0 | 固定訊息；RUNDIR 0700 | — | get-verdict 不含維護模式 | 未知訊息斷線；helper 不在 → fail-closed | socket 不掛進容器 | R44、R116 | §9 |
| op-result | provd 可偽造（R60 未達） | — | signer_hash | — | — | — | R60、R119 | §8 |
| 未持久的關（C3） | — | 只有 helper 寫；壞 → 往關的方向 | `persisted=false` | — | 重開後回到 R（app 已告知） | — | R59、R88 | §3 C3 |
| 運作中存取類 | — | 單一運作中寫入者 | — | — | 失敗保留舊值 | 移除 / 重設後連線全斷；唯讀 p5 也立刻生效 | R59、R88 | §7 |
| 維護模式 | owner-op、nonce | RUNDIR 0600 | `last_maint` | p6 / kmsg 不含金鑰 id | 24 h（擁有者簽的 OTA 請求起算）；開啟者被移除即結束 | — | R119、R120、R124 | §10 |

## 12.7 安全
- 擋得住：遠端與 BLE 陌生人（owner-op）、被入侵的 provd（只能轉送；重放被 C1、C2、C9 擋；偽造回覆與上傳不延長維護模式；偽造回報是殘餘 R60）、本機非 root 程式與租戶（root 通道、RUNDIR 0700、不依日誌行動、p6 / kmsg 稽核不含金鑰 id）、被移除的成員（AP 密碼與 mesh 金鑰不會回來；p5 唯讀時的撤銷也立即生效、helper respawn 不遺失）、我們自己的失誤（`setkey-persist`、`join-proof`、`ota-precheck`、p6 日誌輸入拿掉；openmanetd 改密碼擋掉；提交前試算）。
- R-n 標註：R46（S6 拿掉 `get-verdict` 後，「有 pending」不再經 root 通道進 halow-status → 不外流）、R92、R124（維護模式稽核在 R、無不可竄改鏈 → 部分達成）、R35、R60（未達）、R112（同 v1.6）。
- 擋不住 / 殘餘：拿到卡或 root（S-A）；被移除的管理員搶先送分叉或預埋 pending（R35 未達，O-5；pending 可見）；provd 偽造回報（R60）；未持久的關在重開後回到 R（app 已告知）；開機才失敗的節點要重新佈建；OTA 試用中（基地、1–10 分鐘）不能靜默或撤銷；I-4 前半句「失敗回到之前的狀態」對開類不再成立（§14-4）；R112 在 v2.0 與 v1.6 相同（逐台）。
- 沒有 fail-open（`unpersisted.cbor` 壞時往「全部已關」的方向）。
- 負向測試：N52（唯讀 p5 的撤銷在 helper respawn 後仍生效）、N57（舊鏈重放）、N59（分叉取代 pending）、N61（未簽章 switch 拿不到 pending_hash）、N62（未授權重送）、N63（偽造日誌不導致 kill）、N64（openmanetd 改密碼）、N65（維護模式計時不被 provd 延長）、N72（helper 不在 → OTA fail-closed）；每項在 §13 寫明拿掉改動時如何失敗。

## 13. 生命週期（測項從 N46 起；每項附負向對照）
| 路徑 | SL-3 之後 | 測試 / 負向對照 |
|---|---|---|
| 第一次開機、認領 | C4 試算、提交、重開、S89 回報 | N46 / 拿掉 S89 回報 → 永遠 pending |
| 一般開機 | 沒有待回報 → 開機不寫 p5 | N14 |
| 開 / 改 → 回報 | §5（ok 需 converge 對 HEAD 世代成功） | N47 / AP 設成起不來 → `failed`、BLE 改回成功；AP 密碼輪替但 converge 失敗 → 不得報 ok |
| 提交前試算 | C4 | N66 / 成員但沒有 mesh 介面的 auth → `EState{plan}`、R 不變；拿掉試算 → 開機上鎖 |
| 提交中斷電 | 提交點前 = 沒做；後 = §5 | N48 |
| 套用後的開機斷電、當機、操作員 reboot | 下次開機仍 pending → 重新監看 | N49（Shelly） |
| 套用後開機上鎖 | 殘餘：重新佈建 | N67 / C4 試算擋下的 auth 不會被提交（見 N66） |
| 套用後當機迴圈 | 殘餘：重新佈建 | 文件化（N28 已涵蓋 S11 失敗上鎖） |
| 提交後、重開前 helper 掛掉 | `commit_boot_id` → 補排定重開 | N50 / 拿掉 → 提交那次開機就回報 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 晶片映像在身分載不起來的分支也要補排（設計 v3 §5.5）；執行中模式下「提交那次開機就回報」是正常路徑，N50 的負對照改成「helper 重啟後不重試套用、只排重開」 |
| 排定重開失敗 | `failed(reboot)`、不擋 | N68 / stub `batman-slot reboot` 失敗 → 之後的開 / 改不是 `EBusy` |
| p5 唯讀 × 關、helper respawn | C3 `unpersisted.cbor` | N52 / 唯讀 p5 移除公鑰 → kill helper → 該公鑰仍登不進；拿掉 unpersisted → 登得進 |
| p5 唯讀 × 開 / 改 | `EStorage`、不留 pending | N69 / 拿掉先檢查 → pending 卡住 |
| OTA 試用 × 關 | `EBusy` | N53 / 試用中送 `silence.enter` → `EBusy`、電台不變；拿掉 → 試用退回後電台在靜默中發射 |
| 入網 → 離網 → cfg | cfg 一直有非成員用的 country / channel | N70 / 認領 → 入網 → 離網 → 開機 valid；v4 規則下 `errCfg` |
| 兩段式換金鑰 | §6；一次到場 | N54 / 一段式在 #116 下會讓遠端錯過（協定測試） |
| pending 被分叉取代 | 拒絕 | N59 / 以現用版本簽 v+1′ 送到已有合法 pending 的節點 → `EStaleVersion` |
| 經過 pending 的鏈 | 接受 | N71 / pending v+1，送 v+1→v+2 鏈 → 接受；只送 v+2 → 拒絕 |
| switch 驗章與順序 | 先驗章再比雜湊 | N61 / 未簽章的 switch 不得收到 `pending_hash` |
| 舊鏈重放 | C1 + C2 | N57 |
| 重送（pending 中） | C9 | N62 / 未授權的重送不得拿到狀態；授權的只排一次重開 |
| 重設密碼兩次 | 不去重 | N60 |
| SSH 連線 | 全部 root 連線結束 | N63 / 非 root `logger` 偽造 → 該 pid 不被 kill |
| openmanetd 改密碼 | 拒絕 | N64 |
| 維護模式 | §10 | N65 / 非維護模式 prepare → 拒絕；只有 provd 上傳、沒有擁有者請求 25 h → 結束；`power-ok` 不過 → 拒絕；移除開啟者 → 結束 |
| `ota-gate` / helper 不在 | fail-closed | N72 / 停 helper → batman-slot arm 拒絕 |
| T8 | 刪 lkg、gen-*、v1 `.txn` | N7 擴充 |
| 升級 / 回滾 | 只在維護模式；試用中不寫 R | N26 |
| 降版到無 SL-3 | 舊映像讀 schema 2 → `ErrSchemaTooNew` → F5 太新 → 基準 §11（`tryboot-other`）；bench only | N17 |
| 依賴重啟（helper、provd、joinwatch、batpower） | helper respawn：磁碟 HEAD ＋ `unpersisted.cbor` ＋ `last_op`；provd 只轉送；joinwatch 掛 → 不回報 isolated；batpower 依 `power-ok` | N19、N50、N52 |
| 正常關機 | 與斷電同路徑 | N49 |
| 平台 | Pi 4 / CM4；Pi 3 不支援 | — |

## 14. 對凍結基準的修訂（使用者 12-01）
1. 運作中可寫 shadow root 欄與 root authorized_keys（§7）。✅
2. R 欄位：AP 密碼移 auth；成員的頻道 / 國碼 / mesh id 由 record 推導（cfg 另存非成員用的）；auth 加 pending、last_op、last_maint；檔內 schema 2；n 維持 1。✅
3. 維護模式：OTA 只在維護模式下；OTA 試用期間所有改 R 的請求（含關）`EBusy`；I-4「試用期間不改狀態」不變。✅
4. 開 / 改（含 cfg）一律「提交 → 重開 → 回報」，不試用、不退回；換金鑰不退回。→ security-architecture I-4 前半句「失敗就回到之前的狀態」對開類改為「失敗就回報，補救＝關類」；基準 §6.1 的「健康才確認…回到舊的一份」與 #255 ②「cfg 有變的提交要有試用與退回」要改。✅
5. 關的回覆在 R 之後並帶 `persisted`。✅
- 基準中 `/v2/wtxn` 的引用（§2、§3、§7、§8、§13 N13、§14 v1 `.txn`、§15）一併改寫：OTA 閘門與 reset 自查改看「沒有 pending 的 `last_op`」；N13 改為 N48 / N49；v1 `.txn` 照 §11。
- 範圍：v2.0 沒有經 mesh 的管理路徑（#116）；#219 §6.6「經 mesh 送出」v2.0 不做（#255 ② 加一行）。
- 凍結後要回寫的地方：基準 PR #455 的 `255-state-layout.md`、追溯表、`security-architecture.md` I-4（新 PR，因為它在 main）、#255 ②、狀態圖（維護模式一列）。

## 15. 第 5 輪審查處置
| 發現 | 處置 |
|---|---|
| A #2、B M1 OTA 試用中的關 × autocommit 退回 | 使用者選 (a)：`EBusy`（C7）；N53 |
| A #1、B m5 C10 前提不符 | 拿掉 C10；開機上鎖＝重新佈建殘餘 |
| A #3 未持久的關之後寫進 R | OTA 路徑已不存在；p5 唯讀時下一次成功提交寫入（C2）；重開即消失（已告知） |
| A #12 R46、R92、R124 | §12.7 標註 |
| B m1 unpersisted 壞掉的定義 | C3：只做執行中的進入靜默、不寫 R |
| B m2 status 欄位外流 | §8 RoleOwner / RoleMember 分開 |
| B m3 syslog | §10 |
| B m4 唯讀 p5 的維護模式、重開結束 | §10 |
| 其餘（A #4–#11、#13–#16；B m6–m10） | implementation detail → （維護者保管的紀錄） |

## 15a. 第 4 輪審查處置
| 發現 | 處置 |
|---|---|
| A #1 開機上鎖沒有回頭路 | C4 提交前試算；C10 `f5 internal` 時收擁有者的關；其餘為重新佈建殘餘；N66、N67 |
| A #2 cfg × 入網 / 離網 | §2 cfg 永遠帶非成員用的 country / channel；入網、離網不寫 cfg；N70 |
| A #3 R112 兩趟 | §6 第 3 點一次到場送兩段（使用者「繼續」） |
| B M1 未持久的關遇 respawn 遺失 | C3 `unpersisted.cbor`；N52 |
| A #4 §7 與 C3 矛盾、CAS base | §7 從有效狀態算；C2 base 規則 |
| A #5 基準依賴 wtxn、v1 `.txn` | §14、§11 |
| A #6 降版說法 | §2 schema 2；§13 降版列 |
| A #7 ota-precheck 呼叫者錯 | §9 改 `ota-gate`；`upgradeSave` 補存移除 |
| A #8 Commit 錯誤後分歧 | C1 每次錯誤重讀磁碟 |
| A #9 重開失敗沒期限 | C6 `failed(reboot)`、不擋；N68 |
| A #10 op-watch 無作用 | 拿掉；respawn 重新監看 |
| A #11 唯讀 p5 的順序 | C5 先回 `EStorage`；N69 |
| A #12 pending 期間的關 | `superseded` |
| A #13 kind / result 列舉、維護稽核 | §2 列舉；`last_maint` 分開 |
| A #14、B m1 provd 角色 | C8 角色表 |
| A #15 經過 pending 的鏈 | §6 第 1 點；N71 |
| A #16 uid 分不出呼叫者、power_ok 沒子命令 | §9 兩則訊息各回各的；`batman-slot power-ok` 子命令 |
| B m1 switch 可重放、EState 洩漏 | C9、§4 R90 / Q31；§6 先驗章；N61 |
| B m2 維護計時與稽核外流 | §10 只算擁有者簽的 OTA 請求；p6 / kmsg 不含金鑰 id；R119、R124 部分達成 |
| B m3 I-4、R112 | §14-4、§12.7 |
| B m4 ok 條件 | §5 converge 世代；N47 |
| B m5 降版、當機迴圈 | §13 |
| B m6 OTA 試用中的關 | C3（使用者「繼續」）；N53 |
| B m7 預埋 pending | §6 第 6、7 點 |
| B m8 延伸規則、去重順序 | §6 第 1 點；C9 授權之後 |
| B m9 autocommit 的 Pismo 形狀 | §0 約束 2 |
