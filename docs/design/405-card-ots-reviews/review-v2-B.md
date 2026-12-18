# #405 A 組設計 v2（`405-card-ots-design-v2.md`）審查：第二輪，審查者 B

日期：2026-12-18。這次只讀原始碼與文件，沒有碰真機，也沒有連 GitHub。Batman 工作樹在 `88dc90b4`，設計的幾個檔還沒有追蹤；firmware 在本機工作樹。

本輪重點：
- 供應鏈與 CI：`ots-images.yml` 的規則、沿用 `lint_workflows`、釘選、arm64 runner、SBOM 和 #108 的 O1、O3 的關係、發布腳本與 Batman-P release、把雜湊寫進 golden 的 PR、映像與韌體之間的先後順序。
- 威脅模型：B17、F-card、GitHub 帳號這個行為者、S-b 到 S-f、R-a、R39。
- 先前技術。

信任結構（雜湊經 PR 進 S 簽的 golden；tar 放在 Batman-P release；證明只做稽核）是擁有者已經定下的，我**不重新爭論**，只檢查它是不是被完整、正確地套用。

讀過的檔案：
- 設計 v2 全文、`405-card-ots-flow.mmd`、`405-card-ots-prior-art.md`、第一輪兩份審查。
- `108-sbom-design-v9.md`（O1–O6、§3.6、§6），`108-sbom-design-v4-history.md` §3.7–§3.9 與殘餘清單（`:600-620`）。
- `scripts/lib/card405.sh`、`scripts/lib/wbox-stamp.sh`、`scripts/lib/release_sign.py`（`:1-60`、`:595-670`、`:815-830`）。
- `deploy/ots/{Dockerfile,build-arm64.sh,README.md}`、`feed/batman-payload-host/Makefile:150-185`。
- `95-batman-storage:490-560`、`batman-ots-firstload:125-160`、`batman-autocommit:10-16,128-136`、`payload-run`（fingerprint 那段 `:270-396`）。
- `scripts/check-payload-manifest.sh`、`scripts/daily-validation.sh:610-640`。
- `.github/workflows/{ci.yml,app-tests.yml,release-scan.yml}`、`tests/keys/README.md`、`tests/prov-p2/firstload-gate-255.sh:15-22`。
- `255-threat-model.md`（B1–B16、X1–X21、F14、R39）、`docs/storage-architecture.md:25-31`。
- firmware `scripts/build-board.sh:248-266`。

## 判定：REJECT（改成 v3 再整份審）

結構 ① 套得大致正確，第一輪的主要問題（信任根、tar 沒綁版本、`gh` 跑在攻擊者的權限域、root 解開整個資料夾）都真的改好了。但套用 ① 時漏掉了一些東西：
- 信任其實是在「PR」這一步交出去的，這一步卻沒有任何機器檢查（M1）。
- 對 GitHub 帳號這個行為者，「S 擋得住」是過度宣稱（M2）。
- SBOM 在 #108 那一側的讀者並不存在，而且和 O4、O6 衝突（M3）。
- CI 的讀者測試和節點的 dockerd 不是同一個讀者，設計補上的「換 runner 就重跑 T-R1」規則沒有人執行（M4）。
- golden 多出兩個檔，節點端的幾個既有讀者沒有列進契約（M5）。

這五個都是 **design** MAJOR。這是第二輪，同一個機制還沒到第三輪的停止規則。

---

## 第一輪發現：逐條核對 §0 表是真的解決了，還是只有列出來

