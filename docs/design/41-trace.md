# #41 追溯表（openmanetd 的資料庫放有上限的專屬 tmpfs）

- **設計**：[`41-volatile-design-v7.md`](41-volatile-design-v7.md)，2026-12-17 凍結。
- **審查**：[`41-reviews/`](41-reviews/)，共六輪（A–F）。
- **停止規則的整理**：[`41-stop-round3.md`](41-stop-round3.md)、[`41-stop-round6.md`](41-stop-round6.md)。後者 §4 是依賴元件的機械式清點。
- **狀態圖**：[`41-states.mmd`](41-states.mmd)。**階梯圖**：[`41-ladders.mmd`](41-ladders.mmd)（L41-0 到 L41-4）。
- **上一層**：#41（成果三）→ #75。

**每一列**：對應設計的一條規則、狀態、轉換、失敗原因、介面契約、擁有權規則或安全主張，寫出證明它的測試和負對照。負對照的意思是：在今天的 main 上，或拿掉這個改動後，這個測試要 FAIL。

**順序**：先有這張表。沒有測試的列是缺口：先寫測試，在今天的 main 上記下負對照，再寫產品程式。

**狀態欄**：
- `待寫` = 測試還沒寫；
- `已做` = 已有結果，附出處；
- `不在本版` = 附原因。

單元與腳本測試已寫好（2026-12-17，見 §11）：T41-1、T41-3、T41-9、T41-12；T41-10 用既有的 `check-tmp-trust`。其餘「負對照」欄仍是預期結果。

**測試放哪裡**：

- **CK**：`feed/batman-prov/src/ckeys/files_test.go`（既有檔，擴充）。T41-1。
- **PH**：`feed/batman-prov/src/cmd/batman-provhelper/sl3_test.go`（既有檔，擴充）。T41-12。
- **OMD**：`tests/41/omd-db-41.sh`（新）。CI 的 root 步驟，用 `unshare -m` 在私有 mount namespace 裡跑，`/proc/mounts` 用 fixture 檔替換。T41-9。
- **GUARD**：`scripts/test-flash-write-guard.sh`（新）。用假的 `ssh`。T41-3。
- **TT**：`scripts/check-tmp-trust.sh` 與 `scripts/test-tmp-trust.sh`（既有）。T41-10。
- **NODE**：`scripts/node/volatile-41.sh`（新）。在節點上跑，並進 `daily-validation.sh` 的 suite；沒回應記 FAIL。T41-4。
- **BENCH**：`tests/41/bench-*.sh`（新）。在 45d7 上由人觸發，結果記在 #41。T41-5、T41-6、T41-8、T41-11。
- **ACC**：T41-7 驗收：50 次斷電，用 #114 的腳本，加離線 fsck（擁有者拔卡）。

PR：① 測試與追溯表（本表的「待寫」各列；每個測試在今天的 main 上記負對照）；② 實作（`batman-omd-db`、ckeys、guard、allowlist、Makefile enable 清單）。依設計 §3，②以 main 為底，#571 合併後 rebase。

## 1. 狀態（設計 §7）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| S1 | T0：槽沒有本修正 → 資料庫在 overlay、每 15 s 寫 | T41-4（NODE）在今天的映像 | 就是負對照本身：今天 p2 +360 KiB／10 分鐘（已量，2026-12-17） | ① | 已做（量測，設計 §0-1） |
| S2 | N1：`config.yml` 有 `dbFile`，還沒掛 | T41-1（CK：`omWith` 輸出 `dbFile`） | main 不輸出 `dbFile` | ① | 待寫 |
| S3 | N1M：掛載與 `db/` 都在，資料庫還沒開 | T41-9（OMD：正常例） | 沒有這支 init → 沒有掛載 | ① | 待寫 |
| S4 | N1X：`db/` 不存在、openmanetd halt | T41-5（BENCH：N1X 段） | 掛載正常時同一套斷言反過來 | ① | 待寫 |
| S5 | N2：資料庫在專屬 tmpfs | T41-4（NODE：裝置號比對） | 今天的映像：開的是 overlay 的檔；在普通資料夾預建 `db/` → 裝置比對 FAIL | ① | 待寫 |
| S6 | N2F：16 MB 滿、表凍結、照跑 | T41-8（BENCH） | 量測，沒有負對照；數字記進 #41、#195 | ① | 待寫 |
| S7 | N2x：設定 API 改了 `dbFile`，到下一次開機 | T41-3（GUARD：「這次開機有寫」）＋ T41-1（下一次 converge 蓋回） | main 的 guard 對 openmanetd 的檔 PASS | ① | 待寫 |
| S8 | F5：openmanetd 不起，掛載照做 | T41-9（OMD：腳本不經 gate）；`batman-omd-db` 不在 `gate.sh:8-23` 的表裡 | 不適用：F5 是既有狀態；本列只證明 init 不受 gate 影響 | ① | 待寫 |

