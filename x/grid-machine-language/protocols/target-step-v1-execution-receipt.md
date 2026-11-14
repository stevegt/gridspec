# Target step v1 execution receipt

This object is `grid([target-step-v1-execution-receipt, kernel-artifact,
application-module, ABI, primitive-ABI, engine, request, response, status,
kernel-invocations, application-invocations, disposed-instances,
copied-bytes])`.

`application-module` is nullable when the kernel did not select an application
module. Request and response name the exact canonical messages stored in CAS.
Counters describe this execution only. A successful suspended execution still
has no live-instance identity; the continuation message and referenced CAS
blocks are the resumable authority.
