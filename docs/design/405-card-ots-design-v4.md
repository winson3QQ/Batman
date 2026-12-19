# #405 A 組：新格式卡預載 OTS、OTS 映像的 CI 建置與釘選、`build-board --card-only` 走新格式 — 設計 v4

狀態：**草稿 v4（2026-12-19）**。第三輪兩位都 REJECT（停止規則），結構交給擁有者，擁有者 12-19 定了兩個結構問題（下面），所以有本版；送第四輪審查。歷史：v1 `405-card-ots-design-v1-history.md`、v2 `-v2-history.md`、v3 `-v3-history.md`；審查 `405-card-ots-reviews/review-v1-A.md`、`-v1-B.md`、`-v2-A.md`、`-v2-B.md`、`-v3-A.md`（REJECT：N1、N2 MAJOR）、`-v3-B.md`（REJECT：M1、M2 MAJOR）。流程圖與階梯圖：`405-card-ots-flow.mmd`。上層：#405 清單三項；來源：#108 `108-sbom-design-v9.md` 的「選 A」。

**擁有者的決定**
- 2026-12-18：信任根用**已簽的韌體**（三個映像 tar 的 SHA-256 經 PR 進韌體、隨 `root.squashfs` 由 S 簽；燒卡工具 root、離線比對）；tar 長期放 **Batman-P 的 release**。
- 2026-12-19：**預載 OTS 的卡最小 32 GB**；**OTS 的 SBOM 與漏洞報告放 Batman-P**。
- 2026-12-19（第三輪之後，#405 留言 `issuecomment-7862989460`）：
  1. **OTS 壞掉的節點不擋 OS 更新**：`batman-autocommit` 改成「更新前健康、更新後變壞」的 tenant 才擋提交；更新前就不健康的 tenant 不擋。（審查 A-N2；取代 v3 的「節點一行不改」。）
  2. **映像組的綁定集中在簽章時的 R11**：R11 是唯一的核對點，而且**簽章時驗 OTS 映像的 GitHub 證明**（和 R2–R6 驗韌體檔同一段程式）。PR 檢查降成提醒。（審查 A-N1、B-M1、B-M2；12-18 的「證明只當稽核」改成「簽章時也驗」；做卡仍不連網、不驗證明。）
  3. 小項目用建議的預設、可推翻：OTS 的 tag 帶 set 編號（A-m1）；S-c 接受（第一次開機前換 tar 不擋）；發布 token 由擁有者之後建。

**一句話**：OTS 的三個映像由 Batman 的 CI 用全部釘死的輸入、以節點同版的 dockerd 27.3.1 建出並試載，並由 GitHub 簽出建置證明；雜湊與來源紀錄經 PR 進韌體的 `payload-images/`；**簽章時 R11 一次核對全部綁定**（證明說的 commit 與 workflow、那個 commit 到 pin 之間輸入沒變、dockerd 版本、Batman-P 那一組），寫進簽章紀錄給 CVE 報告讀；燒卡工具驗過 S 後比對 `P6_IMAGES` 的 tar、量 p6 空間、放進 p6。節點只改一處：OTA 上膛時記下每個 tenant 當時健不健康，試用時只有「當時健康」的 tenant 擋提交。

---

## 0. 第三輪之後的變更（逐條）

| 發現 | 處理 | 在哪 |
|---|---|---|
| A-N2 預載卡在 RAM < 7000 MB 的 Pi 4、或 tar 被隔離 → 每次 OTA 都退版 | **擁有者決定 1**：上膛時記下 tenant 健康（`ota-armed.tenants`，照既有 `ota-armed.mesh` 的做法、同一個寫者 `batman-slot`）；試用時只有記錄為 OK 的 tenant 擋提交。記錄缺、不是這次上膛的、讀不懂 → 全部擋（今天的行為，fail-closed） | §4.7、§8、§9、§10、§11、L9 |
| A-N1、B-M1 c R11 lint 的是 pin 那版、不是建出映像的那版；「改、建、改回」 | **擁有者決定 2**：R11 驗 `images.sha256` 的證明 → 得到真正建出它的 commit 與 workflow；lint 那個 commit 的 workflow；`git diff <source> <pin> -- <輸入集合>`（含 workflow、`scripts/ci/`）不相等 → 拒簽；R1 把「上一組的 source 到這一組的 source」與「source 到 pin」之間動到輸入集合的 commit 單獨列出 | §4.5 |
| B-M1 a 改釘選的 PR 死結 | PR 檢查第 1 步改成**提醒**（不是紅燈）；綁定在簽章時檢查，合併時不必擋 | §4.2a、§9 |
| B-M1 b PR 檢查不是必過、PR 能改自己的檢查、合併競爭 | 照實寫：PR 檢查是建議性的；擋住的是 R11（擁有者手上的 `release_sign.py`，改它的 commit 出現在 R1 的韌體清單）；R-e（branch protection）是擁有者的決定 | §4.2a、§15 |
| B-M1 d 讀者版本沒人綁 | R11 讀已驗 rootfs 的 `usr/lib/opkg/info/dockerd.control` `Version:`，去掉 `-rN` 要等於 `images.source` 的 `engine=`；不等 → 拒簽 | §4.5、§14 |
| B-M2 `cve-collect` 不知道哪組已簽；SBOM 格式對不上 `check_sbom` | `record()` 把 rootfs 的 `images.sha256`、`images.source` 與證明寫進 `releases/<v>/`；`cve-collect.py` 對每筆帶 OTS 組的紀錄要求 `ots/<set>/` 與每個 tar 的 SBOM；SBOM 的欄位在 §6 定死（`specVersion` 1.6、`metadata.component.version` = set、屬性 `batman:tar-sha256`），由 CI 的 `scripts/ci/ots_sbom.py` 補寫；`SPARSE` 與 workflow sparse 清單加 `ots/` | §4.1、§4.5、§6 |
| A-m1 同一個 tag 不同位元組 | 預設：OTS 的 tag 帶 set 編號 `batman/ots:<版本>-arm64-r<run>`；換一組就是換 IMAGE 集合，R11 預設拒簽 | §4.1、§17 |
| A-m2、B-m4 L5、L8 缺的情況 | 補畫：PR 檢查無回應／拒絕、升級 OTS 變體、SBOM → `cve-collect` 段、邊界編號標在箭頭上；L8 加 dockerd 不服務、載入中重啟、逾時只殺 CLI、RAM 不夠、B8 惡意；新 L9（上膛 → 試用） | §13、flow.mmd |
| A-m8 `DOCKER_TMPDIR`、dockerd 版本的證據 | 已核對（WSL 建置樹）：packages feed `953b6d4`（= firmware `feeds.conf.default:4` 的釘選）`utils/dockerd/Makefile:4` `PKG_VERSION:=27.3.1`；`dockerd.init` 沒有 `DOCKER_TMPDIR`／`TMPDIR`；rootfs `usr/lib/opkg/info/dockerd.control` `Version: 27.3.1-r3`。「永久小 p6」改成「到下一次 OTA」 | §9、§14 |
| A-m9 §17 要說 OTS 起不來 → OTA 凍結 | 決定 1 之後不再凍結；§17 改說新行為與它的限制（從舊韌體升上來的第一次 OTA 仍照舊全擋） | §17 |
| B-m1 發布 token 的範圍 | 照實寫：Batman-P `contents: write` 等於整個 records repo；發布腳本只上傳 release 檔，`ots/<set>/` 印出來由擁有者以自己的身分 commit；T-K1 加「token 推 Batman-P main」 | §4.2、§15 |
| B-m5 `release_sign.py` 兩個寫者 | lint 拆分移到 PR③（和 R11、`record()` 同一個 PR，排在 B 組之後）；firmware CI 的 `--lint-workflows` 入口輸出不變（T-O4 一列） | §4.6 |
| B-m6 R-a 期限、R-e、R39 | §15、§16 | §15、§16 |
| A-m3–m7、B-m2、B-m3、B-m7 實作細節 | §0a，各附測試 | §0a |

### 0a. 實作細節（進實作 PR 的清單，各附測試）

前幾輪留下的照舊（`REPAIR_P1`／`P6_PAYLOAD` 拒絕、`$OUT.part`、行號、peeled tag、降版輸出行、WSL 空間、檔名契約、映像數照實印、`bcm2710`＋`P6_IMAGES` 拒絕、主機版 relverify 清 `GOOS`／`GOARCH`、`python3` 工具檢查）。第三輪新增：

| 細節 | 測試 |
|---|---|
| A-m3：card405 的 p6 `mkfs.ext4 -m 0`（和 `95-batman-storage:332` 一樣）；放進 tar 之後量 `df`，可用 ≥ I＋M＋2048 MiB 才放行（公式只決定預設大小） | T-C5、T-O6 |
| A-m4：中斷表加「p6 以 loop 掛著寫入」；`$TMP` 開頭檢查用上限 `2 × images.size × 3`，解壓時邊寫邊檢查 | T-C4（含 SIGKILL 後 `losetup -a` 照實記） |
| A-m5：分段路徑當位置參數（`sh -c 'cat -- "$@" | gunzip' sh …`）；列出 `P6_IMAGES` 也以使用者身分做；分段照數字排序；`wsl -u root` 沒有 `SUDO_USER` → 拒絕（寫進說明） | T-C1、T-C3 |
| A-m6：T-A1 接成一條鏈（guardian 測試座 → 真的 drift.json → autocommit dry），不手寫 DRIFT 檔 | T-A1、T-N2 |
| A-m7、B-m7：上一版直接用 `c.prev["feed"]`；這一版的 IMAGE 集合從已驗 rootfs 讀，上一版從 `releases/<prev>/ots.manifest`（`record()` 新存）讀；`allow_ots_image_change` 寫進 record | T-S3 |
| B-m2：CI 起 tgz 裡的 containerd、`--containerd` 指過去；`--pidfile`、`--bridge=none`、`--iptables=false`；建置用 `fetch-pinned.sh` 釘的 buildx 外掛（沒有就用舊 builder 並寫明） | T-O2 斷言 server 27.3.1、containerd = tgz 那版 |
| B-m3：PR 檢查另以 `gh run view --json headSha,event,headBranch,path` 確認；`images.source` 進 shell 前驗格式（run、attempt 數字，commit 40 hex）；artifact 與 release 名稱帶 attempt；發布腳本 `--source-digest`；「相同」比對解壓後 tar 的 SHA-256；`payload-manifest-sync.yml` `paths:` 加 `deploy/ots/images.*`、`*.lock`；API 5xx → fail-closed | T-Q1、T-P1 |

---

## 1. 問題（現況，2026-12-18／19 讀程式碼）

1. **新格式卡不預載 OTS（#159 的回歸）**：舊格式 `P6_PAYLOAD`（`scripts/build-ab-image.sh:225-235`）；新格式 `scripts/lib/card405.sh:170` 只 `mkfs.ext4` 一個空 p6。
2. **OTS 映像沒有釘死、由人在 WSL 建**：`deploy/ots/Dockerfile:15`、`:19`、`:29`；`deploy/ots/profile.yaml:89`、`:112`、`:117` 只用 tag。
3. **燒卡時沒驗映像**：節點 firstload 只比對同一張卡上的 `manifest.sha256`（`batman-ots-firstload:131-143`）。
4. **`build-board --card-only` 在 Pi 4 做不出卡**：firmware `scripts/build-board.sh:256-263` 只傳舊變數；`build-ab-image.sh:130-134` 拒絕 #405 映像。
5. **（第三輪找到）OS 提交綁在每個 tenant 的健康上**：沒有閂的 tenant 要 drift OK 才提交（`batman-autocommit:16`、`:607-617`）。預載之後，任何 OTS 起不來的節點（RAM 不夠、tar 被隔離）每次 OTA 都退版。

## 2. 影響

現場新做的 Pi 4 卡沒有 TAK 伺服器；OTS 映像內容取決於建的那天；沒有 SBOM 可對 CVE（#73 第 4 關）；卡裡的容器映像沒有機器檢查說「這就是這版韌體要的那一組」；預載後，OTS 壞掉的節點連 OS 的安全更新都進不去。

## 3. 先前技術（Prior art）

調查原文：`405-card-ots-prior-art.md`（每條附網址、✅／⚠️；第三輪依停止規則重做一次，在同檔「Round-3 redo (2026-12-19, stop rule)」段）。證明與 SBOM 沿用 #108 的 `108-prior-art.md` §E、§F。**調查都沒有遇到專利文件**（no patent documents met）；本設計用的都是公開標準與開源工具。

