# #108 SBOM 設計 v6 — 審查 L（第六輪，獨立、對抗式）

審查對象：`Batman-108/docs/design/108-sbom-design-v6.md`（Batman-108 HEAD `245cb55`），連同「同 v5 §x」所指的 `108-sbom-design-v5-history.md` 一起當作 v6 全文審。
依據：擁有者全域規則「Design review」全節、brief-v6、`255-threat-model.md`（§2 B1–B16、§5.6 F1–F18、§9 R-n、§10 第 20 條）、`108-ladders.mmd`、`108-sbom-states.svg`。
重點：安全與信任鏈。全程唯讀（只讀檔、`git show`、`gh run view --log`、`gh api` GET）；除本檔外沒有寫任何東西。

---

## 0. 我實際查證了什麼（原始證據）

| # | 查證 | 結果 |
|---|---|---|
| E1 | 重跑 `tests/108/readers.sh`（brief 給的參數），與 `108-readers.txt` 比對 | `diff` 無輸出，`diffrc=0`：readers.txt 與現況一致 ✅ |
| E2 | probe run 49241049967 log | `Build probe / SBOM probe … GITHUB_TOKEN Permissions: Contents: read / Metadata: read`、`Cache mode: write`、`overwrite: true`、`echo "tampered by the sbom job" > art/a.bin`；`check` job 的 `download-artifact` `Artifact download completed successfully`（P2、P6 屬實）✅ |
| E3 | probe run 49241174338 | `X This run likely failed because of a workflow file issue`（P5 的 startup_failure）✅ |
| E4 | `build-firmware.yml`（firmware 工作樹，`test/405-release-build` a56cf96） | `:83-89` cache 只在 `!inputs.checks_only && !inputs.release`，key = `board-os-hashFiles(feeds.conf.default)`，**沒有 restore-keys**；`:352-359` `firmware-<board>` 上傳 `artifacts/<board>/*`（不只五個檔），保留 5 天 |
| E5 | `release-build.yml`（`origin/test/405-release-build`） | `attest: needs: build`、`id-token: write` 只在 attest；`build` 用 `secrets: inherit` |
| E6 | `release_sign.py`（`origin/test/405-release-sign`） | `CHECKS` 以 `r1_confirm` 結束（`:684-688`）；`sign()`（`:693-722`）裡還有 **R16 拒簽**（E 不驗、serial）、**R12 拒簽**（signer 不是 E 背書的 K、`--signer test` 不符）、`PivSigner.sign` 在 `yubico-piv-tool` rc≠0 時 `Refuse("R12 …")`（`:205-213`，註解「not run on a real YubiKey yet … the first owner run is its test」）；ECDSA P-256（非決定性）；`record()`（`:725-750`）目前先寫 `out/manifest.cbor` 再 `rd.mkdir(exist_ok=False)`；`R10` 只讀 `c.log`（`:484-489`）；`REL_VER` 嚴格（`:68`），版本不可能路徑穿越 |
| E7 | `gh api "/advisories?cve_id=CVE-2024-54132"` | `GHSA-2m9h-r57g-45pj` "Downloading malicious GitHub Actions workflow artifact results in path traversal vulnerability"，`github.com/cli/cli/v2 < 2.63.1`；本機 `gh version 2.91.0`（WSL 版本未知） |
| E8 | grype 原始碼（`anchore/grype` main，`gh api` 唯讀） | `cmd/grype/cli/options/database.go:57-61`：`validate-age` = "ensure db build is no older than the max-allowed-built-age"，"Default max age is 120h (or five days)"；`grype/db/v6/distribution/client.go:139-143`：下載只用 `latest.json` 給的 `checksum`（go-getter query 參數），**沒有簽章驗證** |
| E9 | OpenTAKServer `pyproject.toml`（`gh api`）與 tag | `:90-92` `requires = ["poetry-core>=1.0.0", "poetry-dynamic-versioning>=1.0.0,<2.0.0"]`、`build-backend = "poetry_dynamic_versioning.backend"`；`refs/tags/1.7.13` → `type: commit` `67903c26…`（輕量 tag，等於 Dockerfile 的 pin） |
| E10 | `deploy/ots/Dockerfile:27-29` | `ARG OTS_REF=67903c26…`（可被 `--build-arg` 覆寫）；`pip install … "git+https://github.com/brian7704/OpenTAKServer.git@${OTS_REF}"` |
| E11 | `check-firmware-ci.py:83-89` | 先用 `runs?status=success` 過濾 run，再看 job 名；`build-pr-bcm2711.yml` 只有 `pull_request` 觸發（`:19-20`） |
| E12 | `108-ladders.mmd` L8 `:28-34`、L9 `:54-55`、L10 | L8 沒有「保留位置建好後被一般拒簽」這一支；寫「never a second S」；L9 先 `gh run download` 再讀 metadata；L10 沒有 `@SHA`/tag 與 build backend |

