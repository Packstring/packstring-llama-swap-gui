# Packstring: a Windows GUI for llama-swap and llama.cpp

Run a different model on each GPU, including mixed NVIDIA, AMD and Intel cards, from one Windows app on top of llama-swap.

![Two GPU lanes running different models](docs/media/lanes.png)

Packstring is for people running llama-swap or llama.cpp on a Windows PC with more than one GPU. It also helps when a few machines need one view of their models and inference endpoints. It manages GPU lanes, official llama.cpp builds, service mode, and a keyed LAN API without becoming the chat client.

Packstring does not replace llama-swap. It is not a chat app. Use a client such as Open WebUI or OpenCode for chat and other workflows.

> Pre-release. The first releases are unsigned Windows builds. Packstring is not affiliated with llama-swap, llama.cpp, or LM Studio.

## What it does

- Shows one lane per GPU. Pin separate models to different cards, or split one model across cards.
- Works with mixed NVIDIA, AMD and Intel GPUs. Devices are matched by name and stable identity, not by a Windows, SYCL or Vulkan index.
- Finds existing llama.cpp builds and downloads official CUDA, ROCm/HIP, Vulkan and SYCL (Intel) Windows releases with SHA-256 checks.
- ROCm builds may need AMD's HIP SDK. Packstring adds its runtime folder to the model's PATH when it finds the SDK.
- SYCL builds may need Intel's oneAPI Base Toolkit. Packstring finds `ONEAPI_ROOT` or the default `%ProgramFiles(x86)%\Intel\oneAPI` install and adds its runtime folders to the model's PATH. The Intel graphics driver still provides the Level Zero loader.
- Estimates VRAM use, recommends placements, benchmarks backends, and provides per-model tuning.
- Recognises lookup tables and hybrid-attention models from GGUF headers. Lookup tables stay on the CPU with explicit lazy mmap loading when the selected build advertises the required flags; unfamiliar large table-like tensors are called out on the model card.
- Shows what a loaded model actually used on each GPU: weights, KV cache, compute buffers, draft or vision buffers, host RAM, and the pre-load estimate beside the measured total.
- Splits each model's host estimate into Windows commit, file-mapped resident pages, and expected GPU shared-memory spill. GPU allocations are included in commit because WDDM backs them with system commit; mapped pages are shared once by resolved model path.
- Adds a `ram` capacity pool beside the GPU pools. It is sized from the Windows commit limit minus configurable headroom, while mapped pages and `--mlock` are checked separately against physical RAM. Generated models always write an explicit `--cache-ram` (1024 MiB by default, 0 to disable).
- Before loading, checks the predicted private commit plus the measured safety margin. While a model runs, the Models and GPU lanes pages show its private commit, working set, and per-adapter shared system memory. A growing shared counter on the RTX 4070 is diagnosed as possible driver spill and only suggests NVIDIA's “Prefer No Sysmem Fallback” setting; Packstring never changes driver settings.
- The memory breakdown comes from `llama-server`'s own load log at log level 4. Existing models stay unchanged; their lane card can preview a `-lv 4` change for the next load (about 250 extra log lines), while newly added models use it by default.
- Shows generation and prompt speed trends, average tok/W, GPU power against a known limit where available, and fan telemetry where the driver reports it.
- Optionally shows measured GPU-only energy and electricity cost over the selected window; it never estimates whole-system power.
- Offers explicit NVIDIA power profiles and a power sweep with tok/s and tok/W scoring. The service restores stock limits after a sweep, crash, driver reset or exit; AMD Windows limits need an ADLX helper that isn't written yet ([#12](https://github.com/Packstring/packstring-llama-swap-gui/issues/12)).
- Lets each model use its default chat template, a built-in template name, or a `.jinja` file; the model card includes a small tool-call test.
- Has one-click Gaming mode: it unloads the remembered local models, holds Packstring gateway requests with a clear `503`, and restores those models when turned off. Direct clients sent straight to llama-swap are not held.
- Compares the installed Vulkan and vendor backends for a lane with the same settings and a short quality check. It shows skipped builds, and changing to the winner goes through a config preview.
- A model can follow its lane's build or pin an exact installed build. Pinned builds remember the last good load and quality check; measurements show when a build, GPU identity, or driver has made them stale and offer a re-check.
- Runs a roughly ten-minute Quick tune for a model's current multi-GPU placement, compares measured prompt and generation speed with the defaults, and applies a real win through a reviewed config diff. Applied tunes are fingerprinted, versioned per model, and can be rolled back. A candidate that fails to load or answer is skipped and reported; cancellation stops the tune.
- In the MoE spill regime, Quick and Deep tune also test the hot-expert GPU cache at zero, about ten percent of the expert weights, and the available GPU pool. The cache is charged to VRAM, cannot win after a prompt-speed loss over 15%, and is rejected when its measured backend-specific Windows commit cost will not fit. Cache replies are checked by task answer rather than exact wording; single-vendor CUDA or ROCm builds are preferred when they are available.
- Runs a background Deep tune for overnight screening and coarse-to-fine search. It replays Agent, Chat and Serve workloads from request history, checks fit and quality (including KLD/top-1 agreement, needle retrieval, tool calls, and an optional soak), confirms the measured gain, records dropped knobs and fingerprints, and applies only candidates that pass through the same config preview. It can also export llama.cpp router-mode model presets as an INI file.
- Checks whether a model will fit before it loads, keeping a per-GPU headroom free (1.5 GiB by default). A load that clearly won't fit is refused with the numbers; integrated GPUs are left out unless you opt in.
- The model form chooses a load mode per model from the build's flag catalogue and live commit headroom. Fully GPU-offloaded models may default to `dio`; CPU experts, lookup tables, partial offload and tight commit headroom default to `mmap`. Older builds never receive direct I/O, and the form explains the choice.
- Restored models load one at a time (those in `hooks.on_startup.preload` first), and their measured load durations are kept in History.
- Saves workload profiles and switches between them by hand or on a schedule.
- Works with newer llama-swap features when they're available: shows llama-swap peers in the model catalogue, suggests `fit` and `spillover` selectors through the config preview, and shows llama-swap's own GPU readings. Each feature says which llama-swap version it needs.
- Runs llama-swap in the desktop app or as the optional `PackstringLlamaSwap` Windows service.
- Checks the official `mostlygeek/llama-swap` releases when you ask, previews the installed → newest version and upstream release notes, then downloads and SHA-256-verifies the Windows x64 zip only when you click Install or Update. Updates keep `llama-swap.exe.bak`, and a confirmed Roll back action restores it; the manual route remains supported if you prefer to manage the executable yourself.
- Keeps logs and request history, diagnoses model failures, and previews config changes before saving.
- Imports an existing hand-written `config.yaml` through the same preview and diff, preserves raw llama-swap features, and lets you adopt only the `llama-server` models Packstring can parse safely.
- Exposes only OpenAI-compatible inference routes through its optional keyed LAN gateway. It never exposes llama-swap's management API.
- Tracks body-free daily requests and reported tokens per LAN key and model, with optional daily-token, per-minute-request, and concurrent-request limits.
- Pairs with Linux hosts running `packstring-agent`: see their GPUs and models, browse one model catalogue across hosts, and load, unload or swap models remotely.
- Has a light and a dark theme. The buttons above the text size at the bottom of the sidebar follow Windows (System) or fix Light or Dark; the title bar and config editor switch with the page.
- Includes an Explore page for Hugging Face GGUF models, with fit estimates and the model-card licence when Hugging Face provides one.
- Optionally checks once a day for new Packstring releases; it is off by default and never installs updates.

