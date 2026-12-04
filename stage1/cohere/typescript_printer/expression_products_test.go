package typescript_printer

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/typescript_printer/oracles"
)

func TestTsPrinterCachedMetadataRelocation(test *testing.T) {
	test.Parallel()
	first, second, product, copy := test.TempDir(), test.TempDir(), test.TempDir(), test.TempDir()
	original := oracles.PrinterCase{
		Label:  first + "/case.ts:3:expression",
		Source: "'repo/keep.ts'",
		Want:   "typescript/keep.ts",
	}
	data, encodeError := json.Marshal([]oracles.PrinterCase{original})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(product+"/cases.json", data, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	report, encodeError := json.Marshal(
		map[string]any{"file_refusals": map[string]string{first + "/case.ts": first + "/case.ts: refused"}, "cases": 1},
	)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(product+"/coverage.json", report, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if tsPrinterRewriteMetadataError := oracles.TsPrinterRewriteMetadata(
		product,
		first,
		"",
		true,
	); tsPrinterRewriteMetadataError != nil {
		test.Fatal(tsPrinterRewriteMetadataError)
	}
	canonical, readError := os.ReadFile(product + "/cases.json")
	if readError != nil {
		test.Fatal(readError)
	}
	for _, name := range []string{"cases.json", "coverage.json"} {
		data, readError := os.ReadFile(product + "/" + name)
		if readError != nil {
			test.Fatal(readError)
		}
		if writeError := os.WriteFile(copy+"/"+name, data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if tsPrinterRewriteMetadataError := oracles.TsPrinterRewriteMetadata(
		copy,
		second,
		"",
		false,
	); tsPrinterRewriteMetadataError != nil {
		test.Fatal(tsPrinterRewriteMetadataError)
	}
	data, readError = os.ReadFile(copy + "/cases.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var relocated []oracles.PrinterCase
	if decodeError := json.Unmarshal(data, &relocated); decodeError != nil {
		test.Fatal(decodeError)
	}
	want := original
	want.Label = second + "/case.ts:3:expression"
	if len(relocated) != 1 || relocated[0] != want {
		test.Fatalf("relocation changed an oracle case: %+v", relocated)
	}
	unchanged, readError := os.ReadFile(product + "/cases.json")
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(unchanged, canonical) {
		test.Fatal("materialization changed shared product")
	}
	if tsPrinterRewriteMetadataError := oracles.TsPrinterRewriteMetadata(
		copy,
		second,
		"",
		true,
	); tsPrinterRewriteMetadataError != nil {
		test.Fatal(tsPrinterRewriteMetadataError)
	}
	roundtrip, readError := os.ReadFile(copy + "/cases.json")
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(roundtrip, canonical) {
		test.Fatal("metadata differs after relocating and canonicalizing")
	}
}
