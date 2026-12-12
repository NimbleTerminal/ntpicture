// Package playback schedules immutable animation sources through ntpicture.Picture.
// Hosts own key bindings, layout, visibility decisions, and aggregate budgets.
package playback

import (
	"context"
	"errors"
	"image"
	"image/color"
	"reflect"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	picture "nimbleterminal.dev/ntpicture"
	"nimbleterminal.dev/ntpicture/animation"
	"nimbleterminal.dev/ntpicture/internal/framecache"
	"nimbleterminal.dev/ntpicture/internal/imageview"
)

// Wait must honor cancellation. Nil uses a cancellable timer.
type Wait func(context.Context, time.Duration) bool
type Options struct {
	// FrameCacheBytes caps terminal RGBA animation storage. Zero uses 32 MiB; negative disables caching.
	FrameCacheBytes int

	// Picture supplies rendering options. Its StableID field is ignored;
	// FreshIDs controls playback ID policy instead.
	Picture picture.Options
	Wait    Wait
	// FreshIDs opts out of the stable-ID default for playback. Use it when
	// retaining independently transmitted old/new Kitty images is required.
	// Picture.ClearOnReplace also overrides stable-ID reuse.
	FreshIDs bool
}

// ErrNotSeekable reports frame seeking on a source that is not animation.Seekable.
var ErrNotSeekable = errors.New("playback: source does not support frame seeking")

type Status struct {
	Source                 animation.Source  // Immutable current source position; may lead presentation.
	Player                 *animation.Player // Immutable current position; presentation may still be pending.
	Paused, Finished, Busy bool
	Rate                   float64
	Err                    error
	// Presented is the position whose image was last committed to output, with
	// ntpicture.PresentedMsg semantics: ordered output, not terminal
	// acknowledgement. Use it to export the displayed frame or label controls.
	// A later position with identical pixels is not resubmitted and becomes
	// Presented immediately. Nil before the first commit and after clearing;
	// Keep retains it. A failed or superseded submission never becomes Presented.
	Presented       animation.Source
	PresentedPlayer *animation.Player // Presented as a standalone player, if it is one.
	Picture         picture.Status    // Presentation generations, readiness and errors.
}

// Controller belongs to one Bubble Tea event loop. Forward every message to
// every controller, including hidden ones, and execute every returned command.
// Message ownership is private; unrelated and stale results are ignored.
//
// Controller, ntpicture.Picture, and Layers share the same presentation
// methods (Init, Update, View, geometry/mode, Viewport, SetVisible, Stop, Keep,
// KeepOnMainScreen, and Close) so hosts can manage mixed still and animated
// images through a small local interface.
type Controller struct {
	cache      *framecache.Source
	cacheBytes int

	pic                               *picture.Picture
	source                            animation.Source
	seeker                            animation.Seekable
	restart                           bool
	player                            *animation.Player
	wait                              Wait
	now                               func() time.Time
	nextDue                           time.Time
	job                               *job
	pending                           *int
	paused, finished, visible, closed bool
	rate                              float64
	err                               error
	presentationErr                   error
	presented                         animation.Source
	submitted                         *submission // Latest uncommitted submission.
	clearOnReplace                    bool
}

// Picture commits only its current generation and cancels superseded work, so
// only the latest submission can still become presented.
type submission struct {
	generation uint64
	source     animation.Source
}
type job struct {
	ctx    context.Context
	cancel context.CancelFunc
	due    time.Time
	source atomic.Pointer[animation.Source]
}

func (j *job) setSource(src animation.Source) {
	j.source.Store(&src)
}

func (j *job) getSource() animation.Source {
	if p := j.source.Load(); p != nil {
		return *p
	}
	return nil
}

type result struct {
	source animation.Source
	owner  *Controller
	job    *job
	more   bool
	err    error
}

// New preserves the standalone-player API, including frame seeking.
func New(player *animation.Player, options Options) *Controller {
	if player == nil {
		return NewSource(nil, options)
	}
	return NewSource(player, options)
}

