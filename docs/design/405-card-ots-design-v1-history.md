# #405 A 組：新格式卡預載 OTS、OTS 映像的 CI 建置與釘選、`build-board --card-only` 走新格式 — 設計 v1

狀態：**草稿 v1（2026-12-18）**，送第一輪審查。上層：#405 清單的三項（「燒卡工具的 p6 預載」「OTS 映像的 CI 建置、釘選與 SBOM」「做卡：… `build-board.sh --card-only` 要能直接用 card405 模式」）；來源：#108 `108-sbom-design-v9.md` 的「選 A」把 OTS 映像（D5、O2、O7）搬到 #405，v4 的 §3.7–§3.8（`108-sbom-design-v4-history.md:241-287`）是本設計的起點，加上之後審查的 L F-4、J-11。

**一句話**：OTS 的三個容器映像改由 Batman 的 CI 用全部釘死的輸入建出來、附 SBOM 與 GitHub 證明；燒卡工具（新格式）把它們連同 OTS 的設定放進 p6，放之前先驗證明；firmware 的 `--card-only` 在 Pi 4 改做新格式卡。**節點程式一行都不改。**

---

## 1. 問題（現況，2026-12-18 讀程式碼）

1. **新格式卡不預載 OTS（#159 flash-and-go 的回歸）**：舊格式卡用 `P6_PAYLOAD`（一個照 p6 排好的資料夾）整個複製進 p6（`scripts/build-ab-image.sh:225-235`）。新格式卡的 `scripts/lib/card405.sh:170` 只 `mkfs.ext4` 一個空的 p6。#405 之後做的 Pi 4 卡，第一次開機沒有 OTS。
2. **OTS 映像沒有釘死、由人在 WSL 建**：
   - `deploy/ots/Dockerfile:15` `FROM python:3.13`（沒有 digest）；`:19` `apt-get install ffmpeg`（浮動）；`:30` `pip install "git+…@${OTS_REF}"`：OTS 本身釘了 commit，但它的依賴、以及 pip 為了從原始碼建 wheel 抓的建置期依賴（`poetry-core`、`poetry-dynamic-versioning`，#108 審查 L F-4）都是浮動的。
   - `deploy/ots/profile.yaml:89`、`:112`、`:117`：三個映像只用 tag（OTS 那行還註明「上線前改用 digest」）。
   - `deploy/ots/build-arm64.sh` 在擁有者的 WSL 上用 buildx＋qemu 建，tar 由人搬到 `P6_PAYLOAD`。
3. **燒卡時沒有驗映像從哪來**：`P6_PAYLOAD` 裡是什麼，燒卡工具就放什麼。節點的 `batman-ots-firstload` 只比對 `images/manifest.sha256`（若有，`feed/batman-payload-host/files/etc/init.d/batman-ots-firstload:20-22`），而那份清單和 tar 來自同一個人。
4. **`build-board --card-only` 在 Pi 4 做不出卡**：第 9 步只傳舊格式的變數（`firmware scripts/build-board.sh:260-262`），#583 之後 `build-ab-image.sh:130-134` 對 #405 映像會拒絕；跑完還用舊卡的不變式 `tests/ab-card-invariants.sh`（`:263`）。

## 2. 影響

- 現場：新做的 Pi 4 卡沒有 TAK 伺服器，要另外手動 `docker load`；這和 #159「插卡即用」的承諾不符。
- 供應鏈：OTS 映像的內容取決於建的那一天上游給了什麼（PyPI、apt、Docker Hub）；同一個 commit 建兩次可能不同，也沒有 SBOM 可對 CVE（#73 第 4 關、#108 的報告缺這一塊）。
- 燒卡：一張卡裡的容器映像，沒有任何機器檢查能證明它是 CI 建的那一份。

## 3. 先前技術（Prior art）

調查原文（每條附網址、標 ✅／⚠️）：`405-card-ots-prior-art.md`（2026-12-18）；證明與 SBOM 的部分沿用 #108 的 `108-prior-art.md` §E、§F。**調查中沒有遇到專利文件**（no patent documents met），兩份都是。

