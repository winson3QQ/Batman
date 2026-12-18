# 審查 A：`405-card-ots-design-v2.md`（第二輪）

審查者 A。重點：節點端與燒卡工具（card405.sh、wbox-stamp.sh、firstload、95-batman-storage、gate.sh、payload-run、batman-autocommit、applynode.go、firmware build-board.sh）。唯讀，只讀原始碼，沒有碰真機、沒有連網。Batman 工作樹 `88dc90b4`（設計檔未追蹤），firmware `e9a4d15`。

擁有者的結構決定（雜湊經 PR 進 golden、隨 S 簽；tar 放 Batman-P release；證明只當稽核）不重議。下面只檢查這個結構有沒有套得完整、正確。

## 0. 先前技術（先查）

§3 有，附來源，加了「雜湊進已簽的發版 metadata」一列（Torizon、Foundries、Ubuntu Core），結構說明清楚。沒有遇到專利。**沒有先前技術的 MAJOR。** 一點與 F1 有關：balena `preload` 實際上是在 PC 上把映像**載進** docker data-root（卡上放的是解開的映像庫，不是 tar），所以它沒有「tar＋解開的映像」兩份的問題。v2 不採用的理由（WSL、不在 PC 跑 dockerd）在 v1 時成立；但 F1 的空間結果出來之後，這個取捨要重新寫一次理由（見 F1 修法 c）。

## 1. 更正我第一輪的紀錄

第一輪 A-F1 寫「(a) kernel 沒重讀分割表 → `exit 1`，這次開機裡 p6 還是原大小、照樣載入」。**這是錯的。** `exit 1` 在 1b（`95-batman-storage:278` 附近），在第 4 步安裝 init、第 5 步掛載之前，所以那次開機 p6 **根本沒掛載**；閘門的 payload 類要求 `/opt/batdata` 已掛載且沒有 `batman-storage.crit`（`gate.sh` 的 `_bg_data_ok`、`batman_gate` 的 `payload:valid` 分支），firstload 與 dockerd 都被拒絕。真正會「在小 p6 上載入」的只有：(b) sgdisk 失敗或讀不到 GUID 的 fail-open（`:281`、`:284` 附近 "continuing on small p6"）、e2fsck rc ≥ 4 跳過 resize、線上 `resize2fs` 失敗（`batdata-mount` boot() 只記一行）。這些都是**永久**的小 p6，不是延後一次。v2 §9 第二列照我錯的說法寫了「exit 1 或 fail-open」，要改。

## 2. 第一輪發現逐條核對（只看 A 的；B 的掃過，見 §4）

| 第一輪 | v2 的處理 | 判定 |
|---|---|---|
| A-F1 p6 大小 | §4.3 第 5 步：tar＋`images.size`＋2 GiB | **未解決**：見 F1（漏了 docker load 的暫存副本與 ext4 開銷；結果超過最小支援的 16 GB 卡） |
| A-F2 tar 與版本沒綁 | 雜湊在 golden；`RepoTags` = `IMAGE` 集合；T-C1 有「tag 不符」 | 解決 |
| A-F3 `gh` 在使用者權限域 | 結構 ①，做卡不用 `gh`；§15 把「同 uid 改 sudo 別名」寫成不在範圍 | 解決 |
| A-F4 root 開使用者路徑 | 以 `SUDO_USER` 讀；T-C3 有負對照 | 解決，但缺一個條件（F5） |
| A-F5 卡上只放 manifest | 採用 | 解決；但漏了 refresh 也會把新的兩個 golden 檔搬上 p6（F3） |
| A-F6、F7 | 不適用 | 同意 |
| A-F8 `RELVERIFY` 來源 | §4.4 build-board 非 root 先建主機版 | 解決（見 §3 的備註） |
| A-F9 §11 少的列 | 記憶體列、永久佔用列有；**OTA 換 OTS 版本那列的證據與結論是錯的** | **未解決**：見 F2 |
| A-F10 CI 讀者是替身 | 原生 arm64、busybox 跑 firstload、T-R1 為唯一證據 | 解決（加 F6 的一個限制） |
| A-F11 雜項 | 進 §0a，各附測試 | 解決 |

## 3. 從實際使用出發：預載卡第一次開機（照原始碼推）

