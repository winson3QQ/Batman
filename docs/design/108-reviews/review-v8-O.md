# 審查 O：`108-sbom-design-v8.md`（第八輪，獨立對抗式審查）

審查範圍：v8 全文（不只第七輪的修改），加上 brief 指定的基準文件與程式。依全域規則「Design review」與 `C:/src/Batman-app/docs/design/REVIEW.md`。v8 開頭列出的擁有者決定（D1–D4、O1、O3、O4、O6、S1、選 A、第七輪後四項）不重新討論；以下沒有一項認為它們不安全。

## 0. 證據分類（照擁有者的回報規則）

**✅ 已查證（附原始輸出或 `file:line`）**
- `readers.sh` 唯讀重跑，輸出與 `108-readers.txt` **逐字相同**：
  `diff <(108-readers.txt) <(bash tests/108/readers.sh C:/src/v203/Batman origin/main origin/test/405-release-sign C:/src/v203/firmware origin/main origin/test/405-release-build C:/src/Batman-P)` → 沒有輸出，`exit 0`。
- R1：`release_sign.py:319-322`（#405 分支）`last = log[-1]` … `json.dumps(rec[-1], sort_keys=True) != json.dumps(last, sort_keys=True)` → 拒。R1 不讀 `sha256` 的內容，只比兩行是否逐字相等。
- `record()`：`release_sign.py:729-748`。同一個 `line = json.dumps(entry, sort_keys=True)` 寫進 `record.json`（:739）、`sign-records.jsonl`（:742-743）、`sign.log`（:746-748）。`entry["sha256"] = c.sha`（:730），而 `c.sha` 是 `Ctx` 依 `FILES` 逐一填的（:229-234）。所以 `FILES` 加第六個檔，三份紀錄自然多一個鍵；`attestation-%s.json`（:740-741）自然多出 `attestation-sbom.cdx.json.json`。v8 的 M-1 描述正確。
- R10：`release_sign.py:484-489` 只讀 `version`。多一個鍵不影響。
- 新舊混用（降版）：RS 的 `seed()` 寫的就是舊格式（`"sha256": {}`，`release-sign-405.sh:60-64`），同一行寫進 log 與 jsonl。新版 R1 收到舊版的最後一筆、舊版 R1 收到新版的最後一筆，兩份都由同一次 `record()` 寫出，比較結果都是相等。A15 成立。
- RS 的 G6 數 `gh` 的呼叫次數是 5（`release-sign-405.sh:121-122`），所以一定要改成 6；G4（:117-119）只檢查列出的檔存在，多兩個檔不會讓它失敗。
- `check-firmware-ci.py:31`（`BUILD_JOB="Build ekh-bcm2711"`）、`:90-92`（`startswith`）、`:98`（`status=success`）。測試：`test-firmware-ci-watch.py:46-48,73,77`。判定條件 `("OK:" in out) == (want_rc == 0)`（:77），代表 T-CI7 一定得選一個 rc。
- firmware `build-pr-bcm2711.yml`（origin/main）：`concurrency: cancel-in-progress: true`；兩個呼叫端 `Checks ekh-bcm2711`（`checks_only: true`）與 `Build ekh-bcm2711`；`gate` 用 `needs.*.result`。
- `firmware-ci-watch.yml:10-11`（Batman origin/main）的註解寫明用短名 `"Build ekh-bcm2711"` 找 build job。這是另一個要跟著改的讀者。
- `build-firmware.yml`（firmware test/405-release-build）：
  - witness-root 由 `unsquashfs4 … || true` 拆出（:263），並且和 `root.squashfs` 是同一個檔（`pick-rootfs.sh`，:254 與 :318）；
  - 上傳的是 `artifacts/<board>/*`，產物裡本來就有 `*.img.gz`、`sha256sums`、`BOARD_INFO.txt`、`batman-build.txt`；
  - `check-go-toolchain.sh:18-19` 用的是 staged go（`staging_dir/hostpkg/lib/go-$V/bin/go`），不是 runner 的 go。
