# #405 A 組：新格式卡預載 OTS、OTS 映像的 CI 建置與釘選、`build-board --card-only` 走新格式 — 設計 v2

狀態：**草稿 v2（2026-12-18）**，送第二輪審查。v1：`405-card-ots-design-v1-history.md`；第一輪審查：`405-card-ots-reviews/review-v1-A.md`（APPROVE-WITH-CHANGES，3 個 design MAJOR）、`-B.md`（REJECT，9 個 design MAJOR）。上層：#405 清單三項（p6 預載、OTS 的 CI 建置與釘選、`build-board --card-only` 走新格式）；來源：#108 `108-sbom-design-v9.md` 的「選 A」把 OTS（D5、O2、O7）搬到 #405。

**擁有者的決定（2026-12-18，第一輪之後）**：信任根用**已簽的韌體**——三個映像 tar 的 SHA-256 經 PR 寫進 OTS 的 golden 設定，隨 `root.squashfs` 由 S 簽；燒卡工具以 root、離線，拿已驗過 S 的那份清單比對。那一組 tar 長期放在 **Batman-P 的 release**。GitHub 證明保留，只當稽核用，不是做卡的關卡。

**一句話**：OTS 的三個映像由 Batman 的 CI 用全部釘死的輸入建出；它們的雜湊經 PR 進 golden、隨韌體由 S 簽；燒卡工具驗過 S 之後，比對 `P6_IMAGES` 的 tar 是否正好是這份清單、tag 是否正好是這張卡要的，再放進 p6；firmware 的 `--card-only` 在 Pi 4 做新格式卡。**節點程式一行都不改。**

---

## 0. 第一輪之後的變更（逐條）

| 發現 | 處理 |
|---|---|
| A-F1 p6 大小只算 tar | §4.3：p6 ≥ tar ＋ 解開後的大小（CI 量、進 golden）＋ 保留空間；§9、§11 加「p6 還沒長大就認領」「p6 滿」兩列；p6 滿會讓 autocommit 的 canary 失敗、之後每次 OTA 試用都退版（`batman-autocommit:132`），所以是 fail-closed 的規則 |
| A-F2、B-F2 tar 和這張卡的版本沒綁 | 結構 ① 本身就綁：雜湊在這張卡的 golden 裡；另外比對每個 tar 的 `RepoTags` 正好等於這張卡 `ots.manifest` 的 `IMAGE` 集合（§4.3 第 5 步） |
| A-F3、B-F3 `gh` 跑在攻擊者的權限域 | 結構 ①：做卡不再用 `gh`、不連網；判斷全在 root（§4.3） |
| B-F1 信任根選錯、先前技術沒比較「雜湊進已簽 metadata」 | 擁有者選 ①；§3 加這一列 |
| B-F4 建置工具與 cache 沒釘 | §4.1：沿用 `release_sign.py` 的 `lint_workflows` 規則（`scripts/lib/release_sign.py:623-664`）加上本 workflow 的額外規則；原生 `ubuntu-24.04-arm`，不用 qemu；不用任何 cache |
| B-F5 SBOM 證明違反 #108 O1、O3 | 拿掉 SBOM 證明；SBOM 只在 artifact，`retention-days: 5`（§4.1） |
| B-F6 #108 搬來的殘餘沒落地 | §16 逐條：S-b、S-c、S-e、S-f、R-a |
| B-F7 OTS 版本字串的讀者沒測 | §6 加一列；CI 讀者測試讀 `importlib.metadata.version` 等於 `GATEWAY_OTS_VERSION`（§4.1） |
| B-F8 root 解開不可信的 golden 資料夾 | 卡上只放 golden 的**一個檔**（`ots.manifest`），其他交給節點既有的刷新（A-F5）；`P6_IMAGES` 只在 S 驗過時（rel、bench）允許 |
| B-F9 威脅模型 | §15、§19：B14 不動；新邊界 B17（外部套件庫與 CI 平台 → 我們的 CI）、新流程 F-card、新行為者（GitHub 帳號或權杖被盜）；R39 在 ① 之下成立 |
| A-F4 root 打開使用者給的路徑（硬連結、FIFO） | §4.3 第 2 步：以 `SUDO_USER` 身分讀、root 只寫自己的副本 |
| A-F5 卡上只放 manifest | 採用（同 B-F8） |
| A-F9 §11 少的列 | 補：8 GB 以下的 Pi 4、永久佔用、OTA 換 OTS 版本 |
| A-F6、F7（`gh`） | 結構 ① 之後不適用 |
| A-F8 `RELVERIFY` 來源 | §4.4：build-board 先以樹的擁有者身分建主機版 `batman-relverify`，再傳給 root |
| A-F10、B-F10 CI 讀者是測試替身 | §4.1 讀者測試在原生 arm64；§14 寫明假設「runner 的 docker 存的 tar，節點的 dockerd 27.3.1 載得進去」，真機 T-R1 是唯一的證據，每換一次 runner 映像要重跑 |
| A-F11、B-F11、B-F12–F15 | 進 §0a（實作細節清單），或在正文改掉（保存天數一個值、行號、不一致處） |

### 0a. 實作細節（第一輪歸為實作細節，進實作 PR 的清單，各附測試）

- `REPAIR_P1=1` 加 `P6_IMAGES` → 拒絕（A-F11）。測試：T-C1 一列。
- 所有 `P6_IMAGES` 檢查都在 EEPROM 檢查之後、`truncate "$OUT"` 之前；寫到 `$OUT.part`，成功才改名（A-F11、B-F14）。測試：失敗 → 沒有 `$OUT`。
- 引用行號照實改（A-F11、B-F15）；`P6_PAYLOAD` 給新格式 → 拒絕（B-F15）。測試：T-C1 一列。
- J-11 用 peeled tag（`^{}`）；上游移動 tag 時 CI 永遠紅，這是 fail-closed（B-F15）。測試：T-O1 一列。
- 降版：舊版 `card405.sh` 會默默忽略 `P6_IMAGES`、做出空的 p6；新版做卡完成時印 `P6: <n> images preloaded, verified against <golden 路徑>`，沒有這行就是沒預載（B-F15）。測試：T-C1 的輸出比對。
- WSL 上的空間：副本、`$OUT.part`、`.gz` 同時存在；`set -e` 遇到 ENOSPC 走 cleanup（A-F11）。測試：T-C4。

