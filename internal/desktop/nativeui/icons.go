package nativeui

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
)

// Embedded Granary Amber app icons and menu-bar / system-tray template assets.
//
//go:embed icons/icon-16.png
var Icon16PNG []byte

//go:embed icons/icon-32.png
var Icon32PNG []byte

//go:embed icons/icon-64.png
var Icon64PNG []byte

//go:embed icons/icon-256.png
var Icon256PNG []byte

//go:embed icons/icon.svg
var IconSVG []byte

//go:embed icons/tray-16.png
var Tray16PNG []byte

//go:embed icons/tray-22.png
var Tray22PNG []byte

//go:embed icons/tray-32.png
var Tray32PNG []byte

// DecodeIconBGRA decodes an embedded PNG into top-down 32-bit BGRA pixels (0xAARRGGBB in little-endian uint32).
// When whiteTemplate is true, non-transparent pixels are rendered as pure white preserving alpha (for dark Windows trays).
func DecodeIconBGRA(pngBytes []byte, whiteTemplate bool) (width int, height int, pixels []uint32, err error) {
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return 0, 0, nil, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]uint32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r16, g16, b16, a16 := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			a := uint32(a16 >> 8)
			if a == 0 {
				out[y*w+x] = 0
				continue
			}
			var r, g, bl uint32
			if whiteTemplate {
				// Premultiplied white for crisp alpha edges in Win32 CreateIconIndirect
				r, g, bl = a, a, a
			} else {
				// image.Color.RGBA() returns alpha-premultiplied 16-bit channels
				r = uint32(r16 >> 8)
				g = uint32(g16 >> 8)
				bl = uint32(b16 >> 8)
			}
			out[y*w+x] = (a << 24) | (r << 16) | (g << 8) | bl
		}
	}
	_ = image.Point{}
	return w, h, out, nil
}
