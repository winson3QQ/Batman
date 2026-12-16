# 審查 P：`108-sbom-design-v8.md`（第八輪，獨立對抗式審查）

2026-12-14。審查者 P。只讀；除了本檔，沒有寫任何東西，沒有 ssh、沒有改 git、沒有觸發 workflow。
重點：安全與信任鏈（CI 裡被攻破的 job、簽章電腦的 RS-R18、`sbom-record` 讀不可信的更新包、Batman-P 報告拆成 `collect` / `scan`）。

## 0. 查證了什麼（證據分類）

✅ 已驗證（附原始輸出或 `file:line`）
- **P7 的 `collect` job 不只跑 checkout**：`gh run view 49252020883 --repo winson3QQ/Batman-P --log` →
  `collect  Set up job  Download action repository 'actions/checkout@11bd7190…'`、
  `collect  Set up job  Download action repository 'actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9'`。
- **`permissions: {}` 的 `scan` 仍可寫 cache**：同一份 log →
  `scan  Set up job  GITHUB_TOKEN Permissions` / `Metadata: read` / `Cache mode: write`；`collect` 也是 `Cache mode: write`。
- P7a、P7b 照設計所述：`PROBE: downloaded: {"probe":"p7"}`、`PROBE: token reading this repo's contents -> HTTP 403`。
- Batman-P 今天**沒有任何 workflow**（`C:/src/Batman-P` 無 `.github/workflows`），所以今天沒有 cache 的讀者。
- 分支保護（唯讀 `gh api`）：`firmware` → `{"protected":false}`、public；`Batman-P` → `{"protected":false}`、private；collaborators 只有擁有者帳號。
- `release_sign.py`（`origin/test/405-release-sign:scripts/lib/release_sign.py`）：
  - `Ctx` 以 `sha256f(p)` 串流算雜湊（`:230-234`）；R6 是 `subject.digest.sha256 == c.sha[f]`（`:349-360`）→ 換檔會被 R6 擋，前提是保留的 SBOM bytes 就是算 `c.sha` 的那一份（已列為實作細節 m-6）。
  - R8：pin 必須在 Batman `origin/main`（`:446`）→ 「產生器依 commit 抓取」在 `rel` 上被 R8 綁住；fork 網路裡的 commit 進不了發版。
  - `record()`：`rd.mkdir(exist_ok=False)`（`:735`），`entry["sha256"] = c.sha`（`:730`），jsonl 以 append 寫（`:742-744`）。
  - `lint_workflows`（`:609-649`）：`uses:` 40 hex、cache guard、`continue-on-error`、curl/wget；**沒有任何 `secrets` 規則**（RS-L1 要新加）。
- `release-build.yml`（firmware `origin/test/405-release-build`）：`build` 用 `secrets: inherit`（`:36`）；`attest` 有 `id-token: write`、`attestations: write`，今天只跑 download / attest / upload 三個 action，上傳清單是明列的五個檔加 `SHA256SUMS.release`。
- `build-firmware.yml`（同 ref）：`rel` 不還原 cache（`:84`）、產物 5 天（`:359`）；沒有 top-level `env:` 帶 secret（`secrets.` 只在 `:178-179`）。
- `fast-build.yml:75-83` 依前綴還原 cache：屬實。
- `build-ab-payload.sh`：#405 新格式 `tar … SHA256SUMS metadata boot.img boot.sig root.squashfs`、`release=` 只在有戳記時寫、metadata 多一行 `format=2`（`origin/test/405-release-sign:scripts/build-ab-payload.sh:118-122`）；舊格式是 `SHA256SUMS metadata boot root.squashfs`，`boot/` 含 `overlays/` 整個目錄（`origin/main:scripts/build-ab-payload.sh:62-67,108`）。版本字元限制 `[A-Za-z0-9.+_-]`，而且 `RXYZ` 必須是 `X.Y.Z`（`:93-109`）→ 合法版本一定以數字開頭。
- `readers.sh` 重跑，輸出與 `108-readers.txt` **完全相同**（`diff rc=0`）；K8 存在（`108-readers.txt:1002`）。
- `check-firmware-ci.py:98` 只列 `status=success`、`:84-89` 以前綴比對；`build-pr-bcm2711.yml:66` caller 名 `Build ekh-bcm2711`、`build-firmware.yml:47` `name: Build ${{ inputs.board }}` → 完整名稱 `Build ekh-bcm2711 / Build ekh-bcm2711` 成立。

