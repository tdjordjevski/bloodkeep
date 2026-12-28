#!/bin/bash
# Fake agent for the Windows check. Usage: agent.sh MODE
# Prints one JSON line per step, then commits a file named after MODE.
mode=$1
steps=4

case "$mode" in
  background | cancel | ctrlc | fake-ctrlc)
    # A child that keeps this script's output open and would outlive it.
    "$PROBE_LINGER_EXE" linger &
    ;;
esac

case "$mode" in
  cancel | ctrlc | fake-ctrlc) steps=120 ;;
  noisy)
    # About 2 MB of error output, far more than a pipe holds.
    i=0
    while [ $i -lt 20000 ]; do
      echo "noise $i ........................................................................................" >&2
      i=$((i + 1))
    done
    ;;
esac

i=1
while [ $i -le $steps ]; do
  echo "{\"step\":$i}"
  sleep 0.5
  i=$((i + 1))
done

echo "$mode" >"$mode.txt"
git add "$mode.txt" && git commit -qm "Work by $mode"
