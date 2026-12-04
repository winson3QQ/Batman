# 審查 B（安全）第二輪 — chip-backend-design-v2.md

日期：2026-12-04。審查者：獨立審查 B（重點：安全）。唯讀，沒有碰節點、沒有改 repo。
對象：`v20/state-layout/chip-backend-design-v2.md` 整份（不只改動）與 `chip-backend-states-v2.svg`。原始碼對到 WSL `~/Batman` main `c7fa660a`。路徑以 `feed/batman-prov/src/` 為根，另標者除外。

**結論：APPROVE-WITH-CHANGES。** BLOCKER 0、MAJOR 1（design，安全）、MINOR 8。
第一輪的三個 MAJOR：MAJOR-1 已解決（留一個 implementation detail）、MAJOR-2 已解決（留兩個 MINOR）、MAJOR-3 **部分解決**——答案的方向對，但照文字做出來擋不住它要擋的映像（下面 MAJOR-1）。這一項改一句話加一個測試前提就能關，不動結構；這是最後一輪，是否以引用核對代替再審由 owner 決定。

標記：✅ 我對過原始碼；⚠️ 沒有驗證（要節點）。

---

## 1. 第一輪 MAJOR 的處理結果

| 第一輪 | 結果 | 證據 |
|---|---|---|
| MAJOR-1 `identity-lost` 沒有自動出口 | **已解決**（結構）。留 MINOR-1 | v2 §3.2 把 S11 預算放到 10 次、約 10 秒，並在 `reboot_helps` 加 `f5 identity-lost`；A8 改正；§5 補了 S-chip、S-joinwatch。✅ 上限成立：`feed/batman-provision/files/usr/bin/joinwatch:227-235`（`UNJOINED_MAX`、`GAP_BOOTS`、batdata 沒掛就不重開——設計標 ⚠️ 的那一段我讀了，成立）。但重開要等多久設計沒有處理，見 MINOR-1 |
| MAJOR-2 狀態表不完整 | **已解決**。留 MINOR-2、MINOR-3 | §3.3 按「R 種類 × 晶片狀態」重排，三個缺的組合都在：(a)(c) 由 helper `SetVerdict(f5 identity)`（✅ `converge/converge.go:541` 允許 `f1`／`factory-pending` → `f5`）；(b) 列為 S5 第二種並有 `se-burn cert` 的修復條件。§7、§14 測試 2 已改對。R 讀不到的分支改成不服務（我第一輪的 MINOR-4）✅ |
| MAJOR-3 降版路徑沒有 R101 的證據 | **部分** | 用版本下限是對的機制，但下限只比 X.Y.Z、而且 repo 裡只有一個下限檔。見 MAJOR-1 |

第一輪 MINOR：`node_id` 是防呆（§3.1、§7、§12 已寫，§13／§14 還有舊句，MINOR-8）；CheckMac 分類（§3.4 已寫，負向測試 10，**解決**）；開機後晶片死掉（§3.4 已決定並寫明，**解決**）；`node_id` 寫入點（§3.1、§6，**解決**）；⑦（留給 ⑦，兩種都走得通，**解決**）；鎖的理由（撤回，改回終生持有，**解決**）；config v7 的三處（§3.5 寫明隨設計改，**解決**）；S5 的措辭（§3.3、§14 照實寫了，**解決**；沒有採納「持續重試」，這是我給的兩個選項之一，可以）。

---

## 2. 發現

### MAJOR-1（design，安全）晶片映像的版本下限照文字做，擋不住「晶片後端之前的映像」：下限只比 X.Y.Z，而且今天只有一個下限檔

**情境**：47ee（晶片節點）跑第一個晶片映像。操作員把上一個 main 的映像（今天 bench 上的 `1.5.14-wsl.42+…`，沒有晶片後端）推上去，或對另一槽做 `batman-slot rollback`（47ee 的另一槽現在就放著較舊的測試映像）。