⚠️ 推論或只依文件
- `actions/download-artifact` 的路徑穿越已在 v4.1.3 修掉（GHSA-cxww-7g56-2vh6）；釘的是 v8.0.2。依公告，沒有實測。
- 被攻破的 `scan` 能把資料傳出去：hosted runner 有對外網路（它要下載資料庫），推論，沒有實測。

❌ 沒做
- 沒有跑任何 workflow、沒有 ssh、沒有在 runner 上試路徑穿越或 cache 寫入。

## 1. 發現

> 判定標準：安全、擁有權、介面一律標 **design**。本輪我**沒有**找到 design BLOCKER 或 MAJOR；CVE 報告這個機制本輪只有 design MINOR，**停止規則不觸發**（理由在各條寫明為何不是 MAJOR）。

### P-1　MINOR　design（安全；S-h 的描述）— 拿 token 的 job 不只跑 checkout；被攻破的 `scan` 不只「偽造報告」；幾處文字還是拆分前的

- **情境**：
  1. §3.6、§11 S-h、§14-4 都說 `collect`「只跑 checkout 與我們自己的 Python」。但 `collect` 要上傳產物，P7 的 log 顯示它還執行了 `actions/upload-artifact@cf430e03`。同一個 job 裡的任何一步都能從 runner 的程序記憶體讀到 token（M-2 引的 tj-actions 手法），所以 upload-artifact 和 checkout 是同一類風險，S-h 卻漏列了它。
  2. S-h 與 L9 的註記說「被攻破的 `scan` 只能偽造報告」。被攻破的 `scan`（例如惡意資料庫打穿 grype 的解析）其實還能：
     - 把收到的全部 SBOM 傳出去，包括 `field/` 底下本機建置的 SBOM（O1 說 SBOM 不公開；擁有者只接受 CI 那份 5 天公開）；
     - 把漏洞清單傳出去（§11 把「漏洞清單的機密性」列為資產）；
     - 寫入 Batman-P 的 Actions cache（P7：`scan … Cache mode: write`）；
     - 偽造 canary 的結果。
  3. 舊文字沒有跟著改：
     - §6f「報告（F-108c）」那一列：E 欄寫 `contents: read`，I 欄寫「token 會被同一 runner 上的任何一步讀到」；
     - §11 逐一走 actor 的段落：「報告 runner 上的任何一步：可以讀 token、讀整個 Batman-P」。

     拆分之後，這兩處都只對 `collect` 成立。
- **證據**：§0 的 P7 log 行；Batman-P 今天沒有任何 workflow，所以 cache 目前沒有讀者。
- **為何不是 MAJOR**：漏列的這些都不會讓不可信的資料走到 token。upload-artifact 跟 checkout 同屬「GitHub 自家、釘 40 hex 的 action」；cache 今天沒有讀者。擁有者在 §14-4 要決定的事沒有變，只是描述要寫完整。
- **修法**：
  - 改寫 S-h 與 §14-4：「`collect` 跑 checkout、upload-artifact（兩個都釘 40 hex）與 runner 的 python3；被攻破的 `scan` 能偽造報告與 canary 結果、把 SBOM 與報告傳出去、寫入 Batman-P 的 cache。」
  - 更新 §6f、§11 的舊文字。
  - §6 加一列資源「Batman-P 的 Actions cache」：寫入者是 `collect`、`scan`（任何 job 都能寫）；讀者：無。規則：Batman-P 的 workflow 一律不還原 cache（由 P-2 的檢查來擋）。

