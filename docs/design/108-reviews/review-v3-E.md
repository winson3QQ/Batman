# #108 SBOM 設計 v3：第三輪審查 E

審查者 E（獨立、對抗式）。2026-12-14。
審查對象：`C:\src\v203\Batman-108\docs\design\108-sbom-design-v3.md`（全文 739 行），加上 `108-ladders.mmd`、`108-sbom-states.svg`、`108-prior-art.md`。
依據：`brief-v3.md`、擁有者全域規則〈Design review〉、`REVIEW.md`、`255-threat-model.md`（§2、§5.6、§9、§10-20）。

**判定：APPROVE-WITH-CHANGES。** 有 3 個 design MAJOR（E-1、E-2、E-3）。

結構本身站得住：
- 簽章端的解析搬進同一個 digest 的容器；
- `sbom` job 和握有 `key-build` 的 build job 分開；
- CVE 報告改讀 Batman-P 存起來的 SBOM；
- 燒卡改成「複製 → 驗證 → 解開」；
- OTS 的上游以 digest 與雜湊釘住。

第二輪的 13 個 design MAJOR 裡，11 個已經真的關掉（§5）。

**停止規則要注意**：
- E-1 屬於「OTS 的讀者測試」，E-2 屬於「CVE 報告」，這兩個機制在第一、二輪都有 design MAJOR。依規則，作者要停下來，把它們交回擁有者。
- 我的判斷：這兩項都是**介面和真實的讀者、真實的產物對不上**，用 grep 加上讀程式碼就查得到。它們不是結構選錯了：修法不換結構，只要改一個格式、補幾個讀者列、加一個輸入格式。所以我不建議重做既有做法調查。要不要照這個方式處理，由擁有者決定。
- E-3 屬於 v3 才新增的隔離容器，這是它的第一輪。

---

## 0. 我實際查過的東西（唯讀）

| 查什麼 | 指令或檔案 | 結果 |
|---|---|---|
| 真 rootfs 的允許清單（§3.3 第 4 條） | WSL `/tmp/rf108`：用 `comm` 比對所有一般檔和所有 `.list` 的聯集 | 不在任何 `.list` 裡、也不在 `usr/lib/opkg/` 底下的檔，**只有** `etc/batman-build`、`etc/batman-patch-witness` ✅。`info/` 裡有一個副檔名不在清單上的檔：**`dockerd.prerm-pkg`**（→ E-5） |
| 真 rootfs 的檔名 | `find /tmp/rf108 -name '* *'` | 有含空白的檔名，例如 `usr/share/alsa/ucm2/NXP/iMX8/Librem_5_Devkit/Librem 5 Devkit.conf`（一般檔）（→ E-5） |
| `-lln` 的格式、各類型的數量 | `unsquashfs -lln fw50/art/root.squashfs` | 4.6.1。共 5746 行：`-` 4554、`d` 457、`l` 734、`c` 1。`usr/bin/[`、`[[` 都是連結 ✅。一般檔都有擁有者的讀取權限，資料夾都是擁有者 `rwx`，所以非 root 抽檔讀得到 ✅。`usr/bin/fping` 是 setuid（tmpfs 用 nosuid，沒有影響） |
| 壓縮方式 | `od -j20 -N2` | `4` = xz ✅ |
| boot.img 的檔名 | `mdir -b -/ -i boot.img ::` | 全部符合 `^[A-Za-z0-9._/-]+$`（不符合的有 0 個）✅；`start4*.elf`、`fixup4*.dat` 各 3 份 ✅ |
| mcopy 輸出到 stdout | `man mcopy:54` | 「檔名 `-` 代表標準輸入或標準輸出」✅ |
| WSL 的 Docker | `docker version`、`context`、`info` | 29.8.1，使用本機的 `/var/run/docker.sock`（不是 Docker Desktop）✅；`sec=[seccomp builtin, cgroupns]`，**沒有 AppArmor**；cgroup v2；帳號在 `docker` 群組 ✅ |
| 容器裡有沒有 `xxd` | WSL：`dpkg -S /usr/bin/xxd` → 套件 `xxd` | 在 Ubuntu 24.04 裡，`xxd` 是一個獨立的選用套件。容器只裝 `squashfs-tools mtools python3`（§3.0）→ ⚠️ 推論容器裡沒有 `xxd`（→ E-4） |
| 現場的更新包格式 | `git show origin/main:.github/workflows/build-firmware.yml`（firmware）；Batman main `scripts/build-ab-payload.sh:9-63` | firmware main 用 `/mnt/abboot` 這個**資料夾**打包，更新包裡是 `boot/`，**沒有 `boot.img`**（→ E-2） |
| p6 上 tenant 資料夾的名字 | `batman-ots-firstload`、`batman-autocommit:598-607`、`stage2/guardians.go:35`、`95-batman-storage:504-510`、`payload-run:52`、`Makefile:161`、`deploy/ots/README.md:94` | 節點上的 tenant 是 `opentakserver`，不是 `ots`（→ E-1） |

---

## 1. 發現

