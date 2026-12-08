package transcode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"

	_ "image/gif"
	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Fotos de las galerías: se guardan re-codificadas (sin datos EXIF como la
// ubicación) a un tamaño máximo, con una miniatura para la cuadrícula.

const (
	PhotoMax      = 2048 // lado mayor de la foto que se sirve
	PhotoThumbMax = 600  // lado mayor de la miniatura
	maxPixels     = 80_000_000
)

// ErrNotImage indica que el archivo no es una imagen admitida.
var ErrNotImage = errors.New("no es una imagen JPEG, PNG, WebP o GIF")

func (w *Worker) PhotoDir(albumID string) string { return filepath.Join(w.VideoDir(albumID), "photos") }
func (w *Worker) PhotoPath(albumID string, id int64) string {
	return filepath.Join(w.PhotoDir(albumID), strconv.FormatInt(id, 10)+".jpg")
}
func (w *Worker) PhotoThumbPath(albumID string, id int64) string {
	return filepath.Join(w.PhotoDir(albumID), strconv.FormatInt(id, 10)+"_t.jpg")
}

// DecodePhoto lee una imagen y la gira según su orientación EXIF.
func DecodePhoto(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return nil, errors.New("la imagen es demasiado grande")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotImage
	}
	return orient(img, exifOrientation(data)), nil
}

// SavePhoto guarda la foto y su miniatura; devuelve el tamaño final.
func (w *Worker) SavePhoto(albumID string, id int64, img image.Image) (int, int, error) {
	if err := os.MkdirAll(w.PhotoDir(albumID), 0o750); err != nil {
		return 0, 0, err
	}
	big := fit(img, PhotoMax)
	if err := writeJPEG(w.PhotoPath(albumID, id), big, 88); err != nil {
		return 0, 0, err
	}
	if err := writeJPEG(w.PhotoThumbPath(albumID, id), fit(big, PhotoThumbMax), 80); err != nil {
		return 0, 0, err
	}
	b := big.Bounds()
	return b.Dx(), b.Dy(), nil
}

// SaveCover hace la portada 16:9 de la galería con la foto entera sobre un
// fondo difuminado de ella misma, como las miniaturas de los vídeos.
func (w *Worker) SaveCover(albumID string, img image.Image) error {
	if err := os.MkdirAll(w.VideoDir(albumID), 0o750); err != nil {
		return err
	}
	dst := image.NewRGBA(image.Rect(0, 0, ThumbW, ThumbH))
	b := img.Bounds()
	// Fondo: la foto recortada para cubrir, reducida mucho y ampliada (difumina).
	sw, sh := b.Dx(), b.Dy()
	crop := b
	if sw*ThumbH > sh*ThumbW {
		cw := sh * ThumbW / ThumbH
		crop = image.Rect(b.Min.X+(sw-cw)/2, b.Min.Y, b.Min.X+(sw-cw)/2+cw, b.Max.Y)
	} else {
		ch := sw * ThumbH / ThumbW
		crop = image.Rect(b.Min.X, b.Min.Y+(sh-ch)/2, b.Max.X, b.Min.Y+(sh-ch)/2+ch)
	}
	small := image.NewRGBA(image.Rect(0, 0, 32, 18))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), img, crop, draw.Src, nil)
	draw.BiLinear.Scale(dst, dst.Bounds(), small, small.Bounds(), draw.Src, nil)
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.RGBA{0, 0, 0, 110}), image.Point{}, draw.Over)
	// Delante: la foto entera.
	fw, fh := ThumbW, ThumbH
	if sw*ThumbH > sh*ThumbW {
		fh = sh * ThumbW / sw
	} else {
		fw = sw * ThumbH / sh
	}
	r := image.Rect((ThumbW-fw)/2, (ThumbH-fh)/2, (ThumbW-fw)/2+fw, (ThumbH-fh)/2+fh)
	draw.CatmullRom.Scale(dst, r, img, b, draw.Over, nil)
	return writeJPEG(w.ThumbPath(albumID), dst, 85)
}

func fit(img image.Image, max int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= max && h <= max {
		return img
	}
	if w >= h {
		h, w = h*max/w, max
	} else {
		w, h = w*max/h, max
	}
	dst := image.NewRGBA(image.Rect(0, 0, max1(w), max1(h)))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

func max1(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

func writeJPEG(path string, img image.Image, q int) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	// Las imágenes con transparencia se ponen sobre negro.
	if _, opaque := img.(*image.YCbCr); !opaque {
		bg := image.NewRGBA(img.Bounds())
		draw.Draw(bg, bg.Bounds(), image.Black, image.Point{}, draw.Src)
		draw.Draw(bg, bg.Bounds(), img, img.Bounds().Min, draw.Over)
		img = bg
	}
	err = jpeg.Encode(f, img, &jpeg.Options{Quality: q})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// exifOrientation lee la etiqueta de orientación (1-8) de un JPEG; 1 si no hay.
func exifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // empiezan los datos de la imagen
			return 1
		}
		size := int(binary.BigEndian.Uint16(data[i+2:]))
		if size < 2 || i+2+size > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off:]))
	for k := 0; k < n; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			o := int(bo.Uint16(t[e+8:]))
			if o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
	}
	return 1
}

// orient aplica la orientación EXIF para que la foto quede derecha.
func orient(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	swap := o >= 5
	dw, dh := w, h
	if swap {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			dst.Set(nx, ny, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}
