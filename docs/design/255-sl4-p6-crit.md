# #255 ③ SL-4：p6 的存取限制與 `batman-storage.crit` 契約 — 設計 v3（凍結）

**狀態：凍結，2026-12-03。** 審查兩輪（使用者規則：最多兩輪）：第 1 輪兩位 APPROVE-WITH-CHANGES（2 個設計 MAJOR，v2 處理）；第 2 輪兩位 APPROVE-WITH-CHANGES、沒有設計 BLOCKER / MAJOR（紀錄 `sl4/review-r1-summary.md`、`sl4/review-r2-summary.md`）。v3 = v2 + 第 2 輪的 MINOR + §4.4（使用者 2026-12-03 要求：資料區的狀況要讓使用者看得到）。**§4.4 沒有經過審查**：使用者 2026-12-03 決定加進設計後直接凍結，靠測試與節點實測把關。第 2 輪列為實作細節的項目在 §15 各有測試。

2026-12-03。基準（已凍結、不重審）：`docs/design/255-state-layout.md`（§5 第二段判定、§9 擁有權、§11、§14 第 131 行）、SL-3 設計、main 7fdbef7。對照三份參考：既有平台（§3）、節點狀態圖 `lifecycle-states-v3.md`（§10）、威脅模型 `docs/design/255-threat-model.md`（§11、§13、§14）。

本文只定 #255 ③ 的三項：p6 的存取限制、`batman-storage.crit` 由誰在什麼時候寫、拿掉 `.seeded` 判斷。

改動的檔案：`95-batman-storage`（與同步副本 `deploy/provisioning/uci-defaults/95-batman-storage`）與它產生的 `batdata-mount` init；新增一個 rom 內的 shell 函式庫 `/usr/lib/batman/p6.sh`；`batman-autocommit` 一行；`platform-ab.sh` 一行。helper（Go）不改。

## 0. v1 → v2 變更（第 1 輪審查，紀錄 `sl4/review-r1-summary.md`）

| 第 1 輪 | v2 的處置 |
|---|---|
| A-1、B-M1（MAJOR）：95 在產生 init 之前就結束的路徑沒有 crit | §4.2 規則 R-a：95 的每個拒絕路徑寫 crit 並 `exit 1`（hook 留著、每次開機重跑） |
| A-2（MAJOR）、B-m6：「一份 `recover_ext4`」沒有呼叫契約 | §4.0：函式搬進 rom 的函式庫 `p6.sh`，95 與 init 都 source；函式只吃參數，不靠繼承的變數 |
| A-3、B-m4：chmod 沒檢查擁有者；§13 說少了 root 在 p6 上做的事 | §4.1 第 2 步加擁有者檢查；§14 照實列出 |
| A-4：拿掉 `nosuid` 的退路 | §12 A6：不成立時回到使用者，不自行拿掉 |
| A-5：e2fsck 每次開機都可能解析卡上的內容 | §14 記為 B8 之下的已接受項 |
| A-6：crit 可能多行 | §4.2 格式：寫入前壓成一行 |
| A-7：沒有 init 被手動 start / restart 的列 | §9 補 |
| A-8：第一次開機 `boot()` 跑一次還是兩次 | §15 D1 |
| B-m2：掛載選項不只一個執行點 | §4.0：只有 `p6_mount` 一個函式掛 p6；已掛著時核對選項；sysupgrade 第二階段的私有掛載補選項並補一列 |
| B-m3：兩個讀者不一致 | §4.2：autocommit 只要有 crit 就判不健康 |
| B-m5：測試缺口 | §15：N-f、診斷包、`apps/` 與 `docker/` 探測、D5 |
| 自查（使用者 2026-12-03 問）：沒對節點狀態圖 | §10 |

v2 → v3（第 2 輪，全部 MINOR）：

| 第 2 輪 | v3 的處置 |
|---|---|
| A-1、B-6：還會「沒掛、沒 crit」的情況少列 | §4.2 規則 R-b（95 結尾的總檢查）與剩餘情況清單 |
| A-2、B-1：p6 根目錄沒檢查模式 | §4.1 第 3 步 |
| A-3：其他 root 寫入者會把目錄建成 `0755` | §4.1 第 2 步：init 內建立目錄一律 `0700`；其餘每次開機重設 |
| A-4、B-9：p6 被刻意卸載時 docker / health 會不會寫到 overlay | §12 A12（節點測試 D4、D6） |
| A-5、B-7：§10 少走 F3-li、S-bypass；標籤；狀態圖與基準設計要同步 | §10 |
| B-2：已認領節點遇到 `p6 layout` 的補救 | §10、crit 理由帶補救方法 |
| B-3：`batdata.dev` 沒列 | §4.2、§5、§6 |
| B-4：修復時間沒有上限 | §15 D3（門檻 60 秒，超過回到使用者） |
| B-5：試用退回後理由留不下來 | §15 D6；留不下來記 #255 ⑦。**2026-12-14 依 D6 記成已知限制**：crit 就是 p6 沒掛上，`aclog` 只在 p6 掛著時寫（`batman-autocommit:69-70`），syslog 與 kmsg 在退回那次重開後消失（47ee 沒有 pstore 紀錄）；已提交的槽上 p6 也壞時，下一次開機照樣報 p6（`255-radio-owner-probes.md` 第 1 批） |
| A-6、A-7、A-8、B-8 | §4.0、§15 T6b、CI |
| 使用者 2026-12-03：「使用者最擔心狀況不明，應該要有介面讓他們知道狀況。app 也好，燈號也好」 | §4.4 |

## 1. 問題（現況，實查）

