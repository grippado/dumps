package main

import (
	"bytes"
	"crypto/sha256"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
)

const (
	coverWidth  = 640
	coverHeight = 400
)

var coverPalettes = [][3]color.RGBA{
	{{23, 37, 84, 255}, {59, 130, 246, 255}, {250, 204, 21, 255}},
	{{6, 58, 46, 255}, {16, 185, 129, 255}, {254, 243, 199, 255}},
	{{67, 20, 7, 255}, {234, 88, 12, 255}, {254, 215, 170, 255}},
	{{46, 16, 101, 255}, {139, 92, 246, 255}, {251, 207, 232, 255}},
	{{15, 23, 42, 255}, {71, 85, 105, 255}, {56, 189, 248, 255}},
	{{80, 7, 36, 255}, {225, 29, 72, 255}, {254, 226, 226, 255}},
}

func coverJPEG(seed string) ([]byte, error) {
	sum := sha256.Sum256([]byte(seed))
	pal := coverPalettes[int(sum[0])%len(coverPalettes)]
	img := image.NewRGBA(image.Rect(0, 0, coverWidth, coverHeight))
	fill := func(r image.Rectangle, c color.RGBA) {
		draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(img.Bounds(), pal[0])
	const cell = 80
	for row := range 3 {
		for col := range 8 {
			b := sum[1+row*8+col]
			at := image.Rect(col*cell, 80+row*cell, (col+1)*cell, 80+(row+1)*cell)
			switch b % 4 {
			case 0:
				fill(at.Inset(8), pal[1])
			case 1:
				fill(image.Rect(at.Min.X+8, at.Min.Y+32, at.Max.X-8, at.Max.Y-32), pal[2])
			}
		}
	}
	fill(image.Rect(40, 32, 200, 48), pal[2])
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: thumbQuality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
