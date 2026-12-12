// Package demohelp shares the examples' terminal help with booba action buttons.
package demohelp

import (
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/booba"
	"nimbleterminal.dev/booba/actions"
	"nimbleterminal.dev/booba/actions/bubblehelp"
)

type Keys struct {
	Quit, Up, Down, Left, Right, Toggle key.Binding
	Play, Previous, Next, Restart, Keep key.Binding
	Center, Sharper, Softer             key.Binding
	NextBackend, AutoBackend            key.Binding
	Backend1, Backend2, Backend3        key.Binding
	Backend4, Backend5                  key.Binding
	Scene, Modal, MoveModal, Backdrop   key.Binding
	animation                           bool
	grid                                bool
	framebuffer                         bool
	scroll                              bool
	protocols                           bool
}

func New(grid, kitty bool) Keys {
	binding := func(label string, keys ...string) key.Binding {
		return key.NewBinding(key.WithKeys(keys...), key.WithHelp(keys[0], label))
	}
	k := Keys{
		Quit: binding("Quit", "q", "ctrl+c"),
		Up:   binding("Up", "up", "w", "k"), Down: binding("Down", "down", "s", "j"),
		Left: binding("Left", "left", "a", "h"), Right: binding("Right", "right", "d", "l"),
		Toggle: binding("Glyph / Kitty", "g"), grid: grid,
	}
	k.Toggle.SetEnabled(kitty)
	return k
}
func Animation(paused bool) Keys {
	k := New(false, false)
	k.animation = true
	label := "Pause"
	if paused {
		label = "Play"
	}
	k.Play = key.NewBinding(key.WithKeys("space"), key.WithHelp("space", label))
	k.Previous = key.NewBinding(key.WithKeys(","), key.WithHelp(",", "Previous frame"))
	k.Next = key.NewBinding(key.WithKeys("."), key.WithHelp(".", "Next frame"))
	k.Restart = key.NewBinding(key.WithKeys("home"), key.WithHelp("home", "First frame"))
	k.Keep = key.NewBinding(key.WithKeys("Q"), key.WithHelp("Q", "Keep screen & quit"))
	return k
}

// Scroll describes the scrolling mixed-image document demo. Up/Down scroll the
// document, Space pauses/resumes visible animations, Home jumps to the top,
// g toggles glyph/Kitty once Kitty support is confirmed, Q keeps the visible
// layout on the main screen, and q clears and quits.
func Scroll(paused, kitty bool) Keys {
	k := New(false, kitty)
	k.scroll = true
	label := "Pause"
	if paused {
		label = "Play"
	}
	k.Play = key.NewBinding(key.WithKeys("space"), key.WithHelp("space", label))
	k.Restart = key.NewBinding(key.WithKeys("home"), key.WithHelp("home", "Top"))
	k.Keep = key.NewBinding(key.WithKeys("Q"), key.WithHelp("Q", "Keep screen & quit"))
	return k
}

// Framebuffer describes the continuously rendered demo. Movement keys pan the
// viewport. Resolution keys apply only while Kitty is selected, because glyph
// output stays at two pixel rows per cell; the rendering toggle is advertised
// only after Kitty support is confirmed.
func Framebuffer(paused, kitty, kittyMode bool) Keys {
	k := New(true, kitty)
	k.grid = false
	k.framebuffer = true
	label := "Pause"
	if paused {
		label = "Play"
	}
	k.Play = key.NewBinding(key.WithKeys("space"), key.WithHelp("space", label))
	k.Center = key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "Center view"))
	k.Sharper = key.NewBinding(key.WithKeys("]"), key.WithHelp("]", "Higher resolution"))
	k.Softer = key.NewBinding(key.WithKeys("["), key.WithHelp("[", "Lower resolution"))
	k.Sharper.SetEnabled(kittyMode)
	k.Softer.SetEnabled(kittyMode)
	k.Keep = key.NewBinding(key.WithKeys("Q"), key.WithHelp("Q", "Keep screen & quit"))
	return k
}

