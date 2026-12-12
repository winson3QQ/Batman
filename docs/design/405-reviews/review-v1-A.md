# #405 簽章開機設計 v1 — 審查 A（第 1 輪）

2026-12-12。審查對象：`C:\src\v203\Batman\docs\design\405-signed-boot-design-v1.md`（分支 `design/405-signed-boot`，HEAD `1075b27`，基於 main `36727b1`）、`405-slot-states.svg`、`405-ladders.mmd`。
重點：機制正確性（寫入流程與中斷表、擁有權、契約與另一側的讀者、生命週期、假設）。安全面由審查 B 主審，本份仍整份看過並附兩張表。

唯讀：沒有改任何 repo、沒有連任何節點、沒有對外發文。只產生這一個檔。

**裁決：APPROVE-WITH-CHANGES。** 結構（採用平台的 `boot.img` 載入、兩槽同一份映像、標記留在外層）站得住；但有 7 個 design MAJOR，依規則要改設計後整份重審。另外設計自己寫明 A1–A8 真機驗過之前不能凍結，本輪同意這一點。

| 嚴重度 | 數量 |
|---|---|
| BLOCKER | 0 |
| MAJOR | 7（全部 design） |
| MINOR | 12 |

## 0. 這次查了什麼、沒查什麼

- ✅ 讀完：設計、prior art、prestart 決定、`batman-slot`（全 1181 行）、`platform-ab.sh`（全檔）、`build-ab-payload.sh`、`build-gpt-ab-card.sh`、`build-ab-image.sh`、`92-batman-ramoops-fix`、`node/update.go`、`node/updwork.go`（worker、scan、parseSums、apply、status、tick、BootConfigSectionsOK）、`cmd/batman-provhelper/update.go`、`provstore/exec.go`、`release.Decide`、firmware 的 `build-firmware.yml` A/B payload 步驟、`stage2`、kernel config、`batman-config.lock`、`distroconfig.txt`；`405-sources/` 的 `relnotes2711.md`、`config_txt_boot/autoboot/conditional.adoc`、`eeprom-bootloader.adoc`、`bootflow-eeprom.adoc`、rpi-image-gen 的 `genimage.cfg.in.ext4`、`bootimg`、`image.yaml`。
- ✅ 固定輸入：`C:/src/Batman-app/docs/design/` 下的 `REVIEW.md`、`255-threat-model.md`、`security-architecture.md` 都存在，而且和 `C:\src\v203\Batman\docs\design\` 的同名檔逐位元組相同（`diff -q` 無輸出），兩邊都可用。`lifecycle-states.md` 讀的是 `C:\Users\yello\Desktop\Batman\v20\state-layout\`。
- ⚠️ 推論、沒有在這裡驗證：Linux vfat 的 rename / unlink 在斷電下的結果（M3），依據是我對 `fs/fat/namei_vfat.c`、`fs/fat/fatent.c` 的認識，firmware 樹裡沒有核心原始碼可對；已指名能定案的離線測試。
- ❌ 沒做：任何真機行為（A1–A8、DT 的值、loop 掛載）；威脅模型逐條重讀（只讀了 B8、B14、F14、L9、R39、R75–R79、R115、T-SE7、§10 的標題）；`ab-selftest.sh`、`tests/ab-card-invariants.sh`、`scripts/dv/*` 的內文沒有逐行讀，只用搜尋確認它們碰哪些檔。

## 1. Prior art 與現成平台

有 §0、§0a，來源齊，結構是「採用平台功能」，這一關過。沒有遇到專利文件；設計與 prior art 都寫明沒有做專利檢索，是否可自由實施仍是擁有者的決定。

兩處不足，分別進 M3（和官方範例不同的地方沒有對到需求）與 m9（平台已有的 `BOOT_WATCHDOG_TIMEOUT` 沒列）。

## 2. MAJOR

### M1（design）停用的順序反了：規則 3 不再冪等，而且「可開 + BAD」是一個沒畫出來的靜止狀態

**情境。** §3.2 把 `invalidate_slot` 定成「寫 `BATMAN-BAD` → 刪 `boot.img` → sync」。boot-tidy 停用低於下限的舊槽時，兩步之間斷電或被 TERM（autocommit 重啟）：留下 `boot.img` 在、BAD 在。下一次開機 boot-tidy 第一個判斷就是「已有 BAD → already disabled，return」，不會再刪 `boot.img`。這個低於版本下限的槽從此一直可開，直到下一次更新。之後只要開機程式落到它（已認定的槽在開機程式層失敗而 walk 過去，或 EEPROM 2026-09-23 的 PM_RSTS 誤讀走到第 1 分割區），節點就跑起低於下限的舊版。這正是 SL-7 規則 3 / T23 要擋的事。

今天不會這樣：今天先改 cmdline、後寫 BAD，中間斷電留下「不可開、沒有 BAD」，下次開機整個重做。

**證據。**
- 今天的順序：`batman-slot:416-421`（cmdline 在前、`:419` BAD 在後）。
- boot-tidy 的提前返回：`batman-slot:1097`；停用呼叫 `:1105`。
- 凍結基準明文要求這個順序與冪等：`255-sl7-slots.md:273`「BAD 的寫入順序沿用 `invalidate_slot`（先改 cmdline 再寫標記）」、`:393`「每一步之後斷電，下次開機整個重做，結果相同」；`lifecycle-states.md` T23「冪等檢查……還沒 BAD → 標 BAD」。
- 設計 §9 第 2 列說「和今天第 2 步之後相同」——不相同，順序相反。
- 狀態圖：§7 的表與 `405-slot-states.svg` 只有 S0、S1、S2；§9 第 2、9 列自己寫出第四種組合「可開 + BAD」，它在斷電後會一直停著，是狀態不是步驟。§8 沒有它的任何一列：開機程式會開它；boot-tidy 當它已停用；`halow-status` 與 App（reason 22「退路已失效」）說它不可用，實際上可開；`bootinfo` 回 `bad=1` 加一個有效的 `bootcfg`。

**改法。**
1. 停用（§3.2）改成先讓槽不可開、後寫 BAD（和今天、和基準一致）；或保留順序但把 boot-tidy 的「已停用」判斷改成「有 BAD **而且**沒有 `boot.img`」。兩者擇一，寫進設計。寫入開始（§3.1 第 2–3 步）維持現在的順序無妨，因為接著一定是整個重寫。
2. 狀態表與 SVG 補上「可開 + BAD」（以及若採第一種改法會出現的「不可開、沒有 BAD」），各寫：怎麼進來、怎麼出去、§8 每個依賴元件在這段期間做什麼。
3. 測試：SL-7 的 S7-T6（逐步切）套到新的停用動作，斷在兩步之間 → 下次開機後槽必須不可開。負向對照：照 v1 的順序跑，這一項要 FAIL。

### M2（design）`bootinfo` 的契約改了，另一側的讀者沒有對上；loop 掛載是不需要的新機制

**情境與證據。**
1. 設計說 S0 的槽 `bootinfo` 回 `bootcfg=-`（§6a、L2）。現有讀者 `parseBootinfo` 要求 `bootcfg` 是 64 個十六進位字元，否則整份當成讀不到（`node/update.go:108-112`）。結果：每一個 S0 的槽（寫入失敗、被規則 3 停用）在 helper 眼中是「沒讀到」，600 秒才重讀（`update.go:39`）；`status` 的 reason 22（`updwork.go:911`）出不來；`update.apply` 之前的檢查走 `!ok` 分支。設計寫「欄位名不變」，沒有列這個讀者要改什麼。
2. `bootcfg=` 的意思從「更新不會換掉的開機設定」改成 `sha256(boot.img)`，但它的兩個讀者沒有處理：`update.check` 拿它比對 key 8（`node/update.go:339-351`），`arm` 自己再讀外層的 `config.txt` 與 `distroconfig.txt`（`batman-slot:810-815`，外層沒有 `distroconfig.txt` → rc 18）。設計只說「key 8 省略」，沒說新節點收到帶 key 8 的清單時怎麼辦。
3. `BootConfigSectionsOK` 要求**兩個槽**的 `[pi4]` 段都對（`updwork.go:977-982`）。另一槽 S0 時沒有 `distroconfig` → 永遠 false → `ble-ok` 不再更新。§8 只列了 S1/S2 的那一列，S0 × 這個讀者沒有列。實際影響小（autocommit 的 BLE 閘門只警告，`batman-autocommit:633-641`），但規則要求有這一列。
4. 舊節點用 key 7 擋（§2.3、L3）會回 reason 4，App 顯示「要先裝中間版本才能更新到這版」（`app/rust/batman-proto/src/swupd.rs:123`）。這句話是錯的指示：不存在裝得上的中間版本。正確的那一句已經有了，是 reason 5「這版需要重燒卡，不能經 App 更新」（`swupd.rs:124`），由 key 8 觸發。
5. 為了讀 `distroconfig.txt`，`bootinfo` 要 loop 掛載 `boot.img`（§8、A11）。這個檔在新格式下是已驗的映像的一部分、兩槽相同、CI gate 已檢查 `[pi4]` 段（§2.5）；今天要在節點上讀它，是因為它是每張卡各自可變、更新不換的檔（`254-p3-impl.md:311`）。這個理由在新格式下不存在。loop 掛載卻帶來：核心以 root 解析一個 FAT 映像、巢狀掛載的清理（EXIT trap 只卸 `$BM`，`batman-slot:188`；loop 沒先卸，外層就卸不掉，之後每個槽指令 rc 14 到重開——註解記的 2026-12-05 那個問題）、沒有中斷表、每次 `bootinfo` 在槽鎖內雜湊 30–60 MB。

**改法（都用既有的東西）。**
- `bootcfg=` 維持原意：**更新不會換掉的開機設定的雜湊**。新格式下那就是外層的 `config.txt`，值是固定常數 `sha256("boot_ramdisk=1\n")`。S0 時照樣印得出來，解析器不用改。
- key 8 不省略，列這個常數。效果：新節點比對通過，同時驗了外層 `config.txt` 沒壞（補上 m4）；舊節點比不上 → reason 5 → App 顯示「需要重燒卡」。key 7 就不必拿來擋格式。
- `bootinfo` 不印 `distroconfig`、不做 loop 掛載；`BootConfigSectionsOK` 在新格式下的定義寫明（例如只看執行中韌體的 `coreFreqMinOK()`，`cmd/batman-provhelper/update.go:186-192`，加上 CI gate）。A11 與 F-405c 整段拿掉。
- 若仍要保留 loop 掛載：補它的中斷表、trap 的卸載順序、S0 時每個讀者的行為，並說明它擋的是哪一個實際會發生的情況。
- T15 的負向對照：把 S0 槽的真實 `bootinfo` 輸出餵給**未修改**的 `parseBootinfo`，v1 的格式要 FAIL。

### M3（design）卡片佈局在這一版定死，但 FAT 的大小與斷電行為沒有評估；有一條 S0 出不去的路

**情境。** §4 寫「這一版的格式要一次定對」，§2.1 沿用現有的分割表。現有的開機分割區是 64 MiB、FAT16（`build-gpt-ab-card.sh:93-95,116-117`；`build-ab-image.sh` 同），節點上沒有 `fsck.fat`（firmware `boards/ekh-bcm2711/batman-config.lock:1553` `dosfstools` 沒選）。新格式每次更新要在這個 FAT 上刪一個、寫一個 30–60 MB（A8 的數字）的檔。

- FAT 不是交易式的。寫 `boot.img.new` 途中斷電，可能留下 FAT 已配置、目錄項還沒指過去的叢集（lost clusters）。沒有 fsck，這些空間永遠回不來。今天一次最多漏一個散檔的量，分割區還有一半以上空著；新格式一次可以漏掉接近整個 `boot.img`。64 MiB 的分割區漏掉一次 30–40 MB，之後每一次更新都在第 5 步 ENOSPC。那個槽停在 S0，§7 寫的出路「下一次成功的更新」不存在，只能重燒。若是 A 槽，`autoboot.txt` 也在這個 FAT 上。
- A6 寫「rename 在斷電下只會是舊名或新名」。同目錄 rename 是「加新項、刪舊項」兩個寫入，結果有四種：只有舊名、只有新名、**兩個名字都在**（指向同一串叢集）、**兩個都不在**（叢集成為 lost）。§9 第 8、9 列只算了前兩種。「兩個都在」之後，下一次寫入的第 3 步會把同一串叢集釋放兩次，vfat 預設 `errors=remount-ro`，該 FAT 變唯讀到重開；A 槽時 `/boot` 唯讀，`commit`、`rollback`、`tryboot-other` 的標記都寫不進去（`batman-slot:382`）。「v1.6 斷電 110 次沒壞」量的是幾十個位元組的 `autoboot.txt`，不是 30–60 MB 的檔。（這一段的 vfat 行為是推論，見 §0；測試在下面。）
- 寫入前沒有空間檢查。今天 root 有（`batman-slot:649-651`，「寫任何東西之前」）；`boot.img` 放不放得下要到第 5 步才知道，那時舊的可開內容已經刪了。
- 官方範例的做法不同：每槽的開機分割區預設 96 M（`405-sources/rig_image.yaml:16`），`autoboot.txt` 在獨立的 `bootconfig` 分割區（`rig_genimage.cfg.in.ext4`），大檔的改寫不會碰到選槽的那個檔案系統。§0 的差異表給的理由是「現有卡的佈局」「不需要多一個分割區」；既然決定全部重燒，這是分割表唯一不花代價能改的時機，這個理由不足以回答上面的問題。`lifecycle-states.md` §6 還記著一條待查：v2.3 簽章開機下 p1 的寫入限制。

**改法。**
1. 設計補一節「分割區大小」：`boot.img` 的實際大小與上限（今天散檔加總多少要量）、外層 FAT 至少要是它的幾倍、今後幾年的成長，然後定分割區大小；T1 檢查「放完之後剩餘空間 ≥ 一份 `boot.img`」。
2. 對「`autoboot.txt` 留在 bootA」寫出平台做法不適用的具體需求，或採用獨立分割區。要擁有者決定（改分割表只有現在是免費的）。
3. precheck 加「刪掉舊的之後放得下新的」，在第 2 步之前拒絕。
4. §9 補 rename 的另外兩種結果，以及第 3 步清理時遇到兩個名字的處理。
5. 測試（離線、loop，能定案）：手工做出「兩個目錄項同一串叢集」與「lost clusters 佔掉一份 `boot.img`」的 FAT，各跑一次完整寫入，預期成功或有定義的拒絕；T7 的隨機斷電要統計落在第 5、8、9 步的次數，結束時比對 FAT 的已用叢集數與檔案大小總和。負向對照：64 MiB 加一份 lost 的映像，今天的流程要 FAIL。

### M4（design）EEPROM 版本變成承重條件，但仍只是警告；A5 的下限也不對

**情境。** 今天被停用的槽是「核心 panic 後回來」，和 EEPROM 版本無關（§2.2 自己這樣寫）；`batman-slot:162-167` 的註解明講舊 EEPROM 上讀回驗證是唯一的保護，所以只警告（`:168-175`、`platform-ab.sh:165-170`）。新設計把 S0 變成例行狀態（每次寫入的幾分鐘、每個被規則 3 停用的槽、每次寫入失敗），而 S0 能不能被略過完全靠 EEPROM。EEPROM 在板子上、不在卡上，重燒卡不會更新它；A/B 也不更新它（§4）。一塊舊 EEPROM 的板子插上新卡，落到 S0 就是卡在開機程式、要拔電。§4 只說「警告改成 A1 驗出來的版本」。

**證據（一手來源，`405-sources/relnotes2711.md`）。**
- `:193-199` 2026-02-23：`boot_ramdisk` 而找不到 `boot.img` 時，之前是直接離開這個開機模式、不做 partition walk。
- `:75-76` 2026-10-30：「Fix boot.img ramdisk check in earlier release. The check was too strict and would only pass verification on BCM2712.」——某個較早的版本在 2711 上過不了 `boot.img` 的檢查。是哪一版沒有寫。設計與 prior art 都沒提這一條。實驗台的 2026-09-23 落不落在受影響的範圍，不知道。
- `:21-27` 2026-11-17：`boot.img` 掛載後失敗才會繼續 walk（設計有提）。
- `:37-41` 2026-11-17：小於 65525 個叢集的 FAT32 被當成 FAT16，檔案找不到（和 m6 有關）。
- `:28-31` 2026-11-17：walk 的起點規則改了。SL-7 的量測（落到第 1 分割區的比例、約 68 秒）是在 2026-09-23 上做的，換了 EEPROM 要重量。

**改法。**
1. 設計定一個 EEPROM 下限（候選 2026-11-17，理由是上面四條），並寫明它是寫入與停用的**前提**：低於下限時 `node_checks` 拒絕寫槽、boot-tidy 不停用，或走 §2.2 的退路。要哪一種請擁有者決定。stage 2 的 ramfs 沒有 `vcgencmd`，檢查要落在 stage 1 與 `node_checks`。
2. 擁有權表加一列「EEPROM 的版本與設定」：誰寫、什麼時候、新卡第一次開機遇到舊 EEPROM 看到什麼。
3. A1–A8 的真機驗證要在選定的下限版本上做，不是在 2026-09-23 上；SL-7 §12 A4、A12 的數字在新 EEPROM 上重量後寫回基準。
4. 負向對照：同一張卡、S0 的槽，在低於下限的 EEPROM 上要重現卡住（或確認不卡），結果寫進設計。

### M5（design）和開機程式的那一段對話沒有階梯圖；有一個沒列的假設，它的讀者是 fail-open

**情境與證據。**
1. 本設計新增的核心介面是「`batman-slot` 寫外層 → 開機程式讀外層 → 開機程式經 DT 回報給使用者空間」。`405-ladders.mmd` 裡開機程式只有一條線和一句 Note，沒有任何一張階梯畫這段：讀 `autoboot.txt` → 外層 `config.txt` → `boot.img` 在或不在 → walk → 落到哪一槽；也沒有「不回應（卡住）」「拒絕（略過）」「中途重啟（開機途中斷電）」三種情況、線上的限制（EEPROM 版本、ramdisk 上限 180 MB、開機看門狗）、以及 B8 上惡意但格式正確的 `boot.img` 那一種。A1 就活在這段對話裡。
2. 沒列的假設：從 `boot.img` 開機時，`/proc/device-tree/chosen/bootloader/` 的 `partition`、`tryboot`、`rsts`、`boot-mode` 和今天的意義相同。讀它們的有 `assert_fw_sane`（`batman-slot:273-285`）、`node_checks` 的試用判斷、`on_committed`、`95-batman-storage` 的開錯槽修正（`:431-470`）、autocommit 的 `dt_tryboot`、`bootfacts.sh`。`assert_fw_sane` 遇到「不是這張卡的槽號」的值是**跳過檢查**（`:283`），所以值的意義一變，開錯槽的保護會安靜地失效。文件只說一般情況下 `partition` 是實際開機的分割區（`computers_config_txt_conditional.adoc:249`），release notes 另有一句 ramdisk 的 boot-mode 會經 DT 露出（`relnotes2711.md:849`）。
3. A1 還有另一半沒寫出來：walk 的時候，開機程式認不認得**另一槽**（外層只有 `config.txt` 加 `boot.img`、沒有 `start4.elf`）是可開的。官方文件對 Pi 4 的判準寫的是「contains `start4.elf`」（`computers_raspberry-pi_eeprom-bootloader.adoc:595`），同一句還有條件「does not have a valid `autoboot.txt`」，而我們的第 1 分割區正好有。#133 destructive 1/2 的類比不適用：那時退到的槽外層有 `start4.elf`。
4. 其他改到而沒畫的對話：`platform-ab.sh` stage 1 / stage 2 ↔ `batman-slot stage-root` / `apply`（stdout 一行的契約 `batman-slot:653-656`，更新包格式變了）；autocommit ↔ `boot-tidy`（動作換了，見 M1）；F-405e CI ↔ 擁有者電腦的 `release-sign.sh`（不回應 = 產物過期、拒絕 = 雜湊不符、惡意 = CI 給了格式正確的假產物），它在 B14 的上游，跨邊界。

**改法。**
- 補四張階梯：開機程式（含上面每一種情況與結束時各方的認知）、sysupgrade、boot-tidy、F-405e。
- 假設表加 A12（DT 的值）與 A1b（walk 認得新格式的另一槽、第 1 分割區有 `autoboot.txt` 時的行為）。T2 在兩個槽、一般開機與 tryboot 各記一次四個 DT 值並和今天的值比對；T12 明定「確實被帶到 S0 的槽又離開」的證據從哪裡讀（今天的證據是 pstore 裡那一槽核心的 panic，新設計下核心不會跑）。讀不到證據要 FAIL，不能算過。

### M6（design）節點狀態 S-bypass 失去觸發方式，6d 沒有列它

**情境。** `batman_bypass=1` 是核心命令列上的旗標，基準狀態圖有它的狀態（`lifecycle-states.md` §4 S-bypass、§3 `f5 bypass`），helper 讀 `/proc/cmdline`（`cmd/batman-provhelper/converge.go:279-283`）。設定它的方式是改槽外層的 `cmdline.txt`，DV 的 `scripts/dv/prov-chain0-254.sh:61-65` 就是這樣做。新格式下 cmdline 在 `boot.img` 裡、建置時固定，外層沒有這個檔。之後要進 S-bypass 只能重做一份 `boot.img`；第三級打開驗章後連這個也不行。§6d 的對照表沒有 S-bypass 這一列，§8 的工具清單沒有 `prov-chain0-254.sh`。

**改法。** 要擁有者決定 S-bypass 在新格式下怎麼進（bench 專用的第二份 `boot.img`、另一個不在簽章範圍的開關、或這個狀態改成只有 bench rom 才有），寫進 §6d 與基準；`prov-chain0-254.sh` 列進要改寫的工具。也請查還有沒有別的功能靠改 cmdline（本次搜尋只找到這一個產品用途，另有已不支援的 Pi 3 `scripts/e0/`）。

### M7（design）`boot.img` 的唯一產生者沒有定；流水線有一半沒寫；「沒有測試的讀者：無」不成立

**情境與證據。**
1. §6 說 `boot.img` 的內容由「建置（CI）」寫。今天組出開機分割區內容的地方有四個，來源各不相同：CI 的 A/B payload 步驟從 OpenWrt 映像的 p1 掛出來交給 `build-ab-payload.sh`（firmware `build-firmware.yml:301-316`、`build-ab-payload.sh:63-67`）；`build-gpt-ab-card.sh` 從備份目錄的 `bootA.tar`（`:41,144-157`）；`build-ab-image.sh` 從 `SRC_IMG` 的 p1 或 `BOOTDIR`（它產生可散布的 A/B 卡片映像，`boot_partition` 寫死 1 / 2）；以及本機的 `build-board.sh`（prestart 文件：到今天所有映像都在 WSL 上建）。設計要求兩槽逐位元組相同、只簽一次、卡上的那一份就是發行的那一份；四個地方各做各的就做不到。`build-ab-image.sh` 與本機建置在設計裡完全沒有出現。
2. OpenWrt 的映像自己會放 `cmdline.txt`（`root=/dev/mmcblk0p2`）、`partuuid.txt`、`config.txt`（只有 `include distroconfig.txt`）進開機分割區（firmware `target/linux/bcm27xx/image/Makefile:23-37`）。誰拿掉 `cmdline.txt`、誰加兩段 `[boot_partition=N]`、誰寫 `cmdline-a/b.txt`，設計沒有指到哪一支腳本。PARTUUID 常數會出現第四份（`batman-slot:45-46`、兩支卡片腳本、`boot.img`）。
3. prestart 決定明寫「CI 怎麼建 `rel`、產物保留多久、被停用時怎麼辦，會寫進 #405 的設計送審」，而且把發版工具那一節移到 #405。v1 有保留天數與 #534，沒有「CI 怎麼建 `rel`」（通道寫死在 `batman-release.env`、R 的公鑰不在 firmware 樹），`release-sign.sh` 只出現名字。
4. §6a 最後一句「沒有測試的讀者：無」。`release-sign.sh` 還不存在、測試寫的是「它自己的測試」；追溯表（§14）還沒寫。照規則，沒有測試的讀者要列成「缺」，附補上它的測試與 PR。
5. 受影響而沒列的檔（全 repo 搜尋 `cmdline.txt`、`distroconfig`、`start4`、`kernel8.img`、`BATMAN-BAD`、`bootinfo`、`mmcblk0p[13]`）：
   - 產生者：`scripts/build-ab-image.sh`。
   - 節點外的工具：`deploy/provisioning/fix-ramoops-dtbo.sh`（改 `/boot/overlays/ramoops.dtbo` 與 `/boot/distroconfig.txt`，新格式下 exit 1）。
   - 測試與 DV：`scripts/dv/prov-chain0-254.sh`、`prov-update-254.sh`、`prov-254.sh`、`s5-254.sh`、`slot-floor-255.sh`、`test-p3-payloads-254.sh`、`test-prov-update-254.sh`、`test-ud-recover-254.sh`、`prov-wbox-nocommit-254.sh`；`scripts/node/fw-boot-254.sh`、`prov-p9-254.sh`、`slotlock-lib-254.sh`；`scripts/daily-validation.sh`、`negctl-old-slot-254.sh`、`test-ab-selftest-254.sh`、`test-slot-traps-255.sh`、`test-slotlock-254.sh`、`test-s5-node-254.sh`；`tests/prov-p1/batman-slot-stage-root.sh`、`s5-payload.sh`、`s5-slot-lock.sh`、`p9-judge.sh`、`rbarm.sh`；`tests/sl7/slot-floor-255.sh`（`b_bad` 直接比對 `cmdline.txt` 的內容，`:114`）、`min-version-build-255.sh`；`tests/sl3/ota-gate-255.sh`；Go 的 `updwork_test.go`、`update_test.go`、`release/testdata/sums`。
   - 其中 `prov-update-254.sh`、`prov-p9-254.sh`、`fw-boot-254.sh` 在 helper 之外直接呼叫 `batman-slot bootinfo`，不在私有命名空間（見 m2）。

**改法。** 設計指名一支腳本是 `boot.img` 的唯一產生者（輸入、輸出、在哪個 repo），其餘三個地方只複製它的產物與 `boot.sig`；PARTUUID 與分割區號碼只留一個來源，T1 / CI gate 比對卡片的 GPT 與 `boot.img` 裡的 cmdline。補「CI 怎麼建 `rel`」與 `release-sign.sh` 的契約，或寫明它們在哪一份文件並在本設計裡留連結與「缺」的列。§8 的清單換成上面這一份。

## 3. MINOR

| # | 類別 | 內容 | 證據 | 改法 |
|---|---|---|---|---|
| m1 | implementation detail | 引用有誤。(a)「`updwork.go:669` 另有同樣的檢查」：那一行是 `bootClass` 的允許清單，不是「要求 `kernel8.img`」。舊節點在 App 路徑上拒絕新更新包的地方是 `parseSums` / `sumName`（`boot.img` 不是 `boot/` 開頭）→「SHA256SUMS names refused」，第一遍掃描、還沒碰槽。(b) `batman-slot` 先拒絕的是 `:606`（沒有 `boot/` 目錄），`:609` 走不到。(c) GUID 在 `:45-46`。(d) `node/update.go` 沒有 `tWrite`，寫入逾時是 `slotWriteT`。(e)「`update.go:29`」指的是 `cmd/batman-provhelper/update.go:29`，不是 `node/update.go`。結論（舊節點拒絕、寫入前拒絕）本身成立 | `updwork.go:507,616-655,660-678`；`batman-slot:599-609`；`cmd/batman-provhelper/update.go:24,29` | 更正引用 |
| m2 | design | 「`batman-slot` 在 helper 的私有掛載命名空間裡跑」只對 helper 呼叫的五個動詞成立（`write`、`arm`、`disarm`、`bootinfo`、`precheck-node`）。autocommit 呼叫的 `boot-tidy`（會掛另一槽的外層來停用）、`commit`、`tryboot-other`，操作員的 `rollback`、`apply`，stage 2，以及 DV 直接呼叫的 `bootinfo` 都不在。§9 只提了 stage 2 | `cmd/batman-provhelper/update.go:27-29,121`；`provstore/exec.go:97-99`；`batman-slot:181-192` 的註解 | §9 的「掛載與鎖」逐條路徑寫；被 KILL 後留下掛載 → 之後 rc 14 到重開，是既有行為，寫明 |
| m3 | design | `metadata` 不在 `SHA256SUMS` 裡，`format=2` 這一行沒有被更新章涵蓋；§6a 寫「更新包整體受更新章保護」不準確。被改只會造成拒絕，但格式的判定不該靠一個沒簽的欄位 | `build-ab-payload.sh:102-104`；worker 只對 `board`、`release`、`size` 交叉比對（`updwork.go:510-530`） | 以已簽的「恰好三個名字」為準；`format=` 只用來給清楚的錯誤訊息，這樣寫明 |
| m4 | design | 外層 `config.txt`「燒卡後沒有人寫」，壞了或不見沒有任何修復路徑，而且寫入前沒有檢查：更新會寫完、驗過，到 `arm` 才被拒（或設了旗標後開機程式略過那一槽），每次都白做 | §6a 第 3 列只說 `bootinfo` rc 18、不設旗標 | 在 `precheck-node` 檢查並回「需要重燒卡」；採 M2 的 key 8 做法就自動涵蓋 |
| m5 | implementation detail | 「沒有 cmdline → panic → 回預設槽」成立的原因不是 `panic=10`（它在缺的那個檔裡），是核心的 `CONFIG_PANIC_TIMEOUT=1`。設計沒給證據 | firmware `target/linux/generic/config-6.6:4422` | 補引用；CI gate 檢查這個設定還在 |
| m6 | implementation detail | `boot.img` 內層的 FAT 型別與叢集數沒有定（2026-11-17 之前小的 FAT32 會被誤判）；「可重現」沒有 gate；`boot.img.new` 不是 8.3 檔名，會用到長檔名目錄項 | `relnotes2711.md:37-41`；官方用 `mkfs.vfat --invariant`（`rig_genimage.cfg.in.ext4`） | 定型別與大小；CI 同一個 commit 建兩次比對雜湊；暫存檔用 8.3 檔名 |
| m7 | design | R76 的原文是「碰晶片的變更」的斷電順序，設計拿它當寫入保護標記的需求來源，對不上。§12 的基準清單少了 `219-protocol.cddl`（key 7–9 的語意）、`254-app-update.md` | `255-threat-model.md:1183`；`254-p3-impl.md:761` | 需求來源改成實際對應的條目，或寫明是沿用 #209 / SL-7 的既有設計；補基準清單 |
| m8 | implementation detail | 負向對照不齊：T4、T11、T12、T15 沒有寫「沒有這個改動會失敗」的那一半；T9 要涵蓋舊節點的三條路（App、`batman-slot write` / `apply`、sysupgrade）；T5 要 App 與 sysupgrade 兩條都跑（bench 的 `-wsl` 映像沒有根金鑰，只能走 sysupgrade） | §11 的負向測試清單 | 追溯表逐項補 |
| m9 | design | 現成平台對照缺 `BOOT_WATCHDOG_TIMEOUT` / `BOOT_WATCHDOG_PARTITION`：開機程式階段卡住時由看門狗重置並指定分割區。它正好對應「A1 不成立時卡在開機程式、要拔電」這條死路 | `computers_raspberry-pi_eeprom-bootloader.adoc:157-175` | 列進 §0a，寫採用或不採用的理由（它是 EEPROM 設定，和 M4 的擁有者同一題） |
| m10 | implementation detail | 舊節點走 sysupgrade 收到新更新包：stage 1 會通過（只查三個成員名），服務被停、進 stage 2 才被 `stage-root` 拒絕，然後重開。槽沒被動，但多一次重開。新節點的 stage 1 要自己查格式 | `platform-ab.sh:148-159,366-368` | 記進 T9 的預期；新的 `_ab_check_image` 加格式檢查 |
| m11 | implementation detail | 若保留 `sha256(boot.img)`：`bootinfo` 持槽鎖的時間變長，而其他呼叫者只等 3 秒就 rc 14 | `batman-slot:113-121` | 採 M2 就沒有這一項；否則量時間 |
| m12 | implementation detail | 規則 3 之外，`ab-selftest --destructive` 與 DV 也會直接改另一槽的外層來做壞槽，是「開關」的第二個寫入者 | §6c 那一列 | 改寫時讓它們經 `batman-slot` 的動詞或至少持槽鎖，寫進 §6 |

## 4. 設計對現有程式的說法，逐條核對

| 設計的說法 | 結果 | 證據 |
|---|---|---|
| 舊節點拒絕 `format=2` 的更新包，而且在寫任何東西之前 | ✅ 成立，但引用的行不對（m1）。三條路：App → `parseSums` 拒絕（reason 11，第一遍、沒碰槽）；`write` / `apply` / `stage-root` → `precheck` rc 13，在 `begin_write` 之前；sysupgrade → stage 1 通過、stage 2 拒絕後重開（m10） | `updwork.go:507,634-655`；`batman-slot:599-609,657-662,781-787`；`platform-ab.sh:366-368` |
| `GUID_A` / `GUID_B` 是常數，每張卡相同 | ✅ | `batman-slot:45-46`；`build-gpt-ab-card.sh:44-50`；`build-ab-image.sh` 同一組 |
| `batman-slot` 在私有掛載命名空間裡跑 | ⚠️ 只有 helper 的五個動詞（m2） | `cmd/batman-provhelper/update.go:29` |
| stage 2 沒有私有命名空間、之後一定重開 | ✅。另外確認 stage 2 的 ramfs 有 `mv`、`rm`、`mkdir`、`sync`，`sha256sum` 與 `flock` 由 `RAMFS_COPY_BIN` 帶進去，新流程的改名在那裡做得到 | firmware `package/base-files/files/lib/upgrade/stage2:38-47`；`platform-ab.sh:40` |
| 今天槽的外層沒有 `distroconfig.txt` 時 | `bootinfo` rc 18；`arm` 在 key 8 清單非空時 rc 18；`92-batman-ramoops-fix` 安靜跳過；helper 把那一槽當沒讀到，`BootConfigSectionsOK` 為 false，清單帶 key 8 時 `update.check` 回 reason 21 | `batman-slot:833-834,810-812`；`92-batman-ramoops-fix:34-38`；`node/update.go:339-342` |
| `invalidate_slot` 今天「和第 2 步之後相同」 | ❌ 順序相反（M1） | `batman-slot:416-421` |
| `:807` 是判斷「槽真的可開」的那一行 | ✅ 在 `arm`。`rollback` 與 `tryboot-other` 今天只看 BAD、不看 cmdline，新設計加上 `boot.img` 的檢查是變嚴 | `batman-slot:807,933-938,1062` |
| `92-batman-ramoops-fix` 在新格式下 `exit 0` | ✅ | 同上 |
| `BootConfigSectionsOK` 在 `updwork.go:967-985` | ✅（`:969-983`） | — |
| CI 產物保留 5 天 | ✅ | firmware `build-firmware.yml:328` |
| 沒有 initramfs、`CMDLINE_COMMON` 的內容 | ✅ | `batman-slot:54` |

## 5. 假設 A1–A11：哪些其實查得到

| # | 設計的狀態 | 審查結果 |
|---|---|---|
| A1 | 沒驗過，要真機 | 一手來源有直接的記載，不只是類比：`relnotes2711.md:193-199`（2026-02-23 之後找不到 `boot.img` 會讓 walk 跑）。但另一半沒有來源，而且文件的字面相反（M5 第 3 點）。仍要真機，三種情況之外加「walk 認得新格式的另一槽」 |
| A2 | 文件有 | 同意。prior art 自己列的未確認第 1 項（非 signed 模式會不會檢查 `boot.sig` 的 sha256 那一行）直接影響 §6a「`boot.sig` 壞了不影響開機」，併入 A2 的真機項 |
| A3 | 文件有 | ✅ 文件確認，而且文件寫明 `boot_partition` 是實際開機的分割區、walk 之後會和要求的不同（`computers_config_txt_conditional.adoc:233-249`），所以 walk 到 A 時會選到 `cmdline-a`。`config.txt` 目前只有 `include distroconfig.txt` 加 `[all]`，兩段條件要放在最後並以 `[all]` 收尾（實作細節） |
| A4 | 文件有 | ✅ `computers_raspberry-pi_bootflow-eeprom.adoc:98`、`computers_config_txt_autoboot.adoc:38`；我們的 `autoboot.txt` 本來就寫 `tryboot_a_b=1`（`batman-slot:384`） |
| A5 | 舊紀錄，要重讀 | 下限不對，見 M4 |
| A6 | 有真機統計 | 陳述本身不成立（四種結果），見 M3 |
| A7 | 要真機 | 同意 |
| A8 | 要量 | 同意；另外 ramdisk 上限 180 MB（`computers_config_txt_boot.adoc:146`）要進 CI gate |
| A9 | 設計保證 | 不足，見 M3 |
| A10 | 已查證 | ✅，引用更正見 m1 |
| A11 | 要查 | **從原始碼就查得到**：核心內建 loop（firmware `target/linux/bcm27xx/bcm2711/config-6.6:70` `CONFIG_BLK_DEV_LOOP=y`）、busybox `mount` 有 loop（`boards/ekh-bcm2711/batman-config.lock:5205`；`FEATURE_MOUNT_LOOP_CREATE` 沒開，`:286`）、`kmod-fs-vfat` 內建（`:5962`）。剩下只需一次真機指令確認。不過依 M2，建議整個不做 |
| 沒列 | — | A12：從 `boot.img` 開機時 DT 的四個值（M5）。A13：`CONFIG_PANIC_TIMEOUT=1`（m5，已有證據）。A14：選定的 EEPROM 版本上 PM_RSTS 誤讀的比例（M4） |

## 6. 狀態圖、圈、生命週期漏掉的

- **狀態**：「可開 + BAD」（M1）；外層 `config.txt` 壞掉的槽（m4：沒有出路的靜止狀態）；外層 FAT 唯讀或空間耗盡的 S0（M3：出路不存在）。
- **轉換**：`可開 + BAD →（規則 3）→ ？`（今天的碼：不動）；`S0 →（寫入）→ S0` 因 ENOSPC 永久成立時不是「由人決定次數」的圈，是死路。
- **死路**：§7 列了「兩槽都 S0」與「A1 不成立」。要再加：舊 EEPROM 落到 S0（M4）；lost clusters 佔滿外層（M3）。
- **節點狀態對照（§6d）**：缺 S-bypass（M6）；S-helper-idle、S-p6 下更新本來就做不了，不受影響，可各寫一句；F6 恢復原廠與 SL-7 基準 `255-sl7-slots.md:225`（T8 之後另一槽標不可開，用同一個 `invalidate_slot`）一致，沒有牴觸。
- **生命週期（REVIEW.md 第 3 項的列）**：缺「sysupgrade stage 1 / stage 2」各一列（m10、`/tmp` 預算 `platform-ab.sh:188-196` 要把 `boot.img` 算進去——現有算式是「除了 `root.squashfs` 以外的成員」，會自動算到，請在測試確認）；缺「autocommit 重啟時 boot-tidy 正在停用」（M1）；缺「板子的 EEPROM 低於下限」（M4）；缺「本機建置（WSL）」這條產生路徑（M7）。
- **指令 × 欄位**：缺外層 `config.txt` 一欄（誰讀、沒有人寫）與 `.new` 一欄；缺節點外的寫入者（卡片工具、selftest，m12）。
- **功能 × 功能**：缺 `batman_bypass`（M6）；缺 `fix-ramoops-dtbo.sh`（M7）。

## 7. STRIDE（每個邊界 / 資料流）

本設計碰到的：B8（卡）、B14（發行流程 ↔ 節點）、F14（更新機隊）、新增的節點內資料流 F-405a–d、節點外 F-405e。對 DFD 的增加：B14 上游多一個「開機簽章」步驟與一把公開的開發鑰匙；節點內多一個 loop 掛載（建議拿掉）。

| 邊界 / 資料流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B8 卡上的外層（`boot.img`、`boot.sig`、`config.txt`、標記） | 第二級不驗章，換一份照開；設計有寫明不宣稱（L9）。同意 | 拿到卡的人改任何東西；新增一點：刪掉 `boot.img` 比今天改 cmdline 更容易讓槽不可開，結果相同 | 無新紀錄；開機程式層的略過在節點上不留痕跡（M5：T12 的證據來源） | 映像是公開的，無秘密 | 兩槽都刪 = 開不起來（同今天）。**新增**：FAT 空間耗盡讓一個槽永久 S0（M3）；舊 EEPROM 落到 S0 卡住（M4） | 無 |
| B14 / F14 更新包 | 更新章不變（R → K，I-6 兩把鑰匙不變） | 三個名字的白名單比今天嚴；`metadata` 的 `format=` 不在簽章內（m3） | otalog 既有 | 無 | 大小由 key 3、key 9 限制；**新增**：格式正確但 `boot.img` 大於外層剩餘空間的已簽更新包會先毀掉備援槽再失敗（M3 第 3 點，屬我們自己的錯） | 更新包能寫進外層的名字固定兩個，寫不到 `autoboot.txt`、`config.txt`、標記。R115 維持 |
| F-405a worker → `batman-slot write` | 同一信任區（root → root） | 工作目錄在 root 專用的 run dir（既有） | 既有 | — | 逾時 600 秒既有 | 無 |
| F-405b `batman-slot` → 外層 | — | 順序問題讓低於下限的槽留在可開（M1） | — | — | 見 B8 | — |
| F-405c `bootinfo` loop 掛載 | — | 核心以 root 解析 FAT 映像；來源是已驗的更新包或卡（卡 = B8，拿到卡的人本來就能換核心） | — | 只印 `distroconfig`，上限 64 KiB | 掛載殘留 → 之後所有槽指令 rc 14（m2） | 無新權限。**建議整段拿掉（M2）** |
| F-405d `bootinfo` stdout → helper | — | 格式改動讓 S0 的槽變成「沒讀到」（M2） | — | — | 600 秒才重讀 | — |
| F-405e CI → 擁有者電腦 | 開發鑰匙公開，不是身分；同意 | CI 被換產物：靠簽前比對雜湊。**沒畫階梯、`release-sign.sh` 的契約沒寫（M5、M7）** | CI run 紀錄 | 無秘密 | 產物 5 天過期 → 重建；重建的 `root.squashfs` 是否同雜湊沒有說 | 能合併 firmware PR 的人決定映像內容（R39，既有信任） |

逐個行為者（摘要）：遠端、非特權行程、provd 被攻陷、租戶容器——沒有新的可達輸入，同意設計的結論。被移除的成員 / 管理員——更新權仍要擁有者當場簽，沒有變化。實體取得——不變，另加上面 D 欄的兩項可用性。供應鏈——保護在擁有者簽章前的比對，那一段還沒設計完。我們自己的錯——M1、M3、M4、M7 都屬這一類。

## 8. R-n 對應

| 要求 | 本設計 | 說明 |
|---|---|---|
| R77（經更新路徑的降版不能低於下限） | **弱化，直到 M1 修掉** | 規則沒改，但執行規則 3 的動作在斷電下會留下可開的低版槽 |
| R115（更新權不等於 root） | 維持，略為加強 | 可寫進外層的名字從一類變成兩個固定檔名 |
| R79（開發用的信任不得出現在客戶的映像） | 維持，條件是 §11 說的 CI gate 真的做 | gate 現在只對 `rel` 生效，而 CI 怎麼建 `rel` 還沒寫（M7） |
| R39（客戶如何驗證自己跑的東西） | 有材料，未成立 | 可重現的 `boot.img` 沒有 gate（m6） |
| R76 | 引用不適用 | 原文是碰晶片的變更（m7） |
| R75（讀不懂授權狀態的映像 fail-closed） | 不受影響 | 新舊格式互拒與它無關 |
| R82 / I-6（更新要兩把鑰匙） | 維持 | 沒有改 |
| I-10（較舊的槽不蓋掉較新的紀錄） | 維持 | 沒有改 |
| §10 殘餘風險 | L9（實體降版）不變；T-SE7 不變 | 新增的殘餘要寫進去：開機程式層略過 S0 依賴 EEPROM 版本（M4） |

## 9. 給下一版的順序建議

1. 先回答三個要擁有者決定的：分割表要不要趁重燒改（M3）、EEPROM 下限與它是不是前提（M4）、S-bypass 怎麼進（M6）。
2. 再改 M1、M2、M5、M7 的文字與圖。
3. A1（兩半）、A2、A5、A12 用一台可重燒的 Pi 4 在選定的 EEPROM 版本上驗；M3 的兩個 FAT 測試離線就能做，不用等板子。

依規則：有 design MAJOR 未解，改完後整份重審（第 2 輪）；同一個機制到第 3 輪還有 design MAJOR 就停下來回到擁有者。
