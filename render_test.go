package ntpicture

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"strings"
	"testing"
	"time"
)

// stubRenderTerminal keeps Render away from the terminal running the tests
// and returns a pointer to the number of probes sent.
func stubRenderTerminal(t *testing.T, probe ProbeResult, geom terminalGeometry) *int {
	t.Helper()
	t.Setenv("NT_KITTY", "")
	t.Setenv("NT_TMUX", "0")
	t.Setenv("TERM", "")
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("LC_TERMINAL", "")
	t.Setenv("STY", "")
	probes := new(int)
	oldProbe, oldGeom, oldIsTerminal := probeTerminalFn, terminalGeometryFn, isTerminalFn
	probeTerminalFn = func(bool, time.Duration) ProbeResult { *probes++; return probe }
	terminalGeometryFn = func() terminalGeometry { return geom }
	reset := func() {
		renderProbe.Lock()
		renderProbe.done, renderProbe.result = false, ProbeResult{}
		renderProbe.Unlock()
	}
	reset()
	t.Cleanup(func() {
		probeTerminalFn, terminalGeometryFn, isTerminalFn = oldProbe, oldGeom, oldIsTerminal
		reset()
	})
	return probes
}

func renderTestImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 255 / w), G: uint8(y * 255 / h), B: 128, A: 255})
		}
	}
	return img
}

func TestRenderGlyph(t *testing.T) {
	probes := stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilitySupported}, terminalGeometry{})
	img := renderTestImage(8, 8)
	out, cleanup, err := Render(img, RenderOptions{Width: 4, Height: 2, Mode: RenderGlyph, Fit: FitFill})
	if err != nil {
		t.Fatal(err)
	}
	if cleanup == nil {
		t.Fatal("cleanup is nil")
	}
	cleanup()
	cleanup()
	if *probes != 0 {
		t.Fatalf("explicit glyph mode probed %d times", *probes)
	}
	want := string(appendGlyph(nil, prepareSource(img, FitFill, 4, 2, 1, 2, color.Transparent, AnchorCenter)))
	if out != want {
		t.Fatalf("glyph output differs from the shared encoder:\n%q\n%q", out, want)
	}
	if lines := strings.Split(out, "\n"); len(lines) != 2 || strings.Count(lines[0], "▄") != 4 {
		t.Fatalf("want 2 lines of 4 cells, got %q", out)
	}
}

// Glyph pixels are square only for 1:2 cells. For other cells the fit must use
// the cell rectangle's real proportions, or an image that exactly fills the
// derived grid would be letterboxed and shown distorted.
func TestRenderGlyphFitsInCellProportions(t *testing.T) {
	stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilityUnsupported}, terminalGeometry{})
	red := image.NewRGBA(image.Rect(0, 0, 90, 90))
	for i := 0; i < len(red.Pix); i += 4 {
		red.Pix[i], red.Pix[i+3] = 255, 255
	}
	blue := color.RGBA{B: 255, A: 255}
	const padding = "0;0;255m"
	for _, cell := range [][2]int{{10, 30}, {8, 16}, {9, 19}, {16, 16}, {20, 10}} {
		// Width only: the derived grid has the image's shape, so nothing is padded.
		opts := RenderOptions{Width: 30, MaxHeight: 100, Mode: RenderGlyph, Background: blue, CellPixelWidth: cell[0], CellPixelHeight: cell[1]}
		out, _, err := Render(red, opts)
		if err != nil {
			t.Fatal(err)
		}
		wantRows := int(math.Round(30 * float64(cell[0]) / float64(cell[1])))
		if rows := strings.Count(out, "\n") + 1; rows != wantRows {
			t.Errorf("cell %v: got %d rows, want %d", cell, rows, wantRows)
		}
		if strings.Contains(out, padding) {
			t.Errorf("cell %v: square image padded in its own derived grid", cell)
		}
	}
	// A 30x30 grid of 10x30 cells is 300x900 px: the square occupies the middle third.
	out, _, err := Render(red, RenderOptions{Width: 30, Height: 30, Mode: RenderGlyph, Background: blue, CellPixelWidth: 10, CellPixelHeight: 30})
	if err != nil {
		t.Fatal(err)
	}
	var imageRows int
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, padding) {
			imageRows++
		}
	}
	if imageRows != 10 {
		t.Errorf("want the square on 10 of 30 rows, got %d", imageRows)
	}
}