- `build-release.yml`（firmware origin/main，約 :193-210）：用 `pattern: firmware-*` 下載，但只複製 `*.img.gz`、`*sysupgrade.bin`、`sha256sums`。**`go-version-m.txt` 不會被發佈到 GitHub Release。**
- `release-build.yml`（#405）：上傳清單是明列的（:66-77）；attest 只有 `actions/attest-build-provenance` 一個步驟，產生一份證明、多個 subject（:58-65）。
- `lint_workflows` 的 `FETCH`（`release_sign.py:582`）只認 `curl`／`wget`。`SBOM` job 的 `git fetch` 與 `apt` 不會觸發它。
- 更新包的第一個成員是 `SHA256SUMS`（Batman `scripts/build-ab-payload.sh:108`：`tar … SHA256SUMS metadata boot root.squashfs`），和 `sbom-record` 的「第一個成員必須是 SHA256SUMS」一致。
- Batman-P origin/main（`4ba792b`）沒有任何 `.github/workflows`。`cve-report.yml` 會是第一個，Batman-P 裡目前沒有其他 workflow 會還原 cache。

**⚠️ 推論，沒有實測**
- 從 `permissions: {}` 的 job 上傳產物：上傳用的是 `ACTIONS_RUNTIME_TOKEN`，不是 `GITHUB_TOKEN`；P7a 的下載走的是同一個 token。推論上傳也會成功，但仍要靠 T-CVE7 實測。
- 同一個 runner 上，任何一個 step 都讀得到 job 的 token（2025 年 tj-actions/changed-files 事件就是讀 Runner.Worker 的記憶體）。這是公開事件的推論，本輪沒有重現。

**❌ 沒做**：沒有在 GitHub 上跑任何東西，沒有用 `gh api`（照 brief 只做唯讀的本機查證）。

---

## 1. 發現

沒有 BLOCKER，沒有 MAJOR。CVE 報告這個機制本輪沒有 design MAJOR，**停止規則沒有觸發**。

### O-1　MINOR　design（介面 C9、生命週期）：`check-firmware-ci.py` 新的判定，仍沒寫出 rc 與「算不算涵蓋」（第四輪被提出）

**情境**
- v8 §2a、C9、T-CI7 只寫「build 綠、SBOM 紅 → 印『build 成功，SBOM job 失敗』」。第七輪 M m-1 問了三件事：exit code、這種 run 算不算涵蓋了 pin、讀不到時怎麼辦。後兩件仍然沒有答案。
- 下面這幾條現場的路一定會走到，v8 都沒寫：
  1. **② → ③ 之間**：Batman 先合併新的腳本，firmware 的 run 裡還沒有 `SBOM` job。如果實作寫成「SBOM 必須 success 才算 OK」，watch 會從 ② 一路紅到 ③，正好訓練擁有者忽略這個 watch。它存在的理由，是兩次沒人發現的 Actions 停用。
  2. **SBOM 紅的 run 比較新，比較舊的 run 全綠**：取哪一個？
  3. **`SBOM` job 是 skipped 或 cancelled**：前者發生在 `checks_only`；後者發生在 `cancel-in-progress: true`，`build-pr-bcm2711.yml` 開頭就設了。
  4. **改讀 `completed`**：最新 50 個 run 會包含 failure 與 cancelled，可能把真正成功的 run 擠出視窗，造成「Actions 被停」的誤報。
  5. **涵蓋的意思變了**：今天要求整個 run 成功；改成只看 build job 之後，gate 紅的 run 也可能算涵蓋。
- §8 P0 那一列寫「擁有者看到 watch 印出『SBOM 失敗』」。這只有在 rc ≠ 0 時才成立：排程的 workflow 綠了，不會寄信給任何人。
- `firmware-ci-watch.yml:10-11` 的註解也是讀者，沒有列出來。

**證據**：`check-firmware-ci.py:90-120`；`test-firmware-ci-watch.py:77`；`build-pr-bcm2711.yml`（concurrency、`checks`／`build-ekh-bcm2711` 兩個呼叫端）；M m-1、N-7、J-6、K-7。

**修法（不加新機制）**：在 C9 放一張判定表，一列一種情況，寫明 rc 與訊息：
- build success 而且 SBOM success → 0（涵蓋）；
- build success、SBOM job **不存在**（③ 之前的 run）→ 0（涵蓋），並在訊息裡註明；
- build success、SBOM failure 或 cancelled → 1，印「build 成功，SBOM job 失敗」；建議判定的依據是「含有 pin 的最新一個 full-build run」；
- build 不是 success → 照今天的邏輯，看下一個 run；
- 讀不到 → 1，照今天的寫法（nothing was judged）。

