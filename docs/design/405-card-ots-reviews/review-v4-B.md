# #405 A 組設計 v4（`405-card-ots-design-v4.md`）審查：第四輪，審查者 B

日期：2026-12-19。只讀；沒有改任何 repo、沒有 commit。網路只用來讀一份公開上游原始碼（moby `load.go`）。
- Batman 工作樹 `design/405-card-ots` @ `94b0f874`（v4 commit）。
- Batman-P #108 分支 `test/108-cve-collect`（`C:/src/v203/BP-108` @ `699811f`）。
- firmware 本機樹（`scripts/build-board.sh`）。

本輪重點：供應鏈與 CI。也看了整份設計，節點那段只做抽查。

擁有者 12-18、12-19 的決定（結構 ①、32 GB、SBOM 放 Batman-P、autocommit 只看上膛時健康的 tenant、R11 是唯一核對點並在簽章時驗證明）**不重新爭論**。下面每條發現都**在擁有者選的結構之內**就能修，沒有一條顯示這個結構本身行不通。

## 判定：REJECT（3 條 design MAJOR，都能在結構內修）

R11-OTS 的方向是對的：證明說出實際建置的 commit 與 workflow，第三輪 B-M1 c 的核心（lint 錯 commit、改了又改回）因此真的解決了。

但 R11 第 4 步的「輸入集合」照目前的定義：
- 包含了 PR② 自己要改的檔，所以**正常流程每次都會拒簽**（MAJOR-1）；
- 範圍大到連 gateway、hardening 設定也算進去，結果每個 OTS 設定修正都要換一組映像，而換一組映像會讓現場的 OTA 退版（MAJOR-1）；
- 清單本身由 repo 決定，沒有格式與上限（MAJOR-3）。

另外，R11 第 6 步比對的 `engine=` 不在證明範圍內，是自己說了算，所以第三輪 B-M1 d 其實沒修好（MAJOR-2）。

---

## 讀過、核對過的

- 設計 v4 全文、`405-card-ots-flow.mmd`（L5 延伸、L8、L9）、第三輪 `review-v3-B.md`、`c405-dec-20261219b.md`。
- `scripts/lib/release_sign.py`：`:1-140`、`:220-420`、`:590-680`、`:755-852`。
- `deploy/ots/` 目錄列表、`Dockerfile`、`build-arm64.sh`、`ots.manifest`；`.github/workflows/eud-gateway.yml`；`git log -- deploy/ots`。
- `batman-slot:800-830`、`:1420-1530`；`platform-ab.sh:70-130`；`batman-autocommit:1-30`、`:120-140`、`:225-255`、`:470-520`、`:580-705`；`halow-status:100-135`；`reset.go:189`（grep）。
- Batman-P：`scripts/cve-collect.py`（`:1-60`、`:110-135`、`:180-300`）、`.github/workflows/cve-report.yml` 全文。
- `255-threat-model.md`：§2 邊界表、X9／X20、R39、§10 第 20 項。
- firmware `scripts/build-board.sh:250-266`；`scripts/lib/card405.sh`（grep TRUST／mkfs／P6_MB）。
- ✅ 上游 moby v27.3.1 `image/tarexport/load.go`（2026-12-19 讀）：
  - `tmpDir, err := os.MkdirTemp("", "docker-import-")`；
  - `untar(ctx, inTar, tmpDir)` 先把整個 tar 解開，之後才跑登記層的迴圈；
  - `defer os.RemoveAll(tmpDir)`。

  和設計 §14 相符。`MkdirTemp("")` 落在 data-root/tmp，靠的是 dockerd 的 `prepareTempDir` 設定 TMPDIR。這一點我沒有重讀，沿用審查 A 的核對。

## 第三輪 B 的發現逐條核對

