<!-- repo copy of v20/state-layout/owner-reset-design-v3.md (frozen 2026-12-05); the private appendix (STRIDE, residual list, review reports) is in Batman-P evidence/v20/owner-reset/ -->
# #255 ⑦ 擁有者恢復出廠（最小）— 設計 v3

日期：2026-12-05　**狀態：凍結（2026-12-05，三輪審查後；第三輪兩位都是 0 BLOCKER、0 MAJOR）**　對象：main `f58bdf3e`　審查等級：L3（改開機判定、改協定、碰 p5 / p6）
v1 → v2：第一輪兩位審查（`owner-reset-review-r1-A.md`、`-B.md`）與使用者問的「狀態定義是否一致」。v2 → v3：第二輪兩位審查（`owner-reset-review-r2-A.md`、`-B.md`，都是有條件通過，各 2 個 design MAJOR）；使用者 2026-12-05 決定再審一輪（第三輪）。審查紀錄在 §21。

**v3 的方向：把 v2 新加的兩個做法拿掉，回到既有程式的行為。** v2 為了回答第一輪意見加了「提交後對 provd 維持舊狀態」與「手機紀錄標記後可找回」，兩個都沒有先讀它們碰到的既有程式，第二輪的四個 MAJOR 有三個落在這兩處。v3：提交後節點照實回報；手機用既有的「搬到旁邊、從清單移除」；OK 回覆只是提示，App 一律靠自己驗到的證據。
這份設計是對基準文件的**改動**，不是新的一份：節點狀態圖 `v20/state-layout/lifecycle-states.md`（v4.7）、`docs/design/255-threat-model.md`、`docs/design/security-architecture.md`、`docs/design/255-state-layout.md` §8。

## 0. 一句話

擁有者的手機送一個簽過的 `reset`；節點把 p5 的 `HEAD` 從 `gen N` 改成 `factory N`（唯一的提交點）後重開；下一次開機由 helper 收尾（刪舊世代、清 p6 的日誌與當機紀錄），收尾做完才開放認領。身分不動，同一張機身 QR 可以再認領。

**它是「忘記擁有者」，不是「把機器清乾淨」**：前一位擁有者改過的系統檔、裝過的程式都還在（私有附錄）。要交給不信任的人，請重燒或換卡。使用者 2026-12-05 確認維持這個範圍；其餘部分何時補在 §20（#426 v2.2、#95 v2.5、#256 v3.0）。

範圍是使用者 2026-12-04 定的「最小」（#255 內文）：不做入庫次數、承租資料的清除規則、轉讓畫面的打磨（#426、#95、#256 重定）。使用者 2026-12-05 另外定了三件：p6 見證檢查拿掉；清 p6 的 `log/`、`crash/` 與網路標記，容器資料不動；之後把新東西放上 p6 的單各自寫恢復出廠時留或清。

## 1. Prior art

調查（2026-12-05，來源都是原始碼或官方文件）：

| 系統 | 意圖記在哪 | 誰在什麼時候清 | 中斷之後 | 刻意留下 | 來源 |
|---|---|---|---|---|---|
| Android recovery | misc 分割區的 BCB（`boot-recovery` + `--wipe_data`） | 重開後由 recovery 清 `/data` | BCB 在 `FinishRecovery()` 才清，斷電後再進 recovery 重做 | persistent data block（FRP） | https://android.googlesource.com/platform/bootable/recovery/+/refs/heads/main/recovery.cpp |
| ChromeOS powerwash | stateful 分割區的 `factory_install_reset` 檔 | 下次開機 `chromeos_startup` 呼叫 `clobber-state` | 檔還在就再做 | TPM、lockbox、enrollment 狀態 | https://chromium.org/chromium-os/chromiumos-design-docs/powerwash |
| OpenWrt fstools | `/overlay/.fs_state` = PENDING，或 `rootfs_data` 開頭的標記 | 下次掛載時 `mount_root` 清 overlay | PENDING 還在就再清 | rom、其他分割區 | https://raw.githubusercontent.com/openwrt/fstools/master/libfstools/overlay.c |
| systemd | EFI 變數 `FactoryResetRequest` | 早期開機 `systemd-repart` | 做完才刪請求 | 沒標 `FactoryReset=` 的分割區 | https://systemd.io/FACTORY_RESET/ |
| Matter | —（`RemoveFabric` 當場刪） | 節點當場刪該 fabric 的資料 | 規格沒查到 | DAC（出廠身分） | https://cdn.jsdelivr.net/npm/@matter/types@0.17.0/src/clusters/operational-credentials.d.ts |
| Apple Activation Lock / Android FRP | 擁有權記在裝置清不到的地方 | — | — | 重置不等於釋放擁有權；釋放要擁有者授權 | https://support.apple.com/guide/security/activation-lock-security-sec0f8dfd030/web |

共同的結構：**先記意圖 → 重開 → 早期開機由一個執行者清 → 清完才刪意圖；清的動作可以重做；硬體身分留在清除範圍外；釋放擁有權要擁有者授權。** 這份設計照這個結構：意圖 = `reset-progress`，提交點 = `HEAD` 改名，執行者 = 開機後的 helper，身分 = `identity/` 與晶片不動，授權 = 擁有者簽章。

與既有做法不同的一點：意圖檔之外另有一個提交點（`HEAD`）。原因是 #255 的開機判定只認 `HEAD`（`rstore.go:126-154`）；`reset-progress` 只表示「收尾還沒做完」。

flash 上的邏輯刪除只能承諾 NIST SP 800-88 的 Clear（Rev.2，2025-09 取代 Rev.1：https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-88r2.pdf）：被刪的資料可能用工具救回。這一點照 `255-state-layout.md` §8 已經寫明的「邏輯重置」，不變。

**專利**（調查中遇到的，狀態是 Google Patents 的標示，不是法律結論，請求項沒有逐條讀；請使用者留意）：
- US20170337390A1（Qualcomm，標示 Abandoned）：重置前設旗標、覆寫完成才清、開機見旗標續做；另外用一個「factory reset value」衍生金鑰、重置時換值。我們與它相同的部分（旗標 + 開機續做）是 Android recovery、OpenWrt fstools 早已公開的通用做法；它的金鑰衍生那一半我們沒有做。
- US8923817B2、US20140373184A1（Google）：跨重置保存、向伺服器驗證擁有權。我們沒有伺服器，也不在重置後保留擁有權。
- US9449157B2、WO2016072833A1、CN106778359A：重置前要求憑證／解除 FRP 的方法。我們的授權是既有的擁有者簽章（`219-protocol.md` §5.7 的 owner-op），不是為重置新設的憑證流程。

## 2. 現成平台對照

| 平台 / 標準 | 它提供什麼 | 我們能不能直接用 | 來源 |
|---|---|---|---|
| OpenWrt fstools（`factoryreset`、`.fs_state` PENDING） | 清目前槽的 overlay，下次掛載時做，可重做 | 這一版不用：範圍是「最小」（使用者 2026-12-04）。它正是補 私有附錄 殘留第 1、3 點的做法，留在 §20 | https://raw.githubusercontent.com/openwrt/fstools/master/factoryreset.c |
| Android recovery / ChromeOS powerwash / systemd | 「意圖 → 重開 → 早期清 → 清完刪意圖」的結構 | 照這個結構做（不是程式可以拿來用的東西） | §1 的來源 |
| Matter `RemoveFabric` | 節點當場刪、控制端靠盡力而為的 `Leave` 事件得知 | 不照：我們要撐過斷電，當場刪做不到「刪到一半斷電後續做」；控制端得知的方式見 §7 L3 | §1 的來源 |
| #255 既有的 R（`HEAD` 原子改名、`reset-progress` 掛鉤） | 提交點、開機端已認得「恢復出廠進行中」 | 直接用：`rstore.go:149-154`、`converge.go:263-270`、`stage2.go:51`、`commit.go:183` | main `f58bdf3e` |

結論：**照既有平台的模型**（Android / ChromeOS / OpenWrt：意圖、重開、開機收尾、做完才刪意圖），採用 #255 已有的 `HEAD` 與 `reset-progress`。不用 OpenWrt 的 overlay 清除，理由是範圍（使用者 2026-12-04 的「最小」），不是它不適用。

使用者決定 2026-12-04：⑦ 做最小的（一個擁有者簽的指令，清擁有者與網路紀錄，晶片不動，同一張 QR 可再認領）。使用者決定 2026-12-05：p6 見證檢查拿掉；清 p6 的日誌、當機紀錄與網路標記，容器資料不動。

## 3. 設計

### 3.1 動詞

- App → provd：envelope type `reset`。今天 provd 認得這個型別但直接回 `E_UNSUPPORTED` reason 9（`provd/session.go:60-66,650-651`）。改成：拿掉那個特例，把 `reset` 加進擁有者連線允許的型別（`allowed[RoleOwner]`，`session.go:79-86`）與原封轉送的表（`forward`，`session.go:88-92`，對到 helper 的 `reset`）。其他角色的連線送 `reset` 由 provd 自己拒絕（`E_FORBIDDEN`）。
- 內容只有 owner-op（鍵 31：`{1: "reset", 2: 簽章}`），沒有其他參數。
- provd → helper：verb `reset`，走既有的擁有者動詞路徑（`node/sl3verbs.go:118-150` `ownerOpR`：envelope type 要等於動詞的型別、紀錄要有擁有者、`verifyOwnerOp` 驗簽章與一次性 nonce）。
- 回覆：`{5: reboot_in_s, 6: expected_down_s}`，與其他「要重開」的動詞同一組鍵（`node/sl3verbs.go` `openReply`）。
- helper 這一側 `reset` 要加進三張表：`stateChanging`（`node/node.go:232-234`）、`ownerOpType`（`node.go:636-640`，型別 `reset`）、`rVerbs`（`node/sl3.go:88`）。
- 簽章綁的是 helper 發的一次性 nonce（60 秒），**不另外綁目前的 `HEAD`**：nonce 已經保證這個請求是現在簽的、只能用一次。基準（`lifecycle-states.md` T8、`255-state-layout.md` §8）原本寫「綁定目前的 HEAD」，§9 一起改。

### 3.2 節點接受的條件（都在 helper 裡查，順序照既有程式的先後；任何一條不過 = 什麼都不寫）

App 實際收到的碼是 provd 轉換後的（`provd/session.go:595-610` `mapHelper`：`EForbidden`、`EBusy`、`EStorage` 原樣，`EState` 變成沒有原因的 `E_REJECTED`）。

