// lint-shards runs the stage 1 lint driver over a manifest in N processes and prints what one process
// would (stage1/cohere/lint/shards). N defaults to the machine's cores.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/system-inc/adamic/stage1/cohere/lint/shards"
)

func main() {
	count := flag.Int("n", runtime.GOMAXPROCS(0), "number of shard processes")
	countOnly := flag.Bool("count", false, "print the total findings count only")
	flag.Usage = func() {
		// Ignored: a usage line that can't be written leaves nowhere to say so, and the exit status 2 that follows
		// already says the command line was wrong.
		fmt.Fprintln(os.Stderr, "usage: lint-shards [-n N] [-count] <native lint binary> <manifest>")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}
	output, runError := shards.Run(flag.Arg(0), flag.Arg(1), *count, *countOnly)
	if runError != nil {
		fail(runError)
	}
	if _, writeError := os.Stdout.Write(output); writeError != nil {
		fail(writeError)
	}
}

func fail(sourceError error) {
	// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
	fmt.Fprintln(os.Stderr, sourceError)
	os.Exit(1)
}
