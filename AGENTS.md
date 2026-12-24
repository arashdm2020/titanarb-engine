# TitanArb V2 handoff

Read the **Resume here** section of TITANARB_V2_IMPLEMENTATION_ROADMAP.md first. It owns the next work order. Check the latest evidence, branch ancestry and worktree against that cursor. Preserve local changes. If evidence and cursor disagree, reconcile them before proceeding. Never restart completed work based on older chat prompts.

Read only the assigned roadmap row, corresponding Master requirements and Acceptance gate, plus relevant source and evidence. Follow the Economic Model for units. Use English repository artifacts. Respect the user's requested scope. A plan alone authorizes no implementation or promotion.

- Work on one assigned milestone. Use feature/v2-p03-replay for P03 subdivisions. Preserve chain portability, existing gates and no-send boundaries. No UI before AC10.
- Under Roadmap §6, exhaustive historical acquisition and research are deferred. Use targeted replay with verified canonical inputs. Future free RPC use requires verified allowance, explicit limits and an assigned scope. B3 owns independent balance and storage pre-state verification. Keep development prerequisites separate from acceptance and promotion. The AC03 alternative production evidence route requires separate owner approval.
- For code changes run applicable regression tests and Go build, test, race and vet from go/. Record real failures and skips. Use pinned fork checks where required. Documentation-only edits require consistency and link checks.
- Track tested SHA, inputs, commands, results, unknowns, rollback and exact next task in the phase report and roadmap cursor. Keep large datasets and sensitive details outside Git. Separate implementation completion from gate status.
- Commit scoped changes and push the feature branch when authorized. Verify remote SHA. No force push, PR, merge, spending, live configuration changes or deployment by default. Stop after the assignment and report blockers concisely.
