# #108 映像與容器的 SBOM：設計 v1（送審稿）

2026-12-14。需求：#108 的「簽章與 SBOM」那一列，以及 #73 的第 4 關（SBOM 與 CVE、作為發版附件）。本單只動建置、發版工具與 CI，**節點上的程式一行都不改**。
既有做法調查：[`108-prior-art.md`](108-prior-art.md)。狀態圖：[`108-sbom-states.svg`](108-sbom-states.svg)。階梯圖：[`108-ladders.mmd`](108-ladders.mmd)。

擁有者的決定（都是 2026-12-14，記在 #108）：
- **D1 範圍**：OpenWrt 套件層，加上 Go 程式內含的模組（`go version -m` 那一層的資料）；後來補上：**boot.img 裡的 GPU 韌體**與 **Go 標準函式庫**也要列。
- **D2 信任鏈**：SBOM 是發版的**第六個**由來源證明涵蓋的檔；`release-sign` 驗它存在、雜湊對得上；**節點端不改**（不進簽章 manifest）。
- **D3 CVE**：這一輪只出報告、不擋；先量基準，門檻與 VEX 下一步再定。
- **D4 產生器自己寫**（見 §1a 的對照與需求）。
- **D5 OTS 容器的 SBOM 也納入本單**：映像改由 CI 建，容器用 syft 產 SBOM、grype 出報告。

---

## 1. Prior art 與採用的結構

全文與來源見 [`108-prior-art.md`](108-prior-art.md)。**調查中沒有遇到專利文件**；沒有做專利檢索，是否可自由實施由擁有者（與法務）判斷。本設計用到的都是公開標準與開源工具的一般做法。

採用的結構：
- **格式：CycloneDX 1.6 JSON**。1.7 已正式，但掃描器與驗證工具對 1.6 的支援較完整（⚠️ 實作時用 grype 的實際版本驗）；CISA 2026 只要求「不要用已 deprecated 的版本」（prior-art A1、A3）。SPDX 不選：OpenWrt 與 GitHub `actions/attest` 的 SBOM 路徑都已支援 CycloneDX，且 grype 吃 CycloneDX 的 `cpe` 欄位（prior-art F2）。
- **欄位照 CISA 2026 最低要素**（prior-art A3）：SBOM 作者、格式名與版本、產生工具與版本、產生階段（`build` / `after build`）、時間戳；每個元件的名稱、版本（不知道就明寫 unknown）、生產者、識別碼（CPE 與 purl，有幾個列幾個）、雜湊（拿得到的才列，拿不到明寫）、授權；依賴關係。「明示不知道」照 NTIA 2021 的 Known Unknowns。
- **可重現**：照 Yocto（`uuid5` 推導 namespace、時間取 `SOURCE_DATE_EPOCH`）與 OpenWrt main `712ff7c`（序號由內容推導、JSON 排序 key）的做法（prior-art B2、B3）。不照 cyclonedx-maven 的「省略序號」，因為 `actions/attest` 的 SBOM 模式要求序號存在（prior-art E）。
- **Go 模組**：照 syft 的 Go cataloger 的 purl 規則（`pkg:golang/<path>@<version>`；`(devel)` 不帶版本；replace 用替換後的模組）（prior-art C3）。同一模組同一版本只列一次，多個程式各自在 `dependencies` 指向它（prior-art D2 的 (b)，CISA「有差異的實例才分開列」）。
- **OpenWrt 套件沒有正式 purl 型別**（prior-art F1）：只給 CPE（有 `CPE-ID` 的才有），另給 `pkg:generic/openwrt/<name>@<version>` 當作 bom-ref 與識別碼，**不用 `pkg:apk`**（會被當成 Alpine，prior-art F1、F3）。
- **掃描器：grype**（吃 CPE；trivy 不讀 `cpe`，掃不到 OpenWrt 套件，prior-art F3）。
- **容器：採用 syft**（Debian 與 Python 是它的主場；見 §1a）。

## 1a. 現成平台對照

| 平台 / 標準 | 提供什麼 | 我們需要而它沒有的 | 來源 |
|---|---|---|---|
| OpenWrt 24.10 內建（`package-metadata.pl imgcyclonedxsbom`） | 每個映像一份 CycloneDX 1.4：套件名、版本、授權、CPE | 讀建置時的 manifest，不是發出去的 rootfs（`pick-rootfs.sh` 記的陷阱：通用 rootfs 少設備套件）；`.packageinfo` 找不到的套件**默默跳過**（`scripts/package-metadata.pl` 的 `next if !$pkg`）；無依賴、無雜湊、無作者、無 Go 模組；序號隨機、時間是建置當下（`:646-658`）；要建置樹才跑得了，簽章電腦上不能重跑 | https://github.com/openwrt/openwrt/blob/openwrt-24.10/scripts/package-metadata.pl |
| OpenWrt main（`712ff7c`、`1b42ba6`、`9a7dadf`） | 可重現的序號與時間、SPDX 授權運算式、修掉漏列 | 上面除「可重現」以外的全部；沒有移植回 24.10 | https://github.com/openwrt/openwrt/commits/main/scripts/package-metadata.pl |
| syft（掃整個 rootfs 目錄） | Go 程式的模組、多數套件管理器 | 每次輸出都有新的隨機序號與時間；要從網址下載進 CI（發版路徑的 lint 禁止，`release_sign.py` R11）；簽章電腦要另裝；⚠️ 是否認得 opkg 的資料庫未確認 | https://github.com/anchore/syft |
| cyclonedx-gomod `bin` | 單一 Go 程式的模組 | 只有 Go；同樣注入隨機序號 | https://github.com/CycloneDX/cyclonedx-gomod |
| Yocto `create-spdx`、Buildroot `generate-cyclonedx` | 建置系統內建、可重現、含依賴 | 不是我們的建置系統；只取它們的做法 | prior-art B3、B4 |

**結論：韌體映像自建，容器採用 syft。**
- 映像的產生器自建，**照 Yocto / OpenWrt main 的模型**（內容推導序號、固定時間、排序輸出）。自建的理由是上表沒有一個同時滿足這五個需求：
  - **需求 Q1**：描述的是發出去、被簽的那個 `root.squashfs` 與 `boot.img` 本身；
  - **Q2**：簽章電腦能離線、不裝新工具重跑並逐位元組比對；
  - **Q3**：同樣的輸入永遠得到同一份；
  - **Q4**：資料不齊就失敗，不默默跳過；
  - **Q5**：含 Go 模組、Go 標準函式庫、GPU 韌體與依賴關係。
- **擁有者決定 2026-12-14：產生器自己寫**（照上面的需求；OpenWrt 內建的讀建置清單、無 Go、簽章端跑不了；syft 不可重現且要從網址抓）。
- 容器（D5）**採用 syft**。容器 SBOM 不要求簽章端重跑（它不在韌體的發版鏈上，§3.7），Q2 不適用；Q3 用後處理覆寫序號與時間達成（prior-art 影響 3）。

## 2. 今天是怎樣

