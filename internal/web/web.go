// Package web serves OpenCrossing: server-rendered pages, preview image proxy,
// public JSON API for the Community app, SSO favourites, and moderation reports.
package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/open-crossing/internal/auth"
	"github.com/openpak/open-crossing/internal/model"
	"github.com/openpak/open-crossing/internal/store"
	"github.com/openpak/open-crossing/internal/syncer"
	"github.com/openpak/open-crossing/internal/upstream"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

const (
	pageSize         = 24
	shelfSize        = 8
	openVerseACNHURL = "https://verse.openpak.org/communities/15001535057330619266"
	openVerseNewURL  = "https://verse.openpak.org/new?community=15001535057330619266"
)

// Store is the persistence contract implemented by *store.Store.
type Store interface {
	Ping(ctx context.Context) error
	Counts(ctx context.Context) (map[string]int, error)
	Search(ctx context.Context, q store.Query) ([]model.Item, int, error)
	Item(ctx context.Context, code string) (model.Item, error)
	Creator(ctx context.Context, pid string) (model.Creator, error)
	IsFavourite(ctx context.Context, account, code string) (bool, error)
	SetFavourite(ctx context.Context, account, code string, add bool) error
	ReportItem(ctx context.Context, code, account, reason string) error
	Reports(ctx context.Context) ([]store.Report, []store.Review, error)
	ReviewItem(ctx context.Context, code, account, decision string) error
}

// BlobSource streams a public image blob from upstream nx-baas.
type BlobSource interface {
	Blob(ctx context.Context, rel string) (io.ReadCloser, string, int64, error)
}

// Config configures the web server.
type Config struct {
	ModeratorIDs []string
	Store        Store
	Upstream     BlobSource
	Auth         *auth.Auth
	CSRFSecret   string
	PublicURL    string
	WebsiteURL   string
	Log          *slog.Logger
	SyncStatus   func() syncer.Status
}

// Server serves HTTP routes for OpenCrossing.
type Server struct {
	cfg     Config
	pages   map[string]*template.Template
	csrfKey []byte
	asset   string
}

// New compiles embedded templates and constructs a Server.
func New(cfg Config) (*Server, error) {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	s := &Server{
		cfg:     cfg,
		pages:   map[string]*template.Template{},
		csrfKey: newKey(cfg.CSRFSecret),
		asset:   strconv.FormatInt(time.Now().Unix(), 36),
	}
	funcs := template.FuncMap{
		"num":        num,
		"date":       fmtDate,
		"stamp":      func(t time.Time) string { return t.UTC().Format("2 Jan 2006 15:04 UTC") },
		"catName":    model.CategoryName,
		"catPlural":  model.CategoryPlural,
		"formatCode": model.FormatCode,
		"itoa":       strconv.Itoa,
		"add":        func(a, b int) int { return a + b },
		"sub":        func(a, b int) int { return a - b },
		"countLabel": func(cat string) string {
			if cat == model.CatResort {
				return "visits"
			}
			return "downloads"
		},
	}
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		base := strings.TrimSuffix(strings.TrimPrefix(n, "templates/"), ".html")
		if base == "layout" {
			continue
		}
		t, err := template.New(base).Funcs(funcs).ParseFS(templateFS, "templates/layout.html", n)
		if err != nil {
			return nil, err
		}
		s.pages[base] = t
	}
	return s, nil
}

