# #405 簽章開機（第二級）：設計 v2（未凍結）

> **2026-12-12 第二輪審查之後：這一版不據以實作，也不送第三輪。** 兩位審查者都是 APPROVE-WITH-CHANGES，還有 6 個 design MAJOR；其中 5 個來自 v2 新增的兩樣東西（九個分割區的佈局、每次寫入先重新格式化）。擁有者 2026-12-12 決定：佈局退回六個分割區、編號不變；拿掉重新格式化；槽的那一半等有機器做完開機程式的實驗（A1、A1b、A3、A12、A14 等）再改一版送審；發行流程那一半先改。第三輪只送一次。下面的內容保留當紀錄。

2026-12-12。v2.0 成果三。前置決定：`405-prestart-decisions.md`。既有做法調查：`405-prior-art.md`。
查證用的 main：Batman `d6e973ca`、firmware `30c5aec`。v1 留在 `405-signed-boot-design-v1-history.md`。

**範圍（擁有者 2026-12-12）**
- 第二級：節點真的從 `boot.img` 開機；寫入保護搬到 `boot.img` 外面；更新包格式跟著改；**不驗章**（Pi 4 不燒 OTP）。第三級（EEPROM 的 `SIGNED_BOOT=1`）等有機器再做，本設計預留、不實作。
- 不做就地轉換：節點換新格式一律重燒卡，新舊更新包互相拒絕。只適用到 v3.0 之前。
- 分割表趁重燒改成 §2.1 的佈局。
- 開機程式（EEPROM）的版本是寫入與停用的前提，不是警告。
- 旁路模式用 p1 上的標記檔進入。

**第二級沒有新增任何強制。** 這份設計建立的是簽章的流水線與卡上的格式；拿到卡的人今天能換掉的東西，之後一樣能換。強制在 v2.3（#115）。凡是提到「簽章」的地方都要照這一句讀。

## 0. 第一輪審查之後改了什麼

兩位審查者都是 APPROVE-WITH-CHANGES，共 12 個 design MAJOR（紀錄：私有工作區的 `405-review/review-v1-A.md`、`review-v1-B.md`，凍結時搬進私有 repo）。

| 審查 | 問題 | v2 的改法 | 在哪 |
|---|---|---|---|
| A-M1 | 停用的順序反了，「可開 + BAD」是沒畫的狀態 | 順序改成先讓槽不可開、最後才寫 BAD；狀態改用三個值的八種組合全部列出；boot-tidy 的「已停用」改看 `boot.img` | §2.2、§3.2、§7 |
| A-M2 | `bootinfo` 的格式沒對上讀者；loop 掛載多餘 | `bootcfg=` 維持原意（更新不換的開機設定）；拿掉 loop 掛載；key 8 列常數，舊節點因此回「需要重燒卡」 | §2.3、§6a |
| A-M3 | 分割區大小與 FAT 的斷電行為沒評估 | 新佈局：槽的開機分割區是槽私有的，每次寫入先重新格式化 | §2.1、§3.1 |
| A-M4、B-M5 | EEPROM 版本成了承重條件卻只是警告 | 變成契約：有擁有者、有下限、低於下限就拒絕寫入與停用 | §2.6 |
| A-M5 | 和開機程式的對話沒有階梯圖；漏了假設 | 補四張階梯圖；假設加 A1b、A12–A14 | §5、§10 |
| A-M6 | 旁路模式失去進入的方法 | 標記檔 | §2.8 |
| A-M7、B-M4 | `boot.img` 的唯一產生者沒定；讀者與受影響的檔漏列 | 指定一支腳本；§8 換成完整清單，沒有測試的列成「缺」 | §2.5、§8 |
| B-M1 | 「簽之前比對雜湊」沒有定義 | 新增「簽章前的檢查」；寫明擋不住的那一種 | §2.7 |
| B-M2 | 「CI 怎麼建 `rel`」整節沒寫 | 新增發行流程與它的生命週期、擁有權 | §2.7、§4、§6 |
| B-M3 | 擋開發鑰匙的檢查自相矛盾、放錯地方 | 改成「不得被信任」的指紋名單，檢查放在鑰匙變成被信任的那一步 | §2.5、§11 |

MINOR 的處理在各節，索引在 §15。

## 0a. Prior art 與採用的結構

採用 Raspberry Pi 官方 A/B 加簽章範例的結構（rpi-image-gen `examples/signed_ota`，`405-prior-art.md` A.2、A.5），v2 比 v1 更貼近它：

- 選槽的 `autoboot.txt` 放在**獨立的第一個 FAT 分割區**，不簽。
- 每個槽有自己的開機分割區（以下叫「外層」），只放 `boot.img`、`boot.sig`、一行 `boot_ramdisk=1` 的 `config.txt`。
- 兩槽的 `boot.img` 逐位元組相同、只簽一次；`boot.img` 裡的 `config.txt` 用 `[boot_partition=N]` 選 cmdline。
- 建置與發行簽章分兩步，簽章步驟只吃建置產物。

**和官方範例不同的地方**

| 不同處 | 原因（具名的需求） |
|---|---|
| 分割區的 GPT 編號不是照官方的順序：p1 選槽、p3 bootB、p7 bootA，p2、p4、p5、p6 維持今天的意義 | 今天有 133 行、約 40 個檔寫死分割區編號，設定（p5）與資料（p6）佔大部分，是 #255 已驗過的程式。開機程式用「第幾個 FAT」編號，不看 GPT 編號，所以這樣排對它沒有差別（A3） |
| 外層另有 `BATMAN-BAD`、`BATMAN-VERIFIED`；p1 另有 `ab.good`、`BATMAN-TRYOTHER`、`BATMAN-BYPASS` | 既有的寫入保護與 SL-7（沿用 #209 與 `255-sl7-slots.md` 的設計）；平台不管寫到一半的槽 |
| 每次寫入先重新格式化槽的外層 | 節點沒有修 FAT 的工具；見 §2.1 |

沒有遇到專利文件（沒有做專利檢索）。

## 0b. 現成平台對照

| 平台 / 標準 | 它怎麼做 | 我們 | 結論 |
|---|---|---|---|
| Raspberry Pi 開機程式 + rpi-image-gen `signed_ota` | 上面四點 | §2.1 | **採用平台功能** |
| Raspberry Pi 開機程式的 `PARTITION_WALK` | 指定的分割區開不了就找下一個 | 槽不可開時靠它離開（A1） | 採用；它是 EEPROM 設定，進契約（§2.6） |
| Raspberry Pi 開機程式的 `BOOT_WATCHDOG_TIMEOUT` / `BOOT_WATCHDOG_PARTITION` | 開機程式階段卡住時由看門狗重置並指定分割區 | 正好對應「A1 不成立時卡在開機程式」那條死路 | **v2.0 不採用，列為第三級要評估的項目**：它是 EEPROM 設定，改它要重刷 EEPROM，和 §2.6 同一個擁有者；沒有機器可驗 |
| Android AVB 2.0 | 公開的 test key 與量產 key 分開；只有成功的槽推進版本 | 開發鑰匙公開；版本下限已在 SL-7 | 沿用做法 |
| Android `sign_target_files_apks` | 建置與發行簽章兩步 | §2.7 | 沿用做法 |
| SLSA Build L2、GitHub artifact attestation | 代管的建置平台簽署來源證明 | §2.7 簽章前用 `gh attestation verify` | 採用平台功能 |
| U-Boot FIT、RAUC / Mender | — | 不適用：Pi 4 的開機路徑是 start4.elf；寫入另一槽驗證後才可開的做法已在既有的 `batman-slot` | 不採用（平台不同）／沿用既有 |
| NIST SP 800-193 | 更新映像由授權者簽章 | 更新章已有；開機章 v2.3 才強制 | 本單補流水線，不宣稱達成 |

來源（全部列在 `405-prior-art.md`）：https://github.com/raspberrypi/rpi-image-gen/blob/master/examples/signed_ota/README.md 、 https://github.com/raspberrypi/documentation/blob/master/documentation/asciidoc/computers/raspberry-pi/eeprom-bootloader.adoc 、 https://android.googlesource.com/platform/external/avb/+/master/README.md 、 https://source.android.com/docs/core/ota/sign_builds 、 https://slsa.dev/spec/v1.0/levels 、 https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-193.pdf 。

使用者決定 2026-12-12：看過調查的結論後選第二級，開機驗證用平台的；同日決定重燒、改分割表、EEPROM 版本為前提、旁路用標記檔。

結論：採用（adopt）平台的 `boot.img` 載入、官方範例的佈局、`PARTITION_WALK`、GitHub 的來源證明；沿用（follow）Android 的鑰匙分工與兩步簽章。**不新增機制。** 由我們自己帶的只有既有的三樣：寫入保護的標記（#209 與 SL-7 的既有設計）、版本下限（`255-threat-model.md` R77；官方明說 `boot.img` 沒有防降版）、更新章（R115、B14）。

## 1. 今天是怎樣

今天槽的外層放散檔，而且執行中會改（查證 `batman-slot`）：

| 外層的檔 | 誰寫 | 新格式 |
|---|---|---|
| `cmdline.txt`（槽的 root 與 `batman_slot=`） | `batman-slot` 每次寫入後重寫（`:708`） | 建置時固定，用 `[boot_partition=N]` 選 |
| `cmdline.txt` 指向不存在的 root + `BATMAN-BAD` | `invalidate_slot`（`:416-421`，先 cmdline 後 BAD） | §2.2 |
| `config.txt`、`distroconfig.txt` | 燒卡時放，更新不換；`92-batman-ramoops-fix` 改後者 | 進 `boot.img`，隨每一版更新 |
| 核心、dtb、overlays、start4/fixup | 逐檔複製、逐檔讀回（`:677-700`） | 一個檔 |

- 沒有 initramfs（核心直接掛 root）。`boot.img` 是整個開機分割區內容的 FAT 映像。
- 兩槽 root 的 PARTUUID 是固定常數（`batman-slot:45-46`）。
- 今天「沒有 cmdline → 核心沒有 root → 回預設槽」靠的是核心的 `CONFIG_PANIC_TIMEOUT=1`（firmware `target/linux/generic/config-6.6:4422`），不是 cmdline 裡的 `panic=10`。
- A 槽的外層（p1）同時放 `autoboot.txt`，而且永遠掛在 `/boot`；`batman-slot` 寫 A 槽時重用這個掛載（`:461`）。

## 2. 設計

### 2.1 卡上的佈局

```
GPT   名稱      大小      內容                                              開機程式的編號（第幾個 FAT）
p1    bootcfg   32 MiB    autoboot.txt  ab.good  [BATMAN-TRYOTHER] [BATMAN-BYPASS]      1
p2    rootA     1536 MiB  squashfs + 可寫層（不變）
p3    bootB     256 MiB   config.txt  boot.img  boot.sig  [BATMAN-BAD] [BATMAN-VERIFIED]  2
p4    rootB     1536 MiB  （不變）
p5    config    512 MiB   （不變）
p6    data      其餘      （不變）
p7    bootA     256 MiB   同 p3                                                           3
p8    vhashA    64 MiB    保留給 dm-verity 的雜湊樹（#109 之後；本單只建分割區，不寫）
p9    vhashB    64 MiB    同上
```

