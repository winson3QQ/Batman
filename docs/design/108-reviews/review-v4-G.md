# #108 SBOM 設計 v4：審查 G（獨立、對抗式）

- 審查對象：`C:\src\v203\Batman-108\docs\design\108-sbom-design-v4.md`（Batman-108 `432dd1f`），整份。
- 對照：`108-stop-round3.md`、`108-ladders.mmd`、`405-ladders.mmd`；Batman `origin/test/405-release-sign`（`cf5e6d6`）；firmware 工作樹 `test/405-release-build`（`a56cf96`）；fw50 CI 產物；WSL `/tmp/rf108`（唯讀）。
- 擁有者的 S1–S4 不重議。以下沒有一條主張推翻 S1–S4；每一條都能在 S1–S4 之內修。
- 嚴重度與標記照全域規則：安全、擁有權、介面一律是 **design**。

## 判定：APPROVE-WITH-CHANGES

有 5 個 design MAJOR 還開著，照規則要先修，再整份重審。修法都在現有結構裡（補表列、補一道比對、改合併順序），不需要新的結構。

**要擁有者注意**：MAJOR-1、MAJOR-2 落在「OTS tar 與節點讀者」，前三輪停止規則點名的就是這個機制。這兩條是 v4 自己的新錯誤（狀態對照錯、映像與 golden 沒有比對），不是 S3 結構本身的問題。但依停止規則，同一個機制又出現 design MAJOR，要讓擁有者知道。

§2a 宣稱從程式碼列出了每個介面的全部讀者。查證結果**不成立**，漏了以下讀者：
- `ci-pr-verdict.sh gate`；
- `check-firmware-ci.py` 與它的測試；
- `card405.sh:75` 的 `BENCH_TRUST` 讀者；
- RS 的 G4、G6 與 `rs_fixture.workflows()`；
- 既有的 `release-scan.yml` SBOM。

---

## 發現

### MAJOR-1（design，生命週期／節點狀態）T2 時 OTS 不會載入：payload 閘門只放行 `valid`

**情境**

§6d 寫「T2（第一次開機）…firstload 全部載入，guardian 啟用；OTS 起來」。L10 寫「T2: … docker load …」。T-OTS6 的期望也是「T2 之後三個映像都載入」。#405 清單第 79 行也寫「測試：bench T2 三個映像都載入」。

