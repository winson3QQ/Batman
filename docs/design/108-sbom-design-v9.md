# #108 韌體映像的 SBOM：設計 v9（**凍結 2026-12-14**）

> 第八輪（O、P）兩位都是 APPROVE-WITH-CHANGES，**沒有 BLOCKER 也沒有 MAJOR**。剩下的 design MINOR 都在這一版改掉（§0），實作細節列進 §16 的實作清單，每一條都附測試。凍結之後，只有實作時發現設計層級的問題，才會重開。

2026-12-14。需求：#108 的「簽章與 SBOM」一列、#73 第 4 關。本單只動建置、發版工具與 CI。**節點程式一行都不改；燒卡、OTS 映像、簽章中斷的保護都已搬到 #405。**

相關文件：
- [`108-prior-art.md`](108-prior-art.md)
- 兩次停止規則的整理：[`108-stop-round3.md`](108-stop-round3.md)、[`108-stop-round6.md`](108-stop-round6.md)
- [`108-readers.txt`](108-readers.txt)：由 [`tests/108/readers.sh`](../../tests/108/readers.sh) 產生，**依讀者的種類**列出（K1–K7，另附已知缺口）
- [`108-ci-probe.md`](108-ci-probe.md)：CI 實測（firmware 的 P1–P6、Batman-P 的 P7）
- [`108-sbom-states.svg`](108-sbom-states.svg)、[`108-ladders.mmd`](108-ladders.mmd)
- [`108-reviews/`](108-reviews/)：八輪審查，共十六份；v8 見 [`108-sbom-design-v8-history.md`](108-sbom-design-v8-history.md)

**擁有者的決定（2026-12-14，記在 #108）**
- **D1**：SBOM 涵蓋 OpenWrt 套件、Go 模組、Go 標準函式庫、GPU 韌體。
- **D2**：SBOM 是第六個被證明的檔案；節點端不改。
- **D3**：CVE 只出報告，不擋發版。
- **D4**：產生器自己寫。
- **O1**：SBOM 不公開。
- **O3**：不做 SBOM 證明。
- **O4**：報告放在 Batman-P。
- **O6**：報告也涵蓋現場版本。
- **S1**：RS-R18 只讀 JSON。
- **選 A**：#108 縮回核心。
  - **簽章中斷的保護**移到 #405；`release_sign.py` 的 `record()` 維持 #405 原本的寫法。
  - **OTS 映像**（建置、釘選、SBOM）移到 #405；D5、O2、O7 在那裡落實。
  - **`sbom-record` 不再宣稱出處**：現場的 SBOM 一律記成「擁有者自述，未證明」。
  - `readers.sh` 改成依讀者的種類搜尋。
- **第七輪後（照建議）**：
  - 報告拆成兩個 job：讀檔的 job 有 `contents: read`，掃描的 job 不給任何權限；
  - 接受 CI 產出的 SBOM 在公開 repo 裡 5 天內可以下載，因為同一次 run 的 rootfs 本來就公開；
  - 報告放在 Batman-P 的 Actions 紀錄裡（私有，保留 90 天）；
  - ③ 之後，feed pin 不能退回 ② 之前的版本。

---

## 0. 第八輪之後（凍結）

第七輪的處理見 v8 §0。下表是第八輪的 design MINOR，都在這一版改完；實作細節放在 §16。

| 發現 | 處理 |
|---|---|
| O-1：`check-firmware-ci.py` 新判定不完整（第四次提出） | §2a 補判定表 **C9a**：rc 怎麼給、多個 run 時取哪一個、SBOM 被跳過或取消、②→③ 之間的 run、看多少個 run、`firmware-ci-watch.yml:10-11` 這個讀者 |
| O-3、P-3：C12 漏了幾種情況，雜湊比對的意思寫得太滿 | C12 補上四種情況：jsonl 不存在、有鍵但檔案不見、有檔但沒鍵、jsonl 有壞行或同一版本重複。照實寫：這個比對證明的是「兩份紀錄互相一致」，不是「SBOM 是真的」；Batman-P 的 main 沒有分支保護（`protected:false`），能同時改兩份的人照樣讓它對得上。② 之後的版本缺這個鍵 → 紅（不再靜靜地當作「沒有 SBOM」） |
| O-4：標籤過度宣稱 | 改成「與簽章紀錄記載的雜湊相符」 |
| O-5、P-1：S-h 寫得不完整 | §11 改寫：`collect` 除了 checkout 也跑 `upload-artifact`；被攻破的 `scan` 能偽造報告、把 SBOM 與漏洞清單送出去，也能寫 Batman-P 的 Actions cache（P7 的 log 有 `Cache mode: write`）。§6 補上「Batman-P 的 Actions cache」這項資源；§6f 這一列改成拆開之後的寫法 |
| O-6、P-4：前後矛盾 | §10 L9、§11 的 actor 段都改掉「少很多條就抓得到」；階梯圖 L8 改成「多寫兩個檔」 |
| O-7：C11 細節不足 | 用樹裡的 staged go（`staging_dir/hostpkg/lib/go-$V/bin/go`，`check-go-toolchain.sh:18-19`）；路徑一律相對 rootfs 根；只有 `ekh-bcm2711` 才產生；檔案空了或格式不對 → `SBOM` job 紅；T-CI2 補「缺檔」「空檔」兩例 |
| O-8：表格缺列 | §6、§6b、§6c 補上：`go-version-m.txt`、紀錄裡的 `sha256` 鍵、attestation 檔、`collect` 的產物、watch 的 rc；②→③ 這段期間、簽章中斷這兩個交互 |
| P-2：`cve-report.yml` 的權限結構只靠一次實跑 | `collect` 每次執行先自我檢查這份 workflow：`scan` 是 `permissions: {}`、`uses:` 都釘 40 hex、沒有 cache 步驟、grype 有驗 SHA-256。不符 → 紅（T-CVE8）；擁有者改 workflow 的 PR 也跑同一個檢查（T-CVE9） |
| P-5：attest job 多了 checkout 與腳本 | §11 攻擊面補上：持有 `id-token` 的 attest 多了 checkout 與 repo 內的腳本；checkout 的 `ref`、`repository` 都不能另外指定，`persist-credentials: false`；產物下載到 checkout 之外的資料夾。RS-L1 檢查這三件事 |
| P-6：RS-L1 只比對字面上的 `secrets.` | RS-L1 改成：`SBOM` job 的文字裡不能出現 `secrets`（任何寫法都算，包括 `secrets[`、`toJSON(secrets)`）。`release-build.yml` 用 `secrets: inherit` 呼叫 build，這是既有的；job 只拿得到它自己引用的 secret，`SBOM` job 沒有引用任何 secret |
| P-7：版本白名單 | 改成 `^[0-9][0-9A-Za-z.+_-]{0,79}$`：一定要以數字開頭，所以不會產生隱藏資料夾，也不會和 `.tmp-*` 撞名；合法的版本本來就以數字開頭（`build-ab-payload.sh:93-109`）。Windows 的裝置名（`CON` 等）不會以數字開頭；平台是擁有者的 WSL |
| P-8：報告的排程停了也不會有人發現 | §4 補一列，§14 告知擁有者：私有 repo 的分鐘數用完，或 workflow 被停用，都不會有任何地方變紅。這次不加新機制，擁有者每週看一次 Actions 頁面 |
| P-9：`collect` → `scan` 的產物沒有契約 | 新增 C13 |
| P-10：沒有邊界編號；拆成兩個 job 的做法沒引用 prior art | 新增 **B-108a**（Batman-P 裡 `collect` → `scan` 的權限邊界）與 **B-108b**（外部 grype 資料庫伺服器 → `scan`）；§1 引用 GitHub 的最小權限建議與 Security Lab 的「把不可信的處理放到沒有權限的 job」 |
| P-11：§6d 只列了部分節點狀態 | 列出 v4.12 的全部狀態 |

## 0a. 第七輪之後（v8 的紀錄）

第六輪的處理見 v7 §0，以下只列第七輪的處理。

