package domain

const (
	// PaceStep is how wide a PaceBucket is, in percent of gradient.
	PaceStep = 5
	// MaxPaceGradient is the last bucket either way, which steeper ground counts in.
	MaxPaceGradient = 40
)

// PaceBucket is the ground a track covers around one gradient, in percent, negative downhill, and the time walking it
// took, without the stops: 0 when the track has no times.
type PaceBucket struct {
	Gradient  int     `json:"gradient"`
	DistanceM float64 `json:"distanceM"`
	MovingS   float64 `json:"movingS"`
}
