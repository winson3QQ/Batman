# #108 SBOM 設計 v4 — 獨立審查 H（2026-12-14）

審查對象：`C:/src/v203/Batman-108/docs/design/108-sbom-design-v4.md`（全文 1–690 行），連同 `108-stop-round3.md`、`108-ladders.mmd`、`108-sbom-states.svg`。
對照的程式：Batman `origin/test/405-release-sign`（cf5e6d68）的 `scripts/lib/release_sign.py`、`scripts/lib/card405.sh`、`scripts/build-ab-image.sh`；Batman-108 的 `scripts/lib/wbox-stamp.sh`、`batman-ots-firstload`、`95-batman-storage`；firmware `test/405-release-build`（a56cf96）的 `release-build.yml`、`build-firmware.yml`、`build-pr-bcm2711.yml`、`feeds.conf.default`。
只讀；除本檔外沒有寫任何東西。WSL 裡只讀了 `/tmp/rf108` 與三個 sysctl。

**判定：APPROVE-WITH-CHANGES。** S1–S4 的結構安全，沒有理由推翻（見 §0）。但有 4 個 **design MAJOR**（H-1 到 H-4）與 1 個 implementation-detail MAJOR（H-5）。依規則，design MAJOR 未關閉前要修訂、再審全文。每一個的修法都是局部的，而且多半是**刪掉**新機制、改用既有程式，不必再加結構。

各 MAJOR 落在哪個機制、是它的第幾輪（給擁有者判斷停止規則用）：
- H-1：CI `sbom` job 的隔離。這個 job 在 v3 就有，本輪是第 2 輪。
- H-2：`sbom-record.py`。v4 新增，第 1 輪。
- H-3：燒卡時讀 golden。v4 新增，第 1 輪。
- H-4：O2 的旁路。v3 新增，第 2 輪。

沒有一個機制連三輪都有 MAJOR。

---

## 0. S1–S4 是否安全（不重新爭論，只檢查）

- **S1**（R18 只讀 JSON）：安全。拿掉簽章電腦上的重跑之後，只剩 `json.loads`，攻擊面確實縮小。R18 能證明的範圍（綁定，不證明忠實）在 L8 的結尾寫得正確。
- **S2**（隔離移到 #405）：安全，但有一個前提：本單不能再**擴大**簽章電腦或燒卡電腦上的解析。§3.8 違反了這個前提，見 H-3。
- **S3**（OTS 縮小）：安全。
- **S4**（現場記錄）：方向安全，但輸入的契約是空的，見 H-2。

## 1. 發現

### H-1 MAJOR〔design：安全、介面〕「`sbom` job 沒權限，最多只能交出一份 SBOM」不成立：同一個 run 裡任何 job 都能換掉 attest 要證明的檔

**情境**
- `sbom` job 的程式碼路徑包括：`apt-get install` 的 squashfs-tools 與 mtools、pin 到的產生器、以及解析的 rootfs。假設其中一個被利用。
- `permissions: {}` 只限制 `GITHUB_TOKEN`。同一個 run 的 artifact 走的是 runner 的 `ACTIONS_RUNTIME_TOKEN`，這個 job 照樣拿得到。
- 所以它可以用 `upload-artifact` 的 `overwrite: true`，先**刪掉** build job 的 `firmware-ekh-bcm2711`，再上傳一份同名、內容自訂的。
- release 的 attest job 照名字下載到 `out/`，然後證明 `out/` 裡的五個檔。

結果：被利用的 `sbom` job 可以換掉 `root.squashfs`、`payload.tar.gz`、`SHA256SUMS`（`boot.img` 與 `boot.sig` 保持原樣），而且一切都被證明：
- R2–R6、R7 都會通過；
- R9 的戳記照抄就過；
- 擁有者會簽一份被換過的 rootfs。

即使 attest 只把 `sbom` 的 artifact 下載進同一個 `out/`，只要那份 artifact 裡多放一個 `root.squashfs`，也一樣會蓋過去。

