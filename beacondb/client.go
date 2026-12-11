// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md

// Package beacondb 是 beaconDB 地理定位接口的适配器, 实现 location.CellLocator; 请求只带小区标识, 关掉按 IP 与按位置区的估计
package beacondb

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"

	"github.com/biuayi/cellular-location/location"
)

type client struct {
	url, userAgent string
	http           *http.Client
}

// New 返回按 url 调 geolocate 的 CellLocator; userAgent 是 beaconDB 要求的客户端标识
func New(url, userAgent string, httpClient *http.Client) location.CellLocator {
	return client{url: url, userAgent: userAgent, http: httpClient}
}

type cellTower struct {
	RadioType         string `json:"radioType"`
	MobileCountryCode int    `json:"mobileCountryCode"`
	MobileNetworkCode int    `json:"mobileNetworkCode"`
	LocationAreaCode  int    `json:"locationAreaCode"`
	CellID            int64  `json:"cellId"`
}

type request struct {
	ConsiderIP bool            `json:"considerIp"`
	Fallbacks  map[string]bool `json:"fallbacks"`
	CellTowers []cellTower     `json:"cellTowers"`
}

type response struct {
	Location *struct {
		Lat float64 `json:"lat"`
		Lng float64 `json:"lng"`
	} `json:"location"`
	Accuracy float64 `json:"accuracy"`
}

func (c client) LocateCell(ctx context.Context, key location.CellKey) (location.CellSite, bool, error) {
	body, err := json.Marshal(request{
		Fallbacks:  map[string]bool{"ipf": false, "lacf": false},
		CellTowers: []cellTower{{key.RAT, key.MCC, key.MNC, key.LAC, key.CellID}},
	})
	if err != nil {
		return location.CellSite{}, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return location.CellSite{}, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return location.CellSite{}, false, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	if err != nil {
		return location.CellSite{}, false, err
	}
	// 429 以外的 4xx 与内容不合规的 200 都和查不到一样记下, 免得每轮都卡在同一个小区上
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
		return location.CellSite{}, false, fmt.Errorf("beacondb: HTTP %d: %s", resp.StatusCode, raw)
	}
	if resp.StatusCode != http.StatusOK {
		return location.CellSite{}, false, nil
	}
	var out response
	if err := json.Unmarshal(raw, &out); err != nil || out.Location == nil || out.Accuracy < 0 || out.Accuracy > math.MaxInt32 ||
		out.Location.Lat < -90 || out.Location.Lat > 90 || out.Location.Lng < -180 || out.Location.Lng > 180 {
		return location.CellSite{}, false, nil
	}
	return location.CellSite{Lat: out.Location.Lat, Lon: out.Location.Lng, RangeM: int(out.Accuracy + 0.5)}, true, nil
}
