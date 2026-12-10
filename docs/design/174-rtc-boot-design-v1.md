# #174 RTC 開機還原＋App 給初始時間 — 設計 v1

- 單：winson3QQ/Batman#174（上層 #75 v2.0 成果二）。相關：#395（GNSS／1PPS）、#90（GPS 授時，換 chrony）、#502（時間不可信時誠實顯示）、#411（I2C1 共用匯流排）。
- 狀態：**草稿，送審前**。狀態模型工作檔 `174-rtc-state-model.md`；狀態圖 `174-rtc-states.svg`；階梯圖 `174-rtc-ladders.mmd`。
- 原始碼依據：Batman `853d7e31`（路徑相對 repo 根；`feed/batman-prov/src` 下的 Go 檔省略前綴）；firmware WSL `~/firmware-2710` `711dcfe6`（kernel `linux-6.6.138`）。
- 硬體段結果（47ee，DS3231 0x68）：讀得到、新電池斷電 11 min 與 5 h 53 m 都保持（OSF=0）、拔電池負對照歸零（OSF=1）、與 608B 共存 1000 輪無錯；漂移約 −1.15～−1.3 ppm（24 h 量測進行中）。見 #174 留言 7556167874、7557963296、7567649029、7568571686。

## 1. 需求與範圍

1. 節點開機時，系統時鐘從 RTC 來，而且早於任何用到牆上時間的程式。
2. RTC 失效（OSF=1、沒電池）時不採用它，也**不讓任何猜出來的時間寫進 RTC**（不把「未知」洗成「看起來有效」）。
3. **App 提供初始時間**（使用者決定 2026-12-10）：擁有者連線時，節點時間未知就自動送手機時間；節點頁有手動「校正時間」。
4. 來源優先順序：NTP／GPS ＞ App ＞ RTC ＞ 下限。NTP 同步時 App 不送、手動也拒絕。GPS 本單不做（#90 換 chrony 時照同一規則接進來）。
5. 節點把「時間來源」告訴 App（#502 誠實顯示）。

**不做**：建在時鐘上的安全判斷（憑證到期、紀錄規則；架構明定不依賴時鐘，`security-architecture.md:337` O-13、`255-threat-model.md` R41）；GPS 授時（#90）；1PPS（#395，本單只讓 `kmod-pps-gpio` 跟著同一次 build 產出）。

## 2. Prior art（先前技術）

| 做法 | 內容 | 來源 |
|---|---|---|
| OpenWrt sysfixtime | S00 若有 `/dev/rtc0` 就 `hwclock -s`；關機 `hwclock -w`；時鐘早於 `/etc` 最新檔案時間就往前推並回寫 RTC。已知問題：RTC 驅動是模組時，S00 還沒有 `rtc0` | https://forum.openwrt.org/t/how-to-install-rtc-hardware-clock-pcf8563-i2c/43566 、 https://patchwork.ozlabs.org/project/openwrt/patch/1452410173-41115-1-git-send-email-openwrt@daniel.thecshore.com/ 、 https://git.openwrt.org/fa08d900d4ec3bf0c2440b336a75f2b9bda29845 |
| Linux RTC class hctosys／SYSTOHC | 6.6：RTC 註冊時就 hctosys（模組也一樣，`drivers/rtc/class.c:430-432`）；NTP 同步時每 11 min 寫回 RTC（`kernel/time/ntp.c:579-603,629`） | https://access.redhat.com/solutions/6998990 、 https://discourse.ubuntu.com/t/rtc-synchronisation-issues/38457 |
| Linux rtc-ds1307 OSF 修正 | 上游 `a091e1ba3b68`（2026-06-24 收進主線）：DS1337／1339／3231 在 OSF=1 時 read_time 回 `-EINVAL`、set_time 清 OSF；有 5.15 stable backport，6.6 未確認 | https://lkml.iu.edu/2606.3/01650.html 、 https://patchew.org/linux/20260508032518.3696705-2-ronan.dalton@alliedtelesis.co.nz/mbox 、 https://lkml.iu.edu/2607.2/11501.html |
| systemd clock-epoch／timesyncd | 開機時鐘不得早於 epoch 檔或上次存的時間（下限），只往前 | https://www.freedesktop.org/software/systemd/man/255/systemd-timesyncd.service.html 、 https://terinstock.com/post/2021/12/Systemds-clock-epoch-for-RTC-less-systems/ |
| chrony rtcsync／rtcfile | 二擇一：交給核心 11 min 寫回，或 chrony 自己追 RTC 漂移 | https://www.mail-archive.com/chrony-users@chrony.tuxfamily.org/msg01402.html |
| Raspberry Pi OS | `dtoverlay=i2c-rtc,ds3231`、移除 fake-hwclock | https://learn.adafruit.com/adding-a-real-time-clock-to-raspberry-pi/set-rtc-time-2 |

**專利**：調查中**沒有遇到任何專利**。本設計只組合上述公開做法（核心機制、上游補丁、OpenWrt 腳本）與既有的 Batman owner-op 協定；手機送時間給裝置是一般做法，沒有照任何特定受專利保護的方法。自由實施（FTO）由使用者與法律顧問決定。

