# #108 SBOM 設計 v3：審查 F（第三輪；重點：安全與信任鏈）

2026-12-14。審查對象：`C:\src\v203\Batman-108\docs\design\108-sbom-design-v3.md`（全文 740 行）、`108-ladders.mmd`、`108-prior-art.md`。
依據：brief-v3、擁有者全域規則「Design review」全節、`255-threat-model.md`（B9、B14、§9 R-n、§10-20）。
做法：先讀設計、程式、實機探測，自己形成看法，最後才讀第二輪 C、D（§6 逐條核對）。
唯讀：除本檔外沒有寫任何東西。WSL 只跑了 `id`、`command -v`、`dpkg -S`、`docker version`、`docker info`、`unsquashfs -version`，沒有 pull / run / build。

## 判定：APPROVE-WITH-CHANGES（含 2 個 design MAJOR）

- 結構本身我認為站得住：解析進容器、`sbom` job 與 `key-build` 分開、Batman-P 只掃自己存的 SBOM、燒卡「先複製、再驗證」、`ots/current`、旁路只開給 `BENCH_TRUST`。
- **F-1 是 design MAJOR**：簽章電腦上仍有一條「在主機上直接解析被簽映像」的路（R11 boot gate 用 mtools 讀 boot.img）。v3 宣稱「簽章電腦上不再直接執行任何 unsquashfs 或 mtools」、S-b「要同時有逃出容器的漏洞」，這兩句都不成立。
  - 這和 B-F1（第一輪）、D-1 / C-M3（第二輪）是**同一個機制**：被簽的映像在簽章電腦上被解析。依停止規則，這是第三輪仍有 design MAJOR。
  - 但請擁有者注意：問題出在**涵蓋範圍**（漏了一個呼叫點），**不是結構**。修法是把那一個呼叫點也放進同一個容器，再加一個「主機上不准執行解析器」的負向測試，不需要新機制（§1 F-1）。
- **F-2 是 design MAJOR**（v3 新加的機制，第一輪）：`batman-sbom-env` 的 digest 是經 PR 貼進來的一串 hex，沒有任何東西把它綁到「`sbom-env.yml` 在 main 上建出來的」那一份。而這個映像現在決定了 R9、R11、R16、R17、R18 的判定結果。同一份設計對 OTS 已經用了現成的做法（來源證明加 verify），這裡沒用。
- 另有 14 個 MINOR：9 個 design、5 個實作細節。

---

## 0. 我查證過的事實（原始輸出）

| # | 查什麼 | 結果 |
|---|---|---|
| E1 | 簽章端所有在主機上解析映像的地方 | `release_sign.py:260` `run("unsquashfs", "-cat", …)`（`rootfs_cat`；呼叫者 `:453` R9、`:495` R17、`:561` R11 eeprom、`:699` R16）；`:543` `run("unsquashfs", … "-d" …)`（R11 key gate）；**`:526` `run("sh", gate, "--img", …boot.img…)` → `check-boot-img-405.sh:60` `mdir -i "$img" -/ -b ::`、`:80` `mcopy -n -i "$img" "::/$1" …`** |
| E2 | boot gate 的 G1 能不能擋住被竄改的 CI | `boot-img-405.sh:15` `KEY=$here/boot-dev-key/dev-boot-key.pem`：開發用的 boot 私鑰就在 firmware repo 裡，CI 用它簽。R17 在還沒有 prod key 時接受 dev key（`release_sign.py` r17：`kind == "dev"` 只看 params）。所以 R-a 可以簽出一個能通過 G1、內容惡意的 FAT，再交給**主機上的** mdir / mcopy |
| E3 | 設計的宣稱 | `:141`「簽章電腦上不再直接執行任何 unsquashfs 或 mtools」；`:232` 只搬「R9、R11（key gate）、R17」；`:106` 只列三處；`:659` S-b「需要被竄改的建置，再加上能逃出容器的漏洞」；ladder `108-ladders.mmd:45-46`「unsquashfs / mtools bug → confined to the container」 |
| E4 | WSL 的 Docker | `docker version` → `29.8.1 api 1.56`；`docker info` → `SecurityOptions ["name=seccomp,profile=builtin","name=cgroupns"]`、`runc v1.5.1`、kernel `6.6.114.1-microsoft-standard-WSL2`、overlayfs；**沒有 AppArmor / SELinux，沒有 userns-remap**（`/etc/docker/daemon.json` 不存在） |
| E5 | 擁有者帳號 | `id -nG` → `<owner> docker`。`sudo -n true` → 要密碼 |
| E6 | 燒卡需要的 `gh` | WSL 的 login bash 裡 `command -v gh` 是空的，`gh.exe` 也不在 WSL 的 PATH；只有 Windows 有 `C:\Program Files\GitHub CLI\gh.exe` |
| E7 | key gate 在容器裡要用的工具 | `check-release-key-gate.sh:56` 用了 `xxd -r -p`；WSL `dpkg -S /usr/bin/xxd` → 套件 `xxd`（不在 `squashfs-tools`、`mtools`、`python3` 之內） |
| E8 | 卡上 OTS 的租戶資料夾名稱 | firstload `:110-115` `t=${imgdir%/images}; t=${t##*/}; g="batman-payload-$t"`；`deploy/ots/batman-payload-opentakserver.init`；`profile.yaml:121`「shipped in apps/opentakserver/」；`274-payload-converge.md:760` E21 的掛載是 `apps/opentakserver/…`。**實際名稱是 `apps/opentakserver/`，不是設計寫的 `apps/ots/`** |
| E9 | 戳記的既有讀法 | `scripts/lib/wbox-stamp.sh:5-6`「The stamp is EXTRACTED (unsquashfs -d), never `-cat`: a symlinked stamp must not be followed」；`build-ab-image.sh:122` 已經以 root 對同一份 rootfs 跑 `card_wbox_check … strict` |
| E10 | 燒卡今天怎麼寫 p6 | `build-ab-image.sh:220` `cp -a "$P6_PAYLOAD"/. "$MP6"/` |
| E11 | firmware workflow 的權限 | `release-build.yml:13-14` workflow 層級 `contents: read`；attest job `:40-43` 有 `id-token: write`、`attestations: write`；`build-firmware.yml:177-179` 的 `USIGN_*` 是 **step 層級**的 env |
| E12 | Batman 現有 workflow 有沒有 `packages: write` | `grep` 全部 workflow → 沒有。`sbom-env.yml` 會是第一個能推 ghcr 的 |

