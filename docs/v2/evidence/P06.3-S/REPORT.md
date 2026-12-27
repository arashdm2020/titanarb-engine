# P06.3-S server preparation

## Owner override validation

The owner accepted the existing 2-vCPU, 7.8-GiB host for bounded development. This supersedes the earlier capacity blocker below. Baseline `b850791d62cdca52a0a2b26517e64056b72b011a`. The report commit identifies the resulting revision.

Headroom before testing was 6.2 GiB available RAM and 85 GiB disk. Final available RAM was 6.3 GiB and disk 83 GiB. Load averages moved from 0.15/0.32/0.41 to 1.11/1.09/0.80. TitanArb directory grew from 461 MB to 1.7 GB, below the 20 GiB budget at checkpoints. Disk was sampled during and after runs, not continuously enforced.

Transient systemd units ran as `titanarb-v2` with CPUQuota=100%, MemoryHigh=1536M, MemoryMax=2048M, Nice=10, GOMAXPROCS=1 and GOFLAGS=-p=1. The first unit reported 657.4 MiB memory peak, 95.4 CPU seconds and 125.7 elapsed seconds. The race/Foundry unit reported 394.5 MiB peak, 163.5 CPU seconds and 235.7 elapsed seconds. No swap was used.

Project-local Go 1.26.4 and Foundry 1.5.1 were downloaded with SHA-256 checks against official release metadata. Zig 0.14.1 supplied the C compiler for CGO, and solc 0.8.19 was checked against the Solidity binary manifest. No system toolchain was changed. Go build, uncached unit tests and vet passed in 67, 50 and 9 seconds. The initial race command failed because CGO was disabled. With the local Zig compiler, the race suite passed in 193 seconds. Offline Foundry passed 40 tests and skipped one in 43 seconds. Logs remain in `/opt/titanarb-v2/evidence`.

All 21 container IDs remained present. Network ID and volume name hashes matched before and after. The combined container ID/start/restart hash changed. The pre-existing `delta-management-worker-1` was restarting and reached 11,305 restarts; per-container starting counts were not retained, so the complete restart delta cannot be verified. No container configuration digest was captured initially. The pre-existing unhealthy application was not modified. No service or Docker operation affecting workloads was initiated. Full configuration and service health equivalence remain unverified.

No live RPC, signing, broadcasting or expenditure. RPC settings remain provisioned with mode 0600; free allowance remains unverified. AC05 and AC06 remain BLOCKED. Linux validation completed, while canonical deployment qualification and P07 remain unauthorized pending their gates.

The generated change to `foundry.lock` was restored in the isolated clone. Rollback may remove only the explicitly created TitanArb resources after checking ownership and stopped transient units. Preserve evidence and secrets as needed.

## Earlier inventory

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
