package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

const httpBenchKeySpace = 1000

func newBenchRouter(b *testing.B) *gin.Engine {
	b.Helper()
	prevMode := gin.Mode()
	prevWriter := gin.DefaultWriter
	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard
	b.Cleanup(func() {
		gin.SetMode(prevMode)
		gin.DefaultWriter = prevWriter
	})
	return setupRouter()
}

func seedHTTPBenchKeys(b *testing.B) {
	b.Helper()
	for i := 1; i <= httpBenchKeySpace; i++ {
		SetGlobal("ZBENCHHTTP", benchPayload, 1, i)
	}
}

func cleanupHTTPBench() {
	KillGlobal("ZBENCHHTTP")
}

func reportReqPerSec(b *testing.B, totalReqs int) {
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(totalReqs)/secs, "req/s")
	}
}

func BenchmarkHTTP_Health(b *testing.B) {
	r := newBenchRouter(b)
	req, _ := http.NewRequest(http.MethodGet, "/api/health", nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status=%d", w.Code)
		}
	}
	b.StopTimer()
	reportReqPerSec(b, b.N)
}

func BenchmarkHTTP_GlobalGet(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	r := newBenchRouter(b)
	seedHTTPBenchKeys(b)
	defer cleanupHTTPBench()

	reqs := make([]*http.Request, httpBenchKeySpace)
	for i := 0; i < httpBenchKeySpace; i++ {
		reqs[i], _ = http.NewRequest(http.MethodGet, fmt.Sprintf("/api/global/ZBENCHHTTP?subs=1,%d", i+1), nil)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, reqs[i%httpBenchKeySpace])
		if w.Code != http.StatusOK {
			b.Fatalf("status=%d", w.Code)
		}
	}
	b.StopTimer()
	reportReqPerSec(b, b.N)
}

func BenchmarkHTTP_GlobalSet(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	r := newBenchRouter(b)
	seedHTTPBenchKeys(b)
	defer cleanupHTTPBench()

	bodies := make([][]byte, httpBenchKeySpace)
	for i := 0; i < httpBenchKeySpace; i++ {
		bodies[i] = []byte(fmt.Sprintf(`{"subscripts":["1","%d"],"value":"%s"}`, i+1, benchPayload))
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req, _ := http.NewRequest(http.MethodPost, "/api/global/ZBENCHHTTP", bytes.NewReader(bodies[i%httpBenchKeySpace]))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status=%d", w.Code)
		}
	}
	b.StopTimer()
	reportReqPerSec(b, b.N)
}

func BenchmarkHTTP_GlobalMixRW(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	r := newBenchRouter(b)
	seedHTTPBenchKeys(b)
	defer cleanupHTTPBench()

	getReqs := make([]*http.Request, httpBenchKeySpace)
	postBodies := make([][]byte, httpBenchKeySpace)
	for i := 0; i < httpBenchKeySpace; i++ {
		getReqs[i], _ = http.NewRequest(http.MethodGet, fmt.Sprintf("/api/global/ZBENCHHTTP?subs=1,%d", i+1), nil)
		postBodies[i] = []byte(fmt.Sprintf(`{"subscripts":["1","%d"],"value":"%s"}`, i+1, benchPayload))
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		idx := i % httpBenchKeySpace
		postReq, _ := http.NewRequest(http.MethodPost, "/api/global/ZBENCHHTTP", bytes.NewReader(postBodies[idx]))
		postReq.Header.Set("Content-Type", "application/json")
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, postReq)

		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, getReqs[idx])
		if w1.Code != http.StatusOK || w2.Code != http.StatusOK {
			b.Fatalf("status=%d/%d", w1.Code, w2.Code)
		}
	}
	b.StopTimer()
	reportReqPerSec(b, b.N*2)
}

