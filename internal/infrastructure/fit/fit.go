// Package fit turns FIT files, the binary format watches record in, into GPX.
package fit

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/muktihari/fit/decoder"
	"github.com/muktihari/fit/profile/basetype"
	"github.com/muktihari/fit/profile/mesgdef"
	"github.com/muktihari/fit/profile/typedef"
	"github.com/muktihari/fit/profile/untyped/mesgnum"
	"github.com/muktihari/fit/proto"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

// maxPoints is about 55 hours at a point per second. A point is some 10 times bigger in GPX than in FIT: without a
// limit, a file of the largest size allowed would fill the memory.
const maxPoints = 200_000

// Is reports whether data is a FIT file, by the mark its header holds.
func Is(data []byte) bool { return len(data) >= 12 && string(data[8:12]) == ".FIT" }

// ToGPX returns a FIT activity or course as GPX 1.1, with its sensor data as Garmin extensions. A pause starts a new
// segment, and what was recorded without a position is left out.
func ToGPX(data []byte) ([]byte, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t := &track{stop: cancel}
	// Without expansion, which would write the coarse altitude over the enhanced one.
	dec := decoder.New(bytes.NewReader(data), decoder.WithMesgListener(t), decoder.WithBroadcastOnly(), decoder.WithNoComponentExpansion())
	for dec.Next() { // one file may hold several, one after the other
		if _, err := dec.DecodeWithContext(ctx); err != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrInvalidGPX, err) //nolint:errorlint // keep the library's errors inside the adapter
		}
	}

	if t.count > maxPoints {
		return nil, fmt.Errorf("%w: more than %d points", domain.ErrInvalidGPX, maxPoints)
	}

	var out bytes.Buffer
	out.WriteString(xml.Header + `<gpx version="1.1" creator="kipitrek" xmlns="http://www.topografix.com/GPX/1/1"` +
		` xmlns:gpxtpx="http://www.garmin.com/xmlschemas/TrackPointExtension/v1"><trk><name>`)
	_ = xml.EscapeText(&out, []byte(t.title()))
	out.WriteString("</name><trkseg>")
	out.Write(t.points.Bytes())
	out.WriteString("</trkseg></trk></gpx>\n")
	return out.Bytes(), nil
}

// track gathers what the messages of a file say of the hike, in the order they come.
type track struct {
	points bytes.Buffer
	count  int
	paused bool
	name   string // of a course; activities have none
	sport  string
	start  time.Time
	stop   func()
}

func (t *track) title() string {
	if t.name != "" || t.sport == "" || t.start.IsZero() {
		return t.name
	}
	return t.sport + " " + t.start.Format(time.DateOnly)
}

// OnMesg implements decoder.MesgListener.
func (t *track) OnMesg(m proto.Message) {
	switch m.Num {
	case mesgnum.Record:
		t.add(mesgdef.NewRecord(&m))
	case mesgnum.Event:
		if e := mesgdef.NewEvent(&m); e.Event == typedef.EventTimer { // stopped or started again
			t.paused = true
		}
	case mesgnum.Course:
		t.name = mesgdef.NewCourse(&m).Name
	case mesgnum.Session:
		if s := mesgdef.NewSession(&m); t.sport == "" && s.Sport != typedef.SportInvalid && s.Sport != typedef.SportGeneric {
			name := strings.ReplaceAll(s.Sport.String(), "_", " ")
			t.sport = strings.ToUpper(name[:1]) + name[1:]
		}
	}
}

func (t *track) add(r *mesgdef.Record) {
	lat, lon := r.PositionLatDegrees(), r.PositionLongDegrees()
	if math.IsNaN(lat) || math.IsNaN(lon) || math.Abs(lat) > 90 {
		return
	}
	if t.count++; t.count > maxPoints {
		t.stop()
		return
	}
	if t.paused && t.count > 1 {
		t.points.WriteString("</trkseg><trkseg>")
	}
	t.paused = false

	fmt.Fprintf(&t.points, `<trkpt lat="%.7f" lon="%.7f">`, lat, lon)
	ele := r.EnhancedAltitudeScaled()
	if math.IsNaN(ele) {
		ele = r.AltitudeScaled()
	}
	if !math.IsNaN(ele) {
		fmt.Fprintf(&t.points, "<ele>%.1f</ele>", ele)
	}
	if !r.Timestamp.IsZero() {
		if t.start.IsZero() {
			t.start = r.Timestamp.UTC()
		}
		fmt.Fprintf(&t.points, "<time>%s</time>", r.Timestamp.UTC().Format(time.RFC3339))
	}
	var sensors string // in the order the extension's schema wants
	if r.Temperature != basetype.Sint8Invalid {
		sensors += fmt.Sprintf("<gpxtpx:atemp>%d</gpxtpx:atemp>", r.Temperature)
	}
	if r.HeartRate != basetype.Uint8Invalid {
		sensors += fmt.Sprintf("<gpxtpx:hr>%d</gpxtpx:hr>", r.HeartRate)
	}
	if r.Cadence != basetype.Uint8Invalid {
		sensors += fmt.Sprintf("<gpxtpx:cad>%d</gpxtpx:cad>", r.Cadence)
	}
	if sensors != "" {
		t.points.WriteString("<extensions><gpxtpx:TrackPointExtension>" + sensors + "</gpxtpx:TrackPointExtension></extensions>")
	}
	t.points.WriteString("</trkpt>")
}
