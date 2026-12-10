package ntpicture

import (
	"image"
	"image/color"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"
	"nimbleterminal.dev/ntpicture/internal/imageview"
)

var _ uv.Drawable = (*Picture)(nil)

type displayPlacement struct {
	mode       PictureMode
	background color.Color
	kittyID    int
	cols, rows int
	prepared   image.Image
	teaKey     string
}

type keptPlacement struct {
	displayPlacement
	layoutCols, layoutRows int
	viewport               Viewport
	viewportSet            bool
}

func (p *Picture) activeDisplay() (displayPlacement, image.Rectangle, bool) {
	if p == nil {
		return displayPlacement{}, image.Rectangle{}, false
	}
	if p.closed {
		if p.keptFront == nil {
			return displayPlacement{}, image.Rectangle{}, false
		}
		kf := p.keptFront
		rect := image.Rect(0, 0, kf.layoutCols, kf.layoutRows)
		if kf.viewportSet {
			rect = kf.viewport.bounds(kf.layoutCols, kf.layoutRows)
		}
		if rect.Empty() {
			return displayPlacement{}, image.Rectangle{}, false
		}
		return kf.displayPlacement, rect, true
	}
	if !p.visible || p.front == nil || p.cols <= 0 || p.rows <= 0 {
		return displayPlacement{}, image.Rectangle{}, false
	}
	rect := image.Rect(0, 0, p.cols, p.rows)
	if p.viewportSet {
		rect = p.viewport.bounds(p.cols, p.rows)
	}
	if rect.Empty() {
		return displayPlacement{}, image.Rectangle{}, false
	}
	f := p.front
	return displayPlacement{
		mode:       f.mode,
		background: f.cfg.Background,
		kittyID:    f.cfg.KittyID,
		cols:       f.cols,
		rows:       f.rows,
		prepared:   f.prepared,
		teaKey:     f.teaKey,
	}, rect, true
}

// Draw renders the picture's committed cell view directly onto scr within area,
// implementing [uv.Drawable] for cell-buffer compositors such as lipgloss.Canvas.
//
// Under PictureKitty it writes Unicode placeholder cells carrying the Kitty
// image ID as their 24-bit RGB foreground while preserving each destination
// cell's existing background color. Under PictureGlyph it blends half-block
// pixels over each destination cell's existing background color when present.
// Under PictureTeaImage it clears foreground text in the visible footprint
// while preserving destination cell backgrounds so tea.View.Images overlays
// show the underlying canvas background through transparent pixels.
func (p *Picture) Draw(scr uv.Screen, area uv.Rectangle) {
	if scr == nil || area.Empty() {
		return
	}
	disp, rect, ok := p.activeDisplay()
	if !ok {
		return
	}
	drawPlacement(scr, area, disp, rect)
}