**證據**
- `release-build.yml:45-48`：`download-artifact … name: firmware-ekh-bcm2711, path: out`；`:54-65` 直接證明 `out/` 裡的檔，不和任何 build 端的值比對。
- `actions/upload-artifact@cf430e03…`（build-firmware.yml 釘的版本）的 `action.yml` 中，`overwrite` 的說明是 "If true, an artifact with a matching name will be deleted before a new one is uploaded."。`src/upload/upload-artifact.ts` 呼叫的是 `artifact.deleteArtifact(artifactName)`，沒有傳 token。
- ⚠️ 「沒有 `GITHUB_TOKEN` 的 job 能刪掉別的 job 的 artifact」是從原始碼推論的，**還沒有在 GitHub 上實際跑過**。

**影響**
- 依 §10-20，R-a 已經接受「被竄改的 build run」。所以這不是新的殘餘，但設計在 §3.4、§6c、§11「被攻破的同伴」裡宣稱的隔離不成立，而且這項安全主張沒有負向測試。
- `sbom` job 的程式碼來源是 build job 的子集，所以實際增加的暴露很小；**錯的是那句主張**，連帶 L8 少畫了「`sbom` job 是惡意的」那一種情況。
- 同一個 token 也能寫 actions cache（以 ref 為範圍）。release run 不還原 cache（`CACHE_GUARD`），所以只影響 main 與 PR 的一般建置，屬於既有的 R-a，請列名即可。

**修法**（不新增機制，只多一道比對）
1. build job 把五個檔的 SHA-256 寫進 job `outputs`，經由 `build-firmware.yml` 的 `on.workflow_call.outputs` 交給呼叫端。job outputs 只有那個 job 自己寫得到。
2. attest job 在證明之前，逐一比對 `out/` 裡五個檔的 SHA-256 等於 `needs.build.outputs.*`。
3. `sbom` 的 artifact 下載到另一個資料夾；裡面必須**只有** `sbom.cdx.json`，而且是一般檔、≤ 16 MB；只把這一個檔搬進 `out/`。
4. R11 lint 加兩條：attest 必須有這兩道檢查。

**負向測試**（在 scratch repo 或 PR run，用一個故意的步驟）
- `sbom` job 以 `overwrite: true` 重傳 `firmware-ekh-bcm2711` → attest 紅。
- `sbom` 的 artifact 裡多一個 `root.squashfs` → attest 紅。
- 負對照：拿掉比對 → 被證明。這個測試也同時把上面的 ⚠️ 落實成實測。

### H-2 MAJOR〔design：安全、契約〕`sbom-record.py` 的輸入契約是空的；惡意的 SBOM 可以把檔寫到 Batman-P 的任何地方

**情境**
- S4 的來源是「每一次 firmware CI 建置（含 PR）」的 SBOM。
- `build-pr-bcm2711.yml` 用 `on: pull_request`，fork 也能開 PR。`sbom` job 從**這個 PR 自己 checkout 的** `feeds.conf.default` 讀 Batman 的網址與 pin（§3.4）。所以 fork PR 可以指定自己的產生器，那次 run 的 `sbom.cdx.json` 內容完全由對方決定。
- 擁有者把那次 run 的建置裝到現場（測試建置很常見），再執行 `sbom-record --kind field`。
- 寫入路徑是 `field/<version>-<sha12>/`，而 `<version>` 取自 SBOM（只能來自 `metadata.component.version`）。如果它是 `../.github/workflows/x`，檔就寫進 Batman-P 的 `.github/workflows/`；擁有者 commit、push 之後，那份 workflow 在 Batman-P 這個**私有** repo 裡執行。報告與漏洞清單的機密性（O1、O4 的目的）就沒了。
- `--kind ots` 的 `ots/<image>@…` 也一樣：映像名稱含 `/` 與 `:`。