| # | 現況 | 證據 |
|---|---|---|
| P1 | p6 掛載不帶任何限制選項（`rw,relatime`） | 節點 02 `/proc/mounts`；`95-batman-storage:614` |
| P2 | `state/`、`log/`、`crash/` 是 `0755`，一般帳號讀得到 `join.log`、`autocommit.log`、列得出 `state/` | `probes/sl4-p6-nobody-read.txt` |
| P3 | 節點上有不在 jail 裡的非 root 行程：gpsd、avahi-daemon（帳號 nobody） | 節點 02 `ubus call service list` |
| P4 | crit 只有 `95-batman-storage`（每個槽第一次開機跑一次、跑完被刪）會寫；每次開機都跑的 init 掛載失敗只留一行 kernel log。crit 在 tmpfs，重開就沒了 | `95-batman-storage:271, 290-328, 614` |
| P5 | 所以 p6 壞掉的節點，第二次開機起 helper 看到「p6 沒掛、沒有 crit」→ Pending，永遠到不了設計 §5 的「p6 修不了 → F5」 | `stage2.go:54-59`；`s89.go:96-100` |
| P5b | 95 在產生 init 之前就拒絕並 `exit 0` 的路徑（認不出資料分割區、分割區是系統區、缺工具）：這次與之後每次開機都沒有 crit、也沒有 init | `95-batman-storage:86, 95-101, 124-132, 339`；`crit()` 定義在 271、RUNDIR 區塊在 142 |
| P6 | crit 的讀者還有 autocommit，而且只在 p6 沒掛時才看 | `batman-autocommit:502` |
| P7 | `p5_never_seeded` 讀 p5 的 `.seeded`；#255 的卡沒有這個檔。只在 Pi 3 卡上被問到 | `95-batman-storage:178-184, 211` |
| P8 | 一般帳號執行 p6 上 setuid root 的檔案會拿到 root | `probes/sl4-p6-nosuid-remount.txt`（改前 euid=0；`nodev,nosuid` 後 euid=65534） |

## 2. Prior art

- 資料區掛載時去掉 setuid 與裝置節點的效力：Android 參考裝置的 `/data` 用 `nodev,noatime,nosuid`（https://android.googlesource.com/device/google/cuttlefish/+/refs/heads/main/shared/config/fstab.in ）；`mount(8)` 的 `nodev` / `nosuid` 是通用選項。
- 每個元件的資料目錄只給該元件：Android app 目錄 `0700`（https://source.android.com/docs/security/app-sandbox ）；systemd `StateDirectory=`（https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html ）。
- 開機時資料檔案系統檢查失敗要有明確的訊號：systemd `systemd-fsck@` 失敗 → `emergency.target`（https://www.freedesktop.org/software/systemd/man/latest/systemd-fsck@.service.html ）；Android fs_mgr 回 `FS_MGR_MNTALL_DEV_NEEDS_RECOVERY`。
- 本設計照的模式：**掛載選項 + 目錄權限（Android / POSIX）**，以及**「檢查失敗 → 一個機器可讀的訊號 → 判定元件 fail-closed」（systemd 的模式，訊號用既有的 RUNDIR 旗標檔）**。開機腳本共用的函式放進 rom 的 shell 函式庫，是這個 repo 既有的做法（`rundir.sh`、`otatrace.sh`、`bootfacts.sh`）。
- 專利：查到的頁面與原始碼都沒有出現專利號碼；用的都是通用的 POSIX 權限與掛載選項。

## 3. 現成平台對照

來源由子代理讀官方頁面與原始碼取得（2026-12-03）；openwrt.org wiki 擋自動讀取，OpenWrt 的部分讀原始碼（fstools、procd 讀 master，不是 24.10 釘住的版本）；引文未逐字再比對。

| 平台 | 存取限制提供什麼 | 資料區壞掉時做什麼 | 來源 |
|---|---|---|---|
| OpenWrt block-mount（fstools） | 每個 mount 的 `options` 可設 `nosuid` / `nodev` / `noexec` | `check_fs` 先跑 `e2fsck -p`，失敗只記 log、照樣掛；掛載失敗只記 log，**沒有給其他程式的訊號** | https://raw.githubusercontent.com/openwrt/fstools/master/block.c |
| OpenWrt procd jail | 服務只看得到列出的掛載路徑；user / group / capabilities / no_new_privs | — | https://raw.githubusercontent.com/openwrt/openwrt/openwrt-24.10/package/system/procd/files/procd.sh |
| Android | `/data` `nodev,nosuid`（沒有 `noexec`）；app 目錄 `0700` | e2fsck；掛不上且可格式化就格式化重試；再不行回「需要 recovery」 | https://android.googlesource.com/platform/system/core/+/refs/heads/main/fs_mgr/fs_mgr.cpp |
| ChromeOS | 使用者資料區不可有執行檔、裝置節點 | 留診斷紀錄後整區重建 | https://chromium.googlesource.com/chromiumos/platform2/+/HEAD/init/startup/stateful_mount.cc |
| systemd | `StateDirectory=`、`ProtectSystem=strict` | fsck 失敗 → emergency.target（除非 `nofail`） | https://www.freedesktop.org/software/systemd/man/latest/systemd-fsck@.service.html |
| RAUC | 沒有指引 | 沒有指引 | https://rauc.readthedocs.io/en/latest/advanced.html |

結論：

- **存取限制：採用平台功能**（核心的 `nodev` / `nosuid`、POSIX 目錄權限與擁有者、既有的 procd jail）。
- **由誰掛 p6：不改用 block-mount，沿用既有的 batdata-mount。** 需求：設計 §5 的第二段判定要一個機器可讀的「p6 修不了」訊號（N36、R100），block-mount 掛載失敗只記 log。batdata-mount 與 crit 旗標都已存在，這次補上「每次開機都寫」。
- **壞掉之後：不照 Android / ChromeOS 自動格式化。** 需求：p6 的 `state/prov-state` 是第二段判定的見證，自動重建等於讓弄壞 p6 的人洗掉見證（F11 / R67）。

使用者決定 2026-12-03：存取限制採用平台的掛載選項與檔案權限；crit 補上每次開機寫入；不自動格式化；破壞性測試可清 bench 節點的 p6。

## 4. 設計

### 4.0 一個函式庫，一個掛載點

新檔 `/usr/lib/batman/p6.sh`（rom、root `0644`，被 source）。95 與 init 都 source 它；rom 是 squashfs，兩者拿到的是同一份。函式只吃參數與 `RUNDIR`，不靠呼叫者的其他變數：

| 函式 | 做什麼 |
|---|---|
| `p6_has_fs DEV` | 讀 ext4 magic（現有 `has_fs`） |
| `p6_crit REASON` | 理由壓成一行（換行與控制字元換成空白、截 200 字元）→ 寫 kernel log → `mark batman-storage.crit` |
| `p6_recover DEV` | 現有 `recover_ext4` 原樣搬來。磁碟名由 `DEV` 自己推出（`/sys/class/block/<dev>/..`），推不出就不比對 I/O 錯誤、直接視為有 I/O 錯誤（不修、寫 crit） |
| `p6_mount DEV MOUNT` | **唯一掛 p6 到 `/opt/batdata` 的地方**：見 §4.2 的流程。回傳 0 = 掛著而且選項與目錄都對 |

