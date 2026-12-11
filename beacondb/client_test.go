// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md

package beacondb

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/biuayi/cellular-location/location"
)

func TestLocateCellSendsOnlyCellAndDisablesFallbacks(t *testing.T) {
	var got map[string]any
	var agent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		agent = r.UserAgent()
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Error(err)
		}
		switch got["cellTowers"].([]any)[0].(map[string]any)["cellId"] {
		case float64(100859424):
			_, _ = w.Write([]byte(`{"location":{"lat":23.133831,"lng":113.266539},"accuracy":50}`))
		case float64(1):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":404,"message":"Not found"}}`))
		case float64(3):
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":400,"message":"Parse Error"}}`))
		case float64(4):
			w.WriteHeader(http.StatusForbidden)
		case float64(5):
			_, _ = w.Write([]byte(`{"accuracy":50}`))
		case float64(6):
			_, _ = w.Write([]byte(`{"location":{"lat":91,"lng":113},"accuracy":50}`))
		case float64(7):
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "cell-locator/test", srv.Client())
	key := location.CellKey{RAT: "lte", MCC: 460, MNC: 1, LAC: 29956, CellID: 100859424}
	site, found, err := c.LocateCell(context.Background(), key)
	if err != nil || !found || site != (location.CellSite{Lat: 23.133831, Lon: 113.266539, RangeM: 50}) {
		t.Fatalf("查到 %+v %v %v", site, found, err)
	}
	want := map[string]any{"considerIp": false, "fallbacks": map[string]any{"ipf": false, "lacf": false},
		"cellTowers": []any{map[string]any{"radioType": "lte", "mobileCountryCode": float64(460), "mobileNetworkCode": float64(1),
			"locationAreaCode": float64(29956), "cellId": float64(100859424)}}}
	if b, _ := json.Marshal(got); string(b) != mustJSON(t, want) || agent != "cell-locator/test" {
		t.Fatalf("请求 %s UA %q", b, agent)
	}
	for _, id := range []int64{1, 3, 4, 5, 6} {
		key.CellID = id
		if _, found, err := c.LocateCell(context.Background(), key); found || err != nil {
			t.Fatalf("小区 %d: 429 以外的 4xx 与内容不合规的 200 应为查不到: %v %v", id, found, err)
		}
	}
	for _, id := range []int64{2, 7} {
		key.CellID = id
		if _, _, err := c.LocateCell(context.Background(), key); err == nil {
			t.Fatalf("小区 %d: 5xx 与 429 应报错", id)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
