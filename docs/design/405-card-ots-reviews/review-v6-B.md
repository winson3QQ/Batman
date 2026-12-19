# #405 A 組設計 v6（`405-card-ots-design-v6.md`）審查：第六輪，審查者 B

日期：2026-12-19。只讀；沒有改任何 repo、沒有 commit、沒有碰任何裝置或網路服務。本輪沒有連網：GitHub Actions 的行為（artifact、runtime token）靠 repo 裡現有的 workflow 與已知文件，標 ⚠️ 的要在實作時確認。
- Batman `design/405-card-ots` @ `f690ad14`（v6 commit）。
- firmware main @ `e9a4d15`（`scripts/build-board.sh`、`include/package.mk`、`feeds.conf.default`）。
- Batman-P #108 分支 `test/108-cve-collect` @ `699811f`。

本輪重點：供應鏈與 CI（job 拆分、artifact ID、權限、runner、cache、action、BuildKit、lint）、R11 第 1–10 步、`record()`、發布腳本與 token、`cve-collect` 讀者、編譯時一致性檢查當信任邊界。整份設計都讀過。擁有者的決定 1–4 不重新爭論；節點不改造成的退版不列為發現（決定 4）。

## 判定：REJECT（3 條 design MAJOR、1 條 implementation-detail MAJOR；全部在擁有者的結構內）

v6 把第五輪我提的三條 MAJOR 的主體都修好了：
- tag 改在 PR② 換，第 10 步不再依賴 `payload-images/`；
- 讀者測試搬到自己的 job，attest 用 artifact ID 下載；
- R1 的起點與第 9 步改讀擁有者的 log。

剩下的問題在 v6 新寫的段落裡：
- **MAJOR-1**：一致性檢查第 2 條要求 `images.source` 的 `set` 等於 `deploy/ots/image/set`。第二組以後的每一次升級，從換 `set` 的 PR 合併到 PR②' 合併為止，**每一次韌體編譯都失敗、每一個 PR 檢查都紅**。這和 flow 圖說的「WARNING only (no deadlock)」互相矛盾，§11 也沒有這一列。
- **MAJOR-2**：下限可以被繞過，方法是下限裡的**符號連結**，以及 build job 讀下限外的**資料**。build job 拿到的是整個 repo，`git diff -- <下限>` 看不到符號連結的目標檔。
- **MAJOR-3**：**SBOM 沒有證明**。reader-test 執行的是下限外的程式，而 artifact 的上傳權不受 `permissions: {}` 限制。發布腳本又是用 run 和名稱下載。結果 reader-test、發布 token 都能把 OTS 的 CVE 報告弄瞎。
- **MAJOR-4（implementation detail）**：OpenWrt 的增量編譯不會因為 `deploy/ots/` 改了就重建 `batman-payload-ots`。擁有者平常的編譯路上，一致性檢查根本不會跑；R11 第 4 步接著用誤導的訊息拒簽，可能讓擁有者白白燒掉一組 set。

---

## 讀過、核對過的

- 設計 v6 全文；`405-card-ots-flow.mmd:44-140`；`405-card-ots-prior-art.md:140-147`；我自己的 `review-v5-B.md`。
- `scripts/lib/release_sign.py`：
  - `:220-360`：`Ctx`、`file_at`、`rootfs_cat`、`read_jsonl`、`r1_start`；
  - `:362-404`：`ATT_PREDS`、`r2_r6_attestations`；
  - `:449-466`：`r8_feed`；
  - `:576-600`：`r11_eeprom` 的 `c.prev` 用法；
  - `:600-676`：`_code`、`_steps`、`lint_workflows`、`r11_workflows`；
  - `:699-860`：`r1_confirm`、`CHECKS`、`record()`、`parse`、`main`。
- `feed/batman-payload-host/Makefile` 全文；`scripts/check-payload-manifest.sh:1-80`。
- `feed/batman-provision/files/usr/bin/batman-autocommit`：`:236-255`、`:600-620`、`:660-715`。
- firmware：
  - `scripts/build-board.sh:95-200`、`:240-275`；
  - `include/package.mk:110-116`、`:150-158`；
  - `feeds.conf.default`。
- Batman-P：`scripts/cve-collect.py` 全文（312 行）；`.github/workflows/cve-report.yml` 全文。
- `.github/workflows/*.yml` 的 `permissions`／`upload-artifact`（grep）；`release-scan.yml:17`。
- 實際跑過：`git log --literal-pathspecs -1 -- deploy/ots` → `fatal: unrecognized argument: --literal-pathspecs`；`git --literal-pathspecs log …` → 正常。

## 先前技術（第 0 項）

- 有這一節。第五輪的兩列（Torizon／Yocto「在建置時擋」、SLSA Build L3／in-toto「產出步驟隔離」）也加了，標 ⚠️ 是照實寫。
- 沒有遇到專利文件；我也沒看到照某個特定專利方法做的部分。**先前技術方面沒有 MAJOR。**
- 補一句：MAJOR-2 的修法正好是 in-toto「materials 就是這一步看得到的全部」，以及 SLSA L3 hermetic 的精神。下限應該**靠構造成立**（只 checkout 下限），不是靠列舉。

