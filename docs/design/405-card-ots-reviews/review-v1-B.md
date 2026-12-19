# #405 A 組設計 v1（`405-card-ots-design-v1.md`）審查 — 審查者 B

日期：2026-12-18。只讀原始碼與文件，沒有碰真機、沒有連 GitHub。重點：供應鏈與 CI（`ots-images.yml`、釘選、`docker save`、證明的 subject 與驗證政策、SBOM、權限、PR 與 main、artifact 保存）、威脅模型（B8、B9、B14、R 編號）、先前技術。

讀過的（Batman `88dc90b4`）：設計全文、`405-card-ots-flow.mmd`、`405-card-ots-prior-art.md`、`108-sbom-design-v4-history.md` §3.7–§3.9 與殘餘列表、`108-sbom-design-v9.md` 的決定與 §6、§11、`scripts/lib/card405.sh`、`scripts/lib/wbox-stamp.sh`、`scripts/build-ab-image.sh`、`deploy/ots/{Dockerfile,build-arm64.sh,profile.yaml,ots.manifest}`、`batman-ots-firstload`、`95-batman-storage` 的 `refresh_payload_config`、`gate.sh`、`payload-run`（IMAGE 的讀法）、`deploy/ots/gateway/batman_eud_gateway/app.py`、`.github/workflows/*.yml`、`255-threat-model.md` §2、§5.6、R 表、firmware `scripts/build-board.sh` 第 9 步、`tests/405/rs-fake-gh.py`。

## 判定：REJECT（改成 v2 再整份審）

CI 建、釘選、做卡時放進 p6、節點端照舊載入，這個大結構是對的，和 balena／Foundries／Mender 同一類。但有幾個 **design** MAJOR 要先改：
- 信任根選錯了（F1）。專案裡已經有一條簽過、離線、做卡時已經在驗的信任鏈（S 與 `release-root`），本設計卻另外建一條以 GitHub 帳號為根的鏈，也沒說為什麼不用 S。
- 驗證政策沒有把映像綁到版本（F2）。
- 驗證程式跑在設計自己列為攻擊者的那個權限域裡（F3）。
- CI 的建置工具與 cache 沒有釘（F4）。
- SBOM 證明和擁有者在 #108 的決定 O1、O3 衝突（F5）。
- 從 #108 搬過來的殘餘風險漏了（F6）。
- OTS 的版本字串有一個讀者沒有測試（F7）。
- 在沒驗過的映像上以 root 解開整個資料夾（F8）。

---

## 發現

### F1 — MAJOR — design（先前技術、信任根）：重建了一條已經解決的信任鏈，也沒說為什麼現成的不合用

**情境**：調查裡的三個系統，Torizon（`*.lock.yml` 用 digest，放在簽過的 TUF metadata 裡）、Foundries（`APP_SHORTLIST`，綁 TUF target）、Ubuntu Core（model 與 `snap-revision` assertion），都把「要預載哪些映像、雜湊多少」寫進**系統本身的已簽發版 metadata**（`405-card-ots-prior-art.md` §1）。Batman 已經有這樣的 metadata，而且 `card405.sh` 做卡時就在驗它：
- `root.squashfs` 由 S 簽（`card405.sh:80-97` 的 `relverify`，以 root 跑，根釘在 `scripts/release-root.fpr`）；
- golden 設定就在 squashfs 裡（`usr/share/batman/payload-golden/opentakserver/`），而且已經鎖住版本：`ots.manifest:89` 寫 `IMAGE batman/ots:1.7.13-arm64`，`profile.yaml:109` 寫 `GATEWAY_OTS_VERSION: "1.7.13"`。

把三個 tar 的 SHA-256 放進 golden（例如 `payload-golden/opentakserver/images.sha256`，來源是 `deploy/ots/` 裡經 PR 改的一個檔），`card405.sh` 就能**離線**用已經驗過 S 的那份清單比對 tar。這樣有幾個好處：
- 不需要 `gh`、網路、GitHub 帳號；
- 映像和發版綁在一起（F2 自動解決）；
- 往後節點端要驗，也有同一份已簽的清單可用（對應調查結論「只有 Ubuntu Core 在裝置上驗」，也對應 §15 對 B8 說的「需要網路與信任根」，那句話是錯的）。

