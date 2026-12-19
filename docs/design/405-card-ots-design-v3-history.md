# #405 A 組：新格式卡預載 OTS、OTS 映像的 CI 建置與釘選、`build-board --card-only` 走新格式 — 設計 v3

狀態：**草稿 v3（2026-12-19）**，送第三輪審查（同一機制的第三輪，停止規則前最後一輪）。歷史：v1 `405-card-ots-design-v1-history.md`、v2 `405-card-ots-design-v2-history.md`；審查 `405-card-ots-reviews/review-v1-A.md`、`-v1-B.md`、`-v2-A.md`（REJECT：F1–F3 MAJOR）、`-v2-B.md`（REJECT：M1–M5 MAJOR）。流程圖與階梯圖：`405-card-ots-flow.mmd`。上層：#405 清單三項；來源：#108 `108-sbom-design-v9.md` 的「選 A」。

**擁有者的決定**
- 2026-12-18：信任根用**已簽的韌體**（三個映像 tar 的 SHA-256 經 PR 進韌體、隨 `root.squashfs` 由 S 簽；燒卡工具 root、離線比對）；tar 長期放 **Batman-P 的 release**；GitHub 證明只當稽核。
- 2026-12-19：**預載 OTS 的卡最小 32 GB**（擁有者：小於 32 GB 的 SD 現在也買不太到）；**OTS 的 SBOM 與漏洞報告放 Batman-P**，和 tar 一起。

**一句話**：OTS 的三個映像由 Batman 的 CI 用全部釘死的輸入、以節點同版的 dockerd 27.3.1 建出並試載；雜湊與來源紀錄經 PR（有機器檢查）進韌體的 `payload-images/`（不在 golden 裡）、隨韌體由 S 簽；燒卡工具驗過 S 後比對 `P6_IMAGES` 的 tar，照「節點載入時的峰值」算 p6 大小，再放進 p6。**節點程式一行都不改，節點上的檔案也不多一個。**

---

## 0. 第二輪之後的變更（逐條）

| 發現 | 處理 | 在哪 |
|---|---|---|
| A-F1 p6 規則少算 `docker load` 的暫存；16 GB 卡放不下 | 證實（moby v27.3.1 `image/tarexport/load.go` `Load`：`os.MkdirTemp` 在 `<data-root>/tmp`、整個 tar 先 `untar`、層一個個登記時暫存還在、結束才 `RemoveAll`）。規則改為 `ceil((T+I+M)/0.95×1.02)+2048 MiB`；擁有者定 32 GB；映像上限 28672 MiB（拒絕） | §4.3 第 5 步、§9、§14、§17 |
| A-F2 OTA 換 OTS tag 會退版（v2 寫反） | 照 `batman-autocommit:607-617` 改寫；R11 加「IMAGE 集合和上一版不同 → 拒簽，除非 `--allow-ots-image-change`」（照既有 `--allow-eeprom-drop` 的做法） | §4.5、§8、§9、§11、§17 |
| A-F3、B-M5 golden 多兩個檔被 refresh 搬上 p6 | 清單裝到 `usr/share/batman/payload-images/opentakserver/`，**不在** golden；refresh、prune、`chk_golden` 都不是讀者；Makefile 新三行由 `check-payload-manifest.sh` §3 檢查來源存在 | §4.4a、§6 |
| A-F4 p6 兩個寫入者依時序交接 | §5 寫明交接點 | §5 |
| A-F5 `SUDO_USER` 可能是 root；root 不解析 gzip | 要求 uid ≠ 0；`cat | gunzip` 都在使用者身分下跑，root 只收位元組流 | §4.3 第 3 步 |
| A-F6 `LOAD_TIMEOUT=600` 沒有餘量的實測 | §14 假設；T-R1 記每個 tar 的載入秒數；T-C6 在 WSL 用 27.3.1 量；§17 寫卡速等級 | §14、§18 |
| A-F7 L8 沒畫 | 畫了（含 ENOSPC、逾時、斷電、隔離、OTA 換 tag） | §13、flow.mmd |
| A-F8、B-m1 bench 的 T 公開 | 每個 channel 都把讀到的內容當不可信輸入；bench 的輸出字句不同；§15 改說法 | §4.3、§15 |
| A 的更正（v2 §9「exit 1」） | `exit 1` 那次開機 p6 沒掛載、閘門擋住；真正的小 p6 是 fail-open 的三條路（`95-batman-storage:281`、`:349-351`），而且是**永久**的 | §9 |
| B-M1 PR 這一步沒有機器檢查；映像和韌體的先後沒綁 | `images.source`（run、commit、runner、dockerd 版本）；PR 檢查（每個 PR：釘選自 source commit 起沒變；動到 `images.*` 的 PR：artifact 雜湊相等、run 是 main 上的 dispatch）；`ots-images.yml` 不在 push 觸發；R11 在簽章時對 pin 的 Batman 跑 lint；R1 把 `deploy/ots/images.*` 的變動單獨列出 | §4.1、§4.2a、§4.5 |
| B-M2 GitHub 帳號被盜是過度宣稱；權杖寫在檔裡 | 照實寫：擋的是 PR 檢查＋R1 人工核對＋R11，殘餘和韌體本身相同；行為者對到既有 X9 並新編 X22（權杖被盜）；發布用 fine-grained token，照實寫存在哪 | §4.2、§15 |
| B-M3 SBOM 在 #108 沒有讀者；grype 報告在公開 repo | SBOM 隨發布腳本 commit 到 Batman-P `ots/<set>/`（擁有者 12-19 決定）；`cve-collect.py`（#108 ⑤，Batman-P 分支 `test/108-cve-collect`）加 `ots/` 讀者；公開 CI 不跑 grype | §4.2、§6 |
| B-M4 CI 的 docker 不是節點的讀者；重跑 T-R1 的規則沒人執行 | CI 起一個 sha256 釘住的 dockerd 27.3.1 靜態版，**建、存、載都用它**；runner 自己的 docker 不碰這組 tar；`images.source` 記版本，PR 檢查要等於 27.3.1 | §4.1 |
| B-m2 `lint_workflows` 檢查不到宣稱的釘選 | 拆成通用規則＋發版專用規則；本 workflow 加：不准任何 cache（含 `cache-from`、`type=gha`、`setup-*` 預設 cache）、`permissions`、`runs-on`、`run:` 裡的映像帶 `@sha256`、沒有 `pull_request_target`／`workflow_run`、attest job 的 `if:`；下載只准 `scripts/ci/fetch-pinned.sh URL SHA256` | §4.1 |
| B-m3 L5 的情況沒畫；合併順序 | 畫了；§4.6 合併順序與各 PR 驗什麼 | §4.6、flow.mmd |
| B-m4 信任清單、簽章中斷保護、S-c、postgis／rabbitmq 的證明範圍 | 寫進 §15、§16；S-c 改「待擁有者決定」 | §15、§16、§17 |
| B-m5 發布腳本先刪再建 | 不刪：同內容補齊、不同就拒絕 | §4.2 |
| B-m6 prior-art 的推論過時；LUKS；卡的大小 | prior-art 加「v1 時的推論」標註與結構 ① 的改寫；§8 LUKS 列交給 #111；卡的大小見 A-F1 | §3、§8 |
| B-m7 R39 範圍 | 「對寫上卡的那一組成立」 | §15 |

### 0a. 實作細節（進實作 PR 的清單，各附測試）

第一輪留下的六條照舊（`REPAIR_P1`／`P6_PAYLOAD` 拒絕、`$OUT.part`、行號、peeled tag、降版輸出行、WSL 空間）。第二輪新增（A-F9）：
- 清單檔名契約 `[a-z0-9][a-z0-9._-]*\.tar`（不含 `/`、不以 `.` 開頭）；firstload 只載 `*.tar`（`batman-ots-firstload:57`）。測試：T-C1 一列。
- 輸出的映像數照實印，不寫死 3。測試：T-C1 輸出比對。
- `SOC=bcm2710` 加 `P6_IMAGES` → 拒絕（build-board）。測試：T-F1 一列。
- 主機版 `batman-relverify` 建置時清掉 `GOOS`／`GOARCH`。測試：T-F1「真的以 sudo 跑」。
- `python3`（解析 `manifest.json`）加進 `card405.sh:36` 的工具檢查。測試：T-C1 缺 python3 的列。
- `$TMP` 在磁碟上、開頭檢查可用空間 ≥ T＋I（WSL）。測試：T-C4 的 ENOSPC 列。

---

## 1. 問題（現況，2026-12-18／19 讀程式碼）

