// Probe records the real checker gate and only lowers accepted programs.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
)

func main() {
	if runError := run(os.Args[1:]); runError != nil {
		// Ignored: exit 2, the status a failed probe has always had and measure.py records, already reports the
		// failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "probe:", runError)
		os.Exit(2)
	}
}

// run records the checker gate's outcome for the entry at arguments[0], lowering it only when it's accepted, into the
// JSON file at arguments[1].
func run(arguments []string) error {
	if len(arguments) != 2 {
		return errors.New("usage: probe entry output.json")
	}
	result := map[string]any{"entry": arguments[0]}
	program, gateError := load.Load([]string{arguments[0]})
	if gateError == nil {
		_, gateError = lower.Lower(context.Background(), program)
		result["outcome"] = "accepted"
	}
	if gateError != nil {
		var checked *load.CheckError
		var refused *lower.Refused
		var notYet *lower.NotYet
		switch {
		case errors.As(gateError, &checked):
			result["outcome"] = "Checker"
			result["diagnostics"] = checked.Diagnostics
		case errors.As(gateError, &refused):
			result["outcome"] = "Refused"
			result["where"] = refused.Where
			result["what"] = refused.What
		case errors.As(gateError, &notYet):
			result["outcome"] = "NotYet"
			result["where"] = notYet.Where
			result["what"] = notYet.What
		default:
			result["outcome"] = "error"
			result["what"] = gateError.Error()
		}
	}
	data, encodeError := json.MarshalIndent(result, "", "  ")
	if encodeError != nil {
		return encodeError
	}
	return os.WriteFile(arguments[1], append(data, '\n'), 0o644)
}
