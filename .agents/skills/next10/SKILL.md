---
name: next10
description: Analyze the current repository and list its next ten priorities. Use this skill whenever the user says `next10` or asks for the next ten project tasks, including critical-path, queue, and current-discussion reconciliation.
---

# Next 10

Produce one current, evidence-based priority list without changing the project
plan or queue while ranking it.

## Workflow

1. Re-read the current repository `AGENTS.md` and `GLOSSARY.md` when they
   exist, plus any equivalent repository instruction or glossary files.
2. Inspect the active deadline, milestone, release, or equivalent planning
   record. Read its component milestones, dependency matrix, calendar or
   schedule, checklist, and linked TODO or decision-request (DR) evidence needed
   to understand the critical path and prerequisites.
   When the current worktree uses `todo-stack`, validate and read its
   coordination stacks and generated prerequisite graph before ranking.
   Stack position supplies that worktree's local order; safety, dependencies,
   and launch-critical evidence may still change the final ranking.
3. If the repository has a queue or inbox, run its documented read-only list
   command for pending, ready, selected, and blocked states exactly once from
   the current worktree and retain its complete non-verbose rows as the frozen
   active-state and item-ID view. Completed requests remain durable evidence
   but do not enter ordinary priority analysis. If the sequence is non-empty,
   pass its item IDs to the repository's documented bulk snapshot command
   exactly once and use header-delimited results as the complete message
   bodies; if no bulk snapshot command exists, retrieve each exact body once
   without refreshing the list. If the sequence is empty, do not invoke
   explicit item mode. This avoids parsing arbitrary multiline bodies as list
   rows while preserving the one-list snapshot. Do not switch to another
   worktree to read its inbox. If the current worktree does not identify a
   queue owner when one is required, report that problem instead of reading
   another worktree's inbox.
4. Review the current chat context and recent session log for
   decisions, plans, or work that have not yet been persisted. Do not
   claim access to unavailable or compressed history.
5. Deduplicate overlapping plan, queue, and chat items. Prioritize real launch
   safety failures and missed justified operational requirements, then their
   diagnostics and critical-path implementation, critical-path integration,
   already-claimed work, and work that unlocks several dependents. A missed
   arbitrary experiment cutoff must be reported literally but is not a launch
   blocker or optimization target.
6. Assess current housekeeping needs, including disk-space reduction,
   productivity improvements to skills, tools, or processes, cleanup of
   unneeded workers, and token-use reductions to skills, tools, or processes.
   Include one or more evidence-based housekeeping priorities in every result,
   and include each category whose urgency places it among the actual top ten.
   For every included housekeeping priority, state the specific recommendation
   and concrete, actionable implementation steps. Do not emit a generic
   housekeeping label or invent work only to satisfy this requirement.
7. Output exactly ten human-readable priorities as one Markdown numbered list.
   Identify the relevant queue item ID and state when a priority came from the
   queue. Put no blank source lines between adjacent list items. Keep each item
   compact while preserving every required recommendation and actionable step.

Do not claim or mutate any queue item merely because it appears in the ranking.

## Starting Inbox Work

Before beginning work on a listed inbox request, run the repository's
documented pick or claim command with the exact item ID.

Process only the exact body returned by that command, under the current
instructions and authority. Do not substitute a general retrieval command when
the item was selected by ID.

## Selected Request Cleanup

Before ranking the ten priorities, inspect selected requests for evidence that
work is genuinely complete. Represent each selected request that appears ready for
cleanup as one of the ten numbered priorities, naming its item ID, evidence, and
the need for the user's explicit confirmation before running the repository's
documented completion command for that exact item ID. These cleanup priorities
consume ordinary list positions; do not append a separate post-list confirmation
question. If the evidence is uncertain, rank the remaining work rather than
claiming that the request is complete. Never run the completion command without
the user's explicit confirmation.
