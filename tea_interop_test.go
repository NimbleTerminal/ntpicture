package ntpicture

import (
	"bytes"
	"image"
	"image/color"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"
)

func TestSubtractRectsDisjointAndComplete(t *testing.T) {
	base := image.Rect(10, 20, 50, 40) // 40x20 = 800 cells
	modal1 := image.Rect(20, 25, 35, 35)
	modal2 := image.Rect(30, 15, 55, 30) // overlaps modal1 and sticks out top/right

	got := SubtractRects(base, modal1, modal2)
	if len(got) == 0 {
		t.Fatal("expected non-empty remainder")
	}

	// Every returned rectangle must be non-empty, inside base, disjoint from
	// all occluders, and pairwise disjoint from every other returned rectangle.
	for i, a := range got {
		if a.Empty() {
			t.Fatalf("rect[%d] is empty", i)
		}
		if !a.In(base) {
			t.Fatalf("rect[%d]=%v is outside base=%v", i, a, base)
		}
		if !a.Intersect(modal1).Empty() || !a.Intersect(modal2).Empty() {
			t.Fatalf("rect[%d]=%v overlaps occluder", i, a)
		}
		for j := i + 1; j < len(got); j++ {
			if !a.Intersect(got[j]).Empty() {
				t.Fatalf("rect[%d]=%v overlaps rect[%d]=%v", i, a, j, got[j])
			}
		}
	}

	// Verify exact cell-by-cell coverage of base \ (modal1 U modal2).
	for y := base.Min.Y; y < base.Max.Y; y++ {
		for x := base.Min.X; x < base.Max.X; x++ {
			pt := image.Pt(x, y)
			wantVisible := !pt.In(modal1) && !pt.In(modal2)
			hits := 0
			for _, r := range got {
				if pt.In(r) {
					hits++
				}
			}
			if wantVisible && hits != 1 {
				t.Fatalf("cell %v: hits=%d, want 1", pt, hits)
			}
			if !wantVisible && hits != 0 {
				t.Fatalf("occluded cell %v: hits=%d, want 0", pt, hits)
			}
		}
	}

	if full := SubtractRects(base, image.Rect(0, 0, 100, 100)); full != nil {
		t.Fatalf("fully occluded base = %v, want nil", full)
	}
	if empty := SubtractRects(image.Rectangle{}, modal1); empty != nil {
		t.Fatalf("empty base = %v, want nil", empty)
	}
}

func TestTerminalSessionImageSupportMsgAndPixelSizeFallback(t *testing.T) {
	t.Setenv("NT_KITTY", "")
	s := NewTerminalSession(TerminalOptions{SharedMemory: KittyCapabilityUnsupported})
	defer s.Close()
	_ = s.Init()

	// WindowSizeMsg + PixelSizeEvent derive cell pixel dimensions when CSI 16 t
	// has not reported them directly.
	if cmd := s.Update(tea.WindowSizeMsg{Width: 80, Height: 25}); cmd != nil {
		t.Fatal("WindowSizeMsg alone should not change cell pixel size")
	}
	if cmd := s.Update(uv.PixelSizeEvent{Width: 720, Height: 450}); cmd == nil {
		t.Fatal("expected notification when PixelSizeEvent derives cell size")
	}
	if st := s.Snapshot(); st.CellPixelWidth != 9 || st.CellPixelHeight != 18 {
		t.Fatalf("derived cell size = %dx%d, want 9x18", st.CellPixelWidth, st.CellPixelHeight)
	}

	// Sixel ImageSupportMsg records ImageProtocol without cancelling Kitty probing.
	if cmd := s.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolSixel, CellWidth: 10, CellHeight: 20}); cmd == nil {
		t.Fatal("expected notification on ImageSupportMsg")
	}
	st := s.Snapshot()
	if st.ImageProtocol != tea.ImageProtocolSixel {
		t.Fatalf("ImageProtocol = %v, want Sixel", st.ImageProtocol)
	}
	if st.Kitty != KittyCapabilityUnknown {
		t.Fatalf("Sixel ImageSupportMsg must not force Kitty unsupported before probe timeout: got %v", st.Kitty)
	}
	if st.CellPixelWidth != 10 || st.CellPixelHeight != 20 {
		t.Fatalf("cell size from ImageSupportMsg = %dx%d, want 10x20", st.CellPixelWidth, st.CellPixelHeight)
	}

	// A direct CSI 16 t report takes precedence over subsequent fallback cell sizes.
	s.Update(uv.CellSizeEvent{Width: 11, Height: 22})
	s.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolITerm2, CellWidth: 10, CellHeight: 20})
	st = s.Snapshot()
	if st.ImageProtocol != tea.ImageProtocolITerm2 || st.CellPixelWidth != 11 || st.CellPixelHeight != 22 {
		t.Fatalf("after CSI 16 t + ITerm2 ImageSupportMsg: got %+v", st)
	}

	// Positive Kitty ImageSupportMsg confirms Kitty and VirtualPlacement.
	s.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 11, CellHeight: 22})
	st = s.Snapshot()
	if st.Kitty != KittyCapabilitySupported || st.VirtualPlacement != KittyCapabilitySupported {
		t.Fatalf("Kitty ImageSupportMsg did not enable Kitty+VirtualPlacement: %+v", st)
	}
}

