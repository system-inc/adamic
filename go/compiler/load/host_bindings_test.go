package load

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// hostBindingHeadings are the audit table's columns, in order.
var hostBindingHeadings = []string{
	"Name",
	"Declaration",
	"Node",
	"native",
	"javascript",
	"wasm32",
	"Model",
	"Divergence",
	"Ruling",
}

// The host-binding table is an axiom under Language's audit (#00qn5az): go/compiler/load/host_bindings_audit.md's
// Rows section and host_bindings.json say the same rows, cell for cell, both ways, and every row names
// the ruling or task that made it. A row is its name in its declaration's file, so core.ts's process and
// tracing.ts's are two rows of the audit. Mutant (b), go/tests/oracle/testdata/host_bindings/mutants.md:
// a row's ruling dropped from the JSON goes red here.
// Ruling: Adamic.md#modules.host-bindings.
func TestHostBindingsAudit(test *testing.T) {
	test.Parallel()
	rows, hostBindingsError := HostBindings()
	if hostBindingsError != nil {
		test.Fatal(hostBindingsError)
	}
	audited, hostBindingsAuditedError := hostBindingsAudited("../../../go/compiler/load/host_bindings_audit.md")
	if hostBindingsAuditedError != nil {
		test.Fatal(hostBindingsAuditedError)
	}
	table := map[string]bool{}
	for _, row := range rows {
		key := hostBindingKey(row.Name, row.Declaration.File)
		table[key] = true
		cells, found := audited[key]
		if !found {
			test.Errorf("%s: a row in host_bindings.json the audit doesn't list", key)
			continue
		}
		want := hostBindingCells(row)
		for index, heading := range hostBindingHeadings {
			if cells[index] != want[index] {
				test.Errorf("%s: the audit's %s is %q, the table's %q", key, heading, cells[index], want[index])
			}
		}
	}
	for key, cells := range audited {
		if !table[key] {
			test.Errorf("%s: a row the audit lists that host_bindings.json doesn't hold", key)
		}
		if strings.TrimSpace(cells[len(cells)-1]) == "" {
			test.Errorf("%s: the audit's row names no ruling", key)
		}
	}
}

// hostBindingKey names a row as the table keys it, its name in its declaration's file.
func hostBindingKey(name, file string) string {
	return name + " in " + file
}

// hostBindingCells is a row as the audit writes it, unescaped.
func hostBindingCells(row HostBinding) []string {
	column := func(target HostBindingColumn) string {
		if target.Answer == HostBindingPending {
			return fmt.Sprintf("Pending (%s)", target.Owner)
		}
		return string(target.Answer)
	}
	model := "none"
	switch {
	case row.Model.Path != "":
		model = "`" + row.Model.Path + "`"
	case row.Model.Task != "":
		model = row.Model.Task + ", not built"
	}
	divergence := "none"
	if row.Divergence != "" {
		divergence = row.Divergence
	}
	node := fmt.Sprintf("%s, %s module, `%s`", row.Node.Version, row.Node.Module, row.Node.TypeOf)
	if row.Node.CommonJs != "" {
		node += fmt.Sprintf("; CommonJS script, `%s`", row.Node.CommonJs)
	}
	return []string{
		row.Name,
		fmt.Sprintf(
			"%s, `declare %s %s: %s`",
			row.Declaration.File,
			row.Declaration.Keyword,
			row.Name,
			row.Declaration.Type,
		),
		node,
		column(row.Native), column(row.JavaScript), column(row.Wasm32),
		model, divergence, row.Ruling,
	}
}

// hostBindingsAudited reads the audit's Rows table: each row's cells by its name in its declaration's file
// (hostBindingKey), the file read from the front of the Declaration cell, with `\|` unescaped.
func hostBindingsAudited(file string) (map[string][]string, error) {
	data, readError := os.ReadFile(file)
	if readError != nil {
		return nil, readError
	}
	rows := map[string][]string{}
	section, found, heading := false, false, false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "## ") {
			section = strings.TrimSpace(line) == "## Rows"
			found = found || section
			continue
		}
		if !section || !strings.HasPrefix(line, "|") {
			continue
		}
		var cells []string
		for _, cell := range strings.Split(strings.ReplaceAll(strings.Trim(line, "|"), `\|`, "\x00"), "|") {
			cells = append(cells, strings.ReplaceAll(strings.TrimSpace(cell), "\x00", "|"))
		}
		if !heading {
			if strings.Join(cells, ",") != strings.Join(hostBindingHeadings, ",") {
				return nil, fmt.Errorf(
					"%s: the Rows table's headings are %q, want %q",
					file,
					cells,
					hostBindingHeadings,
				)
			}
			heading = true
			continue
		}
		if strings.Trim(strings.Join(cells, ""), "- ") == "" {
			continue
		}
		if len(cells) != len(hostBindingHeadings) {
			return nil, fmt.Errorf(
				"%s: a row of %d cells, want %d: %s",
				file,
				len(cells),
				len(hostBindingHeadings),
				line,
			)
		}
		declared, _, _ := strings.Cut(cells[1], ", ")
		key := hostBindingKey(cells[0], declared)
		if _, twice := rows[key]; twice {
			return nil, fmt.Errorf("%s: %s is listed twice", file, key)
		}
		rows[key] = cells
	}
	if !found || !heading {
		return nil, fmt.Errorf("%s has no Rows table", file)
	}
	return rows, nil
}

