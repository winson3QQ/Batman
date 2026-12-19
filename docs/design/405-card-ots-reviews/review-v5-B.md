# #405 A 組設計 v5（`405-card-ots-design-v5.md`）審查：第五輪，審查者 B

日期：2026-12-19。只讀；沒有改任何 repo、沒有 commit、沒有碰任何裝置。本輪沒有連網（上游 moby `load.go` 沿用第四輪 2026-12-19 讀過的結果）。
- Batman 工作樹 `design/405-card-ots` @ `e4105826`（v5 commit）。
- Batman-P #108 分支 `test/108-cve-collect`（本機 clone @ `699811f`）。

本輪重點：供應鏈與 CI。整份設計都讀過；節點那段只抽查（`slot_lock`、helper 的 `arm` 時限）。

擁有者 12-18、12-19 的決定**不重新爭論**。下面每一條都在擁有者選的結構內就能修。

## 判定：REJECT（3 條 design MAJOR，都在結構內，都是小修）

v5 把第四輪我提的三條 MAJOR 的核心都修好了：
- 專用目錄、set 在建置前定，所以 R11 第 4 步在正常流程會過；
- 四個清單檔都有證明，dockerd 版本從 `tools.lock` 讀；
- 下限常數加上 literal pathspec。

剩下三個洞，都在 v5 新寫的那幾段裡：
- **MAJOR-1**：PR① 換了 tag，可是 R11 第 10 步（換集合要旗標）在這段時間**根本不會跑**。§4.6 告訴擁有者「要 `--allow-ots-image-change` 才簽得出」，這句話不成立。
- **MAJOR-2**：產出證明檔的**同一個 job** 會執行下限以外的程式碼（讀者測試跑 `feed/…/batman-ots-firstload` 與 `tests/prov-p2/…`）。結果「改、建、改回」可以繞過 R11 第 4 步，也繞過 R1 的 OTS 段。
- **MAJOR-3**：R1 第一段的起點規則 2（`c.prev["feed"]`）在**第一組 OTS 正常出貨**時會給出空清單，因為那時建置 commit 比上一版的 pin 舊。§15 依賴的「擁有者看得到每一個輸入 commit」在最需要它的那一次不成立。

---

## 讀過、核對過的

- 設計 v5 全文；`405-card-ots-flow.mmd`（grep L5、L9 的 R11 與結尾信念）；第四輪 `review-v4-B.md`。
- `scripts/lib/release_sign.py`：
  - `:1-140`；
  - `:220-420`（`Ctx`、`file_at`、`rootfs_cat`、`r1_start`、`ATT_PREDS`、`r2_r6_attestations`）；
  - `:590-852`（`lint_workflows`、`r1_confirm`、`CHECKS`、`record()`、`main`）。
- `scripts/release-sign.sh`（全文，7 行）。
- `deploy/ots/` 目錄列表、`Dockerfile`、`build-arm64.sh`、`ots.manifest:1-45`；`profile.yaml`（grep tag）；`scripts/ci` 不存在。
- `tests/prov-p2/firstload-gate-255.sh:1-40`；`.github/workflows/ci.yml:1-12`、`:420-450`。
- Batman-P：`scripts/cve-collect.py:25-40`、`:118-130`、`:185-300`；`.github/workflows/cve-report.yml` 全文。
- 節點抽查：
  - `batman-slot:112-128`（`slot_lock`）、`:800-846`；
  - `batman-autocommit:91-92`、`:222`、`:235`、`:693`；
  - `feed/batman-prov/src/node/update.go:42`、`node/updwork.go:690-715`；
  - `cmd/batman-provhelper/update.go:110-140`。

## 先前技術（第 0 項）

- 有這一節（§3），也加了第四輪的兩列：「目標名稱先定」（TUF、lockfile）、「核對範圍由簽的人定」（in-toto layout `expected_materials`）。
- 沒有遇到專利文件；我也沒看到照某個特定專利方法做的部分。
- **先前技術方面沒有 MAJOR。**
- 補充：MAJOR-2 的修法正好是 SLSA Build L3「build 與會碰產出的步驟隔離」、in-toto「每一步只有它宣告的 materials」的做法。可以在 §3 那一列加一句。

---

## 發現

### MAJOR-1：design（生命週期、合併順序、契約）。PR① 換 tag，但 R11 第 10 步在 PR①→PR② 之間不會跑，第一組出貨那一次也不會跑