| 主題 | 既有做法 | 本設計採用 | 不同處與理由 |
|---|---|---|---|
| 做卡時預載容器 | balena `preload`；Foundries `/var/sota/…`；Mender、Yocto `container-import` 帶 tar、裝置上載入 | 資料分割區（p6）放 `docker save` 的 tar；節點第一次開機 `docker load`（既有 firstload） | 帶 tar 的代價算進 p6（最小卡 32 GB）。不採 balena：燒卡電腦是 WSL，而節點的載入、隔離、閘門流程已審過、真機跑過 |
| 預載清單寫在哪 | Torizon `*.lock.yml`＋TUF；Foundries `APP_SHORTLIST`＋TUF；Ubuntu Core `snap-revision` 在簽過的 assertion 裡 | 雜湊寫進系統自己已簽的發版內容（`payload-images/`，隨 `root.squashfs` 由 S 簽） | 沿用韌體已有的離線簽章鏈；節點端驗這份清單本版不做（S-c） |
| **OS 更新何時提交**（第三輪重做） | Foundries、Torizon、Mender、balena、Ubuntu Core **都不以「所有 app 健康」為 OS 提交條件**：看平台本身健康，或只看這次更新動到的 app（Mender 的 `ArtifactCommit` 狀態腳本、Foundries 的 aktualizr-lite 只回滾這次更新的 app、Ubuntu Core 的 gadget／kernel 健康檢查） | 「上膛時健康、試用時變壞」才擋；上膛時就不健康的不擋 | 我們保留「試用中 tenant 當掉就退版」（274 §12.13 擁有者決定），所以不是完全不看 app，而是只看這次更新可能弄壞的；比上述系統嚴格 |
| CI 建出的雜湊經 PR 進清單 | lockfile bot 更新雜湊 | PR 檢查（提醒） | 核對點在簽章時，不在合併時（下一列） |
| **綁定的核對點**（第三輪重做） | TUF／in-toto：簽 target 的人先驗它的來源紀錄；SLSA「verify provenance before use」：驗證明裡的 source digest、builder、workflow | R11 驗 `images.sha256` 的 GitHub 證明，取得實際的 commit 與 workflow，再在那個 commit 上 lint、比對到 pin 的輸入 | 沿用 `r2_r6_attestations` 已有的做法（`release_sign.py:376-400`），對象從韌體檔換成 OTS 清單 |
| 映像換版的發布節奏 | Foundries waves、Ubuntu Core validation sets：一組 app 版本綁在一個裝置可驗的集合上 | IMAGE 集合綁在韌體版本上；換集合要 `--allow-ots-image-change` | 沒有把映像推到現場的機制（另案），所以預設拒簽 |
| Python 依賴釘選 | pip 雜湊模式；建置期依賴（pypa/pip#12942）先裝好、`--no-build-isolation` | 兩段 | 禁止 `--no-require-hashes` |
| apt 釘選 | deb822 `Snapshot:`／repro-sources-list.sh | 釘一個快照時間點 | — |
| 基底與可重現 | digest；`SOURCE_DATE_EPOCH` | 照做 | **不宣稱可重現** |
| 工作流程釘選 | #108 `lint_workflows`（`release_sign.py:623-664`） | 拆通用規則，加本 workflow 規則 | lint 只防失誤，不防蓄意（§15） |
| 建置工具與讀者同版 | — | CI 起 sha256 釘住的 dockerd 27.3.1 靜態版建、存、載；R11 比對 rootfs 的 dockerd 版本 | §14 |

採用的結構：**balena／Foundries 的「做卡時放進資料分割區」＋ Mender 的「帶 tar、裝置上載入」＋ Torizon／Foundries／Ubuntu Core 的「預載清單在系統已簽的發版內容裡」＋ SLSA／TUF 的「簽之前驗來源紀錄」＋ Foundries／Mender 的「只因這次更新弄壞的 app 回滾」**。

## 4. 設計

### 4.0 流程總覽

```
(1) PR①  ots-images.yml、釘選、engine.lock、fetch-pinned.sh、ots_sbom.py、PR 檢查（提醒）、card405 P6_IMAGES → 合併
(N) PR-N 節點：batman-slot 上膛寫 ota-armed.tenants；autocommit 只讓記錄為 OK 的 tenant 擋提交；reset 清掉它 → 合併
(2) 擁有者在 main dispatch ots-images.yml → artifact（三個 tar、manifest.sha256、size、source、SBOM）＋ 證明
(3) 發布腳本：下載、驗證明、gzip、上傳 Batman-P release；印出 ots/<set>/ 內容 → 擁有者 commit 到 Batman-P；印出三個檔
(4) PR②  deploy/ots/images.{sha256,size,source}、Makefile 三行、OTS tag → 合併
(5) PR③  release_sign.py：lint 拆分、R1 分段、R11-OTS、record() 新欄位（在 B 組之後）；Batman-P cve-collect 讀者
(6) firmware 改 pin → 建置 → release_sign.py：R1 列出輸入變動、R11-OTS 一次核對 → S 簽 → 紀錄
(7) 做卡：P6_IMAGES = Batman-P release 的那一組；card405 驗 S、比對、量空間、放進 p6
(8) 節點：既有 firstload；之後每次 OTA 上膛記 tenant 健康
```

### 4.1 OTS 映像在 CI 建（`.github/workflows/ots-images.yml`，Batman）

**釘選**（都在 `deploy/ots/`、經 PR 改）
- `profile.yaml` 每個映像加 `digest:`（postgis、rabbitmq）；CI 檢查拉下來的映像 config 的版本等於 `ref` 的 tag。
- `Dockerfile`：`FROM python:3.13@sha256:…`；apt 一個快照時間點；OTS 兩段（`build-requirements.lock` 帶雜湊 → `pip wheel --no-deps --no-build-isolation`（完整 clone、帶 tag）→ `requirements.lock` 每行帶雜湊、`--require-hashes`）；lock 記的 OTS commit 等於 `v<版本>^{}`。
- `deploy/ots/engine.lock`：dockerd 27.3.1 arm64 靜態版的網址與 SHA-256（含 dockerd、containerd、runc、docker CLI）；buildx 外掛的網址與 SHA-256。⚠️ 網址與檔案內容實作時確認。
- **OTS 的 tag 帶 set 編號**（決定 3）：`ots.manifest` 與 `build-arm64.sh` 的 `TAG` 在 PR② 換成 `batman/ots:<OTS 版本>-arm64-r<run>`。同一個 tag 永遠只對到一組位元組。

**輸入集合**（常數 `OTS_INPUTS`，`scripts/ci/ots-inputs.txt`，R11 與 PR 檢查共用）：`deploy/ots/Dockerfile`、`deploy/ots/*.lock`、`deploy/ots/profile.yaml`、`deploy/ots/ots.manifest`、`deploy/ots/engine.lock`、Dockerfile 建置 context 裡的其他檔（`deploy/ots/` 下 `.dockerignore` 沒排除的）、`.github/workflows/ots-images.yml`、`scripts/ci/`。workflow 呼叫的每一支腳本都必須在 `scripts/ci/` 下（lint 檢查 `run:` 只呼叫這個目錄的腳本）。

**觸發與權限**
- 觸發：`pull_request`（只建、只測，不產生 set）與 `workflow_dispatch`（只在 `refs/heads/main` 產生 set）；沒有 `push`；沒有 `inputs`。
- 建置 job `contents: read`；attest job 只在 `github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch'`，`id-token: write`、`attestations: write`。
- `runs-on: ubuntu-24.04-arm`（`.github/workflows/ci.yml:429` 已用）。

**工作流程規則**（`release_sign.py` 的 `lint_workflows` 拆成 `lint_generic`＋`lint_release`（行為不變）＋`lint_ots_images`，在 PR③）。`lint_ots_images` 另外要求：沒有任何 cache（`actions/cache` 不收 `CACHE_GUARD` 例外、`cache-from`、`cache-to`、`type=gha`、`setup-*` 的 cache 輸入）；`permissions:` 照上一段；`runs-on` 等於 `ubuntu-24.04-arm`；`run:` 裡的映像引用都帶 `@sha256:`；觸發沒有 `push`、`pull_request_target`、`workflow_run`、`inputs`；attest job 的 `if:` 正好是上面那一句；下載只准 `scripts/ci/fetch-pinned.sh <URL> <64 hex>`；`run:` 呼叫的腳本只在 `scripts/ci/`。**lint 防的是我們自己的失誤**（它是文字規則，看不到被呼叫腳本裡做什麼），蓄意的作者由 R11 的證明與 R1 的人工審查處理（§15）。

**建置 job**
1. `fetch-pinned.sh` 取 dockerd 27.3.1 靜態版與 buildx；起 tgz 裡的 containerd（自己的 socket、root 在 `$RUNNER_TEMP`），再起 dockerd：`--containerd <那個 socket>`、`--data-root`、`--exec-root`、`--pidfile` 在 `$RUNNER_TEMP`、自己的 `-H unix://` socket、`--storage-driver overlay2`、`--bridge=none`、`--iptables=false`、傳統映像庫（27.3.1 預設）。之後所有 `docker` 指令都 `-H unix://<這個 socket>`。
2. postgis、rabbitmq：照 digest 拉、`docker tag` 回 `ref`、`docker save`。
3. OTS：用釘的 buildx 照釘選建、tag 帶 `-r<run>`、`docker save`。
4. `images/`：三個 tar；`manifest.sha256`（`sha256sum *.tar`，照檔名排序）；`size`（三個映像 `docker image inspect -f '{{.Size}}'` 的總和）；`source`（一行：`run=<id> attempt=<n> commit=<40 hex> runner=<ImageOS/ImageVersion> engine=27.3.1 engine_sha256=<…>`；`engine=` 取自 `docker version` 的 Server 版本，不是寫死）。
5. SBOM（syft，`fetch-pinned.sh` 取）：每個 tar 一份 CycloneDX JSON；`scripts/ci/ots_sbom.py` 補寫：`specVersion` 必須是 `1.6`（不是就失敗）、`metadata.component.name` = tar 檔名、`metadata.component.version` = set 名稱 `ots-<OTS 版本>-run<run>-a<attempt>`、`metadata.properties` 加 `batman:tar-sha256` = 那個 tar 的 SHA-256。**公開 CI 不跑 grype**。
6. 讀者測試：
   - 起**第二個**全新的 dockerd 27.3.1（空 data-root），`docker load` 每個 tar；`docker version` Server = 27.3.1、`docker info` 的 containerd = tgz 那版；對 `ots.manifest` 每個 `IMAGE` 跑 `inspect`；
   - 每個 tar 的 `RepoTags` 聯集正好等於 `IMAGE` 集合；
   - OTS 版本字串 = `GATEWAY_OTS_VERSION`（gateway `check_ots_version`，`deploy/ots/gateway/batman_eud_gateway/app.py:317-327`）；
   - firstload 的載入段：照 `tests/prov-p2/firstload-gate-255.sh:18-19` 抽出、在 `busybox sh` 下跑，`docker` 指向第二個 dockerd；
   - 峰值量測：在照 §4.3 第 5 步規則算出大小的 loop ext4（`-m 0`）當 data-root 載入一次，記錄 `df` 峰值；失敗 → FAIL（T-O6）。
7. artifact `ots-images-<run>-a<attempt>`：`images/`；SBOM 另一個 artifact，`retention-days: 5`（#108 O1；長期那份在 Batman-P）。

**attest job**：對三個 tar 與 `manifest.sha256` 做 build provenance（SLSA L2）。R11 驗的是 `manifest.sha256` 的證明（小檔，簽章電腦不必下載 tar）；tar 的證明給發布腳本與稽核用。

### 4.2 發布一組映像（`scripts/ots-images-publish.sh`，擁有者的電腦，一般使用者）

**權杖**：fine-grained token，Batman-P `contents: write`（release 需要）與 Batman `actions: read`；放在 `~/.config/batman/ots-publish.token`（0600），腳本只以 `GH_TOKEN` 讀它。**照實寫**：Batman-P 就是簽章紀錄的 repo（`release_sign.py:6`），`contents: write` 能改整個 repo（`sign-records.jsonl`、`releases/`、`cve/grype.yaml`、`field/`）；Batman-P 是否能設 branch protection 看擁有者的方案 ⚠️。所以腳本**只上傳 release 檔**，`ots/<set>/` 由擁有者以自己的身分 commit；這台電腦本來就有完整權限的 `gh` 登入（X9），token 不降低 X9 的風險，只讓「token 檔單獨外洩」時的範圍變小。

