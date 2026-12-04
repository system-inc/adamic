package oracles

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/system-inc/adamic/internal/buildcache"
)

type answerProduct struct {
	once      sync.Once
	directory string
	err       error
}

// answersDirectory is the product's directory, keyed and looked up by the first caller and kept for every later one.
func (state *answerProduct) answersDirectory(
	test *testing.T,
	name, binary, identity string,
	cases []AnswerCase,
) string {
	test.Helper()
	state.once.Do(func() {
		state.err = fmt.Errorf("answer product: %s stopped before its lookup; its log has the failure", test.Name())
		in := CacheInputs(test, AnswerProductInputs(name, identity, runtime.Version(), nil, cases))
		state.directory, state.err = buildcache.Get(in, func(dir string) error {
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
						out, err := runOracle(
							test,
							binary,
							nil,
							answerCase.Input,
							filepath.Join(dir, answerCase.File+".input"),
							true,
						)
						if err == nil {
							err = os.WriteFile(filepath.Join(dir, answerCase.File), out, 0o644)
						}
						if err != nil {
							failures <- err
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
		if state.err != nil {
			state.err = fmt.Errorf("%s: %w", in.Name, state.err)
		}
	})
	if state.err != nil {
		test.Fatal(state.err)
	}
	return state.directory
}
