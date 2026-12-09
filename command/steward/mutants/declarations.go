package mutants

import (
	"path"
	"regexp"
	"strings"
)

// declarationSuffix ends the name of every file that declares mutants.
const declarationSuffix = ".mutants.md"

// machineForm says what each cell of a row in machine form holds, for a red that asks for one.
const machineForm = "Patch an exact .patch path in the tree, Red the one test the patch turns red, and Run the " +
	"command that runs that test"

// The cells of a row in machine form: an exact patch in the tree, its one test, a Go test or subtest's name or a
// unittest's dotted one, and the command that runs it, on one line and holding no backtick.
var (
	patchCell = regexp.MustCompile(`^[A-Za-z0-9._/-]+\.patch$`)
	testCell  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_/.-]*$`)
	runCell   = regexp.MustCompile("^[^`\n]+$")
)

// readRows is every mutant the declaration at file holds, in its order. A line that starts with `|` is a table's; one
// whose first cell is Mutant heads a table, naming its columns; a line of a headed table is a row unless it holds
// only the dashes, colons and spaces of the line under the head; any other line ends the table. A declaration with no
// such table holds no row.
func readRows(file string, content []byte) []row {
	var rows []row
	var header []string
	line := uint64(0)
	for text := range strings.Lines(string(content)) {
		line++
		if !strings.HasPrefix(strings.TrimLeft(text, " \t"), "|") {
			header = nil
			continue
		}
		cells := strings.Split(strings.Trim(strings.TrimSpace(text), "|"), "|")
		for index := range cells {
			cells[index] = strings.TrimSpace(cells[index])
		}
		switch {
		case strings.EqualFold(cells[0], "mutant"):
			header = make([]string, len(cells))
			for index, cell := range cells {
				header[index] = strings.ToLower(cell)
			}
		case header != nil && strings.Trim(strings.Join(cells, ""), "-: ") != "":
			rows = append(rows, rowOf(file, len(rows)+1, line, header, cells))
		}
	}
	return rows
}

// rowOf is the row whose cells sit under header, with each cell that isn't in machine form named in its unread.
func rowOf(file string, ordinal int, line uint64, header []string, cells []string) row {
	read := row{file: file, ordinal: ordinal, line: line}
	for index, column := range header {
		if index >= len(cells) {
			break
		}
		switch column {
		case "patch":
			read.patch = cellValue(cells[index])
		case "red":
			read.test = cellValue(cells[index])
		case "run":
			read.run = cellValue(cells[index])
		}
	}
	if !patchCell.MatchString(read.patch) || !insideTree(read.patch) {
		read.unread = append(read.unread, "Patch")
	}
	if !testCell.MatchString(read.test) {
		read.unread = append(read.unread, "Red")
	}
	if !runCell.MatchString(read.run) {
		read.unread = append(read.unread, "Run")
	}
	return read
}

// cellValue is a cell's text with one pair of backticks around it taken off.
func cellValue(cell string) string {
	if len(cell) > 1 && strings.HasPrefix(cell, "`") && strings.HasSuffix(cell, "`") {
		return cell[1 : len(cell)-1]
	}
	return cell
}

// insideTree says a slash-separated path names a file inside the tree as written: clean, relative, and climbing out
// of no directory, so the patch applied is the one the tree holds at that path.
func insideTree(slashPath string) bool {
	return path.Clean(slashPath) == slashPath && !path.IsAbs(slashPath) && slashPath != ".." &&
		!strings.HasPrefix(slashPath, "../")
}