### E-1 MAJOR（design：介面、擁有權；OTS 的讀者測試，第三輪）：`p6-ots.tar` 的版面寫成 `apps/ots/`，和節點上的五個讀者對不上；T-OTS6 照現在的寫法測不出來

**情境**
- §3.7 第 2 步、§3.8 第 5 步、C8、L10 都說 `p6-ots.tar` 就是「p6 上 `apps/ots/` 那整棵樹」，解開時「成員只能在 `apps/ots/` 底下」。
- 節點上每個讀者，都用 `apps/<資料夾名>` 推出 tenant 名字，而 OTS 的 tenant 名字是 `opentakserver`：
  1. **`batman-ots-firstload`**：`t=${imgdir%/images}; t=${t##*/}; g="batman-payload-$t"`，latch 是 `batman-firstload-$t.latch`。用 `apps/ots/` 的話，它去停 `batman-payload-ots`，這個 guardian 不存在；真正的 `batman-payload-opentakserver` 沒有被擋住，會在 S99 和約 2.5 分鐘的 `docker load` 搶著跑。這正是 #216 修掉的那個競爭（`159-flash-and-go-ots.md`）。
  2. **`batman-autocommit` 的 `health_ok`（`:598-607`）**：凡是 `apps/*/` 有 `*.manifest` 的資料夾，都要有 `batman-payload-<t>-drift.json` 而且 OK，才算健康。`deploy/ots/` 裡**有** `ots.manifest`，所以 `apps/ots/` 會被當成 tenant `ots`。可是沒有任何 guardian 會寫 `batman-payload-ots-drift.json`。latch 那一次開機過後，`health_ok` 一直回「no this-boot drift verdict yet」→ **之後每一次 OTA 的試用槽都不會被 commit，然後退回。**（⚠️ 這條鏈是從程式碼推出來的，在 bench 上可以證實，見下面的修法。）
  3. **`stage2/guardians.go:35`**（provd）：以 guardian 的 tenant 名字找 latch，名字不一致。
  4. **`refresh_payload_config`（`95-batman-storage:504-510`）**：只刷新「已經有 `apps/<golden 名字>/*.manifest`」的 tenant。golden 的名字是 `opentakserver`（`Makefile:161`），所以 `apps/opentakserver/` 永遠不會被建立，tenant 等於沒有開通。
  5. **`payload-run opentakserver`**（`:52`，`DIR=$APPS_DIR/$TENANT`）：找不到 `*.manifest`，直接結束。
- C8 的讀者欄只寫了 firstload 和 `payload-run`；2、3、4 都沒有列，也沒有測試。
- **T-OTS6 的通過條件是「三個映像都載入、沒有 UNVERIFIED、`docker image inspect` 都找得到」**。上面的錯版面一樣會通過，因為 `docker load` 不看資料夾的名字。所以 C-M5 要求的「節點上的讀者測試」，現在驅動不到真正會出問題的那幾個讀者。
- T-OTS6 只寫了一次，§4 也沒有「OTS 那一組升級（換 digest 或鎖定檔）」這一列。每換一組，節點上的 dockerd 27.3.1 都要重新讀一次。可是 `ots/current` 在 `ots-record` 時就改了，沒有「先在 bench 驗過、才變成 current」這一步。
- 擁有權：`apps/opentakserver/` 最上層的設定檔，在 T2 之後的寫入者是 `refresh_payload_config`，它會用 rootfs 的 golden 蓋掉（`:511-531`）。`p6-ots.tar` 帶的設定檔只是「第一次開通的種子」。§6 沒有列這個資源，也沒有寫兩個寫入者的先後順序。

**證據**：`batman-ots-firstload`（tenant 迴圈）；`batman-autocommit:598-607`；`guardians.go:35`；`95-batman-storage:504-531`；`payload-run:46-52`；`feed/batman-payload-host/Makefile:161`；`deploy/ots/README.md:94`（「copy this dir to `/opt/batdata/apps/opentakserver/`」）；`profile-to-manifest.py` 的 docstring：「a tenant's dir may differ from its `tenant:` (ots vs opentakserver)」；`deploy/ots/ots.manifest` 存在。

**修法**（不換結構）
- C8 的格式改成 `apps/<profile.yaml 的 tenant:>/`，也就是 `apps/opentakserver/`。`ots-images` 從 `profile.yaml` 讀這個名字，不寫死；燒卡的解開規則也照這個名字。
- C8 的讀者列補上 autocommit `health_ok`、provd `guardians.go`、`refresh_payload_config`，每一列寫明測試。
- §6 補上一列：`apps/<tenant>/` 最上層的檔，由 `p6-ots.tar` 在燒卡時當種子，T2 之後由 `refresh_payload_config` 擁有。
- **T-OTS6 的通過條件加上**：
  - `firstload.log` 對三個 tar 都是 `loaded+archived`；
  - log 裡出現 `opentakserver: complete — guardian enabled+started`；
  - `batman-payload-opentakserver` 是 enabled；
  - `payload-run opentakserver` 的 drift 是 OK；
  - OTS 的健康檢查通過；
  - **接著做一次 OTA 試用，autocommit 要 commit**。
