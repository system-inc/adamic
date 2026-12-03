package naming

import (
	"fmt"
	"strings"
)

// This file ports the synchronous Swift 3 naming transformations from
// swift/lib/Basic/StringExtras.cpp (omitNeedlessWords and its helpers),
// swift/lib/ClangImporter/ImportName.cpp (selector/initializer labels), and
// swift/lib/ClangImporter/ImportEnumInfo.cpp (common word/plural prefix),
// commit f79ab15f11ffea6cad859da22b17da6cd9252167 (swift-6.0-RELEASE).
// Copyright (c) 2014 - 2017 Apple Inc. and the Swift project authors.
// Apache-2.0 WITH Swift-exception; see THIRD_PARTY_NOTICES.md.
// Modified: LLVM ranges become Go word slices; clang facts are supplied by the
// caller. Async/error/overlay rewriting is outside this synchronous layer.

type omissionType struct {
	name, element                      string
	defaultArgument, boolean, function bool
}

func omission(t Type) omissionType {
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t.Spelling), "*"))
	switch text {
	case "id":
		text = "AnyObject"
	case "BOOL", "bool", "_Bool":
		text = "Bool"
	case "NSInteger", "NSUInteger", "int", "unsigned int":
		text = "Int"
	}
	return omissionType{
		name:     text,
		element:  t.Element,
		boolean:  text == "Bool",
		function: t.Function != nil || strings.Contains(text, "(^"),
	}
}
func matchWord(n, t string) bool {
	if len(n) > len(t) || n == "" {
		return false
	}
	if strings.EqualFold(n, t) {
		return true
	}
	if strings.HasSuffix(strings.ToLower(t), strings.ToLower(n)) && !lower(t[len(t)-len(n)]) {
		for index := 0; index < len(n); index++ {
			if lower(t[index]) || t[index] == '_' {
				return false
			}
		}
		return true
	}
	if strings.HasPrefix(strings.ToLower(t), strings.ToLower(n)) {
		for index := len(n); index < len(t); index++ {
			if !digit(t[index]) {
				return false
			}
		}
		return true
	}
	return false
}
func skipSuffix(text string) string {
	for _, suffix := range []string{"Type", "Ref", "Mask", "_t"} {
		if strings.HasSuffix(text, suffix) && len(text) > len(suffix) {
			return strings.TrimSuffix(text, suffix)
		}
	}
	if strings.HasSuffix(text, "D") {
		index := len(text) - 1
		for index > 0 && digit(text[index-1]) {
			index--
		}
		if index < len(text)-1 {
			return text[:index]
		}
	}
	return text
}
func matchLeading(n, t string) string {
	nw, tw := words(n), words(t)
	if len(nw) == 0 {
		return n
	}
	for i := len(tw) - 1; i >= 0; i-- {
		if matchWord(nw[0], tw[i]) {
			if len(nw) < len(tw)-i {
				return n
			}
			for j := 1; j < len(tw)-i; j++ {
				if !matchWord(nw[j], tw[i+j]) {
					return n
				}
			}
			return strings.Join(nw[len(tw)-i:], "")
		}
	}
	return n
}

