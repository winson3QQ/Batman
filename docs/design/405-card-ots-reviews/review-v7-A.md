# 審查 A：`405-card-ots-design-v7.md`（第七輪，確認審查：只審 §00 列出的改動段落與它們和其餘部分的交互）

審查者 A。只讀：沒有改任何 repo、沒有 commit、沒有碰任何裝置或網路服務。對象：Batman `design/405-card-ots` @ `a8ce33d9`；firmware @ `e9a4d15`（讀 `include/package.mk`、`include/depends.mk`）；Batman-P 分支 `test/108-cve-collect` @ `699811f`（讀 `cve-report.yml`）。另在暫存目錄建了一個兩檔的小 repo，實跑 non-cone sparse checkout 後的 `git ls-files`（見 m1）。

**判定：REJECT（範圍很窄）**。一條 design MAJOR（M1：v7 新的「已簽過的同一組放行」規則，放行範圍比它要解決的問題寬，讓「退回較舊、已簽過的一組」在 R11 第 4 步通過，而 R1 把它標成「下一組在準備」）。修法是一個條件加兩行訊息，在擁有者的結構內。其他都是 MINOR。照擁有者的規則，design MAJOR 未關就不能凍結；但建議下一輪只確認 M1 那一條與 §00 的對應列，不必整輪。

---

## 0. 先前技術

§3 與 prior-art 檔都在。「Round-6 redo」一段（`405-card-ots-prior-art.md:149-156`）照停止規則重做：in-toto materials、SLSA L3／hermetic、Actions sparse checkout。沒有遇到專利，設計沒有照抄特定專利方法。

一點要照實寫（併進 m1）：prior-art 自己寫「guarantee holds only if the step cannot read anything outside its materials」，而 v7 的 build job 有網路、有 git 的 promisor remote，下限外的內容**讀得到**（只是不在工作目錄）。v7 的構造保證的是「工作目錄裡只有下限、執行的程式只有下限內的」，不是 hermetic。這和 §15「R11 不保證被呼叫腳本實際做了什麼，靠 R1」一致，只是 §4.1 的措辭「下限外的檔不在 runner 的磁碟上」說得比實際強。

## 1. 本輪自己核對過的事實

- **`PKG_FILE_DEPENDS`**：firmware `include/package.mk:114` 把 `find_md5 ${CURDIR} $(PKG_FILE_DEPENDS)` 算進 `STAMP_PREPARED` 名稱；`:155` `rdep ${CURDIR} $(PKG_FILE_DEPENDS)`；`include/depends.mk:14` `find_md5` 用 `%p%T@`。設計 §4.4a 的描述正確。同一個 Makefile 建兩個套件（`batman-payload-host`、`batman-payload-ots`），兩者一起重建，無害。
- **Makefile 的相對路徑**：`feed/batman-payload-host/Makefile:156-176` 已用 `../../deploy/ots/…`；`:182-183` 另裝 `../../scripts/verify-profile.sh`（不在 `deploy/ots/`）。
- **`check-payload-manifest.sh` §3**：`:59-66` 只從 `$(INSTALL_(BIN|DATA))` 行用 `\.\./\.\./deploy/[A-Za-z0-9._/-]*` 後接空白抽來源。v7 的 `../../deploy/ots/images.$$f` 中 `$` 不在字元類別、後面也不是空白 → §3 **抽不到、靜默跳過**這一行（不紅也不檢查）。
- **未認領節點能不能 OTA**：`batman-slot:582` 在 apply 前呼叫 `ota_gate`；`:554-570` 問 helper；helper `node/maint.go:271-279` 要求 `R2Verdict() == "valid"`，否則 `"this boot's verdict is not valid"`；`batman-slot:547-552` 只有 bench rom＋`NO_MAINT` 能覆寫，正式 rom 一律 rc 19。
- **未認領時 dockerd 不跑**：`gate.sh:20`、`:42`、`:92-95`（`dockerd` 屬 payload 類，只在 `valid`）；`batman-provhelper/s89.go:150-187` 對不允許的服務 `stop`。
- **autocommit 的順序**：`batman-autocommit:158` `have_docker_tenant` 看 p6 有沒有 `apps/*/*.manifest`；`:594-597` 有 tenant 時先要求 `docker info` 成功，失敗 → `"docker engine not live"`，**在** tenant 迴圈（`:607-617`）之前。
- **non-cone sparse checkout 後的 `git ls-files`**（實跑）：
  ```
  ls-files:      a/x  b/y          ← b/ 不在 sparse 清單，仍列出
  ls-files -t:   H a/x  S b/y      ← S = skip-worktree
  worktree:      ./a/x
  ```
  index 是完整的；`git ls-files` 列出整個 commit 的所有路徑。