| # | 條件 | helper 的碼 | App 收到 |
|---|---|---|---|
| 1 | 不是試用槽（既有，`node.go:246-248`） | EBusy | `E_BUSY` |
| 2 | 這次開機的判定是 `valid`（既有，`node.go:249-256`） | EState | `E_REJECTED` |
| 3 | 擁有者簽章與 nonce 驗過（既有）。任何一位擁有者都可以；多位擁有者之間的規則是 #95 | EForbidden | `E_FORBIDDEN` |
| 4 | 紀錄是 `Claimed`；是 `Member` 就拒絕（先離開網路） | EForbidden | `E_FORBIDDEN` |
| 5 | 沒在無線電靜默（`auth.EMCON`）：靜默是擁有者下的關閉，要求明確先結束 | EState | `E_REJECTED` |
| 6 | 沒有更新待套用、沒有變更在等重開（既有的 `rwrite` 檢查，`rwrite.go:205-216`） | EBusy | `E_BUSY` |
| 7 | p5 可以掛成可寫（既有） | EStorage | `E_STORAGE` |

App 分不出第 3、4 條（同一個碼）：所以「在網路裡」由 App 在送出前用已讀到的狀態擋（§3.6），收到 `E_FORBIDDEN` 時的句子兩種原因都寫。維護模式開著不擋：重開本來就結束維護模式。

### 3.3 節點做的事（helper，root）

`reset` 的寫入經 `rwrite.Store` 新增的一個方法（與 `Apply` 同一把 `helper.flock`、同一組檢查、同一個重開排程），不繞過它直接寫 `rstore`：

1. 寫 `/v2/reset-progress`（內容三行：`batman-reset 1`、`kind owner`、`boot <boot_id>`；tmp → fsync → rename → fsync 目錄）。
2. `HEAD.tmp` → `HEAD`，第二行從 `gen N <hash>` 改成 `factory N`（既有的兩欄格式，`rstore.go:149`）；fsync 目錄。**這是唯一的提交點。** store 記憶體裡的紀錄同時清空（與重新開檔讀到 factory HEAD 的結果相同）。
3. 用既有的排程重開（`rwrite.go:372-401`：5 秒後 `batman-slot reboot committed`，失敗就隔一段再試一次，再失敗就放棄）。
4. 回覆 OK。

**提交之後節點照實回報，不維持任何舊狀態。** 既有程式在這之後自己會做的事（都不是新做法，寫在這裡是因為其他段落靠它）：

- store 的紀錄是空的 → helper 的讀取動詞回未認領、世代 0、沒有擁有者（`node/readonly.go:86-99,194,205-210`）。
- provd 在回覆送回之前就讓快取失效（`provd/session.go:694`）：0.5 秒內重問 `psks.get`（不關連線）；下一次輪詢（最多 4 秒，`pollOnce`）發現狀態與世代變了（`provd/server.go:469`）→ 對帳、關掉擁有者連線（`server.go:700-741`）、改以**未認領**廣播。
- 所以 **OK 回覆通常送得到，但不保證**。這份設計不靠它：App 的行為不靠 OK（§3.6）。實際送到的比例由 FR-N3 在節點上量。
- 所有擁有者動詞因為「沒有擁有者」被既有的檢查拒絕（`node/sl3verbs.go:143-145`，含不在 `stateChanging` 裡的 `update.*`、`bulk.*`）；背景寫入（延續值、重開失敗的紀錄、稽核）因為 store 沒有紀錄而不寫（`rwrite.go:305,346,411,563,590`、`carry.go:30`）。

**新增的規則只有一條（R1 的規則）**：dispatch 時當場算「store 的 `HEAD` 是 factory，而這次開機 RUNDIR 的判定是 `valid`」；成立就拒絕 `stateChanging` 與 `ownerOpType` 兩張表裡的每一個動詞（`EState`）。它真正擋的是 `claim.verify` / `claim.replay`：沒有這一條，紀錄未認領而判定 valid，認領會通過（§4 問題 1）。兩個值每次現讀，不靠記憶體旗標，helper 重啟後一樣成立。

**補排重開（helper 啟動時）**：`daemon()` 在啟動第二段迴圈與身分載入**之前**（`main.go:307` 之前），在 `helper.flock` 下：先處理殘留的 p5 掛載（§6），唯讀讀一次 `HEAD`；是 factory 而判定是 `valid` → 用同一個重開政策（5 秒、失敗再試一次、放棄）排重開；`HEAD` 是 factory、p5 沒有 `reset-progress`、RUNDIR 還有 `reset-pending` → 刪 RUNDIR 的檔（§6 的對帳）。共三件。這一步不經 store、不依賴身分載入（store 要到身分載入成功後才開：`main.go:311-324`、`sl3.go:385-393`）。

重開兩次都失敗之後節點停在 R1：帶著舊設定繼續跑（root 密碼、SSH、無線都還是舊的），以未認領廣播但不能認領，沒有人能用擁有者身分登入，直到有人重開或斷電。只記 log——要自己加這一行：既有的 `rebootFailed` 在 store 沒有紀錄時什麼都不寫（`rwrite.go:411-413`）。新的 `reset` 方法在提交後也要清掉 store 的 `unp` 與 `unpersisted.cbor`。

### 3.4 下一次開機：收尾

開機第一段（S11）照既有的做：`HEAD=factory` + `reset-progress` 在 → 判定 `factory-pending`、`ResetPending`、寫 RUNDIR `reset-pending`、套用上鎖計畫（root `!`、SSH 公鑰清掉、無線全關並刪掉密碼欄位，`ckeys/desired.go:52-67`、`ckeys/uci.go:366-373`）。

收尾是 helper 第二段迴圈（`s89Step`，`s89.go:38-83`）裡 `factory-pending` 那一支在呼叫 `stage2.Decide` **之前**多做的一段。它是自己的一段程式，**不經 `rwrite.Store`**（store 在身分載入成功後才開，而收尾在 helper 不服務時也要做）；它碰 p5 的兩小段各自在 `helper.flock` 下做（阻塞式，`sl3.go:170-186`；身分載入與 store 的寫入都在同一把鎖裡，所以不會同時掛 p5），清 p6 時不拿鎖、不掛 p5。helper 啟動後跑第一輪，沒做完每 60 秒再跑一輪。每一輪：

0. 這一槽是試用槽 → 這一輪不做（不變量 I-4：試用槽不寫 R）。RUNDIR 沒有 `reset-pending` → 沒有收尾要做。

   **收尾與第二段判定的先後**：這一輪收尾沒有做完（下面任何一步「到此為止」）→ 這一輪不呼叫 `stage2.Decide`，60 秒後再來。唯一的例外是 crit：有 crit 時第 1 步盡量做（做不成也不擋），然後照常呼叫 `stage2.Decide`，它會判 `f5 p6-broken`。
1. 【拿鎖】掛 p5 可寫（掛不上 → 放鎖，這一輪到此為止）；刪全部 `gen-*`、`.stage`、`HEAD.tmp`、`reset-progress.tmp`（既有的 `reclaim`，保留集合是空的，`commit.go:254-263`）；卸載 p5【放鎖】。
2. p6（不拿鎖）：
   - 有 `batman-storage.crit` → 跳過 p6，**不刪 `reset-progress`**，這一輪到此為止。crit 只對這次開機有效（`p6.sh:9-13`），下一次開機 p6 正常時要回來把它做完。
   - 還沒掛上 → 這一輪到此為止。
   - 掛上了 → 先確認開到的 `log/`、`crash/`、`state/` 目錄真的在 p6 上（目錄的 `st_dev` 等於 p6 掛載點的；不是 → 當成還沒掛上）：否則檢查掛載與開目錄之間 p6 不見時，會在 rootfs 的空目錄上「做完」。再刪 `log/` 與 `crash/` 底下的全部內容，刪 `state/mesh-expected`、`state/mesh-joined`、`state/ota-armed.mesh`。做法：以目錄的檔案描述元操作（`openat` / `unlinkat`），走訪不跟符號連結、不跨掛載點。**任何一個刪除失敗（例如 p6 在運作中變成唯讀）→ 不刪 `reset-progress`，這一輪到此為止。**
   - 全部刪完後寫一行到 `log/factory-reset.log`：`O_CREAT|O_EXCL|O_NOFOLLOW` 新建（目錄剛清空，檔已存在就是有人搶先放了東西 → 刪掉再建一次，仍失敗就略過）；內容：時間、boot id、`kind=owner`，不寫是誰下的。**這一行寫不進去（例如 p6 被容器資料占滿）不擋第 3 步**：擋住等於節點永遠不能認領。
3. 【拿鎖】掛 p5 可寫，刪 `/v2/reset-progress`，fsync 目錄，卸載 p5【放鎖】。
4. 刪 RUNDIR `reset-pending`。

第二段判定的順序改一處：**crit 先於 `ResetPending`**（今天相反，`stage2.go:51-56`）。所以：

- 收尾做完 → `factory | 無 | factory-pending`（就是既有的「出廠待確認」）→ 第二段 → `f1`，開放認領。
- p6 有 crit → 這次開機判 `f5 p6-broken`，`reset-progress` 留著；下一次開機 p6 正常就做完，一直壞就一直是 F5（既有的死路：重燒卡）。
- `stage2.Decide` 在產品程式只有一個呼叫者（`s89.go:55`），而 `ResetPending` 今天不會成立（沒有人寫 `reset-progress`），所以對調不改任何既有路徑。
- 晶片映像上「卡的 `node_id` 不是這顆晶片的」（`s89.go:39-52`）：這個旗標要等 helper 讀完晶片才舉起來（最多約一分鐘），第二段迴圈比它早起跑（`main.go:307` 先於 `311`）。所以兩種順序都會發生：收尾先做完 → 之後判 `f5 identity`（`factory｜無｜f5 identity`，既有的 F5）；收尾還在等（p6 沒掛上等）時旗標先舉 → 判 `f5 identity`、這次開機到此為止，`reset-progress` 留著（R2x）。兩種的出口都是既有的 F5 identity（把卡放回原來的節點，或重燒）。

被刪掉的日誌有兩個既有的讀者：joinwatch 用 `boot-reasons.log` 與 `join.log` 數「連續幾次開機沒入網」與「上次自動重開隔了幾次開機」，autocommit 讀 `boot-reasons.log` 找上一次開機。刪掉之後這些計數從頭算：未認領的節點 joinwatch 本來就不重開，autocommit 在恢復出廠時沒有更新待套用（§3.2 第 5 條）。

### 3.5 拿掉 p6 見證檢查