| 發現 | 處理 | 證據 |
|---|---|---|
| M-1：`record()` 寫的不只一個檔，已存紀錄的讀者沒有列 | 照實列出：多寫 `releases/<v>/sbom.cdx.json`、`releases/<v>/attestation-sbom.cdx.json.json`；`record.json`、`sign-records.jsonl`、`sign.log` 的 `sha256` 也多一個鍵。`readers.sh` 加上第 8 類 **K8「已存紀錄的讀者」**，讀者見 §2a。R1 用 `json.dumps(sort_keys=True)` 比對兩份紀錄（`release_sign.py:320-321`），兩份由同一個寫入者寫出，所以多一個鍵不會造成誤判；降版時兩份都是舊版寫的，也一樣。RS 的 `release-sign-405.sh:115-117` 列出 `releases/<v>/` 的檔名，要跟著改（T-RS0） | readers.txt K8 |
| M-2、N-2：S-h 漏了「在持有 token 的 job 裡解析沒有簽章的資料庫」這條路 | **報告拆成兩個 job**（擁有者的決定）：`collect` 有 `contents: read`，只跑 checkout 與我們自己的 Python 檢查；`scan` 不給任何權限，負責下載 grype 的資料庫並執行 grype | **P7**（Batman-P run 49252020883）：沒有權限的 job 拿得到資料（`downloaded: {"probe":"p7"}`），token 讀 repo 得到 `HTTP 403` |
| N-1：報告沒有核對 `releases/` 裡的 SBOM 本身 | `collect` 把 `releases/<v>/sbom.cdx.json` 的 SHA-256 拿去比對 `sign-records.jsonl` 裡那個版本記下的 `sha256["sbom.cdx.json"]`；不符 → 這個版本標紅，不送去掃描 | — |
| N-3：S-g 寫「少很多條時 canary 抓得到」 | 改寫：如果只刪特定元件的條目，刪多少條 canary 都抓不到；canary 只能證明比對機制還在運作 | — |
| N-4：`SBOM` job 能寫 cache，`fast-build` 依前綴還原 cache（`fast-build.yml:75-83`） | §6 把 cache 列為一項資源，寫出它的寫入者；`SBOM` job 不使用 cache。在 main 範圍的 run 裡，被攻破的 job 可以寫入 cache，影響之後的 `fast-build`。這是既有的路，本單多了一個可能的寫入者，歸入 R-a（§11） | ⚠️ 依 GitHub 文件，沒有實測 |
| N-5：現場紀錄的版本從哪裡來 | 取自更新包 `metadata` 裡的 `release=`，必須等於 SBOM 的版本，否則拒；摘要列出「版本 + sha12」 | — |
| N-6：sparse checkout 漏了 `sign-records.jsonl` | 加上 | — |
| N-7、M m-1：`check-firmware-ci.py` 只讀 `status=success` 的 run | §2a 重新設計：改成讀最新幾個 `completed` 的 run，對每個 run 用完整名稱找出 build job。build 綠、SBOM 紅 → 印「build 成功，SBOM job 失敗」；build 紅 → 照舊。T-CI7 的負對照就是今天的程式（會印「Actions 被停」） | `check-firmware-ci.py:98` |
| N-8、M m-3：L9 還留著 `ots/`；有的箭頭沒有邊界編號 | 階梯圖更新：拿掉 `ots/`；F-108b、F-108c 標上邊界；畫出 S-h | — |
| N-9、M m-7：§14 漏了兩件事 | 已由擁有者決定（見上方「第七輪後」），寫進 §14 | — |
| N-10：attest 跑的檢查腳本從哪裡來 | 從同一個 commit 的 checkout 執行（`./scripts/check-release-attest-inputs.sh`），先 checkout 再下載產物；RS-L1 檢查這一點 | — |
| M m-2：`go-version-m.txt` 沒有契約 | 新增契約 C11：放在 `firmware-ekh-bcm2711` 產物裡，內容是 `go version -m <dir>` 的原始輸出，缺少時 `SBOM` job 紅；它不在 `sums` 的五個名字裡，attest 不讀 | — |
| M m-4：C7 的「壞的時候」寫「—」 | 報告讀到壞的 `record.json` 或 SBOM → 那一份標紅，其他照掃 | — |
| M m-5：報告與 workflow 的寫入者；checkout 與 runner 沒有釘 | §6 補上寫入者（擁有者經 Batman-P 的 PR）；checkout 釘 40 hex；`runs-on: ubuntu-24.04` | — |
| M m-7：§5 少了兩項已驗證的證據 | 補上：firmware main 沒有分支保護（本 session 稍早用 `gh api` 查到 404）；允許清單實測只多出兩個戳記檔 | — |
| M m-9：attest 的實際接線要到第一次 `rel` 才會跑到 | 實作時在拋棄式分支複製一份 `release-build.yml` 實跑（T-CI13），確認 `sums` 經 `env:` 傳入、六個 subject、上傳清單都對 | — |
| M m-10：CI 的 SBOM 5 天內公開，字面上和 O1 不一致 | 擁有者接受（見上方） | — |
| 實作細節：M m-6、m-8、m-11；N-11 | 進實作清單，各附測試：bytes 只讀一次、雜湊從同一份 bytes 算；`sbom-record` 先寫暫存資料夾再 rename；超長數字（`sys.set_int_max_str_digits`，讀之前先擋過長的數字字串）；tar 的 pax 標頭與 gzip bomb 自己設上限；T-CI11 依賴上傳步驟的名稱（`- name: Upload…`）；T-BB3 改成比對行號的先後；T-G1 的負對照改成「從 fixture 拿掉一個套件 → 元件數對不上」 | — |
| `lifecycle-states.md` 的版本 | Batman-P 裡的副本已經是 v4.12（2026-12-14 同步）；本單對照 v4.12，結論不變 | Batman-P `4ba792b` |

## 1. Prior art 與採用的結構

來源見 [`108-prior-art.md`](108-prior-art.md) 與 [`108-stop-round3.md`](108-stop-round3.md)。**調查中沒有遇到專利文件。**

- **綁定方式**：照 in-toto 的 CycloneDX predicate——SBOM 裡記載的雜湊，要等於產物的雜湊；驗證的一方只讀 JSON。https://github.com/in-toto/attestation/blob/main/spec/predicates/cyclonedx.md
- **出處**：照 SLSA 的驗證方式。https://slsa.dev/spec/v1.0/verifying-artifacts
- **可重現性**：由獨立重建來驗證（#73）。
- **格式與做法**：CycloneDX 1.6；欄位照 CISA 2026；可重現的做法照 Yocto 與 OpenWrt main。
- **掃描**：grype。
- **報告拆成有權限與沒權限兩個 job**：照 GitHub 的最小權限建議（https://docs.github.com/en/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions ），以及 Security Lab「讓處理不可信內容的部分在沒有權限的地方跑」的做法（https://securitylab.github.com/resources/github-actions-preventing-pwn-requests/ ）。

## 1a. 現成平台對照

| 平台 | 提供什麼 | 我們需要、它沒有的 | 來源 |
|---|---|---|---|
| OpenWrt 24.10 內建 | CycloneDX 1.4 | 依據的是建置清單，不是被簽的 rootfs（Q1）；找不到的套件默默跳過（Q4）；沒有 Go 與依賴關係（Q5） | https://github.com/openwrt/openwrt/blob/openwrt-24.10/scripts/package-metadata.pl |
| syft | Go 與多數套件管理器 | 不認得 opkg（Q5） | https://github.com/anchore/syft |
| Dependency-Track | 持續監看 | 要自架伺服器 | https://docs.dependencytrack.org/ |
| grype（採用） | CycloneDX 的 CVE 比對 | 只有 CPE 的元件能不能比對到 ⚠️ | https://github.com/anchore/grype |

**擁有者決定 2026-12-14：產生器自己寫**，CVE 報告用 grype。

## 2. 今天是怎樣

- **韌體映像沒有 SBOM**（`batman-config.lock:821`）。
- **#405 還沒合併**：
  - `release-build.yml` 證明五個檔；
  - `release_sign.py:60` 的 `FILES` 列的也是這五個；
  - `record()` 在簽章之後執行（`:725-750`）。
- **`build-firmware.yml` 有 7 個呼叫端**（readers.txt §1）。權限上限是 `contents: read`；`build-release.yml` 例外，是 `contents: write`，#50 會把它移除。
- **CI 的行為**，以 P1–P6 實測為準（`108-ci-probe.md`）。
- **讀 workflow 全文的讀者**（readers.txt K2）：
  - `release_sign.py` 的 `lint_workflows`：要求 `uses:` 釘 40 hex、沒有 cache、沒有 `continue-on-error`、不用 curl 或 wget 從網址抓檔、pin 是 40 hex；
  - firmware 的 `release-lint`（`build-firmware.yml:171`）跑的是同一套規則；
  - `test-release-key-gate.sh:79-80`。
- **現場**：全是舊格式的版本，沒有 SBOM；`fast-build.yml` 打出來的更新包也沒有 SBOM。

## 2a. 呼叫點與讀者（依 `108-readers.txt`）

