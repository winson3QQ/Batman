# #405 A 組設計 v7（`405-card-ots-design-v7.md`）審查：第七輪（確認審查），審查者 B

日期：2026-12-19。只讀；沒有改任何 repo、沒有 commit、沒有碰任何裝置或網路服務，也沒有連網。
- Batman `design/405-card-ots` @ `a8ce33d9`（v7 commit）。
- firmware main @ `e9a4d15`。
- Batman-P #108 分支 `test/108-cve-collect` @ `699811f`。

本輪重點：供應鏈與安全。範圍是 §00 列的段落與它們和其他段落的交互：§4.0、§4.1、§4.2、§4.2a、§4.4a、§4.5、§4.5a、§4.6，§5、§6、§8、§10、§11、§12、§14、§15、§16、§17、§18、§19 改過的列，`405-card-ots-flow.mmd`，以及 prior-art 的「Round-6 redo」。

擁有者的決定 1–5 不重新爭論。「OTS 壞掉時節點會退版」是決定 4 接受的殘餘，不列為發現。

## 判定：REJECT

共 2 條 design MAJOR，都在擁有者的結構內，修法是條件與規則，不是新機制。

v7 把第六輪我提的四條 MAJOR 的主體都修好了：
- 編譯檢查不再比 `set`，並加了 S'；
- 下限改用 sparse checkout，R11 檢查 mode；
- SBOM 有證明、R11 第 7 步會驗、也記進紀錄；
- 加了 `PKG_FILE_DEPENDS`。

剩下兩條 MAJOR：
- **MAJOR-1**：「下限靠構造成立」只做到**工作樹**這一層。build job 仍然可以：
  - 用 `git show` 讀到下限外、同一個 commit 的任何檔（`.git` 還在）；
  - 被下限外的根目錄 `.gitattributes` 改掉下限內檔案在磁碟上的位元組（兩項我都用本機 git 實際跑過）。

  另外，lint 沒有鎖住 checkout 的 `with:`、`container:`、`shell:`，也沒有限定 action 的身分。§4.1 寫的斷言「`git ls-files` 每一行都在下限內」照字面做，在 sparse checkout 裡**每次都會失敗**，實作時很可能被放寬。
- **MAJOR-2**：新的 R11 第 4 步規則「這一組已簽過 → 放行」只用 `images.sha256` 的雜湊判斷「同一組」。X22（擁有者的 GitHub 帳號被盜）可以在另一個 commit 上做出一份**偽造的、有證明的** `images.sha256`，位元組和已簽那份相同。結果：
  - 這一版走「已簽過」的路，R1 的 OTS 第一段被收成一行；
  - log 裡的 `ots_source_commit` 被移到攻擊者的 commit，下一組 R1 的起點跟著移過去；
  - 一個持續存在、惡意的下限 commit，可以**永遠不出現在任何一版 R1 的 OTS 段**。

  修法：比對已簽的那一整組紀錄（四個檔的雜湊加 `ots_source_commit`），而不只比 `images.sha256`。

---

## 讀過、核對過的

- 設計 v7 全文（§00 列的段落逐字讀；其他段落讀過，確認交互）；`405-card-ots-flow.mmd` 全文；`405-card-ots-prior-art.md:116-156`；我自己的 `review-v6-B.md`。
- `scripts/lib/release_sign.py`：
  - `:222-278`：`Ctx`（`self.log` 是擁有者本機的路徑，`:228`）、`file_at`、`rootfs_cat`；
  - `:300-357`：`read_jsonl`、`r1_start`；
  - `:600-676`：`_code`、`_steps`、`lint_workflows`、`r11_workflows`；
  - `:699-792`：`r1_confirm`（Batman 的 `prev_feed..pin` 清單，`:703-704`、`:711-713`）、`record()`（`sha256` 是以檔名為鍵的字典，`:771`）。
