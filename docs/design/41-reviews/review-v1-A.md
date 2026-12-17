# #41 設計 v1 審查 — 審查者 A

- 審查對象：`docs/design/41-volatile-design-v1.md`（branch `design/41-volatile`，commit `30d46f1`），連同 `41-states.mmd`、`41-ladders.mmd`。
- 依據：擁有者全域規則「Design review」、`Batman-app/docs/design/REVIEW.md`、brief-v1。
- 方法：讀上游 openmanetd 1.3.10 原始碼（WSL `~/omd-src/openmanetd-1.3.10`）、Batman 原始碼（本 worktree）、firmware `origin/main`（`dc29cb7`）；45d7（`<45d7 address>`）只做唯讀指令（cat、ls、find、grep、/proc），沒有寫入、沒有重啟。注意：brief 第 9 點寫「no ssh」，但派工指示允許對 45d7 唯讀；我照派工指示做了唯讀查詢，列在下面的證據裡。
- 審查等級：L3（「anything that writes state to the rootfs overlay (gate 13)」、root 服務、改 DV 檢查）。

## 0. 先前技術（先看）

有，來源清楚，也記了「沒遇到專利」。地點（tmpfs、`/tmp/run`）的選擇符合 OpenWrt 的做法。**缺的一點**：OpenWrt 的做法是「套件出貨的預設設定就指向 RAM」（例如 dnsmasq 的租約檔預設就在 `/tmp`），本設計改成在執行期由 Batman 的 ckeys 改寫 `config.yml`。兩種現成的替代沒有比較：(a) rom 裡 openmanetd 套件的 `config.yml` 預設值（firmware 補丁）；(b) procd 環境變數 `DBFILE=`（viper `AutomaticEnv`，`cmd/root.go:91`；先例是 #254 的 `ALFRED.DATATYPES.ADDRESSRESERVATION`，`batman-addr-defer:9`、45d7 `/etc/init.d/openmanetd`）。(b) 不受 openmanetd 自己改寫 `config.yml` 的影響（見 M-5）。這不構成 MAJOR（ckeys 本來就在管這個檔，覆蓋所有會啟動 openmanetd 的狀態），但設計要寫出為什麼選 ckeys → 併入 m-5。

## 1. 發現

### MAJOR-1（design）：刪舊資料庫檔這一步沒有現場觸發條件，卻掛在「失敗就上鎖」的 ckeys.Apply 上；§11「P1 執行時 openmanetd 不在」是錯的

**情境 A（沒有觸發條件）**：A/B 的 OTA 一律是 `sysupgrade -n`（`platform-ab.sh:19`、`batman-autocommit:2`），每次寫槽都重建該槽的 overlay（`storage-architecture.md:323`；`255-state-layout.md` 說「各槽 overlay」）。45d7 的證據：這次開機（01:53）就是新 overlay 的第一次開機——converge 紀錄 `drift: carried keys for valid rewritten: ... files [etc/openmanetd/config.yml ...]`，overlay 上 `openmanetd.db` 的 mtime 也是 01:53。也就是說，跑新映像的槽，它的 overlay 從第一次開機起就有 `dbFile`，openmanetd 在 S99 才起，**舊資料庫檔根本不會出現**。只有台上「用 opkg 就地換套件」的卡才會有。brief 第 9 點：沒有現場觸發的情境不加機制。

**情境 B（加了反而有害）**：ckeys.Apply 的任何錯誤都會讓 converge 上鎖：`converge.go:114-119`（`Keys` 失敗 → `lockDown` → `f5 internal`）；valid 時遇到第一個錯誤就停（`files.go:301-307`），root 欄位還沒寫。乾跑的讀回（`converge.go:209`，`NodeDry.Apply`）只要報「files still differ」，也會上鎖（`converge.go:142-161`）。所以，刪一個不是秘密的快取檔失敗（舊映像斷電後留下壞掉的 inode 回 EIO、名字被佔成目錄、之後 #115 的唯讀 overlay 回 EROFS），節點就會變成 F5、mesh 不起；joinwatch 對 `f5 internal` 重開一次（`lifecycle-states.md` S-joinwatch），問題一直在就一直卡著。設計 §11 只寫「刪一半 → 下次再刪」，沒寫錯誤要怎麼處理。