- **Batman-P 先例**：`cve-report.yml:21-30` 的 checkout 帶 `persist-credentials: false`；`cve-collect.py:119-127` self-check 這份清單。
- card405 未改的部分：`card405.sh:145-171` 分割區、`mkfs.ext4` 與設計 §4.3／§14 一致；`95-batman-storage:500-532` refresh-existing-only 與 §4.3 第 6 步一致。v7 沒有弄壞它們。

---

## 2. 發現

### M1 — MAJOR（design：安全，新規則的範圍）：R11 第 4 步「已簽過的同一組放行」也放行**退回較舊的已簽組**；R1 第三段把它標成「下一組在準備」

**情境**
1. 已簽：v10 帶 `s1`；之後 `s1` 被發現有 CVE，`s2` 走完，v11、v12 帶 `s2`。
2. 一個 PR 把 `deploy/ots/images.*` 與 `ots.manifest`／`profile.yaml` 的 tag 改回 `s1`。可能是我們自己的錯（rebase 撿到舊的 `images.*`、cherry-pick 舊 PR②），也可能是 X22。編譯檢查通過，因為四個檔和 tag 彼此一致。
3. 簽 v13：
   - 第 2 步：`s1` 的四個檔有證明，commit 是 `s1` 當初的那個 → 通過。
   - 第 3 步：那個 commit 在 main、是 pin 的祖先 → 通過。
   - **第 4 步**：`s1.commit..pin` 之間下限有變（`s2` 的修正）。v6 會拒簽；v7 因為 `s1` 的 `images.sha256` 雜湊「已在擁有者的 log 裡被簽過」而**放行**（設計 `:337`）。
   - 第 9 步：同名同位元組 → 通過。
   - 第 10 步：IMAGE 集合（`-s1`）和上一版（`-s2`）不同 → 要 `--allow-ots-image-change`。訊息是通用的「現場會退版、換組 = 重做卡」（`:326`），沒說這是**降版**。依 §17 第 2 點，擁有者每換一組都要給這個旗標，這次看起來和平常一樣。
4. R1：第一段只印一行「已簽過，見 v10」（`:352`）；第三段印出 pin 的 `set`（`s2` 或 `s3`），而這一版帶的是 `s1`，「不同 = 下一組已在準備」（`:354`）。**標籤錯了**：實際上這一版帶的是比上一版**舊**的那一組。
5. 結果：新做的卡拿到有已知 CVE 的 `s1`。這是 TUF 所說的 rollback 攻擊，v6 的第 4 步原本擋得住，v7 把它打開了。

**為什麼是 v7 帶進來的**：這條規則要解決的是 S'（§10 `:144`、`:159-161`）：「**這一組繼續被帶著**」。也就是上一個已簽版本帶的那一組。但寫成的條件是「log 裡**任何時候**簽過」，比 S' 寬。

**證據**：設計 §4.5 第 4 步（`:335-339`）、第 10 步（`:322-327`）、R1 第一、三段（`:352-354`）、§10 S'（`:144`、`:159-161`）、§17 第 2、8 點（`:817-826`）；`release_sign.py:253`（`c.prev` = log 最後一筆）。

