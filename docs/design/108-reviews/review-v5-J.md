# #108 SBOM 設計 v5 — 審查 J（第五輪，獨立、對抗式）

日期：2026-12-14。審查對象：`C:\src\v203\Batman-108\docs\design\108-sbom-design-v5.md`（Batman-108 `ac9f01b`）整份，以及 `108-ladders.mmd`、`108-sbom-states.svg`、`108-stop-round3.md`。
規則：擁有者全域規則「Design review」全部、`REVIEW.md`、brief-v5。擁有者的結構決定 S1–S4、燒卡搬到 #405 不重議；下面只在不安全或做不到時才碰到它們。
唯讀：除本檔外沒有寫任何東西；`gh issue view` 只讀 #73、#108、#405 的內文。

**判定：APPROVE-WITH-CHANGES**（2 個 design MAJOR、10 個 MINOR、3 個 implementation detail；沒有 BLOCKER，結構不用推翻）。
依擁有者規則，J-1、J-2 是 design MAJOR，修完要整份再審一次。J-1 是 `108-stop-round3.md` 寫下的第一個共同點（沒有從程式碼列出所有呼叫點）**第五次出現**，請擁有者留意。

---

## 先講結論：信任鏈本身站得住

- **`sums` 的修法有效**（H-1）：job output 只能由寫它的 job 寫；attest 在本機比對下載的五個檔，再對本機檔做證明；簽章端還有 R2–R6 對每個檔各自驗證（`release_sign.py:362-388`）。被攻破的 `sbom` job 能覆蓋 `firmware-ekh-bcm2711`，但改不了 `needs.build.outputs.sums`。它也拿不到 `id-token`，因為那只在 attest job（`release-build.yml:40-43`）。它也拿不到 `key-build`：那個檔在另一台 runner 上；secret 也只有在被引用時才會進環境。
- **R18 只讀 JSON**（S1）符合 in-toto CycloneDX predicate 的綁定方式，簽章電腦沒有新的解析器。
- **節點不受影響**：更新包的成員集合不變。`MEMBERS` 見 `release_sign.py:61`；#405 版的 `build-ab-payload.sh:122` 寫的是 `SHA256SUMS metadata boot.img boot.sig root.squashfs`。`go-version-m.txt` 只進 CI 產物，不進更新包。所以 `lifecycle-states.md` 的 F1、F3、F4、F5、F6、S-slot、S-ota、S-p6、T2、T8 都不受影響。我同意 §6d。

漏洞在兩頭：
- **介面那頭**：呼叫 `build-firmware.yml` 的 workflow 沒列全（J-1），`permissions` 的前提也錯了（J-5）。
- **出處那頭**：`--ci-run` 讀到的出處和 SBOM 檔之間沒有綁定（J-2）。

---

## 發現

### J-1 MAJOR — design（介面：讀者沒列全）——`build-firmware.yml` 有 7 個呼叫者，§2a 只列 3 個

- **情境**：§3.4 在共用的 `build-firmware.yml` 裡加了三樣東西：build job 的 `sums` output、`go-version-m.txt`、新的 `SBOM ekh-bcm2711` job。§2a 的呼叫者只列了 `release-build.yml`、`build-pr-bcm2711.yml`、`repro-108.yml`。
- **證據**：實際有 7 個呼叫者。另外 4 個是：
  - `build-pr-bcm2710.yml:32`
  - `build-pr-halowlink2.yml:24`
  - `build-pr-hd01v2.yml:24`
  - `build-pr-venice.yml:24`

  這是用 grep 在 `firmware/.github/workflows` 找 `build-firmware.yml` 得到的。其中 venice 的觸發條件包含 `feeds.conf.default`（`build-pr-venice.yml:7-14`），所以合併順序 ④ 本身（它會改 pin），以及之後每一個 pin PR，都會跑這 4 個 workflow。

  §3.4 第 2 項沒有說 `sums` 那一步只在 `ekh-bcm2711` 跑。但五個檔只有 `ekh-bcm2711` 才產生（`build-firmware.yml:334-345`）。如果這一步沒有加板子的條件，venice、halowlink2、hd01v2 的建置會在 `sha256sum` 失敗。

  另外，J-5 的 `actions: read` 會在**載入時**讓這 4 個呼叫者全部失敗，因為它們都是 `permissions: contents: read`（各檔的 `:3-4`）。

  這些呼叫者都沒有列、也沒有測試。T-CI6 只涵蓋 `repro-108`。依規則，讀者沒有列、也沒有測試，就是 MAJOR。
