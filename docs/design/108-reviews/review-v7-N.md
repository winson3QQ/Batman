# 審查 N：`108-sbom-design-v7.md`（第七輪，獨立對抗式審查）

審查者 N，2026-12-14。依 `brief-v7.md` 與擁有者全域規則「Design review」整節。範圍照擁有者選 A：燒卡、OTS 映像、簽章中斷的保護在 #405，除非 v7 讓它們變差，否則不提（查過：沒有變差，見 §5）。

全程唯讀：只讀檔、`git show`、`gh run view --log`、以 stdout 跑 `readers.sh` 並 diff；沒有寫任何其他檔、沒有 fetch、沒有 ssh、沒有觸發 workflow。

## 0. 證據分類（照擁有者的回報規則）

✅ 已驗證（附原始輸出或 `file:line`）
- `readers.sh` 可重現：`diff <(bash tests/108/readers.sh …) docs/design/108-readers.txt` → `SAME`。
- 探測 run 49241049967 的 log：`Build probe / SBOM probe … Cache mode: write`；`check … sums output from build job: [aa69d59a…76897  a.bin]`。
- #405 的更新包格式是 `SHA256SUMS metadata boot.img boot.sig root.squashfs`（Batman `origin/test/405-release-sign:scripts/build-ab-payload.sh:21-23,121-122`），所以 `sbom-record` 要求的 `root.squashfs`、`boot.img` 成員在 Pi 4 的 CI 與本機建置裡都存在（firmware `build-firmware.yml:334-347`、`local-ab-tar.sh` 第 96-104 行附近）。
- `release_sign.py`（405 分支）：`Ctx` 用 `sha256f(p)` 從路徑算雜湊（`:229-234`）；`record()` 把 `"sha256": c.sha` 寫進 `sign-records.jsonl` 與 `record.json`（`:729-743`）；`sign-records.jsonl` 在 Batman-P 根目錄（`:306`）。
- `check-firmware-ci.py:98` 只列 `runs?status=success`；`:90-92` 用 `startswith` 加 `any()`。
- `fast-build.yml`（405 分支）`:64-72`、`:75-83`：以 `restore-keys` 前綴 `fastbuild-<board>-v1-small-`／`-tree-` 還原 `.ccache`、`dl`、`staging_dir`、`build_dir`。
- `release-build.yml`（405 分支）`:20-23`：只在 `refs/heads/main` 跑；attest job `:37-57` 目前沒有 checkout。
- `test-release-key-gate.sh:79-80` 找的是 `^      - name: Upload`；`test-prov-test-gate.sh:235-236` 與 `test-release-key-gate.sh:78` 只比「`--extract` 行號 < gate 行號」。
- `108-ladders.mmd:42,46,50` 仍寫著 `ots/`。

⚠️ 推論，未實測
- Actions cache 以分支為範圍；同一 repo、在 main 上跑的 run，彼此可以讀到對方寫的 cache（依 GitHub 文件，沒有實際寫入測試）。
- grype v6 讀資料庫用的是純 Go 的 SQLite（沒有讀原始碼）；這會影響 N-2 的可能性，不影響結論。
- `download-artifact@9000827`（v8.0.2）解壓時擋路徑穿越（只憑記憶中的上游修正，沒有讀原始碼）；這只影響 N-10 的嚴重程度。

❌ 沒做
- 沒有在 CI 實測「被攻破的 job 寫 main 範圍的 cache，fast-build 會還原到它」；建議的實測寫在 N-4。

---

## 1. 發現

### N-1　MAJOR　design（安全；介面契約 C7：`record()` → 報告）——報告把 `releases/` 標成「簽章時 RS-R18 綁定過」，但從不核對檔案的 bytes

**情境**
- `cve-report` 只檢查「`sign-records.jsonl` 裡有這個版本」，就把 `releases/<v>/sbom.cdx.json` 標成「簽章時 RS-R18 綁定過」（§3.6 摘要、T-CVE5）。
- 但它沒有核對：這個檔現在的 bytes，是否就是簽章時綁定的那一份。
- 以下任一種情況，報告照樣掛著「綁定過」的標籤，掃的卻是另一份 SBOM：
  - 擁有者在 Batman-P 裡手動編輯，或解 merge conflict；
  - #405 的簽章中斷之後，擁有者手動整理 `releases/<v>`；
  - 擁有者把一份 `field/` 的 SBOM 複製到 `releases/`。
- 這屬於「我們自己的錯」這個 actor，在現場是真的會發生的事。

