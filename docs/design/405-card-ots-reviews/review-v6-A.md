# 審查 A：`405-card-ots-design-v6.md`（第六輪，擁有者決定 4 之後）

審查者 A。只讀：沒有改任何 repo、沒有 commit、沒有碰任何裝置或網路服務。對象：Batman `design/405-card-ots` @ `f690ad14`；firmware @ `e9a4d15`（用來讀 OpenWrt 的 `include/package.mk`、`include/depends.mk`、`include/package-pack.mk`、`scripts/build-board.sh`、`feeds.conf.default`、`.github/workflows/fast-build.yml`）。

**判定：REJECT**（四條 MAJOR，其中三條是 design；全部能在擁有者的結構內修，而且修法都很小）。決定 4 的方向（節點不改、不匹配在建置時擋）是對的，v6 也確實沒有留下任何依賴節點改動的地方。問題集中在「建置時擋」這件事**實際上什麼時候會跑**：OpenWrt 只在套件自己的目錄變動時重建套件，PR① 到 PR② 之間 Makefile 裡還沒有檢查，而且檢查與下限把「CI 專用的腳本」和「映像的輸入」綁在一起。

---

## 0. 先前技術

§3 與 `405-card-ots-prior-art.md` 都在；第五輪新增的兩列（Torizon／Yocto「建置或發布時擋」、SLSA L3／in-toto「產出步驟隔離」）在設計裡有，prior-art 檔要等凍結時補（§19 寫了）。沒有照抄專利方法；調查沒有遇到專利。

補一點：「建置系統看不見套件目錄外的檔」是 OpenWrt 自己已經解決的問題（`PKG_FILE_DEPENDS`，`include/package.mk:114`、`:156`），firmware 自己也記錄過這個限制（`scripts/build-board.sh:165-166`）。設計 §4.4a 沒有提到它，見 M1。

## 1. 本輪自己核對過的事實（讀過原文）

- **OpenWrt 的重建判斷只看套件自己的目錄**：`include/package.mk:114` `STAMP_PREPARED` 的名字含 `find_md5 ${CURDIR} $(PKG_FILE_DEPENDS)`；`:155-157` `CONFIG_AUTOREBUILD` 的 `rdep` 也只看 `${CURDIR} $(PKG_FILE_DEPENDS)`。`include/depends.mk:14` `find_md5` 用 `%p%T@`（路徑＋mtime）。板子的設定 `CONFIG_AUTOREBUILD=y`（`boards/ekh-bcm2711/batman-config.lock:5060`），沒有 `CONFIG_AUTOREMOVE`。`feed/batman-payload-host/Makefile` 沒有 `PKG_FILE_DEPENDS`。firmware 自己寫明：「OpenWrt's rebuild check hashes only a package's own directory」（`scripts/build-board.sh:165`），所以 Go 套件、wbox 才要另外 `make package/<p>/clean`（`:181`、`:187`）；`batman-payload-*` 沒有這種清除。
- **install 只在套件被重建時跑**：`include/package-pack.mk:153-156`（`.pkgdir/<p>.installed: $(STAMP_BUILT)`）、`:204-212`（ipk 依賴 `$(STAMP_BUILT)`，recipe 才呼叫 `Package/<p>/install`）。
- **feed 是整個 Batman repo 的 git checkout**：`feeds.conf.default:8` `src-git batman …^<sha>`；改 pin 時 `git` 只動變了的檔的 mtime。owner 的 WSL 建置樹是增量的（`build-board.sh:189` 直接 `make`）；`fast-build.yml` 從 cache 還原 `build_dir`（`:73-82`），但 feeds 是新 clone（mtime 全新），所以 CI 的快建會重建這個套件、owner 的樹不會。
- **install 的失敗會停編譯**：recipe 每行一個 shell，非零就停；`package/Makefile:23-33` 只有設了 `IGNORE_ERRORS` 才忽略，`build-board.sh` 沒有設。`../../` 相對路徑已在用（`Makefile:161-184`）。所以「檢查放在 install、失敗就停」**在套件被重建時**成立。
- `scripts/check-payload-manifest.sh:59-66`：§3 用 `$(INSTALL_(BIN|DATA))` 行抽出 `../../deploy/…` 並要求檔存在；不看不是 INSTALL 的行。
- R11 用到的既有函式：`release_sign.py:264-271` `file_at(repo, commit, path, name)`（四個參數；設計 §4.5 第 10 步少了 `name`）；`:320-350` R1 起點與 `c.prev`＝log 最後一筆；`:770` 紀錄的 `feed` = `c.pin`；`:785-791` 同一行寫 records 與 log。
- 節點今天的退版與 log：`batman-autocommit:607-617`（沒有閂的 tenant 要 drift OK）、`:638`（`why=$(health_ok)`）、`:672`（`autocommit.why`）、`:245-247`（`TRIAL-REVERTED … reason=`）、`:250`（`otalog_k AC REVERT`）、`:699-712`（試用中操作員 `batman-slot commit` → `COMMITTED-BY-OPERATOR`）。firstload 的閂：有 `*.tar` 才設（`batman-ots-firstload:57-63`），隔離之後沒有 tar 就沒有閂 → 照常擋。設計 §4.7、§11、§16、§17.3 對這些的描述正確。
- 閘門：`gate.sh:92-94` payload 只在 `valid`；autocommit 的 tenant 迴圈（`:607-617`）**不看**閘門。

