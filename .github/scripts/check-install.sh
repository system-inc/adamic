#!/bin/bash
# Proves an install of adamic through npm works on this machine the way a user's does, and carries the release's bytes.
#
#     check-install.sh staged <version> <commit> <platform> <dist>     the package job's tarballs, before anything is public
#     check-install.sh registry <version> <commit> <platform> ""       both names, as the registry serves them
#
# <platform> is npm's, darwin-arm64, darwin-x64, linux-x64 or linux-arm64. A release installs by two names, and each is
# installed into an empty project of its own: @system-inc/adamic, the dispatcher, whose launcher checks the platform's
# binary before it runs it, and adamic, the shim, whose one dependency is @system-inc/adamic at the same version and
# whose command requires the scoped launcher. Each project has a go that fails loudly first on PATH, since a user's
# machine has none and the runner images do. Then, for each:
#   - adamic --version through npm's shim and the launcher names the version and commit, and for the adamic install the
#     shim's own command says the same, and its installed dependency is @system-inc/adamic at exactly the version;
#   - the installed platform binary's sha256 is its line in SHA256SUMS: the package job's for a staged install, the
#     GitHub release's public one for the registry's, so npm and GitHub are shown to carry the same bytes, and a copy
#     with one byte flipped is shown failing the same comparison;
#   - adamic build compiles a program with the runner's clang, and its output is a fixed text; and adamic js emits the
#     same program as JavaScript importing its runtime from 'adamic', as adamic --help documents;
#   - for a staged install, the launcher refuses the binary with one byte flipped, and adamic build, with no clang on
#     PATH, names clang and how to install it.
# darwin-x64 is gated on its binary's --version, its sums and the launcher's refusal alone, run natively on an Intel
# Mac: no release has proven adamic build there yet, so its builds are skipped and say so.
# Each check prints PASS or FAIL, and any FAIL fails the script.
set -euo pipefail

if [ "$#" -ne 5 ]; then
	echo "usage: check-install.sh staged|registry <version> <commit> <platform> <dist>" >&2
	exit 2
fi
mode=$1
version=$2
commit=$3
platform=$4
dist=$5
case $platform in
	darwin-arm64) asset=adamic-darwin-arm64 ;;
	darwin-x64) asset=adamic-darwin-amd64 ;;
	linux-x64) asset=adamic-linux-amd64 ;;
	linux-arm64) asset=adamic-linux-arm64 ;;
	*)
		echo "check-install.sh: no release carries $platform" >&2
		exit 2
		;;
esac
case $mode in
	staged | registry) ;;
	*)
		echo "check-install.sh: the mode is staged or registry, and was $mode" >&2
		exit 2
		;;
esac
scripts="$(cd "$(dirname "$0")" && pwd -P)"
work=$(mktemp -d)
failures=0
pass() { echo "PASS $*"; }
fail() {
	echo "FAIL $*"
	failures=$((failures + 1))
}
dispatcher=@system-inc/adamic
shim=adamic
platformPackage=@system-inc/adamic-$platform

# The C toolchain a user installs before adamic build, the machine's own: clang, and on Linux the lld it links with,
# which clang finds beside itself or on PATH. The script installs nothing, so what it proves is what the machine holds;
# a runner whose image lacks lld has it installed by the workflow's step before this one.
echo "clang: $(command -v clang) $(clang --version | head -n 1)"
if [ "$(uname -s)" = Linux ]; then
	echo "ld.lld: $(clang -print-prog-name=ld.lld)"
fi

# A go that fails loudly, first on PATH, so a check that ran go fails naming it rather than passing on a toolchain no
# user has.
nogo="$work/no-go"
mkdir -p "$nogo"
printf '#!/bin/sh\necho "adamic ran go ($*), which no user'"'"'s machine has" >&2\nexit 97\n' > "$nogo/go"
chmod 755 "$nogo/go"
export PATH="$nogo:$PATH"
unset GOROOT GOPATH GOFLAGS

sums="$work/SHA256SUMS"
if [ "$mode" = staged ]; then
	cp "$dist/binaries/SHA256SUMS" "$sums"