**情境 C（§11 的前提錯）**：§11 寫「openmanetd 在 S99 才起，P1 執行時它不在」。#255 的執行中套用已經合併（`698bd13`/#526）：`applynode.go:250`（`keys := nodeKeys(rundir)`）→ `:266`（`Keys: keys.apply`）→ `converge/runtime.go:106`（`e.Keys(valid)`）→ `ckeys.Node.Apply`。這條路徑在認領的那一次開機裡跑，而 openmanetd 從 F1 起就在跑（`255-state-layout.md:56`）。所以 P1 可能在 openmanetd 開著那些檔的時候執行；執行中失敗 → `OutF1`（存取檔上鎖、排重開）。L41-1 的階梯圖也沒有這條對話。

**修正**：拿掉刪檔這一步（T41-2 一起拿掉）。台上就地升級的卡寫進 bench 說明：手動刪或重燒。如果擁有者要留：放在 ckeys.Apply 與讀回**之外**（例如 openmanetd init 在 `start_service` 裡 best-effort `rm -f`，只記 log、不回錯），並寫出它對 converge 判定沒有任何影響。不論哪一種，§11 都要改正，L41-1 加一條「執行中套用（#255）× openmanetd 正在跑」。負對照：單元測試讓刪檔回 EIO，判定仍是 valid。

### MINOR-2（design）：降版那一列和狀態 D1 不可能發生

§7 的 D1、§8 降版那一列寫「舊 ckeys 保留非受管理的 `dbFile` → 仍在 `/tmp/run`」。降版也是 `sysupgrade -n` 寫進另一個槽，得到的是**新的** overlay，從舊 rom 的 `config.yml` 開始（45d7 `/rom/etc/openmanetd/config.yml` 663 bytes，沒有 `dbFile`），舊 ckeys 也不會加 → 回到 T0（寫 overlay）。rollback 則是回到舊槽自己原本的 overlay → T0。舊 ckeys 的 `omWith` 碰到的永遠不是這份 overlay。行為跟今天一樣、沒有傷害，但狀態圖、§8 和 T41-6 的預期都錯了。**修正**：刪掉 D1；降版／rollback 都 → T0，guard 在那個節點上報 FAIL（正確的訊號）。T41-6 的預期照這個改。

### MINOR-3（design，security）：B12 STRIDE 的 D 那一格理由不對

§13 寫「表以 MAC 為主鍵，數量受 mesh 規模限制」。實際上主鍵是**負載裡的** `nodeData.Mac`（`internal/mgmt/node.go:257-266`；`CreateMeshNode` 是 `ON CONFLICT(mac_addr) DO UPDATE`），不是 alfred 的來源位址。也沒有老化：只有 `DeleteDuplicateMeshNodes`（query.sql:49-59），沒有刪舊節點。所以一個持有 mesh 密碼的惡意成員，每 60 s 換一個 MAC，表就無上限地長；hostname、ip 字串長度也沒有檢查。今天長的是 overlay（滿了之後 converge 的 put 失敗 → 下次開機上鎖，而且重開也不會消失）；改了之後長的是共用的 `/tmp`（45d7：tmpfs 3.8G，RAM 8G；較小 RAM 的 Pi 4 是一半 RAM），影響所有用 `/tmp` 的服務，但重開就清掉。整體來說是「換了一種 DoS」，不是「不變」。**修正**：改寫這一格，寫進殘留風險（同 §10-2 共用密碼那一類）。不需要新機制（要先有成員憑證，而且今天也一樣）。

### MINOR-4（design，security）：實體取得卡的「改善」說過頭

