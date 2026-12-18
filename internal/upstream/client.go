// Package upstream reads the ACNH catalogue snapshot and preview images from
// nx-baas's internal game API (/internal/acbaa/catalog and /internal/acbaa/blobs/...).
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/open-crossing/internal/model"
)

// ErrNotFound is returned when an upstream blob does not exist.
var ErrNotFound = errors.New("upstream: not found")

// Client fetches catalogue data from nx-baas.
type Client struct {
	baseURL string
	key     string
	http    *http.Client
}

// New returns nil when baseURL or key is empty.
func New(baseURL, key string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	key = strings.TrimSpace(key)
	if baseURL == "" || key == "" {
		return nil
	}
	return &Client{
		baseURL: baseURL,
		key:     key,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

type catalogResponse struct {
	Designs []struct {
		ID               uint64 `json:"id"`
		DesignPlayerID   uint64 `json:"design_player_id"`
		DesignPlayerName string `json:"design_player_name"`
		Owner            uint64 `json:"owner"`
		LandName         string `json:"land_name"`
		Title            string `json:"title"`
		Pro              bool   `json:"pro"`
		DesignType       string `json:"design_type"`
		Lang             string `json:"lang"`
		OfficialFlag     bool   `json:"official_flag"`
		Digest           string `json:"digest"`
		CreatedAt        int64  `json:"created_at"`
		UpdatedAt        int64  `json:"updated_at"`
		DownloadCount    uint64 `json:"download_count"`
		ImageBlob        string `json:"image_blob"`
	} `json:"designs"`
	Dreams []struct {
		ID           uint64 `json:"id"`
		Owner        uint64 `json:"owner"`
		LandName     string `json:"land_name"`
		OwnerName    string `json:"owner_name"`
		Lang         string `json:"lang"`
		OfficialFlag bool   `json:"official_flag"`
		Digest       string `json:"digest"`
		CreatedAt    int64  `json:"created_at"`
	} `json:"dreams"`
	Resorts []struct {
		ID            uint64 `json:"id"`
		PlannerID     uint64 `json:"planner_id"`
		PlannerName   string `json:"planner_name"`
		PlannerGrade  uint64 `json:"planner_grade"`
		Owner         uint64 `json:"owner"`
		StructureKind uint64 `json:"structure_kind"`
		VisitCount    uint64 `json:"visit_count"`
		Lang          string `json:"lang"`
		OfficialFlag  bool   `json:"official_flag"`
		Digest        string `json:"digest"`
		CreatedAt     int64  `json:"created_at"`
		UpdatedAt     int64  `json:"updated_at"`
		ImageBlob     string `json:"image_blob"`
		Image2Blob    string `json:"image2_blob"`
	} `json:"resorts"`
}

// Catalog fetches all public designs, dream islands, and HHN resorts from nx-baas.
func (c *Client) Catalog(ctx context.Context) ([]model.Item, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/internal/acbaa/catalog", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Internal-Key", c.key)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream catalog: HTTP %d", resp.StatusCode)
	}
	var raw catalogResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&raw); err != nil {
		return nil, err
	}

	items := make([]model.Item, 0, len(raw.Designs)+len(raw.Dreams)+len(raw.Resorts))
	for _, d := range raw.Designs {
		if d.ID == 0 {
			continue
		}
		title := strings.TrimSpace(d.Title)
		if title == "" {
			if d.Pro {
				title = "PRO Design"
			} else {
				title = "Custom Design"
			}
		}
		created := unixTime(d.CreatedAt)
		updated := unixTime(d.UpdatedAt)
		if updated.IsZero() {
			updated = created
		}
		items = append(items, model.Item{
			Code:        model.CanonicalDesignCode(d.ID),
			DisplayCode: model.EncodeDesignCode(d.ID),
			NumericID:   d.ID,
			Category:    model.CatDesign,
			Title:       title,
			CreatorName: fallback(d.DesignPlayerName, "Resident"),
			CreatorCode: model.CanonicalNumericCode("MA", d.DesignPlayerID),
			OwnerPID:    strconv.FormatUint(d.Owner, 10),
			LandName:    strings.TrimSpace(d.LandName),
			Lang:        strings.TrimSpace(d.Lang),
			Official:    d.OfficialFlag,
			Pro:         d.Pro,
			DesignType:  strings.TrimSpace(d.DesignType),
			Count:       int(d.DownloadCount),
			ImageBlob:   d.ImageBlob,
			HasImage:    d.ImageBlob != "",
			Created:     created,
			Updated:     updated,
		})
	}
	for _, d := range raw.Dreams {
		if d.ID == 0 {
			continue
		}
		land := fallback(d.LandName, "Dream Island")
		creator := strings.TrimSpace(d.OwnerName)
		if creator == "" {
			creator = land
		}
		created := unixTime(d.CreatedAt)
		items = append(items, model.Item{
			Code:        model.CanonicalNumericCode("DA", d.ID),
			DisplayCode: model.FormatNumericCode("DA", d.ID),
			NumericID:   d.ID,
			Category:    model.CatDream,
			Title:       land,
			CreatorName: creator,
			CreatorCode: model.CanonicalNumericCode("DA", d.ID),
			OwnerPID:    strconv.FormatUint(d.Owner, 10),
			LandName:    land,
			Lang:        strings.TrimSpace(d.Lang),
			Official:    d.OfficialFlag,
			Created:     created,
			Updated:     created,
		})
	}
	for _, r := range raw.Resorts {
		if r.ID == 0 {
			continue
		}
		creator := fallback(r.PlannerName, "Designer")
		created := unixTime(r.CreatedAt)
		updated := unixTime(r.UpdatedAt)
		if updated.IsZero() {
			updated = created
		}
		title := creator + "'s Vacation Home"
		if r.StructureKind != 0 {
			title = creator + "'s Facility"
		}
		items = append(items, model.Item{
			Code:        model.CanonicalNumericCode("HH", r.ID),
			DisplayCode: model.FormatNumericCode("RA", r.PlannerID),
			NumericID:   r.ID,
			Category:    model.CatResort,
			Title:       title,
			Subtitle:    model.PlannerGradeLabel(int(r.PlannerGrade)),
			CreatorName: creator,
			CreatorCode: model.CanonicalNumericCode("RA", r.PlannerID),
			OwnerPID:    strconv.FormatUint(r.Owner, 10),
			Lang:        strings.TrimSpace(r.Lang),
			Official:    r.OfficialFlag,
			Count:       int(r.VisitCount),
			ImageBlob:   r.ImageBlob,
			Image2Blob:  r.Image2Blob,
			HasImage:    r.ImageBlob != "",
			HasImage2:   r.Image2Blob != "",
			Created:     created,
			Updated:     updated,
		})
	}
	return items, nil
}

// Blob fetches a public media blob (image) from nx-baas.
func (c *Client) Blob(ctx context.Context, rel string) (io.ReadCloser, string, int64, error) {
	rel = strings.TrimPrefix(strings.TrimSpace(rel), "/")
	if rel == "" || strings.Contains(rel, "..") {
		return nil, "", 0, ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/internal/acbaa/blobs/"+rel, nil)
	if err != nil {
		return nil, "", 0, err
	}
	req.Header.Set("X-Internal-Key", c.key)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", 0, err
	}
	if resp.StatusCode == http.StatusNotFound {
		_ = resp.Body.Close()
		return nil, "", 0, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, "", 0, fmt.Errorf("upstream blob: HTTP %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	return resp.Body, ct, resp.ContentLength, nil
}

func unixTime(sec int64) time.Time {
	if sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0).UTC()
}

func fallback(s, def string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	return s
}