func TestPictureTeaImageLifecycleViewportOccludersAndKeep(t *testing.T) {
	t.Setenv("NT_KITTY", "")
	sess := NewTerminalSession(TerminalOptions{
		Kitty:        KittyCapabilityUnsupported,
		SharedMemory: KittyCapabilityUnsupported,
	})
	defer sess.Close()

	// Without Options.TeaImages, AutoMode stays in PictureGlyph on Sixel terminals.
	legacyPic := New(Options{Session: sess, AutoMode: true})
	defer func() { _ = legacyPic.Close() }()

	// With Options.TeaImages, AutoMode switches to PictureTeaImage on Sixel/iTerm2.
	pic := New(Options{
		Session:   sess,
		AutoMode:  true,
		TeaImages: true,
		Render:    Config{Fit: FitFill},
	})
	defer func() { _ = pic.Close() }()

	src := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for i := range src.Pix {
		src.Pix[i] = 0xcc
	}

	drivePicture(t, legacyPic, tea.Batch(legacyPic.Init(), legacyPic.SetSize(4, 2), legacyPic.SetImage(src)))
	drivePicture(t, pic, tea.Batch(pic.Init(), pic.SetSize(4, 2), pic.SetImage(src)))

	sixelMsg := tea.ImageSupportMsg{Protocol: tea.ImageProtocolSixel, CellWidth: 10, CellHeight: 20}
	drivePicture(t, legacyPic, legacyPic.Update(sixelMsg))
	drivePicture(t, pic, pic.Update(sixelMsg))

	if legacyPic.Mode() != PictureGlyph {
		t.Fatalf("Picture without TeaImages switched to %v, want PictureGlyph", legacyPic.Mode())
	}
	if pic.Mode() != PictureTeaImage {
		t.Fatalf("Picture with TeaImages in %v, want PictureTeaImage", pic.Mode())
	}
	if g := pic.RasterGeometry(); g.Pixels != image.Pt(40, 40) {
		t.Fatalf("PictureTeaImage RasterGeometry.Pixels = %v, want (40,40)", g.Pixels)
	}
	if view := pic.View(); view != "    \n    " {
		t.Fatalf("PictureTeaImage View() = %q, want 4x2 space placeholder", view)
	}

	imgs := pic.TeaImages(5, 3)
	if len(imgs) != 1 {
		t.Fatalf("len(TeaImages) = %d, want 1", len(imgs))
	}
	im := imgs[0]
	if im.X != 5 || im.Y != 3 || im.Width != 4 || im.Height != 2 || im.Fit != tea.FitStretch || im.Clip != nil || im.Key == "" {
		t.Fatalf("unexpected TeaImage: %+v", im)
	}
	if _, mutable := im.Image.(*image.RGBA); mutable {
		t.Fatal("TeaImages exposed mutable *image.RGBA backing buffer")
	}

	// Viewport scrolling shifts (X, Y) and sets Clip without changing Key or Image.
	pic.SetViewport(Viewport{X: 1, Y: 1, Width: 2, Height: 1})
	scrolled := pic.TeaImages(5, 3)
	if len(scrolled) != 1 {
		t.Fatalf("len(scrolled TeaImages) = %d, want 1", len(scrolled))
	}
	if scrolled[0].Key != im.Key || scrolled[0].X != 4 || scrolled[0].Y != 2 || scrolled[0].Clip == nil || *scrolled[0].Clip != image.Rect(5, 3, 7, 4) {
		t.Fatalf("unexpected scrolled TeaImage: %+v", scrolled[0])
	}
	pic.ResetViewport()

	// Modal occluder splits Clip into disjoint slices sharing the same Key.
	occluded := pic.TeaImages(10, 10, image.Rect(11, 10, 13, 11))
	if len(occluded) != 3 {
		t.Fatalf("len(occluded TeaImages) = %d, want 3", len(occluded))
	}
	for _, part := range occluded {
		if part.Key != im.Key || part.Clip == nil {
			t.Fatalf("unexpected occluded slice: %+v", part)
		}
	}

	// ToggleMode switches PictureTeaImage <-> PictureGlyph when Sixel/iTerm2 is active.
	drivePicture(t, pic, pic.ToggleMode())
	if pic.Mode() != PictureGlyph || pic.TeaImages(0, 0) != nil {
		t.Fatalf("after ToggleMode to glyph: mode=%v, TeaImages=%v", pic.Mode(), pic.TeaImages(0, 0))
	}
	drivePicture(t, pic, pic.ToggleMode())
	if pic.Mode() != PictureTeaImage || len(pic.TeaImages(0, 0)) != 1 {
		t.Fatalf("after ToggleMode back to tea-image: mode=%v", pic.Mode())
	}

	// Keep preserves View, Draw, and TeaImages after finalization.
	drivePicture(t, pic, pic.Keep())
	if len(pic.TeaImages(2, 4)) != 1 || pic.View() != "    \n    " {
		t.Fatal("Keep did not preserve PictureTeaImage outputs")
	}
}

