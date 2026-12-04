package domain

import "time"

// ParsedTrack is the result of parsing a GPS track file.
type ParsedTrack struct {
	Name           string
	Segments       []Segment
	DistanceM      float64
	ElevationGainM float64
	ElevationLossM float64
	StartedAt      *time.Time
	DurationS      int64
}

type TrackParser interface {
	Parse(data []byte) (*ParsedTrack, error)
	// Samples returns every point with its optional sensor data.
	Samples(data []byte) ([]Sample, error)
	// Route returns the file with only its geometry and elevation, dropping
	// timestamps and sensor data.
	Route(data []byte) ([]byte, error)
}