**另外**
- tar 的讀法只寫了「只讀 `SHA256SUMS` 一個 member，有大小上限」，沒有寫：
  - member 必須是一般檔：Python 的 `tarfile.extractfile` 遇到連結 member，會跟去讀 archive 裡的另一個 member；
  - member 名稱不得重複：`getmember` 取最後一個；
  - member 清單必須剛好等於 R7 的 `MEMBERS`；
  - header 數量要有上限。
- JSON 的大小上限，R18 有寫，`sbom-record` 沒有。
- 深度巢狀的 JSON 會丟出 `RecursionError`，不是 `ValueError`。
- 契約表 C5 的「缺、舊、壞的時候」一欄是 `—`。
- L9 寫「Hostile SBOM: only the owner writes this repo」：寫入的人確實是擁有者，但**內容**來自 PR run，可以是惡意的。
- 階梯圖裡沒有 `sbom-record` 這段跨元件的對話（CI artifact 或本機建置 → 擁有者電腦 → Batman-P）。

**證據**
- firmware `build-pr-bcm2711.yml:19-21`：`on: pull_request / workflow_dispatch`；`feeds.conf.default:8`：`src-git batman https://github.com/winson3QQ/Batman.git^9f92db3f…`。網址與 pin 都在 PR 能改的檔裡。
- 設計 §3.6、§6a 的 C5 列。

**修法**（規則，不是新機制）
- `version` 必須符合 `^[0-9]+\.[0-9]+\.[0-9]+-[a-z]+\.[0-9A-Za-z.+-]{1,64}$`，不得含 `/` 或 `..`。最好直接要求它等於從 payload 的 `metadata` member 讀到的 `release`（多讀一個 member，規則和 R7 相同）。
- 映像名稱用固定的對照表（三個已知映像）。
- 寫入前做 `realpath` 檢查，確認在 `field/` 或 `ots/` 底下。
- tar 的規則直接沿用 R7（`release_sign.py:391-433`：member 清單剛好等於、全部是一般檔、名稱不重複），加上 header 數量上限；JSON ≤ 16 MB；捕捉 `RecursionError`。
- C5 填上「壞的時候 → rc 1，什麼都不寫」。
- 補一段 `sbom-record` 的階梯圖，含「惡意但格式正確的 SBOM」那一種情況。

**負向測試**
- T-REC5：`version = ../.github/workflows/x` → rc 1，`field/` 以外沒有任何新檔。負對照：拿掉檢查 → 檔出現在 `.github/workflows/`。
- T-REC6：`SHA256SUMS` 是 symlink member → 拒絕。
- T-REC7：`SHA256SUMS` 出現兩次 → 拒絕。
- T-REC8：17 MB 或深度巢狀的 JSON → rc 1，不會印出 traceback。

### H-3 MAJOR〔design：安全、擁有權〕燒卡時「從卡上 rootfs 複製 golden」是以 root 身分對不受信任的映像做整個子樹的解開；這擴大了 S-b，而且有一個既有機制可以完全不做這件事

**情境**
- 現場的版本是 `wsl` channel（非 rel、非 bench）。這種卡走 `card405.sh:103-108`，`TRUST="UNVERIFIED"`，也就是 `root.squashfs` 是誰都可能交來的。
- §3.8 第 4 步要以 root（card405 必須是 root）把 `usr/share/batman/payload-golden/opentakserver/` 整個子樹 `unsquashfs -d` 出來。目前 card405 只用 `-cat` 讀單一檔，或用 `card_wbox_check` 解開單一檔；這一步變成以 root 解開一整個子樹，內容可以有連結、裝置檔、任意名稱，之後還要「全部複製」進 p6。
- 這正是 S2 與 S-b 要求「本單不再擴大」的那一類解析，但 §11 的攻擊面第 6 條與 S-b 都沒有寫到它。
- 設計也沒有說燒卡電腦是不是簽章電腦：
  - §4 的平台列寫「擁有者的 WSL（本機建置與燒卡）」；
  - §10-20 的 R-d 寫簽章電腦是 #514 的專用機器。

  如果兩者是同一台，§11 寫的「簽章電腦：本單不再新增任何解析」就不成立。

