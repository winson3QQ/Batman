# #108 SBOM：既有做法調查（prior art）

2026-12-14。由子代理以讀網頁與原始碼完成（只讀、不執行）；每條附網址，標 ⚠️ 的是沒能從一手來源確認的。**調查中沒有遇到專利文件**；沒有做專利檢索，是否可自由實施由擁有者（與法務）判斷。設計：`108-sbom-design-v1.md`。


調查日期：2026-12-14。只讀網頁／原始碼，未下載或執行任何工具。
標記：✅ 已從一手來源確認（附 URL）；⚠️ 未從一手來源確認、或為推論。
兩份 PDF（NTIA 2021、CISA 2026）是由抓取工具存下後用 `pdftotext` 抽文字閱讀（只讀，未執行其內容）。

---

## A. 格式選擇與最低要素

### A1. 規格版本
- ✅ CycloneDX：最新 release 為 **1.7.2**；1.7 為正式版，1.6.2 是 1.7.1 修正的 backport。https://github.com/CycloneDX/specification/releases
- ✅ CycloneDX 亦為 **ECMA-424**（CISA 2026 文件註腳 21 引用）。
- ✅ SPDX：官方頁列 3.0 為 current，2.3 為 previous；ISO/IEC 5962:2021 對應 2.2.1。https://spdx.dev/use/specifications/ ；3.0.1 規格頁存在：https://spdx.github.io/spdx-spec/v3.0.1/
- ⚠️ SPDX 3.0.1 正式發布日期未在頁面上確認。

### A2. NTIA 2021 Minimum Elements（✅ PDF 原文）
https://www.ntia.gov/files/ntia/publications/sbom_minimum_elements_report.pdf
- Data fields（7 項）：Supplier Name、Component Name、Version of the Component、Other Unique Identifiers、Dependency Relationship、Author of SBOM Data、Timestamp。
- Automation support：SPDX、CycloneDX、SWID tags。
- Practices：Frequency、Depth（至少 top-level，及其 transitive 依賴「足以找到」的深度）、Known Unknowns（未列完整依賴圖時必須明示）、Distribution & Delivery、Access Control、Accommodation of Mistakes。

### A3. CISA 2026 Minimum Elements（✅ 已定稿，取代 NTIA 2021）
- 頁面：https://www.cisa.gov/resources-tools/resources/2026-minimum-elements-software-bill-materials-sbom （2026-07-29 發布，聯署 CISA/NSA/FBI/BSI/ANSSI/NCSC 等）
- PDF：https://www.cisa.gov/sites/default/files/2026-07/2026_cisa_sbom_minimum_elements_508c.pdf
- 2025-08 的版本是公眾意見徵詢草案（https://www.cisa.gov/resources-tools/resources/2025-minimum-elements-software-bill-materials-sbom），2026 版是定稿。
- **新增**欄位：SBOM Author Signature、SBOM Data Format Name、SBOM Data Format Version、SBOM Generation Context、SBOM Tool Name、SBOM Tool Version、SBOM Version、Component Hash Value、Component Hash Algorithm、Component License。
- **大改**：SBOM Author（產生 SBOM 的「實體」，不是工具）、Component Producer（取代 Supplier Name）、Component Identifiers（應含 CPE 與 PURL，多個就全列）、Component Version（未知時要明示 unknown）。
- **小改**：SBOM Timestamp（SBOM 資料最近一次變更的時間，應符合 RFC 9557）、Component Name、Component Dependency Relationship。
- Practices：Coverage「應涵蓋所有組成元件含 transitive 依賴，沒有最低深度」；Frequency「每個版本或 build 一份新 SBOM」；Explicitly Identifying Unknown Information；Machine-Processable Data（點名 SPDX 與 CycloneDX，新軟體避免使用已 deprecated 的格式版本）。
- Generation Context 範例值：「before build」「build」「after build」。
- Component Hash 定義為對「可執行的元件 artifact」做雜湊；拿不到 artifact 時要標 unknown。演算法用 IANA Hash Function Textual Names。