## 2. 轉換（設計 §7）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| TR1 | BOOT → N1：S11 converge 寫 `dbFile`，相同就不寫 | T41-1（CK：相同不寫，寫入次數 = 0） | main：不寫 `dbFile` | ① | 待寫 |
| TR2 | N1 → N1M：S88 掛上，或沿用選項相符的 tmpfs，並建好 `db/` | T41-9（OMD：正常例、沿用例） | 沒有 init → 不掛 | ① | 待寫 |
| TR3 | N1 → N1X：掛不上、選項不符，或被斷電、訊號打斷 | T41-9（OMD：連結、別的掛載、`size=` 缺、`mode=1777`、`nr_inodes=160`、①②③之後中斷） | 把選項檢查拿掉 → `mode=1777` 的 tmpfs 被沿用 | ① | 待寫 |
| TR4 | N1 → N1：S11–S88 之間實際插拔 OpenVLM → 暫態，S88 之後恢復 | T41-11（BENCH：45d7 接著 OpenVLM，涵蓋開機 coldplug）；插拔本身只記錄 | 不另測（設計 §10：會自己恢復的暫態） | ① | 待寫 |
| TR5 | N1M → N2：S89 provhelper（未認領）或 S99 啟動，第一次就開得了 | T41-11（BENCH：logread 先有 `batman-omd-db` 再有 `verdict f1: start openmanetd`、respawn = 0；讀不到這兩行 → FAIL） | START=98 的 bench 建置：logread 有開不了資料庫的錯誤、respawn > 0 | ① | 待寫 |
| TR6 | N1X → N1X：S89／S99 start → `log.Fatal` → respawn → halt | T41-5（BENCH） | 掛載正常時 openmanetd 在跑 | ① | 待寫 |
| TR7 | N1X → N1X：bat0-up、USB、`batman-slot commit`、認領叫 start → 再一輪 respawn | T41-5（BENCH：再觸發一次 start → 又 halt、`db/` 仍不存在） | 同上 | ① | 待寫 |
| TR8 | N1X（試用槽）→ 退回：autocommit 健康檢查失敗、沒有 hold | T41-6（BENCH：故意弄壞 init 的試用槽 → `autocommit.why` = `svc openmanetd down` → 退回） | 掛載正常的試用槽提交 | ① | 待寫 |
| TR9 | N1X（試用槽、有 hold）→ 不退回，到下一次重開 | 既有 `tests/sl2/autocommit-health-255.sh` 的 hold 路徑 | 既有測試自己的負對照 | — | 已做（既有，不改） |
| TR10 | N2 → N2F：寫滿 16 MB → 插入與更新失敗、記 log、照跑 | T41-8（BENCH） | 量測 | ① | 待寫 |
| TR11 | N2、N2F → 同一狀態：openmanetd 當機 → respawn，沿用掛載與檔 | T41-5（BENCH：kill → 沿用）；T41-8（BENCH：滿了之後 kill → 起得來、`integrity_check` = ok） | 不適用：觀察既有的 procd 行為 | ① | 待寫 |
| TR12 | N2 → N2x：設定 API 改 `dbFile`、openmanetd 重啟 | T41-3（GUARD）＋ T41-1（CK 蓋回） | 見 S7 | ① | 待寫 |
| TR13 | 任何狀態 → OFF：斷電、重開、sysupgrade → 掛載與 RAM 消失 | T41-7（ACC）；T41-4（NODE：重開後掛載重建） | 不適用：tmpfs 的定義 | ① | 待寫 |
| TR14 | 迴圈與死路都有上限或出口（設計 §7 迴圈表） | 不需要測試：設計 §7 的閉環檢查；上限由 TR6、TR7、TR8 的測試看到 | 不適用 | — | 已做（設計 §7） |

