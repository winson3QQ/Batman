# 審查 A：`405-card-ots-design-v8.md`（第八輪，窄確認：只審 §000 的兩條 MAJOR 與 T-O4、T-O7、T-S2、T-S6）

審查者 A。只讀：沒有改任何 repo、沒有 commit、沒有碰裝置。對象：Batman `design/405-card-ots` @ `9de92439`。證據：`scripts/lib/release_sign.py`（`c.prev` `:253`、`:333`；`r1_start` `:318-336`；`record()` `:764-791`）、Batman 根目錄 `.gitattributes`。另在暫存目錄（不在任何專案內）建了兩個小 repo，用 git 2.53 實跑 sparse checkout、`ls-files -t`、`hash-object --no-filters`、`check-attr -a --source`、`ls-tree` 對「父目錄是連結」的輸出（見第 1 節）。

**判定：APPROVE-WITH-CHANGES**。兩條第七輪 MAJOR 在結構上都關了；沒有新的 design 級發現。剩下的 m1–m7 都是 implementation detail（一個條件、一條規則），各附一個會抓到它的測試。其中 m1、m3 照字面實作會讓**每一次**簽章或 lint 都失敗，所以那兩個正向測試臂必須在實作 PR 裡先寫出來。

---

## 1. 本輪自己核對過的事實

- **`c.prev` 是擁有者 log 的最後一筆**：`release_sign.py:333` `c.prev, c.start = last, last["fw"]`；`:334-335` 要求 log 最後一筆和 records 最後一筆逐字相同。所以第 4 步的「上一版那一組」讀的是 token 改不到的來源。✅
- **`record()` 的 log 行和 `record.json` 是同一行**（`:771-791`），`sha256` 是以檔名為鍵的字典。v8 加的四個清單檔雜湊與 `ots_set`、`ots_source_commit` 會跟著進 log。✅
- **Batman 根目錄 `.gitattributes`**（目前 HEAD）：
  ```
  * text=auto eol=lf
  *.sh    text eol=lf
  *.py    text eol=lf
  ```
- **實跑 `git check-attr -a --source=<C>`**：把上面這份 `.gitattributes` 放進暫存 repo，對下限五個路徑跑：
  ```
  deploy/ots/image/Dockerfile: text: auto
  deploy/ots/image/Dockerfile: eol: lf
  scripts/ci/ots-build/fetch-pinned.sh: text: set
  scripts/ci/ots-build/fetch-pinned.sh: eol: lf
  .github/workflows/ots-images.yml: text: auto
  .github/workflows/ots-images.yml: eol: lf
  ```
  每個下限路徑都**有**屬性（見 m1）。
- **實跑 non-cone sparse checkout**（下限三條）：
  ```
  find . -path ./.git -prune -o -print:
    .  ./.github  ./.github/workflows  ./.github/workflows/ots-images.yml
    ./deploy  ./deploy/ots  ./deploy/ots/image  ./deploy/ots/image/Dockerfile ...
    ./scripts  ./scripts/ci  ./scripts/ci/ots-build  ...
  ls-files -t:  S .gitattributes / H .github/workflows/ots-images.yml / H deploy/ots/image/Dockerfile /
                H deploy/ots/image/set / S feed/x / H scripts/ci/ots-build/...
  hash-object --no-filters vs blob: 五個檔全部 EQ
  ```
  `H` 項正好等於 `ls-tree -r --name-only HEAD -- <下限>`，這一條斷言可實作。✅ `find` 那一條照字面會失敗（見 m2）。
- **根目錄 `.gitattributes` 加 `deploy/ots/image/Dockerfile eol=crlf`，再做 sparse checkout**：根目錄的 `.gitattributes` 雖然沒有 checkout（`S`），git 仍然從 index 套用它。工作樹變成 `FROM x\r\n`，`hash-object --no-filters` = `24de525d…` ≠ blob `280c0670…`。斷言抓得到。`check-attr` 輸出 `eol: crlf`，和正常的 `eol: lf` 分得開。✅
- **父目錄是連結**：`deploy/ots` 是 120000 指向 `../real`，`git ls-tree -r HEAD -- deploy/ots/image` 什麼都不印，rc = 0。第 4a 步的「每個下限路徑至少列出一項」是必要的，而且有效。✅

---

## 2. 第 1 項：A-M1＝B-MAJOR-2（R11 第 4 步、降版旗標、R1 起點與標記）

### 2.1 第七輪的兩個情境關了嗎

