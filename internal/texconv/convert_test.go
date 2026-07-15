package texconv

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"testing"

	"github.com/pierrec/lz4/v4"
)

func TestConvertRawAndDXTTextures(t *testing.T) {
	tests := []struct {
		name   string
		format int32
		width  int32
		height int32
		data   []byte
		want   color.NRGBA
	}{
		{"rgba", 0, 1, 1, []byte{10, 20, 30, 40}, color.NRGBA{10, 20, 30, 40}},
		{"r8", 9, 1, 1, []byte{77}, color.NRGBA{77, 77, 77, 255}},
		{"rg88", 8, 1, 1, []byte{90, 120}, color.NRGBA{120, 120, 120, 90}},
		{"dxt1", 7, 4, 4, []byte{0x00, 0xf8, 0xe0, 0x07, 0, 0, 0, 0}, color.NRGBA{255, 0, 0, 255}},
		{"dxt3", 6, 4, 4, append(bytes.Repeat([]byte{0xff}, 8), []byte{0x00, 0xf8, 0xe0, 0x07, 0, 0, 0, 0}...), color.NRGBA{255, 0, 0, 255}},
		{"dxt5", 4, 4, 4, append([]byte{0xff, 0, 0, 0, 0, 0, 0, 0}, []byte{0x00, 0xf8, 0xe0, 0x07, 0, 0, 0, 0}...), color.NRGBA{255, 0, 0, 255}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := makeTEX(tt.format, 1, tt.width, tt.height, -1, false, 0, tt.data)
			result, err := Convert(bytes.NewReader(input), int64(len(input)))
			if err != nil {
				t.Fatal(err)
			}
			if result.Extension != ".png" {
				t.Fatalf("unexpected extension %q", result.Extension)
			}
			img, err := png.Decode(bytes.NewReader(result.Data))
			if err != nil {
				t.Fatal(err)
			}
			got := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA)
			if got != tt.want {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestConvertAnimatedTexture(t *testing.T) {
	input := makeAnimatedTEX()
	result, err := Convert(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		t.Fatal(err)
	}
	if result.Extension != ".gif" {
		t.Fatalf("unexpected extension %q", result.Extension)
	}
	animation, err := gif.DecodeAll(bytes.NewReader(result.Data))
	if err != nil {
		t.Fatal(err)
	}
	if len(animation.Image) != 1 || animation.Config.Width != 1 || animation.Config.Height != 1 {
		t.Fatalf("unexpected GIF: %#v", animation)
	}
}

func TestConvertLZ4AndEmbeddedPNG(t *testing.T) {
	raw := bytes.Repeat([]byte{25, 50, 75, 255}, 16)
	compressed := make([]byte, lz4.CompressBlockBound(len(raw)))
	n, err := lz4.CompressBlock(raw, compressed, nil)
	if err != nil || n == 0 {
		t.Fatalf("compress fixture: %d %v", n, err)
	}
	input := makeTEX(0, 2, 4, 4, -1, true, len(raw), compressed[:n])
	result, err := Convert(bytes.NewReader(input), int64(len(input)))
	if err != nil || result.Extension != ".png" {
		t.Fatalf("LZ4 conversion failed: %q %v", result.Extension, err)
	}

	var encoded bytes.Buffer
	fixture := imageFixture()
	if err := png.Encode(&encoded, fixture); err != nil {
		t.Fatal(err)
	}
	embedded := makeTEX(0, 3, 1, 1, 13, false, 0, encoded.Bytes())
	unwrapped, err := Convert(bytes.NewReader(embedded), int64(len(embedded)))
	if err != nil || unwrapped.Extension != ".png" || !bytes.Equal(unwrapped.Data, encoded.Bytes()) {
		t.Fatalf("embedded PNG was not preserved: %v", err)
	}
}

func imageFixture() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, color.NRGBA{1, 2, 3, 255})
	return img
}

func makeTEX(format, version, width, height, imageFormat int32, compressed bool, decodedSize int, data []byte) []byte {
	var output bytes.Buffer
	writeCString := func(value string) { output.WriteString(value); output.WriteByte(0) }
	writeCString("TEXV0005")
	writeCString("TEXI0001")
	for _, value := range []int32{format, 0, width, height, width, height, 0} {
		_ = binary.Write(&output, binary.LittleEndian, value)
	}
	writeCString(map[int32]string{1: "TEXB0001", 2: "TEXB0002", 3: "TEXB0003"}[version])
	_ = binary.Write(&output, binary.LittleEndian, int32(1))
	if version == 3 {
		_ = binary.Write(&output, binary.LittleEndian, imageFormat)
	}
	_ = binary.Write(&output, binary.LittleEndian, int32(1))
	_ = binary.Write(&output, binary.LittleEndian, width)
	_ = binary.Write(&output, binary.LittleEndian, height)
	if version >= 2 {
		flag := int32(0)
		if compressed {
			flag = 1
		}
		_ = binary.Write(&output, binary.LittleEndian, flag)
		_ = binary.Write(&output, binary.LittleEndian, int32(decodedSize))
	}
	_ = binary.Write(&output, binary.LittleEndian, int32(len(data)))
	output.Write(data)
	return output.Bytes()
}

func makeAnimatedTEX() []byte {
	data := makeTEX(0, 1, 1, 1, -1, false, 0, []byte{255, 0, 0, 255})
	var frames bytes.Buffer
	frames.WriteString("TEXS0003")
	frames.WriteByte(0)
	for _, value := range []int32{1, 1, 1, 0} {
		_ = binary.Write(&frames, binary.LittleEndian, value)
	}
	_ = binary.Write(&frames, binary.LittleEndian, float32(0.1))
	for _, value := range []float32{0, 0, 1, 0, 0, 1} {
		_ = binary.Write(&frames, binary.LittleEndian, value)
	}
	// Set the IsGif flag in the TEX header.
	binary.LittleEndian.PutUint32(data[22:26], 4)
	return append(data, frames.Bytes()...)
}
