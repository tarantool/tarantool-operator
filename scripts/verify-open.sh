#!/usr/bin/env bash
# Fails when a closed-source or corp-bound input appears in the tree.
set -euo pipefail
cd "$(dirname "$0")/.."

patterns='corp\.mail\.ru|mail\.ru|devmail\.ru|vk\.team|vkcs|vkteam|VKDPDEV|redos|red-soft|registry-gitlab|app\.vshard_bootstrapper|/app/tarantooldb|tarantooldb|\bTCM\b|\btcm\b'

hits=$(grep -rInE "$patterns" \
  --exclude-dir=.git --exclude-dir=plans \
  --exclude=verify-open.sh --exclude=go.sum . || true)

if [ -n "$hits" ]; then
  echo "$hits" | cut -d: -f1 | sort | uniq -c | sort -rn | head -40
  echo "verify-open: $(echo "$hits" | wc -l) closed or corp-bound references found" >&2
  exit 1
fi
echo "verify-open: clean"
