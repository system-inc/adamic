package flow

import "testing"

func TestFlowTypedArraySortUint8(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/typed_arrays_sort_uint8array.a")
}

func TestFlowTypedArraySortUint16(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/typed_arrays_sort_uint16array.a")
}

func TestFlowTypedArraySortInt32(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/typed_arrays_sort_int32array.a")
}

func TestFlowTypedArraySortFloat64(test *testing.T) {
	test.Parallel()
	beginFlowUnit(test)
	checkAllFlowProgram(test, "../oracle/testdata/typed_arrays_sort_float64array.a")
}
