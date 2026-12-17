# #41 設計 v3 審查 — 審查者 C（第三輪）

- 審查對象：`docs/design/41-volatile-design-v3.md`（branch `design/41-volatile`，commit `added81`），連同 `41-states.mmd`、`41-ladders.mmd`。整份重審，不只看 v2→v3 的改動。
- 依據：擁有者全域規則「Design review」、`41-reviews/brief-v3.md`、`255-threat-model.md`（§9 R-n）、`lifecycle-states.md`。
- 方法：上游 openmanetd 1.3.10 原始碼（WSL `~/omd-src/openmanetd-1.3.10`）；本 worktree 的 Batman 原始碼；45d7（`<45d7 address>`，uptime 1:30）只做唯讀指令（`/proc/meminfo`、`/proc/swaps`、`df`、`/proc/mounts`、`ls`、`grep`、`/proc/<pid>/cmdline`、`docker ps`），沒有寫入、沒有重啟。brief 第 9 點寫「no ssh」，派工指示允許對 45d7 唯讀；照派工指示做，證據列在下面。
- 擁有者的兩個決定（OpenWrt 模型、ckeys 設 `dbFile`；S-41a 接受、不另做專屬 tmpfs）不重議。MAJOR-1 是這兩個決定做出時沒有的資訊：S-41a 吃的是 RAM，不只是 `/tmp` 的寫入者。

## 0. 先前技術（先看）

有，來源清楚，記了「沒遇到專利」，§2 比較了三種放設定的位置並寫了理由。沒有重造已解的問題。

**缺一點**（併入 MAJOR-1）：設計照的 OpenWrt 模型有一個前提沒寫出來——**放進 tmpfs 的執行期資料都有上限**：logd 是固定大小的環（`log_size`）、dnsmasq 有 `dhcp-lease-max`、collectd 的 rrd 是固定大小的檔。`mesh_nodes` 沒有上限、沒有老化（上游 `internal/mgmt/node.go:229-286`、`schema.sql`），而且輸入來自 mesh。設計照了模型的「放 RAM」，沒有照「有上限」，也沒寫為什麼這裡可以不同。

## 1. 發現

### MAJOR-1（design，安全／依賴元件／先前技術）：S-41a 的「`/tmp` 滿」其實是「一半的 RAM 被釘住、到重開為止」；§10 沒有列 RAM 的依賴元件，並與 #264 已凍結的記憶體預算衝突

**情境**：一個持有 mesh 密碼的成員（或被移除、還沒換金鑰的成員）持續送偽造的 alfred 節點資料，每筆換一個負載裡的 MAC。45d7 的 alfred 是 master 模式（`/usr/sbin/alfred -f -i br-ahwlan -m -b bat0`），master 之間互相同步資料，所以**整個 mesh 的每一個節點**同時收到、同時在 `/tmp/run/openmanetd.db` 累積。tmpfs 的頁在沒有 swap 時不能回收：

```
45d7: MemTotal 7965852 kB, SwapTotal 0 kB, /proc/swaps 空;  df /tmp: tmpfs 3982924 kB (= RAM 的一半)
```

所以「`/tmp` 滿」等於約 3.8 GiB 的 RAM 不能被核心收回，直到重開。這段期間受影響的不只 §10 列的「寫 `/tmp` 的元件」，而是**節點上每一個要記憶體的程式**：

