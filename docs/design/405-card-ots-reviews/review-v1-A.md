# 審查 A：`405-card-ots-design-v1.md`（第一輪）

審查者 A（重點：節點端與燒卡工具：card405.sh、firstload、95-batman-storage、gate.sh、payload-run、build-board.sh）。唯讀；只讀原始碼，外加一次唯讀探查擁有者的 WSL（下記）。Batman 工作樹在 `88dc90b4`（設計三個檔未追蹤），firmware 在 `e9a4d15`。

## 0. 先前技術（先查）

§3 有，附來源；結構（balena／Foundries 做卡時放進資料分割區，加上 Mender／`container-import` 帶 tar、在裝置上載入，再加上在做卡端驗 GitHub 證明）是已知做法，也說了和 balena 不同的理由（不在 PC 上跑 dockerd）。沒有遇到專利。**沒有先前技術方面的 MAJOR。** 一點：Ubuntu Core 那列說明了「在裝置上驗 seed」是已知做法、本設計不採用，理由是要信任根與網路。這個理由成立，但 F2 的修法（tar 綁到韌體的 golden）其實就是 Ubuntu Core「seed 由 model assertion 指定」那種結構的簡化版，可以在 §3 提一句。

## 1. 從實際使用出發：新卡第一次開機到底發生什麼（照原始碼推）

1. 卡：p6 只有 `P6_MB`（tar 總大小 ×1.25），裡面有 `apps/opentakserver/{golden 設定, images/*.tar, manifest.sha256}`。
2. 第一次開機 S10：`95-batman-storage` 1b 把 p6 長到整張卡（`95-batman-storage:219-284`）。kernel 沒重讀分割表時 `exit 1`、下次開機再試（`:278`）；sgdisk 失敗或讀不到 GUID 時 **fail-open、p6 維持原大小**（`:281`、`:284`）。之後掛載、線上 resize（`:625-628`），再跑 `refresh_payload_config` 和 `restore_payload_guardians`（`:722-723`）。卡上有 `ots.manifest`，所以 tenant 會被認出、guardian 會產生（`:510`、`:568-586`）。
3. S95 firstload：新卡的 R 是 factory，所以裁決是 `factory-pending`，閘門拒絕（`gate.sh:92-105`），`return 1`，不載入（`batman-ots-firstload:48-51`）。
4. 認領：helper 在 V0=f1 時自己跑 `firstload boot`（`feed/batman-prov/src/cmd/batman-provhelper/applynode.go:451-458`）。latch 設好、guardian 停住、背景載入。**設計 §11、§14 沒引這段，但它就是「認領 → 載入」真正走的路**，請補上證據。
5. 載入：比對 `manifest.sha256` 後 `docker load` 進 `/opt/batdata/docker`（`99-batman-payload-docker:20`，data-root 在 **p6**）；tar 移到 `loaded/`，**永不刪除**（`batman-ots-firstload:24-25`、`:146`）。
6. guardian 起來，`payload-run --pull=never`（`payload-run:49-50`）依 `ots.manifest` 的 `IMAGE` tag 啟動；`MEMTOTAL_MIN_MB 7000` 不夠就拒絕（`payload-run:397-409`、`ots.manifest:9`）。

F1、F2 由第 5、6 步引出。

---

## 2. 發現

### F1 — MAJOR（design：生命週期路徑、資源）：p6 的大小規則只算了「放得下 tar」，沒算節點載入時要再放一份解開的映像

- **情境**：p6 = tar × 1.25（§4.2 第 5 步、§8 第 1 列）。節點把映像載進 p6 上的 docker data-root（`99-batman-payload-docker:20`），而且 tar 留在 `loaded/`（`batman-ots-firstload:146`）。所以 p6 在載入當下要裝**大約 2 倍的 tar**，外加 log、state、crash。p6 長大這一步有兩條路會讓它在載入時還是原大小：
  - (a) kernel 沒重讀分割表 → `exit 1`，等下次開機（`95-batman-storage:275-278`）。這次開機裡 p6 還是 `P6_MB`，線上 resize 是空動作。
  - (b) sgdisk 失敗或讀不到 GUID → fail-open，「continuing on small p6」（`:281`、`:284`）。

  不管哪條路，只要同一次開機裡就認領（applynode 會立刻跑 firstload），`docker load` 就會在大約 0.9 GB 的剩餘空間裡解開約 3 GB（`deploy/ots/README.md:53`：image disk ≈ 3.3 GB；⚠️ tar 實際大小沒量），**把 p6 寫滿**。p6 滿了，連帶影響的是 boot-reasons、ota-trace、`state/slot-X.protected`、crash 擷取、autocommit 的紀錄，全部寫在 p6（`95-batman-storage:617`、`:714-715`）。走 (b) 的話，p6 每次開機都滿，每次都重試，3 次後隔離，OTS 永遠不起來，p6 也一直是滿的。
