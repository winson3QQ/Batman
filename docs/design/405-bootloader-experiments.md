# #405 開機程式實驗紀錄（2026-12-12）

**機器**：Raspberry Pi 4 Model B Rev 1.5（revision `d03115`），實驗台的第三台，沒有 HaLow 模組、沒有 608B。EEPROM `2026/09/23`（`vcgencmd bootloader_version` 的 timestamp 1790164934）；`bootloader_config`：`BOOT_UART=0 WAKE_ON_GPIO=1 POWER_OFF_ON_HALT=0`（沒有 `PARTITION_WALK`、`BOOT_ORDER`、`SIGNED_BOOT`）。OTP row 47–55 全部 `00000000`（沒有客戶鑰匙、沒有 secure-boot 旗標）。

**卡**：現行的六分割區 A/B 卡（p1 bootA 64 MiB FAT16 含 `autoboot.txt`、p3 bootB 64 MiB FAT16），映像 2.0.2-wsl.2 / wsl.3 bench。開機程式的編號 A = 1、B = 2。

**限制**：沒有序列埠線，開機程式內部做了什麼沒有直接紀錄；證據是節點開起來之後自己讀到的值（`/proc/cmdline` 的記號、`/proc/device-tree/chosen/bootloader/` 的四個值、`boot-reasons.log`）與現場的燈號。沒有可遙控的插座，冷開機由擁有者拔插電。

**怎麼分辨「從 `boot.img` 開的」**：每個測試映像的 cmdline 帶一個記號（`batman_e1=`、`batman_e2=`、`batman_e3=`）。

**測試映像**：把槽自己的 366 個開機檔（約 21 MB）做成 24 或 32 MiB 的 FAT16（`fsck.fat` rc 0；在節點上 loop 掛載後逐檔比對相同）。