| 依賴元件（設計沒列） | 證據 | 這段期間會怎樣 |
|---|---|---|
| OTS 租戶（Pi 4 8 GB） | `264-ots-eud-patch.md:540`：「3 x 1280m + 1536m + 2 x 512m = 6.4 GiB, below the 6.6 GiB available … so even every cap hit at once does not OOM the node」；`:546`「OTS itself cannot cause a node-wide OOM」 | `/tmp` 吃掉 3.8 GiB 之後 MemAvailable 約 2.8 GiB，低於 #264 的上限總和 → 那份凍結的宣稱不再成立；整台節點可能 OOM |
| 2 GB／1 GB 的 Pi 4（TAK 的支援等級、BOM） | `254-reviews/p3-review-v5-B.md:56`「Pi 4 2 GB 也是 TAK 的支援等級」；`docs/enclosure-v3-bom.md:70`「Raspberry Pi 4 Model B 2GB」；`docs/hardware.md:153`「A 1 GB Pi 4 is comfortable」 | `/tmp` 上限是一半 RAM；剩下的一半要容納 openmanetd、helper、dockerd 與租戶 |
| OOM killer 的選擇 | 45d7 `oom_score`：openmanetd 670、alfred 666、batman-provhelper 667、dockerd 671（`oom_score_adj` 都是 0） | 分數幾乎相同，被殺的可能是 batman-provhelper——也就是做換金鑰（踢掉攻擊者的正規做法）的那一個 |

**今天沒有這個效果**：今天同一個攻擊寫的是 overlay；f2fs 的頁快取可回收，不釘 RAM。alfred 自己也把資料放在記憶體，但 alfred 的紀錄 600 s 不更新就過期，攻擊者能維持的量受「吞吐量 × 600 s」限制；openmanetd 的表只增不減。本機無特權程式（B15）今天就能寫滿 `/tmp`（1777）——這一點設計已寫，但遠端、全 mesh 同時、累積到一半 RAM 是本修正新帶來的。

**也碰到 R103**（`255-threat-model.md:1215`）：「Any management input reachable from the mesh … has stated size and rate limits … CPU and memory stay within the stated bound」。alfred 節點資料進 openmanetd 今天就沒有上限（既有的不符合）；本修正讓它吃的變成記憶體。§13 的 R-n 表沒有 R103。

**為什麼是 MAJOR**：擁有者規則——持續狀態的每個依賴元件都要有一列、有測試；「a dependent with no row … is a MAJOR」。擁有者在 2026-12-17 接受 S-41a 時，看到的是「`/tmp` 的寫入者到重開為止受影響」，沒看到「整個 mesh 的節點一半 RAM 被釘住、OTS 的記憶體預算失效、OOM 可能殺掉換金鑰要用的 helper」。T41-8 在 45d7（8 GB、沒有 OTS 租戶：`docker ps` 空）用 `dd` 撐滿，量不到這些。

**證據不足的地方**（⚠️ 推論，沒量）：多久撐滿。B 第二輪 MAJOR-1 修法第 2 步（量增長速度）v3 沒有做，改成 `dd`。速度由每筆 alfred 資料的大小上限、master 同步頻率與 HaLow 吞吐量決定；沒有數字，就不知道「重開之後多久又滿」（見 MINOR-2）。

**修法**（第三輪仍有 design MAJOR → 依停止規則交回擁有者，不再出 v4 修訂；以下是給擁有者的選項，不是新的機制要求）：
1. 把「RAM 被釘住」寫進 S-41a 與 §10：OTS 節點、2 GB 節點、OOM 對 helper 的影響各一列，並在 #264 那份宣稱旁註明「S-41a 期間不成立」。
2. 量一次：在專用 bench 節點上，從第二台送偽造的 alfred 節點資料，量每分鐘長多少、多久到一半 RAM（要先問擁有者，會撐滿那台）。T41-8 加一台有 OTS 的節點或至少一台 2 GB 的節點，觀察 OOM 殺了誰。
3. 擁有者在看到 1、2 之後重新確認 S-41a；若不接受，現成的、有上限的做法有：(a) openmanetd 專用的小 tmpfs（擁有者先前否決，這次的新資訊是 RAM）；(b) procd 的 `limits`（`RLIMIT_FSIZE`）限制 openmanetd 寫的檔大小——要先查 openmanetd 自己寫的其他檔（例如 `internal/sysupgrade/watcher.go:227`）會不會被一起限制；(c) 上游加上限／老化（設計已打算開 upstream issue）。

