package ir

// HasGenerators is a program with a generator function.
func (program *Program) HasGenerators() bool {
	for _, function := range program.Functions {
		if function.Generator {
			return true
		}
	}
	return false
}

// GeneratorNextMayThrow is a step that can leave a throw pending: one where a throw can leave the body
// of any function its frame may have been made by, since which one it was is known only at run time.
func (program *Program) GeneratorNextMayThrow(next GeneratorNext) bool {
	for _, function := range next.Functions {
		if program.Functions[function].ResumeMayThrow {
			return true
		}
	}
	return false
}

// IteratorNextMayThrow is a hand-driven next() that can leave a throw pending: one whose generator's
// body a throw can leave. A collection's iterator's next throws nothing.
func (program *Program) IteratorNextMayThrow(next IteratorNext) bool {
	return program.Functions[next.Function].ResumeMayThrow
}
