# #108 映像與容器的 SBOM：設計 v2（第二輪送審稿）

2026-12-14。需求來源有兩個：#108 的「簽章與 SBOM」那一列，以及 #73 的第 4 關（SBOM 與 CVE）。本單只動建置、發版工具、燒卡工具與 CI，**節點上的程式一行都不改**。

相關檔案：
- 既有做法調查：[`108-prior-art.md`](108-prior-art.md)
- 狀態圖：[`108-sbom-states.svg`](108-sbom-states.svg)
- 階梯圖：[`108-ladders.mmd`](108-ladders.mmd)
- 第一輪審查：[`108-reviews/`](108-reviews/)（A、B 都是 APPROVE-WITH-CHANGES）
- v1：[`108-sbom-design-v1-history.md`](108-sbom-design-v1-history.md)

擁有者的決定（都是 2026-12-14，記在 #108）：
- **D1 範圍**：OpenWrt 套件層，加上 Go 程式內含的模組；`boot.img` 的 GPU 韌體與 Go 標準函式庫也要列。
- **D2 信任鏈**：SBOM 是發版的第六個由來源證明涵蓋的檔，`release-sign` 要驗它。節點端不改。
- **D3 CVE**：先只出報告、不擋。
- **D4 產生器自己寫**（§1a）。
- **D5 OTS 容器也納入**：在 CI 建，容器用 syft、報告用 grype。
- **O1 SBOM 不公開**：不附在 GitHub release，正式那份放在 Batman-P。公開 repo 的產物與映像本身本來就看得到版本資訊，這一點設計照實寫（§3.5）。
- **O2 燒卡前由機器驗 p6 容器 tar 的來源證明**（§3.8）。
- **O3 不做 SBOM 證明**：公開 repo 的證明公開可讀，和 O1 衝突。
- **O4 CVE 報告在 Batman-P（私有）跑**：公開 repo 不放漏洞清單（§3.6）。

---

## 0. 第一輪之後

兩位審查共提出 9 個 design MAJOR，另有多個 MINOR。下表列出每一條怎麼處理：

| 審查 | 發現 | 處理 |
|---|---|---|
| A-M1 | R18 接不上既有的 RS fixture | §13：合成的最小 rootfs 與 boot.img，含 opkg、自造的 Go ELF、kernel 與 VC 字串；產生器 commit 進 fixture 的 Batman pin；假的 `gh` 多一個 subject；負對照是把 r18 從 `CHECKS` 拿掉。RS-R18c 改成「同一次 run，但 SBOM 不是由這份 rootfs 產生」 |
| A-M2、B-F3 | 可重現只在同一種 runner 上驗過；失敗時分不出原因 | §3.4：子程序的環境固定；輸入輸出一律走 bytes；CI 第二次改在 `ubuntu:24.04` 容器裡、用發行版的工具跑。§3.5：簽章端在簽章日之前先跑預檢 `--selftest`；R18 不同時印出第一個不同的 bom-ref。§7 的迴圈上限照實寫 |
| B-F3（實測） | 一般使用者整棵拆 rootfs 時 rc 2 | **真機確認了**：WSL、unsquashfs 4.6.1，`create_inode: could not create character device …/dev/console` → `rc=2`。§3.1 改成先 `-lls` 列表、檢查，再只抽一般檔 |
| A-M3、B-F6 | 報告 workflow 吃 fork PR 的產物 | 公開 repo 不再有報告 workflow（O4）。Batman-P 的報告只讀 **main 上 `release-build` 與 `ots-images` 手動觸發的 run**，不碰 PR 的產物（§3.6） |
| A-M4、B-F5 | OTS tar 沒有標籤；manifest 格式的讀者沒有測試；標籤有兩個寫入者；§6d 少了 T2、T8 | §3.7：存檔前 `docker tag` 回 `profile.yaml` 的 ref；manifest 的格式寫明；讀者測試是實際 `docker load`，再用 firstload 原本那行 awk 跑一次；digest 寫在 `profile.yaml`（唯一寫入者），不另開 lock 檔；§6d 加 T2、T8、S-p6 |
| B-F1、A-m3 | R18 讓被竄改的建置能碰到簽章電腦（C 寫的解析器） | §3.1：檢查 unsquashfs 版本（≥ 4.5.1）；先列表、檢查（`..`、絕對路徑、重複名、控制字元、大小上限）；只抽一般檔。§11 照實寫：C 解析器在被簽的資料上執行。殘餘 **S-b** 交擁有者決定（§14 的 O5） |
| B-F2、A-m1、A-m9 | SBOM 可能默默少列；元件數檢查在拿自己比自己 | §3.3：每個一般檔都要屬於某個套件，或在允許清單上；boot.img 每個檔都要分類；套件數和 `status` 比；Go 程式用 `go version <dir>` 獨立列一次，比集合 |
| B-F4 | `ots-images.yml` 的來源證明結構 | §3.7：照 `release-build.yml` 拆成建置 job 與 attest job；只有 main 上手動觸發才做證明；PR 只建置 |
| A-m2、B-F14 | §1a 的理由前後不一致 | §1a 只用 Q1、Q2、Q5，加上「syft 沒有 opkg 的 cataloger」這項證據（A 的查證） |
| A-m4 | R18 在 `CHECKS` 的位置、rc 對應 | §3.5 |
| A-m5、B-F9 | 殘餘寫的位置；S-a 可以關掉 | 殘餘移到 `255-threat-model.md` §10 第 20 條。S-a 用一條規則關掉：Batman-P 只存雜湊出現在簽章紀錄裡的那份 SBOM（§3.5） |
| A-m6 | 兩個 repo 不可能同一個 PR 序列合併 | §4 寫明合併順序，以及中間有一段不能發版的時間 |
| A-m7 | T-CI2 要對哪一份 rootfs 跑 | 對 `pick-rootfs.sh` 選出、拆開後的那份（§3.4） |
| A-m8 | python 基底映像的 digest 存了兩份 | 只寫在 `Dockerfile`；不另開 lock 檔 |
| A-m10 | 階梯圖缺的情況 | L10 加「中途重開」與 B9 的惡意分支 |
| B-F7 | grype 會讀 repo 裡的 `.grype.yaml`（`fail-on-severity: critical`） | 報告用 `-c` 指定自己的設定檔（§3.6） |
| B-F8 | O1 的前提 | 已和擁有者確認（O1）。報告不再放在公開 repo（O4） |
| B-F10 | CISA 的「SBOM Author Signature」 | §3.2：只部分滿足；照實寫 |
| B-F11 | GPU 韌體是三份 `start4*.elf` | §3.2 |
| B-F12 | `release_sign.py` 不清暫存資料夾；拒簽訊息沒過濾 | §3.5：R18 自己的暫存資料夾、清理、訊號處理；訊息用 `repr` |
| B-F13 | 客戶重跑需要哪些輸入沒寫全 | §3.2：`tools` 帶 40 hex 的產生器 commit；客戶手上的更新包本來就含 `boot.img` 與 `root.squashfs`（R7） |
| B-F15 | T-S1 只驗映像的 SBOM | 容器的三份 SBOM 也驗（§13） |

---

## 1. Prior art 與採用的結構

全文與來源見 [`108-prior-art.md`](108-prior-art.md)。**調查中沒有遇到專利文件**。我們沒有做專利檢索，是否可自由實施由擁有者（與法務）判斷。

採用的結構：

- **格式：CycloneDX 1.6 JSON。** CISA 2026 要求不要用已經 deprecated 的版本（prior-art A1、A3）。grype 吃 CycloneDX 的 `cpe` 欄位（prior-art F2）。
- **欄位：照 CISA 2026 最低要素**（prior-art A3）。「不知道的」照 NTIA 的 Known Unknowns 明寫，並用 CycloneDX 的 `compositions` 標示（`aggregate: incomplete`，附說明）。
- **可重現：照 Yocto 與 OpenWrt main `712ff7c` 的做法。** 序號由內容推導，JSON 排序（prior-art B2、B3）。
- **識別碼：**
  - Go 模組照 syft 的 purl 規則：`pkg:golang/…`（prior-art C3）。同一個模組、同一個版本只列一次。
  - OpenWrt 套件給 CPE，加上 `pkg:generic/openwrt/…`，不用 `pkg:apk`（prior-art F1）。
- **掃描：grype**（prior-art F2、F3）。
- **容器：採用 syft**（§1a）。

## 1a. 現成平台對照