func TestRenderAutoFallsBackToGlyph(t *testing.T) {
	probes := stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilityUnsupported}, terminalGeometry{})
	for range 2 {
		out, cleanup, err := Render(renderTestImage(4, 4), RenderOptions{Width: 4, Height: 2})
		if err != nil {
			t.Fatal(err)
		}
		cleanup()
		if out == "" || strings.Contains(out, "\x1b_G") || !strings.Contains(out, "▄") {
			t.Fatalf("want glyph output, got %q", out)
		}
	}
	if *probes != 1 {
		t.Fatalf("want one cached probe, got %d", *probes)
	}
}

func TestRenderAutoKittyAndCleanup(t *testing.T) {
	stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilitySupported, CellPixelWidth: 10, CellPixelHeight: 20}, terminalGeometry{})
	var term bytes.Buffer
	out, cleanup, err := Render(renderTestImage(40, 40), RenderOptions{Width: 4, Height: 2, Output: &term})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "\x1b_G") || !strings.Contains(out, "c=4,r=2") || !strings.Contains(out, "U=1") {
		t.Fatalf("want a Kitty virtual placement of 4x2 cells, got %q", out[:min(len(out), 80)])
	}
	grid := out[strings.LastIndex(out, "\x1b\\")+2:]
	if strings.Count(grid, "\n") != 1 || strings.Count(grid, "\U0010EEEE") != 8 {
		t.Fatalf("want a 4x2 placeholder grid, got %q", grid)
	}
	if term.Len() != 0 {
		t.Fatalf("Render wrote %q before cleanup", term.String())
	}
	cleanup()
	deleted := term.String()
	if !strings.HasPrefix(deleted, "\x1b_Ga=d,d=I,i=") {
		t.Fatalf("want a delete sequence, got %q", deleted)
	}
	cleanup()
	if term.String() != deleted {
		t.Fatal("second cleanup wrote again")
	}
}

func TestRenderKittyOverrides(t *testing.T) {
	probes := stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilityUnsupported}, terminalGeometry{})
	img := renderTestImage(16, 16)
	var sink bytes.Buffer
	for name, opts := range map[string]RenderOptions{
		"mode":       {Width: 2, Height: 1, Mode: RenderKitty, Output: &sink},
		"capability": {Width: 2, Height: 1, Kitty: KittyCapabilitySupported, Output: &sink},
	} {
		out, cleanup, err := Render(img, opts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		cleanup()
		if !strings.HasPrefix(out, "\x1b_G") {
			t.Fatalf("%s: want Kitty output, got %q", name, out)
		}
	}
	out, _, err := Render(img, RenderOptions{Width: 2, Height: 1, Kitty: KittyCapabilityUnsupported})
	if err != nil || strings.Contains(out, "\x1b_G") {
		t.Fatalf("unsupported override: out=%q err=%v", out, err)
	}
	t.Setenv("NT_KITTY", "supported")
	if out, _, err = Render(img, RenderOptions{Width: 2, Height: 1}); err != nil || !strings.HasPrefix(out, "\x1b_G") {
		t.Fatalf("environment override: out=%q err=%v", out, err)
	}
	if *probes != 0 {
		t.Fatalf("overrides probed %d times", *probes)
	}
}

func TestRenderSize(t *testing.T) {
	square, wide, page := image.Rect(0, 0, 100, 100), image.Rect(0, 0, 4000, 1000), image.Rect(0, 0, 520, 1600)
	for _, tc := range []struct {
		name               string
		w, h               int
		b                  image.Rectangle
		mode               PictureMode
		maxCols, maxRows   int
		wantCols, wantRows int
	}{
		{"explicit", 7, 3, square, PictureGlyph, 80, 24, 7, 3},
		{"explicit ignores bounds", 90, 30, square, PictureGlyph, 80, 24, 90, 30},
		{"width only", 40, 0, square, PictureGlyph, 80, 24, 40, 20},
		{"width only, height bounded", 80, 0, square, PictureGlyph, 80, 24, 80, 24},
		{"height only", 0, 10, square, PictureGlyph, 80, 24, 20, 10},
		{"height only, width bounded", 0, 10, wide, PictureGlyph, 30, 24, 30, 10},
		{"glyph natural size", 0, 0, image.Rect(0, 0, 20, 20), PictureGlyph, 80, 24, 20, 10},
		{"kitty natural size", 0, 0, square, PictureKitty, 80, 24, 13, 7},
		{"tea image natural size", 0, 0, square, PictureTeaImage, 80, 24, 13, 7},
		{"shrinks to width", 0, 0, wide, PictureGlyph, 80, 24, 80, 10},
		{"shrinks to height", 0, 0, image.Rect(0, 0, 100, 400), PictureGlyph, 80, 10, 5, 10},
		{"tall page in a box", 0, 0, page, PictureGlyph, 56, 22, 14, 22},
		{"never empty", 1, 0, image.Rect(0, 0, 1000, 1), PictureGlyph, 80, 24, 1, 1},
	} {
		cols, rows := renderSize(tc.w, tc.h, tc.b, tc.mode, 8, 16, tc.maxCols, tc.maxRows)
		if cols != tc.wantCols || rows != tc.wantRows {
			t.Errorf("%s: got %dx%d, want %dx%d", tc.name, cols, rows, tc.wantCols, tc.wantRows)
		}
	}
}

