# 審查 A：`405-card-ots-design-v5.md`（第五輪，擁有者定結構之後的第二輪）

審查者 A。只讀：沒有改任何 repo、沒有 commit、沒有碰任何裝置或網路服務。網路只用來讀 OpenWrt procd 上游原始碼（`system.c`）。對象：Batman `design/405-card-ots` @ `e4105826`。

**判定：REJECT**。一條 BLOCKER、四條 MAJOR，全部是 **design**，全部**能在擁有者選的結構內修**。結構本身（信任根 ①、R11 是唯一核對點並驗證明、「上膛時健康才擋」）仍站得住，見 §5。

最重的一條是新的：v5 把「等新 verdict 最多 35 秒」放進 sysupgrade stage 1 會寫紀錄的那一次呼叫，而那次呼叫是 **procd（PID 1）同步等待的 validate**。這段時間 procd 不餵硬體看門狗；專案自己量過，今天 Pi 4 已經用掉約 19 秒，上限 30 秒（274 E12、E13）。多等 0–35 秒，Pi 4 的 root sysupgrade 大多會在 stage 1 被看門狗重開。

---

## 0. 先前技術

§3 與 `405-card-ots-prior-art.md` 都在。第四輪新增的兩列（TUF targets「名稱先定」、in-toto layout「範圍由簽的人定」）是公開標準，用法合理。沒有照抄專利方法，調查沒有遇到專利。**沒有發現。**

## 1. 本輪自己核對過的事實（讀過原文）

- **procd 的 validate 會擋住 PID 1**：上游 `procd/system.c` `validate_firmware_image_call` fork 之後以阻塞 `read` 讀 pipe，沒有設 `O_NONBLOCK`；`sysupgrade` handler 驗完才 `service_stop_all()`，再 `sysupgrade_exec_upgraded`（2026-12-19 讀 openwrt/procd master）。專案自己的量測：`274-payload-converge.md:752`（E13）寫明 procd 驗證時不送看門狗 ping，bcm2835 在最後一次 userspace ping 後 30 秒重開；`:751`（E12）Pi 4 的 procd validate 實測 14–16 秒，加上 `service_stop_all` 約 19 秒，再加最多 5 秒距上次 ping。`ubus call system watchdog` = `timeout 30, frequency 5`（同列）。`CONFIG_BCM2835_WDT=y`（firmware `target/linux/bcm27xx/bcm2711/config-6.6:62`）。
- `platform-ab.sh:87`：每次 `platform_check_image` rc 0 都呼叫 `_ab_arm_mesh "$caller"`；`:111` 只有 caller 是 `/sbin/procd*` 才往下寫。所以 v5 的「stage 1 寫」只能在 procd 那次呼叫裡寫，也就是在 PID 1 被擋住的那段時間裡等 35 秒。
- guardian 的節奏（`payload-guardian-run.sh:141-248`）：每圈 `docker ps -a` + `docker info`，然後 `sleep 5`（`:143-147`、`:187`）；`nw - last_tick < 30` 就繼續（`:186-187`）；tick 本身跑 `reconcile-resources.sh`、`--cfg-hash`、每個容器 `docker inspect`、`verify-profile-*.sh`，最後才 `publish`（`:191-246`）。兩次 OK 發布的間隔 = 30 秒＋最多一個 poll 週期（5 秒＋兩次 docker CLI）＋兩次 tick 長度的差。健康時只有 tick 會發布；容器不在跑時每 5 秒發一次 DRIFT（`:162`）；docker API 不回應時完全不發（`:144-146`）。
- helper 的 `arm` 時限：`feed/batman-prov/src/node/update.go:42` `tArm = 180 * time.Second`（註解：`config-save --check` 最多 120 秒）；呼叫在 `node/updwork.go:704`；rc 10–20 不 disarm、其他非零 rc 會 `disarmClear`（`:705-713`）。設計 §0a、§14 說「`update.go:42` 不是時限」，是看錯了檔（`cmd/batman-provhelper/update.go`），正確的是 `node/update.go:42`。
- 節點上**沒有 `stat`**：`firmware/boards/ekh-bcm2711/batman-config.lock:699` `# CONFIG_BUSYBOX_DEFAULT_STAT is not set`、`:344` `FEATURE_STAT_FORMAT` 沒開、`:1420` `coreutils-stat` 沒裝；`:15` `BUSYBOX_CUSTOM` 沒開（用預設）。節點腳本量大小都用 `wc -c`（`batman-slot:881`），沒有任何地方用 `stat`。
- `cmd_apply`（`batman-slot:770-787`）不碰 mesh 紀錄，`begin_write_405` 只 disarm（`:1113`）。stage 2 時 p6 掛在 `$RUNDIR/p6t`，不在 `/opt/batdata`；`batman-slot:488-494` 已經用 `OTATRACE_FILE` 的前綴分辨兩者。stage 2 ramfs 只帶 `RAMFS_COPY_BIN`／`RAMFS_COPY_DATA` 列出的檔（`platform-ab.sh:40`、`:44`）。
- autocommit 讀 `ota-armed.mesh` 的地方只在 `member:*` 分支與 `#255` 的 `armed_mode_rule`（`batman-autocommit:488-509`）；提交刪 `:697`；退版刪 `:249`；COMMITTED-BY-OPERATOR（`:704-712`）兩個紀錄都不刪。
- `autocommit.log` 的讀者：helper `aclogVerdict`（`node/updwork.go:780-820`，只認 `slot=`＋`version=` 都相符的 `COMMITTED`／`TRIAL-REVERTED`）；halow-status json 的 `last_ota` = 最後一行（`halow-status:250`）→ helper `node/status.go:144`、`:224` 轉給 App；`fault-injection.sh:294`、`:362`、`:432` 用 `tail -8`。
- `release_sign.py:319-336`：本機簽章 log（`c.log`）是完整清單，R1 只比對它的**最後一筆**和 records 的最後一筆。
- 設計 §4.5 開頭：「韌體裡沒有 `payload-images/opentakserver/` → 整段跳過，紀錄寫 `ots: none`」。第 10 步（IMAGE 集合與上一版比）在這一段裡。

