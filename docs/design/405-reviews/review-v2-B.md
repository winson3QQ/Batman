# #405 簽章開機（第二級）設計 v2 — 審查 B，第二輪（安全與整條鏈）

2026-12-12。審查對象：`C:\src\v203\Batman\docs\design\405-signed-boot-design-v2.md`，連同 `405-slot-states.svg`、`405-ladders.mmd`（L0–L6）、`405-prior-art.md`、`405-prestart-decisions.md`、第一輪的兩份審查、`v2-plan.md`、`v2-bypass-section.md`。
我讀的是 commit `4043b19` 的內容；審查途中 branch 多了一個 commit `11922d9`（擁有者接受 CI 殘餘風險，只改 §2.7 一句與 §14），我讀了它的 diff，見 M2 末段。

對照的程式：Batman `C:\src\v203\Batman`（branch `design/405-signed-boot`）；firmware `C:\src\v203\firmware`。**firmware 的工作目錄停在 branch `feat/109-kernel-security`，不是 main**，所以 firmware 的檔我一律用 `git show main:<path>` 讀（main = `30c5aec`）。
固定輸入：brief 寫的 `C:/src/Batman-app/docs/design/` 下三個檔存在，而且和 `C:\src\v203\Batman\docs\design\` 的同名檔逐位元組相同（`cmp` 三個都相同）。節點狀態圖讀 `C:\Users\yello\Desktop\Batman\v20\state-layout\lifecycle-states.md`。
全程唯讀；沒有連任何節點、沒有跑測試、沒有改 repo。只寫了這一個檔。

## 判定

**APPROVE-WITH-CHANGES。不能凍結。**

| 嚴重度 | 數量 | 標籤 |
|---|---|---|
| BLOCKER | 0 | — |
| MAJOR | 3 | 2 個 design（M1、M2），1 個 implementation detail（M3） |
| MINOR | 12 | 9 個 design，3 個 implementation detail |

**design 層級的 MAJOR 還有兩個開著（M1、M2）。** 照擁有者的規則要改完整份再審一輪。這是這個機制的第二輪；M2 和第一輪的 B-M1 是同一塊（簽章前的檢查），第三輪若還開著就觸發停止規則，所以 M2 末段寫了兩輪的共同點與建議的寫法。

卡上的格式、三個值的狀態模型、停用順序、EEPROM 升成契約、旁路改用標記檔、「不得被信任」名單搬到鑰匙變成被信任的那一步：這些我都沒有找到要推翻的地方。兩個 design MAJOR 一個在「新的重新格式化」和「既有的 key 8 / FAT 計數檢查」互相打架（M1），一個在發行流程的「哪一次 run 算數」沒有寫到可以執行、殘餘也沒有寫全（M2）。

## 我怎麼查的

✅ 讀原始碼或一手來源確認的（各項的 `file:line` 在發現裡）：
- `update.check` 在**寫入之前**拿**目標槽**的 `bootcfg` 比 key 8，對不上回 reason 5（`node/update.go:330,339-350`）；rc 18 對應 reason 21（`:69`）。
- `batman-slot` 用「偏移 510 是不是 `55aa`」判斷 FAT（`:137-142`），`fw_part`、`count_fats`、`assert_fw_sane` 都靠它（`:242-285`）。
- `tboot_elsewhere` 不擋掛在 `/boot` 的裝置（`:460`）；`bench_rom` 是執行期讀 `/rom`（`:537`）。
- 旁路在程式裡只有 `joinwatch` 對它不同（不自動重開），沒有任何元件把 `f5 bypass` 當成比別的 F5 更開（全 feed 搜尋 `bypass`、`ReasonBypass`）。
- firmware main 的 preinit 會把 p1 上的 `sysupgrade.tgz` 搬到 `/` 並以 root 解開（`target/linux/bcm27xx/base-files/lib/preinit/79_move_config`；`package/base-files/files/lib/preinit/80_mount_root:39-43`）。
- 開機 ROM 在卡的開機分割區根目錄找 `recovery.bin`（`405-sources\computers_raspberry-pi_boot-eeprom.adoc:293`）。
- `PARTITION_WALK` 文件原文：「check each partition in turn (up to 8 and wrapping to 0)」（`405-sources\computers_raspberry-pi_eeprom-bootloader.adoc:595`）。
- 第一次開機擴大 p6 的條件是 p6 在卡上**實體最後**（`95-batman-storage:225-232`）；今天的建卡腳本在 p4 與 p5 之間留 300 MiB、p6 到卡尾（`build-gpt-ab-card.sh:91-98`）。
- `build-firmware.yml` 是 `workflow_call` 的共用 workflow，PR 的建置也呼叫它（`build-pr-bcm2711.yml:57,69`）；它還原 `dl` 快取（`:77-83`）；action 用 tag（`:53,79,323`）。
- stamp 的通道與 build 號只從 `batman-release.env` 讀，樹有改動就標 DIRTY（`scripts/stamp-batman-build.sh:39,57`）；stamp 裡的 commit 只有 7 個 hex（`:71,107-109`）。
- GitHub 一手文件（這一輪上網查的三頁）：
  - `gh attestation verify` 只給 `--repo` 時不檢查是哪個 workflow 簽的；共用 workflow 時「that reusable workflow is the signer whose identity needs to be validated」（https://cli.github.com/manual/gh_attestation_verify ）。
  - `workflow_dispatch`：「you can dispatch it against any branch or tag」；`GITHUB_SHA` 是那個 ref 的最後一個 commit（https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows ）。
  - 來源證明的憑證欄位：Build Signer URI / Digest、Runner Environment、Source Repository URI / Digest / Ref、Build Config URI / Digest、Build Trigger、Run Invocation URI、Deployment Environment。**沒有**「誰觸發的」，也**沒有** `workflow_dispatch` 的輸入（https://github.com/sigstore/fulcio/blob/main/docs/oid-info.md ）。

⚠️ 推論、沒有實測的：
- 「能 dispatch 的人 = 對 repo 有寫入權的人」：憑我對 GitHub 的認識，這一輪抓的頁面沒有寫這一句。
- `dl` 快取被別的 workflow 寫入的路（M2-e）：快取的範圍規則憑我對 GitHub 的認識；OpenWrt 對已在 `dl/` 的檔會重驗有雜湊的那些（`include/download.mk:68-78`），沒有雜湊（`PKG_MIRROR_HASH:=skip` 這一類）的有幾個我沒有數。
- `mkfs.fat` 寫入的順序（先開機磁區、後 FAT、最後根目錄）：憑我對 dosfstools 的認識，沒有讀它的原始碼。
- firmware main 有沒有設分支保護、firmware repo 是不是公開：沒有去 GitHub 上看。
- 開機程式的所有行為（A1–A16）：和設計一樣只到文件。

❌ 沒做的：
- 沒有連節點、沒有跑任何測試。
- 沒有做專利檢索（設計與 prior art 都寫明沒有做）；這一輪沒有看到哪一部分貼近某件專利的特定方法。可否自由實施仍是擁有者與法務的判斷。
- `halow-status`、`updwork.go` 的 `parseSums`、`release.go` 這一輪沒有重讀（第一輪讀過）。
- 審查 A 第一輪的 12 個 MINOR 我沒有逐條核對，留給審查 A。

## Prior art 檢查（第一步）

§0a、§0b 都在，來源附網址，v2 比 v1 更貼近官方 `signed_ota` 的佈局，和官方不同的三處各有具名的需求。`BOOT_WATCHDOG_*` 列了、說了為什麼這一版不採用。GitHub 的來源證明列為「採用平台功能」。沒有重做已解決的問題。

一點：§0b 寫「採用 GitHub artifact attestation」，但平台提供的身分檢查（`--signer-workflow`、`--source-ref`、`--source-digest`、`--deny-self-hosted-runners`）設計沒有用上，只寫「驗對得上那一次 run」。併入 M2-a。

---

## MAJOR

### M1（design，介面衝突 + 缺生命週期路徑）「每次寫入先重新格式化」和三個既有的檢查打架：目標槽的外層一旦不是「有那一行 `config.txt` 的 FAT」，修復它的那一次寫入在開始之前就被拒絕

**情境。** 節點在 A 槽上，App 更新寫 B 槽。第 3 步（卸載 → `mkfs.fat` → 掛上 → 寫 `config.txt` → 寫 BAD）中途斷電，或 `batman-slot` 在這一步被殺。設計 §3.1、§9 說：下一次寫入從頭來，`invalidate_slot` 跳過檔案動作、直接重新格式化。實際上下一次更新到不了寫入：

| 擋住它的檢查 | 證據 | 結果 |
|---|---|---|
| `update.check` 在寫入**之前**拿**目標槽**的 `bootcfg` 比 key 8 | `node/update.go:330`（讀目標槽的 `bootinfo`）、`:339-350`（key 8 非空就比，對不上回 `ReasonBootCfg`）。設計把 key 8 定成必帶的常數（§2.3），`bootcfg` 定成 `sha256(外層 config.txt)`、掛不起來時 64 個 0（§6a） | 外層掛不起來，或格式化完、`config.txt` 還沒寫 → 對不上 → reason 5，App 顯示「這版需要重燒卡」 |
| `precheck-node` 也查外層的 `config.txt` | 設計 §6a 那一列自己寫的：「`precheck-node` 也查，寫入前就拒絕」 | ssh sysupgrade 這條路也被拒 |
| FAT 的個數與開機程式的編號是用內容數出來的 | `batman-slot:137-142`（`55aa`）、`:261-266`、`:276-277`（個數不對 → rc 18）、`:242-259`（`fw_part` 數 FAT）。設計 §2.1 只說把 2 改成 3 | 外層的開機磁區不在時：FAT 只剩 2 個 → **每一個**槽指令 rc 18（含 `commit`、`rollback`、`boot-tidy`），App 看到 reason 21「請稍後再試」（`update.go:69`）；而且 B 槽不是 FAT 時 A 槽被數成第 2 個，和 DT 的 3 對不上 |

三個都沒有出路：產品裡沒有別的東西會格式化那個分割區。所以 §9「3 格式化途中」「3 格式化後、寫 B 之前」兩列的「下次執行寫入」欄不成立，實際是**要重燒卡**，而 App 給的指示一個是對的結論配錯的原因（reason 5），一個是錯的（「稍後再試」）。這違反設計自己在 §11 引的失敗方向（「每個中斷點都落在再做一次或安全停住」），也和 R76 的精神相反（斷電不留下已認定的映像修不好的狀態）。

同一個衝突的另外兩個後果：
- **有 root 的人或拿到卡的人改目標槽外層 `config.txt` 的一個位元組，這台節點之後兩條路都不能更新**，執行中的系統完全不受影響、沒有任何顯示。這些人本來就做得到更多（S-A），但這是一個安靜、便宜的「釘在舊版」方式，設計的 STRIDE 沒有列。
- 設計 §2.9 寫的意圖是「不認識的格式 → **不設旗標、不退回到它**」，也就是不**選**它；實際的效果是不能**寫**它。兩件事被同一個檢查綁在一起。

**觸發的機率。** 第 3 步的窗口短（256 MiB 的 `mkfs.fat` 加兩個小檔），但它在每一次寫入都出現一次，設計自己的 T7 也把第 3 步列為要統計的落點。卡的那一塊壞掉也會到同一個狀態。`mkfs.fat` 多半先寫開機磁區（⚠️ 沒讀原始碼），所以「掛不起來」比「掛得起來但沒有 `config.txt`」少見；兩種都會被第一、二個檢查擋。

**為什麼是 design。** 它是兩個元件對同一個介面（`bootcfg` / key 8、FAT 的個數）的假設互相衝突，`update.go` 與 `254-p3-impl.md` §3.7.4「key 8（目標槽 `bootinfo`）」是凍結基準裡的契約。T6（離線、直接叫 `batman-slot write`）繞過 `update.check`，抓不到第一個。

**修法（不加機制，把話說清楚）。**
1. 分開兩件事：「這張卡是不是新格式」與「目標槽現在的內容」。新格式下目標槽的外層每次寫入都整個重建，沒有「更新不會換掉的開機設定」留在目標槽上。key 8 對新節點要比的是卡的佈局（`ab-layout` 對 GPT）與**執行中那一槽**的外層 `config.txt`，不是目標槽的。舊節點照樣算出自己的值、對不上、回 reason 5，L6 不變。
2. `precheck-node` 對目標槽外層的檢查只留「分割區是 `ab-layout` 說的那一個、大小相符、沒被掛在別處」。
3. 開機程式的編號從 `ab-layout` 讀（§2.5 已經說它有這個值），FAT 的內容檢查只對 p1 與執行中那一槽做。§2.1 的「數 FAT」和 §2.5 的「單一來源」現在是兩個來源，選一個。
4. §9 那兩列補測試：做出「外層全零」「外層是空的 FAT」「外層 `config.txt` 差一個位元組」三種目標槽，各走一次 **App 路徑（經 `update.check`）** 與 ssh sysupgrade，結果要是寫入成功。**負向對照**：照 v2 現在的文字實作，這三種都要 FAIL（reason 5 / rc 18）。「差一個位元組」那一種是不是該被修好，請明寫（我建議是：寫入本來就重建它）。

### M2（design，安全／供應鏈）「哪一次 run 算數」還沒有寫到可以執行；一次在 main 上手動觸發的 run 仍然可以建出不在 main 上的東西；殘餘沒有寫全

第一輪 B-M1 要的那一節 v2 寫了（§2.7），方向正確：專用的 workflow、只收 main 上手動觸發的 run、來源證明、在擁有者的電腦重跑全部檢查、殘餘明寫。下面是對著 GitHub 實際提供的東西逐項看之後還缺的。

**a. 來源證明綁的是什麼，設計沒有指名要驗哪幾項。**
- 來源證明綁：檔案的 sha256、repo、**簽章的 workflow**（共用 workflow 時是**被呼叫的那一個**）、最上層的 workflow（Build Config）、ref、commit、觸發事件、run 的網址（含第幾次嘗試）、runner 是不是 GitHub 代管。它**不綁**：誰觸發的、`workflow_dispatch` 的輸入、快取的內容、runner 上裝了什麼、建置中從網路抓的東西。
- `gh attestation verify --repo winson3QQ/firmware` 單獨用時，repo 裡**任何** workflow、**任何** ref 的 run 產生的來源證明都會過（一手文件）。同一個 repo 的 branch 上改過的 workflow、PR 的建置，只要有權限產生來源證明，就過得了第 2 步。
- 今天所有建置都經共用的 `build-firmware.yml`（`build-pr-bcm2711.yml:57,69`）。`release-build.yml` 若也呼叫它，來源證明上「簽章的 workflow」是 `build-firmware.yml`，PR 建置的也是；能分辨兩者的是 Build Config（最上層的 workflow）、Build Trigger、Source Ref。
- 設計第 1 點的五個條件沒有說各自從哪裡讀。從 run 的 API 讀（`gh run view`）時，branch 與 tag 同名分不出來；從來源證明讀才有完整的 ref。
- **修法**：§2.7 寫明 `release-sign.sh` 對每個檔驗的欄位與預期值：Build Config = `.github/workflows/release-build.yml@refs/heads/main`、Build Trigger = `workflow_dispatch`、Source Ref = `refs/heads/main`、Source Digest = 擁有者指定的 commit、Runner Environment = GitHub 代管、Run Invocation = 選定的 run 與嘗試次數；並寫明產生來源證明的那一步放在哪個 workflow 檔。「釘 commit SHA」要包含被呼叫的 `build-firmware.yml` 裡的 action（設計只寫「workflow 裡的 action」）。

**b.「或由它打的 tag」開了一條建舊 commit 的路。** `workflow_dispatch` 可以對任何 branch 或 tag 觸發，用的是那個 ref 上的 workflow 檔。有寫入權的人可以在 main 歷史上的**舊** commit 打 tag 再觸發：條件「`head_sha` 在 main 的歷史上」會過，建出來的是舊程式碼，用的是當時（可能較弱）的 workflow。另外 tag 一推上去，既有的 `build-release.yml`（`on: push: tags`，會把映像附到 release）也會跑。**修法**：只收 `refs/heads/main`；`head_sha` 必須**等於**擁有者在指令列給的那個 commit，而且等於擁有者本機那份看過的 main 的 HEAD，不是「在歷史上」。

**c. 版本與 build 號當成觸發時的輸入，沒有任何東西綁住它。**
- 來源證明不含輸入。stamp 今天只從 `batman-release.env` 讀通道與 N，樹有改動就標 DIRTY（`stamp-batman-build.sh:39,57`；檔頭寫「everything provable comes from git」）。設計說「由 workflow 的輸入覆寫」，沒有說怎麼覆寫而不變 DIRTY，也就是 stamp 要多一個輸入來源。
- 之後版本字串不再由 commit 決定：同一個 commit 可以建出兩顆不同 N 的映像，或兩顆相同版本、內容不同的映像（rootfs 不可重現）。§6 的擁有權表對 `rel` 的 build 號寫了兩個寫入者（PR 改的檔、觸發的人的輸入），而且沒有說計數存在哪裡。
- 和 b 合起來：舊 commit 配新版本號，K 簽下去就是一顆**版本號較新、內容較舊**的映像，節點的版本規則與下限（key 6 / key 7、rom 的下限）都比版本字串，擋不住。這正是 R77 要防的事，走的是發行端。
- **修法**：`rel` 的版本與 N 進 git（經 PR），workflow 的輸入只選「建 `rel`」；或保留輸入，但 `release-sign.sh` 比對「這個版本大於上一次簽過的版本，而且等於擁有者在指令列給的值」，並拒絕重簽已簽過的版本。擁有權表改成一個寫入者。

**d.「預期的 pin」沒有定義，而且比的是 7 個 hex。** 第 5 點拿 rootfs 裡 stamp 的 `+<feed7>.fw<fw7>` 比「預期的 pin」。預期值從哪來沒有寫；若從那一次 run 自己讀，這一步什麼都沒比。7 個 hex 只能防自己的錯。**修法**：firmware 的 commit 用來源證明的 Source Digest（40 hex）比擁有者指定的 commit；feed 的 commit 用那個 firmware commit 的 `feeds.conf.default` 裡的 40 hex；再加一項現成的檢查：**feed 的 commit 是 Batman main 的祖先**（今天的 CI 用 `raw.githubusercontent.com/winson3QQ/Batman/<sha>/…` 抓檔，`build-firmware.yml:307-312`，任何 branch 上的 commit 都抓得到，「在 main 上」只對 firmware 檢查了）。stamp 的 7 hex 留作一致性檢查。

**e. 一次在 main 上觸發的 run 可以建出不在 main 上的位元組：快取。** `build-firmware.yml:77-83` 還原 `dl/`（原始碼壓縮檔），鍵是板子名加 `feeds.conf.default` 的雜湊。快取不在 commit 裡，也不在來源證明裡。能往 main 的快取範圍寫東西的是任何在 main 上跑的 workflow，其中有幾個執行的是別人可變的程式碼：`kernel.yml`、`tools.yml`、`toolchain.yml`、`push-containers.yml` 用 `openwrt/actions-shared-workflows/…@main`；`labeler.yml` 是 `pull_request_target`，用 tag 釘的第三方 action（`buildsville/add-remove-label@v2.0.1`）。每次改 pin（`feeds.conf.default` 變了）快取的鍵就換新，先寫的人算數。OpenWrt 會重驗有雜湊的檔，沒有雜湊的不會（⚠️ 沒數有幾個）。**修法**：`release-build.yml` 不還原任何快取；這是設定，不是新機制。殘餘那一段把「建置中從網路抓的、沒有雜湊釘住的輸入（apt、沒有雜湊的原始碼）」寫進去。

**f. 殘餘寫的是「被動過手腳的 run」，漏了「run 很忠實、但 main 上的東西不是擁有者看過的」。**
- 誰能觸發、誰能直接推 main、main 有沒有分支保護，設計沒有寫。只有一個維護者帳號時，「`head_sha` 在 main 上（GitHub 說的）」對帳號被盜沒有任何作用：攻擊者直接推 main、觸發、等擁有者來簽。
- 一個被合併的惡意 PR：STRIDE 只寫了 firmware 的 PR（R39）。Batman repo 的 PR、改 pin 的 PR、改 action SHA 的 PR 是同一類，沒有列。
- **不加機制就有的更強做法**：`release-sign.sh` 以擁有者**本機**的 clone 為準（`head_sha` = 本機 main 的 HEAD），簽之前印出「上一次簽過的 commit 到這一個」之間兩個 repo 的 commit 清單，由擁有者確認；YubiKey 設成每次簽章要碰一下。這樣帳號被盜後推上去的東西要擁有者親眼放行才會被簽。
- 另一個現成的平台功能：把發行的 job 放進一個 GitHub environment 並設必要的審核者；environment 的名字會進來源證明（Deployment Environment），`release-sign.sh` 可以驗。請評估後寫採用或不採用的理由。

**為什麼是 MAJOR。** b + c 是一條具體的路：一顆舊內容、新版本號的映像可以通過 §2.7 寫的每一步而被 K 簽下。e 是設計點名要問的那一題（main 上的 run 能不能建出不在 main 上的東西）答案是可以，而且關掉它不用新機制。f 讓擁有者接受殘餘時看到的清單不完整。

**關於 `11922d9`（擁有者已接受殘餘）。** 擁有者接受的是 §2.7 寫的那一句：「被動過手腳的一次 CI run」。上面 b–f 不在那一句裡：b、c、d、e 是可以關掉的，不該算進被接受的殘餘；f 的「main 上的內容不是擁有者看過的」是另一種殘餘，要另外寫給擁有者看，或用本機 clone 的比對收掉。請把這一點回報擁有者，不要當成已經涵蓋。

**負向對照（`release-sign.sh` 的測試，每一項在沒有該檢查的版本上要能簽過）。** 同 repo 別的 branch 上的 `release-build.yml` 的 run → 拒；PR 建置的產物 → 拒；tag 上的 run → 拒；`head_sha` 在 main 歷史上但不是指定的 commit → 拒；版本不大於上一次簽過的 → 拒；feed 的 commit 不在 Batman main 上 → 拒；同一個 run 的第二次嘗試而紀錄的是第一次 → 拒。

**兩輪的共同點（給第三輪之前）。** 第一輪是「比對雜湊與 CI 紀錄」沒有定義；這一輪是條件列出來了，但每個條件沒有寫「從哪裡讀、誰能偽造那個來源」。建議 §2.7 改成一張表，每列一個條件：條件、從哪裡讀（來源證明的哪一欄／本機 clone／payload 內）、用哪個指令、能偽造它的人是誰。寫完這張表，剩下的殘餘就是表裡「能偽造的人」那一欄的聯集，可以直接給擁有者。

### M3（implementation detail）新佈局沒有寫 p7–p9 在卡上的實體位置；放在 p6 後面的話，第一次開機不會擴大 p6

**情境。** 用 `build-ab-image.sh` 做的可攜映像裡 p6 只有 200 MiB，靠第一次開機擴大到卡尾（#201）。擴大的條件是 p6 在卡上實體最後，後面有任何分割區就拒絕（`95-batman-storage:225-232`）。設計 §2.1 寫 p6「其餘」、p8 / p9「放在最後」，沒有寫實體順序。照 GPT 編號的順序放，p7–p9 在 p6 後面 → p6 永遠是 200 MiB，容器與資料放不下。今天 p4 與 p5 之間留的是 300 MiB（`build-gpt-ab-card.sh:91-98`，註解叫 rescue gap），新增的三個分割區共 384 MiB，放不進去；那塊空間原本留給什麼、新佈局還留不留，設計也沒有提。分割表在 OTA 下不能改（同一支腳本的註解：one-way door），燒出去的卡只能重燒。

**為什麼是 implementation detail。** 修法是一條規則（實體順序與起點），結構與介面不變。§6c 的「功能 × 功能」表缺 #201 這一列，請補。

**修法與測試。** `ab-layout` 與兩支建卡腳本寫明每個分割區的起點，p6 實體最後。T1 加一項「p6 是實體最後一個分割區」；T2 加「第一次開機後 p6 擴大到卡尾」。**負向對照**：把 p7 放在 p6 後面的卡 → T1 要 FAIL。

---

## MINOR

### m1（design，安全／擁有權）p1 的讀者沒有列全；「v2.3 下 p1 不簽章、位置與行為不用改」這句話不成立

設計把 p1 改成獨立、不簽章的小分割區，§6 只列了四個檔。實際上讀 p1 的還有：

| 讀者 | 它從 p1 讀什麼 | 證據 |
|---|---|---|
| preinit | `sysupgrade.tgz`：搬到 `/`，接著以 root 解開到可寫層 | firmware main `79_move_config`；`80_mount_root:39-43` |
| 開機 ROM | `recovery.bin`（連同 `pieeprom.upd`）：下一次上電時刷 EEPROM | `boot-eeprom.adoc:293` |
| 開機程式 | `autoboot.txt` 不在時，把 p1 自己當開機分割區讀 `config.txt` | `eeprom-bootloader.adoc:595` 的條件句 |

- 第二級：沒有新增能力，能寫 p1 的人（root、拿到卡的人）本來就什麼都能做。
- 但第一列表示：**在 p1 放一個檔，下一次開機就能以 root 寫入任意檔案**。v2.3 強制驗章之後，這條路繞過 `boot.img` 的簽章與 dm-verity。§2.8 末句與 §12 對 `lifecycle-states.md` §6 那條待查的結論（「p1 現在只有小檔」）會被 #115 當成已審過的前提。
- 第二列表示 EEPROM 的實際寫入者是「能寫 p1 的人」，含節點上的 root，不必拿復原卡。§6 的擁有權列要照這個寫。
- **修法**：§6、§6a 補這三個讀者；§2.8 與 §12 的那兩句改成「p1 不簽章；v2.3 前要逐一處理讀 p1 的元件」；#115 的檢查清單加「拿掉或關掉從 p1 還原 `sysupgrade.tgz`」「`recovery.bin` 的處理」。

### m2（design，安全）旁路標記：讀不到的定義、失敗方向的理由、輸出

對 brief 問的幾題，先說查到的結論：
- **有沒有元件把 `f5 bypass` 當成比別的 F5 更開**：沒有。程式裡只有 `joinwatch` 對它不同，而且是更嚴（不自動重開，`joinwatch:150-160`）。production rom 上標記只會造成上鎖。
- **bench rom**：標記會把一台已認領的 bench 節點變成收 lab 公鑰的狀態。這和任何 F5（例如把 R 弄壞）相同，不是標記多開的。請在 §2.8 寫一句。
- **強制驗章之後**：拿到卡的人放標記 = 讓節點上鎖，他本來就能讓節點開不起來。沒有找到能藉此讀到 R 或開介面的路。

要改的：
1. **「讀不到 `/boot`」漏了最可能的一種**：掛載失敗時 `/boot` 是 rootfs 上的空目錄（preinit 先 `mkdir -p /boot` 才掛），`stat /boot/BATMAN-BYPASS` 回「不存在」→ 被讀成「沒有旁路」→ 照常讀 R。設計寫了「沒掛」要算讀不到，但 T-B4 只測「不存在／不是目錄」。契約寫成「`/boot` 是開機卡第 1 分割區的 vfat 掛載」，T-B4 加一個案例：`/boot` 是沒掛東西的空目錄 → `f5 internal`。負向對照：只用 `stat` 的實作要 FAIL。
2. **失敗方向的理由前後不一致**。設計說不當成旁路是因為「會讓一次掛載失敗變成要人到場的狀態」，但選的 `f5 internal` 在掛載**持續**失敗時也是上鎖到有人來（joinwatch 重開一次、連續 3 次後停）。差別只在暫時性的失敗。這個選擇也有新的代價：今天 p1 掛不上不影響判定（只看開機參數）；之後 p1 是節點上唯一一直以可寫方式掛著、又沒有修復工具的 FAT，它一掛不上，一台 R 完好的節點就上鎖、mesh 不起。上鎖是 fail-secure，我不反對；請把代價寫出來讓擁有者知道，並在 §4 加一列「p1 掛不上」。
3. `halow-status`（與診斷包，如果它帶這一行）印的是卡上任意 120 bytes：只印可列印的 ASCII。
4. 出路寫的是「拿卡出來刪標記」。v2.3 的 CM4 是 eMMC，拿不出來，出路是 rpiboot（#415）。寫進 §2.8 的 v2.3 那一點。

### m3（design，契約／安全）EEPROM 前提

1. **`vcgencmd` 的輸出沒有契約列**。它現在是 root 工具的硬條件：寫入者是 `boot.img` 裡的 start4.elf，讀者是 `batman-slot`。要寫：兩個指令的輸出格式；`PARTITION_WALK` 沒出現時算 1（文件的預設值）；EEPROM 設定裡的條件段怎麼處理；用絕對路徑；數值以外一律算讀不到。既有的用法在 `95-batman-storage:418`。T13 加案例：輸出是空的、不是數字、`PARTITION_WALK=0`、`PARTITION_WALK` 不出現。
2. **規則 3 在 EEPROM 不符時不停用，§11 給的理由不對**。那裡寫「既有的理由：誤標會白白失去備援槽」，但這個情況版本是明確低於下限的；真正的理由是「停用後的槽在這個 EEPROM 上會卡住開機程式」。而且有一個更嚴、又不靠 EEPROM 的做法已經在設計的狀態表裡：只做 ②（清 root 開頭）與 ③（寫 BAD），不做 ①，槽停在「I – B」（核心掛不到 root → 重開 → 回預設槽，§2.2 說這條路和 EEPROM 無關、#133 驗過）。請採用，或寫出不採用的理由。
3. **拿它來把節點釘在舊版**：能把 EEPROM 降回去的人是節點上的 root（經 p1，見 m1）與拿到卡的人；v2.3 之後還有「刷回較舊、但當時簽過的 EEPROM」（prior art A.7：防降版的 `program_arb` 還是 preliminary）。結果是這台不能更新、規則 3 不動作。遠端的人做不到。這比 L9 已經承認的沒有多出能力，但它是安靜的：擁有者在 App 看到的是 rc 18 → reason 21「節點現在無法寫入，請稍後再試」（`update.go:69`；`254-app-update.md:213`），對一個要人到場才解得開的狀態是錯的指示；production rom 上沒有 `halow-status` 可看。既有的 rc 15 → reason 5「需要重燒卡」比較接近，或把這個不準確列為已知。§8 那一列的「App 既有的拒絕碼」請寫出是哪一個。
4. **下限寫在映像裡，之後的版本調高它 = 這一版裝上去之後整批不能再更新**（寫入是舊映像做的，過得了；新映像開起來才用新下限）。寫一句規則：下限只隨硬體／佈局的世代改，不隨版本改；或加一個發行端的檢查。
5. 契約不過時 `commit`、`rollback`、`arm` 怎麼辦沒有寫（只寫了「拒絕寫槽與停用槽」）。`rollback` 應該照常；請明寫。
6. 第一階段的結果給第二階段用：請寫明和 OTA 閘門一樣「拒絕也要記下、沒有紀錄就拒絕」（`sysupgrade -F` 會略過第一階段的失敗），以及 bench rom 有沒有覆寫（我建議沒有）。

### m4（design，權限）`mkfs.fat` 的目標要驗身分，不只驗大小

- 設計的事前檢查是「外層分割區的大小符合 `ab-layout`」。大小不是身分。`ab-layout` 的值錯了（我們自己的錯、一個改佈局的 PR），root 會把別的分割區格式化掉：p5（設定與 R）、p6（資料）。**修法**：格式化之前比對 GPT 的分割區名稱（bootA / bootB），並寫死一張不得格式化的清單：p1、p2、p4、p5、p6、執行中那一槽的外層。
- `tboot_elsewhere` 對掛在 `/boot` 的裝置放行（`batman-slot:460`，今天為了重用 p1）。「寫 A 槽時重用 `/boot`」拿掉之後，這個放行也要拿掉，否則 `ab-layout` 指到 p1 時擋不住。
- `ab-layout` 在 `/usr/share/batman/`，可寫層上的同名檔會蓋過 rom 的。比照鑰匙檔的做法只讀 `/rom/usr/share/batman/`（`254-p3-impl.md` §3.7.1）。
- （implementation detail）sysupgrade 第二階段的 ramfs 要帶 `ab-layout` 與 `mkfs.fat`（`platform-ab.sh:40,42` 的兩個清單），設計只提了後者。T5 的 sysupgrade 那一次會抓到。

### m5（design，安全，R79）「不得被信任」名單：第一輪的矛盾沒有了，檢查的位置對了；名單本身的契約還缺

第一輪 B-M3 的兩個問題都解了：v2.0 明確允許開發鑰匙並記錄，檢查放在鑰匙變成被信任的那一步。還會讓那把公開的鑰匙被信任的路：
1. **指紋的形式沒有定義**。OTP 存的是公鑰的雜湊，算法是佈建工具的；名單若存的是另一種形式（例如 PEM 檔的 sha256），比對會安靜地放行。名單要以鑰匙本身（RSA 模數）為準，或同時列出佈建工具用的那一種形式。
2. **名單和 repo 裡實際的鑰匙沒有綁在一起**。私鑰在 firmware repo，指紋在 Batman repo。有人換了一把開發鑰匙而沒更新名單，新鑰匙就不在名單上。加一個 gate：repo 裡任何附私鑰的開機鑰匙，指紋都必須在名單上。
3. **v2.3 的規則該是正向的**：「`boot.sig` 用釘選的量產公鑰驗得過」，不是「不是開發鑰匙簽的」。後者會放行第三把鑰匙或垃圾。
4. **切換的參數檔**放在哪、誰能改、預設值是什麼沒有寫。預設應該是拒絕開發鑰匙。現成的綁法：只有當映像裡的根是**演練根**時才允許開發鑰匙；換成真的 R 那一天自動變成拒絕，不靠有人記得改參數。
5. `boot-key=<指紋>` 那一行是 CI 自己報的。`release-sign.sh` 要自己用公鑰驗 `boot.sig` 來判定，不讀那一行。
6. **第三級的 EEPROM 映像**（內含開發公鑰加 `SIGNED_BOOT=1`）目前只有一句「不得用到別台」。它從第一天起就是名單的例外，所以例外要有邊界：記下實驗機的序號；映像檔的名稱標明用途、不放在燒卡工具會去拿的地方；做完之後重讀一次 OTP 與 EEPROM 設定，確認和 A15 的基準相同；刪掉卡上殘留的 `pieeprom.upd`（prior art A.3 的陷阱）。寫進 #115 的清單。

### m6（design，介面）燒卡工具「先驗 S 再寫卡」：三種建置各自怎麼驗沒有寫

今天所有 bench 卡都是 `wsl` 通道，沒有根、沒有簽章；bench 建置是 T 簽；`rel` 是 R 簽。「沒簽的包 → 拒絕」（T1）照字面做，開發卡全部燒不出來，於是一定會有一個略過的旗標，那個旗標就是 fail-open 的路。**修法**：由 payload 裡的 stamp 決定規則：通道是 `rel` → 必須在釘選的根下驗過；bench → T；一般 `wsl` / `ci` 而且映像裡沒有根 → 可以不驗。不設可以對 `rel` 略過的旗標。T1 三種各一個案例。

### m7（design，安全聲明）「第二級沒有新增強制」還缺的地方

檔首、§2.4 的表、gate 的名稱、§6f、§11、L0、示範的說法都寫了，比 v1 清楚得多。還會被讀成有保護的地方：
- §2.7 第 7 點「卡上的 … 因此就是發行的那一份」：只在燒卡當下成立，補半句。§2.4 的表引的是「§2.7 第 6 點」，應該是第 7 點。
- `docs/sp800-193-crosswalk.md:47,52,86` 三列把 #405 標成「🟡 v2.0 #405」，內容寫的是「EEPROM 驗 `boot.img` 簽章」「verity 驗 rootfs」。§12 的基準更新清單沒有這個檔。
- `255-threat-model.md` §3.0 的平台狀態：第一輪 m5 建議加一句「v2.0 的卡上有 `boot.sig`，沒有任何東西驗它，狀態仍是 OFF」，§12 沒有收。
- `405-prestart-decisions.md` 1a 的示範原句（「沒簽或簽錯的被拒」）還是沒有限定的寫法；#75 的成果三若引用同一句也一樣。設計 §11 改正了，請在來源處加註。
- T14（`halow-status` 的文字）加一條規則：不出現「已簽章／已驗證開機」這類字。既有的檔名 `BATMAN-VERIFIED` 指的是讀回比對，放在 `boot.sig` 旁邊容易被現場的人讀成驗過章；在 `halow-status` 的說明裡講清楚。

### m8（design，缺狀態圖的列）重燒是唯一的進場路，§6d 沒有它

第一輪 m7 第 4 點沒有處理。`lifecycle-states.md` 的 T11（重燒）之後節點回到 F1：擁有者要重新認領、重新加入網路，前一支手機的連結失效。§6d 補一列「T11：擁有者在這次重燒後看到什麼、要做什麼」；維護模式（MM）補一列「不變」與理由。

### m9（implementation detail）沒有東西保證新格式的清單帶的 key 8 恰好是那個常數

第一輪 m3 第 1 點的另一面。清單若沒帶 key 8，`update.go:339` 整段略過：舊節點要等傳完一百多 MB 才在 `parseSums` 被拒。`release-sign.sh` 與 `signrel.py` 對新格式的 payload：key 8 必須恰好一個值、等於常數，否則拒簽。測試放在發版工具的 PR。（M1 的修法若改了 key 8 的比對對象，這一項照新的定義。）

### m10（design，權限）`test-invalidate`「只在 bench rom 存在」與「`rel` 的 gate 拒絕它」是兩種不同的做法

`batman-slot` 是同一支腳本；今天分辨 bench 的方式是執行期讀 `/rom/etc/batman-build`（`:537`），而 sysupgrade 的 ramfs 裡沒有 `/rom`。請寫明是哪一種：執行期檢查（那麼動詞在 `rel` 映像裡也在，gate 沒有東西可拒），還是建置時拿掉。負向測試：production rom 上叫它 → 拒絕。

### m11（implementation detail）要加進真機測試的兩種情況

- A1 列了「有 `config.txt` 沒有 `boot.img`」與「不是有效的 FAT」。第 3 步還會留下第三種：**有效但空的 FAT**（格式化完、`config.txt` 還沒寫）。加進 T12。
- 文件說 walk 檢查「up to 8」個分割區；新佈局有九個，bootA 在 GPT 的第 7 個。開機程式的編號到底是數「內容是 FAT 的」還是數「分割區類型」，今天兩種算法結果相同，新佈局下 p8 / p9 的類型若設成和開機分割區一樣就會不同。T2 記下 p8 / p9 的類型，並在它們是空白時與將來寫了雜湊樹時各確認一次編號。

### m12（implementation detail）`release-build.yml` 和既有的 `build-release.yml` 只差字序

既有的那一支是上游留下的（推 tag 就跑、把映像附到 release）。`release-sign.sh` 比的是完整路徑，不會認錯；但人會。建議新檔取不會混淆的名字，並決定既有那一支在這個 fork 留不留。

---

## 逐個行為者

| 行為者 | 我試的 | 結果 |
|---|---|---|
| 遠端、無線對端 | 新的輸入只有更新包的三個名字 | 被簽章與名字白名單擋；沒有新入口 |
| 節點上的非特權行程 | `/boot`（vfat，預設遮罩，非 root 不能寫）、RUNDIR（0700）、`/dev/vcio` | 寫不到標記、改不了 EEPROM 的紀錄。沒有找到替低權限一方代做事的新介面 |
| 被攻陷的 provd、租戶容器 | 改傳輸中的 `metadata`；讓節點反覆格式化 | `metadata` 只造成拒絕；格式化的目標不來自更新包 |
| 被移除的成員或管理員 | 推舊版 | 版本規則不變。發行端的「舊內容新版本號」見 M2-c |
| 節點上的 root | 放標記；改目標槽外層一個位元組（M1）；經 p1 降 EEPROM（m1、m3） | 都做得到，都屬 S-A；後兩個是安靜的釘版方式，設計沒有列 |
| 拿到卡的人 | 同上，另加換掉任何東西 | 第二級不設防，設計明說。v2.3：p1 的 `sysupgrade.tgz`（m1）是設計沒看到的一條路 |
| 供應鏈／CI | M2 | 一個 design MAJOR |
| 我們自己的錯 | `ab-layout` 寫錯（m4）；p7–p9 放錯位置（M3）；換了開發鑰匙沒更新名單（m5）；燒卡略過驗章（m6）；調高 EEPROM 下限（m3） | 各自的發現 |

## 降版與選槽（重點區 7）

- `autoboot.txt` 在獨立、不簽的 p1：改得到它的人可以選另一槽。另一槽若低於下限，規則 3 已經把它停用（前提是 EEPROM 契約過，見 m3 第 2 點）；沒有低於下限，那是允許的。和今天等價。
- 被 root 或拿到卡的人救回來的槽（放回 `boot.img`、寫回 root 開頭、刪 BAD）：等於重燒舊版，L9，設計沒有宣稱擋得住。
- 「`boot.img` 在、root 有效、BAD 在」：只會出現在寫入的最後兩步之間，內容是通過規則 4 的新版；開得起來、不會被選。設計 §7 的說明成立。有人手動做出這個組合再把 `autoboot.txt` 指過去時，執行中的系統不會檢查自己這一槽的 BAD；這屬於上一點，不是新洞。
- 更新路徑的降版：節點端的規則不變，我沒有找到繞過的路。**發行端有一條**：M2 的 b + c。
- EEPROM 不符時規則 3 不動作：m3 第 2 點。

---

## 表：第一輪的發現，v2 解了沒有

| 第一輪 | 結論 | 依據 |
|---|---|---|
| A-M1 停用順序、「可開 + BAD」 | **解了** | §2.2 的順序、§7 的八種組合、boot-tidy 改看 `boot.img` |
| A-M2 `bootinfo` 的契約、loop 掛載 | **部分** | 格式對上了、loop 拿掉了；但 key 8 改成常數之後和重新格式化衝突（M1） |
| A-M3 佈局、FAT 的斷電行為 | **部分** | 重新格式化解了 FAT 的殘局；新佈局帶來 M1 與 M3 |
| A-M4、B-M5 EEPROM 只是警告 | **解了**，餘 m3 | §2.6 有擁有者、下限、拒絕的行為、生命週期列、T13 |
| A-M5 階梯圖、漏的假設 | **解了** | L0、L3、L4、L5；A1b、A12–A14 |
| A-M6 旁路失去進入方法 | **解了**，餘 m2 | §2.8 |
| A-M7、B-M4 唯一的產生者、讀者清單 | **部分** | §2.5 指定一支腳本；§6a 的讀者表有「缺」與補它的 PR。p1 的讀者沒列（m1） |
| B-M1 簽之前的比對沒有定義 | **部分** | §2.7 有了五個條件與重跑檢查；還缺 M2 的 a–f |
| B-M2 「CI 怎麼建 `rel`」沒寫 | **部分** | 有了入口、根的三個檔、產物過期、Actions 被停、演練根的生命週期；`rel` 的版本與 N 的擁有權、和 stamp 的 DIRTY 規則怎麼相容沒寫（M2-c） |
| B-M3 擋開發鑰匙的檢查矛盾、放錯地方 | **解了**，餘 m5 | §2.5：v2.0 允許並記錄；真正的檢查在 #115 的佈建；A15 |
| B-m1 `format=` 沒被簽到 | **解了** | §2.3、§6a（「任何能改包的人」） |
| B-m2 key 7 當格式判別 | **解了** | §2.3 不用 key 7 |
| B-m3 key 8 的三件事 | **部分** | 常數、整檔比對都有了；沒有東西強制清單帶它（m9）；新的衝突見 M1 |
| B-m4 loop 掛載中斷 | **不再適用** | loop 拿掉了 |
| B-m5 「沒有新增強制」的說法 | **部分** | 多數補了；餘 m7 |
| B-m6 A2 的證據 | **部分** | 說法收窄了；`boot.sig` 不在／垃圾／雜湊錯的三個真機案例沒有列進 T2 |
| B-m7 遷移的引用與測試範圍 | **部分** | 引用改了、T9 三條路；T10 沒寫要四條路各跑；「舊打包腳本配新 rootfs」靠單一產生者處理，沒有明列 gate；狀態圖的列沒補（m8） |
| B-m8 卡上的內容沒對到簽過的東西 | **解了**，餘 m6 | §2.7 第 7 點、T1 |
| B-m9 可重現沒有測試 | **解了** | §2.5 的 gate：建兩次比雜湊，範圍只到 `boot.img` / `boot.sig` |
| A 的 12 個 MINOR | 未逐條核對 | 留給審查 A |

## 表：STRIDE（每個邊界／資料流）

「不變」= 本設計沒有改到，既有的處置仍適用。括號內是對應的發現。

| 邊界／資料流 | S 冒充 | T 竄改 | R 否認 | I 洩漏 | D 阻斷 | E 提權 |
|---|---|---|---|---|---|---|
| B14 發行流程 ↔ 節點；F14 | 更新章不變 | 內容被 key 4 綁住；名字固定三個 | otalog 不變 | 無秘密 | 目標槽外層不合 → 更新永遠被拒（M1） | 更新包能寫進外層的只有兩個固定檔名；R115 維持 |
| F-405e CI → 擁有者的電腦 | 同 repo 別的 workflow / ref 的 run 有合法的來源證明（M2-a）；tag 上的 run（M2-b） | 快取、沒有雜湊的下載不在 commit 也不在來源證明裡（M2-e） | 來源證明沒有「誰觸發的」；同一個 run 可以重跑出不同內容，要記嘗試次數（M2-a） | 無秘密 | Actions 被停 → 出不了版，設計已寫 | 能推 main 或觸發的人決定 K 簽什麼；版本號是輸入（M2-c、f） |
| 擁有者的電腦：`release-sign.sh` 與 K | — | 「預期的 pin」沒有定義，比 7 個 hex（M2-d）；`boot-key` 是 CI 自己報的（m5） | 簽了哪一份有紀錄（§2.7 第 6 點） | K 在 YubiKey，不在本單 | 產物 5 天過期，設計已寫 | 開發鑰匙的允許條件靠一個參數檔（m5） |
| 鑰匙變成被信任的那一步（OTP／EEPROM；第三級與 v2.3） | 驗的是公開鑰匙時任何人都是簽章者 | 名單的形式與完整性（m5） | 第三級的實驗機沒有記序號（m5） | 私鑰公開，設計如此 | 燒錯不可逆 | 那批機器的開機鏈永久失效；R79 |
| B8 卡：槽的外層 | 第二級不驗章，設計明說 | 換任何東西；改外層一個位元組讓更新被拒（M1） | — | 映像是公開的 | 兩槽都刪 = 開不起來，和今天相同 | 不多於 root |
| B8 卡：p1（bootcfg） | — | `autoboot.txt` 選槽；標記；**`sysupgrade.tgz`、`recovery.bin`（m1）** | `halow-status` 印標記的來源與內容（要過濾，m2） | 無秘密 | 標記 = 上鎖；p1 掛不上 = 上鎖（m2） | 第二級：不多於 root。**v2.3：p1 上一個檔 = 以 root 寫檔（m1）** |
| 開機程式 ↔ 槽外層（EEPROM） | — | root 經 p1、或復原卡刷回舊版（m1、m3） | — | — | 節點不能更新、規則 3 不動作；App 的訊息不對（m3） | — |
| `vcgencmd` → `batman-slot` | 回答的是 `boot.img` 裡的 start4.elf | 輸出沒有契約（m3） | — | — | 讀不到 → 拒絕（fail-closed，對） | — |
| F-405b `batman-slot` → 外層與 root（含 `mkfs.fat`） | — | 唯一寫入者；目標的身分只驗大小（m4） | BAD 帶原因 | — | 第 3 步中斷之後出不去（M1） | `ab-layout` 可被可寫層蓋過（m4） |
| F-405d `bootinfo` → helper | — | 只解析 stdout，格式不變 | — | 不再印 `distroconfig` | `bootcfg` 的新意思造成 M1 | — |
| F-405f helper → `/boot/BATMAN-BYPASS` | — | root 或拿卡的人 | 有一行顯示 | 無 | 上鎖；「沒掛」被讀成「沒有」時反而照常讀 R（m2） | 旁路不比別的 F5 開（已查） |
| 燒卡（T11） | — | 三種建置各自怎麼驗沒有寫（m6） | — | — | p6 不擴大（M3） | — |
| B6 provd ↔ helper；B5 / B11 手機 ↔ 節點；B15 | 不變 | 不變 | 不變 | 不變 | reason 21 的文字對持續的狀態不對（m3） | 不變 |

## 表：R-n 涵蓋

| 要求 | 本設計對它 | 說明 |
|---|---|---|
| R39 發行者可信、客戶如何驗證 | **變弱，直到 M2 處理** | 「發行者」多了一次 GitHub run 與能推 main 的帳號；殘餘寫的只有前者的一部分 |
| R71 降版後舊權限不復活 | 維持 | 靠版本下限。EEPROM 不符時規則 3 不動作是往不安全的方向，理由要改（m3） |
| R75 讀不懂的狀態 fail-closed | 維持 | `ab-layout`、`/boot` 讀不到都拒絕；`/boot` 沒掛那一種要補（m2） |
| R76 斷電不留下修不好的狀態（精神） | **第 3 步的兩個中斷點沒有滿足**（M1） | 其餘中斷點我逐列走過，成立 |
| R77 經更新路徑的降版不低於下限 | 節點端維持；**發行端有一條路**（M2-b、c） | 舊內容配新版本號被 K 簽下 |
| R79 開發用的信任不進客戶的建置 | 方向對了，**名單的契約還缺**（m5） | 強制在 #115，本單交付的是名單與它的 gate |
| R80 安全事件看得到 | 略弱 | EEPROM 不符、p1 的標記在 production rom 上只有 App 的一個泛用原因碼（m3） |
| R82 等同 root 的權利 | 維持 | 沒有新增 |
| R115 啟動更新的權利不等於 root | 維持（略強） | 更新包寫不到 p1、標記、外層的 `config.txt` |
| R116 每種請求歸一個權威類別 | 不變 | 沒有新的 provd 動詞；`test-invalidate` 是 root CLI，要列（m10） |
| §10-7 發行者可信 | **變差**，設計已寫一部分 | 要寫進去的比 §2.7 現在那一句多（M2-f） |
| §10-15 開機鏈的鑰匙與不可逆的一步 | 不變 | V4 的答案（不能換）寫回安全架構，設計 §12 已列 |
| L9 實體降版、T-SE7 | 不變 | 設計正確地不宣稱 |
| `security-architecture.md` I-6 | 維持 | ssh sysupgrade 不驗更新章是既有的界線 |

## 這一輪之後

- **design 的 MAJOR 兩項（M1、M2）改完，整份再審一輪。** M1 請和 #255 的 session 一起定（`update.go` 是他們的檔）。M2 建議照末段的表格寫法。
- M3 與 m9、m11、m12 是 implementation detail，各有抓得到它的測試，可以進實作 PR 的清單，不擋凍結。
- 其餘 MINOR（m1–m8、m10）是 design：安全聲明、介面、擁有權，照規則不能歸到實作細節；改文字即可，不需要為它們再開一輪。m1 請務必在凍結前改掉那兩句，並寫進 #115 的清單。
- 設計自己列的凍結前提（A1 等要一台可重燒、可刷 EEPROM 的 Pi 4）我沒有異議；m11 的兩個案例請排進同一次真機。
- 請回報擁有者：`11922d9` 接受的殘餘是 §2.7 寫的那一句；M2 的 b–e 可以關掉、不該算在裡面，f 是另一種殘餘，要另外給擁有者看。
