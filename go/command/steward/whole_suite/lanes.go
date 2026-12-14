package whole_suite

import (
	"fmt"
	"strings"

	"github.com/system-inc/steward-go/source/steward"
)

// wasiSysrootVariable names the WebAssembly System Interface (WASI) sysroot the image's environment.sh exports, which
// the WASI lanes' tests build wasm32-wasi programs against.
const wasiSysrootVariable = "WASI_SYSROOT"

// setupScript is the tree's setup script, which pins each lane tool: the WASI SDK's release (wasiVersion), wasmtime's
// (wasmtimeVersion) and Node's (nodeVersion).
const setupScript = "go/setup/setup.sh"

// lanesScript reads, in the image, the tools the suite's lanes run with, handed the tree and the block as $1 and $2: a
// line for each, `<name>=<what it found>`, empty for a tool it didn't find, then `pin <name>=<value>` for each pin of
// the tree's setupScript, then the image's gate inputs (gateInputsScript). sysroot is `WASI_SYSROOT`, sysrootDirectory
// says it is a directory, sdk is the first line of the SDK's `VERSION` file two folders above the sysroot, and wasmtime
// and node are what each says of its version.
var lanesScript = fmt.Sprintf(`cd -P "$1" || exit %[1]d
. "$2/%[2]s" || exit %[1]d
echo "sysroot=${%[3]s-}"
if [ -n "${%[3]s-}" ] && [ -d "$%[3]s" ]; then
	echo "sysrootDirectory=yes"
	echo "sdk=$(head -n 1 "$%[3]s/../../VERSION" 2> /dev/null)"
fi
echo "wasmtime=$(wasmtime --version 2> /dev/null | head -n 1)"
echo "node=$(node --version 2> /dev/null | head -n 1)"
if [ -f %[4]s ]; then
	sed -n 's/^[[:space:]]*\(wasiVersion\|wasmtimeVersion\|nodeVersion\)=\([^[:space:]]*\).*/pin \1=\2/p' %[4]s
fi
`, environmentExit, environmentScript, wasiSysrootVariable, setupScript) + gateInputsScript

// readLanes is the lanes probe: the tools the suite's WASI and wasmtime lanes need, read in the image over tree
// (lanesScript), each missing or not at its pin in the tree's setupScript a gap naming its fix. The WASI SDK is held
// to its sysroot and its release, wasmtime and Node to their versions; a pin the tree's setup script doesn't say holds
// nothing to it. The same run reads the image's gate inputs, each it lacks a gap too (gateInputGaps). What each is is
// said on the step's output.
func readLanes(stepContext *steward.Context, tree string, block string) []string {
	ran, runError := stepContext.RunTool(steward.Tool{
		Name:      "bash",
		Arguments: []string{"-c", lanesScript, "adamic-box-lanes", tree, block},
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return nil
		}
		return []string{fmt.Sprintf("bash couldn't read the lanes' tools on this box: %v", runError)}
	}
	if ran.ExitCode != 0 {
		return []string{fmt.Sprintf("the image couldn't be read for the lanes' tools, exit %d: %s", ran.ExitCode,
			lastLine(ran.Lines()))}
	}
	found := map[string]string{}
	pins := map[string]string{}
	for _, line := range ran.Lines() {
		if strings.HasPrefix(line, "input ") || strings.HasPrefix(line, "inputDirectory ") {
			continue
		}
		if pinned, isPin := strings.CutPrefix(line, "pin "); isPin {
			name, value, _ := strings.Cut(pinned, "=")
			pins[name] = value
			continue
		}
		if name, value, isFact := strings.Cut(line, "="); isFact {
			found[name] = strings.TrimSpace(value)
		}
	}
	gaps := []string{}
	switch {
	case found["sysroot"] == "":
		gaps = append(gaps, fmt.Sprintf("the image's %s sets no %s, so the WASI lanes' tests can't build for "+
			"wasm32-wasi: lay the WASI SDK in the image, as %s --wasi-sdk does", environmentScript,
			wasiSysrootVariable, setupScript))
	case found["sysrootDirectory"] != "yes":
		gaps = append(gaps, fmt.Sprintf("the image's %s, %s, is no directory: lay the WASI SDK there, as %s "+
			"--wasi-sdk does", wasiSysrootVariable, found["sysroot"], setupScript))
	case pins["wasiVersion"] != "" && found["sdk"] != pins["wasiVersion"] &&
		!strings.HasPrefix(found["sdk"], pins["wasiVersion"]+"."):
		gaps = append(gaps, fmt.Sprintf("the image's WASI SDK is %q, not the %s the tree's %s pins: lay that "+
			"release in the image", found["sdk"], pins["wasiVersion"], setupScript))
	}
	switch {
	case found["wasmtime"] == "":
		gaps = append(gaps, fmt.Sprintf("the image holds no wasmtime on its PATH, so the wasmtime oracle's tests "+
			"can't run: lay it in the image, as %s --wasmtime does", setupScript))
	case pins["wasmtimeVersion"] != "" &&
		!strings.HasPrefix(found["wasmtime"], "wasmtime "+pins["wasmtimeVersion"]+" "):
		gaps = append(gaps, fmt.Sprintf("the image's wasmtime says %q, not the %s the tree's %s pins: lay that "+
			"release in the image", found["wasmtime"], pins["wasmtimeVersion"], setupScript))
	}
	switch {
	case found["node"] == "":
		gaps = append(gaps, "the image holds no node on its PATH, and the WASI lanes' tests run their programs "+
			"under Node: lay it in the image")
	case pins["nodeVersion"] != "" && found["node"] != pins["nodeVersion"]:
		gaps = append(gaps, fmt.Sprintf("the image's node is %s, not the %s the tree's %s pins: lay that "+
			"release in the image", found["node"], pins["nodeVersion"], setupScript))
	}
	boxSaid(stepContext, "lanes: WASI SDK %q at %s, %q, node %q, against the tree's pins %v", found["sdk"],
		found["sysroot"], found["wasmtime"], found["node"], pins)
	return append(gaps, gateInputGaps(stepContext, ran.Lines())...)
}
