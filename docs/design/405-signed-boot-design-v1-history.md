# #405 簽章開機（第二級）：設計 v1（草稿，未送審）

2026-12-12。v2.0 成果三。前置決定：`405-prestart-decisions.md`。既有做法調查：`405-prior-art.md`（§0 引用它）。
查證用的 main：Batman `d22758b9`、firmware `e5c6622c`。

**範圍（擁有者 2026-12-12）：第二級。** 節點真的從 `boot.img` 開機；A/B、寫入時的保護搬到 `boot.img` 外面；更新包格式跟著改。**不驗章**（Pi 4 不燒 OTP）。第三級（在一台實驗機上用 EEPROM 的 `SIGNED_BOOT=1` 打開驗章）等有機器再做，本設計預留、不實作。

## 0. Prior art 與採用的結構

採用 Raspberry Pi 官方 A/B 加簽章範例的結構（rpi-image-gen `examples/signed_ota`，`405-prior-art.md` A.2、A.5）：

- 每個槽的開機分割區（FAT，以下叫「外層」）只放：`boot.img`、`boot.sig`、一個只有 `boot_ramdisk=1` 的 `config.txt`。
- 開機要用的檔（核心、dtb、overlays、start4.elf、fixup4.dat、真正的 config.txt、cmdline）全部在 `boot.img` 裡面。
- A、B 兩槽的 `boot.img` **逐位元組相同**，只簽一次；槽的差別由 `boot.img` 裡的 config.txt 用 `[boot_partition=N]` 條件選不同的 cmdline 檔。
- `autoboot.txt` 留在 p1 外層，不簽（官方就是這樣；選槽的保護靠我們自己的版本下限，#255 SL-7）。
- 建置與發行簽章分兩步，簽章步驟只吃建置產物（Android 的做法，prior art D）。

**和官方範例不同的地方，以及為什麼：**

| 不同處 | 原因 |
|---|---|
| 沒有獨立的 bootconfig 分割區；`autoboot.txt` 在 bootA（p1）的外層 | 現有卡的佈局（`batman-slot:36-37`）；外層本來就可寫，不需要多一個分割區 |
| 外層多了 `BATMAN-BAD`、`BATMAN-VERIFIED`、p1 上的 `BATMAN-TRYOTHER`、`ab.good` | 既有的寫入保護與 SL-7，全部保留，只是不再碰簽章範圍內的檔 |
| 槽「能不能開」的開關不是 cmdline，而是「外層有沒有 `boot.img` 這個檔名」 | cmdline 進了簽章範圍，不能再改寫（見 §2.2） |

沒有遇到專利文件（沒有做專利檢索）。

## 0a. 現成平台對照

| 平台 / 標準 | 它怎麼做 | 我們 | 結論 |
|---|---|---|---|
| Raspberry Pi 開機程式 + rpi-image-gen `signed_ota` | 槽的外層放 `boot.img`、`boot.sig`、一行 `config.txt`；兩槽同一份映像；`autoboot.txt` 不簽 | §2.1 | **採用平台功能**（`boot_ramdisk`、`[boot_partition=N]`、`rpi-eeprom-digest`） |
| Android AVB 2.0 | 簽 vbmeta；公開的 test key 與量產 key 分開；只有成功的槽推進版本 | 開發鑰匙公開（決定 1c）；版本下限已在 #255 SL-7 | 沿用做法，不新增機制 |
| Android `sign_target_files_apks` | 建置與發行簽章是兩步，簽章只吃建置產物 | CI 建置、擁有者的電腦簽更新章（決定二） | 沿用做法 |
| U-Boot FIT verified boot | 簽 configuration，把各件的雜湊綁在一起 | 不適用：Pi 4 的開機路徑是 start4.elf，不是 U-Boot；整包簽一個 `boot.img` 已經把各件綁在一起 | 不採用（平台不同） |
| RAUC / Mender | 寫入另一槽、驗證後才標成可開 | 既有的 `batman-slot`；本單只換「可開」的開關 | 沿用既有的 |
| NIST SP 800-193 | 更新映像由授權者簽章；偵測與復原 | 更新章（R → K）已有；開機章在 v2.3 才強制（`sp800-193-crosswalk.md`） | 本單補流水線，不宣稱達成 |

來源（全部列在 `405-prior-art.md`）：https://github.com/raspberrypi/rpi-image-gen/blob/master/examples/signed_ota/README.md 、 https://github.com/raspberrypi/usbboot/blob/master/docs/secure-boot.md 、 https://android.googlesource.com/platform/external/avb/+/master/README.md 、 https://source.android.com/docs/core/ota/sign_builds 、 https://github.com/u-boot/u-boot/blob/master/doc/usage/fit/signature.rst 、 https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-193.pdf 。

使用者決定 2026-12-12：看過調查的結論後選「第二級」——採用樹莓派開機程式的 `boot.img` 載入與官方範例的佈局，開機驗證用平台的，不另做一套；第三級（打開驗章）等有機器再做。同日決定不做就地轉換（重燒）。

結論：採用（adopt）樹莓派開機程式已有的 `boot.img` 載入與官方範例的佈局，沿用（follow）Android 的鑰匙分工與兩步簽章；**不新增機制**。平台沒有提供、由我們自己帶的只有既有的三樣，各有具名的需求：寫入保護的標記（`255-threat-model.md` 的 R76：斷電不留下修不好的狀態；樹莓派的開機程式不管寫到一半的槽）、版本下限（R77；官方明說 `boot.img` 沒有防降版，prior art A.7）、更新章（R115、B14）。本單不改它們的規則，只把第一樣的開關從 cmdline 換成檔名。

## 1. 今天是怎樣、為什麼不能照搬

今天槽的外層放的是散檔，而且執行中會改（查證 `batman-slot`）：

| 外層的檔 | 誰寫 | 進簽章範圍後 |
|---|---|---|
| `cmdline.txt`（槽的 root 與 `batman_slot=`） | `batman-slot` 每次寫入後重寫（`:708`） | 不能再寫 → 改成建置時固定，用 `[boot_partition=N]` 選 |
| `cmdline.txt` 指向不存在的 root（讓槽開不起來） | `invalidate_slot`（`:416-421`）；寫入開始、驗證失敗、SL-7 規則 3 停用舊槽 | 不能再寫 → 換開關（§2.2） |
| `config.txt`、`distroconfig.txt` | 燒卡時放，更新不換（`build-ab-payload.sh:17-19`）；`92-batman-ramoops-fix` 第一次開機改 `distroconfig.txt` | 進 `boot.img`，隨每一版更新；ramoops 的設定改成建置時就對 |
| 核心、dtb、overlays、start4/fixup | 更新逐檔複製、逐檔讀回比對（`:677-700`） | 整包一個檔，讀回比對一個雜湊 |
| `BATMAN-BAD`、`BATMAN-VERIFIED` | `batman-slot` | 留在外層，不變 |

另外兩個事實：
- 我們沒有 initramfs（`CMDLINE_COMMON` 的 `rootfstype=squashfs,ext4 rootwait=20 panic=10`，核心直接掛 root）。#405 內文寫「kernel + initramfs」不準確；`boot.img` 是整個開機分割區內容的 FAT 映像。
- 兩槽 root 的 PARTUUID 是固定常數（`batman-slot:44-45`），不是每張卡不同，所以 cmdline 可以在建置時寫死。

## 2. 設計

### 2.1 卡上的佈局（Pi 4）