- `feed/batman-payload-host/Makefile:151-185`；`scripts/check-payload-manifest.sh:55-66`。
- `feed/batman-provision/files/usr/bin/batman-autocommit:158`、`:592-617`；`feed/batman-provision/files/usr/lib/batman/gate.sh:11-20`、`:73`、`:92-96`。
- firmware：`include/package.mk:108-116`、`:150-158`；`include/depends.mk:14-15`（`find_md5` 雜湊的是「路徑＋mtime」）；`feeds.conf.default`。
- Batman-P：`scripts/cve-collect.py:1-60`、`:110-135`、`:180-312`；`.github/workflows/cve-report.yml` 全文。
- **本機實驗**（暫存目錄，兩個各三個檔的 git repo；不碰任何專案 repo）：
  - (1) `git sparse-checkout set --no-cone a` 之後：
    - `git ls-files` 列出 `.gitattributes`、`a/x`、`b/y`，也就是**包含下限外的檔**；
    - `git ls-files -t` 把下限外的標成 `S`；
    - 磁碟上只有 `a/x`；
    - `git show HEAD:b/y` 印出 `two`，**讀得到下限外的內容**。
  - (2) 根目錄的 `.gitattributes` 寫 `a/x text eol=crlf`，不在 sparse 清單裡，checkout 後**不在磁碟上**，可是 `a/x` 在磁碟上是 `one\r\n`。也就是說，下限外的檔**改了下限內檔案在磁碟上的位元組**，而 blob 沒變。

## 先前技術（第 0 項）

- 「Round-6 redo」這一節寫了，結論和第六輪我建議的一致：in-toto 的 materials、SLSA L3／hermetic、GitHub Actions 的 sparse checkout。標 ⚠️ 是照實寫。
- 沒有遇到專利文件。沒有看到照某個特定專利方法做的部分。**先前技術方面沒有 MAJOR。**
- 補一點，和 MAJOR-1 有關：hermetic 的定義是「宣告的輸入之外**什麼都碰不到**」。in-toto 的 materials 記的也是**檔案內容**，不是工作樹路徑。所以照這兩個做法，構造要涵蓋 `.git`（物件庫與屬性）和 job 的執行環境（容器、shell、action），不能只管工作樹。本節可以加一句：「工作樹以外的讀取管道（`.git`、網路）怎麼處理」。

---

## 發現

### MAJOR-1：design（安全、供應鏈；決定 5 只套用到工作樹）。build job 仍然讀得到下限外的內容；lint 沒有鎖住 job 的執行環境

**情境**（X22，或我們自己的失誤）

1. **`.git` 還在**。§4.1 寫「下限外的檔不在 runner 的磁碟上」。實際上：
   - sparse checkout 只決定工作樹裡有什麼。`.git` 裡有整個 commit 的 tree，blob 不是已經在物件庫裡，就是 partial clone 用到時才拉（⚠️ `actions/checkout` 給了 `sparse-checkout` 時預設的 `filter`，實作時確認；兩種情況結果一樣）。
   - 本機實驗 (1)：`git show HEAD:b/y` 讀得到下限外的檔。
   - 所以下限內的腳本只要一行 `git show HEAD:deploy/ots/profile.yaml`，或 `git show HEAD:feed/x/helper.sh | sh`，就能做「改、建、改回」：
     - X 改下限外的檔，dispatch，X+1 改回；
     - R11 第 4 步 `git diff X pin -- <下限>` 是空的；
     - R1 的 OTS 段不列 X、X+1。

     這正是第六輪 MAJOR-2 第 3 點「資料讀取」那一類，換了一條管道。
   - lint 的「`source`／`.`／`import`／`exec` 的目標在 `scripts/ci/ots-build/` 下」管不到 `git show`、`git cat-file`、`git fetch`。
2. **根目錄的 `.gitattributes` 改下限內的位元組**。本機實驗 (2)：
   - 根目錄的 `.gitattributes` 不在下限裡，也不在磁碟上，git 仍然從 index 讀它，並套用到下限內的檔：`eol`、`text`、`working-tree-encoding`、`ident`。
   - 所以 X22 在 X 改 `.gitattributes`，例如 `deploy/ots/image/** text eol=crlf` 或 `working-tree-encoding=…`，dispatch，X+1 改回。build 看到的 `Dockerfile`、lock、腳本就和 blob 不同，而 R11 第 4 步的 diff 比的是 blob，看不出來。
   - 能做到的大多是「弄壞」而不是「植入」，所以這一點的影響小。但它說明位元組可以被下限外的檔改掉。
   - 另外，**設計自己在 PR① 就要改根目錄的 `.gitattributes`**（§4.0 第 1 步、§0a：`deploy/ots/images.* -text`），所以這個檔一定會在這條路上被動到。