| 主題 | 既有做法 | 本設計採用 | 不同處與理由 |
|---|---|---|---|
| 做卡時預載容器 | balena `preload`：在 PC 上把映像放進**資料分割區**、把它放大、寫進 dockerd 的映像庫（https://github.com/balena-io-modules/balena-preload/blob/master/src/preload.py ）；Foundries：放在 `/var/sota/…`，開機早期啟動（https://docs.foundries.io/95/user-guide/containers-and-docker/container-preloading.html ）；Yocto 的 meta-embedded-containers 放進 rootfs（已不維護）；Mender、Yocto `container-import`：帶 tar，裝置上 `docker load` | 放進資料分割區（p6），帶 `docker save` 的 tar，節點第一次開機 `docker load`（既有的 firstload） | 不像 balena 在 PC 上跑 dockerd：燒卡電腦是 Windows 上的 WSL，且 A/B 的 rootfs 不放容器；節點端的載入流程（#159、#216）已經有、審過、真機跑過 |
| 預載時驗證 | balena **不驗** digest 也不驗簽章；Torizon 要求用 digest 引用；**只有 Ubuntu Core 在裝置上**用簽過的 assertion 驗每個 seed（https://documentation.ubuntu.com/core/reference/assertions/snap-revision/ ） | 在燒卡電腦上驗 GitHub 證明（O2）；節點只比對 `manifest.sha256` | 節點端驗證要信任根與網路或 bundle，超出本設計（§15、§16）；寫進威脅模型：節點信任卡 |
| Python 依賴釘選 | pip 雜湊模式：全部 `==` 加雜湊；**不收 VCS 網址**（https://pip.pypa.io/en/stable/topics/secure-installs/ ）；建置隔離下的**建置期依賴不驗雜湊**（pypa/pip#12942，仍開著：https://github.com/pypa/pip/issues/12942 ），做法是先裝好帶雜湊的建置依賴、`--no-build-isolation` | 兩段：帶雜湊的建置環境 → `pip wheel --no-deps --no-build-isolation` 從釘死的原始碼建 OTS wheel → 最終安裝全部帶雜湊（含這個 wheel） | 不用 `--no-require-hashes`（pip ≥ 26.2，會放過沒雜湊的行）；CI 檢查每行都有雜湊 |
| apt 釘選 | trixie 的 apt 支援 deb822 `Snapshot:` 與 `apt --snapshot`（https://manpages.debian.org/trixie/apt/sources.list.5.en.html ）；repro-sources-list.sh 改寫到 snapshot.debian.org | 用 `Snapshot:`（若釘的 python 基底是 trixie），否則 repro-sources-list.sh；一個時間點，記在 Dockerfile | 實作時看釘的 digest 的 `/etc/os-release` 決定（⚠️ 調查未確認基底版本） |
| 基底映像與可重現 | Docker：基底用 digest 釘（https://docs.docker.com/build/building/best-practices/ ）；BuildKit：`SOURCE_DATE_EPOCH` 加 `rewrite-timestamp=true`（https://github.com/moby/buildkit/blob/master/docs/build-repro.md ） | 照做 | — |
| 證明與驗證 | `gh attestation verify` 的 `--repo`、`--signer-workflow`、`--source-ref`、`--deny-self-hosted-runners`、`--format json`（https://cli.github.com/manual/gh_attestation_verify ）；**離線驗證官方支援**：事先下載 bundle 與 `trusted-root`（https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/verify-attestations-offline ）；公開 repo 用 Sigstore Public Good 與公開透明紀錄；GitHub 證明是 SLSA Build **L2**，L3 要可重用的 workflow（https://docs.github.com/en/actions/concepts/security/artifact-attestations ） | 線上驗（本版）；SLSA L2；Batman 是公開 repo | 離線做法列給擁有者（§17）；不做 L3（另案） |
| 證明的對象 | `docker save` 每次輸出不保證位元組相同（⚠️ 論壇報告） | 證明的 subject 就是上傳、放上卡的那個 tar；不在別處重新 `docker save` | — |

採用的結構：**balena／Foundries 的「做卡時放進資料分割區」＋ Mender／`container-import` 的「帶 tar、裝置上載入」＋ GitHub 證明在做卡端驗**。

## 4. 設計

### 4.1 OTS 映像在 CI 建（`.github/workflows/ots-images.yml`，Batman）

**釘選（每個值只有一個寫入者，都在 repo 裡、經 PR 改）**
- `deploy/ots/profile.yaml` 每個映像加 `digest: sha256:…`（postgis、rabbitmq 用；OTS 是自建的，見下）。CI 檢查拉下來的映像 config 裡的版本標籤和 `ref` 的 tag 一致（tag 對不上 digest 就拒絕）。
- `deploy/ots/Dockerfile`：
  - `FROM python:3.13@sha256:…`；
  - apt 從 Debian 快照的固定時間點裝（`snapshot.debian.org`，時間點寫在 Dockerfile 一個 `ARG` 裡）；
  - Python 依賴：`deploy/ots/requirements.lock`（含雜湊），`pip install --require-hashes`；
  - OTS 本身（§3：雜湊模式不收 `git+…`；建置期依賴在隔離環境裡不驗雜湊）分兩段：
    1. 建置環境：`deploy/ots/build-requirements.lock`（`poetry-core`、`poetry-dynamic-versioning` 等，帶雜湊）用 `--require-hashes` 裝進一個獨立的 venv（L F-4）；
    2. 取上游該 commit 的原始碼（`git clone` 再 `git checkout <SHA>`，要帶 tag：`poetry-dynamic-versioning` 從 git 的 tag 算版本；或在建置時固定版本字串），`pip wheel --no-deps --no-build-isolation` 建出 OTS 的 wheel，記下它的 SHA-256；
    3. 最終映像：`requirements.lock` 每一行都帶雜湊，OTS 的 wheel 也以本地檔加雜湊列入，`pip install --require-hashes`；CI 另外檢查 lock 每一行都有 `--hash`，並禁止 `--no-require-hashes`。
  - J-11：CI 檢查 lock 裡記的 OTS commit 等於上游 tag `v<版本>` 指到的 commit（`git ls-remote`），不等就拒絕。
- `deploy/ots/ots.manifest` 不改：它用的是 tag（`IMAGE batman/ots:1.7.13-arm64`），`docker load` 進來的 tar 帶同名的 `RepoTags`，`payload-run` 照舊用 tag 啟動。

