package playback

import (
	"image"
	"slices"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	picture "nimbleterminal.dev/ntpicture"
)

var _ uv.Drawable = (*Layers)(nil)

type keptLayerOverlay struct {
	cells image.Rectangle
	ctrl  *Controller
}

type clippedScreen struct {
	uv.Screen
	bounds uv.Rectangle
}

func (c clippedScreen) Bounds() uv.Rectangle {
	return c.bounds
}

func (c clippedScreen) SetCell(x, y int, cell *uv.Cell) {
	if image.Pt(x, y).In(c.bounds) {
		c.Screen.SetCell(x, y, cell)
	}
}

func (l *Layers) activeOverlaySlices() (cols, rows int, rect image.Rectangle, dispMode picture.PictureMode, overlays []keptLayerOverlay, ok bool) {
	if l == nil {
		return 0, 0, image.Rectangle{}, picture.PictureGlyph, nil, false
	}
	baseMode, baseOK := l.base.DisplayedMode()
	if !baseOK {
		return 0, 0, image.Rectangle{}, picture.PictureGlyph, nil, false
	}
	if l.closed {
		if !l.kept || l.keptCols <= 0 || l.keptRows <= 0 {
			return 0, 0, image.Rectangle{}, picture.PictureGlyph, nil, false
		}
		cols, rows = l.keptCols, l.keptRows
		rect = image.Rect(0, 0, cols, rows)
		if l.keptViewportOn {
			rect = viewportBounds(l.keptViewport, cols, rows)
		}
		if rect.Empty() {
			return 0, 0, image.Rectangle{}, picture.PictureGlyph, nil, false
		}
		if usesOverlays(baseMode) {
			for _, o := range l.keptOverlays {
				if om, ok := o.ctrl.DisplayedMode(); ok && om == baseMode {
					overlays = append(overlays, o)
				}
			}
		}
		return cols, rows, rect, baseMode, overlays, true
	}
	if !l.visible || l.cols <= 0 || l.rows <= 0 {
		return 0, 0, image.Rectangle{}, picture.PictureGlyph, nil, false
	}
	cols, rows = l.cols, l.rows
	rect = image.Rect(0, 0, cols, rows)
	if l.viewportOn {
		rect = viewportBounds(l.viewport, cols, rows)
	}
	if rect.Empty() {
		return 0, 0, image.Rectangle{}, picture.PictureGlyph, nil, false
	}
	if usesOverlays(baseMode) && l.layoutGen > 0 {
		if l.retainedLayout == l.presentedLayout && l.cols == l.retainedCols && l.rows == l.retainedRows {
			for _, o := range l.retainedOverlays {
				if o.presented() {
					if om, ok := o.ctrl.DisplayedMode(); ok && om == baseMode {
						overlays = append(overlays, keptLayerOverlay{cells: o.cells, ctrl: o.ctrl})
					}
				}
			}
		}
		if l.presentedLayout == l.layoutGen && !l.basePending {
			for _, o := range l.overlays {
				if o.presented() {
					if om, ok := o.ctrl.DisplayedMode(); ok && om == baseMode {
						overlays = append(overlays, keptLayerOverlay{cells: o.cells, ctrl: o.ctrl})
					}
				}
			}
		}
	}
	return cols, rows, rect, baseMode, overlays, true
}

