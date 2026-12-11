package regexp

type executionBudget struct{ limit, steps uint64 }

func (budget *executionBudget) step() error {
	if budget.limit != 0 && budget.steps >= budget.limit {
		return ErrorStepLimit
	}
	budget.steps++
	return nil
}
