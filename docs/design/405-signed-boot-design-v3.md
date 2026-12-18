# #405 簽章開機（第二級）：設計 v3（凍結 2026-12-12）

2026-12-12。v2.0 成果三。前置決定：`405-prestart-decisions.md`。既有做法調查：`405-prior-art.md`。真機實驗紀錄：`405-bootloader-experiments.md`。
查證用的 main：Batman `d6e973ca`、firmware `30c5aec`。前兩版留在 `405-signed-boot-design-v1-history.md`、`-v2-history.md`。

**範圍（擁有者 2026-12-12）**
- 第二級：節點真的從 `boot.img` 開機；寫入保護搬到 `boot.img` 外面；更新包格式跟著改；**不驗章**（Pi 4 不燒 OTP）。第三級（EEPROM 的 `SIGNED_BOOT=1`）等有機器再做。
- 不做就地轉換：節點換新格式一律重燒卡，新舊更新包互相拒絕。只適用到 v3.0 之前。
- **卡的佈局維持六個分割區、編號不變**（v2 的九個分割區已撤回）。
- 開機程式（EEPROM）的版本是寫入與停用的前提。
- 旁路模式用 p1 上的標記檔進入。
- 發行流程的殘餘 R-a、R-b 由擁有者接受（§2.7）；R-b 的條件在第三輪後收緊（同時盜到 GitHub 帳號與擁有者的簽章電腦）。
- 卡的第一個分割區讀不到時節點上鎖；燒卡工具加「只修 p1」的模式（擁有者 2026-12-12，§2.8）。

**凍結**：第三輪兩位審查者 APPROVE-WITH-CHANGES、設計層級的 BLOCKER 與 MAJOR 都是 0（`405-review/review-v3-A.md`、`-B.md`）。設計類的 MINOR 已寫進本文；實作細節的各項在 §17，每項附測試。凍結後只有實作發現設計層級的問題才重開；**A3（改名在斷電下的結果）是唯一可能讓結構重開的假設，寫程式之前先離線定案**（§5）。

**第二級沒有新增任何強制。** 這份設計建立的是簽章的流水線與卡上的格式；拿到卡的人今天能換掉的東西，之後一樣能換。強制在 v2.3（#115）。凡是提到「簽章」的地方都照這一句讀。

## 0. 前兩輪審查之後

| 輪 | 結果 | 這一版怎麼處理 |
|---|---|---|
| 1（v1） | 兩位 APPROVE-WITH-CHANGES，12 個 design MAJOR | v2 逐項改 |
| 2（v2） | 兩位 APPROVE-WITH-CHANGES，6 個 design MAJOR；其中 5 個來自 v2 **新增**的兩樣東西：九個分割區的佈局、每次寫入先重新格式化 | **兩樣都撤回**（擁有者 2026-12-12）。不再用新增機制回應審查意見 |
| 3（v3） | 兩位 APPROVE-WITH-CHANGES，design BLOCKER / MAJOR 0；A：1 個實作 MAJOR、12 個設計 MINOR、8 個實作 MINOR；B：10 個設計 MINOR、2 個實作 MINOR | 設計 MINOR 寫進本文（條件、表列、措辭，不加機制）；實作項進 §17；**凍結** |

兩輪的共同點（兩位審查者都指出）：改了一個介面，另一側的讀者沒有全部找出來；條件列了，卻沒寫從哪裡讀、誰能偽造。v3 的做法：
1. **槽的那一半只留真機上做過的東西。** 2026-12-12 在第三台實驗機上做了八組開機程式的實驗（§5、`405-bootloader-experiments.md`），設計裡每一個關於開機程式的說法都對到其中一組；沒做過的列為假設並指名測試。
2. **佈局與編號一個位元都不動**，所以 v2 第二輪找到的那些讀者（`bf_pi4`、四處寫死的 `1|2`、p6 的第一次開機擴展）都不受影響。
3. **發行流程改成一張表**：每個條件從哪裡讀、怎麼驗、誰能偽造（§2.7）；來源證明的欄位在這個 fork 上實際產生並驗過。

第二輪各項的處理索引在 §15，第三輪在 §15a。

## 0a. Prior art 與採用的結構

採用 Raspberry Pi 官方 A/B 加簽章範例（rpi-image-gen `examples/signed_ota`，`405-prior-art.md` A.2、A.5）的這幾點：
- 每個槽的開機分割區（以下叫「外層」）放 `boot.img`、`boot.sig`、一行 `boot_ramdisk=1` 的 `config.txt`；開機要用的檔都在 `boot.img` 裡。
- 兩槽的 `boot.img` 逐位元組相同、只簽一次；`boot.img` 裡的 `config.txt` 用 `[boot_partition=N]` 選 cmdline。**（真機驗過：E2、E3）**
- `autoboot.txt` 不簽。
- 建置與發行簽章分兩步，簽章步驟只吃建置產物。

**和官方範例不同的地方**

| 不同處 | 原因 |
|---|---|
| `autoboot.txt` 不在獨立的分割區，而在 bootA（p1）的外層，和今天相同 | 今天有 133 行、約 40 個檔寫死分割區編號，另有靠「有沒有 p7」分辨板子的判斷（`bootfacts.sh:47`）與四處寫死的開機程式編號。v2 試過官方的佈局，第二輪審查找到它讓三個開錯槽的保護失效。不改佈局就不碰這些。真機上這個佈局的每一條路都驗過（E4a、E4b、E5b） |
| 外層另有 `BATMAN-BAD`、`BATMAN-VERIFIED`；p1 另有 `ab.good`、`BATMAN-TRYOTHER`、`BATMAN-BYPASS` | 既有的寫入保護與 SL-7（沿用 #209 與 `255-sl7-slots.md`）；平台不管寫到一半的槽 |
| `boot.img` 大小固定，更新時就地覆寫同一個檔，只改檔名 | 節點沒有修 FAT 的工具；不配置、不釋放叢集就不會留下收不回的空間（§2.2） |
| 不整個重寫槽的開機分割區 | 官方範例在裝置上用什麼方法寫開機分割區，調查沒有查到（第三輪 A-D10，留為調查的缺口）。不論它用哪一種，「整個重寫一個分割區」都不適用於 p1：p1 同時放選槽的 `autoboot.txt` 與各個標記，而且一直掛在 `/boot`；重寫它等於在寫入途中拿走選槽檔 |

沒有遇到專利文件（沒有做專利檢索）。

## 0b. 現成平台對照

| 平台 / 標準 | 它怎麼做 | 我們 | 結論 |
|---|---|---|---|
| Raspberry Pi 開機程式的 `boot_ramdisk`、`[boot_partition=N]`、`tryboot_a_b` | 從 `boot.img` 載入；依分割區選設定 | §2.1 | **採用平台功能**（真機驗過） |
| Raspberry Pi 開機程式的 `PARTITION_WALK` | 指定的分割區開不了就找下一個 | 槽不可開時靠它離開 | 採用（真機驗過：E4a、E4-A1b、E4b 暖／冷、E5a、E5b）；它是 EEPROM 設定，進契約（§2.6） |
| `BOOT_WATCHDOG_TIMEOUT` / `BOOT_WATCHDOG_PARTITION` | 開機程式階段卡住時由看門狗重置 | 對應「兩槽都開不了」那條死路（E6：綠燈恆亮、不回應） | **v2.0 不採用**：它是 EEPROM 設定，改它要重刷每一台的 EEPROM；E6 的死路要兩個槽同時壞才會到（產品不會對執行中的槽動手）。列為第三級與 #115 要評估的項目 |
| Android AVB 2.0 | 公開的 test key 與量產 key 分開；只有成功的槽推進版本 | 開發鑰匙公開；版本下限已在 SL-7 | 沿用做法 |
| Android `sign_target_files_apks` | 建置與發行簽章兩步 | §2.7 | 沿用做法 |
| SLSA Build L2、GitHub artifact attestation | 代管的建置平台簽署來源證明 | §2.7 | 採用平台功能（在這個 fork 上實測過） |
| GitHub environment 加必要審核者 | 發行的 job 要人核准，名字進來源證明 | 只有一個維護者帳號時審核者就是觸發者 | **v2.0 不採用**，有第二個維護者時開（§2.7） |
| U-Boot FIT、RAUC / Mender | — | Pi 4 的開機路徑是 start4.elf；寫入另一槽驗證後才可開的做法已在既有的 `batman-slot` | 不採用（平台不同）／沿用既有 |
| NIST SP 800-193 | 更新映像由授權者簽章 | 更新章已有；開機章 v2.3 才強制 | 本單補流水線，不宣稱達成 |

來源（全部列在 `405-prior-art.md`）：https://github.com/raspberrypi/rpi-image-gen/blob/master/examples/signed_ota/README.md 、 https://github.com/raspberrypi/documentation/blob/master/documentation/asciidoc/computers/raspberry-pi/eeprom-bootloader.adoc 、 https://android.googlesource.com/platform/external/avb/+/master/README.md 、 https://source.android.com/docs/core/ota/sign_builds 、 https://slsa.dev/spec/v1.0/levels 、 https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-193.pdf 。

使用者決定 2026-12-12：看過調查的結論後選第二級，開機驗證用平台的；同日決定重燒、EEPROM 版本為前提、旁路用標記檔；第二輪審查後決定佈局退回六個分割區、拿掉重新格式化；接受發行流程的兩個殘餘。

結論：採用（adopt）平台的 `boot.img` 載入、`[boot_partition=N]`、`PARTITION_WALK`、GitHub 的來源證明；沿用（follow）Android 的鑰匙分工與兩步簽章。**不新增機制。** 由我們自己帶的只有既有的三樣：寫入保護的標記（#209 與 SL-7 的既有設計）、版本下限（`255-threat-model.md` R77；官方明說 `boot.img` 沒有防降版）、更新章（R115、B14）。

## 1. 今天是怎樣

今天槽的外層放散檔，而且執行中會改（查證 `batman-slot`）：

| 外層的檔 | 誰寫 | 新格式 |
|---|---|---|
| `cmdline.txt`（槽的 root 與 `batman_slot=`） | `batman-slot` 每次寫入後重寫（`:708`） | 建置時固定，用 `[boot_partition=N]` 選 |
| `cmdline.txt` 指向不存在的 root + `BATMAN-BAD` | `invalidate_slot`（`:416-421`，先 cmdline 後 BAD） | §2.2 |
| `config.txt`、`distroconfig.txt` | 燒卡時放，更新不換；`92-batman-ramoops-fix` 改後者 | 進 `boot.img` |
| 核心、dtb、overlays、start4/fixup | 逐檔複製、逐檔讀回（`:677-700`） | 一個檔 |

- 沒有 initramfs。`boot.img` 是整個開機分割區內容的 FAT 映像。
- 兩槽 root 的 PARTUUID 是固定常數（`batman-slot:45-46`）。
- 兩槽的開機檔除了 `cmdline.txt` 以外逐位元組相同（第三台上比對了 366 個檔），未壓縮共約 21 MB（核心 13.2 MB、start4 三個約 6 MB、overlays 1.4 MB）。
- 「沒有 cmdline → 核心沒有 root → 重開」靠的是核心的 `CONFIG_PANIC_TIMEOUT=1`（firmware `target/linux/generic/config-6.6:4422`）。
- 今天外層是 64 MiB 的 FAT16；p1 永遠掛在 `/boot`（firmware `target/linux/bcm27xx/base-files/lib/preinit/79_move_config:17-18`）。

## 2. 設計

### 2.1 卡上的佈局

```
GPT   名稱     大小       外層的內容                                                   開機程式的編號
p1    bootA    128 MiB    autoboot.txt  ab.good  [BATMAN-TRYOTHER] [BATMAN-BYPASS]      1
                          config.txt  BOOT.IMG 或 BOOTOFF.IMG  boot.sig  [BATMAN-BAD] [BATMAN-VERIFIED]
p2    rootA    1536 MiB   （不變）
p3    bootB    128 MiB    config.txt  BOOT.IMG 或 BOOTOFF.IMG  boot.sig  [BATMAN-BAD] [BATMAN-VERIFIED]   2
p4    rootB    1536 MiB   （不變）
（保留的空隙，300 → 172 MiB；p5、p6 的起點不變）
p5    config   512 MiB    （不變）
p6    data     其餘        （不變，實體上最後）
```

- **起點**（MiB）：p1 4、p2 132、p3 1668、p4 1796、p5 3504、p6 4016。今天是 4、68、1604、1668、3504、4016（`build-gpt-ab-card.sh:93-99`）：兩個開機分割區各大 64 MiB，p2–p4 往後移，空隙縮小，**p5、p6 的起點與大小不變**（「只修 p1」與其他碰 p5、p6 的工具不受影響）。起點寫進 `ab-layout`，T1 比對。
- **分割區的個數、GPT 編號、實體順序、開機程式的編號（A = 1、B = 2）都和今天相同。** 改的只有兩個開機分割區的大小（64 → 128 MiB）與外層裡放的東西。p6 仍在最後，第一次開機的擴展不受影響（`95-batman-storage:219-232`）；沒有 p7，`bf_pi4`（`bootfacts.sh:47`）不受影響。
- 外層維持 **FAT16**（128 MiB、4 KiB 叢集，32768 個叢集）：真機上驗過的就是 FAT16 的外層。
- `boot.img` 是**固定 48 MiB 的 FAT16**（無 MBR）。內容今天約 21 MB；#109 的核心選項會讓核心變大，48 MiB 留了一倍以上的餘裕。真機上用過 24 與 32 MiB 的 FAT16 映像；48 MiB 的在第一張新卡上驗（T2）。ramdisk 的上限 180 MB（prior art A.1）進 CI gate。
- **檔名用全大寫的 8.3 檔名**：`BOOT.IMG`、`BOOTOFF.IMG`、`BOOT.SIG`、`CONFIG.TXT`。開機程式比對檔名不分大小寫（E6：Windows 寫成 `boot.IMG` 照樣載入）；全大寫的 8.3 檔名在 FAT 的目錄裡只佔一個 32 位元組的項目，改名時要動的位元組最少。文件裡為了好讀仍寫成 `boot.img`。
- dm-verity 的雜湊樹放哪裡**這一版不決定、不預留**：系統分割區裡 squashfs 後面緊接著可寫層（`batman-slot:650`），要另找地方；新增分割區會碰到 `bf_pi4` 那一類判斷。它和「程式用分割區名稱而不是編號」的重構一起在 #109 之後處理，到時實驗台再重燒一次（§16）。
- 這是 Pi 4 實驗台的佈局。v2.3 的 CM4 是新機器、eMMC，佈局在那時另定。

`boot.img` 裡面：
```
config.txt          既有內容 + [boot_partition=1] cmdline=cmdline-a.txt  + [boot_partition=2] cmdline=cmdline-b.txt + [all]
distroconfig.txt    既有內容，ramoops 與 [pi4] 段在建置時就是最終值
cmdline-a.txt       <CMDLINE_COMMON> root=PARTUUID=<GUID_A> batman_slot=A
cmdline-b.txt       <CMDLINE_COMMON> root=PARTUUID=<GUID_B> batman_slot=B
kernel8.img  *.dtb  overlays/  start4*.elf  fixup4*.dat
```
沒有 `cmdline.txt`，也沒有 OpenWrt 自己放的 `cmdline.txt`、`partuuid.txt`（firmware `target/linux/bcm27xx/image/Makefile:23-37`）。開機程式給了 1、2 以外的號碼時沒有任何一段成立 → 開機程式改用它內建的預設 cmdline（`root=/dev/mmcblk0p2 rootfstype=ext4`）→ p2 是 squashfs 掛不起來 → panic → 重開（A4，真機 E8）。

### 2.2 槽「能不能開」，以及為什麼不配置叢集

一個槽的三個值：

| 值 | 意思 | 誰看 |
|---|---|---|
| **I**：外層有名為 `BOOT.IMG` 的檔 | 開機程式載得起這個槽 | 開機程式 |
| **H**：root 分割區開頭是有效的 squashfs | 核心掛得起 root | 核心 |
| **B**：外層有 `BATMAN-BAD` | 這個槽被標成不可用（內容是原因） | `batman-slot`、helper、`halow-status` |

**可開 ⇔ I 而且 H（而且外層的 `CONFIG.TXT` 是那一行：開機程式要先讀到 `boot_ramdisk=1` 才會去找 `BOOT.IMG`）。** `batman-slot` 判斷「這個槽能不能被選」（`arm`、`rollback`、`tryboot-other`）一律看 **I、沒有 B、外層 `CONFIG.TXT` 等於常數、外層只有一個映像檔名**（今天 `arm` 看 cmdline，`:807`；另外兩個只看 B，`:933-938,1062`，所以是變嚴）。

**開關是檔名。** 燒卡時每個槽的外層放一個 48 MiB 的檔。它叫 `BOOT.IMG` 時槽可開，叫 `BOOTOFF.IMG` 時開機程式找不到它。
- 讓槽不可開 = 把 `BOOT.IMG` **改名**成 `BOOTOFF.IMG`。
- 更新 = **就地覆寫** `BOOTOFF.IMG` 的內容（大小固定，所以不截斷、不配置、不釋放），讀回驗過，再改名回 `BOOT.IMG`。
- 映像檔本身不配置、不釋放叢集，變的只有它的目錄項的名字。所以這個機制不會為了映像留下收不回的 48 MiB（v1 的「刪掉再新建」會；第一輪 A-M3）。小檔（`BATMAN-BAD`、`BATMAN-VERIFIED`、`BOOTNEW.SIG`、`BOOT.SIG`）照常建立與刪除，會動到配置表；斷在中間最多留下一個收不回的 4 KiB 叢集，無害（§17 的 T7 判準照這個寫）。
- 真機上的實驗是把 `boot.img` **改名拿開再改回來**（E4a、E4-A1b、E4b、E6 與各自的復原，含兩次冷開機），每次開機程式的行為都和「有沒有 `boot.img`」一致。改名的目標檔名沒有記在實驗紀錄裡；**就地覆寫沒有在真機上做過**（A2）。