## 3. 介面契約（設計 §5）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| C1 | 掛載的格式：`/proc/mounts` 第 2 欄完全等於 `/tmp/run/openmanetd`；選項 `size=16384k,nr_inodes=16,mode=700,nosuid,nodev,noexec`，逗號切開逐字比對 | T41-9（OMD）＋ T41-4（NODE：真機的 `/proc/mounts`） | 用子字串比對的版本 → `nr_inodes=160` 被接受 | ① | 待寫 |
| C2 | 「已掛載」只看這個掛載點，不看所在檔案系統（`/tmp` 本身是 tmpfs） | T41-9（OMD：`/proc/mounts` 有 `/tmp`、沒有 `/tmp/run/openmanetd` → 會去掛、不沿用） | 用 `stat -f` 判斷的版本 → 沿用 `/tmp` → `db/` 建在共用 `/tmp` | ① | 待寫 |
| C3 | `db/` 只建在掛載裡：建之前比裝置號 | T41-9（OMD）＋ T41-4（NODE） | 拿掉裝置號比對 → 掛載失敗時 `db/` 出現在普通資料夾 | ① | 待寫 |
| C4 | `dbFile` 的值與格式；已有的 `dbFile`（任何大小寫、block 或 flow 寫法）被換掉；其他鍵保留 | T41-1（CK） | main 不輸出 `dbFile` | ① | 待寫 |
| C5 | `dbFile` 缺 → openmanetd 用預設 overlay（fail-open，guard 會紅） | T41-3（GUARD）＋ T41-4（NODE） | main 的 guard PASS | ① | 待寫 |
| C6 | `config.yml` 壞掉 ①：0 位元組，或只壞在受管理的鍵 → 下一次 converge 寫回完整檔 | T41-1（CK：兩例輸出可被 YAML 解析且含 `dbFile`） | main：0 位元組的輸入 → 輸出沒有 `dbFile` | ① | 待寫 |
| C7 | `config.yml` 壞掉 ②：壞在非受管理的行 → 仍不可解析，資料庫回到 overlay（已知限制） | T41-1（CK：記錄「輸出仍不可解析」，斷言就是這個已知結果）＋ T41-3（GUARD 會紅） | 不適用：記錄已知限制，不是修正 | ① | 待寫 |
| C8 | 資料庫檔：不存在 → openmanetd 自己建；16 MB 滿 → 失敗只記 log、照跑 | T41-4（NODE：建在 tmpfs）；T41-8（BENCH：滿） | 見 S5、S6 | ① | 待寫 |
| C9 | openmanetd 的 procd 狀態（`ubus call service list`）是讀者的輸入：實例在、`running: false` | T41-5（BENCH：存下真機輸出）→ T41-12（PH：用這份 JSON 驅動 `procdRunning`／`servicesUp`） | 同一份 JSON 改成 `running: true` → `ok` | ① | 待寫 |
| C10 | guard 的結果：ssh 失敗、`/overlay` 不是 loop 上的 f2fs、find 出錯 → FAIL（exit 2）；找到資料庫檔 → FAIL，分開報「這次開機有寫」和「舊殘留」 | T41-3（GUARD，假 `ssh`） | main 的 guard：對 openmanetd 的檔 PASS、tmpfs 退回時 PASS | ① | 待寫 |

## 4. 擁有權（設計 §4）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| O1 | 掛載點只有 `batman-omd-db` 寫：沒有 `stop()`、不 `umount` | T41-9（OMD：靜態斷言腳本沒有 `stop()`、沒有 `umount`） | 加一個 `stop()` 的版本 → FAIL | ① | 待寫 |
| O2 | `dbFile` 只有 ckeys 寫；其他人寫的會被下一次 converge 蓋回並記漂移 | T41-1（CK：輸入裡 `dbFile` 是別的值 → 輸出換回，漂移有記） | main：不管 `dbFile` | ① | 待寫 |
| O3 | 資料庫檔只有 openmanetd 寫 | 不需要新測試：沒有別的寫入者（`41-stop-round6.md` §4 清點） | 不適用 | — | 已做（清點） |
| O4 | 啟動者與讀者的清單完整 | 清點指令重跑，比對 `41-stop-round6.md` §4 的表 | 不適用：檢查清單，不是修正 | ② | 待寫（實作 PR 重跑一次，附輸出） |

## 5. 依賴元件（設計 §10）

| 列 | 狀態／依賴元件 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| D1 | N2 重開後還沒收到鄰居：API 清單少了鄰居；App 不讀這個 API | T41-4（NODE：60 s 內表裡有鄰居） | 不適用 | ① | 待寫 |
| D2 | N2F：openmanetd 表凍結；logd 被洗；CPU；共用 `/tmp` 暫存溢寫；OTS 的 RAM | T41-8（BENCH：既有鄰居的 `updated_at` 是否還會變、CPU、每分鐘 log 行數、`df /tmp` 峰值、`VmHWM`、`MemAvailable`） | 量測 | ① | 待寫 |
| D3 | N1X：halow-status 顯示 `CRIT svc openmanetd` | T41-5（BENCH） | 掛載正常時沒有 CRIT | ① | 待寫 |
| D4 | N1X：autocommit 回 `svc openmanetd down`；用 `AUTOCOMMIT_DRYRUN=1 AUTOCOMMIT_FORCE_TRIAL=1`，前提是 p6、防火牆、mesh11sd 都正常 | T41-5（BENCH）；T41-6（BENCH：試用槽退回） | 掛載正常時 dry-run 不回這個原因 | ① | 待寫 |
| D5 | N1X：meshled 的失敗原因有 `svc:openmanetd` | T41-5（BENCH） | 掛載正常時沒有 | ① | 待寫 |
| D6 | N1X：joinwatch 的 reconcile 不送 start | T41-5（BENCH：`$RUNDIR/addr-defer.starts` 不存在）；既有 `tests/463/addr-defer-463.sh` | 既有測試自己的負對照 | ① | 待寫 |
| D7 | N1X：S89 provhelper（未認領）start → 一輪 respawn | T41-11 的反例：N1X 時未認領開機（BENCH，記錄） | 見 TR5 | ① | 待寫 |
| D8 | N1X：認領時執行中套用叫 start，判定回 `failed(services)`；App 顯示認領失敗。⚠️ R 是否寫入認領紀錄、App 是否讓人重試，待驗 | T41-12（PH）＋ T41-5（BENCH：App 認領一次，記下 App 結果與 R） | 見 C9 | ① | 待寫 |
| D9 | N1X：`batman-slot commit`、bat0-up、USB hotplug 叫 start | T41-5（BENCH：再觸發一次 `/etc/init.d/openmanetd start` 代表這幾條） | 見 TR7 | ① | 待寫 |
| D10 | N2x、殘留、`config.yml` 壞掉：guard FAIL，分開報原因 | T41-3（GUARD） | 見 C10 | ① | 待寫 |
| D11 | N2：guard PASS | T41-3（GUARD）＋ T41-4（NODE） | 見 C10 | ① | 待寫 |

