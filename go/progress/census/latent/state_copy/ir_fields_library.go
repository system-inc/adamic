package main

// irLibraryFields are the fields of the IR's library calls: arrays, maps, sets, weak collections, regular
// expressions, JSON, strings, numbers, Node, typed arrays and the other host and built-in operations.
var irLibraryFields = map[string]irFieldPolicy{
	"ArrayConcat.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayConcat.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayConcat.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayConcat.Others": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayConcat.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayFill.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayFill.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayFill.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayFill.Length": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayFill.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayFill.Start": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayFill.End": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayFill.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayFill.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayFrom.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayFrom.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayFrom.CallbackType": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayFrom.Length": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayFrom.Callback": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayFrom.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayFrom.First": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayIndex.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayIndex.Index": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayIndex.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayIndex.Relative": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayIndex.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayIsArray.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayJoin.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayJoin.Separator": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayJoin.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayJoin.Depth": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayLiteral.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayLiteral.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayLiteral.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayLiteral.Elements": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayLiteral.Spread": {
		"[]bool",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayLiteral.Metadata": {
		"[]Field",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayMap.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayMap.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayMap.CallbackType": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayMap.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayMap.Callback": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayMap.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayMap.Result": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayMap.ElementCheck": {
		"*ViewElementCheck",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayOfScalars.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayPop.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayPop.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayPush.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayPush.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayPush.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayPush.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayReduce.CallbackType": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayReduce.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayReduce.Callback": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayReduce.Initial": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayReduce.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayReduce.Result": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayReduce.ElementCheck": {
		"*ViewElementCheck",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayReduce.InitialTypeId": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayReduce.ArrayTypeId": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayReverse.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySearch.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySearch.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySearch.From": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySearch.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySearch.Includes": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySearch.Last": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySlice.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySlice.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySlice.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySlice.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySlice.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySort.CallbackType": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySort.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySort.Comparator": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySort.Callback": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySort.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySplice.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySplice.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySplice.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySplice.Start": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySplice.Count": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySplice.Items": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArraySplice.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArraySplice.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayVisit.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.SearchNull": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.SearchFirst": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.SearchUndefined": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.SearchElementName": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.CallbackType": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.Method": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayVisit.Callback": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArrayVisit.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ArrayVisit.ElementCheck": {
		"*ViewElementCheck",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"BooleanToString.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CharacterCodeAt.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CharacterCodeAt.Index": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CodePoints.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CollectionIterator.Collection": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CollectionIterator.Part": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CollectionIterator.Key": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CollectionIterator.Value": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CollectionIterator.PairGraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CollectionIterator.Set": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ErrorToString.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"FileStatus.Path": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"GeneratorDone.Generator": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"GeneratorNext.Generator": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"GeneratorNext.Functions": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"GeneratorNext.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"IntlCollatorCompareValue.Collator": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IntlCollatorNew.Locale": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IsCollectionIterator.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IsGenerator.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IsMapOrSet.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IsRegExpGroups.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IteratorNext.Iterator": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IteratorNext.Function": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"IteratorNext.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"IteratorNext.Collection": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"IteratorNext.Site": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecode.Text": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonDecode.Schema": {
		"JsonDecodeSchema",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonDecodeField.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeField.NameUnits": {
		"[]uint16",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonDecodeField.Node": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeField.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeNode.Kind": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeNode.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeNode.Expected": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeNode.Literal": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeNode.LiteralUnits": {
		"[]uint16",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonDecodeNode.NumberText": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeNode.Number": {
		"float64",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeNode.Boolean": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeNode.Children": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonDecodeNode.Fields": {
		"[]JsonDecodeField",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonDecodeNode.DiscriminantUnits": {
		"[]uint16",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonDecodeNode.Discriminant": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonDecodeSchema.Nodes": {
		"[]JsonDecodeNode",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonDecodeSchema.Root": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonEncode.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonEncode.Schema": {
		"JsonDecodeSchema",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonField.Name": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonField.Slot": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonField.Schema": {
		"*JsonSchema",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonSchema.Kind": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JsonSchema.Element": {
		"*JsonSchema",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonSchema.Fields": {
		"[]JsonField",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonStringify.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonStringify.Schema": {
		"*JsonSchema",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonStringify.Replacer": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonStringify.ReplacerSchema": {
		"*JsonSchema",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonStringify.Space": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"JsonStringify.SpaceSchema": {
		"*JsonSchema",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Length.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Length.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"LibraryGlobal.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapClear.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapDelete.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapDelete.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapDelete.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapEntries.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapEntries.PairGraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapEntries.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapEntries.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapEntries.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapEntries.ValueType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapForEach.CallbackType": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapForEach.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapForEach.Callback": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapForEach.Key": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapForEach.Value": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapForEach.Set": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapForEach.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapGet.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapGet.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapGet.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapGet.ValueType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapHas.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapHas.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapHas.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapKeys.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapKeys.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapKeys.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapKeys.Key": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapNew.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapNew.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapNew.Key": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapNew.Value": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapNew.Entries": {
		"[][2]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapNew.Pairs": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapSet.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapSet.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapSet.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapSet.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapSet.ValueType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapSet.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapSize.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapValues.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapValues.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MapValues.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MapValues.Value": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MathCall.Function": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MathCall.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MathCall.Spread": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MaybeToString.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"NodeBufferCall.Function": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NodeBufferCall.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"NodeBufferCall.Encoding": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NodeBufferCall.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NodeFsFile.Operation": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NodeFsFile.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"NodeFsFile.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NodeFsFile.CallbackType": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NodeHostCall.Module": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NodeHostCall.Member": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NodeHostCall.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"NodeHostCall.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NodeHostCall.Throws": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NumberCall.Function": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NumberCall.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"NumberConstant.Value": {
		"float64",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NumberFormat.Method": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NumberFormat.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"NumberFormat.Argument": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"NumberToString.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ObjectKeys.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ParallelMap.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ParallelMap.Moved": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ParallelMap.Items": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ParallelMap.Work": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ParallelMap.Shared": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ParallelMap.Result": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ProcessCall.Operation": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ProcessCall.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ProcessCall.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PromiseValue.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"PromiseValue.Reject": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ReadBinaryFile.Path": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ReadDirectory.Path": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ReadTextFile.Path": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpCall.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpCall.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpCall.Method": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpCall.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpCall.Replacement": {
		"*RegExpReplacement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpGroup.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpGroup.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpGroup.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpGroup.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpNew.Index": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpNew.Source": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpNew.Flags": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpNew.Wildcard": {
		"bool",
		copiedIr,
		"scalar constructor kind copied by assignment",
	},
	"RegExpNew.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpProgram.Pattern": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpProgram.Flags": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpProgram.Declarations": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpProperty.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpProperty.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpProperty.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpProperty.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpReplacement.Groups": {
		"[]RegExpReplacementGroup",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpReplacement.Parameters": {
		"[]Type",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpReplacement.Kinds": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RegExpReplacement.RestKind": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpReplacement.Rest": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpReplacement.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpReplacementGroup.Argument": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpReplacementGroup.Rest": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpReplacementGroup.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RegExpReplacementGroup.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetAdd.Set": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetAdd.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetAdd.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetAdd.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetNew.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetNew.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetNew.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetNew.Values": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetValues.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetValues.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetValues.Set": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetValues.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"StringCall.Method": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"StringCall.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"StringCall.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"StringConstant.Index": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"StringFromCodes.Codes": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"StringFromCodes.CodePoints": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"StringFromCodes.Spread": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"StringIndex.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"StringIndex.Index": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"StringIterator.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"StringLength.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"StringLength.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ToFixed.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ToFixed.Digits": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Trim.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypedArrayFill.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypedArrayFill.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypedArrayNew.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"TypedArrayNew.Source": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypedArrayNew.FromArray": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"TypedArraySet.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypedArraySet.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypedArraySort.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypedArraySubarray.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypedArraySubarray.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"UnionToString.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Utf8At.Text": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Utf8At.Index": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Utf8Length.Text": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakCollectionNew.Key": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakCollectionNew.Value": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakCollectionNew.Set": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakCollectionHas.Collection": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakCollectionHas.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakCollectionHas.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakCollectionDelete.Collection": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakCollectionDelete.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakCollectionDelete.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakMapGet.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakMapGet.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakMapGet.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakMapGet.ValueType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakMapSet.Map": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakMapSet.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakMapSet.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakMapSet.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakMapSet.ValueType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakMapSet.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakOf.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakSetAdd.Set": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakSetAdd.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakSetAdd.KeyType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakTarget.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WeakTarget.To": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WeakTarget.Present": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WriteTextFile.Path": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"WriteTextFile.Text": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
}