| 第一輪 | v2 的處理 | 核對結果 |
|---|---|---|
| B-F1 信任根 | 擁有者選 ①；§3 加了「雜湊寫進已簽的發版內容」一列 | ✅ 解決。§3 第 2 列有比較，也有引用。 |
| B-F2 沒有綁版本 | 雜湊在 golden 裡；做卡時比對 RepoTags 與 `IMAGE` 集合；不允許 inputs | ✅ 解決。T-C1「換一個」就是「舊組＋新卡」。 |
| B-F3 `gh` 跑在攻擊者的權限域 | 做卡不用 `gh` | ✅ 做卡這段解決了。但 `gh` 和它的權杖搬到同一台電腦的**發布腳本**上，那裡的權杖與行為者沒有處理，見 M2。 |
| B-F4 建置工具與 cache 沒釘 | 沿用 `lint_workflows`；原生 arm64；不用 cache | ⚠️ 部分解決。沿用的 lint 只檢查 `uses:`、cache、`continue-on-error`、curl；設計宣稱的其他釘選（buildx builder 映像、busybox、syft/grype、`runs-on`、權限）都沒有被檢查。而且 lint 只在這個 workflow 自己裡面跑。見 m2、M1。 |
| B-F5 SBOM 證明 | 拿掉；SBOM 只進 artifact，保存 5 天 | ⚠️ O3 解決了。但 §19 宣稱的 #108 讀者並不存在；grype 報告放在公開 repo，違反 O4；現場的 OTS 版本永遠不會出現在報告裡（O6）。見 M3。 |
| B-F6 從 #108 搬來的殘餘 | §16 逐條列出 S-b、S-c、S-e、S-f、R-a | ⚠️ 大部分解決。「簽章中斷的保護」（`108-sbom-design-v9.md:26,565`，同樣搬到 #405）沒有列出。S-c 標成「擁有者接受」，可是 §17 第 4 點還在問擁有者。見 m4。 |
| B-F7 OTS 版本字串的讀者 | §6 加一列；T-O5；負對照用淺 clone | ✅ 解決。 |
| B-F8 root 解開不可信的 golden | 卡上只放 `ots.manifest`；只有 rel 或 bench 允許 | ⚠️ 解決了一半。逐檔解出是對的。但「S 驗過」對 bench 來說不代表任何出處：T 的私鑰任何人都算得出來（`tests/keys/README.md`「There is no private-key file … Anyone can recompute them」）。所以 bench 卡上 root 解析的內容，仍然是攻擊者可以控制的輸入。見 m1。 |
| B-F9 威脅模型 | B17、F-card、新行為者、B14 不動、R39 | ⚠️ 名字都有了，內容不完整：新行為者沒有編號，也沒有對到既有的 X9；§10 的信任清單沒有更新；R39 宣稱過頭。見 M2、m4、m7。 |
| B-F10 CI 讀者是測試替身 | §14 寫了假設，規則是「每換一次 runner 映像就重跑 T-R1」 | ❌ 這條規則沒有人執行，也做不到，見 M4。 |
| B-F11 保存天數、可重現性 | 統一寫 5 天；不宣稱可重現 | ✅ |
| B-F12 模式與擁有者 | 卡上只有 `ots.manifest`，0644、擁有者 root；T-C2 有比對 | ✅ |
| B-F13 firstload 的抽取 | 照 `firstload-gate-255.sh:18-19` 的做法；抽不到就 FAIL | ✅ 那個做法確實存在。 |
| B-F14 `$OUT.part` | §0a 有 | ✅ |
| B-F15 雜項 | §0a 有 | ✅ |
| A-F1 到 A-F11 | 由審查者 A 核對 | 我只順帶核對了 A-F1 的 canary（`batman-autocommit:132`：`free > 16384` KiB 才行）✅，以及 A-F5 的 refresh 閘門（`95-batman-storage:510`）✅。 |

---

## 發現

### M1 — MAJOR — design（介面契約、供應鏈）：信任在「雜湊進 golden 的 PR」這一步交出去，這一步卻沒有任何機器檢查，映像和韌體的先後順序也沒有被綁住