| 介面 | 本單改什麼 | 讀者（種類：檔案） | 每個讀者怎麼處理 |
|---|---|---|---|
| `build-firmware.yml`：新增 `SBOM ekh-bcm2711` job 與 `sums` output，條件都是「`ekh-bcm2711` 而且不是 `checks_only`」 | 新的 job 與 output | **K1/K7**：7 個呼叫端與它們的權限（§1）。**K2**：`lint_workflows` 與 `release-lint`——新 job 不能用 cache、不能 `continue-on-error`、`uses:` 要釘 40 hex、不用 curl 或 wget；`test-release-key-gate.sh:79-80`——新 job 要放在 build job **後面**，讓檔案裡第一個 `- name: Upload` 仍是 build job 的。**K4**：`build-pr-bcm2711.yml` 的 `gate`（`needs: build-ekh-bcm2711`）、`release-build.yml` 的 attest（`needs: build`） | 其他板子：條件不成立，跳過，`sums` 是空的、也沒有人讀。權限 `contents: read`，每個呼叫端都允許（P5、P6）。T-CI8：每個呼叫端都綠燈；T-CI11：`test-release-key-gate.sh` 與 `release-lint` 對新的 `build-firmware.yml` 照樣通過 |
| 被呼叫 workflow 的結論 | `SBOM` 失敗時，整個 workflow 都算失敗 | **K3**：`build-pr-bcm2711.yml:88-91` → `ci-pr-verdict.sh gate`；`check-firmware-ci.py:98`（`status=success`） | PR gate 會紅，但 firmware main 沒有必要檢查，擋不住合併。`firmware-ci-watch` 能看到；T-CI7 讓它印出正確的原因 |
| API 的 job 名稱與 run 的結論 | 多了 `Build ekh-bcm2711 / SBOM ekh-bcm2711`（P4）；SBOM 紅會讓整個 run 紅 | **K6、K3**：`check-firmware-ci.py:31,91,98`（只列出 `status=success` 的 run，用前綴比對）；`test-firmware-ci-watch.py:46-47,73` | **重新設計**：改列最新幾個 `completed` 的 run；用完整名稱 `Build ekh-bcm2711 / Build ekh-bcm2711` 找出 build job；build 綠、SBOM 紅 → 印「build 成功，SBOM job 失敗」；`BUILD_JOB` 的預設值與測試一起改（T-CI7） |
| 產物 `sbom-ekh-bcm2711` | 新的產物 | **K1**：只有 `release-build` 的 attest 會讀它。**K5**：`build-release.yml:196` 的 `pattern: firmware-*` 不會比對到這個名字（#50 也會移除它）；#405 分支上沒有任何 `pattern:` | — |
| 發版的檔案清單 | 從 5 個變 6 個 | **K1**：`release-build.yml`；`release_sign.py` 的 `FILES`、`Ctx`、`record()`；RS 的 G4、G6、`rs_fixture.workflows()` | RS 一起修改（T-RS0） |
| 更新包裡的 `SHA256SUMS` | 不改，多一個讀者 | **K1**：`batman-slot apply`、`card405.sh`、各測試（§5） | `sbom-record` 只讀它 |
| Batman-P 的 `releases/<v>/` | 多兩個檔：`sbom.cdx.json`、`attestation-sbom.cdx.json.json` | **K8**：R1 讀 `releases/<last>/manifest.cbor`、`release-root.pub`（`release_sign.py:323-330`），不讀新增的這兩個檔；RS 的 `release-sign-405.sh:115-117` 列出檔名；報告 | R1 不受影響；RS 的檔名清單要改（T-RS0）；報告比對雜湊（N-1） |
| `record.json`、`sign-records.jsonl`、`sign.log` 的 `sha256` | 多一個鍵 `sbom.cdx.json` | **K8**：R1（`:320-321`，兩份逐字比對）、R10（讀版本）、RS（`release-sign-405.sh:63-64,115`）、報告（讀 `sha256["sbom.cdx.json"]`） | 兩份都由同一個寫入者寫出，逐字比對仍然相等；舊版寫的紀錄沒有這個鍵 → 報告把那個版本標成「沒有 SBOM」，不算紅 |
| Batman-P 的 `field/` | 新增 | 報告 | — |
| **已知缺口**（grep 找不到，以人工列出） | — | 人與 GitHub 網頁；擁有者的 Batman-P checkout；其他 repo（OpenMANET 上游不讀我們的產物）；執行時才組出來的名字（`build-firmware.yml` 用 `${{ inputs.board }}` 組產物名稱，已經用 `firmware-$` 搜過） | 設計寫明，審查時人工核對 |

**C9a：新的 `check-firmware-ci.py` 怎麼判（給 `firmware-ci-watch.yml` 用；它只讀 rc，見 `firmware-ci-watch.yml:10-11`）**

先列出 PR workflow 最新 100 個 `completed` 的 run（原本是 50 個 `success`）。從新到舊，跳過不包含 pin 的 run，然後找第一個「build job 有結論」的 run 來判。build job 用完整名稱 `Build ekh-bcm2711 / Build ekh-bcm2711` 找。

| build job | `… / SBOM ekh-bcm2711` | 判定 | rc | 訊息 |
|---|---|---|---|---|
| success | success | 涵蓋 | 0 | `OK: run … built …` |
| success | 不存在（②→③ 之間的 run，還沒有這個 job） | 涵蓋 | 0 | `OK … (no SBOM job in this run: before #108)` |
| success | failure、cancelled | 不涵蓋 | 1 | `FAIL: run … build passed but the SBOM job …` |
| success | skipped | 不涵蓋（完整建置不該跳過它） | 1 | `FAIL: … SBOM job skipped on a whole build` |
| failure、cancelled、skipped | 任何 | 看下一個 run | — | — |
| 100 個 run 裡都沒有 | — | 不涵蓋 | 1 | 原本的訊息；「Actions 可能被停」那段提示，只在任何 workflow 最新一次 run 比 pin 還舊時才印 |
| 讀不到、格式不對 | — | 不涵蓋 | 1 | `FAIL: could not read GitHub …`（既有） |

## 3. 設計

### 3.1 產生器 `scripts/lib/image_sbom.py`（Batman）

- **在哪裡跑**：CI 的 `SBOM` job、本機的 `build-board.sh`。**不在簽章電腦上跑。**
- **環境**：只用 Python 標準庫。外部工具只有系統的 `unsquashfs`（≥ 4.6）與 mtools；子程序的環境變數固定為 `LC_ALL=C`、`MTOOLS_SKIP_CHECK=1`。
- **命令列**：`--rootfs R --bootimg B --batman-commit <40 hex> [--go-list]`。
- **回傳碼**：0 成功（SBOM 寫到 stdout）；1 內容不完整或可疑（§3.3）；2 環境有問題（讀不到檔、工具版本不合、空間不足）。
- **拆 rootfs**：
  1. `-lln` 列出清單並檢查：不能有 `..`、絕對路徑、重複項目、控制字元、` -> `；一般檔的名字不能含萬用字元；項目數 ≤ 20000，一般檔總大小 ≤ 900 MB。名字含萬用字元的連結只記錄、不抽出。
  2. 用 `-no-wildcards -no-xattrs -ef <清單>` 只抽出一般檔。
  3. 用 `lstat` 核對抽出來的檔，必須剛好等於清單，大小也一致；讀檔時加 `O_NOFOLLOW`；清理時不跟著連結走。
- **讀 boot.img**：`mdir -b` 列出檔名，每個名字都要符合 `^[A-Za-z0-9._/-]+$`；用 `mcopy -n … -` 讀到 stdout。
- **輸出**：
  - `metadata.component`：版本取自戳記，`hashes` 恰好一個 SHA-256，等於 rootfs 的雜湊；
  - 子元件 `boot.img`：帶自己的雜湊；
  - `tools`：`image_sbom.py`，版本是 40 hex 的 Batman commit；
  - 元件：套件、`kernel`、GPU 韌體（三份）、boot 裡各類檔案、Go 程式、Go 模組、Go 標準函式庫，以及 docker 的 unknown；
  - `dependencies`、`compositions`（標成 incomplete）；
  - 全部 ASCII、排序過、序號由內容推導。

### 3.2 本機建置

`build-board.sh` 在第 8 步之後、**只對 `ekh-bcm2711`** 跑產生器，輸出到 `$OUT_ROOT/<version>/<board>/sbom.cdx.json`。rc ≠ 0 時建置失敗。`test-release-key-gate.sh` 與 `test-prov-test-gate.sh` 對 `build-board.sh` 做的結構檢查要照樣通過（T-BB3）。

### 3.3 完整性（rc 1 的條件）

1. 已安裝的套件沒有 control 檔，或兩邊的版本不同。
2. 元件裡的套件數 ≠ `status` 裡的已安裝數，或已安裝數是 0。
3. `Depends` 解不開。
4. 有一般檔既不在任何套件的 `.list`，也不在允許清單上。允許清單：
   - `etc/batman-build`、`etc/batman-patch-witness`；
   - `usr/lib/opkg/status`；
   - `usr/lib/opkg/info/<已安裝的套件>.*`；
   - `usr/lib/opkg/lists/*`。
5. 一個 Go 程式都沒有；有 Go 程式解析失敗；有 Go 程式不屬於任何套件。
6. kernel 的版本不一致；GPU 韌體的三份不一致；boot 裡有檔分不了類。
7. 戳記缺了該有的鍵。
8. 拆檔時的檢查不過。

### 3.4 firmware CI

**build job**
- 在 `rm -rf witness-root` 之前，用樹裡的 staged go（`staging_dir/hostpkg/lib/go-$V/bin/go`，`check-go-toolchain.sh:18-19`）產生 `go-version-m.txt`，路徑一律相對 rootfs 根，只在 `ekh-bcm2711` 產生，放進 `firmware-ekh-bcm2711` 產物（契約 C11）。
- 條件成立時，把五個檔的 SHA-256 寫成 job output `sums`，再透過 `workflow_call.outputs` 傳出去（P1）。

**`SBOM ekh-bcm2711` job**
- 在檔案裡寫在 build job **之後**。
- `needs: build`；**權限只有 `contents: read`**（P5、P6）；不用任何 secret。
- 產生器從 pin 用 `git fetch` 取得。用 apt 安裝 `squashfs-tools` 與 `mtools`。
- 檢查：產生兩次並比對；Go 的集合要相符；跑 fixture。
- 只上傳 `sbom-ekh-bcm2711`；每一步都設逾時。
- **它可以寫 cache**（P6 的 log：`Cache mode: write`）。但 `rel` 建置不還原 cache（`build-firmware.yml:84`），而且 PR 建置的輸出不會進入發版，所以影響不到發版。

**`release-build.yml` 的 attest**：檢查寫在 `scripts/check-release-attest-inputs.sh`，**先 checkout 同一個 commit，再下載產物，最後從 checkout 執行這支腳本**（N-10）；`sums` 由 `env:` 傳進去。checkout 不另外指定 `ref` 或 `repository`，`persist-credentials: false`；產物下載到 checkout 之外的資料夾（P-5）
1. 下載 `firmware-ekh-bcm2711` 到 `out/`，下載 `sbom-ekh-bcm2711` 到 `sbom/`。
2. `sums` 要**恰好五行**，名字的集合必須是 `ab-payload-ekh-bcm2711.tar.gz boot.img boot.sig root.squashfs kernel.config`；每一行的雜湊都要等於 `out/` 裡對應的檔。缺、空、壞、不符 → 停下，不做證明。
3. `sbom/` 裡只能有一個一般檔：`sbom.cdx.json`。
4. 全部通過才改名、證明六個檔。上傳清單與 `SHA256SUMS.release` 都包含 SBOM。

