package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/auth"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/observability"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/room"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

func setupTestWSServer(t *testing.T) (*WSServer, *store.Store, *auth.JWTManager, *room.RoomManager, *httptest.Server, func()) {
	t.Helper()
	st := store.NewMemory()
	logger := zap.NewNop()
	jwtMgr := auth.NewJWTManager("ws-test-secret", time.Hour)
	metrics := observability.NewMetrics(prometheus.NewRegistry())
	roomMgr := room.NewRoomManager(context.Background(), room.RoomDeps{
		Store:   st,
		Logger:  logger,
		Metrics: metrics,
	})
	wsSrv := NewWSServer(jwtMgr, st, roomMgr, logger, metrics)
	ts := httptest.NewServer(wsSrv)
	cleanup := func() {
		ts.Close()
		roomMgr.Close()
	}
	return wsSrv, st, jwtMgr, roomMgr, ts, cleanup
}

func dialTestWS(t *testing.T, ts *httptest.Server, token string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "?token=" + token
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws failed: %v", err)
	}
	return conn
}

func writeWSJSON(t *testing.T, conn *websocket.Conn, msg WSMessage) {
	t.Helper()
	if err := conn.WriteJSON(msg); err != nil {
		t.Fatalf("write ws json failed: %v", err)
	}
}

func readWSMsg(t *testing.T, conn *websocket.Conn, timeout time.Duration) WSMessage {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	var msg WSMessage
	if err := conn.ReadJSON(&msg); err != nil {
		t.Fatalf("read ws json failed: %v", err)
	}
	return msg
}

// TestWS_SlowCommandDoesNotBlockPingPong verifies WS-04: while workPump is blocked for >2s on
// a slow LLM/RoomActor dispatch, client pings receive immediate pongs (<300ms) and connection stays alive.
func TestWS_SlowCommandDoesNotBlockPingPong(t *testing.T) {
	wsSrv, st, jwtMgr, _, ts, cleanup := setupTestWSServer(t)
	defer cleanup()

	ctx := context.Background()
	roomID := "room-slow-cmd"
	userID := "user-1"
	_ = st.CreateRoom(ctx, store.Room{ID: roomID, CreatedBy: userID, DMUserID: userID, Status: "lobby", CreatedAt: time.Now().UTC()})
	_ = st.AddRoomMember(ctx, store.RoomMember{RoomID: roomID, UserID: userID, Role: "player", Joined: time.Now().UTC()})

	cmdStarted := make(chan struct{})
	releaseCmd := make(chan struct{})
	wsSrv.dispatchHook = func(ra *room.RoomActor, cmd types.CommandEnvelope) room.CommandResponse {
		if cmd.Type == "set_name" {
			close(cmdStarted)
			select {
			case <-releaseCmd:
			case <-time.After(3 * time.Second):
			}
		}
		return ra.Dispatch(cmd)
	}

	tok, _ := jwtMgr.Generate(userID)
	conn := dialTestWS(t, ts, tok)
	defer conn.Close()

	// Subscribe and wait for subscribed ack
	writeWSJSON(t, conn, WSMessage{
		Type:      "subscribe",
		RequestID: "sub-1",
		Payload:   mustMarshal(SubscribePayload{RoomID: roomID, LastSeq: 0}),
	})
	for {
		m := readWSMsg(t, conn, 2*time.Second)
		if m.Type == "subscribed" {
			break
		}
	}

	// Join first so set_name is valid
	writeWSJSON(t, conn, WSMessage{
		Type:      "command",
		RequestID: "join-1",
		Payload:   mustMarshal(CommandPayload{CommandID: "c-join", RoomID: roomID, Type: "join", Data: json.RawMessage(`{"name":"Tester"}`)}),
	})
	for {
		m := readWSMsg(t, conn, 2*time.Second)
		if m.Type == "command_result" && m.RequestID == "join-1" {
			break
		}
	}

	// Fire slow command that blocks workPump
	writeWSJSON(t, conn, WSMessage{
		Type:      "command",
		RequestID: "slow-1",
		Payload:   mustMarshal(CommandPayload{CommandID: "c-slow", RoomID: roomID, Type: "set_name", Data: json.RawMessage(`{"name":"SlowKing"}`)}),
	})
	select {
	case <-cmdStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for slow command to start")
	}

	// While slow command is blocked inside workPump, send 3 pings and require each pong in <300ms!
	for i := 1; i <= 3; i++ {
		start := time.Now()
		reqID := fmt.Sprintf("ping-%d", i)
		writeWSJSON(t, conn, WSMessage{
			Type:      "ping",
			RequestID: reqID,
			Payload:   json.RawMessage(fmt.Sprintf(`{"timestamp":%d}`, start.UnixMilli())),
		})
		for {
			m := readWSMsg(t, conn, 500*time.Millisecond)
			if m.Type == "pong" && m.RequestID == reqID {
				elapsed := time.Since(start)
				if elapsed > 300*time.Millisecond {
					t.Fatalf("pong %d took too long while slow command ran: %v", i, elapsed)
				}
				break
			}
		}
	}

	// Release slow command and confirm command_result arrives cleanly on the same connection
	close(releaseCmd)
	gotSlowResult := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		m := readWSMsg(t, conn, 2*time.Second)
		if m.Type == "command_result" && m.RequestID == "slow-1" {
			gotSlowResult = true
			break
		}
	}
	if !gotSlowResult {
		t.Fatal("expected command_result for slow command after releasing")
	}
}

