# #405 A 組：新格式卡預載 OTS、OTS 映像的 CI 建置與釘選、`build-board --card-only` 走新格式 — 設計 v5

狀態：**草稿 v5（2026-12-19）**。第四輪是擁有者 12-19 定結構之後的第一輪，兩位都 REJECT，但都寫明「所有 MAJOR 都能在擁有者選的結構內修」。擁有者看過結果後指示寫 v5；本版只在結構內修，送第五輪。

歷史
- 設計：v1 `405-card-ots-design-v1-history.md`、`-v2-history.md`、`-v3-history.md`、`-v4-history.md`。
- 審查：`405-card-ots-reviews/review-v1-A.md` … `-v3-B.md`；`-v4-A.md`（REJECT：M1、M2）、`-v4-B.md`（REJECT：MAJOR-1、2、3）。
- 流程圖與階梯圖：`405-card-ots-flow.mmd`。
- 上層：#405 清單三項；來源：#108 `108-sbom-design-v9.md` 的「選 A」。

**擁有者的決定**（v4 起不變）
- 2026-12-18：信任根用**已簽的韌體**。映像 tar 的 SHA-256 經 PR 進韌體，隨 `root.squashfs` 由 S 簽；燒卡工具以 root 身分離線比對。tar 長期放 **Batman-P 的 release**。
- 2026-12-19：**預載 OTS 的卡最小 32 GB**；**OTS 的 SBOM 與漏洞報告放 Batman-P**。
- 2026-12-19（第三輪後，#405 `issuecomment-7862989460`）：
  1. **只有更新前健康、更新後變壞的 tenant 擋 OS 提交**。
  2. **R11 是唯一的核對點**，簽章時驗 OTS 映像的 GitHub 證明。PR 檢查只是提醒。
  3. 小項目用建議的預設，可推翻：
     - OTS 的 tag 帶 set 編號；
     - S-c 接受；
     - 發布 token 由擁有者之後建。

**一句話**：
- **CI**：只用一個專用目錄 `deploy/ots/image/` 裡釘死的輸入建 OTS 的三個映像。set 編號在建置**之前**就寫在這個目錄裡。
- **證明**：GitHub 對 tar 與四個清單檔各簽一份證明。
- **進韌體**：四個清單檔經 PR 進韌體的 `payload-images/`。
- **簽章時**：R11 一次核對全部綁定，涵蓋證明、輸入沒變、dockerd 版本、tag 集合、同名同位元組。
- **燒卡**：比對已簽清單，量好空間後把 tar 放進 p6。
- **節點**：每條 OTA 上膛路都先清掉舊紀錄，App 與 sysupgrade 兩條路再記下每個 tenant「上膛時」的健康；試用時只有記為健康的 tenant 擋提交。

---

## 0. 第四輪之後的變更（逐條）

| 發現 | 處理 | 在哪 |
|---|---|---|
| **A-M1＝B-MAJOR-1**：輸入集合是整個 `deploy/ots/`，含 PR② 自己的檔；tag 的 run 編號要建置後才知道；同 run 重跑同 tag；任何 gateway、hardening 修正都要換組 | 輸入只剩專用目錄 `deploy/ots/image/`（Dockerfile、各 lock、`set`、`.dockerignore`）、`ots-images.yml`、`scripts/ci/ots/`。**set 名稱（`ots-<OTS 版本>-s<k>`）在建置前寫進 `deploy/ots/image/set`**，tag `batman/ots:<版本>-arm64-s<k>` 在同一個 PR 寫進 `profile.yaml`／`ots.manifest`。PR② 只加 `deploy/ots/images.*`，不在輸入裡。「同名同位元組」由 R11 第 9 步掃已簽紀錄、發布腳本「一個 set 一個 release」保證。`ots.manifest` 不是輸入，它和映像的綁定改由 R11 第 8 步「IMAGE 集合＝已證明的 `images.tags`」負責 | §4.1、§4.2、§4.5、§17 |
| **B-MAJOR-2**（＝A-m1）：`images.source`、`images.size` 不在證明範圍；`engine=` 自己說了算 | 證明的 subject 擴大到 `images.sha256`、`.size`、`.source`、`.tags` 四個檔；R11 第 2 步四個都驗（同一個迴圈）。dockerd 版本改從建置 commit 上的 `deploy/ots/image/tools.lock` 讀，`engine=` 與 rootfs 的 `dockerd.control` 都要等於它 | §4.1、§4.5 |
| **B-MAJOR-3**：R11 的範圍由 repo 清單決定，沒有格式、沒有下限；pathspec magic；本地 action；`scripts/lib` | `release_sign.py` 裡的**下限常數** `OTS_INPUTS_FLOOR`；repo 清單 `scripts/ci/ots/inputs.txt` 只能加；每行嚴格正則、整檔 ≤ 4 KiB；git 用 `--literal-pathspecs`。lint 禁止 `uses: ./`，`scripts/ci/ots/` 的腳本不得引用目錄外的程式碼。PR 檢查用陣列，不用 `$(cat …)`。§15 改寫保證範圍 | §4.1、§4.2a、§4.5、§15 |
| **A-M2**：Pi 4 的 root sysupgrade 也會上膛卻不寫紀錄；舊紀錄可能被採用；刪除者沒列齊 | 新 lib `/usr/lib/batman/armed-tenants.sh`：`armed_tenants_clear`、`armed_tenants_write`。**每一條上膛路都先清**（`cmd_arm` 開頭、`cmd_disarm`、stage 1 `_ab_arm_mesh` 與 mesh 紀錄一起清、try-other）。**寫**的只有 `cmd_arm` 與 sysupgrade stage 1。提交（`:697`）、退版（`:249`）、reset 刪。T-N5 寫明用哪條路 | §4.7、§5、§9、§10、L9 |
| A-m2：上膛時用 60 秒（牆上時間）判斷新舊 → 時鐘跳、IO 慢都會變 NONE | 不看時間：記下每個 drift.json 的 inode，等 guardian 換上新檔（最多 35 秒，用 uptime 計時；guardian 30 秒一次，`payload-guardian-run.sh:12`）；等不到才記 NONE | §4.7 |
| A-m3：§16 的出口寫錯（`release` 不跳過 tenant 檢查） | 改成：試用中由操作員以 root 執行 `batman-slot commit`（記成 COMMITTED-BY-OPERATOR，`:699-712`），或上膛前先移走 `apps/opentakserver/*.manifest`；現場要有 root shell，App 沒有這個通道 | §16、§17 |
| A-m4、B-m5：set 名稱從哪來、格式、`field/retired` 不存在、舊紀錄 | set 名稱只在 `deploy/ots/image/set`；正則 `SET`（§6）；`images.source` 加 `set=`，在證明範圍內。`cve-collect` 另定 `SET`，不沿用 `VER`（`cve-collect.py:31` 要求數字開頭）。**拿掉 `ots/retired.txt`**：`cve-collect` 沒有退役機制，每筆簽過的紀錄永遠被掃。沒有 `ots_set` 的舊紀錄＝`none` | §4.5a、§6 |
| A-m5：不擋只寫進 syslog，App 和 halow-status 看不到 | autocommit 加 `aclog TENANT-NOGATE`（p6 的 `autocommit.log`，持久）；halow-status 認 ota-trace 的 `AC TENANT-NOGATE`，顯示一行。App 不改（§11 照實寫） | §4.7、§11 |
| A-m6：try-other 在開機早期上膛，會記成全 NONE（行為改變） | try-other **只清不寫** → 試用全擋＝今天的行為，不改 | §4.7、§8 |
| A-m7：一個名字不合就整份讀不懂 | 寫者跳過名字不合的目錄（讀者把不在檔裡的 tenant 當成要擋） | §4.7、T-N1 |
| A-m8、B-m4：R1 第一段的起點沒定義 | 起點依序取：上一筆紀錄的 `ots_source_commit`；上一筆紀錄的 Batman pin（`c.prev["feed"]`）；`--first-start` 時取輸入集合的完整歷史 | §4.5 |
| A-m9：R11 讀 `gh` JSON 沒有上限 | R11-OTS 也在 B 組 S-b 的範圍（解析隔離與上限） | §0a、§16 |
| B-m1：PR② 在 PR③ 之前合，空窗期簽出的韌體沒有綁定檢查 | 順序改成 PR③（與 `cve-collect` 讀者）**先**，PR② **後**；加負對照測試 | §4.6 |
| B-m2：`releases/<prev>/ots.manifest` 沒有雜湊綁定 | 它的雜湊放進紀錄的 `sha256`；R11 第 10 步讀檔後拿 `c.prev`（擁有者的 log）的雜湊比 | §4.5 |
| B-m3：`ATT_PREDS` 寫死、少 `sourceRepositoryRef`、CRLF | 參數化（repo、workflow、commit、run、attempt）；述詞列齊；`.gitattributes` 加 `deploy/ots/images.* -text` | §4.5、§0a |
| B-m6 ⚠️：上傳中斷後同名 asset 卡住 | 只准刪狀態不是 `uploaded` 的 asset；其他照「只補不刪」 | §4.2 |
| B-m7：`fetch-pinned.sh` 的形式、syft 沒有 lock、沒有契約 | 改成 `fetch-pinned.sh --lock <lock> <名稱>`；`tools.lock` 列 dockerd（含 containerd、runc、CLI）、buildx、syft；§6 加一列契約 | §4.1、§6 |
| B-m8：被攻破但上膛時健康的 tenant 可以否決 OS 更新 | 照實列進 §15 與殘餘（既有行為，274 §12.13）；出口同 A-m3 | §15、§16 |
| B-m9：退版看門狗也刪 mesh 紀錄 | tenants 紀錄也在那裡刪；擁有權表列出全部刪除者 | §5 |

### 0a. 實作細節（進實作 PR 的清單，各附測試）

前幾輪留下的照舊：
- `REPAIR_P1`／`P6_PAYLOAD` 拒絕；`$OUT.part`；peeled tag；降版輸出行；WSL 空間；檔名契約；映像數照實印；
- `bcm2710`＋`P6_IMAGES` 拒絕；主機版 relverify 清 `GOOS`／`GOARCH`；`python3` 工具檢查；
- card405 的 `-m 0` 與放入後量 `df`；中斷表的 loop；分段路徑當位置參數；T-A1 接成鏈；
- `c.prev["feed"]`；CI 自己的 containerd；PR 檢查的 `gh run view`。

第四輪新增：

| 細節 | 測試 |
|---|---|
| B-m3：`gh attestation verify` 的述詞函式以 (repo, workflow, commit, run, attempt) 為參數，R2–R6 用 firmware 的值、R11 用 Batman 的值；`firmware` 那邊的輸出不變 | T-S4、T-O4 |
| B-m3：`.gitattributes` `deploy/ots/images.* -text`；R11 對 rootfs 位元組算 sha256，CRLF 版本證明對不上 | T-S4 |
| A-m9：R11-OTS 讀 `gh` 輸出時套用 B 組 S-b 的上限與隔離（B 組合併前，R11-OTS 的 PR③ 不合併） | B 組的測試 |
| B-m6 ⚠️：發布腳本遇到狀態不是 `uploaded` 的同名 asset → 刪掉它再上傳；`uploaded` 的 → 照比對規則 | T-P1 |
| A-m2：`armed_tenants_write` 等新 verdict 的上限 35 秒，以 `/proc/uptime` 計；helper 對 `arm` 的時限 ⚠️ 實作時確認（審查 A 引 `update.go:42`，本分支該行不是時限）；T-N5 記實際秒數 | T-N1、T-N5 |

---

## 1. 問題（現況，2026-12-18／19 讀程式碼）

1. **新格式卡不預載 OTS（#159 的回歸）**：舊格式 `P6_PAYLOAD`（`scripts/build-ab-image.sh:225-235`）；新格式 `scripts/lib/card405.sh:170` 只 `mkfs.ext4` 一個空 p6。
2. **OTS 映像沒有釘死、由人在 WSL 建**：`deploy/ots/Dockerfile:15`、`:19`、`:29`；`deploy/ots/profile.yaml:89`、`:112`、`:117` 只用 tag。
3. **燒卡時沒驗映像**：節點 firstload 只比對同一張卡上的 `manifest.sha256`（`batman-ots-firstload:131-143`）。
4. **`build-board --card-only` 在 Pi 4 做不出卡**：firmware `scripts/build-board.sh:256-263` 只傳舊變數；`build-ab-image.sh:130-134` 拒絕 #405 映像。
5. **OS 提交綁在每個 tenant 的健康上**：沒有閂的 tenant 要 drift OK 才提交（`batman-autocommit:16`、`:607-617`）。預載之後，任何 OTS 起不來的節點（RAM 不夠、tar 被隔離）每次 OTA 都退版。

## 2. 影響

- 現場新做的 Pi 4 卡沒有 TAK 伺服器。
- OTS 映像內容取決於建的那天。
- 沒有 SBOM 可對 CVE（#73 第 4 關）。
- 卡裡的容器映像沒有機器檢查說「這就是這版韌體要的那一組」。
- 預載後，OTS 壞掉的節點連 OS 的安全更新都進不去。

## 3. 先前技術（Prior art）

調查原文：`405-card-ots-prior-art.md`。每條附網址與 ✅／⚠️；第三輪依停止規則重做過，見同檔「Round-3 redo (2026-12-19, stop rule)」段。證明與 SBOM 沿用 #108 的 `108-prior-art.md` §E、§F。

**調查都沒有遇到專利文件**（no patent documents met）；本設計用的都是公開標準與開源工具。

| 主題 | 既有做法 | 本設計採用 | 不同處與理由 |
|---|---|---|---|
| 做卡時預載容器 | balena `preload`；Foundries `/var/sota/…`；Mender、Yocto `container-import` 帶 tar、裝置上載入 | 資料分割區（p6）放 `docker save` 的 tar；節點第一次開機 `docker load`（既有 firstload） | 帶 tar 的代價算進 p6（最小卡 32 GB）。不採 balena：燒卡電腦是 WSL，而節點的載入、隔離、閘門流程已審過、真機跑過 |
| 預載清單寫在哪 | Torizon `*.lock.yml`＋TUF；Foundries `APP_SHORTLIST`＋TUF；Ubuntu Core `snap-revision` 在簽過的 assertion 裡 | 雜湊寫進系統自己已簽的發版內容（`payload-images/`，隨 `root.squashfs` 由 S 簽） | 沿用韌體已有的離線簽章鏈；節點端驗這份清單本版不做（S-c） |
| **目標名稱先定、再建**（第四輪） | TUF 的 targets metadata 先寫名稱與版本；lockfile 先寫版本、再解析；Foundries 的 target 名稱帶遞增編號 | set 名稱 `ots-<版本>-s<k>` 在建置前寫進 repo（`deploy/ots/image/set`），tag 由它決定 | 不宣稱可重現，所以「同名同位元組」靠簽章時掃已簽紀錄，不靠重建一致 |
| OS 更新何時提交（第三輪重做） | Foundries、Torizon、Mender、balena、Ubuntu Core **都不以「所有 app 健康」為 OS 提交條件**：看平台本身健康，或只看這次更新動到的 app（Mender 的 `ArtifactCommit` 狀態腳本、Foundries aktualizr-lite 只回滾這次更新的 app、Ubuntu Core 的 gadget／kernel 健康檢查） | 「上膛時健康、試用時變壞」才擋 | 保留「試用中 tenant 當掉就退版」（274 §12.13 擁有者決定），所以比上述系統嚴格 |
| 綁定的核對點（第三輪重做） | TUF／in-toto：簽 target 的人先驗它的來源紀錄；SLSA「verify provenance before use」 | R11 驗四個清單檔的 GitHub 證明，取得實際的 commit 與 workflow，在那個 commit 上 lint、比對到 pin 的輸入 | 沿用 `r2_r6_attestations`（`release_sign.py:376-400`），參數化 |
| 核對範圍由誰定（第四輪） | in-toto layout 的 `expected_materials` 由 layout 擁有者簽、不由被驗的一方決定 | 下限常數在擁有者手上的 `release_sign.py`；repo 清單只能加 | 改下限的 commit 出現在 R1 |
| 映像換版的發布節奏 | Foundries waves、Ubuntu Core validation sets | IMAGE 集合綁在韌體版本上；換集合要 `--allow-ots-image-change` | 沒有把映像推到現場的機制（另案），所以預設拒簽 |
| Python 依賴釘選 | pip 雜湊模式；建置期依賴（pypa/pip#12942）先裝好、`--no-build-isolation` | 兩段 | 禁止 `--no-require-hashes` |
| apt 釘選 | deb822 `Snapshot:`／repro-sources-list.sh | 釘一個快照時間點 | — |
| 基底與可重現 | digest；`SOURCE_DATE_EPOCH` | 照做 | **不宣稱可重現** |
| 工作流程釘選 | #108 `lint_workflows`（`release_sign.py:623-664`） | 拆通用規則，加本 workflow 規則 | lint 只防失誤，不防蓄意（§15） |
| 建置工具與讀者同版 | — | CI 起 sha256 釘住的 dockerd 27.3.1 靜態版建、存、載；R11 比對 `tools.lock` 與 rootfs 的 dockerd 版本 | §14 |