---

## 2. 發現

### B1 — BLOCKER（design：生命週期路徑、依賴元件）：sysupgrade stage 1 在 procd 阻塞的 validate 裡等最多 35 秒 → Pi 4 的 root sysupgrade 會被硬體看門狗重開

**情境**
1. root 在 Pi 4 執行 `sysupgrade -n <payload>`（也就是 fault-injection 的 OTS 案例那條路）。
2. stage 1 自己的 validate（caller = `/sbin/sysupgrade`）只清不寫（`platform-ab.sh:111`）。接著 procd 收到 `ubus call system sysupgrade`，**在 PID 1 裡**同步跑 `validate_firmware_image` → `platform_check_image` → `_ab_arm_mesh`。caller 是 procd，v5 在這裡「和 mesh 紀錄同條件，在 mesh 紀錄之後」呼叫 `armed_tenants_write`。
3. `armed_tenants_write` 等每個 tenant 的 drift.json 被換掉，最多 35 秒。健康的 OTS 只在 tick 時換檔（約每 30–37 秒一次），所以平均等 15 秒以上。
4. 今天 procd 被擋住的時間約 19 秒，再加最多 5 秒距上次 ping（E12、E13）。只要多等超過約 6–11 秒，就超過 30 秒 → bcm2835 重開。
5. 重開時還沒寫任何槽（E13：「A reset there loses the OTA attempt」）。這次 OTA 失敗，boot-reasons 記 UNCLEAN，而不是 SYSUPGRADE-REBOOT。`ota-start-274.sh:56` 檢查的正是「this boot is the sysupgrade's reboot (no watchdog reset)」。

**後果**：v5 為了讓 sysupgrade 路也適用決定 1 而加的寫入，讓這條路大多數時候根本進不了 stage 2。§11 把這個狀態的依賴元件只列成「sysupgrade、`ota-start-274.sh` 等 stage 1 結束」，沒有列 procd（PID 1：respawn、ubus 都停住）與硬體看門狗；L9 沒有 procd 這個參與者；T-N5 臂 (c) 只「記秒數」，沒有斷言「沒有被看門狗重開」。274 §12.0 的預算規則是「不再往 procd 的 validate 裡加時間」（E13：「v8 adds nothing to it」），v5 違反了它，而且沒有提到。

