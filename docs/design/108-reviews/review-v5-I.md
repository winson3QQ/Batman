# #108 SBOM 設計 v5 — 審查員 I（第五輪）

審查對象：`C:\src\v203\Batman-108\docs\design\108-sbom-design-v5.md`（Batman 分支 `design/108-sbom`，ac9f01b），整份。
依據：brief-v5、擁有者全域規則「Design review」、`REVIEW.md`、`255-threat-model.md`。擁有者的決定（S1–S4、燒卡移到 #405）不重議。
查證來源：firmware 工作樹（分支 `test/405-release-build`，a56cf96，即 #50）；Batman `origin/test/405-release-sign`；Batman-108；CI 產物 `fw50/art`。
唯讀，沒有寫任何其他檔，沒有 ssh、容器或 git 變更。WSL `/tmp/rf108` 這次**沒有讀**（本輪重點是介面、生命週期與測試）。

**判定：APPROVE-WITH-CHANGES**：結構（S1–S4、in-toto 綁定、`sums`、R18 只讀 JSON）不必推翻。但目前還有 5 個 **design MAJOR**，全部是介面或契約層級，修法都很小。依規則，這些 MAJOR 修好、整份重審之前，**不能凍結**。

**給擁有者的停止規則提醒**：MAJOR-1、MAJOR-2、MAJOR-3 正好是 `108-stop-round3.md` 寫下的共同原因第一條：「沒有從程式碼把每一個既有的呼叫點和讀者都列出來」。不過這三條碰到的機制（CI 的 `SBOM` job、`sums`）是 v4 才新增的，所以不算同一個機制連三輪。要不要套用停止規則，由擁有者決定。

---

## 發現

### MAJOR-1 〔design：安全／權限契約〕`SBOM` job 要的權限超過所有呼叫端給的上限 → 每一個 firmware workflow 都會在啟動時失敗
- **情境**：④ 合併後，`build-firmware.yml` 的 `SBOM ekh-bcm2711` job 宣告了 `permissions: {contents: read, actions: read}`（§3.4、§11、A11、L8）。被呼叫的 workflow 只能維持或降低權限，不能提高。可是所有呼叫端的上限都只有 `contents: read`。結果：每一個呼叫它的 run（包括只跑檢查的 PR、#255 的 pin PR、`release-build`）在啟動時就失敗，不是只有板子是 `ekh-bcm2711` 的那些。
- **證據**：
  - 呼叫端的權限：
    - `release-build.yml:13-14` `permissions: contents: read`，它的 `build` job 沒有另外給權限；
    - `build-pr-bcm2711.yml:16-17` 為 `contents: read`；
    - `build-pr-bcm2710.yml`、`build-pr-halowlink2.yml`、`build-pr-hd01v2.yml`、`build-pr-venice.yml` 都是 `:3-4` `contents: read`；
    - `repro-108.yml` 沒有宣告，用 repo 的預設。
  - GitHub 文件（reuse-workflows）的原話：「permissions can only be maintained or reduced—not elevated—throughout the chain」。
  - 另外，`actions: read` 根本用不到。`download-artifact` 下載**同一個 run** 的產物時用的是 runtime token；只有跨 run 下載（要給 `github-token`）才需要 `actions: read`。
- ⚠️ 「被跳過的 job 也會讓整個 run 在啟動時失敗」這一點，是根據文件與已知的錯誤訊息（"The nested job … is requesting 'actions: read', but is only allowed 'actions: none'"）推論的，還沒實跑。
- **修法**：
  - 改成 `permissions: {contents: read}`（從公開的 Batman repo `git fetch` 不需要 token）；
  - A11 改成「不需要 `actions: read`」；
  - lint 加一條規則：被呼叫的 workflow 裡，每個 job 的權限都不能超過呼叫端；
  - 追溯表加一列：在實驗分支以 `workflow_dispatch` 跑一次 `checks_only`。**負對照**：加回 `actions: read` → 啟動失敗。

### MAJOR-2 〔design：介面〕§2a 漏了 `build-firmware.yml` 的四個呼叫端，以及一個產出更新包的 workflow
- **情境**：§2a 說呼叫端是「全部，從程式碼查」，只列了 `release-build`、`build-pr-bcm2711`、`repro-108`。實際上還有 `build-pr-bcm2710.yml`、`build-pr-halowlink2.yml`、`build-pr-hd01v2.yml`、`build-pr-venice.yml`。
  - 新 job、新的 `workflow_call.outputs`、MAJOR-1 的權限問題都會碰到這四個；
  - 這幾個 run 裡的 `SBOM` job 是被跳過的（`board != ekh-bcm2711`），它們的結果會不會受影響，設計裡沒有寫，也沒有測試。
  - `fast-build.yml` 也會產出 `ab-payload`（`:173-176`，用 curl 抓 `build-ab-payload.sh`）。它沒有 `SBOM` job，所以它產出的版本如果部署到現場，就沒有 SBOM 可以記錄。設計對這件事一字未提（S4 的涵蓋範圍）。