**證據**
- 要核對的值其實已經有了：`record()` 把 `"sha256": c.sha` 寫進 jsonl（`release_sign.py:729-743`），而 `FILES` 加上第六個檔之後，`c.sha["sbom.cdx.json"]` 自然就在裡面（`:229-234`）。
- T-CVE5 的負對照只測「jsonl 沒有這個版本」，沒有測「bytes 不符」。
- §6a 的 C7 只寫了 `field/`；`releases/` → 報告這個契約沒有寫「壞了怎麼辦」。

**修法**（不加新機制）
- 報告對每個 `releases/<v>/sbom.cdx.json` 算 SHA-256，必須等於 jsonl 中這個版本的 `sha256["sbom.cdx.json"]`。
- 不符時：不計入，摘要列為「紀錄與簽章不符」，而且整個報告紅。
- C7 補上 `releases/` 這一列。
- 新增 **T-CVE6**：改一個位元組 → 紅。負對照：拿掉這個比對 → 綠，而且照樣標「綁定過」。
- 註明這個比對擋不住「能同時改 jsonl 與檔案的 Batman-P 寫入者」：jsonl 與簽章電腦上 log 的交叉核對只在 R1 做。標籤要照實寫成「與 jsonl 記載的簽章雜湊相符」。

### N-2　MINOR　design（安全；殘餘 S-h 的寫法）——S-h 的「減低」只講了釘住 grype，漏了最可能的路徑，也沒有給擁有者平台現成的做法

**情境**
- §11 與 §14-3 請擁有者接受 S-h，理由是「只跑我們釘住、驗過 SHA-256 的 grype，不跑其他第三方 action」。
- 但同一個 job 裡，grype 會解析一份**沒有簽章、從網路下載**的資料庫（S-g）。所以 S-g 的 actor（控制資料庫伺服器的人）只要 grype 的解析有洞，就能接到 S-h：讀到 token，進而讀整個 Batman-P。
- runner 映像本身，以及 `actions/checkout`，也在同一個 job 裡。
- 平台已經有不需要新機制的做法，可以把 S-h 縮小：拆成兩個 job。
  - job A：`contents: read`，只做 sparse checkout，把要掃的 SBOM 與 jsonl 上傳成 artifact；
  - job B：`permissions: {}`，下載 artifact、抓資料庫、跑 grype、寫摘要。
  - 拆開之後，處理網路輸入的 job 拿到的 token 讀不到 Batman-P，最多只看得到要掃的 SBOM 本身。

**證據**
- §3.6、§11「殘餘」S-h；S-g 的依據是 A11（審查 L：`client.go:139-143`）。
- ⚠️ grype 的資料庫讀取器是否是純 Go，我沒有查證。如果是，這條路的可能性低，但「只跑釘住的 grype」仍然沒有回答這條路。

**修法**
- S-h 的文字照實補上「經由 S-g 與 grype 解析資料庫」這條路。
- §14-3 給擁有者兩個選項：接受，或者照上面拆成兩個 job。
- 如果拆：負向測試是在 job B 裡用 `GITHUB_TOKEN` 讀 Batman-P 的 contents API，預期 403 或 404。負對照：job B 改回 `contents: read` → 讀得到。

### N-3　MINOR　design（安全；殘餘 S-g 的寫法，過度宣稱）——「少很多條時 canary 抓得到」不成立

**情境**
- canary 是一份已知有 CVE 的 SBOM。它只能抓到兩種情況：資料庫是空的或壞的；或者被刪掉的條目，剛好包含 canary 自己那幾條。
- 惡意的資料庫伺服器可以只刪「OpenWrt、Go 那些元件」的 CVE。OpenMANET 的韌體是公開的，攻擊者知道裡面有什麼元件，所以刪多少條都可以，canary 都抓不到。
- 所以「少很多條 → canary 抓得到」只對「不分對象地刪」成立。

**證據**
- §11 S-g；§14-2；L9（`108-ladders.mmd`）的 `hostile DB: … the canary catches a DB that matches nothing`。L9 的這句寫法是對的，與 §11、§14 的寫法互相矛盾。

**修法**
- §11、§14-2 改成：「canary 只抓得到空的、壞的、或不分對象地缺漏的資料庫；針對特定元件的缺漏，不管多少條都抓不到。」
- 擁有者依改正後的文字重新確認。

### N-4　MINOR　design（擁有權：Actions cache；安全主張不完整）——`SBOM` job 是 main 範圍 cache 的新寫入者，而 fast-build 會依前綴還原它

