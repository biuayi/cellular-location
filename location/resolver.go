// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md
package location

import (
	"context"
	"maps"
	"time"
)

// SiteStore 是按一次会话的候选小区查位置数据所需的存储接口
type SiteStore interface {
	// CellSites 查一批小区的位置, 含外部补查命中的, 导入数据优先
	CellSites(ctx context.Context, keys []CellKey) (map[CellKey]CellSite, error)
	// CellSitesByCellID 不看 lac 按小区号找唯一一条
	CellSitesByCellID(ctx context.Context, keys []CellKey) (map[CellKey]CellSite, error)
	// CellAreas 查一批位置区已收录小区的中心与半径
	CellAreas(ctx context.Context, keys []AreaKey) (map[AreaKey]AreaSpread, error)
	// CellSitesOf 查一批基站在所给位置区已收录扇区的中心与半径
	CellSitesOf(ctx context.Context, keys []SiteKey) (map[SiteKey]AreaSpread, error)
	// CellSitesMoved 查一批基站在所给位置区以外已收录扇区的中心与半径
	CellSitesMoved(ctx context.Context, keys []SiteKey) (map[SiteKey]AreaSpread, error)
}

// BuildKnown 为一次会话(邻区已按 WithHistory 合并)取齐定位所需的存储数据
func BuildKnown(ctx context.Context, store SiteStore, n *SessionNetwork, c *SessionCell) (Known, error) {
	keys := Keys(n, c)
	sites, err := store.CellSites(ctx, keys)
	if err != nil {
		return Known{}, err
	}
	// 只按小区号找到唯一一条的也算按小区命中
	byID, err := store.CellSitesByCellID(ctx, UnmatchedLTE(keys, sites))
	if err != nil {
		return Known{}, err
	}
	maps.Copy(sites, byID)
	bases, err := store.CellSitesOf(ctx, Sites(n, c))
	if err != nil {
		return Known{}, err
	}
	moved, err := store.CellSitesMoved(ctx, Sites(n, c))
	if err != nil {
		return Known{}, err
	}
	areas, err := store.CellAreas(ctx, Areas(n, c))
	if err != nil {
		return Known{}, err
	}
	return Known{Sites: sites, Bases: bases, Moved: moved, Areas: areas}, nil
}

// LocateSession 先按 WithHistory 借历史邻区, 并入存储数据后算一次会话的位置
func LocateSession(ctx context.Context, store SiteStore, at time.Time, n *SessionNetwork, c *SessionCell, history []DeviceSession) (*Location, error) {
	if n != nil && c != nil {
		merged := WithHistory(at, *n, *c, history)
		c = &merged
	}
	known, err := BuildKnown(ctx, store, n, c)
	if err != nil {
		return nil, err
	}
	return Locate(n, c, known), nil
}
