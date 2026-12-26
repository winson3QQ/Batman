# #405 A 組：新格式卡預載 OTS、OTS 映像的 CI 建置與釘選、`build-board --card-only` 走新格式 — 設計 v8

狀態：**凍結（2026-12-19）**。第八輪（確認審查）兩位都 APPROVE-WITH-CHANGES（`405-card-ots-reviews/review-v8-A.md`、`-v8-B.md`），沒有 design BLOCKER／MAJOR。依擁有者決定 6 凍結：設計層的小規則寫進 §0000，實作細節進 §0000 的實作清單，各附測試。之後只有實作揭露設計層問題時才重開。

第七輪（確認審查）兩位都 REJECT，範圍窄：2 條 design MAJOR，都在決定 5 之內，修法是條件與規則。擁有者 12-19 決定（「決定 6」）：**照兩位的修法改完，只確認這兩處，通過就凍結**；擋不完的路（網路）照實列殘餘，不再試圖全擋。本版就是這一次修改；**第八輪只確認 §000 列的兩條 MAJOR 與相關測試**。

v7 時的背景：第六輪後依停止規則帶回擁有者，擁有者選 (a)「範圍從構造上成立」（決定 5）。

歷史
- 設計：v1–v7，`405-card-ots-design-v1-history.md` … `-v7-history.md`。
- 審查：`405-card-ots-reviews/review-v1-A.md` … `-v8-B.md`。
- 流程圖與階梯圖：`405-card-ots-flow.mmd`。
- 追溯表：`405-card-ots-trace.md`（凍結後寫）。凍結時已更新基準：`255-threat-model.md`（B17、X22、F-card、§10 第 25 項、R39）、`405-ladders.mmd`（併入 L5、L7 的延伸與 L8）；`405-slot-states.svg` 不改。
- 上層：#405 清單三項；來源：#108 `108-sbom-design-v9.md` 的「選 A」。

**擁有者的決定**
- 2026-12-18：信任根用**已簽的韌體**。映像 tar 的 SHA-256 經 PR 進韌體，隨 `root.squashfs` 由 S 簽；燒卡工具以 root 身分離線比對。tar 長期放 **Batman-P 的 release**。
- 2026-12-19：**預載 OTS 的卡最小 32 GB**；**OTS 的 SBOM 與漏洞報告放 Batman-P**。
- 2026-12-19（第三輪後）：
  1. ~~只有更新前健康、更新後變壞的 tenant 擋 OS 提交~~ → 被決定 4 取代。
  2. **R11 是唯一的核對點**，簽章時驗 OTS 映像的 GitHub 證明。
  3. 小項目的預設，可推翻：OTS 的 tag 帶 set 編號；S-c 接受；發布 token 由擁有者之後建。
- 2026-12-19（第五輪後）：
  4. **節點不改**（OS／OTS 耦合只記 log，之後另解）；**不匹配在 CI／編譯時擋**。
- 2026-12-19（第六輪後）：
  5. **核對範圍從構造上成立**：產出被證明檔的 job 只看得到下限（sparse checkout、禁止連結）；它的每一個輸出（含 SBOM）都有證明、都記進紀錄。
- 2026-12-19（第七輪後）：
  6. **照修完、只確認兩處、通過就凍結**；網路這類擋不完的路照實列殘餘。

**一句話**
- **CI**：build job 只 checkout 下限（`deploy/ots/image/`、`scripts/ci/ots-build/`；workflow 檔本身），核對磁碟與位元組後刪掉 `.git`；job 設定是白名單、action 在擁有者持有的清單裡；只用 `deploy/ots/image/` 裡釘死的輸入建三個映像；set 名稱在建置前寫在這個目錄裡。讀者測試在另一個 job。
- **證明**：tar、四個清單檔、三份 SBOM 各一份證明；attest 以 artifact ID 取 build job 的那一份。
- **進韌體**：PR② 一次加入四個清單檔並換 tag；**韌體編譯時檢查兩者一致**（套件以 `PKG_FILE_DEPENDS` 追蹤 `deploy/ots/`，增量建置也會重跑），不一致就編譯失敗。檢查從 PR① 起就在。
- **簽章時**：R11 一次核對全部綁定（含 SBOM）；IMAGE 集合和上一版不同就拒簽（除非旗標）；**上一版帶的同一組**（整組比對）可以帶著走，換組期間 OS 修正照常簽；退回較舊的組要另一個旗標。
- **燒卡**：比對已簽清單，量好空間後把 tar 放進 p6。
- **節點**：一行不改。

---

## 0000. 凍結時補的規則與實作清單（第八輪）

**設計層的小規則**（第八輪 MINOR，凍結時直接寫進設計；兩位都說不必再審）

| 出處 | 規則 | 在哪生效 | 測試 |
|---|---|---|---|
| B-m1 | workflow **頂層**不准 `env:`、`defaults:`（它們會套到 build job，例如 `defaults.run.shell` 讓斷言步驟沒執行）；**attest job 也是白名單**：鍵只准 `needs`、`if`、`runs-on`、`permissions`、`timeout-minutes`、`steps`，step 只准 `uses`（在 `OTS_ACTIONS`）、`with`、`name`、`id`；不准 `run:`、`container:` | `lint_ots_images` | T-O4 |
| B-m1 | lint **用真的 YAML 解析器**讀 workflow，遇到 anchor、alias、merge key（`<<:`）或重複鍵 → 失敗（正規表示式看不到這些寫法裡的禁用鍵） | `lint_ots_images` | T-O4 |
| B-m2 | 不經網路的另一條管道：dispatch 事件內容（`repository` 的 description 等）與 `GITHUB_ACTOR`，X22 在設定頁就能改、不留 commit。lint 禁止 build job 與 `scripts/ci/ots-build/` 讀 `GITHUB_EVENT_PATH`、`GITHUB_ACTOR`、`github.event`；照實和網路寫在同一列殘餘（§16） | `lint_ots_images`；§16 | T-O4 |
| A-m5、B-m5 | 第 4 步的分類：和 `c.prev` **同名**但整組不同 → **直接拒簽**（不走降版旗標）；**降版**的身分＝log 裡**那一組第一次被簽**的那筆紀錄，整組（四個清單檔雜湊＋`ots_source_commit`）相同才算降版，否則拒簽 | R11 第 4 步 | T-S6 |
| A-m4、B-m6 | 第 9 步改成比**整組**（四個清單檔雜湊＋`ots_source_commit`），而且把**這一次**也算進去：同名而整組不同 → 在出現的那一次就拒簽，所以 log 裡不會留下「同一組兩個 `ots_source_commit`」，R1 的那條拒簽規則也就不會卡住之後每一版 | R11 第 9 步 | T-S3、T-S6 |
| A-m7 | 第 10 步：這一版回到 `LEGACY_OTS_IMAGES`（`1.7.13-arm64`）時，訊息寫「退回 WSL 建的舊映像」 | R11 第 10 步 | T-S3 |

**實作清單**（implementation detail，凍結後進實作 PR，各附會抓到它的測試；**前三條照設計原文寫會讓第一次執行就卡住，實作 PR 一開始就寫正向臂**）

| 出處 | 細節 | 測試（含正向臂） |
|---|---|---|
| A-m1＝B-I-1 | R11 第 4a 步的 `check-attr` 改成**允許清單**：允許 `text`、`eol: lf`、`diff`、`merge`、`binary`；拒絕 `eol: crlf`、`crlf`、`ident`、`filter`、`working-tree-encoding` 與任何不認得的屬性（Batman 根目錄 `.gitattributes` 的 `* text=auto eol=lf` 必須通過）。簽章電腦先查 git ≥ 2.40（`check-attr --source`）。 | T-O7：真實的 `.gitattributes` → 通過（正向）；`eol=crlf` → 拒簽 |
| B-m4 | 簽章電腦本機的 `.git/info/attributes` 能藏住 tree 的屬性：`check-attr` 在空的 `info/attributes`、`GIT_ATTR_NOSYSTEM=1`、`core.attributesFile=/dev/null` 下跑 | T-O7：本機 `info/attributes` 寫 `* !text !eol` → 結果不變 |
| B-I-2＝A-m3 | `${{ }}` 白名單加 build job 的 `outputs:` 裡的 `steps.<id>.outputs.<名>`（只限那裡） | T-O4：真實的 `ots-images.yml` → lint 通過（正向）；v7 的 lint 對新禁項 → 通過（負對照） |
| B-I-3＝A-m2 | 磁碟斷言比的是**檔案**清單（`find . -path ./.git -prune -o -type f -print`、`-type l` 另查為空），祖先目錄（`.`、`./deploy`…）不算 | T-O7：乾淨的 sparse checkout → 通過（正向） |
| B-m3 | composite action 的第二層以下**遞迴**檢查：每一層都釘 40 hex、都在 `OTS_ACTIONS` | T-O4 |
| A-m6 | T-S2 的 v8 新臂各自補負對照（`--full-history` 拿掉 → 旁支 commit 不見；第三段標記拿掉 → 印錯） | T-S2 |
| A-m4（實作面） | 第一組時舊紀錄沒有新鍵，讀 log 一律 `.get`，缺＝`none` | T-S5、T-S2 |
| 實作時發現（2026-12-19，T-C5 正向臂） | p6 公式原本只對 T＋I＋M 乘 1.03，沒算到 2048 MiB 保留空間本身的 ext4 開銷與 journal；實測 2050 MiB 的 p6 放好後只剩 1929 MiB 可用，正向案例被自己的 `df` 檢查擋下。改成 `P6_MIN = ceil((T+I+M+2048 MiB) × 1.03 / MiB) + 128`；放好後量 `df` 的規則不變（設計原本就寫「公式只決定預設、量到的才算數」，所以是實作細節） | `card-ots-405.sh` D3、D4 |
| 實作時定下（2026-12-19） | OTS 的 tag 名稱是 `1.7.13`（沒有 `v`），Dockerfile 檢查 `refs/tags/1.7.13^{commit}` = `67903c26…` | Dockerfile 的 `RUN` |
| 實作時定下（2026-12-19） | lint 的「ots-build 腳本不准 git、curl」只給兩個固定檔名各開一個例外：`fetch-pinned.sh` 可用 `curl`（唯一的下載器）、`floor-assert.sh` 可用 `git`（在刪 `.git` 前執行）；其他腳本兩者都不准 | `ots-lint-405.py` K10 三列 |
| 實作時定下（2026-12-19） | 斷言步驟寫成下限內的 `scripts/ci/ots-build/floor-assert.sh`，workflow 那一步的全文由 lint 比對（`… && rm -rf .git`）；腳本本身在下限內，改它出現在 R1 | `ots-build-assert-405.sh`、OL |
| 實作時定下（2026-12-19） | `fetch-pinned.sh` 跟轉址最多 3 次、只准 https（GitHub release 的檔會轉址到物件儲存） | `ots-fetch-405.py` 兩列 |
| 實作時定下（2026-12-19） | Docker 靜態 tgz 沒有官方雜湊檔：`tools.lock` 的那一筆是下載後自己算的單一來源（內嵌版本字串 27.3.1）；buildx、syft 與官方公布的雜湊相同 | `tools.lock` 註解 |
| 實作時定下（2026-12-19） | lint 不用第三方 YAML 套件：用嚴格的 YAML 子集解析器，子集以外（anchor、alias、merge key、tag、flow mapping、重複鍵、多文件）一律算發現 | OL K9 |
| 實作時發現、擁有者 12-19 決定 | OTS 1.7.13 依賴的 `adsbxcot 6.0.4`、`aiscot 7.0.10` 已從 PyPI 與 GitHub 消失（CI：`No matching distribution found for adsbxcot==6.0.4`；221 個套件逐一查 PyPI，只少這兩個）。擁有者選**留在 1.7.13 加補丁**（不升 1.7.14：75 個 commit、資料庫 migration、gateway 要重驗）：`deploy/ots/image/ots-1.7.13-pypi-removed.patch` 照上游 1.7.14 的做法註解兩行 import、讓 ADS-B 與 AISHub 兩個定期任務記警告後 return、`pyproject.toml` 拿掉兩個依賴；Dockerfile 在核對 commit 後 `git apply`；`requirements.lock` 以 `--exclude` 排除這兩個（219 個）。補丁在核對範圍內，簽章前出現在 R1；Batman 沒有設定這兩個任務 | CI `ots-images` build、reader-test |

## 000. 第七輪之後的變更（第八輪只確認這一節）

| 發現 | 處理 | 在哪 |
|---|---|---|
| **A-M1＝B-MAJOR-2**（R11 第 4 步「已簽過的同一組」放行太寬：可退回有 CVE 的舊組；只比 `images.sha256`，可在別的 commit 偽造同位元組清單，把 R1 的 OTS 段收成一行） | 只放行**上一版帶的那一組**：`c.prev` 的 `ots_set` = 本組、記的**四個清單檔雜湊**都相同、`ots_source_commit` = `images.source` 的 `commit`（＝同一次建置）。log 裡更早簽過的組 → **降版**，拒簽，除非 `--allow-ots-set-downgrade`；第 10 步看 `k` 變小時訊息寫「降版」並要同一個旗標。R1 第一段起點取「那一組第一次被簽」的 `ots_source_commit`，同一個 set 兩個不同的 `ots_source_commit` → 拒簽；第三段只在真的「下一組在準備」時才這樣標，另有 `set not bumped`、「降版」兩種標記 | §4.5 第 4、10 步、R1 |
| **B-MAJOR-1**（構造只到工作樹：`.git` 讀得到下限外、根目錄 `.gitattributes` 改得到下限內位元組、job 設定與 action 沒鎖；`git ls-files` 斷言照字面每次 FAIL） | checkout 後、任何下限內程式前：`HEAD`＝`$GITHUB_SHA`；看磁碟（`find` 排除 `.git`）；index 只比 `ls-files -t` 的 `H` 項；`hash-object --no-filters` 對 blob；**然後 `rm -rf .git`**。lint 改白名單（job 與 step 的鍵、checkout 的 `with:` 正好三項含 `persist-credentials: false`、整檔只准三種 `${{ }}`）；**`OTS_ACTIONS`**：擁有者持有的 action 清單（含 composite 的第二層）。R11 第 4a 步加「每個下限路徑至少一項」與 `git check-attr` 無屬性。**網路照實列殘餘**（決定 6） | §4.1、§4.5 第 4a 步、§15、§16 |

順手修的 MINOR（第八輪不必重審，但列出）：
- A-m1：斷言改法同上；lint 禁止 build job 與 `ots-build` 腳本呼叫 `git`。
- A-m2＝B-m8：§11「未認領節點收到 OTA」拆成三種，原因字串照原始碼：正式 rom 被 ota-gate 拒（`node/maint.go:276-278`、`batman-slot` rc 19，不會試用）；bench `NO_MAINT` 與試用中掉出 `valid` → `docker engine not live`（`batman-autocommit:594-597`）→ 退版。
- A-m3：§15、§9 的舊敘述；S' 不重跑 lint；§11 加「S' 期間節點 dockerd 升版」；§17 加「PR② 合併＝承諾換組」。
- A-m4＝B-m7：`PKG_FILE_DEPENDS` 加檢查腳本本身。
- A-m5：迴圈 `|| exit 1`；§3 不檢查這四檔、T-L1 改寫；四檔同一組加檔名集合；sh 與 Python 兩版用同一張測試向量表。
- A-m6、B-m5：reader-test 權限、§5–§7 的 `set` 說法、§6 後備規則、`file_at` 參數進 §0a、§11／§17 的出口、T-O3 加「真的跑到 firstload 載入段」、flow.mmd 幾處。
- B-m1：SBOM 與 tar 一一對應（R11 第 7 步、發布腳本、`cve-collect`）。
- B-m2：§15 改寫為「R11 每次簽章時驗；兩次簽章之間取決於 Batman-P 寫權」。
- B-m3：紀錄的 SBOM 鍵 `ots/<set>/sbom-<tar>.cdx.json`；`metadata.component.version` 明寫；WSL 組放三個 `field/` 資料夾。
- B-m4：attest 的 `with:` 規則改為「不准 `needs.reader-test`、`subject-path` 固定」；composite 第二層進 `OTS_ACTIONS`。
- B-m6：R1 兩段 `--full-history`；第二段是「淨差為空」，不是「沒有 commit」。
- B-m9：「PR② 合併、那一組沒簽就又換 `set`」→ 每版拒簽，出口 revert PR② 或等下一組（§4.6、§11）。
- B-m10：沒有 `images.*` 時，IMAGE 集合必須等於凍結的 `LEGACY_OTS_IMAGES`。

## 00. 第六輪之後的變更（v7；保留供對照）