### P-2　MINOR　design（安全主張沒有負向測試）— `cve-report.yml` 的權限結構只靠一次性的實跑

- **情境**：S-h 成立，靠的是下面這些性質：
  - `scan` 是 `permissions: {}`，`collect` 只有 `contents: read`；
  - 每個 `uses:` 都釘 40 hex；
  - `persist-credentials: false`；
  - 不使用 cache；
  - `collect` 裡沒有其他第三方 action；
  - grype 先驗 SHA-256 才執行。

  能擋住的只有 T-CVE7，而且它只跑一次，只驗 403 這一項。Batman-P 沒有 CI，也不在 `lint_workflows` 的範圍內。擁有者日後一次改動（例如給 `scan` 加 `contents: read`，或加一個沒釘的 action）不會讓任何東西變紅。grype 的 SHA 檢查也沒有測試列。
- **證據**：§13 沒有對應的列；`lint_workflows` 只走 `release-build.yml` 呼叫到的 workflow（`release_sign.py:609-617`）。
- **修法**（不加新機制，沿用現成的檢查邏輯）：
  - `collect` 的第一步（我們自己的 Python）先檢查 checkout 出來的 `.github/workflows/cve-report.yml`，上面幾條任何一條不合就紅。排程跑的就是 default branch 上的這份檔案，所以等於每天自我檢查一次。
  - 新增 T-CVE8：把 `scan` 改成 `contents: read`、或加一個沒釘的 `uses:`、或加 `actions/cache` → `collect` 紅。負對照：拿掉這一步 → 綠。
  - 新增 T-CVE9：grype 的 SHA 不符 → 紅。負對照：拿掉比對 → 綠。

### P-3　MINOR　design（介面 C12；N-1 的修法宣稱了多少）— jsonl 比對證明的是「一致」，不是「真」；檔案不見或鍵被刪時，版本會無聲地掉出涵蓋範圍

- **情境**：
  1. `releases/<v>/sbom.cdx.json` 與 `sign-records.jsonl` 由同一個 `record()` 寫入、放在同一個 repo、同一個擁有者 commit。Batman-P 的 main 沒有分支保護，寫得進去的除了擁有者，還有任何用擁有者 gh 憑證的工具或代理（本輪 P7 就是代理推上去的分支）。這樣的寫入者可以兩邊一起改。所以這個比對擋得住的是：意外修改、合併出錯、只改了一邊的竄改；擋不住的是：有意兩邊一起改。設計把它寫成「雜湊已核對」，卻沒寫出這個殘餘。實際上 Batman-P 本來就是信任的紀錄根（R1 也信任它），所以這是**描述**的問題，不是結構的問題。
  2. C12「缺、舊、壞」少了兩種情況：
     - jsonl 有這個版本、也有那個鍵，但 `releases/<v>/sbom.cdx.json` 不見了。設計沒寫怎麼處理；依 §3.6 的寫法，這個版本只是不被收，不算紅。
     - ② 之後的某一筆把鍵拿掉 → 報告把它標成「沒有 SBOM，不算紅」。
     
     這兩種情況下，一個已經記錄的版本都會無聲地掉出涵蓋範圍。
- **證據**：`gh api …/Batman-P/branches/main` → `protected:false`；`record()` `:730-744`。
- **修法**：
  - 摘要改成「與簽章紀錄（sign-records.jsonl）一致」，§11 寫出殘餘「能寫 Batman-P 的人可以兩邊一起改；這屬於 R-b、R-e 的範圍」。
  - C12 加兩列：
    - jsonl 有鍵、檔案不見 → 那個版本紅；
    - jsonl 裡出現第一筆有鍵的紀錄之後，後面每一筆都必須有鍵；沒有 → 紅。
  - T-CVE6 加這兩例。負對照：照 v8 的寫法 → 綠。

### P-4　MINOR　design（殘餘的描述前後矛盾）— S-g 改寫了，但 §10 與 §11 還留著舊的過度宣稱

