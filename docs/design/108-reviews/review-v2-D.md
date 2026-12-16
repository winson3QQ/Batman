# #108 SBOM 設計 v2：審查 D（第二輪；重點：安全與信任鏈）

審查對象：`C:\src\v203\Batman-108\docs\design\108-sbom-design-v2.md`（全文）、`108-ladders.mmd`、`108-sbom-states.svg`。
依據：擁有者全域規則「Design review」全節、brief-v2、`REVIEW.md`、`255-threat-model.md`（§2 B1–B16、§5.6 F1–F18、§9 R-n、§10-20）。
做法：先自己讀設計、程式、實機產物，形成看法後才讀第一輪 A、B，最後逐條核對第一輪安全發現是否真的關掉（§5）。
唯讀：只寫這個檔。對 CI 產物只跑了 `unsquashfs -lln / -s / -help / -version`，以及「`-lln` 搭配 `-ef <(…)`」（只列表、不抽檔，清單走 process substitution，沒有寫暫存檔）。

**判定：APPROVE-WITH-CHANGES**

整體結構站得住：自己寫的可重現產生器、第六個被證明的檔、簽章端 R18 重跑、容器用 syft、O2 燒卡驗證，這些都成立。prior art 有做；沒有遇到專利。

但有 **6 個 design MAJOR**，全部是安全或生命週期的問題。依規則，凍結前要修正設計，並把整份重審一次。
- 其中 **D-1**（R18 的抽檔機制）和第一輪 B-F1 是**同一個機制**，第二輪仍有 design MAJOR。依 stop rule，第三輪若還有，就要停下來重做 prior art，並把結構交回擁有者。
- 修法都是現成旗標、拆 job、換輸入來源，不需要新機制。

---

## 1. 發現

### D-1 MAJOR — design（安全）— `-ef` 預設會做萬用字元比對，「只抽一般檔」不成立；抽完後也沒有核對「沒有多出別的東西」

**情境**
- 被竄改的 CI run（R-a）做出的 rootfs，放一個一般檔，檔名是 glob 樣式，例如 `usr/lib/opkg/info/[a-z]`，或在某個目錄下放一個名叫 `*` 的一般檔。它是一般檔，所以會進 §3.1 第 3 步的 `-ef` 清單。
- unsquashfs 4.6.1 預設把 extract file 的每一行當**萬用字元樣式**。這個樣式一旦對到某個**目錄**，整棵子樹都會被抽出來，包括符號連結（非 root 也建得出來）和 FIFO。
- 接著 Python 讀 `info/<pkg>.control`、戳記、ELF 時，若碰到的是被一起抽出來的符號連結（例如 `usr/lib/opkg/info/evil.control -> /home/<owner>/.config/gh/hosts.yml`），就會**讀到簽章電腦上的檔**。讀到的內容可能被當成 control 欄位，經 R18 的「第一個不同的 bom-ref，兩邊的值」印在擁有者的終端機上。我們自己的流程常把拒簽訊息貼進 issue，這就成了外洩管道。
- 若碰到的是 FIFO，讀取會永遠卡住（DoS）。
- 寫到暫存資料夾外面這件事，靠重複名稱檢查加上 4.5.1 以後的修正，還擋得住。缺的是**讀的那一側**。

**證據**（實機，CI run 49188498680 的 `root.squashfs`，WSL，unsquashfs 4.6.1）
```
$ unsquashfs -lln -ef <(printf "%s\n" "etc/rc.[a-d]") root.squashfs | head
drwxr-xr-x 0/0  1839 … squashfs-root/etc/rc.d
lrwxrwxrwx 0/0    27 … squashfs-root/etc/rc.d/K01batman-autocommit -> ../init.d/batman-autocommit
lrwxrwxrwx 0/0    18 … squashfs-root/etc/rc.d/K01mesh11sd -> ../init.d/mesh11sd   …（整個目錄連同符號連結）
$ unsquashfs -lln -no-wildcards -ef <(printf "%s\n" "etc/rc.[a-d]") root.squashfs
（只剩 squashfs-root、squashfs-root/etc：沒有對到任何東西）
```
- `unsquashfs -help`：`-no-wild[cards]  do not use wildcard matching in extract and exclude names`；`-match  abort if any extract file does not match … Implies -missing-symlinks and -no-wildcards`。這兩個選項 4.6 才有；設計的版本下限是 4.5.1（§3.1 第 1 步）。
- 真實 rootfs 裡本來就有含 glob 字元的名稱：`usr/bin/[`、`usr/bin/[[`（今天是連結，所以不在清單上）。這是實際會碰到的情況，不是假想。
- 設計 §3.1 第 4 步只核對「清單上每個檔都已抽出、大小相同」，**沒有核對抽出的樹裡沒有多出別的東西**。§3.1 第 2 步的列表檢查，也不看 glob 字元。

