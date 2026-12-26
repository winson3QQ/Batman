# #108 追溯表（韌體映像的 SBOM、第六個發版檔、CVE 報告）

設計：[`108-sbom-design-v9.md`](108-sbom-design-v9.md)（2026-12-14 凍結；殘餘 S-g、S-h 擁有者 2026-12-16 接受）。
審查：[`108-reviews/`](108-reviews/)（八輪，A–P）；停止規則的兩份整理：[`108-stop-round3.md`](108-stop-round3.md)、[`108-stop-round6.md`](108-stop-round6.md)。
CI 實測：[`108-ci-probe.md`](108-ci-probe.md)（P1–P7）。讀者：[`108-readers.txt`](108-readers.txt)（main `2ff8e3d` 重產）。
狀態圖：[`108-sbom-states.svg`](108-sbom-states.svg)；階梯圖：[`108-ladders.mmd`](108-ladders.mmd)（L8、L9）。
上一層：#108（成果三）→ #75。

**每一列**：設計的一條規則、狀態、轉換、失敗原因、介面契約、擁有權規則或安全主張 → 證明它的測試 → 負對照（拿掉這個改動、或在今天的 main 上，這個測試要 FAIL）。
**順序**：先有這張表；沒有測試的列是缺口，先寫測試、在今天的 main 上記下負對照，再寫產品程式。
**狀態欄**：`待寫` = 測試還沒寫；`已做` = 已有結果（附出處）；`不在本版` = 附原因。這一版的表裡**還沒有任何新測試寫好**，「負對照」欄寫的是預期，寫好時改成實際結果。

**合併順序**（設計 §4）：① #405（**已完成**：Batman #547 `5db5b88`、#555 `2ff8e3d`，firmware#48 `bf8db7c`，2026-12-16；#49、#50 待合）→ ② Batman → ③ firmware → ④ 擁有者第一次記錄 → ⑤ Batman-P `cve-report` → ⑥ Batman RS-L1 lint。②→③ 之間不發 `rel`。**③ 要等 firmware#49、#50 合併之後**（attest 與 `release-build.yml` 在 #50）。

**測試放哪裡**：
- **GE**：Batman `tests/108/image-sbom-108.sh`，跑 `scripts/lib/image_sbom.py` 對 `tests/108/fixture/`（二進位 fixture，設計 §13）與它的變體；Python 單元測試放 `tests/108/test_image_sbom.py`，由這支腳本呼叫。
- **REC**：Batman `tests/108/sbom-record-108.sh`（`scripts/sbom-record.py` 的單元測試，構造的 tar）。
- **WATCH**：Batman `scripts/test-firmware-ci-watch.py`（既有，擴充；假 `gh`）。
- **RS**：Batman `tests/405/release-sign-405.sh`（既有，擴充；`rs_fixture.py` 改成 6 個檔）。
- **AT**：firmware `scripts/test-check-release-attest-inputs.sh`（新）。
- **BB**：firmware `scripts/test-build-board-wbox.sh`（既有，擴充）；`test-release-key-gate.sh`、`test-prov-test-gate.sh`（既有，不改）。
- **FW-CI**：firmware 的 PR 與手動 run（真的 GitHub）。
- **COL**：Batman-P `tests/test-cve-collect.py`（`collect` 的 Python 檢查與 workflow 自我檢查的單元測試）。
- **P-RUN**：Batman-P 的真實 run（實跑 `cve-report.yml`）。

## 1. 狀態與轉換（設計 §7）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| ST1 | P0 → P1：build 與 `SBOM` job 都成功、`sums` 相符 → 證明六個檔 | T-CI13（拋棄式分支實跑 `release-build.yml`） | 把 `sums` 改成空的 → attest 停下 | ③ | 待寫 |
| ST2 | P0 → P0：任一項失敗 → 紅，不證明 | T-CI9、T-CI10（AT）；T-CI7（WATCH） | 見那幾列 | ③、② | 已寫（WATCH；AT 第五批，§16） |
| ST3 | P1 → P2：產物 5 天到期 | GitHub 的行為（`build-firmware.yml` 的 retention）；RS-R18-missing 涵蓋到期後的結果 | 不適用：記錄的是 GitHub 的行為 | — | 不在本版（平台行為，不寫測試） |
| ST4 | P1 → P3：R1–R18 全過、擁有者確認 → 簽章，紀錄多 SBOM | RS-R18-ok、RS-REC1、RS-REC2 | 從 `FILES` 拿掉 SBOM → rc 2；兩個檔與 `sha256` 鍵都沒有 | ② | 已寫（RS，§16）|
| ST5 | P1 → P1：任一列不過 → 拒簽，不寫任何東西 | RS-R18-rootfs／-boot／-ver／-tool／-json | 把 r18 從 `CHECKS` 拿掉 → 被簽了 | ② | 已寫（RS，§16）|
| ST6 | P2 → P2：要簽 → rc 2 | RS-R18-missing | 拿掉 `FILES` 的檢查 → 走到 RS-R18 才失敗 | ② | 已寫（RS，§16）|
| ST7 | P2 → P1：重建 → 新的 run（每個 run 各自成立） | RS-R18-rootfs（另一個 run 的 SBOM 描述另一份 rootfs → 拒） | 拿掉 rootfs 雜湊比對 → 收下別的 run 的 SBOM | ② | 已寫（RS，§16）|
| ST8 | 迴圈都要人觸發；死路 P2 的出路是重建 | 不需要測試：設計 §7 的閉環檢查（沒有自動迴圈） | 不適用 | — | 已做（設計 §7） |

## 2. 產生器（設計 §3.1、§3.3）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| G-rc0 | rc 0：SBOM 寫到 stdout，內容等於期望 | T-CI3（GE：fixture → 期望的 SBOM） | 期望改一個位元組 → 紅 | ② | 性質已寫（GE，§16）；逐位元組的期望檔要等實作後人工核對再加 |
| G-rule1 | 已安裝套件沒有 control 或版本不同 → rc 1 | T-G3 的第 1 例（GE） | 拿掉這條規則 → rc 0 | ② | 已寫（GE，§16）|
| G-rule2 | 元件裡的套件數 ≠ 已安裝數，或已安裝數 0 → rc 1 | T-G3 第 2 例；T-G1（從 fixture 拿掉一個 control） | 拿掉 → rc 0 | ② | 已寫（GE，§16）|
| G-rule3 | `Depends` 解不開 → rc 1 | T-G3 第 3 例 | 拿掉 → rc 0 | ② | 已寫（GE，§16）|
| G-rule4 | 一般檔不在任何 `.list`、也不在允許清單 → rc 1；允許清單恰好是 §3.3 的五類 | T-G3 第 4 例（放一個無主檔）；另一例：允許清單裡的五類各一檔 → rc 0 | 拿掉規則 → rc 0；允許清單多放一類 → 無主檔被放過 | ② | 已寫（GE，§16）|
| G-rule5 | 沒有 Go 程式、Go 程式解析失敗、Go 程式不屬任何套件 → rc 1 | T-G3 第 5 例（三個變體） | 拿掉 → rc 0 | ② | 已寫（GE，§16）|
| G-rule6 | kernel 版本不一致、GPU 韌體三份不一致、boot 裡有檔分不了類 → rc 1 | T-G3 第 6 例（三個變體） | 拿掉 → rc 0 | ② | 已寫（GE，§16）；2026-12-26 真實映像（本機建置 2.0.2-wsl.33）抓到 boot.img 的授權檔名是小寫（`copying.linux`、`licence.broadcom`），產生器只認大寫 → rc 1。修：授權檔規則不分大小寫；假資料改用真實檔名、加一例大寫照樣 rc 0；負對照 `tests/108/test_image_sbom.pre-case-0414646e.txt`（51 例 43 敗），修後 75/0，真實映像 rc 0 兩次相同 |
| G-rule7 | 戳記缺了該有的鍵 → rc 1 | T-G3 第 7 例 | 拿掉 → rc 0 | ② | 已寫（GE，§16）|
| G-rule8 | 拆檔檢查不過（`..`、絕對路徑、重複、控制字元、` -> `、萬用字元、項目數 > 20000、總大小 > 900 MB）→ rc 1 | T-G3 第 8 例；T-SEC2（GE，構造的 squashfs） | 拿掉 `-no-wildcards` 或清單檢查 → 抽出清單外的檔或 rc 0 | ② | 已寫（GE，§16）|
| G-rc2 | 環境錯誤（讀不到檔、`unsquashfs` < 4.6、沒有 mtools、空間不足）→ rc 2，stdout 空 | T-G4（GE） | 拿掉 rc 對應 → 變成 rc 1 | ② | 已寫（GE，§16）|
| G-det | 換暫存資料夾、換時區，結果逐位元組相同；序號由內容推導 | T-G2（GE） | 把序號改成隨機 → 結果不同 | ② | 已寫（GE，§16）|
| G-schema | 符合 CycloneDX 1.6 schema | T-G5（`test_image_sbom.py` G-schema，CI job `sbom-108`） | 同一次執行裡，改壞的副本（hash alg `SHA256`、不存在的 type）必須有錯 | ② | 已寫（`a7c5ace`，§16） |
| G-elf | 構造的 Go ELF（長度欄位亂寫）不讓解析器讀越界 | T-SEC1（GE） | 拿掉長度檢查 → 例外或讀越界 | ② | 已寫（GE，§16）|
| G-boot | boot.img 檔名不合 `^[A-Za-z0-9._/-]+$` → rc 1；用 `mcopy -n … -` 讀到 stdout | T-SEC3（GE） | 拿掉檔名檢查 → 收下怪檔名 | ② | 已寫（GE，§16）|
| G-lstat | 抽出的檔用 `lstat` 核對清單與大小；`O_NOFOLLOW`；不抽連結 | T-SEC2 的連結變體（名為 `[` 的連結、指向外面的連結） | 改成一般 `open` → 跟著連結讀到外面 | ② | 已寫（GE，§16）|
| G-out | 輸出的 `metadata.component.hashes` 恰好一個 SHA-256 = rootfs；`boot.img` 子元件帶自己的雜湊；`tools` 恰好一個 `image_sbom.py`，版本 = 40 hex commit | T-CI3 的期望檔；RS-R18-* 讀的就是這幾個欄位 | 期望改一個欄位 → 紅 | ② | 已寫（GE，§16）|
| G-ascii | 全部 ASCII、排序過 | T-G2 + 一個含非 ASCII 檔名的 fixture 變體 → 轉義後仍是 ASCII | 拿掉 `ensure_ascii` → 非 ASCII 位元組出現 | ② | 已寫（GE，§16）|
| G-secret | SBOM 不含秘密（只列名稱、版本、雜湊，不讀檔內容進 SBOM） | T-S1（GE：fixture 放一把假私鑰） | 把檔內容寫進 SBOM → 紅 | ② | 已寫（GE，§16）|

