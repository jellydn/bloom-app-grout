// Package picture writes images in the one PNG form Bloom is known to draw.
//
// Bloom loads pictures with SDL2_image. It showed a 1-bit grayscale PNG as a
// blank white box, while its own icons are all 8-bit RGBA, so everything this
// app puts on screen or on the card is written that way.
package picture

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // RomM keeps covers as PNG, JPEG, GIF or WebP.
	_ "image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// EncodePNG writes img as an 8-bit RGBA PNG.
func EncodePNG(img image.Image) ([]byte, error) {
	rgba := image.NewNRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	// Go saves a fully opaque picture as 24-bit RGB. One corner pixel a shade
	// off opaque keeps the alpha channel Bloom's icons have.
	if rgba.Bounds().Empty() {
		return nil, fmt.Errorf("the picture is empty")
	}
	corner := rgba.NRGBAAt(rgba.Bounds().Min.X, rgba.Bounds().Min.Y)
	if corner.A == 0xff {
		corner.A = 0xfe
		rgba.SetNRGBA(rgba.Bounds().Min.X, rgba.Bounds().Min.Y, color.NRGBA(corner))
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Cover decodes a downloaded cover and shrinks it to fit maxSide pixels. A
// full-size cover is often over a megabyte; Bloom draws it at a fraction of
// that, and decoding it on a handheld would slow every list down.
func Cover(data []byte, maxSide int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("the cover is not a picture Grout can read: %w", err)
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w > maxSide || h > maxSide {
		if w >= h {
			w, h = maxSide, max(1, h*maxSide/w)
		} else {
			w, h = max(1, w*maxSide/h), maxSide
		}
		small := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = small
	}
	return EncodePNG(img)
}