**建置工作**（`contents: read`，不給 `id-token`）
1. postgis、rabbitmq：照 digest 拉 `linux/arm64`，`docker tag` 回 `ref` 的名字，`docker save`。
2. OTS：照上面的釘選建 `linux/arm64`，輸出 docker-archive tar（`build-arm64.sh` 已記錄 Docker 29 的 `docker save` 問題，沿用它的 `--output type=docker`）。
3. 產出 `images/`：三個 tar，加上 `manifest.sha256`（`sha256sum *.tar`，只有檔名）。
4. 每個 tar 用 syft 產 CycloneDX SBOM（D5；序號照 #108 §3.1 的規則改寫成可重現），grype 出報告（#108 的報告接上）。
5. 讀者測試（在 CI 上，模擬節點的讀法）：
   - `docker load` 每個 tar，對 `ots.manifest` 裡每個 `IMAGE` 跑 `docker image inspect`；
   - 把 `batman-ots-firstload` 比對 `manifest.sha256` 的那一段原樣跑一次（不是重寫一份）；
   - T-S1：SBOM 與 tar 裡沒有秘密（沿用 #108 的檢查）。
6. 上傳 artifact `ots-images-<run>`：`images/`、三份 SBOM。

**證明工作**：只在 `refs/heads/main` 的 `workflow_dispatch` 執行（`id-token: write`、`attestations: write`、`contents: read`），對建置工作上傳的**那幾個檔本身**（三個 tar、`manifest.sha256`、三份 SBOM）做證明；SBOM 另以 `sbom-path` 證明（subject 是對應的 tar）。不在證明工作裡重新 `docker save`（§3：輸出不保證相同）。等級是 SLSA Build L2（§3）。

**保存**：Actions artifact 有保留期限（⚠️ 天數未確認，常見設定是 90 天；實作時查 repo 設定），證明存在 GitHub 與 Sigstore 透明紀錄。所以擁有者在期限內把要用的那一組 `images/` 下載保存；燒卡時驗的是證明，不是 artifact 還在不在（§4.2）。要不要另外長期保存（例如放進私有 repo 的 release），見 §16。

### 4.2 燒卡（`scripts/lib/card405.sh`，新參數 `P6_IMAGES`）

這也同時修掉第 1 節的回歸。`P6_IMAGES=<一組 images/ 資料夾>` 是選填；不給就和今天一樣，p6 是空的。

1. `SUDO_USER` 是空的 → 拒絕（下一步要以一般使用者身分跑 `gh`，不能以 root 跑網路工具）。
2. root 用 `mktemp -d` 建一個 0755 的資料夾，把那一組複製進去：只收一般檔（來源先 `lstat`；`cp --no-dereference`；遇到連結、資料夾、特殊檔就拒絕）。複製完對副本再 `lstat` 一次，確認都是一般檔，權限改成 0444。之後的驗證和寫入都只用副本：一般使用者改原資料夾影響不到這張卡（TOCTOU）。
3. 驗證（以 `sudo -u "$SUDO_USER"` 對**副本**執行）：
   ```
   gh attestation verify <檔> --repo winson3QQ/Batman \
     --signer-workflow winson3QQ/Batman/.github/workflows/ots-images.yml \
     --source-ref refs/heads/main --deny-self-hosted-runners --format json
   ```
   - 每個 tar 和 `manifest.sha256` 都要過；JSON 裡的觸發事件要是 `workflow_dispatch`；
   - tar 的集合要剛好等於 `manifest.sha256` 列的那幾行，每個雜湊都對得上；
   - 三個 tar 都要在（少一個就拒絕：節點的 OTS 缺一個就起不來）。
4. 寫入 p6（`card405.sh:170` 建好 ext4 之後，掛上 p6）：
   - `apps/opentakserver/images/`：副本裡的三個 tar 與 `manifest.sha256`；
   - `apps/opentakserver/` 的其他檔：**全部從這張卡自己的 `root.squashfs` 的 `usr/share/batman/payload-golden/opentakserver/` 複製**（第 1 步已解開在 `$TMP/p`；讀法沿用 `card_wbox_check`，不用 `unsquashfs -cat`）。理由：節點每次開機的 `refresh_payload_config` 只刷新**已經有 `*.manifest` 的 tenant**（`95-batman-storage:503`），卡上沒有 manifest，OTS 就永遠不會被認出來。
5. p6 的大小：`P6_MB` 沒給時，用 tar 總大小加 25% 的餘量（向上取整到 MiB）；給了而放不下就拒絕。第一次開機 p6 照舊長到整張卡（`95-batman-storage`）。
6. 驗證時連不上 GitHub 或 Sigstore → 拒絕；**不自動改走旁路**。WSL 裡沒有 `gh` → 拒絕並提示「要先裝 gh 並登入」。
7. 驗證的參數之外，再從 `--format json` 的結果檢查：結果不是空的、每筆的 subject digest 等於該檔的 SHA-256、觸發事件是 `workflow_dispatch`；任何一項不符或 JSON 解析失敗 → 拒絕。

**旁路**：`P6_IMAGES_UNVERIFIED=1`，只有這張卡的戳記有 `BATMAN_BENCH_TRUST=T` 才允許（戳記用第 2 步已讀出的 `$stamp`，和 `card405.sh:72` 判 bench 的方式一樣）。旁路會在 `images/UNVERIFIED` 寫一個標記並印出警告。正式卡（rel）與一般卡都沒有 BENCH_TRUST，旁路不能用。

**拿掉的部分**：不做「最新的一組」（`current`）；燒卡時印出那一組的建置 run 編號與日期，提醒擁有者（可以用一組較舊、但已證明的映像）。

### 4.3 `build-board.sh --card-only` 在 Pi 4 走新格式（firmware）