- **p2、p4、p5、p6 的編號與意義不變。** 變的只有 p1 的意義（今天是 bootA）與 bootA 的位置（p7）。直接寫 `mmcblk0p1` 的產品程式有 3 處，其中 2 處讀的是選槽檔，不用改（`platform-ab.sh:314,363`）。
- 開機程式的編號從 A = 1、B = 2 變成 **A = 3、B = 2**。`batman-slot` 的 `fw_part` 本來就是數 FAT 算出來的（`:242-259`），不寫死；`assert_fw_sane` 的「FAT 應該有幾個」從 2 改成 3（`:277`）。`build-ab-image.sh` 把 1 / 2 寫死，要改（§2.5 的單一來源）。
- `/boot` 由 preinit 掛第一個分割區（firmware `target/linux/bcm27xx/base-files/lib/preinit/79_move_config:17-18`），所以 `/boot` 變成 bootcfg，`autoboot.txt` 仍在 `/boot/autoboot.txt`。兩個槽的外層平常都不掛載，只有 `batman-slot` 掛（「寫 A 槽時重用 `/boot`」的特例拿掉）。
- **為什麼槽的外層要獨立**：節點上沒有 `fsck.fat`（firmware `batman-config.lock` 沒選 `dosfstools`）。FAT 寫到一半斷電會留下收不回來的叢集；同目錄改名在斷電下有四種結果（只有舊名、只有新名、兩個名字指向同一串叢集、兩個都不在）。外層是槽私有的之後，**每次寫入的第一步是把它重新格式化**，上一次留下的任何殘局都被清掉，選槽檔所在的 p1 永遠不會被大檔的改寫碰到。這需要在映像與 sysupgrade 的 ramfs 裡加 `mkfs.fat`（`dosfstools`；大小與 config lock 的變動在實作時量）。
- 大小：`boot.img` 固定做成 **64 MiB 的 FAT16**（今天 OpenWrt 的開機分割區就是 64 MiB，內容約 9.8 MB 壓縮後；未壓縮的總量還沒量，T1 會量並檢查剩餘空間）。外層 256 MiB，用 `mkfs.fat -F 32 -s 4` 建（131072 個叢集，明確是 FAT32，避開 2026-11-17 之前「小的 FAT32 被當成 FAT16」那個問題）。外層放得下三份 `boot.img`，寫入時只會同時有一份。ramdisk 的上限 180 MB（prior art A.1）進 CI gate。
- p8、p9：系統分割區裡 squashfs 後面緊接著可寫層（`batman-slot:650`），沒有地方放雜湊樹，所以另留分割區。放在最後，不影響其他編號。
- 這是 Pi 4 實驗台的佈局。v2.3 的 CM4 是新機器、eMMC，佈局在那時依第三級的真機結果定；「程式用分割區名稱而不是編號」的重構列在 §16，不在本單。

`boot.img` 裡面：
```
config.txt          既有內容 + [boot_partition=3] cmdline=cmdline-a.txt  + [boot_partition=2] cmdline=cmdline-b.txt
distroconfig.txt    既有內容，ramoops 與 [pi4] 段在建置時就是最終值
cmdline-a.txt       <CMDLINE_COMMON> root=PARTUUID=<GUID_A> batman_slot=A
cmdline-b.txt       <CMDLINE_COMMON> root=PARTUUID=<GUID_B> batman_slot=B
kernel8.img  *.dtb  overlays/  start4*.elf  fixup4*.dat
```
沒有預設的 `cmdline.txt`，也沒有 OpenWrt 自己放的 `cmdline.txt`、`partuuid.txt`（firmware `target/linux/bcm27xx/image/Makefile:23-37`；由 §2.5 的腳本拿掉）：開機程式給了 2、3 以外的號碼時核心沒有 root → panic → 重開（`CONFIG_PANIC_TIMEOUT=1`）。CI gate 檢查這個核心設定還在。

### 2.2 槽「能不能開」

一個槽的三個值：

| 值 | 意思 | 誰看 |
|---|---|---|
| **I**：外層有 `boot.img` | 開機程式載得起這個槽 | 開機程式 |
| **H**：root 分割區開頭是有效的 squashfs | 核心掛得起 root | 核心 |
| **B**：外層有 `BATMAN-BAD` | 這個槽被標成不可用（內容是原因） | `batman-slot`、helper、`halow-status` |

**可開 ⇔ I 而且 H。** `batman-slot` 判斷「這個槽能不能被選」（`arm`、`rollback`、`tryboot-other`）一律看 **I 而且沒有 B**，不看 cmdline（今天 `arm` 看 cmdline，`:807`；另外兩個只看 B，`:933-938,1062`，所以是變嚴）。

**讓槽不可開（`invalidate_slot`）的順序：① 刪 `boot.img` → ② 清 root 的開頭 → ③ 寫 `BATMAN-BAD`。** 每一步之後 sync 並讀回。
- ① 之後開機程式就載不起這個槽。這是主要的開關。
- ② 是第二層：就算之後 `boot.img` 又出現（有人放回去、或 §9 的中斷組合），核心也掛不到 root。它**不能**防止開機程式卡住；它防的是「標成停用的槽還跑得起來」。
- ③ 最後才寫，所以「有 B」就表示前兩步都做完了。和今天、和凍結的基準一致（`255-sl7-slots.md:273` 先讓槽不可開、後寫標記）。
- **冪等**：boot-tidy 判斷「已停用」改成「沒有 `boot.img`」，不是「有 B」（今天 `:1097`）。①之後、③之前斷電 → 下次開機 boot-tidy 看到沒有 `boot.img` → 補做 ②、③。①之前斷電 → 什麼都沒變，整個重做。

**這個開關靠開機程式的行為**：外層 `config.txt` 寫 `boot_ramdisk=1` 而沒有 `boot.img` 時，開機程式放棄這個槽、walk 到下一個可開的（A1、A1b）。v2 的佈局和官方範例相同（選槽檔獨立、槽對稱），所以條件就是官方範例的條件；但**沒有在我們的機器上驗過**，而且它由每一台的 EEPROM 決定（§2.6）。

**A1 在真機上不成立時**：這個開關不能用。替代的結構是「保留 `boot.img`，只靠 H」（核心 panic 後回來，#133 destructive 2/2 驗過，和 EEPROM 無關），它需要寫入時把 root 的開頭留到最後才寫，是另一個寫入流程。那是設計變更，要回到審查。所以 A1 是凍結的前提。

### 2.3 更新包的新格式

```
SHA256SUMS   metadata   boot.img   boot.sig   root.squashfs
```
- **格式由簽過的 `SHA256SUMS` 決定**：恰好三行，名字是 `boot.img`、`boot.sig`、`root.squashfs`。多一個、少一個、別的名字 → 拒絕。`metadata` 的 `format=2` 不在簽章範圍內（`build-ab-payload.sh:102-104`），只用來給清楚的錯誤訊息，不用來判定。
- 檢查的三個地方：helper 的 worker（`parseSums`）、`batman-slot` 的 precheck、`platform-ab.sh` 的第一階段（今天它只查三個成員名，`:155-158`，舊節點因此要到第二階段才拒絕、多一次重開；新的第一階段就查）。
- 更新清單（`254-p3-impl.md` §3.7.1，`219-protocol.cddl`）：
  - **key 8 不省略，列一個常數**：`sha256("boot_ramdisk=1\n")`，也就是外層 `config.txt` 的雜湊。意思不變：「更新不會換掉的開機設定」。新節點的 `bootinfo` 回同一個值 → 通過，同時確認外層 `config.txt` 沒壞。舊節點的 `bootcfg` 是它自己的 `config.txt` ‖ `distroconfig.txt` → 對不上 → reason 5，App 顯示「這版需要重燒卡，不能經 App 更新」（`app/rust/batman-proto/src/swupd.rs:124`）。這句話正是對的指示。
  - key 7（min_from）照原意用，不拿來擋格式（它跨通道沒有順序，會多擋合法的更新，`release.go:373-374`）。
  - key 9 = `boot.img` 加 `boot.sig` 的大小。
- 互拒（已查證原始碼）：
  - 舊節點收到新包：App 路徑 → `parseSums` 拒絕 `boot.img` 這個名字（`updwork.go:507,634-655`），第一遍掃描、沒碰槽；再加上 key 8 的 reason 5。`batman-slot write` / `apply` / `stage-root` → precheck rc 13（`:606`，沒有 `boot/` 目錄），在 `begin_write` 之前。ssh sysupgrade → 第一階段通過、第二階段拒絕、重開，槽沒被動（`platform-ab.sh:366-368`）。`sysupgrade -F` 與 bench 的 `NO_MAINT` 覆寫都過不了 precheck（它不是第一階段的檢查）。
  - 新節點收到舊包：三個地方都因為名字不是那三個而拒絕。

### 2.4 兩個章的順序

```
CI 建置 ─► boot.img ─► 開機簽章（開發鑰匙，公開）─► boot.sig
                  SHA256SUMS = sha256(boot.img, boot.sig, root.squashfs)
        擁有者的電腦：release-sign.sh 用 K（YubiKey）簽 S，S 的 key 4 = sha256(SHA256SUMS)
```
先開機章，後更新章。更新章涵蓋 `boot.sig`。開機鑰匙與 K 是兩把（`security-architecture.md` §2）。

**兩個章各蓋到什麼**

| 東西 | 開機章（v2.0：開發鑰匙，不被驗） | 更新章（R → K） |
|---|---|---|
| `boot.img` | 簽了，沒有人驗 | 蓋到（經 `SHA256SUMS`） |
| `boot.sig` | — | 蓋到 |
| `root.squashfs` | 沒蓋到（dm-verity 之後才經 cmdline 蓋到） | 蓋到 |
| `metadata` | 沒蓋到 | 沒蓋到（只交叉比對 `board`、`release`、`size`） |
| 外層 `config.txt`、標記、`autoboot.txt` | 沒蓋到（平台的設計） | 沒蓋到；外層 `config.txt` 經 key 8 比對 |
| 卡上的內容（燒卡時） | — | 沒蓋到，見 §2.7 第 6 點 |

防降版：開機章不擋舊版（prior art A.7）。擋舊版的是既有的：清單的 key 6 / key 7、rom 的版本下限、SL-7 規則 3。本設計不新增。v2.3 還缺「重燒舊版卡」（#115、#505）。

### 2.5 `boot.img` 的唯一產生者與開機開發鑰匙

**唯一的產生者：firmware repo 的 `scripts/make-boot-img.sh`。**
- 輸入：OpenWrt 建出來的開機分割區內容（今天 CI 從映像的 p1 掛出來的那一份）、`ab-layout`（下一點）、`SOURCE_DATE_EPOCH`（= firmware 的 `version.date`）。
- 做的事：拿掉 `cmdline.txt`、`partuuid.txt`；把 `config.txt` 換成帶兩段條件的；寫兩個 cmdline 檔；用 `mkfs.fat --invariant -F 16` 做 64 MiB 的映像並放檔（檔案順序與時間固定）；最後叫簽章腳本產生 `boot.sig`。
- 輸出：`boot.img`、`boot.sig`、一行 `boot-key=<指紋>`。
- 呼叫它的：CI（`build-firmware.yml`）與本機的 `build-board.sh`。**其他地方只複製它的產物**：`build-ab-payload.sh`、`build-gpt-ab-card.sh`、`build-ab-image.sh`、firmware 的 `local-ab-tar.sh`、`fast-build.yml`。今天這五個地方各自從不同來源組開機內容，全部改掉。
- **佈局的單一來源**：Batman feed 的 `usr/share/batman/ab-layout`（兩個 PARTUUID、兩個槽的 GPT 編號、開機程式的編號）。`batman-slot`、兩支燒卡腳本、`make-boot-img.sh`（經釘選的 feed commit 取得，和今天取 `build-ab-payload.sh` 的方式相同）都讀它。今天 PARTUUID 常數有三份。CI gate 與 T1 比對卡的 GPT 與 `boot.img` 裡的 cmdline。
- **可重現**：CI 在同一個 commit 上把 `make-boot-img.sh` 跑兩次，`boot.img` 與 `boot.sig` 的雜湊必須相同（gate）。這只證明這一步可重現；`root.squashfs` 不可重現（#73）。