func TestRenderBounds(t *testing.T) {
	for name, tc := range map[string]struct {
		geom       terminalGeometry
		opts       RenderOptions
		cols, rows int
	}{
		"default box":       {terminalGeometry{}, RenderOptions{}, 48, 24},
		"terminal box":      {terminalGeometry{cols: 120, rows: 41}, RenderOptions{}, 80, 40},
		"max box":           {terminalGeometry{cols: 120, rows: 41}, RenderOptions{MaxWidth: 56, MaxHeight: 22}, 44, 22},
		"max width only":    {terminalGeometry{cols: 120, rows: 41}, RenderOptions{MaxWidth: 30}, 30, 15},
		"width, max height": {terminalGeometry{}, RenderOptions{Width: 60, MaxHeight: 9}, 60, 9},
	} {
		stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilityUnsupported}, tc.geom)
		out, _, err := Render(renderTestImage(400, 400), tc.opts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		lines := strings.Split(out, "\n")
		if cols := strings.Count(lines[0], "▄"); cols != tc.cols || len(lines) != tc.rows {
			t.Errorf("%s: got %dx%d, want %dx%d", name, cols, len(lines), tc.cols, tc.rows)
		}
	}
}

func TestRenderRejectsBadInput(t *testing.T) {
	stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilityUnsupported}, terminalGeometry{})
	for name, tc := range map[string]struct {
		img  image.Image
		opts RenderOptions
	}{
		"nil image":    {nil, RenderOptions{}},
		"empty image":  {image.NewRGBA(image.Rectangle{}), RenderOptions{}},
		"unknown mode": {renderTestImage(2, 2), RenderOptions{Mode: 9}},
		"too large":    {renderTestImage(2, 2), RenderOptions{Width: 1 << 20, Height: 1 << 20}},
	} {
		out, cleanup, err := Render(tc.img, tc.opts)
		if err == nil || out != "" {
			t.Errorf("%s: want an error, got %q", name, out)
		}
		if cleanup == nil {
			t.Fatalf("%s: cleanup is nil", name)
		}
		cleanup()
	}
}

// fdWriter is a writer with a file descriptor, like *os.File.
type fdWriter struct{ bytes.Buffer }

func (*fdWriter) Fd() uintptr { return 3 }