**被攻破的 `SBOM` job 最多能做什麼**（P2、P3 實測）
- 覆蓋產物：會被 `sums` 抓到。
- 交出一份說謊的 SBOM：雜湊被 RS-R18 綁住，能說謊的只剩元件清單，這屬於 R-a。
- 拿不到 `key-build`，也拿不到 `id-token`。

### 3.5 發版：第六個檔與 RS-R18

1. **`FILES`** 加上 `sbom.cdx.json`。`Ctx` 讀檔、算雜湊的時候，把 SBOM 的 bytes（16 MB 以內）留在記憶體；RS-R18 與 `record()` 都只用這一份。
2. **RS-R18**（放在 R9 之後、`r1_confirm` 之前），只讀 JSON：
   - 先 `decode("utf-8")`（嚴格模式）；拒絕重複的鍵、NaN、Infinity；巢狀深度上限 64；遇到 `RecursionError` 或 `ValueError` 就拒；
   - `bomFormat`、`specVersion` 要符合；
   - `metadata.component.hashes` 裡恰好一個 SHA-256，等於 R6 驗過的 `root.squashfs`；
   - 恰好一個名為 `boot.img` 的子元件，雜湊等於 R6 驗過的 `boot.img`；
   - 版本等於 R9 讀到的版本；
   - `tools` 裡恰好一個 `image_sbom.py`，版本等於 R8 的 pin。
3. **`record()`**：#405 原本的流程不動，因為 `FILES` 多了一個檔而多出這些（M-1）：
   - `releases/<v>/sbom.cdx.json`，用記憶體裡那份 bytes 寫；
   - `releases/<v>/attestation-sbom.cdx.json.json`；
   - 三份紀錄的 `sha256` 多一個鍵。

   簽章中斷的保護由 #405 處理。
4. **lint RS-L1**（最後才合併，§4 的 ⑥）：
   - `release-build.yml` 有六個 subject，並呼叫 `check-release-attest-inputs.sh`，`sums` 經 `env:` 傳入；
   - `workflow_call.outputs.sums` 來自 `jobs.build`；
   - `SBOM` job 只有 `contents: read`，也沒有用到 `secrets.`。

### 3.6 Batman-P：現場紀錄與 CVE 報告

**`scripts/sbom-record.py`**（只有 `--kind field`；不呼叫 `gh`，不宣稱出處）
- **輸入**：`--sbom`（≤ 16 MB，JSON 規則同 RS-R18）、`--payload`。
- **讀更新包**：
  - 更新包 ≤ 1 GB，解壓後 ≤ 2 GB；成員 ≤ 16 個；pax 標頭 ≤ 64 KB；
  - 第一個成員必須是一般檔 `SHA256SUMS`（≤ 64 KB）；
  - 一定要有 `root.squashfs` 與 `boot.img`，用串流算雜湊，不寫到磁碟；
  - 遇到連結、重複成員、`..`、絕對路徑 → 拒絕；
  - 舊格式的更新包、`fast-build` 打出的更新包 → rc 2「這個建置沒有 SBOM」。
- **檢查**：SBOM 裡的兩個雜湊，必須等於更新包裡的實際雜湊，也等於 `SHA256SUMS` 記載的值；更新包 `metadata` 的 `release=` 必須等於 SBOM 的版本（N-5），否則拒絕。
- **寫入**：先寫到暫存資料夾，再 rename 成 `field/<version>-<sha12>/`（M m-8）。version 只能是 `^[0-9][0-9A-Za-z.+_-]{0,79}$`；路徑 resolve 後必須在 `field/` 底下；已存在就拒絕。寫入的內容：
  - `sbom.cdx.json`；
  - `record.json`：`provenance: owner-declared (unattested)`、更新包的 SHA-256、寫入時間。
- 以擁有者自己的身分執行，不解開任何東西。commit 由擁有者自己做。

**Batman-P 的 `cve-report.yml`**（拆成兩個 job，P7）
- **觸發**：每天排程，加上手動觸發。`runs-on: ubuntu-24.04`；每一步都有逾時。
- **`collect` job**：權限 `contents: read`。**每次先自我檢查這份 workflow**（T-CVE8）：`scan` 是 `permissions: {}`、`uses:` 都釘 40 hex、沒有 cache 步驟、grype 有驗 SHA-256；不符就紅。checkout 釘 40 hex，sparse 只取 `releases/`、`field/`、`sign-records.jsonl`、canary、grype 設定檔，並設 `persist-credentials: false`。**只跑 checkout 與我們自己的 Python 檢查**：
  - `releases/<v>/sbom.cdx.json` 只在 `sign-records.jsonl` 有這個版本、而且 SHA-256 等於 jsonl 記下的 `sha256["sbom.cdx.json"]` 時才收（N-1）；不符就標紅；
  - jsonl 有這個版本、但沒有那個鍵：② 之前的版本 → 標「沒有 SBOM」，不算紅；② 之後的版本 → 紅；
  - jsonl 有鍵、但檔案不見 → 紅；有檔、但 jsonl 沒有這個版本 → 不收，標紅；
  - 沒有 jsonl（第一筆只有 `field/`）→ 只掃 `field/`；jsonl 有壞行或同一版本重複 → 整份報告紅；
  - `field/*/`：`record.json` 或 SBOM 壞掉 → 那一份標紅（M m-4）；
  - 把收下的 SBOM、canary、設定檔，加上一份清單（版本、sha12、出處），上傳成產物。
- **`scan` job**：`needs: collect`，**`permissions: {}`**。
  - 下載 `collect` 的產物（P7a）；
  - grype 釘版本、驗過 SHA-256 才執行；用 `-c` 指定設定檔；漏洞資料庫在這個 job 裡下載；
  - 掃描完成後，把報告上傳成產物（保留 90 天），並寫入 job summary（⚠️ 從沒有權限的 job 上傳產物還沒實測，T-CVE7）；
  - 它的 token 讀不到 repo（P7b：HTTP 403）。
- **canary**：一份已知有 CVE 的 SBOM。它只能證明「比對機制還在運作」，證明不了資料庫是完整的（N-3）。
- **什麼時候紅**：grype 失敗、拿不到資料庫、資料庫太舊、canary 失效、某份 SBOM 有 0 個元件、某份 SBOM 的雜湊不符、一份 SBOM 都沒有。
- **摘要**：
  - 涵蓋的版本（版本加 sha12）與各自的出處：`releases` 標「與簽章紀錄記載的雜湊相符」，`field` 標「擁有者自述」；
  - 並寫明「沒有記錄的版本是未知」。
- **報告存在哪裡**：Batman-P 的 Actions 執行紀錄與產物（私有，保留 90 天；擁有者的決定）。

### 3.7 不做的

- 燒卡、OTS 映像、簽章中斷的保護、簽章電腦上的解析隔離：都在 #405。
- 現場紀錄的出處證明。
- `fast-build` 的 SBOM。
- CVE 擋關、VEX；App 的 SBOM；Dependency-Track。

## 4. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 首次（install / first run）：第一次 `rel` | 5 個檔 | 6 個檔，加上 `sums` 與 RS-R18 | RS-R18-ok |
| 首次：本機建置 | 沒有 SBOM | 有 SBOM（只限 Pi 4） | T-BB1 |
| 首次：報告第一次跑 | 沒有 | 在第一份紀錄之後才上線 | T-CVE4 |
| 啟動（start）：每個 PR、每個呼叫端 | — | 只有 `ekh-bcm2711` 跑 `SBOM` job；每個呼叫端都正常啟動 | T-CI8 |
| 停止 / clean stop | — | 不適用：都是一次性的步驟 | 不適用 |
| 重跑（restart）：同一個 commit 再建一次 | — | 每次 run 各自成立 | RS-R18-rootfs |
| 重跑失敗的 job（第 N 次 attempt） | — | `sums` 與產物都屬於同一個 attempt；R5 驗 attempt | T-CI12 |
| 升級（upgrade）、OTA | — | 不適用：SBOM 不進更新包 | RS 既有 |
| 降版（downgrade）：舊版 `release-sign` 收到 6 個檔 | — | 照常簽，不存 SBOM，報告不計 | T-RS-old |
| 降版：新版 `release-sign` 收到 5 個檔 | — | rc 2 | RS-R18-missing |
| 降版：pin 退回 ② 之前 | — | `SBOM` job 紅；只能退回 ② 之後的版本 | T-CI8 |
| **合併順序** | — | ① #405；② Batman：產生器、`sbom-record`、`FILES` 與 RS-R18、`record()` 多一個檔、`check-firmware-ci.py`、rs_fixture、文件；③ firmware：`sums`、`SBOM` job、`check-release-attest-inputs.sh`、`build-board.sh`、pin 改到 ②；④ 擁有者第一次記錄；⑤ Batman-P 的 `cve-report`；⑥ Batman 的 RS-L1 lint。②→③ 之間不能發 `rel` | 文件 |
| 當機（crash） | — | rc 1 或 2，stdout 是空的 | T-G7 |
| 斷電（power） | — | 產生器：留下名字隨機的暫存資料夾；簽章：照 #405 | T-G7 |
| 依賴（dependency）不回應 | — | 每一步都有逾時，用到它的那一步會紅 | T-CVE2 |
| 依賴：報告的排程停了（私有 repo 的分鐘數用完、workflow 被停用） | — | 不會有任何地方變紅（P-8）；擁有者每週看一次 Batman-P 的 Actions 頁面（§14） | 不適用：這是告知的事項，沒有新機制 |
| 依賴：產生器本身壞掉 | — | Pi 4 的 PR gate 紅；`firmware-ci-watch` 印出「SBOM 失敗」 | T-CI7 |
| 平台（platform） | — | 只有 CI 與本機建置會跑產生器；簽章電腦只讀 JSON | T-BB1 |

