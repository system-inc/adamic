#!/usr/bin/env bash
# cloud/meter-daily/submit.sh hands a finished daily meter run to Loom's Queue, as ahra. meter-daily.service starts
# it (OnSuccess=) after run.sh exits 0 or 3; by hand it reports the last run and does the same.
#
#   bash cloud/meter-daily/submit.sh [--dry-run]
#
# It reads run.sh's status file, and only a run outcome.py calls submittable goes further: Succeeded, and OverBudget
# or BudgetUnknown, a whole record whose relation budget isn't ok (#ny0c3gb), committed with the verdict in its first
# line so the day lands on main. A failed run commits nothing and its logs stay on the box. A record commits its
# summary and the rows readers read, never raw files (#jnx6n47, Kirk's ruling of Nov 24): a whole run came to about
# 13 MB a day, and measure/typescript/meter/runs already held 256 MB that every clone pays for. slim.py, beside this script, reads
# the run directory, never writing it, and stages README.md, report.md, main/report.md and area/report.md, a slim
# report.json and kept.json, which names every file it leaves out with its bytes and sha256 and the job that kept it
# (`ADAMIC_METER_JOB`, when set). The logs, raw streams and full reports stay with the job and on the box. slim.py
# refuses a record holding a `.log` or `.log.gz` or any file over 1 MB. The staged record is committed alone on a
# fresh branch cut from origin/main's tip, nothing force-added past git's ignore rules. It is pushed with a deploy
# key scoped to adamic, and submitted for system_adamic_compiler_correctness with a submit-only token: the same
# POST /changes that `ahra loom submit <branch> --owner <owner> --yes` makes with --base off, whose body carries the
# merge base of the tip and origin/main. A write is never retried.
#
# Both secrets are paths named in /etc/adamic-meter/submit.env (ADAMIC_METER_SUBMIT_ENV overrides it):
#
#   ADAMIC_METER_DEPLOY_KEY=/etc/adamic-meter/deploy-key       an ssh key with write access to adamic only
#   ADAMIC_METER_SUBMIT_TOKEN=/etc/adamic-meter/submit-token   a Queue token that can submit for the owner
#
# Until both are there and readable it exits 3, "not configured", having pushed and submitted nothing.
# --dry-run builds the commit and the request body and prints them, still pushing and posting nothing, so the
# commit can be read before the secrets exist. A failed meter run exits 1 here with its step and log; there is
# no route a box can post a task comment through yet, so that report is this script's output and the journal.
#
# The bare clone, the staged copy of each run and what was pushed and submitted stay in $STATE_DIRECTORY (from
# the unit, else /var/lib/adamic-meter-submit), so a rerun after a refusal submits the branch it already pushed
# rather than pushing another, and a run that was submitted is never submitted twice.
set -euo pipefail

[ "$(uname)" = Linux ] || { echo "meter-daily-submit: Linux build boxes only, never a Mac" >&2; exit 2; }

isDryRun=false
for argument in "$@"; do
	case "$argument" in
		--dry-run) isDryRun=true ;;
		*) echo "usage: bash cloud/meter-daily/submit.sh [--dry-run]" >&2; exit 2 ;;
	esac
done

meterHome=${ADAMIC_METER_HOME:-/var/lib/adamic-meter}
state=${STATE_DIRECTORY:-/var/lib/adamic-meter-submit}
environment=${ADAMIC_METER_SUBMIT_ENV:-/etc/adamic-meter/submit.env}
owner=system_adamic_compiler_correctness
queue=https://loom.ahraos.com
origin=https://github.com/system-inc/adamic.git
pushOrigin=git@github.com:system-inc/adamic.git
status=$meterHome/status
# outcome.py, beside this script (/srv/adamic-meter when installed), names which outcomes are committed.
outcomes=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/outcome.py
# slim.py, beside it too, writes what a run commits (#jnx6n47).
slim=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/slim.py

say() { echo "meter-daily-submit: $*"; }
# field <key>: one line of run.sh's status file
field() { sed -n "s/^$1=//p" "$status" | head -n 1; }

# The last meter run, reported first whatever happens next.
outcome=None
if [ -r "$status" ]; then
	outcome=$(field outcome)
	say "last meter run: $outcome at step $(field step), main $(field sha), started $(field started), log $(field log)"
	case $outcome in
		Succeeded) ;;
		OverBudget) say "relation budget red: $(field detail)" ;;
		BudgetUnknown) say "relation budget unknown: $(field detail)" ;;
		*) [ -z "$(field detail)" ] || say "  $(field detail)" ;;
	esac
else
	say "no meter run recorded ($status is absent or unreadable)"
fi