- **情境**：S-g（§11 殘餘）與 §3.6 已經照 N-3 改寫成「針對性地刪條目，刪多少 canary 都抓不到」。但同一份文件還有兩處舊說法：
  - §10 L9（第 447 行）：「惡意的資料庫：少了很多條 → canary 抓得到；只少幾條 → 殘餘 S-g」；
  - §11 逐一走 actor（第 490 行）：「grype 或它的資料庫：少很多條 → canary 抓得到」。
  
  擁有者讀到的是兩種互相矛盾的說法。`108-ladders.mmd` 的 L9 註記是對的。
- **修法**：這兩行改成與 S-g 一致：「canary 只證明比對機制還在運作」。

### P-5　MINOR　design（安全；攻擊面的變化沒有列）— N-10 的修法把 checkout 與 repo 裡的腳本放進持有 `id-token` 的 attest job

- **情境**：R2–R6 信任的就是 attest job 的身分（`id-token: write`、`attestations: write`）。今天這個 job 只跑三個 action（`release-build.yml` 的 attest）。v8 在裡面加了 `actions/checkout` 與 `./scripts/check-release-attest-inputs.sh`，再把**可能被同一 run 裡別的 job 覆蓋過的**產物（P2）下載到 checkout 的工作目錄（`out/`、`sbom/`）。
  - 下載解壓能不能碰到 `scripts/`，完全靠 download-artifact 的路徑穿越修補（⚠️ 依公告，v8.0.2 已修）。
  - checkout 預設 `persist-credentials: true`，會把 token 寫進 `.git/config`。
  - RS-L1 只檢查「有呼叫這支腳本」。如果 checkout 帶了 `ref:` 或 `repository:`，跑的就是別的 commit 的腳本，RS-L1 看不出來。
  
  §11「攻擊面的變化」第 4 條只寫「attest：比對 `sums`」，沒提這些。
- **為何不是 MAJOR**：多出來的這個 action 也是 GitHub 自家、釘 40 hex 的，風險類別和 `attest-build-provenance` 一樣。產物裡的檔案不會被執行，只會被算雜湊。
- **修法**：
  - §11 寫出這項變化。
  - 產物下載到 `$RUNNER_TEMP`，不放在 checkout 底下。
  - checkout 設 `persist-credentials: false`，而且不能帶 `ref:` 或 `repository:`。
  - RS-L1 檢查上面兩點。負對照：在 fixture 的 workflow 加上 `ref: x` → lint 紅。

### P-6　MINOR　design（安全；lint 有洞）— RS-L1 的「沒有用到 `secrets.`」繞得過

- **情境**：`release-build.yml` 用的是 `secrets: inherit`（`:36`），所以被呼叫的 workflow 裡任何 job 都能用運算式取得 `key-build` 的來源 secret。RS-L1 照 v8 的寫法只比對字面上的 `secrets.`，`${{ secrets['USIGN_PRIVATE_KEY'] }}` 或 `${{ toJSON(secrets) }}` 都繞得過。這一條擋的正是 §3.4「被攻破的 `SBOM` job 拿不到 `key-build`」這個主張（來源可能是我們自己的錯，也可能是惡意的 PR）。
- **修法**：在 `SBOM` job 的區塊裡比對 `\bsecrets\b`（任何形式都拒）。RS-L1 加兩個負例：`toJSON(secrets)` 與 `secrets['X']` → 紅。負對照：只比對 `secrets.` → 這兩例都通過。

### P-7　MINOR　design（處理不可信輸入）— `sbom-record` 的版本白名單允許開頭是 `.`；平台沒有寫

