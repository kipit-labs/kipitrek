package http

import (
	"io"
	"log"
	"net/http"

	chimw "github.com/go-chi/chi/v5/middleware"
)

// requestLogger is chi's request log, with the values of the secrets a URL can carry replaced: an emailed link's
// token, the provider's code.
func requestLogger(w io.Writer) func(http.Handler) http.Handler {
	return chimw.RequestLogger(redacted{&chimw.DefaultLogFormatter{Logger: log.New(w, "", log.LstdFlags), NoColor: true}})
}

type redacted struct{ chimw.LogFormatter }

func (f redacted) NewLogEntry(r *http.Request) chimw.LogEntry {
	q := r.URL.Query()
	if !q.Has("token") && !q.Has("code") {
		return f.LogFormatter.NewLogEntry(r)
	}
	for _, k := range []string{"token", "code"} {
		if q.Has(k) {
			q.Set(k, "redacted")
		}
	}
	c, u := *r, *r.URL
	u.RawQuery = q.Encode()
	c.URL, c.RequestURI = &u, u.RequestURI()
	return f.LogFormatter.NewLogEntry(&c)
}