**讓槽不可開（`invalidate_slot`）的順序：① `BOOT.IMG` → `BOOTOFF.IMG` → ② 清 root 的開頭 → ③ 寫 `BATMAN-BAD`。** 每一步之後 sync 並讀回。
- ① 之後開機程式就載不起這個槽。這是主要的開關。
- ② 是第二層：就算之後檔名又被改回去（有人動過、或 §9 的中斷組合），核心也掛不到 root。它**不能**防止開機程式卡住；它防的是「標成停用的槽還跑得起來」。
- ③ 最後才寫，所以「有 B」就表示前兩步都做完了，和凍結的基準一致（`255-sl7-slots.md:273`）。
- **冪等**：boot-tidy 判斷「已停用」改成「沒有 `BOOT.IMG`」，不是「有 B」（今天 `:1097`）。
- **外層同時有兩個映像檔名時**（§9 的「兩個名字」）：**跳過 ①**，只做 ②、③。任何檔案動作都不以一個已存在的名字為目標：vfat 改名到已存在的名字會釋放兩個名字共用的那串叢集（第三輪 A-M1、B-m11）。結果是「I – B」，和 EEPROM 未驗證時的半套停用同一個狀態。
- **外層掛得起來但檔案動作失敗時**（目錄壞了、唯讀）：不在第 ① 步就放棄；照做 ②（它不需要外層），再試 ③，最後回報失敗。槽至少在核心那一層開不起來（第二輪 A-M5）。
- **外層掛不起來時**：`invalidate_slot` 不動作，回報「外層不可用」（rc 18）。開機程式本來就略過不是有效 FAT 的分割區（E5a）；而「掛不起來」也可能只是這一次的讀取錯誤，凍結的規則是「讀不到 → 不動作」（`255-sl7-slots.md` §4.2；`batman-slot:1087-1088`），清掉一個健康的退路槽的 root 不划算（第三輪 A-D2、B-m11）。寫入的事前檢查本來就要求外層掛得起來，所以寫入不會走到這裡。
- 「清 root 的開頭」的長度要讓 squashfs 與 ext4 都認不出來（cmdline 是 `rootfstype=squashfs,ext4`；ext4 的超級區塊在 1024 位元組處）：清前 64 KiB。

**改名在斷電下的結果**：Linux 的 vfat 改名是「加一個新名字的目錄項、刪掉舊的」。兩個項目在同一個磁區時是一次寫入，否則是兩次，中間斷電有四種結果：只有舊名、只有新名、兩個名字、兩個都不在。四種在 §9 都有對應的處理；「兩個名字」時停用跳過改名（上面），寫入拒絕，所以不會演變成重複釋放。「兩個都不在」時那 48 MiB 就收不回來了：外層 128 MiB 放得下再新建一個（§3.1 的事前檢查），第二次才會放不下。

**A3 已離線定案（2026-12-12，`405-a3-rename-replay.md`；工具與原始紀錄在 `tests/405-a3/`）。** 60 個情境，用 Linux 自己的 vfat 錄下改名的每一次磁區寫入，再把每個前綴與同一次 flush 之間的每個子集合重播回去：
- 新舊兩個目錄項在**同一個磁區**時（B 槽外層全部；A 槽外層前面沒有空位時），改名只寫一個磁區，**只有「舊名」「新名」**。
- 新目錄項落在**另一個磁區**的空位時（只會發生在 A 槽外層：p1 的目錄項超過一個磁區），四種結果都會出現，另外還有第五種：**名字在、大小 0、沒有叢集**（舊名已刪，那 48 MiB 收不回）。
- `dirsync` 讓每一步各寫一次、中間沒有 flush，連同磁區的情況也會壞，**不採用**。

**擁有者 2026-12-12 決定：照現有結構。** 五種結果都落在安全的地方（拒絕寫入、停用跳過 ①、「只修 p1」、重燒），沒有一種會被記成做完而沒做完；代價是 A 槽在更新途中、毫秒級的窗口斷電時，那一槽可能不能再寫，要修卡（身分與資料保留）。第五種結果由事前檢查「大小不對 → rc 21」處理（§3.1）；開機程式碰到大小 0 的 `BOOT.IMG` 會怎樣，在第三塊 Pi 4 上試過（T-A3b = E9，2026-12-12）：**tryboot 選到它時開機程式卡住**，不會走到另一槽；拔插電清掉 tryboot 後回到預設槽。它若是**預設槽**會怎樣沒有試，推論是每次上電都卡（見 §7 死路）。

### 2.3 更新包的新格式

```
SHA256SUMS   metadata   boot.img   boot.sig   root.squashfs
```
- **格式由簽過的 `SHA256SUMS` 決定**：恰好三行，名字是 `boot.img`、`boot.sig`、`root.squashfs`。其他一律拒絕。`metadata` 的 `format=2` 不在簽章範圍內（`build-ab-payload.sh:102-104`），只用來給清楚的錯誤訊息。
- `boot.img` 的大小必須恰好 48 MiB；不是就拒絕（就地覆寫的前提）。
- 檢查的三個地方：helper 的 worker（`parseSums`）、`batman-slot` 的 precheck、`platform-ab.sh` 的第一階段（今天它只查三個成員名，`:155-158`，舊節點因此要到第二階段才拒絕、多一次重開；新的第一階段就查）。
- 更新清單（`254-p3-impl.md` §3.7.1，`219-protocol.cddl`）：
  - **key 8 列一個常數**：`sha256("boot_ramdisk=1\n")`，外層 `config.txt` 的雜湊。意思不變：「更新不會換掉的開機設定」。外層的 `config.txt` 只在燒卡時寫，之後沒有任何程式寫它（v2 的重新格式化會重寫它，那個衝突隨 v2 一起撤回）。新節點的 `bootinfo` 回同一個值 → 通過。舊節點的 `bootcfg` 是它自己的 `config.txt` ‖ `distroconfig.txt` → 對不上 → reason 5，App 顯示「這版需要重燒卡，不能經 App 更新」（`app/rust/batman-proto/src/swupd.rs:124`）。
  - 外層 `config.txt` 壞了 → 也是 reason 5，這時它說的是實話（要重燒）。副作用：有 root 或拿到卡的人改那個檔一個位元組，這台就不能更新；他們本來就能做更糟的事（§11）。
  - key 7 照原意用，不拿來擋格式。key 9 = `boot.img` 加 `boot.sig` 的大小。
  - 發行工具（`signrel.py`、`release-sign.sh`）對新格式的清單**強制** key 8 等於那個常數，不等就拒簽（第三輪 B-m12）。
- 互拒（已查證原始碼；第二輪兩位審查者各自重查過四條路）：
  - 舊節點收到新包：App 路徑 → `parseSums` 拒絕（`updwork.go:507,634-655`），沒碰槽；加上 key 8 的 reason 5。`batman-slot write` / `apply` / `stage-root` → precheck rc 13（`:606`），在 `begin_write` 之前。ssh sysupgrade → 第一階段通過、第二階段拒絕、重開，槽沒被動（`platform-ab.sh:366-368`）。`sysupgrade -F` 與 bench 的 `NO_MAINT` 都過不了 precheck。
  - 新節點收到舊包：三個地方都因為名字不是那三個而拒絕。
- **Pi 3 的卡**：`batman-slot` 是兩種板子共用的。`pi3` 佈局上所有寫槽的指令照舊走舊的散檔路徑，新格式的更新包在 `pi3` 上拒絕（rc 18）；Pi 3 已不在量產支援內（擁有者 2026-12-12），不為它做新格式。`ab-card-invariants.sh` 的 `pi3` 案例保留（第三輪 A-D11）。
  - **補記（擁有者 2026-12-13，實作的程式碼審查提出）**：helper 是兩種板子共用的，它的 worker（`parseSums`）只收新格式，所以 **Pi 3 節點不能再經 App 更新**（收到舊格式的包回原因碼 11）；Pi 3 只用 ssh sysupgrade（`batman-slot` 在 `pi3` 佈局照舊走散檔路徑）。擁有者接受，不在 helper 保留舊格式。

### 2.4 兩個章的順序

```
CI 建置 ─► boot.img ─► 開機簽章（開發鑰匙，公開）─► boot.sig
                  SHA256SUMS = sha256(boot.img, boot.sig, root.squashfs)
        擁有者的電腦：release-sign.sh 用 K（YubiKey）簽 S，S 的 key 4 = sha256(SHA256SUMS)
```
先開機章，後更新章。更新章涵蓋 `boot.sig`。開機鑰匙與 K 是兩把。

| 東西 | 開機章（v2.0：開發鑰匙） | 更新章（R → K） |
|---|---|---|
| `boot.img` | 簽了，**沒有人驗**（E1b、E1c：沒開 `SIGNED_BOOT` 時開機程式完全不讀 `boot.sig`） | 蓋到 |
| `boot.sig` | — | 蓋到 |
| `root.squashfs` | 沒蓋到（dm-verity 之後才經 cmdline 蓋到） | 蓋到 |
| `metadata` | 沒蓋到 | 沒蓋到（只交叉比對 `board`、`release`、`size`） |
| 外層 `config.txt`、標記、`autoboot.txt` | 沒蓋到（平台的設計） | 沒蓋到；外層 `config.txt` 經 key 8 比對 |
| 卡上的內容（燒卡時） | — | 見 §2.7 第 7 列 |

防降版：開機章不擋舊版（prior art A.7）。擋舊版的是既有的：清單的 key 6 / key 7、rom 的版本下限、SL-7 規則 3。本設計不新增。

### 2.5 `boot.img` 的唯一產生者與開機開發鑰匙

**唯一的產生者：firmware repo 的 `scripts/make-boot-img.sh`。**
- 輸入：OpenWrt 建出來的開機分割區內容、`ab-layout`、`SOURCE_DATE_EPOCH`（= firmware 的 `version.date`）。
- 做的事：拿掉 `cmdline.txt`、`partuuid.txt`；`config.txt` 加兩段條件；寫兩個 cmdline 檔；做 48 MiB 的 FAT16 映像（`mkfs.fat --invariant` 加 `mcopy`，檔案順序與時間固定）；叫簽章腳本產生 `boot.sig`；輸出一行 `boot-key=<指紋>`。
- 呼叫它的：CI（`build-firmware.yml`）與本機的 `build-board.sh`。**其他地方只複製它的產物**：`build-ab-payload.sh`、`build-gpt-ab-card.sh`、`build-ab-image.sh`、firmware 的 `local-ab-tar.sh`、`fast-build.yml`。今天這五個地方各自從不同來源組開機內容。
- **佈局的單一來源**：Batman feed 的 `usr/share/batman/ab-layout`（兩個 PARTUUID、兩個槽的 GPT 編號、兩個槽的開機程式編號 1 與 2、兩個分割區的大小、`boot.img` 的大小）。它在唯讀的 rom 裡讀（`/rom/usr/share/batman/`，和既有的鑰匙檔同一個規則：可寫層上的同名檔不算，`254-p3-impl.md` §3.7.1），避免被可寫層蓋過。`batman-slot`、兩支燒卡腳本、`make-boot-img.sh`（經釘選的 feed commit 取得）都讀它。CI gate 與 T1 比對卡的 GPT 與 `boot.img` 裡的 cmdline。
- **`batman-slot` 的 `fw_part` 改成從 `ab-layout` 取編號**，不再數「內容像 FAT 的分割區」（`:242-259`）。真機上的事實（E5b）：p1 的開機磁區壞掉時，開機程式仍把 p3 叫「2 號」，而 `fw_part B` 算成 1。當時產品是安全地拒絕（`is-trial` 回 2、autocommit 不認定也不退回），但那個數字是錯的。`assert_fw_sane` 同時改嚴：開機程式回報的值不是 1 或 2 → 拒絕（今天是跳過檢查，`:283`）。`count_fats` 的檢查保留，只用來偵測外層壞掉，不用來算編號。
- **可重現**：CI 在同一個 commit 上把 `make-boot-img.sh` 跑兩次，`boot.img` 與 `boot.sig` 的雜湊必須相同（gate）。`root.squashfs` 不可重現（#73）。

**開機開發鑰匙**
- RSA-2048，公開放在 firmware repo（決定 1c），檔名與檔頭寫明「任何人都能簽，不是信任的依據」。放進去之前先確認 GitHub 的秘密掃描不會擋下推送或對這個 fork 發警示；會的話改放 Batman repo 並記下結果。
- 簽章是一支可抽換的腳本（輸入 `boot.img`，輸出 `boot.sig`），用 `rpi-eeprom-digest`。
- **「不得被信任」名單**：Batman repo 的 `scripts/dev-boot-key.fpr`，一行，內容是**開發公鑰的 SHA-256**，算法和 OTP 裡存的一樣（公鑰的雜湊，row 47–54），所以佈建工具可以直接拿要燒的值來比。CI 有一項檢查：repo 裡那把開發鑰匙算出來的值等於名單上的值（名單與鑰匙不會各走各的）。
- 它被信任的實際途徑只有一種：公鑰的雜湊被寫進某台機器的 OTP 或 EEPROM。所以檢查在那一步：**#115 的 OTP / EEPROM 佈建工具拒絕寫入名單上的值**；從有量產鑰匙起再加正向的檢查（只准寫入釘選的量產鑰匙）。本單不做佈建；這兩條寫進 #115 的清單與 `security-architecture.md` §3 M3（§12）。
- 第三級的實驗機會在 EEPROM 放開發公鑰並設 `SIGNED_BOOT=1`：那份 EEPROM 映像與卡上的 `pieeprom.upd` 只能留在那一台，做完刷回；寫進第三級的步驟（#115 的清單）。
- `release-sign.sh` 對開機鑰匙：它自己算出驗得過 `boot.sig` 的那把公鑰的指紋來判斷，不讀 CI 印的 `boot-key=` 那一行（那一行只給人看）。參數檔（Batman repo，經 PR 改）的**預設是拒絕開發鑰匙**；v2.0 的設定是「只在映像信任的根是演練根時允許開發鑰匙」，兩個條件都要成立，並在簽章紀錄寫明 `boot-key=dev`。從第一個量產鑰匙存在的版本起，`rel` 加開發鑰匙 → 拒簽（第三輪 B-m12）。
- 現在（v2.0）沒有任何機器信任它：第三台的 OTP row 47–55 全部是 0、EEPROM 沒有 `SIGNED_BOOT`（已讀出）；另外兩台在交接時讀（A6）。

**CI gate**（名稱帶「format」不帶「secure」）：`boot.sig` 用開發公鑰驗得過 `boot.img`，改一個位元組就驗不過；`boot.img` 恰好 48 MiB；**裡面的檔是允許清單**：`config.txt`、`distroconfig.txt`、`cmdline-a.txt`、`cmdline-b.txt`、`kernel8.img`、`start4*.elf`、`fixup4*.dat`、`bcm2711-*.dtb`、`overlays/` 下的 `.dtbo` 與 `README`，其他一律拒絕（特別是 `cmdline.txt`、`partuuid.txt`、`pieeprom.*`、`recovery.bin`、`autoboot.txt`、`tryboot.txt`）；`kernel8.img`、`start4.elf`、`fixup4.dat`、`bcm2711-rpi-4-b.dtb` 必須在（第三輪 A-D9）；**兩個 cmdline 檔的內容逐位元組等於** `<CMDLINE_COMMON> root=PARTUUID=<GUID> batman_slot=<X>`（所以 `batman_bypass=1`、`init=` 之類進不來，第三輪 B-m6）；`config.txt` 有兩段條件且號碼等於 `ab-layout`；`distroconfig.txt` 的 `[pi4]` 段是最終值；可重現；`CONFIG_PANIC_TIMEOUT=1`。**同一組檢查 `release-sign.sh` 在擁有者的電腦上重跑。**

**檢查從節點搬到發行端**：今天節點自己寫 cmdline，更新換不掉 `config.txt` / `distroconfig.txt`，worker 拒絕這些名字（`updwork.go:651-655`）。新格式下這些都在 `boot.img` 裡，節點把它當成一個不透明的檔。拿到 K 的人本來就決定核心與 rootfs，所以沒有人因此多得到什麼；但原本由節點做的拒絕，現在由上面的允許清單在 CI 與 `release-sign.sh` 做（§11）。

### 2.6 開機程式（EEPROM）的契約

EEPROM 在板子上、不在卡上：重燒卡不更新它，A/B 也不更新它。新的開關讓「槽不可開」這個例行狀態靠它離開。

- **已驗證的版本：2026-09-23**（`vcgencmd bootloader_version` 的 timestamp 1790164934；設定是 `BOOT_UART=0 WAKE_ON_GPIO=1 POWER_OFF_ON_HALT=0`，沒有 `PARTITION_WALK`、`BOOT_ORDER`、`SIGNED_BOOT` 那幾行，也就是預設值）。§5 的八組實驗都在這一版上做。實驗台三台都是這一版（另外兩台依 #133 的紀錄，交接時重讀）。**更正（2026-12-17）**：這句引用的是舊紀錄，沒有實際讀過；實際讀到 47ee 是 2026-01-09，6c89 的設定多一行。**加入（2026-12-18）：2026-11-17**（timestamp 1794947999，同一組設定 `e60abc25…`），在 45d7 上重跑實驗組，結果見 `405-bootloader-experiments.md` 最後一節；擁有者決定三台都換到這一版。
- **規則：`batman-slot` 只在「已驗證清單」上的版本寫槽與停用槽。** 清單是 rom 裡的一個檔（`/rom/usr/share/batman/eeprom-verified`，一行一個 timestamp），今天只有上面那一個（2026-12-18 起加上 2026-11-17，見上一點）。一個新的 EEPROM 版本要先在實驗機上跑過 `405-bootloader-experiments.md` 的那一組才加進清單（經 PR）。這比「下限」嚴：比它新的版本也不是自動可用（官方更新紀錄裡 2026-11-17 改了 walk 的起點規則，行為會不同）。v1、v2 寫的「下限候選 2026-11-17」是照文件推的，撤回。
- **設定**：驗過的是一組確切的設定，所以比對整組：`vcgencmd bootloader_config` 的 `KEY=VALUE` 行（去掉註解與 `[all]`）的集合，要等於清單上那個版本記下的集合（今天是 `BOOT_UART=0`、`WAKE_ON_GPIO=1`、`POWER_OFF_ON_HALT=0`）。多一行 `BOOT_ORDER`、`BOOT_WATCHDOG_*`、`PARTITION_WALK=0`、`SIGNED_BOOT=1` 都算不符（第三輪 A-D7）。清單的格式因此是一行一個 `<timestamp> <設定的 sha256>`。
- **讀它的輸入**：`vcgencmd bootloader_version`（取 `timestamp` 那一行的十進位數字）與 `vcgencmd bootloader_config`（逐行 `KEY=VALUE`）。
- **兩種結果分開處理**（第三輪 A-D7）：
  - **讀不到**（指令不在、逾時、格式不符）→ 這次不寫槽、不停用（和供電不足同一類），rc 18，App 照既有的「請稍後再試」。它可能是暫時的。
  - **讀到了，不在清單上或設定不符** → 會持續的狀態：`batman-slot` 拒絕寫槽，**rc 21**（新的退出類別，專給「要維護者處理」）→ helper 的**原因碼 29** → App：「這台需要維護者處理（開機程式或卡），不能經 App 更新」；舊版 App 顯示它的通用文字。`halow-status` 顯示「開機程式版本未驗證」。原因碼的號碼在實作時和 #255 的 session 確認沒有撞號。