- **證據**：`grep -ln build-firmware.yml .github/workflows/*` 列出 7 個檔；`fast-build.yml:192-194` 上傳 `fastbuild-*`。
- **修法**：
  - §2a 補上這五列：每個呼叫端的 `SBOM` job 是跳過，結果不受影響；`fast-build` 沒有 SBOM，摘要列為「未知」，或規定現場不部署 fast-build 的版本；
  - 加一個測試：④ 的 PR 對每一個呼叫端至少解析或跑一次（`checks_only` 就夠）。
  - 這個 MAJOR 和 MAJOR-1 是同一個 PR 驗證。

### MAJOR-3 〔design：介面〕`check-firmware-ci.py` 的前綴比對：設計假設的 job 名稱是錯的，T-CI7 的負對照也分辨不出差別
- **情境**：
  - 被呼叫的 workflow 裡的 job，API 回傳的名稱是「呼叫端名稱 / 被呼叫端名稱」。所以新 job 的實際名稱是 `Build ekh-bcm2711 / SBOM ekh-bcm2711`，它**本來就**以 `BUILD_JOB = "Build ekh-bcm2711"` 開頭（`check-firmware-ci.py:31,90-92`）。
  - 因此 §2a 說「新 job 的名字用 `SBOM ekh-bcm2711`，所以前綴比對不會受影響」並不成立。
  - T-CI7 的負對照（改名為 `Build ekh-bcm2711 SBOM` → 前綴誤判）在改名前、改名後的結果都一樣，所以它分辨不出任何東西。
  - 實際的結果剛好無害：`SBOM` 成功，就表示 `build` 一定成功（`needs: build`）。可是它會遮住另一件事：被呼叫端的 build job 如果改名，`SBOM` job 還是會讓 watch 判定為已涵蓋。
- **證據**：
  - `test-firmware-ci-watch.py:46-47` 的假 `gh` 本來就用 `BUILD = "Build ekh-bcm2711 / Build ekh-bcm2711"`、`CHECKS = "Checks ekh-bcm2711 / Build ekh-bcm2711"`；
  - `build-pr-bcm2711.yml` 的呼叫端名稱是 `Build ekh-bcm2711`，被呼叫的 job 名稱是 `Build ${{ inputs.board }}`（`build-firmware.yml:52`）。
- **修法**：
  - §2a 改成寫實際的名稱，以及「無害」的理由；
  - `test-firmware-ci-watch.py` 加兩個案例：
    - 有 `Build ekh-bcm2711 / SBOM ekh-bcm2711` 且成功 → 判定已涵蓋；
    - build job 改名為 `Compile…`、`SBOM` job 仍成功 → 擁有者決定要接受還是要 FAIL；如果要 FAIL，就把比對改成完全相等 `Build ekh-bcm2711 / Build ekh-bcm2711`。
  - 負對照要寫成真的會翻轉的版本。

### MAJOR-4 〔design：介面／安全〕C4 `sums`：沒有寫「缺、空、壞」的時候怎麼辦；常見的寫法會變成 fail-open
- **情境**：
  - C4 只寫了「不符 → 不做證明」。`needs.build.outputs.sums` 可能是空的：步驟被跳過、output 沒有正確對應到 `workflow_call.outputs`、多行值的分隔符寫錯。
  - 如果比對寫成「逐行讀 sums，逐行核對」，空字串會核對零行，然後**通過**。這等於把 H-1 的修法整個繞過。
  - 另外，build 產物裡的檔名是 `ab-payload-ekh-bcm2711.tar.gz`，attest 才把它改名成 `payload.tar.gz`（`release-build.yml:52-53`）。名字怎麼對應，沒有寫。
- **證據**：`release-build.yml:49-57`；`build-firmware.yml:343-347` 的產物檔名；設計 §6a C4 的「缺、舊、壞的時候」欄位只寫了「不符」。
- **修法**：
  - 契約寫成：恰好五行，每行符合 `^[0-9a-f]{64}  (name)$`，名字集合等於那五個檔（寫明改名的對應），否則停下；
  - T-CI5 加一個案例：`sums` 是空的 → 不做證明。**負對照**：改成逐行迴圈的版本 → 被證明。

