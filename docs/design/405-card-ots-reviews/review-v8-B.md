# #405 A 組設計 v8（`405-card-ots-design-v8.md`）審查：第八輪（窄範圍確認），審查者 B

日期：2026-12-19。只讀：沒有改任何 repo、沒有 commit、沒有碰任何裝置。
- Batman `design/405-card-ots` @ `9de92439`（v8 commit）。
- Batman-P #108 分支 @ `699811f`。
- 範圍（擁有者決定 6）：只確認 §000 的兩條 MAJOR，以及 T-O4、T-O7、T-S2、T-S6 的負對照。重點放在第 2 項，也就是 §4.1 的構造與 R11 第 4a 步。其他段落不重審；決定 1–6 不重開；「網路」是已接受的殘餘，不算發現。

## 判定：APPROVE-WITH-CHANGES

- **兩條 MAJOR 的結構都成立**。沒有新的 design BLOCKER 或 MAJOR。
- 有一條 **MAJOR 等級的 implementation detail**（I-1）：照字面實作的話，**每一次** OTS 簽章都會被拒。原因是 R11 第 4a 步要求「`check-attr` 沒有任何屬性」，可是 Batman main 的根目錄 `.gitattributes` 第一條規則就是 `* text=auto eol=lf`。修法是一個條件（改成允許清單），附一個用真實 `.gitattributes` 的正對照。
- 其餘是 MINOR：
  - 白名單的範圍：workflow 頂層的鍵與 attest job 沒有被涵蓋；
  - 一條和網路同類、但不經網路的管道要寫進殘餘：runner 提供、可在 commit 之外修改的資料；
  - 幾處「照字面寫會每次 FAIL」的斷言：`find` 列出的祖先目錄、`steps.*` 運算式；
  - 降版那一支的身分比對；
  - 「同一組兩個 `ots_source_commit`」這個狀態的範圍與出口。
- 這些都是條件或規則上的修正，結構與介面不動，不需要再開一輪。每一項都附了會抓到它的測試。

---

## 讀過、核對過的

- 設計 v8：§000 全文；§4.1；§4.5 第 4、4a、5、9、10 步、R1、`record()`；§10、§11 中 S'、B-x、降版這幾列；§15、§16；§18 的 T-O4、T-O7、T-S2、T-S3、T-S6。
- `scripts/lib/release_sign.py`：
  - `:222-278`：`Ctx`、`file_at`；
  - `:300-347`：`r1_start`。`c.prev = log[-1]`；起點必須是 `commit` 的祖先，所以 log 是單一一條線，沒有平行的維護分支；
  - `:39-52`：只用標準函式庫，沒有 YAML 解析器；
  - `:623-664`：`lint_workflows` 是正規表示式的文字規則。
- Batman main 的根目錄 `.gitattributes`（commit `1f09c95a`）：`* text=auto eol=lf`，`*.sh`、`*.py` 是 `text eol=lf`。整個樹只有這一個 `.gitattributes`。
- 對照的先前做法：Batman-P `.github/workflows/cve-report.yml:20-29`，用 sparse checkout、`persist-credentials: false`、非 cone 模式。
- **本機實驗**：在暫存目錄裡建一個 git repo（git 2.53），沒有碰任何專案 repo。根目錄放和 Batman 相同的 `* text=auto eol=lf`，再以非 cone 模式 sparse checkout 下限的三個路徑。
  - (1) `find . -path ./.git -prune -o -print` 列出 `.`、`./.github`、`./.github/workflows`、`./deploy`、`./deploy/ots`、`./scripts`、`./scripts/ci`，也就是下限的**祖先目錄**，加上三個檔。
  - (2) `git ls-files -t`：下限內三個檔是 `H`；`.gitattributes`、`feed/…`、`scripts/ci/ots-check/…`、`deploy/ots/ots.manifest` 是 `S`。`H` 的集合**等於** `git ls-tree -r --name-only HEAD -- <下限>` ✅。
  - (3) `hash-object --no-filters` 三個都等於 blob ✅。根目錄加一行 `deploy/ots/image/Dockerfile text eol=crlf` 之後，磁碟上是 `FROM x\r\n`，`hash-object` 是 `24de525…`，blob 是 `280c067…`，**不同**，斷言會 FAIL ✅。
  - (4) 刪掉 `.git` 之後，`git show HEAD:feed/helper.sh` 印出 `fatal: not a git repository` ✅。
  - (5) `git check-attr -a --source=HEAD -- deploy/ots/image/Dockerfile` 印出 `text: auto`、`eol: lf`；`.sh` 檔印出 `text: set`、`eol: lf`。也就是說，用 **Batman 現在的 `.gitattributes`，「沒有任何屬性」不會成立**（I-1）。
  - (6) 工作樹裡的 `.gitattributes` 改成 `* filter=evil`，`--source=HEAD` 的結果不變。所以 `--source` 讀的是 tree，不是工作樹 ✅。
  - (7) 寫一個 `.git/info/attributes`，內容 `* !text !eol`，`check-attr -a --source=HEAD` 的輸出變成**空的**。本機 clone 的 info/attributes 能把 tree 裡的屬性藏起來（m4）。