---

## 1. 發現

### F-1 MAJOR — design（安全，O5 / S-b）— R11 boot gate 仍在主機上用 mtools 解析被簽的 boot.img；「主機上不再解析」與 S-b 的敘述都不成立

**情境**
1. 被竄改的 release-build run（R-a），用 repo 裡公開的 dev boot key（E2）簽一個構造過的 FAT boot.img。
2. R2–R6 通過（它就是那個 run 證明的），R17 通過（還沒有 prod key）。
3. `r11_boot_gate`（`release_sign.py:526`）在**主機上、以擁有者身分**跑 `check-boot-img-405.sh`。G1 驗章通過後，`mdir` 與 `mcopy` 解析這個 FAT（E1）。
4. mtools（C 程式）只要有一個解析漏洞，就直接在簽章電腦上以擁有者身分執行程式碼。擁有者在 `docker` 群組（E5），所以等同 root。**完全不需要逃出容器。**

**證據**：E1、E2、E3。v3 自己的 ladder 把「mtools bug」畫在容器裡（`108-ladders.mmd:45`），但 §3.5 只搬了 key gate。

**為什麼是 MAJOR**
- O5 是擁有者的決定：「簽章電腦上的解析要隔離執行」。v3 只做到一部分，卻寫成全部做到。
- §10-20 的 S-b 會照 v3 的錯誤敘述寫進威脅模型（§12）：擁有者會以為這條路需要兩個漏洞，實際上只要一個。
- 這不是今天才變壞的（boot gate 是 #405 既有的），但本單宣稱關掉了它。

**修法**（不需要新機制）
1. boot gate 的 G3 以後（mdir / mcopy 那一段）改在同一個 `batman-sbom-env` 容器裡跑，用和 key gate 一樣的方式：gate 腳本從 commit 取出、以唯讀掛載。G1 與 G2（只雜湊、驗章）可以留在主機上。映像要加 `openssl`，或者把 G1 與 G2 留在主機上。
2. `rootfs_cat` 這個函式本身改走容器，四個呼叫者（R9、R17、R11 eeprom、R16 `:699`）一次一起搬。§3.5 把 R11 eeprom 與 R16 寫出來。
3. **負向測試 RS-NOHOST**：讓 RS 全套在一個 PATH 上跑，PATH 裡的 `unsquashfs`、`mdir`、`mcopy` 都是一被執行就寫記號、回 99 的假程式，跑完必須沒有記號。
   - 負對照：今天的程式（以及照 v3 文字實作的程式）會碰到 `mdir` 那個假程式，記號出現。
4. 修正 §3.0、§11、ladder L8、S-b 的敘述。

**給停止規則的建議**：三輪的共同點，是「有一條在主機上解析被簽資料的路被漏掉」（B-F1：整條 R18；D-1：萬用字元帶出連結；F-1：boot gate）。結構本身（容器隔離）我認為是對的，現成的做法也就是這個。缺的是一道**由構造保證**的檢查（上面的 RS-NOHOST），而不是逐一列舉。所以請擁有者決定的是：接受這個修法加測試，凍結；還是要重新設計結構。我的建議是前者。

### F-2 MAJOR — design（安全、介面 F-108f「誰寫得到」）— `sbom-env.digest` 沒有綁到 `sbom-env.yml` 在 main 上的輸出；而這個映像決定 R9、R11、R16、R17、R18 的判定

