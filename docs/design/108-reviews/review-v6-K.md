# #108 SBOM 設計 v6 — 審查 K（獨立、對抗式；第六輪）

審查對象：`docs/design/108-sbom-design-v6.md`（連同它引用的 `108-sbom-design-v5-history.md` 各節）、`108-readers.txt`、`tests/108/readers.sh`、`108-ci-probe.md`、`108-ladders.mmd`、`108-sbom-states.svg`。
對照：firmware `origin/main`（30c5aec）與 `origin/test/405-release-build`（a56cf96）；Batman `origin/main` 與 `origin/test/405-release-sign`；Batman-P HEAD 7798c1e；GitHub API（唯讀）。
規則：擁有者全域 CLAUDE.md「Design review」、`Batman-app/docs/design/REVIEW.md`。擁有者決定（D1–D5、O1–O7、S1–S4、燒卡搬 #405）不重議，只在不安全時指出。

全程唯讀：只跑了 `git show / git grep`、`readers.sh`（本身只有 git grep）、`gh run view`、`gh api` 的 GET。除本檔之外沒有寫任何東西。

---

## 0. 我實際查證了什麼（證據）

| 項目 | 結果 | 證據 |
|---|---|---|
| readers.txt 是否等於 readers.sh 的輸出 | ✅ 逐位元組相同 | `bash tests/108/readers.sh … \| diff - docs/design/108-readers.txt` → 空輸出、rc=0 |
| P1 job output 經 `workflow_call.outputs` 傳到呼叫端 | ✅ | run 49241049967 `check` 步驟 env：`SUMS: aa69d59a…76897  a.bin`；log `sums output from build job: [aa69d59a…  a.bin]` |
| P2 同一 run 的後續 job（只有 contents: read）能覆蓋產物 | ✅ | `Build probe / SBOM probe` log：`Artifact 'fw' (ID: 16728927459) deleted` → 重新上傳；`check`：`downloaded out/a.bin: tampered by the sbom job` |
| P3 比對 `sums` 能抓到 | ✅ | `PROBE: sums MISMATCH -> overwrite happened and the check caught it` |
| P4 job 名稱格式 | ✅ | `gh run view`：`Build probe / Build probe`、`Build probe / SBOM probe` |
| P5 巢狀 job 要 `actions: read` → run 起不來 | ✅ 結論；⚠️ 引用的錯誤訊息 | `gh api …/runs/49241174338` → `"conclusion":"startup_failure"`，jobs 清單為空；`gh run view --log` → `log not found`，設計引用的那句訊息我用 CLI 取不到（只能在網頁看）。探測檔 7053217:`probe-108-perm-called.yml` 確認設定：呼叫端 `contents: read`、被呼叫 job 要 `actions: read` |
| P6 只有 contents: read 也能下載同 run 產物 | ✅，但⚠️範圍 | 下載的是**呼叫端層級**的 `check` job（`GITHUB_TOKEN Permissions: Contents: read, Metadata: read`，兩個 download 都成功）。**巢狀 job 下載**沒有探測（真正的 `SBOM` job 是巢狀 job） |
| 探測的事件 | ⚠️ | 兩個 run 都是 `event: push`；真正的路徑是 `pull_request`、`workflow_dispatch` |
| firmware main 沒有必要檢查 | ✅ | `gh api repos/winson3QQ/firmware/branches/main` → `"protected":false … "contexts":[]`；rulesets `[]` |
| repo 預設 token 權限唯讀（`repro-108.yml` 沒寫 permissions） | ✅ | `actions/permissions/workflow` → `"default_workflow_permissions":"read"` |
| Batman 是公開 repo（`SBOM` job 用 `git fetch` 取產生器不需要 token） | ✅ | `gh api repos/winson3QQ/Batman` → `"private":false` |
| Batman-P 目前沒有任何 workflow、沒有 `releases/` | ✅ | `git ls-files` 無 `.github/`；`git grep releases/` 只有無關連結 |
| `record()` 現況 | ✅ | `release_sign.py`（#405 分支）:725-750：先 `out/manifest.cbor`，`rd.mkdir(parents=True, exist_ok=False)` 在 :735 |
| `sign()` 在 YubiKey 之前還會拒簽 | ✅ | :693-711：R16（E 驗不過、serial 低於下限）、R12（test root、K 不符）；`PivSigner.sign` rc≠0 → `Refuse("R12…")`（:204-211） |
| 既有的 workflow lint 讀 `build-firmware.yml` | ✅ | `release_sign.py`:609-650 `lint_workflows` 從 `release-build.yml` 沿 `uses: ./` 走到每個被呼叫的 workflow；:581-583 規則（40 hex、不得 curl/wget、不得 continue-on-error、cache 要守衛）；firmware 405 分支 `build-firmware.yml`:171 每個 `ekh-bcm2711` 建置都跑 `release_sign.py --lint-workflows .`（pin 住的 feed 版本） |