**開機開發鑰匙**
- RSA-2048，公開放在 firmware repo（決定 1c），檔名與檔頭寫明「任何人都能簽，不是信任的依據」。放進去之前先確認 GitHub 的秘密掃描不會擋下推送或對這個 fork 發警示（它被停過兩次）；會的話改放 Batman repo 並記下結果。
- 簽章是一支可抽換的腳本（輸入 `boot.img`，輸出 `boot.sig`），用 `rpi-eeprom-digest`（prior art A.1、D）。
- **「不得被信任」名單**：開發公鑰的指紋釘在 Batman repo 的 `scripts/dev-boot-key.fpr`。它被信任的實際途徑只有一種：公鑰（的雜湊）被寫進某台機器的 OTP 或 EEPROM。所以真正的檢查在那一步：**#115 的 OTP / EEPROM 佈建工具拒絕寫入名單上的指紋**。本單不做佈建；這一條寫進 #115 的檢查清單與 `security-architecture.md` §3 M3（§12）。
- `release-sign.sh` 對 `boot-key`：v2.0 允許開發鑰匙並在簽章紀錄裡寫明 `boot-key=dev`；從第一個量產鑰匙存在的版本起（v2.3），`rel` 加開發鑰匙簽的 `boot.sig` → 拒簽。這個切換是 `release-sign.sh` 的一個參數檔，不是 CI 的 gate（v1 寫成 CI gate 是錯的：v2.0 的 `rel` 必然是開發鑰匙簽的）。
- 現在（v2.0）沒有任何東西信任它，前提是兩台 bench 機器的 OTP 與 EEPROM 沒有設過：A15。

**CI gate（名稱都帶「format」而不是「secure」，避免被讀成保護）**：`boot.sig` 用公開的開發公鑰驗得過 `boot.img`，改一個位元組就驗不過；`boot.img` 裡有兩個 cmdline 檔、沒有 `cmdline.txt` 與 `partuuid.txt`、`config.txt` 有兩段條件且號碼等於 `ab-layout`、`distroconfig.txt` 的 `[pi4]` 段是最終值；大小不超過上限；可重現；`CONFIG_PANIC_TIMEOUT=1`。**同一組檢查 `release-sign.sh` 在擁有者的電腦上重跑**（§2.7）。

### 2.6 開機程式（EEPROM）的契約

EEPROM 在板子上、不在卡上：重燒卡不更新它，A/B 也不更新它（#133）。新的開關讓「槽不可開」這個例行狀態（每次寫入的幾分鐘、每個被規則 3 停用的槽、每次寫入失敗）靠它離開。

- **下限：候選 2026-11-17**（官方 release notes：2026-02-23 找不到 `boot.img` 時才會 walk；2026-10-30 修了一個較早版本在 2711 上過不了 `boot.img` 檢查的問題，是哪一版沒有寫；2026-11-17 `boot.img` 掛載後失敗才繼續 walk、小的 FAT32 不再被誤判、walk 的起點規則改了）。實驗台是 2026-09-23（#133 的舊紀錄），在下限之下。確切的下限以真機在該版本上驗過 A1、A1b、A12 的結果為準。
- **設定**：`PARTITION_WALK` 不得為 0；沒有 `SIGNED_BOOT`（第二級）。
- **擁有者**：燒卡與出廠流程（v2.0：擁有者在實驗台用官方的更新方式刷；v2.3：#115 的佈建）。更新包不帶 EEPROM。
- **讀它的**：`batman-slot`（`vcgencmd bootloader_version`、`vcgencmd bootloader_config`）。
- **低於下限、讀不到、或 `PARTITION_WALK=0`**（擁有者 2026-12-12：硬條件）→ `batman-slot` 拒絕寫槽與停用槽（rc 18），不改任何東西；`halow-status` 顯示「開機程式版本不符，需更新」；App 經既有的原因碼看到更新被拒。檢查落在第一階段與 `node_checks`（sysupgrade 第二階段的 ramfs 沒有 `vcgencmd`，沿用第一階段記下的結果，和 OTA 閘門的做法相同，`batman-slot` 的 `OTAGATE`）。今天的 `eeprom_floor_warn`（`:168-176`，只警告、門檻 2025-08-20）換成這個。
- 新卡第一次開機遇到舊 EEPROM：節點照常開機、照常運作（開機不靠新的開關），只是不能更新、規則 3 不停用舊槽，直到 EEPROM 更新。
- **之後被刷回舊版**（復原卡）：已經是「不可開」的槽被開到時可能卡在開機程式。這是殘餘，寫明；`BOOT_WATCHDOG_*` 是可能的對策（§0b）。
- SL-7 的量測（落到第 1 分割區的比例、約 68 秒）是在 2026-09-23 上做的，換 EEPROM 與佈局後要重量並寫回基準（A14）。

### 2.7 發行流程：怎麼建 `rel`、簽章前驗什麼

**怎麼建**
- `rel` 只由一個入口建：firmware 的 workflow `release-build.yml`，`workflow_dispatch`，輸入版本與 build 號。它不在 PR 上跑。workflow 裡的 action 全部釘 commit SHA（今天 `build-firmware.yml` 用 tag）。
- 通道與 build 號：今天寫死在 `batman-release.env`（`BATMAN_CHANNEL=wsl`，一個計數器）。`rel` 的建置由 workflow 的輸入覆寫通道為 `rel`、build 號另計（`254-p3-impl.md` §3.7.1：各通道各自數）；`stamp-batman-build.sh` 已拒絕 `rel` 加 bench。
- 根的公鑰：`rel` 的 stamp 要 firmware 樹裡有 `keys/release-root.pub` 與 `keys/release-min-serial`（`stamp-batman-build.sh:84-86`），gate 要 Batman repo 的 `scripts/release-root.fpr`。演練根產生後，這三個檔各經一個 PR 進 repo（公開的值；指紋另釘在 App repo，`254-p3-impl.md` §3.7.2）。
- CI 的 job summary 印出 `boot.img`、`boot.sig`、`root.squashfs`、更新包各一行 sha256，並對它們產生 GitHub 的 artifact attestation。

**簽章前的檢查（`release-sign.sh`，在擁有者的電腦上）**
1. **哪一次 run 算數**：repo = `winson3QQ/firmware`、workflow = `release-build.yml`、事件 = `workflow_dispatch`、ref = `refs/heads/main` 或由它打的 tag、`head_sha` 在 main 的歷史上。PR 的 run、別的 ref、別的 workflow 一律不收。
2. `gh attestation verify` 驗下載的每個檔對得上那一次 run 的來源證明。
3. 重算三個檔的 sha256，比對 `SHA256SUMS` 與 job summary。
4. 在要簽的那一份上**重跑全部內容檢查**：既有的 stamp、鑰匙 gate、prov-test gate（`254-p3-impl.md` §3.7.2）；加上 §2.5 的 `boot.img` 結構檢查與 `boot.sig` 驗證。
5. rootfs 裡 stamp 的 feed 與 firmware commit（`BATMAN_VERSION` 的 `+<feed7>.fw<fw7>`）等於預期的 pin。
6. 通過後才用 K 簽。簽過的那一份、四個雜湊、run id、commit、`boot-key` 記進私有 repo 的 release。CI 的產物只留 5 天（`build-firmware.yml:328`）；過期後重建的不是同一份（rootfs 不可重現），要整個重驗才能簽。
7. **燒卡用的內容**：燒卡工具的輸入是「簽過的更新包加它的簽章」，先驗 S 再寫卡。卡上的 `boot.img`、`boot.sig`、`root.squashfs` 因此就是發行的那一份，不是另一次建置的產物。

**這些檢查擋不住的（擁有者 2026-12-12 接受，條件見 §14）**：一次被動過手腳的 CI run（被換掉的 action、runner 上的套件、被改過的 workflow）產出的 rootfs 與它的紀錄、來源證明是同一個來源，上面每一步都會過，K 會簽下它。來源證明只證明「這是那一次 run 的產物」。要擋住它需要第二個環境重算出相同的 rootfs，也就是可重現的建置（#73，還沒做）。v2.0 的情況：演練根、沒有現場節點。寫進 `255-threat-model.md` §10-7。

**Actions 被停用時**：出不了版，直到重新啟用。v2.0 不設本機建置的替代路徑（那條路的產物沒有來源證明，等於回到決定二之前）。#534 會在一天內發現停擺。

**演練根的生命週期**：產生（離線，照 R 的程序，擁有者在場）→ 公鑰與指紋進三個 repo → `rel` 映像信任它 → **作廢**（v3.0 前）：三個 repo 換成真的 R；信任演練根的節點（只會是 bench）走過渡版或重燒（`254-p3-impl.md` §3.7.2 的「DEV → PROD 的出口」）。把非 T 的根實際裝上 47ee、6c89 排在 #255 ⑧ 與 tag 之後（和 #255 的 session 講定）。

### 2.8 旁路模式（S-bypass）

現況：旁路是基準狀態圖的正式狀態（`lifecycle-states.md` §4 S-bypass、§3 `f5 bypass`）：不讀也不寫 R、上鎖、mesh 不起；production rom 什麼都不開，bench rom 的 dropbear 只收 lab 公鑰。進入靠核心開機參數 `batman_bypass=1`，今天由有 root 或拿到卡的人改外層的 `cmdline.txt`。**讀它的產品程式只有一處**：helper 的 `cmdlineBypass()`（`cmd/batman-provhelper/converge.go:279-283`；converge 在讀 R 之前呼叫，`converge/converge.go:200-203`）。新格式下 cmdline 在 `boot.img` 裡，這條路沒有了。

設計（擁有者 2026-12-12：標記檔）：旁路的條件改成兩者之一——① 開機參數有 `batman_bypass=1`（保留）；② `/boot/BATMAN-BYPASS` 存在。
- `/boot` 是 p1（bootcfg），preinit 就掛好，converge 是 `START=11`（`init.d/batconverge:10`）。`BATMAN-TRYOTHER` 今天就在同一處、同樣讀法。
- 存在即生效；內容一行給人看，最多讀 120 bytes，不解析。**產品裡沒有任何指令建立或刪除它**；由 bench 工具、DV、或拿著卡的人放與拿掉。
- **讀不到 `/boot`**（沒掛、不是目錄、`stat` 回「不存在」以外的錯）→ 不當成沒有旁路，也不當成旁路，回既有的 `f5 internal`（上鎖；joinwatch 照既有規則重開一次，有上限）。理由：旗標的用途是「不要動 R」，讀不到就不該動；當成旁路會讓一次掛載失敗變成要人到場的狀態。
- 寫入（§3.1）只重新格式化槽自己的外層，不碰 p1，所以標記跨更新保留。
- 出路：production rom 上節點自己出不去，只有拿卡出來刪標記（今天是把 cmdline 改回去）。
- v2.3：p1 依平台的設計不簽章，位置與行為不用改；那時開機參數那條路等於關閉，標記是唯一的進入方式。

### 2.9 不做的

- 不在節點上驗 `boot.sig` 的 RSA（第二級）。
- 不做 dm-verity；位置已留（根雜湊在兩個 cmdline 檔，雜湊樹在 p8 / p9）。核心選項在 #109（firmware#47）。
- 不支援新舊格式的槽混用；新 `batman-slot` 遇到外層 `config.txt` 不是那一行的槽 → 視為不認識：`bootinfo` 的 `bootcfg` 對不上 key 8，不設旗標、不退回到它。
- 不動 Pi 3 的路（已不在支援名單）；`format` 新的更新包在 pi3 佈局上拒絕。
- 不做「程式用分割區名稱」的重構（§16）。

## 3. 流程

### 3.1 寫入一個槽（`stage-root` / `apply` / `write`）

目標槽 T 不是執行中的槽（既有的 precheck）。**在碰任何東西之前**的檢查：EEPROM 契約（§2.6）；更新包恰好三個名字；`boot.img` 的大小 ≤ 64 MiB 而且外層格式化後放得下（今天 root 有同樣的事前檢查，`:649-651`）；外層分割區的大小符合 `ab-layout`。任何一項不過 → rc 13 / 18，槽沒有被動。

