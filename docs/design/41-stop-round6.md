# #41 停止紀錄（新結構第 3 輪：v4-D、v5-E、v6-F）

日期 2026-12-17。依擁有者規則「同一機制第三輪仍有 design BLOCKER/MAJOR → 停止，寫共同點，重做先前技術，把結構帶回擁有者」。

## 1. 三輪的 design MAJOR

| 輪 | MAJOR | 漏的是什麼 |
|---|---|---|
| v4-D | N1X 期間的依賴元件只列了 halow-status | autocommit、meshled、`batman-slot commit`、bat0-up、USB hotplug |
| v5-E | A17「S98 之前沒有人叫 openmanetd start」不成立 | provhelper S89 stage 2（未認領開機） |
| v6-F | 認領流程沒有列 | `applyServicesStep` 啟動 openmanetd；`servicesUp`／`servicesUpT` 讀它在不在跑，N1X 時認領判定 `failed(services)` |

## 2. 共同點

三輪的 MAJOR 都是同一件事：**「誰會啟動 openmanetd、誰會讀它在不在跑」這份清單是憑記憶列的，沒有機械式清點**。每一輪審查者多找到一個，作者補上那一個。

這不是結構的問題：三位審查者都認為「專屬 16 MB tmpfs、`db/` 建在裡面、fail-closed」可行也安全，S88 的順序經 F 在 45d7 的開機 log 核對成立（12-13 未認領開機，第一個 openmanetd 是 S89 provhelper 啟動的）。

## 3. 先前技術（重做，針對共同點）

| 來源 | 做法 | 對本案 |
|---|---|---|
| systemd `systemctl list-dependencies --reverse` | 由單元檔機械地列出反向依賴 | OpenWrt procd 沒有依賴圖；同等的做法是對映像與原始碼做全文清點 |
| Debian `reverse-depends`／`apt-cache rdepends` | 由套件中繼資料列出誰依賴它 | 同上：用檔案內容而不是記憶 |
| 本專案：#280 `check-tmp-trust`（allowlist 對照所有 `/tmp` 字面值） | 全文掃描 + allowlist，CI 擋新增 | 可照做：清點的指令與輸出附在設計裡，之後新增的啟動者由審查時重跑同一指令發現 |

結論：結構不變；補上的是**方法**——依賴元件清單由指令產生，指令與輸出附在設計 §10。

## 4. 機械式清點（2026-12-17）

指令一（原始碼，產品程式，不含測試與文件）：

```
git ls-files feed scripts | grep -v -E '_test\.go$|/tests?/|\.md$' | xargs grep -l openmanetd
```

指令二（45d7 映像，所有 shell 腳本）：

```
for f in /etc/init.d/* /etc/hotplug.d/*/* /etc/uci-defaults/* /usr/bin/* /usr/sbin/* /usr/libexec/* \
         /usr/lib/batman/* /lib/functions/* /etc/rc.button/* /etc/crontabs/*; do ...; grep -l openmanetd "$f"; done
```

另外，Go 程式以服務清單間接操作 openmanetd（字面值在 `s89.go:165` 的 `gatedServices`），所以清點也追 `gatedServices`、`applyServices`、`servicesUp` 的呼叫者。

分類結果（逐檔讀過）：

| 類別 | 元件 | 位置 | v6 有沒有列 |
|---|---|---|---|
| 啟動者 | provhelper S89 stage 2 | `s89.go:112,185-186` | 有 |
| 啟動者 | provhelper 執行中套用（認領等） | `applynode.go:432-451`（core）、`:460`（payload） | **沒有**（F MAJOR-1） |
| 啟動者 | S99 openmanetd | rc.d | 有 |
| 啟動者 | bat0-up 觸發 | openmanetd init（firmware） | 有 |
| 啟動者 | OpenVLM USB hotplug | 45d7 `/etc/hotplug.d/usb/30-openvlm-openmanetd`（firmware）；S11 前被 gate 擋（`gate.sh:63-64`） | 有，理由寫錯（F MINOR-1） |
| 啟動者 | `batman-slot commit` | `batman-slot:1295` | 有 |
| 啟動者（#463 後不送） | joinwatch → addr-defer reconcile | `batman-addr-defer:51-59,110` | 有 |
| 讀「在不在跑」 | batman-autocommit | `batman-autocommit:519-522,559` | 有 |
| 讀「在不在跑」 | halow-status | `halow-status:111` | 有 |
| 讀「在不在跑」 | meshled | `meshled:115-117`（`scripts/meshled` 是同一支的來源） | 有 |
| 讀「在不在跑」 | 認領判定 `servicesUp` | `sl3.go:324-333,449`、`sl3.go:67-70` → `failed(services)` | **沒有**（F MAJOR-1） |
| 讀「在不在跑」 | 執行中套用的等待 `servicesUpT` | `applynode.go:476-490` | **沒有** |
| 決定能不能跑 | gate | `gate.sh:19,41` | 有（§9） |
| 只碰設定，不碰服務 | ckeys（`carried.go`、`desired.go`、`uci.go`、`files.go`）、`carry.go`、`authcfg.go`、`backfill.go`、uci-defaults 95/99、`meshpoint-1.8.0`、`chpasswd`、`batconverge`／`batdata-mount`（註解） | — | 不是依賴元件（`uci.go:416` 的 `p.stop` 是 uci 套件讀取失敗，不是停服務） |
| 測試與量測工具 | `daily-validation.sh`、`scripts/dv/*`、`scripts/node/*`、`flash-write-guard.sh`、`depersonalise.sh`、`tmp-trust-allowlist.txt` | — | 測試側；guard 有列（T41-3） |

清點後沒列到的只有三個，都在認領／執行中套用這一條路（F MAJOR-1）。修法不需要新機制：§4、§10、A17、L41-4 補列；加測試（JSON + `sl3Judge` 單元測試：openmanetd 停著 → `failed(services)`；T41-5 加一段真機認領）。

## 5. 帶回擁有者的問題

結構不需要重選。要決定的是收尾方式：

- **(A) 建議**：v7 只補清點出的三列與 F 的 design MINOR（USB 理由、沒有開機逾時、狀態圖 F5 箭頭），附上本節的清點指令與輸出；**不再送審**，凍結，由實作階段的真機測試（T41-5、T41-11、新增的認領測試）收尾。F 也這樣建議。
- (B) v7 再送一輪審查。