v1 §3 的表在「預載時驗證」一列，只拿 GitHub 證明和「節點端驗證要網路」比，沒有比較「把雜湊放進已簽的 rootfs」。

**為什麼重要**：v1 讓 `rel` 卡上的 OTS 映像，信任根變成「擁有者的 GitHub 帳號、所有有寫權的人、GitHub Actions 平台、Sigstore PGI」。同一張卡上的韌體，信任根卻是離線的 release root（#255 key authority）。被偷的 `gh` token 就能產生被接受的證明：推一個改過的 `ots-images.yml` 到 main，再 dispatch。而燒卡電腦為了驗證，本來就登入了 `gh`，token 通常帶 `repo`、`workflow` 權限。威脅模型裡沒有這個行為者，也沒有這個邊界（見 F9）。

**證據**：`card405.sh:80-97`、`:69-78`；`ots.manifest:89,107`；`profile.yaml:109`；prior-art §1（Torizon、Foundries、Ubuntu Core 三條）；設計 §3 表第 2 列、§15 B8 那一條。

**修正**：v2 §3 明寫兩個選項的比較。建議的結構：
1. 主要的關卡：tar 的雜湊列在 golden（由 S 簽）裡，`card405.sh` 以 root 離線比對。
2. GitHub 證明保留給稽核與 SLSA 出處（CI 照樣證明），做卡時不必連網。
3. 若擁有者仍要以證明為主要關卡，§15 要寫清楚「`rel` 卡的映像信任根是 GitHub 帳號」，並加上 F2、F3 的修正。

不論選哪個，§17 都要把這個選擇交給擁有者。

### F2 — MAJOR — design（驗證政策、降版）：任何一組曾經在 main 證明過的映像都會被接受，和這張卡的版本無關

**情境 1（功能）**：發版 N 的 golden 寫 `batman/ots:1.7.14-arm64`。擁有者拿了一組較舊的 1.7.13 映像（設計 §4.2「可以用一組較舊、但已證明的映像」）。`card405.sh` 的檢查全部會過：
- 三個 tar 都在；
- 集合等於 `manifest.sha256`；
- 證明有效。

到了節點，`payload-run` 找不到 `IMAGE`，報 `image … not present locally`（`payload-run:305`），OTS 起不來。就算起得來，gateway 也會因為版本不合而 `exit 2`（`app.py:325-327`）。

**情境 2（攻擊與殘餘 S-f）**：一組舊的、有已知 CVE 的映像，或 main 上更早、釘選還比較鬆的 workflow 建的那組，永遠驗得過。`--source-ref refs/heads/main` 不限 commit，證明不會過期，也沒有撤銷。SLSA v1.0 的驗證要求比對 `externalParameters`，「不認得的就失敗」（prior-art §4）。v1 只比對觸發事件。

**情境 3**：`workflow_dispatch` 如果有 input（例如 `OTS_REF`），從 main dispatch 就能建任何 commit 並拿到有效證明。v1 沒有禁止 input。

「三個 tar」這個數字是寫死的（§4.2 第 3 步），沒說從哪裡來。

**證據**：設計 §4.2 第 3、7 步、「拿掉的部分」；`payload-run:276,305`；`ots.manifest`；`app.py:317-327`；prior-art §4 SLSA 一條。

**修正**：
- 預期的映像集合要從**這張卡自己的 golden**（`ots.manifest` 裡不重複的 `IMAGE` 行）推出。
- 每個 tar 的 `RepoTags` 要等於那些 `IMAGE`。在 userspace 用 `tar -xOf <tar> manifest.json` 讀，大小有上限，解析失敗就拒絕。
- 雜湊要等於 golden 裡的清單（F1）。如果仍走證明，要比對 `--source-digest`，或證明裡的 `externalParameters`、`workflow.ref`，並規定 `ots-images.yml` 沒有 `inputs`（CI lint 檢查）。
- 追溯表加入列：「舊組＋新卡 → 拒絕」，以及負對照。