## 6. 中斷與生命週期（設計 §8、§11）

| 列 | 設計 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| L1 | install／第一次開機：有掛載和 `dbFile`；`/etc/rc.d/S88batman-omd-db` 指向 `../init.d/batman-omd-db` | T41-4（NODE） | Makefile 的 enable 清單沒有這一項的建置 → 沒有 rc.d 連結 → FAIL | ① | 待寫 |
| L2 | start：開機穩定後 overlay 寫入 = 0；FAIL 一律附檔名，只有資料庫檔算本修正的 FAIL | T41-4（NODE：uptime > 5 分鐘起 10 分鐘，`find -newer` 為空、p2 寫入扇區 = 0） | 今天的映像：p2 +360 KiB | ① | 待寫 |
| L3 | restart、當機：沿用掛載與檔 | T41-5（BENCH） | 不適用 | ① | 待寫 |
| L4 | upgrade、rollback、downgrade：新槽第一次開機寫 `dbFile`；rollback 回到 T0 | T41-6（BENCH） | 不適用：觀察 | ① | 待寫 |
| L5 | upgrade 到掛載壞掉的映像 → 試用不提交、退回 | T41-6（BENCH：N1X 例） | 見 TR8 | ① | 待寫 |
| L6 | 中斷：①②③之後被斷電或訊號打斷 → 共用 `/tmp` 裡沒有 `db/`；重跑 init 能補完 | T41-9（OMD：在各步之後停下） | 先 `mkdir db` 再 mount 的版本 → 中斷時 `db/` 在共用 `/tmp` | ① | 待寫 |
| L7 | 開機腳本沒有逾時：腳本只用不會卡住的指令 | T41-9（OMD：靜態斷言沒有 `sync`、`ubus`、`sleep`、網路指令） | 加一行 `sync` 的版本 → FAIL | ① | 待寫 |
| L8 | 斷電：沒有東西在寫 overlay | T41-7（ACC） | 不適用（驗收） | — | 待寫（擁有者拔卡） |
| L9 | 平台：Pi 4 bcm2711 | T41-4、T41-5、T41-6、T41-8、T41-11 都在 45d7 上跑 | — | ① | 待寫 |
| L10 | 平台：Pi 3A+（不再量產支援）、CM4（v2.3） | — | — | — | 不在本版（擁有者 2026-12-12；CM4 隨 #115） |
| L11 | 依賴重啟（alfred、converge、procd）：掛載不受影響 | T41-4（NODE：重啟 alfred 後掛載與檔仍在） | 不適用 | ① | 待寫 |

## 7. 跨元件對話（設計 §12，階梯圖）

| 列 | 對話 | 測試 | 狀態 |
|---|---|---|---|
| LD0 | L41-0 init → 掛載點：拒絕的各種情況、敵對的 root 預掛 | T41-9（OMD） | 待寫 |
| LD1 | L41-1 converge → `config.yml` → openmanetd：`db/` 不在就 halt | T41-1、T41-4、T41-5 | 待寫 |
| LD2 | L41-2 鄰居 → openmanetd（B12）：最多 16 MB，之後表凍結 | T41-8 | 待寫 |
| LD3 | L41-3 guard → 節點：沒回應就 FAIL | T41-3 | 待寫 |
| LD4 | L41-4 健康檢查者、啟動者 → procd：各方以為的與事實一致 | T41-5、T41-6、T41-12 | 待寫 |

## 8. 安全（設計 §13、§13a）