### MINOR-1（design，依賴元件的列與原始碼不符）：§10 幾列寫的是「預期」，其中靜默那一列與程式相反

§10 的列大多寫「預期：…」，但這些是可以從原始碼讀出來的（規則：「should be」不是證據；能唯讀查證的要在核准前查證）。我查了兩列：

- **無線電靜默的進入**：設計寫「寫不了就不進入靜默，App 照既有錯誤顯示」。實際上 `node/sl3verbs.go:532-539`：寫 `closed` 失敗**只記 log，靜默照做**（「A failure is logged and the close goes on (§14: the radios still go down; key 16.3 tells the owner)」）；`CloseRadioGate` 拿掉 seal 用的是 `os.Remove`（`converge/closed.go:29-34`），不需要空間。結果比設計預期的好（無線電照樣關），但後果不同：`RUNDIR/closed` 不在 → `joinwatch` 的 `jw_closed` 為假（`usr/bin/joinwatch:108-112,152`）→ 一個**故意靜默**的節點在未加入 `t_reboot`（3600 s）之後可能被 joinwatch 自動重開一次；`meshled` 也看不到「故意關閉」。重開後節點以 uci 停用無線電的狀態開機（`closed.go:16-17`），仍然靜默，`/tmp` 也清掉了。
- **autocommit**：滿的 tmpfs 上 `mkdir` 仍成功（只用 inode），寫內容才 ENOSPC；shell 的 `>` 會先把檔截成 0 再寫失敗。`claim()`（`usr/bin/batman-autocommit:89`）因此會「目錄建了、pid 寫不進去」→ 回非 0 → 主迴圈當成殘留的 claim 清掉再試（`:679-683`）。方向大致是設計說的（不提交，下一次重開回到已提交的槽），但路徑不是「寫不了狀態就不提交」那麼單純。

**修法**：§10 各列改成原始碼讀到的行為（附 `file:line`），讀不出來的才留給 T41-8；T41-8 的判定寫成具體的斷言（靜默：無線電真的關了、`closed` 不在時 joinwatch 有沒有排重開；autocommit：deadline 時的實際結果），並注意「`dd` 撐滿」與「inode 還有」的差別（現場的攻擊也是吃區塊，兩者相同，但要寫明）。

### MINOR-2（design，生命週期）：S-41a 的「怎麼結束：重開」只在攻擊者已經不在時成立

§10 每一列的「怎麼結束」都寫「重開」。攻擊者還在 mesh 裡時，重開後 alfred 的同步會把資料再灌進來，狀態再度出現；全 mesh 的節點同時受影響（MAJOR-1）。真正的出口是「換金鑰把那個成員排除，然後重開」。§10 的換金鑰那一列寫「要在 T41-8 驗證能不能完成」——如果在 `/tmp` 滿（加上 RAM 被釘住）時換金鑰做不完，而重開後撐滿的時間又比「重開＋換金鑰」短，這就是一條沒有出口的路。

**修法**：§10 的「怎麼結束」改成「換金鑰排除該成員後重開；只重開的話，攻擊者還在就會在 X 分鐘內再出現（X 由 MAJOR-1 第 2 步量）」。把 T41-8 的換金鑰那一項定為硬條件：做不完就回報擁有者，不是只記錄。狀態圖（`41-states.mmd`）加「`/tmp` 滿」這個可以停留的狀態與它的出口（規則 3a：可以停留的狀態要畫）。

### MINOR-3（design，契約）：「`config.yml` 壞掉 → 下一次開機修回」只在某些壞法下成立

§5 第二列與 §2「仍選 (c) 的理由」寫：壞掉時 fail-open「到下一次開機」，由 `omWith` 重寫受管理的鍵修回。`omWith`（`ckeys/files.go:173-197`）是逐行處理：只拿掉受管理的頂層鍵、在最後補上 `omManaged`，**不檢查剩下的部分能不能解析**；讀回比對的是位元組。所以：