採用的結構由五個既有做法組成：
- balena／Foundries：做卡時放進資料分割區；
- Mender：帶 tar、裝置上載入；
- Torizon／Foundries／Ubuntu Core：預載清單在系統已簽的發版內容裡；
- TUF／SLSA／in-toto：目標名稱先定、簽之前驗來源紀錄、範圍由簽的人定；
- Foundries／Mender：只因這次更新弄壞的 app 回滾。

## 4. 設計

### 4.0 流程總覽

1. **PR①**：
   - `deploy/ots/image/`（含第一個 `set`）、`ots-images.yml`；
   - `scripts/ci/ots/`（`fetch-pinned.sh`、`ots_sbom.py`、`check-ots-images.sh` 只提醒、`inputs.txt`）；
   - card405 的 `P6_IMAGES`；
   - `profile.yaml`／`ots.manifest` 換成 set 的 tag。

   → 合併。
2. **PR-N** 節點：
   - lib `armed-tenants.sh`；
   - `batman-slot` 與 `platform-ab.sh` 清、寫；
   - autocommit 只讓記為 OK 的 tenant 擋，提交、退版時刪；
   - halow-status 加一行；reset 清。

   → 合併。
3. 擁有者在 main dispatch `ots-images.yml`。產出：
   - artifact：三個 tar、`images.sha256`／`.size`／`.source`／`.tags`、SBOM；
   - 證明：tar 與四個清單檔各一份。
4. 發布腳本：下載、驗證明、gzip，上傳 Batman-P release `<set>`；印出 `ots/<set>/` 給擁有者 commit；印出四個檔。
5. **PR③**（B 組之後）：`release_sign.py` 的 lint 拆分、R1 分段、R11-OTS、`record()`。另有 Batman-P `cve-collect` 讀者 PR。→ 合併。
6. **PR②**：`deploy/ots/images.{sha256,size,source,tags}`、Makefile 四行。→ 合併。
7. firmware 改 pin → 建置 → `release_sign.py`：R1 列出輸入變動，R11-OTS 一次核對 → S 簽 → 紀錄。
8. 做卡：`P6_IMAGES` 用 Batman-P release `<set>`；card405 驗 S、比對、量空間、放進 p6。
9. 節點：既有 firstload；之後每次 OTA 上膛時清掉舊紀錄、寫新紀錄。

### 4.1 OTS 映像在 CI 建（`.github/workflows/ots-images.yml`，Batman）

**專用目錄 `deploy/ots/image/`**（建置 context 就是這個目錄，經 PR 改）

| 檔 | 內容 |
|---|---|
| `Dockerfile` | 從 `deploy/ots/` 搬來。`FROM python:3.13@sha256:…`；apt 釘一個快照時間點；OTS 分兩段裝：`build-requirements.lock` 帶雜湊 → `pip wheel --no-deps --no-build-isolation`（完整 clone、帶 tag）→ `requirements.lock` 每行帶雜湊、`--require-hashes`；lock 記的 OTS commit 等於 `v<版本>^{}` |
| `build-requirements.lock`、`requirements.lock` | pip 雜湊模式 |
| `upstream.lock` | 一行一個：`<ref> <digest>`（postgis、rabbitmq） |
| `tools.lock` | 一行一個：`<名稱> <版本> <https 網址> <sha256> <最大位元組>`。名稱為 `dockerd`（官方靜態 tgz，含 containerd、runc、docker CLI）、`buildx`、`syft`。⚠️ 網址與內容實作時確認 |
| `set` | 一行，本組的名稱 `ots-<OTS 版本>-s<k>`，格式見 §6 `SET` |
| `.dockerignore` | `*`，再放行 Dockerfile 用到的檔 |

**set 與 tag**（擁有者決定 3，在建置之前定）
- OTS 的 tag 是 `batman/ots:<OTS 版本>-arm64-s<k>`，由 `set` 決定。
- 改 `deploy/ots/image/` 任何一個檔的 PR，要同時做三件事：
  1. 把 `set` 改成新名稱，`k` 比用過的都大；
  2. 把 `profile.yaml` 的 OTS `ref`、`chown_image` 換成新 tag；
  3. 重新產生 `ots.manifest`（`scripts/profile-to-manifest.py`）。
- 建置那個 commit 上的 tag，就是最後出貨的 tag。PR② 不改 tag。
- `profile.yaml`、`ots.manifest`、gateway、hardening **不是輸入**，改它們不必重建。
- `deploy/ots/build-arm64.sh` 留作 WSL 開發用，tag 也從 `set` 讀；CI 不呼叫它。

**輸入集合**
- 輸入集合 = `OTS_INPUTS_FLOOR` ∪ `scripts/ci/ots/inputs.txt` 的各行。
- **下限常數 `OTS_INPUTS_FLOOR`** 在 `release_sign.py`：`deploy/ots/image`、`.github/workflows/ots-images.yml`、`scripts/ci/ots`。
- repo 清單只能**加**路徑，格式見 §6。
- workflow 呼叫的每一支腳本都在 `scripts/ci/ots/` 下。

**觸發與權限**
- 觸發：
  - `pull_request`：只建、只測，不產生 set；
  - `workflow_dispatch`：只在 `refs/heads/main` 產生 set。
  - 沒有 `push`，沒有 `inputs`。
- 建置 job：`contents: read`。
- attest job：只在 `github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch'` 時執行，權限 `id-token: write`、`attestations: write`。
- `runs-on: ubuntu-24.04-arm`（`.github/workflows/ci.yml:429` 已用）。

**工作流程規則**

PR③ 把 `release_sign.py` 的 `lint_workflows` 拆成三個：`lint_generic`、`lint_release`（行為不變）、`lint_ots_images`。`lint_ots_images` 另外要求：
- 沒有任何 cache：
  - `actions/cache` 不收 `CACHE_GUARD` 例外；
  - 不准 `cache-from`、`cache-to`、`type=gha`；
  - 不准 `setup-*` 的 cache 輸入。
- `permissions:` 照上一段；`runs-on` 等於 `ubuntu-24.04-arm`。
- `run:` 裡的映像引用都帶 `@sha256:`。
- 觸發沒有 `push`、`pull_request_target`、`workflow_run`、`inputs`。
- attest job 的 `if:` 正好是上面那一句。
- 下載只准 `scripts/ci/ots/fetch-pinned.sh --lock deploy/ots/image/tools.lock <名稱>`。
- **不准 `uses: ./`**（本地 action 不在輸入集合的下限裡）。
- `run:` 只呼叫 `scripts/ci/ots/` 的腳本。
- `scripts/ci/ots/` 下的腳本，`source`、`.`、`import`、`exec` 的目標都在 `scripts/ci/ots/` 下。這是文字規則；Python 只准標準函式庫與同目錄的模組。

**lint 防的是我們自己的失誤**。蓄意的作者由 R11 的證明、下限與 R1 的人工審查處理（§15）。

**建置 job**
1. **起建置用的 dockerd**：
   - `fetch-pinned.sh` 依 `tools.lock` 取 dockerd 27.3.1 靜態版與 buildx；
   - 起 tgz 裡的 containerd：自己的 socket，root 在 `$RUNNER_TEMP`；
   - 再起 dockerd：`--containerd <那個 socket>`；`--data-root`、`--exec-root`、`--pidfile` 都在 `$RUNNER_TEMP`；自己的 `-H unix://` socket；`--storage-driver overlay2`；`--bridge=none`；`--iptables=false`；傳統映像庫（27.3.1 預設）；
   - 之後所有 `docker` 指令都 `-H unix://<這個 socket>`。
2. **一致性檢查**：
   - `set` 的格式；
   - `set` 的版本 = Dockerfile 的 OTS 版本；
   - 建置 commit 上 `ots.manifest` 的 OTS `IMAGE` = `batman/ots:<版本>-arm64-s<k>`；
   - postgis、rabbitmq 的 `IMAGE` = `upstream.lock` 的 ref。

   任何一項不符 → FAIL。
3. **postgis、rabbitmq**：照 digest 拉、`docker tag` 回 ref、`docker save`。
4. **OTS**：用釘的 buildx、context `deploy/ots/image/` 建，tag 由 `set` 決定，`docker save`。
5. **產出 `images/`**：

   | 檔 | 內容 |
   |---|---|
   | 三個 tar | — |
   | `images.sha256` | `sha256sum *.tar`，照檔名排序 |
   | `images.size` | 三個映像 `docker image inspect -f '{{.Size}}'` 的總和 |
   | `images.tags` | 三個 tar 的 `RepoTags` 聯集，排序、一行一個 |
   | `images.source` | 一行：`set=<set> run=<id> attempt=<n> commit=<40 hex> runner=<ImageOS/ImageVersion> engine=<docker version 的 Server 版本> engine_sha256=<tools.lock 那一行>` |

6. **SBOM**：
   - syft 由 `fetch-pinned.sh` 依 `tools.lock` 取；
   - 每個 tar 產一份 CycloneDX JSON；
   - `scripts/ci/ots/ots_sbom.py` 補寫：`specVersion` 必須是 `1.6`（不是就失敗）、`metadata.component.name` = tar 檔名、`metadata.component.version` = set、`metadata.properties` 加 `batman:tar-sha256`；
   - **公開 CI 不跑 grype**。
7. **讀者測試**：
   - 起**第二個**全新的 dockerd 27.3.1（空 data-root），`docker load` 每個 tar；
   - `docker version` 的 Server = `tools.lock` 的 dockerd 版本；`docker info` 的 containerd = tgz 那版；
   - 對建置 commit 上 `ots.manifest` 的每個 `IMAGE` 跑 `inspect`；
   - **`images.tags` 正好等於那份 `ots.manifest` 的 IMAGE 集合**；
   - OTS 版本字串 = `GATEWAY_OTS_VERSION`（gateway `check_ots_version`，`deploy/ots/gateway/batman_eud_gateway/app.py:317-327`）；
   - firstload 的載入段：照 `tests/prov-p2/firstload-gate-255.sh:18-19` 抽出、在 `busybox sh` 下跑，`docker` 指向第二個 dockerd；
   - 峰值量測：在照 §4.3 第 5 步算出大小的 loop ext4（`-m 0`）當 data-root 載入一次，記錄 `df` 峰值；失敗 → FAIL（T-O6）。
8. **artifact**：
   - `ots-images-<run>-a<attempt>`：`images/`；
   - SBOM 另一個 artifact，`retention-days: 5`（#108 O1）；長期那份在 Batman-P。

**attest job**
- 對三個 tar 與 `images.sha256`、`images.size`、`images.source`、`images.tags` 做 build provenance（SLSA L2）。
- R11 驗四個清單檔的證明。它們是小檔，簽章電腦不必下載 tar。
- tar 的證明給發布腳本與稽核用。

### 4.2 發布一組映像（`scripts/ots-images-publish.sh`，擁有者的電腦，一般使用者）

**權杖**
- fine-grained token：Batman-P `contents: write`（release 需要）、Batman `actions: read`。
- 放在 `~/.config/batman/ots-publish.token`（0600），腳本只以 `GH_TOKEN` 讀它。
- **照實寫**：
  - Batman-P 就是簽章紀錄的 repo（`release_sign.py:6`），`contents: write` 能改整個 repo；
  - 所以腳本**只上傳 release 檔**，`ots/<set>/` 由擁有者以自己的身分 commit；
  - 這台電腦本來就有完整權限的 `gh` 登入（X9）。token 不降低 X9 的風險，只讓「token 檔單獨外洩」時的範圍變小。

**步驟**
1. **驗來源**。任何一項不過、或 API 回 5xx → 停。
   - `images.source` 先驗格式（§6）；
   - 再 `gh run download <run>`；
   - `gh run view --json headSha,event,headBranch,path`：run 是 main 上 `ots-images.yml` 的 dispatch，`headSha` = `commit`；
   - `gh attestation verify` 每個 tar 與四個清單檔：`--repo`、`--signer-workflow …/ots-images.yml`、`--source-ref refs/heads/main`、`--source-digest <commit>`、`--deny-self-hosted-runners`。
2. **壓縮**：每個 tar `gzip -n -9`；超過 1.9 GiB 切成 `.partNN`（GitHub release 單檔上限 ⚠️ 實作前確認）。
3. **上傳**：release 名稱 **= set 名稱**（一個 set 一個 release）。
   - 不存在：建立、上傳全部。
   - 已存在：比對 release 裡的 `images.sha256`（解壓後 tar 的雜湊）：
     - 相同 → 只補缺的；
     - 不同 → 拒絕（同一個 set 只能有一組位元組；要重建就把 `set` 改成新的 `k`）。
   - 狀態不是 `uploaded` 的同名 asset（上次上傳中斷，⚠️ GitHub 行為實作時確認）→ 刪掉它、重傳。其他一律**不刪**。
4. **印出 `ots/<set>/`**：三份 `sbom-<名>.cdx.json` 與四個清單檔，寫到本機資料夾，給擁有者 commit 到 Batman-P。
5. **印出 PR② 的內容**：四個清單檔。

### 4.2a PR 檢查（`scripts/ci/ots/check-ots-images.sh`，`ci.yml` 一個 job，`actions: read`、`contents: read`，**建議性**）

這個 repo 的 PR 檢查不是必過的（`ci.yml:5`），PR 跑的也是它自己那一版的腳本。所以它**只是提醒**，綁定在 R11（§4.5）。輸入清單一律讀進陣列（`mapfile -t`），每行先驗 §6 的格式，再以 `git --literal-pathspecs diff --quiet … -- "${list[@]}"` 傳入；不用 `$(cat …)`。

1. **輸入與映像組不一致**（每個 PR）：
   - `images.source` 的 `commit` 到 HEAD 之間，輸入集合有變動 → **提醒**。job 摘要寫 `images stale: bump deploy/ots/image/set and rebuild before the next release`，不是紅燈。
   - 輸入有變但 `set` 沒變 → 提醒，摘要寫 `set not bumped`。
2. **動到 `images.*` 的 PR**。以下任一項 → 紅：
   - `images.source` 格式不對；
   - `gh run view` 不是 main 上 `ots-images.yml` 的 dispatch、沒成功、或 `headSha` ≠ `commit`；
   - artifact 的四個檔和 PR 裡的不相等；
   - GitHub API 5xx、artifact 過期。
3. **檔名與 tag**（`check-payload-manifest.sh` 新一段，由本檢查呼叫；`payload-manifest-sync.yml` 的 `paths:` 也加 `deploy/ots/images.*`、`deploy/ots/image/**`）：
   - `images.sha256` 的檔名照契約；
   - `images.tags` = `ots.manifest` 不重複的 `IMAGE` 集合。
4. **缺檔**：
   - `images.source` 缺（還沒有第一組）→ 只跑第 3 步；
   - `images.sha256` 存在而 `images.source` 缺 → 紅。

### 4.3 燒卡（`scripts/lib/card405.sh`，新參數 `P6_IMAGES`）