| 列 | 主張 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| SEC1 | B15：非 root 不能在 `/tmp/run` 預放連結或資料夾 | 既有 `tmp-trust-280`（`daily-validation.sh:2824-2830`）＋ T41-9（OMD：連結 → 不掛） | 既有測試的負對照；T41-9 拿掉連結檢查 → 掛到連結的目標 | ① | 待寫（T41-9 那段） |
| SEC2 | B15：非 root 讀不到資料庫（0700） | T41-4（NODE：以 `nobody` 讀 `/tmp/run/openmanetd/db` → 拒絕） | 今天的映像：`/etc/openmanetd` 0644，`nobody` 讀得到 | ① | 待寫 |
| SEC3 | root 預掛一個沒有上限或 `mode=1777` 的 tmpfs → 拒絕，不沿用 | T41-9（OMD） | 見 TR3 | ① | 待寫 |
| SEC4 | B12：成員造成的空間耗用最多 16 MB | T41-8（BENCH：灌滿後 `df /tmp/run/openmanetd` ≤ 16 MiB；共用 `df /tmp` 不變） | 今天的映像：表長在 overlay，沒有上限（設計 §13 的換算） | ① | 待寫 |
| SEC5 | R103 部分符合：處理速率與 CPU 沒有上限 | T41-8（BENCH：量出數字） | 量測 | ① | 待寫 |
| SEC6 | fail-closed：掛不上 → openmanetd 不寫到共用 `/tmp`，也不寫到 overlay | T41-5（BENCH：N1X 時 `/tmp` 下沒有 `openmanetd.db*`、overlay 也沒有新的） | 拿掉 `db/` 這一層（`dbFile` 直接指到掛載點）→ 掛載失敗時資料庫建在共用 `/tmp` | ① | 待寫 |
| SEC7 | 供應鏈：上游不替 `dbFile` 建資料夾（每次上游升版都要重驗） | T41-5（BENCH：N1X 時 `db/` 不存在） | 不適用：這是對上游的假設，T41-5 就是它的偵測 | ① | 待寫 |
| SEC8 | #280：兩個新的 `/tmp` 字面值在 allowlist 裡；放寬 allowlist 照 L3 送審 | T41-10（TT） | allowlist 沒有那兩行 → `check-tmp-trust` FAIL | ② | 待寫 |
| SEC9 | F11：鄰居資料不再寫到卡上（例外見設計 §5 ②） | T41-4（NODE：overlay 上沒有新的資料庫檔） | 今天的映像有 | ① | 待寫 |

## 9. 實作檢查清單（設計 §19）→ 測試

| 項目 | 測試 |
|---|---|
| 掛載函式的條件（D MINOR-5、E MINOR-3、F MINOR-4） | T41-9 |
| T41-4 比裝置號、附檔名、排程避開改設定的套件（D MINOR-4、E MINOR-4） | T41-4 |
| T41-5 的 N1X 段與 autocommit dry-run（D MINOR-4、E MINOR-5） | T41-5 |
| allowlist 兩行、L3（D MINOR-6） | T41-10 |
| 查詢溢寫與記憶體的數字寫進 #195（D MINOR-7） | T41-8 |
| Makefile 的 enable 清單（F MINOR-3） | T41-4（L1） |
| T41-11 在 log 被洗掉前取證，讀不到就 FAIL（F MINOR-5） | T41-11 |
| guard 自己沒回應時改成 FAIL（C MINOR-6，部分） | T41-3 |

## 10. 缺口

每一列都有測試，或寫明不在本版、不需要測試的理由。新測試全部還沒寫：

- 單元與腳本：T41-1、T41-3、T41-9、T41-10、T41-12。
- 節點：T41-4。
- bench：T41-5、T41-6、T41-8、T41-11。
- 驗收：T41-7。

下一步，依擁有者規則：
1. 先寫單元與腳本測試，在今天的 main 上記下負對照，填進本表。
2. 節點與 bench 測試要在實作映像建好後才能跑。它們的負對照（今天的映像）可以先在 45d7 上量。

## 11. 已寫的測試與負對照（2026-12-17）

每個測試都做了兩件事：
- 在今天的 main 上跑，確認它 FAIL（負對照）；
- 套上一個暫時的最小實作或原型（不提交），確認它能 PASS，證明測試本身可達成。

| 測試 | 檔案 | 今天的 main | 暫時的原型 | 突變 |
|---|---|---|---|---|
| T41-1 | `feed/batman-prov/src/ckeys/files_41_test.go` | 4 個測試全部 FAIL（11 種輸入都沒有 `dbFile`；舊路徑留著；漂移沒蓋回） | `omKeys` 加 `dbfile`、`omManaged` 加一行：整個 ckeys 套件 `ok` | — |
| T41-12 | `feed/batman-prov/src/cmd/batman-provhelper/sl3_41_test.go` | PASS（釘住既有行為：halt 的 openmanetd → `failed(services)`） | 不需要 | `procdRunning` 把 halt 當成在跑 → FAIL（`sl3Judge(claim) = "ok"`） |
| T41-3 | `scripts/test-flash-write-guard.sh` | 2 ok、6 FAIL（資料庫檔、殘留、別的程式的資料庫、tmpfs 退回、沒有 upper、find 出錯都回 PASS） | 原型 guard：8 ok、0 FAIL | — |
| T41-9 | `tests/41/omd-db-41.sh`（root） | FAIL：init 不存在 | 原型 init：54 項全過 | 「先建 `db/` 再掛」→ `mountfail-no-db` FAIL；「子字串比對選項」→ `nr-inodes-160-refused` FAIL |
| T41-10 | 既有 `scripts/check-tmp-trust.sh` | 加入兩個新字面值（ckeys 常數、init 的 `MDIR=`）而不加 allowlist → rc 1，`UNTRUSTED ckeys/files.go:318` | — | — |