- `stage2.Decide` 不再讀 `state/prov-state`。判定原因 `factory-untrusted` 取消。
- helper 的 `SetLastKnown`（認領、離開網路之後改第 3 欄）拿掉：#255 的卡上這個檔從來沒有被建立過（實機 §15 E2），它每次都只留一行失敗的 log。
- `writeProvState`（開機時改第 4、6 欄給 autocommit 讀）不動：檔不存在時它本來就不寫，autocommit 在 #255 映像上不靠它（`255-sl7-slots.md` §4.6）。
- `prov-lock.sh:53-56` 的 `prov_last_known_state` 也讀第 3 欄；樹裡找不到呼叫它的地方，隨這次一起刪。
- **會改變的一條真實路徑**：從 v1.6 升上來、p5 沒有 `/v2/HEAD` 的卡（`rstore.go:110-125` `noHead`：判 `factory-pending`，交給第二段看見證）。今天見證寫著 claimed / member 時是 `f5 factory-untrusted`，之後變成 `f1`。這種卡只在 bench（v3.0 前不對外、不再回 v1.6），基準 §5 / §10 的那一句一起改（§9）。
- 後果在 私有附錄：「卡被改成 `HEAD=factory`、p6 留著」這種改法不再被擋。能這樣改卡的人本來就能整張重燒，而且這道檢查在 #255 的卡上從來沒有生效過。

### 3.6 App

- 節點頁「更多」→「會影響這支手機的動作」加一列「恢復出廠設定」（危險動作樣式）。既有的「從這支手機移除這台節點」留著，說明不改（「之後要再新增它，只能請維修人員重新燒錄」）：紀錄移除後沒有人能送 `reset`，這一版也沒有按鍵。
- 按下去先確認，文字要點：這台會忘記這支手機；待過的網路請管理員換密碼（機器上可能還留著）；同一張機身 QR 之後誰都可以認領；**這不是清除**——你改過的系統設定、裝過的東西、卡上的舊資料都可能還在，交給不信任的人請重燒或換新卡。節點在網路裡（已讀到的狀態）→ 不送請求，顯示「請先離開網路」。
- **「這台已經恢復出廠」的證據（三個都要，App 自己驗）**：用未認領的方式握手成功（prologue 帶的是這台的完整節點 id，`provd/server.go:779-781`）；節點憑證通過既有的 `verify_pinned`（`app/rust/batman-proto/src/nodecert.rs:413-419`：憑證裡的 DAC 等於認領時釘住的那一張；`node_cert` 本身每次 helper 啟動會重簽，不能逐位元組比）；`id/prove` 驗過（簽的內容含 prologue）。只看到後四碼相同、DAC 不同、或還能用擁有者身分登入，都不算。
- 送出 `reset` 之後 App 只有一條路，**有沒有收到 OK 都一樣**：
  - 收到 `E_FORBIDDEN`「這支手機不是這台的擁有者，或節點還在網路裡」、`E_STORAGE`「節點的儲存有問題」、`E_UNSUPPORTED`「這台節點的版本還沒有恢復出廠，請先更新」（舊映像：`provd/session.go:650-651`）→ 紀錄不動。這三個碼只在提交之前出現。
  - 收到 `E_BUSY`、`E_REJECTED` 或不認得的碼 → **結果可能不明**：provd 在 helper 連線斷掉或逾時的時候自己回 `E_BUSY`（`session.go:612-614,626-637`），那可能發生在提交之後。所以先跑一次下面的找法（短的：30 秒）；證據成立 → 照完成處理；不成立 → `E_BUSY`「節點正在更新或有變更等重開，稍後再試」，其餘「節點現在不能恢復出廠（例如靜默中）」，紀錄不動。
  - 收到 OK，或沒有收到回覆（斷線、逾時）→ 顯示「正在確認…」，在 `expected_down_s`（收到 OK 就用鍵 6；沒有就用 150 秒）內反覆找這一台、驗上面的證據。
    - 證據成立 → 用既有的移除流程處理紀錄（`app/lib/ui/more_pages.dart:84-106` 的四步：拿 lease、`keepCopy` 搬一份到 `forgotten-node/`、`remove`、`ui.forget`；要從 `_remove` 拆成可以共用的一段）；顯示完成，並寫「燈號沒有變化的話請拔電再上電」。移除失敗（拿不到 lease、留不了副本）→ 顯示既有的那兩句、紀錄不動，節點頁之後會顯示「未知」+「再確認一次」。
    - 時間到沒成立 → 紀錄不動。收到過 OK：「節點回報已恢復出廠，但還沒確認到，請靠近節點再確認一次」；沒收到：「不確定有沒有完成，請靠近節點再確認一次」。
- 節點頁對「紀錄還在、但一直讀不到」的節點，「未知」底下加一個動作「再確認一次」= 上面同一段找法（實機 §15 E3）。**這條路在移除之前先問一次**（既有的移除確認對話框，加一句「節點回報它已經恢復出廠」）：擁有者沒有剛送過 `reset`，不自動移除。
- **這一版沒有「找回被移除的紀錄」**（既有程式的註解：no restore in this version）。這個決定的後果與接受的理由：細節在私有 repo（Batman-P `evidence/v20/owner-reset/`）。
- 認領畫面：對未認領的節點收到 `E_REJECTED` 時顯示「節點還沒準備好，約一分鐘後再試；一直不行請拔電再上電」（R1、R2、R2c 的節點都以未認領廣播，§5）。
- 說明頁「這一版沒有恢復出廠設定」那一句改掉。

### 3.7 這一版刻意不做的（留在卡上的東西見 私有附錄）

清 overlay、把另一槽標成不可開機、清另一槽的 overlay、p5 根目錄的 v1.6 舊檔、容器資料、root 的 `--seed` / `--reformat`（TF：那些寫入模式在 SL-3 S7 已經拿掉，bench 用重燒）、入庫次數、轉讓檢查清單的畫面。

## 4. 機制狀態機與閉環檢查

圖：`255-owner-reset-states.svg`（狀態圖 v2；黑 = 既有，藍 = 這次）。

**儲存的值**

| 值 | 在哪 | 存活 | 誰寫 |
|---|---|---|---|
| `HEAD` 第二行（`gen N <hash>` / `factory N`） | p5 `/v2/` | 斷電後還在 | helper（`rwrite` → `rstore`） |
| `reset-progress` | p5 `/v2/` | 斷電後還在 | helper：`reset` 建立、收尾刪除；HEAD 是 gen 時的提交會刪殘留（`commit.go:181-185`） |
| 判定 | RUNDIR `verdict` | 這次開機 | S11（converge）、helper 的第二段 |
| `gen-*`、p6 的日誌與標記 | p5、p6 | 斷電後還在 | 見 §10；它們是收尾的對象，不拿來定義狀態 |
| `reset-pending` | RUNDIR | 這次開機 | S11 建立、helper 刪；它跟著前三個值走，不獨立 |
| 手機上的節點紀錄（在／已移除） | 手機 | 一直在 | App（既有的移除流程） |

**狀態的一個定義：`HEAD` ｜ `reset-progress` 在不在 ｜ 這次開機的判定。** 其他元件的狀況（helper 活著沒有、p6 掛上沒有、有沒有 crit、是不是試用槽）只當箭頭上的條件，並在 §5 各有一列。

| 狀態 | HEAD | reset-progress | 判定 | 節點狀態圖 |
|---|---|---|---|---|
| M0（初始狀態：未上電） | — | — | — | M0 |
| MB（剛開機） | 任何 | 任何 | 還沒有 | 開機中 |
| R0 | gen | 無 | valid | F3 |
| R0′ | gen | 有 | valid | F3 |
| R1 | factory | 有 | valid | F6 |
| R2 | factory | 有 | factory-pending | F6 |
| R2c | factory | 有 | f5 p6-broken | F6 |
| R2′ | factory | 無 | factory-pending | 出廠待確認（既有） |
| R3 | factory | 無 | f1 | F1 |
| F5 | factory | 無 | f5 p6-broken | F5（既有） |
| R2x | factory | 有 | f5 其他原因（今天只有 identity） | F5（既有） |

沒有列的組合：`factory｜無｜valid` 到不了（`reset-progress` 只有收尾會刪，而收尾只在判定是 `factory-pending` 的開機做）；`factory｜無｜f5 identity` 是既有的 F5；`gen｜*｜非 valid` 是既有的 F5 各原因，這個改動不碰。

**轉移**

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| M0 | [上電] | MB |
| MB | [HEAD=gen 且驗得過] / 判定 valid、套用 R | R0（`reset-progress` 在就是 R0′） |
| MB | [HEAD=factory、`reset-progress` 在] / 上鎖 | R2 |
| MB | [HEAD=factory、沒有 `reset-progress`] / 上鎖 | R2′ |
| MB | [HEAD 讀不到、壞掉，或 S11 自己失敗] / f5（既有） | 既有的 F5（這個改動不碰） |
| R0 | [`reset` 通過 §3.2 全部條件] / 寫 `reset-progress` | R0′ |
| R0′ | [同一個請求接著做] / HEAD 改 factory（提交點）、排重開 | R1 |
| R0′ | [請求在這裡中斷] | R0′（行為同 R0） |
| R0′ | [任何一次提交，含再送一次 `reset` 以外的動詞] / 提交刪掉殘留（`commit.go:181-185`） | R0 |
| R1 | [重開成功] | MB |
| R1 | [helper 再啟動] / 啟動時看到 `factory｜valid` → 補排重開 | R1 |
| R1 | [重開兩次都失敗] / 記 log、放棄 | R1（等人重開） |
| R2 | [晶片映像、卡的 node_id 不是這顆晶片的，而且收尾還沒做完] / 判 f5 identity（既有） | R2x |
| R2 | [不是試用槽、p5 可寫、p6 掛上、沒有 crit、每一步都成功] / 收尾 1–4 | R2′ |
| R2 | [試用槽，或 p5 掛不上，或 p6 還沒掛上，或收尾某一步失敗] / 60 秒後再看 | R2 |
| R2 | [p6 有 crit] / 收尾第 1 步、不刪 `reset-progress`、第二段判 f5 | R2c |
| R2c、R2x | [重開] | MB |
| R2′ | [p6 掛上、沒有 crit] / 第二段 → f1（既有） | R3 |
| R2′ | [p6 有 crit] / 第二段 → f5（既有） | F5 |
| R2′ | [p6 還沒掛上] / 60 秒後再看（既有） | R2′ |
| R3 | [認領提交]（既有） / 寫新世代、重開 | MB |
| 任何 | [斷電] | M0 |

離開每個狀態的條件互斥而且涵蓋全部：R2 每一輪依序是「identity 旗標已舉／有 crit／試用槽、p5 掛不上、p6 沒掛上或某一步失敗／其餘（全部成功）」。

**迴圈**

