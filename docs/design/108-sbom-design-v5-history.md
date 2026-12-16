# #108 映像與容器的 SBOM：設計 v5

2026-12-14。需求：#108 的「簽章與 SBOM」、#73 第 4 關。本單只動建置、發版工具與 CI，**節點上的程式一行都不改**。

相關文件：
- [`108-prior-art.md`](108-prior-art.md)
- [`108-stop-round3.md`](108-stop-round3.md)
- [`108-sbom-states.svg`](108-sbom-states.svg)
- [`108-ladders.mmd`](108-ladders.mmd)
- 四輪審查：[`108-reviews/`](108-reviews/)（v4 的第四輪是 G、H，都是 APPROVE-WITH-CHANGES，結構不必推翻）
- 舊版：v1–v4 的 `*-history.md`

**擁有者的決定（2026-12-14，記在 #108）**
- D1–D5、O1、O3、O4、O6、O7：同 v4。
- S1：R18 只讀 JSON。
- S2：簽章端的隔離移到 #405。
- S3：OTS 縮小範圍。
- S4：現場紀錄。
- **新的：OTS 燒卡**（O2：燒卡前由機器驗映像的來源證明；`card405.sh` 的 p6 預載）**搬到 #405 的清單**，和 `card405.sh` 的回歸一起做。起點是 v4 §3.8，加上第四輪審查的修法（#405 第 89 行起）。**本單不碰燒卡。**

**v5 相對 v4 的改動**：每一條第四輪的發現都有處理，見 §0。§2a 的讀者清單照 G、H 的查證補齊。

---

## 0. 第四輪之後

| 發現 | 處理 |
|---|---|
| H-1：同一個 run 的任何 job 都能覆蓋產物（runtime token 加上 `upload-artifact` 的 `overwrite`）；attest 照名字下載，不比對 | §3.4：build job 把五個檔的 SHA-256 放進 job outputs，再經 `workflow_call.outputs` 往外傳；attest 先比對、再證明。SBOM 下載到**另一個資料夾**，裡面只能有 `sbom.cdx.json`。lint 檢查這兩件事。⚠️ 覆蓋的行為是讀原始碼推論的，T-CI5 要實跑 |
| H-2：`sbom-record` 的輸入契約是空的（fork PR 可以改 pin；版本字串可以造成路徑穿越；tar 成員沒有檢查） | §3.6：寫明完整的契約（版本字元白名單、只寫在 `field/` 底下、JSON 與 tar 成員的上限與型別、串流核對 `root.squashfs`、記下出處並在報告標示） |
| H-3、H-4、G-1、G-2、H-6、G-m2、G-m6、H-7、H-8 | **搬到 #405**（燒卡） |
| H-5、G-m3：`record()` 在 YubiKey 簽完之後才 `mkdir(exist_ok=False)` → 例外；`record()` 不做 commit | §3.5：**簽章之前**就檢查 `releases/<v>` 已經存在 → 拒簽。SBOM 寫在 `rd` 裡面（和 `record.json` 一起）。照實寫：commit 與 push 是擁有者既有的手動步驟 |
| G-3：新的 lint 一合併，其他軌的 pin PR 都會紅（含 #255） | §4：**lint 放到最後一個 PR**，等 firmware 的 `sbom` job 合併之後才合併 |
| G-4：§2a 漏列讀者 | §2a 補上：`ci-pr-verdict.sh gate`（`build-pr-bcm2711.yml:76-92`）、`check-firmware-ci.py:31,86-92`、`test-firmware-ci-watch.py:46-47`、`rs_fixture.workflows()`、RS 的 G4、G6、`release-scan.yml` |
| G-5：既有的 `release-scan.yml` | §2、§3.9：它是 **Batman repo 原始碼**的 SBOM 加上 Dependency-Check（#45 的範圍），本單的是**韌體映像**的 SBOM。兩者名字不同（`batman-release-sbom.cdx.json` 與 `releases/<v>/sbom.cdx.json`），R39 的說明會把兩者分開。它的 actions 沒有釘 commit，不在本單範圍，記一行在 #108 |
| G-m4、H-10：R18 規則有歧義 | §3.5：只讀一次 bytes；拒絕重複的 key；`hashes` 裡恰好一個 SHA-256；`boot.img` 子元件恰好一個；限制巢狀深度 |
| G-m5：RS 的 G6、G4、`rs_fixture.workflows()` 在新的 lint 之下會壞 | §13：一起改 |
| G-m7：Pi 3 沒有 `boot.img` | §3.2：只有 `ekh-bcm2711` 才跑產生器 |
| G-m8：`ots-images.yml` 的 actions 與 syft 沒有釘死 | §3.7：actions 釘 40 hex；syft 釘版本並驗 SHA-256；Batman 的 `ci.yml` 對這個 workflow 跑同一套 lint |
| G-m10：`sbom-record` 讀 tar | §3.6 |
| G-m11：燒卡電腦上的帳號等同 root | 隨燒卡一起搬到 #405 |
| G-m12：STRIDE 少了 B8、B15 | §6f：B8 本單不改（燒卡在 #405）；B15 本單不改（容器在節點上的執行方式不變） |
| G-m13、H-14：測試編號撞號、負對照寫「—」、狀態圖寫錯 | §13 重新編號；狀態圖改成「6 檔、R1–R18」 |
| G-m14：`permissions: {}` 之下能不能 checkout 與下載產物 | §5 的 A13；`sbom` job 只要 `actions: read`（下載同一個 run 的產物）與 `contents: read`（checkout） |
| H-9：`gh`、grype 的資料庫「活著但不回應」 | §4：每個網路步驟都設逾時（`timeout-minutes`、grype 的 `--timeout`） |
| H-11：沒有記錄的現場版本看不見 | §3.6：報告的摘要列出**有涵蓋的版本**，並寫明「沒記錄的現場版本是未知」 |
| H-12：「客戶」被列為讀者 | 拿掉。O1 不公開；有人要時，由擁有者手動提供，並教對方比對雜湊（R39） |
| H-13：「沒有元件被比對到就紅」會誤報 | 拿掉這條。比對機制靠 canary 驗 |