**情境**
1. §4.6 第 2 點：「PR① 合併之後、第一組出貨之前，帶 OTS 的韌體都要 `--allow-ots-image-change` 才簽得出」。§17 第 2 點也這樣告訴擁有者。
2. 可是 R11-OTS 的開頭是「韌體裡沒有 `payload-images/opentakserver/`（還沒有第一組）→ **整段跳過**，紀錄寫 `ots: none`」（§4.5 開頭段）。PR①→PR② 之間的韌體正好沒有 `payload-images/`（PR② 才加），所以第 10 步不會執行。
3. 更早的時段：R11-OTS 在 PR③，PR③ 排在 B 組之後（§4.6 表第 4 列）。PR① 合併到 PR③ 合併之間，`release_sign.py` 裡**沒有**第 10 步；沒有這個旗標的 argparse 遇到 `--allow-ots-image-change` 會直接錯誤結束。
4. 第一組真的出貨那一次（PR② 之後的第一版）：上一版是 `ots: none`。第 10 步寫「上一版是 `ots: none` 或第一次發版 → 不比」。這一句和同一步的「上一版沒有這個檔 → 從 `c.prev["feed"]` 讀」互相矛盾：PR③ 之前簽的紀錄都沒有 `ots_set`，照 §4.5a 都算 `none`，所以 `c.prev["feed"]` 這條後備永遠用不到。
5. 結果有兩段時間沒有任何人工決定點：
   - B 組完成前，任何 pin 越過 PR① 的韌體；
   - 第一組出貨那一版。

   在這兩段時間裡，IMAGE 集合從 `batman/ots:1.7.13-arm64` 變成 `…-s1`，簽章照樣通過。現場 OTS 健康的節點，上膛時記 OK，試用時找不到新 tag 就 DRIFT，然後**每次 OTA 都退版**（§8 第 9 列、§11「OTA 換了映像組」列）。PR-N 救不了這種情況，因為上膛時 OTS 是健康的。
6. 擁有者在 §17 被告知「會有旗標擋住」，實際上不會。這正是第四輪 B-m1（空窗期）想防的同一類問題，只是換到了 PR①。

**證據**
- 設計 §4.5 開頭段與第 10 步（同一步裡兩條規則互相矛盾）；§4.6 表與第 2 點；§17 第 2 點；§4.5a「沒有 `ots_set` 的紀錄＝`none`」。
- `release_sign.py:801-818`：`parse()` 沒有這個旗標；`:337` 一帶的 `CHECKS` 也沒有 OTS 這一項。
- `deploy/ots/ots.manifest:20,31,38`、`profile.yaml:89,116,123`：今天的 tag 是 `1.7.13-arm64`。

**修正**（在結構內）
1. 第 10 步（IMAGE 集合和上一版比）**不依賴** `payload-images/` 是否存在：只要 rootfs 有 `payload-golden/opentakserver/ots.manifest` 就跑。上一版的來源依序取：
   - `releases/<prev>/ots.manifest`（先對 `c.prev` 的雜湊）；
   - 否則 `c.prev["feed"]` 那個 Batman commit 的 `deploy/ots/ots.manifest`；
   - 只有第一次發版（沒有 log）才不比。

   刪掉「`ots: none` → 不比」這一句。
2. 第 10 步不需要 `gh`，也不需要 B 組的 S-b，所以把它拆成一個小 PR，排在 **PR① 之前**合併。或者寫明「PR① 等 PR③」。兩種擇一，§4.6 改表。
3. T-S5 加兩列：
   - pin 越過 PR①、沒有 `payload-images/` → 沒給旗標就拒簽；
   - 上一版是 v5 之前簽的（沒有 `ots_set`）、這版是第一組 → 從 `c.prev["feed"]` 讀到 `1.7.13-arm64` → 沒給旗標就拒簽。

   負對照：照 v5 的文字，兩列都簽得過。

### MAJOR-2：design（安全、供應鏈、擁有權）。產出證明檔的建置 job 執行下限以外的程式碼，「改、建、改回」繞得過 R11 第 4 步與 R1 的 OTS 段