### F3 — MAJOR — design（安全、權限）：驗證程式跑在設計自己列為攻擊者的權限域裡

**情境**：§15 的行為者是「燒卡電腦上的一般使用者（或被入侵的瀏覽器下載）」，§4.2 的副本是為了擋它換檔。可是 `gh` 就以這個使用者的身分跑（`sudo -u "$SUDO_USER"`），它的設定與信任錨都在這個使用者寫得到的地方：
- `~/.config/gh/config.yml` 的 `http_unix_socket` 可以把 API 流量導到攻擊者的 socket；
- `hosts.yml` 和 token 也在那裡；
- ⚠️ sigstore-go 的 TUF 快取（`~/.sigstore/root/…`）在 TUF 模型裡就是本地的信任錨。換掉它，可能讓 `gh` 信任攻擊者的 trusted root。這一點沒有讀 sigstore-go 原始碼確認，實作前要查。

結果是：副本擋住了「換資料」，卻沒有擋住「換驗證者」。`card405.sh` 只拿 `gh` 的 rc 和 JSON 當判決，JSON 也是那個權限域產生的。

**證據**：設計 §4.2 第 1、3 步，§15「燒卡電腦上的一般使用者」那一條，§15「權限」；`card405.sh:31` 只靠 rc 和輸出判決；`tests/405/rs-fake-gh.py:9-16` 自己也寫了「簽章、憑證鏈、tlog 由真 `gh` 驗，fake 不驗」，也就是整個信任都在 `gh` 身上。

**修正**：最好的是 F1（做卡時離線比對 S 簽的清單，以 root 跑，不用 `gh`）。如果仍要用 `gh`，有兩個做法：
- 用專用的低權限帳號、`mktemp` 建的全新 `HOME`／`GH_CONFIG_DIR`／TUF 快取，傳一個**唯讀**的 fine-grained token；
- 或者以 root 跑 `gh attestation verify --bundle … --custom-trusted-root …`，bundle 與 trusted root 都在 root 擁有的副本裡（這就是官方的離線做法，prior-art §4），不連網。

負向測試：一般使用者改 `~/.config/gh` 或 TUF 快取 → 卡做不出來，或結果不受影響。

### F4 — MAJOR — design（供應鏈）：「全部釘死的輸入」漏了建置工具、runner 與 cache

**情境**：證明工作對建置工作上傳的位元組做證明。所以建置工作裡每個執行的東西，都在被證明的內容的信任鏈上；只把 `id-token` 拿掉，並不能讓它變得可信（§4.1、§15 只用「沒有 `id-token`」論證）。以下這些都沒有釘：
- 第三方 actions：本 repo 的慣例是混用的，`ci.yml:22` 用 `ludeeus/action-shellcheck@master`，`release-scan.yml` 用 `@main`、`@v0`；
- buildx 的 builder 映像（`moby/buildkit:buildx-stable-1`）；
- qemu binfmt 映像（`tonistiigi/binfmt`）；
- syft、grype 的版本；
- runner 映像（`ubuntu-latest`）與它的 Docker 版本。

被換掉的 buildkit 或 binfmt 可以把任何內容注入 OTS 映像，產出的映像照樣會被證明。

**Cache 下毒**：Batman 在 main 範圍已經有會寫 cache 的 workflow：`app-tests.yml:49` 的 `actions/cache`、`release-scan.yml:17`、`setup-go@v5` 預設也開 cache。任何一個在 main 的 run 裡被攻破，都能寫 cache（#108 v9 N-4 已經記錄：runtime token 下 `Cache mode: write`）。如果 `ots-images.yml` 用了 `cache-from type=gha` 或 `actions/cache`，main 的 dispatch 會還原被下毒的層。v1 沒有把 cache 列成資源，也沒有禁止它。