`P6_IMAGES=<一個資料夾>`，選填；不給就和今天一樣。

1. **只在 S 驗過時允許**：
   - `TRUST` 是 rel 或 bench；`other`／`UNVERIFIED` → 拒絕；
   - `REPAIR_P1=1`、`P6_PAYLOAD` 有值 → 拒絕。
2. **讀清單**：從已驗 S 的 `root.squashfs` 以 `unsquashfs -cat` 逐檔讀：
   - `usr/share/batman/payload-images/opentakserver/images.sha256`、`images.size`；
   - `usr/share/batman/payload-golden/opentakserver/ots.manifest`。

   每個 channel 都當不可信輸入：大小上限（各 64 KiB）、格式（sha256sum 兩欄、檔名契約、整數）。任何一個缺或不對 → 拒絕。
3. **取得 tar**：
   - `SUDO_USER` 有值，且 `id -u "$SUDO_USER"` ≠ 0，否則拒絕。`wsl -u root` 開的 shell 沒有 `SUDO_USER`，照設計拒絕。
   - 以使用者身分列出 `P6_IMAGES`，並以使用者身分執行 `sudo -u "$SUDO_USER" sh -c 'cat -- "$@" | gunzip' sh <分段…>`；分段照數字排序。
   - root 只收標準輸出，寫進 `$TMP`（磁碟上、0700）；不打開使用者的路徑、不解析 gzip。
   - 每個 tar 上限 `2 × images.size`，有逾時。
   - `$TMP` 開頭要有 `3 × 2 × images.size` 的可用空間，寫入時邊寫邊檢查。
   - 子程序 pid 記下，cleanup 收。
4. **比對**（root 的副本）：
   - tar 集合與 `images.sha256` 完全相同，每個 SHA-256 相等；
   - 之後才以 `tar -xOf <tar> manifest.json`（上限 1 MiB）交給 `python3 -I` 的小解析器取 `RepoTags`；
   - 聯集等於 `ots.manifest` 的 `IMAGE` 集合，每個 tar 至少一個。
5. **p6 大小**：
   - T＝tar 總大小；I＝`images.size`；M＝最大的單一 tar（`docker load` 的暫存，moby `load.go`）。
   - 預設 `P6_MIN = ceil((T + I + M) × 1.03 / MiB) + 2048`。
     - 1.03：inode 表約 1.56% 加 journal；
     - `-m 0`，所以沒有保留塊；
     - 2048：log、state、crash、canary 的 16 MiB 門檻（`batman-autocommit:132`）與 docker 其他暫存。
   - `P6_MB` 沒給 → 用 `P6_MIN`；給了而小於 → 拒絕。
   - 卡的映像 `4016 + P6_MB + 2` MiB 大於 28672 MiB → 拒絕（32 GB 卡的實際容量 ⚠️ 用手上的卡量）。
   - **放進 tar 之後再量一次**：p6 `df` 的可用空間 ≥ I＋M＋2048 MiB，否則拒絕。
   - 估計：P6_MIN ≈ 15 GiB、映像 ≈ 19 GiB。
6. **寫入 p6**（`mkfs.ext4 -m 0`）：
   - `apps/opentakserver/images/`（root、0755）放 tar（0644）與 `manifest.sha256`（內容 = 已簽的 `images.sha256`）；
   - `apps/opentakserver/ots.manifest` 從已簽的 golden 複製，0644 root；
   - 其他設定不放，由節點 refresh 補齊（`95-batman-storage:510-530`）。
7. **輸出**：
   - rel：`P6: <n> images preloaded, verified against payload-images/opentakserver/images.sha256 (signed with the image); OTS needs a Pi 4 with 8 GB and a card >= 32 GB`；
   - bench：`… (bench: test root T, public — not an authenticity check)`。

**旁路**：沒有。

### 4.4 `build-board.sh --card-only` 在 Pi 4 走新格式（firmware）

- **建置時**（非 root）：以樹的擁有者身分、清掉 `GOOS`／`GOARCH`，`go build` 主機版 `batman-relverify`；`--card-only`（root）把它傳成 `RELVERIFY`。
- **第 9 步 Pi 4**：
  - 傳 `PAYLOAD`、`MANIFEST`、`EEPROM="${EEPROM:?…}"`、`RELVERIFY`、`P6_IMAGES`；
  - 不傳 `ROOTFS`／`BOOTDIR`／`P6_PAYLOAD`；
  - 跑新格式不變式（N1–N6）。
- `bcm2710` 加 `P6_IMAGES` → 拒絕。

### 4.4a 韌體裡的清單（`feed/batman-payload-host/Makefile`）

`batman-payload-ots` 的 install 在 PR② 加：
```
$(INSTALL_DIR)  $(1)/usr/share/batman/payload-images/opentakserver
$(INSTALL_DATA) ../../deploy/ots/images.sha256 $(1)/usr/share/batman/payload-images/opentakserver/images.sha256
$(INSTALL_DATA) ../../deploy/ots/images.size   $(1)/usr/share/batman/payload-images/opentakserver/images.size
$(INSTALL_DATA) ../../deploy/ots/images.source $(1)/usr/share/batman/payload-images/opentakserver/images.source
$(INSTALL_DATA) ../../deploy/ots/images.tags   $(1)/usr/share/batman/payload-images/opentakserver/images.tags
```
**不在** `payload-golden/`。refresh、`chk_golden`、guardian 的 `GOLD` 都只看 `payload-golden`（`95-batman-storage:505-506`；`scripts/daily-validation.sh:615-640`；`payload-guardian-run.sh:28`），節點上沒有讀者。

讀者：`card405.sh`；`check-payload-manifest.sh` §3（`:59-66`）；R11（§4.5）；`record()`。

### 4.5 簽章時（`scripts/lib/release_sign.py`，PR③，在 #405 B 組之後，同一檔）

**R11-OTS 是 OTS 映像組唯一的核對點**：離線讀取，加上和 R2–R6 同一個參數化的 `gh attestation verify` 迴圈；任何一項不過就拒簽。韌體裡沒有 `payload-images/opentakserver/`（還沒有第一組）→ 整段跳過，紀錄寫 `ots: none`。否則依序：

1. **讀**已驗 rootfs 的四個清單檔（`c.rootfs_cat`，各 64 KiB，格式見 §6）。
2. **驗證明**：四個檔各寫到暫存檔，各跑一次 `gh attestation verify <檔> --repo winson3QQ/Batman --signer-workflow winson3QQ/Batman/.github/workflows/ots-images.yml --source-ref refs/heads/main --source-digest <commit> --deny-self-hosted-runners --format json`。
   - 述詞（參數化的 `ATT_PREDS`）：
     - `sourceRepositoryDigest` = `commit`；
     - `sourceRepositoryRef` = `refs/heads/main`；
     - `buildConfigURI` 與 `buildSignerURI` = `ots-images.yml@refs/heads/main`；
     - `buildTrigger` = `workflow_dispatch`；
     - `runnerEnvironment` = `github-hosted`；
     - `runInvocationURI` = `…/actions/runs/<run>/attempts/<attempt>`；
     - subject 的 sha256 = 這個檔在 rootfs 裡的位元組的 sha256。
   - 一次就核對了四個檔，內容包括 `set`、`engine=`、大小、tag 集合：**都是那個 commit 上的 `ots-images.yml` 寫出來的**。
3. **commit 的位置**：`commit` 在 Batman `origin/main` 上，而且是 R8 pin 的祖先（`is_ancestor`，`release_sign.py:107`）。
4. **輸入沒變**：
   - 集合 = `OTS_INPUTS_FLOOR` ∪ pin 那一版 `scripts/ci/ots/inputs.txt` 的各行；
   - 清單整檔 ≤ 4 KiB，每行符合 §6 的正則，任何一行不合 → 拒簽；
   - `git --literal-pathspecs diff --quiet <commit> <pin> -- <集合>`，不相等 → 拒簽（「映像組比輸入舊：改 `set`、重建」）；
   - 下限由本程式決定，所以清單的增刪、pathspec magic 都動不到下限。
5. **lint**：`lint_generic`＋`lint_ots_images` 對 **`commit` 那一版**的 workflow 與 `scripts/ci/ots/` 跑（`c.file_at(c.bm, commit, …)`）。
6. **dockerd 版本**：以下三者要相等，任何一個讀不到或不等 → 拒簽：
   - `c.file_at(c.bm, commit, "deploy/ots/image/tools.lock")` 的 `dockerd` 那一行的版本（第 4 步保證到 pin 都沒變）；
   - `images.source` 的 `engine=`（已證明）；
   - rootfs `usr/lib/opkg/info/dockerd.control` 的 `Version:` 去掉 `-r<n>`（⚠️ 換成 apk 時路徑不同，那時讀不到 → 拒簽）。
7. **Batman-P 那一組**：records clone 裡 `ots/<set>/images.sha256` 與 `ots/<set>/images.tags` 存在，而且和 rootfs 的位元組相同。缺 → 拒簽（「先把 ots/<set>/ commit 到 Batman-P」）。
8. **tag 綁定**：rootfs `payload-golden/opentakserver/ots.manifest` 不重複的 IMAGE 集合 = rootfs `images.tags`（已證明）；不等 → 拒簽。`ots.manifest` 不是輸入，它和映像的關係在這裡綁住。
9. **同名同位元組**：
   - 掃 `sign-records.jsonl` 每一筆 `ots_set` 等於本組的紀錄；
   - 它的 `releases/<v>/ots-images.sha256` 先對那一筆 `sha256` 欄位裡的雜湊，再和本組比；
   - 不同 → 拒簽（「同一個 set 名稱出現兩組位元組」）。
10. **IMAGE 集合與上一版比**：
    - 上一版從 `releases/<prev>/ots.manifest` 讀，先對 `c.prev`（擁有者的 log）裡這個檔的雜湊；
    - 上一版沒有這個檔（本版之前簽的）→ 從 `c.prev["feed"]` 那個 Batman commit 讀；
    - 上一版是 `ots: none` 或第一次發版 → 不比；
    - 不同 → 拒簽，除非 `--allow-ots-image-change`。

**R1 的清單**：除了既有的韌體、Batman 清單，另起兩段。
- **第一段**：`<起點>..<commit>` 之間動到輸入集合的 commit，也就是建出這組映像之前的變動，含「改了又改回」的那一次。起點依序取：
  1. 上一筆紀錄的 `ots_source_commit`；
  2. 上一筆紀錄的 Batman pin（`c.prev["feed"]`）；
  3. `--first-start` 時取輸入集合的完整歷史，從第一個 commit 起，行數照實印。
- **第二段**：`<commit>..<pin>` 動到輸入集合的 commit。第 4 步保證這段是空的，印出來讓擁有者看到。
- 另外：pin 那一版的 `scripts/ci/ots/inputs.txt` 與上一版不同時，整份差異印在 R1。

**`record()`**
- 在 `releases/<v>/` 多寫：`ots-images.sha256`、`.size`、`.source`、`.tags`（rootfs 的位元組）、`ots.manifest`、四份 `attestation-ots-*.json`。
- `record.json` 的 `sha256` 欄位加這六個檔的雜湊。
- 再加 `ots_set`（set 或 `none`）、`ots_source_commit`、`allow_ots_image_change`（true／false）。

### 4.5a CVE 報告的讀者（Batman-P `scripts/cve-collect.py`，#108 ⑤ 的分支 `test/108-cve-collect`）

- `SPARSE`（`cve-collect.py:33`）與 `cve-report.yml:23-30` 的 sparse 清單都加 `ots/`（self-check `:124-125` 要兩者相同）。
- 新正則 `SET`（§6），不沿用 `VER`（`:31` 要求數字開頭）；set 名稱不合 → 報告紅。
- 沒有 `ots_set` 的紀錄（本版之前簽的）＝`none`。
- **每一筆 `ots_set` ≠ `none` 的紀錄**都要通過以下檢查，缺任何一項 → 報告紅。`cve-collect` 沒有退役機制，所以這是每一筆，永遠如此。
  - 有 `ots/<set>/`；
  - 它的 `images.sha256` 等於 `releases/<v>/ots-images.sha256`；
  - `images.sha256` 的每一行都有一份 SBOM；
  - SBOM 的 `batman:tar-sha256` 等於那一行；
  - `check_sbom(b, <set>)` 通過：`specVersion` 1.6，`metadata.component.version` = set。
- v4 的 `ots/retired.txt` **拿掉**。版本退役是另一個設計，在 #405 清單留一行構想。
- 現有節點上 WSL 建的那組（tag `1.7.13-arm64`）不在任何紀錄裡。照 #108 的做法放 `field/ots-wsl-<sha12>/`（擁有者手上有那組的話），否則列殘餘（§16）。

### 4.6 合併順序與各 PR 驗什麼

| 順序 | PR | 驗什麼 | 這時真機跑過沒 |
|---|---|---|---|
| 1 | Batman PR①：`deploy/ots/image/`（含第一個 `set`）、`ots-images.yml`、`scripts/ci/ots/`、card405 的 `P6_IMAGES`、`profile.yaml`／`ots.manifest` 換新 tag、`.gitattributes`、測試 | T-O1–T-O3、T-O5、T-O6、T-C1–T-C7、T-L1、T-Q1 | 否 |
| 2 | Batman PR-N：`armed-tenants.sh`、`batman-slot`、`platform-ab.sh`、`batman-autocommit`、`halow-status`、`reset.go`、測試 | T-N1–T-N8、T-A1 | **要**：45d7 上 T-N5（真 OTA，兩條上膛路） |
| 3 | （合併後）main dispatch → 發布 → 擁有者 commit `ots/<set>/` | T-P1、T-K1 | 否 |
| 4 | Batman PR③（B 組之後）：參數化述詞、lint 拆分、R1、R11-OTS、`record()`；Batman-P `cve-collect` 讀者 PR | T-O4、T-S1–T-S5、T-B1 | — |
| 5 | Batman PR②：`deploy/ots/images.*`、Makefile 四行 | T-Q1；T-S5 | 否 |
| 6 | firmware：改 pin、`build-board --card-only` | T-F1、T-F2 | 否 |
| 7 | （出貨映像）簽章 → 做卡 → 45d7 T-R1 | T-R1 | **是** |

- **PR③ 在 PR② 之前**（B-m1）：PR③ 遇到沒有 `payload-images/` 的韌體會整段跳過，先合沒有影響；反過來，就會有一段時間簽出帶映像組、卻沒有任何綁定檢查的韌體（T-S5 的負對照）。PR③ 排在 B 組之後，所以 PR② 也要等 B 組。
- **PR①** 換了 OTS 的 tag，但沒有 `images.*` 就不能預載。現有節點上的映像 tag 仍是舊的；PR① 之後的韌體 OTA 到現場，OTS 會因為找不到新 tag 而 DRIFT。這是「換組」的情況，R11 第 10 步預設拒簽（§8、§17）。所以 PR① 合併之後、第一組出貨之前，帶 OTS 的韌體都要 `--allow-ots-image-change` 才簽得出，這點照實告訴擁有者。
- **PR-N** 改節點行為，和映像無關，可以先合；它要在第一批預載卡出貨的韌體裡。

### 4.7 節點：OTA 提交只看「這次更新弄壞的」tenant（擁有者決定 1）

**新的儲存值** `/opt/batdata/state/ota-armed.tenants`
- 在 p6，0600 root；寫法照 `ota-armed.mesh`：tmp＋`mv`＋`sync`，再讀回比對。
- 格式：
  ```
  v1 <boot_id 前 8 碼> <目標 slot>
  <tenant> OK|DRIFT|NONE
  …
  ```

**新 lib `/usr/lib/batman/armed-tenants.sh`**：做法照 `meshjoin.sh`、`bootfacts.sh`，由呼叫者 `.` 進來（`platform-ab.sh:49-54` 已經這樣用）。

`armed_tenants_clear`
- `rm -f` 正式檔與 `.tmp`。
- p6 沒掛 → rc 0（沒有東西可清）。
- 刪不掉 → rc 1。

