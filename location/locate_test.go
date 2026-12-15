// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md

package location

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

func TestLocateWithoutCellSitesGivesCountryAndOperator(t *testing.T) {
	loc := Locate(&SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}, nil, Known{})
	if loc == nil || loc.Country != "CN" || loc.Operator != "China Unicom" || loc.Lat != nil || loc.RangeM != nil {
		t.Fatalf("loc = %+v", loc)
	}
	if loc := Locate(&SessionNetwork{RAT: "lte", MCC: "999", MNC: "99"}, nil, Known{}); loc.Country != "" || loc.Operator != "" {
		t.Fatalf("认不出的 MCC 应为空, loc = %+v", loc)
	}
	if Locate(nil, nil, Known{}) != nil {
		t.Fatal("没有 network 时应为 nil")
	}
}

func TestSharedMCCMapsToSovereignCountry(t *testing.T) {
	for mcc, want := range map[string]string{"234": "GB", "310": "US", "505": "AU", "238": "DK"} {
		if got := countries[mcc]; got != want {
			t.Errorf("MCC %s = %q, 想要 %q", mcc, got, want)
		}
	}
}

func TestLocateSingleSiteUsesItsRange(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "238", MNC: "01"}
	c := &SessionCell{LAC: 10, CellID: 20}
	sites := map[CellKey]CellSite{{RAT: "lte", MCC: 238, MNC: 1, LAC: 10, CellID: 20}: {Lat: 55, Lon: 12, RangeM: 1500}}
	areas := map[AreaKey]AreaSpread{{RAT: "lte", MCC: 238, MNC: 1, LAC: 10}: {Lat: 56, Lon: 13, RangeM: 3000}}
	loc := Locate(n, c, Known{Sites: sites, Areas: areas})
	if *loc.Lat != 55 || *loc.Lon != 12 || *loc.RangeM != 1500 || loc.Country != "DK" || loc.Basis != BasisCell {
		t.Fatalf("查得到小区时不用位置区近似, loc = %+v", loc)
	}
}

// beaconDB 对只有零星观测的小区回 50 米, 离线数据里也有 0; 只有一个基站查得到时误差半径至少 1000 米
func TestLocateRaisesSmallCellRangeToFloor(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	rsrp, weak := -61, -100
	c := &SessionCell{LAC: 29956, CellID: 220473097, RSRP: &rsrp, Neighbors: []NeighborCell{{MCC: "460", MNC: "01", LAC: 29956, CellID: 100859424, RSRP: &weak}}}
	sites := map[CellKey]CellSite{{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 100859424}: {Lat: 23.133831, Lon: 113.266539, RangeM: 50}}
	loc := Locate(n, c, Known{Sites: sites})
	if *loc.Lat != 23.133831 || *loc.Lon != 113.266539 || *loc.RangeM != 1000 || loc.Basis != BasisCell {
		t.Fatalf("loc = %+v", loc)
	}
}

func TestLocateFallsBackToAreaWithinRangeCap(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	c := &SessionCell{LAC: 29956, CellID: 220473097, Neighbors: []NeighborCell{{MCC: "460", MNC: "01", LAC: 29957, CellID: 1}}}
	area := AreaKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956}
	loc := Locate(n, c, Known{Areas: map[AreaKey]AreaSpread{area: {Lat: 23.134, Lon: 113.278, RangeM: 1200}}})
	if loc.Basis != BasisArea || *loc.Lat != 23.134 || *loc.Lon != 113.278 || *loc.RangeM != 1200 || loc.Operator != "China Unicom" {
		t.Fatalf("位置区近似 loc = %+v", loc)
	}
	for _, areas := range []map[AreaKey]AreaSpread{
		{area: {Lat: 23, Lon: 113, RangeM: maxAreaRangeM + 1}},
		{{RAT: "gsm", MCC: 460, MNC: 1, LAC: 29956}: {Lat: 23, Lon: 113, RangeM: 1000}},
	} {
		if loc := Locate(n, c, Known{Areas: areas}); loc.Lat != nil || loc.RangeM != nil || loc.Basis != "" || loc.Country != "CN" {
			t.Fatalf("散布过大或别的位置区不给坐标, loc = %+v", loc)
		}
	}
}

