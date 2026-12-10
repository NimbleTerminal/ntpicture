package ntpicture

import (
	"fmt"
	"strings"
	"testing"
)

func newTestProbe(t *testing.T, opts ProbeOptions) *Probe {
	t.Helper()
	t.Setenv("NT_KITTY", "")
	t.Setenv("NT_TMUX", "0")
	t.Setenv("TERM", "")
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("LC_TERMINAL", "")
	t.Setenv("STY", "")
	return NewProbe(opts)
}

var probeOK = fmt.Sprintf("\x1b_Gi=%d;OK\x1b\\", kittyProbeID)

func TestProbeQuery(t *testing.T) {
	q := newTestProbe(t, ProbeOptions{}).Query()
	if !strings.HasPrefix(q, "\x1b_Ga=q") || !strings.HasSuffix(q, "\x1b[>q\x1b[16t\x1b[c") {
		t.Errorf("unexpected query %q", q)
	}
	if q := newTestProbe(t, ProbeOptions{Kitty: KittyCapabilitySupported}).Query(); q != "\x1b[16t\x1b[c" {
		t.Errorf("known capability still asked: %q", q)
	}
	for _, mode := range []RenderMode{RenderGlyph, RenderKitty, RenderSixel, RenderITerm2} {
		if q := newTestProbe(t, ProbeOptions{Mode: mode}).Query(); q != "\x1b[16t\x1b[c" {
			t.Errorf("forced mode %v still sent protocol queries: %q", mode, q)
		}
	}
	on := true
	// Under tmux, an unwrapped DA1 asks tmux itself for Sixel support while
	// Kitty and a second passthrough DA1 reach the outer terminal.
	wrappedDA := "\x1bPtmux;\x1b\x1b[c\x1b\\"
	if q := newTestProbe(t, ProbeOptions{TmuxPassthrough: &on}).Query(); !strings.HasPrefix(q, "\x1bPtmux;\x1b\x1b_Ga=q") || !strings.HasSuffix(q, "\x1b[16t\x1b[c"+wrappedDA) || strings.Count(q, "[c") != 2 {
		t.Errorf("tmux query not routed properly: %q", q)
	}
	if q := newTestProbe(t, ProbeOptions{TmuxPassthrough: &on, Kitty: KittyCapabilitySupported}).Query(); q != "\x1b[16t\x1b[c" {
		t.Errorf("tmux query with a known capability: %q", q)
	}
	if q := newTestProbe(t, ProbeOptions{TmuxPassthrough: &on, Kitty: KittyCapabilityUnsupported}).Query(); q != "\x1b[16t\x1b[c" {
		t.Errorf("tmux query with Kitty unsupported: %q", q)
	}
	newTestProbe(t, ProbeOptions{})
	t.Setenv("NT_KITTY", "unsupported")
	p := NewProbe(ProbeOptions{})
	if q := p.Query(); strings.Contains(q, "\x1b_G") || q != "\x1b[>q\x1b[16t\x1b[c" || p.Result().Kitty != KittyCapabilityUnsupported || p.Result().Mode != RenderAuto {
		t.Errorf("environment override ignored: %q %+v", q, p.Result())
	}
}

