package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/greyeye/tallyman/internal/git"
	"github.com/greyeye/tallyman/internal/kargo"
	"github.com/greyeye/tallyman/internal/validate"
)

type fake struct {
	res *validate.Response
	err error
}

func (f fake) Run(context.Context, validate.Request) (*validate.Response, error) { return f.res, f.err }

func post(h http.Handler, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/validate", strings.NewReader(body))
	if token != "" {
		req.Header.Set("X-Tallyman-Token", token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestValidate(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sha := strings.Repeat("a", 40)
	ok := `{"app":"podinfo-test","candidate":"` + sha + `"}`
	h := Handler(fake{res: &validate.Response{Result: "pass"}}, Options{Token: "s3cret", Timeout: time.Second, Log: log})

	for name, c := range map[string]struct {
		h     http.Handler
		token string
		body  string
		code  int
	}{
		"ok":          {h, "s3cret", ok, 200},
		"no token":    {h, "", ok, 401},
		"bad token":   {h, "nope", ok, 401},
		"bad sha":     {h, "s3cret", `{"app":"a","candidate":"abc"}`, 400},
		"bad app":     {h, "s3cret", `{"app":"../x","candidate":"` + sha + `"}`, 400},
		"extra field": {h, "s3cret", `{"app":"a","candidate":"` + sha + `","x":1}`, 400},
		"validator failed": {Handler(fake{err: errors.New("boom")}, Options{Token: "s3cret", Timeout: time.Second, Log: log}),
			"s3cret", ok, 502},
		"empty server token": {Handler(fake{res: &validate.Response{}}, Options{Timeout: time.Second, Log: log}), "", ok, 401},
	} {
		if got := post(c.h, c.token, c.body).Code; got != c.code {
			t.Errorf("%s: got %d want %d", name, got, c.code)
		}
	}
}

// recorder keeps the request the handler passed on.
type recorder struct {
	got *validate.Request
	err error
}

func (r *recorder) Run(_ context.Context, req validate.Request) (*validate.Response, error) {
	r.got = &req
	return &validate.Response{Result: "pass"}, r.err
}

// promos knows one running promotion: httpbin's test.p1.
type promos struct{ err error }

func (p promos) Check(_ context.Context, project, promotion, _ string) (string, string, error) {
	if p.err != nil {
		return "", "", p.err
	}
	if project != "httpbin" || promotion != "test.p1" {
		return "", "", fmt.Errorf("%w: no promotion %s", kargo.ErrRejected, promotion)
	}
	return "httpbin-test", "candidate/httpbin-test/test.p1", nil
}

func TestValidateWithPromotionCheck(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sha := strings.Repeat("a", 40)
	body := func(fields string) string { return `{"candidate":"` + sha + `"` + fields + `}` }
	promo := `,"project":"httpbin","promotion":"test.p1"`

	for name, c := range map[string]struct {
		body    string
		checker promos
		runErr  error
		code    int
	}{
		"app from the promotion": {body: body(promo), code: 200},
		"matching app":           {body: body(promo + `,"app":"httpbin-test"`), code: 200},
		"other app":              {body: body(promo + `,"app":"podinfo-prod"`), code: 403},
		"unknown promotion":      {body: body(`,"project":"httpbin","promotion":"test.old"`), code: 403},
		"no promotion":           {body: body(`,"app":"httpbin-test"`), code: 400},
		"bad project":            {body: body(`,"project":"../x","promotion":"test.p1"`), code: 400},
		"not the branch tip":     {body: body(promo), runErr: fmt.Errorf("sync: %w", git.ErrNotBranchTip), code: 403},
		"kubernetes down":        {body: body(promo), checker: promos{err: errors.New("unavailable")}, code: 502},
	} {
		r := &recorder{err: c.runErr}
		h := Handler(r, Options{Token: "s3cret", Timeout: time.Second, Log: log, Promotions: c.checker})
		if got := post(h, "s3cret", c.body).Code; got != c.code {
			t.Errorf("%s: got %d want %d", name, got, c.code)
			continue
		}
		if c.code == 200 {
			want := validate.Request{App: "httpbin-test", Candidate: sha, Branch: "candidate/httpbin-test/test.p1"}
			if r.got == nil || *r.got != want {
				t.Errorf("%s: ran %+v, want %+v", name, r.got, want)
			}
		}
	}
}