§13、§13a、§17 說鄰居 GPS「不再留在卡上」，並且要在威脅模型 F11 補一句。這有三個例外：(a) 刪檔不等於抹除：f2fs 加上卡的 FTL 都會留下舊資料（F11 本來就列了「data remanence」，`255-threat-model.md` §5.6 F11）；(b) 升級後，**另一個槽**的 overlay 仍留著升級前的資料庫，直到下一次 OTA 覆寫那個槽；(c) WAL 裡有歷次更新的頁（也就是位置歷史，AT4）。**修正**：改成「從本映像起不再寫入新的鄰居資料；已經寫過的受 F11 殘留與另一槽的限制」。§17 的 F11 那一句照這個寫。

### MINOR-5（design，ownership）：`config.yml`／`dbFile` 的其他寫入者沒列

§4、§6 只列了 ckeys。實際上還有：
- openmanetd 自己：`internal/config/persist.go` 的 5 個 `Persist*`（以 `yaml.Node` 改寫整份檔，`:19,144,211,298,352`）；設定 API `handleSettingsConfigPost`（`internal/frontend/handlers.go:771-814`）可以 deep-merge **任何鍵**，包括 `dbFile`（需要登入、只聽 loopback）；
- `scripts/depersonalise.sh:187`（golden 映像）；
- root 手改（`lifecycle-states.md` S-root (b)：下一次 converge 蓋回並記漂移）；
- 環境變數 `DBFILE`（viper AutomaticEnv 的優先序高於設定檔）。

執行中改了 `dbFile`，會在 openmanetd 下一次重啟時生效：`procd_add_reload_trigger "$CONF"`、bat0 up 的重啟觸發器（45d7 `/etc/init.d/openmanetd`）。之後資料庫就回到 overlay，直到下一次開機。**修正**：把這幾個寫入者列進表，寫明「ckeys 在每次 converge 時蓋回；執行中的改寫最多活到下一次開機」。也寫出為什麼選 ckeys，不選 init 的環境變數（§0）。

### MINOR-6（design）：節點狀態與生命週期還有幾列沒有

§9 只走了 F1、F3、F4、F5、F6、S-slot。缺：F3-li、F9（#13）、S-bypass（`converge.go:203-213` → F5 bypass → openmanetd 不起）、S-helper-idle（判定不變、openmanetd 照跑）、S-p6、S-ota／sysupgrade stage 2（`/tmp` 被 supivot 帶進 ramfs，`280-tmp-trust.md` A2；openmanetd 在 stage 1 就被停）、S-root、S-joinwatch、S-pwr、S-time、#255 執行中套用（見 MAJOR-1）。§8 缺 CM4（#413，eMMC）那一列，至少要標「不適用／理由」。大多是「不變」，但要寫出來。

### MINOR-7（design）：T41-7 不是負對照

§16 寫今天的映像基準是 50/50 通過。所以 T41-7 在修正前後都會通過，分不出這個修正有沒有用；§8 寫的「overlay 上的 WAL 可能寫一半」也沒有證據。能分辨的是 T41-4（今天 +360 KiB／10 分鐘）。**修正**：把 T41-7 標成回歸證據（加上離線 fsck），不要當作修正的證明；驗收條件寫成「T41-4 由紅轉綠，T41-7 不退步」。

### MINOR-8（implementation detail）：guard 找不到東西時會 PASS

`flash-write-guard.sh:21` 是 `[ -d /overlay/upper ] && find ... 2>/dev/null || true`。所以下面這些情況都會得到空集合 → PASS：沒有 `/overlay/upper`、overlay 掛載失敗而退回 tmpfs、find 出錯。擁有者規則：「A test that finds nothing to check must FAIL」。拿掉例外之後，guard 是這個修正的主要回歸防線，這個洞更要緊。**修正（T41-3 加測項）**：`/overlay` 不是 `/dev/loop*` 上的 f2fs（或不是 p2）→ FAIL；find 回非 0 → FAIL。負對照：假 ssh 回「沒有 /overlay/upper」，今天的 guard 給 PASS。

### MINOR-9（implementation detail）：T41-5 的做法在 root 下做不到