第 9 步改成：
- `bcm2711`（Pi 4）：傳 `PAYLOAD=$OUTD/batman-$VERK-$BOARD-ab-payload.tar.gz`、`MANIFEST=$OUTD/batman-$VERK-$BOARD.manifest`、`EEPROM="${EEPROM:?…}"`（板子的開機程式那一行，必填，沒有預設：寫錯板子就做出開不了的卡）、`P6_IMAGES`／`P6_IMAGES_UNVERIFIED`（照傳），`RELVERIFY` 用這次建出來的 `batman-relverify`；不再傳 `ROOTFS`／`BOOTDIR`；不再傳 `P6_PAYLOAD`（新格式不收，`card405.sh` 看到它就拒絕，避免以為有預載）。
- 跑完用新格式卡的不變式檢查做出來的映像（N1–N6，同 `tests/405/gpt-card-405.sh` 的判準，改成可對一個映像檔執行），不再跑 `tests/ab-card-invariants.sh`。
- `bcm2710`（Pi 3）：不變（Pi 3 已不量產，擁有者 2026-12-12）。

## 5. 擁有權

| 資源 | 唯一寫入者 | 讀者（唯讀） |
|---|---|---|
| `profile.yaml` 的 `digest:`、`Dockerfile` 的釘選、`requirements.lock` | 開發者經 PR（審查後合併） | `ots-images.yml` 建置工作；`scripts/profile-to-manifest.py`（不讀 digest） |
| CI artifact `ots-images-<run>`（`images/`、SBOM） | `ots-images.yml` 建置工作 | 擁有者下載；#108 報告工作 |
| 證明（attestation） | `ots-images.yml` 證明工作（main + `workflow_dispatch`） | `card405.sh` 經 `gh attestation verify` |
| `P6_IMAGES` 資料夾（燒卡電腦上） | 擁有者（一般使用者） | `card405.sh`（只讀一次、複製） |
| 副本資料夾（`mktemp`，0755／0444） | `card405.sh`（root） | `gh`（以 `SUDO_USER`）、`card405.sh` |
| 卡上 p6 的 `apps/opentakserver/`（做卡時） | `card405.sh` | 節點：`batman-ots-firstload`、`95-batman-storage`、`payload-run` |
| 節點上 p6 的 `apps/opentakserver/images/`（開機後） | `batman-ots-firstload`（移到 `loaded/`、`failed/`），不變 | 不變 |
| `images/UNVERIFIED` | `card405.sh`（旁路時） | 人（`ls`）；節點本版不讀它（§16） |

## 6. 契約

| 介面 | 寫者 / 讀者 | 格式與何時有效 | 缺、舊、格式錯 | 誰寫得到 | 對面讀者的測試 |
|---|---|---|---|---|---|
| `images/manifest.sha256` | CI 建置 / `card405.sh`、`batman-ots-firstload` | `sha256sum *.tar` 的輸出，只有檔名 | 卡：缺或不符 → 拒絕；節點：缺 → 不比對（今天的行為，firstload:20） | 有該 run 寫權的 CI | CI 的讀者測試原樣跑 firstload 那段；`card-405.sh` 的新列 |
| 三個 tar（docker-archive，`RepoTags` = `ots.manifest` 的 `IMAGE`） | CI / firstload、`docker load`、`payload-run` | `linux/arm64` | 卡：缺一個 → 拒絕；節點：載入失敗 → `failed/`（今天的行為） | 同上 | CI 讀者測試：`docker load` + `inspect` 每個 `IMAGE` |
| 證明 | CI 證明工作 / `gh attestation verify` | Sigstore bundle；signer workflow、source ref、`workflow_dispatch` | 驗不過或連不上 → 拒絕（fail-closed） | 只有 main 上的 `workflow_dispatch` | `card-405.sh`：假的 `gh`（離線）回各種結果；真機一次：真 `gh` 驗真證明 |
| `P6_IMAGES` | 擁有者 / `card405.sh` | 一個資料夾，只有一般檔 | 有連結、子資料夾、特殊檔 → 拒絕 | 燒卡電腦上的一般使用者 | `card-405.sh` 新列 |
| `P6_IMAGES_UNVERIFIED=1` | 擁有者 / `card405.sh` | 只在 bench 戳記有效 | 非 bench → 拒絕 | 執行 `sudo` 的人 | `card-405.sh` 新列（rel、一般、bench 各一） |
| p6 `apps/opentakserver/*`（設定） | `card405.sh`（從卡的 golden 複製） / 95、payload-run | 和 golden 逐位元組相同 | 節點每次開機照 golden 刷新（95:503） | — | `card-405.sh`：掛上做好的卡比對 golden |
| `EEPROM`（`--card-only`） | 操作員 / `card405.sh` | `<timestamp> <config sha256>` | 缺 → firmware 拒絕；不在清單 → `card405.sh` 拒絕（今天的行為） | 操作員 | firmware 的新測試（假的 `build-ab-image.sh` 記錄收到的環境變數） |

## 7. 指令 × 欄位

| 指令 | `digest:`／lock | CI artifact | 證明 | 卡 p6 `images/` | 卡 p6 設定 | `UNVERIFIED` |
|---|---|---|---|---|---|---|
| PR 合併 | 寫 | — | — | — | — | — |
| `ots-images.yml`（push／PR） | 讀 | 寫 | — | — | — | — |
| `ots-images.yml`（main `workflow_dispatch`） | 讀 | 寫 | 寫 | — | — | — |
| `card405.sh` 無 `P6_IMAGES` | — | — | — | 不建（空 p6，今天） | 不建 | — |
| `card405.sh` `P6_IMAGES` | — | 讀（擁有者下載的那份） | 讀（`gh`） | 寫 | 寫（從 golden） | — |
| `card405.sh` `P6_IMAGES` + 旁路（bench） | — | 讀 | — | 寫 | 寫 | 寫 |
| `card405.sh` `REPAIR_P1=1` | — | — | — | 不碰（只動 p1，§2.8） | 不碰 | 不碰 |
| `build-board --card-only`（Pi 4） | — | — | — | 經 `card405.sh` | 經 `card405.sh` | 經 `card405.sh` |

