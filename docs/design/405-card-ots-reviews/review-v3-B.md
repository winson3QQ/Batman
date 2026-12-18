# #405 A 組設計 v3（`405-card-ots-design-v3.md`）審查：第三輪，審查者 B

日期：2026-12-19。只讀原始碼與文件；沒有碰真機、沒有連網、沒有改任何 repo 檔。
- Batman 工作樹在 `5d4d5e33`（v3 設計 commit）。
- Batman-P #108 分支 `test/108-cve-collect`（`C:/src/v203/BP-108`，`699811f`）。
- firmware 本機樹。

本輪重點：供應鏈與 CI。具體範圍：
- `ots-images.yml` 規則與 lint 拆分；
- `fetch-pinned.sh`；
- CI 的 dockerd 27.3.1；
- `images.source` 與 PR 檢查（§4.2a）；
- 發布腳本與權杖；
- Batman-P 的 SBOM 讀者；
- R1 與 R11 的新增項、`--allow-ots-image-change`；
- 合併順序；
- 威脅模型。

擁有者的決定（12-18 結構 ①、12-19 32 GB 與 SBOM 放 Batman-P）我**不重新爭論**，只檢查有沒有正確套用。

讀過的檔案：
- 設計 v3 全文、`405-card-ots-flow.mmd`、`405-card-ots-prior-art.md`（§5、Implications）、第二輪 B 的審查。
- `scripts/lib/release_sign.py`：`:1-60`、`:225-336`、`:376-400`、`:590-852`。
- `scripts/check-payload-manifest.sh`：全段。
- `feed/batman-payload-host/Makefile:140-185`。
- `.github/workflows/ci.yml`：`:1-40`、`:425-470`；`payload-manifest-sync.yml`。
- `deploy/ots/`：`Dockerfile`、`build-arm64.sh`、`ots.manifest`。
- `scripts/lib/card405.sh`：`:30-40`、`:140-175`。
- `95-batman-storage:500-506`；`scripts/daily-validation.sh:612-640`。
- `255-threat-model.md`：§2 B1–B17、§4 行為者、§5.6 F14、§10 第 7、20 項、R39。
- Batman-P：`.github/workflows/cve-report.yml`、`scripts/cve-collect.py`（全文）。
- firmware：`feeds.conf.default`。

## 判定：REJECT（design MAJOR 兩條）。這是第三輪，停止規則適用，見文末

結構 ① 本身套用正確。第二輪的 M3（SBOM 改放 Batman-P）、M5（清單移出 golden）、m1、m4、m5、m6、m7 都真的改好了。

但第二輪 M1 要的是「把清單綁到 run 和釘選」，v3 把這個綁定放在**合併時**：
- 檢查放在 PR 上，可是這個 repo 的 PR 檢查不是必過的；
- 檢查跑的是 PR 自己那一版的程式；
- 改釘選時，這個檢查會造成死結。

而離線的 R11 只做 lint，lint 的對象還是錯的 commit（M1）。

第二輪 M3 的讀者有了，但 `cve-collect.py` 拿不到「哪些組已簽、在現場」的資料。§12、T-B1 宣稱的「golden 有、SBOM 沒有 → 紅」做不出來（M2）。

---

## 第二輪（review-v2-B）逐條核對

