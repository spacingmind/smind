package server

// slowpeer_test.go -- #1732: a peer that is attached but slow to read must not
// lose frames. The reconnect buffer (frameQueue eviction) is for a peer that is
// gone; for an attached peer the sender is held back instead, within a hard
// memory bound and a stall limit so a peer that never reads cannot hold a
// sender (or the relay's memory) for good.

import (
	"context"
	"testing"
	"time"

	relaypb "github.com/spacingmind/smind/internal/relay/relaypb"
)

// rawDevice is a device-side stream that does not read until told to: unlike
// harness.openData it has no reader goroutine, so the relay's pump for it
// stalls once the transport's flow-control window is full.
type rawDevice struct {
	t      *testing.T
	stream relaypb.Relay_OpenDataClient
}

func openRawDevice(t *testing.T, h *harness, ctx context.Context, route frameRoute) *rawDevice {
	t.Helper()
	stream, err := h.client.OpenData(ctx)
	if err != nil {
		t.Fatalf("OpenData: %v", err)
	}
	d := &rawDevice{t: t, stream: stream}
	if err := stream.Send(&relaypb.Frame{
		WorkspaceId: route.workspaceID,
		SessionId:   []byte(route.sessionID),
		DeviceId:    route.deviceID,
		Direction:   route.direction,
		Payload:     []byte("reg"),
	}); err != nil {
		t.Fatalf("device register: %v", err)
	}
	return d
}

// readSeq reads frames until it has seen sequence numbers first..last in order
// and fails on the first gap.
func (d *rawDevice) readSeq(first, last uint64, timeout time.Duration) {
	d.t.Helper()
	type res struct {
		f   *relaypb.Frame
		err error
	}
	for want := first; want <= last; want++ {
		ch := make(chan res, 1)
		go func() {
			f, err := d.stream.Recv()
			ch <- res{f, err}
		}()
		select {
		case r := <-ch:
			if r.err != nil {
				d.t.Fatalf("device Recv while waiting for sequence %d: %v", want, r.err)
			}
			if r.f.GetSequence() != want {
				d.t.Fatalf("device got sequence %d, want %d: a frame was evicted from the queue of an attached peer", r.f.GetSequence(), want)
			}
		case <-time.After(timeout):
			d.t.Fatalf("device timed out waiting for sequence %d", want)
		}
	}
}

// TestSlowAttachedDeviceLosesNoFrames is the #1732 reproduction: the daemon
// sends far more than the relay's buffer (cap 5 frames) while the attached
// device is not reading. Every frame must still reach the device, in order:
// the sender is held back, nothing is evicted, and the queue never exceeds its
// bound.
func TestSlowAttachedDeviceLosesNoFrames(t *testing.T) {
	const (
		bufferCap = 5
		frames    = 160 // 160 x 64 KiB: well beyond any gRPC window plus the queue
		payload   = 64 << 10
	)
	h := newHarness(t, bufferCap)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	adm := h.admit(ctx, testWorkspace, "daemon-key-1")
	dctx := admittedContext(ctx, adm)

	daemon := h.openData(dctx, daemonRoute())
	daemon.sendFrame(daemon.frame(0, []byte("reg")))
	device := openRawDevice(t, h, dctx, deviceRoute())
	daemon.expectRecv(5 * time.Second) // the device's registration, routed to the daemon

	body := make([]byte, payload)
	sendDone := make(chan struct{})
	go func() {
		defer close(sendDone)
		for i := 1; i <= frames; i++ {
			if err := daemon.stream.Send(daemon.frame(uint64(i), body)); err != nil {
				return
			}
		}
	}()

	// Give a relay that evicts every chance to do so before the device reads:
	// it pushes all frames within milliseconds (frames, plus the daemon's and
	// the device's registration). A relay that holds the sender back never gets
	// there until the device reads.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && h.srv.PushedFrames(testWorkspace, "sess-1", "dev-1") < frames+2 {
		if got := h.srv.BufferedFrames(testWorkspace, "sess-1", "dev-1"); got > bufferCap {
			t.Fatalf("buffered frames = %d, want at most the cap %d", got, bufferCap)
		}
		time.Sleep(5 * time.Millisecond)
	}

	device.readSeq(0, frames, 20*time.Second)
	select {
	case <-sendDone:
	case <-time.After(10 * time.Second):
		t.Fatal("daemon sender still blocked after the device read everything")
	}
}

func routeFor(session, device string, dir relaypb.Direction) frameRoute {
	return frameRoute{workspaceID: testWorkspace, sessionID: session, deviceID: device, direction: dir}
}

