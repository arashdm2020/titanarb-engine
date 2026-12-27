# P06.3-S server preparation

Baseline `bcee8ed60c592566a3beb80a69c31b24a3333b01`. The isolated clone at `/opt/titanarb-v2/repo` is on `feature/v2-p03-replay` at `f9aa81a0a50021495da203bba7bf2270f5ed2be2`, a descendant of the baseline. This report supersedes the earlier SSH timeout inventory. Migration validation remains **BLOCKED** by capacity.

## Inventory

Passwordless Windows OpenSSH with strict host-key checking succeeded. Host `srv2160888`, Ubuntu 24.04.5 LTS, Linux 6.8.0-147-generic, x86_64. AMD EPYC 9355P, **2 logical CPUs**. RAM 7.8 GiB total, 6.2 GiB available, no swap. Root ext4 on 100G virtual disk, 96G filesystem, 85G available. ROTA=0 indicates nonrotational storage; physical NVMe and bandwidth are unverified. Initial load averages 0.14/0.39/0.45, final 0.09/0.34/0.43. Initial vmstat idle 85–95% after the first sample. Git 2.43.0 and Docker Compose 5.8.1 available. Go, Foundry, Anvil, Node and solc were not on PATH. GitHub DNS and HTTPS clone succeeded.

The minimum 4 vCPU and 8 GB RAM targets are not met. Existing workloads share the host. No heavy tests or toolchain installations were started. Linux build, unit, race, vet and Foundry validation remain outstanding. No resource limits were applied to running workloads.

## Isolation and integrity

Created the dedicated system account `titanarb-v2` and directories `/opt/titanarb-v2`, `/var/lib/titanarb-v2`, `/var/lib/titanarb-v2/evidence`, `/var/log/titanarb-v2` with mode 0750. Cloned as the dedicated account at reduced CPU priority. Transferred only the two named RPC settings to `/var/lib/titanarb-v2/rpc.env`, mode 0600, owned by that account. Both values parsed as HTTPS URLs; no values were logged or committed. Free allowance and billing remain unverified. No RPC calls were made.

The before/after container lists contained the same 21 IDs. One worker was already restarting and one application already unhealthy at the initial inventory. Their conditions persisted. No Docker or service mutation was initiated. Initial network and volume names were listed; final inventory was hashed, so full equality of network and volume configurations was not independently established. No container start-time or configuration comparison was captured. Listening ports were inspected initially; no port was opened. Existing service health cannot be fully certified.

## Boundaries and rollback

AC05 and AC06 remain BLOCKED. No signer, transaction, engine service, deployment or expenditure was initiated. No roadmap change. Obtain adequate capacity or an approved alternative host before bounded Linux validation. Verify resource headroom and toolchain integrity before installing project-local tools. RPC use requires independently verified free allowance, billing semantics and owner approval of a bounded plan.

Rollback after confirming ownership and absence of running TitanArb processes may remove only the four explicitly created TitanArb directories, including the cloned repository and secret file, and the dedicated `titanarb-v2` account. Preserve any needed evidence before removal. No unrelated Docker or system cleanup is authorized.