1. 卡：p6 = `P6_MB`，有 `apps/opentakserver/ots.manifest`（0644 root）與 `apps/opentakserver/images/{*.tar, manifest.sha256}`。
2. S10 `95-batman-storage`：1b 長大（或上面 §1 的幾條失敗路）；LUKS 能用時遇到已有 ext4 → 不加密、繼續（`:302-312` 附近）；第 5 步 `batdata-mount boot`：掛載、線上 resize、`refresh_payload_config`（看到 `*.manifest` → 把 golden **每一個**一般檔補到 p6，含 v2 新加的 `images.sha256`、`images.size`）、`restore_payload_guardians`（產生 guardian、`enable`、`start` → rc.common 閘門以 factory-pending 拒絕）。
3. S95 firstload：閘門拒絕，`return 1`，沒有閂。dockerd 也被拒絕。
4. 認領：`applynode.go:451-458` 先起 core（dockerd 在 core，因為名字不是 `batman-payload-` 開頭），再在 V0=f1 時跑 `firstload boot`：設閂、停 guardian、刪 S 連結、背景載入。
5. 載入：`docker load -i` 每個 tar，`LOAD_TIMEOUT=600`，成功後 tar 移到 `loaded/` 永不刪；失敗累計、3 次隔離（`batman-ots-firstload:96-159`）。
6. guardian → `payload-run`（不 pull，`MEMTOTAL_MIN_MB 7000`）→ gateway 比對 OTS 版本。

F1 在第 5 步、F2 在之後的第一次 OTA、F3 在第 2 步。

---

## 4. 發現

### F1 — MAJOR（design：生命週期、資源、平台）：p6 大小規則仍然不夠，而且規則算出來的映像檔放不進最小支援的 16 GB 卡

- **情境 1（規則少算）**：節點的 dockerd 27.3.1（§14：`PKG_VERSION:=27.3.1`）用傳統映像庫時，`docker load` 會先把整個 tar 解到 `<data-root>/tmp` 下的暫存資料夾，再把每一層套進 overlay2，結束才刪暫存（moby `image/tarexport/load.go` 的 `Load`：`os.MkdirTemp` + `chrootarchive.Untar`；daemon 的 TMPDIR 是 `<data-root>/tmp`。⚠️ 這是我對上游原始碼的記憶，本輪沒有重讀，要對 v27.3.1 確認）。data-root 在 p6（`99-batman-payload-docker`：`/opt/batdata/docker`）。所以載入 OTS 那一刻 p6 要同時放：三個 tar（≈ `images.size`）＋已載入的映像＋OTS 的暫存解開（≈ 3.37 GB）＋正在套的 OTS 層。用 §14 的數字估：4.74＋1.37＋3.37＋3.37 ≈ 12.9 GB；規則給的是 4.74＋4.74＋2.15 ≈ 11.6 GB，還沒扣 ext4 的 metadata 與 card405 `mkfs.ext4`（`card405.sh:170`）預設的 5% 保留塊（容器以非 root 寫 volume 時用不到保留塊）。在「p6 沒長大」這條路上（§1 的 fail-open、resize 失敗），OTS 的載入會 ENOSPC，三次後隔離，OTS 永遠不起來；而且已經套進去的層留在映像庫裡，佔著空間。這正是 v2 想用這條規則避開的情況。
- **情境 2（平台）**：最小支援卡是 16 GB（`docs/storage-architecture.md:31-32`）。規則本身：4016 MiB 固定＋p6 ≈ 11089 MiB＋2 ≈ **15107 MiB（≈ 15.84 GB）** 的映像檔。市面「16 GB」卡的實際容量常在 14.8–15.9 GB 之間（⚠️ 一般知識，沒有量我們用的卡），很多張放不下；加上情境 1 的暫存項就超過任何 16 GB 卡。§9「各平台」只有 Pi 4／Pi 3，沒有「卡的大小」這條路徑；§17 也沒告訴擁有者「預載卡最小要多大」。另外一張 15 GB 的映像每次燒卡要寫 15 GB（多數是零），WSL 上 `.img`／`.gz` 的空間與時間也跟著變大。
- **證據**：上面所列；`card405.sh:147-148`、`:170`；`batman-ots-firstload:96-104`、`:145-159`；`95-batman-storage` 1b 與 `batdata-mount boot()` 的 resize。⚠️ tar 大小 ≈ `images.size` 是我的估計（§14 也寫「實作時量」）。
- **修法（要擁有者選，再寫回 §4.3、§9、§17）**：
  - (a) 規則改成照節點真正的峰值算：`tar 總和 + images.size + 最大單一映像（docker load 的暫存）+ ext4 開銷與保留塊 + 2 GiB`，並寫明「`P6_IMAGES` 的卡最小 32 GB」；或
  - (b) 不把 p6 做到放得下峰值，改為接受「p6 長大是載入的前提」：但節點一行不改的話，長大失敗時載入就會寫滿 p6（第一輪 A-F1 的原問題）——這要明寫為接受的殘餘，並證明寫滿期間 OS 的行為；或
  - (c) 重新考慮 balena 的做法（卡上放解開的映像庫，不放 tar），或讓 CI 產出 gzip 壓縮的 docker-archive（`docker load` 會自動解壓；⚠️ 要在 27.3.1 上確認；firstload 只認 `*.tar` 檔名、比的是檔案本身的雜湊，所以 golden 的雜湊就要是壓縮檔的雜湊）把 tar 那一項縮小。
  - 不管選哪個：§14 加「`docker load` 的暫存在 data-root」這條假設與證據；T-R1 的「不長大」變體要記錄載入期間 `df` 的峰值；T-C5 依新規則；負對照＝照 v2 的規則做卡，在不長大的變體上 OTS 載入失敗。T-R1 的「不長大」變體需要一個強制走 fail-open 的方法（今天只有 `BATMAN_FAULT_INJECT=mbr-after-grow`），要在追溯表寫明怎麼做。

