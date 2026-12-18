# #255 v2.0：設定狀態放哪裡（state layout）設計

> **SL-3（寫入端）2026-12-01 凍結**：`255-sl3-write-side.md`。它修訂本文以下各處（以那份為準）：§2 / §3 的 `wtxn` 與 `lkg`（SL-3 沒有 wtxn、不設 lkg；auth 加 `pending`、`last_op`、`last_maint`；auth / cfg 檔內 schema 2；AP 密碼移到 auth）、§6 「運作中不 re-converge」（例外：shadow root 欄與 root authorized_keys）、§6.1「開 / 改…健康才確認，未確認回到舊的一份」（改為提交 → 重開 → 回報，不試用、不退回）、§7 OTA 閘門與 §8 reset 自查的「沒有 wtxn」（改為「沒有 pending 的 `last_op`」；OTA 只在維護模式下）、§13 N13（改為 N48 / N49）、§14 v1 `.txn` 那一條、§15 第 3 項。

狀態：**凍結**（使用者 2026-11-30）；**SL-2 部分修訂後再凍結（2026-12-01）**：無線與 uci 的套用改成「開機套用、確認前不開、運作中只准關」（§6.1），v1.6 轉換拿掉（使用者：v3.0 之前不 release、不真佈署）。審查紀錄見 `255-reviews/state-layout.md`。
範圍：#255 的聯合設計（唯一來源、開機判定、恢復原廠），並處理 #41、#439、#405 的相關部分。審查等級 L3。

## 1. 目標
- 設定與認領狀態只有一個權威來源（p5 的 `/v2/`），只有一個寫入者（helper）。
- 開機只讀、提交只有一個原子點；任何讀不到、對不上的情況一律 fail-closed（上鎖、不改寫狀態）。
- 斷電是電池節點的正常關機方式：提交與讀取都以真斷電實測驗證（N6）。

## 2. 結構
| 層 | 內容 | 寫入者 |
|---|---|---|
| **R**（p5 `/v2/`） | 唯一來源：`HEAD`、`identity/`、`lkg`、`gen-N/`、`wtxn`、`reset-progress`、`.stage/` | 只有 helper |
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
/v2/reset-progress  恢復原廠收尾進度（三行文字：格式版本、kind、提交時的 boot id；不含擁有者的資料。#255 ⑦）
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
**第一段（S11，只讀 R）**：`gen` 且驗得過 → valid；`factory`，或沒有 HEAD 而 p5 有 v1.6 紀錄（v1.6 紀錄一律不讀不搬）→ factory-pending（上鎖；第二段照樣看 p6 見證，見證是 claimed / member 就 F5）；沒有 HEAD 也沒有 v1.6 紀錄 → F5 missing；n > 1 → F5 太新；其他 → F5。factory-pending、F1、F5 的存取面相同（全關）。

**第二段（S89 helper，p6 已掛）**：只在 factory-pending 時執行；**#255 ⑦ 修訂（`255-owner-reset.md` §3.4、§3.5）**：不再讀 p6 的 `prov-state`（「F5 出廠不可信」拿掉）。順序是：batdata-mount 判定 p6 修不了 → F5（先於收尾中）；`reset-progress` 存在（收尾中）或 p6 沒掛 → 維持 pending；其餘 → F1。第二段定案前，helper 拒絕認領。

## 6. converge（S11）與服務閘門
- 新 init `batconverge`（S11，早於 rpcd、dropbear、network）。移除 `batman-prov-lock`、`halow-keyguard`（規則併入）。converge 開機時不 start 服務。
- **閘門**（rom 的 `batman_gate`，放在 rc.common 的 `rc_procd` 與 `reload`：init 自己寫 `boot()` 的也要經過，例如 dockerd；procd 拿到服務之後 `rc_procd` 再問一次，這時拒絕就 kill 剛設的 instance，擋住判定在兩次之間改變的競態）讀 RUNDIR 的 `converged` 與 `verdict`：

