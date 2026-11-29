//go:build !windows

package sys

type GPUMonitor struct{}

func NewGPUMonitor() (*GPUMonitor, error) { return &GPUMonitor{}, nil }
func (m *GPUMonitor) Close()              {}
func (m *GPUMonitor) Sample() GPUStats    { return GPUStats{Available: false} }