**情境**（X22，或我們自己的失誤）
1. §4.1「建置 job」第 7 步把讀者測試放在**同一個 job** 裡，在 artifact 上傳**之前**執行。測試內容是：「firstload 的載入段：照 `tests/prov-p2/firstload-gate-255.sh:18-19` 抽出、在 `busybox sh` 下跑」。
2. `firstload-gate-255.sh:9,18-19` 對 `feed/batman-payload-host/files/etc/init.d/batman-ots-firstload` 做 `sed`，然後在 shell 裡執行它。這兩個檔都**不在** `OTS_INPUTS_FLOOR`（`deploy/ots/image`、`ots-images.yml`、`scripts/ci/ots`）裡。
3. 這個 job 在 runner 上有 root（要起 dockerd、loop 掛 ext4），也能寫 `images/`。所以 X22 可以這樣做：
   1. 在 commit X 改 `batman-ots-firstload`（或 `firstload-gate-255.sh`），讓它在跑測試時換掉一個 tar，並重算 `images.sha256`／`.tags`／`.size`；
   2. dispatch；
   3. 在 X+1 改回來。
4. 結果：
   - attest job 證明的是被換過的檔；
   - R11 第 2 步通過，因為證明是真的，commit 也是 X；
   - 第 4 步 `git diff X pin -- <下限>` 是空的，因為改動不在下限裡；
   - R1 的 OTS 第一段只列「動到輸入集合的 commit」，所以**不會列出**這兩個 commit。它們只會混在一般的 Batman 清單裡，而那份清單可能有幾十個 commit。
5. §15 第 2、3 點與 flow.mmd `:128` 的結尾信念「I was shown every input commit」都不成立。
6. 設計自己的 lint 規則和這一步互相衝突：
   - 規則寫「`run:` 只呼叫 `scripts/ci/ots/` 的腳本」「`scripts/ci/ots/` 的腳本，`source`／`.`／`exec` 的目標都在 `scripts/ci/ots/` 下」；
   - 照字面實作，第 7 步就寫不出來；如果開例外，例外就是上面這個洞。
7. 同一類的情況：第 7 步讀 `deploy/ots/gateway/…/app.py` 的 `GATEWAY_OTS_VERSION`，這只是當資料讀，沒有關係。可是讀者測試若要 `apt-get install busybox e2fsprogs`，這些套件也會在同一個 job 裡以 root 執行。這可以算在 R-a 裡，不過要寫明。

**證據**
- 設計 §4.1「建置 job」第 7 步、「工作流程規則」最後三點、「輸入集合」段；§15 第 2、3 點。
- `tests/prov-p2/firstload-gate-255.sh:9`（`FL=$R/feed/batman-payload-host/files/etc/init.d/batman-ots-firstload`）、`:18-19`（`sed … "$FL" > "$T/fl.sh"`）、`:23`（`sh -c ". '$T/fl.sh'; boot"`）。
- `405-card-ots-flow.mmd:86`（「reader tests on 27.3.1」畫在建置的 B 裡）、`:128`。

**修正**（在結構內，不加新的信任根）
1. 建置 job 只執行下限內的程式碼，外加用 40 hex 釘住的 action：
   - 一致性檢查（只**讀** `ots.manifest`）；
   - pull、build、save；
   - 產出四個檔與 SBOM；
   - `upload-artifact`。
2. 讀者測試搬到**另一個 job**：`needs: build`，`permissions: {}`，下載 artifact 後只讀；它要執行的 `feed/`、`tests/` 程式碼只在這個 job 裡跑。
3. attest job 寫成 `needs: [build, reader-test]`，**用 artifact ID 下載建置 job 上傳的那一份**（`actions/download-artifact` 的 `artifact-ids`，或驗 `upload-artifact` 輸出的 digest）。這樣讀者測試 job 即使被改，也換不了被證明的檔。
4. `lint_ots_images` 加規則：
   - 建置 job（以 job 名稱認）的 `run:` 只能呼叫 `scripts/ci/ots/`；
   - attest job 的下載要帶 artifact ID；
   - 建置 job 不准 `apt-get`，需要的工具走 `tools.lock`；如果真的要用 apt，寫進 R-a。
5. §15 改寫：「下限 = 產出被證明檔的 job 會執行的全部程式碼」。
6. 測試：
   - T-O4 加一列：建置 job 有一個 `run:` 執行 `feed/…` → lint 失敗；
   - T-O3 加一列：attest job 下載的不是 build 的 artifact ID → lint 失敗；
   - T-S4 加一列：commit X 改了 `batman-ots-firstload`、X+1 改回，在 v5 的 job 安排下 R11 與 R1 OTS 段都看不到。這是負對照；修正後讀者測試在另一個 job，換不了被證明的檔。

