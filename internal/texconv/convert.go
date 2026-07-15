package texconv

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"path"
	"strings"

	"github.com/pierrec/lz4/v4"
)

const (
	maxImages      = 100
	maxMipmaps     = 32
	maxMipmapBytes = 250_000_000
	maxPixels      = 100_000_000
)

type Result struct {
	Extension string
	Data      []byte
}

type header struct {
	format                      int32
	flags                       int32
	textureWidth, textureHeight int32
	imageWidth, imageHeight     int32
}

type mipmap struct {
	width, height int
	data          []byte
}

type texFile struct {
	header      header
	imageFormat int32
	images      []mipmap
	frames      []frame
	gifWidth    int
	gifHeight   int
}

type frame struct {
	imageID                        int
	frameTime                      float32
	x, y                           float64
	width, widthY, heightX, height float64
}

func Convert(reader io.Reader, size int64) (Result, error) {
	if size <= 0 || size > 1<<31-1 {
		return Result{}, errors.New("invalid TEX size")
	}
	limited := &io.LimitedReader{R: reader, N: size}
	tex, err := parse(limited)
	if err != nil {
		return Result{}, err
	}
	if len(tex.images) == 0 {
		return Result{}, errors.New("TEX contains no images")
	}
	if tex.header.flags&4 != 0 {
		data, err := convertGIF(tex)
		return Result{Extension: ".gif", Data: data}, err
	}
	first := tex.images[0]
	if tex.imageFormat != -1 {
		ext, ok := embeddedExtension(tex.imageFormat)
		if !ok {
			return Result{}, fmt.Errorf("unsupported embedded image format %d", tex.imageFormat)
		}
		if ext == ".mp4" && !validMP4(first.data) {
			return Result{}, errors.New("invalid MP4 texture payload")
		}
		return Result{Extension: ext, Data: first.data}, nil
	}
	img, err := decodeRaw(first, tex.header.format, int(tex.header.imageWidth), int(tex.header.imageHeight))
	if err != nil {
		return Result{}, err
	}
	var output bytes.Buffer
	if err := png.Encode(&output, img); err != nil {
		return Result{}, err
	}
	return Result{Extension: ".png", Data: output.Bytes()}, nil
}

func OutputName(input, extension string) string {
	return strings.TrimSuffix(input, path.Ext(input)) + extension
}

func parse(reader io.Reader) (texFile, error) {
	magic1, err := readCString(reader, 16)
	if err != nil || magic1 != "TEXV0005" {
		return texFile{}, fmt.Errorf("unsupported TEX magic %q", magic1)
	}
	magic2, err := readCString(reader, 16)
	if err != nil || magic2 != "TEXI0001" {
		return texFile{}, fmt.Errorf("unsupported TEX image magic %q", magic2)
	}
	values := make([]int32, 7)
	for i := range values {
		if err := binary.Read(reader, binary.LittleEndian, &values[i]); err != nil {
			return texFile{}, err
		}
	}
	h := header{format: values[0], flags: values[1], textureWidth: values[2], textureHeight: values[3], imageWidth: values[4], imageHeight: values[5]}
	if !validTexFormat(h.format) {
		return texFile{}, fmt.Errorf("unsupported TEX pixel format %d", h.format)
	}
	containerMagic, err := readCString(reader, 16)
	if err != nil {
		return texFile{}, err
	}
	imageCount, err := readInt32(reader)
	if err != nil || imageCount < 1 || imageCount > maxImages {
		return texFile{}, fmt.Errorf("invalid TEX image count %d", imageCount)
	}
	version := 0
	if _, err := fmt.Sscanf(containerMagic, "TEXB%04d", &version); err != nil || version < 1 || version > 4 {
		return texFile{}, fmt.Errorf("unsupported TEX container %q", containerMagic)
	}
	imageFormat := int32(-1)
	if version == 3 || version == 4 {
		imageFormat, err = readInt32(reader)
		if err != nil {
			return texFile{}, err
		}
	}
	if version == 4 {
		isVideo, err := readInt32(reader)
		if err != nil {
			return texFile{}, err
		}
		if imageFormat == -1 && isVideo == 1 {
			imageFormat = 35
		}
		if imageFormat != 35 {
			version = 3
		}
	}
	tex := texFile{header: h, imageFormat: imageFormat, images: make([]mipmap, 0, imageCount)}
	for i := int32(0); i < imageCount; i++ {
		first, err := readImage(reader, version)
		if err != nil {
			return texFile{}, fmt.Errorf("read TEX image %d: %w", i, err)
		}
		tex.images = append(tex.images, first)
	}
	if h.flags&4 != 0 {
		if err := readFrames(reader, &tex); err != nil {
			return texFile{}, err
		}
	}
	return tex, nil
}