// NewSource schedules immutable player or composite positions through a Picture.
// Custom sources must meet animation.Source's ownership/cancellation contract.
func NewSource(source animation.Source, options Options) *Controller {
	if options.Wait == nil {
		options.Wait = wait
	}
	options.Picture.StableID = !options.FreshIDs
	if options.FreshIDs {
		options.Picture.Render.Transient = true
	}
	if options.FrameCacheBytes == 0 {
		options.FrameCacheBytes = 32 << 20
	}
	if options.FreshIDs || options.Picture.ClearOnReplace {
		options.FrameCacheBytes = -1
	}
	c := &Controller{cacheBytes: options.FrameCacheBytes, now: time.Now, pic: picture.New(options.Picture), wait: options.Wait, visible: true, rate: 1, clearOnReplace: options.Picture.ClearOnReplace}
	c.setSource(source)
	c.resetCache()
	return c
}
func (c *Controller) setSource(source animation.Source) {
	c.player, _ = source.(*animation.Player)
	if p, ok := source.(*animation.Player); ok && p == nil {
		source = nil
	}
	c.seeker, _ = source.(animation.Seekable)
	c.source = source
	c.finished = source != nil && source.Delay() <= 0
}
func (c *Controller) Init() tea.Cmd {
	var cmd tea.Cmd
	if c.source != nil {
		cmd = c.submit(c.source)
	}
	return tea.Batch(c.pic.Init(), cmd)
}
func (c *Controller) Status() Status {
	err := c.err
	if err == nil {
		err = c.presentationErr
	}
	presentedPlayer, _ := c.presented.(*animation.Player)
	return Status{Source: c.source, Player: c.player, Paused: c.paused, Finished: c.finished, Busy: c.job != nil, Rate: c.rate, Err: err,
		Presented: c.presented, PresentedPlayer: presentedPlayer, Picture: c.pic.Status()}
}

// submit hands source's image to Picture and records it for promotion.
func (c *Controller) submit(source animation.Source) tea.Cmd {
	if source == nil {
		// Clearing removes the front synchronously; nothing remains presented.
		c.presented, c.submitted = nil, nil
		return c.pic.SetImage(nil)
	}
	img := source.Image()
	submittedImage := img
	if c.cache != nil && img != nil {
		if pos, ok := source.(interface {
			Frame() int
			Frames() int
		}); ok {
			submittedImage = &framecache.Image{Image: img, Source: c.cache, Frame: pos.Frame()}
		}
	}
	cmd := c.pic.SetImageImmutable(submittedImage)
	s := c.pic.Status()
	if !validImage(img) {
		// A rejected image reverts Picture to its front (or clears it).
		c.submitted = nil
		if c.clearOnReplace {
			c.presented = nil
		}
	} else {
		// Even if schedule() reported a transient geometry or ID error,
		// Picture retained img as its current source for later recovery.
		c.submitted = &submission{s.Generation, source}
	}
	return cmd
}

// promote records a commit of the latest submission. Later generations that
// re-prepare the same image (resize, mode, visibility) also commit it.
func (c *Controller) promote() {
	if c.submitted != nil && c.pic.Status().Presented >= c.submitted.generation {
		c.presented, c.submitted = c.submitted.source, nil
	}
}

var _ uv.Drawable = (*Controller)(nil)

func (c *Controller) View() string { return c.pic.View() }

// Draw renders the controller's committed cell view directly onto scr within
// area, implementing [uv.Drawable].
func (c *Controller) Draw(scr uv.Screen, area uv.Rectangle) {
	if c != nil {
		c.pic.Draw(scr, area)
	}
}

// TeaImages returns the Bubble Tea overlay descriptors for tea.View.Images when
// the controller's picture is in PictureTeaImage mode.
func (c *Controller) TeaImages(x, y int, occluders ...image.Rectangle) []tea.Image {
	if c == nil {
		return nil
	}
	return c.pic.TeaImages(x, y, occluders...)
}
func (c *Controller) cancel() {
	c.nextDue = time.Time{}
	if c.job != nil {
		c.job.cancel()
	}
}
func (c *Controller) SetPlayer(p *animation.Player) tea.Cmd {
	if p == nil {
		return c.SetSource(nil)
	}
	return c.SetSource(p)
}

// SetSource replaces playback, cancelling/coalescing any off-loop work.
func (c *Controller) SetSource(source animation.Source) tea.Cmd {
	if c.closed {
		return nil
	}
	c.cancel()
	c.pending = nil
	c.restart = false
	c.err = nil
	c.presentationErr = nil
	c.setSource(source)
	c.resetCache()
	return c.submit(c.source)
}