1. `images.source` 先驗格式（run、attempt 數字；commit 40 hex），再 `gh run download <run>`；`gh run view --json headSha,event,headBranch,path` 確認 run 是 main 上 `ots-images.yml` 的 dispatch、`headSha` = `commit`；`gh attestation verify` 每個 tar 與 `manifest.sha256`（`--repo`、`--signer-workflow …/ots-images.yml`、`--source-ref refs/heads/main`、`--source-digest <commit>`、`--deny-self-hosted-runners`）；任何一項不過、或 API 回 5xx → 停。
2. 每個 tar `gzip -n -9`；超過 1.9 GiB 切成 `.partNN`（GitHub release 單檔上限 ⚠️ 實作前確認）。
3. release `ots-<OTS 版本>-run<run>-a<attempt>`（Batman-P）：不存在就建立、上傳全部；已存在就比對 release 裡的 `images.sha256`（解壓後 tar 的雜湊）：相同 → 只補缺的；不同 → 拒絕；**不刪任何東西**。
4. 印出 `ots/<set>/` 的內容（三份 `sbom-<名>.cdx.json`、`images.sha256`、`images.source`）到本機資料夾，給擁有者 commit 到 Batman-P。
5. 印出 `images.sha256`、`images.size`、`images.source`，給 PR②。

### 4.2a PR 檢查（`scripts/ci/check-ots-images.sh`，`ci.yml` 一個 job，`actions: read`、`contents: read`，**建議性**）

這個 repo 的 PR 檢查不是必過的（`ci.yml:5`），PR 跑的也是它自己那一版的腳本。所以它**只是提醒**，不是綁定；綁定在 R11（§4.5）。

1. **釘選與映像組不一致**（每個 PR）：`git diff --quiet <images.source commit> HEAD -- $(cat scripts/ci/ots-inputs.txt)`；不相等 → **提醒**（job 摘要寫「images stale: rebuild before the next release」，不是紅燈）。改釘選的 PR 照常合，之後 dispatch、PR② 換 `images.*`。
2. **動到 `images.*` 的 PR**：`images.source` 格式；`gh run view` 是 main 上 `ots-images.yml` 的 dispatch、成功、`headSha` = `commit`；artifact 的 `manifest.sha256`、`size`、`source` 等於 PR 裡的三個檔；GitHub API 5xx、artifact 過期 → 紅。
3. **檔名與 tag**（`check-payload-manifest.sh` 新一段，由本檢查呼叫；`payload-manifest-sync.yml` 的 `paths:` 也加 `deploy/ots/images.*`、`*.lock`）：`images.sha256` 的檔名照契約；行數等於 `ots.manifest` 不重複 `IMAGE` 的個數。
4. `images.source` 缺（還沒有第一組）→ 只跑 3；`images.sha256` 存在而 `images.source` 缺 → 紅。

### 4.3 燒卡（`scripts/lib/card405.sh`，新參數 `P6_IMAGES`）

`P6_IMAGES=<一個資料夾>`，選填；不給就和今天一樣。

1. **只在 S 驗過時允許**：`TRUST` 是 rel 或 bench；`other`／`UNVERIFIED` → 拒絕。`REPAIR_P1=1`、`P6_PAYLOAD` 有值 → 拒絕。
2. **讀清單**（已驗 S 的 `root.squashfs`，`unsquashfs -cat` 逐檔）：`usr/share/batman/payload-images/opentakserver/images.sha256`、`images.size`；`usr/share/batman/payload-golden/opentakserver/ots.manifest`。每個 channel 都當不可信輸入：大小上限（各 64 KiB）、格式（sha256sum 兩欄、檔名契約、整數），任何一個缺或不對 → 拒絕。
3. **取得 tar**：`SUDO_USER` 有值且 `id -u "$SUDO_USER"` ≠ 0，否則拒絕（`wsl -u root` 開的 shell 沒有 `SUDO_USER`，照設計拒絕）。列出 `P6_IMAGES` 與 `sudo -u "$SUDO_USER" sh -c 'cat -- "$@" | gunzip' sh <分段…>` 都以使用者身分做，分段照數字排序；root 只收標準輸出寫進 `$TMP`（磁碟上、0700），不打開使用者的路徑、不解析 gzip。每個 tar 上限 `2 × images.size`、逾時；`$TMP` 開頭要有 `3 × 2 × images.size` 的可用空間，寫入時邊寫邊檢查；子程序 pid 記下，cleanup 收。
4. **比對**（root 的副本）：tar 集合與 `images.sha256` 完全相同、每個 SHA-256 相等；之後才以 `tar -xOf <tar> manifest.json`（上限 1 MiB）交給 `python3 -I` 的小解析器取 `RepoTags`，聯集等於 `ots.manifest` 的 `IMAGE` 集合、每個 tar 至少一個。
5. **p6 大小**：T＝tar 總大小、I＝`images.size`、M＝最大的單一 tar（`docker load` 的暫存，moby `load.go`）。預設 `P6_MIN = ceil((T + I + M) × 1.03 / MiB) + 2048`（1.03：inode 表約 1.56% 加 journal，審查 A-m3 算的；`-m 0` 所以沒有保留塊；2048：log、state、crash、canary 的 16 MiB 門檻 `batman-autocommit:132` 與 docker 其他暫存）。`P6_MB` 沒給 → 用 `P6_MIN`；給了而小於 → 拒絕。卡的映像 `4016 + P6_MB + 2` MiB 大於 28672 MiB → 拒絕（32 GB 卡的實際容量 ⚠️ 用手上的卡量）。**放進 tar 之後再量一次**：p6 `df` 的可用空間 ≥ I＋M＋2048 MiB，否則拒絕（公式只決定預設，量到的才算數）。估計：P6_MIN ≈ 15 GiB、映像 ≈ 19 GiB。
6. **寫入 p6**（`mkfs.ext4 -m 0`）：`apps/opentakserver/images/`（root、0755）放 tar（0644）與 `manifest.sha256`（內容 = 已簽的 `images.sha256`）；`apps/opentakserver/ots.manifest` 從已簽的 golden 複製，0644 root。其他設定不放（節點 refresh 補齊，`95-batman-storage:510-530`）。
7. 輸出：rel `P6: <n> images preloaded, verified against payload-images/opentakserver/images.sha256 (signed with the image); OTS needs a Pi 4 with 8 GB and a card >= 32 GB`；bench `… (bench: test root T, public — not an authenticity check)`。

**旁路**：沒有。

### 4.4 `build-board.sh --card-only` 在 Pi 4 走新格式（firmware）

- 建置時（非 root）以樹的擁有者身分、清掉 `GOOS`／`GOARCH`，`go build` 主機版 `batman-relverify`；`--card-only`（root）傳成 `RELVERIFY`。
- 第 9 步 Pi 4：傳 `PAYLOAD`、`MANIFEST`、`EEPROM="${EEPROM:?…}"`、`RELVERIFY`、`P6_IMAGES`；不傳 `ROOTFS`／`BOOTDIR`／`P6_PAYLOAD`；跑新格式不變式（N1–N6）。`bcm2710` 加 `P6_IMAGES` → 拒絕。

### 4.4a 韌體裡的清單（`feed/batman-payload-host/Makefile`）

`batman-payload-ots` 的 install 在 PR② 加：
```
$(INSTALL_DIR)  $(1)/usr/share/batman/payload-images/opentakserver
$(INSTALL_DATA) ../../deploy/ots/images.sha256 $(1)/usr/share/batman/payload-images/opentakserver/images.sha256
$(INSTALL_DATA) ../../deploy/ots/images.size   $(1)/usr/share/batman/payload-images/opentakserver/images.size
$(INSTALL_DATA) ../../deploy/ots/images.source $(1)/usr/share/batman/payload-images/opentakserver/images.source
```
**不在** `payload-golden/`：refresh、`chk_golden`、guardian 的 `GOLD` 都只看 `payload-golden`（`95-batman-storage:505-506`；`scripts/daily-validation.sh:615-640`；`payload-guardian-run.sh:28`），節點上沒有讀者。讀者：`card405.sh`、`check-payload-manifest.sh` §3（`:59-66`）、R11（§4.5）、`record()`。

### 4.5 簽章時（`scripts/lib/release_sign.py`，PR③，在 #405 B 組之後，同一檔）

**R11-OTS：OTS 映像組唯一的核對點**（離線讀取 + 和 R2–R6 同樣呼叫 `gh attestation verify`；一項不過就拒簽）。韌體裡沒有 `payload-images/opentakserver/`（還沒有第一組）→ 整段跳過，紀錄寫 `ots: none`。否則：

1. 從**已驗 rootfs** 讀 `payload-images/opentakserver/images.sha256`、`images.size`、`images.source`（`c.rootfs_cat`，上限 64 KiB，格式嚴格：`run`、`attempt` 數字、`commit` 40 hex、`engine` 版本字串）。
2. **證明**：把 rootfs 的 `images.sha256` 寫到暫存檔，`gh attestation verify <它> --repo winson3QQ/Batman --signer-workflow winson3QQ/Batman/.github/workflows/ots-images.yml --source-ref refs/heads/main --source-digest <commit> --deny-self-hosted-runners --format json`；述詞照 `ATT_PREDS` 的寫法：`sourceRepositoryDigest` = `commit`、`buildConfigURI`／`buildSignerURI` = `ots-images.yml@refs/heads/main`、`buildTrigger` = `workflow_dispatch`、`runnerEnvironment` = `github-hosted`、`runInvocationURI` = `…/actions/runs/<run>/attempts/<attempt>`、subject 的 sha256 = 這個檔的 sha256。**這一步證明「這份清單是那個 commit 上的 `ots-images.yml` 建出來的」**，`images.source` 不再是自己說了算。
3. `commit` 在 Batman `origin/main` 上，且是 R8 pin 的祖先（`is_ancestor`，`release_sign.py:107`）。
4. `git diff --quiet <commit> <pin> -- <OTS_INPUTS>`（清單從 **pin** 那一版的 `scripts/ci/ots-inputs.txt` 讀，並且 pin 那一版的清單不能比 `commit` 那一版的少）；不相等 → 拒簽（「映像組比釘選舊，要重建」）。
5. lint（`lint_generic`＋`lint_ots_images`）對 **`commit` 那一版**的 `ots-images.yml` 跑（`c.file_at(c.bm, commit, …)`）；第 4 步相等時也就等於 pin 那一版。
6. **讀者版本**：rootfs `usr/lib/opkg/info/dockerd.control` 的 `Version:` 去掉 `-r<n>`，要等於 `engine=`（⚠️ 換成 apk 時路徑不同，那時這一步讀不到 → 拒簽，fail-closed）。
7. **Batman-P 那一組**：records clone 裡 `ots/<set>/images.sha256` 存在而且和 rootfs 的相同；`<set>` 由 `images.source` 的 run、attempt 決定。缺 → 拒簽（「先把 ots/<set>/ commit 到 Batman-P」）。
8. **IMAGE 集合**：這一版從已驗 rootfs 的 `payload-golden/opentakserver/ots.manifest` 讀；上一版從 `releases/<prev 版本>/ots.manifest` 讀（`record()` 從本版起存；沒有這個檔的上一版 → 從 `c.prev["feed"]` 那個 Batman commit 讀）；不同 → 拒簽，除非 `--allow-ots-image-change`。第一次發版不比。

**R1 的清單**：除了既有的韌體、Batman 清單，另起兩段：「`<上一版的 images.source commit>..<這一版的 commit>` 之間動到 `OTS_INPUTS` 的 commit」（建出這組映像之前的變動，含「改了又改回」的那一次）與「`<commit>..<pin>` 動到 `OTS_INPUTS` 的 commit」（第 4 步保證是空的，印出來讓擁有者看到）。

**`record()`** 在 `releases/<v>/` 多寫：`ots-images.sha256`、`ots-images.source`（rootfs 的位元組）、`ots.manifest`、`attestation-ots-images.json`；`record.json` 的 `sha256` 欄位加這兩個清單檔的雜湊，加 `ots_set`（set 名稱或 `none`）與 `allow_ots_image_change`（true／false）。

### 4.5a CVE 報告的讀者（Batman-P `scripts/cve-collect.py`，#108 ⑤ 的分支 `test/108-cve-collect`）