1. **新格式卡不預載 OTS（#159 的回歸）**：舊格式 `P6_PAYLOAD`（`scripts/build-ab-image.sh:225-235`）；新格式 `scripts/lib/card405.sh:170` 只 `mkfs.ext4` 一個空 p6。
2. **OTS 映像沒有釘死、由人在 WSL 建**：`deploy/ots/Dockerfile:15`、`:19`、`:29`；`deploy/ots/profile.yaml:89`、`:112`、`:117` 只用 tag。
3. **燒卡時沒驗映像**：節點 firstload 只比對同一張卡上的 `manifest.sha256`（`batman-ots-firstload:131-143`）。
4. **`build-board --card-only` 在 Pi 4 做不出卡**：firmware `scripts/build-board.sh:256-263` 只傳舊變數；`build-ab-image.sh:130-134` 拒絕 #405 映像。

## 2. 影響

現場新做的 Pi 4 卡沒有 TAK 伺服器；OTS 映像內容取決於建的那天；沒有 SBOM 可對 CVE（#73 第 4 關）；卡裡的容器映像沒有機器檢查說「這就是這版韌體要的那一組」。

## 3. 先前技術（Prior art）

調查原文：`405-card-ots-prior-art.md`（每條附網址、✅／⚠️；v3 在「Implications」段加註：那段是 v1 時「PC 端驗證明」的推論，結構 ① 之後改由已簽的韌體帶清單，證明只稽核）。證明與 SBOM 沿用 #108 的 `108-prior-art.md` §E、§F。**兩份調查都沒有遇到專利文件**（no patent documents met）；本設計用的都是公開標準與開源工具。

| 主題 | 既有做法 | 本設計採用 | 不同處與理由 |
|---|---|---|---|
| 做卡時預載容器 | balena `preload`：在 PC 上起 dockerd、把映像**載進**資料分割區的映像庫、放大分割區；Foundries `/var/sota/…`；Mender、Yocto `container-import`：帶 tar、裝置上載入 | 資料分割區（p6）放 `docker save` 的 tar；節點第一次開機 `docker load`（既有 firstload） | 帶 tar 的代價：節點上 tar＋映像＋載入暫存同時存在（§4.3 第 5 步算進去，最小卡 32 GB）。不採 balena 的理由：燒卡電腦是 WSL，要在 PC 上起和節點同版的 dockerd 並寫進 p6 的 overlay2；而節點的載入、隔離、閘門流程（#159、#216）已審過、真機跑過，改成卡上放映像庫等於重做節點端 |
| 預載清單寫在哪 | Torizon `*.lock.yml`＋TUF；Foundries `APP_SHORTLIST`＋TUF；**Ubuntu Core：`snap-revision` 雜湊在簽過的 assertion 裡** | 雜湊寫進系統自己已簽的發版內容（`payload-images/`，隨 `root.squashfs` 由 S 簽） | 沿用韌體已有的離線簽章鏈；節點端驗這份清單本版不做（S-c） |
| CI 建出的雜湊經 PR 進清單 | lockfile bot 更新雜湊、由 CI 核對 PR 裡的雜湊與建置紀錄一致（B-m 先前技術備註） | PR 檢查（§4.2a） | — |
| Python 依賴釘選 | pip 雜湊模式不收 VCS 網址；建置期依賴（pypa/pip#12942）先裝好、`--no-build-isolation` | 兩段 | 禁止 `--no-require-hashes` |
| apt 釘選 | deb822 `Snapshot:`／repro-sources-list.sh | 釘一個快照時間點 | — |
| 基底與可重現 | digest；`SOURCE_DATE_EPOCH` | 照做 | **不宣稱可重現** |
| 工作流程釘選 | #108 `lint_workflows`（`scripts/lib/release_sign.py:623-664`） | 拆通用規則，加本 workflow 規則 | §4.1 |
| 建置工具與讀者同版 | — | CI 起 sha256 釘住的 dockerd 27.3.1 靜態版建、存、載 | 節點 dockerd 是 27.3.1（firmware `feeds/packages/utils/dockerd/Makefile` `PKG_VERSION:=27.3.1`） |
| 證明（稽核用） | GitHub artifact attestation（SLSA L2） | 發布時驗一次、記錄 | 不是做卡關卡（擁有者決定） |

採用的結構：**balena／Foundries 的「做卡時放進資料分割區」＋ Mender 的「帶 tar、裝置上載入」＋ Torizon／Foundries／Ubuntu Core 的「預載清單在系統已簽的發版內容裡」**。

## 4. 設計

### 4.0 流程總覽

```
(1) PR① ots-images.yml、釘選、Makefile 三行、PR 檢查 → 合併
(2) 擁有者在 main dispatch ots-images.yml → artifact（三個 tar、manifest.sha256、size、source、SBOM）
(3) 發布腳本：下載、驗證明（稽核）、gzip（必要時切段）、上傳 Batman-P release；SBOM commit 到 Batman-P ots/<set>/；印出三個檔
(4) PR②：deploy/ots/images.sha256、images.size、images.source → PR 檢查（§4.2a）→ 合併
(5) firmware 改 pin → 韌體建置（payload-images/ 帶三個檔）→ release_sign.py：R1 單獨列出 images.* 變動、R11 lint、IMAGE 集合比對 → S 簽
(6) 做卡：P6_IMAGES = 從 Batman-P release 下載的那一組；card405 驗 S、比對、算大小、放進 p6
(7) 節點：既有 firstload（認領、valid 之後載入）
```

### 4.1 OTS 映像在 CI 建（`.github/workflows/ots-images.yml`，Batman）

**釘選**（都在 `deploy/ots/`、經 PR 改）
- `profile.yaml` 每個映像加 `digest:`（postgis、rabbitmq）；CI 檢查拉下來的映像 config 的版本等於 `ref` 的 tag。
- `Dockerfile`：`FROM python:3.13@sha256:…`；apt 一個快照時間點；OTS 兩段（`build-requirements.lock` 帶雜湊 → `pip wheel --no-deps --no-build-isolation`（完整 clone、帶 tag）→ `requirements.lock` 每行帶雜湊、`--require-hashes`）；J-11：lock 記的 OTS commit 等於 `v<版本>^{}`。
- `deploy/ots/engine.lock`：dockerd 27.3.1 arm64 靜態版的網址與 SHA-256（`download.docker.com/linux/static/stable/aarch64/docker-27.3.1.tgz`，含 dockerd、containerd、runc、docker CLI）。⚠️ 網址與檔案內容實作時確認。

**觸發與權限**
- 觸發：`pull_request`（只建、只測，不產生 set）與 `workflow_dispatch`（只在 `refs/heads/main` 產生 set）；**沒有 `push`**（v2 的 push 讓 main 上同時有兩組 artifact，B-M1）；**沒有 `inputs`**。
- 建置 job `contents: read`；attest job 只在 `github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch'`，`id-token: write`、`attestations: write`。
- `runs-on: ubuntu-24.04-arm`（`.github/workflows/ci.yml:429` 已用）。

**工作流程規則**（`release_sign.py` 的 `lint_workflows` 拆成 `lint_generic`（`uses:` 釘 40 hex、沒有 `continue-on-error`、FETCH 規則）＋ `lint_release`（`RELEASE_WF` 專用的現有規則，行為不變）＋ 新的 `lint_ots_images`）。`lint_ots_images` 另外要求：
- 沒有任何 cache：`actions/cache`（**不收** `CACHE_GUARD` 例外）、`cache-from`、`cache-to`、`type=gha`、`setup-*` action 的 cache 輸入；
- `permissions:` 照上一段；`runs-on` 等於 `ubuntu-24.04-arm`；
- `run:` 裡出現的映像引用都帶 `@sha256:`；
- 觸發沒有 `push`、`pull_request_target`、`workflow_run`、`inputs`；
- attest job 的 `if:` 正好是上面那一句；
- 下載只准 `scripts/ci/fetch-pinned.sh <URL> <64 hex>`（腳本內用 `curl`，下載後比對 SHA-256，不符即失敗；lint 把這支腳本當唯一允許的 FETCH 例外，並檢查每個呼叫都有 64 hex）。

同一個 lint 在三處跑：`ots-images.yml` 自己（PR 與 main）、`ci.yml` 的 lint job、**簽章時的 R11**（§4.5；能改 workflow 的人可以在同一 commit 拿掉前兩處，R11 是離線、在擁有者手上的那一處）。

