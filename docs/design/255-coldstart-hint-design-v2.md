# #255：App 冷啟動時等廣播解析器，再試不認得的位址 — 設計 v2（凍結 2026-12-16）

**第 2 輪：A、B 都 APPROVE-WITH-CHANGES，沒有 design BLOCKER／MAJOR（`255-reviews/coldstart-v2-A.md`、`-B.md`）；文件類 MINOR 已在本版改好（每次裝好都重算、`n == 1`、首次執行、階梯圖、`_hintTimer`、T6 的限制），其餘實作細節列在 §16 的測試。凍結。**

**v2 改了什麼（第 1 輪：A REJECT 1/2/5、B REJECT 1/1/5，審查檔 `255-reviews/coldstart-v1-A.md`、`-B.md`）**
- B1（兩位都提）：解除等待時，**先用新解析器重算已掃到位址的提示，再 `_pump`**。NodeLink 為這一輪每個掃到的位址保留最後一份 Manufacturer Data（公開廣播資料，記憶體），裝好解析器時重新餵給 `core.onScan`。
- M1：上限不再固定 2 s：等到**第一次建置結束（成功或失敗）**，上限 = `600 ms + 300 ms × 紀錄數`、最多 8 s（每筆約 250 ms，兩筆 502 ms 實測；300 ms 留餘裕）；取捨寫在 §13。
- M2：這是修改 #329 計畫的 R-A6／R-A3，列出每個讀者（§4）；等待只放在 `next()`，不進 `_candidates`，所以 `tick` 的 pending 與 `_conclude` 不變；`LoginFor`（頁面流程自己的登入）不擋。
- MINOR：§1 算式；「第一次建置」的定義（第一次建置結束前）；NodeLink 是單例、背景不 dispose；計時器屬 NodeLink；既有性質測試不改、另加 500 ms 變體；STRIDE D 格。

- 需求：winson3QQ/Batman#255 清單項「冷啟動時 App 先猜廣播者再登入：10 次猜錯 5 次（被拒登入，無安全問題），兩台全顯示從約 5 s 拉長到約 10 s；節點越多代價越大」。擁有者 2026-12-16：「照做」（#255 第 5 批）。
- 上層：#255、#75。相關：#329 輪換識別碼（`329-rotating-id-plan.md` v6.1，`NodeLink._rebuildResolver`、排程器的「像 Y」）。
- 一句話：App 啟動後第一次建廣播解析器（廣播 → 是哪一台節點）的這段時間（兩筆紀錄實測 502 ms），排程器**暫不試「不認得的位址」**，最多等 `600 ms + 300 ms × 紀錄數`（上限 8 s）；建好時先用新解析器重算已掃到位址的提示，再照舊排程。認得的位址（「是 Y」）和「像 Y」照舊立刻試。

## 1. 現況與原因（證據）

- `coldread-wrong-node-1215.txt`（2026-12-15，S20、兩台 `2.0.2-wsl.21`）：`17:21:55.091 adv resolver 1: 2 of 2 record(s) opened, 502 ms`；第一次嘗試 `…D0×…5b63` 在 `56.385` 有結果，結果在連線開始後 1615 ms（含連線 672 ms）⇒ 約 `54.770` 開始，**比解析器建好早約 300 ms**；十輪紀錄（`coldread-1215.txt`）每輪第一次嘗試都在啟動後約 0.3 s、全部早於解析器；猜對的 5 輪只是掃描順序剛好對；`…D0` 其實是 a1e1，被拒（`undecryptable`）。解析器建好後 `0.6 …26 like …5b63`，下一次就試對。
- 原因（✅ 原始碼）：`NodeLink._rebuildResolver` 刻意不等（`app/lib/src/nodelink/node_link.dart:150-178`，「Null = no hints」）；`_resolve == null` 時每個 hint 都是 null（`node_link.dart:188-196`）；排程器在節點沒有「是 Y」紀錄時，立刻把不認得的位址放進候選（`app/lib/src/nodelink/core.dart:478-490`：`if (!lookOk && isY.containsValue(id)) return like;` 只在有「是 Y」時才擋）。
- 代價：每次猜錯 ≈ 一次被拒登入（約 1.5–2 s）＋ gap；兩台時全顯示 5 s → 10 s（10 次 5 次）。

## 2. Prior art