| # | 做了什麼 | 結果 | 證據 |
|---|---|---|---|
| E1a | A 槽：外層 `config.txt` = `boot_ramdisk=1`，有 `boot.img`、沒有簽章檔；原本的散檔還留在外層。設 tryboot → A | **開起來**，48 秒回到線上 | cmdline 有 `batman_slot=A batman_e1=ramdisk`；DT `partition=1 tryboot=1 boot-mode=1`；旗標回到 0；`is-trial` rc 0；autocommit 記「slot A is an uncommitted trial — gate until uptime 600s, revert=1」 |
| E2 | `boot.img` 的 `config.txt` 末尾：`[boot_partition=2] cmdline=cmdline-b.txt`、`[boot_partition=1] cmdline=cmdline-a.txt`、`[boot_partition=7] cmdline=cmdline-x.txt`、`[all]`；映像裡沒有 `cmdline.txt`；外層的散檔**全部刪掉** | **選到第 1 個分割區那一份** | cmdline 有 `batman_e2=a`（若條件被忽略、最後一個贏，會是 `x`） |
| E1b | 加上格式正確的 `boot.sig`（`rpi-eeprom-digest` 的版面），用一把板子沒見過的 RSA-2048 簽 | 照開 | 同上 |
| E1c | 同一個 `boot.sig`，第一行的 sha256 故意改錯 | 照開 → 沒開 `SIGNED_BOOT` 時開機程式不讀 `boot.sig` | 同上 |
| E4a | A 槽（第 1 分割區，也放著 `autoboot.txt`）的 `boot.img` 改名拿掉；tryboot → A | **沒有卡住**，42 秒後在 B 槽 | cmdline `batman_slot=B`；DT `partition=2 tryboot=1`；`is-trial` rc 1 |
| E3 | **同一個映像放在兩個槽**（sha256 相同），`[boot_partition=1]` → a、`[boot_partition=2]` → b；B 槽的外層只剩 `config.txt`、`boot.img`、`boot.sig`。tryboot → B | B 選到自己的那一份 | cmdline `root=…0004 batman_slot=B batman_e3=b`；DT `partition=2` |
| E4-A1b | 預設 A（新格式，外層沒有 `start4.elf`），B 的 `boot.img` 拿掉；tryboot → B | **繞回第 1 分割區，把新格式的 A 開起來**，46 秒 | cmdline `batman_slot=A batman_e3=a`；DT `partition=1 tryboot=1` |
| E4b 暖 | 預設槽 A 的 `boot.img` 拿掉，B 完好，不設 tryboot，`reboot` | 42 秒後在 B | DT `partition=2 tryboot=0`；`is-trial` rc 0 |
| E4b 冷 | 同上，擁有者拔插電 | 約 40 秒後在 B | `boot-reasons`：`UNCLEAN (power loss…)`；DT `partition=2 tryboot=0 rsts=00001000`；autocommit：「slot B is uncommitted but this is NOT a tryboot boot (stale fallback?) — will commit when healthy, will NOT reboot」 |
| E5a | B 槽外層的開機磁區清成 0（先存起來）；預設 A；tryboot → B | 48 秒後在 A：開機程式略過不是有效 FAT 的分割區 | DT `partition=1 tryboot=1`。產品這一側：`batman-slot fw-part B` →「GPT index 3 for slot B is not a FAT partition」；`bootinfo B` 掛載失敗 |
| E5b | **第 1 個分割區**的開機磁區清成 0（A 的外層與 `autoboot.txt` 都讀不到）；`reboot` | 38 秒後在 B，**編號沒有位移** | cmdline `…0004 batman_slot=B batman_e3=b`；DT `partition=2`。產品這一側：`fw-part B` 回 **1**（開機程式說 2）；`fw-part A` 報錯；`is-trial` rc 2；autocommit：「cannot determine slot commit state … leaving as-is (no commit, no revert)」 |
| E6 | **兩個槽**的 `boot.img` 都拿掉；`reboot` | **回不來** | 不回 ICMPv6、ssh 連不上；現場：綠燈恆亮不變、網路孔的燈恆亮，沒有閃爍碼 |
| E6 復原 | 擁有者把卡插到電腦，第 1 分割區的檔改名回來（Windows 寫成 `boot.IMG`）；上電 | 約 35 秒後在 A（預設的 B 仍不可開 → 又一次冷開機的 walk）；之後從 ssh 修好 B | cmdline `batman_slot=A`；DT `partition=1 tryboot=0 rsts=00001000`。檔名的大小寫不影響開機程式 |

每一次開起來都在 38–48 秒內回到 ssh，和這張卡舊格式的重開時間同一個範圍（沒有做成對的量測）。

## 順帶看到的

- 這張卡的 A 槽是晶片版的映像（wsl.3），板子沒有 608B → 判定 `f5 identity-lost` → `batman-slot commit` 拒絕（「slot A is never committed」，SL-7 的規則照常運作）。實驗裡把預設槽換成 A 是手動寫 `autoboot.txt`（暫存檔加改名）。
- 節點入不了網時約開機後 95 秒會自己重開一次（joinwatch，有上限）；實驗時每次開機先 `touch /tmp/batman-autocommit.hold` 擋住。
- DT 的 `rsts`：第一次 tryboot 是 `00001020`，之後幾次是 `00000020`，上電開機是 `00001000`。沒有查這幾個位元的意義。
- 外層的散檔在不在不影響從 `boot.img` 開機（E1a 還在、E2 起全刪）。
- 兩槽的開機檔除了 `cmdline.txt` 以外逐位元組相同（366 個檔）。

## 沒有做的

- 48 MiB 的映像、128 MiB 的外層（設計定的大小；這裡用的是 24 / 32 MiB 與 64 MiB）。
- 比 2026-09-23 新或舊的 EEPROM。（2026-11-17 已在 2026-12-17／18 重跑，見最後一節）
- 實驗台的另外兩台（同一版 EEPROM，板子版次沒有比對）。
- `SIGNED_BOOT=1`（第三級）。
- 就地覆寫一個既有的檔（實驗裡換映像用的是「寫暫名、改名蓋過去」）。

## E7：100 次一般重開（2026-12-12 08:29–09:37 UTC）

