package fresh

// state is what's known at one point of a function.
type state struct {
	// locals is what each tracked variable may hold, by IR local index; a pseudo-local past the
	// program's locals holds a value an instruction keeps for a later one (a for...of's iterable,
	// what the function returns).
	locals map[int]value

	// heap is what each confined object's fields, elements and map entries may hold.
	heap map[object]map[string]value

	// escaped is what whoever is outside this call may hold: placeholders always are. leaked is what
	// this function let escape itself, its caller's arguments among them, which its summary says.
	escaped objects
	leaked  objects

	// clobbered is set once something this function can't see into has run (a call that isn't
	// summarized), which may have written anything into its parameters.
	clobbered bool
}

func (state *state) copy() *state {
	made := newState()
	for local, held := range state.locals {
		made.locals[local] = held.copy()
	}
	for key, fields := range state.heap {
		copied := map[string]value{}
		for field, held := range fields {
			copied[field] = held.copy()
		}
		made.heap[key] = copied
	}
	for key := range state.escaped {
		made.escaped[key] = true
	}
	for key := range state.leaked {
		made.leaked[key] = true
	}
	made.clobbered = state.clobbered
	return made
}

// join adds other's facts to `state`, and says whether anything was new.
func (state *state) join(other *state) bool {
	changed := false
	for local, held := range other.locals {
		mine := state.locals[local]
		if mine.merge(held) {
			changed = true
		}
		state.locals[local] = mine
	}
	for key, fields := range other.heap {
		for field, held := range fields {
			if state.store(key, field, held) {
				changed = true
			}
		}
	}
	for key := range other.escaped {
		changed = state.escaped.add(key) || changed
	}
	for key := range other.leaked {
		changed = state.leaked.add(key) || changed
	}
	if other.clobbered && !state.clobbered {
		state.clobbered, changed = true, true
	}
	if changed {
		state.closeEscapes()
	}
	return changed
}

// store adds held to what `object`'s field may hold, and says whether anything was new.
func (state *state) store(object object, field string, held value) bool {
	fields := state.heap[object]
	if fields == nil {
		fields = map[string]value{}
		state.heap[object] = fields
	}
	mine := fields[field]
	changed := mine.merge(held)
	fields[field] = mine
	return changed
}

// escape marks every object a value holds, strongly or weakly, as escaped and leaked, and
// everything they hold: this function let it go where it can't see.
func (state *state) escape(held value) {
	for key := range held.strong {
		state.escapeObject(key, true)
	}
	for key := range held.weak {
		state.escapeObject(key, true)
	}
}

// expose marks a value as escaped but not leaked: stored into what a parameter reaches, which the
// caller holds, and its summary says where.
func (state *state) expose(held value) {
	for key := range held.strong {
		state.escapeObject(key, false)
	}
	for key := range held.weak {
		state.escapeObject(key, false)
	}
}

func (state *state) escapeObject(start object, leak bool) {
	queue := []object{start}
	for len(queue) > 0 {
		next := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if next == outside {
			continue
		}
		added := state.escaped.add(next)
		if leak && state.leaked.add(next) {
			added = true
		}
		if !added {
			continue
		}
		for _, held := range state.heap[next] {
			queue = append(queue, held.strong.sorted()...)
			queue = append(queue, held.weak.sorted()...)
		}
	}
}

// closeEscapes keeps what escaped and leaked objects hold escaped and leaked: a join or a merge by
// recency can give one something that hadn't been yet.
func (state *state) closeEscapes() {
	exposed := state.escaped.sorted()
	for key := range state.heap {
		if key < 0 && !state.escaped[key] {
			exposed = append(exposed, key)
		}
	}
	for _, object := range exposed {
		for _, held := range state.heap[object] {
			if state.leaked[object] {
				state.escape(held)
			} else {
				state.expose(held)
			}
		}
	}
}

// exposed reports whether whoever is outside may hold `object`.
func (state *state) exposed(object object) bool {
	return object == outside || object < 0 || state.escaped[object]
}

// storeInto is a store into `object` that lets what's stored escape as `object` has: leaked into what's leaked,
// exposed into what a caller holds.
func (state *state) storeInto(object object, field string, held value) bool {
	if object == outside {
		state.escape(held)
		return false
	}
	changed := state.store(object, field, held)
	switch {
	case state.leaked[object]:
		state.escape(held)
	case state.exposed(object):
		state.expose(held)
	}
	return changed
}

// reach is every object a value reaches through strong references alone.
func (state *state) reach(from value) objects {
	reached := objects{}
	queue := from.strong.sorted()
	for len(queue) > 0 {
		object := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if !reached.add(object) {
			continue
		}
		for _, held := range state.heap[object] {
			queue = append(queue, held.strong.sorted()...)
		}
	}
	return reached
}

// closesWith reports whether writing held into holder may close a cycle: whether the value may reach,
// strongly, an object the holder may be. Why says what was found when it may. What the value may
// reach outside is judged by exposed: a write a call replays is judged after it, and what the write
// itself let escape doesn't count against it.
func (state *state) closesWith(holder value, held value, exposed func(object) bool) (bool, string) {
	reached := state.reach(held)
	reachesOutside := false
	for key := range reached {
		if exposed(key) {
			reachesOutside = true
		}
	}
	for _, object := range holder.strong.sorted() {
		if reachesOutside && state.exposed(object) {
			if object == outside {
				return true, "the value written reaches something this function didn't make or let escape, and what " +
					"it's written into wasn't made here"
			}
			return true, "the value written reaches something this function didn't make or let escape, and what it's " +
				"written into has escaped by then"
		}
		if reached[object] {
			return true, "the value written may reach what it's written into"
		}
	}
	return false, ""
}

// recent makes a site's newest instance one of its older ones, before the site makes another.
func (state *state) recent(site int) {
	from, to := newest(site), older(site)
	rename := func(held *value) {
		if held.strong[from] {
			delete(held.strong, from)
			held.addStrong(to)
		}
		if held.weak[from] {
			delete(held.weak, from)
			held.addWeak(to)
		}
	}
	for local, held := range state.locals {
		rename(&held)
		state.locals[local] = held
	}
	for _, fields := range state.heap {
		for field, held := range fields {
			rename(&held)
			fields[field] = held
		}
	}
	if fields, ok := state.heap[from]; ok {
		delete(state.heap, from)
		for field, held := range fields {
			state.store(to, field, held)
		}
	}
	if state.escaped[from] {
		delete(state.escaped, from)
		state.escaped.add(to)
	}
	if state.leaked[from] {
		delete(state.leaked, from)
		state.leaked.add(to)
	}
	state.closeEscapes()
}
