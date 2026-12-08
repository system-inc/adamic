package darwin

// askedList is one go list a standInList was asked for: its arguments and the variables laid over the run's.
type askedList struct {
	arguments []string
	variables map[string]string
}