3. **lint 沒有鎖住 job 的設定**（§4.1「工作流程規則」build job 那幾點）：
   - `actions/checkout` 的 `with:` 只要求 `sparse-checkout` 與 cone 模式。下面這些都沒有禁止：
     - `ref:`、`repository:`：checkout 別的 commit，甚至 fork。證明裡的 `sourceRepositoryDigest` 仍然是 workflow 的 commit，於是證明說的 commit 和建置用的內容**不是同一個**；第 4a 步的 `ls-tree` 也是對證明說的 commit 做的。
     - `fetch-depth: 0`：拿到整個歷史，`git show <舊 commit>:…`。
     - `filter:`、`submodules:`、`lfs:`、`token:`、`path:`。
     - `persist-credentials: false` 沒有要求。cve-report 的 self-check 有要求（`cve-collect.py:116-117`）。
   - `${{ vars.`、`${{ secrets.`、`${{ github.event.` 只在 `run:` 與 `env:` 裡禁止。像 `with: ref: ${{ vars.OTS_REF || github.sha }}` 這種寫法，在 workflow 檔裡只出現一次，看起來無害；之後改 repo variable **不是 commit**，R1 與第 4 步都看不到。
   - build job 的 `container:`、`services:` 沒有禁止。`container: image: x:latest` 會讓每一個步驟都在一個沒釘的映像裡跑，`runnerEnvironment` 仍然是 `github-hosted`。
   - step 的 `shell:` 與 `defaults.run.shell` 沒有禁止。自訂的 shell 是一條任意指令，`run:` 的文字規則（「只呼叫 ots-build 的腳本」）就沒有意義了。
   - `uses:` 只要求 40 hex。GitHub 會解析同一個 fork 網路裡任何 commit 的 SHA（俗稱 impostor commit ⚠️ 實作時確認現況）。R1 看到的只是一個 hash 換成另一個 hash，人工審查不可能分辨。action 的程式在 build job 裡執行，它是 materials 的一部分。
4. **§4.1 的斷言照字面做不出來**：「checkout 後斷言 `git ls-files` 每一行都在下限內」。在 sparse checkout 裡 `git ls-files` 會列出**整個 index**，包含 skip-worktree 的項目（本機實驗 (1)）。這條斷言每次都會 FAIL。實作的人最可能的反應是把它拿掉或放寬，而 T-O7 的「工作目錄裡沒有任何下限外的檔（`git ls-files` 斷言）」也會跟著改成別的東西。

**證據**
- 設計 §4.1「下限 `OTS_INPUTS_FLOOR`」那四點、「工作流程規則」build job 那幾點、build job 第 1 步；§15 第 2 點；§6「build job 的 sparse 清單」那一列；T-O7。
- 本機實驗 (1)、(2)，見上。
- `release_sign.py:623-664`：既有的 `lint_workflows` 是文字規則，只看 `uses:` 是否 40 hex。
- `cve-collect.py:110-124`：同一個專案的 self-check 要求 `persist-credentials: false`，sparse 清單要完全相等。

**修正**（在結構內：都是決定 5 的「構造」補齊，不加新的信任根）
1. build job 的第 1 步，sparse checkout 之後：
   - 斷言改成**看磁碟**：`find . -path ./.git -prune -o -print` 的每一項都在下限內、沒有連結。index 方面，`git ls-files -t` 裡 `H` 的項目必須等於下限的 `ls-tree`。
   - 對下限內每個檔，`git hash-object --no-filters <檔>` 必須等於 `git ls-tree` 的 blob。這一條同時擋住 `.gitattributes` 的轉換。
   - **斷言完就 `rm -rf .git`**，之後才執行任何下限內的程式。`images.source` 的 `commit=` 改從 `$GITHUB_SHA` 取，build job 開頭也斷言 `git rev-parse HEAD` 等於 `$GITHUB_SHA`。
2. lint（`lint_ots_images`）改成**白名單**：
   - build job 的鍵只准：`runs-on`、`permissions`、`timeout-minutes`、`outputs`、`steps`。不准 `container`、`services`、`defaults`、`env`、`strategy`。
   - 每個 step 的鍵只准：`name`、`id`、`uses`、`with`、`run`、`timeout-minutes`。不准 `shell`、`working-directory`、`env`、`continue-on-error`。
   - checkout 的 `with:` 正好是 `sparse-checkout`、`sparse-checkout-cone-mode: false`、`persist-credentials: false`。
   - 整個 workflow 檔只准這些 `${{ … }}`：
     - `needs.build.outputs.*`；
     - attest job 的那一句 `if:`；
     - `runner.temp`。