### MAJOR-3：design（安全，R1 的人工審查範圍）。R1 第一段的起點規則 2 在第一組正常出貨時給出空清單

**情境**
1. 正常流程（§4.0）：
   - 第 3 步在 commit X dispatch（PR-N 之後）；
   - PR③ 要等 B 組；
   - PR② 在 PR③ 之後。

   這段時間擁有者照常發韌體，pin 會前進到 Y，Y 在 X 之後；這些版本都是 `ots: none`。
2. 第一組出貨那一版：上一筆紀錄沒有 `ots_source_commit`，所以起點規則 2 取 `c.prev["feed"]` = Y，第一段是 `git log Y..X`。X 是 Y 的祖先，所以結果是**空的**。
3. 起點規則 3（`--first-start`）只在**韌體的**第一次發版才可能用到；有 log 時 `--first-start` 會被拒（`release_sign.py:315-316`）。所以第一組 OTS 永遠走不到規則 3。
4. 結果：建出第一組映像的那些輸入 commit，從來沒有在 OTS 的段落裡給擁有者看過。這些 commit 包括 PR① 本身、所有 Dockerfile、lock、workflow、`fetch-pinned.sh`。它們只在先前某一版的一般 Batman 清單裡出現過，而且那一版韌體不含 OTS。
5. §15 寫「R11 不保證的範圍，靠 R1 的人工審查」：「改了、建了、**沒改回**」的惡意輸入只能靠 R1 發現。這個保護在第一組不存在。之後的組，起點規則 1 會帶上一組的 `ots_source_commit`，那時就沒問題。

**證據**
- 設計 §4.5「R1 的清單」第一段起點規則 1-3；§15「R11 不保證的範圍」；flow.mmd `:128`。
- `release_sign.py:304-316`：`--first-start` 只用在沒有 log 時；`:653-656`：一般 Batman 清單是 `prev_feed..pin`。

**修正**（一個條件）
- 起點改成：
  - **掃 log**（不是只看 `c.prev`），找最近一筆 `ots_set ≠ none` 的 `ots_source_commit`，而且它要是 `commit` 的祖先；
  - 找不到 → 列**下限路徑的完整歷史**：`git log --literal-pathspecs <commit> -- <集合>`。這個目錄很小，可以照實印出行數。
- 拿掉規則 2。
- T-S2 加一列「上一版 `ots: none`、它的 `feed` 比 `commit` 新 → 第一段列出全部輸入歷史，不是空的」。負對照：照 v5 會是 0 行。

---

### MINOR

**m1：design（安全宣稱過頭）。R11 第 9 步掃的是 `sign-records.jsonl`，該掃的是擁有者的 log**

- §15 寫「更早的紀錄被改，第 9 步會讀到不一致的雜湊 → 拒簽（fail-closed）」。可是紀錄的 `sha256` 欄位和 `releases/<v>/ots-images.sha256` 都在 Batman-P 裡。有寫權的人（X22，或發布 token 的持有人）可以：
  - 一致地同時改兩邊；
  - 或直接刪掉較早的那一行。
- R1 只比最後一筆（`release_sign.py:323-324`）。這樣一來，第 9 步就看不到「同一個 set 名稱的另一組位元組」。
- X22 可以從同一個 commit 再 dispatch 一次，得到不同的位元組（設計不宣稱可重現），然後刪掉 release、改 `ots/<set>/`。
- 影響是 R39（同一個 tag 對到兩組位元組），不是惡意內容。
- 修正：第 9 步改成迭代 `c.log` 的每一筆（`record()` 寫進 log 的是同一行，含 `sha256` 與 `ots_set`，見 `:779-791`）。records 的檔案拿 log 裡的雜湊來比。T-S3 加一列「刪掉 records 裡較早的那一行 → 仍拒簽」。

**m2：implementation detail。`lint_ots_images` 晚於第一次建置**