| 第二輪 | v3 宣稱 | 核對結果 |
|---|---|---|
| M1 PR 這一步沒有機器檢查；先後沒綁 | 加了 `images.source`、PR 檢查、拿掉 push、R11 lint、R1 分段 | ⚠️ **只修一半**。<br>✅ 已修：`images.source` 有了；拿掉 `push` 確實消掉「兩組 artifact」。<br>❌ PR 檢查不是必過的（`ci.yml:5`：「main has no required status checks」）。<br>❌ `pull_request` 跑的是 PR 自己的 `ci.yml` 與 `check-ots-images.sh`。<br>❌ 改釘選時會死結。<br>❌ R11 lint 的是 pin 那一版的 workflow，不是建出這組映像的 `source` commit 那一版。<br>見 **M1**。 |
| M2 GitHub 帳號被盜宣稱過度；權杖 | 照實寫「S 擋不住」，加 X22、fine-grained token、T-K1 | ⚠️ 大致修好。<br>但 §15 和 L5 還把「R11 lint」列成擋 X22 的手段，可是 lint 是對 workflow 文字的黑名單，蓄意的作者很容易繞過（M1 c）。<br>權杖的實際影響範圍寫得不完整（m1）。 |
| M3 SBOM 沒有讀者；grype 在公開 repo | SBOM 放進 Batman-P `ots/<set>/`；`cve-collect.py` 加讀者；公開 CI 不跑 grype | ⚠️ 部分修好。<br>✅ 公開 CI 不跑 grype；SBOM 長期放在私有 repo。<br>❌ 讀者沒有資料可以判斷「哪一組在現場」。<br>❌ SBOM 的格式契約和 `check_sbom`（`cve-collect.py:188-200`）對不上。<br>見 **M2**。 |
| M4 CI 的 docker 不是節點的讀者 | CI 起一個釘住雜湊的 dockerd 27.3.1，建、存、載都用它 | ⚠️ 主要問題修好了。<br>❌ 「節點的 dockerd 換版時，CI 也要跟著換」這件事沒有人執行。`engine=27.3.1` 是寫死的值，韌體升 dockerd 時不會有任何東西變紅。這正是 M4 那一類問題，見 **M1 d**。<br>另有實作細節，見 m2。 |
| M5 golden 多出的檔被 refresh 搬到 p6 | 改裝到 `payload-images/`，不在 golden 裡 | ✅ 已核對：<br>• `95-batman-storage:506` 只走 `payload-golden/*/`；<br>• `chk_golden`（`daily-validation.sh:619-627`）也只看 `payload-golden`；<br>• `check-payload-manifest.sh:63` 的 regex 抓得到新的三行。 |
| m1 bench 的 T 是公開的 | 每個 channel 都把讀到的內容當不可信輸入；bench 的輸出字句不同；加 T-C7 | ✅ |
| m2 lint 檢查不到宣稱的釘選 | 拆成 `lint_generic`、`lint_release`、`lint_ots_images`；加入宣稱的各項 | ✅ 照第二輪要求修了。<br>⚠️ 剩下兩個缺口：lint 看不到 workflow 呼叫的腳本，FETCH 規則也只認 curl 和 wget（M1 c）。 |
| m3 L5 的情況沒畫；合併順序 | 補畫，加 §4.6 | ⚠️ 補了一部分。<br>❌ PR 檢查本身沒有回應或拒絕的情況沒畫。<br>❌ Batman-P 的 SBOM PR 與 `cve-collect` 那一段沒畫。<br>❌ 跨邊界的箭頭沒有標邊界編號。<br>❌ 合併順序和 B 組同時改 `release_sign.py`。<br>見 m4、m5。 |
| m4 信任清單等 | §15、§16 補上 | ✅ 補了。另有 R-a 期限沒有交代，見 m6。 |
| m5 先刪再建 | 改成只補不刪 | ✅<br>⚠️ 比對的是 `.gz` 位元組：不同電腦上的 gzip 版本不同，就會誤判成「內容不同」（m3）。 |
| m6 prior-art 推論過時 | 加註、標成 v1 時的推論 | ✅ `405-card-ots-prior-art.md:96-99` 已加註。 |
| m7 R39 範圍 | 改成「對寫上卡的那一組成立」 | ✅ |

---

## 發現

### M1 — MAJOR — design（供應鏈、生命週期、介面契約）：「清單＝那個 run 的產物、釘選沒變」這個綁定放錯了地方

綁定在合併時檢查，可是合併時的檢查不是必過的、可以被 PR 自己改掉，改釘選時還會死結。真正離線、在擁有者手上的 R11 又只做 lint，lint 的對象還是錯的 commit。