| 第三輪 | 結果 |
|---|---|
| M1 a 改釘選的 PR 死結 | ✅ PR 檢查第 1 步改成提醒（§4.2a）。 |
| M1 b PR 檢查擋不住 | ✅ 照實寫成建議性；R-e 寫進 §15。 |
| M1 c R11 lint 錯 commit、改了又改回 | ⚠️ 核心已修：證明給出實際 commit；lint 跑在那個 commit；`git diff commit..pin`。但輸入集合的定義帶出新問題，見 MAJOR-1、MAJOR-3。 |
| M1 d 讀者版本沒人綁 | ❌ R11 拿 rootfs 的 `dockerd.control` 和 `images.source` 的 `engine=` 比，可是 `images.source` 不是證明的 subject（§4.1「attest job：對三個 tar 與 `manifest.sha256`」），`engine=` 是 PR② 寫進來的字串。見 MAJOR-2。 |
| M2 `cve-collect` 拿不到資料、SBOM 契約 | ✅ 大致修好：`record()` 寫 `releases/<v>/ots-*` 與 `ots_set`；讀者規則、`SPARSE`、SBOM 欄位都定了。剩下的細節見 m5。 |
| m1 token 範圍 | ✅ §4.2、§15、T-K1。 |
| m2 CI dockerd 細節 | ✅ §0a、T-O2。 |
| m3 PR 檢查細節 | ✅ §0a。 |
| m4 L5 缺的情況 | ✅ flow.mmd `:56-108`：邊界編號、升級變體、惡意 B17、SBOM → cve-collect 都畫了。 |
| m5 `release_sign.py` 兩個寫者 | ✅ lint 拆分移到 PR③；T-O4 加入口輸出不變。 |
| m6 威脅模型 | ✅ §15、§16。 |
| m7 旗標紀錄、`c.prev["feed"]` | ✅ §0a、T-S3。 |

## 先前技術（第 0 項）

- 有這一節，第三輪依停止規則重做過（§3 與 prior-art 檔的 Round-3 redo）。
- 「OS 提交只看這次更新動到的 app」與「簽之前驗來源紀錄」兩列都有來源。
- 沒有遇到專利文件，我也沒看到照某個特定專利方法做的部分。
- **沒有先前技術方面的 MAJOR。**
- 補充一點：MAJOR-1 的修正（set 編號在 dispatch 前就決定、寫進 repo）正是 lockfile 與 TUF 的做法：target 名稱先寫進清單，再建。

---

## 發現

### MAJOR-1：design（介面契約、生命週期）。R11 第 4 步的輸入集合包含 PR② 自己的產物，正常流程每次拒簽；範圍又大到每個 OTS 設定修正都要換映像組，而換組會讓現場 OTA 退版

**情境 A：正常流程拒簽。** 設計 §4.1 的輸入集合包含「Dockerfile 建置 context 裡的其他檔（`deploy/ots/` 下 `.dockerignore` 沒排除的）」，也包含 `deploy/ots/ots.manifest`。

1. `deploy/ots/` 沒有 `.dockerignore`（目錄列表裡沒有這個檔）。`build-arm64.sh:27` 的 context 是 `"$HERE"`，也就是整個 `deploy/ots/`。所以 PR② 新增的 `deploy/ots/images.sha256`、`images.size`、`images.source` 本身就在輸入集合裡。
2. A-m1 的預設（§4.1、§17 第 2 點）：OTS 的 tag 帶 run 編號，「`ots.manifest` 與 `build-arm64.sh` 的 `TAG` 在 PR② 換成 `…-r<run>`」。run 編號 dispatch 之後才知道，所以 tag 只能在**建置之後**的 PR② 改。被改的檔是：
   - `ots.manifest`：它在輸入集合；
   - `profile.yaml`：`ots.manifest` 由 `scripts/profile-to-manifest.py` 從它產生（`ots.manifest:1`），VOLUME 那幾行也帶 `batman/ots:1.7.13-arm64`；
   - `build-arm64.sh`：在 context 裡。
3. 結果：`git diff --quiet <commit> <pin> -- <OTS_INPUTS>` **永遠不相等**，R11 第 4 步每次都拒簽。只要第一次真的照設計走一遍，就會停在這裡。
4. 同一個原因也讓 §4.1 第 6 步的 CI 讀者測試（「每個 tar 的 `RepoTags` 聯集正好等於 `IMAGE` 集合」）每次失敗：建置 commit 上的 `ots.manifest` 還是舊的 tag，建出來的卻是 `-r<這次 run>`。
5. A-m1 宣稱「同一個 tag 永遠只對到一組位元組」也不成立。tag 帶 run，沒帶 attempt；同一個 run 重跑一次（attempt 2）會建出不同位元組（§3 寫明「不宣稱可重現」），tag 卻一樣。

