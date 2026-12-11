#!/usr/bin/env bash
# 下载小区位置数据源到 verdon/ 目录. 幂等: 已存在且校验通过的文件跳过, FORCE=1 时重下.
# 全部使用全球数据集地址; MCC 筛选放到清洗阶段(scripts/clean-data.sh)做.
# 数据源:
#   1. OpenCellID 全球版: https://opencellid.org/ocid/downloads?token=...&type=full&file=cell_towers.csv.gz
#      需要 token: OPENCELLID_TOKEN 环境变量, 或 ~/.opencellid.token 文件. 每文件每天限下载 2 次.
#   2. OpenCellID 2021 快照的公开镜像(ClickHouse 文档数据集, CC BY-SA 4.0):
#      https://datasets-documentation.s3.amazonaws.com/cell_towers/cell_towers.csv.xz
#      原文件约 686MB, 流式解压后只保留 GSM/LTE/NR 与默认覆盖 MCC(脚本内 MCCS), 不整存.
#   3. Mozilla Location Service 最终导出(CC0, 全球):
#      https://d2koia3g127518.cloudfront.net/final_export/MLS-full-cell-export-final.csv.gz
#      原文件约 300MB, 流式解压后只保留 GSM/LTE/NR 与默认覆盖 MCC, 不整存.
# MCCS 环境变量(空格分隔, 默认 "460 238 240")只用于 2/3 的落盘筛选; 全量清洗时改 clean-data.sh 的 MCC 参数.
set -uo pipefail

cd "$(dirname "$0")/.." || exit 1
OUT="${VERDON_DIR:-verdon}"
MCCS="${MCCS:-460 238 240}"
mkdir -p "$OUT"

failures=()

valid_gz() { gzip -t "$1" 2>/dev/null; }

download() { # url dest label
    local url="$1" dest="$2" label="$3"
    if [ "${FORCE:-}" != "1" ] && [ -s "$dest" ] && valid_gz "$dest"; then
        echo "skip (exists): $dest"
        return 0
    fi
    echo "download: $label -> $dest"
    if curl -fsSL --retry 2 -o "$dest.tmp" "$url" && valid_gz "$dest.tmp" && [ "$(stat -c%s "$dest.tmp")" -gt 1024 ]; then
        mv "$dest.tmp" "$dest"
        return 0
    fi
    echo "FAIL: $label" >&2
    rm -f "$dest.tmp"
    failures+=("$label")
    return 1
}

# ---- 1. OpenCellID 全球版 ----
TOKEN="${OPENCELLID_TOKEN:-}"
if [ -z "$TOKEN" ] && [ -f ~/.opencellid.token ]; then
    TOKEN="$(tr -d ' \n\r' < ~/.opencellid.token)"
fi
if [ -z "$TOKEN" ]; then
    echo "no OpenCellID token; set OPENCELLID_TOKEN or ~/.opencellid.token" >&2
    failures+=("opencellid-token-missing")
else
    download "https://opencellid.org/ocid/downloads?token=$TOKEN&type=full&file=cell_towers.csv.gz" \
        "$OUT/cell_towers.csv.gz" "opencellid-world"
fi

# 按 MCC 从流中筛选 GSM/LTE/NR 行(保留表头行)
filter_mcc() {
    awk -F',' -v mccs="$MCCS" '
        BEGIN { n = split(mccs, a, " "); for (i = 1; i <= n; i++) want[a[i]] = 1 }
        NR == 1 && $1 ~ /radio/ { print; next }
        {
            r = $1; gsub(/"/, "", r); m = $2; gsub(/"/, "", m)
            if ((r == "GSM" || r == "LTE" || r == "NR" || r == "gsm" || r == "lte" || r == "nr") && (m in want)) print
        }'
}

stream_filter() { # url decompressor dest label
    local url="$1" decomp="$2" dest="$3" label="$4"
    if [ "${FORCE:-}" != "1" ] && [ -s "$dest" ] && valid_gz "$dest"; then
        echo "skip (exists): $dest"
        return 0
    fi
    echo "download+filter: $label -> $dest"
    if curl -fsSL --retry 2 "$url" | $decomp 2>/dev/null | filter_mcc | gzip > "$dest.tmp" \
        && valid_gz "$dest.tmp" && [ "$(stat -c%s "$dest.tmp")" -gt 1024 ]; then
        mv "$dest.tmp" "$dest"
        echo "done: $dest"
        return 0
    fi
    echo "FAIL: $label" >&2
    rm -f "$dest.tmp"
    failures+=("$label")
    return 1
}

# ---- 2. OpenCellID 2021 快照(公开镜像, 流式筛选) ----
stream_filter "https://datasets-documentation.s3.amazonaws.com/cell_towers/cell_towers.csv.xz" \
    "xz -dc" "$OUT/ocid2021-snapshot.csv.gz" "ocid2021-snapshot"

# ---- 3. Mozilla Location Service 最终导出(流式筛选) ----
stream_filter "https://d2koia3g127518.cloudfront.net/final_export/MLS-full-cell-export-final.csv.gz" \
    "gunzip -c" "$OUT/mls-final.csv.gz" "mls-final"

echo
for f in "$OUT"/*.csv.gz; do
    [ -f "$f" ] || continue
    printf '%s  %s bytes  +%s rows\n' "$f" "$(stat -c%s "$f")" "$(zcat "$f" | wc -l)"
done

if [ "${#failures[@]}" -gt 0 ]; then
    echo "failed: ${failures[*]}" >&2
    exit 1
fi
echo "all sources ready in $OUT/"
