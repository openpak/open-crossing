// Package model holds the canonical Animal Crossing: New Horizons catalogue
// domain records and code/category helpers used by OpenCrossing.
package model

import (
	"fmt"
	"strings"
	"time"
)

// Content categories shown in OpenCrossing.
const (
	CatDesign = "design"
	CatDream  = "dream"
	CatResort = "resort"
)

// Categories lists all catalogue categories in UI tab order.
var Categories = []string{CatDesign, CatDream, CatResort}

// ValidCategory reports whether cat is one of the 3 catalogue categories.
func ValidCategory(cat string) bool {
	for _, c := range Categories {
		if c == cat {
			return true
		}
	}
	return false
}

// CategoryName returns the singular display label for a category slug.
func CategoryName(cat string) string {
	switch cat {
	case CatDesign:
		return "Custom Design"
	case CatDream:
		return "Dream Island"
	case CatResort:
		return "Happy Home"
	default:
		return "Listing"
	}
}

// CategoryPlural returns the plural browse tab label for a category slug.
func CategoryPlural(cat string) string {
	switch cat {
	case CatDesign:
		return "Custom Designs"
	case CatDream:
		return "Dream Islands"
	case CatResort:
		return "Happy Home Network"
	default:
		return "All Listings"
	}
}

// FormatNumericCode formats a 12-digit ACNH ID with its prefix (DA, RA, MA, HH).
func FormatNumericCode(prefix string, id uint64) string {
	if id == 0 {
		return ""
	}
	s := fmt.Sprintf("%012d", id)
	if len(s) > 12 {
		s = s[len(s)-12:]
	}
	return prefix + "-" + s[:4] + "-" + s[4:8] + "-" + s[8:12]
}

// CanonicalNumericCode returns the hyphen-free canonical key (e.g. DA562877966692).
func CanonicalNumericCode(prefix string, id uint64) string {
	if id == 0 {
		return ""
	}
	s := fmt.Sprintf("%012d", id)
	if len(s) > 12 {
		s = s[len(s)-12:]
	}
	return strings.ToUpper(prefix) + s
}

// designAlphabet is Nintendo's unambiguous 30-character base-30 alphabet used
// for ACNH MO- Custom Design codes (digits + consonants without A,E,I,O,U,Z).
const designAlphabet = "0123456789BCDFGHJKLMNPQRSTVWXY"

// EncodeDesignCode encodes a uint64 design ID into MO-XXXX-XXXX-XXXX.
func EncodeDesignCode(id uint64) string {
	if id == 0 {
		return ""
	}
	var buf [12]byte
	v := id
	for i := 11; i >= 0; i-- {
		buf[i] = designAlphabet[v%30]
		v /= 30
	}
	return "MO-" + string(buf[:4]) + "-" + string(buf[4:8]) + "-" + string(buf[8:12])
}

// CanonicalDesignCode returns the hyphen-free canonical MO key (e.g. MO0000...).
func CanonicalDesignCode(id uint64) string {
	if id == 0 {
		return ""
	}
	return strings.ReplaceAll(EncodeDesignCode(id), "-", "")
}

// NormalizeCode canonicalizes a DA-, RA-, MA-, MO-, or HH- code into its
// 14-character hyphen-free uppercase key. Empty if invalid.
func NormalizeCode(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.NewReplacer("-", "", " ", "", "_", "").Replace(s)
	if len(s) != 14 {
		return ""
	}
	prefix := s[:2]
	body := s[2:]
	switch prefix {
	case "DA", "RA", "MA", "HH":
		for i := 0; i < 12; i++ {
			if body[i] < '0' || body[i] > '9' {
				return ""
			}
		}
		return prefix + body
	case "MO":
		for i := 0; i < 12; i++ {
			ch := body[i]
			if !((ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z')) {
				return ""
			}
		}
		return prefix + body
	default:
		return ""
	}
}

// FormatCode inserts visual hyphens into a 14-character canonical code (XX-XXXX-XXXX-XXXX).
func FormatCode(code string) string {
	if len(code) != 14 {
		return code
	}
	return code[:2] + "-" + code[2:6] + "-" + code[6:10] + "-" + code[10:14]
}

// PlannerGradeLabel maps ACNH Happy Home Paradise coordinator grades to names.
func PlannerGradeLabel(grade int) string {
	switch grade {
	case 0:
		return "Aspiring Designer"
	case 1:
		return "Promising Designer"
	case 2:
		return "Rising Star Designer"
	case 3:
		return "Famous Designer"
	case 4:
		return "Superstar Designer"
	case 5:
		return "Legend Designer"
	default:
		return "Designer"
	}
}

// Item is one public ACNH catalogue entry synced from nx-baas.
type Item struct {
	Code        string    `json:"code"`
	DisplayCode string    `json:"display_code"`
	NumericID   uint64    `json:"numeric_id"`
	Category    string    `json:"category"` // design, dream, resort
	Title       string    `json:"title"`
	Subtitle    string    `json:"subtitle,omitempty"`
	CreatorName string    `json:"creator_name"`
	CreatorCode string    `json:"creator_code,omitempty"` // MA... or RA...
	OwnerPID    string    `json:"owner_pid"`
	LandName    string    `json:"land_name,omitempty"`
	Lang        string    `json:"lang,omitempty"`
	Pro         bool      `json:"pro,omitempty"`
	DesignType  string    `json:"design_type,omitempty"`
	Official    bool      `json:"official,omitempty"`
	Count       int       `json:"count"` // downloads (design) or visits (resort)
	ImageBlob   string    `json:"-"`
	Image2Blob  string    `json:"-"`
	HasImage    bool      `json:"has_image"`
	HasImage2   bool      `json:"has_image2,omitempty"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
}

// Creator is an aggregated creator profile built from live listings.
type Creator struct {
	PID         string
	Name        string
	CreatorCode string
	Uploads     int
	TotalCount  int
	Latest      time.Time
}
