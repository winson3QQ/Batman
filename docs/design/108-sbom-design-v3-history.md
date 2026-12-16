# #108 映像與容器的 SBOM：設計 v3（第三輪送審稿）

2026-12-14。需求：#108 的「簽章與 SBOM」那一列、#73 第 4 關（SBOM 與 CVE）。本單動的是建置、發版工具、燒卡工具與 CI；**節點上的程式一行都不改**。

相關檔案：
- 既有做法調查：[`108-prior-art.md`](108-prior-art.md)
- 狀態圖：[`108-sbom-states.svg`](108-sbom-states.svg)
- 階梯圖：[`108-ladders.mmd`](108-ladders.mmd)
- 審查紀錄：[`108-reviews/`](108-reviews/)（第一輪 A、B；第二輪 C、D，四份都是 APPROVE-WITH-CHANGES）
- 舊版：[`v1`](108-sbom-design-v1-history.md)、[`v2`](108-sbom-design-v2-history.md)

**停止規則**：R18 的拆檔、CVE 報告、OTS 的讀者測試、跨環境這四個機制，連續兩輪都有 design MAJOR。第三輪若同一個機制還有 design MAJOR，就停下來，回頭重做既有做法調查，把結構交回擁有者。所以 v3 的原則是**少自己做**：
- 簽章端的解析全部放進容器，CI 用同一個容器映像；
- CVE 報告改讀已經存起來的 SBOM；
- 燒卡改成「先複製、再驗證」。

擁有者的決定（都在 2026-12-14，記在 #108）：
- **D1 範圍**：套件層，加上 Go 模組、Go 標準函式庫、GPU 韌體。
- **D2**：SBOM 是第六個由來源證明涵蓋的檔，`release-sign` 要驗它；節點端不改。
- **D3**：CVE 只出報告、不擋。
- **D4**：產生器自己寫。
- **D5**：OTS 容器也納入。
- **O1**：SBOM 不公開，放 Batman-P。
- **O2**：燒卡前由機器驗容器的出處。
- **O3**：不做 SBOM 證明。
- **O4**：CVE 報告在 Batman-P 跑。
- **O5**：簽章電腦上的解析要**隔離執行**，用 WSL 的 Docker。
- **O6**：CVE 報告也要涵蓋現場正在跑的映像。
- **O7**：自建的 OTS 映像要釘死 PyPI 與 apt。

---

## 0. 第二輪之後

| 發現 | 處理 |
|---|---|
| C-M3、D-1：`-ef` 預設會用萬用字元比對，抽出連結（D 用真機確認過）；清理時 chmod 會跟著連結走 | §3.1：**所有解析都在隔離容器裡做**（§3.0）；`-no-wildcards`；先用 `-lln` 列表並檢查（含萬用字元與 ` -> ` 的名字都拒）；抽完用 `lstat` 走一遍，必須剛好等於清單；讀檔用 `O_NOFOLLOW`。容器裡不 chmod、不清理，tmpfs 隨容器一起消失 |
| R11 既有的部分拆（`release_sign.py:543`，`usr/share/batman` 也被當萬用字元）、R9 與 R17 的 `rootfs_cat` | 一起搬進同一個容器（§3.5） |
| C-M7、D-2：發版 job 裡跑了一個沒釘 digest 的 `ubuntu:24.04`，而那個 job 握有 `key-build`（`build-firmware.yml:178-199`） | §3.4：SBOM 在**獨立的 job** 裡產生：`permissions: {}`、不帶 secret、輸入以唯讀掛載、映像以 digest 釘住；attest 要等這個 job 完成 |
| C-M6、D-10：預檢 fixture 不可攜（工具版本不同、真映像是 xz） | §3.4：fixture 以 xz 壓縮，**以二進位檔 commit**；CI 與簽章端都在同一個容器映像裡跑 |
| C-m7：v2 的「跨環境比對」其實兩邊幾乎同一個環境 | 照實改寫：環境就是同一個容器映像，靠 digest 保證一致，不再宣稱比對了兩種環境（§3.4、§7） |
| C-M1、D-5：CVE 報告讀的是 5 天就過期的 CI 產物；現場的 wsl 映像不在範圍 | §3.6：報告改讀 Batman-P 裡存的 SBOM：`releases/`（由 `record()` 寫）、`field/`（O6 的只記錄模式）、`ots/`。不需要跨 repo 的 token |
| D-7：S-a 的關閉要靠擁有者手動 | `record()` 在 R18 通過後自己把 SBOM 寫進 Batman-P（§3.5） |
| C-M2：沒有對照持續監看 CVE 的平台 | §1a 加上 Dependency-Track、Dependabot、OSV-Scanner |
| C-M4、D-3：燒卡驗證有時間差；p6 上的其他檔沒驗 | §3.8：CI 產出**一整個 p6 tenant 樹的 tar**（含設定檔），整包做來源證明。root 先把它複製到 root 擁有、使用者唯讀的暫存資料夾，驗那一份，再解開寫進 p6 |
| D-4：旁路條件「不是 rel」，等於現場每張卡都能走 | §3.8：只在戳記有 `BATMAN_BENCH_TRUST=T` 時才允許旁路；用嚴格的讀法，讀不到就拒絕 |
| C-m3、D-9：可以退回較舊的那一組 | §3.8：燒卡用 Batman-P 的 `ots/current` 指定的那一組；要用舊的必須明確加參數，並印出警告 |
| D-6：`batman/ots` 從 PyPI 與 apt 拉浮動的版本 | O7：`pip --require-hashes` 加上 apt 的 snapshot（§3.7） |
| C-M5：tar 的讀者是節點上的 dockerd 27.3.1，不是 runner 上的 docker | §13 的 T-OTS6：**bench 實機的 T2 測試**（要擁有者到場燒卡）；CI 的 `docker load` 仍保留，作為早期擋住問題的一道 |
| C-m1：unsquashfs 失敗一律 rc 1 | §3.1：環境的錯誤（磁碟滿、容器起不來）→ rc 2；內容可疑 → rc 1。生命週期表加「磁碟滿」 |
| C-m2：`profile.yaml` 的 `ref` 與 `digest` 可能不一致 | §3.7：CI 讀 digest 那個映像的 config，裡面的版本（環境變數或 label）要和標籤一致 |
| C-m4：`go version` 與產生器的集合定義不同 | §3.4：兩邊都定義為「有 buildinfo 的一般檔」；`go version` 不列的（例如沒有執行權限的檔）由產生器另外列出 |
| C-m5：允許清單太寬 | 收窄到 `usr/lib/opkg/status`、`info/<套件>.{control,list,conffiles,preinst,postinst,prerm,postrm}`、`lists/*` |
| C-m6：`-lln` 的解析規則 | 欄位寬度固定的解析；名字含 ` -> `、控制字元、萬用字元 → rc 1；項目數上限 20000 |
| D-8：mtools 的名字也支援萬用字元 | `mcopy -n -i boot.img ::<名字> -` 輸出到 stdout；名字必須符合 `^[A-Za-z0-9._/-]+$`，否則 rc 1 |
| D-11：`SUDO_USER` 是空的 | 拒絕，不退回去用 root 的 `gh` |
| D-12：負對照多半寫「—」 | §13 每一列都寫明「拿掉哪一道檢查 → 測試要變紅」 |
| D-13：§4 少了「今天」那一欄，也少了幾個依賴 | §4 補上 |

---

## 1. Prior art 與採用的結構

見 [`108-prior-art.md`](108-prior-art.md)。**調查中沒有遇到專利文件**；沒有做專利檢索，是否可自由實施由擁有者（與法務）判斷。

