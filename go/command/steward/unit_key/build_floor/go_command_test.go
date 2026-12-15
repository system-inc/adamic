package build_floor

import (
	"testing"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"
)

// knownArguments are constant arguments as the walker reads them.
func knownArguments(texts ...string) []build_sites.Value {
	values := []build_sites.Value{}
	for _, text := range texts {
		values = append(values, build_sites.Value{Text: text, Known: true})
	}
	return values
}

// An owner's package is read up to a test name glued to the last element of its path, and a package whose path holds a
// dot that no test name follows keeps it.
func TestAnOwnersPackageIsReadWithoutItsTest(test *testing.T) {
	test.Parallel()
	for owner, want := range map[string]string{
		"b.TestProduct_X": "b",
		"internal/oracle.TestProduct_ProgramSource": "internal/oracle",
		"internal/oracle":                "internal/oracle",
		"example.test/m/b.TestProduct_X": "example.test/m/b",
		"example.test/m/v1.2":            "example.test/m/v1.2",
		"example.Testing/m/b":            "example.Testing/m/b",
	} {
		if got := ownerPackage(owner); got != want {
			test.Errorf("owner %q: package %q, want %q", owner, got, want)
		}
	}
}

// A go command's subcommand is its first argument that is no flag, past a -C and the directory it names, and is empty
// when an argument before it can't be read or there is none.
func TestAGoCommandsSubcommandIsItsFirstArgumentThatIsNoFlag(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name      string
		arguments []build_sites.Value
		want      string
	}{
		{name: "the first argument", arguments: knownArguments("build", "./a"), want: "build"},
		{name: "past a flag", arguments: knownArguments("-v", "test"), want: "test"},
		{name: "past a -C and its directory", arguments: knownArguments("-C", "dir", "build"), want: "build"},
		{name: "only flags", arguments: knownArguments("-v", "-x"), want: ""},
		{name: "no arguments", want: ""},
		{
			name:      "an argument it can't read",
			arguments: append([]build_sites.Value{{Why: "a function result"}}, knownArguments("build")...),
			want:      "",
		},
	} {
		if got := goVerb(row.arguments); got != row.want {
			test.Errorf("%s: subcommand %q, want %q", row.name, got, row.want)
		}
	}
}

// A program named by a relative path with a directory in it is a file of the tree; a bare name and an absolute path are
// the box's own tools.
func TestAProgramNamedByARelativePathIsAScriptPath(test *testing.T) {
	test.Parallel()
	for name, want := range map[string]bool{
		"./run.sh":       true,
		"scripts/run.sh": true,
		"../run.sh":      true,
		"run.sh":         false,
		"sh":             false,
		"/usr/bin/true":  false,
	} {
		if got := isScriptPath(name); got != want {
			test.Errorf("%q: a script path %v, want %v", name, got, want)
		}
	}
}

// A script runs go when it says a go subcommand where a command starts, names go as a string, runs go's binary by its
// path or runs `$GO`; a name that only ends or starts in go does not.
func TestAGoInvocationIsWhatRunsGoInAScript(test *testing.T) {
	test.Parallel()
	for text, want := range map[string]bool{
		"go build ./b":                 true,
		"go test ./b":                  true,
		"go list ./...":                true,
		"cd .. && go vet ./b":          true,
		"echo hi\ngo run ./b\n":        true,
		`exec.Command("go")`:           true,
		"'go' build":                   true,
		"/usr/local/go/bin/go version": true,
		"$GO build":                    true,
		"${GO} test":                   true,
		"cargo build":                  false,
		"mongo build":                  false,
		"./go build":                   false,
		"gofmt -l .":                   false,
		"echo go":                      false,
		"echo hi":                      false,
	} {
		if got := goInvocation.MatchString(text); got != want {
			test.Errorf("%q: runs go %v, want %v", text, got, want)
		}
	}
}

// A value is said as a line says it: a constant quoted, a tail after an ellipsis, and a value the walker can't read
// with why.
func TestAValueIsSaidAsALineSaysIt(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		value build_sites.Value
		want  string
	}{
		{value: build_sites.Value{Text: "./a", Known: true}, want: `"./a"`},
		{value: build_sites.Value{Text: "bin/tool.sh", Tail: true}, want: "…/bin/tool.sh"},
		{value: build_sites.Value{Built: true}, want: "a built product"},
		{value: build_sites.Value{Self: true}, want: "the test binary itself"},
		{value: build_sites.Value{Why: "a function result"}, want: "unread (a function result)"},
	} {
		if got := valueText(row.value); got != row.want {
			test.Errorf("%+v: said %q, want %q", row.value, got, row.want)
		}
	}
}