**情境 B：範圍太大，連鎖到現場退版。** 輸入集合等於整個 `deploy/ots/`（第 1 點），裡面有：
- `gateway/`、`eud-gateway.pyz`（掛進容器，不在映像裡，`ots.manifest` 的 `MOUNT eud-gateway.pyz…`）；
- `*.hardening.env`、`rabbitmq-*.conf`、`README.md` 等。

`git log --since=2026-09-01 -- deploy/ots` 有 32 個 commit，大多是 gateway 與 hardening 的修正（#289、#274、#280）。照 v4，其中**每一個**都會造成下面這串：
1. R11 第 4 步拒簽；
2. 要重新 dispatch、發布、commit `ots/<set>/`、開 PR②；
3. 新的一組 = 新的 tag = IMAGE 集合改變；
4. R11 第 8 步拒簽，除非加 `--allow-ots-image-change`；
5. 加了旗標簽出去之後，現場 OTS 健康的節點 OTA 到這版時，試用槽找不到新 tag → DRIFT → **退版**（設計自己的 §8「映像換 tag 的韌體」那列）。

也就是說，在映像送達機制做好之前，任何一個 gateway 修正都沒辦法用 OTA 送到現場。§8、§9、§17 都沒有寫出這個後果。

**證據**
- 設計 §4.1 輸入集合段、§4.1 決定 3 段、§4.5 第 4、8 步、§8 第 9 列；
- `deploy/ots/build-arm64.sh:14,24-28`；`deploy/ots/ots.manifest:1,22,33,39`；
- `deploy/ots/` 沒有 `.dockerignore`；`eud-gateway.yml:6-15`；
- `git log` 的計數：32。

**修正**（在結構內，不新增信任根）
1. 映像建置的輸入搬到自己的目錄，例如 `deploy/ots/image/`：`Dockerfile`、`*.lock`、`engine.lock`、一個 `.dockerignore`（只放行 Dockerfile 需要的檔）。`OTS_INPUTS` 只含：
   - 這個目錄；
   - `.github/workflows/ots-images.yml`；
   - `scripts/ci/`；
   - 上游映像的 digest（從 `profile.yaml` 搬到 `deploy/ots/image/upstream.lock`）。

   `ots.manifest`、`profile.yaml`、gateway、hardening 都**不算**輸入。
2. **set 編號在 dispatch 之前決定**，寫在 repo 裡：`deploy/ots/image/set-id`，一個遞增整數，由改釘選的 PR 增加。tag 寫成 `batman/ots:<版本>-arm64-s<k>`，在同一個 PR 寫進 `profile.yaml`／`ots.manifest`。建置 commit 上的 tag 就是最後出貨的 tag，PR② 只加 `images.*`（不在輸入集合裡）。CI 讀者測試因此做得到。
3. 「同 tag 同位元組」改成由 R11 保證：
   - 掃描 records 的 `releases/*/ots-images.sha256` 與對應的 `ots.manifest`；
   - 同一個 tag 出現在別的已簽版本裡、而 `images.sha256` 不同 → 拒簽；
   - 發布腳本在「同一個 set-id 已有 release、雜湊不同」時拒絕。
   這也一併解決了 attempt 的問題。
4. R11 第 8 步保留，比對的是 rootfs `ots.manifest` 的 IMAGE 集合。另加一條：IMAGE 集合要等於 CI 寫出、而且在證明範圍內的 tag 清單（見 MAJOR-2）。

**測試**
- T-S4 加一列「PR② 只加 `images.*` → 通過」。負對照：照 v4 的輸入集合會拒簽。
- T-S4 加一列「pin 上改了 hardening env → 通過、不要求重建」。
- T-O2 斷言建置 commit 上的 IMAGE = 建出的 `RepoTags`。
- T-S3 加一列「同 tag、不同 `images.sha256` → 拒簽」。

