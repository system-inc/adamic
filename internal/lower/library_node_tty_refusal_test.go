package lower

import (
	"errors"
	"strings"
	"testing"
)

func TestNodeProcessTTYRefusals(t *testing.T) {
	t.Parallel()
	for _, one := range []struct{ expression, reason string }{
		{"process.stderr.columns ?? -1", "node:tty.WriteStream.columns on another stream (fix: read process.stdout.columns)"},
		// stdout's isTTY is main's binding (library_node_stdout_istty_test.go); stderr's stays refused there.
		{"process.stderr.isTTY ?? false", "node:process.Process.stderr.isTTY is not bound (fix: read process.stdout.isTTY)"},
	} {
		// A .a imports no node: module, so each program here is a .ts.
		for _, expression := range []string{one.expression, strings.Split(one.expression, " ?? ")[0]} {
			t.Run(expression, func(t *testing.T) {
				_, err := lowerSourceAs(t, "import 'node:process'; console.log("+expression+");", ".ts")
				var refused *NotYet
				if !errors.As(err, &refused) || refused.What != one.reason {
					t.Fatalf("want exact guarded TTY refusal %q, got %v", one.reason, err)
				}
			})
		}
	}

}