**本專案內的先前技術**：#108 v9 已經為發版 workflow 訂了 `lint_workflows`：`uses:` 要釘 40 個十六進位字元、不能用 cache、不能 `continue-on-error`、不能用 curl 或 wget 抓檔、grype 要驗 SHA-256（`108-sbom-design-v9.md:51,118,256`）。v1 沒有沿用，也沒說為什麼不用。

**證據**：上面列的 workflow 行號；`108-sbom-design-v9.md:51,70,118,204,256,339-344`；設計 §4.1「建置工作」、§5 擁有權表（沒有 cache 列）。

**修正**：
- `ots-images.yml` 沿用 `lint_workflows` 的規則，CI 自我檢查，並在 PR 上跑同一個檢查（像 T-CVE8、T-CVE9）。
- 每個 `uses:` 都釘 40 hex；builder 和 binfmt 映像用 digest；runner 用 `ubuntu-24.04`，或用 `ubuntu-24.04-arm` 原生建（`ci.yml:429` 已經在用，§17.3 的問題 repo 自己就有答案，不需要 qemu）。
- `--no-cache`，不用任何 gha cache。
- §5 加上「Actions cache」這項資源，寫明「本 workflow 不讀」。
- 追溯表加 T-O4：加入一個沒釘的 `uses:` 或 cache 步驟 → lint 失敗（負對照）。

### F5 — MAJOR — design（介面、和擁有者的決定衝突）：SBOM 證明違反 #108 的 O3，並且讓 SBOM 永久公開（O1）

**情境**：v1 §4.1 寫「SBOM 另以 `sbom-path` 證明」。#108 擁有者的決定是 **O3：不做 SBOM 證明**、**O1：SBOM 不公開**，只接受 CI 產物在公開 repo 裡 5 天內可下載（`108-sbom-design-v9.md:20-21,32`）。公開 repo 的證明是公開的，⚠️ 內容（含整份 SBOM 的 predicate）應該任何人都能用 `gh attestation download` 抓回，而且沒有期限；這一點實作前用一次真實呼叫確認。§7 寫「SBOM 依 #108 O1 不公開…#108 已接受」，這句話和 `sbom-path` 證明自相矛盾。

**證據**：設計 §4.1 證明工作、§7 秘密段、§15 STRIDE「I」欄；`108-sbom-design-v9.md:20-21,32,82`。

**修正**：拿掉 `sbom-path` 證明，SBOM 只放進 artifact（照 O1 的 5 天），並在 SBOM 裡記下 tar 的雜湊（照 #108 的 in-toto CycloneDX 綁法，`108-sbom-design-v9.md:90`）。另一個做法是把它當作新的擁有者決定，在 §17 提出來。

### F6 — MAJOR — design（殘餘風險在交接時遺失）：#108 搬到 #405 的殘餘沒有落地

#108 v9 寫「S-b、S-c、S-e、S-f 與簽章中斷的保護，都隨著範圍調整歸到 #405」（`108-sbom-design-v9.md:565`），R-a（CI 說謊）也跟著 OTS 一起過來（v4 history `:210,433,528`）。v1 的處理：
- **S-f**（舊組）只剩「印出日期」，沒有寫名字，也沒有進威脅模型；
- **S-c**（燒好之後才放進 p6 的 tar）、**S-e**（我們自己釘了壞版本）、**R-a**（CI 說謊，對 OTS 來說就是 F4 的整條鏈）完全沒提；
- **S-b**（簽章電腦上既有解析的隔離）可能屬於別組，但 v1 沒說它在哪一組。

§19 的威脅模型更新只動 B8、B9 兩列。v4 history `:620` 原本要加的 F-108d（OTS 流程）、§10 第 20 條的 S-c 到 S-f、R-a 的範圍，都消失了。

