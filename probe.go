package ntpicture

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

// ProbeOptions configures a Probe. The zero value reads the environment.
type ProbeOptions struct {
	// Mode forces a concrete RenderMode (RenderGlyph, RenderKitty, RenderSixel,
	// or RenderITerm2), skipping protocol queries while still asking for the
	// terminal's cell size. Leave RenderAuto to detect.
	Mode RenderMode

	// Kitty states Kitty graphics support, so the probe does not ask for Kitty.
	// When it is KittyCapabilityUnknown the NT_KITTY environment variable
	// is used, and the terminal is asked if that is unset too.
	Kitty KittyCapability

	// TmuxPassthrough wraps passthrough queries for tmux. Nil reads TMUX and
	// NT_TMUX.
	TmuxPassthrough *bool
}

// ProbeResult is what a Probe has learned so far.
type ProbeResult struct {
	// Mode is the best RenderMode chosen from what is known so far. While Done
	// reports false it can still be RenderAuto; once Done reports true it is
	// always RenderKitty, RenderITerm2, RenderSixel, or RenderGlyph.
	Mode RenderMode

	// Kitty is KittyCapabilityUnknown while the terminal may still answer (or
	// when ProbeOptions.Mode skipped the Kitty query). When Kitty is probed,
	// once Done reports true it is Supported or Unsupported.
	Kitty KittyCapability

	// Sixel reports whether the terminal (or tmux, when inside tmux) advertised
	// Sixel graphics in its primary device attributes reply.
	Sixel bool

	// ITerm2 reports whether the terminal was identified as supporting iTerm2
	// inline images (iTerm2, WezTerm, or mintty, outside tmux and GNU screen).
	ITerm2 bool

	// CellPixelWidth and CellPixelHeight are the terminal's cell size in
	// pixels, or zero when the terminal did not report it.
	CellPixelWidth, CellPixelHeight int
}

// Probe detects terminal image protocol support (Kitty, iTerm2, Sixel, or
// half-block glyphs) and cell pixel dimensions from any event loop. It does no
// I/O: the host writes Query to the terminal, passes terminal input to Feed,
// and reads Result. Render and Print use it for their own detection; Bubble Tea
// programs use TerminalSession instead.
//
//	p := ntpicture.NewProbe(ntpicture.ProbeOptions{})
//	io.WriteString(tty, p.Query()) // the terminal must be in raw mode
//	for !p.Done() {
//		// read input, or after a timeout: input = p.Timeout()
//		input, _ = p.Feed(input)
//		// handle input as usual; probe replies have been removed
//	}
//	res := p.Result()
//
// Pass res.Mode, res.CellPixelWidth, and res.CellPixelHeight to RenderOptions.
// A Probe is single use and not safe for concurrent use.
type Probe struct {
	tmux       bool
	screen     bool
	forcedMode RenderMode
	envTerm    string
	name       string
	known      KittyCapability
	answered   bool
	sixel      bool
	da1        int
	da1Want    int
	done       bool
	cellW      int
	cellH      int
	held       []byte
}

// Limits on input held back while a reply may still be incomplete.
const (
	probeMaxAPC = 256
	probeMaxCSI = 64
)

// NewProbe snapshots the environment overrides.
func NewProbe(opts ProbeOptions) *Probe {
	tmux, envKitty, _ := envTerminalConfig()
	if opts.TmuxPassthrough != nil {
		tmux = *opts.TmuxPassthrough
	}
	screen := !tmux && os.Getenv("STY") != ""
	forcedMode := RenderAuto
	switch opts.Mode {
	case RenderGlyph, RenderKitty, RenderSixel, RenderITerm2:
		forcedMode = opts.Mode
	}
	known := opts.Kitty
	if known != KittyCapabilitySupported && known != KittyCapabilityUnsupported {
		known = envKitty
	}
	if forcedMode == RenderKitty && known == KittyCapabilityUnknown {
		known = KittyCapabilitySupported
	}
	if screen && forcedMode == RenderAuto && known != KittyCapabilitySupported {
		known = KittyCapabilityUnsupported
	}
	da1Want := 1
	if tmux && forcedMode == RenderAuto && known == KittyCapabilityUnknown {
		da1Want = 2
	}
	envTerm := strings.ToLower(strings.Join([]string{
		os.Getenv("TERM"),
		os.Getenv("TERM_PROGRAM"),
		os.Getenv("LC_TERMINAL"),
	}, " "))
	return &Probe{
		tmux:       tmux,
		screen:     screen,
		forcedMode: forcedMode,
		envTerm:    envTerm,
		known:      known,
		da1Want:    da1Want,
	}
}

