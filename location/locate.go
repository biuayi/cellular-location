// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md

// Package location 按会话上报的网络与小区估计位置: 小区查 OpenCellID 的位置数据, 查不到时按 MCC 给国家、按 MCC 加 MNC 给运营商
package location

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/csv"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	//go:embed mccmnc/countries.csv
	countriesCSV []byte
	//go:embed mccmnc/operators.csv
	operatorsCSV []byte

	countries = loadTable(countriesCSV, 1)
	operators = loadTable(operatorsCSV, 2)
)

// loadTable 读对照表, 前 keyCols 列拼成键, 最后一列是值; 表随代码打包, 格式不对直接 panic
func loadTable(raw []byte, keyCols int) map[string]string {
	rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil || len(rows) < 2 {
		panic("location: 对照表格式不对")
	}
	out := make(map[string]string, len(rows)-1)
	for _, row := range rows[1:] {
		out[strings.Join(row[:keyCols], "-")] = row[keyCols]
	}
	return out
}

// 坐标的来源
const (
	BasisCell = "cell"
	BasisSite = "site"
	BasisArea = "area"
)

// minCellRangeM 是小区覆盖半径与各级误差半径的下限; 来源里更小的值多是观测点太少, 不代表覆盖范围
const minCellRangeM = 1000

// 设备离小区库内坐标的偏差按二维正态估计: LTE/NR 小区 RSRP 不低于 strongRSRP 时标准差取 strongSigmaM, 每弱 sigmaDecadeDB 分贝放大到 10 倍
const (
	strongRSRP    = -85
	strongSigmaM  = 150
	sigmaDecadeDB = 40
)

// rangeSigmas 是误差半径相对标准差的倍数, 二维正态下约 95% 的点落在这个半径内
const rangeSigmas = 2.45

// minFusedRangeM 是多个基站互相印证时误差半径的下限
const minFusedRangeM = 100

// maxAreaRangeM 是各级误差半径的上限, 超过时中心点不能代表设备位置
const maxAreaRangeM = 20000

// Location 是一次会话的估计位置; Country、Operator 为空表示认不出; 没有坐标时 Lat、Lon、RangeM 为 nil, Basis 为空
type Location struct {
	Country  string
	Operator string
	Lat, Lon *float64
	RangeM   *int
	Basis    string
}

type candidate struct {
	key  CellKey
	rsrp *int
}

// sharedNetworks 是共用基站的运营商: 中国联通与中国电信, 中国移动与中国广电; LTE 与 NR 同样适用
var sharedNetworks = []SharedNetwork{
	{MCC: 460, MNC: 1, Partner: 11}, {MCC: 460, MNC: 11, Partner: 1},
	{MCC: 460, MNC: 0, Partner: 15}, {MCC: 460, MNC: 15, Partner: 0},
}

// candidates 列出服务小区与邻区, 同一 lac 加 cell_id 以不同 MNC 出现多行时都留着, 由 Locate 取第一个查得到的;
// LTE/NR 下注册的运营商与别家共用基站时, 服务小区紧接着按另一家的编号再列一行
func candidates(n SessionNetwork, c SessionCell) []candidate {
	serving := cellKey(n.RAT, n.MCC, n.MNC, c.LAC, c.CellID)
	out := []candidate{{key: serving, rsrp: c.RSRP}}
	for _, s := range sharedNetworks {
		if (serving.RAT == "lte" || serving.RAT == "nr") && s.MCC == serving.MCC && s.MNC == serving.MNC {
			shared := serving
			shared.MNC = s.Partner
			out = append(out, candidate{key: shared, rsrp: c.RSRP})
		}
	}
	for _, nb := range c.Neighbors {
		out = append(out, candidate{key: cellKey(n.RAT, nb.MCC, nb.MNC, nb.LAC, nb.CellID), rsrp: nb.RSRP})
	}
	return out
}

func cellKey(rat, mcc, mnc string, lac int, cellID int64) CellKey {
	m, _ := strconv.Atoi(mcc)
	n, _ := strconv.Atoi(mnc)
	return CellKey{RAT: rat, MCC: m, MNC: n, LAC: lac, CellID: cellID}
}

// Keys 列出一次会话要查的小区
func Keys(n *SessionNetwork, c *SessionCell) []CellKey {
	if n == nil || c == nil {
		return nil
	}
	var out []CellKey
	for _, cand := range candidates(*n, *c) {
		out = append(out, cand.key)
	}
	return out
}

// UnmatchedLTE 列出没查到的 LTE/NR 小区, 它们再不看 lac 只按小区号找一次; 运营商改过位置区编号时旧数据里的 lac 与设备报的不同
func UnmatchedLTE(keys []CellKey, sites map[CellKey]CellSite) []CellKey {
	var out []CellKey
	for _, k := range keys {
		if _, ok := sites[k]; !ok && (k.RAT == "lte" || k.RAT == "nr") {
			out = append(out, k)
		}
	}
	return out
}