## 3. 介面契約（設計 §6a）

| 列 | 契約 | 讀者（跨元件） | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|---|
| C1 | SBOM 格式（§3.1） | RS-R18、`sbom-record`、grype | RS-R18-*、T-REC1、T-REC6、T-CVE1 | 見那幾列 | ②、⑤ | 待寫 |
| C2 | 產生器命令列 `--rootfs --bootimg --batman-commit [--go-list]`、rc 0/1/2 | firmware CI `SBOM` job、`build-board.sh` | T-G3、T-G4（GE）；T-BB1（BB 呼叫真的命令列） | 改參數名 → BB 紅 | ②、③ | T-BB1 已寫（第五批，§16）；T-G3、T-G4 見 GE |
| C3 | opkg、buildinfo、boot.img、戳記的格式 | 產生器 | T-G1（真的 rootfs：firmware CI 上跑一次）；T-CI2 | 拿掉一個 control → rc 1 | ③ | 待寫 |
| C4 | `sums`：恰好五行、名字集合固定、雜湊等於 `out/` | attest（`check-release-attest-inputs.sh`） | T-CI9（AT） | 改成逐行迴圈 → 空的 `sums` 也通過 | ③ | 實作＋通過（firmware#61 `5cfc6b8`：AT 55/55） |
| C5 | RS-R18 只讀 JSON（§3.5） | `release_sign` | RS-R18-* | 見第 5 節 | ② | 已寫（RS，§16）|
| C6 | `sbom-record` 的輸入（§3.6） | `sbom-record` | T-REC1–T-REC7 | 見第 6 節 | ② | 已寫（REC，§16）|
| C7 | `field/<v>-<sha12>/record.json`：`provenance: owner-declared (unattested)` | 報告的 `collect` | T-CVE5（COL：壞掉的那一份標紅，其他照掃） | 拿掉逐份處理 → 一份壞整份停 | ⑤ | 已寫（COL 第六批，§16） |
| C8 | 被呼叫 workflow 的結論 → `ci-pr-verdict gate` | `build-pr-bcm2711.yml` | T-CI8（FW-CI） | `SBOM` job 改成 `actions: read` → `startup_failure`（P5 已實測） | ③ | 待寫 |
| C9 | job 名稱用完整名稱比對；C9a 判定表 | `check-firmware-ci.py` → `firmware-ci-watch.yml`（只讀 rc） | T-CI7、T-CI14（WATCH，第 7 節） | 今天的程式（只列 `status=success`、前綴比對） | ② | 已寫（WATCH，§16）|
| C10 | 讀全文的檢查（`lint_workflows`、`release-lint`、`test-release-key-gate.sh`） | firmware CI | T-CI11（FW-CI） | 把 `SBOM` job 移到 build job 之前 → 結構測試紅 | ③ | 待寫 |
| C11 | `go-version-m.txt`：staged go 的原始輸出、路徑相對 rootfs 根、只在 `ekh-bcm2711`、在 `firmware-ekh-bcm2711` 產物裡、不在 `sums` | `SBOM` job | T-CI2（FW-CI + GE 的缺檔、空檔、格式錯變體） | 拿掉「缺檔就紅」→ 空清單也通過 | ③ | 實作（firmware#61）；仍欠 CI 實跑（T-CI2） |
| C12 | `releases/<v>/sbom.cdx.json` 的雜湊 = jsonl 的 `sha256["sbom.cdx.json"]`；§3.6 的五種情況 | 報告的 `collect` | T-CVE6（COL，五種情況各一例） | 拿掉雜湊比對 → 被換過的 SBOM 照樣送去掃 | ⑤ | 已寫（COL 第六批，§16） |
| C13 | `collect` → `scan` 的產物（SBOM、canary、設定、清單）（B-108a） | `scan` | T-CVE7（P-RUN）；COL：清單和檔案對不上 → 紅 | 把 `scan` 的權限改成 `contents: read` → token 讀 repo 得到 200 | ⑤ | 部分：`collect` 寫出的清單與 `sbom/` 一致已寫（COL 第六批）；`scan` 端「清單和檔案對不上 → 紅」與 T-CVE7 待寫（下載與 403 已由 P7 驗過；上傳未測） |
| C-R1 | 新紀錄多一個 `sha256` 鍵；R1 逐字比對兩份紀錄仍相等；舊版寫的紀錄（沒有這個鍵）R1 照樣接受 | `release_sign` R1 | T-RS-old2（RS，用舊版寫的紀錄當 seed） | 改成要求一定有這個鍵 → R1 拒絕 | ② | 已寫（RS，§16）|
| C-RS-old | 舊版 `release_sign` 收到 6 個檔：照常簽、不存 SBOM | 舊版 `release_sign` | T-RS-old（RS，記錄舊版行為） | 不適用：記錄的是舊版的行為 | ② | 已寫（RS，§16）|