// A row the table can't trust is no row: the parser refuses it, naming why, and every reader of the
// table then fails closed (ambientRefusal reports the error at the first ambient value declaration).
func TestHostBindingsRefuseAnUntrustedRow(test *testing.T) {
	test.Parallel()
	const row = `{"name": "onProfilerEvent", "declaration": {"file": "performance.ts", "keyword": "let", "type": "number"}, "node": {"version": "v24.21.0", "module": "ES", "typeof": "undefined"}, "native": {"answer": "Absent"}, "javascript": {"answer": "Absent"}, "wasm32": {"answer": "Absent"}, "model": {"path": "", "task": ""}, "divergence": "", "ruling": "#00qn5az"}`
	if _, parseHostBindingsError := parseHostBindings([]byte("[" + row + "]")); parseHostBindingsError != nil {
		test.Fatalf("the control row: %v", parseHostBindingsError)
	}
	for _, probe := range []struct{ name, from, to, want string }{
		{"no ruling", `"ruling": "#00qn5az"`, `"ruling": " "`, "no ruling or task names what made the row"},
		{
			"a pending column with no owner",
			`"native": {"answer": "Absent"}`,
			`"native": {"answer": "Pending"}`,
			"the native column is pending with no owner to clear it",
		},
		{
			"an owner on a cleared column",
			`"wasm32": {"answer": "Absent"}`,
			`"wasm32": {"answer": "Absent", "owner": "Platforms"}`,
			"the wasm32 column names an owner but isn't pending",
		},
		{
			"an answer the table doesn't know",
			`"javascript": {"answer": "Absent"}`,
			`"javascript": {"answer": "Maybe"}`,
			"the javascript column answers neither Provided, Absent nor Pending",
		},
		{
			"a Provided column with no model",
			`"javascript": {"answer": "Absent"}`,
			`"javascript": {"answer": "Provided"}`,
			"a model is named exactly when a column is Provided",
		},
		{
			"a model with no Provided column",
			`"path": ""`,
			`"path": "node:process"`,
			"a model is named exactly when a column is Provided",
		},
		{
			"a CommonJS answer",
			`"module": "ES"`,
			`"module": "CommonJS"`,
			"Node's answer needs its version, module mode ES and a typeof answer",
		},
		{
			"a CommonJS answer typeof never gives",
			`"typeof": "undefined"`,
			`"typeof": "undefined", "commonjs": "absent"`,
			"Node's CommonJS answer, when it's recorded, is a typeof answer",
		},
		{"a var", `"keyword": "let"`, `"keyword": "var"`, "the declaration's keyword is neither const nor let"},
		{
			"a path",
			`"file": "performance.ts"`,
			`"file": "compiler/performance.ts"`,
			"the declaration's file isn't the basename of a .ts file",
		},
		{"an unknown field", `"divergence": ""`, `"divergence": "", "trusted": true`, `unknown field "trusted"`},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			changed := strings.Replace(row, probe.from, probe.to, 1)
			if changed == row {
				test.Fatalf("%q isn't in the control row", probe.from)
			}
			if _, parseHostBindingsError := parseHostBindings(
				[]byte("[" + changed + "]"),
			); parseHostBindingsError == nil || !strings.Contains(parseHostBindingsError.Error(), probe.want) {
				test.Errorf("got %v, want an error containing %q", parseHostBindingsError, probe.want)
			}
		})
	}
	if _, parseHostBindingsError := parseHostBindings(
		[]byte("[" + row + ", " + row + "]"),
	); parseHostBindingsError == nil || !strings.Contains(
		parseHostBindingsError.Error(),
		"load: host binding row 2 (onProfilerEvent): a second row for the name in performance.ts",
	) {
		test.Errorf("two rows for one name in one file: got %v", parseHostBindingsError)
	}
}

// A row is its name and its declaration's file together, so a name declared in two files has a row for
// each, as process has in core.ts and tracing.ts, and only the same name in the same file is a second
// row. Mutant (m), go/tests/oracle/testdata/host_bindings/mutants.md: parseHostBindings keyed on the name
// alone again, and the row in another file is refused.
func TestHostBindingsKeyANameByItsFile(test *testing.T) {
	test.Parallel()
	const row = `{"name": "process", "declaration": {"file": "core.ts", "keyword": "const", "type": "unknown"}, "node": {"version": "v24.21.0", "module": "ES", "typeof": "object"}, "native": {"answer": "Provided"}, "javascript": {"answer": "Provided"}, "wasm32": {"answer": "Provided"}, "model": {"path": "node:process", "task": ""}, "divergence": "", "ruling": "#00qn5az"}`
	elsewhere := strings.Replace(row, `"file": "core.ts"`, `"file": "tracing.ts"`, 1)
	if elsewhere == row {
		test.Fatal("the control row names no file to move")
	}
	rows, parseHostBindingsError := parseHostBindings([]byte("[" + row + ", " + elsewhere + "]"))
	if parseHostBindingsError != nil {
		test.Fatalf("the same name in another file: got %v, want two rows", parseHostBindingsError)
	}
	if len(rows) != 2 || rows[0].Declaration.File != "core.ts" || rows[1].Declaration.File != "tracing.ts" {
		test.Errorf("the same name in another file: got %+v, want core.ts's row and tracing.ts's", rows)
	}
	if _, parseHostBindingsError := parseHostBindings(
		[]byte("[" + row + ", " + elsewhere + ", " + elsewhere + "]"),
	); parseHostBindingsError == nil ||
		!strings.Contains(
			parseHostBindingsError.Error(),
			"load: host binding row 3 (process): a second row for the name in tracing.ts",
		) {
		test.Errorf("the same name in the same file: got %v, want the third row refused", parseHostBindingsError)
	}
}
