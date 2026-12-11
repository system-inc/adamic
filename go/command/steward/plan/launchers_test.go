package plan

import (
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// launcherDeclarations declares the fixture's one launcher, launcher, running git and node, its entry on line 5.
const launcherDeclarations = `{
    "version": 1,
    "edges": {},
    "launchers": {
        "launcher": {
            "runs": ["git", "node"],
            "why": "runs git and node over its fixtures, never the compiler"
        }
    }
}
`

// launcherClean is a launcher file every launch of which the census reads: literals and a constant its runs list,
// across lines and through go/compiler/toolchain, a handed *exec.Cmd, a local named exec that shadows the import, the
// road's words in a string and a comment, a quiet house package, one whose only launch is a generator no platform
// builds, and the allowed function and the plain type and constant of a house package that launches.
const launcherClean = `package launcher

import (
	"context"
	"os/exec"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/generated"
	"github.com/system-inc/adamic/helper"
	"github.com/system-inc/adamic/quiet"
)

// node is what the launcher runs its scripts with.
const node = "node"

// runner stands in for a value whose method is named as a launch road is.
type runner struct{}

func (runner) Command(name string) string { return name }

// Run runs what the declaration names.
func Run(callerContext context.Context, directory string, handed *exec.Cmd) (*exec.Cmd, error) {
	if _, isCommand := any(handed).(*exec.Cmd); !isCommand {
		return nil, nil
	}
	git := exec.CommandContext(callerContext, "git", "status")
	git.Dir = directory
	multiline := exec.Command(
		"node",
		"script.js",
	)
	_ = toolchain.CommandIn(directory, node, "--version")
	_ = toolchain.GitCommandIn(directory, []string{"log"}...)
	exec := runner{}
	_ = exec.Command(directory)
	_ = "exec.Command(directory)" // exec.Command(directory)
	_, _ = quiet.Quiet(), generated.Value
	_, _ = helper.Options{Name: directory}, helper.Limit
	_ = multiline
	return git, helper.Run(helper.Options{})
}
`

// launcherFaults is a launcher file that launches in every way the census can't read, each on a line of its own, and
// names the compiler in a comment.
const launcherFaults = `package launcher

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/system-inc/adamic/helper"
	"github.com/system-inc/adamic/relay"
)

// Faults launches in every way the census can't read.
func Faults(name string, arguments []string, command *exec.Cmd) {
	_ = exec.Command(name)
	_ = exec.Command("go", "build")
	_ = exec.Command(arguments...)
	start := exec.Command
	command.Path = name
	built := &exec.Cmd{Args: arguments}
	_, _, _ = syscall.Syscall(0, 0, 0, 0)
	_ = helper.Other()
	_ = relay.Relay()
	_, _ = os.StartProcess(name, arguments, nil)
	commands := []*exec.Cmd{{Args: arguments}}
	_, _, _ = start, built, commands
	// github.com/system-inc/adamic/go/compiler/lower
}
`

// launcherFaultPlaces are where launcherFaults, at launcher/faults.go, and its two siblings, a cgo file and a dot
// import, are refused.
var launcherFaultPlaces = []string{
	"launcher/cgo.go:4 LauncherCgo",
	"launcher/dotted.go:3 LauncherHiddenImport",
	"launcher/faults.go:14 LauncherComputedExecutable",
	"launcher/faults.go:15 LauncherUndeclaredExecutable",
	"launcher/faults.go:16 LauncherUnreadArguments",
	"launcher/faults.go:17 LauncherUncalled",
	"launcher/faults.go:18 LauncherPathWrite",
	"launcher/faults.go:19 LauncherHandBuiltCommand",
	"launcher/faults.go:20 LauncherRawSystemCall",
	"launcher/faults.go:21 LauncherUnallowedMember",
	"launcher/faults.go:23 LauncherComputedExecutable",
	"launcher/faults.go:24 LauncherHandBuiltCommand",
	"launcher/faults.go:26 LauncherCompilerReference",
	"launcher/faults.go:9 LauncherUnallowedImport",
}

// launcherFaultFiles are launcherFaults and its two siblings, by path.
var launcherFaultFiles = map[string]string{
	"launcher/faults.go": launcherFaults,
	"launcher/cgo.go":    "package launcher\n\n// #include <stdlib.h>\nimport \"C\"\n",
	"launcher/dotted.go": "package launcher\n\nimport . \"os/exec\"\n\n" +
		"// Dotted names a launch road with no package before it.\nfunc Dotted() *Cmd { return Command(\"git\") }\n",
}

// quietChanged is quiet/quiet.go as a change elsewhere than the launcher writes it.
const quietChanged = "package quiet\n\n// Quiet is quiet.\nfunc Quiet() int { return 2 }\n"

// launcherExecutors is the base's executors.txt of the fixture: one allow-launch line, for the function the clean
// launcher calls.
const launcherExecutors = "# allow-launch: launcher helper.Run: runs git over the handed name; J-abcdefg traced it\n"

// launchersFixture is a module with one declared launcher whose every launch reads, beside the house packages it
// imports: helper, which launches through os/exec; relay, which launches only through helper; quiet, which launches
// nothing; and generated, whose only launch is a generator no platform builds.
func launchersFixture(test *testing.T) (fixture, string) {
	test.Helper()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod":                         goModule,
		compiler_census.DeclarationsPath: launcherDeclarations,
		reads_lines.ExecutorsPath:        launcherExecutors,
		"launcher/launcher.go":           launcherClean,
		"helper/helper.go": "package helper\n\nimport \"os/exec\"\n\n" +
			"// Options is what Run is handed.\ntype Options struct{ Name string }\n\n" +
			"// Limit is how many runs Run makes.\nconst Limit = 3\n\n" +
			"// Run runs git.\n" +
			"func Run(options Options) error { return exec.Command(\"git\", options.Name).Run() }\n\n" +
			"// Other runs node.\nfunc Other() error { return exec.Command(\"node\").Run() }\n",
		"relay/relay.go": "package relay\n\nimport \"github.com/system-inc/adamic/helper\"\n\n" +
			"// Relay runs what helper runs.\nfunc Relay() error { return helper.Other() }\n",
		"quiet/quiet.go":         "package quiet\n\n// Quiet launches nothing.\nfunc Quiet() int { return 1 }\n",
		"generated/generated.go": "package generated\n\n// Value is generated.\nconst Value = 1\n",
		"generated/generate.go": "//go:build ignore\n\npackage main\n\nimport \"os/exec\"\n\n" +
			"func main() { _ = exec.Command(\"go\", \"generate\").Run() }\n",
	})
	return made, base
}