func TestProbeFeed(t *testing.T) {
	for name, tc := range map[string]struct {
		opts  ProbeOptions
		input string
		rest  string
		want  ProbeResult
		done  bool
	}{
		"kitty terminal": {
			ProbeOptions{},
			probeOK + "\x1bP>|kitty(0.38.0)\x1b\\\x1b[6;20;10t\x1b[?62;4c",
			"",
			ProbeResult{Mode: RenderKitty, Kitty: KittyCapabilitySupported, Sixel: true, CellPixelWidth: 10, CellPixelHeight: 20},
			true,
		},
		"wezterm prefers kitty over iterm2 and sixel": {
			ProbeOptions{},
			probeOK + "\x1bP>|WezTerm 20260101\x1b\\\x1b[6;18;9t\x1b[?62;4c",
			"",
			ProbeResult{Mode: RenderKitty, Kitty: KittyCapabilitySupported, Sixel: true, ITerm2: true, CellPixelWidth: 9, CellPixelHeight: 18},
			true,
		},
		"iterm2 via xtversion prefers iterm2 over sixel": {
			ProbeOptions{},
			"\x1bP>|iTerm2 3.5.10\x1b\\\x1b[6;22;11t\x1b[?62;4c",
			"",
			ProbeResult{Mode: RenderITerm2, Kitty: KittyCapabilityUnsupported, Sixel: true, ITerm2: true, CellPixelWidth: 11, CellPixelHeight: 22},
			true,
		},
		"mintty via xtversion": {
			ProbeOptions{},
			"\x1bP>|mintty 3.7.7\x1b\\\x1b[?1;2c",
			"",
			ProbeResult{Mode: RenderITerm2, Kitty: KittyCapabilityUnsupported, ITerm2: true},
			true,
		},
		"sixel terminal": {
			ProbeOptions{},
			"\x1bP>|foot(1.20.0)\x1b\\\x1b[6;20;10t\x1b[?62;4c",
			"",
			ProbeResult{Mode: RenderSixel, Kitty: KittyCapabilityUnsupported, Sixel: true, CellPixelWidth: 10, CellPixelHeight: 20},
			true,
		},
		"plain terminal": {
			ProbeOptions{},
			"\x1b[?1;2c",
			"",
			ProbeResult{Mode: RenderGlyph, Kitty: KittyCapabilityUnsupported},
			true,
		},
		"no answer yet": {
			ProbeOptions{},
			probeOK,
			"",
			ProbeResult{Mode: RenderKitty, Kitty: KittyCapabilitySupported},
			false,
		},
		"xtversion without da1 yet": {
			ProbeOptions{},
			"\x1bP>|iTerm2 3.5\x1b\\",
			"",
			ProbeResult{Mode: RenderAuto, Kitty: KittyCapabilityUnknown, ITerm2: true},
			false,
		},
		"probe error": {
			ProbeOptions{},
			fmt.Sprintf("\x1b_Gi=%d;ENOTSUPPORTED\x1b\\\x1b[?6c", kittyProbeID),
			"",
			ProbeResult{Mode: RenderGlyph, Kitty: KittyCapabilityUnsupported},
			true,
		},
		"keys kept": {
			ProbeOptions{},
			"a\x1b[A" + probeOK + "b\x1bP>|kitty\x1b\\c\x1b[?6cd\x1b[B",
			"a\x1b[Abcd\x1b[B",
			ProbeResult{Mode: RenderKitty, Kitty: KittyCapabilitySupported},
			true,
		},
		"foreign replies": {
			ProbeOptions{},
			"\x1b_Gi=7;OK\x1b\\\x1bP1$r0m\x1b\\\x1b[4;600;800t\x1b[1;5R\x1bOP",
			"\x1b_Gi=7;OK\x1b\\\x1bP1$r0m\x1b\\\x1b[4;600;800t\x1b[1;5R\x1bOP",
			ProbeResult{},
			false,
		},
		"bad cell size": {
			ProbeOptions{},
			"\x1b[6;0;0t\x1b[?6c",
			"",
			ProbeResult{Mode: RenderGlyph, Kitty: KittyCapabilityUnsupported},
			true,
		},
		"tmux reply order": {
			ProbeOptions{},
			"\x1b[6;32;16t" + probeOK + "\x1b[?62;4c",
			"",
			ProbeResult{Mode: RenderKitty, Kitty: KittyCapabilitySupported, Sixel: true, CellPixelWidth: 16, CellPixelHeight: 32},
			true,
		},
		"alt+_ then plain": {
			ProbeOptions{},
			"\x1b_\x1b[?1;2c",
			"\x1b_",
			ProbeResult{Mode: RenderGlyph, Kitty: KittyCapabilityUnsupported},
			true,
		},
		"alt+_ then kitty": {
			ProbeOptions{},
			"\x1b_" + probeOK + "\x1b[?6c",
			"\x1b_",
			ProbeResult{Mode: RenderKitty, Kitty: KittyCapabilitySupported},
			true,
		},
		"alt+P then sixel": {
			ProbeOptions{},
			"\x1bP\x1b[?62;4c",
			"\x1bP",
			ProbeResult{Mode: RenderSixel, Kitty: KittyCapabilityUnsupported, Sixel: true},
			true,
		},
		"alt+P> then sixel": {
			ProbeOptions{},
			"\x1bP>\x1b[?62;4c",
			"\x1bP>",
			ProbeResult{Mode: RenderSixel, Kitty: KittyCapabilityUnsupported, Sixel: true},
			true,
		},
		"broken xtversion dcs": {
			ProbeOptions{},
			"\x1bP>|iTerm2\x1b[?6c",
			"\x1bP>|iTerm2",
			ProbeResult{Mode: RenderGlyph, Kitty: KittyCapabilityUnsupported},
			true,
		},
		"alt+[ then reply": {
			ProbeOptions{},
			"\x1b[\x1b[?1;2c",
			"\x1b[",
			ProbeResult{Mode: RenderGlyph, Kitty: KittyCapabilityUnsupported},
			true,
		},
		"alt+[ then kitty": {
			ProbeOptions{},
			"\x1b[" + probeOK + "\x1b[6;20;10t\x1b[?6c",
			"\x1b[",
			ProbeResult{Mode: RenderKitty, Kitty: KittyCapabilitySupported, CellPixelWidth: 10, CellPixelHeight: 20},
			true,
		},
		"broken apc": {
			ProbeOptions{},
			"\x1b_Gi=1" + probeOK + "\x1b[?6c",
			"\x1b_Gi=1",
			ProbeResult{Mode: RenderKitty, Kitty: KittyCapabilitySupported},
			true,
		},
		"intermediate bytes": {
			ProbeOptions{},
			"\x1b[?2026;1$y\x1b[?6c",
			"\x1b[?2026;1$y",
			ProbeResult{Mode: RenderGlyph, Kitty: KittyCapabilityUnsupported},
			true,
		},
		"override wins and falls back to sixel": {
			ProbeOptions{Kitty: KittyCapabilityUnsupported},
			probeOK + "\x1b[?62;4c",
			"",
			ProbeResult{Mode: RenderSixel, Kitty: KittyCapabilityUnsupported, Sixel: true},
			true,
		},
		"forced sixel learns cell size": {
			ProbeOptions{Mode: RenderSixel},
			"\x1b[6;24;12t\x1b[?1;2c",
			"",
			ProbeResult{Mode: RenderSixel, Kitty: KittyCapabilityUnknown, Sixel: true, CellPixelWidth: 12, CellPixelHeight: 24},
			true,
		},
		"forced glyph ignores sixel": {
			ProbeOptions{Mode: RenderGlyph},
			"\x1b[6;20;10t\x1b[?62;4c",
			"",
			ProbeResult{Mode: RenderGlyph, Kitty: KittyCapabilityUnknown, Sixel: true, CellPixelWidth: 10, CellPixelHeight: 20},
			true,
		},
	} {
		// Whole, then one byte per read: the result must not depend on framing.
		for _, step := range []int{len(tc.input), 1} {
			p := newTestProbe(t, tc.opts)
			var rest []byte
			for i := 0; i < len(tc.input); i += step {
				out, _ := p.Feed([]byte(tc.input[i:min(i+step, len(tc.input))]))
				rest = append(rest, out...)
			}
			if string(rest) != tc.rest || p.Result() != tc.want || p.Done() != tc.done {
				t.Errorf("%s (step %d): rest=%q result=%+v done=%v, want %q %+v %v", name, step, rest, p.Result(), p.Done(), tc.rest, tc.want, tc.done)
			}
		}
	}
}

