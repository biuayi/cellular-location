#!/usr/bin/env bash
# 清洗数据并按 MCC/MNC 拆分落盘。无参数时全量重建；提供 MCC 时仅重建指定范围。
set -euo pipefail
shopt -s nullglob dotglob

cd "$(dirname "$0")/.."
OUT="${VERDON_DIR:-verdon}"
sources=(cell_towers.csv.gz ocid2021-snapshot.csv.gz mls-final.csv.gz)
labels=(world snap mls)
fail() { printf '%s\n' "$*" >&2; exit 1; }

for mcc in "$@"; do
    [[ "$mcc" =~ ^[0-9]{3}$ ]] || fail "invalid MCC: $mcc"
done
MCC_FILTER="$*"
for file in "${sources[@]}"; do
    [[ -f "$OUT/$file" && -s "$OUT/$file" ]] || fail "missing or empty input: $OUT/$file"
done

OUT="$(cd "$OUT" && pwd -P)"
[[ "$OUT" != / ]] || fail "refusing to use / as the output directory"
WORK="$(mktemp -d "$(dirname "$OUT")/.clean-data.XXXXXXXX")"
STAGE="$WORK/next"
PREVIOUS="$WORK/previous"
cleanup() {
    if [[ -d "$PREVIOUS" && ! -e "$OUT" ]]; then
        mv -T -- "$PREVIOUS" "$OUT" || {
            printf 'rollback failed; previous output at %s\n' "$PREVIOUS" >&2
            return 1
        }
    fi
    rm -rf -- "$WORK"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir -p "$STAGE"
# 保留旧输出目录的权限，避免目录切换改变读取权限。
chmod --reference="$OUT" "$STAGE"
for file in "${sources[@]}"; do cp -al -- "$OUT/$file" "$STAGE/"; done
BIN="$WORK/merge-cells"
go build -o "$BIN" ./cmd/merge-cells

# 按 MCC/MNC 切片；临时切片使用扁平文件名。
split_by_mccmnc() {
    local src="$1" target="$2"
    mkdir -p "$target"
    gzip -dc -- "$src" | awk -F',' -v out="$target" -v mccs="$MCC_FILTER" '
        BEGIN { n = split(mccs, a, " "); for (i = 1; i <= n; i++) want[a[i]] = 1 }
        {
            r = tolower($1); gsub(/"/, "", r)
            if (NR == 1 && r == "radio") { header = $0; next }
            if (r != "gsm" && r != "lte" && r != "nr") next
            m = $2; gsub(/"/, "", m); nn = $3; gsub(/"/, "", nn)
            if (m !~ /^[0-9][0-9][0-9]$/ || nn !~ /^[0-9][0-9]?[0-9]?$/) {
                printf "invalid MCC/MNC at row %d\n", NR > "/dev/stderr"
                exit 1
            }
            if (mccs != "" && !(m in want)) next
            file = out "/" m "_" nn ".csv"
            if (!(file in seen)) {
                if (header != "") print header > file
                seen[file] = 1
            }
            print $0 > file
        }'
}

for i in "${!sources[@]}"; do
    split_by_mccmnc "$STAGE/${sources[i]}" "$WORK/${labels[i]}"
done

declare -A seen_pairs=() rebuilt=()
for f in "$WORK"/{world,snap,mls}/*.csv; do
    base="${f##*/}"
    mcc="${base%%_*}"
    mnc="${base#*_}"
    mnc="${mnc%.csv}"
    key="$mcc/$mnc"
    [[ ! -v "seen_pairs[$key]" ]] || continue
    seen_pairs[$key]=1
    inputs=()
    for label in "${labels[@]}"; do
        slice="$WORK/$label/$base"
        [[ ! -f "$slice" ]] || inputs+=("$slice")
    done
    mkdir -p "$STAGE/$key"
    flags=()
    if [[ -n "${CELLS_ASOF:-}" ]]; then
        flags+=(-cells-asof "$CELLS_ASOF")
    fi
    "$BIN" -merge-cells "$STAGE/$key/data.csv.gz" "${flags[@]}" "${inputs[@]}" >/dev/null
    rebuilt[$mcc]=1
done
[[ "${#rebuilt[@]}" -gt 0 ]] || fail "no shards generated; previous output unchanged"
for mcc in "$@"; do
    [[ -v "rebuilt[$mcc]" ]] || fail "no shards generated for MCC $mcc; previous output unchanged"
done

# 保留原始输入和其他文件；局部重建还暂存未请求的 MCC。
for path in "$OUT"/*; do
    base="${path##*/}"
    case "$base" in
        merged.csv.gz|by-mcc|SHA256SUMS|cell_towers.csv.gz|ocid2021-snapshot.csv.gz|mls-final.csv.gz) continue ;;
    esac
    if [[ "$base" =~ ^[0-9]{3}$ && -d "$path" ]]; then
        if [[ -z "$MCC_FILTER" ]] || [[ -v "rebuilt[$base]" ]]; then
            continue
        fi
    fi
    cp -al -- "$path" "$STAGE/"
done

# 先验证未请求 MCC 的清单与内容，避免把错误的旧分片写进新清单。
if [[ -n "$MCC_FILTER" ]]; then
    (
        cd "$STAGE"
        untouched=()
        for p in [0-9][0-9][0-9]/*/data.csv.gz; do
            mcc=${p%%/*}
            if [[ ! -v "rebuilt[$mcc]" ]]; then
                untouched+=("$p")
            fi
        done
        if [[ -f "$OUT/SHA256SUMS" ]]; then
            awk -v mccs="$MCC_FILTER" '
                BEGIN { n = split(mccs, a, " "); for (i = 1; i <= n; i++) selected[a[i]] = 1 }
                $2 ~ /^[0-9][0-9][0-9]\/[0-9]+\/data\.csv\.gz$/ && !(substr($2, 1, 3) in selected) { print }
            ' "$OUT/SHA256SUMS" > "$WORK/retained"
            {
                if (( ${#untouched[@]} )); then printf '%s\n' "${untouched[@]}" | LC_ALL=C sort; fi
            } > "$WORK/retained-paths"
            awk '{ print $2 }' "$WORK/retained" | LC_ALL=C sort > "$WORK/manifest-paths"
            cmp -s "$WORK/manifest-paths" "$WORK/retained-paths" ||
                fail 'untouched shard paths do not match the previous manifest; run a full rebuild'
            if [[ -s "$WORK/retained" ]]; then
                sha256sum --check --strict --quiet "$WORK/retained" ||
                    fail 'untouched shards do not match the previous manifest; run a full rebuild'
            fi
        elif (( ${#untouched[@]} )); then
            fail 'cannot verify untouched shards without the previous manifest; run a full rebuild'
        fi
    )
fi

(
    cd "$STAGE"
    shards=( [0-9][0-9][0-9]/*/data.csv.gz )
    printf '%s\n' "${shards[@]}" | xargs -d '\n' gzip -t --
    {
        sha256sum -- "${sources[@]}"
        printf '%s\n' "${shards[@]}" | LC_ALL=C sort | xargs -d '\n' sha256sum --
    } > SHA256SUMS
)

# 同一文件系统上的目录更换；若第二次重命名失败，EXIT 恢复旧目录。
mv -T -- "$OUT" "$PREVIOUS"
mv -T -- "$STAGE" "$OUT"
printf 'wrote %d shards under %s/<mcc>/<mnc>/data.csv.gz\n' "${#seen_pairs[@]}" "$OUT"