else
	# npm shows a publish in its metadata before it serves every tarball, so each one an install fetches is asked for
	# until it downloads, for up to half an hour.
	for attempt in $(seq 1 120); do
		waiting=""
		for name in "$shim" "$dispatcher" "$platformPackage"; do
			tarball=$(npm view "$name@$version" dist.tarball 2> /dev/null || true)
			if [ -z "$tarball" ] || ! curl --fail --silent --location --output /dev/null "$tarball"; then
				waiting="$waiting $name"
			fi
		done
		if [ -z "$waiting" ]; then
			break
		fi
		if [ "$attempt" -eq 120 ]; then
			echo "FAIL npm doesn't serve$waiting at $version after half an hour"
			exit 1
		fi
		sleep 15
	done
	curl --fail --silent --show-error --location --output "$sums" \
		"https://github.com/system-inc/adamic/releases/download/v$version/SHA256SUMS"
fi

# installRelease <project> <name> puts the release into an empty project by name: the staged tarballs a user's npm
# would fetch for it, or name@version from the registry.
installRelease() {
	local project=$1 name=$2
	mkdir -p "$project"
	printf '{"name":"consumer","private":true}\n' > "$project/package.json"
	if [ "$mode" = registry ]; then
		(cd "$project" && npm install --no-audit --no-fund "$name@$version")
		return
	fi
	local tarballs=("$dist/npm/system-inc-adamic-$version.tgz" "$dist/npm/system-inc-adamic-$platform-$version.tgz")
	if [ "$name" = "$shim" ]; then
		tarballs=("$dist/npm/adamic-$version.tgz" "${tarballs[@]}")
	fi
	(cd "$project" && npm install --no-audit --no-fund "${tarballs[@]}")
}

# sameBytes is whether file's sha256 is asset's line in SHA256SUMS.
sameBytes() {
	local file=$1 want got
	want=$(awk -v asset="$asset" '$2 == asset { print $1 }' "$sums")
	got=$(node -e 'const crypto = require("node:crypto"); const fs = require("node:fs"); process.stdout.write(crypto.createHash("sha256").update(fs.readFileSync(process.argv[1])).digest("hex"))' "$file")
	[ -n "$want" ] && [ "$got" = "$want" ]
}

# A loop, a string built up a piece at a time, and numbers, one of them fractional, held to the text written here, so
# an empty run can't pass.
source="$work/rows.a"
cat > "$source" << 'PROGRAM'
function triangle(count: number): number {
    let total = 0;
    for(let step = 1; step <= count; step++) {
        total += step;
    }
    return total;
}
let row = '';
for(let index = 1; index <= 4; index++) {
    row = row + `${index}`;
    console.log(`row ${index}: ${row}`);
}
console.log(`triangle of 100 is ${triangle(100)}`);
console.log(`half of 7 is ${7 / 2}`);
PROGRAM
printf 'row 1: 1\nrow 2: 12\nrow 3: 123\nrow 4: 1234\ntriangle of 100 is 5050\nhalf of 7 is 3.5\n' > "$work/expected.txt"