### A4. OpenWrt 24.10 產出的 1.4 對照最低要素
來源（✅）：https://raw.githubusercontent.com/openwrt/openwrt/openwrt-24.10/scripts/package-metadata.pl
每個 component 只有 `name`、`version`、`licenses`（有才有）、`cpe`（`cpe_id` + ":" + version，有才有）、`type`。沒有 `purl`、`bom-ref`、`supplier`、`hashes`；**沒有 `dependencies`**；`metadata` 只有 `timestamp`（沒有 `component`、`tools`、`authors`）。

| 要素 | NTIA 2021 | CISA 2026 | OpenWrt 24.10 輸出 |
|---|---|---|---|
| Supplier / Component Producer | 必要 | 必要 | ❌ 無 |
| Component Name | 必要 | 必要 | ✅ 有 |
| Version | 必要 | 必要 | ✅ 有 |
| Unique ID（CPE/PURL） | 必要 | 必要（CPE+PURL） | 部分：只有設了 `PKG_CPE_ID` 的套件有 CPE；無 PURL |
| Dependency Relationship | 必要 | 必要 | ❌ 無 `dependencies` |
| Author of SBOM | 必要 | 必要 | ❌ 無 |
| Timestamp | 必要 | 必要 | ✅ 有（build 時間） |
| Tool name/version, format, generation context, SBOM version | — | 必要 | 只有 bomFormat/specVersion/version；無 tools |
| Component hash | — | 必要 | ❌ 無 |
| License | — | 必要 | 部分（有 `PKG_LICENSE` 才有） |

⚠️ 推論：OpenWrt 原生輸出不滿足 NTIA 2021 的 Supplier、Dependency、Author 三項，也不滿足 CISA 2026 的多數新欄位；需要後處理補 `metadata.authors`/`tools`/`component`、依賴關係與 known-unknowns 聲明。依賴關係可從 OpenWrt 的 package `depends`（`pkgmanifestjson` 用的同一份資料）取，但上游產生器沒有輸出它。

### A5. EU CRA（Regulation (EU) 2024/2847）✅
https://eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=CELEX:32024R2847
- Annex I Part II(1)：製造商要用「commonly used and machine-readable format」產生 SBOM，**至少涵蓋 top-level dependencies**。
- Art. 13(24)：執委會可用 implementing act 規定 SBOM 的格式與要素（尚未查到已發布的 implementing act，⚠️）。
- Annex VII：SBOM 屬技術文件；市場監督機關提出 reasoned request 時要提供。Recital 77：**不必公開** SBOM。Annex II(9)：若選擇提供給使用者，要說明在哪取得。
- Art. 71：整體自 2027-12-11 適用；Art. 14（通報義務）自 2026-09-11 適用。
- CRA 本身未要求 SBOM 可重現。

### A6. BSI TR-03183-2
- ✅ 現行版本 2.1.0（BSI 頁：https://www.bsi.bund.de/dok/TR-03183-en ；PDF 頁面顯示日期 03.09.2025：https://www.bsi.bund.de/SharedDocs/Downloads/EN/BSI/Publications/TechGuidelines/TR03183/BSI-TR-03183-2_v2_1_0.pdf ）。2.1.0 新增 SPDX/CycloneDX 欄位對照建議、修改授權章節、新增 virtual/referenced components。BSI 另有 CycloneDX property taxonomy：https://github.com/BSI-Bund/tr-03183-cyclonedx-property-taxonomy
- ⚠️ 以下只來自二手來源（未讀到 PDF 內文）：最低格式版本提高到 CycloneDX 1.6 / SPDX 3.0.1；SBOM creator（含聯絡 email/URL）、timestamp 必要；每個 component 要有 hash（傳言 SHA-512）、filename、executable/archive/structured 屬性；要求遞迴依賴深度。若要聲稱符合 TR-03183-2，必須先讀 PDF 原文。
- ⚠️ 推論：OpenWrt 的 specVersion 1.4 低於 TR-03183-2 v2.1.0 的最低版本（若二手來源正確）。

---

## B. 可重現（deterministic）SBOM