// Query returns the bytes to write to the terminal, once. Outside tmux it asks
// for Kitty graphics support (unless already known), terminal name/version
// (XTVERSION, for iTerm2/WezTerm/mintty identification), cell pixel size, and
// primary device attributes (which reports Sixel support and ends the probe
// without waiting for a timeout). Put the terminal in raw mode first so replies
// are not echoed or line-buffered.
//
// Under tmux, an unwrapped device-attributes query asks tmux itself whether
// tmux supports Sixel graphics, while the Kitty query and a second
// device-attributes query reach the outer terminal via passthrough. When tmux
// has allow-passthrough off, tmux's own Sixel capability is still recorded and
// the probe ends on Timeout.
func (p *Probe) Query() string {
	const (
		cellSize         = "\x1b[16t"
		deviceAttributes = "\x1b[c"
		nameVersion      = "\x1b[>q"
	)
	if p.forcedMode != RenderAuto || p.screen || p.known == KittyCapabilitySupported {
		return cellSize + deviceAttributes
	}
	if p.tmux {
		if p.known == KittyCapabilityUnsupported {
			return cellSize + deviceAttributes
		}
		transport := kittyTransport{tmux: true}
		return transport.wrap(buildKittyQueryAPC(kittyProbeID)) + cellSize + deviceAttributes + transport.wrap(deviceAttributes)
	}
	if p.known == KittyCapabilityUnsupported {
		return nameVersion + cellSize + deviceAttributes
	}
	return buildKittyQueryAPC(kittyProbeID) + nameVersion + cellSize + deviceAttributes
}

// Feed takes terminal input as it arrives and returns it with the probe's
// replies removed, for the host to handle as ordinary input. The result may
// alias input. Replies split across reads are held until complete, so rest can
// lag by a partial escape sequence. done reports that the terminal has
// answered; after that Feed returns its input unchanged.
func (p *Probe) Feed(input []byte) (rest []byte, done bool) {
	if p.done {
		return input, true
	}
	buf := input
	if len(p.held) > 0 {
		buf = append(p.held, input...)
		p.held = nil
	}
	i := bytes.IndexByte(buf, 0x1b)
	if i < 0 {
		return buf, false
	}
	rest = append(make([]byte, 0, len(buf)), buf[:i]...)
	for i < len(buf) {
		if buf[i] != 0x1b {
			next := bytes.IndexByte(buf[i:], 0x1b)
			if next < 0 {
				next = len(buf) - i
			}
			rest = append(rest, buf[i:i+next]...)
			i += next
			continue
		}
		n, ours := p.reply(buf[i:])
		switch {
		case n == 0: // incomplete: wait for more
			p.held = append([]byte(nil), buf[i:]...)
			return rest, false
		case !ours:
			rest = append(rest, buf[i:i+n]...)
		}
		i += n
		if p.done {
			return append(rest, buf[i:]...), true
		}
	}
	return rest, false
}

