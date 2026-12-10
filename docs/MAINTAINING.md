# Maintaining Packstring

This is for maintainers. Contributors should read [CONTRIBUTING.md](../CONTRIBUTING.md).

## Two repositories

| | Private working repo | Public repo |
|---|---|---|
| Where | `fredheathcote007/packstring` | [`Packstring/packstring-llama-swap-gui`](https://github.com/Packstring/packstring-llama-swap-gui) |
| Role | Day-to-day work: branches, PRs, release tags | Read-only mirror, releases, community issues and PRs |
| CI runner | Self-hosted (`RUNNER=self-hosted` repo variable) | GitHub's `windows-latest` (variable unset) |
| Automated review | Gemini Code Assist | None; maintainers review with `/code-review` |
| Who writes `main` and tags | Maintainers, through merged PRs | Only the mirror's deploy key (rulesets block everyone else) |

The public repository was renamed from `Packstring/packstring` on 2026-12-07; GitHub redirects the old URLs.

**The mirror.** `.github/workflows/mirror.yml` runs in the private repo on every push to `main` and every `v*` tag.
- It pushes `main` and all `v*` tags to the public repo with the write deploy key stored in the `PUBLIC_MIRROR_KEY` secret.
- It never forces. If public `main` has diverged or a public tag has moved, the job fails, and a person has to look.
- It never pushes other branches, and never runs on PRs.

**Releases** publish from the public repo only. Push a `v*` tag to the private repo; the mirror copies it to the public repo, whose `release.yml` builds on GitHub-hosted Windows runners, attests the archives and publishes the release. The private repo's run of `release.yml` is a test build that publishes nothing. Releases up to v0.1.32 also exist in the private repo; newer ones don't. See private issues #160 and #163.

## Issues: where they live and how to refer to them

- **Feature work and bugs live in the public repo.** Anything a contributor could comment on or pick up is a public issue, with the same labels and milestones as before. The ten open feature issues were copied there on 2026-12-01 (public #1 to #10); each private original has a comment pointing to its copy.
- **The private repo keeps maintainer-only issues:** release checklists, runner and secret setup, anything that names machines or addresses.
- **The two repos number issues separately.** Public #5 and private #5 are different issues, and every commit on `main` is mirrored to the public repo. So:
  - **In commit messages, never write a bare `#N`**, and never `Fixes #N`. Mirrored to the public repo, it would link (or close) the public issue with that number. Put issue links in the PR description instead; it isn't mirrored.
  - **To close a public issue from a private PR,** write `Fixes Packstring/packstring-llama-swap-gui#N` in the PR description. If it doesn't close when the PR merges, close it by hand with a link to the release.
  - **Keep issue numbers out of private PR titles.** The merge commit's message includes the title, and that message is mirrored.
  - Merge commits always say `Merge pull request #N` with the private PR number. These only add a "mentioned" note to a public issue with the same number; they never close it.

## Never do these

- **Never register a self-hosted runner on the public repo or the Packstring org.** Anyone can open a PR there, and the self-hosted runner is a real PC on a home network.
- **Never fetch an unreviewed contributor's commits into the private repo.** Private CI runs on that same PC, so a fetched branch is code that will run there.
- **Never push to public `main` by hand.** Everything reaches it through the mirror.

## Taking a community PR

1. **Triage on the public repo.** It needs a linked issue, DCO sign-offs (`Signed-off-by`), and a scope that fits [MVP-SPEC](MVP-SPEC.md).
2. **Review on the public repo.** Gemini isn't installed there, so run Claude Code's `/code-review` on the PR (for example `/code-review high <PR URL>`) and read the diff yourself. Workflow changes (`.github/`), build scripts and anything that downloads or runs code need a line-by-line read.
3. **Let public CI run.** First-time contributors' workflows wait for approval: the public repo requires approval for all outside contributors. Approve only after reading the diff. Public CI runs on GitHub's runners, never on the self-hosted one.
4. **Bring the exact reviewed commits into private.**
   ```powershell
   git fetch https://github.com/Packstring/packstring-llama-swap-gui.git refs/pull/<N>/head:refs/heads/community/pr-<N>
   git log --format='%H %an %s' origin/main..community/pr-<N>   # check it matches what you reviewed
   git push origin community/pr-<N>
   ```
   Then open a private PR from `community/pr-<N>`, let private CI and Gemini run, and **merge with a merge commit**. Don't squash or rebase: that keeps the contributor's authorship and sign-offs, and keeps the commit IDs.
5. **The mirror finishes the job.** Once the merge reaches public `main`, GitHub marks the public PR as merged, because its commits are now on `main`. Add a short thank-you comment.

If the contributor pushes again after your review, start again at step 2 with the new commits.

## Authorship

Commits in this repo use the author name "Packstring maintainer" (set in the repo's local git config) and the GitHub noreply address. Web-UI merges use the GitHub profile's display name, so keep that set to "Packstring maintainer" too. Contributors' own commits keep their own names.

## Release

Release builds are made by the GitHub Actions workflow in [`.github/workflows/release.yml`](../.github/workflows/release.yml). A release tag is `vX.Y.Z` or a semantic-version prerelease. The workflow:

1. checks Go tests and vet;
2. generates the Wails bindings and checks the frontend;
3. generates `THIRD_PARTY_LICENSES.txt` from the linked Go modules and the production npm packages (`internal/cmd/third-party-notices`);
4. builds `bin/packstring.exe`;
5. packages the Windows zip with `LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.md` and `THIRD_PARTY_LICENSES.txt`, plus its SHA-256 file;
6. cross-compiles the Linux agent tarball with the same licence files;
7. checks that both archives contain those files; and
8. in the public repo only, attests the build provenance of the exe, the zip and the tarball (`gh attestation verify`), then writes release notes from the commit subjects and publishes the GitHub release. The private repo stops after step 7.

When you add a dependency, the generated file picks it up automatically. Add it to the overview table in `THIRD_PARTY_NOTICES.md` if it's a main component, or if you use it under one of several licences.

The first public releases are unsigned. Signing through SignPath Foundation is in progress; [`CODE_SIGNING.md`](../CODE_SIGNING.md) is the policy SignPath requires, and it must stay accurate: update its roles when maintainers change and its privacy section when Packstring starts contacting a new service. The release workflow stamps the version into the exe's file properties and fails if `packstring.exe` doesn't report `Packstring` and the release version.

Packstring's llama-swap update flow is explicit: the user previews the upstream release, then the verified executable is staged beside the configured binary. An update stops llama-swap, moves the current file to `llama-swap.exe.bak`, swaps the staged file, starts it, and checks `/v1/models` plus its reported version. A failed start or health check restores the backup automatically; Settings can restore that backup after confirmation. Copies under `WinGet\Packages`, `WinGet\Links`, `scoop\apps` or `scoop\shims` are never replaced (`llamaswap.ManagedBy`): winget's Links entry is a symlink, and both package managers would lose track of the version.

## Publishing to winget and Scoop

After a Windows release is uploaded, generate the package-manager manifests from the exact release zip. The command computes the zip hash itself:

```powershell
go run ./internal/cmd/package-manifests -version 0.1.34 `
  -zip .\packstring-0.1.34-windows-amd64.zip `
  -out .\dist\package-manifests
```

The winget files are under `dist/package-manifests/manifests/p/Packstring/Packstring/0.1.34/` and use manifest schema 1.28, which the winget-pkgs PR template asks for. A winget submission is a pull request to [`microsoft/winget-pkgs`](https://github.com/microsoft/winget-pkgs) from the maintainer's fork; the maintainer opens it by hand. Before submitting, run `winget validate --manifest <that directory>` and fix any warnings. The first pull request also needs the maintainer to sign Microsoft's CLA when the bot asks.

The first submission is microsoft/winget-pkgs#496660. It was opened for 0.1.33 and moved to 0.1.34, then to 0.1.36 and 0.1.37 (both 2026-12-09), before anyone reviewed it. While it is unreviewed, move it to each new release: replace the version folder on the fork's `packstring-0.1.33` branch and retitle the PR. After it merges, each release needs its own manifest directory and pull request. The generator needs the zip; to avoid downloading it, copy the previous version's directory and take the hash from `gh api repos/Packstring/packstring-llama-swap-gui/releases/tags/vX.Y.Z --jq '.assets[].digest'`.

**Scoop** installs from the [`Packstring/scoop-bucket`](https://github.com/Packstring/scoop-bucket) repository (created 2026-12-04 from Scoop's `BucketTemplate`, starting at 0.1.33). Its Excavator workflow checks for a new release every 4 hours and commits the new version and hash to `bucket/packstring.json` by itself, so releases need no Scoop step. The generator's `packstring.json` has the same shape. Use it only to rebuild the manifest by hand, for example after a hash-mismatch issue. The bucket's default branch is `master`, and its CI runs Scoop's manifest tests on every push.

A copy started from a Scoop or winget folder never shows the per-user install or update card: `installer.PackageManager` recognises `apps\packstring\<version>` with Scoop's `manifest.json`, and winget's `WinGet\Packages\Packstring.Packstring_*` and `WinGet\Links`. Settings then names the package manager and its update command. If either tool changes its layout, update that function and its tests.

**Uninstall** (Settings → Installation) removes the shortcuts Packstring recorded, `packstring.exe` and its `.version` file in `%LOCALAPPDATA%\Programs\Packstring`, and that folder only if nothing else is in it. Nothing is removed recursively. If the installed copy is the one running, a hidden Windows PowerShell (`installer.CleanupScript`, run with `-EncodedCommand`) waits for Packstring to exit, then deletes those files. Uninstall is refused for Scoop and winget copies and while the Windows service is installed, because the service has its own copy and would be left with nothing to manage it.

Unsigned builds can be held up during winget review. Code signing through SignPath Foundation is in progress.

## Internal layout

The top-level Go services expose the Wails API. The Svelte 5 + TypeScript UI is in [`frontend/`](../frontend/). Focused packages live under [`internal/`](../internal/):

| Package | Responsibility |
| --- | --- |
| `lanes`, `placement`, `devices`, `gpu` | GPU lanes, model placement, device discovery, and stable GPU identity. |
| `configstore`, `capacity`, `estimator`, `calibration`, `membreak` | Previewed config edits, llama-swap capacity pools, VRAM estimates, measured corrections, and pure parsing of `llama-server`'s level-4 load memory log (including host RAM). |
| `builds`, `library`, `flags` | Official llama.cpp downloads, backend discovery, and llama-server flag checks. |
| `supervisor`, `service`, `langateway` | Child-process mode, the optional Windows service, and the restricted LAN inference gateway. |
| `logstore`, `diagnose`, `history`, `diagbundle` | Persistent logs, failure explanations, request history, and redacted diagnostics. |
| `hf` | Hugging Face search, model metadata, README loading, and resumable downloads. |
| `bench`, `perf`, `energy`, `presets`, `loadstage` | llama-bench sweeps, live performance data, pure GPU-energy maths, saved settings, and load progress. |
| `hostagent`, `hostapi`, `agentruntime`, `adminapi`, `admincontrol` | The Linux host agent, its API, and remote administration. |
| `swapclient`, `procs`, `firewall`, `installer`, `secret` | llama-swap's API, process control, the firewall rule, self-update, and DPAPI secrets. |

Config changes from the GUI must continue to go through the config preview and `ConfigDiff`. Do not write `config.yaml` directly from a new UI action.

Config import follows the same rule: it reads the selected source, reports schema and model-parse findings, and sends the source text through `ConfigService.Save` only after the user reviews the diff. The source file must never be moved or rewritten. Adoption metadata belongs in Packstring settings, not in llama-swap's YAML, so adopting a model cannot silently alter its command. The first time adoption runs, every model already in `config.yaml` is marked adopted, so upgrading never takes forms away from existing models; only models brought in by a later import start unadopted.

## UI tests

The Playwright suite in `frontend/e2e` drives the fixture-backed demo: every sidebar page, the theme and text-size controls, a model card's load and unload, and the config editor's review-before-save diff. Any browser console error fails a test. From `frontend`, run `npx playwright install chromium` once, then `npm run e2e`; it starts its own demo server on port 9247 (with the generated bindings in place, as for `npm run demo`). CI runs it on a GitHub-hosted Ubuntu runner whenever `frontend/` changes, and keeps the traces and screenshots of a failed run as the `playwright-artifacts` artifact. A suite against the `-tags server` build is still to come.

## llama-swap compatibility test

The opt-in `llamaswap_integration` test starts the supplied binary on loopback, builds its fake upstream helper into `.gotmp`, and drives Packstring's real supervisor, lanes, logs, history, performance, config-preview, and swap-client code. It uses ports 18277 for v277 and 18279 for v279. It never talks to a llama-swap you already run, as long as that one doesn't use those ports, and it always uses a local supervisor, even when the Packstring Windows service is installed.

Run the fake-upstream suite against both supported versions from the repository root:

```bash
mkdir -p .gotmp/tmp .gocache
PACKSTRING_LLAMASWAP_BIN=/path/to/llama-swap-v277/llama-swap \
  CGO_ENABLED=0 GOTMPDIR="$PWD/.gotmp/tmp" TMPDIR="$PWD/.gotmp/tmp" GOCACHE="$PWD/.gocache" \
  go test -tags 'llamaswap_integration purego' -run TestLlamaSwapCompatibility -count=1 -v .
PACKSTRING_LLAMASWAP_BIN=/path/to/llama-swap-v279/llama-swap \
  CGO_ENABLED=0 GOTMPDIR="$PWD/.gotmp/tmp" TMPDIR="$PWD/.gotmp/tmp" GOCACHE="$PWD/.gocache" \
  go test -tags 'llamaswap_integration purego' -run TestLlamaSwapCompatibility -count=1 -v .
```

On Windows, in PowerShell (use the `llama-swap.exe` from each release's `windows_amd64` zip):

```powershell
New-Item -ItemType Directory -Force .gotmp\tmp, .gocache | Out-Null
$env:CGO_ENABLED = '0'; $env:GOTMPDIR = "$PWD\.gotmp\tmp"; $env:TMP = "$PWD\.gotmp\tmp"; $env:GOCACHE = "$PWD\.gocache"
$env:PACKSTRING_LLAMASWAP_BIN = 'C:\path\to\llama-swap-v279\llama-swap.exe'
go test -tags 'llamaswap_integration purego' -run TestLlamaSwapCompatibility -count=1 -v .
```

To run the optional real CPU check, add `PACKSTRING_LLAMA_SERVER` and `PACKSTRING_TEST_GGUF` to the v279 command. The test itself supplies `--device none -ngl 0 --ctx-size 2048 --parallel 1 -t 6`, limits requests to two output tokens, and checks performance plus `-lv 4` memory parsing. Keep the test opt-in: normal tests and CI do not need a llama-swap binary or a 7 GB model. After a run, verify that no test process remains with `pgrep -af llama-` (on Windows, `Get-Process llama-swap, fake-upstream`); only the user's service processes may remain.

## Repo metadata

Use these values for the public [`Packstring/packstring-llama-swap-gui`](https://github.com/Packstring/packstring-llama-swap-gui) repository:

- **Description:** Windows GUI for llama-swap and llama.cpp: run a different model on each GPU, including mixed NVIDIA, AMD and Intel cards.
- **Website:** leave empty until there is a docs site.
- **Topics:** `llama-cpp`, `llama-swap`, `local-llm`, `llm`, `gpu`, `multi-gpu`, `windows`, `rocm`, `cuda`, `vulkan`, `wails`, `svelte`, `self-hosted`, `gui`, `llamacpp`, `gguf`, `nvidia`, `amd`, `llm-inference`, `openai-api`
- **Discussions:** on. Questions go there; `.github/ISSUE_TEMPLATE/config.yml` links to it.

Release notes start with a Download/unsigned header generated in `.github/workflows/release.yml`.

Keep "llama-swap" near the start of the description: GitHub's repository search weights the name and description most, and this repo's name doesn't contain the term.

Upload `docs/media/social-preview.png` (rendered from `social-preview.svg`; re-render it if you change the SVG) under **Settings → General** in the public repository's GitHub settings.
