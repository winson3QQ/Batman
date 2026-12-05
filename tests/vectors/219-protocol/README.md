# 供裝協定測試向量(#219 / #254)

對應規格:`docs/design/219-protocol.md`(v0.7)與 `docs/design/219-protocol.cddl`。

| 檔案 | 用途 |
|---|---|
| `vectors.json` | 測試向量(固定金鑰、決定性簽章,可逐位元組重現) |
| `gen.py` | 產生 `vectors.json`(`cryptography` + `noiseprotocol` + `cbor2`) |
| `verify.py` | **用另一份實作**逐項驗證:Noise 用 `dissononce`、ECDSA / ECDH 用 `python-ecdsa`、HKDF 用標準庫 `hmac`、結構用 `pycddl` 對 CDDL 驗證 |
| `requirements.txt` | 產生與驗證時用的套件:整個相依閉包釘版本 + sha256(`--require-hashes`) |
| `verify_v2.py` | #255 v2 的部分(`node_cert` v2、`id/prove`),由 `verify.py` 呼叫;每項檢查的名稱以 `v2: ` 開頭,`ci-check.sh` 另外計數 |
| `ci-check.sh` | CI(`vectors-219`)與手動共用的閘門 |

## 使用

```
python -m venv venv && venv/bin/pip install --require-hashes --no-deps -r requirements.txt
venv/bin/python gen.py > vectors.json      # 重新產生(輸出應與 repo 內完全相同)
venv/bin/python verify.py vectors.json     # 271 項檢查(含負向測試;其中 68 項是 v2),全部 PASS 才算通過
PY=venv/bin/python bash ci-check.sh         # CI 同一道閘門:檢查數 >= 271(v2 >= 68)、gen.py 逐位元組重現、竄改向量必須被拒絕(v1、v2 各一)
```

## 涵蓋範圍

- 測試用的根憑證與 DAC(X.509 DER,決定性簽章);`node_cert` 與其兩個簽章
- HKDF:`psk_owner`、`psk_member`、`adv_owner`、`adv_member`
- Noise `NX`(未認領)與 `NXpsk0`(擁有者 PSK):三則訊息、交握雜湊、第一則傳輸訊息;**以 `dissononce` 重新跑一次交握,位元組必須完全相同**
- `auth/owner`、認領的 CheckMac(88 B 輸入與輸出)、`sig_enc`、`peers/challenge`
- COSE:`net_config`、`member_list`、`net_secrets` / `member_secrets`(含 ECDH 共享秘密、KDF context、CEK)、兩種邀請、加入申請、同意圖片
- SAS、QR 物件大小(三種圖片都在 QR version 25-L 的 1273 B 以內)
- GATT 框架切段與重組;CBOR 信封範例
- **v0.7**:file 後端身分(`sn`、`device_id = hex(sn)`、自簽 `dev:` 憑證)、`psk_replay`(雙方 ECDH、HKDF、`NXpsk0` 交握)、owner-op(`args_hash`、簽章與負向測試)、`op/nonce`、`claim/replay`、`reset` 的 `E_UNSUPPORTED` reason 9
- **v2(#255,`docs/design/255-608b-impl.md` §3)**,在 `vectors.json` 的 `v2` 一節,上面各節的內容沒有改:
  - `node_cert` v2 的兩種樣式:檔案樣式(鍵 1 2 4 6 7,自簽 `dev:` 憑證)與晶片樣式(鍵 1 2 7,開發根簽發的憑證,照 `feed/batman-prov/src/secert` 的格式由 Python 另外建一次;Go 的 `secert/vector_test.go` 確認兩邊逐位元組一致)。以鍵的組合分辨 v1 / 檔案 / 晶片。
  - 每條連線的證明 `id/prove`:輸入 `"batman-node-session-v1" ‖ h`、low-s;檔案樣式由憑證金鑰簽,晶片樣式由憑證擴充欄位裡的槽 0 金鑰簽。反例:high-s 的同一個簽章、另一條連線的簽章。
  - 認領回應用的序號 `claim_sn`:檔案樣式 = 節點 id;晶片樣式 = 晶片序號(不是節點 id;附上「用節點 id 算」的錯誤值)。
  - 帶晶片樣式的加入申請(離線驗證:只驗憑證與欄位組合)。
  - `negative`:一組必須被拒絕的 `node_cert`,每筆標明拒絕的類別(`fields` / `sn` / `profile` / `root-signature` / `sig-ecdh` / `static`)。
  - 這一節在換協定之前的產品上不會被接受(今天的 App 與對端工具都要求 `sig_static`);讀它的 Rust / Go 產品測試跟著換協定的那一輪進來。

## 注意

- 這些金鑰由固定字串導出,**不是秘密**,只能用於測試。
- 向量使用**正式版**的標籤與 prologue;開發版(`-dev` 後綴)的向量之後另外產生。
- 實作端(Rust `batman-proto`)應把 `vectors.json` 納入單元測試;`flynn/noise`(Go)的交叉驗證可在有 Go 的環境補做(規格 §12 Q8)。