---

## 1. 發現

### K-1　MAJOR　design（介面）— `readers.sh` 漏掉整類讀者：讀 workflow **文字**的 lint，以及「整體結論」「隱含 needs」「萬用字元下載」三類讀者

**情境**：v6 把 §2a 的完整性建立在 `readers.sh` 的機器列舉上，但腳本只用「名字」去搜（`uses: …build-firmware.yml`、`needs.X.result`、`firmware-${{`、`kernel.config`…）。以下讀者會讀到 v6 改的東西，卻沒有任何一節搜得到：

1. **`lint_workflows`（RS 第 11 列）與 firmware 的 `release-lint`**。它從 `release-build.yml` 沿 `uses: ./` 讀進 `build-firmware.yml` 的全文（`release_sign.py`:609-650），在簽章時（R11，:652-658）和**每一個 `ekh-bcm2711` 建置**（`build-firmware.yml`:171，含 checks_only 的 PR）各跑一次。新的 `SBOM` job 從 ③ 合併那天起就受它約束：每個 `uses:` 必須釘 40 hex、不得出現 `curl`/`wget`（`FETCH`，:582）、不得 `continue-on-error`、cache 必須守衛。§2a 第 1 列沒有這個讀者，§13 沒有任何測試用「含 `SBOM` job 的 `build-firmware.yml`」去驅動它（`rs_fixture.workflows()` 產生的 workflow 文字也沒有寫要加 `SBOM` job）。反過來，§3.5 第 5 點與 §4 ⑥ 把 RS-L1 當成「新的 lint」處理，沒有寫出既有的 lint 已經在讀同一份檔。
2. **讀整體結論的讀者**：`check-firmware-ci.py`:98 `runs?status=success` 只列出整體成功的 run。`SBOM` 失敗 → 整個 run 不成功 → watch 紅。§2a 第 2 列只列了 `build-pr-bcm2711.yml:88-91`。
3. **隱含的 `needs:` 閘門**：`build-release.yml`（main）:80、:150 的 `publish-packages` 與發版 job `needs` 五個 build；`release-build.yml`（#405）:38 的 attest `needs: build`。`SBOM` 失敗會讓呼叫端 job 失敗、下游全部跳過。§2a 沒有列。（在 ① 先合併的前提下，`build-release.yml` 已被拿掉，所以今天無害；但列舉工具找不到這一類。）
4. **萬用字元下載**：`build-release.yml`:86、:93、:196 用 `pattern: packages-*`、`pattern: firmware-*`。新產物名 `sbom-ekh-bcm2711` 不會撞上，但 readers.txt §3 沒有列出這些讀者，所以「產物名稱的讀者全部在此」並不成立。

**證據**：見 §0 表；readers.sh 第 36-42 行的 pattern；readers.txt 第 82-149 行沒有上述任何一處。