**情境**
- 設計（`:122-125`）：`sbom-env.yml` 在 main 手動觸發、推到 ghcr，「推好之後，以 PR 把 digest 寫進 `scripts/sbom-env.digest`」。`--prepare`（`:135`、ladder `:21`）只是 `docker pull …@digest`。
- 沒有任何東西檢查「這個 digest 是 `sbom-env.yml` 在 main 上建出來的」。
  - 能推 ghcr 的：擁有者的 token（代理程式平常就用它），以及之後任何有 `packages: write` 的 workflow（E12：這是第一個）。
  - 實際會發生的錯：代理程式在 WSL 本機建了映像、推上去，PR 裡附它的 digest。審查者看到的只是一串 hex，沒辦法判斷。
- 結果：CI 與簽章端都用這個映像，所有比對都「一致」，沒有任何一道會紅。
- 而這個映像現在是簽章檢查的可信基礎：R9（channel、bench）、R11 key gate（發版根金鑰 = 釘住的 R）、R16、R17、R18 的判定都是它算出來的（§3.5 `:232`）。
  - 一個不對的映像可以讓這幾列對任何輸入都回「通過」；
  - 也可以帶一個逃出容器的 exploit，在擁有者 root 等級的 dockerd 上執行（S-b 的那一半，由我們自己送進去）。
- STRIDE `:456` 寫「冒充映像：digest 擋」，對 ghcr 被換是對的；但對「digest 本身從哪來」沒有答案。§6 擁有權寫「唯一的寫入者 `sbom-env.yml`」，但沒有任何機制強制這一點。

**修法**（設計裡已經有的做法，照 OTS 那一套）
- `sbom-env.yml` 推完後，用 `actions/attest-build-provenance`（`subject-name` 加 `subject-digest`，`push-to-registry`）做來源證明；只在 main 的 `workflow_dispatch` 做。
- `--prepare`、firmware 的 `sbom` job，以及 Batman 的 PR CI（改到 `sbom-env.digest` 的 PR）都要跑：
  ```
  gh attestation verify oci://ghcr.io/winson3qq/batman-sbom-env@<digest> --repo winson3QQ/Batman --signer-workflow winson3QQ/Batman/.github/workflows/sbom-env.yml --source-ref refs/heads/main --deny-self-hosted-runners
  ```
  另外確認觸發事件是 `workflow_dispatch`（同 A13）。不通過 → rc 2 或紅。
- 把 S-e 的範圍加上「我們自己建的 `batman-sbom-env`」。

**測試**：RS-PREP4、T-CI6：一個本機建、推上去、沒有證明的 digest → `--prepare` rc 2，PR CI 紅。負對照：拿掉 verify → 被接受。

### F-3 MINOR — design（安全：殘餘的敘述）— B-iso 保護的是主機，不是判定；`docker` 群組讓燒卡電腦上的「同一使用者程序」等同 root

1. **被攻破的解析器會讓判定說謊**。解析器的漏洞被觸發之後，攻擊者控制那一次容器的 stdout，可以讓 R9、R11、R16、R17、R18 回傳任何結果。例如 R18 回傳 CI 那份 SBOM（攻擊者自己做的，當然知道內容），或讓 key gate 說 R 是對的。
   - 這要先有 R-a，而 R-a 已經被接受（§10-20 到 v3.0），所以不是新的漏洞。
   - 但 §6f 的 B-iso 列與 ladder 的結束句（「release_sign 以為……實際上能證明的也就到這裡」）都沒寫。要補一句：「被攻破的解析器 → 這幾列的判定不可信；歸在 R-a」。
2. **同一使用者的程序**。§11 寫：
   - 「簽章電腦上：沒辦法改容器的輸入，因為輸入以唯讀掛載」——`:ro` 只擋容器，擋不住以擁有者身分跑的程序；而那個程序在 `docker` 群組，就是 root（E5）。
   - 「燒卡電腦上：可以改他自己的檔，但驗證的是 root 的那一份副本」——今天的燒卡電腦也是同一台 WSL、同一個帳號。同一使用者程序可以 `docker run -v /:/h` 拿到 root，然後改 root 的副本。

   **修法**：
   - 照實寫：「對以同一使用者身分執行的程序，在擁有者的 WSL 上，這兩道都沒有作用（`docker` 群組 = root）；只擋其他 uid。」
   - 列一條殘餘 **S-f**：簽章或燒卡電腦上，操作者帳號等於 root → 歸 R-d / #514，燒卡電腦也一樣。
   - 在 #514 的需求寫上：簽章帳號不在 `docker` 群組，改由專用帳號或 rootless 模式執行容器。

### F-4 MINOR — design（安全，B9 TOCTOU）— 「來源是連結 → 拒絕，再 `cp --no-dereference`」是先檢查、再使用：D-3 的時間差換了位置，而且 root 的 `chmod 0444` 會跟著連結走

**情境**（`:289`）
- root 先檢查來源不是連結；同一使用者程序在檢查之後、`cp` 之前，把來源換成連結：
  - 指向 `/etc/shadow`：`cp --no-dereference` 抄出一個連結，root 的 `chmod 0444 <副本>` 會跟著連結走，結果 `/etc/shadow` 變成任何人都能讀。
  - 指向使用者自己的檔 F：`gh` 驗證、SHA 比對、解開，三步都會跟著連結讀 F。在比對之後、解開之前換掉 F，沒驗過的 tar 就進了 p6。