**情境**：
- 在 ① 之下，S 簽的是 PR 合併之後 main 上的 `deploy/ots/images.sha256`。從發布到簽章，唯一把「這串雜湊」和「`ots-images.yml` 在某個 commit 建出來的那組 tar」連起來的，是 §4.0 第 4 步的「審查者比對 run 編號與 release」。這是人眼比對，追溯表沒有對應的列。
- `images.sha256` 本身也沒有記錄它來自哪一個 run、哪一個 commit。
- 先後順序的問題：images 在 commit X 建出，雜湊 PR 合併在 Y，韌體從 Z 建（Z 由 firmware 的 feed pin 決定）。X 到 Z 之間，`deploy/ots/` 的建置輸入可能又被改過（Dockerfile、lock、`profile.yaml` 的 digest、`ots.manifest` 的 `IMAGE`），`images.sha256` 卻沒有跟著動。有兩種結果：
  - 改了 `IMAGE` tag：到**做卡時**才被 RepoTags 比對擋下來。這時版本已經由 S 簽好了，那一版韌體再也不能用來預載。fail-closed，但發現得太晚。
  - 只改了 lock 或 digest，沒改 tag：雜湊照樣對得上，所以卡上放的是舊輸入建的映像，而 repo 上寫的釘選已經是新的。golden 裡的清單和 `deploy/ots/` 的釘選從此不一致，SBOM 和 grype 看的是哪一組也說不清。
- workflow 的 lint 只在 `ots-images.yml` 自己裡面跑（§4.1「自己在 PR 與 main 上檢查」）。能改這個 workflow 的人，可以在同一個 commit 把檢查拿掉。#108 的 T-CVE8 也是這種自我檢查，但 #108 另外在簽章電腦上有 R11 檢查發版 workflow（`release_sign.py:23-25,664-674`）。本設計沒有對應 R11 的離線檢查點。
- main dispatch 才會產生證明。可是 `push` 到 main 也會建一組 artifact（§4.1 觸發條件），雜湊 PR 合併本身就會觸發一組新的。因為不可重現，這組的雜湊和剛寫進 golden 的不一樣。repo 裡同時有兩組「main 上的 artifact」，只有一組對得上，沒有任何東西告訴擁有者是哪一組。

**證據**：
- 設計 §4.0 第 3–5 步、§4.2 第 4 步、§5 第 1 列（「開發者經 PR」是唯一的寫入者，沒有任何機器讀者在 PR 時驗它）、§18（沒有任何一列驗 `images.sha256` 和 run 的對應）。
- `release_sign.py:23-25`（R11 只檢查發版 workflow）、`:627-641`（`RELEASE_WF` 寫死）。

**修正**（不新增信任根，也不把證明變成做卡的關卡）：
1. `deploy/ots/images.source`：記 run id、commit、runner 映像與 Docker 版本，由發布腳本印出，和雜湊放進同一個 PR。
2. PR 上跑一個 CI 檢查。它只有 `actions: read`，讀的是公開 repo 自己的 artifact，不用 Batman-P：
   - 下載 `images.source` 指名的那個 run 的 artifact，`sha256sum` 結果要等於 `images.sha256`；
   - 那個 run 必須是 main 上的 `workflow_dispatch`；
   - `git diff --quiet <source commit> HEAD -- deploy/ots/Dockerfile deploy/ots/*.lock deploy/ots/profile.yaml deploy/ots/ots.manifest`，也就是釘選從建置那時到現在沒有變；
   - `images.sha256` 的檔名集合和 `ots.manifest` 的 `IMAGE` 集合可以對應（放進 `check-payload-manifest.sh`）。

   這個檢查要在每個 PR 上跑，不只是改到 `images.*` 的 PR。這樣改了釘選卻沒有重建映像的 PR 會變紅，舊的那組不會跟著被簽。

   想不想同時在 PR 上跑 `gh attestation verify`，由擁有者決定。那仍然是稽核，不是做卡的關卡，不違反 ①。
3. `release_sign.py` 的 R11 加一項：對 pin 到的 Batman commit 檢查 `ots-images.yml`，用同一個 lint 函式。R1 列出 commit 清單時，把 `deploy/ots/images.*` 的變動單獨標出來。這是做卡之前、離線、在擁有者手上的那個檢查點。
4. 追溯表要有負對照：
   - PR 的 `images.sha256` 改一個字 → 紅；
   - 改 lock 但不改雜湊 → 紅；
   - `images.source` 指向一個 PR 的 run → 紅。