**(i) 退回有 CVE 的舊組**（我第七輪 M1 的情境：log 有 v10＝`s1`、v11/v12＝`s2`，PR 把 `images.*` 改回 `s1`）
- 第 4 步：`c.prev` 是 v12，帶 `s2` → 不是上一版那一組；`s1` 在 log 裡更早被簽過 → **降版，拒簽**，除非給 `--allow-ots-set-downgrade`（§4.5 `:375-380`）。
- 有人連下限一起 revert，使 `s1.commit..pin` 的淨差為空：第 4 步第一臂通過，但第 10 步看到 `k` 從 2 變 1，同樣要求 `--allow-ots-set-downgrade`（`:364`）。兩條獨立的路都會擋。
- R1 第三段在這種情況下標「降版」，不再標「下一組在準備」（`:401`）。
- **關了。** ✅

**(ii) 在別的 commit 偽造同位元組的清單，把 R1 的 OTS 段收成一行**
- 收成一行只發生在 S'，而 S' 要求 `c.prev` 的**四個**清單檔雜湊都相同、`ots_source_commit` 也相同。`images.source` 帶 `commit=`、`run=`、`attempt=`，別的 commit 或 run 產出的 `images.source` 雜湊一定不同，所以不會被當成 S'。
- 不是 S' 時，第一段從「那一組第一次被簽」的 commit 印到 `commit`，攻擊者在這段的下限變動會被列出來。
- 更根本的一點：`images.sha256` 位元組相同，就表示三個 tar 的位元組相同（card405 對 tar 比雜湊），所以這條路換不了任何要上卡的位元組。
- **關了。** ✅ 留一個副作用，見 m4。

### 2.2 正常流程有沒有被誤擋、誤放

| 序列 | v8 的結果 | 判斷 |
|---|---|---|
| S'：v10 簽 `s1`；PR 改輸入並換 `set` 為 `s2`；v11、v12 是 OS 修正 | v11：`c.prev`＝v10，三個條件都成立 → 通過。v11 的紀錄照樣寫四個雜湊與 `ots_source_commit`，所以 v12 的 `c.prev`＝v11 也成立，一路連下去。第 5 步不重跑 lint，第 10 步集合相同不要旗標 | ✅ 不誤擋 |
| S' 期間節點 dockerd 升版 | 第 6 步拒簽；§11 已列出口 | ✅ 照實寫了 |
| 第一組（log 全是 v8 之前的紀錄，沒有新鍵） | `c.prev` 沒有 `ots_set` → 當 `none` → 不是 S'；下限淨差通常為空 → 第 4 步第一臂通過。第 10 步從 `c.prev["feed"]` 讀到 `1.7.13-arm64` → 要 `--allow-ots-image-change`；上一版沒有 `-s<k>`，不比 `k`，不會誤報降版。R1 起點：log 裡沒有 OTS 組 → 完整歷史 | ✅。前提是實作把「缺鍵」當成 `none`，用 `.get`，不能丟 `KeyError`。T-S5 第三臂與 T-S2「log 裡沒有任何 OTS 組」都用沒有新鍵的 log 驅動，抓得到 |
| 第一組綁進 main 但還沒簽，`set` 又換了（B-x） | `c.prev` 沒有這一組；下限有變 → 拒簽，訊息寫出口 | ✅ §10、§11 有列，T-S6(e) |
| B-x 的出口：revert PR②（回到上一版那一組） | `c.prev` 的三個條件成立 → S' 通過，第 10 步集合相同 | ✅ |
| `s2` 已簽之後 revert PR②（現場問題，退回 `s1`） | 降版 → 要旗標；給了之後紀錄寫 `s1`。下一版 `c.prev` 就是這一筆 → S' 通過，不用每版都給旗標 | ✅。R1 起點：最近的 OTS 組是 `s2`，它的 commit 不是 `s1.commit` 的祖先 → 落到完整歷史。這是安全的方向，只是輸出比較長 |
| 重新 dispatch（N → 失敗 → N，attempt+1） | 沒有證明就沒被發布，不影響簽章 | ✅ |
| 在 `s1` 已簽之後，同名重新 dispatch | 發布腳本拒絕同名不同位元組；第 9 步也拒簽 | ✅。例外見 m4（只在位元組完全相同時） |
| S-nb：下限變了、`set` 沒換 | `c.prev` 成立 → 通過，R1 標 `set not bumped` | ✅ 符合 §10 |

### 2.3 有沒有開新洞

- S' 放行的位元組必須和擁有者本機 log 的最後一筆完全相同。X22（只有 GitHub 帳號或 token）改不到這份 log，所以沒辦法讓一組**新的**位元組走這條路。
- 降版旗標只會讓「更早被簽過、位元組也在 log 裡」的組通過，不會放行沒簽過的組。沒簽過的組在下限有變時落到「其他 → 拒簽」，沒有旗標可以繞過。
- X9 能改 log，這是既有的範圍，不是 v8 帶進來的。

結論：**沒有新洞**。只有 m4、m5 兩個分類條件要收緊。