### F2 — MAJOR（design：生命週期路徑、依賴元件；證據與結論相反）：OTA 到換了 OTS 映像 tag 的韌體，autocommit 會退版，不是「不會因此退版」

- **情境**：§8 倒數第三列、§11 最後一列、§9「升級」列都說「autocommit 不看 payload 健康（`batman-autocommit:12-15`），不會因此退版」。原始碼相反：
  - `batman-autocommit:16` 自己寫 "Steady-state tenants (no latch) still gate on drift as before"；
  - 健康檢查對每個有 `*.manifest` 的 tenant，沒有 firstload 閂就要求這次開機的 drift 檔存在、一分鐘內、`"status":"OK"`，否則 `return 1`（`batman-autocommit:607-617`）。
  試用槽開機時，`refresh_payload_config` 先把 p6 的 `ots.manifest` 換成新 golden 的 tag；p6 上沒有那組映像（`payload-run` 不 pull，`:49-50`），guardian 起不來，drift 不是 OK，也沒有閂（沒有新 tar 就不會設閂）→ 試用永遠不提交 → 退版。退版後舊槽的 refresh 把 `ots.manifest` 改回來。
- **後果**：在映像送到現場的機制（§16「另案」）之前，**任何改了 OTS／postgis／rabbitmq tag 的韌體，所有已有 OTS 的節點都升不上去**（每次 OTA 都退版），不只是「OTS 暫時不起來」。這和 §17 第 2 點「映像換版就要新版韌體」直接相關：擁有者要知道換 OTS 版本會擋住整批 OTS 節點的 OTA。這是第一輪 A-F9 第三點要求的東西，v2 引了證據但結論寫反了，所以 A-F9 沒有真的解決。
- **修法**：§8、§9、§11 照 `batman-autocommit:607-617` 改寫（行為：試用不提交、退回舊槽；擁有者看到的：OTA 失敗、autocommit.log 的 "payload opentakserver: drift not OK"）；§17 加一點：「換映像 tag 的韌體，在映像送達機制做好之前，對有 OTS 的節點是升不上去的」，由擁有者決定是否接受，或把「映像送達」從另案拉回清單。測試：可以用既有的 autocommit dry-run 測試座（`AUTOCOMMIT_DRYRUN=1`）加一列「manifest 的 IMAGE 不在本機 → 判定不健康」；負對照＝把 tag 改回已載入的那個 → 健康。

### F3 — MAJOR（design：介面契約，讀者沒有列；依審查規則）：`refresh_payload_config` 會讀並複製 golden 新加的 `images.sha256`、`images.size` 到每一個節點的 p6