---

## 發現

### MAJOR-1：design（生命週期、依賴元件在持續狀態裡的行為、內部矛盾）。第二組以後，從換 `set` 到 PR②' 之間，每次韌體編譯都失敗

**情境**
1. 第一組已綁進 main（狀態 B／S）：main 有 `images.*`，`images.source` 寫 `set=ots-1.7.13-s1`，`deploy/ots/image/set` 也是 `-s1`。
2. 要升級 OTS（或修 `deploy/ots/image/` 裡任何一個檔）。§4.1 規定：「改 `deploy/ots/image/` 任何一個檔的 PR，要把 `set` 改成新名稱」。所以這個 PR 把 `set` 改成 `-s2`，然後合併。build 要在 main dispatch，所以 `set` 必須先進 main（§4.0 第 3 步、§10 狀態 N）。
3. 從這一刻起，main 上 `images.source` 的 `set`（`-s1`）不等於 `deploy/ots/image/set`（`-s2`）。§4.4a 一致性檢查第 2 條：「`images.source` 的 `set` = `deploy/ots/image/set`。不符 → 失敗」。
4. 結果，在 dispatch、reader-test、attest、發布、擁有者 commit `ots/<set>/`、PR②' 合併之前（實際上是幾天）：
   - **每一次韌體編譯都失敗**，包括 bench build、DV 用的 build、緊急的 OS 安全修正；
   - **每一個 PR 的 PR 檢查都紅**，連換 `set` 的那個 PR 自己也紅；
   - 同一段時間，R11 第 4 步也拒簽任何越過換 `set` 那個 commit 的 pin。這一點 §8 有寫，但只寫「直到重建」；實際上要等到 PR②'。
5. 設計自己的說法和這裡衝突：
   - flow.mmd `:96` 寫「upgrade-OTS variant: PR changes deploy/ots/image/ and bumps set -> WARNING only (no deadlock)」；
   - §4.2a 第 1 點把「輸入有變但 `set` 沒變／images stale」定為**提醒**；
   - 可是同一個 PR 檢查的第 3 點跑一致性腳本，第 2 條在這裡會**紅**。
6. §11 只有「N、A、P（main 還是舊 tag、沒有 `images.*`）」這一列，也就是第一組的情況。第 k+1 組在 N／A／P 時，韌體建置、PR 檢查、簽章各做什麼，表裡沒有寫。照審查規則，持續狀態裡沒有依賴元件那一列，是 MAJOR。
7. §17 沒有告訴擁有者「升級 OTS 期間 main 不能出韌體」。擁有者在決定 4 說的是「不匹配要在建置時擋」，指的是**真的不匹配**：韌體要的 tag 和它帶的映像對不上。這裡 tag 與 `images.*` 其實一致，只是 `set` 檔先動了。

**證據**
- 設計 §4.4a 第 2 條；§4.1「set 與 tag」第 2 點；§4.2a 第 1、3 點；§11 第 1、2 列；§8「改 `deploy/ots/image/` 的 PR」那一列。
- `405-card-ots-flow.mmd:96`。

**修正**（在結構內）
1. 編譯時的一致性檢查**只檢查韌體會帶出去的東西**：
   - `ots.manifest` 的 IMAGE 集合 = `images.tags`；
   - 四個檔都在、格式對（第 3、4 條照舊）。

   拿掉第 2 條裡「`set` = `deploy/ots/image/set`」這一項。「images 比輸入舊」本來就是 R11 第 4 步的工作，PR 檢查第 1 點也已經會提醒。
2. §11 加一列「第 k+1 組的 N／A／P（main 有第 k 組的 `images.*`、`set` 已換）」：
   - 韌體編譯：成功，帶第 k 組；
   - PR 檢查：提醒；
   - R11：第 4 步拒簽任何越過換 `set` 那個 commit 的 pin；
   - 出口：PR②'，或把 firmware pin 留在換 `set` 之前的 Batman commit。

   §17 加一點：「OTS 升級期間（換 `set` 到 PR②'），越過換 `set` 的 Batman commit 不能簽；緊急 OS 修正要 pin 在換 `set` 之前」。
3. 改 flow.mmd `:96`。
4. 測試：
   - T-L2 加一列：`images.*` 是 `-s1`、`set` 是 `-s2`、IMAGE = `images.tags` → rc 0；
   - T-S4 加一列：同樣的 rootfs，pin 越過換 `set` 的 commit → 第 4 步拒簽，訊息寫明要 PR②'；
   - 負對照：照 v6 的第 2 條，(a) 那一列會非 0。

### MAJOR-2：design（安全、供應鏈；下限可被繞過）。符號連結與資料讀取能讓下限外的內容影響被證明的檔，R11 第 4 步與 R1 都看不到

