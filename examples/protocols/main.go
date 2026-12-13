// Interactive showcase comparing Bubble Tea v2.3+ and ntpicture rendering paths:
//   - 0: Auto (ntpicture Kitty -> Bubble Tea View.Images iTerm2/Sixel -> Half-blocks)
//   - 1: ntpicture Kitty (cell-plane Draw + POSIX/browser shared memory or APC)
//   - 2: Bubble Tea View.Images (Kitty)
//   - 3: Bubble Tea View.Images (iTerm2, native terminals)
//   - 4: Bubble Tea View.Images (Sixel, native terminals)
//   - 5: Half-blocks (ntpicture Draw; press 5 again natively for View.Images Half-blocks)
//
// Toggle an animated playback.Layers composite (l), a movable higher-Z modal
// occluder card (o, m / arrows) clipped via SubtractRects, and a styled cell
// backdrop (b) showing through transparent pixels.
package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"runtime"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/spf13/pflag"
	picture "nimbleterminal.dev/ntpicture"
	"nimbleterminal.dev/ntpicture/animation"
	"nimbleterminal.dev/ntpicture/examples/internal/demoflags"
	"nimbleterminal.dev/ntpicture/examples/internal/demohelp"
	"nimbleterminal.dev/ntpicture/playback"
)

const (
	headerRows = 2
	footerRows = 1
)

type backendID int

const (
	backendAuto backendID = iota
	backendNTKitty
	backendTeaKitty
	backendTeaITerm2
	backendTeaSixel
	backendNTGlyph
	backendTeaHalfBlocks
)

func (b backendID) label() string {
	switch b {
	case backendAuto:
		return "0: Auto"
	case backendNTKitty:
		return "1: ntpicture Kitty"
	case backendTeaKitty:
		return "2: View.Images Kitty"
	case backendTeaITerm2:
		return "3: View.Images iTerm2"
	case backendTeaSixel:
		return "4: View.Images Sixel"
	case backendNTGlyph:
		return "5: ntpicture Half-blocks"
	case backendTeaHalfBlocks:
		return "5b: View.Images Half-blocks"
	default:
		return "Unknown"
	}
}

func (b backendID) usesViewImages() bool {
	return b == backendTeaKitty || b == backendTeaITerm2 || b == backendTeaSixel || b == backendTeaHalfBlocks
}

func (b backendID) requiredTeaProtocol(native bool) tea.ImageProtocol {
	switch b {
	case backendTeaKitty:
		if !native {
			// ntwebterm answers Kitty under ImageProtocolAuto without restarting WASM.
			return tea.ImageProtocolAuto
		}
		return tea.ImageProtocolKitty
	case backendTeaITerm2:
		return tea.ImageProtocolITerm2
	case backendTeaSixel:
		return tea.ImageProtocolSixel
	case backendTeaHalfBlocks:
		return tea.ImageProtocolHalfBlocks
	default:
		return tea.ImageProtocolAuto
	}
}

func parseBackendFlag(raw string) (backendID, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto", "0":
		return backendAuto, nil
	case "nt-kitty", "kitty", "1":
		return backendNTKitty, nil
	case "tea-kitty", "2":
		return backendTeaKitty, nil
	case "iterm2", "tea-iterm2", "3":
		return backendTeaITerm2, nil
	case "sixel", "tea-sixel", "4":
		return backendTeaSixel, nil
	case "glyph", "halfblocks", "nt-glyph", "5":
		return backendNTGlyph, nil
	case "tea-halfblocks", "tea-glyph", "6":
		return backendTeaHalfBlocks, nil
	default:
		return backendAuto, fmt.Errorf("unknown protocol %q (want auto, nt-kitty, tea-kitty, iterm2, sixel, glyph, or tea-halfblocks)", raw)
	}
}

type cliOptions struct {
	backend  backendID
	animated bool
	noModal  bool
}