func areaOf(k CellKey) AreaKey {
	return AreaKey{RAT: k.RAT, MCC: k.MCC, MNC: k.MNC, LAC: k.LAC}
}

// Areas 列出一次会话服务小区与邻区所在的位置区, 服务小区的在前
func Areas(n *SessionNetwork, c *SessionCell) []AreaKey {
	var out []AreaKey
	for _, k := range Keys(n, c) {
		out = append(out, areaOf(k))
	}
	return out
}

// Sites 列出一次 LTE 会话服务小区与邻区所在的基站, 服务小区的在前, 邻区按 RSRP 从强到弱, 没报 RSRP 的在后; 不是 LTE 时为空
// NR 不按基站近似: NCI 高位是 gNB ID、低位是小区号, 切分位数由运营商配置(4~14 位), 没有固定移位可分出同基站的扇区
func Sites(n *SessionNetwork, c *SessionCell) []SiteKey {
	if n == nil || c == nil || n.RAT != "lte" {
		return nil
	}
	cands := candidates(*n, *c)
	slices.SortStableFunc(cands[len(cands)-len(c.Neighbors):], func(a, b candidate) int {
		if a.rsrp == nil || b.rsrp == nil {
			return cmp.Compare(btoi(a.rsrp == nil), btoi(b.rsrp == nil))
		}
		return cmp.Compare(*b.rsrp, *a.rsrp)
	})
	out := make([]SiteKey, len(cands))
	for i, cand := range cands {
		out[i] = SiteKey{AreaKey: areaOf(cand.key), ENB: cand.key.CellID >> 8}
	}
	return out
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// HistoryWindow 是借用同一设备其他会话报的邻区时, 在本会话拨通时刻前后各看的时长
const HistoryWindow = 30 * 24 * time.Hour

// WithHistory 把同一台设备在本会话拨通前后 HistoryWindow 内、服务小区相同的其他会话报的邻区补进本会话;
// 本会话自己报的优先, 同一邻区取拨通时刻离本会话最近那次的; 设备不搬时服务小区不变, 服务小区变了就不借
func WithHistory(at time.Time, n SessionNetwork, c SessionCell, history []DeviceSession) SessionCell {
	type nbKey struct {
		mcc, mnc string
		lac      int
		cellID   int64
	}
	out := c
	out.Neighbors = slices.Clone(c.Neighbors)
	own := map[nbKey]bool{}
	for _, nb := range c.Neighbors {
		own[nbKey{nb.MCC, nb.MNC, nb.LAC, nb.CellID}] = true
	}
	borrowed := map[nbKey]int{}
	gaps := map[nbKey]time.Duration{}
	for _, h := range history {
		gap := (h.StartedAt.Sub(at)).Abs()
		if h.Network == nil || h.Cell == nil || *h.Network != n || h.Cell.LAC != c.LAC || h.Cell.CellID != c.CellID || gap > HistoryWindow {
			continue
		}
		for _, nb := range h.Cell.Neighbors {
			k := nbKey{nb.MCC, nb.MNC, nb.LAC, nb.CellID}
			if own[k] {
				continue
			}
			if i, ok := borrowed[k]; ok {
				if gap < gaps[k] {
					out.Neighbors[i], gaps[k] = nb, gap
				}
				continue
			}
			borrowed[k], gaps[k] = len(out.Neighbors), gap
			out.Neighbors = append(out.Neighbors, nb)
		}
	}
	return out
}

// Known 是为一批会话查到的小区数据
type Known struct {
	Sites map[CellKey]CellSite
	// Bases 是基站在所给位置区已收录的扇区, Moved 是同一基站在别的位置区已收录的扇区合在一起, 都以所给位置区的键给出
	Bases, Moved map[SiteKey]AreaSpread
	Areas        map[AreaKey]AreaSpread
}

// Locate 估计一次会话的位置, 没有 network 时回 nil
// 查得到的小区离信号最强的那个超过上限的不用; 每个小区按 cellSigmaM 给一个偏差标准差, 估计点取以方差倒数为权的质心;
// 误差半径取合成标准差的 rangeSigmas 倍, 各小区到估计点的距离超出各自标准差所能解释的范围时按超出的比例放大;
// 命中的小区来自不止一个基站时半径不小于 minFusedRangeM, 否则不小于这些小区覆盖半径中最小的, 覆盖半径不足下限的按下限算; 半径超过上限时不给坐标;
// 小区都查不到时按 Sites 的顺序取 LTE 基站其他扇区的中心点与散布半径: 先看同一位置区的, 再看别的位置区的, 后者的中心点须落在设备报的位置区圈内;
// 再取服务小区所在位置区的; 半径超过上限的不用, 不足下限的按下限
func Locate(n *SessionNetwork, c *SessionCell, k Known) *Location {
	if n == nil {
		return nil
	}
	loc := &Location{Country: countries[n.MCC], Operator: operators[n.MCC+"-"+n.MNC]}
	if c == nil {
		return loc
	}
	type found struct {
		site  CellSite
		rsrp  *int
		sigma float64
		base  int64
	}
	var hits []found
	seen := map[[2]int64]bool{}
	for _, cand := range candidates(*n, *c) {
		id := [2]int64{int64(cand.key.LAC), cand.key.CellID}
		site, ok := k.Sites[cand.key]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		// 只有 LTE 的小区号分得出基站, NR 的 NCI 切分随运营商而变、其他制式都当作同一个基站
		var base int64
		if n.RAT == "lte" {
			base = cand.key.CellID >> 8
		}
		hits = append(hits, found{site, cand.rsrp, cellSigmaM(n.RAT, site, cand.rsrp), base})
	}
	if len(hits) == 0 {
		if s, ok := siteSpread(n, c, k); ok {
			r := max(s.RangeM, minCellRangeM)
			loc.Lat, loc.Lon, loc.RangeM, loc.Basis = &s.Lat, &s.Lon, &r, BasisSite
		} else if a, ok := k.Areas[Areas(n, c)[0]]; ok && a.RangeM <= maxAreaRangeM {
			r := max(a.RangeM, minCellRangeM)
			loc.Lat, loc.Lon, loc.RangeM, loc.Basis = &a.Lat, &a.Lon, &r, BasisArea
		}
		return loc
	}
	// 同号小区可能在库里匹配到外地, 离信号最强的那个太远的不用
	anchor := hits[0]
	for _, h := range hits {
		if h.rsrp != nil && (anchor.rsrp == nil || *h.rsrp > *anchor.rsrp) {
			anchor = h
		}
	}
	hits = slices.DeleteFunc(hits, func(h found) bool {
		return distanceM(anchor.site.Lat, anchor.site.Lon, h.site.Lat, h.site.Lon) > maxAreaRangeM
	})
	// 以第一个小区为原点累加偏移, 只有一个小区或坐标相同时结果就是库内坐标本身
	lat, lon := hits[0].site.Lat, hits[0].site.Lon
	var dLat, dLon, total float64
	for _, h := range hits {
		w := 1 / (h.sigma * h.sigma)
		dLat += (h.site.Lat - lat) * w
		dLon += (h.site.Lon - lon) * w
		total += w
	}
	lat, lon = lat+dLat/total, lon+dLon/total
	var excess float64
	floor := math.Inf(1)
	bases := map[int64]bool{}
	for _, h := range hits {
		d := distanceM(lat, lon, h.site.Lat, h.site.Lon) / h.sigma
		excess += d * d
		floor = math.Min(floor, float64(max(h.site.RangeM, minCellRangeM)))
		bases[h.base] = true
	}
	radius := rangeSigmas / math.Sqrt(total)
	if len(hits) > 1 {
		radius *= math.Max(1, math.Sqrt(excess/float64(2*(len(hits)-1))))
	}
	if len(bases) > 1 {
		floor = minFusedRangeM
	}
	r := int(math.Round(math.Max(radius, floor)))
	if r > maxAreaRangeM {
		return loc
	}
	loc.Lat, loc.Lon, loc.RangeM, loc.Basis = &lat, &lon, &r, BasisCell
	return loc
}

// cellSigmaM 是设备离小区库内坐标的偏差标准差: LTE/NR 报了 RSRP 时按信号强弱取, 否则按覆盖半径折算
func cellSigmaM(rat string, site CellSite, rsrp *int) float64 {
	if (rat != "lte" && rat != "nr") || rsrp == nil {
		return float64(max(site.RangeM, minCellRangeM)) / rangeSigmas
	}
	return strongSigmaM * math.Pow(10, float64(max(strongRSRP-*rsrp, 0))/sigmaDecadeDB)
}

// siteSpread 按 Sites 的顺序找第一个能用的基站近似
func siteSpread(n *SessionNetwork, c *SessionCell, k Known) (AreaSpread, bool) {
	for _, s := range Sites(n, c) {
		if b, ok := k.Bases[s]; ok && b.RangeM <= maxAreaRangeM {
			return b, true
		}
		// 运营商改过位置区编号时同一基站登记在别的位置区; 基站号在运营商内不唯一, 所以中心点须落在设备报的位置区圈内
		m, ok := k.Moved[s]
		a, inArea := k.Areas[s.AreaKey]
		if ok && inArea && m.RangeM <= maxAreaRangeM && a.RangeM <= maxAreaRangeM && distanceM(m.Lat, m.Lon, a.Lat, a.Lon) <= float64(a.RangeM) {
			return m, true
		}
	}
	return AreaSpread{}, false
}

// distanceM 是两点间的大圆距离, 米
func distanceM(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusM = 6371000
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusM * math.Asin(math.Sqrt(a))
}