func TestLocatePrefersSameSiteSectorsBeforeArea(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	c := &SessionCell{LAC: 29956, CellID: 861223<<8 | 1}
	area := AreaKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956}
	site := SiteKey{AreaKey: area, ENB: 861223}
	areas := map[AreaKey]AreaSpread{area: {Lat: 23.134, Lon: 113.278, RangeM: 1200}}
	loc := Locate(n, c, Known{Bases: map[SiteKey]AreaSpread{site: {Lat: 23.13, Lon: 113.27, RangeM: 600}}, Areas: areas})
	if loc.Basis != BasisSite || *loc.Lat != 23.13 || *loc.Lon != 113.27 || *loc.RangeM != minCellRangeM {
		t.Fatalf("同基站扇区近似 loc = %+v", loc)
	}
	otherArea := SiteKey{AreaKey: AreaKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29957}, ENB: 861223}
	for _, bases := range []map[SiteKey]AreaSpread{
		{site: {Lat: 23, Lon: 113, RangeM: maxAreaRangeM + 1}},
		{otherArea: {Lat: 23, Lon: 113, RangeM: 600}},
	} {
		if loc := Locate(n, c, Known{Bases: bases, Areas: areas}); loc.Basis != BasisArea || *loc.Lat != 23.134 {
			t.Fatalf("散布过大或别的位置区的同号基站退到位置区近似, loc = %+v", loc)
		}
	}
	gsm := &SessionNetwork{RAT: "gsm", MCC: "460", MNC: "01"}
	nr := &SessionNetwork{RAT: "nr", MCC: "460", MNC: "01"}
	shared := SiteKey{AreaKey: AreaKey{RAT: "lte", MCC: 460, MNC: 11, LAC: 29956}, ENB: 861223}
	if Sites(gsm, c) != nil || Sites(nr, c) != nil || !slices.Equal(Sites(n, c), []SiteKey{site, shared}) {
		t.Fatalf("只对 LTE 按基站近似: %+v", Sites(n, c))
	}
}

// 服务小区的基站没收录时按信号最强的邻区的基站近似; 同一位置区的先用, 别的位置区的要中心点落在邻区报的位置区圈内
func TestLocateUsesNeighborSitesInOrder(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	c := &SessionCell{LAC: 29956, CellID: 861223<<8 | 1, RSRP: ptr(-56), Neighbors: []NeighborCell{
		{MCC: "460", MNC: "11", LAC: 29956, CellID: 264213<<8 | 2, RSRP: ptr(-104)},
		{MCC: "460", MNC: "01", LAC: 30013, CellID: 393290<<8 | 28, RSRP: ptr(-81)},
		{MCC: "460", MNC: "01", LAC: 30014, CellID: 1 << 8},
	}}
	serving := AreaKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956}
	strong := SiteKey{AreaKey: AreaKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 30013}, ENB: 393290}
	weak := SiteKey{AreaKey: AreaKey{RAT: "lte", MCC: 460, MNC: 11, LAC: 29956}, ENB: 264213}
	silent := SiteKey{AreaKey: AreaKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 30014}, ENB: 1}
	want := []SiteKey{{AreaKey: serving, ENB: 861223}, {AreaKey: weak.AreaKey, ENB: 861223}, strong, weak, silent}
	if got := Sites(n, c); !slices.Equal(got, want) {
		t.Fatalf("顺序 %+v", got)
	}
	areas := map[AreaKey]AreaSpread{
		serving:        {Lat: 23.13383, Lon: 113.27727, RangeM: 1210},
		strong.AreaKey: {Lat: 23.1395, Lon: 113.2612, RangeM: 2578},
		weak.AreaKey:   {Lat: 23.1350, Lon: 113.2690, RangeM: 2126},
		silent.AreaKey: {Lat: 23.1350, Lon: 113.2690, RangeM: 2126},
	}
	near := AreaSpread{Lat: 23.1362, Lon: 113.2659, RangeM: 1406}
	far := AreaSpread{Lat: 31.2, Lon: 121.5, RangeM: 1872}
	for _, tc := range []struct {
		name         string
		bases, moved map[SiteKey]AreaSpread
		lat          float64
		basis        string
	}{
		{"强邻区的基站在别的位置区且落在圈内", nil, map[SiteKey]AreaSpread{strong: near, weak: {Lat: 23.13, Lon: 113.27, RangeM: 900}}, near.Lat, BasisSite},
		{"同一位置区的优先于别的位置区的", map[SiteKey]AreaSpread{strong: {Lat: 23.14, Lon: 113.26, RangeM: 700}}, map[SiteKey]AreaSpread{strong: near}, 23.14, BasisSite},
		{"落在圈外的不用, 轮到弱邻区", nil, map[SiteKey]AreaSpread{strong: far, weak: {Lat: 23.13, Lon: 113.27, RangeM: 900}}, 23.13, BasisSite},
		{"都不能用退到服务小区的位置区", nil, map[SiteKey]AreaSpread{strong: far, weak: {Lat: 23.13, Lon: 113.27, RangeM: maxAreaRangeM + 1}}, 23.13383, BasisArea},
	} {
		loc := Locate(n, c, Known{Bases: tc.bases, Moved: tc.moved, Areas: areas})
		if loc.Basis != tc.basis || *loc.Lat != tc.lat || *loc.RangeM < minCellRangeM {
			t.Fatalf("%s: loc = %+v", tc.name, loc)
		}
	}
}