// checkedLaunchers is what the launchers check found over the change from base to candidate, failing the test when
// it couldn't run.
func checkedLaunchers(test *testing.T, made fixture, base string, candidate string) outcome {
	test.Helper()
	found, checkError := checkLaunchers(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	return found
}

// A launcher whose every launch reads passes with nothing to say: a constant executable its runs list in any
// spelling, a local that shadows exec, the road's words in a string or a comment, and the house packages it may
// import. Mutants: names resolved by their text, and the shadowing local reads as a computed launch; a generator no
// platform builds read as its package's, and generated reads as launching.
func TestLaunchersPassALauncherWhoseEveryLaunchReads(test *testing.T) {
	test.Parallel()
	made, base := launchersFixture(test)
	candidate := made.commit(map[string]string{"launcher/launcher.go": launcherClean + "\n// Run is read whole.\n"})
	found := checkedLaunchers(test, made, base, candidate)
	if len(found.reds) != 0 || len(found.notes) != 0 {
		test.Errorf("the clean launcher found reds %v and notes %v, want none", places(found.reds), places(found.notes))
	}
}

// A launcher file the change adds is red on each line it launches by a road the census can't read, all of them in
// one round: a computed executable, one its runs don't name, a spread, a road named without its call, a Path written,
// a hand-built exec.Cmd, a raw system call, a house function no allow-launch line names, a house package that
// launches only through another, cgo, a dot import, and a reference to the compiler. Mutants: a computed executable
// read as fine; house packages unread; the reading of a house package through the ones it imports dropped; a
// []*exec.Cmd literal read as a pointer another call made.
func TestLaunchersNameEveryLaunchAChangedLauncherCantVouchFor(test *testing.T) {
	test.Parallel()
	made, base := launchersFixture(test)
	candidate := made.commit(launcherFaultFiles)
	found := checkedLaunchers(test, made, base, candidate)
	if got := places(found.reds); !slices.Equal(got, launcherFaultPlaces) {
		test.Errorf("the faults found\n  %v\nwant\n  %v", got, launcherFaultPlaces)
	}
	if len(found.notes) != 0 {
		test.Errorf("the faults found notes %v, want none", places(found.notes))
	}
	for _, finding := range found.reds {
		if finding.Rule == "LauncherUnallowedImport" &&
			!strings.Contains(finding.Message, "relay/relay.go imports helper, where helper/helper.go imports "+
				"os/exec") {
			test.Errorf("the relay's red doesn't say where it launches: %q", finding.Message)
		}
	}
}

// A launcher file the base already holds is the base's: a change that leaves it alone finds its every refusal as a
// note, and fails nothing, while a change that writes the launcher's declaration answers for all of it, since a
// change that declares a package a launcher takes its compiler keys away. Mutant: a written declaration touches
// nothing, and the faults stay notes.
func TestLaunchersChargeABasesLauncherOnlyToAChangeThatTouchesIt(test *testing.T) {
	test.Parallel()
	made, _ := launchersFixture(test)
	base := made.commit(launcherFaultFiles)
	elsewhere := made.commit(map[string]string{"quiet/quiet.go": quietChanged})
	found := checkedLaunchers(test, made, base, elsewhere)
	if len(found.reds) != 0 {
		test.Errorf("a change elsewhere found reds %v, want none", places(found.reds))
	}
	if got := places(found.notes); !slices.Equal(got, launcherFaultPlaces) {
		test.Errorf("a change elsewhere found notes\n  %v\nwant\n  %v", got, launcherFaultPlaces)
	}
	declared := made.commit(map[string]string{
		compiler_census.DeclarationsPath: strings.Replace(launcherDeclarations, `"node"]`, `"node", "sh"]`, 1),
	})
	written := checkedLaunchers(test, made, elsewhere, declared)
	if got := places(written.reds); !slices.Equal(got, launcherFaultPlaces) {
		test.Errorf("a written declaration found reds\n  %v\nwant\n  %v", got, launcherFaultPlaces)
	}
}

// A launcher is judged by the base's allow-launch lines alone: a candidate that adds lines naming what it adds is
// still red for each, since a change can't allow itself. Mutant: the allows are read at the candidate, and both pass.
func TestLaunchersJudgeAChangeByTheBasesAllowLaunchLines(test *testing.T) {
	test.Parallel()
	made, base := launchersFixture(test)
	candidate := made.commit(map[string]string{
		reads_lines.ExecutorsPath: launcherExecutors +
			"# allow-launch: launcher helper.Other: the candidate's own; J-abcdefg traced it\n" +
			"# allow-launch: launcher relay.Relay: the candidate's own; J-abcdefg traced it\n",
		"launcher/others.go": "package launcher\n\nimport (\n\t\"github.com/system-inc/adamic/helper\"\n" +
			"\t\"github.com/system-inc/adamic/relay\"\n)\n\n// Others runs what the candidate's own lines name.\n" +
			"func Others() error {\n\t_ = relay.Relay()\n\treturn helper.Other()\n}\n",
	})
	found := checkedLaunchers(test, made, base, candidate)
	want := []string{"launcher/others.go:11 LauncherUnallowedMember", "launcher/others.go:5 LauncherUnallowedImport"}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("the candidate's own allows found %v, want %v", got, want)
	}
}

