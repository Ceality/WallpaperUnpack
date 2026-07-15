package texconv

import (
	"errors"
	"image"
	"image/color"
)

func decodeDXT(width, height int, data []byte, format int32) (*image.NRGBA, error) {
	blockSize := 16
	if format == 7 {
		blockSize = 8
	}
	blocksX, blocksY := (width+3)/4, (height+3)/4
	if len(data) != blocksX*blocksY*blockSize {
		return nil, errors.New("invalid DXT byte count")
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	offset := 0
	for by := 0; by < blocksY; by++ {
		for bx := 0; bx < blocksX; bx++ {
			pixels := decodeDXTBlock(data[offset:offset+blockSize], format)
			offset += blockSize
			for py := 0; py < 4; py++ {
				for px := 0; px < 4; px++ {
					x, y := bx*4+px, by*4+py
					if x < width && y < height {
						img.SetNRGBA(x, y, pixels[py*4+px])
					}
				}
			}
		}
	}
	return img, nil
}

func decodeDXTBlock(block []byte, format int32) [16]color.NRGBA {
	colorOffset := 0
	if format == 4 || format == 6 {
		colorOffset = 8
	}
	c0 := uint16(block[colorOffset]) | uint16(block[colorOffset+1])<<8
	c1 := uint16(block[colorOffset+2]) | uint16(block[colorOffset+3])<<8
	colors := [4]color.NRGBA{rgb565(c0), rgb565(c1)}
	if format == 7 && c0 <= c1 {
		colors[2] = mix(colors[0], colors[1], 1, 1, 2)
		colors[3] = color.NRGBA{}
	} else {
		colors[2] = mix(colors[0], colors[1], 2, 1, 3)
		colors[3] = mix(colors[0], colors[1], 1, 2, 3)
	}
	var output [16]color.NRGBA
	indices := uint32(block[colorOffset+4]) | uint32(block[colorOffset+5])<<8 | uint32(block[colorOffset+6])<<16 | uint32(block[colorOffset+7])<<24
	for i := 0; i < 16; i++ {
		output[i] = colors[(indices>>uint(i*2))&3]
	}
	if format == 6 {
		for i := 0; i < 16; i++ {
			nibble := (block[i/2] >> uint((i%2)*4)) & 0x0f
			output[i].A = nibble | nibble<<4
		}
	} else if format == 4 {
		a0, a1 := block[0], block[1]
		alphas := [8]byte{a0, a1}
		if a0 > a1 {
			for i := 1; i < 7; i++ {
				alphas[i+1] = byte(((7-i)*int(a0) + i*int(a1)) / 7)
			}
		} else {
			for i := 1; i < 5; i++ {
				alphas[i+1] = byte(((5-i)*int(a0) + i*int(a1)) / 5)
			}
			alphas[6], alphas[7] = 0, 255
		}
		var alphaBits uint64
		for i := 0; i < 6; i++ {
			alphaBits |= uint64(block[2+i]) << uint(i*8)
		}
		for i := 0; i < 16; i++ {
			output[i].A = alphas[(alphaBits>>uint(i*3))&7]
		}
	}
	return output
}

func rgb565(value uint16) color.NRGBA {
	r := byte((value >> 11) & 31)
	g := byte((value >> 5) & 63)
	b := byte(value & 31)
	return color.NRGBA{R: r<<3 | r>>2, G: g<<2 | g>>4, B: b<<3 | b>>2, A: 255}
}

func mix(a, b color.NRGBA, aw, bw, divisor int) color.NRGBA {
	return color.NRGBA{R: byte((aw*int(a.R) + bw*int(b.R)) / divisor), G: byte((aw*int(a.G) + bw*int(b.G)) / divisor), B: byte((aw*int(a.B) + bw*int(b.B)) / divisor), A: 255}
}
