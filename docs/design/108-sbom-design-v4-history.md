# #108 映像與容器的 SBOM：設計 v4（停止規則之後，照擁有者選的結構）

2026-12-14。需求：#108 的「簽章與 SBOM」、#73 的第 4 關。本單只動建置、發版工具、燒卡工具與 CI，**節點上的程式一行都不改**。

相關文件：
- 既有做法調查：[`108-prior-art.md`](108-prior-art.md)
- 停止規則的整理與結構選項：[`108-stop-round3.md`](108-stop-round3.md)
- 狀態圖：[`108-sbom-states.svg`](108-sbom-states.svg)
- 階梯圖：[`108-ladders.mmd`](108-ladders.mmd)
- 三輪審查：[`108-reviews/`](108-reviews/)
- 舊版：v1、v2、v3（`*-history.md`、`108-sbom-design-v3.md`）

**擁有者的決定（2026-12-14，都記在 #108）**

最初的範圍：
- D1：範圍是套件層，加上 Go 模組、Go 標準函式庫、GPU 韌體；
- D2：SBOM 是第六個由來源證明涵蓋的檔，節點端不改；
- D3：CVE 只出報告；
- D4：產生器自己寫；
- D5：OTS 容器也納入；
- O1：SBOM 不公開，放在 Batman-P；
- O2：燒卡前由機器驗容器的出處；
- O3：不做 SBOM 證明；
- O4：報告在 Batman-P 跑；
- O6：報告也涵蓋現場的映像；
- O7：自建的 OTS 映像要釘死 PyPI 與 apt。

停止規則之後重新選的結構：
- **S1**：R18 只讀 JSON。比對 SBOM 記下的雜湊，等於被簽的 rootfs 與 boot.img 的雜湊；簽章電腦不重跑產生器，所以不需要容器。
- **S2**：O5（簽章電腦上的解析要隔離）移到 #405 的實作清單。那裡處理的是既有的 R9、R11、R16、R17，不屬於本單。
- **S3**：OTS 範圍縮小。
  - 做：CI 建映像，用 digest 與雜湊釘住；用 syft 產 SBOM；對 tar 與 manifest 做來源證明；版面照既有的 `apps/opentakserver/`；燒卡時先複製，再驗證。
  - 拿掉：`p6-ots.tar`、`ots-record`、`ots/current`；退回舊組合的風險列為殘餘。
- **S4**：現場映像的報告。每次 CI 建置（以及本機建置）都產生 SBOM；部署時用一個只讀 JSON 的工具，把它存進 Batman-P 的 `field/`。

**這一版的寫法**（三輪的教訓）：每一個介面，先從程式碼列出**所有既有的呼叫點與讀者**（§2a），再設計。這一版**不新增常駐的機制**。

---

## 1. Prior art 與採用的結構

見 [`108-prior-art.md`](108-prior-art.md)，以及 [`108-stop-round3.md`](108-stop-round3.md) 裡重做的那一段。**調查中沒有遇到專利文件。**

採用的結構：
- **SBOM 與產物的綁定**：照 in-toto 的 CycloneDX predicate。SBOM 的 `metadata.component.hashes` 要等於被證明的產物的 digest；驗證的一方只讀 JSON、比對雜湊，不重新產生 SBOM。
  - https://github.com/in-toto/attestation/blob/main/spec/predicates/cyclonedx.md
- **出處**：照 SLSA 與 GitHub artifact attestations，消費端驗證來源證明。
  - https://slsa.dev/spec/v1.0/verifying-artifacts
- **可重現性的驗證**：由獨立的重建者負責（#73 之後），不放在簽章電腦上。
  - https://reproducible-builds.org/
- **格式與欄位**：CycloneDX 1.6，欄位照 CISA 2026 的最低要素。可重現的做法照 Yocto 與 OpenWrt main（prior-art A、B）。
- **識別碼**：Go 照 syft；OpenWrt 用 CPE 加上 `pkg:generic`（prior-art C、F）。
- **工具**：掃描用 grype；容器的 SBOM 用 syft。
- **相依套件的雜湊釘選**：pip 的 hash-checking mode、Debian snapshot。

## 1a. 現成平台對照

**產生 SBOM（映像）**

| 平台 | 我們需要而它沒有的 | 來源 |
|---|---|---|
| OpenWrt 24.10 內建 | 讀的是建置清單，不是發出去的 rootfs（Q1）；找不到的套件默默跳過（`package-metadata.pl:693-695`，Q4）；沒有 Go 與依賴關係（Q5） | https://github.com/openwrt/openwrt/blob/openwrt-24.10/scripts/package-metadata.pl |
| OpenWrt main | 除了「可重現」之外，上面的問題都還在 | https://github.com/openwrt/openwrt/commits/main/scripts/package-metadata.pl |
| syft | 沒有 opkg 的 cataloger（審查 A 查證），581 個套件都看不到（Q5） | https://github.com/anchore/syft |
| cyclonedx-gomod | 只看 Go | https://github.com/CycloneDX/cyclonedx-gomod |

**持續監看 CVE**

| 平台 | 我們需要而它沒有的 | 來源 |
|---|---|---|
| Dependency-Track | 要自架伺服器；擁有者把自架的基礎設施延到新硬體之後 | https://docs.dependencytrack.org/ |
| Dependabot（dependency submission） | 不收 CycloneDX；沒有 CPE；公開 repo 的依賴圖是否公開 ⚠️ | https://docs.github.com/en/code-security/supply-chain-security/understanding-your-software-supply-chain/using-the-dependency-submission-api |
| OSV-Scanner | 讀不讀 SBOM、能不能用 CPE，文件都沒寫清楚 ⚠️ | https://google.github.io/osv-scanner/ |
| **grype（採用）** | 收 CycloneDX；只有 CPE 的元件會不會被比對到 ⚠️，由 T-CVE1 與 canary 驗 | https://github.com/anchore/grype |

**擁有者決定 2026-12-14：映像的產生器自己寫**（Q1、Q4、Q5 沒有現成工具全部滿足；不再需要 Q2，因為簽章端不重跑）。容器的 SBOM 採用 syft，CVE 監看採用 grype。

## 2. 今天是怎樣

- **韌體映像沒有 SBOM**（`batman-config.lock:821`）。
- **發版（#405，還沒合併，分支 test/405-release-sign）**：
  - 來源證明涵蓋五個檔；`release_sign.py:60` 的 `FILES` 也是這五個；
  - `record()` 寫私有紀錄（`:725` 起）；
  - 簽章電腦今天在主機上解析映像的地方：R9、R16、R17 用 `rootfs_cat`（`:259`），R11 key gate 用 `:543`，R11 boot gate 用 `:526` 呼叫 `check-boot-img-405.sh:60,80`。依 S2，這些移到 #405 的清單處理，本單不碰。