---

## 1. Prior art 與採用的結構

同 v4 §1：
- 綁定方式照 in-toto 的 CycloneDX predicate：SBOM 記的雜湊等於產物的雜湊；驗證端讀 JSON，不重新產生 SBOM。
- 出處照 SLSA 與 GitHub artifact attestations。
- 可重現由獨立的重建者驗證（#73）。
- CycloneDX 1.6、CISA 2026 欄位、Yocto 與 OpenWrt main 的可重現做法。
- 掃描用 grype；容器用 syft；pip 的 hash-checking mode 與 Debian snapshot。

**調查中沒有遇到專利文件。** 來源見 [`108-prior-art.md`](108-prior-art.md) 與 [`108-stop-round3.md`](108-stop-round3.md)。

## 1a. 現成平台對照

| 平台 | 提供什麼 | 我們需要、它沒有的 | 來源 |
|---|---|---|---|
| OpenWrt 24.10 內建產生器 | 每個映像一份 CycloneDX 1.4 | 讀的是建置清單，不是發出去的 rootfs（Q1）；找不到的套件默默跳過（Q4）；沒有 Go 與依賴關係（Q5） | https://github.com/openwrt/openwrt/blob/openwrt-24.10/scripts/package-metadata.pl |
| syft | Go 模組、多數套件管理器 | 沒有 opkg 的 cataloger（Q5） | https://github.com/anchore/syft |
| Dependency-Track | 持續監看 | 要自架伺服器 | https://docs.dependencytrack.org/ |
| grype（採用） | 用 CycloneDX 做 CVE 掃描 | 只有 CPE 的元件比對 ⚠️（T-CVE1、canary） | https://github.com/anchore/grype |

其餘同 v4 §1a，結論不變：
- 映像的產生器**自己寫**，因為 Q1、Q4、Q5 沒有現成工具全部滿足。
- 容器的 SBOM 採用 syft；CVE 監看採用 grype（https://github.com/anchore/grype ）。
- Dependency-Track 留到基礎設施的 review 再看。

**擁有者決定 2026-12-14：產生器自己寫**；CVE 報告在 Batman-P 跑，用 grype。

## 2. 今天是怎樣

同 v4 §2，另外補兩點：
- **`release-scan.yml`（Batman）**：tag 觸發，跑 Dependency-Check，並用 `anchore/sbom-action@v0` 為 Batman **repo 原始碼**產生 `batman-release-sbom.cdx.json`（`:40-48`）。它不是韌體映像的 SBOM。
- **`record()`**（`release_sign.py:725-750`，在 #405 分支上）：
  - 寫 `out/manifest.cbor`；
  - 對 `releases/<v>` 執行 `mkdir(exist_ok=False)`；
  - 寫 `record.json` 與各檔的證明；
  - 寫 `sign-records.jsonl`；
  - 最後寫本機日誌；
  - **不做 git commit**。

  YubiKey 簽章發生在 `record()` 之前。

## 2a. 既有的呼叫點與讀者

| 介面 | 本單改什麼 | 既有的讀者（全部，從程式碼查） | 每個讀者怎麼處理新形式 |
|---|---|---|---|
| `release_sign.py` 的 `FILES` | 加上 `sbom.cdx.json` | `Ctx.__init__`（`:230`）、`r2_r6_attestations`、`record()`（`c.sha`）、`tests/405/rs_fixture.py`（產生五個檔，`workflows()` 產生 workflow 的文字）、RS 的 G4（列出檔案）、G6（`gh` 恰好呼叫 5 次） | Ctx、R2–R6、`record()` 自動涵蓋；**rs_fixture 改成產生六個檔，G4 與 G6 跟著改**（T-RS0） |
| `release-build.yml` 的 subject、上傳、attest 的輸入 | 6 個檔；先比對雜湊 | 擁有者的 `release-sign`；`lint_workflows`（R11，以及 firmware CI 的 `release-lint`，它跑的是 **pin 住的 feed** 裡的版本，`build-firmware.yml:167-171`） | lint 的新規則放在最後一個 PR（§4） |
| `build-firmware.yml`（共用 workflow）：多一個 job，多一個 output | `SBOM ekh-bcm2711` job；`sums` output | 呼叫它的 workflow：`release-build.yml`（`needs: build`）、`build-pr-bcm2711.yml`（它的 `gate` job 讀 `needs.build-ekh-bcm2711.result`，也就是**整個被呼叫的 workflow 的結果**，`:76-92`，交給 `ci-pr-verdict.sh gate`）、`repro-108.yml`；Batman 的 `check-firmware-ci.py`（用 job 名稱的前綴 `Build ekh-bcm2711` 判斷，`:31,86-92`）與它的測試 `test-firmware-ci-watch.py:46-47` | 新 job 的名字用 `SBOM ekh-bcm2711`，所以前綴比對不會受影響；`sbom` 失敗會讓 PR 的 gate 變紅，**這是刻意的**（fail-closed），代價是多一個可用性依賴：產生器一出問題，所有 firmware PR 都會紅，修法是改 Batman。`repro-108` 也會跑 `sbom` job（測試 T-CI6） |
| 產物 `sbom.cdx.json` | 新增 | — | R18、`sbom-record`、Batman-P 報告 |
| 更新包的 `SHA256SUMS` | 不改，多一個讀者 | `batman-slot apply`、`card405.sh` | 新讀者 `sbom-record`：只讀第一個成員 |
| 戳記 | 不改 | — | 產生器讀 `BATMAN_VERSION`、`BATMAN_BOARD`、`BATMAN_BUILD_DATE` |
| Batman-P 的 `releases/<v>/` | 多一個 `sbom.cdx.json` | `release_sign.py` R1 與 R10（讀 `sign-records.jsonl`，不讀目錄）；擁有者 | 不影響 R1、R10 |
| Batman-P 的 `field/`、`ots/` | 新增 | — | 報告 |
| `profile.yaml` 的 `images:` | 加上 `digest:` | `profile-to-manifest.py:44`、`profile-to-flags.py`、`profile-to-fw4.py`、`check-payload-manifest.sh`、`payload-stop.sh` | T-OTS4：每個讀者的輸出都逐位元組不變 |
| `deploy/ots/Dockerfile`、新的 `requirements.lock` | 釘死 | `build-arm64.sh`（開發機手動建） | `build-arm64.sh` 照樣能建（同一份 Dockerfile） |

