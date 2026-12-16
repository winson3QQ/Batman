# #108 映像與容器的 SBOM：設計 v6

2026-12-14。需求：#108「簽章與 SBOM」、#73 第 4 關。本單只動建置、發版工具與 CI，**節點程式一行不改、不碰燒卡（已搬 #405）**。

相關文件：
- [`108-prior-art.md`](108-prior-art.md)、[`108-stop-round3.md`](108-stop-round3.md)
- **[`108-readers.txt`](108-readers.txt)**：由 [`tests/108/readers.sh`](../../tests/108/readers.sh) 產生，列出每一個介面在 Batman 與 firmware（main 與 #405 分支）上的所有呼叫點與讀者，附完整的指令與輸出。§2a 以它為準。
- **[`108-ci-probe.md`](108-ci-probe.md)**：2026-12-14 在 firmware 實驗分支實跑的 CI 探測，run 編號與原始輸出都在裡面。
- [`108-sbom-states.svg`](108-sbom-states.svg)、[`108-ladders.mmd`](108-ladders.mmd)、[`108-reviews/`](108-reviews/)（五輪、十份）
- 舊版：v1–v5 的 `*-history.md`。**沒有改動的章節寫「同 v5 §x」，內容就在 [`108-sbom-design-v5-history.md`](108-sbom-design-v5-history.md)。**

**擁有者的決定**：同 v5（D1–D5、O1、O3、O4、O6、O7、S1–S4；OTS 燒卡搬 #405），記在 #108。

---

## 0. 第五輪之後

| 發現 | 處理 | 證據 |
|---|---|---|
| I-1、J-5：`SBOM` job 要 `actions: read`，整個 run 會起不來 | 改成只要 `contents: read` | **實跑**：P5 出現 `startup_failure`，訊息「…requesting 'actions: read', but is only allowed 'actions: none'」；P6 證明只用 `contents: read` 就能下載同一個 run 的產物 |
| I-2、J-1：§2a 漏了 4 個呼叫端 | §2a 改以 `108-readers.txt` §1 為準，列出全部；`sums` 與 `SBOM` job 都加上板子條件；新增 T-CI8（每個呼叫端都要綠燈） | readers.txt §1 |
| I-3、J-6：job 名稱的格式 | 照實寫：API 回報的是「呼叫端 / 被呼叫端」，所以 `SBOM` job 會落在 `check-firmware-ci.py` 的前綴比對範圍內。**改 `check-firmware-ci.py`，改成比對完整名稱 `Build ekh-bcm2711 / Build ekh-bcm2711`**；T-CI7 的負對照：build 失敗、`SBOM` 成功的 job 清單，在前綴比對下會錯判成通過 | **實跑**：P4 的 job 名稱是 `Build probe / Build probe`、`Build probe / SBOM probe` |
| I-4、J-13：`sums` 為空或壞掉時會放行 | 規定恰好五行，檔名集合固定為產物資料夾裡的五個名字（`ab-payload-ekh-bcm2711.tar.gz` 還沒改名之前就比對）；任何不符就停 | 實作的負向測試 T-CI9 |
| H-1 再確認 | 同一個 run 裡的 job 能覆蓋產物，`sums` 擋得住 | **實跑**：P2「tampered by the sbom job」；P3「MISMATCH … caught it」 |
| I-5、J-2：`--ci-run` 的出處沒有綁到 SBOM | §3.6：工具自己用 `gh run download` 取那個 run 的 SBOM，和 `--sbom` 逐位元組比對（不一致就拒絕）；「main 的 run」要同時符合 event、repository、head_repository、head_branch，而且 head_sha 在 main 上（`gh api compare`）；fork 預設拒收；`gh` 失敗就拒絕 | — |
| J-4、I-9：`record()` 先寫 `out/` 才建 `rd`；簽完、建 `rd` 之前中斷，會簽出第二份 S | §3.5：**在 YubiKey 簽章之前就先建 `releases/<v>/`**（`mkdir exist_ok=False`，當作保留位置）。中斷之後下一次會被拒絕，並寫明人工處理的步驟（RS-REC3） | — |
| J-3、I-10：R18 與 `record()` 讀到的檔，不一定是 R6 驗過的那份 | `Ctx` 讀檔、算雜湊時就把 SBOM 的 bytes 留在記憶體；R18 與 `record()` 都只用這份 bytes；JSON 要求嚴格 UTF-8，拒絕 NaN | — |
| J-7：`sbom-record` 讀 tar 沒有上限 | §3.6：更新包 ≤ 1 GB；解壓後總量 ≤ 2 GB；成員 ≤ 16 個；pax 標頭 ≤ 64 KB；必須有 `root.squashfs` 與 `boot.img` 兩個成員 | — |
| J-8：canary 抓不到「資料庫只少了幾條」；grype 執行時旁邊就是整個私有 checkout | 寫成殘餘 S-g；grype 開資料庫年齡檢查（`db.validate-age`，上限 5 天）；checkout 只拉 SBOM 所在的路徑（sparse）；fork 出處預設拒收 | — |
| J-9、I-12：今天現場的涵蓋率是零 | **照實寫給擁有者**（§14）：舊格式的版本做不出 SBOM，要等下一次部署；CI 產物只留 5 天，所以 CI 建出來的版本要在 5 天內記錄，或改用本機建置的那一份 | — |
| J-10、I-6：負對照還有「—」 | §13 每一列都補上；「`SBOM` job 沒有 secret、沒有 id-token」改由 lint 檢查（RS-L1）並附負對照 | — |
| J-11：GitHub 讓人透過主 repo 網址取到只在 fork 裡的 commit | OTS 的 `git+…@SHA`：CI 檢查這個 SHA 等於上游 tag `1.7.13` 指到的 commit（用 `git ls-remote --tags`），否則紅（T-OTS7） | ⚠️ 依公開研究，沒有實測 |
| J-12：殘餘的歸屬 | S-d 記進 #73；S-c、S-f 在 #405 清單點名；S-e、S-g 交擁有者確認（§14） | — |
| J-14：`ots-images.yml` 套「同一套 lint」做不到 | 寫明套哪幾條：actions 要釘 40 hex、不能有 `curl … \| sh`；syft 從 release 下載，驗 SHA-256 才執行（這條路不在發版路徑上，所以允許網址下載） | — |
| J-15、I-7：pin 退回到 ② 之前的 Batman commit | 生命週期表加一列：所有 pin PR 會紅，因為那個 commit 沒有產生器。要退回，只能退到 ② 之後的 commit | — |
| I-8：「`SBOM` 失敗會擋 PR」是過度宣稱 | 改寫：PR gate 會變紅、看得到；firmware main 沒有設必要檢查（擁有者「先不改」），真正的後盾是 `firmware-ci-watch` | — |
| I-11：attest「`sbom/` 只能有一個檔」沒有行為測試 | 把檢查抽成 firmware 的 `scripts/check-release-attest-inputs.sh`，附測試 T-CI10 | — |
| I-13：`profile.yaml` 的間接讀者 | §2a 補上：`check-hardening-env.sh`、`hardening-env-sync.yml`、`payload-manifest-sync.yml`（readers.txt §6） | readers.txt §6 |
| I-14：報告在第一份 SBOM 存入之前上線，會天天紅 | §4 調整合併順序：報告上線排在第一份紀錄之後 | — |
| I-15：更新包的大小寫錯 | 改成 127,494,722 bytes（firmware#50 的產物） | `ls -la` |
| J 的附註：列名 R1–R18 和威脅模型 §9 的 R1–R18 撞名 | 本設計一律寫「`release_sign` 第 18 列（RS-R18）」，威脅模型的編號寫「TM-R39」這種形式 | — |
| 新發現（readers.txt §3）：`fast-build.yml` 也會產出更新包 | 照實寫：它不跑 `SBOM` job，產出的更新包沒有 SBOM，`sbom-record` 會回 rc 2「這個建置沒有 SBOM」。它是開發用的手動入口，不進發版，也不進現場 | readers.txt §3 |
| 新發現（readers.txt §1）：firmware main 還留著 `build-release.yml`（tag 觸發，`contents: write`） | #405 的 firmware#50 會把它拿掉（v3 §2.7）。本單的 `SBOM` job 只在 `ekh-bcm2711` 跑，也只要 `contents: read`，在 `contents: write` 的呼叫端底下照樣能啟動 | readers.txt §1、§8 |

