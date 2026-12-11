# verdon — 数据源与清洗成品

本目录存放下载的原始数据源与清洗成品（生成与复现方法见 `docs/data.md`、`scripts/`）。

## 文件

| 文件 | 状态 | 说明 |
|---|---|---|
| `cell_towers.csv.gz` | 已下载 | OpenCellID 全球版原始文件（约 115MB）；体积大，不入 git（见 `.gitignore`），校验值见 `SHA256SUMS` |
| `ocid2021-snapshot.csv.gz` | 已下载 | 2021 快照镜像流式筛选（GSM/LTE/NR、默认 MCC）后的文件；不入 git，校验值见 `SHA256SUMS` |
| `mls-final.csv.gz` | 未取到 | Mozilla 最终导出全球文件本次未能下载（运行环境 TLS 连接中断）；脚本地址已保留，网络可达时重跑 `scripts/download-data.sh` 即得 |
| `<mcc>/<mnc>/data.csv.gz` | 已生成（入 git） | `scripts/clean-data.sh` 清洗全球原始文件后按 MCC/MNC 拆分的成品（如 `460/1/data.csv.gz`）；不再有 `merged.csv.gz` |

原始文件不入 git 的原因：全球原始文件单个可超过 100MB，超过托管方单文件限制；
清洗后再按 MCC/MNC 拆分则每个文件远小于此，故拆分成品入 git；
`SHA256SUMS` 记录本次落盘文件与拆分成品的校验值。

## 复现

```sh
scripts/download-data.sh   # 全球地址下载到本目录(需 OPENCELLID_TOKEN 或 ~/.opencellid.token)
scripts/clean-data.sh      # 清洗 -> <mcc>/<mnc>/data.csv.gz
sha256sum -c verdon/SHA256SUMS  # 与 SHA256SUMS 比对
```