- **修法**：
  - §2a 列出全部 7 個呼叫者，寫明每一個在新形式下怎麼處理（`sbom` 因板子條件跳過；`sums` 只在 `ekh-bcm2711` 寫）。
  - §3.4 寫明 `sums` 放在 `Build A/B OTA payload` 的 `if [ board = ekh-bcm2711 ]` 區塊裡。
  - 新增 T-CI8：④ 的 PR 觸發的 venice、halowlink2、hd01v2 run 都是綠的。負對照：在 scratch run 拿掉板子條件 → venice 變紅。

### J-2 MAJOR — design（安全：出處）——`--ci-run` 沒有把 SBOM 綁到那個 run

- **情境**：`sbom-record --sbom F --ci-run N` 會用 `gh api` 讀 run N 的 `repository`、`head_branch`、`event`、`head_repository`，把結果記進 `record.json`。但工具**沒有檢查 F 真的是 run N 的產物**。

  發生的方式有兩種：
  - 擁有者手邊混了不同 run 的檔（我們自己的錯）；
  - 有人給了一份 SBOM：裡面的 rootfs 雜湊抄自公開的更新包（雜湊是公開的），元件清單卻刪掉了有漏洞的元件。

  這兩種情況下，雜湊比對都會過，報告也會把這份標成「main 的 run」。

  另外，分類方式沒有寫：fork 的分支可以就叫 `main`，所以 `head_branch == main` 不代表那是 main 的 run。
- **證據**：
  - §3.6「出處」只寫了讀回這四個欄位。
  - §6f 的 S 欄寫「冒充出處：用 gh api 讀回，並在報告標示」，這個說法比實際做到的多。
  - T-REC6 只測 fork 的標示，沒有測「SBOM 不是那個 run 的」。
- **修法**（不用新增機制，改成工具自己取檔）：
  - 給了 `--ci-run` 時，`sbom-record` 自己用 `gh run download N -R <firmware> -n sbom-ekh-bcm2711` 取 SBOM，放進一個新的空資料夾；這時拒絕另外給的 `--sbom`。
  - 「main 的 run」的條件：`event == workflow_dispatch`，而且 `head_repository.full_name == firmware`，而且 `head_branch == main`，而且 `head_sha` 在 main 上（compare 的結果是 `identical` 或 `behind`）。
  - `gh` 失敗 → 拒絕，不改記成 local。
  - **負向測試**：
    - T-REC6b：fork 的 PR、分支名叫 `main` → 標成「來自 fork」；
    - T-REC6c：同時給 `--sbom` 與 `--ci-run` → 拒絕。
  - **負對照**：只看 `head_branch` 分類 → 被標成「main」。

### J-3 MINOR — design（安全：TOCTOU）——R18 讀的 bytes，和 R6 驗過的雜湊之間沒有綁定

- **情境**：
  - `Ctx.__init__` 先讀一次 SBOM 檔，算出 `c.sha`（`release_sign.py:229-234`）。
  - R18 之後**再讀一次**同一個檔。
  - `record()` 會「在 `rd` 裡寫 `sbom.cdx.json`」；如果它是從 `art/` 重新複製，那就是第三次讀檔。

  如果檔案在兩次讀之間被換掉，R18 驗的、存進 Batman-P 的那一份，就不是被證明的那一份。v5 寫的「只讀一次」只管到 R18 自己。
- **修法**：
  - R18 第 0 步：`sha256(bytes) == c.sha["sbom.cdx.json"]`，不符就拒絕；
  - `record()` 寫入 R18 手上的同一份 bytes。
  - **負向測試**：用假的 `gh` 讓 R6 過，`Ctx` 建好之後換掉檔 → R18 拒絕。
  - **負對照**：拿掉比對 → 簽了，而且存進去的是換過的檔。
- 另外兩點：
  - JSON 用 `bytes.decode("utf-8")` 嚴格解碼。
  - `parse_constant` 拒絕 `NaN` 與 `Infinity`。
  - `ValueError`（例如超過 4300 位數的整數）也當成 R18 拒絕。

### J-4 MINOR — design（中斷、死路）——`record()` 中斷的處理宣稱過頭，出路也沒有寫