**a. 改釘選會死結（生命週期：升級 OTS、修基底映像的漏洞）**

- §4.2a 第 1 步在**每個** PR 上檢查「釘選自 `images.source` 的 commit 起沒變」。
- §4.1 只有 `refs/heads/main` 上的 dispatch 能產出一組映像，§4.2a 第 2 步也要求 run 必須是 main 上的 dispatch。

所以，一個改 Dockerfile 或 lock 的 PR 一定是紅的。要讓它變綠，需要一組用新釘選建出來的映像；可是新釘選要先合進 main，才建得出那組映像。

§4.2a 寫的兩條出路都走不通：
- 「等新的一組映像、PR② 換掉 `images.*`」：新映像要先有新釘選在 main 上，而新釘選的 PR 就是現在這個紅的 PR。
- 「同一 PR 一起換」：PR 分支上的 run 被第 2 步拒絕。

實際上會發生的是：
- 因為不是必過（`ci.yml:5`），紅的 PR 照樣合併；
- 從那一刻起到 PR② 合併為止（中間要經過 dispatch、建置、發布、審查），**所有無關的 PR 都是紅的**；
- 紅燈被當成常態，這個檢查也就失去意義。

追溯表沒有「改釘選」這條路徑，§9 生命週期也沒有這一列。

**b. 合併時的檢查擋不住什麼**

- `ci.yml:5` 寫明「main has no required status checks」，紅的 PR 可以合。
- `pull_request` 跑的是 PR 自己 merge ref 上的 `ci.yml` 與 `scripts/ci/check-ots-images.sh`。PR 可以在同一個 diff 裡把檢查改成永遠綠。§4.2a 寫的是「能改 `ci.yml` 的人能拿掉它」，實際上任何開 PR 的人都可以，包括 fork。
- 競爭：PR② 的檢查跑完之後，另一個改釘選的 PR 先合進 main，PR② 合併時沒有重跑。結果 main 上的 `images.*` 已經和釘選不一致，要等到下一個 PR 才會紅，而在那之前就可以簽章。
- 威脅模型 §10 第 20 項的 R-e（三個 repo 都要有綁定管理員的 branch protection，「owner to set」）在 v3 沒有提到。

**c. R11 lint 的對象錯了，範圍也太小**

- 這組映像是在 `images.source` 的 commit 建出來的，R11 讀的卻是 R8 pin 那一版的 `ots-images.yml`（設計 §4.5 第 1 點）。兩者可以相差很多個 commit。
- §4.2a 第 1 步檢查的路徑只有 `Dockerfile`、`*.lock`、`profile.yaml`、`ots.manifest`。workflow 本身、`scripts/ci/fetch-pinned.sh`、workflow 會跑的腳本都不在裡面。

所以下面這條路全部會過：
1. 合一個改 workflow 或 `fetch-pinned.sh` 的 commit，例如讓 `fetch-pinned.sh` 不比對雜湊，或在 `run:` 裡改映像；
2. dispatch；
3. 再改回去；
4. `images.source` 指向那次 run。

結果：PR 檢查的第 1、2 步都過，R11 lint 的是已經改回去的乾淨版本，也過。

lint 本身是對 workflow 文字的黑名單（`release_sign.py:596` 的 FETCH 只認 `curl`、`wget`；`_steps` 用正則切段）。它看不到被呼叫的腳本，也看不到 `python -c urllib`、`gh release download`、`git clone`、`pip download` 之類的寫法。所以 lint 能防的是我們自己的失誤，防不了 X22。

§15 第 3 點（「擋的是：R11 在擁有者手上離線跑 lint（拿掉檢查的 workflow 過不了）」）與 L5 的 Note（`405-card-ots-flow.mmd:56`）都宣稱過頭。

**d. 讀者版本的綁定沒有人執行（第二輪 M4 那一類）**