- `p6.sh` 自己 source `rundir.sh` 並呼叫 `batman_rundir`（不靠呼叫者的 `mark` / `RDOK`）；寫 RUNDIR 一律經它。
- `p6_recover` 與 `p6_mount` 第 5 步在開始 e2fsck 前後記時間；修好了就寫 RUNDIR `batdata-mount.repaired`（一行：`<秒數> <做了什麼>`），並在 p6 掛上後往 `log/storage.log` 追加一行（時間、boot id、秒數、做了什麼；超過 64 KiB 只留後半）。
- 95 第 3 步（`:342`）改呼叫 `p6_recover`；`boot()`（`:614`）與修正重開失敗後的還原（`:481`）改呼叫 `p6_mount`。
- 函式庫讀不到（rom 損壞）→ 95 與 init 都寫 kernel log、不掛 p6、盡力寫 crit（直接 `printf` 到 RUNDIR）。
- sysupgrade 第二階段的私有掛載（`platform-ab.sh:263`，掛在 RUNDIR 下的 `p6t`，root `0700`，只寫 OTA 軌跡）：選項加上 `nodev,nosuid`。它不是 `/opt/batdata` 的掛載，不經 `p6_mount`（第二階段在 ramfs 裡，沒有 init）。

### 4.1 p6 的存取限制

1. `p6_mount` 掛 p6 時帶 `-o nodev,nosuid`。不帶 `noexec`：容器映像（`docker/`）要能執行。已經掛著時核對 `/proc/mounts` 的選項，少了就 `remount` 補上；補不上 → crit（`p6 options`）。
2. 掛上之後、任何寫入之前，檢查 `state/`、`log/`、`crash/`：
   - 不存在 → 以 `0700` root 建立（init 本體裡其他 `mkdir -p "$LOG"` / `"$CRASH"` / `state` 也改成 `0700`）。別的 root 程式在執行期把目錄重建成別的模式（例如清除之後）→ 下次開機重設；到重開之前的空窗接受。
   - 是一般目錄而且擁有者是 root → `chmod 0700`（每次開機，冪等；舊節點因此被修正）。
   - 是符號連結、不是目錄、或擁有者不是 root → 不 chmod、不 chown，寫 crit（`p6 layout`）、卸載 p6。
3. p6 根目錄維持 `0755` root（docker 與 `apps/` 要能穿過）。**先檢查根目錄、再檢查三個目錄**：根目錄的擁有者不是 root，或群組 / 其他人可寫（`rundir.sh:29` 的同一條規則）→ 寫 crit、卸載。`p6 layout` 的 crit 理由帶補救方法：`p6 layout: <哪個路徑、哪裡不對> — fix owner/mode as root and reboot, or re-flash`。`docker/`、`apps/`、`lost+found`、`.faketime` 的權限不動，由各自的擁有者管（§15 D1 探測現況）。
4. 檔案模式不逐檔改：目錄 `0700` root 之後，非 root 走不進去。既有寫入者不改。
5. provd 維持現狀：procd jail 的掛載清單不含 `/opt/batdata`，也不含 RUNDIR。加一條測試釘住。

範圍說明：`nosuid` 管的是主機上直接執行 p6 上的檔案。容器內部的 setuid 由容器自己的 overlay 掛載與 `no-new-privileges`（`payload-run:160, 269`）管，不是本設計的主張。

### 4.2 `batman-storage.crit` 契約

寫入者只有 batdata-mount 這個元件：95（S10，uci-defaults）與 init `boot()`（S11），同一次開機裡依序執行、不並行，都經 `p6_crit`。

**規則 R-a（95 的拒絕路徑）**：RUNDIR 與 `p6.sh` 的載入移到 95 最前面。95 在產生 init 之前每一個「拒絕、不繼續」的出口（`:86` 認不出資料分割區、`:95-101` 是系統區、`:124-132` 建不出分割區、`:135`、`:339` 缺 mkfs）都改成：`p6_crit <理由>`，然後 `exit 1`。uci-defaults 的規則是回傳非 0 的 hook 不刪、下次開機重跑（`:135`、`:251` 已在用），所以這些節點每次開機都會重新判定、重新寫 crit。`:106`「已經掛著」不是拒絕，維持 `exit 0`。

**規則 R-b（95 結尾的總檢查）**：95 走到最後（呼叫過 init 的 `boot` 之後）：p6 沒掛而且沒有 crit → `p6_crit "data partition not mounted after first-boot provisioning"`；init 檔不存在或沒有 enable → `exit 1`（下次開機重跑）。

**之後仍會「沒掛、沒有 crit」的情況（都是 fail-closed 的 Pending，只維持一次開機）**：RUNDIR 建不起來；`:251`（剛擴充分割表、核心還沒重讀：刻意 `exit 1`，下次開機就正常）。`:135`（分割區還沒出現）在 R-a 之後會讓未認領的節點在那一次開機判 F5，下次開機重判。

**`batdata.dev`**（`boot()` 寫、sysupgrade 第二階段讀：`95-batman-storage:618`、`platform-ab.sh:259`）：只在 `p6_mount` 回傳 0 時才寫。p6 被判不可用時第二階段因此不會去掛它、不會往裡面寫。

**`p6_mount` 的流程**（每次開機由 `boot()` 呼叫）：

| 步驟 | 條件 | 動作 |
|---|---|---|
| 1 | `DEV` 不是 block device | crit `no data partition`，回傳 1 |
| 2 | 已經掛著 | 核對選項（§4.1 第 1 步）→ 跳到 6 |
| 3 | 沒有 ext4 magic | `p6_recover`（重讀 3 次 → 卡有 I/O 錯誤就不修 → e2fsck -fy，含備份 superblock）；失敗時它已寫 crit，回傳 1 |
| 4 | 掛載（`nodev,nosuid`） | 成功 → 6 |
| 5 | 掛載失敗、有 ext4 magic、卡沒有 I/O 錯誤 | `e2fsck -p` 一次，再掛一次；仍失敗 → crit（`mount failed: <錯誤>`），回傳 1 |
| 6 | 掛上了 | §4.1 第 2、3 步；不通過 → crit、卸載、回傳 1。通過 → 刪掉這次開機稍早留下的 crit，回傳 0 |

- **永不格式化**：`p6.sh` 裡沒有 mkfs。既有規則不變：只有 95 自己剛建立的分割區（`P3MARK`）可以格式化。
- **格式**：RUNDIR（tmpfs、root `0700`，#280）下的一般檔，**剛好一行**、非空。
- **有效期**：這一次開機。
- **讀者**：
  - helper：只看存在與否（`s89.go:100`，`Lstat`），而且先看 crit 再看掛載狀態（`stage2.go:54`）。
  - autocommit：`health_ok` 改成**只要 crit 存在就不健康**（今天只在 p6 沒掛時才看）。兩個讀者因此一致：有 crit = p6 不可用，不管掛載狀態。