`armed_tenants_write <slot>`
1. **列出 tenant**：每個 `/opt/batdata/apps/*/` 有 `*.manifest` 的目錄。名字不合 `[a-z0-9][a-z0-9_-]{0,31}` 的**跳過**；讀者會把不在檔裡的 tenant 當成要擋。
2. **等新的 verdict**，不看牆上時間：
   - 記下每個 `$RUNDIR/batman-payload-<t>-drift.json` 的「inode＋mtime」（busybox `stat -c '%i %Y'`；沒有就記「無」）；
   - 每秒看一次，最多 35 秒，以 `/proc/uptime` 計；guardian 每 30 秒用 tmp＋`mv` 換一次檔（`payload-guardian-run.sh:12`、`:43-45`），所以這一對會變；只比「是否不同」、不比新舊，所以時鐘往前或往後跳都不影響；inode 號碼被重用時 mtime 仍不同（同一秒內重用的情況 ⚠️ 照實列為實作細節，T-N1 加一列）；
   - 換過的檔是一般檔、不是連結，而且是 `"status":"OK"` → 記 `OK`；
   - 換過、但不是 OK → 記 `DRIFT`；
   - 35 秒內沒換過（guardian 沒在跑、或還沒發過）→ 記 `NONE`。
3. **寫檔**：寫出、`mv`、`sync`、讀回比對。失敗 → rc 1，並刪掉 `.tmp`。

**誰清、誰寫**

| 上膛路 | 清 | 寫 | 理由 |
|---|---|---|---|
| `cmd_arm`（App／helper 的 `arm`） | 開頭（`slot_lock` 之後、檢查之前）；清不掉 → `die`，和 mesh 紀錄同等級 | 檢查通過後，緊接 `arm_mesh_record`；寫不出 → `warn`，照樣上膛（試用時全擋 = 今天的行為） | 上膛那次開機在已提交的槽，健康就是「更新前」 |
| `cmd_disarm` | 是 | — | 撤銷上膛，紀錄不能留給同一次開機的下一次上膛 |
| sysupgrade stage 1（`platform-ab.sh` `_ab_arm_mesh`，`:107-123`，Pi 4 收 #405 payload `:161-166`，stage 2 是 `batman-slot apply`） | 和 mesh 紀錄的 `rm -f` 同一處；清不掉 → `REFUSING`（同 `:87`） | 和 mesh 紀錄同條件（真的 sysupgrade、`upgraded` 存在），在 mesh 紀錄之後；寫不出 → 記一行，照樣進 stage 2 | stage 1 時服務還在跑，guardian 還在發 verdict |
| try-other（boot-tidy 開機早期，`batman-slot:1515`） | 是；清不掉 → `try_no tenants-record` | **不寫** | 開機早期 guardian 還沒發 verdict，寫了會是全 NONE（全不擋），那是行為改變；不寫 → 全擋 = 今天 |
| `cmd_apply`（stage 2 或手動） | 不清 | 不寫 | stage 2 要用 stage 1 寫的紀錄；手動 `apply` 沒有紀錄 → 全擋 |

**讀者：`batman-autocommit`**（試用槽，新程式）
- 開機讀一次，和 `ota-armed.mesh` 同一處。
- **採用條件**，全部成立才採用：
  - 第一行是 `v1`；
  - boot_id 等於 boot-reasons 的倒數第二行（上膛那次開機，同 `:489-490`）；
  - slot 等於這次的 slot；
  - 每行格式對，tenant 名稱合字元集，整檔 ≤ 4 KiB，是一般檔。
- **採用時**：

  | 紀錄 | 做法 |
  |---|---|
  | `OK` | **照今天擋**（drift 要 OK） |
  | `DRIFT`／`NONE` | **不擋**；每次開機寫三處：`log` 一行 `payload <t>: not gating — unhealthy when the OTA was armed (<狀態>)`、`aclog "TENANT-NOGATE boot=<8> slot=<s> t=<t> armed=<狀態>"`（p6 `autocommit.log`，持久）、`otalog AC TENANT-NOGATE t=<t> armed=<狀態>` |
  | 檔裡沒有的 tenant | 擋（這次更新才出現的，或名字不合被跳過的） |

- **不採用**（缺、boot_id 不符、格式錯、讀不到）→ 全部擋，記一行 `tenants: no usable ota-armed.tenants — every tenant gates (fail-closed)`。
- **刪**：
  - 提交時，和 `ota-armed.mesh` 同一行（`:697`）；
  - 退版時，和 `ota-armed.mesh` 同一處（`:249`，DRY 之後）；
  - `reset.go:189` 的清單加它。
- 既有規則都不變：
  - firstload 閂（`:611`）；
  - docker 引擎與 canary（`:594-606`、`:678`）；
  - 「試用中健康的 tenant 當掉就退版」（274 §12.13）。

**halow-status**：讀 ota-trace 的地方（`:239`、`:262-263`，審查 A）多認 `AC TENANT-NOGATE`。最近一次 OTA 有這種行時，顯示一行 `ota: last update did not wait for <t> (unhealthy when armed)`。

**為什麼是上膛時**
- 上膛那次開機跑的是已提交的槽，它的 tenant 健康就是「更新前」；試用槽開機時，tenant 的狀態已經是「更新後」。
- `ota-armed.mesh` 已經用同一個時點、同一個採用條件解決「更新前的網路狀態」。這裡照搬，連清除的時點也一樣。

## 5. 擁有權

| 資源 | 唯一寫入者 | 讀者（唯讀） |
|---|---|---|
| `deploy/ots/image/`（含 `set`、各 lock） | 開發者經 PR | `ots-images.yml`；PR 檢查；`release_sign.py` R1、R11（第 4–6 步） |
| `scripts/ci/ots/`（含 `inputs.txt`） | 開發者經 PR | workflow；PR 檢查；R11（第 4、5 步） |
| `OTS_INPUTS_FLOOR` | 擁有者（`release_sign.py`，改它的 commit 出現在 R1） | R11 |
| `profile.yaml`、`ots.manifest`（tag 隨 `set` 改） | 開發者經 PR | CI 一致性檢查；韌體建置；`card405.sh`；R11 第 8、10 步 |
| `deploy/ots/images.*` | 開發者經 PR②（內容來自 CI） | 韌體建置；PR 檢查 |
| CI artifact、SBOM artifact | `ots-images.yml` 建置 job | 發布腳本；PR 檢查 |
| Actions cache | 其他 workflow（`app-tests.yml:49`、`release-scan.yml:17`） | 本 workflow 不讀（lint） |
| 證明 | attest job | 發布腳本；**R11**；`record()` |
| Batman-P release `<set>` | 發布腳本（只補；只刪未完成的 asset） | 擁有者下載給 `P6_IMAGES` |
| Batman-P `ots/<set>/` | **擁有者**（commit 發布腳本印出的內容） | R11 第 7 步；`cve-collect.py` |
| Batman-P `releases/<v>/ots-*`、`ots.manifest`、`record.json` 的 OTS 欄位 | `release_sign.py` `record()` | R11 第 9、10 步（之後的版本）；`cve-collect.py` |
| 韌體 `payload-images/opentakserver/` | 韌體建置 | `card405.sh`；R11；`record()` |
| root 的副本（`$TMP`） | `card405.sh` | `card405.sh` |
| 卡上 p6 `apps/opentakserver/ots.manifest` | 交接：`card405.sh`（做卡）→ 第一次開機起 95 `refresh_payload_config` | payload-run、guardian、autocommit |
| 卡上 p6 `apps/opentakserver/images/` | 交接：`card405.sh`（做卡）→ 第一次開機起 firstload | dockerd |
| p6 `state/ota-armed.tenants` | **一個 lib**（`armed-tenants.sh`），由下表的呼叫點使用 | `batman-autocommit` |

`ota-armed.tenants` 的呼叫點全列：

| 呼叫點 | 動作 | 跑在哪 |
|---|---|---|
| `batman-slot` `cmd_arm` | 清，再寫 | 已提交槽，`slot_lock` 內 |
| `batman-slot` `cmd_disarm` | 清 | 已提交槽，`slot_lock` 內 |
| `batman-slot` try-other | 清 | 已提交槽，boot-tidy，`slot_lock` 內 |
| `platform-ab.sh` stage 1 | 清，再寫 | 已提交槽，sysupgrade 的程序 |
| `batman-autocommit` 提交（`:697`）、退版（`:249`） | 刪 | 試用槽 |
| `reset.go` | 刪 | helper 的 reset，之後重開機 |

時間上：
- 前四個都在已提交的槽，上膛的人只有一個；
- sysupgrade 與 helper 的 `arm` 同時跑，是既有的「兩條上膛路同時跑」的情況，mesh 紀錄也一樣，本設計不新增；後寫的贏，兩份都是「這次開機、更新前」的量測；
- autocommit 在試用槽；reset 之後重開機。

同一次開機不會同時是上膛與試用。

## 6. 契約

| 介面 | 寫者 / 讀者 | 格式與何時有效 | 缺、舊、格式錯 | 誰寫得到 | 對面讀者的測試 |
|---|---|---|---|---|---|
| `deploy/ots/image/set` | PR / CI、R11（經 `images.source`） | 一行，`SET = ^ots-[0-9]{1,3}(\.[0-9]{1,3}){1,3}-s[1-9][0-9]{0,5}$`；版本 = Dockerfile 的 OTS 版本 | 不合、版本不等 → CI FAIL | repo 寫權 | T-O2 |
| `deploy/ots/image/tools.lock` | PR / `fetch-pinned.sh`、R11 第 6 步 | 一行 `<名稱> <版本> <https 網址> <64 hex> <最大位元組>`；名稱 `[a-z0-9-]+`、版本 `[0-9.]+` | 缺一行、雜湊錯 → CI FAIL；R11 讀不到 `dockerd` → 拒簽 | repo 寫權 | T-O1、T-S4 |
| `deploy/ots/image/upstream.lock` | PR / CI | 一行 `<ref> <sha256:64 hex>` | 不符 → CI FAIL | repo 寫權 | T-O1 |
| `scripts/ci/ots/fetch-pinned.sh --lock <lock> <名稱>` | workflow / 自己 | 只准 https；寫進新建的暫存目錄；超過最大位元組就停；雜湊對了才 `chmod`、才能執行；不符 → 非零結束，什麼都不留 | 同左 | repo 寫權 | T-O1 |
| `scripts/ci/ots/inputs.txt` | PR / R11、PR 檢查 | 整檔 ≤ 4 KiB；每行 `^(deploy/ots/image|scripts/ci/ots)(/[A-Za-z0-9._-]+)*/?$` 或 `^\.github/workflows/[A-Za-z0-9._-]+\.ya?ml$`；不准 `:` 開頭、萬用字元、`..` | 任何一行不合 → 拒簽、PR 紅；**只能加**（下限在程式裡） | repo 寫權 | T-S4 |
| `images.sha256` | CI → PR② → 韌體 / `card405.sh`；R11；`record()`；PR 檢查 | sha256sum 兩欄、檔名契約、照檔名排序；LF（`.gitattributes -text`） | 缺 → 不能預載；格式錯 → 拒絕；證明不符 → 拒簽 | repo 寫權；最後是 R11 證明＋S | T-C1、T-S4、T-Q1 |
| `images.size` | 同上 / `card405.sh`、R11 | 一個十進位整數 | 缺或錯 → 拒絕；證明不符 → 拒簽 | 同上 | T-C1、T-C5、T-S4 |
| `images.tags` | 同上 / R11 第 7、8 步、PR 檢查 | 排序、不重複，一行一個 `<repo>:<tag>`，`[a-z0-9./_-]+:[A-Za-z0-9._-]+` | 不等於 `ots.manifest` 的 IMAGE 集合 → 拒簽、PR 紅 | 同上 | T-S4、T-Q1、T-O2 |
| `images.source` | 同上 / R11、PR 檢查、發布腳本 | 一行 `key=value`：`set`（`SET`）、`run`、`attempt`（數字）、`commit`（40 hex）、`runner`（`[A-Za-z0-9._/-]+`）、`engine`（`[0-9]+\.[0-9]+\.[0-9]+`）、`engine_sha256`（64 hex）；進 shell 前驗格式 | 缺而有 `images.sha256` → PR 紅、拒簽；證明不符 → 拒簽 | 同上 | T-S4、T-Q1 |
| 四個清單檔的證明 | attest job / R11、發布腳本 | GitHub artifact attestation（Sigstore bundle），每檔一份 | 沒有、述詞不符 → 拒簽 | GitHub OIDC（B17） | T-S4 |
| `OTS_INPUTS_FLOOR` | 擁有者 / R11 | `release_sign.py` 的常數 | — | 改它的 commit 出現在 R1 | T-S4 |
| `ots.manifest` 的 `IMAGE` 集合 | PR / `card405.sh`、payload-run、`chk_golden`、R11 | 既有格式；OTS tag `batman/ots:<版本>-arm64-s<k>` | tar `RepoTags` 不符 → 拒絕；≠ `images.tags` → 拒簽；和上一版不同 → 拒簽（除非旗標） | 同上 | T-C1、T-S3、T-S4 |
| tar `RepoTags` | CI / `card405.sh`、節點 dockerd | docker-archive（27.3.1 傳統映像庫） | 不符 → 拒絕 | CI | T-O2、T-R1 |
| rootfs `dockerd.control` `Version:` | 韌體建置（opkg） / R11 | `27.3.1-r3` | 讀不到或 ≠ `tools.lock` → 拒簽 | 韌體建置 | T-S4 |
| OTS 版本字串 | CI / gateway `check_ots_version` | = `GATEWAY_OTS_VERSION` | 不等 → CI 擋 | CI | T-O5 |
| p6 `images/manifest.sha256` | `card405.sh` / firstload | = 已簽清單 | firstload 既有 | — | T-C2 |
| p6 `ots.manifest` | `card405.sh` → 95 / payload-run | = golden；0644 root | 95 每次開機照 golden 刷新 | — | T-C2 |
| `P6_IMAGES` | 擁有者 / `card405.sh` | 資料夾 | 缺、多、壞壓縮 → 拒絕 | 燒卡電腦上的一般使用者 | T-C1、T-C3 |
| `EEPROM`（`--card-only`） | 操作員 / `card405.sh` | `<timestamp> <sha256>` | 缺 → 拒絕 | 操作員 | T-F1 |
| Batman-P `ots/<set>/sbom-*.cdx.json` | 擁有者 commit（CI 產出） / `cve-collect.py` | CycloneDX 1.6；`metadata.component.name` = tar 檔名、`.version` = set；屬性 `batman:tar-sha256` | 缺、不符 → 報告紅 | Batman-P 寫權 | T-B1 |
| Batman-P `ots/<set>/images.sha256`、`images.tags` | 擁有者 commit / R11 第 7 步、`cve-collect.py` | 同韌體那份的位元組 | 缺或不同 → 拒簽；報告紅 | 同上 | T-S4、T-B1 |
| `releases/<v>/ots-images.*`、`ots.manifest`、`record.json` 的 `ots_set`、`ots_source_commit`、`allow_ots_image_change` | `record()` / 之後的 R11、`cve-collect.py` | 位元組 = 已驗 rootfs 的；雜湊在 `record.json` `sha256` | 雜湊不符 → 拒簽；上一版缺 `ots.manifest` → 從 `c.prev["feed"]` 讀；沒有 `ots_set` → `none` | 簽章電腦（發布 token 也寫得到，所以要對雜湊） | T-S3、T-B1 |
| `--allow-ots-image-change` | 擁有者 / R11 | 旗標，記進紀錄 | 沒給而集合不同 → 拒簽 | 擁有者 | T-S3 |
| p6 `state/ota-armed.tenants` | `armed-tenants.sh`（經 §5 的呼叫點） / `batman-autocommit` | §4.7；上膛那次開機寫，下一次開機（試用）讀 | 缺、boot_id 不符、格式錯 → 全部擋（fail-closed = 今天）；寫不出 → 上膛照做 | root（p6 `state/` 0700，#280）；容器沒有這個 bind（`254-h23-harness.md:383` F35） | T-N1–T-N4、T-N7 |
| 舊韌體上膛、新韌體試用（升級的第一次） | 舊 `batman-slot` 不寫 / 新 autocommit | — | 缺 → 全部擋 = 今天的行為 | — | T-N4 |
| `aclog TENANT-NOGATE`、`otalog AC TENANT-NOGATE` | autocommit / halow-status、擁有者 | 一行 `key=value` | halow-status 讀不懂 → 不顯示那一行（只是顯示） | root | T-N8 |

