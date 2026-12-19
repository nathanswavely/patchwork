package handler

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"sort"
	"strconv"
	"unicode/utf16"

	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// A patch's block and the quilt's icon as PNG, for the one place neither
// the SPA nor an SVG can go: an email. Mail clients run no script and most
// refuse SVG, so the block a patch wears on the quilt is drawn here from
// the same data the quilt draws it from.
//
// The curated blocks and the palettes are not written out a second time.
// tile_blocks.json is generated from the frontend's own renderers by
// web/src/test/the-server-draws-the-same-blocks.test.js, which fails when
// the file is stale. What is ported by hand is the small rule for which
// block, rotation and fabrics a patch gets (quiltBlocks.js getBlockIndex
// and getRotation, quiltTheme.js chosenPaletteForPatch); the test beside
// this file pins it to known answers.

const (
	// tilePNGSize is the served size. An email shows it at 56 CSS pixels,
	// so this is three device pixels to one.
	tilePNGSize = 168
	// tileSupersample is how many samples a side each pixel averages.
	tileSupersample = 4
)

//go:embed tile_blocks.json
var tileBlocksJSON []byte

type tilePiece struct {
	Slot string       `json:"slot"`
	Pts  [][2]float64 `json:"pts"`
}

type tilePalette struct {
	Key       string `json:"key"`
	Primary   string `json:"primary"`
	Secondary string `json:"secondary"`
	Bg        string `json:"bg"`
}

var tileData = func() (d struct {
	Blocks []struct {
		Key    string      `json:"key"`
		Pieces []tilePiece `json:"pieces"`
	} `json:"blocks"`
	Palettes []tilePalette `json:"palettes"`
}) {
	if err := json.Unmarshal(tileBlocksJSON, &d); err != nil {
		panic("tile_blocks.json: " + err.Error())
	}
	return d
}()

// jsHash is the frontend's hashStr: a 32-bit string hash over UTF-16 code
// units, which is what decides a patch's block when it has chosen none.
func jsHash(s string) int32 {
	var h int32
	for _, u := range utf16.Encode([]rune(s)) {
		h = (h << 5) - h + int32(u)
	}
	return h
}

// jsHashIndex is Math.abs(hashStr(s)) % n.
func jsHashIndex(s string, n int) int {
	h := int64(jsHash(s))
	if h < 0 {
		h = -h
	}
	return int(h % int64(n))
}

// parseHexColor reads the three hex forms a bundle may hold. Alpha is
// dropped: a block is opaque cloth.
func parseHexColor(s string) (color.RGBA, bool) {
	if !hexColorRE.MatchString(s) {
		return color.RGBA{}, false
	}
	h := s[1:]
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	n, err := strconv.ParseUint(h[:6], 16, 32)
	if err != nil {
		return color.RGBA{}, false
	}
	return color.RGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 255}, true
}

// darkenColor is quiltTheme.js darken, the ground a short bundle falls
// back to.
func darkenColor(c color.RGBA, amount float64) color.RGBA {
	d := func(v uint8) uint8 { return uint8(float64(v)*(1-amount) + 0.5) }
	return color.RGBA{R: d(c.R), G: d(c.G), B: d(c.B), A: 255}
}

// tileFabrics are the colors a patch's tile draws with: its bundle, else a
// palette it pinned, else one assigned from its id.
type tileFabrics struct {
	Primary, Secondary, Bg color.RGBA
	Slots                  []color.RGBA
}

func fabricsForPatch(id string, a model.Appearance) tileFabrics {
	var bundle []color.RGBA
	for _, s := range a.Bundle {
		if c, ok := parseHexColor(s); ok && len(bundle) < draftBundleSlots {
			bundle = append(bundle, c)
		}
	}
	if len(bundle) > 0 {
		f := tileFabrics{Primary: bundle[0], Secondary: bundle[0], Bg: darkenColor(bundle[0], 0.55), Slots: bundle}
		if len(bundle) > 1 {
			f.Secondary = bundle[1]
		}
		if len(bundle) > 2 {
			f.Bg = bundle[2]
		}
		return f
	}
	p := tileData.Palettes[jsHashIndex(id, len(tileData.Palettes))]
	for _, cand := range tileData.Palettes {
		if a.Palette != "" && cand.Key == a.Palette {
			p = cand
		}
	}
	pr, _ := parseHexColor(p.Primary)
	se, _ := parseHexColor(p.Secondary)
	bg, _ := parseHexColor(p.Bg)
	return tileFabrics{Primary: pr, Secondary: se, Bg: bg, Slots: []color.RGBA{pr, se, bg}}
}