- **firmware main 的更新包還是舊格式**（`boot/` 資料夾）；`boot.img` 要等 #405 合併後才有（firmware#49、#50）。
- **firmware 的 `build-firmware.yml` 是共用 workflow**，呼叫它的有 `release-build.yml`、`build-pr-bcm2711.yml`、`repro-108.yml` 等。建置 job 握有 `key-build`（`:178-199`）。
- **本機建置**：`build-board.sh` 第 8 步打包更新包（`local-ab-tar.sh`），第 10 步輸出到 `$OUT_ROOT/<version>/<board>/`（`:2-39`、`:229-234`）。現場的節點常裝本機建置的版本。
- **OTS**：
  - tenant 的名字是 **`opentakserver`**，p6 上的位置是 `apps/opentakserver/`（`payload-run:73`、`feed/batman-payload-host/Makefile:161`）；
  - 映像放在 `apps/opentakserver/images/*.tar`，旁邊是 `manifest.sha256`；
  - 設定檔在開機時由 `refresh_payload_config` 從 **rootfs 裡的 golden** 刷新，前提是 p6 上那個 tenant 已經有 `*.manifest`（`95-batman-storage:504-510`）；
  - guardian 會用萬用字元執行 tenant 資料夾裡的 `*.fw4.uci` 與 `verify-profile-*.sh`（同一個檔，#274 D6 的註解）。
- **燒卡**：
  - #405 之後，Pi 4 的卡由 `scripts/lib/card405.sh` 建（`build-ab-image.sh:29` 在有 `PAYLOAD` 時 exec 它）。**它只建一個空的 p6，不支援 `P6_PAYLOAD`**（`card405.sh:170`），所以 #405 之後 Pi 4 的卡不再預載 OTS（這是回歸，已經記進 #405 的清單）。
  - 舊的燒卡路徑（`build-ab-image.sh:210-225`）只剩 Pi 3 會用，而 Pi 3 已不再量產支援。
- **實測**（firmware#50 的產物）：
  - 581 / 581 個套件；
  - 4554 個一般檔，不屬於任何套件的只有兩個戳記檔，`info/` 底下另有 `dockerd.prerm-pkg`（審查 E 查到）；
  - 有含空白的檔名；有 `usr/bin/[`、`[[` 這種含萬用字元的連結；
  - 16 個 Go 程式；壓縮方式是 xz；
  - 非 root 的使用者整棵拆，會因為 `dev/console` 而得到 rc 2；
  - 審查 D 實測：`-ef` 會照萬用字元比對，加上 `-no-wildcards` 才不會。
- **擁有者的 WSL**：有 Docker 29.8.1（本單不用了），有 unsquashfs 4.6.1、mtools，**沒有 `gh`**（審查 F 實測）。

## 2a. 既有的呼叫點與讀者（每個介面，從程式碼列出）

| 介面 | 本單改什麼 | 既有的寫入者 | 既有的讀者（全部） | 每個讀者怎麼處理新的形式 |
|---|---|---|---|---|
| `release_sign.py` 的 `FILES` | 加上 `sbom.cdx.json` | — | `Ctx.__init__`（`:230` 缺一個就 rc 2）、`r2_r6_attestations`、`record()`（寫 `c.sha`）、`tests/405/rs_fixture.py`（產生五個檔） | Ctx 與 R2–R6 自動涵蓋；`record()` 自動記雜湊；**rs_fixture 要產生第六個檔**（RS-R18*） |
| `release-build.yml` 的 subject 與上傳 | 五個 → 六個 | 本 workflow | 擁有者的 `release-sign`；`lint_workflows`（R11、firmware CI 的 `release-lint`） | lint 加一條：要有 `sbom.cdx.json` |
| `build-firmware.yml` | 新增一個 `sbom` job | — | 呼叫它的 workflow（`release-build`、`build-pr-bcm2711`、`repro-108` 等）；`release-build` 的 attest 是 `needs: build`，也就是等整個被呼叫的 workflow 跑完 | `sbom` job 在同一個 workflow 裡，條件是 `ekh-bcm2711` 而且不是 `checks_only`；attest 用 `download-artifact` 取它的產物（不寫跨 workflow 的 `needs`，審查 E-12、F-14） |
| 產物 `sbom.cdx.json` | 新增 | `sbom` job、`build-board.sh` | R18、`sbom-record.py`、Batman-P 的報告、客戶 | §3 |
| 更新包的 `SHA256SUMS` | 不改，只是多一個讀者 | `build-ab-payload.sh:104` | 既有：`batman-slot apply`、`card405.sh`；新增：`sbom-record.py`（只讀這一個 member，不解開其他檔） | — |
| p6 的 `apps/opentakserver/` | 燒卡時寫入的內容改了 | `card405.sh`（本單補上）；舊路是 `build-ab-image.sh` 的 `P6_PAYLOAD` | `batman-ots-firstload`（`:115-142`：guardian 名、latch、`images/manifest.sha256`）、`refresh_payload_config`（要有 `*.manifest`）、`payload-run`、guardian（用萬用字元執行檔案）、autocommit 的 `health_ok`、provd `guardians.go:35` | 燒卡時寫入：`images/` 只放驗過的三個 tar 與 manifest；其他檔**一律從這張卡的 rootfs golden 複製**，所以 p6 上不會有 golden 以外的檔。對每個讀者來說，形式和今天手動準備的 `P6_PAYLOAD` 一樣 |
| `profile.yaml` 的 `images:` | 加上 `digest:` | PR | `profile-to-manifest.py:44`（`img.get("ref")`）、`profile-to-flags.py`、`profile-to-fw4.py`、`check-payload-manifest.sh`、`payload-stop.sh` | T-OTS4：加了 `digest` 之後，每個讀者的輸出都要逐位元組不變 |
| 戳記的 `BATMAN_BENCH_TRUST` | 燒卡旁路時讀它 | `stamp-batman-build.sh` | `check-release-key-gate.sh:31,44`；`wbox-stamp.sh` 的 `card_wbox_check`（`:5-6`，「要拆出來讀，不用 `-cat`」） | 旁路**沿用 `card_wbox_check` 的讀法**（在 `wbox-stamp.sh` 加一個 `card_bench_trust` 函式，用同一套拆法），不另外寫一個讀者 |

## 3. 設計

### 3.1 產生器 `scripts/lib/image_sbom.py`（Batman）

- **在哪裡跑**：firmware CI 的 `sbom` job、本機的 `build-board.sh`。**不在簽章電腦上跑。**
- **環境**：只用 Python 3 標準庫。工具用系統的 `unsquashfs`（版本 ≥ 4.6，因為要 `-no-wildcards`）、`mdir`、`mcopy`；子程序的環境固定為 `LC_ALL=C`、`MTOOLS_SKIP_CHECK=1`。
- **命令列**：`--rootfs R --bootimg B --batman-commit <40 hex> [--go-list] [--unsquashfs PATH]`。
- **回傳碼**：
  - 0：成功，SBOM 寫到 stdout；
  - 1：內容不完整或可疑（§3.3）；
  - 2：環境的錯誤（讀不到、工具版本不合、空間不夠）。
- **拆檔**：
  1. `-lln` 列表，檢查以下各項（不合 → rc 1）：
     - 不得有 `..`、絕對路徑、重複的路徑；
     - 名字不得有控制字元或 ` -> `；
     - 一般檔的名字不得有萬用字元；
     - 項目數 ≤ 20000；
     - 一般檔總大小 ≤ 900 MB。

     名字有萬用字元的**連結**（今天的 `usr/bin/[`、`[[`）只記錄、不抽出。
  2. `-no-wildcards -no-xattrs -ef <清單>`，只抽一般檔。
  3. 用 `lstat` 走一遍拆出來的目錄，抽出的檔要**剛好等於**清單、大小一致。
  4. 讀檔用 `O_NOFOLLOW`。
  5. 暫存資料夾用 `mkdtemp`；清理時不跟著連結走（只用 `lstat` 加 `unlink`／`rmdir`）。
