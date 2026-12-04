package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func jsxManifest(test *testing.T) (string, int) {
	test.Helper()
	cases := []string{
		`const x = <div/>;`, `const x = <div></div>;`, `const x = <></>;`,
		`const x = <><a/><b>text</b></>;`,
		`const x = <Foo.Bar baz data-value="a\nb" xml:lang='en' {...props}/>;`,
		`const x = <ns:tag ns:attr="&amp;">&lt; héllo 😀</ns:tag>;`,
		`const x = <this.Component flag={true} value={a, b}>{...items}{/* comment */}{value}</this.Component>;`,
		`const x = <Foo<T, U> ref={ref}><Foo.Bar<T[]>/></Foo>;`,
		`const x = <Foo<T,>><Bar<A<B<C>>, U,>/></Foo>;`,
		`const x = <div attr=<><i/></> other=<span/>/>;`,
		"const x = <div a=\" first\r\n second\\u1234 &quot;\">\n  \t\r\n</div>;",
		"const x = <div>{/a/.test(x)}{`a${x}b`}{x < y ? <a/> : <b/>}</div>;",
		`const f = <T,>(x: T) => <span>{x}</span>;`,
		`const f = <T extends {}>(x: T) => <span>{x}</span>;`,
		`const f = <const T, U = string>(x: T) => <span>{x}</span>;`,
		`const f = async <T,>(x: T) => <span>{await x}</span>;`,
		`const x = <T>(x) =&gt; x</T>;`,
		`const x = (<div/>).props; const y = <div/> ? 1 : 2;`,
		`class C { m() { return <this attr={this.x}/>; } }`,
		`const x = <#tag/>;`,
		`const x = <ns:#tag/>;`,
		`const x = <Foo #attr ns:#attr/>;`,
	}
	names := []string{"div", "Foo.Bar", "this.Widget", "ns:item", "custom-element"}
	attributes := []string{"", ` bool`, ` data-x="\123"`, ` ns:key={x < y}`, ` {...props} a={value}`, ` a=<Child/>`}
	children := []string{"", "text 😀", "\n  \n", "{value}", "{/* note */}<Child/>"}
	for _, name := range names {
		for _, attr := range attributes {
			for _, child := range children {
				cases = append(cases, fmt.Sprintf("const x = <%s%s>%s</%s>;", name, attr, child, name))
			}
		}
	}
	directory := test.TempDir()
	var rows []string
	for caseIndex, source := range cases {
		for variantIndex, variant := range []string{
			source,
			"/* é 😀 */\r\n" + strings.ReplaceAll(source, "\n", "\r\n"),
		} {
			path := filepath.Join(directory, fmt.Sprintf("jsx-%d-%d.tsx", caseIndex, variantIndex))
			if writeError := os.WriteFile(path, []byte(variant), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			rows = append(rows, path)
		}
	}
	for _, extension := range []string{".jsx", ".js", ".mjs", ".cjs"} {
		path := filepath.Join(directory, "javascript"+extension)
		if writeError := os.WriteFile(
			path,
			[]byte(`const x = <div data-x='raw\n'>{value}</div>;`),
			0o644,
		); writeError != nil {
			test.Fatal(writeError)
		}
		rows = append(rows, path)
	}
	path := filepath.Join(directory, "manifest")
	if writeError := os.WriteFile(path, []byte(strings.Join(rows, "\n")+"\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path, len(rows)
}

func TestJsxNode(test *testing.T) {
	test.Parallel()
	manifest, count := jsxManifest(test)
	directory, absolutePathError := filepath.Abs(".")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	oracle := goOracle(test)
	want := execute(test, "", oracle, "--manifest", manifest, "--whole")
	seen := map[string]bool{}
	for _, line := range strings.Split(string(want.output), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 2 {
			seen[fields[1]] = true
		}
	}
	kinds := strings.Fields(string(execute(test, "", oracle, "--jsx-kinds").output))
	for _, kind := range kinds {
		if !seen[kind] {
			test.Fatalf("Go JSX inventory kind not covered: %s", kind)
		}
	}
	test.Logf("all %d Go JSX AST kinds covered", len(kinds))
	got := wholeNode(test, directory, manifest, false)
	if diff := difference(got.output, want.output); diff != "" {
		test.Fatal(diff)
	}
	test.Logf("%d JSX inputs, %d identical whole-tree bytes", count, len(want.output))
}

// Not parallel: release throughput and full native tree comparisons share this corpus.
func TestJsxNative(test *testing.T) {
	manifest, count := jsxManifest(test)
	directory, absolutePathError := filepath.Abs(".")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	oracle := goOracle(test)
	want := execute(test, "", oracle, "--manifest", manifest, "--whole")
	for _, sanitize := range []bool{true, false} {
		binary := buildPort(test, directory, sanitize)
		got := execute(test, "", binary, "--manifest", manifest, "--whole")
		if diff := difference(got.output, want.output); diff != "" {
			test.Fatal(diff)
		}
		test.Logf("sanitize=%t: %d JSX inputs, %d identical whole-tree bytes", sanitize, count, len(want.output))
	}
}