**證據**
- `card405.sh:66-67`：「The image is NEVER mounted here … read in userspace with unsquashfs」；`:69`：`ucat(){ unsquashfs -cat …; }`；`:103-108`：UNVERIFIED 分支。
- `wbox-stamp.sh:16`：`unsquashfs -q -no-xattrs -d "$t/r" "$sq" etc/batman-build` 只解開一個檔。
- **有既有機制可用**：`95-batman-storage:497-512` 的 `refresh_payload_config` **每次開機**（`:722`，在 `restore_payload_guardians` 之前，也就是在 S95 的 firstload 之前）都會把 golden 的每一個檔 `cp -p` 進 `apps/<tenant>/`。唯一的前提是那個 tenant 已經有 `*.manifest`（`:504-505`：`ls "$dst"/*.manifest … || continue`）。
- 實際的 golden 內容（`/tmp/rf108/usr/share/batman/payload-golden/opentakserver/`）有 15 個一般檔：`ots.manifest`、`*.init`、`*.fw4.uci`、`verify-profile-*.sh` 等，沒有子資料夾，也沒有 `secrets`。

**修法**（刪掉子樹解開，改用節點自己的既有程式）
- card405 寫入 p6 的只有：
  - `apps/opentakserver/images/`：驗過的副本；
  - `apps/opentakserver/ots.manifest`：用 card405 已經在用的**單一檔**讀法（`ucat`，或沿用 `card_wbox_check` 的單檔解開）從 golden 取出，root:root，0644。
- 第一次開機時，`refresh_payload_config` 會由節點自己（rootfs 的程式，本單不改）補齊其他 14 個檔。p6 上「只有 golden 的檔」這件事仍然成立，而且是由已經在跑的程式保證的。
- 卡上的 rootfs 沒有 golden，或 golden 裡沒有 `ots.manifest` → 拒絕寫 `P6_IMAGES`。否則 tar 會載入，但 tenant 永遠起不來（見 H-8）。
- 在 §2 寫明燒卡電腦和簽章電腦（#514）是不是同一台。如果是同一台，card405 既有的 `-cat` 讀取列進 S-b，與 #405 的隔離一起處理。

**負向測試**
- T-OTS6（bench）要多看一件事：第一次開機的 log 有 14 行「payload config refreshed from golden」，而且 guardian 有啟用。負對照：不寫 `ots.manifest` → refresh 跳過，guardian 不會產生。
- T-O2h 改成：p6 上只有 `images/` 與 `ots.manifest`。

### H-4 MAJOR〔design：介面〕`BATMAN_BENCH_TRUST` 的讀者列錯了；新的 `card_bench_trust` 會在同一支程式裡成為第二個讀者

**情境**
- §2a 列的讀者是 `check-release-key-gate.sh`，以及「`card_wbox_check`（同一套拆法）」。但：
  - `card_wbox_check` **根本不讀** `BENCH_TRUST`，它只看 `BATMAN_WBOX` 與 `.wbox-`；
  - card405 自己在 `:75` 已經讀了：`bench=1`，並用它決定 S 要在測試根 T 底下驗（`:98-102`）；
  - `release_sign.py:467`（R9）也讀它。
- 設計另外新增 `card_bench_trust`，讀法還和 `:70` 的 `-cat` 不同。兩個讀者的判斷可能不一致，例如尾端多一個空白、或行的格式不同：
  - `:75` 判定 `bench=0`，於是這張卡走 wsl 的 UNVERIFIED 分支；
  - `card_bench_trust` 卻判定是，於是旁路打開。

  結果是一張**沒有經過 T 驗證**的 wsl 卡，可以走 `P6_IMAGES_UNVERIFIED`。