## Screenshots

<table>
  <tr>
    <td><img src="docs/media/lanes.png" width="280" alt="GPU lanes"></td>
    <td><img src="docs/media/performance.png" width="280" alt="Live speed of each loaded model"></td>
    <td><img src="docs/media/catalog.png" width="280" alt="Model catalogue across hosts"></td>
  </tr>
  <tr>
    <td align="center">GPU lanes</td>
    <td align="center">Live model speed</td>
    <td align="center">Model catalogue across hosts</td>
  </tr>
</table>

## How it compares

- Running llama-swap by hand gives the upstream configuration surface. Packstring adds GPU lanes, placement forms, build management, and previews around it.
- LM Studio is a polished chat app; Packstring is not a chat app. Packstring focuses on per-GPU lanes for llama-swap, including mixed NVIDIA and AMD cards.
- If you use Ollama, Packstring is a different layer: it manages llama-swap and llama.cpp, with explicit device placement and official Windows builds.
- Packstring can run llama-swap as a Windows service and expose a keyed LAN API that forwards only inference routes.

## Supported

| Area | Supported now |
| --- | --- |
| llama-swap | v279 config schema. API and log behaviour tested against v277 and v279; versions older than v274 get a warning. Other versions may work, but are not guaranteed. |
| llama.cpp | Official Windows x64 release families named `bNNNNN`; Packstring selects builds that report usable devices. |
| Backends | CUDA for NVIDIA; ROCm/HIP for AMD; SYCL for Intel; Vulkan for all three and for mixed-vendor placement. |
| GPU vendors | NVIDIA and AMD, tested daily. Intel Arc and recent Intel integrated graphics are supported in code and fixture-tested; real Intel hardware testing is still pending. |
| Remote hosts | Linux hosts through `packstring-agent`; see the host design notes in [`docs/design/`](docs/design/). |

