# Machine state v1

A state is a deterministic Grid envelope containing the v1 profile CID, value
stack, sorted global bindings, and call frames. A frame contains a return
instruction CID and sorted local bindings. Frames and values are immutable;
an instruction creates a new state block.
