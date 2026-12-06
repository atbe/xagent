---- MODULE XAgent ----
EXTENDS Naturals, FiniteSets

\* Formal model of xagent's core delegation lifecycle:
\* - Subscription-first auth isolation (no silent API-key billing)
\* - Alternative-family routing and same-family fallback
\* - Recursion depth bound
\* - Universal high reasoning-effort cap
\* - Read-mode git-status integrity tripwire across all backends
\* - Isolated worktree creation and cleanup
\* - Process-group reaping on cancel/timeout/idle-stall (no orphaned children)
\* - Single outer total run budget (never reset per attempt; no wall-clock timeout retries)
\* - Idle-stall watchdog kills -pgid and retries only while retries & outer budget (>=30s) allow
\* - Explicit --retries 0 honored (exactly 1 attempt)
\* - Non-empty permission_denials always fail the run (never silent success)

CONSTANTS
    StripApiKeysInSubMode,  \* TRUE in fixed impl; FALSE reproduces silent API-billing bug
    KillPgidOnStop,         \* TRUE in fixed impl; FALSE reproduces orphaned child on cancel/timeout
    SharedOuterBudget,      \* TRUE in fixed impl; FALSE reproduces per-attempt timeout reset
    HonorZeroRetries,       \* TRUE in fixed impl; FALSE reproduces Retries==0 -> 1 sentinel bug
    FailOnPermissionDenial, \* TRUE in fixed impl; FALSE reproduces silent permission_denials bug
    Families,               \* e.g. {"anthropic", "openai", "google"}
    MaxDepth,               \* e.g. 1
    TotalBudget             \* e.g. 3 discrete budget ticks

VARIABLES
    phase,                  \* "init" | "planned" | "running" | "verifying" | "succeeded" | "failed" | "timed_out" | "interrupted"
    callerFamily,
    targetFamily,
    authMode,               \* "subscription" | "api-key" | "auto"
    subPresent,             \* BOOLEAN: logged-in CLI subscription present
    parentHasApiKey,        \* BOOLEAN: API key exported in parent shell
    childHasApiKey,         \* BOOLEAN: API key visible to child CLI process
    authSourceUsed,         \* "none" | "subscription" | "api-key"
    mode,                   \* "read" | "write"
    requestedEffort,        \* "low" | "medium" | "high" | "xhigh" | "max"
    effectiveEffort,        \* "none" | "low" | "medium" | "high" | "xhigh" | "max"
    depth,                  \* 0..MaxDepth
    retriesRequested,       \* 0..1 (0 = --retries 0, 1 = default 1 retry)
    attempt,                \* 0..2
    elapsed,                \* 0..TotalBudget+...
    childAlive,             \* BOOLEAN: whether subprocess / process group is live
    worktreeActive,         \* BOOLEAN
    repoMutated,            \* BOOLEAN: whether child modified files on disk
    permissionDenied        \* BOOLEAN: whether backend returned non-empty permission_denials

vars == <<phase, callerFamily, targetFamily, authMode, subPresent,
          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
          requestedEffort, effectiveEffort, depth, retriesRequested,
          attempt, elapsed, childAlive, worktreeActive, repoMutated,
          permissionDenied>>

TerminalPhases == {"succeeded", "failed", "timed_out", "interrupted"}

ClampEffort(e) ==
    IF e \in {"xhigh", "max"} THEN "high" ELSE e

MaxTries ==
    IF HonorZeroRetries THEN 1 + retriesRequested
    ELSE IF retriesRequested = 0 THEN 2 ELSE 1 + retriesRequested

Init ==
    /\ phase = "init"
    /\ callerFamily \in Families
    /\ targetFamily \in Families
    /\ authMode \in {"subscription", "api-key", "auto"}
    /\ subPresent \in BOOLEAN
    /\ parentHasApiKey \in BOOLEAN
    /\ childHasApiKey = FALSE
    /\ authSourceUsed = "none"
    /\ mode \in {"read", "write"}
    /\ requestedEffort \in {"low", "medium", "high", "xhigh", "max"}
    /\ effectiveEffort = "none"
    /\ depth \in 0..MaxDepth
    /\ retriesRequested \in 0..1
    /\ attempt = 0
    /\ elapsed = 0
    /\ childAlive = FALSE
    /\ worktreeActive = FALSE
    /\ repoMutated = FALSE
    /\ permissionDenied = FALSE