**為什麼是 MAJOR**：這是第四、五、六輪連續出現的同一類發現（讀者漏列）。v6 的回應是「改用機器列舉」，但列舉的搜尋式本身仍是照「名字」想出來的，同類讀者（讀全文的 lint、讀結論的監看、讀萬用字元的下載）結構性地看不見。依規則：介面的讀者沒有測試、也沒有「missing」列 → MAJOR。

**修法**（不加新機制）：
- readers.sh 加四節：(i) `lint_workflows|--lint-workflows|release-lint`（兩個 repo、兩個分支）；(ii) 任何 `needs:` 清單中含呼叫 build-firmware 的 job；(iii) Batman 中 `status=success|conclusion` 的讀法；(iv) `pattern:`、沒有 `name:` 的 `download-artifact`、沒有 `-n` 的 `gh run download`。
- §2a 加列：`lint_workflows`／`release-lint` 讀 `build-firmware.yml`；`check-firmware-ci.py`:98 讀整體結論。
- 測試：RS 加一列「`rs_fixture.workflows()` 的 `build-firmware.yml` 含 `SBOM` job → R11 通過」，負對照：`SBOM` job 用 `actions/download-artifact@v8`（tag 不是 40 hex）→ R11 拒、firmware `release-lint` 紅。

### K-2　MAJOR　design（生命週期／中斷表；安全：#405 的「同一版本只簽一次」）— 保留位置的人工處理步驟會讓人簽出第二份 S

**情境**：v6 的寫入順序是「保留 → YubiKey → `rd` 的檔（`manifest.cbor`、`record.json`…）→ `out/` → jsonl → log」。在「`rd/manifest.cbor` 已寫入、jsonl 還沒寫」時斷電或收到 TERM。下一次執行被保留位置擋下，印出的步驟是：
1. 對照 `sign-records.jsonl` 與本機 log；
2. 兩邊都沒有這個版本 → **刪掉這個資料夾再簽**。

這正是「兩邊都沒有」的情況，所以擁有者照步驟刪掉資料夾、重簽，產生第二份有效的 S。若重簽用的是另一個 run 的產物（同一個版本號、重建後位元組不同），就有兩份不同內容、同版本號、都有效的簽章；R10 只讀本機 log（`release_sign.py`:484-487），擋不住。

**證據**：v6 §3.5 第 3 點的步驟；§9 中斷表只有兩列（「保留位置建好之後」與「jsonl 寫完、log 還沒寫」），沒有「`rd` 已有 `manifest.cbor`、jsonl 沒有」這一列；`108-ladders.mmd` L8 寫「never a second S」，這是過度宣稱。

**修法**：拒簽訊息與步驟依 `rd` 的**內容**判斷，而不是只看 jsonl 與 log：
- `rd/manifest.cbor` 存在 → 「已有一份簽好的 S：**不要重簽**；照 `rd/record.json` 補寫 jsonl 與 log」（R1 對 4–5 之間的中斷本來就要求人工補齊，同一種處理）；
- 只有空的資料夾，或沒有 `manifest.cbor` → 才可以刪。

中斷表補上這一列。測試 RS-REC4：在寫完 `rd/manifest.cbor` 之後注入例外，再跑一次 → 訊息是「已有 S，不要重簽」，rc 1，簽章器呼叫次數 0；負對照：步驟只看 jsonl/log → 訊息叫人刪資料夾。

### K-3　MAJOR　design（狀態模型）— 一般的拒簽也會留下保留位置，狀態圖與中斷表都沒有這條路

**情境**：保留位置建在 `r1_confirm` 之後、YubiKey 之前，但 `sign()` 在這段還會拒簽：R16（E 驗不過、serial 低於 `release-min-serial`）、R12（test root 不符、K 不符），以及 YubiKey 本身失敗（PIN 打錯、沒按、拔掉 → `PivSigner.sign` rc≠0 → `Refuse("R12")`，`release_sign.py`:204-211、:693-711）。每一次都留下空的 `releases/<v>/`，下一次被擋，訊息是「上一次簽章中途中斷，或這個版本已經簽過」——兩個都不是真的原因。

