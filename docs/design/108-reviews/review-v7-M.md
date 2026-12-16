# #108 SBOM 設計 v7 審查（審查者 M）

2026-12-14。審的是 `Batman-108/docs/design/108-sbom-design-v7.md` 全文；依 `brief-v7.md`、擁有者全域規則〈Design review〉、`Batman-app/docs/design/REVIEW.md`。範圍照擁有者的選項 A（燒卡、OTS 映像、簽章中斷的保護都在 #405，不在本審查）。全程唯讀：只用 `git show` / `git grep` 讀 `C:/src/v203/Batman`（`origin/main`、`origin/test/405-release-sign`）、`C:/src/v203/firmware`（`origin/main`、`origin/test/405-release-build`），以及設計目錄內的檔案；沒有 ssh、沒有網路、沒有跑 workflow。除本檔外沒有寫任何東西。

## 0. 查證了什麼（證據）

| 設計的說法 | 結果 | 證據 |
|---|---|---|
| `FILES` 在 `release_sign.py:60` | ✅ | `FILES = ("payload.tar.gz", "boot.img", "boot.sig", "root.squashfs", "kernel.config")` |
| `record()` 在 `:725-750` | ✅ | 但見 M-1：`:740-741` 對 `c.att` 的**每一個**檔寫 `attestation-<f>.json`；`:731-733` 的 `entry["sha256"] = c.sha` |
| `Ctx` 讀全部 `FILES` 算雜湊 | ✅ | `:229-233` `self.sha[f] = sha256f(p)`（獨立讀檔，見 m-6） |
| `build-firmware.yml:84` rel 不還原 cache | ✅ | `if: ${{ !inputs.checks_only && !inputs.release }}` |
| `:171` release-lint、`:359` 保留 5 天 | ✅ | 同檔（405 分支） |
| `test-release-key-gate.sh:79-80` 讀全文、要求 gate 在第一個 `- name: Upload` 之前 | ⚠️ 行號不對 | 405 分支上是 `:81-82`（`:79-80` 是 `build-board.sh` 那一條）。內容正確 |
| `check-firmware-ci.py:31,91,98` | ✅ | `:91` `startswith(BUILD_JOB)`；`:98` `runs?status=success` |
| `test-firmware-ci-watch.py:46-47,73` | ✅ | `:73` 的環境變數 `FW_BUILD_JOB="Build ekh-bcm2711"`（短名，見 m-1） |
| `build-release.yml:196` `pattern: firmware-*`；#405 分支沒有 `pattern:` | ✅ | readers.txt K5 兩段輸出 |
| `repro-108.yml` 兩次呼叫不會撞產物名 | ✅ | `:13-29`：一次 `ekh-bcm2711`、一次 `ekh-bcm2710`，`sbom-ekh-bcm2711` 只會出現一次 |
| release-build 的 attest `needs: build`（整個被呼叫 workflow） | ✅ | `release-build.yml:37-38` |
| firmware main 沒有必要檢查 | ✅（審查 K 的 `gh api` 輸出） | `review-v6-K.md:23`；但 v7 §5 沒有引用（m-7） |
| §3.3 第 4 條的允許清單在真的 rootfs 上成立 | ✅（審查 E 的 WSL 實測） | `review-v3-E.md:29`：只多出兩個戳記檔與 `.prerm-pkg`。我另外看了 firmware 的 `files/` 疊加層（`files/etc/rc.button/reset` 等 7 個），E 的實測顯示它們都落在某個 `.list` 裡；v7 §5 沒有引用（m-7） |
| L9 只寫 `field/` | ❌ | `108-ladders.mmd` L9 仍有 `ots/` 兩處（m-3） |

## 1. 發現

### M-1　MAJOR　design（介面／契約）— `record()` 不是「只多寫一個檔」：還多寫一份 attestation，並改了紀錄行的格式；讀者沒有列，`readers.sh` 也沒有這一類

