// SPDX-License-Identifier: GPL-2.0-only
// 从 eim-server 抽取, 见 NOTICE.md
// merge-cells 离线合并去重小区文件: 多个 OpenCellID 列序 CSV/gzip 输入一份清洗后的 gzip 成品
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/biuayi/cellular-location/location"
)

func main() {
	out := flag.String("merge-cells", "", "output gzip file; positional args are input files")
	mccList := flag.String("cells-mcc", "", "keep only these comma-separated MCCs")
	asOfText := flag.String("cells-asof", "", "UTC date (YYYY-MM-DD) cells updated in the five years before count as fresh; default today")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "usage: merge-cells -merge-cells <out.gz> [-cells-mcc ...] [-cells-asof YYYY-MM-DD] <files...>")
		os.Exit(2)
	}
	if err := mergeCells(*out, *mccList, *asOfText, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "merge-cells:", err)
		os.Exit(1)
	}
}

// mergeCells 先写临时文件, 成功后才换上成品
func mergeCells(out, mccList, asOfText string, files []string) error {
	if !strings.HasSuffix(out, ".gz") {
		return fmt.Errorf("output %q must end in .gz", out)
	}
	asOf := time.Now().UTC().Truncate(24 * time.Hour)
	if asOfText != "" {
		var err error
		if asOf, err = time.Parse(time.DateOnly, asOfText); err != nil {
			return fmt.Errorf("invalid -cells-asof %q", asOfText)
		}
	}
	var mccs []int
	if mccList != "" {
		for _, s := range strings.Split(mccList, ",") {
			mcc, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil {
				return fmt.Errorf("invalid MCC %q", s)
			}
			mccs = append(mccs, mcc)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), ".merge-cells-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	merged, err := location.MergeFiles(files, mccs, asOf, tmp)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "as of", asOf.Format(time.DateOnly))
	fmt.Fprintln(os.Stdout, "kept:")
	printCellCounts(merged.Kept)
	fmt.Fprintln(os.Stdout, "dropped, same LTE/NR cell in another area with a newer update:")
	printCellCounts(merged.Renumbered)
	fmt.Fprintln(os.Stdout, "dropped, old cell over 100 km from the fresh cells of its area:")
	printCellCounts(merged.Relocated)
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), out)
}

func printCellCounts(counts []location.Imported) {
	for _, n := range counts {
		fmt.Fprintf(os.Stdout, "MCC %d: GSM %d, LTE %d, NR %d\n", n.MCC, n.GSM, n.LTE, n.NR)
	}
}
