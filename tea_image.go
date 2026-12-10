package ntpicture

import (
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// SubtractRects returns pairwise-disjoint non-empty rectangles covering the
// cells of base that are not covered by any rectangle in occluders. Inputs are
// canonicalized before subtraction; an empty or fully occluded base returns nil.
//
// Compositors can use SubtractRects (or pass occluders directly to
// [Picture.TeaImages]) to clip Sixel and iTerm2 overlays around higher-Z UI
// layers such as modal dialogs or floating panels.
func SubtractRects(base image.Rectangle, occluders ...image.Rectangle) []image.Rectangle {
	base = base.Canon()
	if base.Empty() {
		return nil
	}
	rects := []image.Rectangle{base}
	var next []image.Rectangle
	for _, occ := range occluders {
		occ = occ.Canon()
		if occ.Empty() {
			continue
		}
		next = next[:0]
		for _, r := range rects {
			inter := r.Intersect(occ)
			if inter.Empty() {
				next = append(next, r)
				continue
			}
			if inter.Min.Y > r.Min.Y {
				next = append(next, image.Rect(r.Min.X, r.Min.Y, r.Max.X, inter.Min.Y))
			}
			if inter.Max.Y < r.Max.Y {
				next = append(next, image.Rect(r.Min.X, inter.Max.Y, r.Max.X, r.Max.Y))
			}
			if inter.Min.X > r.Min.X {
				next = append(next, image.Rect(r.Min.X, inter.Min.Y, inter.Min.X, inter.Max.Y))
			}
			if inter.Max.X < r.Max.X {
				next = append(next, image.Rect(inter.Max.X, inter.Min.Y, r.Max.X, inter.Max.Y))
			}
		}
		rects = append(rects[:0], next...)
		if len(rects) == 0 {
			return nil
		}
	}
	return rects
}

// TeaImages returns the Bubble Tea overlay descriptors for tea.View.Images when
// the picture is in PictureTeaImage mode, positioned so the picture's visible
// cell view starts at (x, y) in view coordinates. Optional occluders (also in
// view coordinates) cut non-overlapping Clip regions around higher-Z UI layers
// such as dialogs; Bubble Tea uploads/encodes the shared picture once across
// all clipped slices.
//
// In PictureKitty and PictureGlyph modes, images are rendered in the cell plane
// by [Picture.View] or [Picture.Draw], so TeaImages returns nil.
func (p *Picture) TeaImages(x, y int, occluders ...image.Rectangle) []tea.Image {
	disp, rect, ok := p.activeDisplay()
	if !ok || disp.mode != PictureTeaImage || disp.prepared == nil {
		return nil
	}
	return teaImagesForDisplay(disp, rect, x, y, occluders...)
}

func teaImagesForDisplay(disp displayPlacement, rect image.Rectangle, x, y int, occluders ...image.Rectangle) []tea.Image {
	visW := max(0, min(rect.Max.X, disp.cols)-rect.Min.X)
	visH := max(0, min(rect.Max.Y, disp.rows)-rect.Min.Y)
	if visW <= 0 || visH <= 0 {
		return nil
	}
	boxX := x - rect.Min.X
	boxY := y - rect.Min.Y
	box := image.Rect(boxX, boxY, boxX+disp.cols, boxY+disp.rows)
	vis := image.Rect(x, y, x+visW, y+visH)
	clips := SubtractRects(vis, occluders...)
	if len(clips) == 0 {
		return nil
	}
	if len(clips) == 1 && clips[0] == box {
		return []tea.Image{{
			Image:  disp.prepared,
			Key:    disp.teaKey,
			X:      boxX,
			Y:      boxY,
			Width:  disp.cols,
			Height: disp.rows,
			Fit:    tea.FitStretch,
		}}
	}
	out := make([]tea.Image, len(clips))
	for i, c := range clips {
		clip := c
		out[i] = tea.Image{
			Image:  disp.prepared,
			Key:    disp.teaKey,
			X:      boxX,
			Y:      boxY,
			Width:  disp.cols,
			Height: disp.rows,
			Fit:    tea.FitStretch,
			Clip:   &clip,
		}
	}
	return out
}

func blankCellGrid(cols, rows int) string {
	if cols <= 0 || rows <= 0 {
		return ""
	}
	row := strings.Repeat(" ", cols)
	if rows == 1 {
		return row
	}
	var sb strings.Builder
	sb.Grow(cols*rows + rows - 1)
	for y := range rows {
		if y > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(row)
	}
	return sb.String()
}
