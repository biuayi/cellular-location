#!/usr/bin/env bash
# 把 verdon/ 里的全球数据源合并清洗成一份成品 verdon/merged.csv.gz.
# MCC 在清洗阶段筛选(全球文件只在合并解析时按所选 MCC 收行).
# 清洗规则(见 docs/design.md 与 location.MergeFiles):
#   - 同一小区多来源取 updated 较新者(不按样本数过滤);
#   - LTE 同一小区号出现在多个位置区只留最新一条;
#   - 旧小区离所在位置区(近 5 年更新的小区)中心超过 100 km 的丢弃.
# 用法: scripts/clean-data.sh [MCC ...]   缺省: 460 238 240
set -euo pipefail

cd "$(dirname "$0")/.." || exit 1
OUT="${VERDON_DIR:-verdon}"
if [ "$#" -gt 0 ]; then
    MCCS="$*"
else
    MCCS="${MCCS:-460 238 240}"
fi
mcc_arg="$(echo "$MCCS" | tr ' ' ',')"

inputs=()
for f in "$OUT"/cell_towers.csv.gz "$OUT"/ocid2021-snapshot.csv.gz "$OUT"/mls-final.csv.gz; do
    [ -f "$f" ] && inputs+=("$f") || echo "missing (skipped): $f"
done
if [ "${#inputs[@]}" -eq 0 ]; then
    echo "no inputs in $OUT/; run scripts/download-data.sh first" >&2
    exit 1
fi

echo "inputs: ${inputs[*]}"
go run ./cmd/merge-cells -merge-cells "$OUT/merged.csv.gz" -cells-mcc "$mcc_arg" "${inputs[@]}"
echo "output: $OUT/merged.csv.gz ($(stat -c%s "$OUT/merged.csv.gz") bytes)"