T41-12 的 JSON 形狀取自 45d7 的唯讀 `ubus call service list`：openmanetd 在跑時的樣子，以及 urandom_seed `running: false` 的樣子。⚠️ openmanetd 在 respawn 上限後 halt 的確切形狀，要由 T41-5 在 bench 上取得後替換。

還沒接進 CI：T41-1、T41-12 跟著 `go test ./...` 自動跑；T41-3、T41-9 的 CI 步驟（T41-9 要 root）隨實作 PR 一起加，否則 main 會紅。

**T41-10 同時抓到我自己的測試檔**：`files_41_test.go` 裡的 `/tmp` 字串是測試用的 YAML 文字，但檢查分不出來，會讓 CI 紅。
- 照 `#254 S5 offline tests` 的寫法，allowlist 加了一行，只放行這個檔裡 `dbFile: /tmp/` 和那串舊路徑。
- 加了之後，整棵樹 `check-tmp-trust: 0 untrusted line(s)`。
- 依 REVIEW.md，放寬 allowlist 屬於 L3，實作 PR 要列出。

## 12. 實作後的結果（2026-12-17，本機）

| 測試 | 結果 |
|---|---|
| T41-1、T41-12（Go，WSL go 1.26.4） | `go test ./...`：25 個套件 ok、0 FAIL |
| T41-3（`scripts/test-flash-write-guard.sh`） | 8 ok、0 FAIL |
| T41-9（`tests/41/omd-db-41.sh`，WSL root） | `OMD-DB-41 checks=54 ALL PASS` |
| T41-10（`check-tmp-trust`，含兩行新 allowlist） | `0 untrusted line(s)` |
| 新 guard 對 45d7（今天的映像，T0，唯讀） | FAIL rc 1：這次開機寫了 `/overlay/upper/etc/openmanetd/openmanetd.db{,-wal,-shm}` — 真機負對照 |

- **未跑**：`test-tmp-trust.sh`（`/tmp` 檢查本身的突變測試）在 Git Bash 太慢，交給 CI。
- **測試的修改**：T41-9 的靜態檢查原本把 init 註解裡的「no umount」也算進去，改成略過註解行，和「不可卡住的指令」那項一致。規則本身沒放寬。
- **要新映像才能跑的測試**：節點與 bench 測試 T41-4、-5、-6、-8、-11，以及驗收 T41-7。

## 13. 真機結果（45d7，bench 映像 `2.0.2-wsl.23+64aebfe.fw44c049a.bench`，2026-12-17）

寫入：用 `sysupgrade -n` 寫進試用槽（bench rom 的 allow-no-maint），開機後 autocommit 在 126 s 提交（`AC COMMITTED slot=B`）。

| 測試 | 結果 | 證據 |
|---|---|---|
| T41-4（已認領，N2） | ✅ PASS | 8 項 ok；開機 300 s 之後監看 600 s：overlay 的分割區 mmcblk0p4 寫入 0 個扇區、0 個檔。負對照（wsl.22）：60 s 內 72 個扇區，`openmanetd.db-wal`、`-shm` |
| guard 對真機 | ✅ | wsl.22：FAIL rc 1，列出 3 個這次開機寫的資料庫檔；wsl.23：`PASS: no state database on the rootfs overlay` |
| T41-11（未認領：用 App 恢復原廠） | ✅ | `verdict factory-pending` → `f1`。log 第 796 行 `batman-omd-db: … mounted`（08:19:38）早於第 937 行 provhelper `verdict f1: start openmanetd`（08:19:46）。openmanetd 只有一個 pid，banner 只出現一次（respawn 0），有 `Database connection established`，沒有開不了資料庫的錯誤 |
| T41-5 N1X（未認領，以及重新認領後） | ✅ 部分 | 卸載後在掛載點放一個普通檔：init `refused: /tmp/run/openmanetd is not a directory`（rc 1）；openmanetd `FTL Failed to connect to database … not a directory`，respawn 到上限後 halt（開機以來共 7 次啟動）。`/tmp` 和 overlay 都沒有任何 `openmanetd.db*`（fail-closed；也確認上游不會建資料夾）。`addr-defer.starts` 不存在。halow-status：`[CRIT] svc: openmanetd not running`。procd 的 JSON：`running:false, exit_code:1`（T41-12 已改用這份） |
| T41-5 meshled | ⚠️ 未驗 | 未入網的 bench 節點 LED 一直是 `LOCKED DARK`，走不到 `svc:openmanetd` 的檢查；要在已入網的節點上驗 |
| T41-5 autocommit 原因 | ⚠️ 移到 T41-6 | 試跑時開機已超過 300 s 的視窗，autocommit 沒有輪詢健康檢查就判定 REVERT（`reason: unhealthy`），所以看不到 `svc openmanetd down`。要在開機視窗內就處於 N1X，也就是 T41-6 的「掛載壞掉的試用映像」 |
| T41-5 認領（N1X 下用 App 認領，D8） | ⚠️ **與設計不同** | App 顯示「正常：已加入這支手機」，沒有顯示設計 §10 D8 預期的「認領失敗」。節點：`claim committed to R generation 9` → 套用時叫 openmanetd start（仍起不來）→ 約 100 s 後 helper 換了新程序，`rwrite: this boot committed a change that has not rebooted yet: rebooting again` → 重開（`trigger=sl3 change`）→ 新開機掛載正常 → `sl3: claim generation 9 reported ok`。也就是說：N1X 由暫時原因造成時，套用流程靠一次重開自己恢復，使用者看到成功。若 N1X 是持續的（映像本身的錯），重開後仍是 N1X，S89 的回報會是什麼，還沒測（要用 T41-6 的壞映像）。設計 §10 的 D8 那一列要照這個結果改寫（凍結後的發現，屬於依賴元件的行為記錄，結構不變） |
| 其他 | ❓ | 試跑目錄 `autocommit.dry.d/` 的兩個檔讀出來是 `I/O error`，原因不明，未歸因 |

