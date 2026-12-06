package oracles

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
)

type answerProduct struct {
	once        sync.Once
	directory   string
	lookupError error
}

// answersDirectory is the product's directory, keyed and looked up by the first caller and kept for every later one.
func (state *answerProduct) answersDirectory(
	test *testing.T,
	name, binary, identity string,
	cases []AnswerCase,
) string {
	test.Helper()
	state.once.Do(func() {
		state.lookupError = fmt.Errorf(
			"answer product: %s stopped before its lookup; its log has the failure",
			test.Name(),
		)
		in := CacheInputs(test, AnswerProductInputs(name, identity, runtime.Version(), nil, cases))
		state.directory, state.lookupError = build_cache.Get(in, func(dir string) error {
			if !oracleProducer {
				return fmt.Errorf("settle the Go answer owner first")
			}
			pending := make(chan AnswerCase)
			failures := make(chan error, len(cases))
			var workers sync.WaitGroup
			for range runtime.GOMAXPROCS(0) {
				workers.Add(1)
				go func() {
					defer workers.Done()
					for answerCase := range pending {
						out, runOracleError := runOracle(
							test,
							binary,
							nil,
							answerCase.Input,
							filepath.Join(dir, answerCase.File+".input"),
							true,
						)
						if runOracleError != nil {
							failures <- runOracleError
							continue
						}
						answerPath := filepath.Join(dir, answerCase.File)
						if writeError := os.WriteFile(answerPath, out, 0o644); writeError != nil {
							failures <- writeError
						}
					}
				}()
			}
			for _, answerCase := range cases {
				pending <- answerCase
			}
			close(pending)
			workers.Wait()
			close(failures)
			return <-failures
		})
		if state.lookupError != nil {
			state.lookupError = fmt.Errorf("%s: %w", in.Name, state.lookupError)
		}
	})
	if state.lookupError != nil {
		test.Fatal(state.lookupError)
	}
	return state.directory
}
