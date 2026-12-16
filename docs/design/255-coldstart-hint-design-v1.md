# #255：App 冷啟動時等廣播解析器，再試不認得的位址 — 設計 v1

- 需求：winson3QQ/Batman#255 清單項「冷啟動時 App 先猜廣播者再登入：10 次猜錯 5 次（被拒登入，無安全問題），兩台全顯示從約 5 s 拉長到約 10 s；節點越多代價越大」。擁有者 2026-12-16：「照做」（#255 第 5 批）。
- 上層：#255、#75。相關：#329 輪換識別碼（`329-rotating-id-plan.md` v6.1，`NodeLink._rebuildResolver`、排程器的「像 Y」）。
- 一句話：App 啟動後第一次建廣播解析器（廣播 → 是哪一台節點）的這段時間（實測 502 ms），排程器**暫不試「不認得的位址」**，最多等 `hintWait`（2 s）；解析器建好（或失敗、或時間到）就照舊。認得的位址（「是 Y」）和「像 Y」照舊立刻試。

## 1. 現況與原因（證據）

- `coldread-wrong-node-1215.txt`（2026-12-15，S20、兩台 `2.0.2-wsl.21`）：`17:21:55.091 adv resolver 1: 2 of 2 record(s) opened, 502 ms`；第一次嘗試 `…D0×…5b63` 在 `56.385` 結束、連線 672 ms＋結果 1615 ms ⇒ 約 `54.77` 開始，**比解析器建好早約 300 ms**；`…D0` 其實是 a1e1，被拒（`undecryptable`）。解析器建好後 `0.6 …26 like …5b63`，下一次就試對。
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
| `NodeLinkCore.hintsPending`（新，記憶體） | `NodeLink`（建解析器的人） | `NodeLinkCore._candidates` |
| `_resolve`、`_builds`、`_built` | `NodeLink._rebuildResolver`（既有） | `_hint` |

## 4. 契約

| 介面 | 寫者 → 讀者 | 何時有效、格式 | 缺／壞時 |
|---|---|---|---|
| `hintsPending`（bool） | NodeLink → core | true 只在：第一次建解析器已開始、`_resolve == null`、建置沒失敗、開始後未滿 `hintWait`（2000 ms）| 建置失敗或時間到 → false（照舊行為：fail-open 到「現況」，理由：解析器只是加速，不是安全檢查）|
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
| 重讀紀錄（重建解析器） | hintsPending | 只在 `_resolve == null`（第一次）才設；之後重建時舊的解析器繼續用，不擋 |

## 7. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 第一次開 App（install／first run，沒有紀錄） | 沒有節點，不建 | 同 | — |
| 冷啟動（start）有紀錄 | 解析器未好就試不認得的位址 | 最多等 2 s 或到解析器好 | T1、T2 |
| 停止（clean stop）、App 進背景 | 既有：dispose | 同；計時器隨 dispose 取消 | T5 |
| 重開 App（restart） | 同冷啟動 | 同 | T1 |
| App 升級（upgrade）／降版（downgrade） | 不相干：只有記憶體狀態 | 同 | — |
| 解析器建置當機（crash，例外） | 「the last one stays」 | hintsPending → false、`_pump` | T3 |
| 斷電（power）／藍牙關閉 | 既有 blocked | 不變；計時器照走 | — |
| 依賴（dependency）：Keystore 讀不到、Rust bridge 慢 | 解析器建很久 | 最多擋 2 s | T2 |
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
| 初始 | [App 啟動、紀錄已讀] / 第一次 `_rebuildResolver`，hintsPending=true，計時 2 s | 等提示 |
| 等提示 | [解析器建好] / false，`_pump` | 照舊 |
| 等提示 | [解析器失敗] / false，`_pump` | 照舊 |
| 等提示 | [2 s 到] / false，`_pump` | 照舊 |
| 等提示 | [dispose] / 取消計時 | 初始 |
| 照舊 | [之後的重建] / 不改 hintsPending | 照舊 |

圖：`docs/design/255-coldstart-hint-states.mmd`（凍結時畫；狀態只有兩個，上表即全部轉移）。

迴圈：無；「等提示」只進一次（只看第一次建置），一趟靠 2 s 上限或建置結束停。dead end：無。

## 10. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 等提示（≤ 2 s） | 排程器（core） | 只試已知位址與「像 Y」；不認得的位址暫不試 | 首頁「正在找你的節點…」（既有句子） | 建好／失敗／2 s | T1、T2 |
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
  Note over NL: hintsPending = true（≤ 2 s）
  N-->>NL: 廣播（掃描結果，hint = null）
  RB-->>NL: resolver（502 ms，實測）
  Note over NL: hintsPending = false → _pump
  N-->>NL: 廣播（hint = 是 a1e1）
  NL->>N: 連線＋登入（對的那一台）[B5]