卡的狀態：兩槽都是新格式（同一個 `boot.img`，sha256 `164875ca…`），`autoboot.txt` 原樣（`[all]` 2、`[tryboot]` 1），預設槽 B。每一輪：`reboot`，等 ssh 回來，讀 cmdline 的 `batman_slot`、DT 的 `partition`、`tryboot`、`rsts`、uptime、`boot_id`，以及 `95-batman-storage` 有沒有做開錯槽的修正。腳本 `e7-reboots.sh`，原始紀錄 `e7-reboots.log`（實驗機的工作目錄）。

結果原文：`E7 RESULT cycles_done=100 default_slot=100 other=0 not_back=0`

| 項目 | 100 次中 |
|---|---|
| `batman_slot=B`、DT `partition=00000002` | 100 |
| DT `tryboot=00000000` | 100 |
| 開錯槽的修正（`fix`） | 0 |
| 沒回來 | 0 |
| 讀值時的 uptime | 平均 25.31 秒、最大 26.02 秒；每輪約 41 秒 |
| `boot_id` | 每輪都不同（真的重開了） |

**範圍**：只有暖開機（`reboot`）、只有新格式、只有這一塊板子和這一版 EEPROM。沒有冷開機的統計，沒有和舊格式做成對比較（SL-7 在舊格式上量過開錯槽的比例）。這 100 次沒有出現開錯槽，所以 `95-batman-storage` 的修正在新格式下沒有被觸發過，它本身沒有被這一組驗到。

## E8（E2b）：映像裡沒有任何一段條件對到這個分割區（2026-12-12 10:04 UTC）

A 槽的 `boot.img` 換成一個 `config.txt` 只有 `[boot_partition=7] cmdline=cmdline-x.txt` 的映像（沒有 `cmdline.txt`，sha256 `d4fb5d9b…`，`fsck.fat` rc 0），原本的映像改名留著。設 tryboot → A，重開。

| 看到的 | 證據 |
|---|---|
| 46 秒後回到 B | cmdline `batman_slot=B batman_e3=b`；DT `partition=00000002 tryboot=00000000`；`is-trial` rc 1 |
| A 槽的核心 panic 過 | `boot-reasons`：`prev=PANIC (1 pstore record(s) saved)`；pstore：`Kernel panic - not syncing: VFS: Unable to mount root fs on unknown-block(179,2)` |
| **沒有選到 cmdline 時，開機程式給的是它自己的預設 cmdline**，不是空的 | pstore 的 `Kernel command line` 結尾：`console=ttyAMA0,115200 kgdboc=ttyAMA0,115200 console=tty1 root=/dev/mmcblk0p2 rootfstype=ext4 rootwait` |

**結論**：結果和設計預期的一樣（重開，回到預設槽），但原因不同。核心不是「沒有 root」，而是拿到開機程式預設的 `root=/dev/mmcblk0p2 rootfstype=ext4`，也就是**固定指向 A 槽的 root 分割區**，不管開的是哪一槽。這次 panic，是因為 p2 是 squashfs，不能當 ext4 掛。所以 A4 成立的前提，是「p2 不能被當成 ext4 掛起來」。之後若有東西讓 p2 的開頭是 ext4（例如有人在 p2 做了 ext4），這條路就會用 A 槽的 root 開機。

之後 A 槽的映像已還原（sha256 回到 `164875ca…`）。

## E9（T-A3b）與 E10（T-A11）：試開一個映像壞掉的槽（2026-12-12，主機時間 UTC）

兩次都在 B 槽運行時做：A 槽的 `boot.img`（sha256 `164875ca…`）改名成 `BOOTKEEP.IMG` 留著，換上測試用的映像，`touch /tmp/batman-autocommit.hold`，設 tryboot → A（`vcmailbox 0x00038064 4 4 1`），重開。等待程式每次大約等 8–9 分鐘（45 輪 ssh）。

