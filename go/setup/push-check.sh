#!/usr/bin/env bash
# Checks a pushed pull request: every step a merge runs before its tests, over GitHub's test merge of it. That commit is
# main with the pull request merged in, so its first parent is main's side. Loom's push check runs this at HEAD in a job
# with history (configuration/IntegrateRepositories.json's pushCheck), and reads the answer from steward's report in the
# log. It judges the two sides together and main alone nowhere, so a red says the merge fails, never whose fault it is.
if ! base=$(git rev-parse --verify -q 'HEAD^1') || ! git rev-parse --verify -q 'HEAD^2' > /dev/null; then
	echo "push-check: HEAD isn't a merge with both its parents here, so there's no main's side to check against"
	exit 3
fi
. go/setup/sandboxed-job.sh && sandboxed_repositories || exit 3
. go/setup/steps-before-tests.sh || exit 3
steps_before_tests "$base" Whole
code=$?
echo "push-check: exit $code"
exit "$code"