- 韌體映像**沒有任何 SBOM**：`boards/ekh-bcm2711/batman-config.lock:821` 是 `# CONFIG_JSON_CYCLONEDX_SBOM is not set`；`build-firmware.yml` 沒有 SBOM 的步驟。
- Batman 的 `ci.yml:373-391` 用 grype 掃 **repo 的原始碼目錄**（`dir:.`），用 `anchore/sbom-action@v0` 出 repo 的 SBOM；`release-scan.yml:40-48` 在 tag 時同樣做。兩者都看不到映像與容器的內容。grype 用 `curl … install.sh` 安裝，沒有釘版本（`ci.yml:375`）。
- #45（已關）做的是 FTS 容器與 Python 依賴，不是 OTS、不是韌體。
- 發版（#405，**未合併**）：`release-build.yml` 對五個檔做來源證明（firmware#50 的 `release-build.yml:49-75`）；`release_sign.py` 的 `FILES` 是那五個（`scripts/lib/release_sign.py:60`，在 #555）。
- OTS：三個映像。`batman/ots:1.7.13-arm64` 在開發機上用 `deploy/ots/build-arm64.sh` 手動建（`FROM python:3.13` 沒釘 digest，`Dockerfile:15`；`pip install git+…@<SHA>`，`:29`，傳遞依賴沒釘）。`imresamu/postgis:18-3.6` 與 `rabbitmq:4.3.6` 從 Docker Hub 拉，只釘標籤（`deploy/ots/ots.manifest:12,25`；`profile.yaml:89` 寫「digest-pin before prod」）。映像的 tar 檔在燒卡時由人放進 p6 的 `apps/<tenant>/images/`，旁邊的 `manifest.sha256` 只防傳輸損壞（`scripts/build-ab-image.sh:213-225`；`159-flash-and-go-ots.md` §#159）。
- 實測（firmware#50 的 CI 產物，run 49188498680，rootfs `2.0.2-wsl.19+9f92db3.fw690343a`，2026-12-14 在 WSL 唯讀拆開）：
  - 581 個已安裝套件，581 個都有 control 檔，`status` 與 control 的版本 0 個不一致；欄位：License 536、CPE-ID 342、Depends 579、Source 581、Maintainer 293、URL 249、ABIVersion 61、Provides 84；
  - Depends 全部解得開（0 個無法解析），只有虛擬名 `ca-certs` 由兩個套件（`ca-bundle`、`ca-certificates`）同時提供；
  - rootfs 4554 個檔，只有 `/etc/batman-build`、`/etc/batman-patch-witness` 不屬於任何套件（另外是 opkg 自己的資料庫）；
  - 16 個 Go 程式，全是 go1.26.4，自己寫的 Python 解析器都解得出 buildinfo。主模組版本全是 `(devel)`；`/usr/bin/docker` 沒有模組資訊（0 個依賴、沒有 `mod` 行）；`mediamtx` 有 4 個 replace、`openmanetd` 1 個；
  - `boot.img` 內：`start4*.elf`、`fixup4*.dat`（GPU 韌體，`VC_BUILD_ID_VERSION: cd866525…(clean)`、`Aug 20 2025`）、`kernel8.img`（`Linux version 6.6.138`，與 rootfs 的 `kernel` 套件 `6.6.138~b2e7…-r1` 一致）、3 個 dtb、overlays、config 與 cmdline；
  - squashfs 的 `mkfs_time` 是 1750711236（2025-06-23，OpenWrt 樹的 `SOURCE_DATE_EPOCH`），不是建置日。

## 3. 設計

### 3.1 映像 SBOM 產生器：`scripts/lib/image_sbom.py`（Batman repo）

- 只用 Python 3 標準庫；外部只呼叫 `unsquashfs` 與 `mtools`（`mcopy`、`mdir`）——兩者 `release_sign.py` 本來就要（`release_sign.py:4`）。
- 介面：`image_sbom.py --rootfs root.squashfs --bootimg boot.img [--board B]` → stdout 寫 SBOM。rc 0 成功；rc 1 **資料不齊**（下面 §3.3 的任一條）；rc 2 **輸入讀不到**（檔不在、不是 squashfs、mtools 失敗）。rc 非 0 時 stdout 不寫任何東西（先寫進記憶體，最後一次輸出）。
- 位置：和 `release_sign.py` 同一個資料夾。firmware CI 從 `feeds/batman`（pin 的那個 commit）執行它；簽章端從 **第 1 列那個 firmware commit 的 feed pin**（R8 已驗在 Batman main 上）`git show` 出來執行，和 R11 讀 `check-boot-img-405.sh` 的方式一樣（`release_sign.py:250` 的 `file_at`）。
- 讀什麼：
  1. `unsquashfs -d <tmp> -no-xattrs` 拆整個 rootfs 到暫存資料夾（Go 程式要逐檔掃）；
  2. `usr/lib/opkg/status`：已安裝的集合（`Status` 含 `installed`）；
  3. `usr/lib/opkg/info/<pkg>.control`：每個套件的欄位；`<pkg>.list`：每個檔屬於哪個套件；
  4. `etc/batman-build`：映像的名字與版本（`BATMAN_BOARD`、`BATMAN_VERSION`、`BATMAN_BUILD_DATE`、兩個 commit）；
  5. 每個一般檔（不跟符號連結；`lstat` 判斷）：前 4 bytes 是 ELF 才讀，找 Go buildinfo（`\xff Go buildinf:`，16 byte 對齊；格式照 Go 原始碼 `src/debug/buildinfo/buildinfo.go`；只支援 Go 1.18+ 的內嵌字串格式，舊格式 → rc 1）；
  6. `boot.img`：`mdir` 列檔、`mcopy` 取出 `start4*.elf`、`kernel8.img`；讀 `VC_BUILD_ID_VERSION`、`VC_BUILD_ID_TIME`、`Linux version x.y.z`。

### 3.2 輸出：元件、識別碼、可重現

- `metadata`：
  - `component`：`type: firmware`，名字 `batman-<BATMAN_BOARD>`，版本 `BATMAN_VERSION`，`hashes`：`root.squashfs` 與 `boot.img` 各一個 SHA-256（兩個子元件，各帶自己的雜湊）；
  - `authors`：專案名（不放個人 email）；`tools`：`image_sbom.py` 與它所在的 Batman commit（由參數給，CI 與簽章端給同一個值：feed pin）；
  - `lifecycles`：`phase: post-build`；
  - `timestamp`：`BATMAN_BUILD_DATE` 的 `T00:00:00Z`（戳記在 rootfs 裡，同一個 rootfs 必然同一天；不用 `mkfs_time`，它是 2025-06-23，會誤導讀者）。