- **缺、過期、格式不對時**：
  - 沒有 crit、p6 沒掛 → helper 維持 Pending（fail-closed：存取面全關）。本設計之後還會落在這裡的只有 RUNDIR 建不起來；那時 helper 自己也寫不了判定。
  - crit 是空檔或不是一般檔 → helper 仍判 F5（只看存在）；autocommit 也判不健康（改用存在判斷，不用 `-s`）。
  - crit 存在而 p6 掛著（步驟 6 卸載失敗）→ 兩個讀者都以 crit 為準。
- **誰寫得了**：只有 root。provd 的 jail 沒有 RUNDIR。

讀到 crit 之後的判定是已凍結的設計，不改；逐狀態的行為見 §10。

### 4.3 `.seeded` 判斷改讀 R 的 HEAD（2026-12-03 CI 之後更正）

原本（v1–v3 凍結時）寫的是「刪掉 `p5_never_seeded`，Pi 3 卡一律不在節點上重寫分割表」，理由是 Pi 3 不是支援平台。**這是錯的**：repo 的規則是 A/B 機制兩個板共用、兩個板都要測（`.github/workflows/ab-shared-change.yml`、`docs/boards-and-builds.md` §6），而且 `tests/ab-card-invariants.sh` 的 `SOC=bcm2710` 明確要求「沒設定過的 Pi 3 卡第一次開機要擴充 p6」。我本機沒跑 `SOC=bcm2710` 那一輪，CI 的 ab-card job 抓到（3 項 FAIL）。

更正後：

- 函式改名 `p5_never_provisioned`，規則是：p5 以 `ro,noload` 掛載（不重放 journal、不寫入），**沒有 v1 的 `.seeded`，而且沒有 `/v2/HEAD` 或 HEAD 第 2 行是 `factory <n>`** → 沒設定過，Pi 3 卡可以擴充。HEAD 是 `gen …`、是連結、讀不到或格式不對 → 當成設定過，不重寫 MBR（fail-safe 不變）。
- 這修掉原本的問題：只看 `.seeded` 時，每一張 #255 卡（認領過的也一樣）都被判成沒設定過。
- R 的讀者多一個：95 在第一次開機唯讀看 HEAD 的一行，只用來決定 Pi 3 卡要不要擴充；R 的狀態仍然只有 helper 判定（基準設計 §9 的讀者欄補這一筆）。
- Pi 4 / CM4 卡：不問這個函式，行為不變。
- 測試：`tests/ab-card-invariants.sh` `SOC=bcm2710` 加 5 項（factory HEAD → 擴充；`gen` / 壞掉的 HEAD → 不擴充、sector 0 不變）。**Pi 3 真機沒有測。**

### 4.4 讓擁有者知道資料區的狀況（使用者 2026-12-03；未經審查）

不新增管道，接到節點既有的健康回報上：`halow-status` 的檢查清單（`halow-status:62-66`）已經餵給網頁狀態頁、手機的 `status.get`（等級在 key 2：`status.go:162, 196`）與診斷包；紅燈由 `meshled` 的系統層檢查驅動（`meshled:86-110, 244-262`）。

| 狀況 | 來源 | `halow-status` 加的檢查 | 手機（`status.get`） | 紅燈（`meshled`） |
|---|---|---|---|---|
| 資料區不可用 | crit 存在 | `WARN storage "data partition unavailable: <crit 的理由> — no firmware update, no logs"` | key 2 = 1（降級）；擁有者的完整回答（key 15）多一個字串欄 `health`，內容是 `halow-status` 的結論句 | `check_system` 加一項：crit 存在 → `fail storage` → FAULT（2.5 Hz） |
| 這次開機修復過 | RUNDIR `batdata-mount.repaired` | `WARN storage "data partition was repaired at this boot (<N> s) — the card may be failing or power was cut"` | 同上（降級 + 結論句） | 不變 |
| 修復進行中 | — | —（S10 / S11，健康回報與網路都還沒起來） | 看不到 | `p6_recover` / 第 5 步開始 e2fsck 前，把紅燈設成 1 Hz（與 `meshled` 的 BOOTING 同一個樣式）；`meshled` 在 S99 啟動後接手 |

- 等級用 WARN（降級但還能工作），不用 CRIT：已認領的節點網路功能照常，符合 `halow-status:9-10` 的定義。
- 紅燈是 FAULT 時綠燈照 `meshled` 既有規則熄滅（「系統層不乾淨，綠燈不說話」），這次不改這條規則。
- `halow-status` 順手修正：p6 沒掛時 `df /opt/batdata` 回報的是系統分割區，「資料區快滿」那一項在 p6 沒掛時不評估。
- 實作時發現（2026-12-03，測試 T20）：`halow-status` 的結論句只講最嚴重的那一項。節點同時有更嚴重的問題（例如沒入網）時結論句不會提資料區，所以完整回答另外加 `storage` 欄，照抄 `storage` 這一項檢查自己的訊息（有才帶）。
- `health`、`storage` 欄只在完整回答裡（擁有者 / 管理員），成員拿不到（成員只有 key 1，`status.go:190`）。**手機畫面顯示這個欄位是 #255 ⑦ 的事**；在那之前擁有者在手機上看到等級「降級」，原因在網頁狀態頁與診斷包。
- 燈號的寫入者：`meshled` 仍是執行期唯一的寫入者；`p6.sh` 只在 S10 / S11（`meshled` 還沒啟動）寫一次，時間上不重疊。燈的 sysfs 節點不存在（非 Pi 平台、build host）→ 跳過，不算錯。

### 4.5 資料區不可用時容器服務不啟動（實作中發現，使用者 2026-12-03 決定做；未經審查）

節點實測（D4、D6，2026-12-03）：p6 沒掛時 dockerd 照常啟動，把 data-root（`/opt/batdata/docker`）建在 overlay 上（02 上 313 KiB、driver 變成 vfs）。這是 SL-4 之前就有的行為，但 SL-4 多了一條會走到這裡的路（檔案系統是好的、目錄形狀不對而被拒絕）。第 2 輪審查 A-4 / B-9 要求的節點測試就是這一項。