| 做法 | 來源 | 和我們的關係 |
|---|---|---|
| Bluetooth Core 的可解析私密位址（RPA）：掃描端先用已知 IRK 解析廣播位址，解析出是哪一台**之後**才連 | Bluetooth Core Spec v5.4 Vol 3 Part C §10.8.2.3 / Vol 6 Part B §1.3.2.3（https://www.bluetooth.com/specifications/specs/core-specification-5-4/） | 我們的輪換識別碼是同一個模型（#329）；本設計補上「解析器還沒準備好時不要盲連」 |
| Android `BluetoothLeScanner` 的過濾掃描：只回報符合條件的廣播，應用層再連 | https://developer.android.com/reference/android/bluetooth/le/ScanFilter | 同上：先辨認再連 |
| 我們自己的「是 Y」30 s 等待窗（有記憶時先等它出現，`core.dart:488`） | 既有，#329 round-12 | 同一個模式套到「解析器還沒好」 |

結論：照 RPA「先解析、再連」的模型，用既有的候選規則加一個有上限的條件。專利：調查中沒有遇到；這是 BLE 規格本身的作法。

### 現成平台對照

| 平台 | 提供什麼 | 能不能直接用 |
|---|---|---|
| Bluetooth RPA（https://www.bluetooth.com/specifications/specs/core-specification-5-4/） | 控制器層解析位址 | 不行：我們的識別碼在 Manufacturer Data（#329 的設計理由：節點的 BlueZ 不能設 IRK 輪換週期），解析在 App 層 |
| Android ScanFilter（https://developer.android.com/reference/android/bluetooth/le/ScanFilter） | 依資料過濾 | 已用 UUID 過濾；誰是誰仍要我們的解析器 |

結論：照 RPA 的模型（先解析、再連），沿用自己的解析器，只改排程器的時機。擁有者決定 2026-12-16：照做（#255 第 5 批，做這一項）；做法由作者定，交審查。

## 3. 擁有權

| 資源 | 唯一的寫者 | 讀者 |
|---|---|---|
| `NodeLinkCore.hintsPending`（新，記憶體） | `NodeLink`（建解析器的人） | 只有 `NodeLinkCore.next`（不進 `_candidates`） |
| 每個掃到位址的最後一份 Manufacturer Data（新，記憶體，`NodeLink._lastMfr`） | `NodeLink` 掃描回呼（每輪都記） | `NodeLink` 每次裝好解析器時；round 結束時清掉 |
| 等待計時器 | `NodeLink` 自己的欄位 `_hintTimer`（`after`；不共用 `_timer`，`_pump` 每次會取消 `_timer`，`node_link.dart:989`） | — |
| `_resolve`、`_builds`、`_built` | `NodeLink._rebuildResolver`（既有） | `_hint` |

## 4. 契約

| 介面 | 寫者 → 讀者 | 何時有效、格式 | 缺／壞時 |
|---|---|---|---|
| `hintsPending`（bool） | NodeLink → core | true 只在：第一次建置已開始、**第一次建置尚未結束**（成功或丟例外）、開始後未滿 `600 + 300 × ids` ms（≤ 8000）| 建置失敗或時間到 → false（照舊：fail-open 回到今天的行為，理由：解析器只是加速，不是安全檢查）|
| 解除等待的順序 | NodeLink | 裝好解析器 → 對 `_lastMfr` 每個位址 `core.onScan(addr, hint: _hint(mfr))` → `hintsPending = false` → `_pump` | 建置失敗：沒有解析器可重算，直接 false、`_pump` |
| #329 計畫 R-A6（舊：沒有解析器 → hint=null → 嘗試與順序同今天）→ 新：第一次建置期間，不認得的位址最多晚 `600+300×ids` ms；建置結束或到期後同今天 | — | 讀者：`NodeLinkCore.next`（等待中不挑不認得的位址）；`tick` 的 pending／`_conclude`（`core.dart:655`、`:758`）不讀 `hintsPending`，行為不變；`LoginFor.next`（R-A3「同樣規則」）**不擋**：頁面流程是擁有者按下去的單一節點登入，在冷啟動的等待期（≤ 上限，兩筆 1.2 s）內很少發生；擋了只會讓擁有者按下的那一下變慢；測試 `adv_hint_link_test.dart:102-127` 原樣通過（第一筆掃描在 3000 ms，已過上限） | — |
| 解析器結果（hint） | 既有 | 既有 | 既有：null = 沒有提示 |

跨元件：這是 App 內部的排程，節點那一側（provd）收到的只是「少一次被拒的登入」；不改任何訊息格式。