---

## 2. 發現

### M1 — MAJOR（implementation detail，但它是決定 4 唯一的硬保證，必須進實作清單並附真機負對照）：編譯時的一致性檢查只在 `batman-payload-ots` 被重建時跑；owner 的增量建置樹在只改 `deploy/ots/` 的 pin 上不會重建它

**情境**
1. PR② 合併、firmware 改 pin：這次 `feed/batman-payload-host/Makefile` 有改，套件重建，檢查跑、通過。
2. 之後一個 PR 只改 `deploy/ots/ots.manifest`（例如誤把 tag 改成 `-s2`，或是第二組的 PR② 只改 `images.*` 與 tag、Makefile 不動）。firmware 改 pin，owner 在 WSL 用同一棵樹 `build-board.sh`。
3. `feed/batman-payload-host/` 的檔沒變、mtime 沒變 → `STAMP_PREPARED` 名字不變、`rdep` 說不用重建 → `Package/batman-payload-ots/install` **不跑** → 一致性檢查**不跑**；rootfs 裡放的是上一次建出的 ipk：舊的 `ots.manifest` 與舊的 `images.*`。
4. 結果：編譯成功；裝進去的是**舊的、彼此一致的**一組（快照是上次檢查通過時拍的），不是 pin 上那一組。
   - 這不會產生「tag 與映像組不一致」的韌體（所以決定 4 的字面要求沒破），但 §4.4a「不一致就編譯失敗」與 T-L2「**真的跑一次韌體建置**，(d) → 編譯停在 `batman-payload-ots`」在 owner 的樹上**不成立**：T-L2 的真機臂在溫的樹上會報「編得過」，負對照不能分辨。
   - 開發者以為出了新 tag，實際出的是舊的；R11 第 4 步（輸入在 `commit..pin` 之間變了）會以「映像組比輸入舊」拒簽，訊息會誤導人去重建映像，而真正的原因是建置樹舊。
   - 同一件事也讓 golden 的其他檔（hardening env、gateway）在只改 `deploy/ots/` 的 pin 上舊掉；這是既有問題，但 v6 把決定 4 的保證放在同一個機制上。
5. CI 的 `fast-build.yml` 因為 feeds 是新 clone（mtime 全新）會重建，所以「CI 擋、owner 的樹不擋」，兩邊不一致。