// 离信号最强的小区超过 20 公里的查得到的小区多是同号匹配到了外地, 不参与计算
func TestLocateDropsHitsFarFromStrongest(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	c := &SessionCell{LAC: 1, CellID: 1, RSRP: ptr(-100), Neighbors: []NeighborCell{
		{MCC: "460", MNC: "01", LAC: 1, CellID: 2, RSRP: ptr(-70)},
		{MCC: "460", MNC: "01", LAC: 1, CellID: 3, RSRP: ptr(-90)},
	}}
	sites := map[CellKey]CellSite{
		{RAT: "lte", MCC: 460, MNC: 1, LAC: 1, CellID: 1}: {Lat: 31.2, Lon: 121.5, RangeM: 1000},
		{RAT: "lte", MCC: 460, MNC: 1, LAC: 1, CellID: 2}: {Lat: 23.13, Lon: 113.27, RangeM: 1000},
		{RAT: "lte", MCC: 460, MNC: 1, LAC: 1, CellID: 3}: {Lat: 23.13, Lon: 113.27, RangeM: 1000},
	}
	if loc := Locate(n, c, Known{Sites: sites}); *loc.Lat != 23.13 || *loc.Lon != 113.27 || *loc.RangeM != 1000 {
		t.Fatalf("loc = %+v", loc)
	}
	// 都没报 RSRP 时以服务小区为准
	c = &SessionCell{LAC: 1, CellID: 2, Neighbors: []NeighborCell{{MCC: "460", MNC: "01", LAC: 1, CellID: 1}}}
	if loc := Locate(n, c, Known{Sites: sites}); *loc.Lat != 23.13 || *loc.Lon != 113.27 || *loc.RangeM != 1000 {
		t.Fatalf("loc = %+v", loc)
	}
}

// 只借同一服务小区、前后 30 天内的会话报的邻区; 本会话自己报的优先, 同一邻区取时间最近那次的
func TestWithHistoryBorrowsNeighborsOfSameServingCell(t *testing.T) {
	at := time.Date(2026, 12, 7, 5, 33, 0, 0, time.UTC)
	n := SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	own := NeighborCell{MCC: "460", MNC: "01", LAC: 29956, CellID: 101223426, RSRP: ptr(-81)}
	c := SessionCell{LAC: 29956, CellID: 220473097, RSRP: ptr(-56), Neighbors: []NeighborCell{own}}
	nb := func(id int64, rsrp int) NeighborCell {
		return NeighborCell{MCC: "460", MNC: "01", LAC: 29956, CellID: id, RSRP: &rsrp}
	}
	session := func(at time.Time, n SessionNetwork, cellID int64, nbs ...NeighborCell) DeviceSession {
		return DeviceSession{StartedAt: at, Network: &n, Cell: &SessionCell{LAC: 29956, CellID: cellID, Neighbors: nbs}}
	}
	history := []DeviceSession{
		session(at.Add(-4*time.Minute), n, 220473097, nb(101223426, -95), nb(100859424, -107)),
		session(at.Add(-20*24*time.Hour), n, 220473097, nb(100859424, -99), nb(5, -100)),
		session(at.Add(HistoryWindow), n, 220473097, nb(6, -100)),
		session(at.Add(HistoryWindow+time.Second), n, 220473097, nb(7, -100)),
		session(at, n, 220473098, nb(8, -100)),
		session(at, SessionNetwork{RAT: "lte", MCC: "460", MNC: "11"}, 220473097, nb(9, -100)),
		{StartedAt: at},
	}
	got := WithHistory(at, n, c, history)
	want := []NeighborCell{own, nb(100859424, -107), nb(5, -100), nb(6, -100)}
	if !slices.EqualFunc(got.Neighbors, want, func(a, b NeighborCell) bool {
		return a.MCC == b.MCC && a.MNC == b.MNC && a.LAC == b.LAC && a.CellID == b.CellID && *a.RSRP == *b.RSRP
	}) || got.CellID != c.CellID || *got.RSRP != -56 || len(c.Neighbors) != 1 {
		t.Fatalf("got %+v", got.Neighbors)
	}
}

func TestUnmatchedLTEListsOnlyMissingLTECells(t *testing.T) {
	found := CellKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 1}
	missing := CellKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 100859424}
	gsm := CellKey{RAT: "gsm", MCC: 460, MNC: 0, LAC: 7, CellID: 8}
	got := UnmatchedLTE([]CellKey{found, missing, gsm}, map[CellKey]CellSite{found: {}})
	if !slices.Equal(got, []CellKey{missing}) {
		t.Fatalf("got %+v", got)
	}
}

