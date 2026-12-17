# #343 空中時間量測（設計 v3 §12，D11 凍結前提）

## 要準備的

- 至少 3 台已入網的節點：A、B、C。其中 C 只能經 B 連到 A（多跳）。可以的話，在同一個無線範圍內放 5 台。
- 每台都跑有 #343 補丁的映像。補丁還沒好時，可以先用現有映像加 `comms.enable: true` 量「改之前」的基準。
- A、B 各插一塊 VLM 和托咪；M4b 需要第三塊。
- PC 一台，能用 SSH 連到每台節點。

## 工具

- `capture.sh`：在節點上跑，只讀資料，輸出寫在 tmpfs 的 `/tmp/run/batman/343-airtime/<label>/`。
  - 映像裡沒有 `timeout`，到時間後用 INT 停止 tcpdump。
  - 沒入網時拒絕執行（exit 2）。
- `analyze.py`：在 PC 上跑（`python3 -I`），把擷取結果換算成數字，並給出 PASS/FAIL。
  - 擷取不到任何語音封包算 FAIL。

## 步驟（每一項同時在 A、B、C 三台上跑，標籤要一樣）

| 項目 | 怎麼做 | 指令（每台） |
|---|---|---|
| M1 沒人講話 | 10 分鐘內都不要按 PTT | `sh capture.sh m1-idle 600` |
| M2 一人講話 | A 按住 PTT，對著托咪說話 50 秒 | `sh capture.sh m2-one-talker 60 <另一台的 IP>` |
| M3 重送次數 | 和 M2 同一份資料：`analyze.py` 的「frames per batman seqno」 | — |
| M4 對其他流量的影響 | 用 M2 的 ping 與 TQ 資料；再做一次兩人同時講（A、B 都按） | `sh capture.sh m4-two-talkers 60 <IP>` |
| M4b 兩組同時講 | A 在 talkgroup 1、B 在 talkgroup 2，同時講 50 秒 | `sh capture.sh m4b-two-groups 60 <IP>` |
| M5 延遲 | A、B 放在一起，旁邊用手機錄影。A 按 PTT 後說「一」，從錄影量出 A 的嘴到 B 喇叭出聲的時間差。多跳時改成 A、C | （不用腳本） |

把每台的 `/tmp/run/batman/343-airtime/` 複製回 PC，然後：

```
python3 -I analyze.py A/m2-one-talker B/m2-one-talker C/m2-one-talker
```

## 通過條件（設計 §12 的草稿，凍結前由擁有者確認）

- M1：每台 ≤ 1 pkt/s。
- M4：ping 掉包 ≤ 2%；任何 originator 的 TQ 都不能掉到 0 或從表中消失。
- M5：單跳 ≤ 400 ms，多跳 ≤ 600 ms。
- 結論：`analyze.py` 給出「每個碰撞範圍最多 N 台」。這個 N 寫回設計 §12，擁有者再依 N 決定 D1 要不要調整。

## 已知的限制（⚠️）

- 802.11s 加 LLC 的額外位元組（`RADIO_OVERHEAD` 36 B）是估計值。要更準，就用 monitor 模式擷取一次空中的封包來校正。
- 空中時間是用模型（`scripts/mesh-scale-model.py`）的多播公式算出來的，不是直接量 channel busy time。
- 2026-12-15 的檢查（節點 C，沒入網）：
  - radio 的 BPF 過濾式在節點上的 tcpdump 能編譯（`tcpdump -d`）；
  - `capture.sh` 在沒入網的節點上拒絕執行（rc 2）；
  - `analyze.py` 用合成的擷取檔測過三種情況：正常時 PASS；沒有語音時 FAIL（負對照）；閒置時 PASS；
  - 同一天晚上已在入網的 節點 A、節點 B 上跑過（單跳），結果見 #343 的留言。

## 2026-12-15 實機（節點 A + 節點 B，單跳）學到的事

結果記錄在 #343。下次量測前要先注意以下幾點：

0. **先確認能通話，再開始量。** 先做一次端到端：A 按 PTT，B 要聽得到。不通就停下來 debug，不要先量。
1. **兩台的 `eth0` 不能接在同一個有線網段。** 否則 batman 的 BLA 會把對方當成同一條 backbone 上的閘道，丟掉從 mesh 來的那份語音，語音就改走有線。`batctl bbt` 有列出對方，就是這個情況。量測時只保留一台接有線（拿來 SSH），其他台經 mesh 連進去。
2. **busybox 的 `ping` 間隔只吃整數秒。** IP ping 可能走有線，要看 HaLow 上的影響請用 `batctl ping <對方 MAC>`。
3. **要計 HID 中斷報告，用 `dd if=/dev/hidraw0 bs=4`，不要用 `hexdump`。** hexdump 會緩衝輸出，被 kill 時沒寫出的資料會不見，數字會偏少。
4. **openmanetd 的 debug 訊息不會進 logread。** 「log 裡看不到 PTT」不能當成沒偵測到的證據，要在對方節點用 tcpdump 數 RTP 封包。
5. **開始音只有一幀（20 ms）**，很容易漏聽，不能拿來判斷有沒有偵測到 PTT。
6. **出廠檢查不能只看托咪的紅燈。** 要用 `pttwatch` 確認 GPIO3 有跟著按放改變：有一塊板子紅燈會亮，但 GPIO3 永遠是 0。

## 工具

- `rtpsend/`：合成講話端（Go，只用 stdlib）。`-opk` 可以送真正的 Opus 幀（由 `opusgen` 產生）。編譯：`GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build`。
- `opusgen/gen.c`：用 libopus 產生 1 kHz／600 Hz 交替的測試音，格式是 48 kHz、20 ms 一幀、32 kb/s。編譯：`gcc gen.c -lopus -lm`。
- `pttwatch/`：每 20 ms 用 HIDIOCGINPUT 讀一次 GPIO，印出牆上時間，用來量「按下 PTT 到第一個封包」。
- `run343.sh`：兩台節點的量測總控，負責快照、推工具、執行、取回資料、清除。
- `bench-allow.nft`、`bench-bat0-only.nft`：測試時暫時用的規則，量完一定要刪掉，並且用 `nft -s list ruleset` 比對 md5，確認回到原狀。