// TestWS_SubscribeLargeHistoryAndSlowClientNoDeadlock verifies WS-03:
// 260+ historical events paginate cleanly on subscribe, and mid-replay disconnect causes zero deadlock/leak.
func TestWS_SubscribeLargeHistoryAndSlowClientNoDeadlock(t *testing.T) {
	_, st, jwtMgr, _, ts, cleanup := setupTestWSServer(t)
	defer cleanup()

	ctx := context.Background()
	roomID := "room-large-hist"
	userID := "user-hist"
	_ = st.CreateRoom(ctx, store.Room{ID: roomID, CreatedBy: userID, DMUserID: userID, Status: "lobby", CreatedAt: time.Now().UTC()})
	_ = st.AddRoomMember(ctx, store.RoomMember{RoomID: roomID, UserID: userID, Role: "player", Joined: time.Now().UTC()})

	// Seed 260 persisted events (> 200 single batch and > 128 legacy buffer)
	evs := make([]store.StoredEvent, 0, 260)
	evs = append(evs, store.StoredEvent{
		RoomID:      roomID,
		Seq:         1,
		EventID:     "ev-1",
		EventType:   "player.joined",
		ActorUserID: userID,
		PayloadJSON: `{"name":"HistUser","role":"player","seat_number":"1"}`,
		ServerTime:  time.Now().UTC(),
	})
	for seq := 2; seq <= 260; seq++ {
		evs = append(evs, store.StoredEvent{
			RoomID:      roomID,
			Seq:         int64(seq),
			EventID:     fmt.Sprintf("ev-%d", seq),
			EventType:   "public.chat",
			ActorUserID: userID,
			PayloadJSON: fmt.Sprintf(`{"message":"msg-%d","sender_name":"HistUser","sender_seat":"1"}`, seq),
			ServerTime:  time.Now().UTC(),
		})
	}
	if err := st.AppendEvents(ctx, roomID, evs, nil, nil); err != nil {
		t.Fatalf("seed 260 events failed: %v", err)
	}

	tok, _ := jwtMgr.Generate(userID)

	// Sub-test 1: Normal client receives ALL 260 events + subscribed ack (no truncation at 200!)
	conn := dialTestWS(t, ts, tok)
	writeWSJSON(t, conn, WSMessage{
		Type:      "subscribe",
		RequestID: "sub-all",
		Payload:   mustMarshal(SubscribePayload{RoomID: roomID, LastSeq: 0}),
	})
	evCount := 0
	gotSubscribed := false
	for !gotSubscribed {
		m := readWSMsg(t, conn, 3*time.Second)
		if m.Type == "event" {
			evCount++
		} else if m.Type == "subscribed" {
			gotSubscribed = true
		}
	}
	if evCount != 260 {
		t.Fatalf("expected all 260 historical events replayed across paginated batches, got %d", evCount)
	}
	_ = conn.Close()

	// Sub-test 2: Client subscribes and immediately hard-closes TCP without reading -> server must exit cleanly without deadlock!
	abrupt := dialTestWS(t, ts, tok)
	writeWSJSON(t, abrupt, WSMessage{
		Type:      "subscribe",
		RequestID: "sub-abrupt",
		Payload:   mustMarshal(SubscribePayload{RoomID: roomID, LastSeq: 0}),
	})
	_ = abrupt.Close()
	// Verify server stays responsive immediately afterwards
	healthy := dialTestWS(t, ts, tok)
	defer healthy.Close()
	writeWSJSON(t, healthy, WSMessage{Type: "ping", RequestID: "after-abrupt", Payload: json.RawMessage(`{"timestamp":1}`)})
	m := readWSMsg(t, healthy, 2*time.Second)
	if m.Type != "pong" || m.RequestID != "after-abrupt" {
		t.Fatalf("expected healthy pong after abrupt client close, got %+v", m)
	}
}