- **情境**：`^[0-9A-Za-z.+_-]{1,80}$` 允許 `.x`、`.tmp-y` 這類版本字串。惡意或做壞的更新包，加上一份相符的 SBOM（兩者都是不可信的輸入），會寫出 `field/.x-<sha12>/`。後果有三種：
  - 一般的 glob（`field/*/`、Python 的 `glob`）會略過以 `.` 開頭的資料夾，這份紀錄就無聲地沒被掃；
  - 和 M m-8「`field/.tmp-*` 是暫存資料夾」的慣例撞名，之後每一次記錄都被拒，清理時也可能把它刪掉；
  - 在 Windows 上，`CON.1-…` 這類名字是裝置名。
  
  §4 的「平台」只寫了產生器，沒寫 `sbom-record` 跑在哪個系統上。合法的版本一定以 `X.Y.Z` 開頭（`build-ab-payload.sh:93-109`），所以收緊白名單沒有代價。
- **修法**：改成 `^[0-9][0-9A-Za-z.+_-]{0,79}$`（或直接用 R9 的版本格式），§4 寫明平台（與簽章電腦相同：Linux 或 WSL）。T-REC3 加 `.tmp-x`、`.x`、`CON.1` 三例。負對照：用 v8 的白名單 → 寫出隱藏資料夾。

### P-8　MINOR　design（生命週期：依賴「活著但不服務」）— 報告的排程自己停了，沒有任何地方變紅

- **情境**：§4「依賴不回應」只涵蓋資料庫的逾時。如果 Batman-P 的排程不跑了，沒有任何東西會變紅，擁有者只是看不到新報告。可能的原因：私有 repo 的 Actions 分鐘數用完（spending limit 預設 0，job 會起不來）、workflow 被停用、Actions 被關掉。在 D3「只出報告」之下，擁有者容易把「沒有消息」當成「沒有 CVE」。這種事在現場真的發生過：firmware fork 的 Actions 被 GitHub 停過兩次，而且沒有人發現（`check-firmware-ci.py` 開頭的說明）。
- **修法**（不加新機制）：
  - §4 加一列「排程停了」：今天沒有、之後也沒有警報；擁有者靠摘要上的日期發現。
  - §14 交擁有者知悉：「沒有新報告＝未知」。要不要沿用 `firmware-ci-watch` 的做法加一個監看，由擁有者決定。

### P-9　MINOR　design（介面沒有契約）— `collect` → `scan` 的產物

- **情境**：v8 新增的跨 job 介面（收下的 SBOM、canary、設定檔，加上一份「版本、sha12、出處」清單）在 §6a 沒有對應的列：
  - 格式；
  - 清單缺、空或壞的時候 `scan` 怎麼做（應該紅）；
  - 誰寫得到：同一個 run 裡的任何 job 都能覆蓋它（P2）。

  另外，「出處」標籤是 `collect` 產生、由 `scan` 寫進摘要的，擁有者讀到的就是它。
- **修法**：加 C13 一列。T-CVE7 加一例：清單是空的或壞的 → `scan` 紅。負對照：略過清單 → 綠。

### P-10　MINOR　design（基準文件 3a、3b；prior art）— 新的信任邊界沒有編號；拆成兩個 job 的做法沒有引用來源

- **情境**：
  - F-108c（外部資料庫 → 私有 repo 的 workflow）與 v8 新造的權限邊界（`collect` 有 token ↔ `scan` 沒有 token）都沒有 B 編號，§12 也只在威脅模型加 flow、不加邊界。第七輪的 m-3、N-8 要求的是邊界編號；v8 §0 說已處理，但 `108-ladders.mmd` L9 的箭頭寫的還是 `[F-108c, outside -> private workflow]`，沒有 B 編號。
  - §1 的 prior art 沒有列出「不可信的資料只在沒有權限的 job 裡處理」這個做法的出處（GitHub Actions 安全強化指南的 per-job least privilege；GitHub Security Lab 把有權限與沒權限的處理拆開的做法）。設計是照這個已知模式做的，只是沒寫出來源。
- **修法**：在 `255-threat-model.md` §2 加 B17「外部漏洞資料庫 ↔ Batman-P 的 CI（`scan`），以及 `collect` ↔ `scan`」，或寫明歸在哪一個既有邊界；L9 與 §6e 標上編號。§1 加一行來源。