## 3. 現成平台對照

| 平台／標準 | 提供什麼 | 我們缺的它有沒有 | 來源 |
|---|---|---|---|
| Linux kernel RTC class | 開機 hctosys、同步時 SYSTOHC | 有：開機設時間、NTP 時寫回 | https://access.redhat.com/solutions/6998990 |
| OpenWrt base-files sysfixtime | 開機讀 RTC、關機寫 RTC、`/etc` 下限 | 部分：關機寫 RTC 違反「非權威來源不寫」 | https://git.openwrt.org/fa08d900d4ec3bf0c2440b336a75f2b9bda29845 |
| systemd timesyncd／clock-epoch | 下限、存時間檔 | 已有等價：batman-faketime | https://www.freedesktop.org/software/systemd/man/255/systemd-timesyncd.service.html |
| chrony | 多來源、GPS、RTC 追蹤 | GPS 要它（#90），本單不需要 | https://www.mail-archive.com/chrony-users@chrony.tuxfamily.org/msg01402.html |
| （任何平台） | 手機經已驗證通道給裝置時間 | **沒有**：NTP／GPS 不走這條路；需求「App 經擁有者通道給初始時間」沒有平台提供 | — |

**結論**：開機設時間**採用**核心 hctosys；RTC 校正**採用**核心 SYSTOHC；RTC 失效判斷**採用上游** backport `a091e1ba3b68`；sysfixtime **照 OpenWrt 模型**改（保留開機讀、拿掉關機寫，需求 §1-2）；下限**沿用** batman-faketime；**自建**只有 `time/set` 與時間來源欄位（需求 §1-3、§1-5 沒有平台提供）。
**使用者決定 2026-12-10：照結論**（#174 comment 7570893121）。

## 4. 設計

- **D1 映像**：ekh-bcm2711 帶 `kmod-rtc-ds1307`（`boards/common/kmods_diffconfig:200` 由 `=m` 改 `=y`，`--update-lock`）與 `kmod-pps-gpio`（只產出套件，overlay 由 #395 加）；`target/linux/bcm27xx/image/boards/ekh01/distroconfig.txt` 的 `[pi4]` 段加 `dtoverlay=i2c-rtc,ds3231`。沒焊 RTC 的板子 probe 失敗 → 沒有 `rtc0` → 行為和今天一樣（測試 T4）。
- **D2 核心補丁**：firmware 加 `target/linux/generic/backport-6.6/` 的 `a091e1ba3b68`（DS3231 OSF：讀回 `-EINVAL`、寫時清 OSF）。效果：OSF=1 時 S10 hctosys 不設時間（`class.c:68-72` err 分支），`hwclock -s` 也失敗。
- **D3 sysfixtime**：firmware 補丁改 `package/base-files/files/etc/init.d/sysfixtime`：`stop()` 不再 `hwclock_save`；`boot()` 往前推 `/etc` 下限後不再 `hwclock_save`。保留 `hwclock_load`（S00 時多半還沒有 `rtc0`，無害）。→ RTC 的寫入者只剩：核心 SYSTOHC（NTP 同步中）、`time/set`（helper）、bench 工具。
- **D4 時間來源標記 V8**：新 root 腳本 `/usr/sbin/batman-timesrc`（batman-provision 套件），唯一寫 `/tmp/run/batman-time/source` 的程式（0644，一行：`<source> <rtc> <unix_s>`；source ∈ `rtc|rtc-invalid|floor|none|app|ntp`，rtc ∈ `ok|invalid|none`）。`batman-timesrc boot` 由新的 S13 init 呼叫（faketime S12 之後）；`batman-timesrc set app|ntp` 由 helper 與 ntp hotplug 呼叫。
- **D5 `time/set`（新的不重開擁有者動詞）**：provd `allowed[RoleOwner]` 與 `forward["time/set"]="time.set"`（`provd/session.go:60-104`）；helper `dispatchR` 新 case，照 `maint.enter`（`node/maint.go:134-170`）的執行中模式，不走 `rebootAfter`。請求 `{1: unix_ms (uint), 31: owner-op}`；檢查：owner-op（`verifyOwnerOp`，`node.go:583-624`）、範圍 [1735689600, 2051222400] s（與 `batman-faketime:17-18` 一致）、kernel 未與 NTP 同步（`adjtimex` 的 `STA_UNSYNC` 已設，或 V8≠`ntp`）。|手機−節點| < 2 s → 回 `applied=false`（冪等）。否則依序：**寫 RTC**（`unix.IoctlSetRTCTime` on `/dev/rtc0`，沒有 `rtc0` 就略過）→ **settimeofday** → `batman-faketime save --force` → `batman-timesrc set app` → R 稽核紀錄（照 maint）。回 `{1: applied bool, 2: 之前的 source tstr, 3: delta_ms int}`。
- **D6 status／info 時間欄位**：`status-resp` 新 key（下一個空號，`219-protocol.cddl:291-313`）＝ `{1: source tstr, 2: rtc tstr, 3: node_unix_s uint}`，provd 讀 V8 檔。
- **D7 NTP 掛鉤**：`/etc/hotplug.d/ntp/30-batman-time`：`ACTION=step` 或 `stratum`（已同步）→ `batman-timesrc set ntp`、`batman-faketime save --force`；`unsync` → 只記錄，來源保留。
- **D8 App**：擁有者登入後讀 `status` 的時間欄位；source ∈ {`floor`,`rtc-invalid`,`none`} 且不是 `ntp` → 自動送 `time/set`；節點頁顯示來源與手動「校正時間」。舊節點回 unknown type／E_UNSUPPORTED → 不提示錯誤、只顯示「節點不支援」。