func TestPrint(t *testing.T) {
	img := renderTestImage(4, 4)
	probes := stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilitySupported}, terminalGeometry{})

	// Not a terminal: glyphs, and the terminal is never asked.
	isTerminalFn = func(uintptr) bool { return false }
	var buf bytes.Buffer
	var file fdWriter
	for name, w := range map[string]interface {
		io.Writer
		String() string
	}{"buffer": &buf, "file": &file} {
		if err := Print(w, img, RenderOptions{Width: 4}); err != nil {
			t.Fatal(err)
		}
		if out := w.String(); !strings.HasSuffix(out, "\x1b[0m\n") || strings.Count(out, "\n") != 2 || strings.Contains(out, "\x1b_G") {
			t.Fatalf("%s: want two glyph lines ending in a newline, got %q", name, out)
		}
	}
	if *probes != 0 {
		t.Fatalf("Print to a non-terminal probed %d times", *probes)
	}
	t.Setenv("NT_KITTY", "supported")
	buf.Reset()
	if err := Print(&buf, img, RenderOptions{Width: 4}); err != nil || strings.Contains(buf.String(), "\x1b_G") {
		t.Fatalf("NT_KITTY applied to a non-terminal writer: %q %v", buf.String(), err)
	}
	t.Setenv("NT_KITTY", "")

	// The caller vouches for the destination.
	buf.Reset()
	if err := Print(&buf, img, RenderOptions{Width: 4, Kitty: KittyCapabilitySupported}); err != nil || !strings.HasPrefix(buf.String(), "\x1b_G") {
		t.Fatalf("explicit capability: %q %v", buf.String(), err)
	}
	buf.Reset()
	if err := Print(&buf, img, RenderOptions{Width: 4, Mode: RenderSixel}); err != nil || !strings.Contains(buf.String(), "\x1bP0;1q") {
		t.Fatalf("explicit sixel mode to buffer: %q %v", buf.String(), err)
	}
	buf.Reset()
	if err := Print(&buf, img, RenderOptions{Width: 4, Mode: RenderITerm2}); err != nil || !strings.Contains(buf.String(), "\x1b]1337;File=") {
		t.Fatalf("explicit iterm2 mode to buffer: %q %v", buf.String(), err)
	}
	if *probes != 0 {
		t.Fatalf("explicit modes to buffer probed %d times", *probes)
	}

	// A terminal: detection runs.
	isTerminalFn = func(uintptr) bool { return true }
	var tty fdWriter
	if err := Print(&tty, img, RenderOptions{Width: 4}); err != nil || !strings.HasPrefix(tty.String(), "\x1b_G") {
		t.Fatalf("terminal writer: %q %v", tty.String(), err)
	}
	if *probes != 1 {
		t.Fatalf("want one probe for a terminal writer, got %d", *probes)
	}
}

// A semi-transparent background must be composited once, whatever the cells'
// shape: twice would darken the padding only for cells that are not 1:2.
func TestRenderGlyphCompositesBackgroundOnce(t *testing.T) {
	stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilityUnsupported}, terminalGeometry{})
	half := color.RGBA{B: 128, A: 128} // premultiplied: shown as 0;0;128
	for _, cell := range [][2]int{{8, 16}, {10, 30}, {16, 16}} {
		for _, fit := range []FitMode{FitContain, FitCover} {
			opts := RenderOptions{Width: 12, Height: 12, Fit: fit, Mode: RenderGlyph, Background: half, CellPixelWidth: cell[0], CellPixelHeight: cell[1]}
			out, _, err := Render(image.NewRGBA(image.Rect(0, 0, 40, 10)), opts) // fully transparent image
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(out, "\x1b[48;2;0;0;128m") != 12 || strings.Contains(out, "0;0;191m") {
				t.Errorf("cell %v fit %v: background not composited exactly once: %q", cell, fit, out[:min(len(out), 60)])
			}
		}
	}
}

func TestRenderGlyphCoverFillsNonSquareCells(t *testing.T) {
	stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilityUnsupported}, terminalGeometry{})
	red := image.NewRGBA(image.Rect(0, 0, 90, 30))
	for i := 0; i < len(red.Pix); i += 4 {
		red.Pix[i], red.Pix[i+3] = 255, 255
	}
	opts := RenderOptions{Width: 10, Height: 10, Fit: FitCover, Mode: RenderGlyph, Background: color.RGBA{B: 255, A: 255}, CellPixelWidth: 10, CellPixelHeight: 30}
	out, _, err := Render(red, opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "0;0;255m") || strings.Count(out, "▄") != 100 {
		t.Errorf("cover left background showing: %q", out[:min(len(out), 80)])
	}
}

// Output that does not go to the terminal must not depend on the terminal.
func TestPrintToNonTerminalIgnoresTerminalGeometry(t *testing.T) {
	stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilitySupported, CellPixelWidth: 10, CellPixelHeight: 30}, terminalGeometry{cols: 200, rows: 60, cellW: 10, cellH: 30})
	asked := 0
	terminalGeometryFn = func() terminalGeometry { asked++; return terminalGeometry{cols: 200, rows: 60, cellW: 10, cellH: 30} }
	isTerminalFn = func(uintptr) bool { return false }
	var buf bytes.Buffer
	if err := Print(&buf, renderTestImage(400, 400), RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if cols := strings.Count(lines[0], "▄"); asked != 0 || cols != 48 || len(lines) != 24 {
		t.Fatalf("asked the terminal %d times; got %dx%d, want the 80x24 default box of 48x24", asked, cols, len(lines))
	}
	isTerminalFn = func(uintptr) bool { return true }
	var tty fdWriter
	if err := Print(&tty, renderTestImage(400, 400), RenderOptions{Mode: RenderGlyph}); err != nil || asked != 1 {
		t.Fatalf("terminal writer: asked %d times, err %v", asked, err)
	}
}