把 `/tmp/run` 改成不可寫（chmod），擋不住以 root 跑的 openmanetd（CAP_DAC_OVERRIDE）。這個情境也沒有現場觸發（procd `early.c` 建 `/tmp/run`，`280-tmp-trust.md` A1）。現場會發生的是 `/tmp` 滿了：開機時 DDL 失敗 → `log.Fatal`（`openmanet.go:74-77`）→ respawn 5 次後停；執行中插入失敗只記 log、照跑（`node.go:268-270`）。**修正**：T41-5 只留「kill → respawn 後是同一個 RAM 檔」。`/tmp` 滿的測試只能在專用的節點上做，而且要先問擁有者。

### MINOR-10（implementation detail）：T41-4「10 分鐘 = 0」會被別的寫入弄紅

開機時還有別的寫入。45d7 這次開機 overlay 上有 `/etc/urandom.seed`（mtime 01:53:24，S99 `urandom_seed` 每次開機都寫）；新 overlay 的第一次開機還會寫 uci 檔和身分檔。overlay 的 f2fs 也開了 `background_gc=on`（45d7 `/proc/mounts`）。**修正**：量測窗從開機穩定之後才開始（例如 uptime > 5 分鐘），同時用 `find /overlay/upper -newer <起點>` 列出被改的檔。這樣 FAIL 時能指出是哪個檔，不是只有一個位元組數。

### MINOR-11（design，文件）：過時文件漏了一份

`280-tmp-trust.md:149` 還寫 `dbFile: /tmp/openmanetd.db`（`/tmp`，全域可寫），而 `depersonalise.sh:187` 已經是 `/tmp/run`。這是 #280 那份的開放項目；§18 要列進去，並寫明 #41 把它關掉。

## 2. 查證過的假設

| 設計的假設 | 結果 | 證據 |
|---|---|---|
| A2 只有 `mesh_nodes` | ✅ | `schema.sql`（單表）|
| A4 不存在就自己建 | ✅ | `db.go:30-80`（`sql.Open` + DDL `IF NOT EXISTS`）；DDL 失敗 → `log.Fatal`（`openmanet.go:74-77`）|
| A5 `dbFile` 可設 | ✅ | `config.go:15,315-319` |
| A6 converge 在 openmanetd 之前（開機） | ✅（開機）／❌（執行中套用） | 45d7 `/etc/rc.d`：S11batconverge、S99openmanetd；執行中套用見 MAJOR-1 |
| A7 降版保留 `dbFile` | ❌ 不適用 | MINOR-2 |
| A8 App 不讀 openmanetd 的 API | ✅（Batman repo 內沒有 8087 的讀者） | `git grep 8087` 只有 ckeys 和 OTS 文件；DB 的讀者只有 `address_reservation.go:55`、`handlers/node.go:22,49` |
| A9 `/tmp/run` 是 root 0755 | ✅ | 45d7 `drwxr-xr-x root /tmp/run` |
| 位址保留一律 defer | ✅ | `batman-addr-defer:51-58,70-75` |
| 本機容器看不到主機的 `/tmp/run` | ✅（今天） | 45d7 沒有容器在跑；`deploy/dummy-nginx*/profile.yaml` 的 `/var/run` 是容器自己的 tmpfs |
| OTA 重建 overlay | ✅ | `platform-ab.sh:19`（`sysupgrade -n`）；45d7 converge 紀錄（新 overlay 第一次開機）|
| `keep.d` 會不會把資料庫帶到新槽 | 不會（`-n` 不帶設定） | 45d7 `/lib/upgrade/keep.d/openmanetd: /etc/openmanetd/`（只在不加 `-n` 時有作用）|