**情境**
- `release-build` 只在 main 上跑（`release-build.yml:20-23`）。在它裡面的 `SBOM` job 有 cache 寫入權（P6 的 log：`Cache mode: write`）。
- `repro-108`，以及在 main 上手動觸發的 `build-pr-bcm2711`，也是一樣。
- 被攻破的 `SBOM` job 可以寫一筆 key 為 `fastbuild-ekh-bcm2711-v1-tree-<更大的數字>` 的 cache。之後的 `fast-build` 會依 `restore-keys` 前綴還原它（`fast-build.yml:75-83`），內容是 `staging_dir`、`build_dir`，或者 `.ccache`。這等於把程式碼植進 fast-build 的映像。
- §2 寫明 fast-build 打出的更新包在現場。
- 這擋不了 `sums`，也進不了 `rel`（`build-firmware.yml:84`）。所以 §3.4 的「影響不到發版」是真的，但「PR 建置的輸出不會進入發版」沒有回答 fast-build → 現場這條路。
- 這條路**既有**：build job 本身也拿得到 runtime token。本單只是多了一個寫入者。它新帶進來的程式，是未釘版本的 apt `squashfs-tools`、`mtools`，屬於 R-a 的「runner packages」。

**證據**
- 上面列的行號；§6 的擁有權表沒有「Actions cache」這個資源。

**修法**（不加新機制）
- §6 加一列：Actions cache（main 範圍）有多個既有的寫入者，本單加上 `SBOM` job；讀者有 `build-firmware.yml:84`（非 rel）與 `fast-build.yml:64-83`。
- §3.4、§6f 的 E 欄、§11 照實寫出 fast-build 這條路。
- 殘餘歸到 R-a。這條路不擋 `rel`。
- 要不要實測（在實驗分支上，一個 `contents: read` 的 job 寫一筆 `fastbuild-…` cache，再看 fast-build 的 `cache-matched-key`），交擁有者決定。

### N-5　MINOR　design（介面 C6、C7）——現場紀錄的「版本」從哪裡來沒有寫；同一個版本的不同 build 會被摘要合併成一個版本

**情境**
- §3.6 只規定 version 的格式（`^[0-9A-Za-z.+_-]{1,80}$`），沒有規定它來自哪裡：
  - 如果取自 SBOM 的 `metadata.component.version`，一份雜湊正確、但版本寫錯的 SBOM，會被記成別的版本；
  - 更新包的 `metadata` 有 `release=`（`build-ab-payload.sh`，405 分支）。
- 本機的 bench、wbox 建置可能和現場版本同名。摘要如果只列版本，擁有者會以為「這一版」已經涵蓋了，實際上涵蓋的是另一個 build。

**修法**
- version 取自更新包 `metadata` 的 `release=`，而且必須等於 SBOM 的 `metadata.component.version`；不符就拒絕。
- 摘要列出「版本 + sha12」。
- T-REC 加一例：版本不符 → 拒絕。負對照：拿掉這個比對 → 寫入。

### N-6　MINOR　implementation detail——sparse checkout 的清單漏了 `sign-records.jsonl`

**情境**
- §3.6（以及 L9 第 55 行）的 sparse checkout 只拉 `releases/`、`field/`、canary 與 grype 設定檔。
- 但計入的規則要讀 Batman-P 根目錄的 `sign-records.jsonl`（`release_sign.py:306`）。
- 照字面實作的話，每一份 `releases/` 都不會被計入：要嘛靜靜地變成 0 份，要嘛整個報告紅。

**會抓到它的測試**
- T-CVE5 補一條：「jsonl 不存在或讀不到 → 紅」，**不能**當成 0 份。
- 負對照：sparse checkout 照現在的清單 → 測試紅。

### N-7　MINOR　implementation detail——T-CI7 的負對照仍然分辨不出差別（K-7 沒有真正修掉）

**情境**
- 「build 成功、`SBOM` 失敗」的 run，整體結論是 failure，所以根本不在 `runs?status=success` 的清單裡（`check-firmware-ci.py:98`）。
- 因此，用前綴比對還是用完整名稱，印出來的訊息都一樣，都是 `:118` 的「Actions 被停」。
- 真正要改的是兩件事：列出 run 的方式（要能看到結論為 failure 的 run，再逐一看裡面的 job），以及 FAIL 的訊息。
- §2a、C9 只寫了「改成比對完整名稱」，這只是整理。