| 服務 | F1 / pending | F5 | valid |
|---|---|---|---|
| dropbear | 不起（bench rom 只收 lab 公鑰） | 同左 | 起 |
| rpcd、tailscale | 不起 | 不起 | 起 |
| uhttpd、ttyd（#439，2026-12-03：節點不跑網頁伺服器，見 `439-web-services.md`） | 不起 | 不起 | 不起 |
| openmanetd | 起（精靈關；它的位址保留自 #554 起一律延後，位址改由我們的程式在認領時決定，#463） | 不起 | 起 |
| dockerd、firstload、guardian | 不起 | 不起 | 起 |
| network、wpad、mesh11sd、provd | 不閘；無線由 §6.1 的無線閘門管 | 同左 | 同左 |

- 無線一律由承載鍵控制（非 valid / 非 member → `disabled=1`、移除秘密），因為 autocommit 需要這些服務在跑、wpad 是 AP 與 mesh 共用。
- 新 overlay 那次開機 guardian 只在 S10 被啟動一次（閘門一定拒絕），S89 helper 補啟動沒有 latch 的 guardian。
- 套用只在開機（S11）做一次；運作中不 re-converge、不重試（§6.1）。 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 擁有者的「開／改」提交之後，helper 的套用者把同一個交易（stage 1 → 承載鍵 → 讀回 → 封印）在執行中再跑一次；任何失敗都不重試、不放寬，退回「重開 → S11」。
- 上鎖（非 valid）逐項盡力：root 欄位先寫；某個 uci 設定檔或某個檔寫不了（uci 讀到解析錯誤也算，只有 `Entry not found` 是不存在），不影響其他項，錯誤仍回報（→ `f5 internal`）。上鎖移除 mesh / AP 介面所有可放秘密的選項（`key`、`sae_password`、`key1`–`key4`）；介面的 radio 解析不出來時介面本身 `disabled=1`。sta（上行 Wi-Fi）不是承載鍵：它是現場網路的設定，不是節點的門；恢復原廠清 overlay 時一併清掉。#255 映像上 sta 也不能在運作中改（§6.1），改 sta 的動詞在 SL-3。valid 的套用是全有全無（失敗就上鎖）。 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 執行中交易失敗時只鎖存取檔（root 欄、authorized_keys）、不下任何 `uci commit`、封印不在；完整的上鎖由隨後重開的 S11 做。
- 第二段改判定之後：只讓每個受閘服務照閘門 start / stop；無線不動（pending / F1 / F5 的承載鍵相同）。 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 執行中交易公布判定之後，服務同樣只照閘門 start／stop；無線由交易自己寫並重新封印。
- 依判定行動的讀者（node 的狀態變更、S89、OTA 閘門）讀「已定案」：verdict → 這次開機的 `converged` → 再讀 verdict 一致；否則當 `f5 not-converged`（S89 視同沒收斂，重試）。
- **承載鍵**：存取類（shadow root 行、authorized_keys、dropbear 密碼登入、openmanetd 的 auth / terminal / setup 鍵、rpcd login）；無線類；延續類（IP、hostname、主機金鑰）；rom 常數（`ttylogin=1`、`login.sh`、shadow `root:!`）。走 uci API 加鎖；非 uci 檔相同不寫、不同 tmp → fsync → rename。tmp 寫好、rename 之前被切斷，會留下 `.ck-*` 暫存檔：S11 開機那次收斂在寫承載鍵之前清掉 `etc`、`etc/dropbear`、`etc/openmanetd` 裡的 `.ck-*`（一般檔與符號連結本身；目錄與其他名字不動），只有 S11 清——那時 helper（S89）還沒起，沒有別的寫入者在 `put` 裡（#255 ②，2026-12-17）。
- **秘密檔權限**：converge 每次開機強制 wireless、shadow、authorized_keys、主機金鑰、openmanetd 設定、tailscale 狀態檔（tailnet 身分）為 root 0600；執行期 `/var/run` 的 hostapd / wpa_supplicant 設定檔改 `root:network 0640`。
- **延續類**：主機金鑰 R 為準；IP 類 overlay 是開機預設值才用 R 蓋，openmanetd 保留過的值保留並提交〔2026-12-17 註：#554 起 openmanetd 的位址保留一律延後，位址改由我們的程式在認領時決定（#463）；這一句是 #554 之前的做法〕；認領提交時一併帶上（主機金鑰在認領時由 helper 產生）。**S8 修訂（2026-12-02，`255-s8-carried.md` §9）**：用 R 蓋的是位址保留的完整結果，分兩步；R 的值不合條件時當作沒有；認領提交只帶主機金鑰，延續類由認領後的延續類提交帶；換到舊槽後以正在跑的 overlay 為準。
- dpp-handler：#255 映像不啟動（reset 鍵短按不再觸發 dpp）。