| # | 步驟 | 之後槽的值（I H B） |
|---|---|---|
| 1 | 清 tryboot 旗標並讀回 | 原樣 |
| 2 | `invalidate_slot`：刪 `boot.img` → 清 root 開頭 → 寫 `BATMAN-BAD`（寫入中） | – – B |
| 3 | 卸載外層 → `mkfs.fat -F 32 -s 4` 重新格式化 → 掛上 → 寫 `config.txt`（一行）→ 寫 `BATMAN-BAD` → sync → 讀回兩個檔 | – – B |
| 4 | 寫 `root.squashfs`（dd 或串流） | – H B |
| 5 | 外層寫 `BOOTNEW.SIG`、`BOOTNEW.IMG`（8.3 檔名）；sync；清快取 | – H B |
| 6 | 不經快取讀回三樣，比對 `SHA256SUMS` | – H B |
| 7 | 不符 → `invalidate_slot`（原因：驗證失敗）、清旗標、rc 13 | – – B |
| 8 | 相符 → `BOOTNEW.SIG` 改名成 `boot.sig`；sync | – H B |
| 9 | **`BOOTNEW.IMG` 改名成 `boot.img`；sync；讀回確認在** | I H B |
| 10 | 刪 `BATMAN-BAD`；sync；確認不在 | I H – |
| 11 | 寫 `BATMAN-VERIFIED` = `<sha256(SHA256SUMS)> <boot_id>` | I H –（已記錄） |

- 第 9 步是唯一讓槽變成可開的一步，在它之前三樣都讀回驗過；`boot.sig` 先就位（第三級打開驗章後不會有「有 img 沒 sig」的可開槽）。
- 第 3 步的重新格式化清掉上一次留下的任何 FAT 殘局（收不回的叢集、兩個名字、半個檔）。格式化到一半斷電 → 外層不是有效的 FAT → 開機程式掛不起來、略過（A1 的同一類）；下一次寫入從第 2 步重來，`invalidate_slot` 在「外層掛不起來」時跳過 ①、③ 的檔案動作直接做 ②，然後第 3 步重新格式化。
- 第 9 步的改名在斷電下的四種結果：只有舊名（– H B，沒有 `boot.img`）；只有新名（I H B）；兩個名字（I H B，內容相同且已驗過；下一次寫入會重新格式化）；兩個都不在（– H B）。四種都在 §9 的表裡。

### 3.2 停用另一槽（SL-7 規則 3）

`boot-tidy` 的判斷改成：
1. 另一槽沒有 `boot.img`（或外層掛不起來）→ 補做 `invalidate_slot` 的 ②、③（冪等），結束。
2. 另一槽有 `boot.img` → 照今天的規則讀它的版本與這一槽的下限比（`:1098-1101`）；明確低於 → EEPROM 契約過了才 `invalidate_slot`（原因：低於下限）；比不出、讀不到、供電不足 → 這次不做（不變）。

### 3.3 設旗標、認定、退回、試另一槽

邏輯不變。「這個槽能不能被選」改看 I 而且沒有 B。`autoboot.txt` 的寫法不變，只是它現在在獨立的 p1。`assert_fw_sane` 的 FAT 數改成 3。

## 4. 生命週期

**節點**

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 燒新卡、第一次開機 | 六個分割區，外層放散檔 | §2.1 的九個分割區；燒卡工具先驗更新章再寫（§2.7） | T1 卡片不變式（離線，loop）；T2 真機：兩槽各開一次，記 `/proc/cmdline` 與 DT 的四個值 |
| 一般開機 | 開機程式讀 p1 的散檔 | 讀 p1 的 `autoboot.txt` → 槽外層的 `config.txt` → `boot.img` → 依 `boot_partition` 選 cmdline | T2 |
| 正常關機、重開 | `batman-reboot` 指定分割區重開 | 不變（號碼由 `fw_part` 算） | T3 重開 20 次 |
| 更新（新 → 新） | §1 | §3.1 | T4 離線；T5 真機，App 與 ssh sysupgrade 各一次（bench 的 `-wsl` 映像沒有根，只能走 sysupgrade） |
| 更新中斷電 | 槽留在「cmdline 指向不存在的 root + BAD」 | §9 的每一列 | T6 每個中斷點（離線，故障注入）；T7 真機隨機斷電 50 次，統計落在第 3、5、8、9 步的次數 |
| 試用失敗退回、`rollback` | 一次性旗標；SL-7 規則 1 | 不變；另一槽要 I 且沒有 B | T5、T8 |
| 升級：舊格式 → 新格式 | — | 拒絕，三條路（§2.3） | T9 負對照：舊版 `batman-slot` 與舊版 Go worker 對新包；ssh 路徑記那一次多的重開 |
| 降版到沒有這個改動的版本：新 → 舊格式 | — | 拒絕 | T10 |
| 同一張卡新舊槽混用 | — | 不會發生；遇到就視為不認識 | T11 |
| 當機、當機迴圈 | `CONFIG_PANIC_TIMEOUT=1` 重開；已認定的槽當機迴圈是既有殘餘（#401、#402） | 不變 | 不在本單 |
| 斷電 | 所有值都持久 | 不變 | T7 |
| 開錯槽（開機程式沒照 `autoboot.txt`） | 落到第 1 分割區 = A 槽；`95-batman-storage` 修正重開，上限 2 次 | 第 1 分割區是 bootcfg，沒有可開的東西：開機程式接著做什麼是 A1b、A14。落到真的槽時的修正不變 | T12 |
| EEPROM 低於下限、`PARTITION_WALK=0` | 只警告 | 節點照常開機與運作；不能更新、不停用舊槽（§2.6） | T13 負對照：把下限設成高於實機 → 拒絕，槽沒被動 |
| EEPROM 被刷回舊版 | — | 殘餘（§2.6） | 第三級 |
| 每個依賴的元件重啟（restart of each dependency）：helper 在寫入中途重啟 | 孤兒 `batman-slot` 持鎖寫完或被殺；新 helper 遇 rc 14，60 秒後重讀 | 不變；留下的組合在 §9 | T6、L1 |
| provd 重啟 | 不持有槽的狀態 | 不變 | 既有 |
| 依賴的元件在跑但不回應：`batman-slot` 卡住 | helper 逾時回失敗；鎖還被佔 | 不變；App 看到既有的「節點忙碌」，直到那個行程結束或重開 | 既有 |
| 支援的平台 | Pi 4 | 只有 Pi 4（bcm2711）；CM4 同一顆 SoC，佈局在 v2.3 另定 | — |

**發行流程**

| 路徑 | 之後 | 測試 |
|---|---|---|
| 第一次建 `rel` | 演練根的三個檔進 repo 之後才建得出來；在那之前 `rel` 的 stamp 失敗（既有） | `release-sign.sh` 的測試（發版工具那一批，缺） |
| `wsl` 與 `rel` 之間切換 | build 號各自數；`rel` 由 workflow 輸入決定 | stamp 的既有測試加一個案例 |
| 產物過期（5 天） | 不能簽；重建後整個重驗 | `release-sign.sh`：過期或抓不到 → 拒簽 |
| Actions 被停用 | 出不了版；#534 一天內變紅 | #534 既有的測試 |
| 演練根作廢 | §2.7 | 換根的演練（發版工具那一批） |
| 開機開發鑰匙換成量產鑰匙（v2.3） | `release-sign.sh` 的參數檔切換；佈建工具拒絕名單上的指紋 | #115 |

## 5. 假設與證據

| # | 假設 | 證據 | 狀態 |
|---|---|---|---|
| A1 | 槽的外層 `config.txt` 寫 `boot_ramdisk=1` 而沒有 `boot.img`（或外層不是有效的 FAT）時，開機程式放棄這個槽並 walk；一般開機、tryboot 都是 | release notes 2026-02-23、2026-11-17 | ❓ 真機，在下限版本上 |
| A1b | walk 時開機程式認得**新格式的另一槽**是可開的（外層沒有 `start4.elf`，只有 `config.txt` 加 `boot.img`）；第 1 分割區（bootcfg）有 `autoboot.txt` 但沒有可開的東西時的行為 | 官方文件對 Pi 4 的判準寫的是「contains `start4.elf`」，同一句有條件「does not have a valid `autoboot.txt`」（`eeprom-bootloader.adoc`）；官方範例是同樣的佈局 | ❓ 真機 |
| A2 | 沒燒 OTP、沒設 `SIGNED_BOOT` 的 Pi 4 從 `boot.img` 開機，不驗 RSA。`boot.sig` 裡的 sha256 那一行會不會被檢查，文件沒寫 | prior art A.2（兩個官方來源，只確認 RSA） | 文件有；真機 |
| A3 | `[boot_partition=N]` 配 `cmdline=` 可用；N 是「第幾個 FAT」：bootcfg = 1、bootB = 2、bootA = 3 | prior art A.5；今天的號碼由 `fw_part` 數出來（`:242-259`） | 文件有；真機 |
| A4 | tryboot 配 `tryboot_a_b=1` 在 `boot_ramdisk=1` 時照常切分割區 | prior art A.5 | 文件有；真機 |
| A5 | 選定的 EEPROM 版本支援以上全部 | §2.6 | 真機 |
| A6 | ~~FAT 改名只會是舊名或新名~~ 不成立（四種結果）。v2 不靠它：四種都安全（§3.1、§9），殘局由下一次的重新格式化清掉 | — | 設計保證；T6 用手工做的四種 FAT 驗 |
| A7 | `start4.elf` 夠新、支援 ramdisk | 開機程式自己檢查 | 真機 |
| A8 | 64 MiB 的 `boot.img` 開機多花的時間可接受 | 驗章時約每 9 MB 多 3.5 秒；不驗章沒有數字 | ❓ T2 量 |
| A9 | 外層 256 MiB 放得下；`boot.img` 的內容放得進 64 MiB | 今天的開機分割區就是 64 MiB | T1 量未壓縮總量並檢查 |
| A10 | 舊節點拒絕新更新包 | `updwork.go:507,634-655`；`batman-slot:599-609`；`platform-ab.sh:366-368` | 已查證；T9 |
| A12 | 從 `boot.img` 開機時 `/proc/device-tree/chosen/bootloader/` 的 `partition`、`tryboot`、`rsts`、`boot-mode` 意義和今天相同。`assert_fw_sane` 對不認得的值是**跳過檢查**（`:283`），所以值的意義一變，開錯槽的保護會安靜失效 | 文件只說一般情況下 `partition` 是實際開機的分割區 | ❓ T2 記四個值並比對；`assert_fw_sane` 改成「不是 2 或 3 → 拒絕」（v2 的佈局下合法的值只有這兩個） |
| A13 | 沒有 cmdline 時靠 `CONFIG_PANIC_TIMEOUT=1` 重開 | firmware `target/linux/generic/config-6.6:4422` | 已查證；CI gate |
| A14 | 選定的 EEPROM 上，重開時誤跑到第 1 分割區的比例，以及那時（第 1 分割區是 bootcfg）開機程式接著做什麼 | SL-7 在 2026-09-23 上量的數字不能沿用 | ❓ 真機重量，寫回 `255-sl7-slots.md` |
| A15 | 兩台 bench 機器的 OTP 客戶鑰匙列（row 47–54）是空的、EEPROM 沒有 `SIGNED_BOOT` | — | ❓ 真機讀出原始值當基準 |
| A16 | `mkfs.fat` 放得進映像與 sysupgrade 的 ramfs；`/boot` 在 converge 之前已掛好而且掛的是 p1 | `79_move_config:17-18`；`batconverge:10` | 原始碼有；真機確認 |

A1、A1b、A2–A5、A7、A8、A12、A14–A16 要一台可以重燒、可以刷 EEPROM 的 Pi 4。**在它們驗過之前，本設計不能凍結。** A1 或 A1b 不成立 → §2.2 的替代結構，回到審查。