- **情境**：`record()` 先寫 `out/manifest.cbor`，之後才建 `rd`（`release_sign.py:726-737`）。

  如果中斷發生在這兩步之間，已經有一份**簽好的 S** 留在 `out/`，但 `releases/<v>` 不存在。下一次執行時，簽章前檢查會過，R10 也會過（日誌裡沒有這一版）→ 簽出第二份 S。如果擁有者這次用的是重建的 run（同一個 commit，同一個版本字串，rootfs 不可重現），兩份 S 的內容會不同。

  所以 §9 寫的「不會簽出第二份 S」不成立。另外，「`rd` 已存在 → 請人處理」是個死路，但出路沒有寫下來（設計寫「依 #405 既有的處理方式」，#405 的程式只有一行註解）。
- **修法**（不新增機制）：
  - 把 `rd.mkdir(exist_ok=False)` 移到 `out/` 寫入之前。這樣 S 落到磁碟的第一個地方就是 `rd`，簽章前檢查一定看得到。
  - 在 §9 寫出人工出路：
    - `rd` 完整、jsonl 缺 → 用 `rd/record.json` 那一行補進 jsonl 與 log（給一個指令）；
    - `rd` 不完整 → 刪掉 `rd` 與 `out/manifest.cbor`，再重簽。
  - 新增 RS-REC3：在 S 產生之後、`rd` 建立之前讓程式死掉 → 下一次被拒，或是至少沒有第二份不同的 S。
  - **負對照**：照今天的順序 → 第二份 S 會簽出來。

### J-5 MINOR — implementation detail——`sbom` job 要的 `actions: read` 給不出來，也用不到（A11）

- **證據**：
  - 呼叫者在 workflow 層都是 `permissions: contents: read`：`release-build.yml:13-14`、`build-pr-bcm2711.yml:16-17`，以及 J-1 裡另外 4 個 PR workflow 的 `:3-4`。
  - 被呼叫的 workflow 只能把權限**降低**。要求更多權限時，GitHub 會在載入時拒絕整個 run（錯誤訊息類似「nested job is requesting 'actions: read', but is only allowed 'actions: none'」）。⚠️ 這來自 GitHub 文件與已知行為，我沒有實跑。
  - `download-artifact` 下載**同一個 run** 的產物時，用的是 runtime token，不用 `actions: read`。
- **修法**：`permissions: {contents: read}`，A11 照這樣改。
- **測試**：④ 的 PR run 本身。負對照：加回 `actions: read` → run 在開始時就失敗。

### J-6 MINOR — design（介面）——`check-firmware-ci.py` 的前綴，設計的說法和事實相反

- **證據**：API 給的 job 名字是「呼叫端名 / 被呼叫端名」。`test-firmware-ci-watch.py:46` 寫的就是 `BUILD = "Build ekh-bcm2711 / Build ekh-bcm2711"`。所以新 job 的名字是 `Build ekh-bcm2711 / SBOM ekh-bcm2711`，**會**符合前綴（`check-firmware-ci.py:90-92`）。
- **影響**：結果不會錯。`sbom` 要等 build 完才跑（`needs: build`），而且只看 `status=success` 的 run，所以不會誤判通過。但 §2a 的說法錯了，T-CI7 的負對照（「改名成 `Build ekh-bcm2711 SBOM` → 誤判」）建立在錯的前提上，驗不到東西。
- **修法**：
  - 更正 §2a；
  - T-CI7 的 fixture 加上 `Build ekh-bcm2711 / SBOM ekh-bcm2711` 這一列；
  - 或者把比對改成完全相等 `Build ekh-bcm2711 / Build ekh-bcm2711`，並附負對照。

### J-7 MINOR — design（安全：D）——`sbom-record` 讀 tar 沒有大小與數量的上限

- **情境**：契約只限制了 JSON（16 MB）與 `SHA256SUMS`（64 KB）。下面這些都沒有上限：
  - 更新包本身的大小；
  - 解壓後的總量（gzip bomb：宣稱一個 1 TB 的 `root.squashfs`，就要串流算好幾個小時）；
  - 成員的數量（`tarfile` 在串流模式下仍會把 `members` 留在記憶體）；
  - pax 與 GNU longname 標頭的大小（`tarfile` 會把整段標頭讀進記憶體）；
  - `root.squashfs` 成員根本不存在的情況。

  §6f 的 D 欄寫「超大檔：有上限」，比實際做到的多。
- **修法**：
  - 更新包 ≤ 1 GiB；
  - 解壓用計數的 reader 包起來，總量 ≤ 2 GiB；
  - 成員集合必須**等於** `MEMBERS`（沿用 R7 的常數，`release_sign.py:61`）；
  - pax 與 GNU 標頭 ≤ 4 KB；
  - 讀到結尾都沒有 `root.squashfs` → 拒絕。