func TestRenderTmuxPassthroughOption(t *testing.T) {
	stubRenderTerminal(t, ProbeResult{}, terminalGeometry{})
	on, off := true, false
	img := renderTestImage(16, 16)
	var sink bytes.Buffer
	wrapped, cleanup, err := Render(img, RenderOptions{Width: 2, Height: 1, Mode: RenderKitty, TmuxPassthrough: &on, Output: &sink})
	if err != nil || !strings.HasPrefix(wrapped, "\x1bPtmux;") {
		t.Fatalf("passthrough on: %q %v", wrapped[:min(len(wrapped), 20)], err)
	}
	cleanup()
	if !strings.HasPrefix(sink.String(), "\x1bPtmux;") {
		t.Fatalf("cleanup not wrapped: %q", sink.String())
	}
	t.Setenv("NT_TMUX", "1")
	plain, _, err := Render(img, RenderOptions{Width: 2, Height: 1, Mode: RenderKitty, TmuxPassthrough: &off, Output: &sink})
	if err != nil || !strings.HasPrefix(plain, "\x1b_G") {
		t.Fatalf("passthrough off overrides the environment: %q %v", plain[:min(len(plain), 20)], err)
	}
}

func TestRenderOneRowTerminal(t *testing.T) {
	stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilityUnsupported}, terminalGeometry{cols: 40, rows: 1})
	out, _, err := Render(renderTestImage(400, 400), RenderOptions{Mode: RenderGlyph})
	if err != nil || strings.Contains(out, "\n") {
		t.Fatalf("want one row in a one-row terminal, got %d: %v", strings.Count(out, "\n")+1, err)
	}
}

// A cell size learned by the probe applies to later explicit-mode calls too.
func TestRenderReusesProbedCellSize(t *testing.T) {
	stubRenderTerminal(t, ProbeResult{Kitty: KittyCapabilityUnsupported, CellPixelWidth: 10, CellPixelHeight: 30}, terminalGeometry{})
	img := renderTestImage(90, 90)
	rows := func(opts RenderOptions) int {
		out, _, err := Render(img, opts)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(out, "\n") + 1
	}
	if got := rows(RenderOptions{Width: 30, Mode: RenderGlyph}); got != 15 {
		t.Fatalf("before any probe: got %d rows, want 15 for 8x16 cells", got)
	}
	if got := rows(RenderOptions{Width: 30}); got != 10 {
		t.Fatalf("probing call: got %d rows, want 10 for 10x30 cells", got)
	}
	if got := rows(RenderOptions{Width: 30, Mode: RenderGlyph}); got != 10 {
		t.Fatalf("after the probe: got %d rows, want 10 for 10x30 cells", got)
	}
}

func TestRenderSixelAndAutoDetection(t *testing.T) {
	probes := stubRenderTerminal(t, ProbeResult{
		Mode:            RenderSixel,
		Kitty:           KittyCapabilityUnsupported,
		Sixel:           true,
		CellPixelWidth:  10,
		CellPixelHeight: 16,
	}, terminalGeometry{})

	// Non-zero SubImage bounds verify normalizeSixelImage handles shifted origins
	// and trims height 16 (1 row * 16 px) down to a multiple of 6 (12 px).
	full := renderTestImage(60, 50)
	sub := full.SubImage(image.Rect(10, 10, 50, 42))

	var sink bytes.Buffer
	out, cleanup, err := Render(sub, RenderOptions{Width: 2, Height: 1, Fit: FitFill, Output: &sink})
	if err != nil {
		t.Fatal(err)
	}
	if *probes != 1 {
		t.Fatalf("want 1 probe for RenderAuto sixel, got %d", *probes)
	}
	if !strings.Contains(out, "\x1bP0;1q\"1;1;20;12") {
		t.Fatalf("want Sixel DCS with 20x12 band-trimmed raster, got %q", out[:min(len(out), 120)])
	}
	if rows := strings.Count(out, "\n") + 1; rows != 1 {
		t.Fatalf("want 1 line for 2x1 cell box, got %d", rows)
	}
	cleanup()
	cleanup()
	if sink.Len() != 0 {
		t.Fatalf("Sixel cleanup should be a no-op, wrote %q", sink.String())
	}

	// Explicit RenderSixel must not probe and must preserve multi-row line count.
	probes = stubRenderTerminal(t, ProbeResult{Mode: RenderGlyph, Kitty: KittyCapabilityUnsupported}, terminalGeometry{})
	out, _, err = Render(sub, RenderOptions{Width: 4, Height: 3, Mode: RenderSixel, CellPixelWidth: 8, CellPixelHeight: 16})
	if err != nil {
		t.Fatal(err)
	}
	if *probes != 0 {
		t.Fatalf("explicit RenderSixel probed %d times", *probes)
	}
	if rows := strings.Count(out, "\n") + 1; rows != 3 {
		t.Fatalf("want 3 lines for 4x3 Sixel cell box, got %d", rows)
	}
}