## 3. 設計

### 3.1 產生器 `scripts/lib/image_sbom.py`

同 v4 §3.1：
- 執行位置：CI 與本機建置；只用標準庫。
- 拆檔：`-lln` 檢查、`-no-wildcards -ef`、`lstat` 核對、`O_NOFOLLOW`、清理時不跟著連結。
- boot.img 的名字有白名單，用 `mcopy … -` 讀出。
- 回傳碼：rc 0 / 1（內容）/ 2（環境）。
- 輸出：`metadata.component` 帶 rootfs 的雜湊，子元件 `boot.img` 帶自己的雜湊，`tools` 記下 Batman commit。

### 3.2 本機建置

`build-board.sh` 在第 8 步之後執行，**只有 `ekh-bcm2711`** 才跑，輸出到 `$OUT_ROOT/<version>/<board>/sbom.cdx.json`。rc ≠ 0 時建置失敗。

### 3.3 完整性（rc 1）

同 v4 §3.3，共八條。

### 3.4 firmware CI

**build job 多做三件事**：
1. 在 `rm -rf witness-root` 之前，執行 `go version -m`，結果寫成 `go-version-m.txt`，放進產物。
2. 算出五個檔的 SHA-256，用 `$GITHUB_OUTPUT` 寫成 job output `sums`，再在 `workflow_call.outputs` 往外傳。job output 由這個 job 自己寫，其他 job 改不了。

**新的 job：`SBOM ekh-bcm2711`**
- 執行條件：`needs: build`；只在 `ekh-bcm2711` 而且不是 `checks_only` 時跑。
- 權限：`permissions: {contents: read, actions: read}`，只夠 checkout 與下載這個 run 的產物；沒有任何 secret。
- 產生器從 pin 用 `git fetch` 照 commit 取出。
- 裝 apt 的 `squashfs-tools`、`mtools`。
- 檢查：產生兩次並比對；Go 的集合與內容一致；fixture 一致。
- 上傳產物 `sbom-ekh-bcm2711`，裡面只有 `sbom.cdx.json`。
- 所有網路步驟都設逾時。

**`release-build.yml` 的 attest job**
1. 把 `firmware-ekh-bcm2711` 下載到 `out/`，把 `sbom-ekh-bcm2711` 下載到 `sbom/`。
2. `sbom/` 裡必須**恰好**只有 `sbom.cdx.json`，而且是一般檔。
3. `out/` 裡五個檔的 SHA-256 必須等於 `needs.build.outputs.sums`。不符就停下，不做證明（H-1）。
4. 把 SBOM 搬進 `out/`，對六個檔做證明。

**`sbom` job 被攻破時，最多能做什麼**
- 它可以交出一份內容說謊的 SBOM。R18 會綁定它記下的雜湊，所以它能說謊的只有元件清單，這和 rootfs 本身被改屬於同一個風險 R-a。
- 它可以覆蓋 build job 的產物，但 attest 會比對 `sums`，所以這一招沒用。
- 它拿不到 `key-build`，也拿不到 `id-token`。

### 3.5 發版：第六個檔、R18、`record()`

`release_sign.py` 有四處改動。

**1. `FILES` 加上 `sbom.cdx.json`。**

**2. 簽章前的檢查**（放在 R10 旁邊，YubiKey 之前）：Batman-P 裡已經有 `releases/<v>/` → 拒簽，訊息是「上一次簽章中斷，要先人工處理」（H-5）。

**3. R18**（放在 R9 之後、`r1_confirm` 之前）只讀 JSON：
1. 檔案的 bytes 只讀一次，大小上限 16 MB；
2. 解析時拒絕重複的 key（`object_pairs_hook`）；巢狀深度上限 64（遇到 `RecursionError` 也拒）；
3. `bomFormat` 必須是 `CycloneDX`，`specVersion` 必須是 `1.6`；
4. `metadata.component.hashes` 裡**恰好一個** SHA-256，而且等於 R6 驗過的 `root.squashfs`；
5. `metadata.component.components` 裡，名字是 `boot.img` 的**恰好一個**，它的 SHA-256 等於 R6 驗過的 `boot.img`；
6. `metadata.component.version` 等於 R9 讀到的 `BATMAN_VERSION`；
7. `metadata.tools.components` 裡，名字是 `image_sbom.py` 的**恰好一個**，它的版本等於 R8 的 pin（40 hex）。

任何一項不符 → `Refuse("R18", repr(…))`。