func BenchmarkHTTP_GlobalMixRW_Parallel(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	r := newBenchRouter(b)
	seedHTTPBenchKeys(b)
	defer cleanupHTTPBench()

	postBodies := make([][]byte, httpBenchKeySpace)
	getURLs := make([]string, httpBenchKeySpace)
	for i := 0; i < httpBenchKeySpace; i++ {
		getURLs[i] = fmt.Sprintf("/api/global/ZBENCHHTTP?subs=1,%d", i+1)
		postBodies[i] = []byte(fmt.Sprintf(`{"subscripts":["1","%d"],"value":"%s"}`, i+1, benchPayload))
	}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		idx := 0
		for pb.Next() {
			k := idx % httpBenchKeySpace
			idx++
			postReq, _ := http.NewRequest(http.MethodPost, "/api/global/ZBENCHHTTP", bytes.NewReader(postBodies[k]))
			postReq.Header.Set("Content-Type", "application/json")
			w1 := httptest.NewRecorder()
			r.ServeHTTP(w1, postReq)

			getReq, _ := http.NewRequest(http.MethodGet, getURLs[k], nil)
			w2 := httptest.NewRecorder()
			r.ServeHTTP(w2, getReq)
		}
	})
	b.StopTimer()
	reportReqPerSec(b, b.N*2)
}

func BenchmarkHTTP_Cats(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	r := newBenchRouter(b)
	_, _ = CallM("CatsSeed")
	req, _ := http.NewRequest(http.MethodGet, "/api/cats", nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status=%d", w.Code)
		}
	}
	b.StopTimer()
	reportReqPerSec(b, b.N)
}

func BenchmarkHTTP_Execute(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	r := newBenchRouter(b)
	body := []byte(`{"mCode":"W 42"}`)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req, _ := http.NewRequest(http.MethodPost, "/api/execute", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status=%d", w.Code)
		}
	}
	b.StopTimer()
	reportReqPerSec(b, b.N)
}

func BenchmarkHTTP_VMStatus(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	r := newBenchRouter(b)
	req, _ := http.NewRequest(http.MethodGet, "/api/vm/status", nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status=%d", w.Code)
		}
	}
	b.StopTimer()
	reportReqPerSec(b, b.N)
}

func BenchmarkHTTP_TCP_GlobalGet(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	r := newBenchRouter(b)
	seedHTTPBenchKeys(b)
	defer cleanupHTTPBench()

	srv := httptest.NewServer(r)
	defer srv.Close()

	client := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 64,
			IdleConnTimeout:     30 * time.Second,
		},
	}
	urls := make([]string, httpBenchKeySpace)
	for i := 0; i < httpBenchKeySpace; i++ {
		urls[i] = fmt.Sprintf("%s/api/global/ZBENCHHTTP?subs=1,%d", srv.URL, i+1)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp, err := client.Get(urls[i%httpBenchKeySpace])
		if err != nil {
			b.Fatalf("GET failed: %v", err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			b.Fatalf("status=%d", resp.StatusCode)
		}
	}
	b.StopTimer()
	reportReqPerSec(b, b.N)
}

func BenchmarkHTTP_TCP_GlobalGet_Parallel(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	r := newBenchRouter(b)
	seedHTTPBenchKeys(b)
	defer cleanupHTTPBench()

	srv := httptest.NewServer(r)
	defer srv.Close()

	client := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        128,
			MaxIdleConnsPerHost: 128,
			IdleConnTimeout:     30 * time.Second,
		},
	}
	urls := make([]string, httpBenchKeySpace)
	for i := 0; i < httpBenchKeySpace; i++ {
		urls[i] = fmt.Sprintf("%s/api/global/ZBENCHHTTP?subs=1,%d", srv.URL, i+1)
	}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		idx := 0
		for pb.Next() {
			resp, err := client.Get(urls[idx%httpBenchKeySpace])
			idx++
			if err != nil {
				b.Errorf("GET failed: %v", err)
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	})
	b.StopTimer()
	reportReqPerSec(b, b.N)
}
