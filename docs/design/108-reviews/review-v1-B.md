# #108 SBOM 設計 v1：審查 B（獨立、對抗式）

審查者 B，2026-12-14。對象：`docs/design/108-sbom-design-v1.md`（以下稱「設計」）與 `108-prior-art.md`、`108-ladders.mmd`、`108-sbom-states.svg`。
重點依委託：安全與發版信任鏈。規則：擁有者全域 CLAUDE.md「Design review」、`Batman-app/docs/design/REVIEW.md`、`255-threat-model.md`、`security-architecture.md` §16、`lifecycle-states.md`。

**判定：APPROVE-WITH-CHANGES**——結構（自建可重現產生器 + 第六個被證明的檔 + 簽章端重跑 R18；容器用 syft）站得住，prior art 有做、理由成立。但有 5 個 **design MAJOR**（3 個安全、1 個「漏列」、1 個介面讀者／擁有權）尚未解決，照規則要改設計、整份再審一輪。

讀取範圍說明：全部唯讀。WSL 裡的指令只讀 `/tmp/rf108` 與 CI 產物；其中一次 `unsquashfs -lls` 的輸出暫存在 `/dev/shm`、同一條指令內刪掉（除此之外只寫本檔）。沒有 ssh、沒有動 git。

---

## 0. 對主張逐條查證的結果（摘要）

| 設計的主張 | 查證 | 結果 |
|---|---|---|
| CVE 報告 workflow「不在發版路徑上」，所以下載 grype 不違反 R11 lint（§3.6） | `lint_workflows` 只從 `release-build.yml` 沿 `uses: ./…` 往下走（`release_sign.py:609-649`）；`workflow_run` 觸發的 workflow 不會被走到。repo 預設 token 為唯讀（`gh api repos/winson3QQ/firmware/actions/permissions/workflow` → `"default_workflow_permissions":"read"`）。它無法寫入 release run 的產物；它產生的任何來源證明都過不了 R3 的 `--signer-workflow …/release-build.yml`（`release_sign.py:366`） | ✅ 主張就發版完整性而言成立；但信任邊界另有問題（F6） |
| R11 lint 禁止「從網址抓」 | `FETCH` 只抓 `curl`/`wget` 開頭的指令（`release_sign.py:582,647`）；釘到 40 hex 的 action 在執行時自己下載工具（例如 `anchore/sbom-action` 會抓 syft）照樣通過 | ⚠️ lint 的保證比設計 §1a 用它的方式窄（F14） |
| OpenWrt 24.10 產生器序號隨機、時間取當下、`next if !$pkg` | firmware 的 `scripts/package-metadata.pl:641-663`（`rand()` 組 UUID、`gmtime`） | ✅ |
| 產物保留 5 天 | `build-firmware.yml:359` `retention-days: 5` | ✅ |
| `release_sign.py` 本來就需要 `unsquashfs`、`mtools` | `release_sign.py:4` | ✅ |
| 只有兩個檔不屬於任何套件 | 本審查重算：`find -type f` 對所有 `*.list` 取差集，只剩 `etc/batman-build`、`etc/batman-patch-witness`（以及 opkg 資料庫）；另外 106 個**符號連結**（`etc/rc.d/*`、`usr/bin/ssh` 等 alternatives）也不在任何 `.list` | ✅（一般檔）；符號連結未被設計提到 |
| 16 個 Go 程式 | 本審查：744 個 ELF，其中 16 個含 `Go buildinf:` | ✅ |
| GPU 韌體「兩份 `VC_BUILD_ID_VERSION`」 | `mdir` 列出 `start4.elf`、`start4cd.elf`、`start4x.elf` 三份，三份都是 `cd866525…(clean)` | ⚠️ 是三份（F11） |
| `unsquashfs` 拆的時候「不保留擁有者與權限」（§6f E） | `unsquashfs -help`（4.6.1）沒有不保留權限的選項；只有 `-no-xattrs`、`-no-exit-code`。非 root 時只是做不到 chown / mknod / 保留 setuid：rootfs 有 1 個字元裝置（`-lls` 統計：`c` 1 個），`/tmp/rf108/dev` 是空的；`usr/bin/fping` 原本是 `-rwsr-xr-x`，拆出來是 `755` | ❌ 說法不對（F1、F3） |
| 「超大輸入：rootfs 被 R6 綁定，大小與今天相同」（§6f D） | R6 綁的是**壓縮後**的 117 MB；squashfs 支援稀疏檔與高壓縮比，拆出來的大小不受 R6 限制 | ❌（F1） |
| §4「斷電：擁有者電腦簽到一半 → 既有的清理」 | `release_sign.py` 沒有任何 `rmtree`、`finally`、`signal`、`atexit`（grep 0 筆）；`Ctx` 的 `mkdtemp` 從來不刪 | ❌ 沒有既有的清理（F12） |
| T-G2 / T-G6 證明「擁有者電腦」平台同一份輸出（§4 平台列） | 兩者都寫在 CI 上跑；`tests/405/release-sign-405.sh` 也只在 Batman `ci.yml:409` 跑 | ❌ 平台列的測試沒有在那個平台上跑（F3） |

