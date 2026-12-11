// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md
package location

import (
	"context"
	"time"
)

// SessionNetwork 是拨通时注册的网络
type SessionNetwork struct {
	RAT string
	MCC string
	MNC string
}

// SessionCell 是拨通时的服务小区与邻区, 服务小区的 MCC、MNC 与制式取所在会话的 Network
type SessionCell struct {
	LAC    int
	CellID int64
	RSRP   *int
	// Neighbors 为 nil 表示没报
	Neighbors []NeighborCell
}

// NeighborCell 是一个邻区
type NeighborCell struct {
	MCC    string `json:"mcc"`
	MNC    string `json:"mnc"`
	LAC    int    `json:"lac"`
	CellID int64  `json:"cell_id"`
	RSRP   *int   `json:"rsrp"`
}

// DeviceSession 是一次拨号会话中定位计算用到的部分
type DeviceSession struct {
	StartedAt time.Time
	Network   *SessionNetwork
	Cell      *SessionCell
}

// CellKey 标识基站位置数据里的一个小区; MCC 与 MNC 按数值, OpenCellID 不区分 MNC 的前导零;
// NR 的 CellID 是 36 位 NCI(可达 2^36-1, 超过 LTE ECI 的 28 位范围)
type CellKey struct {
	RAT      string
	MCC, MNC int
	LAC      int
	CellID   int64
}

// CellSite 是一个小区的位置与覆盖半径
type CellSite struct {
	Lat, Lon float64
	RangeM   int
}

// SharedNetwork 是与 MCC、MNC 共用基站的另一家运营商: 同一个小区在两家编号下的位置区与小区号相同, 适用 LTE 与 NR
type SharedNetwork struct {
	MCC, MNC, Partner int
}

// AreaKey 标识一个位置区: 制式、MCC、MNC 与 lac(LTE 为 tac)
type AreaKey struct {
	RAT           string
	MCC, MNC, LAC int
}

// SiteKey 标识一个 LTE 基站: 所在位置区与基站号(cell_id 右移 8 位); 基站号在运营商内不唯一, 所以连位置区一起
type SiteKey struct {
	AreaKey
	ENB int64
}

// AreaSpread 是一组已收录小区(一个位置区或一个基站的扇区)的中心点, 与从中心点盖住全部小区覆盖范围的半径
type AreaSpread struct {
	Lat, Lon float64
	RangeM   int
}

// CellSiteRow 是导入的一个小区
type CellSiteRow struct {
	CellKey
	CellSite
}

// CellSiteStore 维护离线导入的小区位置数据
type CellSiteStore interface {
	// ReplaceCellSites 在一个事务里删掉这个 MCC 的全部小区再写入 rows
	ReplaceCellSites(ctx context.Context, mcc int, rows []CellSiteRow) error
}

// CellLocator 向外部的小区位置服务按单个小区查位置; 查不到回 found 为假, 出错或超时回 error
type CellLocator interface {
	LocateCell(ctx context.Context, key CellKey) (site CellSite, found bool, err error)
}

// CellLookupStore 记外部位置服务按单个小区查到与查不到的结果
type CellLookupStore interface {
	// PendingCellLookups 列出会话里的服务小区与邻区中导入数据查不到、没问过或上次查不到早于 retryBefore 的, 至多 limit 个;
	// LTE 服务小区问过且查不到时, 再列出它在 shared 里共用基站的另一家编号下的同一小区
	PendingCellLookups(ctx context.Context, retryBefore time.Time, limit int, shared []SharedNetwork) ([]CellKey, error)
	// RecordCellLookup 记下一个小区的查询结果, site 为 nil 表示查不到
	RecordCellLookup(ctx context.Context, key CellKey, site *CellSite, at time.Time) error
}
