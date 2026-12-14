# ntpicture — Terminal images for Bubble Tea

<p>
    <a href="https://pkg.go.dev/nimbleterminal.dev/ntpicture"><img src="https://pkg.go.dev/badge/nimbleterminal.dev/ntpicture.svg" alt="Go Reference"></a>
    <a href="https://github.com/NimbleTerminal/ntpicture/actions/workflows/ci.yml"><img src="https://github.com/NimbleTerminal/ntpicture/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
    <a href="./CODE_OF_CONDUCT.md"><img src="https://img.shields.io/badge/Contributor%20Covenant-2.1-4baaaa.svg" alt="Code Of Conduct"></a>
</p>

Show still images, GIF/WebP animations, and live framebuffers in a
[Bubble Tea v2](https://github.com/charmbracelet/bubbletea) app. ntpicture uses
Kitty graphics where available, bridges Sixel and iTerm2 inline graphics through
Bubble Tea's `View.Images`, and falls back to colored half-block glyphs
everywhere else. See [Bubble Tea Images and ntpicture](#bubble-tea-images-and-ntpicture)
for how the two relate.

No Bubble Tea program yet? `ntpicture.Print(os.Stdout, img, ntpicture.RenderOptions{})`
shows an image from any Go program: see
[Rendering without Bubble Tea](#rendering-without-bubble-tea).

- **`Picture`** keeps the current image on screen while its replacement is
  prepared, coalesces rapid updates, drops stale results, and cleans up
  terminal placements.
- **`TerminalSession`** discovers Kitty, shared-memory, and cell-size support
  once per terminal connection, through ordinary Bubble Tea messages.
- **`animation`** decodes GIF and WebP with bounded memory and composes several
  animations over one base image.
- **`playback`** paces those animations through a Picture, updating only the
  animated regions under Kitty.

ntpicture grew out of [NTCharts](https://github.com/NimbleMarkets/ntcharts) and
[Gloss](https://github.com/NimbleMarkets/gloss).  See the first [CHANGELOG entry](./CHANGELOG.md#v010-2026-10-17) for the history.

[Open the browser demo](https://nimbleterminal.github.io/ntpicture/)

## Install

```sh
go get nimbleterminal.dev/ntpicture@latest
```

Requires Go 1.26 or later.

## Rendering without Bubble Tea

Use ntpicture instead of writing your own half-block or terminal graphics
renderer. You do not need a Bubble Tea program to use the basic rendering
functions.

```go
package main

import (
    "image"
    _ "image/png"
    "log"
    "os"

    "nimbleterminal.dev/ntpicture"
)

func main() {
    f, err := os.Open("photo.png")
    if err != nil {
        log.Fatal(err)
    }
    defer f.Close()
    img, _, err := image.Decode(f)
    if err != nil {
        log.Fatal(err)
    }
    // Kitty, iTerm2, or Sixel graphics where supported; half-block glyphs elsewhere.
    if err := ntpicture.Print(os.Stdout, img, ntpicture.RenderOptions{}); err != nil {
        log.Fatal(err)
    }
}
```

`Print` leaves the image in the scrollback. `Render` returns the output as a
string of `Height` lines, plus a cleanup function that deletes a Kitty image:

```go
out, cleanup, err := ntpicture.Render(img, ntpicture.RenderOptions{
    Width: 40,                   // cells; Height follows from the aspect ratio
    Fit:   ntpicture.FitContain, // or FitFill, FitCover
})
if err != nil {
    return err
}
defer cleanup() // removes the image; skip it to keep the image on screen
fmt.Println(out)
```

`RenderOptions`:

| Field | Default |
| --- | --- |
| `Width`, `Height` | Cells. One follows from the other; with neither, the image's own size, shrunk to fit `MaxWidth` x `MaxHeight` |
| `MaxWidth`, `MaxHeight` | Bounds for a dimension left at zero; the terminal's size (80x24 if unknown) |
| `Fit` | `FitContain` |
| `Mode` | `RenderAuto`; `RenderGlyph`, `RenderKitty`, `RenderSixel`, and `RenderITerm2` skip detection |
| `Background` | Transparent under Kitty, Sixel, and iTerm2; black in glyphs |
| `CellPixelWidth`, `CellPixelHeight` | Asked from the terminal, then 8x16 |
| `Kitty` | `KittyCapabilityUnknown` (detect); `Supported` or `Unsupported` skip detection |
| `TmuxPassthrough` | Whether to wrap Kitty sequences for tmux; from `TMUX` and `NT_TMUX` |
| `Output` | Where cleanup writes the delete sequence; `os.Stdout` |

With `RenderAuto`, the first call asks the controlling terminal which graphics
protocols it supports (Kitty, iTerm2 inline images, or Sixel). That turns off
echo, line buffering, and signal keys while it waits up to one second for a
reply; the answer is cached for the process. Ctrl+C typed during the wait still
interrupts the program, once the terminal is restored. Detection runs on Linux,
macOS, and the BSDs. Elsewhere, in a background job, and when there is no
terminal, `RenderAuto` uses glyphs unless `Mode`, `Kitty`, or
`NT_KITTY=supported` says otherwise.

`Print` detects only when its writer is a terminal: an `*os.File`, or anything
else with an `Fd()` method, that reports one. For a file, pipe, `bytes.Buffer`,
or `bufio.Writer` it never opens the terminal: it writes glyphs, unless `Mode`
or `Kitty` selects a graphics protocol explicitly, sized from `RenderOptions`
alone as if for an 80x24 terminal with 8x16 cells. If you wrap `os.Stdout`,
give the wrapper an `Fd()` method or write the result of `Render` yourself.

To show an image in at most 56x22 cells with no letterbox padding, leave
`Width` and `Height` zero and set `MaxWidth: 56, MaxHeight: 22`.

Under tmux, Kitty detection needs `set -g allow-passthrough on`. Without it the
outer terminal's Kitty answer never arrives, so the first call waits out the
one-second timeout and uses tmux's own Sixel support if enabled, or glyphs
otherwise.

Detection reads terminal input, so inside a Bubble Tea program use `Picture`
(below) instead, and in any other event loop use `Probe` (next). These functions render one still image; animation, live
replacement, and shared memory need `Picture`.

### Detection in your own event loop

A program that already owns the terminal (its own raw mode and input loop)
should not let `Render` read input. `Probe` does the same detection without
any I/O: you write its query, pass it the input you read, and it hands back
that input with the terminal's replies removed.

```go
p := ntpicture.NewProbe(ntpicture.ProbeOptions{})
io.WriteString(tty, p.Query()) // terminal already in raw mode

// In your input loop, until p.Done():
input, _ = p.Feed(input) // then handle input as usual
// If a second passes without p.Done():
input = p.Timeout()

res := p.Result()
out, cleanup, err := ntpicture.Render(img, ntpicture.RenderOptions{
    Mode:            res.Mode,
    CellPixelWidth:  res.CellPixelWidth,
    CellPixelHeight: res.CellPixelHeight,
})
```

`Probe` handles Kitty, iTerm2 (`XTVERSION` and environment fallback), and Sixel
(`DA1`) detection, tmux wrapping, the `NT_KITTY` override, replies split across
reads, and ending promptly on terminals without Kitty graphics. Because
`res.Mode` is always decided once the probe is done, `Render` then does no
detection of its own. The `eventloop` example is a complete program.

## Quick start

```go
pic := ntpicture.New(ntpicture.Options{
    Render:   ntpicture.Config{Fit: ntpicture.FitContain},
    AutoMode: true, // use Kitty once the terminal confirms support
})

// Run these through your Bubble Tea event loop.
cmd := tea.Batch(pic.Init(), pic.SetSize(80, 30), pic.SetImage(img))
cmd = pic.Update(msg) // forward every message, even while hidden
content := pic.View()

// Before removing the picture or quitting:
cmd = tea.Sequence(pic.Close(), tea.Quit)
```

Three rules apply to every component in this module:

1. Forward every message to `Update`.
2. Run every command a method returns, including `Close()`, which deletes
   terminal placements.
3. Call methods from one event loop only, and don't copy a `Picture`.

Your app owns keys, layout, loading and error UI, and visibility.

## Bubble Tea Images and ntpicture

Bubble Tea v2.3+ includes [`tea.Image`](https://pkg.go.dev/charm.land/bubbletea/v2#Image)
(`View.Images`), a declarative overlay slice on `tea.View` that draws images
with Kitty, iTerm2, Sixel, or half-blocks. `ntpicture` does not compete with
`View.Images` — it serves as a stateful frame dispatcher, compositor widget, and
media pipeline that integrates with it:

- **How they connect:** under Kitty and half-blocks, `ntpicture` renders in the
  **cell plane** (`View` or `Draw` onto a `uv.Screen` / `lipgloss.Canvas`). When
  `Options.TeaImages` is enabled and Bubble Tea's `tea.ImageSupportMsg` reports
  Sixel or iTerm2, `ntpicture` prepares frames off the event loop and emits
  `[]tea.Image` descriptors through `TeaImages(x, y, occluders...)` — reusing
  Bubble Tea's Sixel and iTerm2 encoders while preserving `ntpicture`'s
  retained-front lifecycle, viewports, `SubtractRects` dialog cutouts, and
  layered animations.
- **When `View.Images` alone is enough:** you already have a decoded
  `image.Image` (such as a static logo, avatar, or occasional chart) and want to
  place it in a `tea.View` with no component `Update` or `Close` plumbing.
- **When to reach for `ntpicture`:** live framebuffers and charts, 3D views,
  exact-pixel QR codes, scrollable documents, GIF/WebP animations, compositing
  on `lipgloss.Canvas` with modal overlays, leaving graphics in scrollback on
  exit, untrusted image decoding, or CLI programs without Bubble Tea.

| Area | Bubble Tea `View.Images` (`tea.Image`) | `ntpicture` (`Picture`, `playback`, `Render`) |
| --- | --- | --- |
| **Model** | Declarative slice on `tea.View`; no `Update` or `Close` calls | Stateful component (`Init`, `Update`, `Close`) managing jobs, generations, and placement retirement |
| **Event-loop work** | Scales and PNG-encodes during frame flush when an uncached `Image` or `Key` appears | Prepares and encodes off the UI loop (one active job, latest-wins coalescing); keeps the previous frame visible until its replacement commits |
| **Kitty transport** | Direct PNG APC over Unicode placeholders | POSIX `shm_open` and browser `ghosttyKittySharedMemory` zero-copy transport (direct PNG/RGBA/zlib fallback), `StableID` in-place streaming without text redraws, and terminal frame caching |
| **Compositing & Z-order** | Overlay plane drawn above `View.Content`; higher-Z UI requires manual `Clip` slices | Cell-plane `uv.Drawable` (`Draw`) under Kitty/glyphs (natural Z-occlusion and preserved cell `Style.Bg`), plus automatic `SubtractRects` cutouts via `TeaImages` for Sixel/iTerm2 |
| **Sixel & iTerm2** | Built-in `tea.Program` renderer | Bridged into `View.Images` via `Options.TeaImages` and `TeaImages(...)`; standalone detection and encoders in `Probe`, `Render`, and `Print` |
| **Geometry & exact pixels** | Cell box with `FitContain`, `FitCover`, `FitStretch`, and cell `Clip` | `RasterGeometry`, zero-resample `Exact` atomic `Submit` (for QR codes and plots), `StaleFrameMsg` resize fencing, dynamic resolution scaling, 9-way `FitAnchor`, pixel `SetCrop`, and zero-retransmit `SetViewport` |
| **Animation & layers** | Manual frame swapping via `Key` | Bounded GIF/WebP decoders (`animation`), deadline-paced `playback.Controller` (adapts to slow terminals instead of queuing), and `playback.Layers` (sends static base once, updates animated cell windows) |
| **On program exit** | Cleared automatically when `tea.Program` closes | `Close()` clears placements; `Keep()` and `KeepOnMainScreen()` leave the final frame in scrollback |
| **Safety & outside Bubble Tea** | Inside `tea.Program`; caller decodes images | `Print`, `Render`, and I/O-free `Probe` for CLIs and custom event loops; `decoders/worker` OS-confined subprocess decoding (`ntmediabox` / `ntconfine`) and strict pixel/memory caps |

Run [`examples/protocols`](./examples/protocols/README.md) (natively or in the
[browser demo](https://nimbleterminal.github.io/ntpicture/?demo=protocols)) to
flip live between `ntpicture` Kitty `Draw`, Bubble Tea `View.Images` (Kitty,
iTerm2, Sixel, Half-blocks), Z-occluder clipping, and animated `playback.Layers`.

## Pictures

`SetImage` copies pixels before returning. `SetImageImmutable` skips the copy
when you guarantee the image never changes. Use it for freshly rendered frames,
and use `SetImage` if you reuse a framebuffer.

The previous image stays visible while its replacement is prepared and
transmitted, including during resize. Each picture runs at most one job and
remembers only the latest request. `Options.ClearOnReplace` removes the old
image immediately instead.

`Status()` reports the current and last presented generation, busy state,
errors, and the transport in use. `PresentedMsg` marks a committed frame,
`StaleFrameMsg` reports a frame dropped by `SetImageFor` or
`SetImageImmutableFor` after a geometry change, and `ErrorMsg` reports a failed
preparation.

### Fit, crop, and viewport

- **Fit:** `FitContain`, `FitFill`, and `FitCover`, with anchors and an optional
  background color.
- **Crop** (`SetCrop`, `ResetCrop`): selects a source rectangle in pixels, then
  re-prepares it to fill the picture.
- **Viewport** (`SetViewport`, `ResetViewport`): shows a window of cells from
  the already-prepared image. Scrolling a viewport doesn't re-encode or
  retransmit anything.

```go
cmd = tea.Batch(pic.SetSize(80, 60), pic.SetImage(img))
pic.SetViewport(ntpicture.Viewport{Y: 20, Width: 80, Height: 15})
content := pic.View() // rows 20–34 of the prepared image
```

`SetCrop` prepares and uploads the cropped pixels. Unicode-placeholder feature
support does not imply source-rectangle support on virtual placements. For
scrolling without image uploads, use `SetViewport` over a prepared placement.

### Framebuffers and exact pixels

`RasterGeometry()` reports the target cells, pixel size, and physical display
aspect. Render at exactly `Pixels` with `FitFill` and preparation does no
scaling at all.

- For streaming, set `Options.StableID`. Kitty frames then reuse one image ID
  and Bubble Tea redraws nothing.
- `SetResolution` (0–1] and `SetMaxRasterPixels` shrink the Kitty raster
  without changing its cell footprint or aspect.
- `SetImageFor` and `SetImageImmutableFor` drop a frame that was rendered for a
  geometry that has since changed and return a command delivering
  `StaleFrameMsg` with the current `RasterGeometry`.
- `Submit` applies an image and its geometry together, atomically. With
  `Exact: true`, it rejects any image that doesn't match the target pixel size
  instead of resampling it. QR codes use this.

See [examples/framebuffer](./examples/framebuffer/README.md) for a complete
producer.

### Compositing, Sixel, and iTerm2 (`Draw` and `TeaImages`)

`Picture`, `playback.Controller`, and `playback.Layers` implement `uv.Drawable`
(`Draw(scr uv.Screen, area uv.Rectangle)`) and can also emit Bubble Tea overlay
descriptors (`TeaImages(x, y int, occluders ...image.Rectangle) []tea.Image`):

- **Cell-plane compositing (`Draw`):** draws Kitty placeholder cells or blended
  half-block cells directly into a `uv.Screen` (such as `lipgloss.Canvas`)
  without an ANSI parse round-trip, preserving destination cell background
  colors behind transparent pixels. Higher-Z layers drawn afterward occlude
  cells naturally.
- **Overlay-plane bridge (`Options.TeaImages` and `TeaImages`):** with
  `Options{AutoMode: true, TeaImages: true}`, `Picture` keeps `ntpicture`'s
  shared-memory/`StableID` Kitty path when Kitty is supported, switches to
  `PictureTeaImage` when Bubble Tea's `tea.ImageSupportMsg` reports Sixel or
  iTerm2, and uses half-blocks elsewhere. Pass any higher-Z modal bounds as
  `occluders` (or clip directly with `SubtractRects`) so Sixel/iTerm2 overlays
  cut cleanly around dialogs.

```go
pic.Draw(canvas, area)
v := tea.NewView(canvas.Render())
v.Images = append(v.Images, pic.TeaImages(area.Min.X, area.Min.Y, modalRect)...)
return v
```

Sixel has two constraints worth planning for:

- Terminals draw Sixel in six-pixel bands. An image whose pixel height is not
  a multiple of six can lose up to five rows of pixels at the bottom edge, so
  leave padding around content that must stay exact, such as a QR code's quiet
  zone.
- A Sixel image on the last row of the screen scrolls it. On the alternate
  screen Bubble Tea cuts the image off above that row; inline, it adds a blank
  row below the view. Keep Sixel overlays off the bottom row.

Bubble Tea sizes an overlay from its own cell size, reported in
`tea.ImageSupportMsg`. Forward that message so the session and the renderer
agree on cell pixels.

`DisplayedMode()` reports the `PictureMode` of the currently committed placement
while an asynchronous mode transition prepares its replacement. See
[examples/protocols](./examples/protocols/README.md) for an interactive
comparison across all renderers.

### Stop, keep, and close

- `SetVisible(false)` removes placements but keeps the source.
- `Stop()` cancels pending work and keeps showing the last frame.
- `Close()` cancels work and deletes placements. It's final.
- `Keep()` and `KeepOnMainScreen()` are also final, but they leave the last
  frame on screen after your program exits. Use `KeepOnMainScreen()` when you
  leave the alternate screen on exit.

```go
return m, tea.Sequence(pic.Keep(), tea.Quit)
```

## Terminal sessions

Pictures created without a session own a private one. To share discovery
across several pictures on one terminal connection, create a session yourself:

```go
session := ntpicture.NewTerminalSession(ntpicture.TerminalOptions{})
a := ntpicture.New(ntpicture.Options{Session: session, AutoMode: true})
b := ntpicture.New(ntpicture.Options{Session: session, AutoMode: true})
cmd := tea.Batch(a.Init(), b.Init()) // one probe

// On exit: close both pictures, run their commands, then session.Close().
```

If the host already knows the terminal's capabilities, call
`SetTerminal(kitty, cellWidth, cellHeight)`, `SetCellSize`,
`SetKittyCapability`, or `SetImageProtocol`; these skip probing. Forwarding
Bubble Tea's `tea.ImageSupportMsg` and `uv.PixelSizeEvent` also updates the
session automatically. `ToggleMode()` switches between glyphs and graphics
(`PictureKitty` or `PictureTeaImage`) when supported.

With `AutoMode`, pictures use glyphs until the terminal confirms Kitty support.
Explicitly disabling Kitty skips ntpicture's Kitty probes; Bubble Tea's image
support check still sends its own. Close a shared session on shutdown
after closing its pictures and running their cleanup commands.

### Host-managed discovery (`HostGeometry`)

There are two ways to run discovery. Most programs let the picture do it:

```go
pic := ntpicture.New(ntpicture.Options{AutoMode: true, TeaImages: true})
```

A host that must apply geometry itself (exact pixels, for example) sets
`Options.HostGeometry`. Such a picture ignores terminal messages and
`AutoMode`. The host runs the session, which does the discovery, and applies
the result:

```go
session := ntpicture.NewTerminalSession(ntpicture.TerminalOptions{})
pic := ntpicture.New(ntpicture.Options{Session: session, HostGeometry: true})

func (m model) Init() tea.Cmd { return tea.Batch(m.session.Init(), m.pic.Init()) }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    cmds := []tea.Cmd{m.session.Update(msg), m.pic.Update(msg)}
    if msg, ok := msg.(ntpicture.TerminalSessionMsg); ok && msg.Session == m.session {
        st := m.session.Snapshot()
        mode := st.PreferredMode(true) // Kitty, then Sixel/iTerm2 overlays, then glyphs
        cmds = append(cmds, m.pic.Submit(ntpicture.Frame{ /* image, cells, */ Mode: mode,
            CellWidth: st.CellPixelWidth, CellHeight: st.CellPixelHeight}))
    }
    return m, tea.Batch(cmds...)
}
```

`session.Init()` sends `tea.RequestImageSupport`, so
`TerminalState.ImageProtocol` is filled in once the host forwards
`tea.ImageSupportMsg` to the session. In `View`, compose
`pic.TeaImages(x, y)` into `tea.View.Images` as shown above; `View()` alone
draws nothing in `PictureTeaImage` mode.

### What renders where

For a `Picture` with `AutoMode` and `TeaImages`:

| Environment | Rendering |
| --- | --- |
| Terminal answers the Kitty graphics query | Kitty |
| iTerm2, WezTerm, or mintty, outside tmux | iTerm2 inline images (`PictureTeaImage`) |
| Terminal reports Sixel | Sixel (`PictureTeaImage`) |
| tmux with `allow-passthrough on`, Kitty-capable outer terminal | Kitty |
| tmux built with Sixel, attached client advertises it | Sixel (`PictureTeaImage`) |
| tmux otherwise, and everything else | Half-block glyphs |

Without `TeaImages` the choice is Kitty or glyphs. Upgrading ntpicture does
not by itself turn on Sixel or iTerm2: the host has to set `TeaImages` and
compose the overlays.

Inside tmux, Sixel support is tmux's answer, not the outer terminal's, and
tmux only draws it for clients whose terminal features include `sixel`. To see
what tmux believes about each attached client:

```sh
tmux list-clients -F '#{client_termname} #{client_termfeatures}'
```

`NT_KITTY=unsupported` (or `TerminalOptions.Kitty`) turns off Kitty only. A
`TeaImages` picture still uses Sixel or iTerm2 when the terminal has them. To
force glyphs everywhere, also leave `TeaImages` off or call
`SetMode(ntpicture.PictureGlyph)`.

See [Kitty graphics](./KITTY.md) for capability detection and overrides,
transport formats, shared-memory cleanup, tmux, frame updates, and playback
caching.

Source and prepared images are capped at 32 Mi pixels. Pending shared memory is
capped at 64 MiB per process. These caps are safety bounds, not a memory
budget; your app still owns aggregate limits.

## Animation

```go
img, player, err := animation.DecodeContext(ctx, data, animation.Options{Animate: true})
if err != nil { return err }
if player == nil { return showStill(img) } // single frame

ctrl := playback.New(player, playback.Options{})
cmd := tea.Batch(ctrl.Init(), ctrl.SetSize(60, 20))
cmd = ctrl.Update(msg)
cmd = ctrl.Pause(true)
cmd = ctrl.Seek(12)   // one-based
cmd = ctrl.SetRate(2) // 0.25x–4x
cmd = ctrl.Close()
```

The decoders honor frame delays, transparency, disposal, and loop counts. GIF
frames stay paletted, and WebP frames decode lazily. Default limits are
128 MiB input, 32 Mi canvas pixels, 1,000 frames, and 64 MiB of GIF frame
storage; `animation.Options.Limits` can lower them. Playback is
deadline-paced, so a slow terminal slows playback instead of queuing a
backlog. `playback.New` and `playback.NewSource` stream with stable Kitty image
IDs by default (`playback.Options.FreshIDs` opts out; `Options.Picture.StableID`
is ignored). Errors appear in `ctrl.Status().Err`.

### Composites and layers

`animation.NewComposite` places several animated regions on an immutable base
image. Each region keeps its own timing. `Composite.Window` crops and rescales
a composite into a new, smaller source; it's the pixel-level counterpart to a
viewport. `playback.Layers` presents a composite under Kitty by sending the
base once (forcing `FitFill` and a fresh Kitty ID on the base picture so a
composite rendered at `RasterGeometry().Pixels` maps 1:1 onto the cell grid)
and updating only the cell-aligned animated windows (which use stable IDs
unless `Options.FreshIDs` is set). Under glyphs, it animates the flattened
image.

```go
source, err := animation.NewComposite(ctx, base, []animation.Region{
    {Key: "left", Rect: image.Rect(0, 0, 240, 180), Player: gifPlayer},
    {Key: "right", Rect: image.Rect(240, 0, 480, 180), Player: webpPlayer},
}, nil)
layers := playback.NewLayers(source, playback.Options{
    Picture: ntpicture.Options{Session: session},
})
```

For terminal frame caching and its memory limit, see
[playback caching](./KITTY.md#playback-caching).

### Mixing stills and animations

`*ntpicture.Picture`, `*playback.Controller`, and `*playback.Layers` share one
presentation method set: `Init`, `Update`, `View`, `Draw`, `TeaImages`, sizing,
terminal, mode, viewport, visibility, `Stop`, `Keep`, `KeepOnMainScreen`, and
`Close`. A document or list can hold any of them behind a small interface of
its own. [examples/animation/scroll.go](./examples/animation/scroll.go) scrolls
a document of mixed images this way.

## Sandboxed decoding

`decoders/worker` decodes untrusted still images in a separate process
confined by [ntmediabox](https://github.com/NimbleTerminal/ntmediabox) and
[ntconfine](https://github.com/NimbleTerminal/ntconfine): Landlock plus
seccomp on Linux, `sandbox-exec` on macOS, and no enforcement on Windows. The
host treats the worker as hostile. Every length and dimension it sends is
checked against caps you choose (defaults: 16 Mi pixels, 8192 per side, 10 s)
before memory is allocated, the returned format name must be one of the six
the worker can produce, and a timeout or protocol violation kills the worker.

```go
// Host: one worker per session; requests on a session are serialized.
s, err := worker.Start(worker.Config{
    WorkerPath: exe, WorkerArgs: []string{"--decode-worker"}, StagePath: exe,
})
if err != nil { return err }
defer s.Close()
if !s.Enforced() { log.Println("decoding without OS confinement:", s.Support().Detail) }
img, format, err := s.Decode(ctx, data)
```

Your binary plays three roles: host (above), Linux stage (handle
`ntmediabox.StageArg` in `main`, or ship `ntconfine-stage` beside the binary
and leave `StagePath` empty), and worker (call `worker.Serve` on
`ntmediabox.WorkerConn()` when `--decode-worker` is set). The worker binary
must be a regular file owned by you or root and not group- or world-writable.
After a timeout the session is closed and must be started again.

What this does not cover. `Config.AllowUnsandboxed` runs the worker with no
OS confinement when enforcement is unavailable, and nothing stops the call;
check `Session.Support` or `ntmediabox.Probe` before relying on it. GIF and
WebP animation decoding in the `animation` package stays in-process. The
worker shares the host kernel; ntconfine's SECURITY.md has the full threat
model and syscall policy.

Importing `decoders/worker` links ntmediabox and ntconfine, which are
AGPL-3.0 with a linking exception that covers MIT modules such as this one.
The plain `decoders` blank import does not link them.

## Other packages

- `nimbleterminal.dev/ntpicture/decoders` registers PNG, JPEG, GIF, WebP, BMP,
  and TIFF with `image.Decode`. Its `worker` subpackage decodes untrusted
  images in an OS-confined subprocess (see [Sandboxed decoding](#sandboxed-decoding)).
- `nimbleterminal.dev/ntpicture/legacy` provides the NTCharts `picture.Model`
  API and process-wide capability helpers, for existing NTCharts code. See
  [MIGRATION.md](./MIGRATION.md).

## Examples

```sh
task build-examples   # bin/ntpicture-{still,simple,grid,animation,framebuffer,protocols,print,eventloop}
task run-still
task serve-wasm-site  # http://localhost:8000/web/
GOWORK=off go -C examples run ./protocols --layers
GOWORK=off go -C examples run ./print --mode glyph --width 40 photo.png
GOWORK=off go -C examples run ./eventloop photo.png  # no Bubble Tea: Probe in a hand-written input loop
```

| Example | Shows |
| --- | --- |
| `still` | A generated gradient |
| `simple` | An embedded-image viewer |
| `grid` | An interactive `GridImage` board |
| `animation` | GIF and WebP playback, plus `--composite` layers and `--scroll` mixed documents |
| `framebuffer` | A live rendered scene with stable IDs, panning, and resolution steps |
| `protocols` | Interactive comparison of `ntpicture` Kitty, Bubble Tea `View.Images` (Kitty, iTerm2, Sixel, Half-blocks), Z-occluder clipping, and animated `Layers` |
| `print` | An image printed without Bubble Tea, with `Print` or `Render` |
| `eventloop` | A raw-mode viewer with its own input loop, using `Probe` and `Render` |

Run `print` or [`protocols`](./examples/protocols/README.md) with `--help` to
list the available options. Both still accept single-dash spellings such as
`-mode` and `-protocol`. For a filename starting with a dash, use
`print -- -photo.png`.

`print` and `eventloop` are programs without Bubble Tea. `print` is a
command-line tool that shows an image with `Print`, or with `Render` and its
cleanup function under `--transient`. `eventloop` owns its input loop and
detects support with `Probe`; in the browser demo it runs beside its own
source. The other examples are Bubble Tea programs, and all but `print` run
natively and in the browser via
[booba](https://github.com/NimbleTerminal/booba). The examples are a
separate Go module, so booba isn't a dependency of the library.

### Optional Ultraviolet renderer

The native and browser demos use an
[Ultraviolet fork](https://github.com/neomantra/ultraviolet/commit/9b407e825b29442f5c5ef44ef173bdfee8b76306)
that reduces the work Bubble Tea does when drawing Kitty placeholder grids
and comparing unchanged rows. The library uses upstream Ultraviolet.
`StableID` works with either renderer.

To try the same renderer in your application, add this line to the
application's `go.mod` and run `go mod tidy`. Go only applies replacements
from the main module when building outside a workspace.

```go
replace github.com/charmbracelet/ultraviolet => github.com/neomantra/ultraviolet v0.0.0-20261214174418-9b407e825b29
```

Remove the line and run `go mod tidy` again to return to upstream.

## Open Collaboration

Run `task ci` before submitting changes. See [DEVELOP.md](./DEVELOP.md) for
tooling, consumer checks, manual acceptance checks, and releases.

Contributions and feedback are welcome. Please follow our [Code of
Conduct](./CODE_OF_CONDUCT.md).

- [Report an issue](https://github.com/NimbleTerminal/ntpicture/issues)
- [Submit a pull request](https://github.com/NimbleTerminal/ntpicture/pulls)

## Acknowledgements

We are very thankful to [Kitty](https://sw.kovidgoyal.net/kitty/) and [Ghostty](https://ghostty.org) and [Charm](https://charm.land) for a powerful platform to build on.

## License

Source code: [MIT License](./LICENSE). Artwork exceptions are listed in
[NOTICE.md](./NOTICE.md); dependency licenses are in
[THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md).

Copyright (c) 2026 [Neomantra Corp](https://www.neomantra.com).

----
Made with :heart: and :fire: by the team behind [Nimble
Terminal](https://nimbleterminal.dev).