# The unit reads the env file itself (EnvironmentFile=-); a hand run reads the same two keys from it here.
if [ -r "$environment" ]; then
	for key in ADAMIC_METER_DEPLOY_KEY ADAMIC_METER_SUBMIT_TOKEN; do
		[ -n "${!key:-}" ] || export "$key=$(sed -n "s/^$key=//p" "$environment" | tail -n 1 | sed 's/^"\(.*\)"$/\1/')"
	done
fi
problems=""
[ -r "$environment" ] || problems="$problems; $environment is absent or unreadable"
for key in ADAMIC_METER_DEPLOY_KEY ADAMIC_METER_SUBMIT_TOKEN; do
	if [ -z "${!key:-}" ]; then
		problems="$problems; $key is unset"
	elif [ ! -r "${!key}" ]; then
		problems="$problems; $key names ${!key}, which is absent or unreadable"
	fi
done
if [ -n "$problems" ] && ! "$isDryRun"; then
	say "not configured: ${problems#; }. Nothing pushed, nothing submitted."
	exit 3
fi

python3 -I "$outcomes" submittable "$outcome" || { say "no finished run to submit ($outcome). Nothing pushed, nothing submitted."; exit 1; }
# The commit's first line carries a relation budget that isn't ok, so main's log says it without opening the run.
budget=""
case $outcome in
	OverBudget) budget=", relation budget over" ;;
	BudgetUnknown) budget=", relation budget unknown" ;;
esac
run=$(field run)
measured=$(field sha)
stamp=$(basename "$run")
[ -f "$run/report.md" ] && [ -f "$run/report.json" ] || { say "$run holds no report. Nothing pushed, nothing submitted."; exit 1; }
mkdir -p "$state/staging" "$state/pushed" "$state/submitted"
if [ -f "$state/submitted/$stamp" ]; then
	say "$stamp was submitted already: $(cat "$state/submitted/$stamp")"
	exit 0
fi

export GIT_DIR=$state/adamic.git
# Main's tip is all a run's commit needs: its parent, and the trees git add and the diff below read. Depth 1 and
# no blobs keep the clone a few MB; a blob it lacks (an ignore file) is fetched when it is read.
[ -d "$GIT_DIR" ] || git clone --quiet --bare --depth 1 --filter=blob:none --single-branch --branch main "$origin" "$GIT_DIR"
git fetch --quiet origin main:refs/remotes/origin/main

branch=meter/daily-$stamp
if [ -f "$state/pushed/$stamp" ]; then
	# Pushed by an earlier attempt whose submit failed: submit that very branch, never a second one.
	tip=$(sed -n 's/^tip=//p' "$state/pushed/$stamp")
	say "$branch was pushed already at $tip; submitting it"
else
	base=$(git rev-parse --verify 'refs/remotes/origin/main^{commit}')
	# A work tree holding only the slim record and the ignore files on its path, as origin/main has them, so git add
	# keeps exactly what git's rules keep. Written whole first, then moved, so a rerun never adds a half-written record.
	staging=$state/staging/$stamp
	target=$staging/measure/typescript/meter/runs/$stamp
	if [ ! -d "$target" ]; then
		mkdir -p "$staging/measure/typescript/meter/runs"
		for prefix in "" measure/ measure/typescript/ measure/typescript/meter/ measure/typescript/meter/runs/; do
			if git cat-file -e "$base:${prefix}.gitignore" 2> /dev/null; then
				git show "$base:${prefix}.gitignore" > "$staging/${prefix}.gitignore"
			fi
		done
		# The record's Markdown, its slim report.json and kept.json, and nothing else. slim.py refuses a log or a file
		# over 1 MB, and a partial an earlier attempt left, which wants reading before it is removed by hand.
		python3 -I "$slim" "$run" "$target.partial" ${ADAMIC_METER_JOB:+--job "$ADAMIC_METER_JOB"} ||
			{ say "slim.py refused $run. Nothing pushed, nothing submitted."; exit 1; }
		mv "$target.partial" "$target"
	fi
	index=$state/staging/$stamp.index
	GIT_INDEX_FILE=$index git read-tree "$base"
	GIT_INDEX_FILE=$index git --work-tree="$staging" add -- "measure/typescript/meter/runs/$stamp"
	tree=$(GIT_INDEX_FILE=$index git write-tree)
	# The commit holds this run and nothing else, its report among it.
	changed=$(git diff --name-only --no-renames "$base" "$tree")
	[ -n "$changed" ] || { say "the run adds nothing to origin/main"; exit 1; }
	stray=$(printf '%s\n' "$changed" | grep -v "^measure/typescript/meter/runs/$stamp/" || true)
	[ -z "$stray" ] || { say "the commit would touch paths outside the run: $stray"; exit 1; }
	printf '%s\n' "$changed" | grep -qx "measure/typescript/meter/runs/$stamp/report.md" || { say "the commit leaves out report.md"; exit 1; }
	message=$state/staging/$stamp.message
	{
		printf 'measure/typescript/meter: the daily run %s on main %s%s\n\n' "$stamp" "${measured:0:12}" "$budget"
		printf 'Measured by meter-daily.service on %s, as adamicmeter, from main %s.\n' "$(hostname)" "$measured"
		[ -z "$budget" ] || printf 'Relation budget %s: %s\n' "${budget##* }" "$(field detail)"
		printf '%s\n\nTask: #badrnrf\n' "$(head -n 2 "$run/report.md")"
	} > "$message"
	tip=$(git -c user.name="${ADAMIC_METER_AUTHOR_NAME:-meter-daily on $(hostname)}" -c user.email="${ADAMIC_METER_AUTHOR_EMAIL:-ahra@ahra.ai}" \
		commit-tree "$tree" -p "$base" -F "$message")
	say "committed $tip on $base: $(printf '%s\n' "$changed" | wc -l | tr -d ' ') files under measure/typescript/meter/runs/$stamp"
	if "$isDryRun"; then
		git show --stat --format='%H%n%an <%ae>%n%n%B' "$tip"
	else
		# GitHub's host keys from its own API over TLS, so the first push trusts no key it was only shown.
		if [ ! -s "$state/known_hosts" ]; then
			curl -fsS --max-time 30 https://api.github.com/meta |
				python3 -I -c 'import json, sys; print("\n".join("github.com " + key for key in json.load(sys.stdin)["ssh_keys"]))' > "$state/known_hosts.writing"
			mv "$state/known_hosts.writing" "$state/known_hosts"
		fi
		GIT_SSH_COMMAND="ssh -i $ADAMIC_METER_DEPLOY_KEY -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=$state/known_hosts" \
			git push --quiet "$pushOrigin" "$tip:refs/heads/$branch"
		printf 'branch=%s\ntip=%s\nbase=%s\n' "$branch" "$tip" "$base" > "$state/pushed/$stamp"
		say "pushed $branch at $tip"
	fi