- 負對照：用 `apps/ots/` 版面的那一組，最後兩項要變紅。
- 規則：**每換一組 OTS，都要先在 bench 卡上跑 T-OTS6，`ots/current` 才能指向它。** 候選組要怎麼燒到 bench 卡上，見 E-10。

### E-2 MAJOR（design：介面；CVE 報告與 `--record-field`，第三輪）：`--record-field` 吃不下現場真正在跑的更新包，O6 和「第一次執行前先記一份」都做不到

**情境**
- §3.5 規定 `--record-field` 的輸入是「擁有者手上那份部署過的更新包」，只做 R7，加上在容器裡產生 SBOM（產生器要 `--bootimg /in/boot.img`）。
- 現場的節點跑的是 firmware main 建出來的映像。firmware main 用 Batman 舊版的 `build-ab-payload.sh` 打包 `/mnt/abboot` 這個資料夾，所以更新包裡是 `boot/` 資料夾，**沒有 `boot.img`**。#405 的格式還在 firmware#48 到 #50 的 draft 裡，而擁有者已經決定「不做就地遷移」。
- R7（`release_sign.py:391-432`）要求成員**剛好是** `SHA256SUMS metadata boot.img boot.sig root.squashfs`，所以現場的更新包會被拒絕。
- 結果：
  - O6（「CVE 報告也要涵蓋現場正在跑的映像」）在今天的機群上做不到；
  - §3.6 最後一點「第一次執行之前，擁有者至少要用 `--record-field` 記一份現場映像」也做不到；
  - 報告會因為「一份都沒有」一直紅，直到出現第一個 #405 格式的映像。可是那個映像也不是現場在跑的。
- 另外，`--record-field` 寫進 `field/<BATMAN_VERSION>/`，而 `BATMAN_VERSION` 來自沒有證明的戳記，沒有經過 R9 的 `REL_VER` 檢查。像 `../releases/x` 這樣的值，就能寫進 `releases/`，打破「`releases/` 只由 `record()` 寫」這條擁有權。
- `--batman-commit` 在這個模式下要填哪一個也沒寫：戳記裡只有 7 位的 `BATMAN_FEED_COMMIT`。
- C11 的「缺、舊、壞」欄是「—」。

**證據**：firmware `origin/main:.github/workflows/build-firmware.yml`（「bootdir = the boot FAT (p1)…」，`./build-ab-payload.sh root.squashfs /mnt/abboot …`）；Batman main `scripts/build-ab-payload.sh:9-63`；`release_sign.py:391-432`；CI run 49188498680 的更新包（#50 分支）才有 `boot.img`（`tar tzvf`）。

**修法**（不換結構）
- 產生器加 `--bootdir /in/boot`（舊版更新包的 `boot/` 樹，唯讀掛載），走同一套名字規則與 GPU 韌體分類；或者把 boot 那一半標成 unknown，`compositions` 標 incomplete。擁有者選一種。
- `--record-field` 自己解析兩種格式的更新包，不重用 R7。
- 版本字串要符合 `^[0-9A-Za-z.+-]+$`，而且不能含 `..`。寫入的路徑要解析成 `field/` 底下的路徑，否則拒絕。
- `--batman-commit` 用簽章端自己那份產生器的 commit，在 SBOM 裡標成「產生器版本」，不是映像的 pin。
- 測試：
  - RS-FIELD1 改用擁有者手上**真的一份現場更新包**（例如 2.0.2-wsl.16）→ rc 0，寫進 `field/`；
  - RS-FIELD2：版本是 `../releases/x` → 拒絕，`releases/` 沒有變；
  - 負對照：照 v3 的寫法，前者 R7 拒絕，後者寫進 `releases/`。

### E-3 MAJOR（design：安全、擁有權；隔離容器，第一輪）：`batman-sbom-env` 的來源沒有驗證，「唯一寫入者是 `sbom-env.yml`」沒有被強制

**情境**
- §6 寫 ghcr 的 `batman-sbom-env` 唯一的寫入者是 `sbom-env.yml`（main dispatch）；§6f 寫「ghcr 被換：digest 擋」。
- 可是 digest 是經由一個 PR 寫進 `scripts/sbom-env.digest` 的。審 PR 的人只看到一串雜湊，無法分辨它是不是 `sbom-env.yml` 在 main 上建出來的，還是有人用 PAT 或其他 workflow 推上同一個 package 的映像。
- 「我們自己的錯」就會走到這一步：例如本機為了測試建了一個映像，推上去，再把它的 digest 提交進來。
- v3 讓這個映像決定的事情，比「產生 SBOM」多得多：
  - 簽章端的 R9 戳記、R11 的 key gate（gate 就在容器裡跑，容器回什麼 rc 就是什麼）、R17 的 `release-root.pub`、sign() 裡 R16 的 `release-min-serial`，全部來自容器的 stdout；
  - R18 在 CI 和簽章端用的是**同一個映像**，所以一個會說謊的映像兩邊說的謊一樣，R18 比對不出來。
