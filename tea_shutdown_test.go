package ntpicture_test

import (
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	picture "nimbleterminal.dev/ntpicture"
	"nimbleterminal.dev/ntpicture/playback"
)

type teaImageComponent interface {
	Init() tea.Cmd
	SetMode(picture.PictureMode) tea.Cmd
	Close() tea.Cmd
	Keep() tea.Cmd
	KeepOnMainScreen() tea.Cmd
}

func TestTeaImagesConcurrentShutdown(t *testing.T) {
	// Avoid unrelated Kitty probe timers while leaving ImageProtocol on Auto.
	t.Setenv("NT_KITTY", "unsupported")
	opts := picture.Options{TeaImages: true}
	playOpts := playback.Options{Picture: opts}
	for name, newComponent := range map[string]func() teaImageComponent{
		"Picture":    func() teaImageComponent { return picture.New(opts) },
		"Controller": func() teaImageComponent { return playback.New(nil, playOpts) },
		"Layers":     func() teaImageComponent { return playback.NewLayers(nil, playOpts) },
	} {
		for method, shutdown := range map[string]func(teaImageComponent) tea.Cmd{
			"Close":            teaImageComponent.Close,
			"Keep":             teaImageComponent.Keep,
			"KeepOnMainScreen": teaImageComponent.KeepOnMainScreen,
		} {
			t.Run(name+"/"+method, func(t *testing.T) {
				for range 16 {
					c := newComponent()
					cmds := []tea.Cmd{c.Init(), c.SetMode(picture.PictureTeaImage), c.SetMode(picture.PictureAuto)}
					late := c.SetMode(picture.PictureTeaImage)
					var group sync.WaitGroup
					// Like Bubble Tea, dispatch nested batch commands independently.
					var dispatch func(tea.Cmd)
					dispatch = func(cmd tea.Cmd) {
						group.Go(func() {
							if batch, ok := cmd().(tea.BatchMsg); ok {
								for _, child := range batch {
									dispatch(child)
								}
							}
						})
					}
					for i, cmd := range cmds {
						if cmd == nil {
							t.Fatalf("missing command %d", i)
						}
						dispatch(cmd)
					}
					shutdown(c)
					group.Wait()
					if late == nil || late() != nil {
						t.Fatal("expected a queued image support request to be cancelled")
					}
				}
			})
		}
	}
}