// matchBack returns the first matching word, anchored at the name's end.
func matchBack(n string, t omissionType) int {
	nw, tw := words(n), words(t.name)
	i, j := len(nw)-1, len(tw)-1
	for i >= 0 && j >= 0 {
		if matchWord(nw[i], tw[j]) {
			i--
			j--
			continue
		}
		if (strings.EqualFold(nw[i], "Indexes") || strings.EqualFold(nw[i], "Indices")) &&
			tw[j] == "Set" &&
			j > 0 &&
			matchWord("Index", tw[j-1]) {
			i--
			j -= 2
			continue
		}
		if strings.EqualFold(nw[i], "Index") && (matchWord("Int", tw[j]) || matchWord("Integer", tw[j])) {
			i--
			j--
			continue
		}
		if strings.EqualFold(tw[j], "Object") &&
			strings.EqualFold(nw[i], "Value") &&
			i > 0 &&
			strings.EqualFold(nw[i-1], "Object") {
			i -= 2
			j--
			continue
		}
		if t.element != "" && len(nw[i]) > 2 && strings.HasSuffix(nw[i], "s") {
			shortened := strings.TrimSuffix(strings.Join(nw[:i+1], ""), "s")
			next := trailing(shortened, omissionType{name: t.element}, "partial", nil)
			if next != shortened {
				i = len(words(next)) - 1
				continue
			}
		}
		if i == len(nw)-1 {
			short := skipSuffix(t.name)
			if short != t.name {
				t.name = short
				tw = words(short)
				j = len(tw) - 1
				continue
			}
		}
		break
	}
	return i + 1
}
func vacuous(text string) bool {
	return strings.Contains("|get|for|set|using|with|", "|"+strings.ToLower(text)+"|")
}
func memberName(text string) bool {
	switch text {
	case "init", "Protocol", "self", "Type":
		return false
	}
	return text != ""
}
func propertyMatch(text string, properties []string) bool {
	text = swiftLower(text)
	for _, property := range properties {
		if property == text ||
			property == text+"s" ||
			property == text+"es" ||
			(strings.HasSuffix(text, "y") && property == strings.TrimSuffix(text, "y")+"ies") {
			return true
		}
	}
	return false
}
func trailing(n string, omissionType omissionType, role string, properties []string) string {
	if n == "" || omissionType.name == "" {
		return n
	}
	ws := words(n)
	index := matchBack(n, omissionType)
	if index == len(ws) {
		return n
	}
	if index == 0 {
		if role == "first" || role == "partial" {
			return ""
		}
		return n
	}
	if index == len(ws)-1 && ws[index] == "Error" {
		return n
	}
	previous := speech(ws[index-1])
	if role != "property" {
		if previous == "" {
			return n
		}
		if role == "base" {
			if previous == "preposition" && index == 1 {
				return n
			}
			if previous != "preposition" && propertyMatch(strings.Join(ws[index:], ""), properties) {
				return n
			}
		}
	}
	next := strings.Join(ws[:index], "")
	if (role == "base" || role == "property") && (!memberName(next) || vacuous(next)) {
		return n
	}
	return next
}
func omitSelf(n string, omissionType omissionType, properties []string) string {
	if omissionType.name == "" {
		return n
	}
	omissionType.element = ""
	ws := words(n)
	for end := len(ws); end > 0; end-- {
		index := matchBack(strings.Join(ws[:end], ""), omissionType)
		if index != end {
			if index == 0 ||
				(end == len(ws) && index == end-1 && ws[index] == "Error") ||
				speech(ws[index-1]) != "verb" ||
				propertyMatch(strings.Join(ws[index:end], ""), properties) {
				return n
			}
			next := strings.Join(ws[:index], "") + strings.Join(ws[end:], "")
			if !memberName(next) || vacuous(next) {
				return n
			}
			return next
		}
		for {
			short := skipSuffix(omissionType.name)
			if short == omissionType.name {
				break
			}
			omissionType.name = short
		}
	}
	return n
}
func splitBase(n string, omissionType omissionType, parameter string) (string, string) {
	ws := words(n)
	if len(ws) == 0 {
		return n, ""
	}
	if omissionType.boolean && ws[len(ws)-1] == "Animated" {
		return strings.TrimSuffix(n, "Animated"), "animated"
	}
	if ws[0] == "set" || (parameter == "sender" && strings.HasSuffix(omissionType.name, "Object")) {
		return n, ""
	}
	i := -1
	for j := len(ws) - 1; j >= 0; j-- {
		if speech(ws[j]) == "preposition" {
			i = j
			break
		}
	}
	if i < 0 {
		return n, ""
	}
	if strings.EqualFold(ws[i], "of") {
		for j := i - 1; j >= 0; j-- {
			if speech(ws[j]) == "preposition" {
				if !strings.EqualFold(ws[j], "of") && !strings.EqualFold(ws[j], "for") {
					i = j
				}
				break
			}
		}
	}
	pre := strings.ToLower(ws[i])
	before, after := "", ""
	if i > 0 {
		before = strings.ToLower(ws[i-1])
	}
	if i+1 < len(ws) {
		after = strings.ToLower(ws[i+1])
	}
	if (pre == "in" && before == "plug") ||
		(pre == "with" && (after == "error" || after == "no")) ||
		((pre == "to" || pre == "from") && after == "backing") ||
		(pre == "to" && after == "visible") {
		return n, ""
	}
	start := i
	if (before == "compatible" && pre == "with") ||
		(before == "best" && pre == "matching") ||
		(before == "according" && pre == "to") ||
		(before == "bound" && pre == "by") ||
		(before == "separated" && pre == "by") {
		start--
	}
	argumentStart, baseEnd := start, start
	if i+1 == len(ws)-1 && (ws[i+1] == "X" || ws[i+1] == "Y" || ws[i+1] == "Z") {
		argumentStart = i + 1
		baseEnd = i + 1
	}
	if (pre == "with" || pre == "using") && after != "zone" && (omissionType.defaultArgument || omissionType.function) {
		argumentStart = i + 1
		baseEnd = start
	}
	if baseEnd == 0 {
		return n, ""
	}
	base := strings.Join(ws[:baseEnd], "")
	if (!memberName(ws[0]) && baseEnd <= 1) || (vacuous(ws[0]) && baseEnd <= 2) {
		return n, ""
	}
	return base, strings.Join(ws[argumentStart:], "")
}
func omitNeedlessWords(base string, labels []string, declaration Declaration) (string, []string) {
	context, result := omission(Type{Spelling: declaration.Parent}), omission(declaration.Result)
	if declaration.Result.Spelling == "instancetype" {
		result = context
	}
	same := context.name != "" && context.name == result.name
	if same {
		next := matchLeading(base, context.name)
		ws := words(next)
		if len(ws) > 1 && speech(ws[0]) == "preposition" {
			base = next
			if ws[0] == "By" && strings.HasSuffix(ws[1], "ing") {
				base = strings.Join(ws[1:], "")
			}
		}
	}
	if declaration.Kind != Property {
		base = omitSelf(base, context, declaration.PropertyNames)
	}
	if len(declaration.Parameters) == 0 {
		if same {
			base = trailing(base, result, "property", declaration.PropertyNames)
		}
	} else {
		if words(base)[0] == "set" {
			base = trailing(base, context, "property", declaration.PropertyNames)
		}
		first := omission(declaration.Parameters[0].Type)
		first.defaultArgument = declaration.Parameters[0].DefaultArgument
		if labels[0] == "" {
			base, labels[0] = splitBase(base, first, declaration.Parameters[0].Name)
		}
		for index, parameter := range declaration.Parameters {
			omissionType := omission(parameter.Type)
			role := "subsequent"
			if index == 0 && labels[index] == "" {
				role = "base"
			} else if index == 0 && base != "init" && !parameter.DefaultArgument {
				role = "first"
			}
			if role == "base" {
				base = trailing(base, omissionType, role, declaration.PropertyNames)
			} else {
				labels[index] = trailing(labels[index], omissionType, role, nil)
			}
		}
	}
	base = swiftLower(base)
	for index, label := range labels {
		labels[index] = swiftLower(label)
	}
	return base, labels
}