## 5. 指令 × 欄位

| 指令／事件 | 寫哪個欄位 | 秘密？ | 來自網路？ | 能還原？ |
|---|---|---|---|---|
| `_rebuildResolver` 開始（第一次） | `hintsPending = true` | 否 | 否 | 記憶體，App 重啟即無 |
| 建好／失敗 | `hintsPending = false`，`_pump()` | 否 | 否 | — |
| `hintWait` 到期 | `hintsPending = false`，`_pump()` | 否 | 否 | — |

## 6. 功能 × 功能

| A | B | 規則 |
|---|---|---|
| hintsPending | 有「是 Y」紀錄的節點 | 不受影響：已知位址照舊先試 |
| hintsPending | 「像 Y」 | 不受影響（有提示就表示解析器已好） |
| hintsPending | 認領後 10 s 的 N9 視窗（`n9Login`） | 認領時解析器早已建好，hintsPending 為 false，不衝突 |
| hintsPending | 30 s 的「是 Y」等待窗 | 兩者都只是讓不認得的位址晚一點；先到期的那個不再擋 |
| 重讀紀錄（重建解析器） | hintsPending | 只在第一次建置（`_rebuildResolver` 的 `n == 1`）才設；之後重建時舊的解析器繼續用，不擋。**每次**裝好解析器（含第一次以後的重建、含逾時後才回來的第一次）都用 `_lastMfr` 重算已掃到位址的提示 |

## 7. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 第一次開 App（install／first run，沒有紀錄） | 建一個空的解析器（0 筆）；沒有目標，不會有嘗試 | 同；上限 600 ms，期間本來就沒有嘗試 | — |
| 冷啟動（start）有紀錄 | 解析器未好就試不認得的位址 | 最多等到第一次建置結束或上限（`600+300×紀錄數` ms，≤ 8 s） | T1、T2 |
| 停止（clean stop）／App 結束 | 既有：dispose | 同；計時器隨 dispose 取消 | T5 |
| App 進背景再回前景 | NodeLink 是單例，不 dispose；解析器已在 | 不再等（第一次建置早已結束） | — |
| 重開 App（restart） | 同冷啟動 | 同 | T1 |
| App 升級（upgrade）／降版（downgrade） | 不相干：只有記憶體狀態 | 同 | — |
| 解析器建置當機（crash，例外） | 「the last one stays」 | hintsPending → false、`_pump` | T3 |
| 斷電（power）／藍牙關閉 | 既有 blocked | 不變；計時器照走 | — |
| 依賴（dependency）：Keystore 讀不到、Rust bridge 慢 | 解析器建很久 | 最多擋上限（`600+300×紀錄數` ms，≤ 8 s） | T2 |
| 每個平台（platform）：Android（目前唯一） | — | — | T1–T5 |

## 8. 節點狀態圖對照

節點的狀態（`lifecycle-states.md` 的 F1、F3、F4、F5、F6、試用槽）都不受影響：這是 App 端的連線先後順序，節點只是少收到一次被拒的登入。逐列：

| 狀態 | 本設計做什麼 | 擁有者看到 |
|---|---|---|
| F1 未認領 | 不相干（手機沒有它的紀錄） | — |
| F3 已認領 | 冷啟動少一次猜錯 | 首頁較快出現 |
| F4 網路成員 | 同 F3 | 同 |
| F5 無效 | 同 F3（連線後讀到的是 F5） | 同 |
| F6 恢復原廠中 | 同 F3 | 同 |
| 試用槽（S-slot） | 同 F3 | 同 |

## 9. 機制狀態機與閉環檢查

狀態（記憶體）：初始（App 未啟動，未上電的手機也算）→ 啟動 →「等提示」（hintsPending=true）→ 「照舊」（false）。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| 初始 | [App 啟動、紀錄已讀] / 第一次 `_rebuildResolver`，hintsPending=true，計時上限（`600+300×紀錄數` ms，≤ 8 s） | 等提示 |
| 等提示 | [解析器建好] / false，`_pump` | 照舊 |
| 等提示 | [解析器失敗] / false，`_pump` | 照舊 |
| 等提示 | [上限到] / false，`_pump` | 照舊 |
| 等提示 | [dispose（App 結束；NodeLink 是單例，進背景不 dispose）] / 取消計時 | 初始 |
| 照舊 | [之後的重建] / 不改 hintsPending | 照舊 |

