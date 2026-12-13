package ntpicture

import (
	"image"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"nimbleterminal.dev/ntpicture/internal/kittyshm"
)

// TerminalOptions configures an independent terminal connection. Unknown Kitty
// uses environment hints and a query; Supported/Unsupported bypass that query.
// SharedMemory is independently probed unless explicitly overridden. Creation
// failures still fall back to direct transport even when support is forced.
// Zero cell dimensions default to 8x16. Nil TmuxPassthrough reads the environment.
// Background, fit, encoding, and selection of glyph/Kitty remain picture policy.
type TerminalOptions struct {
	Kitty, SharedMemory KittyCapability
	// ImageProtocol sets the Bubble Tea image protocol when already known by
	// the host. ImageProtocolAuto leaves it to discovery: Init sends
	// tea.RequestImageSupport and the answer arrives as tea.ImageSupportMsg.
	ImageProtocol tea.ImageProtocol
	// VirtualPlacement overrides U=1 feature detection for Unicode placeholders.
	VirtualPlacement KittyCapability
	// FrameEdits, FrameAppend and FrameSelect override separate Kitty feature
	// queries. Unknown keeps frame operations disabled until positively detected.
	FrameEdits, FrameAppend, FrameSelect KittyCapability
	CellPixelWidth, CellPixelHeight      int
	TmuxPassthrough                      *bool
}

// TerminalState is a value snapshot, never mutable shared configuration.
// SharedMemory describes terminal support, not guaranteed local allocation.
type TerminalState struct {
	Kitty, SharedMemory                  KittyCapability
	ImageProtocol                        tea.ImageProtocol
	VirtualPlacement                     KittyCapability
	FrameEdits, FrameAppend, FrameSelect KittyCapability
	CellPixelWidth, CellPixelHeight      int
	TmuxPassthrough                      bool
	EnvSignalled                         bool
}

// PreferredMode resolves the snapshot into the mode Options.AutoMode selects:
// PictureKitty when Kitty graphics are supported; otherwise PictureTeaImage
// when teaImages is true (the host composes TeaImages(...) into
// tea.View.Images) and Bubble Tea reported Sixel or iTerm2; otherwise
// PictureGlyph. Hosts that apply geometry themselves (Options.HostGeometry)
// pass the result to SetMode or Frame.Mode.
func (s TerminalState) PreferredMode(teaImages bool) PictureMode {
	if s.Kitty == KittyCapabilitySupported {
		return PictureKitty
	}
	if teaImages && (s.ImageProtocol == tea.ImageProtocolSixel || s.ImageProtocol == tea.ImageProtocolITerm2) {
		return PictureTeaImage
	}
	return PictureGlyph
}

// TerminalSessionMsg announces a discovery or geometry change. Match Session
// before handling it. State is the snapshot at emission; Snapshot returns the
// current state if a newer event has already arrived. Duplicate Init calls on
// an explicit session do not emit duplicate probes or startup notifications.
type TerminalSessionMsg struct {
	Session *TerminalSession
	State   TerminalState
}

type terminalSessionTick struct{ session *TerminalSession }
type terminalFeatureTick struct{ session *TerminalSession }

// TerminalSession owns discovery for one terminal connection. Share its pointer
// among pictures in one Bubble Tea program. Methods belong to that program's
// event loop; do not copy it. Forward messages to its pictures and execute all
// returned commands (or call Update directly when there are no pictures).
// Raw cell-size events belong to the connection: do not broadcast one terminal's
// input to sessions for other terminals. Probe replies and timeouts are scoped.
// Close releases probe resources; pictures retain their own placement cleanup.
type TerminalSession struct {
	mu                        sync.Mutex // guards defaultTerminalSession fields across goroutines; explicit sessions belong to one event loop
	state                     TerminalState
	started                   bool
	closed                    atomic.Bool
	kittyForced, sharedForced bool
	protocolForced            bool
	cellReported              bool
	winCols, winRows          int
	pxWidth, pxHeight         int
	probeID                   int
	featureSent               bool
	virtualForced             bool
	frameForced               [frameFeatureCount]bool
	probe                     *kittyshm.Object
	legacy                    bool
}

