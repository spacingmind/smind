package hostwatch

import "context"

// SampleReading maps one host Sample onto the advisory evaluator's Reading.
// A field the sample could not measure stays unknown, so it never trips a
// threshold. Free space and disk tps report the worst value over the sampled
// volumes and disks: the smallest free GB and percent, the largest TPS. A
// volume with no free percentage (an unknown total) is skipped, because
// Reading cannot carry a known free GB next to an unknown percent.
func SampleReading(s Sample) Reading {
	var r Reading
	if s.Load1 != nil {
		r.Load1 = *s.Load1
		r.LoadKnown = true
	}
	r.LogicalCPU = s.LogicalCPU
	for _, v := range s.Volumes {
		if v.Status != StatusOK || v.FreeBytes == nil || v.FreePct == nil {
			continue
		}
		gb := float64(*v.FreeBytes) / (1 << 30)
		if !r.FreeKnown || gb < r.FreeGB {
			r.FreeGB = gb
		}
		if !r.FreeKnown || *v.FreePct < r.FreePct {
			r.FreePct = *v.FreePct
		}
		r.FreeKnown = true
	}
	for _, d := range s.Disks {
		if d.Status != StatusOK || d.TPS == nil {
			continue
		}
		if !r.DiskTpsKnown || *d.TPS > r.DiskTps {
			r.DiskTps = *d.TPS
		}
		r.DiskTpsKnown = true
	}
	return r
}

// SampleSource adapts a Source to the ReadingSource the Advisor runs on, so
// the advisory evaluator consumes the same live samples as everything else.
func SampleSource(src Source) ReadingSource {
	return sampleReadingSource{src: src}
}

type sampleReadingSource struct{ src Source }

func (s sampleReadingSource) Reading(ctx context.Context) (Reading, error) {
	sample, err := s.src.Sample(ctx)
	if err != nil {
		return Reading{}, err
	}
	return SampleReading(sample), nil
}