---

## 1. 問題（現況，2026-12-18 讀程式碼）

1. **新格式卡不預載 OTS（#159 的回歸）**：舊格式用 `P6_PAYLOAD` 把一個照 p6 排好的資料夾整個放進 p6（`scripts/build-ab-image.sh:225-235`）；新格式的 `scripts/lib/card405.sh:170` 只 `mkfs.ext4` 一個空的 p6。
2. **OTS 映像沒有釘死、由人在 WSL 建**：`deploy/ots/Dockerfile:15` 沒有 digest、`:19` apt 浮動、`:29` `pip install git+…`（建置期依賴浮動，#108 審查 L F-4）；`deploy/ots/profile.yaml:89`、`:112`、`:117` 三個映像只用 tag。
3. **燒卡時沒驗映像**：`P6_PAYLOAD` 裡是什麼就放什麼；節點的 firstload 只比對同一張卡上的 `manifest.sha256`（`batman-ots-firstload:131-143`）。
4. **`build-board --card-only` 在 Pi 4 做不出卡**：第 9 步只傳舊變數、跑舊不變式（firmware `scripts/build-board.sh:256-263`），而 `build-ab-image.sh:130-134` 對 #405 映像拒絕。

## 2. 影響

- 現場：新做的 Pi 4 卡沒有 TAK 伺服器。
- 供應鏈：OTS 映像的內容取決於建的那一天上游給了什麼；沒有 SBOM 可對 CVE（#73 第 4 關）。
- 燒卡：卡裡的容器映像沒有任何機器檢查能說「這就是這版韌體要的那一組」。

## 3. 先前技術（Prior art）

調查原文：`405-card-ots-prior-art.md`（每條附網址、✅／⚠️）；證明與 SBOM 沿用 #108 的 `108-prior-art.md` §E、§F。**兩份調查都沒有遇到專利文件**（no patent documents met）；本設計用的都是公開標準與開源工具。

| 主題 | 既有做法 | 本設計採用 | 不同處與理由 |
|---|---|---|---|
| 做卡時預載容器 | balena `preload`：在 PC 上放進資料分割區、放大它（https://github.com/balena-io-modules/balena-preload/blob/master/src/preload.py ）；Foundries：`/var/sota/…`（https://docs.foundries.io/95/user-guide/containers-and-docker/container-preloading.html ）；Mender、Yocto `container-import`：帶 tar、裝置上載入 | 資料分割區（p6）放 `docker save` 的 tar；節點第一次開機 `docker load`（既有 firstload） | 不在 PC 上跑 dockerd（燒卡電腦是 WSL；A/B 的 rootfs 不放容器）；節點端載入流程（#159、#216）已審過、真機跑過 |
| **要預載什麼、雜湊多少，寫在哪** | Torizon：digest 寫在 `*.lock.yml`、隨簽過的 TUF metadata；Foundries：`APP_SHORTLIST` 綁 TUF target；**Ubuntu Core：`snap-revision` 的雜湊在簽過的 assertion 裡，裝置第一次開機驗**（https://documentation.ubuntu.com/core/reference/assertions/snap-revision/ ）；balena：不驗 | **雜湊寫進系統自己已簽的發版內容**：OTS 的 golden 裡加 `images.sha256`，隨 `root.squashfs` 由 S 簽（擁有者 2026-12-18 選 ①） | v1 用 GitHub 證明當主關卡，信任根變成 GitHub 帳號；① 沿用韌體已有的離線簽章鏈。節點端驗這份清單（Ubuntu Core 那樣）本版不做，但清單已在已簽的 rootfs 裡，之後要做不必改信任根（§16） |
| Python 依賴釘選 | pip 雜湊模式不收 VCS 網址；建置隔離下建置期依賴不驗雜湊（pypa/pip#12942：https://github.com/pypa/pip/issues/12942 ），做法是先裝好帶雜湊的建置依賴、`--no-build-isolation`（https://pip.pypa.io/en/stable/topics/secure-installs/ ） | 兩段：帶雜湊的建置環境 → `pip wheel --no-deps --no-build-isolation` → 最終安裝全部帶雜湊 | 禁止 `--no-require-hashes` |
| apt 釘選 | deb822 `Snapshot:`／`apt --snapshot`（https://manpages.debian.org/trixie/apt/sources.list.5.en.html ）；repro-sources-list.sh | 釘一個快照時間點 | 用哪一種看釘的基底版本（實作時查 `/etc/os-release`） |
| 基底與可重現 | 基底用 digest（https://docs.docker.com/build/building/best-practices/ ）；`SOURCE_DATE_EPOCH`＋`rewrite-timestamp=true`（https://github.com/moby/buildkit/blob/master/docs/build-repro.md ） | 照做 | **不宣稱可重現**：同一個 commit 重建一次，tar 的雜湊可能不同（`docker save` 輸出不保證相同，⚠️）；重建就是新的雜湊、要新的 PR 與新版韌體 |
| 工作流程的釘選 | 本專案 #108：`lint_workflows`（`uses:` 釘 40 hex、不還原 cache、不 `continue-on-error`、不 curl／wget；`scripts/lib/release_sign.py:623-664`） | 沿用，加本 workflow 的規則 | — |
| 證明（稽核用） | GitHub artifact attestation（SLSA Build L2）、公開 repo 用 Sigstore Public Good（https://docs.github.com/en/actions/concepts/security/artifact-attestations ）；`gh attestation verify`（https://cli.github.com/manual/gh_attestation_verify ） | CI 照樣證明 tar；發布腳本（§4.2）在上傳前驗一次，留紀錄 | 不在燒卡時驗；不做 SBOM 證明（#108 O3） |