**修正**（結構不變，一個條件）
- 第 4 步的放行條件改成「**上一個已簽版本**（`c.prev`，擁有者的 log 最後一筆）的 `ots_set` 等於這一組，而且記的 `ots-images.sha256` 雜湊相同」。其他已簽過的組照一般規則，也就是拒簽。真要退回舊組，另給一個明示旗標（例如 `--allow-ots-set-downgrade`），記進紀錄。
- 第 10 步：比較兩邊 set 的 `k`，這一版的 `k` 比上一版小時，訊息寫「**降版到較舊的映像組**」。
- R1 第三段：只有「pin 的 `set` 比這一版帶的新，而且這一版帶的 = 上一版帶的」時才標「下一組在準備」。
- T-S6 加兩臂：log 裡有 `s1`、`s2`，上一版是 `s2`，這一版帶 `s1` → 第 4 步拒簽（負對照：v7 的寫法 → 通過）；R1 第三段不印「下一組在準備」。

### m1 — MINOR（implementation detail，但它是決定 5 的斷言）：checkout 後的斷言「`git ls-files` 每一行都在下限內」永遠失敗；措辭「下限外的檔不在磁碟上」比實際強

- non-cone sparse checkout 的 index 是完整的，`git ls-files` 會列出整個 commit（第 1 節實跑）。照字面實作，build job 每次都 FAIL；有人為了讓它變綠而改寫斷言時，很容易改成沒有鑑別力的版本。
- 正確的斷言對**工作目錄**做：`git ls-files -t` 裡不是 `S` 的每一行都在下限內；並且 `find . -path ./.git -prune -o \( -type f -o -type l \) -print` 每一行都在下限內、`-type l` 為空。
- 下限外的內容其實**讀得到**：`actions/checkout` 的 sparse 會用部分 clone ⚠️，`git show HEAD:feed/…` 會從 promisor 懶取；build job 也有網路。只有下限內的程式會去讀，而下限內的程式改了會出現在 R1，所以結構仍成立，但 §4.1（`:178`）與 §15 第 2 點（`:719`）要照實寫成「工作目錄只有下限；讀不讀下限外的內容取決於下限內的程式（R1 審）」。
- 建議再加兩條：
  - lint：build job 與 `scripts/ci/ots-build/` 不准呼叫 `git`；checkout 照 Batman-P 先例加 `persist-credentials: false`（`cve-report.yml:22`）。
  - R11 第 4a 步：每個下限路徑在 `commit` 上至少有一項。如果父目錄被換成連結，`ls-tree` 對這條路徑什麼都列不出，應該 FAIL，不能當成通過。
- T-O7 加一臂：sparse 之後 `git ls-files` 確實含下限外路徑，斷言用的是 `-t`／工作目錄版本。負對照：用 `git ls-files` 的版本 → 在乾淨的 checkout 上也 FAIL。

### m2 — MINOR（design：依賴元件的列寫錯）：「預載卡、未認領的節點收到 OTA」這一列的前提和原因字串都不對

§11 `:595` 與 §16 `:802` 說未認領的節點收到 OTA 會退版，原因是 `payload opentakserver: no this-boot drift verdict yet`。實際情況：
- **正式 rom**：未認領時 verdict 不是 `valid` → helper 的 ota-gate 拒絕（`node/maint.go:276-278`）→ `batman-slot` rc 19，**根本不寫槽、不會試用**（`batman-slot:547-552`、`:582`）。所以沒有退版，只有「OTA 被拒：this boot's verdict is not valid」。
- **bench rom＋`NO_MAINT`**（測試座自己的 root sysupgrade）：寫進、試用；試用時 dockerd 被閘門停著（`gate.sh:92-95`、`s89.go:180-187`），autocommit 在 tenant 迴圈之前就失敗，原因是 **`docker engine not live`**（`batman-autocommit:594-597`），然後退版。這一條會打到用預載卡、還沒認領就做 OTA 的 bench 測試（例如 T-R1 的變體）。
- **認領過、試用時 verdict 掉出 `valid`**（f5 等）：同上，`docker engine not live` → 退版。今天舊格式卡帶 tenant 時就是這樣，預載讓新格式卡也一樣。