\* Preflight checks: recursion guard, alternative-family check, auth resolution, effort cap
PlanRun ==
    /\ phase = "init"
    /\ IF depth >= MaxDepth THEN
           /\ phase' = "failed"
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                          requestedEffort, effectiveEffort, depth, retriesRequested,
                          attempt, elapsed, childAlive, worktreeActive, repoMutated,
                          permissionDenied>>
       ELSE IF targetFamily = callerFamily THEN
           \* Alternative-family invariant rejects same-family routing
           /\ phase' = "failed"
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                          requestedEffort, effectiveEffort, depth, retriesRequested,
                          attempt, elapsed, childAlive, worktreeActive, repoMutated,
                          permissionDenied>>
       ELSE IF authMode = "subscription" /\ ~subPresent THEN
           \* Fail fast: never silently fall back to API key
           /\ phase' = "failed"
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                          requestedEffort, effectiveEffort, depth, retriesRequested,
                          attempt, elapsed, childAlive, worktreeActive, repoMutated,
                          permissionDenied>>
       ELSE IF authMode = "api-key" /\ ~parentHasApiKey THEN
           /\ phase' = "failed"
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                          requestedEffort, effectiveEffort, depth, retriesRequested,
                          attempt, elapsed, childAlive, worktreeActive, repoMutated,
                          permissionDenied>>
       ELSE IF authMode = "auto" /\ ~subPresent /\ ~parentHasApiKey THEN
           /\ phase' = "failed"
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                          requestedEffort, effectiveEffort, depth, retriesRequested,
                          attempt, elapsed, childAlive, worktreeActive, repoMutated,
                          permissionDenied>>
       ELSE
           /\ phase' = "planned"
           /\ effectiveEffort' = ClampEffort(requestedEffort)
           /\ IF (authMode = "subscription") \/ (authMode = "auto" /\ subPresent) THEN
                  /\ authSourceUsed' = "subscription"
                  /\ childHasApiKey' = IF StripApiKeysInSubMode THEN FALSE ELSE parentHasApiKey
              ELSE
                  /\ authSourceUsed' = "api-key"
                  /\ childHasApiKey' = parentHasApiKey
           /\ worktreeActive' = (mode = "write")
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, mode, requestedEffort, depth, retriesRequested,
                          attempt, elapsed, childAlive, repoMutated, permissionDenied>>

\* Launch child subprocess in its own process group (child depth becomes depth + 1 <= MaxDepth)
StartAttempt ==
    /\ phase = "planned"
    /\ attempt < MaxTries
    /\ (SharedOuterBudget => elapsed < TotalBudget)
    /\ phase' = "running"
    /\ attempt' = attempt + 1
    /\ childAlive' = TRUE
    /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                   parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                   requestedEffort, effectiveEffort, depth, retriesRequested,
                   elapsed, worktreeActive, repoMutated, permissionDenied>>

\* Child exits cleanly (may mutate files or report permission_denials)
FinishChildOK ==
    /\ phase = "running"
    /\ phase' = "verifying"
    /\ childAlive' = FALSE
    /\ elapsed' = IF elapsed < TotalBudget THEN elapsed + 1 ELSE elapsed
    /\ repoMutated' \in BOOLEAN
    /\ permissionDenied' \in BOOLEAN
    /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                   parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                   requestedEffort, effectiveEffort, depth, retriesRequested,
                   attempt, worktreeActive>>

\* Fast transient failure (429/529/502/503/504/reset) -> retry only while retries & remaining budget allow
TransientFail ==
    /\ phase = "running"
    /\ childAlive' = FALSE
    /\ elapsed' = IF elapsed < TotalBudget THEN elapsed + 1 ELSE elapsed
    /\ IF attempt < MaxTries /\ (elapsed + 1 < TotalBudget) THEN
           /\ phase' = "planned"
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                          requestedEffort, effectiveEffort, depth, retriesRequested,
                          attempt, worktreeActive, repoMutated, permissionDenied>>
       ELSE
           /\ phase' = "failed"
           /\ worktreeActive' = FALSE
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                          requestedEffort, effectiveEffort, depth, retriesRequested,
                          attempt, repoMutated, permissionDenied>>

\* Idle-stall watchdog (0 bytes stdout/stderr for idle_timeout): kill -pgid,
\* consume budget tick, and retry ONLY while retries & remaining outer budget allow.
IdleStallFail ==
    /\ phase = "running"
    /\ childAlive' = IF KillPgidOnStop THEN FALSE ELSE TRUE
    /\ elapsed' = IF elapsed < TotalBudget THEN elapsed + 1 ELSE elapsed
    /\ IF attempt < MaxTries /\ (elapsed + 1 < TotalBudget) THEN
           /\ phase' = "planned"
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                          requestedEffort, effectiveEffort, depth, retriesRequested,
                          attempt, worktreeActive, repoMutated, permissionDenied>>
       ELSE
           /\ phase' = "failed"
           /\ worktreeActive' = FALSE
           /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                          parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                          requestedEffort, effectiveEffort, depth, retriesRequested,
                          attempt, repoMutated, permissionDenied>>

\* Wall-clock timeout: kill -pgid, consume remaining outer budget, and never retry
TimeoutRun ==
    /\ phase = "running"
    /\ childAlive' = IF KillPgidOnStop THEN FALSE ELSE TRUE
    /\ IF SharedOuterBudget THEN
           /\ elapsed' = TotalBudget
           /\ phase' = "timed_out"
           /\ worktreeActive' = FALSE
       ELSE
           \* Buggy behavior: resets timeout per attempt, exceeding total budget
           /\ elapsed' = elapsed + TotalBudget
           /\ IF attempt < MaxTries THEN
                  /\ phase' = "planned"
                  /\ UNCHANGED worktreeActive
              ELSE
                  /\ phase' = "timed_out"
                  /\ worktreeActive' = FALSE
    /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                   parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                   requestedEffort, effectiveEffort, depth, retriesRequested,
                   attempt, repoMutated, permissionDenied>>