### M2 — MAJOR — design（安全、威脅模型）：對「GitHub 帳號或權杖被盜」，「沒有 S 就做不出被接受的卡」是過度宣稱；發布用的權杖放在燒卡電腦上，而設計寫它「不寫進任何檔」

**情境**：
- §15 寫這個行為者「可以合併 PR、發布 release、產生證明；但沒有 S 的簽章就做不出被接受的卡」。可是 S 簽的就是 main 上的東西。攻擊者合併一個把 `images.sha256` 換成惡意 tar 雜湊的 PR，再把惡意 tar 放上 Batman-P（同一個帳號就有寫權），下一次擁有者照常發版時，R1 讀 commit 清單（`release_sign.py:4-12`：「the owner types `sign <version>` … after reading the commit lists」），S 就會把這份清單一起簽進去。
- 擋住這個行為者的不是 S 的金鑰，而是**擁有者在 R1 讀 commit 清單時有沒有看出來**。這和整套韌體的信任是同一回事（威脅模型 F14 的殘餘：「The release signer is trusted (§10-7)」）。設計要照實寫：映像得到的保護等於韌體程式碼得到的保護，沒有更多。M1 的機器檢查可以把它往上提一點。
- 權杖：§4.2 的發布腳本「擁有者或代理在燒卡電腦上跑，一般使用者」。`gh auth login` 在沒有 keyring 的 WSL 上會把權杖以明文寫進 `~/.config/gh/hosts.yml`，預設的 scope 包含 `repo`、`workflow`，可以寫 Batman 的 workflow、合併、dispatch。所以 §15「秘密：…不寫進任何檔」不成立（⚠️ 權杖實際存在哪裡，要在擁有者的 WSL 上用 `gh auth status` 確認）。燒卡電腦上同一個 uid 的任何程序都拿得到它，這正是取得「GitHub 帳號」這個能力最容易的路。
- 「代理」就是威脅模型既有的 **X9**（「Privileged automation / AI agent on … a maintainer's machine」，`255-threat-model.md:286`）。設計另外寫了一個沒有編號的「新行為者」，沒有對到 X9，也沒有對到 X16（發版簽章那一方）。

**證據**：設計 §15 的行為者第 3 條、§15「秘密」、§4.2 開頭；`release_sign.py:4-12,23`；`255-threat-model.md:286,289,759`（F14 的殘餘）。

**修正**：
- §15 改寫這個行為者的結果，寫成「擋不住，靠 R1 的人工核對（加上 M1 的檢查）；殘餘和韌體相同」。
- 給行為者編號（X22），或明寫它就是 X9 加上權杖被盜。
- 發布用的權杖改成 fine-grained：Batman-P 只給 `contents: write`，Batman 只給 `actions: read`；不給 `workflow`、不給 Batman 的寫權。或者發布腳本不在燒卡電腦上跑。§15「秘密」照實寫出權杖存在哪裡。
- 負向測試：用發布用的權杖去 dispatch 或推 Batman → 403（真實呼叫，一次）。

### M3 — MAJOR — design（介面讀者、和擁有者的決定衝突）：OTS 的 SBOM 在 #108 那邊沒有讀者；grype 報告放在公開 repo；現場的 OTS 永遠不在 CVE 報告裡

**情境**：
- §19 寫「#108 的報告讀這裡的 SBOM artifact」。可是 #108 的報告是 Batman-P 的 `cve-report.yml`，它讀的是 Batman-P 的 `releases/<v>/sbom.cdx.json` 和 `field/`（`108-sbom-design-v9.md:334-335`、§3.6），不讀 Batman 的 Actions artifact。而且 artifact 5 天後就刪了，報告是每天跑的（`:517`）。
- 結果：一組映像在韌體裡活幾個月，它的 SBOM 只活 5 天，現場的 OTS 永遠不會被 CVE 報告涵蓋。這違反 O6（「報告也涵蓋現場版本」，`:24`）。§2 自己列的問題「沒有 SBOM 可對 CVE（#73 第 4 關）」也沒有解決。
- grype 報告放在**公開** repo 的 artifact（§4.1 第 4、6 步）。O4 的決定是「報告放在 Batman-P」，而且是私有（`:22,33,273`）。#108 接受「SBOM 5 天公開」的理由是同一次 run 的 rootfs 本來就公開（`:32`），這個理由不涵蓋漏洞報告。
- §6 契約表沒有 SBOM 的列，§18 也沒有讀者測試。