// TestWS_ConcurrentBroadcastAndCloseRaceFree verifies WS-03 under -race:
// concurrent room broadcasts and sudden client disconnects produce zero panics and zero data races.
func TestWS_ConcurrentBroadcastAndCloseRaceFree(t *testing.T) {
	_, st, jwtMgr, roomMgr, ts, cleanup := setupTestWSServer(t)
	defer cleanup()

	ctx := context.Background()
	roomID := "room-race"
	const numClients = 8
	_ = st.CreateRoom(ctx, store.Room{ID: roomID, CreatedBy: "u1", DMUserID: "u1", Status: "lobby", CreatedAt: time.Now().UTC()})

	conns := make([]*websocket.Conn, numClients)
	for i := 0; i < numClients; i++ {
		uid := fmt.Sprintf("u%d", i+1)
		_ = st.AddRoomMember(ctx, store.RoomMember{RoomID: roomID, UserID: uid, Role: "player", Joined: time.Now().UTC()})
		tok, _ := jwtMgr.Generate(uid)
		c := dialTestWS(t, ts, tok)
		writeWSJSON(t, c, WSMessage{
			Type:      "subscribe",
			RequestID: fmt.Sprintf("sub-%d", i),
			Payload:   mustMarshal(SubscribePayload{RoomID: roomID, LastSeq: 0}),
		})
		for {
			m := readWSMsg(t, c, 2*time.Second)
			if m.Type == "subscribed" {
				break
			}
		}
		conns[i] = c
	}

	ra, err := roomMgr.GetOrCreate(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	// Seat u1 so public_chat dispatches succeed
	_ = ra.Dispatch(types.CommandEnvelope{
		CommandID:   "join-u1",
		RoomID:      roomID,
		Type:        "join",
		ActorUserID: "u1",
		Payload:     json.RawMessage(`{"name":"U1"}`),
	})

	var wg sync.WaitGroup
	// Blast 60 room broadcasts concurrently while closing half the connections mid-flight!
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 60; i++ {
			_ = ra.Dispatch(types.CommandEnvelope{
				CommandID:   fmt.Sprintf("chat-%d", i),
				RoomID:      roomID,
				Type:        "public_chat",
				ActorUserID: "u1",
				Payload:     json.RawMessage(fmt.Sprintf(`{"message":"broadcast-%d"}`, i)),
			})
		}
	}()

	for i := 0; i < numClients; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			if idx%2 == 0 {
				time.Sleep(time.Duration(idx*3) * time.Millisecond)
				_ = conns[idx].Close()
				return
			}
			// Odd clients keep reading briefly then close cleanly
			_ = conns[idx].SetReadDeadline(time.Now().Add(150 * time.Millisecond))
			for {
				var msg WSMessage
				if err := conns[idx].ReadJSON(&msg); err != nil {
					break
				}
			}
			_ = conns[idx].Close()
		}()
	}

	wg.Wait()
}

