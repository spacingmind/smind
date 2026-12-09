package hostwatch

import "context"

// StubReader is the non-Darwin (e.g. Linux) fallback Reader. Every method
// reports unavailable ("unknown") and never returns an error.
type StubReader struct{}

func (StubReader) ReadLoadAvg(context.Context) (LoadAvg, bool, error) {
	return LoadAvg{}, false, nil
}

func (StubReader) ReadLogicalCPU(context.Context) (int, error) {
	return 0, nil
}

func (StubReader) ReadDiskCounters(context.Context) ([]DiskCounter, bool, error) {
	return nil, false, nil
}

func (StubReader) ReadVolumeStat(context.Context, string) (VolumeStat, bool, error) {
	return VolumeStat{}, false, nil
}

// NewStubSource returns a Source backed by StubReader that always produces a
// Sample with StatusUnknown and nil error.
func NewStubSource(roots []RootSpec, opts ...Option) Source {
	return NewSampler(StubReader{}, roots, opts...)
}