**會抓到它的測試**
- T-CI7 照 K-7 改寫：假 API 回一個 failure 的 run，裡面 `Build … / Build …` 成功、`Build … / SBOM …` 失敗 → FAIL，而且訊息要提到 SBOM。
- 負對照：舊的 `main()`（只列成功的 run、舊的訊息）→ 印出「Actions 被停」。

### N-8　MINOR　design（基準文件 3b、階梯圖 3a）——L9 還留著 OTS；有些跨邊界的箭頭沒有邊界編號；也沒有畫 S-h

**證據**
- `108-ladders.mmd:42`（`L9: field / ots records`）、`:46`（`field/, ots/`）、`:50`（`under field/ or ots/`），與 v7 的範圍（§3.7、§15）互相矛盾。
- `S->>R`、`W->>DB` 兩支箭頭沒有標 F-108b、F-108c，也沒有標 B14 的編號。
- 「惡意但格式正確的資料庫 → grype → token」這個情況（N-2）沒有畫。

**修法**
- 刪掉 `ots`；箭頭補上邊界或流的編號；L9 加一個 S-h 的情況。

### N-9　MINOR　design（§14 交擁有者的事項不完整）——退回 feed pin 與 R-e 這兩個交互

1. **退回 feed pin**
   - §4 寫了「pin 退回 ② 之前 → `SBOM` job 紅；只能退回 ② 之後的版本」：產生器是從 pin 取得的，RS-R18 也要求 tools 的版本等於 R8 的 pin。
   - 這表示 ③ 合併之後，如果 Batman 出了回歸、需要緊急發一版退回到 ② 之前的 feed，必須連 ③ 一起 revert。
   - 這是現場真的可能發生的事（緊急退版），應該列進 §14，讓擁有者知道。
2. **R-e**
   - §6c 與 C8 寫「gate 紅，但擋不住合併」，前提是 firmware main 沒有必要檢查。
   - 但 TM §10-20 的 R-e（三個 repo 的 branch protection 由擁有者設定）一旦設成必要檢查，`SBOM` 一紅，所有 firmware PR 都會被擋住，包括另一軌的 pin PR。
   - §6c 應該加一列，寫明這個前提。

### N-10　MINOR　design（信任：拿著 id-token 的 job 執行的是什麼程式）——attest job 的檢查腳本從哪裡來，沒有寫

**情境**
- attest job 有 `id-token: write`、`attestations: write`。它要執行 `scripts/check-release-attest-inputs.sh`，但今天這個 job 沒有 checkout（`release-build.yml:44-57`）。
- 設計沒有寫這個腳本從哪裡取得，也沒有寫它和兩次下載的先後順序。
- 如果實作時從 feed、從產物或從 `out/` 執行，被攻破的 `SBOM` job 就能把自己上傳的檔變成「檢查程式」，`sums` 也就形同虛設。
- ⚠️ 就算從 checkout 執行，安全也依賴 download-artifact 會擋路徑穿越。

**修法**
- 寫明：在任何下載之前，用釘住的 `actions/checkout` 取得**同一個 commit**；腳本以 checkout 裡的絕對路徑執行；`out/`、`sbom/` 都是新建的空資料夾。
- RS-L1 加一條：腳本的路徑不能在 `out/`、`sbom/` 底下。負對照：改成 `bash out/…` → lint 照樣通過。

### N-11　MINOR　implementation detail（每一項都附上會抓到它的測試）

1. **RS-R18-json**：補一個「位數極長的數字」的例子。Python 3.11 以前，解析很長的數字字串要花平方級的時間，會讓簽章電腦卡住；3.11 起有 4300 位數的上限。要寫明 Python 版本下限，或者限制數字的長度。負對照：拿掉限制 → 測試逾時。
2. **`sbom-record`**：標準庫的 `tarfile` 會先把 pax 標頭整個讀進記憶體，才交給呼叫端，所以「pax ≤ 64 KB」與「解壓後 ≤ 2 GB」都要自己做：用串流模式加上計算讀取量的包裝，或在 `tarfile` 之前先掃標頭。T-REC5 要分別涵蓋 pax 過大與 gzip bomb，各自附負對照。
3. **T-CI11 的負對照**：只有當 `SBOM` job 的上傳步驟名稱是 `      - name: Upload …`（6 個空格），才會生效（`test-release-key-gate.sh:79-80`）。要寫明步驟名稱，或改用別的負對照。
4. **T-BB3 的負對照**：「把新步驟插到 `--extract` 與 key gate 之間 → 結構測試紅」分辨不出差別。兩支結構測試都只比行號的先後（`test-release-key-gate.sh:78`、`test-prov-test-gate.sh:235-236`），中間插進一行不會讓它們紅。改成「把 key gate 那行移到 `--extract` 之前 → 紅」，或者在測試裡加「兩行之間不能有新的步驟」。

