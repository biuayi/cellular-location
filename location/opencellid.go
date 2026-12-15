// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md

package location

import (
	"cmp"
	"compress/gzip"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Imported 是一个 MCC 的小区数, 按制式分
type Imported struct {
	MCC          int
	GSM, LTE, NR int
}

// 合并清洗的阈值, 只在合并时用
const (
	// freshYears 是新小区的年限: 基准日期往前这么多年内更新过的算新小区
	freshYears = 5
	// relocatedM 是位置区里旧小区离新小区中心的最远距离, 更远的认为这个位置区编号以前在别处用过
	relocatedM = 100000
)

// Merged 是一次合并的小区数, 各项按 MCC 排
type Merged struct {
	Kept []Imported
	// Renumbered 是同一制式、MCC、MNC 下同一 LTE/NR 小区号出现在多个位置区时丢掉的较旧记录
	Renumbered []Imported
	// Relocated 是离同一位置区新小区中心太远而丢掉的旧小区
	Relocated []Imported
}

// MergeFiles 读 OpenCellID 列顺序的离线小区文件, 合并去重并清洗后写成一份成品: 带表头的 gzip CSV, 按 MCC、制式、MNC、lac、cell_id 排序;
// mccs 为空时不按 MCC 筛; asOf 是判断新小区的基准日期; 成品可以再作为输入, 同一批输入、同一基准日期写出的成品逐字节相同
func MergeFiles(paths []string, mccs []int, asOf time.Time, w io.Writer) (Merged, error) {
	var m Merged
	sets, err := readFiles(paths, mccs)
	if err != nil {
		return m, err
	}
	fresh := asOf.AddDate(-freshYears, 0, 0).Unix()
	gz := gzip.NewWriter(w)
	out := csv.NewWriter(gz)
	if err := out.Write(strings.Split(header, ",")); err != nil {
		return m, err
	}
	for _, mcc := range slices.Sorted(maps.Keys(sets)) {
		renumbered, relocated := sets[mcc].clean(fresh)
		cells := sets[mcc].cells
		slices.SortFunc(cells, func(a, b cell) int {
			return cmp.Or(cmp.Compare(a.RAT, b.RAT), cmp.Compare(a.MNC, b.MNC), cmp.Compare(a.LAC, b.LAC), cmp.Compare(a.CellID, b.CellID))
		})
		for _, c := range cells {
			if err := out.Write(c.record()); err != nil {
				return m, err
			}
		}
		m.Kept = append(m.Kept, countCells(mcc, cells))
		m.Renumbered = append(m.Renumbered, countCells(mcc, renumbered))
		m.Relocated = append(m.Relocated, countCells(mcc, relocated))
	}
	out.Flush()
	if err := out.Error(); err != nil {
		return m, err
	}
	return m, gz.Close()
}

// ImportFiles 读 OpenCellID 列顺序的小区文件(通常是 MergeFiles 写出的成品), 按 MCC 整批替换这个 MCC 的小区; 一个 MCC 写入失败即停, 已写入的 MCC 保留
// 发布分片按随附的 SHA256SUMS 验证每个 MCC 的输入完整性；非分片由调用方保证覆盖整个 MCC。
func ImportFiles(ctx context.Context, store CellSiteStore, paths []string) ([]Imported, error) {
	sets, err := readImportFiles(ctx, paths)
	if err != nil {
		return nil, err
	}
	var out []Imported
	for _, mcc := range slices.Sorted(maps.Keys(sets)) {
		if err := store.ReplaceCellSites(ctx, mcc, sets[mcc].rows()); err != nil {
			return out, err
		}
		out = append(out, countCells(mcc, sets[mcc].cells))
	}
	return out, nil
}

// header 是 OpenCellID 的列, 成品只填用得到的几列
const header = "radio,mcc,net,area,cell,unit,lon,lat,range,samples,changeable,created,updated,averageSignal"

// readFiles 读全部文件, 按 MCC 合并; 文件可以是 gzip 或不压缩, 可以带表头, 字段可以带引号
func readFiles(paths []string, mccs []int) (map[int]*cellSet, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("location: 没有给文件")
	}
	sets := map[int]*cellSet{}
	for _, path := range paths {
		if err := readFile(path, mccs, sets); err != nil {
			return nil, err
		}
	}
	if len(sets) == 0 {
		return nil, fmt.Errorf("location: 文件里没有可导入的 GSM、LTE 或 NR 小区")
	}
	return sets, nil
}

func readFile(path string, mccs []int, sets map[int]*cellSet) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("location: %s 不是 gzip: %w", path, err)
		}
		r = gz
	}
	if err := parseCells(r, mccs, sets); err != nil {
		return fmt.Errorf("location: %s: %w", path, err)
	}
	return nil
}

type cell struct {
	CellSiteRow
	samples          int
	created, updated int64
}

func (c cell) record() []string {
	return []string{strings.ToUpper(c.RAT), strconv.Itoa(c.MCC), strconv.Itoa(c.MNC), strconv.Itoa(c.LAC), strconv.FormatInt(c.CellID, 10), "",
		strconv.FormatFloat(c.Lon, 'f', -1, 64), strconv.FormatFloat(c.Lat, 'f', -1, 64), strconv.Itoa(c.RangeM), strconv.Itoa(c.samples), "",
		strconv.FormatInt(c.created, 10), strconv.FormatInt(c.updated, 10), ""}
}

