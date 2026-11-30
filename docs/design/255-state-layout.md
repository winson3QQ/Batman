# #255 v2.0：設定狀態放哪裡（state layout）設計

狀態：**凍結**（使用者 2026-11-30）。兩位獨立 reviewer 共 7 輪；最後一輪設計類 0 BLOCKER；剩下的修正列在 §14，實作時逐項附實機負向測試。
範圍：#255 的聯合設計（唯一來源、開機判定、恢復原廠、v1.6 轉換），並處理 #41、#439、#405 的相關部分。審查等級 L3。

## 1. 目標
- 設定與認領狀態只有一個權威來源（p5 的 `/v2/`），只有一個寫入者（helper）。
- 開機只讀、提交只有一個原子點；任何讀不到、對不上的情況一律 fail-closed（上鎖、不改寫狀態）。
- 斷電是電池節點的正常關機方式：提交與讀取都以真斷電實測驗證（N6）。

## 2. 結構
| 層 | 內容 | 寫入者 |
|---|---|---|
| **R**（p5 `/v2/`） | 唯一來源：`HEAD`、`identity/`、`lkg`、`gen-N/`、`wtxn`、`reset-progress`、`.t16-progress`、`.stage/` | 只有 helper |
| **RUNDIR**（`/tmp/run/batman/`，root 0700） | 判定、事實、工作副本 | 逐檔一個寫入者（§9） |
| **承載鍵**（各槽 overlay） | 由 R 推導的安全設定 | converge（最終寫入者） |
| **p6**（明文） | 資料、日誌、容器映像、`state/prov-state` | 見 §9 |

- overlay 永遠不當判定的輸入。p6 只能讓判定更嚴，而且只在 HEAD = `factory` 時被讀。
- v2.0 的 p5、p6 都是明文（加密在 v2.3，#111）。

## 3. R 的格式
```
/v2/HEAD        "batman-r <n>" / "factory <last_gen>" 或 "gen <N> <sha256(MANIFEST)>" / "sum <前兩行 sha256 前 16 hex>"
/v2/gen-<N>/    MANIFEST（含 parent）、auth.cbor、cfg.cbor
/v2/lkg         LKG 世代號
/v2/wtxn        進行中的多步驟操作
/v2/reset-progress  恢復原廠收尾進度（含 kind、當下 prov-state 的雜湊）
/v2/.t16-progress   v1.6 轉換進度
/prov.meta      v1.6 樁（v=2，讓 v1.6 讀到時凍結）
```
- 第 1 行 n = 1 → 讀；n > 1 → 太新；sum 不符或其他 → 壞掉。**R 格式有任何改變就提高 n。**
- 世代號只增不減：新號 = max（HEAD 的 N、`last_gen`、磁碟上所有 `gen-*`）+ 1。
- auth（不隨「退回上一份設定」退回）：紀錄、成員、mesh 秘密、root 雜湊、SSH 公鑰、操作員關電台、dropbear 主機金鑰、延續類。cfg：AP、無線非秘密設定。
- 保留集合 = HEAD 的世代 + `lkg` 的世代。

## 4. 掛載與讀取
- 只有 helper 掛 p5；其他程式改讀 RUNDIR。掛載一律重播日誌（不准 `noload`）、帶 `errors=remount-ro`、`nosymfollow`。
- p5 的內容可能被拿到卡的人改過：每個檔只讀一般檔、不跟隨 symlink、不阻塞、最多 1 MiB，不符 → F5 unreadable（security 複審 #455）。
- 讀取用 Go、看 errno（分得出讀取錯誤和不存在），在子程序裡跑；斷電實測：重播日誌的掛載 55/55 讀到一致的世代；子程序 crash 或逾時 → `f5 internal`。

## 5. 判定
**第一段（S11，只讀 R）**：`gen` 且驗得過 → valid；`factory` → factory-pending（上鎖）；沒有 HEAD 而 v1.6 版面有效 → f7（轉換）；`.t16-progress` 存在 → 照 HEAD 判定再續做轉換；沒有 HEAD 而樁在 → F5；n > 1 → F5 太新；其他 → F5。factory-pending、F1、F5 的存取面相同（全關）。

