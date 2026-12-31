package update

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReleaseHub(t *testing.T) {
	b := []byte("corrupt zip")
	a := Artifact{"art_test", int64(len(b)), digest(b), "/api/v1/artifacts/art_test/download", "openwrt", "x86_64", "zip", "ipk"}
	r := Result{true, "content_changed", "0.1.0", 2, "同版更新", "stable", false, false, a}
	var requests int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "" {
			t.Error("unexpected authorization")
		}
		switch req.URL.Path {
		case "/api/v1/apps/hayate/update-check":
			var q map[string]any
			if req.Method != "POST" || json.NewDecoder(req.Body).Decode(&q) != nil || q["sha256"] != digest(nil) || q["arch"] != "x86_64" || q["variant"] != "ipk" || q["channel"] != "stable" {
				t.Error(q)
			}
			json.NewEncoder(w).Encode(r)
		case "/api/v1/artifacts/art_test/download":
			requests++
			w.Write(b)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state")
	c := Client{srv.URL, "x86_64", "ipk", path, srv.Client()}
	if err := save(path, Identity{"0.1.0", 1, "old", digest(nil)}); err != nil {
		t.Fatal(err)
	}
	prev, _ := os.ReadFile(path)
	got, e := c.Check()
	if e != nil || !got.Available || got.Notes != "同版更新" {
		t.Fatal(e)
	}
	blocked := func([]string) error { t.Fatal("unverified install"); return nil }
	for _, change := range []func(*Result){
		func(x *Result) { x.Available = false },
		func(x *Result) { x.Rollback = true },
		func(x *Result) { x.Reason = "identity_required" },
		func(x *Result) { x.Artifact.URL = "https://invalid.test/api/v1/f" },
	} {
		v := got
		change(&v)
		if c.Install(v, blocked) == nil {
			t.Fatal(v)
		}
	}
	if requests != 0 {
		t.Fatal("unexpected download")
	}
	for _, change := range []func(*Result){
		func(x *Result) { x.Artifact.Size++ },
		func(x *Result) { x.Artifact.Size-- },
		func(x *Result) { x.Artifact.SHA = digest(nil) },
		func(x *Result) {},
	} {
		v := got
		change(&v)
		if c.Install(v, blocked) == nil {
			t.Fatal(v)
		}
	}
	after, _ := os.ReadFile(path)
	if string(prev) != string(after) {
		t.Fatal("identity changed on failure")
	}
}

// Integration test accepts a signed bundle from the actual publication job.
func TestSignedBundle(t *testing.T) {
	file := os.Getenv("HAYATE_TEST_BUNDLE")
	if file == "" {
		t.Skip("set HAYATE_TEST_BUNDLE to an x86_64 IPK update")
	}
	b, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { w.Write(b) }))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state")
	c := Client{srv.URL, "x86_64", "ipk", path, srv.Client()}
	c.HTTP.Timeout = 10 * time.Second
	r := Result{Available: true, Version: "0.1.0", Revision: 2, Artifact: Artifact{ID: "v2", SHA: digest(b), Size: int64(len(b)), URL: "/api/v1/test"}}
	fail := errors.New("installer failed")
	if err := c.Install(r, func(files []string) error { return fail }); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unexpected state")
	}
	if err := c.Install(r, func(files []string) error {
		if len(files) != 2 {
			t.Fatal(files)
		}
		for _, f := range files {
			if _, e := os.Stat(f); e != nil {
				t.Fatal(e)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var state Identity
	data, _ := os.ReadFile(path)
	if json.Unmarshal(data, &state) != nil || state.SHA != digest(b) || state.ID != "v2" || state.Revision != 2 {
		t.Fatal(state)
	}
}