```
p1 bootA 外層:  autoboot.txt  ab.good  [BATMAN-TRYOTHER]            ← 只有 p1 有，選槽用
                config.txt (一行 boot_ramdisk=1)                     ← 燒卡時寫，之後沒有人寫
                boot.img  boot.sig  [BATMAN-BAD]  [BATMAN-VERIFIED]
p2 rootA
p3 bootB 外層:  config.txt (同上)  boot.img  boot.sig  [BATMAN-BAD]  [BATMAN-VERIFIED]
p4 rootB   p5 config   p6 data
```

`boot.img` 裡面（建置時產生，之後不變）：
```
config.txt          既有內容 + 兩段條件：
                      [boot_partition=1]  cmdline=cmdline-a.txt
                      [boot_partition=2]  cmdline=cmdline-b.txt
distroconfig.txt    既有內容，ramoops 與 [pi4] 段在建置時就是最終值
cmdline-a.txt       <CMDLINE_COMMON> root=PARTUUID=<GUID_A> batman_slot=A
cmdline-b.txt       <CMDLINE_COMMON> root=PARTUUID=<GUID_B> batman_slot=B
kernel8.img  *.dtb  overlays/  start4*.elf  fixup4*.dat
```
沒有預設的 `cmdline.txt`：`boot_partition` 既不是 1 也不是 2 時（開機程式給了別的號碼）核心拿不到 root → panic → 回預設槽。這是故意的 fail-closed（今天的等價物：`assert_fw_sane` 與開錯槽的修正重開）。

### 2.2 槽「能不能開」的開關

**規則：外層有 `boot.img` 這個檔名 ⇔ 這個槽可以被開機程式開。** 讓槽開不起來 = 把 `boot.img` 從外層拿掉（刪除或改名）。外層 `config.txt` 仍寫 `boot_ramdisk=1`，開機程式找不到 `boot.img`，也找不到 start4.elf（外層沒有），在**開機程式層**就放棄這個槽，走 partition walk 到下一個可開的分割區。

為什麼選它：
- 它是外層的一次改名（FAT 同目錄 rename，和 `autoboot.txt` 的寫法相同，`batman-slot:380-390`），不碰簽章範圍。
- 「外層有 config.txt、沒有可用的 start4.elf → 開機程式自己退到另一槽」這一類行為在 Pi 4 上驗過：#133 的 ab-selftest destructive 1/2（把 start4.elf 改名 → 退到 A 槽，18/18）。`batman-slot:162-167` 記了它需要的 EEPROM 下限（2025-08-20）。
- 比今天好的一點：今天被停用的槽若被開到，要等核心 panic 才回來（SL-7 量到多約 68 秒）；開機程式層放棄不用等核心。

**但它是假設，還沒在 boot_ramdisk 的情況下驗過**（§5 假設 A1）。prior art A.2 記了兩個相關的修正：2026-02-23「找不到 boot.img 時不做 partition walk」、2026-11-17「boot.img 掛載後失敗時繼續 walk」。實驗台的 EEPROM 是 2026-09-23（#133 留言 2026-10-05），在兩者之間。所以：
- 「沒有 boot.img」這一種：2026-02-23 之後應該會 walk。**我們只用這一種。**
- 「boot.img 在但壞了」這一種：2026-09-23 的 EEPROM 可能卡住。**設計上不讓它發生**：`boot.img` 一律先寫成 `boot.img.new`、讀回驗過，才改名成 `boot.img`（§3.1）。外層上叫 `boot.img` 的檔永遠是完整驗過的。
- A1 驗不過時的退路（同一個結構，換開關）：保留 `boot.img`，改成把 root 分割區的開頭清零 → 核心掛不到 root → panic → 回預設槽。這條路 #133 的 destructive 2/2 在真機驗過，和 EEPROM 版本無關，代價是回到今天「要等 panic」的行為。

### 2.3 更新包的新格式

```
SHA256SUMS   metadata   boot.img   boot.sig   root.squashfs
```
- 不再有 `boot/` 目錄。`SHA256SUMS` 列三個名字：`boot.img`、`boot.sig`、`root.squashfs`。
- `metadata` 加一行 `format=2`。新的 `batman-slot` 只收 `format=2`；沒有這一行或是別的值 → 拒絕（rc 13）。
- **舊節點拿到新更新包會拒絕**（已查證）：舊的 `batman-slot:609` 要求 `boot/kernel8.img`，沒有就 `die_c 13`；Go 的 worker 另有同樣的檢查（`updwork.go:669`）。所以不會出現「新 rootfs 配舊核心」的槽。
- 更新清單（`254-p3-impl.md` §3.7.1）：key 8（允許的開機設定雜湊）**省略**（規格允許，省略 = 不檢查）：開機設定現在在 `boot.img` 裡，已被 key 4 的 `sha256(SHA256SUMS)` 涵蓋。key 9（`boot/` 成員大小總和）改成 `boot.img` 加 `boot.sig` 的大小。key 7（min_from）設成第一個 `format=2` 的版本，讓 App 路徑在上傳前就拒絕舊節點（reason 4），不必等節點端的 rc 13。

### 2.4 兩個章的順序（和更新簽章的接點）

```
CI 建置 ──► boot.img ──► 開機簽章（開發鑰匙，公開）──► boot.sig
                                   │
                 SHA256SUMS = sha256(boot.img, boot.sig, root.squashfs)
                                   │
              擁有者的電腦：release-sign.sh 用 K（YubiKey）簽 S，S 的 key 4 = sha256(SHA256SUMS)
```
先開機章，後更新章。更新章涵蓋 `boot.sig`，所以沒有人能在不破壞更新章的情況下把 `boot.sig` 換成另一把鑰匙簽的。開機鑰匙與 K 是兩把（`security-architecture.md` §2）。

防降版的分工：開機章不擋舊版（prior art A.7）；擋舊版的是既有的三處：更新清單的 key 6 / key 7、rom 裡的版本下限、SL-7 規則 3 停用低於下限的舊槽。本設計不新增防降版機制。v2.3 還缺的一塊是「重燒舊版卡」（#115、#505）。

### 2.5 誰簽、在哪裡簽（v2.0）

- 開機簽章的開發鑰匙：公開放在 firmware repo（決定 1c）。CI 用 `rpi-eeprom-digest` 產生 `boot.sig`（RSA-2048，prior art A.1）。檔名與註解寫明「任何人都能簽，不是信任的依據」。
- 簽章指令做成可抽換的介面（一支腳本：輸入 `boot.img`，輸出 `boot.sig`），之後換成量產鑰匙或 HSM 不必改流水線（prior art D，Raspberry Pi 自己的做法）。
- `SOURCE_DATE_EPOCH` 固定成 firmware 的 `version.date`，讓 `boot.img` 與 `boot.sig` 的 `ts:` 可重現。
- CI 的 gate：`boot.sig` 能用公開的開發公鑰驗過 `boot.img`；換一個位元組就驗不過（負對照）；`boot.img` 裡有兩個 cmdline 檔、沒有 `cmdline.txt`、config.txt 有兩段條件、distroconfig 的 `[pi4]` 段是最終值。

### 2.6 不做的（寫明）

