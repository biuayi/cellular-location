# NOTICE

本项目代码从 eim-server（`internal/application/location`、`internal/beacondb`、
`internal/cellocation`、`internal/store/cells.go` 及迁移 000021/000022）抽取整理，
按 GNU GPLv2（仅 v2）授权，见 `LICENSE`。

## 数据与第三方服务（不随本项目分发）

- **小区位置数据本身不在本仓库内**。使用者自行下载：
  - OpenCellID 数据集，CC BY-SA 4.0（https://opencellid.org/）；
  - Mozilla Location Service 最终导出，CC0；
  - 混入上述数据后分发数据时，须遵守各数据源的相应授权与署名要求。
- `location/mccmnc/countries.csv`、`operators.csv` 整理自英文维基百科，
  按 CC BY-SA 4.0 提供，详见该目录的 `NOTICE.md`。
- beaconDB 与 cellocation 为第三方在线服务，本项目只是其客户端适配器；
  使用须遵守各服务方的条款与配额约定，与本项目无关。

## 位置精度声明

定位结果 `range_m` 为未经已知位置设备标定的估计值，见 `docs/design.md`。
