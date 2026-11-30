source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh && source cloud/gates/steps.sh && gate_begin touched-packages-whole || exit 1
# ask: --size F16 --needs History
# touched-packages-whole: go test of every package holding a changed file, whole (cloud/gates/diff-to-gates.json). A
# changed file's package is the nearest directory at or above it that holds .go files, above any testdata, so a new
# oracle fixture runs internal/oracle whole; a path under cohere/ is the submodule's, and one with no package above it
# (a doc at the root) is named and needs none. A walked package is tested only where the box can build it: one whose Go
# files build constraints all exclude for linux, as ./bench/apple's are darwin's, made its go test -list stop the gate
# at setup, red for the box's platform and never the head's (Library's red on #0t7w29t, J-r12y51n), so it's named on
# the line above the verdict as not tested here, never read as passed. The drop is for build constraints alone: a
# package go list can't read any other way stops the gate at packages, naming go's error.
# This file is the whole command of a Loom sealed job at the head's own sha, from its first line, which opens sealed so a
# rented machine takes it. cloud/submit-gates.py matches it by sha256 against the job's commandSha256, so any change here
# is a new recipe, and jobs of the old one stop counting.
gate_base
python3 -I - "$gateBase" > "$gateScratch/packages" << 'PYTHON' || gate_abort packages "reading the head's packages"
import os, subprocess, sys
changed = subprocess.run(['git', 'diff', '--no-renames', '--name-only', '-z', sys.argv[1], 'HEAD'],
                         capture_output=True, check=True).stdout.decode().split('\0')
packages = set()
for path in filter(None, changed):
    if path == 'cohere' or path.startswith('cohere/'):
        print(f'# {path}: the submodule, not read here', file=sys.stderr)
        continue
    parts = path.split('/')[:-1]
    if 'testdata' in parts:
        parts = parts[:parts.index('testdata')]
    while parts:
        directory = '/'.join(parts)
        if os.path.isdir(directory) and any(name.endswith('.go') for name in os.listdir(directory)):
            packages.add('./' + directory)
            break
        parts.pop()
    else:
        print(f'# {path}: no package holds it', file=sys.stderr)
for package in sorted(packages):
    print(package)