## 4. firmware CI 與本機建置（設計 §3.2、§3.4）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| CI-det | `SBOM` job 產生兩次並比對 | T-CI1（FW-CI，注入非決定性） | 拿掉 `cmp` → 綠 | ③ | 實作（firmware#61）；仍欠 CI 實跑（T-CI1） |
| CI-go | Go 的集合（buildinfo 列出的程式）= SBOM 裡的 Go 程式 | T-CI2 | buildinfo 不對齊的 fixture → 紅 | ③ | 已寫（GE，§16）|
| CI-perm | `SBOM` job 只有 `contents: read`、不用 secret | T-CI8 + RS-L1（⑥） | 改成 `actions: read` → `startup_failure`（P5） | ③、⑥ | 實作（firmware#61，`contents: read`、無 secret）；仍欠 CI 實跑（T-CI8）與 RS-L1（⑥） |
| CI-order | `SBOM` job 寫在 build job 之後；第一個 `- name: Upload` 仍是 build job 的 | T-CI11、T-BB3 | 移到前面 → `test-release-key-gate.sh` 紅 | ③ | 實作（firmware#61）；結構測試 T-BB3 過；仍欠 CI 實跑（T-CI11） |
| CI-other | 其他板子：條件不成立，`SBOM` job 跳過，`sums` 空 | T-CI8（五塊板子的 workflow 都綠） | 拿掉板子條件 → Pi 3 的 `SBOM` 紅 | ③ | 實作（firmware#61）；仍欠 CI 實跑（T-CI8） |
| CI-pin | ③ 之後 pin 不能退回 ② 之前：`SBOM` job 紅 | T-CI15（FW-CI：用 ② 之前的 pin 跑 PR） | 不適用：這列本身就是「退回會紅」 | ③ | 待寫 |
| CI-retry | 重跑第 N 次 attempt：attest 比同一個 attempt 的 `sums` 與產物 | T-CI12（在 ③ 的 PR 上重跑一次） | 不適用：記錄 GitHub 的行為；不符時 T-CI9 涵蓋 | ③ | 待寫 |
| AT-sums | attest 先 checkout 同一 commit，再下載產物（到 checkout 之外），從 checkout 跑檢查；`sums` 經 `env:` | T-CI13、RS-L1 | `sums` 改成不經 `env:` → lint 拒 | ③、⑥ | 實作（firmware#61）；仍欠 T-CI13 與 RS-L1（⑥） |
| AT-dir | `sbom/` 只能有一個一般檔 `sbom.cdx.json` | T-CI10（AT） | 拿掉這條 → 兩個檔或連結也通過 | ③ | 實作＋通過（firmware#61：AT 55/55） |
| AT-six | 全部通過才證明六個檔；上傳清單與 `SHA256SUMS.release` 包含 SBOM | T-CI13 | 少一個 subject → RS-L1 拒 | ③ | 實作（firmware#61；`release-ekh-bcm2711` 只放六個簽章檔以符合 #405 B 的 `fetch`，`SHA256SUMS.release` 另成產物 `release-sums-ekh-bcm2711`）；仍欠 T-CI13 |
| BB-gen | 本機建置只對 `ekh-bcm2711` 產生 SBOM，失敗就讓建置失敗 | T-BB1、T-BB2（BB） | 拿掉這一步 → 沒有 SBOM 也通過；拿掉板子條件 → Pi 3 失敗 | ③ | 實作＋通過（firmware#61：BB 31/31） |
| BB-gates | `test-release-key-gate.sh`、`test-prov-test-gate.sh` 對新的 `build-board.sh` 照樣通過 | T-BB3 | 把新步驟插到 `--extract` 與 key gate 之間 → 紅 | ③ | 實作＋通過（firmware#61：BB 31/31、release-key-gate 38/38） |

## 5. 發版：第六個檔與 RS-R18（設計 §3.5）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| RS-files | `FILES` 有 6 個；rs_fixture 產生 6 個；G4、G6 照新數字（G6 的 `gh` 呼叫 6 次） | T-RS0 | 回到 5 個 → R2 rc 2 | ② | 已寫（RS，§16）|
| RS-ok | 正確 → 通過 | RS-R18-ok | 從 `FILES` 拿掉 SBOM → rc 2 | ② | 已寫（RS，§16）|
| RS-missing | 缺 SBOM → rc 2 | RS-R18-missing | 拿掉 `FILES` 的檢查 → 走到 RS-R18 才失敗 | ② | 已寫（RS，§16）|
| RS-match | rootfs、boot、版本、工具各一項不符 → 拒簽 | RS-R18-rootfs／-boot／-ver／-tool | 把 r18 從 `CHECKS` 拿掉 → 被簽了 | ② | 已寫（RS，§16）|
| RS-json | > 16 MB、重複鍵、NaN／Infinity、非 UTF-8（含 UTF-16）、深度 > 64、兩個 SHA-256、超長數字 → 拒 | RS-R18-json（逐項一例） | 逐項拿掉那道檢查 → 通過 | ② | 已寫（RS，§16）|
| RS-order | RS-R18 排在 R6、R8、R9 之後、`r1_confirm` 之前 | RS：R6 失敗時不跑 R18（訊息只有 R6） | 把 r18 移到 R6 前 → 用未驗過的雜湊比對 | ② | 已寫（RS，§16）|
| RS-bytes | bytes 只讀一次；驗過之後換檔，`record()` 寫的仍是驗過的那份 | RS-R18-bytes | 改成重新讀檔 → 寫進被換掉的檔 | ② | 已寫（RS，§16）|
| RS-rec | `record()` 多寫 `releases/<v>/sbom.cdx.json`、`attestation-sbom.cdx.json.json`；三份紀錄多 `sha256["sbom.cdx.json"]` | RS-REC1、RS-REC2 | 拿掉這一步 → 不存在 | ② | 已寫（RS，§16）|
| RS-L1 | lint（§13 RS-L1 列出的八種情況）都拒 | RS-L1（⑥） | 拿掉 lint → 通過；用 `toJSON(secrets)` 測舊的字面比對 → 漏掉 | ⑥ | 待寫 |

## 6. `sbom-record`（設計 §3.6）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| REC-hash | SBOM 的兩個雜湊 = 更新包裡的實際雜湊 = `SHA256SUMS` 記載的值 | T-REC1 | 拿掉比對 → 寫入 | ② | 已寫（REC，§16）|
| REC-old | 先讀 `metadata` 的 `format=`；舊格式或 `fast-build` → rc 2「這個建置沒有 SBOM」 | T-REC2 | 拿掉「沒有 `boot.img`」的檢查 → 寫進錯的紀錄 | ② | 已寫（REC，§16）|
| REC-path | version 白名單 `^[0-9][0-9A-Za-z.+_-]{0,79}$`；resolve 後在 `field/` 底下 | T-REC3、T-REC7 | 拿掉白名單 → 寫到 `field/` 外面或隱藏資料夾 | ② | 已寫（REC，§16）|
| REC-exist | 目錄已存在 → 拒 | T-REC4 | 改成覆蓋 → 舊的不見 | ② | 已寫（REC，§16）|
| REC-tar | 上限（1 GB、解壓 2 GB、成員 16、pax 64 KB、`SHA256SUMS` 64 KB、gzip bomb）、第一個成員是 `SHA256SUMS`、連結、重複、`..`、絕對路徑、缺 `root.squashfs`／`boot.img` → 拒 | T-REC5（逐項一例） | 逐項拿掉 | ② | 已寫（REC，§16）|
| REC-rel | `metadata` 的 `release=` ≠ SBOM 版本 → 拒 | T-REC6 | 拿掉比對 → 寫入 | ② | 已寫（REC，§16）|
| REC-atomic | 先寫暫存資料夾再 rename；中斷時只會留下暫存資料夾，不會有半個 `field/<v>-<sha12>/` | REC：在 rename 前讓它結束（故障注入）→ `field/` 底下沒有新資料夾 | 改成直接寫最終路徑 → 留下半個資料夾 | ② | 待寫 |
| REC-prov | `record.json` 寫 `provenance: owner-declared (unattested)`；不呼叫 `gh`、不解開任何東西 | REC：讀 `record.json`；在沒有 `gh` 的 PATH 下照樣成功 | 拿掉出處欄位 → 紅 | ② | 已寫（REC，§16）|

## 7. `check-firmware-ci.py` 的判定表 C9a（設計 §2a）

