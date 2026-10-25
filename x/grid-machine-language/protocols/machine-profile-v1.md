# Grid machine profile v1

This protocol selects the deterministic v1 Grid machine. It preserves the v0
program-image model and adds recursive immutable lists, call frames, and the
pure microcode needed to parse and construct canonical program images.

Values are null, boolean, signed 64-bit integer, UTF-8 text, bytes, CID, or a
recursive list of values. Values may nest at most 64 levels. A machine state
contains a value stack, sorted global bindings, and at most 1024 call frames.

Execution is deterministic. Every instruction charges its declared base fuel;
operations over variable-size input additionally charge before mutation.
Implementations reject sources over 1 MiB, programs over 1,000,000
instructions, and individual blocks over 64 MiB.
