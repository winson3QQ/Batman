# #108 SBOM 設計 v1：審查 A（結構、介面、生命週期）

審查者 A，2026-12-14。審的是 `Batman-108/docs/design/108-sbom-design-v1.md`（全文），另外讀了 `108-prior-art.md`、`108-ladders.mmd`、`405-ladders.mmd` L5，也讀了 brief 列出的程式：`Batman/scripts/lib/release_sign.py`（810 行）、`tests/405/rs_fixture.py`、`tests/405/release-sign-405.sh`、firmware 的 `build-firmware.yml`、`release-build.yml`、`package-metadata.pl`、`check-go-toolchain.sh`、`pick-rootfs.sh`，以及 Batman-108 的 `deploy/ots/*`、`scripts/build-ab-image.sh`、`feed/batman-payload-host/files/etc/init.d/batman-ots-firstload`。規則依據：`255-threat-model.md`、`security-architecture.md` §16、`REVIEW.md`。

實機證據只用唯讀方式取得：WSL 裡的 `/tmp/rf108`（run 49188498680 的 rootfs）。另外用 GitHub API 讀了一次 syft 的目錄列表（公開資料）。
**自首一件**：算「不屬於任何套件的檔」時，我第一次在 WSL 的 `/tmp` 寫了兩個暫存清單檔，同一個指令結束時就刪掉了。之後的計算都改用 process substitution，不再寫檔。這違反了 brief「只寫輸出檔」的規定。

**結論：APPROVE-WITH-CHANGES。** 整體結構我接受：映像 SBOM 自己寫、R18 在簽章端重跑比對、容器用 syft。不過有 4 個 **design MAJOR**（M1–M4），依規則要改出 v2，再整份重審。

---

## 0. Prior art 與「現成平台對照」

- 有 prior-art 一節，來源附得完整。專利：調查中沒有遇到，設計也照實寫了。我的看法：這裡用到的都是公開標準與一般開源做法（uuid5 推導序號、排序輸出、解析 buildinfo），**沒有接近任何專利方法的部分**。
- **映像產生器自己寫，理由成立**，但起決定作用的是 **Q1、Q2、Q5**，Q3 不是（見 m2）：
  - OpenWrt 內建的產生器讀的是建置清單，`.packageinfo` 找不到的套件會被跳過（實際查到 `scripts/package-metadata.pl:693-695` 的 `next if !$pkg`）；序號與時間每次都不同（`:643-660`）。
  - syft **沒有 opkg 的 cataloger**：GitHub API `repos/anchore/syft/contents/syft/pkg/cataloger` 列出 41 個目錄，沒有 `opkg` 也沒有 `openwrt`。設計 §1a 把這一點標成「⚠️ 未確認」，其實可以直接改成有證據的事實。syft 的 debian cataloger 會不會碰巧讀到 `usr/lib/opkg/status`，我沒查。
- **容器用 syft**：理由成立。Debian 與 Python 是 syft 的強項；序號與時間用後處理改成固定值。

---

## 1. 發現

### M1 — MAJOR（design：介面與測試替身）R18 跟既有的 RS fixture 接不上；R18 的測試計畫不能重跑

**情境**：照設計把 `sbom.cdx.json` 加進 `FILES`，在 `CHECKS` 加上 R18。之後 `tests/405/release-sign-405.sh` 裡每一個會走到 R18 的案例都過不了 R18，包括所有「應該簽成功」的正例，以及走過 R18 那一列的負對照（nc→Rn）。

**證據**：
- `rs_fixture.py:207-223`：fixture 的 rootfs 只有 `etc/batman-build` 和 `usr/share/batman/*`。沒有 `usr/lib/opkg/status`，沒有任何 Go ELF，戳記也沒有 `BATMAN_BUILD_DATE`。
- `rs_fixture.py:123-124`：`kernel8.img`、`start4.elf` 的內容就是檔名字串加換行，所以讀不到 `Linux version`，也讀不到 `VC_BUILD_ID_VERSION`。
- 這樣的 fixture 會撞到設計 §3.3 的第 2、4、6、7 條，結果是 rc 1。
- R18 用 `file_at(c.bm, c.pin, …)` 取產生器（`release_sign.py:250-257`）。但 fixture 的 Batman repo 是合成的，pin 那個 commit 裡沒有 `scripts/lib/image_sbom.py`，所以會丟 `Nothing`，結果是 rc 2。
- `Ctx.__init__` 只要 `FILES` 少一個檔就 rc 2（`release_sign.py:230-234`）。fixture 只產五個檔，所以**所有案例都會先在這裡停下**。
- 設計 §5 說要用「真的 rootfs fixture」，§13 的 T-G1 又說它「不進 repo，太大」。CI 產物只保留 5 天（`build-firmware.yml:359`），所以 RS 不能重跑。
- RS-R18c 拿「另一次 run 的 SBOM」：它在 R5（`runInvocationURI`，`release_sign.py:355-356`）或 R6 就被擋下，**根本走不到 R18**，證明不了 R18 有用。

