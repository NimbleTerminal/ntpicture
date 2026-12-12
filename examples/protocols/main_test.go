package main

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"
	picture "nimbleterminal.dev/ntpicture"
)

func driveModel(t *testing.T, m *model, cmd tea.Cmd) {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && steps < 512; {
		next := queue[0]
		queue = queue[1:]
		if next == nil {
			continue
		}
		steps++
		msg := next()
		if msg == nil {
			continue
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append([]tea.Cmd(batch), queue...)
			continue
		}
		// Stop before executing tea.QuitMsg sequences, and skip open-ended
		// session/animation timer waits once synchronous preparation commits.
		rv := reflect.ValueOf(msg)
		if _, isQuit := msg.(tea.QuitMsg); isQuit {
			continue
		}
		if rv.IsValid() && rv.Kind() == reflect.Slice && rv.Type().Elem() == reflect.TypeFor[tea.Cmd]() {
			for i := range rv.Len() {
				queue = append(queue, rv.Index(i).Interface().(tea.Cmd))
			}
			continue
		}
		_, follow := m.Update(msg)
		if follow != nil && !m.state.animated {
			queue = append(queue, follow)
		} else if follow != nil && m.state.paused {
			queue = append(queue, follow)
		}
	}
}

func TestParseCLI(t *testing.T) {
	cases := []struct {
		args []string
		want backendID
	}{
		{nil, backendAuto},
		{[]string{"-protocol", "nt-kitty"}, backendNTKitty},
		{[]string{"-protocol", "tea-kitty"}, backendTeaKitty},
		{[]string{"-protocol", "iterm2"}, backendTeaITerm2},
		{[]string{"-protocol", "sixel"}, backendTeaSixel},
		{[]string{"-protocol", "glyph"}, backendNTGlyph},
		{[]string{"-protocol", "tea-halfblocks"}, backendTeaHalfBlocks},
	}
	for _, tc := range cases {
		got, err := parseCLI(tc.args)
		if err != nil || got.backend != tc.want {
			t.Fatalf("parseCLI(%v) = (%+v, %v), want backend %v", tc.args, got, err, tc.want)
		}
	}
	if _, err := parseCLI([]string{"-protocol", "bogus"}); err == nil {
		t.Fatal("expected error for unknown protocol")
	}
}

func TestProtocolOptions(t *testing.T) {
	for _, args := range [][]string{
		{"--protocol", "sixel", "--layers"},
		{"--layers", "--protocol=sixel"},
		{"--", "-protocol", "sixel", "-layers"},
	} {
		got, err := parseCLI(args)
		if err != nil || got.backend != backendTeaSixel || !got.animated {
			t.Fatalf("parseCLI(%v) = (%+v, %v), want animated Sixel", args, got, err)
		}
	}
}

func TestWASMProtocolGatingAndCycle(t *testing.T) {
	state, err := newAppState(false, cliOptions{backend: backendTeaSixel})
	if err != nil {
		t.Fatal(err)
	}
	if state.backend != backendAuto || state.note == "" {
		t.Fatalf("expected WASM Sixel CLI request to fall back to Auto with note, got %+v", state)
	}
	state.paused = true

	m, err := newModel(state, tea.ImageProtocolAuto)
	if err != nil {
		t.Fatal(err)
	}
	defer m.closeAll()

	driveModel(t, m, m.Init())
	_, cmd := m.Update(tea.WindowSizeMsg{Width: 80, Height: 26})
	driveModel(t, m, cmd)

	// Sixel and iTerm2 keys must be gated in WASM without setting restartTo.
	if cmd := m.selectBackend(backendTeaSixel); cmd != nil || state.restartTo != nil {
		t.Fatalf("WASM Sixel switch should be gated in-place, got cmd=%v restartTo=%v", cmd != nil, state.restartTo)
	}
	if cmd := m.selectBackend(backendTeaITerm2); cmd != nil || state.restartTo != nil {
		t.Fatalf("WASM iTerm2 switch should be gated in-place, got cmd=%v restartTo=%v", cmd != nil, state.restartTo)
	}

	wantOrder := []backendID{backendNTKitty, backendTeaKitty, backendNTGlyph, backendAuto}
	for _, want := range wantOrder {
		cmd := m.cycleBackend()
		driveModel(t, m, cmd)
		if state.backend != want || state.restartTo != nil {
			t.Fatalf("after cycle: backend=%v restartTo=%v, want %v nil", state.backend, state.restartTo, want)
		}
	}
}