// deadExecutors is a base's executors.txt with an allow-launch line in use, one no file of its launcher names, one
// naming a package the tree holds no path under, and one for a launcher nothing declares.
const deadExecutors = launcherExecutors +
	"# allow-launch: launcher helper.Other: no file names it any longer; J-abcdefg traced it\n" +
	"# allow-launch: launcher missing/package.Thing: a package the tree holds no path under; J-abcdefg traced it\n" +
	"# allow-launch: undeclared helper.Run: a launcher no declaration names; J-abcdefg traced it\n"

// A dead allow-launch line, one that allows nothing, is the change's only when it touched the line's launcher, and a
// note otherwise; one naming a package the tree doesn't hold is no dead line, and one the candidate deletes is passed
// by, since that is the fix. Mutant: every dead line is charged to every change.
func TestLaunchersChargeADeadAllowLaunchLineToAChangeThatTouchedItsLauncher(test *testing.T) {
	test.Parallel()
	made, _ := launchersFixture(test)
	base := made.commit(map[string]string{reads_lines.ExecutorsPath: deadExecutors})
	elsewhere := made.commit(map[string]string{"quiet/quiet.go": quietChanged})
	untouched := checkedLaunchers(test, made, base, elsewhere)
	wantNotes := []string{
		reads_lines.ExecutorsPath + ":2 LaunchAllowDead",
		reads_lines.ExecutorsPath + ":4 LaunchAllowDead",
	}
	if got := places(untouched.notes); len(untouched.reds) != 0 || !slices.Equal(got, wantNotes) {
		test.Errorf("a change elsewhere found reds %v and notes %v, want none and %v",
			places(untouched.reds), got, wantNotes)
	}
	launcherTouched := made.commit(map[string]string{
		"launcher/launcher.go": launcherClean + "\n// Run is read whole.\n",
	})
	touched := checkedLaunchers(test, made, elsewhere, launcherTouched)
	if got, want := places(touched.reds), wantNotes[:1]; !slices.Equal(got, want) {
		test.Errorf("a change to the launcher found reds %v, want %v", got, want)
	}
	if got, want := places(touched.notes), wantNotes[1:]; !slices.Equal(got, want) {
		test.Errorf("a change to the launcher found notes %v, want %v", got, want)
	}
	deleted := made.commit(map[string]string{
		reads_lines.ExecutorsPath: strings.Replace(deadExecutors,
			"# allow-launch: launcher helper.Other: no file names it any longer; J-abcdefg traced it\n", "", 1),
		"launcher/launcher.go": launcherClean + "\n// Run is read again.\n",
	})
	fixed := checkedLaunchers(test, made, elsewhere, deleted)
	want := []string{reads_lines.ExecutorsPath + ":3 LaunchAllowDead"}
	if got := places(fixed.notes); len(fixed.reds) != 0 || !slices.Equal(got, want) {
		test.Errorf(
			"deleting the dead line found reds %v and notes %v, want none and %v", places(fixed.reds), got, want,
		)
	}
}

