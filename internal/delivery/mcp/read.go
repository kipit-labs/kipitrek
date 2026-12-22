package mcp

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/usecase/hike"
)

func (t *tools) addReads(srv *mcp.Server) {
	no := false
	reads := func(name, title, description string) *mcp.Tool {
		return &mcp.Tool{Name: name, Title: title, Description: description,
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &no}}
	}
	add(t, srv, reads("list_hikes", "List hikes",
		"The person's hikes that match, at most 50 a page, with the totals of all that match. Sort by distance for the longest."), t.listHikes)
	add(t, srv, reads("get_hike", "Read a hike",
		"One hike: its figures, best times over standard distances, notes, labels and the summits it went over."), t.getHike)
	add(t, srv, reads("hike_stats", "Totals and records",
		"What the person walked and their records: over all years, year by year, or in one year, month by month. Planned hikes don't count."), t.stats)
	add(t, srv, reads("list_summits", "List summits",
		"The named summits the person's hikes went over, highest first, at most 200, with how often and when."), t.listSummits)
}

func km(m float64) float64 { return math.Round(m/10) / 100 }

func minutes(s int64) int64 { return (s + 30) / 60 }

func rounded(m *float64) *float64 {
	if m == nil {
		return nil
	}
	r := math.Round(*m)
	return &r
}

func date(at *time.Time) string {
	if at == nil {
		return ""
	}
	return at.UTC().Format(time.DateOnly)
}

// day parses a date input, zero for none.
func day(field, s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return d, inputError(field + " must be a date, YYYY-MM-DD")
	}
	return d, nil
}

type summary struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Date        string   `json:"date,omitempty" jsonschema:"none when the track has no times"`
	Planned     bool     `json:"planned,omitempty"`
	DistanceKm  float64  `json:"distanceKm"`
	GainM       float64  `json:"gainM"`
	DurationMin int64    `json:"durationMin,omitempty" jsonschema:"start to end, breaks included"`
	Labels      []string `json:"labels,omitempty"`
}

func summaryOf(h *domain.Hike) summary {
	return summary{ID: h.ID.String(), Name: h.Name, Date: date(h.StartedAt), Planned: h.Planned, DistanceKm: km(h.DistanceM),
		GainM: math.Round(h.ElevationGainM), DurationMin: minutes(h.DurationS), Labels: h.Labels}
}

type totals struct {
	Hikes      int     `json:"hikes"`
	Days       int     `json:"days" jsonschema:"distinct days with a hike"`
	DistanceKm float64 `json:"distanceKm"`
	GainM      float64 `json:"gainM"`
	TimeMin    int64   `json:"timeMin" jsonschema:"moving time where the track has it, else start to end"`
}

func totalsOf(hikes []domain.Hike) totals {
	s := hike.Sum(hikes)
	return totals{Hikes: s.Count, Days: s.Days, DistanceKm: km(s.DistanceM), GainM: math.Round(s.GainM), TimeMin: minutes(s.TimeS)}
}

const pageSize = 50

type listIn struct {
	From          string     `json:"from,omitempty" jsonschema:"the first day, YYYY-MM-DD"`
	To            string     `json:"to,omitempty" jsonschema:"the last day, YYYY-MM-DD, included"`
	Label         string     `json:"label,omitempty" jsonschema:"one of the labels on the hikes, whole"`
	Name          string     `json:"name,omitempty" jsonschema:"a part of the name"`
	MinDistanceKm float64    `json:"minDistanceKm,omitempty"`
	MaxDistanceKm float64    `json:"maxDistanceKm,omitempty"`
	MinGainM      float64    `json:"minGainM,omitempty" jsonschema:"elevation gain"`
	MaxGainM      float64    `json:"maxGainM,omitempty"`
	Planned       bool       `json:"planned,omitempty" jsonschema:"the hikes planned, instead of those done"`
	Sort          hike.Order `json:"sort,omitempty" jsonschema:"date (newest first, when left out), distance, elevation or duration (most first)"`
	Offset        int        `json:"offset,omitempty" jsonschema:"the next of the page before"`
}

type listOut struct {
	Hikes  []summary `json:"hikes"`
	Totals totals    `json:"totals" jsonschema:"of all the hikes that match, not this page's alone"`
	Next   int       `json:"next,omitempty" jsonschema:"the offset of the next page; none on the last"`
}