**修正**：v2 加一節「殘餘」，逐條寫明 S-b、S-c、S-e、S-f、R-a 的去向（本組處理／哪一組／擁有者接受），並在 §19 列出對應的威脅模型更新。

### F7 — MAJOR — design（讀者沒有測試）：OTS wheel 的版本字串有一個跨元件的讀者，CI 沒有測它

**情境**：§4.1 改成 `git clone`＋`git checkout <SHA>`＋`pip wheel --no-build-isolation`，版本由 `poetry-dynamic-versioning` 從 git tag 算出。v1 也承認要帶 tag，否則就要固定版本字串。

讀這個版本的元件是 EUD gateway：`importlib.metadata.version("opentakserver")` 不等於 `GATEWAY_OTS_VERSION`（`1.7.13`）就 `os._exit(2)`（`app.py:317-327`；`profile.yaml:109`）。只要是淺 clone、沒抓 tag，或 CI 的 checkout 帶了 `.post0.devN`，節點就沒有 8088、8089 埠，隊員連不上，而 CI 全綠。§4.1 第 5 步的讀者測試只做 `docker image inspect`；§6 契約表沒有「OTS 版本中繼資料」這一列。

**修正**：
- §6 加這一列。讀者是 gateway；格式要和 `GATEWAY_OTS_VERSION` 完全相等。
- CI 讀者測試加上：`docker run --rm --platform linux/arm64 <img> python -c 'import importlib.metadata as m;print(m.version("opentakserver"))'`，結果要等於 golden 或 profile 的 `GATEWAY_OTS_VERSION`。
- 負對照：用淺 clone 建 → 測試失敗。

### F8 — MAJOR — design（安全：root 處理不可信輸入）：從沒驗過的 squashfs 以 root 解開整個 golden 資料夾

**情境**：今天的 `card405.sh` 刻意只從映像讀幾個檔：`card_wbox_check` 用 `unsquashfs -d` 只解一個檔（`wbox-stamp.sh:16`），註解寫「在 S 驗過之前，它是不可信的輸入」（`card405.sh:66-67`）。v1 §4.2 第 4 步要把 `payload-golden/opentakserver/` 整個資料夾，以 root 解開再複製進 p6。

對 `other` channel（`TRUST=UNVERIFIED`，`card405.sh:103-108`），S 從來沒有被驗過。這時候會發生：
- `unsquashfs` 以 root 解開不可信的目錄樹，會建立 symlink、裝置檔、setuid 檔，而且 squashfs-tools 有過路徑穿越的 CVE（⚠️ CVE-2021-40153、CVE-2021-41072；燒卡電腦上裝的版本沒有確認）；
- 之後 root 的 `cp` 如果跟著連結走，會把燒卡電腦上的檔（例如 `/root/.ssh/*`）複製到卡上。

P6_IMAGES 的旁路也不限 channel：一般卡不能用旁路，但可以走證明那條路。

**修正**：
- `P6_IMAGES` 只在 `rel` 或 bench 允許，也就是 S 已經驗過的時候；`UNVERIFIED` 的映像拒絕預載。
- golden 只取一般檔，依名字逐一解開。不要整個資料夾，加 `-no-xattrs`，解開後用 `lstat` 確認是一般檔，再用 `cp --no-dereference`。模式與擁有者要明確設定（見 F12）。
- 負向測試：golden 裡放一個指向 `/etc/shadow` 的 symlink、一個裝置檔 → 拒絕。

### F9 — MAJOR — design（威脅模型、DFD）：B14 被拿來指不同的東西；新的信任方沒有進威脅模型

`255-threat-model.md:153` 的 B14 是「發版管線 → 節點，由 App 帶、簽過的 manifest、squashfs 裡的根」。v1 §13、§15 把「上游 registry、PyPI、Debian → CI → 擁有者的電腦」也叫做 B14。可是這條路完全不經過簽過的 manifest，這就是 F1 的根源。F14 是 OTA 更新節點，不是做卡。v1 自己也說威脅模型「還沒有做卡這條流程」。