- 檔案變成 0 位元組 → `omWith` 輸出只有受管理的鍵 → 可解析 → 修回（其他使用者設定回到預設）。✅ 設計說的成立。
- 壞在非受管理的部分（例如截在某個巢狀區塊的一行中間，或內容變成 NUL）→ `omWith` 原樣保留那些行 → viper 每次開機都讀不到 → 每次開機都回到預設的 `/etc/openmanetd/openmanetd.db`（#41 的問題回來）。openmanetd 自己的 `Persist*` 也是先解析再改（`internal/config/persist.go:51` 一帶），所以它也修不回。這個狀態持續到那個槽被 OTA 重寫或 F6，**不是下一次開機**；現場沒有人看得到（converge 判定 valid，guard 只在 bench 跑）。

現場觸發的機率我判斷不高（⚠️ 推論）：45d7 的 overlay 掛載有 `inline_data`（`/proc/mounts`），875 位元組的 `config.yml` 放在 inode 內，斷電後比較可能是「舊內容／0 位元組／新內容」三者之一，而不是寫一半。所以這是 MINOR，不是 MAJOR。

**修法**：§5、§2 寫準確：「0 位元組或只壞在受管理鍵 → 下一次開機修回；壞在其他部分 → 持續到 OTA／F6，DB 回到 overlay」。T41-1 那一例「收到壞掉的 YAML 也輸出完整的受管理鍵」要加斷言「輸出能被 YAML 解析」，並各放一個 0 位元組與一個 NUL 結尾的輸入，讓測試記下哪一種修得回、哪一種修不回（後者預期修不回，作為已知限制）。要不要讓 ckeys 在解析失敗時從 `/rom` 重建，是新機制，交給擁有者，不要求。

### MINOR-4（design，證據）：「今天：overlay 滿 → 下次開機 ENOSPC → 永久 F5、要重燒」沒有證據顯示必然發生

§8、§13（R92「改善」）、§13a、`storage-architecture.md:135` 都把今天的結果寫成「下次開機上鎖、要重燒」，這也是擁有者接受 S-41a 的比較基準。但 `put` 在內容相同時**不寫**（`ckeys/files.go:85-87`），一般的重開裡受管理的檔都沒變，就沒有 ENOSPC，也就不會走到 `converge.go:114-119` 的上鎖。會上鎖的只有「這次開機有某個受管理的檔要改寫」的情況（例如 `Persist*` 以 yaml.v3 重寫過 `config.yml`，排版與 `omManaged` 不同；或認領／換金鑰改了金鑰）。F5 的出口也不一定只有重燒（`lifecycle-states.md` §3）。

**修法**：寫準確「今天 overlay 滿的節點，在下一次需要改寫受管理檔的開機時上鎖」，附出處；R92 的「改善」照這個寫。這不改變本修正的方向（overlay 滿仍然比 `/tmp` 滿難恢復），但擁有者重新確認 S-41a 時（MAJOR-1），比較的兩邊都要是有證據的。

### MINOR-5（implementation detail）：§8 還留著「overlay 上的 WAL 可能寫一半」

v3 的改動表說 r2 MINOR-8「狀態圖改寫成不帶未證實的說法」，`41-states.mmd` 確實改了，但 §8 斷電那一列（`41-volatile-design-v3.md:175`）還寫「今天：overlay 上的 WAL 可能寫一半」。今天的 50/50 斷電基準全過，這句沒有證據。改成「今天沒有觀察到損壞」。測試：無（文件），文件 PR 的 diff 檢查。

### MINOR-6（implementation detail）：T41-4 要「沒回應記 FAIL」，但同一節的 guard 是 SKIP