### MAJOR-5 〔design：安全，STRIDE S〕`sbom-record --ci-run` 的出處沒有綁定到 SBOM 的內容
- **情境**：
  - `--ci-run <id>` 只用 `gh api` 讀回那個 run 的 `repository`、`head_branch`、`event`、`head_repository`（§3.6），卻**沒有確認** `--sbom` 那個檔就是那個 run 產出的。
  - 擁有者打錯 run id，或是檔案被換掉（「我們自己的錯」這個 actor，或擁有者電腦上的本機程序），一份 fork PR 或本機的 SBOM 就會被標成「main 的 run」。
  - §6f 的 S 欄寫「冒充出處：用 `gh api` 讀回，並在報告標示」，但這一道其實沒有效果。
- **修法**：
  - 有 `--ci-run` 時，由 `sbom-record` 自己下載那個 run 的 `sbom-ekh-bcm2711`（`gh run download <id> -n sbom-ekh-bcm2711`，或比對 artifacts API 的 `digest`），和 `--sbom` 逐位元組比對，不符就拒絕；
  - 不能下載（超過 5 天）→ 標為「擁有者自述」，不標「main 的 run」；
  - gh 的呼叫要設逾時；
  - 另外建議：**直接拒絕**來自 fork 的 run，不只是標示。現場沒有部署 fork 建置的情境，而 Batman-P 的 grype workflow 就不必解析外部撰寫的 JSON。
  - 新增 T-REC8：用假的 `gh` 回傳另一份 SBOM → 拒絕。**負對照**：拿掉比對 → 標成 main。

### MAJOR-6 〔implementation detail：追溯表〕§0 說「負對照寫『—』」已經修好，實際上還有 9 列是「—」
- **列**：T-CI6、T-RS0、RS-R18-ok、RS-R18-missing、T-RS-old、T-REC2、T-REC6、T-CVE1、T-CVE5。
  - RS-R18-ok、T-CVE1、T-CVE5 是正對照或量測，可以註明「正對照，負對照見某列」。
  - 其他幾列要補：
    - RS-R18-missing：把 `sbom.cdx.json` 從 `FILES` 拿掉 → 五個檔就簽了；
    - T-REC2：拿掉舊格式的判斷 → rc ≠ 2，或寫進 `field/`；
    - T-REC6：拿掉 fork 的判斷 → 標成 main；
    - T-RS0：rs_fixture 維持五個檔 → G6 期望 6 次但實際 5 次，紅；
    - T-CI6：`repro-108` 的呼叫拿掉 `ekh-bcm2711` 的條件，或者 `SBOM` job 的 `if` 誤用 `inputs.release` → `repro-108` 沒有 `SBOM` job，要變紅；
    - T-RS-old：本身是降版的觀察，可以註明「不適用，因為是舊版的程式」。
- **另外缺的列**：MAJOR-1、MAJOR-4、MAJOR-5 的測試，以及 MINOR-11。

### MINOR-7 〔design：生命週期〕把 Batman pin 降到沒有產生器的 commit；`SBOM` job 和 #255 的 pin PR 之間的交互
- ④ 之後，任何 firmware 建置，或本機 `build-board.sh`，只要 pin 到一個不含 `scripts/lib/image_sbom.py` 的 Batman commit（退回 pin、bisect、舊線的 hotfix），都會紅，而且只能改 pin 才能解。§4「降版」那幾列只寫了 `release-sign`。
- §6c 也沒有「`SBOM` job × #255 的 pin PR」這一列：#255 改了 rootfs 的內容（新的套件型態、連結、Go 程式），就可能觸發 §3.3 的 rc 1，而修法在本軌（Batman）。
- **修法**：§4 加一列，寫明「④ 之後的 pin 必須 ≥ ②」；§6c 加一列，並在 ④ 合併時通知 #255 session（雙軌的約定）。

### MINOR-8 〔design〕「`SBOM` 失敗會擋 PR」是過度宣稱
- firmware main 沒有分支保護、也沒有必要的檢查。這是擁有者 2026-12-14 唯讀調查的結論，記在專案記憶。這是線索，我沒有重新查；可以用唯讀的 `gh api repos/winson3QQ/firmware/branches/main/protection` 確認。
- 所以 PR gate 變紅只是提醒，真正的後盾是 `firmware-ci-watch`：pin 的完整建置因為 `SBOM` 而失敗時，run 的結論是 failure，被 `status=success` 濾掉 → 每天紅。
- **修法**：§6c、§8 改成照實寫；T-CI7 加上 watch 那一側的案例。