- 今天這些工具來自 Ubuntu 有簽章的 apt。v3 把它換成「那個 package 底下某個 digest」，但沒有來源證明。這擴大了 R-b（「main 上有擁有者沒看過的東西」）：R-b 的緩解是擁有者讀 commit 清單，而 digest 是讀了也看不出內容的。§11 和 §10-20 都沒有列這一點。

**證據**：設計 §3.0、§6、§6f；`release_sign.py:259-263`（`rootfs_cat`）、`:534-546`（key gate）、`:697`（R16 的 `rootfs_cat`）；`check-release-key-gate.sh` 的檔頭寫明它「guards against our own mistakes」。

**修法**（沿用本設計已經在用的模式，不是新機制）
- `sbom-env.yml` 推送時，用 `actions/attest-build-provenance` 加上 `push-to-registry`。
- 兩個地方驗證：
  - `--prepare`：執行 `gh attestation verify oci://ghcr.io/winson3qq/batman-sbom-env@sha256:<d> --signer-workflow winson3QQ/Batman/.github/workflows/sbom-env.yml --source-ref refs/heads/main --deny-self-hosted-runners`，不過就 rc 2；
  - Batman CI 對任何改到 `sbom-env.digest` 的 PR 執行同一條。
- 或者，擁有者明確把這一點當成 R-b 的擴大來接受，寫進 §11 與 §10-20。這需要擁有者決定。
- 測試 RS-PREP5：digest 指向一個不是 `sbom-env.yml` 建出來的映像 → `--prepare` rc 2。負對照：v3 會照樣拉下來、照樣跑。

### E-4 MAJOR（implementation detail，依「測試替身少了真實元件的限制」規則）：RS 用假的 docker；真的容器很可能沒有 `xxd`，rel 的 R11 key gate 每次都會拒簽，而第一次真的簽章之前沒有任何測試會發現

**情境**
- §3.5 讓 R11 的 key gate 在容器裡跑「從那個 commit 取出的腳本」。`check-release-key-gate.sh` 的 rel 分支用 `xxd -r -p | sha256sum` 算指紋。
- Ubuntu 24.04 的 `xxd` 是另一個選用套件（WSL `dpkg -S /usr/bin/xxd` → `xxd`），容器只裝了 `squashfs-tools mtools python3` → ⚠️ 推論 `got` 會是空的 → 「release-root.pub is not R」→ R11 拒簽。
- RS-PREP、RS-R9/11/17 用的是「假的 docker」，`sbom` job 不跑 key gate，所以第一次真的 `rel` 簽章時才會發現。
- 同一類問題還有：
  - gate 需要 `$BATMAN_FEED` 的兩個 pin 檔，這要另外唯讀掛載；
  - `sbom_run.py` 的固定命令只會跑 `image_sbom.py`，跑不了 `bash gate`。

**證據**：`check-release-key-gate.sh`（rel 分支 `got=$(printf %s "$pub" | xxd -r -p | sha256sum …)`）；設計 §3.0 的套件清單；§13 RS-PREP1–3「RS（假的 docker）」。

**修法**
- 映像加裝 `xxd`。
- Batman CI 加一個 job，用**真的** `batman-sbom-env@digest`，在 commit 進 repo 的 fixture 上跑 R9、R11 key gate（rel 和 bench 各一例）、R16、R17。
- 能定案的實測：`docker run --rm <image> sh -c 'command -v xxd'`。
- 負對照：拿掉 `xxd` → rel 例子拒簽。
- 這屬於實作 PR 的檢查清單，但**不能延後**，除非附上上面這個測試。

### E-5 MINOR（implementation detail）：允許清單少了 `.prerm-pkg`；檔名含空白要進 fixture

- `usr/lib/opkg/info/dockerd.prerm-pkg` 是一般檔，`-lln` 的權限是 `-rwxr-xr-x`、124 bytes。它不在 §3.3 第 4 條列的七個副檔名裡，所以**每一個真的 build 都會 rc 1**。T-G1 第一次跑就會擋下，不會造成傷害，但要先修。
- 修法：允許清單用 opkg 的 `info/<pkg>.*` 前綴，或者加上 `prerm-pkg`。
- 真 rootfs 裡有含空白的一般檔與連結（例如 `…/Librem 5 Devkit.conf`）。`-lln` 的欄位解析和 `-ef` 清單都要處理空白，fixture 也要加一個含空白的名字。T-G3、T-SEC2 也要加這一例。
- 測試：T-G1（真的 rootfs）；負對照：照 v3 的清單會 rc 1。

### E-6 MINOR（design：安全宣稱）：「簽章電腦上不再直接執行任何 unsquashfs 或 mtools」不成立；S-b 說得太窄