**還沒做**：
- T41-8：灌滿 16 MB。
- T41-6：試用槽故意弄壞 init → autocommit 不提交、退回，同時驗證 autocommit 的原因，以及持續 N1X 下認領的回報。這要另建一個壞映像。
- T41-7：驗收，要擁有者拔卡。
- meshled 在已入網節點上的行為。

## 14. 真機結果，第二部分（45d7，2026-12-17）

### T41-8：把 16 MB 灌滿（bench 映像 wsl.23，已認領、未入網）

做法：eth0 先移出橋接（隔離 alfred，偽造資料才不會同步到別台），送一列偽造鄰居資料；用填充檔把專屬 tmpfs 塞到只剩 28 KB；再送 3 列新的、重送 1 列舊的；量 120 s 的 CPU；kill openmanetd；複製資料庫；最後重啟 alfred 清掉暫存、eth0 放回。腳本 `<bench workdir>/exp/t41m/t41-8.sh`（bench），log `<bench workdir>/exp/t41-8.log`。

| 斷言 | 結果 | 證據 |
|---|---|---|
| SEC4：空間有上限 | ✅ | 掛載點 `mnt_used_kb=16384 mnt_avail_kb=0`；共用 `/tmp` 從頭到尾約 1520 KB；MemAvailable 7,735,312 → 7,718,556 kB（少 16.4 MB） |
| C8：滿了插入失敗、照跑 | ✅ | `Error inserting node data into database error="database or disk is full"` 共 9 次；openmanetd 的 pid（5708）在整段期間不變 |
| TR11：滿了 kill → respawn | ✅ | 新 pid 18682，`Database connection established`（掛載點仍然是滿的） |
| 完整性 | ✅ | 複本 `PRAGMA integrity_check` = ok |
| SEC5：CPU | ✅（範圍有限） | 表滿時 120 s 內 openmanetd 用了 56 ticks（0.56 s）。只有一個本機偽造來源，不是大量灌入的壓力測試 |
| D2：表凍結 | ⚠️ 與 WSL 模擬不同 | 表滿時既有的小列仍在更新（6c89 `updated_at` 09:08:55、47ee 09:07:55，都在 09:04:57 填滿之後）；寫不進去的是大的新列。設計 §10 N2F 那一列的「整張表凍結」要改成「新增失敗；既有小列的更新多半仍成功」 |
| D2：查詢時溢寫到共用 `/tmp`、openmanetd 記憶體 | ❌ 未量 | 節點 API 要登入，沒有呼叫。VmHWM 在灌入期間 45,060 → 45,376 kB |
| 1000 筆大量灌入 | ❌ 做不到 | 本機 alfred 一個來源只放一筆；要多台或模擬多來源，記為缺口 |
| 隔離收尾 | ✅ | `alfred t41fake left: 0`；eth0 已放回 |

第一次啟動沒有跑起來：busybox 沒有 `nohup`，`setsid nohup` 直接失敗，節點上什麼都沒動。改用 `setsid sh` 重跑。

### T41-6：掛載壞掉的試用映像要退回（bench 映像 wsl.24）

壞映像：只在 WSL bench 分支上（`bench/41-broken-init`，`c015ea4`），init 的掛載選項打錯一個字 `nr_inode=16`，模擬我們自己寫錯。用 `sysupgrade -n` 寫進試用槽 A。

