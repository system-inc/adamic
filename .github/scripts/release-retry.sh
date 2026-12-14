#!/bin/bash
# Runs a failed release's failed jobs again, when a second attempt can finish them from the run's own artifacts.
#
#     release-retry.sh <run id> [--dry-run]
#
# It runs them again only when all of these hold, and says which one didn't otherwise:
#   - the run is a push to main that failed, on its first or second attempt, so a stuck release costs at most two more;
#   - every failed or cancelled job of its latest attempt is npm or a consumer install, both of which read only the
#     package job's artifacts and a registry that serves a publish minutes after taking it, or ran no step and carries
#     GitHub's notice that no runner took it, so a build or a proof that failed on its own is never retried as if the
#     machine or the registry were to blame;
# A newer release run doesn't stop it: npm's step refuses a version GitHub tags a higher release above, so an older
# release run again never takes npm's latest back.
# --dry-run says what it would do and changes nothing.
set -euo pipefail

if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
	echo "usage: release-retry.sh <run id> [--dry-run]" >&2
	exit 2
fi
run=$1
dryRun=${2:-}
repository=${GITHUB_REPOSITORY:-system-inc/adamic}
notice="was not acquired by Runner"

read -r status attempt branch event conclusion < <(gh api "repos/$repository/actions/runs/$run" \
	--jq '[.status, .run_attempt, .head_branch, .event, (.conclusion // "none")] | @tsv')
if [ "$status" != completed ] || [ "$conclusion" != failure ]; then
	echo "run $run is $status, $conclusion, so there is nothing to retry"
	exit 0
fi
if [ "$branch" != main ] || [ "$event" != push ]; then
	echo "run $run is a $event on $branch, and only a push to main releases"
	exit 0
fi
if [ "$attempt" -ge 3 ]; then
	echo "run $run has had $attempt attempts, so it is left failed for a person to read"
	exit 0
fi

failed=$(gh api --paginate "repos/$repository/actions/runs/$run/jobs?filter=latest&per_page=100" \
	--jq '.jobs[] | select(.conclusion == "failure" or .conclusion == "cancelled") | [.id, (.steps | length), .name] | @tsv')
if [ -z "$failed" ]; then
	echo "run $run failed with no failed or cancelled job, so this can't tell why, and it is left failed"
	exit 0
fi
while IFS=$'\t' read -r job steps name; do
	case $name in
		npm | consumer*)
			echo "$name failed, and reads only the staged artifacts and the registry, so a second attempt can finish it"
			continue
			;;
	esac
	if [ "$steps" -eq 0 ] && gh api "repos/$repository/check-runs/$job/annotations" --jq '.[].message' | grep -q "$notice"; then
		echo "$name got no runner: GitHub's notice says it $notice"
		continue
	fi
	echo "$name failed in its own work, so run $run is left failed for a person to read"
	exit 0
done <<< "$failed"

if [ "$dryRun" = --dry-run ]; then
	echo "would run the failed jobs of run $run again, as attempt $((attempt + 1))"
	exit 0
fi
# npm serves a publish minutes after taking it, so the second attempt waits a little first.
sleep 120
gh run rerun "$run" --failed -R "$repository"
echo "ran the failed jobs of run $run again, as attempt $((attempt + 1))"