- 元件：
  - **每個已安裝的 opkg 套件一個**：`name`、`version`（原樣，含 `-rN`；另外照 OpenWrt 的規則給 CPE 用的上游版本）、`licenses`（`License` 欄位；能解析成 SPDX 運算式就用 `expression`，否則逐項 `license.name`；沒有就**明寫**屬性 `batman:license=unknown`）、`cpe`（`CPE-ID` + `:` + 上游版本；沒有 `CPE-ID` 就不給，並寫屬性 `batman:cpe=none`）、`purl`：`pkg:generic/openwrt/<name>@<version>?arch=<Architecture>`、`supplier`：`Maintainer`（沒有就 unknown）、屬性 `openwrt:source`=`Source`、`externalReferences` 的網站=`URL`；
  - `kernel`：再加 `hashes`=`kernel8.img` 的 SHA-256；並檢查 `boot.img` 裡 `Linux version` 的 x.y.z 等於套件版本的 x.y.z，**不等 → rc 1**；
  - **GPU 韌體**：一個元件 `raspberrypi-gpu-firmware`，`type: firmware`，版本 = `VC_BUILD_ID_VERSION` 的 40 hex，子元件是 `start4*.elf`、`fixup4*.dat` 各一（帶 SHA-256）；兩個 `VC_BUILD_ID_VERSION` 不一致 → rc 1；
  - **開機設定**（dtb、overlays、config、cmdline）：一個元件 `boot-configuration`，雜湊 = 整個 `boot.img` 的 SHA-256（不逐檔列：300 多個 overlay 沒有漏洞身分，列了只是噪音）；
  - **每個 Go 程式**：`type: application`，名字 = 路徑，版本 = 擁有它的 opkg 套件版本（主模組是 `(devel)`），`hashes`，屬性 `go:main=<主模組 path>`、`go:toolchain=<goX>`；
  - **Go 模組**：每個 `(path, version)` 一個，purl `pkg:golang/<path>@<version>`；replace → 用替換後的 path 與 version，屬性記原本的；
  - **Go 標準函式庫**：每個工具鏈版本一個 `pkg:golang/stdlib@<go 版本去掉 go 前綴>`（grype 的寫法）；
  - **沒有模組資訊的 Go 程式**（今天是 `docker`）：元件照列，加屬性 `batman:go-deps=unknown`。
- `dependencies`：
  - 映像 → 每個套件；
  - 套件 → `Depends` 解析出的套件（`ABIVersion` 與 `Provides` 都解；`a | b` 取第一個存在的；一個虛擬名對多個實體套件時**全部列**，今天只有 `ca-certs`）；
  - 套件 → 它擁有的 Go 程式；Go 程式 → 它的模組與 stdlib；
  - 映像 → GPU 韌體、開機設定、`kernel`。
- **可重現**：
  - JSON 用 `sort_keys=True`、`separators=(",", ":")`、`ensure_ascii=False`、結尾一個換行；
  - 每個陣列照 bom-ref 排序；
  - 不讀環境變數、時區、locale；不寫暫存路徑；
  - `serialNumber` = `urn:uuid:` + `uuid5(NAMESPACE_URL, "https://github.com/winson3QQ/Batman/sbom/" + sha256(去掉 serialNumber 的 canonical JSON))`；
  - `version: 1`。

### 3.3 完整性：哪些情況失敗（Q4）

rc 1（每一條印一行原因，stdout 空）：
1. `status` 裡的已安裝套件，有一個沒有 control 檔，或兩邊版本不同；
2. 已安裝套件數為 0，或元件數 ≠ 已安裝數 + 固定的額外元件；
3. `Depends` 有一項連 `Provides` 與 `ABIVersion` 都解不開；
4. Go 程式數為 0；或任一 Go 程式的 buildinfo 解析失敗（舊格式、長度越界、varint 溢位）；
5. 任一 Go 程式不屬於任何 opkg 套件；
6. `kernel8.img` 的版本與 `kernel` 套件不同；GPU 韌體讀不到 `VC_BUILD_ID_VERSION`，或兩份不同；
7. 戳記沒有 `BATMAN_VERSION`、`BATMAN_BOARD` 或 `BATMAN_BUILD_DATE`。

「不知道」不是失敗：沒有授權、沒有 CPE、沒有 Go 模組資訊，都照實寫成屬性，CVE 報告另外統計（§3.6）。

### 3.4 firmware CI：產生、兩次比對、自我測試

在 `build-firmware.yml` 的 A/B 更新包那一步、`ekh-bcm2711` 的分支裡，`boot-img-405.sh` 之後（`root.squashfs` 與 `bi1/boot.img` 都已在）：
1. 執行兩次（第二次用另一個暫存資料夾、`TZ=Asia/Taipei`、`LC_ALL=C.UTF-8`），兩份 `cmp`，不同 → 失敗；
2. 結果放進 `artifacts/ekh-bcm2711/sbom.cdx.json`，跟其他產物一起上傳；
3. **解析器自我測試**：用 CI 已有的建置樹 Go（`check-go-toolchain.sh` 用的那個，`staging_dir/hostpkg/lib/go-$V/bin/go`）對 rootfs 裡每個 Go 程式跑 `go version -m`，和 `image_sbom.py --go-selftest` 印出的同一格式**逐行**比對；不同 → 失敗；
4. 結構檢查：用 Batman repo 內**附上的** CycloneDX 1.6 JSON schema 檔驗（不從網址抓）；Python 的 `jsonschema` 套件不在 runner 上，就用產生器內建的最小檢查：必填欄位、bom-ref 唯一、每個 `dependsOn` 都指得到。完整的 schema 驗證放在 Batman 的 `ci.yml`，對 fixture 跑（§13）。

PR 建置與 `rel` 建置都跑，所以每次合併前就知道會不會出不了版。Pi 3（`ekh-bcm2710`）已不量產支援（擁有者 2026-12-12），不跑。

### 3.5 發版：第六個檔與 R18

- `release-build.yml` 的 attest job：檔名清單加 `sbom.cdx.json`，`[ -s ]` 檢查、`sha256sum`、`subject-path`、上傳，都從五個變六個。
- `release_sign.py`：
  - `FILES` 加 `sbom.cdx.json`，所以 R2–R6 自動涵蓋它（同一份來源證明、這次 run、雜湊）；
  - **新增 R18**：用 R8 驗過的 feed pin 取出 `image_sbom.py`，以這次下載、R6 驗過的 `root.squashfs` 與 `boot.img` 重跑，結果與下載的 `sbom.cdx.json` **逐位元組相同**，否則拒簽；
  - R11 的工作流 lint 加一條：`release-build.yml` 的 `subject-path` 含 `sbom.cdx.json`；
  - 簽章紀錄（擁有者電腦上的日誌與私有 repo）多記 SBOM 的 SHA-256。
- 節點端不改（D2）：簽章 manifest 不含 SBOM。客戶要驗「這份 SBOM 描述這個映像」，有兩條路：用來源證明驗它是同一次 run 的產物；或自己用 `image_sbom.py` 從映像重跑（R39 的「客戶怎麼驗他跑的是什麼」）。
- 發布：擁有者簽完後，把 SBOM 放在 Batman-P 的私有 release 紀錄裡；**公開與否是擁有者的決定**（§14 的 O1）。

### 3.6 映像的 CVE 報告（D3：不擋）

- 新 workflow：firmware 的 `.github/workflows/image-cve-report.yml`。
  - 觸發：`workflow_dispatch`（輸入：run id），以及 `workflow_run`（`release-build` 與 PR 建置完成後）。
  - 它**不在發版路徑上**：不寫任何發版產物，不被 `release-build.yml` 呼叫。所以它可以下載 grype 與漏洞資料庫，不違反 R11 lint 的「不從網址抓」。
