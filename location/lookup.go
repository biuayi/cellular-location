// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md

package location

import (
	"context"
	"time"
)

const (
	// lookupBatch 是一轮最多问的小区数
	lookupBatch = 50
	// lookupRetry 是查不到的小区再问的间隔, 外部服务的数据靠贡献慢慢增长
	lookupRetry = 30 * 24 * time.Hour
	// lookupPace 是相邻两次询问的最小间隔
	lookupPace = time.Second
)

// Source 是一个外部位置服务; MCC 非 0 时只问这个国家的小区, PerRound 非 0 时一轮最多问这么多次
type Source struct {
	Locator  CellLocator
	MCC      int
	PerRound int
}

// Lookup 把拨号记录里导入数据查不到的小区拿去外部位置服务逐个问, 结果存库后不再问
type Lookup struct {
	store   CellLookupStore
	sources func() []Source
	now     func() time.Time
	pace    time.Duration
}

// NewLookup 组装外部小区查询, 一个小区按 sources 的顺序问, 前一个查不到才问下一个
func NewLookup(store CellLookupStore, sources func() []Source, now func() time.Time) *Lookup {
	return &Lookup{store: store, sources: sources, now: now, pace: lookupPace}
}

// RunOnce 问一轮; 外部服务出错或要问的服务这一轮次数用完即停, 没问到的下一轮再问; 没有服务能问的小区记为查不到
func (l *Lookup) RunOnce(ctx context.Context) error {
	sources := l.sources()
	asked := make([]int, len(sources))
	keys, err := l.store.PendingCellLookups(ctx, l.now().Add(-lookupRetry), lookupBatch, sharedNetworks)
	if err != nil {
		return err
	}
	for i, key := range keys {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(l.pace):
			}
		}
		var result *CellSite
		for j, s := range sources {
			if s.MCC != 0 && s.MCC != key.MCC {
				continue
			}
			if s.PerRound != 0 && asked[j] == s.PerRound {
				return nil
			}
			asked[j]++
			site, found, err := s.Locator.LocateCell(ctx, key)
			if err != nil {
				return err
			}
			if found {
				result = &site
				break
			}
		}
		if err := l.store.RecordCellLookup(ctx, key, result, l.now()); err != nil {
			return err
		}
	}
	return nil
}