// Restart resets the entire source, including every composite region.
// The current paused state is preserved. Work runs off the event loop.
func (c *Controller) Restart() tea.Cmd {
	if c.closed || c.source == nil {
		return nil
	}
	c.cancel()
	c.pending = nil
	c.restart = true
	c.finished = false
	c.err = nil
	c.presentationErr = nil
	return c.schedule()
}
func (c *Controller) SetSize(cols, rows int) tea.Cmd {
	return c.presentation(c.pic.SetSize(cols, rows))
}

// Size reports the configured cell dimensions (cols, rows).
func (c *Controller) Size() (cols, rows int) {
	if c == nil {
		return 0, 0
	}
	return c.pic.Size()
}

func (c *Controller) SetTerminal(kitty bool, width, height int) tea.Cmd {
	return c.presentation(c.pic.SetTerminal(kitty, width, height))
}

// SetCellSize updates cell pixel dimensions while preserving the current
// rendering mode and AutoMode setting.
func (c *Controller) SetCellSize(width, height int) tea.Cmd {
	return c.presentation(c.pic.SetCellSize(width, height))
}

// SetKittyCapability updates the picture's terminal session capability while
// preserving AutoMode.
func (c *Controller) SetKittyCapability(cap picture.KittyCapability) tea.Cmd {
	return c.presentation(c.pic.SetKittyCapability(cap))
}

// SetImageProtocol updates the picture's terminal session Bubble Tea image
// protocol while preserving AutoMode.
func (c *Controller) SetImageProtocol(protocol tea.ImageProtocol) tea.Cmd {
	return c.presentation(c.pic.SetImageProtocol(protocol))
}

func (c *Controller) SetMode(mode picture.PictureMode) tea.Cmd {
	return c.presentation(c.pic.SetMode(mode))
}

// ToggleMode switches between PictureGlyph and graphics rendering
// (PictureKitty or PictureTeaImage when supported), without reporting an error
// when graphics are unavailable.
func (c *Controller) ToggleMode() tea.Cmd {
	if c == nil || c.closed {
		return nil
	}
	return c.presentation(c.pic.ToggleMode())
}

// Mode reports the current rendering mode (PictureGlyph, PictureKitty, or PictureTeaImage).
func (c *Controller) Mode() picture.PictureMode { return c.pic.Mode() }

// DisplayedMode reports the PictureMode of the currently displayed placement,
// and false when nothing is displayed.
func (c *Controller) DisplayedMode() (picture.PictureMode, bool) {
	if c == nil {
		return picture.PictureGlyph, false
	}
	return c.pic.DisplayedMode()
}

// AutoMode reports whether the picture automatically selects PictureKitty or
// PictureGlyph from its terminal session capability.
func (c *Controller) AutoMode() bool {
	return c != nil && c.pic.AutoMode()
}

// CellPixelSize returns the current cell pixel dimensions.
func (c *Controller) CellPixelSize() (width, height int) { return c.pic.CellPixelSize() }

// Closed reports whether Close or Keep has permanently stopped the controller.
// A nil receiver reports true.
func (c *Controller) Closed() bool {
	return c == nil || c.closed
}

// Session returns the picture's terminal session.
func (c *Controller) Session() *picture.TerminalSession {
	if c == nil {
		return (*picture.Picture)(nil).Session()
	}
	return c.pic.Session()
}

// TerminalState returns a snapshot of the picture's terminal session.
func (c *Controller) TerminalState() picture.TerminalState {
	if c == nil {
		return (*picture.Picture)(nil).TerminalState()
	}
	return c.pic.TerminalState()
}

// KittySupported reports the Kitty graphics capability of the picture's
// terminal session.
func (c *Controller) KittySupported() picture.KittyCapability {
	return c.TerminalState().Kitty
}

// ImageProtocol reports the Bubble Tea image protocol of the picture's
// terminal session.
func (c *Controller) ImageProtocol() tea.ImageProtocol {
	return c.TerminalState().ImageProtocol
}

// Visible reports whether the controller is currently visible.
func (c *Controller) Visible() bool {
	return c != nil && c.visible
}

// SetVisible hides or shows the picture. Hiding cancels pending work (including
// any in-flight or queued Seek or Restart) and clears terminal placements while
// retaining the current source position. Seeking or restarting while already
// hidden queues the operation to run when SetVisible(true) is called.
func (c *Controller) SetVisible(visible bool) tea.Cmd {
	if c.closed || c.visible == visible {
		return nil
	}
	c.visible = visible
	if !visible {
		c.cancel()
		c.pending, c.restart = nil, false
	}
	return tea.Batch(c.pic.SetVisible(visible), c.schedule())
}
func (c *Controller) Pause(paused bool) tea.Cmd {
	if c.closed {
		return nil
	}
	c.paused = paused
	c.cancel()
	if !paused && c.finished {
		c.restart = true
		c.finished = false
	}
	return c.schedule()
}

