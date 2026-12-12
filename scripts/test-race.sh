#!/bin/sh
# Runs every test with the race detector. internal/web holds most of the time
# and its tests run one after the other, so its test binary is built once and
# run as SHARDS processes in parallel, each on a slice of its tests; the other
# packages run alongside. Separate processes share no global state.
set -eu
shards=${SHARDS:-4}
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT

go test -race $(go list ./... | grep -v '/internal/web$') &
pids=$!

go test -race -c -o "$bin/web.test" ./internal/web
tests=$("$bin/web.test" -test.list '.*' | grep '^Test')
i=0
while [ "$i" -lt "$shards" ]; do
	pattern=$(printf '%s\n' "$tests" | awk -v n="$shards" -v i="$i" 'NR % n == i' | paste -sd '|' -)
	(cd internal/web && "$bin/web.test" -test.run "^($pattern)\$" -test.count=1 >"$bin/shard$i.log" 2>&1 &&
		echo "ok  	internal/web shard $i" || { cat "$bin/shard$i.log"; exit 1; }) &
	pids="$pids $!"
	i=$((i + 1))
done

status=0
for pid in $pids; do
	wait "$pid" || status=1
done
exit "$status"