| 斷言 | 結果 | 證據 |
|---|---|---|
| N1X：掛載失敗 → openmanetd 起不來 | ✅ | `batman-omd-db: mount of /tmp/run/openmanetd failed: openmanetd will not start`；openmanetd 啟動 6 次，`Failed to connect to database … no such file`；`/tmp/run/openmanetd` 是空的普通資料夾（中斷表 ② 之後的狀態），沒有 `db/` |
| SEC6：沒有任何資料庫檔落地 | ✅ | `/tmp` 和 overlay 的 `find -name 'openmanetd.db*'` 都是空的 |
| D4：autocommit 的原因 | ✅ | 開機 336 s 時 `autocommit.why` = `svc openmanetd down` |
| TR8 / L5：不提交、自動退回 | ✅ | `TRIAL-REVERTED slot=A version=2.0.2-wsl.24+c015ea4.fw0c69259.bench waited=571s reason=svc openmanetd down`；開機原因 `trigger=autocommit: trial slot A reverted (svc openmanetd down)` |
| 退回後 | ✅ | 跑 wsl.23（B 槽），tmpfs 掛著，openmanetd 在跑 |
| 負對照 | ✅ | 掛載正常的 wsl.23 試用槽在 126 s 提交（§13） |

另外記下：寫入 wsl.24 那次開機的上一次關機，被記為 `prev=SYSUPGRADE-REBOOT … UNCLEAN — no shutdown ran`。sysupgrade 的重開是否本來就該歸在這一類，#405 的紀錄裡已列為待對照，和 #41 無關。

**沒測到**：持續 N1X（壞映像）下的認領回報。45d7 已經認領，要測就得再恢復原廠一次，這次沒做。暫時 N1X 下的認領結果見 §13。

## 15. 剩下的

- T41-7：驗收，50 次斷電加離線 fsck，要擁有者拔卡。
- meshled：要在已入網的節點上驗。
- T41-8 的兩個缺口：大量來源、查詢時的溢寫。
- 持續 N1X 下的認領回報。
- 設計 §10 要照實改兩列：D8（暫時 N1X 下認領會重開一次、回報 ok）和 N2F（表滿時既有小列仍會更新）。

## 16. T41-8 的兩個缺口：大量來源、查詢時的溢寫（⚠️ 模擬，2026-12-17）

在 45d7 上多跑一個 openmanetd 會改節點的 uci 和 overlay（上游有十幾處會寫 uci；節點上也沒有 `unshare`），所以改在 WSL 做：
- **openmanetd**：用上游 1.3.10 原始碼自建，amd64，以一般使用者身分執行（不是 root，它呼叫 uci、nft 只會報錯）。資料庫放在 WSL 裡另掛的 tmpfs，選項和節點上的相同：`size=16m,nr_inodes=16,mode=0700`。
- **alfred**：換成一支假的 alfred unix socket（bench 工具，Go，照 `packet.h` 和 `unix_sock.c` 的 push_data 格式），回 N 個來源，每個是 60 KB 的偽造節點資料。
- **API**：不開登入，只聽 127.0.0.1。
- **暫存檔**：`SQLITE_TMPDIR` 指到另一塊 tmpfs，用來量查詢時溢寫多少。

這不是 Pi，也不是節點上的 SQLite；數字只看規模和趨勢。真機的錨點是 §14（單一來源：120 s 內 0.56 s CPU）。

| 項目 | N=1 | N=1000 |
|---|---|---|
| 收進表的列數 | 1 | **224**（設計估約 220） |
| 掛載點用量 | 124 kB | 16384 kB（滿；`integrity_check` ok） |
| openmanetd CPU（每 60 s 讀一輪） | 約 0.03 s | 約 2.2 s（約占一顆 x86 核心的 3.7%）；Pi 4 會更高，未量 |
| log（錯誤行／分鐘） | 0 | 約 1000（每筆失敗的資料一行）；節點的 logread 環約 800 行，等於每分鐘被洗一整輪 |
| openmanetd VmHWM | 40 MB | **241 MB**（37 → 166 → 226 → 241 MB），與來源數成正比 |
| API `ListNodes` | 200，60 kB，0.01 s | 200，13.4 MB，0.05 s |
| 查詢時暫存檔溢寫（`SQLITE_TMPDIR` 峰值） | 0 | **0 kB**（排序在記憶體裡完成）；查詢前後 VmHWM 不變 |

結論：
- **空間**：16 MB 上限成立（真機 §14 也成立）。
- **溢寫**：設計擔心的「查詢時溢寫到共用 `/tmp`」在這個規模下沒有發生。
- **新發現：記憶體沒有上限。** openmanetd 的記憶體隨 alfred 來源數線性成長，1000 個 60 KB 的來源約 241 MB；alfred 自己還要另存一份，約 60 MB。這不是 #41 造成的，今天的映像也一樣，但 #195 的 RAM 預算只剩約 200 MB 餘裕。
  - 威脅模型的殘餘 S-41a′ 補上「記憶體沒有上限（alfred 與 openmanetd）」。
  - #195 記一筆。
  - 修法在上游（每個來源的大小、來源數的上限），本設計不加機制。

工具（bench，不進 repo）：`<bench workdir>/exp/t41sim/fakealfred.go`、`run-sim.sh`；log `sim-n1000.log`。