**4. `record()`**：在 `rd` 裡面寫 `sbom.cdx.json`，和 `record.json` 一起，順序在 `sign-records.jsonl` 之前。commit 與 push 仍是擁有者既有的手動步驟，照實寫明。如果沒有 push，Batman-P 的報告就看不到這個版本，報告摘要會列出它涵蓋了哪些版本（H-11）。

**R11 的 lint**（放在**最後一個 PR**，見 §4）：
- `release-build.yml` 要有六個 subject；
- 要有 `sums` 的比對；
- SBOM 要另外下載到自己的資料夾。

### 3.6 Batman-P：存檔與 CVE 報告（O4、O6）

**`scripts/sbom-record.py`**（Batman）的輸入契約：
- `--sbom`：一般檔，16 MB 以內，JSON 的規則和 R18 一樣。
- `--payload`（只有 `--kind field` 用）：一般檔，必須是 gzip 的 tar。
  - 只讀成員：第一個成員必須是一般檔 `SHA256SUMS`（64 KB 以內），每一行都要能解析；
  - 接著串流讀到 `root.squashfs` 這個成員（只算雜湊、不寫到磁碟），確認它的雜湊等於 `SHA256SUMS` 裡記的、也等於 SBOM 裡記的；
  - `boot.img` 也一樣（串流計算）；
  - 遇到重複的成員、非一般檔、路徑含 `..` 或是絕對路徑 → 拒絕。
  - 舊格式的更新包（有 `boot/`、沒有 `boot.img`）→ rc 2。
- **路徑 key**：`<version>-<rootfs sha256 前 12 碼>`。`version` 必須符合 `^[0-9A-Za-z.+_-]{1,80}$`。寫入前把路徑 `resolve()`，確認仍在 `field/` 或 `ots/` 底下，否則拒絕。已經存在 → 拒絕（不覆蓋）。
- **出處**：
  - `--ci-run <id>`：用 `gh api` 讀那個 run 的 `repository`、`head_branch`、`event`、`head_repository`，記進 `record.json`；
  - 沒給：記為 `local build`。
  - 報告依出處分三類：`main 的 run`、`PR 的 run`（`head_repository` 不是 firmware 時，標「來自 fork」）、`local`。**它們都是未證明的**，報告把 SBOM 當資料處理，不當成可信的描述（H-2）。
- `--kind ots --set <dir>`：檢查每份容器 SBOM 的 tar 雜湊，等於那個 tar 檔的雜湊，也等於 `manifest.sha256`。存到 `ots/<image>@<sha12>/`，限制和上面一樣。
- 擁有者以自己的身分執行；不解開任何檔；不做 commit（由擁有者 commit）。

**Batman-P 的 `cve-report.yml`**
- 觸發：每天排程，加上手動。權限 `contents: read`，checkout 時 `persist-credentials: false`。逾時：job 30 分鐘、grype `--timeout`。
- grype 釘版本、驗 SHA-256，用 `-c` 指定自己的設定檔。
- **canary**：一份已知有 CVE 的 SBOM（一個 CPE、一個 `pkg:golang`）。掃不出 CVE → 紅。
- **什麼時候紅**：grype 失敗、資料庫下載不到、canary 失效、某一份 SBOM 讀到 0 個元件、repo 裡沒有任何 SBOM。
- **摘要**：
  - 每一份 SBOM：元件數、有識別碼的數、掃不到的數、各嚴重度的漏洞數，以及出處；
  - **涵蓋的版本清單**，並寫明：沒有記錄的現場版本、沒有 push 的紀錄，都是未知。

### 3.7 OTS 映像（`ots-images.yml`，Batman）

同 v4 §3.7，包括：
- 釘選：`profile.yaml` 的 `digest`，並檢查它和 ref 的版本一致；`Dockerfile` 的 digest、snapshot、`--require-hashes`；
- build job（不給 `id-token`）：tag 回 ref、`save --platform linux/arm64`、`images/`（三個 tar 加上只寫裸檔名的 manifest）、syft SBOM、讀者測試（`docker load` 加 `inspect`、firstload 的 awk）；
- attest：只在 main 上的 dispatch 執行。

另外：
- actions 一律釘 40 hex；
- syft 驗 SHA-256；
- Batman 的 `ci.yml` 對這個 workflow 跑同一套 lint。

**燒卡怎麼用這一組映像，由 #405 決定**（O2）。本單只負責「產出一組有證明、有 SBOM 的映像」。

### 3.8 不做的

- 節點的任何改動、燒卡（#405）、簽章端的重跑與容器。
- CVE 擋關與 VEX；App 的 SBOM；BSI TR-03183-2；Dependency-Track。
- `release-scan.yml`（原始碼 SBOM，維持原樣；它的 actions 沒釘死，記在 #108 一行）。

