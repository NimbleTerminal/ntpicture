package playback

import (
	"context"
	"image"
	"image/color"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"
	picture "nimbleterminal.dev/ntpicture"
	"nimbleterminal.dev/ntpicture/animation"
)

func testTwoFramePlayer(t *testing.T, c1, c2 color.RGBA) *animation.Player {
	t.Helper()
	frame := func(c color.RGBA) *image.RGBA {
		im := image.NewRGBA(image.Rect(0, 0, 16, 16))
		for y := range 16 {
			for x := range 16 {
				im.SetRGBA(x, y, c)
			}
		}
		return im
	}
	p, err := animation.NewPlayer(&animation.Clip{
		Bounds:    image.Rect(0, 0, 16, 16),
		LoopCount: -1,
		Frames: []animation.ClipFrame{
			{Image: frame(c1), Delay: 10 * time.Millisecond},
			{Image: frame(c2), Delay: 10 * time.Millisecond},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLayersTeaImagesDisjointOverlaysAndBaseStability(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 48, 32))
	for y := range 32 {
		for x := range 48 {
			base.SetRGBA(x, y, color.RGBA{R: 30, G: 60, B: 90, A: 255})
		}
	}
	player := testTwoFramePlayer(t, color.RGBA{R: 250, A: 255}, color.RGBA{G: 250, A: 255})
	comp, err := animation.NewComposite(context.Background(), base, []animation.Region{
		{Key: "badge", Rect: image.Rect(16, 0, 32, 16), Player: player},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	var allowTicks atomic.Int32
	sess := picture.NewTerminalSession(picture.TerminalOptions{
		Kitty:        picture.KittyCapabilityUnsupported,
		SharedMemory: picture.KittyCapabilityUnsupported,
	})
	defer sess.Close()

	l := NewLayers(comp, Options{
		Wait: func(context.Context, time.Duration) bool {
			return allowTicks.Add(-1) >= 0
		},
		Picture: picture.Options{
			Session:     sess,
			AutoMode:    true,
			TeaImages:   true,
			RetireDelay: -1,
		},
	})
	defer func() { _ = l.Close() }()

	l.Pause(true)
	driveLayers(t, l, tea.Batch(l.Init(), l.SetSize(6, 2)))
	driveLayers(t, l, l.Update(tea.ImageSupportMsg{
		Protocol:   tea.ImageProtocolSixel,
		CellWidth:  8,
		CellHeight: 16,
	}))

	if l.Mode() != picture.PictureTeaImage {
		t.Fatalf("Layers.Mode() = %v, want PictureTeaImage", l.Mode())
	}
	if len(l.Layers()) != 1 {
		t.Fatalf("len(Layers()) = %d, want 1 active overlay under PictureTeaImage", len(l.Layers()))
	}

	// Place at (10, 5) with a modal occluding cell (15, 6).
	modal := image.Rect(15, 6, 16, 7)
	imgs1 := l.TeaImages(10, 5, modal)
	if len(imgs1) < 2 {
		t.Fatalf("expected base cutouts + animated overlay TeaImages, got %d", len(imgs1))
	}

	// Verify pairwise disjointness and exact coverage of the 6x2 box minus modal.
	full := image.Rect(10, 5, 16, 7)
	effectiveRect := func(im tea.Image) image.Rectangle {
		box := image.Rect(im.X, im.Y, im.X+im.Width, im.Y+im.Height)
		if im.Clip != nil {
			return box.Intersect(*im.Clip)
		}
		return box
	}
	for i := range imgs1 {
		ri := effectiveRect(imgs1[i])
		if ri.Empty() || !ri.In(full) || !ri.Intersect(modal).Empty() {
			t.Fatalf("img[%d] effective rect %v invalid", i, ri)
		}
		for j := i + 1; j < len(imgs1); j++ {
			rj := effectiveRect(imgs1[j])
			if !ri.Intersect(rj).Empty() {
				t.Fatalf("img[%d]=%v overlaps img[%d]=%v (causes Sixel/iTerm2 base flash)", i, ri, j, rj)
			}
		}
	}
	for y := full.Min.Y; y < full.Max.Y; y++ {
		for x := full.Min.X; x < full.Max.X; x++ {
			pt := image.Pt(x, y)
			want := !pt.In(modal)
			hits := 0
			for _, im := range imgs1 {
				if pt.In(effectiveRect(im)) {
					hits++
				}
			}
			if (want && hits != 1) || (!want && hits != 0) {
				t.Fatalf("cell %v: hits=%d, wantVisible=%v", pt, hits, want)
			}
		}
	}

	baseKey1 := imgs1[0].Key
	overlayKey1 := imgs1[len(imgs1)-1].Key
	if baseKey1 == overlayKey1 {
		t.Fatal("expected distinct Keys for base and overlay")
	}

	// Advance one animation tick: the static base Key MUST remain identical,
	// while the animated overlay Key advances!
	allowTicks.Store(1)
	driveLayers(t, l, l.Pause(false))
	driveLayers(t, l, l.Pause(true))
	imgs2 := l.TeaImages(10, 5, modal)
	if len(imgs2) != len(imgs1) {
		t.Fatalf("len(imgs2)=%d, want %d", len(imgs2), len(imgs1))
	}
	if imgs2[0].Key != baseKey1 {
		t.Fatalf("static base Key changed on overlay tick: %q -> %q", baseKey1, imgs2[0].Key)
	}
	if imgs2[len(imgs2)-1].Key == overlayKey1 {
		t.Fatalf("animated overlay Key did not advance: still %q", overlayKey1)
	}
	if l.Snapshot() == nil {
		t.Fatal("expected non-nil Snapshot() in PictureTeaImage mode")
	}

	// Keep preserves TeaImages and Draw on finalized Layers.
	driveLayers(t, l, l.Keep())
	if len(l.TeaImages(10, 5, modal)) != len(imgs2) {
		t.Fatal("Keep did not preserve Layers.TeaImages")
	}
}

func TestLayersDrawKittySplicesOverlayCellsAndPreservesBackground(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 32, 16))
	player := testTwoFramePlayer(t, color.RGBA{R: 200, A: 255}, color.RGBA{B: 200, A: 255})
	comp, err := animation.NewComposite(context.Background(), base, []animation.Region{
		{Key: "right", Rect: image.Rect(16, 0, 32, 16), Player: player},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	sess := picture.NewTerminalSession(picture.TerminalOptions{
		Kitty:           picture.KittyCapabilitySupported,
		SharedMemory:    picture.KittyCapabilityUnsupported,
		CellPixelWidth:  8,
		CellPixelHeight: 16,
	})
	defer sess.Close()

	l := NewLayers(comp, Options{
		Wait: func(context.Context, time.Duration) bool { return false },
		Picture: picture.Options{
			Session:     sess,
			AutoMode:    true,
			RetireDelay: -1,
		},
	})
	defer func() { _ = l.Close() }()

	l.Pause(true)
	driveLayers(t, l, tea.Batch(l.Init(), l.SetSize(4, 1)))

	bg := color.RGBA{R: 12, G: 24, B: 36, A: 255}
	scr := uv.NewScreenBuffer(6, 3)
	for y := range 3 {
		for x := range 6 {
			scr.SetCell(x, y, &uv.Cell{Content: ".", Width: 1, Style: uv.Style{Bg: bg}})
		}
	}
	l.Draw(&scr, uv.Rect(1, 1, 4, 1))

	left := scr.CellAt(1, 1)  // base cell 0
	right := scr.CellAt(3, 1) // overlay cell 0 (at base x=2..4)
	if left == nil || right == nil {
		t.Fatal("missing drawn cells")
	}
	if !strings.HasPrefix(left.Content, string(kitty.Placeholder)) || !strings.HasPrefix(right.Content, string(kitty.Placeholder)) {
		t.Fatalf("expected Kitty placeholders, got left=%q right=%q", left.Content, right.Content)
	}
	if left.Style.Bg != bg || right.Style.Bg != bg {
		t.Fatalf("expected underlying canvas Bg preserved, got left=%v right=%v", left.Style.Bg, right.Style.Bg)
	}
	if left.Style.Fg == right.Style.Fg {
		t.Fatalf("expected distinct Kitty image IDs for base and overlay, both had Fg=%v", left.Style.Fg)
	}
}