**情境**（X22，或我們自己的失誤）
1. §15 第 2 點宣稱：「下限 = 產出被證明檔的 build job 執行的全部程式」。實際的檢查都是對**路徑**做的：
   - lint 讀 `git show <commit>:<path>`；
   - 第 4 步是 `git diff <commit> <pin> -- <下限>`；
   - R1 是 `git log -- <下限>`。

   可是 build job 用 `actions/checkout` 拿的是**整個 repo**。
2. **符號連結**：
   1. X22 在某個 commit（可以很早，也是一個單純的 PR）把 `scripts/ci/ots/fetch-pinned.sh`（或任何被 build job 呼叫、`import` 的檔）換成指向 `../../feed/x/helper.sh` 的符號連結。
   2. 這個 commit 會出現在 R1 的下限段，但 diff 只是一行路徑文字。lint 讀的是 blob 的內容，也就是那串路徑，裡面沒有 `source`、`curl` 這些字，所以 lint 通過。
   3. 之後在 commit X 改 `feed/x/helper.sh`（下限外），dispatch，再在 X+1 改回來。
   4. 結果：build job 執行的是 X 版的 helper；`git diff X pin -- <下限>` 是空的，因為連結本身沒變；R1 的下限段不會列出 X、X+1。這正好是第五輪 MAJOR-2 想關的那個「改、建、改回」，換了一條路。
   5. 同一招也能用在 `deploy/ots/image/` 裡被 `COPY` 的檔。BuildKit 對 context 裡指向 context 外的連結怎麼處理 ⚠️ 要確認；`.dockerignore` 也不擋連結。
3. **資料讀取**：
   - lint 只管 `source`、`.`、`import`、`exec` 的目標，不管腳本 `cat`、`open()` 下限外的檔。
   - 一個下限內的腳本，如果讀下限外的設定（例如從 `deploy/ots/profile.yaml` 取 tag，或讀 `deploy/ots/gateway/…` 的版本），也能被「改、建、改回」。
   - 這種依賴可能是**無心**寫出來的（我們自己的錯），而 R1 的人工審查不容易看出它的後果。
4. **gitlink**：下限裡如果出現 submodule（mode 160000），預設 checkout 不會拉它，但表示下限的內容另有來源。這一項只要規則禁止就好。

**證據**
- 設計 §4.1「輸入集合」、「工作流程規則」build job 那三點；§4.5 第 4、5 步；§15 第 2 點。
- `release_sign.py:264-271`：`file_at` 用 `git show`，對符號連結回傳的是目標路徑字串。
- `release_sign.py:648-656`：lint 是文字規則。
- 對照：Batman-P `cve-report.yml` 的 collect job（`:15-31`）已經用 `sparse-checkout` 加 self-check 把可見的檔案限縮成固定清單（`cve-collect.py:33`、`:118-124`）。同一個專案已經有這個做法。

**修正**（在結構內，不加新的信任根）
1. build job 的 checkout 改成 `sparse-checkout`，清單**正好是 `OTS_INPUTS_FLOOR`**，`sparse-checkout-cone-mode: false`，`persist-credentials: false`。`lint_ots_images` 照 `cve-collect.py` self-check 的寫法，斷言這份清單等於下限常數。這樣「下限 = build job 看得到的全部」就是**靠構造**成立：指向下限外的連結會變成懸空，讀下限外的檔會找不到而失敗。
2. R11 第 5 步加一項：`git ls-tree -r <commit> -- <下限>`，每一個項目的 mode 必須是 `100644` 或 `100755`。符號連結（120000）或 gitlink（160000）→ 拒簽。build job 開頭也斷言 `find <下限> -type l` 是空的。
3. §15 第 2 點改寫成「下限 = build job checkout 的全部（sparse），加上 40 hex 的 action，加上 runner 映像（R-a）」。
4. 測試：
   - T-S4 加一列：`scripts/ci/ots/x.sh` 是符號連結 → 拒簽；
   - T-O4 加一列：build job 沒有 sparse，或 sparse 清單 ≠ 下限 → lint 失敗；
   - 負對照：v6 的規則下，連結到 `feed/` 的腳本可以「改、建、改回」，而 R11 第 4 步是空 diff。

### MAJOR-3：design（安全，SBOM／CVE 報告這條讀者鏈的完整性）。SBOM 沒有證明；reader-test、發布 token 都能換掉它

**情境**
1. §4.1 只對「三個 tar 與四個清單檔」做證明。SBOM 是 build job 上傳的**另一個 artifact**，沒有任何證明。
2. reader-test 照設計可以執行下限外的程式（`feed/…`、`tests/…`、`apt-get` 裝的 busybox）。它的 `permissions: {}` 只限制 `GITHUB_TOKEN`；artifact 的上傳走 runner 的 runtime token，不受這個限制。同一個專案就有實例：`cve-report.yml` 的 scan job 是 `permissions: {}`，照樣 `upload-artifact`（`cve-report.yml:47`、`:87-92`）。
   - 用 `upload-artifact` 的 `overwrite: true`，reader-test 可以刪掉 build 的 SBOM artifact，再上傳一份同名的（⚠️ 刪除走 runtime token，實作時確認）。
   - attest 用 artifact ID 下載 images，所以 images 換不了。這部分 v6 修對了。