## 6. 擁有權

| 資源 | 唯一的寫入者 | 讀的人 |
|---|---|---|
| 槽外層的檔案系統本身、`config.txt`、`boot.img`、`boot.sig`、兩個 `BOOTNEW.*`、`BATMAN-BAD`、`BATMAN-VERIFIED` | `batman-slot`（持槽鎖）；燒卡時是燒卡工具 | 開機程式；`batman-slot` |
| root 分割區 | `batman-slot` / sysupgrade 第二階段（不變） | 核心 |
| `boot.img` 的內容 | `make-boot-img.sh`（§2.5） | 開機程式、start4.elf、核心 |
| `boot.sig` | 簽章腳本 | 第二級：只被比對雜湊；第三級：開機程式 |
| p1 的 `autoboot.txt`、`ab.good`、`BATMAN-TRYOTHER` | `batman-slot`（不變） | 開機程式、`halow-status`、`95-batman-storage` |
| p1 的 `BATMAN-BYPASS` | 產品裡沒有寫入者；bench 工具、DV、拿卡的人 | helper、`halow-status` |
| `ab-layout`（PARTUUID、編號） | Batman repo | `batman-slot`、燒卡工具、`make-boot-img.sh`、CI gate |
| EEPROM 的版本與設定 | 燒卡與出廠流程（v2.0：擁有者在實驗台） | `batman-slot` |
| 開機開發鑰匙；`scripts/dev-boot-key.fpr` | firmware repo／Batman repo，經 PR | CI 的簽章腳本；`release-sign.sh`；#115 的佈建工具 |
| `batman-release.env` 的通道與 build 號 | firmware repo，經 PR；`rel` 由 `release-build.yml` 的輸入覆寫 | stamp |
| `keys/release-root.pub`、`keys/release-min-serial`、`scripts/release-root.fpr` | 擁有者（產生演練根後），經 PR | stamp、gate、`release-sign.sh`、App |
| 簽過的發行物與它的紀錄 | `release-sign.sh` → 私有 repo 的 release | 燒卡工具、擁有者 |

**不再寫外層的人**：`92-batman-ramoops-fix` 與 `deploy/provisioning/fix-ramoops-dtbo.sh`（改 `distroconfig.txt` 與 overlay）。前者從映像拿掉，後者改成只對舊格式的卡有效並說明。`ab-selftest --destructive` 與 DV 今天直接改另一槽的外層來做壞槽（開關的第二個寫入者）：改成經 `batman-slot` 的動詞（新增一個只在 bench rom 有的 `test-invalidate`），不直接碰外層。

## 6a. 契約

| 介面 | 寫 / 讀 | 格式與有效期 | 缺、舊、壞 | 誰寫得到 |
|---|---|---|---|---|
| 外層有沒有 `boot.img` | `batman-slot` / 開機程式；`batman-slot` 自己 | 存在即有效；叫這個名字的檔一定讀回驗過 | 不在、或外層不是有效的 FAT → 開機程式略過（A1）；`batman-slot` 各指令拒絕 | root |
| root 的開頭 | `batman-slot` / 核心；`batman-slot`（讀另一槽的版本） | squashfs 的魔數 | 不是 squashfs → 核心掛不到 → 重開；`batman-slot` 讀不到版本 → 規則 1 拒絕、規則 3 不動作（既有） | root |
| `BATMAN-BAD` | `batman-slot` / `batman-slot`、helper（經 `bootinfo`）、`halow-status` | 存在即有效，內容是原因 | 外層掛不起來 → 當成有（`bad=1`） | root |
| 外層的 `config.txt` | `batman-slot`（每次寫入的第 3 步）、燒卡工具 / 開機程式；`bootinfo`（算 `bootcfg`） | 恰好 `boot_ramdisk=1\n` | 不是這個內容 → `bootcfg` 對不上 key 8 → `update.check` 回 reason 5；`precheck-node` 也查，寫入前就拒絕 | root |
| `boot.sig` | 簽章腳本 / 第二級無人讀內容 | `rpi-eeprom-digest` 的格式 | 第二級：不影響開機（A2）；雜湊不符 → rc 13 | root |
| `boot.img` 裡的 `config.txt`、兩個 cmdline、`distroconfig.txt` | `make-boot-img.sh` / start4.elf、核心 | 建置時固定；CI gate 與 `release-sign.sh` 檢查 | 開機程式給了 2、3 以外的號碼 → 沒有 root → 重開 | 建置 |
| `batman-slot bootinfo` 的 stdout | `batman-slot` / helper 的 `parseBootinfo`（`node/update.go:100-120`）；DV 的三支腳本（`prov-update-254.sh`、`prov-p9-254.sh`、`fw-boot-254.sh`） | 欄位名與格式**不變**：`verified=`、`bad=`、`bootcfg=<64 hex>`、`--`。`bootcfg` = `sha256(外層 config.txt)`，任何狀態都印得出來；外層掛不起來時印 64 個 0。`--` 之後**不再印 `distroconfig.txt`**（空） | 缺欄 → helper 當成讀不到（既有） | — |
| helper 的 `BootConfigSectionsOK`（`updwork.go:969-983`） | — | 新格式下的定義：只看執行中韌體的 `coreFreqMinOK()`（`cmd/batman-provhelper/update.go:186-192`）；`[pi4]` 段由 CI gate 保證。另一槽不可開時不影響它 | — | — |
| 更新包的 `SHA256SUMS` | `build-ab-payload.sh` / worker、`batman-slot`、`platform-ab.sh` | 恰好三行 | 其他 → 拒絕 | 持有 K 的人（簽過） |
| 更新包的 `metadata` 的 `format=` | `build-ab-payload.sh` / 三個檢查點 | 只用於訊息 | 不用來判定 | 任何能改包的人（沒簽） |
| 更新清單 key 7、8、9 | `signrel.py`、`release-sign.sh` / `release.Decide`、`update.check` | §2.3 | key 8 對不上 → reason 5；key 9 與實際不符 → 既有的拒絕 | 持有 K 的人 |
| `/boot/BATMAN-BYPASS` | §2.8 | 存在即有效 | `/boot` 讀不到 → `f5 internal` | root、拿卡的人 |
| EEPROM 版本與設定 | §2.6 | — | 低於下限、讀不到 → 拒絕寫入與停用 | 有 root 的人、拿復原卡的人 |
| `ab-layout` | Batman repo / 四個讀者 | 一行一個值 | 缺或格式錯 → 每個讀者都拒絕（不退回寫死的值） | repo |
| CI 產物與來源證明 | `release-build.yml` / `release-sign.sh` | §2.7 | 過期、對不上、來自別的 run → 拒簽 | 能合併 firmware PR 的人 |

**每個讀者的測試**（沒有的寫成「缺」）

| 讀者 | 測試 | 狀態 |
|---|---|---|
| 開機程式 | T2、T12 | 真機，缺（等機器） |
| `batman-slot` 各指令 | T4、T6、T8、T11、T13；既有的 `tests/prov-p1/*`、`tests/sl7/*` 改寫 | 缺，本單的實作 PR |
| `parseBootinfo` | T15：真的 `batman-slot` 在每一種槽況下的輸出餵給 Go 的解析；負對照：v1 的 `bootcfg=-` 要 FAIL | 缺，同上 |
| `BootConfigSectionsOK` | Go 單元：另一槽不可開時仍照執行中的韌體回答 | 缺，同上 |
| `platform-ab.sh` 第一、二階段 | 既有的 `tests/prov-p1/batman-slot-stage-root.sh` 改寫，加新舊格式各一 | 缺，同上 |
| `release.Decide` / `update.check` | 既有的 `release` 單元加 key 8 常數、key 9 新意思 | 缺，同上 |
| App（reason 5 的文字） | 既有的 App 測試；本單不改 App | 已有（文字不變） |
| `release-sign.sh` | 它還不存在 | **缺**：發版工具的 PR（#405 的第二個實作 PR） |
| #115 的佈建工具（讀 `dev-boot-key.fpr`） | 餵開發公鑰 → 拒絕 | **缺**：#115 |
| helper 的 `bypassAsked()`、`halow-status` | T-B1 到 T-B6 | 缺，本單的實作 PR（改的是 #255 的檔，先給它看） |
| 燒卡工具（讀簽過的更新包） | T1 加「沒簽的包 → 拒絕」 | 缺，同上 |

## 6b. 指令 × 欄位

| 指令 | 外層 FS | `boot.img` | `boot.sig` | BAD | VERIFIED | root | `autoboot.txt` | tryboot | `BATMAN-BYPASS` |
|---|---|---|---|---|---|---|---|---|---|
| `stage-root` / `apply` / `write` | 重新格式化 | 刪 → 寫暫名 → 改名 | 同左 | 寫 → 清 | 清 → 寫 | 清開頭 → 寫 | 不寫 | 清（`apply` 最後設） | 不碰 |
| `invalidate_slot`（驗證失敗、規則 3、bench 的 `test-invalidate`） | 不格式化 | 刪 | 不碰 | 寫（最後） | 不碰 | 清開頭 | 不寫 | 不碰 | 不碰 |
| `arm` | — | 讀 | — | 讀 | 讀（要是這次開機） | — | 讀 | 設 | — |
| `commit`、`rollback`、`tryboot-other` | — | 讀 | — | 讀 | — | 讀版本 | 寫（`tryboot-other` 不寫） | `tryboot-other` 設 | — |
| `bootinfo` | 唯讀掛載 | 讀（在不在） | — | 讀 | 讀 | — | — | — | — |
| `boot-tidy` | — | 讀；經 `invalidate_slot` | — | — | — | 讀版本 | 不寫 | — | — |

沒有秘密欄位；沒有欄位來自未驗證的網路輸入。`invalidate_slot` 不可自行復原（要一次更新），是既有行為。

## 6c. 功能 × 功能

| 和誰 | 會不會衝突 | 處理 |
|---|---|---|
| OTA 試用與 autocommit | 不衝突（只看執行中的槽與 `is-trial`） | 不改 |
| SL-7 規則 3、`tryboot-other` | 判斷與動作換成 §2.2、§3.2 | 改 |
| 擁有者恢復出廠（#255 ⑦） | 不碰槽的外層 | 不衝突；#133 留的「恢復出廠時停用另一槽」之後要做就用同一個 `invalidate_slot` |
| 「設定後不重開」（#255，進行中） | 檔都在 RUNDIR 與 `/etc/config` | 不衝突；`batman-slot`、`converge.go` 是共用或對方的檔，改之前給 #255 的 session 看 |
| 維護模式與 OTA 閘門 | 閘門在寫入之前；EEPROM 契約的結果沿用同一個「第一階段記下、第二階段採用」的做法 | 不改閘門 |
| 旁路模式 | §2.8；F5 的槽不認定、不收更新（既有） | 改 helper 一個函式 |
| 開錯槽的自我修正 | 讀 DT 與 `autoboot.txt`；號碼由 `fw_part` 算 | 不改邏輯；A12、A14 要驗 |
| `92-batman-ramoops-fix`、`fix-ramoops-dtbo.sh` | 新格式下沒有東西可改 | §6 |
| `ab-selftest --destructive`、DV 的槽單元 | 靠直接改外層做壞槽 | 改成經 `batman-slot` |
| #109（dm-verity）、#115（v2.3 強制） | 沿用這個格式 | 位置已留 |
| #401、#402、#404（v2.5） | 讀槽的狀態 | 讀 `bootinfo`，格式不變 |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`。本單不新增節點狀態、不新增轉換；S-bypass 的進入條件多一個。