**證據**：firmware `include/package.mk:114`、`:155-157`；`include/depends.mk:14`；`include/package-pack.mk:153-156`、`:204-212`；`scripts/build-board.sh:165-166`、`:181`、`:187`、`:189`；`boards/ekh-bcm2711/batman-config.lock:5060`；Batman `feed/batman-payload-host/Makefile:48-56`（沒有 `PKG_FILE_DEPENDS`）；設計 §4.4a、§14「Makefile 的 install 可以跑檢查、失敗就停編譯」列、T-L2。

**修正**（結構不變）
- Makefile 加 `PKG_FILE_DEPENDS:=$(CURDIR)/../../deploy/ots $(CURDIR)/../../scripts/ci/ots`（OpenWrt 原生做法；`deploy/ots/image/` 也在其中，會一併讓 golden 不再舊掉）；或 `build-board.sh` 第 5 步前每次 `make package/batman-payload-host/clean`（files-only 套件，很便宜）。兩者擇一，§14 那一列改寫成「只在套件重建時跑；用 X 保證每次 pin 變動都重建」。
- **T-L2 的真機臂改成溫樹**：同一棵樹先以一致的 pin 建一次，再只改 `deploy/ots/ots.manifest`（不動 Makefile）重建 → 必須停在 `batman-payload-ots`。負對照：沒有 `PKG_FILE_DEPENDS`／clean 的 Makefile → 編得過、rootfs 是舊的 manifest（照實記）。再加一臂：rootfs 的 `ots.manifest` 位元組 = pin 上的 `deploy/ots/ots.manifest`。

### M2 — MAJOR（design：生命週期路徑、決定 4 的套用）：PR① 到 PR② 之間，Makefile 裡**還沒有**一致性檢查，但設計說這段時間「韌體編譯失敗」

**情境**
1. PR① 合併：`deploy/ots/build-arm64.sh` 的 tag 改從 `set` 讀（§4.1），WSL 開發建出的映像從此是 `…-arm64-s1`。
2. 開發者在 bench 上測自己 WSL 建的映像，把 `profile.yaml`／`ots.manifest` 改成 `-s1`，PR 合併（PR 檢查是建議性的，`ci.yml:5`）。
3. firmware 改 pin、建置：Makefile 的檢查行是 **PR② 才加**（§4.0 第 5 步、§4.4a 第一句「在 PR② 加」、§4.6 表第 4 列「Makefile 四行＋一致性檢查」），所以編譯成功。
4. 簽章：PR③ 之前的 `release_sign.py` 沒有 R11-OTS → 簽得出；PR③ 之後第 10 步會擋（要旗標）。PR③ 要等 B 組，這段可能很長。
5. 這版 OTA 到現場：OTS 健康的節點試用時找不到 `-s1` → DRIFT → 退版。正是第五輪 A-M2 的傷害，換了一條路進來。

§4.6 末段「若有人在 PR② 之前誤把 tag 改成 `-s<k>`：PR 檢查紅、**韌體編譯失敗**（第 3 條）」與 §4.6 第一段「沒有『換 tag 而沒人擋』的空窗」因此**不成立**；§11 第一列「N、A、P：一致性檢查第 3 條通過」也預設了檢查在跑。

**證據**：設計 §4.0 第 1、5 步，§4.4a 第一句，§4.6 表第 1、4 列與末兩段，§11 第一列；Batman `feed/batman-payload-host/Makefile:151-185`（今天沒有檢查）。

**修正**：把**檢查那一行**（`sh ../../scripts/ci/ots/ots-images-consistent.sh ../../deploy/ots`）放進 PR①（腳本本來就在 PR①）；四行 `INSTALL_DATA` 留在 PR②。`check-payload-manifest.sh` §3 只看 INSTALL 行，不受影響。T-L2 加一臂「PR① 的 Makefile＋`-s1` tag、沒有 `images.*` → 編譯停」；負對照：v6 的 PR① Makefile → 編得過。

### M3 — MAJOR（design：持續狀態的依賴元件沒有列）：每次換 `set` 之後到下一個 PR② 之前，main 的韌體編不出（第 2 條的 `set` 比對），也簽不出（R11 第 4 步）；這段狀態與它的出口沒有畫

