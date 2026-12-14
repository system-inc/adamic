package build_sites

import (
	"path"
	"strings"
)

// goProgram says whether an exec's program is go.
func goProgram(program Value) bool {
	return (program.Known || program.Tail) && path.Base(program.Text) == "go"
}

// A goReading is what a go command's arguments, or a build's, say it builds.
type goReading struct {
	targets []Value
	flags   []Flag
	test    bool
	unknown []string
}

// readGoArguments reads go's arguments, with its subcommand first when command, or a build's arguments slice: each
// non-flag constant after the subcommand is a target, a value flag's value is never one, and an argument that isn't a
// constant is Unknown, since it could name anything.
func readGoArguments(values []walkValue, command bool) goReading {
	reading := goReading{}
	notConstant := "an argument of the build isn't a constant"
	if command {
		notConstant = "an argument of go isn't a constant"
	}
	verb, verbRead := "", !command
	listTest := false
	for index := 0; index < len(values); index++ {
		value := values[index]
		if value.flag != "" {
			reading.flag(value.flag, value.flagValue)
			continue
		}
		if !value.Known {
			reading.unknown = append(reading.unknown, notConstant)
			verbRead = true
			continue
		}
		text := value.Text
		if verbRead && (text == "-args" || text == "--args") {
			break
		}
		if len(text) > 1 && text[0] == '-' {
			name, flagText, written := strings.Cut(text, "=")
			if strings.HasPrefix(name, "--") {
				name = name[1:]
			}
			flagValue := Value{Text: flagText, Known: true}
			if !written && goValueFlags[name] {
				if index+1 < len(values) {
					index++
					flagValue = values[index].Value
				} else {
					flagValue = Value{Why: "a flag with no value"}
				}
			}
			if name == "-test" && (!written || flagText == "true") {
				listTest = true
			}
			reading.flag(name, flagValue)
			continue
		}
		if !verbRead {
			verb, verbRead = text, true
			continue
		}
		if verb == "run" && len(reading.targets) > 0 &&
			(!strings.HasSuffix(reading.targets[len(reading.targets)-1].Text, ".go") ||
				!strings.HasSuffix(text, ".go")) {
			// go run's arguments after its package, or after its files, are the program's own.
			break
		}
		reading.targets = append(reading.targets, value.siteValue())
	}
	reading.test = verb == "test" || verb == "vet" || verb == "list" && listTest
	return reading
}

// flag notes a flag go is passed: one that changes what's built or run is said, and one whose value names what runs
// is Unknown when its value isn't a constant.
func (reading *goReading) flag(name string, value Value) {
	if !siteFlags[name] {
		return
	}
	reading.flags = append(reading.flags, Flag{Name: name, Value: value})
	if opaqueFlags[name] && !value.Known {
		reading.unknown = append(reading.unknown, name+"'s value isn't a constant")
	}
}