| 平台 / 標準 | 提供什麼 | 我們需要、它沒有的 | 來源 |
|---|---|---|---|
| OpenWrt 24.10 內建（`package-metadata.pl imgcyclonedxsbom`） | 每個映像一份 CycloneDX 1.4 | 見下方說明 | https://github.com/openwrt/openwrt/blob/openwrt-24.10/scripts/package-metadata.pl |
| OpenWrt main（`712ff7c` 等） | 可重現、SPDX 授權運算式 | 上一列除了「可重現」以外的全部問題 | https://github.com/openwrt/openwrt/commits/main/scripts/package-metadata.pl |
| syft（掃 rootfs 目錄） | Go 程式的模組，以及多數套件管理器 | **沒有 opkg 的 cataloger**：審查 A 經 GitHub API 列出 syft 的 41 個 cataloger 目錄，沒有 `opkg` 或 `openwrt`，所以 581 個套件它都看不到（不符 Q5）。簽章電腦要另外裝它（不符 Q2） | https://github.com/anchore/syft |
| cyclonedx-gomod `bin` | 單一 Go 程式的模組 | 只有 Go | https://github.com/CycloneDX/cyclonedx-gomod |
| Yocto `create-spdx`、Buildroot `generate-cyclonedx` | 建置系統內建 | 不是我們的建置系統；只借用它們的做法 | prior-art B3、B4 |

OpenWrt 24.10 內建產生器缺的東西：
- 讀的是建置時的 manifest，不是實際發出去的 rootfs（不符 Q1）；
- 在 `.packageinfo` 找不到的套件會默默跳過（`package-metadata.pl:693-695`，不符 Q4）；
- 沒有 Go 模組、依賴關係與雜湊（不符 Q5）；
- 要建置樹才跑得了（不符 Q2）。

**結論：映像的產生器自己寫，照 Yocto / OpenWrt main 的模型。** 上表沒有任何一個同時滿足下面這些需求：
- **Q1**：描述的是發出去、被簽的那個 `root.squashfs` 與 `boot.img`；
- **Q2**：簽章電腦能離線、不另裝工具，重跑並逐位元組比對；
- **Q4**：資料不齊就失敗；
- **Q5**：含 opkg 套件、Go 模組、Go 標準函式庫、GPU 韌體與依賴關係。

**擁有者決定 2026-12-14：產生器自己寫。** 容器**採用 syft**：Debian 與 Python 正是它擅長的；容器不在韌體的發版鏈上，Q2 不適用。syft 每次會放隨機序號與時間，產出後用 §3.2 的方式改寫（prior-art 影響 3）。

## 2. 今天是怎樣

- **韌體映像沒有任何 SBOM。** `boards/ekh-bcm2711/batman-config.lock:821` 寫的是 `# CONFIG_JSON_CYCLONEDX_SBOM is not set`。
- **Batman 的 `ci.yml:373-391` 只掃 repo 的原始碼目錄。** 它的 grype 用 `curl … install.sh` 安裝，沒有釘版本（`:375`）；repo 裡的 `.grype.yaml` 設了 critical 就擋。
- **發版（#405，未合併）：** 來源證明涵蓋五個檔（firmware#50 的 `release-build.yml:49-75`）；`release_sign.py:60` 的 `FILES` 也是這五個。R11 的 release-key gate 在簽章電腦上**部分**拆 rootfs：只拆 `etc/batman-build` 與 `usr/share/batman`（`release_sign.py:541`）。`release_sign.py` 沒有檢查 unsquashfs 的版本，也不清自己的暫存資料夾。
- **OTS 用三個映像，都只釘標籤。** 標籤的唯一來源是 `deploy/ots/profile.yaml:88-123`，由 `scripts/profile-to-manifest.py` 產生 `ots.manifest`，再由 `payload-manifest-sync.yml` 把關。`batman/ots` 在開發機上手動建（`build-arm64.sh`；`FROM python:3.13` 沒釘 digest）。燒卡時由人把 tar 放進 p6（`build-ab-image.sh:213-225`）。節點上的 `batman-ots-firstload` 用 `awk '$2==檔名'` 找 manifest 的那一列，找不到就記一行「loading UNVERIFIED」照樣載入（`:131,141`）。
- **實測（firmware#50，run 49188498680，2026-12-14）：**
  - rootfs 套件：581 個已安裝、581 個 control 檔；版本不一致 0 個；Depends 解不開 0 個。
  - rootfs 檔案：4554 個一般檔，其中 744 個 ELF、16 個 Go 程式。不屬於任何套件的一般檔只有 `etc/batman-build`、`etc/batman-patch-witness`，以及 opkg 自己的資料庫。另有 1 個字元裝置（`dev/console`）和一個 setuid 的 `fping`。
  - boot.img：三份 `start4*.elf`，`VC_BUILD_ID_VERSION` 相同；`kernel8.img` 為 6.6.138，與 rootfs 的 `kernel` 套件一致。
  - **一般使用者整棵拆 rootfs：`rc=2`**（`dev/console` 建不出來）。

## 3. 設計

### 3.1 映像 SBOM 產生器：`scripts/lib/image_sbom.py`（Batman repo）

**執行環境**
- 只用 Python 3 標準庫，以 `python3 -I` 執行。
- 會呼叫的外部程式只有三個：`unsquashfs`、`mdir`、`mcopy`。簽章電腦本來就需要它們（`release_sign.py:4`）。
- **子程序的環境固定**：`LC_ALL=C`、`MTOOLSRC=/dev/null`、`MTOOLS_SKIP_CHECK=1`、`PATH` 只給這三個工具所在的目錄；其他環境變數一概不傳。
- 讀進來的資料一律是 bytes；control 檔用 UTF-8 解碼，解不了就 rc 1。輸出寫到 `sys.stdout.buffer`。

**命令列**
```
image_sbom.py --rootfs R --bootimg B --batman-commit <40 hex> [--unsquashfs PATH] [--selftest DIR] [--go-list]
```
- `--batman-commit`：CI 用 `git -C feeds/batman rev-parse HEAD` 給；R18 用 R8 驗過的 pin 給。
- **回傳碼**：
  - 0：成功，SBOM 寫到 stdout；
  - 1：資料不齊或輸入可疑（§3.3），stdout 不寫任何東西，stderr 每條原因一行；
  - 2：輸入讀不到，或工具不合（檔不存在、不是 squashfs、unsquashfs 版本 < 4.5.1、mtools 失敗）。

**拆 rootfs（取代 v1 的整棵拆）**
1. `unsquashfs -version`，版本要 ≥ 4.5.1（CVE-2021-41072），否則 rc 2。
2. `unsquashfs -lls R`，只讀不寫，得到每個項目的類型、大小、路徑。以下任一種 → rc 1：
   - 路徑含 `..`、是絕對路徑、有重複的路徑；
   - 檔名含換行或其他控制字元；
   - 一般檔的大小加總超過上限（今天 451 MB 的 2 倍：900 MB）。
3. 把一般檔的路徑寫成清單，`unsquashfs -no-xattrs -d <tmp>/r -ef <清單> R`。**只抽一般檔**，不建連結、不建裝置，所以不會撞到字元裝置。
4. 逐一核對：清單上每個一般檔都已抽出，大小和 `-lls` 列的相同；任一不符 → rc 1。unsquashfs 的 rc 不是 0 → rc 1，並印出它的 stderr（用 `repr` 輸出）。
5. 暫存資料夾用 `tempfile.mkdtemp`（隨機名、0700）。清理用 `finally`：先把整棵樹的權限改成可寫，再 `rmtree`，因為映像裡可能有 0500 的資料夾。TERM 與 HUP 轉成例外，讓 `finally` 執行；子程序先收 TERM，再等它結束。

**讀 boot.img**
- 用 `mdir -b -/ ::` 列出完整路徑（不解析給人看的那種格式），用 `mcopy` 取出要讀的檔。

**從 rootfs 讀什麼**
- `usr/lib/opkg/status`：已安裝的集合。
- `info/*.control`、`info/*.list`：每個套件的資料，以及每個檔屬於哪個套件。
- `etc/batman-build`：映像的身分。
- 每個 ELF 的 Go buildinfo。格式照 Go 原始碼 `src/debug/buildinfo/buildinfo.go`，只支援 Go 1.18 以後的格式。解析時有長度與 varint 的上限，絕不把讀到的內容當作路徑使用。

### 3.2 輸出

**`metadata`**
- `component`：type `firmware`，名字 `batman-<BOARD>`，版本取自 `BATMAN_VERSION`。`hashes` 是 `root.squashfs` 的 SHA-256；`boot.img` 是一個子元件，帶它自己的 SHA-256。
- `authors`：專案名。不放個人 email。
- `tools`：`image_sbom.py`，版本是 `--batman-commit` 的 40 hex。客戶要重跑，需要的就是這個 commit，加上更新包裡的 `boot.img` 與 `root.squashfs`（R7 的 members）。
- `lifecycles`：`post-build`。
- `timestamp`：`BATMAN_BUILD_DATE` 的 `T00:00:00Z`。