**情境**（第二組起的每一次）
1. 已簽的 set `s1` 綁在 main：`images.source` 的 `set=…-s1`，`deploy/ots/image/set` = `…-s1`。
2. 一個 PR 為了 OTS 的 CVE 改 `requirements.lock`，照規則把 `set` 改成 `…-s2`（§4.1）。
3. 從這個 commit 起，`ots-images-consistent.sh` 第 2 條「`images.source` 的 `set` = `deploy/ots/image/set`」不成立 → **每一個新樹的韌體編譯都失敗**（owner 的溫樹因 M1 反而照編），PR 檢查第 3 條也紅（包括這個 PR 自己）。
4. 同一段時間 R11 第 4 步（`commit..pin` 下限有變）對任何 pin 在這之後的韌體都拒簽。
5. 這段狀態一直持續到：dispatch → 發布 → owner commit `ots/s2/` → PR② → 第 10 步要旗標 → **現場重做卡**。在那之前，一個和 OTS 無關的 OS 安全修正要出貨，唯一出口是把 firmware 的 Batman pin 停在換 `set` 之前的 commit（R11 第 4 步這時相等），或 revert。

設計裡互相矛盾：§8「改 `deploy/ots/image/` 的 PR | PR 檢查 | 提醒；簽章時 R11 第 4 步拒簽直到重建」、§4.2a 第 1 步「提醒…before the next release」都暗示**編譯照常**；§10 S 圖只畫一個 set，沒有「`s1` 在 B/S、`s2` 在 N」這個並存狀態；§11 沒有這一列（依賴元件：firmware 編譯、PR 檢查、R11、OS 安全出貨）。依規則，持續狀態的依賴元件沒有列 → MAJOR。

**證據**：設計 §4.4a 第 2 條、§4.1「set 與 tag」第二點、§4.2a、§8、§10、§11；`release_sign.py`（R11 第 4 步是設計新增，沿用 `git diff` 的既有寫法）。

**修正**（擇一，都在結構內）
- (a) 編譯時檢查**拿掉**「`images.source` 的 `set` = `deploy/ots/image/set`」，改成只看韌體自己帶的檔之間：`images.source` 的 `set` 等於 `images.tags` 裡 OTS tag 的 `-s<k>`。「輸入比映像新」留給 R11 第 4 步（簽章時），編譯不受換 `set` 影響。
- (b) 保留，但照實寫成擁有者的選擇：§10 加並存狀態、§11 加一列（firmware 編譯失敗、R11 拒簽、OS 安全修正的出口＝pin 停在換 `set` 之前），§17 讓擁有者知道「換 `set` 會凍住出貨直到新組走完」。
- 兩種都要：§11 加「R11 第 4 步拒簽」這個持續狀態與出口；T-L2 依選擇加一臂（(a)：`set` 比 `images.source` 新 → 編譯 0；(b)：→ 非 0、印出口）。

### M4 — MAJOR（design：介面與擁有權的範圍）：下限把只在 PR 檢查、韌體編譯、reader-test 用的程式也算成「映像的輸入」，改它們就要換組、換 tag、現場重做卡；檢查腳本本身有錯時會卡死

**情境**
- 下限 = `deploy/ots/image`、`.github/workflows/ots-images.yml`、`scripts/ci/ots`（§4.1）。但 `scripts/ci/ots/` 裡的 `check-ots-images.sh`（PR 檢查）、`ots-images-consistent.sh`（韌體編譯、PR 檢查）、`lint-ots-images.py`（CI 拷貝）都**不在 build job 裡執行**；`ots-images.yml` 也裝著 reader-test job 的步驟。
- 修 PR 檢查的一個錯字、調 reader-test 的一條斷言、修 `ots-images-consistent.sh` 的一個誤判 → 下限變了 → R11 第 4 步拒簽直到換 `set` → 新 tag → 第 10 步要旗標 → **現場 OTS 節點要重做卡**（§17.2、§8）。產出的映像位元組其實不受這些改動影響。
- 卡死的情況：`ots-images-consistent.sh` 有誤判、讓編譯失敗。修它 = 改下限 = 要換 `set`（否則 R11 第 4 步拒簽）；換了 `set`，在 M3 的 (b) 下編譯又因 `set` 不符而失敗，要等新組走完。
- §15 寫「下限 = 產出被證明檔的 build job 執行的全部程式」；實際的下限比這個寬，寬出來的部分只帶來成本，沒有帶來保護。