3. 發布腳本 §4.2 第 1 步是 `gh run download <run>`，也就是**依名稱**取全部 artifact。它對 tar 與四個清單檔驗證明，對 SBOM **什麼都不驗**，然後交給擁有者 commit 到 `ots/<set>/`。
4. 下游的讀者：
   - `cve-collect` 只檢查 SBOM 的 `batman:tar-sha256` 屬性等於 `images.sha256` 那一行（§4.5a）。這個屬性是 SBOM 自己寫的；tar 的雜湊又是公開的（PR② 進了公開 repo）。
   - 所以一份「0 個有漏洞元件」、屬性正確的假 SBOM 能通過。`check_sbom` 只要求 `components` 非空（`cve-collect.py:188-200`）。
5. 發布 token 持有人（`contents: write` 整個 Batman-P）也能直接改 `ots/<set>/sbom-*.cdx.json`。R11 第 7 步只比 `images.sha256`、`images.tags`，`record()` 也沒有記 SBOM 的雜湊。
   - 韌體自己的 SBOM 至少有 C12（紀錄的 `sha256` 對檔案，`cve-collect.py:240-252`），OTS 的 SBOM 連這一層都沒有。
6. 結果：OTS 的 CVE 報告可以被 X22、發布 token、或 reader-test 裡任何被攻破的依賴（apt 映像站、被改的測試）悄悄弄瞎。v6 的 job 拆分本來是為了「下限外的程式碰不到被證明的檔」，但 SBOM 不在被證明的範圍裡。SBOM 是 #73 第 4 關與 §2「沒有 SBOM 可對 CVE」要的東西。

**證據**
- 設計 §4.1 attest job 那三點、build job 第 6、7 步；§4.2 第 1、4 步；§4.5 第 7 步、`record()`；§4.5a；§5「SBOM artifact」那一列（讀者只寫發布腳本）。
- `cve-report.yml:47`、`:87-92`：`permissions: {}` 的 job 上傳 artifact。
- `cve-collect.py:188-200`、`:236-252`。

**修正**（在結構內，用既有機制）
1. build job 的 job 輸出同時給兩個 artifact ID。attest job 用 ID 下載兩個，對三份 SBOM 也做 build provenance。
2. 發布腳本用 build job 的 artifact ID 下載，不用名稱；SBOM 也跑 `gh attestation verify`，條件和 tar 一樣。
3. R11 第 7 步加一項：`ots/<set>/sbom-*.cdx.json` 每一份都 `gh attestation verify`（同一個 commit、workflow、run），而且 `batman:tar-sha256` 等於 `images.sha256` 的那一行。`record()` 把它們的雜湊寫進 `sha256`，log 也有同一份。`cve-collect` 照 C12 的規則，先對紀錄的雜湊再用。
4. §15 加一條：「發布 token 與 reader-test 能動的東西」，並列出殘餘。
5. 測試：
   - T-P1 加一列：SBOM 沒有證明，或被換過 → 停；
   - T-S4 加一列：`ots/<set>/` 的 SBOM 被換 → 拒簽；
   - T-B1 加一列：SBOM 的雜湊 ≠ 紀錄 → 紅；
   - 負對照：照 v6，換掉的 SBOM 一路綠。

### MAJOR-4：implementation detail（照設計做出來的步驟和 OpenWrt 的實際行為不符）。增量編譯不會重建 `batman-payload-ots`，編譯時的檢查不跑；R11 接著給出誤導的拒簽

**情境**
1. OpenWrt 判斷一個 package 要不要重建，只看 package 自己目錄的雜湊與 mtime，外加 `PKG_FILE_DEPENDS`：
   - `include/package.mk:114`：`STAMP_PREPARED` 的名稱帶 `find_md5 ${CURDIR} $(PKG_FILE_DEPENDS)`；
   - `:156`：`rdep ${CURDIR} $(PKG_FILE_DEPENDS)`。

   `batman-payload-ots` 讀的是 `../../deploy/ots/`，不在它自己的目錄裡（`Makefile:156-157` 的註解寫得很清楚）。
2. firmware 的 build 是增量的：`build-board.sh:164-191` 只對 Go package 與 wbox 做 `clean`；`openmanet_setup.sh -i` 不重設 `feeds/batman`（`:126-128` 的註解）。專案在 #252 已經被同一類的問題咬過一次（`:165-167`：「OpenWrt's rebuild check hashes only a package's own directory」）。
3. 第一個 PR② 有改 `feed/batman-payload-host/Makefile`，所以 package 會重建。之後的每一個 PR②'（換 `images.*` 和 tag）都**不會**動到 package 目錄，firmware 改 pin 後在擁有者的 WSL 樹裡增量編譯時：
   - `Package/batman-payload-ots/install` 不會再跑。**一致性檢查不跑**，rootfs 帶的是**上一組**的 `ots.manifest` 與 `images.*`。兩者彼此一致，所以出貨的東西本身沒有不匹配。
   - R11 第 4 步：`images.source` 的 commit（上一組）到 pin 之間，下限有變 → 拒簽，訊息是「映像組比輸入舊：改 `set`、重建」。**這個訊息是錯的**：映像組已經建好、也已經在 PR②' 裡，真正的原因是 package 沒重建。擁有者照訊息去做，會白白換掉一組 set，而且每換一組都要重做卡（§17 第 2 點）。