---

## 3. 第 2 項：B-MAJOR-1（構造）

這是審查 B 的重點，我只核對「照字面能不能實作」。結構上：`.git` 被刪掉、index 比對 `H` 項、`hash-object --no-filters`、job／step 鍵白名單、`OTS_ACTIONS`。在網路以外，我沒找到能讓下限外內容影響被證明輸出的路：

- 根目錄 `.gitattributes` 由 `hash-object` 斷言擋住（第 1 節實跑）；
- `.git` 在下限內程式執行前就刪了；
- `container`、`env`、`defaults`、`shell`、`working-directory` 都不在白名單；
- action 限定在擁有者持有的清單裡。

但有三處照字面寫會失敗，見 m1、m2、m3。

---

## 4. 發現

### m1 — MINOR（implementation detail）：R11 第 4a 步「`git check-attr -a` 沒有任何屬性」在現有 repo 上每一次都拒簽

- **情境**：Batman 根目錄 `.gitattributes` 的 `* text=auto eol=lf`，以及 `*.sh`、`*.py` 的 `text eol=lf`，讓每個下限路徑都有 `text`、`eol` 兩個屬性（第 1 節實跑）。照 `:385` 字面實作，第一組那一版就會拒簽，之後每一版都一樣。
- 這兩個屬性對 LF 的 blob 不改工作樹位元組。CI 那端也實跑過：在 `eol=lf` 下 `hash-object --no-filters` 全部 EQ。
- **修正**：改成拒絕清單（`eol: crlf`、`working-tree-encoding`、`ident`、`filter`，以及 `text`／`eol` 以外的任何屬性），或者白名單只放 `text: auto|set` 加 `eol: lf`。
- **另外兩件事**：
  - `check-attr --source` 要 git 2.40 以上。⚠️ 簽章電腦的 git 版本要列進 R11 的工具檢查；版本不夠時拒簽，並印出原因。
  - 擁有者 clone 的 `info/attributes` 或 `core.attributesFile` 也會被讀進來。這屬於 fail-closed，照實寫即可。
- **測試**：T-O7 加正向臂：對**帶現有根目錄 `.gitattributes` 的樹**，第 4a 步通過。現有的 `eol=crlf` 負向臂保留。

### m2 — MINOR（implementation detail）：CI 斷言「`find . -path ./.git -prune -o -print` 每一項都在下限內」照字面每次都 FAIL

- **情境**：`find` 會印出下限的祖先目錄：`.`、`./deploy`、`./deploy/ots`、`./scripts`、`./scripts/ci`、`./.github`（第 1 節實跑）。它們不在下限內，所以斷言每次都失敗。這和第七輪 `git ls-files` 斷言是同一類錯誤。
- **修正**：只看 `-type f -o -type l`（連結另外要求為空），或明確允許下限的祖先目錄。
- **測試**：T-O7 已有正向臂「用真的 sparse checkout，斷言通過」，會抓到這一點。斷言步驟是 lint 比對全文的固定內容，改它也要同步改 lint 的那份全文。

### m3 — MINOR（implementation detail）：整檔 `${{ }}` 白名單排除了 `steps.*.outputs`，build job 輸出不了 `artifact-id`

- **情境**：§4.1 `:71` 只准 `needs.build.outputs.*`、attest 的 `if:`、`runner.temp`。但 build job 要把兩個 artifact ID 交給 attest job，唯一的寫法是 job 層的 `outputs: images: ${{ steps.<id>.outputs.artifact-id }}`。照字面，lint 會拒絕這個 workflow 本身；實作的人為了讓它變綠而放寬時，很容易放成 `steps.*` 全准。
- **修正**：只多准 build job 的 `outputs:` 底下、正好兩個 `steps.<upload 步驟 id>.outputs.artifact-id`。
- **測試**：T-O4 加正向臂：**實際的 `ots-images.yml` 通過 `lint_ots_images`**。負向臂：`run:` 或 `with:` 裡出現 `steps.` → 失敗。

### m4 — MINOR（implementation detail）：「同一個 set 有兩個不同的 `ots_source_commit` → 拒簽」只看 log，不含這一次；可能在 log 裡留下一筆，之後每一版都被擋