func newKey(secret string) []byte {
	if len(secret) >= 32 {
		return []byte(secret)
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}

// Handler returns the configured HTTP mux wrapped in security headers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheFor(http.FileServerFS(static), "public, max-age=86400")))
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /lookup", s.lookup)
	mux.HandleFunc("GET /browse", s.browse)
	mux.HandleFunc("GET /item/{code}", s.item)
	mux.HandleFunc("GET /item/{code}/image", func(w http.ResponseWriter, r *http.Request) { s.serveImage(w, r, false) })
	mux.HandleFunc("GET /item/{code}/image2", func(w http.ResponseWriter, r *http.Request) { s.serveImage(w, r, true) })
	mux.HandleFunc("POST /item/{code}/favourite", s.favourite)
	mux.HandleFunc("POST /item/{code}/report", s.report)
	mux.HandleFunc("GET /creator/{pid}", s.creator)
	mux.HandleFunc("GET /library", s.library)
	mux.HandleFunc("GET /admin/reports", s.review)
	mux.HandleFunc("POST /admin/reports", s.review)

	// Public read-only JSON API (consumed by the OpenPak Community app).
	mux.HandleFunc("GET /api/v1/items", s.apiItems)
	mux.HandleFunc("OPTIONS /api/v1/items", s.apiPreflight)
	mux.HandleFunc("GET /api/v1/items/{code}", s.apiItem)
	mux.HandleFunc("OPTIONS /api/v1/items/{code}", s.apiPreflight)
	mux.HandleFunc("GET /api/v1/items/{code}/image", func(w http.ResponseWriter, r *http.Request) {
		setCORS(w)
		s.serveImage(w, r, false)
	})
	mux.HandleFunc("GET /api/v1/counts", s.apiCounts)
	mux.HandleFunc("OPTIONS /api/v1/counts", s.apiPreflight)

	s.cfg.Auth.Routes(mux, s.fail)
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "User-agent: *\nAllow: /\nDisallow: /admin/\n")
	})
	return secure(mux)
}

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			hd.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; img-src 'self' data:; style-src 'self'; font-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		}
		h.ServeHTTP(w, r)
	})
}

func setCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}

func (s *Server) apiPreflight(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func cacheFor(h http.Handler, v string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", v)
		h.ServeHTTP(w, r)
	})
}

func (s *Server) csrfToken(accountID string) string {
	m := hmac.New(sha256.New, s.csrfKey)
	m.Write([]byte(accountID))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s *Server) validCSRF(r *http.Request, accountID string) bool {
	if accountID == "" {
		return false
	}
	return hmac.Equal([]byte(r.FormValue("csrf")), []byte(s.csrfToken(accountID)))
}

func (s *Server) isMod(u *auth.User) bool {
	return u != nil && slices.Contains(s.cfg.ModeratorIDs, u.ID)
}

func (s *Server) baseData(r *http.Request, title, desc string) map[string]any {
	u := s.cfg.Auth.User(r)
	delayed := false
	if s.cfg.SyncStatus != nil {
		delayed = s.cfg.SyncStatus().Stale
	}
	pub := strings.TrimRight(s.cfg.PublicURL, "/")
	canon := pub + r.URL.Path
	var csrf string
	if u != nil {
		csrf = s.csrfToken(u.ID)
	}
	return map[string]any{
		"Title":      title,
		"Desc":       desc,
		"Canonical":  canon,
		"OGType":     "website",
		"Path":       r.URL.Path,
		"Asset":      s.asset,
		"AuthOn":     s.cfg.Auth != nil,
		"User":       u,
		"IsMod":      s.isMod(u),
		"CSRF":       csrf,
		"WebsiteURL": s.cfg.WebsiteURL,
		"Delayed":    delayed,
		"VerseURL":   openVerseACNHURL,
		"VerseNew":   openVerseNewURL,
	}
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name string, data map[string]any) {
	t := s.pages[name]
	if t == nil {
		http.Error(w, "template missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := t.ExecuteTemplate(w, "page", data); err != nil {
		s.cfg.Log.Warn("render", "page", name, "err", err)
	}
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, status int) {
	msg := http.StatusText(status)
	if status == http.StatusNotFound {
		msg = "We couldn't find that page or listing."
	}
	d := s.baseData(r, http.StatusText(status), msg)
	d["Status"] = status
	d["Message"] = msg
	s.render(w, r, status, "error", d)
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	dbOK := "ok"
	code := http.StatusOK
	if err := s.cfg.Store.Ping(r.Context()); err != nil {
		dbOK = "error"
		code = http.StatusServiceUnavailable
	}
	out := map[string]any{"db": dbOK}
	if s.cfg.SyncStatus != nil {
		out["sync"] = s.cfg.SyncStatus()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(out)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	counts, err := s.cfg.Store.Counts(ctx)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError)
		return
	}
	designs, _, _ := s.cfg.Store.Search(ctx, store.Query{Category: model.CatDesign, Limit: shelfSize})
	dreams, _, _ := s.cfg.Store.Search(ctx, store.Query{Category: model.CatDream, Limit: shelfSize})
	resorts, _, _ := s.cfg.Store.Search(ctx, store.Query{Category: model.CatResort, Limit: shelfSize})
	d := s.baseData(r, "Home", "Browse Animal Crossing: New Horizons Custom Designs, Dream Islands, and Happy Home Network showcases on OpenPak.")
	d["Counts"] = counts
	d["Designs"] = designs
	d["Dreams"] = dreams
	d["Resorts"] = resorts
	s.render(w, r, http.StatusOK, "home", d)
}