- 不在節點上驗 `boot.sig` 的 RSA（第二級）。節點對 `boot.sig` 只做一件事：照 `SHA256SUMS` 讀回比對，和 `boot.img` 一樣。
- 不做 dm-verity（#109 的 kernel 設定還沒進來）。#405 內文第 3 項「dm-verity root hash 納入簽章範圍」的位置已經留好：根雜湊會寫在 `cmdline-a.txt` / `cmdline-b.txt`，那兩個檔在 `boot.img` 裡。實作留給 #109 之後。
- 不支援同一張卡上新舊格式的槽混用（§4 的遷移）。
- 不動 Pi 3 的路（bcm2710 已不在支援名單，擁有者 2026-12-12）；`batman-slot` 裡 pi3 的分支不刪，`format=2` 的更新包在 pi3 佈局上拒絕。

## 3. 流程

### 3.1 寫入一個槽（`batman-slot` 的 `stage-root` / `apply` / `write`）

目標槽 T 一定不是執行中的槽（既有的 precheck）。順序：

| # | 步驟 | 今天的對應 |
|---|---|---|
| 1 | 清 tryboot 旗標並讀回 | 同（`disarm_tryboot`） |
| 2 | 外層寫 `BATMAN-BAD`（原因：寫入中） | 同 |
| 3 | 外層刪 `boot.img`、刪 `boot.sig`、刪 `BATMAN-VERIFIED`、刪殘留的 `boot.img.new` / `boot.sig.new`；sync；讀回確認 `boot.img` 不在 | 今天是把 cmdline 指向不存在的 root |
| 4 | 清 root 的開頭、寫 `root.squashfs` | 同（`clear_root`、dd 或串流） |
| 5 | 外層寫 `boot.sig.new`、`boot.img.new`；sync；清快取 | 今天是逐檔 `cp` |
| 6 | 不經快取讀回三樣（root、`boot.img.new`、`boot.sig.new`）比對 `SHA256SUMS` | 同（逐檔） |
| 7 | 不符 → 刪兩個 `.new`、留 `BATMAN-BAD`（原因：驗證失敗）、清旗標、rc 13 | 同 |
| 8 | 相符 → `boot.sig.new` 改名成 `boot.sig`；sync | — |
| 9 | **`boot.img.new` 改名成 `boot.img`；sync；讀回確認在** ← 槽從此可開 | 今天是寫回真的 cmdline |
| 10 | 刪 `BATMAN-BAD`；sync；確認不在 | 同 |
| 11 | 寫 `BATMAN-VERIFIED` = `<sha256(SHA256SUMS)> <boot_id>` | 同 |

第 9 步是唯一讓槽變成可開的一步，而且在它之前三樣東西都已讀回驗過。第 8 步先於第 9 步：槽可開的那一刻 `boot.sig` 已經就位（第三級打開驗章後，不會有「有 img 沒 sig」的可開槽）。

### 3.2 停用另一槽（SL-7 規則 3）、驗證失敗

都改成同一個動作 `invalidate_slot`：寫 `BATMAN-BAD`（帶原因）→ 刪 `boot.img` → sync → 讀回確認不在。`boot.sig` 留著無害（沒有 `boot.img` 開機程式不會看它）；下一次寫入的第 3 步會清。

### 3.3 設旗標、認定、退回、試另一槽

`arm`、`commit`、`rollback`、`tryboot-other`、`boot-tidy`、`is-trial` 的邏輯不變。它們今天用來判斷「這個槽是不是真的可開」的檢查（`batman-slot:807` 比對 cmdline 的那一行）改成：外層有 `boot.img`、沒有 `BATMAN-BAD`。`autoboot.txt` 的寫法不變。

## 4. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 燒新卡、第一次開機 | 兩槽外層放散檔 | `build-gpt-ab-card.sh` 兩槽外層放 `config.txt`（一行）+ `boot.img` + `boot.sig`；p1 另放 `autoboot.txt`、`ab.good` | T1 卡片不變式（離線，loop）；T2 真機第一次開機兩槽各開一次，`/proc/cmdline` 的 `batman_slot` 與 root 對得上 |
| 一般開機 | 開機程式讀外層散檔 | 讀外層 config.txt → 載 `boot.img` → 依 `boot_partition` 選 cmdline | T2 |
| 正常關機、重開 | — | 不變（`batman-reboot` 指定分割區重開） | T3 重開 20 次都回到認定的槽 |
| 更新（新 → 新） | §1 | §3.1 | T4 離線：寫入後外層與 root 的內容；T5 真機 OTA 來回各一次 |
| 更新中斷電 | 槽留在「cmdline 指向不存在的 root + BAD」 | 槽留在「沒有 boot.img + BAD」 | T6 中斷表每一列（離線，故障注入）；T7 真機隨機斷電 50 次（#114 的治具） |
| 試用失敗退回 | 一次性旗標，回預設槽 | 不變 | T5 |
| 退回上一版（`rollback`） | SL-7 規則 1 | 不變；另一槽要有 `boot.img`、沒有 BAD | T8 |
| **舊格式 → 新格式的更新** | — | **不支援，拒絕**：舊節點對 `format=2` 的更新包回 rc 13（`batman-slot:609`），App 路徑先被 key 7 擋（reason 4）。節點換新格式只能重燒卡 | T9 負對照：舊版 `batman-slot` 對新更新包 rc 13、目標槽沒有被寫成可開 |
| **新格式 → 舊格式的更新（降版）** | — | **拒絕**：新 `batman-slot` 只收 `format=2`（rc 13）；另有版本下限 | T10 |
| 同一張卡新舊槽混用 | — | **不會發生**（上兩列都拒絕，新卡兩槽都是新格式）。新 `batman-slot` 遇到外層沒有 `boot_ramdisk=1` 的槽 → 視為不可用（`bootinfo` 回錯、不設旗標、不退回到它） | T11 |
| 當機、當機迴圈 | `panic=10` 重開；已認定的槽當機迴圈是既有殘餘（#401、#402） | 不變 | 不在本單 |
| 開錯槽（開機程式沒照 autoboot） | `95-batman-storage` 修正重開，上限 2 次 | 不變。落到被停用的槽時：今天等核心 panic，之後開機程式層就略過（A1） | T12（需要 A1 的結果） |
| EEPROM 更新 | 不在 A/B 分割區上做（#133） | 不變；`batman-slot` 的 EEPROM 下限警告改成 §5 A1 驗出來的版本 | T13 |
| 每個相依元件重啟（restart of each dependency）：helper 在寫入中途重啟 | 孤兒的 `batman-slot` 持鎖寫完或被殺；新的 helper 讀 `bootinfo` 遇 rc 14 就 60 秒後重讀（`node/update.go:38`） | 不變。寫到一半被殺留下的是 S0 或「可開 + BAD」（§9），新的 helper 讀到 `bad=1` | T6、L1 |
| provd 重啟 | 不持有槽的任何狀態 | 不變 | 既有 |
| 相依元件在跑但不回應：`batman-slot` 卡住（例如卡的 I/O 卡住） | helper 逾時後回 `E_BUSY` / 失敗；槽鎖還被佔著 | 不變；持續期間 App 看到既有的「節點忙碌」，直到那個行程結束或重開 | 既有的逾時測試 |
| 支援的平台 | Pi 4；Pi 3 已不支援 | 只有 Pi 4（bcm2711）。CM4 同一顆 SoC，v2.3 沿用 | — |