### MINOR-9 〔implementation detail〕`record()` 的中斷表少一列；L8 的順序和 §3.5 不一致
- 中斷落在 `sign()` 之後、`rd.mkdir` 之前（`out/manifest.cbor` 已經寫了，`release_sign.py:727-729`）：重跑時 R1、R10 和新的檢查都會通過，於是**同一個版本會簽出第二份 S**。S 的欄位是決定性的（`sign()` 的 `fields`），所以內容相同，無害；但 §9 要照實列出這一列。
- L8 把「`releases/<v>` 已存在」的檢查畫在 R2–R6 之前；可是版本要到 R9 才知道（`release_sign.py:452-462`），而 §3.5 說放在 R10 旁邊。以 §3.5 為準，L8 跟著改。
- 這道檢查拒絕時用哪一個 row 名稱（例如 `R10`）也要寫明，RS 的負對照框架要靠它。

### MINOR-10 〔design：安全〕`record()` 寫入的 SBOM 必須就是 R18 讀過、檢查過的那份 bytes
- R18「只讀一次」。如果 `record()` 重新從 `--artifacts` 讀檔，同一台電腦上的本機程序可以在 R18 與 `record()` 之間把檔換掉，Batman-P 就會存到一份沒有被檢查過的 SBOM。
- **修法**：寫明「`record()` 寫的是 R18 保存在 `c` 裡的 bytes」，並在 RS 加一個斷言（`rd` 裡的檔，雜湊等於 R18 讀到的）。
- `c.sha` 和證明之間的 TOCTOU 是 #405 既有的問題（S-b），不在本單。

### MINOR-11 〔design：測試〕attest 的「`sbom/` 只能有一個一般檔」沒有行為測試；T-CI5 只是一次性的實驗
- RS-L1 只是 lint 在找文字，這是存在性檢查，不是測試。
- **修法**：T-CI5 的實驗 run 加兩個案例：`sbom` 產物多一個檔、或是一個連結 → 停下。
- 寫明 T-CI5 不進一般驗證套件的理由（需要一個惡意的 job），並說明回歸由 lint 守。

### MINOR-12 〔design〕S4 對**今天現場**的舊格式版本選了哪一條路，沒有寫
- `108-stop-round3.md` 的選項四列了兩條路：用同一個 commit 重建、標「近似」，或者等下一版。
- v5 對舊格式一律 rc 2（§3.6），等於現有的機隊都記不進去。這要寫明是哪一條路，並寫進報告的「未知」清單。

### MINOR-13 〔design：介面〕`profile.yaml` 有幾個間接讀者沒有列
- `scripts/check-hardening-env.sh:10-19`（它呼叫 `profile-to-flags.py`）、`hardening-env-sync.yml:19-20`（`yaml.safe_load` 解析每一份 profile）、`payload-manifest-sync.yml`。
- T-OTS4 只要也跑這幾個就夠了。在 §2a 列出來。

### MINOR-14 〔design〕③ `cve-report` 在第一份 SBOM 出現之前就上線
- 依 T-CVE4，沒有任何 SBOM 時報告是紅的。所以從 ③ 到第一份紀錄（第一次 `rel`，或第一次 `field` 紀錄）之間，可能好幾週天天紅、天天寄信，造成警報疲勞。
- **修法**：③ 的排程等第一份紀錄存入之後才開；或者 ③ 合併時就一起放進第一份 `field` 紀錄。

### MINOR-15 〔implementation detail〕證據與上限
- §10a 寫 firmware#50 的更新包是 127,494,257 bytes；`fw50/art/ab-payload-ekh-bcm2711.tar.gz` 實際是 **127,494,722** bytes。
- `sbom-record` 讀 gzip tar 時，沒有寫解壓縮後的總量上限與逾時。gzip bomb 只會讓它跑很久，而且只有擁有者會執行，所以影響低。

---