### B1. CycloneDX 規格本身 ✅
https://raw.githubusercontent.com/CycloneDX/specification/master/schema/bom-1.6.schema.json ；1.7 同文：…/bom-1.7.schema.json
- Top-level 只有 `bomFormat`、`specVersion` 是 required。**`serialNumber` 選填**。
- serialNumber 描述：每份 BOM「SHOULD」有唯一序號（1.7 加上「即使內容沒變」）；若有，必須符合 RFC 4122，pattern `^urn:uuid:[0-9a-f]{8}-…$`（只接受小寫）。**規格沒有規定要 random（v4）**；v3/v5 name-based UUID 在語法上合法。⚠️ 但「內容沒變也要不同序號」的 SHOULD 與可重現的目標相衝突。
- `version`：同一 serialNumber 被修改時 SHOULD +1。
- `metadata.timestamp`：選填，`format: date-time`。
- 維護者立場（✅ 專案 issue）：CycloneDX 主要作者 stevespringett 在 cyclonedx-maven-plugin #84 表示序號本來就不打算可重現、不建議改 timestamp，但支援「省略序號」。https://github.com/CycloneDX/cyclonedx-maven-plugin/issues/84 。後續 #226 / PR #353 的做法是：reproducible 模式下**直接省略** serialNumber 與 timestamp。https://github.com/CycloneDX/cyclonedx-maven-plugin/issues/226

### B2. OpenWrt 上游 ✅（重要：已在 main 修好，未回移植）
- 24.10：serialNumber = `rand()` 拼出的 v4 UUID；timestamp = `gmtime` 現在時間。（見 A4 來源）
- main：commit **712ff7c**「build: create reproducible CycloneDX SBOMs」（John Crispin，2026-09-21）。https://api.github.com/repos/openwrt/openwrt/commits?path=scripts/package-metadata.pl
  - timestamp 改用 `SOURCE_DATE_EPOCH`（非數字就 `die`；未設則仍用現在時間）。
  - serialNumber = `md5_hex(timestamp . canonical JSON(components))`，再填上 version nibble `3` 與 RFC 4122 variant 位元（⚠️ 形式上是 v3，但不是 RFC 4122 v3 的 namespace+name 演算法）。
  - JSON 用 `JSON::PP->new->canonical(1)`（排序 key）。
  - 原始碼：https://raw.githubusercontent.com/openwrt/openwrt/main/scripts/package-metadata.pl
- main 之後還有 1b42ba6（2026-12-06，含 AND/OR/WITH 的授權改輸出 SPDX expression）與 9a7dadf（ABI 後綴以數字結尾的套件原本被漏掉）。
- ✅ **openwrt-24.10 與 openwrt-25.12 兩個 branch 都沒有** 712ff7c / 1b42ba6 / 9a7dadf（branch 歷史最新一筆是 2ded629，2024-06）。https://api.github.com/repos/openwrt/openwrt/commits?path=scripts/package-metadata.pl&sha=openwrt-24.10 、 …&sha=openwrt-25.12
- ⚠️ 觀察：snapshot 的 `Packages.bom.cdx.json`（https://mirror-03.infra.openwrt.org/snapshots/targets/ath79/tiny/packages/Packages.bom.cdx.json ）序號的 version nibble 是 `5`、CPE 不帶版本，與 package-metadata.pl 的程式碼不符；commit 訊息提到「兩個」SBOM 產生器，另一個（apk 用）未確認是哪支檔案。
- ⚠️ 推論：24.10.5 上要可重現，可（a）把 712ff7c 的做法 backport 為本地 patch，或（b）後處理時覆寫 serialNumber／timestamp。9a7dadf 的漏列問題是否影響 24.10（opkg）未確認。

### B3. Yocto ✅
- `create-spdx.bbclass` 預設 `inherit create-spdx-3.0`。https://raw.githubusercontent.com/openembedded/openembedded-core/master/meta/classes/create-spdx.bbclass
- SPDX 3：時間由 `spdx_sde()` 取 `SOURCE_DATE_EPOCH`，未設才用現在時間；namespace 用 `uuid5(uuid5(NAMESPACE_DNS, SPDX_UUID_NAMESPACE), PN)`，ID 由 namespace + `BB_UNIHASH` 組成 → 全部可推導，無亂數。https://raw.githubusercontent.com/openembedded/openembedded-core/master/meta/lib/oe/sbom30.py
- 文件：https://docs.yoctoproject.org/dev/dev-manual/sbom.html
- ⚠️ create-spdx-2.2 的 documentNamespace 作法未讀到原始碼（git.yoctoproject.org 回 403，GitHub mirror 路徑 404）。

