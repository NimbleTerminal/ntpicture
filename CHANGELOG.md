# `ntpicture` CHANGELOG

## Unreleased

- Update Bubble Tea to v2.4.1, ntmediabox to v0.4.0, and the demos to
  booba v0.15.0.
- Retain retired browser Kitty shared-memory (`t=s`) frames in
  `ghosttyKittySharedMemory` until terminal consumption (with a 5 s
  abandoned-frame timeout) and wrap `legacy.Model` Kitty uploads in DEC mode
  2026 synchronized output, fixing frame-drop flicker in fast WebGPU browsers.
- Use the optimized Ultraviolet renderer in native and browser demos. The
  library continues to use upstream Ultraviolet.

### v0.3.2

- Fix a race when Bubble Tea runs image support requests for `TeaImages` or
  `PictureTeaImage` concurrently with `Close`, `Keep`, or `KeepOnMainScreen`.

## v0.3.1 (2026-12-13)

- `TerminalSession.Init` now sends `tea.RequestImageSupport` unless the image
  protocol is already set. Pictures with `Options.HostGeometry` never request
  it, so a host-run session used to leave `ImageProtocol` undiscovered. Visible
  differences: Bubble Tea's check sends its own Kitty, terminal-name, and
  device-attributes queries even when Kitty is disabled, and a terminal that
  reports no cell size now gets Bubble Tea's 10x20 default instead of 8x16.
  The `legacy` default session is unchanged.
- Add `TerminalState.PreferredMode(teaImages bool)`, the mode selection
  `Options.AutoMode` uses, for hosts that apply geometry themselves.
- Document host-managed discovery, what renders in which terminal and under
  tmux, Sixel's band and bottom-row limits, and that `NT_KITTY=unsupported`
  disables Kitty only. Add an upgrade checklist to `MIGRATION.md`.
- The `protocols` inspector card also reports the terminal name, multiplexer,
  Kitty and shared-memory capability, cell size, and window size.

## v0.3.0 (2026-12-12)

- Upgrade to `charm.land/bubbletea/v2` v2.3.0 (`x/ansi` v0.12.0 and refreshed
  `ultraviolet`), adopting upstream `js/wasm` support and retiring `wasm.work`
  and the browser Bubble Tea fork.
- Sync `TerminalSession` with Bubble Tea's `tea.ImageSupportMsg`,
  `uv.PixelSizeEvent`, and `tea.WindowSizeMsg` (`CSI 14 t` cell-size fallback
  when `CSI 16 t` is absent). Add `ImageProtocol` and `SetImageProtocol` to
  `TerminalSession`, `Picture`, `playback.Controller`, and `playback.Layers`.
- Implement `uv.Drawable` (`Draw(scr uv.Screen, area uv.Rectangle)`) on
  `*Picture`, `*playback.Controller`, and `*playback.Layers` for direct
  compositing onto `uv.Screen` and `lipgloss.Canvas` while preserving
  destination cell background colors.
- Add `PictureTeaImage`, `Options.TeaImages`, `TeaImages(x, y int, occluders ...image.Rectangle) []tea.Image`,
  `DisplayedMode() (PictureMode, bool)`, and `SubtractRects` across `*Picture`,
  `*playback.Controller`, and `*playback.Layers` to render high-resolution Sixel
  and iTerm2 graphics via `tea.View.Images`, including non-overlapping base
  cutouts around animated `playback.Layers` windows, Z-occluder clipping around
  dialogs, and retained-front continuity across asynchronous mode switches.
- Add the `protocols` example (`examples/protocols` and browser demo) comparing
  `ntpicture` Kitty (`Draw`), Bubble Tea `View.Images` (`Kitty`, `iTerm2`,
  `Sixel`, `HalfBlocks`), `lipgloss.Canvas` background transparency, movable
  Z-occluder clipping, and animated `playback.Layers`.
- Add Sixel and iTerm2 detection and rendering to non-Bubble Tea programs via
  `Probe`, `Render`, and `Print` (`RenderSixel`, `RenderITerm2`,
  `ProbeOptions.Mode`, and `ProbeResult.{Mode,Sixel,ITerm2}`), and update the
  `print` (`--mode sixel|iterm2`) and `eventloop` examples.
- Switch `protocols` and `print` to pflag, preserving single-dash options.
  `protocols --help` now lists the available options.
- Refresh dependencies: `nimbleterminal.dev/ntmediabox` v0.3.0,
  `nimbleterminal.dev/ntconfine` v0.4.0, `golang.org/x/image` v0.49.0,
  `golang.org/x/sys` v0.51.0, and `nimbleterminal.dev/booba` v0.14.0 and
  `charm.land/bubbles/v2` v2.2.2 in the examples.