## 1. Prior art 與採用的結構

同 v5 §1，沒有改。來源見 [`108-prior-art.md`](108-prior-art.md) 與 [`108-stop-round3.md`](108-stop-round3.md)：in-toto 的 CycloneDX 綁定（https://github.com/in-toto/attestation/blob/main/spec/predicates/cyclonedx.md ）、SLSA 的驗證方式（https://slsa.dev/spec/v1.0/verifying-artifacts ）、獨立重建、CycloneDX 1.6、CISA 2026、grype、syft。**調查中沒有遇到專利文件。**

## 1a. 現成平台對照

| 平台 | 提供什麼 | 我們需要、它沒有的 | 來源 |
|---|---|---|---|
| OpenWrt 24.10 內建 | CycloneDX 1.4 | 對象是建置清單，不是發出去的 rootfs（Q1）；默默跳過（Q4）；沒有 Go、沒有依賴關係（Q5） | https://github.com/openwrt/openwrt/blob/openwrt-24.10/scripts/package-metadata.pl |
| syft | Go 與多數套件管理器 | 不認得 opkg（Q5） | https://github.com/anchore/syft |
| Dependency-Track | 持續監看 | 要自架伺服器 | https://docs.dependencytrack.org/ |
| grype（採用） | 用 CycloneDX 做 CVE 比對 | 只有 CPE 的元件能不能比對到 ⚠️ | https://github.com/anchore/grype |

**擁有者決定 2026-12-14：產生器自己寫**；容器的 SBOM 用 syft，CVE 報告用 grype。

## 2. 今天是怎樣

同 v5 §2，另外加上這些（都來自 readers.txt）：
- `build-firmware.yml` 的呼叫端有 7 個（§2a）。
- 每個 workflow 的權限上限（readers.txt §8）：`build-pr-*` 是 `contents: read`；`build-release.yml` 是 `contents: write`；`repro-108.yml` 沒寫，所以用 repo 預設的唯讀。
- `fast-build.yml` 也會打包更新包（`:174-176`）。

## 2a. 既有的呼叫點與讀者（以 `108-readers.txt` 為準）

| 介面 | 本單改什麼 | 所有讀者（readers.txt 的節號） | 每個讀者怎麼處理新的形式 |
|---|---|---|---|
| `build-firmware.yml`：新增 `SBOM ekh-bcm2711` job（條件：`ekh-bcm2711` 而且不是 `checks_only`），新增 `sums` output（同一個條件） | 新 job、新 output | **§1**：`build-pr-bcm2710`、`build-pr-bcm2711`（兩處）、`build-pr-halowlink2`、`build-pr-hd01v2`、`build-pr-venice`、`build-release.yml`（五處，#50 會拿掉）、`release-build.yml`（#405 分支）、`repro-108.yml`（兩處） | 其他板子：兩個條件都不成立，新 job 被跳過、`sums` 是空的，**沒有人讀它**（只有 `release-build` 會讀，它只跑 `ekh-bcm2711`）。權限：新 job 只要 `contents: read`，**每個呼叫端的上限都允許**（P5、P6）。T-CI8：每個呼叫端各跑一次都要綠燈 |
| 呼叫端讀到的整體結果 | `SBOM` 失敗時，整個被呼叫的 workflow 算失敗 | **§2**：`build-pr-bcm2711.yml:88-91`（`needs.build-ekh-bcm2711.result` → `ci-pr-verdict.sh gate`） | PR gate 變紅、看得到。firmware main 沒有設必要檢查，所以它擋不住合併；後盾是 `firmware-ci-watch` |
| job 名稱 | 新增 `… / SBOM ekh-bcm2711` | **§2**：`check-firmware-ci.py:31,91`（前綴比對）；`test-firmware-ci-watch.py:46-47,73`；`firmware-ci-watch.yml:11`（註解） | **`check-firmware-ci.py` 改成比對完整名稱 `Build ekh-bcm2711 / Build ekh-bcm2711`**，測試跟著改（T-CI7） |
| 產物名稱 | 新增 `sbom-ekh-bcm2711` | **§3**：`build-firmware.yml:325`（`firmware-${{ inputs.board }}`）；`release-build.yml`（#405，下載 `firmware-ekh-bcm2711`）；`fast-build.yml:176`；`build-board.sh:231-234`；`local-ab-tar.sh` | 只有 `release-build` 的 attest 讀 `sbom-ekh-bcm2711`。其他讀者不變 |
| 發版的檔案清單 | 6 個 | **§4**：`release-build.yml`；`release_sign.py:60` 的 `FILES`、`Ctx`、`record()`；`tests/405/` 的 RS（G4、G6、`rs_fixture.workflows()`） | 同 v5 §2a；RS 跟著改（T-RS0） |
| 更新包的 `SHA256SUMS` | 多一個讀者 | **§5**（Batman 裡讀它的地方很多：`batman-slot apply`、`card405.sh`、各種測試） | 不改它的格式；`sbom-record` 只讀不寫 |
| `profile.yaml` | 加上 `digest:` | **§6**：`profile-to-manifest.py`、`profile-to-flags.py`、`profile-to-fw4.py`、`check-payload-manifest.sh`、`check-hardening-env.sh`、`payload-stop.sh`、`hardening-env-sync.yml`、`payload-manifest-sync.yml` | T-OTS4：每一個讀者的輸出都要逐位元組不變 |
| `release_sign` 的列名 | 新增第 18 列 | **§7**：Batman 裡沒有用到 `"R18"`、`"R19"`、`"R20"` | 不會撞名。文件裡寫 RS-R18，以和威脅模型區分 |
| SBOM 的其他產生者 | 不改 | **§9**：Batman `ci.yml`（grype 掃原始碼、`sbom-action`）、`release-scan.yml`（原始碼的 SBOM） | 名字和內容都不同，R39 的說明把它們分開寫 |

