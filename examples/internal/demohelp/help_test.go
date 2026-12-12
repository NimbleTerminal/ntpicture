package demohelp

import (
	"testing"

	"nimbleterminal.dev/booba/actions/bubblehelp"
)

func TestGridActionsFollowCapabilities(t *testing.T) {
	for _, kitty := range []bool{false, true} {
		// Snapshot also validates the OSC envelope size, including all key aliases.
		snapshot, diagnostics, err := bubblehelp.Snapshot(New(true, kitty), "demo", "grid", 1, bubblehelp.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(diagnostics) != 0 {
			t.Fatalf("unsupported keys: %v", diagnostics)
		}
		found := false
		for _, action := range snapshot.Actions {
			if action.Label == "Glyph / Kitty" {
				found = true
			}
		}
		if found != kitty {
			t.Fatalf("toggle advertised=%v, capability=%v", found, kitty)
		}
	}
}

func TestFramebufferActionsFollowMode(t *testing.T) {
	for _, tc := range []struct{ kitty, kittyMode bool }{{false, false}, {true, false}, {true, true}} {
		snapshot, diagnostics, err := bubblehelp.Snapshot(Framebuffer(false, tc.kitty, tc.kittyMode), "demo", "framebuffer", 1, bubblehelp.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(diagnostics) != 0 {
			t.Fatalf("unsupported keys: %v", diagnostics)
		}
		labels := map[string]bool{}
		for _, action := range snapshot.Actions {
			labels[action.Label] = action.Enabled
		}
		for _, label := range []string{"Pause", "Up", "Down", "Left", "Right", "Center view", "Keep screen & quit", "Quit"} {
			if !labels[label] {
				t.Fatalf("%s missing in %+v", label, tc)
			}
		}
		if labels["Glyph / Kitty"] != tc.kitty || labels["Higher resolution"] != tc.kittyMode || labels["Lower resolution"] != tc.kittyMode {
			t.Fatalf("capability gating wrong for %+v: %v", tc, labels)
		}
	}
	if Framebuffer(true, false, false).Play.Help().Desc != "Play" {
		t.Fatal("paused label")
	}
}

func TestScrollActionsFollowCapabilities(t *testing.T) {
	for _, kitty := range []bool{false, true} {
		snapshot, diagnostics, err := bubblehelp.Snapshot(Scroll(false, kitty), "demo", "scroll", 1, bubblehelp.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(diagnostics) != 0 {
			t.Fatalf("unsupported keys: %v", diagnostics)
		}
		labels := map[string]bool{}
		for _, action := range snapshot.Actions {
			labels[action.Label] = action.Enabled
		}
		for _, label := range []string{"Pause", "Up", "Down", "Top", "Keep screen & quit", "Quit"} {
			if !labels[label] {
				t.Fatalf("%s missing for kitty=%v", label, kitty)
			}
		}
		if labels["Glyph / Kitty"] != kitty {
			t.Fatalf("toggle advertised=%v, capability=%v", labels["Glyph / Kitty"], kitty)
		}
	}
	if Scroll(true, false).Play.Help().Desc != "Play" {
		t.Fatal("paused label")
	}
}

func TestProtocolsActionsFollowPlatformAndScene(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, animated := range []bool{false, true} {
			for _, modal := range []bool{false, true} {
				snapshot, diagnostics, err := bubblehelp.Snapshot(
					Protocols(native, animated, false, modal),
					"demo", "rendering-protocols", 1, bubblehelp.Options{},
				)
				if err != nil {
					t.Fatalf("native=%v animated=%v modal=%v: %v", native, animated, modal, err)
				}
				if len(diagnostics) != 0 {
					t.Fatalf("unsupported keys: %v", diagnostics)
				}
				labels := map[string]bool{}
				for _, action := range snapshot.Actions {
					labels[action.Label] = action.Enabled
				}
				for _, label := range []string{
					"Next renderer", "ntpicture Kitty", "Tea Kitty",
					"Half-blocks", "Backdrop", "Keep screen & quit", "Quit",
				} {
					if !labels[label] {
						t.Fatalf("missing %q for native=%v animated=%v modal=%v", label, native, animated, modal)
					}
				}
				if labels["Tea iTerm2"] != native || labels["Tea Sixel"] != native {
					t.Fatalf("native gating mismatch for native=%v: %v", native, labels)
				}
				if labels["Pause"] != animated {
					t.Fatalf("animated play gating mismatch for animated=%v: %v", animated, labels)
				}
				if labels["Move occluder"] != modal {
					t.Fatalf("modal movement gating mismatch for modal=%v: %v", modal, labels)
				}
			}
		}
	}
	if Protocols(true, true, true, true).Play.Help().Desc != "Play" {
		t.Fatal("paused label")
	}
}
