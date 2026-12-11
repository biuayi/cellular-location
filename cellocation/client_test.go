// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md

package cellocation

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/biuayi/cellular-location/location"
)

func TestLocateCellAsksWGS84AndClassifiesReplies(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		switch r.URL.Query().Get("ci") {
		case "157374155":
			_, _ = w.Write([]byte(`{"errcode": 0, "lat": "23.121291", "lon": "113.438388", "radius": "2266", "address": "广东省广州市黄埔区"}`))
		case "1":
			_, _ = w.Write([]byte(`{"errcode": 10001, "lat": "0.0", "lon": "0.0", "radius": "0", "address": ""}`))
		case "2":
			_, _ = w.Write([]byte(`{"errcode": 10000, "lat": "0.0", "lon": "0.0", "radius": "0", "address": ""}`))
		case "3":
			_, _ = w.Write([]byte(`{"errcode": 0, "lat": "0.0", "lon": "0.0", "radius": "0", "address": ""}`))
		case "4":
			_, _ = w.Write([]byte(`{"errcode": 0, "lat": "91", "lon": "113", "radius": "100", "address": ""}`))
		case "5":
			_, _ = w.Write([]byte(`{"errcode": 10002}`))
		case "6":
			_, _ = w.Write([]byte(`查询次数超限`))
		case "7":
			w.WriteHeader(http.StatusForbidden)
		case "8":
			_, _ = w.Write([]byte(`{"msg": "exceeded"}`))
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	c := New(srv.URL+"/cell/", srv.Client())
	key := location.CellKey{RAT: "lte", MCC: 460, MNC: 0, LAC: 10331, CellID: 157374155}
	site, found, err := c.LocateCell(context.Background(), key)
	if err != nil || !found || site != (location.CellSite{Lat: 23.121291, Lon: 113.438388, RangeM: 2266}) {
		t.Fatalf("查到 %+v %v %v", site, found, err)
	}
	if query != "ci=157374155&coord=wgs84&lac=10331&mcc=460&mnc=0&output=json" {
		t.Fatalf("请求 %s", query)
	}
	for _, id := range []int64{1, 2, 3, 4} {
		key.CellID = id
		if _, found, err := c.LocateCell(context.Background(), key); found || err != nil {
			t.Fatalf("小区 %d: 没有结果、参数错误与坐标不合规应为查不到: %v %v", id, found, err)
		}
	}
	for _, id := range []int64{5, 6, 7, 8, 9} {
		key.CellID = id
		if _, _, err := c.LocateCell(context.Background(), key); err == nil {
			t.Fatalf("小区 %d: 认不出的回复应为出错", id)
		}
	}
}
