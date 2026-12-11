package naming

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type fixture struct {
	Declaration Declaration `json:"declaration"`
	Swift       string      `json:"swift"`
	Adamic      string      `json:"adamic"`
	Module      string      `json:"module"`
	Source      string      `json:"source"`
}

func fixtures(test *testing.T) []fixture {
	test.Helper()
	data, readError := os.ReadFile("testdata/declarations.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var result []fixture
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&result); decodeError != nil {
		test.Fatal(decodeError)
	}
	return result
}
func TestDocumentationFixtures(test *testing.T) {
	test.Parallel()
	rows := fixtures(test)
	if len(rows) < 150 {
		test.Fatalf("only %d documentation fixtures", len(rows))
	}
	frameworks := map[string]int{}
	for _, row := range rows {
		frameworks[row.Declaration.Framework]++
		test.Run(Identity(row.Declaration), func(test *testing.T) {
			test.Parallel()
			if !strings.HasPrefix(row.Source, "https://developer.apple.com/documentation/") {
				test.Fatal("missing Apple documentation provenance")
			}
			got, nameError := Name(row.Declaration)
			if nameError != nil {
				test.Fatal(nameError)
			}
			if got.SwiftName != row.Swift {
				test.Errorf("Swift got %q want %q (oracle %s)", got.SwiftName, row.Swift, row.Source)
			}
			if got.Name != row.Adamic {
				test.Errorf("Adamic got %q want %q", got.Name, row.Adamic)
			}
			if got.Module != row.Module {
				test.Errorf("module got %q want %q", got.Module, row.Module)
			}
			if got.Original != row.Declaration.Name {
				test.Error("original spelling was lost")
			}
		})
	}
	for _, framework := range []string{"AppKit", "Foundation", "UIKit", "CoreGraphics"} {
		if frameworks[framework] < 10 {
			test.Errorf("too few %s fixtures: %d", framework, frameworks[framework])
		}
	}
}
func TestFixtureBijection(test *testing.T) {
	test.Parallel()
	var declarations []Declaration
	for _, fixture := range fixtures(test) {
		declarations = append(declarations, fixture.Declaration)
	}
	surface, buildError := Build(declarations)
	if buildError != nil {
		test.Fatal(buildError)
	}
	if len(surface.Forward) != len(declarations) || len(surface.Reverse) != len(declarations) {
		test.Fatal("surface is not bijective")
	}
	for _, declaration := range declarations {
		id := Identity(declaration)
		out := surface.Forward[id]
		if surface.Reverse[ExportKey(declaration, out)] != id {
			test.Fatalf("cannot reverse %s", id)
		}
	}
	for left, right := 0, len(declarations)-1; left < right; left, right = left+1, right-1 {
		declarations[left], declarations[right] = declarations[right], declarations[left]
	}
	reversed, buildError := Build(declarations)
	if buildError != nil || !reflect.DeepEqual(surface, reversed) {
		test.Fatal("input order changed the surface", buildError)
	}
}
func TestCollisionsAreRejected(test *testing.T) {
	test.Parallel()
	cases := map[string][]Declaration{
		"two enum prefixes": {
			{
				Kind:            OptionConstant,
				Name:            "NSFirstStatusReady",
				Parent:          "NSFirstStatus",
				ParentSwiftName: "NSWindow.Status",
				Framework:       "AppKit",
				Enumerators:     []Enumerator{{Name: "NSFirstStatusReady"}, {Name: "NSFirstStatusWaiting"}},
			},
			{
				Kind:            OptionConstant,
				Name:            "NSSecondStatusReady",
				Parent:          "NSSecondStatus",
				ParentSwiftName: "NSWindow.Status",
				Framework:       "AppKit",
				Enumerators:     []Enumerator{{Name: "NSSecondStatusReady"}, {Name: "NSSecondStatusWaiting"}},
			},
		},
		"property and method": {
			{Kind: Property, Name: "reload", Parent: "NSWindow", Framework: "AppKit"},
			{Kind: InstanceMethod, Name: "reload", Parent: "NSWindow", Framework: "AppKit"},
		},
		"overloads of one shape": {
			{
				Kind:       InstanceMethod,
				Name:       "showText:",
				Parent:     "NSWindow",
				Framework:  "AppKit",
				Parameters: []Parameter{{Name: "text", Type: Type{Spelling: "NSString *", Nullability: Nonnull}}},
				SwiftName:  "show(_:)",
			},
			{
				Kind:       InstanceMethod,
				Name:       "showMessage:",
				Parent:     "NSWindow",
				Framework:  "AppKit",
				Parameters: []Parameter{{Name: "message", Type: Type{Spelling: "NSString *", Nullability: Nonnull}}},
				SwiftName:  "show(_:)",
			},
		},
		"normalization": {
			{Kind: Property, Name: "contentRect", Parent: "NSWindow", Framework: "AppKit"},
			{Kind: Property, Name: "contentRectangle", Parent: "NSWindow", Framework: "AppKit"},
		},
		"module export": {
			{Kind: Class, Name: "NSURLSession", Framework: "Foundation"},
			{Kind: Class, Name: "URLSession", Framework: "Foundation"},
		},
		"duplicate original": {
			{Kind: Class, Name: "NSWindow", Framework: "AppKit"},
			{Kind: Class, Name: "NSWindow", Framework: "AppKit"},
		},
	}
	for name, ds := range cases {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			if _, buildError := Build(ds); buildError == nil {
				test.Fatal("collision accepted")
			}
			ds[0], ds[1] = ds[1], ds[0]
			if _, buildError := Build(ds); buildError == nil {
				test.Fatal("reversed collision accepted")
			}
		})
	}
	// A class and its instances are two namespaces, and overloads of different shapes are told apart
	// by a call's arguments.
	if _, buildError := Build([]Declaration{
		{Kind: ClassMethod, Name: "reload", Parent: "NSWindow", Framework: "AppKit"},
		{Kind: InstanceMethod, Name: "reload", Parent: "NSWindow", Framework: "AppKit"},
		{
			Kind:       InstanceMethod,
			Name:       "showText:",
			Parent:     "NSWindow",
			Framework:  "AppKit",
			Parameters: []Parameter{{Name: "text", Type: Type{Spelling: "NSString *", Nullability: Nonnull}}},
			SwiftName:  "show(_:)",
		},
		{
			Kind:       InstanceMethod,
			Name:       "showCount:",
			Parent:     "NSWindow",
			Framework:  "AppKit",
			Parameters: []Parameter{{Name: "count", Type: Type{Spelling: "NSInteger", Nullability: Nonnull}}},
			SwiftName:  "show(_:)",
		},
	}); buildError != nil {
		test.Fatal(buildError)
	}
	// Identical words in different frameworks and different owning types are safe.
	_, buildError := Build([]Declaration{
		{Kind: Class, Name: "NSView", Framework: "AppKit"},
		{Kind: Class, Name: "UIView", Framework: "UIKit"},
		{Kind: Property, Name: "title", Parent: "NSWindow", Framework: "AppKit"},
		{Kind: Property, Name: "title", Parent: "NSMenu", Framework: "AppKit"},
	})
	if buildError != nil {
		test.Fatal(buildError)
	}
}
func TestArgumentLayout(test *testing.T) {
	test.Parallel()
	for _, fixture := range fixtures(test) {
		declaration := fixture.Declaration
		if declaration.Name != "setFrame:display:animate:" &&
			declaration.Name != "dataTaskWithURL:completionHandler:" &&
			declaration.Name != "dismissViewControllerAnimated:completion:" {
			continue
		}
		out, nameError := Name(declaration)
		if nameError != nil {
			test.Fatal(nameError)
		}
		var positional []int
		var options []string
		for _, argument := range out.Arguments.Positional {
			positional = append(positional, argument.Index)
		}
		for _, option := range out.Arguments.Options {
			options = append(options, option.Name)
		}
		wantPositional := []int(nil)
		wantOptions := []string{"with", "completionHandler"}
		if declaration.Name == "setFrame:display:animate:" {
			wantPositional = []int{0}
			wantOptions = []string{"display", "animate"}
		}
		if declaration.Name == "dismissViewControllerAnimated:completion:" {
			wantOptions = []string{"animated", "completion"}
		}
		if !reflect.DeepEqual(positional, wantPositional) || !reflect.DeepEqual(options, wantOptions) {
			test.Fatalf("%s layout %v %v", declaration.Name, positional, options)
		}
		all := append(append([]Argument{}, out.Arguments.Positional...), out.Arguments.Options...)
		for index, argument := range all {
			if argument.Index != index {
				test.Fatal("marshalling reordered arguments")
			}
		}
	}
	constructor := Declaration{
		Kind:      InstanceMethod,
		Name:      "initWithContentRect:styleMask:backing:defer:",
		Parent:    "NSWindow",
		Framework: "AppKit",
		Parameters: []Parameter{
			{Name: "contentRect", Type: Type{Spelling: "NSRect"}},
			{Name: "styleMask", Type: Type{Spelling: "NSWindowStyleMask", OptionCases: []string{"Titled", "Closable"}}},
			{Name: "backing", Type: Type{Spelling: "NSBackingStoreType"}},
			{Name: "defer", Type: Type{Spelling: "BOOL"}},
		},
		Result: Type{Spelling: "instancetype", Nullability: Nonnull},
	}
	out, nameError := Name(constructor)
	if nameError != nil {
		test.Fatal(nameError)
	}
	if out.Name != "constructor" ||
		out.SwiftName != "NSWindow.init(contentRect:styleMask:backing:defer:)" ||
		!out.Arguments.Constructor ||
		len(out.Arguments.Positional) != 0 {
		test.Fatalf("constructor: %#v", out)
	}
	if out.Arguments.Options[0].Name != "contentRectangle" ||
		out.Arguments.Options[1].Type != "readonly ('Titled' | 'Closable')[]" ||
		out.Type != "Window" {
		test.Fatalf("constructor: %#v", out)
	}
	explicit := Declaration{
		Kind:      InstanceMethod,
		Name:      "consumeURL:options:",
		Parent:    "NSWindow",
		Framework: "AppKit",
		SwiftName: "consume(_:options:)",
		Parameters: []Parameter{
			{Name: "URL", Type: Type{Spelling: "NSURL *", Nullability: Nonnull, Object: true}},
			{Name: "options", Type: Type{Spelling: "NSUInteger"}},
		},
	}
	out, nameError = Name(explicit)
	if nameError != nil {
		test.Fatal(nameError)
	}
	if out.Name != "consume" ||
		out.Arguments.Positional[0].Name != "url" ||
		out.Arguments.Options[0].Name != "options" {
		test.Fatal(out)
	}
}
func TestTypeMapping(test *testing.T) {
	test.Parallel()
	for _, tt := range []struct {
		input Type
		want  string
	}{
		{Type{Spelling: "id"}, "unknown | null"},
		{Type{Spelling: "CGFloat"}, "number"},
		{Type{Spelling: "NSInteger"}, "number"},
		{Type{Spelling: "NSUInteger"}, "number"},
		{Type{Spelling: "double"}, "number"},
		{Type{Spelling: "float"}, "number"},
		{Type{Spelling: "BOOL"}, "boolean"},
		{Type{Spelling: "NSString *"}, "string | null"},
		{Type{Spelling: "NSString *", Nullability: Nullable}, "string | null"},
		{Type{Spelling: "NSString *", Nullability: Nonnull}, "string"},
		{Type{Spelling: "NSURL *", Nullability: Nonnull, Object: true}, "Url"},
		{Type{Spelling: "NSHTTPURLResponse *", Object: true}, "HttpUrlResponse | null"},
		{Type{Spelling: "CGRect"}, "Rectangle"},
		{Type{Spelling: "CGColorRef", Reference: true}, "ColorRef | null"},
		{
			Type{Spelling: "void (^)(void)", Function: &FunctionType{Result: Type{Spelling: "void"}}},
			"(() => void) | null",
		},
		{
			Type{Spelling: "NSWindowStyleMask", OptionCases: []string{"Titled", "Closable"}},
			"readonly ('Titled' | 'Closable')[]",
		},
	} {
		got, mapTypeError := MapType(tt.input)
		if mapTypeError != nil || got != tt.want {
			test.Errorf("%#v = %q, %v want %q", tt.input, got, mapTypeError, tt.want)
		}
	}
	for _, bad := range []Type{
		{Spelling: "char **"},
		{Spelling: "CGFloat *"},
		{Spelling: "NSRect *"},
		{Spelling: "void *"},
		{Spelling: "BOOL", Nullability: "maybe"},
		{Spelling: "Mask", OptionCases: []string{"URL", "Url"}},
	} {
		if _, mapTypeError := MapType(bad); mapTypeError == nil {
			test.Errorf("unsupported type accepted %#v", bad)
		}
	}
}
func TestNamesAndWordBoundaries(test *testing.T) {
	test.Parallel()
	for _, tt := range []struct {
		input, want string
		pascal      bool
	}{
		{"NSWindow", "Window", true},
		{"URLSession", "UrlSession", true},
		{"JSONDecoder", "JsonDecoder", true},
		{"NSURL", "Url", true},
		{"HTTPURLResponse", "HttpUrlResponse", true},
		{"identifier", "identifier", false},
		{"taskID", "taskIdentifier", false},
		{"contentRect", "contentRectangle", false},
		{"max", "max", false},
		{"min", "min", false},
		{"index", "index", false},
		{"CAAnimation", "Animation", true},
		{"AVPlayer", "Player", true},
		{"CFRunLoop", "RunLoop", true},
		{"URLIsValid", "urlIsValid", false},
		{"NSNotFound", "NotFound", true},
	} {
		if got := normalize(tt.input, tt.pascal); got != tt.want {
			test.Errorf("%s = %s want %s", tt.input, got, tt.want)
		}
	}
	if got := commonWordPrefix("NSFooBar", "NSFooBas"); got != "NSFoo" {
		test.Fatal(got)
	}
	if got := enumPrefix(
		"NSStatus",
		[]Enumerator{{Name: "NSStatusReady"}, {Name: "NSStatusReallyReady"}},
	); got != "NSStatus" {
		test.Fatal(got)
	}
	if got := enumPrefix("NSStatus", []Enumerator{{Name: "NSStatusReady"}}); got != "NSStatus" {
		test.Fatal("singleton ate case", got)
	}
}
func TestErrorsAndMetadata(test *testing.T) {
	test.Parallel()
	good := Declaration{
		Kind:      Property,
		Name:      "hidden",
		Parent:    "UIView",
		Framework: "UIKit",
		Getter:    "isHidden",
		Setter:    "setHidden:",
		Result:    Type{Spelling: "BOOL"},
	}
	out, nameError := Name(good)
	if nameError != nil || out.Name != "isHidden" || out.Getter != "isHidden" || out.Setter != "setHidden:" {
		test.Fatal(out, nameError)
	}
	refined := Declaration{
		Kind:            InstanceMethod,
		Name:            "readValue",
		Parent:          "NSWindow",
		Framework:       "AppKit",
		RefinedForSwift: true,
	}
	out, nameError = Name(refined)
	if nameError != nil ||
		!out.RefinedForSwift ||
		out.SwiftName != "NSWindow.__readValue()" ||
		out.Name != "readValue" {
		test.Fatal(out, nameError)
	}
	for _, bad := range []Declaration{
		{Kind: EnumConstant, Name: "NSStatusUnknown", Parent: "NSStatus", Framework: "Foundation", SwiftName: "_"},
		{Kind: "oops", Name: "x", Framework: "AppKit"}, {Kind: Class, Name: "NSWindow", Framework: "../appkit"},
		{Kind: InstanceMethod, Name: "setFrame:", Parent: "NSWindow", Framework: "AppKit"},
		{
			Kind:       InstanceMethod,
			Name:       ":",
			Parent:     "NSWindow",
			Framework:  "AppKit",
			Parameters: []Parameter{{Type: Type{Spelling: "BOOL"}}},
		},
		{Kind: EnumConstant, Name: "NSFooReady", Parent: "NSFoo", Framework: "Foundation"},
		{
			Kind:       InstanceMethod,
			Name:       "x:",
			Parent:     "NSWindow",
			Framework:  "AppKit",
			SwiftName:  "x(_:_:)",
			Parameters: []Parameter{{Type: Type{Spelling: "BOOL"}}},
		},
		{
			Kind:       InstanceMethod,
			Name:       "x:y:",
			Parent:     "NSWindow",
			Framework:  "AppKit",
			SwiftName:  "x(_:_:)",
			Parameters: []Parameter{{Type: Type{Spelling: "BOOL"}}, {Type: Type{Spelling: "BOOL"}}},
		},
		{Kind: Property, Name: "title", Framework: "AppKit"},
	} {
		if _, nameError := Name(bad); nameError == nil {
			test.Errorf("bad declaration accepted %#v", bad)
		}
	}
}