- 做法：
  - 下載那次 run 的 `sbom.cdx.json`；
  - grype 釘版本，以 release 檔的 SHA-256 驗過才執行，不用 `curl | sh`；
  - `grype sbom:sbom.cdx.json -o json`、`-o table`，報告上傳，保留 90 天；
  - job summary 寫：元件數、有 CPE / purl 的數、**沒有任何識別碼而掃不到的數**（明列，不算乾淨）、依嚴重度的漏洞數。
- 失敗條件：
  - grype 本身失敗、資料庫下載不到；
  - SBOM 讀進去元件數為 0；
  - 有識別碼的元件 grype 全部比對不到。

  以上任何一個，這個 workflow 是紅的。**漏洞數多少都不讓它紅**。
- 基準：第一次在 main 上跑出來的數字記進 #108，下一步才定門檻與 VEX 格式（grype 吃 OpenVEX 與 CSAF，不吃 CycloneDX VEX，prior-art F2、影響 5）。

### 3.7 OTS 容器（D5）

- 新 workflow：Batman 的 `.github/workflows/ots-images.yml`。
  - 觸發：`deploy/ots/**` 變動的 PR、`workflow_dispatch`。
  - 在 `ubuntu-24.04-arm` 上原生建 arm64，不用 qemu。⚠️ 公開 repo 可以用 arm64 代管 runner；Batman 是公開的；要第一次跑時確認。
- 釘選：
  - 新檔 `deploy/ots/images.lock`，每行一個映像：名字、標籤、**arm64 的 digest**；
  - `Dockerfile` 的 `FROM python:3.13@sha256:<digest>`；
  - `ots.manifest` 的標籤不變（節點靠標籤找映像），lock 是建置用的。
- 產出：
  - 三個 `docker-archive` tar（`batman/ots` 自己建；postgis、rabbitmq 照 digest 拉再存）；
  - `manifest.sha256`，就是 p6 用的那個格式；
  - 每個 tar 一份 `<name>.cdx.json`（syft 釘版本、以 SHA-256 驗；輸入是 tar 檔本身；輸出後處理：序號照 §3.2 的方式由內容推導；時間 = 映像 config 的 `created`）；
  - 每個 tar 一份 grype 報告（只報告）；
  - 對 tar、`manifest.sha256`、SBOM 做來源證明。
- 燒卡端：`build-ab-image.sh` 的 `P6_PAYLOAD` 今天由人準備。**要不要在燒卡時驗 tar 是 CI 那份（來源證明）是擁有者的決定**（§14 的 O2）；本設計至少做到：`ots-images.yml` 產出的 `manifest.sha256` 可直接當 p6 的那一份，SBOM 用 tar 的 SHA-256 綁住它描述的 tar。
- 不做：容器在節點上的簽章驗證（那是 #151）；`rabbitmq` 與 `postgis` 的上游可重現性。

### 3.8 不做的

- 節點端任何改動；把 SBOM 寫進簽章 manifest（D2）。
- CVE 擋關、VEX（D3，下一步）。
- App（Flutter / Gradle）的 SBOM：不在本單範圍（擁有者 2026-12-14 的問答裡列為「不在清單裡」）；在 #108 記一行延伸想法。
- 核心逐驅動的 SBOM、C 套件內嵌的函式庫：只到套件層，以 kernel.config 與 VEX 處理誤報（下一步）。
- BSI TR-03183-2 的符合宣稱：沒讀到原文（prior-art A6 ⚠️）。

## 4. 生命週期

本單沒有在節點上跑的元件。下表是建置與發版這條路；節點的路徑都寫「不適用」與理由。

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 首次（install / first run）：第一次 `rel` 建置 | 沒有 SBOM | 建出六個檔；R18 重跑相同 | T-CI1、RS-R18a |
| 啟動（start）：每次 PR / 分支建置 | 沒有 | 產生兩次比對、Go 自我測試；不一致 → 建置紅 | T-CI1、T-CI2 |
| 停止 / clean stop | 不適用：產生器是一次性的指令，沒有常駐的東西 | 同左 | — |
| 重跑（restart）：同一 commit 再建一次 | — | rootfs 不可重現（#73 前），所以 SBOM 也不同；兩次 run 各自成立；R18 只比同一次 run 的檔 | RS-R18c（拿另一次 run 的 SBOM → 拒） |
| 升級（upgrade）與退回：OTA 到節點 | 不適用於節點：SBOM 不進更新包（D2） | 同左 | — |
| 降版（downgrade）：舊版的 `release-sign` 收到六個檔 | — | 舊版只看五個檔，SBOM 沒驗就簽 → 由 R11 的 lint 擋不住（舊版沒有那條）。處理：R18 與 `release-build.yml` 的第六個檔**同一個 PR 序列合併**，而且擁有者的 `release-sign` 取自 Batman main；舊版 `release-sign` 遇到含 SBOM 的 run 時那份 SBOM 不被驗，**記為殘餘 S-a** | 文件 |
| 降版：新版 `release-sign` 收到五個檔（舊 run） | — | 缺 `sbom.cdx.json` → rc 2「沒有可驗的」，不簽 | RS-R18b |
| 當機（crash）：產生器例外 | — | 任何未處理的例外 → rc 1 或 2、stdout 空；CI 步驟 `set -e` 失敗 | T-G7 |
| 斷電（power）或網路中斷：CI runner 掛掉 | — | job 失敗、沒有上傳；重跑是新的 runner | 不測（GitHub 的行為） |
| 斷電：擁有者電腦簽到一半 | 既有（#405 §9） | R18 只寫 R 自己的暫存資料夾；既有的清理 | 既有 |
| 依賴（dependency）重啟或不回應：GitHub 來源證明服務 | 既有（R2） | 同 | 既有 |
| 依賴：grype 漏洞資料庫下載不到 | — | 只有報告 workflow 紅，發版不受影響 | T-CVE2 |
| 依賴：Docker Hub 不回應或拒絕（拉 postgis、rabbitmq） | 手動 | `ots-images.yml` 紅，不產任何檔 | T-OTS3 |
| 依賴：`unsquashfs` / `mtools` 不在或版本不同 | — | rc 2；不同版本拆出來的檔內容相同，產生器只讀內容 | T-G6（兩種版本：CI 的 `staging_dir` 與 Ubuntu 的套件） |
| 平台（platform）：GitHub runner（Ubuntu 24.04）、擁有者電腦（Linux / WSL）、arm64 runner（容器） | — | 同一份輸出（不讀 locale、時區、路徑） | T-G2 |

## 5. 假設與證據

