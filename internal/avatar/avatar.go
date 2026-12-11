// Package avatar превращает загруженную картинку в аватар: квадрат Size×Size в JPEG.
//
// Картинка всегда декодируется и кодируется заново: так из файла пропадают EXIF
// (в том числе геолокация с телефона) и любое постороннее содержимое, а в базе
// лежат только маленькие (~10 КБ) JPEG одного размера.
package avatar

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif" // регистрация декодеров
	"image/jpeg"
	_ "image/png"
)

const (
	Size           = 256        // сторона аватара в пикселях
	MaxUploadBytes = 8 << 20    // 8 МБ — фото с телефона без уменьшения в браузере
	maxPixels      = 30_000_000 // защита от «бомб»: маленький файл, огромная картинка
	quality        = 85         // качество JPEG
	samples        = 4          // субпикселей на сторону при уменьшении (сглаживание)
	sem            = 2          // сколько картинок обрабатывается одновременно
)

var (
	ErrTooLarge = errors.New("файл больше 8 МБ")
	ErrFormat   = errors.New("формат не поддерживается — нужна картинка JPEG, PNG или GIF")
	ErrPixels   = errors.New("картинка слишком большая по размеру в пикселях")
	ErrTiny     = errors.New("картинка слишком маленькая — нужно хотя бы 32×32")
)

// ограничение параллельной обработки: декодирование большого фото занимает десятки МБ памяти
var slots = make(chan struct{}, sem)

// Process проверяет и преобразует загруженный файл в аватар (JPEG Size×Size).
func Process(data []byte) ([]byte, error) {
	if len(data) > MaxUploadBytes {
		return nil, ErrTooLarge
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrFormat
	}
	if cfg.Width*cfg.Height > maxPixels || cfg.Width > 20000 || cfg.Height > 20000 {
		return nil, ErrPixels
	}
	if cfg.Width < 32 || cfg.Height < 32 {
		return nil, ErrTiny
	}

	slots <- struct{}{}
	defer func() { <-slots }()

	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrFormat
	}
	orient := 1
	if format == "jpeg" {
		orient = jpegOrientation(data)
	}
	dst := squareThumb(src, orient, Size)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// squareThumb вырезает центральный квадрат (с учётом EXIF-поворота) и уменьшает его до size×size.
// Каждый пиксель результата — среднее samples×samples точек исходника: без лишних копий
// большой картинки в памяти.
func squareThumb(src image.Image, orient, size int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy() // размеры в том виде, как картинка хранится
	if orient >= 5 {       // повороты на 90° меняют стороны местами
		w, h = h, w
	}
	side := min(w, h)
	offX, offY := (w-side)/2, (h-side)/2

	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	// белый фон для прозрачных PNG: JPEG прозрачность не поддерживает
	step := float64(side) / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, bl, a uint64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					// точка в «правильно повёрнутой» картинке
					px := offX + int((float64(x)+(float64(sx)+0.5)/samples)*step)
					py := offY + int((float64(y)+(float64(sy)+0.5)/samples)*step)
					px, py = min(px, w-1), min(py, h-1)
					ox, oy := orientedToStored(px, py, w, h, orient)
					cr, cg, cb, ca := src.At(b.Min.X+ox, b.Min.Y+oy).RGBA()
					r, g, bl, a = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca)
				}
			}
			n := uint64(samples * samples)
			// наложение на белый: c + (1 - alpha) * white (цвета уже домножены на альфу)
			white := (0xffff*n - a) / n
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8((r/n + white) >> 8),
				G: uint8((g/n + white) >> 8),
				B: uint8((bl/n + white) >> 8),
				A: 0xff,
			})
		}
	}
	return dst
}

// orientedToStored переводит координаты пикселя повёрнутой (как надо показывать) картинки
// шириной w и высотой h в координаты хранимой. orient — значение EXIF Orientation (1–8).
func orientedToStored(x, y, w, h, orient int) (int, int) {
	switch orient {
	case 2: // зеркально по горизонтали
		return w - 1 - x, y
	case 3: // поворот на 180°
		return w - 1 - x, h - 1 - y
	case 4: // зеркально по вертикали
		return x, h - 1 - y
	case 5: // транспонирование
		return y, x
	case 6: // показывать с поворотом на 90° по часовой (типичное фото «портретом» с телефона)
		return y, w - 1 - x
	case 7: // транспонирование по побочной диагонали
		return h - 1 - y, w - 1 - x
	case 8: // поворот на 90° против часовой
		return h - 1 - y, x
	}
	return x, y
}

// jpegOrientation достаёт тег Orientation (0x0112) из EXIF JPEG-файла. 1 — если его нет.
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // начались данные изображения — EXIF уже не будет
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[i+2:]))
		if segLen < 2 || i+2+segLen > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+segLen]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		i += 2 + segLen
	}
	return 1
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:]) != 42 {
		return 1
	}
	ifd := int(bo.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 1
	}
	n := int(bo.Uint16(tiff[ifd:]))
	for k := 0; k < n; k++ {
		e := ifd + 2 + k*12
		if e+12 > len(tiff) {
			return 1
		}
		if bo.Uint16(tiff[e:]) == 0x0112 {
			v := int(bo.Uint16(tiff[e+8:]))
			if v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