### B4. Buildroot ✅
- `make show-info` 產 JSON；`utils/generate-cyclonedx` 把它轉成 CycloneDX（預設 1.6）。手冊 §8.8/8.9：https://buildroot.org/downloads/manual/manual.html
- 產生器**完全不輸出** serialNumber 與 timestamp（所以天然可重現）；`bom-ref` = show-info 的套件名；有 `cpe`（有 cpe-id 才有）；無 purl；**有輸出排序過的 `dependencies`**，並有 root 元件。https://gitlab.com/buildroot.org/buildroot/-/raw/master/utils/generate-cyclonedx
- ⚠️ Buildroot `legal-info` 細節未讀到。

### B5. reproducible-builds.org
- ✅ `SOURCE_DATE_EPOCH` 規格：https://reproducible-builds.org/specs/source-date-epoch/
- ⚠️ 未找到 reproducible-builds.org 專門談 SBOM 的頁面（/docs/sboms/ 404）。

---

## C. Go binary

### C1. buildinfo 與 `go version -m` ✅
- `debug.BuildInfo`：GoVersion、Path、Main、Deps、Settings；`Module{Path, Version, Sum, Replace}`。https://pkg.go.dev/runtime/debug#BuildInfo
- `String()` 格式（`go version -m` 印的就是它，前面加縮排）：tab 分隔，依序 `go`、`path`、`mod <path> <ver> <sum>`、每個依賴 `dep <path> <ver> <sum>`、`build <key>=<value>`。被 replace 的模組那行不印 sum，下一行是 `=>\t<path>\t<ver>\t<sum>`。含空白等字元的 key/value 會 `strconv.Quote`。https://raw.githubusercontent.com/golang/go/master/src/runtime/debug/mod.go
- 記錄哪些 build settings：`-buildmode`、`-compiler`、`CGO_ENABLED`、`GOARCH`、`GOOS`、`GOARM` 等永遠有；`-tags`、`-trimpath=true`、`-gcflags` 有設才有；**設了 `-trimpath` 就不記 `-ldflags` 與 `CGO_*FLAGS`**（go.dev/issue/52372）；`vcs`、`vcs.revision`、`vcs.time`、`vcs.modified` 由 `-buildvcs`（auto/true/false）決定，有未提交變更時主模組版本加 `+dirty`。https://raw.githubusercontent.com/golang/go/master/src/cmd/go/internal/load/pkg.go
- ⚠️ 推論：主模組在本地 build 時版本是 `(devel)`；依賴模組的 `Sum` 是 go.sum 的 `h1:`（模組樹 hash，不是 binary hash）。stdlib 不在 Deps 裡，只有 `go` 版本那行。

### C2. cyclonedx-gomod `bin` ✅
https://raw.githubusercontent.com/CycloneDX/cyclonedx-gomod/main/README.md
- `cyclonedx-gomod bin [-json] [-output-version 1.6] [-std] [-noserial | -serial <uuid>] [-notimestamp] [-licenses] [-version v] BINARY`。底層靠 `go version -m`，binary 不執行但要有執行權限。README 警告 binary 內嵌資料不可信，除非確定 build 後未被改過。
- 結構（https://raw.githubusercontent.com/CycloneDX/cyclonedx-gomod/main/pkg/generate/bin/generator.go ）：主模組放 `metadata.component`（type application）；依賴**平鋪**在 `components`；以 `BuildDependencyGraph` 產生 `dependencies`；compositions：主模組 aggregate complete、其他 unknown（binary 沒有依賴圖）；build settings 轉為 properties（`build:vcs:revision`、`build:tag` 等）；主版本 `(devel)` 時以 `vcs.revision`+`vcs.time` 推 pseudo-version，或以 `-version` 覆寫。
- Replace：component 取自 replacement 模組；`h1:` sum 解碼後放入 hashes。https://raw.githubusercontent.com/CycloneDX/cyclonedx-gomod/main/internal/sbom/convert/module/module.go
- 可重現性：serial 預設 `uuid.New()`（random v4），timestamp 預設 `time.Now()`；**不讀 SOURCE_DATE_EPOCH**；只能用 `-noserial`/`-serial`、`-notimestamp` 控制。https://raw.githubusercontent.com/CycloneDX/cyclonedx-gomod/main/internal/cli/util/util.go
- ⚠️ `BuildDependencyGraph` 的實際形狀（是否全部掛在主模組下）未讀到。README 的 Compatibility 段說支援「到 1.6」，flag 卻列到 1.7，兩者不一致。