func TestLocateWeightsByRSRPAndDedupesSharedNeighbors(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "238", MNC: "01"}
	c := &SessionCell{LAC: 10, CellID: 20, RSRP: ptr(-101), Neighbors: []NeighborCell{
		{MCC: "238", MNC: "02", LAC: 11, CellID: 21, RSRP: ptr(-121)},
		// 共享基站以别的 MNC 再出现一行, 不重复计入
		{MCC: "238", MNC: "20", LAC: 11, CellID: 21, RSRP: ptr(-121)},
		{MCC: "238", MNC: "01", LAC: 12, CellID: 22, RSRP: ptr(-90)},
	}}
	sites := map[CellKey]CellSite{
		{RAT: "lte", MCC: 238, MNC: 1, LAC: 10, CellID: 20}:  {Lat: 0, Lon: 0, RangeM: 1000},
		{RAT: "lte", MCC: 238, MNC: 2, LAC: 11, CellID: 21}:  {Lat: 0, Lon: 0.03, RangeM: 500},
		{RAT: "lte", MCC: 238, MNC: 20, LAC: 11, CellID: 21}: {Lat: 0, Lon: 0.03, RangeM: 500},
	}
	loc := Locate(n, c, Known{Sites: sites})
	// 信号差 20 dB 时标准差差到根号 10 倍, 权重 10 比 1, 经度 0.03/11
	if math.Abs(*loc.Lon-0.03/11) > 1e-9 || *loc.Lat != 0 {
		t.Fatalf("lon = %v lat = %v", *loc.Lon, *loc.Lat)
	}
	// 两个小区相距三公里多, 超出各自标准差能解释的范围, 半径随之放大
	if *loc.RangeM != 1661 {
		t.Fatalf("range = %d", *loc.RangeM)
	}
}

// LTE 里有的小区报了 RSRP、有的没报: 没报的按覆盖半径折算标准差, 估计点靠近报了强信号的小区
func TestLocateMixesCellsWithAndWithoutRSRP(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	c := &SessionCell{LAC: 1, CellID: 256, RSRP: ptr(-85), Neighbors: []NeighborCell{{MCC: "460", MNC: "01", LAC: 1, CellID: 512}}}
	sites := map[CellKey]CellSite{
		{RAT: "lte", MCC: 460, MNC: 1, LAC: 1, CellID: 256}: {Lat: 0, Lon: 0, RangeM: 50},
		{RAT: "lte", MCC: 460, MNC: 1, LAC: 1, CellID: 512}: {Lat: 0, Lon: 0.002, RangeM: 1000},
	}
	loc := Locate(n, c, Known{Sites: sites})
	// 标准差 150 米与 1000/2.45 米, 权重约 7.4 比 1
	if math.Abs(*loc.Lon-0.000237973) > 1e-9 || *loc.RangeM != 345 {
		t.Fatalf("lon = %v range = %d", *loc.Lon, *loc.RangeM)
	}
}

// 很多个基站的强信号小区坐标一致时, 误差半径停在多基站的下限
func TestLocateRangeStopsAtFusedFloor(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	c := &SessionCell{LAC: 1, CellID: 1 << 8, RSRP: ptr(-70)}
	sites := map[CellKey]CellSite{{RAT: "lte", MCC: 460, MNC: 1, LAC: 1, CellID: 1 << 8}: {Lat: 23, Lon: 113, RangeM: 1000}}
	for enb := int64(2); enb <= 16; enb++ {
		c.Neighbors = append(c.Neighbors, NeighborCell{MCC: "460", MNC: "01", LAC: 1, CellID: enb << 8, RSRP: ptr(-70)})
		sites[CellKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 1, CellID: enb << 8}] = CellSite{Lat: 23, Lon: 113, RangeM: 1000}
	}
	if loc := Locate(n, c, Known{Sites: sites}); *loc.Lat != 23 || *loc.RangeM != minFusedRangeM {
		t.Fatalf("loc = %+v range = %d", loc, *loc.RangeM)
	}
}

// 按小区算出的误差半径超过上限时不给坐标, 国家与运营商照给
func TestLocateOmitsCoordinatesBeyondRangeCap(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "238", MNC: "01"}
	c := &SessionCell{LAC: 10, CellID: 20}
	sites := map[CellKey]CellSite{{RAT: "lte", MCC: 238, MNC: 1, LAC: 10, CellID: 20}: {Lat: 55, Lon: 12, RangeM: maxAreaRangeM + 1}}
	if loc := Locate(n, c, Known{Sites: sites}); loc.Lat != nil || loc.Lon != nil || loc.RangeM != nil || loc.Basis != "" || loc.Country != "DK" {
		t.Fatalf("loc = %+v", loc)
	}
}