- **出路**（第三輪 A-D7、B-m7）：清單在 rom 裡，而這台拒絕寫槽，所以收不到帶新清單的更新。出路只有：重燒一張清單上有它的卡，或把 EEPROM 刷成清單上的版本。
- **清單只增不減**：`release-sign.sh` 第 11 列比對這一版的清單與上一版簽過的清單，要是超集合，除非擁有者明確下參數覆寫（覆寫的版本會讓那些板子收不到之後的更新，工具印出受影響的 timestamp）。bench rom 對 EEPROM 的檢查**沒有**覆寫的開關。
- 檢查落在第一階段與 `node_checks`（所以 `precheck-node` 在上傳之前就拒絕）；sysupgrade 第二階段的 ramfs 沒有 `vcgencmd`，沿用第一階段記下的結果：檔案 `RUNDIR/eeprom-ok`，`batman-slot` 寫，內容是 timestamp 與設定的雜湊，規則照 `OTAGATE`（root 擁有、不是連結、600 秒內有效，`batman-slot:536-559`）；第二階段找不到或過期就拒絕（`sysupgrade -F` 也一樣）。今天的 `eeprom_floor_warn`（`:168-176`）換成這個。
- **規則 3（停用低於下限的舊槽）在版本未驗證時怎麼辦**：照做，但只做不靠開機程式的那一半——清 root 的開頭、寫 `BATMAN-BAD`，**不改檔名**。舊槽因此在核心那一層開不起來（和今天的行為同一類：開到它要等核心重開），不會因為開機程式不明而留著一個低於下限、開得起來的槽（第二輪 B-m3）。只在「讀到了、不在清單上」時這樣做；讀不到時這次不動作（上面）。之後某次開機 EEPROM 在清單上、另一槽是「I – B」而且原因是低於下限 → 補做 ①。
- 新卡第一次開機遇到不在清單上的 EEPROM：能不能開機本身就不知道（官方更新紀錄 2026-10-30 提到較早的某一版在 2711 上過不了 `boot.img` 的檢查，是哪一版沒寫）。所以**燒卡流程在燒卡前先讀那一台的 EEPROM 版本**，不在清單上就先處理 EEPROM；這寫進燒卡工具的檢查與 `docs/flashing-and-recovery.md`。
- 之後被刷成清單外的版本（復原卡、有 root 的人）：已經不可開的槽被開到時行為不明。殘餘，寫明。
- 誰擁有 EEPROM 的版本與設定：燒卡與出廠流程（v2.0：擁有者在實驗台；v2.3：#115 的佈建）。更新包不帶 EEPROM。

### 2.7 發行流程：怎麼建 `rel`、簽章前驗什麼

**怎麼建**
- 入口只有一個：firmware 的 `.github/workflows/release-build.yml`，只有 `workflow_dispatch`，**只收 `refs/heads/main`**（不收 tag：有寫入權的人可以在舊 commit 上打 tag 再觸發，用的是當時的 workflow；推 tag 還會讓既有的 `build-release.yml` 也跑）。workflow 第一步自己檢查 ref。
- **版本與 build 號進 git**：`batman-release.env` 多兩個鍵（`rel` 的版本與 N），經 PR 改。workflow 的輸入只有「建 `rel`」這一個選擇，不帶版本號。所以版本字串由 commit 決定，一個 commit 只對應一個版本，stamp 也不會因為輸入而變 DIRTY（`stamp-batman-build.sh:39,57`）。擁有權：一個寫入者。
- `release-build.yml` **不還原任何快取**（今天 `build-firmware.yml:77-83` 還原 `dl/`；快取不在 commit 也不在來源證明裡）。
- 它與它呼叫的 `build-firmware.yml` 裡**每一個** action 都釘 commit SHA。
- 產生來源證明的那一步寫在 `release-build.yml` 自己的 job 裡，對四個檔各做一次。
- 根的公鑰：`rel` 的 stamp 要 firmware 樹裡有 `keys/release-root.pub` 與 `keys/release-min-serial`（`stamp-batman-build.sh:84-86`），gate 要 Batman repo 的 `scripts/release-root.fpr`。演練根產生後各經一個 PR 進 repo。firmware 的 `.gitignore:46-47` 今天整個忽略 `/keys/` 並寫「never commit」：那個 PR 只把這兩個檔解除忽略，`keys/lab-authorized-keys` 仍然忽略。

**簽章前的檢查（`release-sign.sh`，在擁有者的電腦上）。** 擁有者給：run 的編號與嘗試次數、要簽的 commit（40 hex）。另需兩個本機的 clone（firmware、Batman），由擁有者自己 `git fetch` 過。

| # | 條件 | 從哪裡讀 | 怎麼驗 | 誰能偽造這個來源 |
|---|---|---|---|---|
| 1 | 要簽的 commit 是擁有者看過的 main | **本機 clone** 的 `origin/main`；**清單的起點**取自擁有者電腦上的簽章日誌 | 指令列的 commit == 本機 main 的 HEAD。清單的起點：本機日誌（`release-sign.sh` 自己寫、只附加）的最後一筆；它要等於私有 repo 簽章紀錄的最後一筆，也要對得上上一份簽過的清單 S（用 K 的鏈驗過）版本字串裡的 `+<feed7>.fw<fw7>`；三者不一致 → 拒簽。起點要是這次 commit 的祖先（不是就拒簽：歷史被改寫）。日誌不存在 → 拒簽，第一次 `rel` 要擁有者在指令列明確給起點。印出起點的 commit 與日期、commit 數、firmware 與 Batman 的 commit 清單，擁有者輸入確認 | **同時**控制 GitHub 帳號（推 main、改私有紀錄）**與**擁有者簽章電腦的人；擁有者沒看清單 |
| 2 | 產物是那個 commit 的建置 | 來源證明的 `sourceRepositoryDigest` | `gh attestation verify --source-digest` | GitHub / Sigstore 被攻破 |
| 3 | 是發行用的 workflow、在 main 上、手動觸發 | 來源證明的 `buildConfigURI`、`sourceRepositoryRef`、`buildTrigger` | `--source-ref refs/heads/main`；另外兩欄讀 `--format json` 自己比（== `…/.github/workflows/release-build.yml@refs/heads/main`、`workflow_dispatch`）。只給 `--repo` 不夠 | 同上 |
| 4 | 在 GitHub 代管的機器上跑 | `runnerEnvironment` | `--deny-self-hosted-runners` | 同上 |
| 5 | 是指定的那一次 run 與嘗試 | `runInvocationURI` | 讀 JSON 自己比 | 同上 |
| 6 | 下載到的四個檔就是那次 run 的產物 | 檔案本身 | 重算 sha256，對來源證明的 subject | 沒有（密碼學） |
| 7 | 更新包的內容一致；燒卡用的也是這一份 | 更新包內 | `SHA256SUMS` 恰好三個名字、三個雜湊對得上。燒卡工具的輸入是「簽過的更新包加它的簽章」，先驗 S 再寫卡 | 沒有 |
| 8 | feed 的 commit 在 Batman main 上 | 第 1 列那個 firmware commit 的 `feeds.conf.default`（40 hex）；本機的 Batman clone | 是本機 Batman `origin/main` 的祖先（今天 CI 用 raw 網址抓檔，任何分支上的 commit 都抓得到） | 同第 1 列 |
| 9 | rootfs 裡的戳記和上面一致 | rootfs 的 `/etc/batman-build` | `+<feed7>.fw<fw7>` 是第 1、8 列兩個 commit 的前綴；通道 `rel`；不是 bench、wbox、dirty | 建置本身（R-a） |
| 10 | 版本往前走、沒簽過 | 擁有者電腦上的簽章日誌，對照私有 repo 的紀錄（同第 1 列） | 版本 > 上一次簽過的；這個版本沒簽過 | 同時控制 GitHub 帳號與簽章電腦的人 |
| 11 | 內容檢查全部重跑；建置的寫法沒有退步 | 要簽的那一份；第 1 列 commit 的本機 clone | 既有的 stamp、鑰匙 gate、prov-test gate；§2.5 的 `boot.img` 允許清單與 cmdline；`boot.sig` 驗得過；開機鑰匙照參數檔；`eeprom-verified` 是上一版的超集合（§2.6）；新格式清單的 key 8 是常數。**在本機 clone 的那個 commit 上**：`release-build.yml` 與它呼叫的 workflow 的 `uses:` 全是 40 hex、發行路徑上沒有快取步驟、gate 沒有 `continue-on-error`、打包工具不是從網址抓的（今天 `build-firmware.yml:307-312` 在這條路上）、Batman 的 pin 是 40 hex。同一組 lint 也在 CI 跑（第三輪 B-m3） | 建置本身（R-a） |
| 12 | 簽章要人在場 | YubiKey | 9c 槽設成每次簽章都要碰一下 | 拿到 YubiKey 又知道 PIN 的人 |

第 2–5 列要由**同一份**來源證明一起滿足：`boot.img` 可重現，同一個雜湊會有好幾份來源證明（例如分支上的 run 也做過），不能讀第一份，也不能跨份湊欄位；另比對 `buildSignerURI`（第三輪 B-m4）。`release-sign.sh` 的測試用實際抓下來的來源證明檔（探測分支、PR、main 各一份）；若用假的 `gh`，列出真服務會擋而假的不擋的地方。

通過後才簽。記進擁有者電腦上的簽章日誌與私有 repo 的 release：四個雜湊、run 編號與嘗試次數、兩個 commit、開機鑰匙的身分、來源證明的檔。CI 的產物只留 5 天（`build-firmware.yml:328`）；過期後重建的不是同一份，整張表重走。

**實測（2026-12-12，firmware 的探測分支，run 48946606207，commit `ec52ef6e`；用 `actions/attest-build-provenance` v4.2.2 釘 SHA，本機 `gh` 2.91.0）**
- 這個 fork 可以產生來源證明，本機驗得過。
- 上表第 2–6 列用到的欄位都在：`sourceRepositoryDigest`（40 hex）、`sourceRepositoryRef`、`buildConfigURI`、`buildSignerURI`、`buildTrigger`、`runnerEnvironment`、`runInvocationURI`（含 `/attempts/1`）、subject 的 sha256。
- 負對照各自被拒（rc 1）：指定 `refs/heads/main` 而 run 在別的分支；別的 commit；別的 workflow 當簽章者；別的 repo；檔案差一個位元組。
- 只給 `--repo` 時，那份**不在 main 上、由 push 觸發**的來源證明照樣驗過 → 第 3 列一定要逐欄比。
- 來源證明裡沒有「誰觸發的」也沒有 workflow 的輸入 → 版本號不能靠輸入。
- 沒有驗到：`workflow_dispatch` 在 main 上的那一種、經共用 workflow 時 `buildSignerURI` 與 `buildConfigURI` 不同的那一種。兩者在 `release-build.yml` 第一次試跑時驗（`release-sign.sh` 的 PR）。

**殘餘（表裡「誰能偽造」那一欄的聯集）**

| | 殘餘 | 擁有者的決定 |
|---|---|---|
| R-a | **建置本身不忠實**：被換掉的 action、runner 上的套件、建置中從網路抓而沒有雜湊釘住的輸入（apt、沒有雜湊的原始碼）。產物、戳記、來源證明同一個來源，第 2–11 列都會過 | **接受（2026-12-12）**，到 v3.0 前；#73（rootfs 可重現）是 v3.0 發版的前提；寫進 `255-threat-model.md` §10-7 |
| R-b | **main 上的東西不是擁有者看過的**：合併了沒看清楚的 PR（firmware、Batman、改 pin、改 action 的 SHA）；或帳號被盜直接推 main | **接受（2026-12-12，第三輪後收緊）**。做法是第 1、10、12 列：清單的起點取自擁有者電腦上的日誌並交叉比對，所以**只盜到 GitHub 帳號的人藏不住他推的 commit**。剩下的：同時盜到 GitHub 帳號與擁有者的簽章電腦（這只提高入侵成本，擁有者已知悉），或確認了清單但沒看內容。有第二個維護者時加 environment 的必要審核者 |
| R-c | GitHub 的來源證明基礎設施被攻破 | 列出，v2.0 沒有替代的驗證來源，不處理 |
| R-d | 擁有者的簽章電腦被攻破（假 clone、假的 `gh`、換掉的 `release-sign.sh`、側錄 PIN）：它自己可以讓 YubiKey 在擁有者碰觸時簽下任何東西 | 擁有者 2026-12-12 知悉；v3.0 前由 #514 處理（專用、不上網的簽章機器） |
| R-e | 三個 repo（firmware、Batman、私有 repo）的 main 沒有分支保護（firmware 的是今天的事實） | 要擁有者設定，而且要連管理員一起約束；設了之後 R-b 的「直接推 main」多一道 |
| R-f | YubiKey 與 PIN 一起被拿到（第 12 列） | 見 `security-architecture.md` §3 的鑰匙表與 `254-p3-impl.md` §9；撤銷靠換 K |

**Actions 被停用時**：出不了版，直到重新啟用。v2.0 不設本機建置的替代路徑。#534 會在一天內發現停擺。

**演練根的生命週期**：產生（離線，照 R 的程序，擁有者在場）→ 公鑰與指紋進三個 repo → `rel` 映像信任它 → 作廢（v3.0 前）。**演練期的 K 和演練根一起作廢**：真的 R 背書一把新產生的 K，所以演練期簽的 S 在真的根下驗不過（第三輪 B-m2；換根演練的負對照：演練期的 S 加真根的背書 → 拒絕）。作廢時：三個 repo 換成真的 R；信任演練根的節點（只會是 bench）走過渡版或重燒（`254-p3-impl.md` §3.7.2）。把非 T 的根實際裝上 47ee、6c89 排在 #255 ⑧ 與 tag 之後（和 #255 的 session 講定）。

### 2.8 旁路模式（S-bypass）

現況：旁路是基準狀態圖的正式狀態（`lifecycle-states.md` §4 S-bypass、§3 `f5 bypass`）：不讀也不寫 R、上鎖、mesh 不起；production rom 什麼都不開，bench rom 的 dropbear 只收 lab 公鑰。進入靠核心開機參數 `batman_bypass=1`，今天由有 root 或拿到卡的人改外層的 `cmdline.txt`。**讀它的產品程式只有一處**：helper 的 `cmdlineBypass()`（`cmd/batman-provhelper/converge.go:279-283`；converge 在讀 R 之前呼叫，`converge/converge.go:200-203`）。新格式下 cmdline 在 `boot.img` 裡，這條路沒有了。

設計（擁有者 2026-12-12：標記檔）：旁路的條件改成兩者之一——① 開機參數有 `batman_bypass=1`（保留）；② `/boot/BATMAN-BYPASS` 存在。
- `/boot` 是 p1，preinit 就掛好（`79_move_config:17-18`），converge 是 `START=11`（`init.d/batconverge:10`）。`BATMAN-TRYOTHER` 今天就在同一處、同樣讀法。
- 存在即生效；內容一行給人看，最多讀 120 bytes，不解析。**產品裡沒有任何指令建立或刪除它。**
- **判斷 `/boot` 可不可讀要看它是不是掛載點**（`/proc/self/mountinfo` 裡有 `/boot` 而且檔案系統是 vfat），不能只看它是不是目錄：`/boot` 沒掛上時是根檔案系統裡的一個空目錄，只查目錄會把「讀不到」讀成「沒有標記」（第二輪 B-m2）。
- **`/boot` 不是掛載點，或 `stat` 標記時回「不存在」以外的錯** → 不當成沒有旁路，也不當成旁路，回既有的 `f5 internal`（上鎖；joinwatch 照既有規則重開一次，有上限）。
- 寫入（§3.1）不碰這個檔。
- 出路：production rom 上節點自己出不去，只有拿卡出來刪標記。
- 標記的內容在 `halow-status` 與任何診斷包裡只印可列印的 ASCII（第三輪 B-m12）。

**p1 讀不到時節點上鎖（擁有者 2026-12-12 同意）。** 這是一個可用性的變化：E5b 裡 p1 的開機磁區壞掉時節點從 B 槽開起來、照常可用（但已經不能切換槽、不能更新）；之後同樣的卡會停在 `f5 internal`。理由：旁路要擋的就是「碰 R」，讀不到標記時照常跑，等於把 p1 弄壞就能讓旁路失效；R 自己的規則本來就是「讀錯不等於不存在」（`rstore/rstore.go:3`）。出路分兩種：
- 只是這一次沒掛上：joinwatch 既有的自動重開（第一次檢查 60 秒就判定；只重開一次，之後要再隔 5 次開機，連續 3 次開機沒加入就不再重開，`joinwatch:37,236-244`）之後重新判定，不用人處理。重開一次還是讀不到，節點就停在 `f5 internal`，直到有人修卡（`tests/405/jw-lasting-405.sh`）。（更正 2026-12-13：原文寫「連續 3 次為上限」，與程式不符。）
- p1 真的壞了：拿卡出來，用燒卡工具的**「只修 p1」模式**。它的輸入是簽過的更新包加它的 S（照 §6a 的燒卡工具契約驗過），只重寫 p1：重建 FAT16，寫 `autoboot.txt` 與 `ab.good`（`[all]` 指向 2，也就是 B 槽）、外層 `CONFIG.TXT`、映像寫成 `BOOTOFF.IMG`、`BOOT.SIG`、`BATMAN-BAD`（原因「p1 修復，A 槽待更新」），並清 p2 的開頭。也就是：B 槽是預設、A 槽已停用，下一次更新寫 A。**不碰 p3–p6**，所以節點的身分（R 在 p5）與資料都還在，插回去就恢復，不用重新認領。不寫一個可開的 A 槽，因為 p2 上的 root 不一定和這個映像同版。p1 上原本的旁路標記會消失，修卡的人要的話自己再放。這是 PC 上的工具，節點上沒有新程式。測試：T1 加一個案例（壞掉 p1 的卡 → 修 → 在真機開到 B、`halow-status` 判定 valid、A 槽 bad）；負對照：用整張重燒的路徑，R 不在了。
- 實驗版的 rom 另有實驗室鑰匙的 ssh 可以修。正式版要不要留一個只給維修人員的遠端入口，是 v2.3 的決定，寫進 #115 的清單。
- **v2.3 要重看的事**（寫進 #115 的清單，不宣稱「不用改」）：p1 上還有別的東西會被當成輸入——preinit 會把 p1 上的 `sysupgrade.tgz` 以 root 解開（firmware `package/base-files/files/lib/preinit/80_mount_root:39-43`），開機 ROM 會從 p1 讀 `recovery.bin` 刷 EEPROM。第二級沒有新增這些能力（今天就有），但強制驗章之後 p1 是未簽章的輸入面，要整個盤點；旁路標記是其中一項。v2.3 的 CM4 是 eMMC，卡拔不出來，旁路的出路要改成 rpiboot。