func TestPortSafeguards(test *testing.T) {
	test.Parallel()
	for _, tt := range []struct {
		name, typeSpelling, role, want string
		properties                     []string
	}{
		{"setObject", "NSObject", "base", "setObject", nil},
		{"addOperation", "NSOperation", "base", "addOperation", []string{"operations"}},
		{"insertObject", "NSObject", "base", "insert", nil},
		{"atIndex", "Int", "subsequent", "at", nil},
		{"Object", "NSObject", "first", "", nil},
		{"Object", "NSObject", "subsequent", "Object", nil},
		{"withError", "NSError", "subsequent", "withError", nil},
		{"withIndices", "NSIndexSet", "subsequent", "with", nil},
		{"usingObjectValue", "AnyObject", "subsequent", "using", nil},
	} {
		if got := trailing(tt.name, omissionType{name: tt.typeSpelling}, tt.role, tt.properties); got != tt.want {
			test.Errorf("trailing %s: %s want %s", tt.name, got, tt.want)
		}
	}
	for _, tt := range []struct {
		name                   string
		omitted                omissionType
		parameter, base, label string
	}{
		{"dismissAnimated", omissionType{name: "Bool", boolean: true}, "animated", "dismiss", "animated"},
		{"setObjectForKey", omissionType{name: "AnyObject"}, "object", "setObjectForKey", ""},
		{"makeKeyAndOrderFront", omissionType{name: "AnyObject"}, "sender", "makeKeyAndOrderFront", ""},
		{"moveToX", omissionType{name: "CGFloat"}, "x", "moveTo", "X"},
		{"dataTaskWithURL", omissionType{name: "NSURL"}, "url", "dataTask", "WithURL"},
		{"performWithBlock", omissionType{name: "Block", function: true}, "block", "perform", "Block"},
		{"copyWithZone", omissionType{name: "NSZone"}, "zone", "copy", "WithZone"},
		{"plugIn", omissionType{name: "NSObject"}, "object", "plugIn", ""},
		{"convertToBacking", omissionType{name: "NSRect"}, "rect", "convertToBacking", ""},
	} {
		base, label := splitBase(tt.name, tt.omitted, tt.parameter)
		if base != tt.base || label != tt.label {
			test.Errorf("split %s: %s %s want %s %s", tt.name, base, label, tt.base, tt.label)
		}
	}
	if got := trailing(
		"withViews",
		omissionType{name: "NSArray", element: "NSView"},
		"subsequent",
		nil,
	); got != "with" {
		test.Fatal("collection element omission", got)
	}
	if got := commonPluralPrefix("NSCategory", "NSCategories"); got != "NSCategory" {
		test.Fatal("plural prefix", got)
	}
	if got := enumPrefix("CGLineCap", []Enumerator{
		{Name: "kCGLineCapButt"},
		{Name: "kCGLineCapRound"},
		{Name: "AnOldName", Deprecated: true},
		{Name: "Custom", SwiftName: "custom"},
	}); got != "kCGLineCap" {
		test.Fatal("available enum prefix", got)
	}
	if got := enumPrefix(
		"CGLineCap",
		[]Enumerator{{Name: "CGLineCap_Butt"}, {Name: "CGLineCap_Round"}},
	); got != "CGLineCap_" {
		test.Fatal("underscore prefix", got)
	}
	declaration := Declaration{Kind: Category, Name: "Drawing", Parent: "NSView", Framework: "AppKit"}
	out, nameError := Name(declaration)
	if nameError != nil || out.Name != "Drawing" || out.Module != "apple/appkit/view" {
		test.Fatal(out, nameError)
	}
	declaration = Declaration{
		Kind:             InstanceMethod,
		Name:             "title",
		Parent:           "NSWindow",
		Framework:        "AppKit",
		AccessorProperty: "title",
	}
	if _, buildError := Build([]Declaration{declaration}); buildError == nil {
		test.Fatal("raw accessor emitted as independent member")
	}
	declaration = Declaration{
		Kind:      ClassMethod,
		Name:      "colorWithRed:green:blue:alpha:",
		Parent:    "UIColor",
		Framework: "UIKit",
		Result: Type{
			Spelling:    "UIColor *",
			Object:      true,
			Nullability: Nonnull,
		},
		Parameters: []Parameter{
			{Type: Type{Spelling: "CGFloat"}},
			{Type: Type{Spelling: "CGFloat"}},
			{Type: Type{Spelling: "CGFloat"}},
			{Type: Type{Spelling: "CGFloat"}},
		},
	}
	out, nameError = Name(declaration)
	if nameError != nil || out.SwiftName != "UIColor.init(red:green:blue:alpha:)" || !out.Arguments.Constructor {
		test.Fatal(out, nameError)
	}
	declaration = Declaration{Kind: Class, Name: "NSGeometry", Framework: "AppKit", SwiftName: "NSWindow.Geometry"}
	out, nameError = Name(declaration)
	if nameError != nil || out.Module != "apple/appkit/window" || out.Name != "Geometry" {
		test.Fatal(out, nameError)
	}
}