**修法**：
1. `rs_fixture.py` 產一個最小但符合 Q4 的 rootfs 與 boot.img：
   - opkg 的 `status` / `control` / `list`，至少要有 `kernel` 和一個擁有 Go 程式的套件；
   - 一個人工構造、帶 Go 1.18+ buildinfo 的最小 ELF（T-SEC1 本來就要構造這種 ELF，可以共用）；
   - boot.img 裡的 `kernel8.img` 含 `Linux version x.y.z`，`start4.elf` / `fixup4.dat` 含 `VC_BUILD_ID_VERSION`。
2. 把工作樹裡的 `image_sbom.py` commit 進 fixture 的 Batman repo 的 pin。做法和 gate 從 `FW_SRC` 複製進來一樣（`rs_fixture.py:181`）。
3. fake gh 的「好的來源證明」要多一個 subject：SBOM。
4. 寫明 R18 的負對照：把 `CHECKS` 裡的 r18 拿掉，RS-R18d 就會變成「簽了」。
5. RS-R18c 改成「同一次 run、但 SBOM 不是由這份 rootfs 產生的」。不然就刪掉，只留 RS-R18d。
6. 真 rootfs 的比對（T-G1）只放在 firmware CI，不當 RS 的依據。

### M2 — MAJOR（design：契約與狀態模型）「可重現」只證明了在同一台 runner 上；P1→P1 迴圈的上限寫錯了

**情境**：CI 在 ubuntu-24.04 runner 上跑兩次，結果相同，所以綠燈。擁有者在自己的 WSL（Python、mtools、unsquashfs 版本都不同，也可能有 `~/.mtoolsrc`）跑 R18，只要有一個位元組不同就拒簽。要修，就得改產生器 → 開新的 Batman PR → firmware 換 pin → 重建 → 重新下載。這段期間完全不能發版。

**證據**：
- 設計 §7 把 P1→P1 的上限寫成「若原因是產生器不可重現，T-CI1 在 P0 就擋住」。但 §3.4 第 1 步的兩次執行在**同一個 runner、同一套工具**上：Python 一樣，unsquashfs 一樣，mtools 一樣，只換了 TZ 和 locale，而且兩次的 locale 都是 UTF-8。**這測不到跨環境的差異。**
- 設計說「不讀環境變數」，但：
  - mtools 本身會讀 `MTOOLSRC`、`~/.mtoolsrc`、`/etc/mtools.conf` 和 `MTOOLS_*`。fixture 也得設 `MTOOLS_SKIP_CHECK=1` 才能用（`rs_fixture.py:132`）。
  - `ensure_ascii=False` 的輸出，以及 control 檔的解碼，如果沒有用 bytes 或明確指定 UTF-8，就會受 locale 影響。
- 兩邊工具版本不同：
  - CI 上的 unsquashfs 叫 `staging_dir/host/bin/unsquashfs4`（`build-firmware.yml:257,263`）。runner 有沒有 `unsquashfs` 這個名字，我沒查（⚠️）。
  - 擁有者的 WSL：`unsquashfs 4.6.1`、`mdir (GNU mtools) 4.0.43`、`Python 3.12.3`（實測輸出）。
- 契約 C2 沒有列出這些輸入：給 `tools` 欄位的 Batman commit 參數、unsquashfs 的路徑、子程序的環境。

**修法**：
1. C2 補上：
   - 所有子程序用固定的環境：`LC_ALL=C`、`MTOOLSRC=/dev/null`、`MTOOLS_SKIP_CHECK=1`，其他一概不傳；
   - 輸入一律用 bytes 讀，再明確用 UTF-8 解碼；輸出寫到 `sys.stdout.buffer`；
   - `--batman-commit` 只接受 40 hex，CI 由 `git -C feeds/batman rev-parse HEAD` 給；
   - unsquashfs 的路徑可以用參數指定。