**修正**：把這一列拆成上面三種，原因字串照原始碼寫；§16 那一列改成「bench 的 `NO_MAINT` OTA 與試用中掉出 `valid`」。這是第六輪我的 m2 的後續：列加了，但內容沒對照原始碼。

### m3 — MINOR（design：照實寫）：v7 改了第 4 步之後，幾處舊敘述沒跟著改

- §15「我們自己的錯：忘了換 `set` → R11 第 4 步或第 9 步」（`:735`）：v7 之後，已簽的組在 `set` 沒換時，第 4 步會**放行**。真正擋住的是之後同名 dispatch 時的發布腳本（同名不同位元組 → 拒絕，`:245`）與第 9 步。§10 也沒有畫這個狀態（S，下限變了、`set` 沒換）。
  - 修正：R1 第三段在「下限在 `commit..pin` 有變、而 pin 的 `set` 等於這一版的 `set`」時印 `set not bumped`；§15 改寫；§10 加一列。
- §9 `:511`「依賴升級：改 `deploy/ots/image/` → R11 第 4 步拒簽直到換 `set`」：已和 v7 矛盾，應為「上一版帶的組放行（S'）」。
- §17 第 8 點（`:826`）與 §11 S' 列：「換組期間 OS 修正照常出」只到**下一組的 PR② 合併**為止。合併之後第 10 步要旗標（等於現場要重做卡），OS 修正就被卡住，除非 pin 停在 PR② 之前。要讓擁有者知道：**PR② 的合併就是承諾換組的那一點**，在準備好重做卡之前先不要合併。
- S' 期間的 R11 第 5 步會用 **pin 上 `release_sign.py` 的 lint 規則**去檢查上一組的 `commit`。`lint_ots_images` 在 S' 期間只要變嚴，上一組就過不了，OS 修正跟著被卡住。這是一個持續狀態的依賴元件，§11 沒有這一列。修正擇一：已簽組放行時只對當初簽章時記下的 lint 結果核對；或照實列進 §11。§8 已列的「節點 dockerd 升版 → 第 6 步拒簽」屬同一類，可以合成一列。

### m4 — MINOR（implementation detail）：`PKG_FILE_DEPENDS` 只涵蓋 `deploy/ots`，執行的檢查腳本本身不在內

Makefile 執行 `../../scripts/ci/ots-check/ots-images-consistent.sh`（§4.4a `:293`），這支腳本不在 `deploy/ots/` 下。只修這支腳本（例如加嚴一條規則）的 pin，在溫樹上不會重跑。`scripts/verify-profile.sh`（`Makefile:182-183`）也是同一類的既有問題。

修正：`PKG_FILE_DEPENDS:=$(CURDIR)/../../deploy/ots $(CURDIR)/../../scripts/ci/ots-check/ots-images-consistent.sh`（第六輪 M1 建議的就是含 `scripts/ci`）。T-L2 溫樹臂加一臂：只改這支腳本 → 重跑。

### m5 — MINOR（implementation detail）：條件安裝與 `check-payload-manifest.sh` §3、T-L1 互相矛盾；四檔「同一組」只到名稱層

- §3 對 `images.$$f` 那一行靜默跳過（第 1 節）。設計說 §3「認得這個條件安裝」（`:299`），但不需要讓它認得：存在與否已由一致性腳本第 2–4 條擋。只是要寫明 §3 **不**檢查這四個檔。另外，T-L1（`:841`）的「Makefile 裝 `images.*` 而檔案不在 → 紅」和條件安裝矛盾，因為 PR① 之後沒有這四個檔是合法的。改成：「只有一部分在 → 一致性腳本紅；都不在 → 綠，rootfs 沒有 `payload-images/`」。
- `for f in …; do $(INSTALL_DATA) …; done`：只有最後一次的失敗會讓 recipe 失敗。每次迭代要加 `|| exit 1`。
- 「四檔同一組」只檢查 `images.source` 的 `set` 推出的 tag 在 `images.tags` 裡。同一個 set 名稱、不同 run 的檔混在一起（re-dispatch）時，編譯會過，到 PR 檢查第 2 條（建議性）與 R11 第 2 步（`runInvocationURI` 來自 `images.source`）才擋。不會上機，但不是「編譯時」。修正：照實寫；另加一條便宜的檢查，「`images.sha256` 的檔名集合 = 由 `images.tags` 依檔名契約推出的集合」（第六輪 m1 的第二臂，v7 沒收）。
- R11 第 11 步是同一規則的 Python 版，兩個實作可能分歧。T-L2 與 T-S4 用同一份測試向量表驅動兩者。

