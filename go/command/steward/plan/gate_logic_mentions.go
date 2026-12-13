package plan

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// mentionPattern is a run of path characters, the most a mention can be before its basename.
var mentionPattern = regexp.MustCompile(`[A-Za-z0-9_./-]*$`)

// runsCommands is a Python file that runs a shell or a process, whose strings may be the commands it runs.
var runsCommands = regexp.MustCompile(`\bsubprocess\b|\bos\.(system|popen|exec[a-z]*|spawn[a-z]*)\b|\bexec\(`)

// slashCommentExtensions are the files whose comments open with //.
var slashCommentExtensions = []string{".go", ".ts", ".js", ".mjs", ".cjs"}

// readsTest says content, user's text, names the test at test in a mention that is read: one that resolves to test
// (resolvesTo) and isn't printed or a comment (printedOrComment). Each mention is the run of path characters ending in
// the test's basename, whole, so a longer name that ends in it is none. holders are the paths of the tree whose
// basename is the test's.
func readsTest(content string, user string, test string, holders map[string]bool) bool {
	name := path.Base(test)
	printed := printedOrComment(content, user)
	for offset := 0; ; {
		at := strings.Index(content[offset:], name)
		if at < 0 {
			return false
		}
		at += offset
		end := at + len(name)
		offset = end
		if end < len(content) && isNameByte(content[end]) {
			continue
		}
		token := mentionPattern.FindString(content[:at]) + name
		if path.Base(token) != name || printed(at) {
			continue
		}
		if resolvesTo(token, user, test, holders) {
			return true
		}
	}
}

// isNameByte says a byte continues a file name, so a mention running on past the basename names another file.
func isNameByte(character byte) bool {
	return character == '_' ||
		character == '-' ||
		character == '.' ||
		('0' <= character && character <= '9') ||
		('a' <= character && character <= 'z') ||
		('A' <= character && character <= 'Z')
}

// resolvesTo says a mention, a run of path characters ending in the test's basename, means the test at test from
// user's file. One with a folder names test when it is test, ends in it after a variable or a root (/test), or is it
// relative to user's folder; any other folder is another file of that name, as a script naming a copy of its own
// test under a scratch folder does. A bare basename means the file of that name in user's folder or the nearest
// folder above it that holds one, as a script that reads it beside itself or from its parent does. With none above,
// the name could be any file of it, so it counts: a gate that joins a folder it holds elsewhere to a bare name still
// names the test.
func resolvesTo(token string, user string, test string, holders map[string]bool) bool {
	mention := strings.TrimPrefix(token, "./")
	if strings.Contains(mention, "/") {
		return mention == test ||
			strings.HasSuffix(mention, "/"+test) ||
			path.Join(path.Dir(user), mention) == test
	}
	for folder := path.Dir(user); ; folder = path.Dir(folder) {
		if candidate := path.Join(folder, mention); holders[candidate] {
			return candidate == test
		}
		if folder == "." || folder == "/" {
			return true
		}
	}
}

// printedOrComment answers, for an offset in content, whether the text there is only printed or a comment, never
// read: a line that's a comment (# in Python, a shell script or a file with no extension; // in Go, TypeScript or
// JavaScript), a shell line that echoes or printfs to the terminal, a Python line that prints, and Python text in a
// triple-quoted string, unless the file runs a shell or a process at all (runsCommands), when such a string may be a
// command it runs. A report's recipe, written into the report it prints, is one of those strings.
func printedOrComment(content string, user string) func(int) bool {
	extension := path.Ext(user)
	python := extension == ".py"
	shell := extension == ".sh" || extension == ""
	slashes := slices.Contains(slashCommentExtensions, extension)
	var texts [][2]int
	if python && !runsCommands.MatchString(content) {
		texts = tripleQuoted(content)
	}
	return func(at int) bool {
		for _, span := range texts {
			if span[0] <= at && at < span[1] {
				return true
			}
		}
		start := strings.LastIndexByte(content[:at], '\n') + 1
		end := len(content)
		if newline := strings.IndexByte(content[at:], '\n'); newline >= 0 {
			end = at + newline
		}
		line := strings.TrimSpace(content[start:end])
		switch {
		case (python || shell) && strings.HasPrefix(line, "#"):
			return true
		case slashes && strings.HasPrefix(line, "//"):
			return true
		// A print whose output goes on is a read: an echo or printf piped, redirected or captured, and a Python
		// print to a file. A Python print's standard output piped by whoever runs it is out of reach, and reads as
		// printed.
		case shell && (strings.HasPrefix(line, "echo ") || strings.HasPrefix(line, "printf ")):
			return !strings.ContainsAny(line, "|>`") && !strings.Contains(line, "$(")
		case python && strings.HasPrefix(line, "print("):
			return !strings.Contains(line, "file=")
		}
		return false
	}
}

// tripleQuoted is each triple-quoted string's span in Python text, read past comments and one-line strings so a quote
// in either never opens one.
func tripleQuoted(content string) [][2]int {
	spans := [][2]int{}
	for at := 0; at < len(content); {
		switch {
		case content[at] == '#':
			newline := strings.IndexByte(content[at:], '\n')
			if newline < 0 {
				return spans
			}
			at += newline
		case strings.HasPrefix(content[at:], `"""`) || strings.HasPrefix(content[at:], "'''"):
			delimiter := content[at : at+3]
			closing := strings.Index(content[at+3:], delimiter)
			if closing < 0 {
				return append(spans, [2]int{at, len(content)})
			}
			spans = append(spans, [2]int{at, at + 3 + closing + 3})
			at += 3 + closing + 3
		case content[at] == '"' || content[at] == '\'':
			quote := content[at]
			at++
			for at < len(content) && content[at] != quote && content[at] != '\n' {
				if content[at] == '\\' {
					at++
				}
				at++
			}
			at++
		default:
			at++
		}
	}
	return spans
}