**建置 job**
1. `fetch-pinned.sh` 取 dockerd 27.3.1 靜態版；起一個 dockerd：`--data-root` 與 `--exec-root` 在 `$RUNNER_TEMP`、自己的 socket、`--storage-driver overlay2`、**不用 containerd 映像庫**（27.3.1 預設就是傳統映像庫）。之後所有 `docker` 指令都 `-H unix://<這個 socket>`，runner 自己的 docker 不碰這組 tar（B-M4）。
2. postgis、rabbitmq：照 digest 拉、`docker tag` 回 `ref`、`docker save`。
3. OTS：用這個 dockerd 內建的 BuildKit 照釘選建、`docker save`。
4. `images/`：三個 tar；`manifest.sha256`（`sha256sum *.tar`）；`size`（三個映像 `docker image inspect -f '{{.Size}}'` 的總和，位元組）；`source`（`run=<id> attempt=<n> commit=<40 hex> runner=<ImageOS/ImageVersion> engine=27.3.1 engine_sha256=<…>`）。
5. SBOM（syft，`fetch-pinned.sh` 取、版本＋SHA-256）：三份 CycloneDX JSON，各自記錄對應 tar 的 SHA-256（照 #108 的綁法）。**公開 CI 不跑 grype**（B-M3、#108 O4）。
6. 讀者測試：
   - 起**第二個**全新的 dockerd 27.3.1（空的 data-root），`docker load` 每個 tar（這就是節點那個讀者的版本）；對 `ots.manifest` 每個 `IMAGE` 跑 `inspect`；
   - 每個 tar 的 `RepoTags`（`manifest.json`）聯集正好等於 `IMAGE` 集合；
   - OTS 版本字串 = `GATEWAY_OTS_VERSION`（讀者：gateway `check_ots_version`，`deploy/ots/gateway/batman_eud_gateway/app.py:317-327`）；
   - firstload 的載入段：照 `tests/prov-p2/firstload-gate-255.sh:18-19` 的做法抽出、在 `busybox sh` 下跑，`docker` 指向第二個 dockerd；
   - 峰值量測：在一個大小照 §4.3 第 5 步規則算出的 loop ext4（5% 保留塊、和 `card405.sh:170` 同參數）裡當 data-root 載入一次，記錄 `df` 峰值；載入失敗 → FAIL（T-O6）。
7. artifact `ots-images-<run>`：`images/`（repo 預設保存天數）；SBOM 另一個 artifact，`retention-days: 5`（#108 O1；長期那份在 Batman-P）。

**attest job**：對 artifact 裡的三個 tar 與 `manifest.sha256` 做 build provenance（SLSA L2）。不證明 SBOM（#108 O3）。

### 4.2 發布一組映像（`scripts/ots-images-publish.sh`，擁有者的電腦，一般使用者）

**權杖**：一把 fine-grained token，只有 Batman-P `contents: write` 與 Batman `actions: read`；放在 `~/.config/batman/ots-publish.token`（0600），腳本只以 `GH_TOKEN` 讀它、不寫進其他檔。**照實寫**：這台電腦本來就有擁有者完整權限的 `gh` 登入（代理在用，X9），所以這把權杖不降低 X9 的風險；它只讓「權杖檔單獨外洩」時的範圍變小。真正擋住惡意清單的是 §4.2a 與 §4.5（§15）。

1. `gh run download <run>` 取 `images/` 與 SBOM；`gh attestation verify` 每個 tar 與 `manifest.sha256`（`--repo`、`--signer-workflow …/ots-images.yml`、`--source-ref refs/heads/main`、`--deny-self-hosted-runners`）；不過就停（稽核紀錄寫進 release 說明）。檢查 `source` 的 run 等於下載的 run。
2. 每個 tar `gzip -n -9`；超過 1.9 GiB 切成 `.partNN`（GitHub release 單檔上限 2 GiB ⚠️ 實作前確認）。
3. release `ots-<OTS 版本>-run<run>`（Batman-P）：**不存在**就建立、上傳全部；**已存在**就逐檔比對：相同 → 只補缺的；不同 → 拒絕，**不刪任何東西**（B-m5）。
4. SBOM：commit 到 Batman-P `ots/<OTS 版本>-run<run>/`（三份 `sbom-<名>.cdx.json`、`images.sha256`、`images.source`），經 Batman-P 的 PR（擁有者合併）。
5. 印出 `images.sha256`、`images.size`、`images.source`，給 PR②。

### 4.2a PR 檢查（`scripts/ci/check-ots-images.sh`，`ci.yml` 一個 job，`actions: read`、`contents: read`，**每個 PR**）

讀 `deploy/ots/images.source`：
1. **釘選沒變**（每個 PR）：`git diff --quiet <source commit> HEAD -- deploy/ots/Dockerfile deploy/ots/*.lock deploy/ots/profile.yaml deploy/ots/ots.manifest`；有變而 `images.*` 沒跟著換 → 紅。改了釘選的 PR 要等新的一組映像、PR② 換掉 `images.*` 才能合（或同一 PR 一起換）。
2. **動到 `images.*` 的 PR**：`gh run view <run>` 是 `ots-images.yml`、`workflow_dispatch`、`refs/heads/main`、成功；下載那個 run 的 `images/` artifact，`manifest.sha256` 等於 `images.sha256`、`size` 等於 `images.size`、`source` 等於 `images.source`；`engine=27.3.1`；artifact 過期 → 紅（重建、重發布）。
3. **檔名與 tag**（`scripts/check-payload-manifest.sh` 新一段）：`images.sha256` 的檔名照 §0a 契約；行數等於 `ots.manifest` 不重複 `IMAGE` 的個數。
4. `images.source` 缺（還沒有第一組）→ 只跑 3；`images.sha256` 存在而 `images.source` 缺 → 紅。

這仍然不是信任根：能改 `ci.yml` 的人能拿掉它。它把「人眼比對 run 編號」換成機器檢查；離線的最後一關是 §4.5。

### 4.3 燒卡（`scripts/lib/card405.sh`，新參數 `P6_IMAGES`）

`P6_IMAGES=<一個資料夾>`，選填；不給就和今天一樣。

1. **只在 S 驗過時允許**：`TRUST` 是 rel 或 bench；`other`／`UNVERIFIED` → 拒絕。`REPAIR_P1=1`、`P6_PAYLOAD` 有值 → 拒絕。
2. **讀清單**（已驗 S 的 `root.squashfs`，`unsquashfs -cat` 逐檔，同 `card_wbox_check`）：`usr/share/batman/payload-images/opentakserver/images.sha256`、`images.size`；`usr/share/batman/payload-golden/opentakserver/ots.manifest`。**每個 channel 都當不可信輸入**（bench 的 T 公開，B-m1）：大小上限（各 64 KiB）、格式（sha256sum 兩欄、檔名契約、整數），任何一個缺或不對 → 拒絕。
3. **取得 tar**：`SUDO_USER` 有值且 `id -u "$SUDO_USER"` ≠ 0，否則拒絕。`sudo -u "$SUDO_USER" sh -c 'cat <parts…> | gunzip'`，root 只收標準輸出寫進 `$TMP`（磁碟上、0700）；root 不打開使用者的路徑、不解析 gzip。每個 tar 上限 `2 × images.size`、逾時；子程序 pid 記下，cleanup 收。
4. **比對**（root 的副本）：tar 集合與 `images.sha256` 完全相同、每個 SHA-256 相等；**之後**才以 `tar -xOf <tar> manifest.json`（上限 1 MiB）交給 `python3 -I` 的小解析器取 `RepoTags`，聯集等於 `ots.manifest` 的 `IMAGE` 集合、每個 tar 至少一個。
5. **p6 大小**（A-F1）：T＝tar 總大小、I＝`images.size`、M＝最大的單一 tar（`docker load` 的暫存，moby `load.go`）。
   `P6_MIN = ceil((T + I + M) / 0.95 × 1.02 / MiB) + 2048`（0.95：`mkfs.ext4` 預設 5% 保留塊，容器以非 root 寫用不到；1.02：inode 表與 journal；2048：log、state、crash、canary 的 16 MiB 門檻 `batman-autocommit:132` 與 docker 其他暫存）。
   `P6_MB` 沒給 → 用 `P6_MIN`；給了而小於 → 拒絕。卡的映像 `4016 + P6_MB + 2` MiB 大於 28672 MiB → 拒絕（32 GB 卡的實際容量下限 ⚠️ 用手上的卡量，§14）。用 §14 的數字估：T≈I≈4.5 GiB、M≈3.2 GiB → P6_MIN ≈ 15.2 GiB、映像 ≈ 19 GiB。
