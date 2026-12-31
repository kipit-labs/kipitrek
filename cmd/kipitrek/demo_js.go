package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"syscall/js"

	"github.com/kipit-labs/kipitrek/internal/config"
	"github.com/kipit-labs/kipitrek/internal/domain"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/overpass"
	"github.com/kipit-labs/kipitrek/internal/infrastructure/postgres"
	"github.com/kipit-labs/kipitrek/internal/usecase/summit"
)

// The website's demo: this server built for the browser (make demo), its database in the tab's memory. It answers the
// requests web/src/demo hands it instead of listening. What it asks of other servers, the page answers (services.ts).

func init() { demo = serveDemo }

// serveDemo calls the page's kipitReady(handle, weather) once it can answer; handle(method, url, headers, body) is a
// promise of {status, headers, body}, weather() of the hikes' weather being in. The page's own address and settings are
// in the environment.
func serveDemo() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	os.Stdout = nil // the log of requests
	ctx := context.Background()
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	if err := postgres.Migrate(ctx, db); err != nil {
		return err
	}
	app, err := wire(ctx, cfg, db, nil)
	if err != nil {
		return err
	}
	peaks := summit.NewService(postgres.NewPeakRepository(db), overpass.NewClient(overpass.DefaultURL), nil)
	if _, err := peaks.Import(ctx, domain.Bounds{MinLon: -180, MinLat: -90, MaxLon: 180, MaxLat: 90}); err != nil {
		return err
	}
	// The browser keeps no cookie of an answer made by a page.
	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	handle := promise(func(args []js.Value) (any, error) { return answer(ctx, app.router, jar, args) })
	app.weather.Pause = 0
	weather := promise(func([]js.Value) (any, error) {
		for {
			if n, err := app.weather.Fetch(ctx); n == 0 || err != nil {
				return nil, err
			}
		}
	})
	js.Global().Call("kipitReady", handle, weather)
	select {}
}

// promise is do as a function of the page's, which may wait.
func promise(do func(args []js.Value) (any, error)) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) any {
		return js.Global().Get("Promise").New(js.FuncOf(func(_ js.Value, settle []js.Value) any {
			go func() {
				res, err := do(args)
				if err != nil {
					settle[1].Invoke(err.Error())
					return
				}
				settle[0].Invoke(res)
			}()
			return nil
		}))
	})
}

func answer(ctx context.Context, h http.Handler, jar http.CookieJar, args []js.Value) (js.Value, error) {
	u, err := url.Parse(args[1].String())
	if err != nil {
		return js.Value{}, err
	}
	body := make([]byte, args[3].Length())
	js.CopyBytesToGo(body, args[3])
	req := httptest.NewRequestWithContext(ctx, args[0].String(), u.String(), bytes.NewReader(body))
	for i := range args[2].Length() {
		req.Header.Add(args[2].Index(i).Index(0).String(), args[2].Index(i).Index(1).String())
	}
	req.Header.Set("Origin", u.Scheme+"://"+u.Host)
	for _, c := range jar.Cookies(u) {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	defer res.Body.Close()
	jar.SetCookies(u, res.Cookies())
	res.Header.Del("Set-Cookie")

	headers := []any{}
	for k, vs := range res.Header {
		for _, v := range vs {
			headers = append(headers, []any{k, v})
		}
	}
	out := js.Global().Get("Uint8Array").New(rec.Body.Len())
	js.CopyBytesToJS(out, rec.Body.Bytes())
	return js.ValueOf(map[string]any{"status": res.StatusCode, "headers": headers, "body": out}), nil
}