| 發現 | 處理 | 在哪 |
|---|---|---|
| **B-MAJOR-2**（下限靠列舉：build job checkout 整個 repo，下限內的連結可指到下限外） | **決定 5**：build job 用 `actions/checkout` 的 sparse checkout（`sparse-checkout-cone-mode: false`），清單**正好是下限**（同 Batman-P `cve-report.yml:23-30` 的做法）；checkout 後斷言 `git ls-files` 只在下限內、`find -type l` 為空；R11 以 `git ls-tree -r <commit> -- <下限>` 檢查 mode，**連結（120000）與 gitlink（160000）→ 拒簽**；lint 要求 build job 的 sparse 清單＝下限常數、不准第二個 checkout、不准 `vars.`／`secrets.`／`github.event` 內容進 `run:` | §4.1、§4.5 第 4a 步 |
| **B-MAJOR-3**（SBOM 沒有證明、可被同名 artifact 覆寫、沒記進紀錄） | SBOM 也由 attest job 證明（以 artifact ID 下載）；發布腳本對每份 SBOM `gh attestation verify`；R11 第 7 步驗 `ots/<set>/sbom-*` 的證明，`record()` 把它們的雜湊記進 `record.json` 與擁有者的 log；`cve-collect` 用紀錄雜湊比 SBOM | §4.1、§4.2、§4.5、§4.5a |
| **A-M3＝B-MAJOR-1**（編譯檢查比 `set`，換組期間 main 編不出、簽不出） | 編譯檢查**不再比** `deploy/ots/image/set`；只比韌體自己帶的檔：IMAGE＝`images.tags`、四檔同一組。簽章：R11 第 4 步對「**擁有者的 log 裡已簽過的同一組**」放行（位元組已審、已簽），R1 把 `commit..pin` 的下限變動列為「待下一組」。所以換組期間 OS 修正照常編、照常簽；§10、§11 補這個狀態 | §4.4a、§4.5、§10、§11、§17 |
| **A-M1＝B-MAJOR-4**（OpenWrt 增量建置不重跑檢查） | `batman-payload-host/Makefile` 加 `PKG_FILE_DEPENDS:=$(CURDIR)/../../deploy/ots`（firmware `include/package.mk:114`、`:156` 把它算進 prepared 雜湊並追蹤變動）；T-L2 在**已建過的樹**上做，負對照是沒有這一行 | §4.4a、T-L2 |
| **A-M2**（檢查要到 PR② 才進 Makefile） | 檢查那一行與 `PKG_FILE_DEPENDS` 放進 **PR①**；四個 `install` 用 `[ -f ]` 判斷，`check-payload-manifest.sh` §3 照同一條件 | §4.4a、§4.6 |
| **A-M4**（下限包含 PR 檢查、一致性腳本、lint 拷貝、reader-test） | 分目錄：下限只有 `scripts/ci/ots-build/`（`fetch-pinned.sh`、`ots_sbom.py`，build job 執行的全部）；`scripts/ci/ots-check/`（`check-ots-images.sh`、`ots-images-consistent.sh`、`lint-ots-images.py`、`reader-test.sh`）**不在下限**；reader-test 在 workflow 裡只是一行呼叫 | §4.1、§5 |
| B-m（`git log --literal-pathspecs` 會 fatal，審查 B 實跑） | 一律寫成 `git --literal-pathspecs log`／`diff` | §4.5 |
| B-m（第 10 步的後備可被 token 強迫走到） | 擁有者的 log 裡上一版紀錄**有** `ots.manifest` 雜湊時，`releases/<prev>/ots.manifest` 必須存在且相符，缺 → 拒簽；只有 log 裡沒有這個雜湊（v7 之前簽的）才走 `c.prev["feed"]` | §4.5 第 10 步 |
| B-m（R11 沒在簽章時重做編譯檢查） | R11 對 rootfs 再跑一次一致性規則（同一支腳本的 Python 版，§4.5 第 8 步） | §4.5 |
| B-m（`field/ots-wsl-*` 不合 cve-collect 的 field 規則） | 照既有 field 規則命名（`cve-collect.py:265`、`:270`），實作時對齊 | §4.5a、§0a |
| B-m（沒有 `ots_set` 就當 none、token 能改 `cve-collect.py`） | records 與 `cve-collect.py` 的完整性取決於 Batman-P 寫權，和 #108 全部紀錄相同；照實列殘餘（§16） | §16 |
| B-m（lint 缺 `vars`／`secrets`、attest 輸入、`BUILDKIT_SYNTAX`） | lint 加：build job 不准 `vars.`、`secrets.`；attest job 的輸入只准 `needs.build.outputs.*`；不准 `BUILDKIT_SYNTAX`、`--build-arg BUILDKIT_*` | §4.1 |
| A-m（四檔不一定同一組） | 一致性：`images.source` 的 `set` 推出的 OTS tag 必須在 `images.tags` 裡 | §4.4a |
| A-m（預載卡、閘門還不是 `valid` 的節點 OTA 一定退版） | §11 加一列；屬決定 4 的殘餘 | §11、§16 |
| A-m（耦合的出口漏寫） | §16 寫回：試用中操作員 `batman-slot commit`（`batman-autocommit:699-712`）、或移走 tenant | §16 |
| A-m（reader-test `permissions: {}` 不能 checkout） | reader-test `contents: read`（只讀；沒有 id-token、沒有 attestations） | §4.1 |
| A-m（`file_at` 參數、Makefile 呼叫寫法） | 實作細節，進 §0a | §0a |

第六輪 A 的另兩條 MINOR（上一版 `ots.manifest` 可能是舊快照、PR③／PR② 順序只靠流程）：前者由第 10 步的雜湊規則處理；後者維持 T-S5 證明順序，不加機制。

## 0. 第五輪之後的變更（逐條，v6；保留供對照）

| 發現 | 處理 | 在哪 |
|---|---|---|
| A-B1 BLOCKER（sysupgrade stage 1 在 procd 的 validate 裡等 35 秒 → 看門狗） | **決定 4**：節點不改，`ota-armed.tenants` 整個拿掉；沒有等待 | §4.7 |
| A-M1（35 秒短於 guardian 間隔） | 同上，消失 | — |
| A-M4（`autocommit.log` 另有三個讀者） | 同上，不新增 log 行；退版原因照今天寫在 `autocommit.log` 的 `TRIAL-REVERTED … reason=`（`batman-autocommit:245-247`） | §4.7、§11 |
| A-m1–m6（節點細節） | 同上，消失 | — |
| **A-M2＝B-MAJOR-1**：PR① 換 tag，R11 第 10 步在 PR①→PR② 之間、與第一組出貨那一次都不會跑 | (1) **tag 改在 PR② 換**，和四個清單檔同一個 PR（`ots.manifest`、`profile.yaml` 不是輸入，換它們不影響 R11 第 4 步）；PR① 之後 main 上的 tag 仍是 `1.7.13-arm64`。(2) **韌體編譯時的一致性檢查**：`ots.manifest` 的 IMAGE 集合必須等於 `images.tags`；沒有 `images.tags` 時不准出現帶 `-s<k>` 的 tag。不符 → 編譯失敗（決定 4）。(3) R11 第 10 步**不依賴** `payload-images/`：只要 rootfs 有 OTS 的 golden `ots.manifest` 就跑；上一版沒有 `releases/<prev>/ots.manifest` 就從 `c.prev["feed"]` 讀；只有沒有 log 的第一次發版才不比。刪掉「`ots: none` → 不比」 | §4.1、§4.4a、§4.5、§4.6 |
| **B-MAJOR-2**：產出證明檔的 job 執行下限外的程式（firstload、`tests/prov-p2/…`） | 建置 job 只執行下限內的程式與 40 hex 釘住的 action；**讀者測試搬到另一個 job**（`needs: build`、`permissions: {}`）；attest job `needs: [build, reader-test]`，**用建置 job 輸出的 artifact ID 下載**；lint 加三條；§15 寫「下限 = 產出被證明檔的 job 執行的全部程式」 | §4.1、§15 |
| **B-MAJOR-3**：第一組時 R1 的 OTS 段是空的 | 起點改成**掃擁有者的 log**（`c.log`），找最近一筆 `ots_set ≠ none` 的 `ots_source_commit`，而且它是 `commit` 的祖先；找不到 → 列下限路徑的**完整歷史**（行數照實印）。拿掉 `c.prev["feed"]` 這條 | §4.5 |
| **A-M3＝B-m1**：第 9 步掃的是 token 改得到的 `sign-records.jsonl` | 第 9 步改成迭代擁有者本機的 `c.log`，records 的檔拿 log 裡的雜湊比 | §4.5 |
| B-m2：`lint_ots_images` 晚於第一次建置 | dispatch 排在 PR③ 之後（PR② 本來就等 PR③） | §4.0、§4.6 |
| B-m3：BuildKit 與 Dockerfile 的拉取沒釘 | 用 `docker` 驅動（27.3.1 dockerd 內建 BuildKit），不用 `docker-container`；lint：`# syntax=` 不准出現（除非帶 `@sha256:`）、`FROM` 與 `RUN --mount=…,from=` 都帶 `@sha256:`、不准 `ADD http…`／`ADD git…` | §4.1 |
| B-m4：`engine=` 要來自建置用的 dockerd | `engine=` 從建置 socket 讀；斷言 buildx 的 endpoint 是這個 socket；`docker save` 也走這個 socket | §4.1 |
| B-m5：`file_at` 沒有上限 | 先 `git cat-file -s` 量大小，超過上限就拒簽；`git diff --no-ext-diff --no-textconv` | §4.5 |
| B-m6、A-m4：helper `arm` 時限 | 節點不改，不再相關 | — |
| B-m7：`cve-collect` 三個小洞 | 只掃被已簽紀錄引用的 set（已 commit 未簽的列在 `summary.md`）；以 set 去重；`releases/<v>/ots-images.sha256` 先對紀錄的 `sha256` 再比 | §4.5a |
| B-m8：下限只在擁有者跑的是 pin 那一版 `release_sign.py` 時有效（既有，所有 R 共有） | 照實寫進 §15；轉 B 組 | §15、§16 |
| B-m9：`inputs.txt` 幾乎沒有用途 | **拿掉**：輸入集合就是下限常數 | §4.1、§4.5、§6 |
| A-m7：card405 的 `$TMP` 門檻太高 | 開頭要求 `images.size ＋ 2 GiB`；每個 tar 上限 `2 × images.size` 保留；邊寫邊查 | §4.3 |

### 0a. 實作細節（進實作 PR 的清單，各附測試）

前幾輪留下的照舊：
- `REPAIR_P1`／`P6_PAYLOAD` 拒絕；`$OUT.part`；peeled tag；降版輸出行；WSL 空間；檔名契約；映像數照實印；
- `bcm2710`＋`P6_IMAGES` 拒絕；主機版 relverify 清 `GOOS`／`GOARCH`；`python3` 工具檢查；
- card405 的 `-m 0` 與放入後量 `df`；中斷表的 loop；分段路徑當位置參數；
- CI 自己的 containerd；PR 檢查的 `gh run view`；
- （v8）`c.file_at` 的四個參數（`release_sign.py:264`）照實作；Makefile 迴圈每次迭代 `|| exit 1`；一致性規則的 sh 版與 Python 版由同一張測試向量表驅動；`check-payload-manifest.sh` §3 不檢查 `images.*`；
- 述詞函式參數化（R2–R6 輸出不變）；`.gitattributes` `deploy/ots/images.* -text`；R11 讀 `gh` 輸出受 B 組 S-b 涵蓋；上傳中斷只刪未完成的 asset（⚠️ GitHub 行為）。

---

## 1. 問題（現況，2026-12-18／19 讀程式碼）

1. **新格式卡不預載 OTS（#159 的回歸）**：舊格式 `P6_PAYLOAD`（`scripts/build-ab-image.sh:225-235`）；新格式 `scripts/lib/card405.sh:170` 只 `mkfs.ext4` 一個空 p6。
2. **OTS 映像沒有釘死、由人在 WSL 建**：`deploy/ots/Dockerfile:15`、`:19`、`:29`；`deploy/ots/profile.yaml:89`、`:112`、`:117` 只用 tag。
3. **燒卡時沒驗映像**：節點 firstload 只比對同一張卡上的 `manifest.sha256`（`batman-ots-firstload:131-143`）。
4. **`build-board --card-only` 在 Pi 4 做不出卡**：firmware `scripts/build-board.sh:256-263` 只傳舊變數；`build-ab-image.sh:130-134` 拒絕 #405 映像。
5. **OS 提交綁在每個 tenant 的健康上**：沒有閂的 tenant 要 drift OK 才提交（`batman-autocommit:16`、`:607-617`）。預載之後，OTS 起不來的節點每次 OTA 都退版。**本版不解（決定 4）**，照實列為殘餘（§16）。

## 2. 影響

- 現場新做的 Pi 4 卡沒有 TAK 伺服器。
- OTS 映像內容取決於建的那天。
- 沒有 SBOM 可對 CVE（#73 第 4 關）。
- 卡裡的容器映像沒有機器檢查說「這就是這版韌體要的那一組」。
- 韌體要的 tag 和它帶的映像組可能不一致，今天要到節點上才發現。

## 3. 先前技術（Prior art）

調查原文：`405-card-ots-prior-art.md`。每條附網址與 ✅／⚠️；第三輪依停止規則重做過，第四輪加兩列。證明與 SBOM 沿用 #108 的 `108-prior-art.md` §E、§F。

**調查都沒有遇到專利文件**（no patent documents met）；本設計用的都是公開標準與開源工具。

| 主題 | 既有做法 | 本設計採用 | 不同處與理由 |
|---|---|---|---|
| 做卡時預載容器 | balena `preload`；Foundries `/var/sota/…`；Mender、Yocto `container-import` 帶 tar、裝置上載入 | 資料分割區（p6）放 `docker save` 的 tar；節點第一次開機 `docker load`（既有 firstload） | 帶 tar 的代價算進 p6（最小卡 32 GB）。不採 balena：燒卡電腦是 WSL，而節點的載入、隔離、閘門流程已審過、真機跑過 |
| 預載清單寫在哪 | Torizon `*.lock.yml`＋TUF；Foundries `APP_SHORTLIST`＋TUF；Ubuntu Core `snap-revision` 在簽過的 assertion 裡 | 雜湊寫進系統自己已簽的發版內容（`payload-images/`，隨 `root.squashfs` 由 S 簽） | 沿用韌體已有的離線簽章鏈；節點端驗這份清單本版不做（S-c） |
| **一致性在建置時擋**（第五輪） | Torizon `platform push --canonicalize` 在發布時把 compose 檔的 tag 換成 digest，對不上就失敗；Yocto `container-import` 在建置時找不到映像就失敗 ⚠️ | 韌體編譯時檢查 `ots.manifest` 的 IMAGE 集合＝`images.tags`，不符就編譯失敗 | 檢查只看韌體自己帶的兩份檔；和「現場節點上有什麼」的比較只能在簽章時做（要上一版的紀錄），由 R11 第 10 步擋 |
| 目標名稱先定、再建（第四輪） | TUF targets metadata；lockfile；Foundries 遞增的 target 編號 | set 名稱 `ots-<版本>-s<k>` 在建置前寫進 repo | 不宣稱可重現，「同名同位元組」靠簽章時掃擁有者的 log |
| OS 更新何時提交（第三輪重做） | 上述系統都不以「所有 app 健康」為 OS 提交條件 | **本版不改**（決定 4）：照今天全擋，退版原因寫進 log | 擁有者之後另出一版解；先前技術已記在 prior-art 檔 |
| 綁定的核對點（第三輪重做） | TUF／in-toto：簽 target 的人先驗來源紀錄；SLSA「verify provenance before use」 | R11 驗四個清單檔的 GitHub 證明，在證明說的 commit 上 lint、比對到 pin 的輸入 | 沿用 `r2_r6_attestations`（`release_sign.py:376-400`），參數化 |
| 核對範圍由誰定（第四輪） | in-toto layout 的 `expected_materials` 由 layout 擁有者簽 | 下限常數在擁有者手上的 `release_sign.py`；v6 拿掉 repo 清單 | 改下限的 commit 出現在 R1 |
| **產出步驟與測試步驟隔離**（第五輪） | SLSA Build L3：產生 provenance 的步驟與使用者定義的步驟隔離；in-toto：每一步只有它宣告的 materials ⚠️ | 產出證明檔的建置 job 只執行下限內的程式；讀者測試在另一個 job，attest 用 artifact ID 取建置 job 的那一份 | 不宣稱 L3（不用可重用 workflow）；隔離只到 job 邊界 |
| Python 依賴釘選 | pip 雜湊模式；建置期依賴（pypa/pip#12942）先裝好、`--no-build-isolation` | 兩段 | 禁止 `--no-require-hashes` |
| apt 釘選 | deb822 `Snapshot:`／repro-sources-list.sh | 釘一個快照時間點 | — |
| 基底與可重現 | digest；`SOURCE_DATE_EPOCH` | 照做 | **不宣稱可重現** |
| 工作流程釘選 | #108 `lint_workflows`（`release_sign.py:623-664`） | 拆通用規則，加本 workflow 規則 | lint 只防失誤，不防蓄意（§15） |
| 建置工具與讀者同版 | — | CI 起 sha256 釘住的 dockerd 27.3.1 靜態版建、存、載；R11 比對 `tools.lock` 與 rootfs 的 dockerd 版本 | §14 |

採用的結構：
- balena／Foundries：做卡時放進資料分割區；
- Mender：帶 tar、裝置上載入；
- Torizon／Foundries／Ubuntu Core：預載清單在系統已簽的發版內容裡；
- Torizon／Yocto：一致性在建置或發布時擋；
- TUF／SLSA／in-toto：目標名稱先定、簽之前驗來源紀錄、範圍由簽的人定、產出步驟隔離。

## 4. 設計

### 4.0 流程總覽（v8 改）

1. **PR①**：
   - `deploy/ots/image/`（含第一個 `set`）、`ots-images.yml`；
   - `scripts/ci/ots-build/`（`fetch-pinned.sh`、`ots_sbom.py`）——下限；
   - `scripts/ci/ots-check/`（`check-ots-images.sh`、`ots-images-consistent.sh`、`lint-ots-images.py` 的 CI 拷貝、`reader-test.sh`）——不在下限；
   - `feed/batman-payload-host/Makefile`：`PKG_FILE_DEPENDS` 與一致性檢查那一行（四個 `install` 以 `[ -f ]` 判斷）；
   - card405 的 `P6_IMAGES`；`.gitattributes`。
   - **不換** `ots.manifest`／`profile.yaml` 的 tag。

   → 合併。
2. **PR③**（B 組之後）：`release_sign.py` 的述詞參數化、lint 拆分、R1 分段、R11-OTS、`record()`。另有 Batman-P `cve-collect` 讀者 PR。→ 合併。
3. 擁有者在 main dispatch `ots-images.yml`。產出：三個 tar、四個清單檔、三份 SBOM；證明：以上每一個檔各一份。
4. 發布腳本：下載、驗證明（含 SBOM）、gzip，上傳 Batman-P release `<set>`；印出 `ots/<set>/` 給擁有者 commit；印出四個檔。
5. **PR②**：`deploy/ots/images.{sha256,size,source,tags}`；`profile.yaml` 的 OTS `ref`、`chown_image` 換成 `batman/ots:<版本>-arm64-s<k>`，重新產生 `ots.manifest`。PR 檢查與韌體編譯都要求兩者一致。→ 合併。
6. firmware 改 pin → 建置（一致性檢查，增量建置也會重跑）→ `release_sign.py`：R1 列出輸入變動，R11-OTS 一次核對 → S 簽 → 紀錄。
7. 做卡：`P6_IMAGES` 用 Batman-P release `<set>`；card405 驗 S、比對、量空間、放進 p6。
8. 節點：不變。

### 4.1 OTS 映像在 CI 建（`.github/workflows/ots-images.yml`，Batman；v8 改）

**專用目錄 `deploy/ots/image/`**（建置 context 就是這個目錄，經 PR 改）

| 檔 | 內容 |
|---|---|
| `Dockerfile` | 從 `deploy/ots/` 搬來。`FROM python:3.13@sha256:…`；不寫 `# syntax=`；apt 釘一個快照時間點；OTS 分兩段裝：`build-requirements.lock` 帶雜湊 → `pip wheel --no-deps --no-build-isolation`（完整 clone、帶 tag）→ `requirements.lock` 每行帶雜湊、`--require-hashes`；lock 記的 OTS commit 等於 `v<版本>^{}` |
| `build-requirements.lock`、`requirements.lock` | pip 雜湊模式 |
| `upstream.lock` | 一行一個：`<ref> <digest>`（postgis、rabbitmq） |
| `tools.lock` | 一行一個：`<名稱> <版本> <https 網址> <sha256> <最大位元組>`。名稱為 `dockerd`（官方靜態 tgz，含 containerd、runc、docker CLI）、`buildx`、`syft`。⚠️ 網址與內容實作時確認 |
| `set` | 一行，本組的名稱 `ots-<OTS 版本>-s<k>`，格式見 §6 `SET` |
| `.dockerignore` | `*`，再放行 Dockerfile 用到的檔 |