**遷移（擁有者 2026-12-12 決定）：不做就地轉換，節點換新格式一律重燒卡；新舊更新包互相拒絕。** 這個決定只適用到 v3.0 之前：節點發出去之後再改開機分割區的格式，就必須做就地轉換，所以這一版的格式要一次定對（§5 的假設要先在真機驗過）。重燒 47ee、6c89 排在成果二 ⑧ 跑完、`batman-v2.0-2` 打 tag 之後，和換根金鑰合成同一次（與 #255 的 session 講定，2026-12-12）。當初的理由：理由：現場沒有節點（v3.0 前不佈署），實驗台只有兩台；就地轉換等於讓舊映像去寫一種它不認識的佈局，是整個設計裡最危險的一段，而它只會被用兩次。成果二換協定時用的是同一個原則（一次換完，不做新舊並存）。代價：47ee 與 6c89 要在成果二 ⑧ 之後重燒才會是新格式。

## 5. 假設與證據

| # | 假設 | 證據 | 狀態 |
|---|---|---|---|
| A1 | Pi 4 上，外層 `config.txt` 寫 `boot_ramdisk=1` 而沒有 `boot.img` 時，開機程式放棄這個槽並 walk 到另一槽；一般開機、tryboot、該槽是第 1 分割區三種情況都是 | 類比：#133 destructive 1/2（散檔、沒有 start4.elf）；release notes 2026-02-23 | ❓ **沒在 boot_ramdisk 下驗過，要真機**。驗不過 → §2.2 的退路 |
| A2 | 沒燒 OTP、沒設 `SIGNED_BOOT` 的 Pi 4 會從 `boot.img` 開機，不檢查 `boot.sig` | prior art A.2（兩個獨立的官方來源） | 文件有，真機沒驗 |
| A3 | `boot.img` 裡的 config.txt 可以用 `[boot_partition=N]` 配 `cmdline=` 選檔，N 與 autoboot 的號碼一致（A = 1、B = 2） | prior art A.5；今天的號碼：`batman-slot:36-37` | 文件有，真機沒驗 |
| A4 | tryboot 配 `tryboot_a_b=1` 在外層是 `boot_ramdisk=1` 時照常切分割區 | prior art A.5（從 ramdisk 載入時 `tryboot_a_b` 隱含為 1） | 文件有，真機沒驗 |
| A5 | 手上的 EEPROM 版本支援以上全部（至少 2022-12-01；A1 要 2026-02-23 之後） | #133 留言：實驗台是 2026-09-23 | 舊紀錄，要重讀現值 |
| A6 | FAT 同目錄 rename 在斷電下只會是舊名或新名 | 既有的 `autoboot.txt` 寫法靠它（`batman-slot:380-390`）；v1.6 斷電 110 次沒壞 | 有真機統計，不是保證 |
| A7 | `start4.elf` 夠新、支援 ramdisk | 開機程式會自己檢查，不支援就停（prior art A.2） | 要真機 |
| A8 | `boot.img` 約 30–60 MB 時開機多花的時間可接受 | prior art A.1：驗章時約每 9 MB 多 3.5 秒；不驗章時沒有數字 | ❓ 要量（T2 記開機時間） |
| A9 | 外層分割區放得下「舊 `boot.img` 已刪 + 新 `boot.img.new`」；不需要同時放兩份 | §3.1 第 3 步先刪後寫 | 設計保證；T1 檢查分割區大小 |
| A10 | 舊節點拒絕新更新包 | `batman-slot:609`、`updwork.go:669` | 已查證原始碼；T9 |

A1–A5、A7、A8 都要一台可以重燒的 Pi 4。**在它們驗過之前，本設計不能凍結。**

## 6. 擁有權

| 資源 | 唯一的寫入者 | 讀的人 |
|---|---|---|
| 槽外層的 `boot.img`、`boot.sig`、兩個 `.new`、`BATMAN-BAD`、`BATMAN-VERIFIED` | `batman-slot`（持槽鎖） | 開機程式；`batman-slot bootinfo` |
| 槽外層的 `config.txt`（一行） | 燒卡工具，之後沒有人 | 開機程式 |
| `boot.img` 的內容 | 建置（CI） | 開機程式、start4.elf、核心 |
| `boot.sig` | 簽章步驟（CI 的開發鑰匙；之後的量產簽章站） | 第二級：只被當成一個要比對雜湊的檔。第三級：開機程式 |
| p1 的 `autoboot.txt`、`ab.good`、`BATMAN-TRYOTHER` | `batman-slot`（不變） | 開機程式；`halow-status`；`95-batman-storage` |
| root 分割區 | `batman-slot` / sysupgrade stage 2（不變） | 核心 |

**不再寫外層的人**：`92-batman-ramoops-fix`（今天改 `distroconfig.txt`）。它在新格式下不做任何事（外層沒有 `distroconfig.txt`），設定改由建置保證。兩個寫入者變成一個。

## 6a. 契約

| 介面 | 寫 / 讀 | 格式與有效期 | 缺、舊、壞 | 誰寫得到 |
|---|---|---|---|---|
| 外層的 `boot.img`（檔名在不在 = 槽可不可開） | `batman-slot` / 開機程式；`batman-slot` 自己（`arm`、`rollback`、`tryboot-other`、`bootinfo`） | 存在即有效；內容一律是讀回驗過的（§3.1） | 不在 → 開機程式略過這個槽（A1）；`batman-slot` 的各指令拒絕（fail-closed） | root（外層只有 root 掛得起來、寫得到） |
| 外層的 `boot.sig` | 簽章步驟產生、`batman-slot` 放 / 第二級沒有人讀內容（只比對雜湊）；第三級：開機程式 | `rpi-eeprom-digest` 的文字格式（prior art A.1） | 第二級：不在或壞了不影響開機（A2）；更新寫入時雜湊不符 → rc 13 | root |
| 外層的 `config.txt`（一行 `boot_ramdisk=1`） | 燒卡工具 / 開機程式、`batman-slot`（判斷這個槽是不是新格式） | 固定內容 | 沒有這一行 → `batman-slot` 視為不認識的格式：`bootinfo` rc 18，不設旗標、不退回到它 | root |
| `boot.img` 裡的 `config.txt`、`cmdline-a.txt`、`cmdline-b.txt` | 建置 / start4.elf、核心；`bootinfo`（唯讀掛載） | 建置時固定；CI gate 檢查兩段條件與兩個 cmdline 檔 | 開機程式給了 1、2 以外的號碼 → 沒有 cmdline → 核心沒有 root → panic → 回預設槽（fail-closed） | 建置；節點上要 root 才換得掉整個 `boot.img` |
| `boot.img` 裡的 `distroconfig.txt` | 建置 / start4.elf；helper 的 `BootConfigSectionsOK`（經 `bootinfo`） | 同上；上限 64 KiB | `bootinfo` 讀不到 → rc 18 → helper 回 false（fail-closed：藍牙相關檢查不放行） | 同上 |
| `batman-slot bootinfo` 的 stdout | `batman-slot` / helper（`node/update.go:100-120`） | `verified=`、`bad=`、`bootcfg=`、`--`、distroconfig 全文。**欄位名不變**；`bootcfg=` 的值改成 `sha256(boot.img)`，槽 S0 時是 `-` | 缺任何一欄 → helper 當成讀不到（既有） | — |
| 更新包的 `metadata` 的 `format=` | `build-ab-payload.sh` / `batman-slot`（precheck）、sysupgrade 的檢查 | 一行 `format=2` | 沒有、或不是 2 → rc 13（新節點拒絕舊包） | 建置；更新包整體受更新章保護 |
| 更新包的 `SHA256SUMS` | `build-ab-payload.sh` / helper 的 worker、`batman-slot` | 恰好三行：`boot.img`、`boot.sig`、`root.squashfs` | 多一個、少一個、別的名字 → 拒絕（rc 13；worker 的原因碼 11） | 同上 |
| 更新清單 key 7、key 8、key 9 | `signrel.py` / `release-sign.sh`；節點的 `release.Decide` | §2.3 | key 7 不符 → reason 4；key 8 省略 = 不檢查（規格既有）；key 9 與實際大小不符 → 既有的拒絕 | 持有 K 的人 |
| CI 產物（`boot.img`、`boot.sig`、`root.squashfs`、`sha256sums`） | firmware 的 CI / 擁有者的電腦上的 `release-sign.sh` | Actions artifact，保留 5 天（`build-firmware.yml`） | 過期或抓不到 → 不能簽，重跑建置；雜湊與 CI 紀錄不符 → 拒簽 | 能合併 firmware PR 的人（B14 的上游） |