採用的結構：**balena／Foundries 的「做卡時放進資料分割區」＋ Mender 的「帶 tar、裝置上載入」＋ Torizon／Foundries／Ubuntu Core 的「預載清單在系統已簽的發版內容裡」**。

## 4. 設計

### 4.0 流程總覽

```
(1) PR 改 deploy/ots/ 的釘選 → (2) ots-images.yml 在 main 建三個 tar（+ SBOM、證明）
→ (3) 發布腳本：下載 artifact、驗證明、gzip（必要時切段）、上傳 Batman-P release、印出雜湊與大小
→ (4) PR：deploy/ots/images.sha256、images.size 寫入（審查者比對 run 編號與 release）
→ (5) 韌體建置：golden 帶著這兩個檔，S 簽 root.squashfs
→ (6) 做卡：P6_IMAGES = 從 Batman-P release 下載的那一組；card405 驗 S、比對、放進 p6
→ (7) 節點：既有 firstload（認領、valid 之後載入）
```

### 4.1 OTS 映像在 CI 建（`.github/workflows/ots-images.yml`，Batman）

**釘選（每個值只有一個寫入者，都在 `deploy/ots/`、經 PR 改）**
- `profile.yaml` 每個映像加 `digest:`（postgis、rabbitmq）；CI 檢查拉下來的映像 config 的版本等於 `ref` 的 tag。
- `Dockerfile`：`FROM python:3.13@sha256:…`；apt 用一個快照時間點；OTS 分兩段（`build-requirements.lock` 帶雜湊的建置環境 → 從 `git checkout <SHA>` 的完整 clone（帶 tag）`pip wheel --no-deps --no-build-isolation` → 最終 `requirements.lock` 每一行帶雜湊、OTS wheel 以本地檔加雜湊列入，`pip install --require-hashes`）；CI 檢查每一行都有 `--hash`、沒有 `--no-require-hashes`；J-11：lock 記的 OTS commit 等於上游 `v<版本>^{}`。
- `ots.manifest` 不改（用 tag）。

**工作流程規則（`ots-images.yml` 自己在 PR 與 main 上檢查，也是 T-O4）**
- 觸發：`push`、`pull_request`（只建、不證明）與 `workflow_dispatch`；**沒有 `inputs`**（版本只從 repo 來）。
- `uses:` 全部釘 40 hex；不用 `actions/cache`、不用 buildx 的 gha cache（`--no-cache`）；沒有 `continue-on-error`；不用 curl／wget 抓檔（pip、apt、docker 照釘選抓）。共用 `release_sign.py` 的 `lint_workflows` 規則（新增一個入口讀這個 workflow），加上「沒有 inputs」「沒有 cache」兩條。
- runner：`ubuntu-24.04-arm`（repo 已在用，`.github/workflows/ci.yml:429`），原生建 arm64，不用 qemu 與 binfmt 映像；buildx 的 builder 映像以 digest 指定；syft、grype 以版本＋SHA-256 下載驗證（沿用 #108 的做法）。runner 映像版本與 docker 版本寫進 run 的摘要。

**建置工作**（`contents: read`，沒有 `id-token`）
1. postgis、rabbitmq：照 digest 拉、`docker tag` 回 `ref`、`docker save`。
2. OTS：照釘選建，`--output type=docker`（`build-arm64.sh` 記的 Docker 29 問題）。
3. `images/`：三個 tar ＋ `manifest.sha256`（`sha256sum *.tar`）＋ `size`（三個映像 `docker image inspect -f '{{.Size}}'` 的總和，位元組）。
4. SBOM（syft）與 grype 報告：只進 artifact。
5. 讀者測試（在原生 arm64 上）：
   - `docker load` 每個 tar；對 `ots.manifest` 每個 `IMAGE` 跑 `inspect`；
   - 每個 tar 的 `RepoTags`（讀 `manifest.json`）正好等於 `ots.manifest` 的 `IMAGE` 集合；
   - OTS 版本字串：`docker run --rm <ots> python -c 'import importlib.metadata as m;print(m.version("opentakserver"))'` 等於 `profile.yaml` 的 `GATEWAY_OTS_VERSION`（B-F7；讀者是 gateway 的 `check_ots_version`，`deploy/ots/gateway/batman_eud_gateway/app.py:317-327`）；
   - firstload 的載入段：照 `tests/prov-p2/firstload-gate-255.sh:18-19` 的做法（`sed` 改路徑、跑真的檔），在 `busybox sh` 下對這組 tar 與 `manifest.sha256` 跑，`docker` 用替身；抽取失敗就 FAIL。
6. artifact `ots-images-<run>`：`images/`；SBOM 與報告另一個 artifact，`retention-days: 5`（#108 O1）。

**證明工作**：只在 `refs/heads/main` 的 `workflow_dispatch`，對 artifact 裡的三個 tar 與 `manifest.sha256` 本身做 build provenance（SLSA L2）。不證明 SBOM（#108 O3）。

### 4.2 發布一組映像（`scripts/ots-images-publish.sh`，擁有者或代理在燒卡電腦上跑，一般使用者）

1. `gh run download <run>` 取 `images/`；`gh attestation verify` 每個 tar 與 `manifest.sha256`（`--repo`、`--signer-workflow …/ots-images.yml`、`--source-ref refs/heads/main`、`--deny-self-hosted-runners`）；不過就停。這是稽核步驟：結果寫進 release 的說明（run 編號、commit、時間）。
2. 每個 tar 各自 `gzip -n -9`；超過 1.9 GiB 的檔切成 `.partNN`（GitHub release 單一檔上限 2 GiB ⚠️ 實作前確認；OTS 映像解開後 3.37 GB，tar 大小實作時量）。
3. `gh release create ots-<OTS 版本>-run<run> --repo winson3QQ/Batman-P`，上傳所有檔，加上 `manifest.sha256` 與 `size`。
4. 印出 `images.sha256`（= `manifest.sha256` 的內容）與 `images.size`，給下一步的 PR。

這一步產生的東西都不是信任根：之後真正比對的，是 PR 進 golden、隨韌體簽過的那份雜湊。

