//go:build !windows

package activity

import "time"

type unsupportedSampler struct{}

func NewSampler(uint32) Sampler {
	return unsupportedSampler{}
}

func (unsupportedSampler) Sample(time.Time) (Sample, error) { return Sample{}, ErrUnsupported }

func (unsupportedSampler) Foreground() (Window, error) { return Window{}, ErrUnsupported }

func (unsupportedSampler) Thumb(Window) ([]byte, error) { return nil, ErrUnsupported }

func (unsupportedSampler) Shot(Window, int) ([]byte, error) { return nil, ErrUnsupported }