func TestGlobalNameBijection(test *testing.T) {
	test.Parallel()
	pairs := map[string]string{
		"NSError":      "FoundationError",
		"NSDate":       "FoundationDate",
		"NSString":     "FoundationString",
		"NSNumber":     "FoundationNumber",
		"NSArray":      "FoundationArray",
		"NSSet":        "FoundationSet",
		"NSDictionary": "FoundationDictionary",
		"NSObject":     "FoundationObject",
		"NSProxy":      "FoundationProxy",
	}
	var declarations []Declaration
	for original, want := range pairs {
		declaration := Declaration{Kind: Class, Name: original, Framework: "Foundation"}
		output, nameError := Name(declaration)
		if nameError != nil || output.Name != want || !strings.HasSuffix(output.Module, "/"+kebab(want)) {
			test.Fatalf("%s: %#v %v", original, output, nameError)
		}
		declarations = append(declarations, declaration)
	}
	surface, buildError := Build(declarations)
	if buildError != nil || len(surface.Reverse) != len(pairs) {
		test.Fatal("global surface is not bijective", buildError)
	}
	for _, declaration := range declarations {
		output := surface.Forward[Identity(declaration)]
		if surface.Reverse[ExportKey(declaration, output)] != Identity(declaration) {
			test.Fatal("global reverse lookup lost", declaration)
		}
	}
	if _, buildError := Build([]Declaration{
		{Kind: Class, Name: "NSError", Framework: "Foundation"},
		{Kind: Class, Name: "FoundationError", Framework: "Foundation"},
	}); buildError == nil {
		test.Fatal("prefixed global collision accepted")
	}
	data, readError := os.ReadFile("testdata/es2024-globals.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var globals []string
	if decodeError := json.Unmarshal(data, &globals); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(globals) != 194 {
		test.Fatal("global audit incomplete")
	}
	for _, global := range globals {
		if got := typeName(global, "Foundation"); got != "Foundation"+normalize(global, true) {
			test.Errorf("unreserved global %s: %s", global, got)
		}
	}
	got, mapTypeError := MapType(
		Type{Spelling: "NSError *", Object: true, Nullability: Nonnull, Framework: "Foundation"},
	)
	if mapTypeError != nil || got != "FoundationError" {
		test.Fatal(got, mapTypeError)
	}
}

func TestEs2024GlobalAudit(test *testing.T) {
	test.Parallel()
	// The ES2024 library declarations are typescript_go's, inside the cohere checkout.
	// Reads: libraries/cohere
	libraries := filepath.Join(
		"..",
		"..",
		"..",
		"..",
		"libraries",
		"cohere",
		"libraries",
		"typescript_go",
		"tsc",
		"internal",
		"bundled",
		"libs",
	)
	reference := regexp.MustCompile(`<reference lib="([^"]+)"`)
	declaration := regexp.MustCompile(
		`(?m)^(?:declare\s+)?(?:var|const|function|class|interface|type|namespace)\s+([A-Za-z_$][\w$]*)`,
	)
	seen := map[string]bool{}
	names := map[string]bool{}
	var visit func(string)
	visit = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		source, readError := os.ReadFile(filepath.Join(libraries, "lib."+name+".d.ts"))
		if readError != nil {
			test.Fatal(readError)
		}
		for _, match := range reference.FindAllSubmatch(source, -1) {
			visit(string(match[1]))
		}
		for _, match := range declaration.FindAllSubmatch(source, -1) {
			names[string(match[1])] = true
		}
	}
	visit("es2024")
	actual := []string{}
	for name := range names {
		actual = append(actual, name)
	}
	sort.Strings(actual)
	source, readError := os.ReadFile("testdata/es2024-globals.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var expected []string
	if decodeError := json.Unmarshal(source, &expected); decodeError != nil {
		test.Fatal(decodeError)
	}
	if !reflect.DeepEqual(actual, expected) {
		test.Fatalf("pinned ECMAScript globals changed: got %v want %v", actual, expected)
	}
}