**set 與 tag**（擁有者決定 3）
- OTS 的 tag 是 `batman/ots:<OTS 版本>-arm64-s<k>`，由 `set` 決定。
- 改 `deploy/ots/image/` 任何一個檔的 PR，要把 `set` 改成新名稱，`k` 比用過的都大。PR 檢查提醒；R11 第 9 步擋同名不同位元組。
- **`ots.manifest`、`profile.yaml` 的 tag 在 PR② 換**，和四個清單檔一起；它們不是輸入。
- `deploy/ots/build-arm64.sh` 留作 WSL 開發用，tag 也從 `set` 讀；CI 不呼叫它。

**下限 `OTS_INPUTS_FLOOR`**（`release_sign.py` 的常數）：`deploy/ots/image`、`.github/workflows/ots-images.yml`、`scripts/ci/ots-build`。**由構造成立**（決定 5；v8 補到 `.git`、job 設定、action 這一層）：
1. **工作樹只有下限**：build job 只 checkout 這幾個路徑（sparse checkout、非 cone 模式、`persist-credentials: false`）。
2. **checkout 後、任何下限內的程式執行前**，由 workflow 裡固定的斷言步驟（不呼叫下限外的程式）做：
   - `git rev-parse HEAD` = `$GITHUB_SHA`；
   - **看磁碟**：`find . -path ./.git -prune -o -print` 的每一項都在下限內；沒有連結；
   - **看 index**：`git ls-files -t` 中狀態 `H`（在工作樹）的項目，正好等於 `git ls-tree -r --name-only HEAD -- <下限>`（sparse 時 index 本身是完整的，所以不能直接拿 `git ls-files` 比，審查 A、B 第七輪實跑）；
   - **位元組**：下限內每個檔 `git hash-object --no-filters <檔>` = `git ls-tree` 的 blob（擋住根目錄 `.gitattributes` 的 `eol`、`working-tree-encoding`、`ident` 轉換）；
   - 任何一項不符 → FAIL；
   - **然後 `rm -rf .git`**：之後下限內的程式拿不到 git 的物件庫（`git show HEAD:<下限外>` 失敗）。`images.source` 的 `commit=` 取自 `$GITHUB_SHA`。
3. **job 設定是白名單**、**action 在擁有者持有的清單裡**（下面的 lint）。
4. 簽章時 R11 第 4a 步：下限內沒有連結與 gitlink；每個下限路徑在 `commit` 上至少有一項；`git check-attr -a` 對下限內的路徑沒有任何屬性。
5. **不在構造內、照實列殘餘**：**網路**。下限內的程式仍可連網讀任何東西；只靠 R1 的人工審查與「只透過 `fetch-pinned.sh`、雜湊釘住」的慣例（lint 禁止 build job 呼叫 `curl`、`wget`、`git`）。這在 hermetic 之外（§16）。
- workflow 檔本身由 GitHub 從 commit 讀，它在下限裡。

**不在下限的 CI 程式**：`scripts/ci/ots-check/`（PR 檢查、一致性腳本、lint 的 CI 拷貝、讀者測試）。改它們**不必換組**。它們碰不到被證明的檔（reader-test 只讀 build 的 artifact；attest 以 artifact ID 取 build 那一份）。

**觸發與權限**
- 觸發：`pull_request`（只建、只測，不產生 set）與 `workflow_dispatch`（只在 `refs/heads/main` 產生 set）；沒有 `push`，沒有 `inputs`。
- **build** job：`contents: read`；sparse checkout ＝ 下限。
- **reader-test** job：`needs: build`，`contents: read`（只讀；沒有 `id-token`、`attestations`）；完整 checkout，呼叫 `scripts/ci/ots-check/reader-test.sh`。
- **attest** job：`needs: [build, reader-test]`；只在 `github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch'` 時執行；`id-token: write`、`attestations: write`、`actions: read`；不 checkout。
- `runs-on: ubuntu-24.04-arm`（`.github/workflows/ci.yml:429` 已用）。

**工作流程規則**

PR③ 把 `release_sign.py` 的 `lint_workflows` 拆成 `lint_generic`、`lint_release`（行為不變）、`lint_ots_images`；PR① 帶一份同規則的 `scripts/ci/ots-check/lint-ots-images.py` 在 CI 跑（提醒），簽章用的是 `release_sign.py` 那份。`lint_ots_images` 要求：
- 沒有任何 cache（`actions/cache` 不收 `CACHE_GUARD` 例外；不准 `cache-from`、`cache-to`、`type=gha`、`setup-*` 的 cache 輸入）。
- `permissions:` 照上一段；`runs-on` 等於 `ubuntu-24.04-arm`。
- 觸發沒有 `push`、`pull_request_target`、`workflow_run`、`inputs`；attest job 的 `if:` 正好是上面那一句。
- 不准 `uses: ./`；**`uses:` 必須正好在 `OTS_ACTIONS` 裡**：`release_sign.py` 的常數，`(owner/repo, 40 hex)` 的清單，和 `OTS_INPUTS_FLOOR` 放在一起、擁有者持有（改它的 commit 出現在 R1）；build job 只准 checkout 與 upload-artifact，attest job 只准 download-artifact 與 attest-build-provenance；composite action 內部再呼叫的 action（第二層）也列進清單與 §15 信任清單。這擋住「同一個 fork 網路裡任何 40 hex 都解析得到」（⚠️ GitHub 現況實作時確認）。
- **整個 workflow 檔**只准這些 `${{ … }}`：`needs.build.outputs.*`、attest job 的那一句 `if:`、`runner.temp`。不准 `vars.`、`secrets.`、`github.event.`、`inputs.`。
- **build job**（以 job 名稱認）——**鍵的白名單**：
  - job 的鍵只准 `runs-on`、`permissions`、`timeout-minutes`、`outputs`、`steps`（不准 `container`、`services`、`defaults`、`env`、`strategy`）；
  - step 的鍵只准 `name`、`id`、`uses`、`with`、`run`、`timeout-minutes`（不准 `shell`、`working-directory`、`env`、`continue-on-error`）；
  - 只有一個 `actions/checkout`，`with:` 正好是 `sparse-checkout`（行＝下限）、`sparse-checkout-cone-mode: false`、`persist-credentials: false`；
  - checkout 之後第一個 step 是上面的斷言步驟（內容固定、lint 比對全文），最後一行 `rm -rf .git`；
  - 之後的 `run:` 只呼叫 `scripts/ci/ots-build/` 的腳本；不准 `apt-get`、`pip`、`curl`、`wget`、`git`；
  - `scripts/ci/ots-build/` 的腳本，`source`、`.`、`import`、`exec` 的目標都在 `scripts/ci/ots-build/` 下；不准呼叫 `git`、`curl`、`wget`；Python 只准標準函式庫與同目錄的模組。
- **attest job**：不 checkout；下載只准 `actions/download-artifact` 帶 `artifact-ids: ${{ needs.build.outputs.<名> }}`；不准出現 `needs.reader-test`；`subject-path` 必須是下載目錄下的固定字串。
- **Dockerfile**：`# syntax=` 不准出現，除非帶 `@sha256:`；`FROM` 與 `RUN --mount=…,from=` 都帶 `@sha256:`；不准 `ADD http…`、`ADD git…`；不准 `BUILDKIT_SYNTAX`、`--build-arg BUILDKIT_*`。

**lint 防的是我們自己的失誤**；蓄意的作者由構造（sparse checkout、禁止連結）、R11 的證明與下限、R1 的人工審查處理（§15）。

**build job**（只看得到下限）
1. sparse checkout；上面的斷言步驟；`rm -rf .git`。
2. **起建置用的 dockerd**：
   - `fetch-pinned.sh` 依 `tools.lock` 取 dockerd 27.3.1 靜態版與 buildx；
   - 起 tgz 裡的 containerd 與 dockerd：自己的 socket；`--data-root`、`--exec-root`、`--pidfile` 都在 `$RUNNER_TEMP`；`--storage-driver overlay2`；`--bridge=none`；`--iptables=false`；傳統映像庫；
   - buildx 用 **`docker` 驅動**（這個 dockerd 內建的 BuildKit）；斷言 `buildx inspect` 的 endpoint 是這個 socket；runner 自帶的系統 dockerd 不用。
3. **一致性檢查**：`set` 的格式；`set` 的版本 = Dockerfile 的 OTS 版本。不符 → FAIL。
4. **postgis、rabbitmq**：照 `upstream.lock` 的 digest 拉、`docker tag` 回 ref、`docker save`。
5. **OTS**：context `deploy/ots/image/` 建，tag 由 `set` 決定，`docker save`。
6. **產出 `images/`**：三個 tar；`images.sha256`（照檔名排序）；`images.size`；`images.tags`（必須等於「`set` 的 tag ＋ `upstream.lock` 的 ref」，不等 → FAIL）；`images.source`（`set=… run=… attempt=… commit=… runner=… engine=<建置 socket 的 Server 版本> engine_sha256=…`）。
7. **SBOM**：syft 由 `fetch-pinned.sh` 取；每個 tar 一份 CycloneDX JSON；`ots_sbom.py` 補寫 `specVersion` 1.6（不是就失敗）、`metadata.component.name` = tar 檔名、`metadata.component.version` = set、屬性 `batman:tar-sha256`。**公開 CI 不跑 grype**。
8. **上傳**：`images/` 與 SBOM 各一個 artifact；job 輸出兩者的 `artifact-id`。SBOM artifact `retention-days: 5`（#108 O1）。

**reader-test job**（`needs: build`；可以執行下限外的程式，因為它碰不到被證明的那一份）：呼叫 `scripts/ci/ots-check/reader-test.sh`：
- 下載 build 的 `images/` artifact；起全新的 dockerd 27.3.1（空 data-root），`docker load` 每個 tar；
- Server = `tools.lock` 的 dockerd 版本；containerd = tgz 那版；`images.tags` 每一行 `inspect`；
- OTS 版本字串 = `GATEWAY_OTS_VERSION`（`deploy/ots/gateway/batman_eud_gateway/app.py:317-327`）；
- firstload 的載入段（`tests/prov-p2/firstload-gate-255.sh:18-19` 抽出，`busybox sh`）；
- 峰值量測：P6_MIN 大小的 loop ext4（`-m 0`）當 data-root 載入一次，記 `df` 峰值（T-O6）。
- 失敗 → attest 不跑，沒有證明。

**attest job**
- 用 `artifact-ids` 下載 **build job 上傳的那兩份**（`images/`、SBOM）；reader-test 即使上傳同名 artifact（⚠️ `overwrite`），也換不了以 ID 指定的那一份；以 ID 下載失敗 → 沒有證明（fail-closed）。
- 對三個 tar、四個清單檔、三份 SBOM 做 build provenance（SLSA L2）。
- R11 驗四個清單檔與三份 SBOM 的證明；tar 的證明給發布腳本與稽核用。

### 4.2 發布一組映像（`scripts/ots-images-publish.sh`，擁有者的電腦，一般使用者）

**權杖**
- fine-grained token：Batman-P `contents: write`（release 需要）、Batman `actions: read`。
- 放在 `~/.config/batman/ots-publish.token`（0600），腳本只以 `GH_TOKEN` 讀它。
- **照實寫**：Batman-P 就是簽章紀錄的 repo（`release_sign.py:6`），`contents: write` 能改整個 repo；所以腳本**只上傳 release 檔**，`ots/<set>/` 由擁有者以自己的身分 commit。這台電腦本來就有完整權限的 `gh` 登入（X9），token 不降低 X9 的風險，只讓「token 檔單獨外洩」時的範圍變小。

**步驟**（v7、v8 改：第 1 步的 `gh attestation verify` 也對三份 SBOM 各做一次，而且 SBOM 的 `(metadata.component.name, batman:tar-sha256)` 集合要正好等於 `images.sha256` 的 `(檔名, 雜湊)`；第 4 步印出的 `ots/<set>/` 只含驗過的 SBOM。）
1. **驗來源**：`images.source` 先驗格式（§6）；`gh run download <run>`；`gh run view --json headSha,event,headBranch,path`：run 是 main 上 `ots-images.yml` 的 dispatch，`headSha` = `commit`；`gh attestation verify` 每個 tar 與四個清單檔（`--repo`、`--signer-workflow …/ots-images.yml`、`--source-ref refs/heads/main`、`--source-digest <commit>`、`--deny-self-hosted-runners`）。任何一項不過、或 API 回 5xx → 停。
2. **壓縮**：每個 tar `gzip -n -9`；超過 1.9 GiB 切成 `.partNN`（⚠️ 單檔上限實作前確認）。
3. **上傳**：release 名稱 **= set 名稱**。不存在 → 建立、上傳全部；已存在 → 比對 release 裡的 `images.sha256`：相同 → 只補缺的；不同 → 拒絕。狀態不是 `uploaded` 的同名 asset（⚠️）→ 刪掉它、重傳；其他一律**不刪**。
4. **印出 `ots/<set>/`**：三份 SBOM 與四個清單檔，給擁有者 commit 到 Batman-P。
5. **印出 PR② 的內容**：四個清單檔，以及 PR② 要改的 tag。

### 4.2a PR 檢查（`scripts/ci/ots-check/check-ots-images.sh`，`ci.yml` 一個 job，`actions: read`、`contents: read`；v7 改路徑）

這個 repo 的 PR 檢查不是必過的（`ci.yml:5`），PR 跑的也是它自己那一版的腳本，所以它**不是綁定**；綁定在韌體編譯（§4.4a）與 R11（§4.5）。

1. **輸入與映像組不一致**（每個 PR）：`images.source` 的 `commit` 到 HEAD 之間，下限路徑有變動 → **提醒**（`images stale: bump deploy/ots/image/set and rebuild before the next image change`）；輸入有變但 `set` 沒變 → 提醒（`set not bumped`）。這段時間 main 照常編譯、照常簽（§4.5 第 4 步）。
2. **動到 `images.*` 的 PR**。以下任一項 → 紅：格式；run 不是 main 上的 dispatch、沒成功、`headSha` ≠ `commit`；artifact 的四個檔和 PR 裡的不相等；API 5xx、artifact 過期。
3. **一致性**（每個 PR，和韌體編譯同一支 `ots-images-consistent.sh`）→ 不符就紅。

### 4.3 燒卡（`scripts/lib/card405.sh`，新參數 `P6_IMAGES`）

`P6_IMAGES=<一個資料夾>`，選填；不給就和今天一樣。

1. **只在 S 驗過時允許**：`TRUST` 是 rel 或 bench；`other`／`UNVERIFIED` → 拒絕；`REPAIR_P1=1`、`P6_PAYLOAD` 有值 → 拒絕。
2. **讀清單**：從已驗 S 的 `root.squashfs` 以 `unsquashfs -cat` 逐檔讀 `payload-images/opentakserver/images.sha256`、`images.size` 與 `payload-golden/opentakserver/ots.manifest`。每個 channel 都當不可信輸入：大小上限（各 64 KiB）、格式（sha256sum 兩欄、檔名契約、整數）。任何一個缺或不對 → 拒絕。
3. **取得 tar**：
   - `SUDO_USER` 有值，且 `id -u "$SUDO_USER"` ≠ 0，否則拒絕（`wsl -u root` 沒有 `SUDO_USER`）；
   - 以使用者身分列出 `P6_IMAGES`，並以使用者身分執行 `sudo -u "$SUDO_USER" sh -c 'cat -- "$@" | gunzip' sh <分段…>`；分段照數字排序；
   - root 只收標準輸出，寫進 `$TMP`（磁碟上、0700）；不打開使用者的路徑、不解析 gzip；
   - 每個 tar 上限 `2 × images.size`，有逾時；
   - `$TMP` 開頭要有 `images.size ＋ 2 GiB` 的可用空間，寫入時邊寫邊檢查；
   - 子程序 pid 記下，cleanup 收。
4. **比對**（root 的副本）：tar 集合與 `images.sha256` 完全相同，每個 SHA-256 相等；之後才以 `tar -xOf <tar> manifest.json`（上限 1 MiB）交給 `python3 -I` 的小解析器取 `RepoTags`；聯集等於 `ots.manifest` 的 `IMAGE` 集合，每個 tar 至少一個。
5. **p6 大小**：T＝tar 總大小；I＝`images.size`；M＝最大的單一 tar。預設 `P6_MIN = ceil((T + I + M) × 1.03 / MiB) + 2048`（1.03：inode 表約 1.56% 加 journal；`-m 0`；2048：log、state、crash、canary 的 16 MiB 門檻 `batman-autocommit:132` 與 docker 其他暫存）。`P6_MB` 沒給 → 用 `P6_MIN`；給了而小於 → 拒絕。卡的映像 `4016 + P6_MB + 2` MiB 大於 28672 MiB → 拒絕（⚠️ 32 GB 卡用手上的卡量）。**放進 tar 之後再量一次**：p6 `df` 的可用空間 ≥ I＋M＋2048 MiB，否則拒絕。估計：P6_MIN ≈ 15 GiB、映像 ≈ 19 GiB。
6. **寫入 p6**（`mkfs.ext4 -m 0`）：`apps/opentakserver/images/`（root、0755）放 tar（0644）與 `manifest.sha256`（= 已簽的 `images.sha256`）；`apps/opentakserver/ots.manifest` 從已簽的 golden 複製，0644 root；其他設定由節點 refresh 補齊（`95-batman-storage:510-530`）。
7. **輸出**：rel `P6: <n> images preloaded, verified against payload-images/opentakserver/images.sha256 (signed with the image); OTS needs a Pi 4 with 8 GB and a card >= 32 GB`；bench `… (bench: test root T, public — not an authenticity check)`。

**旁路**：沒有。

### 4.4 `build-board.sh --card-only` 在 Pi 4 走新格式（firmware）

- **建置時**（非 root）：以樹的擁有者身分、清掉 `GOOS`／`GOARCH`，`go build` 主機版 `batman-relverify`；`--card-only`（root）把它傳成 `RELVERIFY`。
- **第 9 步 Pi 4**：傳 `PAYLOAD`、`MANIFEST`、`EEPROM="${EEPROM:?…}"`、`RELVERIFY`、`P6_IMAGES`；不傳 `ROOTFS`／`BOOTDIR`／`P6_PAYLOAD`；跑新格式不變式（N1–N6）。
- `bcm2710` 加 `P6_IMAGES` → 拒絕。

