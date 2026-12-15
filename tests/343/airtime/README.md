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
- 2026-12-15 的檢查（45d7，沒入網）：
  - radio 的 BPF 過濾式在節點上的 tcpdump 能編譯（`tcpdump -d`）；
  - `capture.sh` 在沒入網的節點上拒絕執行（rc 2）；
  - `analyze.py` 用合成的擷取檔測過三種情況：正常時 PASS；沒有語音時 FAIL（負對照）；閒置時 PASS；
  - **還沒在真正的入網節點上跑過。**
