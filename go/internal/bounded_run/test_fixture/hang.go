// Package test_fixture supplies a child tree for deadline proofs.
package test_fixture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// Tree starts a forever-running leader and a grandchild heartbeat. Stopping only
// the leader leaves the heartbeat alive, which AssertStopped rejects.
func Tree(test *testing.T, name string, startupDelay ...time.Duration) (string, string) {
	test.Helper()
	directory := test.TempDir()
	heartbeat := filepath.Join(directory, "heartbeat")
	child := filepath.Join(directory, name)
	pidfile := filepath.Join(directory, "pid")
	groupfile := filepath.Join(directory, "group")
	test.Cleanup(func() {
		pid := recordedNumber(test, pidfile)
		group := recordedNumber(test, groupfile)
		if group > 0 && group != syscall.Getpgrp() {
			// Ignored: this is a backstop after the test, whose code under test already stopped the tree, so the
			// group is usually gone, and a sweep that fails cannot change the test's verdict.
			syscall.Kill(-group, syscall.SIGKILL)
		} else if pid > 0 {
			// Ignored: this is a backstop after the test, whose code under test already stopped the tree, so the
			// leader is usually gone, and a sweep that fails cannot change the test's verdict.
			syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	delay := time.Duration(0)
	if len(startupDelay) > 0 {
		delay = startupDelay[0]
	}
	script := fmt.Sprintf(
		"#!/bin/sh\necho $$ > %q\n/bin/ps -o pgid= -p $$ > %q\ntrap '' TERM\n(sh -c 'trap \"\" TERM; sleep \"$2\"; while :; do echo tick >> \"$1\"; sleep 0.01; done' child %q %q) &\nwhile [ ! -s %q ]; do sleep 0.01; done\necho ready > %q\nwait\n",
		pidfile,
		groupfile,
		heartbeat,
		fmt.Sprintf("%.3f", delay.Seconds()),
		heartbeat,
		heartbeat+".ready",
	)
	if writeError := child_guard.WriteProgram(child, []byte(script)); writeError != nil {
		test.Fatal(writeError)
	}
	return child, heartbeat
}

// recordedNumber is the number the tree's script wrote to path, or 0 when it wrote none: a tree whose script never
// ran, or is still writing, leaves no number and nothing of its own to stop. Anything else unreadable fails the test.
func recordedNumber(test *testing.T, path string) int {
	data, readError := os.ReadFile(path)
	if errors.Is(readError, fs.ErrNotExist) {
		return 0
	}
	if readError != nil {
		test.Errorf("reading the tree's %s: %v", filepath.Base(path), readError)
		return 0
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return 0
	}
	number, parseError := strconv.Atoi(text)
	if parseError != nil {
		test.Errorf("the tree's %s holds %q, not a number: %v", filepath.Base(path), text, parseError)
		return 0
	}
	return number
}

func AssertStopped(test *testing.T, started time.Time, heartbeat, diagnostic, child string) {
	test.Helper()
	if time.Since(started) > 5*time.Second {
		test.Fatalf("child %s did not return within deadline", child)
	}
	if !strings.Contains(diagnostic, child) || !strings.Contains(diagnostic, "deadline") {
		test.Fatalf("child missing from timeout report: %q", diagnostic)
	}
	before, readError := os.ReadFile(heartbeat)
	if readError != nil || len(before) == 0 {
		test.Fatalf("grandchild did not start: %v", readError)
	}
	time.Sleep(100 * time.Millisecond)
	after, readError := os.ReadFile(heartbeat)
	if readError != nil || string(before) != string(after) {
		test.Fatalf("grandchild survived group kill: %v", readError)
	}
	test.Logf("child=%s killed_seconds=%.3f diagnostic=%s", child, time.Since(started).Seconds(), diagnostic)
}

// ReadyContext separates the bounded startup phase from the requested execution
// deadline. The parent's signal is written only after its grandchild heartbeat.
// Install this clock only in nonparallel tests, restoring it after the run.
func ReadyContext(
	test *testing.T,
	heartbeat string,
) (func(context.Context, time.Duration) (context.Context, context.CancelFunc), <-chan time.Time) {
	test.Helper()
	return ContextWhenReady(test, func() bool {
		heartbeatBytes, readError := os.ReadFile(heartbeat)
		if readError != nil || len(heartbeatBytes) == 0 {
			return false
		}
		ready, readError := os.ReadFile(heartbeat + ".ready")
		return readError == nil && len(ready) > 0
	})
}

func ContextWhenReady(
	test *testing.T,
	ready func() bool,
) (func(context.Context, time.Duration) (context.Context, context.CancelFunc), <-chan time.Time) {
	test.Helper()
	started := make(chan time.Time, 1)
	factory := func(parent context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
		startup, stopStartup := context.WithTimeout(parent, 30*time.Second+limit)
		cancelContext, cancel := context.WithCancelCause(startup)
		stop := func() { cancel(context.Canceled); stopStartup() }
		test.Cleanup(stop)
		go func() {
			ticker := time.NewTicker(5 * time.Millisecond)
			defer ticker.Stop()
			startupTimer := time.NewTimer(30 * time.Second)
			defer startupTimer.Stop()
			for !ready() {
				select {
				case <-cancelContext.Done():
					return
				case <-startupTimer.C:
					cancel(context.DeadlineExceeded)
					return
				case <-ticker.C:
				}
			}
			at := time.Now()
			started <- at
			timer := time.NewTimer(limit)
			defer timer.Stop()
			select {
			case <-cancelContext.Done():
			case <-timer.C:
				cancel(context.DeadlineExceeded)
			}
		}()
		return cancelContext, stop
	}
	return factory, started
}

func WaitStarted(test *testing.T, started <-chan time.Time) time.Time {
	test.Helper()
	select {
	case at := <-started:
		return at
	case <-time.After(35 * time.Second):
		test.Fatal("child did not signal readiness within bounded startup")
		return time.Time{}
	}
}

// WaitTree covers callers whose execution timer begins in a later operation,
// such as the persistent compiler worker's first request.
func WaitTree(test *testing.T, heartbeat string) time.Time {
	test.Helper()
	factory, started := ReadyContext(test, heartbeat)
	_, cancel := factory(context.Background(), time.Hour)
	defer cancel()
	return WaitStarted(test, started)
}