// SetRate clamps speed to Gloss's established 0.25x–4x range.
func (c *Controller) SetRate(rate float64) tea.Cmd {
	if c.closed || rate != rate {
		return nil
	} // NaN is not a playback rate.
	c.rate = max(.25, min(4, rate))
	c.cancel()
	return c.schedule()
}

// Seek selects a seekable source's one-based frame, pauses, and resets loops.
// Players and custom animation.Seekable sources seek; other sources (such as
// composites) pause with ErrNotSeekable in Status.Err. Pending
// seeks coalesce, and a cancelled codec call must return before another starts.
func (c *Controller) Seek(frame int) tea.Cmd {
	if c.closed || c.source == nil {
		return nil
	}
	if c.seeker == nil {
		c.err = ErrNotSeekable
		c.paused = true
		c.cancel()
		return nil
	}
	c.restart = false
	c.paused = true
	c.finished = false
	c.err = nil
	c.presentationErr = nil
	c.cancel()
	c.pending = &frame
	return c.schedule()
}
func (c *Controller) schedule() tea.Cmd {
	if c.closed || !c.visible || c.source == nil || c.job != nil || c.err != nil || c.presentationErr != nil {
		return nil
	}
	target, restart := c.pending, c.restart
	if target == nil && !restart {
		s := c.pic.Status()
		if c.paused || c.finished || s.Busy || s.Presented == 0 || s.Generation != s.Presented {
			return nil
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{ctx: ctx, cancel: cancel}
	j.setSource(c.source)
	c.job = j
	seeker, source, waiter, now := c.seeker, c.source, c.wait, c.now
	if target == nil && !restart {
		current := now()
		if c.nextDue.IsZero() {
			c.nextDue = current.Add(time.Duration(float64(source.Delay()) / c.rate))
		} else if c.nextDue.Before(current) {
			c.nextDue = current
		}
		j.due = c.nextDue
	}
	return func() tea.Msg {
		out := result{owner: c, job: j, more: true}
		if restart {
			out.source, out.err = j.getSource().Reset(ctx)
		} else if target != nil {
			out.source, out.err = seeker.SeekFrame(ctx, *target)
		} else if waiter(ctx, max(0, j.due.Sub(now()))) {
			out.source, out.more, out.err = j.getSource().Advance(ctx)
		} else {
			out.err = context.Canceled
		}
		return out
	}
}
func (c *Controller) Update(msg tea.Msg) tea.Cmd {
	prev := c.pic.Status()
	cmds := []tea.Cmd{c.pic.Update(msg)}
	c.promote()
	now := c.pic.Status()
	if prev.Busy && now.Generation > prev.Generation && now.Err != nil {
		// An async preparation failure reverted Picture to its front (or cleared it).
		c.submitted = nil
		if c.clearOnReplace {
			c.presented = nil
		}
	}
	if now.Err == nil {
		c.presentationErr = nil
	}
	switch m := msg.(type) {
	case result:
		if m.owner != c || m.job != c.job {
			return tea.Batch(cmds...)
		}
		cancelled := m.job.ctx.Err() != nil
		m.job.cancel()
		c.job = nil
		if !c.closed && !cancelled {
			c.pending = nil
			c.restart = false
			if m.err != nil {
				c.err = m.err
				c.paused = true
			} else if m.source == nil {
				c.finished = !m.more
				if m.more {
					c.err = errors.New("playback: source returned no next position")
					c.paused = true
				}
			} else if m.source != nil {
				unchanged := c.source != nil && sameImage(c.source.Image(), m.source.Image())
				c.setSource(m.source)
				c.finished = !m.more || c.source.Delay() <= 0
				if m.more && !m.job.due.IsZero() {
					// Carry the timeline through composition and transmission.
					// If composition alone overruns, rebase rather than building
					// an unbounded catch-up debt. Never skip frames or overlap jobs.
					base := m.job.due
					delay := time.Duration(float64(c.source.Delay()) / c.rate)
					c.nextDue = base.Add(delay)
					if c.nextDue.Before(c.now()) {
						c.nextDue = c.now()
					}
				}
				switch {
				case !unchanged:
					cmds = append(cmds, c.submit(c.source))
				case c.submitted != nil:
					c.submitted.source = c.source // Same pixels as the pending image.
				case c.presented != nil && sameImage(c.presented.Image(), c.source.Image()):
					c.presented = c.source // Same pixels as the committed image.
				}
			}
		}
	case picture.ErrorMsg:
		if m.Owner == c.pic && m.Generation == c.pic.Status().Generation && errors.Is(c.pic.Status().Err, m.Err) {
			c.presentationErr = m.Err
			c.cancel()
		}
	}
	return tea.Batch(append(cmds, c.schedule())...)
}

// Stop pauses playback and cancels timers, composition, queued seeks/restarts,
// and pending Picture preparation or transmission while preserving the last
// committed View, Status.Presented, and PresentedPlayer. Late results from
// cancelled composition or Picture jobs are ignored, and an already-accepted
// stable-ID transmission is drained before restoring the committed frame's
// pixels. Unlike Keep or Close, Stop is not final: Close still deletes the
// retained terminal placement, Keep or KeepOnMainScreen still preserves it on
// exit, and playback can resume or replace the retained source via Pause(false),
// Restart, Seek, SetSource, or SetPlayer.
func (c *Controller) Stop() tea.Cmd {
	if c == nil || c.closed {
		return nil
	}
	c.paused = true
	c.cancel()
	c.job = nil
	c.pending = nil
	c.restart = false
	c.submitted = nil
	c.err = nil
	c.presentationErr = nil
	c.setSource(c.presented)
	return c.pic.Stop()
}

// Close cancels work, releases the clip, and returns Picture cleanup commands.
func (c *Controller) Close() tea.Cmd {
	if c == nil {
		return nil
	}
	c.stop()
	c.presented = nil
	return c.pic.Close()
}

// Keep cancels playback and pending composition, releases the clip, and keeps
// the last presented frame on the current screen. Run its command before
// quitting; when switching Bubble Tea's View().AltScreen from true to false on
// exit, use KeepOnMainScreen instead so the retained Kitty placement is
// recreated after leaving the alternate screen. Like Close, Keep is final. A
// later Close does not delete the kept frame.
func (c *Controller) Keep() tea.Cmd {
	if c == nil {
		return nil
	}
	c.stop()
	return c.pic.Keep()
}

// KeepOnMainScreen cancels playback and pending composition like Keep, but
// always retransmits and recreates the retained Kitty placement directly so it
// survives a terminal screen switch from the alternate screen (ESC[?1049l) to
// the main screen.
//
// In Bubble Tea v2, update model state so View().AltScreen is false and
// View().Content includes c.View(), then return tea.Sequence(c.KeepOnMainScreen(), tea.Quit).
func (c *Controller) KeepOnMainScreen() tea.Cmd {
	if c == nil {
		return nil
	}
	c.stop()
	return c.pic.KeepOnMainScreen()
}

func (c *Controller) stop() {
	c.closed = true
	c.cancel()
	c.pending = nil
	c.player = nil
	c.seeker = nil
	c.source = nil
	c.restart = false
	c.job = nil
	c.submitted = nil
}

// Background reports the configured background color.
func (c *Controller) Background() color.Color {
	if c == nil {
		return nil
	}
	return c.pic.Background()
}

// SetBackground re-prepares the current frame without seeking or restarting playback.
func (c *Controller) SetBackground(bg color.Color) tea.Cmd {
	return c.presentation(c.pic.SetBackground(bg))
}

// restyleSource updates the current source without cancelling an in-flight
// advance/seek/restart job or resetting nextDue. If the source's image is
// unchanged, it updates the tracked source in place without resubmitting to Picture.
func (c *Controller) restyleSource(source animation.Source) tea.Cmd {
	if c.closed || source == nil {
		return nil
	}
	unchanged := c.source != nil && sameImage(c.source.Image(), source.Image())
	c.setSource(source)
	if c.job != nil {
		c.job.setSource(source)
	}
	if unchanged {
		switch {
		case c.submitted != nil:
			c.submitted.source = c.source
		case c.presented != nil && sameImage(c.presented.Image(), c.source.Image()):
			c.presented = c.source
		}
		return nil
	}
	if c.pic.Status().Err == nil {
		c.presentationErr = nil
	}
	return tea.Batch(c.submit(c.source), c.schedule())
}

func (c *Controller) restyleBackground(bg color.Color, source animation.Source) tea.Cmd {
	if c.closed {
		return nil
	}
	if source == nil {
		return c.SetBackground(bg)
	}
	unchanged := c.source != nil && sameImage(c.source.Image(), source.Image())
	if unchanged {
		return tea.Batch(c.restyleSource(source), c.SetBackground(bg))
	}
	return c.restyleSource(source)
}

func (c *Controller) Fit() picture.FitMode { return c.pic.Fit() }

// SetFit re-prepares the current frame without seeking or restarting playback.
func (c *Controller) SetFit(fit picture.FitMode) tea.Cmd {
	return c.presentation(c.pic.SetFit(fit))
}

func (c *Controller) Anchor() picture.FitAnchor { return c.pic.Anchor() }

// SetAnchor re-prepares the current frame without seeking or restarting playback.
func (c *Controller) SetAnchor(anchor picture.FitAnchor) tea.Cmd {
	return c.presentation(c.pic.SetAnchor(anchor))
}

// Crop reports the configured source-pixel crop rectangle (empty when uncropped).
func (c *Controller) Crop() image.Rectangle {
	if c == nil {
		return image.Rectangle{}
	}
	return c.pic.Crop()
}

// SetCrop sets an optional source-pixel crop rectangle applied before Fit
// scaling, re-preparing the current frame without seeking or restarting playback.
func (c *Controller) SetCrop(r image.Rectangle) tea.Cmd {
	return c.presentation(c.pic.SetCrop(r))
}

// ResetCrop clears any source-pixel crop rectangle so the full source image is
// prepared.
func (c *Controller) ResetCrop() tea.Cmd {
	return c.presentation(c.pic.ResetCrop())
}

// SetViewport clips the prepared picture without seeking or restarting playback.
func (c *Controller) SetViewport(v picture.Viewport) {
	if c != nil {
		c.pic.SetViewport(v)
	}
}

// ResetViewport restores the complete picture view.
func (c *Controller) ResetViewport() {
	if c != nil {
		c.pic.ResetViewport()
	}
}

// Viewport reports the active cell viewport and whether one is set.
func (c *Controller) Viewport() (picture.Viewport, bool) {
	if c == nil {
		return picture.Viewport{}, false
	}
	return c.pic.Viewport()
}

// Custom image implementations need not be comparable. Unknown identities are
// conservatively resubmitted; immutable sources may reuse an image to skip work.
func sameImage(a, b image.Image) bool {
	if a == nil || b == nil {
		return false
	}
	if eq, ok := imageview.Same(a, b); ok {
		return eq
	}
	a, b = imageview.Unwrap(a), imageview.Unwrap(b)
	return reflect.ValueOf(a).Comparable() && reflect.ValueOf(b).Comparable() && a == b
}

// RasterGeometry reports the picture's full preparation target before clipping.
func (c *Controller) RasterGeometry() picture.RasterGeometry { return c.pic.RasterGeometry() }

// MaxRasterPixels reports the configured Kitty raster pixel cap (0 when uncapped).
func (c *Controller) MaxRasterPixels() int { return c.pic.MaxRasterPixels() }

// SetMaxRasterPixels sets the Kitty raster pixel cap without seeking or restarting playback.
func (c *Controller) SetMaxRasterPixels(maxPixels int) tea.Cmd {
	return c.presentation(c.pic.SetMaxRasterPixels(maxPixels))
}

// Resolution reports the configured Kitty resolution factor in (0, 1].
func (c *Controller) Resolution() float64 {
	if c == nil {
		return 0
	}
	return c.pic.Resolution()
}

// SetResolution changes Kitty encoding resolution without changing cell layout.
func (c *Controller) SetResolution(factor float64) tea.Cmd {
	return c.presentation(c.pic.SetResolution(factor))
}

// A successful presentation correction must not clear a source/decoder failure.
func (c *Controller) presentation(cmd tea.Cmd) tea.Cmd {
	if c.pic.Status().Err == nil {
		c.presentationErr = nil
	}
	return tea.Batch(cmd, c.schedule())
}

func (c *Controller) resetCache() {
	c.cache = nil
	if bounded, ok := c.source.(interface{ Frames() int }); ok && c.cacheBytes > 0 && bounded.Frames() > 1 {
		c.cache = &framecache.Source{Frames: bounded.Frames(), Bytes: c.cacheBytes}
	}
}
