// SPDX-License-Identifier: GPL-2.0-only

package location

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type importShard struct {
	root, rel string
	mcc, mnc  int
}

// shardPath 识别发布分片的相对目录结构，不限制输出根目录。
func shardPath(path string) (importShard, bool) {
	path = filepath.Clean(path)
	if filepath.Base(path) != "data.csv.gz" {
		return importShard{}, false
	}
	mncDir := filepath.Dir(path)
	mccDir := filepath.Dir(mncDir)
	mccName, mncName := filepath.Base(mccDir), filepath.Base(mncDir)
	decimal := func(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }
	if !decimal(mccName) || !decimal(mncName) {
		return importShard{}, false
	}
	mcc, errMCC := strconv.Atoi(mccName)
	mnc, errMNC := strconv.Atoi(mncName)
	if errMCC != nil || errMNC != nil {
		return importShard{}, false
	}
	return importShard{root: filepath.Dir(mccDir), rel: filepath.Join(mccName, mncName, "data.csv.gz"), mcc: mcc, mnc: mnc}, true
}

func readImportFiles(ctx context.Context, paths []string) (map[int]*cellSet, error) {
	var shards []importShard
	for _, path := range paths {
		s, ok := shardPath(path)
		if !ok {
			continue
		}
		root, err := filepath.Abs(s.root)
		if err != nil {
			return nil, err
		}
		s.root = root
		shards = append(shards, s)
	}
	if len(shards) == 0 {
		return readFiles(paths, nil)
	}
	if len(shards) != len(paths) {
		return nil, fmt.Errorf("location: 分片不能与非分片文件一起导入")
	}
	root := shards[0].root
	selected := make(map[string]bool, len(shards))
	mccs := make(map[int]bool)
	for _, s := range shards {
		if s.root != root {
			return nil, fmt.Errorf("location: 不能混用不同发布目录的分片")
		}
		if selected[s.rel] {
			return nil, fmt.Errorf("location: 重复分片 %s", s.rel)
		}
		selected[s.rel], mccs[s.mcc] = true, true
	}
	sums, err := readShardHashes(root, selected, mccs)
	if err != nil {
		return nil, err
	}
	sets := make(map[int]*cellSet)
	for _, s := range shards {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := readImportShard(s, sums[s.rel], sets); err != nil {
			return nil, err
		}
	}
	return sets, nil
}

func readShardHashes(root string, selected map[string]bool, mccs map[int]bool) (map[string]string, error) {
	manifest := filepath.Join(root, "SHA256SUMS")
	f, err := os.Open(manifest)
	if err != nil {
		return nil, fmt.Errorf("location: 读取分片清单 %s: %w", manifest, err)
	}
	defer f.Close()
	sums := make(map[string]string, len(selected))
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) == 0 {
			continue
		}
		if len(parts) != 2 {
			return nil, fmt.Errorf("location: 分片清单 %s 格式错误", manifest)
		}
		rel := filepath.FromSlash(strings.TrimPrefix(parts[1], "*"))
		s, ok := shardPath(rel)
		if !ok || s.root != "." || !mccs[s.mcc] {
			continue
		}
		if !selected[s.rel] {
			return nil, fmt.Errorf("location: MCC %d 的分片不完整，缺少 %s", s.mcc, s.rel)
		}
		sum, err := hex.DecodeString(parts[0])
		if _, dup := sums[s.rel]; dup || err != nil || len(sum) != sha256.Size {
			return nil, fmt.Errorf("location: 分片 %s 的校验值无效或重复", s.rel)
		}
		sums[s.rel] = strings.ToLower(parts[0])
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	for rel := range selected {
		if _, ok := sums[rel]; !ok {
			return nil, fmt.Errorf("location: 分片 %s 不在发布清单中", rel)
		}
	}
	return sums, nil
}

func readImportShard(s importShard, sum string, sets map[int]*cellSet) error {
	path := filepath.Join(s.root, s.rel)
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	gz, err := gzip.NewReader(io.TeeReader(f, hash))
	if err != nil {
		return fmt.Errorf("location: %s: %w", path, err)
	}
	defer gz.Close()
	local := make(map[int]*cellSet)
	if err := parseCells(gz, nil, local); err != nil {
		return fmt.Errorf("location: %s: %w", path, err)
	}
	if hex.EncodeToString(hash.Sum(nil)) != sum {
		return fmt.Errorf("location: 分片 %s SHA-256 校验失败", s.rel)
	}
	src := local[s.mcc]
	if len(local) != 1 || src == nil {
		return fmt.Errorf("location: 分片 %s 的 MCC 与目录不符或没有可导入小区", s.rel)
	}
	dest := sets[s.mcc]
	if dest == nil {
		dest = &cellSet{}
		sets[s.mcc] = dest
	}
	for _, row := range src.cells {
		if row.MNC != s.mnc {
			return fmt.Errorf("location: 分片 %s 的 MNC 与目录不符", s.rel)
		}
		dest.add(row)
	}
	return nil
}