3. action 的身分：`release_sign.py` 加一個常數 `OTS_ACTIONS`，內容是 `(owner/repo, 40 hex)` 的清單，和 `OTS_INPUTS_FLOOR` 放在一起，擁有者持有。build job 只准 checkout 與 upload-artifact，attest job 只准 download-artifact 與 attest-build-provenance，`uses:` 必須正好在清單裡。改這個常數的 commit 出現在 R1，和改下限一樣。
4. R11 第 4a 步加一項：對 `commit` 跑 `git check-attr -a` 列出下限內每個路徑的屬性，必須只有允許的屬性（例如空的，或 `-text`）。另一個選擇是把根目錄的 `.gitattributes` 放進下限。第 1 點的 `hash-object` 斷言是 CI 這一端，這一項是簽章這一端。
5. §15 第 2 點與 §4.1 改寫成實際的構造：
   - 工作樹只有下限；
   - `.git` 在任何下限內的程式執行前就刪掉；
   - job 的設定是白名單；
   - action 在擁有者持有的清單裡。

   剩下的照實列出：網路。下限內的程式仍然可以連網讀任何東西，這只能靠 R1 的人工審查，以及「只透過 `fetch-pinned.sh`、雜湊釘住」的慣例。這一點在 hermetic 之外，寫成殘餘。
6. 測試（T-O7、T-O4 加列；每一列都附負對照）：
   - 下限內的腳本 `git show HEAD:feed/…` → 失敗，因為 `.git` 已經沒了。負對照：v7 的寫法讀得到。
   - 根目錄 `.gitattributes` 對 `deploy/ots/image/Dockerfile` 設 `eol=crlf` → build job 的 `hash-object` 斷言 FAIL；R11 第 4a 步拒簽。
   - checkout 帶 `ref:`、`fetch-depth: 0`；沒有 `persist-credentials: false`；`with:` 含 `${{ vars.`；build job 有 `container:`、step 有 `shell:`；`uses:` 是不在清單裡的 40 hex → lint 各自失敗。
   - 用一個真的 sparse checkout 跑斷言 → 通過。負對照：照 §4.1 字面做的 `git ls-files` 斷言會 FAIL。

### MAJOR-2：design（安全；R1 的契約）。R11 第 4 步的「已簽過的同一組」只用 `images.sha256` 判斷，X22 能藉此讓惡意的下限 commit 不出現在任何一版 R1 的 OTS 段

**情境**（X22：擁有者的 GitHub 帳號被盜，能合併 PR、dispatch、寫 Batman-P）

1. 現況：set `s1` 已簽，`images.source` 寫 `commit=C1`，擁有者的 log 記了 `ots_source_commit=C1`。現在在 S 或 S'。
2. X22 合併 commit **W**：下限內一個看起來正常、但持續存在的惡意改動。例如 `fetch-pinned.sh` 在某個條件下不驗雜湊，或者 Dockerfile 裡藏一行。
3. X22 合併 commit **Y**：改 build job 的下限腳本，讓它寫出：
   - 和 `s1` 位元組**完全相同**的 `images.sha256`、`images.tags`、`images.size`；
   - `images.source` 寫 `set=s1 commit=Y run=<新 run>`。這一行必須如實寫：第 2 步的述詞會比對 OIDC 簽的 commit 與 run。

   X22 在 main dispatch。attest 對這四個檔簽出證明，`sourceRepositoryDigest=Y`。
4. X22 合併 **Y+1**：把 Y 的改動改回（W 留著）。再開一個 PR② 換 `images.source`、`images.size`，合併。X22 也把 `ots/s1/sbom-*` 換成新 run 的 SBOM（都有證明、都是 `commit=Y`），讓第 7 步通過。
5. 擁有者簽下一版（例如一個 OS 修正）：
   - 第 2 步：四個檔都有 Y 的證明 → 過。
   - 第 3 步：Y 在 main、是 pin 的祖先 → 過。
   - **第 4 步**：`diff Y..pin -- <下限>` 不是空的（Y+1 改回），而這一組的 `images.sha256` 雜湊「已在擁有者的 log 裡被簽過」→ **放行**。
   - 第 9 步：同名，`ots-images.sha256` 雜湊相同 → 過。
   - 第 10 步：IMAGE 集合不變 → 過。
   - **R1**：第一段因為「這一組已簽過」只印一行「見 v<那一版>」；第二段是 `Y..pin`，不含 Y 自己，只有 Y+1，標成「待下一組」。**W 與 Y 都不在 OTS 段裡**。
   - `record()` 寫 `ots_source_commit=Y`。