---

## 1. 發現

### F1 MAJOR — design（安全）— R18 讓「被竄改的建置」(R-a) 能直接攻擊簽章電腦 (R-d)，而設計把這條路說成「只是解析」

- **情境**：被接受到 v3.0 的殘餘 R-a 是「一次被竄改的 CI run 做出的映像，擁有者照樣簽」。R18 讓這個 run 產出的 `root.squashfs` 在簽章電腦上被**整棵**拆開（§3.1 第 1 步 `unsquashfs -d <tmp>`）。解析壓縮檔與目錄表的是 `unsquashfs`（C 程式），不是設計強調的「純 Python」。unsquashfs 的歷史漏洞正好是這一類：CVE-2021-40153 / CVE-2021-41072（重複名稱 + 符號連結，寫到目的資料夾外面；4.5.1 才修）、CVE-2015-4645（heap overflow）。一個能寫到資料夾外的 rootfs 可以改擁有者的 `~/.bashrc`、Batman clone 的 `refs/remotes/origin/main`、簽章日誌——而 #405 對 R-b 的緩解正是「commit 清單從簽章電腦上的只附加日誌開始」（`405-ladders.mmd` L5：「account plus this computer … is residual R-b / R-d」）。結果：R-a 一個殘餘就能走到「帳號＋這台電腦」，那是擁有者當初沒有接受的組合。
- 另外兩個資源面：稀疏檔或高壓縮比內容可以把 WSL 的磁碟塞滿（`record()` 在寫私有紀錄與日誌時遇到 ENOSPC，正好是 `release_sign.py:744-746` 註解說的「兩邊不一致」狀態）；目錄權限是照映像設的，0500 的目錄讓非 root 的清理 `rmtree` 失敗。
- **證據**：設計 §3.1、§6f E 列、§11「不能讓 R18 在擁有者電腦上做解析以外的事：純 Python…」；`unsquashfs -help`（4.6.1）沒有不保留權限的選項；今天 R11 的 release-key gate 已經在簽章電腦上做**部分**拆解（`release_sign.py:541`：只拆 `etc/batman-build usr/share/batman`），所以這是攻擊面的**擴大**（從兩個路徑到 4554 個檔、734 個連結、457 個目錄），不是新類別；`release_sign.py` 沒有檢查 unsquashfs 版本。WSL 這台是 4.6.1（✅ 已修），#514 的專用簽章電腦版本未知。
- **修正**（不加新機制，用現成工具與既有路徑）：
  1. `release_sign.py` 開頭檢查 `unsquashfs -version` ≥ 4.5.1，不符 → rc 2（R11 的 key gate 與 R18 共用）。
  2. 不整棵拆：先 `unsquashfs -lls`（唯讀列表）→ 拒絕名稱含 `..`、絕對路徑、重複路徑的映像（rc 1）；把一般檔的大小加總設上限（例：今天的 3 倍）→ 超過 rc 1；只抽一般檔（`-extract-file` 清單，或對 ELF 與 opkg 檔逐一 `-cat`），不建立連結與裝置。
  3. 可選：在 Linux/WSL 上用 `unshare -rn`（使用者＋網路命名空間，不需要 root）跑 unsquashfs 與 mtools；做不到就明寫。
  4. §11 改寫：明說 C 解析器在被簽的資料上執行；把「R18 擴大 R-a 到簽章電腦」寫進 §10-20 的 R-d，由擁有者決定接受或要求 3。