func TestRenderITerm2AndAutoDetection(t *testing.T) {
	probes := stubRenderTerminal(t, ProbeResult{
		Mode:            RenderITerm2,
		Kitty:           KittyCapabilityUnsupported,
		ITerm2:          true,
		CellPixelWidth:  10,
		CellPixelHeight: 20,
	}, terminalGeometry{})

	var sink bytes.Buffer
	out, cleanup, err := Render(renderTestImage(40, 40), RenderOptions{Width: 4, Height: 2, Fit: FitFill, Output: &sink})
	if err != nil {
		t.Fatal(err)
	}
	if *probes != 1 {
		t.Fatalf("want 1 probe for RenderAuto iTerm2, got %d", *probes)
	}
	if rows := strings.Count(out, "\n") + 1; rows != 2 {
		t.Fatalf("want 2 lines for 4x2 iTerm2 cell box, got %d", rows)
	}
	const oscPrefix = "\x1b]1337;File="
	start := strings.Index(out, oscPrefix)
	if start < 0 {
		t.Fatalf("missing iTerm2 OSC 1337 sequence in %q", out[:min(len(out), 120)])
	}
	osc := out[start+len(oscPrefix):]
	end := strings.Index(osc, "\a")
	if end < 0 {
		end = strings.Index(osc, "\x1b\\")
	}
	if end < 0 {
		t.Fatalf("unterminated iTerm2 OSC 1337 sequence")
	}
	header, payloadB64, ok := strings.Cut(osc[:end], ":")
	if !ok {
		t.Fatalf("missing payload separator in iTerm2 header %q", osc[:end])
	}
	for _, wantParam := range []string{"inline=1", "width=4", "height=2", "preserveAspectRatio=0", "doNotMoveCursor=1"} {
		if !strings.Contains(header, wantParam) {
			t.Errorf("iTerm2 header %q missing %q", header, wantParam)
		}
	}
	pngBytes, err := base64.StdEncoding.DecodeString(payloadB64)
	if err != nil {
		t.Fatalf("decode iTerm2 base64 payload: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("decode iTerm2 PNG payload: %v", err)
	}
	if decoded.Bounds().Dx() != 40 || decoded.Bounds().Dy() != 40 {
		t.Fatalf("want 40x40 iTerm2 PNG, got %v", decoded.Bounds())
	}
	cleanup()
	if sink.Len() != 0 {
		t.Fatalf("iTerm2 cleanup should be a no-op, wrote %q", sink.String())
	}
}

func TestRenderScreenSuppressesAutoProbe(t *testing.T) {
	probes := stubRenderTerminal(t, ProbeResult{Mode: RenderSixel, Sixel: true}, terminalGeometry{})
	t.Setenv("STY", "1234.pts-0")
	out, _, err := Render(renderTestImage(8, 8), RenderOptions{Width: 4, Height: 2})
	if err != nil {
		t.Fatal(err)
	}
	if *probes != 0 {
		t.Fatalf("GNU screen should skip graphics probe, probed %d times", *probes)
	}
	if !strings.Contains(out, "▄") {
		t.Fatalf("want glyph fallback under GNU screen, got %q", out)
	}
}

func TestRenderModeString(t *testing.T) {
	want := map[RenderMode]string{
		RenderAuto:     "auto",
		RenderGlyph:    "glyph",
		RenderKitty:    "kitty",
		RenderSixel:    "sixel",
		RenderITerm2:   "iterm2",
		RenderMode(99): "unknown",
	}
	for mode, name := range want {
		if got := mode.String(); got != name {
			t.Errorf("RenderMode(%d).String() = %q, want %q", mode, got, name)
		}
	}
}