// TestWS_RematchReplaySkipsOldGameEndedAndRoomSwitchUpdatesOnlineCount verifies:
// 1. Rejoining a room after a finished match + room.reset (LastSeq=0) never replays Match #1's game.ended/phase/chat.
// 2. Switching WS subscription from Room A to Room B immediately decrements Room A's OnlineCount to 0.
func TestWS_RematchReplaySkipsOldGameEndedAndRoomSwitchUpdatesOnlineCount(t *testing.T) {
	_, st, jwtMgr, roomMgr, ts, cleanup := setupTestWSServer(t)
	defer cleanup()

	ctx := context.Background()
	roomA := "room-rematch-a"
	roomB := "room-rematch-b"
	userID := "u-host"
	now := time.Now().UTC()
	_ = st.CreateRoom(ctx, store.Room{ID: roomA, CreatedBy: userID, DMUserID: userID, Status: "lobby", CreatedAt: now})
	_ = st.CreateRoom(ctx, store.Room{ID: roomB, CreatedBy: userID, DMUserID: userID, Status: "lobby", CreatedAt: now})
	_ = st.AddRoomMember(ctx, store.RoomMember{RoomID: roomA, UserID: userID, Role: "player", Joined: now})
	_ = st.AddRoomMember(ctx, store.RoomMember{RoomID: roomB, UserID: userID, Role: "player", Joined: now})

	evs := []store.StoredEvent{
		{RoomID: roomA, Seq: 1, EventID: "e1", EventType: "player.joined", ActorUserID: userID, PayloadJSON: `{"name":"lsh","role":"player","seat_number":"1"}`, ServerTime: now},
		{RoomID: roomA, Seq: 2, EventID: "e2", EventType: "game.started", ActorUserID: userID, PayloadJSON: `{}`, ServerTime: now},
		{RoomID: roomA, Seq: 3, EventID: "e3", EventType: "phase.day", ActorUserID: "sys", PayloadJSON: `{"night_deaths":"[]"}`, ServerTime: now},
		{RoomID: roomA, Seq: 4, EventID: "e4", EventType: "public.chat", ActorUserID: userID, PayloadJSON: `{"message":"match1-chat","sender_seat":"1"}`, ServerTime: now},
		{RoomID: roomA, Seq: 5, EventID: "e5", EventType: "game.ended", ActorUserID: "sys", PayloadJSON: `{"winner":"good","reason":"恶魔死亡"}`, ServerTime: now},
		{RoomID: roomA, Seq: 6, EventID: "e6", EventType: "room.reset", ActorUserID: userID, PayloadJSON: `{"reset_by":"u-host"}`, ServerTime: now},
		{RoomID: roomA, Seq: 7, EventID: "e7", EventType: "room.settings.changed", ActorUserID: userID, PayloadJSON: `{"edition":"tb"}`, ServerTime: now},
	}
	if err := st.AppendEvents(ctx, roomA, evs, nil, nil); err != nil {
		t.Fatalf("append events: %v", err)
	}

	tok, _ := jwtMgr.Generate(userID)
	conn := dialTestWS(t, ts, tok)
	defer conn.Close()

	writeWSJSON(t, conn, WSMessage{
		Type:      "subscribe",
		RequestID: "sub-a",
		Payload:   mustMarshal(SubscribePayload{RoomID: roomA, LastSeq: 0}),
	})

	var replayedTypes []string
	for {
		m := readWSMsg(t, conn, 3*time.Second)
		if m.Type == "event" {
			var pe types.ProjectedEvent
			_ = json.Unmarshal(m.Payload, &pe)
			replayedTypes = append(replayedTypes, pe.EventType)
			if pe.EventType == "game.ended" || pe.EventType == "phase.day" || pe.EventType == "public.chat" || pe.EventType == "room.reset" {
				t.Fatalf("stale pre-reset match event leaked during replay: %s (all=%v)", pe.EventType, replayedTypes)
			}
		} else if m.Type == "subscribed" {
			break
		}
	}
	if roomMgr.OnlineCount(roomA) != 1 {
		t.Fatalf("expected roomA OnlineCount=1, got %d", roomMgr.OnlineCount(roomA))
	}

	// Switch same WS session to roomB -> roomA OnlineCount must drop immediately to 0!
	writeWSJSON(t, conn, WSMessage{
		Type:      "subscribe",
		RequestID: "sub-b",
		Payload:   mustMarshal(SubscribePayload{RoomID: roomB, LastSeq: 0}),
	})
	for {
		m := readWSMsg(t, conn, 3*time.Second)
		if m.Type == "subscribed" && m.RequestID == "sub-b" {
			break
		}
	}
	if got := roomMgr.OnlineCount(roomA); got != 0 {
		t.Fatalf("expected roomA OnlineCount=0 after switching to roomB, got %d", got)
	}
	if got := roomMgr.OnlineCount(roomB); got != 1 {
		t.Fatalf("expected roomB OnlineCount=1, got %d", got)
	}
}

