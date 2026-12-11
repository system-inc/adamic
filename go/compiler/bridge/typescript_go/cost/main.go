// Direct Go baseline for identical bridge fact work, not the findings oracle.
// It deliberately shares Inspect to isolate crossing and native string cost.
package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	bridge "github.com/system-inc/adamic/go/compiler/bridge/typescript_go/checker"
)

func main() {
	if runError := run(os.Args[1:]); runError != nil {
		// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
		fmt.Fprintln(os.Stderr, "cost:", runError)
		os.Exit(1)
	}
}

// run measures count queries of one question over the span of a file, writing the UTF-16 units of the answers to
// standard output and the load and query times to standard error.
func run(arguments []string) error {
	if len(arguments) != 7 {
		return errors.New("usage: cost config file start end kind question count")
	}
	first, parseFirstError := strconv.ParseUint(arguments[2], 10, 64)
	if parseFirstError != nil {
		return fmt.Errorf("reading start: %w", parseFirstError)
	}
	last, parseLastError := strconv.ParseUint(arguments[3], 10, 64)
	if parseLastError != nil {
		return fmt.Errorf("reading end: %w", parseLastError)
	}
	count, parseCountError := strconv.Atoi(arguments[6])
	if parseCountError != nil {
		return fmt.Errorf("invalid count: %w", parseCountError)
	}
	if count < 2 {
		return fmt.Errorf("invalid count: %d is fewer than 2", count)
	}
	started := time.Now()
	program, openError := bridge.Open(arguments[0], []string{arguments[1]})
	if openError != nil {
		return fmt.Errorf("opening %s: %w", arguments[0], openError)
	}
	load := time.Since(started)
	question := arguments[5]
	if strings.HasPrefix(question, "property-info:") {
		answer, inspectError := program.Inspect(arguments[1], first, last, arguments[4], "raw-shape")
		if inspectError != nil {
			return fmt.Errorf("inspecting the raw shape: %w", inspectError)
		}
		// The first six fields (header, flags, count, first root) are ASCII.
		var root string
		for field := 0; field < 6; field++ {
			newline := strings.IndexByte(answer, '\n')
			length, parseError := strconv.Atoi(answer[:newline])
			if parseError != nil {
				return fmt.Errorf("reading the raw shape's field %d: %w", field, parseError)
			}
			root = answer[newline+1 : newline+1+length]
			answer = answer[newline+1+length:]
		}
		question = "property-info\n" + root + "\n" + strings.TrimPrefix(question, "property-info:")
	}
	var total time.Duration
	var initial time.Duration
	units := 0
	for index := 0; index < count; index++ {
		before := time.Now()
		answer, inspectError := program.Inspect(arguments[1], first, last, arguments[4], question)
		if inspectError != nil {
			return fmt.Errorf("inspecting query %d: %w", index, inspectError)
		}
		units += len(utf16.Encode([]rune(answer)))
		elapsed := time.Since(before)
		total += elapsed
		if index == 0 {
			initial = elapsed
		}
	}
	if _, printError := fmt.Println(units); printError != nil {
		return fmt.Errorf("writing the units: %w", printError)
	}
	if _, printError := fmt.Fprintf(
		os.Stderr,
		"factcost: load_ns=%d query_ns=%d queries=%d first_query_ns=%d\n",
		load.Nanoseconds(),
		total.Nanoseconds(),
		count,
		initial.Nanoseconds(),
	); printError != nil {
		return fmt.Errorf("writing the timings: %w", printError)
	}
	return nil
}
