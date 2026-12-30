#!/usr/bin/env bash
set -uo pipefail
left=$(realpath "$1"); right=$(realpath "$2"); work=$3; lanes=${4:-3}
shift $(($# < 4 ? $# : 4))
cd "$(dirname "$0")/.."
outside=" setup empty google microsoft whatsapp email sso sequences customer_portal messaging installer finance_plugins crm_operations esign document_library_plugins "
[[ -n "${WEB_DIST:-}" ]] || outside+="web "
mkdir -p "$work/out"
go build -o "$work/compare" ./compare
for path in compare/scenarios/*.json; do
  name=$(basename "$path" .json)
  [[ $outside == *" $name "* ]] || echo "$name"
done > "$work/names"
lane() {
  awk -v lane="$1" -v lanes="$lanes" 'NR % lanes == lane' "$work/names" | while read -r name; do
    "$work/compare" -left "$left" -right "$right" -work "$work/$1" -port $((4400 + $1 * 40)) -schemas "aphel_all$1" -mysql "${COMPARE_MYSQL:-127.0.0.1:3306}" "${extra[@]}" "compare/scenarios/$name.json" > "$work/out/$name.txt" 2>&1
    echo "$name $?" >> "$work/results.$1"
  done
}
extra=("$@")
rm -f "$work"/results.*
for index in $(seq 0 $((lanes - 1))); do lane "$index" & done
wait
failed=$(cat "$work"/results.* | awk '$2 != 0 { print $1 }')
for name in $failed; do
  echo "== $name"
  grep -aE -A12 '^  FALHA|^erro' "$work/out/$name.txt" | grep -av '^  \(ok\|ACEITA\)' | cut -c1-400 | head -60
done
echo "$(wc -l < "$work/names") cenários, $(echo -n "$failed" | grep -c .) com diferença nova"
[ -z "$failed" ]
