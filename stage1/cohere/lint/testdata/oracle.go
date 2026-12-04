// Built through an overlay inside cohere, using its unmodified syntax-only rules.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/parser"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/system-inc/cohere/internal/edit"
	"github.com/system-inc/cohere/internal/typescript_language/report"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"os"
	"sort"
	"strings"
	"unicode/utf16"
)

func written(text string) string {
	var result strings.Builder
	for _, r := range text {
		if r >= 32 && r <= 126 && r != '\\' {
			result.WriteRune(r)
		} else if r <= 65535 {
			fmt.Fprintf(&result, `\u%04x`, r)
		} else {
			h, l := utf16.EncodeRune(r)
			fmt.Fprintf(&result, `\u%04x\u%04x`, h, l)
		}
	}
	return result.String()
}

// The wave workers' compact protocol is retained where its delimiters cannot collide.
func simpleSuggestion(fixes []rule.Fix) bool {
	if len(fixes) == 0 {
		return false
	}
	for _, fix := range fixes {
		if strings.ContainsAny(fix.Text, "|:") {
			return false
		}
	}
	return true
}
func run(row string, countOnly bool, out *bufio.Writer) int {
	fields := strings.Split(row, "\t")
	for len(fields) < 7 {
		fields = append(fields, "")
	}
	path := fields[0]
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	source := string(data)
	diagnostics := collect(path, source, fields)
	if countOnly {
		return len(diagnostics)
	}
	for _, d := range diagnostics {
		start, end := d.Range.Pos(), d.Range.End()
		var rendered strings.Builder
		report.Write(&rendered, []rule.Diagnostic{d}, report.Coverage{})
		display := rendered.String()
		footer := strings.LastIndex(display, "✗ cohere (")
		if footer < 0 {
			panic("cohere report shape changed")
		}
		fmt.Fprint(out, display[:footer])
		repair, replacement, suggestion := "", "", ""
		if len(d.Fixes) > 0 {
			repair = "fix"
			replacement = d.Fixes[0].Text
		}
		if len(d.Suggestions) > 0 {
			s := d.Suggestions[0]
			if len(d.Suggestions) == 1 && len(s.Fixes) == 1 && s.Fixes[0].Range == d.Range {
				repair = "suggestion"
				replacement = s.Fixes[0].Text
				suggestion = s.Message.Description
			} else if len(d.Suggestions) == 1 && simpleSuggestion(s.Fixes) {
				repair = "suggestion-edits:" + s.Message.Id
				var edits []string
				for _, fix := range s.Fixes {
					edits = append(edits, fmt.Sprintf("%d:%d:%s", fix.Range.Pos(), fix.Range.End(), fix.Text))
				}
				replacement = strings.Join(edits, "|")
				suggestion = s.Message.Description
			} else {
				repair, replacement, suggestion = "suggestions", "", ""
			}
		}
		editStart, editEnd := start, end
		if len(d.Fixes) > 0 {
			editStart = d.Fixes[0].Range.Pos()
			editEnd = d.Fixes[0].Range.End()
		}
		if repair == "suggestion" {
			editStart = d.Suggestions[0].Fixes[0].Range.Pos()
			editEnd = d.Suggestions[0].Fixes[0].Range.End()
		}
		fmt.Fprintf(out, "range %d %d %s %s\t%s\t%s\t%d %d\n", start, end, d.Message.Id, repair, written(replacement), written(suggestion), editStart, editEnd)
		// A finding with several automatic edits: cohere's edit engine proposes each one on its own
		// (edit.ProposalsFrom), so the first rides the range line and the rest follow, in order.
		if len(d.Fixes) > 1 {
			for _, fix := range d.Fixes[1:] {
				fmt.Fprintf(out, "fix-edit\t%d %d\t%s\n", fix.Range.Pos(), fix.Range.End(), written(fix.Text))
			}
		}
		if repair == "suggestions" {
			for _, suggestion := range d.Suggestions {
				fmt.Fprintf(out, "suggestion\t%s\t%s\t%d\n", written(suggestion.Message.Id), written(suggestion.Message.Description), len(suggestion.Fixes))
				for _, fix := range suggestion.Fixes {
					fmt.Fprintf(out, "suggestion-edit\t%d %d\t%s\n", fix.Range.Pos(), fix.Range.End(), written(fix.Text))
				}
			}
		}
	}
	if fields[6] == "recovery" {
		fmt.Fprintln(out, "recovery findings only")
		return len(diagnostics)
	}
	result, err := edit.FixText(path, source, func(fileName, text string) ([]edit.Proposal, error) {
		return edit.ProposalsFrom(collect(fileName, text, fields)), nil
	}, 10)
	if err != nil {
		panic(fmt.Sprintf("fix failed: %v %+v", err, result))
	}
	for _, rejection := range result.Rejected {
		fmt.Fprintf(out, "rejected %s %d %d %s %s\n", rejection.Proposal.RuleName, rejection.Proposal.Fix.Range.Pos(), rejection.Proposal.Fix.Range.End(), rejection.ConflictsWith, rejection.Reason)
	}
	// A run that exhausts the pass budget is cohere's answer too, not a harness failure: the file is left
	// as found, with a fix-engine rejection, and the rules still proposing are named.
	if !result.Converged {
		fmt.Fprintf(out, "unconverged\t%s\n", strings.Join(result.UnconvergedRules, ","))
	}
	fixed := result.Text
	fmt.Fprintf(out, "fixed\t%s\n", written(fixed))
	return len(diagnostics)
}