---

## 第 1 項：A-M1＝B-MAJOR-2（R11 第 4 步只放行上一版那一組）

**結論：✅ 第七輪的兩個情境都擋住了；OS 修正在 S' 期間照常能簽。**

- **退回有 CVE 的舊組**：`c.prev` 是 `log[-1]`（`release_sign.py:332`），所以「上一版那一組」只有一個。帶 `s1`、而上一版是 `s2`，就不符合 S'，落到「log 裡更早簽過 → 降版」→ 要 `--allow-ots-set-downgrade`。第 10 步也會因為 `k` 變小，印「降版」並要同一個旗標。T-S6(b) 有寫。
- **在別的 commit 偽造同位元組清單**（我第七輪的 MAJOR-2）：`images.source` 帶 run、attempt、commit，所以它的雜湊一定和上一版不同，`ots_source_commit` 也不同 → 不是 S' → 拒簽。T-S6(c) 有寫。
- **v8 新加的 R1 起點規則**（「那一組**第一次**被簽」的 `ots_source_commit`），補上了第七輪攻擊的另一個變形。下面在 I 的情境裡說明：攻擊者如果讓第 4 步走「相等」那一支，而不是 S'，惡意 commit W 仍然會出現在 R1 第一段。這一點我核對過。
- **S' 期間的 OS 修正**：log 是單一一條線，`c.prev` 一定是上一版；S' 的三個條件在「上一版那一組被原樣帶著」時一定成立。所以連續好幾版的 S' 都通過。第 5 步在 S' 時不重跑 lint，所以 pin 上的 lint 規則變嚴，也不會卡住上一組。
- 剩下兩點，都是 MINOR，見 m5、m6：降版那一支沒有寫要比對什麼身分；「同一組兩個 `ots_source_commit`」這個狀態在第 4 步「相等」那一支仍然可能產生。

## 第 2 項：B-MAJOR-1（§4.1 構造、R11 第 4a 步）

### 不經網路，還有沒有下限外的內容能影響被證明的產出？

逐條核對 build job 在執行時讀得到的東西：

