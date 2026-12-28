# qsel：選字與補標點模型的自寫推論（#336）

桌面（0.2.19 起）的神經選字與補標點也由 qsel 執行：worker `0c-neural`（`worker.c`）取代 Python＋onnxruntime，見下面的「[桌面](#桌面qsel-v20c-neural)」。

手機的選字模型 q4x-b16（sequence-v2、D512、8 層）不經 onnxruntime，直接用 C 跑。目的是 iOS 鍵盤 77 MB 的上限：onnxruntime 載入時要多 34–45 MB 的 dirty 記憶體（MLAS prepack、arena），qsel 的權重全留在唯讀 mmap 的乾淨檔案頁，dirty 只剩每次呼叫的活化值，呼叫結束就釋放。

數值照 `model.onnx` 在 onnxruntime CPU（MatMulNBits accuracy_level 1，也就是 fp32 計算）的定義：每個 4-bit 權重還原成 `(q − 8) × scale` 再用 fp32 乘加。不換模型、不重新量化，品質評估過的就是這份權重。

## 檔案

| 檔案 | 用途 |
|---|---|
| `qsel.h`、`qsel.c` | 推論函式庫（C11＋pthreads；arm64 用 NEON，Apple 可選 Accelerate；Windows 經 `qsel_win.h` 改用 Win32 執行緒與檔案映射） |
| `qsel_dispatch.c`、`qsel_variant.h` | x86 把 `qsel.c` 編兩份（一般 C 與 AVX2＋FMA），依 CPU 選一份；`QSEL_NO_AVX2=1` 強制一般 C 版 |
| `worker.c` | 桌面 worker `0c-neural`（stdin／stdout 二進位協定） |
| `build_windows.cmd` | 在 Windows 以 MSVC 建 `0c-neural.exe`（`/MT` 靜態連結 C 執行階段） |
| `punct_parity.py` | 補標點模型跟 onnxruntime 逐值比對 |
| `qsel_convert.py` | `model.onnx`＋`model.onnx.data` → qsel 檔（需要 numpy、onnx；只讀圖，不跑模型） |
| `qsel_parity.py` | 跟 onnxruntime 逐值比對（fixtures、隨機合法輸入、錄下的手機請求）；`--prefix` 另外要求開前綴快取時逐位元相同 |
| `qsel_reference.py` | 從 qsel 檔做 float64 的參考計算，判斷差異是哪一邊造成的 |
| `qsel_test.py` | 不需要模型的測試：隨機小模型對 float64、執行緒數、打包輸入、前綴快取、壞檔與壞輸入 |
| `qsel_fuzz.py` | 對 sanitizer 版 `0c-neural` 做 fuzz：改壞的請求、隨機位元組、錯的動作碼（1／4 執行緒與前綴快取），以及改壞後重算 CRC 的模型檔；不需要模型 |
| `qsel_bench.c` | 量延遲、記憶體（smaps_rollup）與分數差的命令列程式，Linux 與 Android 都能跑；`-p` 開前綴快取 |

`make test-release` 會跑 `test`、`test-asan`、`fuzz` 三項（約 1 分鐘）。補標點模型沒有隨機小模型可用，fuzz 只涵蓋選字協定；補標點的請求由 `worker.c` 檢查長度與 id 範圍。

```sh
make -C platforms/neural/qsel test            # 輸出在 build/qsel/
make -C platforms/neural/qsel test-asan       # 同一份測試跑在 ASan＋UBSan 建置上（Linux）
make -C platforms/neural/qsel fuzz FUZZ_SECONDS=40   # sanitizer 版 0c-neural 的協定與模型檔 fuzz；失敗時輸入存在 build/qsel/asan/fuzz-failure/
make -C platforms/neural/qsel android NDK=~/Android/Sdk/ndk/27.1.12297006
make -C platforms/neural/qsel parity MODEL=<套件目錄> PREPARE=<models>/data/fixtures/sequence-prepare-v2/fixtures.json
```

## 檔案格式（qsel v1，little-endian）

一個 qsel 檔是 64 KiB 的檔頭區，後面**逐位元組接上 `model.onnx.data`**。所以資料段的 SHA-256 就是 manifest 裡 `model.onnx.data` 的雜湊，每個張量也保留匯出器給的 64 KiB 對齊位置。也可以只寫檔頭（`--header-only`，`data_offset` = 0），執行時另外 mmap 原本的 `model.onnx.data`。

| offset | 型別 | 內容 |
|---:|---|---|
| 0 | char[8] | `0CQSEL1\0` |
| 8 | u32 | 版本 1 |
| 12 | u32 | 檔頭位元組數（424 + 32 × 張量數） |
| 16 | u32 | 檔頭 CRC-32（計算時這 4 bytes 當 0） |
| 20 | u32 | 保留 0 |
| 24 | u64 | 資料段 offset（合併檔 65536；只有檔頭時 0） |
| 32 | u64 | 資料段長度 |
| 40 | u8[32] | 資料段 SHA-256（轉檔時記下，執行時不驗；雜湊由宿主照 manifest 驗） |
| 72 | u8[32] | `model.onnx` 的 SHA-256 |
| 104 | u32×12 | hidden、layers、heads、head_dim、inter、vocab、bases、tones、types、out_ids 數、block（16）、讀音的 type 值（1） |
| 152 | f32×2 | LayerNorm eps、注意力縮放（1/√64） |
| 160 | f32×64 | 旋轉位置的 inv_freq（用前 head_dim/2 個） |
| 416 | u32×2 | 張量數、保留 |
| 424 | 32 B × n | 張量表：u32 slot、u32 dtype（1 = f32、2 = 4-bit block 16、3 = i64）、u32 rows、u32 cols、u64 資料段內 offset、u64 長度 |

slot：0 輸入嵌入 norm、1 final norm、2 head dense（f32 [512,512]）、3 head norm、4 輸入嵌入（f32 [27865,512]）、5 base、6 tone、7 type 嵌入、8 out_ids、9 輸出 bias、10／11 輸出層 4-bit／scale；第 l 層從 16 + 16l 起：0 attn norm（第 0 層沒有）、1 mlp norm、2–13 為 q、k、v、o、up（gate 與 up 合併，[1536,512]）、down 的 4-bit 與 scale。

- 4-bit 矩陣照 MatMulNBits 原樣：`[N][K/16][8 bytes]`，第 j 個 byte 的低 4 位是區塊第 2j 個元素、高 4 位是第 2j+1 個；scale 另存 `[N][K/16]` f32；沒有 zero point（固定 8）。每一列在檔案裡連續，kernel 一次讀 8 列還原成 fp32，所以不需要重排。K 必須是 32 的倍數（NEON 一次還原兩個區塊）。
- 轉檔工具只接受它認得的圖：比對整張圖的 op 數量、每層的接法（pre-norm、第 0 層沒有 attn norm、只有 q／k 做旋轉、GEGLU、殘差）、常數（eps、縮放、√2、遮罩填值）與 MatMulNBits 屬性（4 bits、block 16、沒有 zero point、accuracy_level 0／1）。不認得就拒絕，不猜。
- 權重為什麼是乾淨頁：整個檔案 `mmap(PROT_READ, MAP_SHARED)`，程式從不寫入，也不複製或 prepack；每次呼叫把需要的 8 列 4-bit 權重還原到每個執行緒 24 KB 的暫存，用完即丟。輸入嵌入表 57 MB 只讀到用到的列（`MADV_RANDOM`，不預讀）。這些頁不算 iOS 的 phys_footprint，記憶體吃緊時系統可以直接丟掉再讀回。

## C API

```c
int  qsel_open(const char *path, const char *data_path /* NULL＝合併檔 */, int threads, qsel_model **out);
void qsel_close(qsel_model *m);
int  qsel_score(qsel_model *m, const qsel_inputs *in, float *scores);            /* 九個張量 → R 個分數 */
int  qsel_score_packed(qsel_model *m, const void *buf, size_t len,                /* APP mobile/neural Pack 的位元組 */
                       float *scores, size_t cap, size_t *n);
size_t qsel_workspace_bytes(const qsel_model *m, int64_t L, int64_t P, int64_t R, int64_t N);
void qsel_release_pages(qsel_model *m);                                           /* 記憶體警告時丟掉常駐的檔案頁與前綴快取 */
int  qsel_set_prefix_cache(qsel_model *m, int max_rows);                          /* 沿用上一次呼叫的共同前綴；0＝關（預設） */
void qsel_prefix_info(qsel_model *m, int *reused, int *kept, size_t *bytes);      /* 上一次沿用幾列、快取幾列、幾 bytes */
const char *qsel_strerror(int code);
```

- 輸入、輸出跟 `model.onnx` 相同；`qsel_score_packed` 直接吃 Go 核心交給宿主的位元組（`neural.Inputs.Pack`），Swift／Kotlin 不用再拆成張量。
- 每次呼叫配置一次工作區，回傳前釋放。注意力的 Q、K 與 MLP 暫存共用空間。選字模型完成最後一層後，詞表投影重用已結束的暫存區，保留輸入向量和矩陣乘法需要的空間。`qsel_workspace_bytes` 回報遮罩全開時的工作區上界，不含前綴快取。
- `qsel_open` 不讀權重，只驗檔頭與張量表，毫秒內完成；所以記憶體不足時可以直接 `qsel_close`，之後再開。
- 同一個 handle 一次跑一個呼叫（內部有 mutex）；執行緒在 `qsel_open` 建立，呼叫之間睡著。分數與執行緒數無關（逐位元相同）。
- 最後一層保留所有列的 key、value，完成前綴快取寫入後，從最小的 `proj_pos` 開始算注意力輸出和 MLP。投影可以重複或未排序。關閉快取時這項最佳化仍生效。補標點要投影每一列，所以整層照算。
- arm64 的 NEON 核心讓 Q、K、V 共用一次派工。Q4 解碼時查表取得 −8 到 7 的精確 binary16 表示，轉回 fp32 才乘區塊的縮放值。
- 輸入超出範圍（id、base、tone、type、proj_pos、target）回 `QSEL_EINPUT`，不讀界外。

## 前綴快取

打字時同一句的請求，開頭的「BOS、前文、SEP、最後一個音節之前的讀音」都一樣，只有最後一個音節與候選樹在變。模型每一列只看遮罩允許的列，APP 的遮罩又只讓每一列看自己和前面的列，所以開頭這段每一層的 key／value 跟後面無關，可以留給下一次用。

- `qsel_set_prefix_cache(m, max_rows)` 打開後，每次只保留最早投影位置之前、最多 `max_rows` 列的 key、value、輸入與遮罩。完整候選樹仍參與本次評分，下一鍵重用共同前綴。
- 沿用的條件只看輸入，不靠呼叫端保證：前綴每一列的五個輸入相同、遮罩在前綴內相同、兩次呼叫裡都不看前綴之後的列、而且至少看一列（整列遮掉的列要平均全部 L 列）。要投影的列不沿用（快取不存輸出），所以沿用的列數不超過最小的 `proj_pos`。
- 分數跟不開快取逐位元相同：每一列的運算順序不因同一塊裡有哪些列而變（矩陣乘法每列各佔一個 lane，注意力、LayerNorm 各列獨立）。Accelerate 的 sgemm 不保證列數不同時分塊一樣，那邊只保證在捨入誤差內。
- 記憶體：每列 層數 × 2 × hidden × 4 bytes（q4x-b16 是 32 KiB），加上輸入與遮罩。呼叫之間一直佔著，下一次呼叫會縮到這次留下的列數；`qsel_release_pages` 與 `max_rows` 0 會釋放。
- 快取放在 handle 裡，由同一個 mutex 保護；兩個執行緒在同一個 handle 上交錯算不同句子只是互相換掉前綴，結果仍正確。
- 量測（#336，2026-11-25）：APP 核心照手機節奏打字錄下的 740 次請求（10 句連打、前文累積到 64 字的 146 次，與 Common Voice 60 句每 3 句清前文的 594 次），相鄰請求共同前綴占全部列的 57%。M127F 2 threads：p50 131→83 ms、p95 347→238 ms、平均 161→102 ms；`max_rows` 100 時快取最多 3.1 MB，取樣的 Private Dirty 尖峰 6.3→9.0 MB。不開快取的分數跟改動前逐位元相同，開了也相同（x86、M127F、M1 NEON）；Accelerate 版相差最多 1.1e-5（相對 9.4e-7），對 float64 的最大差不變。

## 桌面（qsel v2、v3 與 0c-neural）

Windows 的低記憶體通知與 macOS 的記憶體壓力警告一到，worker 就停用並釋放前綴快取，閒置等下一鍵時也一樣；正在算的那一次會先算完（快取跟推論共用 handle 的鎖）。macOS 回到正常、Windows 到高記憶體通知（低門檻的三倍）才開回，下一鍵重新建立。這不會縮短 64 字前文，也不會強制清除唯讀權重頁。沒有通知可用時沿用啟動設定。`make test` 另建 `0c-neural-test`（`QSEL_WORKER_TEST`），從 socket 注入通知並以動作 3 讀回快取狀態，驗證閒置釋放、壓力下評分與解除後重建；只定義 `QSEL_WORKER_INFO` 時保留平台通知、只多動作 3，用來在真機觸發系統通知驗證。

桌面的兩個模型是 fp32 的 `model.onnx`（Hugging Face 公開版）：選字 sequence-v2 decoder 與補標點的雙向 encoder，都是 8 層、D512。`cmd/0c-qsel` 根據計算圖辨識模型種類，預設將選字轉成 qsel v3、補標點轉成 qsel v2。兩種格式都把線性層從 ONNX MatMul 的 [K,N] 轉成 [N][K]。轉檔器只接受認得的圖（運算子數量、每層接法、常數），不認得就拒絕；同一個 `model.onnx` 以相同格式轉檔會得到相同的位元組，打包與本機下載後轉出的檔案可以直接比對雜湊。

**檔案格式（qsel v2）：** 檔頭與 v1 相同（版本欄位為 2），差別：

- offset 20 是模型種類：0 選字、1 補標點。
- 資料段是轉檔器自己寫的（不是 `model.onnx.data`），從 65536 開始，每個張量對齊 4096；資料段 SHA-256 在轉檔時算好記在檔頭，宿主啟動時重算核對。offset 72 是來源 `model.onnx` 的 SHA-256，等於套件 manifest 的 `files["model.onnx"]`。
- dtype 只有 1（f32）與 3（i64）。選字的輸出層與輸入嵌入共用（tied），張量表裡兩個 slot 指向同一段。
- 補標點另有 slot 12–15：分類頭第一層 dense 的權重與 bias、第二層的權重與 bias（類別數＝第二層的列數）。

**桌面選字模型（qsel v3）**

選字的六個線性層（q、k、v、o、up、down）改用 binary16，輸入嵌入與輸出層共用的表改用 int16 加每列一個 fp32 縮放值。其餘張量維持原格式。補標點固定使用 v2。

精簡權重會改變分數，分數接近時可能影響排序。套件需搭配支援 v3 的服務和 worker。若需比對舊格式，可用 `0c-qsel -compact=false -model select/model.onnx -out select/model.qsel` 產生 v2 選字檔。完整套件見[打包方式](../README.md)。

**v2 計算：** x86 的 AVX2＋FMA 版本與一般 C 版各編一份，由 `qsel_dispatch.c` 依 CPU（含作業系統是否保存 YMM）選用；arm64 用 NEON。fp32 乘加，矩陣乘法每 128 個 k 分段累加。跟 onnxruntime 對拍（`qsel_parity.py`、`punct_parity.py`）：選字分數最大差約 1e-4、排序相同；補標點機率最大差約 3e-6、決定相同。Windows（MSVC）、macOS（arm64 NEON、x86_64）與 Linux（GCC）的輸出對同一批錄下的真實請求相差 2.1e-5 以內、首選相同。

**worker 協定**（`worker.c` 開頭有完整說明）：`0c-neural --model <model.qsel> --threads <1–8> [--prefix-rows <0–4096>]`；stdin／stdout 上 u32 長度＋內容的框架。啟動並暖機後送 88 bytes 的就緒框架（`0CNEURAL`、協定版本、種類、類別數、是否 AVX2、檔頭記的兩個 SHA-256）；請求 `u32 序號 u8 動作`，動作 1 是選字（`qsel_score_packed` 的打包輸入）、2 是補標點（token ids）；回覆帶同一個序號與狀態。輸入不合法只回 `QSEL_EINPUT`、繼續服務；stdin 關閉就結束。輸入組裝與補標點分窗在 Go 端（`internal/neural`）。

**建置：**

| 平台 | 指令 | 備註 |
|---|---|---|
| Linux | `make -C platforms/neural/qsel BUILD=<目錄> <目錄>/0c-neural`（頂層 `make build-neural`） | 動態連結 glibc，與 0c-server 在同一台建（需要的 glibc 版本相同） |
| macOS | 同上；Intel 版在 Apple Silicon 上加 `CC='cc -arch x86_64' ARCH=x86_64-apple-darwin` | 最低版本跟 App 一樣是 13.0（`MACOSX_MIN`；不指定時會是建置機的系統版本）；跟 App 內其他 Mach-O 一起簽章，hardened runtime 不需要 entitlement |
| Windows | `platforms\neural\qsel\build_windows.cmd <目錄>` | MSVC x64（`/std:c11 /experimental:c11atomics /MT`），只依賴 `KERNEL32.dll`；Windows 路徑以 UTF-8 經 `wmain` 傳入，使用者目錄有中文也能開 |

`scripts/prepare_neural.py` 把對應平台的 worker 與轉好的 `model.qsel` 放進套件的 `neural/`，見 [../README.md](../README.md)。

## 跟 onnxruntime 的差別

- 計算順序不同：矩陣乘法每 128 個 k 分段累加；LayerNorm 的平均與變異數用 double 兩段算；每個分數的最後加總用 double。對 float64 參考計算，qsel 的誤差比 onnxruntime 小（量測見 #336）。
- 遮罩外的注意力不算（onnxruntime 加上 float32 最小值後 exp 為 0，結果相同）；整列都遮掉時照 onnxruntime 平均所有位置。
- arm64 的 exp 與 erf 用向量近似（exp 1.4 ulp 內、erf 1.8e-7 內），GELU 的誤差和 libm 相同等級；其他平台用 libm。
- 結果與執行緒數無關；onnxruntime 也是如此。