6. 下一組 `s2` 在 Z dispatch，含 W 的惡意改動，建出惡意的 tar。簽章時 R1 第一段的起點是「log 裡最近、而且是祖先的 `ots_source_commit`」，也就是 **Y**，所以範圍是 `Y..Z`，**W 不在裡面**。第 4 步 `diff Z..pin` 是空的，照常放行。
7. 結果：W 從頭到尾沒有出現在任何一版 R1 的 OTS 段。§15 第 4 點宣稱「『改、建、改回』的 commit **一定**出現」，這裡不成立。
   - 緩解：W 的標題仍然會出現在 R1 既有的 Batman `prev_feed..pin` 清單（`release_sign.py:703-704`、`:711-713`）。但那份清單是全部的 commit，OTS 段本來就是為了把下限的變動單獨標出來給擁有者看。
   - 只有 Batman 的 token、沒有 Batman-P 寫權的人做不到第 4 步裡換 SBOM 那一半，第 7 步會擋。所以這是 X22 的路，正是 §15 要擋的那個行為者。

**證據**
- 設計 §4.5 第 4 步第二種情況（「這一組（`images.sha256` 的雜湊）已在擁有者的 log 裡被簽過 → 通過」）；R1 第一段「已簽過時只印一行」、起點的規則；第 9 步只比 `ots-images.sha256`；`record()` 寫 `ots_source_commit`；§15 第 4 點。
- `release_sign.py:771`：`record()` 的 `sha256` 是以檔名為鍵的字典，所以四個檔的雜湊都**會**記下來，比對整組的材料已經有了。

**修正**（一個條件，不加機制）
1. 第 4 步的「已簽過」改成：擁有者的 log 裡有一筆紀錄，它的 `ots_set` 等於本組，**而且**記的四個清單檔雜湊（含 `images.source`）都等於這一版 rootfs 的，**而且**它的 `ots_source_commit` 等於 `images.source` 的 `commit`。`images.source` 帶 run、attempt、commit，所以「同一組」就是「同一次建置」。
2. R1 第一段的起點：只取「第一次簽這一組」那一筆的 `ots_source_commit`。log 裡同一個 set 出現兩個不同的 `ots_source_commit` → 拒簽，因為第 1 點之後這不該發生。
3. §15 第 4 點的宣稱保留，但要寫明前提：「已簽過」比的是整組紀錄。
4. 測試：
   - T-S6 加一列：`images.sha256`、`.tags`、`.size` 和已簽的相同，`images.source` 是另一個 commit 或 run（證明有效），`commit..pin` 有下限變動 → **拒簽**。負對照：照 v7 的寫法會放行，而 R1 的 OTS 段不含那個 commit。
   - T-S2 加一列：log 裡同一個 set 有兩個 `ots_source_commit` → 拒簽。

---

### MINOR

**m1：design（契約）。R11 第 7 步只數 SBOM 的份數，不檢查它們和 tar 一一對應**
- 第 7 步要求 `sbom-*` 的份數等於 `images.sha256` 的行數，每份都有證明。同一個 run 的三份 SBOM 都驗得過，所以把 postgis 那份複製成兩個檔名、漏掉 rabbitmq 那份，份數仍是 3，照樣過。這是我們自己的失誤會造成的，結果是 rabbitmq 永遠不被掃。
- 修正：第 7 步與發布腳本第 1、4 步都要求 `{(.name, batman:tar-sha256)}` 這個集合，正好等於 `images.sha256` 的 `{(檔名, 雜湊)}`。`cve-collect` 用同一條規則。
- T-S4、T-P1、T-B1 各加一列。

**m2：design（宣稱與殘餘不一致）。§15「SBOM 被弄瞎」那一點說得比實際多**
- 「`cve-collect` 比紀錄雜湊」對發布 token 沒有用：token 能同時改 `ots/<set>/sbom-*` 和 `releases/<v>/record.json`、`sign-records.jsonl` 裡的雜湊。`cve-collect` 在 Batman-P CI 裡跑，讀不到擁有者本機的 log。
- 能擋住的，只有下一次簽章時的 R11 第 7 步，那一步會重新驗證明。所以在兩次簽章之間，報告可以被弄瞎。§16 倒數幾列有照實寫（「影響的是 CVE 報告」），§15 那一點卻寫得像已經擋住。
- 修正，二選一：
  - (a) `cve-collect` 的 collect job 對每份 OTS SBOM 跑 `gh attestation verify`，述詞和 R11 第 7 步相同；Batman 是公開 repo，用 collect job 的唯讀 token 應該就夠（⚠️ 實作時確認）；
  - (b) 把 §15 那一點改成「R11 每次簽章時驗；兩次簽章之間，`cve-collect` 的結果取決於 Batman-P 寫權（§16）」。