- **情境**：② 把 `sbom.cdx.json` 加進 `FILES`。`r2_r6_attestations` 對 `FILES` 每個檔做 `gh attestation verify`，結果放進 `c.att[f]`（`release_sign.py:362-388`）；`record()` 的迴圈 `for f, a in c.att.items(): (rd / ("attestation-%s.json" % f)).write_text(...)`（`:740-741`）因此會多寫 **`attestation-sbom.cdx.json.json`**。另外 `entry["sha256"] = c.sha`（`:731`）會多一個鍵，這一行同時寫進 `record.json`、`sign-records.jsonl`、以及簽章電腦上的 `sign.log`（`:739, 742-748`）。
- v7 三處都說「只多寫一個檔，其他都不動」（§0 K-2 列、§3.5-3、§6c 最後一列）。#405 要依 `record()` 實際寫的檔設計簽章中斷的保護（§6c 寫「由 #405 決定」），給 #405 的介面描述是錯的。
- **讀者沒有列**（全域規則第 2 項：改了既有介面的格式，要列出每個既有讀者與它怎麼處理新格式）：
  - `r1_start`（新版與**舊版**，降版時）比對 `sign.log` 最後一行與 `sign-records.jsonl` 最後一行（`:319-321`，字串比對，兩邊同時改，所以沒事），並讀 `last["version"]、["fw"]、["feed"]`；
  - RS 的 G3、G4（`release-sign-405.sh:115-118`：G4 只檢查列出的檔存在，不檢查完整集合）；
  - `cve-report` 讀 `sign-records.jsonl`（新讀者，T-CVE5）；
  - #405 的中斷保護（未來的讀者）；
  - Batman-P checkout 裡人工讀的部分（已知缺口）。
- **`readers.sh` 缺一類**：K1–K7 都是針對 workflow 與 CI 的。「已存紀錄的讀者」（`record()` 寫出的檔與 JSONL 行裡的欄位）沒有任何搜尋：腳本裡沒有 `sign-records`、`record.json`、`attestation-`、`releases/` 的 grep。我手動跑了（`git grep -e sign-records -e record.json -e 'attestation-%s' -e 'releases/' ...`），結果只有上面列的那幾處，沒有新的壞讀者；但這是手動的，不在 `108-readers.txt` 裡。
- **修法**（結構不變）：
  1. §3.5-3、§0、§6c 照實寫：多兩個檔（`sbom.cdx.json`、`attestation-sbom.cdx.json.json`），`sha256` 多一個鍵（`record.json`、`sign-records.jsonl`、`sign.log`），並把這件事寫給 #405；
  2. §2a 加一列「`record()` 的輸出」，列出上面的讀者與各自的處理；
  3. `readers.sh` 加 **K8「已存紀錄的讀者」**：`git grep -e sign-records -e 'record\.json' -e 'attestation-' -e 'releases/' -e '\["sha256"\]'`，在兩個 Batman ref 上跑；
  4. §13 加 **RS-REC2**：`releases/<v>/` 的檔案集合**恰好**等於清單（7 個 + SBOM 與它的 attestation），而且 `record.json` 的 `sha256` 恰好六個鍵；負對照：從 `record()` 拿掉 SBOM 那一行 → 集合少一個 → 紅。再加 **T-RS-old2**：#405 版 `release_sign` 讀到前一筆是六鍵紀錄 → R1 照常通過（降版路徑）；負對照不適用（記錄的是舊版行為），理由照 T-RS-old 的寫法。

### M-2　MAJOR　design（安全；殘餘的描述不完整）— S-h 漏了最實際的路徑：不可信的 grype 資料庫，在一個拿得到 Batman-P token 的 job 裡被解析