### 2.9 不做的

- 不在節點上驗 `boot.sig` 的 RSA（第二級）。
- 不做 dm-verity；根雜湊的位置已留（兩個 cmdline 檔），雜湊樹放哪裡不在這一版（§16）。
- 不支援新舊格式的槽混用；新 `batman-slot` 遇到外層 `config.txt` 不是那一行的槽 → 不能被選（§2.2），`bootcfg` 對不上 key 8，不設旗標、不退回到它。
- 不動 Pi 3 的路（§2.3）。
- 不改卡的佈局與編號；不做「程式用分割區名稱」的重構（§16）。
- 不在節點上放修 FAT 的工具；不格式化。

## 3. 流程

### 3.1 寫入一個槽（`stage-root` / `apply` / `write`）

目標槽 T 不是執行中的槽（既有的 precheck）。**在碰任何東西之前**的檢查，任何一項不過 → rc 13 / 18，槽沒有被動：
- EEPROM 在已驗證清單上、設定相符（§2.6）；
- 更新包恰好三個名字；`boot.img` 恰好 48 MiB；`boot.sig` 不超過 4 KiB；
- 外層掛得起來、`config.txt` 是那一行（key 8）；
- 外層恰好有一個映像檔名（`BOOT.IMG` 或 `BOOTOFF.IMG`），大小恰好 48 MiB。**兩個名字都在** → 拒絕，rc 21（要維護者處理）。**有映像檔但大小不對**（新建時被打斷）→ 拒絕，rc 21，不在節點上刪。**兩個都不在**（§2.2）→ 外層的剩餘空間放得下 48 MiB 才繼續，那一次會新建檔案；放不下 → rc 21；
- 上面兩項（EEPROM、映像檔名與大小）也在 `node_checks` 裡，所以 `precheck-node` 在 App 上傳之前就拒絕（第三輪 A-D1）；
- root 的事前檢查照今天（`:649-651`）。

| # | 步驟 | 之後槽的值（I H B） |
|---|---|---|
| 1 | 清 tryboot 旗標並讀回 | 原樣 |
| 2 | `invalidate_slot`：`BOOT.IMG` → `BOOTOFF.IMG`；清 root 開頭；寫 `BATMAN-BAD`（寫入中）；刪 `BATMAN-VERIFIED` | – – B |
| 3 | 寫 `root.squashfs`（dd 或串流） | – H B |
| 4 | **就地覆寫** `BOOTOFF.IMG`（不截斷，48 MiB）；`boot.sig` 寫成 `BOOTNEW.SIG`；sync；清快取 | – H B |
| 5 | 不經快取讀回三樣，比對 `SHA256SUMS` | – H B |
| 6 | 不符 → 再清一次 root 開頭、B 的原因改成「驗證失敗」、清旗標、rc 13 | – – B |
| 7 | 相符 → `BOOTNEW.SIG` 改名成 `BOOT.SIG` | – H B |
| 8 | **`BOOTOFF.IMG` 改名成 `BOOT.IMG`；sync；讀回確認** | I H B |
| 9 | 刪 `BATMAN-BAD`；sync；確認不在 | I H – |
| 10 | 寫 `BATMAN-VERIFIED` = `<sha256(SHA256SUMS)> <boot_id>` | I H –（已記錄） |

- 第 8 步是唯一讓槽變成可開的一步，在它之前三樣都讀回驗過；`BOOT.SIG` 先就位。
- sysupgrade 的第二階段今天是 `stage-root`（做 `begin_write` 並回傳 root 的裝置）→ 串流 root → `apply`，而 `apply` 會再跑一次 `begin_write`（`batman-slot` 的 `cmd_apply`）。第 2 步現在含「清 root 開頭」，照今天的順序 `apply` 會把剛串流好的 root 清掉。所以 `begin_write` 改成冪等：槽已經是「沒有 `BOOT.IMG` 而且有 B」時（不看 B 的原因），不再清 root。舊 root 留著也通不過第 5 步的比對，所以這樣是安全的（第三輪 A-I2）。T5 的 sysupgrade 那一條會抓到沒改的情況（第二輪 A-m8）。
- `boot.sig` 是小檔，照「寫暫名、改名」做；它每次最多動一個叢集。

### 3.2 停用另一槽（SL-7 規則 3）

> 2026-12-18：下面的判斷不變；改的是「怎麼拿到鎖」和「之後在同一次拿鎖內試另一槽」，見 `405-tidy-lock-design-v5.md` §4.1。

`boot-tidy` 的判斷，照順序，第一個成立的就做完結束（第三輪 A-D2 後改寫）：
1. 另一槽的外層**掛不起來** → 不動作，記一行（和今天「讀不到 → 不動作」相同，`batman-slot:1087-1088`）。開機程式本來就略過它（E5a）。`assert_fw_sane` 的 `count_fats` 檢查在這之前就可能 rc 18 結束，結果一樣是不動作。
2. 外層掛得起來、**沒有 `BOOT.IMG`** → 補做停用缺的部分，只補缺的：root 開頭還在就清；沒有 B 就寫（原因 `disable-finished`）。
3. 外層**有兩個映像檔名** → 若版本明確低於下限，只做 ②、③（§2.2）；否則不動作。
4. 有 `BOOT.IMG`、**root 開頭讀成功而魔數不是 squashfs**、沒有 B、供電檢查通過 → 寫 B（原因 `root-unusable`）。讀取失敗 → 不動作。
5. 有 `BOOT.IMG`、有 B、原因是 `below-floor`、root 開頭已清、這次 EEPROM 讀到而且在清單上 → 補做 ①（§2.6）。
6. 有 `BOOT.IMG`、root 讀得到 → 照今天的規則讀版本與這一槽的下限比（`:1098-1101`）；明確低於 → EEPROM 在清單上就 `invalidate_slot`（①②③）；讀到而不在清單上就只做 ②③；讀不到 EEPROM、比不出版本、供電不足 → 這次不做（不變）。

規則 4 與 5 是凍結基準 T23「讀不到 → 不標」的兩個例外，只在「讀到了而且結果明確」時動作（§12）。

### 3.3 設旗標、認定、退回、試另一槽

邏輯不變。「這個槽能不能被選」改看 I 而且沒有 B。`autoboot.txt` 的位置與寫法不變。`fw_part` 從 `ab-layout` 取編號；`assert_fw_sane` 對不是 1 或 2 的值拒絕。

## 4. 生命週期

**節點**

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 燒新卡、第一次開機 | 外層放散檔 | 外層放 `CONFIG.TXT`、`BOOT.IMG`（48 MiB）、`BOOT.SIG`；燒卡工具先讀 EEPROM 版本、先驗更新章 | T1 卡片不變式（離線，loop）；T2 真機：兩槽各開一次，記 cmdline 與 DT 四個值、開機時間 |
| 一般開機 | 開機程式讀外層散檔 | 外層 `config.txt` → `boot.img` → 依 `boot_partition` 選 cmdline | 已在真機做過（E1a、E2、E3）；T2 在新卡上重做 |
| 正常關機、重開 | `batman-reboot` 指定分割區重開 | 不變 | E7（100 次重開）；T3 |
| 更新（新 → 新） | §1 | §3.1 | T4 離線；T5 真機，App 與 ssh sysupgrade 各一次 |
| 更新中斷電 | 槽留在「cmdline 指向不存在的 root + BAD」 | §9 的每一列 | T6 每個中斷點（離線，故障注入）與四種改名結果；T7 真機隨機斷電 50 次 |
| 試用失敗退回、`rollback` | 一次性旗標；SL-7 規則 1 | 不變；另一槽要能被選（§2.2） | 真機上只看到試用的判定（E1a），沒有做退回；T5、T8 |
| 升級：舊格式 → 新格式 | — | 拒絕，三條路（§2.3） | T9 |
| 降版到沒有這個改動的版本 | — | 拒絕 | T10 |
| 同一張卡新舊槽混用 | — | 不會發生；遇到就視為不認識 | T11 |
| 當機、當機迴圈 | `CONFIG_PANIC_TIMEOUT=1` 重開 | 不變 | 不在本單 |
| 斷電 | 所有值都持久 | 不變 | T7；E4b 冷 |
| 開錯槽 | `95-batman-storage` 修正重開，上限 2 次 | 不變（編號沒變） | E7 |
| 試用目標或預設槽不可開 | 核心重開後回來 | 開機程式略過，到另一槽 | **已在真機做過**（E4a、E4-A1b、E4b 暖／冷） |
| p3（B 槽外層）不是有效的 FAT | — | 開機程式略過；產品對那個槽不動作 | 開機程式那一側真機做過（E5a）；產品那一側 E5a 看到的是今天的程式，新程式由 T6 驗 |
| **p1（A 槽外層，`/boot`）讀不到** | 節點從 B 開起來，照常可用，但不能切換槽、不能更新（E5b） | **節點上鎖**（`f5 internal`，§2.8，擁有者 2026-12-12 同意）；暫時的由 joinwatch 的自動重開解；真的壞了 → 燒卡工具的「只修 p1」，身分與資料保留 | T-B4 在真機上用開機磁區清成 0 的 p1 做（E5b 早於這條規則）；T1 的修卡案例 |
| 槽不能再寫（兩個名字、映像檔大小不對、兩個都不在而且空間不夠） | — | 那個槽照常可開或照常不被選；寫入在上傳前就被拒絕（rc 21 → 原因碼 29） | T6 的手工映像 → `precheck-node` 的 rc 與 App 的文字 |
| 兩個槽都不可開 | 重燒 | 開不起來，綠燈恆亮；**重燒**（§7 死路） | 開機程式那一側已在真機做過（E6） |
| EEPROM 讀到了而不在已驗證清單上 | 只警告（`batman-slot:168-176`） | 不能寫槽（上傳前就拒絕）；規則 3 只做核心那一層（§2.6）；出路是重燒或刷 EEPROM | T13；負對照：今天的程式照寫、只印警告 |
| EEPROM 這次讀不到 | — | 這次不寫、不停用，「請稍後再試」 | T13 加一個卡住的假 `vcgencmd` |
| 每個依賴的元件重啟（restart of each dependency）：helper 在寫入中途重啟 | 孤兒 `batman-slot` 持鎖寫完或被殺；新 helper 遇 rc 14，60 秒後重讀 | 不變；留下的組合在 §9 | T6、L1 |
| provd 重啟 | 不持有槽的狀態 | 不變 | 既有 |
| 依賴的元件在跑但不回應：`batman-slot` 卡住 | helper 逾時回失敗；鎖還被佔 | 不變 | 既有 |
| 支援的平台 | Pi 4 | 只有 Pi 4（bcm2711）；CM4 在 v2.3 另定 | — |

**發行流程**

| 路徑 | 之後 | 測試 |
|---|---|---|
| 第一次建 `rel` | 演練根的三個檔進 repo 之後才建得出來 | `release-sign.sh` 的測試（缺，見 §6a） |
| `wsl` 與 `rel` 之間 | build 號各自數，都在 git 裡 | stamp 的既有測試加一個案例 |
| 產物過期（5 天） | 不能簽；重建後整張表重走 | `release-sign.sh`：過期或抓不到 → 拒簽 |
| Actions 被停用 | 出不了版；#534 一天內變紅 | #534 既有的測試 |
| 演練根作廢 | §2.7 | 換根的演練 |
| 開機開發鑰匙換成量產鑰匙（v2.3） | `release-sign.sh` 的參數檔；佈建工具的檢查 | #115 |

## 5. 假設與證據

**真機上做過的**（`405-bootloader-experiments.md`，2026-12-12，EEPROM 2026-09-23）

| 設計的說法 | 實驗 | 結果 |
|---|---|---|
| 沒燒 OTP、沒設 `SIGNED_BOOT` 的 Pi 4 從 `boot.img` 開機，不驗章 | E1a、E1b、E1c | 成立；`boot.sig` 完全不被讀 |
| `[boot_partition=N]` 配 `cmdline=` 在 `boot.img` 的 `config.txt` 裡有效，N = 1 是 A、2 是 B | E2、E3 | 成立 |
| 兩槽放同一個映像 | E3 | 成立 |
| tryboot 配 `tryboot_a_b=1` 照常切分割區、一次性；DT 的 `partition`、`tryboot`、`boot-mode` 意義不變 | E1a 起每一次 | 成立 |
| 既有的試用判定、autocommit 的十分鐘退回照常 | E1a | 成立 |
| 沒有 `boot.img` 的槽：開機程式略過、到另一槽，不卡住（試用目標；預設槽，暖開機與冷開機） | E4a、E4b 暖、E4b 冷 | 成立 |
| 另一槽是新格式（外層沒有 `start4.elf`）時開機程式認得它可開 | E4-A1b、E4b | 成立 |
| 外層不是有效的 FAT 時開機程式略過；它的編號不因此位移 | E5a、E5b | 成立；位移的是我們自己的 `fw_part`（§2.5 改掉） |
| 兩槽都不可開是死路 | E6 | 成立：不回應、綠燈恆亮、沒有閃爍碼 |
| 名字在、內容用不了的 `BOOT.IMG`（大小 0；缺 `start4.elf`）被 tryboot 選到時，開機程式會略過 | E9、E10 | **不成立**：卡住，拔插電回到預設槽（正對照：原映像同樣 tryboot 開得起來） |
| 檔名大小寫不影響 | E6 復原 | 成立 |

**還是假設的**

| # | 假設 | 證據 | 怎麼定案 |
|---|---|---|---|
| A1 | 48 MiB 的 FAT16 映像、128 MiB 的 FAT16 外層和實驗用的 24 / 32 與 64 MiB 行為相同 | 同一種檔案系統，只是大小不同。**48 MiB 映像已在真機做（E11，2026-12-12）**：在 64 MiB 外層裡 tryboot 3 次都開進 A，核心之前比 24 MiB 多約 2 秒；128 MiB 外層還沒做 | T2，在第一張新卡上 |
| A2 | 就地覆寫一個既有的檔不會配置、釋放叢集 | `dd conv=notrunc` 的語意；實驗裡換映像用的是另一種做法（寫暫名、改名蓋過去），沒有做過就地覆寫 | T6：覆寫前後比對外層的 FAT 區與目錄區，只有檔案內容的叢集不同 |
| A3 | vfat 同目錄改名在斷電下會出現哪幾種結果；兩種壞結果是否真的會出現（**已定案**：會，只在 A 槽外層跨磁區時；另有第五種「大小 0」；擁有者照現有結構接受，§2.2） | 對 `fs/fat` 的認識，沒有對原始碼 | **寫程式之前**：T-A3 用 dm-log-writes 重播每一個寫入前綴，含 `dirsync` 的版本（§2.2）。T6 用手工映像驗每一種結果的處理。T7 的 50 次斷電量不到這個毫秒級的窗口，不拿來回答它 |
| A4 | 1、2 以外的號碼 → 沒有選到 cmdline → 重開 | **E8（真機，2026-12-12）**：結果成立，原因不同。開機程式改給它內建的預設 `root=/dev/mmcblk0p2 rootfstype=ext4 rootwait`（固定指向 A 槽的 root），p2 是 squashfs → panic → 回到預設槽 | 已做。前提是「p2 不能被當成 ext4 掛起來」：`invalidate_slot` 清 root 開頭 64 KiB（§2.2）也蓋到 ext4 的超級區塊；CI gate 保證兩段條件都在，這條路平常走不到 |
| A5 | 重開時誤跑到非預設分割區的比例在新格式下沒有變差，而且每次都被既有的修正帶回 | SL-7 在舊格式上量過；**E7：新格式 100 次暖開機，0 次開錯槽**（所以修正本身在新格式下沒被觸發過） | 比例的部分已由 E7 回答（暖開機、這一塊板子）；「被修正帶回」那一半在 T3 用指定開錯槽的方式驗；冷開機在 T7 順帶記 |
| A6 | 實驗台另外兩台的行為和第三台相同 | 同一版 EEPROM（#133 的舊紀錄） | 交接時重讀版本與 OTP；兩台重燒成新格式時重做 E1a、E3、E4a、E4b |
| A7 | 新格式的開機時間和舊格式差不多 | 實驗裡每次 38–48 秒回到 ssh | T2 做成對的量測 |
| A8 | `/boot` 在 converge 之前已是掛載點 | `79_move_config:17-18`；`batconverge:10`；第三台上 `/boot` 一直是 p1 | T-B4 |
| A9 | 舊節點拒絕新更新包 | `updwork.go:507,634-655`；`batman-slot:599-609`；`platform-ab.sh:366-368` | 已查證原始碼；T9 |
| A10 | `vcgencmd bootloader_version` / `bootloader_config` 的輸出格式如 §2.6 | 第三台上的實際輸出（實驗紀錄檔首） | 解析的單元測試用那份輸出當樣本 |
| A11 | `BOOT.IMG` 在、雜湊驗過、但開機韌體那一段用不了（映像裡缺 `start4.elf` 或 dtb）時，開機程式會走到另一槽而不是卡住 | **不成立**（E10，2026-12-12）：tryboot 過去卡住，綠燈恆滅，拔插電回到預設槽；大小 0 的 `BOOT.IMG` 也一樣（E9）。散檔的情況官方 2025-08-20 起會退（`batman-slot:160-166`） | T-A11：第三台上做一個缺 `start4.elf` 的映像，tryboot 過去，記節點在哪裡回來或是否卡住。CI gate 已要求那四個檔（§2.5）；若卡住，寫進死路（和今天「核心起不來」同一類） |
| A12 | 來源證明在 `workflow_dispatch`、main、經共用 workflow 時的欄位如 §2.7 | 實測只做了 push 在分支上的那一種 | `release-build.yml` 第一次試跑時抓下來，成為 `release-sign.sh` 測試的樣本 |
| A13 | YubiKey 5C NFC 的 9c 槽可設成每次簽章都要碰一下 | 文件 | 擁有者在場時實測（`254-p3-impl.md` §9 第 2 點） |
| A14 | 公開的開發鑰匙推上 GitHub 不會被秘密掃描擋下 | 沒有 | 第一次推之前在一個探測分支上試 |
| A15 | `rpi-eeprom-digest` 的 `ts:` 行用 `SOURCE_DATE_EPOCH` | prior art A.6 讀原始碼 | 「建兩次」的 gate 讓兩次建置至少相隔一秒 |
| A16 | 開機程式不會從 `boot.img` 裡的檔自行更新 EEPROM | 沒有查證 | CI gate 拒絕映像裡的 `pieeprom.*`、`recovery.bin`，所以不靠這個假設 |