## 4. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 首次（install / first run）：第一次 `rel` | 五個檔 | 六個檔，加上 `sums` 比對、R18、`releases/<v>/sbom.cdx.json` | RS-R18-ok、RS-REC1 |
| 首次：本機建置 | 沒有 | `$OUT` 有 SBOM（只有 Pi 4） | T-BB1、T-BB2 |
| 首次：報告第一次跑 | 沒有 | 沒有任何 SBOM → 紅（故意的） | T-CVE4 |
| 啟動（start）：每個 PR 建置 | 沒有 | `SBOM ekh-bcm2711` 執行；失敗 → PR gate 紅 | T-CI1–3、T-CI7 |
| 停止 / clean stop | — | 不適用 | — |
| 重跑（restart） | — | 每一次 run 各自成立 | RS-R18-rootfs |
| 升級（upgrade）、OTA | — | 不適用 | RS 既有 |
| 降版（downgrade）：舊的 `release-sign` 收到六個檔 | — | 照常簽；不寫 SBOM 到 `releases/`；報告看不到這一版（摘要會列出涵蓋的版本） | T-RS-old（拿 #405 版本的 `release_sign.py` 跑六個檔的 fixture） |
| 降版：新的 `release-sign` 收到五個檔 | — | rc 2 | RS-R18-missing |
| **合併順序** | — | ① #405 合併。② Batman：產生器、`sbom-record`、`FILES` 加 R18、簽章前檢查、rs_fixture 與 G4、G6、`ots-images.yml`、文件（**不含 lint**）。③ Batman-P：`cve-report.yml`。④ firmware：`sums`、`SBOM` job、attest 比對、`build-board.sh`、pin 指到 ②。⑤ Batman：R11 lint 的新規則。⑥ 之後任何一軌的 pin 更新。②→④ 之間不能發 `rel`（`release-sign` 要六個檔），目前沒有排定發版。⑤ 放到最後，所以 ②–④ 期間 #255 的 pin PR 不受影響（G-3） | 文件；T-CI7 |
| 當機（crash） | — | rc 1 或 2，stdout 是空的 | T-G7 |
| 斷電（power）：`record()` 中途 | 既有：重簽會在 YubiKey 之後丟出例外 | `releases/<v>` 已經存在 → **簽章前**就拒絕，請人處理 | RS-REC2 |
| 依賴（dependency）：apt、snapshot、PyPI、Docker Hub、grype 資料庫、GitHub API **不回應或很慢** | — | 都有逾時；用到它的那一步紅；發版只受 `sbom` job 影響 | T-CVE2、T-OTS3 |
| 依賴：產生器出問題 | — | 所有 firmware PR 的 gate 都紅；修 Batman | T-CI7 |
| 平台（platform）：GitHub runner、擁有者的 WSL（本機建置與 `sbom-record`） | — | 簽章電腦只讀 JSON | T-BB1 |

## 5. 假設與證據

| # | 依賴的行為 | 證據 |
|---|---|---|
| A1–A7 | 同 v4 §5 | 同 v4 §5 |
| A8 | 呼叫端的 `needs` 會等被呼叫的 workflow 全部跑完；`needs.<id>.result` 是整體的結果 | GitHub 文件；`build-pr-bcm2711.yml:76-92` 就是這樣用的 |
| A9 | 同一個 run 的 job，可以用 runtime token 覆蓋產物 | 審查 H 讀 `upload-artifact@cf430e03` 原始碼的推論；⚠️ T-CI5 實跑 |
| A10 | job output 只有那個 job 自己寫得到 | GitHub 文件；⚠️ T-CI5 |
| A11 | `permissions: {contents: read, actions: read}` 夠用來 checkout 與下載同一個 run 的產物 | ⚠️ 第一次 PR 確認（G-m14） |
| A12 | grype 對只有 CPE 的元件會比對 | ⚠️ T-CVE1 與 canary |
| A13 | `profile.yaml` 的讀者能接受 `digest` | ⚠️ T-OTS4 |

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
| OTS 的那一組映像 | `ots-images` 的 build job | attest、`sbom-record`、#405 的燒卡 |

本單不碰 #255 session 的檔案。`release_sign.py` 是 #405 的檔，屬於本 session。

## 6a. 契約

