# 審查 A：`405-card-ots-design-v4.md`（第四輪，擁有者 12-19 定結構之後的第一輪）

審查者 A。只讀（沒有改任何 repo、沒有 commit、沒有碰裝置）。對象：Batman `design/405-card-ots` @ `94b0f874`；BP-108 @ `699811f`。網路只用來讀 moby v27.3.1 原始碼。

**判定：REJECT**：有兩條 design MAJOR（M1、M2）。**兩條都能在擁有者選的結構裡修掉**，結構本身沒有問題：信任根 ①、R11 是唯一核對點並驗證明、「上膛時健康才擋」都站得住。M1 是決定 3 的預設（tag 帶 set 編號）和 R11 第 4 步撞在一起；M2 是新的節點機制少算了一條真的會上膛的路。

---

## 0. 先前技術

§3 和 `405-card-ots-prior-art.md` 都在，第三輪也照停止規則重做了。「OS 提交只看這次更新弄壞的 app」（Mender `ArtifactCommit`、aktualizr-lite）和「簽之前驗來源紀錄」（SLSA、TUF）都是公開做法。本設計沒有照抄任何專利方法；調查沒有遇到專利。**沒有發現。**

## 1. 本輪自己核對過的事實（✅ 讀過原文）

- moby v27.3.1 `image/tarexport/load.go` `Load`：`os.MkdirTemp("", "docker-import-")`、`defer os.RemoveAll(tmpDir)`、`untar(ctx, inTar, tmpDir)` → `chrootarchive.Untar`；每一層用 `safePath(tmpDir, m.Layers[i])` 找到檔案，再由 `loadLayer` → `lss.Register` 註冊。所以峰值 ≈ T＋I＋M，§4.3 第 5 步的公式成立。
- `ota-armed.mesh` 現有的做法：
  - 寫者：`batman-slot:1442-1458`，呼叫點 `:828`（cmd_arm）、`:1515`（try-other）；
  - **另一個寫者**：`platform-ab.sh:107-123` `_ab_arm_mesh`，stage 1 一開始先 `rm -f`（`:110`）；
  - 讀者：`batman-autocommit:488-491`、`:504-507`，採用條件是 boot-reasons 的倒數第二行；
  - 刪除：提交時 `:697`、**watchdog 退版時 `:249`**、`reset.go:189`。
- `health_ok` 的 tenant 迴圈在 `batman-autocommit:607-617`，firstload 閂在 `:611`，drift 用 `find -mmin -1`（`:615`）。`log()` 只寫 syslog／kmsg（`:67`）；`aclog()` 才寫 p6 的 `autocommit.log`（`:70`），helper 讀的就是這個檔（`updwork.go:815-817`、`:873`）。
- guardian：每 30 秒發一次 verdict，容器沒在跑時立刻發 DRIFT（`payload-guardian-run.sh:39`、`:159`、`:248`）。正常開機的 converge 不寫 ledger，只有 respawn 才寫（`:103-110`）。
- firstload：`batman-ots-firstload:96-104`（逾時只殺 CLI）、`:131-143`（只比對同一張卡上的 manifest）。
- 95：`mkfs.ext4 ... -m 0`（`95-batman-storage:332`）；已經有 ext4 的 p6 不會重新格式化（`:327-329`）；LUKS 能力的映像遇到普通 ext4 會保留（`:305-311`）。
- `ATT_PREDS`（`release_sign.py:363-373`）是綁在 `c.C`、`c.a.run`、`c.sha[f]` 上的 lambda。R11-OTS 要參數化版本，§4.5 第 2 步列出的述詞是對的。

## 2. 第三輪發現逐條核對

| 發現 | v4 | 核對 |
|---|---|---|
| A-N1 / B-M1c（lint 錯的 commit；改了又改回） | R11 驗證明，取得真正建出它的 commit，lint 那個 commit，diff 到 pin；R1 分兩段 | ✅ 結構正確。**但第 4 步的輸入集合在 PR② 之後永遠不相等，見 M1** |
| A-N2（OTS 壞 → 每次 OTA 退版） | 決定 1：`ota-armed.tenants` | ✅ 大方向對（`cmd_arm`、try-other 兩條路）。**sysupgrade 那條路沒算到，見 M2** |
| B-M1a 死結 | PR 檢查改成提醒 | ✅（但 R11 那邊有新的死結，見 M1） |
| B-M1b | 照實寫成建議性 | ✅ |
| B-M1d 讀者版本 | R11 第 6 步 | ⚠️ `engine=` 是 `images.source` 自己說的，證明沒有涵蓋它，見 m1 |
| B-M2 cve-collect | §4.5a、`record()` | ✅ `check_sbom(b, version)`（BP-108 `cve-collect.py:188-200`）的簽名和用法一致 |
| A-m1 同 tag 不同位元組 | 預設 tag 帶 `-r<run>` | ❌ 和 R11 第 4 步、CI 讀者測試互相矛盾，見 M1 |
| A-m2、B-m4 階梯圖 | L5、L8、L9 補畫 | ✅ L9 少了 sysupgrade 那一臂（M2） |
| A-m3 | `-m 0`、放入後量 `df` | ✅ |
| A-m4–m7、B-m2、B-m3、B-m7 | §0a，各附測試 | ✅ |
| A-m8 | §14 有證據 | ✅ |
| A-m9 | §17 改寫 | ⚠️ §16 給的出口不對，見 m3 |
| B-m1、B-m5、B-m6 | §4.2、§4.6、§15 | ✅ |