func readImage(reader io.Reader, version int) (mipmap, error) {
	count, err := readInt32(reader)
	if err != nil || count < 1 || count > maxMipmaps {
		return mipmap{}, fmt.Errorf("invalid mipmap count %d", count)
	}
	var first mipmap
	for i := int32(0); i < count; i++ {
		var width, height, compressed, decodedSize int32
		if version == 4 {
			param1, err := readInt32(reader)
			if err != nil || param1 != 1 {
				return mipmap{}, errors.New("invalid TEXB0004 mipmap parameter")
			}
			param2, err := readInt32(reader)
			if err != nil || param2 != 2 {
				return mipmap{}, errors.New("invalid TEXB0004 mipmap parameter")
			}
			if _, err := readCString(reader, 1<<20); err != nil {
				return mipmap{}, err
			}
			param3, err := readInt32(reader)
			if err != nil || param3 != 1 {
				return mipmap{}, errors.New("invalid TEXB0004 mipmap parameter")
			}
		}
		if width, err = readInt32(reader); err != nil {
			return mipmap{}, err
		}
		if height, err = readInt32(reader); err != nil {
			return mipmap{}, err
		}
		if width < 1 || height < 1 || int64(width)*int64(height) > maxPixels {
			return mipmap{}, fmt.Errorf("unsafe mipmap dimensions %dx%d", width, height)
		}
		if version >= 2 {
			compressed, err = readInt32(reader)
			if err != nil {
				return mipmap{}, err
			}
			decodedSize, err = readInt32(reader)
			if err != nil {
				return mipmap{}, err
			}
		}
		byteCount, err := readInt32(reader)
		if err != nil || byteCount < 0 || byteCount > maxMipmapBytes {
			return mipmap{}, fmt.Errorf("invalid mipmap byte count %d", byteCount)
		}
		data := make([]byte, byteCount)
		if _, err := io.ReadFull(reader, data); err != nil {
			return mipmap{}, err
		}
		if compressed == 1 {
			if decodedSize < 1 || decodedSize > maxMipmapBytes {
				return mipmap{}, fmt.Errorf("invalid LZ4 output size %d", decodedSize)
			}
			decoded := make([]byte, decodedSize)
			n, err := lz4.UncompressBlock(data, decoded)
			if err != nil || n != len(decoded) {
				return mipmap{}, errors.New("invalid LZ4 mipmap")
			}
			data = decoded
		}
		if i == 0 {
			first = mipmap{width: int(width), height: int(height), data: data}
		}
	}
	return first, nil
}

func decodeRaw(mip mipmap, format int32, cropWidth, cropHeight int) (*image.NRGBA, error) {
	var img *image.NRGBA
	var err error
	switch format {
	case 0:
		img, err = rgbaImage(mip.width, mip.height, mip.data)
	case 4, 6, 7:
		img, err = decodeDXT(mip.width, mip.height, mip.data, format)
	case 8:
		img, err = rg88Image(mip.width, mip.height, mip.data)
	case 9:
		img, err = r8Image(mip.width, mip.height, mip.data)
	default:
		err = fmt.Errorf("unsupported TEX pixel format %d", format)
	}
	if err != nil {
		return nil, err
	}
	if cropWidth <= 0 {
		cropWidth = mip.width
	}
	if cropHeight <= 0 {
		cropHeight = mip.height
	}
	if cropWidth > mip.width || cropHeight > mip.height {
		return nil, errors.New("TEX crop dimensions exceed mipmap")
	}
	if cropWidth == mip.width && cropHeight == mip.height {
		return img, nil
	}
	cropped := image.NewNRGBA(image.Rect(0, 0, cropWidth, cropHeight))
	draw.Draw(cropped, cropped.Bounds(), img, image.Point{}, draw.Src)
	return cropped, nil
}