| 管道 | v8 | 結果 |
|---|---|---|
| 工作樹裡下限外的檔 | sparse checkout ＋ `find` 斷言 | ✅ 擋住（實驗 (1)、(2)） |
| `.git` 物件庫（`git show HEAD:…`） | 斷言完之後 `rm -rf .git` | ✅ 擋住（實驗 (4)）。`--filter=blob:none` 時根本沒有 blob ⚠️，兩種情況結果一樣 |
| 根目錄 `.gitattributes` 的轉換（`eol`、`ident`、`working-tree-encoding`、`filter`/lfs） | CI 端 `hash-object --no-filters` 和 blob 比 | ✅ 擋住（實驗 (3)）。R11 端照字面做不到（I-1） |
| checkout 的 `ref:`、`repository:`、`fetch-depth:`、`token:` | `with:` 正好三個鍵；`HEAD`＝`$GITHUB_SHA` | ✅ |
| build job 的 `container:`、`env:`、`defaults:`；step 的 `shell:` | job 與 step 的鍵用白名單 | ✅ 只限 build job。**workflow 頂層的 `env:`、`defaults:` 也會套用到 build job，沒有被涵蓋**（m1） |
| action 的程式碼 | `OTS_ACTIONS`，擁有者持有 | ✅。第二層要靠一個檢查才成立，現在只是「列出來」（m3） |
| `vars`、`secrets`、`github.event.` 運算式 | 整個檔只准三種 `${{ }}` | ✅。另外缺 `steps.*`（I-2） |
| **runner 提供、可在 commit 之外修改的資料**：`$GITHUB_EVENT_PATH` 的 `repository` 物件（description、homepage、topics 等，在設定頁改，不是 commit）、`GITHUB_ACTOR`／`GITHUB_TRIGGERING_ACTOR` | 沒有提到 | ⚠️ 不經網路的管道（m2）。前提是下限內的程式**刻意去讀**，而這樣的程式在 R1 看得到，所以性質和「下限內的程式連網」相同。照決定 6 寫進殘餘就夠，另外加一條 lint 規則 |
| runner 映像、`/etc/docker/daemon.json`、`~/.docker/config.json` | R-a | 已接受的殘餘，不是發現 |
| attest job 的 `container:`、`run:` step | 沒有白名單 | ⚠️ 不經 build job、可在 commit 之外修改的內容（registry 上的 tag）會進到**持有 `id-token` 的** job（m1） |

**結論**：只要下限本身的內容是審過的、沒有惡意的（R1 的前提），**不經網路**而能把下限外的 **repo 內容**帶進被證明產出的管道，v8 都關掉了。剩下的都屬於以下兩類之一：
- 下限的內容本身寫成「去讀別的東西」，這在 R1 看得到，和網路殘餘同類（m2）；
- 白名單沒涵蓋到的設定位置，修法是規則（m1）。

**沒有 design MAJOR。**

### 每一條斷言照字面寫，做得出來嗎？

- `git rev-parse HEAD` 等於 `$GITHUB_SHA`：✅（用環境變數，不是 `${{ github.sha }}`，所以不違反 `${{ }}` 的規則）。
- `find` 的每一項都在下限內：**照字面會 FAIL**。`.`、`./deploy`、`./deploy/ots`、`./scripts`、`./scripts/ci`、`./.github`、`./.github/workflows` 都不在下限內（實驗 (1)）。這和第七輪 `git ls-files` 是同一類的陷阱（I-3）。
- `ls-files -t` 的 `H` 等於 `ls-tree`：✅（實驗 (2)）。實作時用 `-z`，避免 `core.quotePath` 的差異。
- `hash-object --no-filters` 等於 blob：✅（實驗 (3)）。
- `rm -rf .git`：✅（實驗 (4)）。工作目錄的上層不是 git repo。
- R11 第 4a 步：
  - mode 與「每個下限路徑至少一項」：✅。父目錄是連結或 gitlink 時，`ls-tree -r -- <路徑>` 是空的；我在第七輪實驗過，這一輪的設計正確利用了這一點。
  - `check-attr -a --source=<commit>` 沒有任何屬性：**照字面在 Batman 上每次都拒簽**（I-1）。另外，結果受簽章電腦本機的 `info/attributes` 與全域 attributes 影響（m4）。`--source` 要 git 2.40 以上 ⚠️。
- lint 的鍵白名單：`release_sign.py` 只用標準函式庫，YAML 是用正規表示式讀的（`:623-664`）。YAML 的 anchor、alias、`<<:` merge key、flow 寫法（`{container: x}`）、加引號的鍵，都能讓文字比對看不到 `container:` 之類的鍵（⚠️ GitHub Actions 支援 anchor 的現況，實作時確認）。照字面「鍵的白名單」做不嚴（m1 的第 3 點）。

## 第 3 項：測試的負對照