- **情境**：同名、在**另一個 commit** 重新 dispatch，而且三個 tar 的位元組剛好完全相同（可重現建置）。發布腳本把它當「相同 → 只補缺」；PR② 換成新的 `images.source`；`commit..pin` 下限淨差為空 → 第 4 步第一臂通過；第 9 步只比 `images.sha256` → 通過；R1 的規則只看 log（`:399`），log 裡只有一個 commit → 通過。`record()` 寫入之後，log 裡同一個 set 就有兩個 `ots_source_commit`。從下一版起 R1 每一版都拒簽，出口只有手改擁有者的 log。
- **可達性**：OTS 映像用 pip、apt 建，沒有 `SOURCE_DATE_EPOCH`，實際上幾乎不可能位元組相同。沒有安全後果，因為 tar 位元組相同。
- **修正**：在第 9 步做這條檢查，**把這一次也算進去**：log 裡同名的紀錄，`ots_source_commit` 必須等於這一版 `images.source` 的 `commit`，否則現在就拒簽。這樣 log 永遠不會有兩個。
- **測試**：T-S6(c) 加「下限淨差為空」的那一臂。照 v8 字面這一臂會通過，修正後應拒簽，正好是負對照。

### m5 — MINOR（implementation detail）：降版分支的分類，set 名稱＝`c.prev` 的 set 但雜湊不同時

- **情境**：§4.5 `:380` 的「這一組在 log 裡**更早**被簽過」沒有排除「和 `c.prev` 同名、但四個雜湊或 `ots_source_commit` 不同」。這種情況照字面會被歸成降版，給 `--allow-ots-set-downgrade` 就能通過，然後落進 m4 的雙 commit 狀態。
- **修正**：降版分支只在「本組 ≠ `c.prev` 的 `ots_set`」時成立；和 `c.prev` 同名但不完全相同 → 「其他 → 拒簽」，沒有旗標可以繞過。
- **測試**：T-S6 加一臂：同名、不同 run、下限有變，加了降版旗標仍然拒簽。

### m6 — MINOR（追溯表）：T-S2 的 v8 新臂沒有負對照

- T-S2 的負對照欄只有「v5：第二種情況 0 行」。v8 新加的三個臂都沒有自己的負對照：
  - 「同一個 set 兩個 `ots_source_commit` → 拒簽」，負對照應是「v7：簽得過」；
  - `set not bumped` 標記，負對照應是「v7：沒有這個標記」；
  - 「降版」標記：T-S6(b) 已有「v7 放行」的負對照，可以引用。
- **修正**：補上負對照欄。若採 m4 的修正，第一臂改成在第 9 步測。

### m7 — MINOR（訊息，可選）：退回沒有預載的舊格式不叫「降版」

- **情境**：`s1` 已簽之後 revert 第一個 PR②，main 回到 `1.7.13-arm64`、沒有 `images.*`。(B) 不跑；第 10 步只要 `--allow-ots-image-change`；因為這一版沒有 `-s<k>`，不比 `k`，訊息是一般的「換組」。
- 這不是洞：新卡不會預載任何東西，現場的處理和換組相同。但訊息應該寫「退回未證明的舊映像」，讓擁有者知道這是退回。
- **測試**：T-S3 加一臂，檢查訊息內容。

---

## 5. 第 3 項：追溯表的負對照

| 列 | 負對照 | 判斷 |
|---|---|---|
| T-O4 | `ci.yml:22` 的 `@master`、`ci.yml:447-449` 的 curl → 失敗 | ✅ 有。⚠️ 缺「實際 workflow 通過」的正向臂（m3） |
| T-O7 | v6：完整 checkout 加連結可繞過；v7：`git ls-files` 斷言在乾淨的 checkout 上也 FAIL；`rm -rf .git` 前後 `git show` 的差別 | ✅ 有，而且能鑑別（第 1 節實跑，`hash-object` 與 `ls-tree` 都確認）。⚠️ R11 第 4a 步缺正向臂（m1） |
| T-S2 | 只有「v5：0 行」 | ⚠️ v8 新臂缺負對照（m6） |
| T-S6 | (a) v6 拒簽；(b)、(c) v7 放行 | ✅ 有，而且能鑑別 v7 與 v8。⚠️ (c) 要加「下限淨差為空」的臂（m4），另加 m5 那一臂 |

---

## 6. 判定

**APPROVE-WITH-CHANGES。**

- 第七輪的 A-M1＝B-MAJOR-2 已關：退回舊組由第 4、10 步兩條路各自擋住，R1 的收合只在整組完全相同時發生。S' 期間的 OS 修正、第一組、B-x、revert PR② 都照預期運作。
- B-MAJOR-1 的結構，在網路以外沒找到洞。
- m1–m7 都是 implementation detail，各有會抓到它的測試，進實作 PR 的清單：
  - m1：T-O7 對現有 `.gitattributes` 的正向臂；
  - m2：T-O7 的既有正向臂；
  - m3：T-O4 實際 workflow 的正向臂；
  - m4、m5：T-S6 新臂；
  - m6：T-S2 補負對照；
  - m7：T-S3 訊息臂。
- m1、m3 照字面實作會讓每次簽章或 lint 都失敗，實作時要先寫那兩個正向臂。

就我這邊，可以凍結。