---

## 2. 依信任邊界攻擊（brief 的重點）

| 攻擊者／手法 | 結果 | 依據 |
|---|---|---|
| 被攻破的 `SBOM` job 覆蓋 `firmware-*` | 擋住：`sums` | P2、P3 ✅ |
| 改 build job 的 outputs | 拿不到：outputs 只有 build job 自己的 runner 寫得到；`SBOM` job 在 build 之後才跑（`needs: build`） | P3；⚠️ 沒有實際嘗試去寫 |
| 在 attest 之後再覆蓋 | 不可能：attest 的 `needs: build` 涵蓋整個被呼叫的 workflow，含 `SBOM` job | `release-build.yml:38` |
| 透過 cache 擋過 `sums`、或進入 `rel` | 擋住：`rel` 不還原 cache | `build-firmware.yml:84` |
| 透過 cache 植入 fast-build → 現場 | **沒寫**（N-4，既有的路，多了一個寫入者） | `fast-build.yml:75-83` |
| 用產生器的 fetch 換掉產生器 | 只能讓 SBOM 說謊，屬 R-a；tools 版本是 SBOM 自己宣稱的，RS-R18 對它只是一致性檢查 | §3.5 |
| 換掉 attest 的檢查腳本 | 取決於腳本從哪裡來（N-10） | `release-build.yml:44-57` |
| 簽章電腦：在驗證之後換檔 | 擋住：bytes 只讀一次，`c.sha` 由同一份 bytes 算出，R6 綁到 attestation | `release_sign.py:229-234,357-358`；RS-R18-bytes |
| 簽章電腦：惡意的 JSON | 有上限的嚴格解析；位數極長的數字見 N-11.1 | §3.5 |
| `sbom-record`：惡意的 tar | 有上限、只串流、檢查成員；pax 與 gzip bomb 的實作見 N-11.2 | §3.6 |
| `sbom-record`：雜湊正確、版本寫錯的 SBOM | **紀錄寫在錯的版本下**（N-5） | §3.6 |
| 「擁有者自述」的現場紀錄誤導擁有者 | 標籤照實；但摘要只列版本（N-5） | §3.6 |
| `releases/` 的標籤誤導擁有者 | **會**（N-1） | `release_sign.py:729-743` |
| 報告：S-g 接到 S-h | 寫法不完整（N-2）；canary 過度宣稱（N-3） | §11 |

## 3. STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| 同一個 CI run 裡的各個 job（設計說不算邊界；以被攻破的 job 來攻） | — | 覆蓋產物：`sums` ✅；改 outputs：不可行 ⚠️；寫 cache：N-4；檢查腳本的來源：N-10 | run 的紀錄 | 公開 repo 的產物 5 天內看得到（O1，已知） | `SBOM` 失敗 → gate 紅；設了 R-e 之後會擋住合併（N-9） | 沒有 secret、沒有 id-token；RS-L1 |
| B14 上游 F-108a（attest → 擁有者） | R2–R6 | `sums` 加 RS-R18；整個 run 說謊 = R-a | 來源證明 | — | 過期 → rc 2 | — |
| F-108a′（簽章電腦上的 RS-R18） | — | 嚴格 JSON；bytes 只讀一次 ✅ | 拒簽訊息 | — | 位數極長的數字（N-11.1） | 只用 Python 標準庫 |
| F-108b（不受信任的更新包與 SBOM → `sbom-record` → Batman-P） | 不宣稱出處 ✅；版本的來源沒寫（N-5） | 上限、串流、resolve ✅ | git | — | 上限（N-11.2） | 擁有者身分，不呼叫 `gh` ✅ |
| `record()` → `releases/` → 報告（屬 F-108b、c） | **標籤沒有核對（N-1）** | 擁有者手動編輯、#405 中斷後的整理（N-1） | jsonl | — | — | — |
| F-108c（grype 資料庫 → Batman-P 的 runner） | 沒有簽章（S-g） | canary 過度宣稱（N-3） | workflow 紀錄 | S-h；經 S-g 的路徑與拆 job 的做法沒寫（N-2） | 拿不到資料庫 → 紅 ✅ | `contents: read`；可以縮成 `{}`（N-2） |
| B8、B9、B15、F14（節點那一側） | 不改 | 不改 | 不改 | 不改 | 不改 | 不改 |