### 4.3 燒卡（`scripts/lib/card405.sh`，新參數 `P6_IMAGES`）

`P6_IMAGES=<一個資料夾>`，選填；不給就和今天一樣，p6 是空的。裡面放從 Batman-P release 下載的那一組（`.tar.gz` 或 `.tar.gz.partNN`）。

1. **只在 S 驗過時允許**：`TRUST` 是 rel（釘的 release root）或 bench（測試根 T），`other`／`UNVERIFIED` → 拒絕（B-F8）。`REPAIR_P1=1` → 拒絕。`P6_PAYLOAD` 有值 → 拒絕（新格式不收）。
2. **讀這張卡要的清單**（已驗 S 的 `root.squashfs`，用 `card_wbox_check` 同一種做法逐檔解出，不解資料夾）：
   - `usr/share/batman/payload-golden/opentakserver/images.sha256`、`images.size`、`ots.manifest`；任何一個缺或格式不對 → 拒絕（這版韌體不支援預載）。
   - 從 `ots.manifest` 取不重複的 `IMAGE` 行，當作預期的 tag 集合。
3. **取得 tar**：`SUDO_USER` 必須有值；以 `sudo -u "$SUDO_USER"` 讀來源（root 不打開使用者給的路徑：硬連結、FIFO、符號連結都由使用者自己的權限去開，A-F4），串流進 `gunzip`、寫到 **root 自己**的暫存資料夾（`$TMP` 之下，0700）。分段的檔照 `partNN` 順序接起來。每個 tar 讀取設上限（`images.size` 的兩倍）與逾時。
4. **比對**（全部在 root 的副本上）：
   - tar 的集合與 `images.sha256` 的行數、檔名完全相同；每個 SHA-256 相等；
   - 每個 tar 的 `manifest.json`（`tar -xOf`，大小上限、JSON 解析失敗即拒絕）的 `RepoTags` 聯集正好等於預期的 tag 集合，每個 tar 至少對到一個；
   - 任何不符 → 拒絕，`$OUT` 不會出現。
5. **p6 大小**：`P6_MB` 至少 `tar 總大小 + images.size + 2 GiB`（2 GiB 保留給 log、state、crash、canary 與 docker 的暫存；autocommit 的 canary 在 p6 剩不到 16 MiB 時失敗，`batman-autocommit:132`）；沒給就用這個值，給了而不夠就拒絕。
6. **寫入 p6**：`images/` 放三個 tar 與 `manifest.sha256`（內容 = 已簽的 `images.sha256`）；`apps/opentakserver/ots.manifest` 從已簽的 golden 複製，模式 0644、擁有者 root（明確設定）。**其他設定不放**：節點每次開機的 `refresh_payload_config` 看到已有 `*.manifest` 就把 golden 的其他檔補齊（`95-batman-storage:510-530`；A-F5），設定只有一個寫入者。
7. 做完印 `P6: 3 images preloaded, verified against payload-golden/opentakserver/images.sha256 (signed with the image)`。

**旁路**：沒有。bench 也走同一條比對（bench 韌體的 golden 一樣有雜湊）；要測別組映像，就建一版 golden 指向那組的 bench 韌體。

### 4.4 `build-board.sh --card-only` 在 Pi 4 走新格式（firmware）

- 建置時（非 root，第 7 步之前）：以樹的擁有者身分 `go build` 主機版 `batman-relverify`（`feeds/batman/feed/batman-prov/src/cmd/batman-relverify`），放在 `logs/` 旁的 build 輸出；`--card-only`（root）把它當 `RELVERIFY` 傳下去（A-F8：sudo 的 `secure_path` 通常找不到 `go`）。
- 第 9 步 Pi 4：傳 `PAYLOAD`、`MANIFEST`、`EEPROM="${EEPROM:?…}"`（必填，沒有預設）、`RELVERIFY`、`P6_IMAGES`（照傳）；不傳 `ROOTFS`／`BOOTDIR`／`P6_PAYLOAD`。跑完用新格式卡的不變式（N1–N6，同 `tests/405/gpt-card-405.sh` 的判準，改成可對映像檔跑）。
- `bcm2710`：不變。

## 5. 擁有權

| 資源 | 唯一寫入者 | 讀者（唯讀） |
|---|---|---|
| `deploy/ots/` 的釘選、lock、`images.sha256`、`images.size` | 開發者經 PR | `ots-images.yml`；韌體建置（裝進 golden）；`card405.sh`（從已簽的 rootfs 讀） |
| CI artifact、SBOM | `ots-images.yml` 建置工作 | 發布腳本；#108 報告 |
| Actions cache | 其他 workflow 會寫（`app-tests.yml:49`、`release-scan.yml:17`） | **本 workflow 不讀**（lint 檢查） |
| 證明 | `ots-images.yml` 證明工作 | 發布腳本（稽核） |
| Batman-P release `ots-*` | 發布腳本（擁有者的帳號） | 擁有者下載給 `P6_IMAGES` |
| root 的副本（`$TMP` 之下） | `card405.sh` | `card405.sh` |
| 卡上 p6 的 `apps/opentakserver/ots.manifest`、`images/` | `card405.sh`（做卡時） | 節點：95（刷新其他檔）、firstload（載入、移動 tar）、payload-run |

## 6. 契約

