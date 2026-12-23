# go/setup/steps-before-tests.sh: every step a merge runs before its tests, over HEAD. It's sourced by the two scripts
# that ask them early, before-queue-job.sh ahead of the merge queue and push-check.sh at each push, so both ask the
# same.

# steps_before_tests <base> <Short|Whole> runs the steps over HEAD as a change of base. Short prints each step's own
# line as it ends. Whole prints all steward says, its report among it, which Loom reads a push's answer from. It
# returns steward's exit code, so a step no machine could judge stays apart from a red one.
steps_before_tests() {
	local base=$1 shown=$2 code step
	# Every step of a merge but FirstParent, which judges the merge commit itself, Box, which judges the machine, and
	# Tests.
	local steps=(Plan Renames Records Build Generated GoGenerate Vet WidePackages DarwinVet Darwin CohereCheck Catalog
		CatalogApply ACheck Workers Mutants AdmissionDelta Adaptation)
	local named=()
	for step in "${steps[@]}"; do named+=(--step "$step"); done
	export GOFLAGS="-buildvcs=false -trimpath"
	STEWARD_BASE_COMMIT="$base" go tool steward verify "${named[@]}" 2>&1 | tee "$TMPDIR/steps" | steps_shown "$shown"
	code=${PIPESTATUS[0]}
	if [ "$code" != 0 ]; then
		echo "== why"
		# The step's own lines say how many findings it has. Which ones is only in its report, whose lines are encoded.
		python3 -I - "$TMPDIR/steps" <<'REPORT'
import base64
import json
import re
import sys

parts = {}
for line in open(sys.argv[1], encoding='utf-8', errors='replace'):
    match = re.match(r'steward-report: (\S+) (\d+)/(\d+) (\S+)$', line)
    if match:
        parts.setdefault(match[1], {})[int(match[2])] = match[4]
for pieces in parts.values():
    said = json.loads(base64.b64decode(''.join(pieces[number] for number in sorted(pieces))))
    if said['type'] in ('Finding', 'Failure'):
        place = ':'.join(str(said[name]) for name in ('file', 'line') if said.get(name))
        print(said['type'], said.get('step', ''), said.get('rule', ''), place, said.get('message', ''))
REPORT
		if [ "$shown" = Short ]; then
			echo "== its last lines"
			grep -v '^steward-report' "$TMPDIR/steps" | tail -60 | cut -c1-400
		fi
	fi
	return "$code"
}

# steps_shown <Short|Whole> passes on what's printed of steward's lines, each as it comes.
steps_shown() {
	if [ "$1" = Whole ]; then
		cat
		return
	fi
	grep --line-buffered -E '^[A-Za-z]+ (Passed|Failed|Refused|Replayed|NotNow|Skipped)|^verify ' |
		grep --line-buffered -v 'not asked$' | cut -c1-240
}