## v0.2.0 (2026-11-11)

- **Breaking:** rename the environment overrides to the shared `NT_` prefix:
  `NT_KITTY` (was `NTPICTURE_KITTY`) and `NT_TMUX` (was
  `NTPICTURE_TMUX_PASSTHROUGH`). The test-only `NTPICTURE_REQUIRE_SANDBOX` is
  now `NT_REQUIRE_SANDBOX`. The old names are no longer read, so programs and
  tests that set them must switch.
- Add `Render` and `Print`, which draw one image without a Bubble Tea program:
  Kitty graphics where the terminal supports them, half-block glyphs
  elsewhere. `RenderOptions` sets the size, fit, mode, background, cell size,
  and Kitty capability. `Render` returns a cleanup function that deletes the
  Kitty image. Detection is synchronous and runs on Linux, macOS, and the BSDs.
  The `print` example shows both. `MaxWidth` and `MaxHeight` bound a size
  derived from the aspect ratio. `Print` detects only when its writer is a
  terminal, so writing to a buffer or file never touches the terminal.
  Its size then comes from `RenderOptions` alone. `TmuxPassthrough` overrides
  the tmux wrapping. A background job is never probed, and Ctrl+C typed
  during detection still interrupts the program.
  Glyph output is fitted in the cells' real proportions, so it keeps its
  shape when cells are not exactly twice as tall as wide.
- Fix a deadlock on first use of the `legacy` helpers when `NT_KITTY` (formerly
  `NTPICTURE_KITTY`) is set in the environment.
- Add `Probe`, the same detection with no I/O, for programs with their own
  event loop: write `Query`, pass input to `Feed`, read `Result`. The
  `eventloop` example is a raw-mode viewer built on it; the browser demo site
  runs it beside its source.
- The `decoders/worker` subprocess tests now skip in a Linux test binary that
  links cgo, where they used to fail with "connection reset by peer": such a
  binary cannot act as its own confinement stage. Run them with
  `CGO_ENABLED=0`, as `task test-no-cgo` does.
- Refresh dependencies: `nimbleterminal.dev/ntmediabox` and
  `nimbleterminal.dev/ntconfine` v0.2.0, `golang.org/x/image` v0.48.0,
  `golang.org/x/sys` v0.50.0, and `charm.land/lipgloss/v2` v2.1.0 in the
  examples.

## v0.1.5 (2026-11-04)

- Add `decoders/worker`: decode untrusted still images in a separate process
  confined by ntmediabox and ntconfine. `Start` returns a reusable `Session`
  that reports the sandbox mechanism actually applied; `Decode` is the
  one-shot form; `Serve` runs the worker side. The host rejects any format
  name the worker cannot produce. The subpackage keeps the sandbox stack out
  of the plain `decoders` blank import.
- Document the sandbox perimeter and its limits in the README, and list the
  library's own dependencies in THIRD_PARTY_NOTICES.md.
- Migrate example dependencies to `nimbleterminal.dev/booba` v0.12.1 and
  refresh `nimbleterminal.dev/ntconfine` to v0.1.1.

## v0.1.4 (2026-10-30)

- Recognize Rex, Rio, Konsole, and Warp environment hints while retaining
  probe-based capability detection.
- Move detailed Kitty graphics guidance into KITTY.md and simplify the README.
- Update go-booba to v0.10.7, terminfo to v1.3.0, and release validation tools.
- Reap unanswered shared-memory probes after a five-second late-reply window,
  and release pending legacy probes when their terminal session closes.
- Synchronize complete Picture uploads, including restoration and Keep, to prevent
  black flashes during chunked same-ID replacement on Ghostty 1.4 and Rex.
- Probe Kitty graphics support on unknown terminals instead of requiring a known
  environment identifier; preserve explicit overrides and glyph fallback.

## v0.1.3 (2026-10-28)

- Remove unsupported placement-only Kitty panning and `MaxKittyPanPixels`.
  Crops always prepare the requested pixels; use `SetViewport` for scrolling
  without image uploads.
- Update go-booba to v0.10.5, Bubble Tea to v2.1.1, Ultraviolet, and golden-test dependencies; align the WASM Bubble Tea fork with go-booba.

## v0.1.2 (2026-10-28)

- Pan cropped Kitty images without retransmitting pixels: upload a bounded
  source once, then update its virtual placement while retaining the image ID
  and placeholder grid. Sources are capped at 16 Mi pixels and any configured
  raster limit. Unsupported placements, oversized sources, and crops requiring
  stretching or background compositing retain per-crop preparation.