func rgbaImage(width, height int, data []byte) (*image.NRGBA, error) {
	if len(data) != width*height*4 {
		return nil, errors.New("invalid RGBA8888 byte count")
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	copy(img.Pix, data)
	return img, nil
}

func r8Image(width, height int, data []byte) (*image.NRGBA, error) {
	if len(data) != width*height {
		return nil, errors.New("invalid R8 byte count")
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i, value := range data {
		offset := i * 4
		img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2], img.Pix[offset+3] = value, value, value, 255
	}
	return img, nil
}

func rg88Image(width, height int, data []byte) (*image.NRGBA, error) {
	if len(data) != width*height*2 {
		return nil, errors.New("invalid RG88 byte count")
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < width*height; i++ {
		alpha, gray := data[i*2], data[i*2+1]
		offset := i * 4
		img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2], img.Pix[offset+3] = gray, gray, gray, alpha
	}
	return img, nil
}

func convertGIF(tex texFile) ([]byte, error) {
	if len(tex.frames) == 0 {
		return nil, errors.New("animated TEX has no frames")
	}
	sources := make([]*image.NRGBA, len(tex.images))
	for i, mip := range tex.images {
		img, err := decodeRaw(mip, tex.header.format, mip.width, mip.height)
		if err != nil {
			return nil, err
		}
		sources[i] = img
	}
	width, height := tex.gifWidth, tex.gifHeight
	if width < 1 || height < 1 || int64(width)*int64(height) > maxPixels {
		return nil, errors.New("invalid animated TEX dimensions")
	}
	paletteWithAlpha := append(color.Palette{color.Transparent}, palette.WebSafe...)
	animation := &gif.GIF{Config: image.Config{ColorModel: paletteWithAlpha, Width: width, Height: height}}
	for _, info := range tex.frames {
		if info.imageID < 0 || info.imageID >= len(sources) {
			return nil, errors.New("animated TEX references an invalid image")
		}
		frameImage, err := extractFrame(sources[info.imageID], info, width, height)
		if err != nil {
			return nil, err
		}
		paletted := image.NewPaletted(frameImage.Bounds(), paletteWithAlpha)
		draw.FloydSteinberg.Draw(paletted, paletted.Bounds(), frameImage, image.Point{})
		animation.Image = append(animation.Image, paletted)
		animation.Delay = append(animation.Delay, max(1, int(math.Round(float64(info.frameTime)*100))))
		animation.Disposal = append(animation.Disposal, gif.DisposalBackground)
	}
	var output bytes.Buffer
	if err := gif.EncodeAll(&output, animation); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func extractFrame(source *image.NRGBA, info frame, outputWidth, outputHeight int) (*image.NRGBA, error) {
	w := info.width
	if w == 0 {
		w = info.heightX
	}
	h := info.height
	if h == 0 {
		h = info.widthY
	}
	x := int(math.Round(math.Min(info.x, info.x+w)))
	y := int(math.Round(math.Min(info.y, info.y+h)))
	width := int(math.Round(math.Abs(w)))
	height := int(math.Round(math.Abs(h)))
	rect := image.Rect(x, y, x+width, y+height)
	if width < 1 || height < 1 || !rect.In(source.Bounds()) {
		return nil, errors.New("animated TEX frame is outside its source image")
	}
	cropped := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(cropped, cropped.Bounds(), source, rect.Min, draw.Src)
	angle := int(math.Round(-(math.Atan2(math.Copysign(1, h), math.Copysign(1, w)) - math.Pi/4) * 180 / math.Pi))
	rotated := rotateRightAngles(cropped, angle)
	canvas := image.NewNRGBA(image.Rect(0, 0, outputWidth, outputHeight))
	draw.Draw(canvas, canvas.Bounds().Intersect(rotated.Bounds()), rotated, image.Point{}, draw.Src)
	return canvas, nil
}

func rotateRightAngles(source *image.NRGBA, degrees int) *image.NRGBA {
	degrees = ((degrees % 360) + 360) % 360
	if degrees == 0 {
		return source
	}
	w, h := source.Bounds().Dx(), source.Bounds().Dy()
	if degrees == 180 {
		output := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				output.SetNRGBA(w-1-x, h-1-y, source.NRGBAAt(x, y))
			}
		}
		return output
	}
	output := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if degrees == 90 {
				output.SetNRGBA(h-1-y, x, source.NRGBAAt(x, y))
			} else {
				output.SetNRGBA(y, w-1-x, source.NRGBAAt(x, y))
			}
		}
	}
	return output
}