func parseCLI(args []string) (cliOptions, error) {
	fs := pflag.NewFlagSet("protocols", pflag.ContinueOnError)
	proto := fs.String("protocol", "auto", "initial renderer: auto, nt-kitty, tea-kitty, iterm2, sixel, glyph, or tea-halfblocks")
	layers := fs.Bool("layers", false, "start with animated playback.Layers composite")
	noModal := fs.Bool("no-occluder", false, "start with floating modal occluder hidden")
	// Older go run examples included a leading separator.
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if err := demoflags.Parse(fs, args); err != nil {
		return cliOptions{}, err
	}
	b, err := parseBackendFlag(*proto)
	if err != nil {
		return cliOptions{}, err
	}
	return cliOptions{backend: b, animated: *layers, noModal: *noModal}, nil
}

// appState persists across native tea.Program restarts when hot-switching
// Bubble Tea's startup tea.WithImageProtocol option.
type appState struct {
	native       bool
	backend      backendID
	animated     bool
	paused       bool
	showModal    bool
	modalPreset  int
	modalDX      int
	modalDY      int
	showBackdrop bool
	width        int
	height       int
	cellW        int
	cellH        int
	nativeKitty  picture.KittyCapability
	teaDetected  tea.ImageProtocol
	note         string

	still     *image.RGBA
	comp      *animation.Composite
	positions animation.Positions
	restartTo *backendID
}

func newAppState(native bool, cli cliOptions) (*appState, error) {
	still := buildShowcaseStill(480, 270)
	comp, err := buildShowcaseComposite(still)
	if err != nil {
		return nil, err
	}
	backend := cli.backend
	note := ""
	if !native && (backend == backendTeaITerm2 || backend == backendTeaSixel) {
		backend = backendAuto
		note = "Sixel & iTerm2 require a native terminal; using Auto in browser"
	}
	return &appState{
		native:       native,
		backend:      backend,
		animated:     cli.animated,
		showModal:    !cli.noModal,
		showBackdrop: true,
		still:        still,
		comp:         comp,
		positions:    comp.Positions(),
		note:         note,
	}, nil
}

type model struct {
	state           *appState
	programTeaProto tea.ImageProtocol
	session         *picture.TerminalSession
	pic             *picture.Picture
	layers          *playback.Layers
	imgCols         int
	imgRows         int
	keeping         bool
	finalView       tea.View
}

func newModel(state *appState, programTeaProto tea.ImageProtocol) (*model, error) {
	termOpts := picture.TerminalOptions{
		CellPixelWidth:  state.cellW,
		CellPixelHeight: state.cellH,
	}
	if state.nativeKitty == picture.KittyCapabilitySupported {
		termOpts.Kitty = picture.KittyCapabilitySupported
	}
	session := picture.NewTerminalSession(termOpts)

	comp := state.comp
	if len(state.positions.Keys()) > 0 {
		if carried, err := comp.WithPositions(context.Background(), state.positions); err == nil {
			comp = carried
		}
	}

	pic := picture.New(picture.Options{
		Session:   session,
		AutoMode:  true,
		TeaImages: true,
		Render: picture.Config{
			Fit:         picture.FitContain,
			KittyMedium: picture.KittyMediumSharedMemory,
		},
	})
	layers := playback.NewLayers(comp, playback.Options{
		Picture: picture.Options{
			Session:   session,
			AutoMode:  true,
			TeaImages: true,
			Render: picture.Config{
				Fit:         picture.FitContain,
				KittyMedium: picture.KittyMediumSharedMemory,
			},
		},
	})

	m := &model{
		state:           state,
		programTeaProto: programTeaProto,
		session:         session,
		pic:             pic,
		layers:          layers,
	}
	if state.paused {
		_ = m.layers.Pause(true)
	}
	return m, nil
}

func (m *model) closeAll() {
	_ = m.pic.Close()
	_ = m.layers.Close()
	m.session.Close()
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.pic.Init(),
		m.layers.Init(),
		m.pic.SetImageImmutable(m.state.still),
		tea.RequestImageSupport,
	}
	if m.state.width > 0 && m.state.height > 0 {
		cmds = append(cmds, m.applyWindowSize(m.state.width, m.state.height))
	} else {
		cmds = append(cmds, m.resizeComponents(56, 18))
	}
	cmds = append(cmds, m.applyBackendMode())
	if !m.state.animated {
		cmds = append(cmds, m.layers.Pause(true))
	} else if m.state.paused {
		cmds = append(cmds, m.layers.Pause(true))
	}
	return tea.Batch(cmds...)
}