func TestPictureDrawPreservesCanvasBackgroundAcrossModes(t *testing.T) {
	canvasBg := color.RGBA{R: 20, G: 40, B: 80, A: 255}
	newStyledScreen := func(w, h int) uv.ScreenBuffer {
		scr := uv.NewScreenBuffer(w, h)
		for y := range h {
			for x := range w {
				scr.SetCell(x, y, &uv.Cell{
					Content: "X",
					Width:   1,
					Style:   uv.Style{Fg: color.White, Bg: canvasBg},
				})
			}
		}
		return scr
	}

	// 2x2 image: left column transparent, right column opaque red.
	src := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	src.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	src.SetNRGBA(1, 1, color.NRGBA{R: 0, G: 255, B: 0, A: 255})

	// 1. PictureGlyph blends/preserves canvasBg on transparent cells and draws half-blocks on opaque cells.
	pGlyph := New(Options{HostGeometry: true, Render: Config{Fit: FitFill}})
	defer func() { _ = pGlyph.Close() }()
	drivePicture(t, pGlyph, pGlyph.Submit(Frame{
		Image: src, Cols: 2, Rows: 1, Mode: PictureGlyph, CellWidth: 8, CellHeight: 16,
	}))
	scr := newStyledScreen(4, 3)
	pGlyph.Draw(&scr, uv.Rect(1, 1, 2, 1))
	left := scr.CellAt(1, 1)
	if left == nil || left.Content != " " || left.Style.Bg != canvasBg {
		t.Fatalf("transparent glyph cell = %+v, want space with canvasBg", left)
	}
	right := scr.CellAt(2, 1)
	if right == nil || right.Content != "▄" || right.Style.Bg != (color.RGBA{R: 255, A: 255}) || right.Style.Fg != (color.RGBA{G: 255, A: 255}) {
		t.Fatalf("opaque glyph cell = %+v, want half-block red over green", right)
	}
	// Untouched cell outside area keeps its original content.
	if untouched := scr.CellAt(0, 0); untouched == nil || untouched.Content != "X" {
		t.Fatalf("untouched cell = %+v", untouched)
	}

	// 2. PictureKitty writes placeholder cells while preserving canvasBg.
	pKitty := New(Options{HostGeometry: true, Render: Config{Fit: FitFill}})
	defer func() { _ = pKitty.Close() }()
	drivePicture(t, pKitty, pKitty.Submit(Frame{
		Image: src, Cols: 2, Rows: 1, Mode: PictureKitty, CellWidth: 1, CellHeight: 2,
	}))
	scrKitty := newStyledScreen(4, 3)
	pKitty.Draw(&scrKitty, uv.Rect(1, 1, 2, 1))
	kc := scrKitty.CellAt(1, 1)
	if kc == nil || !strings.HasPrefix(kc.Content, string(kitty.Placeholder)) || kc.Style.Bg != canvasBg || kc.Style.Fg == nil {
		t.Fatalf("kitty cell = %+v, want placeholder preserving canvasBg", kc)
	}

	// 3. PictureTeaImage clears foreground text to space while preserving canvasBg.
	pTea := New(Options{HostGeometry: true, Render: Config{Fit: FitFill}})
	defer func() { _ = pTea.Close() }()
	drivePicture(t, pTea, pTea.Submit(Frame{
		Image: src, Cols: 2, Rows: 1, Mode: PictureTeaImage, CellWidth: 1, CellHeight: 2,
	}))
	scrTea := newStyledScreen(4, 3)
	pTea.Draw(&scrTea, uv.Rect(1, 1, 2, 1))
	tc := scrTea.CellAt(1, 1)
	if tc == nil || tc.Content != " " || tc.Style.Bg != canvasBg || tc.Style.Fg != nil {
		t.Fatalf("tea-image cell = %+v, want blank cell preserving canvasBg", tc)
	}
}