- T-B1 照選項加一列。

**m3：implementation detail。紀錄的鍵與 `cve-collect` 的既有規則**
- `record()` 的 `sha256` 以檔名為鍵（`release_sign.py:771`）。`cve-collect` 用 `o["sha256"].get("sbom.cdx.json")` 判斷韌體的 SBOM（`cve-collect.py:245`）。OTS SBOM 的鍵要另訂，例如 `ots/<set>/sbom-<tar>.cdx.json`，不能和 `sbom.cdx.json` 衝突。
- `check_sbom(b, version)` 比的是 `metadata.component.version`（`cve-collect.py:194`）。§4.1 第 7 步寫的「`.version` = set」要明寫是 `metadata.component.version`。
- 第六輪 m4（field 讀者）仍然只寫「實作時對齊」：
  - `field/` 一個資料夾只收一份 `sbom.cdx.json`（`cve-collect.py:273-275`），而且名稱要合 `VER`（`:265`）、`payload_sha256[:12]` 要等於資料夾名的 sha12（`:270`）；
  - WSL 那一組有三份 SBOM、沒有單一的 payload 雜湊；
  - 要寫明是三個資料夾，還是改規則。T-B1 加一列。

**m4：implementation detail。attest job 的 `with:` 規則和 `subject-path` 打架；composite action 的第二層**
- 「`with:` 的值只准來自 `needs.build.outputs.*`」會擋掉 `subject-path: images/*` 這種固定的路徑。規則應該寫成：「不准 `needs.reader-test.*`；`subject-path` 必須是下載目錄下的固定字串」。
- 第六輪 m7 的最後一點，也就是 `attest-build-provenance` 是 composite action、裡面又呼叫別的 action，還沒寫進 §15 的信任清單。MAJOR-1 修正第 3 點的 `OTS_ACTIONS` 可以順便列出它實際解析到的第二層。

**m5：design（文件互相矛盾）。reader-test 的權限，以及 flow 圖幾處沒跟上 v7**
- §4.1 寫 reader-test 是 `contents: read`。§15「權限」那一行、STRIDE 的 reader-test 那一列、`405-card-ots-flow.mmd` L5 的 reader-test 都還寫 `permissions: {}`。
- flow.mmd：
  - R1 那一行仍寫「source..pin (empty)」，和 S' 的情況矛盾；
  - 「lint … scripts/ci/ots AT commit」的路徑是舊的；
  - B14 那個 note 寫「set matches」，容易被讀成「比 `deploy/ots/image/set`」；
  - 燒卡流程圖還是「TMP free >= 6x images.size」，設計 §4.3 已改成 `images.size ＋ 2 GiB`。
- 這些圖凍結時要併進 `405-ladders.mmd`，所以要一起改。

**m6：implementation detail。第六輪 m8 沒處理：R1 第二段「第 4 步保證是空的」**
- 第 4 步保證的是**淨 diff** 為空，不是沒有 commit。「改了又改回」的兩個 commit 會在第二段出現，那正是要擁有者注意的訊號。
- 兩段都要 `--full-history`，否則 merge 的 TREESAME 簡化會藏起旁支。
- T-S2 加一列。

**m7：implementation detail。一致性檢查本身的追蹤與兩份實作**
- `PKG_FILE_DEPENDS` 只追蹤 `deploy/ots`。只改 `scripts/ci/ots-check/ots-images-consistent.sh` 的時候，增量建置不會重跑。`find_md5` 看的是 `${CURDIR} $(PKG_FILE_DEPENDS)` 這兩個路徑的檔名與 mtime（`include/depends.mk:14`、`include/package.mk:114`）。修正：把腳本路徑也加進 `PKG_FILE_DEPENDS`。
- sh 版（編譯）和 Python 版（R11 第 11 步）是兩份實作，會分歧。T-L2 與 T-S4 要共用同一張測試向量表。

**m8：implementation detail。§11「預載卡、還沒認領的節點收到 OTA」那一列，原因字串不對**
- 沒認領時閘門不讓 dockerd 起（`gate.sh:20`、`:92-96`），`have_docker_tenant` 又會成立（`batman-autocommit:158`，因為 p6 有 `ots.manifest`）。
- 所以健康檢查在 `:596` 就回「`docker engine not live`」，到不了 `:612` 的「`no this-boot drift verdict yet`」。
- 「退版」的結論對；`autocommit.log` 的 reason 要照實寫。