- `SPARSE`（`cve-collect.py:33`）與 `cve-report.yml:23-30` 的 sparse 清單都加 `ots/`（self-check `:124-125` 要兩者相同）。
- 對 `sign-records.jsonl` 裡每一筆 `ots_set` ≠ `none`、而且版本不在 `field/retired` 的紀錄：要有 `ots/<set>/`，它的 `images.sha256` 等於 `releases/<v>/ots-images.sha256`；`images.sha256` 的每一行都有一份 SBOM，SBOM 的 `batman:tar-sha256` 等於那一行、`check_sbom(b, <set>)` 通過（`specVersion` 1.6、`metadata.component.version` = set）；缺任何一項 → 報告紅。
- `ots/retired.txt` 只能列「沒有任何未退役的已簽版本引用」的 set；列了仍被引用的 → 紅。
- 現有節點上 WSL 建的那組（tag `1.7.13-arm64`）不在任何紀錄裡：照 #108 的做法放 `field/ots-wsl-<sha12>/`（擁有者手上有那組的話），否則列殘餘（§16）。

### 4.6 合併順序與各 PR 驗什麼

| 順序 | PR | 驗什麼 | 這時真機跑過沒 |
|---|---|---|---|
| 1 | Batman PR①：`ots-images.yml`、釘選、`engine.lock`、`ots-inputs.txt`、`fetch-pinned.sh`、`ots_sbom.py`、`check-ots-images.sh`（提醒）、`card405.sh` 的 `P6_IMAGES`、測試 | T-O1–T-O3、T-O5、T-O6、T-C1–T-C7、T-L1、T-Q1 | 否 |
| 2 | Batman PR-N：`batman-slot` 寫 `ota-armed.tenants`、`batman-autocommit` 新規則、`reset.go` 清掉、測試 | T-N1–T-N6、T-A1 | **要**：45d7 上 T-N5（真 OTA 兩臂） |
| 3 | （合併後）main dispatch → 發布 → 擁有者 commit `ots/<set>/` | T-P1、T-K1 | 否 |
| 4 | Batman PR②：`images.*`、Makefile 三行、OTS tag 帶 `-r<run>` | T-Q1（PR 檢查） | 否 |
| 5 | Batman PR③（B 組之後）：lint 拆分、R1、R11-OTS、`record()`；Batman-P `cve-collect` 讀者 PR | T-O4、T-S1–T-S4、T-B1 | — |
| 6 | firmware：改 pin、`build-board --card-only` | T-F1、T-F2 | 否 |
| 7 | （出貨映像）簽章 → 做卡 → 45d7 T-R1 | T-R1 | **是** |

PR① 不改任何出貨行為（沒有 `images.*` 就不能預載）。PR-N 改節點行為，和映像無關，可以先合；它要在第一批預載卡出貨的韌體裡。

### 4.7 節點：OTA 提交只看「這次更新弄壞的」tenant（擁有者決定 1）

**新的儲存值** `/opt/batdata/state/ota-armed.tenants`（p6，0600 root，tmp＋`mv`＋`sync`，照 `ota-armed.mesh`）：
```
v1 <boot_id 前 8 碼> <目標 slot>
<tenant> OK|DRIFT|NONE
…
```
- **寫者：`batman-slot` 的新函式 `arm_tenants_record`**，在每個呼叫 `arm_mesh_record` 的地方（`cmd_arm` `batman-slot:828`、try-other `:1515`）緊接著呼叫。每個 `/opt/batdata/apps/*/` 有 `*.manifest` 的 tenant 一行：這次開機的 `$RUNDIR/batman-payload-<t>-drift.json` 存在、不是連結、60 秒內、`"status":"OK"` → `OK`；存在而不是 OK → `DRIFT`；沒有或過期 → `NONE`。寫不出來 → `warn`，照樣上膛（試用時會全擋 = 今天的行為）。
- **讀者：`batman-autocommit`**（試用槽，新程式）。開機讀一次（和 `ota-armed.mesh` 同一處）。**採用條件**：第一行 `v1`、boot_id 等於 boot-reasons 的倒數第二行（上膛那次開機，同 `:489-490`）、slot 等於這次的 slot、每行格式對、tenant 名稱合 `[a-z0-9][a-z0-9_-]*`。採用時：tenant 記為 `OK` → **照今天擋**（drift 要 OK）；記為 `DRIFT`／`NONE` → **不擋**，每次開機記一行 `payload <t>: not gating — unhealthy when the OTA was armed (<狀態>)` 與 `otalog AC TENANT-NOGATE t=<t> armed=<狀態>`；檔裡沒有的 tenant（這次更新才出現的）→ 擋。**不採用**（缺、boot_id 不符、格式錯、讀不到）→ 全部擋，記一行 `tenants: no usable ota-armed.tenants — every tenant gates (fail-closed)`。
- 既有規則都不變：firstload 閂（`:611`）、docker 引擎與 canary（`:594-606`、`:678`）、「試用中健康的 tenant 當掉就退版」（274 §12.13）。
- 已提交後（`COMMITTED`）刪掉這個檔（和 `ota-armed.mesh` 同一行 `:697`）；`reset.go:189` 的清單加它。
- `halow-status`：不改（DRIFT 行照舊顯示；「不擋」的說明在 autocommit 的 log 與 ota-trace）。

**為什麼是上膛時**：上膛那次開機跑的是已提交的槽，它的 tenant 健康就是「更新前」；試用槽開機時 tenant 的狀態已經是「更新後」。`ota-armed.mesh` 已經用同一個時點、同一個寫者、同一個採用條件解決「更新前的網路狀態」，這裡照搬。

## 5. 擁有權

| 資源 | 唯一寫入者 | 讀者（唯讀） |
|---|---|---|
| `deploy/ots/` 釘選、lock、`engine.lock`、`images.*`、`scripts/ci/ots-inputs.txt` | 開發者經 PR | `ots-images.yml`；PR 檢查；韌體建置；`release_sign.py` R1、R11 |
| CI artifact、SBOM artifact | `ots-images.yml` 建置 job | 發布腳本；PR 檢查 |
| Actions cache | 其他 workflow（`app-tests.yml:49`、`release-scan.yml:17`） | 本 workflow 不讀（lint） |
| 證明 | attest job | 發布腳本；**R11**；`record()` |
| Batman-P release `ots-*` | 發布腳本（只補不刪） | 擁有者下載給 `P6_IMAGES` |
| Batman-P `ots/<set>/` | **擁有者**（commit 發布腳本印出的內容） | R11 第 7 步；`cve-collect.py` |
| Batman-P `releases/<v>/ots-*`、`record.json` 的 OTS 欄位 | `release_sign.py` `record()` | R11 第 8 步（下一版）；`cve-collect.py` |
| 韌體 `payload-images/opentakserver/` | 韌體建置 | `card405.sh`；R11；`record()` |
| root 的副本（`$TMP`） | `card405.sh` | `card405.sh` |
| 卡上 p6 `apps/opentakserver/ots.manifest` | 交接：`card405.sh`（做卡）→ 第一次開機起 95 `refresh_payload_config` | payload-run、guardian、autocommit |
| 卡上 p6 `apps/opentakserver/images/` | 交接：`card405.sh`（做卡）→ 第一次開機起 firstload | dockerd |
| p6 `state/ota-armed.tenants` | `batman-slot`（上膛時寫；`COMMITTED` 時由 autocommit 刪，見下） | `batman-autocommit` |

`ota-armed.tenants` 的刪除照 `ota-armed.mesh` 的既有分工：上膛時 `batman-slot` 寫，試用提交時 autocommit 刪（`:697`），恢復原廠時 `reset.go` 刪。三者在時間上互斥：上膛在已提交的槽、提交在試用槽、恢復原廠在 helper 的 reset（之後重開機）；同一次開機不會同時是上膛與試用。

## 6. 契約

| 介面 | 寫者 / 讀者 | 格式與何時有效 | 缺、舊、格式錯 | 誰寫得到 | 對面讀者的測試 |
|---|---|---|---|---|---|
| `images.sha256` | PR② → 韌體 / `card405.sh`；R11；`record()`；PR 檢查 | sha256sum 兩欄、檔名契約、照檔名排序 | 缺 → 不能預載；格式錯 → 拒絕；沒有證明 → 拒簽 | repo 寫權；最後 R11 證明＋S | T-C1、T-S4、T-Q1 |
| `images.size` | 同上 / `card405.sh` | 一個十進位整數 | 缺或錯 → 拒絕 | 同上 | T-C1、T-C5 |
| `images.source` | CI 寫、發布腳本印 → PR② / R11、PR 檢查、發布腳本 | 一行 `key=value`（§4.1 第 4 步），進 shell 前驗格式 | 缺而有 `images.sha256` → PR 紅、拒簽；和證明不符 → 拒簽 | 同上；R11 以證明核對 | T-S4、T-Q1 |
| `manifest.sha256` 的證明 | attest job / R11、發布腳本 | GitHub artifact attestation（Sigstore bundle） | 沒有、述詞不符 → 拒簽 | GitHub OIDC（B17） | T-S4 |
| `scripts/ci/ots-inputs.txt` | PR / R11、PR 檢查 | 一行一個 pathspec | pin 那版比 source 那版少 → 拒簽 | repo 寫權 | T-S4 |
| `ots.manifest` 的 `IMAGE` 集合 | PR / `card405.sh`、payload-run、`chk_golden`、R11 | 既有格式；OTS tag 帶 `-r<run>` | tar `RepoTags` 不符 → 拒絕；和上一版不同 → 拒簽（除非旗標） | 同上 | T-C1；T-S3 |
| tar `RepoTags` | CI / `card405.sh`、節點 dockerd | docker-archive（27.3.1 傳統映像庫） | 不符 → 拒絕 | CI | T-O2；T-R1 |
| rootfs `dockerd.control` `Version:` | 韌體建置（opkg） / R11 | `27.3.1-r3` | 讀不到或 ≠ `engine` → 拒簽 | 韌體建置 | T-S4 |
| OTS 版本字串 | CI / gateway `check_ots_version` | = `GATEWAY_OTS_VERSION` | 不等 → CI 擋 | CI | T-O5 |
| p6 `images/manifest.sha256` | `card405.sh` / firstload | = 已簽清單 | firstload 既有 | — | T-C2 |
| p6 `ots.manifest` | `card405.sh` → 95 / payload-run | = golden；0644 root | 95 每次開機照 golden 刷新 | — | T-C2 |
| `P6_IMAGES` | 擁有者 / `card405.sh` | 資料夾 | 缺、多、壞壓縮 → 拒絕 | 燒卡電腦上的一般使用者 | T-C1、T-C3 |
| `EEPROM`（`--card-only`） | 操作員 / `card405.sh` | `<timestamp> <sha256>` | 缺 → 拒絕 | 操作員 | T-F1 |
| Batman-P `ots/<set>/sbom-*.cdx.json` | 擁有者 commit（CI 產出） / `cve-collect.py` | CycloneDX 1.6；`metadata.component.name` = tar 檔名、`.version` = set；屬性 `batman:tar-sha256` | 缺、不符 → 報告紅 | Batman-P 寫權 | T-B1 |
| Batman-P `ots/<set>/images.sha256` | 擁有者 commit / R11 第 7 步、`cve-collect.py` | 同韌體那份的位元組 | 缺或不同 → 拒簽；報告紅 | 同上 | T-S4、T-B1 |
| `releases/<v>/ots-images.*`、`ots.manifest`、`record.json` 的 `ots_set`、`allow_ots_image_change` | `record()` / 下一版 R11、`cve-collect.py` | 位元組 = 已驗 rootfs 的 | 下一版缺 `ots.manifest` → 從 `c.prev["feed"]` 讀 | 簽章電腦 | T-S3、T-B1 |
| Batman-P `ots/retired.txt` | 擁有者 / `cve-collect.py` | 一行一個 set | 列了仍被引用 → 紅 | 同上 | T-B1 |
| `--allow-ots-image-change` | 擁有者 / R11 | 旗標，記進紀錄 | 沒給而集合不同 → 拒簽 | 擁有者 | T-S3 |
| p6 `state/ota-armed.tenants` | `batman-slot` / `batman-autocommit` | §4.7；上膛那次開機寫，下一次開機（試用）讀 | 缺、boot_id 不符、格式錯 → 全部擋（fail-closed = 今天）；寫不出 → 上膛照做 | root（p6 `state/` 0700，`#280`）；容器沒有這個 bind（`254-h23-harness.md:383` F35） | T-N1–T-N4 |
| 舊韌體上膛、新韌體試用（升級的第一次） | 舊 `batman-slot` 不寫 / 新 autocommit | — | 缺 → 全部擋 = 今天的行為 | — | T-N4 |