| 列 | build job | `… / SBOM ekh-bcm2711` | 判定 | rc | 測試（WATCH 的假 run） | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|---|---|---|
| W1 | success | success | 涵蓋 | 0 | T-CI14 第 1 例 | — | ② | 已寫（WATCH，§16）|
| W2 | success | 不存在（②→③ 之間） | 涵蓋 | 0 | T-CI14 第 2 例 | 拿掉「SBOM 不存在 = 涵蓋」→ 判成不涵蓋 | ② | 已寫（WATCH，§16）|
| W3 | success | failure、cancelled | 不涵蓋 | 1 | T-CI7、T-CI14 第 3 例（印「build passed but the SBOM job …」） | 今天的程式只列 `status=success` → 找不到 run，印「nothing was judged」（O-2） | ② | 已寫（WATCH，§16）|
| W4 | success | skipped | 不涵蓋 | 1 | T-CI14 第 4 例 | 把 skipped 當涵蓋 → rc 0 | ② | 已寫（WATCH，§16）|
| W5 | failure／cancelled／skipped | 任何 | 看下一個 run | — | T-CI14 第 5 例（第一個 run 失敗、第二個涵蓋 → rc 0） | 改成只看第一個 → rc 1 | ② | 已寫（WATCH，§16）|
| W6 | 100 個 run 裡都沒有 | — | 不涵蓋 | 1 | T-CI14 第 6 例；「Actions 可能被停」只在最新 run 比 pin 舊時才印 | 一律印那段提示 → 訊息錯 | ② | 已寫（WATCH，§16）|
| W7 | 讀不到、格式不對 | — | 不涵蓋 | 1 | T-CI14 第 7 例 | 吞掉例外 → rc 0 | ② | 已寫（WATCH，§16）|
| W8 | job 名稱用完整名稱 `Build ekh-bcm2711 / Build ekh-bcm2711`；`BUILD_JOB` 的預設值與測試一起改；exit code 寫進程式說明（P-13） | T-CI14：有一個名為 `Build ekh-bcm2711 / SBOM ekh-bcm2711` 的 success job、build job 失敗 → 不涵蓋 | 前綴比對 → 把 SBOM job 當成 build → rc 0 | ② | 已寫（WATCH，§16）|

## 8. Batman-P 的報告（設計 §3.6）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| R-self | `collect` 每次先自我檢查 workflow：`scan` 是 `permissions: {}`、`uses:` 釘 40 hex、沒有 cache 步驟、grype 驗 SHA-256 | T-CVE8（COL，改壞的 workflow 文字） | 拿掉自我檢查 → 綠 | ⑤ | 已寫（COL 第六批，§16） |
| R-self-pr | 擁有者改 `cve-report.yml` 的 PR 跑同一個檢查 | T-CVE9（P-RUN 一次） | 不適用：同一支檢查的接線 | ⑤ | 待寫 |
| R-sparse | sparse 只取 `releases/`、`field/`、jsonl、canary、grype 設定、`collect` 的腳本；`persist-credentials: false` | T-CVE8 的一項 | 拿掉 sparse → 自我檢查紅 | ⑤ | 已寫（COL 第六批，§16） |
| R-jsonl | jsonl 有壞行或同版本重複 → 整份報告紅 | COL | 跳過壞行 → 綠 | ⑤ | 已寫（COL 第六批，§16） |
| R-five | C12 的五種情況（相符／不符／沒有鍵且 ② 前／沒有鍵且 ② 後／有鍵沒檔／有檔沒 jsonl） | T-CVE6、T-CVE5 | 拿掉 jsonl 的條件 → 沒記錄的 `releases/x` 被算進去 | ⑤ | 已寫（COL 第六批，§16） |
| R-nojsonl | 沒有 jsonl（第一筆只有 `field/`）→ 只掃 `field/` | COL | 沒有 jsonl 就整份紅 → 第一次記錄後報告仍紅 | ⑤ | 已寫（COL 第六批，§16） |
| R-grype | grype 釘版本、驗 SHA-256 才執行；`-c` 設定檔；`check-for-app-update: false` | T-CVE8 + P-RUN | 換一個 SHA → 不執行、紅 | ⑤ | workflow 部分已寫（T-CVE8，COL 第六批）；`check-for-app-update: false` 與實跑待寫（P-RUN） |
| R-red | grype 失敗、拿不到資料庫、逾時、資料庫太舊 → 紅 | T-CVE2（錯網址、短逾時、舊資料庫） | 改成忽略 → 綠 | ⑤ | 待寫 |
| R-canary | canary 沒掃到 CVE → 紅 | T-CVE3（拿掉 canary 的 CPE） | 拿掉 canary 檢查 → 綠 | ⑤ | 待寫 |
| R-empty | 一份 SBOM 都沒有、某份 0 個元件 → 紅 | T-CVE4 | 拿掉這條 → 綠 | ⑤ | 已寫（COL 第六批，§16） |
| R-summary | 摘要列出版本、sha12、出處（`releases`：「與簽章紀錄記載的雜湊相符」；`field`：「擁有者自述」），並寫「沒有記錄的版本是未知」 | T-CVE5 | 拿掉出處欄 → 紅 | ⑤ | 已寫（COL 第六批，§16） |
| R-perm | `collect`：`contents: read`；`scan`：`{}`，token 讀 repo 403；能下載、上傳報告、寫 summary | T-CVE7（P-RUN） | `scan` 給 `contents: read` → 200 | ⑤ | 待寫（P7 已驗下載與 403） |
| R-base | 第一次跑：比對結果與掃不到的數量記到 #108 | T-CVE1 | 不適用：量基準 | ⑤ | 待寫 |

## 9. 擁有權（設計 §6）

| 列 | 規則 | 測試 | 狀態 |
|---|---|---|---|
| O1 | CI 的 `sbom.cdx.json` 只有 `SBOM` job 寫；被別的 job 覆蓋會被 `sums` 抓到 | P2、P3（已實測）；T-CI9 | P2、P3 已做；T-CI9 已寫（第五批） |
| O2 | `sums` 只有 build job 寫，經 `workflow_call.outputs` | P1（已實測）；T-CI13 | P1 已做；T-CI13 待寫 |
| O3 | Batman-P `releases/<v>/` 只有 `record()` 寫；`field/` 只有 `sbom-record` 寫；commit 與 push 只有擁有者 | RS-REC1；T-REC4；人工（擁有者的程序） | 待寫 |
| O4 | 報告只有 `scan` 寫；`collect` 的產物只有 `collect` 寫 | T-CVE7 | 待寫 |
| O5 | `go-version-m.txt` 只有 build job 寫 | T-CI2 | 待寫 |
| O6 | Actions cache：`SBOM` job 不使用 cache；`rel` 不還原 cache（`build-firmware.yml:84`） | RS-L1（`SBOM` job 沒有 cache 步驟）；`lint_workflows`（既有，禁 cache） | 待寫 |
| O7 | 本單不碰 #255 session 的檔案 | 每個 PR 的 diff 檢查（`git diff --name-only` 不含 `app/`、`feed/batman-prov/`、`cmd/batman-provhelper`） | 待寫（每個 PR 一次） |

## 10. 生命週期（設計 §4）

| 列 | 路徑 | 測試 | 狀態 |
|---|---|---|---|
| L1 | 首次 `rel`：6 個檔 + `sums` + RS-R18 | RS-R18-ok | 已寫（RS，§16）|
| L2 | 首次本機建置：有 SBOM（只限 Pi 4） | T-BB1 | 已寫（BB 第五批，§16） |
| L3 | 報告第一次跑：在第一份紀錄之後 | T-CVE4 | 已寫（COL 第六批，§16） |
| L4 | 每個 PR、每個呼叫端照常啟動 | T-CI8 | 待寫 |
| L5 | 停止：不適用（一次性步驟） | 不適用 | 不在本版（沒有長駐程序） |
| L6 | 同 commit 再建一次：每個 run 各自成立 | RS-R18-rootfs | 已寫（RS，§16）|
| L7 | 重跑第 N 次 attempt | T-CI12 | 待寫 |
| L8 | 升級、OTA：SBOM 不進更新包 | RS 既有（R7 的 `MEMBERS` 不變） | 已做（#555 的 RS） |
| L9 | 降版：舊 `release-sign` 收到 6 個檔 | T-RS-old | 已寫（RS，§16）|
| L10 | 降版：新 `release-sign` 收到 5 個檔 → rc 2 | RS-R18-missing | 已寫（RS，§16）|
| L11 | 降版：pin 退回 ② 之前 → `SBOM` job 紅 | T-CI15 | 待寫 |
| L12 | 當機：rc 1 或 2，stdout 空 | T-G7 | 待寫 |
| L13 | 斷電：產生器留下名字隨機的暫存資料夾；簽章照 #405 | T-G7（暫存資料夾名字隨機、下一次不撞名） | 待寫 |
| L14 | 依賴不回應：每一步逾時 | T-CVE2；firmware CI 每步 `timeout-minutes`（RS-L1 檢查） | 待寫 |
| L15 | 報告排程停了：沒有地方變紅（擁有者每週看 Actions） | 不適用：告知事項，沒有新機制（設計 §14 第 3 點） | 不在本版（擁有者決定不加機制） |
| L16 | 產生器壞掉：Pi 4 的 PR gate 紅；watch 印「SBOM 失敗」 | T-CI7 | 已寫（WATCH，§16）|
| L17 | 平台：只有 CI 與本機建置跑產生器；簽章電腦只讀 JSON | T-BB1；RS（`release_sign` 不 import `image_sbom`） | T-BB1 已寫（第五批）；RS 部分待寫 |
| L18 | 合併順序 ①→⑥；②→③ 之間不發 `rel` | 文件；W2（②→③ 之間的 run 判為涵蓋） | ① 已做；其餘待寫 |