// Apple's Foundation API notes remove NS for these reference types. The URL/URLRequest
// bridges are included for the task's documented names; other value-type
// overlays (String, Array, Date, etc.) are not synthesized here.
// Keep the table explicit so a new SDK rename cannot silently change a surface.
var foundationNames = map[string]string{
	"NSBlockOperation":                "BlockOperation",
	"NSBundle":                        "Bundle",
	"NSByteCountFormatter":            "ByteCountFormatter",
	"NSDateComponentsFormatter":       "DateComponentsFormatter",
	"NSDateFormatter":                 "DateFormatter",
	"NSDateIntervalFormatter":         "DateIntervalFormatter",
	"NSEnergyFormatter":               "EnergyFormatter",
	"NSFileHandle":                    "FileHandle",
	"NSFileManager":                   "FileManager",
	"NSFormatter":                     "Formatter",
	"NSHTTPURLResponse":               "HTTPURLResponse",
	"NSLengthFormatter":               "LengthFormatter",
	"NSMassFormatter":                 "MassFormatter",
	"NSMeasurementFormatter":          "MeasurementFormatter",
	"NSNotificationCenter":            "NotificationCenter",
	"NSNumberFormatter":               "NumberFormatter",
	"NSOperation":                     "Operation",
	"NSOperationQueue":                "OperationQueue",
	"NSPersonNameComponentsFormatter": "PersonNameComponentsFormatter",
	"NSProcessInfo":                   "ProcessInfo",
	"NSProgress":                      "Progress",
	"NSRunLoop":                       "RunLoop",
	"NSScanner":                       "Scanner",
	"NSThread":                        "Thread",
	"NSTimer":                         "Timer",
	"NSURL":                           "URL",
	"NSURLRequest":                    "URLRequest",
	"NSURLResponse":                   "URLResponse",
	"NSURLSession":                    "URLSession",
	"NSURLSessionConfiguration":       "URLSessionConfiguration",
	"NSURLSessionDataTask":            "URLSessionDataTask",
	"NSURLSessionDownloadTask":        "URLSessionDownloadTask",
	"NSURLSessionTask":                "URLSessionTask",
	"NSURLSessionUploadTask":          "URLSessionUploadTask",
	"NSUndoManager":                   "UndoManager",
	"NSUserDefaults":                  "UserDefaults",
}