### C3. syft Go binary cataloger ✅
- purl type `golang`（namespace = 最後一個 `/` 之前）；`(devel)` 版本 → purl 不帶版本；`h1:` sum 存進 metadata `H1Digest`（replace 時用 replacement 的）。https://raw.githubusercontent.com/anchore/syft/main/syft/pkg/cataloger/golang/package.go
- 主版本猜測順序：ldflags → binary 內容 semver 掃描（註解自承可能誤判）→ `vcs.revision`+`vcs.time` pseudo-version。https://raw.githubusercontent.com/anchore/syft/main/syft/pkg/cataloger/golang/parse_go_binary.go
- CycloneDX 輸出：serial `uuid.New()`、timestamp `time.Now()`，**無 SOURCE_DATE_EPOCH**；套件平鋪在 `components`，只有檔案 component 會巢狀；`dependencies` 由 DependencyOf 關係產生並排序。https://raw.githubusercontent.com/anchore/syft/main/syft/format/common/cyclonedxhelpers/to_format_model.go

### C4. 巢狀 vs dependencies ✅
- CycloneDX schema：`components[].components` 表示「組裝階層」，描述中明說「不是依賴樹」；依賴只能用 top-level `dependencies`（`ref` + `dependsOn`），沒列在圖裡的元件表示「依賴未知」，不是「沒有依賴」。（B1 schema URL）

---

## D. 合併 SBOM

### D1. cyclonedx-cli merge ✅
- 用法：`--input-files … --output-file … [--hierarchical --name N --version V [--group G]] --output-version v1_0…v1_7`。https://raw.githubusercontent.com/CycloneDX/cyclonedx-cli/main/README.md
- 每次合併都產生**新的 random serial**（`Guid.NewGuid()`），timestamp 未設就填 `DateTime.Now` → 合併結果不可重現。https://raw.githubusercontent.com/CycloneDX/cyclonedx-cli/main/src/cyclonedx/Commands/MergeCommand.cs
- 實作（https://raw.githubusercontent.com/CycloneDX/cyclonedx-dotnet-library/main/src/CycloneDX.Utils/Merge.cs ）：
  - Flat：去重後串接，**不改寫 bom-ref**，不同輸入的 bom-ref 可能撞名；每個輸入的 metadata.component 被加進 components。
  - Hierarchical：每個輸入的 metadata.component 變成頂層 component，其 `components` 放該輸入的所有元件；bom-ref 一律加上 `name@version:` 前綴（或 `group.name@version:`），dependencies/vulnerabilities/compositions 的參照一併改寫；新增一筆 root dependency 指向各輸入。
  - ⚠️ 讀程式時看到幾個可疑點（`bomSubject` 為 null 時 `result.Metadata` 可能 NRE、attestations 重複附加）；未實測。

### D2. bom-ref 慣例
- ✅ schema：bom-ref 在整份 BOM 內必須唯一；不應以 `urn:cdx:` 開頭（保留給 BOM-Link）。
- ✅ BOM-Link 格式 `urn:cdx:<serialNumber>/<version>#<bom-ref>`（Trivy CycloneDX VEX 文件引用）。https://trivy.dev/latest/docs/supply-chain/vex/file/
- ⚠️ 推論：OpenWrt 輸出沒有 bom-ref，Go SBOM 用 purl 當 bom-ref；同一 Go 模組出現在兩個 binary 時，平鋪會撞名。可選：(a) 仿 hierarchical merge 加 `<binary>@<ver>:` 前綴；(b) 以 purl 為 bom-ref 並去重（同一模組同版本只列一次，dependencies 由兩個 binary 各自指向它）。(b) 較符合 CISA「有差異的實例才分開列」。

---

## E. GitHub Actions 簽署／attestation

