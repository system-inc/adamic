"""#jwm9r60's ceiling row: the C `adamic c measure/jwm9r60/hash.a` prints, edited by hand, never lands.

    python3 -I edit.py <variant> <in.c> <out.c>

E0  unchanged, to show cbuild builds what `adamic build` does.
E1  rotateRight without its stack check, and always inline: the call and the check.
E2  compress's fast road written as an ideal lowering would: uint32_t locals and schedule, rotations inline, each byte
    still read through adamic_typed_array_get_integer and its .present test, and the state read and written through
    the typed-array calls the emitted body uses on it: the doubles and the bitwise calls.
E3  E2, with the block's bytes read straight from the source's data inside one bounds check a block: the per-element
    maybe reads. The ceiling a perfect lowering reaches.

A function is found by its source name inside its mangled name, adamic_function_<module>_<name>_<32 hex digits>, and
every seam must match exactly once or the edit stops. compress keeps its emitted signature and its emitted body: the
hand road goes first, guarded, and returns; anything the guard doesn't take (an offset that isn't a whole number in
range, a schedule shorter than 64, a schedule overlapping the state) falls through to the emitted body, so what the
program prints can't change.
"""
import re
import sys

usage = "usage: python3 -I edit.py E0|E1|E2|E3 <in.c> <out.c>"


def stop(message):
    sys.exit(f"edit.py: {message}")


def function_name(text, source_name):
    """The one mangled C function name that carries source_name."""
    pattern = re.compile(r"\badamic_function_\w*?_" + source_name + r"_[0-9a-f]{32}\b")
    names = sorted(set(pattern.findall(text)))
    if len(names) != 1:
        stop(f"want one C function named for {source_name}, found {len(names)}: {names}")
    return names[0]


def definition(text, name):
    """(start, body_start, body_end, signature, parameters) of name's definition: the signature line ends in an
    opening brace, and the body runs to the first closing brace at column 0."""
    pattern = re.compile(r"^(static [^\n;{}]*\b" + re.escape(name) + r"\(([^\n]*)\)) \{\n", re.MULTILINE)
    found = list(pattern.finditer(text))
    if len(found) != 1:
        stop(f"want one definition of {name}, found {len(found)}")
    match = found[0]
    end = text.find("\n}\n", match.end() - 1)
    if end < 0:
        stop(f"{name}'s body has no closing brace at column 0")
    return match.start(), match.end(), end + 1, match.group(1), match.group(2)


def prototypes(text, name):
    """Every forward declaration of name, a line that ends in a semicolon."""
    return list(re.finditer(r"^static [^\n;{}]*\b" + re.escape(name) + r"\([^\n]*\);$", text, re.MULTILINE))


def replace_once(text, before, after, where):
    if text.count(before) != 1:
        stop(f"{where}: want one {before!r}, found {text.count(before)}")
    return text.replace(before, after, 1)


def edit_rotate_right(text):
    name = function_name(text, "rotateRight")
    start, body_start, body_end, signature, _ = definition(text, name)
    body = replace_once(text[body_start:body_end], '\tADAMIC_CHECK_STACK_NAMED("rotateRight");\n', "", f"{name}'s body")
    if not signature.startswith("static double "):
        stop(f"{name}'s signature isn't static double: {signature}")
    inline = "static inline __attribute__((always_inline)) " + signature[len("static "):]
    text = text[:start] + inline + " {\n" + body + text[body_end:]
    # A forward declaration says the same, so no declaration of it disagrees with the definition.
    found = prototypes(text, name)
    if len(found) > 1:
        stop(f"want at most one forward declaration of {name}, found {len(found)}")
    for match in found:
        line = match.group(0)
        text = text[: match.start()] + "static inline __attribute__((always_inline)) " + line[len("static "):] + text[match.end():]
    return text