### MAJOR-2：design（介面契約）。`images.source`、`images.size` 不在證明範圍，R11 第 6 步比對的 `engine=` 是自己說了算（第三輪 B-M1 d 沒修好）

**情境**
- R11 第 2 步只驗 `images.sha256`（= `manifest.sha256`）的證明。`images.source` 從 rootfs 讀，裡面的 `run`、`attempt`、`commit` 會被證明的 `runInvocationURI` 與 `sourceRepositoryDigest` 間接核對到。可是 `engine=`、`engine_sha256=`、`runner=` 沒有任何東西核對。
- PR 檢查第 2 步（拿 artifact 的 `source` 和 PR 比）是建議性的（§4.2a 開頭）。
- 所以 PR② 寫 `engine=27.3.1`，而 CI 實際用的是別的版本（例如 `engine.lock` 已在 commit 上改成 28.x），R11 第 6 步照樣通過。這正是第三輪要防的「讀者和建置者版本不同」。
- `images.size` 也一樣不在證明範圍。它決定做卡的 p6 大小與 tar 上限（§4.3 第 3、5 步），可是不受 R11 核對。它在 S 簽的 rootfs 裡，所以這不是真偽問題。問題是「R11 是唯一核對點」這句話的範圍：設計說 R11 核對全部綁定，實際上沒有核對這兩個檔。

**證據**
- 設計 §4.1 attest job 段（只列 tar 與 `manifest.sha256`）；
- §4.5 第 1、2、6 步；§6 `images.source` 那一列（「R11 以證明核對」只對得上 run／commit）；
- `release_sign.py:376-400`（現有的證明讀法是一檔一證明）。

**修正**（同一段程式）
- attest job 的 subject 加 `source`、`size`，以及 MAJOR-1 的 tag 清單。R11 第 2 步對 rootfs 的三個（或四個）檔各驗一次，述詞相同（`r2_r6_attestations` 的迴圈本來就是一檔一驗）。
- 或者（兩個都做最好）：R11 第 6 步不讀 `engine=`，改從 `c.file_at(c.bm, commit, "deploy/ots/image/engine.lock")` 讀版本。這個檔由第 4 步綁住，而 T-O2 已經斷言 CI 的 Server 版本 = `engine.lock`。`engine.lock` 要有明確的 `version=` 欄位，不要從網址推。
- 測試：T-S4 加一列「`images.source` 的 `engine=` 被改成和 rootfs 相同、`engine.lock` 是別版 → 拒簽」。負對照：v4 會簽得過。

### MAJOR-3：design（安全、信任邊界）。R11 的核對範圍由 repo 裡的 `scripts/ci/ots-inputs.txt` 決定，沒有格式也沒有上限

**情境**（行為者 X22、X9，或我們自己的失誤）
- R11 第 4 步的 pathspec 清單從 **pin 那一版**的 `ots-inputs.txt` 讀，唯一的保護是「不能比 commit 那一版的少」（§4.5 第 4 步）。R1 的兩段清單也用同一份清單。
- git 的 pathspec 有 magic：
  - 加一行 `:(exclude).github/workflows/ots-images.yml` 或 `:!scripts/ci/x.sh`，行數只多不少，「不能少」的檢查照樣通過，可是 workflow 從此不在 diff 範圍裡；
  - `:(glob)`、`:/`、`*` 也會改變語意。
- 另一條路：在建置 commit 上同時刪掉清單裡的 workflow 那一行並改 workflow，pin 保留刪過的清單。這樣「不能少」比的是兩個同樣被刪過的清單，通過。
- 這兩條路剩下的保護只有 R1：擁有者要從清單裡看出 `ots-inputs.txt` 被改過。這是設計自己接受的殘餘，可是 §15 第 2 點把「到 pin 之間輸入沒變」寫成 R11 的機械保證，宣稱過頭。
- PR 檢查用 `$(cat scripts/ci/ots-inputs.txt)` 插進 shell（§4.2a 第 1 步），會做 word splitting 與 glob。
- 範圍漏洞：
  - lint 現在會跟著 `uses: ./…` 走進本地 action（`release_sign.py:648-649`），可是本地 action 的檔不在輸入集合裡；
  - `scripts/ci/` 下的腳本如果 `import` 或 `.` 了 `scripts/lib/` 的東西，那些檔也不在輸入集合裡；
  - 這些都可以「改、建、改回」而不被第 4 步看到。