- 在擁有者的 WSL 上，這個程序本來就等於 root（F-3），所以實際多出來的風險很小。但在不在 `docker` 群組的燒卡電腦上，這是本機提權。而且 D-3 想關的那條路其實還開著。

**修法**：
- 檢查的是**副本**，不是來源：root 用 `O_EXCL` 建立新檔，把來源的**內容**讀進去（例如 `cat -- "$src" > "$dst"`，或用 `cp --dereference` 寫進新檔）；
- 接著斷言 `[ -f "$dst" ] && [ ! -L "$dst" ]`，之後才 `chmod`；
- 後面每一步都只用 `$dst`。

**測試 T-O2g**：在檢查與複製之間，用測試鉤子把來源換成指向一個 root 擁有、mode 0600 的檔的連結 → 那個檔的 mode 不變；p6 上的內容 = 驗過的那一份，或拒絕。負對照：照 v3 文字的「檢查來源」寫法 → mode 被改。

### F-5 MINOR — design（安全測試缺口）— 燒卡解開 tar 的規則沒有任何測試列；硬連結沒寫

- §3.8 第 5 步寫了規則（只能在 apps 底下、不接受絕對路徑、`..`、連結、特殊檔），但 §13 的 T-O2a–f 沒有一列測它。
- root 在燒卡電腦上解開一個「被證明過但內容惡意」的 tar（例如 main 的 `ots-images` 被攻破），寫到哪裡由 tar 決定。
- 規則也沒提**硬連結**（例如 `x` 硬連到 `/etc/…`，再由後面的成員寫進 `x`）。
- 現成做法：Python 3.12 的 `tarfile` 加 `filter="data"`（PEP 706），它會拒絕絕對路徑、`..`、往外的連結與硬連結、特殊檔，並去掉 setuid。這比自己解析 `tar -tv` 的輸出好，後者正是 `-lln` 那一類的問題。
- **測試 T-O2h**：一組惡意的 tar（`../x`、`/x`、連結再寫穿、硬連結到外面、字元裝置、setuid、不在 `apps/opentakserver/` 底下的成員），每一個都要被拒，p6 外面沒有任何檔被改。負對照：直接 `tar -x` → 寫到外面去。

### F-6 MINOR — design（介面 C8）— 租戶資料夾是 `apps/opentakserver/`，不是 `apps/ots/`

- 設計 `:272`、`:298`、`:304`、`:385`、§6d 都寫 `apps/ots/`，而且解 tar 的規則是「成員只能在 `apps/ots/` 底下」。
- firstload 用資料夾名稱推出 guardian 的名字（E8）。照設計做，會去找 `batman-payload-ots`，但它不存在，所以 guardian 永遠不會 enable，OTS 起不來。
- 另外，節點上的容器掛載的是 `apps/opentakserver/*`（E21），golden refresh 也認這個名字。
- **修法**：C8 寫明 `apps/opentakserver/`，並引用 firstload 第 115 行與 profile 的 `tenant:`。T-OTS6 會抓到，但也應該在 CI 加一條：`p6-ots.tar` 的頂層資料夾 = `profile.yaml` 的 `tenant`（T-OTS7，負對照：改名 → 紅）。

### F-7 MINOR — design（介面：同一個戳記有兩個讀者，規則不同）— 旁路的戳記用「容器裡的 `-cat`」讀，和既有的 `card_wbox_check` 衝突

- 既有的規則（E9）明說「戳記要抽出來讀，**不准** `-cat`」。而 `build-ab-image.sh:122` 已經用這個規則讀了同一份戳記（strict，讀不到就拒絕）。
- v3 `:303` 另外用 `-cat`、在容器裡讀，結果燒卡電腦也要裝 Docker 和 `batman-sbom-env`（§4 沒有這一列）。兩個讀者對「連結的戳記」可能得出不同結果。
- D-4 的修法本來就是「用 `wbox-stamp.sh` 的同一種讀法」。
- **修法**：擴充 `card_wbox_check`，讓它把 `BATMAN_BENCH_TRUST` 一起傳回來，旁路只看這個結果。
- 測試 T-O2b 不變，再加「戳記是連結 → 旁路拒絕」。

### F-8 MINOR — design（介面、擁有權）— 簽章端用的是哪一份 `sbom-env.digest` 和產生器：pin 的，還是本機 checkout 的

- CI 從 firmware 的 Batman pin 取 digest（`:208`）。簽章端「產生器取自 R8 驗過的 pin」（`:234`），但 digest、`--prepare` 拉的是哪一份，沒有寫。
- §4 `:329`「CI 與簽章端同時換」只有在兩邊都讀 pin 時才成立。
  - 若簽章端讀本機的 main：Batman 換了 digest、firmware 還沒升 pin 的那段時間，`metadata.tools` 裡的 digest 會不同，R18 每一次都拒（fail-closed，但擁有者看到的是「R18 不同」，會誤以為 CI 不可信）。