### 4.4a 韌體裡的清單與編譯時的一致性檢查（`feed/batman-payload-host/Makefile`，決定 4；v8 改）

**PR①** 在 `feed/batman-payload-host/Makefile` 加：
```
PKG_FILE_DEPENDS:=$(CURDIR)/../../deploy/ots $(CURDIR)/../../scripts/ci/ots-check/ots-images-consistent.sh
```
firmware 的 `include/package.mk:114` 把 `PKG_FILE_DEPENDS` 算進 `.prepared_<md5>` 的雜湊，`:156` 追蹤其中檔案的變動；（`include/depends.mk:14` 的 `find_md5` 看路徑與 mtime）所以只改 `deploy/ots/` 或檢查腳本本身的 pin，在已建過的樹上也會重新 prepare、重新 install，一致性檢查會重跑（審查 A、B 第六輪的 M1／MAJOR-4）。

**PR①** 在 `batman-payload-ots` 的 install（`Makefile:151-`）加：
```
sh ../../scripts/ci/ots-check/ots-images-consistent.sh ../../deploy/ots
[ ! -f ../../deploy/ots/images.sha256 ] || { \
  $(INSTALL_DIR)  $(1)/usr/share/batman/payload-images/opentakserver; \
  for f in sha256 size source tags; do \
    $(INSTALL_DATA) ../../deploy/ots/images.$$f $(1)/usr/share/batman/payload-images/opentakserver/images.$$f || exit 1; done; }
```
（recipe 的每一行失敗都停住編譯，迴圈每次迭代 `|| exit 1`。`check-payload-manifest.sh` §3 **不**檢查這四個檔：存在與否由一致性腳本第 2–4 條擋。）

**`ots-images-consistent.sh <deploy/ots>`**（POSIX sh，不連網，韌體編譯與 PR 檢查共用；R11 有同規則的 Python 版，兩者由同一張測試向量表驅動（T-L2、T-S4）；rc ≠ 0 讓編譯失敗）
1. 取 `ots.manifest` 不重複的 `IMAGE` 集合。
2. 四個 `images.*` **都在**：
   - IMAGE 集合必須等於 `images.tags`；
   - 四個檔格式對（§6）；
   - **四檔同一組**（名稱層）：`images.source` 的 `set` 推出的 OTS tag（`batman/ots:<版本>-arm64-s<k>`）在 `images.tags` 裡；`images.sha256` 的檔名集合 = 依檔名契約由 `images.tags` 推出的集合。同一個 set 名稱、不同 run 的檔混在一起時，編譯擋不到（四檔的位元組只有證明能綁），由 R11 第 2 步擋（不會上機）；
   - 不符 → 失敗，印出兩邊的差。
   - **不比** `deploy/ots/image/set`：換組期間（main 的 `set` 已是下一組、`images.*` 還是上一組）照常編譯。
3. 四個 `images.*` **都不在**：IMAGE 集合必須**正好等於**腳本裡凍結的舊集合 `LEGACY_OTS_IMAGES`（今天的三個 ref：`imresamu/postgis:18-3.6`、`rabbitmq:4.3.6`、`batman/ots:1.7.13-arm64`，`ots.manifest:12`、`:25`、`:38`）。任何其他 tag → 失敗（v7 只擋 `-s<k>`，第七輪 B-m10）。
4. 只有一部分在 → 失敗。

這一步只看韌體自己帶的檔；「和現場節點上的映像比」要知道上一版，只能在簽章時做（R11 第 10 步）。

`images.*` **不在** `payload-golden/`：refresh、`chk_golden`、guardian 的 `GOLD` 都只看 `payload-golden`（`95-batman-storage:505-506`；`scripts/daily-validation.sh:615-640`；`payload-guardian-run.sh:28`），節點上沒有讀者。讀者：`card405.sh`；`ots-images-consistent.sh`；`check-payload-manifest.sh` §3；R11；`record()`。

### 4.5 簽章時（`scripts/lib/release_sign.py`，PR③，在 #405 B 組之後，同一檔；v8 改）

**R11-OTS 是 OTS 映像組唯一的核對點**。兩部分：

**(A) 每一版都跑**（rootfs 有 `payload-golden/opentakserver/ots.manifest` 就跑，和 `payload-images/` 在不在無關）

10. **IMAGE 集合和上一版比**：
    - 這一版：已驗 rootfs 的 `ots.manifest` 不重複 IMAGE 集合（`c.rootfs_cat`，64 KiB）。
    - 上一版：擁有者的 log 裡上一筆紀錄**有** `ots.manifest` 的雜湊 → `releases/<prev>/ots.manifest` 必須存在而且相符，缺或不符 → 拒簽；log 裡**沒有**這個雜湊（v8 之前簽的）→ 從 `c.prev["feed"]` 那個 Batman commit 讀 `deploy/ots/ots.manifest`（`file_at` 的四個參數見 §0a）。
    - 只有沒有 log 的第一次發版才不比。
    - 不同 → 拒簽，除非 `--allow-ots-image-change`（訊息寫明：「現場 OTS 健康的節點 OTA 到這版會退版；換組 = 重做卡」）。兩邊都有 `-s<k>` 而這一版的 `k` **比上一版小** → 訊息改寫「**降版到較舊的映像組**」，而且要另一個旗標 `--allow-ots-set-downgrade`（第 4 步同一個旗標），記進紀錄。
    - `record()` 每一版都存 `releases/<v>/ots.manifest`，雜湊進 `record.json` 與 log。
11. **一致性重做一次**（有沒有 `payload-images/` 都跑）：§4.4a 的第 2–4 條，對 rootfs 的 `ots.manifest` 與 `payload-images/`；不符 → 拒簽。

**(B) 韌體有 `payload-images/opentakserver/` 才跑**（沒有 → 紀錄寫 `ots: none`）

1. **讀**已驗 rootfs 的四個清單檔（各 64 KiB，格式見 §6）。
2. **驗證明**：四個檔各跑一次 `gh attestation verify <檔> --repo winson3QQ/Batman --signer-workflow winson3QQ/Batman/.github/workflows/ots-images.yml --source-ref refs/heads/main --source-digest <commit> --deny-self-hosted-runners --format json`。述詞（參數化的 `ATT_PREDS`）：`sourceRepositoryDigest` = `commit`；`sourceRepositoryRef` = `refs/heads/main`；`buildConfigURI`、`buildSignerURI` = `ots-images.yml@refs/heads/main`；`buildTrigger` = `workflow_dispatch`；`runnerEnvironment` = `github-hosted`；`runInvocationURI` = `…/actions/runs/<run>/attempts/<attempt>`；subject 的 sha256 = 這個檔的位元組的 sha256。
3. **commit 的位置**：`commit` 在 Batman `origin/main` 上，而且是 R8 pin 的祖先（`is_ancestor`，`release_sign.py:107`）。
4. **輸入沒變**：`git --literal-pathspecs diff --no-ext-diff --no-textconv --quiet <commit> <pin> -- <下限>`。
   - 相等 → 通過。
   - 不相等，而這一組是**上一版帶的那一組**（S'）→ 通過。「上一版帶的那一組」的判斷（v8，第七輪 A-M1＝B-MAJOR-2）**全部**成立才算：
     - `c.prev`（擁有者的 log 最後一筆）的 `ots_set` = 本組；
     - 那一筆記的**四個清單檔雜湊**都等於這一版 rootfs 的（`images.source` 帶 run、attempt、commit，所以這等於「同一次建置」）；
     - 那一筆的 `ots_source_commit` = `images.source` 的 `commit`。
     位元組在上一版簽章時已核對、審過；R1 把 `commit..pin` 的下限變動列為「**待下一組（不在這一版）**」。換組期間 OS 修正走這條。
   - 不相等，而這一組在 log 裡**更早**被簽過（不是上一版那一組）→ 這是**降版**：拒簽，除非 `--allow-ots-set-downgrade`（記進紀錄）。
   - 其他 → 拒簽（「映像組比輸入舊：改 `set`、重建」）。
   - 4a. **構造檢查**（對 `commit`）：
     - `git ls-tree -r <commit> -- <下限>` 每一項的 mode 是 100644 或 100755；有 120000（連結）或 160000（gitlink）→ 拒簽；
     - 每個下限路徑至少列出一項（父目錄被換成連結時 `ls-tree` 會什麼都列不出）→ 否則拒簽；
     - `git check-attr -a --source=<commit> -- <下限內每個路徑>` 沒有任何屬性 → 否則拒簽（根目錄 `.gitattributes` 改不到下限內的位元組；CI 那一端是 `hash-object --no-filters` 斷言）。
5. **lint**：`lint_generic`＋`lint_ots_images`（含 `OTS_ACTIONS`）對 **`commit` 那一版**的 workflow、Dockerfile、`scripts/ci/ots-build/` 跑。S'（上一版那一組）**不重跑**：它在上一版簽章時已 lint 過；否則 pin 上的 lint 規則一變嚴，上一組就過不了、OS 修正跟著卡住（第七輪 A-m3）。
6. **dockerd 版本**：三者要相等，任何一個讀不到或不等 → 拒簽：`commit` 上 `deploy/ots/image/tools.lock` 的 `dockerd` 版本；`images.source` 的 `engine=`；rootfs `dockerd.control` 的 `Version:` 去掉 `-r<n>`（⚠️ 換成 apk 時讀不到 → 拒簽）。
7. **Batman-P 那一組**：
   - `ots/<set>/images.sha256`、`images.tags` 存在而且和 rootfs 的位元組相同；
   - `ots/<set>/sbom-<tar>.cdx.json` 每一份各跑一次 `gh attestation verify`（同第 2 步的述詞）；而且所有 SBOM 的 `{(metadata.component.name, batman:tar-sha256)}` 集合**正好等於** `images.sha256` 的 `{(檔名, 雜湊)}`（一一對應，不只數份數）；
   - 缺或不符 → 拒簽。
8. **tag 綁定**：rootfs `ots.manifest` 的 IMAGE 集合 = rootfs `images.tags`（已證明）；不等 → 拒簽（(A) 第 11 步已做，這裡是有證明的那一份）。
9. **同名同位元組**：迭代**擁有者本機的 log**（`c.log`）每一筆 `ots_set` 等於本組的紀錄；那一筆記的 `ots-images.sha256` 雜湊必須等於本組的；不同 → 拒簽。

**從 git 讀的檔都有上限**：`file_at` 先 `git cat-file -s`，超過上限（workflow、腳本 256 KiB；lock 64 KiB；`ots.manifest` 64 KiB）→ 拒簽。

**R1 的清單**：除了既有的韌體、Batman 清單，另起三段。
- 兩段都用 `git --literal-pathspecs log --full-history`（不讓 merge 的 TREESAME 簡化藏起旁支）。
- **第一段**：`<起點>..<commit>` 之間動到下限的 commit。起點：迭代 `c.log`，找最近一筆 `ots_set ≠ none` 的組；取**那一組第一次被簽**那一筆的 `ots_source_commit`，而且它是 `commit` 的祖先；**找不到 → 下限路徑的完整歷史**（行數照實印）。log 裡同一個 set 出現兩個不同的 `ots_source_commit` → 拒簽（第 4 步之後不該發生）。S' 時這一段在上一版已印過，這裡只印一行「上一版帶的同一組，見 v<那一版>」。
- **第二段**：`<commit>..<pin>` 動到下限的 commit。第 4 步保證的是**淨差為空**，不是沒有 commit：「改了又改回」的兩個 commit 會在這一段出現，正是要擁有者注意的訊號。S' 時標題是「待下一組（不在這一版）」。
- **第三段**：`deploy/ots/image/set` 在 pin 上的值。只有在「pin 的 `set` 比這一版帶的新，而且這一版帶的＝上一版帶的」時標「下一組在準備」；「下限在 `commit..pin` 有變、而 pin 的 `set` 等於這一版的」時標 **`set not bumped`**；降版時標「**降版**」。

**`record()`**：在 `releases/<v>/` 寫 `ots.manifest`（每一版）；有映像組時另寫四個清單檔、七份 `attestation-ots-*.json`。`record.json` 與 log 的 `sha256` 是以檔名為鍵的字典（`release_sign.py:771`），加 `ots.manifest`、`ots-images.{sha256,size,source,tags}`、每份 SBOM（鍵 `ots/<set>/sbom-<tar>.cdx.json`，不和韌體的 `sbom.cdx.json` 衝突，`cve-collect.py:245`）；加 `ots_set`、`ots_source_commit`、`allow_ots_image_change`、`allow_ots_set_downgrade`。log 寫的是同一行（`release_sign.py:779-791`）。

### 4.5a CVE 報告的讀者（Batman-P `scripts/cve-collect.py`，#108 ⑤ 的分支 `test/108-cve-collect`；v8 改）

- `SPARSE`（`cve-collect.py:33`）與 `cve-report.yml:23-30` 的 sparse 清單都加 `ots/`（self-check `:124-125`）。
- 新正則 `SET`（§6），不沿用 `VER`（`:31`）；不合 → 紅。
- 沒有 `ots_set` 的紀錄＝`none`（records 的完整性取決於 Batman-P 寫權，和 #108 全部紀錄相同，§16）。
- **每一筆 `ots_set` ≠ `none` 的紀錄**，以 set 去重後檢查；缺任何一項 → 紅：
  - 有 `ots/<set>/`；
  - `releases/<v>/ots-images.sha256` 先對紀錄的 `sha256`，再等於 `ots/<set>/images.sha256`（同 `:236-238` 的規則）；
  - 每份 `ots/<set>/sbom-<tar>.cdx.json` 的雜湊等於紀錄 `sha256` 裡記的那一份；
  - SBOM 的 `{(metadata.component.name, batman:tar-sha256)}` 正好等於 `images.sha256` 的 `{(檔名, 雜湊)}`；`check_sbom(b, <set>)` 通過（比的是 `metadata.component.version`，`cve-collect.py:194`）。
  - **照實寫**：`cve-collect` 在 Batman-P CI 跑，讀不到擁有者本機的 log；發布 token 能同時改 SBOM 與 records 裡的雜湊。所以**兩次簽章之間**，報告的完整性取決於 Batman-P 寫權（§16）；每次簽章時 R11 第 7 步重新驗證明。
- `ots/` 裡沒有被任何已簽紀錄引用的 set → 不掃，`summary.md` 列一行「未簽的 set」。
- 版本退役是另一個設計，#405 清單留一行構想。
- 現有節點上 WSL 建的那組（tag `1.7.13-arm64`）：`field/` 一個資料夾只收一份 `sbom.cdx.json`、名稱要合 `VER`、`payload_sha256[:12]` 要等於資料夾名的 sha12（`cve-collect.py:265`、`:270`、`:273-275`）。所以放**三個資料夾**，一個 tar 一個：名稱 `1.7.13-wsl-<tar 的 sha12>`，`payload_sha256` = 那個 tar 的 sha256（擁有者手上有那組的話）；否則列殘餘（§16）。⚠️ 實作時對照 `:265-275` 確認。

### 4.6 合併順序與各 PR 驗什麼（v7 改）

| 順序 | PR | 驗什麼 | 這時真機跑過沒 |
|---|---|---|---|
| 1 | Batman PR①：`deploy/ots/image/`、`ots-images.yml`、`scripts/ci/ots-build/`、`scripts/ci/ots-check/`、Makefile 的 `PKG_FILE_DEPENDS` 與一致性檢查、card405 的 `P6_IMAGES`、`.gitattributes`、測試；**tag 不變** | T-O1–T-O7、T-C1–T-C7、T-L1、T-L2、T-Q1 | 否（T-L2 在 WSL 的已建樹上真的跑韌體建置） |
| 2 | Batman PR③（B 組之後）：參數化述詞、lint 拆分、R1、R11-OTS、`record()`；Batman-P `cve-collect` 讀者 PR | T-O4、T-S1–T-S6、T-B1 | — |
| 3 | （合併後）main dispatch → 發布 → 擁有者 commit `ots/<set>/` | T-P1、T-K1 | 否 |
| 4 | Batman PR②：`images.*`、tag 換成 `-s<k>` | T-L2、T-Q1、T-S5 | 否 |
| 5 | firmware：改 pin、`build-board --card-only` | T-F1、T-F2 | 否 |
| 6 | （出貨映像）簽章（第 10 步會要旗標，見 §17）→ 做卡 → 45d7 T-R1 | T-R1 | **是** |

- **PR① 起**，韌體編譯就有一致性檢查：PR② 之前誤把 tag 改成 `-s<k>` → 編譯失敗（第 3 條）；PR③ 之前沒有 R11 第 10 步也沒關係，因為這種韌體編不出來。
- PR② 把 tag 換成 `-s1`：IMAGE 集合和上一版不同 → R11 第 10 步拒簽，除非擁有者給 `--allow-ots-image-change`（§17 第 2 點）。
- **第二組以後**：改 `deploy/ots/image/`（含換 `set`）合併之後、下一個 PR② 之前，main 帶的仍是上一組：編譯照常；簽章時第 4 步因為這是上一版帶的同一組而通過，R1 標出「待下一組」。OS 修正照常出。
- **PR② 的合併就是「承諾換組」的那一點**：合併之後，下一版的 IMAGE 集合不同 → 第 10 步要旗標（現場要重做卡）；在準備好重做卡之前不要合併 PR②，OS 修正照 S' 出。
- **PR② 合併了、那一組還沒簽就又換 `set`**（第七輪 B-m9）：main 帶的是一個沒簽過的組，而下限已變 → 每一版都拒簽。出口：revert 那個 PR②（回到上一組，S'），或等下一組的 PR②。

### 4.7 節點：不改（擁有者決定 4）

- `batman-slot`、`platform-ab.sh`、`batman-autocommit`、`halow-status`、`reset.go` 一行不改；沒有 `ota-armed.tenants`。
- OTS 不健康的節點（RAM 不到 8 GB、tar 被隔離）OTA 時：試用中 OTS drift 不是 OK → 不提交 → 退版，和今天一樣。
- **記在 log（今天就有）**：
  - `autocommit.why` 寫健康檢查的原因（`batman-autocommit:672`），例如 `payload opentakserver: drift not OK`；
  - 退版時 `aclog "TRIAL-REVERTED … reason=<原因>"` 寫進 p6 的 `autocommit.log`（`:245-247`），`otalog_k AC REVERT … why=<原因>` 寫進 ota-trace（`:250`）。
- 擁有者之後另出一版解這個耦合（§16）。

## 5. 擁有權