- **情境**：§4.3 第 2 步把兩個新檔放在 `usr/share/batman/payload-golden/opentakserver/`。`refresh_payload_config` 對已有 manifest 的 tenant，把 golden 資料夾裡**每一個**一般檔（除了 `secrets`）複製到 `$MOUNT/apps/<tenant>/`，並寫進 `.golden-files`（`95-batman-storage` 的 `refresh_payload_config`，`for f in "$golden"*` 那段與之後的 prune）。所以每次開機、每個 OTA 過的 OTS 節點，p6 上都會多出這兩個檔。我查到的結果是無害的：guardian 只依名字跑 `*.fw4.uci`、`verify-profile-*.sh`、`reconcile-resources.sh`，`payload-run` 只讀 manifest 指名的檔。但 §6 契約表、§5 擁有權表都沒有這個讀者，§4.3 第 6 步「其他設定不放、設定只有一個寫入者」也就不完整。
- **修法（擇一）**：(a) 把兩個檔裝到 golden 以外的路徑（例如 `usr/share/batman/payload-images/opentakserver/`），refresh 就不是讀者，p6 也不多東西——建議這個，改動最小；或 (b) §6 加一列，讀者 = 95 refresh，測試 = 對做好的映像跑 refresh（`tests/` 已有對 95 的測試座）後 p6 的檔案清單＝預期、guardian 與 `payload-run` 不讀它們。同時 Makefile（`feed/batman-payload-host/Makefile:160-169`）的安裝列要在追溯表有一列。

### F4 — MINOR（design：擁有權）：p6 上的 `ots.manifest` 與 `images/` 是「依時序交接」的兩個寫入者，§5 只寫了一個

`ots.manifest`：做卡時 card405 寫；第一次開機起 95 refresh 只要內容和 golden 不同就改寫它（OTA 後就會）。`images/`：firstload 會移動 tar、建 `loaded/`、`failed/`、`.fail-*`，那是寫，不是 §5 寫的「讀者」。修法：§5 這一列改成「card405（做卡到第一次開機前）→ 之後 95 refresh（`ots.manifest`）／firstload（`images/`）」，寫明交接點是第一次開機，兩者不會同時寫。

### F5 — MINOR（design：安全）：`SUDO_USER` 是 root 時，「以使用者身分讀」就等於 root 讀

從 root shell 再 `sudo`、或 `sudo -i` 之後某些用法，`SUDO_USER` 可能是 `root`；那時 `sudo -u root` 讀，A-F4 的保護就沒了。修法：要求 `SUDO_USER` 對應的 uid ≠ 0，否則拒絕。T-C1 加一列（`SUDO_USER=root` → 拒絕）。另外：建議連 `gunzip` 也在使用者身分下跑（`sudo -u "$SUDO_USER" sh -c 'cat parts | gunzip'`），root 只收位元組流寫進自己的副本，root 不解析不可信的 gzip。測試座提醒：`tests/405/card-405.sh` 用 `env -i`（`build()`），`SUDO_USER` 是空的，所有預載列都要明確給一個真的非 root 帳號。

### F6 — MINOR（design：依賴元件的限制）：`LOAD_TIMEOUT=600` 沒有對這組映像的實測餘量

CI 的讀者測試用 `docker` 替身，不會強制 firstload 的 600 秒（`batman-ots-firstload:43`、`:96-104`）。firstload 註解寫「~2.5 min/Pi4」，但那是哪一組映像、哪一類卡沒有記錄；OTS 映像 3.37 GB，若 F1 的暫存解開成立，SD 卡上要寫約兩倍。慢卡超過 600 秒就被殺、累計、三次隔離，OTS 永遠不起來。修法：§14 加這個假設；T-R1 記錄每個 tar 的載入秒數，與 600 比；§17 寫明支援的卡速等級。

### F7 — MINOR（design：跨元件對話）：L8（卡 → 節點第一次開機）只有「參照」，沒有畫

`255-radio-owner-ladders.mmd:66` 只有一行「firstload 脫離執行一次」。本設計讓新卡第一次帶著三個大 tar 走這條路，firstload ↔ dockerd ↔ guardian ↔ payload-run ↔ gateway 的對話（含 dockerd 活著但 load 卡住 → 600 秒；load 失敗 → 累計、隔離；載入中斷電 → 下次開機重試；最後「擁有者以為 OTS 會起來」與「實際已隔離」的對照，以及擁有者從哪裡看得到隔離）沒有畫在任何階梯圖上。修法：在 `405-card-ots-flow.mmd` 加 L8，或在 `405-ladders.mmd` 加，依 design-state-model 的三種情況畫。

### F8 — MINOR（design：安全的說法）：bench 的 T 是公開的，bench 卡的「驗過已簽清單」沒有真實性

