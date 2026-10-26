# Grid IR pipeline v0

An object is `grid([pipeline-pCID, profile-CID, pass-CIDs,
conversion-target-CID, maximum-rewrite-steps])`.

Pass order is significant. The rewrite-work bound is positive and at most
1,000,000; candidate selection, guard evaluation, and replacement emission are
all charged. Full conversion succeeds only when every remaining operation is
legal for the exact conversion target.