# The first 32 bits of the fractional parts of the cube roots of the first 64 primes, sha256.a's roundConstants: a
# readonly literal of 32-bit words an ideal lowering would hold as one.
round_constants = """0x428a2f98u, 0x71374491u, 0xb5c0fbcfu, 0xe9b5dba5u, 0x3956c25bu, 0x59f111f1u, 0x923f82a4u, 0xab1c5ed5u,
0xd807aa98u, 0x12835b01u, 0x243185beu, 0x550c7dc3u, 0x72be5d74u, 0x80deb1feu, 0x9bdc06a7u, 0xc19bf174u,
0xe49b69c1u, 0xefbe4786u, 0x0fc19dc6u, 0x240ca1ccu, 0x2de92c6fu, 0x4a7484aau, 0x5cb0a9dcu, 0x76f988dau,
0x983e5152u, 0xa831c66du, 0xb00327c8u, 0xbf597fc7u, 0xc6e00bf3u, 0xd5a79147u, 0x06ca6351u, 0x14292967u,
0x27b70a85u, 0x2e1b2138u, 0x4d2c6dfcu, 0x53380d13u, 0x650a7354u, 0x766a0abbu, 0x81c2c92eu, 0x92722c85u,
0xa2bfe8a1u, 0xa81a664bu, 0xc24b8b70u, 0xc76c51a3u, 0xd192e819u, 0xd6990624u, 0xf40e3585u, 0x106aa070u,
0x19a4c116u, 0x1e376c08u, 0x2748774cu, 0x34b0bcb5u, 0x391c0cb3u, 0x4ed8aa4au, 0x5b9cca4fu, 0x682e6ff3u,
0x748f82eeu, 0x78a5636fu, 0x84c87814u, 0x8cc70208u, 0x90befffau, 0xa4506cebu, 0xbef9a3f7u, 0xc67178f2u"""


def parameters(name, listed):
    """The four parameters' (type, name), each checked against the source's state, schedule, source and offset."""
    if "(" in listed or ")" in listed:
        stop(f"{name}'s parameters hold parentheses: {listed}")
    parts = [part.strip() for part in listed.split(",")]
    wanted = ["state", "schedule", "source", "offset"]
    if len(parts) != len(wanted):
        stop(f"{name} has {len(parts)} parameters, want 4: {listed}")
    found = []
    for part, source_name in zip(parts, wanted):
        match = re.fullmatch(r"(.*?)\s*\b(\w+)", part)
        if match is None or not match.group(2).endswith("_" + source_name):
            stop(f"{name}'s parameter {part!r} isn't {source_name}")
        found.append((match.group(1).strip(), match.group(2)))
    for kind, parameter in found[:3]:
        if "adamic_typed_array" not in kind or "*" not in kind:
            stop(f"{name}'s {parameter} is {kind!r}, want an adamic_typed_array pointer")
    if found[3][0] not in ("double", "int64_t"):
        stop(f"{name}'s offset is {found[3][0]!r}, want double or int64_t")
    return found


def state_calls(body, state):
    """The read and the write the emitted body applies to state, each exactly one of the typed-array forms."""
    used = set(re.findall(r"\b(adamic_typed_array_\w+)\(\s*" + re.escape(state) + r"\s*,", body))
    reads = sorted(used & {"adamic_typed_array_get", "adamic_typed_array_get_integer"})
    writes = sorted(used & {"adamic_typed_array_set", "adamic_typed_array_set_integer"})
    others = sorted(used - set(reads) - set(writes))
    if len(reads) != 1 or len(writes) != 1 or others:
        stop(f"state's typed-array calls in the emitted body: reads {reads}, writes {writes}, others {others}; want one of each")
    index_type = {"adamic_typed_array_get": "double", "adamic_typed_array_get_integer": "int64_t", "adamic_typed_array_set": "double", "adamic_typed_array_set_integer": "int64_t"}
    return reads[0], index_type[reads[0]], writes[0], index_type[writes[0]]