- **情境**：§11「遠端攻擊者：他能碰到的上游，是 grype 的資料庫伺服器（S-g）」，S-g 只寫了「少列一些 CVE」。S-h 的緩解寫的是「只跑釘住、驗過 SHA-256 的 grype，不跑其他第三方 action」。但同一個 job 在拿著 `contents: read` token（可讀整個私有 Batman-P）的情況下，下載一份**沒有簽章**的資料庫（A11）並交給 grype 解析。能控制那台伺服器或傳輸路徑的人（S-g 已承認這個 actor 存在），只要 grype 或它的 SQLite 讀取有一個可利用的解析錯誤，就能在 runner 上執行程式，然後照 S-h 自己的說法讀到 token（同一 runner 上的程式讀 `Runner.Worker` 記憶體取秘密，就是 2025 年 tj-actions/changed-files 事件 CVE-2025-30066 的手法）。所以 S-h 的緩解（「不跑其他第三方 action」）擋不到這條路；擁有者在 §14-3 被要求接受的殘餘，描述比實際窄。
- **證據**：v7 §3.6（同一個 job：sparse checkout + 下載資料庫 + 跑 grype）；A11（資料庫沒有簽章）；§11 actor 段。
- **Prior art**：GitHub 的 Actions 安全強化指南——每個 job 只給需要的權限、處理不可信輸入的步驟不要和握有 token 的步驟放在同一個 job。https://docs.github.com/en/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions
- **修法**（二擇一，交擁有者）：
  - **A（建議，小改）**：拆成兩個 job。`collect`（`contents: read`）：sparse checkout，挑出要算的 SBOM（jsonl 條件），以產物交出；`scan`（`permissions: {}`）：下載產物、抓資料庫、跑 grype、寫摘要。資料庫只碰得到沒有 repo 權限的 job。要一個像 P6 的實測（P7）：`permissions: {}` 的 job 能不能下載同一個 run 的產物——在改設計前先跑。T-CVE6：`scan` job 的權限是空的（lint 或 workflow 結構測試）；負對照：把 `scan` 改回 `contents: read` → 紅。
  - **B**：不拆，S-h 照實改寫成「控制資料庫伺服器或傳輸路徑的人，加上 grype 的一個解析錯誤，可以讀整個 Batman-P」，§11 遠端攻擊者那段也一起改，再請擁有者確認。

### m-1　MINOR　design（介面 K3／K6；負對照）— `check-firmware-ci.py` 真正要改的是「怎麼讀失敗的 run」，不是名字比對；T-CI7 的負對照仍然驗不到東西（第三輪）

- **證據**：`check-firmware-ci.py:98` 只列 `status=success` 的 run。「build 綠、SBOM 紅」的 run 結論是 failure，**根本不會進入清單**；成功的 run 裡 SBOM 一定也成功（`needs: build`），所以前綴比對與完整比對在每一個走得到的狀態下結果都一樣。v7 T-CI7 的負對照是「改回前綴比對 → 訊息變成『Actions 被停』」：在 T-CI7 自己構造的 run 上，前綴或完整比對都不影響結果，負對照不會翻。J-6（第五輪）與 K-7（第六輪）已經指出同一件事。
- **還沒寫的契約**（C9 只寫「完整名稱；找不到 → 回報 build 沒過」）：要印出「SBOM 失敗」，腳本必須**另外**查非成功的 run（例如 `runs?status=failure` 或不帶 status，再讀 jobs）。這個新查詢要寫明：exit code（仍是 1？）、這種 run 算不算「pin 有被建置過」、查詢失敗時（Unreadable）怎麼辦。
- **另外兩個讀者**：若改成完全相等，`BUILD_JOB` 的預設值（`:31`）、測試的環境變數（`test-firmware-ci-watch.py:73`，現在是短名，改了以後「covered」那一例會變 FAIL）、`firmware-ci-watch.yml:10-11` 的註解都要一起改。
- **修法**：C9 寫出新的查詢與判定；T-CI7 的負對照改成「拿掉查失敗 run 的那段 → 印出舊的『GitHub may have stopped the fork's Actions』」；名字比對的改動照實標成「整理」，或乾脆不改。

### m-2　MINOR　design（契約）— `go-version-m.txt`（build job → `SBOM` job）是沒有契約的介面

- L8 寫 `BJ->>SJ: artifacts (root.squashfs, boot.img, go-version-m.txt)`，§3.4 寫「在 `rm -rf witness-root` 之前先產生」，但 §2a 與 §6a 都沒有這一列：放在哪個產物（如果在 `artifacts/<board>/`，它會進 `firmware-ekh-bcm2711`，所有 PR 的產物都有它，attest 的 `out/` 也有）、格式（用 runner 的 apt `go` 還是樹裡的 Go 跑 `go version -m`）、缺或壞時 `SBOM` job 怎麼做（應該是 rc 2、紅）。§3.1 命令列的 `[--go-list]` 沒有參數，和這個檔的關係也沒寫。
- **修法**：§6a 加 C11，T-CI2 加一例「`go-version-m.txt` 缺或空 → 紅」，負對照：把缺檔當成空集合 → 綠。

### m-3　MINOR　design（基準文件矛盾；邊界編號）— L9 仍寫 `ots/`；新邊界沒有編號