// 服务小区在注册的运营商下查不到时, 用共用基站的另一家编号下的同一小区; 自己编号下查得到时用自己的
func TestLocateLooksUpServingCellUnderSharedNetwork(t *testing.T) {
	c := &SessionCell{LAC: 30024, CellID: 227593396, RSRP: ptr(-83)}
	key := func(mnc int) CellKey {
		return CellKey{RAT: "lte", MCC: 460, MNC: mnc, LAC: 30024, CellID: 227593396}
	}
	for _, tc := range []struct {
		mnc         string
		own, shared int
	}{{"11", 11, 1}, {"01", 1, 11}, {"00", 0, 15}, {"15", 15, 0}} {
		n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: tc.mnc}
		if got := Keys(n, c); !slices.Equal(got, []CellKey{key(tc.own), key(tc.shared)}) {
			t.Fatalf("460-%s 要查的小区 %+v", tc.mnc, got)
		}
		sites := map[CellKey]CellSite{key(tc.shared): {Lat: 23.122876, Lon: 113.439207, RangeM: 175}}
		if loc := Locate(n, c, Known{Sites: sites}); loc.Basis != BasisCell || *loc.Lat != 23.122876 || *loc.Lon != 113.439207 || *loc.RangeM != 1000 {
			t.Fatalf("460-%s 按另一家的编号 loc = %+v", tc.mnc, loc)
		}
		sites[key(tc.own)] = CellSite{Lat: 23.2, Lon: 113.5, RangeM: 1000}
		if loc := Locate(n, c, Known{Sites: sites}); *loc.Lat != 23.2 || *loc.Lon != 113.5 {
			t.Fatalf("460-%s 自己编号下查得到时 loc = %+v", tc.mnc, loc)
		}
	}
	other := &SessionNetwork{RAT: "lte", MCC: "238", MNC: "01"}
	if got := Keys(other, c); !slices.Equal(got, []CellKey{{RAT: "lte", MCC: 238, MNC: 1, LAC: 30024, CellID: 227593396}}) {
		t.Fatalf("不共用基站的运营商只查自己的: %+v", got)
	}
	gsm := &SessionNetwork{RAT: "gsm", MCC: "460", MNC: "00"}
	if got := Keys(gsm, c); !slices.Equal(got, []CellKey{{RAT: "gsm", MCC: 460, MNC: 0, LAC: 30024, CellID: 227593396}}) {
		t.Fatalf("GSM 时只查自己的: %+v", got)
	}
	nrNet := &SessionNetwork{RAT: "nr", MCC: "460", MNC: "01"}
	wantNR := []CellKey{{RAT: "nr", MCC: 460, MNC: 1, LAC: 30024, CellID: 227593396}, {RAT: "nr", MCC: 460, MNC: 11, LAC: 30024, CellID: 227593396}}
	if got := Keys(nrNet, c); !slices.Equal(got, wantNR) {
		t.Fatalf("NR 共用基站时服务小区按另一家编号再查: %+v", got)
	}
}

// 两个小区信号相同时估计点在正中; 误差半径随信号强弱、小区坐标是否互相吻合、是否有别的基站印证而变
func TestLocateRangeFollowsSignalAndAgreement(t *testing.T) {
	cases := []struct {
		name          string
		rat           string
		first, second int64
		rsrp          *int
		lon           float64
		want          int
	}{
		{"两个基站的强信号小区离得近", "lte", 256, 512, ptr(-85), 0.002, 260},
		{"信号更强也按强信号算", "lte", 256, 512, ptr(-60), 0.002, 260},
		{"两个基站的弱信号小区", "lte", 256, 512, ptr(-105), 0.002, 822},
		{"两个基站的强信号小区离得远, 按不吻合的程度放大", "lte", 256, 512, ptr(-85), 0.02, 1926},
		{"同一基站的两个扇区没有别的基站印证", "lte", 256, 257, ptr(-85), 0.002, 1000},
		{"没报信号强度时按覆盖半径折算", "lte", 256, 512, nil, 0.002, 707},
		{"不是 LTE 时不看信号强度, 也分不出基站", "gsm", 256, 512, ptr(-60), 0.002, 1000},
		{"NR 按信号强度加权, 基站分不出按单基站下限", "nr", 575422526, 575422546, ptr(-85), 0.002, 1000},
	}
	for _, tc := range cases {
		n := &SessionNetwork{RAT: tc.rat, MCC: "460", MNC: "01"}
		c := &SessionCell{LAC: 1, CellID: tc.first, RSRP: tc.rsrp, Neighbors: []NeighborCell{{MCC: "460", MNC: "01", LAC: 1, CellID: tc.second, RSRP: tc.rsrp}}}
		sites := map[CellKey]CellSite{
			{RAT: tc.rat, MCC: 460, MNC: 1, LAC: 1, CellID: tc.first}:  {Lat: 0, Lon: 0, RangeM: 50},
			{RAT: tc.rat, MCC: 460, MNC: 1, LAC: 1, CellID: tc.second}: {Lat: 0, Lon: tc.lon, RangeM: 1000},
		}
		loc := Locate(n, c, Known{Sites: sites})
		if math.Abs(*loc.Lon-tc.lon/2) > 1e-9 || *loc.RangeM != tc.want {
			t.Errorf("%s: lon = %v range = %d, 想要 %d", tc.name, *loc.Lon, *loc.RangeM, tc.want)
		}
	}
}