- **修法**：寫明簽章端的 digest、`image_sbom.py`、gate 腳本全部用 `git show <pin>:…` 取；`--prepare --commit <C>` 拉那個 pin 的 digest。
- 測試 RS-PREP5：pin 的 digest 和本機 main 的不同 → 用 pin 的。負對照：讀本機的那份 → R18 拒。

### F-9 MINOR — design（負對照）— D-12 只關了一部分：好幾個安全列的負對照還是「—」

- T-O2c（`SUDO_USER` 空 → 拒）、T-O2e（Sigstore 不回應 → 拒，不自動改走旁路）、T-S1（不含秘密）、RS-FIELD1（不碰 YubiKey）、T-CVE2，都是「—」（`:714`、`:717`、`:724`、`:726`、`:728`）。§11 `:665` 卻寫「每一列都寫明」。
- 各補一個：
  - T-O2c：拿掉檢查 → 驗證以 root 的 `gh` 執行（記錄執行的 uid）；
  - T-O2e：把拒絕改成退回旁路 → 燒了；
  - T-S1：在 fixture 裡放一個假秘密的 canary → 掃描必須抓到；拿掉掃描 → 綠；
  - RS-FIELD1：用一個會記錄呼叫的假 PIV signer → 呼叫次數必須是 0；改成呼叫 `sign()` → 1；
  - T-CVE2：拿掉 rc 檢查 → 綠。

### F-10 MINOR — design（基準文件、殘餘的擁有者）— R-c、R-e 的加註沒有帶進 §12；S-e 沒有擁有者

- D 的 R-n 表（第二輪）指出：O2 讓 R-c（證明的基礎設施）擴大，因為燒卡也要連 Sigstore；Batman main 變成「被證明的容器」與 `batman-sbom-env` 的來源，R-e 也擴大。v3 §12 對 `255-threat-model.md` 的修改清單沒有這兩項。
- S-e 的處理寫「由 PR 審查與 CVE 報告發現」，沒有擁有者（人或 issue）。範圍也該加上 `batman-sbom-env`（F-2）、snapshot 的時間點、grype 的版本。
- **修法**：§12 加這兩條加註；S-e 指定擁有者並寫清範圍。

### F-11 MINOR — design（`--record-field` 會不會誤導）

- `field/<BATMAN_VERSION>/` 以戳記裡的版本當鍵。若同一個版本字串記了兩份不同的更新包，會覆蓋或衝突。這個更新包來自擁有者手上，沒有證明。
- 「未證明」只寫在旁邊的一行，SBOM 一被複製出去，標記就沒了。
- 報告無法說明哪些節點真的在跑這一版（R13：節點的回報只是聲稱）。
- **修法**：
  - 紀錄要帶：payload、rootfs、boot 的 SHA-256，產生器的 commit，env 的 digest；
  - 同一路徑已存在 → 拒絕（照 `record()` 的 `exist_ok=False`）；
  - 「未證明」寫進 SBOM 本身（例如 `metadata.properties`）；
  - 報告寫「擁有者宣告是現場版本」。
- 測試 RS-FIELD2：同一個版本記第二次 → 拒絕。負對照：照現在的寫法會覆蓋。

### F-12 MINOR — 實作細節 — `docker run` 參數的幾個缺口（B-iso）

這些都不改結構，各附測試。
1. **`--pull never`**：不加的話，`docker run` 在映像不在時會**自己去拉**，E0 這個狀態根本出現不了。RS-PREP1–3 用的是「假的 docker」，這個測試替身沒有實作 Docker 真實的自動拉取行為，所以會隱藏問題。要在真的 Docker（WSL）上跑一次 RS-PREP1。
2. **`--mount type=bind,…,readonly` 取代 `-v`**：用 `-v` 時，來源不存在，dockerd 會以 root 建一個同名的資料夾。
3. **`--log-driver none`**：預設的 json-file 會把 stdout 以 root 寫到主機磁碟，而且沒有大小上限。被攻破的解析器可以用這個把 WSL 的磁碟塞滿；斷電時這個檔也不會被刪。
4. tmpfs 加 `noexec`。
5. stdout 與 stderr 要有上限；印給擁有者看的任何容器輸出（rc 1 的原因、「第一個不同的 bom-ref」與它的值），都由**主機端**的 `sbom_run.py` 做 `repr` 並去掉控制字元，不能信任容器裡的 `repr`。另外 `:134`「只取 stdout 與 rc」和 `:149`「stderr 每條原因一行」互相矛盾。
6. `/g` 掛一個只放產生器（和 gate 腳本）的專用資料夾，不要掛整個 `c.tmp`。
7. T-ISO 加一列：`/proc/self/status` 的 `NoNewPrivs: 1`、`Seccomp: 2`。WSL 沒有 AppArmor（E4），所以 seccomp 是唯一的系統呼叫過濾。

### F-13 MINOR — 實作細節 — `batman-sbom-env` 沒有 key gate 要用的 `xxd`

