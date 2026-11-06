#include <stdint.h>
#ifndef GRID_SERVICE_WASM
#include <stdio.h>
#include <stdlib.h>
#endif
static uint64_t pack(int status, int kind, int64_t value) { return ((uint64_t)value << 16) | ((uint64_t)kind << 8) | (uint64_t)status; }
uint64_t grid_service(int effect, int count) { switch (effect) {
case 0: { static const int statuses[] = {2, 1}; if (count > 1) count = 1; return pack(statuses[count], 0, 0); }
default: return 0; } }
#ifndef GRID_SERVICE_WASM
int main(int argc, char **argv) { if (argc != 3) return 2; int effect = atoi(argv[1]), count = atoi(argv[2]); uint64_t value = grid_service(effect, count); printf("%u %u %lld\n", (unsigned)(value & 255), (unsigned)((value >> 8) & 255), (long long)((int64_t)value >> 16)); return 0; }
#endif
