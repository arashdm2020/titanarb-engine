# ADR-004 · Hybrid trade sizing

Status **Proposed for owner review**
Recorded in P00 · R-10 · AC08

## Decision

Use a certified solver for proven classes and bounded deterministic search for remaining supported classes. Recheck candidate feasibility using exact evaluation.

## Rejected alternatives

A single linear grid can undersample the domain. A universal concavity assumption would exceed the available proof.

## Baseline evidence

A04–A05 establish the current sample ranking and first-pass admission. Sizing uplift and optimum gaps remain unmeasured. [P00 baseline](../v2/evidence/P00/BASELINE.md) · [Audit register](../v2/evidence/P00/AUDIT_REGISTER.md)

## Consequences

Compare against bounded exhaustive references and record the coverage and proof limits of large-domain comparisons.

## P08 implementation evidence

The certified bound applies only to distinct fixed-fee Uniswap V3 pools with verified state. Each hop's raw output is bounded by its initial marginal price times input: movement is adverse, fees cannot increase output, and integer output rounding cannot increase it. Multiplying the positive rates gives a route bound. Applying the approved slippage factor, subtracting principal, a lower bound on premium and the fixed calibrated cost yields a rational upper bound on conservative net profit. Flooring gives an integer upper bound. An interval is discarded only if it cannot improve the feasible incumbent (including the smaller-amount tie rule), or cannot reach the profit floor. Certification requires exhausting or soundly pruning every interval. This argument does not establish a bound for repeated pools or dynamic fees.

Other supported routes use bounded multiscale search and receive best-found qualification only. No global optimum is asserted for unvisited amounts. Final amounts are re-evaluated with the same exact local and P01 economics. See [P08 evidence](../v2/evidence/P08/REPORT.md). The ADR remains proposed for owner review.
