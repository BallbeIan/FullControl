package main

import (
	"image"
	"runtime"
	"sync"
)

// boxScaleBGRA shrinks a screen copy (Windows hands it over as BGRA, rows top to bottom, no padding) to dw x dh by
// averaging every block of source pixels that lands on a destination pixel, and turns it into an RGBA picture on the way.
// It reads each source pixel once, with integer maths, spread over the CPU's cores: a 4K screen takes a few milliseconds,
// where scaling a decoded picture with floating point took many times longer. Averaging (rather than picking single
// pixels) keeps thin text readable. dw and dh must not be larger than sw and sh.
func boxScaleBGRA(src []byte, sw, sh, dw, dh int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	xs := make([]int, dw+1)
	for x := range xs {
		xs[x] = x * sw / dw
	}
	workers := min(runtime.NumCPU(), 8, dh)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(first, step int) {
			defer wg.Done()
			column := make([]uint32, sw*3) // sums of the source rows of one destination row, per source column
			for y := first; y < dh; y += step {
				y0, y1 := y*sh/dh, (y+1)*sh/dh
				if y1 <= y0 {
					y1 = y0 + 1
				}
				clear(column)
				for sy := y0; sy < y1; sy++ {
					row := src[sy*sw*4 : (sy+1)*sw*4]
					for sx, c := 0, 0; sx < sw; sx, c = sx+1, c+3 {
						p := row[sx*4 : sx*4+3 : sx*4+3]
						column[c] += uint32(p[2]) // red (the source is blue, green, red)
						column[c+1] += uint32(p[1])
						column[c+2] += uint32(p[0])
					}
				}
				out := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
				for x := 0; x < dw; x++ {
					x0, x1 := xs[x], xs[x+1]
					if x1 <= x0 {
						x1 = x0 + 1
					}
					var r, g, b uint32
					for c := x0 * 3; c < x1*3; c += 3 {
						r += column[c]
						g += column[c+1]
						b += column[c+2]
					}
					n := uint32((x1 - x0) * (y1 - y0))
					o := out[x*4 : x*4+4 : x*4+4]
					o[0], o[1], o[2], o[3] = uint8((r+n/2)/n), uint8((g+n/2)/n), uint8((b+n/2)/n), 255
				}
			}
		}(w, workers)
	}
	wg.Wait()
	return dst
}