| # | A 槽的 `boot.img` | 結果 | 現場燈號（擁有者看） | 拔插電之後 |
|---|---|---|---|---|
| E9 | **大小 0**（A3 的第五種結果；`boot.sig` 仍是舊映像的） | **卡住**：約 11:20Z 重開，到 11:29:22Z 都沒有回應（ICMPv6、ssh 都沒有） | 紅燈、綠燈、網路孔的燈**恆亮** | 11:50:46Z 在 B：DT `partition=2 tryboot=0 rsts=00001000`；`boot-reasons` 的上一筆是下 `reboot` 的那次開機（`prev=CLEAN`），**中間沒有別的開機紀錄 → 卡住的那次沒進到 Linux** |
| E10 | 從同一份來源做的 24 MiB FAT16，**只拿掉 `start4.elf`**（`start4x.elf`、`start4cd.elf`、`kernel8.img`、dtb 都在）；`boot.sig` 第一行是這個映像的 sha256 `27c5d67f…` | **卡住**：11:51:19Z 重開，到 11:59:45Z 都沒有回應 | 紅燈、網路孔的燈**恆亮**，**綠燈恆滅**（和 E9、E6 不同） | 12:07:04Z 在 B：DT `partition=2 tryboot=0 rsts=00001000`；同樣沒有卡住那次的開機紀錄 |

**正對照**：之後把原映像與原 `boot.sig` 還原（sha256 回到 `164875ca…`），設 tryboot → A：12:07:11Z 重開，開進 A（cmdline `batman_slot=A`、DT `partition=1 tryboot=1`、`is-trial` rc 0）。再 `reboot` 回到預設的 B（DT `partition=2 tryboot=0`）。所以卡住是測試映像造成的，不是卡或板子。

**結論**
- 和「沒有 `boot.img`」（E4a、E4b：略過、到另一槽）不同：**名字在、內容用不了的 `BOOT.IMG` 會讓開機程式卡住，不會走到另一槽。** 大小 0 與缺 `start4.elf` 都是這樣。
- 這兩次是 **tryboot** 選到它：斷電會清掉 tryboot 旗標，所以拔插電一次就回到預設槽，卡不用動。
- **沒有試**：壞的 `BOOT.IMG` 在**預設槽**（沒有 tryboot）。照這兩次推論，每次上電都會卡在同一處，拔插電無效，要把卡拿出來修或重燒；這是推論，沒有在真機上做（做了之後要有人把卡拿到電腦上改名才能復原，和 E6 一樣）。
- 沒有序列埠線，開機程式停在哪一步不知道；燈號的意義沒有查。

## E11（T2 的一半）：48 MiB 的 `boot.img`，和 24 MiB 成對量（2026-12-12 12:15–12:25 UTC）

同一份來源（366 個開機檔）做成 48 MiB 的 FAT16（`fsck.fat` rc 0，368 files，10287/24519 clusters，sha256 `6be8fbda…`），和現有的 24 MiB 映像（`164875ca…`）輪流放進 A 槽，各 tryboot 3 次；每次之後 `reboot` 回 B。腳本與原始輸出：`tests/405-t2/t2.sh`、`t2.out`。「到 ssh」是主機上從下 `reboot` 到 ssh 第一次回應的秒數（每 1–2 秒試一次），`uptime` 是節點在那一刻讀到的。

| 輪 | 48 MiB：到 ssh／uptime | 24 MiB：到 ssh／uptime | 差（到 ssh） |
|---|---|---|---|
| 1 | 50.0 s／30.73 s | 45.2 s／30.52 s | +4.8 s |
| 2 | 47.3 s／31.41 s | 45.5 s／30.98 s | +1.8 s |
| 3 | 47.4 s／31.10 s | 45.7 s／30.94 s | +1.7 s |

- 6 次都開進 A：cmdline `batman_slot=A`、DT `partition=00000001 tryboot=00000001`；6 次回 B 都是 `partition=00000002 tryboot=00000000`（35.6–36.8 s）。
- 核心起來之後的時間（uptime）兩種幾乎一樣，差在核心之前：48 MiB 多約 2 秒（中位數 +1.8 s；第一輪 +4.8 s 沒有歸因）。和「開機程式把整個 ramdisk 從卡上讀進來」相符，這是推論，沒有序列埠的時間戳。
- 結束時 A 槽的映像還原成 `164875ca…`。

