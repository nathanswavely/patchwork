package handler

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// normalizeDraftBlock validates a decoded drafted-block object and returns
// its canonical form.
func normalizeDraftBlock(m map[string]interface{}) (*draftBlock, error) {
	for k := range m {
		switch k {
		case "grid", "seams", "colors", "logo":
		default:
			return nil, fmt.Errorf("unknown appearance.block field %q", k)
		}
	}
	gf, ok := m["grid"].(float64)
	g := int(gf)
	if !ok || float64(g) != gf || g < 1 || g > draftMaxGrid {
		return nil, fmt.Errorf("appearance.block.grid must be an integer 1-%d", draftMaxGrid)
	}
	d := &draftBlock{Grid: g}

	if sv, present := m["seams"]; present {
		arr, ok := sv.([]interface{})
		if !ok {
			return nil, fmt.Errorf("appearance.block.seams must be an array")
		}
		if len(arr) > draftSeamBudget {
			return nil, fmt.Errorf("appearance.block.seams exceeds the seam budget of %d", draftSeamBudget)
		}
		for _, e := range arr {
			quad, ok := e.([]interface{})
			if !ok || len(quad) != 4 {
				return nil, fmt.Errorf("each seam must be [x1, y1, x2, y2]")
			}
			var pts [4]int
			for i, cv := range quad {
				f, ok := cv.(float64)
				n := int(f)
				if !ok || float64(n) != f {
					return nil, fmt.Errorf("seam coordinates must be integers in quarter-cell units")
				}
				pts[i] = n
			}
			if !legalAnchor(g, pts[0], pts[1]) || !legalAnchor(g, pts[2], pts[3]) {
				return nil, fmt.Errorf("seam endpoints must be anchors on cell walls (quarter points up to 5x5, midpoints above)")
			}
			if pts[0] == pts[2] && pts[1] == pts[3] {
				return nil, fmt.Errorf("a seam must connect two distinct anchors")
			}
			d.Seams = append(d.Seams, pts)
		}
	}

	if cv, present := m["colors"]; present {
		cm, ok := cv.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf(`appearance.block.colors must be an object keyed by "row,col"`)
		}
		d.Colors = make(map[string][]int, len(cm))
		for key, sv := range cm {
			mm := draftCellKeyRe.FindStringSubmatch(key)
			if mm == nil {
				return nil, fmt.Errorf(`appearance.block.colors keys must be "row,col"`)
			}
			r, _ := strconv.Atoi(mm[1])
			c, _ := strconv.Atoi(mm[2])
			if r >= g || c >= g {
				return nil, fmt.Errorf("appearance.block.colors cell %q is outside the %dx%d grid", key, g, g)
			}
			slots, ok := sv.([]interface{})
			if !ok {
				return nil, fmt.Errorf("appearance.block.colors values must be arrays of bundle slots")
			}
			out := make([]int, 0, len(slots))
			for _, e := range slots {
				f, ok := e.(float64)
				n := int(f)
				if !ok || float64(n) != f || n < 0 || n >= draftBundleSlots {
					return nil, fmt.Errorf("bundle slots must be integers 0-%d", draftBundleSlots-1)
				}
				out = append(out, n)
			}
			d.Colors[key] = out
		}
	}
	if lv, present := m["logo"]; present && lv != nil {
		lm, ok := lv.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("appearance.block.logo must be an object")
		}
		var at [3]int
		for i, key := range []string{"col", "row", "span"} {
			f, ok := lm[key].(float64)
			n := int(f)
			// Held to the grid's own range before any sum, so nothing
			// below can overflow.
			if !ok || float64(n) != f || n < 0 || n > draftMaxGrid {
				return nil, fmt.Errorf("appearance.block.logo needs integer col, row and span")
			}
			at[i] = n
		}
		col, row, span := at[0], at[1], at[2]
		if span < 1 || span*2 > g {
			return nil, fmt.Errorf("a logo square spans at most half the grid each way")
		}
		if col < 0 || row < 0 || col+span > g || row+span > g {
			return nil, fmt.Errorf("the logo square is outside the %dx%d grid", g, g)
		}
		d.Logo = &draftLogo{Col: col, Row: row, Span: span}
	}
	return d, nil
}

// normalizeAppearance validates a decoded appearance request value and
// returns the canonical JSON string to store, or nil for SQL NULL (unset).
// Slug values (palette, icon, curated block) are validated for shape only —
// membership is the frontend registry's concern, and unknown keys fall back
// to hash assignment there (docs/adr/004). A drafted block object is
// validated structurally per docs/adr/029.
func normalizeAppearance(v interface{}) (*string, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("appearance must be an object or null")
	}
	a := model.Appearance{}
	for k, val := range m {
		switch k {
		case "palette", "icon":
			s, ok := val.(string)
			if !ok || !appearanceSlugRe.MatchString(s) {
				return nil, fmt.Errorf("appearance.%s must be a slug of 1-32 chars [a-zA-Z0-9_-]", k)
			}
			if k == "palette" {
				a.Palette = s
			} else {
				a.Icon = s
			}
		case "block":
			switch bv := val.(type) {
			case string:
				if !appearanceSlugRe.MatchString(bv) {
					return nil, fmt.Errorf("appearance.block must be a slug of 1-32 chars [a-zA-Z0-9_-]")
				}
				a.Block, _ = json.Marshal(bv)
			case map[string]interface{}:
				d, err := normalizeDraftBlock(bv)
				if err != nil {
					return nil, err
				}
				b, err := json.Marshal(d)
				if err != nil {
					return nil, err
				}
				a.Block = b
			default:
				return nil, fmt.Errorf("appearance.block must be a slug or a drafted block object")
			}
		case "bundle":
			arr, ok := val.([]interface{})
			if !ok || len(arr) == 0 || len(arr) > draftBundleSlots {
				return nil, fmt.Errorf("appearance.bundle must be an array of 1-%d hex colors", draftBundleSlots)
			}
			for _, e := range arr {
				s, ok := e.(string)
				if !ok || !hexColorRE.MatchString(s) {
					return nil, fmt.Errorf("appearance.bundle entries must be hex colors like #RRGGBB")
				}
				a.Bundle = append(a.Bundle, s)
			}
		case "rotation":
			f, ok := val.(float64)
			r := int(f)
			if !ok || float64(r) != f || (r != 0 && r != 90 && r != 180 && r != 270) {
				return nil, fmt.Errorf("appearance.rotation must be one of 0, 90, 180, 270")
			}
			a.Rotation = &r
		default:
			return nil, fmt.Errorf("unknown appearance field %q", k)
		}
	}
	if a.Palette == "" && len(a.Block) == 0 && a.Rotation == nil && len(a.Bundle) == 0 && a.Icon == "" {
		return nil, nil
	}
	b, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	if len(b) > appearanceMaxBytes {
		return nil, fmt.Errorf("appearance exceeds %d bytes", appearanceMaxBytes)
	}
	s := string(b)
	return &s, nil
}