| 介面 | 寫者 / 讀者 | 格式與何時有效 | 缺、舊、格式錯 | 誰寫得到 | 對面讀者的測試 |
|---|---|---|---|---|---|
| golden `images.sha256` | PR → 韌體 / `card405.sh` | `sha256sum` 格式、只有檔名；隨 S | 缺或格式錯 → 不能預載（拒絕） | 有 repo 寫權並通過審查的人；最後由離線的 S 簽 | `card-405.sh` 新列 |
| golden `images.size` | PR → 韌體 / `card405.sh` | 一個十進位整數（位元組） | 缺或格式錯 → 拒絕 | 同上 | 同上 |
| `ots.manifest` 的 `IMAGE` 集合 | PR / `card405.sh`、`payload-run` | 既有格式 | 和 tar 的 `RepoTags` 不同 → 拒絕 | 同上 | `card-405.sh`（tag 不符）；CI 讀者測試 |
| tar 的 `RepoTags`（`manifest.json`） | CI / `card405.sh`、節點 dockerd、`payload-run` | docker-archive | 讀不到或不符 → 拒絕 | CI | 同上；真機 T-R1（節點 dockerd 27.3.1） |
| OTS 版本字串 | CI（wheel 建法）/ gateway `check_ots_version` | 等於 `GATEWAY_OTS_VERSION` | 不等 → gateway `exit 2`（`app.py:325-327`）→ CI 讀者測試擋 | CI | CI 讀者測試（T-O5）；負對照：淺 clone |
| p6 `images/manifest.sha256` | `card405.sh` / firstload | 等於已簽的 `images.sha256` | firstload 既有行為 | — | 掛上做好的卡比對（T-C2） |
| p6 `ots.manifest` | `card405.sh` / 95 刷新、payload-run | 等於 golden；0644 root | 95 每次開機照 golden 刷新內容（`95-batman-storage:515`） | — | T-C2 比內容、模式、擁有者 |
| `P6_IMAGES` | 擁有者 / `card405.sh` | 一個資料夾 | 缺檔、多檔、壞壓縮 → 拒絕 | 燒卡電腦上的一般使用者 | `card-405.sh` 新列 |
| `EEPROM`（`--card-only`） | 操作員 / `card405.sh` | `<timestamp> <sha256>` | 缺 → firmware 拒絕 | 操作員 | T-F1 |

## 7. 指令 × 欄位

| 指令 | `deploy/ots/` | artifact | 證明 | Batman-P release | 卡 p6 `images/` | 卡 p6 `ots.manifest` |
|---|---|---|---|---|---|---|
| PR 合併 | 寫 | — | — | — | — | — |
| `ots-images.yml`（push／PR） | 讀 | 寫 | — | — | — | — |
| `ots-images.yml`（main dispatch） | 讀 | 寫 | 寫 | — | — | — |
| 發布腳本 | — | 讀 | 讀 | 寫 | — | — |
| `card405.sh` 無 `P6_IMAGES` | — | — | — | — | 不建 | 不建 |
| `card405.sh` `P6_IMAGES` | 讀（已簽的副本） | — | — | 讀（擁有者下載的） | 寫 | 寫 |
| `card405.sh` `REPAIR_P1=1` | — | — | — | — | 不碰 | 不碰 |

秘密：都沒有（映像公開；SBOM 依 O1 只在 5 天的 artifact）。網路：只有 CI 與發布腳本；做卡不連網。可還原：卡可以重做；release 可以重新發布（新雜湊要新的韌體）。

## 8. 功能 × 功能

| 功能 A | 功能 B | 交互 | 規則 |
|---|---|---|---|
| p6 預載 | p6 第一次開機長大（95 1b） | 長大可能延到下次開機或失敗（`95-batman-storage:275-284`） | p6 一開始就夠大（§4.3 第 5 步），不靠長大 |
| p6 預載 | 閘門（payload 只在 `valid`） | 未認領不載入；認領時 helper 直接跑 firstload（`batman-provhelper/applynode.go:451-458`） | 不變 |
| p6 預載 | golden 刷新（95） | 卡上只有 `ots.manifest`，刷新補齊其他檔 | §4.3 第 6 步 |
| p6 預載 | autocommit 的 canary | p6 剩不到 16 MiB → canary 失敗 → OTA 試用退版（`batman-autocommit:132`） | 保留 2 GiB |
| p6 預載 | OTA 換到另一個 OTS 版本 | 新 golden 的 tag 不同，p6 上沒有那組映像 → OTS 不起來，直到新映像到位；autocommit 不看 payload 健康（`batman-autocommit:12-15`），不會因此退版 | §16：映像怎麼跟著 OTA 到現場另案 |
| p6 預載 | Pi 4 記憶體小於 7000 MB | `payload-run` 拒絕起 OTS（`payload-run:397-409`），但映像照樣載入、佔 p6 | `P6_IMAGES` 只給 8 GB 的節點；做卡時印出提醒（工具不知道板子的記憶體） |
| p6 預載 | 恢復原廠（#255 ⑦） | 由 ⑦ 決定 | §16 |
| `--card-only` | `REPAIR_P1=1` | 修卡不碰 p6 | 加 `P6_IMAGES` → 拒絕 |

## 9. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 安裝 / 第一次開機（新卡） | p6 空 | p6 有 tar 與 `ots.manifest`；95 補齊設定；認領、`valid` 後 firstload 載入、guardian 起 | 真機 T-R1 |
| 第一次開機時 p6 沒長大（95 1b 的 exit 1 或 fail-open）就認領 | — | p6 本來就放得下兩份加保留空間，載入照常 | T-C5（做卡的大小規則）＋真機 T-R1 的變體（不長大） |
| 一般開機 / 啟動 | — | tar 都在 `loaded/`，firstload 不動作 | T-R1 第二次開機 |
| 停止 / 關機、重開 | — | 載入中途被打斷：下次開機重試（firstload 既有） | 既有（#216） |
| 升級（OTA） | 不碰 p6 | 不碰 p6；95 照新 golden 刷設定；換了 OTS 版本 → OTS 不起來、不退版（§8） | §16 |
| 降版 | 同上 | 降回沒有本設計的韌體：p6 上已載入的映像照用；舊版 `card405.sh` 會忽略 `P6_IMAGES`（§0a 的輸出行可分辨） | §0a |
| 當機 / 當機迴圈 | — | firstload 失敗計數與隔離（既有） | 既有 |
| 斷電 | 做卡途中（電腦） | 寫 `$OUT.part`，成功才改名；暫存在 `$TMP` 之下（`trap`） | T-C4 |
| 依賴重啟 | — | 做卡不再依賴網路；CI 上游不可用 → 建置失敗，舊的那組照用 | — |
| 依賴活著但不服務 | — | Batman-P release 下載不完整 → 比對失敗、拒絕 | T-C1（截斷的 `.gz`） |
| 各平台 | Pi 4 | Pi 4；Pi 3 不做 | T-F1 的 bcm2710 列 |