**證據**：設計 §4.0 第 1 步（`scripts/ci/ots/` 的五個檔）、§4.1「輸入集合」、reader-test 段、§4.2a、§4.4a、§15 第 2 點、§17.2。

**修正**（結構不變：下限仍是常數、仍在 `release_sign.py`）
- 分目錄：build job 執行的放 `scripts/ci/ots/build/`（下限）；`check-ots-images.sh`、`ots-images-consistent.sh`、`lint-ots-images.py` 放下限外（例如 `scripts/ci/ots-check/`）。
- reader-test 的邏輯放進下限外的一支腳本（例如 `tests/ots-reader/run.sh`），workflow 裡 reader-test job 只有一行呼叫它；這樣調 reader-test 不改 workflow 檔。lint 的「build job 只呼叫 `scripts/ci/ots/build/`」照舊。
- §15 第 2 點與 §17.2 的「哪些改動要換組」照新範圍改寫。T-S4 加一臂：只改 `scripts/ci/ots-check/…` → 第 4 步通過；負對照：v6 的下限 → 拒簽。

---

### m1 — MINOR（implementation detail）：編譯檢查只比 `ots.manifest` 與 `images.tags`，不比 `images.*` 四檔彼此是不是同一組

PR② 若把兩次 run 的檔混在一起（`images.tags` 來自 run X、`images.sha256` 來自 run Y），編譯通過；PR 檢查（建議性）、R11 第 2 步（R5 的 run／attempt 來自 `images.source`）、做卡的比對會擋，所以不會上機，但不是「編譯時」。**修正**：第 2 條加「`images.source` 的 `set` = `images.tags` 裡 OTS tag 的後綴」與「`images.sha256` 的檔名集合 = 由 `images.tags` 依檔名契約推出的集合」。T-L2 加兩臂。

### m2 — MINOR（design：依賴元件少一列）：預載卡、閘門不是 `valid` 的節點，OTA 試用一定退版；今天的新格式卡不會

今天新格式卡的 p6 是空的，95 只刷新已有的 tenant（refresh-existing-only），所以沒有 OTS tenant、autocommit 不擋。預載後 p6 有 `apps/opentakserver/ots.manifest`，autocommit 的迴圈（`batman-autocommit:607-617`）不看閘門；閘門不是 `valid` 時 payload 不跑（`gate.sh:92-94`）、guardian 不發 verdict → `no this-boot drift verdict yet` → 退版。如果有在認領前（工廠、bench 的 root sysupgrade）或 verdict 掉出 `valid` 時 OTA 的路，這是 preload 帶進來的新行為。**修正**：§11 加一列「預載、未認領或非 `valid`，OTA 試用」，寫清楚是否有這條 OTA 路；有的話照實列進 §16（決定 4 的耦合範圍）。

### m3 — MINOR（design：照實寫）：耦合的出口少寫了今天就有的兩個

§11 倒數第二列與 §16、§17.3 的出口寫「重做卡、放回 tar、換 8 GB 板、或之後的版本」。今天就有：試用中操作員 `batman-slot commit`（`batman-autocommit:699-712`，§15 只在 X20 提到），以及移走 tenant（p6 沒有 `apps/opentakserver/*.manifest` 就不擋，`:609-610`；refresh 只刷新已有的 tenant）。請加進這三處，讓現場拿到 4 GB 板配預載卡的人知道怎麼出來。

### m4 — MINOR（implementation detail）：reader-test `permissions: {}` 時 `actions/checkout` 是否還能拿到 repo