A3 已離線定案，擁有者照現有結構接受（§2.2），結構不重開。其餘的：A1、A7 是大小與時間；A2 有離線測試；A4–A6、A11 是重做或補做開機程式的實驗；A12–A15 是發行工具的細節；A16 已由 gate 排除。上表每一項都進追溯表，各有一個測試。

## 6. 擁有權

| 資源 | 唯一的寫入者 | 讀的人 |
|---|---|---|
| 槽外層的 `BOOT.IMG` / `BOOTOFF.IMG`（名字與內容）、`BOOT.SIG`、`BOOTNEW.SIG`、`BATMAN-BAD`、`BATMAN-VERIFIED` | `batman-slot`（持槽鎖）；燒卡時是燒卡工具 | 開機程式；`batman-slot` |
| 槽外層的 `CONFIG.TXT` | 燒卡工具，之後沒有人 | 開機程式；`batman-slot bootinfo` |
| root 分割區 | `batman-slot` / sysupgrade 第二階段（不變） | 核心 |
| `boot.img` 的內容 | `make-boot-img.sh` | 開機程式、start4.elf、核心 |
| `boot.sig` | 簽章腳本 | 第二級：只被比對雜湊；第三級：開機程式 |
| p1 的 `autoboot.txt`、`ab.good`、`BATMAN-TRYOTHER` | `batman-slot`（不變） | 開機程式、`halow-status`、`95-batman-storage` |
| p1 的 `BATMAN-BYPASS` | 產品裡沒有寫入者 | helper、`halow-status` |
| `ab-layout`、`eeprom-verified`（rom） | Batman repo，經 PR | `batman-slot`、燒卡工具、`make-boot-img.sh`、CI gate |
| EEPROM 的版本與設定 | 燒卡與出廠流程 | `batman-slot`、燒卡工具 |
| 開機開發鑰匙；`dev-boot-key.fpr`；`release-sign.sh` 的參數檔 | firmware repo／Batman repo，經 PR | CI；`release-sign.sh`；#115 的佈建工具 |
| `batman-release.env`（含 `rel` 的版本與 N） | firmware repo，經 PR | stamp |
| `keys/release-root.pub`、`keys/release-min-serial`、`scripts/release-root.fpr` | 擁有者，經 PR | stamp、gate、`release-sign.sh`、App |
| 簽過的發行物與紀錄 | `release-sign.sh` → 私有 repo 的 release | 燒卡工具、擁有者 |
| 擁有者電腦上的簽章日誌（只附加） | `release-sign.sh` | `release-sign.sh`（第 1、10 列） |
| `RUNDIR/eeprom-ok`（第一階段的 EEPROM 結果） | `batman-slot` | `batman-slot` 的第二階段 |
| 修卡時的整個 p1 | 燒卡工具的「只修 p1」模式（卡不在節點上時） | — |

**不再寫外層的人**：`92-batman-ramoops-fix`（從映像拿掉）與 `deploy/provisioning/fix-ramoops-dtbo.sh`（改成只對舊格式的卡有效）。`ab-selftest --destructive` 與 DV 今天直接改另一槽的外層來做壞槽：改成經 `batman-slot` 的動詞 `test-invalidate`：執行時檢查 rom 的戳記（和 `bench_rom()` 同一個做法，`batman-slot:537`），不是 bench rom 就拒絕；拒絕對執行中的槽與已提交的預設槽動手（否則 bench 腳本會走到 E6 的死路）；遵守 EEPROM 的規則；在第二階段的 ramfs 裡（沒有 `/rom`）拒絕（第三輪 B-m10）。

## 6a. 契約

| 介面 | 寫 / 讀 | 格式與有效期 | 缺、舊、壞 | 誰寫得到 |
|---|---|---|---|---|
| 外層有沒有名為 `BOOT.IMG` 的檔 | `batman-slot` / 開機程式；`batman-slot` 自己 | 存在即有效；叫這個名字的檔一定讀回驗過 | 不在、或外層不是有效的 FAT → 開機程式略過（E4a、E5a）；`batman-slot` 各指令拒絕 | root |
| root 的開頭 | `batman-slot` / 核心；`batman-slot`（讀另一槽的版本） | squashfs 的魔數 | 不是 → 核心重開；讀不到版本 → 規則 1 拒絕 | root |
| `BATMAN-BAD` | `batman-slot` / `batman-slot`、helper、`halow-status` | 存在即有效。內容的第一個字是原因，取自固定集合：`writing`、`verify-failed`、`below-floor`、`root-unusable`、`disable-finished`、`repaired`；後面是給人看的文字（今天會附日期，`batman-slot:420`）。只有 `halow-status` 與 boot-tidy 規則 5 讀原因；`begin_write` 不讀 | 外層掛不起來 → 當成有；第一個字不在集合裡 → 當成有、原因未知 | root |
| 外層的 `CONFIG.TXT` | 燒卡工具 / 開機程式；`bootinfo` | 恰好 `boot_ramdisk=1\n` | 不是 → `bootcfg` 對不上 key 8 → reason 5；`precheck-node` 也查 | root |
| `boot.sig` | 簽章腳本 / 第二級無人讀內容（E1c） | `rpi-eeprom-digest` 的格式 | 第二級不影響開機；雜湊不符 → rc 13 | root |
| `boot.img` 裡的 `config.txt`、兩個 cmdline、`distroconfig.txt` | `make-boot-img.sh` / start4.elf、核心 | 建置時固定 | 號碼不是 1、2 → 沒有 root → 重開（A4） | 建置 |
| `batman-slot bootinfo` 的 stdout | `batman-slot` / helper 的 `parseBootinfo`（`node/update.go:100-120`）；DV 的 `prov-update-254.sh`、`prov-p9-254.sh`、`fw-boot-254.sh` | 欄位名與格式**不變**：`verified=`、`bad=`、`bootcfg=<64 hex>`、`--`。`bootcfg` = `sha256(外層 config.txt)`；外層掛不起來時印 64 個 0。`--` 之後不再有內容。**`bad=1` 的意思變寬**：有 B、或沒有 `BOOT.IMG`、或外層掛不起來、或不止一個映像檔名，都印 1（「這個槽不能被選」）；三個讀者都只把它當成「不能被選」，所以不用改它們 | 缺欄 → helper 當成讀不到（既有） | — |
| `halow-status` 的槽狀態行 | `batman-slot` 寫進 otalog 的事件行 / `halow-status` | 停用、補做、寫入中斷、兩個名字、EEPROM 未驗證各有一種事件行；`halow-status` 照今天讀 otalog 的做法讀最後一筆（`halow-status:203-207`），**不掛載任何東西、不拿槽鎖**（它掛 p3 會讓同時的 `batman-slot` 拿到 rc 14） | 沒有事件 → 不印那一行 | root |
| `RUNDIR/eeprom-ok` | `batman-slot` 第一階段 / 第二階段 | 一行：timestamp 與設定的 sha256；root 擁有、不是連結、600 秒內有效（`OTAGATE` 的規則，`batman-slot:536-559`） | 缺、過期、是連結 → 第二階段拒絕 | root |
| `batman-slot` 的 rc 21 → helper 原因碼 29 | `batman-slot` / helper → App | rc 21 只用於會持續、要維護者處理的拒絕：EEPROM 讀到而不在清單上；槽的外層不能再寫（兩個名字、大小不對、沒有空間）。helper 把它對到原因碼 29；App 的文字「這台需要維護者處理（開機程式或卡），不能經 App 更新」 | 舊版 App 不認得 29 → 顯示它的通用文字 | root |
| 燒卡工具的輸入（含「只修 p1」） | 擁有者或維修人員 / 燒卡工具 | 簽過的更新包加它的 S；**依戳記決定用哪個根**：`rel` → 一定要在釘選的根下驗過，沒有跳過的參數；bench → 測試根 T；沒有根的 `wsl` / `ci` → 不驗，工具印「未驗證」。EEPROM 清單用**更新包裡的** `eeprom-verified`（節點之後照它執行），不用工具自己的。EEPROM 版本由操作員用 `--eeprom <timestamp> <設定雜湊>` 給，值來自在那塊板子目前的卡上執行 `vcgencmd`（ssh），或實驗台的板子紀錄；沒給或不在清單上 → 拒絕 | 驗不過、沒給 → 拒絕 | 控制燒卡電腦與釘選指紋的人 |
| helper 的 `BootConfigSectionsOK`（`updwork.go:969-983`） | — | 新格式下只看執行中韌體的 `coreFreqMinOK()`（`cmd/batman-provhelper/update.go:186-192`）；`[pi4]` 段由 CI gate 保證 | — | — |
| 更新包的 `SHA256SUMS` | `build-ab-payload.sh` / worker、`batman-slot`、`platform-ab.sh` | 恰好三行 | 其他 → 拒絕 | 持有 K 的人 |
| 更新包的 `metadata` 的 `format=` | `build-ab-payload.sh` / 三個檢查點 | 只用於訊息 | 不用來判定 | 任何能改包的人 |
| 更新清單 key 7、8、9 | `signrel.py`、`release-sign.sh` / `release.Decide`、`update.check` | §2.3 | key 8 對不上 → reason 5 | 持有 K 的人 |
| `/boot/BATMAN-BYPASS` | §2.8 | 存在即有效 | `/boot` 不是掛載點 → `f5 internal` | root、拿卡的人 |
| `vcgencmd bootloader_version` / `bootloader_config` 的輸出 | 開機韌體 / `batman-slot`、燒卡工具 | `timestamp <十進位>` 一行；設定逐行 `KEY=VALUE`（實際樣本在實驗紀錄） | 解析不了、指令不在、逾時 → 當成不在清單上（拒絕寫槽） | 有 root 的人可以換掉 `vcgencmd`；他已是 root |
| `ab-layout`、`eeprom-verified` | Batman repo / 上表的讀者 | 一行一個值；只從 `/rom` 讀。**sysupgrade 第二階段沒有 `/rom`**：讀第一階段經 `RAMFS_COPY_DATA` 從 `/rom` 複製進 ramfs 的那一份，別的都不讀（第三輪 A-I1、B-m5） | 缺或格式錯 → 每個讀者都拒絕 | repo |
| CI 產物與來源證明 | `release-build.yml` / `release-sign.sh` | §2.7 | 過期、對不上、來自別的 run → 拒簽 | 能合併 firmware PR 的人 |

**每個讀者的測試**

| 讀者 | 測試 | 狀態 |
|---|---|---|
| 開機程式 | 實驗紀錄 E1–E6（已做）；T2、E7、T-E2b | 部分已有；其餘在實作 PR |
| `batman-slot` 各指令 | T4、T6、T8、T11、T13；既有的 `tests/prov-p1/*`、`tests/sl7/*` 改寫 | 缺，本單的實作 PR |
| `parseBootinfo` | T15：真的 `batman-slot` 在每一種槽況下的輸出餵給 Go 的解析 | 缺，同上 |
| `BootConfigSectionsOK` | Go 單元 | 缺，同上 |
| `platform-ab.sh` 第一、二階段 | `tests/prov-p1/batman-slot-stage-root.sh` 改寫，新舊格式各一；T5 | 缺，同上 |
| `release.Decide` / `update.check` | `release` 單元加 key 8 常數、key 9 | 缺，同上 |
| App（reason 5 的文字；原因碼 29） | App 的測試 | reason 5 已有；原因碼 29 **缺**：App 的 PR（#255 的 session 的檔，先協調） |
| `halow-status` 的槽狀態行 | T14：每一種事件行 → 印出的文字；文字裡不得出現「signed / verified boot」；`BATMAN-VERIFIED` 只表示「讀回比對過」 | 缺，本單的實作 PR |
| 燒卡工具的「只修 p1」 | T1 的修卡案例（真機） | 缺，本單的實作 PR |
| `release-sign.sh` 的簽章日誌 | 起點被往後挪、起點不是祖先、日誌不見 → 各自拒簽 | 缺：#405 的第二個實作 PR |
| `release-sign.sh` | 它還不存在 | **缺**：#405 的第二個實作 PR |
| #115 的佈建工具（讀 `dev-boot-key.fpr`） | 餵開發公鑰 → 拒絕 | **缺**：#115 |
| helper 的 `bypassAsked()`、`halow-status` | T-B1 到 T-B6 | 缺，本單的實作 PR（改的是 #255 的檔，先給它看） |
| 燒卡工具（讀簽過的更新包、EEPROM 版本） | T1 加「沒簽的包 → 拒絕」「EEPROM 不在清單 → 拒絕」 | 缺，同上 |
| DV 的三支直接呼叫 `bootinfo` 的腳本 | 各自既有的離線測試更新預期輸出 | 缺，同上 |

## 6b. 指令 × 欄位

| 指令 | `BOOT.IMG` 的名字 | 它的內容 | `BOOT.SIG` | BAD | VERIFIED | root | `autoboot.txt` | tryboot | `BATMAN-BYPASS` |
|---|---|---|---|---|---|---|---|---|---|
| `stage-root` / `apply` / `write` | 改成 OFF → 改回 | 就地覆寫 | 暫名 → 改名 | 寫 → 清 | 清 → 寫 | 清開頭 → 寫 | 不寫 | 清（`apply` 最後設） | 不碰 |
| `invalidate_slot`（驗證失敗、規則 3、bench 的 `test-invalidate`） | 改成 OFF；**有兩個名字時不碰** | 不碰 | 不碰 | 寫（最後） | 不碰 | 清開頭 | 不寫 | 不碰 | 不碰 |
| `arm` | 讀（恰好一個名字） | — | — | 讀 | 讀（要是這次開機） | — | 讀 | 設 | — |
| （`arm`、`bootinfo` 也讀外層的 `CONFIG.TXT`，不再讀 `distroconfig.txt`：今天沒有它就 rc 18，`batman-slot:811-812,833-836`） | | | | | | | | | |
| `commit`、`rollback`、`tryboot-other` | 讀 | — | — | 讀 | — | 讀版本 | 寫（`tryboot-other` 不寫） | `tryboot-other` 設 | — |
| `bootinfo` | 讀（在不在） | — | — | 讀 | 讀 | — | — | — | — |
| `boot-tidy` | 讀；經 `invalidate_slot` | — | — | 寫 | — | 讀版本、讀開頭 | 不寫 | — | — |

沒有秘密欄位；沒有欄位來自未驗證的網路輸入。`invalidate_slot` 不可自行復原（要一次更新），是既有行為。

## 6c. 功能 × 功能

| 和誰 | 會不會衝突 | 處理 |
|---|---|---|
| OTA 試用與 autocommit | 不衝突（真機上照常：E1a、E4b 冷） | 不改 |
| SL-7 規則 3、`tryboot-other` | 判斷與動作換成 §2.2、§3.2 | 改 |
| SL-7「f5 的槽不認定」 | 不變（真機上照常：晶片版映像在沒有晶片的板子上被拒絕認定） | 不改 |
| 擁有者恢復出廠（#255 ⑦） | 不碰槽的外層 | 不衝突 |
| 「設定後不重開」（#255，進行中） | 檔都在 RUNDIR 與 `/etc/config` | 不衝突；`batman-slot`、`converge.go`、`update.go` 是共用或對方的檔，改之前給 #255 的 session 看 |
| 維護模式與 OTA 閘門 | 閘門在寫入之前；EEPROM 的檢查沿用「第一階段記下、第二階段採用」 | 不改閘門 |
| 旁路模式 | §2.8 | 改 helper 一個函式 |
| 開錯槽的自我修正（`95-batman-storage:431-470`、`batman-reboot:35`、`bootfacts.sh`） | 佈局與編號沒變，所以這幾處寫死的 `1|2` 與 `bf_pi4` 都還對 | 不改；E7 量 |
| joinwatch 的自動重開 | 不變（真機上看到一次） | 不改 |
| `92-batman-ramoops-fix`、`fix-ramoops-dtbo.sh` | 新格式下沒有東西可改 | §6 |
| `ab-selftest --destructive`、DV 的槽單元 | 靠直接改外層做壞槽 | 改成經 `batman-slot` |
| #109（dm-verity）、#115（v2.3 強制） | 沿用這個格式 | 根雜湊的位置已留；雜湊樹的位置未定 |
| #401、#402、#404（v2.5） | 讀槽的狀態 | 讀 `bootinfo`，格式不變 |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`。本單不新增節點狀態、不新增轉換；S-bypass 的進入條件多一個。

| 節點狀態 | #405 做什麼 | 擁有者看到什麼 |
|---|---|---|
| 未上電 → 開機中（初始狀態） | 從 `boot.img` 載入；落到哪一槽的規則不變 | 開機時間和今天同一個範圍（A7） |
| F1 未認領、F3 已認領、F4 成員 | 更新寫入換成 §3.1 | 更新的畫面與原因碼不變；舊節點收到新包時看到「需要重燒卡」；EEPROM 未驗證時看到新的那一句 |
| F5 凍結 | `tryboot-other` 判斷另一槽的方式換了 | 不變 |
| F5 `identity-lost` 等 | 不變（真機上看到 `commit` 被拒） | 不變 |
| F5 `bypass`（S-bypass） | 進入條件加上 p1 的標記檔 | 手機連不上、LED 照 F5；`halow-status` 多一行 |
| F5 `internal` | 多一個來源：`/boot` 不是掛載點 | 既有 |
| F6 恢復原廠中 | 不碰 | 不變 |
| 試用槽（S-slot）、S-ota | §3.1、§3.3 | 不變 |
| 開錯槽 | 不變 | 不變 |
| S-bench | bench rom 多一個動詞 `test-invalidate` | — |
| T15 OTA、T23 擋舊槽 | 動作換成新的 `invalidate_slot`；T23 的冪等檢查改看檔名；「讀不到 → 不標」多兩個例外（§3.2 規則 4、5） | 不變 |
| T11 重燒 | 舊格式的節點換新格式只有重燒；重燒回到 F1，要重新認領 | 一次性的換卡；App 對舊節點顯示「這版需要重燒卡」 |
| 維護模式 | 不變：寫入的閘門在 `batman-slot` 的事前檢查之前（rc 19） | 不變 |
| F5 `internal`（p1 讀不到） | §2.8 | 手機連不上；修卡後回到原本的狀態，不用重新認領 |

## 6e. DFD 與信任邊界