圖：`docs/design/255-coldstart-hint-states.mmd`（凍結時畫；狀態只有兩個，上表即全部轉移）。

迴圈：無；「等提示」只進一次（只看第一次建置），一趟靠 上限或建置結束停。dead end：無。

## 10. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 等提示（≤ 上限） | 排程器（core） | 只試已知位址與「像 Y」；不認得的位址暫不試 | 首頁「正在找你的節點…」（既有句子） | 建好／失敗／2 s | T1、T2 |
| 等提示 | 節點（provd） | 沒收到連線 | — | — | T1 |
| 等提示 | 掃描 | 照常掃，位址照記 | — | — | T1 |

## 11. 跨元件對話（階梯圖）

```mermaid
sequenceDiagram
  participant UI as App UI
  participant NL as NodeLink
  participant RB as Rust 解析器建置
  participant N as 節點 provd
  UI->>NL: start
  NL->>RB: build(ids)（不等）
  Note over NL: hintsPending = true（≤ 上限）
  N-->>NL: 廣播（掃描結果，hint = null）
  RB-->>NL: resolver（502 ms，實測）
  Note over NL: 用 _lastMfr 重算已掃到位址的提示（D0 → 像 a1e1、26 → 像 5b63）
  Note over NL: hintsPending = false → _pump
  NL->>N: 連線＋登入（對的那一台，不必等下一次廣播）[B5]
```

- 限制：等待上限 `600 + 300 × 紀錄數` ms、最多 8000 ms（新，NodeLink 參數）；既有 `window` 30000 ms、`n9Login` 10000 ms（`app/lib/src/nodelink/core.dart:9,20`）；解析器建置實測 502 ms（`coldread-wrong-node-1215.txt`）。
- 不回（解析器一直沒回）：上限到後照舊——等於今天的行為。
- 拒絕（解析器建置丟例外）：立刻照舊。
- 中途重開（App 在等提示時被殺、或節點在這段時間重開）：App 被殺 → 記憶體狀態沒了，下次啟動重來；節點重開 → 廣播消失又出現，排程器照既有規則。
- 惡意的另一邊：B5 上一個假冒的廣播者送任意 Manufacturer Data：解析器解不出 → null → 和今天一樣當作不認得的位址；登入仍由 Noise、釘住的 DAC 與 `id/prove` 把關（R1），本設計不放寬。
- 結束時：App 以為「解析器好了／或沒有提示」，實際一致；節點不知道 App 有等過。

## 12. 中斷表

沒有多步驟寫入：只有記憶體的一個布林值與一個計時器，沒有持久寫入、沒有鎖、沒有暫存檔或子行程；App 被殺（訊號或斷電）時一起消失。

## 13. 重開與等待

| 情況 | 動作 | 重開？為什麼 | 等多久 |
|---|---|---|---|
| 冷啟動、兩筆紀錄 | 等提示 | 不重開（App 內部） | ≤ 0.5 s（實測 502 ms，`coldread-wrong-node-1215.txt`）；上限 1.2 s |
| 冷啟動、10 筆紀錄 | 等提示 | 不重開 | 預估約 2.5 s（每筆約 250 ms，`app/lib/src/nodelink/app_link.dart:52-57` 依序打開）；上限 3.6 s。**真機 T6 量** |
| 解析器一直不好 | 等到上限 | 不重開 | `600 + 300 × 紀錄數` ms，最多 8 s；之後照舊 |

取捨：等 W 的代價 vs. 猜錯的期望代價 ≈ P(猜錯) ×（被拒登入 1.5–2 s ＋ 那個位址的 gap 6 s，`core.dart:11`）。兩台時 P≈0.5（10 次 5 次）→ 期望約 4 s，大於等的 0.5 s；台數越多 P 越大，等的上限隨紀錄數放大，所以一直划算。

## 14. 假設與證據

- 第一次嘗試早於解析器：✅ `coldread-wrong-node-1215.txt`（§1）。
- 未建好時 hint 全是 null：✅ `app/lib/src/nodelink/node_link.dart:188-196`。
- 不認得的位址在沒有「是 Y」時立刻進候選：✅ `app/lib/src/nodelink/core.dart:478-490`。
- 解析器建置在實機約 500 ms：✅ 同上紀錄；⚠️ 節點多時會更久（每筆約 250 ms，依序打開，`app/lib/src/nodelink/app_link.dart:52-57`），上限隨紀錄數放大；10 筆的實際時間由 T6 在真機量。

## 15. 安全