缺了以下三樣：
- 一個邊界（建議 B17：外部 registry、套件庫、GitHub Actions、Sigstore → 我們的 CI）；
- 行為者「GitHub 帳號、token 被盜，或有寫權的人」（X 編號）；
- 信任假設「GitHub 平台、Sigstore PGI」（§10 的信任清單）。

另外：
- postgis、rabbitmq 的證明只能證明「我們的 workflow 拉了 digest X」，不能證明 X 是誰建的。prior-art 的結論說「寫進威脅模型」，v1 沒寫。
- `imresamu/postgis` 是個人帳號，不是 Docker 官方映像，供應鏈的信任集中在一個人身上，應該列成殘餘。
- R39：OTS 映像不在 `SHA256SUMS`、不在韌體 SBOM，客戶沒有東西可以比對。§15 引 R39 是過度宣稱；改成 F1 之後才成立（golden 裡的清單由 S 簽）。

**修正**：§19 的威脅模型更新改成：新邊界、新流程 F-card、新行為者；B14 不動；把 postgis、rabbitmq 的證明語意和 R39 的範圍照實寫。

### F10 — MINOR — design：`docker save` 與節點 dockerd 的格式契約；CI 讀者是測試替身

CI 上的 `docker load` 跑在 amd64 runner，用的是 runner 的 Docker 版本（`ubuntu-latest`，浮動）。這個測試替身不會強制真正讀者的限制：
- 節點 dockerd 的版本與它支援的 archive 格式（containerd image store 會輸出 OCI index；`build-arm64.sh:44-45,66-67` 已經記了 Docker 29 的 bug）；
- arm64（amd64 上 `docker load` 一個 arm64 映像也會成功）；
- `LOAD_TIMEOUT=600`（`batman-ots-firstload:43`）；
- p6 的大小。

只有 T-R1 一次真機測試，而 runner 的 Docker 升級之後，下一組映像的格式可能就變了。

**修正**：
- §14 加上假設「runner 的 Docker 版本 X 輸出的格式，節點的 dockerd Y 載得進去」，並附證據（⚠️ 節點 dockerd 的版本這次沒有查到）。
- 釘 runner 版本，把 Docker 版本記進 SBOM 或 run 的摘要。
- 在 `ubuntu-24.04-arm` 上用和節點相同版本的 dockerd 做讀者測試；或者每換一次 runner 的 Docker 版本，就把 T-R1 重跑一次，寫成規則。

### F11 — MINOR — design：artifact 保存天數自相矛盾；長期保存和「可重現」的宣稱沒有測試

- §4.1 寫「常見 90 天」，§7、§15 STRIDE 寫「5 天」。5 天是 firmware 的 `build-firmware.yml:359`，不是 Batman 的。要定一個值，用 `retention-days` 寫死在 workflow 裡。
- §3 寫 `SOURCE_DATE_EPOCH`＋`rewrite-timestamp`「照做」，§17.1 寫「重建內容應相同」，但追溯表沒有任何一列測可重現（同一個 commit 建兩次，比對 tar 的 SHA-256）。如果做不到，§17.1 的說法要改成「重建會得到另一組雜湊」（照 F1，就是要發新版）。
- 建議 §17.1 的長期保存：映像本來就公開，可以放進公開 repo 的 release asset，SBOM 另外放（O1）。

### F12 — MINOR — implementation detail：p6 上 golden 檔的模式與擁有者，`refresh` 永遠不會修

`refresh_payload_config` 只比較內容（`cmp -s` 一樣就跳過，`95-batman-storage` 約 `:515`），`cp -p` 只在內容不同時才複製模式。所以做卡時如果 `.init` 少了 +x，或擁有者不是 root（restore 只執行 root 擁有的 init，同檔約 `:495` 的註解），節點永遠不會自己修好。T-C2 只比「逐位元組相同」。

**修正**：§6 的契約加上模式與 uid、gid 都要等於 golden；T-C2 也要比。負對照：把 `.init` 的模式改成 0644 → T-C2 FAIL。