6. **寫入 p6**：`apps/opentakserver/images/`（root、0755）放 tar（0644）與 `manifest.sha256`（內容 = 已簽的 `images.sha256`）；`apps/opentakserver/ots.manifest` 從已簽的 golden 複製，0644 root。其他設定不放（節點 refresh 補齊，`95-batman-storage:510-530`）。
7. 輸出：rel `P6: <n> images preloaded, verified against payload-images/opentakserver/images.sha256 (signed with the image); card needs >= 32 GB`；bench `… (bench: test root T, public — not an authenticity check)`。

**旁路**：沒有。

### 4.4 `build-board.sh --card-only` 在 Pi 4 走新格式（firmware）

- 建置時（非 root）以樹的擁有者身分、清掉 `GOOS`／`GOARCH`，`go build` 主機版 `batman-relverify`；`--card-only`（root）傳成 `RELVERIFY`。
- 第 9 步 Pi 4：傳 `PAYLOAD`、`MANIFEST`、`EEPROM="${EEPROM:?…}"`、`RELVERIFY`、`P6_IMAGES`；不傳 `ROOTFS`／`BOOTDIR`／`P6_PAYLOAD`；跑新格式不變式（N1–N6）。`bcm2710` 加 `P6_IMAGES` → 拒絕。

### 4.4a 韌體裡的清單（`feed/batman-payload-host/Makefile`）

`batman-payload-ots` 的 install 加：
```
$(INSTALL_DIR)  $(1)/usr/share/batman/payload-images/opentakserver
$(INSTALL_DATA) ../../deploy/ots/images.sha256 $(1)/usr/share/batman/payload-images/opentakserver/images.sha256
$(INSTALL_DATA) ../../deploy/ots/images.size   $(1)/usr/share/batman/payload-images/opentakserver/images.size
$(INSTALL_DATA) ../../deploy/ots/images.source $(1)/usr/share/batman/payload-images/opentakserver/images.source
```
**不在** `payload-golden/`：`refresh_payload_config` 只走 `payload-golden/*/`（`95-batman-storage` 的 `for golden in /usr/share/batman/payload-golden/*/`），所以 p6 不多檔、`.golden-files` 不變、`chk_golden`（`scripts/daily-validation.sh:615-640`）不受影響（A-F3、B-M5）。讀者：`card405.sh`（燒卡）、`check-payload-manifest.sh` §3（它的 regex 抓所有 `../../deploy/` 來源，所以三個檔缺就紅，`scripts/check-payload-manifest.sh:59-66`）。`images.*` 在 PR② 之前不存在 → PR① 不加這三行，PR② 加（§4.6）。

### 4.5 簽章時（`scripts/lib/release_sign.py`，在 #405 B 組之後改，同一檔）

- **R11** 加一項：讀 R8 pin 的 Batman commit 的 `.github/workflows/ots-images.yml`，跑 `lint_generic` + `lint_ots_images`；不過 → 拒簽。
- **R1** 的 commit 清單：`deploy/ots/images.*`、`deploy/ots/ots.manifest` 的變動另起一段印出（擁有者讀清單時看得到）。
- **R11 OTS 映像集合**：從 `c.prev`（上一次簽章的紀錄，`release_sign.py:253`、`:334`）取上一版的 firmware commit → 它的 Batman pin → 那時的 `ots.manifest` `IMAGE` 集合；和這一版不同 → 拒簽，除非 `--allow-ots-image-change`（照 `--allow-eeprom-drop` 的做法）。理由：A-F2，換 tag 的 OTA 會讓所有 OTS 節點退版（§8）。第一次發版（`c.prev` 是 None）不比。

### 4.6 合併順序與各 PR 驗什麼（B-m3）

| 順序 | PR | 驗什麼 | 這時真機跑過沒 |
|---|---|---|---|
| 1 | Batman PR①：`ots-images.yml`、釘選、`engine.lock`、`fetch-pinned.sh`、`check-ots-images.sh`、lint 拆分、`card405.sh` 的 `P6_IMAGES`、測試 | T-O1–T-O6（PR 上的建置與讀者測試）、T-C1–T-C7、T-L1 | 否（PR 上跑的是 27.3.1 載入） |
| 2 | （合併後）main dispatch → 發布 → Batman-P SBOM PR | T-P1；Batman-P `cve-collect` 讀者（#108 ⑤ 的 PR，T-B1） | 否 |
| 3 | Batman PR②：`images.*`、Makefile 三行 | T-Q1（PR 檢查本身） | 否 |
| 4 | Batman PR③（B 組之後）：`release_sign.py` R1、R11 | T-S1–T-S3 | — |
| 5 | firmware：改 pin、`build-board --card-only` | T-F1、T-F2 | 否 |
| 6 | （出貨映像）做卡 → 45d7 T-R1 | T-R1 | **是**（第一次） |

PR① 合併時真機還沒跑：它只加工具與 workflow，不改任何出貨行為（沒有 `images.*` 就不能預載）。

## 5. 擁有權

| 資源 | 唯一寫入者 | 讀者（唯讀） |
|---|---|---|
| `deploy/ots/` 釘選、lock、`engine.lock`、`images.*` | 開發者經 PR | `ots-images.yml`；PR 檢查；韌體建置；`release_sign.py` R1、R11 |
| CI artifact、SBOM artifact | `ots-images.yml` 建置 job | 發布腳本；PR 檢查 |
| Actions cache | 其他 workflow 會寫（`app-tests.yml:49`、`release-scan.yml:17`） | **本 workflow 不讀**（lint） |
| 證明 | attest job | 發布腳本（稽核） |
| Batman-P release `ots-*` | 發布腳本（只補不刪） | 擁有者下載給 `P6_IMAGES` |
| Batman-P `ots/<set>/` | 發布腳本經 Batman-P PR | `cve-collect.py` |
| 韌體 `payload-images/opentakserver/` | 韌體建置 | `card405.sh` |
| root 的副本（`$TMP`） | `card405.sh` | `card405.sh` |
| 卡上 p6 `apps/opentakserver/ots.manifest` | **交接**：`card405.sh`（做卡到第一次開機前）→ 第一次開機起 95 `refresh_payload_config`（內容和 golden 不同就改寫） | payload-run、guardian、autocommit |
| 卡上 p6 `apps/opentakserver/images/` | **交接**：`card405.sh`（做卡）→ 第一次開機起 firstload（移到 `loaded/`、`failed/`、`.fail-*`） | dockerd（`load -i`） |

交接點是第一次開機：做卡時節點沒在跑；之後 `card405.sh` 不再碰這張卡（`REPAIR_P1` 不碰 p6），兩者不會同時寫。

## 6. 契約

| 介面 | 寫者 / 讀者 | 格式與何時有效 | 缺、舊、格式錯 | 誰寫得到 | 對面讀者的測試 |
|---|---|---|---|---|---|
| `images.sha256` | PR② → 韌體 `payload-images/` / `card405.sh`；PR 檢查；`check-payload-manifest.sh` | sha256sum 兩欄、檔名契約 | 缺 → 不能預載；格式錯 → 拒絕；和 artifact 不符 → PR 紅 | 有 repo 寫權並通過 PR 檢查的人；最後 R1／R11 與離線 S | T-C1、T-Q1 |
| `images.size` | 同上 | 一個十進位整數 | 缺或錯 → 拒絕 | 同上 | T-C1、T-C5 |
| `images.source` | 發布腳本印 → PR② / PR 檢查、發布腳本 | `key=value` 一行（§4.1 第 4 步） | 缺而有 `images.sha256` → PR 紅；run 不是 main dispatch → 紅 | 同上 | T-Q1 |
| `ots.manifest` 的 `IMAGE` 集合 | PR / `card405.sh`、payload-run、`chk_golden`、R11 | 既有格式 | tar `RepoTags` 不符 → 拒絕；和上一版不同 → 拒簽（除非旗標） | 同上 | T-C1；T-S3 |
| tar `RepoTags`（`manifest.json`） | CI / `card405.sh`、節點 dockerd 27.3.1 | docker-archive（27.3.1 傳統映像庫寫出） | 讀不到或不符 → 拒絕 | CI | T-O2（CI 上的 27.3.1）；T-R1 |
| OTS 版本字串 | CI / gateway `check_ots_version` | = `GATEWAY_OTS_VERSION` | 不等 → `exit 2`（`app.py:325-327`）→ CI 擋 | CI | T-O5 |
| p6 `images/manifest.sha256` | `card405.sh` / firstload | = 已簽清單 | firstload 既有 | — | T-C2 |
| p6 `ots.manifest` | `card405.sh` → 95 / payload-run | = golden；0644 root | 95 每次開機照 golden 刷新 | — | T-C2 |
| `P6_IMAGES` | 擁有者 / `card405.sh` | 資料夾 | 缺、多、壞壓縮 → 拒絕 | 燒卡電腦上的一般使用者 | T-C1、T-C3 |
| `EEPROM`（`--card-only`） | 操作員 / `card405.sh` | `<timestamp> <sha256>` | 缺 → 拒絕 | 操作員 | T-F1 |
| Batman-P `ots/<set>/sbom-*.cdx.json` | 發布腳本 / `cve-collect.py`（#108 ⑤） | CycloneDX JSON（#108 的 `sbom_json.py` 讀法），`metadata` 記 tar 的 SHA-256 | 缺 → 報告列出「這組沒有 SBOM」並轉紅；格式錯 → 紅 | Batman-P 寫權（擁有者合併） | T-B1 |
| Batman-P `ots/retired.txt` | 擁有者 / `cve-collect.py` | 一行一個 set | 沒列 = 還在現場，照掃（O6 寧可多掃） | 同上 | T-B1 |
| `--allow-ots-image-change` | 擁有者 / R11 | 旗標 | 沒給而集合不同 → 拒簽 | 擁有者 | T-S3 |