## 5. 擁有權

| 資源 | 唯一擁有者（可寫） | 唯讀者 |
|---|---|---|
| DS3231 時間暫存器＋OSF | 核心 RTC 驅動；呼叫它寫入的只有：SYSTOHC（核心）、`time.set`（helper）、bench 工具 | hctosys、`hwclock -r`、bench `rtcprobe.py` |
| 系統時鐘 | 核心；呼叫寫入：S00 sysfixtime、S10 hctosys、S12 faketime、ntpd、`time.set` | 所有程式 |
| faketime 下限 `/opt/batdata/.faketime` | `batman-faketime`（`save`／`save --force`） | 同左 `restore` |
| V8 `/tmp/run/batman-time/source` | `batman-timesrc`（唯一寫入程式；helper、S13、ntp hotplug 只呼叫它） | provd（status／info）、測試 |
| `/dev/rtc0` 存在與否 | 映像（kmod＋overlay）與硬體 | sysfixtime、helper、timesrc |
| sysfixtime 腳本 | firmware（base-files 補丁） | — |
| `time/set` 動詞 | helper（root） | provd 轉送 |

找到的衝突：今天系統時鐘有 4 個寫入者、RTC 有 3 個（含 K90 的猜測時間）；本設計把 RTC 的寫入者縮到「外部真實時間」，系統時鐘的寫入者依優先順序排定（§10 功能 × 功能）。

## 6. 契約

| 介面 | 寫入者 → 讀取者 | 何時有效、格式 | 缺／舊／壞時 | 誰能寫（信任邊界） |
|---|---|---|---|---|
| `/dev/rtc0` 時間 | 驅動 → hctosys／hwclock／helper | OSF=0 時；backport 後 OSF=1 讀回 `-EINVAL` | 沒有 `rtc0` → 下限（R1）；`-EINVAL` → 下限（R2），fail-closed：不採用 | root（B7／B15：I2C 上 root 可直接寫，見 §17） |
| V8 檔 | timesrc → provd | 每次開機 S13 起；一行三欄 | 缺：provd 回 source=`unknown`，App 視同「未知」而送時間（fail-safe：最多多設一次時間）；壞：同缺 | root only（`/tmp/run/batman-time` 0755 root） |
| `time/set` 請求 | App → provd → helper | owner-op 有效、nonce 60 s 內 | 壞：ESchema；簽章錯：拒絕；nonce 過期：拒絕 | 已驗證擁有者（B5、B6） |
| `time/set` 回覆 | helper → provd → App | `{1,2,3}` | 缺（斷線）：App「結果未知」，下次 status 讀 V8 | helper |
| status 時間欄位 | provd → App | 每次 status | 舊節點沒有此 key → App 不自動送、顯示「不支援」 | provd |
| ntp hotplug | procd（root）→ 30-batman-time | `ACTION` 環境變數 | 未知 ACTION → 不動作 | ntpd（jail）經 ubus；hotplug 以 root 跑（假設 A5，待驗證） |
| faketime `save --force` | helper／hotplug → faketime 檔 | 值在 [FLOOR, CEIL] | 範圍外：不寫（`batman-faketime:23`） | root |

**每個跨元件讀者與它的測試**：provd 讀 V8 → T13；App 讀 status 時間欄位 → T9（App 單元＋真機）；helper 讀 `time/set` → T5、T6；hctosys 讀 RTC（OSF）→ T1、T2；faketime 讀下限 → 既有 DV `faketime-174`（`scripts/daily-validation.sh:2380-2400`）＋T8。既有讀者受格式改變影響：無（新增欄位、新動詞，不改舊的）。

## 7. 指令 × 欄位