## 10. 機制狀態機與閉環檢查

沒有新的**狀態**：節點上沒有新的儲存值；firstload 的狀態（`images/`、`loaded/`、`failed/`、失敗計數、每次開機的閂）不變（`batman-ots-firstload:131-159`）。CI、發布、做卡都是步驟（流程圖在 `405-card-ots-flow.mmd`）。

| 會留下來的值 | 在哪 | 存活 | 寫者 |
|---|---|---|---|
| `images.sha256`、`images.size` | repo → 每一版韌體的 rootfs | 隨韌體 | PR |
| Batman-P release | GitHub（私有） | 擁有者刪除前 | 發布腳本 |
| 證明 | GitHub＋Sigstore | 永久 | CI |
| artifact | GitHub Actions | `images/` 照 repo 預設；SBOM 5 天 | CI |
| 卡上 p6 | 卡 | 到節點載入 | `card405.sh` |

循環：沒有新的。firstload 的重試上限（`FAILCAP=3`）不變。死路：tar 全被隔離 → OTS 不起來；出口是重做卡。p6 滿這個死路（A-F1）由 §4.3 第 5 步避免。

## 11. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段時間做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 卡上有 tar、未認領 | firstload | 閘門擋住（`gate.sh:92-105`） | 認領畫面 | 認領 | T-R1 |
| 有 tar、`valid`、載入中（約 2.5 分鐘） | autocommit | 閂存在 → 容忍（#216 R2） | — | 載入完 | 既有 |
| 有 tar、載入中 | guardian | 被 firstload 停著 | OTS 還沒起 | 載入完或隔離 | 既有 |
| 映像都在 p6（永久） | 95、canary、log | p6 少了 tar＋映像的空間；保留 2 GiB 給其他 | `df` | 不結束（tar 留在 `loaded/`，#216 F2） | T-C5 的大小規則 |
| Pi 4 小於 7000 MB | payload-run | 每次拒絕起 OTS（`payload-run:397-409`） | guardian 的錯誤、`halow-status` payload 行 | 不結束 | 既有（記憶體閘門） |
| OTA 到另一個 OTS 版本、映像未到 | payload-run、guardian | 找不到 tag，OTS 不起來 | 同上 | 新映像到位（另案） | §16 |

## 12. 中斷表

| 在哪一步之後 | 中斷（INT、TERM、斷電、磁碟滿）留下什麼 | 下一次 |
|---|---|---|
| 讀 golden | `$TMP` 裡的幾個小檔（`trap cleanup EXIT`；加 `trap 'exit 143' TERM`、`trap 'exit 130' INT` 讓 EXIT trap 一定跑，T-C4 實測） | 從頭 |
| 解壓到副本 | 部分的 tar 在 `$TMP`；`sudo -u` 的讀取子程序（同一行程群組，INT 一起收；TERM 時 cleanup 依記下的 pid 收） | 從頭 |
| 比對 | 同上 | 從頭 |
| 寫 `$OUT.part` | 半個 `.part`（cleanup 刪；斷電留下，名字看得出不完整） | 從頭；`$OUT` 從不出現半個 |

CI 中斷：沒有完整的 `images/` 就沒有證明（證明工作依賴建置成功）。發布中斷：release 可能只有部分檔；做卡時比對會拒絕；重跑發布腳本（release 名字含 run 編號，先刪再建）。

## 13. 跨元件對話（階梯圖）

基準 `405-ladders.mmd`：L5（CI → 擁有者的電腦）加 `ots-images.yml` 與發布；L7（操作員 → 燒卡工具）加 `P6_IMAGES` 的比對；新 L8 參照卡 → 節點第一次開機（#159、#216 既有）。新段畫在 `405-card-ots-flow.mmd`（v2 已改成結構 ①）。

L7 的新段：操作員給 `P6_IMAGES` → `card405.sh`（root）驗 S → 從已簽的 rootfs 讀清單與 tag → 以 `SUDO_USER` 讀來源、root 寫副本 → 比對雜湊與 tag → 寫 p6。沒有網路、沒有第二個元件可以回答；「對方不回應」的情況只剩讀來源卡住（逾時 → 拒絕）。惡意但格式正確的輸入：別組有效的 tar（雜湊不在清單 → 拒絕）、tag 被改過的 tar（雜湊就不同 → 拒絕）、巨大或無限的 `.gz`（讀取上限 → 拒絕）。結束時：擁有者相信「卡上的映像正是這版韌體簽過的那一組」＝實際。