**元件**
- **opkg 套件**：每個已安裝套件一個。
  - 帶 `name`、`version`、`licenses`、`cpe`（`CPE-ID` 加上游版本）、`purl`（`pkg:generic/openwrt/<name>@<version>?arch=…`）、`supplier`（取自 `Maintainer`）、`openwrt:source`、網站。
  - 沒有的欄位就寫屬性 `batman:<欄位>=unknown`。
- **`kernel`**：加上 `kernel8.img` 的雜湊，並檢查版本和套件一致。
- **GPU 韌體**：一個元件 `raspberrypi-gpu-firmware`，版本是 `VC_BUILD_ID_VERSION`。子元件是三份 `start4*.elf` 與三份 `fixup4*.dat`，各帶雜湊。三份的版本必須相同。
- **boot.img 裡的其他檔**：每一個都要分類成下列一種，各類一個元件，帶雜湊：
  - dtb；
  - overlays；
  - config 與 cmdline；
  - 授權文字（`COPYING.linux`、`LICENCE.broadcom`）。

  有分不了類的檔 → rc 1。
- **Go 程式**：每個一個。type `application`；版本取自擁有它的 opkg 套件；帶雜湊，以及屬性 `go:main`、`go:toolchain`。
- **Go 模組**：每個 `(path, version)` 一個。
- **Go 標準函式庫**：每個工具鏈版本一個，`pkg:golang/stdlib@1.26.4`。
- **沒有模組資訊的 Go 程式**（今天只有 `docker`）：加屬性 `batman:go-deps=unknown`，並列進 `compositions` 的 incomplete。

**`dependencies`**
- 映像 → 套件；
- 套件 → `Depends` 指到的套件（`ABIVersion` 與 `Provides` 都要解；虛擬名對到多個套件時全部列出）；
- 套件 → 它擁有的 Go 程式 → Go 模組與標準函式庫；
- 映像 → GPU 韌體、boot 各類、`kernel`。

**`compositions`**
- 整體標成 `incomplete`，說明三件事：
  - C 套件內嵌的函式庫沒有逐項列；
  - 核心沒有逐個驅動列；
  - 屬於某個套件的檔，可能在安裝後被建置換掉，而 opkg 沒有逐檔雜湊（審查 B 的 F2 第三點）。
- `docker` 的依賴另外標成 `unknown`。

**可重現**
- JSON 排序 key，用 `separators=(",", ":")`、`ensure_ascii=True`（輸出只有 ASCII，和 locale 無關），結尾一個換行；陣列照 bom-ref 排序。
- `serialNumber` = `urn:uuid:` + `uuid5(NAMESPACE_URL, "https://github.com/winson3QQ/Batman/sbom/" + sha256(不含 serialNumber 的 canonical JSON))`。

**CISA 的「SBOM Author Signature」：只部分滿足。**
- SBOM 的雜湊由 GitHub 的來源證明簽過（Sigstore，身分是 `release-build.yml`）；
- 擁有者的簽章紀錄記下了這個雜湊；
- SBOM 本身**沒有**用擁有者的 K 簽（D2）。

### 3.3 完整性：哪些情況是 rc 1（Q4）

1. `status` 裡的已安裝套件，有任一個沒有 control 檔，或兩邊版本不同。
2. **元件裡的套件數 ≠ `status` 的已安裝數**，或者已安裝數為 0。
3. `Depends` 有一項解不開。
4. **rootfs 裡的某個一般檔，不在任何已安裝套件的 `.list` 裡，也不在允許清單上。** 允許清單固定為：`etc/batman-build`、`etc/batman-patch-witness`、`usr/lib/opkg/` 底下的全部。
5. Go 程式數為 0；任一 Go 程式解析失敗；任一 Go 程式不屬於任何套件。
6. `kernel8.img` 的版本與 `kernel` 套件不同；三份 GPU 韌體的版本不同或讀不到；boot.img 有分不了類的檔。
7. 戳記缺少 `BATMAN_VERSION`、`BATMAN_BOARD` 或 `BATMAN_BUILD_DATE`。
8. §3.1 拆檔時的任一項檢查不過。

「不知道」不算失敗：照實寫進 SBOM。

### 3.4 firmware CI

位置：`build-firmware.yml` 裡 `ekh-bcm2711` 的那一步，放在 `boot-img-405.sh` 之後。這裡用的 rootfs，就是 `pick-rootfs.sh` 選出、要放進產物的那一份 `root.squashfs`。

1. **runner 上跑一次**：用 `staging_dir/host/bin/unsquashfs4`，結果寫進 `artifacts/…/sbom.cdx.json`。
2. **跨環境比對**：在 `ubuntu:24.04` 容器裡，用 apt 裝的 `squashfs-tools`、`mtools`、`python3`（這就是簽章電腦那一套），以同樣的輸入再跑一次，兩份逐位元組比對。不同 → 建置紅。
3. **Go 獨立比對**：用建置樹的 Go，對拆開的 rootfs 跑 `go version <dir>` 和 `go version -m <dir>`。
   - 它列出的 Go 程式**集合**，必須等於產生器 `--go-list` 列出的集合；
   - 每個程式的 `-m` 輸出要和產生器逐行相同。

   任一項不同 → 建置紅。
4. **簽章端預檢的 fixture**：產生器對 repo 內附的縮小版 fixture 跑一次，結果必須等於附上的期望檔（§3.5 的 `--selftest`，CI 和簽章端跑同一個）。

Pi 3 不跑：擁有者 2026-12-12 已決定不再量產支援它。

### 3.5 發版：第六個檔、R18、預檢

- **`release-build.yml`**：清單從五個檔變成六個（`sbom.cdx.json`），`[ -s ]`、`sha256sum`、`subject-path`、上傳都要跟著改。
- **`release_sign.py`**：
  - `FILES` 加上 `sbom.cdx.json`，R2–R6 就會自動涵蓋它。`record()` 寫的是 `c.sha`，所以 SBOM 的雜湊會自動進入紀錄（`release_sign.py:729-730`）。
  - **預檢（`release-sign.sh --selftest`）**：產生器對 Batman repo 內附的縮小版 fixture 跑一次，和期望檔逐位元組比。不同 → rc 2，印出「這台電腦的環境產生的結果和 CI 不同」，以及第一個不同的 bom-ref。擁有者可以在簽章日之前任何時候先跑。R18 第一步也會跑一次。
  - **R18** 放在 `r11_workflows` 之後、`r1_confirm` 之前：便宜的檢查都做完了，又還在擁有者打 `sign` 之前。
    - 執行的產生器，是從 R8 驗過的 pin 用 `git show` 取出的那一份，放在 R18 自己的暫存資料夾裡，以 `python3 -I` 執行；
    - 輸入是 R6 驗過的 `root.squashfs` 與 `boot.img`，`--batman-commit` 給 pin；
    - 產生器 rc 2 → `Nothing`（rc 2）；rc 1 → `Refuse("R18", 原因)`；rc 0 但結果不同 → `Refuse("R18", 第一個不同的 bom-ref，兩邊的值)`。所有字串都先經 `repr` 處理。
  - **R11 的 lint 加一條**：`release-build.yml` 的 `subject-path` 必須包含 `sbom.cdx.json`。
- **存放（O1）**：簽成功後，**Batman-P 只存雜湊出現在這次簽章紀錄裡的那份 SBOM**。來源是 `release-sign` 的輸出資料夾，不是另外下載的。不附在 GitHub release 上。
  - 這條規則也關掉了 v1 的殘餘 S-a（舊版 `release-sign` 不驗 SBOM）：舊版的紀錄裡不會有 SBOM 的雜湊，那份 SBOM 就不存。
- **照實說明公開的程度**：firmware repo 是公開的，CI 產物在 5 天內，對有讀取權限的人可以下載（⚠️ 文件只說「需要讀取權限」，還沒用第二個帳號實測）。拿到映像的人也能自己讀出同樣的版本資訊。O1 能做到的是「不主動發布」。

### 3.6 CVE 報告（D3：只報告；O4：在 Batman-P 跑）

- **新增 workflow**：Batman-P 的 `.github/workflows/cve-report.yml`。
  - **觸發**：每天排程一次，加上手動觸發（輸入：run id）。新的 CVE 是在發版之後才陸續公布的，所以每天重掃最新的那一份。
  - **權限**：`contents: read`、`actions: read`；不給 `id-token`，也不給 `attestations`。