func TestNativeOccludersLayersAndProtocolTransitions(t *testing.T) {
	state, err := newAppState(true, cliOptions{backend: backendAuto})
	if err != nil {
		t.Fatal(err)
	}
	state.paused = true

	m, err := newModel(state, tea.ImageProtocolAuto)
	if err != nil {
		t.Fatal(err)
	}
	defer m.closeAll()

	driveModel(t, m, m.Init())
	_, cmd := m.Update(tea.WindowSizeMsg{Width: 84, Height: 28})
	driveModel(t, m, cmd)
	_, cmd = m.Update(tea.ImageSupportMsg{
		Protocol:   tea.ImageProtocolSixel,
		CellWidth:  10,
		CellHeight: 20,
	})
	driveModel(t, m, cmd)
	_, cmd = m.Update(picture.KittyCapabilityMsg{Capability: picture.KittyCapabilityUnsupported})
	driveModel(t, m, cmd)

	if dm, ok := m.activeDisplayedMode(); !ok || dm != picture.PictureTeaImage {
		t.Fatalf("DisplayedMode under Auto+Sixel = (%v, %v), want (PictureTeaImage, true)", dm, ok)
	}

	// Centered modal occluder cuts the still image into 4 disjoint slices, and
	// View.Content preserves header, stage backdrop, modal card, and footer rows.
	vModal := m.View()
	if len(vModal.Images) != 4 {
		t.Fatalf("len(View.Images) with centered modal = %d, want 4", len(vModal.Images))
	}
	if !strings.Contains(vModal.Content, "Rendering Protocols") ||
		!strings.Contains(vModal.Content, "Z-Occluder Inspector") ||
		!strings.Contains(vModal.Content, "Quit") {
		t.Fatalf("View.Content missing header, modal card, or footer:\n%s", vModal.Content)
	}
	scr := uv.NewScreenBuffer(84, 28)
	uv.NewStyledString(vModal.Content).Draw(&scr, scr.Bounds())
	if scr.CellAt(0, 5) == nil || scr.CellAt(0, 5).Style.Bg == nil {
		t.Fatal("stage backdrop cell Style.Bg was wiped from View.Content")
	}

	// Hiding the occluder collapses View.Images back to 1 unclipped descriptor.
	state.showModal = false
	vPlain := m.View()
	if len(vPlain.Images) != 1 {
		t.Fatalf("len(View.Images) without modal = %d, want 1", len(vPlain.Images))
	}
	state.showModal = true

	// Switching to animated playback.Layers produces disjoint base + region + modal slices.
	state.animated = true
	vLayers := m.View()
	if len(vLayers.Images) < 5 {
		t.Fatalf("expected base cutouts + 2 animated regions with modal, got %d slices", len(vLayers.Images))
	}

	// Switching in-place to ntpicture Kitty (1) and ntpicture Half-blocks (5) needs no restart.
	driveModel(t, m, m.selectBackend(backendNTKitty))
	if state.restartTo != nil {
		t.Fatal("ntpicture Kitty should switch in-place without restarting tea.Program")
	}
	if dm, ok := m.activeDisplayedMode(); !ok || dm != picture.PictureKitty {
		t.Fatalf("DisplayedMode after 1 = (%v, %v), want (PictureKitty, true)", dm, ok)
	}
	if len(m.View().Images) != 0 {
		t.Fatal("ntpicture Kitty renders in the cell plane and must leave View.Images empty")
	}
	vKitty := m.View()
	if !strings.ContainsRune(vKitty.Content, kitty.Placeholder) {
		t.Fatal("Kitty View.Content missing Kitty Unicode placeholders (wiped by UI layer composition)")
	}

	driveModel(t, m, m.selectBackend(backendNTGlyph))
	if dm, ok := m.activeDisplayedMode(); !ok || dm != picture.PictureGlyph {
		t.Fatalf("DisplayedMode after 5 = (%v, %v), want (PictureGlyph, true)", dm, ok)
	}
	vGlyph := m.View()
	if !strings.ContainsAny(vGlyph.Content, "▀▄") {
		t.Fatal("Glyph View.Content missing half-block cells (wiped by UI layer composition)")
	}

	// Selecting View.Images iTerm2 (3) when the running program detected Sixel
	// schedules a native tea.Program hot-restart with tea.WithImageProtocol(ITerm2).
	_ = m.selectBackend(backendTeaITerm2)
	if state.restartTo == nil || *state.restartTo != backendTeaITerm2 {
		t.Fatalf("expected restartTo=backendTeaITerm2, got %v", state.restartTo)
	}
}