信任邊界：B17（新：外部套件庫、registry、GitHub Actions、Sigstore → 我們的 CI）；B9（燒卡工具）；B8（讀卡的人）；B14 不動（OTA 鏈）。

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| 新格式卡的 p6 是空的 | `scripts/lib/card405.sh:170` |
| card405 以 root 驗 S、釘 release root | `scripts/lib/card405.sh:80-97`、`:85-90` |
| 在 S 驗過之前只逐檔讀 rootfs | `scripts/lib/card405.sh:66-67`；`scripts/lib/wbox-stamp.sh:16` |
| 節點只刷新已有 manifest 的 tenant，比內容不比模式 | `feed/batman-provision/files/etc/uci-defaults/95-batman-storage:510`、`:515` |
| p6 長大可能延後或失敗 | `95-batman-storage:275-284` |
| docker 的 data-root 在 p6 | `feed/batman-payload-host/files/etc/uci-defaults/99-batman-payload-docker:2-9` |
| 認領時 helper 直接跑 firstload | `feed/batman-prov/src/cmd/batman-provhelper/applynode.go:451-458` |
| firstload 比對、載入、移動、隔離 | `feed/batman-payload-host/files/etc/init.d/batman-ots-firstload:131-159`、`:42-43` |
| payload 只在 `valid` | `feed/batman-provision/files/usr/lib/batman/gate.sh:20`、`:42`、`:92` |
| `payload-run` 不 pull、照 tag 起、記憶體門檻 | `feed/batman-provision/files/usr/bin/payload-run:49-50`、`:305`、`:397-409` |
| autocommit 不看 payload 健康；canary 在 p6 將滿時失敗 | `feed/batman-provision/files/usr/bin/batman-autocommit:12-15`、`:132` |
| gateway 檢查 OTS 版本 | `deploy/ots/gateway/batman_eud_gateway/app.py:317-327` |
| repo 已用原生 arm64 runner | `.github/workflows/ci.yml:429` |
| `lint_workflows` 的規則 | `scripts/lib/release_sign.py:623-664` |
| 節點 dockerd 版本 | `feeds/packages/utils/dockerd/Makefile`：`PKG_VERSION:=27.3.1`（WSL 的 firmware 樹，2026-12-18 讀） |
| runner 的 docker 存的 tar，節點的 dockerd 27.3.1 載得進去 | ⚠️ 未證：以前 WSL Docker 建的 OTS tar 在 manet01 上載入、起過（`deploy/ots/profile.yaml:64`）；本版以真機 T-R1 為證，每換一次 runner 映像要重跑 |
| GitHub release 單一檔上限 2 GiB | ⚠️ 實作前確認 |
| OTS 映像大小 | WSL 的 `docker image ls`：`batman/ots:1.7.13-arm64` 3.37 GB、postgis 964 MB、rabbitmq 406 MB（2026-12-18）；tar 大小實作時量 |

## 15. 安全

- **資產**：節點上的 OTS 容器（處理隊員的位置與訊息）；燒卡電腦的 root。
- **行為者與結果**：
  - 上游被入侵（PyPI、Debian、Docker Hub、OTS repo）：釘選讓 CI 只建審查過的內容；不符就建置失敗。
  - CI 平台或我們的 workflow 被入侵（R-a，B17）：可以產出內容有問題的 tar；但它的雜湊要經 PR 進 golden、由離線的 S 簽進韌體，才會被任何一張卡接受。殘餘：審查者看不出 tar 內容的問題（§16）。
  - GitHub 帳號或權杖被盜（新行為者）：可以合併 PR、發布 release、產生證明；但沒有 S 的簽章就做不出被接受的卡（S 的金鑰離線，#555）。
  - 燒卡電腦上的一般使用者：換 `P6_IMAGES` 的檔 → 雜湊不符；硬連結或 FIFO → 由使用者自己的權限去開（A-F4）；同一個 uid 的惡意程式改 `sudo` 別名拿到 root → **不在範圍內**（那已經是燒卡電腦被完整接管）。
  - 讀卡的人（B8）：節點第一次開機前換 p6 的 tar 與 `manifest.sha256` → 節點只比對同一張卡上的清單，**擋不住**（S-c）；但已簽的清單在 rootfs 的 golden 裡，之後節點端要驗不必改信任根（§16）。
  - 我們自己的錯：釘了壞版本（S-e）→ CI 的讀者測試與真機 T-R1；給錯板子的 EEPROM → `card405.sh` 既有檢查。
- **攻擊面**：新輸入 `P6_IMAGES`（資料夾）；`card405.sh` 解析的不可信內容：`.gz`（大小上限）、tar 的 `manifest.json`（大小上限、解析失敗即拒絕）。root 不打開使用者給的路徑。
- **權限**：`card405.sh` 以 root（既有）；網路工具不在做卡路徑上。
- **秘密**：沒有新的；發布腳本用擁有者的 `gh` 登入，不寫進任何檔。
- **失敗方式**：一律拒絕；沒有旁路。
- **負向測試**（`tests/405/card-405.sh` 新列，T-C1、T-C7）：一個 tar 換成別組 → 拒絕；tag 改過 → 拒絕；少一個、多一個 → 拒絕；截斷的 `.gz` → 拒絕；`other` channel 加 `P6_IMAGES` → 拒絕；`P6_IMAGES` 裡是一個 root 擁有的檔的硬連結 → 讀取被拒、副本裡沒有那個內容；golden 缺 `images.sha256` → 拒絕。
- 威脅模型：R39（客戶能驗證自己跑的是什麼）在 ① 之下成立：映像的雜湊在已簽的 rootfs 裡、可對。

### DFD 與信任邊界

| 元素 | 邊界 | 流程 | 本設計 |
|---|---|---|---|
| 上游 → CI | **B17（新）** | F-card（新：做卡時放進 p6 的內容，從上游到卡） | 釘選、workflow lint |
| CI → Batman-P release → 燒卡電腦 | B17 | F-card | 發布腳本；不是信任根 |
| PR → golden → 韌體（S 簽） | B14 的上游段（既有的發版鏈，L5） | F14 | 雜湊進 golden |
| 燒卡電腦 → 卡 | B9 | F-card | 比對已簽的清單 |
| 卡 → 節點（p6） | B8 | — | 不變（S-c） |

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| CI 建置（B17） | 冒充上游 → digest、雜湊擋 | 上游換內容 → 建置失敗；惡意 PR → 沒有證明、也進不了 golden（要審查＋S） | run 紀錄 | SBOM 只在 5 天的 artifact（O1） | 上游不可用 → 舊的那組照用 | 建置工作只有 `contents: read`；不讀 cache |
| 發布（B17） | 假的 release → 不是信任根，做卡時比對已簽的清單 | 同左 | release 說明記 run、commit、證明結果 | 映像公開 | GitHub 不可用 → 用已下載的那組 | 擁有者的 `gh`，權限照帳號 |
| `card405.sh`（B9） | 別組 tar → 雜湊不在已簽清單 | 驗證後換檔 → 用 root 的副本 | 印出比對了哪份清單 | — | 壞壓縮、巨大輸入 → 上限、拒絕 | root 不打開使用者的路徑；不跑網路工具 |
| 卡上的 p6（B8） | 讀卡的人換 tar → 不擋（S-c） | 同左 | — | 映像公開 | 壞 tar → firstload 隔離 | 容器以非 root 跑（`profile.yaml:19`） |