### P-11　MINOR　design（節點狀態對照不完整）— §6d 只列了一部分狀態

- **情境**：`lifecycle-states.md` v4.12 還有：
  - 主狀態 F2、F3-li、F7、F8、F9；
  - 側狀態 S-stage、S-p6、S-chip、S-helper-idle、S-emcon、S-pwr、S-bench、S-time、S-bypass、S-joinwatch、S-root。
  
  結論不會變（不改節點程式），但規則要求每個狀態都要走過。
- **修法**：加一行「其餘狀態：不適用（本單不改節點程式），擁有者看到的不變」。另外註明：S-bench、S-chip 的本機建置也會產生 SBOM；這些 SBOM 若被記錄，一律是「擁有者自述」。

### P-12　MINOR　implementation detail — `sbom-record` 判斷「舊格式」的順序

- **情境**：舊格式的更新包有 `boot/` 加上整個 `overlays/`，成員遠超過 16 個（`origin/main:scripts/build-ab-payload.sh:62-67,108`）。如果先檢查成員數，真正的舊格式會被當成「可疑」，而不是 T-REC2 說的 rc 2「這個建置沒有 SBOM」。新格式的 metadata 有一行 `format=2`（第二個成員）。
- **修法、測試**：先讀前兩個成員判斷格式，再套上限。T-REC2 的 fixture 用真實舊格式的成員清單（含 `overlays/`）。負對照：先檢查成員數 → rc 不對。

### P-13　MINOR　implementation detail — 幾個還沒寫定的地方

- C9 / T-CI7：「build 綠、SBOM 紅」的 run，exit code 是幾？這樣的 run 算不算「pin 有被建置過」？還是沒寫（M m-1 問過）。T-CI7 要斷言 exit code。
- `collect` 用的 Python 腳本若放在 repo 裡，必須在 sparse 清單內。
- `sign-records.jsonl` 有一行壞掉時，`json.loads` 會丟出 `ValueError`；寫明整份報告紅。
- grype 設 `check-for-app-update: false`。

各附一個測試，負對照照常：拿掉 → 結果不對。

## 2. 依 actor 攻擊（brief 指定的重點）

| Actor／路徑 | 能做什麼 | 設計怎麼擋 | 結論 |
|---|---|---|---|
| 同一次 firmware run 裡被攻破的 job，覆蓋產物（P2） | 換掉 5 個檔中的任一個 | `sums` 由 build job 的 output 傳出，別的 job 改不了（P1、P3）；只認五個名字 | ✅ 擋住 |
| 同上，交出另一份 SBOM | 說謊的元件清單 | RS-R18 綁住 rootfs 與 boot 的雜湊、版本、pin；能說謊的只剩元件清單 → R-a | ✅ 照實宣稱 |
| 同上，`sbom/` 裡放多個檔或連結 | 混進別的檔 | T-CI10 | ✅ |
| 同上，寫 cache | 汙染 `fast-build` | `rel` 不還原 cache（`:84`）；歸入 R-a（N-4） | ✅ 既有路徑，已寫明 |
| 同上，拿 `key-build` | — | RS-L1，但 `secrets` 的規則繞得過 | ⚠️ P-6 |
| 依 commit 抓產生器 | 把 pin 指到 fork 網路裡的 commit | `rel`：R8 要求 pin 在 Batman `origin/main`（`:446`）；PR 建置的結果進不了發版 | ✅ |
| attest job 的新 checkout | 換掉檢查腳本 | 寫明順序；但下載目錄、`ref:`、憑證都沒擋 | ⚠️ P-5 |
| 簽章電腦：RS-R18 與保留的 bytes | 在算完雜湊之後換檔 | R6 比對的是 `c.sha[f]`（`:359`）；m-6：只讀一次 | ✅（實作清單已有） |
| 簽章電腦：惡意 JSON | 卡住或打穿解析器 | 16 MB、深度 64、重複鍵、NaN、長數字（N-11） | ✅ |
| `sbom-record`：惡意 tar | gzip bomb、超大 pax、穿越、連結 | 上限、串流讀、不解開 | ✅（實作清單已有）；P-12 |
| `sbom-record`：惡意的 `release=` 或版本 | 寫出隱藏資料夾或 Windows 裝置名；與 `.tmp` 撞名 | 白名單加 resolve | ⚠️ P-7 |
| `sbom-record`：出處 | 假冒出處 | 一律標「擁有者自述」 | ✅ 沒有過度宣稱 |
| 惡意的 grype 資料庫 | 刪掉特定 CVE | S-g（已照實改寫） | ✅，但文件還有兩處舊說法（P-4） |
| 惡意資料庫打穿 grype → 被攻破的 `scan` | 偽造報告、偽造 canary、傳出 SBOM 與報告、寫 Batman-P 的 cache | 沒有 token（P7b）、沒有對 repo 的權限 | ⚠️ 隔離成立；描述不完整（P-1） |
| 被攻破的 grype 執行檔 | 同上 | 釘版本並驗 SHA，但沒有測試 | ⚠️ P-2 |
| 被攻破的 checkout、upload-artifact 或 runner 映像（`collect`） | 讀 token → 讀整個 Batman-P | 殘餘 S-h，交擁有者 | ⚠️ upload-artifact 沒列（P-1） |
| 能寫 Batman-P 的人或代理 | 同時改 `releases/<v>/sbom.cdx.json` 與 jsonl | jsonl 比對擋住只改一邊的情況 | ⚠️ P-3 |
| 我們自己的錯（日後改 `cve-report.yml`） | 給 `scan` 加權限 | 沒有測試 | ⚠️ P-2 |
| 實體取得 | — | 不適用（沒有東西在節點或卡片上） | ✅ |

