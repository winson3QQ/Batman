# #405 A 組追溯表（新格式卡預載 OTS、OTS 映像的 CI 建置與釘選、`build-board --card-only` 走新格式）

設計：[`405-card-ots-design-v8.md`](405-card-ots-design-v8.md)（2026-12-19 凍結，8 輪審查；擁有者決定 1–6）。審查：[`405-card-ots-reviews/`](405-card-ots-reviews/)。流程圖與階梯圖：[`405-card-ots-flow.mmd`](405-card-ots-flow.mmd)（L5、L7、L8 已併入基準 `405-ladders.mmd`）。先前技術：[`405-card-ots-prior-art.md`](405-card-ots-prior-art.md)。
上一層：#405（成果三）→ #75。基準：威脅模型 `255-threat-model.md`（B17、X22、F-card、§10 第 25 項、R39）；槽的狀態圖 `405-slot-states.svg` 不改（節點不改，決定 4）。

**每一列**：設計的一條規則、狀態、轉換、中斷點、失敗原因、介面契約、擁有權規則或安全主張 → 證明它的測試 → 負對照（拿掉這個改動，或在今天的 main 上跑，測試要失敗）。
**順序**（全域規則）：先有這張表；每一列先寫測試、在今天的 main 上記下負對照，再寫產品程式。
**狀態欄**：`待寫` = 測試還沒寫；`已做` = 已有結果（附出處）；`不在本版` = 附原因。測試已寫的列標「測試已寫」並附 main 上的負對照檔；產品程式碼還沒寫。
**凍結時的實作清單**（設計 §0000）：標 ★ 的三列照設計原文寫會讓第一次執行就卡住，實作 PR 一開始先寫它們的**正向臂**。

**測試放哪裡**
- `tests/405/ots-lint-405.py`：`lint_ots_images` 與 PR① 的 CI 拷貝，以 workflow 與 Dockerfile 的夾具驅動（下稱 **OL**）。
- `tests/405/ots-fetch-405.py`：`fetch-pinned.sh`（本機假伺服器，下稱 **OF**）。
- `tests/405/ots-consistent-405.py`：一致性規則，sh 版與 R11 的 Python 版**同一張向量表**（下稱 **OK**）。
- `tests/405/ots-build-assert-405.sh`：build job 的斷言步驟，跑在真的 sparse checkout 上（暫存 repo，下稱 **OA**）。
- `tests/405/release-sign-405.sh` 擴充 R11-OTS 與 R1（假 `gh` `rs-fake-gh.py`、假 rootfs、假 records、假 log，下稱 **RS**）。
- `tests/405/ots-publish-405.sh`：發布腳本（假 `gh`，下稱 **PB**）。
- `tests/405/card-ots-405.sh`：燒卡工具的 `P6_IMAGES`（與 `card-405.sh` 同一套做法，下稱 **CD**）。
- `tests/405/ots-check-405.py`：PR 檢查（假 `gh`，下稱 **QC**）。
- Batman-P `cve-collect.py` 的測試（#108 ⑤ 分支，下稱 **CV**）。
- CI 實跑：`ots-images.yml` 在 PR 與 main dispatch（下稱 **CI**）。
- WSL 韌體建置：已建過的樹（下稱 **FW**）。
- 真機：45d7（8 GB，32 GB 卡，下稱 **R**）。