## 3. STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居 → openmanetd → `/tmp/run` | 偽造鄰居：不變 | 改別人的資料列（以 MAC 為鍵）：不變 | 不適用 | 不變（mesh 上本來就公開） | **改變**：表無上限地長，現在吃的是共用的 tmpfs（MINOR-3） | 沒有讀者依它做決定（#463）：不變 |
| B15 本機非 root → `/tmp/run` | 不能預先放連結（root 0755） | 不能寫 | 不適用 | 可讀 0644 的資料庫：跟今天的 `/etc/openmanetd` 一樣 | 填滿 `/tmp`（例如寫 `/tmp`）會讓 openmanetd 起不來：**新的**交互（MINOR-9）| 不適用 |
| B15／X20 容器 | 看不到主機的 `/tmp/run`（今天） | — | — | — | 同上 | — |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | 改善但有限度（MINOR-4） | 不適用 | 不適用 |
| F14 更新／rollback | 不適用 | 不適用 | 不適用 | 另一槽保留舊資料庫（MINOR-4） | 刪檔失敗會上鎖（MAJOR-1）| 不適用 |
| 節點內 root（ckeys、openmanetd 設定 API） | — | `dbFile` 有第二個寫入者（MINOR-5） | 漂移有紀錄（converge.log） | — | 刪檔失敗 → F5（MAJOR-1） | root 本來就是全權（S-A） |

## 4. R-n 對照

| R | 本設計 | 說明 |
|---|---|---|
| R12 | 保持 | 資料庫不含秘密 |
| R13 | 保持 | 不依鄰居的說法做決定 |
| R66 | 稍好，但設計說過頭 | MINOR-4；F11 的殘留（remanence）不變 |
| R110 | 只要拿掉刪檔，或刪檔不影響判定，就保持 | MAJOR-1 |
| R121 | 不適用 | 那是指 R 的紀錄，不是這份資料庫 |
| §10-1（OFF 狀態下持有節點） | 不變 | — |
| §10-2（共用密碼） | 多一項 | 成員可以讓別的節點的 `/tmp` 長滿（MINOR-3）|

## 5. 依角色攻擊

- **遠端（mesh 上）**：要先有 mesh 密碼；有的話就能讓表長大（MINOR-3）。沒有新的輸入。
- **本機非 root**：`/tmp/run` 寫不進去，所以沒有連結攻擊。但它可以把 `/tmp` 寫滿，讓 openmanetd 下次起不來；今天它碰不到 overlay，所以這是新的（很小的）可用性交互，寫進 MINOR-9 那一列。
- **被攻破的元件**：openmanetd 的設定 API 能改 `dbFile`（MINOR-5）；provd（uid 471）只能讀 0644 的資料庫，今天也一樣。
- **被移除的成員**：在換金鑰之前跟遠端一樣。
- **實體取得**：MINOR-4。
- **供應鏈**：上游版本不變。如果選 rom 或環境變數的做法，就是 firmware 補丁，要走補丁的 Batman-Witness 規則。
- **我們自己的錯**：刪檔加上上鎖（MAJOR-1）；guard 找不到東西時 PASS（MINOR-8）；「修正只在腳本裡」那一類由 T41-4 抓，有負對照（今天 +360 KiB）。

## 6. 負對照

- T41-1、T41-3、T41-4 有負對照。T41-3 還要加 MINOR-8 那一項。
- T41-2：照 MAJOR-1 拿掉；如果留下，要加「刪檔失敗時判定仍是 valid」，負對照是直接掛在 Apply 裡的寫法。
- T41-5、T41-6、T41-7 沒有分得出修正前後的負對照（MINOR-7、MINOR-9、MINOR-2）。

## 7. 結論

**APPROVE-WITH-CHANGES**：一個 design MAJOR（MAJOR-1）。依規則要出 v2，整份重審。

修法很直接：拿掉刪檔，或把它移到不影響判定的地方，並改正 §11 和 L41-1。其餘 MINOR 都是文字與表格要補、要改：降版、STRIDE 的 D、實體取得、寫入者、狀態列、T41-7 的定位。MINOR-8、9、10 是 implementation detail，連同它們的真機測試放進實作 PR 的檢查清單。

核心做法本身成立：ckeys 多管一個 `dbFile` 鍵、放在 `/tmp/run`、guard 拿掉例外。查證過的部分：上游會自己建資料庫（`db.go`）；表只有 `mesh_nodes`，沒有決策讀者；每次 OTA 都是新的 overlay；`/tmp/run` 是 root 專用。