type quitOverlayTestMsg struct{}

type teaOverlayProgramModel struct {
	pic      *Picture
	quitting bool
}

func (m *teaOverlayProgramModel) Init() tea.Cmd {
	img := image.NewRGBA(image.Rect(0, 0, 20, 20))
	for y := range 20 {
		for x := range 20 {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	return tea.Batch(m.pic.Init(), m.pic.SetSize(2, 1), m.pic.SetImageImmutable(img))
}

func (m *teaOverlayProgramModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(quitOverlayTestMsg); ok {
		return m, tea.Sequence(m.pic.Close(), tea.Quit)
	}
	cmd := m.pic.Update(msg)
	if _, ok := msg.(PresentedMsg); ok && m.pic.Mode() == PictureTeaImage && !m.quitting {
		m.quitting = true
		// Allow one renderer frame tick to flush View.Images before Close clears the front.
		waitFlush := tea.Tick(30*time.Millisecond, func(time.Time) tea.Msg { return quitOverlayTestMsg{} })
		return m, tea.Batch(cmd, waitFlush)
	}
	return m, cmd
}

func (m *teaOverlayProgramModel) View() tea.View {
	v := tea.NewView(m.pic.View() + "\n")
	v.Images = m.pic.TeaImages(0, 0)
	return v
}

func TestPictureTeaImageRendersSixelAndITerm2InBubbleTeaProgram(t *testing.T) {
	for _, tc := range []struct {
		name     string
		protocol tea.ImageProtocol
		wantSeq  string
	}{
		{"sixel", tea.ImageProtocolSixel, "\x1bP0;1q"},
		{"iterm2", tea.ImageProtocolITerm2, "\x1b]1337;File="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess := NewTerminalSession(TerminalOptions{
				Kitty:        KittyCapabilityUnsupported,
				SharedMemory: KittyCapabilityUnsupported,
			})
			defer sess.Close()
			pic := New(Options{
				Session:   sess,
				AutoMode:  true,
				TeaImages: true,
				Render:    Config{Fit: FitFill},
			})
			var out bytes.Buffer
			prog := tea.NewProgram(
				&teaOverlayProgramModel{pic: pic},
				tea.WithInput(nil),
				tea.WithOutput(&out),
				tea.WithWindowSize(20, 6),
				tea.WithColorProfile(colorprofile.TrueColor),
				tea.WithImageProtocol(tc.protocol),
			)
			if _, err := prog.Run(); err != nil {
				t.Fatalf("Program.Run: %v", err)
			}
			if !strings.Contains(out.String(), tc.wantSeq) {
				t.Fatalf("expected %s sequence %q in Bubble Tea output, got %q", tc.name, tc.wantSeq, out.String())
			}
		})
	}
}

func requestsImageSupport(cmd tea.Cmd) bool {
	want := reflect.TypeOf(tea.RequestImageSupport())
	for _, msg := range probeMessages(cmd) {
		if reflect.TypeOf(msg) == want {
			return true
		}
	}
	return false
}

func TestTerminalSessionInitRequestsImageSupport(t *testing.T) {
	t.Setenv("NT_KITTY", "")
	opts := TerminalOptions{Kitty: KittyCapabilityUnsupported, SharedMemory: KittyCapabilityUnsupported}

	s := NewTerminalSession(opts)
	defer s.Close()
	if !requestsImageSupport(s.Init()) {
		t.Fatal("Init must request image support")
	}
	if requestsImageSupport(s.Init()) {
		t.Fatal("a duplicate Init must not request image support again")
	}

	opts.ImageProtocol = tea.ImageProtocolSixel
	known := NewTerminalSession(opts)
	defer known.Close()
	if requestsImageSupport(known.Init()) {
		t.Fatal("a session with a host-supplied protocol must not request image support")
	}
}

func TestTerminalStatePreferredMode(t *testing.T) {
	for _, tc := range []struct {
		name      string
		state     TerminalState
		teaImages bool
		want      PictureMode
	}{
		{"kitty wins over sixel", TerminalState{Kitty: KittyCapabilitySupported, ImageProtocol: tea.ImageProtocolSixel}, true, PictureKitty},
		{"kitty without overlays", TerminalState{Kitty: KittyCapabilitySupported}, false, PictureKitty},
		{"sixel with overlays", TerminalState{Kitty: KittyCapabilityUnsupported, ImageProtocol: tea.ImageProtocolSixel}, true, PictureTeaImage},
		{"iterm2 with overlays", TerminalState{ImageProtocol: tea.ImageProtocolITerm2}, true, PictureTeaImage},
		{"sixel without overlays", TerminalState{ImageProtocol: tea.ImageProtocolSixel}, false, PictureGlyph},
		{"kitty protocol but kitty disabled", TerminalState{Kitty: KittyCapabilityUnsupported, ImageProtocol: tea.ImageProtocolKitty}, true, PictureGlyph},
		{"half blocks", TerminalState{ImageProtocol: tea.ImageProtocolHalfBlocks}, true, PictureGlyph},
		{"unknown", TerminalState{}, true, PictureGlyph},
	} {
		if got := tc.state.PreferredMode(tc.teaImages); got != tc.want {
			t.Errorf("%s: PreferredMode(%v) = %v, want %v", tc.name, tc.teaImages, got, tc.want)
		}
	}

	// AutoMode pictures resolve through the same function.
	s := NewTerminalSession(TerminalOptions{Kitty: KittyCapabilityUnsupported, SharedMemory: KittyCapabilityUnsupported, ImageProtocol: tea.ImageProtocolSixel})
	defer s.Close()
	p := New(Options{Session: s, AutoMode: true, TeaImages: true})
	defer func() { _ = p.Close() }()
	if got, want := p.Mode(), s.Snapshot().PreferredMode(true); got != want {
		t.Fatalf("AutoMode picture mode = %v, PreferredMode = %v", got, want)
	}
}
