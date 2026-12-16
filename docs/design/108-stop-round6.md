# #108 SBOM 設計：第六輪後再次停下（2026-12-14）

依全域規則的停止規則：同一個機制連三輪都有 design MAJOR，就停止修訂，整理共同點，把結構交回擁有者。第六輪 K、L 都是 APPROVE-WITH-CHANGES，兩人各 5 個 design MAJOR。審查紀錄見 [`108-reviews/`](108-reviews/)（六輪、十二份）。

## 觸發停止規則的機制

| 機制 | 出 MAJOR 的輪次 | 第六輪的發現 |
|---|---|---|
| 呼叫點與讀者的列舉 | 第四輪（G）、第五輪（I、J）、第六輪（K-1） | `readers.sh` 照名字搜尋，漏了四類讀者：讀 workflow 全文的 lint（`release_sign.py:609-650`、firmware `release-lint` `build-firmware.yml:171`）、看整體結論的（`check-firmware-ci.py:98`）、隱含的 `needs` 閘門、用 `pattern:` 下載的 |
| OTS 映像的釘選 | 第三輪起，每輪都有 | L F-4：`pip install git+…@SHA` 在建置時會另外抓、而且執行沒釘版本的 `poetry-core`、`poetry-dynamic-versioning`（上游 `pyproject.toml:90-92`）；`--require-hashes` 管不到，SBOM 也看不到 |
| 簽章中斷後的保護 | 第五輪（H-5、J-4）、第六輪（K-2、K-3、L F-1） | v6 的「YubiKey 前先保留 `releases/<v>`」：一般的拒簽（R16、R12、PIN 錯）會留下空資料夾；人工步驟可能讓人簽出第二份 S；`git clean` 或換一個 `--records` 就能繞過。「不會簽出第二份 S」是過度宣稱 |

## 照實更正（寫給擁有者的錯）

- v6 §14-3 請擁有者接受殘餘 S-g，理由寫「靠資料庫年齡檢查與 **grype 自己的簽章驗證**」。**這不對**：grype v6 的資料庫只有同一台伺服器給的 checksum，沒有簽章（審查 L 讀原始碼 `client.go:139-143`）；`validate-age` 本來就是預設；年齡也是資料庫自己宣稱的。擁有者還沒有確認，這一條作廢。
- v6 §11 仍寫 `SBOM` job 有 `actions: read`（從 v5 複製時沒改到），照做的話整個 run 起不來（探測 P5）。§6c 仍寫「會擋 PR」，和 §2a、C9 的「擋不住合併」矛盾。
- `readers.sh` 檔頭寫「every reader」，但它只照名字搜尋，是過度宣稱。

## 六輪的共同點

1. **每一輪都在補邊界案例，而且補的方式是再加一個機制**：保留位置、`--ci-run` 下載比對、sparse checkout、canary……每個新機制又帶進新的介面與新的洞。停止規則這次點名的三個機制，有兩個（OTS 釘選、簽章中斷的保護）不是 SBOM 本身，而是 v1 以來一路擴進來的範圍。
2. **列舉讀者靠「我想得到的名字」**。用機器跑的 `readers.sh` 比手列好，但它搜的仍是我想到的字串；讀者的「種類」（讀全文的 lint、讀整體結論的、隱含的閘門）沒有被系統化。
3. **核心一直很穩**：產生器、CI 的 SBOM job 加 `sums` 比對、RS-R18 只讀 JSON、Batman-P 的報告。這幾塊從 v4 起就沒有再出過 design MAJOR 以外的結構問題，第六輪兩位也都說結構成立。

## 交給擁有者的選項

**一、#108 的範圍**
- **A（建議）：縮回核心，然後凍結。** 留下：產生器、CI 的 SBOM job 與 `sums`、RS-R18（只讀 JSON）、`record()` 把 SBOM 存進 `releases/`、Batman-P 的 CVE 報告（照實寫出殘餘：資料庫沒有簽章；token 能被同一個 runner 上任何 step 讀到，記為 S-h）。移出：
  - **簽章中斷的保護** → #405。`record()` 在簽完之後才 `mkdir(exist_ok=False)` 是 #405 既有的問題，不是 SBOM 帶進來的，放到 #405 和 `release_sign.py` 一起處理。
  - **`sbom-record --ci-run` 的出處證明** → 拿掉。現場的 SBOM 只記成「擁有者自述，未證明」，不再宣稱它來自哪個 run。
  - **OTS 映像（CI 建置、釘選、SBOM）** → 移到 #405 的 OTS 那一項（燒卡已經在那裡）。SBOM 那一部分到時候再接上這次的報告。
- B：照第六輪的修法寫 v7，全部留在 #108。

**二、讀者列舉**
- **建議：照 K-1，把 `readers.sh` 改成按讀者的種類搜尋**（讀全文的 lint、讀整體結論的、`needs` 閘門、萬用字元下載、讀 job 名稱的），把種類清單寫進設計規則；做不到的種類列為已知缺口。

**三、S-e、S-g 這兩個殘餘**：照實改寫後再請擁有者確認，不沿用 v6 的文字。