### m6 — MINOR（文件一致性）：改動的列和其他段落對不上

- `reader-test` 的權限：§4.1 `:188` 是 `contents: read`，§15 權限 `:746` 與 STRIDE `:780` 仍寫 `permissions: {}`。
- 一致性腳本已不讀 `set`，但 §5 `:400`（「`ots-images-consistent.sh`（`set`）」）、§6 `set` 列 `:424`（讀者「一致性檢查」、「不合 → 編譯失敗」）、§7 `:465`（「韌體建置讀 `set`」）仍是舊說法。
- §6 `releases/<v>/…` 列 `:449`「上一版缺 `ots.manifest` → 從 `c.prev["feed"]` 讀」：應加上「只在 log 裡沒有這個雜湊時」，和第 10 步（`:324`）一致。
- §00 說 `file_at` 參數與 Makefile 呼叫寫法「進 §0a」（`:55`），但 §0a（`:83-88`）沒有這兩條；第 10 步（`:324`）仍是三個參數的 `c.file_at(...)`（`release_sign.py:264` 要四個）。
- §11 `:593` 與 §17 第 3 點的「怎麼結束」仍只寫「重做卡、放回 tar、換 8 GB 板」，沒有今天就有的兩個出口：試用中操作員 `batman-slot commit`、移走 tenant。§16 已補（第六輪 m3 只修了一處）。
- T-O3 沒有第六輪 m4 要的那一臂：「reader-test 真的跑到 firstload 的載入段」，用來防止 checkout 或前置失敗被當成「沒東西可測」而通過。

---

## 3. 第六輪發現逐條核對（`review-v6-A.md`）

| 發現 | v7 | 核對 |
|---|---|---|
| **M1**（溫樹不重跑檢查） | `PKG_FILE_DEPENDS:=$(CURDIR)/../../deploy/ots`；T-L2 在已建過的樹上做，負對照是拿掉這一行 | ✅ 機制正確（`package.mk:114`、`:155`）；負對照能鑑別。⚠️ 檢查腳本本身沒涵蓋（m4） |
| **M2**（PR①→PR② 之間沒有檢查） | 檢查行與 `PKG_FILE_DEPENDS` 都在 PR①；四個 install 有條件 | ✅ §4.0 `:145`、§4.4a `:285-298`、§4.6 `:376`、`:383`。第 3 條（沒有 `images.*` 時不准 `-s<k>`）在 PR① 就生效。⚠️ T-L1 與條件安裝矛盾（m5） |
| **M3**（換組期間編不出、簽不出） | 選 (a)：編譯不比 `set`；R11 第 4 步對已簽組放行；S' 與 §11 兩列 | ✅ 編譯面正確（`:308`）；T-L2 有「`set` 已是下一組 → 仍 0」與 v6 負對照。❌ **放行範圍太寬（新 M1）**；⚠️ §9、§15、§17.8 的舊敘述（m3） |
| **M4**（下限含非建置程式） | `scripts/ci/ots-build/`（下限）與 `scripts/ci/ots-check/`（不在下限）分開；reader-test 一行呼叫 | ✅ §4.1 `:177-183`、`:222`；lint 要求 build job 的 `run:` 只呼叫 `ots-build/`（`:201`）。`ots-check` 的程式碰不到被證明的檔：attest 以 artifact ID 下載，`with:` 只准 `needs.build.outputs.*`（`:204`）。一致性腳本在韌體建置裡執行，屬於一般 Batman 程式，由 R1 的 Batman 清單涵蓋，沒有新類別 |
| m1（四檔同一組） | 加「`set` 推出的 tag 在 `images.tags`」 | ⚠️ 只到名稱層；檔名集合那一臂沒收（m5） |
| m2（預載未認領 OTA） | §11、§16 加列 | ⚠️ 列有了，但前提與原因字串錯（m2） |
| m3（耦合出口） | §16、§15 X20 補了 | ⚠️ §11 `:593`、§17.3 沒補（m6） |
| m4（reader-test 權限） | `contents: read` | ⚠️ §15、STRIDE 沒跟上；T-O3 那一臂沒加（m6） |
| m5（`file_at` 參數；上一版 manifest 舊快照） | 後者由第 10 步的雜湊規則處理；前者說進 §0a | ✅ 後者（`:324`、T-S3 有負對照）。⚠️ 前者沒進 §0a（m6） |
| m6（PR③／PR② 順序） | 維持 T-S5，不加機制 | 接受：照實寫在 §00 `:57` |
| m7（Makefile 呼叫寫法） | `sh …` | ✅；§3 的關係見 m5 |

