package fresh

import "github.com/system-inc/adamic/go/compiler/ir"

// nodeFileSystemFile evaluates arguments in order. A watcher retains its listener, and
// FSWatcher.on its receiver too; conservatively let their reachable values escape.
// Other host calls borrow without retaining or storing references and return
// independently owned Stats/Date objects or primitive values. A Stats' four Dates are
// independently owned too, and a read of its birthtime (ir.StatsFieldOperations) hands out
// the Date the Stats holds, as a read of the field would.
func (analysis *analysis) nodeFileSystemFile(expression ir.NodeFsFile) value {
	held := []value{}
	for _, argument := range expression.Arguments {
		operand := analysis.value(argument)
		held = append(held, operand)
		if expression.RetainsListener() {
			analysis.state.escape(operand)
		}
	}
	if expression.Operation == "stat" {
		mtime := analysis.fresh(anyField, value{})
		atime := analysis.fresh(anyField, value{})
		ctime := analysis.fresh(anyField, value{})
		birthtime := analysis.fresh(anyField, value{})
		result := analysis.fresh("mtime", mtime)
		analysis.state.store(newestOf(result), "atime", atime)
		analysis.state.store(newestOf(result), "ctime", ctime)
		analysis.state.store(newestOf(result), "birthtime", birthtime)
		return result
	}
	if expression.Operation == ir.StatsFieldOperations["birthtime"] && len(held) == 1 {
		return analysis.load(held[0], "birthtime")
	}
	if mutable(expression.Type()) {
		return analysis.fresh(anyField, value{})
	}
	return value{}
}
