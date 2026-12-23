package build_sites

import "go/ast"

// variableList is the list a package-level variable holds, when it's given one where it's declared and nothing in the
// package can change it. An exported one can be changed by any package that imports it, so it's never read: a list
// another package needs is a function that returns it.
func (group *walkGroup) variableList(name string) walkList {
	if held, found := group.variableLists[name]; found {
		return held
	}
	// A variable reached from its own list reads as one it can't read, and so does the list.
	group.variableLists[name] = walkList{parameter: -1, why: "a package variable"}
	assignments := group.variableAssignments[name]
	list := walkList{parameter: -1, why: "a package variable"}
	switch {
	case group.definitions[name] != 1 || len(assignments) != 1 || assignments[0].value == nil ||
		assignments[0].result >= 0 || group.addressTaken[name]:
	case ast.IsExported(name):
		list.why = "an exported package variable, which any package can change"
	case group.changed[name] != "":
		list.why = "a package variable " + group.changed[name] + " does more than read"
	default:
		list = assignments[0].scope.list(assignments[0].value, assignments[0].place, 0)
		list.named = list.why == ""
	}
	group.variableLists[name] = list
	return list
}

// functionList is the list a plain function returns, when returning it is all the function does: it has one definition,
// no parameter, one result and one statement, and every element is a constant.
func (group *walkGroup) functionList(name string) walkList {
	if held, found := group.functionLists[name]; found {
		return held
	}
	unread := walkList{parameter: -1, why: "a function result"}
	// A function reached from its own list reads as one it can't read, and so does the list.
	group.functionLists[name] = unread
	declarations := group.functions[name]
	if len(declarations) != 1 || group.definitions[name] != 1 {
		return unread
	}
	for _, scope := range group.scopes {
		if scope.declaration != declarations[0] {
			continue
		}
		returned := onlyReturns(scope.declaration)
		if returned == nil {
			return unread
		}
		list := scope.list(returned, nil, 0)
		if !fixedList(list) {
			return unread
		}
		group.functionLists[name] = list
		return list
	}
	return unread
}

// onlyReturns is the one expression a function with no parameter returns as its only statement, or nil.
func onlyReturns(function *ast.FuncDecl) ast.Expr {
	results := function.Type.Results
	if function.Type.TypeParams != nil || function.Type.Params.NumFields() != 0 || results.NumFields() != 1 ||
		len(results.List[0].Names) != 0 || function.Body == nil || len(function.Body.List) != 1 {
		return nil
	}
	statement, isReturn := function.Body.List[0].(*ast.ReturnStmt)
	if !isReturn || len(statement.Results) != 1 {
		return nil
	}
	return statement.Results[0]
}

// lists are the group's functions that only return a list of constants, each with its list.
func (group *walkGroup) lists() map[string][]string {
	lists := map[string][]string{}
	for name := range group.functions {
		list := group.functionList(name)
		if !fixedList(list) {
			continue
		}
		texts := make([]string, 0, len(list.values))
		for _, value := range list.values {
			texts = append(texts, value.Text)
		}
		lists[name] = texts
	}
	return lists
}

// fixedList says the whole of a list is read and every element is a constant.
func fixedList(list walkList) bool {
	if list.why != "" || list.opaque != "" || list.partial || list.parameter >= 0 {
		return false
	}
	for _, value := range list.values {
		if !value.Known || value.partial || value.opaque != "" {
			return false
		}
	}
	return true
}