**為什麼要緊**：PIN 打錯、沒按到是發版時最常見的現場事件。每次都要人去檔案系統刪資料夾，擁有者很快會習慣「看到這個訊息就刪」，K-2 的洞就更容易被踩到。§7 的轉換表與 `108-sbom-states.svg` 只有「[R1–R18 都過…mkdir 成功] / 簽章、寫紀錄 → P3」，沒有「已保留、沒簽成」這個狀態。

另外兩條相關的路徑也沒有列：
- **降版**：新工具留下保留位置後，改用 #405 版本的舊工具簽同一版本 → 舊 `record()` 在 YubiKey **之後**才 `mkdir(exist_ok=False)`（:735）而丟例外，就是 H-5 原本的錯。
- 空資料夾不進 git，所以保留只存在於這一份本機 clone；換一台電腦就沒有保留（R10 讀本機 log，本來就是單機假設，寫明即可）。

**修法**：簽章器還沒回傳簽章之前發生的 `Refuse`，在 `finally` 裡把保留位置 `rmdir`（只在資料夾是空的時候），並印出「已收回保留」；只有可能含有簽章的保留才留下來（與 K-2 合起來，就是「有 `manifest.cbor` 才是真的中斷」）。§7、§9、狀態圖加上這條轉換。`record()` 原本的 `rd.mkdir(exist_ok=False)` 要改成接受保留位置（實作細節；RS-REC1 的正向測試會抓到）。
測試 RS-REC5：假簽章器回 rc≠0 → rc 1，`releases/<v>` 不存在；負對照：拿掉清理 → 資料夾還在、下一次被擋。

### K-4　MAJOR　design（安全）— `cve-report.yml` 的機密性主張不成立：sparse checkout 與 `persist-credentials: false` 擋不住讀整個 Batman-P

**情境**：`cve-report.yml` 是 Batman-P 的第一個 workflow，每天在 GitHub 代管的 runner 上，跑一個外部二進位檔（grype）去解析每天從網路下載的不受信任資料（漏洞資料庫）。代管 runner 上任何 step 都有免密碼 sudo，可以讀 `Runner.Worker` 的記憶體取出 job 的 `GITHUB_TOKEN`。2025 年 tj-actions/changed-files 事件（CVE-2025-30066）用的就是這一招。這個 token 有 `contents: read`，範圍是**整個** Batman-P，也就是 `ops/golden-image.md`（含 bootstrap 存取）、`ops/flashing-and-recovery.md` 等營運手冊，而不只是 sparse checkout 拉下來的那幾個資料夾。v6 §6f「I：私有；sparse checkout」與 §3.6 把 sparse checkout 寫成機密性的防線，這是錯的；對應的殘餘風險也沒有列在 §11 或 §14。

**誰能觸發**：供應鏈（grype release，有釘 SHA-256，所以要我們自己釘到壞版本，屬於 S-e 這一類），或是能讓 grype 在解析資料庫時出錯被利用的上游資料庫（可能性低，但每天都會發生一次解析）。

**修法**（不重議 O4「報告在 Batman-P」）：
- 改寫 §6f 的 I 欄：sparse checkout 只減少落地的檔，不限制 token 的範圍；
- 新增殘餘 S-h「報告 job 被攻破時可讀整個 Batman-P」，放進 §14 請擁有者確認；
- 擁有者若不接受，現成的做法是把 SBOM 紀錄放在另一個只有 SBOM 的私有 repo（token 的範圍就是 repo），不需要新機制。

### K-5　MAJOR　design（契約 C6／測試替身）— `sbom-record --ci-run` 只有假 `gh` 的測試，真實 GitHub 的限制沒有對應的實測