- **讀什麼**（只限這兩種 run，用 API 回傳的 `repository`、`head_branch == main`、`event == workflow_dispatch`、workflow 路徑逐欄比對，**不碰任何 PR 的產物**）：
  - firmware 的 `release-build.yml` 在 main 上最新一次成功的 run 的 `sbom.cdx.json`；
  - Batman 的 `ots-images.yml` 在 main 上最新一次成功的 run 的三份容器 SBOM。
- **token**：讀的是兩個公開 repo 的產物。
  - ⚠️ Batman-P 的 `GITHUB_TOKEN` 能不能下載**其他** repo 的產物，要在實作時試；
  - 不行的話，改用一把 fine-grained token：只有那兩個 repo 的 `Actions: read`，存成 Batman-P 的 secret，一年換一次。這是本單唯一的新 secret。
- **grype**：
  - 釘版本，下載後先驗 SHA-256 才執行；
  - 用 `-c .github/cve-report-grype.yaml` 指定設定檔（不設 `fail-on`），不會讀到別的 repo 的 `.grype.yaml`；
  - 先把 SBOM 當作不可信的資料檢查：大小上限 16 MB、是 JSON。
- **輸出**：報告上傳，保留 90 天；job summary 只寫數字：
  - 元件數；
  - 有 CPE 或 purl 的數；
  - **沒有任何識別碼、所以掃不到的數**；
  - 依嚴重度分的漏洞數。

  repo 是私有的，報告只有擁有者看得到。
- **什麼時候紅**：grype 失敗、資料庫下不到、讀到 0 個元件、有識別碼的元件全部對不到。**漏洞數多少都不讓它紅。**
- **firmware 與 Batman 兩個公開 repo 都不跑 CVE 報告。**
- **既有的 `ci.yml` grype 步驟**（掃原始碼、critical 就擋）不在本單範圍，維持原樣。

### 3.7 OTS 容器（D5）：`ots-images.yml`（Batman）

**釘選：每個值只有一個寫入者**
- `deploy/ots/profile.yaml` 的 `images:` 每一項多一個 `digest:` 欄位（arm64 的 manifest digest），給 postgis 與 rabbitmq 用。標籤仍然只寫在 `ref:`。
  - ⚠️ `profile-to-manifest.py` 用 `img.get("ref")` 讀，多一個 key 不影響它（`:44`）。其他讀 `profile.yaml` 的工具（`profile-to-flags.py`、`profile-to-fw4.py`、`check-payload-manifest.sh`、`payload-stop.sh`）要在實作時各測一次。測法：加了 `digest` 之後產生的 `ots.manifest` 必須逐位元組相同。
- `Dockerfile` 的 `FROM python:3.13@sha256:…`：這個 digest 只寫在 Dockerfile。
- `batman/ots` 是我們自己建的，沒有上游的 digest。它的 tar 雜湊就是產出。

**build job**
- 跑在 `ubuntu-24.04-arm` 上（⚠️ 公開 repo 可以用，要在第一次執行時確認；不行就照 `build-arm64.sh` 用 qemu）。
- 權限 `contents: read`，**沒有 `id-token`**。
- 步驟：
  1. 照 `profile.yaml` 的 digest 拉 postgis 與 rabbitmq。拉下來的 digest 不等於 `profile.yaml` 寫的 → 紅。
  2. 用 `docker tag` 標回 `ref`，再 `docker save <ref>`。這樣 tar 裡的 `RepoTags` 就是 `ots.manifest` 要的標籤。
  3. 自己建的 `batman/ots` 同樣存成 tar。
  4. `manifest.sha256`：在 tar 所在的資料夾裡跑 `sha256sum *.tar`（文字模式），每一行是 `<64 hex><兩個空白><不帶路徑的檔名>`。
  5. syft 釘版本、驗過 SHA-256 才執行。每個 tar 產生一份 SBOM，序號照 §3.2 改寫，時間取映像 config 的 `created`。
- **讀者測試**（build job 內，T-OTS2）：
  - 在 runner 上 `docker load` 每個 tar；對 `ots.manifest` 的每一個 `IMAGE` 跑 `docker image inspect`，都必須存在。
  - 用 firstload 原本那行 `awk '$2==f'`，對每個 tar 檔名都要取得到雜湊。
  - T-S1：三份 SBOM 裡都不能有密鑰的樣式。
- **attest job**：只有在 `workflow_dispatch` 而且 `GITHUB_REF == refs/heads/main` 時才跑（照 `release-build.yml` 的 ref-check）。它只做四件事：下載、檢查、雜湊、做來源證明。證明的對象是三個 tar、`manifest.sha256` 與三份 SBOM。
  - **PR 的 run 只建置與測試，不做來源證明。**

### 3.8 燒卡前的檢查（O2）

`scripts/build-ab-image.sh` 在把 `P6_PAYLOAD` 放進 p6 之前檢查（先前用同一個指令做過的事，這裡只是再加一道）：

1. 對 `apps/*/images/` 底下每個 `.tar`、每個 `manifest.sha256`，執行：
   ```
   gh attestation verify <檔> --repo winson3QQ/Batman \
     --signer-workflow winson3QQ/Batman/.github/workflows/ots-images.yml \
     --source-ref refs/heads/main --deny-self-hosted-runners
   ```
2. 同一個 tenant 的 `.tar` 集合要剛好等於 `manifest.sha256` 列的那些，雜湊都要對得上。
3. 任何一項不過 → 拒絕燒卡（rc 1），不寫 p6。

**執行身分**：`build-ab-image.sh` 要 root 才能掛載。`gh` 用的是原本呼叫者的登入，所以驗證以 `sudo -u "$SUDO_USER"` 執行（實作細節，T-O2c 測）。

**旁路**：bench 需要用自己手建的映像，可以設 `P6_UNVERIFIED=1` 跳過驗證，但有兩個限制：
- 只在這張卡的 rootfs 戳記不是 `rel` 時才允許。`rel` 的卡設了這個變數 → 拒絕燒卡。
- 會印一行大字警告，並在 p6 寫入 `apps/<tenant>/images/UNVERIFIED`，讓之後的人看得到。節點不讀這個檔，節點端不改。

**離線燒卡**：先用 `gh attestation download` 把證明存下來，燒卡時用 `--bundle` 驗。⚠️ 公開 repo 的證明要用 Sigstore 的公開信任根，離線時要另外給它，這要在實作時確認。做不到的話就寫明「燒卡要連網」。

**這一道檢查改變了什麼**：燒卡之後，p6 的 `manifest.sha256` 是 CI 證明過的，而且它列出了每一個 tar，所以節點的 firstload 不會走到「no manifest entry → UNVERIFIED」那條 fail-open 的路。卡燒好之後，再用其他方式把 tar 放進 p6，仍然會走那條路。這是殘餘，記為 S-c，由 #151（節點上驗映像簽章）處理。

### 3.9 不做的

- 節點端的任何改動；把 SBOM 放進簽章 manifest。
- CVE 擋關、VEX。
- App 的 SBOM：在 #108 記一行延伸想法。
- 核心逐驅動、C 套件內嵌函式庫的 SBOM。
- BSI TR-03183-2 的符合宣稱。
- 用 namespace 隔離（`unshare`）來跑 unsquashfs：WSL 上能不能用還不確定，這次不加，列在 O5 的選項裡。

## 4. 生命週期