| 節點狀態 | #405 做什麼 | 擁有者看到什麼 |
|---|---|---|
| 未上電 → 開機中（初始狀態） | 從 `boot.img` 載入；落到哪一槽的規則不變 | 開機時間可能變長（A8） |
| F1 未認領、F3 已認領、F4 成員 | 更新寫入換成 §3.1 | 更新的畫面與原因碼不變；舊節點收到新包時看到「需要重燒卡」 |
| F5 凍結 | `tryboot-other` 判斷另一槽的方式換了 | 不變 |
| F5 `bypass`（S-bypass） | 進入條件加上 p1 的標記檔 | 手機連不上、LED 照 F5；`halow-status` 多一行來源與標記內容 |
| F5 `internal` | 多一個來源：`/boot` 讀不到 | 既有 |
| F6 恢復原廠中 | 不碰 | 不變 |
| 試用槽（S-slot）、S-ota | §3.1、§3.3 | 不變 |
| 開錯槽 | A12、A14 | 要量 |
| S-bench | bench rom 多一個動詞 `test-invalidate`；`rel` 的 gate 拒絕它 | — |
| T15 OTA、T23 擋舊槽 | 動作換成新的 `invalidate_slot`；T23 的冪等檢查改看 `boot.img` | 不變 |

## 6e. DFD 與信任邊界

沿用 `255-threat-model.md` 的編號。
- **B14（發行流程 ↔ 節點）、F14**：更新包的內容物變成三個檔；簽章與授權的鏈不變。B14 的上游多了兩步：CI 的開機簽章（公開鑰匙，不是信任的來源）與來源證明。
- **B8（卡 / 實體）**：外層多了 `boot.img`、`boot.sig`；p1 多了 `BATMAN-BYPASS`。拿到卡的人能做的事不變（L9）。
- 節點內、root 之間的新資料流：F-405a worker → `batman-slot write`；F-405b `batman-slot` → 外層與 root；F-405d `bootinfo` 的 stdout → helper；F-405f helper → `/boot/BATMAN-BYPASS`（唯讀）。（v1 的 F-405c，loop 掛載，拿掉了。）
- 節點外的新資料流：F-405e CI → 擁有者的電腦（建置產物與來源證明，經 GitHub）。
- 沒有新的網路入口、沒有新的 socket、沒有新的 provd 動詞。

## 6f. STRIDE

| 元件 / 資料流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| 外層的 `boot.img` / `boot.sig`（B8） | 第二級不驗章：放一個別人做的 `boot.img` 照開。**不宣稱擋得住**（L9；#115） | root 或拿卡的人可以換（S-A） | 寫入記 otalog | 無秘密 | 刪掉讓槽不可開：要 root；兩槽都刪 = 開不起來（今天等價：改壞兩個 cmdline） | 無 |
| 更新包（B14、F14、F-405a） | 更新章不變 | 名字固定三個；`boot.sig` 被更新章涵蓋；`metadata` 沒被涵蓋，所以不用它判定 | 既有 | 無秘密 | 大小在寫入前檢查：放不下的已簽更新包不會先毀掉備援槽 | 更新權不等於 root（R115）：更新包寫不到 p1、標記、外層的 `config.txt` |
| `bootinfo` → helper（F-405d） | — | 只印固定格式 | — | 不再印 `distroconfig` | 逾時由 helper 管 | 無 |
| `BATMAN-BYPASS`（F-405f） | — | root 或拿卡的人才放得了 | `halow-status` 印來源與內容 | 無 | 放了讓節點上鎖：這些人本來就做得到 | 旁路只會更封閉，不開任何介面 |
| EEPROM | — | 有 root 或拿復原卡的人可以刷回舊版 → 不可開的槽被開到時可能卡住（殘餘） | — | — | 同左 | 無 |
| CI 的建置、開機簽章、來源證明（F-405e） | 開發鑰匙公開，不是身分 | **被動過手腳的 run 擋不住**（§2.7）；產物儲存或下載途中的替換由來源證明與雜湊擋 | run 紀錄、job summary、簽章紀錄 | 無秘密 | Actions 被停 → 出不了版；#534 | 能合併 firmware PR 的人決定映像內容（R39，既有信任） |
| 開機開發鑰匙 | 任何人都能簽：設計上它不是身分 | 被寫進 OTP / EEPROM 就永久被信任：**由 #115 的佈建工具擋**（名單） | — | 私鑰公開 | — | 第三級的實驗機信任它：那份 EEPROM 映像不得用到別台（寫進第三級的步驟） |

## 7. 機制狀態機與閉環檢查

**儲存的值**（每個槽一份，都持久）：I（外層有 `boot.img`）、H（root 開頭有效）、B（外層有 `BATMAN-BAD`）、V（`BATMAN-VERIFIED` 的內容）。寫入者都是 `batman-slot`（root 另有 sysupgrade 第二階段）。節點層級新增一個：p1 的 `BATMAN-BYPASS`（寫入者不在產品內）。其餘節點層級的值不變（SL-7 §8a）。

**初始狀態：未上電。** 上電 → 開機中 → 依 `autoboot.txt` 與 tryboot 旗標落到某一槽 → 那一槽 I 且 H 就開，否則開機程式略過（沒有 I）或核心重開（有 I 沒有 H）。槽層級的圖從「新卡，還沒燒」畫起。圖：`405-slot-states.svg`。

**節點層級的狀態圖不變**（SL-7 的六個狀態，`255-sl7-state-diagram.svg`），本單不加狀態、不加箭頭。

**槽層級：I、H、B 的八種組合，全部列出**

| I | H | B | 名稱 | 怎麼到 | 開機程式 / 核心 | `batman-slot` 能不能選它 | 怎麼離開 |
|---|---|---|---|---|---|---|---|
| I | H | – | **可開**（S1 這次開機驗過／S2 較早或新卡） | 燒卡；寫入完成 | 開 | 能（`arm` 另要 V 是這次開機） | 被寫入、被停用 |
| – | – | B | **已停用**（寫入中、驗證失敗、低於下限：原因在 B 裡） | `invalidate_slot` 做完；寫入的第 2、3、7 步 | 略過（A1） | 不能 | 成功的寫入 |
| – | H | B | 寫入中（root 已寫） | 寫入的第 4–8 步之後中斷 | 略過 | 不能 | 下一次寫入 |
| I | H | B | 內容已驗、還沒摘標記 | 寫入的第 9 步之後中斷 | **開得起來** | 不能（有 B） | 下一次寫入；見下面的說明 |
| – | H | – | 停用做到一半（只做了 ①） | `invalidate_slot` ① 之後中斷 | 略過 | 不能（沒有 I） | boot-tidy 下次開機補做 ②、③ |
| – | – | – | 停用做到一半（做了 ①、②）；或外層剛格式化 | ② 之後中斷 | 略過 | 不能 | boot-tidy 補做 ③ |
| I | – | – | root 壞了、沒有標記 | 不是本機制寫出來的（卡壞、有人動過） | 核心掛不到 root → 重開 → 回預設槽 | 規則 1 讀不到版本 → 拒絕退回；`arm` 不會遇到（V 不符） | 下一次寫入 |
| I | – | B | 同上，有標記 | 同上，或有人把 `boot.img` 放回已停用的槽 | 同上 | 不能 | 下一次寫入 |

「I H B」的說明：它開得起來，而且內容是完整驗過的新版；它不會被設旗標、不會被認定（`commit` 拒絕有 B 的槽）。如果開機程式誤跑到它（開錯槽），既有的修正重開把節點帶回預設槽。**它不可能是低於下限的槽**：這個組合只出現在寫入的最後，寫進去的版本通過了規則 4（不低於下限）。規則 3 要停用的舊槽走的是 `invalidate_slot`，它第一步就拿掉 I，所以不會停在這個組合（這是 A-M1 指出的洞，v1 的順序會）。

**轉換**（`[條件] / 動作`；條件互斥且涵蓋）

| 從 | 條件 / 動作 | 到 |
|---|---|---|
| 新卡 | [燒卡，更新章驗過] / 寫兩槽 | 可開（S2） |
| 可開 | [對這個槽開始寫入] / `invalidate_slot`、格式化 | 已停用 |
| 可開 | [規則 3：版本明確低於下限，EEPROM 契約過] / `invalidate_slot` | 已停用 |
| 可開 | [其他] / – | 可開（S1 在重開後成為 S2） |
| 已停用 | [寫入完成且三樣讀回相符] / 第 8–11 步 | 可開（S1） |
| 已停用 | [寫入失敗、不符、中斷] / – | 已停用，或上表的中間組合 |
| 任何中間組合 | [下一次寫入] / 從第 1 步重來 | 已停用 → … |
| – H –、– – – | [開機，boot-tidy 看到沒有 `boot.img`] / 補做 ②、③ | 已停用 |
| 任何 | [斷電] | 同一個組合 |

**閉環檢查**

| 圈 | 靠什麼停 | 上限 |
|---|---|---|
| 已停用 → 寫入 → 失敗 → 已停用 | 每一圈要有人或 App 再發起一次更新 | 由人決定 |
| 開機落到不可開的槽 → 開機程式 walk → 另一槽 | 另一槽可開就停（A1、A1b）；既有的修正重開上限 2 次 | A1 成立時有上限 |
| 開機落到「I 沒有 H」的槽 → 核心重開 → 再落到它 | 和今天「落到被停用的槽」是同一圈：沒有確定的上限，每次重開各自獨立（SL-7 §8a 已接受的殘餘）。v2 讓這個組合只在卡壞或有人動過時出現（今天是每個被停用的槽） | 殘餘，變少 |
| boot-tidy 每次開機補做停用 | 做完就有 B 且沒有 I，下一次開機第 1 個判斷就結束 | 一次 |
| `f5 bypass` → 重開 → `f5 bypass` | 不是節點自己會轉的：F5 時 joinwatch 不自動重開，`bypass` 不在例外裡 | 由人決定 |
| `/boot` 讀不到 → `f5 internal` → joinwatch 重開 → 還是讀不到 | joinwatch 既有的帳本：連續未入網 3 次就不再重開 | 3 |
| SL-7 既有的圈 | SL-7 §8a | 不變 |

**死路**
- 兩個槽都不可開：重燒卡。執行中的槽不會被 `batman-slot` 停用（precheck；規則 3 不對 `[all]` 的槽動作），所以要兩次獨立的損壞。和今天相同。
- A1 / A1b 不成立：落到不可開的槽時卡在開機程式，要拔電。這是凍結的前提。
- EEPROM 低於下限：節點可用但不能更新，直到有人刷 EEPROM。`halow-status` 顯示。
- 旁路：production rom 上要拿卡出來刪標記。

**這一輪（v2）畫出來的問題與改法**
1. 用三個值列八種組合之後，v1 的「S0」其實是三種不同的組合，其中一種（I H B）開得起來。規則 3 的順序因此改掉。
2. 列出「I 沒有 H」的組合後看到：第二層（清 root 開頭）防不了開機程式卡住，它防的是另一件事。v1 沒有這一層；我在給擁有者的說明裡一度把它說成「最壞多等一分鐘」，那只在替代結構（不刪 `boot.img`）下成立。已在 §2.2 寫清楚。
3. 格式化外層會連 `BATMAN-BAD` 一起清掉，所以第 3 步格式化後要立刻重寫它；否則「– H –」會在寫入中途被 boot-tidy 當成「停用做到一半」而補寫一個原因不對的 B。補寫本身無害（槽仍不可選），但原因文字會誤導，所以寫入中的 B 由第 3 步自己寫。

## 8. 依賴元件在每個狀態做什麼