## 5. 假設與證據

| # | 依賴的行為 | 證據 |
|---|---|---|
| A1 | opkg 的資料完整 | 實測 581 / 581（firmware#50） |
| A2 | strip 過的 Go 程式仍保有 buildinfo | `check-go-toolchain.sh:7-8`；實測 16 個 |
| A3 | buildinfo 的格式 | Go 原始碼；⚠️ T-CI2 |
| A4 | `-no-wildcards`、`-lln`、`-ef` | 審查 D 實測（4.6.1） |
| A5 | `workflow_call.outputs` 會傳出 job output | P1（run 49241049967） |
| A6 | 同一個 run 的其他 job 可以覆蓋產物，`sums` 擋得住 | P2、P3 |
| A7 | 只有 `contents: read` 也能下載產物；要求 `actions: read` 會 `startup_failure` | P6、P5（run 49241174338） |
| A8 | API 的 job 名稱是「呼叫端 / 被呼叫端」 | P4 |
| A9 | `rel` 建置不還原 cache | `build-firmware.yml:84`（審查 L） |
| A10 | grype 能比對只有 CPE 的元件 | ⚠️ T-CVE1 與 canary |
| A11 | grype v6 資料庫沒有簽章、`validate-age` 預設 120 小時 | 審查 L 讀原始碼：`client.go:139-143`、`database.go:57-61` |
| A12 | 沒有權限的 job 拿得到同一個 run 的產物；它的 token 讀不到私有 repo | **P7**（Batman-P run 49252020883） |
| A13 | firmware main 沒有分支保護、沒有必要檢查 | 本 session 用 `gh api …/branches/main/protection` 查到 404（2026-12-14），審查 K 也查到 `protected:false` |
| A14 | 允許清單之外，rootfs 裡沒有不屬於任何套件的一般檔 | 實測：只有兩個戳記檔（審查 B、E 重算） |
| A15 | R1 逐字比對的兩份紀錄由同一個寫入者寫出 | `release_sign.py:320-321`、`:742-748` |

## 6. 擁有權

| 資源 | 唯一的寫入者 | 唯讀 |
|---|---|---|
| `image_sbom.py`、`sbom-record.py`、fixture、`check-firmware-ci.py` | Batman 的 PR | CI、`build-board`、擁有者、`firmware-ci-watch` |
| `check-release-attest-inputs.sh` | firmware 的 PR | attest |
| CI 的 `sbom.cdx.json` | `SBOM` job | attest |
| `sums` | build job | attest |
| 本機的 `sbom.cdx.json` | `build-board.sh` | `sbom-record` |
| Batman-P 的 `releases/<v>/sbom.cdx.json` | `record()` | 報告 |
| Batman-P 的 `field/` | `sbom-record` | 報告 |
| Batman-P 的 commit 與 push | 擁有者 | — |
| Batman-P 的 `cve-report.yml`、canary、grype 設定 | 擁有者（經 Batman-P 的 PR） | 報告的 workflow |
| 報告（Actions 的產物與 job summary） | `scan` job | 擁有者 |
| Batman-P 的 Actions cache | `collect`、`scan` 都可能寫（runtime token，P7 的 log：`Cache mode: write`）；報告不使用 cache | 目前 Batman-P 沒有其他 workflow 會讀 |
| `go-version-m.txt` | build job | `SBOM` job |
| 紀錄裡的 `sha256["sbom.cdx.json"]`、`attestation-sbom.cdx.json.json` | `record()` | R1（逐字比對）、報告的 `collect` |
| `collect` 的產物 | `collect` job | `scan` job |
| watch 的 rc | `check-firmware-ci.py` | `firmware-ci-watch.yml` |
| firmware 的 Actions cache | 既有：build job 的 `actions/cache`；任何 main 範圍 run 裡的 job（runtime token，P6 的 log 顯示 `Cache mode: write`）。`SBOM` job 不使用 cache | build job、`fast-build`（依前綴還原，`fast-build.yml:75-83`）；`rel` 不還原（`build-firmware.yml:84`） |

本單不碰 #255 session 的檔案。

## 6a. 契約

| 介面 | 寫 → 讀 | 格式 | 缺、舊、壞的時候 | 誰寫得到 | 測試 |
|---|---|---|---|---|---|
| C1 SBOM | 產生器 → RS-R18、`sbom-record`、grype | §3.1 | 拒簽、拒絕、報告紅 | CI（R-a）、本機 | RS-R18-*、T-REC-*、T-CVE1 |
| C2 產生器的命令列 | Batman → CI、`build-board` | §3.1 | rc 1 / 2 | Batman PR | T-G3、T-G4 |
| C3 opkg、buildinfo、boot.img、戳記 | 建置 → 產生器 | Debian control、Go 1.18+、FAT、`KEY=value` | rc 1 | 建置 | T-G1、T-CI2 |
| C4 `sums` | build job → attest | 恰好五行，名字集合固定 | 缺、空、壞 → 停下 | build job | T-CI9 |
| C5 RS-R18 | `release_sign` | §3.5 | 拒簽 | — | RS-R18-* |
| C6 `sbom-record` 的輸入 | 擁有者 → `sbom-record` | §3.6 | 拒絕 | 任何建置 | T-REC1–5 |
| C7 `field/`、`record.json` | `sbom-record` → 報告 | `provenance: owner-declared` | 壞掉 → 那一份標紅，其他照掃 | 擁有者的工具 | T-CVE5 |
| C11 `go-version-m.txt` | build job → `SBOM` job | staged go 跑 `go version -m <dir>` 的原始輸出，路徑相對 rootfs 根；只在 `ekh-bcm2711`；放在 `firmware-ekh-bcm2711` 產物裡，不在 `sums` 的五個名字內 | 缺、空、格式不對 → `SBOM` job 紅 | build job | T-CI2 |
| C12 `releases/<v>/sbom.cdx.json` 與 jsonl 的 `sha256` | `record()` → 報告的 `collect` | 雜湊一致（證明的是兩份紀錄一致，不是 SBOM 為真；Batman-P main 沒有保護） | 見 §3.6 的五種情況 | `release_sign`（也包括能寫 Batman-P 的人） | T-CVE6 |
| C13 `collect` → `scan` 的產物 | `collect` → `scan`（B-108a） | SBOM 檔、canary、grype 設定、清單（版本、sha12、出處、狀態） | 缺 → `scan` 紅；清單和檔案對不上 → 紅 | `collect` job | T-CVE7 |
| C8 PR gate | `build-firmware` → `ci-pr-verdict` | `success` 或其他 | 紅（擋不住合併） | CI | T-CI8 |
| C9 job 名稱的比對 | `check-firmware-ci.py` | 完整名稱 | 找不到 → 回報 build 沒過 | Batman PR | T-CI7 |
| C10 讀全文的檢查 | `build-firmware.yml` → `lint_workflows`、`release-lint`、`test-release-key-gate.sh` | 那幾條規則 | 不合 → 紅 | firmware PR | T-CI11 |

## 6b. 指令 × 欄位

| 寫入者 | 欄位 | 秘密？ | 來自網路？ | 可退回？ |
|---|---|---|---|---|
| 產生器 | SBOM | 否 | 否 | 重跑即可 |
| build job | `sums` | 否 | 否 | 每個 attempt 各自一份 |
| `record()` | `releases/<v>/sbom.cdx.json` | 否 | 否 | 照 #405 |
| `sbom-record` | `field/` | 否 | 否 | git |
| `cve-report` | 報告 | 漏洞清單（私有） | 是（資料庫） | 每天重寫 |
| build job | `go-version-m.txt` | 否 | 否 | 每個 attempt 各自一份 |
| `record()` | 紀錄裡的 `sha256` 鍵、`attestation-sbom.cdx.json.json` | 否 | 否 | 照 #405 |
| `collect` | 交給 `scan` 的產物 | 否（SBOM 與清單都在私有 repo 的 run 裡） | 否 | 每次 run 各自一份 |
| `check-firmware-ci.py` | rc 與訊息 | 否 | 是（GitHub API） | 每天重算 |

## 6c. 功能 × 功能