- **boot.img**：
  - 用 `mdir -b` 列出完整路徑，名字必須符合 `^[A-Za-z0-9._/-]+$`；
  - 用 `mcopy -n -i B ::<名字> -` 輸出到 stdout。
- **輸出**照 v2 §3.2：
  - 套件、`kernel`、GPU 韌體（三份）、boot 各類、Go 程式、Go 模組、Go 標準函式庫；
  - `docker` 標成 unknown；
  - `dependencies`、`compositions`（標 incomplete）；
  - ASCII、排序、由內容推導的序號；
  - `metadata.component.hashes` 是 `root.squashfs` 的 SHA-256；子元件 `boot.img` 帶它自己的 SHA-256；
  - `metadata.tools` 寫 40 hex 的 Batman commit。

### 3.2 只會在本機建置發生的事

`build-board.sh` 在第 8 步（打包更新包）之後，對 `pick-rootfs.sh` 選出的 rootfs，加上這次建置的 `boot.img`，執行產生器，輸出到 `$OUT_ROOT/<version>/<board>/sbom.cdx.json`。產生器 rc ≠ 0，建置就失敗（和其他步驟一樣）。

### 3.3 完整性（rc 1）

1. 有已安裝的套件沒有 control 檔，或版本不同。
2. 元件裡的套件數 ≠ `status` 的已安裝數，或已安裝數為 0。
3. `Depends` 解不開。
4. 有一般檔不屬於任何套件的 `.list`，也不在允許清單上。允許清單：
   - `etc/batman-build`、`etc/batman-patch-witness`；
   - `usr/lib/opkg/status`；
   - `usr/lib/opkg/info/<已安裝套件>.*`（套件名必須是已安裝的；副檔名不限，因為有 `dockerd.prerm-pkg` 這種）；
   - `usr/lib/opkg/lists/*`。
5. 沒有任何 Go 程式；或有 Go 程式解析失敗；或有 Go 程式不屬於任何套件。
6. kernel 的版本不一致；GPU 韌體三份不一致；boot.img 裡有檔分不了類。
7. 戳記缺鍵。
8. 拆檔的檢查不過。

### 3.4 firmware CI

- **build job（既有）多做兩件事**，都放在 `rm -rf witness-root` 之前：
  1. 用建置樹裡的 Go，對 `witness-root` 執行 `go version -m`，輸出 `go-version-m.txt`；
  2. 把 `go-version-m.txt` 放進產物。

  build job 不執行產生器。
- **新增 `sbom` job**（在 `build-firmware.yml` 裡）：
  - **條件**：`needs: build`，只在 `board == 'ekh-bcm2711' && !checks_only` 時跑；權限 `permissions: {}`；不用 secret。
  - **取得產生器**：讀 checkout 出來的 `feeds.conf.default` 裡的 Batman pin（40 hex），用 `git fetch <url> <sha>` 取得那個 commit 的 `image_sbom.py`。是用 git 照 commit 取，不是用 curl 從網址抓，所以 R11 lint 的規則不受影響。
  - **工具**：`apt-get install squashfs-tools mtools`。
  - **步驟**：
    1. 跑兩次產生器（第二次換一個暫存資料夾），兩次的輸出逐位元組比對；
    2. 用 `--go-list` 列出的集合，必須等於 `go-version-m.txt` 的集合，每個程式的 `-m` 也要逐行相同；
    3. 用 commit 進 repo 的 xz fixture，跑出來要等於期望檔；
    4. 上傳 `sbom.cdx.json`。
- **`release-build.yml` 的 attest job**：下載 `sbom` job 的產物，清單變成六個檔。

**這個 job 解析的是我們自己的建置產物**。它沒有任何權限，也沒有 secret，所以解析器就算被利用，最多只能交出一份 SBOM，而那份 SBOM 會在 R18 被比對雜湊（綁定），並受 R-a 約束。

### 3.5 發版：第六個檔與 R18（只讀 JSON）

**`release_sign.py`**

- `FILES` 加上 `sbom.cdx.json`。
- **R18** 放在 R9 之後（要用 R9 讀到的戳記版本）、`r1_confirm` 之前。它**只用 Python 讀 JSON**：
  1. 大小 ≤ 16 MB，能解析成 JSON，`bomFormat == "CycloneDX"`，`specVersion == "1.6"`；
  2. `metadata.component.hashes` 裡的 SHA-256 等於 `c.sha["root.squashfs"]`（R6 驗過的值）；
  3. 名為 `boot.img` 的子元件，SHA-256 等於 `c.sha["boot.img"]`；
  4. `metadata.component.version` 等於 R9 讀到的 `BATMAN_VERSION`；
  5. `metadata.tools` 裡的 Batman commit 等於 R8 的 pin。

  任何一項不合 → `Refuse("R18", …)`，訊息用 `repr`。
- **`record()`** 先把 SBOM 寫進 Batman-P 的 `releases/<version>/sbom.cdx.json`，**再**寫 `sign-records.jsonl`，兩者在同一個 commit（審查 E-14）。
- **R11 的 lint**：`release-build.yml` 要有六個 subject，而且要下載 `sbom` job 的產物。

**擋得住什麼、擋不住什麼**
- 擋得住：SBOM 描述的是另一份 rootfs 或另一個版本；用了另一個產生器的版本；在下載之後被換掉（R6）。
- 擋不住：CI 本身說謊，也就是 rootfs 與 SBOM 一起被換掉。這是 R-a，到 #73（可重現建置）之後，由獨立的重建者驗證。

### 3.6 存進 Batman-P、CVE 報告（O4、O6）

**`scripts/sbom-record.py`**（Batman）：只讀 JSON 和 tar 裡一個 member，不解析任何映像。

- **`--kind field --payload P --sbom S --records <Batman-P clone>`**
  - 從更新包 `P` 裡只讀 `SHA256SUMS` 這一個 member（Python 的 `tarfile`；成員大小有上限；不解開其他檔）；
  - 檢查兩件事：`root.squashfs` 的雜湊等於 SBOM `metadata.component` 的雜湊；`boot.img` 的雜湊等於 SBOM 子元件的雜湊；
  - 寫入 `field/<version>-<rootfs sha256 前 12 碼>/`，內容是 `sbom.cdx.json`，加上 `record.json`（記錄更新包的 SHA-256、產生器的 commit、`provenance: none`；如果給了 `--ci-run`，也記下 run id）；
  - 用雜湊當 key，不會覆蓋別的版本（審查 F-11）。
  - **舊格式的更新包**（有 `boot/` 資料夾、沒有 `boot.img`）→ rc 2：「這個建置沒有 SBOM」。今天現場的版本都是 #108 之前建的，**要等下一次部署新版本才有 SBOM**（擁有者選的是「重建或等下一版」；舊的 commit 裡沒有產生器，重建也做不出來，所以實際上就是等下一版）。
- **`--kind ots --set <dir> --records …`**
  - 對三個 tar，檢查每份容器 SBOM 記下的 tar 雜湊等於 tar 的 SHA-256，而且 `manifest.sha256` 的每一行都對得上；
  - 寫入 `ots/<image>@<tar sha256 前 12 碼>/`。

