#!/bin/sh
# Refresh the copy of the Stage API that `hearthroom docs stage` prints.
#   scripts/sync-stage-docs.sh [site]    default https://sukisuki.ai
# Run it together with a refresh of internal/check/sandbox-contract.json; a test
# fails when a function in the contract has no entry here.
set -eu
site=${1:-https://sukisuki.ai}
out=$(cd "$(dirname "$0")/.." && pwd)/internal/stagedocs/docs
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
get() { curl --fail --silent --show-error --location --retry 3 "$site/en/developers/$1" --output "$2"; }
get stage.md "$tmp/index.md"
topics=$(sed -n 's|^- \[.*\](https://[^)]*/en/developers/stage/\([a-z-]*\)\.md).*|\1|p' "$tmp/index.md")
[ -n "$topics" ] || { echo "no topics in $site/en/developers/stage.md" >&2; exit 1; }
for t in $topics; do get "stage/$t.md" "$tmp/$t.md"; done
rm -rf "$out"
mkdir -p "$out"
cp "$tmp"/*.md "$out/"
echo "wrote $(echo "$topics" | wc -l | tr -d ' ') topics to $out"
