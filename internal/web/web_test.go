package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openpak/open-crossing/internal/model"
	"github.com/openpak/open-crossing/internal/store"
)

type fakeStore struct {
	items []model.Item
}

func (f *fakeStore) Ping(context.Context) error { return nil }
func (f *fakeStore) Counts(context.Context) (map[string]int, error) {
	c := map[string]int{"all": len(f.items)}
	for _, it := range f.items {
		c[it.Category]++
	}
	return c, nil
}
func (f *fakeStore) Search(_ context.Context, q store.Query) ([]model.Item, int, error) {
	var out []model.Item
	for _, it := range f.items {
		if q.Category != "" && it.Category != q.Category {
			continue
		}
		out = append(out, it)
	}
	return out, len(out), nil
}
func (f *fakeStore) Item(_ context.Context, code string) (model.Item, error) {
	norm := model.NormalizeCode(code)
	for _, it := range f.items {
		if it.Code == norm {
			return it, nil
		}
	}
	return model.Item{}, store.ErrNotFound
}
func (f *fakeStore) Creator(_ context.Context, pid string) (model.Creator, error) {
	return model.Creator{PID: pid, Name: "Pakka", Uploads: 1}, nil
}
func (f *fakeStore) IsFavourite(context.Context, string, string) (bool, error) { return false, nil }
func (f *fakeStore) SetFavourite(context.Context, string, string, bool) error  { return nil }
func (f *fakeStore) ReportItem(context.Context, string, string, string) error  { return nil }
func (f *fakeStore) Reports(context.Context) ([]store.Report, []store.Review, error) {
	return nil, nil, nil
}
func (f *fakeStore) ReviewItem(context.Context, string, string, string) error { return nil }

type fakeBlobs struct{}

func (fakeBlobs) Blob(_ context.Context, _ string) (io.ReadCloser, string, int64, error) {
	return io.NopCloser(strings.NewReader("img")), "image/png", 3, nil
}

func TestWebAndAPI(t *testing.T) {
	st := &fakeStore{items: []model.Item{
		{
			Code:        "DA562877966692",
			DisplayCode: "DA-5628-7796-6692",
			Category:    model.CatDream,
			Title:       "Pakka",
			CreatorName: "Pakka",
			OwnerPID:    "5792028704708231169",
			Official:    true,
			Created:     time.Unix(1797589091, 0).UTC(),
		},
	}}
	srv, err := New(Config{
		Store:     st,
		Upstream:  fakeBlobs{},
		PublicURL: "https://crossing.openpak.org",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := srv.Handler()

	for _, path := range []string{"/", "/browse", "/item/DA562877966692", "/creator/5792028704708231169", "/healthz"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 {
			t.Fatalf("GET %s = %d", path, w.Code)
		}
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/item/DA562877966692", nil))
	if !strings.Contains(w.Body.String(), openVerseACNHURL) {
		t.Fatal("missing OpenVerse ACNH link on item page")
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/items?type=dream", nil))
	if w.Code != 200 {
		t.Fatalf("api items = %d", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("CORS header = %q, want *", got)
	}
	var resp struct {
		Total int          `json:"total"`
		Items []apiItemDTO `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode api items: %v", err)
	}
	if resp.Total != 1 || len(resp.Items) != 1 || resp.Items[0].DisplayCode != "DA-5628-7796-6692" {
		t.Fatalf("unexpected api response: %#v", resp)
	}
}