| A | B | 交互 |
|---|---|---|
| RS-R18 | R6、R8、R9 | 排在它們之後 |
| `SBOM` job | PR gate | gate 會紅，但擋不住合併 |
| `SBOM` job | 其他板子的 PR | 條件不成立，跳過 |
| `SBOM` job | #255 的 pin PR | pin 在 ② 之後就是綠的 |
| `SBOM` job 的位置 | `test-release-key-gate.sh` | 放在 build job 之後，檔案裡第一個 Upload 不變 |
| 新的 lint | 其他軌的 pin PR | lint 最後才合併 |
| `sums` | 覆蓋產物 | 擋得住（P2、P3） |
| `record()` 多兩個檔 | #405 的簽章中斷保護 | 由 #405 決定 |
| ②→③ 之間 | `check-firmware-ci.py` | 那段期間的 run 沒有 `SBOM` job，C9a 判為涵蓋 |
| `record()` 多兩個檔 | 簽章中斷（#405） | 中斷時可能只寫了一部分；由 #405 處理，報告依 C12 的五種情況處理 |
| `SBOM` job | 擁有者將來設的必要檢查（R-e） | 設了之後，SBOM 一紅就會擋住合併（擁有者知悉） |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`（v4.12）。**本單不新增狀態、不新增轉換、不改節點程式、不碰燒卡**：SBOM 不進更新包，節點不讀它，所以下表每一列都是「不適用」，擁有者看到的節點行為都不變。

| 節點狀態 | 本單 | 擁有者看到什麼 |
|---|---|---|
| F0（未上電 → 開機中，初始） | 不適用 | 不變 |
| F1 未認領 | 不適用 | 不變 |
| F2 | 不適用 | 不變 |
| F3 已認領、F3-li | 不適用 | 不變 |
| F4 成員 | 不適用 | 不變 |
| F5 凍結（各種原因） | 不適用 | 不變 |
| F6 恢復原廠中 | 不適用 | 不變 |
| F7、F8、F9 | 不適用 | 不變 |
| 試用槽（S-slot）、S-ota、S-stage | 不適用：更新包的內容不變（R7 的 `MEMBERS`） | 不變 |
| S-p6、S-bypass、S-root | 不適用（燒卡與 p6 在 #405） | 不變 |
| S-helper、S-chip、S-joinwatch、S-emcon、S-time、S-pwr | 不適用 | 不變 |
| S-bench | 不適用 | 不變 |

## 6e. DFD 與信任邊界

沿用 `255-threat-model.md` 的編號。

- **B14 上游**（F14 的節點那一側不變）：
  - F-108a：CI 的 `SBOM` job → attest（比對 `sums`）→ 擁有者；
  - F-108a′：簽章電腦只讀 JSON。
- **F-108b**：`record()`、`sbom-record` → Batman-P。`sbom-record` 讀的是不可信的更新包，但只串流讀成員、有上限。
- **F-108c**：Batman-P 的 SBOM → `collect` → `scan`（**B-108a**：有 token 的 job → 沒有權限的 job）→ grype；外部的資料庫伺服器 → `scan`（**B-108b**）。
- **B8、B9、B15**：本單不改。

## 6f. STRIDE

| 元件 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| SBOM（F-108a） | R2–R6 擋 | 覆蓋產物 → `sums`；描述另一份檔 → RS-R18；CI 說謊 → R-a | 紀錄 | 公開 repo 的產物 5 天內看得到 | `SBOM` 失敗 → gate 紅 | 只有 `contents: read`；cache 不進 `rel` |
| RS-R18（F-108a′） | — | 嚴格的 JSON 解析 | 拒簽訊息 | — | — | 只用 Python 讀 JSON |
| `sbom-record`（F-108b） | 不宣稱出處，標「擁有者自述」 | 惡意的 tar → 上限、串流、成員檢查；路徑穿越 → 白名單加 resolve | git | — | 超大檔 → 上限 | 擁有者身分，不呼叫 `gh` |
| 報告（F-108c、B-108a、B-108b） | 只讀自己的 repo；`collect` 自我檢查 workflow | 假資料庫：沒有簽章，被針對性刪掉的條目 canary 抓不到（S-g）；被攻破的 `scan` 能偽造報告 | workflow 紀錄 | 被攻破的 `scan` 能把 SBOM 與漏洞清單送出去；`collect` 的 token 在 checkout 或 `upload-artifact` 被攻破時外洩（S-h） | 拿不到資料庫 → 紅；排程停了沒有人會發現（§14） | `collect`：`contents: read`；`scan`：`{}`（P7）；兩者都可能寫 Batman-P 的 cache |
| B8、B15 | 本單不改 | — | — | — | — | — |

## 7. 機制狀態機與閉環檢查

這裡的「狀態」是指**一次發版的產物停在哪裡**，不是節點的狀態。存下來的值有：CI 產物（保留 5 天）、來源證明、簽章紀錄、Batman-P 的 `releases/` 與 `field/`。產生器、RS-R18、`sbom-record` 本身都沒有狀態。圖：[`108-sbom-states.svg`](108-sbom-states.svg)。

**狀態**：P0 初始（「未上電」，也就是還沒建置）、P1 建好、P2 過期、P3 已簽。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| P0 | [build 與 `SBOM` job 都成功、attest 的 `sums` 相符] / 證明 | P1 |
| P0 | [任一項失敗] / 紅 | P0 |
| P1 | [過了 5 天] / 刪除 | P2 |
| P1 | [R1–R18 全過，擁有者確認] / 簽章、寫紀錄（多一個 SBOM 檔） | P3 |
| P1 | [任一列不過] / 拒簽 | P1 |
| P2 | [要簽] / rc 2 | P2 |
| P2 | [重建] / 新的 run | P1 |

**迴圈與上限**：所有迴圈都要人觸發，所以都有上限。**死路**：P2，出路是重建。

簽章中斷之後的狀態，由 #405 處理。

## 8. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這個狀態持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| P0（產生器壞了） | Pi 4 的 PR gate、`firmware-ci-watch` | 紅（擋不住合併） | gate 紅；watch 印出「SBOM 失敗」 | 修 Batman | T-CI7 |
| P1（RS-R18 拒簽） | `release-sign` | 不寫任何東西 | `R18: …` | 人處理 | RS-R18-* |
| P2 | `release-sign` | rc 2 | 那一行訊息 | 重建 | RS-R18-missing |
| P3、`field/` | 報告 | 每天掃 | 報告 | — | T-CVE1、T-CVE5 |
| 一份 SBOM 都沒有 | 報告 | 紅 | 「沒有可掃的」 | 記錄一份 | T-CVE4 |
| 任一狀態 | 節點 | 什麼都不做 | 不變 | — | R7 不變 |

## 9. 中斷表

**產生器**：列清單 → 抽檔 → 核對 → 讀 boot → 組 SBOM → 輸出 → 清理。

| 中斷在 | 留下什麼 | 下一次 |
|---|---|---|
| 斷電 | 名字隨機的暫存資料夾 | CI 每次都是新的 runner；本機的留在 `/tmp` |
| TERM、INT、HUP、例外 | 子程序、暫存資料夾；**沒有掛載、沒有鎖** | 先收掉子程序，再在 `finally` 清理（不跟著連結走），rc 1 |
| PIPE | 只輸出了一半 | rc ≠ 0；CI 的比對與 `build-board` 都會失敗 |

**`sbom-record`**：讀檔 → 比對 → 寫入。中斷時可能只寫了一半的資料夾；下一次因為「已存在」而被拒，要人刪掉。**沒有掛載、沒有鎖、沒有子程序。**

**attest**：比對不過，就什麼都不做。

**簽章**：照 #405。

## 10. 跨元件對話（階梯圖）

檔案：[`108-ladders.mmd`](108-ladders.mmd)。

**L8：build（`sums`）→ `SBOM` job → attest → 擁有者（RS-R18）**
- 跨越 **B14 上游**的箭頭有兩支：attest → 擁有者電腦、擁有者電腦 → GitHub。CI 裡的 job 之間不跨信任邊界：它們在同一個 run、同一個 repo 的權限之下。
- 限制：產物 5 天（`build-firmware.yml:359`）、1024 個 subject（`actions/attest`）、JSON 16 MB。
- 情況：
  - 不回應：產物過期 → rc 2；
  - 拒絕：RS-R18 不過；
  - 中途重開：什麼都沒寫（簽章中斷照 #405）；
  - 惡意但格式正確：覆蓋產物（`sums` 擋）、描述的是另一份檔（RS-R18 擋）、整個 run 說謊（R-a）。
- 結束時：R 以為「這份 SBOM 是這次 run 的，描述的就是這兩個檔」；實際上能證明的也就是這些。

**L9：`sbom-record` → Batman-P → 報告 → grype 資料庫**
- 跨越的邊界：不可信的更新包與 SBOM 進到擁有者的電腦（F-108b）；grype 資料庫進到私有 repo 的 workflow（F-108c）。
- 情況：
  - 惡意的輸入（雜湊不符、tar 超過上限、路徑穿越、舊格式）→ 拒絕；
  - 一份 SBOM 都沒有 → 紅；
  - canary 失效、資料庫太舊 → 紅；
  - 資料庫不回應 → 紅；
  - 中途重開 → 重來；
  - 惡意的資料庫：被針對性刪掉的條目，不論刪多少，canary 都抓不到（S-g）；canary 只證明比對機制還在運作。
- 結束時：擁有者可能以為「沒有 CVE 就是乾淨」；實際上那只是一個時間點的快照，掃不到的、沒記錄的都是未知，`field/` 的出處也只是擁有者自述。

## 10a. 重開與等待

本單不會讓任何節點重開：它不改節點程式，SBOM 也不進更新包，沒有任何東西需要重開才生效。下表每一列的重開次數都是 0，原因相同：都在 CI 或擁有者的電腦上執行。

| 情況 | 動作 | 重開次數 | 擁有者看到的等待 | 來源 |
|---|---|---|---|---|
| 每次 Pi 4 的 firmware 建置 | `SBOM` job | 0 | 約 2–3 分鐘 ⚠️ | WSL 實測：`unsquashfs 2.87 s`、掃 4554 個檔 `0.40 s`；probe 的 job 各不到 1 分鐘 |
| 簽章 | RS-R18 | 0 | 不到 1 秒 | 只解析 JSON |
| `sbom-record` | 串流算雜湊 | 0 | 幾秒 | 更新包 127,494,722 bytes（firmware#50） |
| 每天的報告 | grype | 0 | 不用等 | 排程 |

## 11. 安全

**資產**：SBOM 的完整性；發版的可用性；簽章電腦（本單只加了讀 JSON）；漏洞清單的機密性；`key-build`；Batman-P 的內容（報告的 token 讀得到）。

**攻擊面的變化**：
1. 簽章電腦：多一段 JSON 解析，有上限；
2. `sbom-record`：串流讀不可信的更新包，加上 JSON，不呼叫網路；
3. CI 的 `SBOM` job：解析我們自己的產物，權限只有 `contents: read`；
4. attest：比對 `sums`；持有 `id-token` 的 attest 多了 checkout（不能指定 `ref`、`repository`，`persist-credentials: false`）與 repo 內的腳本，產物下載到 checkout 之外（P-5）；
5. Batman-P 的報告 workflow。

**特權**：
- 簽章電腦與 `sbom-record` 都以擁有者的身分執行，不需要 root。
- `SBOM` job 只有 `contents: read`，沒有 secret；它可以寫 cache，但 `rel` 不還原 cache。
- 被攻破的同伴能做什麼：
  - `SBOM` job：交出說謊的元件清單（R-a）；覆蓋產物會被 `sums` 擋下。
  - 不可信的更新包：在 `sbom-record` 裡只會讓它拒絕。

**秘密**：本單沒有新的 secret。報告只有 `collect` job 用 Batman-P 的 `GITHUB_TOKEN`（`contents: read`）；`scan` job 的 token 沒有任何權限（P7b）。SBOM 不含秘密（T-S1）。

**失敗方式**：產生器、`sums`、RS-R18、`sbom-record` 都是 **fail-closed**。報告是 **fail-open**（只出報告，D3），理由是：門檻與 VEX 要等基準數字出來才定。

**逐一走過各 actor**：
- **遠端攻擊者**：沒有新的入口。他能碰到的上游，是 grype 的資料庫伺服器（S-g）。
- **本機無特權程序**：
  - 在簽章電腦上：只碰得到 JSON，而 JSON 的雜湊被 R6 綁住；
  - 在擁有者的電腦上（`sbom-record`）：可以改它要讀的檔，但讀進來的一律當成不可信。
- **被攻破的元件**：
  - `SBOM` job：見「特權」；
  - grype 或它的資料庫：被針對性刪掉的條目，canary 抓不到（S-g）；被攻破的 grype 在沒有權限的 `scan` 裡，能偽造報告、把資料送出去，但讀不到 repo（P7b）；
  - `collect` 用的 checkout 或 `upload-artifact` 被攻破：可以讀 token、讀整個 Batman-P（S-h）。
- **實體取得**：不適用，本單沒有東西在節點或卡片上。
- **供應鏈**：這正是本單的主題。SBOM 讓我們知道裡面有什麼；它不能防止被植入（那是 #73、#151）。
- **我們自己的錯**：
  - 漏列元件：§3.3、T-CI2；
  - 讀者漏列：`readers.sh` 依種類搜尋，已知缺口人工核對；
  - 權限寫錯：T-CI8、RS-L1；
  - job 名稱：比對完整名稱；
  - lint 擋到別軌的 PR：lint 最後才合併。

**殘餘**（寫進 `255-threat-model.md` §10 第 20 條）：
- **R-a 的範圍**包含 SBOM 的元件清單。
- **S-d**：套件內的檔在安裝後被換掉（Known Unknown）→ #73。
- **S-g（照實改寫，N-3）**：grype v6 的資料庫**沒有簽章**，只有同一台伺服器給的 checksum；年齡也由資料庫自己宣稱。控制那台伺服器或傳輸路徑的人，可以讓報告少列特定元件的 CVE，**刪多少條 canary 都抓不到**；canary 只能證明比對機制還在運作。報告只是參考，不擋發版（D3）。→ 交擁有者確認（§14）。
- **S-h（照擁有者選的拆法縮小，O-5、P-1 補齊）**：token 只在 `collect` job 裡，這個 job 只跑 checkout、`upload-artifact`（都釘 40 hex）與我們自己的 Python，不解析沒有簽章的資料庫。資料庫與 grype 都在 `scan` job，它沒有權限（P7b：token 讀 repo 得到 403）。剩下的風險：`collect` 用的 checkout 或 `upload-artifact`，或 runner 映像本身被攻破，就能讀到 token、進而讀整個 Batman-P。被攻破的 `scan` 讀不到 repo，但能偽造報告、把收到的 SBOM 與漏洞清單送出去，也能寫 Batman-P 的 Actions cache（目前沒有任何 workflow 會讀它）。→ 交擁有者確認（§14）。
- **cache（N-4）**：在 main 範圍的 run 裡，被攻破的 job 可以寫入 Actions cache，影響之後依前綴還原 cache 的 `fast-build`。這條路既有；本單多了 `SBOM` job 這個可能的寫入者，而它只在我們自己的 rootfs 讓解析器出錯時才會被攻破，所以歸入 R-a。
- S-b、S-c、S-e、S-f 與簽章中斷的保護，都隨著範圍調整歸到 #405。

**負向測試**：見 §13，每一列都有負對照。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | **不改**：節點的狀態、轉換、程式都沒有變 |
| 威脅模型 `255-threat-model.md` | 加上 F-108a、a′、b、c；§10 第 20 條加上 S-d、S-g、S-h，並註明 R-a 涵蓋 SBOM；TM-R39 加上「客戶可以向我們索取 SBOM，自行比對雜湊；Batman 原始碼的 SBOM（`release-scan`）是另一份」 |
| 安全架構 `security-architecture.md` | 改 §16「供應鏈」那一列；金鑰表與不變量都不改 |
| 階梯圖 | `108-ladders.mmd`；在 `405-ladders.mmd` 的 L5 加一行指過來 |
| `405-signed-boot-design-v3.md` §2.7、`405-trace.md` §12 | 6 個檔、`sums`、RS-R18、lint（和實作的 PR 一起改） |

**何時更新**：設計凍結時，在同一個 PR 裡把上面幾份一起改好；`lifecycle-states.md` 不改。

## 13. 測試（追溯表的雛形）

**fixture**：`tests/108/fixture/`，以二進位 commit 進 repo。內容：xz 壓縮的 squashfs（有 opkg、`kernel`、Go 套件、構造的 Go ELF、字元裝置、名為 `[` 的連結、檔名含空白、`.prerm-pkg`），加上 boot.img（三份 `start4`）與期望的 SBOM。

| 列 | 證明什麼 | 測試 | 負對照 |
|---|---|---|---|
| T-G1 | 真的 rootfs 列得完整 | firmware CI | 從 fixture 拿掉一個套件的 control → 元件數和 `status` 不符，rc 1 |
| T-G2 | 換暫存資料夾、換時區，結果相同 | fixture | 把序號改成隨機 → 結果不同 |
| T-G3 | 八條完整性規則各一例，都是 rc 1 | fixture 的變體 | 拿掉其中一道 → 那一例變成 rc 0 |
| T-G4 | 環境錯誤 → rc 2 | fixture | 拿掉 rc 對應 → 變成 rc 1 |
| T-G5 | 符合 CycloneDX schema | Batman `ci.yml` | 刪一個必填欄位 → 紅 |
| T-G7 | 收到訊號會清理，不跟著連結走 | 單元測試 | 改成用 `rmtree` → 外面的檔被刪 |
| T-SEC1–3 | 構造的 ELF、squashfs、boot.img | fixture 的變體 | 拿掉長度檢查、`-no-wildcards`、檔名檢查 |
| T-CI1 | 兩次比對真的會擋 | 注入非決定性 | 拿掉 `cmp` → 綠 |
| T-CI2 | Go 的集合與內容；`go-version-m.txt` 缺檔、空檔、格式不對都紅 | firmware CI | buildinfo 不對齊的 fixture → 紅；拿掉「缺檔就紅」→ 空清單也通過 |
| T-CI3 | fixture 等於期望 | CI | 期望改一個位元組 → 紅 |
| T-CI7 | 「build 成功、SBOM 失敗」的 run：新的 `check-firmware-ci.py` 讀 `completed` 的 run，用完整名稱認出 build 是綠的，印「build 成功，SBOM job 失敗」 | `test-firmware-ci-watch.py` | 今天的程式（只列 `status=success` 的 run）→ 找不到 run，印「Actions 被停」 |
| T-CI8 | ③ 的 PR 跑五塊板子的 workflow，全部綠；`repro-108` 手動跑也綠；`release-build` 在分支上手動觸發，結果是 ref-check 失敗，不是 `startup_failure` | ③ 的 PR 與兩次手動 run | 把 `SBOM` job 改成 `actions: read` → `startup_failure`（P5） |
| T-CI9 | `sums` 空、少一行、多一行、名字錯、雜湊不符 → 停下 | `check-release-attest-inputs.sh` 的單元測試 | 改成逐行迴圈 → 空的 `sums` 也通過 |
| T-CI10 | `sbom/` 裡有兩個檔或有連結 → 停下 | 同上 | 拿掉這條檢查 → 通過 |
| T-CI11 | `test-release-key-gate.sh` 與 `release-lint` 對新的 `build-firmware.yml` 照樣通過 | firmware CI | 把 `SBOM` job 移到 build job 之前 → 結構測試紅 |
| T-CI12 | 重跑第 N 次 attempt：attest 比的是同一個 attempt 的 `sums` 與產物 | 在 ③ 的 PR 上重跑失敗的 job 一次 | 不適用（這列記錄的是 GitHub 的行為；不符時 attest 會停下，T-CI9 涵蓋） |
| T-BB1 | 本機建置會產生 SBOM；產生器失敗 → 建置失敗 | `test-build-board-wbox.sh` | 拿掉這一步 → 沒有 SBOM 也通過 |
| T-BB2 | Pi 3 不跑產生器 | 同上 | 拿掉板子條件 → Pi 3 建置失敗 |
| T-BB3 | `test-release-key-gate.sh`、`test-prov-test-gate.sh` 對新的 `build-board.sh` 照樣通過 | firmware CI | 把新步驟插到 `--extract` 與 key gate 之間 → 結構測試紅 |
| T-RS0 | rs_fixture 產生 6 個檔；G4、G6 照新的數字 | RS | 回到 5 個 → R2 rc 2 |
| RS-R18-ok | 正確 → 通過 | RS | 從 `FILES` 拿掉 SBOM → rc 2 |
| RS-R18-missing | 缺 SBOM → rc 2 | RS | 拿掉 `FILES` 的檢查 → 走到 RS-R18 才失敗 |
| RS-R18-rootfs、-boot、-ver、-tool | 對應的那一項不符 → 拒簽 | RS | 把 r18 從 `CHECKS` 拿掉 → 被簽了 |
| RS-R18-json | 超過 16 MB、重複的鍵、NaN、非 UTF-8（含 UTF-16）、太深、兩個 SHA-256 → 拒 | RS | 逐項拿掉那道檢查 → 通過 |
| RS-R18-bytes | 驗過之後才換檔：`record()` 寫的仍是驗過的那份 bytes | RS | 改成重新讀檔 → 寫進去的是被換掉的檔 |
| RS-REC1 | `releases/<v>/sbom.cdx.json` 存在 | RS | 拿掉這一步 → 不存在 |
| T-RS-old | #405 版的 `release_sign` 收到 6 個檔 → 照常簽，不存 SBOM | RS | 不適用：這列記錄的是舊版的行為，作為降版時的依據 |
| RS-L1 | lint 在這些情況會拒：少了 SBOM subject、少了 attest 檢查、`sums` 不是來自 `jobs.build`、沒經 `env:`、`SBOM` job 有多餘的權限、`SBOM` job 的文字出現 `secrets`（任何寫法）、attest 的 checkout 指定了 `ref` 或 `repository`、沒設 `persist-credentials: false` | RS（⑥） | 拿掉 lint → 通過；用 `toJSON(secrets)` 測舊的字面比對 → 漏掉 |
| T-REC1 | 雜湊不符 → 拒 | 單元測試 | 拿掉比對 → 寫入 |
| T-REC2 | 舊格式或 `fast-build` 的更新包 → rc 2 | 單元測試 | 拿掉「沒有 `boot.img`」的檢查 → 寫進一份錯的紀錄 |
| T-REC3 | 版本字串造成路徑穿越 → 拒 | 單元測試 | 拿掉白名單 → 寫到 `field/` 外面 |
| T-REC4 | 目錄已存在 → 拒 | 單元測試 | 改成覆蓋 → 舊的不見了 |
| T-REC5 | tar 超過上限、成員不對、有連結、缺成員 → 拒 | 單元測試 | 逐項拿掉 |
| T-CVE1 | 比對結果、掃不到的數量 | 第一次跑；數字記到 #108 | 不適用：這是量基準的一次，不是判斷對錯 |
| T-CVE2 | 拿不到資料庫、逾時、太舊 → 紅 | 錯的網址、很短的逾時、舊的資料庫 | 改成忽略 → 綠 |
| T-CVE3 | canary 沒掃到 CVE → 紅 | 把 canary 的 CPE 拿掉 | 拿掉 canary 檢查 → 綠 |
| T-CVE4 | 一份 SBOM 都沒有 → 紅 | 空的狀態 | 拿掉這條 → 綠 |
| T-CVE5 | 摘要列出涵蓋的版本與出處；只算 jsonl 裡有的 `releases` | 第一次跑；加一個 jsonl 沒有的 `releases/x` | 拿掉 jsonl 的條件 → `x` 被算進去 |
| T-S1 | SBOM 不含秘密 | 單元測試 | fixture 放一把假私鑰 → 紅 |
| T-CVE8 | `collect` 的自我檢查：`scan` 有權限、`uses:` 沒釘、有 cache 步驟、grype 沒驗 SHA → 紅 | 單元測試（用改壞的 workflow 文字） | 拿掉自我檢查 → 綠 |
| T-CVE9 | 擁有者改 `cve-report.yml` 的 PR 跑同一個檢查 | Batman-P 的 PR 一次 | 不適用：這是同一支檢查在 PR 上的接線 |
| T-CI14 | C9a 表格的每一列各一個假 run | `test-firmware-ci-watch.py` | 拿掉「SBOM 不存在 = 涵蓋」→ ②→③ 之間的 run 被判成不涵蓋 |
| T-REC7 | 版本以 `.` 開頭、含 `/`、不是數字開頭 → 拒 | 單元測試 | 改回舊的白名單 → 寫出隱藏資料夾 |
| T-CVE6 | `releases/<v>/sbom.cdx.json` 的雜湊和 jsonl 不同 → 那個版本紅；jsonl 沒有這個鍵 → 「沒有 SBOM」 | `collect` 的單元測試 | 拿掉雜湊比對 → 被換過的 SBOM 照樣送去掃 |
| T-CVE7 | `scan`（`permissions: {}`）能下載產物、上傳報告、寫 summary；它的 token 讀 repo 得到 403 | Batman-P 實跑（下載與 403 已由 P7 驗過；上傳還沒實測） | 把 `scan` 的權限改成 `contents: read` → token 能讀 repo（200） |
| T-CI13 | 在拋棄式分支複製一份 `release-build.yml` 實跑：`sums` 經 `env:` 傳入、六個 subject、上傳清單都對 | firmware 的拋棄式分支 | 把 `sums` 改成空的 → attest 停下 |
| RS-REC2 | `releases/<v>/` 多出兩個檔；三份紀錄都有 `sha256["sbom.cdx.json"]` | RS | 從 `FILES` 拿掉 SBOM → 這兩個檔與這個鍵都沒有 |
| T-RS-old2 | 舊版寫的最後一筆紀錄（沒有那個鍵），新版的 R1 照樣能接受 | RS（用舊版寫的紀錄當 seed） | 改成要求一定有這個鍵 → R1 拒絕 |
| T-REC6 | 更新包 `metadata` 的 `release=` 和 SBOM 的版本不同 → 拒 | 單元測試 | 拿掉這個比對 → 寫入 |

## 14. 要擁有者決定或知道的

1. **今天現場的涵蓋率是零（照實告知）。** 要等下一次部署 ③ 之後建出來的版本，才會開始有資料。CI 建的版本，要在產物到期的 5 天內記錄；本機建置的不受這個限制。現場紀錄一律標「擁有者自述，未證明」。
2. **已決定（第七輪後）。** 報告拆成兩個 job；CI 產出的 SBOM 在公開 repo 裡 5 天內可以下載；報告放在 Batman-P 的 Actions 紀錄；③ 之後 feed pin 不能退回 ② 之前。將來如果設了必要檢查，SBOM 一紅就會擋住合併。
3. **報告的排程停了，不會有人發現（P-8）。** 私有 repo 的分鐘數用完，或 workflow 被停用，都不會有任何地方變紅。這次不加新機制；請每週看一次 Batman-P 的 Actions 頁面。
4. **「與簽章紀錄記載的雜湊相符」是什麼意思（P-3）。** 它證明的是兩份紀錄互相一致，不是 SBOM 為真；能寫 Batman-P 的人，可以同時改兩份。
5. **殘餘 S-g：擁有者 2026-12-16 接受。** 漏洞資料庫沒有簽章。被針對性刪掉的條目，不論刪多少，canary 都抓不到。報告不擋發版。
6. **殘餘 S-h：擁有者 2026-12-16 接受。** token 只在 `collect` 裡。剩下的風險有兩條：一是 checkout、`upload-artifact` 或 runner 映像被攻破，可以讀整個 Batman-P；二是被攻破的 `scan` 雖然讀不到 repo，但能偽造報告、把 SBOM 與漏洞清單送出去。

## 15. 不在本單

- 燒卡、OTS 映像、簽章中斷的保護、簽章電腦上的解析隔離（#405）。
- App 的 SBOM；CVE 門檻與 VEX；#151；#73。
- Dependency-Track；`release-scan` 的 actions 釘選；`fast-build` 的 SBOM。

## 16. 實作清單（第八輪的實作細節，各附測試）

- [ ] O-2：T-CI7 的假 `gh` 要能回答 `completed` 的列表；今天的程式找不到 run 時印的是「nothing was judged」，負對照照這個寫。
- [ ] O-9：「pin 退回 ② 之前」要有自己的一個測試（T-CI15：用 ② 之前的 pin 跑 PR，`SBOM` job 紅）；RS 的 G6 中 `gh` 的呼叫次數改成 6；G4 的檔名加上兩個新檔；T-CVE7 的上傳要實測。
- [ ] P-12：`sbom-record` 先讀 `metadata` 的 `format=` 判斷新舊格式，再檢查成員數，舊格式才會走到 rc 2（T-REC2）。
- [ ] P-13：C9 的 exit code 寫進程式說明；`collect` 的腳本放進 sparse 清單；jsonl 有壞行時整份報告紅；grype 設 `check-for-app-update: false`。
- [ ] v8 §0 列的實作細節：bytes 只讀一次、雜湊從同一份 bytes 算；`sbom-record` 先寫暫存資料夾再 rename；超長數字；tar 的 pax 標頭與 gzip bomb 上限；T-CI11、T-BB3 的負對照。