4. 既有的同類問題：今天只改 `deploy/ots/` 執行設定的 pin，增量編譯也會帶出舊的 golden 設定。這不是 v6 造成的，但 v6 的「編譯時擋」與 T-L2 的「真的跑一次韌體建置」都建立在「`deploy/ots` 一改就會重跑 install」這個假設上，而這個假設不成立。照實作做 T-L2(d)，在一個已經編過的樹裡會**編得過**；在乾淨的樹裡才會失敗。
5. §14 的「Makefile 的 install 可以跑檢查、失敗就停編譯」只證明了 recipe 是 shell，沒有證明它在擁有者的編譯路上**會被執行**。

**證據**
- firmware `include/package.mk:114`、`:156`；`scripts/build-board.sh:164-191`、`:126-128`。
- `feed/batman-payload-host/Makefile:151-185`（沒有 `PKG_FILE_DEPENDS`）。
- 設計 §4.4a、§14 第 12 列、T-L2。

**修正**（一個條件）
1. `batman-payload-host` 的 Makefile 加 `PKG_FILE_DEPENDS:=$(CURDIR)/../../deploy/ots $(CURDIR)/../../scripts/ci/ots/ots-images-consistent.sh`（或 build-board 在 Batman pin 改了時 `make package/batman-payload-host/clean`）。
2. §14 那一列改成「增量編譯會重跑」，並附證據。
3. T-L2 加一列：在已經編過的樹裡只改 `deploy/ots/ots.manifest` 的 tag → 編譯停在 `batman-payload-ots`。負對照：沒有 `PKG_FILE_DEPENDS` 時編得過，rootfs 是舊的 `ots.manifest`。
4. R11 第 4 步的訊息加一個分辨：pin 上的 `deploy/ots/images.source` 和 rootfs 的不同 → 「韌體不是從 pin 建的（package 沒重建）」，不是「改 `set`」。

---

### MINOR

**m1：implementation detail。R1 的 `git log --literal-pathspecs <commit> -- <下限>` 是錯的指令**
- `--literal-pathspecs` 是 git 的頂層選項。實際跑 `git log --literal-pathspecs -1 -- deploy/ots` 得到 `fatal: unrecognized argument: --literal-pathspecs`；`git --literal-pathspecs log …` 才對。
- §4.5 第 4 步的寫法是對的；R1 兩段與 flow.mmd `:128` 要照這個寫法改。也可以設 `GIT_LITERAL_PATHSPECS=1`，讓 `git()` 的每次呼叫都是字面比對。
- 測試：T-S2 用真的 git 跑，不要用假的。

**m2：design（契約）。第 10 步的後備路徑可以被強迫走到**
- 規則是：「上一版沒有 `releases/<prev>/ots.manifest` → `c.prev["feed"]` 的 `deploy/ots/ots.manifest`」。發布 token 刪掉這個檔，就能讓 R11 改走後備路徑。後備讀的是原始碼，不是上一版 rootfs 實際帶的檔。MAJOR-4 的增量編譯讓兩者可能不同。
- 修正：只有當 log 裡 `c.prev` 那一筆**沒有** `ots.manifest` 的雜湊（PR③ 之前簽的）才准走後備；有雜湊而檔不在 → 拒簽。
- T-S3 加一列。

**m3：design（R11 沒有覆蓋編譯檢查的第 3、4 條）**
- 編譯檢查由 pin 上的 Makefile 呼叫，而 Makefile 在下限外。X22 或我們自己的錯，可以讓 Makefile 不呼叫檢查、也不裝 `images.*`。
- 這時 R11 的 (B) 整段跳過，紀錄寫 `ots: none`。如果 tag 和上一版一樣是 `-s1`，第 10 步也通過。
- 後果是失敗安全的：card405 拒絕 `P6_IMAGES`。但這一版的綁定悄悄消失，而 §4.5 宣稱「R11 是唯一核對點」。
- 修正：R11 (A) 加一條，等於編譯檢查第 3、4 條：rootfs `ots.manifest` 有 `-s<k>` 的 tag 而沒有 `payload-images/`，或者只有一部分 → 拒簽。
- T-S5 加一列。

**m4：design（讀者契約，`cve-collect`）。`field/ots-wsl-<sha12>/` 會讓現有的 field 讀者變紅**
- `cve-collect.py:265` 要求 field 資料夾名稱符合 `VER`（數字開頭，`:31`），`ots-wsl` 不合，結果是紅的 `folder name not <version>-<sha12>`。
- `record.json` 也要求 `payload_sha256[:12]` 等於資料夾名的 sha12（`:270`），可是一組三個 tar 沒有單一的 payload 雜湊。
- §4.5a 最後一點要寫明 field 讀者怎麼改：例如 `field/` 下另開 `ots-*` 的規則，用 `SET` 或 `ots-wsl-<sha12>`，`payload_sha256` 改成 `images.sha256` 的雜湊。T-B1 加一列。