**每個讀者的測試**：開機程式 → T2、T12（真機）；`batman-slot` 各指令 → T4、T6、T8、T11；helper 讀 `bootinfo` → T15（用真的 `batman-slot` 輸出餵 Go 的解析，不是手寫的字串）；節點讀更新清單 → 既有的 `release` 單元加 key 8 省略、key 9 新意思的案例；`release-sign.sh` 讀 CI 產物 → 它自己的測試（發版工具那一批）。沒有測試的讀者：無。

## 6b. 指令 × 欄位

| 指令 | 外層 `boot.img` | `boot.sig` | BAD | VERIFIED | root 分割區 | `autoboot.txt` | tryboot 旗標 |
|---|---|---|---|---|---|---|---|
| `stage-root` / `apply` / `write`（改） | 刪 → 寫 `.new` → 改名 | 同左 | 寫 → 清 | 清 → 寫 | 清 → 寫 | 不寫 | 清（`apply` 最後設） |
| `invalidate_slot`（改；驗證失敗、SL-7 規則 3） | 刪 | 不碰 | 寫 | 不碰（沒有 `boot.img` 時它沒有意義；下次寫入會清） | 不碰 | 不寫 | 不碰 |
| `arm`（改檢查） | 讀（要在） | 不碰 | 讀（要不在） | 讀（要是這次開機） | 不碰 | 讀 | 設 |
| `commit`、`rollback`、`tryboot-other`（改檢查） | 讀 | 不碰 | 讀 | 不碰 | 不碰 | 寫（`tryboot-other` 不寫） | `tryboot-other` 設 |
| `bootinfo`（改） | 讀（唯讀 loop 掛載） | 不碰 | 讀 | 讀 | 不碰 | 不碰 | 不碰 |
| `boot-tidy`（不改邏輯） | 經 `invalidate_slot` | — | — | — | 不碰 | 不寫 | 不碰 |

沒有秘密欄位；沒有任何欄位來自網路上未驗證的輸入（更新包先過更新章）。每個寫入都可以用再一次成功的更新復原；`invalidate_slot` 不可自行復原（要一次更新），這是既有行為。

## 6c. 功能 × 功能

| 和誰 | 會不會衝突 | 處理 |
|---|---|---|
| OTA 試用與 autocommit | 不衝突：autocommit 只看執行中的槽與 `is-trial`，都不讀外層的 `boot.img` | 不改 |
| SL-7 規則 3（停用低於下限的舊槽） | 改用新的 `invalidate_slot`；規則的條件不變 | §3.2 |
| SL-7 `tryboot-other`（判定失敗時試另一槽一次） | 八項檢查裡「另一槽可開」的判斷改成看 `boot.img` 與 BAD | §3.3 |
| 擁有者恢復出廠（#255 ⑦） | 它不碰槽的外層（查 `255-owner-reset` 的設計：只動 R 與 p6） | 不衝突；#133 留的「恢復出廠時把另一槽標成不可開機」若之後要做，用同一個 `invalidate_slot` |
| 「設定後不重開」（#255 進行中，設計 v3） | 它的檔都在 RUNDIR 與 `/etc/config`，不碰開機分割區 | 不衝突；`batman-slot` 是共用的檔，改之前把介面給 #255 的 session 看 |
| 維護模式與 OTA 閘門（SL-3 / SL-7 §4.3） | 閘門在寫入之前，和外層格式無關 | 不改 |
| `92-batman-ramoops-fix` | 新格式下外層沒有 `distroconfig.txt` → 它 `exit 0` | 從映像拿掉這支，設定改由建置保證；CI gate 檢查 |
| 開錯槽的自我修正（`95-batman-storage`、`batman-reboot`） | 讀裝置樹與 `autoboot.txt`，不讀槽的內容 | 不改 |
| `ab-selftest.sh --destructive`、DV 的槽單元 | 它們靠改名外層的 start4.elf、清 root 開頭來製造壞槽 | 改寫：壞槽 = 刪外層的 `boot.img`（對應 A1）與清 root 開頭（退路的那一種）兩種都留 |
| #109（dm-verity）、#115（v2.3 強制） | 之後的工作，會沿用這個格式 | 根雜湊的位置已留（§2.6）；v2.3 只加 EEPROM / OTP 與量產鑰匙 |
| #401、#402、#404（v2.5） | 它們要讀槽的狀態 | 讀 `bootinfo`，介面不變 |

## 6d. 節點狀態圖對照

對照 `lifecycle-states.md`（節點的基準狀態圖）。本單不新增節點狀態、不新增轉換。

| 節點狀態 | #405 做什麼 | 擁有者看到什麼 |
|---|---|---|
| 未上電 → 開機中（初始狀態） | 開機程式改成從 `boot.img` 載入；落到哪一槽的規則不變 | 開機時間可能變長（A8，要量） |
| F1 未認領 | 不變 | 不變 |
| F3 已認領、F4 成員 | 更新寫入的步驟換成 §3.1 | 更新的畫面與原因碼不變 |
| F5 凍結 | `tryboot-other` 判斷「另一槽可開」的方式換了 | 不變 |
| F6 恢復原廠中 | 不碰 | 不變 |
| 試用槽（S-slot） | 不變 | 不變 |
| S-ota（維護模式中的更新） | §3.1 | 不變 |
| 開錯槽 | 落到 S0 的槽時，開機程式層就略過（A1） | 比今天少等一段（A1 成立時） |
| T15 OTA、T23 擋舊槽 | 規則不變，動作換成新的 `invalidate_slot` | 不變 |

## 6e. DFD 與信任邊界

沿用 `255-threat-model.md` 的編號。

- **B14（發行流程 ↔ 節點）、F14（更新機隊節點的軟體）**：更新包的內容物改了（三個檔），簽章與授權的鏈不變。B14 的上游多一步「開機簽章」，它在 CI 裡、用公開鑰匙，不是信任的來源。
- **B8（卡 / 實體）**：外層多了 `boot.img`、`boot.sig`。拿到卡的人能做的事不變（L9）。
- 新的資料流都在節點內、root 之間：F-405a helper 的 worker → `batman-slot write`（更新包目錄，已過更新章）；F-405b `batman-slot` → 外層（三個檔與標記）；F-405c `batman-slot bootinfo` → `boot.img`（唯讀 loop 掛載，讀 `distroconfig.txt`）；F-405d `bootinfo` 的 stdout → helper。
- 節點外的新資料流：F-405e CI → 擁有者的電腦（建置產物，經 GitHub；簽之前比對雜湊）。
- 沒有新的網路入口、沒有新的 socket、沒有新的動詞。provd（非特權）碰不到上面任何一條。

## 6f. STRIDE