// 只查到一个弱信号小区时误差半径按信号放大, 不停在下限
func TestLocateWidensSingleWeakCell(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	c := &SessionCell{LAC: 1, CellID: 256, RSRP: ptr(-107)}
	sites := map[CellKey]CellSite{{RAT: "lte", MCC: 460, MNC: 1, LAC: 1, CellID: 256}: {Lat: 0, Lon: 0, RangeM: 50}}
	if loc := Locate(n, c, Known{Sites: sites}); *loc.RangeM != 1304 {
		t.Fatalf("range = %d", *loc.RangeM)
	}
}

// 广州一处实测: 服务小区查不到, 邻区来自几个基站, 最强的 -81 dBm; 估计点靠近最强的小区, 半径远小于 1000 米
func TestLocateFusesNeighborsOfSeveralBases(t *testing.T) {
	n := &SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	nb := func(lac int, cellID int64, rsrp int) NeighborCell {
		return NeighborCell{MCC: "460", MNC: "01", LAC: lac, CellID: cellID, RSRP: &rsrp}
	}
	c := &SessionCell{LAC: 29956, CellID: 220473097, RSRP: ptr(-60), Neighbors: []NeighborCell{
		nb(29956, 101223426, -81), nb(29956, 100859424, -107), nb(30013, 100682268, -110), nb(29956, 67638690, -104), nb(30013, 100682253, -106),
	}}
	key := func(lac int, cellID int64) CellKey {
		return CellKey{RAT: "lte", MCC: 460, MNC: 1, LAC: lac, CellID: cellID}
	}
	sites := map[CellKey]CellSite{
		key(29956, 101223426): {Lat: 23.133301, Lon: 113.266901, RangeM: 1414},
		key(29956, 100859424): {Lat: 23.133831, Lon: 113.266539, RangeM: 50},
		key(30013, 100682268): {Lat: 23.133747, Lon: 113.266055, RangeM: 1414},
		key(29956, 67638690):  {Lat: 23.132551, Lon: 113.262879, RangeM: 100},
		key(30013, 100682253): {Lat: 23.134064, Lon: 113.266221, RangeM: 1414},
	}
	loc := Locate(n, c, Known{Sites: sites})
	if d := distanceM(*loc.Lat, *loc.Lon, 23.133301, 113.266901); d > 60 || *loc.RangeM != 318 || loc.Basis != BasisCell {
		t.Fatalf("离最强小区 %.0f 米, loc = %+v", d, loc)
	}
}

func TestLocateEqualWeightsWhenRSRPMissing(t *testing.T) {
	n := &SessionNetwork{RAT: "gsm", MCC: "238", MNC: "01"}
	c := &SessionCell{LAC: 10, CellID: 20, Neighbors: []NeighborCell{{MCC: "238", MNC: "01", LAC: 11, CellID: 21, RSRP: ptr(-60)}}}
	sites := map[CellKey]CellSite{
		{RAT: "gsm", MCC: 238, MNC: 1, LAC: 10, CellID: 20}: {Lat: 0, Lon: 0, RangeM: 100},
		{RAT: "gsm", MCC: 238, MNC: 1, LAC: 11, CellID: 21}: {Lat: 0, Lon: 0.02, RangeM: 100},
	}
	if loc := Locate(n, c, Known{Sites: sites}); math.Abs(*loc.Lon-0.01) > 1e-9 {
		t.Fatalf("lon = %v", *loc.Lon)
	}
}