reader-test 要跑 `tests/prov-p2/firstload-gate-255.sh` 與 firstload，需要 checkout。`GITHUB_TOKEN` 沒有 `contents: read` 時 checkout 公開 repo 的行為 ⚠️ 未確認。reader-test 碰不到被證明的檔（attest 以 artifact ID 下載），給它 `contents: read` 不影響 §15 的論證；或確認 `permissions: {}` 可行並寫進 §14。T-O3 加一臂「reader-test 真的跑到 firstload 的載入段」（防止 checkout 失敗被當成「沒東西可測」而通過）。

### m5 — MINOR（implementation detail）：第 10 步的上一版來源

- `c.file_at(c.bm, c.prev["feed"], "deploy/ots/ots.manifest")` 少了 `name` 參數（`release_sign.py:264`）。
- PR③ 之前簽的版本，「上一版 rootfs 的 `ots.manifest`」用「上一版 pin 的 `deploy/ots/ots.manifest`」代替；在 M1 修好之前，owner 的溫樹可能出過和 pin 不同的 manifest。只影響 PR③ 後的第一次比對；照實寫進 §14（⚠️），或第一次比對時從 `releases/<prev>/` 已存的 `root.squashfs` 雜湊對應的 payload 讀（若擁有者手上有）。

### m6 — MINOR（design）：「PR③ 先、PR② 後」只靠流程

PR② 若先合併，PR③ 之前的 `release_sign.py` 對帶 `-s1` 的韌體簽得出（T-S5 第一臂就是在證明這件事），現場全部退版。建置時就能擋：`ots-images-consistent.sh` 在四個 `images.*` 都在時，另外要求 `scripts/lib/release_sign.py` 定義 `OTS_INPUTS_FLOOR`（grep 一行）。和 B-m8 一樣只防失誤、不防擁有者跑別的 clone，照實寫。

### m7 — MINOR（implementation detail）：Makefile 的呼叫寫法

以 `sh ../../scripts/ci/ots/ots-images-consistent.sh` 呼叫，不依賴執行位元；`[ -f … ]` 分開的寫法要讓 `check-payload-manifest.sh` §3 的正則仍抽得到四個來源（它只看 `$(INSTALL_(BIN|DATA))` 行，`Makefile:59-66` 的邏輯）。T-L1 已有，照實作補一臂。

---

## 3. 第五輪發現逐條核對（`review-v5-A.md`）

| 發現 | v6 | 核對 |
|---|---|---|
| **B1**（procd validate 裡等 35 秒 → 看門狗） | 決定 4：節點不改 | ✅ 消失。`405-card-ots-flow.mmd:4`、`:15-16` 寫明 L9 與 `ota-armed.tenants` 拿掉；§4.7、§19 基準狀態圖不改；全文沒有任何依賴 `batman-slot`、`platform-ab.sh`、`autocommit` 改動的地方 |
| **M1**（35 秒短於 guardian 間隔） | 同上 | ✅ 消失 |
| **M2**（PR① 換 tag、R11 第 10 步不跑） | tag 改在 PR②；編譯檢查；第 10 步每版都跑 | ⚠️ 第 10 步的修法正確（每版跑、上一版從 `releases/<prev>/` 或 `c.prev["feed"]`、只有沒有 log 時不比，T-S5 有負對照）；tag 移到 PR② 正確（`--literal-pathspecs deploy/ots/image` 不會比對到 `deploy/ots/images.*`，也不會比對到 `ots.manifest`／`profile.yaml`）。**但編譯檢查在 PR①→PR② 之間不存在（新 M2）**，而且只在套件重建時跑（M1） |
| **M3**（第 9 步掃 token 改得到的 records） | 第 9 步迭代擁有者的 `c.log`；records 的檔對 log 的雜湊 | ✅ T-S3「刪 records 一行 → 仍拒簽」是負對照。log 與 records 同一行（`release_sign.py:785-791`） |
| **M4**（`autocommit.log` 新行的三個讀者） | 不新增 log 行 | ✅ 消失；§4.7 引用的既有行與行號正確（`:245-247`、`:250`、`:672`） |
| m1–m6（節點細節） | 節點不改 | ✅ 消失 |
| **m7**（`$TMP` 門檻太高） | 開頭 `I＋2 GiB`；每個 tar 上限 `2×I`；邊寫邊查 | ✅ T-C4 有兩臂與負對照 |