**證據**：
- ✅ `release/floor.go:18-39` `FloorOK`：只比 release 的 X.Y.Z，「the channel and +meta of ver are ignored」。`batman-slot` 的 `vge` 就是它（`batman-slot:1020-1025` → `--version-ge`，註解 `:942-945`「compares the release X.Y.Z only」）；App 推送的路徑也是它（`node/update.go:317-321` `DecideWithFloor`）。
- 所以 §3.6「設成第一個晶片映像的版本」若第一個晶片映像還是 `1.5.14-wsl.N`，下限就是 `1.5.14`，`1.5.14-wsl.42` **不低於**它，閘門放行。要擋得住，第一個晶片映像必須換一個新的 X.Y.Z，而且所有沒有晶片後端的映像都在它之下。設計沒有寫這一點。
- ✅ 下限檔只有一個：`feed/batman-provision/Makefile:131` 無條件安裝 `files/usr/share/batman/release-min-version`；`scripts/check-min-version.sh:9` 只檢查這一個路徑「只升不降」；`scripts/build-ab-payload.sh:87-89` 也讀它。§3.6 說「檔案映像的下限不動（1.5.0）」= 要有依 `BATMAN_PROV_SE` 分開的第二個值，這是新的建置介面與 CI 規則，設計沒有列（§6 還寫「沒有新的檔案」）。
- 放行之後會怎樣：SL-3 S7 之後的檔案映像不會產生身分（✅ `cmd/batman-provhelper/identity.go:99-102`：有 `node_id`、沒有金鑰組、覆蓋層的身分不等於它 → 報錯），但 `rollback` 不是試用，會直接成為預設槽，節點停在「`valid`、helper 不服務」；更舊、讀不懂 R 的映像會不會自己產生軟體身分仍然沒有人驗過（⚠️，第一輪就是這一點）。R101（`255-threat-model.md:1201`）要的是這條路有定義、有測試。
- 負向測試 8「低於下限的映像 → 拒絕」若拿一個 X.Y.Z 明顯較低的映像來測會通過，卻沒有測到真正會出現的那一個（同 X.Y.Z 的上一版）。

**改法**（不加機制，補三句）：
1. 寫明第一個晶片映像的 release 升一個 X.Y.Z（例如 1.5.15），晶片映像的下限 = 這個值；並寫明「所有沒有晶片後端的映像版本都低於它」是誰保證的。
2. 下限怎麼分兩種映像，二選一並列進 §6／§7：(a) 最簡單——**共用的那一個檔直接升**（v3.0 前不發行、沒有要帶過來的舊節點；代價是檔案節點也不能退回更舊的映像，這是 owner 的決定）；(b) 依 `BATMAN_PROV_SE` 安裝另一個值，同時改 `check-min-version.sh` 與 `build-ab-payload.sh`。
3. 負向測試 8 的對照寫死：被拒絕的是「同一個 X.Y.Z 系列的上一個 main 映像」，App 推送與 `batman-slot rollback` 各一次；先在今天的 main 上錄到它**沒有**被拒（負向對照）。§14 第 8 項的「另一槽沒有被寫」只對 App 推送成立（下限在下載前比）；`rollback`／`tryboot-other` 是對已經在槽裡的映像拒絕啟用，請分開寫。

### MINOR-1（implementation detail）`identity-lost` 的自動重開要等 1 小時，不是設計描述的「再試一次」

- ✅ `joinwatch:130-138` `jw_reboot_after`：只有「沒有判定」與 `f5 internal` 用 `T_SHORT`（60 秒），其他一律 `T_REBOOT`（3600 秒）；`:225` 用它決定何時做重開決定。只在 `reboot_helps` 加一行，結果是晶片 10 秒沒回應 → 節點鎖 1 小時 → 重開一次。設計說 `identity-lost`「和 `f5 internal` 同類」，那 `jw_reboot_after` 也要加同一個值。
- ✅ 次數：`GAP_BOOTS`=5、`UNJOINED_MAX`=3（`:20, 37, 230-233`）的效果是每 5 次開機最多一次自動重開；§5 寫「自己重開幾次」不精確，是一次。
- 屬於 implementation detail（一個條件）。抓它的測試：`se-fail-s11` 那一項量「開機到 `join.log` 的 AUTOREBOOT 行」的秒數並設上限；沒有這個上限，每日驗證會等一小時才發現。進 PR 2 的檢查表。
- 試用槽上的重開走 `batman-slot reboot committed`（`:248`）= 提早退回，不是多一次重試，方向正確；請在 §9「OTA 試用 × 晶片故障」寫一句。

### MINOR-2（design，擁有權）判定現在有兩個執行期寫者，`SetVerdict` 沒有互斥