**證據**：`platform-ab.sh:81-88`、`:107-121`；procd `system.c` `validate_firmware_image_call`（阻塞 read）與 `sysupgrade` handler（驗完才 `service_stop_all`）；`274-payload-converge.md:751-752`；`scripts/node/ota-start-274.sh:56`；設計 §4.7 表「sysupgrade stage 1」列、§11「C-armed（sysupgrade stage 1 寫紀錄中，最多 35 秒）」列、L9（`405-card-ots-flow.mmd:194-217`）。

**修正**（在結構之內，二選一，都要更新 §11、L9、§12）
- (a) procd 那次呼叫**不等**：直接讀現有 drift.json，是一般檔且 OK → `OK`；一般檔而不是 OK → `DRIFT`；沒有檔 → `NONE`。在 procd 裡只花幾毫秒。
- (b) 在 `/sbin/sysupgrade` 自己的那次 validate（PID 1 沒被擋）等新 verdict，寫成 `ota-armed.tenants.pending`（帶 boot_id）；procd 那次只在 `_ab_live_sysupgrade` 成立時把 pending `mv` 成正式檔。每條清除路徑也清 pending。
- §11 加一列：「stage 1 procd validate 中」的依賴元件 = procd（PID 1）、硬體看門狗、ubus 呼叫者，寫出 E13 的預算與本設計加了多少（目標：0）。
- **測試**：T-N5 臂 (c) 斷言 boot-reasons 是 SYSUPGRADE-REBOOT、ota-trace 兩個 `S1 CHECK` 之間的秒數 ≤ 今天＋1 秒；負對照：照 v5 寫法（procd 裡等 35 秒），在 guardian 剛發完 verdict 之後開始 sysupgrade → 看門狗重開（在真機上照實記；這條 OTA 不會寫槽，對節點無害）。

### M1 — MAJOR（design：介面契約、test double 少了真實限制）：35 秒小於 guardian 的實際發布間隔，健康的 tenant 會被記成 NONE（不擋），沒有任何測試量這件事

**情境**：App 的 `arm` 緊接在 `batman-slot write`（大量 fsync，和 p6 同一張卡）之後。guardian 一圈 = `docker ps` + `docker info` + `sleep 5`；第 30 秒之後的第一圈才開始 tick；tick 跑 reconcile、cfg-hash、每個容器的 `docker inspect`、`verify-profile-*.sh`，最後才發布。兩次發布之間可以是 30＋5＋（docker CLI 延遲）＋（tick 長度差）秒，在 IO 壓力下超過 35 秒。這時 `armed_tenants_write` 等不到換檔 → 記 `NONE` → 試用時**不擋**一個上膛時其實健康的 OTS。274 §12.13（試用中當掉就退版，擁有者決定）就在這一次 OTA 不出聲地失效，只留下一行 TENANT-NOGATE。

這是第四輪 m2 的同一個問題換了形式：v4 是「60 秒、牆上時間」，v5 是「35 秒、假設 guardian 準時 30 秒」。設計的依據是 `payload-guardian-run.sh:12` 的**註解**，不是發布的實際時序。

**規則上的問題**
- `armed_tenants_write` 是 drift.json 的**新讀者**，依賴一個新的契約（「35 秒內一定換檔」）。§6 沒有 drift.json 這一列，沒寫這個讀者、這個時限、時限不成立時的方向。
- T-N1 的 test double（假 `RUNDIR`，在等待中換檔）沒有實作 guardian 真實的節奏與 tick 長度；T-N5 只「記秒數」，沒有量「健康的 OTS 被記成 NONE」的情況。少了真實限制、又沒有真機測試 → 依規則是 MAJOR。
- 方向：NONE = 不擋 = fail-open；設計替「guardian 沒在跑」寫了理由，沒有替「guardian 在跑、只是比 35 秒慢」寫理由。

**證據**：`payload-guardian-run.sh:143-147`、`:162`、`:186-191`、`:246-248`；設計 §4.7 第 2 步、§14「guardian 每 30 秒」列、T-N1、T-N5。