func (t *tools) listHikes(ctx context.Context, me uuid.UUID, in listIn) (listOut, error) {
	from, err := day("from", in.From)
	if err != nil {
		return listOut{}, err
	}
	to, err := day("to", in.To)
	if err != nil {
		return listOut{}, err
	}
	if !to.IsZero() {
		to = to.AddDate(0, 0, 1)
	}
	if !slices.Contains([]hike.Order{"", hike.ByDate, hike.ByDistance, hike.ByElevation, hike.ByDuration}, in.Sort) {
		return listOut{}, inputError("sort must be date, distance, elevation or duration")
	}
	if in.Offset < 0 {
		return listOut{}, inputError("offset can't be negative")
	}
	found, err := t.Hikes.Search(ctx, me, hike.Filter{From: from, To: to, Label: in.Label, Name: in.Name, MinDistanceM: in.MinDistanceKm * 1000,
		MaxDistanceM: in.MaxDistanceKm * 1000, MinGainM: in.MinGainM, MaxGainM: in.MaxGainM, Planned: in.Planned, Order: in.Sort})
	if err != nil {
		return listOut{}, err
	}
	out := listOut{Hikes: []summary{}, Totals: totalsOf(found)}
	page := found[min(in.Offset, len(found)):]
	if len(page) > pageSize {
		page = page[:pageSize]
		out.Next = in.Offset + pageSize
	}
	for i := range page {
		out.Hikes = append(out.Hikes, summaryOf(&page[i]))
	}
	return out, nil
}

type effort struct {
	DistanceKm float64 `json:"distanceKm"`
	TimeS      int     `json:"timeS" jsonschema:"in seconds"`
}

type peak struct {
	Name string   `json:"name"`
	EleM *float64 `json:"eleM,omitempty"`
}

type detail struct {
	summary
	LossM       float64  `json:"lossM"`
	LowestM     *float64 `json:"lowestM,omitempty"`
	HighestM    *float64 `json:"highestM,omitempty"`
	MovingMin   *int64   `json:"movingMin,omitempty" jsonschema:"breaks left out"`
	BestEfforts []effort `json:"bestEfforts,omitempty" jsonschema:"the fastest times over standard distances within the hike"`
	Notes       string   `json:"notes,omitempty"`
}

func detailOf(h *domain.Hike) detail {
	d := detail{summary: summaryOf(h), LossM: math.Round(h.ElevationLossM), LowestM: rounded(h.MinEleM), HighestM: rounded(h.MaxEleM), Notes: h.Notes}
	if h.MovingS != nil {
		m := minutes(*h.MovingS)
		d.MovingMin = &m
	}
	for _, e := range h.BestEfforts {
		d.BestEfforts = append(d.BestEfforts, effort{km(float64(e.DistanceM)), e.DurationS})
	}
	return d
}

type hikeIn struct {
	ID string `json:"id" jsonschema:"one of list_hikes'"`
}

type hikeOut struct {
	detail
	Summits []peak `json:"summits,omitempty"`
}

// own is the person's own hike of id.
func (t *tools) own(ctx context.Context, me uuid.UUID, id string) (*domain.Hike, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	return t.Hikes.Own(ctx, me, u)
}

func (t *tools) getHike(ctx context.Context, me uuid.UUID, in hikeIn) (hikeOut, error) {
	h, err := t.own(ctx, me, in.ID)
	if err != nil {
		return hikeOut{}, err
	}
	peaks, err := t.Summits.OnHike(ctx, me, h.ID)
	if err != nil {
		return hikeOut{}, err
	}
	out := hikeOut{detail: detailOf(h)}
	for _, p := range peaks {
		out.Summits = append(out.Summits, peak{p.Name, rounded(p.EleM)})
	}
	return out, nil
}

type statsIn struct {
	Year int `json:"year,omitempty" jsonschema:"one year; all of them when left out"`
}

type period struct {
	Period string `json:"period" jsonschema:"YYYY, or YYYY-MM"`
	totals
}

type fastest struct {
	effort
	Hike summary `json:"hike"`
}