**修正**
1. `release_sign.py` 裡放一份**下限常數** `OTS_INPUTS_FLOOR`（擁有者手上的程式；改它的 commit 會出現在 R1）。實際用的集合 = 下限 ∪ repo 清單；repo 清單只能加，不能減。
2. repo 清單每一行都要符合 `^(deploy/ots/image/|\.github/workflows/|scripts/ci/)[A-Za-z0-9._/-]+$`：不准 `:` 開頭、不准萬用字元；整檔上限 4 KiB。git 加 `--literal-pathspecs`（或 `GIT_LITERAL_PATHSPECS=1`）。PR 檢查用 `xargs -d '\n'` 或陣列，不要 `$(cat …)`。
3. `lint_ots_images` 禁止 `uses: ./`；`scripts/ci/` 的腳本不得引用目錄外的程式碼（加一條 lint：`import`、`source`、`.` 的目標都在 `scripts/ci/` 下），否則就把那些路徑加進下限。
4. §15 改寫：R11 保證的是「下限內的輸入沒變」，清單本身的變動靠 R1 的人工審查。

**測試**：T-S4 加三列，負對照都是 v4 會簽得過：
- pin 的清單多一行 `:(exclude)…` → 拒簽；
- 建置 commit 與 pin 都刪掉 workflow 那一行 → 下限仍涵蓋 → 拒簽；
- 清單一行含 `*` → 拒簽。

---

### MINOR

**m1：design（合併順序、生命週期）。PR② 與 `card405` 的 `P6_IMAGES` 都在 PR③ 之前合併**

§4.6 的順序是 PR①（card405 收 `P6_IMAGES`）→ PR② → PR③（R11-OTS，排在 B 組之後）。PR② 合併之後、PR③ 合併之前：
- 任何一次簽章用的都是還沒有 R11-OTS 的 `release_sign.py`，帶 `payload-images/` 的韌體會在**沒有任何綁定檢查**的情況下簽出；
- 紀錄裡沒有 `ots_set`，`cve-collect` 看不到這組；
- `card405`（只認 S）照樣會預載。

B 組什麼時候完成並不確定，這段空窗可能很長。

修正：PR② 排在 PR③ 之後（R11-OTS 在「沒有 `payload-images/`」時本來就會跳過，先合沒有影響）。§4.6 寫明這個順序，並加一列測試：PR③ 之前的 `release_sign.py` 遇到帶 `payload-images/` 的 rootfs → 預期簽得過，用來證明為什麼要這個順序。

**m2：design（安全）。R11 第 8 步讀的 `releases/<prev>/ots.manifest` 沒有雜湊綁定**

- `record()` 只把兩個清單檔的雜湊放進 `sha256`（§4.5 `record()` 段），`ots.manifest` 不在裡面。
- R1 只比對最後一筆 JSON 和本機 log（`release_sign.py:332-333`）。
- 發布 token（`contents: write`，§4.2 自己寫明）可以改 `releases/<prev>/ots.manifest`，讓它等於新的集合，第 8 步的預設拒簽就被繞過了。後果是現場 OTA 退版（可用性），不是真偽問題。

修正：`ots.manifest` 的雜湊也放進 entry 的 `sha256`；R11 第 8 步讀檔後，拿 `c.prev`（來自擁有者的 log）裡的雜湊比對，不符就拒簽。T-S3 加一列。

**m3：implementation detail。「和 R2–R6 同一段程式」要先參數化，述詞也要補齊**