另外：
- 視窗改成「讀到第一個 build success 的 run 為止」，或保留 `status=success` 的查詢，再加一個只取最新失敗 run 的查詢。
- T-CI7 每一列一個案例，各自固定 rc。
- 把 `firmware-ci-watch.yml:10-11` 列進 §2a。
- 這一項是契約，不能延到實作才決定；但它是一張表，不需要新機制。

### O-2　MINOR　implementation detail：T-CI7 寫的負對照，實際上會走到另一條路

**情境**：T-CI7 說，用今天的程式跑 →「找不到 run，印『Actions 被停』」。但新的 fake 是為 `runs?status=completed…` 準備答案的。今天的程式查的是 `runs?status=success&per_page=50`，fake 沒有這個網址的答案，會 `exit 1`（`test-firmware-ci-watch.py:24-25`）→ `Unreadable` → 印出 `FAIL: could not read GitHub, so nothing was judged`。它不是因為「沒看到失敗的 run」而失敗。

**會抓到它的測試**：fake 同時提供 `status=success` 的空清單與 `completed` 的清單；負對照斷言的訊息是 `:116-119` 的那一段（不是 `nothing was judged`）。

### O-3　MINOR　design（介面 C12）：`collect` 讀 `sign-records.jsonl` 的契約，少了幾種缺、壞的情況

**情境**（都是我們自己的錯，或部署順序本來就會造成的）：
1. **jsonl 不存在**：④ 擁有者的第一筆紀錄可能是 `field/`，那時還沒有任何 `rel` 簽過；⑤ 上線後，jsonl 不存在。紅還是「沒有 releases」？沒寫。
2. **jsonl 有鍵，但 `releases/<v>/sbom.cdx.json` 不在**：擁有者 commit 了 jsonl，忘了 `git add` 那個檔。C12 沒有這一格。應該是紅：紀錄說有，檔卻不在。
3. **檔在，jsonl 沒有鍵**：例如舊版簽的，擁有者自己把 CI 的 SBOM 複製進去。v8 會靜靜忽略，摘要應該列出「有檔但沒有簽章雜湊，未掃」。
4. **jsonl 某一行不是 JSON，或同一個版本出現兩次**：#405 的 `record()` 註解（:744-745）寫明，中斷後要人手整理，所以這是真的會發生的事。
5. **`releases/<v>/` 存在，但 jsonl 沒有這個版本**：T-CVE5 已經涵蓋，但沒寫進 C12。

**修法**：C12 改成一格一個情況（缺、空、壞、重複、有鍵無檔、有檔無鍵），各寫是紅、標示還是略過；T-CVE6 每格一例，負對照是拿掉那一格的處理。

### O-4　MINOR　design（安全：過度宣稱）：`releases` 的標籤寫得比能證明的多

**情境**：摘要寫「簽章時 RS-R18 綁定過，雜湊已核對」。核對的對象是同一個 repo 裡的 jsonl，所以能同時改 jsonl 與 SBOM 的 Batman-P 寫入者（擁有者的電腦，或推得上去的人）可以讓它照樣顯示「已核對」。第七輪 N-1 的修法要求的標籤是「與 jsonl 記載的簽章雜湊相符」，並且註明「log 與 jsonl 的交叉核對只在簽章時（R1）做」。v8 只做了比對，沒有照實改標籤。

**修法**：標籤改成「與 `sign-records.jsonl` 記載的雜湊相符（這份 jsonl 與 SBOM 在同一個 repo）」；§11 加一句這個比對擋不住誰。不加機制。

### O-5　MINOR　design（安全：殘餘 S-h 與 STRIDE 的描述不完整）

**情境**
- §3.6、§11 都說 `collect`「只跑 checkout 與我們自己的 Python」，但它還執行 `actions/upload-artifact`，這是另一個第三方 action，而且是在拿著 token 的 job 裡執行。S-h 的「剩下的風險」只列了 checkout action 與 runner 映像，漏了它（如果用了 setup-python，也要列）。
- §11 與 L9 說「被攻破的 `scan` 只能偽造報告」。但 `scan` 手上有 `field/` 的 SBOM（O1：不公開）與漏洞清單（§11 自己列為要保密的資產），它能連網，所以也能**把這些送出去**（STRIDE 的 I）。CI 產生的 SBOM 本來就公開 5 天（擁有者已接受），但 `field/` 裡本機建置的 SBOM 不在那個範圍。
- §6f 報告那一列仍是拆分之前的寫法：I 寫「token 會被同一 runner 上的任何一步讀到」，E 寫「`contents: read`」。拆成兩個 job 之後，這兩格都不對。