**對 brief 的四個問題**
- **`-ef` 會不會順著被做成符號連結的上層目錄走？** 不會。比對是走映像內部的目錄樹；在映像裡是符號連結的項目沒有子項，`-lls` 也不會列出它底下的路徑。輸出端的上層目錄由 unsquashfs 自己 `mkdir` 在全新的 `mkdtemp` 裡。前提是沒有萬用字元把連結帶進來，而且重複名稱被擋。
- **硬連結：** 會被列成多個一般檔，抽出時用 `link()` 建在暫存資料夾裡面，出不去。大小上限會重複計算，這是偏保守的方向，可以接受。
- **列表檢查漏了什麼：**
  - glob 字元（本條）；
  - 項目數沒有上限：上百萬個空檔不會碰到 900 MB 的上限，但會撐爆 `-lls` 的輸出與 Python 的記憶體；
  - 換行檔名會在 `-lls` 輸出裡偽造出一行。目前只是**間接**靠第 4 步「清單上的檔不存在」擋下來，而且沒有測試；
  - `-lls` 的使用者名稱取自主機的 `/etc/passwd`，時間依主機時區顯示；應改用 `-lln`；
  - 裝置那一行，大小欄是 `5,  1`，佔兩個欄位（實測 `crw------- 0/0 5,  1 … dev/console`），解析時要處理。
- **空白與非 ASCII 檔名：** `-ef` 實測正常（`Librem 5.conf`、`…Főtanúsítvány.crt` 都對到，rc 0）。