## 11. 中斷（設計 §9）

| 列 | 中斷 | 留下什麼 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|---|
| I1 | 產生器收到 TERM／INT／HUP、或例外 | 子程序先收掉，`finally` 清理暫存資料夾（不跟著連結走），rc 1 | T-G7（GE：送 TERM；暫存資料夾裡放一個指向外面的連結） | 改成 `rmtree` → 外面的檔被刪 | 已寫（GE，§16）|
| I2 | PIPE（讀的人先走） | 只輸出一半，rc ≠ 0 | T-G7 的 PIPE 例（`| head -c 100`） | 吞掉 `BrokenPipeError` → rc 0 | 已寫（GE，§16）|
| I3 | 斷電 | 名字隨機的暫存資料夾；CI 每次新 runner | T-G7（名字隨機） | 固定名字 → 第二次撞名 | 待寫 |
| I4 | `sbom-record` 中斷 | 只有暫存資料夾，沒有半個最終資料夾 | REC-atomic | 見第 6 節 | 待寫 |
| I5 | attest 比對不過 | 什麼都不做 | T-CI9 | 見第 4 節 | 已寫（AT 第五批，§16） |
| I6 | 簽章中斷 | 照 #405 | 不在本單（#405 清單「簽章中斷後不得簽出第二份 S」） | — | 不在本版（#405） |

## 12. 安全主張（設計 §11、§6f）

| 列 | 主張 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| SEC1 | 簽章電腦只多一段有上限的 JSON 解析，不解析映像 | RS-R18-json；RS 的 SEC1（`unsquashfs`／mtools 包一層記錄器：有 R18 與 R18 換成空的兩次簽章，呼叫紀錄要完全相同，而且沒有任何工具拿到 SBOM） | 會用 `unsquashfs`／`mdir` 讀 SBOM 與 `boot.img` 的 R18 → 紀錄多出來 → 紅 | 已寫（②-5，§16）|
| SEC2 | 被攻破的 `SBOM` job 覆蓋產物 → `sums` 擋 | P2、P3（已實測）；T-CI9 | 拿掉 `sums` 比對 → 被覆蓋的產物被證明 | P2、P3 已做；T-CI9 已寫（第五批） |
| SEC3 | SBOM 描述另一份檔 → RS-R18 擋 | RS-R18-rootfs、-boot | 見第 5 節 | 已寫（RS，§16）|
| SEC4 | `SBOM` job 拿不到 `key-build`、`id-token` | RS-L1（沒有 `secrets`、權限只有 `contents: read`） | 見 RS-L1 | 待寫 |
| SEC5 | `sbom-record` 讀不可信的更新包只會拒絕 | T-REC5 | 見第 6 節 | 待寫 |
| SEC6 | 報告的 `scan` 讀不到 repo | T-CVE7（P7b 已驗 403） | `scan` 給權限 → 200 | P7 已做 |
| SEC7 | attest 的 checkout 不指定 `ref`／`repository`，`persist-credentials: false`，產物下載到 checkout 之外 | RS-L1 | 指定 `ref` → lint 拒 | 待寫 |
| SEC8 | 殘餘 R-a（SBOM 元件清單）、S-d（#73）、S-g、S-h（擁有者 2026-12-16 接受）、cache（歸 R-a） | 不寫測試：已接受的殘餘，寫在 `255-threat-model.md` §10 第 21 條 | 不適用 | 已做（擁有者決定） |

## 13. 假設（設計 §5）

| 列 | 假設 | 證據 | 實作時再驗 | 狀態 |
|---|---|---|---|---|
| A1 | opkg 資料完整 | 實測 581／581（firmware#50） | T-G1 在 ③ 的 CI 上 | 已做；T-G1 待寫 |
| A2、A3 | strip 過的 Go 程式保有 buildinfo；格式 | `check-go-toolchain.sh:7-8`；實測 16 個 | T-CI2 | 部分已做 |
| A4 | `-no-wildcards`、`-lln`、`-ef` | 審查 D 實測（4.6.1） | T-SEC2 | 已做 |
| A5–A8 | workflow_call outputs；產物可被覆蓋；權限；job 名稱 | P1–P6 | T-CI8、T-CI13 | 已做 |
| A9 | `rel` 不還原 cache | `build-firmware.yml:84` | RS-L1 | 已做（讀原始碼） |
| A10 | grype 能比對只有 CPE 的元件 | ⚠️ 未驗 | T-CVE1 + canary | 待驗 |
| A11 | grype v6 資料庫無簽章、`validate-age` 120 小時 | 審查 L 讀原始碼 | T-CVE2（舊資料庫） | 已做（讀原始碼） |
| A12 | 沒有權限的 job 拿得到產物；token 讀不到 repo | P7 | T-CVE7 的上傳部分 | 部分已做 |
| A13 | firmware main 沒有必要檢查 | `gh api` 404（2026-12-14） | 擁有者設了必要檢查時重看 | 已做 |
| A14 | 允許清單之外沒有無主檔 | 審查 B、E 重算 | T-G1 | 已做 |
| A15 | R1 的兩份紀錄由同一寫入者寫出 | `release_sign.py:320-321`、`:742-748` | T-RS-old2 | 已做（讀原始碼；行號在 main `2ff8e3d` 上重核） |

## 14. 實作清單（設計 §16）對到的列

| 清單項 | 對到 |
|---|---|
| O-2：T-CI7 的假 `gh` 回答 `completed` 列表；負對照照「nothing was judged」寫 | W3 |
| O-9：T-CI15；G6 的 `gh` 6 次；G4 檔名；T-CVE7 上傳實測 | CI-pin、RS-files、R-perm |
| P-12：`sbom-record` 先讀 `format=` 再數成員 | REC-old |
| P-13：C9 exit code 寫進說明；`collect` 腳本進 sparse；jsonl 壞行整份紅；`check-for-app-update: false` | W8、R-sparse、R-jsonl、R-grype |
| v8 §0：bytes 只讀一次；暫存再 rename；超長數字；pax 與 gzip bomb；T-CI11、T-BB3 的負對照 | RS-bytes、REC-atomic、RS-json、REC-tar、CI-order、BB-gates |

## 15. 不在本版

| 項目 | 原因 |
|---|---|
| 燒卡、OTS 映像、簽章中斷的保護、簽章電腦上的解析隔離 | #405（擁有者 2026-12-14 方案 A） |
| 現場紀錄的出處證明 | 擁有者決定：標「擁有者自述」 |
| `fast-build` 的 SBOM | 設計 §3.7 |
| CVE 擋關、VEX、App 的 SBOM、Dependency-Track | 設計 §3.7；門檻要等 T-CVE1 的基準數字 |
| 報告排程停擺的偵測 | 擁有者決定不加機制，每週看一次（設計 §14 第 3 點） |

## 16. 已寫的測試

> 本節提到的 commit 編號（如 `067dac1`、`4661c40`）是作者本機分支上的編號；這些工作合併成一個 commit 推上 GitHub，那些編號在 GitHub 上找不到，內容都在合併後的那一個 commit 裡。