**證據**：設計 §4.1 第 4、6 步、§10 的 artifact 列、§16 的 S-e（「擁有者看報告」）、§19 最後一列；`108-sbom-design-v9.md:20-24,32-33,273,334-335,517`。

**修正**：
- 發布腳本把三份 SBOM 放進 Batman-P 的 release，和 tar 放在一起。私有、長期保存，符合 O1。
- 在 #108 的 `cve-report` 那邊加一個讀者，契約要寫明：誰寫、格式、tar 雜湊怎麼綁（照 #108 的 CycloneDX 綁法）、缺了怎麼辦。附讀者測試。或者把「現場的 OTS 不在 CVE 報告裡」寫成擁有者決定的殘餘，放進 §17。
- grype 報告不要放在公開 CI 的 artifact，交給 Batman-P 的 `cve-report`。如果要放，就是一個新的擁有者決定。
- §6 加 SBOM 這一列；S-e 的「擁有者看報告」要指向真的會存在的報告。

### M4 — MAJOR — design（測試替身、介面讀者）：CI 的 `docker load` 不是節點那個 dockerd 27.3.1；「每換一次 runner 映像就重跑 T-R1」這條規則沒有人執行

**情境**：
- 這組 tar 真正的讀者是節點上 OpenWrt 的 dockerd 27.3.1（§14）。CI 的讀者測試用的是 runner 自己的 Docker。GitHub 的 runner 映像大約每週更新一次，`ubuntu-24.04-arm` 還是 partner 映像（⚠️ 更新頻率沒有核對）。
- repo 自己已經記錄過，Docker 29（containerd image store）的 `docker save` 有問題（`deploy/ots/build-arm64.sh:10-11,33`）。runner 一升到 Docker 29，tar 的格式就可能變，而 CI 照樣全綠。
- §0 對 A-F10、B-F10 的回答是「每換一次 runner 映像要重跑 T-R1」。可是：
  - 沒有任何一步記錄或比對 runner 的版本（§4.1 只寫進 run 的摘要）；
  - 發布腳本和 PR 都不看這個值；
  - T-R1 需要 45d7。依記憶，45d7 從 12-18 起斷電，也沒有可切換的插座。

  所以這條規則實際上不會執行。這是一個被丟掉、又沒有真機測試守住的限制。

**證據**：設計 §0 A-F10 那列、§4.1「runner」、§14 倒數第三列；`build-arm64.sh:10-11,33`。

**修正**：
- CI 的讀者測試另外用節點的版本載入：下載 dockerd 27.3.1 的 arm64 靜態版本，用 SHA-256 釘住，在 runner 上起一個 `--data-root` 在暫存目錄的 dockerd，對它 `docker load` 這組 tar，再 `inspect` 每個 `IMAGE`。這就是真正的讀者，版本也一樣。
- 下載方式要符合 lint 的 FETCH 規則，見 m2。
- runner 的 Docker 版本寫進 `images.source`（M1）。M1 的 PR 檢查拿它和「最後一次 T-R1 通過時的版本」比對，大版本不同就紅，直到有新的 T-R1 紀錄為止。這樣這條規則才有人執行。
- 負對照：用 Docker 29 預設的 containerd store 存一組 tar，拿給 27.3.1 載入。如果真的失敗，這列就證明它擋得住；如果成功，照實記錄。

### M5 — MAJOR — design（介面讀者）：golden 新增的 `images.sha256`、`images.size` 每次開機都會被複製到 p6，節點端的既有讀者沒有列在契約裡