採用的結構：
- 格式是 CycloneDX 1.6；欄位照 CISA 2026 的最低要素；可重現的做法照 Yocto 與 OpenWrt main（prior-art A、B）。
- 識別碼：Go 照 syft 的規則，OpenWrt 用 CPE 加上 `pkg:generic`（prior-art C、F）。
- 掃描用 grype；容器的 SBOM 用 syft。
- **隔離執行照容器的通用做法**：不給網路、根目錄唯讀、只有 tmpfs 可寫、拿掉所有 capabilities、`no-new-privileges`、非 root 使用者、映像以 digest 釘住。參考 Docker 文件 https://docs.docker.com/engine/security/ ，以及 `docker run` 的參考 https://docs.docker.com/reference/cli/docker/container/run/ 。
- **相依套件以雜湊釘住**：照 pip 的 hash-checking mode（https://pip.pypa.io/en/stable/topics/secure-installs/）與 Debian 的 snapshot 服務（https://snapshot.debian.org/）。

## 1a. 現成平台對照

**產生 SBOM（映像）**

| 平台 | 我們需要而它沒有的 | 來源 |
|---|---|---|
| OpenWrt 24.10 內建 | 讀的是建置清單，不是被簽的 rootfs（Q1）；找不到的套件默默跳過（`package-metadata.pl:693-695`，Q4）；沒有 Go 與依賴（Q5）；簽章電腦上跑不了（Q2） | https://github.com/openwrt/openwrt/blob/openwrt-24.10/scripts/package-metadata.pl |
| OpenWrt main | 除了「可重現」以外，上一列的問題都還在 | https://github.com/openwrt/openwrt/commits/main/scripts/package-metadata.pl |
| syft | 沒有 opkg 的 cataloger（41 個 cataloger 裡沒有，審查 A 查證），所以 581 個套件都看不到（Q5） | https://github.com/anchore/syft |
| cyclonedx-gomod | 只看 Go | https://github.com/CycloneDX/cyclonedx-gomod |

**持續監看 CVE**（第二輪 C-M2；2026-12-14 查官方文件）

| 平台 | 我們需要而它沒有的 | 來源 |
|---|---|---|
| OWASP Dependency-Track | 要自架伺服器與資料庫；擁有者已把自架的基礎設施延到新硬體之後再一起 review。CPE 是否用於漏洞比對，文件只講到政策比對 ⚠️。v4 在 2026-12 結束支援 | https://docs.dependencytrack.org/ |
| GitHub dependency submission 加 Dependabot | 不收 CycloneDX，要轉成它自己的快照格式；沒提 CPE；公開 repo 的依賴圖是否公開，文件沒寫 ⚠️，可能和 O1 衝突 | https://docs.github.com/en/code-security/supply-chain-security/understanding-your-software-supply-chain/using-the-dependency-submission-api |
| OSV-Scanner | 能不能讀 CycloneDX SBOM、能不能比對 CPE，文件都沒寫清楚 ⚠️ | https://google.github.io/osv-scanner/ |
| **grype（採用）** | 收 CycloneDX；以命令列工具在私有 repo 裡跑。SBOM 裡只有 CPE 的元件會不會被比對 ⚠️ → T-CVE1 驗 | https://github.com/anchore/grype |

**結論**：
- 映像的產生器**自己寫**，照 Yocto 與 OpenWrt main 的模型。理由是 Q1、Q2、Q4、Q5 四個需求，沒有一個現成工具全部滿足。
- 容器的 SBOM 採用 syft。
- CVE 監看採用 grype。
- Dependency-Track 留到基礎設施 review 時再評估。

**擁有者決定 2026-12-14：產生器自己寫**；同日決定：在 Batman-P 用 grype（O4）。

## 2. 今天是怎樣

以 v2 的 §2 為準，加上第二輪查到的事實：
- `build-firmware.yml:178-199` 在建置 job 裡裝入 usign 私鑰 `key-build`。
- R11 的 key gate 用 `unsquashfs … etc/batman-build usr/share/batman` 部分拆（`release_sign.py:543`）；R9 與 R17 用 `rootfs_cat`，也就是 `unsquashfs -cat`（`:259`）。這三處都在簽章電腦上直接執行，**沒有隔離，而且萬用字元是預設打開的**。
- rootfs 裡已經有含萬用字元的檔名：`usr/bin/[`、`usr/bin/[[`（今天兩個都是連結）。一般檔共 4554 個、455,070,370 bytes（審查 D）。
- 真映像的 squashfs 用 xz 壓縮（superblock 的 compression id = 4，審查 C）。
- 節點上的 dockerd 是 27.3.1（rootfs 的 `dockerd.control`，`27.3.1-r3`）。
- 現場與 CI 產物的戳記都是 `BATMAN_CHANNEL=wsl`；bench 版另有 `BATMAN_BENCH_TRUST=T`（`check-release-key-gate.sh:31,44`）。
- 擁有者的 WSL 有 Docker 29.8.1（docker-ce，seccomp builtin），帳號在 `docker` 群組；Windows 上另有 Docker Desktop，本設計不用它。
- `unshare -rn` 在 WSL 可以執行，但擋不住寫入家目錄（2026-12-14 實測：寫入成功，測試檔已刪）。

## 3. 設計

### 3.0 隔離執行環境：`batman-sbom-env`

- **定義**：`scripts/sbom-env/Dockerfile`。
  - `FROM ubuntu:24.04@sha256:<digest>`；
  - apt 用 `snapshot.ubuntu.com` 的固定時間點，只裝 `squashfs-tools`（≥ 4.6）、`mtools`、`python3`；
  - 使用者 `65534`。
- **建置**：Batman 的 `.github/workflows/sbom-env.yml`。
  - 只在 main 上手動觸發（照 `release-build.yml` 的 ref-check）；
  - 推到 `ghcr.io/winson3qq/batman-sbom-env`（公開；映像裡沒有秘密）。
  - 推好之後，以 PR 把 digest 寫進 `scripts/sbom-env.digest`。**這個檔是唯一的寫入點。**
- **執行**：Batman 的 `scripts/lib/sbom_run.py` 只做一件事，就是用固定的參數跑容器：
  ```
  docker run --rm --network none --read-only --tmpfs /work:rw,nosuid,nodev,size=2g
    --cap-drop ALL --security-opt no-new-privileges --user 65534:65534
    --pids-limit 256 --memory 3g -e LC_ALL=C -e TZ=UTC
    -v <root.squashfs>:/in/root.squashfs:ro -v <boot.img>:/in/boot.img:ro -v <產生器所在資料夾>:/g:ro
    ghcr.io/winson3qq/batman-sbom-env@sha256:<digest> python3 -I /g/image_sbom.py …
  ```
  - 只取 stdout 與 rc；逾時 15 分鐘，逾時就 `docker kill`，rc 2。
  - 映像不在本機，或 digest 對不上 → rc 2「先執行 `release-sign.sh --prepare`」。`--prepare` 用 digest 拉映像，這是簽章前唯一需要的一次網路下載，以 digest 驗證完整性。
- **誰用它**：
  - firmware CI 的 `sbom` job（§3.4）；
  - 簽章端的預檢、R18、R11 的 key gate、R9 與 R17 讀檔（§3.5）；
  - O6 的只記錄模式。

  **簽章電腦上不再直接執行任何 unsquashfs 或 mtools。**
- **剩下的風險（殘餘 S-b，縮小後）**：要攻破簽章電腦，得**同時**有一個被竄改的建置，以及一個能逃出容器的漏洞（核心、runc 或 Docker 的漏洞）。另外，`docker` 群組本來就等同 root：這是擁有者的 WSL 既有的狀況，不是本單造成的。由 #514（專用簽章機器）緩解。

### 3.1 產生器：`scripts/lib/image_sbom.py`（Batman，只在容器裡執行）

**命令列與回傳碼**
- 參數：`--rootfs /in/root.squashfs --bootimg /in/boot.img --batman-commit <40 hex> [--selftest] [--go-list]`。
- rc 0：SBOM 寫到 stdout。
- rc 1：**內容可疑或不完整**（§3.3），stderr 每條原因一行，用 `repr` 印。
- rc 2：**環境的錯誤**，包括：輸入讀不到、工具版本不合（`unsquashfs -version` < 4.6）、tmpfs 滿了（ENOSPC）、記憶體不足。