func TestWSDisconnectAfterDestroyRoomDoesNotSpawnZombieActor(t *testing.T) {
	_, st, jwtMgr, roomMgr, ts, cleanup := setupTestWSServer(t)
	defer cleanup()

	ctx := context.Background()
	roomID := "room-no-zombie"
	_ = st.CreateRoom(ctx, store.Room{ID: roomID, CreatedBy: "u1", CreatedAt: time.Now()})
	_ = st.AddRoomMember(ctx, store.RoomMember{RoomID: roomID, UserID: "u1", Role: "player", Joined: time.Now()})

	tok, err := jwtMgr.Generate("u1")
	if err != nil {
		t.Fatal(err)
	}
	conn := dialTestWS(t, ts, tok)
	writeWSJSON(t, conn, WSMessage{
		Type:      "subscribe",
		RequestID: "sub-z",
		Payload:   mustMarshal(SubscribePayload{RoomID: roomID, LastSeq: 0}),
	})
	_ = readWSMsg(t, conn, 2*time.Second)

	if roomMgr.Get(roomID) == nil {
		t.Fatal("expected RoomActor to be loaded after WS subscribe")
	}

	// Destroy room while WS client is still open, then close WS client
	roomMgr.DestroyRoom(roomID, "destroyed")
	_ = conn.Close()

	// Wait briefly for readPump defer cleanup to finish
	time.Sleep(120 * time.Millisecond)

	if zombie := roomMgr.Get(roomID); zombie != nil {
		t.Fatalf("goroutine leak: WS disconnect recreated a zombie RoomActor for already-destroyed room %s", roomID)
	}
}

// TestWSDisconnectDuringSubscribeLeavesNoGhostOnlineCount verifies WS-R5:
// rapidly closing WS connections right after sending subscribe must never leave ghost subscribers in RoomActor.
func TestWSDisconnectDuringSubscribeLeavesNoGhostOnlineCount(t *testing.T) {
	_, st, jwtMgr, roomMgr, ts, cleanup := setupTestWSServer(t)
	defer cleanup()

	ctx := context.Background()
	roomID := "room-ws-r5-ghost"
	_ = st.CreateRoom(ctx, store.Room{ID: roomID, CreatedBy: "u1", DMUserID: "u1", Status: "lobby", CreatedAt: time.Now().UTC()})
	_ = st.AddRoomMember(ctx, store.RoomMember{RoomID: roomID, UserID: "u1", Role: "player", Joined: time.Now().UTC()})

	tok, err := jwtMgr.Generate("u1")
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 20; i++ {
		conn := dialTestWS(t, ts, tok)
		writeWSJSON(t, conn, WSMessage{
			Type:      "subscribe",
			RequestID: fmt.Sprintf("sub-race-%d", i),
			Payload:   mustMarshal(SubscribePayload{RoomID: roomID, LastSeq: 0}),
		})
		// Immediately close without waiting for subscribed ack to exercise readPump vs workPump close race.
		_ = conn.Close()
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if roomMgr.OnlineCount(roomID) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected OnlineCount=0 after rapid subscribe+close cycles, got ghost count %d", roomMgr.OnlineCount(roomID))
}

func TestWSCheckOriginAllowsForwardedHostAndRejectsCrossOrigin(t *testing.T) {
	ws := NewWSServer(nil, nil, nil, zap.NewNop(), observability.NewMetrics(prometheus.NewRegistry()))
	cases := []struct {
		name          string
		host          string
		origin        string
		forwardedHost string
		want          bool
	}{
		{
			name:   "direct matching host",
			host:   "nas.example.com:8443",
			origin: "https://nas.example.com:8443",
			want:   true,
		},
		{
			name:          "matching forwarded host with port",
			host:          "127.0.0.1:18080",
			origin:        "https://nas.example.com:8443",
			forwardedHost: "nas.example.com:8443",
			want:          true,
		},
		{
			name:          "matching forwarded host without port",
			host:          "127.0.0.1:18080",
			origin:        "https://nas.example.com:8443",
			forwardedHost: "nas.example.com",
			want:          true,
		},
		{
			name:          "matching first entry of forwarded host chain",
			host:          "127.0.0.1:18080",
			origin:        "https://nas.example.com:8443",
			forwardedHost: "nas.example.com:8443, internal.proxy:8080",
			want:          true,
		},
		{
			name:          "reject mismatched origin",
			host:          "127.0.0.1:18080",
			origin:        "https://evil.example.com",
			forwardedHost: "nas.example.com:8443",
			want:          false,
		},
		{
			name:   "allow empty origin for non-browser clients",
			host:   "127.0.0.1:18080",
			origin: "",
			want:   true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/ws", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.forwardedHost != "" {
				req.Header.Set("X-Forwarded-Host", tc.forwardedHost)
			}
			if got := ws.checkOrigin(req); got != tc.want {
				t.Fatalf("checkOrigin() = %v, want %v", got, tc.want)
			}
		})
	}
}