func importedType(n, framework string) string {
	if framework == "Foundation" {
		if name, ok := foundationNames[n]; ok {
			return name
		}
	}
	return n
}
func parentName(declaration Declaration) string {
	if declaration.ParentSwiftName != "" {
		return declaration.ParentSwiftName
	}
	return importedType(declaration.Parent, declaration.Framework)
}

func swiftName(declaration Declaration) (string, string, []string, error) {
	callable := isCallable(declaration.Kind) && declaration.AccessorProperty == ""
	var base string
	var labels []string
	context := parentName(declaration)
	if explicitName(declaration) != "" {
		name := explicitName(declaration)
		if callable {
			left := strings.IndexByte(name, '(')
			if left < 0 || !strings.HasSuffix(name, ")") {
				return "", "", nil, fmt.Errorf("invalid Swift callable name %q", name)
			}
			base = name[:left]
			args := name[left+1 : len(name)-1]
			if args != "" {
				if !strings.HasSuffix(args, ":") {
					return "", "", nil, fmt.Errorf("invalid Swift labels %q", name)
				}
				labels = strings.Split(strings.TrimSuffix(args, ":"), ":")
			}
			if len(labels) != len(declaration.Parameters) {
				return "", "", nil, fmt.Errorf("Swift label count does not match parameters for %s", declaration.Name)
			}
		} else {
			base = name
		}
		if dot := strings.LastIndexByte(base, '.'); dot >= 0 {
			context = base[:dot]
			base = base[dot+1:]
		}
	} else if callable {
		if declaration.Kind == CFunction {
			base = declaration.Name
			labels = make([]string, len(declaration.Parameters))
		} else {
			count := strings.Count(declaration.Name, ":")
			if count != len(declaration.Parameters) || (count > 0 && !strings.HasSuffix(declaration.Name, ":")) {
				return "", "", nil, fmt.Errorf("selector/parameter mismatch for %q", declaration.Name)
			}
			pieces := strings.Split(strings.TrimSuffix(declaration.Name, ":"), ":")
			if !identifier(pieces[0]) {
				return "", "", nil, fmt.Errorf("invalid first selector piece %q", pieces[0])
			}
			base = pieces[0]
			labels = make([]string, count)
			for index := 1; index < count; index++ {
				labels[index] = pieces[index]
			}
			factoryTail := matchLeading(base, declaration.Parent)
			resultType := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(declaration.Result.Spelling), "*"))
			factory := declaration.Kind == ClassMethod &&
				factoryTail != base &&
				(resultType == declaration.Parent || resultType == "instancetype")
			if factory {
				base = "init" + factoryTail
			}
			if strings.HasPrefix(base, "init") && (len(base) == 4 || !lower(base[4])) {
				tail := strings.TrimPrefix(base, "init")
				tail = strings.TrimPrefix(tail, "With")
				base = "init"
				if count == 0 && tail != "" {
					return "", "", nil, fmt.Errorf(
						"zero-argument named initializer %s needs an explicit Swift name",
						declaration.Name,
					)
				}
				if count > 0 {
					labels[0] = swiftLower(tail)
				}
			}
		}
		if declaration.Kind != CFunction && !declaration.KeepNeedlessWords {
			base, labels = omitNeedlessWords(base, labels, declaration)
		}
	} else if isCase(declaration.Kind) {
		if len(declaration.Enumerators) == 0 {
			return "", "", nil, fmt.Errorf("%s needs all enum siblings", declaration.Name)
		}
		prefix := enumPrefix(declaration.Parent, declaration.Enumerators)
		base = strings.TrimPrefix(declaration.Name, prefix)
		if base == declaration.Name && prefix != "" {
			base = strings.TrimPrefix(declaration.Name, commonWordPrefix(prefix, declaration.Name))
		}
		base = swiftLower(base)
	} else {
		base = importedType(declaration.Name, declaration.Framework)
		if declaration.AccessorProperty != "" {
			base = declaration.AccessorProperty
		}
		if declaration.Kind == Property {
			if omission(declaration.Result).boolean && declaration.Getter != "" {
				base = declaration.Getter
			}
			// Swift property omission uses context type, not arbitrary result type.
			base, _ = omitNeedlessWords(base, nil, declaration)
		}
	}
	if !identifier(base) {
		return "", "", nil, fmt.Errorf("invalid imported identifier %q", base)
	}
	for index, label := range labels {
		if label == "" {
			labels[index] = "_"
		} else if label != "_" && !identifier(label) {
			return "", "", nil, fmt.Errorf("invalid Swift label %q", label)
		}
	}
	if declaration.RefinedForSwift {
		if base == "init" && len(labels) > 0 {
			labels[0] = "__" + labels[0]
		} else {
			base = "__" + base
		}
	}
	name := base
	if context != "" {
		name = context + "." + name
	}
	if callable {
		name += "("
		for _, label := range labels {
			name += label + ":"
		}
		name += ")"
	}
	return name, base, labels, nil
}