**Batman-P 的 `cve-report.yml`**
- 觸發：每天排程，加上手動；權限 `contents: read`、`persist-credentials: false`；只讀自己這個 repo。
- grype 釘版本、驗 SHA-256，用 `-c` 指定自己的設定檔。
- **每次都掃一份 canary SBOM**：一個已知有 CVE 的元件（一個 CPE，加一個 `pkg:golang`）。canary 沒有掃出 CVE → 紅，代表比對機制壞了（審查 F-16，R80）。
- **何時算紅**：
  - grype 失敗，或資料庫下載不到；
  - canary 沒有掃出 CVE；
  - 某份 SBOM 讀到 0 個元件；
  - 某份 SBOM 裡，有識別碼的元件**一個都沒有被 grype 列成「已比對」**（以 grype JSON 輸出的 `matches` 與 `ignoredMatches` 加上 `--show-suppressed` 統計；定義在實作時，以 canary 驗證）；
  - **repo 裡沒有任何 SBOM**（沒東西可掃就算失敗）。

  漏洞有多少都**不會**讓它變紅（D3）。
- **輸出**：job summary 只寫數字；`field/` 的結果標「未證明」。
- **照實說明**：今天現場的版本沒有 SBOM，所以在第一次部署新版本之前，報告會因為「沒有任何 SBOM」而是紅的。這是故意的，提醒擁有者它還沒有在看任何東西。

### 3.7 OTS（`ots-images.yml`，Batman）

**釘選**（每個值只有一個寫入者）
- `profile.yaml` 的 `digest:`，給 postgis、rabbitmq 用。CI 會檢查該映像 config 裡的版本，和 `ref` 的標籤一致。
- `Dockerfile`：
  - `FROM python:3.13@sha256:…`；
  - apt 用 `snapshot.debian.org` 的固定時間點；
  - `pip install --require-hashes -r deploy/ots/requirements.lock`；
  - OTS 本身用 `pip install --no-deps git+…@<SHA>` 安裝。

**build job**（不給 `id-token`）
1. 依 digest 拉映像，`docker tag` 回 `ref` 的名字，再 `docker save --platform linux/arm64`。
2. 輸出 `images/` 資料夾：三個 tar，加上 `manifest.sha256`（`sha256sum *.tar`，只有檔名、不帶路徑）。
3. 用 syft 為每個 tar 產生 SBOM，序號照 §3.1 改寫，元件的雜湊就是那個 tar 的 SHA-256。
4. 讀者測試：
   - `docker load` 每個 tar，對 `ots.manifest` 裡的每個 IMAGE 跑 `inspect`；
   - 拿 firstload 那一行 `awk` 對 manifest 跑一次；
   - T-S1：SBOM 裡沒有秘密。

**attest job**：只在 main 上的 `workflow_dispatch` 執行。證明的對象是三個 tar、`manifest.sha256`、三份 SBOM。

### 3.8 燒卡（O2，`card405.sh`，Pi 4）

這也同時修掉 #405 的回歸：p6 不預載 OTS。

新的參數：`P6_IMAGES=<一組 images/ 資料夾>`（選填）。

1. `SUDO_USER` 是空的 → 拒絕。
2. root 用 `mkdtemp` 建一個 0755 的資料夾，把這一組複製進去：只收一般檔（用 `lstat` 檢查來源；`cp --no-dereference`；遇到連結或特殊檔就拒絕）。複製完再對副本跑一次 `lstat`，確認仍然都是一般檔，然後把權限改成 0444。這個資料夾只有 root 建立、只有 root 能寫，所以 chmod 不會跟著連結改到別的地方。
3. 以 `sudo -u "$SUDO_USER"` 對**副本**執行：
   ```
   gh attestation verify <檔> --repo winson3QQ/Batman \
     --signer-workflow winson3QQ/Batman/.github/workflows/ots-images.yml \
     --source-ref refs/heads/main --deny-self-hosted-runners --format json
   ```
   每個 tar 與 `manifest.sha256` 都要過，而且觸發事件要是 `workflow_dispatch`。另外，tar 的集合必須剛好等於 manifest 列出的行，每個雜湊都對得上。
4. 寫入 p6：
   - `apps/opentakserver/images/` 只放副本裡的檔；
   - `apps/opentakserver/` 的其他檔，**全部從這張卡的 `root.squashfs` 裡的 `usr/share/batman/payload-golden/opentakserver/` 複製**（`card405.sh` 已經把更新包解開在 `$TMP/p`；讀 golden 時沿用 `card_wbox_check` 那種拆法，不用 `-cat`）。這樣 p6 上的設定與 golden 完全一致，guardian 用萬用字元執行的檔，也只會是 golden 裡的。
5. 驗證時連不上 GitHub 或 Sigstore → 拒絕；**不會自動改走旁路**。
6. 擁有者的 WSL 裡沒有 `gh` → 拒絕，並提示「要先裝 gh 並登入」（屆時下載要擁有者同意）。

**旁路**：`P6_IMAGES_UNVERIFIED=1`，只有在戳記有 `BATMAN_BENCH_TRUST=T` 時才允許。戳記用 `wbox-stamp.sh` 新增的 `card_bench_trust` 讀，和 `card_wbox_check` 用同一套拆法；讀不到就拒絕。旁路會在 `images/UNVERIFIED` 寫一個標記，並印出警告。現場的卡都沒有 `BENCH_TRUST`，所以都走不了這條旁路。

**拿掉的部分（S3）**：沒有 `current`，所以可以選一組較舊、但已經證明過的映像來燒卡。這是殘餘 **S-f**：燒卡時會印出那一組的 run 日期，提醒擁有者。

### 3.9 不做的

- 節點端的任何改動。
- 在簽章電腦上重跑產生器；簽章端的容器。
- `p6-ots.tar`、`ots-record`、`ots/current`。
- CVE 擋關、VEX。
- App 的 SBOM。
- BSI TR-03183-2。
- Dependency-Track。
- 簽章端既有解析的隔離（S2，在 #405 處理）。