**第一批（2026-12-16）：產生器 GE**
- 檔案：`tests/108/image-sbom-108.sh` → `tests/108/test_image_sbom.py`；fixture：`tests/108/fixture/fixapp`（arm64 Go 程式，`go1.26.4`，一個 main module、一個 replace 過的模組 `example.com/fixdep v0.1.0`；原始碼在 `tests/108/fixture/gosrc/`，用 `-trimpath -ldflags="-s -w -buildid="` 建）。rootfs 與 boot.img 由測試在執行時用 mksquashfs、mkfs.vfat、mtools 建出來，規格寫在測試檔裡；需要 Linux 與 squashfs-tools ≥ 4.6。
- 測試定下的讀法（設計沒有寫死、由測試決定）：stderr 每一行以 `image_sbom: ` 開頭、不得有 traceback，rc ≠ 0 時一定有訊息；元件名稱 `linux`（kernel8.img 的版本）、`raspberrypi-firmware`（VC_BUILD_ID_VERSION）、`stdlib`（`go1.26.4`）、Go 模組用模組路徑加 `pkg:golang` purl、opkg 套件用名稱加 Version、有 CPE-ID 就帶 `cpe`；stdout 是 `json.dumps(sort_keys=True, separators=(",", ":"), ensure_ascii=True)` 加一個換行；時間戳記 `BATMAN_BUILD_DATE` + `T00:00:00Z`。
- **負對照（main `2ff8e3d`，WSL）**：`FAIL generator present :: …/scripts/lib/image_sbom.py does not exist`、`108-GEN cases=1 fails=1`、rc 1。這是**弱的負對照**（只證明產生器不存在）；強的負對照（每一條規則拿掉時對應的那一例變 FAIL）要等實作後用突變版本做。
- **測試本身的檢查**：用兩個假的產生器跑完整一輪，確認每個 fixture 都建得出來、每一例都有跑：「一律 rc 2 加訊息」→ `cases=42 fails=34`（只過環境錯誤那幾例與 EPIPE）；「一律 rc 0 印 `{}`」→ `cases=64 fails=52`。兩者都整體紅。
- 還沒寫：T-G5（schema，Batman `ci.yml`）、T-CI3 的逐位元組期望檔、I3（暫存資料夾名字隨機）、T-G1 的真 rootfs（③ 的 CI）。

**第二批（2026-12-16）：`sbom-record` REC**
- 檔案：`tests/108/sbom-record-108.sh` → `tests/108/test_sbom_record.py`。更新包用 `tarfile` 照 `build-ab-payload.sh` 的排列建（新格式：`SHA256SUMS metadata boot.img boot.sig root.squashfs`；舊格式：`boot/…`），加上各種惡意變體。
- 測試定下的讀法：命令列 `--kind field --sbom S --payload P --repo R`；資料夾 `R/field/<SBOM 版本>-<更新包 SHA-256 前 12 碼>/`；rc 0 寫入、1 拒絕、2 這個建置沒有 SBOM 或環境錯；stderr 每行以 `sbom-record: ` 開頭；`record.json` 有 `provenance`、`payload_sha256`、`written`（UTC ISO 8601）；`sbom.cdx.json` 與輸入逐位元組相同。
- C1 的 JSON 規則（重複鍵、NaN、Infinity、UTF-16、非 UTF-8、深度 > 64、兩個 SHA-256、不是 CycloneDX、> 16 MB、5000 位數字）也在這裡測，和 RS-R18 同一套。
- 還沒寫：REC-atomic（rename 前中斷）——需要在寫入時注入失敗（例如很小的 tmpfs），留到實作時用 `unshare -rm` 加 tmpfs 做。

**兩批共用的規則（照 `tests/405` 的做法）**：拒絕類的案例，只在同一次執行裡「正確的輸入成功了」才算數；否則一律 FAIL（「正確輸入沒有成功，拒絕證明不了什麼」）。產生器的「成功」要求真的 SBOM（雜湊等於 fixture、版本等於戳記），不只 rc 0。

**負對照與測試自身的檢查（main `2ff8e3d`，WSL root）**：
- main：`108-GEN cases=1 fails=1`、`108-REC cases=1 fails=1`（工具不存在；弱的負對照）。
- 假的產生器「一律 rc 2」→ `cases=42 fails=40`；「一律 rc 0 印 `{}`」→ `cases=64 fails=53`。假的 `sbom-record`「一律 rc 1」→ `cases=54 fails=53`。三者都整體紅。

**第三批（2026-12-16）：發版 RS（第六個檔與 RS-R18）**
- 檔案：`tests/405/rs_fixture.py` 多產生 `art/sbom.cdx.json`（knob `sbom=none` = #108 之前的建置）；新案例在 `tests/405/rs-r18-108.inc.sh`，由 `tests/405/release-sign-405.sh` 在「nothing to check」之前 source 進來；既有的 G4 多兩個紀錄檔、G6 的 `gh` 呼叫次數改成 6（T-RS0）。
- 每個拒簽案例沿用 RS 的負對照：只把 `CHECKS["r18"]` 的拒簽拿掉，就要簽得出來或停在後面的列。
- T-RS-old2 由既有的 G8 涵蓋（seed 寫的紀錄 `sha256` 是空的、沒有 SBOM 的鍵，新版 R1 要照樣接受）；C-RS-old（舊版收到 6 個檔照常簽）由本批在 main 上的結果直接看到。
- **負對照（main `2ff8e3d` 的 `release_sign`，WSL，firmware checkout `2c6ac9d`）**：`RS 64 passed, 25 failed`。失敗的 25 個：G4（`sbom.cdx.json missing`）、G6（`5 of 6 calls`）、RS-REC1、RS-REC2（`0 of 3`）、RS-R18-missing（rc 0，簽了）、RS-R18 的 18 個拒簽案例全部 `got rc 0`（含 UTF-16、NaN、別的 rootfs）、RS-order（停在 `REFUSE R1: not confirmed`）、RS-R18-bytes（`recorded nothing`）。64 個通過的都是 #405 原有的案例。
- 還沒寫：RS-L1（lint，⑥）。

**第四批（2026-12-16）：`check-firmware-ci.py` 的判定表 WATCH**
- 檔案：`scripts/test-firmware-ci-watch.py`（改寫成 C9a 的版本，25 例，少於 25 例就整體 FAIL）。假 `gh` 只回答給定的網址：列 `status=completed&per_page=100`；build job 用完整名稱 `Build ekh-bcm2711 / Build ekh-bcm2711`，測試**不再設 `FW_BUILD_JOB`**，測的是程式自己的預設值（W8）。
- 測試定下的讀法：W2 的訊息含 `no SBOM job in this run`；W3 含 `build passed but the SBOM job`；W4 含 `SBOM job skipped on a whole build`；「Actions 可能被停」的提示（`may have stopped`）只在任何 workflow 最新的 run 比 pin 舊時印；job 沒有 conclusion → 讀不到（W7）。
- FAIL 判定只在同一次執行裡 W1（涵蓋）通過時才算數。
- **負對照（main `2ff8e3d` 的 `check-firmware-ci.py`，Windows Python）**：`firmware-ci-watch: 0 ok, 25 bad`——今天的程式問的是 `status=success&per_page=50`，假 `gh` 回答不了，每一例都變成「讀不到」；W1 不過，其餘一律不算數。

