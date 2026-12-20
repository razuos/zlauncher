package modrinth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New("zlauncher/test")
	c.BaseURL = srv.URL
	return c
}

func TestSearchSendsQueryFacetsAndUserAgent(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("query") != "a&b c" {
			t.Errorf("query = %q", q.Get("query"))
		}
		if q.Get("facets") != `[["project_type:mod"],["categories:fabric"],["versions:26.4"]]` {
			t.Errorf("facets = %q", q.Get("facets"))
		}
		if q.Get("limit") != "20" {
			t.Errorf("limit = %q", q.Get("limit"))
		}
		if r.Header.Get("User-Agent") != "zlauncher/test" {
			t.Errorf("user-agent = %q", r.Header.Get("User-Agent"))
		}
		io.WriteString(w, `{"hits":[{"project_id":"AANobbMI","title":"Sodium","icon_url":"https://x/i.png","downloads":5}]}`)
	})

	hits, err := c.Search(context.Background(), "a&b c", [][]string{{"project_type:mod"}, {"categories:fabric"}, {"versions:26.4"}}, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %d, want 1", len(hits))
	}
	h := hits[0]
	if h.ProjectID != "AANobbMI" || h.Title != "Sodium" || h.IconURL != "https://x/i.png" || h.Downloads != 5 {
		t.Errorf("hit = %+v", h)
	}
}

func TestProjectVersionsParams(t *testing.T) {
	var calls int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/project/P1/version" {
			t.Errorf("path = %q", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("loaders") != `["fabric"]` {
			t.Errorf("loaders = %q", q.Get("loaders"))
		}
		if q.Get("game_versions") != `["26.4"]` {
			t.Errorf("game_versions = %q", q.Get("game_versions"))
		}
		if q.Get("include_changelog") != "false" {
			t.Errorf("include_changelog = %q", q.Get("include_changelog"))
		}
		io.WriteString(w, `[{"id":"V1","project_id":"P1"}]`)
	})

	vs, err := c.ProjectVersions(context.Background(), "P1", []string{"fabric"}, []string{"26.4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 1 || vs[0].ID != "V1" {
		t.Errorf("versions = %+v", vs)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestProjectVersionsOmitsNilGameVersions(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.URL.Query()["game_versions"]; ok {
			t.Errorf("game_versions should be omitted, got %q", r.URL.RawQuery)
		}
		io.WriteString(w, `[]`)
	})
	if _, err := c.ProjectVersions(context.Background(), "P1", []string{"fabric"}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestVersionsByHashes(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/version_files" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"hashes": []any{"h1"}, "algorithm": "sha1"}
		if !reflect.DeepEqual(body, want) {
			t.Errorf("body = %v, want %v", body, want)
		}
		io.WriteString(w, `{"h1":{"id":"V1","project_id":"P1","version_number":"1.0"}}`)
	})

	m, err := c.VersionsByHashes(context.Background(), []string{"h1"})
	if err != nil {
		t.Fatal(err)
	}
	if m["h1"].ProjectID != "P1" {
		t.Errorf("m = %+v", m)
	}
}

func TestVersionsByHashesEmptyInputSkipsRequest(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	m, err := c.VersionsByHashes(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m == nil || len(m) != 0 {
		t.Errorf("m = %v, want empty non-nil map", m)
	}
}

func TestProjectsEmptyInputSkipsRequest(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	ps, err := c.Projects(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if ps != nil {
		t.Errorf("ps = %v, want nil", ps)
	}
}

func TestVersionByID(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version/V1" {
			t.Errorf("path = %q", r.URL.Path)
		}
		io.WriteString(w, `{"id":"V1","project_id":"P1","files":[{"url":"https://cdn/x.jar","filename":"x.jar","primary":true,"size":3,"hashes":{"sha1":"abc"}}],"dependencies":[{"project_id":"P2","dependency_type":"required"}]}`)
	})
	v, err := c.Version(context.Background(), "V1")
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "V1" || len(v.Files) != 1 || v.Files[0].Hashes.SHA1 != "abc" || !v.Files[0].Primary {
		t.Errorf("version = %+v", v)
	}
	if len(v.Dependencies) != 1 || v.Dependencies[0].DependencyType != "required" {
		t.Errorf("deps = %+v", v.Dependencies)
	}
}

func TestProjects(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("ids"); got != `["P1","P2"]` {
			t.Errorf("ids = %q", got)
		}
		io.WriteString(w, `[{"id":"P1","slug":"sodium","title":"Sodium"}]`)
	})
	ps, err := c.Projects(context.Background(), []string{"P1", "P2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].Slug != "sodium" || ps[0].Title != "Sodium" {
		t.Errorf("ps = %+v", ps)
	}
}

func TestStatusErrors(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	})

	_, err := c.Version(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("404 err = %v, want ErrNotFound", err)
	}

	_, err = c.Version(context.Background(), "other")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 429 {
		t.Errorf("429 err = %v, want StatusError{429}", err)
	}
}