**情境**：
- golden 的內容來自 `feed/batman-payload-host/Makefile:160-176` 那份逐檔的安裝清單。設計沒有提到要改它，§4.0 第 5 步只寫「golden 帶著這兩個檔」。
- 加進去之後，節點上的 `refresh_payload_config` 會把 golden 的**每一個**檔複製到 `/opt/batdata/apps/opentakserver/`（`95-batman-storage:515-532`），也就是說 p6 上會多出 `images.sha256` 和 `images.size`。這兩個檔也會寫進 `.golden-files`（`:543-554`）。降版到沒有這兩個檔的韌體時，prune 會把它們刪掉。
- 讀到這兩個檔的既有元件有：
  - `daily-validation.sh` 的 `chk_golden`：比對 golden 的每個檔和 p6 是否相同（`:620-640`）；
  - `check-payload-manifest.sh` §3：Makefile 裝的來源檔必須存在（`:59-66`）；
  - `payload-run` 的 fingerprint 只包含 manifest 和被掛載的檔，所以不受影響（`payload-run:392-395`，已核對）。
- 「節點程式一行都不改」字面上成立，但節點的行為改了：p6 多了兩個檔，`.golden-files` 也變了。§6、§9（降版那列）、§11 都沒有這些讀者。
- 另外，§16 說之後「讓 firstload 改比對 golden 的 `images.sha256`」。這時必須讀 rootfs 裡的 `/usr/share/batman/payload-golden/…`，**不能**讀 p6 上那份被刷新過去的副本，因為 p6 是 B8 寫得到的。這一點現在就要寫下來，不然之後很容易拿錯檔。

**證據**：上面列的行號；設計 §4.0 第 5 步、§6、§9 降版那列。

**修正**：
- §4 寫明要改 Makefile（`INSTALL_DATA` 兩行）。
- §6 加兩列（refresh、prune 與 `chk_golden`、`check-payload-manifest.sh`），寫明各自對這兩個新檔做什麼。
- §9 的降版列寫出 prune 的行為。
- 測試：`check-payload-manifest.sh` 加上 M1 第 2 點的檔名與 tag 對應；一列 refresh 的白箱測試，確認卡上只有 `ots.manifest` 時，第一次開機後 p6 有這兩個檔，而且和 golden 逐位元組相同。
- §16 S-c 那列寫明「要讀 rootfs 那份，不能讀 p6 那份」。

### m1 — MINOR — design（安全）：bench 的「S 驗過」不代表出處，B-F8 的修正不能建立在它上面

T 的私鑰任何人都能算出來（`tests/keys/README.md`）。bench 的 payload 加上任意的 `images.sha256` 和 tar，`card405.sh` 都會接受（`card405.sh:98-102`）。這和今天 bench 卡本來就可以放任意韌體是同一回事，所以本身不是新漏洞。但有兩件事要改：
- §4.3 第 1 步和 §15 不能拿「S 驗過」當作 root 可以放心解析 golden、`manifest.json`、`.gz` 的理由。這些內容在**每個** channel 都要當作不可信的輸入：逐檔解出、`lstat` 確認是一般檔、大小上限，而且寫明 root 用什麼程式解析 JSON（`card405.sh:36` 的工具檢查清單要加上它）。
- bench 卡印出的那一行要寫「bench root T: no provenance」，不能和 rel 卡印一樣的「signed with the image」。

測試：T-C7 加一列：用 T 簽一個 bench payload，裡面的 golden `images.sha256` 是畸形的，`manifest.json` 超大 → 拒絕，root 沒有寫出任何東西。

### m2 — MINOR — design（供應鏈）：「沿用 `lint_workflows`」實際上檢查不到設計宣稱的大部分釘選

- `lint_workflows` 的開頭幾項檢查是專門給發版 workflow 的，`RELEASE_WF` 寫死，而且只允許 `workflow_dispatch`（`release_sign.py:627-641`）。新的入口要把「通用規則」和「發版專用規則」拆開。
- cache 規則**允許**帶著 `CACHE_GUARD` 的 `actions/cache`（`:597,651-652`）。本 workflow 要的是「完全不用 cache」，而且還要檢查 `cache-from`、`type=gha`，以及 `setup-*` action 預設開啟的 cache。
- lint 不檢查的項目：
  - `permissions:`：建置 job 只有 `contents: read`，只有 attest job 有 `id-token`；
  - `runs-on` 必須等於 `ubuntu-24.04-arm`；
  - `run:` 步驟裡引用的映像（buildx builder、busybox）必須帶 `@sha256`；
  - 觸發條件不能有 `pull_request_target`、`workflow_run`；
  - attest job 的 `if:` 必須限定 main 與 dispatch。