// The default session preserves the legacy package helpers and Model state.
// Explicit sessions never consult or modify that state.
var defaultTerminalSession = &TerminalSession{legacy: true}
var terminalProbeIDs atomic.Uint32

func defaultSession() *TerminalSession {
	ensureLegacyEnv()
	return defaultTerminalSession
}

func validTeaImageProtocol(p tea.ImageProtocol) bool {
	switch p {
	case tea.ImageProtocolAuto, tea.ImageProtocolHalfBlocks, tea.ImageProtocolKitty, tea.ImageProtocolSixel, tea.ImageProtocolITerm2:
		return true
	}
	return false
}

func (s *TerminalSession) resetGeometryCache() {
	if s.legacy {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	s.protocolForced = false
	s.cellReported = false
	s.winCols, s.winRows = 0, 0
	s.pxWidth, s.pxHeight = 0, 0
}

func (s *TerminalSession) setCellSize(w, h int) {
	if s.legacy {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	s.state.CellPixelWidth, s.state.CellPixelHeight = w, h
}

func (s *TerminalSession) recordCellSizeReport(w, h int) {
	if s.legacy {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	s.cellReported = true
	s.state.CellPixelWidth, s.state.CellPixelHeight = w, h
}

func (s *TerminalSession) isCellReported() bool {
	if s.legacy {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	return s.cellReported
}

func (s *TerminalSession) recordWindowSize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	if s.legacy {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	s.winCols, s.winRows = cols, rows
	if !s.cellReported && s.pxWidth >= cols && s.pxHeight >= rows {
		s.state.CellPixelWidth, s.state.CellPixelHeight = s.pxWidth/cols, s.pxHeight/rows
	}
}

func (s *TerminalSession) recordPixelSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	if s.legacy {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	s.pxWidth, s.pxHeight = width, height
	if !s.cellReported && s.winCols > 0 && s.winRows > 0 && width >= s.winCols && height >= s.winRows {
		s.state.CellPixelWidth, s.state.CellPixelHeight = width/s.winCols, height/s.winRows
	}
}

func (s *TerminalSession) setImageProtocolObserved(p tea.ImageProtocol) {
	if s.legacy {
		s.mu.Lock()
		forced := s.protocolForced
		s.mu.Unlock()
		if !forced {
			legacyImageProtocol.Store(int32(p))
		}
		return
	}
	if !s.protocolForced {
		s.state.ImageProtocol = p
	}
}

func (s *TerminalSession) setImageProtocol(p tea.ImageProtocol) {
	if s == nil || s.closed.Load() {
		return
	}
	forced := p != tea.ImageProtocolAuto
	if s.legacy {
		ensureLegacyEnv()
		s.mu.Lock()
		s.protocolForced = forced
		s.mu.Unlock()
		legacyImageProtocol.Store(int32(p))
		return
	}
	s.state.ImageProtocol = p
	s.protocolForced = forced
}

func (s *TerminalSession) setKittyForced(forced bool) {
	if s.legacy {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	s.kittyForced = forced
}

func (s *TerminalSession) isKittyForced() bool {
	if s.legacy {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	return s.kittyForced
}

func (s *TerminalSession) setKitty(c KittyCapability) {
	if s == nil || s.closed.Load() {
		return
	}
	if s.legacy {
		forceKittyCapability(c)
		return
	}
	s.state.Kitty = c
	s.kittyForced = c != KittyCapabilityUnknown
	if c == KittyCapabilityUnsupported && !s.sharedForced {
		s.state.SharedMemory = KittyCapabilityUnsupported
		_ = s.probe.Unlink()
		s.probe = nil
	}
}

func (s *TerminalSession) setTerminalKitty(kitty bool) {
	if s == nil || s.closed.Load() || s.legacy {
		return
	}
	if kitty {
		s.state.Kitty = KittyCapabilitySupported
	} else if s.state.Kitty == KittyCapabilitySupported && !s.kittyForced {
		s.state.Kitty = KittyCapabilityUnsupported
	}
}

func envTerminalConfig() (tmux bool, kitty KittyCapability, kittyForced bool) {
	tmux = os.Getenv("TMUX") != ""
	switch os.Getenv("NT_TMUX") {
	case "1", "true", "on", "yes":
		tmux = true
	case "0", "false", "off", "no":
		tmux = false
	}
	switch os.Getenv("NT_KITTY") {
	case "supported", "true", "1", "on", "yes":
		kitty, kittyForced = KittyCapabilitySupported, true
	case "unsupported", "false", "0", "off", "no":
		kitty, kittyForced = KittyCapabilityUnsupported, true
	}
	return tmux, kitty, kittyForced
}

// NewTerminalSession snapshots environment defaults; subsequent package-level
// overrides affect only the compatibility session. Call Init to start discovery.
func NewTerminalSession(opts TerminalOptions) *TerminalSession {
	protocol := opts.ImageProtocol
	if !validTeaImageProtocol(protocol) {
		protocol = tea.ImageProtocolAuto
	}
	s := &TerminalSession{state: TerminalState{
		Kitty: opts.Kitty, SharedMemory: opts.SharedMemory, ImageProtocol: protocol,
		VirtualPlacement: opts.VirtualPlacement,
		FrameEdits:       opts.FrameEdits, FrameAppend: opts.FrameAppend, FrameSelect: opts.FrameSelect,
		CellPixelWidth: opts.CellPixelWidth, CellPixelHeight: opts.CellPixelHeight,
	}}
	if s.state.CellPixelWidth <= 0 {
		s.state.CellPixelWidth = defaultCellPixelW
	}
	if s.state.CellPixelHeight <= 0 {
		s.state.CellPixelHeight = defaultCellPixelH
	}
	tmux, envKitty, _ := envTerminalConfig()
	s.state.TmuxPassthrough = tmux
	if opts.TmuxPassthrough != nil {
		s.state.TmuxPassthrough = *opts.TmuxPassthrough
	}
	if s.state.Kitty == KittyCapabilityUnknown {
		s.state.Kitty = envKitty
	}
	s.kittyForced = s.state.Kitty != KittyCapabilityUnknown
	s.sharedForced = s.state.SharedMemory != KittyCapabilityUnknown
	s.protocolForced = protocol != tea.ImageProtocolAuto
	s.virtualForced = opts.VirtualPlacement != KittyCapabilityUnknown
	for i, cap := range s.state.frameCapabilities() {
		s.frameForced[i] = *cap != KittyCapabilityUnknown
	}
	// Outside the 24-bit image allocator and distinct from legacy probe IDs.
	s.probeID = kittyFeatureProbeID + frameFeatureCount + 1 + int(terminalProbeIDs.Add(3+frameFeatureCount))
	return s
}

func (s *TerminalSession) Snapshot() TerminalState {
	var state TerminalState
	if s.legacy {
		ensureLegacyEnv()
		s.mu.Lock()
		state = s.state
		s.mu.Unlock()
		state.Kitty = kittySupported()
		state.SharedMemory = KittyCapability(kittySharedCap.Load())
		state.ImageProtocol = tea.ImageProtocol(legacyImageProtocol.Load())
		state.VirtualPlacement = KittyCapability(kittyVirtualCap.Load())
		for i, cap := range state.frameCapabilities() {
			*cap = KittyCapability(kittyFrameCaps[i].Load())
		}
		state.TmuxPassthrough = tmuxPassthroughEnabled.Load()
		state.EnvSignalled = kittyEnvSignalledFn()
	} else {
		state = s.state
	}
	if runtime.GOOS == "js" && !s.sharedForced {
		state.SharedMemory = KittyCapabilityUnsupported
		if kittyshm.Supported() {
			state.SharedMemory = KittyCapabilitySupported
		}
	}
	if state.CellPixelWidth <= 0 {
		state.CellPixelWidth = defaultCellPixelW
	}
	if state.CellPixelHeight <= 0 {
		state.CellPixelHeight = defaultCellPixelH
	}
	return state
}

func (s *TerminalSession) notification() tea.Cmd {
	msg := TerminalSessionMsg{s, s.Snapshot()}
	return func() tea.Msg {
		if s.closed.Load() {
			return nil
		}
		return msg
	}
}

// Init queries cell geometry and graphics/transport support once. It never reads
// stdin; the host delivers terminal replies through Update. Run its command.
func (s *TerminalSession) Init() tea.Cmd {
	if s.legacy {
		return tea.Batch(requestCellSize(), queryKittySupport())
	}
	if s.started || s.closed.Load() {
		return nil
	}
	s.started = true
	s.state.EnvSignalled = kittyEnvSignalFor(s.state.TmuxPassthrough)
	if s.state.Kitty == KittyCapabilityUnsupported && !s.sharedForced {
		s.state.SharedMemory = KittyCapabilityUnsupported
	}
	transport := s.transport()
	var query string
	if s.state.Kitty == KittyCapabilityUnknown || (s.state.Kitty == KittyCapabilitySupported && s.needsFeatureQueries()) {
		query = transport.wrap(buildKittyQueryAPC(s.probeID))
	}
	if s.state.Kitty != KittyCapabilityUnsupported && !s.sharedForced && runtime.GOOS != "js" {
		s.state.SharedMemory = KittyCapabilityUnsupported
		if sharedAPC, obj := buildKittySharedProbeAPC(s.probeID+1, transport); obj != nil {
			s.probe = obj
			s.state.SharedMemory = KittyCapabilityUnknown
			query = sharedAPC + query
		}
	}
	cmds := []tea.Cmd{s.notification(), func() tea.Msg {
		if s.closed.Load() {
			return nil
		}
		return requestCellSize()()
	}}
	// Ask Bubble Tea how the terminal draws images, so ImageProtocol is
	// discovered even when no picture requests it (Options.HostGeometry).
	if s.state.ImageProtocol == tea.ImageProtocolAuto {
		cmds = append(cmds, func() tea.Msg {
			if s.closed.Load() {
				return nil
			}
			return tea.RequestImageSupport()
		})
	}
	if query != "" {
		cmds = append(cmds, func() tea.Msg {
			if s.closed.Load() {
				return nil
			}
			return tea.RawMsg{Msg: query}
		}, tea.Tick(kittyProbeTimeout, func(time.Time) tea.Msg { return terminalSessionTick{s} }))
	}
	return tea.Batch(cmds...)
}

// Update is idempotent when several pictures forward the same terminal event.
// Invalid cell reports are ignored, and late positive probe replies can recover
// from timeouts. Explicit capability overrides are never replaced by replies.
func (s *TerminalSession) Update(msg tea.Msg) tea.Cmd {
	if s.closed.Load() {
		return nil
	}
	before := s.Snapshot()
	var legacy tea.Cmd
	var feature tea.Cmd
	switch v := msg.(type) {
	case uv.CellSizeEvent:
		if v.Width <= 0 || v.Height <= 0 {
			return nil
		}
		s.recordCellSizeReport(v.Width, v.Height)
	case uv.PixelSizeEvent:
		if v.Width <= 0 || v.Height <= 0 {
			return nil
		}
		s.recordPixelSize(v.Width, v.Height)
	case tea.WindowSizeMsg:
		if v.Width <= 0 || v.Height <= 0 {
			return nil
		}
		s.recordWindowSize(v.Width, v.Height)
	case tea.ImageSupportMsg:
		if !validTeaImageProtocol(v.Protocol) || v.Protocol == tea.ImageProtocolAuto {
			return nil
		}
		s.setImageProtocolObserved(v.Protocol)
		if v.CellWidth > 0 && v.CellHeight > 0 && !s.isCellReported() {
			s.setCellSize(v.CellWidth, v.CellHeight)
		}
		if v.Protocol == tea.ImageProtocolKitty {
			if s.legacy {
				if !s.isKittyForced() || kittySupported() == KittyCapabilitySupported {
					kittyVirtualCap.CompareAndSwap(int32(KittyCapabilityUnknown), int32(KittyCapabilitySupported))
					legacy = recordKittyPositiveSupport()
				}
			} else if !s.isKittyForced() || s.state.Kitty == KittyCapabilitySupported {
				if !s.isKittyForced() {
					s.state.Kitty = KittyCapabilitySupported
				}
				if !s.virtualForced && s.state.VirtualPlacement == KittyCapabilityUnknown {
					s.state.VirtualPlacement = KittyCapabilitySupported
				}
				if s.started && !s.featureSent && s.needsFeatureQueries() {
					s.featureSent = true
					raw := s.featureQueries()
					feature = tea.Sequence(func() tea.Msg {
						if s.closed.Load() {
							return nil
						}
						return tea.RawMsg{Msg: raw}
					}, tea.Tick(kittyProbeTimeout, func(time.Time) tea.Msg { return terminalFeatureTick{s} }))
				}
			}
		}
	case uv.KittyGraphicsEvent:
		if s.legacy {
			legacy = recordKittyResponse(v)
			break
		}
		if !s.started {
			return nil
		}
		if (v.Options.ID == s.probeID || v.Options.ID == kittyProbeID) && string(v.Payload) == "OK" && (!s.isKittyForced() || s.state.Kitty == KittyCapabilitySupported) {
			if !s.isKittyForced() {
				s.state.Kitty = KittyCapabilitySupported
			}
			if !s.featureSent && s.needsFeatureQueries() {
				s.featureSent = true
				raw := s.featureQueries()
				feature = tea.Sequence(func() tea.Msg {
					if s.closed.Load() {
						return nil
					}
					return tea.RawMsg{Msg: raw}
				}, tea.Tick(kittyProbeTimeout, func(time.Time) tea.Msg { return terminalFeatureTick{s} }))
			}
		}
		if v.Options.ID == s.probeID+2 && s.featureSent && !s.virtualForced {
			if string(v.Payload) == "OK" && v.Options.VirtualPlacement {
				s.state.VirtualPlacement = KittyCapabilitySupported
			} else if s.state.VirtualPlacement == KittyCapabilityUnknown {
				s.state.VirtualPlacement = KittyCapabilityUnsupported
			}
		}
		if s.featureSent {
			for i, cap := range s.state.frameCapabilities() {
				if v.Options.ID == s.probeID+3+i && !s.frameForced[i] {
					resolveFrameCapability(cap, v, i)
				}
			}
		}
		if v.Options.ID == s.probeID+1 && !s.sharedForced {
			if string(v.Payload) == "OK" {
				s.state.SharedMemory = KittyCapabilitySupported
			} else if s.state.SharedMemory == KittyCapabilityUnknown {
				s.state.SharedMemory = KittyCapabilityUnsupported
			}
			_ = s.probe.Unlink()
			s.probe = nil
		}
	case terminalFeatureTick:
		if s.legacy && v.session == s {
			kittyVirtualCap.CompareAndSwap(int32(KittyCapabilityUnknown), int32(KittyCapabilityUnsupported))
			timeoutLegacyFrameCapabilities()
			break
		}
		if v.session == s && !s.virtualForced && s.state.VirtualPlacement == KittyCapabilityUnknown {
			s.state.VirtualPlacement = KittyCapabilityUnsupported
		}
		if v.session == s {
			for i, cap := range s.state.frameCapabilities() {
				if !s.frameForced[i] && *cap == KittyCapabilityUnknown {
					*cap = KittyCapabilityUnsupported
				}
			}
		}
	case terminalSessionTick:
		if v.session != s {
			return nil
		}
		if s.state.Kitty == KittyCapabilityUnknown {
			s.state.Kitty = KittyCapabilityUnsupported
		}
		if s.state.SharedMemory == KittyCapabilityUnknown {
			s.state.SharedMemory = KittyCapabilityUnsupported
		}
		if !s.featureSent {
			for i, cap := range s.state.frameCapabilities() {
				if !s.frameForced[i] && *cap == KittyCapabilityUnknown {
					*cap = KittyCapabilityUnsupported
				}
			}
		}
	case kittyProbeTickMsg:
		if s.legacy {
			legacy = recordKittyTimeout()
		}
	}
	if before != s.Snapshot() {
		return tea.Batch(legacy, feature, s.notification())
	}
	return tea.Batch(legacy, feature)
}

// SetCellSize updates the session's cell pixel dimensions and emits
// TerminalSessionMsg if the snapshot changed. Non-positive dimensions are ignored.
func (s *TerminalSession) SetCellSize(width, height int) tea.Cmd {
	if s == nil || s.closed.Load() || width <= 0 || height <= 0 {
		return nil
	}
	before := s.Snapshot()
	s.recordCellSizeReport(width, height)
	if before != s.Snapshot() {
		return s.notification()
	}
	return nil
}

// SetImageProtocol updates the session's Bubble Tea image protocol and emits
// TerminalSessionMsg if the snapshot changed. Passing tea.ImageProtocolAuto
// clears an explicit override.
func (s *TerminalSession) SetImageProtocol(protocol tea.ImageProtocol) tea.Cmd {
	if s == nil || s.closed.Load() || !validTeaImageProtocol(protocol) {
		return nil
	}
	before := s.Snapshot()
	s.setImageProtocol(protocol)
	if before != s.Snapshot() {
		return s.notification()
	}
	return nil
}

// SetKittyCapability updates the session's Kitty graphics capability and emits
// TerminalSessionMsg if the snapshot changed. Passing KittyCapabilityUnknown
// clears an explicit override.
func (s *TerminalSession) SetKittyCapability(c KittyCapability) tea.Cmd {
	if s == nil || s.closed.Load() {
		return nil
	}
	if c != KittyCapabilityUnknown && c != KittyCapabilityUnsupported && c != KittyCapabilitySupported {
		return nil
	}
	before := s.Snapshot()
	s.setKitty(c)
	if before != s.Snapshot() {
		return s.notification()
	}
	return nil
}

// Close cancels queued probe output and unlinks a pending probe immediately.
// Close pictures separately and run their returned cleanup commands first.
// The process-wide legacy session only releases its pending shared-memory
// probe; it remains usable by other legacy consumers.
func (s *TerminalSession) Close() {
	if s.legacy {
		kittyProbeMu.Lock()
		_ = kittySharedProbe.Swap(nil).Unlink()
		kittyProbeMu.Unlock()
		return
	}
	if s.closed.Swap(true) {
		return
	}
	_ = s.probe.Unlink()
	s.probe = nil
}

func (s *TerminalSession) unavailable() error {
	state := s.Snapshot()
	switch state.Kitty {
	case KittyCapabilitySupported:
		return nil
	case KittyCapabilityUnknown:
		return ErrKittyProbePending
	default:
		if !s.isKittyForced() {
			return ErrKittyProbeTimeout
		}
		return ErrKittyNotDetected
	}
}

type kittyTransport struct {
	tmux, shared           bool
	transient              bool
	frame                  bool
	appendFrame            bool
	offset                 image.Point
	frameEdits, frameCache bool
}

func legacyTransport() kittyTransport {
	ensureLegacyEnv()
	return kittyTransport{tmux: tmuxPassthroughEnabled.Load(), shared: kittySharedUsable(),
		frameEdits: KittyCapability(kittyFrameCaps[0].Load()) == KittyCapabilitySupported,
		frameCache: KittyCapability(kittyFrameCaps[1].Load()) == KittyCapabilitySupported && KittyCapability(kittyFrameCaps[2].Load()) == KittyCapabilitySupported}
}
func (s *TerminalSession) transport() kittyTransport {
	if s.legacy {
		return legacyTransport()
	}
	state := s.Snapshot()
	return kittyTransport{tmux: state.TmuxPassthrough, shared: state.SharedMemory == KittyCapabilitySupported,
		frameEdits: state.FrameEdits == KittyCapabilitySupported,
		frameCache: state.FrameAppend == KittyCapabilitySupported && state.FrameSelect == KittyCapabilitySupported}
}
func (t kittyTransport) wrap(seq string) string {
	if t.tmux {
		return ansi.TmuxPassthrough(seq)
	}
	return seq
}

// synchronizedUpload prevents the terminal from presenting a partially loaded
// replacement. Some terminals delete the old image on the first chunk of a
// same-ID transmission. Keep both mode changes and every chunk in one RawMsg;
// Bubble Tea's synchronized text redraw does not include raw image output.
func (t kittyTransport) synchronizedUpload(payload string) string {
	if payload == "" {
		return ""
	}
	return t.wrap(ansi.SetModeSynchronizedOutput) + payload + t.wrap(ansi.ResetModeSynchronizedOutput)
}