## 3. 設計

### 3.1 產生器、3.2 本機建置、3.3 完整性

同 v5 §3.1–§3.3：
- 只用標準庫；
- 讀 squashfs 時用 `-lln` 檢查清單、加 `-no-wildcards`、用 `lstat` 核對；
- rc 0 / 1 / 2；
- 完整性檢查有八條。

本機建置只對 `ekh-bcm2711` 跑。

### 3.4 firmware CI（照 P1–P6 的實測）

- **build job**：
  - 在 `rm -rf witness-root` 之前，先輸出 `go-version-m.txt`；
  - **只在 `ekh-bcm2711` 而且不是 `checks_only` 時**，把產物資料夾裡五個檔的 SHA-256 寫成 job output `sums`，並由 `workflow_call.outputs` 傳出去（P1）。
- **`SBOM ekh-bcm2711` job**：
  - `needs: build`；條件與上面相同；
  - **`permissions: contents: read`**（P5、P6），沒有任何 secret；
  - 產生器從 pin 用 `git fetch` 取得；
  - 跑兩次比對、比對 Go 的集合、比對 fixture；
  - 只上傳 `sbom-ekh-bcm2711`；
  - 每一步都有逾時。
- **`release-build.yml` 的 attest**（檢查抽成 `scripts/check-release-attest-inputs.sh`，附測試 T-CI10）：
  1. 下載 `firmware-ekh-bcm2711` 到 `out/`，下載 `sbom-ekh-bcm2711` 到 `sbom/`；
  2. `sums` 必須**恰好五行**，每一行是 `<64 hex>  <名字>`，名字的集合**剛好等於** `ab-payload-ekh-bcm2711.tar.gz boot.img boot.sig root.squashfs kernel.config`；`sums` 是空的、少一行、多一行或格式不對 → 停下，不做證明（T-CI9）；
  3. `out/` 裡這五個檔的 SHA-256 要等於 `sums`；
  4. `sbom/` 裡恰好只有一個一般檔 `sbom.cdx.json`；
  5. 這些都過了，才改名、搬檔、對六個檔做證明；上傳的檔案清單與 `SHA256SUMS.release` 都要包含 SBOM。

**被攻破的 `SBOM` job 能做什麼**（P2、P3 實測過）：
- 它可以覆蓋 `firmware-*` 這個產物，但 attest 比對 `sums` 時會發現；
- 它可以交出一份內容說謊的 SBOM：雜湊會被 RS-R18 綁住，能說謊的只剩元件清單，這和 R-a 是同一個風險；
- 它拿不到 `key-build`，也拿不到 `id-token`（後者只在 attest job，`release-build.yml:40-43`）。

### 3.5 發版：第六個檔、RS-R18、保留位置、`record()`

1. **`Ctx`**：讀檔、算雜湊時，把 `sbom.cdx.json` 的 bytes（16 MB 以內）留在記憶體；之後 RS-R18 與 `record()` 都只用這一份。
2. **RS-R18**（放在 R9 之後、`r1_confirm` 之前），只讀 JSON：
   - 嚴格 UTF-8；拒絕重複的 key、NaN 與 Infinity；巢狀深度上限 64，碰到 `RecursionError` 或 `ValueError` 就拒；
   - `bomFormat` 與 `specVersion` 要對；
   - `metadata.component.hashes` 裡**恰好一個** SHA-256，等於 R6 驗過的 `root.squashfs`；
   - 名為 `boot.img` 的子元件**恰好一個**，雜湊等於 R6 驗過的 `boot.img`；
   - 版本等於 R9 讀到的版本；
   - `tools` 裡名為 `image_sbom.py` 的元件**恰好一個**，版本等於 R8 的 pin。
3. **保留位置**：在 `r1_confirm` 之後、**YubiKey 之前**，執行 `mkdir(releases/<v>, exist_ok=False)`。
   - 資料夾已經存在 → 拒簽：「`releases/<v>` 已存在：上一次簽章中途中斷，或這個版本已經簽過」，並印出人工處理的步驟：
     1. 對照 `sign-records.jsonl` 與本機 log；
     2. 兩邊都沒有這個版本 → 刪掉這個資料夾再簽；
     3. 有記錄 → 這個版本已經簽過，不要重簽（R10）。
   - 這樣，簽完但還沒寫完紀錄時中斷，下一次就會在 YubiKey 之前被擋下（RS-REC2、RS-REC3）。
4. **`record()`**：
   - 先寫 `rd` 裡的檔案：`manifest.cbor`、`record.json`、證明，以及 **`sbom.cdx.json`（用記憶體裡那份 bytes）**；
   - 再寫 `out/`；
   - 再寫 jsonl；
   - 最後寫 log。

   commit 與 push 仍然由擁有者手動做。
5. **lint（RS-L1，⑥ 才合併）**：
   - `release-build.yml` 有六個 subject，並呼叫 `check-release-attest-inputs.sh`；
   - `build-firmware.yml` 的 `SBOM` job 的 `permissions` 只有 `contents: read`，沒有用到任何 `secrets.`。

### 3.6 Batman-P：存檔與 CVE 報告

**`sbom-record.py` 的輸入契約**（在 v5 §3.6 之外再加這些）：
- **更新包**：
  - 檔案 ≤ 1 GB，gzip 解壓後總量 ≤ 2 GB；
  - 成員 ≤ 16 個，pax 標頭 ≤ 64 KB；
  - 第一個成員必須是一般檔 `SHA256SUMS`（≤ 64 KB）；
  - 必須有 `root.squashfs` 與 `boot.img` 兩個成員，邊讀邊算雜湊，不落地；
  - 遇到連結、重複的成員、`..`、絕對路徑 → 拒絕。
