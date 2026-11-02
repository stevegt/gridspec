#include <stdint.h>
#include <stddef.h>

#ifndef GRID_STATE_CAPACITY
#define GRID_STATE_CAPACITY 64
#endif
#ifndef GRID_STACK_CAPACITY
#define GRID_STACK_CAPACITY 64
#endif
#ifndef GRID_WIRE_CAPACITY
#define GRID_WIRE_CAPACITY 16384
#endif
#ifndef GRID_STRING_CAPACITY
#define GRID_STRING_CAPACITY 16384
#endif

#include "role.c"

#if !defined(GRID_RUNNER_WASM) && !defined(GRID_RUNNER_AVR)
#include <stdio.h>
#endif

#ifdef GRID_RUNNER_AVR
#include <avr/io.h>
#include <avr/pgmspace.h>
#include <avr/interrupt.h>
#include "avr-request.inc"
#endif

typedef struct {
  const uint8_t *data;
  size_t length;
  size_t offset;
  int program_memory;
  int error;
} wire_reader;

enum { WIRE_COUNT = 0, WIRE_BUFFER = 1, WIRE_UART_HEX = 2 };

typedef struct {
  uint8_t *data;
  size_t capacity;
  size_t length;
  int mode;
  int error;
} wire_writer;

enum { WIRE_OK = 0, WIRE_WRONG_ROLE = 1, WIRE_TRAP = 2, WIRE_LIMIT = 3, WIRE_LAUNCHER_ERROR = 4 };

static char wire_strings[GRID_STRING_CAPACITY];
static size_t wire_strings_length;
static grid_state wire_state;
static grid_result wire_result;

static uint8_t reader_raw(wire_reader *reader) {
  uint8_t value;
  if (reader->error || reader->offset >= reader->length) {
    reader->error = 1;
    return 0;
  }
#ifdef GRID_RUNNER_AVR
  if (reader->program_memory) value = pgm_read_byte(reader->data + reader->offset);
  else value = reader->data[reader->offset];
#else
  value = reader->data[reader->offset];
#endif
  reader->offset++;
  return value;
}

static uint32_t reader_u32(wire_reader *reader) {
  uint32_t value = 0;
  int index;
  for (index = 0; index < 4; index++) value = (value << 8) | reader_raw(reader);
  return value;
}

static uint64_t reader_u64(wire_reader *reader) {
  uint64_t value = 0;
  int index;
  for (index = 0; index < 8; index++) value = (value << 8) | reader_raw(reader);
  return value;
}

static int reader_magic(wire_reader *reader, const char *magic) {
  while (*magic) {
    if (reader_raw(reader) != (uint8_t)*magic++) return 0;
  }
  return !reader->error;
}

static char *reader_string(wire_reader *reader) {
  uint32_t length = reader_u32(reader);
  size_t start = wire_strings_length;
  uint32_t index;
  if (reader->error || length >= GRID_STRING_CAPACITY || wire_strings_length + (size_t)length + 1 > GRID_STRING_CAPACITY) {
    reader->error = 1;
    return 0;
  }
  for (index = 0; index < length; index++) wire_strings[wire_strings_length++] = (char)reader_raw(reader);
  wire_strings[wire_strings_length++] = 0;
  return wire_strings + start;
}

static int reader_string_equal(wire_reader *reader, const char *expected) {
  uint32_t length = reader_u32(reader), index;
  uint64_t expected_length = grid_strlen(expected);
  int equal = 1;
  if (reader->error || (size_t)length > reader->length - reader->offset) {
    reader->error = 1;
    return 0;
  }
  for (index = 0; index < length; index++) {
    uint8_t actual = reader_raw(reader);
    if ((uint64_t)index >= expected_length || actual != (uint8_t)expected[index]) equal = 0;
  }
  return equal && expected_length == length;
}

static int reader_value(wire_reader *reader, grid_value *value) {
  uint8_t tag = reader_raw(reader);
  uint64_t encoded;
  char *text;
  if (reader->error) return 0;
  switch (tag) {
    case 0: *value = grid_null(); return 1;
    case 1:
      tag = reader_raw(reader);
      if (tag > 1) return 0;
      *value = grid_bool(tag); return 1;
    case 2:
      encoded = reader_u64(reader);
      *value = grid_int((int64_t)encoded); return !reader->error;
    case 3:
      text = reader_string(reader);
      if (!text) return 0;
      *value = grid_text(text); return 1;
    case 5:
      text = reader_string(reader);
      if (!text) return 0;
      *value = grid_cid(text); return 1;
    default:
      return 0;
  }
}

