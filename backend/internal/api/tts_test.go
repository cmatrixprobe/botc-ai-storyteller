package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestServeTTSCachingSingleflightAndValidation(t *testing.T) {
	fakeMP3 := append([]byte{0xFF, 0xF3, 0x88, 0xC4}, bytes.Repeat([]byte{0x11}, 128)...)
	var upstreamCalls atomic.Int32
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("text") == "bad_html" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>error page</html>"))
			return
		}
		if upstreamCalls.Add(1) == 1 {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-gate
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(fakeMP3)
	}))
	defer upstream.Close()

	s := &Server{
		ttsCache: &ttsStore{
			items:   make(map[string]*ttsCacheEntry),
			baseURL: upstream.URL,
			client:  upstream.Client(),
		},
	}

	// 1. Missing text -> 400
	recBad := httptest.NewRecorder()
	s.serveTTS(recBad, httptest.NewRequest(http.MethodGet, "/v1/tts", nil))
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty text, got %d", recBad.Code)
	}

	// 2. Non-MP3 HTML response rejected (502) and NOT cached
	recHTML := httptest.NewRecorder()
	s.serveTTS(recHTML, httptest.NewRequest(http.MethodGet, "/v1/tts?text=bad_html", nil))
	if recHTML.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for non-mp3 upstream body, got %d", recHTML.Code)
	}

	// 3. 4 concurrent clients requesting identical phrase coalesce into 1 upstream fetch (singleflight)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			s.serveTTS(rec, httptest.NewRequest(http.MethodGet, "/v1/tts?text=天黑请闭眼", nil))
			if rec.Code != http.StatusOK {
				t.Errorf("expected 200, got %d", rec.Code)
			}
			if !bytes.Equal(rec.Body.Bytes(), fakeMP3) {
				t.Errorf("unexpected mp3 bytes length %d", rec.Body.Len())
			}
		}()
	}
	<-entered
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := upstreamCalls.Load(); got != 1 {
		t.Fatalf("expected 4 concurrent clients to coalesce into 1 upstream TTS call, got %d", got)
	}

	// 4. Subsequent request serves directly from cache with X-TTS-Cache: hit
	recHit := httptest.NewRecorder()
	s.serveTTS(recHit, httptest.NewRequest(http.MethodGet, "/v1/tts?text=天黑请闭眼", nil))
	if recHit.Code != http.StatusOK || recHit.Header().Get("X-TTS-Cache") != "hit" {
		t.Fatalf("expected cached 200 hit, got code=%d cache=%q", recHit.Code, recHit.Header().Get("X-TTS-Cache"))
	}
	if got := upstreamCalls.Load(); got != 1 {
		t.Fatalf("expected 0 extra upstream calls on cache hit, got %d", got)
	}
}
