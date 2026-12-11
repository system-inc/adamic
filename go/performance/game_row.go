package main

import "time"

// A gameRow is one program and its runners, Adamic, Node, then each entry in programs.json's order,
// with Node's output, which every other runner's is checked against.
type gameRow struct {
	benchmark gameProgram
	runners   []*gameRunner
	answer    string
}

// attach gives a row's runners its input file: as the first argument to Adamic and Node, as the
// holdout ports read it, and on standard input to Go and Rust, whose argument is already 0, as the
// game runs them.
func (row *gameRow) attach(input string) {
	for _, runner := range row.runners {
		switch runner.language {
		case adamicLanguage, nodeLanguage:
			runner.command = append(runner.command, input)
		default:
			runner.input = input
		}
	}
}

// check runs Node once for the row's answer and every other runner once against it, untimed, before
// any sample. A runner whose output isn't Node's byte for byte is a gap, and with no answer from Node
// every runner is, since none can be checked.
func (row *gameRow) check(timeout time.Duration) {
	node := row.runners[gameNode]
	if node.failure == "" {
		printProgress("bench: checking %s's outputs against Node's\n", row.benchmark.Name)
		reference := runFrom(node.command, node.input, timeout, node.environment...)
		if reference.failure != "" {
			node.failure = "checking its output, it " + reference.failure
		}
		row.answer = reference.stdout
	}
	if node.failure != "" {
		for index, runner := range row.runners {
			if index != gameNode && runner.failure == "" {
				runner.failure = "Node has no answer to check it against: " + node.failure
			}
		}
		return
	}
	for index, runner := range row.runners {
		if index == gameNode || runner.failure != "" {
			continue
		}
		result := runFrom(runner.command, runner.input, timeout, runner.environment...)
		switch {
		case result.failure != "":
			runner.failure = "checking its output, it " + result.failure
		case result.stdout != row.answer:
			runner.failure = "its output isn't Node's: " + outputDifference(result.stdout, row.answer)
		}
	}
}

// ready is the row's runners that still have no failure.
func (row *gameRow) ready() []*gameRunner {
	ready := []*gameRunner{}
	for _, runner := range row.runners {
		if runner.failure == "" {
			ready = append(ready, runner)
		}
	}
	return ready
}
