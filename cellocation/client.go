// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md

// Package cellocation 是 cellocation 国内单基站查询接口的适配器, 实现 location.CellLocator; 只有 MCC 460 的小区才问
package cellocation

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/biuayi/cellular-location/location"
)

// MCC 是这个接口能查的国家代码
const MCC = 460

type client struct {
	url  string
	http *http.Client
}

// New 返回按 url 调单基站查询的 CellLocator
func New(url string, httpClient *http.Client) location.CellLocator {
	return client{url: url, http: httpClient}
}

type response struct {
	ErrCode *int   `json:"errcode"`
	Lat     string `json:"lat"`
	Lon     string `json:"lon"`
	Radius  string `json:"radius"`
}

func (c client) LocateCell(ctx context.Context, key location.CellKey) (location.CellSite, bool, error) {
	q := url.Values{}
	q.Set("mcc", strconv.Itoa(key.MCC))
	q.Set("mnc", strconv.Itoa(key.MNC))
	q.Set("lac", strconv.Itoa(key.LAC))
	q.Set("ci", strconv.FormatInt(key.CellID, 10))
	q.Set("coord", "wgs84")
	q.Set("output", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"?"+q.Encode(), nil)
	if err != nil {
		return location.CellSite{}, false, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return location.CellSite{}, false, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	if err != nil {
		return location.CellSite{}, false, err
	}
	// 文档没写超出免费额度时怎么回, 认不出的回复都当出错停这一轮, 免得把没问成的记成查不到
	var out response
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &out) != nil || out.ErrCode == nil {
		return location.CellSite{}, false, fmt.Errorf("cellocation: HTTP %d: %s", resp.StatusCode, raw)
	}
	switch *out.ErrCode {
	case 0:
	case 10000, 10001:
		// 10000 是参数错误, 10001 是没有结果
		return location.CellSite{}, false, nil
	default:
		return location.CellSite{}, false, fmt.Errorf("cellocation: errcode %d", *out.ErrCode)
	}
	lat, errLat := strconv.ParseFloat(out.Lat, 64)
	lon, errLon := strconv.ParseFloat(out.Lon, 64)
	radius, errRadius := strconv.Atoi(out.Radius)
	if errLat != nil || errLon != nil || errRadius != nil || radius < 0 || lat < -90 || lat > 90 || lon < -180 || lon > 180 || (lat == 0 && lon == 0) {
		return location.CellSite{}, false, nil
	}
	return location.CellSite{Lat: lat, Lon: lon, RangeM: radius}, true, nil
}