**S-h 有沒有照實縮小？** 結構上有：token 只在 `collect`，惡意資料庫與 grype 只在沒有權限的 `scan`，P7b 實測 403。描述上還漏了 upload-artifact、傳出資料、cache 這幾項（P-1），而且沒有負向測試守住這個結構（P-2）。

**S-g 的寫法照實嗎？** §11、§3.6 是照實的，§10、§11 actor 段還有兩處舊說法（P-4）。

**jsonl 比對有沒有補上 N-1 的缺口？** 補上了「報告從不核對 bytes」這一點。它證明的是「與簽章紀錄一致」，不是密碼學上的真實性；另外漏了檔案不見、鍵被刪這兩種情況（P-3）。

## 3. STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B14 上游，F-108a（CI → attest → 擁有者） | R2–R6 | 覆蓋產物 → `sums` ✅；另一份 SBOM → RS-R18 ✅；整個 run 說謊 → R-a ✅ | 來源證明與紀錄 ✅ | SBOM 5 天公開（擁有者已接受 O1 的例外）✅ | `SBOM` 紅 → gate 紅；`rel` 沒有 SBOM 產物 → 不證明（fail-closed）✅ | `contents: read`、不用 secret ⚠️ P-6；attest job 多了 checkout ⚠️ P-5 |
| F-108a′（簽章電腦，RS-R18） | — | 嚴格解析，R6 綁住雜湊 ✅ | `R18:` 訊息 ✅ | — | 上限 ✅ | 只用 Python 讀 JSON ✅ |
| F-108b（不可信的更新包 → 擁有者電腦 → `field/`） | 出處一律「擁有者自述」✅ | 上限、串流、resolve ✅；版本白名單 ⚠️ P-7 | git ✅ | — | 上限 ✅；舊格式的判斷順序 ⚠️ P-12 | 擁有者身分、不呼叫 `gh` ✅ |
| Batman-P 的儲存（`releases/`、jsonl） | Batman-P 是信任根 | 只改一邊 → 被 jsonl 比對抓到 ✅；兩邊一起改 → 殘餘 ⚠️ P-3 | git 歷史 | 私有 ✅ | 檔案不見或鍵被刪 → 無聲漏掉 ⚠️ P-3 | — |
| F-108c（grype 資料庫 → `scan`） | 資料庫沒有簽章 → S-g ✅ | 刪特定條目 → S-g ✅（文字 ⚠️ P-4） | 執行紀錄 | 被攻破的 `scan` 能傳出資料 ⚠️ P-1 | 拿不到或太舊 → 紅 ✅；排程停了 → 沒人知道 ⚠️ P-8 | `permissions: {}`（P7b）✅；寫 cache ⚠️ P-1 |
| `collect` ↔ `scan`（新的權限邊界，沒有 B 編號） | — | 同一個 run 能覆蓋產物；契約 ⚠️ P-9 | — | token 只在 `collect` ✅ | 清單壞了 ⚠️ P-9 | 結構沒有測試守住 ⚠️ P-2；邊界編號 ⚠️ P-10 |
| B8、B9、B15、節點 | 不改 | 不改 | 不改 | 不改 | 不改 | 不改 |