func (s *Server) lookup(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("code"))
	if norm := model.NormalizeCode(raw); norm != "" {
		if strings.HasPrefix(norm, "MA") || strings.HasPrefix(norm, "RA") {
			http.Redirect(w, r, "/browse?q="+url.QueryEscape(model.FormatCode(norm)), http.StatusSeeOther)
			return
		}
		if _, err := s.cfg.Store.Item(r.Context(), norm); err == nil {
			http.Redirect(w, r, "/item/"+norm, http.StatusSeeOther)
			return
		}
	}
	http.Redirect(w, r, "/browse?q="+url.QueryEscape(raw), http.StatusSeeOther)
}

func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cat := q.Get("cat")
	if !model.ValidCategory(cat) {
		cat = ""
	}
	sortBy := q.Get("sort")
	if sortBy != "popular" {
		sortBy = "newest"
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	var pro *bool
	if v := q.Get("pro"); v == "1" || v == "true" {
		b := true
		pro = &b
	} else if v == "0" || v == "false" {
		b := false
		pro = &b
	}
	query := strings.TrimSpace(q.Get("q"))
	items, total, err := s.cfg.Store.Search(r.Context(), store.Query{
		Q:        query,
		Category: cat,
		Pro:      pro,
		Sort:     sortBy,
		Limit:    pageSize,
		Offset:   (page - 1) * pageSize,
	})
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError)
		return
	}
	counts, _ := s.cfg.Store.Counts(r.Context())
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}
	d := s.baseData(r, model.CategoryPlural(cat), "Browse Animal Crossing: New Horizons listings on OpenCrossing.")
	d["Items"] = items
	d["Total"] = total
	d["Counts"] = counts
	d["Cat"] = cat
	d["Sort"] = sortBy
	d["Q"] = query
	d["Page"] = page
	d["TotalPages"] = totalPages
	d["HasPrev"] = page > 1
	d["HasNext"] = page < totalPages
	s.render(w, r, http.StatusOK, "browse", d)
}

func (s *Server) item(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	it, err := s.cfg.Store.Item(r.Context(), code)
	if errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError)
		return
	}
	u := s.cfg.Auth.User(r)
	var fav bool
	if u != nil {
		fav, _ = s.cfg.Store.IsFavourite(r.Context(), u.ID, it.Code)
	}
	d := s.baseData(r, it.Title, fmt.Sprintf("%s %s by %s on OpenCrossing.", model.CategoryName(it.Category), it.DisplayCode, it.CreatorName))
	d["Item"] = it
	d["Fav"] = fav
	d["Reported"] = r.URL.Query().Get("reported") == "1"
	s.render(w, r, http.StatusOK, "item", d)
}

func (s *Server) serveImage(w http.ResponseWriter, r *http.Request, second bool) {
	if s.cfg.Upstream == nil {
		http.NotFound(w, r)
		return
	}
	it, err := s.cfg.Store.Item(r.Context(), r.PathValue("code"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	rel := it.ImageBlob
	if second {
		rel = it.Image2Blob
	}
	if rel == "" {
		http.NotFound(w, r)
		return
	}
	rc, ct, size, err := s.cfg.Upstream.Blob(r.Context(), rel)
	if errors.Is(err, upstream.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "image temporarily unavailable", http.StatusBadGateway)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	_, _ = io.Copy(w, io.LimitReader(rc, 16<<20))
}

func (s *Server) favourite(w http.ResponseWriter, r *http.Request) {
	u := s.cfg.Auth.User(r)
	if u == nil {
		http.Redirect(w, r, "/auth/login?next=/item/"+r.PathValue("code"), http.StatusSeeOther)
		return
	}
	if !s.validCSRF(r, u.ID) {
		s.fail(w, r, http.StatusForbidden)
		return
	}
	add := r.FormValue("action") != "remove"
	_ = s.cfg.Store.SetFavourite(r.Context(), u.ID, r.PathValue("code"), add)
	http.Redirect(w, r, "/item/"+r.PathValue("code"), http.StatusSeeOther)
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	u := s.cfg.Auth.User(r)
	if u == nil {
		http.Redirect(w, r, "/auth/login?next=/item/"+r.PathValue("code"), http.StatusSeeOther)
		return
	}
	if !s.validCSRF(r, u.ID) {
		s.fail(w, r, http.StatusForbidden)
		return
	}
	reason := strings.TrimSpace(r.FormValue("reason"))
	if reason == "" {
		reason = "Inappropriate content"
	}
	if len(reason) > 300 {
		reason = reason[:300]
	}
	_ = s.cfg.Store.ReportItem(r.Context(), r.PathValue("code"), u.ID, reason)
	http.Redirect(w, r, "/item/"+r.PathValue("code")+"?reported=1", http.StatusSeeOther)
}

func (s *Server) creator(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("pid")
	c, err := s.cfg.Store.Creator(r.Context(), pid)
	if errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError)
		return
	}
	items, _, _ := s.cfg.Store.Search(r.Context(), store.Query{OwnerPID: pid, Limit: 60})
	d := s.baseData(r, c.Name, fmt.Sprintf("Animal Crossing: New Horizons listings by %s on OpenCrossing.", c.Name))
	d["Creator"] = c
	d["Items"] = items
	s.render(w, r, http.StatusOK, "creator", d)
}