## 7. 指令 × 欄位

| 指令 | `deploy/ots/` | artifact | 證明 | Batman-P | 韌體 `payload-images/` | 卡 p6 | p6 `ota-armed.tenants` |
|---|---|---|---|---|---|---|---|
| PR 合併 | 寫 | — | — | — | — | — | — |
| `ots-images.yml` PR | 讀 | 寫（不成 set） | — | — | — | — | — |
| `ots-images.yml` main dispatch | 讀 | 寫 | 寫 | — | — | — | — |
| PR 檢查 | 讀 | 讀 | — | — | — | — | — |
| 發布腳本 | — | 讀 | 讀 | 寫 release（只補） | — | — | — |
| 擁有者 commit | — | — | — | 寫 `ots/<set>/` | — | — | — |
| 韌體建置 | 讀 | — | — | — | 寫 | — | — |
| `release_sign.py` | 讀（source、pin） | — | 讀 | 讀 `ots/`、寫 `releases/` | 讀（rootfs） | — | — |
| `card405.sh` `P6_IMAGES` | — | — | — | 讀（下載的 release） | 讀（已簽的） | 寫 | — |
| `batman-slot` arm／try-other | — | — | — | — | — | — | 寫 |
| `batman-autocommit`（試用） | — | — | — | — | — | — | 讀；提交時刪 |
| 恢復原廠 | — | — | — | — | — | — | 刪 |

秘密：發布用 token（§4.2）。網路：CI、發布腳本、簽章（`gh attestation verify`，和 R2–R6 相同）；做卡不連網。

## 8. 功能 × 功能

| 功能 A | 功能 B | 交互 | 規則 |
|---|---|---|---|
| p6 預載 | p6 第一次開機長大 | 長大失敗（fail-open）就停在 P6_MB，到下一次 OTA（3b 每個槽第一次開機重試，`95-batman-storage:342-346`） | 預設照峰值算，放入後再量（§4.3 第 5 步） |
| p6 預載 | 閘門 | 未認領不載；認領時 helper 跑 firstload（`applynode.go:451-458`） | 不變 |
| p6 預載 | golden 刷新 | 卡上只有 `ots.manifest`，refresh 補齊；`payload-images/` 不被 refresh | §4.4a |
| p6 預載 | autocommit canary | p6 剩不到 16 MiB → 失敗 | 2048 MiB 保留＋放入後量 |
| p6 預載 | Pi 4 記憶體 < 7000 MB | `payload-run` 拒絕起 OTS → guardian DRIFT；**上膛時記 DRIFT → 試用不擋 → OS 照常提交** | §4.7；做卡輸出寫「需要 8 GB」 |
| tar 被隔離 | autocommit | 同上：上膛時 DRIFT → 不擋 | §4.7 |
| 映像換 tag 的韌體 | autocommit | 上膛時 OTS 是 OK → 試用時新 tag 不在本機 → DRIFT → **退版**（這次更新弄壞了它，照規則擋） | R11 預設拒簽（§4.5 第 8 步）；要簽加 `--allow-ots-image-change` |
| OTS 帶 set 編號的 tag | 換一組映像 | 每換一組就是換 IMAGE 集合 | 同上；映像送達機制做好之前，換組 = 重做卡 |
| 上膛時 tenant 剛好在 600 秒的當機窗內 | autocommit | 記為 DRIFT → 試用不擋 → 這次更新若弄壞它也會提交 | 接受（§16）；autocommit log 與 ota-trace 寫出「不擋」；擁有者可等它恢復再上膛 |
| p6 預載 | p6 改 LUKS（金鑰 #111） | 之後改 LUKS 時預載要寫進加密的 p6 | 由 #111 決定 |
| p6 預載 | 恢復原廠（#255 ⑦） | 由 ⑦ 決定；`ota-armed.tenants` 由 reset 清 | §16 |
| `--card-only` | `REPAIR_P1=1` | 修卡不碰 p6 | 加 `P6_IMAGES` → 拒絕 |
| 改釘選的 PR | PR 檢查 | 提醒（不是紅燈）；簽章時 R11 第 4 步拒簽直到重建 | §4.2a、§4.5 |
| 節點 dockerd 升版（feed 換） | R11 | rootfs 版本 ≠ `engine` → 拒簽，直到 CI 的 `engine.lock` 跟上、重建 | §4.5 第 6 步 |

## 9. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 安裝 / 第一次開機 | p6 空 | p6 有 tar 與 `ots.manifest`；95 補齊；認領、`valid` 後載入、guardian 起 | T-R1 |
| 第一次開機 p6 長大 `exit 1`（`95-batman-storage:276-278`） | — | 那次開機 p6 沒掛載、閘門擋住、不載入；下次開機重試 | 既有 |
| p6 沒長大（fail-open：`:281`、`:349-351`） | — | p6 = P6_MB，到下一次 OTA 重試；放入後量過可用空間 → 載入成功 | T-O6、T-C6、T-R1 |
| 一般開機 | — | tar 在 `loaded/`，firstload 不動作 | T-R1 |
| 關機、重開、載入中被打斷 | — | firstload 重試；dockerd 下次啟動把舊 `<data-root>/tmp` 改名後在背景刪（moby `prepareTempDir`，審查 A 讀原文；本節點 init 沒有 `DOCKER_TMPDIR`） | T-R1 斷電變體 |
| 升級（OTA），映像 tag 不變、OTS 健康 | 不碰 p6；OTS 擋提交 | 上膛記 OK → 照今天擋 | T-N5 臂 a |
| 升級（OTA），OTS 不健康（RAM、隔離、600 秒窗） | **每次退版** | 上膛記 DRIFT/NONE → 不擋 → 提交 | T-N5 臂 b、T-N2 |
| 升級（OTA），映像 tag 變了 | 退版 | 仍退版（上膛時 OK、試用時壞）；R11 預設拒簽 | T-S3；T-A1 |
| 升級的第一次：舊韌體上膛、v4 韌體試用 | — | 舊 `batman-slot` 不寫檔 → 全部擋 = 今天；之後的 OTA 才有新規則 | T-N4 |
| 降版到沒有 §4.7 的韌體 | — | 試用槽是舊 autocommit：不讀檔、全部擋（今天）；p6 的檔留著無害，下一次新韌體上膛覆寫 | T-N4 |
| 降版到沒有預載的韌體 | — | p6 映像照用；`payload-images/` 隨 rootfs 消失；舊 `card405.sh` 忽略 `P6_IMAGES`（輸出行可分辨） | §0a |
| 當機 / 當機迴圈 | — | firstload 失敗計數與隔離；autocommit 既有 | 既有 |
| 斷電（燒卡電腦） | — | `$OUT.part`；`$TMP` 由 trap 清；SIGKILL 留下 loop（§12） | T-C4 |
| 斷電（節點，上膛寫檔中） | — | `.tmp` 或舊檔；舊檔 boot_id 不符 → 不採用 → 全部擋 | T-N3 |
| 依賴重啟／不服務：GitHub、Sigstore | — | 發布、簽章時 API 無回應或 5xx → 停、拒簽（fail-closed）；做卡不受影響 | T-P1、T-S4 |
| 依賴重啟／不服務：guardian 沒在跑 | — | 上膛時 drift.json 過期 → 記 NONE → 試用不擋 | T-N1 |
| 依賴升級：改釘選 | — | PR 提醒；R11 第 4 步拒簽直到重建、PR② | T-Q1、T-S4 |
| 依賴升級：節點 dockerd | — | R11 第 6 步拒簽直到 CI 跟上 | T-S4 |
| 卡的大小 | — | 預載卡最小 32 GB；映像 > 28672 MiB 拒絕 | T-C5 |
| 各平台 | Pi 4 | Pi 4；Pi 3 不做（`bcm2710` 拒絕；Pi 3 的 sysupgrade 路 `platform-ab.sh` 不寫 `ota-armed.tenants` → 全部擋 = 今天） | T-F1 |

## 10. 機制狀態機與閉環檢查

**儲存值**

| 值 | 在哪 | 存活 | 寫者 |
|---|---|---|---|
| `images.sha256`、`.size`、`.source` | repo → 每一版韌體的 rootfs | 隨韌體 | PR② |
| 證明 | GitHub＋Sigstore | 永久 | CI |
| Batman-P release、`ots/<set>/` | GitHub（私有） | 擁有者刪除前 | 發布腳本、擁有者 |
| `releases/<v>/ots-*`、紀錄欄位 | Batman-P | 永久 | `record()` |
| 卡上 p6 `images/` | 卡 → 節點 | 到 firstload 移走 | `card405.sh` → firstload |
| **p6 `state/ota-armed.tenants`（新）** | 節點 p6 | 跨開機（持久） | `batman-slot`；刪：autocommit 提交、reset |
| `$RUNDIR/batman-payload-<t>-drift.json` | 節點 RAM | 一次開機 | guardian（既有） |

**狀態**（節點的 OTA 機制，一個定義：「哪個槽在跑 × 是否試用 × `ota-armed.tenants` 的狀態」；沿用 `405-slot-states.svg` 基準，新增的用藍色畫在 `405-card-ots-flow.mmd` 的 S 圖）：

| 狀態 | 儲存值 | 本設計改什麼 |
|---|---|---|
| C：已提交槽在跑、沒有上膛 | `ota-armed.tenants` 沒有或是舊的 | 無 |
| C-armed：已上膛、還沒重開機 | 檔 = 這次開機 boot_id | **新：上膛時寫檔** |
| T：試用槽在跑 | 檔 = 上一次開機 boot_id | **新：依檔決定哪些 tenant 擋** |
| T→C'：提交 | 檔刪掉 | 新：刪檔 |
| T→C：退版 | 檔留著（下次上膛覆寫；boot_id 不再符合） | 無 |

**轉移**（新增或改變的，藍色）

| 從 | 條件 / 動作 | 到 |
|---|---|---|
| C | `[batman-slot arm 或 try-other]` / 寫 `ota-armed.mesh`、**寫 `ota-armed.tenants`**、arm tryboot | C-armed |
| C-armed | `[重開機]` | T |
| C-armed | `[斷電／重開機而 tryboot 沒生效]` | C（檔留著，boot_id 不符，下次不採用） |
| T | `[OS 健康 ∧ 每個「記為 OK 或沒記到」的 tenant drift OK ∧ mesh…]` / 提交、刪檔 | C' |
| T | `[逾時不健康]` / 退版 | C |
| T | `[檔不可用]` / 全部 tenant 擋（今天） | 同上兩條 |

**循環**

| 循環 | 什麼讓它停 | 上限 |
|---|---|---|
| C → C-armed → T → 退版 → C → 再上膛… | 每次上膛要有人或 App 發起（既有）；不會自動重上膛 | 人 |
| （今天的）OTS 壞的節點每次 OTA 都退版 | **本設計拿掉**：上膛時記 DRIFT → 不擋 | — |

沒有新的自動循環：`ota-armed.tenants` 只在上膛時寫、只在試用時讀一次。

**死路**：無新增。仍存在的：tar 全被隔離 → OTS 不起來（出口：重做卡或人工放回 tar；OS 更新不再被它卡住）。

**本輪狀態模型找到的**：(1) 「上膛時 tenant 在 600 秒當機窗內」會被記成 DRIFT 而不擋（§8、§16 接受）；(2) 從舊韌體升上來的第一次 OTA 沒有檔 → 全擋（§9、§17）；(3) try-other（`batman-slot:1515`）也是上膛，要一起寫；(4) 退版後檔留著，靠 boot_id 不再符合而失效，不需要刪。