## 4. R-n 對照（威脅模型 §9、§10）

| 項目 | 本設計 | 判定 |
|---|---|---|
| R39（客戶如何驗證） | §12 加上 SBOM 的說明 | 維持、加強 |
| R24（一種憑證只做一件事） | `SBOM` job 沒有 id-token；`sbom-record` 已不用 `gh` | 維持（比 v6 好） |
| R79（開發用的信任不進客戶版本） | T-S1 的假私鑰只在 fixture | 維持 |
| R100 的精神（缺、壞 → 拒） | 產生器、`sums`、RS-R18、`sbom-record` 都是 fail-closed；報告讀不到 jsonl 時沒寫（N-6） | 維持，有缺口 |
| R41（不依賴沒有認證的時鐘） | 資料庫年齡由資料庫自己宣稱，但只用在報告（D3），不做安全決策 | 不違反 |
| R77、R82、R115、F14 | 節點與更新包都不改 | 不變 |
| §10-20 R-a | 範圍包含 SBOM 的元件清單與新的 apt 套件；fast-build 的 cache 這條路要寫明（N-4） | 維持，要補寫 |
| §10-20 R-d（簽章電腦） | 只多了有上限的 JSON 解析 | 不變（N-11.1 是實作細節） |
| §10-20 R-e（branch protection） | 和 `SBOM` gate 有交互（N-9） | 要寫明 |
| S-g | 寫法過度宣稱（N-3） | 要改 |
| S-h | 寫法不完整（N-2） | 要改 |
| S-d | → #73 | 正確 |

## 5. 其他查過、沒有問題的

- **Prior art 與現成平台**：in-toto CycloneDX predicate、SLSA、grype；沒有遇到專利；平台表都有寫出「它缺什麼」。不算發現。
- **節點狀態圖**：§6d「不新增狀態、不改節點程式」，對照 `build-ab-payload.sh`、`release_sign.py` 屬實。F1–F6、S-slot、S-ota 都不適用。
- **選 A 之後，v7 有沒有讓 #405 變差**：
  - `record()` 只多寫一個檔，寫在 jsonl 之前；
  - 報告只算 jsonl 有的版本，所以中斷時寫了一半的 `rd` 不會被計入；
  - T-RS-old 對照的是 405 分支 `Ctx` 的 `FILES` 迴圈（`:230`），收到多的檔會忽略。
  - 結論：沒有變差。
- **生命週期**：首次、啟動、clean stop（不適用，有理由）、重跑、第 N 次 attempt（T-CI12 照 GitHub 的行為）、升級、降版三列、當機、斷電、依賴不回應、產生器壞掉、平台，都有。缺的只有「退回 feed pin」要交給擁有者決定（N-9）。
- **rootfs 完整性規則 4 的允許清單**：v1、v2 的實測是 4554 個檔中，不屬於任何套件的只有兩個戳記檔。firmware `files/` 底下的覆蓋檔是取代既有套件的檔，所以不會觸發 rc 1。T-G1 在真實 CI 上會再確認一次。
- **讀者**：`readers.sh` 可重現；K1–K7 的種類加上已知缺口都有交代。
- **停止規則**：「CVE 報告」這個機制，第六輪（K-4、L F-3）與本輪（N-1）都有 design MAJOR，目前是兩輪。如果第八輪這個機制還有 design MAJOR，就到了第三輪，要停下來交擁有者。N-1 的修法只有一個比對加一個測試，不需要新機制。

## 6. 判定

**APPROVE-WITH-CHANGES**

- 結構成立：`sums` 加 RS-R18 加只讀 JSON 的簽章電腦，這條信任鏈經 P1–P3 與原始碼核對都站得住；選 A 之後 `sbom-record` 不碰網路，攻擊面確實變小了。
- 有一個 **design** MAJOR（N-1）。依規則，修正之後要再審一次全文。修法是局部的：報告比對 jsonl 記載的雜湊，再加一個測試。
- design 類的 MINOR（N-2、N-3、N-4、N-5、N-8、N-9、N-10）要在同一版修掉。其中 N-2、N-3 改了殘餘的文字，擁有者要依改正後的文字重新確認 S-g、S-h。
- implementation detail（N-6、N-7、N-11）可以在凍結之後，連同各自的測試，放進實作 PR 的清單。