- 既有的服務閘門（`gate.sh`，基準設計 §6.2）的 payload 類（dockerd、batman-ots-firstload、batman-payload-*）原本的條件是判定 valid；加上「資料區可用」：`/opt/batdata` 是掛載點，而且沒有 `batman-storage.crit`（連結也算有）。
- 其他類（ssh、web、openmanetd）不看資料區：擁有者要進得來才修得了。
- 拒絕時記一行 log；擁有者從健康回報知道原因（§4.4）。
- `p6 layout` 的補救方法因此改成「以 root 修正擁有者 / 模式後**重開**，或重燒」（只重啟 batdata-mount 不會把已被拒絕的容器服務帶起來）。
- 測試：`tests/prov-p2/gate-255.sh` 加 19 項（掛著 / 沒掛 / 別的掛載點 / 有 crit / crit 是懸空連結；web、ssh、openmanetd 不受影響；拒絕有 log）；節點 D4、D6 檢查 dockerd 沒有執行、overlay 上沒有新的 `/opt/batdata` 內容。

## 5. 擁有權

| 資源 | 寫入者（唯一） | 讀者 |
|---|---|---|
| `/opt/batdata` 的掛載與選項 | batdata-mount（經 `p6_mount`） | 全部 |
| `state/`、`log/`、`crash/` 的目錄權限 | batdata-mount | — |
| RUNDIR `batman-storage.crit` | batdata-mount（95 + init，依序，經 `p6_crit`） | helper、autocommit |
| p6 的檔案系統修復（e2fsck） | batdata-mount，只在未掛載時 | — |
| `/usr/lib/batman/p6.sh` | 映像建置（rom） | 95、init |
| RUNDIR `batdata-mount.repaired` | batdata-mount（經 `p6.sh`） | halow-status |
| RUNDIR `batdata.dev` | batdata-mount，只在 `p6_mount` 成功時 | platform-ab 第二階段 |
| p6 `log/storage.log` | batdata-mount | 診斷包、人 |
| 紅燈（`/sys/class/leds/PWR`） | 執行期：meshled；S10 / S11 修復期間：batdata-mount（meshled 尚未啟動） | 人 |
| `status.get` key 15 的 `health` 欄 | helper（照抄 `halow-status json` 的 `health.verdict`） | 手機 app（顯示在 ⑦） |
| sysupgrade 第二階段的私有掛載 `p6t` | platform-ab（不變） | platform-ab |
| p6 `state/prov-state` | helper（不變） | helper 第二段、autocommit |
| p6 上其他檔案的內容 | 各自既有的擁有者（不變） | — |

沒有新增第二個寫入者。

## 6. 契約

| 介面 | 寫 | 讀 | 有效 / 格式 | 缺、過期、壞 | 誰寫得了 |
|---|---|---|---|---|---|
| `batman-storage.crit` | batdata-mount | helper、autocommit | 本次開機；一行 | §4.2 | root |
| p6 掛載狀態 | 核心 | helper、autocommit、其他 | 本次開機 | 沒掛 = 不可用 | root |
| `state/`、`log/`、`crash/` = root `0700` | batdata-mount | 核心強制 | 掛載期間 | 形狀或擁有者不對 → crit、卸載 | root |
| `p6.sh` 的函式（參數見 §4.0） | rom | 95、init | 映像壽命 | 讀不到 → 不掛、crit | 建置 |
| `batdata-mount.repaired` | batdata-mount | halow-status | 本次開機；一行 `<秒數> <文字>` | 沒有 = 沒修過；格式不對 → 顯示「修復過」不帶秒數 | root |
| `batdata.dev` | batdata-mount | platform-ab 第二階段 | 本次開機；裝置路徑 | 沒有 → 第二階段不掛 p6、軌跡只進 kmsg（既有，`platform-ab.sh:258-259`） | root |
| `status.get` key 15 `health` | helper | app | 字串，最長 200 字元；`halow-status` 過期時整個 key 15 是 `stale`（既有） | 沒有這個欄 = 舊節點，app 照舊 | — |
| 95 的結束碼 | 95 | OpenWrt uci-defaults | 0 = 完成、刪掉 hook；非 0 = 留著、下次開機重跑 | — | root |
| provd jail 不含 p6、RUNDIR | `batman-provd` init（既有） | procd | 服務存活期間 | 測試釘住 | root（rom） |

## 7. 指令 × 欄位

不新增、不更改任何協定動詞，也不改 R 的任何欄位。

| 儲存項 | 寫入者 | 秘密？ | 來自網路？ | 可退回？ |
|---|---|---|---|---|
| RUNDIR `batman-storage.crit` | batdata-mount | 否 | 否（本機檢查結果） | 重開重判 |
| p6 目錄權限 | batdata-mount | 否 | 否 | 每次開機重設 |
| p6 掛載選項 | batdata-mount | 否 | 否 | 每次開機重設 |

## 8. 功能 × 功能

| 互動 | 結果 |
|---|---|
| crit × OTA 試用槽 | autocommit 判不健康 → 不提交，期限到退回；理由進 autocommit 的訊息 |
| crit × 第二段判定 | factory-pending → F5 p6-broken；`reset-progress` 在時 Pending 優先（既有，`stage2_test.go:58`） |
| crit × 認領 | F5 不開認領窗口（既有） |
| crit × 已認領節點的 R 提交 | 提交照常成立；之後更新 p6 見證失敗只記 log（`sl3.go:410-412`） |
| crit × OTA 安裝 | helper 拒絕（`updwork.go:129-131`「p6 is not mounted」，既有） |
| crit × joinwatch | 不寫 p6、不做自動重開（`joinwatch:170, 235`，既有） |
| 95 `exit 1` 重跑 × 之後修好了卡 | 下次開機 95 認得出分割區 → 照正常路徑走完、`exit 0`、hook 刪掉 |
| `nosuid` × 容器 | 見 §4.1 範圍說明；出貨容器要在節點上確認不受影響（§12 A6） |
| `nodev` × overlayfs whiteout | 節點上確認（§12 A7） |
| 目錄 `0700` × 網頁診斷包 | uhttpd 是 root，讀得到（§15 D1 測）；對外門檻是 #439 |
| 目錄 `0700` × provd | provd 看不到 p6（jail） |
| e2fsck × 線上擴充（resize2fs） | e2fsck 只在未掛載時跑，擴充在掛上之後（順序不變） |