- `108-ladders.mmd` L9：`write ... under field/ or ots/`、participant `field/, ots/`。v7 §3.6 只有 `field/`（OTS 已移到 #405）。
- F-108c（網際網路上的資料庫伺服器 → 私有 repo 的 workflow）與 F-108b（不可信的更新包 → 擁有者電腦）都不是 B14（「發版管線 ↔ 節點」）。全域規則 3a 要每一支跨信任邊界的箭頭帶威脅模型的邊界編號。
- **修法**：L9 刪 `ots/`；在 `255-threat-model.md` §2 加一個邊界（例如 B17「外部漏洞資料庫 ↔ 私有 repo 的 CI」），或寫明歸在哪個既有邊界；F-108b 同理。

### m-4　MINOR　design（契約 C7）— 報告讀到壞掉的紀錄時怎麼做，沒寫

- C7 的「缺、舊、壞」欄是「—」。`field/` 與 `releases/` 都在擁有者可以手改的 git repo 裡；`record.json` 缺了、`sbom.cdx.json` 被截斷（見 m-8）、`provenance` 欄位不是預期值時，報告是紅、略過、還是照算？
- **修法**：寫成 fail-closed（那一份算「壞」，整個報告紅並列出路徑）；T-CVE7：放一份截斷的 SBOM → 紅；負對照：改成略過 → 綠。

### m-5　MINOR　design（擁有權／資源）— 報告本身與 Batman-P 的報告設定檔沒有擁有者

- §6 沒有 `cve-report.yml`、canary SBOM、grype 設定檔（Batman-P 裡）的寫入者，也沒有「報告」這個資源。workflow 只有 `contents: read`，寫不回 Batman-P，所以報告只能是 run 的摘要或產物——O4「報告放在 Batman-P」實際上是「放在 Batman-P 的 Actions 紀錄」，保留期限依 GitHub 設定。請寫明，並交擁有者確認這符合 O4。
- 同一個 workflow 用的 `actions/checkout`（以及若採 M-2 A，`upload/download-artifact`）要釘 40 hex；RS-L1 不涵蓋 Batman-P，寫明誰檢查。

### m-6　MINOR　implementation detail — `Ctx` 留下的 SBOM bytes 必須就是算雜湊的那份

- `Ctx` 目前用 `sha256f(p)` 另外讀檔算雜湊（`:229-233`）。v7 說「讀檔、算雜湊的時候，把 bytes 留在記憶體」；若實作成「算一次雜湊、再讀一次 bytes」，兩次讀之間換檔，R6 驗的是 A、RS-R18 解析與 `record()` 寫的是 B（本機無特權程序這個 actor）。
- **修法**：SBOM 只讀一次，`c.sha["sbom.cdx.json"] = sha256(bytes)`；RS-R18-bytes 加一例「在算雜湊之後、讀 bytes 之前換檔」（以 monkeypatch 注入）；負對照：改成兩次讀 → 被簽、寫進去的是換過的檔。

### m-7　MINOR　design（假設的證據；功能 × 功能）— §5 少了兩條已驗證的證據，也少了「R-e 分支保護」這一列

- §5 沒有引用：firmware main 沒有必要檢查（K 的 `gh api` 輸出）；§3.3 第 4 條的允許清單在真的 rootfs 上成立（E 的 WSL 實測）。兩者都已驗證，只是沒寫進證據表。另外 `unsquashfs ≥ 4.6` 依賴 `runs-on: ubuntu-24.04`（24.04 是 4.6.1），`SBOM` job 的 `runs-on` 要釘，不能用 `ubuntu-latest`。
- **§6c 少一列**：威脅模型 §10-20 的 **R-e**（三個 repo 都設分支保護、綁管理員，擁有者待設）是已排定的工作。設下去而且把 Pi 4 的 PR gate 列為必要檢查時，產生器一壞（例如新套件觸發 §3.3 第 4 條），所有 Pi 4 的 firmware PR——包括 #255 軌的 pin PR——都合不了，直到 Batman 修好、pin 跟上。這不一定是壞事，但要寫明，交擁有者在設 R-e 時決定。

### m-8　MINOR　implementation detail — `sbom-record` 中斷時留下半個資料夾，可能被 commit