func (m *model) applyBackendMode() tea.Cmd {
	var cmds []tea.Cmd
	switch m.state.backend {
	case backendAuto:
		if m.state.nativeKitty == picture.KittyCapabilityUnsupported {
			cmds = append(cmds, m.session.SetKittyCapability(picture.KittyCapabilityUnsupported))
		}
		cmds = append(cmds, m.pic.SetMode(picture.PictureAuto), m.layers.SetMode(picture.PictureAuto))
	case backendNTKitty:
		// Explicit ntpicture Kitty selection forces Kitty capability on the session
		// (just as tea.WithImageProtocol forces Bubble Tea's protocol).
		cmds = append(cmds,
			m.pic.SetKittyCapability(picture.KittyCapabilitySupported),
			m.layers.SetKittyCapability(picture.KittyCapabilitySupported),
			m.pic.SetMode(picture.PictureKitty),
			m.layers.SetMode(picture.PictureKitty),
		)
	case backendTeaKitty, backendTeaITerm2, backendTeaSixel, backendTeaHalfBlocks:
		cmds = append(cmds,
			m.pic.SetMode(picture.PictureTeaImage),
			m.layers.SetMode(picture.PictureTeaImage),
		)
	case backendNTGlyph:
		cmds = append(cmds,
			m.pic.SetMode(picture.PictureGlyph),
			m.layers.SetMode(picture.PictureGlyph),
		)
	}
	return tea.Batch(cmds...)
}

func (m *model) canSwitchInPlace(target backendID) bool {
	if !m.state.native {
		return true
	}
	if !target.usesViewImages() {
		if target == backendAuto {
			return m.programTeaProto == tea.ImageProtocolAuto
		}
		return true
	}
	want := target.requiredTeaProtocol(true)
	effective := m.programTeaProto
	if effective == tea.ImageProtocolAuto {
		effective = m.state.teaDetected
	}
	return effective == want
}

func (m *model) selectBackend(target backendID) tea.Cmd {
	if !m.state.native && (target == backendTeaITerm2 || target == backendTeaSixel) {
		m.state.note = "Sixel & iTerm2 require a native terminal (WezTerm, iTerm2, foot, tmux)"
		return nil
	}
	if !m.state.native && target == backendTeaHalfBlocks {
		target = backendNTGlyph
	}
	m.state.note = ""
	if target == m.state.backend {
		return nil
	}
	if m.canSwitchInPlace(target) {
		m.state.backend = target
		return m.applyBackendMode()
	}
	m.state.positions = m.layers.Positions()
	next := target
	m.state.restartTo = &next
	return tea.Sequence(tea.Batch(m.pic.Close(), m.layers.Close()), tea.Quit)
}

func (m *model) cycleBackend() tea.Cmd {
	order := []backendID{
		backendAuto,
		backendNTKitty,
		backendTeaKitty,
		backendTeaITerm2,
		backendTeaSixel,
		backendNTGlyph,
		backendTeaHalfBlocks,
	}
	if !m.state.native {
		order = []backendID{
			backendAuto,
			backendNTKitty,
			backendTeaKitty,
			backendNTGlyph,
		}
	}
	idx := 0
	for i, b := range order {
		if b == m.state.backend {
			idx = (i + 1) % len(order)
			break
		}
	}
	return m.selectBackend(order[idx])
}

func (m *model) stageArea() uv.Rectangle {
	w := max(0, m.state.width)
	h := max(0, m.state.height-headerRows-footerRows)
	return uv.Rect(0, headerRows, w, h)
}

func (m *model) imageArea() uv.Rectangle {
	stage := m.stageArea()
	if stage.Empty() || m.imgCols <= 0 || m.imgRows <= 0 {
		return uv.Rectangle{}
	}
	x := stage.Min.X + max(0, (stage.Dx()-m.imgCols)/2)
	y := stage.Min.Y + max(0, (stage.Dy()-m.imgRows)/2)
	return uv.Rect(x, y, min(m.imgCols, stage.Dx()), min(m.imgRows, stage.Dy()))
}

func (m *model) resizeComponents(stageW, stageH int) tea.Cmd {
	cols := max(1, stageW)
	rows := max(1, stageH)
	if stageW >= 16 {
		cols = stageW - 4
	}
	if stageH >= 6 {
		rows = stageH - 2
	}
	if cols == m.imgCols && rows == m.imgRows {
		return nil
	}
	m.imgCols, m.imgRows = cols, rows
	return tea.Batch(m.pic.SetSize(cols, rows), m.layers.SetSize(cols, rows))
}