§16 說 T41-4 放進 `daily-validation.sh` 與 guard 同一節，節點沒回應記 FAIL。現在那一節的 guard 在 `BENCH_NODE` 沒回應時呼叫 `suite flash-write-guard "..." ""`（`daily-validation.sh:487-493`），`suite` 的空指令是 SKIP（`:85-86`）。guard 拿掉例外之後是本修正的主要回歸防線，這裡也要 FAIL。**測試**：把 `BENCH_NODE` 指到不存在的位址跑 DV，guard 與 T41-4 兩列都必須是 FAIL（負對照：今天的 DV 給 SKIP）。

### MINOR-7（implementation detail）：§6a「執行中套用 → 相同不寫」不總是成立

openmanetd 的 `Persist*` 用 `yaml.Marshal`（yaml.v3）重寫整份 `config.yml`（`persist.go:45-51`），排版與 `omWith` 的輸出不同。這次開機只要調過音量或 GNSS，執行中套用（認領）時 `omWith(cur)` 就和檔案不同 → ckeys 在 openmanetd 執行時改寫 `config.yml` → viper `WatchConfig` 重讀。`dbFile` 的值不變，資料庫不受影響，這也是 `omManaged` 今天就有的行為，所以不是新的失敗路徑；但 §6a 的「沒有新寫入」要改成「`dbFile` 的值不變；檔案可能因排版不同而被重寫（既有）」。**測試**：T41-1 加一例：輸入是 yaml.v3 重新排版過、已含 `dbFile` 的檔，斷言輸出中 `dbFile` 只出現一次、值不變。

## 2. 查證過的假設

| 設計的假設 | 結果 | 證據 |
|---|---|---|
| A2 只有 `mesh_nodes` | ✅ | `schema.sql`（單表，`mac_addr` 主鍵） |
| 每個判定 converge 都跑 ckeys（含 F5、F1） | ✅ | `converge.go:113`（`e.Keys(v)` 不分判定）；`ckeys/files.go:261-267`（`pOMConfig` 在 `steps` 裡，valid 與上鎖兩條路都跑）；`ensureRunDir` 失敗 → `internal`，openmanetd 不起 |
| A5 `dbFile` 可設 | ✅ | 上游 `config.go` `reload()`：`GetString("dbFile")`，空 → `DefaultDBFile`；init 以 `--config "$CONF"` 指定檔（45d7 `/etc/init.d/openmanetd:11`） |
| A9 `/tmp/run` root 0755 | ✅ | 45d7 `drwxr-xr-x root /tmp/run`；`tmp-trust-280.sh:57` nobody 不能在 `/tmp/run` 建檔（`daily-validation.sh:2824`，只在 `--destructive` 跑） |
| 資料庫可讀性與今天相同 | ✅ | 45d7 今天 `/etc/openmanetd/` 0755、`openmanetd.db*` 0644；`/tmp/run` 0755 |
| 45d7 現在是 T0 | ✅ | `/etc/openmanetd/openmanetd.db-wal` 753992 B，mtime 03:22（量的當下）；`config.yml` 沒有 `dbFile`；`/tmp/run/openmanetd.db*` 不存在 |
| `/tmp` 滿只影響寫 `/tmp` 的元件 | ❌ | MAJOR-1：tmpfs 釘住 RAM，無 swap |
| §10 靜默列「寫不了就不進入」 | ❌ | MINOR-1：`sl3verbs.go:532-539` |
| §5「壞掉 → 下一次開機修回」 | ⚠️ 部分 | MINOR-3 |
| 「今天 overlay 滿 → 永久 F5」 | ⚠️ 沒有證據顯示必然 | MINOR-4：`files.go:85-87` |

## 3. 先前發現是否關閉