// blockKeyForPatch is the curated block a patch wears: the one it pinned,
// else one assigned from its id (quiltBlocks.js getBlockIndex).
func blockKeyForPatch(id string, a model.Appearance) string {
	var key string
	if len(a.Block) > 0 {
		_ = json.Unmarshal(a.Block, &key) // not a string: key stays empty and the hash decides
	}
	for _, b := range tileData.Blocks {
		if key != "" && b.Key == key {
			return key
		}
	}
	return tileData.Blocks[jsHashIndex(id, len(tileData.Blocks))].Key
}

// rotationForPatch is quiltBlocks.js getRotation.
func rotationForPatch(id string, a model.Appearance) int {
	if a.Rotation != nil {
		switch *a.Rotation {
		case 0, 90, 180, 270:
			return *a.Rotation
		}
	}
	return []int{0, 90, 180, 270}[jsHashIndex(id+"_rot", 4)]
}

// tileShape is one filled polygon in the unit square.
type tileShape struct {
	Fill color.RGBA
	Pts  [][2]float64
}

// shapesForPatch is the block a patch wears, rotated the way it faces on
// the quilt, with the ground it sits on.
func shapesForPatch(id string, a model.Appearance) (color.RGBA, []tileShape) {
	f := fabricsForPatch(id, a)
	var shapes []tileShape

	var draft draftBlock
	isDraft := len(a.Block) > 0 && a.Block[0] == '{' &&
		json.Unmarshal(a.Block, &draft) == nil && draft.Grid >= 1 && draft.Grid <= draftMaxGrid
	if isDraft {
		shapes = draftShapes(&draft, func(slot int) color.RGBA {
			if slot < 0 {
				slot = 0
			}
			return f.Slots[slot%len(f.Slots)]
		})
	} else {
		block := tileData.Blocks[0]
		for _, cand := range tileData.Blocks {
			if cand.Key == blockKeyForPatch(id, a) {
				block = cand
			}
		}
		for _, p := range block.Pieces {
			fill := f.Bg
			switch p.Slot {
			case "primary":
				fill = f.Primary
			case "secondary":
				fill = f.Secondary
			}
			shapes = append(shapes, tileShape{Fill: fill, Pts: p.Pts})
		}
	}

	rot := rotationForPatch(id, a)
	for i := range shapes {
		shapes[i].Pts = rotateUnit(shapes[i].Pts, rot)
	}
	return f.Bg, shapes
}

// draftShapes cuts a drafted block (docs/adr/029) into its pieces.
func draftShapes(d *draftBlock, fabric func(slot int) color.RGBA) []tileShape {
	var shapes []tileShape
	scale := 1 / float64(4*d.Grid)
	for r := 0; r < d.Grid; r++ {
		for c := 0; c < d.Grid; c++ {
			slots := d.Colors[fmt.Sprintf("%d,%d", r, c)]
			for i, face := range facesForCell(d.Seams, r, c) {
				slot := 0
				if i < len(slots) {
					slot = slots[i]
				}
				pts := make([][2]float64, len(face))
				for j, p := range face {
					pts[j] = [2]float64{p.X * scale, p.Y * scale}
				}
				shapes = append(shapes, tileShape{Fill: fabric(slot), Pts: pts})
			}
		}
	}
	return shapes
}

// rotateUnit turns points clockwise about the middle of the unit square,
// as SVG's rotate() does with y pointing down.
func rotateUnit(pts [][2]float64, deg int) [][2]float64 {
	out := make([][2]float64, len(pts))
	for i, p := range pts {
		switch deg {
		case 90:
			out[i] = [2]float64{1 - p[1], p[0]}
		case 180:
			out[i] = [2]float64{1 - p[0], 1 - p[1]}
		case 270:
			out[i] = [2]float64{p[1], 1 - p[0]}
		default:
			out[i] = p
		}
	}
	return out
}