**第二段（S89 helper，p6 已掛）**：只在 factory-pending 時執行；`reset-progress` 存在時不執行（收尾中）。p6 的 `prov-state` 不存在或是 unclaimed → F1；是 claimed / member 或壞掉 → F5 出廠不可信（不換槽）；p6 沒掛 → 維持 pending；batdata-mount 判定 p6 修不了 → F5。第二段定案前，helper 拒絕認領。

## 6. converge（S11）與服務閘門
- 新 init `batconverge`（S11，早於 rpcd、dropbear、network）。移除 `batman-prov-lock`、`halow-keyguard`（規則併入）。converge 開機時不 start 服務。
- **閘門**（rom 的 `batman_gate`，放在 rc.common 的 `rc_procd` 與 `reload`：init 自己寫 `boot()` 的也要經過，例如 dockerd；procd 拿到服務之後 `rc_procd` 再問一次，這時拒絕就 kill 剛設的 instance，擋住判定在兩次之間改變的競態）讀 RUNDIR 的 `converged` 與 `verdict`：

| 服務 | F1 / pending | F5 | F7 試用 | valid |
|---|---|---|---|---|
| dropbear | 不起（bench rom 只收 lab 公鑰） | 同左 | 同左 | 起 |
| uhttpd、rpcd、ttyd、tailscale、dpp-handler | 不起 | 不起 | 不起 | 起 |
| openmanetd | 起（位址保留；精靈關） | 不起 | 起 | 起 |
| dockerd、firstload、guardian | 不起 | 不起 | 起 | 起 |
| network、wpad、mesh11sd、provd | 不閘；無線秘密由承載鍵決定 | 同左 | 同左 | 同左 |

- 無線一律由承載鍵控制（非 valid / 非 member → `disabled=1`、移除秘密），因為 autocommit 需要這些服務在跑、wpad 是 AP 與 mesh 共用。
- 新 overlay 那次開機 guardian 只在 S10 被啟動一次（閘門一定拒絕），S89 helper 補啟動沒有 latch 的 guardian。
- re-converge 失敗：先移除受影響的承載鍵、stop 服務，再寫 `f5 internal`；常駐 helper 每 60 秒重試，不重開。同一個原因一直失敗時間隔加倍，最長 1 小時（穩態不寫 SD，#104）；前一次 stage 1 的 p5 卸載不掉時不再掛第二次。
- 上鎖（非 valid）逐項盡力：root 欄位先寫；某個 uci 設定檔或某個檔寫不了（uci 讀到解析錯誤也算，只有 `Entry not found` 是不存在），不影響其他項，錯誤仍回報（→ `f5 internal`）。上鎖移除 mesh / AP 介面所有可放秘密的選項（`key`、`sae_password`、`key1`–`key4`）；介面的 radio 解析不出來時介面本身 `disabled=1`。sta（上行 Wi-Fi）不是承載鍵：它是現場網路的設定，不是節點的門；恢復原廠（PR 6）清 overlay 時一併清掉。valid 的套用是全有全無（失敗就上鎖）。
- re-converge 或重試之後：無線先 `wifi reload`（上鎖本身也失敗時改 `wifi down`：uci 可能還留著失敗的 valid 套用寫進去的值），再讓每個受閘服務照閘門 start / stop。
- 依判定行動的讀者（node 的狀態變更、S89、OTA 閘門）讀「已定案」：verdict → 這次開機的 `converged` → 再讀 verdict 一致；否則當 `f5 not-converged`（S89 視同沒收斂，重試）。
- **承載鍵**：存取類（shadow root 行、authorized_keys、dropbear 密碼登入、openmanetd 的 auth / terminal / setup 鍵、rpcd login）；無線類；延續類（IP、hostname、主機金鑰）；rom 常數（`ttylogin=1`、`login.sh`、shadow `root:!`）。走 uci API 加鎖；非 uci 檔相同不寫、不同 tmp → fsync → rename。
- **秘密檔權限**：converge 每次開機強制 wireless、shadow、authorized_keys、主機金鑰、openmanetd 設定、tailscale 狀態檔（tailnet 身分）為 root 0600；執行期 `/var/run` 的 hostapd / wpa_supplicant 設定檔改 `root:network 0640`。
- **延續類**：主機金鑰 R 為準；IP 類 overlay 是開機預設值才用 R 蓋，openmanetd 保留過的值保留並提交；認領提交時一併帶上（主機金鑰在認領時由 helper 產生）。