## 4. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 首次（install / first run）：第一次 `rel` | 五個檔 | 六個檔；R18 比對雜湊；`record()` 寫入 `releases/` | RS-R18a、RS-REC1 |
| 首次：本機建置 | 沒有 SBOM | `$OUT` 多一份 SBOM | T-BB1 |
| 首次：報告第一次執行 | 沒有報告 | 還沒有任何 SBOM → 紅（故意的） | T-CVE4 |
| 首次：燒卡電腦第一次用 O2 | 手動準備 `P6_PAYLOAD` | 沒有 `gh` → 拒絕並提示 | T-O2c |
| 啟動（start）：每次 PR 建置 | 沒有 SBOM | `sbom` job 執行 | T-CI1–3 |
| 停止 / clean stop | — | 不適用：都是一次性的步驟 | — |
| 重跑（restart）：同一個 commit 再建一次 | — | rootfs 不可重現，兩次 run 各自成立 | RS-R18c |
| 升級（upgrade）、OTA | — | 不適用：SBOM 不進更新包 | RS 既有 |
| 降版（downgrade）：舊版 `release-sign` 收到六個檔 | — | 不會把 SBOM 寫進 `releases/`（舊版沒有這一步） | RS-R18e |
| 降版：新版 `release-sign` 收到五個檔 | — | rc 2 | RS-R18b |
| 降版：燒卡選了較舊的一組 | 可以 | 可以，印出日期（S-f） | T-O2d |
| 合併順序 | — | 見下方 | 文件 |
| 當機（crash） | — | 產生器 rc 1 或 2，stdout 是空的 | T-G7 |
| 斷電（power）：CI、本機建置 | — | 該步驟失敗 | — |
| 斷電：`record()` | 既有 | 先寫 SBOM、再寫 jsonl；斷電時最多多出一個 SBOM 檔、沒有對應的紀錄，下次不會被當成已簽 | RS-REC2 |
| 依賴（dependency）：apt、snapshot、PyPI、Docker Hub、ghcr、Sigstore、grype 的資料庫不回應 | — | 哪一個步驟用到它，哪一個就紅；燒卡拒絕；發版只有 `sbom` job 紅 | T-OTS3、T-O2e、T-CVE2 |
| 依賴：產物過期 | 既有 | 報告不依賴產物 | — |
| 平台（platform）：GitHub runner、擁有者的 WSL（本機建置與燒卡） | — | 產生器只在這兩處跑；簽章電腦只讀 JSON | T-BB1、T-CI1 |

**合併順序**

1. #405 合併（在 #255 ⑧ 與 tag 之後）。
2. Batman 的 PR：產生器、`sbom-record.py`、R18、lint、fixture、`ots-images.yml`、`card405.sh` 的 p6 與 O2、`wbox-stamp.sh`、文件。
3. Batman-P 加上 `cve-report.yml`。
4. firmware 的 PR：`sbom` job、go 的產物、六個檔、`build-board.sh`、pin。

2 到 4 之間不能發 `rel`（`release-sign` 要六個檔）。目前也沒有排定的發版。

## 5. 假設與證據

| # | 依賴的行為 | 證據 |
|---|---|---|
| A1 | opkg 的資料完整 | 實測 581 / 581 |
| A2 | Go 的 buildinfo 在 strip 之後還在 | 實測 16 個程式；`check-go-toolchain.sh:7-8` |
| A3 | buildinfo 的格式 | Go 原始碼；⚠️ T-CI2 |
| A4 | `-no-wildcards`、`-lln`、`-ef` 的行為 | 審查 D 的實測（4.6.1） |
| A5 | 一般使用者整棵拆會得到 rc 2 | 實測 |
| A6 | `refresh_payload_config` 需要 `*.manifest` 才會刷新 | `95-batman-storage:504-510` |
| A7 | firstload 的 manifest 格式 | `batman-ots-firstload:131-142` |
| A8 | 節點的 dockerd 27.3.1 載得了 CI 存出來的 tar | ⚠️ T-OTS6（bench 實機） |
| A9 | 其他讀者接受 `profile.yaml` 新增的 `digest` | ⚠️ T-OTS4 |
| A10 | `gh attestation verify --format json` 有 `buildTrigger` | #405 §2.7 的實測 |
| A11 | 共用 workflow 裡的第二個 job，可以讓呼叫端的 `needs` 等到它跑完 | GitHub 的行為：呼叫端的 `needs` 等整個被呼叫的 workflow；⚠️ 第一次 PR 確認 |
| A12 | grype 對只有 CPE 的元件會比對 | ⚠️ T-CVE1 加上 canary |

## 6. 擁有權

| 資源 | 唯一的寫入者 | 唯讀 |
|---|---|---|
| `image_sbom.py`、`sbom-record.py`、fixture | Batman PR | CI、`build-board.sh`、擁有者 |
| `sbom.cdx.json`（CI） | `sbom` job | attest、`release-sign` |
| `sbom.cdx.json`（本機） | `build-board.sh` | `sbom-record.py` |
| Batman-P 的 `releases/` | `record()` | 報告 |
| Batman-P 的 `field/`、`ots/` | `sbom-record.py` | 報告 |
| `profile.yaml` 的 `digest`、`Dockerfile`、`requirements.lock` | Batman PR | `ots-images` |
| OTS 的那一組映像 | `ots-images` 的 build job | attest、燒卡、`sbom-record` |
| p6 的 `apps/opentakserver/` | `card405.sh`（燒卡時）；之後由節點自己的元件寫入（不改） | firstload 等節點元件 |
| p6 的 `UNVERIFIED` 標記 | `card405.sh` 的旁路 | 人 |

本單不碰 #255 session 的檔案。`card405.sh` 與 `release_sign.py` 是 #405 的檔案，屬於本 session。

## 6a. 契約

| 介面 | 寫入 / 讀取 | 格式 | 缺、舊、壞的時候 | 誰寫得到 | 讀者的測試 |
|---|---|---|---|---|---|
| C1 SBOM | 產生器 / R18、`sbom-record`、grype、客戶 | CycloneDX 1.6，§3.1 | R18 拒簽；`sbom-record` 拒絕；報告變紅 | CI（R-a）、擁有者本機 | RS-R18、T-REC、T-CVE1 |
| C2 產生器的命令列 | Batman / CI、`build-board` | §3.1 | rc 1 / 2 | Batman PR | T-G3、T-G4 |
| C3 opkg、buildinfo、boot.img、戳記 | 建置 / 產生器 | 同 v2 | rc 1 | 建置 | T-G1、T-G3、T-CI2 |
| C4 R18 的檢查 | `release_sign` | §3.5 | 拒簽 | — | RS-R18a–f |
| C5 `field/`、`ots/`、`record.json` | `sbom-record` / 報告 | §3.6 | — | 擁有者 | T-REC1–4 |
| C6 OTS 的那一組 | `ots-images` / 燒卡、節點 | tar 帶 `RepoTags`；manifest 只寫檔名 | 驗不過 → 不燒 | main dispatch | T-OTS2、T-OTS6 |
| C7 p6 的 tenant 資料夾 | `card405` / 節點的六個讀者（§2a） | 和今天的 `P6_PAYLOAD` 形式相同，設定檔等於 golden | — | 燒卡 | T-OTS6（含 guardian、drift、OTA 之後 commit） |
| C8 旁路 | 人 / `card405` | 要有 `BENCH_TRUST=T` | 戳記讀不到 → 拒絕 | 本機 | T-O2b |

## 6b. 指令 × 欄位

| 寫入者 | 欄位 | 秘密？ | 來自網路？ | 可退回？ |
|---|---|---|---|---|
| 產生器 | SBOM | 否 | 否 | 重跑即可 |
| `release_sign`（`record()`） | `releases/` | 否 | 否 | 只附加 |
| `sbom-record` | `field/`、`ots/` | 否 | 否 | git |
| `ots-images` | 那一組映像、SBOM | 否 | 是 | 重建 |
| `cve-report` | 報告 | 漏洞清單（私有） | 是（資料庫） | 每天重寫 |
| `card405` | p6 | 否 | 驗證時會連網 | 重燒 |

## 6c. 功能 × 功能