秘密：以上都沒有秘密（映像公開、證明公開；SBOM 依 #108 O1 不公開發布，但 artifact 在公開 repo 5 天內可下載，#108 已接受）。網路來源：證明的驗證要連 GitHub 與 Sigstore；其他都不連網。可還原：卡可以重做；CI artifact 可以重跑。

## 8. 功能 × 功能

| 功能 A | 功能 B | 交互 | 規則 |
|---|---|---|---|
| p6 預載 | 第一次開機 p6 長大（95） | 長大前 p6 只有 `P6_MB` | `P6_MB` 至少放得下 tar（§4.2 第 5 步） |
| p6 預載 | 節點的閘門（`gate.sh`：payload 只在裁決 `valid` 時起） | 未認領（F1）的節點不載入映像，tar 留在 p6 | 不變；測試照 #108 審查 G：認領之後才看到三個映像載入 |
| p6 預載 | golden 刷新（95） | 卡上放的設定和 golden 相同，刷新是空動作；之後換版本由 95 照新 golden 刷 | 不變 |
| p6 預載 | OTA 換槽 | p6 不跟著槽換；新版本的 golden 由 95 刷，映像由下一版的流程處理（本設計不做 OTA 更新映像） | §16 |
| p6 預載 | 恢復原廠（#255 ⑦） | 恢復原廠會不會清 p6 的 `apps/` 由 ⑦ 決定 | 本設計不改 ⑦；寫進 §16 |
| `--card-only` 新格式 | `REPAIR_P1=1`（只修 p1） | 修卡不碰 p6 | 不變 |
| 旁路 | rel 映像 | 旁路只認 bench 戳記 | §4.2 |
| CI 建 OTS | #108 的報告工作 | 報告讀這裡的 SBOM | 介面照 #108 v9 |

## 9. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 安裝 / 第一次開機（新卡） | p6 空，沒有 OTS | p6 有三個 tar 與設定；認領、裁決 `valid` 後 firstload 載入、guardian 起 OTS | 真機 T-C1（bench 卡） |
| 一般開機 / 啟動 | — | firstload 看到沒有 tar（都在 `loaded/`）就不動作（今天的行為） | T-C1 的第二次開機 |
| 停止 / 關機 | — | firstload 的載入中途被關機打斷：下次開機重試（今天的行為，firstload:24-31） | 既有（#216） |
| 重開 | 同上 | 同上 | 既有 |
| 升級（OTA） | 不碰 p6 | 不碰 p6；95 照新版的 golden 刷設定 | 不變；§16 記「映像跟版本走」 |
| 降版 | 同上 | 同上：降回沒有本設計的版本，p6 上已載入的映像照用 | 不變 |
| 當機 / 當機迴圈 | — | firstload 的失敗計數與隔離（今天的行為） | 既有 |
| 斷電 | 做卡途中斷電（電腦） | 卡是一個映像檔，做完才 `dd`；途中斷電只留下半個映像檔，`card405.sh` 的 `trap` 清掉暫存（今天的行為）；節點上同「停止」 | `card-405.sh` 既有的清理列 |
| 依賴重啟 | — | 驗證時 GitHub／Sigstore 沒回應 → 拒絕（不重試、不旁路） | `card-405.sh`：假 `gh` 卡住 → 逾時拒絕 |
| 依賴活著但不服務 | — | `gh` 回錯誤或格式不對 → 拒絕 | 同上 |
| 各平台 | Pi 4 新格式 | Pi 4；Pi 3 不做（`build-board` 的 bcm2710 分支不變；Pi 3 不量產） | firmware 新測試的 bcm2710 列：照舊呼叫舊模式 |

## 10. 機制狀態機與閉環檢查

本設計沒有新的**狀態**：
- 節點上沒有新的儲存值；firstload 的狀態（tar 在 `images/`、`loaded/`、`failed/`，失敗計數，每次開機的閂）不變，見 `batman-ots-firstload:13-35`。
- CI 與燒卡都是**步驟**，不是會停留的狀態（設計規則 3a：步驟畫流程圖，不硬畫狀態圖）。

儲存值（會留下來的東西）：

| 值 | 在哪 | 存活 | 寫者 |
|---|---|---|---|
| 證明 | GitHub（attestations API）＋ Sigstore 透明紀錄 | 永久 | CI 證明工作 |
| artifact | GitHub Actions | 保留期限內（⚠️ 天數未確認） | CI 建置工作 |
| 擁有者保存的 `images/` | 燒卡電腦 | 擁有者決定 | 擁有者 |
| 卡上 p6 `apps/opentakserver/` | 卡 | 到節點載入（tar 移到 `loaded/`） | `card405.sh` |

循環檢查：沒有新的循環。firstload 每次開機重試，上限是它自己的失敗計數（`FAILCAP=3`，`batman-ots-firstload:42`），然後隔離到 `failed/`，不變。死路：卡上 tar 全部被隔離 → OTS 不起來，guardian 照樣起（今天的行為）；出口是重做卡或手動 `docker load`。