- **測試**：T-REC8 每一條各一例，負對照是拿掉那一道。

### J-8 MINOR — design（安全：T、I）——CVE 報告：canary 擋不住的事，以及不受信任的 SBOM 和私有資料放在一起

- **情境 1**：canary 只抓得到「資料庫什麼都比對不到」。資料庫被惡意或錯誤地**少了某幾條** CVE，canary 抓不到。§6f 寫「假的資料庫：canary」，比實際做到的多，殘餘也沒有寫出來。
- **情境 2**：`field/` 裡有標成「來自 fork」的 SBOM，是攻擊者可以塑造的 JSON。grype 解析它的時候，同一個 job 裡有 Batman-P **整個 repo** 的 checkout，裡面有未修弱點的私有紀錄。⚠️ grype 是 Go 寫的，被利用的可能性低。
- **修法**：
  - 殘餘寫成「信任 Anchore 的資料庫發佈（只靠 TLS）」，放在 §11 與威脅模型 §10。
  - 打開 grype 的資料庫年齡檢查（`db.validate-age`、`max-allowed-built-age`）。
  - checkout 只拉 SBOM 的路徑（sparse）。
  - fork 出處的紀錄預設拒收；或者至少不和私有檔放在同一個 job 掃。
  - **測試**：資料庫過期 → 紅；負對照：把年齡檢查關掉 → 綠。

### J-9 MINOR — design（範圍要讓擁有者知道）——O6 對今天的現場是零涵蓋

- **事實**：
  - 現場跑的是舊格式（stop-round3 的 E-2；firmware main 還沒有 boot.img）。v5 對舊格式回 rc 2。
  - stop-round3 的選項四提過「用同一個 commit 重建一次，標成近似」，這做不到：產生器需要 `boot.img`（§3.1），舊格式的建置沒有。v5 **默默拿掉了**這個選項。
  - SBOM 產物只保留 5 天（`build-firmware.yml:359`）。部署超過 5 天才去記錄，就記不到了；L9 沒有「產物過期」這個情況。
  - §14 卻寫「沒有新的要擁有者決定」。
- **修法**：
  - §3.6 與 §14 照實寫：「O6 從第一個新格式建置部署到現場時才開始；今天的現場版本在報告裡會一直是未知」。
  - L9 加上「產物過期」的情況。
  - 把「部署當天就跑 `sbom-record`」寫進部署步驟。
  - 交給擁有者確認。

### J-10 MINOR — design（測試）——負對照還是「—」，有些安全宣稱沒有負向測試

- **證據**：§0 說 G-m13、H-14 已經修了，§11 說「每一列都寫了負對照」。但下面這些列還是「—」：
  - RS-R18-missing（應該是：從 `FILES` 拿掉 SBOM → 簽了）；
  - T-RS-old；
  - T-REC2；
  - T-REC6；
  - T-CI6；
  - T-RS0。

  另外這幾個宣稱沒有任何測試：
  - 「`sbom` job 不引用任何 secret、沒有 `id-token`」；
  - 「`sbom/` 裡只有一個一般檔」的實際行為；
  - Batman-P 報告的 `persist-credentials: false` 與 `contents: read`。
- **修法**：
  - 每一列補上負對照，或寫明為什麼是純正向的。
  - RS-L1 的 lint 加上「`sbom` job 不得引用 `secrets.`、不得有 `id-token`」。
  - 新增一個 `sbom/` 多一個檔 → attest 停下的 scratch 測試。

### J-11 MINOR — design（供應鏈）——「照 commit 取」不能證明那個 commit 在上游

- **情境**：GitHub 讓人透過主 repo 的網址，取到只存在於某個 fork 裡的 commit（同一個 fork 網路共用物件）。⚠️ 這來自公開的研究，我沒有實測。

  兩個地方用了「照 commit 取」：
  - `sbom` job 的 `git fetch` 產生器：發版時 R8 會檢查 pin 在 Batman main 上（`release_sign.py:446-447`），有擋到；
  - OTS 的 `pip install --no-deps git+…@<SHA>`：**沒有任何檢查**。有人在升級 PR 裡給了一個 fork 上的 SHA，審查時看不出來。這比 S-e 更窄，但 S-e 沒有涵蓋它。