前幾輪的修正沒有被 v7 弄壞：
- card405 的順序與 p6 公式（§4.3 未改）；
- 第 9 步讀擁有者的 log；
- 第 10 步每版都跑，加上 v7 的「log 有雜湊就不准走後備」（`:324`，T-S3 有臂）；
- R1 起點從 `c.log` 找、找不到列全部歷史；
- attest 以 artifact ID 下載。

## 4. 有查過、成立的部分

- **決定 4 的「建置時擋」**：`PKG_FILE_DEPENDS` 讓溫樹也重跑；檢查從 PR① 起就在；不比 `set`，換組期間不會卡住編譯。T-L2 的溫樹臂與兩個負對照（拿掉 `PKG_FILE_DEPENDS`、v6 的 `set` 比對）都能鑑別。
- **S' 的主路徑**（上一版帶的組繼續被帶著）：第 4 步放行的理由成立，因為位元組在先前簽章時已核對、R1 已列過那一組的輸入，而 `commit..pin` 的下限變動沒有進入這一版的任何位元組。X22 沒辦法讓一組**新的**位元組走這條路：要在擁有者本機的 log 裡，而 log 不在 token 的範圍。第 9 步、第 10 步的交互也沒問題。問題只在放行範圍（M1）。
- **SBOM 端到端**：attest 以 ID 下載 SBOM artifact；第 7 步每份各驗一次證明，述詞含 `runInvocationURI`，SBOM 與四個清單檔因此綁在同一個 run；`record()` 與 log 記每份雜湊；`cve-collect` 對紀錄雜湊。成立。
- **節點不改**：§4.7、§16、§17.3 照實寫出決定 4 的殘餘，沒有任何依賴節點改動的地方。

## 5. 停止規則

這是擁有者定結構（決定 5）之後的第一個確認輪。M1 **在擁有者的結構之內**：它是 v7 為了修第六輪 M3 而新增的放行條件寫得比 S' 寬，修法是把條件收窄到「上一版帶的那一組」，並讓第 10 步與 R1 第三段能分辨降版。不需要新機制，也不表示結構本身不可行。m1–m6 都是照實寫或實作細節。

建議：修完 M1 並同步 m3、m6 的敘述後，只送 §4.5 第 4、10 步、R1 第三段、§10、T-S6 給一位審查者確認，不必再整輪。

## 6. 判定

**REJECT（範圍窄）**：一條 design MAJOR（M1，安全：已簽舊組的降版在第 4 步被放行，R1 把它誤標成「下一組在準備」）。其餘 m1–m6 是 MINOR，m1、m4、m5 進實作清單並附測試。M1 修好之後，就我這邊可以凍結。
