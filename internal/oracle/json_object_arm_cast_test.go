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

func jsonObjectArmFixture(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "main.ts")
	if err := os.WriteFile(path, []byte(jsonObjectArmTypes+body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestJSONObjectArmReadsKey(t *testing.T) {
	t.Parallel()
	path := jsonObjectArmFixture(t, `
function convertToJson(): AdamicJsonRecoveryValue | undefined {
    const object: AdamicJsonRecoveryObject = { answer: 42 };
    return object;
}
const object = convertToJson() as AdamicJsonRecoveryObject;
console.log(object["answer"] === 42 ? "42" : "wrong");
`)
	checkJSONObjectArmAgreement(t, path, "42\n")
}

func TestJSONObjectArmKeepsUndefined(t *testing.T) {
	t.Parallel()
	path := jsonObjectArmFixture(t, `
function convertToJson(): AdamicJsonRecoveryValue | undefined { return undefined; }
const object = convertToJson() as AdamicJsonRecoveryObject | undefined;
console.log(object === undefined ? "true" : "wrong");
`)
	checkJSONObjectArmAgreement(t, path, "true\n")
}

func checkJSONObjectArmAgreement(t *testing.T, path, stdout string) {
	t.Helper()
	node := onNode(t, path)
	if node.exitCode != 0 || string(node.stdout) != stdout || len(node.stderr) != 0 {
		t.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	native, _ := natively(t, program)
	for backend, result := range map[string]run{"native": native, "JavaScript": onJavaScriptBackend(t, program)} {
		if difference := disagreement(node, result); difference != "" {
			t.Errorf("%s: %s", backend, difference)
		}
	}
}

func TestJSONObjectArmRejectsArray(t *testing.T) {
	t.Parallel()
	checkJSONObjectArmLie(t, "const value: AdamicJsonRecoveryValue[] = []; return value;")
}

func TestJSONObjectArmRejectsNull(t *testing.T) {
	t.Parallel()
	checkJSONObjectArmLie(t, "return null;")
}

func TestJSONObjectArmRejectsString(t *testing.T) {
	t.Parallel()
	checkJSONObjectArmLie(t, `return "wrong";`)
}

func TestJSONObjectArmRejectsNumber(t *testing.T) {
	t.Parallel()
	checkJSONObjectArmLie(t, "return 42;")
}

// The witness observes whether the cast itself stops, without reading any record key.
func checkJSONObjectArmLie(t *testing.T, conversion string) {
	t.Helper()
	path := jsonObjectArmFixture(t, `
function convertToJson(): AdamicJsonRecoveryValue | undefined { `+conversion+` }
console.log("casting");
const object = convertToJson() as AdamicJsonRecoveryObject;
console.log("cast returned");
`)
	node := onNode(t, path)
	if node.exitCode != 0 || string(node.stdout) != "casting\ncast returned\n" || len(node.stderr) != 0 {
		t.Fatalf("Node: exit %d stdout %q stderr %q", node.exitCode, node.stdout, node.stderr)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	native, _ := natively(t, program)
	const stderr = "adamic: panic: cast failed: this AdamicJsonRecoveryValue | undefined is not a AdamicJsonRecoveryObject\n"
	for backend, result := range map[string]run{"native": native, "JavaScript": onJavaScriptBackend(t, program)} {
		if result.exitCode != 70 || string(result.stdout) != "casting\n" || string(result.stderr) != stderr {
			t.Errorf("%s: exit %d stdout %q stderr %q", backend, result.exitCode, result.stdout, result.stderr)
		}
	}
}