func (m *model) applyWindowSize(w, h int) tea.Cmd {
	m.state.width, m.state.height = w, h
	stage := m.stageArea()
	if stage.Empty() {
		return nil
	}
	return m.resizeComponents(stage.Dx(), stage.Dy())
}

func (m *model) HelpKeys() demohelp.Keys {
	return demohelp.Protocols(m.state.native, m.state.animated, m.state.paused, m.state.showModal)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Capture natural terminal discovery before any forced override.
	switch ev := msg.(type) {
	case tea.ImageSupportMsg:
		if ev.CellWidth > 0 && ev.CellHeight > 0 {
			m.state.cellW, m.state.cellH = ev.CellWidth, ev.CellHeight
		}
		if m.programTeaProto == tea.ImageProtocolAuto {
			m.state.teaDetected = ev.Protocol
		}
	case picture.KittyCapabilityMsg:
		if m.state.nativeKitty == picture.KittyCapabilityUnknown && m.state.backend != backendNTKitty {
			m.state.nativeKitty = ev.Capability
		}
	case tea.WindowSizeMsg:
		cmd := tea.Batch(
			m.pic.Update(ev),
			m.layers.Update(ev),
			m.applyWindowSize(ev.Width, ev.Height),
		)
		return m, cmd
	case tea.KeyPressMsg:
		keys := m.HelpKeys()
		switch {
		case key.Matches(ev, keys.Quit):
			return m, tea.Sequence(tea.Batch(m.pic.Close(), m.layers.Close()), tea.Quit)
		case key.Matches(ev, keys.Keep):
			var keepCmd tea.Cmd
			if m.state.animated {
				keepCmd = tea.Batch(m.layers.KeepOnMainScreen(), m.pic.Close())
			} else {
				keepCmd = tea.Batch(m.pic.KeepOnMainScreen(), m.layers.Close())
			}
			m.finalView = m.composeView(false)
			m.keeping = true
			return m, tea.Sequence(keepCmd, tea.Quit)
		case key.Matches(ev, keys.NextBackend):
			return m, m.cycleBackend()
		case key.Matches(ev, keys.AutoBackend) || ev.String() == "0":
			return m, m.selectBackend(backendAuto)
		case key.Matches(ev, keys.Backend1):
			return m, m.selectBackend(backendNTKitty)
		case key.Matches(ev, keys.Backend2):
			return m, m.selectBackend(backendTeaKitty)
		case key.Matches(ev, keys.Backend3):
			return m, m.selectBackend(backendTeaITerm2)
		case key.Matches(ev, keys.Backend4):
			return m, m.selectBackend(backendTeaSixel)
		case key.Matches(ev, keys.Backend5):
			target := backendNTGlyph
			if m.state.native && m.state.backend == backendNTGlyph {
				target = backendTeaHalfBlocks
			}
			return m, m.selectBackend(target)
		case ev.String() == "6":
			return m, m.selectBackend(backendTeaHalfBlocks)
		case key.Matches(ev, keys.Scene):
			m.state.animated = !m.state.animated
			if m.state.animated {
				return m, m.layers.Pause(m.state.paused)
			}
			return m, m.layers.Pause(true)
		case key.Matches(ev, keys.Modal):
			m.state.showModal = !m.state.showModal
			return m, nil
		case key.Matches(ev, keys.MoveModal):
			if m.state.showModal {
				m.state.modalPreset = (m.state.modalPreset + 1) % 5
				m.state.modalDX, m.state.modalDY = 0, 0
			}
			return m, nil
		case key.Matches(ev, keys.Backdrop):
			m.state.showBackdrop = !m.state.showBackdrop
			return m, nil
		case key.Matches(ev, keys.Play):
			if m.state.animated {
				m.state.paused = !m.state.paused
				return m, m.layers.Pause(m.state.paused)
			}
			return m, nil
		case key.Matches(ev, keys.Up):
			if m.state.showModal {
				m.state.modalDY--
			}
			return m, nil
		case key.Matches(ev, keys.Down):
			if m.state.showModal {
				m.state.modalDY++
			}
			return m, nil
		case key.Matches(ev, keys.Left):
			if m.state.showModal {
				m.state.modalDX -= 2
			}
			return m, nil
		case key.Matches(ev, keys.Right):
			if m.state.showModal {
				m.state.modalDX += 2
			}
			return m, nil
		}
	}

	picCmd := m.pic.Update(msg)
	layersCmd := m.layers.Update(msg)
	if m.state.nativeKitty == picture.KittyCapabilityUnknown && m.state.backend != backendNTKitty {
		if k := m.session.Snapshot().Kitty; k != picture.KittyCapabilityUnknown {
			m.state.nativeKitty = k
		}
	}
	return m, tea.Batch(picCmd, layersCmd)
}