def compress_road(variant, body, found):
    """The hand road, a C block that returns when its guard takes the block and falls through otherwise."""
    (_, state), (_, schedule), (_, source), (offset_type, offset) = found
    read, read_index, write, write_index = state_calls(body, state)
    stack_check = '\t\tADAMIC_CHECK_STACK_NAMED("compress");\n' if body.startswith('\tADAMIC_CHECK_STACK_NAMED("compress");\n') else ""
    if offset_type == "double":
        # NaN fails the comparisons; the round trip refuses a fraction.
        whole = f"{offset} >= 0 && {offset} <= 9007199254740992.0 && (double)(int64_t){offset} == {offset}"
    else:
        whole = f"{offset} >= 0 && {offset} <= 9007199254740992"
    # The state and the schedule are separate memory, so the schedule held in locals can't hide a write to the state.
    apart = f"((uintptr_t){schedule}->data + {schedule}->length * 4 <= (uintptr_t){state}->data || (uintptr_t){state}->data + {state}->length * 4 <= (uintptr_t){schedule}->data)"
    byte_read = f"""				adamic_maybe_number ceiling_read = adamic_typed_array_get_integer({source}, ceiling_start + ceiling_index * 4 + ceiling_byte);
				double ceiling_value;
				if (ceiling_read.present) {{ ceiling_value = ceiling_read.number; }} else {{ ceiling_value = (0x0p+00); }}
				ceiling_word = (ceiling_word << 8) | (uint32_t)ceiling_value;"""
    maybe_bytes = f"""		for (int64_t ceiling_index = 0; ceiling_index < 16; ceiling_index++) {{
			uint32_t ceiling_word = 0;
			for (int64_t ceiling_byte = 0; ceiling_byte < 4; ceiling_byte++) {{
{byte_read}
			}}
			ceiling_schedule[ceiling_index] = ceiling_word;
		}}"""
    if variant == "E2":
        bytes_in = maybe_bytes
    else:
        indented = "\n".join("\t" + line for line in maybe_bytes.split("\n"))
        bytes_in = f"""		if ({source}->kind == adamic_typed_array_uint8 && {source}->length >= 64 && (uint64_t)ceiling_start <= {source}->length - 64) {{
			// The bounds checked once for the block: every byte is present, a plain load.
			const uint8_t *ceiling_bytes = (const uint8_t *){source}->data + ceiling_start;
			for (int ceiling_index = 0; ceiling_index < 16; ceiling_index++) {{
				const uint8_t *ceiling_at = ceiling_bytes + ceiling_index * 4;
				ceiling_schedule[ceiling_index] = ((uint32_t)ceiling_at[0] << 24) | ((uint32_t)ceiling_at[1] << 16) | ((uint32_t)ceiling_at[2] << 8) | (uint32_t)ceiling_at[3];
			}}
		}} else {{
{indented}
		}}"""
    return f"""	// #jwm9r60 ceiling {variant}: sha256.a's compress by hand, the emitted body below it the fallback.
	if ({whole} && {schedule}->length >= 64 && {apart}) {{
{stack_check}		static const uint32_t ceiling_round_constants[64] = {{
{chr(10).join("			" + line for line in round_constants.split(chr(10)))}
		}};
#define CEILING_ROTATE_RIGHT(word, count) (((word) >> (count)) | ((word) << (32 - (count))))
		const int64_t ceiling_start = (int64_t){offset};
		uint32_t ceiling_schedule[64];
{bytes_in}
		for (int ceiling_index = 16; ceiling_index < 64; ceiling_index++) {{
			uint32_t ceiling_before15 = ceiling_schedule[ceiling_index - 15];
			uint32_t ceiling_before2 = ceiling_schedule[ceiling_index - 2];
			uint32_t ceiling_sigma0 = CEILING_ROTATE_RIGHT(ceiling_before15, 7) ^ CEILING_ROTATE_RIGHT(ceiling_before15, 18) ^ (ceiling_before15 >> 3);
			uint32_t ceiling_sigma1 = CEILING_ROTATE_RIGHT(ceiling_before2, 17) ^ CEILING_ROTATE_RIGHT(ceiling_before2, 19) ^ (ceiling_before2 >> 10);
			ceiling_schedule[ceiling_index] = ceiling_schedule[ceiling_index - 16] + ceiling_sigma0 + ceiling_schedule[ceiling_index - 7] + ceiling_sigma1;
		}}
		uint32_t ceiling_state[8];
		for (int ceiling_index = 0; ceiling_index < 8; ceiling_index++) {{
			adamic_maybe_number ceiling_read = {read}({state}, ({read_index})ceiling_index);
			// An Int32Array's element is a whole number in int32's range, so the conversion is exact.
			ceiling_state[ceiling_index] = ceiling_read.present ? (uint32_t)(int64_t)ceiling_read.number : 0u;
		}}
		uint32_t ceiling_a = ceiling_state[0], ceiling_b = ceiling_state[1], ceiling_c = ceiling_state[2], ceiling_d = ceiling_state[3];
		uint32_t ceiling_e = ceiling_state[4], ceiling_f = ceiling_state[5], ceiling_g = ceiling_state[6], ceiling_h = ceiling_state[7];
		for (int ceiling_index = 0; ceiling_index < 64; ceiling_index++) {{
			uint32_t ceiling_sum1 = CEILING_ROTATE_RIGHT(ceiling_e, 6) ^ CEILING_ROTATE_RIGHT(ceiling_e, 11) ^ CEILING_ROTATE_RIGHT(ceiling_e, 25);
			uint32_t ceiling_choice = (ceiling_e & ceiling_f) ^ (~ceiling_e & ceiling_g);
			uint32_t ceiling_first = ceiling_h + ceiling_sum1 + ceiling_choice + ceiling_round_constants[ceiling_index] + ceiling_schedule[ceiling_index];
			uint32_t ceiling_sum0 = CEILING_ROTATE_RIGHT(ceiling_a, 2) ^ CEILING_ROTATE_RIGHT(ceiling_a, 13) ^ CEILING_ROTATE_RIGHT(ceiling_a, 22);
			uint32_t ceiling_majority = (ceiling_a & ceiling_b) ^ (ceiling_a & ceiling_c) ^ (ceiling_b & ceiling_c);
			uint32_t ceiling_second = ceiling_sum0 + ceiling_majority;
			ceiling_h = ceiling_g;
			ceiling_g = ceiling_f;
			ceiling_f = ceiling_e;
			ceiling_e = ceiling_d + ceiling_first;
			ceiling_d = ceiling_c;
			ceiling_c = ceiling_b;
			ceiling_b = ceiling_a;
			ceiling_a = ceiling_first + ceiling_second;
		}}
#undef CEILING_ROTATE_RIGHT
		const uint32_t ceiling_working[8] = {{ceiling_a, ceiling_b, ceiling_c, ceiling_d, ceiling_e, ceiling_f, ceiling_g, ceiling_h}};
		// Each word read again and written in order, as `state[i] = ((state[i] ?? 0) + a) | 0` does.
		for (int ceiling_index = 0; ceiling_index < 8; ceiling_index++) {{
			adamic_maybe_number ceiling_read = {read}({state}, ({read_index})ceiling_index);
			uint32_t ceiling_before = ceiling_read.present ? (uint32_t)(int64_t)ceiling_read.number : 0u;
			{write}({state}, ({write_index})ceiling_index, (double)(int32_t)(ceiling_before + ceiling_working[ceiling_index]));
		}}
		return;
	}}
"""


def edit_compress(variant, text):
    name = function_name(text, "compress")
    _, body_start, body_end, signature, listed = definition(text, name)
    if not signature.startswith("static void "):
        stop(f"{name} doesn't return void: {signature}")
    found = parameters(name, listed)
    body = text[body_start:body_end]
    return text[:body_start] + compress_road(variant, body, found) + body + text[body_end:]


def main():
    if len(sys.argv) != 4 or sys.argv[1] not in ("E0", "E1", "E2", "E3"):
        stop(usage)
    variant, input_path, output_path = sys.argv[1:]
    with open(input_path) as handle:
        text = handle.read()
    if variant == "E1":
        text = edit_rotate_right(text)
    elif variant in ("E2", "E3"):
        text = edit_compress(variant, text)
    with open(output_path, "w") as handle:
        handle.write(text)


main()