---

## 3. 發現

### M1 — MAJOR（design：介面契約衝突）：照現在寫的，PR② 一合併，R11 第 4 步就**永遠**拒簽；CI 的讀者測試也一定失敗

**情境**

1. **建置 context 就是整個 `deploy/ots/`**：`build-arm64.sh` 用 `"$HERE"` 當 context，而這個目錄沒有 `.dockerignore`（`ls -la deploy/ots/` 確認過）。§4.1 把「context 裡 `.dockerignore` 沒排除的檔」列進 `OTS_INPUTS`。PR② 把 `images.sha256`、`images.size`、`images.source` 新增到 `deploy/ots/`，它們就成了輸入，所以 `git diff <commit> <pin> -- OTS_INPUTS` 一定不相等，R11 第 4 步拒簽。重建也沒用：下一次 PR② 又會改這三個檔。
2. **tag 帶 `-r<run>`（決定 3 的預設）**：run 編號要 dispatch 之後才知道。所以 `ots.manifest`、`profile.yaml`（`ots.manifest:1` 寫著它是從 `profile.yaml` 產生的、不能手改）、`build-arm64.sh` 的 TAG 只能在 PR② 改，而前兩個就在 `OTS_INPUTS` 裡，結果同 1。
   - `ots.manifest` 的 `VOLUME ...:batman/ots:1.7.13-arm64`（`:22`、`:35`）也帶這個 tag，換 tag 時要一起改，設計沒有寫。
3. **CI 讀者測試**：§4.1 第 6 步要求「每個 tar 的 `RepoTags` 聯集正好等於 `IMAGE` 集合」。建置那個 commit 的 `ots.manifest` 還是舊 tag，CI 卻打 `-r<run>`，這一步一定失敗。
4. **現場的後果（§17.2 沒有說清楚）**：只要動到 `OTS_INPUTS` 的任何一個檔，就要重建；有 set 編號時，重建就是換 IMAGE 集合，要加 `--allow-ots-image-change`，而 OTS 健康的現場節點 OTA 到這一版會退版。`OTS_INPUTS` 裡有：
   - `ots.manifest` 的執行設定（ENV、HEALTH、`MEMTOTAL_MIN_MB`）；
   - context 裡的 README、`gateway/`、verify 腳本；
   - 整個 `scripts/ci/`。

   所以改一行 OTS 的執行設定，或改一支 CI 腳本，對現場節點來說都等於要重做卡。§17.2 只說「換一組映像」會這樣，沒說「改到任何一個輸入」都會。

**證據**：`deploy/ots/build-arm64.sh:15`、`:26-29`；`deploy/ots/` 沒有 `.dockerignore`；`ots.manifest:1-2`、`:12`、`:22`、`:35`、`:38`；設計 §4.1 輸入集合、第 6 步；§4.5 第 4 步；§17.2。

**修正**（都在結構 ① 與決定 2 之內）
- 輸入集合只列**真的會進映像的輸入**：
  - `Dockerfile`、各 lock、`engine.lock`；
  - 映像的 ref、digest 單獨放一個檔（例如 `deploy/ots/images.in`），不要整個 `profile.yaml`、`ots.manifest`；
  - `ots-images.yml`、它呼叫的 `scripts/ci/ots-*`。

  加一個 `.dockerignore`，或改用只含 Dockerfile 的專用 context 目錄，把 `images.*` 排除；lint 檢查 context 和 `OTS_INPUTS` 一致。
- set 編號要在建置**之前**就能定：例如輸入檔裡放一個由 PR 遞增的 `SET=<n>`，CI 用它打 tag，讀者測試拿它比；發布腳本看到 Batman-P 已經有同名 release 就拒絕，避免同一個 tag 對到兩組位元組。或者擁有者推翻決定 3，tag 不變。
- §17.2 照實寫「哪些改動會讓現場要重做卡」。
- 測試：
  - T-S4 加一列「PR② 之後、輸入沒變 → 通過」；負對照是現在的寫法 → 拒簽。
  - T-O2 加一列「建置 commit 的 IMAGE 集合 = tar 的 RepoTags」。