func (m *model) View() tea.View {
	if m.keeping {
		return m.finalView
	}
	return m.composeView(true)
}

func (m *model) composeView(altScreen bool) tea.View {
	w, h := m.state.width, m.state.height
	if w <= 0 || h <= 0 {
		v := tea.NewView(m.statusHeader(80) + "\n" + m.HelpKeys().View())
		v.AltScreen = altScreen
		return v
	}

	canvas := lipgloss.NewCanvas(w, h)
	stage := m.stageArea()
	if m.state.showBackdrop && !stage.Empty() {
		paintStageBackdrop(canvas, stage)
	}

	imgArea := m.imageArea()
	if !imgArea.Empty() {
		if m.state.animated {
			m.layers.Draw(canvas, imgArea)
		} else {
			m.pic.Draw(canvas, imgArea)
		}
	}

	var modalBox image.Rectangle
	if m.state.showModal && stage.Dx() >= 28 && stage.Dy() >= 7 {
		modalBox = m.modalBounds(stage)
	}

	var imgs []tea.Image
	if !imgArea.Empty() {
		var occ []image.Rectangle
		if !modalBox.Empty() {
			occ = []image.Rectangle{modalBox}
		}
		if m.state.animated {
			imgs = m.layers.TeaImages(imgArea.Min.X, imgArea.Min.Y, occ...)
		} else {
			imgs = m.pic.TeaImages(imgArea.Min.X, imgArea.Min.Y, occ...)
		}
	}

	if !modalBox.Empty() {
		// Finalize modal text with exact slice count from TeaImages.
		modalCard := m.renderModalCard(modalBox.Dx(), len(imgs))
		uv.NewStyledString(modalCard).Draw(canvas, modalBox)
	}

	header := m.renderHeader(w, len(imgs))
	uv.NewStyledString(header).Draw(canvas, uv.Rect(0, 0, w, min(headerRows, h)))

	if h > headerRows {
		footer := lipgloss.NewStyle().
			Width(w).
			MaxWidth(w).
			Foreground(lipgloss.Color("245")).
			Render(m.HelpKeys().View())
		uv.NewStyledString(footer).Draw(canvas, uv.Rect(0, h-1, w, 1))
	}

	v := tea.NewView(canvas.Render())
	v.AltScreen = altScreen
	v.Images = imgs
	return v
}

func paintStageBackdrop(canvas *lipgloss.Canvas, stage uv.Rectangle) {
	palette := [2]color.RGBA{
		{R: 22, G: 32, B: 54, A: 255},
		{R: 34, G: 50, B: 76, A: 255},
	}
	amber := [2]color.RGBA{
		{R: 54, G: 40, B: 26, A: 255},
		{R: 68, G: 50, B: 32, A: 255},
	}
	dotFg := color.RGBA{R: 86, G: 112, B: 148, A: 255}
	midY := stage.Min.Y + stage.Dy()/2
	for y := stage.Min.Y; y < stage.Max.Y; y++ {
		for x := stage.Min.X; x < stage.Max.X; x++ {
			parity := ((x / 4) + (y / 2)) & 1
			bg := palette[parity]
			if y >= midY && ((x/8)+(y/4))%3 == 0 {
				bg = amber[parity]
			}
			ch := " "
			if x%4 == 1 && y%2 == 0 {
				ch = "·"
			}
			canvas.SetCell(x, y, &uv.Cell{
				Content: ch,
				Width:   1,
				Style:   uv.Style{Fg: dotFg, Bg: bg},
			})
		}
	}
}