- §9：「中斷時可能只寫了一半的資料夾；下一次因為已存在而被拒，要人刪掉。」擁有者若沒注意就 `git add field/`，報告會掃到截斷的 SBOM 或沒有 `record.json` 的紀錄。
- **修法**：寫到 `field/.tmp-<random>/`，兩個檔寫完並 `fsync` 後 `rename` 成最終名稱（同一檔案系統上是原子的）；開始時發現 `.tmp-*` 就報告並拒絕。T-REC6：在兩次寫入之間送 SIGTERM → `field/` 底下沒有最終名稱的資料夾；負對照：直接寫最終路徑 → 留下半個資料夾。

### m-9　MINOR　design（首次執行這條生命週期路徑的測試）— 真正的 attest 接線在第一次正式發版之前沒有跑過

- §4「首次：第一次 `rel`」的測試是 RS-R18-ok（RS fixture）。T-CI8 只讓 release-build 在分支上走到 ref-check 失敗。所以 attest job 的實際接線——`needs.build.outputs.sums` 經 `env:` 給腳本、下載 `sbom-ekh-bcm2711` 到 `sbom/`、改名、六個 subject、上傳清單與 `SHA256SUMS.release` 包含 SBOM——要到 ③ 合併後第一次正式發版才第一次執行。這條路是 fail-closed（出錯只會停下），但代價是一次約 4 小時的 `rel` 建置。T-CI9/T-CI10 只測腳本本身；RS-L1 是靜態檢查，而且要到 ⑥ 才合併。
- **修法**：加 P7（照 P1–P6 的做法，在拋棄式分支上跑）：一個假的 build job（小檔、`sums` 經 `workflow_call.outputs` 傳出）加上**原封不動**的 attest 步驟。驗證六個 subject 都有 attestation、上傳的 `release-*` 有六個檔加 `SHA256SUMS.release`、少一行 `sums` 時停下。負對照：把 `env: SUMS` 那一行拿掉 → 腳本停在「sums 是空的」。

### m-10　MINOR　design（擁有者決定 O1）— CI 上的 SBOM 是公開的，§14 沒說

- O1「SBOM 不公開」。firmware 是公開 repo，每個 Pi 4 PR 建置與每次 release-build 的 `sbom-ekh-bcm2711`、`release-ekh-bcm2711`（含 SBOM）在 5 天內，任何登入的 GitHub 使用者都能下載。§6f 的 I 欄有寫，但 §14 沒有交給擁有者。它沒有多洩漏什麼（rootfs 本身在同一個產物裡），但這和 O1 字面上不一致，要由擁有者確認「O1 指的是 Batman-P 的副本與報告」。

### m-11　MINOR　implementation detail — 幾個負對照與測試列的細節

- **T-CI11**：負對照「把 `SBOM` job 移到 build job 之前 → 結構測試紅」，只有在 `SBOM` job 的上傳步驟名稱以 `Upload` 開頭、縮排 6 格時才成立（`test-release-key-gate.sh:82` 的 `grep -n '^      - name: Upload'`）。要寫明那一步的名稱；並更正行號 `:79-80` → `:81-82`。
- **T-CI12 / §0 K-10**：「重跑失敗的 job」時，成功的 build job 不會重跑，`sums` 與 `firmware-ekh-bcm2711` 都是第 1 次 attempt 的，所以「`sums` 是新 attempt 的值」不對。安全性不受影響（attest 照樣比對，不符就停）。改寫敘述，並在 T-CI12 記下實際拿到的是哪一次 attempt 的值。
- **T-G1**：負對照「沒有產生器 → 紅」證明不了「列得完整」。改成：在真的 rootfs 的副本裡加一個不屬於任何套件的檔 → rc 1。
- **T-RS0**：「回到 5 個 → R2 rc 2」：缺檔是 `Ctx` 的 `Nothing`（rc 2），不是 R2。改字。
- **§13 少的列**：
  - `sbom-record` 的 JSON 規則「同 RS-R18」沒有測試；T-REC7 照 RS-R18-json 逐項做；
  - `cve-report.yml` 的 `contents: read`、`persist-credentials: false`、逾時沒有測試；結構測試即可；
  - 上傳清單與 `SHA256SUMS.release` 包含 SBOM：RS-L1 只檢查六個 subject，要加進 RS-L1 或 m-9 的 P7。

## 2. 讀者的種類（brief 指定的重點）

對 v7 改到的每個介面，看 K1–K7 有沒有漏掉的種類：

