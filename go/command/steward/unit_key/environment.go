package unit_key

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// switches is the closed set of ADAMIC_ switches a unit's key holds by value. Any other ADAMIC_ switch is refused until
// it joins the set: a switch the key can't see could change a verdict. ADAMIC_GATE_CHANGED names a file the gate writes
// per run, so the key holds the hash of its contents and never the path.
var switches = map[string]bool{
	"ADAMIC_GATE_UNCACHED": true,
	"ADAMIC_TEST_WASI":     true,
	"ADAMIC_ORACLE_WASI":   true,
	"ADAMIC_GATE_COHERE":   true,
	"ADAMIC_GATE_SAMPLE":   true,
	"ADAMIC_GATE_CHANGED":  true,
}

// changedSwitch is the switch whose value is a file's path and whose key value is the hash of the file's contents.
const changedSwitch = "ADAMIC_GATE_CHANGED"

// Environment is the environment part of a unit's key: the unit's ADAMIC_ switches by value, the changed-paths file's
// switch by the hash of the file's contents, which readFile reads. Variables that don't start with ADAMIC_ are not the
// gate's and are left out. A switch outside the closed set, or a changed-paths file that can't be read, is an error.
func Environment(environment map[string]string, readFile func(path string) ([]byte, error)) (map[string]string, error) {
	held := map[string]string{}
	for name, value := range environment {
		if !strings.HasPrefix(name, "ADAMIC_") {
			continue
		}
		if !switches[name] {
			return nil, fmt.Errorf(
				"the switch %s isn't in the unit key's closed environment set; "+
					"add it to switches before a unit sets it",
				name,
			)
		}
		if name == changedSwitch {
			content, readError := readFile(value)
			if readError != nil {
				return nil, fmt.Errorf("%s names %s, which can't be read: %w", name, value, readError)
			}
			sum := sha256.Sum256(content)
			value = hex.EncodeToString(sum[:])
		}
		held[name] = value
	}
	return held, nil
}
