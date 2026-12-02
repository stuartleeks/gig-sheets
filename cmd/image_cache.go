package cmd

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"strings"
	"sync"
)

// processedImage holds a cropped image encoded and ready to register with gofpdf.
type processedImage struct {
	data      []byte
	imageType string
	err       error
}

type imageCacheEntry struct {
	once   sync.Once
	result processedImage
}

// imageCache shares cropped/encoded images across PDFs generated in a single run.
// It is safe for concurrent use; each image path is processed at most once.
type imageCache struct {
	mu      sync.Mutex
	entries map[string]*imageCacheEntry
}

func newImageCache() *imageCache {
	return &imageCache{entries: make(map[string]*imageCacheEntry)}
}

// get returns the cropped and encoded image for imagePath, processing it on first use.
func (c *imageCache) get(imagePath string, songName string) processedImage {
	c.mu.Lock()
	entry, ok := c.entries[imagePath]
	if !ok {
		entry = &imageCacheEntry{}
		c.entries[imagePath] = entry
	}
	c.mu.Unlock()

	entry.once.Do(func() {
		entry.result = processImage(imagePath, songName)
	})
	return entry.result
}

func processImage(imagePath string, songName string) processedImage {
	croppedImg, err := cropImage(imagePath, songName)
	if err != nil {
		return processedImage{err: fmt.Errorf("could not crop image: %w", err)}
	}

	var buf bytes.Buffer
	imageType := "PNG"
	switch strings.ToLower(filepath.Ext(imagePath)) {
	case ".jpg", ".jpeg":
		imageType = "JPG"
		err = jpeg.Encode(&buf, croppedImg, &jpeg.Options{Quality: 90})
	default:
		err = png.Encode(&buf, croppedImg)
	}
	if err != nil {
		return processedImage{err: fmt.Errorf("could not encode cropped image: %w", err)}
	}

	return processedImage{data: buf.Bytes(), imageType: imageType}
}