| 指令／事件 | RTC 時間 | OSF | 系統時鐘 | 下限 | V8 | 秘密？ | 網路來的？ | 可還原？ |
|---|---|---|---|---|---|---|---|---|
| 開機 S00 sysfixtime | — | — | `/etc` 下限 | — | — | 否 | 否 | — |
| 開機 S10 hctosys | — | — | RTC（OSF=0 時） | — | — | 否 | 否 | — |
| 開機 S12 faketime | — | — | 下限（若較晚） | — | — | 否 | 否 | — |
| 開機 S13 timesrc | — | — | — | — | 寫 | 否 | 否 | 每次開機重寫 |
| 關機 K90 sysfixtime | **今天寫，之後不寫** | 今天不清；backport 後會清 → 所以拿掉 | — | — | — | 否 | 否 | — |
| ntpd step／PLL | SYSTOHC 11 min 內寫 | 清（backport 後） | 寫 | `--force` 寫 | `ntp` | 否 | **是**（未驗證） | NTP 會再修正 |
| `time/set` | 寫 | 清 | 寫 | `--force` 寫 | `app` | 否 | 是（App，已驗證擁有者） | 擁有者再送一次／NTP |
| bench `rtcprobe.py set` | 寫 | 清（直接寫 0x0F） | — | — | — | 否 | 否 | 是 |

## 8. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 第一次開機（新卡、首次認領） | 時鐘＝`/etc`／build 時間，之後 faketime 下限 | 有效 RTC → 開機即正確；認領後 App 自動送時間 | T1、T9 |
| 一般開機（啟動） | 同上 | S10 由 RTC 設時間 | T1 |
| 正常關機（停止） | K90 把系統時鐘寫進 RTC | 不寫 RTC | T3 |
| 重開（reboot） | 同關機＋開機 | 同上 | T3、T1 |
| OTA 升級與回滾 | — | 升級到新映像：RTC 被採用；**回滾到舊映像**：舊 sysfixtime K90 又會寫 RTC、舊驅動不看 OSF → 回到今天的行為（OSF=1 時撥回 2000 再被下限推回）；RTC 內容不會被舊映像清掉 OSF（舊驅動 set_time 不清，`rtc-ds1307.c:371-390`） | T14（回滾到舊槽一次，讀 OSF 與時間） |
| 降版（downgrade） | — | 同回滾；`time/set` 動詞消失 → App 收到 unknown type，顯示「不支援」 | T9 |
| 當機／當機迴圈 | — | 開機只讀不寫；當機不留東西；`time.set` 中途當機見中斷表 | T7 |
| 斷電 | RTC 靠電池（硬體段已驗） | 同；OSF=1 時不採用 | H3（已做）、T2 |
| 依賴重啟（provd／helper respawn、ntpd 重啟） | — | V8 在 `/tmp`，respawn 不影響；provd 重啟時回覆遺失 → L3 | T13、L3 |
| 平台 | Pi 4 ekh-bcm2711 | 本版只開 Pi 4；Pi 3A+（bcm2710）overlay 不加（沒焊 RTC，#203 板）；CM4／HAT v2 用 RV-3028（另一個驅動 `kmod-rtc-rv3028`，`hat-v1-spec.md:500`），屆時沿用同一套規則 | T4（無 RTC 的 Pi 4） |

## 9. 節點狀態圖對照

依 `v20/state-layout/lifecycle-states.md` §2（現行唯一一份）。

| 狀態 | RTC 開機還原（D1–D4） | `time/set`（D5） | 擁有者看到／能做 |
|---|---|---|---|
| F1 未認領 | 照常（與狀態無關） | 拒絕：沒有擁有者（`sl3verbs.go:143-145`） | 認領完成後 App 自動送 |
| F3 已認領 | 照常 | 接受（擁有者） | 自動或手動校正 |
| F3-li 上鎖未完成 | 照常 | 接受（verdict valid） | 同 F3 |
| F4 網路成員 | 照常 | 擁有者接受；成員角色拒絕（`session.go:86`） | 擁有者可校正；成員看到來源但不能改 |
| F5 無效（凍結） | 照常 | 拒絕：verdict 非 valid → EState（`node.go:247-253`） | 現有 F5 畫面；時間仍顯示來源 |
| F6 恢復原廠中 | 照常；恢復原廠不清 RTC、不清下限（下限在 p6，依 `owner-reset-design-v3` 的 p6 清理範圍：**待確認**） | 拒絕：factory head 等重開 → EState（`sl3.go:102-105`） | 恢復完成、重新認領後再送 |
| 試用槽（OTA trial，S-slot） | 照常 | 拒絕：EBusy（`node.go:244-246`） | 提交後再送；App 下次連線自動 |

## 10. 功能 × 功能

| 功能 A | 功能 B | 互動與規則 |
|---|---|---|
| NTP | `time/set` | NTP 同步時拒絕 `time/set`；App 先設、NTP 後到 → NTP 接手並強制下限 |
| GPS（#90，未來） | 本設計 | 換 chrony 後 GPS 與 NTP 同級；必須遵守：只有外部來源寫 RTC（chrony `rtcsync`）、更新 V8、下限 `--force` |
| faketime 下限 | RTC | RTC ≥ 下限 → RTC 贏；RTC < 下限 → 下限往前推（R5），不回寫 RTC |
| `time/set` | owner-op nonce 到期 | nonce `exp=now.Add(60s)`（`node.go:298`）；Go `time.Time` 帶單調讀數，settimeofday 不影響比較（假設 A6，T10 驗證） |
| `time/set` | OTA 試用／F5／恢復原廠 | 見 §9：一律拒絕 |
| 時鐘跳動 | joinwatch `T_REBOOT`、halow-status | 都用 uptime／開機次數（`joinwatch:15-17`、`halow-status:6`），不受影響 |
| 時鐘跳動 | batpower 經過時間（`batpower:74-109` 用 `date +%s`） | 一次跳動算錯一次；47ee 沒焊 INA226，batpower 不在用；改用 uptime 交給 #239（記在本單檢查清單） |
| RTC | 608B（同一條 I2C-1） | 位址不同（0x68／0x60）；H4 1000 輪零錯誤、BSY 已歸因；長時間交錯屬 #411 |
| 1PPS（#395） | 本設計 | 本單只讓 `kmod-pps-gpio` 進同一次 build；overlay 與 chrony 由 #395／#90 |