沿用 `255-threat-model.md` 的編號。
- **B14（發行流程 ↔ 節點）、F14**：更新包的內容物變成三個檔；簽章與授權的鏈不變。B14 的上游多了：CI 的開機簽章（公開鑰匙，不是信任的來源）、來源證明、擁有者電腦上的 §2.7 那張表。
- **B8（卡 / 實體）**：外層多了 `boot.img`、`boot.sig`；p1 多了 `BATMAN-BYPASS`。拿到卡的人能做的事不變（L9）。E6 的復原就是這個邊界上的操作（把卡拿到電腦上改名）。
- 節點內、root 之間的新資料流：F-405a worker → `batman-slot write`；F-405b `batman-slot` → 外層與 root；F-405d `bootinfo` 的 stdout → helper；F-405f helper → `/boot/BATMAN-BYPASS`（唯讀）；F-405g `batman-slot` → `vcgencmd`（讀 EEPROM 版本與設定）。
- 節點外的新資料流：F-405e CI → 擁有者的電腦；F-405h 擁有者電腦上的簽章日誌 → `release-sign.sh`。
- **B9（出廠、修理 ↔ 節點）**：燒卡工具與它的「只修 p1」模式；輸入是簽過的更新包與操作員給的 EEPROM 版本（§6a）。
- 沒有新的網路入口、沒有新的 socket、沒有新的 provd 動詞。

## 6f. STRIDE

| 元件 / 資料流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| 外層的 `boot.img` / `boot.sig`（B8） | 第二級不驗章：放一個別人做的 `boot.img` 照開（E1b、E1c 就是這件事）。**不宣稱擋得住**（L9；#115） | root 或拿卡的人可以換、可以改名（S-A） | 寫入記 otalog | 無秘密 | 改名讓槽不可開：要 root；兩槽都改 = 開不起來（E6；今天等價：改壞兩個 cmdline） | 無 |
| 更新包（B14、F14、F-405a） | 更新章不變 | 名字固定三個；`boot.sig` 被更新章涵蓋；`metadata` 沒被涵蓋，不用它判定 | 既有 | 無秘密 | 大小與外層的狀態在寫入前檢查 | 更新權不等於 root（R115）：更新包寫不到 p1 的選槽檔、標記、外層的 `config.txt` |
| 外層的 `CONFIG.TXT` | — | root 或拿卡的人改它 → 這台回 reason 5、不能更新。他們已能讓槽消失 | — | — | 同左 | 無 |
| `bootinfo` → helper（F-405d） | — | 只印固定格式 | — | 不再印 `distroconfig` | 逾時由 helper 管 | 無 |
| `BATMAN-BYPASS`（F-405f） | — | root 或拿卡的人才放得了 | `halow-status` 印來源與內容 | 無 | 放了讓節點上鎖：這些人本來就做得到 | 旁路只會更封閉。程式裡沒有元件把 `f5 bypass` 當成比別的 F5 更開（第二輪審查 B 查過） |
| `vcgencmd` 的輸出（F-405g） | — | 有 root 的人可以換掉 `vcgencmd` 讓檢查過或不過；他已是 root | — | — | 讓檢查不過 → 這台不能更新（把節點釘在舊版）：要 root | 無 |
| EEPROM | — | 有 root 或拿復原卡的人可以刷成清單外的版本（殘餘） | — | — | 同左 | 無 |
| CI 的建置、開機簽章、來源證明（F-405e） | 開發鑰匙公開，不是身分 | §2.7 的表與殘餘 R-a、R-b | run 紀錄、job summary、簽章紀錄 | 無秘密 | Actions 被停 → 出不了版；#534 | 能合併 firmware / Batman PR 的人決定映像內容（R39；R-b） |
| 燒卡工具與「只修 p1」（B9） | `rel` 一定驗 S；bench 驗 T | 控制燒卡電腦的人可以寫任何東西到卡上（等於拿到卡） | 工具印出驗了什麼 | 無秘密 | 拒絕 → 不能燒 | 無 |
| 開機開發鑰匙 | 任何人都能簽 | 被寫進 OTP / EEPROM 就被信任：由 #115 的佈建工具擋（名單） | — | 私鑰公開 | — | 第三級的實驗機信任它：那份 EEPROM 映像不得用到別台 |

## 7. 機制狀態機與閉環檢查

**儲存的值**（每個槽一份，都持久）：I（外層有名為 `BOOT.IMG` 的檔）、H（root 開頭有效）、B（外層有 `BATMAN-BAD`）、V（`BATMAN-VERIFIED` 的內容）。寫入者都是 `batman-slot`（root 另有 sysupgrade 第二階段）。節點層級新增一個：p1 的 `BATMAN-BYPASS`（寫入者不在產品內）。其餘節點層級的值不變（SL-7 §8a）。

**初始狀態：未上電。** 上電 → 開機中 → 依 `autoboot.txt` 與 tryboot 旗標落到某一槽 → 那一槽 I 且 H 就開；沒有 I，開機程式略過、到另一槽（E4a、E4b）；有 I 沒有 H，核心重開。槽層級的圖從「新卡，還沒燒」畫起。圖：`405-slot-states.svg`。

**節點層級的狀態圖不變**（SL-7 的六個狀態，`255-sl7-state-diagram.svg`），本單不加狀態、不加箭頭。

**槽層級：I、H、B 的八種組合**

| I | H | B | 名稱 | 怎麼到 | 開機程式 / 核心 | `batman-slot` 能不能選它 | 怎麼離開 |
|---|---|---|---|---|---|---|---|
| I | H | – | **可開**（S1 這次開機驗過／S2 較早或新卡） | 燒卡；寫入完成 | 開（E1a、E3） | 能（`arm` 另要 V 是這次開機） | 被寫入、被停用 |
| – | – | B | **已停用**（寫入中、驗證失敗、低於下限） | `invalidate_slot` 做完 | 略過（E4a） | 不能 | 成功的寫入 |
| – | H | B | 寫入中（root 已寫） | 寫入第 3–7 步之後中斷 | 略過 | 不能 | 下一次寫入 |
| I | H | B | 內容已驗、還沒摘標記 | 寫入第 8 步之後中斷 | **開得起來** | 不能（有 B） | 下一次寫入 |
| – | H | – | 停用做到一半（只做了 ①） | ① 之後中斷 | 略過 | 不能 | boot-tidy 下次開機補做 ②、③ |
| – | – | – | 停用做到一半（做了 ①、②） | ② 之後中斷 | 略過 | 不能 | boot-tidy 補做 ③ |
| I | – | – | root 不可用、還沒有標記 | EEPROM 未驗證時規則 3 做完 ② 就中斷；卡壞；有人動過 | 核心掛不到 root → 重開 | 規則 1 讀不到版本 → 拒絕；`arm` 不會遇到（V 不符） | boot-tidy 下次開機寫 B（§3.2 規則 4）；下一次寫入 |
| I | – | B | EEPROM 讀到而不在清單上時被規則 3 停用的舊槽（§2.6）；上一列補了標記之後；有兩個名字時的停用 | §3.2 | 核心掛不到 root → 重開 → 回預設槽（今天被停用的槽就是這樣） | 不能 | 下一次寫入；原因是 `below-floor` 而 EEPROM 之後在清單上 → 規則 5 補 ① |

**I、H、B 之外會停留、而且有人讀的東西**（第三輪 A-D6）：

| 情況 | 怎麼到 | 開機程式 | 各指令 | 怎麼離開 |
|---|---|---|---|---|
| 兩個映像檔名（同一串叢集） | 改名斷在中間（A3） | 照 `BOOT.IMG` 那一個開 | 寫入 rc 21（上傳前）；停用只做 ②③；`arm` 不選 | 重燒（不在節點上修，§16） |
| 兩個名字都不在，空間不夠 | 兩次斷在改名中間 | 略過 | 寫入 rc 21 | 重燒 |
| 映像檔大小不對（含大小 0 的名字，A3 的第五種） | 新建時被打斷；改名跨磁區時斷電 | 若叫 `BOOT.IMG`：**被選到就卡住**（tryboot 選到：E9，拔插電回預設槽；預設槽：沒有試，推論每次上電都卡）；叫 `BOOTOFF.IMG`：略過 | 寫入 rc 21；`arm` 不選 | 重燒 |
| 外層 `CONFIG.TXT` 不是那一行 | 有人動過、卡壞 | 不會去找 `BOOT.IMG` → 略過（真機上沒做這一條，同 E5a 的類） | 不能被選；`bootcfg` 對不上 key 8 → reason 5 | 重燒 |
| 外層掛不起來 | 卡壞；或只是這一次讀取錯誤 | 略過（E5a） | 寫入拒絕；boot-tidy 不動作（§3.2 規則 1） | 下次開機讀得到就恢復；否則重燒（p1 是「只修 p1」） |

「I H B」：它開得起來，內容是完整驗過的新版；不會被設旗標、不會被認定（`commit` 拒絕有 B 的槽）。它不可能是低於下限的槽：這個組合只出現在寫入的最後，寫進去的版本通過了規則 4。規則 3 要停用的舊槽走 `invalidate_slot`，第一步就拿掉 I（或在 EEPROM 未驗證時拿掉 H），不會停在這個組合。

**轉換**（`[條件] / 動作`；條件互斥且涵蓋）

| 從 | 條件 / 動作 | 到 |
|---|---|---|
| 新卡 | [燒卡，更新章驗過，EEPROM 在清單上] / 寫兩槽 | 可開（S2） |
| 可開 | [對這個槽開始寫入，事前檢查都過] / `invalidate_slot` | 已停用 |
| 可開 | [規則 3：版本明確低於下限，EEPROM 在清單上] / `invalidate_slot` | 已停用 |
| 可開 | [規則 3，EEPROM 不在清單上] / 清 root 開頭、寫 B | I – B |
| 可開 | [其他] / – | 可開（S1 在重開後成為 S2） |
| 已停用、– H B | [寫入完成且三樣讀回相符] / 第 7–10 步 | 可開（S1） |
| 已停用 | [寫入失敗、不符、中斷] / – | 已停用，或上表的中間組合 |
| 任何中間組合 | [下一次寫入] / 從第 1 步重來 | 已停用 → … |
| – H –、– – – | [開機，外層掛得起來，boot-tidy 看到沒有 `BOOT.IMG`] / 只補缺的 ②、③ | 已停用 |
| I – – | [開機，root 開頭讀成功而魔數不對，沒有 B，供電夠] / 寫 B | I – B |
| I – B（`below-floor`） | [開機，EEPROM 讀到而且在清單上] / ① | – – B |
| 兩個名字 | [規則 3：低於下限] / 只做 ②③ | I – B（加上兩個名字） |
| 任何 | [外層掛不起來] / 不動作 | 同一個 |
| 任何 | [斷電] | 同一個組合 |

**閉環檢查**

| 圈 | 靠什麼停 | 上限 |
|---|---|---|
| 已停用 → 寫入 → 失敗 → 已停用 | 每一圈要有人或 App 再發起一次更新 | 由人決定 |
| 開機落到沒有 I 的槽 → 開機程式到另一槽 | 另一槽可開就停（真機驗過）；兩槽都沒有 I 是死路（E6），不是圈 | 一步 |
| 開機落到「I 沒有 H」的槽 → 核心重開 → 再落到它 | 和今天「落到被停用的槽」是同一圈：沒有確定的上限（SL-7 §8a 已接受的殘餘）。新格式下這個組合只在 EEPROM 未驗證、卡壞、或有人動過時出現 | 殘餘，範圍變小 |
| boot-tidy 每次開機補做停用 | 做完就沒有 I 且有 B（或有 I、沒有 H、有 B），下一次開機第 1、2 個判斷就結束 | 一次 |
| `f5 bypass` → 重開 → `f5 bypass` | F5 時 joinwatch 不自動重開，`bypass` 不在例外裡 | 由人決定 |
| `/boot` 不是掛載點 → `f5 internal` → joinwatch 重開 → 還是 | joinwatch 既有的帳本：連續未入網 3 次就不再重開 | 3 |
| SL-7 既有的圈 | SL-7 §8a | 不變 |

**死路**
- **兩個槽都不可開**：節點不回應，綠燈恆亮、沒有閃爍碼（E6），現場的人從燈號看不出原因。**出路是重燒卡。** 把卡拿到電腦上把 `BOOTOFF.IMG` 改名回來只對「root 完好、映像是被手動改名拿開」的槽有用（E6 的復原就是這種）；產品停用的槽在第 ② 步清了 root 的開頭，改名回來只會進核心重開的圈（第三輪 A-D3）。產品不會自己走到這裡：`batman-slot` 不對執行中的槽動手（precheck；規則 3 不對 `[all]` 的槽動作；`test-invalidate` 也拒絕）。和今天相同。
- **p1 讀不到**：節點上鎖（§2.8）；出路是 joinwatch 的自動重開，或「只修 p1」。
- EEPROM 讀到而不在清單上：節點可用但不能更新；出路是重燒一張清單上有它的卡，或刷 EEPROM（§2.6）。`halow-status` 與 App（原因碼 29）顯示。
- 旁路：production rom 上要拿卡出來刪標記。
- 槽不能再寫（兩個名字、兩個都不在而且空間不夠、映像檔大小不對；上表）：那個槽照常可開或照常不被選，寫入在上傳前就以原因碼 29 拒絕，`halow-status` 顯示，節點其餘功能與另一槽照常。出路是重燒。會不會出現取決於 A3。**例外（E9，2026-12-12）**：大小 0 而叫 `BOOT.IMG` 的槽不是「照常不被選」——開機程式選到它就卡住。tryboot 選到時拔插電可回；若它是預設槽，推論每次上電都卡（沒有在真機上做），出路是把卡拿出來修或重燒。**產品自己走不到這兩種**：寫入只寫非預設槽（執行中的槽不是已提交的預設槽時拒絕寫入，`batman-slot:575` 與 `is_trial` `:848-853`；開錯槽時也拒絕，`:569`），所以大小 0 的 `BOOT.IMG` 只會落在非預設槽；它只在第 8 步改名時出現，那時 B 還在（第 9 步才刪），`arm`、`rollback`、`tryboot-other` 都不選有 B 的槽；下一次寫入在上傳前以 rc 21 拒絕。剩下的路是「預設槽也壞了、冷開機往另一槽走」，那本來就是兩槽都不可開的死路，差別只是燈號。第二道檢查見 §17 第 15 項。

**這一輪（v3）畫出來的問題與改法**
1. 把「EEPROM 未驗證時規則 3 只做核心那一層」畫進去之後，多出一個**設計自己會寫出來**的「I – B」，和它做到一半的「I – –」（v2 把這兩個歸成「不是本機制寫的」）。它們在開機程式看來是可開的，靠核心重開回來，是今天被停用的槽的行為。「I – –」沒有標記、又讀不到版本，boot-tidy 照舊規則不會動它 → 加 §3.2 規則 4（只寫一個標記檔，用既有的寫法）。
4. 第三輪審查（A-M1、A-D2、A-D6）：「兩個名字」碰上停用會釋放共用的叢集 → 停用跳過 ①；外層掛不起來時不動作（不清健康退路槽的 root）；I、H、B 之外的五種情況補成上表。
2. v2 的「格式化後 B 被清掉」「格式化到一半編號位移」兩個問題隨重新格式化一起消失。
3. 真機的 E5b 把一個原本歸給開機程式的風險（編號位移）改判給我們自己的 `fw_part`，§2.5 改掉。

## 8. 依賴元件在每個狀態做什麼

| 槽的狀態 | 依賴的元件 | 在這個狀態持續期間它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 另一槽沒有 I（任何 H、B） | 開機程式 | 不會被設成 tryboot 的目標；開錯槽或誤指到它時略過（E4a、E4b） | 無 | 下一次成功的更新 | 已做；T12 |
| 同上 | `batman-slot`：`arm`、`rollback`、`tryboot-other` | 拒絕 | App：既有的原因碼（reason 22）；`halow-status`：另一槽不可用與原因 | 同上 | T8、T11 |
| 同上 | helper 的 worker | `bootinfo` 四欄齊全（`bad=1`，`bootcfg` 照常）；`update.apply` 對這個槽照常開始寫入 | App 既有的畫面 | 同上 | T15 |
| 同上（可持續幾個月） | `BootConfigSectionsOK` → `health` 的 `ConfigOK` | 不受影響：只看執行中的韌體 | 不變 | — | Go 單元 |
| 同上 | `batman-autocommit` | 不受影響；它呼叫的 `boot-tidy` 見 §3.2 | — | — | 既有；T6 |
| 另一槽「I H B」 | `halow-status`、App | 顯示不可用（有 B）；實際上開得起來。**認知與事實不同的一格**：`halow-status` 由「B 的原因是寫入中」加「有 `BOOT.IMG`」印成「上次更新在最後一步中斷，內容完整，重新更新即可」 | 這一行 | 下一次更新 | T6 |
| 另一槽「I – B」或「I – –」 | 開機程式、核心 | 落到它 → 核心重開 → 回預設槽（既有的那一圈） | 多一次重開 | 下一次更新 | T6 |
| 原因碼 29 的狀態（EEPROM 讀到而不在清單上，或槽不能再寫；持續到維護者處理） | App 的更新頁（`swupd.rs`） | `update.check` 時收到 29 → 顯示那一句，**不重試、不自己進維護模式**（和 26 不同：26 會讓 App 進維護模式後重查，`swupd.rs:939`）；每次擁有者重新開始更新都再查一次、再顯示 | 更新頁的那一句；技術資訊裡是代碼 29 | 維護者重燒或刷 EEPROM | App 的單元測試：29 → 那一句、不重試；負對照：走預設句的版本顯示「更新沒有成功 — 請再試一次」 |
| 同上 | App 的首頁、節點頁 | **不變**：這兩頁不讀更新的狀態，所以在擁有者開始更新之前不會顯示這個狀態。擁有者要知道，得開始一次更新，或由維護者看 `halow-status`。讓首頁主動顯示要一條新的讀取路徑（新機制），不在本單；記在 §16 | 平常看不到；開始更新時看到那一句 | 同上 | 無（沒有改動）；App 的 PR 由 #255 的 session 審 |
| EEPROM 不在清單上（持續到有人處理） | `batman-slot`、helper、App、燒卡工具 | 寫槽被拒；規則 3 只做核心那一層；其餘照常 | `halow-status` 一行；App 的新原因碼與文字（不是「請稍後再試」） | 更新清單或 EEPROM | T13 |
| 旁路 | helper 不讀不寫 R；服務不起；autocommit 不認定；不收更新；joinwatch 不自動重開 | 手機連不上；`halow-status` 一行 | 拿掉標記 | T-B1 到 T-B6 |
| 兩槽都沒有 I | 沒有任何元件在跑 | 綠燈恆亮 | 人到場，重燒 | E6（已做） |
| 另一槽不能再寫（兩個名字、大小不對、沒有空間） | helper 的 worker | `update.check` 時 `precheck-node` 就拒絕（rc 21 → 原因碼 29），不收上傳 | App：原因碼 29 的文字 | 重燒 | T6 的映像 → `precheck-node`；負對照：檢查只在 `precheck` 時，拒絕發生在上傳之後 |
| 同上 | `halow-status` | 讀 otalog 的事件行，印「B 槽的外層要修，請重燒」 | 這一行 | 同上 | T14 |
| 同上 | boot-tidy；`rollback`、`tryboot-other` | 規則 3（兩個名字只做 ②③）；不選它 | — | 同上 | T6 |
| p1 讀不到 | helper（converge）、joinwatch | `f5 internal`；joinwatch 依既有帳本重開，最多 3 次 | 手機連不上；`halow-status` 一行 | 讀得到了就恢復；否則「只修 p1」 | T-B4（真機） |