| 介面 | K1–K7 的涵蓋 | 漏掉的種類 |
|---|---|---|
| `build-firmware.yml` 新 job 與 `sums` output | K1、K2、K3、K4、K5、K6、K7 都有搜，結果與 §2a 一致 | 沒有漏。`workflow_call.outputs` 的新讀者只有 attest，已列 |
| 發版的檔案清單（5→6） | K1（`FILES`、`kernel.config`） | 「數量」讀者（`== 5`、`len(...)`）沒有種類；我另外 grep 了「five / 5」，只有註解與 G6 的 `n = 5`（T-RS0 已涵蓋）。建議把 G6 這種寫死的數字列為 K1 的一部分 |
| `record()` 多寫的檔 | **沒有** | **K8 已存紀錄的讀者**（M-1） |
| `check-firmware-ci.py` | K3、K6 | 沒有漏；但讀者的**新行為**沒有設計（m-1） |
| `sbom-record` 的輸出 `field/` | 已知缺口（Batman-P） | 報告是唯一的讀者，已列；契約不完整（m-4） |
| Batman-P 報告 | 已知缺口 | 人工核對；寫明誰檢查 Batman-P 的 workflow 釘選（m-5） |
| `go-version-m.txt` | 沒有被當成介面 | m-2 |

## 3. 生命週期逐條（規則第 3 項）

| 路徑 | v7 | 我的判斷 |
|---|---|---|
| 首次（第一次 `rel`） | RS-R18-ok | ⚠️ CI 那一半沒有測試（m-9） |
| 首次（本機、報告） | T-BB1、T-CVE4 | ✅ |
| 啟動（每個呼叫端） | T-CI8 | ✅；repro-108 不會撞名（已查） |
| 停止 | 不適用，有理由 | ✅ |
| 重跑、第 N 次 attempt | RS-R18-rootfs、T-CI12 | ⚠️ 敘述不對（m-11），安全性成立 |
| 升級、OTA | 不適用：SBOM 不進更新包 | ✅ |
| 降版（舊版 release-sign、5 個檔、pin 退回） | T-RS-old、RS-R18-missing、T-CI8 | ⚠️ 舊版讀新格式紀錄沒有測（M-1）；pin 退回到 ② 之前就不能發緊急的回退版，這點要寫進 §14（併入 m-7） |
| 當機、斷電 | T-G7 | ⚠️ `sbom-record` 的半個資料夾（m-8） |
| 依賴不回應 | T-CVE2、逾時 | ✅ |
| 依賴活著但壞掉（產生器） | T-CI7 | ⚠️ 負對照（m-1） |
| 平台 | T-BB1 | ✅；`runs-on` 要釘（m-7） |
| 節點狀態圖 | §6d：全部不適用 | ✅：節點程式不改，SBOM 不進更新包，所以沒有新增的停留狀態 |

## 4. STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B14 上游 F-108a：build → `SBOM` job → attest → 擁有者 | R2–R6 綁定 run、commit、workflow ✅ | 覆蓋產物 → `sums`（P2、P3）✅；`SBOM` job 先搶註 `release-ekh-bcm2711` 這個名字 → attest 上傳失敗（D），擁有者若下載到搶註的那份，R2 找不到 attestation 而拒簽 ✅；元件清單說謊 → R-a | attestation、run 紀錄 ✅ | 公開 repo 的產物 5 天內可下載（m-10） | `SBOM` 失敗 → 出不了版、gate 紅 | `contents: read`、沒有 secret、沒有 `id-token` ✅；cache 可寫，但 rel 不還原，而且同一個 key 已經由 build job 存過，不能覆蓋 ✅ |
| F-108a′：簽章電腦上的 RS-R18 | 由 R6 綁定 ✅ | 嚴格 JSON、上限 ✅；讀檔與算雜湊之間換檔（m-6） | 拒簽訊息 | — | 16 MB、深度 64 ✅ | 只用 Python 的 json ✅ |
| `record()` → Batman-P | — | 格式改變沒有列（M-1） | jsonl、log 兩份 ✅ | 私有 | — | — |
| F-108b：不可信的更新包 → `sbom-record` → `field/` | 標成「擁有者自述」✅ | tar 上限、串流、白名單加 resolve ✅；半個資料夾（m-8） | git | — | 上限 ✅ | 擁有者身分、不解開、不呼叫 `gh` ✅ |
| F-108c：漏洞資料庫 → Batman-P workflow（**沒有邊界編號**，m-3） | 沒有簽章（S-g） | 少列 CVE（S-g）；**解析錯誤 → 在握有 token 的 job 裡執行程式（M-2）** | run 紀錄 | token → 整個 Batman-P（S-h，描述不完整：M-2） | 拿不到 → 紅 ✅ | grype 被利用 → token（M-2） |
| B8、B9、B15 | 不改 ✅ | | | | | |