**情境**：T-REC6、T-REC7 用假的 `gh`。真的 GitHub 會讓結果不同的地方，假的都沒做：
- 產物過期（5 天；現場最常見）時 `gh run download` 的失敗樣子；
- 沒登入或被限流；
- fork 被刪掉時 `head_repository` 是 `null`；
- `compare` 的各種 status；
- **run 的 `path`（哪一個 workflow）沒有檢查**：main 上任何一個手動觸發、而且上傳了名為 `sbom-ekh-bcm2711` 產物的 workflow，都會被標成「main 的 run」。今天只有 `build-pr-bcm2711`、`release-build`、`repro-108` 會產生這個產物，但這個條件沒有寫進契約。
- 另外，`sbom-record` 呼叫 `gh` 時沒有寫逾時（`check-firmware-ci.py` 用 120 秒），「依賴活著但不回應」這一列不完整。

依 REVIEW.md：測試替身少做的限制沒有真機測試 → MAJOR。

**修法**：
- 契約加上：`path` 必須屬於 `{build-pr-bcm2711.yml, release-build.yml, repro-108.yml}`；`head_repository` 是 null → 拒絕；每個 `gh` 呼叫都有逾時。
- 加兩個真機測試：
  (a) 對一個活著的 bcm2711 PR run 跑一次，預期標成「PR 的 run」；
  (b) 對已過期的產物跑一次：probe run 49241049967 的產物 `retention-days: 1`，現在已經是現成的過期案例（產物名不同，正好也是「產物名不對」的負例），預期拒絕。

### K-6　MINOR　design（文件矛盾，涉及權限）
- §11「特權」仍寫 `SBOM` job 是「`contents: read`、`actions: read`」（v6 第 412 行），和 §3.4、P5 矛盾。照 §11 實作，每個呼叫端都會 `startup_failure`。
- §6c「`SBOM` job × PR gate：失敗會擋 PR（刻意的）」和 §2a、C9「擋不住合併」矛盾。

修法：改文字；RS-L1 已經會檢查權限，T-CI8 的負對照就是這個情況。

### K-7　MINOR　implementation detail — T-CI7 的負對照是走不到的輸入；真正的讀者效果沒有寫

「build 失敗、`SBOM` 成功」不會發生：`SBOM` 有 `needs: build`，而 `check-firmware-ci.py`:98 只列出整體成功的 run。所以前綴比對不會誤判，改成完整名稱只是整理。真正會發生的是：`SBOM` 一紅，watch 就印出「GitHub may have stopped the fork's Actions」（:118），把擁有者引去錯的方向。

修法：照實寫「改名比對是整理，不是修正」；FAIL 的訊息補一句「或這個 run 的 `SBOM` job 失敗」；T-CI7 改成「build 成功、`SBOM` 失敗的 run → 不在成功清單 → FAIL，訊息提到 SBOM」，負對照是舊訊息。

### K-8　MINOR　design（依賴元件在每個狀態做什麼）
- **保留位置／寫了一半的 `rd`** 對 `cve-report` 的影響：如果擁有者 push 了寫了一半的 `rd`（例如只有 `record.json`、沒有 `sbom.cdx.json`），報告的「涵蓋版本」會怎麼算，沒有寫。契約要寫明：只算有 `sbom.cdx.json`、而且 jsonl 裡有這一列的版本；其他的列為「不完整的紀錄」。
- **產生器壞掉**對 #255 軌 pin PR 的影響（gate 紅、但沒有必要檢查，還是能合併）：§8 只有「gate 紅」。要寫明擁有者看到的是什麼、誰決定能不能合併（記憶：成果三雙軌分工）。

### K-9　MINOR　implementation detail — T-CI8「7 個呼叫端都綠」中，有一個在 PR 上跑不了
- `release-build.yml` 的 ref-check 拒絕 main 以外的 ref；`build-release.yml` 在 ① 之後已經不存在。
- 建議：在 ③ 的分支上手動觸發 `release-build.yml`，預期結果是「ref-check 失敗，而不是 `startup_failure`」（權限在 job 開始前就檢查，P5）；再加上第一次 `rel`。
- ③ 會改 `feeds.conf.default`，每個板子的 PR workflow 的 `paths` 都包含它，所以五個 PR 呼叫端會自動跑完整建置，不需要另外再觸發。
- 巢狀 job 的產物下載（P6 沒有涵蓋到）就由這一次實跑來證實。

