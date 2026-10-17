#!/bin/sh
# Launch mock windows in sequence
# Usage: demo.sh red green blue -- -depth 32 yellow
set -e

if [ $# -eq 0 ]; then
    set -- red green blue
fi

extra_args=""
past_dash=0

for arg in "$@"; do
    if [ "$arg" = "--" ]; then
        past_dash=1
        continue
    fi
    if [ "$past_dash" -eq 1 ]; then
        extra_args="$extra_args $arg"
    else
        papyr-mock -name "$arg" $extra_args &
        sleep 0.2
    fi
done