static int reader_state(wire_reader *reader) {
  uint32_t count = reader_u32(reader), index;
  char *previous = 0;
  wire_state.data_len = 0;
  wire_state.stack_len = 0;
  if (reader->error || count > GRID_STATE_CAPACITY) return 0;
  for (index = 0; index < count; index++) {
    char *key = reader_string(reader);
    grid_value value;
    if (!key || (previous && grid_strcmp(previous, key) >= 0) || !reader_value(reader, &value)) return 0;
    previous = key;
    wire_state.data[wire_state.data_len].key = key;
    wire_state.data[wire_state.data_len].value = value;
    wire_state.data_len++;
  }
  count = reader_u32(reader);
  if (reader->error || count > GRID_STACK_CAPACITY) return 0;
  for (index = 0; index < count; index++) {
    if (!reader_value(reader, &wire_state.stack[wire_state.stack_len])) return 0;
    wire_state.stack_len++;
  }
  return !reader->error;
}

#ifdef GRID_RUNNER_AVR
static size_t uart_hex_count;

static void uart_raw(uint8_t value) {
  while (!(UCSR0A & _BV(UDRE0))) {}
  UDR0 = value;
}

static void uart_hex(uint8_t value) {
  static const char digits[] = "0123456789abcdef";
  const char *marker;
  if (uart_hex_count % 32 == 0) {
    marker = "GRIDHEX:";
    while (*marker) uart_raw((uint8_t)*marker++);
  }
  uart_raw((uint8_t)digits[value >> 4]);
  uart_raw((uint8_t)digits[value & 15]);
  uart_hex_count++;
  if (uart_hex_count % 32 == 0) uart_raw('\n');
}
#endif

static void writer_raw(wire_writer *writer, uint8_t value) {
  if (writer->error) return;
  if (writer->mode == WIRE_BUFFER) {
    if (writer->length >= writer->capacity) { writer->error = 1; return; }
    writer->data[writer->length] = value;
  }
#ifdef GRID_RUNNER_AVR
  else if (writer->mode == WIRE_UART_HEX) uart_hex(value);
#endif
  writer->length++;
}

static void writer_u32(wire_writer *writer, uint32_t value) {
  writer_raw(writer, (uint8_t)(value >> 24));
  writer_raw(writer, (uint8_t)(value >> 16));
  writer_raw(writer, (uint8_t)(value >> 8));
  writer_raw(writer, (uint8_t)value);
}

static void writer_u64(wire_writer *writer, uint64_t value) {
  int shift;
  for (shift = 56; shift >= 0; shift -= 8) writer_raw(writer, (uint8_t)(value >> shift));
}

static void writer_bytes(wire_writer *writer, const uint8_t *value, size_t length) {
  size_t index;
#if SIZE_MAX > UINT32_MAX
  if (length > UINT32_MAX) { writer->error = 1; return; }
#endif
  writer_u32(writer, (uint32_t)length);
  for (index = 0; index < length; index++) writer_raw(writer, value[index]);
}

static void writer_string(wire_writer *writer, const char *value) {
  writer_bytes(writer, (const uint8_t *)value, (size_t)grid_strlen(value));
}

static void writer_value(wire_writer *writer, grid_value value) {
  switch (value.kind) {
    case GRID_NULL: writer_raw(writer, 0); break;
    case GRID_BOOL: writer_raw(writer, 1); writer_raw(writer, value.boolean ? 1 : 0); break;
    case GRID_INT64: writer_raw(writer, 2); writer_u64(writer, (uint64_t)value.integer); break;
    case GRID_TEXT: writer_raw(writer, 3); writer_string(writer, value.text); break;
    case GRID_CID: writer_raw(writer, 5); writer_string(writer, value.text); break;
    default: writer->error = 1; break;
  }
}

static void writer_state(wire_writer *writer) {
  size_t order[GRID_STATE_CAPACITY], left, right, temporary;
  for (left = 0; left < wire_state.data_len; left++) order[left] = left;
  for (left = 0; left < wire_state.data_len; left++) {
    for (right = left + 1; right < wire_state.data_len; right++) {
      if (grid_strcmp(wire_state.data[order[left]].key, wire_state.data[order[right]].key) > 0) {
        temporary = order[left]; order[left] = order[right]; order[right] = temporary;
      }
    }
  }
  writer_u32(writer, (uint32_t)wire_state.data_len);
  for (left = 0; left < wire_state.data_len; left++) {
    writer_string(writer, wire_state.data[order[left]].key);
    writer_value(writer, wire_state.data[order[left]].value);
  }
  writer_u32(writer, (uint32_t)wire_state.stack_len);
  for (left = 0; left < wire_state.stack_len; left++) writer_value(writer, wire_state.stack[left]);
}

static void writer_response(wire_writer *writer, int status, const char *code) {
  const char *magic = "GSTEPR0\n";
  while (*magic) writer_raw(writer, (uint8_t)*magic++);
  writer_string(writer, grid_step_protocol_cid());
  writer_string(writer, grid_program_cid());
  writer_string(writer, grid_isa_cid());
  writer_string(writer, grid_role_cid());
  writer_string(writer, grid_target_cid());
  writer_raw(writer, (uint8_t)status);
  writer_string(writer, code);
  if (status == WIRE_OK) {
    writer_state(writer);
    writer_value(writer, wire_result.action);
    writer_value(writer, wire_result.next);
    writer_value(writer, wire_result.role);
    writer_value(writer, wire_result.side_effect);
    writer_value(writer, wire_result.payload);
    writer_value(writer, wire_result.result);
  }
}