- `engine=27.3.1` 是 PR 檢查寫死的值（§4.2a 第 2 步）。節點的 dockerd 版本由 firmware `feeds.conf.default:4` 釘住的 openwrt/packages commit 決定。
- 本機 firmware 樹裡沒有 `feeds/packages/utils/dockerd/Makefile`（feed 沒有 checkout），所以設計 §14 那條證據在這裡查不到 ⚠️。
- firmware 換 packages feed、dockerd 升到 28 時，Batman 這邊沒有任何東西會變紅。CI 會繼續用 27.3.1 當讀者，節點上跑的卻是 28。§9 生命週期也沒有「依賴元件升級」這一列。

**修正**（不新增信任根、不改結構 ①、證明仍只做稽核）

不變式要在**簽章時、離線**檢查，放在 R11。用的都是既有工具：`c.file_at`、`git`、`c.rootfs_cat`、records clone。R11 從**已驗的 rootfs** 讀 `payload-images/opentakserver/images.source`，然後：
1. `commit` 是 40 hex，是 pin 的祖先，而且在 Batman `origin/main` 上（`is_ancestor`，`release_sign.py:107`）。
2. `git diff --quiet <source> <pin> -- <輸入集合>`，不相等就拒簽。輸入集合寫成一個常數：
   - `deploy/ots/Dockerfile`、`deploy/ots/*.lock`、`deploy/ots/profile.yaml`、`deploy/ots/ots.manifest`；
   - `.github/workflows/ots-images.yml`；
   - `scripts/ci/fetch-pinned.sh`；
   - workflow 呼叫的每一支腳本。

   這一條同時解決 a（不變式改在簽章時檢查，合併時不再需要擋）和 c（改了又改回去的 workflow，現在也算在輸入裡）。
3. lint 對 **`source` commit** 那一版的 `ots-images.yml` 跑（pin 那一版也跑）。
4. rootfs 的 dockerd 版本（opkg 的 `usr/lib/opkg/info/dockerd.control` 裡的 `Version:`，⚠️ 換成 apk 時路徑不同）要等於 `images.source` 的 `engine=`。這一條補上 d。
5. rootfs 的 `images.sha256` 要等於 pin 上的 `deploy/ots/images.sha256`，也要等於 records clone（Batman-P）裡的 `ots/<set>/images.sha256`；`<set>` 由 `source` 的 run 編號決定。Batman-P 那一份是發布腳本在證明通過之後寫的。這一條順便把 M2 需要的資料寫進簽章紀錄。

PR 檢查的處理：
- 第 1 步改成**警告**（加 label，或在摘要寫「images stale」），不再是紅燈，避免死結；
- 第 2 步（動到 `images.*` 的 PR）維持紅燈；
- 設計照實寫：這個檢查是建議性的，除非擁有者依 R-e 把它設成必過的檢查（擁有者決定）。

§15 與 L5 改寫：
- 對 X22 而言，lint 只防失誤；
- 擋得住的是 R11 上面的 1–5 項（離線，攻擊者改不了擁有者手上的那份 `release_sign.py`，除非這個改動也出現在 R1 的清單裡）；
- 再加上 R1 的人工核對。

R1 的分段清單（§4.5）也要列出上面輸入集合的變動，不能只列 `images.*` 和 `ots.manifest`。

追溯表要新增 T-S4，每列附負對照：

| 情境 | 結果 |
|---|---|
| `source` 之後改過 lock | 拒簽 |
| workflow 在 `source` commit 是壞的、在 pin 已經改回 | 拒簽（只 lint pin → 簽得過，這就是負對照） |
| rootfs dockerd 版本 ≠ `engine` | 拒簽 |
| Batman-P 沒有 `ots/<set>/`，或它的 `images.sha256` 不符 | 拒簽 |
| `source` 不在 `origin/main` | 拒簽 |

T-Q1 也要加一列「改釘選的 PR → 警告，不是紅燈」，並且畫一張「升級 OTS 版本」的 L5 變體。