前幾輪的修正沒有被 v6 弄壞：card405 的順序（先驗 S → 有上限讀清單 → 使用者身分讀檔 → 先比雜湊再解析 `manifest.json`）、p6 公式（`(T+I+M)×1.03＋2048`，moby `Load` 整包解到 `<data-root>/tmp`）、`-m 0`、放入後量 `df`、32 GB 上限（`4016＋P6_MB＋2 ≤ 28672`，估計約 19 GiB）都和 v5 相同，與 `card405.sh:151-171` 的分割區配置一致（實作時 `mkfs.ext4` 要加 `-m 0`，今天 `:170` 沒有）。

## 4. 有查過、成立的部分

- **job 拆分**：attest 以 build 的 `artifact-id` 下載。reader-test 執行下限外的程式；它即使拿到 runner 的 runtime token、刪掉 build 的 artifact 再上傳同名的，新的 artifact 有新的 ID，attest 用舊 ID 下載會失敗（只造成 DoS，不能換被證明的檔）。這個論證成立。build、reader-test 是不同的 VM。
- **docker 驅動**：不拉 `moby/buildkit`；`# syntax=` 禁止（除非帶 digest）、`FROM`／`--mount from=` 帶 digest、不准 `ADD http`，這些把「建置時從網路拿的程式」收斂到 lock 檔。成立。
- **R1 起點從 `c.log`**：找不到就列完整歷史，T-S2 有負對照（v5 列 0 行）。成立。X9 能改 log，設計照實列為 S 擋不住的行為者。
- **`file_at` 上限**：先 `git cat-file -s`。成立。
- **節點的 log**：§4.7 說的三行今天都在，原因字串來自 `health_ok` 的最後一次（`:638`），`autocommit.why` 是最後一輪的原因；設計的「例如 `payload opentakserver: drift not OK`」正確。隔離後沒有 tar、沒有閂 → 照常擋，§4.7「tar 被隔離 → 退版」正確（隔離之前那幾次開機有閂、不擋，這是今天的行為）。
- **§17.2**：第一組出貨要旗標、現場 OTS 健康的節點會退版要重做卡，寫得照實。

## 5. 停止規則

這是擁有者定結構後的第三輪（第 4、5、6 輪），擁有者在第五輪後已給了決定 4。本輪的 M1–M4 **都在擁有者的結構之內**，也都在決定 4 的方向之內：

- M1、M2：決定 4 的「建置時擋」怎麼落在 OpenWrt 上（一行 `PKG_FILE_DEPENDS` 或 clean；檢查行提前到 PR①）。
- M3：編譯檢查該比什麼（拿掉 `set` 比對，或照實畫出換組期間的持續狀態）。
- M4：下限的範圍（分目錄），不改「下限是擁有者的常數」這個結構。

沒有一條表示結構本身不可行。共同點是：v6 把保證從「節點上」搬到「建置時」，但沒有對建置系統（OpenWrt 的重建判斷）與合併順序做和節點一樣的狀態模型；§10 的 S 圖只畫一個 set，沒有畫「兩個 set 並存」與「建置樹是舊的」。修完這四條不需要新機制，建議改完後只針對 §4.4a、§4.6、§10、§11、§15、§18 的改動送一次確認，而不是再一整輪。

## 6. 判定

**REJECT**：M2、M3、M4 是 design MAJOR，M1 是 implementation-detail MAJOR（決定 4 的硬保證靠它，必須在實作清單裡附溫樹負對照）。全部能在擁有者的結構內、以小改動修好。
