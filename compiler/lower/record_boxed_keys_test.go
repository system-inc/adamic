package lower

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/compiler/ir"
	"github.com/system-inc/adamic/compiler/load"
)

func TestRecordBoxedKeyEvaluatesOnce(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("../../internal/oracle/testdata/record_boxed_keys/p3-once.ts")
	if readError != nil {
		test.Fatal(readError)
	}
	program, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	main := fmt.Sprintf("%#v", program.Main)
	if calls := strings.Count(main, "ir.Call{"); calls != 1 {
		test.Fatalf("main should call the key producer once, has %d calls: %s", calls, main)
	}
	if conversions := strings.Count(main, "ir.NumberToString{Value:ir.Narrow{"); conversions != 1 {
		test.Fatalf("main should have one numeric key conversion, has %d: %s", conversions, main)
	}
}

func TestRecordBoxedKeyKeepsNonReadStops(test *testing.T) {
	test.Parallel()
	const recordStop = "a record key other than string or number"
	for _, probe := range []struct{ name, reason string }{
		{"p5-map", "a Map whose keys aren't strings, numbers, booleans, objects, arrays, maps or functions"},
		{"p6-write", recordStop},
		{"p7-in", recordStop},
		{"p7-has-own", recordStop},
		{"w01-nullish-assign", recordStop},
		{"w02-delete", recordStop},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile(
				filepath.Join("../../internal/oracle/testdata/record_boxed_keys", probe.name+".ts"),
			)
			if readError != nil {
				test.Fatal(readError)
			}
			_, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
			var stop *NotYet
			if !errors.As(lowerSourceAsError, &stop) || stop.What != probe.reason {
				test.Fatalf("want the original stop %q, got %v", probe.reason, lowerSourceAsError)
			}
		})
	}
}

func TestRecordBoxedKeyChecksEveryArm(test *testing.T) {
	test.Parallel()
	// TypeScript rejects these arms at element access before lowering, so read
	// the live parameter types from a valid program and exercise the key gate.
	path := writeAgreementSource(test, "main.ts", `
function keys(
    mixed: string | number, literals: "a" | 1, absent: string | number | undefined,
    flag: string | number | boolean, nilKey: string | number | null,
    objectKey: string | number | object, symbolKey: string | number | symbol
): void {}
`)
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	checked, release := program.Checker(context.Background(), file)
	defer release()
	for _, parameter := range file.Statements.Nodes[0].AsFunctionDeclaration().Parameters.Nodes {
		name := parameter.Name()
		want := name.Text() == "mixed" || name.Text() == "literals"
		if got := recordBoxedKeyType(checked.GetTypeAtLocation(name)); got != want {
			test.Errorf("%s: admitted %t, want %t", name.Text(), got, want)
		}
	}
}

func TestRecordBoxedKeyChecksStringNarrowing(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("../../internal/oracle/testdata/record_boxed_keys/s01-narrowed-local.ts")
	if readError != nil {
		test.Fatal(readError)
	}
	program, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
	if lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
	const message = "union member where the checker narrowed it away: a call since the narrowing put it back"
	want := fmt.Sprintf("To:%d, Checked:true, Message:%q", ir.String, message)
	if !strings.Contains(fmt.Sprintf("%#v", program.Main), want) {
		test.Fatalf("expected checked string narrowing in the record key: %#v", program.Main)
	}
}

func TestRecordBoxedKeyRejectsIntersectionArm(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("../../internal/oracle/testdata/record_boxed_keys/w03-intersection-arm.ts")
	if readError != nil {
		test.Fatal(readError)
	}
	_, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
	var stop *NotYet
	if !errors.As(lowerSourceAsError, &stop) ||
		stop.What != "a record key other than string or number" ||
		!strings.HasSuffix(stop.Where, ":3:31") {
		test.Fatalf("want the original record key stop at the index expression, got %v", lowerSourceAsError)
	}
}