**修正**（都是現成選項，不加新機制）
1. 抽檔改成 `unsquashfs -no-wildcards -match -no-xattrs -d <tmp>/r -ef <list> R`，版本下限提高到 **4.6**。`-lls` 改成 `-lln`。
2. 列表檢查加上：路徑含 `* ? [ ] \` 的直接拒（rc 1），或者只要有 `-no-wildcards` 就可以不加這條；再加一個項目數上限。
3. 抽完之後用 `os.lstat` 走一遍整棵樹，必須**剛好等於**「清單上的一般檔，加上它們的上層目錄」。多出任何連結、FIFO、裝置或檔案 → rc 1。
4. Python 只開清單上的路徑，並用 `O_NOFOLLOW`。
5. R11 的 key gate（`release_sign.py:543`，位置參數，預設萬用字元，抽整個 `usr/share/batman` 子樹）共用同一組旗標。

**負向測試**（補進 T-SEC2）
- (f) 構造的 squashfs 有一般檔 `x/[d]`，還有目錄 `x/d`，裡面放一個指向暫存資料夾外的連結 → rc 1，而且沒有任何東西被讀到。負對照：拿掉 `-no-wildcards` 和 lstat 那一步 → 連結會被抽出來。
- (g) 換行檔名 → rc 1，訊息要說出原因。
- (h) 一百萬個空檔 → rc 1。

T-SEC2(a)（重複名稱加連結）擋不到這一條路，因為 `-ef` 加上「只放一般檔」本來就不會建連結。換句話說，原本的 (a) 在有漏洞的設計下也會通過。

### D-2 MAJOR — design（安全：供應鏈進入 rel 鏈）— CI 第二次比對用的 `ubuntu:24.04` 容器，跑在持有簽章金鑰、而且還沒上傳產物的建置 job 裡

**情境**
- §3.4 第 2 步：在 `build-firmware.yml` 的同一步（`boot-img-405.sh` 之後、上傳之前），用 `ubuntu:24.04`（只有標籤，沒有 digest）再跑一次，並在裡面 `apt` 裝工具。
- 這個 job 的工作目錄根有 usign 私鑰 `key-build`（`build-firmware.yml:178-199`：`write_key key-build "$USIGN_PRIVATE_KEY"`，`chmod 600`）；`release-build.yml` 以 `secrets: inherit` 呼叫它。
- 容器若掛載工作目錄，容器裡是 root，讀得到 `key-build`，而且有網路。被換掉的映像或鏡像站可以：
  - 偷走 opkg 套件簽章金鑰；
  - 在上傳之前改掉 `artifacts/<board>/root.squashfs` 或 `boot.img`。attest job 會照樣替它們做證明（`release-build.yml:39-75` 只下載、雜湊、證明）。
- 結果：一個新的、沒有釘住的第三方進入了 rel 的信任鏈。設計 §6e、§6f、§11 都沒有列這一條。
- 可用性也受影響：Docker Hub 拒絕或限流，rel 建置就會紅。§4 只列了 OTS 的 Docker Hub。

**修正**
- 跨環境比對改成獨立 job：`sbom-xenv`，`needs: build`，`permissions: {}`，**不給 secrets**。
- 它只下載 `firmware-<board>` 產物，以 `:ro` 掛進容器。映像用 `ubuntu@sha256:…` 釘住。apt 裝完之後，比對階段用 `--network none`。
- 在 `release-build.yml` 裡，attest 改成 `needs: [build, sbom-xenv]`。

**負向測試**
- 在 sbom-xenv 裡嘗試寫入掛載的產物 → 失敗（EROFS）；
- `env | grep USIGN` 是空的；
- 負對照：用今天的寫法（同一個 job、rw 掛載）寫入會成功。

### D-3 MAJOR — design（安全：B9）— O2 先驗證、再由 root `cp -a` 複製同一個使用者可寫的資料夾：中間可以換檔；而且驗證只涵蓋 `.tar` 與 `manifest.sha256`

**情境**
- §3.8：以 `sudo -u "$SUDO_USER"` 對 `P6_PAYLOAD`（呼叫者擁有、可寫）裡的檔跑 `gh attestation verify`。之後 `build-ab-image.sh:220` 以 root 執行 `cp -a "$P6_PAYLOAD"/. "$MP6"/`。
- 燒卡電腦上，以同一個使用者身分執行的無特權程序，可以在驗證之後、複製之前換掉 tar。燒卡電腦就是開發用的 WSL，上面同時跑建置、代理程式、套件安裝，這種程序是真實存在的。
- `cp -a` 也會原樣複製符號連結，以及任何不在 `apps/*/images/` 底下的檔，例如 `apps/<tenant>/` 的 manifest、`*.hardening.env`、`*.conf`、`eud-gateway.pyz`。這些在節點上會影響容器以 root 執行時的行為。
- 設計 §11 寫「本機無特權程序……可以改 `P6_PAYLOAD`，但會被 O2 擋」。上面兩點都讓這句話不成立。
- 部分緩解確實存在：
  - guardian 由模板產生，不從 p6 複製（`95-batman-storage:555-575`）；
  - `refresh_payload_config` 會用 rootfs 的 golden 覆蓋同名的檔（`:504-530`）。

  但設計沒有引用這些，也沒有說明「golden 沒有、而 p6 上有」的檔會怎樣。

**修正**
1. root 先把 `P6_PAYLOAD` 複製到 root 擁有、0755 的暫存區：不跟隨連結；遇到連結、裝置、FIFO 就拒絕。
2. 對**暫存區**做驗證：`gh` 以使用者身分讀，使用者讀得到、寫不了。
3. 把暫存區寫進 p6。
4. 範圍二選一：
   - 寫明白名單：`apps/<tenant>/images/*.tar`、`manifest.sha256`，加上 golden 會覆蓋的檔名，並引用上面兩處程式作為證據；
   - 或者把 p6 的其他檔也放進 `ots-images` 的證明範圍。

**負向測試**
- T-O2d：驗證通過後、複製之前換掉 tar（用測試鉤子），p6 上必須是驗證過的那一份，或者拒絕燒卡。負對照：今天的寫法下，換過的 tar 會進 p6。
- T-O2e：`P6_PAYLOAD` 裡有一個連結，或一個不在白名單的檔 → 拒絕。

### D-4 MAJOR — design（安全：R79／我們自己的錯）— 旁路的條件「戳記不是 `rel`」，在今天的實際情況下等於每一張卡都能走旁路

**情境**
- 今天出貨與部署的都是 `BATMAN_CHANNEL=wsl` 或 `ci` 的映像，例如 CI run 49188498680 的 `batman-build.txt`：`BATMAN_VERSION=2.0.2-wsl.19…`、`BATMAN_CHANNEL=wsl`。第一次 `rel` 還沒排定（§4）。
- 所以 `P6_UNVERIFIED=1` 對所有現役卡都允許，O2 在現場等於沒有效果，只多留一個 `UNVERIFIED` 標記。
- 還有一條推力：O2 需要連 GitHub 與 Sigstore（§3.8 離線燒卡 ⚠️），而 §4 沒有「燒卡時 Sigstore 或 GitHub 不回應」這一列。一旦連不上，燒卡的人最自然的做法就是設旁路。
- 「怎麼判定不是 `rel`」也沒寫：戳記讀不到時，算不算「非 rel」？若算，就是 fail-open。

**證據**
- `stamp-batman-build.sh:50`：channel 只有 `wsl | ci | rel`；
- bench 有自己的標記 `BATMAN_BENCH_TRUST=T`（`check-release-key-gate.sh:31, 46-60`）；
- `build-ab-image.sh` 已經有 strict 的戳記讀法：用 `card_wbox_check`（`scripts/lib/wbox-stamp.sh:11-37`）抽出戳記，不用 `-cat`，讀不到就拒。

**修正**
- 旁路只在戳記**明確**是 bench（`BATMAN_BENCH_TRUST=T`）時才允許。用 `wbox-stamp.sh` 的同一種 strict 讀法；讀不到或不是 bench → 拒絕。
- 這條規則要不要在 `rel` 之前就生效，交擁有者決定，並寫進 §14。
- §4 加一列「燒卡時 Sigstore 或 GitHub 不回應 → 拒絕燒卡，旁路仍然只開給 bench」。

**負向測試**
- `wsl` 或 `ci` 的非 bench 卡加旁路 → 拒絕；
- 戳記讀不到加旁路 → 拒絕。
- 負對照：照 v2 的條件，兩者都會燒。

### D-5 MAJOR — design（生命週期、依賴的長期狀態、現場範圍）— CVE 報告讀的是 5 天就過期的 CI 產物，不是簽過、存起來的那份；而且現場的映像根本不在掃描範圍

**情境**
- §3.6 每天讀「firmware `release-build.yml` 在 main 上最新一次成功的 run」的 `sbom.cdx.json`。
- 產物只保留 5 天（`build-firmware.yml:359`，以及 `release-build.yml` 的 `retention-days: 5`）。發版很少（§4：「目前沒有排定要發版」），所以大部分日子這份產物都不存在。結果報告不是每天紅，就是什麼都沒掃。
- L9 沒有畫「產物已過期」這個會持續的狀態；§8 也沒有它的那一列。
- 「最新的 run」也不一定是**簽過**的那一份；被簽、出貨的，是 Batman-P 裡那份紀錄上的 SBOM（F-108b）。
- 現場跑的是 `wsl` 或 `ci` channel（見 D-4），完全不經過 `release-build`。所以這份報告在第一次 `rel` 之前，掃不到任何一台現役節點。設計沒有寫明這一點。

**修正**（還會簡化設計）
- 韌體這一部分，報告改讀 **Batman-P 自己存的、簽章紀錄裡有雜湊的那份 SBOM**。用自己 repo 的 `contents: read` 就夠，不需要跨 repo 的 token，也沒有「公開 repo 的產物進入私有 workflow」這條韌體邊界。
- 容器的三份 SBOM，可以在燒卡驗證（O2）之後，由擁有者存進 Batman-P；或者保留跨 repo 讀取，但要寫明 `ots-images` 的產物保留期限。
- 寫明「在第一次 `rel` 之前，現場映像不在報告範圍」，再請擁有者決定要不要把現役的 `wsl` 版 SBOM（由 `build-firmware` 的 main run 產生）也存進去。

**測試**
- T-CVE4：產物過期之後，報告仍然掃到已簽的那一份。
- 負對照：照 v2 的寫法，產物過期後報告是紅的，或是空的。

### D-6 MAJOR — design（安全：供應鏈殘餘沒有列、階梯圖的惡意分支畫錯）— `batman/ots` 每次 dispatch 都從 PyPI 與 apt 拉沒有釘住的版本，再由 attest 蓋章；這不需要任何 PR

**情境**
- `deploy/ots/Dockerfile` 做兩件事：
  - `pip install "git+…OpenTAKServer.git@<sha>"`：OTS 本身釘住了，但它的傳遞依賴是在建置時從 PyPI 解析的；
  - `apt-get install -y ffmpeg`：版本浮動。
- 每次在 main 上手動觸發 `ots-images`，都可能裝進當天 PyPI 上的新版本，例如一個被搶註或被入侵的套件。這份 tar 隨後由 attest job 證明，再經 O2 驗過、燒進卡。
- L10 把「惡意的上游」畫成「發生在我們升級時釘進新 digest 的那次」。對 postgis 和 rabbitmq 是對的，對 `batman/ots` 不對：它不需要任何 PR 就會發生。
- O2 讓燒卡的人相信「tar 是 CI 的那一份」，這句話是真的；但 CI 那一份本身沒有被固定。
- 設計 §6f 雖然寫了「pip 傳遞依賴沒釘：SBOM 記下」，卻**沒有放進 §11 的殘餘**（S-b、S-c、S-d），也沒有指定擁有者，§10-20 也沒有它。

**修正**
- 二選一：
  - 用 pip 自己的 `--require-hashes` 加上一份產生的 constraints 檔（標準做法，不是新機制）；
  - 或者把它列成殘餘 **S-e**，寫進 `255-threat-model.md` §10-20，由擁有者決定。
- L10 的惡意分支改正。

**測試**（若採用釘選）
- constraints 檔裡改一個雜湊 → build 紅。
- 負對照：今天的 Dockerfile 會照樣建出來。

### D-7 MINOR — design（擁有權、安全宣稱沒有機器執行）— S-a 的「關掉」靠擁有者手動；RS-R18e 驅動不到任何程式

**情境**
- §3.5 寫「Batman-P 只存雜湊出現在簽章紀錄裡的那份 SBOM。來源是 `release-sign` 的輸出資料夾」。
- 但 `record()`（`release_sign.py:725-760`）只寫 `manifest.cbor`、紀錄與證明，**不寫 SBOM**。§6 的擁有權表也寫「Batman-P 裡存的 SBOM：擁有者」。
- 這條規則沒有程式在執行，RS-R18e「舊版的紀錄裡沒有 SBOM 雜湊 → 不存」也沒有受測對象。
- 嚴重度只給 MINOR，理由是：舊版 `release-sign` 收到六個檔時，SBOM 根本不會進紀錄，擁有者手動存的風險有限。

**修正**
- 新版 `record()` 把 `sbom.cdx.json` 複製到 `rd`（`--records` 就是私有 repo 的 clone，`rs_fixture.py:238-248`），並且只在 R18 通過時這樣做。這樣舊版自然不會存，S-a 由程式關掉。
- RS-R18e 改成：斷言新版的 `rd` 裡有這份 SBOM，而且雜湊等於 `c.sha`。負對照：拿掉 R18 → `rd` 裡沒有 SBOM。

### D-8 MINOR — design（安全：攻擊面）— mtools 那一側沒有寫輸入驗證
- §3.1 用 `mdir -b -/ ::` 解析出路徑，再交給 `mcopy`。有三個問題：
  - mtools 的來源名稱也支援萬用字元；
  - 一個構造過的 FAT 長檔名可以帶控制字元或 `/`；
  - `MTOOLSRC=/dev/null` 並不會讓 mtools 不讀 `/etc/mtools.conf`。
- **修正**：
  - 用 `mcopy -n -i B ::<path> -` 輸出到 stdout，FAT 的內容就不會落成檔案；
  - 名稱含 glob 字元或控制字元的直接拒；
  - 用 `-i` 指定映像，不依賴磁碟機設定。
- **測試**：構造的 boot.img 帶一個名叫 `*.dtb` 的檔 → rc 1。

### D-9 MINOR — design（殘餘）— O2 擋不住「用舊的、但證明過的容器組合」燒卡
- O2 只驗證「來自 main 的 `ots-images`」，沒有限制是哪一次 run。舊的、有已知 CVE 的組合仍然會通過。
- 這和 S-c 是不同的事。**修正**：列成殘餘並指定擁有者；或者在 `profile.yaml` 記下預期的 tar 雜湊，讓 O2 比對。

### D-10 MINOR — implementation detail — 預檢 fixture 必須 commit 成二進位
- §13 寫「建 fixture 的腳本，用 `mksquashfs` 產生」。期望 SBOM 的 `metadata.component.hashes` 是 squashfs 的 SHA-256，而不同版本的 `mksquashfs` 產出的位元組不同。
- 簽章電腦若重建 fixture，預檢會永遠 rc 2。而且 `mksquashfs` 不在 §3.1 允許的三個工具裡。
- **修正**：squashfs 與 boot.img 的 fixture 都以二進位 commit；腳本只在 CI 用來檢查它們可以重建出來。
- **測試**：RS-SELF1 在擁有者的 WSL 上跑。

### D-11 MINOR — implementation detail — `sudo -u "$SUDO_USER"`
- 在 WSL 用 root 直接執行時，`SUDO_USER` 是空的。必須 rc 1，不能退回用 root 的 `gh`。
- **測試**：T-O2c 加上「`SUDO_USER` 為空 → 拒絕」。

### D-12 MINOR — design（測試與負對照）— 多數安全列沒有定義負對照
- §13 的負對照欄，T-SEC1、T-SEC2、T-S1、T-CVE3、T-OTS5、RS-L1、T-G4、T-G7 都是「—」。§11 卻寫「每一條都先在今天的系統上記下負對照」。
- 對還不存在的程式，負對照就是「拿掉那道檢查 → 測試要紅」。每一列都要寫明拿掉什麼。
- T-SEC2(a) 的問題見 D-1：它在有漏洞的設計下也會通過。

### D-13 MINOR — design — §4 的生命週期矩陣少了「今天」的欄位，也少了幾列依賴
- 規則要求每一列都寫「今天的行為、之後的行為、測試」，§4 只有「之後」。
- 缺的依賴列：
  - 燒卡時 Sigstore 或 GitHub 不回應（D-4）；
  - rel 建置時 Docker Hub 拒絕拉 `ubuntu:24.04`（D-2）；
  - Batman-P 報告時產物已過期（D-5）。

---

## 2. STRIDE（每個邊界 / 流）

| 邊界 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| F-108a：CI → 擁有者（B14 上游） | R2–R6 ✅ | R6 擋竄改；漏列由 R18 擋；一起換 = R-a。**sbom-xenv 容器可以在上傳前改產物（D-2）** | 雜湊進紀錄 ✅ | 產物 5 天內可讀（照實寫了）；**`key-build` 可能經由容器外洩（D-2）** | 產生器失敗 → 出不了版（刻意的）；**Docker Hub 拉 ubuntu 失敗 → rel 紅（D-13）** | 不在節點上執行 ✅ |
| F-108a′：R18 在簽章電腦上解析 | — | 列表檢查、只抽一般檔；**萬用字元會帶進連結與 FIFO（D-1）** | 拒簽訊息經 `repr` ✅ | **經連結讀到擁有者的檔，再出現在拒簽訊息裡（D-1）** | 大小上限 ✅；**項目數沒上限、FIFO 會卡住（D-1）** | C 解析器的未知漏洞 = S-b（O5）✅ 有列 |
| F-108b：擁有者 → Batman-P | — | 只存紀錄裡有雜湊的那份，**但靠人（D-7）** | 簽章紀錄 ✅ | 私有 ✅ | — | — |
| F-108c：公開 repo 的產物 → Batman-P workflow | 逐欄比對 run ✅ | 假的資料庫 ⚠️（實作時確認） | workflow 紀錄 | grype 以 `contents: read` 讀**私有 repo**；惡意 SBOM 加上 grype 漏洞 → 可讀 Batman-P（建議：掃描 job 用 `permissions: {}`；D-5 的修法也能縮小這個面） | **產物過期 → 長期紅或空掃（D-5）** | 只有 read 權限 ✅ |
| F-108d：Docker Hub、PyPI、apt → ots build → attest | digest 擋上游換內容（postgis、rabbitmq）✅ | **PyPI 與 apt 浮動，不需要 PR，attest 照樣證明（D-6）** | 來源證明 ✅ | 沒有秘密 ✅ | 限流 → 紅，用上一份 ✅ | build job 沒有 `id-token` ✅；只有 main 的 dispatch 才證明 ✅ |
| B9：燒卡（O2） | `gh attestation verify` 加 signer-workflow 與 source-ref ✅ | **驗證後到 `cp -a` 之間可以換檔；tar 以外的檔沒驗（D-3）**；舊的組合（D-9） | 印出驗了什麼 | 無秘密 | Sigstore 連不上 → 不燒（沒列，D-4） | **旁路條件太寬（D-4）**；`SUDO_USER` 為空（D-11） |
| B8 / p6 → 節點 T2（firstload） | — | 燒好之後再放進去的 tar = S-c ✅ | — | — | — | p6 的 tar 會在節點上以容器執行（B15）；O2 縮小了這個面，但前提是 D-3 修好 |
| B14 本體（節點） | 不變 | 不變 | 不變 | 不變 | 不變 | 不變 |

## 3. R-n 涵蓋

| R-n / 殘餘 | 本設計的影響 | 說明 |
|---|---|---|
| R39（客戶能驗證自己跑的是什麼） | **加強** | SBOM 加上 40 hex 的產生器 commit，客戶可以從更新包重跑。O1 不公開 SBOM，所以客戶要向擁有者索取，這要寫進 R39 的說明 |
| R79（開發用的信任不進客戶的建置） | **可能被削弱（D-4）** | 旁路應該只開給 bench；今天的非 bench 現役卡都可以走旁路 |
| R82（等同 root 的權利） | 加強，但有條件 | p6 的容器映像在節點上是有特權的程式碼。O2 有效的前提是 D-3 修好 |
| R100（資料缺漏時 fail-closed） | 不變 | firstload 的 UNVERIFIED 仍然 fail-open = S-c（#151）✅ 有列 |
| R115、R77 | 不變 | 更新包與 `MEMBERS` 不變 ✅ |
| §10-20 R-a | 不變（照實寫了） | SBOM 讓它看得見，但擋不住 |
| §10-20 R-c（證明的基礎設施） | **擴大** | O2 也依賴它，而且燒卡時要連網；§12 應在 R-c 加註 |
| §10-20 R-d（簽章電腦） | **變大** = S-b ✅ 有列、交給 O5；D-1 是 S-b 之外的**已知**缺口，必須修，不能算進 S-b |
| §10-20 R-e（分支保護） | **擴大** | Batman main 現在也是證明過的容器的來源；R-e 已經涵蓋三個 repo，加註即可 |
| S-b / S-c / S-d | 有列，有擁有者（O5、#151、#73），位置正確（§10-20） | 還缺 **S-e（D-6）**，以及「舊組合」（D-9） |
| S-a | 宣稱已關，但靠手動（D-7） | — |

## 4. 各 actor

- **被竄改的 CI build 或 action**：R-a 照實寫了。新的缺口：
  - D-1：經由 R18 讀到簽章電腦上的檔；
  - D-2：sbom-xenv 容器碰得到 `key-build` 和還沒上傳的產物。
- **送到簽章電腦的惡意 squashfs 或 boot.img**：
  - `..`、絕對路徑、重複名稱、稀疏檔都擋得住；
  - 萬用字元、項目數、FIFO 擋不住（D-1）；
  - mtools 的萬用字元（D-8）。
- **惡意的上游映像與 PyPI**：digest 擋得住 postgis 與 rabbitmq；PyPI 與 apt 擋不住（D-6）。
- **讀公開 repo 產物的 Batman-P workflow**：
  - token 只有 read，run 的過濾也正確；
  - 但產物會過期（D-5），而且 grype 對私有 repo 有讀取權（STRIDE 表）。
- **O2 燒卡檢查**：
  - `gh attestation verify` 的參數正確，和 `release_sign.py:366-367` 相同；
  - 驗證後換檔（D-3）、旁路條件（D-4）、`SUDO_USER`（D-11）都還沒處理。
- **本機無特權程序**：
  - 簽章電腦：暫存資料夾 0700、隨機名稱，可以；
  - 燒卡電腦：D-3。
- **我們自己的錯**：
  - 預檢 fixture 被重建（D-10）；
  - 現役映像不在報告範圍（D-5）；
  - S-a 靠人（D-7）。
- **實體取得、移除的成員、遠端攻擊者**：沒有新的入口。設計的判斷正確。

## 5. 第一輪安全發現是否真的關掉

| 第一輪 | v2 的處理 | 結論 |
|---|---|---|
| B-F1 / A-m3：R18 讓被竄改的建置碰到簽章電腦 | 版本檢查、列表、只抽一般檔、大小上限、S-b、O5 | **部分關掉**。結構對了，但「只抽一般檔」在 4.6.1 的預設行為下不成立，而且沒有抽完後的核對（D-1）。同一個機制已經到第二輪 → 適用 stop rule |
| B-F4：`ots-images` 的證明結構 | 拆成 build 與 attest；只有 main 的 dispatch 才證明；O2 的參數固定 | **關掉**（剩下的是 D-6，屬於另一個面） |
| B-F5 / A-M4：OTS 的讀者與標籤 | `docker tag`、T-OTS2 用實際的 `docker load` 加 awk、`profile.yaml` 是唯一寫入者 | **關掉** |
| B-F6 / A-M3：報告吃 fork PR 的產物 | 搬到 Batman-P，只讀 main 的 dispatch | **關掉**；新的問題見 D-5 與 STRIDE 的 F-108c |
| B-F7：`.grype.yaml` | `-c` 指定自己的設定檔 | **關掉** |
| B-F8：O1 的前提 | O1、O4 照實寫 | **關掉** |
| B-F9：S-a | 「只存紀錄裡有的那份」 | **宣稱關掉，但靠人**（D-7） |
| B-F12：暫存資料夾與 `repr` | R18 有自己的暫存資料夾、`finally`、訊號處理、`repr` | **關掉**（`c.tmp` 本身仍然不清，那是 #405 的事） |
| B-F15：T-S1 也要掃容器 SBOM | 三份都加了 | **關掉** |

## 6. 其他確認（沒有問題的部分）

- prior art（§1、§1a）在，結論和現成平台對照一致；syft 沒有 opkg cataloger 這一點引用了 A 的查證。沒有遇到專利，也照實寫了。
- 節點狀態走查（§6d）：T2、T8、S-p6、S-bench 都有列；本單不新增節點狀態。我同意。
- 實測（WSL 4.6.1）：
  - 產物裡沒有「擁有者不可讀」的一般檔；
  - 4554 個一般檔加總 455,070,370 bytes，900 MB 的上限合理；
  - 只有一個 setuid（`fping`）和一個字元裝置（`dev/console`），和設計 §2 一致。
