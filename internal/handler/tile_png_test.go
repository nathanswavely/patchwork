package handler

import (
	"bytes"
	"encoding/json"
	"image/color"
	"image/png"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// The answers below were read off the frontend (quiltBlocks.js
// getBlockIndex and getRotation, quiltTheme.js paletteForPatch) for the
// same ids and appearances. A patch's block in an email has to be the one
// it wears on the quilt, so a change to either side that moves an answer
// has to move the other.
func TestTheServerPicksTheBlockTheQuiltPicks(t *testing.T) {
	rgb := func(r, g, b uint8) color.RGBA { return color.RGBA{R: r, G: g, B: b, A: 255} }
	pinned := `{"block":"logCabin","rotation":90,"palette":"rustSeafoam"}`
	cases := []struct {
		id, appearance, block string
		rotation              int
		primary, second, bg   color.RGBA
	}{
		{"019a2b3c-4d5e-7f60-8a1b-2c3d4e5f6071", ``, "pinwheel", 0, rgb(0x20, 0x4B, 0x4B), rgb(0xEF, 0x76, 0x74), rgb(0xF2, 0xEE, 0xE4)},
		{"019a2b3c-4d5e-7f60-8a1b-2c3d4e5f6071", pinned, "logCabin", 90, rgb(0xA0, 0x43, 0x0A), rgb(0x94, 0xCD, 0xBE), rgb(0xF2, 0xEE, 0xE4)},
		{"019a2b3c-4d5e-7f60-8a1b-2c3d4e5f6071", `{"bundle":["#112233","#abc"]}`, "pinwheel", 0, rgb(0x11, 0x22, 0x33), rgb(0xAA, 0xBB, 0xCC), rgb(8, 15, 23)},
		{"019a2b3c-4d5e-7f60-8a1b-2c3d4e5f6071", `{"bundle":["#804020"]}`, "pinwheel", 0, rgb(0x80, 0x40, 0x20), rgb(0x80, 0x40, 0x20), rgb(58, 29, 14)},
		{"01890000-0000-7000-8000-000000000001", ``, "fourPatch", 0, rgb(0xA0, 0x43, 0x0A), rgb(0x94, 0xCD, 0xBE), rgb(0xF2, 0xEE, 0xE4)},
		{"patch-ünï-🛸", ``, "railFence", 0, rgb(0x14, 0x93, 0xCC), rgb(0xE3, 0x48, 0x0B), rgb(0xE4, 0xE5, 0xC4)},
		{"", ``, "pinwheel", 0, rgb(0x03, 0x9B, 0xE6), rgb(0xEC, 0x34, 0x1C), rgb(0x0A, 0x0A, 0x0A)},
	}
	for _, c := range cases {
		var a model.Appearance
		if c.appearance != "" {
			if err := json.Unmarshal([]byte(c.appearance), &a); err != nil {
				t.Fatal(err)
			}
		}
		f := fabricsForPatch(c.id, a)
		if f.Primary != c.primary || f.Secondary != c.second || f.Bg != c.bg {
			t.Errorf("%q %s: fabrics %v %v %v, the quilt draws %v %v %v", c.id, c.appearance, f.Primary, f.Secondary, f.Bg, c.primary, c.second, c.bg)
		}
		if got := blockKeyForPatch(c.id, a); got != c.block {
			t.Errorf("%q %s: block %q, the quilt draws %q", c.id, c.appearance, got, c.block)
		}
		if got := rotationForPatch(c.id, a); got != c.rotation {
			t.Errorf("%q %s: rotation %d, the quilt draws %d", c.id, c.appearance, got, c.rotation)
		}
	}
}

// Pieces that share an edge must leave none of the ground showing: a
// four patch over a ground no piece uses has to cover every pixel.
func TestATileLeavesNoGroundBetweenItsPieces(t *testing.T) {
	ground := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 200, A: 255}
	green := color.RGBA{G: 200, A: 255}
	var shapes []tileShape
	third := 1.0 / 3
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			x, y := float64(c)*third, float64(r)*third
			fill := blue
			if (r+c)%2 == 1 {
				fill = green
			}
			// Each cell as two triangles, so diagonals are covered too.
			shapes = append(shapes,
				tileShape{Fill: fill, Pts: [][2]float64{{x, y}, {x + third, y}, {x + third, y + third}}},
				tileShape{Fill: fill, Pts: [][2]float64{{x, y}, {x + third, y + third}, {x, y + third}}})
		}
	}
	body, err := rasterizeTile(ground, shapes, 50)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 50; y++ {
		for x := 0; x < 50; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r != 0 {
				t.Fatalf("ground shows at %d,%d", x, y)
			}
		}
	}
}

func TestADraftedBlockAndTheIconDraw(t *testing.T) {
	var a model.Appearance
	if err := json.Unmarshal([]byte(`{"block":{"grid":2,"seams":[[0,0,8,8]],"colors":{"0,0":[1,2]}},"bundle":["#ff0000","#00ff00","#0000ff"],"rotation":0}`), &a); err != nil {
		t.Fatal(err)
	}
	_, shapes := shapesForPatch("x", a)
	if len(shapes) != 6 {
		t.Fatalf("a 2x2 draft with one diagonal has 6 pieces, got %d", len(shapes))
	}
	ground, icon := iconShapes(iconDesign{}, "#123456")
	if len(icon) == 0 || ground.A != 255 {
		t.Fatalf("an undesigned icon still draws: %d pieces, ground %v", len(icon), ground)
	}
}