- **負向測試**（每一條先在今天的程式上記負對照）：構造的 squashfs（a）重複名稱＋符號連結指向暫存資料夾外 → rc 1、外面沒有任何新檔；（b）一個 10 GB 稀疏檔 → rc 1、磁碟用量沒有增加；（c）一個 0500 的目錄 → 結束後暫存資料夾不在；（d）假造 `unsquashfs -version` 輸出 4.5 → rc 2。

### F2 MAJOR — design（我們自己的錯：SBOM 默默列得比實際少）— 沒有「每一個出貨的檔都有歸屬」這條

- **情境**：之後有人在 firmware 的 `files/` 疊加層或建置腳本裡放一個 C 寫的 ELF（或一個 Python 套件、一份 jar），它不屬於任何 opkg 套件。§3.3 的七條都不會觸發：第 2 條「元件數 = 已安裝數 + 固定額外元件」是產生器拿自己的數字比自己（循環）；第 5 條只管 **Go** 程式。產生器 rc 0，SBOM 少一個元件，R18 重跑也少一個（同一個產生器），兩次比對、自我測試全過——Q4「資料不齊就失敗」沒有做到。
- 同類的第二條：T-CI2 寫「對 rootfs 裡每個 Go 程式跑 `go version -m`」，如果「每個」是產生器自己找到的清單，就是循環；若產生器的 16-byte 對齊搜尋漏掉一個 Go 程式（例如 buildinfo 不在對齊位置、被壓縮的程式），它會被當成非 Go 的 ELF，沒有任何條件觸發。
- 第三條（無法由工具解決，要命名）：屬於套件的路徑，內容在安裝後被建置腳本換掉——opkg 的資料庫沒有逐檔雜湊，SBOM 會以套件版本列出一個實際不同的檔。
- **證據**：本審查重算 `/tmp/rf108`：4554 個一般檔、744 個 ELF、16 個 Go；不屬於任何 `.list` 的一般檔只有 `etc/batman-build`、`etc/batman-patch-witness`（＋ opkg 資料庫）；不屬於 `.list` 的符號連結 106 個。`check-go-toolchain.sh:24` 用的是 `go version <dir>`——**自己走整棵樹**，那才是獨立的列舉。
- **修正**：
  1. §3.3 加一條：每個一般檔必須出現在某個已安裝套件的 `.list`，或在固定允許清單（今天三項：`etc/batman-build`、`etc/batman-patch-witness`、`usr/lib/opkg/**`）→ 否則 rc 1。符號連結不算軟體，但要說明（`etc/rc.d/*` 由 postinst 產生）。`boot.img` 同理：每個檔必須被分類（kernel / GPU / dtb / overlay / config / cmdline / 授權文字），未分類 → rc 1（今天由 `check-boot-img-405.sh` 的允許清單限制，但產生器不該默默併進 `boot-configuration`）。
  2. T-CI2 明定：`go version -m <拆出的 rootfs 目錄>` 列出的**集合**必須等於產生器的 Go 程式集合，再逐行比內容。
  3. 第三條寫成已知不明（Known Unknown），放進 §10 的殘餘與 SBOM 的 `compositions`（`aggregate: incomplete` 或屬性說明）。
- **負向測試**：縮小版 fixture 放一個不屬於套件的 ELF → rc 1（今天的設計 → rc 0，這就是負對照）；放一個 Go 程式但讓產生器的搜尋漏掉（例如把 buildinfo 移到非對齊位置）→ T-CI2 紅。

### F3 MAJOR — design（生命週期：平台、依賴；發版可用性）— 跨環境的「逐位元組相同」沒有在簽章電腦上驗過，R18 失敗時也分不出「說謊」與「環境不同」