func (m *model) modalBounds(stage uv.Rectangle) image.Rectangle {
	targetW := min(38, stage.Dx()-2)
	card := m.renderModalCard(targetW, 0)
	cardW, cardH := lipgloss.Size(card)
	if cardW <= 0 || cardH <= 0 || cardW > stage.Dx() || cardH > stage.Dy() {
		return image.Rectangle{}
	}

	var baseX, baseY int
	switch m.state.modalPreset % 5 {
	case 0: // Center
		baseX = stage.Min.X + (stage.Dx()-cardW)/2
		baseY = stage.Min.Y + (stage.Dy()-cardH)/2
	case 1: // Top-left over image corner
		baseX = stage.Min.X + max(2, stage.Dx()/7)
		baseY = stage.Min.Y + 1
	case 2: // Top-right
		baseX = stage.Max.X - cardW - max(2, stage.Dx()/7)
		baseY = stage.Min.Y + 1
	case 3: // Bottom-right
		baseX = stage.Max.X - cardW - max(2, stage.Dx()/7)
		baseY = stage.Max.Y - cardH - 1
	default: // Bottom-left
		baseX = stage.Min.X + max(2, stage.Dx()/7)
		baseY = stage.Max.Y - cardH - 1
	}

	x := max(stage.Min.X, min(stage.Max.X-cardW, baseX+m.state.modalDX))
	y := max(stage.Min.Y, min(stage.Max.Y-cardH, baseY+m.state.modalDY))
	return image.Rect(x, y, x+cardW, y+cardH)
}

func (m *model) renderModalCard(width, sliceCount int) string {
	innerW := max(18, width-4)
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("81"))
	labelStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("246"))
	valStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("255"))

	dispLabel := m.activePlaneSummary(sliceCount)
	sceneLabel := "Still Picture"
	if m.state.animated {
		if m.state.paused {
			sceneLabel = fmt.Sprintf("Layers (%d, paused)", len(m.layers.Layers()))
		} else {
			sceneLabel = fmt.Sprintf("Layers (%d active)", len(m.layers.Layers()))
		}
	}
	teaProto := m.effectiveTeaProtoLabel()
	rg := m.activeGeometry()

	lines := []string{
		titleStyle.Render("Z-Occluder Inspector"),
		labelStyle.Render("Selected: ") + valStyle.Render(m.state.backend.label()),
		labelStyle.Render("Plane:    ") + valStyle.Render(dispLabel),
		labelStyle.Render("Tea caps: ") + valStyle.Render(teaProto),
		labelStyle.Render("Scene:    ") + valStyle.Render(sceneLabel),
		labelStyle.Render("Raster:   ") + valStyle.Render(fmt.Sprintf("%dx%d px (%dx%d cells)", rg.Pixels.X, rg.Pixels.Y, rg.Cells.X, rg.Cells.Y)),
	}
	// Diagnostics: what detection saw, for comparing terminals and multiplexers.
	st := m.session.Snapshot()
	lines = append(lines,
		labelStyle.Render("Terminal: ")+valStyle.Render(terminalName()),
		labelStyle.Render("Mux:      ")+valStyle.Render(multiplexerName(st.TmuxPassthrough)),
		labelStyle.Render("Kitty:    ")+valStyle.Render(capabilityLabel(st.Kitty)+", shm "+capabilityLabel(st.SharedMemory)),
		labelStyle.Render("Cells:    ")+valStyle.Render(fmt.Sprintf("%dx%d px, window %dx%d", st.CellPixelWidth, st.CellPixelHeight, m.state.width, m.state.height)),
	)
	for i := range lines {
		lines[i] = lipgloss.NewStyle().MaxWidth(innerW).Render(lines[i])
	}

	return lipgloss.NewStyle().
		Width(width).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("75")).
		Background(lipgloss.Color("235")).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
}

func terminalName() string {
	for _, key := range []string{"TERM_PROGRAM", "TERM"} {
		if v := os.Getenv(key); v != "" {
			return v
		}
	}
	return "unknown"
}

func multiplexerName(tmuxPassthrough bool) string {
	switch {
	case os.Getenv("TMUX") != "":
		return "tmux"
	case tmuxPassthrough:
		return "tmux (NT_TMUX)"
	case os.Getenv("STY") != "":
		return "screen"
	}
	return "none"
}