| # | 依賴的行為 | 證據 |
|---|---|---|
| A1 | rootfs 的 `usr/lib/opkg/status` 與 `info/*.control` 是完整的已安裝清單與套件資料 | 實測 firmware#50：581 / 581、版本 0 個不一致（§2）；45d7 上 2026-12-14 同樣 581 |
| A2 | Go buildinfo 在 OpenWrt strip 過的程式裡還在 | `check-go-toolchain.sh:7-8` 的註解；實測 16 個程式都解得出 |
| A3 | buildinfo 格式（Go 1.18+ 內嵌字串） | Go 原始碼 `src/debug/buildinfo/buildinfo.go`；⚠️ 本機沒有 Go，還沒和 `go version -m` 逐行比對 → T-CI2 在 CI 比 |
| A4 | `boot.img` 是 FAT，`mtools` 讀得到；`start4.elf` 帶 `VC_BUILD_ID_VERSION` | 實測：`mdir` 列出 17 個檔與 overlays；`strings` 讀到 `cd866525…(clean)` |
| A5 | 戳記 `etc/batman-build` 每個 `rel` 都有三個鍵 | firmware#50 實測；`stamp-batman-build.sh`；R9 也依賴它 |
| A6 | grype 對沒有 purl 的元件用 CPE 比對；對 `pkg:golang` 用 Go 資料庫 | prior-art F2 ✅（設定文件）；⚠️ 對 `pkg:generic` 的行為要 T-CVE1 實測 |
| A7 | `actions/attest-build-provenance` 接受任意檔當 subject，大小沒有問題（< 16 MB 的限制只在 SBOM 模式） | prior-art E；今天五個檔裡 `root.squashfs` 117 MB 已過 |
| A8 | GitHub 公開 repo 有 `ubuntu-24.04-arm` 代管 runner | ⚠️ 未查證 → `ots-images.yml` 第一次跑時確認；沒有就退回 qemu（`build-arm64.sh` 的做法） |
| A9 | 產物保留 5 天 | `build-firmware.yml:359` 的 `retention-days: 5` |
| A10 | 簽章電腦有 `unsquashfs`、`mtools` | `release_sign.py:4` 的需求說明 |

本單沒有假的元件（test double）去模仿另一個元件的限制：R18 的測試用真的 rootfs fixture 與 #405 既有的 `rs_fixture.py`（它對 `gh` 的假造照 #405 設計 §2.7 已列出的差異）。

## 6. 擁有權

| 資源 | 唯一的寫入者 | 唯讀 |
|---|---|---|
| `scripts/lib/image_sbom.py` | 本單（Batman repo，經 PR） | firmware CI（feed pin）、`release_sign.py` |
| CI 產物 `sbom.cdx.json` | `build-firmware.yml` 的那一步 | `release-build.yml` 的 attest（只改名、只雜湊）、`image-cve-report.yml`、擁有者 |
| 來源證明 | `release-build.yml` 的 attest job | `release_sign.py` |
| 簽章日誌與私有紀錄的 SBOM 雜湊欄 | `release_sign.py` | 擁有者 |
| `deploy/ots/images.lock`、`Dockerfile` 的 digest | 本單（PR） | `ots-images.yml` |
| OTS 的 tar、`manifest.sha256`、容器 SBOM | `ots-images.yml` | 擁有者、燒卡的人 |
| CVE 報告 | 兩個報告 workflow | 擁有者 |

和 #255 的 session：它的檔是 `app/`、`feed/batman-prov/`、`cmd/batman-provhelper`；本單一個都不碰。`deploy/ots/` 不是它的。

## 6a. 契約

| 介面 | 寫 / 讀 | 何時有效、格式 | 缺、舊、壞時 | 誰寫得到 | 另一邊的讀者與它的測試 |
|---|---|---|---|---|---|
| C1 `sbom.cdx.json`（映像） | 產生器寫；R18、grype、客戶讀 | 一次 run 的產物；CycloneDX 1.6 JSON，§3.2 | 缺 → R18 rc 2；壞 → R18 拒（重跑不同）；grype 讀不了 → 報告紅 | CI 的那一步（R-a 殘餘：控制建置的人） | R18：RS-R18a–d；grype：T-CVE1；schema：T-G5 |
| C2 `image_sbom.py` 的命令列與 rc | CI、R18 呼叫 | rc 0 / 1 / 2，stdout 只在 0 時有東西 | rc ≠ 0 → CI 紅、R18 拒 | Batman main 的 PR | T-G3、T-G4、T-G7 |
| C3 opkg `status` / `control` / `list` | OpenWrt 建置寫；產生器讀 | Debian control 格式；續行以空白開頭、空白行分段 | 缺檔、版本不同 → rc 1 | 建置 | T-G1（真 rootfs）、T-G3（刪一個 control） |
| C4 Go buildinfo | Go 工具鏈寫；產生器讀 | Go 1.18+ 格式 | 舊格式、越界 → rc 1 | 建置 | T-CI2（與 `go version -m` 逐行比） |
| C5 `boot.img` 內的檔 | `boot-img-405.sh` 寫；產生器讀 | FAT；檔名照 `boot-img-405.sh` 的允許清單 | 讀不到 → rc 2；版本對不上 → rc 1 | 建置 | T-G1、T-G3 |
| C6 戳記 `etc/batman-build` | `stamp-batman-build.sh` 寫 | `KEY=value` | 缺鍵 → rc 1 | 建置 | T-G3 |
| C7 R18 的拒簽訊息 | `release_sign.py` 寫；擁有者讀 | 一行 `R18: …` 與 rc 1；`rc 2` 沒有可驗的 | — | — | RS-R18 |
| C8 容器 SBOM 與 `manifest.sha256` | `ots-images.yml` 寫；燒卡的人、grype 讀 | CycloneDX（syft 輸出、後處理）；sha256sum 格式 | 缺 → 不燒（人）；O2 決定是否機器檢查 | Batman main 的 PR、Actions | T-OTS1、T-OTS2 |

既有介面改變的：`release_sign.py` 的 `FILES`（讀者：只有它自己與 `rs_fixture.py`）；`release-build.yml` 的上傳清單（讀者：擁有者下載的六個檔，R7 的 `MEMBERS` 不變——SBOM 不進更新包）。

## 6b. 指令 × 欄位

| 寫入者 | 欄位 | 秘密？ | 來自網路？ | 可退回？ |
|---|---|---|---|---|
| `image_sbom.py` | SBOM 的全部欄位 | 否（只寫名字、版本、授權、識別碼、雜湊；**不寫檔案內容**） | 否（只讀 rootfs 與 boot.img） | 是：重跑就重寫 |
| `release_sign.py` | 紀錄裡的 SBOM 雜湊 | 否 | 否 | 只附加（同既有的紀錄） |
| `ots-images.yml` | 容器 SBOM、tar、manifest | 否 | 是（Docker Hub、PyPI、apt）：這正是 SBOM 要記下來的 | 是：重建 |

## 6c. 功能 × 功能

| 功能 A | 功能 B | 交互 |
|---|---|---|
| SBOM 兩次比對 | `boot.img` 兩次比對（`boot-img-405.sh`） | 獨立；SBOM 在 `boot.img` 已驗過之後才產生 |
| R18 | R6（雜湊） | R18 用的 `root.squashfs`、`boot.img` 必須是 R6 已驗過的那兩個檔，所以 R18 排在 R7 之後 |
| R18 | R8（feed pin 在 main 上） | R18 執行的產生器取自 R8 驗過的 pin，所以排在 R8 之後 |
| bench 映像（含 lab 公鑰） | SBOM | 公鑰不是軟體元件，SBOM 不列也不讀；`release-key gate` 已擋含公鑰的 `rel` |
| CVE 報告 | `rel` 建置 | 報告晚於建置、獨立；報告紅不影響簽章 |
| `ots-images.yml` | p6 的 `manifest.sha256`（#216 M8） | 同一格式；O2 之前由人搬 |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`（擁有者資料夾的 v4.10）。**本單不新增節點狀態、不新增轉換、不改任何狀態的行為**：SBOM 不進更新包，節點不讀它。