// reply examines the escape sequence at the start of b. It returns its length,
// or 0 when more input is needed to tell, and whether it was a probe reply.
func (p *Probe) reply(b []byte) (n int, ours bool) {
	if len(b) < 2 {
		return 0, false
	}
	switch b[1] {
	case '_': // APC: Kitty graphics replies are ESC _ G <keys> ; <message> ESC \
		if len(b) < 3 {
			return 0, false
		}
		if b[2] != 'G' {
			return 2, false // Alt+_ or another program's APC, not a graphics reply
		}
		end, status := scanStringTerminator(b, 3, probeMaxAPC)
		if status <= 0 {
			return -status, false
		}
		n = end + 2
		keys, message, _ := strings.Cut(string(b[3:end]), ";")
		for key := range strings.SplitSeq(keys, ",") {
			if key == "i="+strconv.Itoa(kittyProbeID) {
				p.answered = p.answered || message == "OK"
				return n, true
			}
		}
		return n, false

	case 'P': // DCS: XTVERSION replies are ESC P > | <name> ESC \
		if len(b) < 3 {
			return 0, false
		}
		if b[2] != '>' {
			return 2, false // Alt+P or another DCS, not XTVERSION
		}
		if len(b) < 4 {
			return 0, false
		}
		if b[3] != '|' {
			return 2, false
		}
		end, status := scanStringTerminator(b, 4, probeMaxAPC)
		if status <= 0 {
			return -status, false
		}
		name := string(b[4:end])
		if !strings.HasPrefix(strings.ToLower(name), "tmux") {
			p.name = name
		}
		return end + 2, true

	case '[': // CSI: parameter bytes, then one final byte
		end := 2
		for end < len(b) && (b[end] >= '0' && b[end] <= '9' || b[end] == ';' || b[end] == '?') {
			end++
		}
		if end == len(b) {
			if len(b) > probeMaxCSI {
				return 1, false
			}
			return 0, false
		}
		if b[end] == 0x1b {
			// Alt+[ followed by another sequence: do not swallow its ESC.
			return end, false
		}
		n = end + 1
		params := string(b[2:end])
		switch {
		case b[end] == 'c' && strings.HasPrefix(params, "?"):
			p.da1++
			if p.da1 == 1 && !p.screen {
				p.sixel = da1ReportsSixel(params[1:])
			}
			if p.da1 >= p.da1Want {
				p.done = true
			}
			return n, true
		case b[end] == 't' && strings.HasPrefix(params, "6;"):
			fields := strings.Split(params, ";")
			if len(fields) != 3 {
				return n, false
			}
			h, _ := strconv.Atoi(fields[1])
			w, _ := strconv.Atoi(fields[2])
			if w > 0 && h > 0 && w <= 1024 && h <= 1024 {
				p.cellW, p.cellH = w, h
			}
			return n, true
		}
		return n, false
	}
	return 1, false
}

// scanStringTerminator looks for ESC \ starting at offset start within b.
// When found, it returns (endIndex, 1). When more bytes are needed, it returns
// (0, 0). When the sequence is broken by a different ESC or exceeds maxLen, it
// returns (0, -advance) so the caller emits advance non-reply bytes.
func scanStringTerminator(b []byte, start, maxLen int) (end int, status int) {
	for j := start; j < len(b); j++ {
		if b[j] != 0x1b {
			continue
		}
		if j+1 == len(b) {
			break // terminator split across reads
		}
		if b[j+1] == '\\' {
			return j, 1
		}
		// A new escape sequence began before any terminator.
		return 0, -j
	}
	if len(b) > maxLen {
		return 0, -1
	}
	return 0, 0
}

func da1ReportsSixel(params string) bool {
	for field := range strings.SplitSeq(params, ";") {
		if v, err := strconv.Atoi(field); err == nil && v == 4 {
			return true
		}
	}
	return false
}

func isITerm2Terminal(name, envTerm string) bool {
	combined := strings.ToLower(name) + " " + envTerm
	return strings.Contains(combined, "iterm") ||
		strings.Contains(combined, "wezterm") ||
		strings.Contains(combined, "mintty")
}

// Timeout ends a probe the terminal has not finished answering. It returns any
// input Feed was still holding, for the host to handle as ordinary input.
// Anything not yet answered is reported as unsupported or unknown. Waiting one
// second before calling it is plenty.
func (p *Probe) Timeout() (rest []byte) {
	rest, p.held = p.held, nil
	p.done = true
	return rest
}

// Done reports whether the terminal has answered or Timeout was called.
func (p *Probe) Done() bool { return p.done }

// Result returns what is known so far. It is final once Done reports true.
func (p *Probe) Result() ProbeResult {
	kitty := p.known
	if kitty == KittyCapabilityUnknown && p.forcedMode == RenderAuto {
		switch {
		case p.answered:
			kitty = KittyCapabilitySupported
		case p.done:
			kitty = KittyCapabilityUnsupported
		}
	}
	iterm2 := !p.tmux && !p.screen && isITerm2Terminal(p.name, p.envTerm)
	sixel := !p.screen && p.sixel

	mode := p.forcedMode
	switch mode {
	case RenderKitty:
		kitty = KittyCapabilitySupported
	case RenderITerm2:
		iterm2 = true
	case RenderSixel:
		sixel = true
	case RenderGlyph:
	default: // RenderAuto
		switch kitty {
		case KittyCapabilitySupported:
			mode = RenderKitty
		case KittyCapabilityUnsupported:
			switch {
			case iterm2:
				mode = RenderITerm2
			case sixel:
				mode = RenderSixel
			case p.done || p.screen:
				mode = RenderGlyph
			}
		}
	}

	return ProbeResult{
		Mode:            mode,
		Kitty:           kitty,
		Sixel:           sixel,
		ITerm2:          iterm2,
		CellPixelWidth:  p.cellW,
		CellPixelHeight: p.cellH,
	}
}
