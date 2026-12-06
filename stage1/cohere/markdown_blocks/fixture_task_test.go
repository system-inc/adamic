package markdown_blocks

import "testing"

// A fixture task collects its result without calling Fatal from a worker. The caller
// joins every task before returning, then reports errors and comparisons on the test
// goroutine, keeping each failure's message intact.
type fixtureTask[T any] struct {
	done      chan struct{}
	value     T
	workError error
}

func (task *fixtureTask[T]) result() (T, error) {
	<-task.done
	return task.value, task.workError
}

func (task *fixtureTask[T]) await(test *testing.T) T {
	test.Helper()
	value, resultError := task.result()
	if resultError != nil {
		test.Fatal(resultError)
	}
	return value
}