func readFrames(reader io.Reader, tex *texFile) error {
	magic, err := readCString(reader, 16)
	if err != nil {
		return err
	}
	version := 0
	if _, err := fmt.Sscanf(magic, "TEXS%04d", &version); err != nil || version < 1 || version > 3 {
		return fmt.Errorf("unsupported animated TEX container %q", magic)
	}
	count, err := readInt32(reader)
	if err != nil || count < 1 || count > 100_000 {
		return fmt.Errorf("invalid animated TEX frame count %d", count)
	}
	if version == 3 {
		w, err := readInt32(reader)
		if err != nil {
			return err
		}
		h, err := readInt32(reader)
		if err != nil {
			return err
		}
		tex.gifWidth, tex.gifHeight = int(w), int(h)
	}
	tex.frames = make([]frame, 0, count)
	for i := int32(0); i < count; i++ {
		id, err := readInt32(reader)
		if err != nil {
			return err
		}
		var duration float32
		if err := binary.Read(reader, binary.LittleEndian, &duration); err != nil {
			return err
		}
		values := make([]float64, 6)
		for j := range values {
			if version == 1 {
				value, err := readInt32(reader)
				if err != nil {
					return err
				}
				values[j] = float64(value)
			} else {
				var value float32
				if err := binary.Read(reader, binary.LittleEndian, &value); err != nil {
					return err
				}
				values[j] = float64(value)
			}
		}
		tex.frames = append(tex.frames, frame{imageID: int(id), frameTime: duration, x: values[0], y: values[1], width: values[2], widthY: values[3], heightX: values[4], height: values[5]})
	}
	if tex.gifWidth == 0 || tex.gifHeight == 0 {
		tex.gifWidth = int(math.Abs(tex.frames[0].width))
		tex.gifHeight = int(math.Abs(tex.frames[0].height))
	}
	return nil
}

func embeddedExtension(format int32) (string, bool) {
	extensions := map[int32]string{0: ".bmp", 1: ".ico", 2: ".jpg", 3: ".jng", 4: ".koa", 5: ".iff", 6: ".mng", 7: ".pbm", 8: ".pbm", 9: ".pcd", 10: ".pcx", 11: ".pgm", 12: ".pgm", 13: ".png", 14: ".ppm", 15: ".ppm", 16: ".ras", 17: ".tga", 18: ".tiff", 19: ".wbmp", 20: ".psd", 21: ".cut", 22: ".xbm", 23: ".xpm", 24: ".dds", 25: ".gif", 26: ".hdr", 27: ".g3", 28: ".sgi", 29: ".exr", 30: ".j2k", 31: ".jp2", 32: ".pfm", 33: ".pict", 34: ".raw", 35: ".mp4"}
	ext, ok := extensions[format]
	return ext, ok
}

func validMP4(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	magic := string(data[4:12])
	return magic == "ftypisom" || magic == "ftypmsnv" || magic == "ftypmp42"
}

func validTexFormat(value int32) bool {
	return value == 0 || value == 4 || value == 6 || value == 7 || value == 8 || value == 9
}

func readInt32(reader io.Reader) (int32, error) {
	var value int32
	err := binary.Read(reader, binary.LittleEndian, &value)
	return value, err
}

func readCString(reader io.Reader, max int) (string, error) {
	data := make([]byte, 0, min(max, 16))
	var one [1]byte
	for len(data) < max {
		if _, err := io.ReadFull(reader, one[:]); err != nil {
			return "", err
		}
		if one[0] == 0 {
			return string(data), nil
		}
		data = append(data, one[0])
	}
	return "", errors.New("unterminated TEX string")
}