## 11. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段時間做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 卡上有 tar、未認領 | firstload、dockerd | 閘門擋住（`gate.sh:92-105`） | 認領畫面 | 認領 | T-R1 |
| 有 tar、`valid`、載入中 | autocommit | 閂 → 容忍（`batman-autocommit:611`） | — | 載入完 | 既有 |
| 有 tar、載入中 | guardian | 被 firstload 停著 | OTS 還沒起 | 載入完或隔離 | 既有 |
| 載入中、p6 小 | dockerd | 暫存＋層佔到峰值 | `df` | 載入完 | T-O6、T-C6、T-R1 |
| 映像都在 p6（永久） | 95、canary、log | p6 少了 tar＋映像；保留 2 GiB | `df` | 不結束 | T-C5 |
| 某個 tar 被隔離（永久） | guardian | DRIFT | halow-status payload 行、`failed/` | 重做卡或人工放回 | 既有 |
| 同上 | payload-run | 找不到 tag，不起 OTS | guardian log | 同上 | 既有 |
| 同上 | **autocommit（之後的每次 OTA）** | 上膛時記 DRIFT → 試用不擋 OTS → OS 照常提交 | autocommit log `not gating — unhealthy when the OTA was armed`、ota-trace `TENANT-NOGATE` | 同上 | T-N2、T-N5 臂 b |
| Pi 4 < 7000 MB（永久） | payload-run | 每次拒絕起 OTS | guardian 錯誤、halow-status | 換 8 GB 板或移走 `apps/opentakserver/` | 既有 |
| 同上 | guardian | DRIFT（`payload-guardian-run.sh:163`、`:195`） | halow-status DRIFT | 同上 | T-N2 |
| 同上 | **autocommit** | 同「隔離」那列：不擋 | 同上 | 同上 | T-N2 |
| C-armed（上膛到重開機，秒級） | autocommit（已提交槽，不在跑試用邏輯） | 無 | — | 重開機 | — |
| T：試用，檔可用 | autocommit | 只讓記 OK 的 tenant 擋 | autocommit log | 提交或退版（既有 deadline） | T-N1、T-N5 |
| T：試用，檔不可用 | autocommit | 全部擋（今天） | `no usable ota-armed.tenants` | 同上 | T-N3、T-N4 |
| T：試用 | guardian、halow-status | 不變（照舊發 verdict、顯示 DRIFT） | 同今天 | — | 既有 |
| OTA 換 tag 的試用槽 | autocommit、guardian | 上膛時 OK、試用 DRIFT → 不提交 → 退版 | OTA 失敗、autocommit log | 退回舊槽 | T-A1、T-S3 |

## 12. 中斷表

| 在哪一步之後 | 中斷（INT、TERM、HUP、PIPE、SIGKILL、斷電、磁碟滿）留下什麼 | 下一次 |
|---|---|---|
| card405：讀清單 | `$TMP` 小檔；`trap cleanup EXIT`＋`trap 'exit 143' TERM`、`'exit 130' INT`、`'exit 129' HUP`；PIPE（輸出接 `| head`）也走 cleanup | 從頭 |
| card405：以使用者讀、解壓 | 部分 tar；`sudo -u` 子程序（cleanup 依 pid 收，TERM 再 INT，不用 KILL） | 從頭 |
| card405：比對、算大小 | 同上 | 從頭 |
| card405：p6 以 loop 掛著寫入（`card405.sh:42-44`、`:157-171`） | TERM/INT/HUP：EXIT trap 卸載、`losetup -d`；**SIGKILL**：loop 裝置與掛載留著，指著已刪的 `$OUT.part`，WSL 空間要等 `losetup -d`（下一次執行開頭列出指向 `$OUT.part` 的 loop 並提示，不自動拆別人的 loop） | 從頭 |
| card405：寫 `$OUT.part` | 半個 `.part`（cleanup 刪；斷電留下，名字看得出） | 從頭；`$OUT` 從不出現半個 |
| 發布：上傳中斷 | release 部分檔 | 重跑補齊；做卡比對拒絕部分組 |
| 發布：`ots/<set>/` 還沒 commit | release 有、`ots/` 沒有 | R11 第 7 步拒簽；commit 後恢復 |
| 簽章：`record()` 中斷 | 既有：紀錄與 log 不相等 → R1 拒絕下一次（`release_sign.py:785-787` 的註解）；`releases/<v>/` 可能缺新檔 | 擁有者手動對齊（既有規則）；B 組的簽章中斷保護 |
| 節點：`docker load` 中斷電 | tar 仍在 `images/`；`<data-root>/tmp/docker-import-*`（下次 dockerd 啟動改名後刪） | firstload 重試 |
| 節點：`arm_tenants_record` 寫 `.tmp` 後、`mv` 前 | `.tmp`（下次寫時覆蓋）；正式檔是舊的 → boot_id 不符 → 不採用 → 全擋 | 下一次上膛重寫 |
| 節點：`mv` 後、tryboot 上膛前斷電 | 新檔，但 tryboot 沒上膛 → 下次開機是已提交槽、不是試用 → autocommit 不讀它 | 下一次上膛覆寫 |
| 節點：autocommit 提交後、刪檔前斷電 | 檔留著；已提交 → 下一次是 C，不讀它 | 下一次上膛覆寫 |

CI 中斷：沒有完整 `images/` 就沒有 artifact、沒有證明。

## 13. 跨元件對話（階梯圖）

基準 `405-ladders.mmd`：L5 改寫本設計的段；L7 加 `P6_IMAGES`；**新 L8**（卡 → 節點第一次開機）；**新 L9**（上膛 → 試用 autocommit）。新段都畫在 `405-card-ots-flow.mmd`，凍結時併進 `405-ladders.mmd`。

| 階梯 | 每條線的限制（來源） | 畫了的情況 | 結束時各方相信 vs 實際 |
|---|---|---|---|
| L5 CI → 發布 → PR → 簽章 | runner `ubuntu-24.04-arm`（`ci.yml:429`）；artifact 保存期（⚠️）；release 單檔（⚠️）；PR 檢查建議性（`ci.yml:5`） | 下載無回應／5xx；release 已存在（相同、不同）；上傳中斷；artifact 過期；PR 檢查無回應／被 PR 改掉；**升級 OTS 變體**（改釘選 → 提醒 → dispatch → PR② → R11）；「改、建、改回」→ R11 第 2、4、5 步；**B17 對面惡意**（格式正確的惡意 tar）；SBOM → 擁有者 commit → `cve-collect`；每個跨邊界箭頭標 B17／B14 | 擁有者相信「這版韌體的映像組是 main 上某個 commit 的 `ots-images.yml` 建的，那個 commit 到 pin 之間輸入沒變，建置過程的 commit 都列給我看過」：R11 通過時成立；位元組本身無害不在檢查範圍（R-a） |
| L7 燒卡 | 每個 tar 上限 2×I、逾時；`$TMP` 空間；p6 放入後 `df` | 讀取卡住（FIFO）；別組、tag 改過、截斷、超大、檔名不合；空間不足；**B9 對面惡意**（硬連結到 root 的檔） | rel：「卡上正是這版韌體簽過的那組」＝實際，否則沒有卡 |
| L8 卡 → 節點第一次開機 | `LOAD_TIMEOUT=600`（`batman-ots-firstload:43`）、`FAILCAP=3`；`MEMTOTAL_MIN_MB 7000`（`payload-run:397-409`）；load 暫存在 data-root；drift 一分鐘內（`batman-autocommit:613-616`） | 成功；ENOSPC／錯誤／逾時 → 隔離；dockerd 活著但不服務（firstload 等 90×3 秒、`up=0`、閂留著，`batman-ots-firstload:108-123`）；載入中 dockerd 重啟；逾時只殺 CLI（`:97-99`），daemon 端還在解 → 下一個 tar 的暫存疊上來（2 GiB 餘量 > postgis、rabbitmq 的 tar）；RAM 不夠 → DRIFT；載入中斷電；**B8 對面惡意**（第一次開機前換 tar → 不擋，S-c） | 擁有者相信「OTS 會起來」：只有成功那條成立；其他由 halow-status、`failed/` 看得到；OS 更新不受影響（L9） |
| **L9 上膛 → 試用（新）** | drift.json 60 秒內（上膛時）；boot-reasons 倒數第二行（`batman-autocommit:489`）；deadline（既有） | 上膛時 OTS OK → 試用 OK → 提交；OK → 試用 DRIFT → 退版；上膛時 DRIFT → 試用不擋 → 提交；上膛時 guardian 沒跑 → NONE → 不擋；檔寫不出 → 全擋；舊韌體上膛 → 沒檔 → 全擋；試用中 guardian 重啟（verdict 一分鐘內補上，既有）；**B8／本機惡意**：能寫 p6 `state/` 的只有 root（#280），寫 DRIFT 只能讓 tenant 不擋 OS 提交，不能讓不健康的 OS 提交（OS 健康、canary 照擋） | `batman-slot` 相信「試用會照上膛時的健康判斷」；autocommit 相信它讀到的是上膛那次的紀錄（boot_id 核對）＝實際；檔不可用時兩邊都回到今天的行為 |

信任邊界：B17（外部套件庫、registry、GitHub Actions、runner 映像、Sigstore → 我們的 CI 與簽章電腦）；B9（燒卡工具）；B8（讀卡的人）；B14 上游段（main → 韌體 → R1／R11 → S）。L9 在節點的 root 信任區內（兩端都是 root 程式，檔在 root-only 的 p6 `state/`），所以沒有跨邊界；能寫它的已經是 root。

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| 新格式卡 p6 是空的；mkfs 不帶 `-m` | `scripts/lib/card405.sh:170`；`:147-148` 映像大小 `4016 + P6_MB + 2` |
| 節點自己 mkfs p6 用 `-m 0` | `95-batman-storage:332`（審查 A） |
| card405 以 root 驗 S、驗前只逐檔讀 | `card405.sh:66-69`、`:80-97`；`scripts/lib/wbox-stamp.sh:16` |
| refresh 只走 `payload-golden/*/` | `95-batman-storage:505-530` |
| p6 長大的失敗路；3b 每個槽第一次開機重試 | `95-batman-storage:276-278`、`:281`、`:349-351`、`:342-346` |
| docker data-root 在 p6 | `feed/batman-payload-host/files/etc/uci-defaults/99-batman-payload-docker:2-9` |
| `docker load` 先把整個 tar 解到 `<data-root>/tmp`、結束才刪；啟動時清掉舊 tmp（沒有 `DOCKER_TMPDIR` 時） | moby v27.3.1 `image/tarexport/load.go` `Load`；`daemon/daemon.go` `prepareTempDir`（審查 A 2026-12-19 讀原文） |
| 節點 dockerd 27.3.1、init 沒設 `DOCKER_TMPDIR` | firmware `feeds.conf.default:4` 釘 packages `953b6d47…`；WSL 建置樹 `feeds/packages`（`953b6d4`）`utils/dockerd/Makefile:4` `PKG_VERSION:=27.3.1`；`utils/dockerd/files/dockerd.init` grep `TMPDIR` 沒有結果（2026-12-19） |
| rootfs 帶 dockerd 版本 | WSL 建置樹 `build_dir/target-aarch64_cortex-a72_musl/root-bcm27xx/usr/lib/opkg/info/dockerd.control`：`Version: 27.3.1-r3`（2026-12-19）；⚠️ 簽章用的 `root.squashfs` 裡同一路徑，實作時以 `unsquashfs -l` 確認 |
| 認領時 helper 跑 firstload | `feed/batman-prov/src/cmd/batman-provhelper/applynode.go:451-458` |
| payload 只在 `valid` | `gate.sh:20`、`:42`、`:92` |
| autocommit：有閂容忍；沒閂要 drift OK | `batman-autocommit:16`、`:607-617` |
| autocommit 已有「上膛時的紀錄、只認上膛那次開機」的做法 | `ota-armed.mesh`：寫 `batman-slot:1436-1458`（`arm_mesh_record`）、呼叫 `:828`、`:1515`；讀 `batman-autocommit:488-491`；提交時刪 `:697`；reset 刪 `reset.go:189` |
| guardian 缺容器、mem gate 拒絕 → DRIFT | `payload-guardian-run.sh:150-165`、`:195`；審查 A N2 |
| 試用中 tenant 當掉退版是擁有者決定 | `payload-guardian-run.sh:13-14`（274 §12.13） |
| canary 在 p6 剩 16 MiB 時失敗 | `batman-autocommit:132` |
| `payload-run` 不 pull、記憶體門檻 | `payload-run:49-50`、`:397-409` |
| gateway 檢查 OTS 版本 | `app.py:317-327` |
| `check-payload-manifest.sh` §3 | `scripts/check-payload-manifest.sh:59-66` |
| `chk_golden` 只看 `payload-golden` | `scripts/daily-validation.sh:615-640` |
| 簽章已用 `gh attestation verify` 驗述詞；有 `file_at`、`rootfs_cat`、`is_ancestor`、`c.prev` | `release_sign.py:357-400`、`:264-278`、`:107`、`:253`、`:320-336` |
| `record()` 寫哪些檔 | `release_sign.py:764-789` |
| `cve-collect` 的讀法 | Batman-P 分支 `test/108-cve-collect`：`scripts/cve-collect.py:33`（`SPARSE`）、`:124-125`、`:188-200`（`check_sbom`）、`:203-282` |
| PR 檢查不是必過的 | `.github/workflows/ci.yml:5` |
| CI 的 dockerd 27.3.1 靜態版和節點 OpenWrt 編的載入結果相同 | ⚠️ 同版本、不同建置；T-R1 是證據；kernel 差異列殘餘 |
| syft 輸出 CycloneDX 1.6 | ⚠️ `ots_sbom.py` 遇到不是 1.6 就失敗，實作時選定版本 |
| 規則的數字（T≈I≈4.5 GiB、M≈3.2 GiB） | WSL `docker image ls`（2026-12-18）；tar 大小實作時量 |
| 32 GB 卡實際容量 ≥ 28672 MiB | ⚠️ 用手上的卡量 |
| `LOAD_TIMEOUT=600` 夠 | ⚠️ T-C6、T-R1 記秒數 |
| GitHub release 單檔、artifact 保存期 | ⚠️ 實作前確認 |
| Batman-P 能設 branch protection | ⚠️ 看擁有者方案 |