**沒有做**：128 MiB 的外層（要重新分割整張卡，設計 A1 寫在「第一張新卡」上做，也就是燒卡工具完成時）；冷開機的時間；只有這一塊板、這一張卡、這一版 EEPROM。


## 2026-12-17／18：同一組在 EEPROM 2026-11-17 上重跑（#405 決定 A）

**為什麼**：擁有者 2026-12-17 決定三台 Pi 4 都換到官方預設版 2026-11-17（47ee 是 2026-01-09、6c89 的設定多一行，都不在清單上；設計 A6「三台同一版」引用的是舊紀錄，沒有實際讀過）。依 §2.6，新版本要先在實驗機上跑過這一組，才能加進 `eeprom-verified`。

**機器**：同一塊板（45d7）。EEPROM 用官方 recovery 做法從 2026-09-23 刷到 2026-11-17：rpi-eeprom `21f50c3f` 的 `pieeprom-2026-11-17.bin`、`recovery.bin`、`recovery.dat`、`rpi-eeprom-config`，git 雜湊都和上游一致；新的 `recovery.bin` 少了 `recovery.dat` 就不更新。設定原樣保留。刷完 `vcgencmd bootloader_version` 的 timestamp 是 **1794947999**，設定雜湊前後都是 **`e60abc25…`**；2026-12-18 在節點上用 `ee_read` 的同一條管線再讀一次，結果相同。OTP row 47–55 仍全是 0。

**卡**：兩槽都是產品格式：外層只有 48 MiB 的 `BOOT.IMG`、`BOOT.SIG`、`CONFIG.TXT`，映像裡 `[boot_partition=1]`→`cmdline-a.txt`、`[boot_partition=2]`→`cmdline-b.txt`。B 是 bench `2.0.2-wsl.23`，是預設槽、已提交。A 是晶片版 `2.0.2-wsl.21`，板子沒有 608B，所以判定 `f5`，和 12-12 一樣不影響開機程式的行為。冷開機由擁有者拔插電；之後改接可遙控的插座。

