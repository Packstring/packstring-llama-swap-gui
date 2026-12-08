# System RAM, SSD and MoE offload

**Status: approved direction for Stage 7 (2026-12-08).** Issues [#14](https://github.com/Packstring/packstring-llama-swap-gui/issues/14) to [#23](https://github.com/Packstring/packstring-llama-swap-gui/issues/23).

Packstring budgets VRAM carefully, but system RAM and the SSD now matter just as much. Big MoE models keep experts in RAM. Newer models ship tables that are designed to stay in RAM or on the SSD. And several models loaded at once all share one pool of RAM. This note records what the research found and the design that follows from it.

## What the research found

**Expert offload.**
- At batch 1, copying expert weights to the GPU over PCIe costs far more than computing them on the CPU. HOBBIT measured expert loading at 85.5% of inference time on an RTX 4090 ([arXiv 2411.01433](https://arxiv.org/abs/2411.01433)), and Fiddler showed CPU compute winning ([arXiv 2402.07033](https://arxiv.org/abs/2402.07033)).
- Caching the most-used experts in VRAM helps; prefetching barely does.
- Mainline llama.cpp now has all of this: `--fit`, `-cmoe`/`-ncmoe`, `-ot`, and a hot-expert cache, `--moe-cache-mib` ([ggml-org/llama.cpp#29887](https://github.com/ggml-org/llama.cpp/pull/29887)). The cache gave 1.6–2.2× generation on CUDA and 2.5× on one ROCm card. It also cost up to 27% prompt speed, and halved speed on a model whose routing is balanced. So it has to be tuned per model and per GPU.

**Strata.** Not integrated; see [ROADMAP → Not planned](../ROADMAP.md#not-planned).

**SSD.**
- Streaming ordinary model weights from NVMe at batch 1 is too slow to be useful. One Windows test saw mmap page faults deliver about 377 MB/s, and a model bigger than RAM ran at 0.43 tok/s ([ggml-org/llama.cpp discussion #23324](https://github.com/ggml-org/llama.cpp/discussions/23324)).
- Lookup tables are the exception. Which rows are needed depends only on the input tokens, so they can be read ahead. DeepSeek's Engram paper measured under 3% overhead for a 100B-parameter table in host RAM ([arXiv 2601.07372](https://arxiv.org/abs/2601.07372)).
- `--load-mode dio` has worked on Windows since [ggml-org/llama.cpp#26014](https://github.com/ggml-org/llama.cpp/pull/26014). It loaded a 21 GB model cold in 5.0 s, against 10.5 s with mmap, and it doesn't push other models out of the file cache.
- SSD wear comes from writes, not reads. Most writes are page-file writes when RAM runs short, plus slot saves.

**Models with tables that live in RAM or on the SSD, or with unusual KV.**
- Qwen4-35B-A3B has an n-gram lookup table (`per_layer_token_embd`, 11.5–21.8 GB). With `--lazy-mode on`, about 1–2 GiB of it stays in RAM. One report saw the whole table loaded into RAM under the default.
- Only 10 of Qwen4's 40 layers keep a KV cache. Generic estimators overstate it by about 11.5 GB of weights and about 4× on KV.
- Gemma's per-layer embeddings, Engram tables, hybrid linear-attention and SSM models, sliding-window layers and MTP heads all change memory in similar ways.

**Windows memory.** "Is there enough RAM?" has three separate answers:
1. **Commit (private memory):** host KV, compute buffers, `--no-mmap` copies, pinned buffers and the prompt cache. Allocations fail when commit runs out, even if RAM looks free.
2. **Mapped model pages:** these don't count against commit. Windows can drop them and re-read them from the file, and servers that map the same file share them.
3. **Shared GPU memory:** the NVIDIA driver silently spills CUDA allocations into system RAM unless "Prefer No Sysmem Fallback" is set.

llama.cpp's `--cache-ram` defaults to 8 GiB per server and grows after load.

**Other tools.** None of Ollama, LM Studio, vLLM, koboldcpp or llama-swap budget several partly offloaded models sharing one RAM pool. llama-swap's capacity router can enforce any pool but leaves the numbers to someone else, and that's the gap Packstring fills.

## Design

1. **Measure first** ([#14](https://github.com/Packstring/packstring-llama-swap-gui/issues/14)). Several key numbers are unverified or conflicting; the dev box settles them.
2. **Three host numbers per model** ([#15](https://github.com/Packstring/packstring-llama-swap-gui/issues/15)):
   - commit;
   - mapped resident, counted once per file;
   - expected shared-memory spill.
3. **A `ram` capacity pool** next to the GPU pools ([#16](https://github.com/Packstring/packstring-llama-swap-gui/issues/16)).
   - Placement and the fit check use it, and llama-swap evicts on RAM pressure instead of Windows paging.
   - `--cache-ram` is always written explicitly.
4. **Windows probes** ([#17](https://github.com/Packstring/packstring-llama-swap-gui/issues/17)):
   - a commit check before launch;
   - per-process private, working-set and shared-memory figures after load;
   - spill detection.
5. **Tensor roles, not model names** ([#18](https://github.com/Packstring/packstring-llama-swap-gui/issues/18)).
   - Lookup tables never go to VRAM, and lazy mode is always explicit.
   - KV is estimated per layer from GGUF metadata.
   - Unrecognised large tables are shown, not guessed.
6. **Flags and tuning** ([#19](https://github.com/Packstring/packstring-llama-swap-gui/issues/19), [#20](https://github.com/Packstring/packstring-llama-swap-gui/issues/20)).
   - The catalog learns the new llama-server flags.
   - The tuner adds `--moe-cache-mib` in the MoE spill regime, scored on prompt and generation speed.
   - Single-vendor backends are preferred for the cache until Vulkan is verified.
7. **Storage** ([#21](https://github.com/Packstring/packstring-llama-swap-gui/issues/21), [#22](https://github.com/Packstring/packstring-llama-swap-gui/issues/22)).
   - Load mode is picked per model: `dio` for fully GPU-offloaded models on builds whose flag catalogue supports `--load-mode` and whose commit headroom is healthy; `mmap` for CPU experts, lookup tables, partial offload, tight headroom, or older builds. The issue 14 run showed that `dio` copies CPU-side weights into committed host memory like `none`.
   - Startup models load one at a time.
   - Drive type is shown, and slow storage triggers a warning.
   - SSD wear and Dev Drive advice go in the docs. Packstring never adds Defender exclusions itself.

Tuning runs keep launching their own temporary llama-server, as Quick and Deep tune already do, so llama-swap can't evict or reload models mid-benchmark. The results go back into the llama-swap config. Normal serving always goes through llama-swap.
