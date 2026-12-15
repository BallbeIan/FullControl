package main

import (
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"net/http"
	"strconv"
	"time"
)

// screenHandler serves GET /screen?width=1280&quality=60: a JPEG of the whole primary screen, scaled down to the
// requested width. The phone asks for one picture after another to get a live view.
func screenHandler(src screenSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "use GET", http.StatusMethodNotAllowed)
			return
		}
		if !src.Supported() {
			http.Error(w, "screen view is not supported on this PC", http.StatusNotImplemented)
			return
		}
		width := intParam(r, "width", 1280, 160, 3840)
		quality := intParam(r, "quality", 60, 10, 95)
		img, err := src.Capture(width)
		if err != nil {
			http.Error(w, "could not capture the screen: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if img.Bounds().Dx() > width {
			img = scaleTo(img, width)
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_ = jpeg.Encode(w, img, &jpeg.Options{Quality: quality})
	})
}

func intParam(r *http.Request, name string, def, min, max int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// scaleTo shrinks img to the given width, keeping the shape. Big reductions are first averaged down by a whole
// number (so thin text doesn't shimmer), then finished with bilinear sampling. img must start at (0,0).
func scaleTo(img *image.RGBA, width int) *image.RGBA {
	for img.Bounds().Dx() >= width*2 {
		img = halve(img)
	}
	sw, sh := img.Bounds().Dx(), img.Bounds().Dy()
	if sw <= width {
		return img
	}
	height := sh * width / sw
	if height < 1 {
		height = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	xr, yr := float64(sw)/float64(width), float64(sh)/float64(height)
	for y := 0; y < height; y++ {
		fy := (float64(y)+0.5)*yr - 0.5
		y0 := int(math.Floor(fy))
		wy := fy - float64(y0)
		y1 := min(max(y0+1, 0), sh-1)
		y0 = min(max(y0, 0), sh-1)
		for x := 0; x < width; x++ {
			fx := (float64(x)+0.5)*xr - 0.5
			x0 := int(math.Floor(fx))
			wx := fx - float64(x0)
			x1 := min(max(x0+1, 0), sw-1)
			x0 = min(max(x0, 0), sw-1)
			d := dst.Pix[y*dst.Stride+x*4:]
			for c := 0; c < 4; c++ {
				p00 := float64(img.Pix[y0*img.Stride+x0*4+c])
				p10 := float64(img.Pix[y0*img.Stride+x1*4+c])
				p01 := float64(img.Pix[y1*img.Stride+x0*4+c])
				p11 := float64(img.Pix[y1*img.Stride+x1*4+c])
				top := p00*(1-wx) + p10*wx
				bottom := p01*(1-wx) + p11*wx
				d[c] = uint8(top*(1-wy) + bottom*wy + 0.5)
			}
		}
	}
	return dst
}

// halve averages every 2x2 block of pixels into one.
func halve(img *image.RGBA) *image.RGBA {
	sw, sh := img.Bounds().Dx(), img.Bounds().Dy()
	dw, dh := sw/2, sh/2
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			for c := 0; c < 4; c++ {
				sum := int(img.Pix[(2*y)*img.Stride+(2*x)*4+c]) + int(img.Pix[(2*y)*img.Stride+(2*x+1)*4+c]) +
					int(img.Pix[(2*y+1)*img.Stride+(2*x)*4+c]) + int(img.Pix[(2*y+1)*img.Stride+(2*x+1)*4+c])
				dst.Pix[y*dst.Stride+x*4+c] = uint8((sum + 2) / 4)
			}
		}
	}
	return dst
}

// arrow is the mouse pointer, drawn onto captured pictures because Windows doesn't include it in a screen copy.
// 1 = black outline, 2 = white fill.
var arrow = []string{
	"1",
	"11",
	"121",
	"1221",
	"12221",
	"122221",
	"1222221",
	"12222221",
	"122222221",
	"1222222221",
	"12222211111",
	"1221221",
	"121 1221",
	"11  1221",
	"1    1221",
	"     1221",
	"      11",
}

func drawCursor(img *image.RGBA, x, y int) {
	b := img.Bounds()
	for dy, row := range arrow {
		for dx, ch := range row {
			var c color.RGBA
			switch ch {
			case '1':
				c = color.RGBA{0, 0, 0, 255}
			case '2':
				c = color.RGBA{255, 255, 255, 255}
			default:
				continue
			}
			px, py := x+dx, y+dy
			if px >= b.Min.X && px < b.Max.X && py >= b.Min.Y && py < b.Max.Y {
				img.SetRGBA(px, py, c)
			}
		}
	}
}

// dryRunScreen is a test pattern, so the phone's screen view can be tried without a real desktop: a gradient with a
// bar that moves, which makes it obvious the picture is live.
type dryRunScreen struct{}

func (dryRunScreen) Supported() bool { return true }
func (dryRunScreen) Capture(int) (*image.RGBA, error) {
	const w, h = 1280, 720
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bar := int(time.Now().UnixMilli()/8) % w
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{uint8(40 + x*100/w), uint8(60 + y*120/h), 200, 255}
			if x >= bar && x < bar+20 {
				c = color.RGBA{255, 255, 255, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img, nil
}