| 列 | 結果 |
|---|---|
| T-O4 | ⚠️ 新規則的輸入都列了（`ref:`、`fetch-depth:`、`persist-credentials`、`${{ vars.`、`container:`、`env:`、`shell:`、`OTS_ACTIONS`、`run:` 呼叫 `git`、`needs.reader-test`）。負對照欄只寫了 `ci.yml` 的舊違規；**每條新規則應該寫「v7 的 lint 對同一個輸入會通過」**。另外缺兩樣：**正對照**（真的 `ots-images.yml` 要通過 lint，這會抓到 I-2）；以及 m1 的頂層、attest job、YAML anchor 這幾列 |
| T-O7 | ✅ 大致齊全：用真的 sparse checkout 的正對照；v7 寫法的 `ls-files` 斷言作負對照；連結、gitlink、父目錄是連結；`eol=crlf`；刪掉 `.git` 之後 `git show` 失敗、v7 讀得到。⚠️ 缺一列：**R11 第 4a 步要在 Batman main 真實的 `.gitattributes` 上通過**（正對照，會抓到 I-1）；CI 端的測試 fixture 也要用這份檔（會抓到 I-3） |
| T-S2 | ⚠️ 新加的列（同一組兩個 `ots_source_commit` → 拒簽；三種標記；`--full-history`）沒有各自的負對照。應寫：v7 不拒簽；不加 `--full-history` 時旁支的兩個 commit 不會出現 |
| T-S6 | ✅ (a)–(e) 都有，負對照寫明「v7：(b)、(c) 放行；v6：(a) 拒簽」。建議加 (f)，見 m5、m6 |

---

## 發現

### I-1（MAJOR，implementation detail）：R11 第 4a 步「`check-attr` 沒有任何屬性」在 Batman 上一定拒簽

- **情境**：PR③ 照 §4.5 第 4a 步寫。第一次簽帶 OTS 的版本時，`git check-attr -a --source=<commit> -- deploy/ots/image/Dockerfile` 印出 `text: auto`、`eol: lf`，`.sh`、`.py` 檔印出 `text: set`、`eol: lf` → 拒簽。根目錄 `.gitattributes`（`1f09c95a`，為了修 CRLF shebang 加的）不能拿掉，而 `-text` 這類寫法也會被 `-a` 列成 `text: unset`，所以沒有辦法做到「沒有任何屬性」。
- **證據**：Batman main 的 `.gitattributes` 第 4–6 行；本機實驗 (5)；設計 §4.1 第 4 點、§4.5 第 4a 步。T-O7 的 fixture 沒有規定要用真實的 `.gitattributes`，所以測試抓不到。
- **修法**：條件改成**允許清單**，清單外一律拒簽。
  - 允許：`text`（set、auto、unset）、`eol: lf`、`diff`、`merge`、`binary`。在 Linux checkout、`eol=lf` 時，這些都不改變磁碟上的位元組。
  - 拒簽：`eol: crlf`、`crlf`、`ident`、`filter`、`working-tree-encoding`，以及任何不認得的屬性。

  CI 端的 `hash-object --no-filters` 仍然是主要的關卡，這一條是簽章端的對應檢查。
- **測試**：T-O7 加一列：用 Batman main 真實的 `.gitattributes` → R11 第 4a 步通過（正對照）；把它加上 `filter=x`、`ident`、`working-tree-encoding=UTF-16`、`eol=crlf` → 各自拒簽。負對照：照 v8 字面「沒有任何屬性」的寫法，正對照那一列就會拒簽。

### I-2（MINOR，implementation detail）：「只准三種 `${{ }}`」漏了 build job 的 `outputs`

- build job 的 `outputs:` 要寫 `${{ steps.<upload>.outputs.artifact-id }}`，attest job 才拿得到 artifact ID。照 §4.1 的字面，這一行違規，所以真的 workflow 永遠過不了 lint。
- 修法：只在 build job 的 `outputs:` 底下，允許 `steps.<upload step id>.outputs.artifact-id`。
- 測試：T-O4 的正對照，也就是真的 `ots-images.yml` 要通過 lint。

### I-3（MINOR，implementation detail）：`find` 斷言會列出下限的祖先目錄