- ✅ `actions/attest-build-provenance` v4 起是 `actions/attest` 的 wrapper；新專案建議直接用 `actions/attest`。https://raw.githubusercontent.com/actions/attest-build-provenance/main/README.md
- ✅ `actions/attest-sbom` 標為「being deprecated in favor of actions/attest」，v4 是 wrapper。https://raw.githubusercontent.com/actions/attest-sbom/main/README.md
- ✅ `actions/attest` 輸入：`subject-path`（glob/清單，最多 1024 subjects）、`subject-checksums`、`subject-digest`+`subject-name`（三選一）；`sbom-path`（SPDX/CycloneDX JSON，≤16 MB）與 `predicate-type`/`predicate-path` 互斥。https://raw.githubusercontent.com/actions/attest/main/README.md
- ✅ SBOM 模式的 predicate type：CycloneDX 固定 `https://cyclonedx.org/bom`；SPDX 為 `https://spdx.dev/Document/v<版本>`。**CycloneDX 的偵測條件要求 `bomFormat`、`serialNumber`、`specVersion` 三者都在**——省略 serialNumber 的 SBOM 會被拒絕（"Unsupported SBOM format"）。https://raw.githubusercontent.com/actions/attest/main/src/sbom.ts
- ✅ in-toto 官方 CycloneDX predicate 規格寫的是 `https://cyclonedx.org/bom/v1`（只帶主版本）；若 BOM 的 `metadata.component.hashes` 存在，至少一個要等於 subject digest。https://raw.githubusercontent.com/in-toto/attestation/main/spec/predicates/cyclonedx.md
  - ⚠️ 兩者 URI 不同（actions 用無 `/v1` 的舊形式）；驗證時 `--predicate-type` 要用 `https://cyclonedx.org/bom`。
- ✅ `gh attestation verify` 預設只接受 `https://slsa.dev/provenance/v1`；驗 SBOM attestation 要加 `--predicate-type`；應搭配 `--signer-workflow` 或 `--cert-identity` 鎖定簽署 workflow，另有 `--source-ref`。https://cli.github.com/manual/gh_attestation_verify
- 兩種做法的差異（⚠️ 推論）：
  - 把 SBOM 當 provenance 的第 6 個 subject：證明「這份 SBOM 檔是此 workflow 產的」，但 SBOM 與韌體 image 之間沒有密碼學綁定，綁定要靠 SBOM 內容自己記 image hash（例如 `metadata.component.hashes`）。
  - attest SBOM（`sbom-path` + subject=image）：在 attestation 裡直接宣告「此 SBOM 描述此 image」，`gh attestation verify image --predicate-type https://cyclonedx.org/bom` 可驗；但要求 serialNumber 存在。兩者可並用。
- cosign `attach sbom`：⚠️ 僅二手／Debian 打包文件顯示已 DEPRECATED、建議改用 SBOM attestation（`cosign attest`）；cosign repo 中 `doc/cosign_attach_sbom.md` 已 404，暗示已移除但未確認版本。https://sources.debian.org/src/cosign/2.6.2-1/specs/SBOM_SPEC.md （未讀內文）

---

## F. CVE 掃描

### F1. purl 型別 ✅
- purl-spec 登錄型別（44 個）**沒有 `openwrt` 或 `opkg`**；有 `apk`（Alpine）、`generic`、`yocto`、`golang` 等。https://raw.githubusercontent.com/package-url/purl-spec/main/purl-types-index.json
- ⚠️ 推論：OpenWrt 套件若加 purl 只能用 `pkg:generic/...`，掃描器不會把它對到任何 ecosystem 資料庫；**不可用 `pkg:apk`**（會被當成 Alpine，見 F3 的誤判案例）。

### F2. grype
- ✅ SBOM 輸入：`grype sbom:./sbom.json`；`--add-cpes-if-none`、`--vex`、`--fail-on <severity>`、`--only-fixed`。https://oss.anchore.com/docs/reference/grype/cli/
- ✅ 預設 `using-cpes`：Go/dpkg/rpm/python… 為 false；**stock（未知 ecosystem）為 true**；Go 的 stdlib 預設不用 CPE。https://oss.anchore.com/docs/reference/grype/configuration/
- ⚠️ 推論：OpenWrt 元件（只有 CPE、無 purl）會落在 stock matcher，靠 CPE 對 NVD；沒有 `PKG_CPE_ID` 的套件就完全不會被比對（false negative），除非開 `--add-cpes-if-none`（會換來 false positive）。
- ✅ VEX：grype 原始碼 `grype/vex/` 只有 `openvex` 與 `csaf` 兩個處理器 → **不吃 CycloneDX VEX**（⚠️ 由目錄結構推論）。https://api.github.com/repos/anchore/grype/contents/grype/vex
- ✅ 已知案例：syft #2636——OpenWrt 的 dnsmasq CPE vendor 猜錯（應為 `thekelleys`），且被當成 Debian 套件只套 Debian matcher，結果漏報；2024-04 以 PR #2659 修 CPE vendor。https://github.com/anchore/syft/issues/2636