| A | B | 交互 |
|---|---|---|
| R18 | R6、R8、R9 | R18 用到它們的結果，所以排在它們之後 |
| `sbom` job | build job 的 `key-build` | 兩個 job 分開，`sbom` job 沒有權限 |
| `card405` 的 p6 | `refresh_payload_config` | 燒卡時就照 golden 寫入，所以第一次開機的刷新不會有任何變化 |
| 旁路 | `card_wbox_check` | 用同一套讀法 |
| `record()` | `sbom-record --kind field` | 寫的資料夾不同 |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`（v4.10）：本單**不新增狀態、不新增轉換、不改節點程式**。

| 節點狀態 / 轉換 | 本單做什麼 | 擁有者看到什麼 |
|---|---|---|
| 未上電 → 開機中（初始） | 不適用 | 不變 |
| **T2（第一次開機）** | p6 有驗過的三個映像，設定與 golden 一致 → firstload 全部載入，沒有 UNVERIFIED，guardian 啟用 | OTS 起來（T-OTS6 實測） |
| F1、F3、F4、F5 | 不適用 | 不變 |
| **T8、F6** | 不改（保留的就是 T2 載入的那些） | 不變 |
| **S-p6** | 不改 | 不變 |
| 試用槽（S-slot）、S-ota | 不適用 | 不變；OTA 之後照常 commit（T-OTS6 會檢查） |
| S-bench | 可以走旁路 | 燒卡時有警告 |

## 6e. DFD 與信任邊界

沿用 `255-threat-model.md` 的編號。

- **B14 上游**（F14 的節點那一側不變）：
  - F-108a：CI 的 `sbom` job → 擁有者，多一個檔；
  - **F-108a′：簽章電腦只讀 JSON**。新增的只有 Python 的 `json.loads`，沒有新的解析器。
- **F-108b**：`record()` 與 `sbom-record` → Batman-P。`sbom-record` 會讀更新包裡 `SHA256SUMS` 這一個 member，用的是 Python 的 `tarfile`，有大小上限、不解開到磁碟。
- **F-108c**：Batman-P 自己的 SBOM → grype（加上它的資料庫）。
- **F-108d**：Docker Hub、PyPI、snapshot → `ots-images` → 燒卡（B9）→ p6 → 節點 T2。
- **B9**：燒卡時先複製、再驗證；設定檔取自卡上的 rootfs golden；旁路只開給 `BENCH_TRUST`。
- 沒有新的節點入口，也沒有用 `workflow_run`。

## 6f. STRIDE

| 元件 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| SBOM（F-108a） | R2–R6 擋 | 描述的是另一份 rootfs → R18 擋；CI 說謊 → R-a | 紀錄 | 公開 repo 的產物 5 天內看得到；O1 | `sbom` job 失敗 → 出不了版 | 不被節點執行 |
| R18（F-108a′） | — | JSON 的大小有上限 | 拒簽訊息 | — | — | 只用 Python 解析 JSON |
| `sbom` job | — | 解析器被攻破：它沒有權限、沒有 secret，輸出會被 R18 綁定 | run 紀錄 | 無秘密 | — | `permissions: {}` |
| `sbom-record`（F-108b） | — | 惡意的更新包：只讀一個 member，有大小上限 | git | — | — | 擁有者的身分；不解開 |
| 報告（F-108c） | 只讀自己的 repo | 假的資料庫 ⚠️；canary 檢查比對機制 | workflow 紀錄 | 私有 | 下不到資料庫 → 紅 | `contents: read` |
| OTS（F-108d） | 上游換內容：digest 與雜湊擋 | 我們自己釘了壞的版本：S-e | 來源證明 | 無秘密 | 上游拒絕 → 紅 | build job 沒有 `id-token` |
| 燒卡（B9） | 假的 tar：verify 擋 | 驗完才換：先複製再驗；p6 上多出的檔：一律用 golden 取代 | 印出驗證結果 | 無秘密 | 驗不過或連不上 → 不燒 | 旁路只開給 `BENCH_TRUST` |

## 7. 機制狀態機與閉環檢查

**這裡的狀態是「一次發版的產物停在哪裡」**，不是節點的狀態。

存的值：
- CI 產物（保留 5 天）；
- 來源證明；
- 簽章紀錄；
- Batman-P 的 `releases/`、`field/`、`ots/`。

產生器、R18、`sbom-record` 都沒有自己的狀態，是一次性的步驟。圖：[`108-sbom-states.svg`](108-sbom-states.svg)。

狀態：
- **P0 初始**：還沒建置，也就是「未上電」。
- **P1 建好**：六個檔與來源證明都在。
- **P2 過期**：產物被刪了。
- **P3 已簽**：紀錄與 `releases/` 都在。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| P0 | [build 與 `sbom` job 都成功：兩次相同、Go 集合相同、fixture 相同] / 上傳、做來源證明 | P1 |
| P0 | [任一項不符] / 紅燈，不上傳 | P0 |
| P1 | [過了 5 天] / 刪除 | P2 |
| P1 | [R1–R18 都過，擁有者確認] / 簽章；寫 `releases/`，再寫紀錄 | P3 |
| P1 | [任一列不過] / 拒簽 | P1 |
| P2 | [要簽] / rc 2 | P2 |
| P2 | [重建] / 新的 run | P1 |

| 迴圈 | 靠什麼停 | 上限 |
|---|---|---|
| P0 → P0 | 人修 PR | 人 |
| P1 → P1 | R18 只比對雜湊，**不會**因為環境不同而失敗；失敗就代表 SBOM 與檔案真的不符，由人判斷 | 人 |
| P1 → P2 → P1 | 人觸發 | 人 |

**死路**：P2，出路是重建。

這一版的狀態比 v3 少：簽章電腦上沒有「映像在不在」那條軸，因為不再有容器。

## 8. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這個狀態持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| P0 | firmware PR、#534 | 紅燈 | rc 1 的原因 | 修好 | T-G3 |
| P1（R18 拒簽） | `release-sign` | 不寫任何東西 | `R18: …` | 人 | RS-R18d |
| P2 | `release-sign` | rc 2 | 那一行訊息 | 重建 | RS-R18b |
| P3 | 報告 | 每天掃 `releases/` | 報告 | — | T-CVE1 |
| 沒有任何 SBOM | 報告 | 紅燈 | 「沒有可掃的」 | 部署一個有 SBOM 的版本 | T-CVE4 |
| 任一 | 節點 | 什麼都不做 | 不變 | — | R7 不變 |
| 沒有 `gh` / 連不上 | 燒卡 | 拒絕 | 提示訊息 | 裝 `gh` / 等連線恢復 | T-O2c、T-O2e |

## 9. 中斷表

**產生器**（在 CI 與本機建置）

步驟：列表 → 抽檔 → 核對 → 讀 boot → 組出 SBOM → 寫到 stdout → 清理。

| 中斷 | 留下什麼 | 下一次 |
|---|---|---|
| 斷電 | 暫存資料夾（名字隨機） | CI 每次是新的 runner；本機的會留在 `/tmp` |
| TERM / INT / HUP / 例外 | 子程序、暫存資料夾。**沒有掛載、沒有鎖** | 訊號處理：先收掉子程序，再在 `finally` 清理（不跟著連結走），rc 1 |
| PIPE | 輸出只有一半 | rc ≠ 0；CI 的比對不會通過，`build-board` 會失敗 |

**`record()`**：先寫 SBOM，再寫 jsonl，最後 commit。

| 中斷 | 留下什麼 | 下一次 |
|---|---|---|
| 寫完 SBOM、還沒寫 jsonl | 多一個 SBOM 檔，沒有對應的紀錄 | R10 看的是紀錄，所以這個版本不算已簽；重簽時會覆蓋同一個路徑 |

**`card405` 的 O2**：mkdtemp → 複製 → 驗證 → 掛載 p6 → 寫入 → 卸載。

| 中斷 | 留下什麼 | 下一次 |
|---|---|---|
| 驗證之前（含 TERM / INT / HUP） | root 的暫存資料夾 | `trap` 刪掉它 |
| 掛載之後 | 掛載點、loop 裝置 | `card405.sh` 既有的清理 |

**`sbom-record`**：寫入資料夾 → `git add` → commit。中途斷掉的話，留下沒 commit 的檔，重跑會覆蓋同一個路徑（冪等）。

## 10. 跨元件對話（階梯圖）

檔案：[`108-ladders.mmd`](108-ladders.mmd)。

**L8：CI（build、`sbom`、attest）→ GitHub → 簽章電腦（只讀 JSON）**

- 限制：產物保留 5 天（`build-firmware.yml:359`）；最多 1024 個 subject（`actions/attest`）；JSON 上限 16 MB（本設計的常數）。
- 情境：
  - 成功。
  - 過期（沒有回應）→ rc 2。
  - 中途重開：run 被取消，或簽章電腦重開 → 什麼都沒寫。
  - R18 拒絕。
  - 另一邊惡意，但格式正確：
    - SBOM 描述的是另一份 rootfs → R18 擋；
    - 檔案被換掉 → R6 擋；
    - rootfs 與 SBOM 一起被換掉 → R-a。
- 結束時：R 以為「這份 SBOM 是這次 run 的，描述的就是這份 rootfs」；實際上能證明的也就是這兩件事。

**L9：Batman-P 報告 → grype 資料庫**

- 情境：
  - 沒有任何 SBOM（拒絕：紅燈）；
  - canary 失效 → 紅燈；
  - 資料庫沒有回應；
  - 中途重開；
  - 惡意的資料庫；
  - 惡意的 SBOM：只有擁有者寫得進這個 repo。
- 結束時：擁有者可能以為「沒有 CVE 就是乾淨的」；實際上報告只是一個時間點的快照，掃不到的元件是未知，不是乾淨。

**L10：`ots-images` → 燒卡（`card405`，B9）→ p6 → 節點 T2**

- 限制：Docker Hub 匿名拉取的次數有上限（⚠️ 實作時記下數字與來源）。
- 情境：
  - 上游拒絕或沒有回應；
  - digest 或雜湊不符；
  - 中途重開；
  - 我們自己釘了壞的版本（S-e）；
  - 燒卡時另一邊惡意：tar 被換、p6 多出檔案、PR 那一組 → 都被擋下；
  - 較舊的那一組（S-f）；
  - 沒有 `gh`、連不上 → 拒絕；
  - 沒有 `BENCH_TRUST` 卻要走旁路 → 拒絕。
- 結束時：燒卡的人以為這一組是 CI 在 main 上建的，實際上機器已經驗過了。節點以為 p6 是完整、乾淨的，實際上燒卡時確實如此；之後才放進去的 tar 會被當成 UNVERIFIED（S-c）。

## 11. 安全

**資產**
- SBOM 的完整性；
- 發版的可用性；
- 擁有者的簽章電腦（本單**不再**在上面新增任何解析）；
- 漏洞清單的機密性；
- p6 上的映像與設定；
- `key-build`。

**攻擊面的變化**
1. 簽章電腦：只多了讀 JSON（有大小上限）。
2. `sbom-record`：在擁有者電腦上，讀更新包裡的一個 member，以及 JSON。
3. CI 的 `sbom` job：解析我們自己的產物，不帶權限、沒有 secret。
4. 本機建置：解析自己剛建出來的 rootfs。
5. `ots-images`：上游以 digest 與雜湊釘住。
6. 燒卡：先複製再驗證；設定取自 golden。

**特權**
- 簽章電腦：擁有者的身分，只讀 JSON。
- CI：`sbom` job 是 `permissions: {}`。
- 燒卡：root 負責複製與寫入；驗證用 `SUDO_USER` 的身分。
- 擁有者的帳號在 `docker` 群組，等同 root。這是 WSL 既有的狀態，本單沒有新增對 Docker 的依賴（審查 F-3）。
- 被攻破的同伴能做什麼：
  - `sbom` job：只能交出一份 SBOM，會被 R18 綁定；
  - 上游映像：被 digest 擋下，除非是我們自己釘進去的。

**秘密**：沒有新的 secret。SBOM 裡不含秘密（T-S1）。`sbom` job 拿不到 `key-build`。

**失敗方式**
- R18、產生器、`sbom-record`、燒卡：都是 fail-closed。
- 報告只報不擋（D3）。
- 旁路只開給 `BENCH_TRUST`。

**逐一走過各 actor**
- **遠端攻擊者**：只有上游一條路（供應鏈）。
- **本機無特權程序**：
  - 在簽章電腦上：只碰得到 JSON，而 JSON 的雜湊被 R6 綁定。
  - 在燒卡電腦上：可以改他自己的檔，但驗證的是 root 的副本。
- **被攻破的元件**：見「特權」。另外，grype 或它的資料庫被攻破，只會影響報告；canary 抓得到比對機制壞掉。
- **實體取得**：不適用。
- **供應鏈**：本單的主題就是這個。O7 釘死了套件來源；我們自己釘進去的壞版本是 S-e。
- **我們自己的錯**：
  - 漏列元件：§3.3、T-CI2；
  - tenant 的名字：§2a 從程式碼列出，T-OTS6 在實機上驗；
  - 公開漏洞清單：O4；
  - 拿 PR 那一組去燒卡：`--source-ref main` 加上 dispatch 檢查；
  - 誤用旁路：`BENCH_TRUST` 限制。

**殘餘**（寫進 `255-threat-model.md` §10 第 20 條）
- **S-b（本單不再擴大）**：簽章電腦上既有的解析（R9、R11、R16、R17）。擁有者要求隔離，已移到 #405 的清單（S2）。
- **S-c**：卡燒好之後才放進 p6 的 tar → #151。
- **S-d**：套件的檔在安裝後被換掉 → #73。
- **S-e**：我們升級時自己釘了壞的版本 → 靠 PR 審查與報告發現，擁有者知悉。
- **S-f**：燒卡時可以選較舊、但已經證明過的一組 → 會印出日期，擁有者知悉。
- **R-a 的範圍**：CI 說謊時，SBOM 會跟著 rootfs 一起說謊（S1 的選擇）。

**負向測試**：見 §13，每一列都寫了負對照。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | **不改**：節點的狀態、轉換、程式都沒有變（§6d） |
| 威脅模型 `255-threat-model.md` | 加上 F-108a、a′、b、c、d；B9 加上燒卡驗證、golden 設定、旁路；§10 第 20 條加上 S-c、S-d、S-e、S-f，並註明 R-a 涵蓋 SBOM；R39 加上「客戶可以比對 SBOM 記的雜湊與更新包的 SHA256SUMS」 |
| 安全架構 `security-architecture.md` | 改 §16「供應鏈」那一列。金鑰表與不變量不改 |
| 階梯圖 | 改 `108-ladders.mmd`；在 `405-ladders.mmd` 的 L5 加一行指向它 |
| `405-signed-boot-design-v3.md` §2.7、`405-trace.md` §12 | 第六個檔、R18、R11 lint；`card405.sh` 的 p6 與 O2（和實作 PR 一起改） |
| `159-flash-and-go-ots.md` | 改成：燒卡驗證、設定取自 golden、manifest 的格式、`card405.sh` |

**何時更新**：設計凍結時，在同一個 PR 裡把 repo 中的每一份都改好；`lifecycle-states.md` 不改。

## 13. 測試（追溯表的雛形）

**fixture**：`tests/108/fixture/`，以二進位檔 commit 進 repo。內容：
- 一個 xz 壓縮的 squashfs：有 opkg 資料、`kernel`、一個 Go 套件、構造出來的 Go ELF、字元裝置、名字是 `[` 的連結、含空白的檔名、`.prerm-pkg`；
- 一個 boot.img：三份 `start4*.elf`；
- 期望的 SBOM。

| 列 | 證明什麼 | 測試 | 負對照（拿掉哪一道 → 會變紅） |
|---|---|---|---|
| T-G1 | 真的 rootfs 完整 | firmware CI | 產生器不存在 |
| T-G2 | 換暫存資料夾、換時區，結果相同 | fixture | 序號改成隨機 |
| T-G3 | §3.3 的八條，每條一例 rc 1 | fixture 的變體 | 各拿掉一道 → 該例變成 rc 0 |
| T-G4 | 環境錯誤 → rc 2 | fixture | 拿掉 rc 的對應 → 變成 rc 1 |
| T-G5 | CycloneDX schema | Batman `ci.yml` | 刪掉一個必填欄位 |
| T-G7 | 收到訊號會清理（不跟著連結走） | 單元測試 | 用 `rmtree` 跟著連結走 → 外面的測試檔被刪 |
| T-SEC1 | 構造的 ELF | 單元測試 | 拿掉長度檢查 |
| T-SEC2 | 萬用字元、連結、`..`、重複、超大、項目數過多 | fixture 的變體 | 拿掉 `-no-wildcards` → 連結被抽出（審查 D 的實測） |
| T-SEC3 | boot.img 的名字檢查 | fixture 的變體 | 拿掉名字檢查 |
| T-CI1 | 兩次比對會擋 | 注入非決定性 | 拿掉 `cmp` |
| T-CI2 | Go 的集合與內容 | firmware CI | buildinfo 不對齊的 fixture |
| T-CI3 | fixture 等於期望檔 | CI | 期望檔改一個位元組 |
| T-CI4 | lint：`sbom` job 有權限或 secret → 拒 | RS | 拿掉 lint |
| T-BB1 | 本機建置產生 SBOM；產生器失敗 → 建置失敗 | `test-build-board-wbox.sh` 的假 feed | 拿掉這一步 |
| RS-R18a | 正確 → 過 | RS（`rs_fixture` 產生第六個檔） | — |
| RS-R18b | 缺 SBOM → rc 2 | RS | — |
| RS-R18c | SBOM 的 rootfs 雜湊不同 → 拒 | RS | 把 r18 從 `CHECKS` 拿掉 → 被簽 |
| RS-R18d | 版本不同 → 拒 | RS | 同上 |
| RS-R18e | 產生器 commit 不是 pin → 拒 | RS | 同上 |
| RS-R18f | JSON 超過 16 MB、不是 JSON → 拒 | RS | 拿掉大小檢查 |
| RS-REC1 | `releases/` 有 SBOM | RS | 拿掉這一步 → 空的 |
| RS-REC2 | 寫完 SBOM 之後中斷 → R10 仍然把它當成沒簽過 | RS | 改成先寫 jsonl |
| RS-L1 | lint：只有五個 subject → 拒 | RS | 拿掉 lint |
| T-REC1 | `field`：雜湊不符 → 拒 | 單元測試 | 拿掉比對 |
| T-REC2 | `field`：舊格式的更新包 → rc 2 | 單元測試 | — |
| T-REC3 | `field`：用雜湊當 key，不覆蓋 | 單元測試 | 改成用版本當 key → 被覆蓋 |
| T-REC4 | `ots`：tar 的雜湊不符 → 拒 | 單元測試 | 拿掉比對 |
| T-CVE1 | 比對結果、掃不到的數量 | 第一次執行，數字記進 #108 | — |
| T-CVE2 | 資料庫下不到 → 紅 | 錯的網址 | 改成忽略錯誤 → 綠 |
| T-CVE3 | canary 沒掃出 CVE → 紅 | 拿掉 canary 裡的 CPE | 拿掉 canary 檢查 → 綠 |
| T-CVE4 | 沒有任何 SBOM → 紅 | 空的狀態 | 拿掉這一條 → 綠 |
| T-OTS1–5 | 釘選、讀者、版本一致、PR 那一組沒有證明 | `ots-images` | 改了 ref 沒改 digest → 紅；manifest 帶路徑 → 紅 |
| **T-OTS6** | **bench 實機**：用 CI 那一組燒卡 → T2 之後三個映像都載入、沒有 UNVERIFIED、guardian 啟用、`payload-run` 起得來、沒有 drift 告警；做一次 OTA 之後，autocommit 照常 commit | 45d7（不需要 HaLow）；**要擁有者到場燒卡** | 拿一組 manifest 帶路徑的 → log 出現 UNVERIFIED；資料夾名稱寫錯 → guardian 不會啟用 |
| T-O2a | 不是 CI 產出的 tar → 不燒 | `card405` 的測試（WSL 的 loop 裝置） | 拿掉 verify → 被燒進去 |
| T-O2b | 沒有 `BENCH_TRUST` 卻要走旁路 → 拒絕；戳記讀不到 → 拒絕 | 同上 | 改成「不是 rel 就可以」→ `wsl` 卡能走旁路 |
| T-O2c | 沒有 `gh`、`SUDO_USER` 是空的 → 拒絕 | 同上 | 改成退回用 root → 會用 root 的 `gh` |
| T-O2d | 較舊的一組 → 燒，但印出日期 | 同上 | — |
| T-O2e | 連不上 → 拒絕 | 斷網 | 改成「連不上就跳過」→ 被燒進去 |
| T-O2f | 驗證後才換掉使用者那邊的檔 → 沒有影響 | 同上 | 改成驗證來源資料夾 → 被換掉的檔進了 p6 |
| T-O2g | 來源裡有連結（例如指向 `/etc/shadow`）→ 拒絕，主機上的檔權限不變 | 同上 | 改成先 chmod 再檢查 → 主機檔變成誰都能讀 |
| T-O2h | p6 上多出不屬於 golden 的檔 → 不存在（全部照 golden 寫入） | 同上 | 改成照 `P6_PAYLOAD` 原樣複製 → 多出的檔被保留 |
| T-S1 | 映像與容器的 SBOM 都不含秘密 | 單元測試 | — |

## 14. 要擁有者決定的

沒有新的待決事項。T-OTS6 需要擁有者到場燒卡；燒卡電腦要裝 `gh`（下載前會先問）。

## 15. 不在本單

- App 的 SBOM、CVE 門檻與 VEX；
- #151、#73；
- Dependency-Track；
- 簽章端既有解析的隔離（#405）。