**修正**（在結構之內）
- 等到上限時**用當下的檔**：一般檔、OK → `OK`；一般檔、不是 OK → `DRIFT`；沒有檔或是連結 → `NONE`。「新 verdict」只是用來縮短新舊差距，等不到時不改變方向（舊的 OK = 照今天擋，是安全方向）。這也和 B1 的 (a) 一致。
- 或者把上限改成「兩個發布間隔」（例如 75 秒，以 uptime 計），只用在 `cmd_arm`，並把它放進 `tArm` 的預算（見 m4）。
- §6 加 drift.json 一列（寫者 guardian、讀者 autocommit／halow-status／`armed_tenants_write`，各自的時限與方向）。
- **測試**：T-N1 加一列「35 秒內沒換、現有檔是 OK → 記 OK」；真機（T-N5）在 `write` 之後立刻 `arm`，連續 10 次記下每次是 OK 還是 NONE；負對照：v5 寫法會出現 NONE。

### M2 — MAJOR（design：生命週期、合併順序）：PR① 換了 OTS 的 tag，但從 PR① 到 PR② 之間簽出的韌體**沒有任何檢查**；R11 第 10 步在沒有 `payload-images/` 時整段跳過

**情境**
1. PR① 合併：`profile.yaml`、`ots.manifest` 換成 `batman/ots:<版本>-arm64-s1`。這個 tag 只存在 CI 的 artifact 裡，現場節點、卡上都沒有。
2. PR② 要等 B 組與 PR③ 合併才能合（§4.6、§17.7），這段可能很久。這段時間 main 上每一版帶 OTS 的韌體，`payload-golden/opentakserver/ots.manifest` 都指向新 tag，而 rootfs 裡沒有 `payload-images/opentakserver/`。
3. 簽章時：PR③ 之前的 `release_sign.py` 沒有 R11-OTS；PR③ 之後，R11-OTS 看到沒有 `payload-images/` 就**整段跳過**（§4.5 開頭），第 10 步「IMAGE 集合與上一版不同 → 拒簽」根本不跑。所以 §4.6「PR① 合併之後、第一組出貨之前，帶 OTS 的韌體都要 `--allow-ots-image-change` 才簽得出」這句話不成立。
4. 這種韌體 OTA 到現場：OTS 上膛時健康（記 OK）→ 試用時找不到新 tag → DRIFT → **退版**（§8 第 7 列）。每一個 OTS 健康的節點，每一次 OTA 都退版；正是本設計要解決的問題 5，而且這一次更廣。

**證據**：設計 §4.5 開頭（「整段跳過」）、第 10 步、§4.6 表與第二段、§8「換一組映像」列、§17.2 最後一點。

**修正**（在結構之內，任選）
- 第 10 步（以及第 8 步的「`ots.manifest` 的 IMAGE 集合」部分）**不依 `payload-images/` 是否存在**：每一版都拿 rootfs 的 `ots.manifest` IMAGE 集合和上一版比；並把這一步放進一個在 PR① **之前**合併的小 PR。
- 或者把換 tag 從 PR① 移到 PR②：v5 已經讓 `ots.manifest` 不是輸入（§4.1），所以 PR② 可以同時加 `images.*` 並改 `profile.yaml`／`ots.manifest`；CI 的一致性檢查與讀者測試改成比 `set` 推出的 tag（R11 第 8 步在簽章時仍綁住 manifest 與 `images.tags`）。
- **測試**：T-S3 加一列「rootfs 沒有 `payload-images/`，但 `ots.manifest` 的 IMAGE 集合和上一版不同 → 拒簽」；負對照：v5 寫法 → 簽得過。

### M3 — MAJOR（design：安全，L5 結尾的信念不成立）：第 9 步「同名同位元組」掃的是發布 token 與 X22 改得到的 `sign-records.jsonl`；刪掉一行就繞過

**情境**（X22：擁有者的 GitHub 帳號被盜，§15 明列為 R11 要擋的行為者）
1. 已簽的舊版 R_old 帶 set `S`，位元組 B1，現場有節點在跑。
2. X22 在同一個 commit 再 dispatch 一次 `ots-images.yml`。CI 不檢查 set 是否已經用過，產出 set `S`、位元組 B2（不宣稱可重現）的四個檔與證明，證明完全合法。
3. X22 在 Batman-P：把 `ots/S/` 改成 B2、手動建 release，**從 `sign-records.jsonl` 刪掉 R_old 那一行**（或把它的 `ots_set` 改掉）。
4. 下一次簽章：R1 只比對 log 與 records 的**最後一筆**（`release_sign.py:332-333`），通過；第 7 步 `ots/S/` = rootfs，通過；第 9 步掃 records，看不到 R_old，通過；`cve-collect` 也只掃 records，同樣看不到。
5. 結果：同一個 tag `…-sS` 在兩版已簽韌體裡對到兩組位元組，R39 與 SBOM／CVE 報告對 R_old 的節點都是錯的。§15 說「更早的紀錄被改，第 9 步會讀到不一致的雜湊 → 拒簽」，只涵蓋改雜湊，沒有涵蓋刪行或改 `ots_set`。L5「結束時各方相信什麼」第 3 點（「這個 set 名稱只對到這一組位元組」）在這個行為者面前不成立。

