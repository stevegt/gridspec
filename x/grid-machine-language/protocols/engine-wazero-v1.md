# Wazero message engine v1

The Grid-native message prototype uses github.com/tetratelabs/wazero v1.12.0
with four-page memory limits and close-on-context-cancellation enabled. Core
modules have no imports. Engine compilation caches are derived conveniences;
module bytes in CAS and their build receipts remain authoritative.