func TestProbeEnvironmentAndMultiplexers(t *testing.T) {
	t.Run("TERM_PROGRAM iTerm.app fallback without XTVERSION", func(t *testing.T) {
		newTestProbe(t, ProbeOptions{})
		t.Setenv("TERM_PROGRAM", "iTerm.app")
		p := NewProbe(ProbeOptions{})
		if _, done := p.Feed([]byte("\x1b[6;20;10t\x1b[?1;2c")); !done {
			t.Fatal("expected probe done")
		}
		want := ProbeResult{
			Mode:            RenderITerm2,
			Kitty:           KittyCapabilityUnsupported,
			ITerm2:          true,
			CellPixelWidth:  10,
			CellPixelHeight: 20,
		}
		if p.Result() != want {
			t.Fatalf("got %+v, want %+v", p.Result(), want)
		}
	})

	t.Run("tmux passthrough off still detects tmux sixel on timeout", func(t *testing.T) {
		on := true
		newTestProbe(t, ProbeOptions{})
		t.Setenv("TERM_PROGRAM", "iTerm.app") // outer iTerm2 env must not leak inside tmux
		p := NewProbe(ProbeOptions{TmuxPassthrough: &on})
		// Only tmux's unwrapped DA1 arrives because allow-passthrough is off.
		if _, done := p.Feed([]byte("\x1b[6;20;10t\x1b[?62;4c")); done {
			t.Fatal("probe finished before second passthrough DA1 or timeout")
		}
		p.Timeout()
		want := ProbeResult{
			Mode:            RenderSixel,
			Kitty:           KittyCapabilityUnsupported,
			Sixel:           true,
			ITerm2:          false,
			CellPixelWidth:  10,
			CellPixelHeight: 20,
		}
		if p.Result() != want {
			t.Fatalf("got %+v, want %+v", p.Result(), want)
		}
	})

	t.Run("tmux without sixel ignores outer sixel when kitty unsupported", func(t *testing.T) {
		on := true
		p := newTestProbe(t, ProbeOptions{TmuxPassthrough: &on})
		// First DA1 is tmux itself (no attribute 4); second DA1 is outer terminal (has attribute 4).
		if _, done := p.Feed([]byte("\x1b[?1;2c\x1b[?62;4c")); !done {
			t.Fatal("expected probe done after second DA1")
		}
		want := ProbeResult{
			Mode:  RenderGlyph,
			Kitty: KittyCapabilityUnsupported,
			Sixel: false,
		}
		if p.Result() != want {
			t.Fatalf("got %+v, want %+v", p.Result(), want)
		}
	})

	t.Run("GNU screen suppresses graphics protocols", func(t *testing.T) {
		newTestProbe(t, ProbeOptions{})
		t.Setenv("STY", "1234.pts-0")
		t.Setenv("TERM_PROGRAM", "iTerm.app")
		p := NewProbe(ProbeOptions{})
		if q := p.Query(); q != "\x1b[16t\x1b[c" {
			t.Fatalf("unexpected screen query %q", q)
		}
		if _, done := p.Feed([]byte("\x1b[6;16;8t\x1b[?62;4c")); !done {
			t.Fatal("expected probe done")
		}
		want := ProbeResult{
			Mode:            RenderGlyph,
			Kitty:           KittyCapabilityUnsupported,
			CellPixelWidth:  8,
			CellPixelHeight: 16,
		}
		if p.Result() != want {
			t.Fatalf("got %+v, want %+v", p.Result(), want)
		}
	})
}