// parse is the file as typescript-go parses it, in the script kind its extension names.
func parse(path, source string) *ast.SourceFile {
	kind := core.ScriptKindTS
	switch {
	case strings.HasSuffix(path, ".tsx"):
		kind = core.ScriptKindTSX
	case strings.HasSuffix(path, ".jsx"):
		kind = core.ScriptKindJSX
	case strings.HasSuffix(path, ".js"):
		kind = core.ScriptKindJS
	}
	return parser.ParseSourceFile(ast.SourceFileParseOptions{FileName: tspath.RootedFilePathFromAbsolute(path), PathKey: tspath.CaseSensitive.PathKey(tspath.RootedPathFromAbsolute(path))}, source, kind)
}

func collect(path, source string, fields []string) []rule.Diagnostic {
	file := parse(path, source)
	if len(file.Diagnostics()) != 0 && fields[6] != "recovery" {
		panic(fmt.Sprintf("invalid corpus %s: %v; source=%q", path, file.Diagnostics(), source))
	}
	// The registry's order is the listener order: the five first rules by their pinned order, then the rest
	// by public name. The port dispatches each node in the same order, so ties at one position agree.
	var diagnostics []rule.Diagnostic
	var listeners []rule.Listeners
	for _, item := range registeredRules() {
		subject := item.subject(nil)
		// Manifest sets carry boundary commas, even for one rule; keep registry order.
		if fields[1] != "" && fields[1] != "all" && fields[1] != subject.Name && !strings.Contains(fields[1], ","+subject.Name+",") {
			continue
		}
		ctx := rule.Context{SourceFile: file, FileCache: rule.NewFileCache(), Report: func(d rule.Diagnostic) { d.RuleName = subject.Name; diagnostics = append(diagnostics, d) }}
		options := item.options(fields)
		// A row that selects this rule and carries options must reach an adapter that decodes them. An
		// adapter returning nil there would run the rule on its defaults and still agree with any port that
		// reads no options either. An "all" row's options are one bag for every rule, so a rule with none of
		// its own ignores them there.
		if options == nil && fields[1] == subject.Name && fields[5] != "" && fields[5] != "null" {
			panic(fmt.Sprintf("%s: options %s reached an adapter that decodes none", subject.Name, fields[5]))
		}
		listeners = append(listeners, item.subject(options).Run(ctx))
	}
	var walk func(*ast.Node)
	walk = func(n *ast.Node) {
		for _, listener := range listeners {
			if visit := listener[n.Kind]; visit != nil {
				visit(n)
			}
		}
		n.ForEachChild(func(child *ast.Node) bool { walk(child); return false })
	}
	walk(file.AsNode())
	sort.SliceStable(diagnostics, func(i, j int) bool { return diagnostics[i].Range.Pos() < diagnostics[j].Range.Pos() })
	return diagnostics
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		panic("missing file")
	}
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	if args[0] != "--manifest" {
		run(args[0], false, out)
		return
	}
	data, err := os.ReadFile(args[1])
	if err != nil {
		panic(err)
	}
	// --diagnostics answers, per row, whether typescript-go's parse of its file reports a diagnostic: 1 or 0.
	// A test marks such a row "recovery", which compares findings only, rather than asking the oracle to
	// fix a file Go would refuse (a legacy octal escape, say, which no-octal-escape exists to report).
	if len(args) > 2 && args[2] == "--diagnostics" {
		for _, row := range strings.Split(string(data), "\n") {
			if row == "" {
				continue
			}
			path := strings.Split(row, "\t")[0]
			source, err := os.ReadFile(path)
			if err != nil {
				panic(err)
			}
			if len(parse(path, string(source)).Diagnostics()) != 0 {
				fmt.Fprintln(out, 1)
			} else {
				fmt.Fprintln(out, 0)
			}
		}
		return
	}
	countOnly := len(args) > 2 && args[2] == "--count"
	count, index := 0, 0
	for _, row := range strings.Split(string(data), "\n") {
		if row == "" {
			continue
		}
		if !countOnly {
			fmt.Fprintf(out, "case %d\n", index)
		}
		count += run(row, countOnly, out)
		index++
	}
	if countOnly {
		fmt.Fprintln(out, count)
	}
}

// decodeOptionsCell decodes a row's options cell, field 5, into into, the rule's own options type or the
// json.RawMessage a rule with none keeps. A cell that will not decode stops the oracle with the rule, the cell and the
// error named, so a broken row reads as itself in the parent test's output.
func decodeOptionsCell(ruleName string, fields []string, into any) {
	if decodeError := json.Unmarshal([]byte(fields[5]), into); decodeError != nil {
		// Invariant: field 5 is JSON a test, a capture's json.Marshal of the rule's own options type, or a witness
		// sidecar wrote for this rule, so it decodes into that type; a cell that does not is a broken test row.
		panic(fmt.Sprintf("%s: options cell %s does not decode: %v", ruleName, fields[5], decodeError))
	}
}

// bindOracle preserves absent versus supplied options. Rules that never read options
// ignored the case's value before typed binding; rules that read them asserted strictly.
func bindOracle[Options any](subject rule.Rule[Options], options any) rule.Bound {
	if noOptions, ok := any(subject).(rule.Rule[rule.NoOptions]); ok {
		if options == nil {
			return rule.Bind(noOptions, rule.Given[rule.NoOptions]{})
		}
		return rule.Bind(noOptions, rule.Configured(rule.NoOptions{}))
	}
	if options == nil {
		return rule.Bind(subject, rule.Given[Options]{})
	}
	typed, matches := options.(Options)
	if !matches {
		panic(fmt.Sprintf("rule %s reads options as %T, but the case supplied %T", subject.Name, *new(Options), options))
	}
	return rule.Bind(subject, rule.Configured(typed))
}