## 9. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| install / first run（新卡第一次開機） | 95 建立 / 檢查 p6、產生 init、呼叫 `boot` | 一樣，經 `p6.sh`；拒絕路徑寫 crit、`exit 1` | T1、T6b、D1 |
| start（一般開機） | init 掛 p6；失敗只留 log | `p6_mount`：修一次 → 仍失敗寫 crit | T2–T5、D3、D4 |
| init 在執行期被 `start` / `restart` | `start` = `boot`；`stop` 卸載 | `start` 重新核對選項與目錄，可能刪掉或寫上 crit；helper 已下的 F5 不因此改變（判定只在開機時做） | T12 |
| clean stop（關機） | 寫關機日誌、卸載 | 不變 | D1 |
| restart（reboot） | 同 start | 同 start | D1 |
| upgrade and rollback（OTA 升級與退回） | 新槽第一次開機重跑 95 | 一樣；舊節點的 `0755` 目錄在新槽被改成 `0700`；退回舊槽後目錄仍是 `0700`（舊映像的寫入者都是 root） | D2 |
| sysupgrade 第二階段 | platform-ab 把 p6 私下掛在 RUNDIR 的 `p6t`（`rw,noatime`）寫軌跡 | 加 `nodev,nosuid`；其餘不變 | D2（軌跡照寫） |
| downgrade（降版到沒有這個改動的版本） | — | 舊版照舊掛（不帶選項）、不寫 crit；目錄 `0700` 留著，無害 | D2 |
| crash / crash loop（當機） | 不乾淨關機後照常掛（ext4 journal） | 一樣；掛不上才進修復 | T3 |
| power loss（斷電） | 同上 | 同上；e2fsck 中途斷電 → 下次開機重跑 | T3、D3 |
| 修正重開失敗後的還原（`:481`） | 裸 `mount` | `p6_mount`（選項與目錄檢查一樣） | T13 |
| restart of each dependency（依賴重啟） | init 是 boot 型，沒有常駐行程；helper respawn 重讀 crit | 不變 | 既有 N19 |
| every platform（平台） | Pi 4 / CM4；Pi 3 不支援 | Pi 4 / CM4 一樣；Pi 3 卡不再擴充 p6（§4.3） | T7（離線）；Pi 3 真機不測 |

## 10. 節點狀態圖對照

對照 `lifecycle-states-v3.md`（§2 主狀態、§4 旁支、§5 轉移）。每列寫「p6 不可用（有 crit）時」節點怎樣、擁有者看到什麼。p6 正常時，本設計在任何狀態都只多了掛載選項與目錄權限，沒有行為差異。

| 狀態 / 轉移 | p6 不可用時 | 擁有者看到 / 能做 |
|---|---|---|
| M1 → F1（T2 第一次開機） | 95 寫 crit；之後同 F1 | 同 F1 |
| F1 未認領 | 第二段判 F5 p6-broken：上鎖、不開認領、不換槽（基準 §5、§11） | 認領不了；救法是換卡或重燒（T11） |
| F3 已認領 | 判定不變（第二段只在 factory-pending 執行），擁有者的存取照常；T5 / T6 的 R 提交成立，p6 見證更新失敗只記 log；不留日誌 | 管理動作照常；狀態回報等級「降級」、網頁狀態頁與診斷包有原因、紅燈 2.5 Hz（§4.4）。`p6 layout`（檔案系統是好的、目錄形狀不對）時補救：root 修正擁有者 / 模式後 `batdata-mount start`，否則重燒；OTA 修不了它（安裝需要 p6） |
| F3-li 已認領、上鎖未完成 | 同 F3（`claim.replay` 不經 p6） | 同 F3 |
| S-bypass（`batman_bypass=1`，只有 bench） | 判定是 `f5 bypass`、第二段不執行；p6 的掛載、選項、目錄權限與 crit 照常（batdata-mount 不看 bypass） | bench 操作者：同上的健康回報 |
| F4 網路成員 | 同 F3；mesh 照常；joinwatch 不記錄、不自動重開 | 同 F3 |
| F5 無效 | 已經上鎖；crit 只影響 factory-pending 時的原因字串 | 依 F5 原因處理（狀態圖 §3） |
| F6 恢復原廠中（T8，⑦ SL-6 才實作） | `reset-progress` 在時第二段維持 Pending（既有規則優先於 crit）；T8 的「p6 清除」做不了 → 留給 SL-6 定（本設計只保證到時讀得到 crit） | SL-6 定 |
| S-slot 試用槽（T15 OTA） | autocommit 判不健康、不提交，期限到退回舊槽 | 更新沒有生效；autocommit 的訊息帶 crit 的理由 |
| T15 安裝新映像 | helper 拒絕（p6 沒掛，既有） | 更新被拒 |
| T11 重燒、換卡 | 新卡走第一次開機 | 新卡 |
| T18 / T19 身分不符 | 與 p6 無關 | 不變 |
| F7 / T16（v1.6 轉換） | 狀態圖仍標 [2.0]，基準設計 §15 已拿掉（使用者 2026-12-01）；不適用 | 不適用 |
| F8（格式升級中） | 狀態圖標「規則 [2.0]」：v2.0 只有規則、沒有實際的格式升級路徑；發生時同 F3 / F4 | 同 F3 |
| F2、FM、F9 | v2.3 / #13，v2.0 沒有 | 不適用 |

- **F4 的燈號**：紅燈 FAULT 時綠燈照既有規則熄滅，所以 p6 壞掉的成員節點綠燈不亮，雖然 mesh 還在運作。擁有者要看健康回報才知道 mesh 正常。
- **留給 #255 ⑦**：手機畫面顯示 `health` 欄的原因句；F6（恢復原廠中）遇到 p6 不可用的處理。
- **隨本單同步的文件**：`lifecycle-states-v3.md` §4 的 S-p6（「不影響判定」→「factory-pending 時修不了判 F5；其餘不影響判定、健康回報降級」）與 §3 的 F5 原因表（補 `p6-broken`）；基準設計 §9 的 crit 讀者欄（補 autocommit、halow-status、meshled）。

## 11. DFD 與信任邊界

依 `docs/design/255-threat-model.md` §2、§5.6。

- 沒有新的資料流、新的行程或新的對外輸入。
- 觸及的邊界：**B8**（拿得到卡的人 ↔ SD 卡：p6 是明文，離線可任意改寫）；**B15**（節點上其他本機程式 ↔ root 的資源）。
- 觸及的流程：**F11**（買家驗證出廠狀態 / R67）；**F14**（更新：autocommit 讀 crit）。
- 新元素：`p6.sh`（rom 內的函式庫，不是新的行程或資料儲存）。