## 7. 指令 × 欄位

| 指令 | `deploy/ots/` | artifact | 證明 | Batman-P | 韌體 `payload-images/` | 卡 p6 |
|---|---|---|---|---|---|---|
| PR 合併 | 寫 | — | — | — | — | — |
| `ots-images.yml` PR | 讀 | 寫（不成 set） | — | — | — | — |
| `ots-images.yml` main dispatch | 讀 | 寫 | 寫 | — | — | — |
| PR 檢查 | 讀 | 讀 | — | — | — | — |
| 發布腳本 | — | 讀 | 讀 | 寫（只補） | — | — |
| 韌體建置 | 讀 | — | — | — | 寫 | — |
| `release_sign.py` | 讀（pin 的 commit） | — | — | — | — | — |
| `card405.sh` `P6_IMAGES` | — | — | — | 讀（下載的） | 讀（已簽的） | 寫 |
| `card405.sh` 其他 | — | — | — | — | — | 今天的行為 |

秘密：發布用 token（§4.2）。網路：CI、發布腳本；做卡、簽章不連網。

## 8. 功能 × 功能

| 功能 A | 功能 B | 交互 | 規則 |
|---|---|---|---|
| p6 預載 | p6 第一次開機長大 | 長大失敗（fail-open）就**永久**停在 P6_MB | 規則照峰值算（§4.3 第 5 步） |
| p6 預載 | 閘門 | 未認領不載；認領時 helper 跑 firstload（`applynode.go:451-458`） | 不變 |
| p6 預載 | golden 刷新 | 卡上只有 `ots.manifest`，refresh 補齊；`payload-images/` 不被 refresh | §4.4a |
| p6 預載 | autocommit canary | p6 剩不到 16 MiB → 失敗 | 2048 MiB 保留 |
| 映像換 tag 的韌體 | autocommit 的 drift 閘 | **試用槽 drift 不 OK、沒有閂 → 不提交 → 退版**（`batman-autocommit:607-617`）；所有已有 OTS 的節點都升不上去，直到映像送到現場（另案） | R11 拒簽，除非擁有者給 `--allow-ots-image-change`（§17） |
| p6 預載 | Pi 4 記憶體 < 7000 MB | `payload-run` 拒絕起 OTS，映像照樣佔 p6 | 只給 8 GB；做卡時印提醒 |
| p6 預載 | p6 改 LUKS（`docs/storage-architecture.md:28-38`，金鑰 #111） | 今天 p6 是明文 ext4；之後改 LUKS 時，預載要寫進加密的 p6 或第一次開機搬移 | 由 #111 決定，記進 #405 清單一行 |
| p6 預載 | 恢復原廠（#255 ⑦） | 由 ⑦ 決定 | §16 |
| `--card-only` | `REPAIR_P1=1` | 修卡不碰 p6 | 加 `P6_IMAGES` → 拒絕 |
| `ots-images.yml` | 改釘選的 PR | 釘選變了而 `images.*` 沒換 → PR 檢查紅 | §4.2a 第 1 步 |

## 9. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 安裝 / 第一次開機 | p6 空 | p6 有 tar 與 `ots.manifest`；95 補齊；認領、`valid` 後載入、guardian 起 | T-R1 |
| 第一次開機 p6 長大 `exit 1`（kernel 沒重讀，`95-batman-storage:276-278`） | — | 那次開機 p6 沒掛載、閘門擋住、不載入；下次開機重試（v2 寫錯，A 的更正） | 既有 |
| p6 永久沒長大（fail-open：sgdisk `:281`、e2fsck rc ≥ 4 或 resize2fs 失敗 `:349-351`） | — | p6 = P6_MB；規則已含載入峰值 → 載入成功 | T-O6（CI 峰值量測）、T-C6（WSL 27.3.1 在 P6_MIN 大小的 ext4 上載入）、T-R1 記 `df` 峰值 |
| 一般開機 | — | tar 在 `loaded/`，firstload 不動作 | T-R1 第二次開機 |
| 關機、重開、載入中被打斷 | — | 下次重試（firstload 既有）；dockerd 留下的 `<data-root>/tmp`：⚠️ moby `prepareTempDir` 在啟動時清掉舊的 tmp（未讀原文，T-R1 斷電變體看 `du`） | T-R1 變體 |
| 升級（OTA），映像 tag 不變 | 不碰 p6 | 不碰 p6；95 照新 golden 刷設定 | 既有 |
| 升級（OTA），映像 tag 變了 | — | 試用不提交 → 退版（A-F2）；R11 預設拒簽這種版本 | T-S3；T-A1（autocommit dry-run） |
| 降版 | 同上 | 降到沒有本設計的韌體：p6 映像照用；`payload-images/` 隨 rootfs 消失，不影響節點；舊 `card405.sh` 忽略 `P6_IMAGES`（輸出行可分辨） | §0a |
| 當機 / 當機迴圈 | — | firstload 失敗計數與隔離 | 既有 |
| 斷電（燒卡電腦） | — | `$OUT.part`；`$TMP` 由 trap 清 | T-C4 |
| 依賴重啟／不服務 | — | Batman-P 下載不完整 → 拒絕；GitHub 不可用 → 用已下載的那組；artifact 過期 → PR 檢查紅 | T-C1、T-Q1 |
| 卡的大小 | — | 預載卡最小 32 GB（擁有者 12-19）；映像 > 28672 MiB 拒絕 | T-C5 |
| 各平台 | Pi 4 | Pi 4；Pi 3 不做（`bcm2710` 拒絕） | T-F1 |

## 10. 機制狀態機與閉環檢查

**沒有新的狀態**：節點上沒有新的儲存值（`payload-images/` 是 rootfs 裡的唯讀檔，節點程式不讀；p6 上的檔和 v2 前一樣只有 `ots.manifest` 與 `images/`）。firstload 的狀態（`images/`、`loaded/`、`failed/`、失敗計數、每次開機的閂）不變（`batman-ots-firstload:131-159`）。CI、發布、PR 檢查、簽章、做卡都是步驟：流程圖與 L5／L7／L8 在 `405-card-ots-flow.mmd`。

| 會留下來的值 | 在哪 | 存活 | 寫者 |
|---|---|---|---|
| `images.sha256`、`.size`、`.source` | repo → 每一版韌體的 rootfs | 隨韌體 | PR② |
| Batman-P release、`ots/<set>/` | GitHub（私有） | 擁有者刪除前；發布腳本不刪 | 發布腳本 |
| 證明 | GitHub＋Sigstore | 永久 | CI |
| artifact | GitHub Actions | `images/` repo 預設；SBOM 5 天 | CI |
| 卡上 p6 | 卡 | 到節點載入 | `card405.sh` |

循環：沒有新的。firstload 的重試上限（`FAILCAP=3`）不變。死路：tar 全被隔離 → OTS 不起來（出口：重做卡或人工把 tar 放回，擁有者看 `failed/`、halow-status payload 行）；p6 滿由第 5 步避免；換 tag 的 OTA 退版由 R11 預設擋住（出口：映像送達機制，另案）。

本輪狀態模型找到的：v2 漏的 L8 對話（ENOSPC、逾時、OTA 換 tag → drift → 退版）；「push 到 main 產生第二組 artifact」的模糊（拿掉 push）。