- FETCH 規則禁止 curl 和 wget（`:596`），可是設計要「syft、grype 以版本＋SHA-256 下載驗證」，沒說用什麼工具下載。順帶一提，`ci.yml:447-449` 現在是 `curl … grype/main/install.sh`，那正是不能照抄的做法。
- 修正：T-O4 的負對照逐條加上面這些項目；lint 也要在 M1 第 3 點的 R11 裡跑一次。

### m3 — MINOR — design（階梯圖、生命週期）：L5 的延伸沒有畫出規則要求的情況；實作 PR 的合併順序沒有寫

- L5（`405-card-ots-flow.mmd` 第二張圖）只畫了正常路徑。規則要求畫的情況都沒有：
  - 發布腳本和 GitHub 之間「沒有回應」「拒絕」「中途重啟」，例如上傳到一半斷線（§12 有一句文字，圖上沒有）；
  - 跨 B17 的那一條，「對方被攻破、送來格式正確但惡意的 tar」；
  - 雜湊 PR 的檢查（M1）。
- 合併順序：`workflow_dispatch` 只在 workflow 已經存在於預設分支時才能用。所以順序必然是：PR① workflow 與釘選（合併）→ dispatch → 發布 → PR② 雜湊（合併）→ firmware 改 pin → 建置 → T-R1。真正的 tar 第一次上真機是在 PR① 合併之後。設計要寫出每個 PR 各自驗證什麼，以及哪個 PR 合併時還沒跑過真機。#108 v9 有寫「合併順序」那一列（`108-sbom-design-v9.md:297`），可以照那個寫法。

### m4 — MINOR — design（威脅模型、殘餘）：§19、§16 的內容還不完整

- §10 的信任清單沒有更新。在 ① 之下，「GitHub Actions 平台與 runner 映像」決定映像的內容（R-a）；Sigstore 只用在稽核。這兩點都要寫進信任清單。
- 「簽章中斷的保護」由 #108 搬到 #405（`108-sbom-design-v9.md:26,565`），v2 §16 沒有列出。如果它屬於 B 組，就和 S-b 一樣寫出它的去向。
- S-c 在 §16 寫「擁有者接受（本版）」，但 §17 第 4 點還在請擁有者決定。在擁有者回覆之前，§16 要寫「待擁有者決定」。
- postgis、rabbitmq：證明只能說「我們拉了 digest X」，不能說 X 是誰建的（prior-art §4 最後幾條）。§16 只寫了 postgis 是個人帳號維護，這兩個映像的證明能說明什麼、不能說明什麼，也要寫進威脅模型。

### m5 — MINOR — implementation detail：發布腳本「先刪再建」會刪掉已經被用來做卡的那組

§12 寫「release 名字含 run 編號，先刪再建」。刪 release 是不可逆的動作：如果已經有韌體的 golden 指向那組，而重建時上傳中斷，那組就沒了。gzip 加 `-n` 對同一個 tar 的輸出應該相同，所以 release 已存在時，改成逐檔比對，只補缺的檔，不同就拒絕。

測試：T-P1 加兩列，一列是 release 已存在且內容相同 → 補齊；一列是內容不同 → 拒絕，不刪。

### m6 — MINOR — design（先前技術與之後的工作）