- §4.0 的順序是：第 3 步 dispatch，第 5 步 PR③ 才帶來 `lint_ots_images`。
- PR① 的 workflow 在寫的時候沒有 lint 跑過它。簽章時第 5 步若找到任何違規，就要換 `set`、重建。這時已發布的 release 和 `ots/<set>/` 都作廢，而 MAJOR-1 會讓擁有者更不容易察覺。
- 修正：dispatch 排在 PR③ 之後；或者 PR① 帶一份 `lint_ots_images` 的拷貝當 CI 提醒，PR③ 再搬進 `release_sign.py`。
- 測試：T-O4 在 PR① 就跑。

**m3：implementation detail（供應鏈）。BuildKit 與 Dockerfile 裡的拉取沒有釘死**

- 今天的 `build-arm64.sh:19-21` 用 `--driver docker-container`。這個驅動會拉 `moby/buildkit:buildx-stable-1`，用的是 tag，沒有 digest。設計只寫「用釘的 buildx」。
- 修正：
  - 寫明用 `docker` 驅動，也就是 27.3.1 dockerd 內建的 BuildKit；或者把 buildkit 映像的 digest 放進 `upstream.lock`。
  - lint 檢查 Dockerfile：
    - `# syntax=` 不准出現，除非帶 `@sha256:`；
    - `FROM` 與 `RUN --mount=…,from=` 都要帶 `@sha256:`；
    - 不准 `ADD http…`／`ADD git…`。
- 測試：T-O1 加三列。

**m4：implementation detail。建置 job 要證明用的是自己起的 dockerd**

- `ubuntu-24.04-arm` 的 runner 本來就跑著系統的 dockerd。
- T-O2 斷言的是**讀者** dockerd 的版本；`images.source` 的 `engine=` 也只寫「`docker version` 的 Server 版本」，沒有寫是哪一個 socket。
- 修正：
  - `engine=` 從 build 用的 socket 讀；
  - 加一個斷言：`docker -H <build socket> buildx inspect` 的 endpoint 等於這個 socket；
  - `docker save` 也從這個 socket 做。

  併入 T-O2。

**m5：implementation detail。R11 從 git 讀的檔沒有大小上限**

- §15 寫「R11 新讀的，各有大小上限」。可是 `Ctx.file_at`（`release_sign.py:264-271`）用 `git show` 把整個 blob 讀進記憶體。R11 讀的 `tools.lock`、workflow、`scripts/ci/ots/*`、pin 上的 `inputs.txt` 都走這條路。
- 修正：先 `git cat-file -s` 量大小，超過上限就拒簽。另外 `git diff` 加 `--no-ext-diff --no-textconv`。
- T-S4 加一列：`tools.lock` 是 100 MB → 拒簽。

**m6：design（證據）。helper 的 `arm` 時限其實找得到，邊際很薄**

- §0a、§14 寫「⚠️ 審查 A 引 `update.go:42`，本分支該行不是時限」。作者看的是 `cmd/batman-provhelper/update.go`，可是時限在 `feed/batman-prov/src/node/update.go:42`：`tArm = 180 * time.Second`，註解是「arm runs the same node checks (config-save --check, 120 s)」。`node/updwork.go:704` 就是用它呼叫 `arm`。
- 算一下：120 s 的 node checks 加上 35 s 的等待，是 155 s；剩下 25 s 給 `power_ok`、`arm_checks_405`、mesh 紀錄、`arm_tryboot`。
- 逾時之後是 `rc != 0`，走 `n.disarmClear`（`updwork.go:713`），結果是失敗安全，但 OTA 會失敗。
- 另外，35 s 的等待發生在 `slot_lock` 裡面（`batman-slot:809`）。其他 `slot_lock` 只等 4 次 × 1 s 就 `die_c 14`（`:122-124`），例如 helper 的 `bootinfo`（`:838-843`）。
- 修正：
  - 記下 inode＋mtime、等待新 verdict 這兩步放到 `slot_lock` **之前**做，結果先放在記憶體裡；
  - 進 lock 之後照設計：先清、再檢查、再寫。
  - §14 把 ⚠️ 換成 `node/update.go:42`；T-N5 記實際秒數，和 180 s 比。

**m7：design（契約，`cve-collect` 讀者）。三個小洞**

1. `ots/<set>/` 已經 commit、但還沒有任何紀錄引用它（發布了、還沒簽）時，要不要掃，沒有定義。建議：不掃，`summary.md` 列一行「未簽的 set」。
2. 很多紀錄會引用同一個 set，要用 set 去重，否則 grype 會對同一份 SBOM 跑 N 次。
3. `releases/<v>/ots-images.sha256` 要先對紀錄的 `sha256` 欄位，再和 `ots/<set>/images.sha256` 比。這和現有的 SBOM 路徑同一個規則（`cve-collect.py:236-238`）。§4.5a 只寫了「等於」。