## 1. 一組映像的狀態（設計 §10）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| G1 | N → A：main dispatch，build、reader-test、attest 都過 → artifact 與證明 | CI：main dispatch 有 tar、四個清單檔、三份 SBOM 各一份證明 | PR 觸發 → 沒有證明 | 待寫 |
| G2 | N → N：任一 job 失敗 → 沒有證明 | CI：故意讓 reader-test 失敗 → attest 沒跑 | — | 待寫 |
| G3 | A → P：發布腳本驗過、上傳；擁有者 commit `ots/<set>/` | PB：全對 → release `<set>`、印出 `ots/<set>/` | — | 待寫 |
| G4 | P → B：PR② 合併，一致性檢查通過 | OK、FW | 今天的 Makefile：tag 與清單不符也編得過 | 待寫 |
| G5 | B → S：R11 全過（第 10 步給了旗標或集合沒變） | RS：全對 → 通過並寫出 `releases/<v>/` 與 log | 今天的 `release_sign.py`：沒有 R11-OTS，什麼都簽得過 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `_good`：全對 → 簽、寫出 `releases/<v>/` 的 OTS 檔與新鍵；PR③ 之前缺檔與鍵 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| G6 | S → S'：改下限並換 `set`；上一版那一組照常被簽 | RS T-S6(a)：`commit..pin` 下限有變、整組＝上一版 → 通過，R1 標「待下一組」 | v6：換組期間一律拒簽 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| G7 | S-nb：改下限、沒換 `set` | RS：通過，R1 第三段 `set not bumped`；之後同名再 dispatch → PB 拒絕、R11 第 9 步拒簽 | — | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `_sprime`：通過並標 `set not bumped`；「之後同名再簽另一組」由 S10 那一臂；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| G8 | B-x：綁了沒簽的組、`set` 又換 → 每版拒簽，印出口 | RS T-S6(e) | — | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| G9 | 降版：換回 log 裡更早的組 → 第 4、10 步拒簽，除非 `--allow-ots-set-downgrade` | RS T-S6(b) | v7：放行 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| G10 | X：作廢的 set 不被引用 → `cve-collect` 不掃、列「未簽的 set」 | CV | — | 待寫 |
| G11 | 沒有自動循環：每次 dispatch 與簽章都要擁有者 | 審查（workflow 沒有 `push`／`schedule`）：OL | 加 `push:` → lint 失敗 | 實作通過（OL 64/65，WSL 2026-12-19）；main 負對照 `tests/405/ots-lint-405.main-cf030c8e.txt` |

## 2. CI 建置（設計 §4.1）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| C1 | 釘選：digest、`--require-hashes`、OTS commit = `tag^{}` | CI（T-O1）：拿掉 digest、一行沒雜湊、`--no-require-hashes`、commit ≠ `tag^{}` → 建置失敗 | 今天的 Dockerfile 建得過 | 待寫 |
| C2 | `fetch-pinned.sh --lock`：只 https、大小上限、雜湊對了才 `chmod`、不符什麼都不留 | OF（T-O1） | 改成 `curl \| sh` 的變體 → 測試失敗 | 實作通過（OF 9/9，WSL 2026-12-19）；main 負對照 `tests/405/ots-fetch-405.main-cf030c8e.txt` |
| C3 | Dockerfile 規則：無 `# syntax=`（除非 digest）、`FROM`／`--mount from=` 帶 digest、無 `ADD http`／`ADD git`、無 `BUILDKIT_SYNTAX` | OL（T-O1、T-O4） | 今天的 Dockerfile（`FROM python:3.13`）→ lint 失敗 | 實作通過（OL 64/65，WSL 2026-12-19）；main 負對照 `tests/405/ots-lint-405.main-cf030c8e.txt` |
| C4 | `set` 格式、版本 = Dockerfile；`images.tags` = `set` 的 tag ＋ `upstream.lock` | CI（T-O2） | — | 待寫 |
| C5 | `engine=` 來自建置 socket；buildx endpoint = 建置 socket；docker 驅動（內建 BuildKit） | CI（T-O2） | 用 runner 系統 dockerd → `engine=` 是別版（照實記） | 待寫 |
| C6 | reader-test：全新 27.3.1 載入、`inspect`、OTS 版本 = `GATEWAY_OTS_VERSION`、firstload 載入段**真的跑到**、`df` 峰值 | CI（T-O2、T-O3、T-O5、T-O6） | 淺 clone → 版本檢查失敗；載入段沒跑到 → FAIL（不當成沒東西可測） | 待寫 |
| C7 | attest 以 artifact ID 下載 build 那一份；reader-test 上傳同名 artifact 換不了 | CI（T-O3）⚠️ `overwrite` 行為照實記 | attest 不帶 `artifact-ids` → lint 失敗 | 待寫 |
| C8 | `ots_sbom.py`：`specVersion` 1.6、`metadata.component.name`／`.version`、`batman:tar-sha256` | CI（T-O3）：版本 ≠ 1.6 → 失敗 | — | 待寫 |