**m5：design（契約）。「沒有 `ots_set` 的紀錄＝`none`」永遠成立，等於讓 token 能把 OTS 從報告裡拿掉**
- 發布 token 能改 `sign-records.jsonl`。把某幾行的 `ots_set` 拿掉，那幾版就不掃 OTS；如果某個 set 只被這幾行引用，它就整個消失。
- 韌體 SBOM 有「2.2 以後沒有就紅」的規則（`cve-collect.py:243`），OTS 沒有對應的規則。
- 修正：PR③ 之後簽的版本（`record()` 一定寫 `ots_set`，`none` 也寫出來）缺這個鍵 → 紅；只有之前的版本才當 `none`。T-B1 加一列。

**m6：design（殘餘照實寫）。發布 token 的範圍包含 CVE 報告的讀者程式**
- fine-grained token 的 `contents: write` 不能改 `.github/workflows/`（那要 `workflows` 權限），但能改 Batman-P 的 `scripts/cve-collect.py` 本身。改了之後，整份 #108 報告（韌體加 OTS）都能永遠是綠的。self-check 只檢查 workflow，而執行 self-check 的就是被改的那支腳本。
- §15 只寫了「R11 讀的檔都對 log 的雜湊」，沒有列 CVE 報告這條鏈。§4.2 說 token 的用途是讓「token 檔單獨外洩」時的範圍變小，可是單獨外洩就足以做到上面這件事。
- 修正：§15、§16 照實列出，交給擁有者決定，選項例如：Batman-P 設 ruleset 鎖住 `main`（擁有者自己也走 PR）、或 release 改放另一個私有 repo。後者會改動 12-18 的決定，所以只能由擁有者選。T-K1 加一列「token 推 `scripts/cve-collect.py`」，照實記結果。

**m7：design（lint 的規則還有洞）**

`lint_ots_images` 要加的規則：
- 不准 `${{ vars.* }}`、`${{ secrets.* }}`。repo 的 variables 不是 commit，改了不會出現在 R1，也不會出現在第 4 步。
- attest job 的任何輸入都不准用 `needs.reader-test.outputs.*`。例如 `subject-digest: ${{ needs.reader-test.outputs.x }}` 就能讓 attest 簽一個任意的雜湊。`subject-path` 要固定在下載目錄。
- 不准 `--build-arg BUILDKIT_SYNTAX`、`BUILDKIT_*`、`BUILDX_*` 這類環境變數；它們能讓內建的前端改去拉一個沒釘的 frontend。
- `attest-build-provenance` 是 composite action，裡面又呼叫別的 action。lint 只看得到第一層，所以在 §15 的信任清單裡寫明，這一層靠 40 hex 釘住的那一版內容。

T-O4 各加一列。

**m8：implementation detail。R1 第二段「第 4 步保證是空的」不對**
- 第 4 步保證的是 `commit` 到 pin 的**淨 diff** 是空的，不是沒有 commit。「改了又改回」的那兩個 commit 會出現在第二段，而這正是擁有者該注意的訊號。
- 修正：改寫這句。第二段不是空的時候，加粗印出來。兩段都用 `--full-history`，避免 merge 的 TREESAME 簡化把旁支藏起來。

**m9：design（擁有權、範圍）。把一致性腳本、PR 檢查、lint 的 CI 拷貝放在 `scripts/ci/ots/`，等於修它們就要換組**
- `scripts/ci/ots/` 在下限裡。`ots-images-consistent.sh`、`check-ots-images.sh`、`lint-ots-images.py` 都不是 build job 會執行的程式，可是改它們任何一行，R11 第 4 步就要求換 `set` 並重建。結果是新 tag，照 §17 第 2 點，現場的卡要重做。
- 例如修 MAJOR-1 的那種腳本錯誤，就會讓整個現場重做卡。
- 修正：下限只放 build job 真的會執行的檔（`fetch-pinned.sh`、`ots_sbom.py`、build 用的腳本）；其他的搬到 `scripts/ots/`。它們本來就不是綁定：綁定在 R11 第 8 步，以及 m3 的那一條。

**m10：design（宣稱的範圍）。reader-test 的斷言不在下限裡**
- T-O5（OTS 版本字串）與 T-O6（`df` 峰值）是 attest 的前提。可是 reader-test 在下限外，X22 改弱它們不會出現在 R1 的 OTS 段。
- 這兩項是品質關卡，不是安全宣稱。§4.1 與 §15 要照實寫「reader-test 的結果不受下限保護」。card405 自己會算 P6_MIN，所以實際影響小。