- Detect virtual placements, root-frame edits, frame appending, and frame
  selection independently through Kitty feature queries. Optimizations require
  positive replies with the requested feature fields; basic graphics support
  and terminal names or versions do not enable them. Missing or unsupported
  replies keep the compatible rendering path active.
- Update `StableID` images with dirty rectangles and skip unchanged pixels when
  frame editing is supported. Otherwise, send full image replacements under the
  same stable ID.
- Cache bounded playback frames in the terminal and select previously uploaded
  frames without re-encoding when both frame appending and selection are
  supported. `playback.Options.FrameCacheBytes` defaults to 32 MiB; negative
  values disable caching.
- Add `Config.Transient` for the Kitty `N=1` eviction hint. Fresh-ID playback
  marks its images transient.
- Coalesce unstarted image, configuration, size, and capability render jobs
  without consuming additional image IDs or queuing stale deletions.
- Preserve shared-memory ownership and transport status when selecting cached
  playback frames, including during `Keep`.
- Add repeatable presentation and playback benchmarks, plus a terminal workload
  runner that records JSON timing, bandwidth, and environment reports.

## v0.1.1 (2026-10-19)

- Avoid per-pixel allocations when packing opaque NRGBA images for Kitty zlib output.
- Fix `legacy.Model.View` and `String` discarding the glyph cache at the
  package bridge. Unchanged presentations now reuse rendered content without
  reading source pixels, while model copies and deferred Kitty renders retain
  their existing ownership behavior.
- Document NTCharts compatibility and full migration paths, shared sessions,
  and current consumer adoption.

## v0.1.0 (2026-10-17)

**First release of `ntpicture`!** [NimbleTerminal](https://nimbleterminal.dev) is proud to share this terminal image rendering library, focusing on the [Kitty terminal graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/).

We gained tremendous experience and quality code from the development of [`ntcharts.Picture`](https://github.com/NimbleMarkets/ntcharts/blob/v2/examples/README.md#picture),
especially the performance engineering of our [GPU Shader example](https://nimblemarkets.github.io/ntcharts/demos/shaders/). It started at 4 frames-per-second native and is now >100 fps! We also gained experience from our NTCharts media widgets, `ntcharts-svg` and `ntcharts-pdf`, which layer over it. Our [`gloss` tool](https://nimbleterminal.github.io/gloss/) surfaced animation, GIF/WebP decoding, and more advanced compositing features. Finally, our [3D engine `nt3d`](https://nimbleterminal.github.io/nt3d/) and [`ntcharts3d` widget](https://nimblemarkets.github.io/ntcharts3d/) further pushed optimization and usability.

The whole time we also focused on WASM compatibility and browser embedding with our [`go-booba` tooling](https://github.com/NimbleMarkets/go-booba) and contributions to [TinyGo](https://tinygo.org). Our [`ntpicture` browser demo](https://nimbleterminal.github.io/ntpicture/) and all the NimbleTerminal and NimbleMarkets demos leverage this to help users understand the capabilities.

Here's what to expect:
* `Picture`: a Bubble Tea v2 image component with Kitty graphics and
  half-block glyph fallback. It keeps the old image on screen while preparing
  a new one, coalesces updates, rejects stale results (`StaleFrameMsg`), and
  cleans up placements. Supports fit modes, crop, viewports, stable-ID
  streaming, resolution control, atomic `Submit`, and `Stop` / `Keep` /
  `KeepOnMainScreen` / `Close`.
* `TerminalSession`: per-connection discovery of Kitty, shared-memory, and
  cell-size support, with `NTPICTURE_KITTY` and `NTPICTURE_TMUX_PASSTHROUGH`
  overrides. No import-time side effects.
* Kitty transport: PNG, RGBA, and zlib encodings, plus native and browser
  shared memory with direct fallback, and tmux passthrough.
* Examples (still, simple, grid, animation, framebuffer) for native terminals
  and the [browser demo](https://nimbleterminal.github.io/ntpicture/).

* `package animation`: bounded GIF and lazy WebP decoding, and immutable composites
  of several animated regions.
* `package playback`: deadline-paced `Controller` and Kitty-overlay `Layers`, sharing
  one presentation method set with `Picture`.
* `package decoders`: optional static image format registration.
* `package legacy`: adapters for users of the [NTCharts `picture.Model` API](https://pkg.go.dev/github.com/NimbleMarkets/ntcharts/v2@v2.8.0/picture) and process-wide capability helpers.
  See [MIGRATION.md](./MIGRATION.md).