### F13 — MINOR — implementation detail：CI 讀者測試無法「原樣」跑 firstload 的比對段

那段 awk 嵌在單引號的 `sh -c '…'` 裡（`batman-ots-firstload:79-174`、`:131-143`），而設計又不改節點程式，所以沒辦法原樣抽出來跑。

**修正**：在 CI 上用 busybox `sh` 執行整個 `boot()` 的 loader 段，配上假的 `docker`；或者照字面寫一個 `sed` 抽取，並檢查抽取出來的內容和檔案逐字相符。抽取失敗 → 測試 FAIL，不能空過。

### F14 — MINOR — implementation detail：驗證要在建立 `$OUT` 之前全部完成；失敗或中斷時不能留下看起來可用的映像檔

`card405.sh:148` 一開頭就 `rm -f "$OUT" "$OUT.gz"` 再 `truncate`。v1 的驗證放在「建 p6 之時」，但 p6 的大小又取決於 tar（§4.2 第 5 步），順序沒寫清楚。被拒絕或中斷時，會留下半個 `$OUT`，§12 也承認。

**修正**：所有 `P6_IMAGES` 的檢查都在第 3 步（EEPROM）之後、`truncate` 之前做完；寫到 `$OUT.part`，成功才改名。追溯表 T-C1 加一列：「驗證失敗 → `$OUT` 不存在」。

### F15 — MINOR — implementation detail（設計內部不一致）

- §15「只取觸發事件一個欄位」和 §4.2 第 7 步（也比對 subject digest）不一致。
- `card405.sh:72` 判 bench 的位置其實是 `:75`。
- §14 引用 firstload 的證據指的是註解（`:2-35`），不是程式碼（`:131-158`）。
- `gh` 的 JSON 解析用 `--jq`，不要依賴 WSL 有沒有 `jq`。
- T-C1 缺一列：「`P6_PAYLOAD` 傳給新格式 → 拒絕」（§4.3 有寫，追溯表沒有）。
- 降版列：舊版 `card405.sh` 會默默忽略 `P6_IMAGES`，做出空的 p6。§9 應該寫出來（看輸出有沒有「verified」那行）。
- J-11（commit 等於 tag）要用 peeled 的 `^{}`。上游如果移動 tag，CI 就永遠紅，這是 fail-closed，要寫明。

---

## 先前技術（第 0 項）的檢查

- 有這一節，來源可查，也標了 ✅／⚠️。結構（做卡時放進資料分割區、tar 加上裝置端 `docker load`）和調查的對照是對的。
- 缺的是：調查裡三個做驗證的系統（Torizon、Foundries、Ubuntu Core）共同的做法是「把雜湊放進系統已簽的 metadata」，v1 沒有說為什麼不用這個做法，這就是 F1。另外，本專案自己的 #108 `lint_workflows` 規則（F4）也算先前技術。
- 專利：v1 與調查都寫「沒有遇到專利文件」。我這次只讀原始碼，沒有另外做專利檢索；設計裡沒有看到哪一部分照著某個特定專利方法做。用到的都是公開標準與開源工具（pip 雜湊模式、Debian snapshot、BuildKit、Sigstore、SLSA）。

## 追溯表需要新增的列（總結）

- T-O4：workflow lint（`uses:` 釘死、沒有 cache、沒有 inputs）（F2、F4）
- T-O5：OTS 版本字串等於 `GATEWAY_OTS_VERSION`（F7）
- T-O6：可重現，或照實改寫說法（F11）
- T-C5：舊組加新卡 → 拒絕（F2）
- T-C6：`gh` 的設定或快取被一般使用者改過 → 不受影響（F3，若仍用 `gh`）
- T-C7：`UNVERIFIED` channel 加 `P6_IMAGES` → 拒絕；golden 裡有 symlink 或裝置檔 → 拒絕（F8）
- T-C2 加上模式與擁有者（F12）
- T-C1 加上「失敗 → 沒有 `$OUT`」（F14）