```

- 限制：`hintWait` = 2000 ms（新，`core.dart` Params）；既有 `window` 30000 ms、`n9Login` 10000 ms（`app/lib/src/nodelink/core.dart:9,20`）；解析器建置實測 502 ms（`coldread-wrong-node-1215.txt`）。
- 不回（解析器一直沒回）：2 s 後照舊——等於今天的行為。
- 拒絕（解析器建置丟例外）：立刻照舊。
- 中途重開（App 在等提示時被殺、或節點在這段時間重開）：App 被殺 → 記憶體狀態沒了，下次啟動重來；節點重開 → 廣播消失又出現，排程器照既有規則。
- 惡意的另一邊：B5 上一個假冒的廣播者送任意 Manufacturer Data：解析器解不出 → null → 和今天一樣當作不認得的位址；登入仍由 Noise、釘住的 DAC 與 `id/prove` 把關（R1），本設計不放寬。
- 結束時：App 以為「解析器好了／或沒有提示」，實際一致；節點不知道 App 有等過。

## 12. 中斷表

沒有多步驟寫入：只有記憶體的一個布林值與一個計時器，沒有持久寫入、沒有鎖、沒有暫存檔或子行程；App 被殺（訊號或斷電）時一起消失。

## 13. 重開與等待

| 情況 | 動作 | 重開？為什麼 | 等多久 |
|---|---|---|---|
| 冷啟動、解析器 502 ms 建好 | 等提示 | 不重開（App 內部） | ≤ 0.5 s（實測建置時間，`coldread-wrong-node-1215.txt`）；省下一次猜錯約 1.5–2 s 加 gap |
| 解析器一直不好 | 等到上限 | 不重開 | 2 s（新上限），之後照舊 |

## 14. 假設與證據

- 第一次嘗試早於解析器：✅ `coldread-wrong-node-1215.txt`（§1）。
- 未建好時 hint 全是 null：✅ `app/lib/src/nodelink/node_link.dart:188-196`。
- 不認得的位址在沒有「是 Y」時立刻進候選：✅ `app/lib/src/nodelink/core.dart:478-490`。
- 解析器建置在實機約 500 ms：✅ 同上紀錄；⚠️ 節點多時會更久（每筆紀錄要解開一次），上限 2 s 照顧這個。

## 15. 安全

- 資產：不改任何金鑰或登入判斷；只改連線順序。可用性：最壞多等 2 s。
- 行為者：遠端攻擊者（假廣播）—同 §11，不放寬；本機無特權行程—碰不到 App 記憶體；被攻破的元件（節點）—只能不回或拒絕，照既有；實體取得手機—不相干；供應鏈—不相干；我們自己的錯（上限設太大 → 冷啟動變慢）：上限 2 s 並有測試。
- 攻擊面：沒有新的輸入。
- 特權：App 的一般權限，不變。
- 秘密：不碰。
- 失敗方向：解析器失敗或逾時 → 照舊（fail-open 回到今天的行為；理由：這是加速，不是保護）。
- 負向測試：T2（解析器不回 → 2 s 後照舊試）、T4（有「是 Y」時不等）。

### DFD

觸及邊界 B5（手機 ↔ provd，BLE）；流程：所有登入（F3、F4、F14 等都先登入）；新元素：`hintsPending`（App 記憶體）。登入的要求不變（本設計不改 Noise、釘住的 DAC 與 `id/prove` 檢查）——見 `255-threat-model.md` R1（節點金鑰的簽章要有驗證者選的 nonce 與連線綁定）、R24（一種用途的憑證不被當成另一種用途接受）；兩者都不變。

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 掃描結果 | 假廣播：解不出 = 今天的行為 | — 不改 | — 不改 | — 不改 | 假廣播讓解析器慢：上限 2 s | — 不改 |
| `hintsPending` | 不適用 | App 記憶體 | 不適用 | 無秘密 | 上限 2 s | 不適用 |

## 16. 測試（先寫，負對照在現在的 main 上）

| # | 測什麼 | 怎麼測 | 負對照 |
|---|---|---|---|
| T1 | 解析器 500 ms 才建好、不認得的位址 B 是 Y2 的、另一個位址 C 是 Y1：第一次嘗試是對的那一對，沒有被拒的嘗試 | `adv_hint_link_test.dart` 的 Rig（假時鐘） | main：第一次試 B×Y1 → 被拒 → FAIL |
| T2 | 解析器永不回：2 s 後照舊試不認得的位址 | 同上 | — |
| T3 | 解析器丟例外：立刻照舊 | 同上 | — |
| T4 | 有「是 Y」紀錄的節點：已知位址立刻試，不等 | 同上 | — |
| T5 | dispose 在等提示時：計時器取消，不再 `_pump` | 同上 | — |
| T6 | 真機：冷啟動 10 次，記錄猜錯次數與全顯示時間（照 `coldread-1215` 的方法） | S20、兩台 | 現況：5/10 猜錯、約 10 s |

既有的「a resolver that resolves to none = no resolver」（`adv_hint_link_test.dart`）：比較對象從「永不回的 build」改成「`buildResolver: null`」（真的沒有解析器）；性質不變（null 提示等於沒有提示）。這一點交審查判斷。

## 17. 基準文件更新

- 節點狀態圖 `lifecycle-states.md`：不改——節點的狀態不變。
- 威脅模型 `255-threat-model.md`：不改——不改任何邊界或要求；凍結時確認。
- 安全架構 `security-architecture.md`：不改——沒有新的金鑰或保證。
- 合併時：`329-rotating-id-plan.md` 加一句「第一次建解析器時，不認得的位址最多等 2 s」。
