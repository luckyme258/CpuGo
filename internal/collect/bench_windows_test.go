package collect

import "testing"

// BenchmarkSample 量一次完整采样的耗时与分配。
//
// 关注 allocs/op：进程快照的缓冲、PID→CPU 时间的两张表都应该跨帧复用，
// 每次刷新只应剩下结果行（184 × Row）这一份必然的分配。
func BenchmarkSample(b *testing.B) {
	s := NewSampler()
	if _, err := s.Sample(); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.Sample(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSnapshotInto 只量进程快照本身，不含 PDH 与内存状态。
func BenchmarkSnapshotInto(b *testing.B) {
	var buf []byte
	var dst []Process
	var err error
	// 注意要把返回的 buf / dst 存回去，否则每次都在裸分配，
	// 量出来的就不是"复用后的成本"了。
	if dst, buf, err = SnapshotInto(buf, dst); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dst, buf, err = SnapshotInto(buf, dst)
		if err != nil {
			b.Fatal(err)
		}
	}
}