- ✅ `converge.SetVerdict`（`converge/converge.go:533-558`）是「讀目前判定 → 檢查方向 → 刪 `converged` → 寫 `verdict` → 寫 `converged`」，沒有鎖。到今天只有 S89 的第二段一個呼叫者（`cmd/batman-provhelper/s89.go:102`，goroutine `runS89`，✅ `main.go:304` 在 `ensureIdentity` 之前就起）。v2 加了第二個呼叫者（helper 在未認領不符時），兩者在 daemon 啟動後的同一瞬間跑。
- 交錯：兩邊都讀到 `factory-pending` → helper 寫 `f5 identity` → 第二段寫 `f1` 蓋掉。結果是 `f1`、helper 不服務——仍然關閉（不能認領），但 F5 的顯示與「永不提交」（§3.6 第二列靠的就是這個 `f5`）會不見；晶片映像裝到未認領檔案節點的試用就少了 S11 這一道，只剩 `provd-stable`。
- 改法（不加機制）：兩個呼叫放在同一個互斥下，或讓 helper 的結果經第二段的同一個 goroutine 寫。另請寫明：判定已經是 `f5`（bypass、`p6-broken`…）時 helper 不改它的原因碼。測試：Go 併發測試（兩個呼叫者，最後一定是 `f5`）。

### MINOR-3（design，介面）已認領節點用 `se-burn cert` 修憑證：App 釘的是 DER，重簽的憑證過不了

- §3.5 自己引了 v5 P7「App 釘的是憑證的 DER」。ECDSA 簽章每次不同，`se-sign` 重簽出來的 DER 和原來的不一樣 → 節點開始服務、但原擁有者的 App 不認這台。這時恢復出廠也送不進來，出口變成重燒卡重新認領——和 v1 一樣，只是多繞一圈。
- 改法：寫明修復要寫回**燒錄紀錄裡原來那一份 DER**（晶片設定 §5 的燒錄紀錄要保存它；⚠️ 我沒有確認紀錄欄位裡有沒有憑證本體，`255-608b-config.md:138` 列的是序號、節點 id、公鑰、秘密、狀態），沒有原檔時的結果照實寫成「重燒卡、重新認領」。測試：假晶片上寫回同一份 DER → 服務且 `info.cert` 與原來逐位元組相同。
- 安全面沒有新增：節點不驗開發根簽章，能跑 `se-burn` 的本來就是 root，root 可以直接寫槽 8（B7）。

### MINOR-4（design，介面）`se-burn` 怎麼知道「R 是新卡／未認領／已認領」沒有寫

- v1 讓 `se-burn` 拿 `helper.flock`；v2 拿掉了，條件表卻要看 R 的種類。讀 `RUNDIR` 的判定（不掛 p5）還是自己掛 p5（那它是 p5 的另一個掛載者，要在 `helper.flock` 下）？S1 的 daemon 在 60 秒重試期間會持 `helper.flock` 並掛 p5。請在 §7 加一列。建議用判定檔（`f1`／`factory-pending` = 未認領，`valid` = 已認領，其餘拒絕），不必掛載。
- 「S0–S3：R 是新卡或未認領」允許在一張**已有別人 `node_id`** 的未認領卡上燒空白晶片，燒完就是 `f5 identity`、要重燒卡。不是安全問題；請二選一：有 `node_id` 時拒絕，或照實寫這個結果。
- 終生持鎖之後 `se-burn status`（唯讀，也要鎖）在服務中的節點上讀不到；`se-sign begin` 第一步就是它。寫一句即可。

### MINOR-5（design，安全）`se-fail-s11`：缺「非白箱映像上不被理會」的負向測試與三個條件