**m9：design（生命週期，小）。B 還沒簽就換 `set`，main 會帶著一個作廢的組**
- §10 的轉移有「B →（R11 拒簽）→ 改 `set`，這一個 → X」。這時 main 的 `images.*` 是 X 那一組（沒簽過），而 `set` 已經是下一個：
  - 第 4 步 `diff` 不是空的；
  - 這一組沒簽過 → **每一版都拒簽**，直到下一組的 PR②，或者 revert 那個 PR②。
- §11 沒有這一列。修正：補一列，並寫明出口（revert PR②，或等下一組）。

**m10：design（第六輪 m12 仍在）。PR① 之後、PR② 之前，換成不帶 `-s` 的 tag 不會被擋**
- 一致性規則第 3 條只禁止 `-s<k>`。v7 把檢查提早到 PR①，所以可以順便收緊：沒有 `images.*` 時，IMAGE 集合必須正好等於凍結的舊集合（`1.7.13-arm64` 那三個）。這樣決定 4 的「不匹配在建置時擋」在這段時間也成立。
- T-L2 加一列。

---

## 第六輪 B 的發現逐條核對

| 第六輪 | 結果 |
|---|---|
| MAJOR-1：編譯檢查比 `set`，換組期間編不出、簽不出 | ✅ 修好。§4.4a 不再比 `set`；R11 第 4 步對已簽的同一組放行；有 S'、§11 兩列、§17 第 8 點、T-L2(a)、T-S6。⚠️ 新規則的鍵太寬（新 MAJOR-2）；B 還沒簽就換組的情況沒有列（m9）；flow.mmd 的 note（m5） |
| MAJOR-2：符號連結、資料讀取繞過下限 | ⚠️ 部分。工作樹這一層靠構造成立了：sparse checkout、非 cone 模式、`find -type l`、第 4a 步檢查 mode、T-O7。可是 `.git`（`git show`）與根目錄的 `.gitattributes` 仍然讓下限外的內容進來；job 的設定（checkout `with:`、`container:`、`shell:`、action 的身分）沒有鎖住；`git ls-files` 的斷言照字面做不出來（新 MAJOR-1） |
| MAJOR-3：SBOM 沒有證明 | ✅ 主體修好。attest 用 ID 下載兩個 artifact，對三份 SBOM 做證明；發布腳本驗；R11 第 7 步驗；`record()` 記；`cve-collect` 比紀錄雜湊。發布腳本仍是 `gh run download <run>`，但每個檔都驗證明，所以可以接受。⚠️ 沒有檢查一一對應（m1）；token 在兩次簽章之間仍能讓報告看不到（m2，§15 說得太多）；鍵的命名（m3） |
| MAJOR-4：增量建置不重跑 | ✅ 修好。`PKG_FILE_DEPENDS` 我對過了：`package.mk:114` 把它算進 `.prepared_<md5>` 的名稱，`depends.mk:14` 的 `find_md5` 用路徑＋mtime，`:156` 是 `rdep`。T-L2 在已建過的樹上做，有負對照。⚠️ 檢查腳本本身沒被追蹤（m7） |
| m1：`--literal-pathspecs` | ✅ §4.5 一律寫 `git --literal-pathspecs log`／`diff` |
| m2：第 10 步的後備可被強迫走到 | ✅ log 有雜湊而檔不在 → 拒簽；T-S3 有這一列 |
| m3：R11 沒重做編譯檢查 | ✅ 第 11 步，有沒有 `payload-images/` 都跑。⚠️ 兩份實作（m7） |
| m4：`field/ots-wsl-*` 的讀者 | ❌ 仍然只寫「實作時對齊」（m3） |
| m5：沒有 `ots_set` 就當 `none` | ⚠️ 轉成 §16 的殘餘，照實寫了 |
| m6：token 能改 `cve-collect.py` | ⚠️ §16 照實寫了；T-K1 沒加「token 推 `scripts/cve-collect.py`」那一列 |
| m7：lint 的洞 | ⚠️ 部分。`vars`、`secrets` 只在 `run:`／`env:` 禁止；`BUILDKIT_*` ✅；attest 的輸入 ✅，但和 `subject-path` 打架；composite action 沒寫（m4）；更多洞見 MAJOR-1 第 3 點 |
| m8：R1 第二段的寫法、`--full-history` | ❌ 沒處理（m6） |
| m9：CI 腳本放在下限裡 | ✅ 分成 `ots-build/`（下限）與 `ots-check/`。我確認過：`ots-check` 只能讓 attest 失敗（reader-test 的 `overwrite` 會刪掉原本的 artifact，attest 以 ID 下載就失敗，fail-closed），碰不到被證明的位元組 |
| m10：reader-test 的斷言不在下限裡 | ⚠️ §4.1 說了 reader-test 會執行下限外的程式；但沒寫明「T-O5、T-O6 的結果不受下限保護」 |
| m11：有條件安裝 | ✅ 改成保留條件，但第 3 條規則（沒有 `images.*` 就不准 `-s<k>`）擋住「不小心刪掉 `images.*`」。`check-payload-manifest.sh:59-63` 的正則讀不到 `images.$$f`，要改；§4.4a 有寫成實作細節 |
| m12：PR③ 之前換成不帶 `-s` 的 tag | ❌ 仍在（m10） |