**m11：implementation detail。`[ -f … ]` 有條件安裝沒有必要，而且和 `check-payload-manifest.sh` §3 打架**
- PR② 是同一個 PR 同時加檔和加 Makefile 那幾行，所以「檔還不存在」的情況不會發生。
- 有了條件，一個不小心刪掉 `images.*` 的 PR 會悄悄出一版沒有清單的韌體。
- `check-payload-manifest.sh:59-66` 的正則會抽出 `[ -f ] && $(INSTALL_DATA) …` 那一行的來源，在檔不在時報 FAIL，和設計想要的行為相反。
- 修正：無條件安裝（檔不在 → 編譯失敗），讓 §3 照舊運作。T-L1 照這個改。

**m12：design（PR③ 之前的空窗，規模小）**
- 一致性檢查第 3 條只禁止 `-s<k>`。PR① 到 PR③ 之間，如果照今天的 WSL 流程把 tag 改成另一個不帶 `-s` 的值（例如升 OTS 版本），編譯會過，簽章也沒有第 10 步。這是今天就有的行為，v6 沒有讓它變糟，但 decision 4 的「不匹配在建置時擋」在這段時間不成立。
- 修正：第 3 條改成「沒有 `images.*` → IMAGE 集合必須正好等於凍結的舊集合」，也就是 `1.7.13-arm64` 那三個。T-L2 加一列。

---

## 第五輪 B 的發現逐條核對

| 第五輪 | 結果 |
|---|---|
| MAJOR-1 PR① 換 tag、第 10 步不跑 | ✅ 修好：tag 改在 PR②（§4.1、§4.6）；第 10 步移到 (A)，只看 rootfs 有沒有 `ots.manifest`；後備從 `c.prev["feed"]` 讀；拿掉了「`ots: none` → 不比」；T-S5 有兩列。⚠️ 剩下：後備可被強迫走到（m2）；PR③ 之前的不帶 `-s` 換 tag（m12） |
| MAJOR-2 build job 執行下限外的程式 | ⚠️ 主體修好：三個 job、`permissions: {}`、attest 用 artifact ID（job 的 outputs 只有 build 寫得到，reader-test 換不了）；lint 加了規則。可是「下限 = build job 看得到的」還是靠列舉：符號連結、資料讀取（新 MAJOR-2）；SBOM 不在證明範圍，reader-test 能換（新 MAJOR-3）；attest 的輸入可以取 reader-test 的 outputs（m7） |
| MAJOR-3 第一組時 R1 是空的 | ✅ 修好：掃 `c.log` 找最近、而且是祖先的 `ots_source_commit`；找不到就列完整歷史；拿掉規則 2；T-S2 有這一列。⚠️ 指令寫錯（m1） |
| m1 第 9 步讀 records | ✅ 改成迭代 `c.log`；records 只拿來和 log 的雜湊比；T-S3 有「刪一行仍拒簽」 |
| m2 lint 晚於第一次建置 | ✅ dispatch 排在 PR③ 之後，PR① 帶 CI 拷貝。拷貝放的位置見 m9 |
| m3 BuildKit、Dockerfile 的拉取 | ✅ `docker` 驅動、三條 Dockerfile 規則、T-O1。剩 `BUILDKIT_SYNTAX`（m7） |
| m4 `engine=` 來自 build socket | ✅ §4.1、T-O2 |
| m5 `file_at` 上限、`--no-ext-diff` | ✅ `cat-file -s`、上限數字。剩符號連結的 blob（MAJOR-2 修正第 2 點），以及 `scripts/ci/ots/` 的檔案數上限 |
| m6 helper `arm` 時限 | ✅ 不再相關（決定 4） |
| m7 `cve-collect` 三個小洞 | ✅ 未簽的 set、去重、先對紀錄雜湊都寫了。新的讀者問題見 m4、m5 |
| m8 跑的不是 pin 那一版 | ✅ §15、§16 照實列，轉 B 組 |
| m9 `inputs.txt` | ✅ 拿掉 |

第五輪的修正沒有弄壞更早的修正：
- 第三輪 B-M1 的核心（證明給出實際的 commit、lint 跑在那個 commit）仍成立；
- 四個清單檔都有證明；
- dockerd 版本三者相等；
- 同名同位元組讀擁有者的 log。

決定 4 套用的情形：
- §4.7、§11、§16、§17 對退版的描述和程式碼一致：`autocommit.why` 在 `batman-autocommit:672`；`aclog "TRIAL-REVERTED … reason=…"` 在 `:247`；`otalog_k AC REVERT … why=` 在 `:250`；健康檢查的訊息 `payload <t>: drift not OK` 在 `:615`。
- 節點那幾個檔沒有任何新要求。v6 不再依賴節點的改動。

## 安全：逐個行為者（本輪重點）

- **X22（GitHub 帳號或權杖被盜）**：
  - 改下限內的檔，「改、建、改回」→ 第 4 步擋 ✅；
  - 改 `feed/`、`tests/` 給 reader-test 用 → 換不了被證明的檔 ✅；換得了 SBOM ❌（MAJOR-3）；
  - 用符號連結或資料讀取把下限外的內容帶進 build job ❌（MAJOR-2）；
  - 改 Makefile 不呼叫一致性檢查 → R11 第 8 步擋住「有清單」的情況；「沒清單、有 `-s<k>`」擋不住（m3）；
  - 用 repo variables 改 build ⚠️（m7）。
