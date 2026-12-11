// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 的 store/cells.go 抽取语义, 改为不依赖数据库的内存实现, 供示例与测试使用
package memorystore

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/biuayi/cellular-location/location"
)

type lookupRecord struct {
	site      *location.CellSite
	checkedAt time.Time
}

// SessionRecord 是一次会话的待查小区来源
type SessionRecord struct {
	StartedAt time.Time
	Network   *location.SessionNetwork
	Cell      *location.SessionCell
}

// Store 内存版小区位置存储, 同时实现导入替换、补查队列与定位查表接口
type Store struct {
	mu       sync.Mutex
	imported map[location.CellKey]location.CellSite
	lookups  map[location.CellKey]lookupRecord
	sessions []SessionRecord
}

func New() *Store {
	return &Store{
		imported: map[location.CellKey]location.CellSite{},
		lookups:  map[location.CellKey]lookupRecord{},
	}
}

// AddSession 记下一条会话, 供 PendingCellLookups 收集待查小区
func (s *Store) AddSession(r SessionRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = append(s.sessions, r)
}

// ReplaceCellSites 按 MCC 整批替换导入数据
func (s *Store) ReplaceCellSites(_ context.Context, mcc int, rows []location.CellSiteRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.imported {
		if k.MCC == mcc {
			delete(s.imported, k)
		}
	}
	for _, r := range rows {
		s.imported[r.CellKey] = r.CellSite
	}
	return nil
}

// CellSites 查一批小区, 导入数据优先于补查命中
func (s *Store) CellSites(_ context.Context, keys []location.CellKey) (map[location.CellKey]location.CellSite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[location.CellKey]location.CellSite{}
	for _, k := range keys {
		if site, ok := s.imported[k]; ok {
			out[k] = site
		} else if rec, ok := s.lookups[k]; ok && rec.site != nil {
			out[k] = *rec.site
		}
	}
	return out, nil
}

// CellSitesByCellID 不看 lac 在导入数据里找, 同制式、MCC、MNC 下恰好一条时以传入的键给出
func (s *Store) CellSitesByCellID(_ context.Context, keys []location.CellKey) (map[location.CellKey]location.CellSite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[location.CellKey]location.CellSite{}
	for _, k := range keys {
		var found *location.CellSite
		n := 0
		for key, site := range s.imported {
			if key.RAT == k.RAT && key.MCC == k.MCC && key.MNC == k.MNC && key.CellID == k.CellID {
				site := site
				found, n = &site, n+1
			}
		}
		if n == 1 {
			out[k] = *found
		}
	}
	return out, nil
}

func spread(sites []location.CellSite) location.AreaSpread {
	var lat, lon float64
	for _, site := range sites {
		lat, lon = lat+site.Lat, lon+site.Lon
	}
	lat, lon = lat/float64(len(sites)), lon/float64(len(sites))
	radius := 0.0
	for _, site := range sites {
		radius = math.Max(radius, distanceM(lat, lon, site.Lat, site.Lon)+float64(site.RangeM))
	}
	return location.AreaSpread{Lat: lat, Lon: lon, RangeM: int(math.Round(radius))}
}

func (s *Store) areasLocked(keys []location.AreaKey, enb *int64, otherLAC bool) map[location.AreaKey]location.AreaSpread {
	groups := map[location.AreaKey][]location.CellSite{}
	for _, k := range keys {
		var matched []location.CellSite
		for key, site := range s.imported {
			if enb == nil {
				if key.RAT == k.RAT && key.MCC == k.MCC && key.MNC == k.MNC && key.LAC == k.LAC {
					matched = append(matched, site)
				}
				continue
			}
			if key.RAT != k.RAT || key.MCC != k.MCC || key.MNC != k.MNC {
				continue
			}
			if key.CellID < *enb*256 || key.CellID > *enb*256+255 {
				continue
			}
			if otherLAC && key.LAC == k.LAC {
				continue
			}
			if !otherLAC && key.LAC != k.LAC {
				continue
			}
			matched = append(matched, site)
		}
		if len(matched) > 0 {
			groups[k] = matched
		}
	}
	out := map[location.AreaKey]location.AreaSpread{}
	for k, sites := range groups {
		out[k] = spread(sites)
	}
	return out
}