- key gate `:56` 用 `xxd`（E7）。映像只裝 `squashfs-tools`、`mtools`、`python3`（`:120`）。⚠️ 推論：`ubuntu:24.04` 的基底映像沒有 `xxd`。
- 結果：每一次 `rel` 簽章，R11 都會因為「不是 R」或找不到指令而拒絕。這是 fail-closed，但會擋住發版。
- 如果照 F-1 把 boot gate 搬進來，還要加 `openssl`。
- 測試 RS-R11-rel：在容器裡，對一個 rel 的 fixture 跑 key gate → ok。

### F-14 MINOR — 實作細節 — `needs: [build, sbom]` 與證明的來源

- 如果 `sbom` job 放在 `build-firmware.yml`（PR 建置也要跑），`release-build.yml` 的 `needs` 指不到被呼叫的 workflow 裡面的 job。這時 attest 只需要 `needs: build`，而 R11 lint 的「`needs` 包含 `sbom`」這條規則的形狀就要改。
- attest job 要寫明：`sbom.cdx.json` 只從 `sbom` job 的產物取；`firmware-<board>` 產物裡若有同名的檔 → 紅。否則被竄改的 build job 可以塞一份（R18 會擋，但 CI 那一層的保證就沒了）。
- 測試 T-CI5 加 actionlint。

### F-15 MINOR — 實作細節 — 燒卡電腦第一次用、與幾個依賴

- `gh` 在擁有者的 WSL 不存在（E6）；`sudo -u` 時的 PATH 是 sudoers 的 secure_path。結果第一次燒卡一定被拒。§4 要加「燒卡電腦第一次用」這一列（`gh`、Batman-P 的 clone）。
- `ots/current` 從哪一個 Batman-P clone 讀，要寫明；先 fetch，並印出 `current` 的 commit 日期。
- `ots-record` 更新 `current` 時，必須比現在那一組新（防止退回）。
- 燒卡電腦磁碟滿（多 GB 的副本）→ rc 1，訊息要說明。

### F-16 MINOR — 實作細節 — CVE 報告的「不明」不能顯示成「乾淨」（R80）

- grype 的輸出只列出漏洞，分不出「比對到了，但沒有漏洞」和「根本沒比對到」。所以「掃不到的數」與「有識別碼的元件全部對不到」都量不出來。T-CVE1 只在第一次跑時看一次。
- **修法**：每次執行都掃一份 commit 進去的 canary SBOM，裡面有一個只帶 CPE、已知有 CVE 的元件，加上一個 `pkg:golang` 的元件；兩個都必須報出那個 CVE，否則紅。
- checkout 加 `persist-credentials: false`，跑 grype 的那一步不帶 token。
- 測試 T-CVE6；負對照：把 canary 的 CPE 弄壞 → 紅。

---

## 2. 各 actor

- **被竄改的 CI build 或 action（R-a）**
  - 碰得到 `key-build`：本來就碰得到（`build-firmware.yml:197`，既有）。
  - 碰不到 `id-token`：workflow 層級只有 `contents: read`（E11），只有 attest job 有 `id-token`，而 attest job 只跑釘住的 action。✅
  - 碰不到 `sbom` job 的環境：`permissions: {}`、不同的 VM。✅
  - 能碰到簽章電腦：只能透過被證明過的產物。
    - 進容器的 unsquashfs 路線：✅；
    - **主機上的 mtools 路線：❌（F-1）**；
    - 讓判定說謊：歸在 R-a（F-3）。
- **惡意的 squashfs / boot.img 在容器裡被解析**
  - 管道：stdout、stderr、rc、時間、**Docker 的 json-file 記錄檔**（F-12），以及 `/g`、`/in` 兩個唯讀掛載。沒有網路、沒有 socket、沒有家目錄。
  - 要逃出容器，需要 runc 1.5.1 或 WSL 6.6 核心的漏洞，而且要通得過 builtin seccomp。沒有 AppArmor、沒有 userns（E4），所以逃出之後是主機上 uid 65534、沒有 capabilities，還要再一個提權才是 root。參數基本足夠，補上 F-12 即可。
  - `docker` 群組等同 root：照實寫了（簽章電腦），但沒有延伸到燒卡電腦與「同一使用者程序」（F-3）。
- **`batman-sbom-env` 的供應鏈**
  - 基底以 digest 釘、apt 用 snapshot：✅。
  - ghcr 內容被換：digest 擋 ✅。
  - **誰能產生一個會被接受的 digest：沒有綁定（F-2）**。
- **燒卡的「先複製、再驗證」**
  - 結構對；檢查的對象錯了（F-4）。
  - 解 tar 沒有測試、沒提硬連結（F-5）。
  - 資料夾名稱錯（F-6）。
  - `SUDO_USER` 空 → 拒 ✅（負對照缺，F-9）。
  - `ots/current` 防退回 ✅（單調性與 clone 新不新，F-15）。
  - 旁路只開給 `BENCH_TRUST` ✅，但讀法和既有規則衝突（F-7）。
- **Batman-P 報告**
  - 只讀自己的 repo ✅；沒有 token 外流（F-16 的 `persist-credentials` 是補強）。
  - 「不明」的量法（F-16）。