## 4. R-n 對照（威脅模型 §9、§10）

| R-n | 本設計 | 判定 |
|---|---|---|
| R39（寫明誰被信任、客戶怎麼驗證） | TM-R39 加上「可索取 SBOM，自行比對雜湊」 | **加強** |
| R24（不同用途的憑證不互用） | `SBOM` job 不拿任何憑證 | 維持；靠 RS-L1（P-6） |
| R77、R82、R115（F14 的更新） | 節點與更新包都不改 | 維持 |
| R79（開發用的信任不進客戶的建置） | 不改 | 維持 |
| R13 | 不適用 | — |
| §10-7 簽章者被信任 | 不改 | 維持 |
| §10-20 R-a | 範圍明確包含 SBOM 的元件清單、`SBOM` job 的 apt 套件與產生器 | 照實**擴大**並寫明 ✅ |
| §10-20 R-b | 能寫 Batman-P 的人可以改紀錄（P-3） | 要寫明 |
| §10-20 R-c | attest 多一個 subject；attest job 多了 checkout（P-5） | 稍微變大，要寫明 |
| §10-20 R-d | 簽章電腦只多了 JSON 解析 | 維持 |
| §10-20 R-e | §6c 已寫交互 | 維持 |
| §10-20 R-f | 不適用 | — |
| 新殘餘 S-d、S-g、S-h | 已列 | S-g 文字（P-4）、S-h 描述（P-1） |

## 5. 生命週期與其他（查過、沒有問題的）

- **Prior art**：in-toto CycloneDX predicate、SLSA、grype；沒有遇到專利（`108-prior-art.md:3,197-198`）。平台對照表都寫出「它缺什麼」。拆成兩個 job 的做法缺來源（P-10）。
- **生命週期**：
  - 首次、啟動、clean stop（不適用，有理由）、重跑、第 N 次 attempt、升級、降版三列、當機、斷電、依賴不回應、產生器壞掉、平台，都有；
  - ②→③ 之間「不能發 `rel`」會自己擋住：新版 `release_sign` 收到 5 個檔時 `Ctx` 會 rc 2，屬於 fail-closed；
  - 缺「排程停了」（P-8）、`sbom-record` 的平台（P-7）。
- **擁有權**：一個資源只有一個寫入者，都成立；缺 Batman-P 的 cache（P-1）。
- **讀者**：`readers.sh` 可以重現，K8 也在。
- **停止規則**：CVE 報告這個機制本輪**沒有 design MAJOR**，停止規則不觸發。

## 6. 判定

**APPROVE-WITH-CHANGES**

- 沒有 BLOCKER，也沒有 MAJOR。
- design MINOR 共 11 條（P-1 到 P-11），都是文字、表格、白名單、lint 規則或測試列，不改結構、不改擁有權、不加新機制。改完之後用 diff 核對就可以凍結，不需要再整份審一輪。
- 實作細節 2 條（P-12、P-13），各附測試與負對照，進實作 PR 的清單。
