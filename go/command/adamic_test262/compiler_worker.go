package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"time"
)

type compilerWorker struct {
	command *exec.Cmd
	input   io.WriteCloser
	output  io.ReadCloser
	encoder *json.Encoder
	decoder *json.Decoder
	timeout time.Duration
}

func (worker *compilerWorker) close() {
	if worker.command == nil {
		return
	}
	// The worker is discarded here, after a failed request or a missed deadline, and the next compile starts a
	// fresh one, so nothing reads these pipes again.
	// Ignored: nothing reads or writes this pipe again, so a failed close loses nothing.
	worker.input.Close()
	// Ignored: nothing reads or writes this pipe again, so a failed close loses nothing.
	worker.output.Close()
	// Ignored: Kill fails only when the worker already exited, which is the state it is meant to reach.
	worker.command.Process.Kill()
	// Ignored: after Kill, Wait reports the kill itself; it is called to reap the process, not for its answer.
	worker.command.Wait()
	worker.command = nil
}

func (worker *compilerWorker) compile(path string) execution {
	if worker.command == nil {
		executable, executableError := os.Executable()
		if executableError != nil {
			return execution{Exit: -1, Stderr: executableError.Error()}
		}
		command := exec.Command(executable, "--compiler-worker")
		command.Env = childEnvironment()
		input, stdinPipeError := command.StdinPipe()
		if stdinPipeError != nil {
			return execution{Exit: -1, Stderr: stdinPipeError.Error()}
		}
		output, stdoutPipeError := command.StdoutPipe()
		if stdoutPipeError != nil {
			// Ignored: the pipe error is what this returns, and closing the unused stdin pipe cannot change it.
			input.Close()
			return execution{Exit: -1, Stderr: stdoutPipeError.Error()}
		}
		if startError := command.Start(); startError != nil {
			// Ignored: the start error is what this returns, and Start has already closed both pipes when it
			// fails, so a second close can only report that.
			input.Close()
			// Ignored: as above, Start closed this pipe when it failed.
			output.Close()
			return execution{Exit: -1, Stderr: startError.Error()}
		}
		worker.command, worker.input, worker.output = command, input, output
		worker.encoder, worker.decoder = json.NewEncoder(input), json.NewDecoder(output)
	}
	done := make(chan execution, 1)
	go func() {
		if encodeError := worker.encoder.Encode(path); encodeError != nil {
			done <- execution{Exit: -1, Stderr: encodeError.Error()}
			return
		}
		var result recordedExecution
		if decodeError := worker.decoder.Decode(&result); decodeError != nil {
			done <- execution{Exit: -1, Stderr: decodeError.Error()}
			return
		}
		done <- result.execution()
	}()
	timeout := worker.timeout
	if timeout == 0 {
		timeout = 2 * time.Minute
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case result := <-done:
		if result.Exit == -1 {
			worker.close()
		}
		return result
	case <-timer.C:
		worker.close()
		<-done
		return execution{Exit: -1, TimedOut: true}
	}
}