### K-10　MINOR　implementation detail ⚠️ — 生命週期少了「Re-run failed jobs」（第 N 次 attempt）

`SBOM` job 多了一個會偶發失敗的點（apt、`git fetch`），擁有者最自然的反應是按「重跑失敗的 job」，會產生 attempt 2：
- build job 的 outputs 與產物沿用 attempt 1；
- 再上傳同名的產物，可能會撞名；
- RS 的 R5 會綁 `runInvocationURI` 的 attempt。

這一列 GitHub 的行為我沒有實測。建議在實驗分支上：讓 `SBOM` job 失敗一次 → 重跑失敗的 job → 確認 attest 的 `sums` 比對過關，`release-sign --attempt 2` 的 R5 也過；寫進 §4。

### K-11　MINOR　design（過度宣稱）
- §0 J-10 說「§13 每一列都補上負對照」，但 RS-REC3、T-CVE1 仍是「—」。
- readers.sh 檔頭寫「every caller and reader」（見 K-1）。

修法：改成照實寫。RS-REC3 的負對照可以是「拒絕訊息只寫『已存在』」→ 測試紅。

---

## 2. 生命週期逐條（規則第 3 項）

| 路徑 | v6 有沒有 | 我的判斷 |
|---|---|---|
| 首次（rel、本機建置、報告） | 有 | OK |
| 啟動（每個呼叫端） | 有（T-CI8） | K-9：release-build 的作法要寫明 |
| clean stop | 不適用（有理由） | OK |
| 重跑 | 「每次 run 各自成立」 | K-10：同一個 run 的第 N 次 attempt 沒寫 |
| 升級／退回 pin | 有 | OK |
| 降版（舊工具收 6 檔、新工具收 5 檔） | 有 | K-3：舊工具遇到新工具留下的保留位置，沒寫 |
| 當機 | 有 | OK |
| 斷電／TERM，在簽章中途 | 有兩列 | **K-2**：「`rd` 有 S、jsonl 沒有」這一列漏了，步驟會簽出第二份 S |
| 一般的拒簽（R12/R16/PIN） | 無 | **K-3** |
| 依賴不回應 | 有（CI） | K-5：`sbom-record` 的 `gh` 沒有逾時 |
| 依賴活著但很久不服務（fork 的 Actions 被停） | 既有 watch | OK（既有機制） |
| 平台 | 有 | OK |

## 3. STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B14 上游 F-108a：build → `SBOM` job → attest → 擁有者 | 擋住：R2–R6 綁定 run、commit、workflow | 擋住：覆蓋產物 → `sums`（P2、P3 ✅）；SBOM 描述另一份檔 → RS-R18。殘餘：整個 run 說謊 → R-a | run 的紀錄、attestation | rootfs 本來就公開，SBOM 沒有多洩漏什麼 | `SBOM` 失敗 → 出不了版、gate 紅（K-7 訊息誤導） | 擋住：`contents: read`、沒有 `id-token`；既有 lint 要涵蓋（K-1） |
| F-108a′：簽章電腦讀 JSON | — | 擋住：嚴格 JSON、bytes 只讀一次（RS-R18-bytes） | 拒簽訊息 | — | 保留位置卡住（**K-3**） | 只有 Python JSON |
| 簽章紀錄（`releases/<v>`、jsonl、log） | — | **弱化**：按步驟操作會簽出第二份 S（**K-2**） | **弱化**：同一版本兩份 S，`rd` 與 log 不一致 | — | 每次 PIN 打錯都要人處理（K-3） | — |
| F-108b：不受信任的更新包、GitHub API → `sbom-record` | 部分擋住：自己下載並逐位元組比對；fork 拒收；**沒檢查 `path`**（K-5） | 擋住：tar 上限、只串流、成員檢查、resolve | git | — | **缺逾時**（K-5） | 以擁有者身分執行 |
| F-108c：漏洞資料庫 → Batman-P 的 runner | 擋住：canary、資料庫年齡（殘餘 S-g） | 同左 | workflow 紀錄 | **不成立：token 能讀整個 Batman-P（K-4）** | 拿不到資料庫 → 紅 | sudo 加 `Runner.Worker` 記憶體 → token（K-4） |
| F-108d：上游 → `ots-images` | 擋住：digest、雜湊、`@SHA` 等於上游 tag（⚠️ T-OTS7 沒有實測） | 殘餘 S-e | 來源證明 | — | 上游拒絕 → 紅 | build job 沒有 `id-token` |
| F14、B8、B9、B15（節點那一側） | 不改 | 不改 | 不改 | 不改 | 不改 | 不改 |