**修法**
- S-h 改列 `collect` 裡所有的 action（各自釘 40 hex）；
- 補上「被攻破的 `scan` 可以送出 `field/` 的 SBOM 與漏洞清單」，交擁有者一起確認（§14-4）；
- §6f 改成兩列：`collect`（`contents: read`）與 `scan`（`{}`）；
- RS-L1 或 T-CVE7 加一項：`collect` 的每個 `uses:` 都要釘 40 hex。

### O-6　MINOR　design（基準與正文互相矛盾）：第七輪修過的句子，在兩處還是舊的

**情境**：§0 說 N-3 已經改寫（「刪多少條 canary 都抓不到」），§11 的殘餘與 §14-3 也是這樣寫。但：
- §10 L9 仍寫「惡意的資料庫：少了很多條 → canary 抓得到」；
- §11「逐一走過各 actor」仍寫「grype 或它的資料庫：少很多條 → canary 抓得到」；
- `108-ladders.mmd` 的 L8 仍寫 `record()` 是「plus one file releases/<v>/sbom.cdx.json」，沒有 attestation 檔，也沒有那個 `sha256` 鍵（M-1）。

擁有者要依這份文件確認 S-g（§14-3），同一份文件裡卻有兩種說法。

**修法**：這三處照 §11 殘餘與 M-1 的寫法改正。

### O-7　MINOR　design（契約 C11）：`go-version-m.txt` 的格式還沒定下來，T-CI2 也沒有補上缺檔的那一例

**情境**
- C11 寫「`go version -m <dir>` 的原始輸出」，但沒寫用哪一個 go。
  - 樹裡現成的做法是 staged go（`check-go-toolchain.sh:18-19`）。runner 的 apt go 版本不同，輸出格式也可能不同。
  - 也沒寫 `<dir>` 的路徑前綴怎麼去掉，行首是 witness-root 的絕對路徑。
  - 也沒寫只對 `ekh-bcm2711` 產生，還是 2710 也有。
- 第七輪 M m-2 的修法要 T-CI2 加「缺或空 → 紅；負對照：把缺檔當成空集合 → 綠」。v8 的 C11 寫了「缺少 → 紅」，但 T-CI2 那一列（§13）沒有加這個例子，所以契約的這一格沒有測試。
- （已查過，沒有問題）witness-root 是 `|| true` 拆出來的（:263）。拆得不完整時，Go 的集合會和產生器自己拆的不一樣，所以是 fail-closed。

**修法**：C11 寫明：
- 用 staged go；
- 輸出行的格式與去掉前綴的方式；
- 只限 `ekh-bcm2711`；
- 缺、空、壞時各自的結果。

T-CI2 加上缺、空兩例，附負對照。

### O-8　MINOR　design（擁有權、指令 × 欄位、功能 × 功能：缺列）

**情境**：沒有找到兩個寫入者的衝突，但下列資源與交互沒有列：
- §6 與 §6b 缺：
  - `go-version-m.txt`：寫入者是 build job，讀者是 `SBOM` job；
  - 三份紀錄裡的 `sha256["sbom.cdx.json"]` 鍵：寫入者是 `record()`，讀者是 R1、R10、`collect`；
  - `releases/<v>/attestation-sbom.cdx.json.json`；
  - `collect` 的產物：寫入者是 `collect`，讀者是 `scan`；
  - `check-firmware-ci.py` 的 rc 與訊息：寫入者是腳本，讀者是 `firmware-ci-watch.yml` → 擁有者的信箱。
- §6c 缺：
  - 「新的 `check-firmware-ci.py`（②）× 還沒有 `SBOM` job 的 run（③ 之前）」（見 O-1）；
  - 「`collect` × #405 簽章中斷後只剩 `releases/<v>/`、jsonl 沒有那一行」（T-CVE5 已經有測試，表裡沒有這一列）。

**修法**：補上這些列。每一列的寫入者都很明確，只是要寫下來。

### O-9　MINOR　implementation detail：幾個測試列與引用的測試對不上