// An allow-launch line of the base's that can't stand is the gate's policy not parsing, so the check can't run and
// Plan is refused, never red; one the candidate writes is red on its line, since the next change's base reads it.
// Mutant: a base line that can't stand is passed over, and the check runs.
func TestLaunchersRefuseABaseAllowLaunchLineThatCantStand(test *testing.T) {
	test.Parallel()
	made, _ := launchersFixture(test)
	malformed := launcherExecutors + "# allow-launch: launcher helper.Other: names no trace job\n"
	base := made.commit(map[string]string{reads_lines.ExecutorsPath: malformed})
	_, checkError := checkLaunchers(made.judged(base, base))
	if checkError == nil || !strings.Contains(checkError.Error(), reads_lines.ExecutorsPath+", line 2") {
		test.Errorf("the base's malformed line gave %v, want an error naming its line 2", checkError)
	}
	repeated := launcherExecutors + "# allow-launch: launcher helper.Run: named again; J-abcdefg traced it\n" +
		"# allow-launch: launcher helper.*: a glob; J-abcdefg traced it\n"
	candidate := made.commit(map[string]string{reads_lines.ExecutorsPath: repeated})
	_, baseCheckError := checkLaunchers(made.judged(base, candidate))
	if baseCheckError == nil {
		test.Error("the base's malformed line didn't refuse the check over a candidate that fixes it")
	}
	clean := made.commit(map[string]string{reads_lines.ExecutorsPath: launcherExecutors})
	written := made.commit(map[string]string{reads_lines.ExecutorsPath: repeated})
	found := checkedLaunchers(test, made, clean, written)
	want := []string{
		reads_lines.ExecutorsPath + ":2 LaunchAllowUnreadable",
		reads_lines.ExecutorsPath + ":3 LaunchAllowUnreadable",
	}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("the candidate's lines found %v, want %v", got, want)
	}
}