### 6.1 無線與 uci：開機套用、確認前不開、運作中只准關（SL-2 修訂，2026-12-01）
**業界做法**（審查規則第 0 項）：開機時套用一次（Ignition / Fedora CoreOS 的「只在開機套用，要改就重新佈建」）＋預設關（OpenWrt 第一次開機無線關、failsafe）；使用前比對內容（Tripwire、AIDE 一類的完整性檢查）；開 / 改用試用確認（Junos `commit confirmed`、OpenWrt rpcd `uci apply` / `confirm`、A/B 更新的「健康才標記成功」）；撤銷不回滾。不採對 netifd 活狀態持續 reconcile 的做法：運作中多個寫入者同時改 uci、設定檔與 netifd 的狀態兩份真相，是前幾輪審查的共同問題。專利：調查時碰到 US 11,184,404、US 11,310,283（持續掃描並修正設定）；本設計的套用是開機一次性的步驟、閘門只比對不修正。freedom-to-operate 由維護者判斷。

**規則**
- **S11（開機一次）**：converge 讀 R → 判定 → 依最終判定的計畫套用承載鍵 → 讀回確認（再計畫一次為空）→ 通過才寫 RUNDIR `wireless-verified`（`<boot_id> <wireless 設定檔 sha256>`）→ network（S20）起無線時經無線閘門。
  - 讀 uci 依真實的 `uci` 行為：不存在＝rc 1 且 stderr 以 `": Entry not found"` 結尾；其他都是錯誤。暫存檔大小 > 0 → 該 config 失敗（commit 只把暫存截成 0 byte、不刪）。寫用 `uci batch`，回傳碼不當成功依據；commit 前檢查 overlay 空間。
  - 上鎖計畫是白名單：`mode` 不是 `sta` 的介面一律 `disabled=1`、刪除所有秘密選項。valid 計畫的 mesh 固定 `encryption=sae`；R 沒指名的非 sta 介面一律關。
  - 任何 config / 檔案失敗 → 判定 `f5 internal` → 無線改套上鎖計畫並確認。stage 1 逾時或 crash 在 S11 內重來，最多再 2 次。