static int process_request(wire_reader *reader, uint64_t *max_output, const char **code) {
  char *pc;
  uint64_t max_fuel, max_steps, max_input;
  uint64_t ignored;
  int identities_match, reduced;
  wire_strings_length = 0;
  *max_output = UINT64_MAX;
  *code = "";
  if (!reader_magic(reader, "GSTEPQ0\n")) { *code = "malformed-request"; return WIRE_LAUNCHER_ERROR; }
  identities_match = reader_string_equal(reader, grid_step_protocol_cid());
  identities_match = reader_string_equal(reader, grid_program_cid()) && identities_match;
  identities_match = reader_string_equal(reader, grid_isa_cid()) && identities_match;
  identities_match = reader_string_equal(reader, grid_role_cid()) && identities_match;
  identities_match = reader_string_equal(reader, grid_target_cid()) && identities_match;
  pc = reader_string(reader);
  max_fuel = reader_u64(reader); max_steps = reader_u64(reader);
  ignored = reader_u64(reader); (void)ignored;
  max_input = reader_u64(reader);
  ignored = reader_u64(reader); (void)ignored;
  *max_output = reader_u64(reader);
  if (!reader->error && (uint64_t)reader->length > max_input) {
    *code = "input-bytes"; return WIRE_LIMIT;
  }
  if (reader->error || !pc || !reader_state(reader) || reader->offset != reader->length) {
    *code = "malformed-request"; return WIRE_LAUNCHER_ERROR;
  }
  if (!identities_match) {
    *code = "identity-mismatch"; return WIRE_LAUNCHER_ERROR;
  }
  reduced = grid_reduce_limited(pc, &wire_state, &wire_result, max_fuel, max_steps);
  if (reduced == GRID_OK) return WIRE_OK;
  if (reduced == GRID_WRONG_ROLE) { *code = "wrong-role"; return WIRE_WRONG_ROLE; }
  if (reduced == GRID_LIMIT) { *code = "opcode-limit"; return WIRE_LIMIT; }
  *code = "reducer-trap"; return WIRE_TRAP;
}

static size_t run_reader(wire_reader *reader, wire_writer *writer) {
  uint64_t max_output;
  const char *code;
  int status = process_request(reader, &max_output, &code);
  wire_writer count = {0, 0, 0, WIRE_COUNT, 0};
  writer_response(&count, status, code);
  if (!count.error && (uint64_t)count.length > max_output && status != WIRE_LIMIT) {
    status = WIRE_LIMIT;
    code = "output-bytes";
  }
  writer_response(writer, status, code);
  return writer->error ? 0 : writer->length;
}

#ifndef GRID_RUNNER_AVR
size_t grid_run_wire(const uint8_t *request, size_t request_length, uint8_t *response, size_t response_capacity) {
  wire_reader reader = {request, request_length, 0, 0, 0};
  wire_writer writer = {response, response_capacity, 0, WIRE_BUFFER, 0};
  return run_reader(&reader, &writer);
}
#endif

#ifdef GRID_RUNNER_WASM
static uint8_t wasm_request[GRID_WIRE_CAPACITY];
static uint8_t wasm_response[GRID_WIRE_CAPACITY];

__attribute__((visibility("default"))) uint32_t grid_request_pointer(void) { return (uint32_t)(uintptr_t)wasm_request; }
__attribute__((visibility("default"))) uint32_t grid_response_pointer(void) { return (uint32_t)(uintptr_t)wasm_response; }
__attribute__((visibility("default"))) uint32_t grid_wire_capacity(void) { return GRID_WIRE_CAPACITY; }
__attribute__((visibility("default"))) uint32_t grid_run_request(uint32_t length) {
  if (length > GRID_WIRE_CAPACITY) return 0;
  return (uint32_t)grid_run_wire(wasm_request, length, wasm_response, GRID_WIRE_CAPACITY);
}
#elif defined(GRID_RUNNER_AVR)
int main(void) {
  wire_reader reader = {grid_embedded_request, GRID_EMBEDDED_REQUEST_LENGTH, 0, 1, 0};
  wire_writer writer = {0, 0, 0, WIRE_UART_HEX, 0};
  UBRR0H = 0;
  UBRR0L = 103;
  UCSR0B = _BV(TXEN0);
  UCSR0C = _BV(UCSZ01) | _BV(UCSZ00);
  run_reader(&reader, &writer);
  if (uart_hex_count % 32 != 0) uart_raw('\n');
  cli();
  for (;;) {}
}
#else
int main(void) {
  static uint8_t request[GRID_WIRE_CAPACITY];
  static uint8_t response[GRID_WIRE_CAPACITY];
  size_t length = fread(request, 1, sizeof(request), stdin);
  size_t result;
  if (!feof(stdin)) return 2;
  result = grid_run_wire(request, length, response, sizeof(response));
  if (!result || fwrite(response, 1, result, stdout) != result) return 3;
  return 0;
}
#endif
