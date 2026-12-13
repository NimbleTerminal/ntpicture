# Rendering Protocols & Compositing Demo

Interactive Bubble Tea v2.3+ showcase comparing `ntpicture`'s cell-plane
renderers (`Draw`) and Bubble Tea's overlay-plane renderers (`tea.View.Images`
via `TeaImages` and `SubtractRects`).

```sh
GOWORK=off go -C examples run ./protocols
GOWORK=off go -C examples run ./protocols --protocol sixel --layers
```

Use `--protocol` to select the initial renderer, `--layers` to start with
animation, and `--no-occluder` to hide the inspector at startup. Run with
`--help` for the full list of options.

## Renderers (`0`–`5` / `p`)

| Key | `--protocol` | Renderer | Plane |
| --- | --- | --- | --- |
| `0` | `auto` | Auto (Kitty `Draw` → `View.Images` iTerm2/Sixel → Half-blocks) | Auto |
| `1` | `nt-kitty` | `ntpicture` Kitty (POSIX/browser shared memory or direct APC) | Cell (`Draw`) |
| `2` | `tea-kitty` | Bubble Tea `View.Images` (`ImageProtocolKitty`) | Overlay (`TeaImages`) |
| `3` | `iterm2` | Bubble Tea `View.Images` (`ImageProtocolITerm2`, native terminals) | Overlay (`TeaImages`) |
| `4` | `sixel` | Bubble Tea `View.Images` (`ImageProtocolSixel`, native terminals) | Overlay (`TeaImages`) |
| `5` | `glyph` / `tea-halfblocks` | `ntpicture` Half-blocks (`Draw`); press `5` again natively for `View.Images` Half-blocks | Cell / Overlay |

Because Bubble Tea configures `tea.WithImageProtocol` at `tea.NewProgram`
startup, pressing `2`–`5` in a native terminal switches in-place whenever the
running `tea.Program` already matches and otherwise seamlessly restarts
`tea.Program` in-place while preserving window size, animation positions,
backdrop, and occluder state. Terminals such as WezTerm can flip live across all
renderers in one window. In the browser (`ntwebterm`), `0`, `1`, `2`, and `5`
switch live while `3` (iTerm2) and `4` (Sixel) are gated.

## Compositing Controls

- `l`: toggle between a still `*ntpicture.Picture` and an animated
  `*playback.Layers` composite with two independent animated regions.
- `o`: show or hide a floating higher-Z Lip Gloss inspector card over the image.
  Under `View.Images` (Sixel, iTerm2, Kitty), `TeaImages` clips non-overlapping
  slices around the card with `SubtractRects` so overlays never bleed over UI
  dialogs.
  The card also reports what detection saw: terminal name, multiplexer, Kitty
  and shared-memory capability, cell size, and window size. Use it to compare
  terminals or to see why a renderer was chosen.
- `m` / arrow keys: move the floating occluder card across the image.
- `b`: toggle the styled two-tone `lipgloss.Canvas` cell background behind
  transparent and semi-transparent pixels.
- `Space`: pause or resume animated `Layers`.
- `Q`: keep the composed frame on the main screen and quit; `q` clears and quits.
