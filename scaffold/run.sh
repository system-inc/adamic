#!/usr/bin/env bash
# One of the two whole runs, then which products' keys the change moves. Never landed.
bash "scaffold/$1.sh"; code=$?
python3 -I scaffold/moved.py $(find /run/loom-scratch "$TMPDIR" /tmp -maxdepth 5 -type d -name local 2> /dev/null | sed 's#/local$##' | sort -u) || true
exit $code
