package ntpicture

import (
	"image"
	"image/color"
	"math/rand/v2"
	"os"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// tmuxWrapChunks wraps each APC chunk of a multi-chunk Kitty sequence in its
// own tmux passthrough DCS, which is how the library must frame large images.
func tmuxWrapChunks(apc string) string {
	var sb strings.Builder
	for _, chunk := range strings.Split(strings.TrimSuffix(apc, "\x1b\\"), "\x1b\\") {
		sb.WriteString(ansi.TmuxPassthrough(chunk + "\x1b\\"))
	}
	return sb.String()
}

func TestTmuxPassthroughWrapsEachChunk(t *testing.T) {
	defer SetTmuxPassthrough(false)
	SetTmuxPassthrough(false)
	// Random noise does not compress, so the PNG spans several 4 KiB chunks.
	src := image.NewNRGBA(image.Rect(0, 0, 96, 96))
	random := rand.New(rand.NewPCG(3, 4))
	for i := range src.Pix {
		src.Pix[i] = byte(random.Uint32())
	}
	for _, format := range []KittyFormat{KittyFormatPNG, KittyFormatRGBA} {
		t.Run(format.String(), func(t *testing.T) {
			SetTmuxPassthrough(false)
			plain := buildKittyAPC(src, 45, 2, 3, format)
			chunks := strings.Count(plain, "\x1b_G")
			if chunks < 2 {
				t.Fatalf("expected a multi-chunk APC, got %d chunk(s)", chunks)
			}
			SetTmuxPassthrough(true)
			wrapped := buildKittyAPC(src, 45, 2, 3, format)
			if got := strings.Count(wrapped, "\x1bPtmux;"); got != chunks {
				t.Fatalf("expected one tmux DCS per chunk: got %d, want %d", got, chunks)
			}
			if wrapped != tmuxWrapChunks(plain) {
				t.Fatal("wrapped output does not match per-chunk tmux passthrough framing")
			}
		})
	}
}

func TestTmuxPassthrough(t *testing.T) {
	// Ensure we restore state after test
	defer SetTmuxPassthrough(false)

	// 1. Test disabled is a no-op (TestMain pins passthrough off so the
	// suite does not depend on whether it runs inside tmux)
	SetTmuxPassthrough(false)
	testSeq := "\x1b_Ga=d,d=I,i=123,q=2\x1b\\"
	if got := tmuxWrap(testSeq); got != testSeq {
		t.Errorf("expected no-op when disabled; got %q, want %q", got, testSeq)
	}

	// 2. Test enabled
	SetTmuxPassthrough(true)
	if !tmuxPassthroughEnabled.Load() {
		t.Error("expected tmux passthrough to be enabled")
	}

	wrapped := tmuxWrap(testSeq)
	expected := ansi.TmuxPassthrough(testSeq)
	if wrapped != expected {
		t.Errorf("expected tmuxWrap to match ansi.TmuxPassthrough when enabled; got %q, want %q", wrapped, expected)
	}

	// Ensure ESC characters are doubled
	if !strings.HasPrefix(wrapped, "\x1bPtmux;\x1b") {
		t.Errorf("expected wrapped sequence to start with tmux passthrough prefix; got %q", wrapped)
	}
	if !strings.HasSuffix(wrapped, "\x1b\\") {
		t.Errorf("expected wrapped sequence to end with ST; got %q", wrapped)
	}
	// The original sequence has 2 ESC characters. In the wrapped sequence, inside the tmux passthrough block
	// they should be doubled. So total ESC characters should be:
	// 1 (prefix ESC) + 2 (first ESC doubled) + 2 (second ESC doubled) + 1 (suffix ESC) = 6.
	escCount := strings.Count(wrapped, "\x1b")
	if escCount != 6 {
		t.Errorf("expected 6 ESC characters in wrapped sequence, got %d (wrapped sequence: %q)", escCount, wrapped)
	}

	// 3. Test buildKittyAPC wrapped
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	apc := buildKittyAPC(img, 45, 2, 2, KittyFormatPNG)
	if !strings.HasPrefix(apc, "\x1bPtmux;\x1b") {
		t.Errorf("expected buildKittyAPC output to be wrapped in tmux passthrough; got %q", apc)
	}

	// 4. Test kittyDeleteImage wrapped
	del := kittyDeleteImage(45)
	if !strings.HasPrefix(del, "\x1bPtmux;\x1b") {
		t.Errorf("expected kittyDeleteImage output to be wrapped in tmux passthrough; got %q", del)
	}

	// 5. Test kittyEnvSignal with tmux passthrough
	SetTmuxPassthrough(false)
	clearKittyEnv(t)
	if kittyEnvSignal() {
		t.Errorf("expected kittyEnvSignal to return false with empty env; vars: KITTY_WINDOW_ID=%q, KITTY_INSTALLATION_DIR=%q, GHOSTTY_RESOURCES_DIR=%q, WEZTERM_EXECUTABLE=%q, WEZTERM_PANE=%q, TERM=%q, TERM_PROGRAM=%q",
			os.Getenv("KITTY_WINDOW_ID"), os.Getenv("KITTY_INSTALLATION_DIR"),
			os.Getenv("GHOSTTY_RESOURCES_DIR"), os.Getenv("WEZTERM_EXECUTABLE"),
			os.Getenv("WEZTERM_PANE"), os.Getenv("TERM"), os.Getenv("TERM_PROGRAM"))
	}
	SetTmuxPassthrough(true)
	if !kittyEnvSignal() {
		t.Error("expected kittyEnvSignal to return true when tmux passthrough is enabled")
	}

	// 6. Test restore
	SetTmuxPassthrough(false)
	if got := tmuxWrap(testSeq); got != testSeq {
		t.Errorf("expected restore to disable wrapping; got %q, want %q", got, testSeq)
	}
}

func TestEnvironmentOverrides(t *testing.T) {
	// Preserve and restore cap and passthrough after testing
	origPassthrough := tmuxPassthroughEnabled.Load()
	origKittyCap := KittySupported()
	defer func() {
		tmuxPassthroughEnabled.Store(origPassthrough)
		ForceKittyCapability(origKittyCap)
	}()

	tests := []struct {
		envName           string
		envVal            string
		expectPassthrough bool
		expectKittyCap    KittyCapability
		checkKittyCap     bool
	}{
		{"NT_TMUX", "true", true, KittyCapabilityUnknown, false},
		{"NT_TMUX", "1", true, KittyCapabilityUnknown, false},
		{"NT_TMUX", "false", false, KittyCapabilityUnknown, false},
		{"NT_TMUX", "0", false, KittyCapabilityUnknown, false},
		{"TMUX", "/tmp/tmux-501/default,1,0", true, KittyCapabilityUnknown, false},
		{"TMUX", "", false, KittyCapabilityUnknown, false},
		{"NT_KITTY", "supported", false, KittyCapabilitySupported, true},
		{"NT_KITTY", "unsupported", false, KittyCapabilityUnsupported, true},
	}

	for _, tc := range tests {
		t.Run(tc.envName+"="+tc.envVal, func(t *testing.T) {
			// Clear checked variables
			t.Setenv("NT_TMUX", "")
			t.Setenv("NT_KITTY", "")
			t.Setenv("TMUX", "")
			ForceKittyCapability(KittyCapabilityUnknown)

			t.Setenv(tc.envName, tc.envVal)
			parseEnvOverrides()

			if !tc.checkKittyCap {
				if tmuxPassthroughEnabled.Load() != tc.expectPassthrough {
					t.Errorf("expected passthrough to be %v; got %v", tc.expectPassthrough, tmuxPassthroughEnabled.Load())
				}
			} else {
				if KittySupported() != tc.expectKittyCap {
					t.Errorf("expected kitty capability to be %v; got %v", tc.expectKittyCap, KittySupported())
				}
			}
		})
	}
}

func TestLegacyModelUpdateWrapsKittyUploadInSynchronizedOutput(t *testing.T) {
	origPassthrough := tmuxPassthroughEnabled.Load()
	origCap := KittySupported()
	defer func() {
		SetTmuxPassthrough(origPassthrough)
		ForceKittyCapability(origCap)
	}()

	ForceKittyCapability(KittyCapabilitySupported)
	for _, passthrough := range []bool{false, true} {
		SetTmuxPassthrough(passthrough)
		m := NewModelWithConfig(Config{Fit: FitFill, CellPixelWidth: 2, CellPixelHeight: 2})
		m.mode = PictureKitty
		m.cols, m.rows = 2, 2
		img := image.NewRGBA(image.Rect(0, 0, 4, 4))
		img.SetRGBA(0, 0, color.RGBA{A: 255})
		m.img = img

		frame := m.renderCmd()().(KittyFrameMsg)
		seqCmd := m.Update(frame)
		if seqCmd == nil {
			t.Fatalf("passthrough=%v: Update returned nil cmd", passthrough)
		}
		seqVal := reflect.ValueOf(seqCmd())
		if seqVal.Kind() != reflect.Slice || seqVal.Len() < 1 {
			t.Fatalf("passthrough=%v: expected sequence slice, got %T", passthrough, seqCmd())
		}
		rawMsg, ok := seqVal.Index(0).Interface().(tea.Cmd)().(tea.RawMsg)
		if !ok {
			t.Fatalf("passthrough=%v: expected tea.RawMsg", passthrough)
		}
		raw, _ := rawMsg.Msg.(string)
		wantPrefix := tmuxWrap(ansi.SetModeSynchronizedOutput)
		wantSuffix := tmuxWrap(ansi.ResetModeSynchronizedOutput)
		if !strings.HasPrefix(raw, wantPrefix) || !strings.HasSuffix(raw, wantSuffix) {
			t.Fatalf("passthrough=%v: raw upload not bracketed in synchronized output: %q", passthrough, raw)
		}
		if raw != wantPrefix+frame.APC+wantSuffix {
			t.Fatalf("passthrough=%v: unexpected raw payload", passthrough)
		}
	}
}