### M2 — MAJOR — design（介面讀者、#108 O6）：`cve-collect.py` 沒有資料判斷「哪些組已簽、在現場」，SBOM 的契約也和讀者對不上

**情境**

- `cve-collect.py` 只讀 Batman-P 的 checkout：`sign-records.jsonl`、`releases/`、`field/`、`cve/`（`cve-collect.py:12-13`、`:216-282`）。
- 它讀不到 rootfs，也讀不到 Batman 的 `payload-images/` 或 `deploy/ots/images.sha256`。簽章紀錄（`release_sign.py:770-773`）也沒有記 OTS 那一組。

所以：
- §12「`cve-collect` 對『golden 有、SBOM 沒有』的組轉紅（T-B1）」做不出來；
- T-B1「有 `images.sha256` 而缺 SBOM → 紅」只能比對**同一個 Batman-P PR** 裡的兩個檔，可是兩個檔是一起寫的，缺的時候會一起缺；
- 一組映像如果沒有經過發布腳本的 SBOM PR（PR 沒合、腳本中途斷掉、有人手動上傳 release）卻被簽進韌體，報告裡**不會出現它，也不會轉紅**。這正是 O6（「報告也涵蓋現場版本」）要防的情況，第二輪 M3 的核心問題又回來了，只是範圍變小。

**格式契約對不上**

- `check_sbom`（`cve-collect.py:188-200`）要求 `specVersion == "1.6"`，而且 `metadata.component.version == version`。這裡的 `version` 對 `releases/` 是韌體版本，對 `field/` 是資料夾名稱。
- §6 只寫「CycloneDX JSON（#108 的 `sbom_json.py` 讀法），`metadata` 記 tar 的 SHA-256（照 #108 的綁法）」。#108 的綁法是 `image_sbom.py` 寫的 rootfs、boot.img 專用屬性，`sbom_json.load` 回傳的是 `root, boot, ver`。syft 不會寫這些屬性。

所以設計沒有寫清楚：
- 屬性叫什麼名字；
- 誰在 syft 輸出之後補寫（CI 的哪一步）；
- `metadata.component.version` 要放什麼（set 名稱？）；
- 這個 syft 版本輸出的 `specVersion` 是不是 1.6 ⚠️。

**另外兩點**

- `cve-collect.py:33` 的 `SPARSE` 和 `cve-report.yml:23-30` 的 sparse 清單都要加 `ots/`，而且 self-check（`:124-125`）要求兩者完全相同。T-B1 沒有這一列。
- 現有節點上跑的是 WSL 手動建的那組，tag 和 CI 建的一樣，位元組不同。它不在任何 SBOM 裡，§16 也沒有交代。#108 本來就有給這種情況用的 `field/<v>-<sha12>/`（擁有者自述），應該走那條，或寫成殘餘。

**修正**（用既有的 C12 做法，不新增機制）

- `record()`（`release_sign.py:764-789`）把 rootfs 的 `payload-images/opentakserver/images.sha256` 和 `images.source`，寫成 `releases/<v>/ots-images.sha256` 與 `ots-images.source`，並把它們的雜湊放進紀錄的 `sha256` 欄位，和 SBOM 同一種方式。M1 修正第 5 點已經在讀這兩個檔。
- `cve-collect.py` 對每一筆帶有 `ots-images.sha256` 的簽章紀錄，要求：
  - 有一個 `ots/<set>/`，它的 `images.sha256` 和紀錄相同；
  - 每一行 tar 都有一份 SBOM，SBOM 裡記的 tar 雜湊（屬性名稱在 §6 定死，例如 `batman:tar-sha256`）和那一行相等；
  - 缺任何一項 → 紅。
- `retired.txt` 只能退役「沒有任何未退役的已簽版本引用」的組；否則紅，或至少警告。
- §6 的 SBOM 那一列要寫出：屬性名稱、`metadata.component.version` 的值、`specVersion`、補寫屬性的 CI 步驟。
- 舊的 WSL 那組走 `field/`，或列為殘餘。