## 7. 提交（只有 helper 寫 R）
拿 `helper.flock` → 讀寫掛載 p5 → 清 `.stage`、`HEAD.tmp`、保留集合以外的 `gen-*`（HEAD 是 gen 時也清殘留的 `reset-progress`）→ 寫 `.stage/gen-n`（每檔 tmp → fsync → rename，MANIFEST 最後）→ rename 成 `gen-n` → 寫 `HEAD.tmp` → **rename 成 `HEAD`（唯一提交點）** → 回收 → umount → re-converge → helper 更新 p6 `prov-state`。試用槽不提交。

**OTA 閘門**（`batman-slot node_checks`）：保留開錯槽、試用中；刪 `.seeded` 與 `p5_freshness_gate`；改看 `verdict = valid` 且沒有 `wtxn`。

## 8. 恢復原廠（T8）與轉讓
- `reset` 動詞（helper 自查：已提交槽、不是 member、tryboot 沒 arm、沒有 wtxn、主人簽章綁定目前 HEAD）→ 寫 `reset-progress` → HEAD rename 成 `factory`（提交點）→ `batman-slot reboot committed`。
- 收尾（每步先確認執行中是已提交槽；進度記在 R，可續做）：清目前槽 overlay → 另一槽標 BAD → 刪 p5 的 v1.6 憑證（保留樁）→ 比對 prov-state 雜湊 → p6 清除（只留 `apps/` 的映像與 rom 內建設定、`lost+found`、`.faketime`）→ 回收世代 → F1。
- **邏輯重置**：被刪的資料可能被救援工具救回；曾給過別人 root 的節點，T8 也不能恢復信任。app 的轉讓檢查清單：管理員換 mesh 密碼、隊伍撤銷 TAK 憑證、提醒換重複使用的密碼、當面交 QR；**轉讓給不信任的人請換一張新卡**。

## 9. 擁有權
| 資源 | 寫入者 | 讀者 |
|---|---|---|
| R（`/v2/*`） | helper | helper |
| RUNDIR `verdict`、`converged`、工作副本 | helper | 閘門、batman-slot、autocommit、halow-status |
| RUNDIR `batman-storage.crit` | batdata-mount | helper |
| 承載鍵 | converge（次要寫入者：morse 驅動的頻道、chanfix、99-halow-identity、openmanetd 的位址與精靈；v1 無線交易回放只在已定案判定 valid / f7 時寫，判定在每次回放前重讀（動詞、開機、開機重試），上鎖時不回放、`.txn` 留給 PR 3；dpp-handler、halow-setkey 只有 root 能觸發，dpp-handler 只在 valid 起） | 系統服務 |
| p6 `state/prov-state` 第 3 欄（last_known_state，第二段判定的旁證） | helper：已定案判定 f7 時的對帳（v1.6 仍擁有狀態）、認領 / 回放提交、PR 3 起 R 提交之後 | 第二段判定、96、v1.6（退回時） |
| p6 `state/prov-state` 其他欄 | 99zz（S10）與 helper 的對帳：第 3 欄照抄，沒有格式正確的行就不寫 | autocommit |
| p6 清除 | helper | — |
| p1 BAD、autoboot | batman-slot | 韌體 |

## 10. v1.6 轉換（T16）
試用期不寫 R、不給任何公鑰、服務照 v1.6 紀錄起；legacy 在試用期就判失敗。autocommit 之後（可續做）：先把 v1.6 槽標 BAD → 公鑰取 v1.6 紀錄的現行集合 → 身分與延續類 → gen-1（unclaimed → factory）→ HEAD → 樁 → 刪 v1.6 憑證副本。