- `ATT_PREDS`（`release_sign.py:353-364`）裡寫死了 `c.C`、`WF_URI`（firmware 的 `release-build.yml`）、`FW_REPO`、`c.a.run`、`c.a.attempt`，要改成以 (repo, workflow, commit, run, attempt) 為參數。
- §4.5 第 2 步列出的述詞少了 `sourceRepositoryRef == refs/heads/main`，而 R3 有檢查它；CLI 的 `--source-ref` 雖然也會擋，述詞清單還是要列齊。
- §6 要寫明 rootfs 的 `images.sha256` 與被證明的 `manifest.sha256` **位元組相同**。Batman 加 `.gitattributes`：`deploy/ots/images.* -text`，避免換行被轉換，否則 subject 的雜湊會對不上。
- T-S4 加一列「CRLF 版本 → 拒簽」。

**m4：implementation detail。R1 第一段的起點沒定義**

第一組映像沒有「上一版的 `images.source` commit」。要定義：起點改用 `c.prev["feed"]`；第一次發版則從 `--first-start` 對應的 Batman pin 起算，或者列出全部歷史並寫明。T-S2 加一列「第一組」。

**m5：design（介面契約）。`cve-collect` 讀者的細節**

- **set 名稱**：`ots-<OTS 版本>-run<run>-a<attempt>` 需要 OTS 版本，可是 `images.source` 沒有這個欄位（§4.1 第 4 步），R11 第 7 步的「由 run、attempt 決定」組不出名稱。應在 `images.source` 加 `set=` 欄位，而且在證明範圍內（MAJOR-2）。
- **名稱格式**：`cve-collect.py:30` 的 `VER` 要求第一個字是數字，`ots-…` 不符合。新的讀者若沿用 `VER` 驗 set 名稱就會全紅；要另定 `SET` 的 regex。
- **`field/retired` 不存在**：§4.5a 寫「版本不在 `field/retired` 的紀錄」，可是 `cve-collect.py` 裡沒有這個機制（grep `retired` 在 BP-108 沒有任何結果），現在每一筆簽章紀錄都永遠會被掃描。所以 `ots/retired.txt` 實際上退役不了任何被引用的組。照實寫出來，或者把版本退役一起設計。
- **舊紀錄**：沒有 `ots_set` 這個鍵的紀錄 = `none`，要寫明，T-B1 加一列。

**m6：implementation detail ⚠️（我知道的 GitHub 行為，這次沒有實測）。上傳中斷與「只補不刪」可能衝突**

release asset 上傳中斷後，同名的 asset 可能留在「未完成」狀態，重新上傳同名檔會被拒（`already_exists`）。結果「只補不刪」會卡住。修正：只准刪除狀態不是 `uploaded` 的 asset，或者改用下一個 attempt 的 release 名稱。T-P1 加一列「中斷後重跑」。

**m7：implementation detail ＋ 契約。`fetch-pinned.sh` 與工具的鎖**

- lint 規則寫「只准 `scripts/ci/fetch-pinned.sh <URL> <64 hex>`」，可是網址與雜湊放在 `engine.lock` 裡，workflow 裡寫不出這種字面形式。規則要改成例如 `fetch-pinned.sh --lock <lock 檔> <名稱>`。
- syft 也是 `fetch-pinned.sh` 抓的（§4.1 第 5 步），但它的網址與雜湊不在任何 lock 裡（`engine.lock` 只列 dockerd、containerd、runc、CLI、buildx）。
- §6 缺 `fetch-pinned.sh` 這一列：
  - 只准 https；
  - 先寫進新建的目錄，驗過雜湊才可以 `chmod`／執行；
  - 有大小上限；
  - 雜湊不符 → 非零結束，什麼都不留。

  測試併進 T-O1。

**m8：design（安全宣稱過頭）。被攻破的 tenant 可以擋住所有 OS 更新**

§15 寫「被攻破的 tenant……只影響它自己的可用性，不影響 OS」。但一個在上膛時**健康**的被攻破容器（X20），可以在每次試用時讓自己 DRIFT，觸發退版，讓節點永遠停在有漏洞的 OS 上。這是既有行為（274 §12.13，擁有者保留了「試用中當掉就退版」），不是 v4 新造成的，可是要照實列進殘餘：X20 可以否決 OS 的安全更新。出口是 `batman-autocommit release`／hold。