## 7. 指令 × 欄位

| 指令 | `deploy/ots/image/` | `images.*` | artifact | 證明 | Batman-P | 韌體 `payload-images/` | 卡 p6 | p6 `ota-armed.tenants` |
|---|---|---|---|---|---|---|---|---|
| PR① 合併（換 `set`） | 寫 | — | — | — | — | — | — | — |
| `ots-images.yml` PR | 讀 | — | 寫（不成 set） | — | — | — | — | — |
| `ots-images.yml` main dispatch | 讀 | — | 寫 | 寫 | — | — | — | — |
| PR 檢查 | 讀 | 讀 | 讀 | — | — | — | — | — |
| 發布腳本 | — | — | 讀 | 讀 | 寫 release（只補） | — | — | — |
| 擁有者 commit | — | — | — | — | 寫 `ots/<set>/` | — | — | — |
| PR② | — | 寫 | — | — | — | — | — | — |
| 韌體建置 | — | 讀 | — | — | — | 寫 | — | — |
| `release_sign.py` | 讀（commit、pin） | — | — | 讀 | 讀 `ots/`、`releases/`；寫 `releases/<v>/` | 讀（rootfs） | — | — |
| `card405.sh` `P6_IMAGES` | — | — | — | — | 讀（下載的 release） | 讀（已簽的） | 寫 | — |
| `batman-slot` arm | — | — | — | — | — | — | — | 清、寫 |
| `batman-slot` disarm、try-other | — | — | — | — | — | — | — | 清 |
| sysupgrade stage 1 | — | — | — | — | — | — | — | 清、寫 |
| `batman-autocommit`（試用） | — | — | — | — | — | — | — | 讀；提交、退版時刪 |
| 恢復原廠 | — | — | — | — | — | — | — | 刪 |

- 秘密：發布用 token（§4.2）。
- 網路：CI、發布腳本、簽章（`gh attestation verify`，和 R2–R6 相同）用到網路；做卡不連網。

## 8. 功能 × 功能

| 功能 A | 功能 B | 交互 | 規則 |
|---|---|---|---|
| p6 預載 | p6 第一次開機長大 | 長大失敗（fail-open）就停在 P6_MB，到下一次 OTA（3b 每個槽第一次開機重試，`95-batman-storage:342-346`） | 預設照峰值算，放入後再量（§4.3 第 5 步） |
| p6 預載 | 閘門 | 未認領不載；認領時 helper 跑 firstload（`applynode.go:451-458`） | 不變 |
| p6 預載 | golden 刷新 | 卡上只有 `ots.manifest`，refresh 補齊；`payload-images/` 不被 refresh | §4.4a |
| p6 預載 | autocommit canary | p6 剩不到 16 MiB → 失敗 | 2048 MiB 保留＋放入後量 |
| p6 預載 | Pi 4 記憶體 < 7000 MB | `payload-run` 拒絕起 OTS → guardian DRIFT；**上膛時記 DRIFT → 試用不擋 → OS 照常提交** | §4.7；做卡輸出寫「需要 8 GB」 |
| tar 被隔離 | autocommit | 同上：上膛時 DRIFT → 不擋 | §4.7 |
| 換一組映像（新 `set`、新 tag）的韌體 | autocommit | 上膛時 OTS 是 OK → 試用時新 tag 不在本機 → DRIFT → **退版**（這次更新弄壞了它） | R11 第 10 步預設拒簽；要簽加 `--allow-ots-image-change` |
| 改 `deploy/ots/image/`、`ots-images.yml`、`scripts/ci/ots/` | 現場節點 | 要新 `set` → 新 tag → 上一列 → **在映像送達機制做好之前，等於要重做卡** | §17 第 2 點 |
| 改 `ots.manifest` 的執行設定、gateway、hardening、README | R11 | **不是輸入**：不必重建、不換組；R11 第 8 步只要求 IMAGE 集合 = `images.tags` | §4.1 |
| 上膛時 tenant 剛好在 600 秒的當機窗內 | autocommit | 記為 DRIFT → 試用不擋 → 這次更新若弄壞它也會提交 | 接受（§16）；`autocommit.log`、ota-trace、halow-status 都寫出「沒等它」 |
| sysupgrade 上膛 | `cmd_arm` 上膛 | 兩條路都先清、都寫；同一次開機先 arm、再 disarm、再 sysupgrade → disarm 已清，sysupgrade 重寫 | §4.7 |
| try-other | autocommit | 只清不寫 → 全擋 = 今天 | §4.7 |
| 被攻破、上膛時健康的 tenant | OS 安全更新 | 試用時讓自己 DRIFT → 每次退版 → OS 停在舊版（既有，274 §12.13） | 殘餘（§15、§16）；出口：試用中操作員 `batman-slot commit` |
| p6 預載 | p6 改 LUKS（金鑰 #111） | 之後改 LUKS 時預載要寫進加密的 p6 | 由 #111 決定 |
| p6 預載 | 恢復原廠（#255 ⑦） | 由 ⑦ 決定；`ota-armed.tenants` 由 reset 清 | §16 |
| `--card-only` | `REPAIR_P1=1` | 修卡不碰 p6 | 加 `P6_IMAGES` → 拒絕 |
| 改 `deploy/ots/image/` 的 PR | PR 檢查 | 提醒（不是紅燈）；簽章時 R11 第 4 步拒簽直到重建 | §4.2a、§4.5 |
| 節點 dockerd 升版（feed 換） | R11 | rootfs 版本 ≠ `tools.lock` → 拒簽，直到 `tools.lock` 跟上、換 `set`、重建 | §4.5 第 6 步 |
| PR③ 之前的 `release_sign.py` | 帶 `payload-images/` 的韌體 | 沒有任何 OTS 綁定檢查就簽得出 | 合併順序：PR③ 先、PR② 後（§4.6） |

## 9. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 安裝 / 第一次開機 | p6 空 | p6 有 tar 與 `ots.manifest`；95 補齊；認領、`valid` 後載入、guardian 起 | T-R1 |
| 第一次開機 p6 長大 `exit 1`（`95-batman-storage:276-278`） | — | 那次開機 p6 沒掛載、閘門擋住、不載入；下次開機重試 | 既有 |
| p6 沒長大（fail-open：`:281`、`:349-351`） | — | p6 = P6_MB，到下一次 OTA 重試；放入後量過可用空間 → 載入成功 | T-O6、T-C6、T-R1 |
| 一般開機 | — | tar 在 `loaded/`，firstload 不動作 | T-R1 |
| 關機、重開、載入中被打斷 | — | firstload 重試；dockerd 下次啟動把舊 `<data-root>/tmp` 改名後在背景刪（moby `prepareTempDir`；本節點 init 沒有 `DOCKER_TMPDIR`） | T-R1 斷電變體 |
| 升級（App 的 `arm`），映像 tag 不變、OTS 健康 | 不碰 p6；OTS 擋提交 | 上膛記 OK → 照今天擋 | T-N5 臂 a |
| 升級（App 的 `arm`），OTS 不健康（RAM、隔離、600 秒窗） | **每次退版** | 上膛記 DRIFT/NONE → 不擋 → 提交 | T-N5 臂 b、T-N2 |
| 升級（root sysupgrade，Pi 4） | 同上兩列 | stage 1 清、寫；同上兩列 | T-N5 臂 c、T-N1 |
| 升級，換了一組映像 | 退版 | 仍退版（上膛時 OK、試用時壞）；R11 預設拒簽 | T-S3、T-A1 |
| 升級的第一次：舊韌體上膛、v5 韌體試用 | — | 舊 `batman-slot` 不寫檔 → 全部擋 = 今天；之後的 OTA 才有新規則 | T-N4 |
| try-other | 全擋 | 清、不寫 → 全擋（不變） | T-N1 |
| 同一次開機：arm → disarm（或上膛失敗）→ sysupgrade／再 arm | — | disarm 與每條上膛路開頭都清 → 不會採用前一次的紀錄 | T-N3 |
| 降版到沒有 §4.7 的韌體 | — | 試用槽是舊 autocommit：不讀檔、全部擋（今天）；p6 的檔留著無害，下一次新韌體上膛時清掉 | T-N4 |
| 降版到沒有預載的韌體 | — | p6 映像照用；`payload-images/` 隨 rootfs 消失；舊 `card405.sh` 忽略 `P6_IMAGES`（輸出行可分辨） | §0a |
| 當機 / 當機迴圈 | — | firstload 失敗計數與隔離；autocommit 既有 | 既有 |
| 斷電（燒卡電腦） | — | `$OUT.part`；`$TMP` 由 trap 清；SIGKILL 留下 loop（§12） | T-C4 |
| 斷電（節點，清與寫之間、寫檔中） | — | 沒有檔或 `.tmp` → 不採用 → 全部擋 | T-N3 |
| 依賴重啟／不服務：GitHub、Sigstore | — | 發布、簽章時 API 無回應或 5xx → 停、拒簽（fail-closed）；做卡不受影響 | T-P1、T-S4 |
| 依賴重啟／不服務：guardian 沒在跑或卡住 | — | 上膛時等 35 秒沒有新 verdict → 記 NONE → 試用不擋 | T-N1 |
| 依賴升級：改 `deploy/ots/image/` | — | PR 提醒；R11 第 4 步拒簽直到換 `set`、重建、PR② | T-Q1、T-S4 |
| 依賴升級：節點 dockerd | — | R11 第 6 步拒簽直到 `tools.lock` 跟上 | T-S4 |
| 卡的大小 | — | 預載卡最小 32 GB；映像 > 28672 MiB 拒絕 | T-C5 |
| 各平台 | Pi 4 | Pi 4：`cmd_arm`、sysupgrade、try-other 三條上膛路都在上表；Pi 3 不做（`bcm2710` 拒絕；擁有者 12-12 不再量產支援） | T-F1、T-N1 |

## 10. 機制狀態機與閉環檢查

**儲存值**

| 值 | 在哪 | 存活 | 寫者 |
|---|---|---|---|
| `deploy/ots/image/set` | repo | 隨 commit | PR |
| `images.sha256`、`.size`、`.source`、`.tags` | repo → 每一版韌體的 rootfs | 隨韌體 | PR② |
| 證明 | GitHub＋Sigstore | 永久 | CI |
| Batman-P release、`ots/<set>/` | GitHub（私有） | 擁有者刪除前 | 發布腳本、擁有者 |
| `releases/<v>/ots-*`、紀錄欄位 | Batman-P | 永久 | `record()` |
| 卡上 p6 `images/` | 卡 → 節點 | 到 firstload 移走 | `card405.sh` → firstload |
| **p6 `state/ota-armed.tenants`（新）** | 節點 p6 | 跨開機（持久） | `armed-tenants.sh`（§5 的呼叫點）；刪：autocommit 提交與退版、reset |
| `$RUNDIR/batman-payload-<t>-drift.json` | 節點 RAM | 一次開機 | guardian（既有） |

**狀態**

節點的 OTA 機制，一個定義：「哪個槽在跑 × 是否試用 × `ota-armed.tenants` 的狀態」。沿用 `405-slot-states.svg` 基準，新增的用藍色畫在 `405-card-ots-flow.mmd` 的 S 圖。

| 狀態 | 儲存值 | 本設計改什麼 |
|---|---|---|
| C：已提交槽在跑、沒有上膛 | `ota-armed.tenants` 沒有，或是舊的（別次開機） | 無 |
| C-armed：已上膛、還沒重開機 | 檔 = 這次開機 boot_id，或沒有（try-other、寫不出、手動 `apply`） | **新：上膛路先清、再寫** |
| T：試用槽在跑 | 檔 = 上一次開機 boot_id，或不可用 | **新：依檔決定哪些 tenant 擋** |
| T→C'：提交 | 檔刪掉 | 新：刪檔 |
| T→C：退版 | 檔刪掉（同 mesh 紀錄） | 新：刪檔 |

**轉移**（新增或改變的，藍色）

| 從 | 條件 / 動作 | 到 |
|---|---|---|
| C | `[cmd_arm 檢查通過]` / 清、寫 mesh、寫 tenants、arm tryboot | C-armed |
| C | `[cmd_arm 檢查不過]` / 已清 → `die` | C（沒有檔） |
| C | `[sysupgrade stage 1 通過]` / 清 mesh 與 tenants、寫兩者；stage 2 `apply` → arm tryboot | C-armed |
| C | `[sysupgrade 在 stage 2 前失敗]` / 檔是這次開機的 | C（同一次開機若再上膛，開頭會清） |
| C | `[try-other]` / 清、寫 mesh、arm tryboot、reboot | C-armed（沒有 tenants 檔） |
| C、C-armed | `[cmd_disarm]` / 清、disarm | C |
| C-armed | `[重開機]` | T |
| C-armed | `[斷電／重開機而 tryboot 沒生效]` | C（檔的 boot_id 不再符合） |
| T | `[OS 健康 ∧ 每個「記為 OK 或沒記到」的 tenant drift OK ∧ mesh…]` / 提交、刪檔 | C' |
| T | `[逾時不健康]` / 刪檔、退版 | C |
| T | `[檔不可用]` / 全部 tenant 擋（今天） | 同上兩條 |

**循環**

| 循環 | 什麼讓它停 | 上限 |
|---|---|---|
| C → C-armed → T → 退版 → C → 再上膛… | 每次上膛要有人或 App 發起（既有）；try-other 由 p1 的 marker 限一次（既有，`batman-slot:1499`） | 人；try-other 一次 |
| （今天的）OTS 壞的節點每次 OTA 都退版 | **本設計拿掉**：上膛時記 DRIFT → 不擋 | — |
| 被攻破、上膛時健康的 tenant 每次試用都 DRIFT → 每次退版 | 人（操作員 `batman-slot commit` 或移走 tenant） | 人；既有，殘餘 |
| 等新 verdict 的迴圈 | uptime 35 秒 | 35 秒 |

沒有新的自動循環：`ota-armed.tenants` 只在上膛時寫、只在試用時讀一次。

**死路**：沒有新增。仍存在的：tar 全被隔離 → OTS 不起來。出口是重做卡，或人工放回 tar；OS 更新不再被它卡住。