| 節點狀態 | 本單做什麼 | 擁有者看到什麼 |
|---|---|---|
| 未上電 → 開機中（初始） | 不適用 | 不變 |
| F1 未認領、F3 已認領、F4 成員 | 不適用 | 不變；App 不顯示 SBOM |
| F5（各原因） | 不適用 | 不變 |
| F6 恢復原廠中 | 不適用 | 不變 |
| 試用槽（S-slot）、S-ota | 不適用：更新包內容不變（R7 的 `MEMBERS` 不變） | 不變 |
| S-bench | 不適用 | 不變 |

## 6e. DFD 與信任邊界

沿用 `255-threat-model.md` 的編號。
- **B14（發行流程 ↔ 節點）、F14**：節點這一側不變。B14 的**上游**多一個檔：F-108a CI → 擁有者的電腦（`sbom.cdx.json`，與 #405 的 F-405e 同一條路、同一份來源證明）。
- 新的資料流：
  - F-108b 擁有者 → 客戶或主管機關（SBOM 發布，O1）；
  - F-108c CI → grype 資料庫（報告 workflow，不在發版路徑）；
  - F-108d Docker Hub / PyPI / apt → `ots-images.yml` → 擁有者 → p6（B9 出廠：燒卡）。
- **B9（出廠、修理 ↔ 節點）**：p6 的容器 tar 今天由人放；本單讓它有 CI 的出處與 SBOM，機器檢查待 O2。
- 沒有新的網路入口、沒有新的節點動詞。

## 6f. STRIDE

| 元件 / 資料流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| `sbom.cdx.json`（F-108a） | 冒充 CI 產物：R2–R6 擋 | 下載後改：R6 擋；建置裡改（漏列一個套件）：R18 從被簽的 rootfs 重跑擋；建置**連 rootfs 一起**改：R-a 殘餘 | 雜湊進簽章紀錄 | 公開後讓攻擊者知道確切版本：O1 | 產生器失敗 → 出不了版（刻意：沒有 SBOM 就不發） | 無：它不被節點執行 |
| `image_sbom.py` 在擁有者電腦上解析被簽的映像 | — | 惡意的 rootfs 內容（造假的 buildinfo、control）想讓解析器出錯：純 Python、長度與 varint 上限、不跟符號連結、不 eval、不把內容當路徑用 | 拒簽訊息一行 | 不印檔案內容 | 超大輸入：rootfs 已被 R6 綁定，大小與今天相同 | 以擁有者的使用者身分執行（不要 root）；`unsquashfs` 拆到 R 自己的暫存資料夾，`-no-xattrs`、不保留擁有者與權限 |
| CVE 報告（F-108c） | 假的資料庫：grype 驗資料庫的簽章（⚠️ 實作時確認） | 報告被改：只影響人的判斷，不影響發版 | workflow 紀錄 | 無秘密 | 資料庫下不到 → 紅，發版不受影響 | 無 |
| OTS 映像與容器 SBOM（F-108d） | 上游映像被換：digest 釘住擋「同標籤換內容」；不擋上游本身被入侵 | pip 的傳遞依賴沒釘：SBOM 至少記下實際裝了什麼 | 來源證明 | 無秘密 | Docker Hub 拒絕或限流 → 紅 | 容器在節點上的權限不變（#98、#156 的圍欄） |

## 7. 機制狀態機與閉環檢查

這個機制的「狀態」是**一次發版的產物**停在哪裡（不是節點）。存的值：
- CI 產物（5 天，`build-firmware.yml:359`）；
- 來源證明（GitHub，永久）；
- 擁有者電腦上的簽章日誌與私有 repo 的紀錄（永久，只附加）；
- 下載到擁有者電腦的六個檔。

產生器本身沒有自己的狀態：它是一個一次性的步驟（見 §9 的流程）。

圖：[`108-sbom-states.svg`](108-sbom-states.svg)。黑色為 #405 已有的，藍色為本單新增的。

狀態（定義一律是「存了哪些值」）：
- **P0 初始**：還沒建置（未上電的對應）；
- **P1 建好**：CI 產物存在、有來源證明（今天五個，之後六個）；
- **P2 過期**：產物超過 5 天被刪，來源證明仍在；
- **P3 已簽**：紀錄裡有這次 run 的雜湊與 S；
- **P4 拒簽**：沒有新紀錄。這是擁有者電腦上一次執行的結果，不是存起來的狀態，等同回到 P1 或 P2。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| P0 | [CI 建置成功，含 SBOM 兩次相同與 Go 自我測試] / 上傳六個檔、做來源證明 | P1 |
| P0 | [產生器 rc ≠ 0，或兩次不同，或自我測試不同] / 建置紅、**不上傳** | P0 |
| P1 | [5 天過去] / GitHub 刪產物 | P2 |
| P1 | [R1–R18 全過、擁有者確認、YubiKey] / 簽 S、寫紀錄（含 SBOM 雜湊） | P3 |
| P1 | [任一列不過（含 R18：重跑不同、缺檔）] / 拒簽 | P1 |
| P2 | [擁有者要簽] / 下載不到 → rc 2 | P2 |
| P2 | [重建] / 新的 run | P1（另一份） |
| P3 | — | 終點（同一版本不能再簽，R10） |

**迴圈與上限**：

| 迴圈 | 靠什麼停 | 上限 |
|---|---|---|
| P0 → P0（產生器一直失敗） | 要人修 PR；CI 每次 push 才跑一次 | 人 |
| P1 → P1（R18 一直拒） | 要人決定；不會自動重試 | 人。若原因是產生器不可重現，T-CI1 在 P0 就擋住，不會走到 P1 |
| P1 → P2 → 重建 → P1 | 每次要人觸發 `release-build`；rootfs 不可重現，每次是新的一份 | 人 |

**死路**：P2（產物過期）沒有自動出路，出路是重建（擁有者看到 R 的 rc 2 訊息「產物不在」）。

這一輪找到的問題與改動：
1. 若 R18 用簽章端**自己的** Batman main 的產生器（而不是 feed pin 的），CI 與簽章端的版本可能不同，P1 → P1 會一直拒。所以改成用 R8 驗過的 pin。
2. 降版那一列（舊的 `release-sign` 不看 SBOM）沒有機器擋得住，記為殘餘 S-a。

## 8. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這個狀態持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| P0（產生器失敗） | firmware 的 PR 建置 | 紅，PR 合不了（若被設成必要檢查；今天沒有） | 失敗的那一步印出 rc 1 的原因 | 修好產生器或資料 | T-G3（每一條原因各一例） |
| P0 | #534 停擺偵測 | 看到 main 上建置失敗，照既有規則通知 | 既有的通知 | 同上 | 既有 |
| P1 | `image-cve-report.yml` | 產報告；資料庫下不到就紅 | 報告與 job summary 的數字 | 下一次跑 | T-CVE1、T-CVE2 |
| P1（R18 拒） | 擁有者電腦上的 `release-sign` | 拒簽、印 `R18: …`，什麼都不寫 | 那一行 | 人決定重建或修 | RS-R18a–d |
| P2 | `release-sign` | rc 2「沒有可驗的」 | 那一行 | 重建 | RS-R18b |
| P3 | 客戶 / 主管機關 | 拿到 SBOM（O1 決定怎麼給） | — | — | 文件 |
| 任一 | 節點 | 什麼都不做（不讀 SBOM） | 不變 | — | 不需要：R7 的 `MEMBERS` 不變（RS 既有） |
| `ots-images.yml` 紅 | 燒卡的人 | 沒有新的 tar，用上一份 | workflow 紅 | 修 | T-OTS3 |

