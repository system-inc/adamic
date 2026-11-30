"""#jwm9r60: the bitwise runtime variants timed against main, never lands. Run from the repository's root.

A: to_uint32 takes a value inside int64's range through an exact int64 conversion, with no trunc or fmod.
B: A, and the seven operators static inline in adamic.h, so clang sees them at every use.
"""
import sys

variant = sys.argv[1]
bitwise_path = "internal/native_runtime/c/bitwise.c"
header_path = "internal/native_runtime/c/adamic.h"


def replace_once(text, before, after, where):
    if text.count(before) != 1:
        sys.exit(f"{where}: seam not found once: {before[:60]!r}")
    return text.replace(before, after, 1)


slow = """static uint32_t to_uint32(double value) {
	if (!isfinite(value)) {"""
fast = """static uint32_t to_uint32(double value) {
	// Inside int64's range, C converts the truncated value exactly and its low 32 bits are ToUint32's; NaN fails
	// both comparisons and takes the specification's road below.
	if (value > -9223372036854775808.0 && value < 9223372036854775808.0) {
		return (uint32_t)(uint64_t)(int64_t)value;
	}
	if (!isfinite(value)) {"""

bitwise = open(bitwise_path).read()
bitwise = replace_once(bitwise, slow, fast, bitwise_path)

if variant == "C":
    # The fast road inline at every use, the specification's road one cold call away in bitwise.c.
    header = open(header_path).read()
    declarations = """double adamic_bitwise_and(double left, double right);
double adamic_bitwise_or(double left, double right);
double adamic_bitwise_xor(double left, double right);
double adamic_bitwise_not(double value);
double adamic_shift_left(double left, double right);
double adamic_shift_right(double left, double right);
double adamic_shift_right_unsigned(double left, double right);
"""
    inline = """__attribute__((cold, noinline)) uint32_t adamic_to_uint32_slow(double value);
static inline uint32_t adamic_to_uint32_bits(double value) {
	if (__builtin_expect(value > -9223372036854775808.0 && value < 9223372036854775808.0, 1)) {
		return (uint32_t)(uint64_t)(int64_t)value;
	}
	return adamic_to_uint32_slow(value);
}
static inline double adamic_signed_value_bits(uint32_t bits) {
	return bits >= 0x80000000u ? (double)bits - 4294967296.0 : (double)bits;
}
static inline unsigned adamic_shift_count_bits(double count) {
	return (unsigned)(adamic_to_uint32_bits(count) & 31u);
}
static inline double adamic_bitwise_and(double left, double right) { return adamic_signed_value_bits(adamic_to_uint32_bits(left) & adamic_to_uint32_bits(right)); }
static inline double adamic_bitwise_or(double left, double right) { return adamic_signed_value_bits(adamic_to_uint32_bits(left) | adamic_to_uint32_bits(right)); }
static inline double adamic_bitwise_xor(double left, double right) { return adamic_signed_value_bits(adamic_to_uint32_bits(left) ^ adamic_to_uint32_bits(right)); }
static inline double adamic_bitwise_not(double value) { return adamic_signed_value_bits(~adamic_to_uint32_bits(value)); }
static inline double adamic_shift_left(double left, double right) { return adamic_signed_value_bits((uint32_t)(adamic_to_uint32_bits(left) << adamic_shift_count_bits(right))); }
static inline double adamic_shift_right(double left, double right) {
	uint32_t bits = adamic_to_uint32_bits(left);
	unsigned count = adamic_shift_count_bits(right);
	uint32_t shifted = bits >> count;
	if ((bits & 0x80000000u) != 0 && count > 0) { shifted |= ~(UINT32_MAX >> count); }
	return adamic_signed_value_bits(shifted);
}
static inline double adamic_shift_right_unsigned(double left, double right) { return (double)(adamic_to_uint32_bits(left) >> adamic_shift_count_bits(right)); }
"""
    header = replace_once(header, declarations, inline, header_path)
    open(header_path, "w").write(header)
    slow_c = """// The specification's road for a value outside int64's range: NaN and the infinities are 0, anything else
// truncated and taken modulo 2^32.
#include "adamic.h"

#include <math.h>
#include <stdint.h>

uint32_t adamic_to_uint32_slow(double value) {
	if (!isfinite(value)) {
		return 0;
	}
	double modulo = fmod(trunc(value), 4294967296.0);
	if (modulo < 0) {
		modulo += 4294967296.0;
	}
	return (uint32_t)modulo;
}
"""
    open(bitwise_path, "w").write(slow_c)
    print("variant C applied")
    sys.exit(0)
if variant == "A":
    open(bitwise_path, "w").write(bitwise)
elif variant == "B":
    start = bitwise.index("// to_uint32 is ToUint32.")
    body = bitwise[start:]
    body = body.replace("static uint32_t to_uint32", "static inline uint32_t adamic_to_uint32_bits")
    body = body.replace("static double signed_value", "static inline double adamic_signed_value_bits")
    body = body.replace("static unsigned shift_count", "static inline unsigned adamic_shift_count_bits")
    body = body.replace("to_uint32(", "adamic_to_uint32_bits(").replace("adamic_adamic_to_uint32_bits", "adamic_to_uint32_bits")
    body = body.replace("signed_value(", "adamic_signed_value_bits(").replace("adamic_adamic_signed_value_bits", "adamic_signed_value_bits")
    body = body.replace("shift_count(", "adamic_shift_count_bits(").replace("adamic_adamic_shift_count_bits", "adamic_shift_count_bits")
    for name in ["adamic_bitwise_and", "adamic_bitwise_or", "adamic_bitwise_xor", "adamic_bitwise_not", "adamic_shift_left", "adamic_shift_right_unsigned", "adamic_shift_right"]:
        body = body.replace("\ndouble " + name + "(", "\nstatic inline double " + name + "(")
    if body.startswith("double "):
        sys.exit("unexpected start")
    header = open(header_path).read()
    declarations = """double adamic_bitwise_and(double left, double right);
double adamic_bitwise_or(double left, double right);
double adamic_bitwise_xor(double left, double right);
double adamic_bitwise_not(double value);
double adamic_shift_left(double left, double right);
double adamic_shift_right(double left, double right);
double adamic_shift_right_unsigned(double left, double right);
"""
    header = replace_once(header, declarations, body + "\n", header_path)
    if "#include <math.h>" not in header:
        sys.exit("adamic.h doesn't include math.h")
    open(header_path, "w").write(header)
    open(bitwise_path, "w").write("// The bitwise operators are static inline in adamic.h in this variant.\n#include \"adamic.h\"\n")
else:
    sys.exit("variant A or B")
print(f"variant {variant} applied")