| 路徑 | 之後 | 測試 |
|---|---|---|
| 首次（install / first run）：第一次 `rel` | 六個檔；預檢過；R18 結果相同 | T-CI1、RS-R18a |
| 首次：擁有者的簽章電腦第一次用 | 先跑 `--selftest`，環境不合就 rc 2，在簽章日之前就知道 | RS-SELF1、RS-SELF2 |
| 啟動（start）：每次 PR 建置 | runner 與 ubuntu 容器各跑一次並比對；Go 集合比對；不一致 → 紅 | T-CI1、T-CI2、T-CI3 |
| 停止 / clean stop | 不適用：產生器是一次性的，沒有常駐的東西 | — |
| 重跑（restart）：同一個 commit 再建一次 | rootfs 不可重現（#73 前），兩次 run 各自成立 | RS-R18c |
| 升級（upgrade）、OTA | 不適用於節點：SBOM 不進更新包，R7 的 `MEMBERS` 不變 | RS 既有 |
| 降版（downgrade）：舊版 `release-sign` 收到六個檔 | 舊版不驗 SBOM；Batman-P 只存紀錄裡有雜湊的那份 → 那份不存（S-a 關掉） | RS-R18e |
| 降版：新版 `release-sign` 收到五個檔 | rc 2 | RS-R18b |
| 合併順序（兩個 repo） | ① #405 的 PR 都合併（在 #255 ⑧ 與 tag 之後）；② Batman PR：產生器、R18、RS、預檢 fixture、`ots-images.yml`、文件；③ Batman-P 加 `cve-report.yml`；④ firmware PR：CI 步驟、`release-build` 六個檔、pin 換到 Batman main。②→④ 之間不能簽 `rel`（`release-sign` 要六個檔，CI 只給五個 → rc 2）。目前沒有排定要發版，第一次 `rel` 還要等演練根 | 文件 |
| 當機（crash）：產生器例外 | rc 1 或 2，stdout 是空的；暫存資料夾在 `finally` 裡清掉 | T-G7 |
| 斷電（power）、網路中斷：CI runner | job 失敗，什麼都沒上傳 | — |
| 斷電：簽章電腦在 R18 執行中 | R18 什麼都沒寫；暫存資料夾可能留下（WSL 的 `/tmp`），名字是隨機的，下次不會撞到 | T-G7 |
| 依賴（dependency）不回應：來源證明服務 | 既有（R2） | 既有 |
| 依賴：grype 資料庫、GitHub API（Batman-P 報告） | 報告紅；發版不受影響 | T-CVE2 |
| 依賴：Docker Hub 拒絕或限流 | `ots-images` 紅，不產任何檔；上一份照用 | T-OTS3 |
| 依賴：unsquashfs < 4.5.1、mtools 不在 | rc 2 | T-G4 |
| 平台（platform）：GitHub runner（staging 的 `unsquashfs4`）、`ubuntu:24.04`、擁有者的 WSL（4.6.1、mtools 4.0.43、Python 3.12.3）、arm64 runner（容器） | 輸出只有 ASCII、排序過，環境固定；兩套工具在 CI 比對過，簽章端再跑預檢 | T-CI1、RS-SELF1 |
| 燒卡（B9）：O2 | 驗不過 → 不燒；bench 的旁路只用在非 `rel` 的卡 | T-O2a–c |

## 5. 假設與證據

| # | 依賴的行為 | 證據 |
|---|---|---|
| A1 | rootfs 的 opkg 資料是完整的已安裝清單 | 實測 581 / 581（§2） |
| A2 | strip 過的 Go 程式仍保有 buildinfo | `check-go-toolchain.sh:7-8`；實測 16 個 |
| A3 | buildinfo 的格式 | Go 原始碼；⚠️ 要和 `go version -m` 比對 → T-CI2 |
| A4 | `mdir -b`、`mcopy` 讀得到 boot.img | 實測 `mdir`；`mdir -b` 的格式 ⚠️ 實作時確認 |
| A5 | `unsquashfs -lls`、`-ef` 在 4.5.1 以上都有 | `unsquashfs -help`（4.6.1，審查 B）；⚠️ staging 的 `unsquashfs4` 的版本要在 CI 印出來 |
| A6 | 一般使用者整棵拆會 rc 2 | **實測 `rc=2`**（2026-12-14，WSL） |
| A7 | grype 對 CPE 與 `pkg:golang` 都會比對 | prior-art F2；⚠️ T-CVE1 |
| A8 | 公開 repo 可以用 arm64 代管 runner | GitHub 文件（2026-12-14 查）列出 `ubuntu-24.04-arm`；⚠️ 第一次執行時確認 |
| A9 | 產物保留 5 天 | `build-firmware.yml:359` |
| A10 | `gh attestation verify` 的 `--signer-workflow`、`--source-ref`、`--deny-self-hosted-runners` 參數 | #405 §2.7 的實測（run 48946606207） |
| A11 | 加上 `digest:` 之後，`profile.yaml` 的讀者照常運作 | `profile-to-manifest.py:44`；⚠️ 其他讀者 → T-OTS4 |
| A12 | Batman-P 的 Actions 是開著的 | `gh api …/Batman-P/actions/permissions` → `enabled: true`（2026-12-14） |

**測試替身**：RS 的假 `gh` 照 #405 §2.7 已列出的差異；本單沒有新的替身，模仿的對象也沒有新的限制。

## 6. 擁有權

| 資源 | 唯一的寫入者 | 唯讀 |
|---|---|---|
| `image_sbom.py`、預檢 fixture 與它的期望檔 | 本單（Batman，經 PR） | firmware CI、`release_sign.py` |
| `sbom.cdx.json`（映像） | `build-firmware.yml` 的那一步 | attest job、Batman-P 報告、擁有者 |
| 簽章紀錄（含 SBOM 雜湊） | `release_sign.py` | 擁有者 |
| Batman-P 裡存的 SBOM | 擁有者，只存紀錄裡有雜湊的那份 | — |
| `profile.yaml` 的 `ref` 與 `digest` | PR（`profile.yaml` 是唯一來源） | `profile-to-manifest.py`、`ots-images.yml` |
| `Dockerfile` 的基底 digest | PR | `ots-images.yml` |
| OTS 的 tar、manifest、容器 SBOM | `ots-images.yml` 的 build job | attest job、燒卡、Batman-P 報告 |
| CVE 報告 | Batman-P 的 `cve-report.yml` | 擁有者 |
| p6 的 `UNVERIFIED` 標記 | `build-ab-image.sh`（只在旁路時寫） | 人；節點不讀 |

和 #255 session 的分工：它的檔（`app/`、`feed/batman-prov/`、`cmd/batman-provhelper`）本單一個都不碰。

## 6a. 契約

| 介面 | 寫 / 讀 | 格式與何時有效 | 缺、舊、壞的時候 | 誰寫得到 | 另一邊的讀者與它的測試 |
|---|---|---|---|---|---|
| C1 映像 SBOM | 產生器寫；R18、Batman-P grype、客戶讀 | CycloneDX 1.6，§3.2 | 缺 → rc 2；不同 → R18 拒；grype 讀不了 → 報告紅 | CI（R-a） | R18：RS-R18a–e；grype：T-CVE1；schema：T-G5 |
| C2 產生器的命令列與 rc | CI、R18、預檢呼叫 | §3.1 | rc ≠ 0 → 紅 / 拒 | Batman PR | T-G3、T-G4、T-G7 |
| C3 opkg 的 `status`、`control`、`list` | 建置寫；產生器讀 | Debian control 格式（bytes → UTF-8） | §3.3 第 1、2、4 條 | 建置 | T-G1、T-G3 |
| C4 Go buildinfo | Go 工具鏈寫 | Go 1.18 以後的格式 | rc 1 | 建置 | T-CI2 |
| C5 boot.img 內的檔 | `boot-img-405.sh` 寫 | FAT；每個檔都要分類 | rc 1 / 2 | 建置 | T-G1、T-G3 |
| C6 戳記 | `stamp-batman-build.sh` 寫 | `KEY=value` | rc 1 | 建置 | T-G3 |
| C7 R18 與預檢的訊息 | `release_sign.py` 寫；擁有者讀 | 一行，`repr` 過；第一個不同的 bom-ref | — | — | RS-R18、RS-SELF |
| C8 OTS 的 tar | `ots-images` 寫；節點 `docker load`、`payload-run` 讀 | docker-archive，`RepoTags` = `profile.yaml` 的 `ref` | 標籤不對 → 節點找不到映像 → T-OTS2 在 CI 先擋 | main 的 dispatch run（證明）；PR 不證明 | T-OTS2（`docker load` + inspect） |
| C9 `manifest.sha256` | `ots-images` 寫；燒卡、firstload 讀 | `<64 hex><兩個空白><檔名>`，每個 tar 一行 | 帶路徑或 `*` → firstload 判 UNVERIFIED → T-OTS2 用同一行 awk 先擋 | 同上 | T-OTS2、T-O2a |
| C10 容器 SBOM | syft 加改寫；Batman-P、人讀 | CycloneDX | 缺 → 報告紅 | 同上 | T-CVE1、T-S1 |
| C11 Batman-P 報告的輸入 | GitHub API；報告讀 | 只收 main、dispatch、指定的 workflow | 不符 → 跳過並紅 | GitHub | T-CVE3 |
| C12 旁路 `P6_UNVERIFIED` | 燒卡的人設定 | 只在非 `rel` 有效 | `rel` + 旁路 → 拒絕燒卡 | 本機 | T-O2b |

**既有介面的改變**：
- `FILES`：讀者是 `release_sign.py` 與 `rs_fixture.py`。
- `release-build.yml` 的清單：讀者是擁有者；R7 的 `MEMBERS` 不變。
- `profile.yaml` 多了 `digest`：讀者見 A11 → T-OTS4。
- `build-ab-image.sh` 多一道檢查：讀者是燒卡的人。

## 6b. 指令 × 欄位