**拆 rootfs**
1. `unsquashfs -lln /in/root.squashfs`，用固定欄位寬度解析。以下任一種情況 → rc 1：
   - 路徑含 `..`、是絕對路徑、或重複出現；
   - 名字含控制字元、萬用字元（`*?[]\`），或 ` -> `；
   - 項目超過 20000 個；
   - 一般檔加總超過 900 MB。

   今天含萬用字元的 `usr/bin/[`、`[[` 是連結，連結不需要抽出，只檢查它的名字；但是連結的名字含萬用字元 → **只記錄、不抽**，不觸發 rc 1。實作時以 T-G3 定案。
2. 一般檔的清單 → `unsquashfs -no-wildcards -no-xattrs -d /work/r -ef <清單> /in/root.squashfs`。
3. 用 `os.walk` 加 `lstat` 走 `/work/r`：每一項都必須是一般檔或目錄，一般檔的集合要**剛好等於**清單，大小也要相同。不符 → rc 1。
4. 讀檔一律用 `os.open(…, O_RDONLY | O_NOFOLLOW)`。

**讀 boot.img**
- 用 `mdir -b -/ -i /in/boot.img ::` 列檔，名字必須符合 `^[A-Za-z0-9._/-]+$`，否則 rc 1。
- 用 `mcopy -n -i /in/boot.img ::<名字> -` 讀到 stdout。
- 容器裡的 `/etc/mtools.conf` 由映像決定，不受簽章電腦影響。

**輸出**：照 v2 §3.2，下面幾點加上或改過：
- 輸入一律是 bytes，輸出只用 ASCII；JSON 排序；序號由內容推導。
- 每個元件都帶雜湊。
- `compositions` 標為 incomplete，並說明原因。
- `tools` 帶 40 hex 的 Batman commit，以及容器映像的 digest。

### 3.2 輸出的內容

和 v2 §3.2 相同：
- `metadata`、套件、`kernel`、GPU 韌體（三份 `start4*.elf`、三份 `fixup4*.dat`）、boot.img 的分類、Go 程式、Go 模組、Go 標準函式庫、`docker` 的 unknown、`dependencies`、`compositions`、可重現的做法；
- CISA 的「SBOM Author Signature」只部分滿足。

只多一項：`metadata.tools` 加上 `batman-sbom-env` 的 digest。

### 3.3 完整性：rc 1 的條件

1. `status` 裡已安裝的套件沒有 control 檔，或版本不同。
2. 元件裡的套件數 ≠ `status` 的已安裝數，或已安裝數是 0。
3. `Depends` 解不開。
4. 有一般檔不在任何套件的 `.list` 裡，也不在允許清單上。允許清單只有：
   - `etc/batman-build`、`etc/batman-patch-witness`；
   - `usr/lib/opkg/status`；
   - `usr/lib/opkg/info/<已安裝套件>.{control,list,conffiles,preinst,postinst,prerm,postrm}`；
   - `usr/lib/opkg/lists/*`。
5. 沒有任何 Go 程式；有 Go 程式解析失敗；有 Go 程式不屬於任何套件。
6. kernel 版本不一致；三份 GPU 韌體不一致或讀不到；boot.img 有檔分不了類。
7. 戳記缺了該有的鍵。
8. §3.1 拆檔的任一項檢查不過。

### 3.4 firmware CI

**build job**（既有，握有 `key-build`）只多做兩件事：
- 用建置樹的 Go，對 `pick-rootfs.sh` 選出、已拆成 `witness-root` 的那份 rootfs，執行 `go version -m <dir>`，輸出 `go-version-m.txt`；
- 把它和 `root.squashfs`、`boot.img` 一起放進產物。

**build job 裡不執行任何容器。**

**新的 `sbom` job**（`needs: build`）：
- 權限：`permissions: {}`；不帶任何 secret；只下載 build job 的產物。
- 產生器的取得方式：讀 `feeds.conf.default` 的 Batman pin（40 hex），從 Batman 的公開 repo 用 commit 取 `scripts/lib/image_sbom.py`、`scripts/sbom-env.digest` 與 fixture（以 commit 取得，不是浮動的網址）。
- 依序做：
  1. 用 `sbom_run.py` 跑兩次（第二次 `TZ` 不同、tmpfs 是新的），兩份逐位元組比對。
  2. 產生器 `--go-list` 列出的集合（有 buildinfo 的一般檔）必須等於 `go-version-m.txt` 裡的集合，每個程式的 `-m` 內容要逐行相同。`go version` 沒有列出的（沒有執行權限的檔），產生器會另外標示；兩邊的差集只能是這一類。
  3. 跑 `--selftest`：對 commit 進 repo 的 xz fixture 產生的結果，要等於附上的期望檔。
  4. 上傳 `sbom.cdx.json`。
- 任一步不符 → 紅。

`release-build.yml` 的 attest job 改成 `needs: [build, sbom]`，清單是六個檔。

**R11 的 lint 加三條**：
- `sbom` job 必須有 `permissions: {}`；
- 不得引用 secrets；
- 容器映像必須以 digest 指定。

**照實說明**：CI 與簽章端都在**同一個 digest 的容器映像**裡跑，所以「跨環境」的一致是由 digest 保證，不是靠比對兩種環境得到的。

### 3.5 發版：第六個檔、R18、預檢、紀錄

- `release-build.yml`：六個檔。
- `release_sign.py`：
  - `FILES` 加上 `sbom.cdx.json`。
  - **`--prepare`**：用 digest 拉 `batman-sbom-env`。
  - **預檢 `--selftest`**：在容器裡對 fixture 產生，結果要等於期望檔；不同 → rc 2，並印出第一個不同的 bom-ref。
  - **R9、R11（key gate）、R17 的讀檔，全部改走容器**：用產生器的 `--cat <路徑>`，走一樣的 `-lln` 檢查加 `-no-wildcards`；key gate 需要的兩個路徑，抽到容器的 tmpfs，再在容器裡跑 gate。gate 是從那個 commit 取出、以唯讀掛載的腳本。
  - **R18**：放在 `r11_workflows` 之後、`r1_confirm` 之前。
    - 產生器取自 R8 驗過的 pin；
    - 用 R6 驗過的兩個檔；
    - rc 2 → `Nothing`；rc 1 → `Refuse("R18", …)`；結果不同 → `Refuse("R18", 第一個不同的 bom-ref)`。
  - **`record()`** 在簽章成功後，把 SBOM 複製進 Batman-P 的 `releases/<version>/sbom.cdx.json`，和既有的紀錄同一個 commit。**S-a 由程式關掉**：舊版的 `release-sign` 沒有這一步，所以不會存下沒驗過的 SBOM。
  - **只記錄模式 `--record-field`（O6）**：給現場正在跑、沒有經過 `rel` 簽章的映像用。
    - 輸入是擁有者手上那份部署過的更新包；
    - 只做 R7 與「在容器裡產生 SBOM」，**不簽章、不碰 YubiKey**；
    - 存進 Batman-P 的 `field/<BATMAN_VERSION>/`，附一行 `provenance: none (from the payload the owner supplied)`。

    這類映像（wsl 或 bench）沒有來源證明，報告裡標為「未證明」。
- **R11 的 lint**：`release-build.yml` 必須有六個 subject，而且 `needs` 要包含 `sbom`。

### 3.6 CVE 報告（O4：Batman-P）

- Batman-P 的 `.github/workflows/cve-report.yml`：
  - 觸發：每天排程一次，加上手動觸發；
  - 權限：`permissions: {contents: read}`；
  - **只讀自己這個 repo**：`releases/*/sbom.cdx.json`、`field/*/sbom.cdx.json`、`ots/*/*.cdx.json`。不讀任何外部的產物，**不需要 token**。
- grype：
  - 釘版本，下載後先驗 SHA-256 才執行；
  - 用 `-c .github/cve-report-grype.yaml` 指定設定（不設 fail-on）；
  - 每天更新漏洞資料庫。
- **輸出**：每個版本一份報告（保留 90 天）；job summary 只寫數字：元件數、有 CPE 或 purl 的數、**掃不到的數**、依嚴重度分的漏洞數；`field/` 的標為「未證明」。
- **什麼時候紅**：grype 失敗；資料庫下不到；一份 SBOM 讀到 0 個元件；某一份裡有識別碼的元件全部對不到；repo 裡一份 SBOM 都沒有（「沒東西可掃 = 失敗」）。**漏洞數多少，都不會讓它紅。**
- 第一次執行之前，擁有者至少要用 `--record-field` 記一份現場映像，否則報告會因為「一份都沒有」而紅，這是故意的。

### 3.7 OTS 容器（`ots-images.yml`，Batman）

**釘選（每個值只有一個寫入者）**
- `profile.yaml` 的 `digest:`：給 postgis、rabbitmq。CI 讀那個 digest 的映像 config，裡面的版本（`PG_MAJOR` 與 `POSTGIS_VERSION`、`RABBITMQ_VERSION`）要和 `ref` 的標籤一致，否則紅。
- `Dockerfile`：
  - `FROM python:3.13@sha256:…`；
  - apt 用 `snapshot.debian.org` 的固定時間點；
  - `pip install --require-hashes -r deploy/ots/requirements.lock`。這份鎖定檔由 `pip-compile --generate-hashes` 從 OTS 的那個 commit 產生，經 PR 更新。
  - OTS 本身用 `pip install --no-deps git+…@<SHA>` 安裝。

**build job**（`ubuntu-24.04-arm` ⚠️，或 qemu；不給 `id-token`）
1. 用 digest 拉映像、`docker tag` 回 `ref`、`docker save`。
2. 把 `deploy/ots/` 裡要放進 p6 的檔（設定、guardian init，清單照 `build-ab-image.sh` 呼叫者今天放進去的）和三個 tar、`manifest.sha256`（裸檔名）一起打包成 **`p6-ots.tar`**：它就是 p6 上 `apps/ots/` 那整棵樹。
3. syft 產生三份 SBOM（序號改寫）。
4. 讀者測試：在 runner 上 `docker load` 每個 tar、`inspect` 每個 IMAGE；用 firstload 那行 awk 對 manifest 跑一次；T-S1 檢查秘密。

**attest job**：只在 main 上的 `workflow_dispatch` 才跑；對象是 `p6-ots.tar` 與三份 SBOM。

**記錄**：擁有者用 `scripts/ots-record.sh <run>`：
- 驗證來源證明（main、`ots-images.yml`、`workflow_dispatch`）；
- 把 `p6-ots.tar` 的 SHA-256 與三份 SBOM 存進 Batman-P 的 `ots/<run>/`；
- 更新 `ots/current`，指向這個 run。

`p6-ots.tar` 本身很大，不放進 Batman-P。燒卡時從 CI 產物或擁有者自己留的那份來，以雜湊比對。

### 3.8 燒卡（O2）

`build-ab-image.sh` 新增 `--p6-ots <p6-ots.tar>`，取代讓人準備 `P6_PAYLOAD` 的 `apps/ots`。流程：
1. `SUDO_USER` 是空的 → 拒絕。
2. root 用 `mkdtemp` 建一個暫存資料夾（擁有者 root，權限 0755），把 tar 複製進去（`cp --no-dereference`；來源是連結或特殊檔 → 拒絕），權限改成 0444。
3. 以 `sudo -u "$SUDO_USER"`，對**這一份副本**執行：
   ```
   gh attestation verify <副本> --repo winson3QQ/Batman \
     --signer-workflow winson3QQ/Batman/.github/workflows/ots-images.yml \
     --source-ref refs/heads/main --deny-self-hosted-runners
   ```
   並且從 `gh … --format json` 確認觸發事件是 `workflow_dispatch`。
4. 副本的 SHA-256 必須等於 Batman-P `ots/current` 指定的那一個。要用舊的一組，必須加 `--allow-older-ots <run>`，並印出警告。
5. root 解開副本。成員只能在 `apps/ots/` 底下；不接受絕對路徑、`..`、連結、特殊檔；不保留擁有者。解到 p6 之後，再對 `manifest.sha256` 逐檔驗一次。
6. 任何一步不過 → 不寫 p6，rc 1。
7. 驗證時連不上 Sigstore 或 GitHub → 拒絕。**不會自動改走旁路。**

**旁路 `--p6-unverified <資料夾>`**：
- 只在 rootfs 戳記有 `BATMAN_BENCH_TRUST=T` 時才允許。戳記用 `unsquashfs -cat` 在容器裡讀，用嚴格的 `KEY=value` 解析；讀不到 → 拒絕。
- 會在 p6 寫入 `apps/ots/images/UNVERIFIED`，並印出警告。
- 今天現場的卡都是 `wsl`，沒有 `BENCH_TRUST`，所以**走不了旁路**。

**離線燒卡**：用 `gh attestation download` 加 `--bundle` ⚠️。做不到的話，就寫明「燒卡時要連網」。

### 3.9 不做的

- 節點端的任何改動。
- CVE 擋關、VEX。
- App 的 SBOM。
- 核心逐驅動、C 套件內嵌的函式庫。
- BSI TR-03183-2。
- Dependency-Track（基礎設施 review 再評估）。

## 4. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 首次（install / first run）：簽章電腦第一次用 | 直接執行 unsquashfs | `--prepare` 拉映像 → `--selftest` 過 → 才能簽 | RS-SELF1、2；RS-PREP1 |
| 首次：第一次 `rel` | 五個檔 | 六個檔；R18 相同；`record()` 存 SBOM | T-CI1、RS-R18a、RS-REC1 |
| 首次：Batman-P 報告第一次跑 | 沒有 | 一份 SBOM 都沒有 → 紅（故意的）；擁有者先 `--record-field` | T-CVE4 |
| 啟動（start）：每次 PR 建置 | 沒有 SBOM | `sbom` job：兩次比對、Go 集合、預檢 | T-CI1–3 |
| 停止 / clean stop | — | 不適用：都是一次性的步驟；容器用 `--rm` | — |
| 重跑（restart）：同一個 commit 再建 | — | rootfs 不可重現（#73 之前），每次 run 各自成立 | RS-R18c |
| 升級（upgrade）、OTA | — | 不適用：SBOM 不進更新包 | RS 既有 |
| 升級：`batman-sbom-env` 換新的 digest | — | 經 PR 改 `sbom-env.digest`，CI 與簽章端同時換；簽章端重跑 `--prepare` | RS-PREP2 |
| 降版（downgrade）：舊版 `release-sign` 收到六個檔 | — | 不存 SBOM（舊版沒有那一步）→ S-a 關掉 | RS-R18e |
| 降版：新版 `release-sign` 收到五個檔 | — | rc 2 | RS-R18b |
| 降版：燒卡用舊的 OTS 那一組 | 可以 | 要明確加參數，並印出警告 | T-O2d |
| 合併順序 | — | ① #405；② Batman（產生器、`sbom-env`、R18、預檢、fixture、`ots-images`、`ots-record`、文件）；③ `sbom-env.yml` 在 main 上跑一次 → PR 寫入 digest；④ Batman-P 的 `cve-report`；⑤ firmware（`sbom` job、六個檔、pin）。②→⑤ 之間不能發 `rel`。目前沒有排定的發版 | 文件 |
| 當機（crash） | — | rc 1 或 2，stdout 是空的；容器 `--rm` | T-G7 |
| 斷電（power）：簽章電腦 | — | 容器沒了；R18 沒寫任何東西；`record()` 是既有的（#405 §9） | 既有 |
| 簽章電腦磁碟滿 | — | tmpfs 有上限；Docker 本身失敗 → rc 2（環境），不是拒簽 | T-G8 |
| 依賴（dependency）：Docker 不在或沒在跑 | — | rc 2「Docker 不可用」 | RS-PREP3 |
| 依賴：ghcr 拉不到（`--prepare`） | — | rc 2；映像已經在本機的話不受影響 | RS-PREP1 |
| 依賴：Sigstore 或 GitHub 不回應（R2、燒卡） | R2 既有 | 燒卡拒絕，不會自動改走旁路 | T-O2e |
| 依賴：Docker Hub 不給 `ubuntu:24.04`、python、postgis、rabbitmq | — | `sbom-env` 或 `ots-images` 紅；已經推上 ghcr 的那份不受影響 | T-OTS3 |
| 依賴：snapshot.ubuntu.com、snapshot.debian.org、PyPI 不回應 | — | 該次建置紅 | — |
| 依賴：產物過期 | 既有 | Batman-P 報告不再依賴產物 | — |
| 平台（platform）：GitHub runner、擁有者的 WSL（Docker 29.8.1）、#514 專用機（要有 Docker） | — | 同一個 digest 的映像 | T-CI1、RS-SELF1 |

## 5. 假設與證據

| # | 依賴的行為 | 證據 |
|---|---|---|
| A1–A4 | opkg 的資料、buildinfo、mtools | v2 §5；實測 |
| A5 | `unsquashfs -no-wildcards`、`-lln`、`-ef` | 審查 D 實測（4.6.1）：萬用字元確實會把目錄與連結帶出來，加上 `-no-wildcards` 就沒有 |
| A6 | 非 root 整棵拆會 rc 2 | 實測 `rc=2` |
| A7 | `unshare -rn` 擋不住寫入家目錄 | 實測 |
| A8 | `docker run --network none --read-only --tmpfs --cap-drop ALL --user` 的效果 | Docker 文件；⚠️ T-ISO1–3 在 WSL 實測 |
| A9 | ghcr 的公開映像不需要登入就能拉 | ⚠️ 實作時確認 |
| A10 | snapshot.ubuntu.com、snapshot.debian.org 可以用固定時間點 | 官方服務；⚠️ 實作時確認 |
| A11 | 節點上的 dockerd 27.3.1 能載入 CI 存出來的 tar | ⚠️ T-OTS6（bench 實機） |
| A12 | `profile.yaml` 的其他讀者能接受 `digest:` 這個欄位 | `profile-to-manifest.py:44`；⚠️ T-OTS4 |
| A13 | `gh attestation verify --format json` 帶有觸發事件 | #405 §2.7 的實測欄位清單（`buildTrigger`） |

## 6. 擁有權

| 資源 | 唯一的寫入者 | 唯讀的使用者 |
|---|---|---|
| `image_sbom.py`、`sbom_run.py`、fixture 與期望檔 | Batman PR | CI、簽章端 |
| `scripts/sbom-env.digest`、`scripts/sbom-env/Dockerfile` | Batman PR | CI、簽章端 |
| ghcr 的 `batman-sbom-env` | `sbom-env.yml`（main dispatch） | 所有人（公開） |
| 映像的 `sbom.cdx.json` | firmware 的 `sbom` job | attest、擁有者 |
| Batman-P `releases/`、`field/` | `release_sign.py`（`record()`、`--record-field`） | `cve-report` |
| Batman-P `ots/`、`ots/current` | `ots-record.sh` | 燒卡、`cve-report` |
| `profile.yaml` 的 `ref` 與 `digest`；`Dockerfile` 的 digest；`requirements.lock` | Batman PR | `ots-images` |
| `p6-ots.tar`、容器 SBOM | `ots-images` 的 build job | attest、`ots-record`、燒卡 |
| CVE 報告 | `cve-report.yml` | 擁有者 |
| p6 的 `UNVERIFIED` | `build-ab-image.sh` 的旁路 | 人 |

本單不碰 #255 session 的檔。

## 6a. 契約

| 介面 | 寫 / 讀 | 格式 | 缺、舊、壞的時候 | 誰寫得到 | 讀者與測試 |
|---|---|---|---|---|---|
| C1 映像 SBOM | 產生器 / R18、`record()`、grype | CycloneDX 1.6 | rc 2 / 拒簽 / 報告紅 | CI（R-a） | RS-R18、T-CVE1 |
| C2 產生器的 CLI 與 rc | — / `sbom_run.py` | §3.1 | rc 1 是內容的問題，rc 2 是環境的問題 | Batman PR | T-G3、T-G4、T-G8 |
| C3–C6 | 同 v2 | | | | |
| C7 `sbom_run.py` 的容器參數 | Batman PR / Docker | §3.0 | 映像不在 → rc 2 | Batman PR | T-ISO1–3 |
| C8 `p6-ots.tar` | `ots-images` / 燒卡 → p6 → firstload、`payload-run` | `apps/ots/` 那棵樹；tar 帶 `RepoTags`；manifest 是裸檔名 | 驗不過 → 不燒 | main dispatch | T-OTS2、**T-OTS6（節點）** |
| C9 `ots/current` | `ots-record` / 燒卡 | 一行，內容是 run id 與 SHA-256 | 缺 → 燒卡拒絕 | 擁有者 | T-O2d |
| C10 容器 SBOM | syft 加上改寫 / grype | CycloneDX | — | main dispatch | T-CVE1 |
| C11 `field/` | `--record-field` / grype | SBOM 加上「未證明」 | — | 擁有者 | T-CVE5 |
| C12 旁路 | 人 / `build-ab-image.sh` | 只在戳記有 `BENCH_TRUST=T` 時 | 戳記讀不到 → 拒絕 | 本機 | T-O2b |

既有介面的改變：
- `FILES`；
- `release-build.yml` 的 `needs` 與 subject；
- R9、R11、R17 的讀檔方式；
- `profile.yaml` 多了 `digest`；
- `build-ab-image.sh` 的 `apps/ots` 改成從 `--p6-ots` 來。

## 6b. 指令 × 欄位

| 寫入者 | 欄位 | 秘密？ | 來自網路？ | 可退回？ |
|---|---|---|---|---|
| 產生器 | SBOM | 否 | 否 | 重跑 |
| `release_sign.py` | 紀錄、`releases/`、`field/` | 否 | 否（只有 `--prepare` 會下載） | 只附加 |
| `ots-record.sh` | `ots/`、`ots/current` | 否 | 驗證時連 GitHub | git |
| `ots-images.yml` | `p6-ots.tar`、SBOM | 否 | 是 | 重建 |
| `sbom-env.yml` | ghcr 映像 | 否 | 是 | 舊的 digest 仍在 |
| `cve-report.yml` | 報告 | 漏洞清單（私有） | 是（資料庫） | 每天重寫 |
| `build-ab-image.sh` | p6 | 否 | 驗證時連 GitHub | 重燒 |

## 6c. 功能 × 功能

| A | B | 交互 |
|---|---|---|
| R18 | R6、R8 | R18 要排在它們之後 |
| R9、R11、R17、R18、預檢 | 容器 | 全部共用同一個 digest；`--prepare` 只做一次 |
| `sbom` job | build job 的 `key-build` | 兩個 job 分開，`sbom` job 拿不到金鑰 |
| `record()` | `--record-field` | 兩者寫的資料夾不同（`releases/`、`field/`） |
| O2 | `ots/current` | 燒卡只認 `current` 指定的那一組 |
| O2 旁路 | `rel`、`wsl`、`ci` 的卡 | 這些卡都沒有 `BENCH_TRUST`，所以不能走旁路 |
| firstload | `p6-ots.tar` 的 manifest | manifest 完整，firstload 就不會走 UNVERIFIED |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`（v4.10）。本單**不新增節點狀態、不新增轉換、不改節點程式**。

| 節點狀態 / 轉換 | 本單做什麼 | 擁有者看到什麼 |
|---|---|---|
| 未上電 → 開機中（初始） | 不適用 | 不變 |
| **T2（M1 → F1，第一次開機）**：firstload 載入 p6 | p6 的 `apps/ots` 是驗過的整棵樹，tar 帶標籤，manifest 完整 → 三個 tar 都載入，沒有 UNVERIFIED（T-OTS6 在節點實測） | OTS 起來 |
| F1、F3、F4 | 不適用 | 不變 |
| F5 | 不適用 | 不變 |
| **T8、F6**（恢復出廠，保留預載的映像） | 不改；保留的就是 T2 載入的那些 | 不變 |
| **S-p6**（p6 壞了） | 不改 | 不變 |
| 試用槽（S-slot）、S-ota | 不適用 | 不變 |
| S-bench | bench 卡可以走旁路，p6 上有 `UNVERIFIED` | 燒卡時看到警告 |

## 6e. DFD 與信任邊界

沿用 `255-threat-model.md` 的編號。
- **B14 上游（F14 的節點那一側不變）**：
  - F-108a：CI 的 `sbom` job → 擁有者，多一個檔；
  - F-108a′：簽章電腦上，**容器裡**的解析。新的邊界 **B-iso**：容器 ↔ 簽章電腦。
- **F-108b**：`release_sign.py` → Batman-P 的 `releases/`、`field/`。
- **F-108c**：Batman-P 自己的 SBOM → grype（加上 grype 的資料庫伺服器）。只在私有 repo 裡；**不再讀公開 repo 的產物**。
- **F-108d**：Docker Hub、PyPI（雜湊釘住）、snapshot → `ots-images`（build，然後 attest）→ `ots-record` → Batman-P `ots/` → 燒卡（B9）→ p6 → 節點 T2。
- **F-108f**：`sbom-env.yml` → ghcr → CI 的 `sbom` job 與簽章電腦（以 digest 拉）。
- **B9**：燒卡時先複製到 root 擁有的地方，再驗證、再解開；旁路只開給有 `BENCH_TRUST` 的卡。
- 沒有新的節點入口，也沒有 `workflow_run`。

## 6f. STRIDE

| 元件 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| 映像 SBOM（F-108a） | R2–R6 擋 | 漏列 → R18 擋；連 rootfs 一起換 → R-a | 紀錄 | 公開 repo 的產物 5 天內看得到；O1 | 產生器失敗 → 出不了版 | 不被節點執行 |
| 容器裡的解析（F-108a′，B-iso） | — | 惡意的 squashfs 或 FAT：`-no-wildcards`、`-lln` 檢查、`lstat` 核對、`O_NOFOLLOW`；就算解析器被攻破，也只在容器裡 | 拒簽訊息 | 容器沒有網路，也讀不到家目錄 | tmpfs、記憶體、pids 都有上限 | **逃出容器的漏洞 + 被竄改的建置 → S-b（縮小後，#514）** |
| `batman-sbom-env`（F-108f） | 冒充映像：digest 擋 | ghcr 被換：digest 擋 | `sbom-env.digest` 的 git 歷史 | 無秘密 | ghcr 拉不到 → rc 2 | 映像在 `--cap-drop ALL`、非 root 下執行 |
| `sbom` job | — | 解析器被攻破：這個 job 沒有金鑰、沒有 `id-token`；輸出由 attest 對同一份檔做證明，R18 會再重跑一次 | run 紀錄 | 無秘密 | — | `permissions: {}` |
| Batman-P 報告（F-108c） | 只讀自己的 repo | 假的資料庫：⚠️ grype 驗資料庫簽章 | workflow 紀錄 | 私有 | 資料庫下不到 → 紅 | `contents: read` |
| OTS（F-108d） | 上游換內容：digest 與 `--require-hashes` 擋 | 我們升級時釘進壞的版本：殘餘 | 來源證明 + `ots-record` | 無秘密 | 上游拒絕 → 紅 | build job 沒有 `id-token` |
| 燒卡（B9） | 假的 tar：verify 擋 | 驗完再換：先複製到 root 擁有的地方再驗；舊的一組：`current` 擋 | 印出驗證結果 | 無秘密 | 驗不過或連不上 → 不燒 | 旁路只開給 `BENCH_TRUST` 的卡 |

## 7. 機制狀態機與閉環檢查

這裡的狀態是**一次發版的產物停在哪裡**，不是節點的狀態。存的值：
- CI 產物（5 天）；
- 來源證明；
- 簽章紀錄；
- Batman-P 的 `releases/`、`field/`、`ots/`；
- 簽章電腦上有沒有 `batman-sbom-env` 那個 digest 的映像；
- `sbom-env.digest`。

產生器本身沒有狀態，是一次性的步驟。圖：[`108-sbom-states.svg`](108-sbom-states.svg)。

**狀態**
- **P0 初始**：還沒建置，相當於「未上電」。
- **P1 建好**：六個檔與來源證明都在。
- **P2 過期**：產物被刪了。
- **P3 已簽**：紀錄與 `releases/` 都有了。
- 另一條軸 **E0 / E1**：簽章電腦上沒有 / 有那個 digest 的映像。

**轉換**

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| P0 | [build 成功、`sbom` job 兩次相同、Go 集合相同、預檢相同] / 上傳、做來源證明 | P1 |
| P0 | [任一項不符] / 紅、不上傳 | P0 |
| P1 | [5 天過去] / 刪除產物 | P2 |
| P1 + E0 | [要簽] / rc 2「先 `--prepare`」 | P1 + E0 |
| E0 | [`--prepare` 成功] / 拉映像、驗 digest | E1 |
| P1 + E1 | [預檢、R1–R18 都過，擁有者確認] / 簽章、寫紀錄、寫 `releases/` | P3 |
| P1 + E1 | [預檢不過，或 R18 不同] / rc 2 或拒簽 | P1 |
| P2 | [要簽] / rc 2 | P2 |
| P2 | [重建] / 新的 run | P1 |
| 任一 | [`sbom-env.digest` 換了] / 簽章電腦回到 E0 | E0 |

**迴圈與上限**

| 迴圈 | 靠什麼停 | 上限 |
|---|---|---|
| P0 → P0 | 人修 PR | 人 |
| P1 → P1（預檢或 R18） | CI 與簽章端用同一個 digest 的映像，所以「環境不同」只剩一種可能：本機的映像不對，而 `--prepare` 會用 digest 驗。R18 不同 → 人判斷那份 CI 產物不可信，不簽 | 人 |
| E1 → E0 → E1 | 每換一次 digest 走一次，要經過 PR | 人 |
| P1 → P2 → 重建 → P1 | 人觸發 | 人 |

**死路**：P2，出路是重建。

**這一輪找到的問題**：
1. 簽章端少了「映像不在」這個狀態（E0）→ 加上 `--prepare`。
2. 報告沒有可讀的東西時會一直「空的但綠的」→ 改成「沒東西可掃 = 紅」。

## 8. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這個狀態持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| P0 | firmware PR | 紅 | rc 1 的原因 | 修 | T-G3 |
| P0 | #534 | 照既有規則通知 | 既有 | 修 | 既有 |
| E0 | `release-sign` | rc 2 | 「先 `--prepare`」 | `--prepare` | RS-PREP1 |
| P1（預檢不過） | `release-sign` | rc 2 | 第一個不同的 bom-ref | 查本機的映像 | RS-SELF2 |
| P1（R18 拒） | `release-sign` | 什麼都不寫 | `R18: …` | 人 | RS-R18d |
| P2 | `release-sign` | rc 2 | 那一行 | 重建 | RS-R18b |
| P3 | `cve-report` | 每天掃 `releases/` | 每天一份報告 | — | T-CVE1 |
| 沒有任何 SBOM | `cve-report` | 紅 | 「沒有可掃的」 | `--record-field` | T-CVE4 |
| 任一 | 節點 | 什麼都不做 | 不變 | — | R7 不變 |
| `ots/current` 缺 | 燒卡 | 拒絕 | 那一行 | `ots-record` | T-O2d |
| Sigstore 不回應 | 燒卡 | 拒絕 | 那一行 | 等它恢復 | T-O2e |

## 9. 中斷表

**容器裡的產生器**：
1. 列表、檢查；
2. 抽檔；
3. `lstat` 核對；
4. 讀 boot 檔；
5. 組 SBOM；
6. 輸出到 stdout。

| 中斷 | 留下什麼 | 下一次 |
|---|---|---|
| 斷電 | 容器沒了；`/work` 是 tmpfs，資料跟著消失。Docker 可能留下一個已停止的容器項目（`--rm` 在斷電時來不及執行） | 名字是隨機的，不會撞到；`--prepare` 會清掉同一個映像留下的已停止容器（實作細節） |
| TERM、INT、HUP（`sbom_run.py` 收到） | 容器還在跑 | `sbom_run.py` 先 `docker kill`，再 `docker rm`，然後 rc 1。**沒有掛載**（tmpfs 跟著容器走）、**沒有鎖** |
| PIPE（讀的那一方先走） | 只輸出了一半 | rc ≠ 0，比對不會通過 |
| 逾時（15 分鐘） | 同 TERM | rc 2 |

**燒卡**：
1. 建 mkdtemp；
2. 複製；
3. 驗證；
4. 比對 `current`；
5. 掛載 p6；
6. 解開；
7. 驗 manifest；
8. 卸載。

中斷時：
- 在 1–4 之間：只留下 root 的暫存資料夾。`trap` 會在 EXIT、INT、TERM、HUP 時刪掉它；斷電後才會留下，名字是隨機的。
- 在 5–8 之間：交給 `build-ab-image.sh` 既有的清理（loop 裝置、掛載點）。

**`ots-record.sh`**：
1. 驗證；
2. 寫 `ots/<run>/`；
3. 更新 `current`。

在 2 之後、3 之前中斷：`current` 還指向舊的那一組，資料夾多了一個 → 重跑就好（冪等）。

## 10. 跨元件對話（階梯圖）

檔案：[`108-ladders.mmd`](108-ladders.mmd)。

**L8**：CI（build、`sbom`、attest）→ GitHub → 簽章電腦（`release_sign` → B-iso 容器）。
- 限制：
  - 產物保留 5 天（`build-firmware.yml:359`）；
  - 一份證明最多 1024 個 subject（`actions/attest` README，prior-art E）；
  - 容器的 tmpfs 2 GB、記憶體 3 GB、pids 256、逾時 15 分鐘（本設計 §3.0 的常數）；
  - 項目上限 20000、大小上限 900 MB（§3.1；實測一般檔 4554 個、455,070,370 bytes）；
  - unsquashfs 版本 ≥ 4.6（擁有者 WSL 實測 4.6.1）。
- 畫出的情況：
  - 成功；
  - E0（沒有映像）；
  - 預檢不過；
  - 過期（不回應）；
  - 中途重開：run 被取消，或簽章電腦重開，容器跟著消失；
  - R18 拒絕；
  - 惡意但格式正確的情況：漏列 → R18；檔案被換 → R6；萬用字元或連結的名字 → `-lln` 檢查加 `-no-wildcards`；解析器的未知漏洞 → 被關在容器裡，S-b；rootfs 與 SBOM 一起被換 → R-a。
- 結束時：`release_sign` 以為「這份 SBOM 是釘住的產生器，在釘住的容器裡，對這次 run 的 rootfs 產生的」；實際上能證明的也就到這裡。

**L9**：Batman-P 的 `cve-report` → grype 資料庫伺服器。
- 畫出的情況：
  - 資料庫不回應；
  - 一份 SBOM 都沒有（拒絕：紅）；
  - 中途重開；
  - 惡意的資料庫；
  - 惡意的 SBOM：因為只讀自己的 repo，只有擁有者寫得進去。
- 結束時：擁有者可能以為「沒有 CVE 就是乾淨的」；實際上報告只是一個時間點的快照，掃不到的那些也不代表沒有漏洞。

**L10**：`ots-images`（build、attest）→ `ots-record` → Batman-P → 燒卡（B9：複製、驗證、`current`、解開）→ p6 → 節點 T2（firstload、dockerd 27.3.1）。
- 畫出的情況：
  - 上游拒絕或不回應；
  - digest 或雜湊不符；
  - 中途重開；
  - 我們升級時把壞的版本釘了進去：殘餘；
  - 燒卡時另一邊惡意（換掉的 tar、舊的那一組、驗完才換）→ 都被擋；
  - 旁路用在沒有 `BENCH_TRUST` 的卡上 → 拒絕；
  - Sigstore 不回應 → 拒絕。
- 結束時：燒卡的人以為 tar 是 CI 的那一份，實際上機器已經驗過了。節點以為 manifest 是完整的，實際上燒卡時確實完整。卡燒好之後再放進去的 tar，節點仍會當成 UNVERIFIED 載入，這是 S-c。

## 11. 安全

**資產**
- SBOM 的完整性；
- 發版的可用性；
- **擁有者的簽章電腦**；
- 漏洞清單的機密性；
- p6 上容器映像的完整性；
- `key-build`（CI 的套件簽章金鑰，本單把它和 `sbom` job 分開）。

**攻擊面的變化**
1. 簽章電腦上的解析：從「直接執行」改成「在容器裡執行」，並加上 `-no-wildcards`、列表檢查、`lstat` 核對。R9、R11、R17 一起搬進容器。**這是縮小，不是擴大。**
2. 新的輸入 `batman-sbom-env`，以 digest 拉取。
3. Batman-P 報告：只讀自己的 repo，輸入只有擁有者寫得進去。
4. `ots-images`：上游以 digest 與雜湊釘住，只有 main 的 dispatch 才做證明。
5. 燒卡：先複製到 root 擁有的地方，再驗證、再解開；比對 `current`。

**特權**
- 簽章電腦：`release_sign.py` 以擁有者的身分執行；容器是 `--user 65534`、`--cap-drop ALL`、`no-new-privileges`、沒有網路、根目錄唯讀。Docker daemon 是 root，`docker` 群組等同 root，這是擁有者的 WSL 既有的狀況。
- CI：`sbom` job 是 `permissions: {}`，不帶 secret；build job 才有 `key-build`，但不跑任何容器。
- 燒卡：root 負責複製與解開；驗證以 `SUDO_USER` 執行。
- 被攻破的同伴能做什麼：
  - 被攻破的 `sbom` job：只能做出一份 SBOM，這份會被 R18 重跑比對；
  - 被攻破的容器（解析器的漏洞）：沒有網路，也看不到家目錄；
  - 被攻破的上游映像：被 digest 擋住，除非是我們自己把它釘了進去。

**秘密**
- 本單沒有新的 secret（v2 那把跨 repo 的 token 拿掉了）。
- SBOM 不含秘密（T-S1）。
- `key-build` 不會進到 `sbom` job。

**失敗方式**
- 產生器、R18、預檢、燒卡都是 **fail-closed**。
- 報告只報不擋（D3）。
- 旁路只開給 `BENCH_TRUST` 的卡。

**逐一走過各 actor**
- **遠端攻擊者**：沒有新的入口；能動的只有上游，見供應鏈。
- **本機無特權程序**：
  - 節點上：不適用。
  - 簽章電腦上：沒辦法改容器的輸入，因為輸入以唯讀掛載，檔案本身由擁有者持有。
  - 燒卡電腦上：可以改他自己的檔，但驗證的是 root 的那一份副本。
- **被攻破的元件**：見「特權」。另外，被攻破的 grype 或資料庫只影響報告。
- **實體取得**：不適用。
- **供應鏈**：這就是本單的主題。O7 把 OTS 的 PyPI 與 apt 釘住了；剩下的是「我們升級時自己釘進去的壞版本」。
- **我們自己的錯**：
  - 漏列：§3.3、T-CI2；
  - 環境不同：同一個 digest、加上預檢；
  - 公開漏洞清單：O4；
  - 用 PR 的 tar 去燒卡：`--source-ref main` 加 `workflow_dispatch`；
  - 誤用旁路：有 `BENCH_TRUST` 的限制。

**殘餘**（寫進 `255-threat-model.md` §10 第 20 條）
- **S-b**（縮小了）：要攻破簽章電腦，需要被竄改的建置，**再加上**一個能逃出容器的漏洞 → #514。
- **S-c**：卡燒好之後才放進 p6 的 tar → #151。
- **S-d**：套件的檔在安裝後被換掉（Known Unknown）→ #73。
- **S-e**：我們升級時把有問題的上游版本釘了進去（digest 或雜湊都是我們自己給的）→ 由 PR 審查與 CVE 報告發現。
- **S-a**：關了（由程式保證）。

**負向測試**：每一列都寫明「拿掉哪一道檢查 → 要變紅」，見 §13。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | **不改**：節點的狀態、轉換、程式都不改（§6d） |
| 威脅模型 `255-threat-model.md` | 加上：新邊界 B-iso（容器 ↔ 簽章電腦）；F-108a、a′、b、c、d、f；B9 的燒卡驗證、`current`、旁路；§10 第 20 條加 S-b（縮小後）、S-c、S-d、S-e，並記 S-a 已關；R39 加「客戶可以用 `image_sbom.py` 加上 `batman-sbom-env`，從更新包重跑」 |
| 安全架構 `security-architecture.md` | 改：§16「供應鏈」那一列；簽章電腦的工具需求加 Docker，並寫明 `docker` 群組等同 root。金鑰表與不變量不改 |
| 階梯圖 | 改 `108-ladders.mmd`；在 `405-ladders.mmd` 的 L5 加一行指過去 |
| `405-signed-boot-design-v3.md` §2.7、`405-trace.md` §12 | 六個檔；R18；預檢；`--prepare`；R9、R11、R17 改在容器裡讀；R11 的 lint（和實作 PR 一起改） |
| `159-flash-and-go-ots.md` | 改：`p6-ots.tar`、燒卡驗證、manifest 格式 |

**何時更新**：設計凍結時，在同一個 PR 裡把 repo 內的每一份改好；`lifecycle-states.md` 不改。

## 13. 測試（追溯表的雛形）

**fixture**：`tests/108/fixture/` 放以二進位 commit 進 repo 的東西：xz 壓縮的 `root.squashfs`、`boot.img`、期望的 SBOM。重新產生它們的腳本也在，但只在 fixture 要改的時候才用，檢查時不跑。內容：
- opkg 資料；
- `kernel` 套件，以及一個擁有 Go 程式的套件；
- 一個構造出來的 Go ELF；
- 一個字元裝置；
- 一個名字是 `[` 的連結；
- `Linux version` 字串；
- 三份 `start4*.elf`。

| 列 | 證明什麼 | 測試 | 負對照（拿掉哪一道 → 要變紅） |
|---|---|---|---|
| T-G1 | 真的 rootfs 完整 | firmware CI（`sbom` job） | 產生器還不存在 |
| T-G2 | 換時區、換 tmpfs → 結果相同 | fixture | 把序號改成隨機 → 紅 |
| T-G3 | §3.3 的八條，每條一例 → rc 1 | fixture 的變體 | 每條各拿掉一道 → 那一例變成 rc 0 |
| T-G4 | 環境錯誤 → rc 2 | fixture | 把 rc 對應拿掉 → 變成 rc 1 |
| T-G5 | CycloneDX schema | Batman `ci.yml` | 刪一個必填欄位 → 紅 |
| T-G7 | 訊號：容器被 kill、被刪 | 單元測試 | 拿掉訊號處理 → 容器還留著 |
| T-G8 | tmpfs 滿 → rc 2，不是拒簽 | 給一個很小的 tmpfs | 把 ENOSPC 對應拿掉 → rc 1 |
| T-ISO1 | 容器裡連不上網 | WSL 實測：在容器裡 `python3 -c socket.connect` | 拿掉 `--network none` → 連得上 |
| T-ISO2 | 容器寫不到家目錄，也看不到 | 在容器裡寫 `/home/…` 與 `/in` | 拿掉 `:ro` 或 `--read-only` → 寫得進去 |
| T-ISO3 | 不是 root、沒有 capabilities | 在容器裡跑 `id`，讀 `/proc/self/status` 的 CapEff | 拿掉 `--user` 或 `--cap-drop` → 變紅 |
| T-SEC2 | 構造的 squashfs：萬用字元名字（`etc/rc.[a-d]`）、連結、`..`、重複名字、稀疏檔、項目數超過上限 | fixture 的變體 | 拿掉 `-no-wildcards` → 抽出連結 → 紅（D 的實測就是負對照） |
| T-SEC1 | 構造的 ELF（越界、溢位） | 單元測試 | 拿掉長度檢查 → 例外 |
| T-SEC3 | boot.img 裡有萬用字元或控制字元的名字 → rc 1 | fixture 的變體 | 拿掉名字檢查 → rc 0 |
| T-CI1 | 兩次比對真的會擋 | 注入非決定性 | 拿掉 `cmp` → 綠（就是負對照） |
| T-CI2 | Go 的集合與內容 | firmware CI | buildinfo 不在對齊位置的 fixture → 紅 |
| T-CI3 | 預檢的結果 = 期望檔 | CI 與簽章端 | 期望檔改一個位元組 → 紅 |
| T-CI4 | R11 lint：`sbom` job 有權限或 secret、映像沒釘 digest → 拒 | RS | 拿掉 lint → 過 |
| RS-PREP1–3 | 映像不在、digest 不對、Docker 沒在跑 → rc 2 | RS（假的 docker） | 拿掉檢查 → 會去跑一個不對的映像 |
| RS-SELF1–2 | 預檢 | RS | 同 T-CI3 |
| RS-R18a–e | 照 v2（RS-R18c 改成「同一次 run，但 SBOM 不是由這份 rootfs 產生」） | RS | 把 r18 從 `CHECKS` 拿掉 → R18d 被簽 |
| RS-REC1 | `record()` 把 SBOM 寫進 `releases/` | RS | 拿掉這一步 → `releases/` 是空的 |
| RS-FIELD1 | `--record-field` 不簽章、不碰 YubiKey，寫進 `field/` 並標「未證明」 | RS | — |
| RS-R9/11/17 | 這三列都在容器裡讀；萬用字元名字的 rootfs → 拒 | RS | 改回直接執行 unsquashfs → 抽出連結 |
| T-CVE1 | grype：CPE、`pkg:golang` 都比對到；掃不到的有列出 | 第一次執行，數字記進 #108 | — |
| T-CVE2 | 資料庫下不到 → 紅 | 給錯的網址 | — |
| T-CVE4 | 一份 SBOM 都沒有 → 紅 | 空的 repo 狀態 | 拿掉這條 → 綠 |
| T-CVE5 | `field/` 標「未證明」 | 第一次執行 | — |
| T-OTS1–5 | 照 v2，加上 ref 與 digest 的版本一致檢查 | `ots-images` | 改 ref 不改 digest → 紅 |
| **T-OTS6** | **在節點上用 CI 那一組燒卡，T2 之後三個映像都載入，沒有 UNVERIFIED，`docker image inspect` 都找得到** | bench 實機（45d7，不需要 HaLow）；**要擁有者到場燒卡** | manifest 帶路徑的那一組 → log 出現 UNVERIFIED |
| T-O2a | 不是 CI 產出的 tar → 不燒 | 燒卡腳本的測試（WSL 的 loop 裝置） | 拿掉 verify → 燒了 |
| T-O2b | 沒有 `BENCH_TRUST` 的卡用旁路 → 拒絕；戳記讀不到 → 拒絕 | 同上 | 改回「不是 rel」的條件 → `wsl` 卡可以走旁路 |
| T-O2c | `SUDO_USER` 是空的 → 拒絕 | 同上 | — |
| T-O2d | 不是 `current` 的那一組 → 拒絕；加了參數 → 警告 | 同上 | 拿掉比對 → 舊的那一組可以燒 |
| T-O2e | Sigstore 不回應 → 拒絕 | 斷網 | — |
| T-O2f | 驗證之後、解開之前換掉使用者那邊的檔 → 沒有影響 | 同上 | 改回「驗使用者那一份」 → 被換掉的檔會寫進 p6 |
| T-S1 | 映像與容器的 SBOM 都不含秘密 | 單元測試 | — |

## 14. 要擁有者決定的

這一輪沒有新的待決事項；O1–O7 都已決定。T-OTS6 需要擁有者到場燒卡。

## 15. 不在本單

- App 的 SBOM。
- CVE 門檻與 VEX。
- #151、#73。
- Dependency-Track：留到基礎設施 review。