---

## 1. Prior art 與現成平台

- §1 / v5 §1 有 in-toto CycloneDX predicate、SLSA、GitHub attestations、grype、syft，沒有遇到專利。**沒有 prior-art MAJOR。**
- `sums` 透過 job outputs 傳到 attest，是 `slsa-github-generator` generic generator（build job 輸出 `base64-subjects`、provenance job 讀它）的同一模式；建議在 §1 點名，可加強 A10 的證據（非發現）。
- 見 F-9：`sbom-record --ci-run` 對「main 的 run」自建出處判斷，沒說為何不用既有的 `gh attestation verify`。

---

## 2. 發現

### F-1 MAJOR — design（擁有權 / 生命週期 / 安全）：保留位置被一般拒簽留下；人工處理步驟會簽出第二份 S

**情境**
1. 保留位置排在 `r1_confirm` 之後、`sign()` 之前（§3.5-3）。但 `sign()` 裡仍有一般的拒簽：R16（E 不驗、serial 太低）、R12（signer 的公鑰不是 E 背書的 K）、`yubico-piv-tool` rc≠0（PIN 打錯、沒觸碰、沒插 YubiKey、按 Ctrl-C）（E6）。程式自己寫明 PIV 路徑「第一次擁有者執行就是它的測試」，所以第一次 `rel` 很可能就走到這裡。
   - 每一次這種拒簽都會留下一個**空的** `releases/<v>/`。
   - 下一次就會被拒，訊息是「上一次簽章中途中斷，或這個版本已經簽過」。
   - 擁有者會因此習慣「看到就刪」，真正當機時這道防線也就形同虛設。
   - §4、§7、§9、L8 都沒有這條路徑；狀態圖也沒有把「保留位置存在」當成一個儲存值。
2. 處理步驟是：「對照 `sign-records.jsonl` 與本機 log，兩邊都沒有 → 刪掉資料夾再簽」。v6 的寫入順序是 `rd` 的檔 → `out/` → jsonl → log。
   - 若中斷發生在 `rd/manifest.cbor`（已含 S1）寫好之後、jsonl 之前，正好符合「兩邊都沒有」。
   - 照步驟做，會刪掉 S1、再簽出 S2（ECDSA，每次的位元組都不同）。
   - 若重簽時用的是同一個 commit 另一次 run 的產物（rootfs 不可重現，R-a、#73），S2 簽的就是**同版本、不同內容**的 manifest。
   - 所以 §9「不會簽出第二份 S」與 L8「never a second S」是過度宣稱。
3. 保留位置是一個空資料夾，git 不追蹤。`git clean -fd` 會把它清掉；換一個 `--records` clone 也看不到它。這兩種情況都可以繞過（屬於「我們自己的錯」）。

**證據**：E6（`sign()` 內的 R12、R16、PIV 拒簽；ECDSA；`record()`）、§3.5-3、§9、`108-ladders.mmd:28-34`。

**修法**（不新增機制，只調整既有的順序與處理表）：
- (a) R16 與 R12 是純驗證，搬到保留位置之前。`sign()` 在拿到簽章之前發生任何例外，就在 `finally` 裡 `rmdir`（只在資料夾是空的時候才刪）。
- (b) 處理步驟依 `rd` 的內容分三種：
  - 空的 → 可以刪；
  - 有 `manifest.cbor` → S 已經產生：驗證它，再用 `rd/record.json` 補寫 jsonl 與 log，**不要重簽**；
  - 完整 → 已簽過。
- (c) 保留時寫一個 `RESERVED` 檔（內容：時間、run、attempt），讓它進 git，`git clean` 就清不掉。
- (d) 狀態模型補上這個儲存值：無 / 已保留但空 / 有 S 未記錄 / 完整。