T-B1 要加的列：
- 紀錄有 OTS 組、Batman-P 沒有 `ots/<set>/` → 紅（負對照：今天的 `cve-collect.py` 不讀，所以是綠）；
- tar 雜湊不符 → 紅；
- `SPARSE` 沒加 `ots/` → self-check 紅。

### m1 — MINOR — design（安全、秘密）：發布權杖對 Batman-P 的寫權等於整個 records repo

- Batman-P 就是 `--records` 那個 repo（`release_sign.py:6`）。`contents: write` 的權杖可以改：
  - `sign-records.jsonl`、`releases/<v>/`；
  - `cve/grype.yaml`（裡面的 ignore 規則可以讓報告安靜下來）；
  - `ots/retired.txt`；
  - `field/`。
- R1 只比對紀錄的最後一筆和本機 log（`release_sign.py:335`），更早的紀錄被改不會被發現。
- §4.2 寫「SBOM 經 Batman-P 的 PR（擁有者合併）」，但這只是慣例，沒有被強制：
  - 開 PR 需要 `pull_requests: write`，設計的權杖範圍裡沒有；
  - 用 `contents: write` 可以直接推到 main，除非 Batman-P 有 branch protection。私有 repo 能不能設，要看擁有者的 GitHub 方案 ⚠️。
- 修正：§15「秘密」照實寫出這個範圍。發布腳本只上傳 release 檔，並印出 `ots/<set>/` 的內容，由擁有者用自己的身分 commit。T-K1 加一列「權杖推 Batman-P main」，照實記錄結果。
- 要不要把 OTS 組放到另一個私有 repo，會碰到擁有者 12-19「放 Batman-P」的決定，所以只列出來，不建議改。

### m2 — MINOR — implementation detail：CI 自己起的 dockerd 27.3.1，有幾件事要釘清楚

以下是 Docker 行為的知識，這次沒有讀原始碼也沒有實測，都標 ⚠️：
- 靜態 tgz 不含 buildx。CLI 23 以後，`DOCKER_BUILDKIT=1` 但沒有 buildx 時會報錯；沒設時會退回舊的 builder。所以「用這個 dockerd 內建的 BuildKit 建」（§4.1 第 3 步）要嘛另外用 `fetch-pinned.sh` 釘一個 buildx，要嘛寫明用舊 builder。
- dockerd 沒給 `--containerd` 時，會先找 `/run/containerd/containerd.sock`。runner 上有系統自己的 containerd，所以這個 dockerd 會接到**另一個版本**的 containerd。要明確起 tgz 裡的 containerd，再用 `--containerd` 指過去。
- 要另外給 `--pidfile`、`--bridge=none` 或 `--iptables=false`，避免和 runner 自己的 dockerd 衝突。

測試：T-O2 要斷言 `docker version` 的 Server 是 27.3.1，`docker info` 的 containerd 版本是 tgz 裡那一版。

### m3 — MINOR — implementation detail：PR 檢查與發布腳本的細節

- 第 2 步除了比對 artifact 裡的 `source`（那是 run 自己寫的），還要用 `gh run view --json headSha,event,headBranch,path` **另外**確認 commit 等於 `images.source` 的 `commit=`。
- `images.source` 在進 shell 之前要嚴格驗格式：`run` 全是數字、`attempt` 全是數字、`commit` 是 40 hex，不能直接拿去插值。
- run 會有多次 attempt：artifact 名稱 `ots-images-<run>` 和 release 名稱都沒有帶 attempt，應該帶上。
- 發布腳本的 `gh attestation verify` 加上 `--source-digest <commit>`。`release_sign.py:379` 已經這樣做。
- 「相同就補齊」要比對 tar 的 SHA-256（解壓後），或比對 release 裡的一份雜湊清單，不要比 `.gz` 位元組。換一台電腦，gzip 版本不同，輸出就不同。
- `payload-manifest-sync.yml` 的 `paths:` 不含 `deploy/ots/images.*`、`*.lock`。§4.2a 第 3 步放在 `check-payload-manifest.sh`，所以要寫明由 `check-ots-images.sh` 呼叫它，或把這些路徑加進 `paths:`。
- 遇到 GitHub API 5xx 時要 fail-closed（紅），而且要寫出來。

