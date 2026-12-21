package build_floor

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/unit_key_main/build_sites"
)

// interpreters are the programs whose first argument that isn't a flag is a script they run.
var interpreters = map[string]bool{
	"node":      true,
	"python":    true,
	"python3":   true,
	"sh":        true,
	"bash":      true,
	"/bin/sh":   true,
	"/bin/bash": true,
	"zsh":       true,
	"perl":      true,
	"ruby":      true,
	"deno":      true,
	"bun":       true,
}

// codeFlags are the interpreter flags whose next argument is code to run, never a script's name.
var codeFlags = map[string]bool{"-c": true, "-e": true, "--eval": true, "-p": true}

// goBuilds are the go subcommands that build the package where they run when no package is named.
var goBuilds = map[string]bool{"build": true, "test": true, "vet": true, "install": true, "run": true, "generate": true}

// goInvocation matches a script's run of go: a shell's `go build` and its kin, an argument list's "go", or a path to
// go's binary.
var goInvocation = regexp.MustCompile(
	"(^|[^\\w./$-])go\\s+(build|test|run|vet|list|install|generate|tool|mod|env)\\b|[\"'`]go[\"'`]|\\bbin/go\\b|\\$\\{?GO\\}?\\b",
)

// goVerb is a go command's subcommand: its first argument that isn't a flag, past a -C and its directory; "" when it
// can't be read, which builds nothing goBuilds names.
func goVerb(arguments []build_sites.Value) string {
	for position := 0; position < len(arguments); position++ {
		argument := arguments[position]
		if !argument.Known {
			return ""
		}
		if argument.Text == "-C" {
			position++
			continue
		}
		if !strings.HasPrefix(argument.Text, "-") {
			return argument.Text
		}
	}
	return ""
}

// isScriptPath says whether a program name is a relative file path, which runs a file of the tree, never a program the
// box's `PATH` finds. An absolute path is a tool of the box's own.
func isScriptPath(name string) bool {
	return strings.Contains(name, "/") && !path.IsAbs(name)
}

// ownerPackage is the package an owner names: owners say "<package> <test>", and one says "<package>.<test>", which
// names no directory, so a last path element's ".Test..." is the test's, never the package's.
func ownerPackage(owner string) string {
	slash := strings.LastIndex(owner, "/")
	if dot := strings.Index(owner[slash+1:], ".Test"); dot >= 0 {
		return owner[:slash+1+dot]
	}
	return owner
}

// valueText is a value as a line says it.
func valueText(value build_sites.Value) string {
	switch {
	case value.Known:
		return strconv.Quote(value.Text)
	case value.Tail:
		return "…/" + value.Text
	case value.Built:
		return "a built product"
	case value.Self:
		return "the test binary itself"
	}
	return "unread (" + value.Why + ")"
}