- **修法**（延伸既有的「版本等於 ref」檢查，不是新機制）：CI 用 `git ls-remote --tags` 確認 OTS 的 SHA 等於指定上游 tag 的 commit。
- **測試**：用 fork 上的 SHA → 紅。

### J-12 MINOR — design（殘餘的歸屬）

- S-b → #405 清單：✅ 有（#405 內文「簽章電腦上的映像解析要隔離」那一項）。
- S-d → #73：#73 的內文沒有提到（`gh issue view 73` 用 grep 找 108、S-d、SBOM，只找到 epic 的列）。
- S-e 寫「擁有者知悉」：沒有決定的日期，也沒有追蹤的地方。
- S-c、S-f：#405 清單沒有點名，只有燒卡那一項大致提到。
- **修法**：凍結時每一條都寫上擁有者、日期、放在哪裡，並把 #73、#405 的清單補一行。

### J-13 MINOR — implementation detail——attest 與 lint 的細節

- `release-ekh-bcm2711` 的上傳清單與 `SHA256SUMS.release` 要加上 `sbom.cdx.json`（`release-build.yml:57, 66-77`）。否則擁有者下載後，`Ctx` 會回 rc 2。
- `sums` 必須**恰好**五行、恰好那五個名字。`sha256sum -c` 對空的或不完整的輸入，不能算通過（`ab-payload-*` 與 `payload.tar.gz` 的名字也要對應好）。
- R11 的 lint 是用 regex 比對文字。寫了比對、但比對不起作用（例如後面接 `|| true`）也會過。要 lint 一段固定的步驟文字，再加上 T-CI5 的行為測試。另外，T-CI5 只能在**複製出來的** workflow 上跑，因為 `ref-check` 只放行 main（`release-build.yml:20-23`）。要寫明是 RS-L1 把真正的檔綁到同樣的步驟。
- §3.4 寫「多做三件事」，下面只列了兩件。

### J-14 MINOR — implementation detail——`ots-images.yml` 套「同一套 lint」做不到

- `lint_workflows` 是寫給 `release-build.yml` 用的（`release_sign.py:609-650`）：只能用 `workflow_dispatch` 觸發、要有 `release: true`、要檢查 ref。另外 FETCH 規則禁止 curl 與 wget（`:582`）。
- `ots-images.yml` 有 PR 觸發，syft 也要從網址下載，所以這套 lint 一定不過。
- **修法**：寫明套用哪幾條（actions 釘 40 hex、沒有 `continue-on-error`），以及 syft 用什麼方式取得（釘住的 action，或下載後驗 SHA-256），並附測試。Batman-P 的 grype 也一樣。

### J-15 MINOR — design（生命週期）——把 pin 退回 ② 之前，所有 firmware PR 都會紅

- **情境**：§4 的「降版」只寫了 `release-sign` 那一側。如果 firmware 的 pin 退回一個沒有 `image_sbom.py` 的 Batman commit（例如退回去追查問題），`sbom` job 照 pin 取不到產生器 → 每個 pin PR 的 gate 都紅。
- **修法**：在 §4 加一列，寫明這是刻意的 fail-closed，出路是在 Batman 上往前 revert。`sbom` job 在取不到產生器時回 rc 2，並印出明確的訊息。
- **測試**：pin 指到 ② 之前 → 紅，訊息正確。

---

## STRIDE 逐邊界、逐流