**本輪狀態模型找到的**
1. 上膛時 tenant 在 600 秒當機窗內 → 記為 DRIFT 而不擋（§8、§16 接受）。
2. 從舊韌體升上來的第一次 OTA 沒有檔 → 全擋（§9、§17）。
3. sysupgrade 是第二條會寫的上膛路，try-other 是第三條（只清）。
4. 「同一次開機先 arm、上膛失敗或 disarm、再走另一條路」：v4 會採用舊紀錄。v5 在每條上膛路開頭、與 disarm 時都清。
5. 退版時跟 mesh 紀錄一起刪，不再只靠 boot_id 失效。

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
| 同上 | **autocommit（之後的每次 OTA）** | 上膛時記 DRIFT → 試用不擋 OTS → OS 照常提交 | `autocommit.log` `TENANT-NOGATE`；halow-status `ota: last update did not wait for opentakserver` | 同上 | T-N2、T-N5 臂 b、T-N8 |
| 同上 | **App** | 更新結果只看 `COMMITTED`，顯示「更新成功」；**不顯示**沒等 OTS（App 本版不改） | App：成功；halow-status：沒等 OTS | — | §17 第 3 點 |
| Pi 4 < 7000 MB（永久） | payload-run | 每次拒絕起 OTS | guardian 錯誤、halow-status | 換 8 GB 板或移走 `apps/opentakserver/` | 既有 |
| 同上 | guardian | DRIFT（`payload-guardian-run.sh:163`、`:195`） | halow-status DRIFT | 同上 | T-N2 |
| 同上 | **autocommit** | 同「隔離」那列：不擋 | 同上 | 同上 | T-N2 |
| C-armed（上膛到重開機） | autocommit（已提交槽，不在跑試用邏輯） | 無 | — | 重開機 | — |
| C-armed（`cmd_arm` 寫紀錄中，最多 35 秒） | helper 的 `arm` 呼叫 | 等 `batman-slot arm` 結束 | App 的更新進度停在上膛 | 寫完或 35 秒到 | T-N5 記秒數 |
| C-armed（sysupgrade stage 1 寫紀錄中，最多 35 秒） | sysupgrade、`ota-start-274.sh` | 等 stage 1 結束 | — | 同上 | T-N5 臂 c 記秒數 |
| T：試用，檔可用 | autocommit | 只讓記 OK 的 tenant 擋 | `autocommit.log` | 提交或退版（既有 deadline） | T-N1、T-N5 |
| T：試用，檔不可用 | autocommit | 全部擋（今天） | `no usable ota-armed.tenants` | 同上 | T-N3、T-N4 |
| T：試用 | guardian | 不變（照舊發 verdict） | 同今天 | — | 既有 |
| T：試用，有不擋的 tenant | halow-status | 顯示 DRIFT 行，另加「沒等它」一行 | 兩行都看得到 | 下一次 OTA 沒有這種行時消失 | T-N8 |
| OTA 換了映像組的試用槽 | autocommit、guardian | 上膛時 OK、試用 DRIFT → 不提交 → 退版 | OTA 失敗、`autocommit.log` | 退回舊槽 | T-A1、T-S3 |
| T：試用，被攻破、上膛時健康的 tenant 故意 DRIFT | autocommit | 不提交 → 退版；每次 OTA 都一樣 | OTA 每次失敗 | 操作員在試用中 `batman-slot commit`，或移走 tenant | 殘餘（§16） |

## 12. 中斷表

中斷包括 INT、TERM、HUP、PIPE、SIGKILL、斷電、磁碟滿。

| 在哪一步之後 | 中斷留下什麼 | 下一次 |
|---|---|---|
| card405：讀清單 | `$TMP` 小檔；`trap cleanup EXIT`＋`trap 'exit 143' TERM`、`'exit 130' INT`、`'exit 129' HUP`；PIPE（輸出接 `| head`）也走 cleanup | 從頭 |
| card405：以使用者讀、解壓 | 部分 tar；`sudo -u` 子程序（cleanup 依 pid 收，TERM 再 INT，不用 KILL） | 從頭 |
| card405：比對、算大小 | 同上 | 從頭 |
| card405：p6 以 loop 掛著寫入（`card405.sh:42-44`、`:157-171`） | TERM/INT/HUP：EXIT trap 卸載、`losetup -d`。**SIGKILL**：loop 裝置與掛載留著，指著已刪的 `$OUT.part`，WSL 空間要等 `losetup -d`；下一次執行開頭列出指向 `$OUT.part` 的 loop 並提示，不自動拆別人的 loop | 從頭 |
| card405：寫 `$OUT.part` | 半個 `.part`（cleanup 刪；斷電留下，名字看得出） | 從頭；`$OUT` 從不出現半個 |
| 發布：上傳中斷 | release 有部分檔，可能有狀態不是 `uploaded` 的 asset | 重跑：刪未完成的、補齊；做卡比對時拒絕部分組 |
| 發布：`ots/<set>/` 還沒 commit | release 有、`ots/` 沒有 | R11 第 7 步拒簽；commit 後恢復 |
| 簽章：`record()` 中斷 | 既有：紀錄與 log 不相等 → R1 拒絕下一次（`release_sign.py:785-787` 的註解）；`releases/<v>/` 可能缺新檔 | 擁有者手動對齊（既有規則）；B 組的簽章中斷保護 |
| 節點：`docker load` 中斷電 | tar 仍在 `images/`；`<data-root>/tmp/docker-import-*`（下次 dockerd 啟動改名後刪） | firstload 重試 |
| 節點：`armed_tenants_clear` 之後、寫之前（含等 verdict 的 35 秒，TERM／INT 會在這段結束程序） | 沒有檔 | 上膛沒發生，或發生了而試用全擋 = 今天 |
| 節點：寫 `.tmp` 後、`mv` 前 | `.tmp`（下一次清時刪）；沒有正式檔 → 不採用 → 全擋 | 下一次上膛重寫 |
| 節點：`mv` 後、tryboot 上膛前斷電 | 新檔，但 tryboot 沒上膛 → 下次開機是已提交槽，autocommit 不讀它 | 下一次上膛開頭清掉 |
| 節點：stage 1 寫完、sysupgrade 在 stage 2 前失敗 | 這次開機、目標 slot 的檔 | 同一次開機的下一次上膛開頭清；重開機後 boot_id 不符 |
| 節點：autocommit 提交（或退版）後、刪檔前斷電 | 檔留著；下一次是 C，不讀它 | 下一次上膛開頭清 |

CI 中斷：沒有完整 `images/`，就沒有 artifact、沒有證明。

## 13. 跨元件對話（階梯圖）

基準是 `405-ladders.mmd`。本設計的改動：L5 改寫本設計的段；L7 加 `P6_IMAGES`；**新 L8**（卡 → 節點第一次開機）；**新 L9**（上膛 → 試用 autocommit）。新段都畫在 `405-card-ots-flow.mmd`，凍結時併進 `405-ladders.mmd`。

### L5：CI → 發布 → PR → 簽章

- **每條線的限制**：
  - runner `ubuntu-24.04-arm`（`ci.yml:429`）；
  - artifact 保存期 ⚠️；release 單檔上限 ⚠️；
  - PR 檢查是建議性的（`ci.yml:5`）；
  - `inputs.txt` ≤ 4 KiB；R11 每個檔 ≤ 64 KiB。
- **畫了的情況**：
  - 下載無回應／5xx；
  - release 已存在：相同、不同、有未完成的 asset；
  - 上傳中斷；artifact 過期；
  - PR 檢查無回應，或被 PR 改掉；
  - **升級 OTS 變體**：改 `deploy/ots/image/` 並換 `set` → 提醒 → dispatch → 發布 → PR③ → PR② → R11；
  - 「改、建、改回」→ R11 第 2、4、5 步，以及 R1；
  - `inputs.txt` 加 `:(exclude)`、或在兩端都刪 → 拒簽（下限）；
  - 同一個 set 兩組位元組 → 發布拒絕、R11 第 9 步拒簽；
  - **B17 對面惡意**：格式正確的惡意 tar；
  - SBOM → 擁有者 commit → `cve-collect`。
  - 每個跨邊界箭頭都標 B17 或 B14。
- **結束時各方相信什麼**：擁有者相信三件事：
  1. 這版韌體的映像組，以及它的大小、tag、dockerd 版本，是 main 上某個 commit 的 `ots-images.yml` 寫的；
  2. 那個 commit 到 pin 之間，下限以內的輸入沒變；
  3. 這個 set 名稱只對到這一組位元組。

  R11 通過時三件都成立。位元組本身是否無害不在檢查範圍（R-a）。

### L7：燒卡

- **每條線的限制**：每個 tar 上限 2×I、有逾時；`$TMP` 空間；p6 放入後量 `df`。
- **畫了的情況**：
  - 讀取卡住（FIFO）；
  - 別組、tag 改過、截斷、超大、檔名不合；
  - 空間不足；
  - **B9 對面惡意**：硬連結到 root 的檔。
- **結束時各方相信什麼**：rel 卡上正是這版韌體簽過的那組；否則沒有卡。

### L8：卡 → 節點第一次開機

- **每條線的限制**：
  - `LOAD_TIMEOUT=600`（`batman-ots-firstload:43`）、`FAILCAP=3`；
  - `MEMTOTAL_MIN_MB 7000`（`payload-run:397-409`）；
  - load 的暫存在 data-root；
  - autocommit 看的 drift 要一分鐘內（`batman-autocommit:613-616`）。
- **畫了的情況**：
  - 成功；
  - ENOSPC、錯誤、逾時 → 隔離；
  - dockerd 活著但不服務：firstload 等 90×3 秒，`up=0`，閂留著（`batman-ots-firstload:108-123`）；
  - 載入中 dockerd 重啟；
  - 逾時只殺 CLI（`:97-99`），daemon 端還在解，下一個 tar 的暫存疊上來；
  - RAM 不夠 → DRIFT；
  - 載入中斷電；
  - **B8 對面惡意**：第一次開機前換 tar → 不擋（S-c）。
- **結束時各方相信什麼**：擁有者相信 OTS 會起來，只有成功那條成立；其他情況擁有者都看得到；OS 更新不受影響（L9）。

### L9：上膛 → 試用（新）

- **每條線的限制**：
  - 上膛時等新 verdict 最多 35 秒（uptime），guardian 每 30 秒一次（`payload-guardian-run.sh:12`）；
  - boot-reasons 倒數第二行（`batman-autocommit:489`）；
  - 讀檔上限 4 KiB；
  - 試用 deadline 既有。
- **畫了的情況**，三條上膛路：`cmd_arm`、sysupgrade stage 1→2、try-other。
  - 上膛時 OK → 試用 OK → 提交；
  - 上膛時 OK → 試用 DRIFT → 退版；
  - 上膛時 DRIFT → 試用不擋 → 提交；
  - 上膛時 guardian 不發 verdict → NONE → 不擋；
  - 檔寫不出 → 全擋；
  - try-other → 沒有檔 → 全擋；
  - 舊韌體上膛 → 沒有檔 → 全擋；
  - 同一次開機 arm → disarm → sysupgrade → 第一份已清；
  - 試用中 guardian 重啟（verdict 一分鐘內補上，既有）；
  - 被攻破、上膛時健康的 tenant 在試用時 DRIFT → 退版（殘餘）；
  - **本機惡意**：能寫 p6 `state/` 的只有 root（#280）。
- **結束時各方相信什麼**：
  - `batman-slot`／stage 1 相信「試用會照上膛時的健康判斷」；
  - autocommit 相信它讀到的是這次上膛的紀錄（boot_id 核對，每條上膛路開頭都清）；
  - 兩者都等於實際。檔不可用時，兩邊都回到今天的行為；
  - App 相信「更新成功」，但不知道沒等 OTS。這一點照實寫在 §11、§17。

### 階梯圖上的邊界編號

- **B17**：外部套件庫、registry、GitHub Actions、runner 映像、Sigstore → 我們的 CI 與簽章電腦。
- **B9**：燒卡工具。
- **B8**：讀卡的人。
- **B14 上游段**：main → 韌體 → R1／R11 → S。
- **L9 在節點的 root 信任區內**：兩端都是 root 程式，檔在 root-only 的 p6 `state/`，所以沒有跨邊界；能寫這個檔的，已經是 root。

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| 新格式卡 p6 是空的；mkfs 不帶 `-m` | `scripts/lib/card405.sh:170`；`:147-148` 映像大小 `4016 + P6_MB + 2` |
| 節點自己 mkfs p6 用 `-m 0` | `95-batman-storage:332`（審查 A） |
| card405 以 root 驗 S、驗前只逐檔讀 | `card405.sh:66-69`、`:80-97`；`scripts/lib/wbox-stamp.sh:16` |
| refresh 只走 `payload-golden/*/` | `95-batman-storage:505-530` |
| p6 長大的失敗路；3b 每個槽第一次開機重試 | `95-batman-storage:276-278`、`:281`、`:349-351`、`:342-346` |
| docker data-root 在 p6 | `feed/batman-payload-host/files/etc/uci-defaults/99-batman-payload-docker:2-9` |
| `docker load` 先把整個 tar 解到 `<data-root>/tmp`、結束才刪；啟動時清掉舊 tmp | moby v27.3.1 `image/tarexport/load.go` `Load`；`daemon/daemon.go` `prepareTempDir`（審查 A、B 2026-12-19 讀原文） |
| 節點 dockerd 27.3.1、init 沒設 `DOCKER_TMPDIR` | firmware `feeds.conf.default:4` 釘 packages `953b6d47…`；WSL 建置樹 `utils/dockerd/Makefile:4` `PKG_VERSION:=27.3.1`；`dockerd.init` grep `TMPDIR` 沒有結果（2026-12-19） |
| rootfs 帶 dockerd 版本 | WSL 建置樹 `usr/lib/opkg/info/dockerd.control`：`Version: 27.3.1-r3`（2026-12-19）；⚠️ 簽章用的 `root.squashfs` 裡同一路徑，實作時以 `unsquashfs -l` 確認 |
| 今天的 OTS 建置 context 是整個 `deploy/ots/`、沒有 `.dockerignore`；tag 寫在 `build-arm64.sh`、`ots.manifest`、`profile.yaml` | `deploy/ots/build-arm64.sh:15`、`:24-28`；`ls -la deploy/ots/`（2026-12-19，沒有 `.dockerignore`）；`ots.manifest:1`、`:20`、`:31`、`:38`；`profile.yaml:89`、`:116`、`:123` |
| `scripts/ci/` 目前不存在 | `ls scripts/ci`（2026-12-19） |
| sysupgrade stage 1 清 mesh 紀錄、只在真的 sysupgrade 才寫；清不掉 → REFUSING | `platform-ab.sh:87`、`:107-123` |
| Pi 4 的 sysupgrade 收 #405 payload，stage 2 走 `batman-slot apply` | `platform-ab.sh:161-166`、`:383`；`batman-slot:770-787` |
| `cmd_arm`、`cmd_disarm`、try-other 的位置 | `batman-slot:808-830`、`:832-836`、`:1496-1516` |
| `platform-ab.sh` 以 `.` 引入 lib | `platform-ab.sh:49-54` |
| guardian 每 30 秒以 tmp＋`mv` 寫 drift.json；內容的 `ts` 是牆上時間 | `payload-guardian-run.sh:12`、`:44` |
| 退版時刪 mesh 紀錄 | `batman-autocommit:249` |
| `release` 只解除 hold、不跳過 tenant 檢查；操作員 `batman-slot commit` 記成 COMMITTED-BY-OPERATOR | `batman-autocommit:155-163`、`:607-617`；`:699-712`（審查 A） |
| `aclog` 寫 p6 `autocommit.log`；`log` 只寫 syslog | `batman-autocommit:37`、`:67-70` |
| halow-status 讀 ota-trace 的行 | `halow-status:239`、`:262-263`（審查 A） |
| helper 對 `arm` 的時限 | ⚠️ 審查 A 引 `update.go:42`，本分支該行不是時限；實作時找出來，T-N5 記秒數 |
| 認領時 helper 跑 firstload | `feed/batman-prov/src/cmd/batman-provhelper/applynode.go:451-458` |
| payload 只在 `valid` | `gate.sh:20`、`:42`、`:92` |
| autocommit：有閂容忍；沒閂要 drift OK | `batman-autocommit:16`、`:607-617` |
| autocommit 已有「上膛時的紀錄、只認上膛那次開機」的做法 | `ota-armed.mesh`：寫 `batman-slot:1442-1458`、`platform-ab.sh:107-123`；讀 `batman-autocommit:488-491`；刪 `:249`、`:697`、`reset.go:189` |
| guardian 缺容器、mem gate 拒絕 → DRIFT | `payload-guardian-run.sh:150-165`、`:195` |
| 試用中 tenant 當掉退版是擁有者決定 | `payload-guardian-run.sh:13-14`（274 §12.13） |
| canary 在 p6 剩 16 MiB 時失敗 | `batman-autocommit:132` |
| `payload-run` 不 pull、記憶體門檻 | `payload-run:49-50`、`:397-409` |
| gateway 檢查 OTS 版本 | `app.py:317-327` |
| `check-payload-manifest.sh` §3 | `scripts/check-payload-manifest.sh:59-66` |
| `chk_golden` 只看 `payload-golden` | `scripts/daily-validation.sh:615-640` |
| 簽章已用 `gh attestation verify` 驗述詞；述詞寫死 firmware 的值；有 `file_at`、`rootfs_cat`、`is_ancestor`、`c.prev` | `release_sign.py:362-400`、`:264-278`、`:107`、`:253`、`:320-336` |
| lint 會跟著 `uses: ./` 走進本地 action | `release_sign.py:648-649` |
| `record()` 寫哪些檔 | `release_sign.py:764-789` |
| `cve-collect` 的讀法；`VER` 要求數字開頭；沒有退役機制 | Batman-P 分支 `test/108-cve-collect`：`cve-collect.py:31`、`:33`、`:124-125`、`:188-200`、`:203-282`；grep `retired` 沒有結果（審查 B） |
| PR 檢查不是必過的 | `.github/workflows/ci.yml:5` |
| CI 的 dockerd 27.3.1 靜態版和節點 OpenWrt 編的載入結果相同 | ⚠️ 同版本、不同建置；T-R1 是證據；kernel 差異列殘餘 |
| syft 輸出 CycloneDX 1.6 | ⚠️ `ots_sbom.py` 遇到不是 1.6 就失敗，實作時選定版本 |
| 規則的數字（T≈I≈4.5 GiB、M≈3.2 GiB） | WSL `docker image ls`（2026-12-18）；tar 大小實作時量 |
| 32 GB 卡實際容量 ≥ 28672 MiB | ⚠️ 用手上的卡量 |
| `LOAD_TIMEOUT=600` 夠 | ⚠️ T-C6、T-R1 記秒數 |
| GitHub release 單檔上限、artifact 保存期、上傳中斷後 asset 的狀態 | ⚠️ 實作前確認 |
| Batman-P 能設 branch protection | ⚠️ 看擁有者方案 |