func TestParseCellsKeepsGSMAndLTEAndNewestDuplicate(t *testing.T) {
	in := strings.Join([]string{
		"radio,mcc,net,area,cell,unit,lon,lat,range,samples,changeable,created,updated,averageSignal",
		"GSM,238,1,351,1981,0,9.36,54.85,8873,33,1,1,2,0",
		"UMTS,238,1,351,1982,0,9.36,54.85,8873,33,1,1,2,0",
		"LTE,238,2,100,5000,0,10,55,1000,2,1,1,2,0",
		"LTE,238,2,100,5000,0,11,56,2000,2,1,1,2,0",
		// 更新时刻较旧的不顶替; 不按样本数过滤
		"LTE,238,2,100,5000,0,13,58,3000,9,1,1,1,0",
		"LTE,238,2,100,5001,0,12,57,1000,1,1,1,2,0",
		// 历史快照的写法: 制式带引号, 时刻是 UTC 日期时间
		`"LTE",240,1,7,8,-1,18,59,500,1,1,"2017-09-14 19:40:54","2017-09-14 20:28:59",0`,
		"LTE,244,1,7,8,-1,25,60,500,1,1,1,2,0",
	}, "\n")
	sets := map[int]*cellSet{}
	err := parseCells(strings.NewReader(in), []int{238, 240}, sets)
	want := []CellSiteRow{
		{CellKey: CellKey{RAT: "gsm", MCC: 238, MNC: 1, LAC: 351, CellID: 1981}, CellSite: CellSite{Lat: 54.85, Lon: 9.36, RangeM: 8873}},
		{CellKey: CellKey{RAT: "lte", MCC: 238, MNC: 2, LAC: 100, CellID: 5000}, CellSite: CellSite{Lat: 56, Lon: 11, RangeM: 2000}},
		{CellKey: CellKey{RAT: "lte", MCC: 238, MNC: 2, LAC: 100, CellID: 5001}, CellSite: CellSite{Lat: 57, Lon: 12, RangeM: 1000}},
	}
	if err != nil || len(sets) != 2 || !slices.Equal(sets[238].rows(), want) || sets[240].cells[0].updated != 1505420939 {
		t.Fatalf("sets=%+v err=%v", sets, err)
	}
	if err := parseCells(strings.NewReader("LTE,238,2,100,5000,0,10,55,1000,2,1,1,yesterday"), nil, map[int]*cellSet{}); err == nil {
		t.Fatal("认不出的时刻应报错")
	}
}

