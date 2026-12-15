# 数据源下载与清洗

原始输入需另行下载，默认保存在 `verdon/`（不提交到 Git）；仓库随附按 MCC/MNC 拆分的清洗成品 `verdon/<mcc>/<mnc>/data.csv.gz`。
自动化入口：`scripts/download-data.sh`（下载）、`scripts/clean-data.sh`（合并清洗）。
数据源均为全球地址；覆盖范围默认 MCC 460（中国）、238（丹麦）、240（瑞典），
在清洗阶段用 `-cells-mcc`/脚本参数筛选（`MCCS` 环境变量只影响快照与 MLS 落盘筛选）。

## 数据源清单

| 文件（verdon/） | 来源 | 授权 | 说明 |
|---|---|---|---|
| `cell_towers.csv.gz` | OpenCellID 全球版，每日生成、只保留近 18 个月观测 | CC BY-SA 4.0 | 需 API Token：`OPENCELLID_TOKEN` 或 `~/.opencellid.token`；每文件每天限下载 2 次；清洗时按所选 MCC 筛选 |
| `ocid2021-snapshot.csv.gz` | OpenCellID 2021 快照的公开镜像（ClickHouse 文档数据集），流式解压后只保留所选 MCC 与 GSM/LTE/NR | CC BY-SA 4.0 | 原文件约 686MB，不整存；补历史小区 |
| `mls-final.csv.gz` | Mozilla Location Service 最终导出，流式解压后只保留所选 MCC 与 GSM/LTE/NR | CC0 | 原文件约 300MB，不整存；MLS 已停更，最终导出即定版 |
| `<mcc>/<mnc>/data.csv.gz` | 上述文件经 `scripts/clean-data.sh` 清洗后按 MCC/MNC 拆分的成品，如 `verdon/460/1/data.csv.gz` | 随各源授权 | 导入库的输入；同批输入结果确定、可重复生成；目录名中的 mnc 按数据原值（不补前导零） |

下载地址：

- OpenCellID（全球）：`https://opencellid.org/ocid/downloads?token=<TOKEN>&type=full&file=cell_towers.csv.gz`
- 2021 快照镜像：`https://datasets-documentation.s3.amazonaws.com/cell_towers/cell_towers.csv.xz`
- Mozilla：`https://d2koia3g127518.cloudfront.net/final_export/MLS-full-cell-export-final.csv.gz`

Token 不入库：脚本从环境变量或用户目录的 token 文件读取，从不写入仓库。

## 文件格式

三源同为 OpenCellID 列序 CSV（MLS 与 OpenCellID 格式一致、互补重叠很少）：

```
radio,mcc,net,area,cell,unit,lon,lat,range,samples,changeable,created,updated,averageSignal
```

历史快照的差异由 `location` 包的解析层兼容：制式字段可带引号，`created/updated`
可以是 Unix 秒或 UTC 文本「年-月-日 时:分:秒」。

## 清洗方法

`scripts/clean-data.sh` 调用 `cmd/merge-cells`（即 `location.MergeFiles`），对
全球原始文件先按 (mcc,mnc) 切片，再逐个 (mcc,mnc) 合并各源切片并清洗，输出 `verdon/<mcc>/<mnc>/data.csv.gz`（不再生成合并大文件）：

1. 只收 GSM/LTE/NR 行，脚本参数可限定所处理 MCC（缺省全球全部）；
2. 同一小区多来源时保留 `updated` 较新者（相同取后加入者），冲突只采用最新数据；
3. 规则一（仅 LTE/NR）：同一 MCC+MNC 下同一 `cell_id` 出现在多个位置区时只留最新一条；
4. 规则二：以近 5 年更新过的小区在各位置区的中心为参照，离中心超过 100 km 的旧小区丢弃。

`-cells-asof YYYY-MM-DD` 指定判断「近 5 年」的基准日期，缺省为当天（UTC）。
成品按 MCC、制式、MNC、位置区、小区号排序，同一批输入与基准日期结果逐字节相同。

清洗后用 `location.ImportFiles` 按 MCC 整批替换导入 `cell_location`（见 `docs/schema.sql`）。

## 构建与校验

`scripts/clean-data.sh` 要求三份源文件齐备。它先在临时目录生成并核验分片，再切换成品目录。
不带参数时全量重建，不保留过期分片；指定 MCC 时只重建指定范围，其他分片必须匹配上次的清单。
失败批次不会发布。请勿对同一个输出目录同时运行多次下载或清洗。

```sh
scripts/download-data.sh
scripts/clean-data.sh               # 全量清洗
# scripts/clean-data.sh 460         # 仅重新生成 MCC 460
```

`verdon/SHA256SUMS` 的路径相对于 `verdon/`。仅检验仓库随附的分片，不需要先下载源文件：

```sh
(
    cd verdon || exit 1
    awk '$2 ~ /^[0-9]+\/[0-9]+\/data\.csv\.gz$/ { print }' SHA256SUMS |
        sha256sum --check --strict
)
```

导入时，`location.ImportFiles` 按 MCC 整批替换，须传入清单列出的该 MCC 的全部分片。
复现某一批次需原批次实际使用的输入文件和 UTC 基准日期（通过 `CELLS_ASOF` 指定）。
局部构建保留未请求范围的原分片；新清单中的源文件摘要只记录本次输入，不代表所有保留分片均从这些输入生成。