- **情境**：CI 的兩次比對（T-CI1、T-G2、T-G6）都在同一種 runner 上跑。簽章電腦的 Python、unsquashfs、mtools 版本只有在簽章當天才第一次參與。只要有一處不同（`mdir` 的輸出格式、invalid UTF-8 的處理、unsquashfs 非 root 的回傳碼），R18 每一次都拒簽，§7 的「P1 → P1 靠人」唯一出路是：改產生器 → Batman PR → firmware 換 pin → 重建 → 新的 rootfs。若當時是緊急安全更新，這條路以天計。§7「若原因是產生器不可重現，T-CI1 在 P0 就擋住」這句只對單一環境成立。
- 具體的一個：rootfs 有一個字元裝置（`-lls` 統計 `c` 1 個）。unsquashfs 4.6.1 的說明：「Exit status 2: Non-fatal errors occurred, e.g. … couldn't write permissions」。非 root 整棵拆時建不了裝置、留不住 setuid（`/tmp/rf108/dev` 空、`fping` 變 755），⚠️ 很可能 rc 2。設計 §3.1 把「unsquashfs 失敗」定為產生器 rc 2——照字面每次都 rc 2，出不了版；若實作改成忽略 rc，又會吞掉真正的部分失敗（接回 F2）。
- R18 失敗時只印一行（C7）。擁有者看不出是哪個元件不同。
- **證據**：§4 平台列「同一份輸出」的測試是 T-G2，但 T-G2 在 CI；`tests/405/release-sign-405.sh` 只在 `ci.yml:409` 跑；`unsquashfs -help` 的 Exit status 段。
- **修正**：
  1. 簽章端預檢：`release-sign.sh --selftest`（或 R18 本身的第一步）對 repo 內附的縮小版 fixture 產生 SBOM、和附上的期望檔逐位元組比 → 不同就 rc 2「這台電腦的環境不支援」，**在簽章日之前**就知道。這用既有的 fixture，不是新機制。
  2. 明定 unsquashfs 回傳碼：用 F1 的「只抽一般檔」就不會碰到裝置；並且以 `-lls` 的清單核對每個一般檔都已抽出、大小相同（Q4）。
  3. R18 不同時印出第一個不同的 `bom-ref` 與兩邊的值（經 `repr` 處理，見 F12），讓擁有者判斷。
  4. `mdir` 用 `-b`（只印完整路徑），不解析人看的格式。
- **負向測試**：在簽章電腦用另一個 Python 小版本或 `LANG=C` 跑預檢 → 相同；把 fixture 的期望檔改一個位元組 → rc 2。⚠️ 需要真機確認的：非 root `unsquashfs -no-xattrs -d $(mktemp -d)/r root.squashfs; echo $?`（firmware#50 的 rootfs），記下回傳碼。

### F4 MAJOR — design（安全：信任鏈）— `ots-images.yml` 的來源證明結構

- **情境 A**：觸發含「`deploy/ots/**` 變動的 PR」，產出又含「對 tar、manifest、SBOM 做來源證明」。同一 repo 分支開的 PR（未審的程式）就會得到一份 Batman repo 簽發的 provenance；燒卡的人「download the set」（L10 第 4 步）沒有說取哪一次 run、驗什麼。O2 若之後採用機器檢查而沒有釘 `--source-ref refs/heads/main --signer-workflow …/ots-images.yml`，PR 的 tar 也會過。
- **情境 B**：設計沒有拆 job。syft、grype 在解析上游（Docker Hub、PyPI、apt）來的內容；若它們和 `actions/attest` 在同一個持有 `id-token: write` 的 job，解析器一旦被惡意映像利用，就能對任意檔案鑄出 Batman 的來源證明。firmware 的 `release-build.yml` 已經示範了正確結構：建置 job 沒有 `id-token`，attest job 只下載、改名、雜湊、證明（`release-build.yml:39-75`）。
- **證據**：設計 §3.7、L10；`release-build.yml` 的 `attest` job 權限區塊；Batman repo 是 PUBLIC（`gh repo view` 輸出）。
- **修正**：照 `release-build.yml` 的結構：(1) 建置 + SBOM + 報告的 job 沒有 `id-token`／`attestations` 權限；(2) attest job 只在 `workflow_dispatch` 且 `GITHUB_REF = refs/heads/main` 時跑（照 `release-build.yml` 的 ref-check）；PR 只建置、出 SBOM 與報告、不證明；(3) L10 寫清楚燒卡的人取哪一次 run（main 的 dispatch run）與驗證指令；O2 若採用，驗證參數固定為 main + 這個 workflow。
- **負向測試**：PR 觸發的 run → 沒有任何 attestation（`gh attestation verify` 對它的 tar 失敗）；main 的 run 用 `--source-ref refs/heads/other` 驗 → 失敗。

### F5 MAJOR — design（介面讀者與擁有權）— OTS 產出的節點端讀者沒有測試，映像標籤有兩個寫入者，§6d 漏了會碰到這些 tar 的節點路徑