## 11. 依賴元件在每個狀態做什麼

（節點上的狀態都是既有的，本設計讓「卡上有 tar」這個狀態從「人放的才有」變成「做卡就有」，頻率變高，所以逐一再看一次。）

| 狀態 | 依賴元件 | 這段時間做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 卡上有 tar、節點未認領（F1） | firstload | 閘門擋住，不載入 | App 的認領畫面（不變） | 認領 → `valid` | T-C1 |
| 有 tar、`valid`、載入中（約 2.5 分鐘／Pi 4） | autocommit | 閂存在 → 容忍這個 tenant 還在起（#216 R2） | — | 載入完 | 既有 |
| 有 tar、載入中 | guardian | 被 firstload 停著，載入完才起 | OTS 還沒起 | 載入完或隔離 | 既有 |
| 有 tar、載入失敗累積 | firstload | 每次開機重試，3 次後隔離 | `halow-status` 的 payload 行（今天的行為） | 隔離後 guardian 照樣起 | 既有 |
| 卡上有 `UNVERIFIED` | 所有節點元件 | 不讀，照常載入 | 只有 `ls` 看得到（§16） | 不結束（標記留在 p6） | — |

## 12. 中斷表

`card405.sh` 加 `P6_IMAGES` 之後的步驟（在既有步驟 1–2 之後、建 p6 之時）：

| 在哪一步之後 | 中斷（Ctrl-C、TERM、斷電、`gh` 卡住）留下什麼 | 下一次怎麼辦 |
|---|---|---|
| 複製到副本 | 暫存資料夾（`trap cleanup EXIT` 清掉；斷電則留在 `/tmp`，重開機清） | 從頭再跑 |
| 驗證途中 | 同上；`gh` 子程序（以 `SUDO_USER` 跑，會收到同一個 SIGINT；TERM 時 `trap` 不保證收得掉，見下） | 從頭再跑 |
| 寫 p6 途中 | 半張卡映像（還沒 `dd` 到 SD 卡，只是檔案） | 從頭再跑；舊的映像檔被覆寫 |

`card405.sh` 今天的 `trap cleanup EXIT` 在被訊號結束時跑不跑，取決於 bash 對該訊號的處理（實作時在 bash 上實測，T-C4；SIGKILL 一定不跑）；本設計加 `trap 'exit 143' TERM`、`trap 'exit 130' INT`，讓 EXIT trap 一定跑，並在 cleanup 裡收掉 `gh` 子程序（以 pid 記下）。

CI 的中斷：工作被取消 → 沒有 artifact 或只有一部分；證明工作只對完整的 `images/` 做（它依賴建置工作成功）。

## 13. 跨元件對話（階梯圖）

基準 `405-ladders.mmd` 改兩處、加一條：
- **L5**（CI → 擁有者的電腦，跨 B14 上游）：加 `ots-images.yml` 的兩個工作與 artifact／證明。
- **L7**（操作員 → 板子 → 燒卡工具，B9）：加 `P6_IMAGES` → 副本 → `gh`（以 `SUDO_USER`）→ GitHub／Sigstore → 結果。
- **新 L8**：卡 → 節點第一次開機（95 刷 golden、firstload 等 docker、載入、guardian 起），跨 B8（讀卡的人可以改 p6）。

L7 的新段（每條線的限制寫在線上）：

```
operator (non-root, owns P6_IMAGES)
card405.sh (root via sudo; mktemp copy 0444; refuses links)
gh (as SUDO_USER; network; exit code + JSON)
GitHub attestations API + Sigstore (public; may be unreachable)

operator → card405: P6_IMAGES=dir
card405 → copy (root-only), lstat twice
card405 → gh: verify <copy/f> --repo … --signer-workflow … --source-ref refs/heads/main --deny-self-hosted-runners --format json
gh → GitHub/Sigstore: fetch attestations for sha256(f); verify cert chain + transparency log
  ├─ ok, event workflow_dispatch → next file
  ├─ no attestation / other workflow / other ref / self-hosted → rc≠0 → card405 REFUSED
  ├─ no answer (timeout) → card405 REFUSED (no bypass)
  └─ hostile answer (a valid attestation for another file) → subject digest ≠ sha256(f) → gh refuses
card405 → set check: tars == lines of manifest.sha256, hashes equal
card405 → p6: images/ + golden config
```

| 情況 | 結果 | 結束時各方的認知 vs 實際 |
|---|---|---|
| 全部驗過 | 卡做好 | 擁有者「這組是 CI 建的」= 實際 |
| 某個 tar 被換掉 | 拒絕 | 一致 |
| 證明來自 fork 或別的 workflow | 拒絕（`--repo`、`--signer-workflow`） | 一致 |
| 證明來自 PR 的 run（不是 main） | 拒絕（`--source-ref`；證明工作本來就只在 main 跑） | 一致 |
| 連不上 | 拒絕 | 一致；擁有者知道要連網 |
| 擁有者改原資料夾（驗證中） | 沒有影響（用副本） | 一致 |

L8（卡 → 節點）沿用 #159／#216 的既有對話，本設計不改節點端，所以只在基準上加一個參照列：「新格式卡做卡時預載（`card405.sh` P6_IMAGES）」。