- **今天沒有這個問題**：新格式卡的 p6 是空的。舊格式的 `P6_PAYLOAD` 也只檢查「放得下」（`build-ab-image.sh:224-229`），同樣的盲點原本就有，只是 Pi 4 卡沒在用。
- **證據**：上面的行號。§9 的「安裝／第一次開機」只有一列，沒有「p6 還沒長大就載入」這條路徑。§11 也沒有「p6 滿」這個狀態下各依賴元件做什麼。
- **修法**：大小規則改成照**節點**的需要算：`P6_MB ≥ tar + 解開後的大小 + log／state 的保留空間`。解開後的大小由 CI 量（`docker image inspect -f '{{.Size}}'`），寫進 artifact，再一起證明。或者明說 p6 長大是載入的前提，並證明這件事：要嘛 (a) (b) 兩條路都有測試，證明「長大之前不會載入」（節點一行都不改的話，這做不到），要嘛接受「p6 一開始就做到大到兩份都放得下」。§9 加「p6 還沒長大時就認領」一列；§11 加「p6 滿」一列；真機測試 T-R1 要包含「第一次開機 1b 走 exit 1」的變體（負對照：照 v1 的規則做卡，p6 會滿）。

### F2 — MAJOR（design：介面契約）：卡上的 tar 和這張卡韌體的 `ots.manifest` 之間沒有任何檢查

- **情境**：一張卡組合了兩個各自有版本的輸入：韌體的 payload（golden 的 `ots.manifest`，決定 `IMAGE batman/ots:1.7.13-arm64`、`GATEWAY_OTS_VERSION=1.7.13`，見 `ots.manifest:38`、`:77`），和 `P6_IMAGES`（某一次 CI run 建的，可能來自另一個 Batman commit）。§4.2 第 3 步只檢查 tar 集合等於 `manifest.sha256`、有三個、有證明。如果 OTS 升到 1.7.14 之後，有人用舊的映像組配新韌體（或反過來）：卡做得出來、證明也過，節點載入成功；但 `payload-run --pull=never` 找不到 manifest 要的 tag，OTS 永遠不起來（`payload-run:305`、`:315`）。燒卡時沒有任何訊號，節點上也只有 guardian 的錯誤。
- **為什麼是 design**：這是兩個輸入之間的介面契約，讀者是 `payload-run`。§6 的 tar 那列說「`RepoTags` = `ots.manifest` 的 `IMAGE`」，但沒有任何一步、任何測試在**做卡時**檢查這件事。CI 的讀者測試（§4.1 第 5 步）只比對**同一個 commit** 的 `ots.manifest`，不是卡上那份。
- **修法**：card405 在用戶空間讀每個 tar 的 `manifest.json`（例如 `tar -xOf <copy> manifest.json`，只讀副本），取出 `RepoTags`。要求「golden `ots.manifest` 的 `IMAGE` 集合 ⊆ tar 的 `RepoTags` 聯集」，而且每個 tar 至少對到一行；不符就拒絕。這樣「三個 tar」也不用寫死，改由韌體的 manifest 決定。如果想要更強的綁定（同一個 tag 的不同次建置），選項是讓 CI 把映像 config digest 經 PR 寫進 `deploy/ots/`，golden 帶著它，card405 對它比對。這會改 PR 流程，由擁有者決定。測試：T-C1 加「tag 不符」一列（負對照：v1 的規則會把它做成卡）。

### F3 — MAJOR（design：安全，行為者模型）：驗證的結果在 `SUDO_USER` 的權限範圍裡產生，但 §15 宣稱擋得住同一個使用者身分下的行程