| 元件 / 資料流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| 外層的 `boot.img` / `boot.sig`（B8） | 第二級不驗章：放一個別人做的 `boot.img` 照開。**不宣稱擋得住**（L9；v2.3 #115） | root 或拿到卡的人可以換（S-A） | 寫入記 otalog（既有） | 無秘密（內容是公開的映像） | 刪掉 `boot.img` 讓槽不可開：要 root；兩槽都刪 = 節點開不起來，和今天改壞兩個 cmdline 相同 | 不提供比 root 更多的東西 |
| 更新包（B14、F14、F-405a） | 更新章不變（R → K） | `SHA256SUMS` 的名字固定三個，其他拒絕（比今天嚴）；`boot.sig` 被更新章涵蓋，換不掉 | 既有 | 無秘密 | 大小由 key 3、key 9 限制（既有） | 更新權不等於 root（R115）：更新包能寫進外層的只有兩個固定檔名，寫不到 `autoboot.txt`、`config.txt`、標記 |
| `bootinfo` 的 loop 掛載（F-405c） | — | 映像來自已驗的更新包或燒卡；有 root 的人可以放惡意的 FAT 映像給核心解析，但他已是 root | — | 只讀出 `distroconfig.txt`，上限 64 KiB | 掛載失敗 → rc 18，helper fail-closed；逾時由 helper 既有的限制管 | 在 helper 的私有命名空間、唯讀、`nosuid,nodev,noexec` |
| CI 的開機簽章與產物（F-405e） | 開發鑰匙公開，任何人都能簽：設計上它不是身分 | CI 被動手腳 → 產物被換：擁有者簽更新章前比對雜湊與 CI 紀錄（決定二）；可重現的 `boot.img` 讓第二個人能重算 | CI 的 run 紀錄 | 無秘密（CI 沒有任何私鑰以外的秘密；開發私鑰是公開的） | CI 停擺 → 不能出版：#534 的偵測 | 能合併 firmware PR 的人決定映像內容：既有的信任（R39） |
| 新舊格式互拒（F14） | — | — | — | — | 舊節點收到新包只會被拒絕，不會被寫壞（rc 13）；反之亦然 | 不能用舊格式的包繞過版本下限：下限檢查在格式檢查之外獨立存在（SL-7 規則 4） |

## 7. 機制狀態機與閉環檢查

**儲存的值**（槽層級，每個槽各一份，都在該槽的外層或分割區上，持久）：

| 值 | 寫入者 |
|---|---|
| `boot.img` 這個檔名在不在 | `batman-slot` |
| `BATMAN-BAD` 在不在（內容是原因） | `batman-slot` |
| `BATMAN-VERIFIED`（哪一份更新包、哪一次開機驗的） | `batman-slot` |
| root 分割區的內容 | `batman-slot` / stage 2 |

節點層級的值不變（SL-7 §8a）：`autoboot.txt` 的 `[all]`、`BATMAN-TRYOTHER`、開機程式的 tryboot 旗標（一次性）、RUNDIR 的判定、p6 的 `ota-armed.mesh`。

**初始狀態：未上電。** 上電 → 開機中 → 依 `autoboot.txt` 與 tryboot 旗標落到某一槽 → 那一槽是 S1/S2 就開，是 S0 就被開機程式略過（A1）。槽層級的圖也從「新卡（還沒燒）」這個初始狀態畫起。

**節點層級的狀態圖不變**：仍是 SL-7 的六個狀態（`255-sl7-state-diagram.svg`），本單不新增狀態、不新增箭頭。改的是其中一個條件的定義：「這個槽可開」從「cmdline 指向真的 root」變成「外層有 `boot.img`」。

**槽層級**（本單畫的；一個槽的狀態 = 上面四個值）：圖在 `405-slot-states.svg`。

| 狀態 | `boot.img` | BAD | VERIFIED | 開機程式看到它 |
|---|---|---|---|---|
| S0 不可開 | 無 | 有 | 無 | 略過，walk 到另一槽（A1） |
| S1 可開、這次開機驗過 | 有 | 無 | 這次開機 | 可開 |
| S2 可開、較早驗過 | 有 | 無 | 較早的開機，或無（新卡） | 可開 |

「寫入中」「驗證失敗」「被 SL-7 停用」三者儲存的值都是 S0，只有 BAD 裡的原因文字不同，所以是同一個狀態。「已設旗標」「試用中」「已認定」是節點層級的值，不是槽的狀態。

| 從 | 條件 / 動作 | 到 |
|---|---|---|
| （新卡） | 燒卡 | S2 |
| S1、S2 | [開始寫入這個槽] / §3.1 第 1–3 步 | S0 |
| S1、S2 | [SL-7 規則 3：這個槽的版本低於下限] / §3.2 | S0 |
| S0 | [寫入完成且三樣讀回相符] / §3.1 第 8–11 步 | S1 |
| S0 | [寫入失敗、驗證不符、中斷] / 無 | S0 |
| S1 | [重開] / 無 | S2 |
| 任何 | [斷電] | 同一個狀態（值都是持久的；寫到一半見 §9） |

條件互斥且涵蓋：從 S0 出去只有「完成且相符」與「其他」；從 S1/S2 出去只有「被寫入」「被停用」「什麼都沒發生」。

**閉環檢查**

| 圈 | 靠什麼停 | 上限 |
|---|---|---|
| S0 → 寫入 → 失敗 → S0 | 每一圈要有人或 App 再發起一次更新；節點不會自己重試 | 由人決定 |
| 開機落到 S0 的槽 → 開機程式 walk → 另一槽 | 另一槽可開就停在那裡（A1）；`95-batman-storage` 的修正重開有上限 2 次（既有） | 既有；A1 成立時比今天少一段 panic |
| S2 → 停用 → S0 → 下次更新 → S1 → S2 | 每一圈要一次更新 | 由人決定 |
| SL-7 既有的圈 | SL-7 §8a | 不變 |

**死路**
- **兩個槽都是 S0**：節點開不起來。怎麼到：執行中的槽不會被 `batman-slot` 設成 S0（precheck 拒絕寫執行中的槽；規則 3「絕不對 `[all]` 指向的槽動作」），所以要兩次獨立的損壞，或卡壞了。出路：重燒卡。和今天相同（今天是兩槽 cmdline 都指向不存在的 root）。
- **A1 不成立時**，落到 S0 的槽會卡在開機程式（閃燈），要拔電。這就是 A1 要先驗的原因；退路在 §2.2。

**這一輪畫出來的問題與改法**
1. 第一版把「刪舊 `boot.img`」放在「寫新的」之後，外層會同時有兩份，bootA 分割區可能放不下。改成先刪後寫（§3.1 第 3 步），代價是寫入期間這個槽沒有任何可開的內容；它本來就不該被開（今天也是）。
2. 第一版只改名 `boot.img`，`boot.sig` 直接覆寫。第三級打開驗章後，斷在兩者之間會留下「新 img 配舊 sig」的可開槽，開機程式驗不過；而 2026-09-23 的 EEPROM 對「boot.img 在但失敗」可能卡住。改成 sig 先就位、img 最後改名（第 8、9 步）。
3. `92-batman-ramoops-fix` 是外層的第二個寫入者，新格式下它會找不到檔而安靜跳過（`exit 0`），但 `BootConfigSectionsOK`（§8）還在讀那一段 → 會永遠是 false。改法寫在 §8。

## 8. 依賴元件在每個狀態做什麼