| 資源 | 唯一寫入者 | 讀者（唯讀） |
|---|---|---|
| `deploy/ots/image/`（含 `set`、各 lock） | 開發者經 PR | `ots-images.yml` build job；PR 檢查；`release_sign.py` R1、R11（第 4–6 步） |
| `scripts/ci/ots-build/`（下限） | 開發者經 PR | build job；R11（第 4、5 步） |
| `scripts/ci/ots-check/`（不在下限） | 開發者經 PR | reader-test；PR 檢查；韌體編譯（一致性腳本）；lint 的 CI 拷貝 |
| `OTS_INPUTS_FLOOR` | 擁有者（`release_sign.py`，改它的 commit 出現在 R1） | R11、R1 |
| `profile.yaml`、`ots.manifest`（tag 在 PR② 換） | 開發者經 PR | 一致性檢查；韌體建置；`card405.sh`；R11 第 8、10 步 |
| `deploy/ots/images.*` | 開發者經 PR②（內容來自 CI） | 一致性檢查；韌體建置；PR 檢查 |
| CI artifact（`images/`）、SBOM artifact | build job（以 ID 為準；reader-test 能上傳同名 artifact ⚠️，但換不了以 ID 指定的那一份） | reader-test（讀）；attest（以 artifact ID 讀）；發布腳本（驗證明）；PR 檢查 |
| Actions cache | 其他 workflow（`app-tests.yml:49`、`release-scan.yml:17`） | 本 workflow 不讀（lint） |
| 證明 | attest job | 發布腳本；**R11**；`record()` |
| Batman-P release `<set>` | 發布腳本（只補；只刪未完成的 asset） | 擁有者下載給 `P6_IMAGES` |
| Batman-P `ots/<set>/` | **擁有者** | R11 第 7 步；`cve-collect.py` |
| Batman-P `releases/<v>/ots*`、`record.json` 的 OTS 欄位 | `release_sign.py` `record()` | 之後的 R11（先對 log 的雜湊）；`cve-collect.py` |
| 擁有者本機的簽章 log | `release_sign.py`（既有） | R1、R11 第 9、10 步 |
| 韌體 `payload-images/opentakserver/` | 韌體建置 | `card405.sh`；R11；`record()` |
| root 的副本（`$TMP`） | `card405.sh` | `card405.sh` |
| 卡上 p6 `apps/opentakserver/ots.manifest` | 交接：`card405.sh`（做卡）→ 第一次開機起 95 `refresh_payload_config` | payload-run、guardian、autocommit |
| 卡上 p6 `apps/opentakserver/images/` | 交接：`card405.sh`（做卡）→ 第一次開機起 firstload | dockerd |

節點上沒有新資源。

## 6. 契約

| 介面 | 寫者 / 讀者 | 格式與何時有效 | 缺、舊、格式錯 | 誰寫得到 | 對面讀者的測試 |
|---|---|---|---|---|---|
| `deploy/ots/image/set` | PR / CI build job、PR 檢查（提醒）、R1 第三段、R11（經 `images.source`） | 一行，`SET = ^ots-[0-9]{1,3}(\.[0-9]{1,3}){1,3}-s[1-9][0-9]{0,5}$`；版本 = Dockerfile 的 OTS 版本 | 不合 → CI FAIL；韌體編譯**不讀**它 | repo 寫權 | T-O2、T-S2 |
| `deploy/ots/image/tools.lock` | PR / `fetch-pinned.sh`、R11 第 6 步 | 一行 `<名稱> <版本> <https 網址> <64 hex> <最大位元組>`；名稱 `[a-z0-9-]+`、版本 `[0-9.]+`；≤ 64 KiB | 缺一行、雜湊錯 → CI FAIL；R11 讀不到 `dockerd` → 拒簽 | repo 寫權 | T-O1、T-S4 |
| `deploy/ots/image/upstream.lock` | PR / CI | 一行 `<ref> <sha256:64 hex>` | 不符 → CI FAIL | repo 寫權 | T-O1 |
| `fetch-pinned.sh --lock <lock> <名稱>` | build job / 自己 | 只准 https；寫進新建的暫存目錄；超過最大位元組就停；雜湊對了才 `chmod`、才能執行；不符 → 非零，什麼都不留 | 同左 | repo 寫權 | T-O1 |
| build 的 `artifact-id` 輸出 | build job / attest job | 整數，`upload-artifact` 的輸出 | 缺 → attest 失敗（lint 要求帶） | build job | T-O3 |
| `scripts/ci/ots-check/ots-images-consistent.sh` 的 rc | 自己 / 韌體編譯（Makefile）、PR 檢查；R11 有同規則的 Python 版 | 0 = 一致；非 0 = 不一致，印出差；**不比** `deploy/ots/image/set` | 非 0 → 編譯失敗 | repo 寫權（不在下限：腳本被弄壞只會讓編譯失敗或放行；放行時 R11 第 11 步再擋） | T-L2、T-S4 |
| `PKG_FILE_DEPENDS` | `batman-payload-host/Makefile` / OpenWrt `package.mk` | `$(CURDIR)/../../deploy/ots` | 缺 → 增量建置不重跑檢查（T-L2 負對照） | repo 寫權 | T-L2 |
| build job 的 sparse 清單 | workflow / `actions/checkout` | 正好等於下限；非 cone 模式 | 不等 → lint 失敗；checkout 後 `git ls-files` 超出下限或有連結 → FAIL | repo 寫權（下限內，改它在 R1 第一段） | T-O4、T-O7 |
| 下限內檔案的 git mode | PR / R11 第 4a 步 | 100644、100755 | 120000、160000 → 拒簽 | repo 寫權 | T-O7 |
| `images.sha256` | CI → PR② → 韌體 / `card405.sh`；R11；`record()`；PR 檢查 | sha256sum 兩欄、檔名契約、照檔名排序；LF | 缺 → 不能預載；格式錯 → 拒絕；證明不符 → 拒簽 | repo 寫權；最後是 R11 證明＋S | T-C1、T-S4、T-Q1 |
| `images.size` | 同上 / `card405.sh`、R11 | 十進位整數 | 缺或錯 → 拒絕；證明不符 → 拒簽 | 同上 | T-C1、T-C5、T-S4 |
| `images.tags` | 同上 / 一致性檢查、R11 第 7、8 步、PR 檢查 | 排序、不重複，一行一個 `<repo>:<tag>`，`[a-z0-9./_-]+:[A-Za-z0-9._-]+` | ≠ IMAGE 集合 → 編譯失敗、拒簽、PR 紅 | 同上 | T-L2、T-S4、T-Q1 |
| `images.source` | 同上 / R11、PR 檢查、發布腳本、一致性檢查 | 一行 `key=value`：`set`（`SET`）、`run`、`attempt`（數字）、`commit`（40 hex）、`runner`（`[A-Za-z0-9._/-]+`）、`engine`（`[0-9]+\.[0-9]+\.[0-9]+`）、`engine_sha256`（64 hex）；進 shell 前驗格式 | 缺而有 `images.sha256` → 編譯失敗、PR 紅、拒簽；證明不符 → 拒簽 | 同上 | T-S4、T-Q1、T-L2 |
| 四個清單檔與三份 SBOM 的證明 | attest job / R11（第 2、7 步）、發布腳本 | GitHub artifact attestation，每檔一份 | 沒有、述詞不符 → 拒簽 | GitHub OIDC（B17） | T-S4、T-O3 |
| `OTS_INPUTS_FLOOR` | 擁有者 / R11、R1 | `release_sign.py` 的常數 | — | 改它的 commit 出現在 R1 | T-S4 |
| `ots.manifest` 的 `IMAGE` 集合 | PR / `card405.sh`、payload-run、`chk_golden`、一致性檢查、R11 | 既有格式；OTS tag 在 PR② 換成 `batman/ots:<版本>-arm64-s<k>` | ≠ `images.tags` → 編譯失敗；沒有清單而有 `-s<k>` → 編譯失敗；和上一版不同 → 拒簽（除非旗標） | 同上 | T-L2、T-C1、T-S3、T-S5 |
| tar `RepoTags` | CI / `card405.sh`、節點 dockerd | docker-archive（27.3.1 傳統映像庫） | 不符 → 拒絕 | CI | T-O2、T-R1 |
| rootfs `dockerd.control` `Version:` | 韌體建置（opkg） / R11 | `27.3.1-r3` | 讀不到或 ≠ `tools.lock` → 拒簽 | 韌體建置 | T-S4 |
| OTS 版本字串 | CI / gateway `check_ots_version` | = `GATEWAY_OTS_VERSION` | 不等 → reader-test 擋 | CI | T-O5 |
| p6 `images/manifest.sha256` | `card405.sh` / firstload | = 已簽清單 | firstload 既有 | — | T-C2 |
| p6 `ots.manifest` | `card405.sh` → 95 / payload-run | = golden；0644 root | 95 每次開機照 golden 刷新 | — | T-C2 |
| `P6_IMAGES` | 擁有者 / `card405.sh` | 資料夾 | 缺、多、壞壓縮 → 拒絕 | 燒卡電腦上的一般使用者 | T-C1、T-C3 |
| `EEPROM`（`--card-only`） | 操作員 / `card405.sh` | `<timestamp> <sha256>` | 缺 → 拒絕 | 操作員 | T-F1 |
| Batman-P `ots/<set>/sbom-*.cdx.json` | 擁有者 commit / `cve-collect.py` | CycloneDX 1.6；`.name` = tar 檔名、`.version` = set；屬性 `batman:tar-sha256` | 缺、不符 → 報告紅 | Batman-P 寫權 | T-B1 |
| Batman-P `ots/<set>/images.sha256`、`images.tags` | 擁有者 commit / R11 第 7 步、`cve-collect.py` | 同韌體那份的位元組 | 缺或不同 → 拒簽；報告紅 | 同上 | T-S4、T-B1 |
| `releases/<v>/ots.manifest`、`ots-images.*`、`record.json` 的 `ots_set`、`ots_source_commit`、`allow_ots_image_change` | `record()` / 之後的 R11、`cve-collect.py` | 位元組 = 已驗 rootfs 的；雜湊在 `record.json` `sha256` 與擁有者的 log | 和 log 的雜湊不符 → 拒簽；上一版缺 `ots.manifest` 而 log 裡**沒有**它的雜湊 → 從 `c.prev["feed"]` 讀（log 有雜湊而檔缺 → 拒簽）；沒有 `ots_set` → `none` | 簽章電腦（發布 token 也寫得到 records，所以一律對 log 的雜湊） | T-S3、T-B1 |
| `--allow-ots-image-change` | 擁有者 / R11 | 旗標，記進紀錄 | 沒給而集合不同 → 拒簽 | 擁有者 | T-S3、T-S5 |

## 7. 指令 × 欄位

| 指令 | `deploy/ots/image/` | `ots.manifest` tag | `images.*` | artifact | 證明 | Batman-P | 韌體 `payload-images/` | 卡 p6 |
|---|---|---|---|---|---|---|---|---|
| PR①（換 `set`） | 寫 | — | — | — | — | — | — | — |
| `ots-images.yml` PR | 讀 | — | — | 寫（不成 set） | — | — | — | — |
| build job（main dispatch） | 讀 | — | — | 寫 | — | — | — | — |
| reader-test job | — | — | — | 讀 | — | — | — | — |
| attest job | — | — | — | 讀（artifact ID） | 寫 | — | — | — |
| PR 檢查 | 讀 | 讀 | 讀 | 讀 | — | — | — | — |
| 發布腳本 | — | — | — | 讀 | 讀 | 寫 release（只補） | — | — |
| 擁有者 commit | — | — | — | — | — | 寫 `ots/<set>/` | — | — |
| PR② | — | 寫 | 寫 | — | — | — | — | — |
| 韌體建置（一致性檢查） | — | 讀 | 讀 | — | — | — | 寫 | — |
| `release_sign.py` | 讀（commit、pin） | 讀（rootfs、上一版） | — | — | 讀 | 讀 `ots/`、`releases/`；寫 `releases/<v>/` | 讀（rootfs） | — |
| `card405.sh` `P6_IMAGES` | — | 讀（rootfs） | — | — | — | 讀（下載的 release） | 讀（已簽的） | 寫 |

- 秘密：發布用 token（§4.2）。
- 網路：CI、發布腳本、簽章（`gh attestation verify`，和 R2–R6 相同）；韌體編譯的一致性檢查與做卡不連網。

## 8. 功能 × 功能

| 功能 A | 功能 B | 交互 | 規則 |
|---|---|---|---|
| p6 預載 | p6 第一次開機長大 | 長大失敗（fail-open）就停在 P6_MB，到下一次 OTA（`95-batman-storage:342-346`） | 預設照峰值算，放入後再量 |
| p6 預載 | 閘門 | 未認領不載；認領時 helper 跑 firstload（`applynode.go:451-458`） | 不變 |
| p6 預載 | golden 刷新 | 卡上只有 `ots.manifest`，refresh 補齊；`payload-images/` 不被 refresh | §4.4a |
| p6 預載 | autocommit canary | p6 剩不到 16 MiB → 失敗 | 2048 MiB 保留＋放入後量 |
| p6 預載 | Pi 4 記憶體 < 7000 MB | `payload-run` 拒絕起 OTS → guardian DRIFT → **每次 OTA 退版**（今天） | 決定 4：不解，記在 log；做卡輸出寫「需要 8 GB」 |
| tar 被隔離 | autocommit | 同上：每次 OTA 退版（今天） | 同上 |
| 換一組映像（新 tag）的韌體 | 現場 OTS 健康的節點 | 試用時新 tag 不在本機 → DRIFT → **退版** | R11 第 10 步預設拒簽；旗標要擁有者給 |
| 改 `deploy/ots/image/`、`ots-images.yml`、`scripts/ci/ots-build/` | 現場節點 | 要新 `set` → 新 tag → 上一列 → **在映像送達機制做好之前，等於要重做卡** | §17 第 2 點 |
| 改 `ots.manifest` 的執行設定、gateway、hardening、README | R11、編譯 | 不是輸入：不必重建；IMAGE 集合不變就通過 | §4.1 |
| tag 改了、`images.*` 沒跟上（或相反） | 韌體編譯 | **編譯失敗**（決定 4） | §4.4a |
| `--card-only` | `REPAIR_P1=1` | 修卡不碰 p6 | 加 `P6_IMAGES` → 拒絕 |
| 改 `deploy/ots/image/` 的 PR（換組期間） | 編譯、簽章、PR 檢查 | 提醒；main 帶的仍是上一組 → 編譯照常；R11 第 4 步因上一組已簽而通過，R1 標「待下一組」；OS 修正照常出 | §4.2a、§4.5、§4.6 |
| 改 `scripts/ci/ots-check/`（PR 檢查、一致性、lint 拷貝、讀者測試） | 下限、現場 | 不在下限 → 不必換組、不必重做卡 | §4.1 |
| 節點 dockerd 升版（feed 換） | R11 | rootfs 版本 ≠ `tools.lock` → 拒簽，直到 `tools.lock` 跟上、換 `set`、重建 | §4.5 第 6 步 |
| PR③ 之前的 `release_sign.py` | PR② 之後的韌體 | 沒有 OTS 綁定檢查 | 合併順序：PR③ 先、PR② 後（§4.6） |
| reader-test job | 被證明的檔 | 讀者測試執行下限外的程式，但 attest 用 build 的 artifact ID，換不了 | §4.1 |

## 9. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 安裝 / 第一次開機 | p6 空 | p6 有 tar 與 `ots.manifest`；95 補齊；認領、`valid` 後載入、guardian 起 | T-R1 |
| 第一次開機 p6 長大 `exit 1`（`95-batman-storage:276-278`） | — | 那次開機 p6 沒掛載、閘門擋住、不載入；下次開機重試 | 既有 |
| p6 沒長大（fail-open：`:281`、`:349-351`） | — | p6 = P6_MB，到下一次 OTA 重試；放入後量過可用空間 → 載入成功 | T-O6、T-C6、T-R1 |
| 一般開機 | — | tar 在 `loaded/`，firstload 不動作 | T-R1 |
| 關機、重開、載入中被打斷 | — | firstload 重試；dockerd 下次啟動清舊 `<data-root>/tmp`（moby `prepareTempDir`） | T-R1 斷電變體 |
| 升級（OTA），映像組不變 | 不碰 p6 | 不變 | 既有 |
| 升級（OTA），OTS 不健康 | 每次退版 | **不變**（決定 4），原因在 `autocommit.log` | 既有 |
| 升級（OTA），換了一組映像 | — | 試用時 DRIFT → 退版；R11 預設拒簽 | T-S3、T-S5、T-A1 |
| PR① 之後、PR② 之前發的韌體 | — | tag 不變、沒有 `images.*` → 照今天 | T-L2 |
| 降版到沒有預載的韌體 | — | p6 映像照用；`payload-images/` 隨 rootfs 消失；舊 `card405.sh` 忽略 `P6_IMAGES`（輸出行可分辨） | §0a |
| 當機 / 當機迴圈 | — | firstload 失敗計數與隔離；autocommit 既有 | 既有 |
| 斷電（燒卡電腦） | — | `$OUT.part`；`$TMP` 由 trap 清；SIGKILL 留下 loop（§12） | T-C4 |
| 斷電（韌體建置中） | — | 既有：重建 | — |
| 依賴重啟／不服務：GitHub、Sigstore | — | 發布、簽章時 API 無回應或 5xx → 停、拒簽（fail-closed）；編譯與做卡不受影響 | T-P1、T-S4 |
| 依賴升級：改 `deploy/ots/image/` | — | PR 提醒；main 帶上一組 → R11 第 4 步放行（上一版那一組，S'），R1 標「待下一組」；下一組 PR② 合併後換組 | T-Q1、T-S6 |
| 依賴升級：節點 dockerd | — | R11 第 6 步拒簽直到 `tools.lock` 跟上 | T-S4 |
| 卡的大小 | — | 預載卡最小 32 GB；映像 > 28672 MiB 拒絕 | T-C5 |
| 各平台 | Pi 4 | Pi 4；Pi 3 不做（`bcm2710`＋`P6_IMAGES` 拒絕；擁有者 12-12 不再量產支援）；節點各平台都不改 | T-F1 |

## 10. 機制狀態機與閉環檢查

本版**節點沒有新狀態**（決定 4）：節點的 OTA 機制照 `405-slot-states.svg` 基準，不改。

本版的機制是「一組映像」從命名到上卡的生命週期。它的狀態存在 repo、GitHub、Batman-P 與擁有者的 log 裡，用 `405-card-ots-flow.mmd` 的 S 圖畫出（新增的用藍色）。

**儲存值**

