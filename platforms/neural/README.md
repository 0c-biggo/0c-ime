# 神經選字與補標點

0.2.19 起，`0c-server` 透過 [0c-neural](qsel/README.md) 執行兩個模型。神經選字預設開啟，補標點為 Beta、預設關閉。未安裝模型或推論逾時時，統計引擎仍能選字。

0.9.4 起，桌面版預設將選字權重轉成 qsel v3，補標點維持 FP32 v2。若需建立舊格式的選字套件，產生、檢查和打包時都加上 `--fp32-select`。直接使用 `0c-qsel` 時可指定 `-compact=false`。

## 使用 Release 的模型

解開同版原始碼和模型 tarball，或在 Git 工作目錄執行 `make assets`。模型 tarball 保留上游的 `model.onnx`，建置時由 Go 轉成推論使用的 `model.qsel`。原始權重與字典的配對方式見[模型說明](../../models/README.md)。

以下在 Linux x86-64 的原始碼根目錄執行，需要 Go、C11 編譯器、Make 與 Python 3。提供本機的 `--models models` 即可離線準備兩個模型，輸出目錄須尚未存在。

```sh
python3 scripts/prepare_neural.py --platform linux-amd64 \
  --dictionary assets/data --models models --out build/neural-linux-amd64
N="$PWD/build/neural-linux-amd64"
ZUIN_TEST_NEURAL_WORKER="$N/0c-neural" ZUIN_TEST_NEURAL_PACKAGE="$N/select" \
  ZUIN_TEST_PUNCT_PACKAGE="$N/punct" go test -count=1 ./internal/neural
```

`prepare_neural.py` 核對權重、模型的配對資訊與推論程式的架構和原始碼雜湊。省略 `--models` 時先查快取，缺檔才從 Hugging Face 下載。換字典或模型時須重新產生整個目錄。

要單獨轉檔，可使用 `go run ./cmd/0c-qsel -model models/select/model.onnx -out build/model.qsel`。轉檔器核對計算圖，並在檔頭記錄來源與資料段的 SHA-256。推論程式使用 fp32 權重，不需要 Python 或 ONNX Runtime。`requirements.txt` 供開發時比對推論結果使用。

## 平台打包

- [Linux 系統安裝](../linux-system/README.md) 的 `make build` 會建置推論程式，`make install` 將它裝在引擎旁。從設定程式下載的模型會自動轉檔。
- 完整套件以 `--neural` 將準備好的目錄交給平台打包工具，`--data` 使用同一份字典。Linux arm64 使用 `--platform linux-arm64`。macOS 在 Apple Silicon 上建置，使用 `macos-arm64` 或 `macos-amd64`。
- Windows 在 x64 建置機執行 `platforms\neural\qsel\build_windows.cmd build\windows`，再以 `--platform windows-amd64 --worker build\windows\0c-neural.exe` 指定該執行檔。