**證據**：`release_sign.py:319-336`（R1 只比最後一筆；`c.log` 是完整清單）；設計 §4.5 第 9 步、§15 發布 token 段、L5 結尾。

**修正**（在結構之內）：第 9 步改掃**擁有者本機的簽章 log**（`c.log`，R1 已經讀進來），並要求 records 的 `sign-records.jsonl` 與 log 逐行相同（至少 log 是它的前綴）；不同 → 拒簽。`cve-collect` 那邊照實寫「它讀的是 records，信任 Batman-P 寫權」。**測試**：T-S3 加一列「records 刪掉一筆帶同名 set 的舊紀錄 → 拒簽」；負對照：v5 寫法 → 簽得過。

### M4 — MAJOR（design：介面讀者沒有列、沒有測試）：新的 `aclog TENANT-NOGATE` 寫進 `autocommit.log`，它有三個讀者，設計只列了 halow-status 與擁有者

- **helper `aclogVerdict`**（`node/updwork.go:780-820`）：讀 `autocommit.log` 決定 App 的「已提交／已退版」。照原文，它跳過沒有 `version=` 的行，所以新行不會被誤判，**行為正確，但沒有測試**。
- **halow-status json `last_ota`**（`halow-status:250`，取最後一行）→ helper `node/status.go:144`、`:224` → App。試用期間 App 的 `last_ota` 會從上一次 OTA 的結果變成 `TENANT-NOGATE …`；提交後才變回 `COMMITTED`。設計 §11 說 App「只顯示更新成功」，沒寫這個欄位會變。
- **`fault-injection.sh:294`、`:362`、`:432`** 用 `tail -8` 找 `TRIAL-REVERTED`／`PRECOMMIT-CANARY-FAIL`：tenant 多時，TENANT-NOGATE 行可能把要找的行擠出窗口。

依規則，介面的讀者沒有列出、沒有驅動新格式的測試 → MAJOR。修起來很小。

**修正**：§6 那一列把三個讀者都寫上；T-N8 加兩列：「`aclogVerdict` 遇到 TENANT-NOGATE 行（同 slot、沒有 version）→ 結果不變」、「`last_ota` 在試用中與提交後的值」。或者 TENANT-NOGATE 只寫 ota-trace 與 syslog，不寫 `autocommit.log`；持久性由 ota-trace 提供（它本來就在 p6）。

---

### m1 — MINOR（design：生命週期路徑寫錯）：手動 `batman-slot apply` 會採用同一次開機裡較早的紀錄

§4.7 表說 `cmd_apply`「不清、不寫；手動 `apply` 沒有紀錄 → 全擋」。實際情況是：同一次開機先由 App 的 `cmd_arm` 寫了紀錄（例如當時 OTS DRIFT），之後操作員以 root 手動 `batman-slot apply` 到同一個槽。`begin_write_405` 只 disarm（`batman-slot:1113`），紀錄留著，boot_id、slot 都相符 → 試用採用那份較早的紀錄。mesh 紀錄今天也一樣，但本設計明說「沒有紀錄」。**修正**：`cmd_apply` 在**不是** stage 2 時清（沿用 `batman-slot:491-494` 的 `OTATRACE_FILE` 前綴判斷；stage 2 時 p6 在 `$RUNDIR/p6t`，`/opt/batdata` 沒掛，清本來就是 no-op）。**測試**：T-N3 加一列「`cmd_arm`（DRIFT）→ 手動 `apply` → 不採用」。

### m2 — MINOR（implementation detail）：新 lib 進不了 stage 2 的 ramfs