- 資產：不改任何金鑰或登入判斷；只改連線順序。可用性：最壞多等上限（≤ 8 s，只在解析器建不起來時）。
- 行為者：遠端攻擊者（假廣播）—同 §11，不放寬；本機無特權行程—碰不到 App 記憶體；被攻破的元件（節點）—只能不回或拒絕，照既有；實體取得手機—不相干；供應鏈—不相干；我們自己的錯（上限設太大 → 冷啟動變慢）：上限有公式與 8 s 封頂，並有測試。
- 攻擊面：沒有新的輸入。
- 特權：App 的一般權限，不變。
- 秘密：不碰。
- 失敗方向：解析器失敗或逾時 → 照舊（fail-open 回到今天的行為；理由：這是加速，不是保護）。
- 負向測試：T2（解析器不回 → 上限後照舊試）、T4（有「是 Y」時不等）。

### DFD

觸及邊界 B5（手機 ↔ provd，BLE）；流程：所有登入（F3、F4、F14 等都先登入）；新元素：`hintsPending`（App 記憶體）。登入的要求不變（本設計不改 Noise、釘住的 DAC 與 `id/prove` 檢查）——見 `255-threat-model.md` R1（節點金鑰的簽章要有驗證者選的 nonce 與連線綁定）、R24（一種用途的憑證不被當成另一種用途接受）；兩者都不變。

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 掃描結果 | 假廣播：解不出 = 今天的行為 | — 不改 | — 不改 | 保留的 Manufacturer Data 是公開廣播，不寫 log | 假廣播增加 `_lastMfr` 的筆數：一輪內、隨 round 清掉 | — 不改 |
| `hintsPending` | 不適用 | App 記憶體 | 不適用 | 無秘密 | 上限 `600+300×紀錄數` ms ≤ 8 s（建置只讀手機上的紀錄，不讀廣播） | 不適用 |

## 16. 測試（先寫，負對照在現在的 main 上）

| # | 測什麼 | 怎麼測 | 負對照 |
|---|---|---|---|
| T1 | 解析器 500 ms 才建好；兩個位址只在 100 ms、300 ms 各報一次（**裝好之後不再報**）；B 是 Y2、C 是 Y1：第一次嘗試就是對的那一對 | `adv_hint_link_test.dart` 的 Rig（假時鐘） | main：第一次試錯 → FAIL；只有等待、沒有重算（v1 的做法）→ 也 FAIL |
| T2 | 解析器永不回：上限（兩筆紀錄 1.2 s）後照舊試不認得的位址 | 同上 | — |
| T3 | 解析器丟例外：立刻照舊 | 同上 | — |
| T4 | 有「是 Y」紀錄的節點：已知位址立刻試，不等 | 同上 | — |
| T5 | dispose 在等提示時：計時器取消，不再 `_pump` | 同上 | — |
| T3b | 第一次建置丟例外後，第二次建置（重讀紀錄）不再設等待 | 同上 | — |
| T7 | 既有性質測試原樣（附實際輸出）；新增變體：第一筆掃描在 500 ms，兩組（永不回／解不出）的差別只有：每一次嘗試都延後同一段（到上限） | 同上 | — |
| T8 | `LoginFor`（頁面流程）在等待中照常登入 | 同上 | — |
| T6 | 真機：冷啟動 10 次，記錄猜錯次數、全顯示時間與 trace 的建置時間（照 `coldread-1215` 的方法） | S20、兩台（手機上 2 筆紀錄；≥ 8 筆在這個 bench 做不到：⚠️ 每筆 300 ms 的係數只來自 2 筆的實測，8 s 封頂兜底） | 現況：5/10 猜錯、約 10 s |

既有的「a resolver that resolves to none = no resolver」（`adv_hint_link_test.dart:102-127`）原樣不改：它的第一筆掃描在 3000 ms，已過等待上限，所以同時證明「null 提示等於沒有提示」與「到期後同今天」；等待結束時不寫 `core.log`。

## 17. 基準文件更新

- 節點狀態圖 `lifecycle-states.md`：不改——節點的狀態不變。
- 威脅模型 `255-threat-model.md`：不改——不改任何邊界或要求；凍結時確認。
- 安全架構 `security-architecture.md`：不改——沒有新的金鑰或保證。
- 合併時：`329-rotating-id-plan.md` 的 R-A6 改寫成新意義（§4 那一列），R-A3 加「`LoginFor` 不等，理由同 §4」。