\* Signal (SIGINT/SIGTERM) or MCP notifications/cancelled: kill -pgid and persist interrupted
CancelRun ==
    /\ phase \in {"planned", "running"}
    /\ phase' = "interrupted"
    /\ childAlive' = IF (phase = "running" /\ ~KillPgidOnStop) THEN TRUE ELSE FALSE
    /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                   parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                   requestedEffort, effectiveEffort, depth, retriesRequested,
                   attempt, elapsed, worktreeActive, repoMutated, permissionDenied>>

\* Post-run verification: read-mode git-status tripwire + non-empty permission_denials check
VerifyRun ==
    /\ phase = "verifying"
    /\ IF (mode = "read" /\ repoMutated) \/ (FailOnPermissionDenial /\ permissionDenied) THEN
           /\ phase' = "failed"
           /\ worktreeActive' = FALSE
       ELSE
           /\ phase' = "succeeded"
           /\ UNCHANGED worktreeActive
    /\ UNCHANGED <<callerFamily, targetFamily, authMode, subPresent,
                   parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                   requestedEffort, effectiveEffort, depth, retriesRequested,
                   attempt, elapsed, childAlive, repoMutated, permissionDenied>>

\* Explicit cleanup of a finished write worktree
CleanupWorktree ==
    /\ phase \in TerminalPhases
    /\ worktreeActive = TRUE
    /\ worktreeActive' = FALSE
    /\ UNCHANGED <<phase, callerFamily, targetFamily, authMode, subPresent,
                   parentHasApiKey, childHasApiKey, authSourceUsed, mode,
                   requestedEffort, effectiveEffort, depth, retriesRequested,
                   attempt, elapsed, childAlive, repoMutated, permissionDenied>>

Done ==
    /\ phase \in TerminalPhases
    /\ worktreeActive = FALSE
    /\ UNCHANGED vars

Next ==
    \/ PlanRun
    \/ StartAttempt
    \/ FinishChildOK
    \/ TransientFail
    \/ IdleStallFail
    \/ TimeoutRun
    \/ CancelRun
    \/ VerifyRun
    \/ CleanupWorktree
    \/ Done

Spec == Init /\ [][Next]_vars /\ WF_vars(PlanRun \/ StartAttempt \/ FinishChildOK \/ TransientFail \/ IdleStallFail \/ TimeoutRun \/ VerifyRun \/ CleanupWorktree)

\* ---- Safety Invariants ----

\* 1. Subscription mode (and auto when subscription exists) NEVER leaks API keys to child processes
NoAccidentalApiBilling ==
    (phase \in {"planned", "running", "verifying", "succeeded"}) =>
        (((authMode = "subscription") \/ (authMode = "auto" /\ subPresent)) =>
            (authSourceUsed = "subscription" /\ childHasApiKey = FALSE))

\* 2. Active runs never delegate back into caller's own model family
NoSameFamilyDelegation ==
    (phase \in {"planned", "running", "verifying", "succeeded"}) =>
        (targetFamily /= callerFamily)

\* 3. Child invocation depth never exceeds MaxDepth
RecursionBounded ==
    (phase \in {"planned", "running", "verifying", "succeeded"}) =>
        (depth + 1 <= MaxDepth)

\* 4. Effective reasoning effort is strictly capped at high (never xhigh/max)
EffortCappedAtHigh ==
    effectiveEffort \in {"none", "low", "medium", "high"}

\* 5. Read-mode runs never succeed if the working tree was mutated
ReadModeIntegrity ==
    (phase = "succeeded" /\ mode = "read") => (repoMutated = FALSE)

\* 6. Read-mode runs never allocate a worktree, and failed runs never leak one
WorktreeSafety ==
    /\ (mode = "read" => worktreeActive = FALSE)
    /\ (phase = "failed" => worktreeActive = FALSE)

\* 7. No child process/group survives outside the active running phase (cancel/timeout/exit)
NoOrphanedChild ==
    (phase /= "running") => (childAlive = FALSE)

\* 8. Cumulative execution time across all attempts never exceeds TotalBudget
TotalBudgetBounded ==
    elapsed <= TotalBudget

\* 9. Explicit --retries 0 runs at most 1 attempt
ZeroRetriesRespected ==
    (retriesRequested = 0) => (attempt <= 1)

\* 10. Runs with non-empty permission_denials never report success
NoSilentPermissionDenial ==
    (phase = "succeeded") => (permissionDenied = FALSE)

\* ---- Liveness ----
EventuallyTerminates == <>(phase \in TerminalPhases)

====