- `r11_boot_gate` 仍然在主機上執行 `check-boot-img-405.sh`，它會跑 `mdir` 與 `mcopy`（`:34,60,80`）。這可以接受，因為 G1 會先用 boot key 驗 `boot.img` 的簽章（`:55-57`），輸入已經被驗證過。但設計要寫出來，不能宣稱「沒有」。
- `sign()` 裡 R16 的 `rootfs_cat("usr/share/batman/release-min-serial")`（`release_sign.py:697`）不在「改走容器」的清單裡。
- 同一台 WSL 燒卡時，`build-ab-image.sh:122` 的 `card_wbox_check` 會以 root 在主機上執行 `unsquashfs`（`wbox-stamp.sh:16`）。被燒的可以是任何映像，包括 fork PR 建出來的 bench 映像。所以「要攻破簽章電腦，得同時有被竄改的建置和容器逃逸」不成立：一個惡意的 PR 建置，加上擁有者拿它燒卡，就能走到簽章電腦。這是今天就有的狀況，不是本單造成的，但 §11 和 §10-20 的 S-b 要照實寫。
- 修法：
  - 列上 R16；
  - 寫明 boot gate 留在主機上的理由；
  - `card_wbox_check` 也改走同一個容器（這和 E-9 是同一件事），或者把燒卡這條路寫進 S-b 與 #514。

### E-7 MINOR（design：介面）：簽章端的 digest、產生器、fixture 從哪一份來沒有寫；`--prepare` 可能繞圈

- §6c 寫「全部共用同一個 digest」。可是 `sbom_run.py` 與 `release_sign.py` 來自擁有者本機的 Batman clone，產生器則「取自 R8 驗過的 pin」。`sbom-env.digest` 和 fixture、期望檔取哪一份，都沒有寫。
- 如果本機 main 的 digest 和 pin 的不同：
  - 簽章時映像不在本機 → rc 2「先 `--prepare`」；
  - `--prepare` 拉的是本機那份 digest → 再簽還是 rc 2。
  - §7 說「沒有無上限的迴圈」，在這裡不成立，要靠人察覺才停得下來。
- 期望檔裡含有 digest（`metadata.tools`），所以 digest 的 PR 必須同時更新期望檔。
- 修法：
  - digest、產生器、fixture、期望檔一律用 `git show <pin>:…` 取；
  - `--prepare --commit <fw>` 用 R8 的方法解出 pin，再拉那個 digest。
- 測試 RS-PREP4：本機 main 的 digest ≠ pin 的 → `--prepare` 之後可以簽。負對照：v3 的寫法會一直 rc 2。

### E-8 MINOR（design：安全，root 碰使用者可寫的路徑；B9）：燒卡時「複製、再 chmod 0444」會跟著連結走；`P6_PAYLOAD` 有沒有保留沒寫

- §3.8 第 2 步：
  1. 檢查來源不是連結；
  2. `cp --no-dereference`；
  3. 把權限改成 0444。

  如果來源在 1 和 2 之間被換成指向 `/etc/shadow` 的連結，`cp` 會複製連結本身，而 root 的 `chmod` 會跟著連結走，把目標改成 0444。這和 D-1「清理時 chmod 會跟著連結走」是同一類。
- 實際上，同一個使用者的程序本來就能改使用者自己 clone 裡的 `build-ab-image.sh`，而它是以 sudo 執行的，所以「複製」真正擋得住的，只有不同 uid 的寫入者。§11 那一句「本機無特權程序……驗證的是 root 的那一份副本」要照實寫。
- §3.8 說 `--p6-ots`「取代讓人準備 `P6_PAYLOAD` 的 `apps/ots`」，沒有說 `P6_PAYLOAD` 是否還在。還在的話，用舊的參數就能把沒驗證的 tar 寫進 `wsl` 卡，旁路只開給 BENCH_TRUST（R79）這件事就被繞過了。
- 修法：
  - 用 `O_NOFOLLOW` 開來源，或者以 `sudo -u "$SUDO_USER" cat -- "$src"` 寫進一個由 root 以 0444 建立的檔。不對路徑做 chmod。
  - `P6_PAYLOAD` 遇到任何 `apps/*/images/` 的內容就拒絕。
- 測試：
  - T-O2f 的變體：在檢查與複製之間換成連結 → 目標的權限不變；
  - T-O2g：`wsl` 卡用 `P6_PAYLOAD` 帶 tar → 拒絕。
  - 負對照：v3 的寫法、今天的 `build-ab-image.sh:220`。

### E-9 MINOR（design：同一個戳記有兩個讀者）：旁路用 `unsquashfs -cat` 讀戳記，而既有的嚴格讀法刻意不用 `-cat`

- `wbox-stamp.sh:5` 明寫「The stamp is EXTRACTED (`unsquashfs -d`), never `-cat`」，而且 `build-ab-image.sh:122` 已經用嚴格模式讀同一份戳記。
- v3 的旁路另外寫了一個讀者，規則不同，還多了 Docker 這個依賴。依規則，不要在既有程式已經涵蓋的地方再加新機制。
- 修法：擴充 `card_wbox_check`（或它的容器版，見 E-6），一次解析出 WBOX 與 BENCH_TRUST。
- 測試：T-O2b；外加「戳記是連結的 bench 卡」→ 拒絕。

### E-10 MINOR（design：生命週期、合併順序、狀態模型）：OTS 那一條鏈沒有進合併順序；`ots/current` 沒有「候選」狀態；Batman-P 要 push 才看得到