// 合并写出的成品再读回来得到同样的小区, 再合并一次逐字节相同
func TestMergeFilesRoundTrips(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.csv")
	if err := os.WriteFile(in, []byte("LTE,460,1,29956,100859424,-1,113.2665,23.1338,300,1,1,1,2,0\n"+
		`"GSM",460,0,7,8,0,120.5,30.25,1000,4,1,"2014-12-14 01:30:53","2014-12-14 01:30:53",0`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var first, second bytes.Buffer
	asOf := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	merged, err := MergeFiles([]string{in}, nil, asOf, &first)
	if err != nil || !slices.Equal(merged.Kept, []Imported{{MCC: 460, GSM: 1, LTE: 1}}) {
		t.Fatalf("合并 %+v %v", merged, err)
	}
	product := filepath.Join(dir, "cells.csv.gz")
	if err := os.WriteFile(product, first.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := MergeFiles([]string{product}, nil, asOf, &second); err != nil || !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Fatalf("成品再合并应逐字节相同: %v", err)
	}
	sets, err := readFiles([]string{product}, nil)
	want := []CellSiteRow{
		{CellKey: CellKey{RAT: "gsm", MCC: 460, MNC: 0, LAC: 7, CellID: 8}, CellSite: CellSite{Lat: 30.25, Lon: 120.5, RangeM: 1000}},
		{CellKey: CellKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 100859424}, CellSite: CellSite{Lat: 23.1338, Lon: 113.2665, RangeM: 300}},
	}
	if err != nil || !slices.Equal(sets[460].rows(), want) || sets[460].cells[0].updated != 1418520653 {
		t.Fatalf("读回 %+v %v", sets[460], err)
	}
}

// 同一 LTE 小区号在两个位置区时留更新较新的; 位置区里有新小区时, 离新小区中心超过 100 公里的旧小区丢掉; 没有新小区的位置区与 GSM 的小区号重复不动
func TestMergeFilesCleansRenumberedAndRelocatedCells(t *testing.T) {
	in := filepath.Join(t.TempDir(), "in.csv")
	if err := os.WriteFile(in, []byte(strings.Join([]string{
		"LTE,460,1,9493,100859424,,113.2616,23.1342,1000,1,,1574753982,1574753982,",
		"LTE,460,1,29956,100859424,,113.2665,23.1338,300,1,,1735689600,1735689600,",
		"LTE,460,1,29956,220634371,,113.2793,23.1341,1000,1,,1735689600,1735689600,",
		"LTE,460,1,29956,26201,,109.5151,18.2709,1000,1,,1482360798,1482360798,",
		"LTE,460,1,29956,220634372,,113.28,23.14,1000,1,,1482360798,1482360798,",
		"GSM,460,0,7,8,,120.5,30.25,1000,1,,1418520653,1418520653,",
		"GSM,460,0,9,8,,100.5,40.25,1000,1,,1418520653,1418520653,",
		"GSM,460,0,7,9,,90.5,30.25,1000,1,,1418520653,1418520653,",
	}, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	merged, err := MergeFiles([]string{in}, nil, time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), &out)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(merged.Kept, []Imported{{MCC: 460, GSM: 3, LTE: 3}}) ||
		!slices.Equal(merged.Renumbered, []Imported{{MCC: 460, LTE: 1}}) ||
		!slices.Equal(merged.Relocated, []Imported{{MCC: 460, LTE: 1}}) {
		t.Fatalf("合并 %+v", merged)
	}
	product := filepath.Join(t.TempDir(), "cells.csv.gz")
	if err := os.WriteFile(product, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	sets, err := readFiles([]string{product}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var lte []CellKey
	for _, r := range sets[460].rows() {
		if r.RAT == "lte" {
			lte = append(lte, r.CellKey)
		}
	}
	want := []CellKey{
		{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 100859424},
		{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 220634371},
		{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 220634372},
	}
	if !slices.Equal(lte, want) {
		t.Fatalf("留下的 LTE %+v", lte)
	}
}

// NR 行被收录并计数, 同一 NCI 在多个位置区时只留最新一条; UMTS 仍不收
func TestMergeFilesIncludesNR(t *testing.T) {
	in := filepath.Join(t.TempDir(), "in.csv")
	old, newer := 1704067200, 1735689600
	if err := os.WriteFile(in, []byte(strings.Join([]string{
		fmt.Sprintf("NR,460,1,100,575422526,,113.26,23.13,1000,1,,%d,%d,", old, old),
		fmt.Sprintf("NR,460,1,200,575422526,,113.27,23.14,1000,1,,%d,%d,", newer, newer),
		fmt.Sprintf("UMTS,460,1,100,5,,113.26,23.13,1000,1,,%d,%d,", newer, newer),
	}, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	merged, err := MergeFiles([]string{in}, nil, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), &out)
	if err != nil || !slices.Equal(merged.Kept, []Imported{{MCC: 460, NR: 1}}) || !slices.Equal(merged.Renumbered, []Imported{{MCC: 460, NR: 1}}) {
		t.Fatalf("合并 %+v %v", merged, err)
	}
}

// 同一 LTE 小区号两条一样新时留后加入的; 恰好在基准日期往前 5 年那一刻更新的算新小区
func TestMergeFilesCleanTieAndFreshBoundary(t *testing.T) {
	fresh := time.Date(2021, 12, 6, 0, 0, 0, 0, time.UTC).Unix()
	in := filepath.Join(t.TempDir(), "in.csv")
	if err := os.WriteFile(in, []byte(strings.Join([]string{
		fmt.Sprintf("LTE,460,1,100,5,,113.26,23.13,1000,1,,%d,%d,", fresh, fresh),
		fmt.Sprintf("LTE,460,1,200,5,,113.27,23.14,1000,1,,%d,%d,", fresh, fresh),
		fmt.Sprintf("LTE,460,1,300,6,,113.26,23.13,1000,1,,%d,%d,", fresh, fresh),
		fmt.Sprintf("LTE,460,1,300,7,,109.51,18.27,1000,1,,%d,%d,", fresh-1, fresh-1),
	}, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	merged, err := MergeFiles([]string{in}, nil, time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), &out)
	if err != nil || !slices.Equal(merged.Renumbered, []Imported{{MCC: 460, LTE: 1}}) || !slices.Equal(merged.Relocated, []Imported{{MCC: 460, LTE: 1}}) {
		t.Fatalf("合并 %+v %v", merged, err)
	}
	product := filepath.Join(t.TempDir(), "cells.csv.gz")
	if err := os.WriteFile(product, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	sets, err := readFiles([]string{product}, nil)
	var keys []CellKey
	for _, r := range sets[460].rows() {
		keys = append(keys, r.CellKey)
	}
	want := []CellKey{{RAT: "lte", MCC: 460, MNC: 1, LAC: 200, CellID: 5}, {RAT: "lte", MCC: 460, MNC: 1, LAC: 300, CellID: 6}}
	if err != nil || !slices.Equal(keys, want) {
		t.Fatalf("留下 %+v %v", keys, err)
	}
}

func TestMergeFilesKeepsLTEAndNRWithEqualCellIDs(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "cells.csv")
	if err := os.WriteFile(in, []byte(strings.Join([]string{
		"LTE,460,1,10,12345,,113.2,23.1,1000,2,,1710000000,1720000000,",
		"LTE,460,1,11,12345,,113.3,23.2,1000,2,,1710000000,1730000000,",
		"NR,460,1,20,12345,,113.4,23.3,1000,2,,1710000000,1740000000,",
	}, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	merged, err := MergeFiles([]string{in}, nil, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), &out)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(merged.Renumbered, []Imported{{MCC: 460, LTE: 1}}) {
		t.Fatalf("换区统计 = %+v", merged.Renumbered)
	}
	product := filepath.Join(dir, "merged.csv.gz")
	if err := os.WriteFile(product, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	sets, err := readFiles([]string{product}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var keys []CellKey
	for _, row := range sets[460].rows() {
		keys = append(keys, row.CellKey)
	}
	want := []CellKey{
		{RAT: "lte", MCC: 460, MNC: 1, LAC: 11, CellID: 12345},
		{RAT: "nr", MCC: 460, MNC: 1, LAC: 20, CellID: 12345},
	}
	if !slices.Equal(keys, want) {
		t.Fatalf("留下 %+v, 预期 %+v", keys, want)
	}
}