| 寫入者 | 欄位 | 秘密？ | 來自網路？ | 可退回？ |
|---|---|---|---|---|
| `image_sbom.py` | SBOM 的全部欄位 | 否（不寫檔案內容） | 否 | 重跑就重寫 |
| `release_sign.py` | 紀錄裡的雜湊 | 否 | 否 | 只附加 |
| `ots-images.yml` | tar、manifest、容器 SBOM | 否 | 是（這正是要記錄的） | 重建 |
| `cve-report.yml` | 報告 | 漏洞清單不公開（O4） | 是（grype 的資料庫） | 每天重寫 |
| `build-ab-image.sh` | p6 的內容；`UNVERIFIED` | 否 | 驗證時連 GitHub | 重燒 |
| PR | `profile.yaml` 的 `digest` | 否 | — | git |

## 6c. 功能 × 功能

| A | B | 交互 |
|---|---|---|
| R18 | R6、R8 | R18 只用 R6 驗過的檔、R8 驗過的 pin，所以排在它們之後 |
| R18 | R11 的 release-key gate（部分拆） | 兩者都在簽章電腦上用 unsquashfs；版本檢查共用 |
| 預檢 | R18 | R18 第一步就是預檢 |
| SBOM 兩次比對 | `boot.img` 兩次比對 | SBOM 在 `boot.img` 驗過之後才產生 |
| bench 映像 | SBOM | lab 公鑰不是軟體元件，不列；`rel` 由 release-key gate 擋 |
| O2 驗證 | firstload 的 manifest 檢查 | O2 讓 manifest 完整，firstload 就不會走 UNVERIFIED |
| O2 旁路 | `rel` 卡 | 互斥 |
| Batman-P 報告 | 發版 | 獨立 |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`（v4.10）。**本單不新增節點狀態，不新增轉換，也不改任何節點程式。** 改變的只有 p6 預載 tar 的來源與檢查（O2），節點在下面幾個地方會讀到這些 tar：

| 節點狀態 / 轉換 | 本單做什麼 | 擁有者看到什麼 |
|---|---|---|
| 未上電 → 開機中（初始） | 不適用 | 不變 |
| **T2（M1 → F1，第一次開機）**：firstload 載入 p6 的 tar | tar 和 manifest 都是 CI 證明過的、帶正確標籤（T-OTS2）；每個 tar 都有 manifest 的那一列 → 不會 UNVERIFIED | OTS 照常起來；log 裡沒有 UNVERIFIED |
| F1 未認領、F3 已認領、F4 成員 | 不適用 | 不變 |
| F5（各原因） | 不適用 | 不變 |
| **T8（恢復出廠，保留預載的容器映像）**、F6 | 不改。T8 保留的是第一次開機時已經載入的映像，就是 T2 驗過的那些 | 不變 |
| **S-p6（p6 壞了）** | 不改：firstload 照既有規則不載入 | 不變 |
| 試用槽（S-slot）、S-ota | 不適用：更新包內容不變 | 不變 |
| S-bench | bench 卡可以用旁路；p6 會有 `UNVERIFIED` 標記 | 燒卡時有警告 |

## 6e. DFD 與信任邊界

沿用 `255-threat-model.md` 的編號。

- **B14 的上游（F14 不變，節點那一側沒有改）**：F-108a，CI → 擁有者電腦，多一個檔（和 F-405e 同一條路）；**F-108a′**，簽章電腦上的 R18 解析被簽的映像（C 解析器 → 殘餘 S-b）。
- **F-108b**：擁有者 → Batman-P（只存紀錄裡有雜湊的那份 SBOM；O1）。
- **F-108c**：Batman-P 的 `cve-report` → GitHub API（兩個公開 repo，main 的 dispatch run）→ grype 資料庫。這是新的邊界：**公開 repo 的產物進入私有 repo 的 workflow**。只讀，沒有寫入權，也拿不到 secret 以外的東西。那把唯讀的 token 是唯一的 secret。
- **F-108d**：Docker Hub、PyPI、apt → `ots-images` 的 build job → attest job（只在 main 的 dispatch run）→ 燒卡（B9，O2 驗證）→ p6 → 節點的 firstload（T2）。
- **B9**：燒卡時由機器檢查 tar 的出處（O2）；旁路只用在非 `rel` 的卡。
- 沒有新的節點入口，也沒有用 `workflow_run`。

## 6f. STRIDE

| 元件 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| 映像 SBOM（F-108a） | 冒充：R2–R6 擋 | 下載後被改：R6 擋。建置裡漏列：R18 擋。連 rootfs 一起被改：R-a 殘餘 | 雜湊進紀錄 | 公開 repo 的產物 5 天內可讀；O1 不主動發布 | 產生器失敗 → 出不了版（刻意的） | 不被節點執行 |
| R18 在簽章電腦上解析（F-108a′） | — | 惡意的 squashfs：版本 ≥ 4.5.1、先列表再檢查、只抽一般檔、大小上限 | 拒簽訊息 | 不印檔案內容 | 塞滿磁碟：大小上限 | **unsquashfs 或 mtools 的未知漏洞 → 簽章電腦被攻破：殘餘 S-b（O5）** |
| Batman-P 報告（F-108c） | 冒充 run：逐欄比 repo、branch、event、workflow | 假的資料庫：⚠️ grype 驗資料庫的簽章，實作時確認 | workflow 紀錄 | 漏洞清單只在私有 repo（O4）；token 唯讀，只能讀兩個公開 repo 的 Actions | 資料庫下不到 → 紅 | 權限只有 `contents`、`actions` 的 read |
| OTS build / attest（F-108d） | 上游換內容：digest 擋 | pip 的傳遞依賴沒釘：SBOM 記下實際裝了什麼 | 來源證明 | 無秘密 | Docker Hub 拒絕或限流 → 紅 | build job 沒有 `id-token`；只有 main 的 dispatch 才證明 |
| 燒卡（B9，O2） | 假的 tar：`gh attestation verify` 擋 | tar 和 manifest 一起被換：兩者都要通過驗證 | 燒卡時印出驗了什麼 | 無秘密 | 驗不過 → 不燒 | 旁路只用在非 `rel` |

## 7. 機制狀態機與閉環檢查

這個機制的狀態，指的是一次發版的產物停在哪裡；不是節點的狀態。

存的值：
- CI 產物（5 天）；
- 來源證明（永久）；
- 簽章紀錄（只附加）；
- Batman-P 裡存的 SBOM；
- 擁有者電腦上預檢的結果（不存，每次跑）。

產生器本身沒有狀態：它是一次性的步驟（流程見 §9）。圖：[`108-sbom-states.svg`](108-sbom-states.svg)（黑色是 #405 已有的，藍色是本單新增的）。

**狀態**
- **P0 初始**：還沒建置，相當於「未上電」。
- **P1 建好**：有六個檔和來源證明。
- **P2 過期**：產物已被刪除。
- **P3 已簽**：紀錄裡有雜湊，Batman-P 存了那份 SBOM。

**轉換**

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| P0 | [建置成功，且 runner 與 ubuntu 容器兩次相同、Go 集合與內容都相同、預檢 fixture 相同] / 上傳、做來源證明 | P1 |
| P0 | [任一項不同，或產生器 rc ≠ 0] / 紅，不上傳 | P0 |
| P1 | [5 天過去] / 刪產物 | P2 |
| P1 | [預檢過，R1–R18 全過，擁有者確認] / 簽章、寫紀錄、存 SBOM | P3 |
| P1 | [預檢不過（環境）] / rc 2，什麼都不寫 | P1 |
| P1 | [R18 不同（說謊或環境）] / 拒簽，印出第一個不同的 bom-ref | P1 |
| P2 | [要簽] / rc 2 | P2 |
| P2 | [重建] / 新的一份 | P1 |
| P3 | — | 終點 |

**迴圈與上限**

| 迴圈 | 靠什麼停 | 上限 |
|---|---|---|
| P0 → P0 | 人修 PR | 人 |
| P1 → P1（預檢不過） | 要人修好簽章電腦的環境（工具版本），不必重建；預檢可以在簽章日之前跑 | 人 |
| P1 → P1（R18 不同） | 人看第一個不同的 bom-ref：是環境的差異，就和上一列一樣處理（預檢應該先抓到）；是內容不同，就判定 CI 產物不可信、不簽。**跨環境的差異，最早在 CI 的 ubuntu 容器那一步就會發現；萬一漏掉，就在 P1 的預檢發現。** v1 寫的「T-CI1 在 P0 就擋住」只對單一環境成立，已更正 | 人 |
| P1 → P2 → 重建 → P1 | 每次都要人觸發 | 人 |

**死路**：P2，出路是重建。

**這一輪找到的問題**：
1. 一般使用者整棵拆一定 rc 2（實測）→ 改成只抽一般檔。
2. 跨環境的差異 → 加上 ubuntu 容器比對與預檢。
3. 舊版 `release-sign` 不驗 SBOM（S-a）→ 用「只存紀錄裡有雜湊的那份」關掉。

## 8. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這個狀態持續期間它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| P0（產生器失敗） | firmware 的 PR 建置 | 紅 | rc 1 的原因（一行一條） | 修好 | T-G3 |
| P0 | #534 停擺偵測 | main 上建置失敗 → 照既有規則通知 | 既有 | 同上 | 既有 |
| P1 | Batman-P 報告 | 只處理 `release-build` 的 dispatch run；PR 的不處理 | 每天一份報告 | — | T-CVE1、T-CVE3 |
| P1（預檢不過） | `release-sign` | rc 2，不簽 | 「這台電腦的環境和 CI 不同」，以及第一個不同的 bom-ref | 修好工具 | RS-SELF2 |
| P1（R18 拒） | `release-sign` | 拒簽，什麼都不寫 | `R18: …` | 人決定 | RS-R18d |
| P2 | `release-sign` | rc 2 | 那一行 | 重建 | RS-R18b |
| P3 | Batman-P 報告 | 每天重掃最新的那一份 | 新的 CVE 出現在報告裡 | — | T-CVE1 |
| 任一狀態 | 節點 | 什麼都不做 | 不變 | — | R7 不變（RS 既有） |
| `ots-images` 紅 | 燒卡 | 用上一份（main 的 dispatch run） | workflow 紅 | 修好 | T-OTS3 |
| O2 驗不過 | 燒卡的人 | 不燒 | 哪個檔、哪一項不過 | 換用正確的那一份 | T-O2a |

## 9. 中斷表

**產生器**：
1. 開暫存資料夾；
2. `-lls` 列表、檢查；
3. `-ef` 只抽一般檔、核對；
4. `mcopy` 取出 boot.img 裡的檔；
5. 在記憶體裡組 SBOM；
6. 一次寫到 stdout；
7. 改權限、刪暫存資料夾。

| 中斷在 | 留下什麼 | 下一次怎麼辦 |
|---|---|---|
| 斷電 | 暫存資料夾（WSL 的 `/tmp` 不一定會清）；stdout 若導到檔案，可能只有一半 | 隨機的名字不會撞到；CI 每次是新的 runner；R18 在記憶體裡比，不寫檔 |
| 1–5 之間收到 TERM、INT、HUP，或發生例外 | 子程序（unsquashfs、mcopy）；暫存資料夾。**沒有掛載**（mtools 不掛載）、**沒有鎖** | 訊號處理：先送 TERM 給子程序並等它結束，再在 `finally` 改權限、刪資料夾，然後 rc 1 |
| 6，收到 PIPE（讀的人先走了） | 只有一半的輸出 | rc ≠ 0；比對會不同，不會被當成成功 |
| 7 之前 | 暫存資料夾 | 同上 |

**`ots-images` 的 attest job**：下載 → 檢查 → 做來源證明 → 上傳。如果做完證明、還沒上傳就中斷：證明已經存在，但產物沒有 → 燒卡拿不到這一份，就用上一份。

**燒卡（O2）**：驗證 → 掛載 p6 → 複製 → 卸載。驗證在掛載之前，所以驗證時中斷不會留下任何東西。複製時中斷，就照 `build-ab-image.sh` 既有的清理（loop 裝置、掛載點）處理。

## 10. 跨元件對話（階梯圖）

檔案：[`108-ladders.mmd`](108-ladders.mmd)。

**L8：CI → GitHub → 擁有者電腦（R18；B14 的上游）**

線上的限制：
- 產物保留 5 天（`build-firmware.yml:359`）；
- 一次證明最多 1024 個 subject（`actions/attest`）；
- R18 只認 R8 驗過的 pin；
- unsquashfs ≥ 4.5.1；
- 大小上限 900 MB（§3.1）。

畫出來的情況：
- 成功；
- 預檢不過（環境）→ rc 2；
- 產物過期，沒有回應 → rc 2；
- 對話中途重開：run 被取消，或簽章電腦在 R18 執行時重開 → 什麼都沒寫；
- R18 拒絕；
- 另一邊惡意、但格式正確：
  - 漏列套件 → R18 擋；
  - 檔案被換 → R6 擋；
  - 一個做壞的 squashfs（`..`、重複名稱、超大）→ 列表檢查擋；
  - unsquashfs 的未知漏洞 → 殘餘 S-b；
  - rootfs 和 SBOM 一起被換 → R-a。

結束時：R 以為「這份 SBOM 是釘選的產生器對這次 run 的 rootfs 產生的」，實際上能證明的也就到這裡。

**L9：Batman-P 報告 → GitHub API → grype 資料庫**

畫出來的情況：
- 不回應（資料庫或 API）；
- 拒絕（run 不是 main 的 dispatch → 跳過並紅）；
- 中途重開（沒有報告，下一次重來）；
- 惡意的產物（大小上限、只把它當資料讀）；
- 惡意的資料庫（報告錯了，只影響人的判斷）。

結束時：擁有者可能以為「沒有 CVE 就代表乾淨」，實際上這只是某個時間點的快照，而且掃不到的那些不代表沒有漏洞。

**L10：`ots-images`（build → attest）→ 燒卡（B9，O2）→ p6 → 節點 T2 的 firstload**

畫出來的情況：
- Docker Hub 不回應或拒絕；
- digest 不同；
- build 或 attest 中途重開；
- 敵意的上游，發生在我們升級時釘進新 digest 的那次 → 殘餘；
- 燒卡時另一邊惡意（假的 tar 或 manifest）→ `gh attestation verify` 擋；
- 旁路用在 `rel` → 拒絕燒卡。

結束時：燒卡的人以為 tar 是 CI 的那一份，實際上機器已經驗過了（O2）。節點以為 manifest 是完整的，實際上燒卡時確實完整；燒好之後再放進去的 tar，仍會是 UNVERIFIED（S-c）。

## 11. 安全

**資產**
- SBOM 這句話的完整性；
- 發版的可用性；
- **擁有者的簽章電腦**（R18 在上面解析被簽的資料）；
- 漏洞清單的機密性（O4）；
- 燒卡進 p6 的容器映像的完整性（O2）；
- Batman-P 的唯讀 token。

**攻擊面的變化**
1. R18 的輸入是被簽的 squashfs 與 boot.img，由 **C 寫的 unsquashfs 與 mtools** 解析，Python 只處理抽出來的一般檔。驗證方式：版本檢查、列表檢查、只抽一般檔、大小上限、核對。這比 R11 既有的部分拆（兩個路徑）擴大很多。
2. Batman-P 報告的輸入是公開 repo 的產物：只收 main 的 dispatch run，大小有上限，只當作資料讀。
3. `ots-images` 從外部拉映像：用 digest 釘住；只有 main 的 dispatch run 才做證明。
4. 燒卡的輸入是 `P6_PAYLOAD`：用來源證明驗。

**特權**
- CI 以 runner 的使用者執行；`ots-images` 的 build job 沒有 `id-token`。
- 簽章電腦上以擁有者自己的使用者執行，不用 sudo。因為只抽一般檔，不需要 root。
- 燒卡要 root 才能掛載，驗證則以呼叫者的身分執行。

**秘密**
- Batman-P 有一把唯讀 token（也可能不需要，⚠️），一年換一次，不會進 log。
- SBOM 不含秘密（T-S1）。

**失敗方式**
- 產生器、R18、O2 都是 **fail-closed**。
- 報告不擋（D3）。
- O2 的旁路只開給非 `rel` 的卡。

**逐一看 actor**
- **遠端攻擊者**：沒有新的入口。他能動的是上游（Docker Hub、PyPI），見「供應鏈」。
- **本機無特權程序**：
  - 在節點上：本單不在節點上執行任何東西。
  - 在簽章電腦上：暫存資料夾的權限是 0700、名字隨機。
  - 在燒卡電腦上：他可以改 `P6_PAYLOAD`，但會被 O2 擋。
- **被攻破的元件**：
  - CI 建置：R-a，而且**經由 R18 會碰到簽章電腦**，即殘餘 S-b；
  - grype 或它的資料庫：只影響報告；
  - Docker Hub 的映像：digest 擋得住換內容，擋不住我們升級時釘進壞的版本。
- **實體取得**：不適用。SBOM 不在節點上；拿到卡的人本來就讀得到裡面的版本。
- **供應鏈**：這就是本單的主題。SBOM 讓我們知道裝了什麼，但它不能防止被植入（那是 #73、#151 的事）。
- **我們自己的錯**：
  - 漏列：§3.3 第 2、4、5 條，以及 T-CI2 的集合比對；
  - 環境不同：ubuntu 容器比對與預檢；
  - 把漏洞清單公開：O4；
  - 拿 PR 的 tar 去燒卡：O2 要求 `--source-ref refs/heads/main`。

**殘餘（寫進 `255-threat-model.md` §10 第 20 條）**
- **S-b**：unsquashfs 或 mtools 的未知漏洞，加上一個被竄改的 run，可能攻破簽章電腦。也就是 R-a 擴大到 R-d。由 #514（專用、不上網的簽章機器）緩解，**O5 交擁有者決定**。
- **S-c**：燒卡之後再用其他方式放進 p6 的 tar，在節點上會被當成 UNVERIFIED 照樣載入。由 #151 處理。
- **S-d**：屬於某個套件的檔，可能在安裝之後被建置換掉，SBOM 照套件版本列出（Known Unknown）。由 #73（rootfs 可重現）處理。

**負向測試**（每一條都先在今天的系統上記下負對照）
- **RS-R18d**：SBOM 少一個套件 → 拒簽。負對照：把 r18 從 `CHECKS` 拿掉 → 簽了。
- **T-G3**：§3.3 的八條，各一例 → rc 1。
- **T-SEC1**：構造的 ELF，buildinfo 長度越界、varint 溢位 → rc 1。
- **T-SEC2**：構造的 squashfs：
  - (a) 有 `..` 或重複名稱加符號連結 → rc 1，暫存資料夾外面沒有多出任何檔；
  - (b) 一個 10 GB 的稀疏檔 → rc 1，磁碟用量不變；
  - (c) 一個權限 0500 的資料夾 → 結束後暫存資料夾不在了；
  - (d) 假造 `unsquashfs -version` 的輸出為 4.5 → rc 2；
  - (e) 含字元裝置 → 只抽一般檔，rc 0。
- **T-S1**：映像與三份容器的 SBOM 裡，沒有 `ssh-ed25519`、`ssh-rsa`、`BEGIN`。
- **T-CVE3**：拿一個 PR 的 run id → 報告拒絕處理。
- **T-O2a**：一個不是 CI 產出的 tar → 不燒。
- **T-O2b**：`rel` 的卡設了旁路 → 不燒。
- **T-OTS5**：PR 的 run → 沒有來源證明。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | **不改**：不改節點的狀態、轉換或程式。T2 讀到的 p6 tar 有了 CI 的出處，但這是燒卡端的事，不是節點的行為（§6d） |
| 威脅模型 `255-threat-model.md` | 加上：F14 的上游多一個檔與 F-108a′（簽章電腦上的解析）；新的流 F-108b、F-108c、F-108d；新的邊界「公開 repo 的產物 → 私有 repo 的 workflow」；B9 加上 O2 的燒卡驗證與旁路；§10 第 20 條加上 S-b、S-c、S-d，以及 S-a 已關掉；R39 加上「客戶可以用 `image_sbom.py` 從更新包重跑」 |
| 安全架構 `security-architecture.md` | 改：§16 actor 表「供應鏈」那一列改成「SBOM（#108：映像與 OTS 容器；CVE 報告在私有 repo；燒卡驗容器出處）」。金鑰表加一行：Batman-P 的唯讀 token（若需要）。不變量不改 |
| 階梯圖 | `108-ladders.mmd`（L8–L10）；`405-ladders.mmd` 的 L5 加一行指過去 |
| `405-signed-boot-design-v3.md` §2.7、`405-trace.md` §12 | 第六個檔、R18、預檢、R11 的 lint（和實作 PR 一起改，因為 #405 還沒合併） |
| `159-flash-and-go-ots.md` | 寫上 O2 的燒卡驗證，以及 manifest 的格式 |

**何時更新**：設計凍結時，在同一個 PR 裡把上表中 repo 內的每一份都改好。`lifecycle-states.md` 不改。

## 13. 測試（追溯表的雛形）

**fixture**：`tests/108/` 放一個建 fixture 的腳本，用 `mksquashfs` 與 mtools 產生縮小版的 rootfs 與 boot.img：
- opkg 的 `status`、`control`、`list`；
- `kernel` 和一個擁有 Go 程式的套件；
- 一個構造的最小 Go ELF（buildinfo 是 Go 1.18 以後的格式）；
- 一個字元裝置；
- `kernel8.img` 裡有 `Linux version`；
- 三份 `start4*.elf` 裡有 `VC_BUILD_ID_VERSION`。

另外附上它的期望 SBOM，這就是預檢用的那一份。RS 的 `rs_fixture.py` 也用這個 fixture，並且把產生器 commit 進合成的 Batman pin。

| 列 | 證明什麼 | 測試 | 負對照（今天的系統） |
|---|---|---|---|
| T-G1 | 真的 rootfs：581 個套件、16 個 Go 程式、GPU 韌體、kernel、boot 各類都在 | firmware CI | 產生器還不存在 |
| T-G2 | 換時區、locale、暫存資料夾 → 結果相同 | fixture | — |
| T-G3 | §3.3 的八條，各一例 → rc 1 | fixture 的變體 | 第 2、4 條是 v1 設計下會 rc 0 的情況 |
| T-G4 | rc 2：沒有檔、不是 squashfs、版本太舊、mtools 失敗 | fixture | — |
| T-G5 | CycloneDX 1.6 schema 通過 | Batman `ci.yml`，用附上的 schema 檔 | — |
| T-G7 | TERM 收到時，子程序被收掉、暫存資料夾被刪；收到 PIPE 時 rc ≠ 0 | 單元測試 | — |
| T-CI1 | runner 與 `ubuntu:24.04` 兩次比對真的擋得住：注入一個非決定性 → 紅 | firmware PR 一次 | — |
| T-CI2 | `go version <dir>` 列出的集合 = 產生器的；`-m` 輸出逐行相同 | firmware CI | 把 buildinfo 移到非對齊位置的 fixture → 紅 |
| T-CI3 | 預檢 fixture 的結果 = 期望檔 | firmware CI 與 Batman CI | — |
| RS-SELF1、2 | 預檢相同 → 過；期望檔改一個位元組 → rc 2 | RS | — |
| RS-R18a–e | 正確 → 過；缺檔 → rc 2；同一次 run 但 SBOM 不是由這份 rootfs 產生 → 拒；少一個套件 → 拒；舊版的紀錄裡沒有 SBOM 雜湊 → 不存 | RS | 把 r18 拿掉 → R18d 簽了 |
| RS-L1 | R11 的 lint：少了 `sbom.cdx.json` → 拒 | RS | — |
| T-CVE1 | grype 讀得進；CPE、`pkg:golang` 都有比對到；掃不到的數量有列出 | 第一次執行；數字記到 #108 | — |
| T-CVE2 | 資料庫下不到 → 紅 | 給一個錯的資料庫網址 | — |
| T-CVE3 | PR 的 run id → 拒絕處理 | 手動觸發一次 | — |
| T-OTS1 | 拉到的 digest = `profile.yaml`；SBOM 的雜湊 = tar | `ots-images` | — |
| T-OTS2 | `docker load` 之後，每個 IMAGE 都 inspect 得到；firstload 的 awk 取得到每個雜湊 | `ots-images` build job | manifest 帶路徑 → 紅；拿掉標籤 → 紅 |
| T-OTS3 | digest 錯 → 紅，不產任何檔 | PR 一次 | — |
| T-OTS4 | 加了 `digest` 之後，`ots.manifest` 與各讀者的輸出逐位元組不變 | `payload-manifest-sync` | — |
| T-OTS5 | PR 的 run → 沒有來源證明 | PR 一次 | — |
| T-O2a–c | 不是 CI 產出的 tar → 不燒；`rel` 加旁路 → 不燒；以 `sudo -u` 驗證能成功 | 燒卡腳本的測試（loop 裝置，WSL） | 今天什麼都不驗 |
| T-S1、T-SEC1、T-SEC2 | §11 | 單元測試、fixture | — |

## 14. 要擁有者決定的

- **O5**：接受殘餘 S-b（unsquashfs 或 mtools 的未知漏洞，加上被竄改的建置，可能攻破簽章電腦）到 #514（專用簽章機器）完成為止嗎？
  - 不接受的話，選項有兩個：
    - R18 改在 namespace 隔離裡執行（`unshare -rn`，⚠️ WSL 能不能用要實測）；
    - R18 改在一台用完就丟的 VM 或容器裡執行。
  - 背景：R11 的 release-key gate 已經在同一台電腦上用 unsquashfs 拆兩個路徑，這個風險今天就有，只是範圍比較小。

## 15. 不在本單

- App 的 SBOM（在 #108 記一行）。
- CVE 門檻、VEX。
- #151（節點上驗容器映像的簽章，也會處理 S-c）。
- #73（rootfs 可重現，處理 R-a 與 S-d）。