- §4 的合併順序裡，沒有「`ots-images` 在 main 上 dispatch → T-OTS6 → `ots-record` → `current`」這幾步。`build-ab-image.sh` 的 `--p6-ots` 合併之後，`wsl` 卡沒有旁路，要等 `current` 存在才燒得了 OTS 卡。現在的 `build-ab-image.sh` 也不在 ② 的清單裡。
- §7 的狀態模型沒有 OTS 這一軸：沒有 current、current 是候選、current 已在 bench 驗過。
- T-OTS6 要在 bench 卡上燒「CI 那一組」，可是燒卡只認 `current`，而 `--allow-older-ots` 的語意是「較舊」，不適合用在候選組。所以變成「先把 current 改過去，再驗」，順序反了（見 E-1）。
- `record()` 只寫進本機的 Batman-P clone（`release_sign.py:725-750` 沒有 git）。報告看的是遠端，所以擁有者沒有 push 時，最新的版本**默默地**不在報告裡。這削弱了 R80（「沒有資料要顯示為未知，不能顯示為 OK」）。
- 修法：
  - §4 補上 OTS 那幾步與「OTS 那一組升級」這一列；
  - §7 加上 O 軸；
  - 燒卡加一個只給 BENCH_TRUST 卡用的 `--candidate-ots <run>`；
  - 報告的 summary 列出這次掃了哪些版本，並和 `sign-records.jsonl` 的版本比對，少了的標為「未掃」。

### E-11 MINOR（design：介面）：容器裡跑的不只是產生器，rc 與工具的契約沒有寫

- C2、C7 只定義了 `image_sbom.py` 的 rc。容器裡還會跑：
  - firmware 的 gate 腳本：rc 1 = FAIL；
  - `--cat`；
  - Docker 自己的 rc：125、126、127。
- 要寫明：Docker 的 125、126、127 → rc 2（Nothing）；gate 的 1 → Refuse。另外，「映像提供給 firmware 腳本的工具」是一個跨 repo 的介面：firmware 擁有 gate，Batman 擁有映像。firmware 的 gate 多用一個工具時，誰負責、哪個測試擋？答案是 E-4 那個真映像的 CI job，要寫成 C 表的一列。

### E-12 MINOR（implementation detail）：firmware CI 的落點與 lint

- `build-firmware.yml` 是 reusable workflow。`sbom` job 如果放在裡面，`release-build.yml` 寫 `needs: [build, sbom]` 會指到一個不存在的 job；R11 lint 寫的「`needs` 要包含 `sbom`」也要改寫。
- `checks_only` 時，`sbom` job 要跳過。
- `go version -m` 要放在 `rm -rf witness-root` 之前（`build-firmware.yml:288`）。
- 產生器不能用 curl 抓：R11 lint 的 FETCH 會拒絕（`release_sign.py` 的 `lint_workflows`）。要用 `actions/checkout`（`repository: winson3QQ/Batman`，`ref: <pin>`，釘 40 hex）。
- 測試：`--lint-workflows` 對新的 workflow 是乾淨的；負對照：用 curl 的版本會被拒絕。

### E-13 MINOR（implementation detail）：T-G2 與 T-CI1 的「第二次 TZ 不同」做不到

`sbom_run.py` 固定 `-e TZ=UTC`，兩次跑的環境完全相同。要嘛寫明「兩次之間只有新的 tmpfs 與 `PYTHONHASHSEED` 不同」，要嘛讓測試能覆寫 TZ。負對照照舊：序號改成隨機 → 紅。

### E-14 MINOR（implementation detail）：`record()` 寫 SBOM 的順序

`record()` 用 `mkdir(exist_ok=False)` 建資料夾。如果在寫 `manifest.cbor` 之後、複製 SBOM 之前當掉，就重跑不了，`releases/<v>/` 也就永遠沒有 SBOM。修法：SBOM 要在 `sign-records.jsonl` 與 log 之前寫，讓 R1 的「不相等就拒絕」可以發現。測試 RS-REC2：在每一步之間 kill。

### E-15 MINOR（implementation detail）：ghcr 新 package 的可見度、runner 上 `docker save` 的格式

- 使用者帳號下新建的 ghcr package 預設是私有的（A9 ⚠️）。`permissions: {}` 的 `sbom` job 拉不到。擁有者要手動設成公開一次，這一步寫進 §14。
- runner 上的 Docker 如果用 containerd image store，`docker save` 要加 `--platform linux/arm64`，並把 `docker info` 的 store 記下來。T-OTS6 是最後一道，但能早一點擋就早一點擋。

### E-16 MINOR（implementation detail）：CVE 報告的紅燈條件「有識別碼的元件全部對不到」有歧義

如果「對不到」指的是「沒有漏洞」，一份乾淨的 SBOM 就會變紅。要定義成「沒有任何元件被任何 matcher 解析到」。測試：給一份全部是 `pkg:golang`、沒有漏洞的 SBOM → 綠。

---

## 2. STRIDE：每個邊界與流