| 發現 | 狀態 | 說明 |
|---|---|---|
| r1 MAJOR-1 刪檔 | ✅ | 刪檔拿掉，`storage-architecture.md:133` 已寫「no file is removed」 |
| r1 MINOR-2..11 | ✅ | 第二輪已核對；MINOR-7 的「WAL 可能寫一半」見本輪 MINOR-5 |
| r2 MAJOR-1 `/tmp` 滿的依賴元件 | ⚠️ **未完全關閉** | 寫 `/tmp` 的元件都有列、有 T41-8；但 (1) RAM 的依賴元件沒列（本輪 MAJOR-1）；(2) 修法第 2 步「量增長速度」沒做；(3) 幾列是「預期」，其中一列與原始碼相反（MINOR-1） |
| r2 MINOR-2 N2x 殘留 | ✅ | §10、§4、T41-3 |
| r2 MINOR-3 `config.yml` 壞掉 | ⚠️ 部分 | 補了，但「下一次開機修回」說過頭（本輪 MINOR-3） |
| r2 MINOR-4 重讀出處 | ✅ | §4 |
| r2 MINOR-5 暫存檔 | ✅ | §11 |
| r2 MINOR-6 `storage-architecture.md` | ✅ | 已改成 v3、不刪檔；「永久 F5」那句見 MINOR-4 |
| r2 MINOR-7 R-n 表、B11、負向測試、L41-3 | ✅（R-n 表少 R103，見 MAJOR-1） | §13、`41-ladders.mmd` L41-3 |
| r2 MINOR-8 §9 狀態列、WAL 說法 | ⚠️ 部分 | 狀態列齊了；§8 還有那句（MINOR-5） |
| r2 MINOR-9 tmpfs 退回、歸因 | ✅ | §16 T41-3、T41-4 |
| r2 MINOR-10 T41-4 進 DV | ⚠️ 部分 | 寫了；同一節的 guard 仍 SKIP（MINOR-6） |

## 4. 威脅模型

### STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居 → alfred（master 同步）→ openmanetd → `/tmp` | 偽造鄰居：不變，只活到重開 | 以負載 MAC 改別人的列：不變 | 不適用 | 不變（mesh 上本來公開） | **改變且比設計寫的大**：今天吃 overlay；之後吃 tmpfs＝不可回收的 RAM，全 mesh 同時，到一半 RAM；OOM 可能波及 OTS 租戶與 helper（MAJOR-1） | 沒有讀者依它做決定：不變 |
| B15 本機非 root → `/tmp`、`/tmp/run` | 不能預放連結（`tmp-trust-280`） | 不能寫 `/tmp/run` | 不適用 | 可讀 0644 的資料庫，與今天相同 | 今天就能寫滿 `/tmp`（1777）——不是新的 | 不適用 |
| B11 手機 AP／LAN | 不適用 | 不適用 | 不適用 | API 只聽 loopback（#439），App 不讀 | dnsmasq 租約受 `/tmp` 滿影響（§10 已列）；RAM 被釘住時 hostapd／dnsmasq 也在 OOM 候選裡 | 不適用 |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | 之後不再新增；N2x 與 MINOR-3 的「壞掉的 `config.yml`」會讓資料庫回到 overlay → 再新增 | 不適用 | 不適用 |
| F14 更新／rollback | 不適用 | 不適用 | 不適用 | 另一槽保留它自己的舊資料庫 | `/tmp` 滿時 OTA 推不了（§10）；RAM 被釘住時試用槽的健康檢查可能因 OOM 失敗 → 退回（方向安全） | 不適用 |
| 節點內 root（ckeys、`Persist*`、設定 API） | — | 可改 `dbFile`，下一次 converge 蓋回；非原子寫入可讓檔案壞掉，部分壞法修不回（MINOR-3） | 漂移記在 converge.log | 壞掉時 API 改聽 0.0.0.0（既有，nft 擋） | — | root 全權（#423 S-A） |

### R-n 對照