- **`--ci-run <id>`**：
  1. 工具自己用 `gh run download <id> -n sbom-ekh-bcm2711` 下載到暫存資料夾，必須和 `--sbom` **逐位元組相同**；
  2. 用 `gh api` 讀這個 run 的 event、repository、head_repository、head_branch、head_sha；
  3. 標為 `main 的 run` 的條件：head_repository 是 `winson3QQ/firmware`、event 是 `push` 或 `workflow_dispatch`、head_branch 是 `main`，而且 `gh api compare main...<head_sha>` 的結果是 `identical` 或 `behind`；
  4. 是 PR 的 run → 標「PR 的 run」；head_repository 是 fork → **拒絕**（要收，得加 `--allow-fork`，並標「來自 fork」）；
  5. `gh` 任一步失敗、或產物已過期 → 拒絕，並提示「不帶 `--ci-run` 時，只能記成本機建置」。
- **不給 `--ci-run`**：記成 `local（擁有者自述）`。
- **存放路徑的 key、resolve 檢查、不覆蓋**：同 v5。
- **舊格式的更新包、`fast-build` 建出來的更新包**：rc 2「這個建置沒有 SBOM」。

**`cve-report.yml`**（在 v5 之外再加這些）：
- checkout 只拉 `releases/`、`field/`、`ots/` 與 canary（sparse checkout），並設 `persist-credentials: false`；
- grype 開啟 `db.validate-age`（資料庫超過 5 天就失敗）；
- 何時變紅：同 v5（grype 失敗、資料庫拿不到、canary 失效、某份 SBOM 0 個元件、一份 SBOM 都沒有）；
- 摘要列出涵蓋了哪些版本、各自的出處，並寫明「沒有記錄的現場版本、沒有 push 的紀錄，都是未知」。

### 3.7 OTS 映像

同 v5 §3.7，再加上：
- `git+…@SHA` 這個 SHA 必須等於上游 tag 指到的 commit，CI 用 `git ls-remote --tags` 檢查（T-OTS7）；
- 這個 workflow 的 lint 規則寫明三條：
  - actions 一律釘 40 hex；
  - 不得有 `curl … | sh`；
  - syft 只能從它的 release 下載，驗 SHA-256 之後才執行。

### 3.8 不做的

同 v5 §3.8：燒卡（#405）、簽章端的隔離（#405）、CVE 擋關、App、Dependency-Track、`release-scan` 的釘選。另外：**`fast-build.yml` 不產 SBOM**（開發用，不進發版也不進現場）。

## 4. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 首次（install / first run）：第一次 `rel` | 5 個檔 | 6 個檔：`sums` 比對、保留位置、RS-R18、`record()` | RS-R18-ok、RS-REC1 |
| 首次：本機建置 | 沒有 SBOM | 有 SBOM（只有 Pi 4） | T-BB1、T-BB2 |
| 首次：報告第一次跑 | 沒有 | 在第一份 SBOM 記錄之後才上線（見合併順序） | T-CVE4 |
| 啟動（start）：每個 PR、每個呼叫端 | — | `ekh-bcm2711` 跑 `SBOM` job；其他板子跳過；每個呼叫端都能正常啟動 | T-CI8 |
| 停止 / clean stop | — | 不適用 | — |
| 重跑（restart） | — | 每次 run 各自成立 | RS-R18-rootfs |
| 升級（upgrade）、OTA | — | 不適用 | RS 既有 |
| 降版（downgrade）：舊版 `release-sign` 收到 6 個檔 | — | 照常簽，不存 SBOM | T-RS-old |
| 降版：新版 `release-sign` 收到 5 個檔 | — | rc 2 | RS-R18-missing |
| 降版：firmware 的 pin 退回到 ② 之前的 Batman | — | 那個 commit 沒有產生器 → `SBOM` job 紅 → 所有 pin PR 都紅。只能退到 ② 之後的 commit | T-CI8 的一例 |
| **合併順序** | — | ① #405 合併。② Batman：產生器、`sbom-record`、`FILES` 加 RS-R18、保留位置、`record()`、`check-firmware-ci.py` 改成完整名稱、rs_fixture、`ots-images.yml`、文件（**不含 lint**）。③ firmware：`sums`、`SBOM` job、`check-release-attest-inputs.sh`、attest、`build-board.sh`、pin 指到 ②。④ 擁有者記錄第一份 SBOM（第一次部署 ③ 之後建出來的版本時）。⑤ Batman-P：`cve-report.yml`。⑥ Batman：RS-L1 的 lint。②→③ 之間不能發 `rel`（目前沒有排定）。⑥ 排在最後，所以 ②–③ 期間 #255 的 pin PR 不受影響 | 文件 |
| 當機（crash） | — | rc 1 或 2，stdout 是空的 | T-G7 |
| 斷電（power）：簽完、還沒寫完紀錄 | 重簽時會在 YubiKey 之後丟例外 | 保留位置已經建好 → 下一次在 YubiKey 之前就拒，並印出人工處理的步驟 | RS-REC2、RS-REC3 |
| 依賴（dependency）不回應或很慢 | — | 都有逾時；用到它的那一步紅 | T-CVE2、T-OTS3 |
| 依賴：產生器本身壞掉 | — | 所有 Pi 4 的 PR gate 都紅，`firmware-ci-watch` 會看到 | T-CI7 |
| 平台（platform） | — | 簽章電腦只讀 JSON；CI 與本機建置才跑產生器 | T-BB1 |

## 5. 假設與證據

| # | 依賴的行為 | 證據 |
|---|---|---|
| A1–A7 | 同 v5 | 同 v5 |
| A8 | `workflow_call.outputs` 會把 job output 傳到呼叫端 | **實跑 P1**（run 49241049967，`108-ci-probe.md`）；呼叫端讀法與 `build-pr-bcm2711.yml:88-91` 相同 |
| A9 | 同一個 run 裡的 job，可以覆蓋另一個 job 的產物 | **實跑 P2** |
| A10 | job output 只有那個 job 自己寫得到 | GitHub 文件；P3：覆蓋產物之後，`sums` 仍是原值 |
| A11 | 只有 `contents: read` 也能下載同一個 run 的產物；要 `actions: read` 的 job 會讓 run 起不來 | **實跑 P6、P5**（run 49241174338 `startup_failure`）；呼叫端的上限見 `build-pr-bcm2711.yml:16-17` 等（readers.txt §1） |
| A12 | grype 能比對只有 CPE 的元件 | ⚠️ T-CVE1、canary |
| A13 | `profile.yaml` 的讀者不受影響 | ⚠️ T-OTS4 |
| A14 | API 回報的 job 名稱是「呼叫端 / 被呼叫端」 | **實跑 P4** |

## 6. 擁有權