func capabilityLabel(c picture.KittyCapability) string {
	switch c {
	case picture.KittyCapabilitySupported:
		return "supported"
	case picture.KittyCapabilityUnsupported:
		return "unsupported"
	}
	return "unknown"
}

func (m *model) activeGeometry() picture.RasterGeometry {
	if m.state.animated {
		return m.layers.RasterGeometry()
	}
	return m.pic.RasterGeometry()
}

func (m *model) activeDisplayedMode() (picture.PictureMode, bool) {
	if m.state.animated {
		return m.layers.DisplayedMode()
	}
	return m.pic.DisplayedMode()
}

func (m *model) activePicStatus() picture.Status {
	if m.state.animated {
		return m.layers.Status().Picture
	}
	return m.pic.Status()
}

func (m *model) effectiveTeaProtoLabel() string {
	if m.programTeaProto != tea.ImageProtocolAuto {
		return fmt.Sprintf("%s (forced)", m.programTeaProto)
	}
	if m.state.teaDetected != tea.ImageProtocolAuto {
		return fmt.Sprintf("%s (detected)", m.state.teaDetected)
	}
	return "probing…"
}

func (m *model) activePlaneSummary(sliceCount int) string {
	dm, ok := m.activeDisplayedMode()
	if !ok {
		return "preparing…"
	}
	switch dm {
	case picture.PictureKitty:
		st := m.activePicStatus()
		med := "direct"
		if st.Medium == picture.KittyMediumSharedMemory {
			med = "shm"
		}
		return fmt.Sprintf("Kitty Draw (%s/%s)", st.Format, med)
	case picture.PictureTeaImage:
		return fmt.Sprintf("View.Images (%d slices)", sliceCount)
	default:
		return "Half-block Draw"
	}
}

func (m *model) statusHeader(width int) string {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("81")).Render("Rendering Protocols")
	pill := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("232")).
		Background(lipgloss.Color("117")).
		Padding(0, 1).
		Render(m.state.backend.label())
	line1 := title + "  " + pill
	if m.state.note != "" {
		warn := lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Render("  " + m.state.note)
		line1 += warn
	}
	return lipgloss.NewStyle().MaxWidth(max(1, width)).Render(line1)
}

func (m *model) renderHeader(width, sliceCount int) string {
	line1 := m.statusHeader(width)
	cw, ch := m.pic.CellPixelSize()
	backdrop := "on"
	if !m.state.showBackdrop {
		backdrop = "off"
	}
	occluder := "on"
	if !m.state.showModal {
		occluder = "off"
	}
	detail := fmt.Sprintf("%s · Bubble Tea: %s · cell %dx%d px · backdrop %s · occluder %s",
		m.activePlaneSummary(sliceCount), m.effectiveTeaProtoLabel(), cw, ch, backdrop, occluder)
	line2 := lipgloss.NewStyle().
		Foreground(lipgloss.Color("244")).
		MaxWidth(max(1, width)).
		Render(detail)
	return lipgloss.NewStyle().Width(width).Render(line1 + "\n" + line2)
}

func runApp(args []string) error {
	cli, err := parseCLI(args)
	if err != nil {
		return err
	}
	native := runtime.GOOS != "js"
	state, err := newAppState(native, cli)
	if err != nil {
		return err
	}

	for {
		state.restartTo = nil
		programProto := state.backend.requiredTeaProtocol(native)
		m, err := newModel(state, programProto)
		if err != nil {
			return err
		}

		var opts []tea.ProgramOption
		if programProto != tea.ImageProtocolAuto {
			opts = append(opts, tea.WithImageProtocol(programProto))
		}
		if native && state.width > 0 && state.height > 0 {
			opts = append(opts, tea.WithWindowSize(state.width, state.height))
		}

		runErr := demohelp.RunWithOptions(m, "Rendering protocols", opts...)
		m.closeAll()
		if runErr != nil {
			return runErr
		}
		if !native || state.restartTo == nil {
			return nil
		}
		state.backend = *state.restartTo
	}
}

func main() {
	if err := runApp(os.Args[1:]); err != nil && !errors.Is(err, pflag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "protocols:", err)
		os.Exit(1)
	}
}