- **情境 1（讀者）**：`batman-ots-firstload` 用 `awk '$2==f'` 以**檔名**找 manifest 的那一列（`feed/batman-payload-host/files/etc/init.d/batman-ots-firstload:131`），找不到就 `loading UNVERIFIED`（`:141`，fail-open）。CI 若用 `sha256sum out/x.tar`（第二欄帶路徑）或 `sha256sum -b`（`*x.tar`），節點上每個 tar 都變成「未驗證就載入」，SBOM 用 tar 雜湊綁住的那句話在節點上落空，而且沒有人看到紅燈。T-OTS2「縮小版：同格式比對」不是驅動這個讀者的測試。
- **情境 2（讀者）**：節點以 `ots.manifest` 的 `IMAGE imresamu/postgis:18-3.6` 這類**標籤**找映像（`deploy/ots/ots.manifest:12,25`）。照 digest 拉下來的映像若沒先 `docker tag` 回這個標籤再存，tar 裡沒有 RepoTags，節點第一次開機載入後找不到映像，OTS 起不來。
- **情境 3（擁有權）**：`images.lock` 再寫一次「名字、標籤」，而標籤今天的唯一來源是 `deploy/ots/profile.yaml:88-89`（由 `profile-to-manifest.py` 產生 `ots.manifest`、`payload-manifest-sync.yml` 把關）。有人升 rabbitmq 標籤只改 profile → CI 照 lock 建舊的 tar → 新卡的節點找不到映像。兩個寫入者 = 規則上的 finding。
- **情境 4（節點狀態）**：§6d 說每個節點狀態「不適用」。但 D5 改變了 p6 預載 tar 的來源與內容，節點在 **T2（M1 → F1，第一次開機，firstload）** 讀它們，**T8**（恢復出廠，「保留預載容器映像」，`lifecycle-states.md` §5 T8）之後也會再用到它們。這兩條轉換沒有列。
- **修正**：(1) digest 放進 `profile.yaml` 的 `images:`（單一擁有者），`images.lock` 若保留，改成由 `profile.yaml` 產生、`payload-manifest-sync.yml` 檢查一致；(2) 契約 C8 寫明 manifest 格式（`<64 hex><兩個空白><檔名不帶路徑>`）與 tar 內必須帶 `ots.manifest` 的標籤；(3) 讀者測試：在 arm64 runner 或 bench 節點上用 CI 產出的 set 跑 firstload 的驗證與載入，斷言 log 沒有 `UNVERIFIED`、`docker image inspect <每一個 IMAGE 標籤>` 成功；並做負對照：把 manifest 改成帶路徑 → 測試必須紅；(4) §6d 加 T2、T8 兩列與 S-p6（p6 壞時不載入）一列。

### F6 MINOR — design（安全邊界）— `image-cve-report.yml` 以 `workflow_run` 吃 PR 建置的產物

- **情境**：firmware 是公開 repo（fork）。`workflow_run` 在**預設分支的環境**執行，卻下載 fork PR 建置上傳的 `sbom.cdx.json`（完全由 PR 作者控制）交給 grype，並把內容寫進 job summary。預設 token 是唯讀（已查），所以寫不到發版產物；剩下的是該環境的快取寫入權（任何 job 都有 `ACTIONS_RUNTIME_TOKEN`）——main 的非 rel 建置會還原快取（rel 不會：`CACHE_GUARD`，`release_sign.py:583`）。要利用得先打穿 grype（Go，可能性低），所以 MINOR。
- **修正**：workflow 寫明 `permissions: {contents: read, actions: read}`；只處理 `github.event.workflow_run.head_repository.full_name == github.repository` 的 run；不使用 `actions/cache`；job summary 只寫數字，不寫元件名稱。測試：fork PR 的 run → 報告 workflow 跳過。

### F7 MINOR — implementation detail — grype 會讀工作目錄的 `.grype.yaml`

Batman repo 的 `.grype.yaml` 是 `fail-on-severity: critical`（`.grype.yaml:9`）。`ots-images.yml` 在 Batman 的 checkout 裡跑 grype，就會因為 postgis／rabbitmq 的 critical CVE 變紅，和「只報告」（D3）相反；若報告與產 tar 在同一個 job，還會擋住產出。修正：grype 一律帶明確的設定檔（空的）或在 checkout 外執行；測試：一份含已知 critical 的 SBOM → workflow 綠、報告列出它。