## 11. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段時間做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 卡上有 tar、未認領 | firstload、dockerd | 閘門擋住（`gate.sh:92-105`） | 認領畫面 | 認領 | T-R1 |
| 有 tar、`valid`、載入中 | autocommit | 閂 → 容忍（`batman-autocommit:611`） | — | 載入完 | 既有 |
| 有 tar、載入中 | guardian | 被 firstload 停著 | OTS 還沒起 | 載入完或隔離 | 既有 |
| 載入中、p6 永久小 | dockerd | 暫存＋層佔到峰值，規則留了 2 GiB | `df` | 載入完、暫存刪掉 | T-O6、T-C6、T-R1 |
| 映像都在 p6（永久） | 95、canary、log | p6 少了 tar＋映像；保留 2 GiB | `df` | 不結束 | T-C5 |
| 某個 tar 被隔離 | guardian、payload-run、autocommit | 找不到 tag，OTS 不起；drift 不 OK；**已提交的槽不受影響**，之後每次 OTA 試用都不提交 → 退版 | halow-status payload 行、`failed/`、autocommit.log 的 drift 行 | 重做卡或人工放回 tar | T-A1（dry-run：manifest IMAGE 不在本機 → 不健康） |
| Pi 4 < 7000 MB | payload-run | 每次拒絕起 OTS | guardian 錯誤、halow-status | 不結束 | 既有 |
| OTA 換 tag 的試用槽 | autocommit、guardian | drift 不 OK → 不提交 → 退版 | OTA 失敗、autocommit.log | 退回舊槽 | T-A1、T-S3 |

## 12. 中斷表

| 在哪一步之後 | 中斷（INT、TERM、HUP、PIPE、斷電、磁碟滿）留下什麼 | 下一次 |
|---|---|---|
| 讀清單 | `$TMP` 的小檔；`trap cleanup EXIT`＋`trap 'exit 143' TERM`、`'exit 130' INT`、`'exit 129' HUP` 讓 EXIT trap 一定跑（T-C4 實測）；PIPE：輸出寫到終端以外時（`| head`）也走 cleanup | 從頭 |
| 以使用者讀、解壓 | 部分 tar；`sudo -u` 子程序（cleanup 依 pid 收，TERM 再 INT，不用 KILL） | 從頭 |
| 比對、算大小 | 同上 | 從頭 |
| 寫 `$OUT.part` | 半個 `.part`（cleanup 刪；斷電留下，名字看得出） | 從頭；`$OUT` 從不出現半個 |
| 發布：上傳中斷 | release 部分檔 | 重跑補齊；做卡比對拒絕部分組 |
| 發布：Batman-P SBOM PR 還沒合 | release 有、`ots/<set>/` 沒有 | `cve-collect` 對「golden 有、SBOM 沒有」的組轉紅（T-B1）；合併後恢復 |
| 節點：`docker load` 中斷電 | tar 仍在 `images/`；`<data-root>/tmp/docker-import-*` 可能留下（⚠️ 下次 dockerd 啟動是否清掉：T-R1 斷電變體量） | firstload 重試（既有） |

CI 中斷：沒有完整 `images/` 就沒有 artifact、沒有證明。

## 13. 跨元件對話（階梯圖）

基準 `405-ladders.mmd`：L5 加本設計的 CI → 發布 → PR 檢查 → 簽章段；L7 加 `P6_IMAGES`；**新 L8**（卡 → 節點第一次開機）。新段都畫在 `405-card-ots-flow.mmd`，凍結時併進 `405-ladders.mmd`。

| 階梯 | 每條線的限制（來源） | 畫了的情況 | 結束時各方相信 vs 實際 |
|---|---|---|---|
| L5 | runner `ubuntu-24.04-arm`（`ci.yml:429`）；artifact 保存期（repo 預設，⚠️ 90 天）；release 單檔 2 GiB（⚠️）；PR 檢查 `actions: read` | 下載無回應／5xx；release 已存在（相同、不同）；上傳中斷；artifact 過期；**B17 對面被攻破、送格式正確的惡意 tar** | 擁有者相信「清單是 CI 從審過的釘選建出的」：PR 檢查與 R11 過時成立；位元組本身做什麼不在檢查範圍（R-a） |
| L7 | 每個 tar 上限 2×I、逾時；`$TMP` 空間 | 讀取卡住（FIFO）；別組、tag 改過、截斷、超大、檔名不合；**B9 對面惡意**（硬連結到 root 的檔） | rel：「卡上正是這版韌體簽過的那組」＝實際，否則沒有卡；bench：只「和這個 bench 映像的清單一致」 |
| L8 | `LOAD_TIMEOUT=600`（`batman-ots-firstload:43`）、`FAILCAP=3`；`MEMTOTAL_MIN_MB 7000`（`payload-run:397-409`）；dockerd 載入暫存在 data-root（moby `load.go`）；drift 一分鐘內（`batman-autocommit:613-616`） | 載入成功；ENOSPC／錯誤／逾時 → 隔離；載入中斷電；OTA 換 tag；**B8 對面惡意**（第一次開機前換 tar → 不擋，S-c） | 擁有者相信「OTS 會起來」：只有第一條路成立；隔離時擁有者從 halow-status、`failed/` 看得到 |

信任邊界：B17（新：外部套件庫、registry、GitHub Actions、runner 映像、Sigstore → 我們的 CI）；B9（燒卡工具）；B8（讀卡的人）；B14 不動（OTA 鏈）。

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| 新格式卡 p6 是空的；mkfs 不帶 `-m`（5% 保留） | `scripts/lib/card405.sh:170`；`:147-148` 映像大小 `4016 + P6_MB + 2` |
| card405 以 root 驗 S、驗前只逐檔讀 | `card405.sh:66-69`、`:80-97`；`scripts/lib/wbox-stamp.sh:16` |
| refresh 只走 `payload-golden/*/`、只刷已有 manifest 的 tenant | `95-batman-storage:505-530` 段（`for golden in /usr/share/batman/payload-golden/*/`） |
| p6 長大的失敗路 | `95-batman-storage:276-278`（exit 1）、`:281`（sgdisk fail-open）、`:349-351`（e2fsck／resize2fs fail-open） |
| docker data-root 在 p6 | `feed/batman-payload-host/files/etc/uci-defaults/99-batman-payload-docker:2-9` |
| `docker load` 先把整個 tar 解到 `<data-root>/tmp`、層登記時暫存還在、結束才刪 | moby v27.3.1 `image/tarexport/load.go` `Load`（`os.MkdirTemp("", "docker-import-")`、`untar(…, tmpDir)`、`defer os.RemoveAll(tmpDir)`）；`daemon/daemon.go` `NewDaemon`：`prepareTempDir(config.Root)` 後 `os.Setenv("TMPDIR", …)`（2026-12-19 讀上游原文；`prepareTempDir` 的內文是摘要，⚠️） |
| 認領時 helper 跑 firstload | `feed/batman-prov/src/cmd/batman-provhelper/applynode.go:451-458` |
| payload 只在 `valid` | `feed/batman-provision/files/usr/lib/batman/gate.sh:20`、`:42`、`:92` |
| autocommit：有閂容忍；沒閂要 drift OK，否則不提交 | `batman-autocommit:16`、`:607-617` |
| canary 在 p6 剩 16 MiB 時失敗 | `batman-autocommit:132` |
| `payload-run` 不 pull、記憶體門檻 | `payload-run:49-50`、`:397-409` |
| gateway 檢查 OTS 版本 | `deploy/ots/gateway/batman_eud_gateway/app.py:317-327` |
| `check-payload-manifest.sh` §3 檢查 Makefile 的每個 `../../deploy/` 來源存在 | `scripts/check-payload-manifest.sh:59-66` |
| `chk_golden` 只看 `payload-golden` | `scripts/daily-validation.sh:615-640` |
| 簽章紀錄有上一版（`c.prev`） | `scripts/lib/release_sign.py:253`、`:320-336` |
| #108 的 CVE 報告讀 Batman-P 已 commit 的 SBOM | Batman-P 分支 `test/108-cve-collect`：`.github/workflows/cve-report.yml:1-30`（`releases/`、`field/`、`cve-collect.py`） |
| 節點 dockerd 版本 | firmware `feeds/packages/utils/dockerd/Makefile` `PKG_VERSION:=27.3.1` |
| CI 起的 dockerd 27.3.1 靜態版和節點 OpenWrt 編的 27.3.1 載入結果相同 | ⚠️ 同版本、不同建置（kernel、overlay2 選項）；T-R1 是證據；之後換 set 靠 CI 的 27.3.1 載入，kernel 差異列為殘餘 |
| 規則的數字（T≈I≈4.5 GiB、M≈3.2 GiB） | WSL `docker image ls`（2026-12-18）：OTS 3.37 GB、postgis 964 MB、rabbitmq 406 MB；tar 大小實作時量（T-O6 記錄） |
| 32 GB 卡實際容量 ≥ 28672 MiB | ⚠️ 用手上的卡量（實作時）；不足就下修上限、上限寫進 T-C5 |
| `LOAD_TIMEOUT=600` 對 OTS 映像夠 | ⚠️ 註解「~2.5 min/Pi4」來源不明；T-C6（WSL）與 T-R1 記每個 tar 秒數；§17 卡速等級 |
| GitHub release 單檔 2 GiB；artifact 保存 90 天 | ⚠️ 實作前確認 |