## 16. 殘餘與不在本設計（從 #108 搬來的逐條交代）

| 編號 | 內容 | 去向 |
|---|---|---|
| S-b | 簽章電腦上既有解析的隔離 | #405 B 組（簽章工具），不在本設計 |
| S-c | 做好的卡在節點第一次開機前被換掉 p6 的 tar | **擁有者接受（本版）**：節點不驗；已簽的清單已在 rootfs，之後讓 firstload 改比對 golden 的 `images.sha256` 即可，不必改信任根（另案，一行 issue 清單） |
| S-e | 我們自己釘了有問題的版本 | CI 讀者測試＋grype 報告＋真機 T-R1；擁有者看報告 |
| S-f | 用較舊、但驗得過的一組做卡 | **本設計解決**：清單隨韌體版本，舊組雜湊不符 → 拒絕 |
| R-a | CI 說謊（建出的 tar 和釘選不一致） | 殘餘：審查者核對發布紀錄的 run 與 commit；證明可稽核；**不宣稱可重現** |
| — | `imresamu/postgis` 是個人帳號維護 | 殘餘，記進威脅模型；digest 釘住後內容不會再變 |
| — | 節點端讀 `UNVERIFIED`、驗清單 | 不做（S-c） |
| — | OTA 時把新映像送到現場的節點 | 另案 |
| — | 恢復原廠（#255 ⑦）會不會清 `apps/` | 由 ⑦ 決定 |
| — | Pi 3 | 不做 |

## 17. 要擁有者決定或知道的

1. （已定）信任根 ①、tar 放 Batman-P release。
2. **映像換版就要新版韌體**：雜湊在韌體裡；OTS 或 postgis、rabbitmq 換版，流程是「CI 建 → 發布 → PR 雜湊 → 出新版韌體」。
3. **`P6_IMAGES` 只給 8 GB 的 Pi 4**：做卡工具不知道板子的記憶體；給 4 GB 的板子會佔掉 p6 的空間但 OTS 不會起來。
4. **節點第一次開機前換卡上 tar（S-c）本版不擋**（§16）。

## 18. 追溯表（實作前先有測試，雛形）

| 列 | 設計出處 | 測試 | 負對照（今天） |
|---|---|---|---|
| T-O1 | §4.1 釘選 | CI：拿掉 digest、一行沒雜湊、`--no-require-hashes`、OTS commit ≠ `tag^{}` → 建置失敗 | 今天的 Dockerfile 建得過 |
| T-O2 | §4.1 讀者 | CI：`docker load` + `inspect`；`RepoTags` = `IMAGE` 集合；busybox 下跑 firstload 載入段 | 今天沒有 |
| T-O3 | §4.1 證明 | PR 的 run 沒有證明；main dispatch 有 | 在 PR 上加 `id-token` 的變體 → lint 失敗 |
| T-O4 | §4.1 規則 | lint：未釘的 `uses:`、cache 步驟、`inputs`、`continue-on-error`、curl → 失敗 | 今天的 `ci.yml:22`（`@master`）放進這個 workflow → 失敗 |
| T-O5 | §6 OTS 版本 | 映像裡的版本 = `GATEWAY_OTS_VERSION` | 淺 clone 建 → 失敗 |
| T-P1 | §4.2 發布 | 假 `gh`：證明不過 → 停；大檔切段；印出的雜湊 = `manifest.sha256` | — |
| T-C1 | §4.3 | `card-405.sh`：全對；換一個、少一個、多一個、tag 不符、截斷 `.gz`、分段順序錯、`other` channel、`REPAIR_P1`、`P6_PAYLOAD`、golden 缺清單；失敗時沒有 `$OUT` | 今天的 `card405.sh` 不收 `P6_IMAGES`：每個「有預載」的列 FAIL |
| T-C2 | §4.3 第 6 步 | 掛上做好的卡：`images/` 正好是那組、`manifest.sha256` = 已簽清單、`ots.manifest` 內容／模式／擁有者 = golden、沒有其他設定檔 | 今天 p6 是空的 |
| T-C3 | §4.3 第 3 步 | 以 `SUDO_USER` 讀：root 擁有的檔的硬連結 → 讀取失敗；FIFO → 逾時拒絕 | root 直接 `cp` 的變體 → 硬連結的內容進了副本（FAIL） |
| T-C4 | §12 | 比對中送 TERM／INT → `$TMP`、子程序都收掉、沒有 `$OUT` | 今天沒有 TERM trap |
| T-C5 | §4.3 第 5 步 | `P6_MB` 太小 → 拒絕；沒給 → 等於規則 | 只算 tar 的規則 → 這列 FAIL |
| T-F1 | §4.4 | 假 `build-ab-image.sh` 記錄環境變數：Pi 4 有 `PAYLOAD`／`MANIFEST`／`EEPROM`／`RELVERIFY`、沒有 `ROOTFS`／`P6_PAYLOAD`；缺 `EEPROM` → 拒絕；真的以 `sudo` 跑一次；bcm2710 照舊 | 今天的第 9 步：Pi 4 傳 `ROOTFS` → FAIL |
| T-F2 | §4.4 | 新格式不變式對做好的映像 | 今天跑舊的 |
| T-R1 | 真機 | 45d7（8 GB）：bench 卡、認領後三個映像載入、OTS 有回應、gateway 不 `exit 2`；變體：第一次開機 p6 不長大 | 今天的新格式卡沒有 OTS |

## 19. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 | 不改 |
| 階梯圖 `405-ladders.mmd` | L5、L7 加新段；L8 參照 |
| 威脅模型 `255-threat-model.md` | 新邊界 B17；新流程 F-card；新行為者「GitHub 帳號或權杖被盜」；殘餘 S-c、R-a、postgis 個人帳號；R39 的範圍；B14 不動 |
| 安全架構 | 不改（節點沒有新的控制） |
| `108-sbom-design-v9.md` | 不改；#108 的報告讀這裡的 SBOM artifact |