- 能不能在非測試映像上存在或被理會：檔案本身誰都放得上去（覆蓋層，root 或拿到卡的人）；會不會被理會只取決於程式有沒有編進去。既有的接縫是這樣做的：✅ `seam/seam_release.go:14-17`（release 建置是空函式）、`seam/seam_provtest.go:138-163`（目錄與檔案的擁有者、權限、`O_NOFOLLOW` 檢查，不可信的目錄連刪都不刪）；白箱映像另有 `batman-slot` 的 `wbox_gate_target`（`batman-slot:909-921`）永不成為預設槽。照同一個模式做就成立，但設計沒有寫這些條件。
- 請補：(1) 只在 `prov_test` **且** `prov_se` 的建置裡有這段程式，`lint-wbox.sh`／出貨閘門的字串檢查加上這個路徑；(2) 沿用 `seam` 的目錄與檔案檢查；(3) **先刪成功才注入**，刪不掉就不注入（否則唯讀的覆蓋層上每次開機都 `identity-lost`；雖然 joinwatch 有上限）；(4) 負向測試：同一個檔案放在非白箱的晶片映像上 → 判定 `valid`、檔案原封不動。
- 這個檔由 `--stage1` 子程序刪，是 stage 1「不寫任何東西」（`rstore/rstore.go:2-3`）的一個例外，只在白箱建置，寫一句。

### MINOR-6（design，失效模式）「檔案映像 → 晶片節點只有 `provd-stable` 一道」：可以接受，補一個事實

- 我同意不加第二道。理由要寫全：即使 provd 被停用而被提交，S7 之後的檔案 helper 也不會產生軟體身分（✅ `identity.go:99-102`），所以 R101 的核心（不退回軟體身分）不靠 `provd-stable`；`provd-stable` 擋的是「被提交在一個管不到的映像上」。這比設計現在寫的更強，也是這一道可以單獨存在的原因。
- 這個結論只對「S7 之後的檔案映像」成立；更舊的映像靠 MAJOR-1 的下限。兩者的分界就是 MAJOR-1 要寫明的那個 X.Y.Z。

### MINOR-7（implementation detail）自動重開能不能被拿來造成重開迴圈或多拿一次重試

- 誰能造成 `identity-lost`：拿到卡的人（把卡插到沒有晶片的板子）、在匯流排上接線的人、root。遠端、provd、非特權程序都不能（`liveID` 只讀晶片，§14）。
- 迴圈：受 `GAP_BOOTS`／`UNJOINED_MAX` 限制，計數在 p6 的 `join.log`；刪掉它可以重置計數，但那需要卡或 root，這些人本來就能直接斷電。沒有新的能力。
- 多一次重試：重開只是重做 S11，沒有任何「猜」的成分。唯一要確認的是每小時的認領失敗計數**不因重開歸零**而變成可用的重試來源——`f5` 下認領本來就被拒，而 32 位元組的秘密也猜不完，所以沒有實際影響；請在負向測試 10 註明計數存在哪裡（⚠️ 我沒有去讀）。
- 檔案映像共用這一行：✅ `rstore/rstore.go:209-219` 先自己讀 `node_id`（讀錯是 `unreadable`），再呼叫 `liveID`，所以檔案節點幾乎到不了 `identity-lost`。同意沒有壞處。

### MINOR-8（implementation detail／紀錄）文件裡還留著 v1 的句子

1. §13「新元素：晶片鎖」D 欄還是「2 秒逾時…S11 重試 3 次」；§10「正常停止：晶片鎖每次用完就放」。v2 是終生持有、不阻塞、10 次。
2. §7 `liveID` 列仍寫「猜一個 id 等於讓複製的卡通過」，§14 仍把「這張卡的 R 屬於這顆晶片」列為資產，§13 B8 的 S 欄仍說「R 的其他內容仍受擁有者簽章保護」——和 §3.1 新寫的「防呆、不是防複製；p5 是明文」不一致。以 §3.1 為準改掉。
3. §9「無線電靜默、維護模式 × 晶片：不相干」在 S5 不成立（§3.3 自己寫了指令送不進來）；§9 最後一列「見 §3.6 第二列」現在是第三列。
4. §16「沒有採納：無」——S5 讀不到時沒有改成持續重試，是照實寫的那個選項；寫明即可。
5. 節點狀態圖（S-chip、S-joinwatch 兩列）要在設計凍結時一起改，請在 §15 列為待辦並指明是哪一份（v4.5）。
6. §3.3 第 10 列只列了「憑證不合」；「id 相同但設定區／鎖定位元不符」歸到哪一格請補一個字（同一格即可）。

---

## 3. 指定要攻擊的新部分，逐點回答