func commonWordPrefix(left, right string) string {
	aw, bw := words(left), words(right)
	index := 0
	for index < len(aw) && index < len(bw) && aw[index] == bw[index] {
		index++
	}
	if (index < len(aw) && !identifier(aw[index])) || (index < len(bw) && !identifier(bw[index])) {
		if index > 0 {
			index--
		}
	}
	return strings.Join(aw[:index], "")
}
func commonPluralPrefix(singular, plural string) string {
	common := commonWordPrefix(singular, plural)
	if common == singular || !strings.HasSuffix(plural, "s") {
		return common
	}
	rest := strings.TrimPrefix(singular, common)
	ws := words(rest)
	if len(ws) == 0 {
		return common
	}
	candidate := common + ws[0]
	if strings.HasPrefix(plural, candidate+"s") ||
		strings.HasPrefix(plural, candidate+"es") ||
		(strings.HasSuffix(candidate, "y") && strings.HasPrefix(plural, strings.TrimSuffix(candidate, "y")+"ies")) {
		return candidate
	}
	return common
}
func enumPrefix(parent string, cases []Enumerator) string {
	var eligible []string
	available := false
	for _, enumerator := range cases {
		if enumerator.SwiftName == "" && !enumerator.Deprecated && !enumerator.Unavailable {
			available = true
		}
	}
	for _, enumerator := range cases {
		if enumerator.SwiftName != "" || (available && (enumerator.Deprecated || enumerator.Unavailable)) {
			continue
		}
		eligible = append(eligible, enumerator.Name)
	}
	if len(eligible) == 0 {
		return ""
	}
	prefix := eligible[0]
	for _, n := range eligible[1:] {
		prefix = commonWordPrefix(prefix, n)
	}
	if prefix == "" {
		return ""
	}
	check := prefix
	delta := 0
	if check[0] == 'k' && (len(check) == 1 || upper(check[1])) {
		check = check[1:]
		delta = 1
	}
	common := commonPluralPrefix(check, parent)
	if len(common) < len(check) && check[len(common)] == '_' {
		delta++
	}
	return prefix[:len(common)+delta]
}
