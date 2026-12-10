# Packstring roadmap

**Goal:** the most reliable way to run a multi-GPU local LLM server on Windows. Run separate models on each card at the same time, or split one model across cards.

Packstring manages llama-swap and llama.cpp. It doesn't replace them. It isn't a chat, RAG or agent app either: clients such as OpenCode or Open WebUI connect to its API.

Open work is tracked in the [public issues](https://github.com/Packstring/packstring-llama-swap-gui/issues), and the stages are [milestones](https://github.com/Packstring/packstring-llama-swap-gui/milestones). Linked numbers are public issues. "Old #" numbers refer to the maintainer's earlier private tracker and have no public page. Priority labels:
- **P0**: needed before Packstring can replace LM Studio.
- **P1**: makes it better than the current setup.
- **P2**: later.

## Where things stand (2026-12-09)

Stages 1 to 7 are done, except AMD power limits on Windows. [Stage 8](#stage-8-easy-to-start-easy-to-keep-current-planned) is planned: installing and updating llama-swap, a first-run guide, end-to-end UI tests, update checks, notifications, and an accessibility pass. Intel GPU support ([#10](https://github.com/Packstring/packstring-llama-swap-gui/issues/10)) is implemented and fixture-tested; its Windows acceptance test ([#13](https://github.com/Packstring/packstring-llama-swap-gui/issues/13)) remains open because this host has no Intel GPU. The latest release is **v0.1.37** (2026-12-09). It adds a System, Light or Dark appearance choice at the bottom of the sidebar, is tested against llama-swap v279, and makes the Windows service re-read llama-swap's version each time it starts llama-swap, so an in-place llama-swap upgrade shows the right version. v0.1.36, the same day, was the first with Stage 7: Packstring budgets system RAM and commit next to VRAM, checks commit before a launch, recognises lookup tables and per-layer KV, picks `dio` or `mmap` per model, tunes `--moe-cache-mib`, and warns when a running model keeps paging from disk. It also imports an existing llama-swap config, shows GPU energy and electricity cost, and shows measured memory per GPU for each loaded model. v0.1.35 (2026-12-07) added uninstalling the per-user copy and put the real version in the exe's file properties. v0.1.34 (2026-12-04) stopped offering a per-user copy to Scoop and winget installs. v0.1.33, the same day, was the first release with Stage 6 and the first published only by the public repo.

**Built and tested on the dev machine:**
- **GPU lanes.**
  - One model per card, with CUDA on the NVIDIA card and ROCm or Vulkan on the AMD card at the same time.
  - Drag-and-drop moves between cards.
  - One model split across both GPUs, which passed its acceptance test.
- **Windows service.** Inference keeps running with nobody logged in. The LAN gateway runs inside the service, and loaded models come back after llama-swap restarts.
- **Diagnosis.**
  - Persistent, searchable logs.
  - Diagnosis of model failures.
  - Diagnostic bundle export.
  - Crash detection that runs on every page.
- **Safe LAN API.** It needs keys, gives clear firewall and port errors, schedules models for LAN clients, and keeps per-key usage with optional quotas.
- **Config.** Snapshots, preview and rollback. Saves no longer cut off requests in flight.
  - **Config import.** Existing hand-written configs can be copied through a reviewed diff; macros, groups, matrix routing, peers, hooks and raw-only model commands remain intact.
- **Builds and models.**
  - Official llama.cpp builds for CUDA, ROCm and Vulkan, with automatic backend selection.
  - Explore on Hugging Face, with task and MoE filters.
  - A models library with fit badges.
  - Presets.
- **Measurements.**
  - Live performance dashboard with generation and prompt trends, average tok/W, GPU power against a known limit, and fan telemetry when exposed by the driver.
  - Optional GPU-only energy usage and electricity cost per million generated tokens from measured counters or integrated measured power samples.
  - Request history.
  - Benchmarking across backends.
  - VRAM calibration.
  - Per-load memory breakdowns from `llama-server`'s own load log at log level 4 for weights, KV cache, compute, draft and vision buffers, including host RAM, with estimate-versus-measured totals. New Packstring models enable it by default; existing model cards offer a previewed next-load change that adds about 250 log lines.
  - Placement recommendations.
  - GPU temperature and power where the vendor provides a supported source.
  - Model loading progress.
- **Tuning.**
  - Per-model llama-server settings, and a settings sweep ("overclocking") that finds each model's best settings.
  - Quick tune with versioned apply and rollback to llama-swap.
  - Deep tune: screening, grid search, workload replay, maximum context, KLD, needle and tool-call checks, soak, and router-mode INI export.
  - Backend A/B per lane, build pinning per model, and re-checks when a build changes.
  - Per-model chat templates with a tool-call test, and one-click Gaming mode.
- **Power.** NVIDIA power profiles and a power sweep scored in tok/s and tok/W, with stock limits restored after a sweep, crash, driver reset or exit.
- **Profiles.** Workload profiles with safe switching, time-based scheduling, and scheduling that's aware of agent workloads.
- **More than one machine.**
  - A Linux host agent.
  - A host contract and an admin API using mTLS.
  - A combined model catalog across hosts, with per-host LAN inference URLs.
  - Remote load, unload and swap.
- **Releases.** Versioned GitHub Releases with a Windows zip and a Linux agent tarball, and CI required on `main`.
- **Install and uninstall.** An in-app per-user install with optional shortcuts, and an uninstall button that removes the copy and shortcuts and keeps settings, builds and models. Also installable with Scoop; winget is in review.

**Not done yet:**
- Intel GPU hardware acceptance for the implemented SYCL/Vulkan support ([#13](https://github.com/Packstring/packstring-llama-swap-gui/issues/13)); the test is in [`docs/MVP-SPEC.md`](MVP-SPEC.md). Help from anyone with an Intel Arc card is welcome.
- AMD power limits on Windows, which need an ADLX helper ([#12](https://github.com/Packstring/packstring-llama-swap-gui/issues/12); NVIDIA is done). Help is welcome.
- Code signing through SignPath Foundation: the [code signing policy](../CODE_SIGNING.md) is published and the application is next; see [Public release](#public-release).
- winget listing: 0.1.37 is submitted and awaiting review. (Scoop works now through [Packstring/scoop-bucket](https://github.com/Packstring/scoop-bucket).)

## Stage 1: Stabilise (done)

Docs that match the code, real releases, CI enforced, and the core promise proven on real hardware.

| Old # | Issue | Priority | Status |
|---|---|---|---|
| #1 | Update README and MVP-SPEC to match what is built | P0 | Done 2026-11-23 |
| #2 | Versioned releases: tag to GitHub Release with the exe | P0 | Done 2026-11-25 |
| #3 | Protect main: require CI to pass | P1 | Done 2026-11-24 |
| #4 | Acceptance test: independent lanes on mixed hardware | P0 | Passed 2026-11-23 |
| #5 | Acceptance test: one model split across both GPUs | P0 | Passed 2026-11-27 |
| #33 | Remove or fix the early-preview placement tab | P1 | Done 2026-11-23 |
| #48 | Path and file handling hardening from the code review | P1 | Done 2026-11-24 |

## Stage 2: Dependable (done)

Inference that keeps running without the GUI and explains itself when something fails. **Exit:** LM Studio can be retired.

| Old # | Issue | Priority | Status |
|---|---|---|---|
| #6 | Persistent, searchable logs | P0 | Done 2026-11-23 |
| #7 | Model failure diagnostics | P0 | Done 2026-11-23 |
| #8 | Diagnostic bundle export | P1 | Done 2026-11-24 |
| #9 | Windows service mode | P0 | Done 2026-11-26 |
| #10 | Safe LAN API access | P0 | Done 2026-11-25 |
| #11 | Config snapshots, preview and rollback | P0 | Done 2026-11-25 |
| #12 | Runtime compatibility checks and flag catalogue | P0 | Done 2026-11-24 |
| #13 | Acceptance test: failure and recovery | P0 | Passed 2026-11-27 |
| #14 | Acceptance test: unattended operation | P0 | Passed 2026-11-27 |
| #31 | Config saves cut off in-flight requests on every GPU | P0 | Done 2026-11-23 |
| #32 | Capacity pools ignore VRAM used by other apps | P1 | Done 2026-11-24 |
| #47 | Concurrency and hang fixes from the code review | P0 | Done 2026-11-23 |

## Stage 3: Measurably better (done)

Decisions based on measurements, not assumptions.

| Old # | Issue | Priority | Status |
|---|---|---|---|
| #15 | Live performance dashboard | P1 | Done 2026-11-25 |
| #16 | Request history | P1 | Done 2026-11-26 |
| #17 | Model benchmarking across backends | P1 | Done 2026-11-25 |
| #18 | Smart placement recommendations | P1 | Done 2026-11-25 |
| #19 | VRAM estimate calibration | P1 | Done 2026-11-25 |
| #20 | Model presets | P1 | Done 2026-11-24 |
| #21 | Workload profiles with safe switching | P1 | Done 2026-11-25 |
| #22 | Model loading progress | P1 | Done 2026-11-24 |
| #23 | GPU temperature and power where supported | P1 | Done 2026-11-26 |
| #24 | Download and build management polish | P1 | Done 2026-11-25 |
| #67 | Explore: filter by task and MoE | P1 | Done 2026-11-25 |

## Stage 4: Beyond one machine (done except Intel)

| Old # | Issue | Priority | Status |
|---|---|---|---|
| #25 | Multiple inference hosts | P2 | Done 2026-12-01 |
| #26 | Automatic backend selection | P2 | Done 2026-11-25 |
| #27 | Split-ratio auto-tuning | P2 | Closed 2026-11-25; continued in [#1](https://github.com/Packstring/packstring-llama-swap-gui/issues/1) |
| #28 | Agent-aware workload scheduling | P2 | Done 2026-11-26 |
| #29 | Time-based profile scheduling | P2 | Done 2026-11-25 |
| #30 | Remote administration UI | P2 | Done 2026-12-01 |
| [#10](https://github.com/Packstring/packstring-llama-swap-gui/issues/10) | Intel GPU support (SYCL and Vulkan builds) | P2 | Implemented; Intel hardware acceptance open in [#13](https://github.com/Packstring/packstring-llama-swap-gui/issues/13) |

**Also shipped outside the milestones:**
- **Tuning:**
  - per-model llama-server settings (#82)
  - the settings sweep, called "overclocking" (#83)
- **Service mode fixes:** #99, #107–#110, #124–#126
- **Installer and LAN polish:** #122, #123, #127–#129
- **VRAM estimate:** the vision projector fix (#130)
- **Multi-host phases 1 and 2:** #141, #143

## Stage 5: Tuner and companion (done)

These are the "Now" items from the must-have research (2026-12-01). The aim is to make Packstring the tuner and placement brain for llama-swap, not a second copy of what llama-swap now does itself.

| # | Issue | Size | Priority | Status |
|---|---|---|---|---|
| [#1](https://github.com/Packstring/packstring-llama-swap-gui/issues/1) (old #172) | Quick auto-tuner with versioned apply and rollback to llama-swap | M | P1 (highest value) | Done 2026-12-01 |
| [#2](https://github.com/Packstring/packstring-llama-swap-gui/issues/2) | Per-GPU headroom fitter and "will it fit on GPU X" check before load; iGPU excluded by default | S–M | P1 | Done 2026-12-01 |
| [#3](https://github.com/Packstring/packstring-llama-swap-gui/issues/3) | Companion integration: llama-swap peers in the model catalogue (v276+), `fit` selectors for duplicate local entries and `spillover` to peers (v273+) through the config preview, and llama-swap's GPU gauges on the Performance page (v278+). Profiles aren't emitted: there is no clear pin mapping yet | M | P1 | Done 2026-12-01 |

Stage 6 continues this work.

Quick tune skips an individual candidate that fails to load, answer or finish in
time, and reports it as a warning; default-run failures and cancellation still
fail or cancel the tune.

Quick tune deliberately defers power profiles. Deep tune covers screening, grid search, workload replay, maximum context, cache and output-quality gates, soak/confirmation, tool-call checks and router-mode INI export.

## Stage 6: Deep tuning and power (done except AMD power limits)

These are the "Next" items from the same research. They build on Stage 5 and shipped in v0.1.33.

| # | Issue | Size | Priority | Status |
|---|---|---|---|---|
| [#4](https://github.com/Packstring/packstring-llama-swap-gui/issues/4) | Deep tuner: screening, grid search, speculative decoding and KV knobs, workload replay from request history, KLD/needle/tool-call gate, soak, router-mode INI export | L | P2 (high value) | Done 2026-12-02 |
| [#5](https://github.com/Packstring/packstring-llama-swap-gui/issues/5) | Power profiles: NVML caps (Windows and Linux agent), ADLX on AMD, energy-counter scoring, watchdog revert | M | P2 (high value: 16–45% more tok/W) | NVIDIA done 2026-12-01; AMD (ADLX) open in [#12](https://github.com/Packstring/packstring-llama-swap-gui/issues/12) |
| [#6](https://github.com/Packstring/packstring-llama-swap-gui/issues/6) | Backend A/B per lane (Vulkan vs ROCm vs CUDA), build pinning per model, re-validation on build change | M | P2 (high value) | Done 2026-12-01 |
| [#7](https://github.com/Packstring/packstring-llama-swap-gui/issues/7) | Per-model chat-template override with a tool-call test; one-click "Gaming mode" | S | P2 (medium–high) | Done 2026-12-01 |
| [#8](https://github.com/Packstring/packstring-llama-swap-gui/issues/8) | Per-key usage accounting and quotas on the LAN API | M | P2 (medium) | Done 2026-12-01 |

## Stage 7: Memory and storage (done)

Big MoE models keep experts in system RAM, newer models ship tables meant to stay in RAM or on the SSD, and several loaded models share one RAM pool. Packstring budgets VRAM but not RAM, so this stage makes system RAM and the SSD first-class. The research and design are in [`docs/design/memory-and-storage.md`](design/memory-and-storage.md). Start with [#14](https://github.com/Packstring/packstring-llama-swap-gui/issues/14): its measurements set the numbers the others use. All of it shipped in v0.1.36.

| # | Issue | Size | Priority | Status |
|---|---|---|---|---|
| [#14](https://github.com/Packstring/packstring-llama-swap-gui/issues/14) | Measure RAM, commit and SSD behaviour of MoE and lookup-table models on the dev box | S | P1 (first) | Done 2026-12-08 |
| [#15](https://github.com/Packstring/packstring-llama-swap-gui/issues/15) | Split the RAM estimate into commit, mapped and shared memory | M | P1 | Done 2026-12-08 |
| [#16](https://github.com/Packstring/packstring-llama-swap-gui/issues/16) | Host-RAM capacity pool next to the GPU pools; explicit `--cache-ram` | M | P1 | Done 2026-12-08 |
| [#17](https://github.com/Packstring/packstring-llama-swap-gui/issues/17) | Windows memory probes: commit check before launch, per-process measurement, sysmem-fallback detection and measured margins | M | P1 | Done 2026-12-08 |
| [#18](https://github.com/Packstring/packstring-llama-swap-gui/issues/18) | Lookup-table tensors and per-layer KV across model families (Qwen4, Gemma per-layer embeddings, Engram, SSM/linear attention, sliding window) | M–L | P1 | Done 2026-12-08 |
| [#19](https://github.com/Packstring/packstring-llama-swap-gui/issues/19) | Flag catalog: `--load-mode`, `--lazy-mode`, `--fit-target`, `-cmoe`, `--moe-cache-mib`, MTP | S–M | P2 | Done 2026-12-08 |
| [#20](https://github.com/Packstring/packstring-llama-swap-gui/issues/20) | Tune `--moe-cache-mib` in the MoE spill regime; prefer single-vendor backends for it | M | P2 | Done 2026-12-08 |
| [#21](https://github.com/Packstring/packstring-llama-swap-gui/issues/21) | Load mode per model (`dio` or `mmap`), one load at a time | S–M | P2 | Done 2026-12-08 |
| [#22](https://github.com/Packstring/packstring-llama-swap-gui/issues/22) | Storage awareness: drive type, disk writes, Defender and Dev Drive advice, thrash warning | M | P2 | Done 2026-12-09; thresholds calibrated with a cold cache and locked memory (512 faults/s or 128 MiB/s, sustained 6 s). Cold `dio` loads are ~1.8× faster for fully offloaded models and no faster for partial offload; lazy mode made no difference under pressure |
| [#23](https://github.com/Packstring/packstring-llama-swap-gui/issues/23) | Record the Strata decision | S | P2 | Done 2026-12-08 |

## Stage 8: Easy to start, easy to keep current (partly done)

Stages 1 to 7 made Packstring capable. The first hour and keeping things current are still hard:
- **llama-swap.** It has to be installed and upgraded by hand.
- **Updates.** Packstring never says when a new version exists.
- **First run.** The first-run card stops after installing Packstring itself.
- **Finding your way.** Nothing introduces the nine pages.
- **UI checks.** The pages are only checked by eye.

Start with [#25](https://github.com/Packstring/packstring-llama-swap-gui/issues/25); the first-run guide builds on it, and the UI tests can run alongside.

| # | Issue | Size | Priority | Status |
|---|---|---|---|---|
| [#25](https://github.com/Packstring/packstring-llama-swap-gui/issues/25) | Install and update llama-swap from Packstring: verified download, backup, update through the service, automatic rollback | M | P1 (first) | Done in code; pending a real Windows service check |
| [#27](https://github.com/Packstring/packstring-llama-swap-gui/issues/27) | First-run guide: from nothing to a first answer | M | P1 | Planned; needs [#25](https://github.com/Packstring/packstring-llama-swap-gui/issues/25) |
| [#26](https://github.com/Packstring/packstring-llama-swap-gui/issues/26) | End-to-end UI tests on the demo and server builds | M | P1 | Demo suite done; server suite still to come |
| [#28](https://github.com/Packstring/packstring-llama-swap-gui/issues/28) | Opt-in check for new Packstring releases | S | P2 | Done 2026-12-10 |
| [#29](https://github.com/Packstring/packstring-llama-swap-gui/issues/29) | Windows notifications for crashes and warnings | S | P2 | Planned |
| [#30](https://github.com/Packstring/packstring-llama-swap-gui/issues/30) | Accessibility pass in both themes | S–M | P2 | Planned; uses [#26](https://github.com/Packstring/packstring-llama-swap-gui/issues/26) |
| [#31](https://github.com/Packstring/packstring-llama-swap-gui/issues/31) | Guided tour of the app: starts on first visit, restarts from a sidebar button | S | P2 | Planned; complements [#27](https://github.com/Packstring/packstring-llama-swap-gui/issues/27) |

## Not planned

- **Strata:** Packstring will not integrate Strata or build a competing engine ([#23](https://github.com/Packstring/packstring-llama-swap-gui/issues/23)). Since v0.2.16 Strata has been its own engine, with its own flags, per-model engines and support for only a few model families. It has no Vulkan support, so it cannot span the XTX and 4070 in one process; it also has no security audit and recommends an elevated scheduled task. Packstring does not download or run third-party installers. Instead, Packstring will tune mainline llama.cpp's `-ncmoe`, `-ot` and `--moe-cache-mib` options ([#20](https://github.com/Packstring/packstring-llama-swap-gui/issues/20)). Users may point a llama-swap entry at an OpenAI-compatible server they installed and started themselves; that counts only as declared capacity. Revisit if Strata gains Vulkan support and a `llama-server`-compatible CLI, an independent test shows it is more than 1.5× faster than tuned mainline on models in use, or mainline's expert cache stalls on Vulkan and ROCm.

## Public release

The maintainer's private repo stays the working repo. `main` and the `v*` tags mirror automatically to the public repo, [Packstring/packstring-llama-swap-gui](https://github.com/Packstring/packstring-llama-swap-gui).

| Old # | Issue | Status |
|---|---|---|
| #156 | Relicense under Apache-2.0 | Done 2026-12-01 |
| #157 | Claim the org and create the public repo | Done 2026-12-01 |
| #158 | Scan and scrub the full git history | Done 2026-12-01 |
| #159 | Automatic mirror of main and tags | Done 2026-12-01; community PRs follow [MAINTAINING.md](MAINTAINING.md#taking-a-community-pr) |
| #160 | One workflow set for both repos via a `RUNNER` variable | Done 2026-12-02; releases publish from the public repo only |
| #161 | Ship LICENSE, NOTICE and third-party licence texts in both archives | Done 2026-12-01 |
| #162 | Build attestations and verification instructions | Done 2026-12-01 |
| #163 | Unsigned first release: SmartScreen guidance and a one-command build | Done 2026-12-01 |
| #164 | SignPath Foundation code signing | Policy page done 2026-12-04; application and signing step open |
| #165 | Security pass before going public | Done 2026-12-01 |
| #166 | Public README, disclaimers and positioning | Done 2026-12-01 |
| #167 | PR review without Gemini on the public repo | Done 2026-12-01 |

## Principles

- **Reuse llama-swap.** Use its log streams, activity database, metrics, peers, `fit` selectors, groups and routing. Don't build a second proxy, scheduler or request store.
- **Measured beats estimated.** Recommendations say whether they rest on a benchmark, an estimate or nothing yet.
- **Never reconfigure running models silently.** Every change that unloads something is previewed first, and every tuner result can be rolled back.
- **Private by default.** The API listens on loopback only, and LAN sharing is a deliberate step. Request bodies are never logged unless that's turned on.