`tests/keys/README.md`：T 的私鑰是任何人都能從固定名字推出的。所以 bench 映像任何人都能簽，bench 卡上 `images.sha256` 的「已簽」只代表完整性一致，不代表來源。§13 結尾「擁有者相信…＝實際」、§15「沒有 S 的簽章就做不出被接受的卡」、§4.3 第 7 步的輸出字句，對 bench 都要改說法。修法：bench 時輸出改為 `verified against … (bench: test root T, public — not an authenticity check)`；§15 加一句。

### F9 — MINOR（implementation detail）：其他

- §4.3 第 6 步寫「`images/` 放三個 tar」：路徑要明寫 `apps/opentakserver/images/`（firstload 只看 `$APPS/*/images`，`batman-ots-firstload:57`）；目錄模式與擁有者（root、0755）也要明確設定，T-C2 比對。
- `images.sha256` 的檔名契約：要是 `[a-z0-9._-]+\.tar`，不含 `/`、不以 `.` 開頭；firstload 只載 `*.tar`，名字不對的檔會被默默跳過。card405 檢查，T-C1 加一列。
- 第 7 步的輸出把「3」寫死；改成實際數。
- SOC=bcm2710 加 `P6_IMAGES` → 走舊模式、默默忽略；要拒絕（build-board 或 build-ab-image），T-F1 加一列。
- §4.4：非 root 建的主機版 `batman-relverify` 由 root 執行。這和今天 card405 以 root 從擁有者可寫的工作樹 `go build`（`card405.sh:81-84`）是同一個信任範圍（同 uid 不在範圍，§15），不是新的暴露；但 OpenWrt 建置環境可能帶 `GOOS`／`GOARCH`，主機版要明確清掉，T-F1 的「真的以 sudo 跑」會抓到。
- JSON 解析（`manifest.json`）要的工具（`python3` 或 `jq`）加進 `card405.sh:36` 的工具檢查。
- `$TMP` 要在磁碟上而不是 tmpfs（約 5 GB 的副本），開頭檢查可用空間；併入 §0a 的 WSL 空間那條。

## 5. 有查過、成立的部分

- S 驗過才允許、`other`／`UNVERIFIED` 拒絕（`card405.sh:92-109` 的 `TRUST` 分支可直接接）；先驗雜湊再解析 `manifest.json`，所以 root 解析的是已在已簽清單裡的內容。
- 新卡 p6 是已有 ext4 → 95 不會 luksFormat、不會 mkfs（`95-batman-storage` 第 2、3 步），預載內容保得住。
- 未認領不載入：`gate.sh` 的 payload 類要 `valid` 且 p6 可用；認領時 `applynode.go:451-458` 先起 core（含 dockerd）再跑 firstload；載入中 autocommit 以閂容忍（`batman-autocommit:611`）。
- `payload-run` 不 pull（`:49-50`），缺映像不會被偷偷從 Docker Hub 拉。
- refresh 只認已有 manifest 的 tenant（`refresh_payload_config` 的 `ls "$dst"/*.manifest` 閘門），所以卡上只放 `ots.manifest` 就夠讓 95 補齊其他檔。
- build-board 第 9 步的現況（`scripts/build-board.sh:251-263`：傳 `ROOTFS`／`BOOTDIR`、跑舊不變式；`env` 不加 `-i`，`SUDO_USER` 會傳下去）與 §4.4 的改法對得上。
- §0a 的實作細節各有測試；B 的第一輪發現在 §0 都有對應的處理，我掃過 B-F8、F12、F13、F14、F15 在正文的落點，成立。

## 6. 判定

**判定：REJECT（改成 v3 再整份審）。** 理由：F1（第一輪 A-F1 未真的解決，且與最小支援卡衝突，要擁有者選方案）、F2（第一輪 A-F9 的 OTA 列證據與結論相反，後果是換映像 tag 會擋住整批節點的 OTA）、F3（依規則：新介面的讀者沒有列）都是 design MAJOR。結構（雜湊進已簽 golden、做卡離線比對、節點不改）本身沒有問題；F3 的建議修法是一行路徑變更。F4–F8 是 design MINOR，v3 一併處理；F9 是實作細節，進實作 PR 清單並各附測試。

這是同一機制的第二輪；若第三輪 F1 仍是 design MAJOR，依停止規則要回到擁有者決定結構（F1 的 a／b／c 其實就是一個結構選擇，建議這一輪就先問擁有者）。

另外提醒（不是設計發現）：T-R1 要用 45d7（8 GB），依記憶 45d7 從 12-18 起斷電、沒有可切換的插座，要先和擁有者排硬體時間。