## 3. 下限由構造成立（決定 5、6；設計 §4.1、§4.5 第 4a 步）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| K1 ★ | 磁碟斷言只比**檔案**清單（`find … -type f`），`-type l` 另查為空 | OA（T-O7）：乾淨的 sparse checkout → **通過（正向）**；下限內放連結 → FAIL | 照字面比含目錄的清單 → 乾淨 checkout 也 FAIL | 實作通過（OA 8/8，WSL 2026-12-19）；main 負對照 `tests/405/ots-build-assert-405.main-cf030c8e.txt` |
| K2 | index 只比 `ls-files -t` 的 `H` 項 = `ls-tree` 的下限 | OA（T-O7）：正向通過 | v7 的 `git ls-files` 斷言 → 乾淨 checkout 也 FAIL | 實作通過（OA 8/8，WSL 2026-12-19）；main 負對照 `tests/405/ots-build-assert-405.main-cf030c8e.txt` |
| K3 | `hash-object --no-filters` = blob（擋根目錄 `.gitattributes` 轉換） | OA：根目錄 `.gitattributes` 對 `Dockerfile` 設 `eol=crlf` → FAIL；真實的 `* text=auto eol=lf` → 通過 | 拿掉這一條 → CRLF 版本照樣建 | 實作通過（OA 8/8，WSL 2026-12-19）；main 負對照 `tests/405/ots-build-assert-405.main-cf030c8e.txt` |
| K4 | 斷言後 `rm -rf .git`；之後 `git show HEAD:feed/…` 失敗 | OA | v7：讀得到 | 實作通過（OA 8/8，WSL 2026-12-19）；main 負對照 `tests/405/ots-build-assert-405.main-cf030c8e.txt` |
| K5 | `HEAD` = `$GITHUB_SHA`；`images.source` 的 `commit=` 取自 `$GITHUB_SHA` | OA、CI | — | 實作通過（OA 8/8，WSL 2026-12-19）；main 負對照 `tests/405/ots-build-assert-405.main-cf030c8e.txt` |
| K6 | build job 鍵白名單、step 鍵白名單、checkout `with:` 正好三項、頂層無 `env`／`defaults`、attest job 白名單 | OL（T-O4）：`container:`、`env:`、`shell:`、`ref:`、`fetch-depth:`、缺 `persist-credentials: false`、頂層 `defaults.run.shell`、attest 有 `run:` → 各自失敗 | v7 的 lint 對這些 → 通過 | 實作通過（OL 64/65，WSL 2026-12-19）；main 負對照 `tests/405/ots-lint-405.main-cf030c8e.txt` |
| K7 ★ | `${{ }}` 只准 `needs.build.outputs.*`、attest 的 `if:`、`runner.temp`，以及 build job `outputs:` 裡的 `steps.<id>.outputs.<名>` | OL（T-O4）：**真實的 `ots-images.yml` → 通過（正向）**；`with:` 含 `${{ vars.`、`github.event` → 失敗 | 照字面三種 → 真實 workflow 也失敗 | 實作通過（OL 64/65（正式 `ots-images.yml` 那一臂等 workflow），WSL 2026-12-19）；main 負對照 `tests/405/ots-lint-405.main-cf030c8e.txt` |
| K8 | `uses:` 正好在 `OTS_ACTIONS`；composite 第二層以下遞迴檢查 | OL（T-O4） | 40 hex 但不在清單 → v7 通過 | 實作通過（OL 64/65，WSL 2026-12-19）；main 負對照 `tests/405/ots-lint-405.main-cf030c8e.txt` |
| K9 | lint 用真的 YAML 解析器；anchor、alias、`<<:`、重複鍵 → 失敗 | OL | 正規表示式版 → 看不到藏在 anchor 裡的 `container:` | 實作通過（OL 64/65，WSL 2026-12-19）；main 負對照 `tests/405/ots-lint-405.main-cf030c8e.txt` |
| K10 | build job 與 `ots-build` 腳本不准 `git`、`curl`、`wget`，不准讀 `GITHUB_EVENT_PATH`、`GITHUB_ACTOR`、`github.event`；`source`／`import` 只在 `ots-build/` | OL | — | 實作通過（OL 64/65，WSL 2026-12-19）；main 負對照 `tests/405/ots-lint-405.main-cf030c8e.txt` |
| K11 | R11 第 4a 步：mode 只准 100644／100755；每個下限路徑至少一項；父目錄換成連結 → 拒簽 | RS（T-O7） | v6：完整 checkout、連結 → 繞過 | 待寫 |
| K12 ★ | R11 第 4a 步 `check-attr` **允許清單**（`text`、`eol: lf`、`diff`、`merge`、`binary`）；拒絕 `eol: crlf`、`crlf`、`ident`、`filter`、`working-tree-encoding`、不認得的；git ≥ 2.40；在空的 `info/attributes`、`GIT_ATTR_NOSYSTEM=1`、`core.attributesFile=/dev/null` 下跑 | RS（T-O7）：**Batman 真實的 `.gitattributes` → 通過（正向）**；`eol=crlf` → 拒簽；本機 `info/attributes` 寫 `* !text !eol` → 結果不變；git 2.39 → 拒簽並說原因 | 「沒有任何屬性」的字面版 → 每次拒簽 | 待寫 |
| K13 | 網路、dispatch 事件內容、`GITHUB_ACTOR` 不在構造內 → 殘餘 | 不在本版：決定 6 照實列殘餘（威脅模型 §10 第 25 項） | — | 不在本版 |

