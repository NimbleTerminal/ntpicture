package main

import (
	"context"
	"image"
	"image/color"
	"math"
	"time"

	"nimbleterminal.dev/ntpicture/animation"
)

// buildShowcaseStill generates a transparent-perimeter optical test card that
// highlights differences across Kitty, iTerm2, Sixel, and half-block renderers:
//   - fully transparent outer corners and a semi-transparent glass halo so
//     underlying cell Style.Bg colors show through;
//   - a continuous 24-bit chromatic wheel that reveals Sixel palette quantization
//     versus truecolor Kitty and iTerm2;
//   - fine 1px/2px resolution bars and concentric rings that contrast pixel
//     graphics with 1x2-per-cell half-blocks.
func buildShowcaseStill(w, h int) *image.RGBA {
	w, h = max(64, w), max(48, h)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w)*0.5, float64(h)*0.5
	rx, ry := float64(w)*0.47, float64(h)*0.45

	for y := range h {
		ny := (float64(y) + 0.5 - cy) / ry
		for x := range w {
			nx := (float64(x) + 0.5 - cx) / rx
			// Rounded superellipse envelope so corners remain transparent.
			d := math.Pow(math.Abs(nx), 3.2) + math.Pow(math.Abs(ny), 3.2)
			if d > 1.0 {
				continue
			}
			// Outer semi-transparent glass rim (0.82 < d <= 1.0).
			if d > 0.82 {
				t := (1.0 - d) / 0.18
				alpha := uint8(math.Round(40 + 135*t))
				// Premultiplied RGBA glass tint.
				r := uint8(math.Round(float64(90) * float64(alpha) / 255))
				g := uint8(math.Round(float64(175) * float64(alpha) / 255))
				b := uint8(math.Round(float64(235) * float64(alpha) / 255))
				img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: alpha})
				continue
			}

			// Interior dark studio surface with subtle vignette.
			rad := math.Hypot(nx, ny)
			ang := math.Atan2(ny, nx)

			// Central transparent pinhole (rad < 0.11) + glass inner ring (rad < 0.17)
			// so cell background colors also shine through the center of the image.
			if rad < 0.11 {
				continue
			}
			if rad < 0.17 {
				alpha := uint8(130)
				img.SetRGBA(x, y, color.RGBA{R: 110, G: 95, B: 45, A: alpha})
				continue
			}

			// Chromatic prism ring (0.17 <= rad <= 0.56).
			if rad <= 0.56 {
				u := (rad - 0.17) / 0.39
				r, g, b := prismRGB(ang, u)
				// Crisp 1-pixel concentric calibration rings.
				ringDist := math.Abs(rad-0.365) * math.Min(float64(w), float64(h)) * 0.5
				if ringDist < 1.1 {
					r, g, b = 248, 250, 255
				}
				img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
				continue
			}

			// Dark instrument deck surrounding the prism ring.
			vig := 1.0 - 0.35*math.Min(1, rad)
			r := uint8(math.Round(24 * vig))
			g := uint8(math.Round(31 * vig))
			b := uint8(math.Round(48 * vig))
			if ((x/12)+(y/12))%2 == 0 {
				r += 5
				g += 6
				b += 9
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}

	// Fine resolution & sub-cell line-pair test bars along the bottom corners.
	drawResolutionBars(img, image.Rect(w/9, h*74/100, w*44/100, h*87/100))
	drawGradientStrip(img, image.Rect(w*56/100, h*74/100, w*89/100, h*87/100))
	return img
}

func prismRGB(angle, radial float64) (uint8, uint8, uint8) {
	rf := 0.5 + 0.5*math.Cos(angle)
	gf := 0.5 + 0.5*math.Cos(angle-2.0943951)
	bf := 0.5 + 0.5*math.Cos(angle+2.0943951)
	lift := 0.22 + 0.78*math.Sin(radial*math.Pi)
	clamp := func(v float64) uint8 {
		return uint8(math.Max(0, math.Min(255, math.Round(255*v))))
	}
	return clamp(0.10 + 0.88*rf*lift), clamp(0.10 + 0.88*gf*lift), clamp(0.14 + 0.86*bf*lift)
}

func drawResolutionBars(img *image.RGBA, box image.Rectangle) {
	box = box.Intersect(img.Bounds())
	if box.Dx() < 12 || box.Dy() < 6 {
		return
	}
	third := box.Dx() / 3
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			relX := x - box.Min.X
			var on bool
			switch {
			case relX < third: // 1px vertical bars
				on = relX%2 == 0
			case relX < 2*third: // 2px vertical bars
				on = (relX/2)%2 == 0
			default: // 1px diagonal hatching
				on = ((relX + (y - box.Min.Y)) % 3) == 0
			}
			if on {
				img.SetRGBA(x, y, color.RGBA{R: 235, G: 242, B: 252, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 20, G: 28, B: 44, A: 255})
			}
		}
	}
}