func TestProbeTimeoutReleasesHeldInput(t *testing.T) {
	p := newTestProbe(t, ProbeOptions{})
	if rest, done := p.Feed([]byte("x\x1b")); string(rest) != "x" || done {
		t.Fatalf("rest=%q done=%v", rest, done)
	}
	if p.Result().Kitty != KittyCapabilityUnknown || p.Result().Mode != RenderAuto {
		t.Fatalf("pending probe reported %+v", p.Result())
	}
	if rest := p.Timeout(); string(rest) != "\x1b" {
		t.Fatalf("Timeout returned %q", rest)
	}
	if !p.Done() || p.Result().Kitty != KittyCapabilityUnsupported || p.Result().Mode != RenderGlyph {
		t.Fatalf("after timeout: done=%v %+v", p.Done(), p.Result())
	}
	if rest, done := p.Feed([]byte(probeOK)); string(rest) != probeOK || !done {
		t.Fatalf("finished probe consumed input: %q", rest)
	}
	if rest := p.Timeout(); len(rest) != 0 {
		t.Fatalf("second Timeout returned %q", rest)
	}
}

func TestProbeDoesNotHoldRunawaySequences(t *testing.T) {
	for name, prefix := range map[string]string{
		"apc": "\x1b_G",
		"dcs": "\x1bP>|",
	} {
		p := newTestProbe(t, ProbeOptions{})
		junk := prefix + strings.Repeat("x", 2*probeMaxAPC)
		rest, _ := p.Feed([]byte(junk))
		if string(rest)+string(p.Timeout()) != junk {
			t.Fatalf("%s: unterminated sequence was not passed through intact", name)
		}
	}
}