`batman-slot` 若在檔頭 `.` 新的 `armed-tenants.sh`，stage 2 的 ramfs 只帶 `RAMFS_COPY_DATA` 列的檔（`platform-ab.sh:44`），lib 不在。要嘛加進 `RAMFS_COPY_DATA`，要嘛照 `bootfacts.sh` 的寫法選擇性引入、缺 lib 時各呼叫點的行為寫明（`cmd_arm`／try-other 缺 lib = 清不掉 → 拒絕）。**測試**：stage 2 的 ramfs 清單測試加一列。

### m3 — MINOR（implementation detail）：節點上沒有 `stat`

§4.7 用「busybox `stat -c '%i %Y'`」。節點的 busybox 沒有 `stat` applet，也沒有 coreutils-stat（`batman-config.lock:699`、`:344`、`:1420`）。改用 `ls -i` 取 inode，加上在 `RUNDIR` 建一個標記檔、用 `find "$df" -newer <標記>` 判斷換過（busybox `find -newer` 已在 autocommit 這類腳本使用 `find`）；同一秒內的情況照實寫。**測試**：T-N1 在節點的 busybox 下跑（不是在 WSL 的 GNU 工具下）。

### m4 — MINOR（implementation detail）：helper 的 `arm` 時限其實找得到

`node/update.go:42`：`tArm = 180 s`，其中 `config-save --check` 最多 120 秒。v5 再加最多 35 秒，剩下約 25 秒給 `power_ok`、`arm_checks_405`、`tboot`。逾時時 helper 殺掉 `batman-slot`、`disarmClear`（`updwork.go:705-713`）；殺在等待段時還沒 `arm_tryboot`，所以無害，但這次 OTA 失敗。請把 §0a、§14 的 ⚠️ 改成這個證據與預算；若採 M1 的 75 秒方案，`tArm` 要一起調。

### m5 — MINOR（implementation detail）：`cmd_arm` 開頭清不掉時用 `die`（rc 1）會讓 helper disarm

helper 對 rc 10–20 不 disarm，理由是「可能取消操作員剛做的上膛」（`updwork.go:705-708`）。`die` 的 rc 1 會走 `disarmClear`。改用 `die_c 18`（儲存類）。**測試**：T-N1 呼叫點列加「清不掉 → rc 18」。

### m6 — MINOR（implementation detail）：autocommit 讀檔的位置與刪除路徑

- 「和 `ota-armed.mesh` 同一處」讀不對：mesh 紀錄只在 `member:*` 與 `#255` 分支讀（`batman-autocommit:488-509`）。tenants 紀錄要在 prov 狀態判斷之外讀。
- 提交、退版的刪除要經過同一個 lib 函式（`armed_tenants_clear`），T-N7 的 grep 才說得通。
- COMMITTED-BY-OPERATOR（`:704-712`）不刪；無害（下一次上膛會清、boot_id 也不符），但 §5 的刪除者表要寫出來。

### m7 — MINOR（implementation detail）：card405 的 `$TMP` 空間門檻太高

「`$TMP` 開頭要有 `3 × 2 × images.size`」≈ 27 GiB，再加約 19 GiB 的輸出映像。WSL 的 `/tmp` 若被 systemd 掛成 tmpfs 會直接不夠（⚠️ 依發行版）。tar 總大小 ≈ I，邊寫邊查已經足夠：開頭要求「I＋固定餘量」，每個 tar 的上限 2×I 保留。**測試**：T-C4 的空間不足列照新門檻。

---

## 3. 第四輪發現逐條核對