**m9：design（擁有權，節點側抽查）。`ota-armed.mesh` 還有第三個刪除者**

設計 §5、§10 說 `ota-armed.tenants` 的刪除「照 `ota-armed.mesh` 的既有分工」，並寫「T→C 退版：檔留著」。可是現有程式的退版看門狗也會刪 `ota-armed.mesh`（`batman-autocommit:249`）。設計要嘛也在那裡刪 `.tenants`，要嘛寫明不刪的理由；擁有權表要列出全部的刪除者。這個寫者在同一支程式裡，不是兩個元件同時寫，所以是 MINOR。

---

## 安全：逐個行為者（只列和本輪重點相關的）

- **上游被入侵**：digest、雜湊、`--require-hashes` 擋得住。`imresamu/postgis` 是個人帳號維護，設計照實列進殘餘。✅
- **CI／runner（R-a）**：照實列為殘餘。✅
- **X22（GitHub 帳號或權杖被盜）**：「改、建、改回」：
  - 改 workflow 本身，有證明的 commit 加上 diff 擋住 ✅；
  - 改清單、pathspec magic、本地 action、`scripts/lib`：只靠 R1 的人眼 ❌（MAJOR-3）；
  - `engine=` 可以亂寫 ❌（MAJOR-2）。
- **發布 token**：範圍照實寫了 ✅。但它可以改 `releases/<prev>/ots.manifest` 來繞過第 8 步（m2）。
- **燒卡電腦上的一般使用者（B9）**：§4.3 第 3 步以使用者身分讀檔，root 只收標準輸出。和第三輪相同，這次沒有發現新問題。
- **被攻破的容器（X20）**：見 m8。
- **節點上的本機非 root 程序**：`ota-armed.tenants` 在 root-only 的 p6 `state/` 裡（設計引用 #280）。這次沒有另外核對掛載權限。

## 追溯表要新增的列（總結）

- **MAJOR-1**：
  - T-S4「PR② 只加 `images.*` → 通過」（負對照：v4 拒簽）；
  - T-S4「pin 改 hardening env → 不要求重建」；
  - T-S3「同 tag、不同雜湊 → 拒簽」；
  - T-O2「建置 commit 的 IMAGE = 建出的 `RepoTags`」。
- **MAJOR-2**：T-S4「`engine=` 改成和 rootfs 相同、`engine.lock` 不同 → 拒簽」；`source`、`size` 的證明不在或不符 → 拒簽。
- **MAJOR-3**：T-S4 三列（`:(exclude)`、兩邊都刪、萬用字元）。
- **m1**：合併順序的負對照。
- **m2**：T-S3「`releases/<prev>/ots.manifest` 被改 → 拒簽」。
- **m3**：T-S4「CRLF → 拒簽」。
- **m4**：T-S2「第一組」。
- **m5**：T-B1「沒有 `ots_set` 的舊紀錄 → 不要求」、「set 名稱格式」。
- **m6**：T-P1「中斷後重跑」。
- **m7**：T-O1 `fetch-pinned.sh` 各列。

## 停止規則：這些發現在不在擁有者的結構內

**全部都在結構內。**

- 結構 ①、R11 是唯一核對點、簽章時驗證明，都不需要改。
- MAJOR-1、MAJOR-3 只是把「輸入集合」與「set 編號」定義清楚：一個專用目錄、dispatch 前寫進 repo 的 set-id、`release_sign.py` 裡的下限常數。
- MAJOR-2 只是把證明的 subject 從一個檔擴大到三、四個檔，用的是同一個迴圈。

修正都用既有程式（`file_at`、`r2_r6_attestations` 的迴圈、`record()` 的 `sha256` 欄位），不需要新機制。下一輪只要看這三處，以及 m1 的合併順序。

要提請擁有者注意的只有一點，它和 MAJOR-1 的修正有關，不是結構問題：**只要 tag 帶 set 編號（A-m1 的預設），每換一組映像，現場的 OTA 就會退版。** 這件事在設計裡已經寫了（§17 第 2 點）；MAJOR-1 修正之後，它只會發生在真的改了映像內容的時候，不會再因為 gateway 或設定的修正而發生。