| 資源 | 唯一的寫入者 | 唯讀 |
|---|---|---|
| `image_sbom.py`、`sbom-record.py`、fixture | Batman PR | CI、`build-board`、擁有者 |
| CI 的 `sbom.cdx.json` | `SBOM` job | attest |
| `sums` output | build job | attest |
| 本機的 `sbom.cdx.json` | `build-board.sh` | `sbom-record` |
| Batman-P 的 `releases/<v>/sbom.cdx.json` | `record()` | 報告 |
| Batman-P 的 `field/`、`ots/` | `sbom-record` | 報告 |
| Batman-P 的 commit 與 push | 擁有者 | — |
| `profile.yaml` 的 `digest`、`Dockerfile`、`requirements.lock` | Batman PR | `ots-images`、`build-arm64.sh` |
| `check-firmware-ci.py` 的比對規則 | Batman PR | `firmware-ci-watch.yml` |
| `check-release-attest-inputs.sh` | firmware PR | `release-build.yml` 的 attest |
| OTS 的那一組映像 | `ots-images` 的 build job | attest、`sbom-record`、#405 的燒卡 |

本單不碰 #255 session 的檔案。`release_sign.py` 是 #405 的檔，屬於本 session。

## 6a. 契約

| 介面 | 寫入 / 讀取 | 格式 | 缺、舊、壞的時候 | 誰寫得到 | 讀者的測試 |
|---|---|---|---|---|---|
| C1 SBOM | 產生器 → R18、`sbom-record`、grype | §3.1、§3.5 | 拒簽 / 拒絕 / 紅 | CI（R-a）、本機 | RS-R18-*、T-REC-*、T-CVE1 |
| C2 產生器的命令列 | Batman → CI、`build-board` | §3.1 | rc 1 / 2 | Batman PR | T-G3、T-G4 |
| C3 opkg、buildinfo、boot.img、戳記 | 建置 → 產生器 | Debian control 格式、Go 1.18+ buildinfo、FAT、`KEY=value`（v5 §3.1） | rc 1 | 建置 | T-G1、T-CI2 |
| C4 `sums` | build job → attest（`check-release-attest-inputs.sh`） | **恰好五行** `<64hex>  <名字>`，名字集合固定 | 缺、空、多、少、格式錯、雜湊不符 → 停下，不做證明 | build job（P3：其他 job 改不了） | T-CI9、T-CI5 |
| C5 R18 | `release_sign` | §3.5 | 拒簽 | — | RS-R18-* |
| C6 `sbom-record` 的輸入 | 擁有者 → `sbom-record` | §3.6（`--ci-run` 時由工具自己下載並逐位元組比對） | 拒絕 | 任何建置（含 fork 的 PR） | T-REC1–8 |
| C7 `field/`、`ots/`、`record.json` | `sbom-record` → 報告 | §3.6 | — | 擁有者的工具 | T-CVE5 |
| C8 OTS 的那一組映像 | `ots-images` → #405 的燒卡、`sbom-record` | 三個 tar 帶 `RepoTags`；manifest 只寫裸檔名 | — | main 的 dispatch | T-OTS2 |
| C9 PR gate 的結果 | `build-firmware`（含 `SBOM` job）→ `ci-pr-verdict.sh gate` | `success` 或其他 | SBOM 失敗 → gate 紅（firmware main 沒有必要檢查；後盾是 `firmware-ci-watch`） | CI | T-CI8 |
| C10 build job 的名稱比對 | `check-firmware-ci.py` | 完整名稱 `Build ekh-bcm2711 / Build ekh-bcm2711`（P4 的格式） | 找不到 → 回報 build 沒過 | Batman PR | T-CI7 |

## 6b. 指令 × 欄位

| 寫入者 | 欄位 | 秘密？ | 來自網路？ | 可退回？ |
|---|---|---|---|---|
| 產生器 | SBOM | 否 | 否 | 重跑 |
| build job | `sums` | 否 | 否 | 每次 run 各自一份 |
| `release_sign`（`record()`） | `releases/<v>/sbom.cdx.json` | 否 | 否 | 只附加 |
| `sbom-record` | `field/`、`ots/` | 否 | `--ci-run` 時讀 GitHub API | 用 git 退回 |
| `ots-images` | 映像組、SBOM | 否 | 是 | 重建 |
| `cve-report` | 報告 | 漏洞清單（私有） | 是 | 每天重寫 |

## 6c. 功能 × 功能

