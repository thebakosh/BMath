package avatar

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

var (
	red  = color.RGBA{220, 30, 30, 255}
	blue = color.RGBA{30, 30, 220, 255}
)

// twoColor рисует картинку w×h: split(x, y) == true → a, иначе b.
func twoColor(w, h int, a, b color.Color, split func(x, y int) bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if split(x, y) {
				img.Set(x, y, a)
			} else {
				img.Set(x, y, b)
			}
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withOrientation вставляет в JPEG сразу после SOI сегмент APP1 с EXIF Orientation.
func withOrientation(data []byte, orient uint16, bo binary.ByteOrder) []byte {
	tiff := make([]byte, 8+2+12+4)
	if bo == binary.LittleEndian {
		copy(tiff, "II")
	} else {
		copy(tiff, "MM")
	}
	bo.PutUint16(tiff[2:], 42)
	bo.PutUint32(tiff[4:], 8) // смещение первого IFD
	bo.PutUint16(tiff[8:], 1) // одна запись
	bo.PutUint16(tiff[10:], 0x0112)
	bo.PutUint16(tiff[12:], 3) // SHORT
	bo.PutUint32(tiff[14:], 1)
	bo.PutUint16(tiff[18:], orient)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	seg = append(seg, payload...)
	out := append([]byte{}, data[:2]...)
	out = append(out, seg...)
	return append(out, data[2:]...)
}

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if format != "jpeg" {
		t.Fatalf("формат %s, нужен jpeg", format)
	}
	if b := img.Bounds(); b.Dx() != Size || b.Dy() != Size {
		t.Fatalf("размер %v, нужен %dx%d", b, Size, Size)
	}
	return img
}

// isRed / isBlue — с запасом на потери JPEG.
func isRed(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return r>>8 > 150 && g>>8 < 100 && b>>8 < 100
}

func isBlue(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return b>>8 > 150 && r>>8 < 100 && g>>8 < 100
}

func TestProcessCenterCrop(t *testing.T) {
	// 400×200: левая половина красная, правая синяя. Центральный квадрат — x 100..300,
	// в нём тоже левая половина красная, правая синяя.
	src := twoColor(400, 200, red, blue, func(x, _ int) bool { return x < 200 })
	out, err := Process(encodePNG(t, src))
	if err != nil {
		t.Fatal(err)
	}
	img := decode(t, out)
	if !isRed(img.At(40, 128)) || !isBlue(img.At(216, 128)) {
		t.Errorf("обрезка не по центру: слева %v, справа %v", img.At(40, 128), img.At(216, 128))
	}

	// 200×400: верх красный, низ синий — квадрат по центру по вертикали.
	src = twoColor(200, 400, red, blue, func(_, y int) bool { return y < 200 })
	out, err = Process(encodePNG(t, src))
	if err != nil {
		t.Fatal(err)
	}
	img = decode(t, out)
	if !isRed(img.At(128, 40)) || !isBlue(img.At(128, 216)) {
		t.Errorf("обрезка не по центру: сверху %v, снизу %v", img.At(128, 40), img.At(128, 216))
	}
}

func TestProcessExifRotation(t *testing.T) {
	// Хранится 300×200: верх красный, низ синий. Orientation 6 — показывать с поворотом
	// на 90° по часовой: верх уходит вправо. Значит, на аватаре справа красное, слева синее.
	src := twoColor(300, 200, red, blue, func(_, y int) bool { return y < 100 })
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		data := withOrientation(encodeJPEG(t, src), 6, bo)
		if got := jpegOrientation(data); got != 6 {
			t.Fatalf("%v: orientation = %d, want 6", bo, got)
		}
		out, err := Process(data)
		if err != nil {
			t.Fatal(err)
		}
		img := decode(t, out)
		if !isBlue(img.At(40, 128)) || !isRed(img.At(216, 128)) {
			t.Errorf("%v: поворот не учтён: слева %v, справа %v", bo, img.At(40, 128), img.At(216, 128))
		}
	}

	// Orientation 3 (180°): верх становится низом.
	out, err := Process(withOrientation(encodeJPEG(t, src), 3, binary.BigEndian))
	if err != nil {
		t.Fatal(err)
	}
	img := decode(t, out)
	if !isBlue(img.At(128, 40)) || !isRed(img.At(128, 216)) {
		t.Errorf("поворот на 180° не учтён")
	}
}

func TestOrientedToStoredIsPermutation(t *testing.T) {
	const w, h = 5, 3 // размеры показываемой картинки
	for orient := 1; orient <= 8; orient++ {
		sw, sh := w, h // размеры хранимой
		if orient >= 5 {
			sw, sh = h, w
		}
		seen := map[[2]int]bool{}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				ox, oy := orientedToStored(x, y, w, h, orient)
				if ox < 0 || oy < 0 || ox >= sw || oy >= sh {
					t.Fatalf("orient %d: (%d,%d) → (%d,%d) вне %dx%d", orient, x, y, ox, oy, sw, sh)
				}
				seen[[2]int{ox, oy}] = true
			}
		}
		if len(seen) != w*h {
			t.Errorf("orient %d: не взаимно однозначно", orient)
		}
	}
}

func TestProcessTransparentGetsWhite(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64)) // полностью прозрачная
	out, err := Process(encodePNG(t, src))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := decode(t, out).At(128, 128).RGBA()
	if r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
		t.Errorf("прозрачное должно стать белым, получилось %d %d %d", r>>8, g>>8, b>>8)
	}
}

func TestProcessStripsExif(t *testing.T) {
	src := twoColor(100, 100, red, blue, func(x, _ int) bool { return x < 50 })
	out, err := Process(withOrientation(encodeJPEG(t, src), 6, binary.BigEndian))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("Exif")) {
		t.Error("в результате остался EXIF")
	}
}

// pngHeader — PNG, у которого есть только сигнатура и IHDR: DecodeConfig его читает,
// а полноценное декодирование не нужно (проверка «бомбы» по размеру в пикселях).
func pngHeader(w, h uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 6 // 8 бит, RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	out := []byte("\x89PNG\r\n\x1a\n")
	out = binary.BigEndian.AppendUint32(out, 13)
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

func TestProcessErrors(t *testing.T) {
	tiny := encodePNG(t, image.NewRGBA(image.Rect(0, 0, 20, 20)))
	cases := []struct {
		name string
		data []byte
		want error
	}{
		{"мусор", []byte("это не картинка"), ErrFormat},
		{"пусто", nil, ErrFormat},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), ErrFormat},
		{"слишком маленькая", tiny, ErrTiny},
		{"бомба", pngHeader(10000, 10000), ErrPixels},
		{"большой файл", make([]byte, MaxUploadBytes+1), ErrTooLarge},
		{"обрезанный файл", encodePNG(t, image.NewRGBA(image.Rect(0, 0, 64, 64)))[:60], ErrFormat},
	}
	for _, c := range cases {
		if _, err := Process(c.data); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
}

func TestJpegOrientationGarbage(t *testing.T) {
	for _, data := range [][]byte{nil, {0xFF}, {0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF}, []byte("not a jpeg")} {
		if got := jpegOrientation(data); got != 1 {
			t.Errorf("%q: %d, want 1", data, got)
		}
	}
}