信任邊界：B14（上游與 CI → 我們的映像）、B9（燒卡工具）、B8（讀卡的人）。各邊界「格式正確但惡意」的一種：B14 上游被入侵 → 釘選擋住浮動的內容（digest、雜湊、commit＝tag）；B9 燒卡電腦上的一般使用者換檔 → 副本＋證明擋住；B8 讀卡的人在節點上線前換 p6 的 tar → 節點只比對 `manifest.sha256`（同一張卡上，換 tar 的人也能換清單）——**本設計不擋 B8**，理由見 §15。

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| 新格式卡的 p6 是空的 | `scripts/lib/card405.sh:170` |
| 舊格式用 `P6_PAYLOAD` 預載 | `scripts/build-ab-image.sh:225-235` |
| 節點只刷新已有 manifest 的 tenant | `feed/batman-provision/files/etc/uci-defaults/95-batman-storage:503-509` |
| firstload 讀 `images/*.tar`、比對 `manifest.sha256`、移到 `loaded/`／`failed/` | `feed/batman-payload-host/files/etc/init.d/batman-ots-firstload:2-35` |
| payload 只在裁決 `valid`（且資料分割區可用）時起 | `feed/batman-provision/files/usr/lib/batman/gate.sh:20`、`:42`、`:92`；#108 審查 G 的更正 |
| 三個映像目前只用 tag | `deploy/ots/profile.yaml:89`、`:112`、`:117` |
| OTS 建置期依賴浮動 | `deploy/ots/Dockerfile:30`；#108 審查 L F-4 |
| `build-board --card-only` 只傳舊變數、跑舊不變式 | firmware `scripts/build-board.sh:260-263` |
| `build-ab-image.sh` 看到 `PAYLOAD` 就走新格式 | `scripts/build-ab-image.sh:29` |
| 證明的驗證選項 | #108 `108-prior-art.md` §E；本設計 §3 |
| Actions artifact 保留期 | ⚠️ 本設計的調查沒有確認（GitHub 公開 repo 的預設保留天數要實作時查 repo 設定）；證明存在 GitHub 與 Sigstore 透明紀錄（§3） |
| 公開 repo 的證明用 Sigstore Public Good 與透明紀錄 | §3（GitHub 官方文件） |

## 15. 安全

- **資產**：節點上跑的 OTS 容器（TAK 伺服器，處理隊員的位置與訊息）；燒卡電腦的 root。
- **行為者**：
  - 上游被入侵（PyPI、Debian、Docker Hub、OTS 的 GitHub）：釘選（digest、雜湊、commit＝tag）讓 CI 只會建出審查過的那一組；換了上游內容，CI 建置失敗。
  - CI 裡的惡意 PR：建置工作沒有 `id-token`，PR 的 run 不會有證明；證明只在 main 的 `workflow_dispatch`。
  - 燒卡電腦上的一般使用者（或被入侵的瀏覽器下載）：換掉 `P6_IMAGES` 裡的檔 → 證明擋住；驗證後再換 → 用的是 root 的副本，換不到。
  - 讀卡的人（B8，實體取得）：可以在節點第一次開機前換 p6 的 tar 與清單。**不擋，理由**：同一個人也能直接改 p5、p6 的其他東西（B8 今天的狀態，`255-threat-model.md:147`）；節點端驗證明需要網路與信任根，超出本設計；寫進 §16。
  - 我們自己的錯：旁路被用在正式卡上 → 只認 bench 戳記；釘選忘了更新 → CI 失敗、不會靜默換版本。
- **攻擊面增減**：新的輸入 `P6_IMAGES`（資料夾）、`P6_IMAGES_UNVERIFIED`（環境變數），都只在燒卡電腦上、由執行 `sudo` 的人給；`gh` 的輸出（JSON）由 `card405.sh` 解析，只取觸發事件一個欄位，解析失敗 → 拒絕。
- **權限**：`card405.sh` 以 root 執行（losetup、mount、mkfs，今天就是）；網路工具 `gh` 不以 root 跑。
- **秘密**：沒有新的秘密；`gh` 的登入權杖留在擁有者的帳號裡，`card405.sh` 不讀它。
- **失敗方式**：一律拒絕（驗不過、連不上、格式不對、缺檔）；唯一的放行是 bench 旁路。
- **負向測試**（`tests/405/card-405.sh` 新列）：換掉一個 tar → 拒絕；證明指向別的 workflow／別的 repo／PR 的 ref → 拒絕（假 `gh` 照真 `gh` 的錯誤碼回）；`P6_IMAGES` 裡有符號連結 → 拒絕；驗證後一般使用者改原檔 → 卡上是驗過的那份；rel 戳記 + 旁路 → 拒絕；沒有 `SUDO_USER` → 拒絕。
- 威脅模型：R39（客戶能驗證自己跑的是什麼：釘選的版本＋可對的雜湊）。

### DFD 與信任邊界