### M2 — MAJOR（design：生命週期路徑、擁有權）：Pi 4 的 root `sysupgrade` 是真的上膛路，沒有寫 `ota-armed.tenants`；設計說它是「Pi 3 的路」，這不對

**情境**
- `platform-ab.sh:161-166` 在 Pi 4 上**接受** #405 的 payload；stage 2 走 `batman-slot apply`（`platform-ab.sh` 約 `:383`），`cmd_apply`（`batman-slot:770-787`）走 `precheck_405`、`write_slot_405`，再 `arm_tryboot`。
- 這條路的 mesh 紀錄是 `_ab_arm_mesh` 寫的，不是 `arm_mesh_record`。
- fault-injection 在 OTS 節點上的 OTA 案例就走這條路（`scripts/node/ota-start-274.sh:6`、`:50` 檢查 `S2 END`、`SYSUPGRADE-REBOOT`）。
- 所以 §9「各平台」那一列、§10 的 S 圖（`405-card-ots-flow.mmd:41` 只畫了「arm 或 try-other」）、§5 的寫者清單都少了這條路。

**後果**
1. 用 sysupgrade 更新的 Pi 4，OTS 壞的話照舊每次退版，決定 1 只對 App 那條路有效。
2. **同一次開機的舊紀錄會被採用**：`_ab_arm_mesh` 先 `rm -f` mesh 紀錄，因為 mesh 紀錄的意思是「這一次上膛」。tenants 紀錄在 stage 1、`cmd_disarm`、上膛失敗時都沒有人清。例如同一次開機先 `cmd_arm`（OTS 剛好 DRIFT），之後 disarm 或 `arm_tryboot` 失敗，再 root sysupgrade 到同一個槽：試用槽會採用前面那份紀錄（boot_id、slot 都符合），而它不是這次上膛的狀態。
3. **刪除分工和「照 ota-armed.mesh」的說法不一致**：mesh 紀錄在 watchdog 退版時刪（`batman-autocommit:249`）、在 stage 1 刪（`platform-ab.sh:110`），§5、§10 只列了 `:697` 和 reset。
4. T-N5 沒寫用哪條路上膛。用 fault-injection 的 sysupgrade 跑臂 (b) 一定會退版，因為沒有紀錄。

**修正**（在結構之內）
- `_ab_arm_mesh` 也寫 `ota-armed.tenants`（共用一個 lib 函式）。或者明白寫「sysupgrade 路維持全擋」，並在 §17 告訴擁有者。
- 不管選哪個，stage 1 都要先 `rm -f` tenants 紀錄；紀錄裡帶一個上膛序號，或在 disarm、上膛失敗時清掉。
- §5 把「stage 1 清除」「退版時刪（或不刪，寫明理由）」列進去；S 圖、L9 加 sysupgrade 那一臂。
- 測試：
  - T-N 加一列「sysupgrade 上膛：有紀錄（或照設計全擋）」；
  - 加一列「同一次開機先 arm 再 disarm，再 sysupgrade → 不採用舊紀錄」；
  - T-N5 寫明用 App／helper 的 `arm`。

---

### m1 — MINOR（design：安全，R11 輸入的綁定）

證明的 subject 只有 `images.sha256`（§4.1 attest job、§4.5 第 2 步）。

- `images.source` 的 `engine=` 沒有被任何東西綁住，R11 第 6 步比的是一個自己申報的值。
- `images.size` 也沒有綁住，而它決定 card405 的 `P6_MIN`、每個 tar 的上限，以及放進 tar 之後的 `df` 門檻。
- 能合 PR 的 X22 把 `images.size` 寫小，`df` 檢查會在節點真正需要的空間之下就放行，後果是節點 ENOSPC、tar 被隔離。

**修正**：attest job 把 `size`、`source` 也當 subject，R11 第 2 步三個都驗（同一個迴圈）；或者 R11 從 `commit` 那一版讀 `engine.lock` 的版本。**測試**：T-S4 加「`images.size`／`engine=` 和證明不符 → 拒簽」。

### m2 — MINOR（design：fail-open 的方向要寫理由，並在真機量）

上膛時 drift.json 超過 60 秒就記 NONE（不擋）。這樣會讓 274 §12.13 的保護不出聲地消失，而以下兩種情況都會造成「超過 60 秒」：

- App 的上膛緊接在 `batman-slot write`（大量 fsync IO，和 p6 在同一張卡）之後，guardian 的 tick 可能被拖慢；
- mtime 是牆上時間：App 連上時手機可能剛設過時間（`time-phone-set`），往前跳的時鐘會讓剛寫的檔看起來「很舊」。

