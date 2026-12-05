package ir

// GeneratorNext runs the generator Generator holds to its next yield and is the value yielded,
// owned. Once the body has finished, or a throw has left it, it is the zero value of Of and
// GeneratorDone says so; a throw leaves the pending exception set, which the caller tests first when
// any of Functions' ResumeMayThrow says one can. Functions are the generator functions the frame may
// have been made by: one, for a consumer of a direct call, or, in an iterable view's dispatch, every
// function whose generators the view's proof found feeding it, each yielding Of (#qk8rztp S3c-2). The
// step resumes through the frame's own code, so it never needs to know which of them made it.
// Generator is a Generator, or, in an iterable view's dispatch only, the Object-typed local the view
// holds, after IsGenerator said it is one (checkGeneratorRoads).
type GeneratorNext struct {
	Generator Expression
	Functions []int
	Of        Type
}

func (next GeneratorNext) Type() Type { return next.Of }

func (GeneratorNext) node() {}