| 槽的狀態 | 依賴的元件 | 在這個狀態持續期間它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 另一槽不可開（沒有 I，任何 H、B） | 開機程式 | 不會被設成 tryboot 的目標；開錯槽落到它時略過（A1） | 無 | 下一次成功的更新 | T12 |
| 同上 | `batman-slot`：`arm`、`rollback`、`tryboot-other` | 拒絕 | App：既有的原因碼（reason 22「退路已失效」）；`halow-status`：另一槽不可用與 B 的原因，沒有 B 時顯示「停用未完成，下次開機補做」 | 同上 | T8、T11 |
| 同上 | helper 的 worker | `bootinfo` 四欄齊全（`bad=1`，`bootcfg` 照常）→ 解析成功、reason 22 出得來；`update.apply` 對這個槽照常開始寫入 | App 既有的畫面 | 同上 | T15 |
| 同上（可以持續幾個月：規則 3 之後到下一次更新） | helper 的 `BootConfigSectionsOK` → `health` 的 `ConfigOK` | 不受影響：新定義只看執行中的韌體 | 不變 | — | Go 單元 |
| 同上 | `batman-autocommit` | 不受影響（只看執行中的槽）；它呼叫的 `boot-tidy` 見 §3.2 | — | — | 既有；T6 |
| 另一槽「I H B」 | `halow-status`、App | 顯示不可用（有 B）；實際上開得起來。**認知與事實不同的唯一一格**：寫明在 `halow-status` 的說明裡（「上次更新在最後一步中斷，內容完整，重新更新即可」，由 B 的原因文字「寫入中」加上有 `boot.img` 判斷） | 這一行 | 下一次更新 | T6 |
| 另一槽「I 沒有 H」 | 開機程式、核心 | 落到它 → 核心重開 → 回預設槽（既有的那一圈） | 多一次重開 | 下一次更新 | T6（手工做出） |
| 任一槽 | `95-batman-storage`（讀 `/boot/autoboot.txt`、DT） | `/boot` 是 p1，檔還在那裡；它另外直接掛 p7 的那段是 Pi 3 的（`:410`，`batfw`）：**Pi 4 的 p7 現在是 bootA，這段要確認只在 pi3 佈局執行**，否則會把 bootA 當成 Pi 3 的韌體分割區來讀 | — | — | T1、既有的 `tests/` 加一個案例 |
| 任一槽 | `batman-slot` 的 `P7=${DISK}p7` 與 pi3 判斷（`:43,211`） | 同上：佈局偵測要能分辨「pi4 新佈局的 p7 = bootA」與「pi3 的 p7 = batfw」 | — | — | 同上 |
| EEPROM 低於下限 | `batman-slot`、helper、App | 寫入與停用被拒；其餘照常 | `halow-status` 一行；App 既有的拒絕碼 | 刷 EEPROM | T13 |
| 旁路 | 見 §2.8 與 `405-review` 的那一節（凍結時併入）；helper 不讀不寫 R，服務不起，autocommit 不認定，不收更新 | 手機連不上；`halow-status` 一行 | 拿掉標記 | T-B1 到 T-B6 |

**受影響的產生者、工具、測試（完整清單；每一個在實作 PR 裡改，追溯表各一列）**
- 產生者：firmware `scripts/make-boot-img.sh`（新）、`build-firmware.yml`、`fast-build.yml`、`scripts/local-ab-tar.sh`、`scripts/build-board.sh`、`release-build.yml`（新）；Batman `scripts/build-ab-payload.sh`（順便修 `:76` 的 `printf … | grep -q` 在成功時印 I/O error）、`build-gpt-ab-card.sh`、`build-ab-image.sh`、`flash-card.*`。
- 節點：`batman-slot`、`platform-ab.sh`、`92-batman-ramoops-fix`（拿掉）、`95-batman-storage`、`halow-status`、`node/update.go`、`node/updwork.go`、`cmd/batman-provhelper/converge.go` 與 `update.go`（後四個是 #255 的 session 的檔）。
- 節點外的工具：`deploy/provisioning/fix-ramoops-dtbo.sh`、`scripts/ab-selftest.sh`、`tests/tools/peer/signrel.py`。
- 測試與 DV：`scripts/dv/prov-chain0-254.sh`、`prov-update-254.sh`、`prov-254.sh`、`s5-254.sh`、`slot-floor-255.sh`、`test-p3-payloads-254.sh`、`test-prov-update-254.sh`、`test-ud-recover-254.sh`、`prov-wbox-nocommit-254.sh`；`scripts/node/fw-boot-254.sh`、`prov-p9-254.sh`、`slotlock-lib-254.sh`；`scripts/daily-validation.sh`、`negctl-old-slot-254.sh`、`test-ab-selftest-254.sh`、`test-slot-traps-255.sh`、`test-slotlock-254.sh`、`test-s5-node-254.sh`；`tests/ab-card-invariants.sh`、`tests/prov-p1/batman-slot-stage-root.sh`、`s5-payload.sh`、`s5-slot-lock.sh`、`p9-judge.sh`、`rbarm.sh`；`tests/sl7/slot-floor-255.sh`、`min-version-build-255.sh`；`tests/sl3/ota-gate-255.sh`；Go 的 `updwork_test.go`、`update_test.go`、`release/testdata/sums`。
- `prov-chain0-254.sh` 的內文還在斷言 96 與 `batman-config-save` 的行為，那兩個今天已不讀旁路的旗標；它現在跑不跑、斷言成不成立，改之前先查。

## 9. 中斷表

「中斷」= 斷電；`batman-slot` 被 TERM / INT / HUP / PIPE / KILL 結束；sysupgrade 第二階段被殺；呼叫者逾時；另一個 `batman-slot` 被啟動（槽鎖擋住，rc 14）。留下的除了儲存值，還有：外層的掛載點（`/mnt/slotboot.$$`）、槽鎖、暫名的檔、格式化到一半的外層。

**寫入（§3.1）**

| 做完這一步之後中斷 | 槽的值 | 下次開機 | 下次執行寫入 |
|---|---|---|---|
| 1 清旗標 | 原樣（可開，舊版） | 沒事 | 從頭 |
| 2-① 刪 `boot.img` | – H – | 略過；boot-tidy 補 ②、③ | 從頭 |
| 2-② 清 root 開頭 | – – – | 略過；boot-tidy 補 ③ | 從頭 |
| 2-③ 寫 B | – – B | 略過 | 從頭 |
| 3 格式化途中 | 外層不是有效的 FAT；– –（B 不可讀，當成有） | 略過；boot-tidy 掛不起外層 → 記一行、不動作 | `invalidate_slot` 跳過檔案動作，直接格式化 |
| 3 格式化後、寫 B 之前 | – – – | 略過；boot-tidy 補 ③ | 從頭 |
| 4 寫 root（任何一點） | – ? B（root 半寫，開頭可能已有效） | 略過（沒有 I） | 從頭 |
| 5 寫暫名（任何一點） | – H B，半個暫名檔 | 略過（開機程式不認暫名） | 從頭，格式化清掉 |
| 6、7 驗證 | – H B → 不符時 – – B | 略過 | 從頭 |
| 8 改名 sig | – H B | 略過 | 從頭 |
| **9 改名 img**：只有舊名／兩個都不在 | – H B | 略過 | 從頭 |
| **9 改名 img**：只有新名／兩個名字 | I H B，內容驗過 | 開得起來、不會被選 | 從頭（多做一次，不會錯）。不在開機時自動補完：開機時無法重驗這一份是哪個更新包 |
| 10 刪 B | I H –，沒有 V | 可開（S2） | `arm` 要這次開機的 V → 拒絕 → 重新更新 |
| 11 寫 V | 完整 | 可開（S1） | 可以設旗標 |

**停用（§3.2）**：①、②、③ 各自之後中斷 → 上表 2-①、2-②、2-③ 那三列；boot-tidy 下次開機補做，補做本身的每一步之後中斷結果相同。

每一列都落在「再做一次」或「安全停住」。V 最後寫而且綁 boot_id，所以沒有「記成做完但其實沒做完」。

**掛載、鎖、行程——逐條路徑**

| 路徑 | 私有掛載命名空間 | 被 KILL 之後留下 |
|---|---|---|
| helper 呼叫的 `write`、`arm`、`disarm`、`bootinfo`、`precheck-node`（`cmd/batman-provhelper/update.go:27-29`） | 有 | 掛載隨行程消失；flock 隨行程釋放 |
| autocommit 呼叫的 `boot-tidy`、`commit`、`tryboot-other` | 沒有 | 外層可能還掛在 `/mnt/slotboot.<pid>` → 之後對那個槽的指令 rc 14，直到重開（既有行為；EXIT trap 在 TERM / INT / HUP 會卸載，KILL 不會） |
| 操作員或 DV 直接呼叫的 `rollback`、`apply`、`bootinfo` | 沒有 | 同上 |
| sysupgrade 第二階段 | 沒有 | 之後一定重開 |
| `mkfs.fat` 子行程 | 同呼叫者 | 外層不是有效的 FAT；下一次寫入重做 |

v2 沒有巢狀掛載（v1 的 loop 掛載拿掉了），所以卸載順序沒有新的問題。

## 10. 跨元件對話（階梯圖）

圖在 `405-ladders.mmd`（五張）。每一張的最後一欄是對話結束時的核對：每一方停在哪個狀態，它認為的和實際是否一致。

| 階梯 | 線上的限制（來源） | 畫了哪些情況 | 對話結束時：各方認為的與實際 |
|---|---|---|---|
| L0 `batman-slot` → 外層 → **開機程式** → DT → 使用者空間 | EEPROM 版本與 `PARTITION_WALK`（§2.6）；ramdisk 上限 180 MB（prior art A.1）；開機程式沒有看門狗設定（§0b）；DT 的值（`batman-slot:273-285`） | 槽可開；沒有 `boot.img`（開機程式拒絕這個槽 → walk）；外層不是 FAT；開機程式不回（卡住，A1 不成立）；開機途中斷電（中途重啟）；B8 上惡意但格式正確的 `boot.img`（第二級：照開，不宣稱擋得住；第三級：驗章拒絕） | 使用者空間認為自己在哪一槽（cmdline 的 `batman_slot`）對照開機程式實際開的分割區（DT）：`assert_fw_sane` 比對；不是 2 或 3 → 拒絕（A12）。`batman-slot` 認為「刪了 `boot.img` 這個槽就開不起來」對照實際：成立的條件是 A1，卡住時兩邊的認知沒有機會對（節點沒在跑）→ 所以是凍結的前提 |
| L1 worker → `batman-slot write` | 寫入的逾時（`node/update.go` 的 `slotWriteT`）；槽鎖一次一個（rc 14，其他呼叫者只等 3 秒，`batman-slot:113-121`）；外層 256 MiB、`boot.img` ≤ 64 MiB | 成功；事前檢查拒絕（rc 13 / 18，槽沒動）；驗證不符而拒絕（rc 13）；鎖被佔（rc 14）；`batman-slot` 不回（被殺或卡住 → 逾時）；helper 中途重啟 | 成功：worker 認為已驗證，實際 S1 → 一致。拒絕：worker 認為沒寫，實際沒動或已停用 → 一致。逾時或中途重啟：worker 沒有紀錄（認為「不知道」），實際是 §9 的某一列；它下一步一定先讀 `bootinfo`，以實際為準 |
| L2 worker → `batman-slot bootinfo` | `bootinfo` 的逾時；只解析 stdout（`cmd/batman-provhelper/update.go:123`）；讀不到時 600 秒後才重讀、鎖被佔 60 秒（`node/update.go:38-39`） | 每一種槽況都四欄齊全；外層掛不起來（`bad=1`、`bootcfg` 64 個 0）；拒絕（rc 18：`ab-layout` 讀不到）；不回（逾時）；helper 中途重啟（快取消失，重讀） | worker 的快取認為的 = 讀的那一刻實際的。之後經同一個 helper 的指令都會重讀；sysupgrade 路徑改了槽時快取要到下一次 `update.check` 才更新（既有），期間 `arm` 自己重驗實際的 V，不靠快取 |
| L3 ssh sysupgrade：第一階段 → 第二階段 → `batman-slot stage-root` / `apply` | 第一階段記下的閘門與 EEPROM 結果 600 秒內有效（`OTAGATE`）；`/tmp` 要放得下 `boot.img`（`platform-ab.sh:191` 的算法照用）；`stage-root` 的 stdout 只有一行（`batman-slot:653-656`） | 新格式通過；舊格式在第一階段拒絕（服務沒被停）；第二階段拒絕（rc 13）；第二階段被殺（中途重啟 → 一定重開）；`batman-slot` 不回（第二階段逾時後重開） | 第一階段認為「可以寫」對照第二階段實際的檢查：同一組檢查在第二階段重跑，所以第一階段的認知過期不會造成寫入 |
| L4 autocommit → `batman-slot boot-tidy` | 一次性服務，procd 不重啟（既有）；供電檢查 | 另一槽已停用（結束）；停用做到一半（補做）；低於下限（停用）；EEPROM 契約不過而拒絕；`batman-slot` 不回（autocommit 不等，繼續它自己的事）；中途被 TERM（autocommit 重啟） | autocommit 不記 boot-tidy 的結果，每次開機重問；所以它不會認為「已停用」而實際沒有 |
| L5 CI（`release-build.yml`）→ GitHub → 擁有者的電腦（`release-sign.sh`） | 產物保留 5 天（`build-firmware.yml:328`）；Actions 可能被停（已兩次）；跨邊界 B14 的上游 | 正常；產物過期或抓不到（不回 → 拒簽）；雜湊或來源證明不符（拒絕）；run 中途被取消（中途重啟 → 沒有產物）；**惡意但格式正確：一次被動過手腳的 run**（每一步都過，K 會簽 → §2.7 的殘餘） | `release-sign.sh` 認為「這是 main 上那個 commit 的建置產物」對照實際：能驗的是「這是那一次 run 的產物」；run 本身是否忠於原始碼，沒有第二個環境可以比 → 不一致的可能性寫成殘餘 |
| L6 App → 節點 `update.check`，節點是舊格式 | 節點每條連線的頻率限制（既有） | key 8 對不上而拒絕（reason 5）；節點不回；節點中途重啟 | App 認為「這台要重燒卡」，實際節點什麼都沒寫 → 一致 |