1. §4「降版：pin 退回 ② 之前 → `SBOM` job 紅」引用 T-CI8，但 T-CI8 並不會走到這條路，它的負對照是 `actions: read`。
   - **測試**：在拋棄式分支把 pin 改到 ② 之前的 commit，跑一次，`SBOM` job 紅；
   - **負對照**：pin 在 ② 之後 → 綠。
   - 可以和 T-CI13 同一次 run。
2. T-RS0 寫「G4、G6 照新的數字」。G6 一定要改成 6（`release-sign-405.sh:122`），G4 不用改，但應該把 `sbom.cdx.json` 與 `attestation-sbom.cdx.json.json` 加進它的清單，RS-REC2 才有現成的斷言。
   - **負對照**：從 `FILES` 拿掉 SBOM → G4 紅。
3. T-CVE7：上傳產物還沒實測（⚠️）。
   - **測試**：第一次在 Batman-P 跑；
   - **負對照**：照 v8，把 `scan` 改成 `contents: read` → 讀 repo 得到 200。

---

## 2. 依信任邊界攻擊（STRIDE 逐邊界／逐流）

| 邊界／流 | S | T | R | I | D | E | 結論 |
|---|---|---|---|---|---|---|---|
| **B14 上游 F-108a**（build → `SBOM` job → attest → 擁有者） | attest 的 OIDC 身分，R2–R6 再驗一次 | 覆蓋產物 → `sums` 擋（P2、P3）；說謊的元件清單 → R-a；`go-version-m.txt` 不在 `sums` 裡，但只有 `SBOM` job 讀它，竄改它最多讓交叉檢查失效（R-a） | 證明與紀錄 | 公開 repo 的 SBOM 產物 5 天（擁有者已接受）；`go-version-m.txt` 不會進 Release（✅ `build-release.yml` 只複製 img、bin、sha256sums） | `SBOM` 紅 → gate 紅、rel 不會證明 | `contents: read`、沒有 secret（RS-L1）；`secrets: inherit` 由 RS-L1 的「沒有 `secrets.`」守住 | 成立 |
| **F-108a′**（簽章電腦只讀 JSON） | — | 嚴格 JSON、上限、bytes 只讀一次 | 拒簽訊息 | — | 16 MB、深度上限 | 不執行任何外部工具 | 成立。另記一件既有的事：R6 用 `any()`，不比對 subject 的名字（`:357-358`）；但 SBOM 是由 RS-R18 解析並綁定的，這一點不受影響 |
| **F-108b**（`record()`、`sbom-record` → Batman-P） | `field/` 標「擁有者自述」 | 惡意的 tar → 上限與串流；路徑穿越 → 白名單加 resolve | git | — | 上限 | 擁有者身分 | 成立；標籤見 O-4 |
| **F-108c**（grype 資料庫 → `scan`） | 資料庫沒有簽章（S-g） | 刪掉特定條目，canary 抓不到（S-g） | job 紀錄 | **被攻破的 `scan` 能把 `field/` 的 SBOM 與漏洞清單送出去（O-5）** | 拿不到資料庫 → 紅 | `{}`：token 403（P7b） | 殘餘照實寫之後成立 |
| **新的內部邊界：`collect`（有 token）→ `scan`（沒有權限）的產物** | 只有同一個 run 的兩個 job | `scan` 在 `collect` 之後才跑，改不了 `collect` 的輸入 | — | — | — | 第三方 action 在 `collect` 裡讀得到 token（O-5） | 要補進 §6e、§6f |
| **Batman Actions → firmware 的 API（`firmware-ci-watch`）** | 既有：`pull_request` 的 run 用的是 PR 自己的 workflow，可以造一個同名、成功的 job。完整名稱比對不會讓這件事更糟，也沒有修好它。這是偵測，不是安全閘門 | — | — | — | 誤報或漏報的語意見 O-1 | — | 不是新的問題；O-1 |
| **Actions cache**（firmware，N-4） | — | `SBOM` job 是 main 範圍內可能的寫入者 → `fast-build`（R-a） | — | — | — | Batman-P 沒有其他 workflow，`scan` 寫 cache 也沒有人讀（✅） | 照 v8 歸入 R-a |
| B8、B9、B15、B5、B6 | 不改 | | | | | | 節點的程式一行都沒改 |

---

## 3. R-n 對照（威脅模型 §9、§10）

