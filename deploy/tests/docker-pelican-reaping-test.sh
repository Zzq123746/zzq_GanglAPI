#!/bin/sh
# Run against an already built GanglAPI image. No database or VPS required.
set -eu

image=${1:?Pass a local GanglAPI image tag}
for mode in false true; do
    cid=$(docker run --rm -d --pull=never --network none --init="$mode" \
        --security-opt no-new-privileges --pids-limit 256 --memory 1g "$image")
    trap 'docker stop -t 10 "$cid" >/dev/null' EXIT
    docker exec --user sub2api "$cid" sh -ec '
        cd "$(mktemp -d)"
        export TMPDIR="$PWD" HOME="$PWD"
        printf "<body>Reaping test</body>" | node /app/resources/pelican/render.cjs
        test -s clip.mp4
        # Allow PID 1 to process SIGCHLD after Chromium shuts down.
        sleep 1
        ps -eo stat,ppid,comm > processes
        if grep -E "^[[:space:]]*Z" processes; then
            echo "Render left zombie processes" >&2
            exit 1
        fi
        if [ "$1" = false ]; then
            test "$(cat /proc/1/comm)" = tini
        elif grep -Eq "[[:space:]][1-9][0-9]*[[:space:]]+tini$" processes; then
            echo "Container started a second init" >&2
            exit 1
        fi
    ' sh "$mode"
    docker stop -t 10 "$cid" >/dev/null
    trap - EXIT
    echo "Pelican rendering passed with --init=$mode"
done
