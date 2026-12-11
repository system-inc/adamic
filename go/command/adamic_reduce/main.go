// adamic-reduce makes a failing program as small as it can while it still fails the same way, by
// fuzz's shrinker over TypeScript's own parse of it: whole declarations, statements, class members,
// arguments and elements go, compound statements give way to what they hold, and expressions give
// way to simpler ones of the same type, until nothing more goes. A candidate is kept only when it
// checks as the original did, comes to the same verdict, and fails with the same signature.
//
//	adamic-reduce program.a                           reduce the program's first failure
//	adamic-reduce -signature crash:'a store' -o small.a program.a
//	adamic-reduce -root ../other program.ts           against another checkout's compiler
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/internal/fuzz"
)

func main() {
	os.Exit(run())
}

func run() int {
	root := flag.String(
		"root",
		".",
		"the checkout whose compiler the program fails: its adamic command, runtime and go/tests/oracle/node/node.mjs",
	)
	written := flag.String("signature", "", "what to keep, as <kind>:<text>, kind one of "+
		strings.Join(fuzz.SignatureKinds, ", ")+
		" (default: the program's first failure)")
	output := flag.String("o", "", "where the reduced program is written (default: stdout)")
	parallel := flag.Int("parallel", runtime.GOMAXPROCS(0), "how many candidates at once")
	budget := flag.Int("budget", 5000, "the most candidates tried")
	work := flag.String("work", filepath.Join(os.TempDir(), "adamic-reduce"), "where candidates are built and run")
	flag.Usage = func() {
		// Ignored: the usage is printed only on the way to exit 2, which already reports the usage error.
		fmt.Fprintln(
			os.Stderr,
			"usage: adamic-reduce [-signature <kind>:<text>] [-o out.a] [-root <checkout>] <program.a|.ts>",
		)
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 || (!strings.HasSuffix(flag.Arg(0), ".a") && !strings.HasSuffix(flag.Arg(0), ".ts")) {
		flag.Usage()
		return 2
	}
	path := flag.Arg(0)
	source, readError := os.ReadFile(path)
	if readError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, readError)
		return 1
	}
	started := time.Now()
	checkout, prepareError := fuzz.Prepare(*root, filepath.Join(*work, "checkout"))
	if prepareError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, prepareError)
		return 1
	}
	name := "program" + filepath.Ext(path)

	original := checkout.Observe(string(source), name, filepath.Join(*work, "original"), "")
	var signature fuzz.Signature
	if *written == "" {
		var deriveError error
		signature, deriveError = fuzz.Derive(original)
		if deriveError != nil {
			// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
			fmt.Fprintf(os.Stderr, "adamic-reduce: %s: %s\n", path, deriveError)
			return 1
		}
		// Ignored: the signature line is a note to whoever watches; the reduction and the program it writes don't
		// depend on it landing.
		fmt.Fprintf(os.Stderr, "adamic-reduce: signature %s\n", signature)
	} else {
		var parseSignatureError error
		signature, parseSignatureError = fuzz.ParseSignature(*written)
		if parseSignatureError != nil {
			// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
			fmt.Fprintln(os.Stderr, "adamic-reduce:", parseSignatureError)
			return 2
		}
		if !original.Has(signature) {
			// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
			fmt.Fprintf(
				os.Stderr,
				"adamic-reduce: %s doesn't fail with %s: %s %v\n",
				path,
				signature,
				original.Verdict,
				original.Lines,
			)
			return 1
		}
	}
	// A refusal or a crash needs only the compiler; anything else runs three ways.
	observe := func(candidate string, slot int) fuzz.Observation {
		return checkout.Observe(
			candidate,
			name,
			filepath.Join(*work, "candidates", fmt.Sprintf("slot%d", slot)),
			signature.Kind,
		)
	}
	reduced := fuzz.Reduce(path, string(source), signature, original, observe, *parallel, *budget)

	if *output == "" {
		if _, printError := fmt.Print(reduced.Source); printError != nil {
			// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "adamic-reduce: writing the reduced program:", printError)
			return 1
		}
	} else if writeError := os.WriteFile(*output, []byte(reduced.Source), 0o644); writeError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, writeError)
		return 1
	}
	// Ignored: the reduced program is already written, so a summary that stderr refuses changes nothing the run made.
	fmt.Fprintf(
		os.Stderr,
		"adamic-reduce: %d lines, %d bytes to %d lines, %d bytes; %d candidates in %s\n",
		lines(string(source)),
		len(source),
		lines(reduced.Source),
		len(reduced.Source),
		reduced.Tried,
		time.Since(started).Round(100*time.Millisecond),
	)
	return 0
}

func lines(text string) int {
	count := strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		count++
	}
	return count
}