**負向測試**：
- RS-REC4：假的 PIV 回 rc≠0 → 不留下資料夾。負對照：拿掉清理 → 下一次被拒。
- RS-REC5：在 `rd/manifest.cbor` 之後注入中斷 → 處理步驟是補記錄，簽章器呼叫次數 = 0。負對照：照 v6 的步驟做 → 簽出第二份。

### F-2 MAJOR — design（安全，F-108b，信任邊界的順序）：`--ci-run` 先下載不受信任的產物，再檢查出處

**情境**：§3.6 的順序是「1. `gh run download` → 2. 讀 event、head_repository → 4. fork 就拒」，L9 `:54-55` 也是這個順序。
- 攻擊者是 fork PR 的作者。他的 run 在 `winson3QQ/firmware` 裡跑，產物 zip 的內容由他控制。擁有者對那個 run id 執行 `sbom-record --ci-run`。
- 在 fork 被拒之前，`gh` 已經用擁有者的 token 解開了這個 zip。
- `gh run download` 有過路徑穿越漏洞（GHSA-2m9h-r57g-45pj，影響 < 2.63.1）。WSL 裡的 `gh` 版本沒有人查過。
- `sbom-record` 在擁有者的 WSL 上執行（v5 §4 的「平台」列）。在 #514 的專用機到位之前，這台很可能就是簽章電腦（R-d）。
- 另外，§3.6 沒有寫 `--repo`。`gh` 會依目前資料夾的 remote 或 `GH_REPO` 決定 repo，而第 3 步只檢查 head_repository，沒有檢查 `repository`。

**證據**：E7、E12、v6 §3.6。

**修法**：
- 先用 `gh api repos/winson3QQ/firmware/actions/runs/<id>` 讀 metadata，檢查 `repository.full_name == winson3QQ/firmware`；fork 或不符就拒，**這時候還沒下載任何東西**。
- 所有 `gh` 呼叫都明確帶 `--repo`。
- 開始前檢查 `gh --version ≥ 2.63.1`。
- 下載到新建的 `mkdtemp`，確認裡面恰好只有一個一般檔，沒有連結。
- 用記憶體裡那份 bytes 比對與寫入，不要重新讀 `--sbom`（和 J-3 同一類）。
- 建議用唯讀的細粒度 `GH_TOKEN`（TM-R24：一個憑證只做一件事）。

**負向測試**：T-REC6 改成「fork 的 run → 假的 `gh` 記錄 `run download` 被呼叫的次數 = 0」。負對照：把順序換回 v6 → 次數 = 1。

### F-3 MAJOR — design（安全，殘餘的依據不實）：S-g 的「減低」措施不存在

**情境**：§14-3 請擁有者接受 S-g，理由是「靠資料庫年齡檢查與 grype 自己的簽章驗證減低」。
- grype v6 資料庫**沒有簽章**：只有同一台伺服器給的 `latest.json` 裡的 checksum（E8 `client.go:139-143`）。
- 「年齡」是資料庫自己寫的 built time。
- `validate-age` 上限 120h 本來就是預設值（E8 `database.go:57-61`），所以 §3.6「開啟 `db.validate-age`」什麼都沒改變。
- 對「資料庫來源被攻破、只刪幾條」的人，這兩項都擋不住。擁有者會在錯誤的前提下接受殘餘風險。

**證據**：E8。

**修法**：
- §14-3、§6f、L9 照實改寫：S-g 的對策只有 HTTPS 加 canary；年齡檢查只擋「舊」，不擋「惡意」。然後重新請擁有者確認。
- 若要真的減低，用 grype 已有的設定（不加新機制）：把 canary 擴成每個 ecosystem 各一條已知 CVE（opkg 的 CPE、`pkg:golang`、`pkg:pypi`）。這仍然只擋得住「整類被刪」。

**負向測試**：沿用 T-CVE2（舊資料庫 → 紅）。描述裡刪掉「簽章」二字。

### F-4 MAJOR — design（供應鏈，F-108d）：OTS 的 PEP 517 build backend 沒有釘死

