# WebAssembly service ABI v1

A service module imports nothing and exports exactly one function:

`grid_service(effect: i32, invocation: i32) -> i64`

`effect` is the zero-based position of the effect in the service behavior's
canonical, byte-sorted rule list. `invocation` is its zero-based invocation
count. Negative or unknown values return zero.

The result packs a status byte in bits 0 through 7, a payload-kind byte in
bits 8 through 15, and a signed payload value in bits 16 through 63. Status
values are 1 success, 2 failed, and 3 unknown. Payload kind 0 is null and kind
1 is signed int64 restricted to the signed 48-bit range representable by this
ABI.