### F8 MINOR — design（資訊揭露）— O1 的前提不成立

O1 問「SBOM 要不要公開，公開讓攻擊者知道確切版本」。實際上 firmware 是公開 repo，其 run 產物（`root.squashfs`、`boot.img`，之後加上 `sbom.cdx.json`）任何登入 GitHub 的人都下載得到（⚠️ 依 GitHub 文件：公開 repo 的產物對登入使用者可下載；本審查沒有用第二個帳號實測），產生器也在公開 repo；版本資訊已經是公開的。真正**新增**的揭露是：CVE 報告產物（保留 90 天）與公開可見的 job summary——一份現成的「目前出貨版本有哪些已知漏洞」。修正：O1 重寫成這個事實，另問「CVE 報告要不要放在公開 repo 的產物／summary」（可改成只上傳到私有紀錄）。

### F9 MINOR — design — 殘餘 S-a 可以不靠新機制關掉；殘餘的位置

`record()` 已把 `c.sha`（`FILES` 全部）寫進紀錄（`release_sign.py:729-731`）。規則「只發布雜湊出現在簽章紀錄裡的 SBOM」就讓舊版 `release-sign` 簽過、沒驗過的 SBOM 不會被發出去。另外 #405 的殘餘在威脅模型 §10-20（R-a…R-f），不是 §10-7；§12 的基準更新表要指對位置。

### F10 MINOR — design — CISA 2026 的「SBOM Author Signature」沒有交代

設計 §1 宣稱欄位照 CISA 2026 最低要素，但 prior-art A3 列的新欄位「SBOM Author Signature」沒有對應。寫明：由 GitHub 來源證明（Sigstore，CI 身分）滿足、由 O3 滿足，或「不滿足」。

### F11 MINOR — implementation detail — GPU 韌體是三份

`boot.img` 有 `start4.elf`、`start4cd.elf`、`start4x.elf`（與三個 `fixup4*.dat`），三份 `VC_BUILD_ID_VERSION` 相同。§3.2、§3.3 第 6 條改成「全部 `start4*.elf` 一致，且至少一份」。

### F12 MINOR — implementation detail — 暫存資料夾與拒簽訊息

- `release_sign.py` 沒有清理 `c.tmp`（grep 無 `rmtree`），每次簽都留 `release-sign-*`；R18 若拆在 R 的暫存資料夾（§4 那一列的寫法）會每次留下數百 MB。§9 與 §4 對「誰的暫存資料夾」說法不一致（產生器自己 `mkdtemp` vs. R 的），統一並加 `finally` 與訊號處理（§9 已寫，但 R 本身也要）。
- R18 印出的差異含映像裡的字串（套件名、授權、Maintainer），可能帶終端控制字元；擁有者接著要在同一個終端輸入 `sign <version>`。輸出一律 `repr`／過濾控制字元。

### F13 MINOR — design — 客戶重跑的輸入沒有寫全

§3.5 說客戶可「自己用 `image_sbom.py` 從映像重跑」。重跑要的是：完整 40 hex 的 feed pin（`tools` 欄位的參數；映像戳記裡只有 7 hex 的 `BATMAN_FW_FEED_PIN`）、unsquashfs ≥ 某版、mtools。寫進 R39 的說明，或把 `tools` 的 commit 也寫成 SBOM 內可以自證的值。

### F14 MINOR — design — R11 lint 的「不從網址抓」只是 `curl`/`wget` 的正規式

`FETCH`（`release_sign.py:582`）不涵蓋釘住版本、但執行時自行下載的 action。設計 §1a 用「lint 禁止」當不用 syft 的理由之一，不精確；真正理由是 Q2、Q3。改寫理由，並在 R-a 的說明裡記下 lint 的範圍。

### F15 MINOR — design — T-S1 只檢查映像 SBOM

syft 對映像的輸出可能帶映像 config（標籤、環境變數、建置歷史）。`ots.manifest` 的執行期密碼不在映像裡，但 T-S1 應同樣跑在三份容器 SBOM 上（找 `PASSWORD`、`BEGIN`、`ssh-` 等）。

---

## 2. STRIDE（每個邊界／資料流）