## 4. 韌體編譯時的一致性（決定 4；設計 §4.4a）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| L1 | 四檔都在：IMAGE = `images.tags`；格式；四檔同一組（`set` 推出的 tag 在 `images.tags`；`images.sha256` 檔名集合 = 由 `images.tags` 推出） | OK（T-L2 a、b、f） | 今天：不檢查 | 實作通過（OK 19/19，WSL 2026-12-19）；main 負對照 `tests/405/ots-consistent-405.main-cf030c8e.txt` |
| L2 | **不比** `deploy/ots/image/set`（換組期間照常編） | OK（T-L2）：`set` 已是下一組 → 仍 0 | v6 → 非 0 | 實作通過（OK 19/19，WSL 2026-12-19）；main 負對照 `tests/405/ots-consistent-405.main-cf030c8e.txt` |
| L3 | 四檔都不在：IMAGE = `LEGACY_OTS_IMAGES` | OK：換成 `-s1`、或不帶 `-s` 的新 tag → 非 0 | v7（只擋 `-s<k>`）→ 不帶 `-s` 的新 tag 通過 | 實作通過（OK 19/19，WSL 2026-12-19）；main 負對照 `tests/405/ots-consistent-405.main-cf030c8e.txt` |
| L4 | 只有一部分在 → 失敗 | OK | — | 實作通過（OK 19/19，WSL 2026-12-19）；main 負對照 `tests/405/ots-consistent-405.main-cf030c8e.txt` |
| L5 | sh 版與 Python 版同一張向量表 | OK＋RS 共用向量檔 | 兩版分歧時測試失敗 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；`ots-consistent-405.py` `CONS_IMPL=sign`：PR③ 之前 0/19，sh 版 19/0，`tests/405/ots-sign-impl.pre-pr3-df340244.txt`） |
| L6 | `PKG_FILE_DEPENDS` 含 `deploy/ots` 與一致性腳本：增量建置會重跑 | FW（T-L2）：已建過的樹上只改 `ots.manifest` 的 tag → 編譯停在 `batman-payload-ots`；只改腳本 → 重跑 | 拿掉 `PKG_FILE_DEPENDS`（或不列腳本）→ 編得過、裝舊快照 | 實作通過（WSL 已建樹：只改 tag → 編譯 rc 2、`ots-consistent: legacy`；只改腳本 → 重跑；拿掉 `PKG_FILE_DEPENDS` → rc 0 舊快照，`tests/405/ots-l6-wsl-2026-12-19.txt`） |
| L7 | 檢查從 PR① 起就在；迴圈每次 `\|\| exit 1`；`check-payload-manifest.sh` §3 不檢查 `images.*` | FW、T-L1 | v7：PR② 才加 | 實作（PR① 的 Makefile 已含檢查與 `\|\| exit 1`；§3 的正則對 `images.$$$$f` 行不比對）；`check-payload-manifest.sh` 在 WSL rc 0（2026-12-19） |
| L8 | `images.*` 不進 `payload-golden/` | T-L1：refresh 白箱，p6 沒有 `images.*` | 裝進 golden 的變體 → p6 多檔 | 待寫 |