- **情境**：§15 把「燒卡電腦上的一般使用者（或被入侵的瀏覽器下載）」列為擋得住的行為者，理由是副本加證明。可是：
  - `gh` 以 `sudo -u "$SUDO_USER"` 跑。它讀的設定、登入資料、Sigstore TUF 快取都在那個使用者自己可寫的家目錄（gh 的設定可以設 `http_unix_socket`，把 API 流量導去任一個 socket）。⚠️ 這些設定能不能讓驗證結果變成「過」，這次沒有逐項證明。設計也沒有證明不能。
  - 更根本的是：同一個 uid 的惡意行程可以改 `~/.bashrc`，把 `sudo` 換成別名，下一次擁有者輸入密碼時就拿到 root。對這個行為者來說，副本加上「以使用者身分驗證」不是邊界。
- **為什麼重要**：設計因此加了不少機制（`SUDO_USER` 必填、副本、0444、兩次 `lstat`），宣稱的保護卻和實際的邊界對不上。這是 §15 的 overclaim。
- **修法（二選一，由擁有者決定）**：
  - (a) 把這個行為者寫成「不在範圍內」（同一個 uid 就是擁有者本人），§15 改成實際擋得住的：下載錯、拿到舊的或被換過的檔、檔案在磁碟上被改。副本步驟可以留（便宜），但不要再宣稱擋得住同一個 uid 的行程。
  - (b) 把判斷移到 root 的範圍，用官方的離線做法（§3 已經列了）：使用者以自己的身分 `gh attestation download` 取得 bundle（傳輸不可信也沒關係）；root 以 `env -i HOME=<root 暫存> GH_CONFIG_DIR=<root 暫存>` 執行 `gh attestation verify --bundle … --custom-trusted-root <root 擁有的 trusted_root>`。`gh` 的路徑要固定、屬 root。trusted root 的來源（repo 裡釘的，或 root 連網抓的）就是 §17 第 2 點的取捨。這樣 root 不碰網路，判斷也不在使用者的範圍裡。
- **測試**：選 (b) 的話，加一個負向測試：使用者的 `~/.config/gh` 指向假 API 時結果不變。選 (a) 的話，§15 的負向測試清單拿掉「驗證後一般使用者改原檔」這種宣稱，或者改寫它的意義。

### F4 — MINOR（design：安全）：root 讀使用者給的路徑

§4.2 第 2 步是 root `lstat` 之後 `cp --no-dereference`。符號連結會被第二次 `lstat` 擋住。但**硬連結**的 `lstat` 結果就是一般檔：如果使用者能把 root 才讀得到的檔（例如 `/etc/shadow`）硬連結成 `x.tar`，root 會把內容複製到 0755 資料夾裡的 0444 檔，在驗證期間使用者讀得到。FIFO 會讓 `cp` 卡住。這要靠 `fs.protected_hardlinks=1` 才擋得住。**唯讀探查擁有者的 WSL：`/proc/sys/fs/protected_hardlinks` = 1、`protected_symlinks` = 1、PID 1 是 systemd**，所以今天擋得住；但這是一個沒寫出來的前提（沒有 systemd 的 WSL，sysctl.d 不會套用）。修法：來源一律以 `SUDO_USER` 身分讀（`sudo -u "$SUDO_USER" cat src > dst`），root 從頭到尾不打開使用者的路徑；或者寫成前提並在開頭檢查那個 sysctl。負向測試：一個 root 擁有的硬連結（或者 FIFO）→ 拒絕，而且副本裡沒有那個檔的內容。

### F5 — MINOR（design：擁有權）：卡上的設定其實可以只放 manifest，讓節點既有的唯一寫入者補齊其他檔

