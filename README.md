# cellular-location

利用蜂窝网络邻居小区信息进行定位的库：设备上报服务小区与邻区（含 RSRP），
服务端查本地基站位置库、融合多个小区坐标估算位置与误差半径；本地未收录的小区
异步向外部位置服务补查并落库。代码从 eim-server 抽取（见 `NOTICE.md`），
完整设计见 `docs/design.md`。

License: GPLv2-only（见 `LICENSE`）。小区位置数据本身不在本仓库：
OpenCellID（CC BY-SA 4.0）与 Mozilla Location Service 最终导出（CC0）由使用者自行下载。

## 组件

| 包/命令 | 内容 |
|---|---|
| `location` | 核心：类型与接口、`Locate/LocateSession` 融合算法、历史邻区合并、离线文件合并清洗（`MergeFiles/ImportFiles`）、补查轮次（`Lookup.RunOnce`） |
| `beacondb` | beaconDB 单小区补查客户端（默认在上层业务开关下启用） |
| `cellocation` | cellocation 单小区补查客户端（仅 MCC 460） |
| `memorystore` | 不依赖数据库的内存存储实现，仅作示例与测试参考；生产环境按 `docs/schema.sql` 自行实现 `location.SiteStore` 等接口 |
| `cmd/merge-cells` | 离线合并命令行：多个 OpenCellID 列序 CSV/gzip → 一份清洗后的 gzip 成品 |
| `demo/` | 地图前端小 demo（抽取自 eim-webui 的 LocationMap）：静态页，见 `demo/README.md` |

## 核心用法

```go
store := memorystore.New() // 或你自己的 SiteStore + CellLookupStore 实现
ctx := context.Background()

// 1. 离线导入：按 MCC 整批替换，传入该 MCC 的完整分片。
paths, err := filepath.Glob("verdon/460/*/data.csv.gz")
if err != nil {
    return err
}
if _, err := location.ImportFiles(ctx, store, paths); err != nil {
    return err
}

// 2. 定位: 服务小区与邻区 + 可选同设备历史会话(借邻区)
network := &location.SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
rsrp, weakRSRP := -70, -90
cell := &location.SessionCell{
    LAC: 29956, CellID: 220473097, RSRP: &rsrp,
    Neighbors: []location.NeighborCell{{MCC: "460", MNC: "01", LAC: 29956, CellID: 100859424, RSRP: &weakRSRP}},
}
loc, err := location.LocateSession(ctx, store, startedAt, network, cell, history)
// loc.Basis: "cell" | "site" | "area" | ""; 无坐标时只有国家/运营商
```

发布分片须与同批次的 `verdon/SHA256SUMS` 一起使用。传入非分片文件时，由调用方确保它们覆盖待替换 MCC 的全部数据。

补查由业务侧定时调用 `location.NewLookup(store, sources, now).RunOnce(ctx)`，
把会话中未收录的小区逐个问外部服务（beaconDB 在前、cellocation 仅 460 在后），
结果落 `cell_lookup` 语义的存储；查不到 30 天后再问。

## 离线合并

```sh
go run ./cmd/merge-cells -merge-cells merged.csv.gz -cells-mcc 460,238,240 \
    ocid-460.csv.gz mls.csv.gz ocid2021-460.csv
```

## 数据源下载与清洗

原始数据下载到 `verdon/`，清洗方法见脚本（细节见 `docs/data.md`）：

```sh
scripts/download-data.sh   # OpenCellID 当前版 + 2021 快照镜像 + Mozilla 最终导出, 落到 verdon/
scripts/clean-data.sh      # 清洗全球原始文件 -> verdon/<mcc>/<mnc>/data.csv.gz
```