| 值 | 在哪 | 存活 | 寫者 |
|---|---|---|---|
| `deploy/ots/image/set` | repo | 隨 commit | PR |
| `ots.manifest` 的 tag | repo → 韌體 rootfs | 隨韌體 | PR② |
| `images.sha256`、`.size`、`.source`、`.tags` | repo → 韌體 rootfs | 隨韌體 | PR② |
| artifact、證明 | GitHub（＋Sigstore） | artifact 有保存期 ⚠️；證明永久 | build、attest job |
| Batman-P release、`ots/<set>/` | Batman-P | 擁有者刪除前 | 發布腳本、擁有者 |
| 簽章 log、`releases/<v>/` | 擁有者本機、Batman-P | 永久 | `release_sign.py` |

**狀態**（一個定義：「這個 set 走到哪一步」，由上面的儲存值判斷）

| 狀態 | 儲存值 |
|---|---|
| N 已命名 | main 上的 `set` = 這個名稱；沒有這個 set 的證明 |
| A 已建、已證明 | 有 artifact 與四份證明；Batman-P 沒有 release |
| P 已發布 | Batman-P 有 release `<set>` 與 `ots/<set>/` |
| B 已綁進 main | main 的 `images.*` 與 tag 是這個 set |
| S 已簽 | 擁有者的 log 有一筆 `ots_set` = 這個 set |
| X 作廢 | main 的 `set` 已是更新的名稱，而這個 set 沒有被簽過 |
| S' 已簽、下一組在準備（v7） | 擁有者的 log **最後一筆**是這一組（整組雜湊、`ots_source_commit` 相同）；main 的 `images.*` 仍是它；main 的 `set` 已是下一組 |
| S-nb 已簽、下限變了而 `set` 沒換（v8） | 同 S'，但 pin 的 `set` = 這一組 | 
| B-x 已綁、沒簽、`set` 又換了（v8） | main 的 `images.*` 是一個沒簽過的組；pin 的 `set` 是下一組 |

**轉移**

| 從 | 條件 / 動作 | 到 |
|---|---|---|
| — | `[PR 改 set]` | N |
| N | `[main dispatch，build + reader-test + attest 都過]` | A |
| N | `[任何一個 job 失敗]` / 沒有證明 | N（再 dispatch，attempt+1） |
| A | `[發布腳本驗過、上傳]`、擁有者 commit `ots/<set>/` | P |
| A、P | `[上傳中斷]` / 重跑補齊 | 同一個狀態 |
| P | `[PR② 合併：images.* 與 tag 一致（編譯檢查）]` | B |
| B | `[R11 全過（第 10 步：給了旗標或集合沒變）]` / `record()` | S |
| B | `[R11 拒簽]` | B（修好再簽；或改 `set` → 新的 N，這一個 → X） |
| N、A、P | `[PR 再改 set]` | X |
| S | `[PR 改 deploy/ots/image/ 並換 set]` | S'（這一組繼續被帶著、被簽；下一組從 N 開始） |
| S' | `[R11]` / 第 4 步因已簽而通過、R1 標「待下一組」 | S' |
| S' | `[下一組的 PR② 合併]` | 這一組退出 main；下一組 → B |
| S | `[PR 改下限、沒換 set]` | S-nb：第 4 步放行（上一版那一組），R1 第三段標 `set not bumped`；之後同名再 dispatch → 發布腳本拒絕同名不同位元組、第 9 步拒簽 |
| B | `[PR 又換 set，這一組還沒簽]` | B-x：每一版都拒簽；出口：revert 那個 PR②（回 S'），或下一組的 PR② |
| 任一 | `[main 的 images.* 換回 log 裡更早的組]` | 降版：第 4、10 步拒簽，除非 `--allow-ots-set-downgrade` |

**循環**

| 循環 | 什麼讓它停 | 上限 |
|---|---|---|
| N → dispatch 失敗 → N | 人（每次 dispatch 都要擁有者發起） | 人 |
| B → 拒簽 → 修 → B | 人 | 人 |
| 「同一個名稱再建一次」 | 發布腳本拒絕同名不同位元組；R11 第 9 步掃 log | 一個名稱最多一組位元組被簽 |

沒有自動循環。**死路**：X（作廢的 set）——它的 release 與 `ots/<set>/` 留在 Batman-P，不被任何紀錄引用，`cve-collect` 列為「未簽的 set」；出口是擁有者手動刪（可選）。

**本輪狀態模型找到的**
1. v5 讓 tag 在 N 之前就進 main，所以 main 有一段「要的 tag 沒有映像」的狀態；v6 把 tag 移到 B 的同一個轉移，並由編譯檢查保證不會單獨出現。
2. S 的判斷要讀擁有者的 log，不能讀 records（records 可被 token 改）。
3. 節點的耦合（OTS 壞 → 退版）是節點的既有狀態，本版不碰（決定 4）。
4. （v7）v6 少了 S'：換組期間 main 編不出、簽不出（審查 A-M3、B-MAJOR-1）。v7 的編譯檢查不比 `set`、R11 第 4 步對已簽的同一組放行，S' 有自動以外的出口（下一組的 PR②），也沒有卡死。

## 11. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段時間做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| N、A、P（main 還是舊 tag、沒有 `images.*`） | 韌體建置、簽章 | 照今天；一致性檢查第 3 條通過 | PR 檢查提醒「images stale」 | PR② | T-L2 |
| B（main 已換 tag、有 `images.*`） | 韌體建置 | 一致性檢查第 2 條 | 編譯成功或失敗＋兩邊的差 | — | T-L2 |
| B | `release_sign.py` | 第 10 步拒簽，直到擁有者給旗標 | 拒簽訊息寫明「現場會退版、換組 = 重做卡」 | 擁有者決定 | T-S5 |
| S'（換組期間，可能很久） | 韌體建置 | 照常（帶上一組） | PR 檢查提醒「images stale」 | 下一組的 PR② | T-L2 |
| S' | `release_sign.py` | 第 4 步對已簽的這一組放行；R1 第二段標「待下一組」、第三段印 pin 的 `set` | R1 看得到 | 同上 | T-S6 |
| X（作廢的 set） | `cve-collect` | 不掃，列「未簽的 set」 | `summary.md` 一行 | 擁有者刪（可選） | T-B1 |
| 卡上有 tar、未認領 | firstload、dockerd | 閘門擋住（`gate.sh:92-105`） | 認領畫面 | 認領 | T-R1 |
| 有 tar、`valid`、載入中 | autocommit | 閂 → 容忍（`batman-autocommit:611`） | — | 載入完 | 既有 |
| 有 tar、載入中 | guardian | 被 firstload 停著 | OTS 還沒起 | 載入完或隔離 | 既有 |
| 載入中、p6 小 | dockerd | 暫存＋層佔到峰值 | `df` | 載入完 | T-O6、T-C6、T-R1 |
| 映像都在 p6（永久） | 95、canary、log | p6 少了 tar＋映像；保留 2 GiB | `df` | 不結束 | T-C5 |
| 某個 tar 被隔離、或 Pi 4 < 7000 MB（永久） | guardian、payload-run | DRIFT；不起 OTS | halow-status payload 行、`failed/`、guardian 錯誤 | 重做卡、放回 tar、換 8 GB 板 | 既有 |
| 同上 | **autocommit（每次 OTA）** | 試用時 OTS 不 OK → 不提交 → 退版（今天，決定 4 不改） | `autocommit.log` `TRIAL-REVERTED … reason=payload opentakserver: …`；ota-trace `AC REVERT`；App 顯示更新失敗 | 同上；試用中操作員以 root `batman-slot commit`；移走 tenant；或擁有者之後的版本 | 既有 |
| 預載卡、還沒認領的節點，正式 rom 收到 OTA | helper 的 ota-gate | verdict 不是 `valid` → 拒絕（`node/maint.go:276-278`，`batman-slot` rc 19，`:547-552`）：**不寫槽、不試用** | App：OTA 被拒（this boot's verdict is not valid） | 先認領再 OTA | 既有 |
| bench rom＋`NO_MAINT` 的 root sysupgrade、或試用中 verdict 掉出 `valid`（預載卡） | autocommit | 閘門停著 dockerd（`gate.sh:92-95`）；p6 有 `ots.manifest` → `have_docker_tenant` 成立（`batman-autocommit:158`）→ 健康檢查 `docker engine not live`（`:594-597`）→ 不提交 → **退版**（今天舊格式卡帶 tenant 時就這樣；預載讓新格式卡也一樣；屬決定 4 的耦合） | `autocommit.log` `TRIAL-REVERTED … reason=docker engine not live` | 先認領；試用中操作員 `batman-slot commit`；移走 tenant | §16 |
| S' 期間，節點 dockerd 升版（feed 換） | `release_sign.py` | 第 6 步 rootfs 版本 ≠ 上一組的 `tools.lock` → 拒簽；OS 修正卡住 | 拒簽訊息 | 換組（新 `tools.lock`、新 `set`、PR②）＝現場重做卡；或 pin 退回 feed 升版之前 | T-S4 |
| B-x（綁了沒簽的組、`set` 又換） | `release_sign.py` | 每一版第 4 步拒簽 | 拒簽訊息寫明出口 | revert PR②；或下一組的 PR② | T-S6 |
| OTA 換了映像組的試用槽 | autocommit、guardian | 試用 DRIFT → 不提交 → 退版 | OTA 失敗、`autocommit.log` | 退回舊槽 | T-A1 |

## 12. 中斷表

中斷包括 INT、TERM、HUP、PIPE、SIGKILL、斷電、磁碟滿。

| 在哪一步之後 | 中斷留下什麼 | 下一次 |
|---|---|---|
| card405：讀清單 | `$TMP` 小檔；`trap cleanup EXIT`＋`trap 'exit 143' TERM`、`'exit 130' INT`、`'exit 129' HUP`；PIPE 也走 cleanup | 從頭 |
| card405：以使用者讀、解壓 | 部分 tar；`sudo -u` 子程序（cleanup 依 pid 收，TERM 再 INT，不用 KILL） | 從頭 |
| card405：比對、算大小 | 同上 | 從頭 |
| card405：p6 以 loop 掛著寫入（`card405.sh:42-44`、`:157-171`） | TERM/INT/HUP：EXIT trap 卸載、`losetup -d`。**SIGKILL**：loop 與掛載留著，指著已刪的 `$OUT.part`；下一次執行開頭列出並提示，不自動拆別人的 loop | 從頭 |
| card405：寫 `$OUT.part` | 半個 `.part`（cleanup 刪；斷電留下，名字看得出） | 從頭；`$OUT` 從不出現半個 |
| CI：build 中斷，或 sparse checkout 斷言失敗 | 沒有 artifact；沒有證明 | 修好再 dispatch |
| CI：build 成功、reader-test 失敗或中斷 | artifact 在、沒有證明 | 修好再 dispatch（同一個 set 名稱，attempt+1；沒有證明就沒被發布過） |
| 發布：上傳中斷 | release 有部分檔，可能有未完成的 asset | 重跑：刪未完成的、補齊；做卡比對時拒絕部分組 |
| 發布：`ots/<set>/` 還沒 commit | release 有、`ots/` 沒有 | R11 第 7 步拒簽；commit 後恢復 |
| 韌體編譯：一致性檢查失敗 | 沒有韌體 | 修 PR 再編 |
| 簽章：`record()` 中斷 | 既有：紀錄與 log 不相等 → R1 拒絕下一次（`release_sign.py:785-787`）；`releases/<v>/` 可能缺新檔 | 擁有者手動對齊；B 組的簽章中斷保護 |
| 節點：`docker load` 中斷電 | tar 仍在 `images/`；`<data-root>/tmp/docker-import-*` | firstload 重試 |

## 13. 跨元件對話（階梯圖）

基準是 `405-ladders.mmd`。本設計的改動：L5 改寫本設計的段；L7 加 `P6_IMAGES`；**新 L8**（卡 → 節點第一次開機）。v5 的 L9（上膛 → 試用）**拿掉**（節點不改）。新段畫在 `405-card-ots-flow.mmd`，凍結時併進 `405-ladders.mmd`。

### L5：CI → 發布 → PR → 編譯 → 簽章

- **每條線的限制**：runner `ubuntu-24.04-arm`（`ci.yml:429`）；artifact 保存期 ⚠️；release 單檔上限 ⚠️；PR 檢查建議性（`ci.yml:5`）；R11 每個檔 ≤ 64 KiB，git 讀的檔有上限。
- **畫了的情況**：
  - build／reader-test／attest 三個 job；reader-test 失敗 → 沒有證明；attest 以 artifact ID 下載；
  - 下載無回應／5xx；release 已存在：相同、不同、有未完成的 asset；上傳中斷；artifact 過期；
  - PR 檢查無回應，或被 PR 改掉；
  - **升級 OTS 變體**：改 `deploy/ots/image/` 並換 `set` → 提醒 → dispatch → 發布 → PR②（tag＋`images.*`）→ 韌體編譯一致性檢查 → R11；
  - tag 與 `images.*` 不一致 → **編譯失敗**；
  - 「改、建、改回」：下限內 → R11 第 2、4、5 步；下限外（firstload、tests）→ 只在 reader-test，碰不到被證明的檔；
  - 同一個 set 兩組位元組 → 發布拒絕、R11 第 9 步（擁有者的 log）拒簽；
  - token 改 records → 和 log 的雜湊不符 → 拒簽；
  - **B17 對面惡意**：格式正確的惡意 tar；
  - SBOM → 擁有者 commit → `cve-collect`。
  - 每個跨邊界箭頭都標 B17 或 B14。
- **結束時各方相信什麼**：擁有者相信
  1. 這版韌體的映像組、大小、tag、dockerd 版本，是 main 上某個 commit 的 `ots-images.yml` build job 寫的，而這個 job 只執行下限內的程式；
  2. 那個 commit 到 pin 之間，下限沒變；
  3. 這個 set 名稱只對到這一組位元組；
  4. 韌體要的 tag 正是它帶的映像組；
  5. 建出這組的輸入 commit 都列給我看過（第一組時列全部歷史）。

  R11 通過、編譯通過、R1 讀過時五件都成立。位元組本身是否無害不在檢查範圍（R-a）。

### L7：燒卡

- **每條線的限制**：每個 tar 上限 2×I、有逾時；`$TMP` 開頭 I＋2 GiB；p6 放入後量 `df`。
- **畫了的情況**：讀取卡住（FIFO）；別組、tag 改過、截斷、超大、檔名不合；空間不足；**B9 對面惡意**：硬連結到 root 的檔。
- **結束時各方相信什麼**：rel 卡上正是這版韌體簽過的那組；否則沒有卡。

### L8：卡 → 節點第一次開機

- **每條線的限制**：`LOAD_TIMEOUT=600`（`batman-ots-firstload:43`）、`FAILCAP=3`；`MEMTOTAL_MIN_MB 7000`（`payload-run:397-409`）；load 的暫存在 data-root；autocommit 看的 drift 要一分鐘內（`batman-autocommit:613-616`）。
- **畫了的情況**：成功；ENOSPC、錯誤、逾時 → 隔離；dockerd 活著但不服務（`batman-ots-firstload:108-123`）；載入中 dockerd 重啟；逾時只殺 CLI（`:97-99`）；RAM 不夠 → DRIFT；載入中斷電；**B8 對面惡意**：第一次開機前換 tar → 不擋（S-c）。
- **結束時各方相信什麼**：擁有者相信 OTS 會起來，只有成功那條成立；其他情況擁有者都看得到；**OTS 壞掉的節點，之後的 OTA 會退版**（今天，決定 4），原因在 `autocommit.log`。

### 階梯圖上的邊界編號

