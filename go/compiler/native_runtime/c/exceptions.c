// exceptions.c: throw, try, catch and finally, by cleanup paths (documentation/memory.md, "Exceptions,
// designed into counting"). The emitter does the unwinding; the runtime holds what's thrown.

#include "adamic.h"
#include "view_representations.h"

#include <stdio.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

_Thread_local adamic_object *adamic_thrown;

// Every Error's shape names these, an errno host error's too, which is how a run-time key read knows an
// Error (adamic.h).
const adamic_methods adamic_error_methods = {0, NULL, NULL};
// A Node-coded host error's shape names these instead, one Node builds with makeNodeErrorWithCode or
// as a SystemError, whose class's toString brackets the code (error_text).
const adamic_methods adamic_coded_error_methods = {0, NULL, NULL};
// A host object's shape names these (adamic.h): empty, so a method lookup or an in test that walks
// a shape's methods finds nothing in them.
const adamic_methods adamic_host_methods = {0, NULL, NULL};
// A RegExp match's groups object's shape names these instead (adamic.h): a host's to every reader
// (adamic_host_shape), and to adamic_regexp_groups_is alone a groups object.
const adamic_methods adamic_groups_methods = {0, NULL, NULL};

bool adamic_regexp_groups_is(const void *value) {
	if (value == NULL || ((const adamic_heap *)value)->kind != adamic_kind_object) return false;
	const adamic_object *object = value;
	return object->shape->methods == &adamic_groups_methods;
}

// All runtime error factories allocate through object_new. Marking their slots there also
// covers factory decoration after allocation, before any program can write the error.
void adamic_error_initialize(adamic_object *object) {
 if (!adamic_error_is(object)) return;
 for (size_t index = 0; index < object->shape->count; index++) {
  const char *name = object->shape->names[index];
  if (strcmp(name, "name") == 0 || strcmp(name, "message") == 0 || strcmp(name, "#message") == 0)
   adamic_object_field_types(object)[index] = adamic_error_unwritten;
 }
}

static const char *const error_names[] = {"name", "message"};
static const bool error_references[] = {true, true};
static const adamic_field_kind error_kinds[] = {adamic_field_reference, adamic_field_reference};
static const adamic_shape error_shape = {2, error_names, error_references, &adamic_error_methods, error_kinds};
static const char *const absent_message_names[] = {"name", "#message"};
static const adamic_shape absent_message_shape = {2, absent_message_names, error_references, &adamic_error_methods, error_kinds};
static adamic_error_json error_shape_json = {&error_shape, NULL, 0, NULL, false};
static adamic_error_json absent_message_shape_json = {&absent_message_shape, NULL, 0, NULL, false};

// Entries live with their static shapes. Publication orders every immutable field before a lookup.
static adamic_error_json *error_json_entries;
static pthread_mutex_t error_json_lock = PTHREAD_MUTEX_INITIALIZER;
void adamic_register_error_json(adamic_error_json *entry) {
 if (__atomic_load_n(&entry->registered, __ATOMIC_ACQUIRE)) return;
 pthread_mutex_lock(&error_json_lock);
 if (!entry->registered) {
  entry->next = error_json_entries;
  __atomic_store_n(&error_json_entries, entry, __ATOMIC_RELEASE);
  __atomic_store_n(&entry->registered, true, __ATOMIC_RELEASE);
 }
 pthread_mutex_unlock(&error_json_lock);
}
const adamic_error_json *adamic_error_json_lookup(const adamic_shape *shape) {
 for (const adamic_error_json *entry = __atomic_load_n(&error_json_entries, __ATOMIC_ACQUIRE); entry != NULL; entry = entry->next) {
  if (entry->shape == shape) return entry;
 }
 return NULL;
}

static adamic_string empty_message = ADAMIC_STRING("");
static adamic_string error_name = ADAMIC_STRING("Error");

adamic_object *adamic_error_new(adamic_string *message) {
	// Undefined creates no own message property. Keep the inherited empty fallback
	// in private storage so ordinary and checked field reads share the same slot.
	if (message == NULL) adamic_register_error_json(&absent_message_shape_json);
	else adamic_register_error_json(&error_shape_json);
	adamic_object *error = adamic_object_new(message == NULL ? &absent_message_shape : &error_shape);
	error->slots[0].reference = adamic_retain(&error_name);
	error->slots[1].reference = adamic_retain(message == NULL ? &empty_message : message);
	adamic_object_field_types(error)[0] = adamic_error_unwritten;
	adamic_object_field_types(error)[1] = adamic_error_unwritten;
	return error;
}

