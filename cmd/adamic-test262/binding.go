package main

type binding struct {
	kind       string
	name       string
	function   *functionInfo
	init       *texpr
	assigns    []assignNote
	provenType *jtype
	poison     bool
	visiting   bool
}

// resolveType is the type binding holds everywhere, its initializer's and every write's, read through parser, or nil
// when any is unknown or they disagree. A parameter, function or catch binding has only the type an annotation gave
// it. The binding keeps what it learns: the proven type, the visiting mark that stops a cycle, and the poison of
// writes that disagree, so each binding is evaluated once.
func (binding *binding) resolveType(parser *parser) *jtype {
	if binding == nil || binding.poison {
		return nil
	}
	if binding.kind == "param" || binding.kind == "func" || binding.kind == "catch" {
		return binding.provenType
	}
	if binding.provenType != nil || binding.visiting {
		return binding.provenType
	}
	binding.visiting = true
	var jtype *jtype
	if binding.init != nil {
		jtype = parser.eval(binding.init)
	}
	for _, assign := range binding.assigns {
		if assign.inc {
			if jtype == nil || jtype.kind != "number" {
				jtype = nil
				binding.poison = true
				break
			}
			continue
		}
		rhs := parser.eval(assign.rhs)
		if jtype == nil {
			jtype = rhs
			continue
		}
		if rhs == nil || !sameType(jtype, rhs) {
			jtype = nil
			binding.poison = true
			break
		}
	}
	binding.visiting = false
	if binding.poison {
		return nil
	}
	binding.provenType = jtype
	return jtype
}
