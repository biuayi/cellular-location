#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
OUT=$(mktemp -d)
trap 'rm -rf -- "$OUT"' EXIT
export VERDON_DIR="$OUT" CELLS_ASOF=2026-12-15
header='radio,mcc,net,area,cell,unit,lon,lat,range,samples,changeable,created,updated,averageSignal'
world="$OUT/cell_towers.csv.gz"
snap="$OUT/ocid2021-snapshot.csv.gz"
mls="$OUT/mls-final.csv.gz"
reject() {
    if bash scripts/clean-data.sh "$@"; then
        echo 'invalid input was accepted' >&2
        exit 1
    fi
}
mkdir -p "$OUT/460/11"
printf 'old\n' | gzip > "$OUT/460/11/data.csv.gz"
reject
[[ $(gzip -dc "$OUT/460/11/data.csv.gz") == old ]]
printf '%s\n' "$header" 'LTE,460,1,123,12345,,113.2,23.1,1000,2,,1710000000,1720000000,' 'LTE,238,1,123,12345,,12.5,55.7,1000,2,,1710000000,1720000000,' | gzip > "$world"
for p in "$snap" "$mls"; do printf '%s\n' "$header" | gzip > "$p"; done
bash scripts/clean-data.sh
[[ ! -e "$OUT/460/11" && -f "$OUT/460/1/data.csv.gz" && -f "$OUT/238/1/data.csv.gz" ]]
(cd "$OUT" && sha256sum --check --strict SHA256SUMS)
untouched=$(sha256sum "$OUT/238/1/data.csv.gz")
mkdir -p "$OUT/460/11"
printf 'another old shard\n' | gzip > "$OUT/460/11/data.csv.gz"
bash scripts/clean-data.sh 460
[[ ! -e "$OUT/460/11" && $(sha256sum "$OUT/238/1/data.csv.gz") == "$untouched" ]]
(cd "$OUT" && sha256sum --check --strict SHA256SUMS)
latest=$(sha256sum "$OUT/SHA256SUMS")
reject 460 999
[[ $(sha256sum "$OUT/SHA256SUMS") == "$latest" ]]
printf 'modified but valid gzip\n' | gzip > "$OUT/238/1/data.csv.gz"
reject 460
[[ $(sha256sum "$OUT/SHA256SUMS") == "$latest" ]]
printf '%s\n' "$header" | gzip > "$world"
reject
[[ $(sha256sum "$OUT/SHA256SUMS") == "$latest" ]]