## 15. 安全

- **資產**：節點上的 OTS 容器（隊員位置與訊息）；節點能不能收 OS 安全更新；燒卡電腦的 root；擁有者的 GitHub 帳號、發布權杖、簽章紀錄。
- **行為者與結果**：
  - 上游被入侵（PyPI、Debian、Docker Hub、OTS repo）：釘選讓 CI 只建審過的輸入；不符就建置失敗。
  - CI 平台、runner 映像被入侵（R-a，B17）：可產出內容有問題、但雜湊、`source`、證明都一致的 tar。**殘餘**，和韌體本身相同；R-a 在威脅模型 §10 第 20 項接受到 v3.0、前提是 #73（rootfs 可重現）。**OTS 映像不在 #73 的範圍**：本設計把 OTS 映像的 R-a 期限寫成「和 rootfs 同一個 v3.0 檢討點，屆時另外決定」（§16），不宣稱可重現。
  - **X9**（擁有者電腦上的代理）與 **X22（GitHub 帳號或權杖被盜）**：能改 workflow、合併 PR（含改掉 PR 檢查）、dispatch、發布。**S 擋不住**（S 簽的就是 main 上的東西）。現在擋的是：
    1. R11 第 2 步：證明由 GitHub 的 OIDC 簽出，攻擊者拿不到；它說出**實際**建置的 commit 與 workflow；
    2. R11 第 3–5 步：那個 commit 在 main 上、到 pin 之間輸入沒變、lint 那一版；
    3. R1 列出「上一組 source → 這一組 source」之間所有動到輸入的 commit：「改 workflow、建、改回」的那兩個 commit **一定**出現在這段，擁有者讀得到；
    4. R11 第 8 步：IMAGE 集合變動預設拒簽。
    殘餘＝擁有者在 R1 沒看出惡意 commit，和韌體程式碼相同（F14 殘餘「release signer is trusted」）。lint 只防失誤（文字規則，看不到被呼叫腳本、`python -c`、`git clone` 之類）。改 `release_sign.py` 本身的 commit 出現在 R1 的韌體／Batman 清單。
  - **發布 token**：Batman-P `contents: write` 能改整個 records repo（`sign-records.jsonl`、`releases/`、`cve/grype.yaml` 的 ignore、`field/`）；R1 只比對最後一筆紀錄和本機 log（`release_sign.py:335`），更早的被改不會發現。所以發布腳本只上傳 release 檔、`ots/<set>/` 由擁有者自己 commit；token 檔外洩的影響照實寫進威脅模型（X22 的一種）。Batman-P 的 branch protection（R-e）是擁有者的決定（⚠️ 方案）。
  - **R-e**（三個 repo 綁管理員的 branch protection，威脅模型 §10 第 20 項，「owner to set」）：本設計不依賴它（綁定在 R11），設了之後 PR 檢查可以改成必過，擁有者決定。
  - 燒卡電腦上的一般使用者：換 tar → 雜湊不符；硬連結、FIFO → 以使用者自己的權限開；`SUDO_USER=root` → 拒絕。
  - bench：T 公開，bench 卡的清單只代表一致、不代表出處；root 在所有 channel 都把清單、`manifest.json`、gzip 當不可信輸入。
  - 讀卡的人（B8）：第一次開機前換 p6 的 tar → 擋不住（S-c，擁有者接受）。
  - **節點上的 `ota-armed.tenants`**：在 p6 `state/`（root-only，#280）；OTS 容器沒有這個 bind（`254-h23-harness.md:383` F35）。能寫它的已經是 root。寫成 DRIFT 的效果只是「這個 tenant 不擋 OS 提交」：OS 健康、docker 引擎、canary、mesh 照擋，所以不能讓壞的 OS 被提交；寫成 OK 只會讓提交更嚴（= 今天）。**fail-closed**：讀不懂就全部擋。
  - **被攻破的 tenant**：故意讓自己 DRIFT 來逃避擋提交，只影響它自己的可用性，不影響 OS。
  - 我們自己的錯：釘了壞版本（S-e）→ CI 讀者測試、CVE 報告、T-R1；上膛時 tenant 剛好在當機窗 → 這次更新對它不設防（§16 接受）。
- **攻擊面**：`P6_IMAGES`；`card405.sh` 解析的不可信內容；發布腳本讀的 artifact 與 `images.source`；PR 檢查讀的 artifact；**R11 新讀的**：rootfs 的三個清單檔與 `dockerd.control`、`gh` 回的證明 JSON（和 R2–R6 同一個解析）、records 的 `ots/<set>/images.sha256` 與 `releases/<prev>/ots.manifest`（各有大小上限、格式嚴格）；**節點新讀的** `ota-armed.tenants`（大小上限 4 KiB、格式嚴格、tenant 名稱字元集）。
- **權限**：`card405.sh` root（既有）；`release_sign.py` 一般使用者（既有）；`batman-slot`、`batman-autocommit` root（既有，沒有新增權限）；PR 檢查 `actions: read`；建置 job `contents: read`；attest job 只在 main dispatch。
- **秘密**：發布 token（上面）。不進 log、URL、repo。
- **失敗方式**：一律拒絕；沒有旁路。`--allow-ots-image-change` 是擁有者的明示選擇，記進紀錄。節點：檔不可用 → 今天的行為。
- **負向測試**：T-C1、T-C3、T-C7、T-Q1、T-S1–T-S4、T-K1、T-N3、T-N6。
- **R39**（客戶能驗證自己跑的是什麼）：對**用本設計做的卡寫上的那一組**成立（`loaded/` 的 tar 對 rootfs 的 `images.sha256`）。不成立的：現有節點上 WSL 建的那組（不在任何已簽清單）；docker 已載入的內容（S-c）；換組之後若有人以別的方式放進映像。tag 帶 set 編號之後，「同 tag 不同位元組」不再發生。
- **信任清單（威脅模型 §10）更新**：GitHub Actions 平台與 runner 映像決定映像內容（R-a）；**Sigstore／GitHub 證明在簽章時用**（和 R2–R6 相同的信任）；dockerd 靜態版（Docker 官方下載，sha256 釘住）。
- **postgis、rabbitmq 的證明範圍**：只證明「我們的 workflow 拉了 digest X」；`imresamu/postgis` 是個人帳號維護。

### DFD 與信任邊界

| 元素 | 邊界 | 流程 | 本設計 |
|---|---|---|---|
| 上游 → CI | **B17（新）** | F-card（新） | 釘選、lint、27.3.1 |
| CI → PR 檢查 → main | B17 | F-card | 提醒，不是綁定 |
| CI 證明 → 簽章電腦 | B17 | F-card | R11 第 2 步 |
| main → 韌體 → R1／R11 → S | B14 上游段（L5） | F14 | R11-OTS 一次核對；擁有者讀 R1 |
| CI → Batman-P release | B17 | F-card | 只補不刪 |
| 擁有者 → Batman-P `ots/` | 擁有者自己 | F-card | — |
| 燒卡電腦 → 卡 | B9 | F-card | 比對已簽清單 |
| 卡 → 節點 p6 | B8 | — | 不變（S-c） |
| `batman-slot` → p6 `state/` → autocommit | 節點 root 區內 | F-ota（既有） | 新檔，fail-closed |

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| CI 建置（B17） | 冒充上游 → digest、雜湊擋 | 上游換內容 → 建置失敗；惡意 workflow → R11＋R1 | run 紀錄、證明 | 公開 CI 不跑 grype | 上游不可用 → 舊組照用 | `contents: read`；不讀 cache |
| PR 檢查 | 假 run → 要 main dispatch、headSha | 改掉檢查 → 只是提醒，R11 擋 | — | — | 5xx → 紅 | `actions: read` |
| R11-OTS | 假清單 → 證明不過 | 改了又改回 → 證明的 commit ＋ R1 段落 | 紀錄寫進 `releases/` | Batman-P 私有 | GitHub 不可用 → 拒簽 | 一般使用者 |
| 發布（B17） | 假 release → 不是信任根 | 只補不刪 | release 說明記 run、證明 | Batman-P 私有 | — | fine-grained token；不寫 repo 內容 |
| `card405.sh`（B9） | 別組 → 雜湊不在清單 | 驗後換檔 → root 副本 | 印出比對了哪份 | — | 上限、逾時、量空間 | uid ≠ 0；使用者身分解壓與列目錄 |
| p6（B8） | 換 tar → 不擋（S-c） | 同左 | — | 映像公開 | 壞 tar → 隔離；**不再擋 OS 更新** | 容器非 root |
| `ota-armed.tenants` | 舊檔冒充 → boot_id 核對 | 只有 root 寫得到 | autocommit log、ota-trace | — | 讀不懂 → 全擋（今天） | — |

## 16. 殘餘與不在本設計

| 編號 | 內容 | 去向 |
|---|---|---|
| S-b | 簽章電腦上既有解析的隔離 | #405 B 組 |
| — | 簽章中斷的保護 | #405 B 組 |
| S-c | 第一次開機前 p6 的 tar 被換 | **擁有者接受**（12-19）；之後要擋，firstload 讀 rootfs 的清單 |
| S-e | 我們釘了有問題的版本 | CI 讀者測試＋CVE 報告＋T-R1 |
| S-f | 用較舊、驗得過的一組做卡 | 本設計解決：清單隨韌體版本 |
| R-a | CI 說謊 | 殘餘；OTS 映像的期限和 rootfs 同一個 v3.0 檢討點，屆時另外決定（#73 不含 OTS） |
| R-e | branch protection | 擁有者決定；本設計不依賴 |
| — | 上膛時 tenant 剛好在 600 秒當機窗、或 guardian 沒跑 → 這次 OTA 對它不設防 | 接受；log 與 ota-trace 寫出；擁有者可等它恢復再上膛 |
| — | 從舊韌體升上 v4 的第一次 OTA 仍照舊全擋（舊 `batman-slot` 不寫檔） | 接受；現場已有、OTS 壞掉的節點那一次要人工（`batman-autocommit release` 搭 hold，或先修 OTS） |
| — | 現有節點的 WSL 映像不在任何已簽清單、不在 SBOM | `field/ots-wsl-<sha12>/`（若擁有者有那組），否則殘餘 |
| — | postgis 個人帳號；兩個上游映像的證明只到 digest | 殘餘，寫進威脅模型 |
| — | OTA 把新映像送到現場 | 另案；在那之前 R11 預設拒簽換集合的版本 |
| — | p6 改 LUKS 時的預載 | #111 |
| — | 恢復原廠（#255 ⑦）會不會清 `apps/` | ⑦ |
| — | Pi 3 | 不做 |

## 17. 要擁有者決定或知道的