## 12. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | init 在 S11 寫得了 RUNDIR | `95-batman-storage:393-398, 618`；節點 02 RUNDIR 有 `batdata.dev` |
| A2 | helper 在 S89 讀 crit，晚於 S10 / S11 | 節點 02 `/etc/rc.d`：`S11batdata-mount`、`S89batman-provhelper` |
| A3 | helper 只看 crit 存在與否，且先看 crit | `s89.go:92, 100`；`stage2.go:54` |
| A4 | 會讀 p6 三個目錄的程式都是 root | 節點 02：uhttpd root；provd jail 掛載清單 5 項；`probes/sl4-p6-nobody-read.txt` |
| A5 | 節點有 e2fsck | 節點 02 `/usr/sbin/e2fsck` |
| A6 | 出貨容器在 `nosuid` 的 p6 上照常運作 | **未驗證**（02 的 docker 沒有映像）。實作時在節點上跑 OTS 容器確認。**不成立 → 停下來回到使用者**，不自行拿掉 `nosuid` |
| A7 | overlayfs 在 `nodev` 的 p6 上正常 | **未驗證**；同 A6 |
| A8 | busybox `mount` 接受 `nodev,nosuid`，而且真的擋 setuid | `probes/sl4-p6-nosuid-remount.txt`（節點 02 實測） |
| A9 | `IS_PI3` 在 Pi 4 卡上是 0 | `95-batman-storage:171-174`；節點 02 只有 p1–p6 |
| A10 | uci-defaults 的 hook 回傳非 0 會留著、下次開機重跑 | `95-batman-storage:135, 249-251`（既有用法）；D1 / T6b 在節點與離線各確認一次 |
| A11 | 健康的節點在 S11 時 `$PART` 一定已經是 block device（否則步驟 1 會誤判） | **未驗證**；D1：連續 20 次開機都沒有 crit |
| A12 | p6 沒掛時其他寫入者不會寫到 overlay 上的同一路徑 | 部分：`batman-autocommit:69-70`、`joinwatch:42, 170` 有檢查；`health.go:225-226` 與 dockerd（data-root 在 p6）**沒有檢查、未驗證** → D4 / D6 比對 overlay 上 `/opt/batdata` 前後內容並記下 dockerd 的狀態；會寫 → 停下來回到使用者 |
| A13 | `status.get` key 15 的 map 加一個字串欄，現有 app 不受影響 | **未驗證**；實作時對 `docs/design/254-p3-impl.md` §3.4 與 app 的解析程式、vectors-219 |
| A14 | S10 / S11 寫 `/sys/class/leds/PWR` 可行，meshled 啟動後會蓋掉 | `meshled:60-68`（每輪照狀態重設）；D3 目視 / 讀 sysfs 確認 |
| A15 | `halow-status` 與 `meshled` 以 root 執行、讀得到 RUNDIR | `halow-status:22`、`meshled:41-43`（都已在讀 RUNDIR） |

## 13. STRIDE

依 `255-threat-model.md` §5 的方法。

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B8：離線改寫 p6 | — 不涉及身分 | 弄壞或拿掉 p6 → crit → F5，不格式化；目錄被換成連結或別人的 → crit、卸載；目錄裡面的內容不防（見 §14） | — 離線無紀錄 | p6 明文可讀：v2.0 已知 | 弄壞 p6 讓未認領的節點鎖住：拿得到卡的人本來就能做到，接受 | 放進 setuid 檔 / 裝置節點 → `nosuid` / `nodev` 使其在主機上無效 |
| B15：本機非 root 行程 / 容器 | — 不涉及身分 | 三個目錄 root `0700`：寫不了；RUNDIR root `0700`：偽造不了 crit | — 日誌只有 root 寫得了 | 三個目錄讀不到（今天讀得到）；`apps/`、`docker/` 現況待探測（D1） | 寫不了 RUNDIR，偽造不出 crit | p6 上的 setuid 檔：`nosuid` |
| 被攻破的 provd | — | jail 沒有 p6 與 RUNDIR | — | 無 | 無 | 無 |
| crit 旗標（F14 的讀者） | — 不涉及身分 | 只有 root 寫得了 | 理由同時進 kernel log | 理由不含秘密 | 誤判成壞：只在掛不上且修不好、或形狀不對時才寫；重開重判 | — 不帶權限 |
| F11：見證 | — | 每次開機的路徑沒有 mkfs（T4 比對雜湊） | — | — | — | — |

## 14. 安全

- 資產：節點日誌與狀態標記、p6 的認領見證、root 權限。
- 攻擊面變化：沒有新的對外輸入。變小：非 root 對三個目錄的讀取被關掉；p6 上的 setuid / 裝置節點在主機上失效。**變大一點（已接受）**：今天 root 的 e2fsck 只在一個槽第一次開機時解析卡上的檔案系統；之後任何一次開機只要掛不上就會解析。拿得到卡的人在基準設計裡已等同 root（B8），所以不是新的權限。
- root 在 p6 上做的事（照實列）：mount、e2fsck、對三個固定名稱的目錄做檢查與 chmod；另外既有的 `boot()` 會以 root 寫 `log/`、`state/`、`crash/` 裡面的檔案，並在 `apps/` 下 cp / mv / rm（`95-batman-storage:442-471, 504-553, 619, 708, 717`）。本設計只檢查三個目錄本身（不是連結、是目錄、擁有者是 root）；**目錄裡面被離線放進去的連結不防**，v2.0 的 B8 沒有防線（加密與完整性是 #111，v2.3）。不加 `nosymfollow`：docker 的 `overlay2/l/` 需要跟隨連結。
- 檢查與 chmod 之間沒有本機競爭：p6 根目錄是 root `0755`，非 root 改不了目錄項；95 與 init 在 S10 / S11 執行。
- e2fsck `-fy` 可能把 `prov-state` 移到 `lost+found`，未認領的節點因此判 F1 而不是 F5：這是基準行為（拿得到卡的人直接刪掉見證也一樣），R67 的殘餘風險，不因本設計變大。
- 秘密：無新增。crit 與 log 不含秘密。
- 失敗模式：fail-secure。沒有 fail-open。
- 需求對應：R100（狀態缺失或讀不到時拒絕）、R67、R116 / R125（先關掉本機非 root 的讀取，對外門檻在 #439）。
- 負向測試（改動前必須 FAIL）：
  - N-a：非 root 讀 `log/join.log`、列 `state/` → 拒絕（今天成功）。
  - N-b：p6 全毀，連開兩次機 → 兩次都有 crit（今天第二次沒有）。
  - N-c：p6 上 setuid root 的程式由非 root 執行 → 沒有提權（今天 euid=0）。
  - N-d：非 root 建立 / 刪除 crit → 失敗。
  - N-e：`state` 換成符號連結，或擁有者改成 uid 65534 → 不 chmod、寫 crit、卸載。
  - N-f：p6 上放一個 `0666` 的區塊裝置節點（指向 p5），非 root 讀它 → 拒絕（今天成功）。
  - N-g：資料分割區認不出來，連開兩次機 → 兩次都有 crit（今天都沒有）。