// TestStuckDeviceReleasesSenderAfterStallWithinBound: a device that is attached
// but never reads holds the daemon's sender for at most the stall limit; after
// that the queue evicts again, so the sender finishes and the relay's buffer
// never grows past its bound.
func TestStuckDeviceReleasesSenderAfterStallWithinBound(t *testing.T) {
	const (
		bufferCap = 5
		frames    = 160
		payload   = 64 << 10
	)
	h := newHarnessWithOptions(t, bufferCap, WithSlowPeerStall(50*time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	adm := h.admit(ctx, testWorkspace, "daemon-key-1")
	dctx := admittedContext(ctx, adm)

	daemon := h.openData(dctx, daemonRoute())
	daemon.sendFrame(daemon.frame(0, []byte("reg")))
	openRawDevice(t, h, dctx, deviceRoute()) // attached, and never reads
	daemon.expectRecv(5 * time.Second)

	body := make([]byte, payload)
	sendDone := make(chan struct{})
	go func() {
		defer close(sendDone)
		for i := 1; i <= frames; i++ {
			if err := daemon.stream.Send(daemon.frame(uint64(i), body)); err != nil {
				return
			}
		}
	}()
	select {
	case <-sendDone:
	case <-time.After(30 * time.Second):
		t.Fatal("a device that never reads held the daemon's sender for good")
	}
	waitFor(t, 10*time.Second, func() bool {
		return h.srv.PushedFrames(testWorkspace, "sess-1", "dev-1") == frames+2
	})
	if got := h.srv.BufferedFrames(testWorkspace, "sess-1", "dev-1"); got > bufferCap {
		t.Fatalf("buffered frames = %d, want at most the cap %d", got, bufferCap)
	}
}

// TestStuckDeviceDoesNotHoldBackAnotherRoute: a held-back sender blocks only
// its own stream. A second device of the same relay host keeps its traffic
// flowing while the first one's queue is full and unread (stall limit set far
// out, so the first sender really is held back the whole time).
func TestStuckDeviceDoesNotHoldBackAnotherRoute(t *testing.T) {
	const bufferCap = 5
	h := newHarnessWithOptions(t, bufferCap, WithSlowPeerStall(time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	adm := h.admit(ctx, testWorkspace, "daemon-key-1")
	dctx := admittedContext(ctx, adm)

	daemon1 := h.openData(dctx, daemonRoute())
	daemon1.sendFrame(daemon1.frame(0, []byte("reg")))
	openRawDevice(t, h, dctx, deviceRoute())
	daemon1.expectRecv(5 * time.Second)

	body := make([]byte, 64<<10)
	go func() {
		for i := 1; i <= 160; i++ {
			if err := daemon1.stream.Send(daemon1.frame(uint64(i), body)); err != nil {
				return
			}
		}
	}()
	waitFor(t, 10*time.Second, func() bool {
		return h.srv.BufferedFrames(testWorkspace, "sess-1", "dev-1") == bufferCap
	})

	daemon2 := h.openData(dctx, routeFor("sess-2", "dev-2", relaypb.Direction_DIRECTION_DAEMON_TO_DEVICE))
	device2 := h.openData(dctx, routeFor("sess-2", "dev-2", relaypb.Direction_DIRECTION_DEVICE_TO_DAEMON))
	daemon2.sendFrame(daemon2.frame(0, []byte("reg")))
	device2.sendFrame(device2.frame(0, []byte("reg")))
	device2.expectSeq(t, 5*time.Second, 0)
	daemon2.expectSeq(t, 5*time.Second, 0)
	for i := uint64(1); i <= 20; i++ {
		daemon2.sendFrame(daemon2.frame(i, []byte("x")))
		device2.expectSeq(t, 5*time.Second, i)
	}
	if got := h.srv.BufferedFrames(testWorkspace, "sess-1", "dev-1"); got > bufferCap {
		t.Fatalf("buffered frames = %d, want at most the cap %d", got, bufferCap)
	}
}

// TestHeldBackSenderReleasedWhenDeviceDetaches: a device that detaches while
// the sender is held back turns the queue back into the reconnect buffer: the
// sender is released instead of waiting for a peer that is gone.
func TestHeldBackSenderReleasedWhenDeviceDetaches(t *testing.T) {
	const bufferCap = 5
	h := newHarnessWithOptions(t, bufferCap, WithSlowPeerStall(time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	adm := h.admit(ctx, testWorkspace, "daemon-key-1")
	dctx := admittedContext(ctx, adm)

	daemon := h.openData(dctx, daemonRoute())
	daemon.sendFrame(daemon.frame(0, []byte("reg")))
	devCtx, devCancel := context.WithCancel(dctx)
	openRawDevice(t, h, devCtx, deviceRoute())
	daemon.expectRecv(5 * time.Second)

	body := make([]byte, 64<<10)
	sendDone := make(chan struct{})
	go func() {
		defer close(sendDone)
		for i := 1; i <= 160; i++ {
			if err := daemon.stream.Send(daemon.frame(uint64(i), body)); err != nil {
				return
			}
		}
	}()
	waitFor(t, 10*time.Second, func() bool {
		return h.srv.BufferedFrames(testWorkspace, "sess-1", "dev-1") == bufferCap
	})
	select {
	case <-sendDone:
		t.Fatal("sender finished although the attached device read nothing")
	case <-time.After(200 * time.Millisecond):
	}

	devCancel()
	select {
	case <-sendDone:
	case <-time.After(10 * time.Second):
		t.Fatal("sender still held back after the device detached")
	}
}