// CellAreas 查一批位置区已收录小区的中心与半径
func (s *Store) CellAreas(_ context.Context, keys []location.AreaKey) (map[location.AreaKey]location.AreaSpread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.areasLocked(keys, nil, false), nil
}

// CellSitesOf 查一批基站在所给位置区已收录扇区的中心与半径
func (s *Store) CellSitesOf(_ context.Context, keys []location.SiteKey) (map[location.SiteKey]location.AreaSpread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[location.SiteKey]location.AreaSpread{}
	for _, k := range keys {
		enb := k.ENB
		m := s.areasLocked([]location.AreaKey{k.AreaKey}, &enb, false)
		if v, ok := m[k.AreaKey]; ok {
			out[k] = v
		}
	}
	return out, nil
}

// CellSitesMoved 查一批基站在所给位置区以外已收录扇区的中心与半径
func (s *Store) CellSitesMoved(_ context.Context, keys []location.SiteKey) (map[location.SiteKey]location.AreaSpread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[location.SiteKey]location.AreaSpread{}
	for _, k := range keys {
		enb := k.ENB
		m := s.areasLocked([]location.AreaKey{k.AreaKey}, &enb, true)
		if v, ok := m[k.AreaKey]; ok {
			out[k] = v
		}
	}
	return out, nil
}

// PendingCellLookups 列出会话里导入数据与补查结果都没有、或查不到已过重试间隔的小区, 最近用到的在前
func (s *Store) PendingCellLookups(_ context.Context, retryBefore time.Time, limit int, shared []location.SharedNetwork) ([]location.CellKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	last := map[location.CellKey]time.Time{}
	add := func(k location.CellKey, at time.Time) {
		if at.After(last[k]) {
			last[k] = at
		}
	}
	for _, sess := range s.sessions {
		if sess.StartedAt.Before(retryBefore) || sess.Network == nil {
			continue
		}
		if sess.Cell != nil {
			add(key(sess.Network.RAT, sess.Network.MCC, sess.Network.MNC, sess.Cell.LAC, sess.Cell.CellID), sess.StartedAt)
			for _, nb := range sess.Cell.Neighbors {
				add(key(sess.Network.RAT, nb.MCC, nb.MNC, nb.LAC, nb.CellID), sess.StartedAt)
			}
		}
		// LTE 服务小区问过且查不到时, 共用基站另一家编号下的同一小区也列入
		if (sess.Network.RAT == "lte" || sess.Network.RAT == "nr") && sess.Cell != nil {
			own := key(sess.Network.RAT, sess.Network.MCC, sess.Network.MNC, sess.Cell.LAC, sess.Cell.CellID)
			for _, p := range shared {
				if p.MCC == own.MCC && p.MNC == own.MNC {
					partner := own
					partner.MNC = p.Partner
					if rec, ok := s.lookups[own]; ok && rec.site == nil {
						add(partner, sess.StartedAt)
					}
				}
			}
		}
	}
	var out []location.CellKey
	for k := range last {
		if _, ok := s.imported[k]; ok {
			continue
		}
		if rec, ok := s.lookups[k]; ok && (rec.site != nil || !rec.checkedAt.Before(retryBefore)) {
			continue
		}
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b location.CellKey) int {
		if c := cmp.Compare(last[b].Unix(), last[a].Unix()); c != 0 {
			return c
		}
		return cmp.Or(
			cmp.Compare(a.RAT, b.RAT), cmp.Compare(a.MCC, b.MCC), cmp.Compare(a.MNC, b.MNC),
			cmp.Compare(a.LAC, b.LAC), cmp.Compare(a.CellID, b.CellID))
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// RecordCellLookup 记下一个小区的补查结果, 覆盖上次的
func (s *Store) RecordCellLookup(_ context.Context, k location.CellKey, site *location.CellSite, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lookups[k] = lookupRecord{site: site, checkedAt: at}
	return nil
}

func key(rat, mcc, mnc string, lac int, cellID int64) location.CellKey {
	m, _ := strconv.Atoi(mcc)
	n, _ := strconv.Atoi(mnc)
	return location.CellKey{RAT: rat, MCC: m, MNC: n, LAC: lac, CellID: cellID}
}

func distanceM(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusM = 6371000
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	h := math.Pow(math.Sin(dLat/2), 2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Pow(math.Sin(dLon/2), 2)
	return 2 * earthRadiusM * math.Asin(math.Sqrt(h))
}