- **`--record-field`**：不簽章、不碰 YubiKey ✅；會不會誤導見 F-11。
- **我們自己的錯**
  - 本機推的 env 映像（F-2）；
  - pin 與本機的 digest 不一致（F-8）；
  - 資料夾名稱（F-6）；
  - 映像少工具（F-13）。
- **遠端攻擊者、被移除的成員、實體取得**：沒有新的入口，設計的判斷正確。

## 3. STRIDE（每個邊界 / 流）

| 邊界 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| F-108a CI → 擁有者（B14 上游） | R2–R6 ✅ | 只改 SBOM → R18 ✅；一起換 → R-a；build 產物塞 SBOM（F-14） | 雜湊進紀錄 ✅ | 產物 5 天公開（O1 照實寫） | 產生器或 ghcr 失敗 → 出不了版（刻意的） | `sbom` job `{}` ✅；`id-token` 只在 attest ✅ |
| F-108a′ / B-iso（簽章電腦上的容器） | — | 萬用字元、連結 ✅（D-1 關）；**被攻破的解析器會讓 R9/11/16/17/18 說謊（F-3，歸 R-a）** | 拒簽訊息 | 沒有網路、沒有家目錄 ✅；輸出要由主機端淨化（F-12） | tmpfs、mem、pids 有上限 ✅；json-file 記錄檔沒上限（F-12） | 逃出容器 = S-b ✅；**主機上的 mtools 不需要逃出（F-1）** |
| F-108f `batman-sbom-env` → CI、簽章電腦 | **digest 的來源沒有證明（F-2）** | ghcr 被換 → digest 擋 ✅ | `sbom-env.digest` 的 git 歷史 | 無秘密 ✅ | ghcr 不回應 → rc 2；PR 建置也紅（F-15 的類別） | 映像在擁有者 root 等級的 dockerd 上執行（F-2、F-3） |
| F-108b 簽章 → Batman-P | 只寫 R18 過的那份 ✅（D-7 關） | 程式寫入 ✅ | `record.json` 雜湊 | 私有 ✅ | — | — |
| F-108b′ `--record-field` → `field/` | 沒有證明（照實標了） | 同版本覆蓋（F-11） | 缺 payload 雜湊（F-11） | 私有 | — | 不碰 YubiKey ✅ |
| F-108c Batman-P → grype（資料庫） | 只讀自己的 repo ✅ | 假的資料庫 ⚠️ | workflow 紀錄 | token 留在 `.git/config`（F-16） | 下不到 → 紅 ✅；「沒東西」= 紅 ✅ | `contents: read` ✅ |
| F-108d 上游 → `ots-images` → `ots-record` | digest、`--require-hashes` ✅（D-6 關） | 我們升級時釘錯 = S-e（缺擁有者，F-10） | 來源證明加 `ots-record` ✅ | 無秘密 | 上游拒絕 → 紅 ✅ | build job 沒有 `id-token` ✅ |
| B9 燒卡 | verify、`workflow_dispatch`、`current` ✅ | **檢查來源而不是副本（F-4）**；解 tar 沒有測試（F-5） | 印出驗證結果 | — | Sigstore 不回應 → 拒 ✅；第一次用沒有 `gh`（F-15） | root 的 chmod 跟著連結走（F-4）；旁路只開給 `BENCH_TRUST` ✅；讀法衝突（F-7） |
| p6 → 節點 T2 | — | 卡燒好之後再放進去的 = S-c ✅ | firstload.log | — | 資料夾名稱錯 → guardian 不會 enable（F-6）；dockerd 27.3.1 的讀者 = T-OTS6 ✅ | p6 上的映像會在節點上以容器執行（R82） |

## 4. R-n 與殘餘

| R-n / 殘餘 | 影響 | 說明 |
|---|---|---|
| R39（客戶能驗證自己跑的是什麼） | 加強 | 產生器 commit 加 env digest 讓客戶能重跑；O1 不公開，要向擁有者索取 |
| R79（開發用的信任不進客戶建置） | 保持 | 旁路只開給 `BENCH_TRUST` ✅（讀法見 F-7）；R9 仍拒 bench |
| R80（不明不能顯示成 OK） | **風險** | 「掃不到」量不出來（F-16） |
| R82（等同 root 的權利） | 加強 | p6 的映像由機器驗過；前提是 F-4、F-5 |
| R100（資料缺漏時 fail-closed） | 不變 | firstload 的 UNVERIFIED = S-c（#151）✅ |
| R13、R77、R115 | 不變 | 節點端不改、`MEMBERS` 不變 ✅ |
| §10-20 R-a | 不變 | 被攻破的解析器讓判定說謊，也歸在這裡（F-3，要寫明） |
| §10-20 R-c | **擴大** | 燒卡依賴 Sigstore；§12 沒加註（F-10） |
| §10-20 R-d | 縮小，但敘述錯 | S-b 的前提「要逃出容器」對 boot gate 不成立（F-1）；同一使用者 = root（F-3，S-f） |
| §10-20 R-e | **擴大** | Batman main 是 `batman-sbom-env` 與 OTS 那一組的來源；§12 沒加註（F-10） |
| S-a | 關 ✅ | `record()` 由程式寫；RS-REC1 有負對照 |
| S-b | 有名字、有擁有者（#514）、有位置 | 敘述要改（F-1） |
| S-c | ✅ #151 | — |
| S-d | ✅ #73 | — |
| S-e | 有名字、有位置，**沒有擁有者** | 範圍要加 env 映像、snapshot、grype（F-10） |
| S-f（建議新增） | — | 操作者帳號在 `docker` 群組 = root，簽章與燒卡電腦都一樣 → R-d / #514（F-3） |