| 項目 | 結論 |
|---|---|
| `f5 identity-lost` 的自動重開 | 不能被遠端或非特權者觸發；有上限（每 5 次開機一次，連續 3 次沒加入就停）✅。問題在延遲 1 小時（MINOR-1） |
| helper 把 `f1` 改成 `f5 identity` | 方向允許 ✅、只會更嚴、不放行任何東西；`f5` 與 `f1` 的 carried keys 相同（✅ `converge.go:529-532` 註解），openmanetd 會被停。沒有人能用它得到更寬的狀態。與第二段有寫入競爭（MINOR-2） |
| 「`node_id` 是防呆，不是防複製」 | 說法正確，也和 B8 一致。防複製確實靠金鑰不在卡上＋App 驗憑證與當場簽章。mesh 那一側（卡上的明文金鑰）仍是既有殘餘，§12 已寫。舊句子沒清乾淨（MINOR-8） |
| 版本下限當 R101 的答案 | 機制對，照文字做擋不住同 X.Y.Z 的舊映像，而且需要第二個下限值（MAJOR-1） |
| 檔案映像只有 `provd-stable` 一道 | 可以接受（MINOR-6） |
| `se-burn` 的把關表 | 已認領＋憑證合格 → 拒絕 ✅；已認領＋憑證壞 → 可寫，但要寫回原 DER 才真的修好（MINOR-3）；未認領 → 可換，id 不變，App 還沒有釘選，安全。能跑它的都是 root，沒有提權。R 的種類從哪裡讀沒寫（MINOR-4） |
| CheckMac 的錯誤分類 | `0x01` 計數、其餘不計數也不放行 ✅。暫時失敗不透露比對結果，攻擊者得不到東西。負向測試 10 涵蓋兩個方向 |
| `se-fail-s11` | 非測試映像上檔案可以存在、不會被理會——前提是照 `seam` 的 build tag 模式做，設計要寫明並加負向測試（MINOR-5） |

## 4. STRIDE（只列和第一輪不同的格）

| 邊界／流程 | 變化 |
|---|---|
| B7（D） | 一次暫時失敗不再等人；上限成立。延遲 1 小時（MINOR-1） |
| B8（T） | 未認領卡改 `node_id` 現在是 `f5 identity`、看得出來；寫入競爭可能讓它回到靜默的 `f1`（MINOR-2） |
| B9（T） | `se-burn` 的把關重寫；R 的讀法未定（MINOR-4）；修憑證的 DER（MINOR-3） |
| OTA（E） | 舊映像帶軟體身分被啟用：下限的粒度與檔案（MAJOR-1） |
| 新元素 `se-fail-s11`（T、D） | 只在白箱；條件與負向測試待補（MINOR-5） |
| 新元素：判定的第二個執行期寫者（T） | MINOR-2 |

## 5. R-n 涵蓋

| R-n | v2 | 說明 |
|---|---|---|
| R101 | **部分 → 幾乎完整** | 不在／沒回應／暫時失敗／空白／換晶片／開機後死掉都有定義與測試；缺的只剩降版那一條的實際擋得住（MAJOR-1） |
| R102 | 維持 | 負向測試 1；`batpower` 不碰 0x60 仍 ⚠️（A6，E0b） |
| R5 | 維持並改善 | CheckMac 分類已定 |
| R84、R2、R3 | 維持 | — |
| §10 殘餘（T-SE14） | 第一輪我標「變差」，v2 回到不變 | 待 MINOR-1 的時間上限進測試 |

## 6. 沒有驗證的

A4（I2C 時序，一台一次）、A6、S1 時 provd 不廣播、認領失敗計數存在哪裡、燒錄紀錄有沒有保存憑證 DER、讀不懂 R 的舊映像在晶片節點上的行為。A13 我讀了：App 推送在下載前比下限（`node/update.go:317-321`），`rollback`／`tryboot-other`／`boot-tidy`／commit 各自比（`batman-slot:932, 1038, 1058-1061, 1091-1093`），用的是同一個 `/rom` 檔 ✅。

## 7. 判定

**APPROVE-WITH-CHANGES。** 開著的 design MAJOR：1（MAJOR-1，版本下限）。它的修正是三句話與一個測試前提，不改結構、不加機制。MINOR 8 項：design 5（MINOR-2、3、4、5、6），implementation detail 3（MINOR-1、7、8）；implementation detail 各自帶著抓它的測試，可以進 PR 2 的檢查表。這是兩輪上限的最後一輪：MAJOR-1 改完後要不要再審，或以引用核對關閉，由 owner 決定。
