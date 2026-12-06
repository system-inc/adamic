// Overlaid into cohere/internal/format/graphql, without modifying the submodule.
package graphql

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/system-inc/cohere/internal/format/estree"
	"github.com/system-inc/cohere/internal/format/format_options"
)

// Not parallel: writes the fixed output paths supplied by the environment request.
func TestAdamicPrinter(t *testing.T) {
	path := os.Getenv("ADAMIC_PRINTER_REQUEST")
	if path == "" {
		t.Skip("stage 1 overlay")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var request struct {
		Sources  []string
		Answers  string
		Cases    string
		Mode     string
		Coverage string
		Kinds    string
	}
	if err = json.Unmarshal(data, &request); err != nil {
		t.Fatal(err)
	}
	// Each source's kind, a line each in the Kinds file, so a test can group the cases or leave a kind out.
	var kinds []string
	for range request.Sources {
		kinds = append(kinds, "request")
	}
	add := func(kind string, sources ...string) {
		for _, source := range sources {
			request.Sources = append(request.Sources, source)
			kinds = append(kinds, kind)
		}
	}
	// Exhaust the width boundary, argument counts, nesting and unicode widths.
	for width := 70; width <= 140; width++ {
		for _, value := range []string{"x", "é", "😀", "漢", "e\u0301", "\u2028", "\u0085"} {
			add("width", "query{f(a:\""+strings.Repeat(value, width)+"\",b:[1 2 3],c:{x:1 y:2})}")
		}
	}
	for count := 1; count <= 40; count++ {
		var args []string
		for i := 0; i < count; i++ {
			args = append(args, fmt.Sprintf(`argument%d: "value%d"`, i, i))
		}
		add("arguments", "query{f("+strings.Join(args, ",")+")}")
	}
	for _, item := range formatCases {
		add("format_cases", item.source)
	}
	generator := &adamicGenerator{random: rand.New(rand.NewSource(20261006))}
	for count := 0; count < 3000; count++ {
		document := generator.document()
		if generator.wild {
			add("generated_wild", document)
		} else {
			add("generated_tame", document)
		}
	}
	// The parser's hundreds-deep texts hold the port's recursion to Go's; the same shapes at depth 60 are what the
	// printer's fork comparison reads (adamicPrinterNestedTexts).
	add("recursion", adamicDeepTexts()...)
	add("deep", adamicPrinterNestedTexts(60)...)
	coverage := map[string]int{}
	var walk func(*estree.Node)
	walk = func(node *estree.Node) {
		if node == nil {
			return
		}
		coverage[node.Type()]++
		for _, key := range getVisitorKeys(node) {
			switch value := node.Get(key).(type) {
			case *estree.Node:
				walk(value)
			case estree.Nodes:
				for _, child := range value {
					walk(child)
				}
			}
		}
	}
	var answers, cases strings.Builder
	options := format_options.Default()
	switch request.Mode {
	case "narrow":
		options.PrintWidth = 80
		options.TabWidth = 2
	case "tabs":
		options.UseTabs = true
	case "tight":
		options.BracketSpacing = false
	}
	for _, source := range request.Sources {
		normalized := strings.TrimPrefix(source, "\ufeff")
		normalized = strings.ReplaceAll(strings.ReplaceAll(normalized, "\r\n", "\n"), "\r", "\n")
		document, _, parseErr := Parse(normalized)
		if parseErr == nil {
			walk(document)
		}
		formatted, err := Format(normalized, options)
		if err == nil && strings.HasPrefix(source, "\ufeff") {
			formatted = "\ufeff" + formatted
		}
		if err != nil {
			fmt.Fprintln(&answers, "error\t"+escapePrinter(err.Error()))
		} else {
			fmt.Fprintln(&answers, "ok\t"+escapePrinter(formatted))
		}
		fmt.Fprintln(&cases, ">"+escapePrinter(source))
	}
	for kind := range visitorKeys {
		if coverage[kind] == 0 {
			t.Errorf("corpus never reaches %s", kind)
		}
	}
	encoded, err := json.MarshalIndent(coverage, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if request.Coverage != "" {
		if err = os.WriteFile(request.Coverage, append(encoded, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d upstream format fixtures, %d AST kinds covered", len(formatCases), len(coverage))
	if err = os.WriteFile(request.Answers, []byte(answers.String()), 0644); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(request.Cases, []byte(cases.String()), 0644); err != nil {
		t.Fatal(err)
	}
	if request.Kinds != "" {
		if err = os.WriteFile(request.Kinds, []byte(strings.Join(kinds, "\n")+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

// adamicPrinterNestedTexts are adamicDeepTexts' twelve shapes at depth: lists, objects, selection sets and list types,
// each whole, broken at the bottom and with a closer missing. From depth 60 on, every level of a list or an object
// breaks under each option set (80 columns needs 40 levels, 120 columns 60), as it does hundreds deep; selection sets
// break at every level and list types never, at any depth. So depth 60 prints by the same path as the parser's
// hundreds, in answers of kilobytes rather than a megabyte.
func adamicPrinterNestedTexts(depth int) []string {
	lists := "{ a(b: " + strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth) + ") }"
	objects := "{ a(b: " + strings.Repeat("{c: ", depth) + "1" + strings.Repeat("}", depth) + ") }"
	selections := strings.Repeat("{ a ", depth) + strings.Repeat("}", depth)
	types := "query($a: " + strings.Repeat("[", depth) + "Int" + strings.Repeat("!]", depth) + ") { a }"
	return []string{
		lists, strings.Replace(lists, "]) }", ") }", 1), strings.Replace(lists, "1", `"never closed`, 1),
		objects, strings.Replace(objects, "}) }", ") }", 1), strings.Replace(objects, "1", `1.e`, 1),
		selections, selections[:len(selections)-1], strings.Replace(selections, "{ a }", "{ a(b: ?) }", 1),
		types, strings.Replace(types, "!]) {", "!) {", 1), strings.Replace(types, "Int", "Int @", 1),
	}
}
func escapePrinter(text string) string {
	return strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\r", "\\r", "\t", "\\t").Replace(text)
}