| 發現 | v5 | 核對 |
|---|---|---|
| **A-M1**（輸入集合含 PR② 的檔、tag 要建置後才知道、讀者測試必失敗） | 專用目錄 `deploy/ots/image/`；`set` 在建置前；PR② 只加 `deploy/ots/images.*` | ✅ 第 4 步在正常流程下會相等（`deploy/ots/image` 不會以 pathspec 比對到 `deploy/ots/images.sha256`，`--literal-pathspecs`）；「改、建、改回」仍被第 4 步與 R1 抓到；讀者測試比建置 commit 的 manifest，PR① 已換 tag，成立；§17.2 照實寫哪些改動要換組。**但換 tag 放在 PR①，製造了 M2** |
| **A-M2**（sysupgrade 路沒寫、舊紀錄被採用、刪除者不齊） | 每條上膛路先清；stage 1 寫；退版刪；T-N5 三臂 | ⚠️ 清除與刪除修好了；**stage 1 的寫法造成 B1**；手動 `apply` 那條路的說法不對（m1） |
| A-m1（`size`、`engine=` 沒綁） | 四個檔都證明；dockerd 版本從建置 commit 的 `tools.lock` 讀 | ✅ |
| A-m2（60 秒牆上時間） | inode＋mtime、35 秒 uptime | ⚠️ 時鐘問題修好了，但 35 秒短於 guardian 的實際間隔（M1），而且放進 procd 的 validate（B1）；`stat` 不在節點上（m3） |
| A-m3（出口寫錯） | §16 改成操作員 `batman-slot commit`，或移走 manifest | ✅（`batman-autocommit:699-712`） |
| A-m4（set 名稱格式） | `SET` 正則；`images.source` 加 `set=` 並在證明範圍內 | ✅ |
| A-m5（不擋只進 syslog） | `aclog`＋ota-trace＋halow-status | ✅ 方向對；新行的讀者沒列齊（M4） |
| A-m6（try-other 全 NONE） | 只清不寫 = 今天 | ✅ |
| A-m7（一個名字不合整份失效） | 寫者跳過、讀者把不在檔裡的當成要擋 | ✅ |
| A-m8（R1 起點） | 三種起點 | ✅ |
| A-m9（`gh` JSON 沒上限） | 歸 B 組 S-b，PR③ 等 B 組 | ✅ |

前面幾輪的修正沒有被 v5 弄壞：card405 的順序（先驗 S → 有上限地讀清單 → 以使用者身分讀檔 → 先比雜湊再解析 `manifest.json`）、p6 公式（moby `Load` 的 T＋I＋M）、`-m 0`、放入後量 `df`、boot_id 採用規則，都和 v4 相同，仍與程式碼一致。

## 4. 有查過、成立的部分

- 本機沒有 root 的程序：寫不到 `$RUNDIR`、p6 `state/`、`apps/`；能做的只有讓自己的容器 DRIFT（= 自己不擋），OS 健康、docker 引擎、canary、mesh 照擋。成立。
- 被攻破的容器：上膛時健康、試用時故意 DRIFT → 否決 OS 更新，設計照實列為既有殘餘（274 §12.13），出口正確。它也可以拖慢 guardian 讓**別的** tenant 被記成 NONE（M1 的修正一併解決）。
- 升級的第一次（舊 `batman-slot` 不寫）→ 全擋；降版 → 舊 autocommit 不讀；斷電在清與寫之間、`.tmp` 後、`mv` 後、提交後刪檔前，§12 都正確。
- try-other 只清不寫；`cmd_disarm` 清；`cmd_arm` 開頭清：同一次開機「arm → disarm／上膛失敗 → sysupgrade」不會採用舊紀錄（M2 那輪的情境修好了）。
- R11 述詞含 `sourceRepositoryDigest`、`sourceRepositoryRef`、`buildConfigURI`／`buildSignerURI`、`buildTrigger`、`runnerEnvironment`、`runInvocationURI`（run＋attempt）：commit 與 workflow 都綁住了。`inputs.txt` 有大小上限、逐行正則、literal pathspec，下限在程式裡。
- 32 GB 規則：P6_MIN ≈ 15 GiB、映像約 19 GiB，小於 28672 MiB 的上限，算式成立。

## 5. 停止規則

這是擁有者定結構之後的第二輪。B1、M1–M4 **都在擁有者選的結構之內**：

- B1、M1：節點機制裡「何時、在哪個程序裡量健康」的寫法，換成「procd 裡不等、等不到用現有的檔」即可；決定 1（只擋上膛時健康的 tenant）不受影響。
- M2：合併順序與第 10 步的觸發條件。
- M3：第 9 步改掃擁有者自己的 log；R11 仍是唯一核對點（決定 2）。
- M4：契約表與兩個測試。

沒有一條表示結構本身不可行。B1 是新機制碰到既有平台限制（procd 的 validate 不能加時間），屬於套用結構時的錯誤；它也說明 v5 的狀態模型（§10–§11、L9）漏畫了 procd 這個元件。修完請重審全文，並把 274 E12／E13 的預算列進 §14 的假設表。

## 6. 判定

**REJECT**：B1（BLOCKER）、M1–M4（MAJOR），全部是 design，全部能在結構內修。