// cellSet 按小区去重, 保留更新时刻较新的, 一样新时取后加入的
type cellSet struct {
	index map[CellKey]int
	cells []cell
}

func (s *cellSet) add(c cell) {
	if s.index == nil {
		s.index = map[CellKey]int{}
	}
	i, ok := s.index[c.CellKey]
	if !ok {
		s.index[c.CellKey] = len(s.cells)
		s.cells = append(s.cells, c)
	} else if c.updated >= s.cells[i].updated {
		s.cells[i] = c
	}
}

func (s *cellSet) rows() []CellSiteRow {
	out := make([]CellSiteRow, len(s.cells))
	for i, c := range s.cells {
		out[i] = c.CellSiteRow
	}
	return out
}

// clean 按制式丢掉同一 LTE/NR 小区号在其他位置区的较旧记录, 再丢掉离同一位置区新小区中心太远的旧小区; fresh 及以后更新过的是新小区
func (s *cellSet) clean(fresh int64) (renumbered, relocated []cell) {
	type id struct {
		rat    string
		mnc    int
		cellID int64
	}
	newest := map[id]int{}
	for i, c := range s.cells {
		k := id{c.RAT, c.MNC, c.CellID}
		if j, ok := newest[k]; (c.RAT == "lte" || c.RAT == "nr") && (!ok || c.updated >= s.cells[j].updated) {
			newest[k] = i
		}
	}
	var kept []cell
	for i, c := range s.cells {
		if (c.RAT == "lte" || c.RAT == "nr") && newest[id{c.RAT, c.MNC, c.CellID}] != i {
			renumbered = append(renumbered, c)
			continue
		}
		kept = append(kept, c)
	}
	type center struct {
		lat, lon float64
		n        int
	}
	centers := map[AreaKey]*center{}
	area := func(c cell) AreaKey { return AreaKey{RAT: c.RAT, MCC: c.MCC, MNC: c.MNC, LAC: c.LAC} }
	for _, c := range kept {
		if c.updated < fresh {
			continue
		}
		ctr := centers[area(c)]
		if ctr == nil {
			ctr = &center{}
			centers[area(c)] = ctr
		}
		ctr.lat, ctr.lon, ctr.n = ctr.lat+c.Lat, ctr.lon+c.Lon, ctr.n+1
	}
	s.cells, s.index = s.cells[:0], nil
	for _, c := range kept {
		if ctr := centers[area(c)]; ctr != nil && c.updated < fresh && distanceM(ctr.lat/float64(ctr.n), ctr.lon/float64(ctr.n), c.Lat, c.Lon) > relocatedM {
			relocated = append(relocated, c)
			continue
		}
		s.cells = append(s.cells, c)
	}
	return renumbered, relocated
}

func countCells(mcc int, cells []cell) Imported {
	n := Imported{MCC: mcc}
	for _, c := range cells {
		switch c.RAT {
		case "gsm":
			n.GSM++
		case "nr":
			n.NR++
		default:
			n.LTE++
		}
	}
	return n
}

// parseCells 读 OpenCellID 列顺序的 CSV: radio,mcc,net,area,cell,unit,lon,lat,range,samples,changeable,created,updated,...;
// 首行是表头时跳过; created、updated 是 Unix 秒或 UTC 的「年-月-日 时:分:秒」; 只收 GSM、LTE 与 NR, mccs 不为空时只收其中的 MCC
func parseCells(r io.Reader, mccs []int, sets map[int]*cellSet) error {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = true
	for line := 1; ; line++ {
		rec, err := reader.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if line == 1 && rec[0] == "radio" {
			continue
		}
		if len(rec) < 13 {
			return fmt.Errorf("第 %d 行列数不够", line)
		}
		rat := strings.ToLower(rec[0])
		if rat != "gsm" && rat != "lte" && rat != "nr" {
			continue
		}
		var c cell
		c.RAT = rat
		ints := []*int{&c.MCC, &c.MNC, &c.LAC, &c.RangeM, &c.samples}
		for i, col := range []int{1, 2, 3, 8, 9} {
			if *ints[i], err = strconv.Atoi(rec[col]); err != nil {
				return fmt.Errorf("第 %d 行: %w", line, err)
			}
		}
		if len(mccs) > 0 && !slices.Contains(mccs, c.MCC) {
			continue
		}
		if c.CellID, err = strconv.ParseInt(rec[4], 10, 64); err != nil {
			return fmt.Errorf("第 %d 行: %w", line, err)
		}
		if c.Lon, err = strconv.ParseFloat(rec[6], 64); err != nil {
			return fmt.Errorf("第 %d 行: %w", line, err)
		}
		if c.Lat, err = strconv.ParseFloat(rec[7], 64); err != nil {
			return fmt.Errorf("第 %d 行: %w", line, err)
		}
		if c.created, err = parseTime(rec[11]); err != nil {
			return fmt.Errorf("第 %d 行: %w", line, err)
		}
		if c.updated, err = parseTime(rec[12]); err != nil {
			return fmt.Errorf("第 %d 行: %w", line, err)
		}
		if sets[c.MCC] == nil {
			sets[c.MCC] = &cellSet{}
		}
		sets[c.MCC].add(c)
	}
}

// parseTime 认 Unix 秒与 OpenCellID 历史快照里 UTC 的「年-月-日 时:分:秒」
func parseTime(s string) (int64, error) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	t, err := time.Parse(time.DateTime, s)
	if err != nil {
		return 0, fmt.Errorf("时刻 %q 认不出", s)
	}
	return t.Unix(), nil
}