**情境**：v4/v5 §3.7 寫 `pip install --require-hashes -r requirements.lock`，再 `pip install --no-deps git+…@SHA`。
- 後面這一步預設用 build isolation：pip 會從 PyPI 抓 `poetry-core>=1.0.0` 與 `poetry-dynamic-versioning>=1.0.0,<2.0.0`（E9 `pyproject.toml:90-92`）。兩者都是範圍版本、沒有雜湊，並且在映像建置時**執行**。
- `--require-hashes` 只作用在它自己那一條指令。
- 這兩個套件不會裝進 venv，所以 syft 的 SBOM 裡看不到它們。
- 結果：O7「釘住」與 S-e「只有我們自己釘壞」都不成立。PyPI 上的 build backend 被攻破（不是我們釘的版本），就能改掉 OTS 映像，而且證明照樣產得出來。

**證據**：E9、E10、v4 §3.7 `:249-250`。

**修法**：
- 把 `poetry-core` 與 `poetry-dynamic-versioning`（以及它們的依賴）加進 `requirements.lock` 並附雜湊，先安裝；
- 第二步改成 `pip install --no-deps --no-build-isolation git+…@SHA`；
- §3.7 寫明：VCS 依賴無法用 `--require-hashes`，釘選靠「SHA 加上 T-OTS7」。

**負向測試**：T-OTS8：建置 log 裡不得出現 `Installing build dependencies`。負對照：拿掉 `--no-build-isolation` → 紅。

**停止規則**：OTS 釘選這個機制從 v3 起已審過三輪以上。依擁有者規則「第三輪後同一機制仍有 design MAJOR → 停下、回報擁有者」，請主代理判斷是否觸發；我的看法是這是局部的一行修正，不是結構問題。

### F-5 MAJOR — design（介面 / 測試替身）：`sbom-record` 的假 `gh` 沒有出處，也少了真實的限制

**情境**：
- T-REC6、T-REC7 用假的 `gh`，但 API 回覆的形狀（`repository.full_name`、`head_repository`（fork 時可能是 null 或另一個 repo）、`event`、`head_branch`、compare 的 `status`）沒有引用任何實際擷取。
- §3.6 第 5 步「產物已過期 → 拒絕」在 §13 沒有對應的測試列。過期、run 還在跑、rate limit 這些真實限制，假 `gh` 都沒有模擬，也沒有實機測試。
- 依擁有者規則，這是 MAJOR。

**修法**：
- 把 `gh api repos/winson3QQ/firmware/actions/runs/49241049967`、一個 fork PR 的 run、一個已過期產物的 `gh run download`（rc 與訊息）擷取成 fixture，寫明 run id；
- 新增 T-REC9：過期 → 拒，並提示「只能記成本機建置」。負對照：把下載錯誤當成「沒有 SBOM」而照樣記錄 → 標錯出處；
- 實作 PR 用真的 `gh` 對 probe run 跑一次 `sbom-record`。

### F-6 MINOR — design（安全，文件自相矛盾）

- §11「特權」仍寫 `SBOM` job 有「`contents: read`、`actions: read`」，和 §3.4 及 P5 衝突。照這段實作，所有 run 都會起不來。
- §6c 仍寫「失敗會擋 PR（刻意的）」，和 I-8 的改寫衝突。

修法：兩處都改成 v6 的說法。RS-L1 已經擋得住 `actions: read`。

### F-7 MINOR — design（安全）：「被攻破的 `SBOM` job 能做什麼」漏了寫 cache

E2：`SBOM probe` job 在只有 `contents: read` 時是 `Cache mode: write`。後果有界，原因如下：
- rel 不還原 cache（E4 `:84`）；
- `dl` 的 key 只做完整比對，由 build job 先建立，而 cache 不可改；
- OpenWrt 會用 `PKG_HASH` 核對下載檔。

修法：§3.4、§11 各加一行，寫明這三個理由。不需要新機制。

### F-8 MINOR — design（我們自己的錯，lint）：RS-L1 沒有鎖住 `sums` 的來源

只要寫錯一行，就可能讓 `sums` 由 `SBOM` job 產生，或讓 attest 讀到別的值，`sums` 比對就失效。

修法：RS-L1 加兩條：
- `workflow_call.outputs.sums.value` 必須是 `${{ jobs.build.outputs.sums }}`；
- attest 以 `env:` 把 `needs.build.outputs.sums` 交給 `check-release-attest-inputs.sh`。

負對照：改成 `jobs.sbom.outputs.sums` → lint 紅。

