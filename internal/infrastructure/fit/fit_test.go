package fit

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/muktihari/fit/encoder"
	"github.com/muktihari/fit/profile/mesgdef"
	"github.com/muktihari/fit/profile/typedef"
	"github.com/muktihari/fit/proto"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

var start = time.Date(2026, 5, 2, 8, 0, 0, 0, time.UTC)

func at(second int) time.Time { return start.Add(time.Duration(second) * time.Second) }

// point is a record a second, 11 m further north each.
func point(second int) *mesgdef.Record {
	return mesgdef.NewRecord(nil).SetTimestamp(at(second)).SetPositionLatDegrees(45.9 + float64(second)*0.0001).SetPositionLongDegrees(6.8)
}

func timer(second int, t typedef.EventType) *mesgdef.Event {
	return mesgdef.NewEvent(nil).SetTimestamp(at(second)).SetEvent(typedef.EventTimer).SetEventType(t)
}

// file encodes a FIT file of the type with these messages.
func file(t *testing.T, kind typedef.File, messages ...interface {
	ToMesg(*mesgdef.Options) proto.Message
}) []byte {
	t.Helper()
	fit := proto.FIT{Messages: []proto.Message{mesgdef.NewFileId(nil).SetType(kind).SetManufacturer(typedef.ManufacturerGarmin).SetTimeCreated(start).ToMesg(nil)}}
	for _, m := range messages {
		fit.Messages = append(fit.Messages, m.ToMesg(nil))
	}
	var out bytes.Buffer
	if err := encoder.New(&out).Encode(&fit); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestActivity(t *testing.T) {
	data := file(t, typedef.FileActivity,
		timer(0, typedef.EventTypeStart),
		mesgdef.NewRecord(nil).SetTimestamp(at(0)).SetHeartRate(90), // no position yet
		point(1).SetEnhancedAltitudeScaled(1500.4).SetAltitudeScaled(9).SetHeartRate(120).SetCadence(55).SetTemperature(-3),
		point(2).SetAltitudeScaled(1501),
		timer(3, typedef.EventTypeStopAll), timer(600, typedef.EventTypeStart),
		point(600), point(601),
		mesgdef.NewSession(nil).SetTimestamp(at(602)).SetStartTime(start).SetSport(typedef.SportHiking),
	)
	if !Is(data) {
		t.Fatal("not taken for a FIT file")
	}
	got, err := ToGPX(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<name>Hiking 2026-05-02</name><trkseg><trkpt lat=\"45.9001",
		"<ele>1500.4</ele><time>2026-05-02T08:00:01Z</time><extensions><gpxtpx:TrackPointExtension>" +
			"<gpxtpx:atemp>-3</gpxtpx:atemp><gpxtpx:hr>120</gpxtpx:hr><gpxtpx:cad>55</gpxtpx:cad></gpxtpx:TrackPointExtension></extensions></trkpt>",
		"<ele>1501.0</ele><time>2026-05-02T08:00:02Z</time></trkpt></trkseg><trkseg><trkpt",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	if points, segments := strings.Count(string(got), "<trkpt"), strings.Count(string(got), "<trkseg>"); points != 4 || segments != 2 {
		t.Errorf("%d points in %d segments, want 4 in 2", points, segments)
	}
}

func TestCourseKeepsItsName(t *testing.T) {
	got, err := ToGPX(file(t, typedef.FileCourse, mesgdef.NewCourse(nil).SetName("Lac <Blanc>").SetSport(typedef.SportHiking), point(1), point(2)))
	if err != nil || !strings.Contains(string(got), "<name>Lac &lt;Blanc&gt;</name>") {
		t.Errorf("%s, %v", got, err)
	}
}

func TestRejected(t *testing.T) {
	good := file(t, typedef.FileActivity, point(1), point(2))
	corrupt := bytes.Clone(good)
	corrupt[len(corrupt)/2] ^= 0xff
	long := make([]interface {
		ToMesg(*mesgdef.Options) proto.Message
	}, maxPoints+1)
	for i := range long {
		long[i] = point(i % 1000)
	}
	for name, data := range map[string][]byte{
		"cut": good[:len(good)-10], "header alone": good[:14], "corrupt": corrupt, "too long": file(t, typedef.FileActivity, long...),
		"another after it, cut": append(bytes.Clone(good), good[:20]...),
	} {
		if _, err := ToGPX(data); !errors.Is(err, domain.ErrInvalidGPX) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	for _, data := range []string{"", "<gpx></gpx>", strings.Repeat("x", 20)} {
		if Is([]byte(data)) {
			t.Errorf("%q taken for a FIT file", data)
		}
	}
}

func FuzzToGPX(f *testing.F) {
	f.Add([]byte("\x0e\x20\x00\x00\x00\x00\x00\x00.FIT\x00\x00"))
	f.Fuzz(func(_ *testing.T, data []byte) { _, _ = ToGPX(data) })
}
