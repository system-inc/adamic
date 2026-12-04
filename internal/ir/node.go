package ir

// The marker that makes each of this package's expressions and statements a Node. It is unexported, so no type
// outside the package can be one: a type that becomes an Expression or a Statement is added here too, or the
// compiler refuses it wherever one is wanted.

// The expressions.

// The statements.

func (AllocateEnvironment) node() {}
func (Assign) node()              {}
func (Block) node()               {}
func (Break) node()               {}
func (Continue) node()            {}
func (Debugger) node()            {}
func (Declare) node()             {}
func (Evaluate) node()            {}
func (ForOf) node()               {}
func (If) node()                  {}
func (Labeled) node()             {}
func (Loop) node()                {}
func (Panic) node()               {}
func (Return) node()              {}
func (SetIndex) node()            {}
func (SetProperty) node()         {}
func (SourceLine) node()          {}
func (Switch) node()              {}
func (Throw) node()               {}
func (Try) node()                 {}
func (WriteLine) node()           {}