func drawGradientStrip(img *image.RGBA, box image.Rectangle) {
	box = box.Intersect(img.Bounds())
	if box.Dx() < 8 || box.Dy() < 4 {
		return
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		ty := float64(y-box.Min.Y) / float64(max(1, box.Dy()-1))
		for x := box.Min.X; x < box.Max.X; x++ {
			tx := float64(x-box.Min.X) / float64(max(1, box.Dx()-1))
			r := uint8(math.Round(25 + 225*tx))
			g := uint8(math.Round(190*(1-tx)*0.6 + 150*ty*0.4))
			b := uint8(math.Round(240 * (1 - 0.75*tx)))
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
}

// buildShowcaseComposite adds two cell-friendly animated regions over the
// showcase base image so playback.Layers exercises regional Kitty updates and
// non-overlapping Sixel/iTerm2 base cutouts.
func buildShowcaseComposite(base *image.RGBA) (*animation.Composite, error) {
	b := base.Bounds()
	w, h := b.Dx(), b.Dy()
	badgeW := max(24, w/6)
	badgeH := max(24, h/4)

	orbit, err := buildOrbitPlayer(badgeW, badgeH)
	if err != nil {
		return nil, err
	}
	wave, err := buildWavePlayer(badgeW, badgeH)
	if err != nil {
		return nil, err
	}

	leftRect := image.Rect(w*12/100, h*14/100, w*12/100+badgeW, h*14/100+badgeH)
	rightRect := image.Rect(w*88/100-badgeW, h*14/100, w*88/100, h*14/100+badgeH)
	return animation.NewCompositeImmutable(context.Background(), base, []animation.Region{
		{Key: "orbit", Rect: leftRect, Player: orbit},
		{Key: "wave", Rect: rightRect, Player: wave},
	}, nil)
}

func buildOrbitPlayer(w, h int) (*animation.Player, error) {
	const numFrames = 16
	frames := make([]animation.ClipFrame, numFrames)
	cx, cy := float64(w)*0.5, float64(h)*0.5
	radius := math.Min(cx, cy) * 0.62

	for i := range numFrames {
		im := image.NewRGBA(image.Rect(0, 0, w, h))
		theta := float64(i) * 2 * math.Pi / numFrames
		bx := cx + radius*math.Cos(theta)
		by := cy + radius*math.Sin(theta)
		tx := cx + radius*math.Cos(theta-0.55)
		ty := cy + radius*math.Sin(theta-0.55)

		for y := range h {
			for x := range w {
				px, py := float64(x)+0.5, float64(y)+0.5
				// Dark panel fill with border.
				if x == 0 || y == 0 || x == w-1 || y == h-1 {
					im.SetRGBA(x, y, color.RGBA{R: 84, G: 166, B: 232, A: 255})
					continue
				}
				bg := color.RGBA{R: 16, G: 24, B: 38, A: 255}
				ring := math.Abs(math.Hypot(px-cx, py-cy) - radius)
				if ring < 1.3 {
					bg = color.RGBA{R: 46, G: 76, B: 112, A: 255}
				}
				d1 := math.Hypot(px-bx, py-by)
				d2 := math.Hypot(px-tx, py-ty)
				switch {
				case d1 < math.Min(cx, cy)*0.24:
					im.SetRGBA(x, y, color.RGBA{R: 255, G: 224, B: 96, A: 255})
				case d1 < math.Min(cx, cy)*0.36:
					im.SetRGBA(x, y, color.RGBA{R: 242, G: 138, B: 52, A: 255})
				case d2 < math.Min(cx, cy)*0.18:
					im.SetRGBA(x, y, color.RGBA{R: 120, G: 196, B: 250, A: 255})
				default:
					im.SetRGBA(x, y, bg)
				}
			}
		}
		frames[i] = animation.ClipFrame{Image: im, Delay: 75 * time.Millisecond}
	}
	return animation.NewPlayer(&animation.Clip{
		Bounds:    image.Rect(0, 0, w, h),
		LoopCount: -1,
		Frames:    frames,
	})
}

func buildWavePlayer(w, h int) (*animation.Player, error) {
	const (
		numFrames = 16
		bars      = 6
	)
	frames := make([]animation.ClipFrame, numFrames)
	for i := range numFrames {
		im := image.NewRGBA(image.Rect(0, 0, w, h))
		phase := float64(i) * 2 * math.Pi / numFrames
		for y := range h {
			for x := range w {
				if x == 0 || y == 0 || x == w-1 || y == h-1 {
					im.SetRGBA(x, y, color.RGBA{R: 224, G: 132, B: 88, A: 255})
					continue
				}
				im.SetRGBA(x, y, color.RGBA{R: 18, G: 22, B: 36, A: 255})
			}
		}
		innerW := max(bars, w-6)
		barStep := innerW / bars
		for b := range bars {
			amp := 0.22 + 0.68*(0.5+0.5*math.Sin(phase+float64(b)*0.85))
			barH := int(math.Round(amp * float64(h-6)))
			x0 := 3 + b*barStep
			x1 := min(w-3, x0+max(2, barStep-2))
			y0 := max(3, h-3-barH)
			c := color.RGBA{
				R: uint8(90 + b*26),
				G: uint8(215 - b*16),
				B: uint8(155 + b*14),
				A: 255,
			}
			for y := y0; y < h-3; y++ {
				for x := x0; x < x1; x++ {
					im.SetRGBA(x, y, c)
				}
			}
		}
		frames[i] = animation.ClipFrame{Image: im, Delay: 75 * time.Millisecond}
	}
	return animation.NewPlayer(&animation.Clip{
		Bounds:    image.Rect(0, 0, w, h),
		LoopCount: -1,
		Frames:    frames,
	})
}