// adamic_error_new_kind is new Error(message) of a built-in class, new RangeError(message) among
// them: its name slot holds the class's name, a string built here, as these errors are rare.
adamic_object *adamic_error_new_kind(const char *name, size_t name_length, adamic_string *message) {
	adamic_object *error = adamic_error_new(message);
	adamic_string *kind = adamic_string_allocate(name_length);
	memcpy((char *)kind->bytes, name, name_length);
	adamic_release(error->slots[0].reference);
	error->slots[0].reference = kind;
	return error;
}

// adamic_throw_kind leaves new <name>(message) on the pending word, the message given as bytes: how a
// library failure throws Node's error (number.c, dtoa.c, radix.c).
void adamic_throw_kind(const char *name, size_t name_length, const char *message, size_t message_length) {
	adamic_string *text = adamic_string_allocate(message_length);
	memcpy((char *)text->bytes, message, message_length);
	adamic_thrown = adamic_error_new_kind(name, name_length, text);
	adamic_release(text);
}

// Node-coded errors a library call throws, code their one enumerable own key. One Node builds with
// makeNodeErrorWithCode has a toString that brackets the code (error_text); one its C++ throws with a
// code, Buffer's ERR_MEMORY_ALLOCATION_FAILED among them, has Error's, `name: message` (Node v24.19.0,
// measured).
static const char *const coded_error_names[] = {"name", "message", "code"};
static const bool coded_error_references[] = {true, true, true};
static const adamic_field_kind coded_error_kinds[] = {adamic_field_reference, adamic_field_reference, adamic_field_reference};
static const adamic_shape coded_error_shape = {3, coded_error_names, coded_error_references, &adamic_coded_error_methods, coded_error_kinds};
static const adamic_shape plain_coded_error_shape = {3, coded_error_names, coded_error_references, &adamic_error_methods, coded_error_kinds};
static const char *const coded_error_keys[] = {"code"};
static adamic_error_json coded_error_shape_json = {&coded_error_shape, coded_error_keys, 1, NULL, false};
static adamic_error_json plain_coded_error_shape_json = {&plain_coded_error_shape, coded_error_keys, 1, NULL, false};

static adamic_string *ascii(const char *bytes, size_t length) {
	adamic_string *text = adamic_string_allocate(length);
	memcpy((char *)text->bytes, bytes, length);
	return text;
}

// adamic_throw_coded leaves a Node-coded error on the pending word, its name, code and message given
// as ASCII, its toString bracketing the code when bracketed: how a library failure throws one of
// Node's ERR_ codes (node_buffer.c).
void adamic_throw_coded(const char *name, const char *code, const char *message, size_t message_length, bool bracketed) {
	adamic_object *error;
	if (bracketed) {
		adamic_register_error_json(&coded_error_shape_json);
		error = adamic_object_new(&coded_error_shape);
	} else {
		adamic_register_error_json(&plain_coded_error_shape_json);
		error = adamic_object_new(&plain_coded_error_shape);
	}
	error->slots[0].reference = ascii(name, strlen(name));
	error->slots[1].reference = ascii(message, message_length);
	error->slots[2].reference = ascii(code, strlen(code));
	adamic_object_field_types(error)[2] = adamic_ir_String;
	adamic_thrown = error;
}

// Get must stay inside the loop: the first method or getter can change the second.
adamic_primitive adamic_ordinary_to_primitive(adamic_heap *receiver, enum adamic_primitive_hint hint, adamic_primitive_get get) {
	adamic_primitive empty = {adamic_primitive_undefined, {.reference = NULL}};
	if (adamic_thrown != NULL) { return empty; }
	if (hint != adamic_hint_default && hint != adamic_hint_number && hint != adamic_hint_string) {
		static const char message[] = "compiler bug: invalid primitive hint";
		adamic_panic(message, sizeof message - 1);
	}
	const char *names[2] = {"valueOf", "toString"};
	if (hint == adamic_hint_string) { names[0] = "toString"; names[1] = "valueOf"; }
	for (size_t i = 0; i < 2; i++) {
		adamic_primitive_method method = get(receiver, names[i]);
		if (adamic_thrown != NULL) { adamic_release(method.owner); return empty; }
		if (method.call == NULL) { adamic_release(method.owner); continue; }
		adamic_primitive result = method.call(receiver, method.owner);
		adamic_release(method.owner);
		if (adamic_thrown != NULL) { return empty; }
		if (result.kind != adamic_primitive_object) { return result; }
		adamic_release(result.value.reference);
	}
	// A JavaScript failure owns an Error on the pending word, never a terminal panic.
	// Build these rare strings rather than adding mutable global literal caches.
	static const char name[] = "TypeError";
	static const char message[] = "Cannot convert object to primitive value";
	adamic_string *text = adamic_string_allocate(sizeof message - 1);
	memcpy((char *)text->bytes, message, sizeof message - 1);
	adamic_thrown = adamic_error_new_kind(name, sizeof name - 1, text);
	adamic_release(text);
	return empty;
}