| # | 09/23 的結果 | 11/17 的結果 | 證據 |
|---|---|---|---|
| E1a | 從 `boot.img` 開 | **相同** | 產品格式本身就是：外層沒有核心、沒有 cmdline，A 開出 `batman_slot=A`、B 開出 `batman_slot=B` |
| E1b | 板子沒見過的鑰匙簽的 `boot.sig`，照開 | **相同** | 產品的 `BOOT.SIG` 就是這種，沒開 `SIGNED_BOOT` |
| E1c | `boot.sig` 第一行錯，照開 | **相同** | A 的第一行改成全 f，tryboot → A：`partition=1 tryboot=1`，`is-trial` rc 0 |
| E2／E3 | 條件段選對自己那一份 | **相同**（E3 的「兩槽放同一個映像」這次沒有做，A 是 wsl.21、B 是 wsl.23） | A 選到第一段（`cmdline-a`，不是最後一段），B 選到 `cmdline-b` |
| E4a | 試開沒有 `boot.img` 的 A → 回到 B | **相同**，沒有卡住 | `partition=2 tryboot=1`，`is-trial` rc 1；還原後的正對照：tryboot → A 開得起來 |
| E4-A1b | 預設 A，試開沒有 `boot.img` 的 B → 繞回 A | **相同** | 預設槽暫時改成 A；`partition=1 tryboot=1` |
| E4b 暖 | 預設槽沒有 `boot.img`，`reboot` → 另一槽 | **相同** | 預設 B 沒有映像 → `partition=1 tryboot=0`；autocommit 記「NOT a tryboot boot (stale fallback?)」 |
| E4b 冷 | 同上，拔插電 | **相同** | `partition=1 tryboot=0 rsts=00001000`，boot-reasons 記為斷電 |
| E5a | 試開的槽外層不是 FAT → 留在預設槽 | **相同** | 預設 A，B 外層的開機磁區清成 0，tryboot → B：`partition=1 tryboot=1` |
| E5b | 第 1 分割區開機磁區清 0 → B | **相同**（2026-12-18，擁有者在場） | `reboot` 後 94 秒在 B：`partition=2 tryboot=0 rsts=00001020`，`autoboot=""`（讀不到）；`/boot` 掛不上，`is-trial` rc 2，autocommit「cannot determine slot commit state … leaving as-is」。產品這一側 `fw-part A` 回 1、`fw-part B` 回 2（12-12 是 A 報錯、B 回 1，是 `batman-slot` 後來改的）。磁區寫回後 sha `f7d9a63a…` 同原本，重開回 B，兩槽 bad=0 |
| E6 | 兩槽都沒有 `BOOT.IMG` → 開不起來 | **相同** | 紅燈、綠燈恆亮；擁有者把卡上的檔名改回來後復原 |
| E7 | 100 次 `reboot`，100 次都在預設槽 | **相同** | `E7 RESULT cycles_done=100 default_slot=100 other=0 not_back=0`；100 次都是 `partition=2 tryboot=0`，開錯槽修正 0 次 |
| E8 | 沒有條件段對到 → 核心拿開機程式預設的 cmdline、panic、回預設槽 | **相同** | pstore：`root=/dev/mmcblk0p2 … rootfstype=ext4`，`VFS: Unable to mount root fs on unknown-block(179,2)`；回 B，`tryboot=0` |
| E9 | 試開大小 0 的 `BOOT.IMG` → 卡住，拔插電回預設槽 | **相同** | 紅燈、綠燈恆亮；拔插電後在 B，中間沒有開機紀錄 |
| E10 | 試開缺 `start4.elf` 的映像 → 卡住 | **改了：自己退回 B**，約 40 秒，不用拔插電 | `partition=2 tryboot=1 rsts=00001020`。和 11-17 release notes 寫的「boot.img 掛上後開機失敗會繼續找分割區」相符；`rsts` 多出的 0x20 原因不明 |
| E11 | 48 MiB 的 `boot.img` 開得起來 | **相同** | 產品映像就是 48 MiB，兩槽都開過；沒有重做 24／48 MiB 的計時比較 |

**順帶看到的**
- 產品這一側跟 12-12 不一樣：E5a 時 `fw-part B` 回 2（12-12 是報錯），`bootinfo B` 報 `bad=1`。這是 `batman-slot` 後來改的，跟開機程式無關。
- 拿掉一槽 `BOOT.IMG` 的實驗（E4a、E4-A1b），開回另一槽時 boot-tidy 會把被拿掉的那一槽停用（`tidy_405` 第 2 種情況：沒有映像、沒有 `BATMAN-BAD`）。所以實驗前先在那一槽放一個實驗用的 `BATMAN-BAD`，開機程式不讀這個檔，做完就刪掉。
- 每次 `reboot` 後 ssh 回來時的 uptime 約 84 秒，12-12 是 25 秒。差在 rootfs（wsl.3 → wsl.23）開機後段，不在開機程式；原因沒有查。
- 每次開機都記 `SLOT DIE cmd=boot-tidy rc=14 another batman-slot is using the slots`（autocommit 叫的那一次）。12-17 以前就有，和 EEPROM 版本無關。原因 2026-12-18 查到：開機時 helper 的 `bootinfo A`、`bootinfo B` 拿著 slot lock，boot-tidy 只等 3 秒（45d7 開機 5／5 重現），修法見 `405-tidy-lock-design-v5.md`。

**結論**：11-17 在這一組上的行為都和 09/23 相同，只有 E10 例外，而 E10 的改變往安全的方向（不再卡住）。所以把 `1794947999 e60abc25…` 加進 `eeprom-verified`。**限制**：只有這一塊板、這一組設定；47ee（01-09）、6c89（設定不同）要刷成 11-17、設定和這裡相同之後，清單才對它們有效。
