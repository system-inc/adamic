package tsprinter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/tsprinter/oracles"
)

// ADAMIC_TEST_SHARD=i/n runs the shards whose number modulo n is i;
// unset runs all shards. The mixed live repository/pinned TypeScript corpus uses
// a fixed 16 shards and SHA-256(relative path, file/mode-local index) modulo 16.
// Build products are prepared once and shared by leaves. statementReadyShared
// calls this once per process, after the partition and the ADAMIC_TS_PRETTIER skip.
func statementPrepareCommon(test *testing.T, shards *oracles.StatementGateShards) statementSharedProducts {
	test.Helper()
	setup := time.Now()
	cpu := oracles.StatementCpu()
	test.Cleanup(func() { test.Logf("shared setup CPU including builds: %.3fs", oracles.StatementCpu()-cpu) })
	library := os.Getenv("ADAMIC_TS_PRETTIER")
	port, absolutePathError := filepath.Abs("statementsMain.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	loweredDirectory := printerGateLowered(test, "statements")
	binary, release := printerGateNative(test, "statements", true)+
		"/port", printerGateNative(test, "statements", false)+"/port"
	if keep := os.Getenv("ADAMIC_TS_STATEMENT_ARTIFACTS"); keep != "" {
		if createDirectoryError := os.MkdirAll(keep, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		for name, source := range map[string]string{
			"port.c": filepath.Join(loweredDirectory, "port.c"),
			"port":   release,
		} {
			data, readError := os.ReadFile(source)
			if readError != nil {
				test.Fatal(readError)
			}
			mode := os.FileMode(0o644)
			if name == "port" {
				mode = 0o755
			}
			if writeError := os.WriteFile(filepath.Join(keep, name), data, mode); writeError != nil {
				test.Fatal(writeError)
			}
		}
	}
	libraryHash := oracles.StatementLibraryHashOnce(test)
	elapsed := time.Since(setup).Seconds()
	test.Logf(
		"shared setup: %.3fs, %d cases in %d shards",
		elapsed,
		strings.Count(shards.Want, "\n"),
		len(shards.Shards),
	)
	return statementSharedProducts{
		Cases:            shards.Cases,
		Want:             shards.Want,
		Specs:            shards.Specs,
		Port:             port,
		LoweredDirectory: loweredDirectory,
		Binary:           binary,
		Release:          release,
		Library:          library,
		LibraryHash:      libraryHash,
		Elapsed:          elapsed,
		Shards:           shards,
	}
}

func statementAgainstGoAndPrettierShard(test *testing.T, shardNumber int) {
	test.Helper()
	if !statementShardSelection(test)(shardNumber) {
		return
	}
	products := statementReadyShared(test)
	setup := time.Now()
	cpu := oracles.StatementCpu()
	test.Cleanup(func() { test.Logf("shard CPU: %.3fs", oracles.StatementCpu()-cpu) })
	// The partition is the process's; only this shard's own files are written here.
	shard := products.Shards.Shard(test, shardNumber)
	port := products.Port
	binary, release, library := products.Binary, products.Release, products.Library
	loweredDirectory := products.LoweredDirectory

	gapInput := ">const x:number=1;\n>const {x}=value;\n>export const x=1;\n>if(x)f();\n>#!/usr/bin/env node\\nf();\n"
	gapWant := "notyet\tvariable-types\nnotyet\tvariable-pattern\nnotyet\tvariable-modifiers\nnotyet\tIfStatement\nnotyet\tcomment-attachment\n"
	gapPath := filepath.Join(test.TempDir(), "statement-gaps.txt")
	if writeError := os.WriteFile(gapPath, []byte(gapInput), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	backend := filepath.Join(loweredDirectory, "program.mjs")
	libraryHash := products.LibraryHash
	var oracleAnswers [2][]byte
	for side := 0; side < 2; side++ {
		directory := oracles.StatementLibraryOracle(test, shardNumber, side, shard, libraryHash, library)
		answers, readError := os.ReadFile(filepath.Join(directory, "answers.txt"))
		if readError != nil {
			test.Fatal(readError)
		}
		oracleAnswers[side] = answers
	}
	test.Logf(
		"shard-local input preparation: %.3fs; union: %d cases in %d shards",
		time.Since(setup).Seconds(),
		strings.Count(products.Want, "\n"),
		len(products.Shards.Shards),
	)
	caseStart := time.Now()
	caseContext, cancelCases := context.WithTimeout(context.Background(), 60*time.Second)
	oracles.StatementCaseContexts.Store(test, caseContext)
	test.Cleanup(func() {
		cancelCases()
		oracles.StatementCaseContexts.Delete(test)
		test.Logf("case time after shared setup: %.3fs", time.Since(caseStart).Seconds())
	})
	compare := func(name string, result oracles.Run) {
		if statementDisagreementError := statementDisagreement(
			name,
			result,
			shard.Want,
			shard.Labels,
		); statementDisagreementError != nil {
			test.Fatal(statementDisagreementError)
		}
	}
	compare("Node", statementOnNode(test, port, "--cases", shard.Text, "80"))
	compare(
		"native",
		oracles.StatementExecute(test, []string{"ASAN_OPTIONS=detect_leaks=0"}, binary, "--cases", shard.Text, "80"),
	)
	compare("backend", statementOnNode(test, backend, "--cases", shard.Text, "80"))
	for _, side := range []struct {
		name   string
		result oracles.Run
	}{
		{"Node gaps", statementOnNode(test, port, "--cases", gapPath, "80")},
		{"native gaps", oracles.StatementExecute(test, nil, binary, "--cases", gapPath, "80")},
		{"backend gaps", statementOnNode(test, backend, "--cases", gapPath, "80")},
	} {
		if statementDisagreementError := statementDisagreement(
			side.name,
			side.result,
			gapWant,
			nil,
		); statementDisagreementError != nil {
			test.Fatal(statementDisagreementError)
		}
	}
	if report := statementLeaks(test, binary, release, "--cases", shard.Text, "80"); report != "" {
		test.Fatal(report)
	}
	statementPrinterLibrary(test, "npm Prettier", oracles.Run{Stdout: oracleAnswers[0]}, shard.Specs, false)
	statementPrinterLibrary(test, "embedded Prettier", oracles.Run{Stdout: oracleAnswers[1]}, shard.Specs, true)
	compare("release", oracles.StatementExecute(test, nil, release, "--cases", shard.Text, "80"))
	test.Logf("%d statement/program fragments byte-identical", len(shard.Indices))
}
