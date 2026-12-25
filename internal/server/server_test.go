package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/greyeye/tallyman/internal/validate"
)

type fake struct {
	res *validate.Response
	err error
}

func (f fake) Run(context.Context, string, string) (*validate.Response, error) { return f.res, f.err }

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
	h := Handler(fake{res: &validate.Response{Result: "pass"}}, "s3cret", time.Second, log)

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
		"validator failed": {Handler(fake{err: errors.New("boom")}, "s3cret", time.Second, log),
			"s3cret", ok, 502},
		"empty server token": {Handler(fake{res: &validate.Response{}}, "", time.Second, log), "", ok, 401},
	} {
		if got := post(c.h, c.token, c.body).Code; got != c.code {
			t.Errorf("%s: got %d want %d", name, got, c.code)
		}
	}
}