bool adamic_error_is(const adamic_object *object) {
	return object->shape->methods == &adamic_error_methods || object->shape->methods == &adamic_coded_error_methods;
}

// The detached intrinsic tests Error descriptors without reading their values.
// A key no one sets on the Error, where Node answers false, stops too: an
// over-stop that fails closed, counted by #nw1kfem.
bool adamic_object_has_own_error_view(const adamic_object *object, const adamic_string *key) {
	if (!adamic_error_is(object)) return adamic_object_has_own(object, key);
	if (key->length == 5 && memcmp(key->bytes, "stack", 5) == 0) return true;
	bool message = key->length == 7 && memcmp(key->bytes, "message", 7) == 0;
	bool name = key->length == 4 && memcmp(key->bytes, "name", 4) == 0;
	if (message || name) {
		// The old assumption that every factory leaves name inherited was wrong.
		// The SystemError factory marks its own non-enumerable name explicitly.
		// A public message slot means the factory supplied an own non-enumerable message.
		const char *field = message ? "message" : "name";
		adamic_slot_cache cache = {0};
		const adamic_value *slot = adamic_object_optional_find(object, field, &cache);
		// Every Error shape carries name and message (or #message).
		if (slot == NULL) {
			static const char missing[] = "compiler bug: an Error shape without its name or message slot";
			adamic_panic(missing, sizeof missing - 1);
		}
		return (message && adamic_error_field_name(object, field)[0] != '#') ||
			adamic_object_field_types(object)[slot - object->slots] != adamic_error_unwritten;
	}
	if (!adamic_error_own_key_stops(key) && adamic_object_has_own(object, key)) return true;
	static const char stop[] = "an Error's own property isn't represented yet";
	adamic_panic(stop, sizeof stop - 1);
}

// Public lookup sees Error.prototype.message without creating an own property.
const char *adamic_error_field_name(const adamic_object *object, const char *name) {
	return object->shape == &absent_message_shape && strcmp(name, "message") == 0 ? "#message" : name;
}

// error_text is String(error) for an Error, as Node's Error.prototype.toString makes it of the name and
// the message: the two joined by ": " when both are there, and whichever one is when the other is empty.
// A coded error's is its class's own toString, `${this.name} [${code}]: ${this.message}`, a template, so
// the brackets and ": " are there even when the name or the message is empty (Node 24.14.1 measured
// `TypeError [ERR_INVALID_ARG_VALUE]: ` for an emptied message). It returns the text's length, writing
// the text into bytes too unless bytes is NULL. It counts nothing, neither an allocation nor a retain, so
// adamic_uncaught prints it without moving the counts a counted run reports where it stops.
static size_t error_text(const adamic_object *error, char *bytes) {
	static adamic_slot_cache name_cache, message_cache, code_cache;
	const adamic_string *name = adamic_object_field(error, "name", &name_cache)->reference;
	const adamic_string *message = adamic_object_field(error, "message", &message_cache)->reference;
	if (error->shape->methods == &adamic_coded_error_methods) {
		const adamic_string *code = adamic_object_field(error, "code", &code_cache)->reference;
		if (bytes != NULL) {
			memcpy(bytes, name->bytes, name->length);
			memcpy(bytes + name->length, " [", 2);
			memcpy(bytes + name->length + 2, code->bytes, code->length);
			memcpy(bytes + name->length + 2 + code->length, "]: ", 3);
			memcpy(bytes + name->length + 2 + code->length + 3, message->bytes, message->length);
		}
		return name->length + 2 + code->length + 3 + message->length;
	}
	size_t separator = name->length > 0 && message->length > 0 ? 2 : 0;
	if (bytes != NULL) {
		memcpy(bytes, name->bytes, name->length);
		memcpy(bytes + name->length, ": ", separator);
		memcpy(bytes + name->length + separator, message->bytes, message->length);
	}
	return name->length + separator + message->length;
}

adamic_string *adamic_error_to_string(const adamic_object *error) {
	adamic_string *text = adamic_string_allocate(error_text(error, NULL));
	error_text(error, (char *)text->bytes);
	return text;
}

_Noreturn void adamic_uncaught(void) {
	// String(error), as Node's runner reports an error nothing caught. The text is error_text's in a
	// buffer of its own, since adamic_error_to_string's string would be one more allocation in the counts
	// every uncaught fixture records.
	size_t length = error_text(adamic_thrown, NULL);
	char *text = malloc(length + 1);
	if (text == NULL) {
		static const char out_of_memory[] = "out of memory";
		adamic_panic(out_of_memory, sizeof out_of_memory - 1);
	}
	error_text(adamic_thrown, text);
	adamic_panic(text, length);
}
