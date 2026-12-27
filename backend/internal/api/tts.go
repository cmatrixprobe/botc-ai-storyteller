// tts.go — 服务端中文语音播报 MP3 代理与内存缓存（解决 Mac Chrome 谷歌语音被墙、iOS/Safari/微信 speechSynthesis 静音与 WebRTC 冲突）
//
// [IN]  GET /v1/tts?text=...&spd=5（受 passcode / JWT 保护）
// [OUT] audio/mpeg 字节流（带单飞去重 + 有界 LRU 内存缓存）
package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"
)

const (
	ttsMaxRunes       = 200
	ttsMaxCacheItems  = 128
	ttsTrimCacheItems = 96
	ttsMaxAudioBytes  = 512 * 1024
	ttsFetchTimeout   = 6 * time.Second
	defaultTTSBaseURL = "https://fanyi.baidu.com/gettts"
)

type ttsCacheEntry struct {
	done      chan struct{}
	data      []byte
	err       error
	lastUsed  time.Time
}

type ttsStore struct {
	mu      sync.Mutex
	items   map[string]*ttsCacheEntry
	baseURL string
	client  *http.Client
}

func newTTSStore() *ttsStore {
	return &ttsStore{
		items:   make(map[string]*ttsCacheEntry),
		baseURL: defaultTTSBaseURL,
		client:  &http.Client{Timeout: ttsFetchTimeout},
	}
}

func isValidMP3Payload(data []byte) bool {
	if len(data) < 64 {
		return false
	}
	// ID3v2 tag header ("ID3") or MPEG audio frame sync (11 set bits: 0xFF 0xE0..0xFF)
	if data[0] == 'I' && data[1] == 'D' && data[2] == '3' {
		return true
	}
	return data[0] == 0xFF && (data[1]&0xE0) == 0xE0
}

func (ts *ttsStore) getOrFetch(ctx context.Context, text string, spd int) ([]byte, bool, error) {
	key := fmt.Sprintf("%d|%s", spd, text)
	now := time.Now()

	ts.mu.Lock()
	if existing, ok := ts.items[key]; ok {
		select {
		case <-existing.done:
			if existing.err == nil && len(existing.data) > 0 {
				existing.lastUsed = now
				data := existing.data
				ts.mu.Unlock()
				return data, true, nil
			}
			delete(ts.items, key)
		default:
			ts.mu.Unlock()
			select {
			case <-existing.done:
				return existing.data, true, existing.err
			case <-ctx.Done():
				return nil, false, ctx.Err()
			}
		}
	}

	entry := &ttsCacheEntry{
		done:     make(chan struct{}),
		lastUsed: now,
	}
	ts.items[key] = entry
	ts.trimLocked()
	baseURL := ts.baseURL
	client := ts.client
	ts.mu.Unlock()

	fetchCtx, cancel := context.WithTimeout(ctx, ttsFetchTimeout)
	defer cancel()

	q := url.Values{}
	q.Set("lan", "zh")
	q.Set("text", text)
	q.Set("spd", strconv.Itoa(spd))
	q.Set("source", "web")
	reqURL := baseURL + "?" + q.Encode()

	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, reqURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36")
		req.Header.Set("Referer", "https://fanyi.baidu.com/")
	}

	var data []byte
	if err == nil {
		var resp *http.Response
		resp, err = client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				err = fmt.Errorf("upstream tts status %d", resp.StatusCode)
			} else {
				data, err = io.ReadAll(io.LimitReader(resp.Body, ttsMaxAudioBytes))
				if err == nil && !isValidMP3Payload(data) {
					err = fmt.Errorf("upstream tts returned non-mp3 payload (%d bytes)", len(data))
					data = nil
				}
			}
		}
	}

	ts.mu.Lock()
	entry.data = data
	entry.err = err
	if err != nil || len(data) == 0 {
		if ts.items[key] == entry {
			delete(ts.items, key)
		}
	}
	close(entry.done)
	ts.mu.Unlock()

	return data, false, err
}

func (ts *ttsStore) trimLocked() {
	if len(ts.items) <= ttsMaxCacheItems {
		return
	}
	// Evict least-recently-used completed entries down to ttsTrimCacheItems
	for len(ts.items) > ttsTrimCacheItems {
		var oldestKey string
		var oldestTime time.Time
		for k, e := range ts.items {
			select {
			case <-e.done:
				if oldestKey == "" || e.lastUsed.Before(oldestTime) {
					oldestKey = k
					oldestTime = e.lastUsed
				}
			default:
			}
		}
		if oldestKey == "" {
			break
		}
		delete(ts.items, oldestKey)
	}
}

func (s *Server) serveTTS(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeStatsRequest(r) {
		http.Error(w, "访问口令错误或未填写", http.StatusForbidden)
		return
	}
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" {
		http.Error(w, "text required", http.StatusBadRequest)
		return
	}
	if utf8.RuneCountInString(text) > ttsMaxRunes {
		runes := []rune(text)
		text = string(runes[:ttsMaxRunes])
	}
	spd := 5
	if rawSpd := strings.TrimSpace(r.URL.Query().Get("spd")); rawSpd != "" {
		if v, err := strconv.Atoi(rawSpd); err == nil {
			if v < 3 {
				v = 3
			} else if v > 7 {
				v = 7
			}
			spd = v
		}
	}

	if s.ttsCache == nil {
		s.ttsCache = newTTSStore()
	}
	data, hit, err := s.ttsCache.getOrFetch(r.Context(), text, spd)
	if err != nil {
		if s.logger != nil {
			s.logger.Warn("tts upstream failed", zap.Error(err))
		}
		http.Error(w, "tts unavailable", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if hit {
		w.Header().Set("X-TTS-Cache", "hit")
	} else {
		w.Header().Set("X-TTS-Cache", "miss")
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
