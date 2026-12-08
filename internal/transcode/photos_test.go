package transcode

import (
	"image"
	"image/color"
	"testing"
)

func TestOrient(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255}) // arriba a la izquierda
	r := orient(img, 6)                       // girar 90° a la derecha
	if b := r.Bounds(); b.Dx() != 2 || b.Dy() != 3 {
		t.Fatalf("tamaño: %v", b)
	}
	if c := color.RGBAModel.Convert(r.At(1, 0)).(color.RGBA); c.R != 255 {
		t.Fatalf("la esquina debería pasar arriba a la derecha: %v", c)
	}
}

func TestExifOrientation(t *testing.T) {
	// JPEG mínimo con un APP1 Exif (big endian) y orientación 8.
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 8, 0, 0, 0, 0, 0, 0}
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	n := len(app1) + 2
	data := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, byte(n >> 8), byte(n)}, app1...)
	data = append(data, 0xFF, 0xD9)
	if o := exifOrientation(data); o != 8 {
		t.Fatalf("orientación = %d", o)
	}
	if o := exifOrientation([]byte("nada")); o != 1 {
		t.Fatalf("sin exif = %d", o)
	}
}