| 邊界 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B14 上游 F14 / F-108a（CI → 擁有者，第六個檔） | R2–R6 ✅ | 漏列 → R18 ✅；rootfs 和 SBOM 一起換 → R-a（既有） | 紀錄 ✅ | 公開產物 5 天；rootfs 本身就是公開的，多一份 SBOM 沒有多洩漏什麼 | 產生器失敗 → 出不了版（fail-closed）✅ | — |
| B-iso / F-108a′（簽章電腦 ↔ 容器） | — | 惡意的 squashfs 或 FAT：`-lln`、`-no-wildcards`、`lstat`、`O_NOFOLLOW` ✅；**容器的 stdout 是 R9、R11、R16、R17 的依據**（E-3） | 拒簽訊息 ✅ | 沒有網路、沒有家目錄 ✅（WSL 沒有 AppArmor，只有 seccomp，實測） | tmpfs、記憶體、pids、逾時都有上限 ✅ | 容器逃逸 → S-b；**燒卡那條路在主機上以 root 跑 unsquashfs**（E-6） |
| F-108f（`sbom-env.yml` → ghcr → CI、簽章電腦） | **映像的來源沒驗（E-3）** | digest 擋住事後的替換 ✅；擋不住一開始就釘進壞的 digest（E-3） | `sbom-env.digest` 的 git 歷史，但看不出內容 | 無秘密 ✅ | ghcr 拉不到 → rc 2 ✅；package 是私有的 → CI 紅（E-15） | 非 root、`--cap-drop ALL` ✅ |
| `sbom` job（firmware CI） | — | 沒有金鑰、沒有 `id-token` ✅；R18 會重跑 ✅ | run 紀錄 | 無秘密 ✅ | — | `permissions: {}`；lint 的落點（E-12） |
| F-108b（`record()`、`--record-field` → Batman-P） | 只有擁有者 ✅ | **`--record-field` 的版本字串可以穿越到 `releases/`（E-2）** | git ✅ | 私有 ✅ | 沒 push → 報告默默少一版（E-10） | — |
| F-108c（Batman-P 報告 ↔ grype 資料庫） | 只讀自己的 repo ✅ | 假的資料庫 → 報告錯（⚠️，只影響人的判斷） | workflow 紀錄 ✅ | 私有 ✅ | 資料庫下不到 → 紅 ✅；現場的映像記不進來 → 一直紅（E-2） | `contents: read` ✅ |
| F-108d（上游 → `ots-images` → `ots-record` → `current`） | digest 與 `--require-hashes` ✅ | 我們自己釘進壞版本 → S-e ✅（有列）；**未經 bench 驗過的那一組變成 current（E-1、E-10）** | 來源證明 + `ots-record` ✅ | 無秘密（設定裡的 `password`、cookie 本來就在公開 repo） | 上游拒絕 → 紅 ✅ | build job 沒有 `id-token` ✅ |
| B9（燒卡：複製、驗證、解開） | verify ✅ | 驗完再換：複製擋住 ✅；**chmod 跟著連結走（E-8）**；`P6_PAYLOAD` 的舊路（E-8） | 印出驗證結果 | — | 連不上 Sigstore → 拒絕 ✅ | 旁路只給 BENCH_TRUST ✅；戳記的讀者重複（E-9） |
| B8（SD 卡 p6，實體） | — | 燒好之後換 tar → S-c（#151），有列 ✅ | — | p6 是明文（既有） | — | — |
| 節點 T2（p6 → firstload、guardian、autocommit） | — | **版面錯 → guardian 和 latch 不一致、tenant 沒開通、OTA 永遠退回（E-1）** | `firstload.log` | — | E-1 的情境：OTS 起不來；之後每次 OTA 都退回 | 不改節點程式 ✅ |

## 3. R-n 涵蓋

| R-n | 本設計之後 | 說明 |
|---|---|---|
| R39（客戶能驗證自己跑的是什麼） | 保持，而且加強 | 公開的產生器加上公開的映像，可以從更新包重跑；但 SBOM 本身不公開（O1），客戶要自己重跑。E-2 修好之前，舊格式的更新包重跑不了 |
| R79（開發用的信任不能進客戶的 build） | 保持，前提是 E-8 修好 | 旁路只給 BENCH_TRUST；`P6_PAYLOAD` 的舊路沒有寫明 |
| R80（沒有資料要顯示為未知） | 輕微削弱 | 「掃不到的數」有列 ✅；沒 push 的版本不會出現（E-10）；E-16 的歧義 |
| R77、R115、R82（F14 的更新權限） | 不變 | 節點端不改 |
| R116（節點的請求表） | 不變 | 沒有新的節點請求 |
| §10-20 R-a | 不變 | rootfs 和 SBOM 一起換，各列都會過 |
| §10-20 R-b | **擴大**（E-3），除非修好或擁有者接受 | digest 是讀了也看不出內容的東西 |
| §10-20 R-d（簽章電腦） | 簽章端的解析縮小了；燒卡那條路沒變（E-6） | S-b 的文字要改 |
| S-c、S-d、S-e | 有列 ✅ | — |
| S-a | 關了 ✅ | `record()` 由程式寫入 |

## 4. 節點狀態走一遍（`lifecycle-states.md`）