| 邊界 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| **B14 上游 F-108a**：CI → GitHub → 簽章電腦（`sbom.cdx.json`） | 冒充：R2–R6 擋（同一份 provenance，`release_sign.py:362-386`）✅ | 建置後改：R6 擋 ✅；只改 SBOM：R18 擋 ✅；rootfs＋SBOM 一起改：R-a（已命名）✅ | 雜湊進紀錄（`record()` 自動含）✅ | 已公開（F8）| 產生器失敗 → 不發（刻意）；**跨環境不可重現 → 永遠拒簽，出路以天計（F3）** | **被竄改的 run 經 unsquashfs 在簽章電腦取得執行權 → R-d（F1）** |
| **簽章電腦上的 R18（擁有者電腦內）** | — | 惡意 squashfs：路徑穿越、重複名稱（F1）| 拒簽訊息（F12 sanitize）| 暫存 0700 ✅ | 稀疏檔塞滿磁碟、0500 目錄清不掉（F1、F12）| C 解析器（unsquashfs、mtools）處理不可信資料（F1）|
| **F-108b** 擁有者 → 客戶／主管機關 | SBOM 本身沒有擁有者簽章；靠 provenance 或重跑（F10、F13）| 同左 | — | 映像已公開；CVE 報告是新增揭露（F8）| — | — |
| **F-108c** CVE 報告 ↔ grype DB | 假資料庫：只影響報告（L9 已命名）✅ | 同左 | workflow 紀錄 | job summary 公開（F8）| 下不到 → 紅、不影響發版 ✅ | **fork PR 產物在預設分支環境被解析（F6）**；`.grype.yaml` 讓它反過來擋（F7） |
| **新邊界（DFD 沒有）**：fork PR 的產物 → `workflow_run` 的預設分支環境 | PR 作者冒充 SBOM | 同左 | — | — | — | 快取寫入（F6）|
| **F-108d → B9**：Docker Hub／PyPI／apt → `ots-images.yml` → 擁有者 → p6 | PR run 也拿到來源證明（F4）| digest 釘住擋換內容 ✅；pip 傳遞依賴與 apt 不釘（已命名）；manifest 格式不符 → 節點 fail-open 載入（F5）| provenance | — | Docker Hub 限流 → 紅 ✅；標籤兩個寫入者 → 新卡 OTS 起不來（F5）| 解析器與 `id-token` 同一 job（F4）|
| **B8 / 節點（F14 下游）** | 不變（SBOM 不進更新包，R7 `MEMBERS` 不變）✅ | 不變 ✅ | — | — | — | — |

## 3. R-n 涵蓋

| R-n / 殘餘 | 本設計 | 說明 |
|---|---|---|
| R39（客戶怎麼驗他跑的是什麼） | **加強**，但輸入不全（F13） | |
| R79（開發信任不進量產） | 保持；T-S1 只是附帶 | SBOM 不檢查開發根，release-key gate 才是 |
| R80（沒有資料顯示為「不明」，不顯示為 OK） | **保持**：報告列出「沒有識別碼而掃不到的數」，`batman:*=unknown` | F2 的漏列會違反它的精神（少列 ≠ 不明）|
| R77、R82、R115（更新、降版、權限） | 不變 | SBOM 不進 manifest、節點不讀 |
| §10-7（發行簽章者被信任） | 不變 | |
| §10-20 R-a（被竄改的 run） | 不變（SBOM 不能證明 rootfs 忠實，已命名）| |
| §10-20 R-b（main 上沒看過的東西） | 不變 | `image_sbom.py` 取自 R8 的 pin，屬於 R-b 範圍 |
| §10-20 R-c（來源證明基礎設施） | **輕微擴大**：多一個檔依賴它 | 應在 §12 寫一句 |
| §10-20 **R-d（簽章電腦本身）** | **變差，沒有被命名**（F1） | 必須寫進 §10-20 並由擁有者決定 |
| R-e、R-f | 不變 | |
| 新殘餘 S-a（舊版 release-sign） | 設計已命名；可關掉（F9） | |
| 新殘餘（安裝後被換內容的檔） | **沒有命名**（F2-3） | |

## 4. 生命週期與節點狀態走查

