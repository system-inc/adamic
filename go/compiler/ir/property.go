package ir

// Property reads a field. Of is its type. Optional is ?., which is undefined when Object is: a
// number field read that way is number | undefined.
type Property struct {
	ViewContract       ViewContractId
	ViewTypeId         int
	ViewReceiverTypeId int
	ViewWhere          string
	// HeldWhere is a union read's site, file:line:column, where no view names one, for native's stop
	// (field_stops.go).
	HeldWhere string
	ViewOrdinary       bool

	// View names a required field read whose presence, readiness and representation are checked.
	View        string
	ViewType    string
	ViewAllowed []Expression
	// Readiness is the source expression for a checked field read, empty when proven ready.
	Readiness string
	Unset     bool
	UnsetType Type
	Object    Expression
	Name      string
	Of        Type
	Optional  bool
	// Absent is an optional own field: a shape without it reads as undefined.
	Absent bool
	// Class is, when the field is one of a class's, that class's constructor plus one, and 0
	// otherwise: the constructor's object has the class's layout, so the field's place in it is
	// known, for an object that has that layout.
	Class int
	// Method says the read is a call's callee, object.name(...), through a type that isn't a
	// class: an interface or an object type. The object may be a class's, whose methods aren't
	// fields, so the call takes the object's own function value if it has one and otherwise its
	// class's method, called with the object as this. A method can't be read any other way
	// (Adamic.md), so only a callee is one: the CallClosure's Closure, or the field a narrowing's
	// Defined holds there (MethodCallee).
	Method bool
	// MethodTruthiness observes a structural method slot as a boolean without detaching it, and a
	// required field read through a checked view only to test it (lower's viewFieldPresence): the
	// value's own slot, its class's method or a record's own key, absence answering false.
	MethodTruthiness bool
	// SlotDefined observes, as MethodTruthiness does, whether the slot holds anything but undefined,
	// absence answering false: a presence test's (value as T).f !== undefined (viewFieldPresence).
	SlotDefined bool
	// NotRecord says a storage test excluded records, so a bare-name
	// checked-field entry does not apply.
	NotRecord bool
	// ResolvedWeakHeap marks a new class or Error branch's own slot read.
	// Its descriptor is already resolved by the weak helper.
	ResolvedWeakHeap bool
}

func (property Property) Type() Type {
	if property.Optional && !property.MethodTruthiness && !property.SlotDefined {
		return Maybe(property.Of)
	}
	return property.Of
}

func (Property) node() {}