v7 的修正沒有弄壞更早的修正：
- 第 9 步、第 10 步、R1 的起點都讀擁有者的 log（`Ctx.log` 是本機路徑，`release_sign.py:228`）；
- attest 以 ID 下載；
- 四個清單檔的證明與述詞；
- dockerd 版本三者相等。

只有一處受影響：第 4 步新的放行規則，讓 R1 的起點規則可以被移動（MAJOR-2）。

## 重點逐項（題目給的 a–f）

- **(a) 下限是否靠構造成立**：工作樹這一層 ✅。`.git`、屬性、job 設定、action 身分 ❌（MAJOR-1）。build job 還碰得到、但下限管不到的東西：
  - runner 映像（R-a，照實列為殘餘）；
  - `$GITHUB_EVENT_PATH`：dispatch 沒有 inputs，而且 lint 禁止 `inputs`，所以沒有可被操縱的內容；
  - 網路：只能靠 R1 審查（MAJOR-1 修正第 5 點）。
- **(b) 第 4 步的新規則**：
  - X22 → MAJOR-2；
  - X9：能改本機的 log 與 `release_sign.py`，原本就是 §16 的殘餘；
  - 發布 token 持有人：碰不到擁有者的 log，所以單靠 token 不能偽造「已簽過」✅。
  - 和第 9、10 步沒有衝突。
- **(c) SBOM**：從產出、證明、發布、第 7 步、`record()`、`cve-collect` 整條都接上了。缺一一對應（m1）、§15 說得太多（m2）、鍵的命名（m3）。
- **(d) 編譯時的檢查**：
  - `PKG_FILE_DEPENDS` ✅；
  - PR① 就有 ✅；
  - 不比 `set` ✅；
  - 四檔同一組只比 source 與 tags，其餘交給 R11 第 2 步的「同一個 run」，可以接受；
  - 第 11 步 ✅（兩份實作，m7）。
- **(e) `ots-build` 與 `ots-check` 的拆分**：`ots-check` 影響不到被證明的位元組 ✅。
- **(f) S' 與 §11**：S' 成立；沒認領的那一列，原因字串不對（m8）；B 還沒簽就換組（m9）。

## 停止規則

這是擁有者定結構後的**第四輪**（第 4–7 輪）。被證明映像的輸入範圍這個機制仍然有 design MAJOR（MAJOR-1）。照實說：

- **兩條 MAJOR 都在擁有者的結構內**，也都在決定 5 裡面。沒有一條說明「結構 ①＋R11 驗證明＋決定 4、5」行不通。
  - MAJOR-1 是決定 5 的構造**還沒做完**：工作樹之外還有 `.git`、屬性與 job 設定。修法全是決定 5 的延伸：刪 `.git`、對 blob 雜湊、白名單、擁有者持有的 action 清單。專案的 `cve-collect.py` self-check 已經是白名單的寫法。
  - MAJOR-2 是 v7 新加的一條規則，鍵取得太寬。修法是一個條件。
- **共同點**（給擁有者）：第六輪之後的修法把「構造」理解成「工作樹的檔案清單」。可是 build job 的 materials 還包括 `.git`、job 設定、action 的程式。這不是又一次列舉的漏洞，而是構造的邊界畫小了。修正第 1–3 點把邊界畫成「job 執行時能讀到的全部」，網路明確列為殘餘。
- 建議：擁有者若同意 MAJOR-1 修正第 1–5 點與 MAJOR-2 修正第 1–2 點的寫法，作者照改後**不必再開一輪完整的審查**，只需確認這兩處的文字與 T-O7、T-O4、T-S6、T-S2 加的列，就可以凍結。其餘 MINOR 都可以進實作 PR 的清單，各附測試。

## 判定

**REJECT**。兩條 design MAJOR 都很窄，都在結構內，修法明確。改完後建議只確認那兩處就凍結。