- **無線閘門**（rom `netifd-wireless.sh` 的 setup 分派；teardown 永遠放行）：`/rom` 或 `/etc` 有 batconverge 才閘；`wireless-verified` 是這次開機、`/tmp/.uci/wireless` 不大於 0 byte、設定檔 sha256 相符 → 放行；否則拒絕，這個 radio 這次開機關著。
- **運作中**：converge 不寫 uci、不重試。判定只會變嚴；第二段（pending → F1 / F5）不動無線。 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 例外只有一個：擁有者的「開／改」觸發的執行中交易。判定的規則改成「跟著 R 的世代走」：只有把內含這個操作的世代套用完、讀回通過，才公布新判定（f1→valid、valid→valid）；其餘時候只會變嚴；失敗不放寬。
- **關 / 上鎖 / 撤銷**（動詞在 SL-3）：寫 `closed` → 刪 `wireless-verified` → `wifi down` → 讀回 → 寫 R。立即、不回滾；R 寫失敗也照樣關、不自動重開。 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 執行中交易進行期間（提交後到公布或失敗，典型數秒，上限＝起跑延遲＋120 s）「關」類回 `EBusy`。
- **開 / 改**（認領、入網、換金鑰、結束靜默、改 cfg，SL-3）：新的一份以試用寫進 R、保留舊的一份 → 重開 → S11 套用 → 健康才確認，未確認回到舊的一份；撤銷類永不退回。 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 提交時就把重開上膛（保險）→ 執行中套用 → 回報 → 解除；任何一步不過就走這一行原本的「重開 → S11 套用」。
- **執行期的無線寫入者在源頭擋掉**（#255 映像）：openmanetd 寫入 wireless 的 RPC 與自動寫入回 `FailedPrecondition`；rpcd ACL 不給 wireless write；v1 無線動詞回 `EState`、開機不回放 v1 無線交易；dpp 短按、`rc.button/rfkill`、`rc.button/wps` 移除；`99-batman-chanfix` 停用，改修 `99_morse_radio_defaults`（它無條件把頻道寫成 42、國碼 US，排在還原 p5 設定之後；改成只在值不存在時寫）。rootfs lint 列出所有寫 wireless 的檔，每個要有處置。
- **恢復**：joinwatch 自動重開帳本（每 5 次開機最多一次）加條款：valid 節點沒有 `wireless-verified` 或雜湊不符、沒有 `closed`；`f5 internal`。meshled 加「無線被拒 / f5 internal」樣式。現場恢復：reset 長按 ≥ 5 秒重開。

**依據**：uci cli.c / delta.c / libuci.c；netifd wireless.c、config.c、netifd-wireless.sh；47ee 實測（一般開機 3 次 wireless 不被寫；新 overlay 第一次開機最後一次寫早於 netifd 起 radio）。⚠️ 待 build 43 驗：morse 真的起來之後有無 wireless 寫入；修補後驅動是否另行寫回頻道（若有，重開本節）。

## 7. 提交（只有 helper 寫 R）
拿 `helper.flock` → 讀寫掛載 p5 → 清 `.stage`、`HEAD.tmp`、保留集合以外的 `gen-*`（HEAD 是 gen 時也清殘留的 `reset-progress`）→ 寫 `.stage/gen-n`（每檔 tmp → fsync → rename，MANIFEST 最後）→ rename 成 `gen-n` → 寫 `HEAD.tmp` → **rename 成 `HEAD`（唯一提交點）** → 回收 → umount → helper 更新 p6 `prov-state` → 排定重開（開 / 改照 §6.1 的試用確認規則，SL-3）。試用槽不提交。

**OTA 閘門**（`batman-slot node_checks`）：保留開錯槽、試用中；刪 `.seeded` 與 `p5_freshness_gate`；改看 `verdict = valid` 且沒有 `wtxn`。

## 8. 恢復原廠（T8）與轉讓
**#255 ⑦ 做的是最小版（`255-owner-reset.md`，以那份為準）：節點只忘記擁有者，不是清除。**下面兩點改成：
- `reset` 動詞（helper 自查：已提交槽、不是 member、沒有靜默、沒有更新待套用或變更等重開、擁有者簽章 + 一次性 nonce；不綁 HEAD）→ 寫 `reset-progress` → HEAD rename 成 `factory N`（提交點）→ `batman-slot reboot committed`。提交到重開之間，會改狀態的動詞一律被拒。
- 收尾（下一次開機，helper；試用槽上不做；每一步可以重做）：回收 p5 的全部世代與提交留下的暫存檔 → p6 `log/`、`crash/` 的內容與網路標記（不跟符號連結、不跨掛載點）→ 刪 `reset-progress` → F1。**不清 overlay、不動另一槽、不動承租資料**；完整清除（原本這一點寫的那些）排在 #256（v3.0）。
- **邏輯重置**：被刪的資料可能被救援工具救回；曾給過別人 root 的節點，T8 也不能恢復信任。app 的轉讓檢查清單：管理員換 mesh 密碼、隊伍撤銷 TAK 憑證、提醒換重複使用的密碼、當面交 QR；**轉讓給不信任的人請換一張新卡**。