## 15. 安全

**資產**
- 節點上的 OTS 容器：隊員位置與訊息。
- 節點能不能收 OS 安全更新。
- 燒卡電腦的 root。
- 擁有者的 GitHub 帳號、發布權杖、簽章紀錄。

**行為者與結果**
- **上游被入侵**（PyPI、Debian、Docker Hub、OTS repo）：釘選讓 CI 只建審過的輸入；不符就建置失敗。
- **CI 平台、runner 映像被入侵**（R-a，B17）：可產出內容有問題、但雜湊、`source`、證明都一致的 tar。
  - 這是**殘餘**，和韌體本身相同。R-a 在威脅模型 §10 第 20 項接受到 v3.0，前提是 #73（rootfs 可重現）。
  - **OTS 映像不在 #73 的範圍**：OTS 映像的 R-a 期限寫成「和 rootfs 同一個 v3.0 檢討點，屆時另外決定」（§16）。
- **X9**（擁有者電腦上的代理）與 **X22**（GitHub 帳號或權杖被盜）：能改 workflow、合併 PR（含改掉 PR 檢查）、dispatch、發布。**S 擋不住**（S 簽的就是 main 上的東西）。現在擋的是：
  1. R11 第 2 步：證明由 GitHub 的 OIDC 簽出，攻擊者拿不到。它說出**實際**建置的 commit 與 workflow，也涵蓋 `set`、`engine=`、大小、tag。
  2. R11 第 3–5 步：
     - 那個 commit 在 main 上；
     - **下限以內**的輸入到 pin 都沒變；
     - lint 那一版。
     - 下限在 `release_sign.py`，改它的 commit 出現在 R1 的 Batman 清單。
     - repo 清單只能加、格式嚴格、以 literal pathspec 傳給 git，所以 pathspec magic、在兩端都刪一行都動不到下限。
  3. R1 列出起點到 source 之間所有動到輸入的 commit。「改 workflow、建、改回」的那兩個 commit **一定**出現在這段，擁有者讀得到。清單本身的變動也整份印出。
  4. R11 第 6 步：dockerd 版本從建置 commit 的 `tools.lock` 讀，不靠自己申報。
  5. R11 第 9 步：同名同位元組；第 10 步：IMAGE 集合變動預設拒簽。
  - **R11 保證的範圍**：下限以內的輸入沒變，以及四個清單檔是那個 commit 上的 workflow 寫的。
  - **R11 不保證的範圍**，靠 R1 的人工審查：
    - repo 清單加了什麼；
    - 被呼叫的腳本實際做了什麼（lint 是文字規則，看不到 `python -c`、`git clone` 之類）。
  - 殘餘：擁有者在 R1 沒看出惡意 commit，和韌體程式碼相同（F14 殘餘「release signer is trusted」）。
- **發布 token**：Batman-P `contents: write` 能改整個 records repo，包括 `sign-records.jsonl`、`releases/`、`cve/grype.yaml` 的 ignore、`field/`。
  - R1 只比對最後一筆紀錄和本機 log（`release_sign.py:332-335`）。
  - 所以 R11 讀的每一個 `releases/` 檔都先對紀錄的 `sha256`，而 R11 第 10 步的上一版雜湊取自擁有者的 log（`c.prev`）。
  - token 改 `releases/<prev>/ots.manifest` 繞過第 10 步 → 雜湊不符 → 拒簽。
  - 更早的紀錄被改，第 9 步會讀到不一致的雜湊 → 拒簽（fail-closed）。
  - 發布腳本只上傳 release 檔；`ots/<set>/` 由擁有者自己 commit。token 檔外洩的影響照實寫進威脅模型（X22 的一種）。
- **R-e**（三個 repo 綁管理員的 branch protection，威脅模型 §10 第 20 項，「owner to set」）：本設計不依賴它；設了之後 PR 檢查可以改成必過，由擁有者決定。
- **燒卡電腦上的一般使用者**：
  - 換 tar → 雜湊不符；
  - 硬連結、FIFO → 以使用者自己的權限開；
  - `SUDO_USER=root` → 拒絕。
- **bench**：T 是公開的，bench 卡的清單只代表一致、不代表出處；root 在所有 channel 都把清單、`manifest.json`、gzip 當不可信輸入。
- **讀卡的人（B8）**：第一次開機前換 p6 的 tar → 擋不住（S-c，擁有者接受）。
- **節點上的 `ota-armed.tenants`**：
  - 在 p6 `state/`（root-only，#280）；OTS 容器沒有這個 bind（`254-h23-harness.md:383` F35）。能寫它的已經是 root。
  - 寫成 DRIFT 的效果只是「這個 tenant 不擋 OS 提交」：OS 健康、docker 引擎、canary、mesh 照擋，所以不能讓壞的 OS 被提交。
  - 寫成 OK 只會讓提交更嚴（= 今天）。
  - **fail-closed**：讀不懂就全部擋。
  - 等 verdict 不看牆上時間，所以改時鐘（`time-phone-set`）影響不到判斷。
- **被攻破的 tenant**（X20）：
  - 上膛時就不健康：只影響它自己的可用性。
  - **上膛時健康**：可以在每次試用時讓自己 DRIFT，觸發退版，讓節點停在有漏洞的 OS 上。
  - 這是既有行為（274 §12.13，擁有者保留「試用中當掉就退版」），不是本設計造成的。照實列為殘餘：**X20 能否決 OS 的安全更新**。出口是試用中由操作員 `batman-slot commit`，或移走那個 tenant。
- **我們自己的錯**：
  - 釘了壞版本（S-e）→ CI 讀者測試、CVE 報告、T-R1；
  - 上膛時 tenant 剛好在當機窗 → 這次更新對它不設防（§16 接受）；
  - 忘了換 `set` → R11 第 4 步拒簽，第 9 步擋住同名不同位元組。

**攻擊面**
- `P6_IMAGES`；`card405.sh` 解析的不可信內容。
- 發布腳本讀的 artifact 與 `images.source`；PR 檢查讀的 artifact。
- **R11 新讀的**，各有大小上限、格式嚴格：
  - rootfs 的四個清單檔、`ots.manifest`、`dockerd.control`；
  - `gh` 回的證明 JSON（和 R2–R6 同一個解析，B 組 S-b 隔離）；
  - commit 上的 `tools.lock`、workflow、`scripts/ci/ots/`；pin 上的 `inputs.txt`；
  - records 的 `ots/<set>/`、`releases/*/ots-images.sha256`、`releases/<prev>/ots.manifest`。
- **節點新讀的**：`ota-armed.tenants`（上限 4 KiB、格式嚴格、tenant 名稱字元集）；drift.json（既有讀法）。

**權限**
- `card405.sh`：root（既有）。
- `release_sign.py`：一般使用者（既有）。
- `batman-slot`、`platform-ab.sh`、`batman-autocommit`、`halow-status`：root（既有，沒有新增權限）。
- PR 檢查 `actions: read`；建置 job `contents: read`；attest job 只在 main dispatch。

**秘密**：發布 token（上面）。不進 log、URL、repo。

**失敗方式**
- 一律拒絕，沒有旁路。
- `--allow-ots-image-change` 是擁有者的明示選擇，記進紀錄。
- 節點：檔不可用 → 今天的行為。

**負向測試**：T-C1、T-C3、T-C7、T-Q1、T-S1–T-S5、T-K1、T-N3、T-N6。

**R39**（客戶能驗證自己跑的是什麼）
- 成立：用本設計做的卡寫上的那一組（`loaded/` 的 tar 對 rootfs 的 `images.sha256`）。
- 不成立：
  - 現有節點上 WSL 建的那組（不在任何已簽清單）；
  - docker 已載入的內容（S-c）；
  - 換組之後，有人用別的方式放進的映像。
- tag 帶 set、R11 第 9 步之後，簽過的版本裡「同 tag 不同位元組」不再發生。

**信任清單（威脅模型 §10）更新**
- GitHub Actions 平台與 runner 映像決定映像內容（R-a）。
- **Sigstore／GitHub 證明在簽章時用**，和 R2–R6 相同的信任。
- dockerd 靜態版、buildx、syft：官方下載，sha256 釘住。

**postgis、rabbitmq 的證明範圍**：只證明「我們的 workflow 拉了 digest X」；`imresamu/postgis` 是個人帳號維護。

### DFD 與信任邊界

| 元素 | 邊界 | 流程 | 本設計 |
|---|---|---|---|
| 上游 → CI | **B17（新）** | F-card（新） | 釘選、lint、27.3.1 |
| CI → PR 檢查 → main | B17 | F-card | 提醒，不是綁定 |
| CI 證明 → 簽章電腦 | B17 | F-card | R11 第 2 步，四個檔 |
| main → 韌體 → R1／R11 → S | B14 上游段（L5） | F14 | R11-OTS 一次核對；下限；擁有者讀 R1 |
| CI → Batman-P release | B17 | F-card | 只補；一個 set 一個 release |
| 擁有者 → Batman-P `ots/` | 擁有者自己 | F-card | — |
| 燒卡電腦 → 卡 | B9 | F-card | 比對已簽清單 |
| 卡 → 節點 p6 | B8 | — | 不變（S-c） |
| 上膛路 → p6 `state/` → autocommit | 節點 root 區內 | F-ota（既有） | 新檔，每條上膛路先清，fail-closed |

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| CI 建置（B17） | 冒充上游 → digest、雜湊擋 | 上游換內容 → 建置失敗；惡意 workflow → R11＋R1 | run 紀錄、證明 | 公開 CI 不跑 grype | 上游不可用 → 舊組照用 | `contents: read`；不讀 cache |
| PR 檢查 | 假 run → 要 main dispatch、headSha | 改掉檢查 → 只是提醒，R11 擋 | — | — | 5xx → 紅 | `actions: read` |
| R11-OTS | 假清單 → 證明不過 | 改了又改回 → 證明的 commit＋R1；縮小範圍 → 下限；改 `releases/` → 雜湊 | 紀錄寫進 `releases/` | Batman-P 私有 | GitHub 不可用 → 拒簽 | 一般使用者 |
| 發布（B17） | 假 release → 不是信任根 | 只補；同名不同位元組 → 拒絕 | release 說明記 run、證明 | Batman-P 私有 | — | fine-grained token；不寫 repo 內容 |
| `card405.sh`（B9） | 別組 → 雜湊不在清單 | 驗後換檔 → root 副本 | 印出比對了哪份 | — | 上限、逾時、量空間 | uid ≠ 0；使用者身分解壓與列目錄 |
| p6（B8） | 換 tar → 不擋（S-c） | 同左 | — | 映像公開 | 壞 tar → 隔離；**不再擋 OS 更新** | 容器非 root |
| `ota-armed.tenants` | 舊檔冒充 → boot_id 核對＋每條上膛路先清 | 只有 root 寫得到 | `autocommit.log`、ota-trace、halow-status | — | 讀不懂 → 全擋（今天）；X20 否決更新（殘餘） | — |

## 16. 殘餘與不在本設計

| 編號 | 內容 | 去向 |
|---|---|---|
| S-b | 簽章電腦上既有解析的隔離（R11-OTS 讀 `gh` 輸出也在內） | #405 B 組 |
| — | 簽章中斷的保護 | #405 B 組 |
| S-c | 第一次開機前 p6 的 tar 被換 | **擁有者接受**（12-19）；之後要擋，就讓 firstload 讀 rootfs 的清單 |
| S-e | 我們釘了有問題的版本 | CI 讀者測試＋CVE 報告＋T-R1 |
| S-f | 用較舊、驗得過的一組做卡 | 本設計解決：清單隨韌體版本 |
| R-a | CI 說謊 | 殘餘；OTS 映像的期限和 rootfs 同一個 v3.0 檢討點，屆時另外決定（#73 不含 OTS） |
| R-e | branch protection | 擁有者決定；本設計不依賴 |
| — | R1 的人工審查是 repo 清單增項、被呼叫腳本內容的唯一保護 | 和韌體程式碼相同（F14） |
| — | 上膛時 tenant 剛好在 600 秒當機窗、或 guardian 沒發 verdict → 這次 OTA 對它不設防 | 接受；`autocommit.log`、ota-trace、halow-status 寫出 |
| — | App 顯示「更新成功」，不顯示沒等 OTS | 本版不改 App；halow-status 看得到 |
| — | 從舊韌體升上 v5 的第一次 OTA 仍照舊全擋（舊 `batman-slot` 不寫檔） | 接受。現場已有、OTS 壞掉的節點，那一次要人工：**試用中由操作員以 root 執行 `batman-slot commit`**（COMMITTED-BY-OPERATOR，`batman-autocommit:699-707`），或上膛前先移走 `apps/opentakserver/*.manifest`。`batman-autocommit release` **不行**（它仍跑 tenant 檢查，`:160-163`）。現場要有 root shell，App 沒有這個通道 |
| — | 被攻破、上膛時健康的 tenant（X20）能否決 OS 更新 | 既有（274 §12.13）；出口同上一列 |
| — | 現有節點的 WSL 映像不在任何已簽清單、不在 SBOM | `field/ots-wsl-<sha12>/`（若擁有者有那組），否則殘餘 |
| — | postgis 個人帳號；兩個上游映像的證明只到 digest | 殘餘，寫進威脅模型 |
| — | OTA 把新映像送到現場 | 另案；在那之前 R11 預設拒簽換集合的版本 |
| — | 版本退役（`cve-collect` 不再掃某些紀錄） | 另一個設計；#405 清單留一行構想 |
| — | p6 改 LUKS 時的預載 | #111 |
| — | 恢復原廠（#255 ⑦）會不會清 `apps/` | ⑦ |
| — | Pi 3 | 不做 |

## 17. 要擁有者決定或知道的

1. **已定**：
   - 信任根 ①，tar 放 Batman-P release；
   - 預載卡最小 32 GB；
   - SBOM 與報告放 Batman-P；
   - OTA 只擋「這次更新弄壞的」tenant；
   - R11 簽章時驗證明，是唯一核對點。