Packstring does not promise that a particular driver, runtime, llama.cpp build, or model will work on every machine. Check the diagnosis and logs when a model fails to start.

## Download and install

Download the Windows zip from [Releases](https://github.com/Packstring/packstring-llama-swap-gui/releases). There is no installer yet. On first run, open **Settings → Install and update llama-swap**, check the official release metadata, review the installed → newest version and upstream release notes, and click **Install**. Packstring downloads only after that click, verifies the checksum manifest, and extracts only `llama-swap.exe` into `%LOCALAPPDATA%\Packstring\llama-swap\`.

Updates are also manual: review the same preview, click **Update**, and Packstring stops llama-swap, keeps the previous executable as `llama-swap.exe.bak`, swaps in the verified file, checks `/v1/models` and the reported version, and starts it again. If the update fails, it restores the backup automatically. The **Roll back** button restores the last backup after confirmation. You can still download and manage a [llama-swap release manually](https://github.com/mostlygeek/llama-swap/releases) and set its executable path in Settings. If winget or Scoop installed llama-swap, Packstring leaves updates to that package manager.

Or install it with [Scoop](https://scoop.sh), which checks the download's SHA-256 and adds a Start menu shortcut:

```powershell
scoop bucket add packstring https://github.com/Packstring/scoop-bucket
scoop install packstring/packstring
```

Update it with `scoop update packstring`. A copy installed by Scoop (or, later, winget) leaves updates to that package manager, so Packstring doesn't offer to install its own per-user copy.

<!-- Add the winget command here once microsoft/winget-pkgs#496660 is merged. -->

Always verify the download before running the app (see [Verify a download](#verify-a-download)). The Windows zip and the Linux agent tarball both include `LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.md` and `THIRD_PARTY_LICENSES.txt`.

The first releases are unsigned. Windows SmartScreen may show **Windows protected your PC**. This is expected for an unsigned app: choose **More info**, then **Run anyway**. Packstring is applying to SignPath Foundation for free code signing; see the [code signing policy](CODE_SIGNING.md), which also covers privacy.

Unblock the zip before extracting it. In File Explorer, open the zip's **Properties**, select **Unblock**, and choose **Apply**. Or run:

```powershell
Unblock-File -Path .\packstring-*-windows-amd64.zip
```

On PCs with Smart App Control enabled, Windows may block an unsigned app outright. In that case, build Packstring from source as described below. Microsoft Defender can also report a false positive. Submit a file for review at [Microsoft's malware submission page](https://www.microsoft.com/en-us/wdsi/filesubmission).

### Verify a download

On Windows, check the zip against its `.sha256` file:

```powershell
$file = (Get-Item .\packstring-*-windows-amd64.zip).FullName
$expected = ((Get-Content "$file.sha256" -Raw).Trim() -split '\s+')[0]
$actual = (Get-FileHash $file -Algorithm SHA256).Hash.ToLowerInvariant()
if ($actual -ne $expected) { throw 'SHA-256 mismatch' } else { 'OK' }
```

On Linux, check the agent tarball:

```bash
sha256sum -c packstring-agent-*-linux-amd64.tar.gz.sha256
```

Releases built in this public repository also carry a build attestation, which proves the file was built here by GitHub Actions. With the [GitHub CLI](https://cli.github.com/):

```text
gh attestation verify <file> --repo Packstring/packstring-llama-swap-gui
```

### Uninstall

1. If you installed the Windows service: **Settings → Uninstall Windows service**.
2. If you turned on LAN sharing with a firewall rule: **Settings → LAN sharing → Remove rule**.
3. If you used the in-app install: **Settings → Installation → Uninstall Packstring**. It removes the installed copy and the shortcuts Packstring created; if that copy is the one running, Packstring quits and the copy is deleted once it has closed. Otherwise, **Remove shortcuts** removes just the shortcuts.
4. Quit Packstring from the tray, then delete what you no longer need:
   - the app, if you ran it from the zip: the folder you unzipped it to;
   - settings: `%APPDATA%\Packstring`;
   - downloaded llama.cpp builds: `%LOCALAPPDATA%\Packstring`;
   - service data, if you used the service: `%ProgramData%\Packstring` (needs an administrator).

Your models and your llama-swap `config.yaml` stay where you put them. A Scoop install is removed with `scoop uninstall packstring` (steps 1 and 2 still apply; Packstring hides its own uninstall for Scoop and winget copies).

### Model storage and SSD wear

The Models page shows the drive behind each model as NVMe SSD, SATA SSD, HDD, USB, network, or unknown. On Windows Packstring checks the model's volume and the physical disk behind it; volumes spanning more than one disk are reported as unknown. Network paths and mapped network drives are called out because lazy model tables and CPU-resident MoE experts can make them much slower. When a configured model uses `--lazy-mode` or CPU experts on slower storage, the card suggests `--lazy-mode off` or moving the model to a local NVMe SSD.

Reads do not normally wear out an SSD. The main write-related concerns are the page file when RAM is under pressure and llama.cpp slot saves. If a model command contains `--slot-save-path`, Packstring shows the destination and advises using a drive other than the OS/page-file drive. Slot-save size depends on the slot and context settings; Packstring does not invent a size until it has a measurement.

A Windows Dev Drive is a reasonable place for a models folder when its performance and security trade-offs suit your machine. A narrow Microsoft Defender real-time scanning exclusion can reduce first-load overhead for very large model files, but it lowers protection for that folder and is an explicit Windows-user choice. Packstring never creates Defender exclusions.

When a running model reads from disk constantly, the Lanes page warns once for that episode. The advice is to turn `--lazy-mode` off for lookup-table models, use fewer CPU experts or fewer concurrent models, and move the model to an NVMe drive when appropriate. Models that are still loading are not checked, since a load reads the whole file. The warning fires when a running model takes more than 512 hard page faults per second, or reads more than 128 MiB/s, for two 3-second samples in a row. These thresholds come from a cold-cache run (December 2026) that locked away all but 0.1–0.7 GB of free RAM: gpt-oss-20b with `-cmoe` and Qwen4-35B-A3B kept generating within 10% of their normal speed, because Windows trimmed pages the models weren't using. The worst sustained fault rate was 129/s. To check your own machine, empty the standby list with Sysinternals RAMMap (`RAMMap64.exe -Et` in an elevated prompt) or reboot, then load the model and sample the running server without changing it:

```powershell
.\reports\calibrate-thrash.ps1 -ProcessId 12345 -Seconds 120 -Output .\thrash-calibration.csv
```

The script writes per-second samples to CSV and min/median/p95 rates to the matching `.summary.txt` file. It never flushes caches or reboots Windows. The thresholds are the named constants in `internal/hostmem/thrashing.go`.

### Optional Windows service

The **Install Windows service** button on the **Settings** page asks for administrator permission. The service starts llama-swap at boot, keeps inference running after the GUI closes or the user logs out, captures logs, restores the last models after a restart, and runs the LAN gateway.

The service runs as the low-rights virtual account `NT SERVICE\PackstringLlamaSwap`, not as LocalSystem. It can read only the llama-swap, build, model, and config paths that Packstring grants during setup.

The service runs its own copy of Packstring from `%ProgramFiles%\Packstring\Service`. When the app reports that copy is older, choose **Update service** and approve one administrator prompt. Packstring stops the service, replaces its executable, reapplies the current launch settings, and starts it again. The service data directory is not reset, so your settings, models, remembered models, logs and LAN gateway state are kept.

To remove it, choose **Uninstall Windows service** on the same page, then approve the administrator prompt. This removes the `PackstringLlamaSwap` service and its executable under `%ProgramFiles%\Packstring\Service`. Windows removes the virtual service account with the service. The service's settings, logs, remembered models and host identity under `%ProgramData%\Packstring` are left behind. Packstring's user data also remains:

- `%APPDATA%\Packstring` — settings, config, encrypted Hugging Face token, LAN key metadata and usage counters, presets, and host data.
- `%LOCALAPPDATA%\Packstring` — downloaded builds, logs, history, benchmarks, and calibration data.
- `%ProgramData%\Packstring` — service-owned logs, LAN usage counters, and state.

Delete those folders by hand only after stopping the service and confirming that you no longer need the data. Removing a model or build from the app also asks for confirmation first.

## Build from source

Use Windows PowerShell 5.1 or PowerShell 7. Install:

- Go 1.26 or newer, matching `go.mod`.
- Node.js 22, including npm.
- Git for Windows.

From the repository root, run:

```powershell
.\scripts\build.ps1
```

If your execution policy blocks the script, run it with a process-only bypass:

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1
```

The script checks the tool versions, installs the pinned Wails CLI v3.1.0 and Task v3.53.1, runs `npm ci` in `frontend`, generates TypeScript bindings, builds the app, and prints the path to `bin\packstring.exe`. To also build the Linux agent tarball:

```powershell
.\scripts\build.ps1 -Agent
```

The agent is written to `dist\packstring-agent-0.0.0-local-linux-amd64.tar.gz`. The script stops after every failed native command and prints an install hint when a prerequisite is missing.

For contributor checks and the project rules, see [`CONTRIBUTING.md`](CONTRIBUTING.md). Maintainer-only release notes and the internal layout are in [`docs/MAINTAINING.md`](docs/MAINTAINING.md).

## Disclaimers and support

Packstring downloads GPU runtimes and llama.cpp builds from upstream releases. NVIDIA CUDA, AMD's HIP SDK, Intel's oneAPI Base Toolkit and Intel graphics drivers come under their own terms. They are not covered by Packstring's Apache-2.0 licence.

Model licences are the user's responsibility. Check the model card before downloading or using a model. Explore shows the licence from Hugging Face model metadata when it is available, but that display is not legal advice.

Gated models require your own Hugging Face token. Packstring stores that token encrypted with Windows DPAPI for your Windows account and sends it only to Hugging Face.

Packstring is provided without warranty. See the [Apache-2.0 licence](LICENSE), [NOTICE](NOTICE), and [third-party notices](THIRD_PARTY_NOTICES.md).

Questions belong in [GitHub Discussions](https://github.com/Packstring/packstring-llama-swap-gui/discussions); use [Issues](https://github.com/Packstring/packstring-llama-swap-gui/issues) for bugs and feature requests.

Issues are welcome and are answered on a best-effort basis by one maintainer. There is no SLA. Report suspected security issues through [`SECURITY.md`](SECURITY.md), not in a public issue.

## Contributing

Please read [`CONTRIBUTING.md`](CONTRIBUTING.md) before opening a pull request. The [roadmap](docs/ROADMAP.md) describes shipped work and planned features.
