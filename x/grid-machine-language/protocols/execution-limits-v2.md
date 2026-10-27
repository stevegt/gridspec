# Execution limits v2

An execution-limits object records six positive unsigned ceilings for one
bounded activation: opcode fuel, opcode steps, program-segment steps, input
bytes, state bytes, and returned-output bytes, in that order.

The default tuple is `(1000000, 10000, 10000, 16777216, 16777216,
16777216)`. An API value of zero requests that documented default; zero is
never stored. Input bytes bound the starting state block. State bytes bound
the resulting state block. Returned-output bytes bound the combined encoded
bytes of the resulting state, continuation, and outgoing message.

These are local safety ceilings, not money or a universal resource price. An
executor may advertise or promise different ceilings before accepting work.
Every accepted transition names the exact limits object actually applied.