## 5. 簽章時 R11-OTS（設計 §4.5）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| S1 | 第 1、2 步：四個清單檔各驗證明，述詞全部（含 `sourceRepositoryRef`、subject 位元組、CRLF） | RS（T-S4） | 今天：簽得過 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S2 | 第 3 步：commit 在 main、是 pin 的祖先 | RS（T-S4） | 同上 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S3 | 第 4 步：淨差為空 → 通過；PR② 只加 `images.*`、改 tag → 通過；pin 上改 hardening、gateway → 通過 | RS（T-S4） | v4：PR② 之後每次拒簽 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S4 | 第 4 步：上一版那一組（整組雜湊＋`ots_source_commit`）→ 通過；同名而整組不同 → 直接拒簽；同位元組、另一個 commit 或 run → 拒簽 | RS（T-S6 a、c） | v7：(c) 放行、R1 的 OTS 段收成一行 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S5 | 第 4 步：降版的身分 = 那一組第一次被簽的紀錄（整組）；旗標記進紀錄 | RS（T-S6 b） | v7：放行 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S6 | 第 5 步：lint 跑在 `commit` 那一版；S' 不重跑 | RS（T-S1）；S'：pin 上 lint 規則變嚴 → 仍通過 | 只 lint pin 那版 → 簽得過 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S7 | 第 6 步：`tools.lock`（commit）= `engine=` = `dockerd.control` | RS（T-S4）：`engine=` 和 rootfs 相同、`tools.lock` 別版 → 拒簽；`dockerd.control` 不存在 → 拒簽 | v4：簽得過 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S8 | 第 7 步：`ots/<set>/` 的 `images.sha256`、`images.tags` 相同；每份 SBOM 驗證明；SBOM `(name, tar-sha256)` = `images.sha256` 一一對應 | RS（T-S4） | 兩份 SBOM 同內容、少一個 tar 的 → v7 通過 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S9 | 第 8、11 步：rootfs IMAGE = `images.tags`；一致性重做 | RS | — | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S10 | 第 9 步：比**整組**、含這一次；讀擁有者的 log，不讀 records | RS（T-S3）：刪掉 records 較早的一行 → 仍拒簽 | v6：刪一行 → 簽得過 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS；刪一行今天已被 B 組的「log 與 records 必須一致」擋下，所以這一臂在 PR③ 之前就過，不算 PR③ 的負對照；「log 裡同名不同組」那一臂 PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S11 | 第 10 步：每版都跑（不依賴 `payload-images/`）；上一版來源（log 有雜湊而檔缺 → 拒簽）；`k` 變小 → 「降版」；回到 legacy → 「退回 WSL 建的舊映像」 | RS（T-S3、T-S5） | v5：沒有 `payload-images/` 時跳過 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S12 | `file_at` 先 `cat-file -s`；上限 | RS：`tools.lock` 100 MB → 拒簽 | 今天：整個讀進記憶體 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S13 | 舊紀錄沒有新鍵 → `.get`，缺＝`none` | RS（T-S5、T-S2） | 直接取鍵 → KeyError | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S14 | R1 兩段 `--full-history`；第一段起點 = 那一組第一次被簽的 `ots_source_commit`；找不到 → 完整歷史；同 set 兩個 `ots_source_commit` → 拒簽；第三段三種標記 | RS（T-S2）：每一臂各自的負對照（拿掉 `--full-history` → 旁支 commit 不見；拿掉標記 → 印錯） | v5：第一組時 0 行 | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S15 | `record()`：`ots.manifest` 每版；四個清單檔、SBOM（鍵 `ots/<set>/sbom-<tar>.cdx.json`）、七份證明；新欄位 | RS | — | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S16 | 合併順序：PR③ 之前的 `release_sign.py` 對帶 `payload-images/` 的 rootfs 簽得過（證明 PR② 要在 PR③ 之後） | RS（T-S5） | — | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OS `tests/405/ots-sign-405.py`；PR③ 之前 FAIL，`tests/405/ots-sign-405.pre-pr3-df340244.txt`） |
| S17 | 述詞參數化後 R2–R6 的結果不變；`--lint-workflows` 入口輸出不變 | RS、OL（T-O4） | — | 已寫＋通過（PR③ #603，WSL 2026-12-21：OS 49/49、OL sign 68/68、一致性 sign 19/19）；OL `OL_IMPL=sign` 用同一張案例表跑簽章工具那份：PR③ 之前 0/68，CI 那份 68/0，`tests/405/ots-sign-impl.pre-pr3-df340244.txt`；R2–R6 不變由既有 RS 92/92 擔保） |

**PR③ 安全審查（2026-12-21）**：一項 MEDIUM——簽章時的 lint 只讀 `scripts/ci/ots-build/` 最上層，子目錄的腳本被略過（CI 那份會拒絕子目錄）。先加 OS `_nested`（實作 `1362ba06` 上簽得過 = FAIL），改成子目錄一律算發現（第 5 步拒簽）。另記一條信心 5 的設計註記（不算發現）：log 由 records 補回的行，其 `ots_*` 欄位沒有綁在 S 上；只有在本機 log 少了真的一版、又被 Batman-P 寫者改那一行時才用得上，留在 #405 清單。