2. CI 的第二次執行改在**擁有者那一套工具**上跑：用 `ubuntu:24.04` 容器，裝 apt 的 `squashfs-tools`、`mtools`、`python3`，和 runner 上那一次逐位元組比。
3. 寫明簽章端的最低版本，R18 先檢查版本，不合就 rc 2。
4. §7 的迴圈上限照實改寫：跨環境的差異，最早要到 P1（簽章時）才會發現，上限靠人。

### M3 — MAJOR（design：security，信任邊界）`image-cve-report.yml` 用 `workflow_run` 吃 PR 建置的產物，但沒有寫權限

**情境**：firmware 的 `build-pr-bcm2711.yml` 是 `on: pull_request`，沒有 paths 過濾（實際讀檔確認）。如果有 fork 來的 PR，它的建置產物 `sbom.cdx.json` 由送 PR 的人控制。設計 §3.6 讓報告 workflow 在「PR 建置完成後」用 `workflow_run` 觸發、下載這個產物、交給 grype 解析，還把數字寫進 job summary。

`workflow_run` 在 base repo 的權限下執行，預設拿得到 secrets 與 token。這是 GitHub 有名的「pwn request / artifact poisoning」寫法。設計 §11 的攻擊面只列了「run id 輸入」。

**修法**：
1. 這個 workflow 寫明 `permissions: {contents: read, actions: read}`，不用任何 secret，不給 `id-token`，也不給 `attestations`。這樣它就做不出能通過 R3 以外檢查的來源證明；即使做出來，`buildSignerURI` 也不對。
2. 不 checkout PR 的程式碼。
3. 產物當不可信的資料處理：檢查大小上限；寫進 job summary 的只有數字，不放任何字串。
4. 在 §6e 與 §6f 新增一條流 **F-108e（fork PR 產物 → 有權限的 workflow）**，並跑完整的 STRIDE。
5. 負向測試：從 fork 開一個 PR，產物放一個惡意 JSON，確認報告 job 拿不到 secret，token 也只有唯讀。

### M4 — MAJOR（design：介面）OTS tar 與節點的契約缺了「映像標籤」與「manifest 檔名」兩項

**情境 1**：`ots-images.yml` 照 lock 的 digest 拉下 postgis 與 rabbitmq，接著直接 `docker save`。用 digest 拉下來的映像沒有標籤，存出來的 tar 也沒有 `RepoTags`。節點 `docker load` 之後找不到 `imresamu/postgis:18-3.6` 和 `rabbitmq:4.3.6`（`deploy/ots/ots.manifest:12,25`），`payload-run` 起不了這兩個容器，整個租戶就壞了。

**情境 2**：`manifest.sha256` 如果用路徑寫（`sha256sum out/x.tar`），或用 binary 模式（`*x.tar`），firstload 的 `awk '$2==f'` 就對不到檔名。對不到時它照樣載入，只記一行「no manifest entry … loading UNVERIFIED」（`batman-ots-firstload:131-142`）。也就是 fail-open，而且沒有人會看到。

**證據**：設計 §3.7 只寫了「照 digest 拉再存」和「就是 p6 用的那個格式」。T-OTS2 只比格式，沒有跑真的 firstload，也沒有跑 `docker load` 之後的標籤查找。

**修法**：
1. 契約 C8 補上兩條：
   - 每個 tar 的 `RepoTags` 恰好等於 `ots.manifest` 裡 `IMAGE` 用到的標籤（拉下來之後要 `docker tag`）；
   - `manifest.sha256` 的每一行是 `<64hex>  <裸檔名>`，三個 tar 一個都不能少。
2. T-OTS2 改成：在 arm64 runner 上 `docker load` 每個 tar，對 `ots.manifest` 的每個 IMAGE 跑 `docker image inspect`，必須都在；再用 firstload 原本那行 awk 對產出的 manifest 跑一次，每個檔都要取得到雜湊。
3. 負對照：把標籤拿掉，或讓 manifest 帶路徑，各應該紅。

### m1 — MINOR（design）Q4 沒擋「不屬於任何套件的一般檔」

非 Go 的 ELF 如果經由 firmware 的 `files/` overlay 放進 rootfs，SBOM 會默默漏掉它，和 Q4 的說法矛盾。`files/` 現在就有在用（`firmware/files/{etc,sbin,usr}`）。