- 照字面「`find` 的每一項都在下限內」，在一個乾淨的 sparse checkout 上就會 FAIL（實驗 (1)）。這和第七輪的 `ls-files` 是同一種陷阱，最可能的結果是實作的人把斷言放寬。
- 修法：允許的集合是「下限內的檔」加上「`.`」再加上「每個下限路徑的祖先目錄」，用目錄與檔分別比對。連結一律不准。
- 測試：T-O7 現有的「真的 sparse checkout → 通過」那一列，fixture 用和下限相同的路徑深度就會抓到。

### m1（MINOR，design：安全；修法是規則）：白名單沒有涵蓋 workflow 頂層的鍵與 attest job，而且用正規表示式做不嚴

1. **頂層的 `env:`、`defaults:`** 會套用到 build job。舉例：`defaults: run: shell: "bash --noprofile --norc -c true {0}"`，固定全文的斷言步驟與 `rm -rf .git` 就**沒有真的執行**，下限內的程式又讀得到 `.git`。這行字在下限裡，R1 看得到；但 §4.1 說 job 設定是白名單，這裡正是白名單要防的那種失誤。
2. **attest job** 持有 `id-token: write`，卻沒有鍵的白名單：
   - `container: image: x:latest`：registry 上可以在 commit 之外改的內容，會在 attest 步驟的同一個檔案系統裡執行，例如映像裡的 `/etc/ld.so.preload`；
   - 一個 `run:` step：可以在下載之後、證明之前換掉檔案。

   reader-test 不需要（它碰不到被證明的那一份）。
3. **YAML 的 anchor、alias、`<<:`、flow 寫法、加引號的鍵**，能讓正規表示式看不到被禁止的鍵（`release_sign.py` 只用標準函式庫）。
- **修法**：
  - 頂層的鍵只准 `name`、`run-name`、`on`、`permissions`、`concurrency`、`jobs`；
  - attest job 套用和 build job 相同的鍵白名單，而且不准 `run:` step；
  - 整個檔不准出現 `&`、`*` 開頭的 anchor 與 alias、`<<:`，以及 `{` 開頭的 mapping。或者在 lint 裡用一個小的、限定子集的解析器。
- **測試**：T-O4 加這幾列。負對照：v8 的 lint 對同樣的輸入會通過。

### m2（MINOR，design：殘餘的範圍）：不經網路、可在 commit 之外修改的 runner 資料，要寫進殘餘

- `$GITHUB_EVENT_PATH` 裡 dispatch 事件的 `repository` 物件（description、homepage、topics），以及 `GITHUB_ACTOR`，都是 X22 能在設定頁改、而**不留下 commit** 的內容。下限內的程式只要去讀，就能做到「改、建、改回」，而且不經網路。
- 前提是下限的程式刻意去讀，這在 R1 看得到，所以和網路殘餘同類，不是 MAJOR。
- **修法**：
  - §16「網路」那一列改寫成「網路，以及 runner 提供、可在 commit 之外修改的資料（事件內容、actor）」；
  - lint 加一條：`scripts/ci/ots-build/` 不准出現 `GITHUB_EVENT_PATH`、`GITHUB_ACTOR`、`GITHUB_TRIGGERING_ACTOR`。
- 測試：T-O4 加一列。

### m3（MINOR，implementation detail）：composite action 的第二層要有一個檢查，不能只是「列出來」

- 第一層用 40 hex 釘住，所以 `action.yml` 的內容是固定的。可是如果第二層寫的是 tag，第二層的程式碼就是可以變的，而且在下限之外。
- 修法：改 `OTS_ACTIONS` 的那個 PR 附一個測試：取每個 composite action 在那個 SHA 上的 `action.yml`，裡面每一個 `uses:` 都是 40 hex，而且都在 `OTS_ACTIONS` 裡（遞迴檢查）。
- 測試：T-O4 加一列。負對照：放一個第二層用 tag 的 fixture，測試要失敗。

### m4（MINOR，implementation detail）：簽章端的 `check-attr` 受本機設定影響

