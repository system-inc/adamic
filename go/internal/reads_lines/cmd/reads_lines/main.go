// Command reads_lines prints the tree's go/command/steward/policy/executors.txt as reads_lines.Generate makes it from
// the // Reads comments of the repository it runs in: the file's other lines, then the reads lines they make. With
// -write it writes that file in place, the one way its reads lines change, since go/internal/reads_lines's
// TestTheReadsLinesAreGenerated reds any other bytes:
//
//	go run ./go/internal/reads_lines/cmd/reads_lines -write
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/internal/apple_imports"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

func main() {
	write := flag.Bool("write", false, "write "+reads_lines.ExecutorsPath+" instead of printing it")
	flag.Parse()
	root, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "reads_lines:", workingDirectoryError)
		os.Exit(1)
	}
	generated, generateError := reads_lines.Generate(root, apple_imports.OnDisk(root).Files)
	if generateError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "reads_lines:", generateError)
		os.Exit(1)
	}
	if *write {
		if writeError := os.WriteFile(
			filepath.Join(root, filepath.FromSlash(reads_lines.ExecutorsPath)),
			generated,
			0o644,
		); writeError != nil {
			// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
			fmt.Fprintln(os.Stderr, "reads_lines: writing the lines:", writeError)
			os.Exit(1)
		}
		return
	}
	if _, printError := os.Stdout.Write(generated); printError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "reads_lines: printing the lines:", printError)
		os.Exit(1)
	}
}