2. **（預設，可推翻）OTS 的 tag 帶 set 編號**。v5 改成 set 在建置前寫進 `deploy/ots/image/set`。好處和代價如下：
   - 同一個 tag 在簽過的版本裡永遠只對一組位元組，R39 才說得通。
   - **只有改到 `deploy/ots/image/`、`ots-images.yml`、`scripts/ci/ots/` 時才要換組**。改 `ots.manifest` 的執行設定、gateway、hardening 都不必。
   - 每換一組，就是換 IMAGE 集合。在映像送達機制做好之前，換組的韌體要 `--allow-ots-image-change` 才簽得出，而且已在現場、OTS 健康的節點 OTA 到它會**退版**。換組等於要重做卡。
   - **PR① 本身就換了 tag**（從 `1.7.13-arm64` 換成 `…-s1`），所以 PR① 之後、帶 OTS 的韌體都屬於這種情況。
   - 另一個選擇是 tag 不變：現場節點 OTA 後照跑舊位元組，R39 對它們不成立。
3. **新的 OTA 行為**：
   - OTS 起不來的節點（RAM 不到 8 GB、tar 被隔離）**不再**卡住 OS 更新。代價是 OTS 本來就壞的話，OS 更新不會等它。
   - 上膛時 OTS 剛好在當機重啟的 10 分鐘內，那一次更新也不會等它。
   - 這些情況 halow-status 會多一行；**App 只顯示「更新成功」**。
   - 從舊韌體升上來的**第一次** OTA 仍照今天的規則；那一次 OTS 壞掉的節點要 root shell 處理（§16）。
   - App 上膛最多多等 35 秒（等一次新的健康判斷）。
4. `P6_IMAGES` 只給 8 GB 的 Pi 4、32 GB 以上的卡；卡速等級 ⚠️（T-R1 量完再定）。燒一張預載卡要寫約 19 GiB。
5. **（預設，可推翻）S-c 接受**。
6. **發布 token** 要你在 GitHub 建：Batman-P `contents: write`、Batman `actions: read`。它能改整個 Batman-P，所以發布腳本不用它寫 repo 內容，`ots/<set>/` 由你自己 commit。Batman-P 要不要設 branch protection（R-e）是你的決定。
7. **簽章多一個前提**：
   - 簽一版帶 OTS 的韌體之前，`ots/<set>/` 要已經 commit 到 Batman-P；
   - 簽章時要連得上 GitHub（和今天驗韌體證明一樣）；
   - PR② 要等 B 組與 PR③ 合併之後。

## 18. 追溯表（實作前先有測試，雛形）

| 列 | 設計出處 | 測試 | 負對照（今天或 v4） |
|---|---|---|---|
| T-O1 | §4.1 釘選、§6 `fetch-pinned.sh` | 拿掉 digest、一行沒雜湊、`--no-require-hashes`、OTS commit ≠ `tag^{}` → 建置失敗。`fetch-pinned.sh`：http 網址、雜湊錯、超過最大位元組、lock 裡沒有那個名稱 → 非零、暫存目錄不留、沒有可執行檔 | 今天的 Dockerfile 建得過 |
| T-O2 | §4.1 一致性、讀者 | `set` 格式錯、版本 ≠ Dockerfile、建置 commit 的 `ots.manifest` OTS IMAGE ≠ `set` 的 tag、上游 ref ≠ `upstream.lock` → FAIL。第二個 27.3.1 dockerd `load` + `inspect`；Server = `tools.lock`、containerd = tgz 那版；**`images.tags` = 建置 commit 的 IMAGE 集合**；busybox 下跑 firstload 載入段 | v4：tag 在 PR② 才換 → 讀者測試必失敗；用 Docker 29 containerd 映像庫存的 tar 給 27.3.1 載（照實記） |
| T-O3 | §4.1 證明 | PR 上沒有證明；main dispatch 有，**tar 與四個清單檔各一份**；`ots_sbom.py`：specVersion ≠ 1.6 → 失敗；輸出有 `batman:tar-sha256` | 在 PR 上加 `id-token` → lint 失敗 |
| T-O4 | §4.1 規則 | lint 各規則各自失敗；`uses: ./` → 失敗；`run:` 呼叫 `scripts/ci/ots/` 以外 → 失敗；`scripts/ci/ots/` 的腳本 `source ../lib/x` → 失敗；`lint_release` 對 `release-build.yml` 結果不變；**firmware CI 的 `--lint-workflows` 入口輸出不變**；參數化述詞後 R2–R6 的測試全過 | `ci.yml:22`（`@master`）、`ci.yml:447-449`（curl）→ 失敗 |
| T-O5 | §6 OTS 版本 | 映像裡版本 = `GATEWAY_OTS_VERSION` | 淺 clone → 失敗 |
| T-O6 | §4.3 第 5 步 | CI 在 P6_MIN 大小的 loop ext4（`-m 0`）裡載入：成功，記 `df` 峰值 | 只算 tar＋I＋2 GiB 的大小 → 預期 ENOSPC（不失敗就照實記） |
| T-P1 | §4.2 | 假 `gh`：證明不過、`headSha` 不符、`images.source` 格式錯、5xx → 停；大檔切段；release 已存在：tar 相同而 gzip 不同 → 補缺、不拒絕；tar 不同 → 拒絕、沒有刪除呼叫；**有一個狀態不是 `uploaded` 的 asset → 只刪它、重傳**；腳本沒有任何寫 Batman-P repo 內容的呼叫 | — |
| T-Q1 | §4.2a | 改 `deploy/ots/image/` 不換 `images.*` → **提醒、不是紅**；輸入變了 `set` 沒變 → 提醒；`images.sha256` 改一個字 → 紅；run 是 PR 的 → 紅；`headSha` 不符 → 紅；`images.source` 格式錯 → 紅；`images.tags` ≠ IMAGE 集合 → 紅；5xx → 紅；檔名不合 → 紅；`inputs.txt` 一行含空白與 `*` → 紅、不展開；全對 → 綠 | 今天沒有這個檢查 |
| T-B1 | §4.5a | `cve-collect.py`：紀錄有 `ots_set` 而缺 `ots/<set>/` → 紅；`images.sha256` 不符 → 紅；某行沒有 SBOM → 紅；`batman:tar-sha256` 不符 → 紅；`check_sbom` 不過 → 紅；set 名稱不合 `SET` → 紅；沒有 `ots_set` 的舊紀錄 → 不要求；`SPARSE` 與 workflow 不一致 → self-check 紅；全對 → 綠 | 今天的 `cve-collect.py` 不讀 `ots/`（紀錄有 OTS 組 → 綠） |
| T-S1 | §4.5 第 5 步 | `commit` 那版 workflow 違規、pin 那版乾淨 → 拒簽 | 只 lint pin 那版 → 簽得過 |
| T-S2 | §4.5 R1 | 兩段都印出；「改、建、改回」的兩個 commit 出現在第一段；起點：上一筆有 `ots_source_commit`、只有 `feed`、`--first-start` 三種各一列；`inputs.txt` 變動時整份差異印出 | v4：上一版 `ots: none` 時起點未定義 |
| T-S3 | §4.5 第 9、10 步 | IMAGE 集合和上一版不同 → 拒簽；加旗標 → 通過、紀錄有 `allow_ots_image_change: true`；上一版有 `releases/<prev>/ots.manifest` 時從它讀，**它的雜湊 ≠ `c.prev` → 拒簽**；沒有時從 `c.prev["feed"]` 讀；第一次發版、上一版 `ots: none` → 不比；**同一個 `ots_set` 在別的紀錄是另一組雜湊 → 拒簽** | v4：改 `releases/<prev>/ots.manifest` → 簽得過；同 tag 不同位元組 → 簽得過 |
| T-S4 | §4.5 第 1–8 步 | 假 `gh`＋假 rootfs＋假 records：<br>**證明**：任一清單檔沒有證明、`sourceRepositoryDigest` ≠ `commit`、`sourceRepositoryRef` 不是 main、`buildConfigURI` 不是 `ots-images.yml`、run／attempt 不符、subject 不符（含 **CRLF 版本**）→ 拒簽。<br>**commit**：不在 main、不是 pin 的祖先 → 拒簽。<br>**輸入**：`commit` 之後改過 `deploy/ots/image/requirements.lock` → 拒簽；**PR② 只加 `deploy/ots/images.*` → 通過**；**pin 上改 `ots.hardening.env`、gateway → 通過**；`inputs.txt` 加 `:(exclude).github/workflows/ots-images.yml` → 拒簽（格式），改 workflow 後仍被下限抓到；建置 commit 與 pin 都刪掉清單裡的 workflow 行 → 下限仍涵蓋 → 拒簽；一行含 `*` → 拒簽；清單 > 4 KiB → 拒簽。<br>**dockerd**：`images.source` 的 `engine=` 改成和 rootfs 相同、`tools.lock` 是別版 → 拒簽；`dockerd.control` 不存在 → 拒簽。<br>**其他**：`ots/<set>/` 缺或不同 → 拒簽；rootfs `ots.manifest` IMAGE ≠ `images.tags` → 拒簽；`images.source` 格式錯（`set` 含 `/`、`..`）→ 拒簽；gh 5xx → 拒簽。<br>全對 → 通過並寫出 `releases/<v>/ots-*` | v4：PR② 之後每次拒簽；`engine=` 自己說了算 → 簽得過；`:(exclude)` → 簽得過；今天的 `release_sign.py`：每一列都簽得過 |
| T-S5 | §4.6 合併順序 | PR③ 之前的 `release_sign.py` 對帶 `payload-images/` 的 rootfs → **簽得過**（證明為什麼 PR② 要在 PR③ 之後）；PR③ 對沒有 `payload-images/` 的 rootfs → 跳過、紀錄 `ots: none` | — |
| T-A1 | §8 換組 | 鏈：guardian 測試座（`scripts/test-payload-guardian.sh`，假 docker 沒有那個 image）→ 真 drift.json → `tests/prov-p1/autocommit-dry.sh`（上膛紀錄記 OK）→ 不健康 | 把 tag 改回已載入的 → 健康 |
| T-N1 | §4.7 寫 | lib 測試座（假 `RUNDIR`、假 p6、假 uptime）：drift.json 在等待中被換成 OK、DRIFT → 記 OK／DRIFT；35 秒沒換 → NONE；沒有檔 → NONE；換成連結 → NONE；**時鐘往前跳一天、檔照常換 → 仍記 OK**；tenant 目錄名 `Bad.Name` → 跳過、其他照寫；p6 沒掛 → rc 1；檔 0600、tmp＋mv、讀回。呼叫點：`cmd_arm` 寫、try-other 只清不寫、`cmd_disarm` 清、`platform-ab.sh` stage 1 清與寫（mesh 紀錄清不掉時 REFUSING 不變） | v4：60 秒牆上時間 → 時鐘跳後記 NONE；一個名字不合 → 整份不採用 |
| T-N2 | §4.7 讀 | 鏈：guardian 測試座 `PAYLOAD_MEMINFO` < 7000 → DRIFT；上膛紀錄記 DRIFT → autocommit dry：**健康**、印 `not gating`、`autocommit.log` 有 `TENANT-NOGATE`；同一個 DRIFT、紀錄記 OK → 不健康 | 今天的 autocommit：記 DRIFT 也不健康 |
| T-N3 | §4.7 fail-closed、清除 | 紀錄 boot_id 不符、slot 不符、`v2`、多一欄、tenant 名稱含 `/`、超過 4 KiB、是連結 → 全部擋、印 `no usable`。**同一次開機：`cmd_arm`（記 DRIFT）→ `cmd_disarm` → sysupgrade stage 1（OTS 健康）→ 試用採用的是 stage 1 那份；`cmd_arm` 記 DRIFT 後 `arm_tryboot` 失敗 → 再 sysupgrade → 不採用前一份**；清與寫之間 TERM → 沒有檔 | v4：後兩列採用舊紀錄 |
| T-N4 | §9 升降版 | 沒有紀錄（舊韌體上膛）→ 全部擋；舊 autocommit 讀到有紀錄的 p6 → 不受影響 | — |
| T-N5 | 真機 45d7 | 真 OTA（hold），三臂，每臂記上膛多花的秒數：(a) **helper 的 `arm`**，OTS 健康上膛 → 試用中停掉 OTS 容器 → 退版；(b) **helper 的 `arm`**，用 `PAYLOAD_MEMINFO` 故障鈕讓 OTS DRIFT 後上膛 → 試用提交，`autocommit.log` 有 `TENANT-NOGATE`、halow-status 有「沒等它」；(c) **root sysupgrade**（`ota-start-274.sh` 那條路），同 (b) → 提交 | 今天的韌體跑 (b)、(c) → 退版 |
| T-N6 | §4.7 刪 | 提交後檔不在；**退版後檔不在**（DRY 時不刪）；`reset.go` 測試清單含 `ota-armed.tenants` | 今天的 reset 清單沒有它 |
| T-N7 | §5 擁有權 | grep 測試：寫 `ota-armed.tenants` 的只有 `armed-tenants.sh`；呼叫點正好是 §5 那張表 | — |
| T-N8 | §4.7 halow-status | ota-trace 有 `AC TENANT-NOGATE` → 顯示一行；沒有 → 不顯示；壞行 → 不顯示、其他照常 | 今天不顯示 |
| T-L1 | §4.4a | `check-payload-manifest.sh`：Makefile 裝 `images.*` 而檔案不在 → 紅；refresh 白箱：p6 沒有 `images.*` | 裝進 `payload-golden/` 的變體 → p6 多檔（FAIL） |
| T-C1 | §4.3 | `card-405.sh`：全對；換一個、少一個、多一個、tag 不符、截斷 `.gz`、分段順序（數字排序）、`other`、`REPAIR_P1`、`P6_PAYLOAD`、清單缺、檔名不合、`images.size` 非整數、缺 python3；失敗時沒有 `$OUT`；輸出行 | 今天不收 `P6_IMAGES` |
| T-C2 | §4.3 第 6 步 | 掛上做好的卡：`images/` 內容、模式、擁有者；`manifest.sha256` = 已簽清單；`ots.manifest` = golden；p6 是 `-m 0` | 今天 p6 空 |
| T-C3 | §4.3 第 3 步 | 真的非 root 帳號：root 檔的硬連結 → 失敗；FIFO → 逾時；`SUDO_USER=root`、沒有 `SUDO_USER` → 拒絕；gzip 炸彈 → 上限；檔名含空白與 `-` 開頭 → 照位置參數處理 | root 直接 `cp` 的變體 → 硬連結內容進副本（FAIL） |
| T-C4 | §12 | TERM、INT、HUP、`| head -1` → `$TMP`、子程序、loop 都收掉，沒有 `$OUT`；SIGKILL → 照實記留下的 loop，下一次執行列出提示；`$TMP` 空間不足 → 拒絕 | 今天沒有 TERM trap |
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
| 系統狀態圖 `405-slot-states.svg` | **改**：OTA 機制加 `ota-armed.tenants`：三條上膛路的清與寫（arm、sysupgrade stage 1 寫；try-other、disarm 只清）、試用讀、提交與退版刪、reset 刪；試用→提交的條件改成「記為 OK 或沒記到的 tenant 要 drift OK」 |
| 階梯圖 `405-ladders.mmd` | L5 改寫（R11-OTS 四個證明、下限、同名同位元組、PR 檢查提醒、升級 OTS 變體、SBOM 段）；L7 加新段；**新 L8**、**新 L9**（三條上膛路） |
| 威脅模型 `255-threat-model.md` | 新邊界 B17；新流程 F-card；新行為者 X22；信任清單 §10 加 Actions／runner、Sigstore（簽章時）、dockerd 靜態版、buildx、syft；殘餘：S-c、R-a（OTS 期限）、postgis、發布 token 範圍、R1 人工審查的範圍、**X20 能否決 OS 更新**；R39 範圍；F-ota 加 `ota-armed.tenants` |
| 安全架構 | **改一句**：OS 提交條件不含「上膛時就不健康的 tenant」 |
| `274-payload-converge.md` §12.13 | 不改正文；在「試用中當掉退版」旁註明「只對上膛時健康的 tenant」（#405 A 組 v5 §4.7） |
| `108-sbom-design-v9.md` | 不改正文；#108 ⑤ 的 `cve-collect.py` 加 `ots/` 讀者（§4.5a），在 #108 清單加一行 |
| `405-card-ots-prior-art.md` | 加第四輪兩列：目標名稱先定、核對範圍由簽的人定（TUF、in-toto layout） |