func (s *Server) library(w http.ResponseWriter, r *http.Request) {
	u := s.cfg.Auth.User(r)
	if u == nil {
		http.Redirect(w, r, "/auth/login?next=/library", http.StatusSeeOther)
		return
	}
	items, _, _ := s.cfg.Store.Search(r.Context(), store.Query{FavAccount: u.ID, Limit: 60})
	d := s.baseData(r, "Library", "Your saved OpenCrossing favourites.")
	d["Items"] = items
	s.render(w, r, http.StatusOK, "library", d)
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	u := s.cfg.Auth.User(r)
	if !s.isMod(u) {
		s.fail(w, r, http.StatusForbidden)
		return
	}
	if r.Method == http.MethodPost {
		if !s.validCSRF(r, u.ID) {
			s.fail(w, r, http.StatusForbidden)
			return
		}
		code := r.FormValue("code")
		dec := r.FormValue("decision")
		if dec == "hide" || dec == "dismiss" {
			_ = s.cfg.Store.ReviewItem(r.Context(), code, u.ID, dec)
		}
		http.Redirect(w, r, "/admin/reports", http.StatusSeeOther)
		return
	}
	reps, revs, err := s.cfg.Store.Reports(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError)
		return
	}
	d := s.baseData(r, "Moderation reports", "Review reported OpenCrossing listings.")
	d["Reports"] = reps
	d["Reviews"] = revs
	s.render(w, r, http.StatusOK, "reports", d)
}

type apiItemDTO struct {
	model.Item
	CreatorCodeFormatted string `json:"creator_code_formatted,omitempty"`
	ImageURL             string `json:"image_url,omitempty"`
	Image2URL            string `json:"image2_url,omitempty"`
	WebURL               string `json:"web_url"`
}

func (s *Server) toDTO(it model.Item) apiItemDTO {
	pub := strings.TrimRight(s.cfg.PublicURL, "/")
	dto := apiItemDTO{
		Item:                 it,
		CreatorCodeFormatted: model.FormatCode(it.CreatorCode),
		WebURL:               pub + "/item/" + it.Code,
	}
	if it.HasImage {
		dto.ImageURL = pub + "/api/v1/items/" + it.Code + "/image"
	}
	if it.HasImage2 {
		dto.Image2URL = pub + "/item/" + it.Code + "/image2"
	}
	return dto
}

func (s *Server) apiItems(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	q := r.URL.Query()
	cat := q.Get("type")
	if cat == "" {
		cat = q.Get("cat")
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 60 {
		limit = 24
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	items, total, err := s.cfg.Store.Search(r.Context(), store.Query{
		Q:        strings.TrimSpace(q.Get("q")),
		Category: cat,
		Sort:     q.Get("sort"),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	dtos := make([]apiItemDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, s.toDTO(it))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"total":  total,
		"offset": offset,
		"limit":  limit,
		"items":  dtos,
	})
}

func (s *Server) apiItem(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	it, err := s.cfg.Store.Item(r.Context(), r.PathValue("code"))
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.toDTO(it))
}

func (s *Server) apiCounts(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	counts, err := s.cfg.Store.Counts(r.Context())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(counts)
}

func num(n int) string {
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		b.WriteString(s[i : i+3])
		if i+3 < len(s) {
			b.WriteByte(',')
		}
	}
	return b.String()
}

func fmtDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2 Jan 2006")
}