## 15. 安全

- **資產**：節點上的 OTS 容器（隊員位置與訊息）；燒卡電腦的 root；擁有者的 GitHub 帳號與發布權杖。
- **行為者與結果**：
  - 上游被入侵（PyPI、Debian、Docker Hub、OTS repo）：釘選讓 CI 只建審過的輸入；不符就建置失敗。
  - CI 平台、runner 映像或我們的 workflow 被入侵（R-a，B17）：可產出內容有問題、但雜湊與 `source` 都一致的 tar。PR 檢查只證明「清單＝那個 run 的產物、釘選沒變」，不證明位元組無害。**殘餘**，和韌體本身由同一個 CI 建出的殘餘相同。
  - **X9**（擁有者電腦上的代理）與 **X22（新）：GitHub 帳號或權杖被盜**：可以改 workflow、合併 PR（含拿掉 PR 檢查）、發布 release。**S 擋不住**：S 簽的就是 main 上的東西。擋的是：R11 在擁有者手上離線跑 lint（拿掉檢查的 workflow 過不了）、R1 把 `images.*` 變動單獨列給擁有者讀、R11 對 IMAGE 集合變動預設拒簽。殘餘＝擁有者在 R1 沒看出來，和韌體程式碼相同（威脅模型 F14 殘餘「release signer is trusted」）。發布用 token 是 fine-grained（§4.2），存在 `~/.config/batman/ots-publish.token`（0600）；這台電腦本來就有完整權限的 `gh` 登入，所以對 X9 不降低風險。
  - 燒卡電腦上的一般使用者：換 tar → 雜湊不符；硬連結、FIFO → 以使用者自己的權限開；`SUDO_USER=root` → 拒絕；同 uid 惡意程式改 `sudo` 別名 → 不在範圍。
  - bench：T 公開，bench 卡的清單只代表一致、不代表出處；root 在所有 channel 都把清單、`manifest.json`、gzip 當不可信輸入（上限、格式、使用者身分解壓）。
  - 讀卡的人（B8）：第一次開機前換 p6 的 tar → 擋不住（S-c，§16、§17）。之後若要擋，firstload 讀 **rootfs 的** `payload-images/…/images.sha256`，不能讀 p6 上任何東西。
  - 我們自己的錯：釘了壞版本（S-e）→ CI 讀者測試、Batman-P 的 CVE 報告、T-R1。
- **攻擊面**：`P6_IMAGES`；`card405.sh` 解析的不可信內容（清單三檔、`.gz` 由使用者身分解、`manifest.json` 上限與 `python3 -I`）；發布腳本讀的 artifact（只做雜湊與比對）；PR 檢查讀的 artifact（同）。
- **權限**：`card405.sh` root（既有）；PR 檢查 `actions: read`；建置 job `contents: read`；attest job 只在 main dispatch。
- **秘密**：發布 token（上面）。不進 log、URL、repo。
- **失敗方式**：一律拒絕；沒有旁路。`--allow-ots-image-change` 是擁有者在簽章時的明示選擇，記進簽章紀錄。
- **負向測試**：T-C1、T-C3、T-C7、T-Q1、T-S1–T-S3、T-K1（發布 token 去 dispatch 或推 Batman → 403，真實呼叫一次）。
- **R39**（客戶能驗證自己跑的是什麼）：**對寫上卡的那一組成立**（`loaded/` 的 tar 對 rootfs 的 `images.sha256`）；不涵蓋 docker 已載入的內容（S-c）與 OTA 後的狀態。
- **信任清單（威脅模型 §10）更新**：GitHub Actions 平台與 runner 映像決定映像內容（R-a）；Sigstore 只用於稽核；dockerd 27.3.1 靜態版（Docker 官方下載，sha256 釘住）。
- **postgis、rabbitmq 的證明範圍**：只證明「我們的 workflow 拉了 digest X」，不證明 X 是誰建的；`imresamu/postgis` 是個人帳號維護。

### DFD 與信任邊界

| 元素 | 邊界 | 流程 | 本設計 |
|---|---|---|---|
| 上游 → CI | **B17（新）** | F-card（新） | 釘選、lint、27.3.1 |
| CI → PR 檢查 → main | B17 | F-card | 機器比對，不是信任根 |
| main → 韌體 → R1／R11 → S | B14 上游段（L5） | F14 | R11 lint、集合比對；擁有者讀 R1 |
| CI → Batman-P | B17 | F-card | 發布腳本只補不刪 |
| 燒卡電腦 → 卡 | B9 | F-card | 比對已簽清單 |
| 卡 → 節點 p6 | B8 | — | 不變（S-c） |

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| CI 建置（B17） | 冒充上游 → digest、雜湊擋 | 上游換內容 → 建置失敗；惡意 workflow → R11 lint | run 紀錄、`images.source` | 公開 CI 不跑 grype；SBOM 5 天 | 上游不可用 → 舊組照用 | `contents: read`；不讀 cache |
| PR 檢查 | 假 run → 要 main dispatch、雜湊相等 | 拿掉檢查 → R11 | — | — | artifact 過期 → 紅（重建） | `actions: read` |
| 發布（B17） | 假 release → 不是信任根 | 只補不刪 | release 說明記 run、證明 | Batman-P 私有 | — | fine-grained token |
| `card405.sh`（B9） | 別組 → 雜湊不在清單 | 驗後換檔 → root 副本 | 印出比對了哪份、bench 字句不同 | — | 上限、逾時 | uid ≠ 0；使用者身分解壓 |
| p6（B8） | 換 tar → 不擋（S-c） | 同左 | — | 映像公開 | 壞 tar → 隔離 | 容器非 root（`profile.yaml:19`） |

## 16. 殘餘與不在本設計（從 #108 搬來的逐條交代）

| 編號 | 內容 | 去向 |
|---|---|---|
| S-b | 簽章電腦上既有解析的隔離 | #405 B 組 |
| — | 簽章中斷的保護（`108-sbom-design-v9.md:26`、`:565`） | #405 B 組 |
| S-c | 第一次開機前 p6 的 tar 被換 | **待擁有者決定**（§17 第 4 點）；之後要擋，firstload 讀 rootfs 的清單 |
| S-e | 我們釘了有問題的版本 | CI 讀者測試＋Batman-P CVE 報告＋T-R1 |
| S-f | 用較舊、驗得過的一組做卡 | **本設計解決**：清單隨韌體版本 |
| R-a | CI 說謊 | 殘餘（§15）；不宣稱可重現 |
| — | postgis 個人帳號；兩個上游映像的證明只到 digest | 殘餘，寫進威脅模型 |
| — | OTA 把新映像送到現場 | 另案；在那之前 R11 預設拒簽換 tag 的版本 |
| — | p6 改 LUKS 時的預載 | #111 |
| — | 恢復原廠（#255 ⑦）會不會清 `apps/` | ⑦ |
| — | Pi 3 | 不做 |

## 17. 要擁有者決定或知道的

1. （已定 12-18）信任根 ①、tar 放 Batman-P release。（已定 12-19）預載卡最小 32 GB；SBOM 與報告放 Batman-P。
2. **映像換版就要新版韌體**，而且**換 tag 的韌體在映像送達機制做好之前，會讓所有有 OTS 的節點 OTA 退版**。所以 R11 預設拒簽；要簽就加 `--allow-ots-image-change`（只適合還沒有 OTS 節點在現場、或要一起重做卡的時候）。
3. `P6_IMAGES` 只給 8 GB 的 Pi 4、32 GB 以上的卡、卡速等級 ⚠️（T-R1 量完再定，候選 A1／U3）。燒一張預載卡要寫約 19 GiB 的映像（大部分是零），時間比今天長。
4. **節點第一次開機前換卡上 tar（S-c）本版要不要擋**：建議本版接受（讀卡的人本來就能換整張卡的韌體以外的資料），之後要擋只要 firstload 讀 rootfs 的清單。**待擁有者回覆。**
5. 發布 token 是一把新的 fine-grained token，要擁有者在 GitHub 建（只有 Batman-P `contents: write`、Batman `actions: read`）。

