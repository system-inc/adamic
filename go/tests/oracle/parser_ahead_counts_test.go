package oracle

import "testing"

func init() {
	// Reads: go/tests/typescript/parser/factories/*.a
	// Reads: go/tests/typescript/parser/node-array/*.a
	// Reads: go/tests/typescript/parser/rulings/*.a
	for _, path := range []string{
		"go/tests/typescript/parser/factories/already-complete.a",
		"go/tests/typescript/parser/factories/complete.a",
		"go/tests/typescript/parser/factories/escaped.a",
		"go/tests/typescript/parser/rulings/factory-unset.a",
		"go/tests/typescript/parser/rulings/factory-use.a",
		"go/tests/typescript/parser/rulings/own-key-order.a",
		"go/tests/typescript/parser/rulings/node-array-keys.a",
		"go/tests/typescript/parser/rulings/node-array-json.a",
		"go/tests/typescript/parser/rulings/node-array-length.a",
		"go/tests/typescript/parser/rulings/node-array-unset.a",
		"go/tests/typescript/parser/rulings/node-array-records.a",
		"go/tests/typescript/parser/node-array/fields.a",
		"go/tests/typescript/parser/rulings/null-placeholder-pending.a",
	} {
		additionalFixtureCounts = append(additionalFixtureCounts, countCase{
			path,
			func(test *testing.T) (string, func() string) { return counted(test, path, false, nil, false, false) },
		})
	}
}

// Each leaf measures one parser fixture; only TestCountsAreRecorded writes the ledger.
func assertParserAheadCount(test *testing.T, path string) {
	test.Helper()
	_, measure := counted(test, path, false, nil, false, false)
	row := measure()
	recorded, readCountRowError := readCountRow(countsDirectory, "runtime", path)
	if readCountRowError != nil {
		test.Fatalf("missing counts %s: %v", row, readCountRowError)
	}
	if recorded != row {
		test.Fatalf("recorded %s, measured %s", recorded, row)
	}
}

func TestParserAheadCountsFactoriesAlreadyComplete(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/factories/already-complete.a")
}

func TestParserAheadCountsFactoriesComplete(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/factories/complete.a")
}

func TestParserAheadCountsFactoriesEscaped(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/factories/escaped.a")
}

func TestParserAheadCountsRulingsFactoryUnset(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/rulings/factory-unset.a")
}

func TestParserAheadCountsRulingsFactoryUse(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/rulings/factory-use.a")
}

func TestParserAheadCountsRulingsOwnKeyOrder(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/rulings/own-key-order.a")
}

func TestParserAheadCountsRulingsNodeArrayKeys(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/rulings/node-array-keys.a")
}

func TestParserAheadCountsRulingsNodeArrayJson(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/rulings/node-array-json.a")
}

func TestParserAheadCountsRulingsNodeArrayLength(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/rulings/node-array-length.a")
}

func TestParserAheadCountsRulingsNodeArrayUnset(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/rulings/node-array-unset.a")
}

func TestParserAheadCountsRulingsNodeArrayRecords(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/rulings/node-array-records.a")
}

func TestParserAheadCountsRulingsNullPlaceholderPending(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/rulings/null-placeholder-pending.a")
}

func TestParserAheadCountsNodeArrayFields(test *testing.T) {
	test.Parallel()
	assertParserAheadCount(test, "go/tests/typescript/parser/node-array/fields.a")
}