**信任邊界**：L1、L2、L4 在節點內同一個信任區（root 對 root）。L0 的外層在 B8（卡）。L3 的更新包、L5、L6 跨 B14。每個邊界的「惡意但格式正確」那一種：B8 → L0；B14 的更新包 → 更新章在 `write` 之前擋（`254-p3-impl.md` §3.7.5），多一個第四個名字的包在三個檢查點都被拒；B14 的上游 → L5。

## 11. 安全

**資產（assets）**：節點跑的是哪一個系統（對裝置的控制）；可用性（更新中斷不變磚、不可開的槽不卡住節點）；鑰匙：K 與演練根（由 §2.7 的流程使用，保管不在本單）；開機開發鑰匙是公開的，不是資產，但它「不得被信任」是要守的性質。不碰使用者資料。

**第二級沒有新增強制**，寫在：檔首、§2.4 的表、§2.5 的 gate 名稱、§6f、本節。成果三的示範要說「沒簽或簽錯的**更新包**被拒絕」（那是更新章，已有）與「**流水線**拒絕產出沒簽或簽錯的 `boot.img`」，不能說「節點拒絕沒簽的開機映像」（那是第三級與 v2.3）。

| 行為者 | 第二級之後 |
|---|---|
| 遠端、沒有擁有者金鑰 | 不變：更新要擁有者授權加更新章 |
| 節點上的非特權行程 | 不變：外層、root、p1、`batman-slot` 都要 root |
| 被攻陷的元件或租戶（compromised component or tenant）：provd、容器 | 不變：非特權，只能轉送已簽的更新包；碰不到 `/boot` |
| 被移除的成員或管理員 | 不變：推更新仍要授權；能推的最多是簽過、不低於下限的映像 |
| 節點上的 root | 不變：可以換掉 `boot.img`、放旁路的標記（S-A） |
| 實體取得（physical capture）、拿到卡的人 | 不變：可以換掉任何東西，可以讓節點上鎖。**v2.3 燒 OTP 後才擋換系統** |
| 供應鏈（CI） | §2.7：下載途中的替換擋得住；被動過手腳的 run 擋不住（殘餘） |
| 我們自己的錯 | 下面的負向測試；佈局與號碼單一來源；`release-sign.sh` 重跑全部檢查 |

**攻擊面的變化**：更新包能寫進外層的檔名從一類變成固定兩個；v1 的 loop 掛載拿掉；新增一個讀的輸入（`/boot/BATMAN-BYPASS`，存在與否）；新增 `mkfs.fat` 以 root 對槽私有的分割區執行（裝置路徑來自 `ab-layout`，不來自更新包）。

**權限**：全部以 root 執行（寫分割區、格式化、掛載），沒有替低權限的一方代做事的介面。`test-invalidate` 只在 bench rom 存在。

**鑰匙**：§2.5。OTP 的鑰匙不能換、不能撤銷（prior art A.4）寫回 `security-architecture.md` §11 V4。

**失敗方向**：寫入與停用的每個中斷點都落在「不可開」或「可開但不會被選」；事前檢查不過就不動槽；`/boot` 讀不到時上鎖。唯一往「不動作」的：規則 3 在比不出或 EEPROM 不符時不停用（既有的理由：誤標會白白失去備援槽）。

**對應威脅模型的要求**：R77（更新路徑的降版不能低於下限）——規則不變，新格式不提供繞過的路；R115（更新權不等於 root）——更新包能寫的更少；R79（開發用的信任不得出現在客戶的映像或被客戶的機器信任）——§2.5 的名單與 #115 的檢查；R39（信任發行者；客戶如何驗證）——來源證明與可重現的 `boot.img` 是材料，rootfs 還不可重現；R75（讀不懂的狀態 fail-closed）——`/boot` 讀不到、`ab-layout` 讀不到都拒絕。§10-7「發行者可信」的範圍從擁有者的電腦擴大到一次 GitHub run：這是決定二帶來的，寫進威脅模型的更新（§12）。L9、T-SE7 不在本單。

**負向測試**（沒有這個改動就會失敗的）：T6（每個中斷點之後槽不可被選；v1 的停用順序要 FAIL）；T9、T10（互拒，三條路）；T13（EEPROM 下限）；T15（`bootcfg=-` 要 FAIL）；T-B2、T-B4；CI gate「改一個位元組 `boot.sig` 就驗不過」「多一個名字就拒絕」；`release-sign.sh`：來自 PR run、差一個位元組、cmdline 對調、stamp 的 commit 不符 → 各自拒簽，沒有該檢查的版本要能簽過；非 root 建立 `/boot/BATMAN-BYPASS` → 失敗。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖（`lifecycle-states.md` 與公開的對應檔） | 狀態與箭頭不改。S-bypass 的進入條件加標記檔；`f5 internal` 多一個來源；T23 的冪等檢查改看 `boot.img`；§6 那條「v2.3 簽章開機下 p1 的寫入限制」的待查：p1 現在只有小檔 |
| `255-sl7-slots.md` | §4.2「停用的做法」改成 §2.2；§8a 的殘餘那一圈的範圍變小；§12 的量測在新 EEPROM 與佈局上重量後寫回 |
| `254-p3-impl.md` §3.7.1–§3.7.3、`219-protocol.cddl` | 更新包格式；key 8、key 9 的意思；`bootinfo` 的 `--` 之後是空的；`release-sign.sh` 的規格加 §2.7 |
| `254-app-update.md` | reason 5 的觸發多一種（格式不同）；文字不變 |
| `storage-architecture.md` | 分割表與開機分割區的內容 |
| `255-threat-model.md` | 邊界與流程不改；F14 加「更新包內可寫進外層的名字固定兩個」；§10-7 加「發行者可信的範圍含一次 CI run，直到 rootfs 可重現（#73）」 |
| 安全架構（security architecture，`security-architecture.md`） | 要改：§3 金鑰表 M3 補「v2.0 的開機開發鑰匙是公開的；它的指紋在『不得被信任』名單；佈建工具拒絕它」；§11 V4 填答案（不能換、不能撤銷）；§12 Q-F 因此成立，要問擁有者（不在本單）。不變量不改 |
| 階梯圖 | 新增 `405-ladders.mmd`（L0–L6）；既有的 App ↔ 節點階梯不改 |
| #115 的內文 | 檢查清單加「佈建工具拒絕 `dev-boot-key.fpr` 上的指紋」「第三級用的 EEPROM 映像不得用到別台」「評估 `BOOT_WATCHDOG_*`」 |

基準在設計凍結時更新；現在只列出。

## 13. 測試（追溯表的雛形）

T1 卡片不變式（離線）：分割表、外層內容、`boot.img` 的結構與未壓縮總量、GPT 與 cmdline 一致、沒簽的包拒絕。T2 真機第一次開機與 DT 四個值、開機時間。T3 重開 20 次。T4 寫入後的內容（離線；負對照：舊的逐檔流程對新包 FAIL）。T5 OTA 來回，App 與 sysupgrade。T6 每個中斷點（故障注入）與手工做的四種改名結果、漏叢集的 FAT。T7 真機隨機斷電 50 次。T8 `rollback`。T9、T10 互拒。T11 不認識的格式（負對照：把外層 `config.txt` 改一個字 → 拒絕；不改 → 通過）。T12 開錯槽與落到不可開的槽：證據從開機程式的 UART 紀錄與下一次開機的 DT `partition` 讀，讀不到證據就 FAIL。T13 EEPROM 下限。T14 `halow-status` 的文字。T15 `bootinfo` 對 Go 的解析。T-B1 到 T-B6 旁路。發版工具的測試在它的 PR。

追溯表（每個狀態、轉換、中斷列、契約、安全主張各一列）在設計審過之後、寫程式之前做。

## 14. 要擁有者決定的

1. ~~CI 的殘餘風險~~：**擁有者 2026-12-12 接受**。v2.0 接受「被動過手腳的一次 CI run 可以讓 K 簽出任意 rootfs」（§2.7），理由是演練根、沒有現場節點。條件：寫進 `255-threat-model.md` §10-7；#73（rootfs 可重現）列為 v3.0 發版的前提。
2. A1 等假設要一台可以重燒、可以刷 EEPROM 的 Pi 4；沒有的話設計審過也不能凍結，等 #255 交出 47ee。

已決定的（2026-12-12）：第二級；重燒；分割表 §2.1；EEPROM 為前提；旁路用標記檔；接受 CI 的殘餘風險到 v3.0 前。

## 15. 第一輪 MINOR 的處理

A-m1 引用更正（各處）。A-m2 §9 逐條路徑。A-m3、B-m1 §2.3。A-m4 §6a（`precheck-node` 查外層 `config.txt`）。A-m5 §1、A13。A-m6、B-m9 §2.5（FAT 型別、8.3 檔名、可重現的 gate）。A-m7 §0a（需求來源改成 #209 / SL-7；R76 拿掉）、§12 補基準。A-m8 §13。A-m9 §0b。A-m10 §2.3。A-m11 不再適用（不雜湊 `boot.img`）。A-m12 §6。B-m2 §2.3（key 7）。B-m3 §2.3（key 8）。B-m4 不再適用（loop 掛載拿掉）。B-m5 §11。B-m6 A2 的說法收窄。B-m7 §2.3 的引用與 T9 的範圍。B-m8 §2.7 第 7 點。

## 16. 不在本單

- 程式用分割區名稱而不是編號（133 行、約 40 個檔，多半是 #255 的）：讓 v2.3 換佈局變便宜；#255 ⑧ 之後另開。
- 第三級（EEPROM 的 `SIGNED_BOOT=1`）、`BOOT_WATCHDOG_*`、dm-verity 的啟用、量產鑰匙與 OTP：#115、#109、#514。
- rootfs 可重現：#73。