## 我查證過的（✅）與沒有查的
- ✅ `build-firmware.yml` 的呼叫端有 7 個，各自的 `permissions` 如上（grep 的輸出）。
- ✅ check 名稱的格式是 `呼叫端 / 被呼叫端`（`test-firmware-ci-watch.py:46-47`）；`check-firmware-ci.py:31,86-92` 用 `startswith`。
- ✅ `release-lint` 執行的是 pin 住的 feed 裡的版本（`build-firmware.yml:169-171`）。`FETCH` 只抓 curl、wget（`release_sign.py:582`），所以 `SBOM` job 的 `git fetch` 不會觸發它。§4 讓 lint 最後合併，對 PR（PR 跑的是和 main 的合併結果）有效。
- ✅ `record()` 的順序：`out` → `mkdir(exist_ok=False)` → `rd` 裡的檔 → jsonl → log（`release_sign.py:725-750`），和 §2 一致。RS 的 G4、G6、G7（`release-sign-405.sh:117-123`）會受到第六個檔影響，§13 有列。
- ✅ 更新包的成員順序是 `SHA256SUMS, metadata, boot.img, boot.sig, root.squashfs`（`tar tzvf` 的輸出），符合 §3.6「第一個成員是 `SHA256SUMS`」。
- ⚠️ MAJOR-1「啟動時失敗」：文件加上推論，要實跑一次。
- ❌ 沒有讀 `/tmp/rf108`；沒有驗 §3.3 的八條完整性規則；沒有驗 grype 的比對（A12）。

## STRIDE（逐邊界／逐流）

| 邊界／流 | S | T | R | I | D | E | 本審查新增 |
|---|---|---|---|---|---|---|---|
| B14 上游：F-108a（build → `SBOM` job → attest） | OK（R2–R6） | 覆蓋 → `sums`；**`sums` 空時 fail-open（M-4）** | OK | O1，5 天 | **權限錯 → 所有 run 起不來（M-1）**；產生器壞 → watch 紅（m-8） | **要的權限超過呼叫端（M-1）** | M-1、M-4 |
| F-108a′（簽章電腦 R18） | — | 有上限 OK；**寫入的 bytes 要和讀到的一致（m-10）** | 拒簽訊息 | — | — | 只解析 JSON | m-9、m-10 |
| F-108b（`sbom-record` → Batman-P） | **出處沒有綁定（M-5）** | 串流、白名單、resolve OK | git | — | gzip 沒有上限（m-15） | 擁有者身分 | M-5 |
| F-108c（Batman-P 報告 ← grype DB） | 只讀自己的 repo | canary | 紀錄 | 私有；**fork 來源的 JSON 進到私有 workflow（M-5 的建議）** | 沒有 SBOM → 天天紅（m-14） | `contents: read` | m-14 |
| F-108d（上游 → `ots-images`） | digest 釘住 | S-e | 證明 | — | 上游 → 紅 | 不給 `id-token` | 讀者 m-13 |
| CI 內 job 之間（設計說不算邊界） | — | H-1 已由 `sums` 處理 | — | — | 跳過的 job 與 MAJOR-1 | 同上 | M-1、M-2 |
| B8、B9、B15 | 本單不改（燒卡在 #405） | — | — | — | — | — | — |

## R-n 對照

| R-n | 本單的影響 | 審查判斷 |
|---|---|---|
| R39（客戶驗證自己跑的是什麼） | 加強：SBOM 記的雜湊可以和 `SHA256SUMS` 比對；原始碼的 SBOM 與映像的 SBOM 分開說明 | 維持；M-5 修好之前，「main 的 run」這個標示不可信 |
| R13（節點的回報當成可能惡意的宣稱） | 類比：CI 的 SBOM 被當成資料，而不是可信的描述 | 維持 |
| R79（開發用的信任不進客戶建置） | 不改；SBOM 可以列出 dev 金鑰檔，便於稽核 | 維持；T-S1 |
| R121（紀錄不含秘密） | 類比：T-S1 | 維持 |
| R77、R115、R82（F14 更新） | 節點側不改 | 維持 |
| R24（憑證用途分離） | 沒有新的憑證 | 維持 |
| §10 第 20 條（R-a 等殘餘） | R-a 的範圍加上 SBOM；S-d、S-e | 照實寫了，沒有變差 |

## 節點狀態圖
§6d 說本單不改節點，查證後同意：SBOM 不進更新包，`build-ab-payload` 的成員不變（`MEMBERS` 在 `release_sign.py:61`）。F1–F6、S-slot、S-p6 各狀態下擁有者看到的都不變。

## 判定
**APPROVE-WITH-CHANGES**。MAJOR-1 到 MAJOR-5 都是 design，修法是改契約或改設定，不改結構；修好之後整份重審一次就可以凍結。MAJOR-6 和所有 MINOR 都可以進實作 PR 的檢查清單，每一條都附上會抓到它的測試。