- 還有一點：T 的私鑰是公開的測試材料（`build-board.sh:8-10`：「trusts the public test root T … anyone can sign an update it installs」）。所以 `BENCH_TRUST` 這道門只能防**誤用**，不能證明真偽。§11 應該照實這樣寫。

**證據**：`card405.sh:70,75,98-102`、`wbox-stamp.sh:18-20`、`release_sign.py:467`、設計 §2a 最後一列、§3.8 的旁路段落。

**修法**
- 不新增讀者。旁路的條件改成 card405 既有的 `[ "$bench" = 1 ] && [ "$TRUST" = "bench root T" ]`，也就是在 `relverify` 已經驗過 T 之後。
- §2a 的讀者列改成實際的三個：`:75`、R9、key gate。
- §11 寫明：旁路只防誤用，不防造假。

**負向測試**
- T-O2b′：戳記有 `BATMAN_BENCH_TRUST=T`，但映像裡的 `release-root.pub` 不是 T → 在 `:99` 被拒，旁路不可能被走到。
- 負對照：改成用獨立的讀者 → 走得到旁路。

### H-5 MAJOR〔implementation detail〕中斷表對 `record()` 的描述與程式不符；RS-REC2 把錯的行為當成通過

**情境**
- `record()` 先寫 `releases/<v>/`，再寫 jsonl，最後寫 log。假設在寫 jsonl 之前斷電。
- 擁有者重跑 `release-sign`：
  - R1 讀 log，最後一筆是上一個版本，相符；
  - R10 只看 log（`:484-488`），所以通過；
  - `sign()` 讓 YubiKey **再簽一份 S**；
  - 接著 `rd.mkdir(parents=True, exist_ok=False)` 丟出 `FileExistsError`，這個例外沒有被接住，印出 traceback，而 `out/manifest.cbor` 已經被新的 S 覆蓋。
- 如果這次是**另一個 run**（同一個 commit 重建；rootfs 不可重現，版本卻相同），同一個版本就會有**兩份內容不同的已簽 S**。這破壞了 R10「一個版本只簽一次」的不變量。
- 設計 §9 寫「重簽時會覆蓋同一個路徑」，這不成立。RS-REC2 斷言「R10 仍然把它當成沒簽過」，會把這個缺陷判成通過。
- 另外，§3.5 與 L8 寫「`releases/` 與 jsonl 在同一個 commit」，但 `record()` 不做任何 git commit（`:725-750`）。誰 commit Batman-P 沒有寫。

**證據**：`release_sign.py:741`（`rd.mkdir(… exist_ok=False)`）、`:484-488`、`:693-724`（`sign` 在 `record` 之前）。

**修法**
- 在簽章**之前**（放在 R10）加一條：`releases/<version>/` 已經存在，但 log 裡沒有這個版本 → `Refuse("R10", "partial record, reconcile by hand")`。這是 #405 既有的缺陷；本單會改 `record()`，所以一起修，並列進 #405 的清單。
- 寫明 commit 由誰做、在哪一步做。

**負向測試**
- RS-REC2 改成：在寫完 `releases/` 之後注入中斷，重跑時必須在呼叫簽章器**之前**拒絕（TestSigner 的呼叫次數 = 0）。
- 負對照：拿掉這條 → 簽章器被呼叫，接著出現 traceback。

### H-6 MINOR〔design：安全〕root 複製使用者提供的檔：要補上硬連結、FIFO 與 `SUDO_USER=root` 這幾種情況

- 硬連結：WSL 現在的設定 `fs.protected_hardlinks = 1`（實測輸出見附錄）。所以無特權的程序不能把 root 才讀得到的檔硬連結進來，再讓 root 把它複製成 0444、放進 0755 的資料夾。但設計沒有把這個前提寫下來。
- FIFO：在 `lstat` 與 `cp` 之間把一般檔換成 FIFO，root 的 `cp` 會一直卡住（DoS）。
- `SUDO_USER=root` 時，`sudo -u root gh` 會用 root 的 `gh`，T-O2c 的負對照就沒有作用。

