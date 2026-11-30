package main

import (
	"sync/atomic"
	"testing"
)

const (
	benchKeySpace = 10000
	benchStride   = 7919
	benchPayload  = "YDB-GO-GREFS-BENCHMARK-123456789"
)

func seedGoBenchKeys(b *testing.B, wid int) {
	b.Helper()
	s := OpenSession()
	if s == nil {
		return
	}
	defer s.Close()
	part := s.Child("ZBENCHGO", wid)
	for i := 1; i <= benchKeySpace; i++ {
		s.SetStr(s.IndexInt(part, i), benchPayload)
	}
}

func cleanupGoBench(wid int) {
	KillGlobal("ZBENCHGO", wid)
}

func BenchmarkGoGREFS_Get(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedGoBenchKeys(b, 1)
	defer cleanupGoBench(1)

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = GetGlobal("ZBENCHGO", 1, IntSub(k))
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_Set(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedGoBenchKeys(b, 2)
	defer cleanupGoBench(2)

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		SetGlobal("ZBENCHGO", benchPayload, 2, IntSub(k))
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_MixRW(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedGoBenchKeys(b, 3)
	defer cleanupGoBench(3)

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sub := IntSub(k)
		SetGlobal("ZBENCHGO", benchPayload, 3, sub)
		_ = GetGlobal("ZBENCHGO", 3, sub)
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_MixRW_Parallel(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	var workerSeq atomic.Int64
	for w := 1; w <= 8; w++ {
		seedGoBenchKeys(b, 100+w)
	}
	defer func() {
		for w := 1; w <= 8; w++ {
			cleanupGoBench(100 + w)
		}
	}()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		wid := 100 + int((workerSeq.Add(1)-1)%8) + 1
		k := 1
		for pb.Next() {
			sub := IntSub(k)
			SetGlobal("ZBENCHGO", benchPayload, wid, sub)
			_ = GetGlobal("ZBENCHGO", wid, sub)
			k += benchStride
			if k > benchKeySpace {
				k -= benchKeySpace
			}
		}
	})
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_Session_MixRW(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedGoBenchKeys(b, 4)
	defer cleanupGoBench(4)

	s := OpenSession()
	defer s.Close()
	part := s.Child("ZBENCHGO", 4)
	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := s.IndexInt(part, k)
		s.SetStr(n, benchPayload)
		_ = n.Get()
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_Session_MixRW_Parallel(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	var workerSeq atomic.Int64
	for w := 1; w <= 8; w++ {
		seedGoBenchKeys(b, 100+w)
	}
	defer func() {
		for w := 1; w <= 8; w++ {
			cleanupGoBench(100 + w)
		}
	}()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		s := OpenSession()
		defer s.Close()
		wid := 100 + int((workerSeq.Add(1)-1)%8) + 1
		part := s.Child("ZBENCHGO", wid)
		k := 1
		for pb.Next() {
			n := s.IndexInt(part, k)
			s.SetStr(n, benchPayload)
			_ = n.Get()
			k += benchStride
			if k > benchKeySpace {
				k -= benchKeySpace
			}
		}
	})
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_CallIn_Batch1000(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	const pairs = 500 // 500 Sets + 500 Gets = 1000 GREFs per Call-In
	if _, err := CallM("BenchBatchRWFast", 10, 90, benchKeySpace); err != nil {
		b.Fatalf("BenchBatchRWFast warmup failed: %v", err)
	}
	defer KillGlobal("ZBENCH", 90)

	s := OpenSession()
	defer s.Close()
	fn, err := s.WrapRetInt("BenchBatchRWFast")
	if err != nil {
		b.Fatalf("WrapRetInt failed: %v", err)
	}

	callArgs := []any{pairs, 90, benchKeySpace}
	var totalGREFs int64
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		totalGREFs += int64(fn(callArgs...))
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(totalGREFs)/secs, "GREFS/s")
	}
	if totalGREFs != int64(b.N)*pairs*2 {
		b.Fatalf("GREFS verification mismatch: got %d, want %d", totalGREFs, int64(b.N)*pairs*2)
	}
}

func BenchmarkGoGREFS_CallIn_Batch1000_Parallel(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	const pairs = 500 // 1000 GREFs per Call-In
	for w := 0; w < 8; w++ {
		if _, err := CallM("BenchBatchRWFast", 10, 90+w, benchKeySpace); err != nil {
			b.Fatalf("warmup wid %d failed: %v", 90+w, err)
		}
	}
	defer func() {
		for w := 0; w < 8; w++ {
			KillGlobal("ZBENCH", 90+w)
		}
	}()

	var workerSeq atomic.Int64
	var totalGREFs atomic.Int64
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		s := OpenSession()
		defer s.Close()
		fn, err := s.WrapRetInt("BenchBatchRWFast")
		if err != nil {
			b.Errorf("WrapRetInt failed: %v", err)
			return
		}
		wid := 90 + int((workerSeq.Add(1)-1)%8)
		callArgs := []any{pairs, wid, benchKeySpace}
		var local int64
		for pb.Next() {
			local += int64(fn(callArgs...))
		}
		totalGREFs.Add(local)
	})
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(totalGREFs.Load())/secs, "GREFS/s")
	}
}