- **B17**：外部套件庫、registry、GitHub Actions、runner 映像、Sigstore → 我們的 CI 與簽章電腦。
- **B9**：燒卡工具。
- **B8**：讀卡的人。
- **B14 上游段**：main → 韌體 → R1／R11 → S。

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| 新格式卡 p6 是空的；mkfs 不帶 `-m` | `scripts/lib/card405.sh:170`；`:147-148` |
| 節點自己 mkfs p6 用 `-m 0` | `95-batman-storage:332`（審查 A） |
| card405 以 root 驗 S、驗前只逐檔讀 | `card405.sh:66-69`、`:80-97`；`scripts/lib/wbox-stamp.sh:16` |
| refresh 只走 `payload-golden/*/` | `95-batman-storage:505-530` |
| p6 長大的失敗路；每個槽第一次開機重試 | `95-batman-storage:276-278`、`:281`、`:349-351`、`:342-346` |
| docker data-root 在 p6 | `99-batman-payload-docker:2-9` |
| `docker load` 先把整個 tar 解到 `<data-root>/tmp`、結束才刪；啟動時清掉舊 tmp | moby v27.3.1 `image/tarexport/load.go` `Load`；`daemon/daemon.go` `prepareTempDir`（審查 A、B 讀原文） |
| 節點 dockerd 27.3.1、init 沒設 `DOCKER_TMPDIR` | firmware `feeds.conf.default:4` 釘 packages `953b6d47…`；`utils/dockerd/Makefile:4` `PKG_VERSION:=27.3.1`；`dockerd.init` grep `TMPDIR` 沒有結果 |
| rootfs 帶 dockerd 版本 | WSL 建置樹 `usr/lib/opkg/info/dockerd.control` `Version: 27.3.1-r3`；⚠️ 簽章用的 `root.squashfs` 實作時以 `unsquashfs -l` 確認 |
| 今天的 OTS 建置 context 是整個 `deploy/ots/`、沒有 `.dockerignore`；tag 在 `build-arm64.sh`、`ots.manifest`、`profile.yaml`；`build-arm64.sh` 用 `docker-container` 驅動 | `deploy/ots/build-arm64.sh:15`、`:19-21`、`:24-28`；`ls -la deploy/ots/`；`ots.manifest:1`、`:20`、`:31`、`:38`；`profile.yaml:89`、`:116`、`:123` |
| `scripts/ci/` 目前不存在 | `ls scripts/ci`（2026-12-19） |
| `PKG_FILE_DEPENDS` 進入 prepared 雜湊並被追蹤，增量建置會重新 prepare | firmware `include/package.mk:114`、`:156`（2026-12-19 讀）；`include/host-build.mk:24` 同理 |
| sparse checkout 的現成做法 | Batman-P `.github/workflows/cve-report.yml:23-30`（`sparse-checkout`、`sparse-checkout-cone-mode: false`） |
| `git log --literal-pathspecs` 會 fatal，要寫 `git --literal-pathspecs log` | 審查 B 第六輪實跑 |
| `upload-artifact` 的 `overwrite` 會不會讓以 ID 下載失敗或拿到新的一份 | ⚠️ 實作前確認；設計以「以 ID 下載失敗 → 沒有證明」為 fail-closed |
| Makefile 的 install 可以跑檢查、失敗就停編譯 | `feed/batman-payload-host/Makefile:151-` 的 `batman-payload-ots/install` 是 shell recipe；`../../deploy/ots/` 相對路徑已在用（`:161-164`） |
| `check-payload-manifest.sh` 是 CI 的硬檢查，但 PR 檢查不是必過 | `scripts/check-payload-manifest.sh:2-10`；`ci.yml:5` |
| 讀者測試會執行下限外的檔 | `tests/prov-p2/firstload-gate-255.sh:9`、`:18-19`、`:23`（審查 B） |
| OTS 不健康 → 試用不提交 → 退版，原因寫進 log | `batman-autocommit:607-617`、`:672`（`autocommit.why`）、`:245-250`（`aclog TRIAL-REVERTED … reason=`、`otalog_k AC REVERT`） |
| 認領時 helper 跑 firstload | `applynode.go:451-458` |
| payload 只在 `valid` | `gate.sh:20`、`:42`、`:92` |
| guardian 缺容器、mem gate 拒絕 → DRIFT | `payload-guardian-run.sh:150-165`、`:195` |
| canary 在 p6 剩 16 MiB 時失敗 | `batman-autocommit:132` |
| `payload-run` 不 pull、記憶體門檻 | `payload-run:49-50`、`:397-409` |
| gateway 檢查 OTS 版本 | `app.py:317-327` |
| `chk_golden` 只看 `payload-golden` | `scripts/daily-validation.sh:615-640` |
| 簽章已用 `gh attestation verify` 驗述詞；述詞寫死 firmware 的值；有 `file_at`、`rootfs_cat`、`is_ancestor`、`c.prev`、`c.log`；`--first-start` 在有 log 時被拒 | `release_sign.py:362-400`、`:264-278`、`:107`、`:253`、`:304-336` |
| `file_at` 沒有大小上限 | `release_sign.py:264-271`（審查 B） |
| R1 只比最後一筆紀錄 | `release_sign.py:323-324`、`:332-335` |
| log 與 `record.json` 寫同一行，含 `sha256`、`ots_set` | `release_sign.py:779-791` |
| lint 會跟著 `uses: ./` 走進本地 action | `release_sign.py:648-649` |
| `cve-collect` 的讀法；`VER` 要求數字開頭；沒有退役機制；SBOM 路徑先對紀錄雜湊 | Batman-P 分支 `test/108-cve-collect`：`cve-collect.py:31`、`:33`、`:124-125`、`:188-200`、`:236-238`（審查 B） |
| `release-sign.sh` 跑的是它所在 clone 的 `release_sign.py`，不是 pin 那一版 | `scripts/release-sign.sh:6-7`（審查 B） |
| CI 的 dockerd 27.3.1 靜態版和節點 OpenWrt 編的載入結果相同 | ⚠️ 同版本、不同建置；T-R1 是證據 |
| `docker` 驅動的 buildx 能用 27.3.1 內建的 BuildKit 建 arm64 | ⚠️ runner 是 arm64 原生；實作時 T-O2 證實 |
| `actions/download-artifact` 支援 `artifact-ids`；`upload-artifact` 輸出 `artifact-id` | ⚠️ 實作前確認 action 版本 |
| syft 輸出 CycloneDX 1.6 | ⚠️ `ots_sbom.py` 遇到不是 1.6 就失敗 |
| 規則的數字（T≈I≈4.5 GiB、M≈3.2 GiB） | WSL `docker image ls`（2026-12-18） |
| 32 GB 卡實際容量 ≥ 28672 MiB | ⚠️ 用手上的卡量 |
| `LOAD_TIMEOUT=600` 夠 | ⚠️ T-C6、T-R1 記秒數 |
| GitHub release 單檔上限、artifact 保存期、上傳中斷後 asset 的狀態 | ⚠️ 實作前確認 |

## 15. 安全

**資產**：節點上的 OTS 容器（隊員位置與訊息）；燒卡電腦的 root；擁有者的 GitHub 帳號、發布權杖、簽章紀錄與 log。

**行為者與結果**
- **上游被入侵**（PyPI、Debian、Docker Hub、OTS repo）：釘選讓 CI 只建審過的輸入；不符就建置失敗。BuildKit 用 dockerd 內建的，Dockerfile 的拉取都釘 digest。
- **CI 平台、runner 映像被入侵**（R-a，B17）：可產出內容有問題、但雜湊、`source`、證明都一致的 tar。**殘餘**，和韌體本身相同；R-a 在威脅模型 §10 第 20 項接受到 v3.0，前提是 #73。**OTS 映像不在 #73 的範圍**：期限寫成「和 rootfs 同一個 v3.0 檢討點，屆時另外決定」。
- **X9**（擁有者電腦上的代理）與 **X22**（GitHub 帳號或權杖被盜）：能改 workflow、合併 PR、dispatch、發布。**S 擋不住**。現在擋的是：
  1. R11 第 2 步：證明由 GitHub 的 OIDC 簽出，說出**實際**建置的 commit 與 workflow，也涵蓋 `set`、`engine=`、大小、tag。
  2. **下限由構造成立**（決定 5、6）：build job 的工作樹只有下限；checkout 後核對磁碟、index（`H` 項）與位元組（`hash-object --no-filters`），**然後刪掉 `.git`**，之後下限內的程式才執行；job 與 step 的鍵是白名單；action 在擁有者持有的 `OTS_ACTIONS` 裡；R11 第 4a 步擋連結、gitlink、`.gitattributes` 屬性。**網路**不在構造內，列殘餘（§16）。reader-test 執行下限外的程式，但 attest 用 build 的 artifact ID 下載，換不了被證明的檔。**每一個輸出都有證明**：tar、四個清單檔、三份 SBOM。
  3. R11 第 3–5 步：commit 在 main 上；下限到 pin 都沒變；lint 那一版。
  4. R1 列出起點到 source 之間所有動到下限的 commit（第一組時列全部歷史），「改、建、改回」的 commit **一定**出現。
  5. R11 第 6 步：dockerd 版本從 `tools.lock` 讀；第 9 步：同名同位元組（擁有者的 log）；第 10 步：IMAGE 集合變動預設拒簽。
  - **R11 不保證的**：被呼叫的腳本實際做了什麼（lint 是文字規則），靠 R1 的人工審查。
  - **既有、所有 R 共有（B-m8）**：下限與所有 R 檢查只在擁有者跑的 `release_sign.py` 就是 pin 那一版時才有意義（`scripts/release-sign.sh:6-7` 跑的是 clone 裡的那一份）。轉 B 組：`release_sign.py` 比對自己的位元組和 `git show <pin>:scripts/lib/release_sign.py`。
  - 殘餘：擁有者在 R1 沒看出惡意 commit（F14「release signer is trusted」）。
- **發布 token**：能改整個 Batman-P records repo。R11 讀的每一個 `releases/` 檔都對擁有者 log 裡的雜湊；第 9 步迭代擁有者的 log，所以刪掉 records 的一行、或一致地改兩邊，都繞不過。發布腳本只上傳 release 檔；`ots/<set>/` 由擁有者自己 commit。
- **R-e**（branch protection）：本設計不依賴；設了之後 PR 檢查可以改成必過，由擁有者決定。
- **燒卡電腦上的一般使用者**：換 tar → 雜湊不符；硬連結、FIFO → 以使用者自己的權限開；`SUDO_USER=root` → 拒絕。
- **bench**：T 是公開的，bench 卡的清單只代表一致、不代表出處。
- **讀卡的人（B8）**：第一次開機前換 p6 的 tar → 擋不住（S-c，擁有者接受）。
- **被攻破的 tenant**（X20）：試用時讓自己 DRIFT → 每次退版 → OS 停在舊版。既有（274 §12.13），本版不改（決定 4）；出口是試用中操作員 `batman-slot commit`（`batman-autocommit:699-712`）或移走 tenant。殘餘。
- **SBOM 被弄瞎**：SBOM 有證明、和 tar 一一對應、雜湊記進紀錄與擁有者的 log；**R11 每次簽章時**驗證明。同名 artifact 覆寫換不了以 ID 指定的那一份。**兩次簽章之間**，`cve-collect` 讀不到擁有者的 log，報告的完整性取決於 Batman-P 寫權（§16）。
- **我們自己的錯**：
  - 釘了壞版本（S-e）→ reader-test、CVE 報告、T-R1；
  - 忘了換 `set` → 上一版那一組照常帶著走（S-nb），R1 第三段標 `set not bumped`；同名再 dispatch 時發布腳本拒絕、R11 第 9 步拒簽；
  - 把 `images.*` 換回較舊的組（rebase、cherry-pick）→ 第 4、10 步當成降版拒簽，除非 `--allow-ots-set-downgrade`；
  - 改了 tag 沒帶 `images.*`（或相反）→ **編譯失敗**；
  - 換了組卻忘了現場 → R11 第 10 步拒簽、訊息寫明。

**攻擊面**
- `P6_IMAGES`；`card405.sh` 解析的不可信內容。
- 發布腳本讀的 artifact 與 `images.source`；PR 檢查讀的 artifact。
- 韌體編譯讀的 `ots.manifest`、`images.*`、`set`（一致性腳本，格式嚴格）。
- **R11 新讀的**，各有上限、格式嚴格：rootfs 的四個清單檔、`ots.manifest`、`dockerd.control`；`gh` 回的證明 JSON（B 組 S-b 隔離）；commit 上的 `tools.lock`、workflow、Dockerfile、`scripts/ci/ots-build/`；records 的 `ots/<set>/`、`releases/<prev>/ots.manifest`；擁有者的 log（既有）。
- **節點**：沒有新攻擊面。

**權限**：`card405.sh` root（既有）；`release_sign.py` 一般使用者（既有）；韌體編譯一般使用者（既有）；build job `contents: read`；reader-test `contents: read`；attest 只在 main dispatch；PR 檢查 `actions: read`。

**秘密**：發布 token。不進 log、URL、repo。

**失敗方式**：一律拒絕，沒有旁路。`--allow-ots-image-change` 是擁有者的明示選擇，記進紀錄。

**負向測試**：T-C1、T-C3、T-C7、T-Q1、T-L2、T-O3、T-O4、T-S1–T-S5、T-K1。

**R39**（客戶能驗證自己跑的是什麼）：用本設計做的卡寫上的那一組成立；不成立的：現有節點上 WSL 建的那組、docker 已載入的內容（S-c）、換組後別的方式放進的映像。tag 帶 set、第 9 步讀擁有者的 log，簽過的版本裡「同 tag 不同位元組」不再發生。

**信任清單（威脅模型 §10）更新**：GitHub Actions 平台與 runner 映像（R-a）；Sigstore／GitHub 證明在簽章時用；dockerd 靜態版（含內建 BuildKit）、buildx、syft：官方下載，sha256 釘住；`actions/upload-artifact`、`download-artifact`、`attest-build-provenance` 釘 40 hex。

**postgis、rabbitmq 的證明範圍**：只證明「我們的 workflow 拉了 digest X」；`imresamu/postgis` 是個人帳號維護。

### DFD 與信任邊界

| 元素 | 邊界 | 流程 | 本設計 |
|---|---|---|---|
| 上游 → CI build job | **B17（新）** | F-card（新） | 釘選、lint、27.3.1、內建 BuildKit |
| build → reader-test → attest | B17（同一個 workflow 內，job 邊界） | F-card | attest 以 artifact ID 取 build 的那份 |
| CI → PR 檢查 → main | B17 | F-card | 提醒 |
| main → 韌體編譯 | B14 上游段 | F14 | **一致性檢查，不符就失敗** |
| CI 證明 → 簽章電腦 | B17 | F-card | R11 第 2 步，四個檔 |
| 韌體 → R1／R11 → S | B14 上游段（L5） | F14 | R11-OTS 一次核對；下限；擁有者讀 R1 |
| CI → Batman-P release | B17 | F-card | 只補；一個 set 一個 release |
| 擁有者 → Batman-P `ots/` | 擁有者自己 | F-card | — |
| 燒卡電腦 → 卡 | B9 | F-card | 比對已簽清單 |
| 卡 → 節點 p6 | B8 | — | 不變（S-c） |

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| CI build（B17） | 冒充上游 → digest、雜湊擋 | 上游換內容 → 建置失敗；惡意 workflow → R11＋R1 | run 紀錄、證明 | 公開 CI 不跑 grype | 上游不可用 → 舊組照用 | `contents: read`；不讀 cache；只執行下限內 |
| reader-test | — | 被改 → 換不了被證明的檔（artifact ID） | — | — | 失敗 → 沒有證明 | `contents: read`；沒有 id-token |
| 韌體編譯一致性 | — | tag 與清單不一致 → 編譯失敗 | 印出差 | — | — | 一般使用者 |
| PR 檢查 | 假 run → 要 main dispatch、headSha | 改掉檢查 → 只是提醒，編譯與 R11 擋 | — | — | 5xx → 紅 | `actions: read` |
| R11-OTS | 假清單 → 證明不過 | 改了又改回 → 證明的 commit＋R1；改 records → log 的雜湊 | 紀錄寫進 `releases/` 與 log | Batman-P 私有 | GitHub 不可用 → 拒簽 | 一般使用者 |
| 發布（B17） | 假 release → 不是信任根 | 只補；同名不同位元組 → 拒絕 | release 說明記 run、證明 | Batman-P 私有 | — | fine-grained token；不寫 repo 內容 |
| `card405.sh`（B9） | 別組 → 雜湊不在清單 | 驗後換檔 → root 副本 | 印出比對了哪份 | — | 上限、逾時、量空間 | uid ≠ 0；使用者身分解壓與列目錄 |
| p6（B8） | 換 tar → 不擋（S-c） | 同左 | — | 映像公開 | 壞 tar → 隔離；OTA 退版（今天） | 容器非 root |

## 16. 殘餘與不在本設計

| 編號 | 內容 | 去向 |
|---|---|---|
| S-b | 簽章電腦上既有解析的隔離（R11-OTS 讀 `gh` 輸出也在內） | #405 B 組 |
| — | 簽章中斷的保護 | #405 B 組 |
| — | `release_sign.py` 跑的不是 pin 那一版時，所有 R 檢查（含下限）都可被繞過（B-m8，既有） | #405 B 組 |
| S-c | 第一次開機前 p6 的 tar 被換 | **擁有者接受**（12-19） |
| S-e | 我們釘了有問題的版本 | reader-test＋CVE 報告＋T-R1 |
| S-f | 用較舊、驗得過的一組做卡 | 本設計解決：清單隨韌體版本 |
| R-a | CI 說謊 | 殘餘；OTS 映像期限和 rootfs 同一個 v3.0 檢討點 |
| R-e | branch protection | 擁有者決定；本設計不依賴 |
| — | **OTS 與 OS 的耦合**（出口同上一列的操作員 commit、移走 tenant）：OTS 起不來的節點（RAM 不到 8 GB、tar 被隔離），每次 OTA 都退版，收不到 OS 安全更新；原因記在 `autocommit.log` 與 ota-trace | **擁有者決定 4：本版不解，之後另出一版**；先前技術（Mender、Foundries 等只看這次更新動到的 app）與 v4／v5 的設計與審查都留在 history，供那一版參考 |
| — | 被攻破、試用時 DRIFT 的 tenant（X20）能否決 OS 更新 | 既有；出口：試用中操作員以 root `batman-slot commit`（`batman-autocommit:699-712`，記成 COMMITTED-BY-OPERATOR）或移走 tenant；現場要有 root shell |
| — | bench rom 的 `NO_MAINT` OTA、或試用中 verdict 掉出 `valid`（預載卡）→ `docker engine not live` → 退版 | 決定 4 的耦合；先認領；出口同上 |
| — | **網路，以及 dispatch 事件內容與 `GITHUB_ACTOR`**（設定頁可改、不留 commit）：build job 內下限內的程式仍可讀到（hermetic 之外；後者 lint 另外禁止讀） | 決定 6：照實列殘餘；靠 R1 的人工審查與「只透過 `fetch-pinned.sh`、雜湊釘住」的慣例（lint 禁止 `curl`、`wget`、`git`） |
| — | 兩次簽章之間，發布 token 能同時改 `ots/<set>/` 的 SBOM 與 records 的雜湊 → CVE 報告可被弄瞎 | 取決於 Batman-P 寫權（和 #108 相同）；每次簽章 R11 第 7 步重新驗證明 |
| — | Batman-P records 與 `cve-collect.py` 本身的完整性（沒有 `ots_set` 就當 none、token 能改 `cve-collect.py`） | 和 #108 全部紀錄相同，取決於 Batman-P 寫權；R11 讀的都對擁有者的 log，所以影響的是 CVE 報告，不是簽章 |
| — | R1 的人工審查是被呼叫腳本內容的唯一保護 | 和韌體程式碼相同（F14） |
| — | 本機簽章 log 落後 records 時，工具用 records 的 `sign-records.jsonl` 把缺的行補回（`release_sign.py:719-731`）；補回那幾行的 `ots_*` 欄位（`ots_set`、`ots_source_commit`、清單雜湊）沒有綁在 S 上，而 R11-OTS 第 4、9、10 步讀的就是這份 log。用得上的條件：本機 log 剛好少了真的一版，同時有 Batman-P 寫權的人改了那一行 | PR③ 安全審查的設計註記（信心 5，不算發現；#405）。殘餘，取決於 Batman-P 寫權，和上兩列相同；之後決定是否只信任能對上本機 bundle 或 S 的行 |
| — | 現有節點的 WSL 映像不在任何已簽清單、不在 SBOM | `field/ots-wsl-<sha12>/`（若擁有者有那組），否則殘餘 |
| — | postgis 個人帳號；兩個上游映像的證明只到 digest | 殘餘，寫進威脅模型 |
| — | OTA 把新映像送到現場 | 另案；在那之前 R11 預設拒簽換集合的版本 |
| — | 版本退役（`cve-collect` 不再掃某些紀錄）；作廢 set 的清理 | 另一個設計；#405 清單留一行構想 |
| — | p6 改 LUKS 時的預載 | #111 |
| — | 恢復原廠（#255 ⑦）會不會清 `apps/` | ⑦ |
| — | Pi 3 | 不做 |

## 17. 要擁有者決定或知道的

1. **已定**：信任根 ①，tar 放 Batman-P release；預載卡最小 32 GB；SBOM 與報告放 Batman-P；R11 簽章時驗證明，是唯一核對點；**節點不改，OS／OTS 耦合記在 log、之後另解；不匹配在 CI／編譯時擋**。
2. **（預設，可推翻）OTS 的 tag 帶 set 編號**：
   - 同一個 tag 在簽過的版本裡永遠只對一組位元組，R39 才說得通。
   - 只有改到 `deploy/ots/image/`、`ots-images.yml`、`scripts/ci/ots-build/` 才要換組；`scripts/ci/ots-check/` 不必。
   - **第一組出貨那一版**，tag 從 `1.7.13-arm64` 換成 `…-s1`：簽章會拒簽，要你給 `--allow-ots-image-change`。現場 OTS 健康的節點 OTA 到這版會退版（找不到新 tag），**這些節點要重做卡**。之後每換一組都一樣，直到映像送達機制做好。
   - 另一個選擇是 tag 不變：現場節點 OTA 後照跑舊位元組，R39 對它們不成立。