## 11. 機制狀態機與閉環檢查

完整推導在 `174-rtc-state-model.md`；圖 `174-rtc-states.svg`（黑＝今天、藍＝本設計）。

**保存的值**：V1 RTC 時間、V2 OSF、V3 下限、V4 `/etc` mtime、V5 有無 RTC、V6 系統時鐘、V7 kernel NTP 同步、V8 來源標記（定義與寫入者見工作檔 Step 1）。
**狀態定義（統一）**：電源 × RTC 紀錄（V1＋V2）× 系統時鐘來源（V8）。**初始狀態**＝未上電的 OFF-K／OFF-L／OFF-N。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| OFF-K／OFF-L／OFF-N | [上電] / 開機 | BOOT |
| OFF-K | [電池沒電／被拔] / 硬體設 OSF | OFF-L |
| BOOT | [沒有 rtc0] / S00 `/etc` 下限、S12 faketime | R1 |
| BOOT | [rtc0, OSF=1] / read `-EINVAL`，hctosys 不設；S12 下限 | R2（新） |
| BOOT | [rtc0, OSF=0, RTC ≥ 下限] / hctosys 設時間 | R3 |
| BOOT | [rtc0, OSF=0, RTC < 下限] / hctosys 後 S12 往前推 | R5 |
| R1 | [NTP 同步 或 `time/set` 接受] / 設時鐘 | R6 |
| R2／R3／R5 | [NTP 同步] / ntpd 設時間、SYSTOHC 寫 RTC、下限 `--force` | R4 |
| R2／R3／R5 | [`time/set` 接受] / 寫 RTC → 設時鐘 → 下限 `--force` | R4 |
| 任一 R | [斷電／當機／正常關機] / 不寫 RTC | OFF-K／OFF-L／OFF-N |

**迴圈（cycle，每一個都問靠什麼停）**：

| 迴圈 | 靠什麼停 | 上限 |
|---|---|---|
| C1 BOOT→R2→OFF-L→BOOT（RTC 失效、沒有外部時間） | 外部時間（App 自動送／NTP）或人換電池 | 不自動結束，但無害（和今天 R1 同）；死角，擁有者看到「時間未知」 |
| C2 BOOT→R5→OFF-K→BOOT（RTC 落後下限） | 外部時間寫入（下限 `--force` 跟著權威時間走） | 同 C1 |
| C3 下限被推到未來 → 正確時間每次開機被蓋 | `time/set`／NTP 一律 `save --force` | 一趟就結束 |
| C4 NTP 與 App 交替 | NTP 同步時拒絕 App | 一趟 |
| C5 SYSTOHC 與 `time/set` 同時寫 RTC | 兩者都是外部來源，最後寫的贏 | 一趟 |

**死角**：R2（等外部時間；App 自動送）、OFF-L（換電池）。**成對條件**：BOOT 的四個條件互斥且涵蓋全部；I2C 讀錯落在「沒有 rtc0」或 read 錯誤，兩者都用下限。
**這一趟找到的問題**：F-1 OSF=1 被撥回 2000（→D2）、F-2 K90 洗白 RTC（→D3）、F-3 下限毒化（→ `--force`）、F-4 擁有者看不到時間未知（→D4、D6、D8）、F-5 batpower 用牆上時鐘（→ §10，交 #239）。

## 12. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| R2、R5、R1 | App（D8） | 讀 status 時間欄位，source=floor／rtc-invalid／none → 自動送 `time/set` | 「已用手機時間校正」或失敗原因 | `time/set` 接受 → R4／R6 | T9 |
| R2 | provd status | 回 source=`rtc-invalid` | 「節點時鐘電池可能沒電」 | 同上 | T13 |
| BOOT S10–S12 | batdata-mount 開機紀錄（`95-batman-storage:376,706`） | OSF=1 時用 S00 的 `/etc` 下限（不再是 2000） | 紀錄時間偏舊 | S12 | T2 |
| R1–R6 | `meshled`（`meshled:100-101`，年份 ≥ 2020） | 下限 ≥ 2025 → 不報錯 | 燈號正常 | — | 既有 |
| 時鐘跳動 | batpower | 經過時間錯一次 | 可能一次錯的電量估算（目前不在用） | 下一次寫入 | 交 #239（缺，記在本單清單） |
| R4（NTP） | App | 不自動送；手動被拒並顯示原因 | 「已與 NTP 同步」 | NTP 失去同步 | T6 |
| 任一 R | joinwatch、halow-status、日誌 | 時間只當裝飾 | — | — | 不需要 |

