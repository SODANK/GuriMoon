package destiny

import (
	"math"
	"testing"
)

func warpBall() BallDesc {
	return BallDesc{
		EntityID:        7,
		Mode:            ModeWarp,
		Pos:             Vec3{X: 0},
		Vel:             Vec3{X: 500},
		TargetPos:       Vec3{X: 1e11},
		FollowRange:     15000,
		WarpEffectStamp: 1,
		WarpOwnerID:     1,
		SpeedFraction:   1,
	}
}

// A recorded landing wins: a lane slot can sit off the origin-target line (#32).
func TestBallDescForObserverWarpUsesLanding(t *testing.T) {
	bd := warpBall()
	bd.WarpLanding = Vec3{X: 1e11 - 15000, Y: 2500}
	got := BallDescForObserver(bd, nil)
	if got.Pos != bd.WarpLanding {
		t.Fatalf("Pos = %+v, want landing %+v", got.Pos, bd.WarpLanding)
	}
	if got.Mode != ModeStop || !got.Vel.IsZero() || !got.TargetPos.IsZero() || got.FollowRange != 0 {
		t.Fatalf("ball not demoted to a stopped ball: %+v", got)
	}
}

// With no landing recorded the ball parks at the warp-exit distance short of the
// target, toward where it came from, never on the target itself.
func TestBallDescForObserverWarpFallsBackToExitRange(t *testing.T) {
	bd := warpBall()
	got := BallDescForObserver(bd, nil)
	want := Vec3{X: 1e11 - 15000}
	if math.Abs(got.Pos.X-want.X) > 1e-3 || got.Pos.Y != 0 || got.Pos.Z != 0 {
		t.Fatalf("Pos = %+v, want %+v", got.Pos, want)
	}
	if d := bd.TargetPos.Sub(got.Pos).Len(); math.Abs(d-15000) > 1e-3 {
		t.Fatalf("parked %.3f m from target, want 15000", d)
	}
}

// No exit range (a warp straight to the landing point): park on the target.
func TestBallDescForObserverWarpZeroRange(t *testing.T) {
	bd := warpBall()
	bd.FollowRange = 0
	if got := BallDescForObserver(bd, nil); got.Pos != bd.TargetPos {
		t.Fatalf("Pos = %+v, want target %+v", got.Pos, bd.TargetPos)
	}
}

// Non-warp balls keep their position.
func TestBallDescForObserverStopUnchanged(t *testing.T) {
	bd := BallDesc{EntityID: 9, Mode: ModeStop, Pos: Vec3{X: 1, Y: 2, Z: 3}}
	if got := BallDescForObserver(bd, nil); got.Pos != bd.Pos {
		t.Fatalf("Pos = %+v, want %+v", got.Pos, bd.Pos)
	}
}