- **X9（擁有者電腦上的代理）**：能改 log、本機的 `release_sign.py`、`gh`。設計照實寫 S 擋不住 ✅（B-m8 已轉 B 組）。
- **發布 token 持有人**：
  - 改 `releases/`、紀錄 → R11 對 log 的雜湊 ✅；
  - 強迫第 10 步走後備（m2）；
  - 拿掉 `ots_set`（m5）；
  - 改 `ots/<set>/` 的 SBOM（MAJOR-3）；
  - 改 `cve-collect.py`（m6）；
  - 先建一個同名的 release、放垃圾 tar → 做卡時比對拒絕，只影響可用性 ✅。
- **CI 或上游被入侵**：
  - 釘選、40 hex、內建 BuildKit ✅；
  - composite action 的第二層（m7）；
  - R-a 照實列為殘餘 ✅。
- **我們自己的錯**：
  - 升級 OTS 時 main 編不出韌體（MAJOR-1）；
  - 增量編譯不重跑檢查，拒簽訊息誤導（MAJOR-4）；
  - 修 CI 腳本要換組（m9）；
  - R1 的指令錯（m1）。

## 追溯表要新增的列（總結）

- **MAJOR-1**：T-L2「`set` 先換、`images.*` 還是舊的 → rc 0」；T-S4「pin 越過換 `set` → 第 4 步拒簽，訊息寫明」。
- **MAJOR-2**：T-S4「下限裡有符號連結 → 拒簽」；T-O4「build job 沒有 sparse，或清單 ≠ 下限 → lint 失敗」；負對照「連結到 `feed/` 的腳本改、建、改回」。
- **MAJOR-3**：T-P1「SBOM 沒證明或被換 → 停」；T-S4「`ots/<set>/` 的 SBOM 被換 → 拒簽」；T-B1「SBOM 雜湊 ≠ 紀錄 → 紅」。
- **MAJOR-4**：T-L2「已編過的樹，只改 `deploy/ots` → 編譯停住」。
- **m1**：T-S2 用真的 git。**m2**：T-S3。**m3**：T-S5。**m4、m5**：T-B1。**m6**：T-K1。**m7**：T-O4。**m11**：T-L1。**m12**：T-L2。

## 停止規則：在不在擁有者的結構內

**全部在結構內。** 這些發現沒有一條顯示「結構 ①＋R11 簽章時驗證明＋決定 4（節點不改、建置時擋）」行不通：
- **MAJOR-1**：拿掉一致性檢查裡的一項比較，補 §11 一列、§17 一點。
- **MAJOR-2**：build job 改成 sparse checkout 只拿下限，R11 加一項 mode 檢查。專案在 `cve-report.yml` 已經這樣做過。
- **MAJOR-3**：SBOM 和 tar 一樣做證明、用 artifact ID 下載、R11 第 7 步驗。用的都是 v6 已經有的機制。
- **MAJOR-4**：OpenWrt 既有的 `PKG_FILE_DEPENDS`。

照擁有者的規則，有一件事要照實說：這是擁有者定結構後的**第三輪**（第 4、5、6 輪），同一個機制，也就是「被證明的那組映像到底受哪些輸入影響」，仍然有 design MAJOR（MAJOR-2、MAJOR-3）。依停止規則，作者不應該再自己改一版，而是先把共同點帶回擁有者。

**三輪的共同點**：每一輪都找到一條「下限或證明沒涵蓋到」的路：
- 第 4 輪：repo 清單決定範圍；
- 第 5 輪：讀者測試在同一個 job；
- 第 6 輪：符號連結、資料讀取、SBOM。

原因是範圍一直靠**列舉**定義：哪些路徑、哪些 job、哪些檔有證明。範圍不是靠**構造**定義的。

**重新查先前技術的結論**：in-toto 的 materials 與 SLSA L3 的 hermetic／isolated build 用的是同一個做法：
- 產出步驟**只看得到**它宣告的輸入（這裡就是 sparse checkout 下限）；
- 它的**每一個**輸出都有證明（這裡就是 SBOM 也要）。

照這個原則改，就不必再一條一條補，而且這仍然在擁有者的結構裡，不需要改信任根或節點。

建議帶給擁有者的選項：
- **(a)** 採用「下限靠構造成立」：build job 只 checkout 下限、禁止連結、所有輸出都有證明。改完後只審這幾處。
- **(b)** 擁有者接受目前列舉式的範圍，把 MAJOR-2、MAJOR-3 列為殘餘（X22 才做得到，R1 仍會顯示建立符號連結的那個 commit）。

MAJOR-1 與 MAJOR-4 是 v6 新加的編譯時檢查本身的問題，和上面那個機制無關，任何一個選項都要修。