## 13. 中斷表

**`time.set`（helper，程序有 4 次寫入）**：

| 做完哪一步 | 中斷（斷電、helper 收到 TERM／INT／HUP、provd 斷開導致 PIPE、60 s 逾時）時留下什麼 | 下次開機或下次執行 |
|---|---|---|
| 尚未寫 | 無 | App 重送（冪等） |
| 寫完 RTC | RTC 新、OSF=0；系統時鐘、下限、V8 舊 | 開機 S10 用新 RTC → R3 ✅；不重開則系統時鐘仍舊 → App 下次 status 看到 source 舊值 → 再送（|差| ≥ 2 s 才改） |
| 設完系統時鐘 | RTC、時鐘新；下限、V8 舊 | 開機用 RTC ✅；V8 舊 → App 可能再送一次（無害） |
| 存完下限（`save --force`：tmp＋sync＋mv，`batman-faketime:33-37`） | 只差 V8 | 同上 |
| 寫完 V8 | 全部完成 | — |

- 不留掛載、不持鎖（helper 的 Store 鎖只在 R 稽核紀錄那一步，沿用 maint 的寫法）、暫存檔只有 faketime 自己的 tmp（中斷時留下的 tmp 由下一次 save 覆蓋：**待確認** `batman-faketime:33` 的 tmp 名稱是否固定）。子行程（faketime、timesrc）由 `provstore.Exec` 以 Setpgid 啟動、逾時整組殺掉（`provstore/exec.go:24-50`）。
- 順序理由：先寫 RTC，任何中斷都落在「下次開機用新時間」，沒有「記成完成但沒做」。

**開機（S00–S13）**：只讀 RTC、只設系統時鐘；V8 在 `/tmp`；斷電或訊號中斷後重來，不留東西。
**關機**：K90 不再寫 RTC；K09 faketime save（既有，原子寫入）。
**NTP 掛鉤**：兩個寫入（timesrc、faketime --force），各自原子；中斷後下一次 ntpd 事件再寫。

## 14. 跨元件對話（階梯圖）

圖檔：`174-rtc-ladders.mmd`（L1–L7）。三條線 App ─B5─ provd ─B6─ helper(root)，以及節點內的核心／DS3231、ntpd／procd。

**各線的限制（來源）**：
- App：先 `op/nonce` 再送簽章請求（`app/rust/bridge/src/api/owner.rs:1020-1033`）；斷線時標「結果未知」（`owner.rs:968-970`）。
- provd：只有 RoleOwner（`session.go:76-88,660-661`）；BLE 握手 20/min（`server.go:37`）、HTTP 10/min（`http.go:32`）；ops 同時一個請求（`helper.go:212-214`）；訊息 8192 B（`frame.go:15`）；等 helper 最多 330 s（`server.go:24`）；擁有者閒置 300 s（`server.go:30-32`）。
- helper：信封類型＝`ownerOpType[verb]`（`sl3verbs.go:140-141`）；Claimed／Member（`:143-145`）；nonce 60 s、每個 h 最多 4 個（`node.go:288-298`）；接受連線 5/s、最多 4 條（`sock/sock.go:27-31`）；`Exec` 逾時 60 s（`provstore/exec.go`）。
- ntpd：busybox，在 ujail 內以 user ntp 執行，hotplug 經 ubus（47ee `ps`：`ujail -t 5 -n ntpd -U ntp … -r /bin/ubus`）。

**畫了哪些情況**：L1 正常；L2 **拒絕**（非擁有者、試用／F5／恢復中、NTP 已同步、範圍外）；L3 **沒有回覆**（BLE 斷線、helper 逾時、provd 重啟回覆遺失）；L4 helper **中途重開**／節點斷電；L5 **惡意**擁有者（或被盜手機）送遠未來；L6 開機（節點內，同一個信任區，不跨信任邊界）；L7 NTP 從網路進來（跨 B11／B12，未驗證）。

**跨信任邊界的箭頭**：App→provd **B5**；provd→helper **B6**；本機其他程式→helper socket／`/dev/i2c-*`／`/dev/rtc0` **B15**；helper→DS3231 經 I2C **B7**（同一條匯流排）；NTP **B11／B12**。惡意的一方：L5（擁有者送極端時間 → 只擋範圍，依 R41／R113 接受並記稽核）；被攻破的 provd 偽造 `time.set` → helper 驗 owner-op 簽章（R44），偽造不了；網路上假 NTP → 接受（同 R41），NTP 不能寫 RTC 以外的東西。