## 18. 追溯表（實作前先有測試，雛形）

| 列 | 設計出處 | 測試 | 負對照（今天） |
|---|---|---|---|
| T-O1 | §4.1 釘選 | 拿掉 digest、一行沒雜湊、`--no-require-hashes`、OTS commit ≠ `tag^{}`、`engine.lock` 雜湊錯 → 建置失敗 | 今天的 Dockerfile 建得過 |
| T-O2 | §4.1 讀者 | 第二個 27.3.1 dockerd `load` + `inspect`；`RepoTags` = `IMAGE` 集合；busybox 下跑 firstload 載入段 | 今天沒有；用 Docker 29 containerd 映像庫存的 tar 給 27.3.1 載（失敗就證明擋得住，成功照實記） |
| T-O3 | §4.1 證明 | PR 上沒有證明；main dispatch 有 | 在 PR 上加 `id-token` → lint 失敗 |
| T-O4 | §4.1 規則 | lint：未釘 `uses:`、任何 cache（含 `CACHE_GUARD`、`cache-from`、`type=gha`、`setup-*` cache）、`inputs`、`push`、`pull_request_target`、`workflow_run`、`continue-on-error`、直接 curl、`fetch-pinned.sh` 沒有 64 hex、`run:` 映像沒有 `@sha256`、`runs-on` 不同、建置 job 有 `id-token`、attest `if:` 不同 → 各自失敗；`lint_release` 對 `release-build.yml` 的既有結果不變 | 今天的 `ci.yml:22`（`@master`）、`ci.yml:447-449`（curl 安裝 grype）放進來 → 失敗 |
| T-O5 | §6 OTS 版本 | 映像裡版本 = `GATEWAY_OTS_VERSION` | 淺 clone 建 → 失敗 |
| T-O6 | §4.3 第 5 步 | CI 在 P6_MIN 大小的 loop ext4（5% 保留）裡用 27.3.1 載入三個 tar：成功，記錄 `df` 峰值 | 照 v2 規則（tar＋I＋2 GiB）的大小 → 載入失敗（預期 ENOSPC；不失敗就照實記、規則的餘量寫回 §14） |
| T-P1 | §4.2 | 假 `gh`：證明不過 → 停；`source` 的 run 不符 → 停；大檔切段；release 已存在且相同 → 補缺；不同 → 拒絕、沒有刪除呼叫；印出的三個檔 = artifact | — |
| T-Q1 | §4.2a | PR 檢查：`images.sha256` 改一個字 → 紅；改 lock 不換 `images.*` → 紅；`source` 指向 PR 的 run → 紅；`engine` ≠ 27.3.1 → 紅；`images.sha256` 有而 `source` 缺 → 紅；檔名不合契約 → 紅；全對 → 綠 | 今天沒有這個檢查 |
| T-B1 | §6 SBOM | Batman-P `cve-collect.py`：收 `ots/<set>/` 的 SBOM；`retired.txt` 列的不收；有 `images.sha256` 而缺 SBOM → 紅；SBOM 的 tar 雜湊和 `images.sha256` 不符 → 紅 | 今天的 `cve-collect.py` 不收 `ots/`（加一組 → 報告裡沒有它） |
| T-S1 | §4.5 R11 lint | pin 的 Batman `ots-images.yml` 拿掉 cache 規則 → 拒簽 | 今天的 R11 不看 Batman 的 workflow |
| T-S2 | §4.5 R1 | `images.*` 變動出現在獨立段落 | 今天混在清單裡 |
| T-S3 | §4.5 集合 | IMAGE 集合和上一版不同 → 拒簽；加 `--allow-ots-image-change` → 通過並記進紀錄；第一次發版 → 不比 | 今天的 R11 簽得過 |
| T-A1 | §8 OTA 換 tag | autocommit dry-run 測試座：manifest 的 IMAGE 不在本機、沒有閂 → 不健康 | 把 tag 改回已載入的 → 健康 |
| T-L1 | §4.4a | `check-payload-manifest.sh`：Makefile 裝 `images.sha256` 而檔案不在 → 紅；refresh 白箱：做好的映像開機後 p6 沒有 `images.*`、`.golden-files` 不含它們 | 把三個檔裝進 `payload-golden/` 的變體 → refresh 後 p6 多兩檔（FAIL） |
| T-C1 | §4.3 | `card-405.sh`：全對；換一個、少一個、多一個、tag 不符、截斷 `.gz`、分段順序錯、`other` channel、`REPAIR_P1`、`P6_PAYLOAD`、清單缺、檔名不合、`images.size` 非整數、缺 python3；失敗時沒有 `$OUT`；輸出行（rel／bench 不同、映像數照實） | 今天不收 `P6_IMAGES`：每個「有預載」的列 FAIL |
| T-C2 | §4.3 第 6 步 | 掛上做好的卡：`images/` 內容、模式、擁有者；`manifest.sha256` = 已簽清單；`ots.manifest` = golden；沒有其他設定檔 | 今天 p6 空 |
| T-C3 | §4.3 第 3 步 | 以 `SUDO_USER` 讀：root 檔的硬連結 → 失敗；FIFO → 逾時；`SUDO_USER=root` → 拒絕；gzip 炸彈 → 上限拒絕（測試座要給真的非 root 帳號，`env -i` 下 `SUDO_USER` 是空的） | root 直接 `cp` 的變體 → 硬連結內容進副本（FAIL） |
| T-C4 | §12 | TERM、INT、HUP、輸出接 `head -1`（PIPE）→ `$TMP`、子程序收掉、沒有 `$OUT`；`$TMP` 空間不足 → 拒絕 | 今天沒有 TERM trap |
| T-C5 | §4.3 第 5 步 | `P6_MB` 小於 P6_MIN → 拒絕；沒給 → 等於 P6_MIN；映像 > 28672 MiB → 拒絕 | 只算 tar 的規則 → FAIL |
| T-C6 | §4.3 第 5 步、§14 | WSL：27.3.1 靜態 dockerd，data-root 在 P6_MIN 大小的 ext4 → 載入成功；記每個 tar 秒數 | v2 規則的大小 → 失敗 |
| T-C7 | §15 bench | T 簽的 bench payload，清單畸形、`manifest.json` 超大 → 拒絕，root 沒寫出任何東西 | — |
| T-F1 | §4.4 | 假 `build-ab-image.sh` 記環境變數：Pi 4 有 `PAYLOAD`／`MANIFEST`／`EEPROM`／`RELVERIFY`／`P6_IMAGES`、沒有 `ROOTFS`／`P6_PAYLOAD`；缺 `EEPROM` → 拒絕；`bcm2710`＋`P6_IMAGES` → 拒絕；真的以 `sudo` 跑一次 | 今天：Pi 4 傳 `ROOTFS` → FAIL |
| T-F2 | §4.4 | 新格式不變式對做好的映像 | 今天跑舊的 |
| T-K1 | §15 | 發布 token：dispatch `ots-images.yml`、推 Batman → 403（真實一次） | 擁有者完整權限的 `gh` → 可以（說明 token 範圍確實比較小） |
| T-R1 | 真機 | 45d7（8 GB，32 GB 卡）：出貨韌體做卡、認領後三個映像載入、OTS 有回應、gateway 不 `exit 2`、記每個 tar 秒數與 `df` 峰值；變體：載入中斷電一次（看重試與 `<data-root>/tmp`）；第二次開機不再載入 | 今天的新格式卡沒有 OTS |

## 19. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 | 不改（節點沒有新狀態） |
| 階梯圖 `405-ladders.mmd` | L5、L7 加新段；**新 L8**（卡 → 節點第一次開機） |
| 威脅模型 `255-threat-model.md` | 新邊界 B17；新流程 F-card；新行為者 **X22**（GitHub 帳號或權杖被盜，與 X9 並列）；信任清單 §10 加 Actions／runner、Sigstore（稽核）、dockerd 靜態版；殘餘 S-c、R-a、postgis；R39 範圍；B14 不動 |
| 安全架構 | 不改（節點沒有新的控制） |
| `108-sbom-design-v9.md` | 不改正文；#108 ⑤ 的 `cve-collect.py` 加 `ots/` 讀者（本設計 §6、T-B1），在 #108 清單加一行 |
| `405-card-ots-prior-art.md` | 「Implications」段標成 v1 時的推論，加結構 ① 的說明 |