**第五批（2026-12-16）：firmware 的 attest 檢查 AT 與本機建置 BB**
- 位置：firmware 分支 `test/108-attest-bb`（`ddb846b`，從 firmware main `1708154` 開，未推）。
- AT：`scripts/test-check-release-attest-inputs.sh [SCRIPT]` → `scripts/check-release-attest-inputs.sh`。測試定下的讀法：`SUMS` 從環境進來，命令列 `OUT SBOM`；`sums` 每行是 Linux `sha256sum` 文字模式的格式 `<64 個小寫 hex><兩個空白><名字>`，恰好五行、可有一個結尾換行、不得有 CR，名字集合固定、順序不拘；名字指向 `OUT` 裡的一般檔（不是連結），雜湊相符；`OUT` 可以有其他檔（`go-version-m.txt`）；`SBOM` 恰好一個項目：非空的一般檔 `sbom.cdx.json`。拒絕 = rc 1、stderr 有一行以 `check-release-attest-inputs: ` 開頭、`OUT` 與 `SBOM` 一點都沒變；少參數 = rc 2。55 例（4 個正確例先跑，GOOD），少於 55 例整體 FAIL。
- BB：`scripts/test-build-board-sbom.sh [LIB [BUILD_BOARD]]` → `scripts/lib-sbom.sh` 的 `bb_sbom BOARD ROOTFS PAYLOAD OUTD FEED`。**與設計 §13 的差別**：設計寫的是擴充 `test-build-board-wbox.sh`；實際寫成獨立的檔，因為測的是另一個 lib（`lib-wbox.sh` 的測試以 lib 路徑為參數）。測試定下的讀法：只有板子名稱恰好是 `ekh-bcm2711` 才跑；`boot.img` 從更新包取；命令列 `--rootfs --bootimg --batman-commit <feed 的 HEAD>`，沒有 `--go-list`；stdout 原樣成為 `OUTD/sbom.cdx.json`；產生器 rc ≠ 0、rc 0 但沒輸出、更新包沒有 `boot.img`、feed 不是 git、沒有產生器 → 回傳非 0，`OUTD` 不留 `sbom.cdx.json`（連先前建置留下的也清掉）、不留暫存檔；TERM 時也一樣；不動呼叫端的 EXIT trap（`lib-wbox.sh` 靠它還原 feed）。`build-board.sh` 要 source `scripts/lib-sbom.sh`，整行呼叫一次（不能接 `||`），位置在 key gate 與「payload root.squashfs ==」之後、第 9、10 步之前；`build-firmware.yml` 要跑兩個 gate 測試與這個測試。31 例，少於 31 例整體 FAIL。
- T-BB3 的發現：既有的 `test-release-key-gate.sh` 與 `test-prov-test-gate.sh` 只檢查「extract 在 gate 之前」，把新步驟插到 extract 與 key gate 之間**它們照樣通過**（突變版 `release-key-gate tests: 38 ok, 0 bad`、`prov-test-gate build-board check: ok`）。擋住這種情形的是新測試的順序檢查。對加了呼叫的 `build-board.sh`（參考版），兩者也照樣通過（38/0、ok）。`test-prov-test-gate.sh` 只跑了它對 `build-board.sh` 的那一條檢查（整支要建 Go 程式）。
- **負對照（firmware main `1708154`，WSL）**：AT `no …/check-release-attest-inputs.sh`、`0 ok, 1 bad`（弱：腳本不存在）；BB `8 ok, 6 bad`（lib 不存在、沒有 source、沒有呼叫、順序找不到呼叫、CI 沒跑、只跑了 13 例）。
- **測試本身的檢查**（暫存區的參考版與突變版，不是產品）：AT 參考版 55/0；設計指定的負對照「逐行迴圈」→ 22 bad（空的、沒設的 `SUMS` 都 rc 0）；拿掉 `sbom/` 檢查 → 4 bad；一律拒絕 → 55 bad（GOOD 擋住）。BB 參考版 30 ok、1 bad（那 1 個是實作要加的 CI 行）；拿掉板子條件 → Pi 3 兩例紅；忽略 rc → 三例紅；直接寫進 `OUTD` → 四例紅（含 TERM）；呼叫移到 key gate 之前 → 順序紅；呼叫加 `|| true` → 呼叫檢查紅。
- 環境：要在 Linux 跑。Git Bash 的 `ln -s` 會複製檔案、`sha256sum` 預設寫 `*name`，連結的兩例在那裡判斷不了。
- 還沒寫：T-CI11（`test-release-key-gate.sh` 與 `release-lint` 對新的 `build-firmware.yml`）、T-CI13（拋棄式分支實跑 attest）、T-CI12（重跑 attempt），都要等 ③ 的實作。

**第六批（2026-12-16）：Batman-P 的 `collect` COL**
- 位置：Batman-P 分支 `test/108-cve-collect`（`f39307a`，從 Batman-P main `4ba792b` 開，未推）。檔案：`tests/test-cve-collect.py [SCRIPT]` → `scripts/cve-collect.py`。在 Linux 用 `python3 -I` 跑（有連結的案例）。75 例，少於 75 例整體 FAIL。
- 測試定下的讀法：
  - 兩個子命令：`self-check WORKFLOW`（rc 0／1）；`collect --records R --out O`（只要寫出了 `O` 就是 rc 0，個別的紅寫在清單裡，讓其他的照掃（C7）；環境錯 rc 2；`O` 不是空的就 rc 2 不動它）。stderr 每行以 `cve-collect: ` 開頭。
  - `O` 裡：`manifest.json`、`summary.md`、`canary.cdx.json`、`grype.yaml`、`sbom/`（恰好是狀態 ok 的那幾份，逐位元組相同）。清單（C13）：`verdict`（ok／red）、`reasons`、`entries`（`version`、`provenance` releases／field、`status` ok／red／no-sbom、ok 的有 `sha12` 與 `file`、red 的有 `reason`）。`sha12` 是 SBOM 檔本身的 SHA-256 前 12 碼。`scan` 在掃完 ok 的之後，看到 `verdict: red` 就讓整份報告紅。
  - **哪些版本必須有 SBOM**（擁有者 2026-12-16 決定）：版本 ≥ 2.2。v2.2 以前不會再正式簽名發版（v2.1 以開源快照公開），所以 jsonl 裡沒有 SBOM 鍵的紀錄：低於 2.2 標「沒有 SBOM」，2.2 以上標紅。版本用前面的數字段比較（`2.2.0-wsl.1` 是 (2,2,0)、`2.10` 大於 `2.2`），不用字串比較。這取代了原本「jsonl 第一筆帶鍵之後」的讀法。75 例（Batman-P `test/108-cve-collect` 第二個 commit）；檢查：參考版 74/1，舊的順序讀法 3 例紅，字串比較在 `2.10.0` 紅。
  - 每份 SBOM 的檢查：UTF-8 JSON 物件、沒有重複鍵、CycloneDX 1.6、`metadata.component.version` 等於該筆的版本、至少一個元件；連結一律拒。jsonl 每行要是物件、版本符合 `^[0-9][0-9A-Za-z.+_-]{0,79}$`、`sha256` 是物件。`field/` 的資料夾名稱要是 `<版本>-<sha12>`，sha12 等於 `record.json` 的 `payload_sha256` 前 12 碼。
  - 摘要每筆一行：版本、sha12，`releases` 寫「與簽章紀錄記載的雜湊相符」、`field` 寫「擁有者自述」、沒有 SBOM 的寫「沒有 SBOM」；另有一行「沒有記錄的版本是未知」。
  - 自我檢查：`scan` 恰好 `permissions: {}`；`collect` 恰好 `contents: read`；每個 `uses:` 釘 40 hex；沒有 `actions/cache`；`scan` 裡 `sha256sum -c` 在跑 `./grype` 之前、跑的那行有 `-c`；`collect` 的 checkout 有 `persist-credentials: false`，sparse 清單恰好是 `.github/workflows/cve-report.yml releases/ field/ sign-records.jsonl cve/ scripts/cve-collect.py`（設計 §3.6 的清單加上 workflow 自己，因為自我檢查要讀它）；看不懂的寫法（tab、flow style、空檔）一律拒。測試裡的參考 workflow 只是固定的文字，**repo 自己的 `cve-report.yml` 也要通過**（這一例在實作前是紅的）。
- **負對照（Batman-P main `4ba792b`，WSL）**：`script present — …/scripts/cve-collect.py does not exist`、`0 ok, 2 bad`（弱：腳本不存在）。
- **測試本身的檢查**（暫存區的參考版與突變版，不是產品）：參考版 68 ok、1 bad（那 1 個是 repo 還沒有 `cve-report.yml`）。設計指定的負對照都紅：拿掉 jsonl 的條件 → `releases/x` 被算進去（2 例紅）；拿掉雜湊比對 → 被換過的 SBOM 照樣送去掃（2 例紅）；跳過壞行 → 4 例紅；沒有 jsonl 就整份紅 → 1 例紅；拿掉「沒有可掃的」→ 2 例紅；拿掉自我檢查 → 18 例紅；拿掉出處文字 → 2 例紅；拿掉 sparse 檢查 → 2 例紅。
- 還沒寫：T-CVE2、T-CVE3（`scan` 端：資料庫、逾時、canary，要 grype 實跑）、T-CVE7、T-CVE9、T-CVE1（P-RUN）、`scan` 端的清單比對、`grype.yaml` 的 `check-for-app-update: false`。