// Protocols describes the Bubble Tea rendering & compositing showcase. In WASM
// (native == false), Sixel and iTerm2 protocol switches are disabled because
// ntwebterm renders Kitty graphics and half-blocks.
func Protocols(native, animated, paused, modal bool) Keys {
	k := New(false, false)
	k.protocols = true
	playLabel := "Pause"
	if paused {
		playLabel = "Play"
	}
	sceneLabel := "Animated layers"
	if animated {
		sceneLabel = "Still image"
	}
	modalLabel := "Show occluder"
	if modal {
		modalLabel = "Hide occluder"
	}
	k.NextBackend = key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "Next renderer"))
	k.AutoBackend = key.NewBinding(key.WithKeys("0"), key.WithHelp("0", "Auto"))
	k.Backend1 = key.NewBinding(key.WithKeys("1"), key.WithHelp("1", "ntpicture Kitty"))
	k.Backend2 = key.NewBinding(key.WithKeys("2"), key.WithHelp("2", "Tea Kitty"))
	k.Backend3 = key.NewBinding(key.WithKeys("3"), key.WithHelp("3", "Tea iTerm2"))
	k.Backend4 = key.NewBinding(key.WithKeys("4"), key.WithHelp("4", "Tea Sixel"))
	k.Backend5 = key.NewBinding(key.WithKeys("5"), key.WithHelp("5", "Half-blocks"))
	k.Backend3.SetEnabled(native)
	k.Backend4.SetEnabled(native)
	k.Scene = key.NewBinding(key.WithKeys("l"), key.WithHelp("l", sceneLabel))
	k.Modal = key.NewBinding(key.WithKeys("o"), key.WithHelp("o", modalLabel))
	k.MoveModal = key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "Move occluder"))
	k.MoveModal.SetEnabled(modal)
	k.Backdrop = key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "Backdrop"))
	k.Play = key.NewBinding(key.WithKeys("space"), key.WithHelp("space", playLabel))
	k.Play.SetEnabled(animated)
	k.Up = key.NewBinding(key.WithKeys("up"), key.WithHelp("up", "Up"))
	k.Down = key.NewBinding(key.WithKeys("down"), key.WithHelp("down", "Down"))
	k.Left = key.NewBinding(key.WithKeys("left"), key.WithHelp("left", "Left"))
	k.Right = key.NewBinding(key.WithKeys("right"), key.WithHelp("right", "Right"))
	k.Up.SetEnabled(modal)
	k.Down.SetEnabled(modal)
	k.Left.SetEnabled(modal)
	k.Right.SetEnabled(modal)
	k.Keep = key.NewBinding(key.WithKeys("Q"), key.WithHelp("Q", "Keep screen & quit"))
	return k
}
func (k Keys) ShortHelp() []key.Binding {
	if k.protocols {
		return []key.Binding{
			k.NextBackend, k.Backend1, k.Backend2, k.Backend3, k.Backend4, k.Backend5,
			k.Scene, k.Modal, k.MoveModal, k.Backdrop, k.Play, k.Keep,
		}
	}
	if k.animation {
		return []key.Binding{k.Play, k.Previous, k.Next, k.Restart, k.Keep}
	}
	if k.scroll {
		return []key.Binding{k.Play, k.Up, k.Down, k.Restart, k.Toggle, k.Keep}
	}
	if k.framebuffer {
		return []key.Binding{k.Play, k.Up, k.Down, k.Left, k.Right, k.Center, k.Softer, k.Sharper, k.Toggle, k.Keep}
	}
	if k.grid {
		return []key.Binding{k.Up, k.Down, k.Left, k.Right, k.Toggle}
	}
	return []key.Binding{k.Quit}
}
func (k Keys) FullHelp() [][]key.Binding {
	if k.protocols {
		return [][]key.Binding{
			k.ShortHelp(),
			{k.Quit},
		}
	}
	if k.grid || k.animation || k.framebuffer || k.scroll {
		return [][]key.Binding{k.ShortHelp(), {k.Quit}}
	}
	return [][]key.Binding{{k.Quit}}
}
func (k Keys) View() string {
	h := help.New()
	if k.animation || k.framebuffer || k.scroll {
		// Compact terminal labels; browser buttons retain the full descriptions.
		for binding, label := range map[*key.Binding]string{
			&k.Previous: "Prev", &k.Next: "Next", &k.Restart: "First", &k.Keep: "Keep screen",
			&k.Center: "Center", &k.Softer: "Res-", &k.Sharper: "Res+",
		} {
			if k.scroll && binding == &k.Restart {
				binding.SetHelp(binding.Help().Key, "Top")
				continue
			}
			binding.SetHelp(binding.Help().Key, label)
		}
	}
	// Keep quit visible in the terminal even when the browser puts it under More.
	bindings := k.ShortHelp()
	if k.framebuffer {
		// One pan entry keeps the terminal help to a single row.
		pan := key.NewBinding(key.WithKeys("up", "down", "left", "right"), key.WithHelp("arrows", "Pan"))
		bindings = []key.Binding{k.Play, pan, k.Center, k.Softer, k.Sharper, k.Toggle, k.Keep}
	}
	if k.protocols {
		pick := key.NewBinding(key.WithKeys("p", "1", "2", "3", "4", "5", "0"), key.WithHelp("0-5/p", "Mode"))
		scene := key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "Layers"))
		modal := key.NewBinding(key.WithKeys("o", "m"), key.WithHelp("o/m", "Modal"))
		backdrop := key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "Bg"))
		keep := key.NewBinding(key.WithKeys("Q"), key.WithHelp("Q", "Keep"))
		bindings = []key.Binding{pick, scene, modal, backdrop, k.Play, keep, k.Quit}
		return h.ShortHelpView(bindings)
	}
	if k.grid || k.animation || k.framebuffer || k.scroll {
		bindings = append(bindings, k.Quit)
	}
	return h.ShortHelpView(bindings)
}

type Model interface {
	tea.Model
	HelpKeys() Keys
}

func Run(m Model, title string) error {
	return RunWithOptions(m, title)
}

func RunWithOptions(m Model, title string, opts ...tea.ProgramOption) error {
	wrapped, err := bubblehelp.NewModel(m, func(inner tea.Model) bubblehelp.Description {
		return bubblehelp.Description{
			Context: strings.ReplaceAll(strings.ToLower(title), " ", "-"), Keys: inner.(Model).HelpKeys(),
			Status: actions.ProgramStatus{App: "ntpicture", Summary: title},
		}
	}, bubblehelp.ModelOptions{Adapter: bubblehelp.Options{Customize: func(_ key.Binding, a *actions.Action) error {
		first := 0
		a.Preferred = &first
		return nil
	}}, OnError: func(err error) { fmt.Fprintln(os.Stderr, err) }})
	if err != nil {
		return err
	}
	return booba.Run(wrapped, opts...)
}