**修正**：`arm_tenants_record` 等一下下一次 verdict（有上限，例如 45 秒，在 `tArm` 180 秒的預算內，`update.go:42`），或改用 drift.json 的 `ts`／uptime 判斷新舊。T-N5 記錄 45d7 在 write 之後上膛時 drift.json 的年齡。

### m3 — MINOR（design：死路的出口寫錯）

§16 說從舊韌體升上來的第一次 OTA，可以用「`batman-autocommit release` 搭 hold」放行，但 `release` 只是解除 hold，提交仍要通過 `health_ok`，包括 tenant 的 drift（`batman-autocommit:160-163`、`:607-617`）。真正的出口是：

- 試用中由操作員執行 `batman-slot commit`（`:699-707` 會記成 COMMITTED-BY-OPERATOR）；或
- 先把 `apps/opentakserver/` 的 manifest 移走。

請改正，並寫明現場有沒有能執行這些的通道。

### m4 — MINOR（design：R11 的輸入格式）

§4.5 第 7 步說 `<set>` 由 run、attempt 決定，可是 set 名稱是 `ots-<OTS 版本>-run<run>-a<attempt>`，而 `images.source` 裡沒有 OTS 版本。版本從哪裡讀、格式是什麼（拿來組路徑，要有 `VER` 之類的正則）都要寫定。T-S4 加一列「版本含 `/` 或 `..` → 拒簽」。

### m5 — MINOR（design：依賴元件看到什麼）

「不擋」只寫進 syslog（`log()`，`:67`，不持久）和 ota-trace：

- App 從 `autocommit.log` 只讀到 COMMITTED；
- halow-status 只讀 ota-trace 的 SLOT、S2 行（`halow-status:239`、`:262-263`）。

擁有者在 App 上看到的是「更新成功」，看不出 OTS 沒有被等。建議加一行 `aclog`，或在 halow-status 加一行。這一點也要寫進 §11。

### m6 — MINOR（design：行為改變要寫出來）

try-other 是在 boot-tidy 開機早期上膛，那時 guardian 還沒發 verdict，所以每個 tenant 都會記成 NONE（不擋）。這和今天不同（今天全擋）。合不合理都要寫進 §8 和 §11，並加一列 T-N。

### m7 — MINOR（implementation detail）

`p6/apps/` 下只要有一個目錄名稱不合 `[a-z0-9][a-z0-9_-]*`，整份紀錄就讀不懂，全部又回到全擋。寫者應該跳過這種名稱（讀者會把不在檔裡的 tenant 當成要擋），不要讓一個名字拖垮整份。**測試**：T-N1 加一列。

### m8 — MINOR（implementation detail）

R1 的「`<上一版 source commit>..<這一版 commit>`」在上一版是 `ots: none`（第一組）時，範圍沒有定義。**測試**：T-S2 加一列。

### m9 — MINOR（implementation detail）

R11 沿用 R2–R6 的 `run()`，`gh` 的 JSON 輸出讀取沒有大小上限（`release_sign.py:380-387`）。這是 B 組（S-b）的範圍，請在 §0a 註明 R11-OTS 也受 S-b 涵蓋。

---

## 4. 有查過、成立的部分

- boot_id 採用規則照搬 mesh 紀錄（`:489-490`）：上膛後斷電、`mv` 前斷電、試用槽開機兩次、退版後殘留，都會變成不採用或不會被讀；中斷表 §12 正確。
- 升級的第一次（舊 `batman-slot` 不寫）→ 全擋；降版 → 舊 autocommit 不讀。§9 正確。
- 本機沒有 root 的程序寫不到 `$RUNDIR` 和 p6 `state/`；被攻破的容器只能讓自己 DRIFT（= 自己不擋），OS 健康、canary、mesh 照擋。這點成立。
- p6 公式、`-m 0`、放入後量 `df`、95 不會重新格式化有 ext4 的 p6、長大失敗是 fail-open → 到下一次 OTA 再試：都和程式碼一致。
- card405 的順序：先驗 S → 讀清單（有上限）→ 以使用者身分讀檔 → 先比對雜湊、再解析 `manifest.json`。硬連結、FIFO、gzip 炸彈都有對應。
- §4.5a 的 `cve-collect` 讀者和 `SPARSE` 的 self-check 一致。

## 5. 停止規則

M1、M2 都是在擁有者選的結構**之內**的修正：

- M1：縮小輸入集合，並把 set 編號放在建置之前（或推翻決定 3 的預設）；
- M2：補上 sysupgrade 那條路與清除規則。

兩條都**不表示**結構不可行。修完後重審全文。