### m4 — MINOR — design（階梯圖）：L5 還缺規則要求畫的部分

- PR 檢查和 GitHub 之間：沒有回應、拒絕、中途重啟。
- 發布腳本 → Batman-P SBOM PR → `cve-collect` 這一段（M2 的讀者），以及結束時各方相信的狀態。
- 跨邊界的箭頭要各自標邊界編號（B17、B14）。現在只寫在 Note 裡。
- 「升級 OTS 版本」的變體（M1 a）。
- `405-card-ots-flow.mmd:56`、`:62` 的「Checked: … R11 lint」和「== true when the PR check and R11 passed」要照 M1 改寫。

### m5 — MINOR — design（合併順序）：`release_sign.py` 有兩個寫入者

- §4.6 的 PR① 包含 lint 拆分，也就是改 `release_sign.py`。§4.5 卻寫 R1、R11 的修改「在 #405 B 組之後改，同一檔」，放在 PR③。B 組（S-b、簽章中斷保護）也會改這個檔。
- firmware CI 的 `--lint-workflows` 入口（`release_sign.py:818-829`）拆分之後，只能對 firmware 樹跑 `lint_generic` 加 `lint_release`。如果誤把 `lint_ots_images` 也套上去，firmware 樹裡沒有 `ots-images.yml`，會報「is missing」，firmware CI 就紅了。
- 修正：lint 拆分移到 PR③，或寫明和 B 組的先後；T-O4 加一列「firmware CI 入口的輸出不變」。

### m6 — MINOR — design（威脅模型）

- 威脅模型 §10 第 20 項：R-a 接受到 v3.0 為止，前提是 #73（rootfs 可重現）。OTS 映像不是 rootfs，§16 要寫明 v3.0 的前提包不包含 OTS 映像，或者給它另一個期限。
- R-e（branch protection）和 M1 b 有關，§15 要提到。
- 新節點的映像和舊節點的 WSL 映像 tag 相同、位元組不同。R39「`loaded/` 的 tar 對 rootfs 的 `images.sha256`」對現有節點不成立；同 tag 換一組映像的 OTA 之後也不成立。§15 的 R39 那一行要寫進這兩種情況。

### m7 — MINOR — implementation detail：`--allow-ots-image-change` 的紀錄與比對來源

- `record()` 的 entry（`release_sign.py:770-773`）沒有這個欄位。要加上 `allow_ots_image_change`，T-S3 斷言紀錄內容。
- 上一版的 Batman pin 直接用 `c.prev["feed"]`（紀錄本來就有這個欄位）。§4.5 寫的「上一版的 firmware commit → 它的 Batman pin」那一段可以省掉。

---

## 先前技術（第 0 項）

- 有這一節，結構也說得清楚。§3 補了「CI 建出的雜湊經 PR 進清單」那一列。**沒有先前技術方面的 MAJOR。**
- M1 的修正（簽章時離線重查整條綁定）就是 lockfile 與 TUF 類系統的做法：簽章者對要簽的 target 驗證它的來源紀錄。§3 那一列可以補一句「核對點在簽章時，不在合併時」。
- 調查寫「No patent documents met」（`405-card-ots-prior-art.md:90-92`）。我這次沒有另外做專利檢索，也沒有看到哪一部分照著某個特定專利方法做。
- moby v27.3.1 `load.go` 的上游事實：這次不能連網，**沒有重新核對** ⚠️。

## 有查過、成立的部分