// A declaration the change writes is red for each thing its runs or its tree can't stand, on its entry's line: a run
// that names adamic or nothing, a tree place that is a compiler, by its name or under Go's tool directory, a bare
// name, a trace that is no job, a place named twice, and an entry without its trace. Mutant: a compiler's name is no
// reason, and the tree may place clang.
func TestLaunchersRefuseADeclarationWhoseTreeReachesACompiler(test *testing.T) {
	test.Parallel()
	made, base := launchersFixture(test)
	candidate := made.commit(map[string]string{compiler_census.DeclarationsPath: `{
    "version": 1,
    "edges": {},
    "launchers": {
        "launcher": {
            "runs": ["git", "node", "adamic-runner", ""],
            "tree": [
                {"place": "/usr/bin/clang", "trace": "J-abcdefg"},
                {"place": "/usr/local/go/pkg/tool/linux_amd64/vet_helper", "trace": "J-abcdefg"},
                {"place": "sh", "trace": "J-abcdefg"},
                {"place": "/bin/sh", "trace": "not a job"},
                {"place": "/usr/bin/env", "trace": "J-abcdefg"},
                {"place": "/usr/bin/env", "trace": "J-abcdefg"},
                {"place": "/bin/tar"}
            ],
            "why": "runs git and node over its fixtures, never the compiler"
        }
    }
}
`})
	found := checkedLaunchers(test, made, base, candidate)
	var messages []string
	for _, finding := range found.reds {
		if finding.Rule != "LauncherDeclaration" || finding.Line == nil || *finding.Line != 5 {
			test.Errorf("a red isn't the declaration's on line 5: %v", places([]report.Finding{finding}))
		}
		messages = append(messages, finding.Message)
	}
	for _, said := range []string{
		`runs "adamic-runner"`,
		`runs ""`,
		"/usr/bin/clang is a compiler",
		"/usr/local/go/pkg/tool/linux_amd64/vet_helper is a compiler",
		`tree place "sh" is no exact place`,
		"/bin/sh cites no trace job",
		"/usr/bin/env is named twice",
		"a tree entry is {\"place\", \"trace\"}",
	} {
		if !slices.ContainsFunc(messages, func(message string) bool { return strings.Contains(message, said) }) {
			test.Errorf("no red says %q; the reds say:\n%s", said, strings.Join(messages, "\n"))
		}
	}
	if len(messages) != 8 {
		test.Errorf("the declaration found %d reds, want 8:\n%s", len(messages), strings.Join(messages, "\n"))
	}
}

// newcomerDeclared closes launcherDeclarations with a second launcher, newcomer, after launcher.
const newcomerDeclared = "        },\n" +
	"        \"newcomer\": {\"runs\": [\"git\"], \"why\": \"runs git through helper, never the compiler\"}\n" +
	"    }\n}\n"

// A package the change newly declares a launcher is the change's whole, so it can't declare itself one to leave the
// compiler's keys while its house launches go unallowed: newcomer's call through helper is red though the change
// leaves its file alone and writes an allow-launch line of its own. Mutant: a written declaration touches nothing,
// and newcomer's import is a note.
func TestLaunchersHoldANewlyDeclaredLauncherToTheBasesAllowLaunchLines(test *testing.T) {
	test.Parallel()
	made, _ := launchersFixture(test)
	base := made.commit(map[string]string{
		"newcomer/newcomer.go": "package newcomer\n\nimport \"github.com/system-inc/adamic/helper\"\n\n" +
			"// Newcomer runs git through helper.\nfunc Newcomer() error { return helper.Run(helper.Options{}) }\n",
	})
	candidate := made.commit(map[string]string{
		compiler_census.DeclarationsPath: strings.Replace(
			launcherDeclarations, "        }\n    }\n}\n", newcomerDeclared, 1,
		),
		reads_lines.ExecutorsPath: launcherExecutors +
			"# allow-launch: newcomer helper.Run: the candidate's own; J-abcdefg traced it\n",
	})
	found := checkedLaunchers(test, made, base, candidate)
	want := []string{"newcomer/newcomer.go:3 LauncherUnallowedImport"}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Errorf("the newly declared launcher found reds %v, want %v", got, want)
	}
}
