#!/bin/bash
# Flips one bit of the byte in the middle of a file, in place, so a check that should refuse a changed file is shown
# refusing one: a check that never refuses anything hasn't been shown to read the bytes.
#
#     flip-byte.sh <file>
set -euo pipefail
if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then
	echo "usage: flip-byte.sh <file>, a file that exists" >&2
	exit 2
fi
node -e 'const fs = require("node:fs"); const bytes = fs.readFileSync(process.argv[1]); bytes[bytes.length >> 1] ^= 0x01; fs.writeFileSync(process.argv[1], bytes);' "$1"
