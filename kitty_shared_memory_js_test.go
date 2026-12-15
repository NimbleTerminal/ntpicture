//go:build js && wasm

package ntpicture

import (
	"bytes"
	"image"
	"regexp"
	"strings"
	"syscall/js"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func shmTestRegistry(t *testing.T) js.Value {
	// The registry is the browser's signal; no terminal query is involved.
	resetKittySharedCap(t)
	t.Helper()
	old := js.Global().Get("ghosttyKittySharedMemory")
	r := js.Global().Get("Map").New()
	js.Global().Set("ghosttyKittySharedMemory", r)
	original := tmuxPassthroughEnabled.Load()
	SetTmuxPassthrough(false)
	t.Cleanup(func() { js.Global().Set("ghosttyKittySharedMemory", old); SetTmuxPassthrough(original) })
	return r
}

func shmTestModel() Model {
	m := NewModelWithConfig(Config{KittyMedium: KittyMediumSharedMemory, Fit: FitFill, CellPixelWidth: 1, CellPixelHeight: 1})
	m.mode = PictureKitty
	m.cols, m.rows = 2, 2
	m.img = randomNRGBA(2, 2)
	return m
}

func TestSharedMemoryFrame(t *testing.T) {
	r := shmTestRegistry(t)
	m := shmTestModel()
	f := m.renderCmd()().(KittyFrameMsg)
	if f.Medium != KittyMediumSharedMemory || f.Format != KittyFormatRGBA {
		t.Fatalf("wrong path: %+v", f)
	}
	name := string(decodeKittyRaw(t, f.APC, "t=s", "S=16", "s=2,v=2", "U=1", "q=2"))
	if !regexp.MustCompile(`^/ntc-[0-9a-f]{20}$`).MatchString(name) {
		t.Fatal(name)
	}
	data := make([]byte, 16)
	js.CopyBytesToGo(data, r.Call("get", name))
	if !bytes.Equal(data, m.img.(*image.NRGBA).Pix) {
		t.Fatal("pixels changed")
	}
	if len(f.APC) > 150 {
		t.Fatal("pixels included in APC")
	}
	other := shmTestModel()
	if other.Update(f) != nil || !r.Call("has", name).Bool() {
		t.Fatal("foreign model consumed frame")
	}
	if m.Update(f) == nil {
		t.Fatal("valid frame dropped")
	}
	// The terminal deletes the entry when its output poll parses the APC.
	r.Call("delete", name)
	if err := f.sharedMemory.Unlink(); err != nil {
		t.Fatal(err)
	}
}

func TestSharedMemorySubmittedFrameSurvivesNextEncodeUntilConsumed(t *testing.T) {
	r := shmTestRegistry(t)
	m := shmTestModel()
	defer func() { _ = m.SetImage(nil) }()

	first := m.renderCmd()().(KittyFrameMsg)
	if m.Update(first) == nil {
		t.Fatal("first frame not submitted")
	}

	// Next frame encodes before BoobaWasmAdapter polls the first frame's APC.
	second := m.SetImage(randomNRGBA(2, 2))().(KittyFrameMsg)
	if !r.Call("has", first.sharedMemory.Name).Bool() || first.sharedMemory.Done() {
		t.Fatal("submitted frame deleted from registry before terminal poll consumed it")
	}
	if !r.Call("has", second.sharedMemory.Name).Bool() {
		t.Fatal("second frame missing from registry")
	}

	// Simulate terminal consuming first frame, then third frame superseding unsubmitted second.
	r.Call("delete", first.sharedMemory.Name)
	third := m.SetImage(randomNRGBA(2, 2))().(KittyFrameMsg)
	if !first.sharedMemory.Done() {
		t.Fatal("consumed first frame not marked done")
	}
	if r.Call("has", second.sharedMemory.Name).Bool() || !second.sharedMemory.Done() {
		t.Fatal("unsubmitted second frame was not unlinked immediately")
	}
	if r.Get("size").Int() != 1 || !r.Call("has", third.sharedMemory.Name).Bool() {
		t.Fatalf("unexpected registry entries: size=%d", r.Get("size").Int())
	}
}

func TestSharedMemoryDroppedAndOutOfOrderFrames(t *testing.T) {
	r := shmTestRegistry(t)
	m := shmTestModel()
	first := m.renderCmd()().(KittyFrameMsg)
	oldCmd := m.SetImage(randomNRGBA(2, 2))
	newCmd := m.SetImage(randomNRGBA(2, 2))
	newest := newCmd().(KittyFrameMsg)
	if r.Get("size").Int() != 1 || r.Call("has", first.sharedMemory.Name).Bool() {
		t.Fatal("dropped predecessor leaked")
	}
	if oldCmd() != nil {
		t.Fatal("out-of-order command produced stale frame")
	}
	if r.Get("size").Int() != 1 || !r.Call("has", newest.sharedMemory.Name).Bool() {
		t.Fatal("newest frame lost")
	}
	if m.Update(first) != nil {
		t.Fatal("stale frame accepted")
	}
	_ = m.SetImage(nil)
	if r.Get("size").Int() != 0 {
		t.Fatal("clearing image leaked")
	}
	late := m.SetImage(randomNRGBA(2, 2))
	_ = m.Toggle()
	if late() != nil || r.Get("size").Int() != 0 {
		t.Fatal("late render resurrected object in glyph mode")
	}
}

func TestSharedMemoryResizeAndDirectSwitch(t *testing.T) {
	r := shmTestRegistry(t)
	m := shmTestModel()
	defer func() { _ = m.SetImage(nil) }()
	f := m.renderCmd()().(KittyFrameMsg)
	_ = m.Update(f)
	resize := m.SetSize(3, 2)().(KittyFrameMsg)
	if !strings.HasPrefix(resize.APC, kittyDeleteImage(m.kittyID)) {
		t.Fatal("resize lost previous-image delete")
	}
	direct := m.SetKittyMedium(KittyMediumDirect)().(KittyFrameMsg)
	if direct.Medium != KittyMediumDirect || direct.Format != KittyFormatPNG {
		t.Fatal("switch did not restore PNG")
	}
	if r.Call("has", resize.sharedMemory.Name).Bool() {
		t.Fatal("unsubmitted resize frame leaked on direct switch")
	}
	if !r.Call("has", f.sharedMemory.Name).Bool() {
		t.Fatal("in-flight submitted frame deleted before terminal consumption")
	}
	r.Call("delete", f.sharedMemory.Name)
	if r.Get("size").Int() != 0 || !f.sharedMemory.Done() {
		t.Fatal("consumed frame leaked after direct switch")
	}
	if !strings.Contains(direct.APC, "f=100") {
		t.Fatal("wrong direct format")
	}
}

func TestSharedMemoryRepeatedGenerationDropsReplacedObject(t *testing.T) {
	r := shmTestRegistry(t)
	m := shmTestModel()
	first := m.renderCmd()().(KittyFrameMsg)
	next := m.renderCmd()().(KittyFrameMsg)
	if r.Get("size").Int() != 1 {
		t.Fatal("repeated generation leaked")
	}
	if m.Update(first) != nil {
		t.Fatal("accepted an unlinked frame")
	}
	if m.Update(next) == nil {
		t.Fatal("dropped current frame")
	}
	_ = m.SetSize(0, 0)
	if r.Get("size").Int() != 0 {
		t.Fatal("zero size leaked")
	}
}

func TestSharedMemoryCreationFailureFallsBackToDirect(t *testing.T) {
	r := shmTestRegistry(t)
	r.Set("set", js.Global().Get("Function").New("throw new Error('registry unavailable')"))
	m := shmTestModel()
	defer func() { _ = m.SetImage(nil) }()
	f := m.renderCmd()().(KittyFrameMsg)
	if f.Medium != KittyMediumDirect || f.Format != KittyFormatPNG || f.sharedMemory != nil {
		t.Fatalf("failed shared-memory creation did not fall back: %+v", f)
	}
	if !strings.Contains(f.APC, "f=100") || m.Update(f) == nil {
		t.Fatal("fallback did not produce a usable PNG frame")
	}
	if r.Get("size").Int() != 0 {
		t.Fatal("failed creation leaked a registry entry")
	}
}

func TestKeepDetachesBrowserRegistry(t *testing.T) {
	r := shmTestRegistry(t)
	p := testPicture(true)
	p.opts.Render.KittyMedium = KittyMediumSharedMemory
	drivePicture(t, p, p.SetImage(randomNRGBA(2, 2)))
	if p.Status().Medium != KittyMediumSharedMemory || r.Get("size").Int() != 1 {
		t.Fatal("expected an unconsumed shared-memory frame")
	}
	view := p.View()
	cmd := p.Keep()
	if r.Get("size").Int() != 1 {
		t.Fatal("keep released shared memory before preparing direct replacement")
	}
	messages := drivePicture(t, p, cmd)
	if r.Get("size").Int() != 0 || strings.Contains(output(messages), "t=s") || !strings.Contains(output(messages), "a=T") || p.View() != view {
		t.Fatal("keep failed to release registry and retain a direct image")
	}
	if p.Close() != nil {
		t.Fatal("deferred close deletes kept image")
	}
}

func TestStableIDBrowserSharedMemory(t *testing.T) {
	r := shmTestRegistry(t)
	p := testPicture(true)
	// Model a successful frame-edit feature reply for this optimization test.
	p.session().state.FrameEdits = KittyCapabilitySupported
	p.opts.StableID = true
	p.opts.Render.KittyMedium = KittyMediumSharedMemory
	var view string
	var prevName string
	for i := range 5 {
		img := randomNRGBA(2, 2)
		img.Pix[0], img.Pix[3] = byte(i), 255
		messages := drivePicture(t, p, p.SetImage(img))
		raw := output(messages)
		if p.Status().Medium != KittyMediumSharedMemory || raw == "" || strings.Contains(raw, "a=d") {
			t.Fatal("stream lost registry transport or deleted live image")
		}
		if i > 0 && !strings.Contains(raw, "a=f") {
			t.Fatalf("expected in-place frame edit on frame %d, got %q", i, raw)
		}
		if prevName != "" {
			if !r.Call("has", prevName).Bool() {
				t.Fatal("retired frame deleted before browser terminal consumed it")
			}
			// Simulate terminal poll consuming the previous frame.
			r.Call("delete", prevName)
		}
		if r.Get("size").Int() != 1 || p.front.kittyShared.object == nil {
			t.Fatalf("unexpected registry size=%d", r.Get("size").Int())
		}
		prevName = p.front.kittyShared.object.Name
		if i > 0 && p.View() != view {
			t.Fatal("stream changed browser placeholders")
		}
		view = p.View()
		if dup := output(drivePicture(t, p, p.SetImage(img))); dup != "" || r.Get("size").Int() != 1 || p.Status().Medium != KittyMediumSharedMemory {
			t.Fatal("identical frame lost shared-memory ownership or emitted output")
		}
	}
	drivePicture(t, p, p.Keep())
	if r.Get("size").Int() != 0 || p.View() != view {
		t.Fatal("keep leaked registry or lost stream")
	}
}

func TestPictureBrowserSharedMemoryRetiresSubmittedFrames(t *testing.T) {
	r := shmTestRegistry(t)
	p := testPicture(true)
	p.opts.Render.KittyMedium = KittyMediumSharedMemory
	drivePicture(t, p, p.SetImage(randomNRGBA(2, 2)))
	firstObj := p.front.kittyShared.object
	if p.Status().Medium != KittyMediumSharedMemory || firstObj == nil || firstObj.Done() {
		t.Fatalf("expected active shared-memory front: %+v", p.Status())
	}

	// Replacing a committed frame must retain its registry entry until consumed.
	drivePicture(t, p, p.SetImage(randomNRGBA(2, 2)))
	secondObj := p.front.kittyShared.object
	if !r.Call("has", firstObj.Name).Bool() || firstObj.Done() {
		t.Fatal("submitted Picture frame was deleted immediately on replacement before browser terminal could read")
	}
	if secondObj == nil || !r.Call("has", secondObj.Name).Bool() || secondObj.Done() {
		t.Fatal("replacement shared-memory frame not active")
	}

	// Close must unlink both retired and current shared-memory objects.
	drivePicture(t, p, p.Close())
	if !firstObj.Done() || !secondObj.Done() || r.Get("size").Int() != 0 {
		t.Fatal("Close leaked browser shared-memory buffers")
	}
}

func TestBrowserSupersededStableIDBorrowerRetiresSharedMemory(t *testing.T) {
	r := shmTestRegistry(t)
	p := New(Options{
		StableID:    true,
		RetireDelay: -1,
		Render:      Config{Fit: FitFill, CellPixelWidth: 1, CellPixelHeight: 1, KittyMedium: KittyMediumSharedMemory},
	})
	p.SetSize(2, 2)
	p.SetTerminal(true, 1, 1)
	drivePicture(t, p, p.SetImage(randomNRGBA(2, 2)))
	firstObj := p.front.kittyShared.object
	r.Call("delete", firstObj.Name)

	// Prepare borrower B and deliver picturePrepared to Update without committing its sequence.
	changed := randomNRGBA(2, 2)
	changed.Pix[0], changed.Pix[3] = changed.Pix[0]^255, 255
	prepCmd := p.SetImage(changed)
	prepMsg := prepCmd()
	seqCmd := p.Update(prepMsg)
	borrowerObj := p.job.placement.kittyShared.object
	if borrowerObj == nil || borrowerObj.Done() {
		t.Fatal("expected active shared-memory object on borrower frame")
	}

	// Superseding borrower B before commit must retire (not immediately delete) its SHM object,
	// because its t=s APC may already be in flight to the browser terminal poll.
	nextCmd := p.SetImage(randomNRGBA(2, 2))
	drivePicture(t, p, tea.Batch(seqCmd, nextCmd))
	if !r.Call("has", borrowerObj.Name).Bool() || borrowerObj.Done() {
		t.Fatal("superseded StableID borrower deleted SHM object immediately instead of retiring it")
	}

	drivePicture(t, p, p.Close())
	if !borrowerObj.Done() || r.Get("size").Int() != 0 {
		t.Fatal("Close did not unlink retired borrower SHM object")
	}
}

func TestTerminalSessionBrowserViewportAndFallback(t *testing.T) {
	r := shmTestRegistry(t)
	opts := sessionOptions(false)
	opts.SharedMemory = KittyCapabilityUnknown
	s := NewTerminalSession(opts)
	defer s.Close()
	p := New(Options{Session: s, Render: Config{Fit: FitFill, KittyMedium: KittyMediumSharedMemory}, RetireDelay: -1})
	defer func() { drivePicture(t, p, p.Close()) }()
	drivePicture(t, p, p.SetSize(4, 4))
	drivePicture(t, p, p.SetMode(PictureKitty))
	drivePicture(t, p, p.SetImage(randomNRGBA(4, 8)))
	if p.Status().Medium != KittyMediumSharedMemory || r.Get("size").Int() != 1 {
		t.Fatal("session did not use browser registry")
	}
	p.SetViewport(Viewport{1, 1, 2, 2})
	_ = p.View()
	if r.Get("size").Int() != 1 || p.job != nil {
		t.Fatal("viewport allocated a shared frame")
	}
	r.Set("set", js.Global().Get("Function").New("throw new Error('registry unavailable')"))
	drivePicture(t, p, p.SetImage(randomNRGBA(4, 8)))
	if p.Status().Medium != KittyMediumDirect {
		t.Fatal("session lost direct fallback")
	}
	drivePicture(t, p, p.Close())
	if r.Get("size").Int() != 0 {
		t.Fatal("session picture leaked registry entry")
	}
}

func TestCachedFrameBrowserSharedOwnership(t *testing.T) {
	r := shmTestRegistry(t)
	testCachedSharedOwnership(t)
	if r.Get("size").Int() != 0 {
		t.Fatal("cache Keep leaked registry entries")
	}
}