| 狀態 | 依賴的元件 | 在這個狀態持續期間它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 另一槽 S0 | 開機程式 | 設了 tryboot 也不會開它（不會設：`arm` 拒絕）；開錯槽落到它時略過（A1） | 無 | 下一次成功的更新 | T12 |
| 另一槽 S0 | `batman-slot`：`arm`、`rollback`、`tryboot-other` | 拒絕（有 BAD 或沒有 `boot.img`） | App：更新失敗的原因碼（既有）；`halow-status`：另一槽停用與原因（既有文字） | 同上 | T8、T11 |
| 另一槽 S0 | helper 的 worker（`updwork.go`） | `bootinfo` 回 `bad=1`；`update.apply` 拒絕 | App 既有的畫面 | 同上 | T4 |
| 另一槽 S0 | `batman-autocommit` | 不受影響（它只看執行中的槽） | — | — | 既有 |
| 另一槽 S0 | `halow-status`、診斷包 | 顯示另一槽不可用與 BAD 的原因 | 這一行 | — | T14 |
| 任一槽 S1/S2 | helper：`BootConfigSectionsOK`（藍牙要用的 `[pi4]` 設定在不在，`updwork.go:967-985`） | 今天讀 `bootinfo` 印出的外層 `distroconfig.txt`。**新格式下外層沒有這個檔** → 改成：`bootinfo` 把 `boot.img` 唯讀掛起來（loop），印出裡面的 `distroconfig.txt`；`bootcfg=` 改成 `sha256(boot.img)` | 不變（藍牙可用與否） | — | T15；❓ 節點上能不能 loop 掛 FAT 映像要查（A11） |
| 任一槽 | `95-batman-storage` 的開機紀錄（讀 `autoboot.txt`、裝置樹） | 不變（那些都不在 `boot.img` 裡） | — | — | 既有 |
| 任一槽 | `ab-selftest.sh`、DV 的槽相關單元、`ab-card-invariants.sh` | **測試工具本身要改**：它們會改 cmdline、改名 start4.elf、檢查 `rootwait=` 在外層的 cmdline 裡。新格式下這些檔在 `boot.img` 裡 | — | — | 這些工具的改版列在追溯表 |
| 任一槽 | `build-gpt-ab-card.sh`、`flash-card.*`、`build-ab-payload.sh`、firmware 的 `build-firmware.yml`（A/B payload 那一步）、`signrel.py`、`release-sign.sh`（還沒寫） | 產生與消費新格式 | — | — | T1、T4、CI gate |

A11：節點的核心有沒有 loop 裝置、busybox 的 mount 能不能 `-o loop,ro` 掛 vfat 映像。查不到就改成建置時把 `distroconfig.txt` 的雜湊另寫一個小檔放外層；先查。

## 9. 中斷表

§3.1 的寫入。「中斷」包含：斷電；`batman-slot` 被 TERM / INT / HUP / PIPE 結束；sysupgrade stage 2 被殺；呼叫者（helper）逾時；另一個 `batman-slot` 被啟動（槽鎖擋住，rc 14）。留下的東西除了儲存值，還有：槽外層的掛載（`/mnt/slotboot.$$`）、槽鎖、`.new` 檔。

| 做完這一步之後中斷 | 外層留下 | 槽的狀態 | 下次開機 / 下次執行 |
|---|---|---|---|
| 1 清旗標 | 舊內容完整 | S1/S2（舊版，可開） | 沒事發生；重新更新即可 |
| 2 寫 BAD | 舊 `boot.img` + BAD | 值的組合「可開 + BAD」：開機程式仍會開它，但它不會被設旗標、不會被認定（`commit` 拒絕 BAD）。和今天第 2 步之後相同（今天 cmdline 與 BAD 是同一個函式裡先後兩次寫） | 下一次寫入從頭來 |
| 3 刪 `boot.img` | BAD、沒有 `boot.img` | S0 | 開機程式略過；重新更新 |
| 4 寫 root（任何一點） | 同上；root 半寫 | S0 | 同上 |
| 5 寫 `.new`（任何一點） | BAD、半個 `.new` | S0（開機程式不認 `.new`） | 下一次寫入的第 3 步清掉 `.new` |
| 6、7 驗證 | 同上 | S0 | 同上 |
| 8 改名 sig | BAD、`boot.sig`、`boot.img.new` | S0 | 同上 |
| **9 改名 img** | BAD、`boot.img`、`boot.sig`，三樣都驗過 | 「可開 + BAD」：內容是對的，但不會被設旗標 | **重新更新**（多做一次，不會錯）。不在開機時自動補完：開機時無法重驗這一份是哪個更新包 |
| 10 刪 BAD | 沒有 VERIFIED | S2（可開、未記錄驗證） | `arm` 要求這次開機的 VERIFIED → 拒絕 → 重新更新 |
| 11 寫 VERIFIED | 完整 | S1 | 可以設旗標 |

每一列都落在「再做一次」或「安全停住」，沒有「記成做完但其實沒做完」：VERIFIED 最後寫，而且綁這次開機的 boot_id。

掛載與鎖：`batman-slot` 在 helper 的私有掛載命名空間裡跑（`update.go:29`），行程結束掛載就消失；槽鎖是 flock，行程結束就放（`254-p3-impl.md` §3.7.3）。sysupgrade stage 2 的路徑沒有私有命名空間，但 stage 2 之後一定重開。`.new` 檔由下一次寫入的第 3 步清。

## 10. 跨元件對話（階梯圖）

本單改的對話只有一段：**helper 的 worker ↔ `batman-slot`**（`write`、`bootinfo`）。App ↔ provd ↔ helper 的對話（`update/*`）內容與順序不變，更新包對它們是不透明的位元組。圖在 `405-ladders.mmd`。

每一張階梯的最後一欄是對話結束時的核對（end-of-conversation check）：每一方停在自己狀態圖的哪個狀態，以及它對另一方的認知和事實是否一致。

| 階梯 | 線上的限制 | 畫了哪些情況 | 對話結束時：各方的狀態，以及它相信的對照事實 |
|---|---|---|---|
| L1 worker → `batman-slot write` | helper 等 `batman-slot` 的逾時（`node/update.go` 的 `tWrite`）；槽鎖一次一個（rc 14，`254-p3-impl.md` §3.7.3）；外層分割區的大小 | 成功；驗證不符而拒絕（rc 13）；鎖被佔（rc 14）；`batman-slot` 不回（被殺或卡住 → 逾時）；helper 在對話中途重啟 | 成功：worker 認為槽已驗證（記下這份更新包的雜湊），實際是 S1 → 一致。rc 13：worker 認為沒寫好，實際是 S0 → 一致。逾時或 helper 中途重啟：worker 沒有任何紀錄，等於認為「不知道」；實際是 S0、「可開 + BAD」或（極少）S1。它下一步一定先讀 `bootinfo`，以實際的值為準，不沿用記憶 → 不會把沒驗過的槽當成驗過 |
| L2 worker → `batman-slot bootinfo` | `bootinfo` 的逾時；只解析 stdout（`cmd/batman-provhelper/update.go:123`）；`distroconfig.txt` 上限 64 KiB（`batman-slot:835`）；讀不到時 600 秒後才重讀、鎖被佔時 60 秒（`node/update.go:38-39`） | 槽 S1/S2（四欄齊全）；槽 S0（`bad=1`、`bootcfg=-`、沒有 distroconfig）；loop 掛載失敗而拒絕（rc 18）；不認識的格式（rc 18）；`batman-slot` 不回（逾時）；helper 中途重啟（快取消失，重讀） | worker 的快取認為的槽況 = 讀的那一刻實際的槽況。之後槽被另一個指令改了：寫入、設旗標、清旗標都經同一個 helper，做完會重讀（`254-p3-impl.md` §3.7.4），所以它認為的不會落後實際超過一個指令。唯一的例外是 sysupgrade 路徑（root 手動）改了槽：helper 的快取要到下一次 `update.check` 才更新；這是既有行為，期間 `arm` 自己會重驗實際的 VERIFIED，不靠快取 |
| L3 App → 節點 `update.check`，節點是舊格式 | 節點每條連線的頻率限制（既有，1 次/秒，#255 的 session 2026-12-12 提供；本單不改） | 舊節點收到 `format=2` 的清單：key 7 不符而拒絕（reason 4）；節點不回（既有的逾時畫面）；節點中途重啟（既有：App 重新交握） | App 認為「這個節點不能裝這一版」，實際上節點什麼都沒寫 → 一致。App 不會認為更新已開始 |