## 9. 中斷表

**產生器（CI 與 R18 共用）**：
1. 開暫存資料夾；
2. `unsquashfs` 拆 rootfs；
3. `mcopy` 取 boot 檔；
4. 解析並在記憶體裡組 SBOM；
5. 一次寫到 stdout；
6. 刪暫存資料夾。

| 中斷在哪之後 | 留下什麼 | 下一次怎麼辦 |
|---|---|---|
| 斷電（CI runner、擁有者電腦） | 暫存資料夾（擁有者電腦重開後 `/tmp` 通常清掉；WSL 的 `/tmp` 不一定）；stdout 若已導到檔案可能是半個 | CI：新 runner，什麼都不留。R18：結果在記憶體裡比，不寫檔；暫存資料夾用 `tempfile.mkdtemp` 的隨機名，下一次不會撞到 |
| 1–4，訊號 TERM / INT（^C）/ HUP（斷線）/ 例外 | 暫存資料夾（Python 的 `finally` 在 TERM 預設不跑：要裝 TERM 與 HUP 的處理，轉成例外），子程序 `unsquashfs` 可能還在跑 | 處理函式先送 TERM 給子程序、等它結束，再刪資料夾；沒有鎖、沒有掛載（mtools 不掛載） |
| 5，PIPE（讀的人先走，例如 `\| head`） | stdout 半份 | rc ≠ 0；CI 的 `cmp` 與 R18 的比對會失敗，不會被當成功 |
| 6 之前 | 暫存資料夾 | 同上 |

**`release-build.yml` 的 attest**：
1. 下載；
2. 改名與檢查六個檔；
3. 做來源證明；
4. 上傳。

在 3 之後、4 之前中斷：來源證明已經在，但沒有可下載的產物，等同 P2，擁有者會拿到 rc 2。這和 #405 今天一樣。

## 10. 跨元件對話（階梯圖）

檔案：[`108-ladders.mmd`](108-ladders.mmd)。L8 接在 #405 的 L5（CI → 擁有者電腦）之後，是同一條路多一個檔；L9 是報告；L10 是 OTS 映像。

- **L8**：CI（firmware `build-firmware.yml` → `release-build.yml`）→ GitHub（產物、來源證明）→ 擁有者電腦（`release-sign` R18）。
  - 線上的限制：
    - 產物 5 天（`build-firmware.yml:359`）；
    - 來源證明 subject 上限 1024（`actions/attest` README，prior-art E）；
    - R18 只認 R8 的 pin。
  - 畫的情況：
    - 成功；
    - 產物過期（不回應）→ rc 2；
    - SBOM 重跑不同（拒絕）→ R18；
    - 對話中途重開：run 被取消或 runner 在中途重開 → 沒有六個檔 → rc 2；擁有者電腦在 R18 中途重開 → 什麼都沒寫，重跑；
    - **另一邊惡意但格式正確，三種**：
      - CI 產了一份漏列套件的 SBOM → R18 擋；
      - CI 的 rootfs 與 SBOM 一起被換 → 每一列都過，殘餘 R-a；
      - 跨越 B14 上游的那一份檔被換 → R6 擋。
  - 結束時：R 以為「這份 SBOM 是這次 run、由這個 rootfs 產生的」，實際上能證明的也就到這裡；它不能證明 rootfs 本身忠實（R-a）。CI 以為擁有者會驗，實際上要等擁有者執行 R 才驗。
- **L9**：報告 workflow → grype 資料庫伺服器 → 報告。
  - 情況：資料庫下不到（不回應）；元件全部比對不到（拒絕的一種）；中途重開或取消（沒有報告，下一次重來）；惡意的資料庫（格式正確、內容錯）→ 報告錯，只影響人的判斷，不影響發版。
  - 結束時：擁有者可能以為「沒有 CVE 就是乾淨」，實際上報告只是一個時間點的快照，而且掃不到的 M 個不代表沒有漏洞。
- **L10**：`ots-images.yml` → Docker Hub / PyPI / apt → 產物 → 擁有者 → p6（B9）。
  - 限制：Docker Hub 匿名拉取的次數限制（⚠️ 數字要實測時記下來源）。
  - 情況：拉不到（不回應）；被拒或限流（拒絕）；digest 對不上（拒絕）；建置中途重開（什麼都不產，上一份照用）；上游被攻破、送來格式正確的惡意映像：digest 釘住擋得住換內容，擋不住我們升級時釘進新的壞版本（殘餘）。
  - 結束時：燒卡的人以為 tar 是 CI 那份，實際上 O2 之前這只靠人，沒有機器檢查。

## 11. 安全

- **資產**：
  - SBOM 這句話的**完整性**（客戶、主管機關、我們自己的漏洞判斷靠它）；
  - **發版的可用性**（產生器失敗就出不了版）；
  - **擁有者的簽章電腦**（R18 在上面解析映像內容）。

  本單不碰任何金鑰，也不碰節點的控制權。
- **攻擊面的變化**：
  1. 產生器的輸入：被簽的 `root.squashfs` 與 `boot.img`。能影響它們的是建置本身（R-a）與能合併 PR 的人（R-b）。驗證方式：長度上限、varint 上限、只讀 ELF、`lstat` 不跟連結、拆到隨機暫存資料夾。
  2. 新的 workflow 輸入：`image-cve-report.yml` 的 run id。只有有寫入權的人能觸發；它只讀產物。
  3. `ots-images.yml` 從外部拉映像。digest 釘住；只有 PR 能改 lock。
- **特權**：
  - CI 以 runner 的使用者執行；`unsquashfs` 不需要 root（`-no-xattrs`，不保留擁有者）。
  - 擁有者電腦以擁有者自己的使用者執行，**不 sudo**。
  - 一個被入侵的建置（同等於 R-a），最多能讓 SBOM 和它換掉的 rootfs 一致。它不能讓 R18 在擁有者電腦上做解析以外的事：純 Python、不執行映像裡的任何東西、不 eval、不把內容當路徑。