T-B1 各加一列。

**m8：design（安全，既有、範圍外）。「改下限的 commit 出現在 R1」只在擁有者跑的 `release_sign.py` 就是 pin 那一版時成立**

- `release-sign.sh` 執行的是它所在 clone 裡的 `lib/release_sign.py`（`scripts/release-sign.sh:6-7`），不是 `git show <pin>:…`。
- 如果擁有者的 clone 比 pin 新，X22 在 pin 之後降低下限的 commit 就不在 `prev_feed..pin` 的 R1 清單裡。
- 這是所有 R 檢查共有的既有問題，不是 v5 造成的。照實寫進 §15，並轉給 B 組：例如 `release_sign.py` 比對自己的位元組和 `git show <pin>:scripts/lib/release_sign.py`，不同就拒簽。

**m9：design（契約）。`inputs.txt` 幾乎沒有用途**

- 有了下限，又有「workflow 只呼叫 `scripts/ci/ots/`」的規則，repo 清單能加的東西都已經在下限裡。而且加了只會讓檢查**更嚴**，因為 literal pathspec 讓 magic 失效。
- 建議：拿掉 `inputs.txt`，少一個介面、一個正則、一張契約列。
- 如果要保留，§4.1 寫一個實際的用途。

---

## 第四輪 B 的發現逐條核對

| 第四輪 | 結果 |
|---|---|
| MAJOR-1 輸入集合含 PR② 的檔、tag 建置後才知道、範圍太大 | ✅ 修好：專用目錄 `deploy/ots/image/`；`set` 在建置前定；tag 在同一個 PR 寫進 `profile.yaml`／`ots.manifest`；PR② 只加 `deploy/ots/images.*`。我核對過，literal pathspec `deploy/ots/image` 不會配到 `deploy/ots/images.sha256`（git 的前綴比對要在目錄邊界）。正常流程第 4 步會過，「改了又改回」在**下限內**仍會被抓到；下限外的洞見新的 MAJOR-2。同名同位元組靠第 9 步加發布腳本；第 9 步該讀哪一份見 m1 |
| MAJOR-2 `images.source`、`.size` 不在證明範圍；`engine=` 自己說了算 | ✅ 修好：四個檔各有證明（§4.1 attest job、§4.5 第 2 步），`run`、`attempt`、`commit` 都從同一份已證明的 `images.source` 取，換檔拼湊的話 `runInvocationURI` 會不符。dockerd 版本是 `tools.lock`＝`engine=`＝`dockerd.control` 三者相等 |
| MAJOR-3 repo 清單決定範圍、pathspec magic、本地 action、`scripts/lib` | ⚠️ 大致修好：下限常數、literal pathspec、嚴格正則、禁 `uses: ./`、陣列傳參都做了。可是「下限 = 會執行的程式碼」在讀者測試那裡破了（新 MAJOR-2）；下限的保證又依賴擁有者跑的是 pin 那一版（m8） |
| m1 PR② 在 PR③ 之前 | ✅ 順序改了，T-S5 有了。可是同一類的空窗搬到 PR①（新 MAJOR-1） |
| m2 `releases/<prev>/ots.manifest` 沒有雜湊 | ✅ 先對 `c.prev`（擁有者的 log）的雜湊；`record()` 的 `sha256` 加了它 |
| m3 述詞參數化、`sourceRepositoryRef`、CRLF | ✅ §4.5 第 2 步、§0a、T-S4 |
| m4 R1 起點 | ❌ 有定義了，但規則 2 在第一組給出空清單（新 MAJOR-3） |
| m5 `cve-collect` 讀者 | ✅ `SET` 正則、`set=` 欄位、拿掉 `retired.txt`、舊紀錄＝`none`。剩下的細節見 m7 |
| m6 上傳中斷 | ✅（⚠️ GitHub 行為仍待實作時確認，T-P1 有一列） |
| m7 `fetch-pinned.sh` | ✅ `--lock` 形式；syft 進 `tools.lock`；§6 契約列 |
| m8 X20 否決 OS 更新 | ✅ §15、§16 照實列 |
| m9 第三個刪除者 | ✅ §5 列出 `:249` |