| R | 本設計 | 說明 |
|---|---|---|
| R12 | 保持 | 資料庫不含能管別的節點的東西 |
| R13 | 保持 | 沒有決定依鄰居的說法（#463） |
| R66 | 稍好 | 之後不再新增；N2x 與 MINOR-3 的例外 |
| R92 | 改善（程度待 MINOR-4 寫準） | 今天 overlay 滿 → 在需要改寫受管理檔的開機上鎖；之後重開即清——前提是攻擊者已被排除（MINOR-2） |
| R99 | 保持 | 試用槽寫 `dbFile` 不影響舊槽；`/tmp` 滿／OOM 時不提交 → 退回 |
| R103 | **既有不符合，本設計讓它吃記憶體** | mesh 可達的 alfred 節點資料沒有大小／速率上限；R103 的測試要求「memory stay within the stated bound」，本修正後的上限是一半 RAM（MAJOR-1）。設計的 R-n 表要加這一列 |
| R110 | 保持 | 沒有新的失敗路徑 |

## 5. 依角色攻擊

- **遠端（mesh 上，持有密碼的成員或被移除的成員）**：MAJOR-1、MINOR-2。沒有新的輸入，但同一個輸入的後果從「一台的 overlay」變成「全 mesh 的 RAM」。
- **本機無特權程式**：寫不了 `/tmp/run`（`tmp-trust-280`）；寫滿 `/tmp` 今天就能做。
- **被攻破的元件**：openmanetd（root）本來就能寫任何檔；設定 API 能改 `dbFile`（N2x）。被攻破的 OTS 租戶受 cgroup 上限，不受本修正影響；但它的上限是以「6.6 GiB available」算的（MAJOR-1）。
- **實體取得卡**：與設計一致，另加 MINOR-3 的例外。
- **供應鏈**：上游版本不變。上游改資料庫檔名時 guard 看不到，T41-4（看 `find -newer` 與扇區）看得到——設計已處理。
- **我們自己的錯**：「修正只在腳本」由 T41-4 抓（負對照：45d7 今天的 WAL 753992 B，mtime 量的當下）；guard 沒回應時 SKIP（MINOR-6）；把「預期」當成行為寫進 §10（MINOR-1）。

## 6. 負對照

- T41-1、T41-3、T41-4 有負對照（設計已列；45d7 今天的狀態我重新看過，仍是 T0）。
- T41-1 要加：輸出可解析的斷言與 0 位元組／NUL 兩個輸入（MINOR-3）；yaml.v3 排版的輸入（MINOR-7）。
- DV：`BENCH_NODE` 不通時 guard 與 T41-4 都 FAIL（MINOR-6），負對照是今天的 SKIP。
- T41-8 本來就不是修正的證明；它的判定要改成具體斷言（MINOR-1），並在有 OTS 或 2 GB 的節點上跑（MAJOR-1）。

## 7. 結論

**APPROVE-WITH-CHANGES（機制本身）；但有 1 個 design MAJOR 未關閉 → 依停止規則交回擁有者，不出 v4 修訂。**

核心做法成立，我查過的部分都對：ckeys 在每個判定都寫 `config.yml`；openmanetd 只在 converge 寫好之後才起；每次寫槽 overlay 都是新的；`/tmp/run` 是 root 專用；沒有讀者依資料庫做決定。

MAJOR-1 不是要推翻擁有者的兩個決定，而是擁有者接受 S-41a 時缺的資訊：「`/tmp` 滿」在沒有 swap 的節點上是「全 mesh 一半 RAM 被釘住到重開」，會讓 #264 已凍結的 OTS 記憶體宣稱失效、可能讓 OOM 殺掉換金鑰要用的 helper，而且 R103 要列。第三輪仍有同一機制（S-41a 的依賴元件）的 design MAJOR，依規則：停下、整理三輪的共同點（三輪的 MAJOR 都在「本修正讓 mesh 輸入落到哪裡、落地之後誰受影響」，r1 是刪檔的失敗路徑，r2、r3 是落地處滿了之後的依賴元件），重看先前技術（OpenWrt 模型的「有上限」前提，§0），把結構交回擁有者：在量過增長速度（MAJOR-1 第 2 步）之後，重新確認接受 S-41a，或選一個有上限的做法。

Design MINOR（1、2、3、4）在擁有者決定後一起改。Implementation detail（5、6、7）連同它們的測試放進實作 PR 的檢查清單。