| A | B | 交互 |
|---|---|---|
| R18 | R6、R8、R9 | R18 排在它們之後 |
| 簽章前檢查 `releases/<v>` | R1、R10 | 三者互補：R10 看紀錄檔，這裡看資料夾 |
| `SBOM` job | PR gate | 失敗會擋 PR（刻意的） |
| 新的 lint | 其他軌的 pin PR | lint 最後才合併（§4） |
| `sums` | `upload-artifact overwrite` | 比對讓覆蓋這一招失效（P2、P3） |
| `SBOM` job | 其他板子的 PR | 條件不成立 → 跳過；`sums` 空、沒有讀者 |
| `SBOM` job | #255 的 pin PR | pin 在 ② 之後就綠；退回 ② 之前會紅 |
| 保留位置 | R10、`record()` | 保留在 YubiKey 之前；R10 看紀錄、保留看資料夾 |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`（v4.10）：**本單不新增狀態、不新增轉換、不改節點程式、不碰燒卡。**

| 節點狀態 | 本單 | 擁有者看到什麼 |
|---|---|---|
| 未上電 → 開機中（初始） | 不適用 | 不變 |
| F1 未認領 | 不適用 | 不變 |
| F3 已認領 | 不適用 | 不變 |
| F4 成員 | 不適用 | 不變 |
| F5 凍結 | 不適用 | 不變 |
| F6 恢復原廠中 | 不適用 | 不變 |
| 試用槽（S-slot） | 不適用：SBOM 不進更新包 | 不變 |
| S-ota | 不適用 | 不變 |
| T2、T8、S-p6 | 不適用（燒卡在 #405） | 不變 |

## 6e. DFD 與信任邊界

同 v5 §6e（F14 的節點那一側不變）：
- B14 上游：F-108a（多了 `sums` 比對）、F-108a′；
- F-108b（`sbom-record` 自己下載並比對出處）；
- F-108c（sparse checkout）；
- F-108d；
- B8、B9、B15 本單不改。

## 6f. STRIDE

| 元件 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| SBOM（F-108a） | R2–R6 擋 | 覆蓋產物 → `sums` 擋（P2、P3）；描述的是另一份檔 → RS-R18 擋；CI 說謊 → R-a | 紀錄 | 公開 repo 的產物 5 天內看得到 | `SBOM` job 失敗 → PR gate 紅 | job 只有 `contents: read`、沒有 secret（RS-L1） |
| RS-R18（F-108a′） | — | 嚴格 JSON；bytes 只讀一次 | 拒簽訊息 | — | — | 只用 Python 解析 JSON |
| 保留位置 | — | 中斷後重簽 → 在 YubiKey 之前就擋 | 印出處理步驟 | — | 要人處理 | — |
| `sbom-record`（F-108b） | 冒充出處 → 工具自己下載、逐位元組比對；fork 拒收 | 惡意的 tar → 有上限、只串流讀、成員有檢查；路徑穿越 → 白名單加 resolve | git | — | 超大檔 → 上限 | 以擁有者身分執行 |
| 報告（F-108c） | 只讀自己的 repo | 假資料庫 → canary 與資料庫年齡檢查（只少幾條：殘餘 S-g） | workflow 紀錄 | 私有；sparse checkout | 拿不到資料庫 → 紅 | `contents: read` |
| OTS（F-108d） | digest 與雜湊；`@SHA` 對上游 tag | 我們自己釘了壞版本：S-e | 來源證明 | — | 上游拒絕 → 紅 | build job 沒有 `id-token` |
| B8、B15 | 本單不改 | — | — | — | — | — |

## 7. 機制狀態機與閉環檢查

狀態是「一次發版的產物停在哪裡」，同 v5。圖：[`108-sbom-states.svg`](108-sbom-states.svg)。

**狀態**：P0 初始（未上電）、P1 建好、P2 過期、P3 已簽。

**轉換**

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| P0 | [build、`SBOM` job 都成功，attest 的 `sums` 一致] / 做來源證明 | P1 |
| P0 | [任一項失敗] / 紅 | P0 |
| P1 | [過了 5 天] / 刪除 | P2 |
| P1 | [R1–R18 都過，擁有者確認，`mkdir releases/<v>` 成功（YubiKey 之前）] / 簽章、寫紀錄 | P3 |
| P1 | [`releases/<v>` 已經存在] / YubiKey 之前就拒簽，印出處理步驟 | P1 |
| P1 | [任一列不過] / 拒簽 | P1 |
| P2 | [要簽] / rc 2 | P2 |
| P2 | [重建] / 新的 run | P1 |

**迴圈**：每個迴圈都要人觸發，所以都有上限。
- P1 → P1：若是 `releases/<v>` 已存在而拒簽，出路是人去核對：比對 log 與紀錄，依 #405 既有的處理方式。

**死路**：P2，出路是重建。

## 8. 依賴元件在每個狀態做什麼

同 v5 §8，以下兩列改過：

| 狀態 | 依賴元件 | 這個狀態持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| P0（產生器壞了） | 所有 Pi 4 的 PR gate、`firmware-ci-watch` | 變紅（不是必要檢查，擋不住合併） | gate 紅、watch 回報 | 修 Batman | T-CI7 |
| P1（保留位置已存在） | `release-sign` | YubiKey 之前就拒 | 印出處理步驟 | 人照步驟處理 | RS-REC3 |

## 9. 中斷表

**產生器**：同 v5。

**`release_sign` 的簽章**：保留位置 → YubiKey → `rd` 裡的檔 → `out/` → jsonl → log。

| 中斷在 | 留下什麼 | 下一次 |
|---|---|---|
| 保留位置建好之後（斷電；TERM、INT、HUP） | 空的或寫了一半的 `releases/<v>/`；可能已經有一份簽好的 S 在記憶體裡（不會落地） | 拒簽，印出處理步驟；不會簽出第二份 S |
| jsonl 寫完、log 還沒寫 | 既有的狀態 | 既有的 R1 會拒 |

**`sbom-record`**：暫存資料夾（`gh run download` 用）→ 比對 → 寫入。中斷會留下暫存資料夾，名字是隨機的，`finally` 會清掉；寫到一半的資料夾，下一次會被當成「已存在」而拒絕，要人刪掉。**沒有掛載、沒有鎖。**

**attest**：比對沒過，就什麼都不做。

## 10. 跨元件對話（階梯圖）

檔案：[`108-ladders.mmd`](108-ladders.mmd)，L8–L10 照本版更新。

**L8**：build（`sums`，P1）→ `SBOM` job（`contents: read`，P6）→ attest（`check-release-attest-inputs.sh`）→ 擁有者（保留位置在 YubiKey 之前、RS-R18 只讀 JSON）。
- 跨越 **B14 上游**的箭頭：attest → 擁有者電腦、擁有者電腦 → GitHub。
- CI 裡各 job 之間不算跨信任邊界：它們在同一個 run、同一個 repo 的權限之下。被攻破的 job 能做的事，P2、P3 實測過，由 `sums` 擋住。
- 限制：產物保留 5 天（`build-firmware.yml:359`）；1024 個 subject（`actions/attest`）；JSON 16 MB。
- 畫出的情況：
  - 不回應：產物過期；
  - 拒絕：RS-R18、保留位置已存在；
  - 中途重開：保留位置在 YubiKey 之前就擋；
  - 惡意但格式正確：覆蓋產物（`sums` 擋）、SBOM 描述另一份檔（RS-R18 擋）、整個 run 說謊（R-a）。
- 結束時：R 以為「這份 SBOM 是這次 run 產出的，描述的就是這兩個檔」，實際能證明的也就是這些。

**L9**：`sbom-record`（自己下載並比對出處）→ Batman-P → 報告。
- 跨越的邊界：不受信任的更新包與 SBOM 進到擁有者電腦（F-108b）；grype 資料庫進到私有 repo 的 workflow（F-108c）。
- 畫出的情況：
  - 惡意的輸入（fork、出處不符、tar 超過上限、路徑穿越）→ 拒絕；
  - 沒有任何 SBOM → 紅；
  - canary 失效、資料庫太舊 → 紅；
  - 資料庫不回應 → 紅；
  - 中途重開 → 重來。
- 結束時：擁有者可能以為「沒有 CVE 就是乾淨」；實際上那只是某個時間點的快照，掃不到的、沒記錄的，都是未知。

**L10**：`ots-images`。
- 跨越的邊界：上游進到 CI（F-108d）。
- 畫出的情況：上游拒絕、不回應、雜湊不符、`@SHA` 不是上游 tag 的 commit、中途重開、我們自己釘了壞版本（S-e）。
- 結束時：#405 拿到的是 main 上手動觸發、經過證明的那一組。

## 10a. 重開與等待

本單不會讓任何節點重開。它不改節點程式，SBOM 也不進更新包，沒有東西需要重開才生效。下表每一列都是 0 次重開，原因相同：都在 CI 或擁有者電腦上執行。

| 情況 | 動作 | 重開次數 | 擁有者看到的等待 | 來源 |
|---|---|---|---|---|
| 每次 Pi 4 的 firmware 建置 | `SBOM` job | 0 | 拆 rootfs 約 3 秒、掃 4554 個檔約 0.4 秒，兩次再加上 apt 安裝與下載產物；估計 2–3 分鐘 ⚠️ 第一次 PR 再量 | WSL 實測 2026-12-14：`unsquashfs 2.87 s`、`python walk+hash 0.40 s`；probe 的 job 各不到 1 分鐘（run 49241049967） |
| 簽章 | RS-R18 | 0 | 不到 1 秒 | 只解析 JSON |
| `sbom-record` | 串流算雜湊，加上 `gh run download` | 0 | 幾秒到幾十秒 | 更新包 127,494,722 bytes（firmware#50） |
| 每天的報告 | grype | 0 | 不用等 | — |

## 11. 安全

**資產**：SBOM 的完整性、發版的可用性、簽章電腦（本單只加了讀 JSON）、漏洞清單的機密性、`key-build`。

**攻擊面的變化**：
1. 簽章電腦：讀 JSON，有上限；
2. `sbom-record`：串流讀不受信任的更新包，加上 JSON，有完整的輸入契約；
3. CI 的 `sbom` job：解析我們自己的產物，權限最小；
4. attest：比對 `sums`；
5. `ots-images`：上游釘住。

**特權**：
- 簽章電腦與 `sbom-record`：擁有者的身分，不需要 root。
- CI 的 `SBOM` job：`contents: read`、`actions: read`，沒有 secret。
- 被攻破時能做什麼：
  - `sbom` job：最多交出一份說謊的元件清單（R-a），覆蓋產物會被 `sums` 擋下；
  - 不受信任的更新包：在 `sbom-record` 只能讓它拒絕，或在報告裡被標示。

**秘密**：沒有新的秘密。SBOM 不含秘密（T-S1）。

**失敗方式**：產生器、`sums`、R18、`sbom-record` 都是 fail-closed；報告只報告、不擋（D3）。

**逐一看各 actor**：
- **遠端攻擊者**：只能走供應鏈，也就是上游。
- **本機無特權程序**：
  - 簽章電腦：只碰到 JSON，雜湊被 R6 綁定；
  - 擁有者電腦（`sbom-record`）：可以改它讀的檔，但讀進來的內容都會被當成不受信任的資料檢查。
- **被攻破的元件**：
  - `sbom` job：見上面「特權」；
  - fork 的 PR：它的 SBOM 會被標示為「來自 fork」；
  - grype：canary。
- **實體取得**：不適用。燒卡在 #405。
- **供應鏈**：這正是本單的主題。釘選見 O7；我們自己升級時釘了壞的版本，是殘餘 S-e。
- **我們自己的錯**：
  - 漏列元件：§3.3、T-CI2；
  - 讀者漏列：§2a，由兩位審查員查證；
  - lint 擋到別軌的 PR：§4 的合併順序；
  - 重複簽章：簽章前檢查；
  - 公開漏洞清單：O4。

**v6 的修正**：
- `SBOM` job 只有 `contents: read`（P5、P6），被攻破時能做什麼已經實測（P2、P3）；
- `sbom-record` 的 `--ci-run` 改成工具自己下載並比對；
- 「我們自己的錯」多三條：權限設錯讓 run 起不來（T-CI8）、呼叫端漏列（改用 `readers.sh` 機器列舉）、job 名稱判斷錯（改成比對完整名稱）。

**殘餘**（寫進 `255-threat-model.md` §10 第 20 條）：
- **S-b**：簽章端既有的解析 → #405。
- **S-d**：套件內的檔在安裝後被換掉 → #73。
- **S-e**：我們自己釘了壞的版本 → 交擁有者確認（§14）。
- **S-g**：漏洞資料庫只少了幾條，canary 抓不到 → 交擁有者確認（§14）。
- **R-a 的範圍**包含 SBOM。
- S-c、S-f 隨燒卡搬到 #405。

**負向測試**：見 §13，每一列都寫了負對照。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | **不改**：節點的狀態、轉換、程式都沒有變 |
| 威脅模型 `255-threat-model.md` | 加上 F-108a、a′、b、c、d；§10 第 20 條加上 S-d、S-e、S-g，並註明 R-a 包含 SBOM；TM-R39 加上「客戶可以要求 SBOM，自己比對雜湊；Batman 原始碼的 SBOM（`release-scan`）是另一份」。用 RS-R18 與 TM-R39 的寫法，避免和威脅模型的 R 編號撞名 |
| 安全架構 `security-architecture.md` | 改 §16「供應鏈」那一列；金鑰表與不變量不改 |
| 階梯圖 | `108-ladders.mmd`；在 `405-ladders.mmd` 的 L5 加一行指過來 |
| `405-signed-boot-design-v3.md` §2.7、`405-trace.md` §12 | 6 個檔、`sums`、保留位置、RS-R18、lint（和實作 PR 一起改） |

**何時更新**：設計凍結時，在同一個 PR 裡改好；`lifecycle-states.md` 不改。

## 13. 測試（追溯表的雛形）

fixture 同 v5。**每一列都寫明負對照（拿掉哪一道防線，測試就會變紅）。**

| 列 | 證明什麼 | 測試 | 負對照 |
|---|---|---|---|
| T-G1 | 真的 rootfs 列得完整 | firmware CI | 產生器不存在 → 紅 |
| T-G2 | 換暫存資料夾、換時區，結果相同 | fixture | 序號改成隨機 → 不同 |
| T-G3 | 八條完整性檢查，各一例 rc 1 | fixture 的變體 | 拿掉其中一道 → 那一例變成 rc 0 |
| T-G4 | 環境錯誤時 rc 2 | fixture | 拿掉 rc 的對應 → 變成 rc 1 |
| T-G5 | 符合 CycloneDX schema | Batman `ci.yml` | 刪一個必填欄位 → 紅 |
| T-G7 | 收到訊號時會清理，不跟著連結走 | 單元測試 | 改用 `rmtree` → 外面的檔被刪 |
| T-SEC1–3 | 構造的 ELF、squashfs、boot.img | fixture 的變體 | 拿掉長度檢查、`-no-wildcards`、檔名檢查 |
| T-CI1 | 跑兩次的比對真的會擋 | 注入非決定性 | 拿掉 `cmp` → 綠 |
| T-CI2 | Go 的集合與內容 | firmware CI | buildinfo 不對齊的 fixture → 紅 |
| T-CI3 | 和 fixture 的期望值相同 | CI | 期望值改一個位元組 → 紅 |
| T-CI5 | 覆蓋產物會被 `sums` 擋下 | **已實跑**（P2、P3）；實作後在 firmware 的實驗分支再跑一次真的 workflow | 拿掉比對 → 被證明 |
| T-CI6 | `repro-108` 也會跑 `SBOM` job | CI | 拿掉條件裡的 `repro` → 沒跑 |
| T-CI7 | `check-firmware-ci.py` 用完整名稱比對 | `test-firmware-ci-watch.py`：job 清單是「build 失敗、SBOM 成功」 | 改回前綴比對 → 錯判成通過 |
| T-CI8 | 7 個呼叫端都能啟動、都綠燈（其他板子跳過 `SBOM` job） | 第一個 firmware PR 帶上所有板子的觸發路徑，加上手動跑 `repro-108` | 把 `SBOM` job 的權限改回 `actions: read` → `startup_failure`（P5） |
| T-CI9 | `sums` 是空的、少一行、多一行、名字不對 → attest 停下 | `check-release-attest-inputs.sh` 的單元測試 | 改成逐行迴圈 → 空的 `sums` 也通過 |
| T-CI10 | `sbom/` 有兩個檔或有連結 → 停下 | 同上 | 拿掉檢查 → 通過 |
| T-BB1 | 本機建置會產生 SBOM；產生器失敗 → 建置失敗 | `test-build-board-wbox.sh` | 拿掉這一步 → 沒有 SBOM 也通過 |
| T-BB2 | Pi 3 不跑產生器 | 同上 | 拿掉板子條件 → Pi 3 建置失敗 |
| T-RS0 | rs_fixture 產生 6 個檔；G4、G6 跟著改 | RS | 回到 5 個檔 → R2 rc 2 |
| RS-R18-ok | 正常情況 → 通過 | RS | 把 `FILES` 拿掉 SBOM → rc 2 |
| RS-R18-missing | 缺 SBOM → rc 2 | RS | 拿掉 `FILES` 的檢查 → 走到 RS-R18 才失敗 |
| RS-R18-rootfs | rootfs 的雜湊不同 → 拒 | RS | 把 r18 從 `CHECKS` 拿掉 → 被簽 |
| RS-R18-boot | `boot.img` 不同，或有兩個 `boot.img` → 拒 | RS | 同上 |
| RS-R18-ver | 版本不同 → 拒 | RS | 同上 |
| RS-R18-tool | 產生器的 commit 不是 pin → 拒 | RS | 同上 |
| RS-R18-json | 超過 16 MB、重複的 key、NaN、不是 UTF-8、太深、有兩個 SHA-256 → 拒 | RS | 逐項拿掉該道檢查 → 通過 |
| RS-R18-bytes | 驗過之後才把檔案換掉 → `record()` 寫的仍是驗過的那份 bytes | RS（在 R6 和 `record()` 之間換檔） | 改成重新讀檔 → 寫進去的是換過的檔 |
| RS-REC1 | `releases/<v>/sbom.cdx.json` 存在 | RS | 拿掉這一步 → 沒有 |
| RS-REC2 | 保留位置已存在 → 在 YubiKey 之前就拒（假的簽章器記錄呼叫次數 = 0） | RS | 把保留位置移到簽章之後 → 簽章器被呼叫 |
| RS-REC3 | 拒絕訊息含人工處理的步驟 | RS | — |
| T-RS-old | #405 版本的 `release_sign` 收到 6 個檔 → 照常簽，不存 SBOM | RS | 不適用（這是在記錄舊版的行為） |
| RS-L1 | lint 在這些情況拒絕：少了 SBOM subject、少了 attest 的檢查、`SBOM` job 有多的權限、用到 `secrets.` | RS（⑥） | 拿掉 lint → 通過 |
| T-REC1 | `field` 的雜湊不符 → 拒 | 單元測試 | 拿掉比對 → 寫入 |
| T-REC2 | 舊格式或 `fast-build` 的更新包 → rc 2 | 單元測試 | 拿掉「沒有 `boot.img`」的檢查 → 寫進去一份錯的紀錄 |
| T-REC3 | 版本字串造成路徑穿越 → 拒 | 單元測試 | 拿掉白名單 → 寫到 `field/` 外面 |
| T-REC4 | 已存在 → 拒 | 單元測試 | 改成覆蓋 → 舊的不見了 |
| T-REC5 | tar 超過上限、成員不對、有連結、缺成員 → 拒 | 單元測試 | 逐項拿掉 |
| T-REC6 | `--ci-run` 是 fork → 拒；加 `--allow-fork` → 標「來自 fork」 | 單元測試（假的 `gh`） | 拿掉 fork 的判斷 → 標成「main 的 run」 |
| T-REC7 | `--ci-run` 給錯 run，或 SBOM 被換過 → 拒（下載下來的不一樣） | 單元測試（假的 `gh`） | 拿掉逐位元組比對 → 標成「main 的 run」 |
| T-REC8 | `ots` 的 tar 雜湊不符 → 拒 | 單元測試 | 拿掉比對 → 寫入 |
| T-CVE1 | 比對結果、掃不到的數量 | 第一次執行，數字記到 #108 | — |
| T-CVE2 | 資料庫拿不到、逾時、超過 5 天 → 紅 | 錯的網址、很短的逾時、舊的資料庫 | 改成忽略錯誤 → 綠 |
| T-CVE3 | canary 沒被掃出 CVE → 紅 | 把 canary 裡的 CPE 拿掉 | 拿掉 canary 的檢查 → 綠 |
| T-CVE4 | 一份 SBOM 都沒有 → 紅 | 空的狀態 | 拿掉這條 → 綠 |
| T-CVE5 | 摘要列出涵蓋的版本與出處 | 第一次執行 | 拿掉出處欄 → 摘要沒有出處 |
| T-OTS1–5 | 同 v5 | `ots-images` | 同 v5 |
| T-OTS7 | `@SHA` 不是上游 tag 的 commit → 紅 | PR 一次 | 拿掉檢查 → 綠 |
| T-S1 | SBOM 不含秘密 | 單元測試 | fixture 放一把假的私鑰 → 紅 |

## 14. 要擁有者決定或知道的

1. **今天現場的涵蓋率是零（照實告知）。** 現場的版本都是舊格式，建出來時還沒有產生器，同一個 commit 重建也做不出 SBOM。所以要等下一次部署 ③ 之後建出來的版本，報告才會開始涵蓋現場。CI 建出來的版本，產物只留 5 天，要在 5 天內記錄；本機建置的不受這個限制。
2. **殘餘 S-e**：我們升級時，自己釘了一個有問題的上游版本（digest 或雜湊是我們給的）。靠 PR 審查與每天的報告發現。請確認你接受。
3. **殘餘 S-g**：漏洞資料庫只少了幾條時，canary 抓不到。靠資料庫年齡檢查與 grype 自己的簽章驗證減低。請確認你接受。

## 15. 不在本單

同 v5 §15：燒卡與 p6（#405）、簽章端的隔離（#405）、App 的 SBOM、CVE 門檻與 VEX、#151、#73、repo 私有化、Dependency-Track、`release-scan` 的釘選。