**對話結束時各方以為 vs 實際**：
- L1：App 以為節點時間＝手機時間；實際相同（V8=app）。
- L2：App 以為沒套用；實際沒寫任何東西。
- L3：App 以為「結果未知」；實際已套用 → 下次 status 讀到 `app`，兩邊一致。
- L4：App 以為未知；實際 RTC 已新，重開後時鐘＝新時間（source=rtc）→ App 看到 `rtc` 不再自動送，一致。
- L5：雙方都以為 2034，實際是 2034（被惡意設定）；結束條件：NTP 或擁有者重送。
- L7：ntpd 以為已同步；實際時鐘已校正，RTC 11 min 內跟上。

## 15. 假設與證據

| # | 假設 | 證據 | 狀態 |
|---|---|---|---|
| A1 | RTC 驅動在 S10 才載入 | `package/kernel/linux/modules/rtc.mk:18` `AutoProbe`；`package/base-files/files/etc/init.d/boot:4,44`；`kernel.mk:183-191,283-291` | 讀源碼 ✅ |
| A2 | 6.6 hctosys 在 RTC 註冊時執行 | `drivers/rtc/class.c:430-432,59-90` | 讀源碼 ✅；真機待 T1 |
| A3 | 6.6 驅動不看 DS3231 OSF | `drivers/rtc/rtc-ds1307.c:250-290,371-390,1823-1825` | 讀源碼 ✅ |
| A4 | busybox ntpd 同步會啟用 SYSTOHC | `ntpd.c:1650,1733`；`kernel/time/ntp.c:579-603,629` | 讀源碼；真機待 T8 |
| A5 | `/etc/hotplug.d/ntp/*` 由 procd 以 root 執行 | 47ee 上 `/etc/hotplug.d/ntp/25-dnsmasqsec` 存在、ntpd 帶 `-r /bin/ubus` | **未驗證**：要讀 `/usr/sbin/ntpd-hotplug` 與 procd hotplug 規則，T8 驗證 |
| A6 | settimeofday 不影響 nonce 到期 | Go `time` 套件的單調時鐘語義；`node.go:279,298` | **未驗證**：T10 |
| A7 | 沒焊 RTC 的板子 probe 失敗、不拖慢開機 | 推論 | **未驗證**：T4（晶片節點） |
| A8 | `settings/set` 會重開，不能用 | `node/sl3verbs.go:4-6`；`cmd/batman-provhelper/sl3.go:358-361` | 讀源碼 ✅ |
| A9 | DS3231 漂移 ±2 ppm 以內 | 47ee 實測 −1.15～−1.3 ppm（`Desktop/Batman/174-rtc/h2-drift-*.csv`，probes） | 量測中 |
| A10 | Batman 程式不設系統時鐘（除 faketime） | grep `feed/` `deploy/`：只有 `batman-faketime:46` | 讀源碼 ✅ |

## 16. DFD

- 觸及的信任邊界：**B5**（App↔provd：新動詞 `time/set`、status 新欄位）、**B6**（provd↔helper：新 helper 動詞）、**B7**（root↔I2C 匯流排：RTC 與 608B 共用）、**B11／B12**（NTP 從 LAN／mesh 進來）、**B15**（本機其他程式↔`/dev/rtc0`、V8 檔）。
- 流程：既有 `255-threat-model.md` §5.6 沒有「時間」這條；新增 **F16「擁有者把手機時間給節點」**（凍結時加入基準）。與 **F12**（成員看狀態：status 多了時間欄位，成員可讀不可寫）相關。
- 新元素：`batman-timesrc`（root 腳本）、V8 檔、`30-batman-time` hotplug、helper `time.set`。

## 17. STRIDE

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 `time/set` | 冒充擁有者 → owner-op 簽章＋nonce（R44） | 竄改時間值 → 簽章涵蓋 body 雜湊（`proto.go:85,95`） | 擁有者否認設過時間 → R 稽核紀錄（照 maint） | 時間不是秘密；回覆只含來源與差值 | 一直送 → 每次要新 nonce、ops 一次一個、握手 20/min | 成員／匿名想設 → `allowed` 只給 RoleOwner；helper 再驗 |
| B6 helper `time.set` | 被攻破的 provd 冒充 → helper 驗 owner-op（R44） | 改 raw body → 簽章失敗 | helper 寫稽核 | — | provd 灌請求 → 每個 h 最多 4 nonce、連線 5/s | provd 只能轉送，不能寫 RTC |
| B7／B15 I2C 與 `/dev/rtc0` | — | root 可直接改 RTC／OSF（S3：持有者能設） | 無紀錄（root） | RTC 時間不是秘密 | 卡住匯流排 → 608B 也受影響（#411） | 非 root 程式：`/dev/rtc0` 與 `/dev/i2c-1` 權限（T15 負向） |
| B11／B12 NTP | 假 NTP 伺服器 → 接受（R41：不靠時鐘做安全判斷） | 中間人改時間 → 同左 | — | — | 不給 NTP → 留在 RTC／App | NTP 只動時鐘與 RTC，不給任何權限 |
| V8 檔 | — | 非 root 改來源 → 目錄 root 0755、檔 0644（T15） | — | 公開資訊 | 刪掉 → provd 回 unknown → App 多送一次（無害） | — |