修法（擇一）：
- 用 `SUDO_USER` 的身分讀來源（`sudo -u "$SUDO_USER" cat -- "$src" > "$dst"`，由 root 以 `O_EXCL` 建立 `$dst`）；
- 或在開頭檢查 `protected_hardlinks = 1`、拒絕 `SUDO_USER` 是 root 或 uid 0，並用不會卡住的方式開檔。

測試：T-O2g 加上硬連結與 FIFO 兩種變體。

### H-7 MINOR〔implementation detail〕p6 的容量

`card405.sh:147` 的 `P6_MB` 預設是 200。舊路徑 #216 M9 的容量預檢（`build-ab-image.sh`：`need_kb` 與 `cap_kb` 比較）沒有帶過來。三個 OTS tar 很可能超過 200 MB，結果會在寫到一半時 ENOSPC。

修法：預檢，並依大小自動設定 `P6_MB`。測試：給一組過大的 → 在 `truncate` 之前拒絕。

### H-8 MINOR〔implementation detail〕卡上的 rootfs 沒有 golden、或 golden 裡沒有 manifest（較舊或非 payload-host 的映像）

這種情況下，tar 會被寫進 p6、被 firstload 載入，但 `refresh_payload_config` 不會刷新，guardian 也不會產生，OTS 永遠起不來，擁有者也看不到原因。修法：拒絕（已併入 H-3）。

### H-9 MINOR〔implementation detail〕依賴「活著但不回應」這一列缺了

- `gh attestation verify`、Sigstore、grype 的資料庫「有連線但沒有回應」時，card405 會以 root 身分卡住。生命週期表只有「不回應 → 拒絕」，沒有逾時。
- card405 的工具檢查（`:36`）沒有 `gh`，也沒有寫用什麼解析 `--format json`（`jq` 或 `python3`）。

修法：每個外部呼叫加上 `timeout`，把用到的工具加進 `:36`。測試：T-O2e 加一個「黑洞」位址的變體。

### H-10 MINOR〔implementation detail〕R18 的欄位規則有歧義

- `metadata.component.hashes` 裡必須**剛好一個** SHA-256。
- 名為 `boot.img` 的子元件必須剛好一個，而且要指定它在 `metadata.component.components` 底下。
- CycloneDX 1.6 的 `metadata.tools` 是物件（`components`、`services`），commit 放在哪一個欄位要寫定。
- 捕捉 `RecursionError`。

測試：RS-R18f 加上「兩個 SHA-256，其中一個相符」→ 拒絕。

### H-11 MINOR〔design：R80〕報告不知道哪些現場版本沒有 SBOM

O6 涵蓋現場映像的程度，取決於擁有者每次部署都記得跑 `sbom-record`。只要 repo 裡有任何一份 SBOM，報告就是綠的；一個部署了、卻沒記錄的版本完全看不見。這違反 R80「沒有資料要顯示為未知，不能顯示為 OK」。

修法（不加新機制）：job summary 固定印出「本報告涵蓋 N 個 field 版本；沒有記錄的部署版本不在其中，是未知」，並把這一點列進 §11 的殘餘。

### H-12 MINOR〔design：介面〕「客戶」被列為 SBOM 的讀者，卻沒有交付途徑，也沒有測試

C1、§2a、§12 的 R39 補充都寫「客戶可以比對」，但 O1 規定 SBOM 不公開、放在 Batman-P。這個讀者在另一個元件那一側，卻沒有測試，也沒有交付方式。

修法：從讀者中拿掉；或者寫出交付方式（例如應要求匯出），讓 R39 的文字一致。

### H-13 MINOR〔implementation detail〕「有識別碼卻沒有任何元件被比對」這條紅燈規則會誤報

grype 的 `matches` 只列出**有漏洞**的比對。一份元件都沒有 CVE 的 SBOM（例如小的容器映像）會得到 0，於是變紅。設計已經把定義延到實作，但沒有寫這個反例。