## 9. 擁有權
| 資源 | 寫入者 | 讀者 |
|---|---|---|
| R（`/v2/*`） | helper | helper；另外 95-batman-storage 在槽的第一次開機唯讀看 `/v2/HEAD` 第 2 行（只決定 Pi 3 卡要不要擴充 p6，SL-4 §4.3） |
| RUNDIR `verdict`、`converged`、工作副本 | helper | 閘門、batman-slot、autocommit、halow-status |
| RUNDIR `batman-storage.crit` | batdata-mount（95 與它產生的 init，經 `/usr/lib/batman/p6.sh`；每次開機重判，SL-4：`255-sl4-p6-crit.md`） | helper、autocommit、halow-status、meshled |
| 承載鍵 | converge（S11）；執行期的無線寫入者與處置見 §6.1 | 系統服務、無線閘門 |
| p6 `state/prov-state` 第 3 欄（last_known_state，第二段判定的旁證） | #255 ⑦ 起沒有人寫（`SetLastKnown` 已移除） | #255 ⑦ 起沒有人讀（第二段不再讀見證） |
| p6 `state/prov-state` 其他欄 | 99zz（S10）與 helper 的對帳：第 3 欄照抄，沒有格式正確的行就不寫 | autocommit |
| p6 清除 | helper | — |
| p1 BAD、autoboot | batman-slot | 韌體 |

## 10. v1.6 轉換（拿掉）
使用者 2026-12-01：v3.0 之前不 release、不真佈署，沒有 v1.6 節點要帶過來。p5 只有 v1.6 紀錄 → factory-pending（§5）；bench 節點走遠端升級：在 v1.6 槽上備份 p5 與 p6 `state/prov-state`，清掉 p6 的見證（#255 ⑦ 之前的映像：否則第二段判 F5 出廠不可信；⑦ 起第二段不讀它）→ OTA 試用 → lab 金鑰 ssh → bench owner 遠端認領 → 健康才提交，否則自動退回。

## 11. F5 與換槽、防降版
- 讀取錯誤類、太新 → `batman-slot tryboot-other`（新子命令，只試一次2026-12-18 起由 `boot-tidy` 在同一次拿鎖內做，autocommit 不再另外呼叫 `tryboot-other`；`405-tidy-lock-design-v5.md` §4.1）；內部錯誤 → 不換槽；S11 內對暫時性原因有上限地重來，仍失敗由 joinwatch 自動重開帳本處理（§6.1）；出廠不可信、p6 壞、身分不符 → 不換槽。F5 不接受推送。
- 防降版：已出貨的 `release.Decide` 為基準；rom 加 `release-min-version`（單調，缺了不准 build）；`tryboot-other`、`rollback` 檢查目標槽；**執行中的槽已提交**時，每次開機把低於下限的另一槽標 BAD。
- T8、安全版之後到下一次 OTA 之前是單槽節點。

## 12. 安全
- **擋得住**：自然故障、遠端與網路上的人、本機非特權程式（含 provd）、從未有過 root 的被移除者。
- **擋不住（S-A）**：拿得到卡或有 root 的人；曾經拿過 root 的人可留持久後門，只有換卡能恢復信任（v2.3 處理）。
- 新增攻擊面：root 通道（0600、固定訊息集合）、`reset` 動詞、batman-slot 新子命令、helper 對 p6 的特權刪除（lstat、不跟隨 symlink、不跨掛載點）。
- 一律 fail-closed；放寬只有 F1 起 openmanetd。無線由 §6.1 的閘門把關：S11 確認前不放行、運作中內容被改就拒絕。
- §6.1 的源頭拒絕（openmanetd、LuCI ACL、v1 動詞）是防呆，不是安全邊界：LuCI 登入等於 root，屬 S-A。
- 程序參數與 `/proc` 可能看到金鑰的處理：細節由維護者保管（私有 repo），修正出貨後公開。

