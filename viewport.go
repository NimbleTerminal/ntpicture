package ntpicture

import (
	"image"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Viewport selects a cell rectangle within a Picture's full SetSize dimensions.
// X/Y are source-cell offsets, not screen coordinates. The host positions the
// returned View. Out-of-bounds portions are clipped; nonpositive sizes are empty.
// A viewport does not rescale pixels, change image IDs, or release resources.
// Use SetVisible for resource/visibility policy and SetSize for image layout.
type Viewport struct{ X, Y, Width, Height int }

// SetViewport changes only View, including while a replacement is pending.
// It emits no commands, does no image preparation, and does not cancel playback.
// Subsequent frames use this viewport until ResetViewport is called.
func (p *Picture) SetViewport(v Viewport) {
	if p != nil && !p.closed {
		if !p.viewportSet || p.viewport != v {
			p.frameEpoch++
		}
		p.viewport, p.viewportSet = v, true
	}
}

func (p *Picture) ResetViewport() {
	if p != nil && !p.closed {
		if p.viewportSet {
			p.frameEpoch++
		}
		p.viewportSet = false
	}
}

// Viewport reports the active cell viewport and whether one is set.
func (p *Picture) Viewport() (Viewport, bool) {
	if p == nil || !p.viewportSet {
		return Viewport{}, false
	}
	return p.viewport, true
}

func (v Viewport) bounds(cols, rows int) image.Rectangle {
	// Clamp before adding sizes, avoiding overflow for arbitrary caller inputs.
	if cols <= 0 || rows <= 0 || v.Width <= 0 || v.Height <= 0 || v.X >= cols || v.Y >= rows {
		return image.Rectangle{}
	}
	if v.X < 0 {
		if v.X <= -v.Width {
			return image.Rectangle{}
		}
		v.Width += v.X
		v.X = 0
	}
	if v.Y < 0 {
		if v.Y <= -v.Height {
			return image.Rectangle{}
		}
		v.Height += v.Y
		v.Y = 0
	}
	return image.Rect(v.X, v.Y, v.X+min(v.Width, cols-v.X), v.Y+min(v.Height, rows-v.Y))
}

func (p *Picture) renderViewport(v Viewport) string {
	rect := v.bounds(p.cols, p.rows)
	if rect.Empty() {
		return ""
	}
	front := p.front
	if front.mode == PictureTeaImage {
		return blankCellGrid(rect.Dx(), rect.Dy())
	}
	var lines []string
	if front.mode != PictureKitty {
		lines = strings.Split(front.grid, "\n")
	}
	var out strings.Builder
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		width := max(0, min(rect.Max.X, front.cols)-rect.Min.X)
		if y >= front.rows {
			width = 0
		}
		if width > 0 {
			if front.mode == PictureKitty {
				// Explicit source row/column diacritics make a clipped grid refer to the
				// original virtual placement; no bitmap slice or new transmission is needed.
				writeKittyGridRow(&out, front.cfg.KittyID, y, rect.Min.X, rect.Min.X+width)
			} else if y < len(lines) {
				if rect.Min.X == 0 && width == front.cols {
					out.WriteString(lines[y])
				} else {
					out.WriteString(ansi.Cut(lines[y], rect.Min.X, rect.Min.X+width))
					out.WriteString("\x1b[0m")
				}
			}
		}
		out.WriteString(strings.Repeat(" ", rect.Dx()-width))
		if y+1 < rect.Max.Y {
			out.WriteByte('\n')
		}
	}
	return out.String()
}