- `95-batman-storage:505-506`：refresh 只走 `payload-golden/*/`。`payload-images/` 確實不會被搬到 p6。
- `check-payload-manifest.sh:63` 的 regex 抓得到 `../../deploy/ots/images.*` 那三行。
- `release_sign.py`：
  - `:334` 有 `c.prev`，`:770` 的紀錄有 `feed`；
  - `:264-271` 的 `file_at` 可以讀任意 commit 的檔，`:273-278` 的 `rootfs_cat` 可以讀 rootfs。M1 和 M2 的修正都只用這些既有工具。
- `lint_workflows`（`:623-664`）：`RELEASE_WF` 寫死、`CACHE_GUARD` 例外、FETCH 只認 curl 和 wget，和設計的描述相符，拆分是必要的。
- `ci.yml:429` 是 `ubuntu-24.04-arm`；`ci.yml:447-449` 是 `curl | sh` 裝 grype，可以拿來當 T-O4 的負對照。
- `cve-report.yml` 的 `scan` job 是 `permissions: {}`、grype 有釘雜湊。`cve-collect.py` 的 JSON 上限和 lstat 檢查都完整，加 `ots/` 讀者時可以照用。
- `card405.sh:170` 確實只做空的 p6，映像大小 `4016 + P6_MB + 2`（`:147`）。

## 追溯表要新增的列（總結）

- **M1**：
  - T-S4（R11 離線綁定的五項，各附負對照，其中一項是「只 lint pin 那一版」）；
  - T-Q1：改釘選的 PR → 警告，不是紅燈；
  - 「升級 OTS」的 L5 變體。
- **M2**：T-B1 加三列：紀錄有 OTS 組而 Batman-P 缺 `ots/<set>/` → 紅；tar 雜湊不符 → 紅；`SPARSE` 不一致 → self-check 紅。
- **m1**：T-K1 加「權杖推 Batman-P main」，照實記錄結果。
- **m2**：T-O2 斷言 server 版本與 containerd 版本。
- **m3**：T-Q1 加 headSha 不符 → 紅、`images.source` 格式錯 → 紅、API 5xx → 紅。T-P1 加「gzip 版本不同但 tar 相同 → 補齊，不拒絕」。
- **m5**：T-O4 加 firmware CI 入口的輸出不變。
- **m7**：T-S3 斷言紀錄裡有這個欄位。

## 停止規則：三輪的發現有什麼共同點

這是同一個機制的第三輪，仍有兩條 design MAJOR，所以照規則不再改版，先交給擁有者決定結構。

三輪 B 的發現都落在同一條鏈上：「CI 的 run → repo 裡的清單 → 簽章的韌體 → 卡與 CVE 報告」。每一輪都是某一段綁定被**宣稱**在某個地方檢查，而那個地方其實做不到：
- 第一輪：卡片工具在攻擊者的權限域裡用 `gh` 驗。
- 第二輪：靠人眼比對 run 編號；SBOM 的讀者根本不存在；CI 的讀者不是節點那一個。
- 第三輪：綁定放在不是必過、會死結的 PR 檢查上；R11 lint 的是錯的 commit；報告的讀者拿不到資料。

**共同點**：結構 ① 本身沒有錯（擁有者已定）。問題是綁定的核對分散在多個線上、建議性質、由別人控制的步驟裡，沒有一個**離線、在擁有者手上、而且一次核對全部綁定**的檢查點，結果也沒有寫進讀者讀得到的紀錄。

**建議**（不改結構 ①，只集中核對點）：把 R11 定為 OTS 那一組**唯一**的核對點：
- 對 `source` commit 與 pin 之間的輸入做 diff；
- lint `source` commit 那一版的 workflow；
- 比對 dockerd 版本；
- 比對 Batman-P 的那一組。

再由 `record()` 把這組寫進簽章紀錄，供 `cve-collect` 讀。PR 檢查降成建議性質。

這樣 M1 和 M2 用同一處、既有的程式碼就能解決。要不要這樣集中，請擁有者決定，之後再進下一輪審查。