| R-n | 本單的影響 | 判定 |
|---|---|---|
| R39（發行者與簽章者是受信任的；客戶如何驗證） | TM-R39 加「客戶可以索取 SBOM，自行比對雜湊」；SBOM 的雜湊由 RS-R18 綁定 | **保持、強化**；和 O1（不公開、可索取）一致 |
| R77、R115（F14 更新的權限） | SBOM 不進更新包，S 不變 | 保持 |
| R79（開發用的信任不能進客戶的建置） | 不碰 | 保持 |
| R80（沒有資料要顯示成「未知」，不能顯示 OK） | 報告寫「沒有記錄的版本是未知」；「沒有 SBOM」不算紅，但會列出 | 保持；O-3 的第 1、2、3 格要照這個原則補上 |
| R100（資料缺或壞時拒絕） | 節點端不適用；工具端：RS-R18、`sbom-record`、attest 都是 fail-closed | 保持 |
| R13（節點的回報只是聲稱） | 不適用 | — |
| §10-7、§10-20 R-a | 範圍擴大到 SBOM 的元件清單，以及 `SBOM` job 對 cache 的寫入（N-4） | 照實列出，交擁有者 |
| §10-20 R-e（分支保護） | 設了之後，`SBOM` 紅就會擋住合併（§6c） | 已告知擁有者 |
| 新殘餘 S-d、S-g、S-h | S-g 照實寫了；S-h 要補上 action 清單與「`scan` 能送出資料」（O-5） | O-5、O-6 修正之後交擁有者確認 |

**有沒有 R-n 被削弱，或新違反的？** 沒有。本單只新增工具端的讀者與一個報告；節點端零變更（§6d 我對照了 lifecycle v4.12 的 F1–F6、S-slot、S-ota：都不適用，擁有者看到的都不變，結論和 v8 一樣）。

---

## 4. 生命週期逐條（只列新的部分）

| 路徑 | v8 | 本輪判定 |
|---|---|---|
| 首次：`collect` 第一次跑，只有 `field/`、沒有 jsonl | 沒寫 | O-3 第 1 格 |
| 部署順序 ② → ③：watch 讀到沒有 `SBOM` job 的 run | 沒寫 | O-1 |
| 降版：舊、新版 `release_sign` 混用（R1、R10） | A15、T-RS-old、T-RS-old2 | ✅ 成立（見 §0） |
| 降版：pin 退回 ② 之前 | 擁有者已決定不允許；`SBOM` 紅 | 引用的測試不對（O-9.1） |
| 重跑：`collect` → `scan` 之間中斷 | L9 寫「next day starts fresh」 | 成立 |
| 依賴不回應：artifact 服務、資料庫 | 逾時 → 紅（T-CVE2） | 成立 |
| 平台 | 產生器只在 CI 與本機；簽章電腦只讀 JSON | 成立 |
| 長時間停留的狀態（P0：產生器壞了）的依賴者 | gate 紅；watch 印出訊息 | 依賴者要能看到，前提是 rc ≠ 0（O-1） |

## 5. Prior art 與現成平台

- §1、§1a 都在。調查中沒有遇到專利，我也沒有找到任何部分過於接近某個專利的做法。
- 「把處理不可信輸入的 job 和拿 token 的 job 分開」是 GitHub 安全強化指南的標準做法；v8 用 P7 實測支持它，沒有重造輪子。
- watch 的偵測，現成平台的做法是必要檢查（R-e）；這是擁有者的設定，不在本單。

## 6. 判定

**APPROVE-WITH-CHANGES。**

- 沒有 design BLOCKER，沒有 design MAJOR。停止規則沒有觸發（CVE 報告本輪沒有 MAJOR）。
- **design MINOR**：O-1、O-3、O-4、O-5、O-6、O-7、O-8。全部是改文字、補契約表格，不需要新機制。依 REVIEW.md「第 3 輪起，MINOR 記入登記表，不觸發整份重審」，建議凍結時一起改好，不必再開一輪審查。
  - **O-1 必須在凍結的那份文字裡寫出判定表**：它決定行為，不能留到實作再選。這一項已經是第四輪被提出。
  - O-5、O-6 會影響擁有者在 §14 確認的殘餘，也要在交擁有者確認**之前**改好。
- **implementation detail**：O-2、O-9。進實作清單，各附上面寫的測試與負對照。