實際上，T2 之後節點在 F1，判定是 `f1` 或 `factory-pending`。#255 的閘門對 payload 類只放行 `valid`：
- `batman-ots-firstload` 在 `boot()` 開頭就被拒（「gate refused (#255): not loading」）；
- dockerd 也被拒。

tar 會留在 `images/`，直到節點被認領（T3 → F3，判定 `valid`），**再開機一次**才會載入，因為 firstload 只在 boot() 跑。T8（F3 → F6 → F1）之後，payload 又會被拒。

§6d 把 F1、F3、F4、F5 寫成「不適用」，是錯的：payload 的行為正取決於這幾個狀態。照現在的 T-OTS6 在實機上跑，會得到「沒有載入」，而且會被誤判成 O2 或燒卡的錯。

**證據**
- `feed/batman-provision/files/usr/lib/batman/gate.sh:20`：`payload   dockerd batman-ots-firstload batman-payload-*   valid, and the data partition usable`
- 同檔 `:42`（分類）、`:91-95`（`payload:valid` 才回 0，其餘都 `refused: verdict $code`）。
- `feed/batman-payload-host/files/etc/init.d/batman-ots-firstload:48-51`：有 `batconverge` 就先問閘門，被拒就 `return 1`。
- 出貨的 rootfs 有閘門：`wsl ls /tmp/rf108/etc/init.d/batconverge /tmp/rf108/usr/lib/batman/gate.sh` → 兩個都在（stamp `2.0.2-wsl.19`）。
- `lifecycle-states.md` T2：「F1 在認領之前不寫 R（HEAD 一直是 factory）」。

**修法**
- §6d 逐列重寫：
  - T2 / F1：firstload 被閘門拒；tar 原封留在 `images/`；擁有者看到 OTS 沒起來、firstload 的 log 是 gate refused；
  - T3 → F3 再開機：載入、啟用 guardian；
  - F4：同 F3；
  - F5、F6、T8 之後的 F1：payload 被拒，已載入的映像留在 docker store 與 `loaded/`。
- L10 補「節點判定不是 valid」這個情境。
- T-OTS6 的步驟改成：燒卡 → T2，驗「gate refused、tar 都還在」→ 認領 → 重開，驗三個映像都載入、沒有 drift → OTA → commit。負對照：沒有認領就重開，仍然不載入。
- #405 清單第 79 行的測試描述一起改。

### MAJOR-2（design，介面 C6／C7）燒卡時沒有比對映像組與這張卡 golden 要的 IMAGE

**情境**

燒卡時寫入的組合有兩個來源：
- `images/` 來自某一次 `ots-images` 的 main dispatch run（Batman commit X）；
- 設定（含 `ots.manifest` 的 `IMAGE` 行）一律取自這張卡 rootfs 裡的 golden（Batman pin Y）。

只要 X 的 `profile.yaml` 與 Y 的 golden 不一致，`card405` 照樣會燒。這不一致可能來自：
- S-f，選了較舊、但已證明過的一組；
- 某個 PR 改了 `ref`，例如 OTS 1.7.13 → 1.7.14，或 postgis／rabbitmq 升級；
- rootfs 是另一個時間點的建置。

節點端的結果：
- firstload 對 `manifest.sha256` 比對通過，照樣 `docker load`；
- `payload-run` 是 `PULL_POLICY=never`，找不到 golden 要的映像 → 容器起不來；
- 燒卡時沒有任何錯誤。

§3.7 的讀者測試只拿 **同一個 commit** 的 `ots.manifest` 跑 `inspect`，碰不到「卡上的 golden」這個讀者。L10 的結尾寫「節點以為 p6 是完整、乾淨的」，漏了「節點以為 p6 裡的映像就是 manifest 要的那些」。

**證據**
- `wsl grep '^IMAGE' /tmp/rf108/usr/share/batman/payload-golden/opentakserver/ots.manifest` → `imresamu/postgis:18-3.6`、`rabbitmq:4.3.6`、`batman/ots:1.7.13-arm64`（×3）。
- `deploy/ots/profile.yaml:89,112,117` 是同樣三個 ref；只要其中一個在 X、Y 之間改了，兩邊就分開。
- `feed/batman-provision/files/usr/bin/payload-run:47-48`：`PULL_POLICY="${PULL_POLICY:-never}"`。
- `batman-ots-firstload:131-145`：只比 sha，不看映像名。

**修法**（不是新機制，是既有驗證步驟多一道比對）
- `ots-images` 在 `images/` 旁邊多輸出一個 `images.refs`（每行一個 `RepoTags`，由 `docker load` + `inspect` 的讀者測試產生），一起做來源證明。
- `card405` 驗證之後，要求這張卡 golden 的 `*.manifest` 裡 `IMAGE` 集合 ⊆ `images.refs`，不合就拒絕，並印出兩邊的差異。
- 新增 T-O2i：golden 與這組映像的 ref 不同 → 拒；負對照：拿掉比對 → 燒進去，T-OTS6 上 payload-run 報 image missing。

### MAJOR-3（design，介面／合併順序）新的 lint 規則一合併，其他人的 pin PR 都會紅

**情境**

firmware CI 的「Release-path workflow lint」是用 **pin 住的 feed** 裡的 `release_sign.py --lint-workflows` 跑的，而且每個 bcm2711 run 都跑，`checks_only` 也不例外。

合併順序的第 2 步（Batman PR）加上「`release-build.yml` 要有六個 subject、要下載 `sbom` job 的產物」這條 lint。從那一刻起，任何把 Batman pin 往前推、卻還沒帶 `sbom` job 的 firmware PR，在 lint 都會紅，`gate` 擋住合併，一直到第 4 步合入。

擁有者在跑雙軌（`batman-v203-dual-track`：#255 那一軌也會推 pin）。§4 只說「2 到 4 之間不能發 `rel`」，沒有提到 pin PR 會被擋。§6 說「不碰 #255 session 的檔案」，但這條 lint 實際上會擋住 #255 那一軌。

**證據**
- firmware `build-firmware.yml:167-171`：`if: inputs.board == 'ekh-bcm2711'`，`run: python3 feeds/batman/scripts/lib/release_sign.py --lint-workflows .`；這一步在 `checks_only` 的分界線（`:173`）之前。
- `build-pr-bcm2711.yml:53-63`：`checks_only` 的 PR 也呼叫它。
- `release_sign.py:609-649`：lint 讀的是樹上的檔。

**修法**
- 把 lint 規則拆成獨立的 Batman 提交 2b，放在 firmware 的第 4 步**之後**，由下一個 pin 帶入。
- 第 2 步之後，`release-sign` 已經要求六個檔、也有 R18，所以這段期間仍然不可能簽出五個檔的版本，安全性不變。
- 或者在 §4 寫明 pin 凍結的期間與通知對象。
- 加一列生命週期：「第 2 步之後、第 4 步之前，有一個不相干的 pin PR」→ 今天、之後、測試（在 fixture 上跑 lint）。

### MAJOR-4（design，介面）§2a 漏了被呼叫 workflow 的結果與 job 名稱的讀者

**情境**

§2a 的 `build-firmware.yml` 那一列只寫了「呼叫它的 workflow」。加了 `sbom` job 之後，呼叫端看到的 job 結果與 job 名稱都變了。至少有三個讀者沒有列出：

1. firmware 的 `gate`：`build-pr-bcm2711.yml:76-92` 把 `needs.build-ekh-bcm2711.result` 傳給 `ci-pr-verdict.sh gate`。結果現在包含 `sbom` job，所以 `sbom` 的任何失敗都會擋住每一個 pin PR，包括 snapshot、apt、`git fetch` 取不到、兩次比對不同、fixture 不同。這是預期的 fail-closed，但它把一組新的可用性依賴加到每一個 pin PR 上，§4 的依賴列沒有寫。
2. Batman 的 `check-firmware-ci.py:31,86-92`：用 `name.startswith("Build ekh-bcm2711")` 加上 `success` 認定「有完整建置」。新的 job 名稱是 `Build ekh-bcm2711 / <sbom job 名>`，也符合這個前綴。依我的閱讀，因為 run 必須是 `status=success`，行為不會變；但沒有任何列、也沒有任何測試證明這一點。
3. `scripts/test-firmware-ci-watch.py:46-47`：寫死 `Build ekh-bcm2711 / Build ekh-bcm2711`。

`build-pr-bcm2711.yml:13-14` 的註解明寫了「Batman's firmware-ci-watch reads … the job name」。照全域規則，跨元件的讀者沒有列、沒有測試，就是 MAJOR。

**修法**
- §2a 補這三個讀者，以及每一個怎麼處理新的形式。
- `test-firmware-ci-watch.py` 加一例：一個 run 裡有 build 與 sbom 兩個 job。負對照：sbom 成功、build 是 skipped → 不能算通過。
- §4 的依賴列加上 pin PR 的可用性。

### MAJOR-5（design，既有做法與平台）`release-scan.yml` 既有的 SBOM 與 CVE 掃描，設計裡沒有提到

**情境**

Batman 已經有 `release-scan.yml`：
- 在 `v*` tag 與手動觸發時，跑 OWASP Dependency-Check（NVD）；
- 用 `anchore/sbom-action@v0` 產出 `batman-release-sbom.cdx.json`。

設計的 §1a「持續監看 CVE」表、§2「今天是怎樣」都沒有提到它，也沒有決定它的去留。這會帶來兩個後果：
- 兩份都叫「release SBOM」、內容完全不同（一份是 repo 原始碼，一份是映像）。這直接碰到 R39，也就是客戶要怎麼核對自己跑的東西；
- 新寫一套 CVE 報告，卻沒有說既有的 Dependency-Check 缺了哪一項需求。依 brief 的規則，這是 MAJOR。

另外，這個 workflow 的 actions 用的是 `@v4`、`@v0`、`@main`，沒有釘到 commit。

**證據**：`C:\src\v203\Batman-108\.github\workflows\release-scan.yml:1-48`。

**修法**
- §1a 補一列 Dependency-Check：它不讀映像，也不吃 CycloneDX 映像 SBOM。
- §2 補現況。
- 決定 `release-scan` 的去留：退役，或改名成「source SBOM」並在 R39 的說明裡區分兩份。

### MINOR-1（design，介面）`BENCH_TRUST` 讀者那一列寫錯，而且同一支程式會有兩個讀者

**情境**

§2a 說既有的讀者是 `check-release-key-gate.sh` 與 `card_wbox_check`，並提議新增 `card_bench_trust`。實際上：
- `card_wbox_check` 並不讀 `BENCH_TRUST`，它只看 WBOX 與版本號（`wbox-stamp.sh:16-24`）；
- `card405.sh:69-75` **已經**用 `unsquashfs -cat` 讀了 `BATMAN_BENCH_TRUST`，放在 `bench` 變數。而 `wbox-stamp.sh:5-6` 明寫不要用 `-cat` 讀戳記。

照設計做，同一個 `card405` 程序裡，會有兩個讀者用兩種方法讀同一個欄位。因為 `card_wbox_check strict` 會先擋掉不是一般檔的戳記，目前兩者不會分歧，所以這條只算 MINOR。

**修法**：`card405` 只拆一次戳記，用 `card_wbox_check` 的拆法，讓 `bench` 與旁路都從這一份讀。§2a 改正。

### MINOR-2（design，安全）golden 複製進 p6 沒有規定「只收一般檔」

**情境**

§3.8 第 2 步對映像規定了 lstat、只收一般檔、遇到連結就拒絕。第 4 步對 golden 只說「沿用 `card_wbox_check` 那種拆法」。

`wsl` 這類 channel 的映像在 `card405` 是 `TRUST=UNVERIFIED`（`card405.sh:103-108`）。以 root 拆它的目錄、再複製進 p6，如果 golden 裡有連結、裝置檔或 setuid 檔，可能把燒卡主機上的檔帶進卡裡，或在 p6 上留下特殊檔。

**修法**：golden 的複製用和映像相同的規則：只收一般檔、不跟連結、`-no-xattrs`、權限限制在 0755 或 0644，遇到其他種類就拒絕。T-O2h 加一例「golden 裡有連結」。

### MINOR-3（design，擁有權）Batman-P 由誰 commit；中斷之後重簽的說法和程式不符

**情境**

1. §3.5 寫 SBOM 與 jsonl「在同一個 commit」。可是 `record()` 根本不做 git commit（`release_sign.py:725-749`）。而 `sbom-record` 會自己 `git add` 加 commit（§9）。同一個工作樹有兩個寫入者，誰負責 commit 沒有寫；如果 `sbom-record` 用 `add -A`，會把 `record()` 還沒 commit 的 `releases/` 一起帶走。
2. §9 與 RS-REC2 寫「重簽時會覆蓋同一個路徑」。實際上：
   - `rd.mkdir(parents=True, exist_ok=False)`（`:735`）會丟 `FileExistsError`；
   - `main()` 只接 `Refuse` 與 `Nothing`（`:801-806`），所以結果是 traceback；
   - 這發生在 YubiKey **已經簽了**之後（`record(c, sign(c))`，`:799`）。
3. 中斷時留下的 `releases/<v>/sbom.cdx.json`，會被 `cve-report`「每天掃 `releases/`」當成已簽的版本。

**修法**
- 寫明由誰 commit Batman-P：例如由擁有者手動，`sbom-record` 只 `add` 自己的路徑。
- `cve-report` 只掃 `sign-records.jsonl` 裡列出的版本。
- 改正 §9 與 RS-REC2 的期望。這是 #405 既有的行為；如果要改，屬於 #405。

### MINOR-4（實作細節）R18 讀 JSON 的規則

**情境**：Ctx 先算了雜湊（`:230-234`），R18 之後再讀一次檔，`record()` 又讀第三次，中間可能被換。另外 JSON 可能有重複的鍵（Python 取最後一個，其他讀者可能取第一個），`hashes` 裡也可能有多個 SHA-256。

**修法**
- 讀一次 bytes，確認 sha 等於 `c.sha`，解析同一份 bytes，`record()` 寫的也是這一份；
- 用 `object_pairs_hook` 拒絕重複的鍵；
- `hashes` 裡恰好一個 SHA-256；`boot.img` 子元件恰好一個。

新增 RS-R18g、RS-R18h，附負對照。

### MINOR-5（實作細節）RS 裡讀 `FILES` 與 workflow 的既有讀者

**情境**
- `tests/405/release-sign-405.sh:121-122` 的 G6 期望 `gh` 被叫 **5** 次；
- `:117` 的 G4 列出 `releases/` 裡的檔；
- `rs_fixture.workflows()`（`:94-98`）產出 `subject-path: out/*`，而且沒有 `sbom` job。新的 lint 一上，G0「好的版本會被簽」就會失敗。

**修法**：在同一個 PR 裡改這三處；§2a 補上。

### MINOR-6（實作細節）p6 的大小

**情境**：`card405.sh:147,155` 的 p6 預設 200 MB，沒有預檢。OTS 的 tar 約 1.2 GB（`159-flash-and-go-ots.md:15`）。舊路徑有 #216 M9 的預檢（`build-ab-image.sh:224-226`）。

**修法**：照這一組映像的大小算出 `P6_MB`，或先預檢再寫。T-O2 加一例。

### MINOR-7（實作細節）`build-board.sh` 對 Pi 3

**情境**：§3.2 不分 board 都執行產生器。`ekh-bcm2710` 沒有 `boot.img`，產生器 rc ≠ 0，**Pi 3 的本機建置會失敗**。O6 也沒有說現場的 Pi 3 節點不在報告的範圍內。

**修法**：只對 `ekh-bcm2711` 執行；在 §3.9 寫明 Pi 3 的現場映像不涵蓋，以及原因（擁有者 2026-12-12 的決定）。

### MINOR-8（design，安全）`ots-images.yml` 自己的供應鏈

**情境**
- `ots-images.yml` 的 attest job 有 `attestations: write`，但 R11 的 lint 只涵蓋 firmware 的發版路徑（`release_sign.py:609-613`）。
- `ots-images.yml` 的 `uses:`（buildx、qemu、syft 等）有沒有釘到 40 hex 的 commit，設計沒有寫。
- syft 沒有像 grype 那樣「釘版本、驗 SHA-256」。

這些都在 R-a 之內，但 #405 對發版路徑把「釘死 actions」當成控制項。燒卡端 O2 的信任，完全建立在這個 workflow 上。

**修法**：對 `ots-images.yml` 跑同一套 `lint_workflows` 規則（在 Batman CI 裡跑）；syft 釘版本並驗 sha。

### MINOR-9（實作細節）OTS 映像本身怎麼建

**情境**：§3.7 的 build job 只描述「依 digest 拉映像」。`batman/ots` 要在 CI 裡以 arm64 **建置**：buildx 加 qemu，或用 arm64 的 runner。`deploy/ots/build-arm64.sh:10-11` 也記下了 Docker 29 上 `docker save` 的 bug。

**修法**：寫出建置步驟與 runner；T-OTS 加一例「存出來的 tar 的平台是 arm64」。A8 仍由 T-OTS6 驗。

### MINOR-10（實作細節）`sbom-record --kind field` 讀 tar 的規則

**情境**：只讀第一個 `SHA256SUMS`，沒有拒絕重複或非一般檔的 member，也不核對 `root.squashfs` 實際的內容。

**修法**：走一遍 tar 的標頭，拒絕重複或非一般檔；對 `root.squashfs` 與 `boot.img` 的 member 串流計算雜湊，不寫到磁碟。

### MINOR-11（design，安全的說法）燒卡電腦上的 actor

**情境**：§11 說「本機無特權程序…驗證的是 root 的副本」。可是擁有者的帳號在 docker 群組，等同 root（§11 自己也這樣寫）。`gh` 又以 `SUDO_USER` 的身分、用該帳號的設定與快取跑。所以 O2 擋得住的是「別的使用者」與「驗證之後才換檔」，擋不住擁有者帳號裡的惡意程式。

**修法**：照實寫進 §11，並列為殘餘。

### MINOR-12（design，DFD）STRIDE 少了兩個邊界

**情境**：STRIDE 表沒有 B8（燒好之後，p6 在 SD 卡上是明文，這就是 S-c）與 B15（載入的 tar 變成節點上的容器）。

**修法**：補兩列，說明不變的理由：沿用 #151 與既有的 payload-run 隔離。

### MINOR-13（實作細節）追溯與文字

- §4「降版：舊版 release-sign 收到六個檔」對應到 RS-R18e，可是 RS-R18e 測的是「產生器的 commit 不是 pin」。降版這一列其實沒有測試。
- T-OTS6 的負對照「manifest 帶路徑 → log 出現 UNVERIFIED」：`card405` 自己的比對與證明會先拒絕，只有旁路走得到，而旁路要 bench 映像。這個負對照的做法要重寫。
- `cve-report`「有識別碼的元件一個都沒被列成已比對」：沒有 CVE 的元件本來就不會出現在 `matches`，這條規則可能永遠成立、也可能永遠不成立。要用 canary 定義清楚。
- S2 裡的 R9、R11、R16、R17 是 `release-sign` 的列，不是威脅模型的 R-n（威脅模型的 R9 是單調值），要寫成「release-sign R9」。

### MINOR-14（實作細節）`sbom` job 用 `permissions: {}`

**情境**：`permissions: {}` 之下：
- `actions/checkout` 取公開的 firmware repo，可以；
- 同一個 run 的 `download-artifact` 與 `upload-artifact` 用的是 runtime token。

這些都是假設，§5 沒有列。

**修法**：§5 加一列 ⚠️，在第一個 PR 確認。

---

## 已查證成立的部分（✅）

- `FILES` 在 `release_sign.py:60`；Ctx 缺任何一個檔就 rc 2（`:230-234`）；R2–R6 對每個 `FILES` 呼叫 `gh`（`:364`）；R8 → R9 的順序，以及 `CHECKS`（`:684-688`）都能讓 R18 排在 `r9` 之後、`r1_confirm` 之前。
- `release-build.yml:37-48` 的 attest 是 `needs: build`，用 `download-artifact` 依名稱取產物。被呼叫的 workflow 裡多一個 job、上傳另一個產物，attest 可以取得。
- 呼叫端 `needs` 等整個被呼叫的 workflow，與 A11 一致（第一個 PR 確認）。
- lint 的 `FETCH` 只比對 `curl` 與 `wget`（`:582`），所以 `git fetch` 不會被判成違規。
- `card405.sh:170` 只 `mkfs` 一個空的 p6，確實是回歸；#405 issue 清單第 79、81 行已經記下 p6 的回歸與 O5 的隔離（`gh issue view 405`）。
- 更新包的第一個 member 是 `SHA256SUMS`（`tar -tvzf ab-payload-ekh-bcm2711.tar.gz`：`SHA256SUMS, metadata, boot.img, boot.sig, root.squashfs`）。
- golden 在 rootfs 裡的 `usr/share/batman/payload-golden/opentakserver/`，共 15 個檔，含 `ots.manifest`、`*.fw4.uci`、`verify-profile-*.sh`、`.init`，沒有 `secrets/`。`ots.manifest` 沒有 `SECRET` 行（`grep -c SECRET` = 0），所以照 golden 寫入，不會少掉 secret。
- 節點上沒有其他程式讀 `images/`（`grep -rn "images/"` 在 provision、payload-host、prov 的原始碼裡，除了 firstload 之外沒有結果）。provd 的 `guardians.go:17-43` 只看 init、rc.d 的連結與 latch，和 p6 的內容無關。
- autocommit 的 canary 是在節點上自己建的（`batman-autocommit:125-152`），不依賴 p6，所以沒有漏掉這個讀者。
- `profile.yaml` 的讀者：`profile-to-manifest.py:44` 用 `img.get("ref")`，加上 `digest` 不影響。另有 `check-hardening-env.sh`、`deploy/ots/run.sh` 會讀 `profile.yaml`，但不讀 `images[].ref`。T-OTS4 的逐位元組不變足以涵蓋。

## STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E | 本審查的發現 |
|---|---|---|---|---|---|---|---|
| B14 上游 F-108a（CI `sbom` job → 擁有者） | R2–R6 綁定 run | 換掉 rootfs 被 R6 擋；CI 說謊屬於 R-a | run 紀錄 | 產物公開 5 天；rootfs 本身也公開，SBOM 沒有增加洩漏 | `sbom` 失敗會擋 rel，**也擋所有 pin PR** | `permissions: {}` | MAJOR-4、MINOR-14 |
| F-108a′（R18 只讀 JSON） | — | 檔案在檢查之間被換、重複的鍵 | 拒簽訊息 | — | 16 MB 上限 | 只用 json | MINOR-4 |
| F-108b（`record()`、`sbom-record` → Batman-P） | 擁有者 | 兩個寫入者共用一個 index；中斷留下孤兒 SBOM | git | 私有 | 重簽時 traceback | 擁有者 | MINOR-3、MINOR-10 |
| F-108c（Batman-P → grype） | 只讀自己的 repo | 資料庫被換 ⚠️；canary 檢查比對機制 | 紀錄 | 私有 | 下不到資料庫 → 紅 | `contents: read` | MINOR-13（紅燈規則） |
| F-108d（上游 → `ots-images`） | digest 擋 | 我們自己釘了壞的版本（S-e）；workflow 的 actions 與 syft 沒有釘 | 證明 | — | 上游拒絕 → 紅 | build job 沒有 `id-token` | MINOR-8、MINOR-9 |
| B9（`card405` 燒卡） | verify 擋 | 驗證後才換檔：先複製再驗；golden 不限一般檔；**映像組與 golden 的 IMAGE 沒有比對** | 印出結果 | 主機檔可能經 golden 的連結帶進卡裡 | 連不上 → 拒；p6 太小 → 寫到一半失敗 | 旁路限 `BENCH_TRUST`；擁有者帳號等同 root | MAJOR-2、MINOR-1、MINOR-2、MINOR-6、MINOR-11 |
| B8（SD 卡，燒好之後） | — | 燒好之後換 tar（S-c → #151） | — | p6 是明文 | — | — | MINOR-12 |
| B15（p6 的 tar → 節點上的容器） | — | 名字對不上、映像不在 → 容器起不來 | firstload 的 log | — | **F1 的閘門把 payload 擋下，這是預期行為，但設計寫錯了** | payload-run 的隔離不變 | MAJOR-1、MAJOR-2 |
| 跨 repo 的 CI 介面（Batman lint ↔ firmware CI；firmware run ↔ `check-firmware-ci`） | — | — | — | — | 第 2 到 4 步之間，pin PR 全部被擋 | — | MAJOR-3、MAJOR-4 |

## R-n 對照

| R-n | 本設計 | 判斷 |
|---|---|---|
| R39（客戶如何核對自己跑的東西） | 「SBOM 記的雜湊 = 更新包 `SHA256SUMS`」 | 維持，但和 `release-scan` 的 `batman-release-sbom.cdx.json` 名稱混淆，會削弱（MAJOR-5） |
| R80（沒有資料要顯示成未知，不能顯示成好） | 沒有 SBOM → 紅；canary | 維持；孤兒 SBOM 會被當成已簽（MINOR-3）；「已比對」的定義未定（MINOR-13） |
| R100（缺、舊、壞 → 拒） | R18、`sbom-record`、`card405` 都 fail-closed | 維持；golden 與映像的 ref 不合時沒有拒絕，會讓節點在執行時才失敗（MAJOR-2） |
| R115（安裝權限不超過簽章者授權的範圍） | 節點不變 | 不適用 |
| §10 第 20 條 R-a（被竄改的建置 run） | SBOM 一起落在 R-a | 維持；`ots-images` 的 actions 與 syft 應比照 #405 第 11 列釘死（MINOR-8） |
| §10 新增 S-c、S-e、S-f | 列為殘餘 | S-f 加上 MAJOR-2 會由「舊」變成「壞」；有 MAJOR-2 的比對之後，S-f 只剩「舊」 |
| B9 與 #405 第 79 行（燒卡回歸） | 由本單補上 | 修好；測試描述錯（MAJOR-1） |

## 生命週期補查

| 路徑 | 設計寫的 | 查到的 |
|---|---|---|
| 首次開機 T2（F1） | OTS 起來 | **不會起來**：閘門只放行 valid（MAJOR-1） |
| 認領 T3 → F3，再開機 | 沒寫 | 這時才載入（MAJOR-1） |
| 恢復出廠 T8 → F1 | 不改 | payload 被拒，已載入的留著（MAJOR-1） |
| 升級：合併順序 2 到 4 之間 | 不能發 rel | 其他軌的 pin PR 也會被擋（MAJOR-3） |
| 中斷：`record()` | 重簽時覆蓋 | 會 traceback（MINOR-3） |
| 平台：Pi 3 本機建置 | 沒寫 | 會失敗（MINOR-7） |
| 依賴：每個 pin PR 都要 apt、GitHub、`sbom` job | 只寫了發版 | pin PR 也依賴這些（MAJOR-4） |

## 各 actor 的結論（摘要）

- **遠端攻擊者**：只有供應鏈一條路。
- **本機無特權程序**：
  - 在簽章電腦上：只多了 JSON，有大小上限（MINOR-4）；
  - 在燒卡電腦上：擁有者帳號等同 root，O2 擋不住這個帳號裡的程式（MINOR-11）。
- **被攻破的元件**：`sbom` job 沒有權限；`ots-images` 的 actions 沒有 lint（MINOR-8）。
- **實體取得**：B8，p6 是明文 → S-c（MINOR-12）。
- **我們自己的錯**：
  - 映像組與 golden 不一致 → 燒卡時不會發現（MAJOR-2）；
  - 狀態對照寫錯（MAJOR-1）；
  - 讀者列表不完整（MAJOR-4、MINOR-1、MINOR-5）。

## 每項修正都要的負對照

| 發現 | 負對照（拿掉修正就應該變紅） |
|---|---|
| MAJOR-1 | T-OTS6：沒有認領就重開 → 不載入；這也是修正前，設計期望「T2 就載入」會失敗的地方 |
| MAJOR-2 | T-O2i：拿掉比對 → 燒進一組 ref 不同的映像 → 節點上 `payload-run` 報 image missing |
| MAJOR-3 | 在 fixture 上對「舊的 `release-build.yml`」跑新的 lint，記下它會紅，以此證明 2b 的順序是必要的 |
| MAJOR-4 | `test-firmware-ci-watch.py` 的新例 |
| MINOR-2 | golden 裡有連結 → 拒；拿掉檢查 → 連結指向的主機檔被寫進 p6 |
| MINOR-4 | 有重複鍵的 SBOM → 拒 |