## 11. F5 與換槽、防降版
- 讀取錯誤類、太新 → `batman-slot tryboot-other`（新子命令，只試一次）；內部錯誤 → 不換槽、重試；出廠不可信、p6 壞、轉換殘缺、身分不符 → 不換槽。F5 不接受推送。
- 防降版：已出貨的 `release.Decide` 為基準；rom 加 `release-min-version`（單調，缺了不准 build）；`tryboot-other`、`rollback` 檢查目標槽；**執行中的槽已提交**時，每次開機把低於下限的另一槽標 BAD。
- T8、T16、安全版之後到下一次 OTA 之前是單槽節點。

## 12. 安全
- **擋得住**：自然故障、遠端與網路上的人、本機非特權程式（含 provd）、從未有過 root 的被移除者。
- **擋不住（S-A）**：拿得到卡或有 root 的人；曾經拿過 root 的人可留持久後門，只有換卡能恢復信任（v2.3 處理）。
- 新增攻擊面：root 通道（0600、固定訊息集合）、`reset` 動詞、batman-slot 新子命令、helper 對 p6 的特權刪除（lstat、不跟隨 symlink、不跨掛載點）。
- 一律 fail-closed；放寬只有 F1 / F7 起 openmanetd、無線服務不閘（秘密由承載鍵控制）。

## 13. 測項（進 daily-validation；每項有負向對照）
N3 讀取單元、N4 上鎖、N5 漂移蓋回、N6 斷電迴圈（真 p5）、N7 T8（已認領節點、每步斷電、開錯槽）、N8 v1.6 轉換、N9 F5 處理、N10 只清 overlay、N11 關電台、N12 socket allowlist、N13 wtxn 斷電、N14 開機不寫 p5、N15 uid 471 黑箱搜尋秘密、N16 reset 自查、N17 安裝閘門與 R 格式版本、N18 新卡第一次開機、N19 helper respawn、N20 p6 不掛、N21 旁證、N22 converge 不寫 overlay、N23 版本下限、N24 `.stage` 不擋 OTA、N25 TF、N26 rollback、N27 p6 不格式化、N28 re-converge 失敗閘門、N29 OTS 不額外重開、N30 特權刪除、N31 延續類（量產 rom）、N32 無線承載鍵、N33 OTA 閘門表。攻擊重現類的測項在修正出貨後才公開。

## 14. 凍結時留給實作的修正（逐項先查證、附測試）
- 主機金鑰：認領提交時由 helper 產生並寫進 R（N31，量產 rom）。
- `reset-progress` 格式帶 prov-state 雜湊，TF 也記；缺或壞 → fail-closed。
- `batman-storage.crit` 也涵蓋「未知檔案系統、這次不掛」的情況。
- 換到舊槽後的延續值處理；跨 R 格式的 rollback 限制（rom `r-format-max`）。
- `morse.sh` 也會產生含密碼的 AP 設定檔（不只 `hostapd.sh`）；改 umask 027。
- OTA 閘門表補列不變的項目；harness 的 L44 流程先改。
- `batman-config-save` 仍會寫 p5（`--seed --reformat` 甚至 mkfs）：PR 3 改成只經 helper；在那之前重試的唯讀掛載可能撞上 EBUSY（→ f5 unreadable，不重試），R 被 mkfs 掉會落到 F7（security 複審 #455 A m4）。
- PR 2 單獨時，F1 認領走 v1 流程、寫第 3 欄 `claimed`，下次開機第二段判 F5 出廠不可信；PR 3 讓 F1 認領提交到 R（HEAD 變成 gen，不再跑第二段）。PR 2 到 PR 5 一起 merge。
- 上鎖節點上留著的 v1 `.txn`：不回放、不刪，OTA 閘門因它擋住（`--check` rc 5）；PR 3 把 wtxn 搬進 R 時一併處理。
- 開機（S11）時上鎖本身也失敗，network 之後照 uci 起無線；只發生在 valid 套用已提交 uci、檔案又失敗的情況，上線的是 R 自己的秘密。
- 其他見 PR 清單。

## 15. PR 順序
1. harness PR（#290）；2. 讀取、兩段判定、converge、承載鍵、rom 上鎖、閘門、秘密檔權限；3. 提交、wtxn、root 通道、寫入者改道、延續類；4. p6 權限與 crit 契約；5. v1.6 轉換；6. `reset`、TF、p6 清除、app 轉讓畫面；7. 換槽、版本下限、OTA 閘門；8. 全套驗證。