**PR③ 的測試（2026-12-20，疊在 Batman #601 `df340244` 上寫）**：OS 固定的字（設計只給規則）：拒簽一律 `REFUSE R11: OTS step <n>: …`（4a 寫 `OTS step 4a`）；旗標 `--allow-ots-image-change`、`--allow-ots-set-downgrade`；R1 三段的標題與三種標記見 `tests/405/ots-sign-405.py` 檔頭。設計寫的 `record()`、行號是 B 組改寫前的工具；B 組之後對應 `bundle()`（寫 `pending/<v>/records/`）與 `complete_one()`，結構不變（實作細節）。設計的 T-S3「刪掉 records 較早的一行 → 仍拒簽」今天已被 B 組的「log 與 records 必須一致」擋下，所以那一臂不是 PR③ 的負對照（照實記在 S10）。

## 6. 發布、PR 檢查、CVE 報告（設計 §4.2、§4.2a、§4.5a）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| P1 | 發布：驗證明（含 SBOM 與一一對應）、5xx 停、切段、release = set、同名不同位元組拒絕、只刪未完成的 asset、不寫 repo 內容 | PB（T-P1）`tests/405/ots-publish-405.py` | — | ✅ 29/29（WSL 2026-12-20，修正後）；第一次真跑停在 `gh run view` 的 `Unknown JSON field: "path"`（假 gh 沒照真 gh 拒絕未知欄位），改用 `workflowDatabaseId` 對 `gh workflow list` 取路徑，假 gh 改成依 gh 2.108.0 的欄位清單拒絕未知欄位；新測試在 main `faf8f838` 上 10/29（`ots-publish-405.main-faf8f838.txt`）；main `43adff82` 上 0/25（`ots-publish-405.main-43adff82.txt`；後加的 gh 版本、跳脫字元兩案在加固前的 `b3dd0839` 上失敗） |
| P2 | 發布 token 的實際範圍 | 真帳號（T-K1）：dispatch、推 Batman → 403；推 Batman-P main → 照實記 | 擁有者完整權限的 `gh` → 可以 | ✅ 2026-12-20（#405 留言 7880484957）：token 只選 Batman-P、Contents 讀寫（fine-grained 的權限套到所有選進的 repo，設計原寫的「Batman actions:read」會連帶給 Batman 寫入，所以不選）；讀 Batman 靠公開唯讀；Batman 上 dispatch、建 ref、建 release 都 403；Batman-P 寫內容：權限上可以、未實際寫 |
| Q1 | PR 檢查：輸入變了 → 提醒（不是紅）；`set` 沒換 → 提醒；`images.*` 不符 → 紅；一致性不符 → 紅 | CI（T-Q1） | 今天沒有這個檢查 | 實作通過（QC 14/14，WSL 2026-12-19）；main 負對照 `tests/405/ots-check-405.main-cf030c8e.txt`。**2026-12-20 修正**（#598 第一次真跑紅：`gh run view` 沒有 `path` 欄位；artifact 名稱是 `ots-images`，不是 `ots-images-<run>-a<attempt>`）：假 gh 改成依 gh 2.108.0 拒絕未知欄位、只認真名稱；QC 15/15，新測試在 main `c873662b` 上 8/15（`ots-check-405.main-c873662b.txt`） |
| B1 | `cve-collect`：`SET` 正則；以 set 去重；`ots-images.sha256` 先對紀錄；SBOM 雜湊對紀錄；一一對應；未簽的 set 不掃；`SPARSE` self-check；沒有 `ots_set` = none；WSL 組三個 `field/` 資料夾 | CV（T-B1） | 今天的 `cve-collect.py` 不讀 `ots/` | 已寫＋通過（Batman-P #52，分支 `test/108-cve-collect` `a81f3d9`：`tests/test-cve-collect.py` 15 例新案；讀者之前 52/38，`tests/test-cve-collect.t-b1-pre.txt`；之後 90/90，WSL 2026-12-21；Batman-P 沒有跑這支測試的 CI） |