修法：只靠 canary 判斷比對機制壞了沒，這條改成只印數字；或者每份 SBOM 用已知必中的元件做對照。

### H-14 MINOR〔implementation detail〕文件不一致

- `108-sbom-states.svg` 還寫「產物 5 檔」「R1–R17」，沒有更新成 v4 的六個檔與 R18。
- 測試編號互相撞號：§4 的「降版 → RS-R18e」與「重跑 → RS-R18c」，在 §13 是別的測試。降版那一列實際上沒有測試。
- 負對照寫「—」的列：T-S1（要用：在 fixture 裡放一個假的秘密 → 被抓到）、T-REC2、RS-R18a、RS-R18b、T-O2d。

---

## 2. STRIDE（每個邊界 / 流）

| 邊界 / 流 | S | T | R | I | D | E | 結論 |
|---|---|---|---|---|---|---|---|
| B14 上游：CI 的 build → attest（F-108a） | R2–R6 | **`sbom` job 能換掉 build 的 artifact → H-1**；整個 CI 說謊 → R-a | run 紀錄 | 公開 repo 的 artifact 5 天內誰都能下載（rootfs 本身也是，所以 O1 對 CI 的那一份本來就做不到，應列為殘餘） | 任一 job 紅 → 出不了版 | runtime token 可寫 artifact 與 cache → H-1 | 要修 |
| F-108a′：簽章電腦讀 JSON | — | 大小上限；巢狀 → H-10 | 拒簽訊息 | — | 16 MB | 純 Python | 可以 |
| `record()` → Batman-P `releases/` | — | 中斷後重簽 → **H-5** | jsonl + log | — | — | — | 要修 |
| F-108b：`sbom-record` → Batman-P | 來自 PR run 的 SBOM 內容由對方決定 | **路徑穿越、tar member 規則 → H-2** | git | 被植入的 workflow 讀私有 repo → H-2 | tar header 數量、gz 炸彈 → H-2 | 植入 `.github/workflows` → H-2 | 要修 |
| F-108c：Batman-P 報告 ↔ grype 資料庫（DFD 裡沒有編號，建議登記為 B14 的子流或新邊界） | 只讀自己的 repo | 假的資料庫 ⚠️；canary 擋「完全不比對」 | workflow 紀錄 | 惡意 SBOM 加上 grype 解析器的漏洞 → token 只有 `contents: read`（H-2 的輸入檢查也降低這個風險） | 資料庫不回應 → 紅；活著但不回應 → H-9 | `contents: read` | 加上 H-11、H-13 |
| F-108d：上游 → `ots-images` | digest 與雜湊 | S-e | 來源證明 | 無秘密 | 上游的限制 ⚠️ | build job 沒有 `id-token` | 可以 |
| B9：燒卡 | 驗證副本 | 複製之後換檔 → 沒有影響；**golden 子樹解開 → H-3**；旁路的讀者 → **H-4** | 印出驗證結果 | 硬連結與 0444 → H-6（實測已緩解） | FIFO、`gh` 卡住 → H-6、H-9；容量 → H-7 | 以 root 解析不受信任的映像 → H-3 | 要修 |
| F14：節點（T2） | — | p6 上的檔＝golden（改由節點既有的 refresh 保證，H-3） | firstload.log | — | 沒有 golden → H-8 | p6 掛載時是 `nodev,nosuid`（`95-batman-storage` 的 p6 mount 註解） | 可以，修 H-3 之後 |

## 3. R-n 涵蓋