### F-9 MINOR — design（現成平台）：「main 的 run」為何不用 `gh attestation verify`

`build-pr-bcm2711` 只由 `pull_request` 觸發（E11），所以「main 的 run」只剩兩種 dispatch：
- `release-build`：已經有證明，而且已經走 `record()`；
- `repro-108`：沒有證明。

修法：§3.6 寫明 `--ci-run` 這套檢查只用於沒有證明的 run，並說明原因（PR 的 run 沒有 `id-token`）；有證明的 run 用 `gh attestation verify`。

### F-10 MINOR — design（測試）：RS-REC3 的負對照仍是「—」

這和 §0 J-10「每一列都補上」不一致。修法：拿掉訊息裡的處理步驟 → 測試紅。

### F-11 MINOR — implementation detail（每項都附會抓到它的測試）

1. RS-R18 的嚴格 UTF-8：`json.loads(bytes)` 會自動辨識 UTF-16/32，所以要先 `bytes.decode("utf-8")`，並拒絕 BOM。雜湊必須是小寫 64 hex。先 `stat` 確認 ≤ 16 MB 再讀。測試併進 RS-R18-json：UTF-16 編碼的 SBOM → 拒。
2. T-OTS7：tag 若改成 annotated，要比對 `refs/tags/1.7.13^{}`（剝開後的 commit）。也要比對**實際生效**的 `OTS_REF` build-arg，不只看 Dockerfile 的預設值（E10）。負對照：用 `--build-arg` 換成 fork 的 SHA → 紅。
3. `sbom-record` 的每個 `gh` 呼叫都要有逾時（§4 宣稱「都有逾時」，但 §3.6 沒寫）。測試：假的 `gh` 卡住 → 在逾時內拒絕。
4. `cve-report` 的 sparse checkout 要包含 grype 的設定檔（`-c`），否則會默默用預設值。測試：設定檔不在 → 紅。

---

## 3. 我攻擊過、但成立不了的路徑（照實記錄）

| 攻擊 | 為什麼擋得住 | 證據 |
|---|---|---|
| 被攻破的 `SBOM` job 覆蓋 `firmware-*` | attest 比對 `sums` | P2、P3（E2） |
| 被攻破的 job 改 build job 的 outputs | outputs 由 build job 自己的 runner 寫，別的 job 只拿得到 runtime token | P3（`sums` 仍是原值）；⚠️ 沒有實際嘗試去寫，屬推論 |
| attest 之後再覆蓋 | `attest needs: build`（整個被呼叫的 workflow，含 `SBOM` job），`SBOM` job 先結束 | E5 |
| 只重跑 attest | 比對的是 attempt 1 的 `sums`；R5 綁 run 與 attempt | E6 `:355` |
| cache 毒化 rel | rel 不還原 cache；key 只做完整比對 | E4 |
| 版本字串造成路徑穿越（保留位置） | `REL_VER` 已經在 R9 驗過 | E6 `:68`、`:465` |
| 以 fork 中名為 `main` 的分支冒充「main 的 run」 | head_repository 是 fork → 拒；`event=pull_request` → 標成 PR | §3.6（前提是 F-2 的順序修好） |
| 用 fork 網路裡的 commit 冒充 main | `compare main...sha` 為 `behind` 或 `identical` 時，sha 必定是 main 的祖先 | GitHub compare 的語意 |
| 先建好保留位置來擋發版 | 要能寫 Batman-P 或以擁有者身分執行；只會造成 DoS，而且看得到 | — |
| 新 `SBOM` job 觸發 release-lint 的 FETCH 規則 | `FETCH` 只抓 curl、wget（E6 `:582`）；`git fetch` 與 apt 不會被抓 | E6 |

---

## 4. STRIDE（每個邊界 / 流）

