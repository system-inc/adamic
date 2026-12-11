package naming

import (
	"fmt"
	"slices"
	"strings"
)

// This file ports the synchronous Swift 3 naming transformations from
// swift/lib/Basic/StringExtras.cpp (omitNeedlessWords and its helpers),
// swift/lib/ClangImporter/ImportName.cpp (selector/initializer labels), and
// swift/lib/ClangImporter/ImportEnumInfo.cpp (common word/plural prefix),
// commit f79ab15f11ffea6cad859da22b17da6cd9252167 (`swift-6.0-RELEASE`).
// Copyright (c) 2014 - 2017 Apple Inc. and the Swift project authors.
// `Apache-2.0 WITH Swift-exception`; see THIRD_PARTY_NOTICES.md.
// Modified: LLVM ranges become Go word slices; clang facts are supplied by the
// caller. Async/error/overlay rewriting is outside this synchronous layer.

type omissionType struct {
	name, element                      string
	defaultArgument, boolean, function bool
}

func omission(written Type) omissionType {
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(written.Spelling), "*"))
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
		element:  written.Element,
		boolean:  text == "Bool",
		function: written.Function != nil || strings.Contains(text, "(^"),
	}
}
func matchWord(nameWord, typeWord string) bool {
	if len(nameWord) > len(typeWord) || nameWord == "" {
		return false
	}
	if strings.EqualFold(nameWord, typeWord) {
		return true
	}
	if strings.HasSuffix(strings.ToLower(typeWord), strings.ToLower(nameWord)) &&
		!lower(typeWord[len(typeWord)-len(nameWord)]) {
		for index := 0; index < len(nameWord); index++ {
			if lower(typeWord[index]) || typeWord[index] == '_' {
				return false
			}
		}
		return true
	}
	if strings.HasPrefix(strings.ToLower(typeWord), strings.ToLower(nameWord)) {
		for index := len(nameWord); index < len(typeWord); index++ {
			if !digit(typeWord[index]) {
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
func matchLeading(name, typeText string) string {
	nw, tw := words(name), words(typeText)
	if len(nw) == 0 {
		return name
	}
	for typeIndex := len(tw) - 1; typeIndex >= 0; typeIndex-- {
		if matchWord(nw[0], tw[typeIndex]) {
			if len(nw) < len(tw)-typeIndex {
				return name
			}
			for offset := 1; offset < len(tw)-typeIndex; offset++ {
				if !matchWord(nw[offset], tw[typeIndex+offset]) {
					return name
				}
			}
			return strings.Join(nw[len(tw)-typeIndex:], "")
		}
	}
	return name
}

// matchBack returns the first matching word, anchored at the name's end.
func matchBack(name string, omitted omissionType) int {
	nw, tw := words(name), words(omitted.name)
	nameIndex, typeIndex := len(nw)-1, len(tw)-1
	for nameIndex >= 0 && typeIndex >= 0 {
		if matchWord(nw[nameIndex], tw[typeIndex]) {
			nameIndex--
			typeIndex--
			continue
		}
		if (strings.EqualFold(nw[nameIndex], "Indexes") || strings.EqualFold(nw[nameIndex], "Indices")) &&
			tw[typeIndex] == "Set" &&
			typeIndex > 0 &&
			matchWord("Index", tw[typeIndex-1]) {
			nameIndex--
			typeIndex -= 2
			continue
		}
		if strings.EqualFold(nw[nameIndex], "Index") &&
			(matchWord("Int", tw[typeIndex]) || matchWord("Integer", tw[typeIndex])) {
			nameIndex--
			typeIndex--
			continue
		}
		if strings.EqualFold(tw[typeIndex], "Object") &&
			strings.EqualFold(nw[nameIndex], "Value") &&
			nameIndex > 0 &&
			strings.EqualFold(nw[nameIndex-1], "Object") {
			nameIndex -= 2
			typeIndex--
			continue
		}
		if omitted.element != "" && len(nw[nameIndex]) > 2 && strings.HasSuffix(nw[nameIndex], "s") {
			shortened := strings.TrimSuffix(strings.Join(nw[:nameIndex+1], ""), "s")
			next := trailing(shortened, omissionType{name: omitted.element}, "partial", nil)
			if next != shortened {
				nameIndex = len(words(next)) - 1
				continue
			}
		}
		if nameIndex == len(nw)-1 {
			short := skipSuffix(omitted.name)
			if short != omitted.name {
				omitted.name = short
				tw = words(short)
				typeIndex = len(tw) - 1
				continue
			}
		}
		break
	}
	return nameIndex + 1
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
	lowered := swiftLower(text)
	for _, property := range properties {
		if property == lowered ||
			property == lowered+"s" ||
			property == lowered+"es" ||
			(strings.HasSuffix(lowered, "y") && property == strings.TrimSuffix(lowered, "y")+"ies") {
			return true
		}
	}
	return false
}
func trailing(name string, omissionType omissionType, role string, properties []string) string {
	if name == "" || omissionType.name == "" {
		return name
	}
	ws := words(name)
	index := matchBack(name, omissionType)
	if index == len(ws) {
		return name
	}
	if index == 0 {
		if role == "first" || role == "partial" {
			return ""
		}
		return name
	}
	if index == len(ws)-1 && ws[index] == "Error" {
		return name
	}
	previous := speech(ws[index-1])
	if role != "property" {
		if previous == "" {
			return name
		}
		if role == "base" {
			if previous == "preposition" && index == 1 {
				return name
			}
			if previous != "preposition" && propertyMatch(strings.Join(ws[index:], ""), properties) {
				return name
			}
		}
	}
	next := strings.Join(ws[:index], "")
	if (role == "base" || role == "property") && (!memberName(next) || vacuous(next)) {
		return name
	}
	return next
}
func omitSelf(name string, omissionType omissionType, properties []string) string {
	if omissionType.name == "" {
		return name
	}
	omissionType.element = ""
	ws := words(name)
	for end := len(ws); end > 0; end-- {
		index := matchBack(strings.Join(ws[:end], ""), omissionType)
		if index != end {
			if index == 0 ||
				(end == len(ws) && index == end-1 && ws[index] == "Error") ||
				speech(ws[index-1]) != "verb" ||
				propertyMatch(strings.Join(ws[index:end], ""), properties) {
				return name
			}
			next := strings.Join(ws[:index], "") + strings.Join(ws[end:], "")
			if !memberName(next) || vacuous(next) {
				return name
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
	return name
}
func splitBase(name string, omissionType omissionType, parameter string) (string, string) {
	ws := words(name)
	if len(ws) == 0 {
		return name, ""
	}
	if omissionType.boolean && ws[len(ws)-1] == "Animated" {
		return strings.TrimSuffix(name, "Animated"), "animated"
	}
	if ws[0] == "set" || (parameter == "sender" && strings.HasSuffix(omissionType.name, "Object")) {
		return name, ""
	}
	prepositionIndex := -1
	for wordIndex := len(ws) - 1; wordIndex >= 0; wordIndex-- {
		if speech(ws[wordIndex]) == "preposition" {
			prepositionIndex = wordIndex
			break
		}
	}
	if prepositionIndex < 0 {
		return name, ""
	}
	if strings.EqualFold(ws[prepositionIndex], "of") {
		for wordIndex := prepositionIndex - 1; wordIndex >= 0; wordIndex-- {
			if speech(ws[wordIndex]) == "preposition" {
				if !strings.EqualFold(ws[wordIndex], "of") && !strings.EqualFold(ws[wordIndex], "for") {
					prepositionIndex = wordIndex
				}
				break
			}
		}
	}
	pre := strings.ToLower(ws[prepositionIndex])
	before, after := "", ""
	if prepositionIndex > 0 {
		before = strings.ToLower(ws[prepositionIndex-1])
	}
	if prepositionIndex+1 < len(ws) {
		after = strings.ToLower(ws[prepositionIndex+1])
	}
	if (pre == "in" && before == "plug") ||
		(pre == "with" && (after == "error" || after == "no")) ||
		((pre == "to" || pre == "from") && after == "backing") ||
		(pre == "to" && after == "visible") {
		return name, ""
	}
	start := prepositionIndex
	if (before == "compatible" && pre == "with") ||
		(before == "best" && pre == "matching") ||
		(before == "according" && pre == "to") ||
		(before == "bound" && pre == "by") ||
		(before == "separated" && pre == "by") {
		start--
	}
	argumentStart, baseEnd := start, start
	if prepositionIndex+1 == len(ws)-1 &&
		(ws[prepositionIndex+1] == "X" || ws[prepositionIndex+1] == "Y" || ws[prepositionIndex+1] == "Z") {
		argumentStart = prepositionIndex + 1
		baseEnd = prepositionIndex + 1
	}
	if (pre == "with" || pre == "using") && after != "zone" && (omissionType.defaultArgument || omissionType.function) {
		argumentStart = prepositionIndex + 1
		baseEnd = start
	}
	if baseEnd == 0 {
		return name, ""
	}
	base := strings.Join(ws[:baseEnd], "")
	if (!memberName(ws[0]) && baseEnd <= 1) || (vacuous(ws[0]) && baseEnd <= 2) {
		return name, ""
	}
	return base, strings.Join(ws[argumentStart:], "")
}

// omitNeedlessWords returns base and labels with Swift's needless words omitted, labels as a new slice, leaving the
// caller's as they were.
func omitNeedlessWords(base string, labels []string, declaration Declaration) (string, []string) {
	omitted := base
	omittedLabels := slices.Clone(labels)
	context, result := omission(Type{Spelling: declaration.Parent}), omission(declaration.Result)
	if declaration.Result.Spelling == "instancetype" {
		result = context
	}
	same := context.name != "" && context.name == result.name
	if same {
		next := matchLeading(omitted, context.name)
		ws := words(next)
		if len(ws) > 1 && speech(ws[0]) == "preposition" {
			omitted = next
			if ws[0] == "By" && strings.HasSuffix(ws[1], "ing") {
				omitted = strings.Join(ws[1:], "")
			}
		}
	}
	if declaration.Kind != Property {
		omitted = omitSelf(omitted, context, declaration.PropertyNames)
	}
	if len(declaration.Parameters) == 0 {
		if same {
			omitted = trailing(omitted, result, "property", declaration.PropertyNames)
		}
	} else {
		if words(omitted)[0] == "set" {
			omitted = trailing(omitted, context, "property", declaration.PropertyNames)
		}
		first := omission(declaration.Parameters[0].Type)
		first.defaultArgument = declaration.Parameters[0].DefaultArgument
		if omittedLabels[0] == "" {
			omitted, omittedLabels[0] = splitBase(omitted, first, declaration.Parameters[0].Name)
		}
		for index, parameter := range declaration.Parameters {
			omissionType := omission(parameter.Type)
			role := "subsequent"
			if index == 0 && omittedLabels[index] == "" {
				role = "base"
			} else if index == 0 && omitted != "init" && !parameter.DefaultArgument {
				role = "first"
			}
			if role == "base" {
				omitted = trailing(omitted, omissionType, role, declaration.PropertyNames)
			} else {
				omittedLabels[index] = trailing(omittedLabels[index], omissionType, role, nil)
			}
		}
	}
	for index, label := range omittedLabels {
		omittedLabels[index] = swiftLower(label)
	}
	return swiftLower(omitted), omittedLabels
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

func importedType(name, framework string) string {
	if framework == "Foundation" {
		if imported, ok := foundationNames[name]; ok {
			return imported
		}
	}
	return name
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
			arguments := name[left+1 : len(name)-1]
			if arguments != "" {
				if !strings.HasSuffix(arguments, ":") {
					return "", "", nil, fmt.Errorf("invalid Swift labels %q", name)
				}
				labels = strings.Split(strings.TrimSuffix(arguments, ":"), ":")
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
	for _, enumeratorName := range eligible[1:] {
		prefix = commonWordPrefix(prefix, enumeratorName)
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