| 邊界 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| **B14 上游，F-108a**：CI 的 build → `sbom` → attest | ✅ R2–R6，每個檔各自驗 | ✅ 覆蓋產物 → `sums` 擋（⚠️ A9、A10 要靠 T-CI5 實跑）；CI 整個說謊 → R-a | ✅ 來源證明與 run 紀錄 | ✅ O1：映像本身就是公開的，擁有者已接受（#108 內文） | ⚠️ 產生器壞了 → 所有 pin PR 紅（刻意的）；**J-1、J-5**：其他板子與載入失敗 | ✅ 沒有 `id-token`；secret 沒被引用就不會出現；⚠️ 沒有 lint 擋住（J-10） |
| **B14 上游，F-108a′**：簽章電腦上的 R18 | — | ⚠️ **J-3** 兩次讀檔之間被換 | ✅ 拒簽訊息 | — | ✅ 16 MB、深度上限 | ✅ 只解析 JSON，沒有新的解析器 |
| **F-108b**：`sbom-record`（擁有者電腦）← 不受信任的更新包與 SBOM | ❌ **J-2** 出處沒有綁定 | ✅ 路徑白名單與 `resolve()`；⚠️ 寫入不是原子的（J-4 的同類） | ✅ git 加上 `record.json` | — | ⚠️ **J-7** 沒有大小與數量的上限 | ✅ 擁有者的身分，不解開檔 |
| **F-108b′**：GitHub API → `sbom-record` | ⚠️ `head_branch` 可能被誤用（J-2） | 信任 GitHub（R-c） | — | `--ci-run` 只有數字 | `gh` 失敗要拒絕（J-2） | — |
| **F-108c**：grype 資料庫 → Batman-P 報告 | ✅ 只讀自己的 repo | ⚠️ **J-8** 少掉部分 CVE 抓不到 | ✅ workflow 紀錄 | ⚠️ **J-8** 不受信任的 SBOM 和私有檔放在一起 | ✅ 逾時 → 紅 | ✅ `contents: read` |
| **F-108d**：Docker Hub、PyPI、snapshot → `ots-images` | ✅ digest、雜湊 | ⚠️ **J-11** git SHA；S-e | ✅ 來源證明（只在 main 的 dispatch） | ✅ 無秘密 | ✅ 逾時 → 紅 | ✅ build job 沒有 `id-token` |
| B8、B9、B15、F14 | 本單不改；我查證過更新包的成員集合不變 | | | | | |

## R-n 對照

注意：`release_sign` 的列名 R1–R18，和威脅模型 §9 的 R1–R18 撞名（例如威脅模型的 R18 是「root 與復原材料都遺失」）。威脅模型的文字更新時，請寫成「release-sign 的 R18」。

| R-n | 本單的影響 | 說明 |
|---|---|---|
| R39 | **維持，並延伸** | 客戶可以比對 SBOM 與 `SHA256SUMS`；原始碼的 SBOM 和映像的 SBOM 分開寫 |
| R77、R115（F14） | 維持 | SBOM 不進更新包，節點的更新路徑不變 |
| R82 | 不適用 | 沒有新的 root 等級權利 |
| R40 | 維持 | 沒有新的秘密顯示給人看 |
| R41 | 維持 | grype 用 runner 的時鐘判斷資料庫年齡，那不是節點上的安全決定 |
| §10-7、§10-20 的 R-a | **範圍擴大**（擁有者在 S1 已接受） | SBOM 的忠實程度落在 R-a；被攻破的 `sbom` job 也算在內。威脅模型的文字要在凍結時寫進去 |
| §10-20 的 R-c | 多一個依賴 | 現場紀錄的出處，信任 GitHub API（J-2） |
| §10-20 的 R-d | 維持 | 簽章電腦只多了讀 JSON |
| 新的殘餘 | S-b、S-d、S-e，加上 J-8 的資料庫信任 | 歸屬見 J-12 |

## 各 actor

- **遠端攻擊者**：只能走上游。透過 fork 的 commit（J-11）；或者做一份 SBOM，只換元件清單、雜湊照抄，再讓它被貼上「main 出處」的標籤（J-2）。
- **本機無特權程序**：在簽章電腦上，只有和擁有者同一個身分的程序才寫得到 `art/`。這種程序本來就什麼都做得到；但 J-3 的修法很便宜，而且可以順便擋掉擁有者自己的錯。
- **被攻破的 CI job 或 action**（brief 的重點）：
  - 覆蓋產物：被 `sums` 擋下；
  - 寫 job output：做不到；
  - 拿 `id-token` 或 `key-build`：做不到；
  - 寫入 cache：rel 建置不 restore cache（`build-firmware.yml:84`），所以這條路沒用；
  - 影響「照 commit 取的產生器」：發版時被 R8 擋下；
  - 影響 fixture：fixture 在 Batman repo 裡，靠 PR 審查（R-b）。
- **被移除的成員、實體取得**：不適用，不碰節點與卡。
- **我們自己的錯**：J-1（呼叫者漏列）、J-4（`record()` 的順序）、J-9（範圍沒告知擁有者）、J-15（pin 退回）。lint 擋到其他軌的 PR：⑤ 放最後，有效。另外要寫明：其他軌的 firmware 分支要先合入 ④，才能把 pin 指到 ⑤ 之後。

## 第一份 PR 要實跑、而不是再審一輪的

- T-CI5：覆蓋產物這一招與 `sums` 的比對（A9、A10）。
- J-5：④ 的 PR run 能不能啟動。
- J-1：④ 觸發的 venice、halowlink2、hd01v2 run 都是綠的。
- T-CVE1：比對率的數字。