**受影響的產生者、工具、測試**（每一個在實作 PR 裡改，追溯表各一列）
- 產生者：firmware `scripts/make-boot-img.sh`（新）、`build-firmware.yml`、`fast-build.yml`、`scripts/local-ab-tar.sh`、`scripts/build-board.sh`、`release-build.yml`（新）；Batman `scripts/build-ab-payload.sh`（順便修 `:76` 在成功時印 I/O error）、`build-gpt-ab-card.sh`、`build-ab-image.sh`、`flash-card.*`。
- 節點：`batman-slot`、`platform-ab.sh`、`92-batman-ramoops-fix`（拿掉）、`halow-status`、`node/update.go`、`node/updwork.go`、`cmd/batman-provhelper/converge.go` 與 `update.go`（後四個是 #255 的 session 的檔）。**不用改的**（因為佈局與編號沒變；第二輪審查 A 點名的那幾處）：`bootfacts.sh`、`95-batman-storage`、`init.d/batman-reboot`、`platform-ab.sh:316`、`batman-slot:1128` 的寫死編號。
- App：EEPROM 未驗證的原因碼與文字（#255 的 session 的檔）。
- 節點外的工具：`deploy/provisioning/fix-ramoops-dtbo.sh`、`scripts/ab-selftest.sh`、`tests/tools/peer/signrel.py`；燒卡工具（加「只修 p1」）。
- 做追溯表時逐一查是否讀外層的（第三輪 A 列出、本文還沒列）：`scripts/node/prov-rbarm-254.sh`、`prov-rbfix-254.sh`、`scripts/dv/slot-guard-254.sh`、`fresh-254.sh`、`eh13-pre-254.sh`、`scripts/test-dv-preflight.sh`、`tests/prov-p1/tryboot-ack.sh`、`lib-host.sh`、`scripts/lib/protected-set.txt`。
- 測試與 DV：`scripts/dv/prov-chain0-254.sh`、`prov-update-254.sh`、`prov-254.sh`、`s5-254.sh`、`slot-floor-255.sh`、`test-p3-payloads-254.sh`、`test-prov-update-254.sh`、`test-ud-recover-254.sh`、`prov-wbox-nocommit-254.sh`；`scripts/node/fw-boot-254.sh`、`prov-p9-254.sh`、`slotlock-lib-254.sh`；`scripts/daily-validation.sh`、`negctl-old-slot-254.sh`、`test-ab-selftest-254.sh`、`test-slot-traps-255.sh`、`test-slotlock-254.sh`、`test-s5-node-254.sh`；`tests/ab-card-invariants.sh`、`tests/prov-p1/batman-slot-stage-root.sh`、`s5-payload.sh`、`s5-slot-lock.sh`、`p9-judge.sh`、`rbarm.sh`；`tests/sl7/slot-floor-255.sh`、`min-version-build-255.sh`；`tests/sl3/ota-gate-255.sh`；Go 的 `updwork_test.go`、`update_test.go`、`release/testdata/sums`。
- 基準與文件：`sp800-193-crosswalk.md`（三列提到開機簽章的地方補「v2.0 不強制」）、`docs/flashing-and-recovery.md`（燒卡前讀 EEPROM；E6 的復原做法）。
- `prov-chain0-254.sh` 的內文還在斷言 96 與 `batman-config-save` 的行為，那兩個今天已不讀旁路的旗標；改之前先查它現在跑不跑。

## 9. 中斷表

「中斷」= 斷電；`batman-slot` 被 TERM / INT / HUP / PIPE / KILL 結束；sysupgrade 第二階段被殺；呼叫者逾時；另一個 `batman-slot` 被啟動（槽鎖擋住，rc 14）。留下的除了儲存值，還有：外層的掛載點（`/mnt/slotboot.$$`）、槽鎖、`BOOTNEW.SIG`、覆寫到一半的 `BOOTOFF.IMG`。

**寫入（§3.1）**

| 做完這一步之後中斷 | 槽的值 | 下次開機 | 下次執行寫入 |
|---|---|---|---|
| 1 清旗標 | 原樣（可開，舊版） | 沒事 | 從頭 |
| 2-① 改名成 OFF：只有舊名 | 原樣 | 沒事 | 從頭 |
| 2-① 只有新名 | – H – | 略過；boot-tidy 補 ②、③ | 從頭 |
| 2-① 兩個名字（同一串叢集） | I H –，另有一個 `BOOTOFF.IMG` | 照常開舊版 | 事前檢查看到兩個名字 → 拒絕寫入（rc 21，「這個槽的外層要修或重燒」）。不在節點上修：兩個目錄項指向同一串叢集時，用一般的刪除會把叢集釋放掉，安全的修法要直接改目錄項，那是一個新的機制（§16） |
| 2-① 兩個都不在 | – H –，48 MiB 收不回來 | 略過；boot-tidy 補 ②、③ | 事前檢查：剩餘空間夠就新建一個 48 MiB 的檔並繼續；不夠 → rc 21，「這個槽要重燒」 |
| 新建 48 MiB 的檔時中斷 | – ? B，一個大小不對的 `BOOTOFF.IMG` | 略過 | rc 21，不在節點上刪（第三輪 A-I3） |
| 2-② 清 root 開頭 | – – – | 略過；boot-tidy 補 ③ | 從頭 |
| 2-③ 寫 B | – – B | 略過 | 從頭 |
| 3 寫 root（任何一點） | – ? B | 略過（沒有 I） | 從頭 |
| 4 覆寫 `BOOTOFF.IMG`（任何一點） | – H B，檔案內容新舊混雜 | 略過（它不叫 `BOOT.IMG`） | 從頭，整個重新覆寫 |
| 5、6 驗證 | – H B → 不符時 – – B | 略過 | 從頭 |
| 7 改名 sig | – H B | 略過 | 從頭 |
| **8 改名回 `BOOT.IMG`**：只有舊名 | – H B | 略過 | 從頭 |
| **8**：兩個都不在 | – H B | 略過 | 同 2-① 的「兩個都不在」 |
| **8**：只有新名 | I H B，內容驗過 | 開得起來、不會被選 | 從頭（多做一次，不會錯） |
| **8**：兩個名字 | I H B，另有一個 `BOOTOFF.IMG` | 開得起來、不會被選 | 同 2-① 的「兩個名字」：拒絕 |
| 9 刪 B（刪到一半） | I H B，或 I H – 加一個收不回的叢集 | 前者同第 8 步；後者可開 | 從頭；無害 |
| 9 刪 B | I H –，沒有 V | 可開（S2） | `arm` 要這次開機的 V → 拒絕 → 重新更新 |
| 10 寫 V | 完整 | 可開（S1） | 可以設旗標 |

「兩個名字」與「兩個都不在」是 A3 的假設裡 vfat 改名在斷電時可能留下的兩種壞結果。兩種的出路都落在「拒絕並說明」或「還有空間就繼續」，不會落在「記成做完但沒做完」。它們實際出不出現、多常出現，由 T6 的手工映像與 T7 的 50 次斷電回答；T7 結束時逐槽檢查「恰好一個名字」。

**停用（§3.2）**：①、②、③ 各自之後中斷 → 上表 2-①、2-②、2-③；boot-tidy 下次開機補做，補做本身的每一步之後中斷結果相同。EEPROM 未驗證或有兩個名字時只有 ②、③：② 之後中斷是「I – –」，下次開機 boot-tidy 的規則 4 寫 B。寫 B 時中斷：空的 `BATMAN-BAD` 也算有 B，安全。

每一列都落在「再做一次」或「安全停住」。V 最後寫而且綁 boot_id。

**掛載、鎖、行程——逐條路徑**

| 路徑 | 私有掛載命名空間 | 被 KILL 之後留下 |
|---|---|---|
| helper 呼叫的 `write`、`arm`、`disarm`、`bootinfo`、`precheck-node`（`cmd/batman-provhelper/update.go:27-29`） | 有 | 掛載隨行程消失；flock 隨行程釋放 |
| autocommit 呼叫的 `boot-tidy`、`commit`、`tryboot-other` | 沒有 | 外層可能還掛在 `/mnt/slotboot.<pid>` → 之後對那個槽的指令 rc 14，直到重開（既有行為；TERM / INT / HUP 時 EXIT trap 會卸載，KILL 不會） |
| 操作員或 DV 直接呼叫的 `rollback`、`apply`、`bootinfo` | 沒有 | 同上 |
| sysupgrade 第二階段 | 沒有 | 之後一定重開 |

A 槽的外層是 p1，平常掛在 `/boot`；`batman-slot` 寫 A 槽時重用這個掛載（今天的做法，`:461`，不變），所以對 A 槽沒有額外的掛載要清。

## 10. 跨元件對話（階梯圖）

圖在 `405-ladders.mmd`（L0–L6）。每一張的最後一欄是對話結束時的核對：每一方停在哪個狀態，它認為的和實際是否一致。

| 階梯 | 線上的限制（來源） | 畫了哪些情況 | 對話結束時：各方認為的與實際 |
|---|---|---|---|
| L0 `batman-slot` → 外層 → **開機程式** → DT → 使用者空間 | EEPROM 在已驗證清單上（§2.6）；ramdisk 上限 180 MB（prior art A.1）；沒有開機看門狗（§0b）；DT 的值（`batman-slot:273-285`） | 槽可開（E1a、E3）；沒有 `BOOT.IMG`，開機程式拒絕這個槽、到另一槽（E4a、E4-A1b、E4b）；外層不是 FAT（E5a、E5b）；開機程式不回（兩槽都不可開，E6：綠燈恆亮）；開機途中斷電（中途重啟：這條路開機時不寫任何東西，下次上電從 `autoboot.txt` 重來；E4b 冷）；B8 上惡意但格式正確的 `boot.img`（第二級：照開，E1b / E1c 就是；第三級：驗章拒絕） | 使用者空間認為自己在哪一槽（cmdline 的 `batman_slot`）對照開機程式實際開的分割區（DT）：`assert_fw_sane` 比對，不是 1 或 2 就拒絕。`batman-slot` 認為「改名之後這個槽開不起來」對照實際：實驗裡每一次改名的結果都一致。唯一沒有機會核對的是 E6（節點沒在跑），所以產品不對執行中的槽動手 |
| L1 worker → `batman-slot write` | 寫入的逾時（`node/update.go` 的 `slotWriteT`）；槽鎖一次一個（rc 14，其他呼叫者只等 3 秒，`batman-slot:113-121`）；外層 128 MiB、`boot.img` 恰好 48 MiB | 成功；事前檢查拒絕（rc 13 / 18，槽沒動）；驗證不符而拒絕（rc 13）；鎖被佔（rc 14）；`batman-slot` 不回（被殺或卡住 → 逾時）；helper 中途重啟 | 成功：worker 認為已驗證，實際 S1 → 一致。拒絕：worker 認為沒寫，實際沒動或已停用 → 一致。逾時或中途重啟：worker 沒有紀錄（認為「不知道」），實際是 §9 的某一列；它下一步一定先讀 `bootinfo`，以實際為準 |
| L2 worker → `batman-slot bootinfo` | `bootinfo` 的逾時；只解析 stdout（`cmd/batman-provhelper/update.go:123`）；讀不到時 600 秒後才重讀、鎖被佔 60 秒（`node/update.go:38-39`） | 每一種槽況都四欄齊全；外層掛不起來（`bad=1`、`bootcfg` 64 個 0；E5a 的情況）；拒絕（rc 18：`ab-layout` 讀不到）；不回（逾時）；helper 中途重啟（快取消失，重讀） | worker 的快取認為的 = 讀的那一刻實際的。之後經同一個 helper 的指令都會重讀；sysupgrade 路徑改了槽時快取要到下一次 `update.check` 才更新（既有），期間 `arm` 自己重驗實際的 V |
| L3 ssh sysupgrade：第一階段 → 第二階段 → `batman-slot stage-root` / `apply`。**惡意但格式正確的更新包**：這條路沒有更新章（I-6），root 用 sysupgrade 寫一個沒簽的新格式包會被接受，和今天相同；root 本來就是信任的一方 | 第一階段記下的閘門與 EEPROM 結果 600 秒內有效（`OTAGATE`、`RUNDIR/eeprom-ok`）；第二階段讀 ramfs 裡的 `ab-layout`；`/tmp` 要放得下 `boot.img`（`platform-ab.sh:191`）；`stage-root` 的 stdout 只有一行（`batman-slot:653-656`） | 新格式通過；舊格式在第一階段拒絕（服務沒被停）；第二階段拒絕（rc 13 / 18）；第二階段被殺（中途重啟 → 一定重開）；`batman-slot` 不回（第二階段逾時後重開） | 第一階段認為「可以寫」對照第二階段實際的檢查：同一組檢查在第二階段重跑（EEPROM 那一項沿用記下的結果），所以第一階段的認知過期不會造成寫入。`stage-root` 之後 `apply` 認為 root 還在，實際：`begin_write` 冪等，不再清（§3.1） |
| L4 autocommit → `batman-slot boot-tidy` | 一次性服務，procd 不重啟（既有）；供電檢查；EEPROM 清單 | 另一槽已停用（結束）；停用做到一半（補做缺的）；兩個名字；root 讀成功而不對（寫 B）；低於下限（停用；EEPROM 讀到而不在清單上時只做核心那一層）；外層掛不起來（不動作）；拒絕（rc 14 鎖被佔或外層掛在別處、rc 17 / 18 來自 `assert_fw_sane`）；`batman-slot` 不回（autocommit 不等）；中途被 TERM（2026-12-18 改：boot-tidy 等鎖最多 180 秒、F5 時在同一次拿鎖內試另一槽、autocommit 轉送 TERM，見 `405-tidy-lock-design-v5.md` 與 `405-ladders.mmd` L4、L4a） | autocommit 不記 boot-tidy 的結果，每次開機重問；所以它不會認為「已停用」而實際沒有 |
| L5 CI（`release-build.yml`）→ GitHub → 擁有者的電腦（`release-sign.sh`） | 產物保留 5 天（`build-firmware.yml:328`）；Actions 可能被停；跨邊界 B14 的上游 | 正常；產物過期或抓不到（不回 → 拒簽）；§2.7 表的任何一列不符（拒絕）；run 中途被取消（中途重啟 → 沒有產物）；**惡意但格式正確**：run 本身被動過手腳（R-a），或 main 上有擁有者沒看過的東西（R-b） | `release-sign.sh` 認為「這是我看過的那個 commit 的建置產物」對照實際：commit 是不是擁有者看過的，由本機 clone 與清單保證到「擁有者確認過」；建置是否忠於那個 commit，沒有第二個環境可以比 → R-a |
| L6 App → 節點 `update.check`，節點是舊格式 | 節點每條連線的頻率限制（既有） | key 8 對不上而拒絕（reason 5）；節點不回；節點中途重啟 | App 認為「這台要重燒卡」，實際節點什麼都沒寫 → 一致 |
| L7 操作員 → 板子 → 燒卡工具（B9） | 板子目前的卡要能開、能 ssh；工具只信操作員給的值 | 板子回 `vcgencmd` 的值；板子不回（沒有能開的卡）→ 操作員查實驗台的板子紀錄，沒有 → 工具拒絕；值不在更新包的清單上 → 拒絕；**惡意但格式正確**：操作員給了一個清單上的值而板子其實不是 → 卡燒得出來，第一次開機時 `batman-slot` 自己讀 EEPROM，寫槽被拒（rc 21），`halow-status` 顯示 | 工具認為「這塊板子的 EEPROM 在清單上」，實際由操作員保證；不一致時節點自己的檢查在第一次寫槽前抓到 |

**信任邊界**：L1、L2、L4 在節點內同一個信任區（root 對 root）。L0 的外層在 B8。L3 的更新包、L5、L6 跨 B14。每個邊界的「惡意但格式正確」那一種：B8 → L0；B14 的更新包 → 更新章在 `write` 之前擋（`254-p3-impl.md` §3.7.5），多一個第四個名字的包在三個檢查點都被拒；B14 的上游 → L5。

## 11. 安全

**資產（assets）**：節點跑的是哪一個系統（對裝置的控制）；可用性（更新中斷不變磚、不可開的槽不卡住節點）；鑰匙：K 與演練根（由 §2.7 的流程使用）；開機開發鑰匙是公開的，不是資產，但「不得被信任」是要守的性質。不碰使用者資料。

**第二級沒有新增強制**，寫在：檔首、§2.4 的表、§2.5 的 gate 名稱、§6f、本節；基準文件也要跟著寫：`sp800-193-crosswalk.md` 提到開機簽章的三列、`255-threat-model.md` §3.0、`405-prestart-decisions.md` 成果三示範的那一句（§12）。成果三的示範要說「沒簽或簽錯的**更新包經 App** 被節點拒絕」（更新章）與「**流水線與簽章工具**拒絕產出或簽下不合格的 `boot.img`」，不能說「節點拒絕沒簽的開機映像」。並註明：root 經 ssh sysupgrade 寫一個沒簽的新格式更新包會被接受（這條路沒有更新章，I-6，和今天相同）；示範用的是 bench rom，它有 ssh。

**有一項檢查從節點搬到了發行端**：cmdline、`config.txt`、`distroconfig.txt` 今天由節點自己寫或拒絕更新，之後在 `boot.img` 裡，由 §2.5 的允許清單與 cmdline 的逐位元組比對在 CI 與 `release-sign.sh` 擋（第三輪 B-m6）。

| 行為者 | 第二級之後 |
|---|---|
| 遠端、沒有擁有者金鑰 | 不變：更新要擁有者授權加更新章 |
| 節點上的非特權行程 | 不變：外層、root、p1、`batman-slot`、`vcgencmd` 的結果都要 root 才動得了 |
| 被攻陷的元件或租戶（compromised component or tenant）：provd、容器 | 不變：非特權，只能轉送已簽的更新包；碰不到 `/boot` |
| 被移除的成員或管理員 | 不變：能推的最多是簽過、不低於下限的映像 |
| 節點上的 root | 不變：可以換掉或改名 `boot.img`、放旁路的標記、改外層的 `config.txt` 讓這台不能更新（S-A） |
| 實體取得（physical capture）、拿到卡的人 | 不變：可以換掉任何東西。**v2.3 燒 OTP 後才擋換系統** |
| 供應鏈（CI、合併進 main 的東西） | §2.7：表的 12 列與殘餘 R-a、R-b |
| 我們自己的錯 | 佈局與編號單一來源；`release-sign.sh` 重跑全部檢查；下面的負向測試 |