func drawPlacement(scr uv.Screen, area uv.Rectangle, disp displayPlacement, rect image.Rectangle) {
	clip := area.Intersect(scr.Bounds())
	if clip.Empty() {
		return
	}
	maxX := min(clip.Max.X, area.Min.X+rect.Dx())
	maxY := min(clip.Max.Y, area.Min.Y+rect.Dy())
	startX := max(clip.Min.X, area.Min.X)
	startY := max(clip.Min.Y, area.Min.Y)
	if startX >= maxX || startY >= maxY {
		return
	}

	switch disp.mode {
	case PictureKitty:
		fg := color.RGBA{
			R: uint8((disp.kittyID >> 16) & 0xff),
			G: uint8((disp.kittyID >> 8) & 0xff),
			B: uint8(disp.kittyID & 0xff),
			A: 0xff,
		}
		for dstY := startY; dstY < maxY; dstY++ {
			srcY := rect.Min.Y + (dstY - area.Min.Y)
			rowDia := kitty.Diacritic(srcY)
			for dstX := startX; dstX < maxX; dstX++ {
				srcX := rect.Min.X + (dstX - area.Min.X)
				bg := screenCellBg(scr, dstX, dstY)
				if srcX < disp.cols && srcY < disp.rows {
					scr.SetCell(dstX, dstY, &uv.Cell{
						Content: string([]rune{kitty.Placeholder, rowDia, kitty.Diacritic(srcX)}),
						Width:   1,
						Style:   uv.Style{Fg: fg, Bg: bg},
					})
				} else {
					scr.SetCell(dstX, dstY, &uv.Cell{
						Content: " ",
						Width:   1,
						Style:   uv.Style{Bg: bg},
					})
				}
			}
		}

	case PictureTeaImage:
		for dstY := startY; dstY < maxY; dstY++ {
			for dstX := startX; dstX < maxX; dstX++ {
				bg := screenCellBg(scr, dstX, dstY)
				scr.SetCell(dstX, dstY, &uv.Cell{
					Content: " ",
					Width:   1,
					Style:   uv.Style{Bg: bg},
				})
			}
		}

	default: // PictureGlyph
		src := imageview.Unwrap(disp.prepared)
		if src == nil {
			return
		}
		sb := src.Bounds()
		rgba, isRGBA := src.(*image.RGBA)
		transparentCfgBg := bgIsTransparent(disp.background)
		for dstY := startY; dstY < maxY; dstY++ {
			srcY := rect.Min.Y + (dstY - area.Min.Y)
			for dstX := startX; dstX < maxX; dstX++ {
				srcX := rect.Min.X + (dstX - area.Min.X)
				bg := screenCellBg(scr, dstX, dstY)
				if srcX >= disp.cols || srcY >= disp.rows || sb.Min.X+srcX >= sb.Max.X || sb.Min.Y+2*srcY+1 >= sb.Max.Y {
					scr.SetCell(dstX, dstY, &uv.Cell{
						Content: " ",
						Width:   1,
						Style:   uv.Style{Bg: bg},
					})
					continue
				}
				var topR, topG, topB, topA uint32
				var botR, botG, botB, botA uint32
				px, py := sb.Min.X+srcX, sb.Min.Y+2*srcY
				if isRGBA {
					i := rgba.PixOffset(px, py)
					j := i + rgba.Stride
					topR, topG, topB, topA = uint32(rgba.Pix[i])*0x101, uint32(rgba.Pix[i+1])*0x101, uint32(rgba.Pix[i+2])*0x101, uint32(rgba.Pix[i+3])*0x101
					botR, botG, botB, botA = uint32(rgba.Pix[j])*0x101, uint32(rgba.Pix[j+1])*0x101, uint32(rgba.Pix[j+2])*0x101, uint32(rgba.Pix[j+3])*0x101
				} else {
					topR, topG, topB, topA = src.At(px, py).RGBA()
					botR, botG, botB, botA = src.At(px, py+1).RGBA()
				}
				cell := glyphScreenCell(topR, topG, topB, topA, botR, botG, botB, botA, bg, transparentCfgBg)
				scr.SetCell(dstX, dstY, &cell)
			}
		}
	}
}

func screenCellBg(scr uv.Screen, x, y int) color.Color {
	if c := scr.CellAt(x, y); c != nil {
		return c.Style.Bg
	}
	return nil
}

// glyphScreenCell builds one half-block uv.Cell from premultiplied 16-bit RGBA
// upper and lower pixels, compositing over an underlying canvas cell background
// when present.
func glyphScreenCell(topR, topG, topB, topA, botR, botG, botB, botA uint32, bg color.Color, transparentCfgBg bool) uv.Cell {
	if bg != nil {
		if topA == 0 && botA == 0 {
			return uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: bg}}
		}
		br, bgG, bb, _ := bg.RGBA()
		top := blendPremulOver16(topR, topG, topB, topA, br, bgG, bb)
		bot := blendPremulOver16(botR, botG, botB, botA, br, bgG, bb)
		return uv.Cell{Content: "▄", Width: 1, Style: uv.Style{Bg: top, Fg: bot}}
	}
	if transparentCfgBg {
		switch {
		case topA == 0 && botA == 0:
			return uv.Cell{Content: " ", Width: 1}
		case topA > 0 && botA == 0:
			return uv.Cell{
				Content: "▀",
				Width:   1,
				Style:   uv.Style{Fg: color.RGBA{R: uint8(topR >> 8), G: uint8(topG >> 8), B: uint8(topB >> 8), A: 0xff}},
			}
		case topA == 0 && botA > 0:
			return uv.Cell{
				Content: "▄",
				Width:   1,
				Style:   uv.Style{Fg: color.RGBA{R: uint8(botR >> 8), G: uint8(botG >> 8), B: uint8(botB >> 8), A: 0xff}},
			}
		}
	}
	return uv.Cell{
		Content: "▄",
		Width:   1,
		Style: uv.Style{
			Bg: color.RGBA{R: uint8(topR >> 8), G: uint8(topG >> 8), B: uint8(topB >> 8), A: 0xff},
			Fg: color.RGBA{R: uint8(botR >> 8), G: uint8(botG >> 8), B: uint8(botB >> 8), A: 0xff},
		},
	}
}

func blendPremulOver16(fgR, fgG, fgB, fgA, bgR, bgG, bgB uint32) color.RGBA {
	inv := 0xffff - min(fgA, 0xffff)
	mix := func(fg, bg uint32) uint8 {
		v := fg + (bg*inv+0x7fff)/0xffff
		return uint8(min(v, 0xffff) >> 8)
	}
	return color.RGBA{
		R: mix(fgR, bgR),
		G: mix(fgG, bgG),
		B: mix(fgB, bgB),
		A: 0xff,
	}
}
