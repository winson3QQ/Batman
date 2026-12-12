# #405 簽章開機（第二級）設計 v1 — 審查 B（安全與整條鏈）

2026-12-12。審查對象：`C:\src\v203\Batman\docs\design\405-signed-boot-design-v1.md`（branch `design/405-signed-boot`，HEAD `1075b27`），連同 `405-slot-states.svg`、`405-ladders.mmd`、`405-prior-art.md`、`405-prestart-decisions.md`。
對照的程式：Batman `C:\src\v203\Batman`（同一個 branch，基底 main `36727b1`）、firmware `C:\src\v203\firmware`（branch `ci/108-pr-split`，HEAD `2f7c2ba`）。全程唯讀，沒有連任何節點。

固定輸入的路徑：brief 寫的 `C:/src/Batman-app/docs/design/` 下三個檔（`REVIEW.md`、`255-threat-model.md`、`security-architecture.md`）存在，而且和 `C:\src\v203\Batman\docs\design\` 下的同名檔逐位元組相同（`cmp` 三個都相同），所以兩邊讀哪一份都一樣。節點狀態圖讀的是 `C:\Users\yello\Desktop\Batman\v20\state-layout\lifecycle-states.md`。

## 判定

**APPROVE-WITH-CHANGES。不能凍結。** BLOCKER 0、MAJOR 5（全部是 design）、MINOR 9。

結構本身（採用樹莓派開機程式的 `boot.img` 載入、官方 `signed_ota` 的佈局、把槽的開關搬到簽章範圍外、先開機章後更新章）我沒有找到要推翻的地方。五項 MAJOR 都不在卡上的格式，而在：簽更新章之前到底驗了什麼（M1、M2）、開發鑰匙變成被信任的那一步沒有人擋（M3）、格式與外層佈局的讀者沒有列全（M4）、新的開關把例行狀態綁到每一台各自的 EEPROM 而沒有契約（M5）。照擁有者的規則，design 的 MAJOR 開著就要改完整份再審一輪。

## 我怎麼查的（證據分三類）

✅ 讀原始碼或一手文件確認的：
- 舊節點拒絕新更新包的三條路（App、ssh sysupgrade、`sysupgrade -F`）與 bench 覆寫，見 m7。
- `metadata` 不在更新章的涵蓋範圍，見 m1。
- key 7 跨通道沒有順序時回 reason 4（`release/release.go:373-374, 395-396`）。
- CI 的觸發方式、產物保留天數、有沒有記雜湊，見 M1。
- `rel` 建置需要的東西（`stamp-batman-build.sh:84-86`、`batman-release.env`）。
- 核心有 loop（`firmware/target/linux/bcm27xx/bcm2711/config-6.6:70` `CONFIG_BLK_DEV_LOOP=y`）、busybox mount 有 loop（`boards/ekh-bcm2711/batman-config.lock:5205` `FEATURE_MOUNT_LOOP=y`，`:286` `LOOP_CREATE` 沒開）、核心 `CONFIG_PANIC_TIMEOUT=1`（`target/linux/generic/config-6.6:4422`）。
- prior art 引的兩條 release note（2026-02-23、2026-11-17）原文在 `C:\src\v203\405-sources\relnotes2711.md:193-199` 與 `:21-31`，內容和設計轉述的一致。

⚠️ 推論、沒有實測的：
- firmware repo 是公開的（依據：它是 fork；`build-firmware.yml:308` 不帶憑證就從 `raw.githubusercontent.com/winson3QQ/Batman` 抓檔，所以 Batman 是公開的）。我沒有去 GitHub 上看設定。
- busybox 的 loop 掛載在行程被殺之後會不會留下 loop 裝置（m4）：依 busybox 一般行為推論會自動釋放，沒有在這顆 busybox 上驗。
- 所有關於開機程式行為的判斷（A1–A8）都只到文件為止，我沒有比設計多任何實測。

❌ 沒做的：
- 沒有連節點、沒有跑任何測試、沒有上網查（一手來源用的是 `405-sources\` 裡已下載的檔）。
- 沒有做專利檢索。設計與 prior art 都寫明沒有遇到專利文件；`255-sl7-slots.md` §2 列的六件（防降版類）本設計沒有改到它們對照過的機制。可否自由實施仍是擁有者與法務的判斷。
- `cmd/batman-provhelper/update.go:123`、`halow-status`、`95-batman-storage` 沒有逐行讀；這三處的引用我沒有核對。

## Prior art 檢查（第一步）

有 §0、§0a，來源附網址，一手檔在 `405-sources\`。採用的是平台功能，沒有重做已解決的問題。兩點：
1. `405-prior-art.md` D 列了 SLSA（「簽章站可以先驗來源證明再簽」），但設計對「簽之前怎麼確認產物的來歷」自己寫了一句「比對雜湊與 CI 紀錄」，既沒有採用平台已有的做法（GitHub 的 artifact attestation 就是 SLSA 來源證明），也沒有說它不符合哪一條需求。併入 M1。
2. `405-prior-art.md` 末段「沒能從一手來源確認的」七項裡，第 1–4 項沒有進設計 §5 的假設表（m6）。

沒有發現哪一部分太貼近某件專利的特定方法。

---

## 兩個章各蓋到什麼（重點區 1 的整理）

| 東西 | 開機章（CI，公開的開發鑰匙） | 更新章（K，擁有者的電腦） | 備註 |
|---|---|---|---|
| `boot.img` 的內容（核心、dtb、內層 config.txt、兩個 cmdline 檔） | 簽了，但第二級沒有任何東西驗它，而且私鑰是公開的 | 蓋到（經 `SHA256SUMS` → key 4） | 安裝當下有效；裝到卡上之後沒有人再比對 |
| `boot.sig` | — | 蓋到（同上） | 節點只比雜湊。一個內容是垃圾、但列在 `SHA256SUMS` 裡又被 K 簽過的 `boot.sig` 會被接受 |
| `root.squashfs` | **沒蓋到**。沒有 dm-verity（#109）之前，驗過的 `boot.img` 會開任何 rootfs | 蓋到 | 第三級與 v2.3 在 #109 之前對拿到卡的人沒有保護，設計 §2.6 有寫位置已留 |
| `metadata`（含新的 `format=2`） | 沒蓋到 | **沒蓋到**（見 m1；設計 §6a 寫成有） | |
| 外層的一行 `config.txt` | 沒蓋到 | 沒蓋到，更新也不換它 | 燒卡時寫一次 |
| `autoboot.txt`、tryboot 旗標 | 沒蓋到（官方刻意不簽） | 沒蓋到 | 靠版本下限 |
| `BATMAN-BAD`、`BATMAN-VERIFIED`、`boot.img` 這個檔名在不在 | 沒蓋到 | 沒蓋到 | root 才寫得到 |
| EEPROM 的版本與設定（`PARTITION_WALK`、`BOOT_ORDER`、`SIGNED_BOOT`） | 沒蓋到 | 沒蓋到 | 新的開關靠它，見 M5 |
| 燒卡用的整張卡內容 | 沒蓋到 | **沒蓋到** | 而重燒是新格式唯一的進場路，見 m8 |
| ssh `sysupgrade` 進來的更新包 | — | 不驗更新章（`security-architecture.md` §5 I-6 的界線） | 設計有兩處寫「更新包先過更新章」，只對 App 這條路成立（m1） |

新格式與清單的三個 key 有沒有削弱 `254-p3-impl.md` §3.7 今天的保證：**沒有找到削弱的地方**，條件是節點端兩處（Go worker、`batman-slot`）都以「簽過的 `SHA256SUMS` 恰好三個名字」為準。名字白名單比今天嚴。要改的是三處說法或語意（m1 `format=`、m2 key 7、m3 key 8 與 `bootcfg=`）。

---

## MAJOR

### M1（design，安全／供應鏈）簽更新章之前「比對雜湊與 CI 紀錄」沒有定義；照字面做，是拿 CI 的輸出比 CI 的輸出

**情境。** 決定二把 `rel` 映像的建置從擁有者的電腦搬到 GitHub CI，K 仍在擁有者的電腦簽。K 一簽，信任 R 的每一台節點就會把那份 rootfs 當成我們發的來裝，所以整條鏈真正的關卡是「擁有者按下簽章之前驗了什麼」。設計對這一步只有三句：§6a「雜湊與 CI 紀錄不符 → 拒簽」、§6f「擁有者簽更新章前比對雜湊與 CI 紀錄」、§11「保護來自擁有者的電腦簽更新章之前比對 CI 產物的雜湊」。沒有說：哪一次 run 算數、「CI 紀錄」是什麼、存在哪裡、比的是哪幾個檔。

依攻擊者的位置，這個比對各擋到什麼：

| 攻擊者控制的 | 能做到的 | 「比對雜湊與 CI 紀錄」擋不擋得住 |
|---|---|---|
| 產物儲存或下載途中 | 換掉 `boot.img` / `root.squashfs` | 只有在雜湊另外記在產物以外的地方才擋得住。今天 CI 沒有任何一步記下更新包或三個檔的雜湊：`build-firmware.yml:210` 只複製 OpenWrt 對 `bin/targets` 映像算的 `sha256sums`，不含 `ab-payload-*.tar.gz`（`:316`） |
| 一次 CI run（被換掉的 action 版本、runner 上的套件、被改過的 workflow） | 產出任意 rootfs，連同 log 裡印的雜湊 | **擋不住**：產物與紀錄同一個來源。workflow 用 tag 引用 action，不是釘 commit（`build-firmware.yml:53` `actions/checkout@v6`、`:79` `actions/cache@v5`、`:323` `actions/upload-artifact@v7`；對照 Batman repo 自己的 `app-tests.yml:158` 是釘 SHA 的） |
| 一個 PR | 讓 CI 用 PR 的程式碼跑完整建置，產物名字和正式的一樣（`firmware-ekh-bcm2711`） | 擋不住「拿錯 run」：完整建置**只**在 `pull_request`（有動 pin 檔的 PR）或對任意 ref 的 `workflow_dispatch` 跑（`build-pr-bcm2711.yml:19-21, 47-48, 65-68`），main 上合併之後不會再建一次。所以要簽的產物必然來自 PR 的合併預覽 commit 或某個手動指定的 ref，設計沒有說怎麼確認它對應到審過、合進 main 的那個 commit |
| GitHub 帳號層級（Actions 被停，已發生兩次） | 出不了版 | 設計只寫 #534 偵測；沒有寫停擺時改用哪條路、那條路的產物算不算「CI 建的」 |

另外兩個事實讓「第二個人重算」目前做不到：`build-ab-payload.sh:102` 把建置當下的時間寫進 `metadata`，更新包本身不可重現；rootfs 的可重現建置在 `docs/conops.md:333` 記為延後（#73）。設計 §2.5 只宣稱 `boot.img` 與 `boot.sig` 可重現，rootfs（絕大部分的程式碼）沒有提。

`254-p3-impl.md` §3.7.2 凍結的 `release-sign.sh` 會在要簽的那份更新包上重跑 stamp、鑰匙 gate、prov-test gate，但那些都是對 squashfs 的性質檢查；設計 §2.5 新增的 `boot.img` gate（兩個 cmdline 檔、沒有 `cmdline.txt`、兩段條件、`boot.sig` 驗得過）只寫在 CI，沒有寫 `release-sign.sh` 也要跑。CI 是這裡被懷疑的一方，只在 CI 跑的 gate 對供應鏈這個行為者不算檢查。

**為什麼是 MAJOR。** 這是決定二帶進來的新信任（`255-threat-model.md` §10-7「發行者可信」的範圍從擁有者的電腦擴大到一次 GitHub run），而設計把它寫成已經有保護。安全主張沒有可執行的定義，也沒有負向測試。

**修法（都是現成的東西，不加新機制）。** 設計補一節「簽章前的檢查」，寫明：
1. 哪一次 run 算數：repo、workflow 檔名、事件、ref、`head_sha` 必須等於已合進 main 的 commit（或由它打的 tag）；fork 來的 PR run 一律不收。若要維持「只有 pin 的 PR 建置」，就要說明合併預覽 commit 與 main 上的 commit 怎麼對起來，或加一個只對 main 的手動建置入口。
2. 「CI 紀錄」是什麼：CI 對三個檔與更新包各印一行 sha256 到 job summary；更好的是直接採用 GitHub 的 artifact attestation，在擁有者的電腦上用 `gh attestation verify` 驗（prior art D 自己列的 SLSA）。不採用就寫出它不符合哪一條需求。
3. `release-sign.sh` 在擁有者的電腦上對要簽的那一份重跑**全部**內容 gate，包含 `boot.img` 的結構 gate 與 `boot.sig` 的驗證；並比對 rootfs 裡 stamp 的 feed 與 firmware commit（`BATMAN_VERSION` 的 `+<feed7>.fw<fw7>`）等於預期的 pin。
4. 明寫殘餘：在 rootfs 可重現（#73）之前，一次被動過手腳的 CI run 可以讓 K 簽出任意 rootfs，這個比對擋不住。由擁有者決定接受（v2.0 是演練根、沒有現場節點），或在擁有者的電腦另建一次比對。把它寫進 `255-threat-model.md` §10-7 的更新。
5. 產物保留 5 天（`build-firmware.yml:328`）：過期重建出來的不是驗過的那一份（不可重現），要重新驗證才能簽；簽過的那一份與它的雜湊、run id、commit 存到哪裡（私有 repo 的 release）。

**負向對照。** `release-sign.sh` 的測試：產物來自 PR run 或別的 ref → 拒簽；下載的檔與紀錄的雜湊差一個位元組 → 拒簽；`boot.img` 裡兩個 cmdline 對調、或多一個 `cmdline.txt` → 拒簽；stamp 的 commit 不等於預期 → 拒簽。每一項在沒有該檢查的版本上要能簽過。

### M2（design，缺生命週期與資源）「CI 怎麼建 `rel`」這一塊，前置決定說會寫進本設計，本設計沒有

**情境。** `405-prestart-decisions.md`（決定二末段）：「CI 現在建不出 `rel` 映像（通道寫死在 `batman-release.env`，R 的公鑰也不在 firmware 樹裡）。CI 怎麼建 `rel`、產物保留多久、被停用時怎麼辦，會寫進 #405 的設計送審」。設計 v1 裡找不到這一節。

**證據。**
- 通道只有一個手改的值，所有板子共用：`firmware/batman-release.env` `BATMAN_CHANNEL=wsl`、`BATMAN_BUILD_N=19`（一個計數器；`254-p3-impl.md` §3.7.1 與記帳 2 說各通道各自數）。
- `rel` 建置要 firmware 樹裡有 `keys/release-root.pub` 與 `keys/release-min-serial`，否則 stamp 失敗（`firmware/scripts/stamp-batman-build.sh:84-86`）；gate 另要 Batman repo 的 `scripts/release-root.fpr`，現在不存在（`ls scripts` 沒有這個檔）。
- CI 上跑的是 `gate-rootfs.sh --ci`（`build-firmware.yml:250`）。
- 演練根（決定 1a）v3.0 前要作廢、換成真的 R；prestart 自己寫了代價：「bench 節點裝過演練根的 `rel` 映像後，要換成真 R 時得再走一次過渡版或重燒」。

設計的生命週期表（§4）只有節點的路徑。發行流程自己的路徑一列都沒有：第一次建 `rel`（R 的公鑰與指紋怎麼進兩個 repo、誰審）、通道在 `wsl` 與 `rel` 之間切換時 N 怎麼數、Actions 被停時怎麼出版、演練根作廢時已裝演練根的節點怎麼辦、產物過期。擁有權表（§6）也沒有這些資源：`batman-release.env` 的通道值、`keys/release-root.pub`、兩個 repo 的指紋釘選檔、開機開發鑰匙檔本身。

**修法。** 補這一節與對應的生命週期列、擁有權列；每一列有測試或寫明「這一版不做」與理由。這一節和 M1 的「哪一次 run 算數」要一起定（`rel` 的建置是不是也只在 pin 的 PR 上跑）。

### M3（design，安全，R79）擋開發鑰匙的檢查自相矛盾，而且放錯地方；真正會讓它被信任的那一步沒有人擋

**情境 A（矛盾）。** 設計 §11：「建置要有一個檢查擋住『`rel` 映像的 `boot.sig` 是開發鑰匙簽的』，本單先把這個檢查寫成 CI gate 的一項（現在只會對 `rel` 通道生效）」。但同一份設計 §2.5 說 `boot.sig` 由 CI 用公開的開發鑰匙簽，量產鑰匙「不在本單」；記帳 2 說 v2.0 就要建 `2.0.3-rel.N`。v2.0 沒有第二把開機鑰匙，所以每一顆 v2.0 的 `rel` 映像的 `boot.sig` 必然是開發鑰匙簽的。這個 gate 一對 `rel` 生效，成果三的 `rel` 就建不出來；不生效，「先寫成 CI gate」就是一個不會紅的檢查，R79 這一條沒有負向測試。

**情境 B（放錯地方）。** 開發鑰匙「被信任」只有一種實際的途徑：它的公鑰（雜湊）被寫進某一台機器的 OTP 或 EEPROM。
- v2.3 燒 OTP 時，流水線裡可抽換的簽章腳本（§2.5）預設值就是 repo 裡那把公開的鑰匙；量產站若沿用預設，燒進去的就是開發公鑰的雜湊。`405-prior-art.md` A.3、A.4：`program_pubkey=1` 不可逆、不能換、不能撤銷。那批 CM4 之後永遠接受任何人簽的 `boot.img`。
- 第三級的實驗機：EEPROM 放開發公鑰加 `SIGNED_BOOT=1`。那份 EEPROM 映像或卡上殘留的 `pieeprom.upd`（prior art A.3 記的陷阱）被用到別台機器上，那台就「強制驗章」而驗的是公開鑰匙。看起來受保護，實際上沒有。
- 現在（v2.0）：沒有任何東西信任它，前提是兩台 bench 機器的 OTP 與 EEPROM 都沒有設過。設計沒有把這個前提列成要查的事實（A5 只說重讀 EEPROM 版本）。

檢查「`rel` 的 `boot.sig` 是誰簽的」擋不到上面任何一條：燒進 OTP 的是公鑰，和哪一顆映像被誰簽無關。而且它只在 CI（見 M1：CI 不是信任點）。

**修法。**
1. 把開發公鑰的指紋釘在 Batman repo 一個檔裡，當作「永遠不得被信任」的名單（和 `release-root.fpr` 同樣的做法，方向相反）。
2. 真正的檢查寫在鑰匙變成被信任的那一步：#115 的 OTP / EEPROM 佈建工具拒絕寫入名單上的指紋。本單不做佈建，但要把這一條寫進 #115 的檢查清單與 `security-architecture.md` §3 M3，並在本設計 §12 列出。
3. 對 `boot.sig` 的檢查改成講得通的條件：v2.0 的 `rel` 明確允許開發鑰匙（並在產物裡標明 `boot-key=dev`），從 v2.3 的 `rel` 起拒絕；檢查同時放在 `release-sign.sh`。
4. A5 加一項：兩台 bench 機器的 OTP 客戶鑰匙列（row 47–54）是空的、EEPROM 設定沒有 `SIGNED_BOOT`，記下原始輸出當基準。
5. 私鑰檔進公開 repo 前，先確認 GitHub 的秘密掃描（push protection）不會擋下或對這個已被停過兩次的 fork 發出警示；檔名與檔頭照設計寫明用途。

**負向對照。** 佈建工具餵開發公鑰 → 拒絕（#115 的測項）；v2.3 模式下 `rel` + 開發鑰匙簽的 `boot.sig` → `release-sign.sh` 拒簽，v2.0 模式下放行並留紀錄。

### M4（design，介面）格式與外層佈局的讀者沒有列全，「沒有測試的讀者：無」不成立

設計 §6a 末：「沒有測試的讀者：無」。對照原始碼，下面這些讀者或產生者不在 §6a、§8 的任何一列，也沒有測試：

| 讀者／產生者 | 它讀或寫什麼（證據） | 新格式下會怎樣 |
|---|---|---|
| `feed/batman-provision/files/usr/lib/batman/platform-ab.sh`（sysupgrade 第一、二階段） | 第一階段只要求 tar 裡有 `root.squashfs`、`metadata`、`SHA256SUMS`（`:155-158`）；用「`root.squashfs` 以外的成員大小總和」算 `/tmp` 夠不夠（`:191`）；第二階段把其餘成員解到 RUNDIR 再叫 `batman-slot stage-root` / `apply`（`:330, 366, 379`） | 新節點上它是 ssh 這條路的入口，`format=2` 的檢查、30–60 MB 的 `boot.img` 進 ramfs 的空間，都落在它身上。設計只有一句「sysupgrade 的檢查」，沒有點名這支、沒有測試 |
| `scripts/build-ab-image.sh`；firmware 的 `scripts/local-ab-tar.sh`、`scripts/build-board.sh`、`.github/workflows/fast-build.yml:173-176` | 都會產生更新包或卡的內容 | §8 只列了 `build-firmware.yml`。本機建置（今天所有 bench 映像的來源）用舊腳本就會做出「新 rootfs、舊格式的包」，舊節點會收下它（見 m7 末段） |
| helper 的 `parseBootinfo`（`node/update.go:108-112`） | `bootcfg=` 必須是 64 個 hex，否則整份當成讀不到 | 設計 §6a 把 S0 的值定成 `-`。兩邊要一起改；T15 有列，但下面那一個沒有 |
| helper 的 `BootConfigSectionsOK`（`node/updwork.go:969-983`）→ `health` 的 `ConfigOK`（`cmd/batman-provhelper/main.go:320`、`health/health.go:223`） | 兩槽的 `distroconfig.txt` 都要讀得到而且 `[pi4]` 段正確 | 今天被停用的槽照樣讀得到 `distroconfig.txt`（外層的檔還在）。新格式下 S0 的槽沒有 `boot.img`，讀不到 → 另一槽停在 S0 的整段期間（SL-7 規則 3 之後到下一次更新，可以是幾個月）這個檢查都是 false，`ble-ok` 不會被寫。§8 有「另一槽 S0」的五列，沒有這一個依賴者 |
| App | reason 4 的文字是「要先裝中間版本才能更新到這版」（`docs/design/254-app-update.md:202`） | 舊格式節點被 key 7 擋下時，擁有者看到的是一句不對的指示：沒有中間版本可裝，只能重燒（m2） |
| `release-sign.sh` | 還沒寫 | §6a 把它列為有測試（「它自己的測試」），但測項不存在，要寫成「缺」並指名測試與 PR |

`REVIEW.md` 與擁有者的規則：讀者沒有測試、也沒有在追溯表寫成「缺」並指名測試與 PR，是 MAJOR；元件有了會持續的狀態而依賴者沒有列，是 MAJOR。

**修法。** §6a、§8 補上列；每一個給測試或寫成「缺」加上要補它的測試與 PR；`BootConfigSectionsOK` 對 S0 的槽要定規則（建議：S0 的槽不計，只看可開的槽），並加進 §8。追溯表（§14）開工前要含這些列。

### M5（design，契約／擁有權，可用性）新的開關讓例行狀態依賴每一台自己的 EEPROM 版本與設定，而它沒有擁有者、沒有契約，執行時只有一行警告

**情境。** 今天被停用的槽，開機程式照樣載得起來，是核心找不到 root 才 panic 回來，和 EEPROM 版本無關。新設計的 S0 是在開機程式層放棄，所以「落到 S0 的槽會不會自己離開」完全由那一台的 EEPROM 決定：版本要在 2026-02-23 的修正之後，而且 `PARTITION_WALK` 沒有被關（它是 EEPROM 設定，`405-prior-art.md` A.5）。不成立時的結果，設計 §7 自己寫了：卡在開機程式、閃燈、要拔電。

這不是罕見路徑：
- S0 會變成常態。SL-7 規則 3 在每次調高下限的更新之後停用舊槽（`255-sl7-slots.md` §4.2），直到下一次更新。
- 落到非預設槽有量到的頻率：`255-sl7-slots.md` §4.2 記 panic 重開 16 次落到被停用的槽 1 次，#209 記過 10 次 5 次。
- 所以在 EEPROM 不夠新或 `PARTITION_WALK=0` 的機器上，更新後的某一次 panic 或看門狗重開，就可能變成一台要人到場拔電的節點。今天同一件事是多等約 68 秒。

設計把這件事當成一個假設（A1），在實驗台那一台的 EEPROM 上驗過就凍結。但它是每一台機器各自的前提：
- 今天的執行時檢查只有警告，而且門檻是 2025-08-20（`batman-slot:168-176` `eeprom_floor_warn`，`warn` 後 `return`）。設計 §4 只說把警告的門檻換成驗出來的版本。
- EEPROM 的版本與設定不在擁有權表（§6）、不在契約表（§6a）、不在 STRIDE。誰能改它：有 root 的人、拿復原卡的人。EEPROM 的更新刻意不在 A/B 分割區上做（#133），所以更新包也帶不動它。
- 生命週期表沒有「EEPROM 低於門檻」「`PARTITION_WALK=0`」「EEPROM 被復原卡刷回舊版」這幾列。

**修法（用設計裡已有的東西）。** 把它從假設升成契約：
1. 擁有權與契約各加一列：EEPROM 版本與 `PARTITION_WALK`；寫入者（出廠／維修流程）、讀者（`batman-slot`）、缺或舊時的行為。
2. 行為二選一，請擁有者定：(a) `batman-slot` 讀不到版本或低於門檻時，停用槽改用 §2.2 已經寫好的退路（保留 `boot.img`、清 root 開頭，回到今天等 panic 的行為）；或 (b) 低於門檻時拒絕寫入與停用（rc 18），`halow-status` 顯示原因，燒卡／出廠流程檢查 EEPROM。
3. A1 的真機測試除了設計列的三種情況，再記下 `BOOT_ORDER` 與「兩槽都是 S0 時開機程式接著做什麼」（2026-11-17 的 release note 提到失敗後會換下一個 boot-mode；`relnotes2711.md:21-27`）。
4. T13 改成負向對照：把門檻設成高於實機版本 → 走到 2 選定的行為，而不是照常刪 `boot.img`。

---

## MINOR

### m1（design，契約）`metadata` 的 `format=2` 不在更新章的涵蓋範圍，設計寫成有

§6a 該列「誰寫得到」寫「更新包整體受更新章保護」。實際上更新章只綁 `SHA256SUMS`（key 4），而 `SHA256SUMS` 不列 `metadata`（`build-ab-payload.sh:104`）；凍結設計自己寫 `metadata size=` 是「未簽」（`254-p3-impl.md` §3.7.5 第 8 點）；worker 對 `metadata` 只比 `board`、`release`、`size`（`node/updwork.go:513-528`）。所以能改傳輸中更新包的人（被攻陷的 provd、同一個 AP 上的人）可以加上或拿掉 `format=2`。
後果有限：只要「簽過的 `SHA256SUMS` 恰好三個名字」才是真正的判斷，改 `format=` 只會造成拒絕。風險在於有兩個可以互相矛盾的判斷，而且某條路只看沒簽的那一個（`platform-ab.sh` 第一階段最可能這樣寫）。
同類的說法還有兩處只對 App 這條路成立：§6b「沒有任何欄位來自網路上未驗證的輸入（更新包先過更新章）」、§11「這個映像的來源是通過更新章的更新包，或燒卡時放的」。ssh `sysupgrade` 的更新包不驗更新章（`security-architecture.md` §5 I-6）。
**修法**：以 `SHA256SUMS` 的名字集合為唯一依據，`format=` 降為提示或拿掉；改正三處文字。**負向對照**（加進 T10）：舊更新包塞一行 `format=2` → 仍被拒、目標槽沒動；新更新包拿掉 `format=` → 行為照設計選定的規則，且不留半寫的槽。

### m2（design，介面）key 7 被拿來當格式的判別，但它比的是版本，而且跨通道沒有順序

§2.3：「key 7 設成第一個 `format=2` 的版本，讓 App 路徑在上傳前就拒絕舊節點」。
- `release.Compare` 對 REL 相同、通道不同的兩個版本回「沒有順序」（`release/release.go:373-374`），`Decide` 把它當 reason 4（`:395-396`）。一份清單只有一個 key 7：設成 `rel` 的版本，bench 的 `wsl` 節點（含 `254-p3-impl.md` §3.7.2 那份跨通道的過渡版要服務的節點）全部被 reason 4 擋；設成 `wsl` 的版本，`rel` 到 `rel` 的更新被擋。
- 版本不等於格式：key 7 擋的是版本較舊的節點，不是佈局較舊的節點。
- 擁有者看到的文字不對（M4 表內 App 那一列）。
安全上是 fail-closed，不會放行不該放行的。**修法**：寫明 key 7 只是同一通道內的提早拒絕、可以不設；跨通道與過渡版的情況各寫一句；reason 4 在這個情境下 App 該顯示什麼（決定三說不改 App，那就把這個不準確列為已知）。

### m3（design，介面）key 8 省略之後留下的三件事

- 沒有任何東西保證 `format=2` 的清單不帶 key 8。帶了的話，節點會拿**目標槽現有的** `bootcfg=`（照設計是即將被覆寫的舊 `boot.img` 的雜湊）去比（`node/update.go:339-350`），回 reason 5「需要重燒卡」。`signrel.py:103-105` 與將來的 `release-sign.sh` 要拒絕對 `format=2` 帶 key 8，或節點對 `format=2` 忽略它；加一個測試。
- `bootcfg=` 欄位名不變、意思變了（`sha256(config.txt ‖ distroconfig.txt)` → `sha256(boot.img)`），而 key 8 省略之後已經沒有任何讀者用這個值。每次 `bootinfo` 為它在鎖內對 30–60 MB 算一次雜湊（helper 啟動時兩槽各一次、每次 `update.check` 一次；持鎖期間 `otaBusy` 回忙）。建議對新格式固定印一個常數或直接量時間後再決定。
- 外層的 `config.txt` 現在是兩個章都蓋不到、更新也不換的唯一開機設定。設計只檢查「有 `boot_ramdisk=1` 這一行」。它是固定內容，`batman-slot` 與 T1 都應該比對整個檔完全相等。

### m4（design，擁有權）`bootinfo` 的 loop 掛載：中斷後留下什麼沒有列；對沒驗過的映像做核心層的解析這件事要寫進 v2.3 的帳

- §9 的中斷表只有寫入流程。`bootinfo` 變成兩層掛載（外層 FAT，再 loop 掛 `boot.img`）加一個 loop 裝置，被 TERM／KILL 或 30 秒逾時砍掉時留下什麼沒有寫。helper 呼叫時在私有命名空間裡，掛載會跟著消失；loop 裝置不是命名空間的資源，會不會跟著釋放取決於 busybox 掛載時有沒有設自動釋放（⚠️ 我沒有在這顆 busybox 上驗）。沒釋放的話，它會一直開著外層 FAT 上的檔，之後對那一槽的可寫掛載可能失敗，而 `tboot_elsewhere` 看不到任何掛載點。操作員直接下 `batman-slot bootinfo`（不在私有命名空間）被中斷時，留下的掛載會讓之後每個槽指令回 rc 14 直到重開；這一類在 2026-12-05 發生過（`batman-slot` 檔頭 EXIT trap 上方的註解）。
- A11 可以先從原始碼回答一半：核心有 loop、busybox mount 有 loop、沒有開自動建立 loop 裝置（證據見上面 ✅）。剩下的要真機。
- 安全：第二級下這個映像的來源都是 root 或拿到卡的人，沒有新增能力，設計的說法成立。但 v2.3 之後開機程式只驗被開的那一槽；`bootinfo` 會讓已驗過的系統以 root 的核心去解析**另一槽**沒被驗過的 FAT 映像。這和既有的「唯讀掛另一槽的 squashfs」（`255-sl7-slots.md` §11 F-S7c）同一類，不是新類別，但格式要一次定對，這一點要寫進 #115 的註記。
- 設計 A11 的備案（不掛載）其實更小：`boot.img` 的內容在建置時固定、CI gate 已檢查 `[pi4]` 段，節點端可以不讀 `distroconfig.txt`。建議把「不掛載」當首選來評估，而不是查不到才用。
**測試**：`bootinfo` 執行中 KILL → 之後 `write` 成功、沒有殘留的 loop 裝置與掛載（負向對照：故意不清時測試要 FAIL）。

### m5（design，安全聲明）「第二級沒有新增強制」要出現的地方還缺幾處

§0a、§6f、§11 已經寫得清楚。還會被讀成有保護的地方：
- §2.4：「更新章涵蓋 `boot.sig`，所以沒有人能在不破壞更新章的情況下把 `boot.sig` 換成另一把鑰匙簽的」。只對傳輸與安裝當下成立；裝到卡上之後 root 或拿到卡的人都能換。補半句。
- CI gate「`boot.sig` 能用公開的開發公鑰驗過」是綠燈。gate 的名字與輸出要帶「不是保護」。
- 成果三的示範（prestart 1a：「簽章鏈可以重現、沒簽或簽錯的被拒」）：在第二級，「被拒」只對更新章成立。`boot.sig` 簽錯的映像照樣開機；`boot.sig` 是垃圾但被 K 簽進 `SHA256SUMS` 的更新包照樣被接受。示範腳本要照這個寫。
- §12 對 `255-threat-model.md` 只加一句檔名白名單。建議在 §3 的平台狀態或 B8 加一句：v2.0 的卡上有 `boot.sig`，沒有任何東西驗它，平台狀態仍是 OFF。`docs/sp800-193-crosswalk.md` 裡 #405 的列同樣處理。
- 第三級（實驗機、EEPROM 裡放開發公鑰）做的時候：驗的是公開鑰匙，對任何人都不構成保護，只是演練。現在先在 §2.6 記一句。

### m6（implementation detail）A2 的證據比 prior art 實際查到的多

A2 寫「不檢查 `boot.sig`」，狀態「文件有」。`405-prior-art.md` 末段第 1 項寫的是：只確認了不驗 RSA，`boot.sig` 第一行的 sha256 在非 signed 模式會不會被檢查，沒能確認。若會檢查，「`boot.sig` 和 `boot.img` 對不上」就等於「`boot.img` 在但失敗」，正是設計說 2026-09-23 的 EEPROM 可能卡住的那一種。設計靠「兩個檔永遠成對」避開了正常流程，但燒卡與手動操作沒有這層保證。
**真機測試**（加進 A2）：`boot.sig` 不在、內容是垃圾、sha256 那一行是錯的，各開一次，記結果。prior art 末段第 2–4 項屬於第三級，進 #115 的清單即可。

### m7（implementation detail）遷移：互拒的結論成立，引用與測試範圍要修

✅ 我查過的路，沒有找到舊節點收下新更新包的任何一條：
- App：舊 worker 的 `parseSums` → `sumName` 只收 `root.squashfs` 與 `boot/…`（`node/updwork.go:634-657`，在 `:505-507` 被叫），`boot.img` 這個名字在第一遍就被拒（reason 11），目標槽沒動。設計引的 `updwork.go:669` 是 `bootClass`，不是拒絕的那一行。
- ssh `sysupgrade`：第一階段**會過**（`platform-ab.sh:155-158` 只要三個名字），服務被停、進 ramfs 之後，第二階段的 `batman-slot stage-root` 在 `precheck` 被拒：先撞到的是 `batman-slot:606`（沒有 `boot/` 目錄），不是設計引的 `:609`；`sums_check`（`:498-511`）也會拒。都在 `begin_write` 之前，目標槽沒動，節點重開回原槽。
- `sysupgrade -F`：第一階段被略過，第二階段同上。
- bench 覆寫：只有 `NO_MAINT`、`TRIAL_APPLY` 兩個（`batman-slot:544, 574`），都不碰更新包的檢查。
要改的：
1. §4 與 T9 寫明 ssh 這條路的拒絕發生在第二階段，代價是一次服務中斷加重開（維護模式也因此結束），不是第一階段的一句錯誤訊息。
2. T10（新節點拒絕舊更新包）要四條路各跑一次（App、ssh、`-F`、bench 覆寫），因為新的檢查若只寫在其中一層就會漏；檢查必須在 `batman-slot precheck`（所有路的共同點）。
3. 一個會讓舊節點收下的情況（我們自己的錯）：用舊的打包腳本配新的 rootfs，做出「舊格式的包、裡面是新格式的 `batman-slot`」。舊節點會寫入並試用；新映像在舊佈局上看自己的槽是「不認識的格式」。結果應該是試用到期退回，但這一列不在 §4。加一列與 T11 的一個案例；CI 加一個檢查：打包腳本的格式與 rootfs 裡 `batman-slot` 的格式一致。
4. §6d 缺的狀態圖列：T11（重燒）是本設計唯一的遷移路。照 `lifecycle-states.md` §5 T11，重燒後節點回到 F1，擁有者要重新認領、重新加入網路，前一支手機連上會解不開。§4 的遷移段要寫出擁有者在這次重燒後看到什麼、要做什麼。M1／T1（燒卡，格式誕生的地方）、MM（維護模式）也各補一列「不變」與理由。

### m8（design，整條鏈）新格式唯一的進場路是重燒，而燒到卡上的內容沒有對到任何簽過的東西

遷移決定之後，每一台 `format=2` 的節點都是由燒卡產生的。設計 §2.4 的鏈只涵蓋更新包；`build-gpt-ab-card.sh` 放進兩槽的 `boot.img`、`boot.sig`、rootfs 從哪裡來、和哪一份簽過的發行一致，沒有寫。新卡的槽是 S2（沒有 `BATMAN-VERIFIED`），之後沒有人會比對。對拿到卡的人這本來就不設防（S-A）；這裡要擋的是我們自己的錯：卡上的 `boot.img` 和發行的不是同一份、`boot.sig` 對不上（第三級打開後那一槽開不起來）。
**修法**：燒卡工具以簽過的發行那三個檔為輸入，並對 `SHA256SUMS` 比對；T1 的卡片不變式加一項「兩槽的 `boot.img`、`boot.sig`、rootfs 的雜湊等於 `SHA256SUMS`」。不需要新機制。

### m9（implementation detail）可重現的宣稱沒有測試

§2.5 說 `boot.img`、`boot.sig` 可重現，§6f 與 §11 拿它當材料（R39）。CI gate 清單裡沒有「同一輸入建兩次、逐位元組相同」這一項；FAT 映像的可重現還取決於建映像的工具有沒有固定卷序號與時間戳。加這一項 gate；並寫清楚可重現的範圍只到 `boot.img` 與 `boot.sig`，不含 rootfs 與更新包（見 M1）。

---

## 逐個行為者

| 行為者 | 我試的 | 結果 |
|---|---|---|
| 遠端、無線對端 | 沒有新入口。送一份簽章有效的舊格式或混合格式更新包 | 被名字白名單與版本規則擋；key 8 的殘留見 m3 |
| 節點上的非特權行程 | 外層、RUNDIR、`batman-slot`、loop 裝置 | 都要 root。沒有找到替低權限一方代做事的新介面 |
| 被攻陷的 provd | 改傳輸中的更新包 | 內容被 key 4 綁住。能改 `metadata`（m1），效果只有拒絕。上傳檔的既有防護（`254-p3-impl.md` §3.7.5 第 1 點）沒有被本設計改到 |
| 租戶容器 | 碰外層、loop | 預設碰不到。特權容器是既有的界線（`254-p3-impl.md` §3.7.3） |
| 被移除的成員或管理員 | 推舊版；利用「已寫入、未啟用」的槽 | 版本規則與下限不變。「已寫入未啟用的槽之後可能被開機程式選到」是凍結設計已記的界線（§3.7.4），新格式沒有讓它變寬 |
| 拿到卡的人 | 換 `boot.img`、救回被刪的 `boot.img`、改 `autoboot.txt` | 全部做得到，和今天相同（今天是改回 cmdline）。設計沒有宣稱擋得住。FAT 上刪檔只是清目錄項，舊 `boot.img` 的資料還在卡上，但舊版本來就是公開可得的 |
| 節點上的 root | 同上，另加改 EEPROM 設定 | S-A。`PARTITION_WALK` 被關會把 S0 變成卡死，見 M5 |
| 供應鏈／CI | 見 M1、M2、M3 | 三項 MAJOR |
| 我們自己的錯 | 拿錯 run 來簽、舊打包腳本配新 rootfs、燒錯的 `boot.img`、把開發公鑰帶進佈建 | M1、m7、m8、M3 |

## 降版與選槽（重點區 2）

「既有的版本下限仍涵蓋每一條路」這個說法，我逐條走過，結論是**成立，沒有新增繞過的路**：
- 更新路徑：規則 4 不變；格式檢查在它之外另外存在。簽過的更新包把 `boot.img` 與 rootfs 綁成一組，寫入順序（先刪 `boot.img`、再寫 root、最後才改名）使得任何中斷點都不會留下「新舊混搭而且可開」的槽。
- `rollback`、`tryboot-other`：規則 1 讀的是另一槽 rootfs 裡的版本與下限，新的停用動作不碰 root，所以讀得到。若改用 §2.2 的退路（清 root 開頭），被停用的槽讀不到版本，規則 1 拒絕、規則 3 不動作，方向都對。
- 被停用的槽：今天是開起來之後核心 panic，之後是開機程式層略過。對「低於下限的映像不會跑起來」這件事等價或更好。
- 被刪掉 `boot.img` 的槽被 root 或拿到卡的人救回：等於今天把 cmdline 改回去，同屬 S-A。
- 開機程式自己退到非預設槽：規則 2 不准認定，既有行為。
- v2.3 之後仍然存在的：舊的、簽章有效的 `boot.img` 配舊 rootfs 被放回卡上會照開（`255-threat-model.md` L9，§3.3）。設計 §2.4 指到 #115、#505，說法正確；建議把「有 root 的人不必拔卡也做得到」補進那一句。
要注意的只有一點，不在下限本身而在開關的可用性：M5。

---

## 表：STRIDE（每個邊界／資料流）

「不變」表示本設計沒有改到、既有的處置仍適用；括號內是對應的發現。

| 邊界／資料流 | S 冒充 | T 竄改 | R 否認 | I 洩漏 | D 阻斷 | E 提權 |
|---|---|---|---|---|---|---|
| B14 發行流程 ↔ 節點；F14 更新機隊的軟體 | 更新章不變（R → K）。開機章不是身分 | 內容被 key 4 綁住；`metadata` 沒被綁（m1） | otalog 不變 | 無秘密 | 新舊互拒只會拒絕、不會寫壞（m7 已查）；key 7 會多擋合法的跨通道更新（m2） | 更新包能寫進外層的只有兩個固定檔名，比今天少。R115 維持 |
| F-405e CI → 擁有者的電腦（新） | 產物名字相同的 PR run 冒充正式建置（M1） | 產物與紀錄同源，比對擋不住被動過的 run（M1） | 產物 5 天過期，之後沒有可查的紀錄（M1 第 5 點） | 無秘密（開發私鑰是公開的） | Actions 被停就出不了版，沒有替代路徑（M2） | 能讓一次 run 產出內容的人，等於決定 K 簽什麼（M1）；§10-7 的範圍變大 |
| 擁有者的電腦：`release-sign.sh` 與 K（B14 上游） | — | 只在 CI 跑的 gate 不算檢查（M1 第 3 點） | 簽了哪一份、來自哪次 run，要有紀錄（M1 第 5 點） | K 在 YubiKey，不在本單 | — | 開發鑰匙簽的 `boot.sig` 進 `rel` 的條件沒定清楚（M3） |
| 開機鑰匙變成被信任的那一步（OTP／EEPROM；v2.3 與第三級） | 驗的是公開鑰匙時，任何人都是「簽章者」（M3） | — | — | — | 燒錯不可逆 | 那批機器的開機鏈永久失效（M3）。R79 |
| B8 卡／實體：外層的 `boot.img`、`boot.sig`、標記、`autoboot.txt` | 第二級不驗章，設計明說不擋 | 拿到卡的人或 root 可以換任何東西；被刪的 `boot.img` 可救回。和今天等價 | — | 映像是公開的 | 刪兩槽的 `boot.img` = 開不起來，和今天改壞兩個 cmdline 相同 | 不提供比 root 更多的東西 |
| 開機程式 ↔ 槽外層（EEPROM 的版本與設定） | — | root 或復原卡可以改 `PARTITION_WALK`、刷回舊版（M5） | — | — | EEPROM 不符時落到 S0 = 卡死到拔電（M5） | — |
| 燒卡（T1／T11，B9） | — | 卡上的內容沒有對到簽過的發行（m8） | — | — | `boot.sig` 與 `boot.img` 對不上時的行為未驗（m6） | — |
| F-405a worker → `batman-slot write` | 同一信任區（root 對 root） | 更新包目錄在 root 0700 的 RUNDIR，不變 | otalog | — | 逾時、鎖，不變 | — |
| F-405b `batman-slot` → 外層 | — | 唯一寫入者；`92-batman-ramoops-fix` 退場後兩個寫入者變一個（好事） | BAD 帶原因 | — | 中斷表 §9 每一列我都走過，沒有找到「可開而且內容沒驗過」的落點 | — |
| F-405c `bootinfo` → `boot.img`（loop 掛載） | — | 映像內容第二級下只有 root 或拿到卡的人控制；v2.3 起另一槽的映像沒被驗（m4） | — | 只印 `distroconfig.txt`，上限 64 KiB | 被砍之後殘留的 loop 與掛載可能擋住之後的寫入（m4）；每次對整個映像算雜湊（m3） | 唯讀、`nosuid,nodev,noexec`。核心解析檔案系統的面是既有類別（F-S7c） |
| F-405d `bootinfo` 的 stdout → helper | — | 只解析 stdout，不變 | — | — | `bootcfg=-` 與舊解析不相容；S0 期間 `ConfigOK` 一直是 false（M4） | — |
| B6 provd ↔ helper | 不變 | provd 只轉送；能改的只有沒被簽到的 `metadata`（m1） | 不變 | 不變 | 30–60 MB 的 `boot.img` 解到 tmpfs，RAM 預算由 key 3、key 9 管，不變 | provd 碰不到外層、`batman-slot` |
| B5／B11 手機 ↔ 節點 | 不變 | 同上 | 不變 | 不變 | reason 4 的文字不對（m2） | 不變 |
| B15 節點上其他程式 ↔ helper | 不變 | loop 裝置、外層都要 root | — | — | — | 不變 |

## 表：R-n 涵蓋

| 要求 | 本設計對它 | 說明 |
|---|---|---|
| R39 發行者可信、客戶如何驗證自己跑的東西 | **目前變弱，直到 M1 處理** | 「發行者」的範圍多了一次 GitHub run；可重現只到 `boot.img`（m9），rootfs 沒有（#73 延後） |
| R71 降版後舊權限不復活 | 維持 | 靠版本下限，規則不變（下限調高後才生效是 SL-7 既有的界線） |
| R75 讀不懂權威狀態的映像 fail-closed | 維持 | 沒有改到 |
| R76 斷電或自動退回不留下修不好的狀態 | 維持，條件是 M5 | §9 的中斷表成立。但 S0 的槽在 EEPROM 不符的機器上是「要人拔電」的狀態，這一點現在只寫成假設 |
| R77 經更新路徑的降版不低於下限 | 維持 | 規則 4 不變；新舊互拒已查（m7）；下限檢查與格式檢查各自獨立 |
| R79 開發用的信任不進客戶的建置 | **沒有滿足，檢查自相矛盾**（M3） | 公開的開機開發鑰匙屬於這一類；現有的 gate 定義在 v2.0 不可能同時成立，也不在鑰匙變成被信任的那一步 |
| R80 安全事件看得到 | 不變 | 另一槽停用的顯示沿用；EEPROM 不符目前只有 log 裡一行警告（M5） |
| R82 等同 root 的權利 | 維持 | 沒有新增 |
| R115 啟動更新的權利不等於 root | 維持（略強） | 可寫進外層的檔名變少；內層的 config.txt 與 cmdline 現在由發行內容決定，但發行者本來就決定核心與 rootfs，不是提權 |
| R116 每種請求歸一個權威類別 | 不變 | 沒有新動詞 |
| §10-7 殘餘：發行者可信 | **變差**（M1） | 要在基準文件更新時寫進去，或用 M1 的修法收回來 |
| L9 實體降版、T-SE7 | 不變 | 設計正確地不宣稱；v2.3 仍缺的一塊指到 #115、#505 |
| `security-architecture.md` I-6（更新要兩把鑰匙） | 維持 | 只擋 App 這條路的既有界線不變；設計有兩句話寫得比它寬（m1） |
| I-10（較舊的槽不蓋掉較新的紀錄）、其餘不變量 | 不變 | 沒有改到 |

## 這一輪之後

- design 的 MAJOR 五項（M1–M5）改完，整份再審一輪。M1、M2、M3 都落在發行流程，建議一起改成一節。
- 可以帶進實作清單的（implementation detail，各有抓得到它的測試）：m6（A2 的三個真機案例）、m7（T9／T10 的四條路與引用更正）、m9（建兩次比對）。
- 其餘 MINOR（m1–m5、m8）是 design：安全聲明、介面、擁有權，照規則不能歸到實作細節。
- 設計自己列的凍結前提（A1–A5、A7、A8 要一台可重燒的 Pi 4）我沒有異議；M5 第 3 點與 m6 的案例請排進同一次真機。