| R-n | 本設計 | 判定 |
|---|---|---|
| R39（客戶如何驗證自己跑的是什麼） | 加了 SBOM 的雜湊綁定，但客戶拿不到 SBOM（O1） | 部分；H-12 |
| R80（沒有資料要顯示為未知） | 報告沒有 SBOM 時是紅的；但沒記錄的現場版本看不見 | 部分弱化；H-11 |
| R13（節點的回報只是主張） | 不受影響 | 維持 |
| R77、R115、R82（F14 的更新權限） | 節點與更新路徑都不改 | 維持 |
| §10-20 R-a | SBOM 隨 rootfs 一起說謊（S1）。範圍有寫清楚，但 H-1 那條「`sbom` job 是較低權限的元件」的主張要拿掉或修好 | 維持，主張要改 |
| §10-20 R-d（簽章電腦） | 燒卡電腦是不是簽章電腦沒有寫；H-3 會在燒卡時多出以 root 解開子樹 | 可能弱化；H-3 |
| R10 的不變量（#405：一個版本只簽一次） | 中斷後重簽會產生第二份 S | 違反（既有缺陷，本單的中斷表把它寫成正常）；H-5 |
| S-b | 宣稱「不再擴大」，但 §3.8 擴大了 | H-3 |
| S-c、S-d、S-e、S-f | 都有名字、有去處，殘餘列在 §10 第 20 條 | 可以 |
| R-a 的範圍 | 有名字（§11），有負責人（#73） | 可以 |

**每一條安全主張的負向測試**：H-1、H-2、H-3、H-4、H-5 的主張目前都沒有負向測試（或者測試本身就測錯了：RS-REC2），上面各自寫了負對照。其他已有的（T-O2a、b、e、f、g，RS-R18c 到 f，T-CVE2 到 4）都有負對照。

## 4. 生命週期與狀態圖

- 節點狀態（§6d）：照 `lifecycle-states.md` 走過 T2、T8 與 F6、S-p6、S-slot、S-bench，沒有缺漏。修了 H-3 之後，T2 的第一次開機多一件事，由 refresh 補齊設定檔；這是既有的轉換內的行為，不是新的狀態。
- 缺的列：
  - 依賴「活著但不回應」（H-9）；
  - 「燒卡電腦就是簽章電腦」這個平台列（H-3）；
  - `record()` 中斷之後重跑（H-5）。
- 狀態圖沒有更新到 v4（H-14）。

## 5. 既有做法與專利

- 既有做法的調查有寫，而且第三輪之後重做過。in-toto CycloneDX predicate、SLSA、rebuilderd 這幾個結構選擇都有依據。
- 現成平台對照有寫明每個平台缺什麼。
- 沒有遇到專利，我在審查中也沒有遇到。

## 附錄：實測輸出（只讀）

```
$ wsl sysctl fs.protected_hardlinks fs.protected_symlinks fs.protected_fifos
fs.protected_hardlinks = 1
fs.protected_symlinks = 1
fs.protected_fifos = 1

$ ls -la /tmp/rf108/usr/share/batman/payload-golden/opentakserver/   (15 個一般檔，沒有子資料夾)
batman-payload-opentakserver.init eud-gateway.pyz ots-db.hardening.env ots.fw4.uci ots.hardening.env ots.manifest
ots.net.alloc ots_eud_gateway.hardening.env rabbitmq-definitions.json rabbitmq-extra.conf rabbitmq.hardening.env
reconcile-resources.sh verify-profile-ots-record.sh verify-profile-ots.sh

release-build.yml:45-48   - uses: actions/download-artifact@9000827c…  with: name: firmware-ekh-bcm2711  path: out
upload-artifact@cf430e03 action.yml, overwrite: "If true, an artifact with a matching name will be deleted before a new one is uploaded."
release_sign.py (405 branch) record():   rd.mkdir(parents=True, exist_ok=False)
release_sign.py r10_version():           log = read_jsonl(c.log) or []   (只讀 log)
card405.sh:75   bench=0; printf '%s\n' "$stamp" | grep -qx 'BATMAN_BENCH_TRUST=T' && bench=1
card405.sh:147  P6_MB=${P6_MB:-200}
95-batman-storage:722  refresh_payload_config      # payload-config-golden: refresh p6 tenant config from the baked image
```
