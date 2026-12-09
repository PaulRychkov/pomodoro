package activity

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"time"
)

var ErrUnsupported = errors.New("activity sampling is not supported on this platform")

type Sampler interface {
	Sample(now time.Time) (Sample, error)
	Foreground() (Window, error)
	Thumb(w Window) ([]byte, error)
	Shot(w Window, maxWidth int) ([]byte, error)
}

const (
	thumbWidth  = 128
	thumbHeight = 72
	shotWidth   = 1024
)

func classify(s *Sample, ownPID uint32) {
	w := s.Window
	s.Own = w.PID == ownPID || IsOwnApp(w.App)
	s.Remote = IsRemoteClient(w.App, w.Class)
	s.Protected = s.Remote || IsProtected(w.App)
	s.Locked = s.SecureDesktop || w.App == "lockapp" || w.App == "logonui"
	s.NoWindow = w.Handle == 0 && !s.Locked
}

func grayscale(bgra []byte) []byte {
	out := make([]byte, len(bgra)/4)
	for i := range out {
		b, g, r := int(bgra[i*4]), int(bgra[i*4+1]), int(bgra[i*4+2])
		out[i] = byte((r*299 + g*587 + b*114) / 1000)
	}
	return out
}

func encodeJPEG(bgra []byte, w, h int) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		img.Pix[i*4] = bgra[i*4+2]
		img.Pix[i*4+1] = bgra[i*4+1]
		img.Pix[i*4+2] = bgra[i*4]
		img.Pix[i*4+3] = 255
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 60}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func scaledSize(srcW, srcH, maxW int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return 0, 0
	}
	if srcW <= maxW {
		return srcW, srcH
	}
	h := srcH * maxW / srcW
	if h < 1 {
		h = 1
	}
	return maxW, h
}