## 5. 生命週期與節點狀態（補充）

- §4 缺的列：
  - 燒卡電腦第一次用（`gh`、Batman-P clone；F-15）；
  - 燒卡工具降版（舊版 `build-ab-image.sh` 仍收 `P6_PAYLOAD`、`cp -a`）：可以接受，因為操作者是被信任的，但要有這一列；
  - 燒卡電腦磁碟滿；
  - pin 與本機的 digest 不一致（F-8）；
  - PR 建置時 ghcr 不回應。
- 節點狀態（§6d）：T2、T8、F6、S-p6、S-bench 都有列，本單不新增節點狀態，我同意。唯一的問題是 T2 那一列的前提：資料夾名稱（F-6）。

## 6. 第二輪的安全發現，v3 是否關掉

| 第二輪 | v3 的處理 | 判定 |
|---|---|---|
| D-1 / C-M3：萬用字元帶出連結；chmod 跟著連結走 | 容器、`-no-wildcards`、`-lln` 檢查、`lstat` 剛好等於清單、`O_NOFOLLOW`；容器裡不 chmod | **關掉**（就那條路）。但同一類「主機上解析」還有 boot gate（F-1）；R16、R11 eeprom 要靠 `rootfs_cat` 一起搬，§3.5 要寫明 |
| D-2 / C-M7：在握有 `key-build` 的 job 裡跑沒釘住的容器 | 獨立 `sbom` job、`{}`、不帶 secret、唯讀掛載、digest；lint | **關掉**。`needs` 的形狀與 SBOM 的來源見 F-14 |
| D-3 / C-M4：驗證之後被換；p6 的其他檔沒驗 | 整棵樹打包成 `p6-ots.tar` 做證明；複製到 root 的地方再驗 | **大致關掉**：結構對，但寫成「檢查來源」（F-4）；同一使用者在 `docker` 群組時擋不住（F-3）；解 tar 沒有測試（F-5） |
| D-4：旁路條件太寬 | 只開給 `BENCH_TRUST`；讀不到就拒 | **關掉**（fail-closed）。讀法和既有的 `wbox-stamp` 規則衝突（F-7） |
| D-5 / C-M1：報告讀會過期的產物；現場不在範圍 | 讀 Batman-P 的 `releases/`、`field/`、`ots/` | **關掉**。「不明」的量法見 F-16 |
| D-6：PyPI 與 apt 浮動 | `--require-hashes` 加 snapshot；S-e | **關掉**；S-e 缺擁有者（F-10） |
| D-7：S-a 靠人 | `record()` 自己寫 | **關掉** |
| D-8：mtools 的萬用字元 | 產生器：名字的正規式、`mcopy` 到 stdout | 產生器那一側**關掉**；主機上的 boot gate 沒動（F-1） |
| D-9 / C-m3：可以退回舊的一組；觸發事件 | `current`、`--allow-older-ots`、檢查 `workflow_dispatch` | **關掉**；`current` 本身的單調性見 F-15 |
| D-11：`SUDO_USER` 空 | 拒絕 | **關掉**（負對照缺，F-9） |
| D-12：負對照多半是「—」 | 大部分補了 | **部分**（F-9） |
| D-13：生命週期缺欄、缺依賴列 | 補了 | **大致關掉**（還缺的列見 §5） |
| C-M5：tar 的讀者是 dockerd 27.3.1 | T-OTS6 bench 實機 | **關掉**（以待做的測試列存在、寫明誰做） |
| C-M6：fixture 不可攜 | 以二進位 commit、xz、同一個映像 | **關掉** |
| C-m1：環境錯誤被當成拒簽 | rc 2 的對應、T-G8 | **關掉** |
| C-m2：`ref` 與 `digest` 不一致 | 讀映像 config 裡的版本比對 | **關掉**（⚠️ postgis 映像的 config 裡有沒有 `POSTGIS_VERSION`，由 T-OTS1 確認） |

## 7. 結論

**APPROVE-WITH-CHANGES。** 有兩個 design MAJOR：
- **F-1**：屬於「簽章電腦上解析被簽映像」這個機制，這是它的第三輪 → 依停止規則交回擁有者。我的建議：結構不動，搬 boot gate 加 RS-NOHOST 測試，就可以凍結。
- **F-2**：v3 新加的機制，第一輪 → 照 OTS 的做法補上來源證明。

MINOR 裡：
- F-3 到 F-11 是 design，凍結前要改設計文字；
- F-12 到 F-16 是實作細節，各自帶著上面寫的測試，放進實作 PR 的檢查清單。