// rasterizeTile paints shapes over a ground and returns a square PNG.
// Each shape is filled by scanline at tileSupersample times the size and
// the result averaged down. Sampling at pixel centres means two pieces
// that share an edge split the pixels along it between them exactly, so
// no ground shows through a seam.
func rasterizeTile(ground color.RGBA, shapes []tileShape, size int) ([]byte, error) {
	n := size * tileSupersample
	buf := make([]color.RGBA, n*n)
	for i := range buf {
		buf[i] = ground
	}
	var xs []float64
	for _, s := range shapes {
		if len(s.Pts) < 3 {
			continue
		}
		minY, maxY := float64(n), 0.0
		for _, p := range s.Pts {
			y := p[1] * float64(n)
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
		y0, y1 := int(minY), int(maxY)+1
		if y0 < 0 {
			y0 = 0
		}
		if y1 > n {
			y1 = n
		}
		for y := y0; y < y1; y++ {
			sy := float64(y) + 0.5
			xs = xs[:0]
			for i := range s.Pts {
				a, b := s.Pts[i], s.Pts[(i+1)%len(s.Pts)]
				// Walk every edge from its upper end, so two pieces that
				// share one compute the same crossing to the last bit.
				if b[1] < a[1] || (b[1] == a[1] && b[0] < a[0]) {
					a, b = b, a
				}
				ay, by := a[1]*float64(n), b[1]*float64(n)
				if (ay <= sy) == (by <= sy) {
					continue
				}
				t := (sy - ay) / (by - ay)
				xs = append(xs, (a[0]+t*(b[0]-a[0]))*float64(n))
			}
			sort.Float64s(xs)
			for i := 0; i+1 < len(xs); i += 2 {
				// A pixel is inside when its centre is: ceil(x - 0.5).
				from, to := int(xs[i]+0.5), int(xs[i+1]+0.5)
				if from < 0 {
					from = 0
				}
				if to > n {
					to = n
				}
				for x := from; x < to; x++ {
					buf[y*n+x] = s.Fill
				}
			}
		}
	}

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	area := uint32(tileSupersample * tileSupersample)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b uint32
			for dy := 0; dy < tileSupersample; dy++ {
				row := (y*tileSupersample + dy) * n
				for dx := 0; dx < tileSupersample; dx++ {
					c := buf[row+x*tileSupersample+dx]
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
				}
			}
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((r + area/2) / area),
				G: uint8((g + area/2) / area),
				B: uint8((b + area/2) / area),
				A: 255,
			})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// iconShapes is the quilt icon as renderIconSVG draws it: the same block,
// the same fabrics, the same ground.
func iconShapes(d iconDesign, brandColor string) (color.RGBA, []tileShape) {
	block, fabric, ground := iconPiecing(d, brandColor)
	rgba := func(hex string) color.RGBA {
		c, _ := parseHexColor(hex)
		return c
	}
	return rgba(ground), draftShapes(block, func(slot int) color.RGBA { return rgba(fabric(slot)) })
}

func servePNG(w http.ResponseWriter, r *http.Request, body []byte) {
	etag := fmt.Sprintf(`"png-%08x"`, crc32.ChecksumIEEE(body))
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=300")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}

// NodeTilePNG handles GET /api/v1/nodes/{slug}/tile.png: the patch's block
// as an image. It answers for the patches GetNode answers for, and a
// private patch is among them for the same reason its page opens by a
// direct link: the block is what the page already shows.
func NodeTilePNG(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var id, raw string
		err := db.QueryRow(
			`SELECT id, COALESCE(appearance,'') FROM nodes
			 WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL`,
			r.PathValue("slug"),
		).Scan(&id, &raw)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		var a model.Appearance
		if raw != "" {
			_ = json.Unmarshal([]byte(raw), &a) // unreadable appearance: the hash decides, as when unset
		}
		ground, shapes := shapesForPatch(id, a)
		body, err := rasterizeTile(ground, shapes, tilePNGSize)
		if err != nil {
			http.Error(w, "could not draw the block", http.StatusInternalServerError)
			return
		}
		servePNG(w, r, body)
	}
}

// InstanceIconPNG handles GET /api/v1/instance/icon.png: the quilt icon of
// GET /api/v1/instance/icon as a PNG.
func InstanceIconPNG(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ground, shapes := iconShapes(currentIconState(db, cfg).Design, cfg.Branding.Color)
		body, err := rasterizeTile(ground, shapes, tilePNGSize)
		if err != nil {
			http.Error(w, "could not draw the icon", http.StatusInternalServerError)
			return
		}
		servePNG(w, r, body)
	}
}