§4.2 第 4 步把整個 golden 複製上卡，契約是「和 golden 逐位元組相同」（§6）。但節點的 `refresh_payload_config` 只看 `*.manifest` 存不存在（`95-batman-storage:510`），而且在 firstload 之前跑（S10／S11，`:722`）。它比對內容（`cmp`），**不比對權限**（`:515`）：卡上一個權限錯的檔，節點永遠不會修。golden tenant 的 HARDEN 和 fw4 本來就從映像讀，不從 p6 讀（`payload-run:68`、`:24`），所以影響有限。修法：卡上只放 `ots.manifest`（從 golden 複製）加上 `images/`，其他交給 refresh。這樣設定只有一個寫入者，也不用另外定權限的契約。如果還是要複製全部：golden 要用 `unsquashfs -d` 解到 root 的暫存資料夾、逐檔確認是一般檔（`wbox-stamp.sh:5-6` 的理由），契約和 T-C2 要比對內容**和權限、擁有者**。另外，§4.2 寫「第 1 步已解開在 `$TMP/p`」不精確：`$TMP/p` 只有 `root.squashfs`，沒有解開的目錄樹（`card405.sh:52`、`:66-69`）。

### F6 — MINOR（implementation detail）：副本資料夾不能放在 `$TMP` 底下

`$TMP` 是 root 的 `mktemp -d`，權限 0700（`card405.sh:42`）。副本如果放在裡面，`SUDO_USER` 進不去，`gh` 每次都會因為權限而失敗，所有卡都會被拒絕。副本要放在 `$TMP` 外面，並加進 `cleanup`（今天 `cleanup` 只 `rm -rf "$TMP"`，`:43-44`）。負向測試：真的以非 root 使用者跑 `gh` 的列（今天的 `card-405.sh` 用 `env -i`，所以 `SUDO_USER` 是空的，`tests/405/card-405.sh:56`；新列要明確給 `SUDO_USER`，而且要有一個真的非 root 帳號）。

### F7 — MINOR（implementation detail）：`gh` 怎麼找到、怎麼限時、JSON 用什麼解析

- 擁有者的 WSL 現在**沒有 `gh`**（唯讀探查：`command -v gh` 沒有輸出）。T-R2 和每次做卡都要先裝好並登入。
- 設計沒寫 `gh` 怎麼找到。sudo 的 `secure_path` 決定它的路徑；測試用的假 `gh` 要嘛裝進系統路徑，要嘛需要一個覆寫用的環境變數，而這個變數本身就是攻擊面，要寫出來。
- `sudo -u` 時的 `HOME` 會不會讓 `gh` 找到使用者的登入資料，⚠️ 沒有確認，要在 T-R2 實測。
- 「逾時」（§9、§13）沒有數值，也沒說用 `timeout` 包起來。
- JSON 解析要 `jq` 或 `python3`，但 `card405.sh:36` 的工具檢查清單裡沒有。
- §15 寫「只取觸發事件一個欄位」，和 §4.2 第 7 步（還要比 subject digest）不一致。

### F8 — MINOR（implementation detail）：`build-board --card-only` 的 `RELVERIFY` 來源不存在

§4.3 說「`RELVERIFY` 用這次建出來的 `batman-relverify`」。firmware 的 `scripts/` 裡**沒有任何**和 relverify 相關的東西（`grep -rn relverify scripts/` 是空的）；OpenWrt 建的是 arm64 的目標程式，不是 WSL 主機上能跑的。所以要嘛不傳（card405 會用 `feeds/batman` 的原始碼以 `go` 建，`card405.sh:81-84`），要嘛 build-board 自己建一個主機版本。注意：在 `sudo` 底下，`secure_path` 通常不含 `/usr/local/go/bin`，`go` 會找不到，card405 就以「no verifier」拒絕（`:82`）。T-F1 要有一列真的以 `sudo` 跑。

### F9 — MINOR（design：生命週期，依賴元件的列）：§11 少的列

- **Pi 4 的記憶體小於 7000 MB**：OTS 只跑在 8 GB 的 Pi 4（`profile.yaml:11-15`）。`P6_IMAGES` 給了的話，4 GB 的節點也會花大約 2.5 分鐘載入、在 p6 上永久佔約 2 倍的映像大小，然後 `payload-run` 每次都拒絕。§4.2 或 §17 要寫明「P6_IMAGES 只給 8 GB 的節點」，§11 加這一列（guardian 遇到 MEM 拒絕時做什麼，引證據）。
- **永久佔用**：tar 留在 `loaded/`（#216 F2）加上解開的映像，在 16 GB 的最小卡上（`docs/storage-architecture.md:31`）約佔 p6 的一半以上。§8 要寫出來。
- **OTA 換到 golden 指名另一個 OTS tag 的韌體**：§8 把它列為不在範圍，但沒寫這段期間的狀態（OTS 不起來，直到有新映像），也沒寫 autocommit 的 payload 閘門在這段期間是否判定提交失敗並退版。要引 `batman-autocommit` 的證據寫出來，或寫明它不受影響的理由。

