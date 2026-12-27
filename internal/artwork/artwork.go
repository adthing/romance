// Package artwork validates and stores images and manuals, and converts images.
package artwork

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"romance/internal/store"
)

// MaxBytes is the largest image accepted.
const MaxBytes = 25 << 20

// MaxManual is the largest manual accepted.
const MaxManual = 100 << 20

const maxPixels = 50_000_000

var ErrNotImage = errors.New("not a PNG, JPEG, WebP or GIF image")

// Check returns the file extension for an image, or an error.
func Check(b []byte) (string, error) {
	if len(b) > MaxBytes {
		return "", errors.New("image is larger than 25 MB")
	}
	c, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return "", ErrNotImage
	}
	if c.Width < 1 || c.Height < 1 || c.Width*c.Height > maxPixels {
		return "", fmt.Errorf("image size %d×%d is not supported", c.Width, c.Height)
	}
	if format == "jpeg" {
		format = "jpg"
	}
	return "." + format, nil
}

// CheckPDF returns an error if b isn't a PDF. Some start with other bytes, which
// readers accept.
func CheckPDF(b []byte) error {
	if len(b) > MaxManual {
		return errors.New("manual is larger than 100 MB")
	}
	if !bytes.Contains(b[:min(len(b), 1024)], []byte("%PDF-")) {
		return errors.New("not a PDF file")
	}
	return nil
}

// Limit is the largest file accepted for a kind of candidate.
func Limit(kind string) int64 {
	if kind == store.Manual {
		return MaxManual
	}
	return MaxBytes
}

// Measure returns the pixel size and byte size of an image file.
func Measure(path string) (width, height int, bytes int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0, 0, 0, err
	}
	c, _, err := image.DecodeConfig(f)
	return c.Width, c.Height, fi.Size(), err
}

// ContentID identifies an image by its bytes.
func ContentID(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// Save stores an image or manual for a game and returns its path below artDir.
func Save(artDir, gameID, kind, candidateID string, b []byte) (string, error) {
	ext, err := ".pdf", error(nil)
	if kind == store.Manual {
		err = CheckPDF(b)
	} else {
		ext, err = Check(b)
	}
	if err != nil {
		return "", err
	}
	rel := filepath.ToSlash(filepath.Join(gameID[:2], gameID, candidateID+ext))
	return rel, store.WriteFile(filepath.Join(artDir, filepath.FromSlash(rel)), b)
}

// PNG converts an image to PNG. A positive width resizes it to that width.
// PNGs that need no resizing are returned unchanged.
func PNG(b []byte, width int) ([]byte, error) {
	ext, err := Check(b)
	if err != nil {
		return nil, err
	}
	c, _, _ := image.DecodeConfig(bytes.NewReader(b))
	if ext == ".png" && (width <= 0 || c.Width == width) {
		return b, nil
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if width > 0 && c.Width != width {
		h := max(1, c.Height*width/c.Width)
		dst := image.NewNRGBA(image.Rect(0, 0, width, h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = dst
	}
	var out bytes.Buffer
	err = png.Encode(&out, img)
	return out.Bytes(), err
}
