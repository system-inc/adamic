package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
)

func (nativeEmitter *emitter) nodeHostCall(call ir.NodeHostCall) string {
	arguments := []string{}
	for _, argument := range call.Arguments {
		arguments = append(arguments, nativeEmitter.value(argument))
	}
	var code string
	if call.Module == "node:path" {
		if call.Member == "basename" {
			suffix := "NULL"
			if len(arguments) > 1 {
				suffix = arguments[1]
			}
			code = "adamic_node_path_basename(" + arguments[0] + ", " + suffix + ")"
		} else if call.Member == "relative" {
			code = "adamic_node_path_relative(" + arguments[0] + ", " + arguments[1] + ")"
		} else if call.Member == "dirname" {
			code = "adamic_node_path_dirname(" + arguments[0] + ")"
		} else {
			array := "NULL"
			if len(arguments) > 0 {
				array = "(adamic_string *const[]){" + strings.Join(arguments, ", ") + "}"
			}
			code = fmt.Sprintf("adamic_node_path_%s(%d, %s)", call.Member, len(arguments), array)
		}
	} else {
		switch call.Member {
		case "symlinkSync":
			code = fmt.Sprintf("adamic_node_fs_symlink(%s, %s)", arguments[0], arguments[1])
		case "readdirSync":
			options := "NULL"
			if len(arguments) > 1 {
				options = arguments[1]
			}
			code = fmt.Sprintf("adamic_node_fs_readdir(%s, %s)", arguments[0], options)
		case "realpathSync", "native":
			code = fmt.Sprintf("adamic_node_fs_realpath(%s, %t)", arguments[0], call.Member == "native")
		default:
			code = fmt.Sprintf("adamic_node_fs_dirent_is(%s, %s)", arguments[0], cString(call.Member))
		}
	}
	var result string
	if call.Returns.IsReference() {
		result = nativeEmitter.own(call.Returns, code)
	} else {
		result = nativeEmitter.snapshot(call.Returns, code)
	}
	if call.Throws {
		nativeEmitter.checkThrown()
	}
	return result
}
