// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md

package location

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
)

type lookupStore struct {
	pending     []CellKey
	retryBefore time.Time
	shared      []SharedNetwork
	recorded    map[CellKey]*CellSite
}

func (s *lookupStore) PendingCellLookups(_ context.Context, retryBefore time.Time, limit int, shared []SharedNetwork) ([]CellKey, error) {
	s.retryBefore, s.shared = retryBefore, shared
	return s.pending[:min(limit, len(s.pending))], nil
}

func (s *lookupStore) RecordCellLookup(_ context.Context, key CellKey, site *CellSite, _ time.Time) error {
	s.recorded[key] = site
	return nil
}

type locatorFunc func(CellKey) (CellSite, bool, error)

func (f locatorFunc) LocateCell(_ context.Context, key CellKey) (CellSite, bool, error) {
	return f(key)
}

// 查到与查不到都记下; 外部服务出错即停, 之后的小区留到下一轮
func TestLookupRecordsHitsAndMissesAndStopsOnError(t *testing.T) {
	hit, miss, failing, later := CellKey{RAT: "lte", CellID: 1}, CellKey{RAT: "lte", CellID: 2}, CellKey{RAT: "lte", CellID: 3}, CellKey{RAT: "lte", CellID: 4}
	store := &lookupStore{pending: []CellKey{hit, miss, failing, later}, recorded: map[CellKey]*CellSite{}}
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	locator := locatorFunc(func(k CellKey) (CellSite, bool, error) {
		switch k {
		case hit:
			return CellSite{Lat: 1, Lon: 2, RangeM: 50}, true, nil
		case miss:
			return CellSite{}, false, nil
		}
		return CellSite{}, false, errors.New("unavailable")
	})
	l := NewLookup(store, func() []Source { return []Source{{Locator: locator}} }, func() time.Time { return now })
	l.pace = 0
	if err := l.RunOnce(context.Background()); err == nil {
		t.Fatal("外部服务出错应返回错误")
	}
	want := map[CellKey]*CellSite{hit: {Lat: 1, Lon: 2, RangeM: 50}, miss: nil}
	if !reflect.DeepEqual(store.recorded, want) || !store.retryBefore.Equal(now.Add(-30*24*time.Hour)) || !slices.Equal(store.shared, sharedNetworks) {
		t.Fatalf("recorded %+v retryBefore %v shared %+v", store.recorded, store.retryBefore, store.shared)
	}
}

// 前一个服务查不到才问下一个; 只问 460 的服务不问别国的小区; 要问的服务这一轮次数用完就停, 这个小区不记, 下一轮从前一个服务重问
func TestLookupAsksSourcesInOrderWithinRoundCap(t *testing.T) {
	first, second, foreign, capped := CellKey{RAT: "lte", MCC: 460, CellID: 1}, CellKey{RAT: "lte", MCC: 460, CellID: 2},
		CellKey{RAT: "lte", MCC: 238, CellID: 3}, CellKey{RAT: "lte", MCC: 460, CellID: 4}
	store := &lookupStore{pending: []CellKey{first, second, foreign, capped}, recorded: map[CellKey]*CellSite{}}
	var asked []string
	var current []Source
	open := locatorFunc(func(k CellKey) (CellSite, bool, error) {
		if k == first {
			current = current[1:]
		}
		asked = append(asked, fmt.Sprintf("open:%d", k.CellID))
		return CellSite{Lat: 1, RangeM: 50}, k == first, nil
	})
	domestic := locatorFunc(func(k CellKey) (CellSite, bool, error) {
		asked = append(asked, fmt.Sprintf("domestic:%d", k.CellID))
		return CellSite{Lat: 2, RangeM: 175}, true, nil
	})
	current = []Source{{Locator: open}, {Locator: domestic, MCC: 460, PerRound: 1}}
	reads := 0
	sources := func() []Source {
		reads++
		return current
	}
	l := NewLookup(store, sources, time.Now)
	l.pace = 0
	if err := l.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := map[CellKey]*CellSite{first: {Lat: 1, RangeM: 50}, second: {Lat: 2, RangeM: 175}, foreign: nil}
	if reads != 1 || !reflect.DeepEqual(store.recorded, want) || !slices.Equal(asked, []string{"open:1", "open:2", "domestic:2", "open:3", "open:4"}) {
		t.Fatalf("recorded %+v asked %v source reads %d", store.recorded, asked, reads)
	}

	// 只开了只问 460 的服务时, 别国的小区不问, 直接记为查不到
	store.pending = []CellKey{foreign, capped}
	store.recorded = map[CellKey]*CellSite{}
	asked = nil
	reads = 0
	if err := l.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	want = map[CellKey]*CellSite{foreign: nil, capped: {Lat: 2, RangeM: 175}}
	if reads != 1 || !slices.Equal(asked, []string{"domestic:4"}) || !reflect.DeepEqual(store.recorded, want) {
		t.Fatalf("recorded %+v asked %v source reads %d", store.recorded, asked, reads)
	}
}