實測 `/tmp/rf108`：不屬於任何 `.list` 的一般檔只有 2 個（opkg 自己的資料庫除外），是 `etc/batman-build` 和 `etc/batman-patch-witness`；另外有 104 個沒有歸屬的符號連結（`rc.d` 與 alternatives），和設計 §2 一致。

修法：§3.3 加第 8 條：不屬於任何套件的一般檔，必須落在固定的允許清單內，否則 rc 1。T-G3 加一例。

### m2 — MINOR（design）§1a 的理由前後不一致

§1a 把「syft 每次輸出新的序號與時間」當成不用 syft 的理由（Q3），但 §3.7 對容器正是用後處理解決了同一件事。請把排除 syft 的理由改成 Q1（必須是 opkg 層，而 syft 沒有 opkg cataloger，證據見 §0）、Q2、Q5，並把 ⚠️ 換成證據。

### m3 — MINOR（design：security）§11「R18 不能做解析以外的事」說得太滿

R18 會在簽章電腦上拿 C 寫的原生程式解析 R-a 能控制的輸入：用 `unsquashfs` 拆**整個** rootfs，用 mtools 讀 FAT。今天 R11 只拆兩個路徑（`release_sign.py:543`），R18 讓攻擊面變大了。squashfs-tools 4.5 有過拆檔時跑出目標資料夾的漏洞（CVE-2021-41072，4.5.1 修掉）；擁有者的 WSL 是 4.6.1，沒有受影響。

另外，`file_at` 把產生器寫到 `c.tmp` 底下。如果直接用 `python image_sbom.py` 執行，`sys.path[0]` 就是那個資料夾，而同一層還有其他取出來的檔案。

修法：
1. 寫明 squashfs-tools ≥ 4.5.1、mtools 的最低版本，由 R18 檢查；
2. 用 `python -I` 執行；產生器放在自己獨立的空資料夾；
3. 把 §11 那句改成照實的殘餘風險。

### m4 — MINOR（implementation detail）R18 在 `CHECKS` 的位置與 rc 對應

1. **位置**：`CHECKS` 是 dict，照插入順序執行（`release_sign.py:684-688`）。R18 要放在 `r11_workflows` 之後、`r1_confirm` 之前：在 R2–R8 之後，又在擁有者打 `sign` 之前。它最慢，放在便宜的檢查後面。
2. **rc 對應**：產生器 rc 2 → `Nothing`；rc 1 → `Refuse("R18", 產生器的原因)`；rc 0 但內容不同 → `Refuse("R18", …)`。
3. **紀錄**：「紀錄多記 SBOM 雜湊」其實自動就有了，因為 `record()` 寫的是 `c.sha`（`:729-730`），涵蓋 `FILES` 裡的每一個檔。不需要新欄位。

### m5 — MINOR（design）威脅模型的位置與 STRIDE 缺列

- 殘餘風險 S-a 應該放在 `255-threat-model.md` §10 的**第 20 條**（#405 的 R-a 到 R-f 在那裡，見 `:1300`），不是 §10-7。
- §6f 缺兩列：
  - F-108e（見 M3）；
  - B9 的「tar 與 `manifest.sha256` 一起被換」：firstload 照樣通過，在 O2 之前沒有機器檢查擋得住。

### m6 — MINOR（design：生命週期）跨兩個 repo 的合併順序

§4 降版那一列寫「同一個 PR 序列合併」，但 R18（Batman）和產生 SBOM 的步驟（firmware）在不同的 repo，不可能在同一個 PR 序列裡。

請寫明順序：先合 Batman（`image_sbom.py` 與 R18）→ firmware 換 pin、加產生步驟 → 才能發版。在中間這段時間，新版 `release-sign` 會因為少一個檔回 rc 2，**這段時間不能發版**，要讓擁有者事先知道。另外，這也依賴 #405（#555、firmware#50）先合併。

### m7 — MINOR（implementation detail）T-CI2 要對哪一份 rootfs 跑

T-CI2 要對 `pick-rootfs.sh` 選出、拆開的那一份逐檔跑 `go version -m`，不能對 `build_dir/.../root-bcm27xx` 跑。後者是目標共用的 rootfs，少了設備的套件（`pick-rootfs.sh:6-9` 寫了這個坑）。

### m8 — MINOR（design：擁有權）python 基底映像的 digest 存了兩份