**實作 ②-1（2026-12-16）：產生器 `scripts/lib/image_sbom.py`（`067dac1`，本機，未推）**
- 第一批測試 72 例全過（WSL）。8 個突變版（規則 1、4、5、6、8、抽取核對、`--go-list` 比對、訊號處理）各自讓對應的案例紅。
- 突變版抓出第一批測試的兩個漏洞，已補：拿掉「抽出來的檔要等於清單」時全部照過（I1 在抽取途中就中斷，走不到核對），補上「抽取多出一個檔」一例；「一個 Go 程式都沒有」那一例帶著 `--go-list`，清單比對先擋下，規則 5 本身沒測到，改成不帶。
- **真映像**（2.0.2-wsl.21 bench；2.0.3 以前沒有 `boot.img`，所以把更新包的 `boot/` 照 `make-boot-img.sh` 的做法裝進 FAT 映像）：rc 0，1447 個元件、16 個 Go 程式（全是 go1.26.4）、linux 6.6.138。修了四處，屬實作細節：
  1. opkg 說明文字裡「只有空白的一行」是接續，不是段落分隔；
  2. libc 的 Status 是 `install hold installed`，改看第三個字（狀態）；
  3. 規則 4 的允許清單加上 `stamp-batman-build.sh` 寫的三個檔：`usr/share/batman/release-root.pub`、`release-min-serial`、`lab-authorized-keys`（設計 §3.3 第 4 條的清單漏了它們），加一例確認同一個資料夾的其他檔仍然拒；
  4. FAT 讀回來的 `overlays/README` 是小寫。
- 還沒做：真的 2.0.3 `boot.img`（要等第一個 2.0.3 建置）。

**實作 ②-2、⑤（2026-12-16，本機，未推）**
- `scripts/sbom-record.py` 與共用的 `scripts/lib/sbom_json.py`（C1 規則只寫一次，RS-R18 之後用同一份；`4661c40`）：第二批 53 例全過。10 個突變版裡 6 個讓對應案例紅；4 個照過，因為還有第二道檢查會擋（`field/` 是連結：realpath 檢查；`SHA256SUMS` 不符：逐行比對；非一般檔成員、資料夾已存在：讀取或 rename 失敗，rc 1，什麼都沒寫）。
- T-G5（`a7c5ace`）：CycloneDX 1.6.2 的三個 schema 檔放在 `tests/108/schema/`（來源、大小、SHA-256 記在 README），用 python3-jsonschema 驗；同一次執行用改壞的副本當負對照。74 例全過；真映像（2.0.2-wsl.21，1447 個元件）的 SBOM 也是 0 個 schema 錯誤。Batman CI 新增 job `sbom-108`，跑第一、二批測試。
- Batman-P `cve-collect.py`、`cve-report.yml`、`cve/grype.yaml`、`cve/canary.cdx.json`（`699811f`）：第六批 75 例全過。workflow 本身還沒在 GitHub 實跑（T-CVE1/2/3/7/9），grype 是否用 CPE 找到 canary 的漏洞還沒驗證。grype v0.122.1 的雜湊取自 GitHub API 記錄的 asset digest。
- 擁有者決定（2026-12-16，Batman-P#39）：簽章與 CVE 紀錄留在 Batman-P（路徑不變）；三個自有 feed 套件的 `PKG_LICENSE` 改 MIT（Batman #567）。

**實作 ②-3（2026-12-16，本機，未推）：發版 RS-R18 與 `record()`**
- `scripts/lib/release_sign.py`：`FILES` 加 `sbom.cdx.json`；`Ctx` 只讀一次 SBOM（最多讀 16 MB + 1 位元組），R6 比對的雜湊就是這份 bytes 的雜湊；`r18_sbom` 用 `sbom_json.load`（與 `sbom-record` 同一份 C1 規則），再比 rootfs、`boot.img` 雜湊（R6 驗過的）、版本（R9）、恰好一個 `image_sbom.py` 且版本 = R8 的 pin；排在 `r11_workflows` 之後、`r1_confirm` 之前。`record()` 把同一份 bytes 寫成 `releases/<v>/sbom.cdx.json`；attestation 檔與三份紀錄的 `sha256` 鍵隨 `FILES` 自動多出來。
- 實作時發現（實作細節，已修）：SBOM 超過 16 MB 時不留 bytes；拿掉 r18 之後，`record()` 在**已寫出 `out/manifest.cbor` 之後**才因沒有 bytes 而當掉。改成 `record()` 一開頭先檢查、什麼都沒寫就拒（R18）。測試對應改法：「> 16 MB」那一例的負對照不再是「拿掉 r18 就簽得出來」，而是新加的一例「拿掉 r18 仍拒、不寫 manifest 也不寫紀錄」；它在加檢查之前是紅的（`TypeError`，manifest 已寫出），main 上這一例簽得出來（第三批負對照）。
- 結果（WSL，firmware checkout `dc29cb7`）：實作前 `RS 64 passed, 25 failed`（與第三批記錄相同）；實作後 `RS 90 passed, 0 failed`（多的 1 例是上面那一例）。
- 突變（暫存區副本，不是產品）：r18 排到最前面 → `RS 28 passed, 54 failed`（R9 還沒讀版本，每一例都停在 R18）；`record()` 改成重新讀檔 → `RS-R18-bytes` 紅（`89 passed, 1 failed`）。
- `--lint-workflows`（firmware CI 用的）多了 `import sbom_json`，對 firmware main `dc29cb7` 照跑：`release-lint: ok`。
- 出處的證明方式：RS-R18 的 JSON 與雜湊比對、`record()` 存 SBOM 都和出處怎麼證明無關；G4 的 `attestation-sbom.cdx.json.json` 與 G6 的第六次 `gh` 呼叫是 R2–R6 的現行做法，R2–R6 改動時一起改。
- 還沒做：RS-L1（⑥）。SEC1 見 ②-5。

**實作 ②-4（2026-12-16，本機，未推）：`check-firmware-ci.py` 的 C9a**
- 列最新 100 個 `completed` 的 run；build job 與 SBOM job 都用完整名稱、恰好一個（同名兩個 → 讀不到）；第一個「包含 pin、build job 成功」的 run 依 C9a 判；build 失敗／取消／跳過 → 看下一個；「Actions 可能被停」的提示只在任何 workflow 最新一次 run 比 pin 舊（或根本沒有 run）時印。程式說明寫明 exit code 與讀者 `firmware-ci-watch.yml`（P-13）；workflow 的註解改成兩個完整名稱。
- 結果（Windows Python）：實作前 `firmware-ci-watch: 0 ok, 25 bad`（與第四批記錄相同）；實作後 `25 ok, 0 bad`。
- 負對照（暫存區的突變副本）：W2 不存在當不涵蓋 → 24/1；W4 skipped 當涵蓋 → 24/1；W5 只看第一個 run → 22/3；W6 一律印提示 → 24/1；W7 吞掉讀不到 → 15/10；W8 前綴比對 → 20/5（W8 那一例紅）。
- 真實系統（只讀 `gh api`，2026-12-16）：新版 rc 0，`OK: run 49747720161 … (no SBOM job in this run: before #108)`；main 的舊版判到同一個 run（rc 0）。該 run 的 job 名稱實際是 `Build ekh-bcm2711 / Build ekh-bcm2711 = success`、`Checks ekh-bcm2711 = skipped`、`Pin or not`、`PR gate bcm2711`——完整名稱與程式的預設值相同。
- 讀的 repo、workflow、兩個 job 名稱都可以用環境變數換掉（`FW_REPO`、`FW_WORKFLOW`、`FW_BUILD_JOB`、`FW_SBOM_JOB`）；firmware 那邊改名時這裡一起改，`firmware-ci-watch.yml` 的註解寫明了。

**實作 ②-5（2026-12-17）：SEC1 測試**
- 設計原本的負對照「PATH 放假的 `unsquashfs`，有紀錄就紅」不能照寫：#405 的 R9、R11、R16 本來就用 `unsquashfs -cat` 讀 rootfs，格式 gate 也用 mtools 讀 `boot.img`。改成比較：同一種好的簽章，R18 在與 R18 換成空的，兩次的工具呼叫紀錄（路徑正規化後）要完全相同，而且紀錄裡沒有 `sbom`。屬測試寫法的細節，設計的主張不變。
- 結果（WSL，firmware `dc29cb7`）：`RS 92 passed, 0 failed`；`SEC1 … (9 #405 calls, the same without R18)`；負對照（R18 多跑 `unsquashfs -l sbom.cdx.json` 與 `mdir -i boot.img`）→ 多 2 個呼叫，被看到。
- 同一次也跑了 `108-GEN cases=74 fails=0`、`108-REC cases=53 fails=0`。