## 4. R-n 對照（威脅模型 §9、§10）

| 編號 | 效果 | 說明 |
|---|---|---|
| TM-R39（客戶怎麼驗證） | 維持並加強 | 加上 SBOM 的說明；和 `release-scan` 分開寫 |
| TM-R24（每種憑證只有一個用途） | 維持 | `SBOM` job 沒有 `id-token`，只在 attest 有 |
| TM-R79（開發用的信任不進客戶版本） | 維持 | T-S1 的假私鑰只在 fixture |
| TM-R100 的精神（缺、壞 → 拒） | 維持 | 產生器、`sums`、RS-R18、`sbom-record` 都是 fail-closed |
| TM-R77、R115、F14（更新權限） | 不受影響 | SBOM 不進更新包 |
| #405 RS-R10（同一版本只簽一次） | **弱化** | K-2、K-3 |
| TM §10-20（發版簽章者是被信任的，包含一個 Actions run） | 範圍變大但有界 | 多了 `SBOM` job，由 `sums` 加 RS-R18 限制住 |
| TM §10（新增） | **缺一條** | S-h：報告 job 能讀整個 Batman-P（K-4），要寫進 §10 第 20 條，請擁有者確認 |

## 5. 其他查過、沒有問題的
- Prior art 與現成平台對照：同 v5，沒有遇到專利。`sums` 經 job outputs 綁定產物，和 slsa-github-generator 的 generic generator（用 job outputs 傳 `base64-subjects`）是同一個模式，可以在 §1 引用作為依據。不算發現。
- 節點狀態圖：本單不碰節點，`lifecycle-states.md` 不改，這個說法成立。
- §2a 和 readers.txt 的輸出一致（7 個呼叫端、所在行號、§6 的 8 個讀者）。`verify-profile-ots.sh` 只是註解提到 `profile.yaml`，不是讀者，沒列是對的。

## 6. 判定

**APPROVE-WITH-CHANGES**：結構不用推翻，五個 MAJOR 都在原本的範圍內就能修，不需要新機制：
- K-1：補列舉的搜尋與測試；
- K-2、K-3：改人工步驟、在 `finally` 收回空的保留位置；
- K-4：改主張、列出殘餘；
- K-5：補契約條件與兩個真機測試。

但依規則有兩件事要先讓擁有者知道：
1. K-1 到 K-5 是 **design** 類的 MAJOR，修完要再審一次全文。
2. 依 REVIEW.md，L3 在第五輪之後仍有 BLOCKER 或 MAJOR 時，要停下來回報擁有者；這是第六輪。其中「讀者漏列」這一類已經連三輪出現（第四、五、六輪），符合全域規則的停止條件。三輪的共同點是：每一輪都是照「這個東西叫什麼名字」去找讀者，而不是照「讀者有哪幾種」（讀全文的 lint、讀整體結論的監看、用萬用字元下載的、隱含的 `needs`）去找。

建議擁有者決定：照 K-1 的修法，以「讀者的種類」補完 readers.sh 之後凍結；或接受目前的清單，把 K-1 的四類讀者寫成已知缺口。