第四輪的修正沒有弄壞更早的修正：
- 第三輪 B-M1 c 的核心（證明給出實際的 commit、lint 跑在那個 commit）仍成立；
- 第三輪 m5 的 lint 拆分仍在 PR③。

## 安全：逐個行為者（本輪重點）

- **X22（GitHub 帳號或權杖被盜）**：
  - 改 workflow、`deploy/ots/image/`、`scripts/ci/ots/`，然後「改、建、改回」→ 第 2、4 步擋住 ✅；
  - 改 `feed/…/batman-ots-firstload` 或 `tests/…`，然後「改、建、改回」→ ❌（MAJOR-2）；
  - 「改、建、不改回」→ 只靠 R1，第一組時 R1 的 OTS 段是空的 ❌（MAJOR-3）；
  - 同一個 set 重建、再改 records → 第 9 步看不到（m1）。
- **X9（擁有者電腦上的代理）**：有完整權限的 `gh`，也能碰本機的 `release_sign.py` 與 log。設計照實說 token 不降低 X9 的風險 ✅。下限只在跑的是 pin 那一版時才有意義（m8）。
- **發布 token 持有人**：
  - 改 `releases/<prev>/ots.manifest` → 第 10 步對 log 的雜湊 ✅；
  - 改較早的紀錄 → 第 9 步 ❌（m1）；
  - 刪 release → 只影響可用性；做卡時對已簽清單比對 ✅。
- **CI 或上游被入侵**：
  - digest、`--require-hashes`、`tools.lock` ✅；
  - buildkit 映像、Dockerfile 的 `# syntax=` 沒釘 ⚠️（m3）；
  - R-a 照實列為殘餘 ✅。
- **我們自己的錯**：
  - 忘了換 `set` → 第 4 步或第 9 步會抓到 ✅；
  - PR① 之後照常發韌體 → 沒有任何東西擋住現場退版 ❌（MAJOR-1）；
  - lint 晚於建置（m2）。

## 追溯表要新增的列（總結）

- **MAJOR-1**：T-S5 兩列（pin 越過 PR①、沒有 `payload-images/` → 拒簽；第一組、上一版沒有 `ots_set` → 從 `c.prev["feed"]` 比 → 拒簽）。
- **MAJOR-2**：
  - T-O4（建置 job 執行 `feed/` → lint 失敗）；
  - T-O3（attest job 不用 artifact ID → lint 失敗）；
  - T-S4 負對照（改 `batman-ots-firstload`、建、改回）。
- **MAJOR-3**：T-S2「上一版 `ots: none`、`feed` 比 `commit` 新 → 列全部歷史」。
- **m1**：T-S3「刪掉較早的 records 行 → 仍拒簽」。
- **m3**：T-O1 三列（Dockerfile 規則）。
- **m4**：T-O2 加 build socket 的斷言。
- **m5**：T-S4「`tools.lock` 100 MB → 拒簽」。
- **m6**：T-N5 記秒數並和 `tArm` 180 s 比。
- **m7**：T-B1 三列（未簽的 set、去重、先對紀錄雜湊）。

## 停止規則：這些發現在不在擁有者的結構內

**全部在結構內。**
- 結構 ①、R11 是唯一核對點、簽章時驗證明、tag 帶 set 編號、只看上膛時健康的 tenant，都不需要改。
- **MAJOR-1**：拿掉一句「`ots: none` → 不比」，讓第 10 步不依賴 `payload-images/`，再把第 10 步排到 PR① 之前。
- **MAJOR-2**：把讀者測試搬到另一個 job，attest 用 artifact ID 下載。這是 SLSA 的標準做法，不是新機制。
- **MAJOR-3**：R1 的起點改掃 log，找不到就列下限的完整歷史。

三條都是一段文字或一個條件的修正，用的都是既有的程式（`c.log`、`file_at`、`lint_ots_images`、`needs:`）。下一輪只要看這三處和 m1，不必重審整份。

這是擁有者定結構之後的第二輪，同一個機制（R11-OTS 的範圍與時點）仍有 design MAJOR。依規則，第三輪之後若還有，就要停下來重做先前技術並回報擁有者。我的判斷是：這三條都是「套用時漏了一條路徑」，不是結構失效。沒有一條顯示結構 ① 加 R11 行不通。