| 迴圈 | 什麼讓它停 | 上限 |
|---|---|---|
| R1 → R1（helper 一再被重啟） | 每次啟動都排重開；重開成功就離開 | 每次啟動最多兩次重開嘗試（`rwrite.go:372-401`） |
| R1 停住（重開兩次都失敗） | 人重開或斷電 | 不是迴圈，是能停留的狀態：§5 有它的列 |
| R2 → R2（等 p5 / p6 / 試用槽） | p6 掛上或判 crit（既有的掛載流程自己有上限，`255-sl4-p6-crit.md`）；試用槽由提交或退回結束（既有的 600 秒）；p5 掛不上沒有機器的上限 → 死路表 | 每 60 秒一輪，每一輪不改儲存的值 |
| MB → R2 → MB（收尾中斷電或被重開） | `reset-progress` 被刪 | 收尾自己不重開；每一圈由斷電或人造成；每一步可重做 |
| MB → R2 → R2c → MB（p6 每次開機都判 crit） | p6 好了，或換卡 | 節點自己不重開（joinwatch 對 `f5 p6-broken` 不重開，`joinwatch:148-166`）；每一圈由人造成 |
| R3 → MB → R0 → R0′ → R1 → MB → R2 → R2′ → R3 | 每一圈都要人掃 QR 與擁有者簽章 | 人 |

沒有不需要人就會一直繞的迴圈。

**死路**（沒有自動出口的狀態）

| 狀態 | 出口 | 擁有者看到什麼 |
|---|---|---|
| R1 停住（重開失敗） | 拔電再上電 | 節點照舊運作（舊的 root 密碼、SSH、無線都還有效），沒有人登得進擁有者連線；App 的完成畫面與認領畫面都寫了拔電 |
| R2 卡住（p5 一直掛不上可寫） | 重燒或換卡 | 節點上鎖；新手機認領得到「還沒準備好」；log 每 60 秒一行原因 |
| R2c / F5（p6 一直壞） | 重燒或換卡（既有） | 同上；`halow-status` 與燈號顯示儲存故障（既有） |
| R2 卡住（p6 掛著但刪不掉，例如變成唯讀） | 重開；一直如此就重燒或換卡 | 同 R2 卡住 |
| R2x（卡不是這顆晶片的） | 把卡放回原節點，或重燒（既有） | 既有的 F5 identity |
| R2 卡在舊映像上（§14 降版） | 開回新的那一槽，或重燒 | 同 R2 卡住 |

**守兩端的條件**：`HEAD` 改成 factory 之後沒有任何程式會把它改回 gen（只有認領，而認領在 R1、R2、R2c、R2′ 都被拒絕：R1 靠 §3.3 的規則，其餘靠既有的「判定是 f1 才能認領」）。

**畫出來才發現的問題與改法**（v1 四個 + v2 三個）

1. R1 的 5 秒裡判定還是 `valid`、紀錄已讀成未認領 → 拿著 QR 的人可以在重開前認領。認領提交後 `HEAD` 回到 gen，`reset-progress` 留著（`commit.go:181-185` 只在提交前 HEAD 是 gen 時才刪）→ 變成 R0′，收尾不會做，前一位擁有者的日誌留給新擁有者。改法：§3.3 的規則。
2. helper 在提交後、重開前被結束，計時器沒了 → §3.3 的啟動規則。
3. 只改 `HEAD` 的話舊世代留在卡上（實機 §15 E1）→ 收尾第 1 步。
4. p6 壞掉時不能一直等 → v1 寫成「跳過 p6 並刪記號」，**審查 B 指出那是錯的**（crit 只管這次開機，下次開機就直接變未認領，日誌還在）→ v2：不刪記號（R2c）。
5. （v2）R1 原本靠記憶體旗標，同一個圈有兩種行為 → 改成只看 `factory｜valid` 這個組合。
8. （v3，審查 A-M1）v2 想讓 R1「對 provd 維持已認領」：provd 也看世代、而且回覆前就讓快取失效，維持不住；硬做會讓背景寫入把 `HEAD` 改回 gen → 整個拿掉，照實回報，OK 不保證。
9. （v3，審查 A-M2）收尾與身分載入會同時掛 p5 → p5 的兩小段在 `helper.flock` 下。
10. （v3，審查 B-M2 / A-m1）v2 的「紀錄標記後可找回」沒有找回的程式 → 用既有的移除流程，照實寫明不能找回。
6. （v2）「出廠待確認」（R2′）是能停留的狀態，v1 的圖直接跳過 → 補上；收尾的終點是 R2′，不是直接 R3。
7. （v2，審查 A）provd 不看判定：R1、R2、R2c 的節點照樣以未認領廣播，新手機認領被拒而且沒有原因 → §3.6 認領畫面的句子、§7 L6。

## 5. 依賴元件在每個狀態做什麼

| 狀態 | 依賴的元件 | 這個狀態持續期間它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| R0′（到下一次提交） | 全部 | 與 R0 相同；`reset-progress` 沒有人讀（HEAD 是 gen） | 沒有差別 | 下一次提交刪掉它 | FR-G6 |
| R1（通常 5 秒；重開失敗時到人拔電） | provd | 0.5–4 秒內發現狀態與世代變了：關掉擁有者連線，改以**未認領**廣播（`server.go:469,700-741`）；擁有者握手不再成立（沒有擁有者的 psk） | OK 可能收到也可能沒有；之後 App「正在確認…」 | 重開 | FR-G12、FR-N3 |
| R1 | helper 的動詞 | `stateChanging` 與 `ownerOpType` 裡的全部拒絕（`EState` → `E_REJECTED`）；唯讀的照實回未認領 | — | 重開 | FR-G4 |
| R1 | 想認領的新手機 | 找得到節點（未認領廣播）；`claim/finish` 得到 `E_REJECTED` | 「節點還沒準備好…一直不行請拔電再上電」 | 重開 | FR-A7、FR-N3 |
| R1 | 舊的 root SSH 連線、root 密碼、無線 | 還活著：上鎖計畫要到下一次開機才套用 | 節點看起來還在運作 | 重開；停住時到人拔電 | FR-N9 |
| R1 | joinwatch、autocommit | 判定 valid、已提交的槽、不在網路：照平常，不重開（`joinwatch:148-170`） | — | 重開 | 既有 |
| R1 | 燈號（meshled）、`halow-status` | 判定還是 valid：顯示與重設前相同（不顯示上鎖） | 燈號沒有變化 → 完成畫面的拔電提示 | 重開 | FR-N9 記下 |
| R1 | 維護模式、OTA 閘門（ota-gate） | 維護模式到期與閘門的寫入都要 store 有紀錄才寫 → 不寫；root 的 `sysupgrade` 照既有規則 | — | 重開 | FR-G13 |
| R1 | 這台的其他擁有者的手機（多位擁有者） | 擁有者握手不成立 → 節點頁「未知」→「再確認一次」→ 問過之後移除 | 「節點回報它已經恢復出廠」 | — | FR-A5 |
| R1 | App（原擁有者） | 三個證據在 R1 就成立（提交點已過）→ 移除紀錄、顯示完成與拔電提示 | 「已恢復出廠」 | — | FR-A3、FR-A4 |
| R1 停住 | App（原擁有者，已顯示完成） | 紀錄已移除，沒有可做的事；完成畫面寫了拔電 | 節點燈號沒變 | 人拔電 | FR-N9 |
| R2、R2c、R2x（R2 通常幾秒；R2c / R2x 到有人重開） | provd | **照樣以未認領廣播**（provd 只看紀錄的狀態，不看判定：`node/readonly.go:86-99`、`provd/server.go:564-575`） | — | 收尾做完 | FR-N4 |
| R2、R2c | 想認領的新手機 | 找得到節點；`claim/finish` 得到 `E_REJECTED` | 「節點還沒準備好，約一分鐘後再試」 | 收尾做完（R2c：重開且 p6 正常） | FR-A7、FR-N4 |
| R2、R2c | helper 的動詞 | 會改狀態的一律拒絕（既有：判定不是 valid / f1） | — | — | FR-G5 |
| R2、R2c | joinwatch | `factory-pending`、`f5 p6-broken` 都算上鎖：不重開（`joinwatch:142-166`） | — | — | FR-N4 讀它的 log |
| R2、R2c | 燈號（meshled）、`halow-status` | 上鎖；R2c 另有儲存故障（既有，讀 crit） | 燈號 | — | 既有 |
| R2、R2c | App（原擁有者，紀錄還在） | 三個證據成立 → 移除紀錄、顯示完成。提交點已過，所以這個判斷是對的 | 「已恢復出廠」 | — | FR-A4 |
| R2′（既有的出廠待確認） | 全部 | 既有；第二段不再讀見證 | — | — | FR-G3 |
| R3（到有人認領） | 原擁有者的 App（當時沒確認到） | 節點頁「未知」+「再確認一次」→ 證據成立 → 移除紀錄 | 見上 | 擁有者按，或手動移除 | FR-A5 |
| R3，已被別的手機認領 | 原擁有者的 App | 兩種握手都不成立（擁有者的 psk 不對；節點不再是未認領）→ 「不確定」不會自己消失 | 「未知」；說明寫「如果這台已經交給別人，可以從手機移除」 | 擁有者手動移除 | FR-A8 |
| F5 | 全部 | 既有 | 既有 | 重燒 | 既有 |

## 6. 中斷表

中斷 = 斷電，以及結束行程的訊號（TERM：procd 停止或重啟 helper，helper 收到後立刻結束、不跑收尾的程式碼，`cmd/batman-provhelper/main.go:386`；INT、HUP、PIPE 對這個 daemon 效果相同：行程在那一步結束）、當掉、第二個 helper（`helper.flock` 擋住）。

**`reset` 動詞（§3.3）**

| 做完這一步之後中斷 | 留下什麼（儲存的值；掛載、鎖、暫存檔、子行程） | 下一次執行或開機做什麼 |
|---|---|---|
| 0（檢查中） | 沒有 | 沒有發生過 |
| 1 的 tmp | `/v2/reset-progress.tmp`；**p5 可能還掛著可寫**（行程被結束時不卸載） | tmp：收尾與下一次提交的清理名單加上它。殘留的 p5 掛載：helper 啟動時先處理（卸載後再照常掛），否則唯讀掛載會失敗、§3.3 的啟動規則讀不到 `HEAD`。今天的程式沒有這一步 → 放在 `daemon()` 啟動第二段迴圈之前、`helper.flock` 下（§3.3）；FR-G11 與節點上的 FR-N11。鎖由核心放掉 |
| 1 完成 | R0′ | 節點照舊是已認領；下一次提交刪掉殘留；App 沒收到回覆 → 證據不成立（節點仍以已認領廣播）→ 「不確定」→ 再送一次照常 |
| 2 的 tmp | `HEAD.tmp` | 既有：下一次提交或收尾清掉（`commit.go:176`） |
| 2 完成（提交點） | R1；計時器還沒排 | 斷電 → 開機 → R2 收尾。行程被結束 → helper 再啟動 → 看到 `factory｜valid` → 排重開 |
| 3（已排重開） | R1 + 記憶體的計時器 | 同上 |
| 4（回覆送出前後） | 同上 | 節點一樣會重開；App 有沒有收到都走 §3.6 的同一條路 |