**攻擊面的變化**：更新包能寫進外層的檔名從一類變成固定兩個；不再有逐檔複製；新增兩個讀的輸入（`/boot/BATMAN-BYPASS` 存在與否、`vcgencmd` 的輸出）；v2 的 `mkfs.fat` 與 v1 的 loop 掛載都沒有了。

**權限**：全部以 root 執行，沒有替低權限的一方代做事的介面。`test-invalidate` 只在 bench rom 存在（`rel` 的 gate 拒絕 bench）。

**鑰匙**：§2.5。OTP 的鑰匙不能換、不能撤銷（prior art A.4）寫回 `security-architecture.md` §11 V4。

**失敗方向**：寫入與停用的每個中斷點都落在「不可開」或「可開但不會被選」；事前檢查不過就不動槽；`/boot` 不是掛載點時上鎖；EEPROM 未驗證時不寫槽，但規則 3 仍讓低於下限的舊槽在核心那一層開不起來（不因為開機程式不明而放著它）。唯一往「不動作」的：規則 3 在版本比不出或供電不足時不停用（既有）。

**對應威脅模型的要求**：R77（更新路徑的降版不能低於下限）——規則不變，新格式不提供繞過的路；§2.7 第 10 列與「版本進 git」擋的是發行端的同一件事（舊內容配新版本號）。R115（更新權不等於 root）——更新包能寫的更少。R79（開發用的信任不得被客戶的機器信任）——§2.5 的名單與 #115 的檢查。R39（信任發行者；客戶如何驗證）——來源證明是材料；rootfs 還不可重現。R75（讀不懂的狀態 fail-closed）——`/boot`、`ab-layout`、`eeprom-verified`、`vcgencmd` 讀不到都拒絕。§10-7「發行者可信」的範圍擴大到一次 GitHub run 與 main 上的內容：R-a、R-b，擁有者已接受，寫進威脅模型的更新。R71（擋舊版的另一槽）——就是 §3.2 的規則 3。R80（異常狀態對擁有者可見）——旁路與 EEPROM 未驗證在 bench rom 的 `halow-status` 與 App 的原因碼 29 可見；正式版的旁路只看得到 F5。R116（root 指令列動詞的表）——`test-invalidate` 加進那張表（§12）。L9、T-SE7 不在本單。

**負向測試**（沒有這個改動就會失敗的）：T6（每個中斷點之後槽不可被選；v1 的停用順序要 FAIL）；T9、T10（互拒，三條路）；T13（EEPROM 不在清單）；T15（`bootcfg=-` 要 FAIL）；T-B2、T-B4（空目錄的 `/boot` 要判成 `f5 internal`，只查目錄的版本要 FAIL）；CI gate「改一個位元組 `boot.sig` 就驗不過」「多一個名字就拒絕」「`boot.img` 不是 48 MiB 就拒絕」；`release-sign.sh` 的 12 項（§2.7 表的每一列各一個不符的案例，沒有該檢查的版本要能簽過）；非 root 建立 `/boot/BATMAN-BYPASS` → 失敗；`test-invalidate` 在正式版 rom → 拒絕、對執行中的槽 → 拒絕、在第二階段 ramfs → 拒絕；`boot.img` 多一個檔、cmdline 多 `batman_bypass=1` 或 `init=` → gate 拒絕；簽章日誌的起點被往後挪、不是祖先、日誌不見 → 拒簽；演練期的 S 加真根的背書 → 拒絕；新格式清單沒有 key 8 常數 → 拒簽；`fw_part` 在 p1 的開機磁區清成 0 的映像上仍回 B = 2（今天的版本回 1，E5b）。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖（`lifecycle-states.md` 與公開的對應檔） | 狀態與箭頭不改。S-bypass 的進入條件加標記檔；`f5 internal` 多一個來源（p1 讀不到，出路含「只修 p1」）；T23 的冪等檢查改看檔名，「讀不到 → 不標」多 §3.2 規則 4、5 兩個例外；「兩槽都不可開」的外觀（綠燈恆亮）與出路（重燒）補進死路的說明 |
| `255-sl7-slots.md` | §4.2「停用的做法」改成 §2.2 與 §3.2；§8a 的殘餘那一圈的範圍變小；§12 的量測以 E7 的結果更新；測試 S7-D2 的通過條件（pstore 裡有被停用槽的 panic）對「沒有 `BOOT.IMG`」的槽不再成立，改用 T12 的證據（下一次開機的 DT `partition` 與 cmdline），對「I – B」仍用舊條件（第三輪 A-I8） |
| `254-p3-impl.md` §3.7.1–§3.7.3、`219-protocol.cddl` | 更新包格式；key 8、key 9；`bootinfo` 的 `--` 之後是空的；`release-sign.sh` 的規格換成 §2.7 的表 |
| `254-app-update.md` | reason 5 的觸發多一種；新增原因碼 29 與文字 |
| `storage-architecture.md`、`docs/flashing-and-recovery.md` | 開機分割區的大小、起點與內容；燒卡前讀 EEPROM（`--eeprom`）；兩槽都不可開 → 重燒（改名回來只對手動改名的槽有用）；「只修 p1」的用法 |
| `docs/boards-and-builds.md` §1 | 今天寫「EEPROM 檢查只警告，2025-08-20」→ 改成已驗證清單與 rc 21 |
| `255-threat-model.md` | 邊界不改；F14 加「更新包內可寫進外層的名字固定兩個；cmdline 與開機設定的檢查搬到發行端」；B9 加燒卡工具的「只修 p1」；§3.0 加「v2.0 的開機簽章不被任何機器驗」；資產 A12（「只在 ON 狀態存在」）補一句：開機簽章的開發鑰匙在 OFF 狀態就存在而且公開；R116 的表加 `test-invalidate`；§10-7 加 R-a 到 R-f 與擁有者的決定 |
| 安全架構（security architecture，`security-architecture.md`） | 要改：§3 金鑰表 M3 補「v2.0 的開機開發鑰匙是公開的；它的雜湊在『不得被信任』名單；佈建工具拒絕它」；§11 V4 填答案（不能換、不能撤銷）；§12 Q-F 因此成立，要問擁有者（不在本單）。不變量不改 |
| `sp800-193-crosswalk.md`、`405-prestart-decisions.md` | 提到開機簽章與成果三示範的句子補「v2.0 不強制」、示範加「經 App」；crosswalk 的 4.1.1-7 列（`:52`）把 dm-verity 記在「v2.0 #405」，改成 #109 編進核心、還沒啟用 |
| 階梯圖 | 新增 `405-ladders.mmd`（L0–L7）；既有的 App ↔ 節點階梯不改 |
| #115 的內文 | 清單加：佈建工具拒絕 `dev-boot-key.fpr` 上的值、有量產鑰匙後只准寫釘選的那一把；第三級用的 EEPROM 映像不得用到別台；評估 `BOOT_WATCHDOG_*`；p1 是未簽章的輸入面（`sysupgrade.tgz`、`recovery.bin`、旁路標記）要整個盤點；新的 EEPROM 版本要先跑過實驗才進清單；正式版要不要留維修用的遠端入口；CM4 的 eMMC 上旁路的出路（rpiboot） |

**已更新（2026-12-12，凍結的同一個 PR）**：上表 repo 裡的每一份，以「#405 v3 凍結、程式未寫」的標註寫進去，不改寫現況的敘述。節點狀態圖 `lifecycle-states.md`（在擁有者的私人資料夾、不在 repo）：#255 的 session 確認沒有在改之後，2026-12-12 寫成 v4.10（上表第一列的四點，加修改紀錄）。#115 的內文清單已補在 issue 上。審查紀錄：`405-reviews/`（三輪、各兩位）。

## 13. 測試（追溯表的雛形）

已做（真機，2026-12-12）：E1a、E1b、E1c、E2、E3、E4a、E4-A1b、E4b 暖、E4b 冷、E5a、E5b、E6、E6 復原、E7（100 次暖開機全部落在預設槽，沒有開錯槽、沒有修正）。

T-A3 改名的區塊寫入重播（**已做**，`405-a3-rename-replay.md`）。T-A3b 第三塊 Pi 4 上一個大小 0 的 `BOOT.IMG`：設 tryboot 過去，記節點在哪裡回來或是否卡住。T-A11 第三台上缺 `start4.elf` 的映像。T1 卡片不變式（離線）：分割區的個數、編號、PARTUUID 與今天相同，起點照 `ab-layout`（§2.1）、外層內容、`boot.img` 恰好 48 MiB 與允許清單、GPT 與 cmdline 一致、`rel` 沒簽的包拒絕、EEPROM 不在更新包的清單上或沒給 → 拒絕；「只修 p1」在真機上的案例（§2.8）。T2 新卡第一次開機與 DT 四個值、開機時間的成對量測。T3 重開。T4 寫入後的內容（離線；負對照：舊的逐檔流程對新包 FAIL）。T5 OTA 來回，App 與 sysupgrade 各一次（負對照：`begin_write` 不冪等的版本在 sysupgrade 那一條 FAIL）。T6 每個中斷點（故障注入）、四種改名結果的手工映像、覆寫前後 FAT 區不變、`fw_part` 照位置。T7 真機隨機斷電 50 次（#114 的治具），結束時逐槽檢查恰好一個映像檔名、映像檔的叢集鏈與它們在 FAT 裡的項目不變（標記檔的叢集可以不同，見 §2.2）。T8 `rollback`。T9、T10 互拒。T11 不認識的格式。T12 落到不可開的槽：證據是下一次開機的 DT `partition` 與 cmdline（和實驗的做法相同），讀不到就 FAIL。T13 EEPROM 清單。T14 `halow-status` 的文字（每一種事件行；不得出現「signed / verified boot」；`BATMAN-VERIFIED` 只表示讀回比對過；標記內容只印可列印 ASCII）。T15 `bootinfo` 對 Go 的解析。T-E2b 沒有成立的條件（已做，E8）。T-B1 到 T-B6 旁路。發版工具的測試在它的 PR。

追溯表（每個狀態、轉換、中斷列、契約、安全主張各一列）在設計審過之後、寫程式之前做。

## 14. 要擁有者決定的

沒有待決定的事。已決定的（2026-12-12）：A3 的壞結果照現有結構接受（不改成「目錄只佔一個磁區」，那要改 A 槽的檔名、動多個讀者）；第二級；重燒；六個分割區、編號不變；EEPROM 為前提；旁路用標記檔；接受 R-a、R-b 到 v3.0 前。第三輪之後：R-b 收緊成「同時盜到 GitHub 帳號與簽章電腦」，擁有者知悉這只提高入侵成本（R-d，#514）；p1 讀不到時上鎖，燒卡工具加「只修 p1」。

實作前要擁有者做的事（不是決定）：三個 repo 的 main 加分支保護、連管理員一起約束（R-e）；YubiKey 5C NFC 的 9c 槽與「每次簽章要碰」的實測（`254-p3-impl.md` §9 第 2 點）；產生演練根。

## 15. 第二輪各項的處理

審查 A：M1（新佈局讓 `bf_pi4` 與寫死的編號失效）→ 佈局撤回，§2.1。M2（key 8 與重寫 `config.txt` 衝突）→ 重新格式化撤回，外層 `config.txt` 只在燒卡時寫，§2.3。M3（數 FAT 算編號）→ `fw_part` 改照 `ab-layout`，真機 E5b 佐證，§2.5。M4（p6 不在最後）→ 佈局撤回。M5（外層壞掉時 `invalidate_slot` 先 die）→ §2.2 的規則。m8（`apply` 再跑 `begin_write`）→ §3.1。漏列的假設 → §5（多數已由真機回答）。

審查 B：M1（重新格式化與三個檢查打架）→ 撤回。M2（發行流程）→ §2.7 整節重寫成表，逐項：a 逐欄比對、b 只收 main、c 版本進 git、d 用 40 hex 與本機 clone、e 不還原快取、f 殘餘 R-b 與本機 clone、environment 的評估。M3（p7–p9 的位置）→ 佈局撤回。m1（p1 在 v2.3）→ §2.8、§12。m2（空目錄的 `/boot`）→ §2.8。m3（`vcgencmd` 的契約、規則 3、App 的文字）→ §2.6、§6a、§8。m4（`mkfs.fat` 的目標、`ab-layout` 被蓋過）→ `mkfs.fat` 撤回；`ab-layout` 只從 `/rom` 讀。m5（名單的形式與綁定）→ §2.5。m7（「沒有新增強制」還缺的地方）→ §11、§12。

## 15a. 第三輪各項的處理

審查 A（`review-v3-A.md`）：M1 → §2.2、§6b、§7，測試在 §17。D1 → §3.1、§6a、§8（rc 21 → 原因碼 29，檢查進 `node_checks`）。D2 → §2.2、§3.2、§12。D3 → §7 死路、§12。D4 → §2.8、§4、§14（擁有者同意）。D5 → §6a 五列。D6 → §2.2、§7 的補充表；狀態圖。D7 → §2.6、§10 L7。D8 → §2.2、§5 A3、§13 T-A3。D9 → §2.5、§5 A11。D10 → §0a。D11 → §2.3。D12 → §2.1、§2.2、§4、§13。I1–I8 → §17。
審查 B（`review-v3-B.md`）：m1 → §2.7 第 1、10 列與殘餘表（R-b 收緊、R-d 知悉、R-e 三個 repo、R-f）。m2 → §2.7 演練根。m3 → §2.7 第 11 列。m4 → §2.7、§5 A12–A15。m5 → §6a。m6 → §2.5、§11。m7 → §2.6。m8 → §6a、§6e、§10 L7。m9 → §11、§12、階梯圖。m10 → §6。m11 → §2.2（1、2、3）。m12：1、2 → §2.8；3 → §6d；4 → §11；5 → §2.5；6 → §2.3；7、8 → §17。

## 16. 不在本單

- 程式用分割區名稱而不是編號、dm-verity 雜湊樹的位置、卡的佈局調整：#109 之後、#255 ⑧ 之後另開；到時實驗台再重燒一次。
- 第三級（EEPROM 的 `SIGNED_BOOT=1`）、`BOOT_WATCHDOG_*`、量產鑰匙與 OTP：#115、#514。
- rootfs 可重現：#73（v3.0 發版的前提）。
- 在節點上修 FAT（含「兩個名字指向同一串叢集」）：T6、T7 的數字顯示需要時再開。
- App 首頁或節點頁主動顯示「這台需要維護者處理」（原因碼 29 的持續狀態）：要一條新的讀取路徑；目前只在更新頁與 `halow-status` 看得到（§8）。凍結後由 #255 的 session 在審 App 介面時提出，2026-12-12 補列。

## 17. 實作檢查清單（第三輪的實作細節）

每一項在實作 PR 的檢查清單裡，附測試與負對照；沒有測試的不能延後。

| # | 來源 | 做什麼 | 測試 | 負對照 |
|---|---|---|---|---|
| 1 | A-M1、B-m11.1 | 兩個名字時停用跳過 ① | T6：兩個名字的手工映像 → boot-tidy（另一槽低於下限）與 `test-invalidate` → FAT 區與兩個目錄項逐位元組不變、root 開頭已清、有 B | 不加條件的 ① → FAT 區改變或 `fsck.fat` 報那串叢集是空的 |
| 2 | A-I1、B-m5 | `RAMFS_COPY_DATA` 加 `/rom/usr/share/batman/ab-layout` 與 `eeprom-verified` | T5 的 ssh sysupgrade（真機） | 沒有這一行 → 第二階段 rc 18 |
| 3 | A-I2 | `begin_write` 的冪等只看「沒有 `BOOT.IMG` 而且有 B」 | T5 | 不冪等的版本在 sysupgrade 那一條清掉串流好的 root |
| 4 | A-I3 | 大小不對的映像檔 → rc 21 | T6 的映像 | 沒有這個分支 → 覆寫一個大小不對的檔 |
| 5 | A-I4 | `cmd_arm`、`cmd_bootinfo` 改讀 `CONFIG.TXT`；`slot_is_bad` 在掛載失敗時回「是」；`commit_gates` 的下限檢查 | T8、T15 加「外層掛不起來」「沒有 `distroconfig.txt`」 | 今天的 `arm` 對新格式的槽 → rc 18 |
| 6 | A-I5 | `vcgencmd` 的逾時用背景加 kill（busybox 沒有 `timeout`，`platform-ab.sh:253` 的做法） | 卡住的假 `vcgencmd` 的單元測試；T13 經 sysupgrade 第一階段再跑一次 | 沒有逾時 → 測試卡住 |
| 7 | A-I6 | T7 的判準照 §13 | T7 | — |
| 8 | A-I7 | 引用改正：`slotWriteT` 在 `cmd/batman-provhelper/update.go:24`；root 大小的事前檢查在 `batman-slot:645-647` | 追溯表 | — |
| 9 | A-I8 | S7-D2 的通過條件照 §12 | S7-D2 | 槽沒被停用 → 開得起來 |
| 10 | B-m11.2 | 外層掛不起來時 `invalidate_slot` 與 boot-tidy 都不動作，和 `assert_fw_sane` 一致 | T6：外層掛載失敗一次 → 另一槽不變 | v3 原文的寫法會清 root |
| 11 | B-m11.3 | 清 root 開頭 64 KiB | T6：清過之後 squashfs 與 ext4 都掛不起來 | 只清 4 KiB → ext4 的超級區塊還在（若那個分割區曾是 ext4） |
| 12 | B-m12.7 | `release-build.yml` 與既有的 `build-release.yml`（任何 tag 都觸發、`contents: write`）：拿掉或改名舊的 | 推一個 tag → 沒有 workflow 有寫入權 | 舊的還在 → tag 觸發它 |
| 13 | B-m12.8 | firmware 的 `.gitignore` 只解除那兩個鑰匙檔 | `git check-ignore keys/lab-authorized-keys` 仍成立 | — |
| 14 | A 第二輪 m7 | §8 最後一點列的九個檔逐一查 | 追溯表 | — |
| 15 | E9、E10（真機，2026-12-12） | 「這個槽能不能被選」（`arm`、`rollback`、`tryboot-other`，§2.2）另看 `BOOT.IMG` 的大小恰好 48 MiB：開機程式選到大小不對的 `BOOT.IMG` 會卡住、不會略過。今天的寫入順序已讓它選不到（見 §7 死路的例外），這一條是第二道 | T6 的手工映像：大小 0 的 `BOOT.IMG`、沒有 B、H 完好 → 三個指令都拒絕 | 拿掉大小檢查 → 三個指令都選它 |