## 7. 燒卡與 `--card-only`（設計 §4.3、§4.4）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| D1 | 只在 S 驗過時；`REPAIR_P1`、`P6_PAYLOAD` 拒絕；清單有上限、格式 | CD（T-C1） | 今天不收 `P6_IMAGES` | 實作通過（CD 33/33，WSL 2026-12-19）；main 負對照 `tests/405/card-ots-405.main-cf030c8e.txt` |
| D2 | 以使用者身分讀、root 只收標準輸出；硬連結、FIFO、`SUDO_USER=root`、gzip 炸彈、怪檔名 | CD（T-C3，真的非 root 帳號） | root 直接 `cp` 的變體 → 硬連結內容進副本 | 實作通過（CD 33/33，WSL 2026-12-19）；main 負對照 `tests/405/card-ots-405.main-cf030c8e.txt` |
| D3 | 比對：tar 集合與雜湊、`RepoTags` = IMAGE 集合 | CD（T-C1） | — | 實作通過（CD 33/33，WSL 2026-12-19）；main 負對照 `tests/405/card-ots-405.main-cf030c8e.txt` |
| D4 | p6 大小規則、放入後量 `df`、28672 MiB 上限 | CD（T-C5）、WSL（T-C6）、CI（T-O6） | 只算 tar 的規則 → ENOSPC | 實作通過（CD 33/33，WSL 2026-12-19）；main 負對照 `tests/405/card-ots-405.main-cf030c8e.txt` |
| D5 | `$TMP` 開頭 I＋2 GiB、邊寫邊查 | CD（T-C4） | v6：要求 6×I | 實作通過（CD 33/33，WSL 2026-12-19）；main 負對照 `tests/405/card-ots-405.main-cf030c8e.txt` |
| D6 | 寫入 p6 的內容、模式、擁有者；`-m 0` | CD（T-C2） | 今天 p6 空 | 實作通過（CD 33/33，WSL 2026-12-19）；main 負對照 `tests/405/card-ots-405.main-cf030c8e.txt` |
| D7 | 中斷：TERM、INT、HUP、PIPE 收乾淨；SIGKILL 留下的 loop 照實記 | CD（T-C4） | 今天沒有 TERM trap | 實作通過（CD 33/33，WSL 2026-12-19）；main 負對照 `tests/405/card-ots-405.main-cf030c8e.txt` |
| D8 | bench：畸形清單、超大 `manifest.json` → 拒絕，root 沒寫出任何東西 | CD（T-C7） | — | 實作通過（CD 33/33，WSL 2026-12-19）；main 負對照 `tests/405/card-ots-405.main-cf030c8e.txt` |
| D9 | `--card-only` Pi 4 傳新變數；缺 `EEPROM` 拒絕；`bcm2710`＋`P6_IMAGES` 拒絕；新格式不變式 | firmware（T-F1、T-F2） | 今天 Pi 4 傳 `ROOTFS` | 已寫＋通過（firmware#62 `scripts/test-build-board-card.sh`：之前 0/6，之後 26/26，放行 `ROOTFS` 的變異 25/1；新格式不變式的檢查工具 Batman #604 `tests/405/card-invariants-405.sh`：`gpt-card-405.sh` 之前 4/2、之後 6/0，`card-405.sh` 對 card405 做的映像那一例在 CI 跑；**仍欠**：建好的樹上真的以 root 跑一次 `--card-only`） |

## 8. 節點（決定 4：不改）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| N1 | 節點一行不改；OTS 不健康 → 試用不提交 → 退版，原因在 `autocommit.log` | 既有測試；T-A1：換組後試用不健康（guardian 測試座 → 真 drift.json → `autocommit-dry.sh`） | 把 tag 改回已載入的 → 健康 | 待寫 |
| N2 | 預載卡、未認領：正式 rom 由 ota-gate 拒絕（`node/maint.go:276-278`）；bench `NO_MAINT` 或試用中掉出 `valid` → `docker engine not live` → 退版 | 不在本版：既有行為，決定 4 列殘餘；T-R1 的變體照實記 | — | 不在本版 |
| N3 | OS／OTS 耦合 | 不在本版：決定 4，之後另一版解 | — | 不在本版 |

## 9. 真機

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| R1 | 出貨韌體做卡、認領後三個映像載入、OTS 有回應、gateway 不 `exit 2`、每個 tar 秒數與 `df` 峰值；載入中斷電一次；第二次開機不再載入 | R（T-R1，45d7） | 今天的新格式卡沒有 OTS | 待寫 |