**收尾（§3.4）**

| 做完這一步之後中斷 | 留下什麼 | 下一次開機做什麼 |
|---|---|---|
| 1 的中途 | 部分 `gen-*` 已刪；p5 可能掛著可寫；`helper.flock` 由核心放掉 | `reset-progress` 還在 → 從頭重做；殘留掛載同上 |
| 2 的中途 | 部分日誌已刪；其他行程開著的日誌檔被刪掉後還在寫（寫進已刪的檔，重開後不見） | 重做；刪的是整個目錄的內容，再做一次結果相同 |
| 2 完成、3 之前 | `log/factory-reset.log` 已寫一行；p5 沒有掛著 | 重做第 2 步會把這次開機的新日誌連同那一行一起刪掉再寫一行（多刪了一次開機的日誌：接受） |
| 3 完成、4 之前 | p5 已無 `reset-progress`；RUNDIR `reset-pending` 還在 | 斷電：RUNDIR 不存在了，下次開機是 R2′ → R3。行程被結束：helper 再啟動時以 p5 為準，刪 RUNDIR 的檔（啟動時的對帳） |

每一個中間狀態都走向「再做一次」或「安全停住（上鎖、不能認領）」，沒有「記成做完但其實沒做」：`reset-progress` 是最後才刪的，而且 p6 沒清就不刪。

## 7. 跨元件對話（階梯圖）

圖：`255-owner-reset-ladders.svg`（v3）。四條線：手機 App、provd、helper、開機程序。

**每條線自己的限制**（都在圖上）

| 線 | 限制 | 出處 |
|---|---|---|
| App | 連線逾時 15 s / 20 s；握手回覆 8 s；沒有回覆時找節點的時間 = 回覆裡的 `expected_down_s`，沒有回覆就用 150 s | `app/lib/claim.dart:353,360`、`app/lib/src/nodelink/node_link.dart:224`、`node/sl3.go:66` |
| provd | 握手 10 s；已登入閒置 300 s；等 helper 330 s；nonce 55 s；每 4 s 問 helper 狀態（自己的動詞回覆後 0.5 s 內就問），狀態或世代變了就關掉現有連線 | `provd/server.go:22-32,469,517-541,700-741`、`session.go:694` |
| helper | nonce 60 s、只能用一次；重開 5 s 後、失敗再試一次；預告斷線 150 s | `node/node.go:299,604-623`、`rwrite/rwrite.go:372-401`、`node/sl3.go:66` |
| 開機程序 | 重開到判定 `f1` 實測 38 s；第二段與收尾每 60 s 一輪 | `probes/fr-probe-check1.txt`、`cmd/batman-provhelper/s89.go:86` |

`reset` 不會碰到頻率限制：一次對話只送 `op/nonce` 與 `reset` 各一個，helper 對擁有者動詞沒有每秒上限（有上限的是 `psks.get` 1/s、簽章 2/s、`claim.replay` 失敗 10/h：`node/sl3.go:115`、`node.go:339,504`）。App 測試用的假節點要照這些值與 nonce 的一次性（§15 假設 A5）。

**畫了哪些情況**

| 階梯 | 對方的狀態 | 內容 | 結尾：每一邊認為對方是什麼、實際是什麼 |
|---|---|---|---|
| L1 | R0 | 順利完成（OK 送到或沒送到是同一張圖的兩個分支） | App 驗到三個證據 → 認為「不是我的了」，實際節點在 R1 → R3：一致 |
| L2 | F4、試用槽、更新待套用、靜默、判定不是 valid | 對方回拒絕（含 provd 的碼轉換） | App 認為「還是我的」，實際節點沒變：一致 |
| L3 | R0 → R1 | 對方沒有回應，而且找不到節點（走遠了） | 時間到沒成立 → **不一致**（App 以為還是它的，實際節點是 F1 或 R1）→ 「不確定」與「再確認一次」 |
| L4 | R1、R2 | 對方中途重啟（helper、provd、斷電、App 被關）；重開失敗 | 節點到 R3 或停在 R1 / R2c；重開失敗時 App 已顯示完成而節點還帶著舊設定在跑：App 對「擁有者已忘記」的認知是對的，對「節點已上鎖」不是 → 完成畫面的拔電提示 |
| L5 | — | 對方有惡意，送格式正確的請求 | 見下 |
| L6 | R1、R2、R2c | 新手機來認領 | 新手機認為「還不能認領」，實際是收尾中或卡住：一致，但分不出是哪一種 → 句子裡的拔電提示 |

**信任邊界**（`255-threat-model.md` §2）：App ↔ provd 的箭頭是 **B5**；provd ↔ helper 是 **B6**；helper ↔ 卡是 **B8**（讀卡機那一側）。

每個邊界多畫的一種情況（L5）：
- B5，對方是沒有擁有者金鑰的手機：不是擁有者連線 → provd 回 `E_FORBIDDEN`，不轉給 helper。
- B6，provd 被入侵、自己送 `reset` 或重放錄下的：helper 自己驗擁有者簽章與 nonce → 拒絕。
- B6 → B5，provd 被入侵、假回 OK：沒有用，App 不靠 OK。其餘的情況：細節在私有 repo（Batman-P `evidence/v20/owner-reset/`）。
- B8，拿得到卡的人手寫 `HEAD=factory`：節點變 F1。等同重燒卡（既有的接受範圍）。

收到的每一份回覆，接收方怎麼用：OK 的鍵 6 → App 決定找多久；OK 本身不當成完成的證據。拒絕的碼 → §3.6 的四句話。未認領握手的憑證與 `id/prove` → 三個證據。

## 8. 節點狀態圖對照

對照 `v20/state-layout/lifecycle-states.md`（v4.7）。

| 狀態 | 這個改動在這裡做什麼 | 擁有者看到、能做什麼 |
|---|---|---|
| F1 未認領 | T8 的終點（R3）。第二段不再讀見證（§3.5） | 新擁有者掃機身 QR 認領 |
| F3 已認領 | T8 的起點（R0、R0′）：接受 `reset` | App「恢復出廠設定」 |
| F4 網路成員 | 拒絕 `reset` | App 不送請求，顯示「請先離開網路」 |
| F5 上鎖（各原因） | 拒絕（判定不是 valid）。恢復出廠不是 F5 的出口：F5 的節點沒有可驗的擁有者 | 既有：重燒 |
| F6 恢復原廠中 | = §4 的 R1、R2、R2c。圖上原本標 [2.0] 還沒做，這次做最小版 | R1：節點還在運作、以未認領廣播、不能認領；R2 / R2c：上鎖，新手機認領得到「還沒準備好」 |
| 試用槽（S-slot） | `reset` 拒絕（`E_BUSY`，既有）；收尾在試用槽不做，等回到已提交的槽 | App「節點正在更新，稍後再試」 |
| S-ota（維護模式） | 不擋；重開結束維護模式 | — |
| S-helper-idle（helper 不服務） | `reset` 送不到 helper；收尾照做（不依賴身分載入） | App 既有的「節點暫時無法處理」 |
| 出廠待確認 | = R2′：收尾做完會先經過這裡 | — |
| 出廠不可信 | **取消**（§3.5） | — |

## 9. 基準文件更新

節點狀態圖（本機與私有 repo）在設計凍結時改（v4.8，2026-12-05 已改）。公開的基準文件帶著對 main 的原始碼佐證（`[V file:line]`、「對到 main …」），它們寫的是現況：**隨實作的 PR 一起改**，那時它們的佐證才是真的；協定文件、CDDL 與測試向量同理（先改會讓 vectors 的 CI 與文件都不符合程式）。合併這份設計的 PR 只加設計本身與圖。