## 18. 安全

- **資產**：節點時間的**可用性與連續性**（紀錄、OTS 憑證起始時間的合理性）；**沒有**秘密；裝置控制權不受影響（新動詞只動時鐘）。
- **行為者**：
  - **遠端攻擊者**：經 B11／B12 送假 NTP → 能改時鐘與 RTC；不能取得權限。接受（R41、R113：未驗證時間只警告、不擋）。經 B5 沒有擁有者金鑰 → 送不了 `time/set`。
  - **本機無特權程式**：不能寫 `/dev/rtc0`、`/dev/i2c-1`、V8 檔、helper socket（peer uid 必須是 471，`sock/sock.go:194-201`）→ 負向測試 T15。
  - **被攻破的元件**：被攻破的 provd 不能偽造 owner-op（R44）；被攻破的 helper 本來就是 root。
  - **實體取得**：持有者可以拔電池、直接寫 RTC（S3、T-ND11(c)）→ 時間不可信，但沒有決策依賴它。
  - **供應鏈**：上游核心補丁 `a091e1ba3b68` 來自 Linux 主線，照原樣 backport、在 firmware repo 留來源；DS3231 模組（Adafruit 3013）不含可程式部分。
  - **我們自己的錯**：K90 洗白 RTC（F-2）、下限毒化（F-3）都是設計找到的；`time/set` 的範圍檢查與 faketime 一致，避免兩處數字不同。
- **攻擊面變化**：新輸入 `time/set {1: unix_ms}`（B5，只有擁有者，範圍檢查）；status 新欄位（輸出）；新 hotplug 腳本（輸入是 ntpd 的 ACTION，只接受已知值）；新 kmod（I2C 0x68）。
- **特權**：helper 以 root 執行 `settimeofday` 與 `RTC_SET_TIME`（需要 CAP_SYS_TIME／root）；provd 維持 uid 471，只轉送；timesrc 由 root 呼叫。
- **秘密**：本設計不碰任何秘密。
- **失敗時（fail-secure）**：RTC 讀失敗、OSF=1 → 不採用（fail-closed，退回下限）；V8 缺 → App 視為未知而送（fail-safe，最多多設一次時間）；`time/set` 任何檢查失敗 → 拒絕、不寫。沒有 fail-open。
- **負向測試**：T6（成員、匿名、未認領、試用槽、F5、NTP 同步、範圍外都被拒）、T15（非 root 程式寫 `/dev/rtc0`、V8、helper socket 被拒）、T16（重放一個已用過的 `time/set` 被拒：nonce 已用）、T2（OSF=1 不被採用；負對照＝沒有 backport 的映像會撥回 2000）。
- 相關需求：R41、R44、R113、R119；威脅 S3、T-PH7、T-ND2、T-ND11(c)。

## 19. 基準文件更新

| 基準 | 這次改什麼 | 何時 |
|---|---|---|
| `lifecycle-states.md` | **不改**主狀態（F1–F9 不變）；§4 旁支狀態加一列「時間來源」說明（R1–R6 不是節點主狀態，是時鐘子系統的狀態，引用本設計） | 設計凍結時 |
| `255-threat-model.md` | **新增** F16「擁有者把手機時間給節點」；S3 與 T-ND11(c) 改成「RTC 已有（#174），持有者與已驗證擁有者能設」；B7 註記 RTC 共用 I2C-1 | 設計凍結時（公開副本隨合併本設計的 PR） |
| `security-architecture.md` | **不改**原則（O-13「多久有效不寄望 RTC」、D4 不變）；`:430` #174 那一列更新為「RTC 與 App 時間已有，仍不依賴」 | 設計凍結時 |

## 20. 測試清單（追溯表在凍結後展開）

T1 有效 RTC 開機、S10 設時間（負對照：今天的映像沒有驅動）；T2 OSF=1 開機不撥回 2000（負對照：沒有 backport）；T3 正常關機不寫 RTC（負對照：原版 sysfixtime 會寫）；T4 無 RTC 的 Pi 4（晶片節點）行為與今天相同；T5 `time/set` 接受；T6 `time/set` 各種拒絕；T7 `time.set` 寫完 RTC 後中斷 → 下次開機用新時間；T8 NTP step → V8=ntp、下限 `--force`、11 min 內 RTC 跟上；T9 App 自動送／不送／舊節點；T10 settimeofday 不影響 nonce；T11 OSF 一直保持（沒有外部時間時，正常重開後仍 OSF=1）；T12 斷電保持（硬體段 H3 已做）；T13 provd 讀 V8；T14 回滾到舊槽；T15 本機無特權負向；T16 重放被拒。全部加進 daily-validation（破壞性的標記 DESTRUCTIVE）。

## 21. 本單檢查清單（不另外開單）

- [ ] batpower 改用 uptime 算經過時間（#239 處理時一併）
- [ ] `owner-reset` 的 p6 清理是否包含 faketime 下限（§9 F6 待確認）
- [ ] faketime save 的 tmp 名稱是否固定（§13 待確認）