| 路徑 | 設計有沒有 | 審查意見 |
|---|---|---|
| 首次 rel 建置、每次 PR 建置 | 有 | OK |
| 停止、斷電、runner 中斷 | 有 | §4「既有的清理」不存在（F12）|
| 依賴：unsquashfs／mtools 版本不同 | 有（T-G6 在 CI）| 簽章電腦沒驗（F3）；版本下限沒有（F1）|
| 依賴：**簽章電腦磁碟滿** | **沒有** | F1 |
| 平台：擁有者電腦 | 有，但測試不在那個平台（F3）| |
| 降版（舊 release-sign／舊 run） | 有 | S-a 可關（F9）|
| 升級產生器本身（Batman PR 改 `image_sbom.py`） | 隱含 | R18 取 pin 的那一份，一致 ✅；合併順序期間新版 release-sign 對舊 firmware commit 一律 rc 2——寫明這段期間無法發緊急版，或給明確的過渡規則 |
| 節點 F1／F3／F4／F5／F6、S-slot、S-ota、S-bench | 有（不適用）| 對映像 SBOM 正確：R7 `MEMBERS` 不變 ✅ |
| 節點 **T2 第一次開機（firstload）**、**T8 保留預載映像**、S-p6 | **沒有** | D5 改變 p6 的 tar（F5）|

## 5. 各 actor

- **遠端攻擊者**：開 fork PR 餵 SBOM 給 `workflow_run`（F6）；不影響發版。
- **本機非特權程序（簽章電腦）**：`mkdtemp` 0700，讀不到；設計 §11 說「可以讀暫存資料夾」其實讀不到——寫對比較好。
- **被入侵的 CI build／action**：R-a 已命名；**新增經 unsquashfs 進入簽章電腦的路（F1）**；在 OTS workflow，解析器與鑄證明的權限同處（F4）。
- **惡意的上游容器映像／PyPI 套件**：digest 擋換內容；我們升級時釘進壞版本 → 已命名殘餘；docker build 內的 `pip install` 拿不到 runner 的 OIDC 環境變數（BuildKit 隔離），但主機上的 syft／grype 會解析它（F4）。
- **惡意的漏洞資料庫**：只影響報告，L9 已命名；擁有者「以為乾淨」的誤讀已寫在 L9 結尾 ✅。
- **我們自己的錯**：漏列（F2）、不可重現擋住發版（F3）、發布資訊（F8）、標籤兩處寫（F5）、grype 設定讓報告變閘門（F7）。
- **實體取得、移除的成員、provd、openmanetd、tenant**：本單不在節點上執行，對映像 SBOM 不適用 ✅；tenant 的映像來源由 D5 改變，影響在 F5。

## 6. Prior art 與現成平台

- §1、§1a 有對照與需求 Q1–Q5；自建的理由（讀 manifest 不是出貨的 rootfs、`next if !$pkg`、序號隨機、簽章端跑不了）都有原始碼證據 ✅。沒有遇到專利，已寫明「沒做專利檢索、由擁有者判斷」✅。
- 一點：「簽章端以同一產生器重跑、逐位元組比對」就是 reproducible-builds 的 rebuilder／in-toto 驗證做法，可以在 §1 點名它沿用的模式。
- Batman 既有的 `.grype.yaml`（含 VEX 忽略清單的機制，`docs/fts-cve-triage.md`）是 D3「下一步 VEX」可以直接沿用的現成做法；§15 可以指過去（也和 F7 有關）。

## 7. 負對照總表（本審查要求新增的）

| 測試 | 負對照（今天的設計應該失敗或沒偵測到） |
|---|---|
| T-SEC3 穿越／重複名稱 squashfs | 整棵拆時寫出資料夾外（舊版 unsquashfs）|
| T-SEC4 稀疏檔 10 GB | 磁碟用量暴增 |
| T-SEC5 unsquashfs 版本下限 | 今天不檢查 |
| T-G8 不屬於套件的 ELF | 今天 rc 0 |
| T-CI2 集合比對 | 產生器漏掉一個 Go 程式時今天不紅 |
| RS-R18e 簽章電腦預檢 | 今天沒有 |
| T-OTS2' firstload 真讀者 | manifest 帶路徑時今天 log 只有 `UNVERIFIED`、沒有紅燈 |
| T-OTS4 PR run 沒有證明 | 今天的設計會證明 |
| T-CVE3 fork run 跳過 | 今天的設計會處理 |
| T-CVE4 含 critical 的 SBOM → 綠 | `.grype.yaml` 會讓它紅 |