- 簽章電腦上 clone 的 `.git/info/attributes`、`core.attributesFile`、系統層的 attributes，都會加進或**藏起** tree 裡的屬性（實驗 (7)）。
- 修法：用 `GIT_ATTR_NOSYSTEM=1`、`-c core.attributesFile=/dev/null` 執行，並要求 `info/attributes` 不存在；或者不用 `check-attr`，直接從 `ls-tree` 讀下限各層祖先目錄的 `.gitattributes` blob。另外檢查 git 版本至少 2.40（`--source` 需要）。
- 測試：T-O7 加一列。

### m5（MINOR，design：契約）：降版那一支沒有寫要比對什麼身分

- §4.5 第 4 步寫「這一組在 log 裡更早被簽過 → 降版」，沒有說「這一組」怎麼認，是只比名稱，還是比整組。如果只比名稱，給了 `--allow-ots-set-downgrade` 之後，第七輪「偽造同位元組清單」的手法還能用一次（第 9 步只比 `ots-images.sha256`）。R1 起點規則仍然會讓 W 出現，所以沒有東西被藏起來；但 log 會留下同一組的第二個 `ots_source_commit`，見 m6。
- 修法：降版也要求和**那一組第一次被簽**那一筆的四個清單檔雜湊、`ots_source_commit` 都相同；否則歸到「其他 → 拒簽」。
- 測試：T-S6 加 (f)。

### m6（MINOR，design：狀態的出口）：「同一組兩個 `ots_source_commit` → 拒簽」的範圍與時機沒有寫，而且第 4 步「相等」那一支仍然能產生這個狀態

- **情境**：X22，或我們自己的失誤（忘了換 `set`）。同一個 set 名稱在另一個 commit Y 上又建了一次，`images.sha256`、`.tags`、`.size` 都和已簽的相同（X22 讓下限的腳本照抄；或者建置剛好可以重現），`images.source` 寫 `commit=Y`。Y 之後下限沒有再變，所以第 4 步走「相等」那一支，通過；第 9 步只比 `ots-images.sha256`，也通過。
  - R1 第一段的起點是「那一組第一次被簽」的 C1，所以 C1..Y 會列出 W 與 Y ✅（第七輪的「藏起來」已經關掉）。
  - 可是 log 會記下 `s1→Y`。如果「兩個不同的 `ots_source_commit` → 拒簽」只看 log、而且看的是**全部**的 log，那麼**之後每一版都拒簽**，而且沒有設計好的出口（只能手改擁有者的 log）。
- **修法**：
  - 第 9 步改成：log 裡同名的那一組，比對**整組**（四個清單檔雜湊加 `ots_source_commit`），不同就**在這一次**拒簽（「同名不同建置：換 `set`」）；
  - R1 那一條規則限定在「當作起點的那一組」，而且把這一次的候選也算進去。

  這樣設計說的「第 4 步之後不該發生」才真的成立。
- **測試**：T-S3 加一列：下限相等、`images.sha256` 相同、`images.source` 是另一個 commit → 拒簽。負對照：照 v8 字面，這一次會簽過，之後每一版都拒簽。

---

## 結論

- 第七輪 B-MAJOR-1 與 B-MAJOR-2（＝A-M1）的實質都關掉了：
  - `.git` 刪掉了；
  - 屬性造成的位元組轉換，在 CI 端用 blob 雜湊擋住；
  - build job 的設定與 action 身分有了白名單；
  - S' 比對整組加上 commit；
  - R1 的起點改成「那一組第一次被簽」。
- 「網路」照決定 6 列為殘餘。m2 的事件資料和網路同類，只要寫進同一列。
- 剩下的發現都是條件或規則上的修正，各附會抓到它的測試：
  - I-1 必須在 PR③ 之前修。照字面寫的話，第一次簽章就會全部被拒；
  - I-2、I-3 照字面寫會每次 FAIL；
  - m1–m6。
- 擁有者決定 6 是「通過就凍結」。照上面寫的修法改完之後，我**不需要再看一輪**：I-1、I-2、I-3、m3、m4 進實作 PR 的清單；m1、m2、m5、m6 是在設計文字裡加規則、加一列殘餘，凍結時一起寫進去。

**判定：APPROVE-WITH-CHANGES**