- `405-card-ots-prior-art.md` 的「Implications」還在講「PC-side `gh attestation verify`」和離線 bundle。結構改成 ① 之後，這一段要改寫，或標成 v1 時的推論，免得之後的讀者照著做。
- 之後的工作：`docs/storage-architecture.md:28,33-38` 寫 p6 是 LUKS（「applies to every shipped node」，目前的金鑰是 #111 的佔位）。做卡時往明文 ext4 的 p6 預載，之後怎麼搬到 LUKS，§8 要加一列寫出這個交互，或寫明由 #111 決定。
- 卡的大小：§4.3 第 5 步的規則會讓卡的映像變大。要加一列拒絕條件：算出來的 `4016 + P6_MB + 2` MiB 超過最小支援的 16 GB 卡（`storage-architecture.md:31`）時拒絕，或至少警告。⚠️ tar 的實際大小沒有量，可能根本放得下。

### m7 — MINOR — design（威脅模型）：R39 的範圍寫得太大

客戶能比對的，是**寫上卡**的 tar（`loaded/` 裡那些）和 rootfs 裡的 `images.sha256`。不能比對的有兩樣：一是 docker 已經載入的內容，因為載入之後和 tar 沒有綁定，而 S-c 擋不住第一次開機前被換的 tar；二是 OTA 換了 OTS 版本之後，golden 的清單和實際載入的映像已經不是同一組。§15 最後一點要照實寫成「R39：對寫上卡的那一組成立」。

---

## 先前技術（第 0 項）

- 有這一節。§3 第 2 列補上了 Torizon、Foundries、Ubuntu Core 的「預載清單放在已簽的發版內容裡」，採用的結構也說得清楚。**沒有先前技術方面的 MAJOR。**
- 「CI 建出的雜湊經 PR 進到簽過的清單」：同類做法（例如 lockfile bot 更新雜湊、由 CI 核對）通常會讓 CI 去核對 PR 裡的雜湊和建置紀錄是否一致。這正是 M1 要的檢查，設計可以在 §3 提一句。
- 調查和設計都寫「沒有遇到專利文件」。我這次沒有另外做專利檢索；設計裡沒有看到哪一部分照著某個特定專利方法做，用到的都是公開標準與開源工具（pip 雜湊模式、Debian snapshot、BuildKit、Sigstore、SLSA）。
- prior-art 檔案裡過時的推論見 m6。

## 有查過、成立的部分

- `card405.sh:170` 只做空的 p6；`:80-97` relverify、釘住 release root；`:66-69` 驗 S 之前只用 `unsquashfs -cat`；`wbox-stamp.sh:16` 逐檔解出。
- relverify 驗過 `SHA256SUMS`，而 `:57` 已經 `sha256sum -c` 過 `root.squashfs`，所以從 root.squashfs 讀出的 golden 確實受 S 保護（bench 除外，見 m1）。
- `ci.yml:429` 確實是 `ubuntu-24.04-arm`；`app-tests.yml:49` 和 `release-scan.yml:17` 確實會寫 cache；`release_sign.py:623-664` 就是 `lint_workflows`。
- `batman-autocommit:132` 的 canary 條件是 p6 剩 16 MiB；`:12-15` 不看 payload 健康。
- `payload-run` 的 fingerprint 不包含 golden 新增的兩個檔，guardian 不會因此重建容器。
- firmware `build-board.sh:256-263` 第 9 步只傳舊格式的變數。

## 追溯表需要新增的列（總結）

- M1：PR 檢查。`images.sha256` 和 `images.source` 指名的 run 的 artifact 不符 → 紅；釘選在建置之後被改過 → 紅；run 不是 main 上的 dispatch → 紅；R11 對 `ots-images.yml` 跑 lint。
- M2：發布用的權杖去寫 Batman 或 dispatch → 403。
- M3：SBOM 進到 Batman-P 的 release；`cve-report` 讀得到（或擁有者決定不做）。
- M4：CI 用 dockerd 27.3.1 載入；Docker 版本和最後一次 T-R1 不同 → 紅。
- M5：refresh 之後 p6 有那兩個檔；降版時被 prune；`check-payload-manifest.sh` 檢查檔名和 tag 的對應。
- m1：T 簽的 bench payload 帶畸形的 golden → 拒絕，root 沒寫出任何東西。
- m2：T-O4 加上 permissions、runs-on、映像 digest、`pull_request_target`、`cache-from`。
- m5：release 已存在 → 內容相同就補齊，不同就拒絕。
