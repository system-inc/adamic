package oracle

import (
	"os"
	"path/filepath"
	"testing"
)

const jsonObjectArmTypes = `
type AdamicJsonRecoveryValue = string | number | boolean | null | AdamicJsonRecoveryValue[] | AdamicJsonRecoveryObject;
interface AdamicJsonRecoveryObject { [key: string]: AdamicJsonRecoveryValue | undefined; }
`

func jsonObjectArmFixture(test *testing.T, body string) string {
	test.Helper()
	path := filepath.Join(test.TempDir(), "main.ts")
	if writeError := os.WriteFile(path, []byte(jsonObjectArmTypes+body), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

func TestJSONObjectArmReadsKey(test *testing.T) {
	test.Parallel()
	path := jsonObjectArmFixture(test, `
function convertToJson(): AdamicJsonRecoveryValue | undefined {
    const object: AdamicJsonRecoveryObject = { answer: 42 };
    return object;
}
const object = convertToJson() as AdamicJsonRecoveryObject;
console.log(object["answer"] === 42 ? "42" : "wrong");
`)
	checkJSONObjectArmAgreement(test, path, "42\n")
}

func TestJSONObjectArmKeepsUndefined(test *testing.T) {
	test.Parallel()
	path := jsonObjectArmFixture(test, `
function convertToJson(): AdamicJsonRecoveryValue | undefined { return undefined; }
const object = convertToJson() as AdamicJsonRecoveryObject | undefined;
console.log(object === undefined ? "true" : "wrong");
`)
	checkJSONObjectArmAgreement(test, path, "true\n")
}

func checkJSONObjectArmAgreement(test *testing.T, path, stdout string) {
	test.Helper()
	node := onNode(test, path)
	if node.exitCode != 0 || string(node.stdout) != stdout || len(node.stderr) != 0 {
		test.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	native, _ := natively(test, program)
	for backend, result := range map[string]run{"native": native, "JavaScript": onJavaScriptBackend(test, program)} {
		if difference := disagreement(node, result); difference != "" {
			test.Errorf("%s: %s", backend, difference)
		}
	}
}

func TestJSONObjectArmRejectsArray(test *testing.T) {
	test.Parallel()
	checkJSONObjectArmLie(test, "const value: AdamicJsonRecoveryValue[] = []; return value;")
}

func TestJSONObjectArmRejectsNull(test *testing.T) {
	test.Parallel()
	checkJSONObjectArmLie(test, "return null;")
}

func TestJSONObjectArmRejectsString(test *testing.T) {
	test.Parallel()
	checkJSONObjectArmLie(test, `return "wrong";`)
}

func TestJSONObjectArmRejectsNumber(test *testing.T) {
	test.Parallel()
	checkJSONObjectArmLie(test, "return 42;")
}

// The witness observes whether the cast itself stops, without reading any record key.
func checkJSONObjectArmLie(test *testing.T, conversion string) {
	test.Helper()
	path := jsonObjectArmFixture(test, `
function convertToJson(): AdamicJsonRecoveryValue | undefined { `+conversion+` }
console.log("casting");
const object = convertToJson() as AdamicJsonRecoveryObject;
console.log("cast returned");
`)
	node := onNode(test, path)
	if node.exitCode != 0 || string(node.stdout) != "casting\ncast returned\n" || len(node.stderr) != 0 {
		test.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	native, _ := natively(test, program)
	const stderr = "adamic: panic: cast failed: this AdamicJsonRecoveryValue | undefined is not a AdamicJsonRecoveryObject\n"
	for backend, result := range map[string]run{"native": native, "JavaScript": onJavaScriptBackend(test, program)} {
		if result.exitCode != 70 || string(result.stdout) != "casting\n" || string(result.stderr) != stderr {
			test.Errorf("%s: exit %d stdout %q stderr %q", backend, result.exitCode, result.stdout, result.stderr)
		}
	}
}