| 邊界 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| CI 同一個 run 內各 job（設計說不算邊界；以「被攻破的 job」來攻） | — | 覆蓋產物：`sums` ✅；改 outputs：不可行 ⚠️；寫 cache：F-7（有界）；`sums` 的來源寫錯：F-8 | run log | 公開 repo 的產物 5 天內看得到（O1） | `SBOM` 失敗 → PR 紅 | 沒有 secret、沒有 id-token；RS-L1 |
| B14 上游 F-108a（attest → 擁有者） | R2–R6 | `sums` + RS-R18；整個 run 說謊 = R-a | 證明 | — | 過期 → rc 2 | — |
| F-108a′（RS-R18 在簽章電腦） | — | 嚴格 JSON（F-11.1） | 拒簽訊息 | — | **保留位置被一般拒簽留下 → 人工處理 → 習慣性刪除（F-1）** | 只用 Python 標準庫解析 |
| 保留位置（Batman-P 的資料夾） | — | **中斷後依步驟重簽 → 第二份 S（F-1）**；`git clean` 或換 `--records` 繞過（F-1） | `RESERVED` 檔（F-1c） | — | 要人處理 | — |
| F-108b（GitHub / 不受信任的更新包 → `sbom-record`） | 出處：metadata 加逐位元組比對；fork 要在下載前就拒（F-2） | tar 有上限 ✅；**zip 先解開（F-2）** | git | — | 上限；逾時（F-11.3） | 擁有者的 token 範圍太大（F-2，TM-R24） |
| F-108c（grype 資料庫 → Batman-P） | **沒有簽章（F-3）** | 只少幾條：S-g；年齡由資料庫自己宣稱（F-3） | workflow 紀錄 | 私有；sparse | 拿不到 → 紅；超過 5 天 → 紅 | `contents: read` |
| F-108d（PyPI / Docker Hub / GitHub → `ots-images`） | `@SHA` 對上游 tag（T-OTS7） | **build backend 沒釘（F-4）**；我們自己釘壞：S-e | 證明 | — | 上游拒絕 → 紅；tag 被移動 → 紅 | build job 沒有 id-token |
| B8、B9、B15 | 本單不改（燒卡在 #405；節點不改） | — | — | — | — | — |

## 5. R-n 對照

| 項目 | 本設計 | 判定 |
|---|---|---|
| TM-R39（客戶如何驗證） | 加上 SBOM 與雜湊比對的說明 | 維持、加強 |
| §10-20 R-a（build run 被竄改） | 範圍含 SBOM；新增的未釘 apt（`squashfs-tools`、`mtools`）屬於 R-a 原本說的「runner packages」 | 維持；範圍寫對了 |
| §10-20 R-b、R-c、R-e、R-f | 不碰 | 不變 |
| §10-20 R-d（簽章電腦） | **F-2 讓不受信任的 zip 先在擁有者機器上被解開** | 修好前**變差** |
| §10-7（release signer 受信任） | RS-R18 只加檢查 | 不變 |
| TM-R24（一個憑證只做一件事） | `sbom-record` 用擁有者的完整 `gh` 憑證 | 輕微；F-2 建議唯讀 token |
| TM-R41（不依賴牆上時鐘） | 資料庫年齡用 runner 的時鐘，但不做安全決策（D3 只報告） | 不違反 |
| TM-R115、R77、R82（F14 節點更新） | 節點與更新包都不改 | 不變 |
| 殘餘 S-b | 簽章端多了 JSON 解析（標準庫，有上限） | 範圍正確，歸 #405 |
| 殘餘 S-d | 套件安裝後檔案被換 → #73 | 正確 |
| 殘餘 S-e | **不完整**：build backend 不是我們釘的版本（F-4） | 要改 |
| 殘餘 S-g | **依據不實**（F-3） | 要改 |

## 6. 節點狀態與生命週期

- 節點狀態（F1、F3–F6、S-slot、S-ota、T2/T8/S-p6）：同意「不適用」。更新包的打包（`build-firmware.yml:298-350`）不受本單影響，SBOM 不進更新包。
- 生命週期表缺「保留位置建好後被一般拒簽」與「中斷時 `rd` 已有 S」兩列（F-1）；`sbom-record` 的「依賴卡住」缺逾時（F-11.3）。其他路徑都有。

## 7. 判定

**APPROVE-WITH-CHANGES**

整體結構成立：
- `sums` 用 job outputs 傳遞，P1–P3 實測過，屬已知模式；
- RS-R18 只讀 JSON；
- `SBOM` job 只有 `contents: read`。

但有 5 個 **design** MAJOR（F-1 到 F-5）。依擁有者規則，要先出 v7 修正，再審整份文件。五個都是局部修正，不需要推翻結構。F-4 可能觸發停止規則（OTS 釘選已審三輪以上），請主代理交給擁有者決定。F-11 是實作細節，可以連同各自的測試列入實作 PR 的清單。