**信任邊界**：L1、L2 都在節點內、同一個信任區（root 的 helper 呼叫 root 的工具），不跨邊界。更新包本身跨邊界（App → 節點，`255-threat-model.md` 的更新通道）：惡意但格式正確的更新包這一種情況，由既有的更新章擋在 `write` 之前（worker 先驗 S 與 `SHA256SUMS`，`254-p3-impl.md` §3.7.5），本單沒有改這一段。新增的一點：`SHA256SUMS` 的名字白名單從「`boot/` 下的檔」變成恰好三個名字，其他名字一律拒絕（比今天嚴）。

## 11. 安全

**資產（assets）**：節點跑的是哪一個系統（對裝置的控制）；可用性（更新中斷不變磚）；鑰匙（開發開機鑰匙是公開的，不是資產；更新用的 K 與演練根不在本單）。資料：本單不碰使用者資料。

**保護什麼、給誰碰**：開機鏈的完整性。第二級**沒有新增任何強制**：拔卡改外層或 root 的人，今天能做的之後一樣能做。這要寫明，不要讓「有簽章」被讀成「已保護」。

| 行為者 | 第二級之後 |
|---|---|
| 遠端、沒有擁有者金鑰 | 不變：更新要擁有者授權加 R → K 的更新章 |
| 節點上的非特權行程 | 不變：外層與 root 都要 root 才寫得到 |
| 節點上的 root | 不變：可以換掉 `boot.img`（v2.0 的威脅模型不防有 root 的人，S-A 界線） |
| 拿到卡的人 | 不變：可以換掉任何東西。**v2.3 燒 OTP 後才擋** |
| 被攻陷的元件或租戶（compromised component or tenant）：provd 被攻陷 | 不變：provd 非特權，碰不到外層、root、`batman-slot`；它只能轉送已簽的更新包。容器裡的 payload 同樣碰不到（#98 的限制不變） |
| 實體取得（physical capture） | 同「拿到卡的人」：可以換掉任何東西；另外可以讀出 `boot.img`，但那是公開的映像，沒有秘密 |
| 供應鏈（CI 被動手腳） | 開機章用的是公開鑰匙，不提供保護；保護來自擁有者的電腦簽更新章之前比對 CI 產物的雜湊（決定二） |
| 我們自己的錯 | 見下面的負向測試 |

**攻擊面的變化**
- 減少：更新包裡可以寫進外層的檔名，從一類（kernel、dtb、overlays、start、fixup）變成固定的兩個。
- 新增：`bootinfo` 要 loop 掛載 `boot.img`（一個 FAT 映像）來讀 `distroconfig.txt`。這個映像的來源是通過更新章的更新包，或燒卡時放的；掛載是唯讀、在 helper 的私有命名空間。有 root 的人可以放一個惡意的 FAT 映像讓核心去解析，但他已經是 root。
- `boot.img` 裡沒有預設的 `cmdline.txt`：開機程式給出非預期的分割區號碼時 fail-closed。

**鑰匙**：開機開發鑰匙公開，不是秘密；不出現在任何信任判斷裡。量產鑰匙不在本單。prior art A.4 的事實（OTP 的鑰匙不能換、不能撤銷）寫回 `security-architecture.md` §11 V4。

**失敗方向**：寫入的每個中斷點都落在「槽不可開」或「可開但不會被選」（§9）。A1 不成立時的失敗方向是「卡在開機程式」，不是 fail-secure 的問題而是可用性，所以 A1 是凍結的前提。

**對應威脅模型的要求**（`255-threat-model.md` §9）：R77（經更新路徑的降版不能低於下限）——規則不變，新格式不提供繞過的路；R115（更新權不等於 root）——更新包能寫的檔名更少；R79（開發用的信任不得出現在客戶的映像）——**公開的開機開發鑰匙屬於這一類**：v2.3 換量產鑰匙時，建置要有一個檢查擋住「`rel` 映像的 `boot.sig` 是開發鑰匙簽的」，本單先把這個檢查寫成 CI gate 的一項（現在只會對 `rel` 通道生效）；R39（信任發行者，客戶如何驗證自己跑的東西）——可重現的 `boot.img` 是這一條的材料；R76（斷電或自動退回不留下修不好的狀態）——§9。L9（實體降版）與 T-SE7 不在本單。

**負向測試**（沒有這個改動就會失敗的）：T6（每個中斷點之後槽不可被設旗標）、T9（舊節點拒絕新更新包）、T10（新節點拒絕舊更新包）、CI gate 的「改一個位元組 `boot.sig` 就驗不過」、「`SHA256SUMS` 多一個名字就拒絕」。

## 12. 基準文件更新

| 基準 | 這份設計改什麼 |
|---|---|
| 節點狀態圖（`v20/state-layout/lifecycle-states.md` 與公開的對應檔） | 狀態與箭頭不改。「槽可開」的定義改一句；被停用的槽的行為由「核心 panic 後回來」改成「開機程式略過」（A1 成立時） |
| `255-sl7-slots.md` | §4.2「停用的做法」改成 §3.2；§8a 的那一圈「沒有確定上限」在 A1 成立時消失，寫回去 |
| `254-p3-impl.md` §3.7.1–§3.7.3 | 更新包格式、key 8 / key 9 的意思、`batman-slot` 的 boot 類白名單 |
| `storage-architecture.md` | 開機分割區的內容 |
| `255-threat-model.md` | 邊界與流程不改；更新通道那一段加一句「更新包內可寫進外層的名字固定為兩個」 |
| 安全架構（security architecture，`security-architecture.md`） | 要改三處：§3 金鑰表 M3 補「v2.0 的開機開發鑰匙是公開的，不是信任的依據」；§11 V4 填答案（OTP 的鑰匙不能換、不能撤銷，來源 prior art A.4）；§12 Q-F 因此成立，要問擁有者（不在本單）。不變量不改 |
| 階梯圖 | 新增 `405-ladders.mmd`（helper ↔ `batman-slot`）；既有的 App ↔ 節點階梯不改 |

基準檔要在設計凍結時更新；現在只列出。

## 13. 要擁有者決定的

1. ~~遷移~~：已決定（2026-12-12），重燒，見 §4。
2. **A1–A8 要一台可以重燒的 Pi 4 才能驗**，驗過才能凍結設計。47ee 的短借條件（不能重燒）做不了。

## 14. 還沒寫的

追溯表（每個狀態、轉換、中斷列、契約、安全主張對到測試）在設計審過之後、寫程式之前做。T1–T15 是它的雛形。