| 基準文件 | 改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md`（+ `.svg`） | T8 列改成這份設計的最小版（授權改成「擁有者簽章 + 一次性 nonce」，不再寫綁定 HEAD）；F6 的定義改成 §4 的 R1 / R2 / R2c；§3「出廠不可信」那一列刪掉；TF 標「不做（寫入模式已在 S7 拿掉）」；T2 的例外句改短；S-root 的 `--seed/--reformat` 那一句更正；**TM0 列的「給過 root 之後，恢復信任只能 T8 或重燒」改成「只能重燒」**（這一版的 T8 不清 overlay） |
| 威脅模型 `255-threat-model.md` | B6 的 STRIDE 加一項（私有附錄）；S13（「`reset` 不存在」）改成現況；F11 / L7 / L15 加上這一版做了什麼；R66 標「部分達成」並指到 私有附錄 的清單；R59、R67 標「這一版沒有達成」；R67 的節點側見證註明已取消。不新增邊界或流程編號 |
| 安全架構 `security-architecture.md` | §8 重置表第 2 列改成現況（清什麼、留什麼；**「留：入庫次數」不成立：它在紀錄裡，兩種節點都歸零**）；I-4（試用槽不寫 R）加一句「收尾也守這一條」；I-11 與擁有權表裡 `prov-state` 的文字更正；§13 過時註解那一項隨程式刪除而結案 |
| `255-state-layout.md` | §5 第二段（不讀見證；crit 先於收尾中）、§5 / §10 裡 v1.6 卡靠見證擋的那一句、§8、§9、§14 的 `reset-progress` 格式那一項，改成這份設計 |
| `219-protocol.md`（+ CDDL、測試向量） | `reset` 那一列（第 185、234 行兩處）：不再是 `E_UNSUPPORTED`；請求與回覆的形狀（§11） |
| 跨元件階梯圖的基準 | 還沒有基準檔。`owner-reset-ladders.svg` 的 L1（握手 → nonce → 擁有者動詞 → 重開）寫成可以直接當第一份基準：凍結時新增 `v20/state-layout/ladders/owner-op-reboot.svg` |

## 10. 擁有權

| 資源 | 唯一可以改的 | 其他（唯讀） |
|---|---|---|
| `/v2/HEAD`、`gen-*`、`reset-progress` | helper 行程，都在 `helper.flock` 下：`reset` 的寫入經 `rwrite.Store`（它的背景寫入都要 store 有紀錄才寫 → R1 之後不會動 `HEAD`）；收尾是同一把鎖下的另一段程式，只刪（`gen-*`、`reset-progress`），只在 `HEAD=factory` 時 | S11（converge）讀；身分載入唯讀（同一把鎖） |
| RUNDIR `verdict` | S11 寫第一段；helper 寫第二段（既有的交接：只會更嚴） | joinwatch、autocommit、`halow-status` 讀；**provd 不讀** |
| RUNDIR `reset-pending` | S11 在開機時建立；helper 刪：收尾完成時，以及第二段把判定改成 f1 / f5 時（既有的 `writeVerdict`，`converge.go:266-274`）。建立在 helper 啟動之前，時間不重疊 | 第二段讀 |
| p6 `log/`、`crash/` | 各自的寫入者（joinwatch、autocommit、ota-trace、關機紀錄…） | 收尾**只刪**（像 logrotate），只在 R2；讀者 joinwatch、autocommit 的計數從頭算（§3.4） |
| p6 `state/mesh-*`、`ota-armed.mesh` | 既有寫入者；`network.leave` 已經會刪前兩個（`main.go:226-233`） | 收尾只刪 |
| p6 `log/factory-reset.log` | helper（收尾） | 人讀 |
| 重開 | helper：`reset` 經 `rwrite` 的排程；啟動時的補排用同一個政策（兩者不會同時：一個在請求裡、一個在啟動時）→ `batman-slot reboot committed`（既有） | — |
| 手機上的節點紀錄 | App（既有的移除流程） | — |

沒有兩個寫入者同時改同一個資源。

## 11. 契約

| 介面 | 誰寫 / 誰讀 | 格式與何時有效 | 缺、過期、壞掉時 | 誰寫得了 | 另一側的讀者與它的測試 |
|---|---|---|---|---|---|
| `reset` 請求 | App 寫；provd 檢查角色後轉；helper 讀 | envelope type `reset`，內容只有鍵 31 的 owner-op；nonce 60 秒內、一次 | 多餘的鍵、型別不符、簽章或 nonce 不對、不是擁有者連線 → 拒絕（關閉） | 有擁有者金鑰的手機 | provd：FR-P1；helper：FR-G1、FR-G2 |
| `reset` 的 OK | helper 寫；provd 原樣轉；App 讀 | `{5: uint 秒, 6: uint 秒}`；**可能送不到** | 沒收到、或讀不到鍵 6 → 找節點用 150 s；OK 不當成完成的證據 | helper | App（Rust flow）：FR-A1，用協定測試向量（節點端同一筆） |
| `reset` 的拒絕 | helper 寫；**provd 轉換**（`session.go:595-610`）；App 讀 | App 看得到的只有 `E_FORBIDDEN`、`E_BUSY`、`E_STORAGE`、`E_REJECTED`（沒有原因） | 不認得的碼 → `E_REJECTED` 的句子、紀錄不動 | helper、provd | provd 的轉換：FR-P2（每個 helper 碼一例）；App：FR-A2（App 實際收得到的四個碼各一例） |
| helper 回給 provd 的節點狀態、世代、擁有者清單、psk | helper 寫；provd 讀，狀態或世代變了就關連線 | 既有，**照實**：提交後 = 未認領、世代 0、沒有擁有者 | 既有（讀不到 → provd 用快取） | helper | provd：FR-G12（真的 node + store 接真的 provd：提交後改以未認領廣播、擁有者握手不成立、`claim/finish` 被拒） |
| `/v2/reset-progress` | helper 寫；`rstore.resetPending` 讀（只看在不在，`rstore.go:226-229`）；收尾讀 | 三行文字；HEAD 是 factory 時有效 | 讀不到（存在但讀錯）→ 當成在（既有）；內容壞掉 → 收尾照做全部步驟；HEAD 是 gen 時 → 忽略，下次提交刪 | root、拿得到卡的人 | S11：既有 `rstore` 測試 + FR-G6；收尾：FR-G7 |
| `HEAD` = `factory N` | helper 寫；S11 讀 | 既有格式 | 既有（壞掉 → F5） | root、拿得到卡的人 | 既有 `rstore` 測試 |
| RUNDIR `reset-pending` | S11 寫；第二段讀；helper 刪 | 存在 = 收尾中 | 既有 | root | FR-G5 |
| RUNDIR `batman-storage.crit` | `p6.sh` 寫；第二段與收尾讀 | 這次開機有效（既有） | 不存在 = 沒有故障 | root | FR-G8 |
| p6 `state/prov-state` | —（第二段與 `prov-lock.sh` 不再讀） | — | — | — | autocommit 仍讀第 4、6 欄：不變（`255-sl7-trace.md` M3、M4） |
| p6 `log/boot-reasons.log`、`join.log` | joinwatch 等寫；joinwatch、autocommit 讀；收尾刪 | 既有 | 不存在 = 計數從頭（既有的行為） | root | FR-N1 讀收尾後兩者的 log 沒有錯誤 |
| 未認領的握手 + 節點憑證 + `id/prove` | provd / helper 寫；App 的找法讀 | 既有（協定 v2）；握手成功、`verify_pinned` 通過、`id/prove` 驗過，三個都成立才算 | 任何一個不成立 → 不算完成 | 有節點私鑰的一方（其餘見私有附錄） | App：FR-A4（正例 + 三個負例） |

改了既有介面意義的：第二段對 `prov-state` 的讀取（拿掉；另一個讀者 autocommit 不受影響）、第二段裡 crit 與收尾中的先後。

## 12. 指令 × 欄位

| 欄位 | 是秘密？ | 來自網路？ | 能退回？ | 寫入者（這次新增的粗體） |
|---|---|---|---|---|
| `HEAD` | 否 | 否 | **`reset` 不能退回** | 提交（各動詞）、**`reset`（改成 factory）** |
| `gen-*`（`auth.cbor`、`cfg.cbor`） | 是 | 部分 | 否 | 提交；**收尾刪全部** |
| `reset-progress` | 否 | 否 | — | **`reset` 建立；收尾刪**；提交刪殘留 |
| `identity/` | 檔案節點是 | 否 | — | 第一次開機（不變；`reset` 不碰） |
| p6 日誌、當機紀錄 | 可能含前擁有者的操作痕跡 | 否 | 否 | 各寫入者；**收尾刪** |
| p6 網路標記 | 否 | 是 | 否 | 入網 / 離開；**收尾刪** |
| p6 `prov-state` 第 3 欄 | 否 | 否 | — | ~~`SetLastKnown`~~（拿掉） |
| 手機的節點紀錄 | 是 | 否 | 否（這一版沒有找回） | 認領；既有的移除；**恢復出廠的證據成立後走既有的移除** |

## 13. 功能 × 功能

| 與什麼 | 規則 |
|---|---|
| OTA 試用槽 | `reset` 拒絕；收尾不做，等已提交的槽 |
| OTA 已 arm / 更新待套用 | 拒絕 |
| 變更等重開中（C9） | 拒絕；`reset` 自己沒有「同一個請求重送」的回覆：提交後重送會被 §3.3 的規則拒絕，App 走 §3.6 的找法 |
| 維護模式 | 不擋；重開結束它；稽核紀錄 `auth.last_maint` 隨世代刪除 |
| 無線電靜默 | 拒絕 |
| 網路成員 / 待套用的網路更新 | 拒絕；先 `network.leave`（它會清 pending） |
| SL-7 自動試另一槽 | 只在 `f5 too-new / broken` 觸發；R2c 是 `f5 p6-broken` → 不觸發 |
| joinwatch 的有限重開 | R1 是 valid 且不在網路、其餘是上鎖 → 都不觸發 |
| 晶片節點的身分 | R 的 `node_id` 留著；開機時與晶片比對照舊（`identity_se.go:126-160`）；`se-burn` 在 `ResetPending` 時照舊拒絕（`seburn_se.go:71`） |
| 檔案節點的身分 | `/v2/identity/` 留著；`ResetPending` 時不產生新身分（`identity.go:71`） |
| 主機金鑰 | 隨世代刪除；再認領時產生新的（實機 §15 E1） |
| 認領 | R1（新規則）、R2、R2c、R2x、R2′（既有：判定不是 f1）拒絕；R3 照舊 |
| p6 crit | 收尾不刪記號 → R2c；第二段 crit 優先 |
| 延續值的背景提交（`rwrite.Carry`）、稽核、OTA 閘門 | 要 store 有紀錄才寫；HEAD 是 factory 時不寫（`rwrite.go:305,346,411,563,590`、`carry.go:30`；FR-G13 確認） |
| 身分載入（開機時掛 p5） | 與收尾的 p5 段同一把 `helper.flock`，不會同時掛 |

## 14. 生命週期

| 路徑 | 今天 | 改了之後 | 測試 |
|---|---|---|---|
| 新卡第一次開機、認領 | F1 → 認領 | 不變（第二段少讀一個檔） | 既有認領測試；FR-G3 |
| 一般開機、啟動 | 判定照 `HEAD` | helper 啟動多三件（都在第二段迴圈與身分載入之前、鎖下）：殘留的 p5 掛載、`factory｜valid` 補排重開、RUNDIR 對帳 | FR-G6、FR-G9、FR-G11 |
| 新 App 對沒有這個改動的舊節點 | — | `reset` 得到 `E_UNSUPPORTED` reason 9 → 「請先更新」 | FR-A2 |
| 從 v1.6 升上來、沒有 `/v2/HEAD` 的卡（bench） | 見證是 claimed / member → `f5 factory-untrusted` | → `f1`（§3.5） | FR-G3 |
| 正常關機、停止 helper | — | R1 時停 helper：再啟動後補排重開 | FR-G9 |
| 重開 | — | R1 → R2 → R2′ → R3 | FR-N1 |
| 升級（OTA） | — | 試用中與待套用時拒絕；恢復出廠後的節點沒有擁有者，不能更新（既有） | FR-G2 |
| 降版到沒有這個改動的版本 | — | 舊映像在 R2 開機：認得 `ResetPending`、沒有收尾 → 一直等（上鎖、不能認領）。出口：開回新的槽或重燒。發生條件：恢復出廠後、收尾前被人切到舊槽。v3.0 前不對外，場上沒有舊映像 | 不測（寫明） |
| 當機、反覆當機 | — | helper 在 R1 / R2 當掉：§6；procd 重啟它 | FR-G9、FR-G7 |
| 斷電 | — | §6 兩張表 | FR-N5（提交後斷電）、FR-G7（收尾每一步之後中斷） |
| 依賴重啟：provd | — | 連線斷，App 走找法 | FR-A4 |
| 依賴活著但不服務：helper 不服務（S-helper-idle） | 動詞送不到 | `reset` 送不到；收尾與補排重開照做（都不依賴身分載入） | FR-G14 |
| 依賴：p6 沒掛上 / 壞掉；p5 掛不上 | — | 等 / R2c / 等（§3.4） | FR-G8、FR-N6 |
| 每個平台 | — | 檔案節點（47ee）與晶片節點（第三台）各跑一次 FR-N1；CM4、Pi 3 不在這一版 | FR-N1、FR-N2 |

## 15. 假設與證據

**實機**（2026-12-05）

- E1 `probes/fr-probe-write.txt`、`fr-probe-check1.txt`、`fr-probe-check2.txt`（47ee，檔案映像 `2.0.2-wsl.2`）：只把 `HEAD` 從 `gen 5` 改成 `factory 5` 後重開 → 38 秒後判定 `f1`；converge 的紀錄 `carried keys for factory-pending rewritten: uci [wireless.@wifi-iface[0].key wireless.@wifi-iface[0].disabled] files [etc/shadow]`；root 欄位 `!`；`gen-5` 還在 p5。手機用同一張 QR 重新認領成功，節點 `claim generation 6 reported ok`，`gen-5` 被回收，兩個主機金鑰檔被改寫。
- E2 `probes/fr-reality-6c89.txt`、`fr-reality-47ee.txt`：兩台 p6 `state/` 都沒有 `prov-state`；`log/`、`crash/`、`state/` 是 `drwx------ root`。
- E3 同一次探測：手機上的舊紀錄刷新 30 秒一直顯示「未知／上次讀取 13:29」。
- E4 同一次探測：重新認領後 `/etc/config/wireless` 裡 AP 那一段的 `ssid` 還是舊的名稱，`disabled '1'`、沒有密碼欄位；認領的初始設定只取國家與頻道（`ckeys/plan.go:48-72`）。

**程式**（main `f58bdf3e`）：`provd/session.go:60-92,595-610,650-651`、`provd/server.go:22-32,564-575,700-741,779-781`、`node/readonly.go:86-99`、`node/sl3verbs.go:118-150`、`node/node.go:232-256,584-625`、`rwrite/rwrite.go:198-262,372-423`、`rstore/rstore.go:126-154,226-229`、`rstore/commit.go:168-185,254-263`、`converge/converge.go:263-270`、`stage2/stage2.go:47-76`、`cmd/batman-provhelper/s89.go:53-97`、`cmd/batman-provhelper/main.go:386`、`ckeys/desired.go:52-67`、`ckeys/uci.go:366-373`、`cmd/batman-provhelper/identity.go:55-100`、`identity_se.go:100-160`、`files/usr/bin/joinwatch:100-170`、`files/usr/lib/batman/p6.sh:9-13`、`app/lib/claim.dart:67,333-380`、`app/lib/ui/more_pages.dart:176-182`。

**還沒有證據的假設**（實作時補，各有測試；都是實作細節，不改結構）

| # | 假設 | 怎麼補 |
|---|---|---|
| A1 | 晶片節點在 `HEAD=factory`、R 有 `node_id` 時照常服務並回到 `f1`（讀程式是：`identity_se.go:126-160` 只在沒有 `node_id` 時看 `ResetPending`） | FR-N2，第三台 |
| A2 | `daemon()` 在啟動第二段迴圈之前，可以在 `helper.flock` 下唯讀掛 p5 讀 `HEAD`，並讀到 RUNDIR 的判定（`settledCode`；身分載入用同樣的掛法，`identity.go:38-58`） | FR-G9 |
| A3 | 刪掉其他行程開著的日誌檔不會讓那些行程出錯 | FR-N1 讀收尾後的 logread；實作時讀各寫入者 |
| A4 | App 可以用既有零件組出「未認領握手 + `verify_pinned` + `id/prove`」（審查 A 第二輪讀過：`noise.rs:47-48,88`、`nodecert.rs:413`、`loginflow.rs:19` 都在，要新寫一小段流程；`claim.dart:333-380` 的找法只比後四碼，不能直接用） | FR-A4 的負例擋住只比後四碼的寫法 |
| A5 | App 測試用的假節點沒有實作 nonce 一次性與 60 秒、也沒有「狀態一變就關連線」 | 實作時查 `app/test`；缺就照 `node.go:299,604-623`、`server.go:700-741` 補，值註明出處 |
| A6 | `batman-slot reboot committed` 在已提交的槽上、判定 valid 時會成功 | E1 的認領重開就是它 |
| A7 | helper 啟動時遇到殘留的 p5 可寫掛載可以安全卸載（沒有別的行程用 p5） | FR-G11（主機）、FR-N11（節點，用既有的 seam 結束點） |
| A8 | （v2 的假設，**已證明是錯的並拿掉**：provd 回覆前就讓快取失效並重問，`session.go:694`、`server.go:469,486-505`） | — |
| A9 | OK 回覆在 provd 關連線之前送得到的比例（兩個 goroutine 在搶）：不知道。設計不靠它 | FR-N3 量 20 次，記下比例 |
| A10 | 收尾刪 p6 幾萬個檔的時間，以及它對 helper 開始服務的影響（收尾清 p6 時不拿鎖，理論上不擋身分載入） | FR-N2 前在 `log/`、`crash/` 放幾萬個檔，量到 `serving` 與 `f1` 的秒數 |
| A11 | overlay 裡 openmanetd 的設定與資料庫裡有什麼（沒有讀過內容） | FR-N10 的真值搜尋 |

## 16. DFD 與信任邊界

碰到的邊界（`255-threat-model.md` §2）：**B5**（手機 ↔ provd，新增一種請求；同一個請求經 **B11** 的本機 AP / 8095 通道也到得了，檢查相同）、**B6**（provd ↔ helper，新增一個動詞）、**B8**（讀卡機 ↔ 卡：`reset-progress` 與 `HEAD=factory` 是卡上可以手寫的值）。
碰到的流程（§5.6）：**F11** 恢復出廠與轉賣；生命週期 **L7**（恢復出廠）、**L15**（恢復出廠被中斷）。
新元素：helper 的收尾（root，開機時跑，讀卡上的 `reset-progress`）。沒有新的行程、連接埠、檔案權限。

## 17. STRIDE 與 18. 安全

逐邊界的 STRIDE 表、逐一行為者的分析、恢復出廠之後留在機器上的東西的完整清單，以及這一版接受的殘餘風險，在私有附錄（Batman-P `evidence/v20/owner-reset/`；公開 repo 不放還沒修的弱點）。公開這裡只寫結論：

- **授權**：`reset` 只有擁有者連線可以送，helper 自己驗擁有者簽章與一次性 nonce；provd 不能代送、重放無效。
- **失效模式**（失敗時 fail-secure）：檢查不過 → 不寫；提交後 → 這次開機拒絕認領與所有變更、下次開機上鎖直到收尾做完；收尾做不完（p5、p6、試用槽）→ 維持上鎖、不能認領；`reset-progress` 讀不到 → 當成在。一個 fail-open 的地方：`reset-progress` 內容壞掉時收尾照做，因為擋住等於拿得到卡的人可以讓節點永遠停在收尾中。
- **權限**：helper 以 root 跑（既有）；收尾只刪固定的幾個位置，以目錄描述元操作，不跟符號連結、不跨掛載點；沒有新的 setuid、沒有新的 socket。
- **秘密**：這個改動不產生新的秘密；`reset-progress` 與日誌裡不寫任何秘密或擁有者的識別。
- **這一版是「忘記擁有者」，不是清除**：威脅模型的 R66 只達成一部分，R59、R67 這一版沒有達成；App 在按下去之前明講，交給不信任的人請重燒或換卡。何時補在 §20。
- **手機紀錄**：App 自己驗到三個證據才移除紀錄；這一版沒有找回被移除的紀錄（§20）。
- **負向測試**：FR-G1、FR-P1、FR-G4、FR-G8、FR-G10、FR-A4、FR-N7、FR-N10（§19）。

## 19. 測試（凍結後展開成追溯表；每一項都有負對照）

主機（Go）：
- FR-G1 `reset` 的授權：無簽章 / 錯簽章 / 重放 / 非擁有者 → 拒絕、沒有寫入。負對照：拿掉驗簽 → 測試失敗。
- FR-G2 條件表 §3.2 每一列一例。
- FR-G3 第二段：`prov-state` 是 claimed / member / 壞掉 / 不存在 → 都是 `f1`（今天前三種是 `f5 factory-untrusted`：這就是負對照）；含沒有 `/v2/HEAD` 的 v1.6 卡一例。
- FR-G4 `factory｜valid` 時 `stateChanging` 與 `ownerOpType` 兩張表裡的每一個動詞被拒（清單由表產生，不手抄），含 `claim.verify`、`claim.replay`、`update.*`、`bulk.*`、`net.apply` 的 `network/update`；維護模式開著時一例。負對照：拿掉規則 → 認領成功、HEAD 回到 gen、`reset-progress` 留著、收尾沒有做（R0′）。
- FR-G5 R2：動詞被拒；第二段在收尾沒做完時不判 f1。
- FR-G6 S11：`HEAD=factory` + `reset-progress` → factory-pending、`ResetPending`、上鎖；`HEAD=gen` + `reset-progress` → valid，下一次提交刪掉殘留。
- FR-G7 收尾：每一步之後中斷再跑一次 → 結果相同；`reset-progress` 內容壞掉 → 照做；每一步之後檢查 `reset-progress` 還在，最後才刪。
- FR-G8c crit 而且 p5 掛不上 → 仍判 `f5 p6-broken`（不是一直等）。開到的 `log/` 不在 p6 上（`st_dev` 不同）→ 當成沒掛上、不刪記號。
- FR-G8b 收尾第 2 步有一個刪除失敗（p6 唯讀）→ `reset-progress` 還在、不判定；`factory-reset.log` 寫不進去（空間滿）→ 第 3 步照做、判 `f1`。identity 旗標在收尾做完之前舉起 → `f5 identity`、`reset-progress` 還在；在收尾做完之後舉起 → `f5 identity`、沒有 `reset-progress`。
- FR-G8 p6 有 crit → `gen-*` 已刪、`reset-progress` **還在**、判定 `f5 p6-broken`；下一輪（模擬下一次開機、沒有 crit）→ 清 p6、刪記號、`f1`。p6 沒掛上、p5 掛不上、試用槽 → 不刪記號、不判定。負對照：v1 的做法（crit 時刪記號）→ 第二次開機直接 `f1` 而日誌還在。
- FR-G9 helper 啟動：`factory｜valid` → 補排重開，早於第二段迴圈與身分載入，身分載入失敗時也照排；兩次失敗後放棄。負對照：沒有這條規則 → 不重開。
- FR-G10 收尾與寫 log 不跟符號連結、不跨掛載點：`log/` 底下的符號連結指向 p6 以外、`factory-reset.log` 預先放成符號連結、預先放成指向別處檔案的硬連結 → 三種的目標都沒被動。
- FR-G11 helper 啟動時 p5 還掛著可寫 → 在第二段迴圈之前卸載，之後照常讀到 `HEAD`。負對照：今天的程式 → 唯讀掛載失敗。
- FR-G12 真的 node + store 接真的 provd：`reset` 提交後 provd 改以未認領廣播、擁有者握手不成立、未認領握手的 `claim/finish` 得到 `E_REJECTED`；OK 有沒有送到都算過（記下來）。負對照：拿掉 R1 的規則 → `claim/finish` 成功。
- FR-G13 HEAD 是 factory 時 `rwrite` 的背景寫入（延續值、重開失敗的紀錄、稽核、關閉時的寫入、ota-gate、維護模式 24 小時到期）都不寫，`HEAD` 維持 factory。
- FR-G14 helper 不服務（身分載入失敗）時收尾照做；收尾與身分載入並行起跑一例：兩邊都完成，沒有掛載失敗。
- FR-P1 provd：`reset` 四種角色各一例（匿名、成員、管理員、擁有者），只有擁有者連線可以送、原封轉給 helper；經 8095 通道一例；`route_test.go:71` 那一例（今天期待 `E_UNSUPPORTED`）改掉。
- FR-P2 provd 的碼轉換：helper 的每個碼對到 App 看到的碼。

App：
- FR-A1 Rust flow：`reset` 的請求與 OK（協定測試向量一筆，節點端同一筆）。
- FR-A2 App 實際收得到的五個碼（`E_FORBIDDEN`、`E_STORAGE`、`E_UNSUPPORTED`、`E_BUSY`、`E_REJECTED`）各對到一句話；`E_BUSY`、`E_REJECTED`、不認得的碼先跑找法：假節點已提交而回 `E_BUSY` → 照完成處理（負對照：把 `E_BUSY` 當成沒發生的寫法 → 紀錄留著、測試失敗）。
- FR-A3 收到 OK 但證據還沒成立 → 紀錄不動、顯示「正在確認」；證據成立 → 走既有的移除流程、顯示完成與拔電提示；時間到 → 「節點回報已恢復出廠，但還沒確認到」、紀錄不動。負對照：只憑 OK 就移除的寫法 → 假節點回 OK 但仍以已認領廣播時測試失敗。
- FR-A4 沒有回覆 → 紀錄不動 → 三個證據成立 → 移除。負例各一：只有後四碼相同的冒充者；同一台但仍以已認領廣播；DAC 與釘住的不同；`id/prove` 簽章不對。
- FR-A5 節點頁「再確認一次」：對未知的節點跑同一段找法；證據成立 → 先問、確認後才移除；移除失敗（拿不到 lease、留不了副本）→ 既有的句子、紀錄不動。
- FR-A6 成員節點：不送請求、顯示「請先離開網路」。
- FR-A7 認領時對未認領節點收到 `E_REJECTED` → 「還沒準備好」。
- FR-A8 節點已被別的手機認領：兩種握手都不成立 → 「不確定」+ 可以手動移除的說明。
- App 測試用的假節點：提交後 4 秒內關掉擁有者連線並改以未認領廣播（`server.go:469,517-541,700-741`）、nonce 一次性與 60 秒（`node.go:299,604-623`）、握手每分鐘 20 次（`server.go:37`）、`id/prove` 每條連線一次（`session.go:769-773`）、`sign.session` 每秒 4 次、匿名連線閒置 30 秒；OK 送到、沒送到、回 `E_BUSY` 三種都要有。App 找法的間隔定為 5 秒一次（150 秒內最多 30 次握手，低於每分鐘 20 次的上限）。

真機（47ee 檔案節點、第三台晶片節點；結果進私有 repo）：
- FR-N1 手機 App 走完整流程 → 節點 `f1`、p5 沒有 `gen-*`、p6 `log/` 只有 `factory-reset.log` 與這次開機的新檔、root `!`、joinwatch 與 autocommit 的 log 沒有錯誤 → 同一支手機用同一張 QR 再認領。
- FR-N2 同上，晶片節點（假設 A1）；先在 p6 `log/`、`crash/` 放幾萬個檔，量到 helper `serving` 與判定 `f1` 的秒數（假設 A10）。
- FR-N3 R1 的 5 秒內用測試工具送認領 → 拒絕（`E_REJECTED`）。另外用手機 App 做 20 次恢復出廠，記下 OK 送到幾次；每一次 App 都要走到「完成」。
- FR-N4 讓收尾停在 R2（p6 暫時不掛）→ 以未認領廣播、認領得到「還沒準備好」、joinwatch 不重開、掛上後 60 秒內到 `f1`。
- FR-N5 提交後 2 秒內用 Shelly 斷電（47ee）→ 上電 → 收尾 → `f1`。
- FR-N6 p6 crit（47ee，照 `255-sl4-p6-crit.md` 的做法）→ `f5 p6-broken`、`reset-progress` 還在；復原 p6 後重開 → `f1`、日誌已清。破壞性：做之前列出副作用並問使用者。
- FR-N7 沒有金鑰的工具送 `reset` → 拒絕。
- FR-N8 手機在送出後立刻關藍牙 → App 顯示「不確定」→ 開藍牙「再確認一次」→ 問過之後紀錄移除。
- FR-N9 讓 `batman-slot reboot` 失敗（bench：tmpfs bind mount 一個回傳非 0 的替身）→ 兩次嘗試後停在 R1：以未認領廣播、認領被拒、App 已顯示完成與拔電提示、`logread` 有放棄的那一行；復原後重開 → 收尾 → `f1`。
- FR-N10 殘留清單的驗證（用真的值，不用自己放的標記）：恢復出廠前從節點記下真的值——擁有者公鑰、tag key、root 密碼雜湊、SSH 公鑰、主機公鑰、手機 Wi-Fi 的名稱；另外讓節點先入過一個測試網路再離開，記下那個 mesh 密碼與 net id（值只留在節點上的暫存檔與私有紀錄，不印出來）。另外記 adv key、擁有者的 EncPub、手機 Wi-Fi 的密碼；每個值用它在各處出現的編碼去找（原始位元組、hex、base64、uci 的字串）。**搜兩次**：第一次在收尾做完、還沒有人認領時（R3）——負對照在這裡判，因為認領的提交自己也會刪舊世代（`commit.go:158-180`，E1），等認領後才搜就測不到收尾；第二次在另一支手機認領之後，並記下私有附錄指定的服務有沒有被啟動。兩次都以 root 搜兩個槽的 overlay、p5、p6、開機分割區的檔案；原始分割區另搜一遍，只做紀錄（被刪檔案的殘留都對到第 2 點，不拿來判定）。**檔案層的每一個命中都要對得到 私有附錄 的一項，對不到就是 FAIL**；私有附錄 說會清掉的位置有命中也是 FAIL。負對照：不做收尾第 1 步 → R3 那一次在 `gen-N/auth.cbor` 找到擁有者公鑰 → FAIL。這個測試從 v2.0 起每一版都跑；v3.0 的標準收緊成「只剩刻意保留的項目」（#256 的驗收）。
- FR-N11 helper 在寫完 `reset-progress` 後、提交後、收尾第 1 步中各被 TERM 一次（既有的 seam 結束點）→ 再啟動後的行為照 §6，沒有掛載失敗。提交後那一次用手機 App 送：App 收到 `E_BUSY` → 找法 → 完成。

## 20. 沒做、留下的，以及何時補（使用者 2026-12-05 定；已記在 #255、#256、#95）

| 要補的 | 何時 | 掛在哪 | 前提 |
|---|---|---|---|
| 晶片端：恢復出廠後晶片裡留什麼、刪除要什麼授權、入庫次數 | v2.2 | #426（O-23） | 認證晶片的評估板 |
| 開機驗證選型（沒有它，清 overlay 也擋不住有 root 的前擁有者改系統分割區） | 沒有排版本，之後另外討論（使用者 2026-12-05：驗證不過就不開機不對，應該有一個最小模式） | 現在只在 #256 的調查清單 | 那次討論 |
| 多位擁有者時誰可以恢復出廠、清哪些人的資料 | v2.5 成果三 | #95 | #52 |
| 清目前槽的 overlay（接 OpenWrt 的 `.fs_state` PENDING）、處理另一槽 | v3.0 | #256（已加一項） | 開機驗證選型定案 |
| 按鍵恢復出廠、轉讓檢查清單的畫面、找回被移除的手機紀錄 | v3.0 | #256 | 新 HAT |
| 整體驗收：FR-N10 的標準收緊成只剩刻意保留的項目 | v3.0，對外之前 | #256 驗收（已加一項） | 以上做完 |

不綁版本的兩條：之後每張把新資料放上節點的單，在自己的設計裡寫恢復出廠時留或清（使用者 2026-12-05）；v3.0 之前 App 明講「這不是清除」，交給不信任的人一律重燒。

這一版已知而接受的：R1 停住（重開失敗）只有拔電這個出口；降版後卡在 R2（§14）；新手機在 R1 / R2 / R2c 分不出「再等一下」與「卡住了」；p5 的 v1.6 舊檔與容器資料不清。

## 21. 審查紀錄

| 輪 | 版本 | 審查 A | 審查 B |
|---|---|---|---|
| 1 | v1 | APPROVE-WITH-CHANGES（0 BLOCKER） | APPROVE-WITH-CHANGES（0 BLOCKER） |
| 2 | v2 | APPROVE-WITH-CHANGES（0 / 2 / 7） | APPROVE-WITH-CHANGES（0 / 2 / 8） |
| 3 | v3 | APPROVE-WITH-CHANGES（0 / 0 / 10） | APPROVE-WITH-CHANGES（0 / 0 / 12） |

使用者 2026-12-05 決定在兩輪上限之外再審第三輪。第三輪兩位都寫明沒有 design 層級的 BLOCKER / MAJOR、可以凍結；標 design 的 MINOR 已改進本文，標實作細節的進實作 PR 的檢查清單，各帶測試。六份報告、逐項對照表（v1 → v2 → v3）與實作清單在私有 repo（Batman-P `evidence/v20/owner-reset/`）。

三輪都是讀原始碼的審查：沒有實機、沒有跑測試。實機的部分由 §19 的節點測試補，§15 的假設各有對應的測試。
