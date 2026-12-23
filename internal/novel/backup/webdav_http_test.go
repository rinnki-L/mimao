package backup_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"sync"
	"testing"

	"github.com/rinnki-L/mimao/internal/novel/backup"
)

// davState is a tiny in-memory WebDAV server: GET/PUT/MKCOL with optional Basic
// auth, plus a special /boom path that always returns 500.
type davState struct {
	mu       sync.Mutex
	files    map[string]string
	dirs     map[string]bool
	mkcolHit int
	user     string
	pass     string
}

func newDAVServer(t *testing.T, user, pass string) (*httptest.Server, *davState) {
	t.Helper()
	st := &davState{files: map[string]string{}, dirs: map[string]bool{"/": true}, user: user, pass: pass}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if st.user != "" || st.pass != "" {
			u, p, ok := r.BasicAuth()
			if !ok || u != st.user || p != st.pass {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		p := r.URL.Path
		if p == "/boom" {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			if body, ok := st.files[p]; ok {
				_, _ = w.Write([]byte(body))
				return
			}
			http.NotFound(w, r)
		case http.MethodPut:
			parent := path.Dir(p)
			if !st.dirs[parent] {
				w.WriteHeader(http.StatusConflict)
				return
			}
			body, _ := io.ReadAll(r.Body)
			st.files[p] = string(body)
			w.WriteHeader(http.StatusCreated)
		case "MKCOL":
			st.mkcolHit++
			st.dirs[p] = true
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, st
}

func TestHTTPClientPutGet(t *testing.T) {
	srv, st := newDAVServer(t, "alice", "s3cret")
	client := backup.NewHTTPClient(srv.Client())
	ctx := context.Background()
	url := srv.URL + "/books/backup.json"

	if err := client.Put(ctx, url, "alice", "s3cret", "hello-dav"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	// Parent collection was auto-created with MKCOL before the retried PUT.
	if st.mkcolHit == 0 {
		t.Fatal("expected MKCOL to be used to create the directory")
	}
	got, err := client.Get(ctx, url, "alice", "s3cret")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != "hello-dav" {
		t.Fatalf("Get = %q", got)
	}
}

func TestHTTPClientGetMissingIsNotFound(t *testing.T) {
	srv, _ := newDAVServer(t, "", "")
	client := backup.NewHTTPClient(srv.Client())
	_, err := client.Get(context.Background(), srv.URL+"/nope.json", "", "")
	var davErr *backup.WebDAVError
	if !errors.As(err, &davErr) || davErr.Kind != backup.ErrNotFound {
		t.Fatalf("missing file error = %v, want ErrNotFound", err)
	}
}

func TestHTTPClientUnauthorized(t *testing.T) {
	srv, _ := newDAVServer(t, "alice", "s3cret")
	client := backup.NewHTTPClient(srv.Client())
	_, err := client.Get(context.Background(), srv.URL+"/x.json", "alice", "wrong")
	var davErr *backup.WebDAVError
	if !errors.As(err, &davErr) || davErr.Kind != backup.ErrUnauthorized {
		t.Fatalf("unauthorized error = %v, want ErrUnauthorized", err)
	}
}

func TestHTTPClientServerError(t *testing.T) {
	srv, _ := newDAVServer(t, "", "")
	client := backup.NewHTTPClient(srv.Client())
	_, err := client.Get(context.Background(), srv.URL+"/boom", "", "")
	var davErr *backup.WebDAVError
	if !errors.As(err, &davErr) || davErr.Kind != backup.ErrServer || davErr.StatusCode != 500 {
		t.Fatalf("server error = %+v, want ErrServer/500", err)
	}
}
