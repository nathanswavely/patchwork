package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/draw"
	"image/png"
)

// The limits a logo is held to
// (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md). They are small on
// purpose: this is the one image whose bytes live on the instance, and the
// instance is somebody's Raspberry Pi.
const (
	// logoMaxSide and logoMinSide bound the square, in pixels. 256 covers a
	// quarter of a tile on a 3x screen with room to spare.
	logoMaxSide = 256
	logoMinSide = 32
	// logoMaxBytes caps the PNG the server keeps, after its own encode.
	logoMaxBytes = 64 << 10
	// logoMaxUpload caps the PNG as sent. The browser has already resized
	// it, so anything larger did not come from the form.
	logoMaxUpload = 96 << 10
)

// normalizeLogo turns an upload into the image the instance keeps: the logo
// encoded again by this process. The string is a message for the person
// when the upload is refused.
//
// Nothing of the upload is stored as sent. Decoding and encoding again drops
// every ancillary chunk (text, EXIF, colour profiles) and anything appended
// after the image, so what is served is only ever pixels this code wrote.
func normalizeLogo(raw []byte) (logo []byte, refusal string) {
	if len(raw) > logoMaxUpload {
		return nil, "that file is too large for a logo"
	}
	// The header first: the dimensions are checked before any pixel is
	// decoded, so a small file that declares an enormous image costs
	// nothing.
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, "a logo has to be a PNG image"
	}
	if cfg.Width != cfg.Height {
		return nil, "a logo has to be square"
	}
	if cfg.Width > logoMaxSide || cfg.Width < logoMinSide {
		return nil, "a logo is between 32 and 256 pixels square"
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "that image could not be read"
	}

	side := cfg.Width
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)

	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&out, img); err != nil {
		return nil, "that image could not be saved"
	}
	if out.Len() > logoMaxBytes {
		return nil, "that logo is too detailed to store; try a simpler version of it"
	}

	return out.Bytes(), ""
}

// logoVersion is the short hash that goes in a logo's address.
func logoVersion(logo []byte) string {
	sum := sha256.Sum256(logo)
	return hex.EncodeToString(sum[:6])
}
