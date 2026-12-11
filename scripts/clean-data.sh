#!/usr/bin/env bash
# 清洗全球数据源并按 MCC/MNC 拆分落盘: verdon/<mcc>/<mnc>/data.csv.gz (不再生成 merged.csv.gz).
# 流程: 全球文件先按 (mcc,mnc) 切片(只留 GSM/LTE/NR), 再逐个 (mcc,mnc) 用 merge-cells
#       合并该切片的各源(world/2021快照/MLS 最终导出)并执行清洗规则后写出 data.csv.gz.
# 清洗规则(见 docs/design.md 与 location.MergeFiles):
#   - 同一小区多来源取 updated 较新者(不按样本数过滤);
#   - LTE/NR 同一小区号出现在多个位置区只留最新一条;
#   - 旧小区离所在位置区(近 5 年更新的小区)中心超过 100 km 的丢弃.
# 用法: scripts/clean-data.sh [MCC ...]   缺省处理全球全部 MCC; 给参数则只处理所列 MCC.
set -euo pipefail

cd "$(dirname "$0")/.." || exit 1
OUT="${VERDON_DIR:-verdon}"
MCC_FILTER=""
if [ "$#" -gt 0 ]; then
    MCC_FILTER="$(echo "$*" | tr ' ' ',')"
fi

WORK="$(mktemp -d)"
BIN="$(mktemp -d)/merge-cells"
trap 'rm -rf "$WORK" "$(dirname "$BIN")"' EXIT
go build -o "$BIN" ./cmd/merge-cells

# split_by_mccmnc 输入 .csv.gz, 按 (mcc,mnc) 切出未压缩 csv 到 $WORK/<label>/<mcc>/<mnc>.csv
split_by_mccmnc() {
    local src="$1" label="$2"
    [ -f "$src" ] || { echo "missing (skipped): $src"; return 0; }
    echo "slicing $src -> $WORK/$label/<mcc>/<mnc>.csv"
    zcat "$src" | awk -F',' -v out="$WORK/$label" -v mccs="$MCC_FILTER" '
        BEGIN {
            if (mccs != "") { n = split(mccs, a, ","); for (i = 1; i <= n; i++) want[a[i]] = 1 }
        }
        NR == 1 { header = $0; next }
        {
            r = $1; gsub(/"/, "", r); m = $2; gsub(/"/, "", m); nn = $3; gsub(/"/, "", nn)
            if (mccs != "" && !(m in want)) next
            if (r == "GSM" || r == "LTE" || r == "NR" || r == "gsm" || r == "lte" || r == "nr") {
                k = m "/" nn
                if (!(k in seen)) {
                    system("mkdir -p " out "/" k)
                    print header > (out "/" k ".csv")
                    seen[k] = 1
                }
                print $0 > (out "/" k ".csv")
            }
        }'
}

split_by_mccmnc "$OUT/cell_towers.csv.gz" world
split_by_mccmnc "$OUT/ocid2021-snapshot.csv.gz" snap
split_by_mccmnc "$OUT/mls-final.csv.gz" mls

# 清掉旧产物(整批重建, 避免残留已不存在的 MCC/MNC 目录)
rm -f "$OUT/merged.csv.gz"
rm -rf "$OUT/by-mcc"
if [ -z "$MCC_FILTER" ]; then
    find "$OUT" -maxdepth 1 -type d -regex '.*/[0-9]\+$' -exec rm -rf {} +
fi

count=0
declare -A seen_pairs=()
for f in "$WORK"/world/*/*.csv "$WORK"/snap/*/*.csv "$WORK"/mls/*/*.csv; do
    [ -f "$f" ] || continue
    rest="${f#$WORK/}"            # <label>/<mcc>/<mnc>.csv
    mcc="$(basename "$(dirname "$rest")")"
    mnc_base="$(basename "$rest" .csv)"
    key="$mcc/$mnc_base"
    [ -n "${seen_pairs[$key]:-}" ] && continue
    seen_pairs[$key]=1
    inputs=()
    for label in world snap mls; do
        slice="$WORK/$label/$mcc/$mnc_base.csv"
        [ -f "$slice" ] && inputs+=("$slice")
    done
    [ "${#inputs[@]}" -eq 0 ] && continue
    mkdir -p "$OUT/$mcc/$mnc_base"
    if [ -n "${CELLS_ASOF:-}" ]; then
        "$BIN" -merge-cells "$OUT/$mcc/$mnc_base/data.csv.gz" -cells-asof "$CELLS_ASOF" "${inputs[@]}" >/dev/null
    else
        "$BIN" -merge-cells "$OUT/$mcc/$mnc_base/data.csv.gz" "${inputs[@]}" >/dev/null
    fi
    count=$((count + 1))
done
echo "wrote $count files under $OUT/<mcc>/<mnc>/data.csv.gz"
du -sh "$OUT"/*/*/data.csv.gz 2>/dev/null | tail -1 || true
find "$OUT" -path '*/data.csv.gz' | wc -l
