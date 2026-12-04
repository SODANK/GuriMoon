package destiny

import (
	"io"
	"net"
	"testing"

	"gurimoon/marshal"
	evenet "gurimoon/net"
)

// queueTestPilot is a connected pilot whose packets are read and discarded.
func queueTestPilot(t *testing.T) *Entity {
	t.Helper()
	a, b := net.Pipe()
	go func() { _, _ = io.Copy(io.Discard, b) }()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	e := &Entity{ID: 1, IsPlayer: true, Conn: evenet.NewConn(a)}
	e.stateSent = true // SetState delivered: KnowsBall answers from the known set
	return e
}

func pendingKeys(e *Entity) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	keys := make([]string, len(e.pendingActions))
	for i, pa := range e.pendingActions {
		keys[i] = pa.key
	}
	return keys
}

// A death removal for a ball whose AddBalls never left cancels both: the client
// never saw the ball, and a RemoveBalls for it would log on the client.
func TestQueueTerminalRemoveStopCancelsPendingAdd(t *testing.T) {
	p := queueTestPilot(t)
	p.ClaimUnknownBalls(50)
	p.QueueAddBalls("catchup", BallDesc{EntityID: 50, Mode: ModeStop}, SlimItem{ItemID: 50}, DamageState{})
	if !p.HasPendingAdd(50) {
		t.Fatal("add not queued")
	}

	p.QueueTerminalRemoveStop(50, Vec3{X: 1}, BallDesc{EntityID: 50, Mode: ModeStop})

	if keys := pendingKeys(p); len(keys) != 0 {
		t.Fatalf("queue = %v, want empty", keys)
	}
	if p.KnowsBall(50) {
		t.Fatal("ball still known after its undelivered add was cancelled")
	}
}

// Queued, the removal keeps the urgent packet's order: the witness's own Stop,
// the dying ball parked, the explosion, the removal; the ball is retired once
// the packet has left.
func TestQueueTerminalRemoveStopOrderAndRetire(t *testing.T) {
	p := queueTestPilot(t)
	p.MarkBallsKnown(60)
	lead := BuildSimpleAction("Stop", marshal.PyInt{Value: 1})

	p.QueueTerminalRemoveStop(60, Vec3{X: 5}, BallDesc{EntityID: 60, Mode: ModeStop}, lead)

	want := []string{"deathlead:60:0", "deathstop:60", "deathpark:60", "boom:60", "rm:60"}
	got := pendingKeys(p)
	if len(got) != len(want) {
		t.Fatalf("queue = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("queue = %v, want %v", got, want)
		}
	}
	if !p.KnowsBall(60) {
		t.Fatal("ball forgotten before the removal left")
	}

	if !p.FlushQueuedActions(0, true) {
		t.Fatal("flush sent nothing")
	}
	if p.KnowsBall(60) {
		t.Fatal("ball still known after the removal left")
	}
	if keys := pendingKeys(p); len(keys) != 0 {
		t.Fatalf("queue after flush = %v, want empty", keys)
	}
}

// A rigid ball never moved: nothing to park, only the explosion and removal.
func TestQueueTerminalRemoveStopRigid(t *testing.T) {
	p := queueTestPilot(t)
	p.MarkBallsKnown(70)

	p.QueueTerminalRemoveStop(70, Vec3{}, BallDesc{EntityID: 70, Mode: ModeRigid})

	got := pendingKeys(p)
	if len(got) != 2 || got[0] != "boom:70" || got[1] != "rm:70" {
		t.Fatalf("queue = %v, want [boom:70 rm:70]", got)
	}
}

// Effects queued behind a catch-up AddBalls ride after it, and the ball counts
// as pending until the add leaves (sendNPCFX and queueFXForBubble key off this).
func TestCatchupAddPrecedesQueuedFX(t *testing.T) {
	p := queueTestPilot(t)
	p.ClaimUnknownBalls(80)
	fx := BuildSimpleAction("OnSpecialFX", marshal.PyInt{Value: 80})
	p.QueueAddBalls("catchup", BallDesc{EntityID: 80, Mode: ModeStop}, SlimItem{ItemID: 80}, DamageState{})
	p.QueueAction("npcfx:80", 80, fx)

	if !p.HasPendingAdd(80) {
		t.Fatal("ball 80 not pending")
	}
	got := pendingKeys(p)
	if len(got) != 2 || got[0] != "catchup" || got[1] != "npcfx:80" {
		t.Fatalf("queue = %v, want [catchup npcfx:80]", got)
	}
	if !p.FlushQueuedActions(0, true) {
		t.Fatal("flush sent nothing")
	}
	if p.HasPendingAdd(80) {
		t.Fatal("add still pending after the flush")
	}
}

// A lingering ship whose client is gone must not mint on every tick: the flush
// drops the queue and leaves the stamp lead where it was.
func TestFlushOnClosedConnDropsQueueWithoutMinting(t *testing.T) {
	p := queueTestPilot(t)
	p.MarkBallsKnown(90)
	p.QueueAction("npcfx:90", 90, BuildSimpleAction("OnSpecialFX", marshal.PyInt{Value: 90}))
	_ = p.Conn.Close()
	before := p.StampLead()

	for i := 0; i < 5; i++ {
		if p.FlushQueuedActions(0, true) {
			t.Fatal("flush reported a send on a closed connection")
		}
	}
	if keys := pendingKeys(p); len(keys) != 0 {
		t.Fatalf("queue = %v, want empty", keys)
	}
	if after := p.StampLead(); after != before {
		t.Fatalf("lead %+d -> %+d, want no mint", before, after)
	}
}