## 5. R-n 對照（威脅模型 §9、§10）

| R-n／殘餘 | v7 的影響 | 判斷 |
|---|---|---|
| R39（客戶能驗證自己跑的是什麼） | 加強：可以向我們索取 SBOM，自己比對雜湊；TM-R39 加一句 | 維持／加強 ✅ |
| R24（不同用途的憑證不能互用） | 沒有新的憑證 | 維持 ✅ |
| R115、R77、R82（F14 更新） | SBOM 不進更新包，節點不改 | 維持 ✅ |
| §10-7（發版簽章者被信任） | 不變 | 維持 ✅ |
| §10-20 R-a | 範圍加上 SBOM 的元件清單（已寫） | 照實擴大 ✅ |
| §10-20 R-c（attestation 基礎設施） | 多一個 subject | 不變 ✅ |
| §10-20 R-d（簽章電腦） | 多一段有上限的 JSON 解析 | 小幅擴大，已寫 ✅；m-6 |
| §10-20 R-e（分支保護） | 和 `SBOM` gate 的交互沒有寫 | m-7 |
| 新殘餘 S-g | 照實改寫 ✅ | — |
| 新殘餘 S-h | 描述漏了資料庫解析這條路 | **M-2** |
| S-d | → #73 | ✅ |

## 6. Prior art 與現成平台

§1、§1a 有來源，沒有遇到專利，我也沒有看到任何部分照搬某一個受專利保護的方法。Dependency-Track 的排除理由（要自架伺服器）有寫出它不符合的需求。M-2 的修法 A 沿用 GitHub 的安全強化指南（依 job 給最小權限、不可信輸入與 token 分開），沒有發明新的機制。

## 7. 其他查過、沒問題的

- `sums` 的名字集合與比對方式（恰好五行、固定集合、和 `out/` 逐一比對）能擋住 P2 的覆蓋（T-CI9 的負對照「逐行迴圈 → 空的 `sums` 也通過」有分辨力）。
- `needs: build` 對可重用 workflow 的呼叫，會等被呼叫 workflow 裡的所有 job（包括 `SBOM`），所以 `SBOM` 一紅，attest 就不會跑。
- 舊版 `release_sign`（5 個檔）收到 6 個檔：`Ctx` 只依名字開檔，多出來的檔被忽略（`:229-233`），T-RS-old 的說法成立。
- `lint_workflows` 的規則（`:609-650`）不會擋 `git fetch`、`apt-get`；新 job 的 `uses:` 必須釘 40 hex，否則 R11 會拒簽，T-CI11 涵蓋。
- §3.3 的允許清單：審查 E 已在真的 rootfs 上實測過（見 m-7，只是沒寫進 §5）。

## 8. 判定

**APPROVE-WITH-CHANGES。**

核心結構成立：產生器、`SBOM` job 加 `sums`、RS-R18 只讀 JSON、`sbom-record` 標成擁有者自述、Batman-P 的報告。所有 fail-closed 的主張我都對過原始碼。

但還有兩個 **design MAJOR**，所以**還不能凍結**：
- **M-1**：介面描述錯誤，而且缺一類讀者；
- **M-2**：要擁有者接受的殘餘 S-h，描述不完整。

兩個都是局部修改，不動結構：M-1 是改文字、加 K8、加兩列測試；M-2 是拆 job（加 P7 實測），或照實改寫 S-h。改完要把整份重審一次。

design MINOR（m-1、m-2、m-3、m-4、m-5、m-7、m-9、m-10）照 REVIEW.md，放進發現紀錄，不再觸發整份重審。implementation detail（m-6、m-8、m-11）放進實作 PR 的清單，每一條附上上面寫的測試與負對照。

提醒：m-1（T-CI7 的負對照驗不到東西）已經是第三輪出現（J-6、K-7、本輪）。雖然它是 MINOR，但同一個錯誤一再回來，代表作者對 `check-firmware-ci.py` 只讀成功 run 這件事的理解，還沒有寫進設計。