PYTHON
mapfile -t gateWalked < "$gateScratch/packages"
printf 'touched packages: %s\n' "${gateWalked[*]:-none}"
# One go list a package, so its own answer decides it, and what's kept is the walk's ./<directory>, never mapped back
# from an import path: K and its import path when it holds a Go file for this box, D and its ignored files when it
# holds none but build constraints exclude some, and E with go's error for anything else, such as a directory of
# another module or a package that doesn't load, which stops the gate rather than reading as not tested here.
# A file that imports "C" is listed in CgoFiles, never GoFiles, while cgo is on, so a package of cgo files alone is
# kept by it; with cgo off, go lists the same file as ignored, and its reason reads as cgo below.
gateListing='{{if or .GoFiles .CgoFiles .TestGoFiles .XTestGoFiles}}K {{.ImportPath}}'
gateListing+='{{else if .IgnoredGoFiles}}D{{range .IgnoredGoFiles}} {{.}}{{end}}{{else}}E {{.Error}}{{end}}'
gatePackages=()
gateDropped=()
: > "$gateScratch/dropped"
for gatePackage in "${gateWalked[@]}"; do
	gateListed=$(go list -e -f "$gateListing" "$gatePackage" 2> "$gateScratch/go-list.stderr") ||
		gate_abort packages "go list $gatePackage: $(tr '\n' ' ' < "$gateScratch/go-list.stderr")"
	case "$gateListed" in
	'K '*) gatePackages+=("$gatePackage") ;;
	'D '*)
		gateDropped+=("$gatePackage")
		printf '%s\t%s\n' "$gatePackage" "${gateListed#D }" >> "$gateScratch/dropped"
		;;
	*)
		gateListed=${gateListed#E }
		gate_abort packages "go list $gatePackage: ${gateListed//$'\n'/ }"
		;;
	esac
done
# Why each was dropped, read from its ignored files as go/build reads them: a //go:build line, or the legacy // +build
# lines, or a _GOOS or _GOARCH file name, or an import of "C" with cgo off. A constraint of the platform alone (cgo
# among it) is the OS or arch; any other word is a build tag (Compiler on #0t7w29t, 20:14:14Z:
# stage1/cohere/lint/rules/base-consistency-no-console's one Go file is lintoracle's, J-sc90d8h), and the line names
# who runs the package with it, since this gate never does. A file ignored for no reason read here stops the gate.
python3 -I - "$gateScratch/dropped" > "$gateScratch/why" << 'PYTHON' || gate_abort packages "reading why one dropped"
import os, re, sys
# go/build's own lists (internal/syslist), and the release and compiler words a toolchain sets for itself
systems = {'aix', 'android', 'darwin', 'dragonfly', 'freebsd', 'hurd', 'illumos', 'ios', 'js', 'linux', 'nacl',
           'netbsd', 'openbsd', 'plan9', 'solaris', 'wasip1', 'windows', 'zos'}
architectures = {'386', 'amd64', 'amd64p32', 'arm', 'armbe', 'arm64', 'arm64be', 'loong64', 'mips', 'mipsle',
                 'mips64', 'mips64le', 'mips64p32', 'mips64p32le', 'ppc', 'ppc64', 'ppc64le', 'riscv', 'riscv64',
                 's390', 's390x', 'sparc', 'sparc64', 'wasm'}
# Who builds a tag's files, by the -tags it passes in the tree: lintoracle's adapters are compiled into the lint Go
# oracle with -tags=lintoracle and an overlay inside cohere (stage1/cohere/lint/oracles/oracles.go), and nothing else
# in the tree passes it. A tag missing here prints that none does, so a tag a gate or lane takes up is added here.
runners = {'lintoracle': 'stage1/cohere/lint/oracles TestProduct_LintGoOracle'}
def platform(word):
    return (word in systems or word in architectures or word in ('unix', 'cgo', 'gc', 'gccgo')
            or re.fullmatch(r'go1\.\d+', word) is not None or word.startswith('goexperiment.'))
def constraint(package, path):
    legacy = []
    for line in open(path, errors='replace'):
        line = line.strip()
        if line.startswith('//go:build '):
            return line[len('//go:build '):].strip()
        if line.startswith('// +build '):
            legacy.append(line[len('// +build '):].strip())
        if line.startswith('package '):
            break
    if legacy:
        return ' && '.join(legacy)
    parts = os.path.basename(path)[:-len('.go')].removesuffix('_test').split('_')[1:]
    if parts and parts[-1] in architectures:
        return ' && '.join(parts[-2:] if len(parts) > 1 and parts[-2] in systems else parts[-1:])
    if parts and parts[-1] in systems:
        return parts[-1]
    # A file that imports "C" carries cgo as a constraint of its own, so with cgo off go ignores it for that
    if re.search(r'^import\s+(?:"C"|\(\s*"C"\s*\))\s*$', open(path, errors='replace').read(), re.MULTILINE):
        return 'cgo'
    sys.exit(f'{package}: {path} is ignored for no reason read here')
for line in open(sys.argv[1]):
    package, files = line.rstrip('\n').split('\t')
    found = sorted({constraint(package, os.path.join(package, name)) for name in files.split()})
    words = {word for expression in found for word in re.findall(r'[A-Za-z0-9_.]+', expression)}
    tags = sorted(word for word in words if not platform(word))
    if not tags:
        print(f'# {package}: no Go files for linux ({"; ".join(found)}), not tested here')
        continue
    runs = [f'run with {tag} by {runners[tag]}' if tag in runners else f'none does run it with {tag}' for tag in tags]
    if len(tags) == 1:
        runs = [f'run with it by {runners[tags[0]]}' if tags[0] in runners else 'none does run it with the tag']
    print(f'# {package}: only under build tag {", ".join(tags)}, not tested here; {"; ".join(runs)}')
PYTHON
gate_dropped() {
	cat "$gateScratch/why"
}
if [ ${#gateWalked[@]} -eq 0 ]; then
	gate_pass "no package holds a changed file"
	gate_end
fi
if [ ${#gatePackages[@]} -eq 0 ]; then
	gate_pass "no package this box can build holds a changed file, not tested here: ${gateDropped[*]}"
	gate_dropped
	gate_end
fi
gate_preamble npm sandboxed_npm
gate_products "${gatePackages[@]}"
gate_go_test touched-packages-whole "${gatePackages[@]/%//}"
gate_dropped
gate_end
