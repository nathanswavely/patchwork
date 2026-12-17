package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/draw"
	"image/png"
)

// The limits a logo is held to
// (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md). They are small on
// purpose: this is the one image whose bytes live on the instance, and the
// instance is somebody's Raspberry Pi.
const (
	// logoMaxSide and logoMinSide bound the square, in pixels. 256 covers a
	// 72px plate on a 3x screen with room to spare.
	logoMaxSide = 256
	logoMinSide = 32
	// logoMaxBytes caps the PNG the server keeps, after its own encode.
	logoMaxBytes = 64 << 10
	// logoMaxUpload caps the PNG as sent. The browser has already resized
	// it, so anything larger did not come from the form.
	logoMaxUpload = 96 << 10
)

// normalizeLogo turns an upload into the two images the instance keeps: the
// logo encoded again by this process, and its one-channel print mask. The
// string is a message for the person when the upload is refused.
//
// Nothing of the upload is stored as sent. Decoding and encoding again drops
// every ancillary chunk (text, EXIF, colour profiles) and anything appended
// after the image, so what is served is only ever pixels this code wrote.
func normalizeLogo(raw []byte) (logo, mask []byte, refusal string) {
	if len(raw) > logoMaxUpload {
		return nil, nil, "that file is too large for a logo"
	}
	// The header first: the dimensions are checked before any pixel is
	// decoded, so a small file that declares an enormous image costs
	// nothing.
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, "a logo has to be a PNG image"
	}
	if cfg.Width != cfg.Height {
		return nil, nil, "a logo has to be square"
	}
	if cfg.Width > logoMaxSide || cfg.Width < logoMinSide {
		return nil, nil, "a logo is between 32 and 256 pixels square"
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, "that image could not be read"
	}

	side := cfg.Width
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)

	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&out, img); err != nil {
		return nil, nil, "that image could not be saved"
	}
	if out.Len() > logoMaxBytes {
		return nil, nil, "that logo is too detailed to store; try a simpler version of it"
	}

	var maskOut bytes.Buffer
	if err := enc.Encode(&maskOut, logoPrintMask(img)); err != nil {
		return nil, nil, "that image could not be saved"
	}
	return out.Bytes(), maskOut.Bytes(), ""
}

// logoPrintMask reduces a logo to the shape the quilt prints in one colour:
// everything that is not background.
//
// Background is what is transparent where the logo has transparency, and
// otherwise whatever colour its corners are. The rule is a silhouette and
// nothing cleverer, so that what a patch's admins see in the preview is what
// they can predict: a logo that wants its inner detail printed is uploaded
// as that shape on a clear background.
func logoPrintMask(img *image.NRGBA) *image.Gray {
	b := img.Bounds()
	side := b.Dx()
	mask := image.NewGray(b)

	clear := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] < 128 {
			clear++
		}
	}
	// A logo with a clear background: its own alpha is the shape.
	if clear*50 >= side*side {
		for i, j := 3, 0; i < len(img.Pix); i, j = i+4, j+1 {
			mask.Pix[j] = img.Pix[i]
		}
		return mask
	}

	// An opaque one: the shape is whatever differs from the corners.
	var r, g, bl int
	for _, p := range []image.Point{{0, 0}, {side - 1, 0}, {0, side - 1}, {side - 1, side - 1}} {
		c := img.NRGBAAt(p.X, p.Y)
		r, g, bl = r+int(c.R), g+int(c.G), bl+int(c.B)
	}
	r, g, bl = r/4, g/4, bl/4
	for i, j := 0, 0; i < len(img.Pix); i, j = i+4, j+1 {
		d := max(absInt(int(img.Pix[i])-r), absInt(int(img.Pix[i+1])-g), absInt(int(img.Pix[i+2])-bl))
		// A soft step from 24 to 72, so an antialiased edge stays one.
		v := (d - 24) * 255 / 48
		mask.Pix[j] = uint8(min(255, max(0, v)))
	}
	return mask
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// tintLogoPrint colours a print mask with one colour and returns it as a
// PNG. The image is paletted, 256 entries of the one colour at rising
// opacity, so the answer is a few kilobytes and costs one pass to make.
func tintLogoPrint(maskPNG []byte, c color.NRGBA) ([]byte, error) {
	m, err := png.Decode(bytes.NewReader(maskPNG))
	if err != nil {
		return nil, err
	}
	gray, ok := m.(*image.Gray)
	if !ok {
		b := m.Bounds()
		gray = image.NewGray(b)
		draw.Draw(gray, b, m, b.Min, draw.Src)
	}
	pal := make(color.Palette, 256)
	for i := range pal {
		pal[i] = color.NRGBA{R: c.R, G: c.G, B: c.B, A: uint8(i)}
	}
	out := image.NewPaletted(gray.Bounds(), pal)
	copy(out.Pix, gray.Pix)
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// logoVersion is the short hash that goes in a logo's address.
func logoVersion(logo []byte) string {
	sum := sha256.Sum256(logo)
	return hex.EncodeToString(sum[:6])
}

// parseHexColor reads six hex digits, with no leading '#'.
func parseHexColor(s string) (color.NRGBA, bool) {
	if len(s) != 6 {
		return color.NRGBA{}, false
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return color.NRGBA{}, false
	}
	return color.NRGBA{R: b[0], G: b[1], B: b[2], A: 255}, true
}