### F3. trivy
- ✅ `trivy sbom file.cdx.json`；只吃 CycloneDX JSON。文件說其他工具產的 SBOM 偵測可能不準，因 trivy 依賴自訂 properties。https://trivy.dev/latest/docs/target/sbom/
- ✅ CycloneDX 解碼：沒有 purl 的元件不會被丟掉，但**完全不讀 `cpe` 欄位**。https://raw.githubusercontent.com/aquasecurity/trivy/main/pkg/sbom/cyclonedx/unmarshal.go
- ⚠️ 推論：OpenWrt 元件在 trivy 下等於沒有可比對的身分 → 幾乎全部 false negative；trivy 只適合掃 Go 模組部分（有 `pkg:golang` purl）。
- ✅ VEX：本地檔支援 CycloneDX（僅限 SBOM 目標、須為獨立 VEX BOM、`affects.ref` 必須是 BOM-Link）、OpenVEX（以 purl 指定產品）、CSAF；功能標示 experimental。https://trivy.dev/latest/docs/supply-chain/vex/file/
- ⚠️ 推論：trivy 的 CycloneDX VEX 用 BOM-Link 綁 serialNumber/version，因此 SBOM 序號必須穩定（可重現序號在此反而有利）。

### F4. OpenWrt 自身的 CVE / VEX 資料
- ⚠️ openwrt.org（advisory 列表與 security guide）被 Anubis 擋下，無法直接讀。二手（搜尋摘要）：advisory 列表只涵蓋 OpenWrt 自己維護的元件、不含第三方套件已修的問題；最近一筆為 2025-12 的 Dropbear CVE-2025-14282。
- ⚠️ 2026-06 oss-security／openwrt-adm 郵件：OpenWrt 經 GitHub Security Advisories／MITRE 申請 CVE 遇延遲，討論過不附 CVE 號就發修正、或自行成為 CNA。https://lists.openwrt.org/pipermail/openwrt-adm/2026-June/003023.html （未讀內文）
- 未發現 OpenWrt 發布任何 VEX 或 CSAF。⚠️（因網站被擋，無法確定「沒有」）。
- 參考：OpenWrt 另有 `scripts/make-sbom.py`（staging 樹，讀 `openwrt:cpe=` tag），OpenWrt-devel 2022 討論指出 Dependency-Track 嚴重依賴正確 CPE、許多 Makefile 缺 CPE。https://lists.openwrt.org/pipermail/openwrt-devel/2022-October/039650.html （⚠️ 只看到搜尋摘要）

---

## G. 專利
未遇到任何專利文件（no patent documents met）。

---

## 對設計的直接影響（⚠️ 皆為推論，供設計者判斷）
1. 24.10.5 的 OpenWrt SBOM 不可重現；上游 main 的 712ff7c 是現成解法但沒回移植到 24.10/25.12。
2. 「可重現」與「serialNumber 每次不同」是規格層的 SHOULD 衝突；業界兩種處理：省略（maven 插件、Buildroot）或內容推導 UUID（OpenWrt main、Yocto uuid5）。**省略會讓 `actions/attest` 的 SBOM 模式拒收**，內容推導則兩者兼顧。
3. cyclonedx-gomod / syft / cyclonedx-cli merge 都會注入 random serial + 現在時間，必須以 flag 關閉或後處理覆寫。
4. 原生輸出缺 Supplier、Author、Dependencies、Hash、Tools，達不到 NTIA 2021 / CISA 2026 最低要素；需後處理補上或以 known-unknowns 明示。
5. 掃描器：grype 靠 CPE 能掃 OpenWrt 部分（覆蓋率取決於 `PKG_CPE_ID`），trivy 幾乎掃不到 OpenWrt 部分；兩者都能掃 Go 模組。VEX 若要兩個都能吃，用 OpenVEX（grype、trivy 皆支援），但 OpenVEX 以 purl 指產品，OpenWrt 套件沒有正式 purl 型別。