### F10 — MINOR（implementation detail）：CI 的「讀者測試」不是節點上的那個讀者

§4.1 第 5 步在 CI 的 docker（版本不同、amd64 主機、bash＋GNU）上跑。節點上真正的讀者是 OpenWrt 的 dockerd，firstload 也跑在 busybox ash 和 busybox awk 上。另外，「原樣跑 firstload 比對的那一段」做不到：那一段在 `sh -c '…'` 字串裡（`batman-ots-firstload:79-174`）。既有的做法是 `tests/prov-p2/firstload-gate-255.sh:18-19`（sed 搬路徑、跑真的檔）。建議：用那個做法跑**整個** firstload（`docker` 是樁），在 `busybox sh` 底下、對 CI 產出的真 tar 和 `manifest.sha256` 跑。「OpenWrt 的 dockerd 能不能 load CI 的 Docker（containerd 映像庫）`docker save` 出來的 tar」這個限制，只有 T-R1 能驗。依記憶，45d7 從 12-18 起斷電、沒有可切換的插座，所以 T-R1 要排硬體時間，要先和擁有者確認。

### F11 — MINOR（implementation detail）：其他

- `REPAIR_P1=1` 加上 `P6_IMAGES` 應該拒絕。今天 repair 不碰 p6，操作員會以為有預載。
- 驗證（要連網、要幾分鐘）應該排在便宜的 EEPROM 檢查（`card405.sh:112-115`）之後，免得白跑。
- 引用的行號偏移：Dockerfile 的 pip 在 `:29`，不是 `:30`；refresh 的閘門在 `95-batman-storage:510`，不是 `:503`（那是註解）；「firstload:20」「:24-31」「:2-35」都是註解，程式碼在 `:131-143`、`:145-159`。
- §4.1 說 artifact 的保留期「常見 90 天」，§7 和 STRIDE 說「5 天」，前後矛盾。如果是 5 天，§17 第 1 點（長期保存）就不是選項，是必要的。
- 負對照：T-C3、T-O3、T-R2 的「負對照」欄是「—」。T-C3 的負對照可以是「驗原資料夾而不是副本」的變體會 FAIL（如果 F3 選 (a)，T-C3 的意義要重新寫）。
- 磁碟空間：WSL 上同時有副本（約 3 GB）、`$TMP/p`、`OUT`（約 8 GB）和 `.gz`。`set -e` 遇到 ENOSPC 會走 cleanup，但 §12 應該寫出來。

---

## 3. 有查過、成立的部分

- 認領之後才載入：`gate.sh:42`、`:92-95`；`batman-ots-firstload:48-51`；`applynode.go:451-458`（設計要補這個引用）。
- 卡上沒有 manifest，tenant 就不會被認出：`95-batman-storage:510`、`:568`。這是 §4.2 第 4 步的理由，成立。
- 新格式卡的 p6 是空的：`card405.sh:170`。build-board 第 9 步走舊格式：firmware `scripts/build-board.sh:256-263`。成立。
- 載入中斷、重試、隔離（`FAILCAP=3`、`LOAD_TIMEOUT=600`）：`batman-ots-firstload:42-43`、`:145-159`。成立。
- 旁路只認 bench 戳記：沿用 `card405.sh:75` 的 `$stamp`。成立。
- `payload-run` 預設不 pull（`:49-50`），所以「缺映像會被偷偷從 Docker Hub 拉下來」不會發生。

## 4. 判定

**APPROVE-WITH-CHANGES**：結構接受（CI 建置並證明、做卡端驗證、預載進 p6、節點不改）。但 F1、F2、F3 是 **design MAJOR**，依規則 v2 要修完，再對整份文件做下一輪審查，才能凍結。F4、F5、F9 是 design MINOR，在 v2 處理。F6–F8、F10、F11 是實作細節，連同各自的測試進實作 PR 的清單。