| 狀態 / 轉換 | 結論 |
|---|---|
| T2（第一次開機、firstload） | **E-1**：§6d 只寫了「三個 tar 都載入」，沒有 guardian 的 hold、latch 的名字、`refresh_payload_config` 的開通、autocommit 的判斷 |
| 試用槽 / S-ota（OTA 之後 autocommit 的 commit 或退回） | §6d 寫「不適用」，**不對**：E-1 的情境下，`health_ok` 會讓之後每一次試用都退回。要加一列，用 T-OTS6 的 OTA 那一步驗證 |
| F1、F3、F4、F5 | 不適用 ✅ |
| T8、F6（恢復出廠） | 不變 ✅（已載入的映像和 `loaded/` 都還在） |
| S-p6 | 不變 ✅ |
| S-bench | 旁路加上 UNVERIFIED ✅；E-9 |

擁有者在 E-1 的情境下看到的是：OTS 沒有起來，而且之後每次 OTA 都被退回。能做的只有重燒。

## 5. 第二輪的 design MAJOR，v3 是否真的關掉

| 第二輪 | v3 的處理 | 判定 |
|---|---|---|
| C-M1 報告掃錯東西 | 改讀 `releases/`、`field/`、`ots/` | ✅ 關了（`field/` 那一半見 E-2） |
| C-M2 沒有對照 CVE 監看平台 | §1a 加了三個平台 | ✅ 關了 |
| C-M3 `-ef` 萬用字元、chmod 跟著連結 | 容器、`-no-wildcards`、`-lln` 檢查、`lstat` 核對 | ✅ 關了（E-5 是實作細節） |
| C-M4 驗證與複製之間有時間差 | 複製、驗證、解開 | ✅ 關了（E-8 是 MINOR） |
| C-M5 tar 的讀者是節點上的 dockerd | 加了 T-OTS6（bench） | ❌ **沒有完全關掉**：讀者測試的通過條件驅動不到真正的讀者，版面也和讀者對不上，見 **E-1** |
| C-M6 fixture 不可攜 | 以二進位 commit、xz、同一個映像 | ✅ 關了 |
| C-M7 build job 裡有沒釘的容器 | 獨立的 `sbom` job、digest、`permissions: {}` | ✅ 關了（E-12 是落點的實作細節） |
| D-1 `-ef` 萬用字元 | 同 C-M3 | ✅ |
| D-2 握有金鑰的 job 裡跑容器 | 同 C-M7 | ✅ |
| D-3 B9 的時間差與範圍 | 複製後再驗；整棵樹做來源證明 | ⚠️ 結構關了，但整棵樹的版面錯了（E-1），chmod 的問題見 E-8 |
| D-4 旁路的條件 | 只給 BENCH_TRUST，嚴格讀法 | ✅ 關了（E-9：讀者重複） |
| D-5 報告依賴產物、現場不在範圍 | 讀存起來的；`--record-field` | ⚠️ 產物那一半關了；**現場那一半對今天的更新包格式做不到，見 E-2** |
| D-6 OTS 拉浮動的 PyPI 與 apt | `--require-hashes` 加 snapshot；S-e | ✅ 關了 |

## 6. 其他確認過、沒有問題的地方

- 「build job 不跑容器」與「`sbom` job 拿不到金鑰」：`build-firmware.yml:178-199` 是唯一碰 `key-build` 的地方，job 拆開之後，`sbom` job 拿不到 ✅。
- 允許清單在今天的 rootfs 上，除了 E-5，剛好只多出兩個戳記檔 ✅。
- `profile-to-manifest.py:40-57` 只讀它認得的鍵，A12 對這個讀者成立 ✅。其他讀者（`payload-stop.sh`、`run.sh`、`verify-profile-ots.sh`、`check-payload-manifest.sh`）仍要靠 T-OTS4 確認。
- boot.img 的檔名、GPU 韌體的份數、xz、`-lln` 的格式，都和設計的假設一致 ✅。
- 擁有者 WSL 上的 Docker 是本機的 daemon，不是 Docker Desktop ✅。WSL 沒有 AppArmor，設計的隔離本來就沒有依賴它 ✅。

## 7. 判定

**APPROVE-WITH-CHANGES。**

- **design MAJOR**：
  - E-1（OTS 讀者，第三輪）；
  - E-2（CVE 報告與現場，第三輪）；
  - E-3（容器映像的來源，第一輪）。

  依規則，E-1、E-2 觸發停止規則，要交回擁有者。我的建議是：這兩項都是介面和真實讀者、真實產物的事實衝突，修法很窄，不需要重做既有做法調查。E-3 可以修，也可以由擁有者以 R-b 的擴大來接受。
- **E-4** 是 MAJOR 等級的實作細節（測試替身少了真實映像的限制）。它不能延後，除非附上「用真映像跑 R9、R11、R16、R17」的 CI 測試。
- **design MINOR**：E-6、E-7、E-8、E-9、E-10、E-11，要寫進下一版。
- **實作細節 MINOR**：E-5、E-12、E-13、E-14、E-15、E-16，放進實作 PR 的檢查清單，各附上上面寫的測試。