| 介面 | 寫入 / 讀取 | 格式 | 缺、舊、壞的時候 | 誰寫得到 | 讀者的測試 |
|---|---|---|---|---|---|
| C1 SBOM | 產生器 → R18、`sbom-record`、grype | §3.1、§3.5 | 拒簽 / 拒絕 / 紅 | CI（R-a）、本機 | RS-R18-*、T-REC-*、T-CVE1 |
| C2 產生器的命令列 | Batman → CI、`build-board` | §3.1 | rc 1 / 2 | Batman PR | T-G3、T-G4 |
| C3 opkg、buildinfo、boot.img、戳記 | 建置 → 產生器 | 同 v4 | rc 1 | 建置 | T-G1、T-CI2 |
| C4 `sums` | build job → attest | 五行 `sha256  名字` | 不符 → 不做證明 | build job | T-CI5 |
| C5 R18 | `release_sign` | §3.5 | 拒簽 | — | RS-R18-* |
| C6 `sbom-record` 的輸入 | 擁有者 → `sbom-record` | §3.6 | 拒絕 | 任何建置（含 fork 的 PR） | T-REC-* |
| C7 `field/`、`ots/`、`record.json` | `sbom-record` → 報告 | §3.6 | — | 擁有者的工具 | T-CVE5 |
| C8 OTS 的那一組映像 | `ots-images` → #405 的燒卡、`sbom-record` | 三個 tar 帶 `RepoTags`；manifest 只寫裸檔名 | — | main 的 dispatch | T-OTS2 |
| C9 PR gate 的結果 | `build-firmware`（含 `SBOM` job）→ `ci-pr-verdict.sh gate` | `success` 或其他 | SBOM 失敗 → PR 紅 | CI | T-CI7 |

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
| `sums` | `upload-artifact overwrite` | 比對讓覆蓋這一招失效 |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`（v4.10）：**本單不新增節點狀態、不新增轉換、不改節點程式，也不改燒卡**（燒卡已搬到 #405）。

| 節點狀態 | 本單 | 擁有者看到什麼 |
|---|---|---|
| 未上電 → 開機中（初始） | 不適用 | 不變 |
| F1 未認領 | 不適用 | 不變 |
| F3 已認領 | 不適用 | 不變 |
| F4 成員 | 不適用 | 不變 |
| F5 凍結（各原因） | 不適用 | 不變 |
| F6 恢復原廠中 | 不適用 | 不變 |
| 試用槽（S-slot） | 不適用：SBOM 不進更新包 | 不變 |
| S-ota | 不適用 | 不變 |
| T2、T8、S-p6 | 不適用（p6 的內容由 #405 的燒卡決定） | 不變 |
| S-bench | 不適用 | 不變 |

## 6e. DFD 與信任邊界

沿用 `255-threat-model.md`。
- **B14 上游**（F14 的節點那一側不變）：
  - F-108a：CI 的 `SBOM` job → attest（比對 `sums`）→ 擁有者；
  - F-108a′：簽章電腦只讀 JSON。
- **F-108b**：`record()` 與 `sbom-record` → Batman-P。`sbom-record` 會讀不受信任的更新包，但只串流讀成員、不解開，並且有上限。
- **F-108c**：Batman-P 自己的 SBOM → grype。
- **F-108d**：Docker Hub、PyPI、snapshot → `ots-images`。燒卡那一段（B9）在 #405。
- **B8、B9、B15**：本單不改。

## 6f. STRIDE

| 元件 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| SBOM（F-108a） | R2–R6 擋 | 描述另一份檔 → R18 擋；`sbom` job 覆蓋產物 → `sums` 擋；CI 說謊 → R-a | 紀錄 | 公開 repo 的產物 5 天內看得到；O1 | `sbom` 失敗 → PR 紅、出不了版 | `sbom` job 沒有金鑰、沒有 id-token |
| R18（F-108a′） | — | 重複的 key、深度、大小都有上限 | 拒簽訊息 | — | — | 只用 Python 解析 JSON |
| `sbom-record`（F-108b） | 冒充出處：用 `gh api` 讀回，並在報告標示 | 惡意的更新包：只串流讀成員、不解開；路徑有白名單並 resolve 檢查 | git | — | 超大檔：有上限 | 擁有者的身分 |
| 報告（F-108c） | 只讀自己的 repo | 假的資料庫：canary | workflow 紀錄 | 私有 | 資料庫下不到 → 紅 | `contents: read` |
| OTS（F-108d） | digest、雜湊釘住 | 我們自己釘了壞的版本：S-e | 來源證明 | 無秘密 | 上游拒絕 → 紅 | build job 沒有 `id-token` |
| B8、B15 | 本單不改 | — | — | — | — | — |

## 7. 機制狀態機與閉環檢查

狀態是「一次發版的產物停在哪裡」，同 v4 §7。圖：[`108-sbom-states.svg`](108-sbom-states.svg)。

**狀態**：P0 初始（未上電）、P1 建好、P2 過期、P3 已簽。

**轉換**

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| P0 | [build、`SBOM` job 都成功，attest 的 `sums` 一致] / 做來源證明 | P1 |
| P0 | [任一項失敗] / 紅 | P0 |
| P1 | [過了 5 天] / 刪除 | P2 |
| P1 | [`releases/<v>` 不存在，R1–R18 都過，擁有者確認] / 簽章、寫紀錄 | P3 |
| P1 | [`releases/<v>` 已經存在] / 拒簽，請人處理 | P1 |
| P1 | [任一列不過] / 拒簽 | P1 |
| P2 | [要簽] / rc 2 | P2 |
| P2 | [重建] / 新的 run | P1 |

**迴圈**：每個迴圈都要人觸發，所以都有上限。
- P1 → P1：若是 `releases/<v>` 已存在而拒簽，出路是人去核對：比對 log 與紀錄，依 #405 既有的處理方式。

**死路**：P2，出路是重建。

## 8. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這個狀態持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| P0 | firmware PR gate、#534 | 紅 | 失敗原因 | 修好 | T-CI7 |
| P1（R18 拒） | `release-sign` | 不寫任何東西 | `R18: …` | 人處理 | RS-R18-* |
| P1（`releases/<v>` 已存在） | `release-sign` | YubiKey 之前就拒 | 「上一次簽章中斷」 | 人工核對 | RS-REC2 |
| P2 | `release-sign` | rc 2 | 那一行 | 重建 | RS-R18-missing |
| P3、`field/`、`ots/` | 報告 | 每天掃描 | 報告（列出涵蓋的版本） | — | T-CVE1、T-CVE5 |
| 沒有任何 SBOM | 報告 | 紅 | 「沒有可掃的」 | 存入一份 | T-CVE4 |
| 任何狀態 | 節點 | 不做任何事 | 不變 | — | R7 不變 |

## 9. 中斷表

**產生器**：同 v4 §9。
- 斷電：只留下名字隨機的暫存資料夾。
- TERM、INT、HUP：先收掉子程序，再清理；沒有掛載，也沒有鎖。
- PIPE：rc ≠ 0。

**`record()`**（第 1–6 步都在 YubiKey 簽完之後）：
1. 寫 `out/`；
2. 建 `rd`；
3. 寫 `rd` 裡的檔（含 SBOM）；
4. 寫 jsonl；
5. 寫 log。

| 中斷在 | 留下什麼 | 下一次 |
|---|---|---|
| 2–4 之間（斷電，或 TERM、INT、HUP） | `releases/<v>/` 有，或只寫了一部分；jsonl 沒寫 | **簽章前檢查**發現資料夾已經存在 → 拒簽，請人處理；不會簽出第二份 S |
| 4–5 之間 | jsonl 有、log 沒有 | 既有的 R1 會拒絕（兩邊不一致） |

**`sbom-record`**：寫入資料夾 → 結束。中斷時可能只寫了一半。這個資料夾已經存在，所以重跑會被拒（不覆蓋），要人刪掉後重跑。名字與內容都由擁有者看得到。

**attest job**：下載 → 比對 `sums` → 做來源證明 → 上傳。比對沒過就什麼都不做。

## 10. 跨元件對話（階梯圖）

檔案：[`108-ladders.mmd`](108-ladders.mmd)。

**L8：build（`sums`）→ `SBOM` job → attest（比對）→ GitHub → 簽章電腦（簽章前檢查、R18 只讀 JSON）**。跨越 **B14 上游**的箭頭：attest → 擁有者電腦、擁有者電腦 → GitHub（下載與驗證）。CI 內部的 job 之間不跨信任邊界：都在同一個 run、同一個 repo 的權限裡，被攻破的 job 能做的事由 `sums` 與 R18 擋下。
- 限制：產物保留 5 天（`build-firmware.yml:359`）；一次最多 1024 個 subject（`actions/attest`）；JSON 16 MB。
- 情況：
  - 成功；
  - 產物過期（不回應）→ rc 2；
  - 中途重開（run 被取消，或簽章電腦重開）→ 什麼都沒寫；若 `rd` 已經建了 → 下一次在簽章前就拒；
  - R18 拒絕；
  - 另一邊惡意、但格式正確：
    - `sbom` job 覆蓋產物 → `sums` 擋；
    - SBOM 描述另一份檔 → R18 擋；
    - 檔案被換 → R6 擋；
    - CI 整個說謊 → R-a。
- 結束時：R 以為「這份 SBOM 是這次 run 的，描述的就是這兩個檔」；實際上能證明的也就是這一點。

**L9：`sbom-record`（擁有者電腦）→ Batman-P → 報告 → grype 資料庫**。跨越的邊界：不受信任的更新包與 SBOM 進到擁有者電腦（B14 上游的資料，F-108b）；grype 資料庫進到私有 repo 的 workflow（F-108c）；GitHub API 的回覆（只用來標示出處）。
- 情況：
  - 惡意的更新包或 SBOM（路徑穿越、超大、重複成員、雜湊不符、fork 的 PR）→ 拒絕，或標示出處；
  - 沒有任何 SBOM → 紅；
  - canary 失效 → 紅；
  - 資料庫不回應 → 紅；
  - 中途重開 → 下一次重來；
  - 惡意的資料庫 → canary。
- 結束時：擁有者可能以為「沒有 CVE 就是乾淨」；實際上報告只是快照，掃不到的元件是未知，沒有記錄的版本也是未知（摘要會寫）。

**L10：`ots-images`（build → attest）**。跨越的邊界：上游（Docker Hub、PyPI、snapshot）進到 CI（F-108d）；燒卡那一段（B9）在 #405。
- 情況：上游拒絕或不回應、digest 或雜湊不符、中途重開、我們自己釘了壞的版本（S-e）、PR 的那一組（沒有證明）。
- 燒卡那一段在 #405。
- 結束時：#405 拿到的這一組，是 main dispatch 建出、帶證明的。

## 10a. 重開與等待

本單不會讓任何節點重開，因為它不改節點的程式，SBOM 也不進更新包，沒有任何東西需要重開才生效；所以節點上沒有新的等待。下表每一列的重開次數都是 0，理由相同：這些動作都在 CI 或擁有者的電腦上執行，不碰節點。擁有者會碰到的等待只在建置與發版這一側：

| 情況 | 動作 | 重開次數 | 擁有者看到的等待 | 來源 |
|---|---|---|---|---|
| 每次 firmware 建置 | `SBOM ekh-bcm2711` job | 0 | 建置多出幾分鐘（拆 451 MB rootfs 兩次，加上 apt 安裝）⚠️ 第一次 PR 量 | 待 T-CI1 實測 |
| 簽章 | R18 只讀 JSON | 0 | 不到 1 秒 | 只解析 JSON |
| `sbom-record` | 串流計算更新包的雜湊 | 0 | 約數秒（約 127 MB 的更新包） | firmware#50 的更新包是 127,494,257 bytes |
| 每天的報告 | grype | 0 | 不用等，排程執行 | — |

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

**殘餘**（寫進 `255-threat-model.md` §10 第 20 條）：
- **S-b**：簽章端既有的解析 → #405。
- **S-d**：套件內的檔在安裝後被換掉 → #73。
- **S-e**：我們自己釘了壞的版本 → 擁有者知悉。
- **R-a 的範圍**包含 SBOM。
- S-c、S-f 隨燒卡搬到 #405。

**負向測試**：見 §13，每一列都寫了負對照。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | **不改**：節點的狀態、轉換、程式都沒有變 |
| 威脅模型 `255-threat-model.md` | 加上 F-108a、a′、b、c、d；§10 第 20 條加上 S-d、S-e，並註明 R-a 涵蓋 SBOM；R39 加一句：「客戶可以要求 SBOM，並比對它記的雜湊與更新包的 `SHA256SUMS`；Batman repo 原始碼的 SBOM（`release-scan`）是另一份」 |
| 安全架構 `security-architecture.md` | 改 §16「供應鏈」那一列；金鑰表與不變量不改 |
| 階梯圖 | 改 `108-ladders.mmd`；在 `405-ladders.mmd` 的 L5 加一行指向它 |
| `405-signed-boot-design-v3.md` §2.7、`405-trace.md` §12 | 第六個檔、`sums`、R18、簽章前檢查、lint（和實作 PR 一起改） |

**何時更新**：設計凍結時，在同一個 PR 裡把 repo 內的每一份都改好；`lifecycle-states.md` 不改。

## 13. 測試（追溯表的雛形）

**fixture**：`tests/108/fixture/` 以二進位 commit 進 repo，內容同 v4 §13（xz 壓縮、字元裝置、名為 `[` 的連結、含空白的檔名、`.prerm-pkg`、三份 `start4`）。

| 列 | 證明什麼 | 測試 | 負對照（拿掉哪一道 → 變紅） |
|---|---|---|---|
| T-G1 | 真的 rootfs 完整 | firmware CI | 產生器不存在 |
| T-G2 | 換暫存資料夾、時區 → 結果相同 | fixture | 序號改成隨機 |
| T-G3 | §3.3 的八條，每條一例 rc 1 | fixture 的變體 | 拿掉其中一道 → 那一例變成 rc 0 |
| T-G4 | 環境錯誤 → rc 2 | fixture | 拿掉 rc 對應 |
| T-G5 | schema | Batman `ci.yml` | 刪一個必填欄位 |
| T-G7 | 收到訊號會清理，不跟著連結 | 單元測試 | 用 `rmtree` → 外面的檔被刪 |
| T-SEC1–3 | 構造的 ELF、squashfs、boot.img | fixture 的變體 | 拿掉長度檢查、`-no-wildcards`、名字檢查 |
| T-CI1 | 跑兩次比對真的擋得住 | 注入非決定性 | 拿掉 `cmp` |
| T-CI2 | Go 的集合與內容 | firmware CI | buildinfo 不對齊的 fixture |
| T-CI3 | fixture 等於期望值 | CI | 期望值改一個位元組 |
| T-CI5 | `sbom` job 覆蓋 `firmware-*` 產物 → attest 不做證明 | firmware 的實驗分支（scratch run） | 拿掉 `sums` 比對 → 被證明 |
| T-CI6 | `repro-108` 也會跑 SBOM job | CI | — |
| T-CI7 | SBOM 失敗 → PR gate 紅；`check-firmware-ci.py` 仍然認得 build job | CI 一次；`test-firmware-ci-watch.py` | 把 job 改名成 `Build ekh-bcm2711 SBOM` → 前綴誤判 |
| T-BB1 | 本機建置會產生 SBOM；產生器失敗 → 建置失敗 | `test-build-board-wbox.sh` | 拿掉這一步 |
| T-BB2 | Pi 3 不跑產生器 | 同上 | 拿掉板子的條件 → Pi 3 建置失敗 |
| T-RS0 | rs_fixture 產生六個檔；G4、G6 照新的數字 | RS | — |
| RS-R18-ok | 正確 → 過 | RS | — |
| RS-R18-missing | 缺 SBOM → rc 2 | RS | — |
| RS-R18-rootfs | rootfs 的雜湊不同 → 拒 | RS | 把 r18 從 `CHECKS` 拿掉 → 簽了 |
| RS-R18-boot | `boot.img` 的雜湊不同，或有兩個 `boot.img` → 拒 | RS | 同上 |
| RS-R18-ver | 版本不同 → 拒 | RS | 同上 |
| RS-R18-tool | 產生器的 commit 不是 pin → 拒 | RS | 同上 |
| RS-R18-json | 超過 16 MB、重複的 key、巢狀太深、有兩個 SHA-256 → 拒 | RS | 拿掉那一道 |
| RS-REC1 | `releases/<v>/sbom.cdx.json` 存在 | RS | 拿掉這一步 |
| RS-REC2 | `releases/<v>` 已存在 → YubiKey 之前就拒（假的簽章器記下呼叫次數 = 0） | RS | 拿掉檢查 → 簽章器被呼叫，接著例外 |
| T-RS-old | #405 版本的 `release_sign` 收到六個檔 → 照常簽，不寫 SBOM | RS | — |
| RS-L1 | lint：少了第六個 subject、少了 `sums` 比對、SBOM 不在自己的資料夾 → 拒 | RS（⑤ 才加） | 拿掉 lint |
| T-REC1 | `field`：雜湊不符 → 拒 | 單元測試 | 拿掉比對 |
| T-REC2 | 舊格式 → rc 2 | 單元測試 | — |
| T-REC3 | 版本字串含 `../` 或 `/` → 拒，什麼都沒寫 | 單元測試 | 拿掉白名單 → 寫到 `field/` 外面 |
| T-REC4 | 已經存在 → 拒 | 單元測試 | 改成覆蓋 |
| T-REC5 | tar 的第一個成員不是 `SHA256SUMS`、有重複成員、是連結 → 拒 | 單元測試 | 拿掉成員檢查 |
| T-REC6 | `--ci-run` 是 fork 的 PR → 記為「來自 fork」 | 單元測試（假的 `gh`） | — |
| T-REC7 | `ots`：tar 的雜湊不符 → 拒 | 單元測試 | 拿掉比對 |
| T-CVE1 | 比對結果、掃不到的數量 | 第一次跑；數字記到 #108 | — |
| T-CVE2 | 資料庫下不到或逾時 → 紅 | 給錯的網址、極短的逾時 | 改成忽略 → 綠 |
| T-CVE3 | canary 沒掃到 CVE → 紅 | 把 canary 的 CPE 拿掉 | 拿掉 canary 檢查 → 綠 |
| T-CVE4 | 沒有任何 SBOM → 紅 | 空的狀態 | 拿掉這條 → 綠 |
| T-CVE5 | 摘要列出涵蓋的版本與出處 | 第一次跑 | — |
| T-OTS1–5 | 釘選、讀者、版本一致、PR 沒有證明 | `ots-images` | 改 ref 不改 digest → 紅；manifest 帶路徑 → 紅 |
| T-S1 | 映像與容器的 SBOM 都不含秘密 | 單元測試 | 在 fixture 放一把假私鑰 → 紅 |

## 14. 要擁有者決定的

沒有新的。OTS 燒卡的 T-OTS6（要擁有者在場）已經隨燒卡搬到 #405。

## 15. 不在本單

- 燒卡與 p6（#405）；簽章端的隔離（#405）。
- App 的 SBOM；CVE 門檻與 VEX；#151；#73。
- Dependency-Track。
- `release-scan.yml` 的 actions 釘選（記在 #108 一行）。
