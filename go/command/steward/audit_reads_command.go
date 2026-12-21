package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

// auditReadsCommand holds a traced fill's real reads to the unit keys of the tree it ran (#bq4y1pd): it reads the
// trace, Loom's BPF tracer's in strace's format, keys the checkout, which is the commit the fill ran, and prints each
// tracked file a unit's test process read that its key doesn't hold, then a count line. It exits 1 with a finding, 0
// with none and no doubt, and refusedExitCode on a trace or a tree it can't read, or a trace whose doubts (a loss the
// tracer said, a thread it never placed, a line or a path it can't read) leave it unable to say the keys hold every
// read. --lost names the tracer's lost file beside the trace (ReadLost): any reason in it is a loss, and a trace that
// lost anything clears no unit.
const auditReadsCommand = "audit-reads"

// auditReadsUsage is the command line audit-reads takes.
const auditReadsUsage = "audit-reads <trace> [--commit <sha>] [--lost <file>]"

// auditReadsFindingExitCode is audit-reads' exit with a finding: the keys leave out a read.
const auditReadsFindingExitCode = 1

var (
	tracePositional = steward.Positional{
		Name: "trace",
		Help: "the traced fill's trace, in strace's format",
	}
	auditReadsFlags = []steward.Flag{
		{
			Name:       "commit",
			TakesValue: true,
			Help:       "the commit the fill ran, which the checkout must be at; the checkout's HEAD when not given",
		},
		{
			Name:       "lost",
			TakesValue: true,
			Help:       "the tracer's lost file beside the trace, one reason a line; none there is nothing lost",
		},
	}
)

// runAuditReads is the audit-reads command: the trace read (audit_reads.ReadTrace), the checkout keyed through tools,
// the reads held to the keys (audit_reads.Audit) and the report said (writeAuditReads).
func runAuditReads(arguments []string, environment steward.Environment, tools projectCommandTools) int {
	refuse := func(problem string) int {
		// Ignored: the exit code already reports the refusal, and standard error is the only place left to say why.
		fmt.Fprintf(environment.StandardError, "steward %s: refused: %s\n", auditReadsCommand, problem)
		return refusedExitCode
	}
	flags := flag.NewFlagSet(auditReadsCommand, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	commit := flags.String("commit", "", "the commit the fill ran")
	lost := flags.String("lost", "", "the tracer's lost file")
	if parseError := flags.Parse(arguments); parseError != nil {
		return refuse(fmt.Sprintf("%v; it takes %s", parseError, auditReadsUsage))
	}
	if flags.NArg() != 1 {
		return refuse(fmt.Sprintf("it takes %s, and was given %s", auditReadsUsage, strings.Join(arguments, " ")))
	}
	file, openError := os.Open(flags.Arg(0))
	if openError != nil {
		return refuse("the trace can't be read: " + openError.Error())
	}
	trace, traceError := audit_reads.ReadTrace(file)
	// Ignored: the file was only read, and ReadTrace already said whether it read it whole.
	file.Close()
	if traceError != nil {
		return refuse("the trace can't be read: " + traceError.Error())
	}
	if *lost != "" {
		losses, lostError := readLostFile(*lost)
		if lostError != nil {
			return refuse("the tracer's lost file can't be read, so what the trace lost can't be said: " +
				lostError.Error())
		}
		trace.Losses = append(trace.Losses, losses...)
	}
	keys, keysError := tools.auditKeys(environment.WorkingDirectory, *commit)
	if keysError != nil {
		return refuse("the tree can't be keyed: " + keysError.Error())
	}
	report, auditError := audit_reads.Audit(trace, keys)
	if auditError != nil {
		return refuse(auditError.Error())
	}
	for _, doubt := range report.Doubts {
		// Ignored: standard error is where a doubt is said, and the exit code says whether any stands.
		fmt.Fprintf(environment.StandardError, "steward %s: doubt: %s\n", auditReadsCommand, doubt)
	}
	// The census of lookups outside a key is said and decides nothing, as adamic-loom's under-keys census refuses no
	// change (#v5qe2nm): a lookup's gap is a reads line's to close once it's read.
	for _, underKey := range report.UnderKeys {
		// Ignored: standard error is where the census is said, and it decides no exit.
		fmt.Fprintf(environment.StandardError, "steward %s: under-key: %s\t%s\t%s\n", auditReadsCommand,
			underKey.Unit, underKey.File, underKey.Process)
	}
	if writeError := writeAuditReads(environment.StandardOutput, report); writeError != nil {
		return refuse("the report can't be written: " + writeError.Error())
	}
	switch {
	case len(report.Findings) > 0:
		return auditReadsFindingExitCode
	case len(report.Doubts) > 0:
		return refuse(fmt.Sprintf(
			"%d doubts stand, so the trace can't say every unit's key holds every tracked file its tests read",
			len(report.Doubts),
		))
	}
	return 0
}

// readLostFile is the losses of the lost file at path (audit_reads.ReadLost), none when no file is there, since the
// tracer writes none for a trace that lost nothing.
func readLostFile(path string) ([]string, error) {
	file, openError := os.Open(path)
	if errors.Is(openError, fs.ErrNotExist) {
		return nil, nil
	}
	if openError != nil {
		return nil, openError
	}
	losses, lostError := audit_reads.ReadLost(file)
	// Ignored: the file was only read, and ReadLost already said whether it read it whole.
	file.Close()
	return losses, lostError
}

// writeAuditReads writes each finding as `unit<TAB>file<TAB>process<TAB>why`, in the report's order, then the count
// line: the findings and the units they fall in, the lookups outside a key, the reads of the tree the keys held over
// how many runs, and the reads counted apart, by place.
func writeAuditReads(output io.Writer, report audit_reads.Report) error {
	var text strings.Builder
	units := map[string]bool{}
	for _, finding := range report.Findings {
		units[finding.Unit] = true
		fmt.Fprintf(&text, "%s\t%s\t%s\t%s\n", finding.Unit, finding.File, finding.Process, finding.Why)
	}
	apart := []string{}
	for _, place := range audit_reads.Places {
		apart = append(apart, fmt.Sprintf("%s %d", place, report.Apart[place]))
	}
	fmt.Fprintf(
		&text,
		"audit-reads: reads outside a key %d, units with one %d, lookups outside a key %d, tree reads held %d, "+
			"test runs %d; apart: %s; doubts %d\n",
		len(report.Findings),
		len(units),
		len(report.UnderKeys),
		report.Held,
		report.Runs,
		strings.Join(apart, ", "),
		len(report.Doubts),
	)
	_, writeError := io.WriteString(output, text.String())
	return writeError
}