fi

# What `ahra loom submit` posts with --base off: the merge base with origin/main as this clone fetched it, and the
# paths base..tip touches, both sides of a rename listed as the Queue's own diff lists them.
mergeBase=$(git merge-base "$tip" refs/remotes/origin/main)
body=$state/staging/$stamp.body.json
git diff --name-only --no-renames "$mergeBase..$tip" |
	python3 -I -c 'import json, sys
print(json.dumps({"sha": sys.argv[1], "base": sys.argv[2], "owner": sys.argv[3], "paths": [line for line in sys.stdin.read().split("\n") if line]}))' \
		"$tip" "$mergeBase" "$owner" > "$body"
if "$isDryRun"; then
	say "dry run: would POST $queue/changes with Authorization: Bearer <submit token> and this body:"
	python3 -I -m json.tool "$body"
	say "dry run: nothing pushed, nothing submitted${problems:+ (and not configured: ${problems#; })}"
	exit 0
fi

# The token is a one-day token another seat renews, so it is read from its file fresh on every run and never
# kept. It rides a header file, removed as soon as curl has sent it, never the command line any process can read.
headers=$state/staging/$stamp.headers
token=$(tr -d '[:space:]' < "$ADAMIC_METER_SUBMIT_TOKEN")
[ -n "$token" ] || { say "$ADAMIC_METER_SUBMIT_TOKEN is empty. Pushed $branch, submitted nothing."; exit 1; }
(umask 077 && printf 'Authorization: Bearer %s\nContent-Type: application/json\n' "$token" > "$headers")
response=$state/staging/$stamp.response.json
code=$(curl -sS --max-time 20 -o "$response" -w '%{http_code}' -X POST -H "@$headers" --data-binary "@$body" "$queue/changes" || echo 000)
rm -f "${headers:?}"
case $code in
	2??)
		change=$(python3 -I -c 'import json, sys; print(json.load(open(sys.argv[1])).get("change", ""))' "$response" 2> /dev/null || true)
		printf 'change=%s\nbranch=%s\ntip=%s\nhttp=%s\n' "$change" "$branch" "$tip" "$code" > "$state/submitted/$stamp"
		if [ -n "$change" ]; then
			say "submitted $branch as $change; follow it: go run ./command/steward follow $change"
		else
			say "submitted $branch, but the Queue's answer named no change; find it on Loom's board, https://loom.ahraos.com/, rather than submitting again"
		fi
		;;
	*)
		reason=$(python3 -I -c 'import json, sys; answer = json.load(open(sys.argv[1])); print(answer.get("reason") or answer.get("error") or "")' "$response" 2> /dev/null || head -c 300 "$response" 2> /dev/null || true)
		say "the Queue refused $branch: HTTP $code ${reason}. Pushed, not submitted; a rerun submits the same branch."
		exit 1
		;;
esac