// Draw renders the composed layered view directly onto scr within area,
// implementing [uv.Drawable]. Under PictureKitty it draws the base placeholder
// grid and overwrites each presented animated overlay window while preserving
// destination cell backgrounds. Under PictureGlyph it blends half-block cells,
// and under PictureTeaImage it clears foreground text while preserving cell
// backgrounds beneath tea.View.Images overlays.
func (l *Layers) Draw(scr uv.Screen, area uv.Rectangle) {
	if scr == nil || area.Empty() {
		return
	}
	cols, rows, rect, dispMode, overlays, ok := l.activeOverlaySlices()
	if !ok {
		return
	}
	target := area.Intersect(scr.Bounds())
	target.Max.X = min(target.Max.X, area.Min.X+rect.Dx())
	target.Max.Y = min(target.Max.Y, area.Min.Y+rect.Dy())
	if target.Empty() {
		return
	}
	clipped := clippedScreen{Screen: scr, bounds: target}
	baseOrigin := image.Pt(area.Min.X-rect.Min.X, area.Min.Y-rect.Min.Y)
	l.base.Draw(clipped, image.Rect(baseOrigin.X, baseOrigin.Y, baseOrigin.X+cols, baseOrigin.Y+rows))
	if dispMode == picture.PictureKitty {
		for _, o := range overlays {
			overOrigin := baseOrigin.Add(o.cells.Min)
			o.ctrl.Draw(clipped, image.Rect(overOrigin.X, overOrigin.Y, overOrigin.X+o.cells.Dx(), overOrigin.Y+o.cells.Dy()))
		}
	}
}

// TeaImages returns non-overlapping Bubble Tea overlay descriptors for
// tea.View.Images when the layered component's currently displayed placement is
// in PictureTeaImage mode, positioned so the visible cell view starts at (x, y)
// in view coordinates.
// The static base image is clipped around each presented animated overlay
// window (and any caller-supplied occluders) so overlay frame updates never
// overlap or force Bubble Tea's renderer to erase and redraw the base image.
func (l *Layers) TeaImages(x, y int, occluders ...image.Rectangle) []tea.Image {
	cols, rows, rect, dispMode, overlays, ok := l.activeOverlaySlices()
	if !ok || dispMode != picture.PictureTeaImage {
		return nil
	}
	visScreen := image.Rect(x, y, x+rect.Dx(), y+rect.Dy())
	baseOrigin := image.Pt(x-rect.Min.X, y-rect.Min.Y)
	activeOccluders := slices.Clone(occluders)

	overlayGroups := make([][]tea.Image, len(overlays))
	for i := len(overlays) - 1; i >= 0; i-- {
		o := overlays[i]
		overBox := o.cells.Add(baseOrigin)
		overVis := overBox.Intersect(visScreen)
		if overVis.Empty() {
			continue
		}
		occ := append(viewportOccluders(overBox, visScreen), activeOccluders...)
		imgs := o.ctrl.TeaImages(overBox.Min.X, overBox.Min.Y, occ...)
		if len(imgs) > 0 {
			overlayGroups[i] = imgs
			activeOccluders = append(activeOccluders, overVis)
		}
	}

	baseBox := image.Rect(baseOrigin.X, baseOrigin.Y, baseOrigin.X+cols, baseOrigin.Y+rows)
	baseOcc := append(viewportOccluders(baseBox, visScreen), activeOccluders...)
	out := l.base.TeaImages(baseOrigin.X, baseOrigin.Y, baseOcc...)
	for _, grp := range overlayGroups {
		out = append(out, grp...)
	}
	return out
}

func viewportOccluders(box, vis image.Rectangle) []image.Rectangle {
	var out []image.Rectangle
	if vis.Min.Y > box.Min.Y {
		out = append(out, image.Rect(box.Min.X, box.Min.Y, box.Max.X, min(box.Max.Y, vis.Min.Y)))
	}
	if vis.Max.Y < box.Max.Y {
		out = append(out, image.Rect(box.Min.X, max(box.Min.Y, vis.Max.Y), box.Max.X, box.Max.Y))
	}
	topY := max(box.Min.Y, vis.Min.Y)
	botY := min(box.Max.Y, vis.Max.Y)
	if topY < botY {
		if vis.Min.X > box.Min.X {
			out = append(out, image.Rect(box.Min.X, topY, min(box.Max.X, vis.Min.X), botY))
		}
		if vis.Max.X < box.Max.X {
			out = append(out, image.Rect(max(box.Min.X, vis.Max.X), topY, box.Max.X, botY))
		}
	}
	return out
}