# check <name> installs the release by name into a project of its own and runs every check on it.
check() {
	local name=$1 label project adamic located binary first status program
	label="$name ($mode)"
	project="$work/$(printf '%s' "$name" | tr '@/' '__')"
	installRelease "$project" "$name"
	adamic="$project/node_modules/.bin/adamic"

	first=$("$adamic" --version | head -n 1)
	if [ "$first" = "adamic $version ($commit)" ]; then
		pass "$label: adamic --version through npm's shim says $first"
	else
		fail "$label: adamic --version says '$first', and this release is adamic $version ($commit)"
	fi
	if [ "$name" = "$shim" ]; then
		first=$(node "$project/node_modules/$shim/bin/adamic" --version | head -n 1)
		if [ "$first" = "adamic $version ($commit)" ]; then
			pass "$label: the shim's own command, through the scoped launcher, says $first"
		else
			fail "$label: the shim's own command says '$first', and this release is adamic $version ($commit)"
		fi
		located=$(cd "$project" && node -p 'const manifest = require("'"$shim"'/package.json"); JSON.stringify(manifest.dependencies) + " " + require("'"$dispatcher"'/package.json").version')
		if [ "$located" = "{\"$dispatcher\":\"$version\"} $version" ]; then
			pass "$label: the shim depends on $dispatcher at exactly $version, and that is the one installed"
		else
			fail "$label: the shim's dependencies and the installed dispatcher's version read $located"
		fi
	fi

	# The platform package as the launcher finds it, resolved from where the dispatcher is installed.
	located=$(cd "$project" && node -p 'require("node:path").dirname(require.resolve("'"$platformPackage"'/package.json", { paths: [require("node:path").dirname(require.resolve("'"$dispatcher"'/package.json"))] }))')
	binary="$located/bin/adamic"
	if sameBytes "$binary"; then
		pass "$label: the installed binary is $asset's line in SHA256SUMS"
	else
		fail "$label: the installed binary at $binary isn't $asset's line in SHA256SUMS"
	fi
	cp "$binary" "$project/flipped"
	bash "$scripts/flip-byte.sh" "$project/flipped"
	if sameBytes "$project/flipped"; then
		fail "$label: a copy with one byte flipped passed the same comparison"
	else
		pass "$label: a copy with one byte flipped fails the same comparison"
	fi

	if [ "$mode" = staged ]; then
		cp "$binary" "$project/original"
		bash "$scripts/flip-byte.sh" "$binary"
		status=0
		"$adamic" --version > "$project/tampered.out" 2> "$project/tampered.err" || status=$?
		if [ "$status" -ne 0 ] && ! grep -q '^adamic ' "$project/tampered.out"; then
			pass "$label: the launcher refuses the binary with one byte flipped, exit $status: $(head -n 1 "$project/tampered.err")"
		else
			fail "$label: the launcher ran the binary with one byte flipped, exit $status"
		fi
		cp "$project/original" "$binary"
	fi

	if [ "$platform" = darwin-x64 ]; then
		echo "SKIP $label: adamic build and adamic js, since darwin-x64 is gated on its --version and sums alone"
		return
	fi
	program="$project/program"
	mkdir -p "$program"
	cp "$source" "$program/rows.a"
	if (cd "$program" && "$adamic" build rows.a -o rows && ./rows > native.txt && cmp native.txt "$work/expected.txt"); then
		pass "$label: adamic build's program prints the text it must"
	else
		fail "$label: adamic build's program doesn't print the text it must"
		cat "$program/native.txt" 2> /dev/null || true
	fi
	# adamic js's output imports its runtime from 'adamic', which resolves to the oracle's module alone (adamic --help),
	# and no package ships it as an entry yet, so the check is that the JavaScript is emitted and imports from there.
	if (cd "$program" && "$adamic" js rows.a > rows.mjs && grep -q "^import { .* } from 'adamic';$" rows.mjs &&
		grep -q "triangle of 100 is" rows.mjs); then
		pass "$label: adamic js emits the program as JavaScript, importing its runtime from 'adamic' as documented"
	else
		fail "$label: adamic js didn't emit the program as JavaScript importing from 'adamic'"
		head -n 5 "$program/rows.mjs" 2> /dev/null || true
	fi

	if [ "$mode" = staged ]; then
		# No clang on PATH: only node, which npm's shim runs the launcher with, and the failing go.
		bare="$project/bare"
		mkdir -p "$bare"
		ln -s "$(command -v node)" "$bare/node"
		status=0
		(cd "$program" && PATH="$nogo:$bare" ADAMIC_TOOLS="" ADAMIC_SANDBOX="" "$adamic" build rows.a -o bare) 2> "$project/bare.err" || status=$?
		if [ "$status" -eq 1 ] && grep -q "build needs clang" "$project/bare.err"; then
			pass "$label: with no clang, adamic build exits 1 naming it: $(head -n 1 "$project/bare.err")"
		else
			fail "$label: with no clang, adamic build exited $status: $(cat "$project/bare.err")"
		fi
	fi
}

check "$dispatcher"
check "$shim"

echo "failures: $failures"
[ "$failures" -eq 0 ]