## 15. 測項（追溯表 N36、N27 的列在實作前更新）

離線（CI root 步驟，loop 裝置）：

| # | 情境 | 期望 | 改動前 |
|---|---|---|---|
| T1 | 健康的 ext4，經 init `boot()` | 掛上、`nodev,nosuid`、三個目錄 root `0700`、沒有 crit | FAIL |
| T2 | 主 superblock 被清掉；經 95 與經 init 各一次 | 修好、掛上、沒有 crit、原有檔案還在 | FAIL（init 不修） |
| T2b | T2，但 dmesg 有一行別的裝置的 I/O 錯誤 | 照樣修好 | — |
| T3 | 有 magic 但掛不上 | `e2fsck -p` 後掛上；修不好則 crit | FAIL |
| T4 | 全毀（主與備份 superblock） | 沒掛、crit 剛好一行、裝置內容雜湊不變 | FAIL |
| T5 | T4 之後換一個空的 RUNDIR 再跑（第二次開機） | 又有 crit | FAIL |
| T6 | 經 init：分割區裝置不存在 | crit `no data partition` | FAIL |
| T6b | 經 95 本身：五個分割區、認不出資料分割區的卡，跑兩次、RUNDIR 各自全新 | 兩次都有 crit、結束碼非 0（N-g） | FAIL |
| T7 | Pi 3 卡分支 | 不重寫分割表；95 與 `p6.sh` 裡沒有 `.seeded` | FAIL |
| T8 | `state` 是符號連結；`state` 擁有者是 65534（N-e） | 目標權限不變、crit、p6 已卸載 | FAIL |
| T9 | 同一次開機先有 crit、之後掛上了 | crit 被刪 | FAIL |
| T10 | 非 root 讀三個目錄（N-a）、建立 crit（N-d）、讀裝置節點（N-f）、執行 setuid 檔（N-c） | 全部拒絕 / 無提權 | FAIL |
| T11 | helper 第二段讀到真的 crit 檔 | F5 p6-broken | 已 PASS |
| T12 | init `stop` 之後 `start` | 選項與目錄一樣；健康時沒有 crit | FAIL |
| T13 | 已掛著但沒有選項（模擬 `:481` 的舊行為） | `p6_mount` 補上選項 | FAIL |
| T14 | crit 存在而 p6 掛著時 autocommit 的 `health_ok` | 不健康 | FAIL |
| T15 | provd 的 jail 掛載清單不含 `/opt/batdata` 與 RUNDIR | 通過 | 已 PASS（釘住） |
| T16 | p6 根目錄 `0777`（N-e 的變體） | crit、卸載 | FAIL |
| T17 | 95 結尾：p6 沒掛且沒有 crit（init 的 `boot` 被樁成什麼都不做） | 有 crit；init 不存在 → 結束碼非 0（R-b） | FAIL |
| T18 | `p6_mount` 失敗時 | 沒有 `batdata.dev` | FAIL |
| T19 | 修復成功（T2） | 有 `batdata-mount.repaired`（秒數是數字）、`log/storage.log` 多一行；沒修時兩者都沒有 | FAIL |
| T20 | `halow-status`：有 crit / 有 repaired / 都沒有 / p6 沒掛 | 各自的 WARN storage 訊息；都沒有時沒有 storage 項；p6 沒掛時不報「快滿」 | FAIL |
| T21 | `meshled`：有 crit | 紅燈 FAULT、failed 清單含 `storage`；沒有 crit 時不變 | FAIL |
| T22 | helper `status.get`：`halow-status json` 帶結論句 | 完整回答的 key 15 有 `health`；成員的回答沒有 | FAIL |
| T6b 補充 | 每個拒絕路徑跑兩次 | 卡的內容雜湊兩次都不變（不重複動分割表） | — |

離線測試在 CI 的 root 步驟把 `rundir.sh` 與 `p6.sh` 裝到測試用的根目錄；函式庫不在時測試 FAIL，不是 skip。

節點（bench，02；47ee 不動）：

| # | 情境 | 期望 |
|---|---|---|
| D1 | 新映像：開機 20 次、reboot、關機 | 沒有 crit（A11）；選項、權限；關機日誌照寫；N-a、N-c、N-f；`boot()` 進入次數記下來（第一次開機一次或兩次，結果一樣）；診斷包抓得到 `join.log`；以 uid 65534 `find` `apps/`、`docker/` 記下讀得到什麼（發現弱點記私有 repo）；OTS 容器照常（A6、A7） |
| D2 | 從 S8 映像 OTA 到新映像，再退回 | 新槽把目錄改成 `0700`；OTA 軌跡照寫；退回後舊映像照常 |
| D3 | 清掉主 superblock（整張卡大小的 p6） | 開機自己修好；修復期間紅燈 1 Hz（讀 sysfs）；健康回報「修復過」帶秒數；`log/storage.log` 有一行；**修復超過 60 秒 → 停下來回到使用者** |
| D6 | `log` 的擁有者改成 65534 後重開（`p6 layout`）；再從這個狀態做一次 OTA 試用 | crit 帶補救方法、p6 已卸載、健康回報降級、紅燈 FAULT；overlay 上 `/opt/batdata` 沒有新東西、記下 dockerd 狀態（A12）；試用退回後找得到原因（找不到 → 記 #255 ⑦）；照補救方法修正後 `batdata-mount start` 恢復 |
| D4 | p6 全毀，連開兩次 | 兩次都有 crit；autocommit 訊息帶理由；已認領節點判定仍是 valid、改設定照常；記下 S11 花的時間；之後重建 p6 還原 |
| D5 | factory-pending 的節點 + p6 全毀 → `F5 p6-broken` | 需要一張剛燒好、未認領的卡（要人在場）。拿不到卡時只有 T11 + T6b，PR 標 ⚠️ |

D4 會毀掉 02 的 p6 內容（測試資料）；使用者 2026-12-03 同意。

## 16. 不在本單

- p6 加密與完整性（#111，v2.3）；網頁診斷包的對外門檻（#439）；p6 清除與 F6 時 p6 不可用的處理（⑦ SL-6）；手機畫面顯示 `health` 的原因句（⑦）；gpsd / avahi 進 jail（另案）。