1. （已定）信任根 ①、tar 放 Batman-P release；預載卡最小 32 GB；SBOM 與報告放 Batman-P；OTA 只擋「這次更新弄壞的」tenant；R11 簽章時驗證明、是唯一核對點。
2. **（預設，可推翻）OTS 的 tag 帶 set 編號**：同一個 tag 永遠只對一組位元組，R39 才說得通；代價是**每換一組映像就是換 IMAGE 集合**，在映像送達機制做好之前，換組的韌體要 `--allow-ots-image-change` 才簽得出，而且已在現場、OTS 健康的節點 OTA 到它會退版（這次更新弄壞了 OTS，規則照擋）——等於換組要重做卡。另一個選擇是 tag 不變（現場節點 OTA 後照跑舊位元組，R39 對它們不成立）。
3. **新的 OTA 行為**：OTS 起不來的節點（RAM 不到 8 GB、tar 被隔離）**不再**卡住 OS 更新；代價是 OTS 本來就壞的話，OS 更新不會等它。上膛時 OTS 剛好在當機重啟的 10 分鐘內，那一次更新也不會等它。從舊韌體升上來的**第一次** OTA 仍照今天的規則。
4. `P6_IMAGES` 只給 8 GB 的 Pi 4、32 GB 以上的卡、卡速等級 ⚠️（T-R1 量完再定）。燒一張預載卡要寫約 19 GiB。
5. **（預設，可推翻）S-c 接受**。
6. **發布 token** 要擁有者在 GitHub 建（Batman-P `contents: write`、Batman `actions: read`）；它能改整個 Batman-P，所以發布腳本不用它寫 repo 內容，`ots/<set>/` 由你自己 commit。Batman-P 要不要設 branch protection（R-e）是你的決定。
7. **簽章多一個前提**：簽一版帶 OTS 的韌體之前，`ots/<set>/` 要已經 commit 到 Batman-P，而且簽章時要連得上 GitHub（和今天驗韌體證明一樣）。

## 18. 追溯表（實作前先有測試，雛形）

| 列 | 設計出處 | 測試 | 負對照（今天） |
|---|---|---|---|
| T-O1 | §4.1 釘選 | 拿掉 digest、一行沒雜湊、`--no-require-hashes`、OTS commit ≠ `tag^{}`、`engine.lock` 雜湊錯 → 建置失敗 | 今天的 Dockerfile 建得過 |
| T-O2 | §4.1 讀者 | 第二個 27.3.1 dockerd `load` + `inspect`；Server = 27.3.1、containerd = tgz 那版；`RepoTags` = `IMAGE` 集合；busybox 下跑 firstload 載入段 | 用 Docker 29 containerd 映像庫存的 tar 給 27.3.1 載（照實記） |
| T-O3 | §4.1 證明 | PR 上沒有證明；main dispatch 有；`ots_sbom.py`：specVersion ≠ 1.6 → 失敗；輸出有 `batman:tar-sha256` | 在 PR 上加 `id-token` → lint 失敗 |
| T-O4 | §4.1 規則 | lint 各規則各自失敗；`run:` 呼叫 `scripts/ci/` 以外的腳本 → 失敗；`lint_release` 對 `release-build.yml` 結果不變；**firmware CI 的 `--lint-workflows` 入口輸出不變** | `ci.yml:22`（`@master`）、`ci.yml:447-449`（curl）→ 失敗 |
| T-O5 | §6 OTS 版本 | 映像裡版本 = `GATEWAY_OTS_VERSION` | 淺 clone → 失敗 |
| T-O6 | §4.3 第 5 步 | CI 在 P6_MIN 大小的 loop ext4（`-m 0`）裡載入：成功，記 `df` 峰值 | 只算 tar＋I＋2 GiB 的大小 → 預期 ENOSPC（不失敗就照實記） |
| T-P1 | §4.2 | 假 `gh`：證明不過、`headSha` 不符、`images.source` 格式錯、5xx → 停；大檔切段；release 已存在：tar 相同而 gzip 版本不同 → 補缺、不拒絕；tar 不同 → 拒絕、沒有刪除呼叫；腳本沒有任何寫 Batman-P repo 內容的呼叫 | — |
| T-Q1 | §4.2a | 改釘選不換 `images.*` → **提醒、不是紅**；`images.sha256` 改一個字 → 紅；run 是 PR 的 → 紅；`headSha` 不符 → 紅；`images.source` 格式錯 → 紅；5xx → 紅；檔名不合 → 紅；全對 → 綠 | 今天沒有這個檢查 |
| T-B1 | §4.5a | `cve-collect.py`：紀錄有 `ots_set` 而缺 `ots/<set>/` → 紅；`images.sha256` 不符 → 紅；某行沒有 SBOM → 紅；`batman:tar-sha256` 不符 → 紅；`check_sbom` 不過 → 紅；`retired.txt` 列了仍被引用的 → 紅；`SPARSE` 與 workflow 不一致 → self-check 紅；全對 → 綠 | 今天的 `cve-collect.py` 不讀 `ots/`（紀錄有 OTS 組 → 綠） |
| T-S1 | §4.5 第 5 步 | `commit` 那版 `ots-images.yml` 違規、pin 那版乾淨 → 拒簽 | 只 lint pin 那版 → 簽得過 |
| T-S2 | §4.5 R1 | 兩段 `OTS_INPUTS` 清單都印出；「改、建、改回」的兩個 commit 出現在第一段 | 今天混在清單裡或不在範圍內 |
| T-S3 | §4.5 第 8 步 | IMAGE 集合和上一版不同 → 拒簽；加旗標 → 通過、紀錄有 `allow_ots_image_change: true`；上一版有 `releases/<prev>/ots.manifest` 時從它讀、沒有時從 `c.prev["feed"]` 讀；第一次發版 → 不比 | 今天的 R11 簽得過 |
| T-S4 | §4.5 第 1–7 步 | 假 `gh`＋假 rootfs＋假 records：證明不存在、`sourceRepositoryDigest` ≠ `commit`、`buildConfigURI` 不是 `ots-images.yml`、run／attempt 不符 → 拒簽；`commit` 不在 main、不是 pin 的祖先 → 拒簽；`source` 之後改過 lock → 拒簽；pin 的 `ots-inputs.txt` 比 source 的少 → 拒簽；`dockerd.control` 版本 ≠ `engine`、檔不存在 → 拒簽；`ots/<set>/` 缺或不同 → 拒簽；`images.source` 格式錯 → 拒簽；gh 5xx → 拒簽；全對 → 通過並寫出 `releases/<v>/ots-*` | 今天的 `release_sign.py`：每一列都簽得過 |
| T-A1 | §8 OTA 換 tag | 鏈：guardian 測試座（`scripts/test-payload-guardian.sh`，假 docker 沒有那個 image）→ 真 drift.json → `tests/prov-p1/autocommit-dry.sh`（上膛紀錄記 OK）→ 不健康 | 把 tag 改回已載入的 → 健康 |
| T-N1 | §4.7 寫 | `batman-slot` 測試座：drift OK、DRIFT、過期、沒有、是連結 → 寫出 OK／DRIFT／NONE／NONE／NONE；p6 沒掛 → rc 1、上膛照做；檔 0600、tmp＋mv | 今天不寫 |
| T-N2 | §4.7 讀 | 鏈：guardian 測試座 `PAYLOAD_MEMINFO` < 7000 → DRIFT；上膛紀錄記 DRIFT → autocommit dry：**健康**、印 `not gating`；同一個 DRIFT、紀錄記 OK → 不健康 | 今天的 autocommit：記 DRIFT 也不健康（negative control） |
| T-N3 | §4.7 fail-closed | 紀錄 boot_id 不符、slot 不符、`v2`、多一欄、tenant 名稱含 `/`、超過 4 KiB、是連結 → 全部擋、印 `no usable` | — |
| T-N4 | §9 升降版 | 沒有紀錄（舊韌體上膛）→ 全部擋；舊 autocommit 讀到有紀錄的 p6 → 不受影響 | — |
| T-N5 | 真機 45d7 | 真 OTA（hold）兩臂：(a) OTS 健康上膛 → 試用中停掉 OTS 容器 → 退版；(b) 用 `PAYLOAD_MEMINFO` 故障鈕讓 OTS DRIFT 後上膛 → 試用提交、log 有 `not gating`、ota-trace 有 `TENANT-NOGATE` | 今天的韌體跑 (b) → 退版 |
| T-N6 | §4.7 提交、reset | 提交後檔不在；`reset.go` 測試清單含 `ota-armed.tenants` | 今天的 reset 清單沒有它 |
| T-L1 | §4.4a | `check-payload-manifest.sh`：Makefile 裝 `images.sha256` 而檔案不在 → 紅；refresh 白箱：p6 沒有 `images.*` | 裝進 `payload-golden/` 的變體 → p6 多檔（FAIL） |
| T-C1 | §4.3 | `card-405.sh`：全對；換一個、少一個、多一個、tag 不符、截斷 `.gz`、分段順序（數字排序）、`other`、`REPAIR_P1`、`P6_PAYLOAD`、清單缺、檔名不合、`images.size` 非整數、缺 python3；失敗時沒有 `$OUT`；輸出行 | 今天不收 `P6_IMAGES` |
| T-C2 | §4.3 第 6 步 | 掛上做好的卡：`images/` 內容、模式、擁有者；`manifest.sha256` = 已簽清單；`ots.manifest` = golden；p6 是 `-m 0` | 今天 p6 空 |
| T-C3 | §4.3 第 3 步 | 真的非 root 帳號：root 檔的硬連結 → 失敗；FIFO → 逾時；`SUDO_USER=root`、沒有 `SUDO_USER` → 拒絕；gzip 炸彈 → 上限；檔名含空白與 `-` 開頭 → 照位置參數處理 | root 直接 `cp` 的變體 → 硬連結內容進副本（FAIL） |
| T-C4 | §12 | TERM、INT、HUP、`| head -1` → `$TMP`、子程序、loop 都收掉、沒有 `$OUT`；SIGKILL → 照實記留下的 loop，下一次執行列出提示；`$TMP` 空間不足 → 拒絕 | 今天沒有 TERM trap |
| T-C5 | §4.3 第 5 步 | `P6_MB` 小於 P6_MIN → 拒絕；沒給 → 等於 P6_MIN；放入後 `df` 不足（用小一點的 `P6_MB` 測試鈕）→ 拒絕；映像 > 28672 MiB → 拒絕 | 只算 tar 的規則 → FAIL |
| T-C6 | §4.3 第 5 步、§14 | WSL：27.3.1 靜態 dockerd，data-root 在 P6_MIN 大小的 ext4 → 載入成功；記每個 tar 秒數 | 小一號 → 失敗 |
| T-C7 | §15 bench | T 簽的 bench payload，清單畸形、`manifest.json` 超大 → 拒絕，root 沒寫出任何東西 | — |
| T-F1 | §4.4 | 假 `build-ab-image.sh` 記環境變數；缺 `EEPROM` → 拒絕；`bcm2710`＋`P6_IMAGES` → 拒絕；真的以 `sudo` 跑一次 | 今天 Pi 4 傳 `ROOTFS` |
| T-F2 | §4.4 | 新格式不變式對做好的映像 | 今天跑舊的 |
| T-K1 | §15 | 發布 token：dispatch、推 Batman → 403；**推 Batman-P main → 照實記**（沒有 branch protection 時會成功，寫進威脅模型） | 擁有者完整權限的 `gh` → 可以 |
| T-R1 | 真機 | 45d7（8 GB，32 GB 卡）：出貨韌體做卡、認領後三個映像載入、OTS 有回應、gateway 不 `exit 2`、記每個 tar 秒數與 `df` 峰值；載入中斷電一次（看重試與 `<data-root>/tmp`）；第二次開機不再載入 | 今天的新格式卡沒有 OTS |

## 19. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 `405-slot-states.svg` | **改**：OTA 機制加 `ota-armed.tenants` 的寫（上膛）、讀（試用）、刪（提交、reset）；試用→提交的條件改成「記為 OK 或沒記到的 tenant 要 drift OK」 |
| 階梯圖 `405-ladders.mmd` | L5 改寫（R11-OTS、PR 檢查提醒、升級 OTS 變體、SBOM 段）；L7 加新段；**新 L8**、**新 L9** |
| 威脅模型 `255-threat-model.md` | 新邊界 B17；新流程 F-card；新行為者 X22；信任清單 §10 加 Actions／runner、Sigstore（簽章時）、dockerd 靜態版；殘餘 S-c、R-a（OTS 期限）、postgis、發布 token 範圍；R39 範圍；F-ota 加 `ota-armed.tenants` |
| 安全架構 | **改一句**：OS 提交條件不含「上膛時就不健康的 tenant」 |
| `274-payload-converge.md` §12.13 | 不改正文；在其「試用中當掉退版」旁註明「只對上膛時健康的 tenant」（#405 A 組 v4 §4.7） |
| `108-sbom-design-v9.md` | 不改正文；#108 ⑤ 的 `cve-collect.py` 加 `ots/` 讀者（§4.5a），在 #108 清單加一行 |
| `405-card-ots-prior-art.md` | 已加第三輪重做段 |