| 元素 | 邊界 | 流程 | 本設計 |
|---|---|---|---|
| 上游（PyPI、Debian、Docker Hub、OTS repo）→ CI | B14 | F14（更新節點軟體的鏈的上游段） | 新的釘選 |
| CI → 擁有者的電腦（artifact、證明） | B14 | F14 | 新的 workflow |
| 擁有者的電腦 → 燒卡工具 → 卡 | B9 | 威脅模型還沒有「做卡」這條流程：本設計提新流程 F-card（做卡時放進 p6 的內容），基準更新時加進 §5.6；最接近的是 F14 的上游段 | 新的驗證步驟 |
| 卡 → 節點（p6） | B8 | — | 不變（不擋，§15） |
| 節點上的容器 ↔ helper | B15 | — | 不變 |

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| CI 建置工作（B14） | 冒充上游 → digest／雜湊擋 | 上游換內容 → 釘選擋；惡意 PR 改 workflow → 沒有證明權 | run 紀錄留在 Actions | SBOM 不公開（#108 O1），artifact 5 天可下載（#108 已接受） | 上游不可用 → 建置失敗，舊的那組照用 | 建置工作沒有 `id-token`、只有 `contents: read` |
| CI 證明工作（B14） | 只有 main 的 `workflow_dispatch` | 證明綁 subject 的 SHA-256 | Sigstore 透明紀錄 | 證明公開，不含秘密 | GitHub 不可用 → 下次再跑 | `id-token` 只在這個工作 |
| `card405.sh` 的驗證（B9） | 假的證明 → `--repo`／`--signer-workflow`／`--source-ref` 擋 | 驗證後換檔 → 副本 | 印出 run 編號與日期 | — | 連不上 → 拒絕（不放行） | `gh` 不以 root 跑；副本 0444 |
| 卡上的 p6（B8） | 讀卡的人換 tar → 不擋（§15） | 同左 | — | 映像公開 | 換壞的 tar → firstload 隔離 | 容器以非 root 跑（`profile.yaml:19`），不變 |

## 16. 不在本設計

- 節點端的任何改動（含讀 `UNVERIFIED`、節點端驗證明）。
- OTA 時更新 OTS 映像（映像跟著卡走；新版本的 OTS 映像怎麼到現場的節點，另案）。
- 恢復原廠（#255 ⑦）會不會清 `apps/`。
- CVE 擋關、VEX（#108 已列不做）。
- Pi 3。

## 17. 要擁有者決定或知道的

1. **映像組的長期保存**：artifact 過了保留期就消失（⚠️ 天數未確認），證明不會。要不要把用來做卡的那幾組另外存（例如 Batman-P 的 release）？不存的話，過期之後要做卡就得重跑 CI 建一組新的（內容應相同，但要重新證明）。
2. **燒卡電腦要連網**：本版驗證要連 GitHub 與 Sigstore。官方支援離線驗（§3）：連網時下載每個檔的證明包和信任根，離線時用 `--bundle`、`--custom-trusted-root` 驗。代價：信任根在 Sigstore 輪換金鑰時（一年幾次）要更新，離線也看不到之後的撤銷與 repo 改名（要另外比 repo ID）。要不要支援離線做卡，由擁有者決定。
3. **arm64 怎麼建**：GitHub 可能有給公開 repo 的 arm64 執行器（⚠️ 本次調查沒有查，實作前確認），不用 qemu 會快很多；或照今天用 qemu（OTS 約 8–10 分鐘）。

## 18. 追溯表（實作前先有測試，雛形）

| 列 | 設計出處 | 測試 | 負對照（今天） |
|---|---|---|---|
| T-O1 | §4.1 釘選 | CI：拿掉 digest／雜湊／把 OTS commit 改成不等於 tag → 建置失敗 | 今天的 Dockerfile 建得過（沒有檢查） |
| T-O2 | §4.1 讀者 | CI：`docker load` + `inspect` 每個 `IMAGE`；原樣跑 firstload 的比對段 | 今天沒有這個工作 |
| T-O3 | §4.1 證明 | 在 PR 上跑 → 沒有證明；main 的 `workflow_dispatch` → 有 | — |
| T-C1 | §4.2 | `card-405.sh`：P6_IMAGES 的組合（全對、換一個、少一個、多一個、連結、子資料夾、沒有 SUDO_USER、旁路 × 戳記三種、假 `gh` 的每種回應、逾時） | 今天的 `card405.sh` 不收 P6_IMAGES：每個「有預載」的列 FAIL |
| T-C2 | §4.2 第 4 步 | 掛上做好的卡：設定和 golden 逐位元組相同、`images/` 正好是那組 | 今天的卡 p6 是空的 |
| T-C3 | §4.2 TOCTOU | 驗證中途改原資料夾 → 卡上是副本 | — |
| T-C4 | §12 中斷 | 驗證時送 TERM → 暫存與 `gh` 子程序都收掉 | 今天沒有 TERM trap |
| T-F1 | §4.3 | firmware：假的 `build-ab-image.sh` 記錄環境變數；Pi 4 收到 PAYLOAD／MANIFEST／EEPROM、沒有 ROOTFS／P6_PAYLOAD；缺 EEPROM → 拒絕；bcm2710 照舊 | 今天的第 9 步：Pi 4 傳 ROOTFS → FAIL |
| T-F2 | §4.3 不變式 | 新格式卡的不變式對做好的映像跑 | 今天跑舊的不變式 |
| T-R1 | 真機 | bench 卡（45d7）：認領後三個映像都載入、guardian 起、OTS 有回應 | 今天的新格式卡：沒有 OTS |
| T-R2 | 真機 | 真的 `gh` 對真的證明驗一次（燒卡電腦） | — |

## 19. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 | 不改：沒有新狀態 |
| 階梯圖 `405-ladders.mmd` | L5、L7 加新段；新 L8 參照 |
| 威脅模型 `255-threat-model.md` | B9 那列：「燒卡工具驗 p6 映像的證明（#405 A 組）」；B8 那列：p6 映像不在節點端驗，見本設計 §15 |
| 安全架構 | 不改：沒有新的控制在節點上 |
| `108-sbom-design-v9.md` | 不改（它已寫明 OTS 在 #405）；#108 的報告工作讀這裡的 SBOM |