`images.lock` 和 `Dockerfile` 的 `FROM` 各存一份，是一個事實有兩個寫入者，會漂移。T-OTS1 要比對兩者相同；或者讓 `FROM` 的 digest 由 lock 產生。

### m9 — MINOR（design）Q4 第 2 條是套套邏輯

「元件數 ≠ 已安裝數 + 固定額外元件」：這兩個數都是產生器自己算的，這條永遠不會觸發。請改成和外部來源比，例如和 `status` 裡的 `Package:` 行數比（實測 581）。

### m10 — MINOR（design）階梯圖缺的情況

- L10 沒有畫「中途重開」（§10 的文字有寫）；B9 的惡意情況也只寫在結尾的註解裡，沒有成為一個 alt 分支。
- L8 我判斷是完整的。

---

## 2. STRIDE（每個邊界 / 資料流）

| 邊界 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B14 上游 F-108a（CI → 擁有者，SBOM） | R2–R5 擋 | 下載後被改：R6 擋。CI 只改 SBOM：R18 擋（前提是 M1 修好，有測試）。rootfs 與 SBOM 一起改：R-a | 雜湊自動進 `c.sha` 紀錄 | 公開與否：O1 | 跨環境不一致 → 不能發版（M2） | R18 在簽章電腦上解析 R-a 能控制的映像（m3） |
| 新：簽章電腦上的 R18 | — | 原生的 unsquashfs / mtools 解析器（m3） | 拒簽那一行 | 不印檔案內容 ✅ | 拆 300 MB 左右，可接受 | `-I`、版本下限（m3） |
| F-108b（擁有者 → 客戶） | 客戶靠來源證明，或自己重跑 | 鏈：S → SHA256SUMS → `root.squashfs` 雜湊 = SBOM 的 `metadata` 雜湊（建議寫進 R39 的說明） | — | 版本外露：O1 | — | — |
| F-108c（CVE 資料庫） | grype 驗資料庫（⚠️ 設計已列） | 只影響報告 | — | — | 紅燈不擋發版 ✅ | — |
| **F-108e（新增；fork PR 產物 → workflow_run）** | fork 冒充 | 惡意 JSON | — | 可能拿到 secret / token（M3） | — | 權限沒寫（M3） |
| F-108d / B9（OTS） | digest 釘住 | tar 與 manifest 一起被換：firstload 會通過（m5）；標籤錯 → 租戶起不來（M4） | 來源證明 | — | Docker Hub 限流 → 紅 | 不變 |

## 3. R-n 對照

| R-n | 本設計 | 判定 |
|---|---|---|
| R39（客戶怎麼驗他跑的是什麼） | 加了「用 `image_sbom.py` 重跑」這條路 | **加強**。要寫出 S → SHA256SUMS → SBOM `metadata` 雜湊這條鏈 |
| R79（開發用信任不進客戶建置） | T-S1：SBOM 不含 lab 公鑰 | 維持 |
| R77、R115、R82 | 節點不改 | 不受影響 |
| §10-20 R-a（被竄改的建置 run） | SBOM 與 rootfs 一起被換：仍是殘餘風險 | 不變；**新增**：R-a 現在也碰得到簽章電腦上的原生解析器（m3），屬於小幅擴大 |
| §10-20 R-d（簽章電腦本身） | R18 在簽章電腦上執行 pin 的程式碼（先例：R11 的 gate） | 小幅擴大，需要寫明 |
| §10 新增 S-a | 舊版 `release-sign` 不驗 SBOM | 放錯了一條：應在 §10-20，不是 §10-7（m5） |

## 4. 節點狀態圖

我逐一走過 F1、F3、F4、F5、F6、S-slot、S-ota、S-bench：SBOM 不進更新包，R7 的 `MEMBERS` 不變（`release_sign.py:61`），節點也不讀 SBOM。**同意「不適用」的判定。**

## 5. 負對照要求

| 發現 | 負對照 |
|---|---|
| M1 | 從 `CHECKS` 拿掉 r18 → RS-R18d 變成「簽了」 |
| M2 | 在容器裡設 `MTOOLSRC` 或非 UTF-8 的 locale → 修法之前兩份 SBOM 不同，修法之後相同 |
| M3 | fork PR 讀 secret 失敗、token 只有唯讀 |
| M4 | 拿掉標籤，或 manifest 帶路徑 → T-OTS2 紅 |
| m1 | 放一個不屬於任何套件的 ELF → rc 1 |
