// SPDX-License-Identifier: GPL-2.0-only
package memorystore

import (
	"context"
	"testing"
	"time"

	"github.com/biuayi/cellular-location/location"
)

func ptr[T any](v T) *T { return &v }

func TestPendingAndLocateRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := New()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	network := &location.SessionNetwork{RAT: "lte", MCC: "460", MNC: "01"}
	cell := &location.SessionCell{LAC: 29956, CellID: 220473097, RSRP: ptr(-70),
		Neighbors: []location.NeighborCell{{MCC: "460", MNC: "01", LAC: 29956, CellID: 100859424, RSRP: ptr(-90)}}}
	s.AddSession(SessionRecord{StartedAt: now, Network: network, Cell: cell})

	// 未导入时服务小区与邻区都进待查队列, 服务小区最近优先
	pending, err := s.PendingCellLookups(ctx, now.Add(-30*24*time.Hour), 50, nil)
	if err != nil || len(pending) != 2 {
		t.Fatalf("pending = %v, err = %v", pending, err)
	}
	servingKey := location.CellKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 220473097}
	neighborKey := location.CellKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 100859424}
	// 补查只命中邻区并落库后不再问它, 服务小区记为查不到也不再问
	hit := &location.CellSite{Lat: 23.13, Lon: 113.27, RangeM: 500}
	if err := s.RecordCellLookup(ctx, neighborKey, hit, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCellLookup(ctx, servingKey, nil, now); err != nil {
		t.Fatal(err)
	}
	pending, err = s.PendingCellLookups(ctx, now.Add(-30*24*time.Hour), 50, nil)
	if err != nil || len(pending) != 0 {
		t.Fatalf("落库后 pending 应为空, got %v, err = %v", pending, err)
	}
	// 导入后按 MCC 整批替换优先于补查结果
	if err := s.ReplaceCellSites(ctx, 460, []location.CellSiteRow{{
		CellKey:  servingKey,
		CellSite: location.CellSite{Lat: 23.131, Lon: 113.271, RangeM: 800},
	}}); err != nil {
		t.Fatal(err)
	}
	loc, err := location.LocateSession(ctx, s, now, network, cell, nil)
	if err != nil {
		t.Fatal(err)
	}
	if loc == nil || loc.Basis != location.BasisCell || loc.Lat == nil {
		t.Fatalf("loc = %+v", loc)
	}
}