3. **OTA 行為不變**：OTS 起不來的節點（RAM 不到 8 GB、tar 被隔離）每次 OTA 都會退版，收不到 OS 安全更新；`autocommit.log` 會寫原因。這是你說的「之後另出一版解」。
4. `P6_IMAGES` 只給 8 GB 的 Pi 4、32 GB 以上的卡；卡速等級 ⚠️（T-R1 量完再定）。燒一張預載卡要寫約 19 GiB。
5. **（預設，可推翻）S-c 接受**。
6. **發布 token** 要你在 GitHub 建：Batman-P `contents: write`、Batman `actions: read`；`ots/<set>/` 由你自己 commit；Batman-P 要不要設 branch protection（R-e）是你的決定。
7. **順序與前提**：PR③ 等 B 組；dispatch 與 PR② 等 PR③；簽一版帶 OTS 的韌體之前，`ots/<set>/` 要已經 commit 到 Batman-P，簽章時要連得上 GitHub。
8. **換組期間 OS 修正照常出**：改了映像輸入、下一組還沒進 main 時，韌體照常編、照常簽（帶上一版那一組），R1 會標出「待下一組」。**只到下一組的 PR② 合併為止**。
9. **PR② 的合併就是「承諾換組」的那一點**：合併之後下一版要 `--allow-ots-image-change`（現場要重做卡）。在準備好重做卡之前，不要合併 PR②。
10. **退回較舊的映像組**要另一個旗標 `--allow-ots-set-downgrade`，簽章會寫明「降版」。
11. **網路**：CI 產出映像的 job 仍能連網，這一點擋不完，照實列為殘餘（決定 6）。

## 18. 追溯表（實作前先有測試，雛形）

| 列 | 設計出處 | 測試 | 負對照（今天或 v5） |
|---|---|---|---|
| T-O1 | §4.1 釘選、`fetch-pinned.sh`、Dockerfile 規則 | 拿掉 digest、一行沒雜湊、`--no-require-hashes`、OTS commit ≠ `tag^{}` → 建置失敗；`fetch-pinned.sh`：http 網址、雜湊錯、超過最大位元組、lock 裡沒有那個名稱 → 非零、暫存目錄不留；Dockerfile `# syntax=docker/dockerfile:1`（沒 digest）、`FROM` 沒 digest、`ADD https://…` → lint 失敗 | 今天的 Dockerfile 建得過 |
| T-O2 | §4.1 build | `set` 格式錯、版本 ≠ Dockerfile → FAIL；`images.tags` ≠ `set` 的 tag＋`upstream.lock` → FAIL；`engine=` 取自建置 socket，buildx endpoint ≠ 建置 socket → FAIL；Server = `tools.lock`、containerd = tgz 那版 | 用 runner 系統 dockerd 建 → `engine=` 是別版（照實記） |
| T-O3 | §4.1 attest | reader-test 真的跑到 firstload 的載入段（輸出有載入段的標記；沒有 → FAIL，不當成「沒東西可測」）；PR 上沒有證明；main dispatch 有，tar、四個清單檔、三份 SBOM 各一份；reader-test 上傳同名 artifact（`overwrite`）→ attest 仍證明 build 那一份或失敗，不會證明被換的（⚠️ 照實記）；attest 下載不帶 `artifact-ids` → lint 失敗；reader-test 失敗 → 沒有證明；`ots_sbom.py`：specVersion ≠ 1.6 → 失敗 | 在 PR 上加 `id-token` → lint 失敗 |
| T-O4 | §4.1 規則 | lint 各規則各自失敗；build job 的 sparse 清單 ≠ 下限、cone 模式、第二個 checkout、checkout 帶 `ref:`／`fetch-depth:`／沒有 `persist-credentials: false`、`with:` 含 `${{ vars.`、job 有 `container:`／`env:`、step 有 `shell:`、`uses:` 不在 `OTS_ACTIONS`、`run:` 呼叫 `git`、Dockerfile 含 `BUILDKIT_SYNTAX`、attest 出現 `needs.reader-test` → 失敗；斷言步驟內容和固定全文不同 → 失敗；`uses: ./` → 失敗；build job 的 `run:` 執行 `feed/…`、`tests/…`、`apt-get` → 失敗；`scripts/ci/ots-build/` 的腳本 `source ../lib/x` → 失敗；`lint_release` 對 `release-build.yml` 結果不變；firmware CI 的 `--lint-workflows` 入口輸出不變；參數化述詞後 R2–R6 的測試全過；PR① 的 CI 拷貝與 PR③ 的規則同結果 | `ci.yml:22`（`@master`）、`ci.yml:447-449`（curl）→ 失敗 |
| **T-O7** | §4.1 構造、§4.5 第 4a 步 | 用**真的** sparse checkout：斷言（磁碟、`ls-files -t` 的 `H`、`hash-object --no-filters`）→ 通過；負對照：照 v7 字面用 `git ls-files` 的斷言 → 在乾淨的 checkout 上也 FAIL。下限內放一個指到 `feed/…` 的連結 → 斷言 FAIL、R11 拒簽；gitlink → 拒簽；父目錄換成連結（`ls-tree` 列不出）→ 拒簽；根目錄 `.gitattributes` 對 `deploy/ots/image/Dockerfile` 設 `eol=crlf` → `hash-object` 斷言 FAIL、R11 `check-attr` 拒簽；`rm -rf .git` 之後下限內腳本 `git show HEAD:feed/…` → 失敗（負對照：v7 讀得到） | v6：完整 checkout，連結指到下限外 → 「改、建、改回」繞過 |
| T-O5 | §6 OTS 版本 | reader-test：映像裡版本 = `GATEWAY_OTS_VERSION` | 淺 clone → 失敗 |
| T-O6 | §4.3 第 5 步 | reader-test 在 P6_MIN 大小的 loop ext4（`-m 0`）裡載入：成功，記 `df` 峰值 | 只算 tar＋I＋2 GiB → 預期 ENOSPC（照實記） |
| T-P1 | §4.2 | 假 `gh`：證明不過、`headSha` 不符、格式錯、5xx → 停；大檔切段；release 已存在：tar 相同而 gzip 不同 → 補缺；tar 不同 → 拒絕、沒有刪除呼叫；有未完成的 asset → 只刪它、重傳；沒有任何寫 Batman-P repo 內容的呼叫 | — |
| T-Q1 | §4.2a | 改 `deploy/ots/image/` 不換 `images.*` → 提醒、不是紅；輸入變了 `set` 沒變 → 提醒；`images.sha256` 改一個字 → 紅；run 是 PR 的 → 紅；`headSha` 不符 → 紅；格式錯 → 紅；5xx → 紅；一致性不符 → 紅；全對 → 綠 | 今天沒有這個檢查 |
| T-L1 | §4.4a | `check-payload-manifest.sh` §3 不檢查 `images.*`；只有一部分在 → 一致性腳本紅；都不在 → 綠、rootfs 沒有 `payload-images/`；refresh 白箱：p6 沒有 `images.*` | 裝進 `payload-golden/` 的變體 → p6 多檔（FAIL） |
| **T-L2** | §4.4a 編譯一致性（決定 4） | **在 WSL 已建過的韌體樹上**：只改 `deploy/ots/ots.manifest` 的 tag、重建 → 編譯停在 `batman-payload-ots`（負對照：拿掉 `PKG_FILE_DEPENDS` → 編得過、裝的是舊快照）。`ots-images-consistent.sh`：(a) 四檔都在、IMAGE＝`images.tags`、四檔同一組 → 0；**`deploy/ots/image/set` 已是下一組 → 仍 0**（v6 負對照：非 0）；**只改一致性腳本本身、重建 → 重跑**（負對照：`PKG_FILE_DEPENDS` 沒列腳本 → 不重跑）；沒有 `images.*` 而 IMAGE 集合 ≠ `LEGACY_OTS_IMAGES`（例如換成不帶 `-s` 的新 tag）→ 非 0；`images.sha256` 檔名集合和 `images.tags` 推出的不同 → 非 0；sh 版與 Python 版對同一張向量表結果相同；(b) IMAGE 多一個、少一個、OTS tag 不同 → 非 0、印差；(c) 沒有 `images.*`、tag 是 `1.7.13-arm64` → 0；(d) 沒有 `images.*`、tag 是 `…-s1` → 非 0；(e) 只有三個檔 → 非 0；(f) `images.source` 的 `set` 推出的 tag 不在 `images.tags` → 非 0。**真的跑一次韌體建置**（WSL），(d) 的情況 → 編譯停在 `batman-payload-ots` | 今天的 Makefile：(b)、(d) 都編得過，到節點上才 DRIFT |
| T-B1 | §4.5a | `cve-collect.py`：SBOM 的雜湊 ≠ 紀錄 → 紅；兩份 SBOM 的 `(name, tar-sha256)` 相同、少了一個 tar 的 → 紅；WSL 組的三個 `field/` 資料夾合既有規則 → 綠；紀錄有 `ots_set` 而缺 `ots/<set>/` → 紅；`releases/<v>/ots-images.sha256` 和紀錄雜湊不符 → 紅；和 `ots/<set>/` 不符 → 紅；某行沒有 SBOM → 紅；`batman:tar-sha256` 不符 → 紅；`check_sbom` 不過 → 紅；set 名稱不合 `SET` → 紅；沒有 `ots_set` 的舊紀錄 → 不要求；三筆紀錄引用同一個 set → grype 只跑一次；`ots/` 有未被引用的 set → 不掃、`summary.md` 有一行；`SPARSE` 與 workflow 不一致 → self-check 紅；全對 → 綠 | 今天的 `cve-collect.py` 不讀 `ots/` |
| T-S1 | §4.5 第 5 步 | `commit` 那版 workflow 違規、pin 那版乾淨 → 拒簽 | 只 lint pin 那版 → 簽得過 |
| T-S2 | §4.5 R1 | `--full-history`：旁支上「改了又改回」的兩個 commit 出現在第二段；log 裡同一個 set 有兩個不同的 `ots_source_commit` → 拒簽；第三段的三種標記（下一組在準備、`set not bumped`、降版）；兩段都印出；「改、建、改回」的兩個 commit 出現在第一段；起點：log 裡有上一組的 `ots_source_commit` → 從它起；**log 裡沒有任何 OTS 組、上一版的 `feed` 比 `commit` 新 → 列下限的全部歷史（行數 > 0）** | v5：第二種情況 0 行 |
| T-S3 | §4.5 第 9、10 步 | 第 10 步：IMAGE 集合和上一版不同 → 拒簽；加旗標 → 通過、紀錄有 `allow_ots_image_change: true`；`releases/<prev>/ots.manifest` 的雜湊 ≠ log → 拒簽；上一版沒有這個檔 → 從 `c.prev["feed"]` 讀；沒有 log → 不比。第 9 步：log 裡同一個 `ots_set` 是另一組雜湊 → 拒簽；**刪掉 records 裡較早的那一行 → 仍拒簽**（讀的是 log）；log 有上一版 `ots.manifest` 雜湊而 `releases/<prev>/ots.manifest` 被刪 → 拒簽（不走 `c.prev["feed"]`） | v5：刪 records 一行 → 簽得過 |
| T-S4 | §4.5 第 1–11 步 | 假 `gh`＋假 rootfs＋假 records：任一清單檔沒有證明、述詞任一項不符、subject 不符（含 CRLF）→ 拒簽；commit 不在 main、不是 pin 的祖先 → 拒簽；`commit` 之後改過 `deploy/ots/image/requirements.lock` → 拒簽；**PR② 只加 `images.*`、改 tag → 通過**；pin 上改 `ots.hardening.env`、gateway → 通過；`engine=` 和 rootfs 相同、`tools.lock` 是別版 → 拒簽；`dockerd.control` 不存在 → 拒簽；`ots/<set>/` 缺或不同 → 拒簽；rootfs `ots.manifest` IMAGE ≠ `images.tags` → 拒簽；`images.source` 格式錯（`set` 含 `/`、`..`）→ 拒簽；`tools.lock` 100 MB → 拒簽（`cat-file -s`）；gh 5xx → 拒簽；**commit X 改 `batman-ots-firstload`、X+1 改回：v6 的 job 安排下被證明的檔不受影響**（reader-test 換不了）；全對 → 通過並寫出 `releases/<v>/` | v5：firstload 改、建、改回 → 證明的檔可被換、R11 看不到 |
| **T-S6** | §4.5 第 4 步（上一版那一組） | (a) `commit..pin` 下限有變、這一組＝上一版那一組（整組雜湊、`ots_source_commit` 相同）→ 通過，R1 第二段標「待下一組」；(b) log 有 `s1`、`s2`，上一版 `s2`，這一版帶 `s1` → **拒簽**（降版），加 `--allow-ots-set-downgrade` → 通過並記錄，R1 第三段標「降版」；(c) `images.sha256`／`.tags`／`.size` 和上一版相同、`images.source` 是另一個 commit 或 run（證明有效）→ **拒簽**；(d) 沒簽過 → 拒簽；(e) B-x：綁了沒簽的組、`set` 又換 → 拒簽並印出口 | v7：(b)、(c) 都放行，R1 的 OTS 段不含那個 commit；v6：(a) 拒簽 |
| T-S5 | §4.6 順序、第 10 步不依賴清單 | PR③ 之前的 `release_sign.py` 對帶 `payload-images/` 的 rootfs → 簽得過（證明 PR② 要在 PR③ 之後）；**PR③ 對沒有 `payload-images/`、IMAGE 集合和上一版不同的 rootfs → 第 10 步仍跑 → 拒簽**；**第一組那一版：上一版沒有 `ots_set`、從 `c.prev["feed"]` 讀到 `1.7.13-arm64` → 沒給旗標拒簽** | v5：兩列都簽得過 |
| T-A1 | §8 換組 | 鏈：guardian 測試座（假 docker 沒有那個 image）→ 真 drift.json → `tests/prov-p1/autocommit-dry.sh` → 不健康 | 把 tag 改回已載入的 → 健康 |
| T-C1 | §4.3 | `card-405.sh`：全對；換一個、少一個、多一個、tag 不符、截斷 `.gz`、分段順序、`other`、`REPAIR_P1`、`P6_PAYLOAD`、清單缺、檔名不合、`images.size` 非整數、缺 python3；失敗時沒有 `$OUT`；輸出行 | 今天不收 `P6_IMAGES` |
| T-C2 | §4.3 第 6 步 | 掛上做好的卡：`images/` 內容、模式、擁有者；`manifest.sha256` = 已簽清單；`ots.manifest` = golden；p6 是 `-m 0` | 今天 p6 空 |
| T-C3 | §4.3 第 3 步 | 真的非 root 帳號：root 檔的硬連結 → 失敗；FIFO → 逾時；`SUDO_USER=root`、沒有 `SUDO_USER` → 拒絕；gzip 炸彈 → 上限；檔名含空白與 `-` 開頭 → 照位置參數處理 | root 直接 `cp` 的變體 → 硬連結內容進副本（FAIL） |
| T-C4 | §12 | TERM、INT、HUP、`| head -1` → `$TMP`、子程序、loop 都收掉，沒有 `$OUT`；SIGKILL → 照實記留下的 loop；`$TMP` 可用 < I＋2 GiB → 拒絕；可用 = I＋2 GiB → 通過 | v5：要求 6×I |
| T-C5 | §4.3 第 5 步 | `P6_MB` 小於 P6_MIN → 拒絕；沒給 → 等於 P6_MIN；放入後 `df` 不足 → 拒絕；映像 > 28672 MiB → 拒絕 | 只算 tar 的規則 → FAIL |
| T-C6 | §4.3 第 5 步、§14 | WSL：27.3.1 靜態 dockerd，data-root 在 P6_MIN 大小的 ext4 → 載入成功；記每個 tar 秒數 | 小一號 → 失敗 |
| T-C7 | §15 bench | T 簽的 bench payload，清單畸形、`manifest.json` 超大 → 拒絕，root 沒寫出任何東西 | — |
| T-F1 | §4.4 | 假 `build-ab-image.sh` 記環境變數；缺 `EEPROM` → 拒絕；`bcm2710`＋`P6_IMAGES` → 拒絕；真的以 `sudo` 跑一次 | 今天 Pi 4 傳 `ROOTFS` |
| T-F2 | §4.4 | 新格式不變式對做好的映像 | 今天跑舊的 |
| T-K1 | §15 | 發布 token：dispatch、推 Batman → 403；推 Batman-P main → 照實記（沒有 branch protection 時會成功） | 擁有者完整權限的 `gh` → 可以 |
| T-R1 | 真機 | 45d7（8 GB，32 GB 卡）：出貨韌體做卡、認領後三個映像載入、OTS 有回應、gateway 不 `exit 2`、記每個 tar 秒數與 `df` 峰值；載入中斷電一次；第二次開機不再載入 | 今天的新格式卡沒有 OTS |

v5 的 T-N1–T-N8（節點機制）**拿掉**（決定 4）。

## 19. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 `405-slot-states.svg` | **不改**：節點的 OTA 機制不變（決定 4） |
| 階梯圖 `405-ladders.mmd` | L5 改寫（build／reader-test／attest 三個 job、四個證明、下限、編譯一致性、同名同位元組讀擁有者的 log、第 10 步每版都跑、SBOM 段）；L7 加新段；**新 L8** |
| 威脅模型 `255-threat-model.md` | 新邊界 B17；新流程 F-card；新行為者 X22；信任清單 §10 加 Actions／runner、Sigstore（簽章時）、dockerd 靜態版（含內建 BuildKit）、buildx、syft、三個 artifact／attest action；殘餘：S-c、R-a（OTS 期限）、postgis、發布 token 範圍、R1 人工審查的範圍、`release_sign.py` 不是 pin 那版（轉 B 組）、**OS／OTS 耦合（決定 4）**、X20；R39 範圍 |
| 安全架構 | **不改**：OS 提交條件不變 |
| `274-payload-converge.md` §12.13 | 不改 |
| `108-sbom-design-v9.md` | 不改正文；#108 ⑤ 的 `cve-collect.py` 加 `ots/` 讀者（§4.5a），在 #108 清單加一行 |
| `405-card-ots-prior-art.md` | 加第五輪兩列：一致性在建置時擋（Torizon、Yocto）、產出步驟隔離（SLSA Build L3、in-toto）；第六輪加一段：範圍由構造成立（checkout 只含 materials） |