## 13. 測項（進 daily-validation；每項有負向對照）
N3 讀取單元、N4 上鎖、N5 漂移蓋回、N6 斷電迴圈（真 p5）、N7 T8（已認領節點、每步斷電、開錯槽）、N9 F5 處理、N10 只清 overlay、N11 關電台、N12 socket allowlist、N13 wtxn 斷電、N14 開機不寫 p5、N15 uid 471 黑箱搜尋秘密、N16 reset 自查、N17 安裝閘門與 R 格式版本、N18 新卡第一次開機、N19 helper respawn、N20 p6 不掛、N21 旁證、N22 converge 不寫 overlay、N23 版本下限、N24 `.stage` 不擋 OTA、N25 TF、N26 rollback、N27 p6 不格式化、N28 S11 套用失敗（上鎖計畫、無線不放行、自動重開）、N29 OTS 不額外重開、N30 特權刪除、N31 延續類（量產 rom）、N32 無線承載鍵、N33 OTA 閘門表、N40 無線閘門（雜湊不符、暫存 > 0 byte、`closed` 後 respawn 不起）、N41 源頭拒絕（`UpdateRadioSettings`、ACL、v1 動詞）、N42 新 overlay 第一次開機的頻道（p5 頻道 ≠ 42）、N43 真 uci 契約。攻擊重現類的測項在修正出貨後才公開。

## 14. 凍結時留給實作的修正（逐項先查證、附測試）
- 主機金鑰：認領提交時由 helper 產生並寫進 R（N31，量產 rom）。
- ~~`reset-progress` 格式帶 prov-state 雜湊，TF 也記；缺或壞 → fail-closed。~~ #255 ⑦：格式是三行文字，不帶雜湊；只看它在不在，讀不到當成在；TF 不做（`255-owner-reset.md` §11）。
- `batman-storage.crit` 也涵蓋「未知檔案系統、這次不掛」的情況。
- 換到舊槽後的延續值處理；跨 R 格式的 rollback 限制（rom `r-format-max`）。
- `morse.sh` 也會產生含密碼的 AP 設定檔（不只 `hostapd.sh`）；改 umask 027。
- OTA 閘門表補列不變的項目；harness 的 L44 流程先改。
- `batman-config-save` 仍會寫 p5（`--seed --reformat` 甚至 mkfs）：PR 3 改成只經 helper；在那之前重試的唯讀掛載可能撞上 EBUSY（→ f5 unreadable，不重試），R 被 mkfs 掉會落到 factory-pending（security 複審 #455 A m4）。
- PR 2 單獨時，F1 認領走 v1 流程、寫第 3 欄 `claimed`，下次開機第二段判 F5 出廠不可信；PR 3 讓 F1 認領提交到 R（HEAD 變成 gen，不再跑第二段）。SL-2 到 SL-4 一起 merge。
- 上鎖節點上留著的 v1 `.txn`：不回放、不刪，OTA 閘門因它擋住（`--check` rc 5）；PR 3 把 wtxn 搬進 R 時一併處理。
- SL-2 修訂（2026-12-01）的實作清單：`v20` 私有紀錄的 r9 / r10 處置表（每項附測試），公開部分見 §6.1 與追溯表。
- 其他見 PR 清單。

## 15. PR 順序
1. harness PR（#290）；2. 讀取、兩段判定、converge、承載鍵、rom 上鎖、閘門、秘密檔權限；3. 提交、wtxn、root 通道、寫入者改道、延續類；4. p6 權限與 crit 契約；5. ~~v1.6 轉換~~（拿掉）；6. `reset`、TF、p6 清除、app 轉讓畫面；7. 換槽、版本下限、OTA 閘門；8. 全套驗證。