type records struct {
	Longest     *summary  `json:"longest,omitempty"`
	MostGain    *summary  `json:"mostGain,omitempty"`
	Highest     *summary  `json:"highest,omitempty" jsonschema:"the hike that reached highest"`
	HighestM    *float64  `json:"highestM,omitempty"`
	LongestTime *summary  `json:"longestTime,omitempty"`
	Fastest     []fastest `json:"fastest,omitempty" jsonschema:"the best time over each standard distance"`
}

type statsOut struct {
	Totals totals `json:"totals" jsonschema:"over all years, hikes without a date included"`
	// Periods has those with hikes only.
	Periods []period `json:"periods" jsonschema:"oldest first; those without a hike are left out"`
	Records records  `json:"records"`
}

func (t *tools) stats(ctx context.Context, me uuid.UUID, in statsIn) (statsOut, error) {
	f, layout := hike.Filter{}, "2006"
	if in.Year != 0 {
		if in.Year < 1 || in.Year > 9999 {
			return statsOut{}, inputError("year must be four digits")
		}
		f.From = time.Date(in.Year, 1, 1, 0, 0, 0, 0, time.UTC)
		f.To, layout = f.From.AddDate(1, 0, 0), "2006-01"
	}
	hikes, err := t.Hikes.Search(ctx, me, f)
	if err != nil {
		return statsOut{}, err
	}
	by := map[string][]domain.Hike{}
	for _, h := range hikes {
		if h.StartedAt != nil {
			p := h.StartedAt.UTC().Format(layout)
			by[p] = append(by[p], h)
		}
	}
	out := statsOut{Totals: totalsOf(hikes), Periods: []period{}, Records: recordsOf(hikes)}
	for p, of := range by {
		out.Periods = append(out.Periods, period{p, totalsOf(of)})
	}
	slices.SortFunc(out.Periods, func(a, b period) int { return cmp.Compare(a.Period, b.Period) })
	return out, nil
}

func recordsOf(hikes []domain.Hike) records {
	best := hike.Best(hikes)
	of := func(h *domain.Hike) *summary {
		if h == nil {
			return nil
		}
		s := summaryOf(h)
		return &s
	}
	out := records{Longest: of(best.Longest), MostGain: of(best.MostGain), Highest: of(best.Highest), LongestTime: of(best.LongestTime)}
	if best.Highest != nil {
		out.HighestM = rounded(best.Highest.MaxEleM)
	}
	for _, f := range best.Fastest {
		out.Fastest = append(out.Fastest, fastest{effort{km(float64(f.DistanceM)), f.DurationS}, summaryOf(f.Hike)})
	}
	return out
}

const maxSummits = 200

type reached struct {
	peak
	Times int    `json:"times" jsonschema:"how many of the hikes went over it"`
	First string `json:"first,omitempty" jsonschema:"the first day"`
	Last  string `json:"last,omitempty"`
}

type summitsOut struct {
	Summits []reached `json:"summits"`
	Total   int       `json:"total" jsonschema:"all of them, when more than are listed"`
}

func (t *tools) listSummits(ctx context.Context, me uuid.UUID, in statsIn) (summitsOut, error) {
	all, err := t.Summits.OfUser(ctx, me)
	if err != nil {
		return summitsOut{}, err
	}
	hikes, err := t.Hikes.Search(ctx, me, hike.Filter{})
	if err != nil {
		return summitsOut{}, err
	}
	own := map[uuid.UUID]bool{}
	for _, h := range hikes {
		own[h.ID] = in.Year == 0 || h.StartedAt != nil && h.StartedAt.UTC().Year() == in.Year
	}
	out := summitsOut{Summits: []reached{}}
	for _, s := range all {
		r := reached{peak: peak{s.Peak.Name, rounded(s.Peak.EleM)}}
		for _, v := range s.Visits {
			if !own[v.HikeID] {
				continue
			}
			r.Times++
			if d := date(v.StartedAt); d != "" {
				r.First = min(cmp.Or(r.First, d), d)
				r.Last = max(r.Last, d)
			}
		}
		if r.Times > 0 {
			out.Summits = append(out.Summits, r)
		}
	}
	ele := func(r reached) float64 {
		if r.EleM == nil {
			return math.Inf(-1)
		}
		return *r.EleM
	}
	slices.SortStableFunc(out.Summits, func(a, b reached) int { return cmp.Compare(ele(b), ele(a)) })
	out.Total = len(out.Summits)
	out.Summits = out.Summits[:min(maxSummits, out.Total)]
	return out, nil
}