- **秘密**：沒有。SBOM 只寫名字、版本、授權、識別碼、雜湊。bench 映像裡的 lab 公鑰不是秘密，產生器也不讀它。不放個人 email（`authors` 用專案名）。
- **失敗方式**：**fail-closed**——產生器資料不齊或重跑不同，就不發版。CVE 報告是 **fail-open**（D3：只報告），理由是先量基準；這是擁有者的決定。
- **逐一看 actor**：
  - **遠端攻擊者**：沒有新的網路入口。他能做的是在上游（Docker Hub、PyPI）放壞東西，見供應鏈。
  - **本機無特權程序**：
    - 在節點上：本單不在節點上執行。
    - 在擁有者電腦上：可以在 R18 跑的時候讀暫存資料夾（內容是公開的映像，不是秘密）；可以搶先建同名的資料夾——不會發生，因為 `mkdtemp` 的名字是隨機的、權限 0700。
  - **被攻破的元件**：被攻破的 CI 建置 = R-a（殘餘，同 #405）；被攻破的 grype 或資料庫只影響報告；被攻破的 Docker Hub 映像在 digest 釘住之前（今天）可以換內容。
  - **實體取得**（拿到節點或卡）：SBOM 不在節點上，不適用。他從卡上讀得到的版本資訊，本來就讀得到。
  - **供應鏈**：這是本單的主題。SBOM 讓我們**知道**裝了什麼；它不防止被植入（那是 #73 的可重現與 #151）。
  - **我們自己的錯**：
    - 漏列：Q4 的失敗條件與元件數檢查；
    - 不可重現：CI 兩次比對；
    - 解析錯：與 `go version -m` 逐行比；
    - 發布了不該公開的東西：O1 由擁有者決定；SBOM 不含秘密，由 T-S1 驗。
- **負向測試**：
  - **RS-R18d**：在 SBOM 裡刪一個套件、重做 fixture 的來源證明，R18 要拒簽；
  - **T-G3**：七條失敗條件各一例，rc 1；
  - **T-S1**：bench rootfs（含 lab 公鑰）產生的 SBOM 裡，沒有 `ssh-ed25519`、`ssh-rsa`、`BEGIN`；
  - **T-SEC1**：一個構造過的 ELF（buildinfo 長度越界、varint 溢位）→ rc 1、不崩潰；
  - **T-SEC2**：rootfs 裡一個指向 `/etc/shadow` 的符號連結 → 不讀它。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | **不改**：本單不改節點的任何狀態或轉換（§6d） |
| 威脅模型 `255-threat-model.md` | 加上：F14 的上游多一個檔（F-108a）；新的流 F-108b、F-108c、F-108d；B9 的 p6 容器 tar 有 CI 出處（O2 前仍靠人）；§10-7 加殘餘 S-a（舊版 `release-sign` 不驗 SBOM）；R39 的「客戶怎麼驗」加一條：用 `image_sbom.py` 從映像重跑 |
| 安全架構 `security-architecture.md` | 改：§16 的 actor 表「供應鏈」那一列的「SBOM（#73）」改成「SBOM（#108：映像與 OTS 容器；CVE 只報告）」；金鑰表與不變量**不改** |
| 階梯圖 | 新增 `108-ladders.mmd`（L8–L10），L8 是 `405-ladders.mmd` L5 的延伸；`405-ladders.mmd` 的 L5 加一行指過去 |
| `405-signed-boot-design-v3.md` §2.7、`405-trace.md` §12 | 第六個檔；R18；R11 lint 加一條（這兩份是 #405 的；#405 未合併，和本單的實作 PR 一起改） |

**何時更新**：設計凍結時，同一個 PR 把上表 repo 裡的每一份改好；`lifecycle-states.md` 不改。

## 13. 測試（追溯表的雛形）

凍結後拆成 `108-trace.md`，每一列先寫測試、在今天的系統記下負對照，再寫產品程式。

| 列 | 證明什麼 | 測試 | 負對照（今天） |
|---|---|---|---|
| T-G1 | 真 rootfs → 581 個套件、16 個 Go 程式、GPU 韌體、kernel 都在；依賴全解 | 對 firmware#50 的 rootfs 與 boot.img 的 fixture（不進 repo，太大；用縮小版 + CI 上的真檔） | 產生器還不存在 |
| T-G2 | 可重現：兩次、不同暫存資料夾、時區、locale → 相同 | 同上 | — |
| T-G3 | §3.3 七條，各一例 → rc 1、stdout 空 | 縮小版 fixture 各改一處 | — |
| T-G4 | rc 2：沒有檔、不是 squashfs、boot.img 不是 FAT | 同上 | — |
| T-G5 | CycloneDX 1.6 schema 通過 | Batman `ci.yml`，附上的 schema 檔 | — |
| T-G6 | 兩種 `unsquashfs`（OpenWrt staging、Ubuntu 套件）→ 相同 | CI | — |
| T-G7 | 例外與訊號：TERM 時子程序被收掉、暫存資料夾被刪；PIPE → rc ≠ 0 | 單元測試 | — |
| T-CI1 | CI 兩次比對真的會擋：注入一個非決定性（例如序號換成隨機）→ 建置紅 | firmware PR 一次 | — |
| T-CI2 | 解析器 = `go version -m`，16 個程式逐行 | firmware CI | — |
| RS-R18a | 正確的六個檔 → 過 | `tests/405/release-sign-405.sh` 加例 | 今天的 RS 不認識第六個檔 |
| RS-R18b | 缺 SBOM → rc 2 | 同上 | — |
| RS-R18c | 另一次 run 的 SBOM → R6 / R18 拒 | 同上 | — |
| RS-R18d | 刪一個套件的 SBOM（重做 fixture 的來源證明）→ R18 拒 | 同上 | — |
| RS-L1 | R11 lint：`release-build.yml` 少了 `sbom.cdx.json` → 拒 | 同上 | — |
| T-CVE1 | grype 讀得進、`pkg:golang` 與 CPE 都有比對結果、掃不到的數量被列出 | 第一次跑；數字記 #108 | — |
| T-CVE2 | 資料庫下不到 → workflow 紅、發版不受影響 | 斷網模擬（錯的資料庫網址） | — |
| T-OTS1 | 三個 tar 的 digest 等於 lock；SBOM 的雜湊等於 tar | `ots-images.yml` | — |
| T-OTS2 | `manifest.sha256` 被 `batman-ots-firstload` 接受 | 縮小版：同格式比對 | — |
| T-OTS3 | lock 的 digest 錯 → 紅、不產任何檔 | PR 一次 | — |
| T-S1、T-SEC1、T-SEC2 | §11 | 單元測試 | — |

## 14. 要擁有者決定的

- **O1** 映像與容器的 SBOM 要**公開**放在 GitHub release，還是只放私有紀錄、有人要再給？公開讓客戶與主管機關方便查（CRA 是要求提供給主管機關，⚠️ 不是要求公開），也讓攻擊者知道確切版本。
- **O2** 燒卡時要不要由機器檢查 p6 的容器 tar 是 `ots-images.yml` 那一份（用來源證明）？要的話，`build-ab-image.sh` 多一步，燒卡電腦要有 `gh`。
- **O3** 映像 SBOM 要不要也用 `actions/attest` 的 SBOM 模式另做一份「這份 SBOM 描述這個 rootfs」的證明？可以用 `gh attestation verify --predicate-type https://cyclonedx.org/bom` 驗，對客戶比較好用。代價是多一個 action 步驟（R11 的 lint 要放行它）。本設計不做也成立，因為 R18 已經綁住。

## 15. 不在本單

- App 的 SBOM（一行延伸想法記在 #108）。
- CVE 門檻、VEX 格式與例外清單（D3 的下一步）。
- 容器的簽章驗證（#151）；rootfs 可重現（#73）。
