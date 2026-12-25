package argo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestManifests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", 401)
			return
		}
		if r.URL.Path != "/api/v1/applications/podinfo-test/manifests" || r.URL.Query().Get("revision") != "abc" {
			http.Error(w, "bad "+r.URL.String(), 400)
			return
		}
		w.Write([]byte(`{"manifests":["{\"kind\":\"Service\"}"]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "tok", time.Second)
	got, err := c.Manifests(context.Background(), "podinfo-test", "abc")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := New(srv.URL, "bad", time.Second).Manifests(context.Background(), "podinfo-test", "abc"); err == nil {
		t.Fatal("want auth error")
	}
	if _, err := c.Manifests(context.Background(), "other", "abc"); err == nil {
		t.Fatal("want error on 400")
	}
}
