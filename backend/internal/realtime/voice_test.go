package realtime

import (
	"encoding/json"
	"testing"
)

func TestVoiceHubJoinCabinSignalAndDisconnect(t *testing.T) {
	hub := NewVoiceHub()

	var inboxA, inboxB, inboxC []WSMessage
	collect := func(dst *[]WSMessage) func([]byte) {
		return func(b []byte) {
			var m WSMessage
			if err := json.Unmarshal(b, &m); err == nil {
				*dst = append(*dst, m)
			}
		}
	}

	hub.RegisterSession("100001", "sA", "uA", collect(&inboxA))
	hub.RegisterSession("100001", "sB", "uB", collect(&inboxB))
	hub.RegisterSession("100001", "sC", "uC", collect(&inboxC))

	// A & B join cabin-1; C stays in square
	if _, ok := hub.Join("100001", "sA", "uA", VoiceJoinPayload{Channel: "cabin-1", Name: "阿狸", SeatNumber: 1}); !ok {
		t.Fatal("A join cabin-1 failed")
	}
	if _, ok := hub.Join("100001", "sB", "uB", VoiceJoinPayload{Channel: "cabin-1", Name: "老陈", SeatNumber: 2}); !ok {
		t.Fatal("B join cabin-1 failed")
	}
	if _, ok := hub.Join("100001", "sC", "uC", VoiceJoinPayload{Channel: "square", Name: "林夕", SeatNumber: 3}); !ok {
		t.Fatal("C join square failed")
	}

	// Signal between A and B (same cabin) MUST succeed
	ok := hub.RelaySignal("100001", "uA", VoiceSignalPayload{
		ToUserID:   "uB",
		SignalType: "offer",
		SDP:        json.RawMessage(`{"type":"offer","sdp":"v=0"}`),
	})
	if !ok {
		t.Fatal("expected WebRTC offer relay inside cabin-1 to succeed")
	}

	// Signal between A (cabin-1) and C (square) MUST be blocked (channel isolation!)
	if hub.RelaySignal("100001", "uA", VoiceSignalPayload{
		ToUserID:   "uC",
		SignalType: "offer",
		SDP:        json.RawMessage(`{"type":"offer","sdp":"v=0"}`),
	}) {
		t.Fatal("expected cross-channel signal relay to be rejected")
	}

	// Verify B actually received the relayed voice_signal with FromUserID=uA
	gotSignal := false
	for _, m := range inboxB {
		if m.Type == "voice_signal" {
			var sig VoiceSignalPayload
			_ = json.Unmarshal(m.Payload, &sig)
			if sig.FromUserID == "uA" && sig.Channel == "cabin-1" && sig.SignalType == "offer" {
				gotSignal = true
			}
		}
	}
	if !gotSignal {
		t.Fatalf("expected uB to receive voice_signal from uA, inboxB=%+v", inboxB)
	}

	// Force mute all mutes everyone non-DM
	hub.SetForceMute("100001", true)
	lastMsg := inboxC[len(inboxC)-1]
	var snap VoiceStatePayload
	_ = json.Unmarshal(lastMsg.Payload, &snap)
	if !snap.ForceMuted {
		t.Fatal("expected ForceMuted=true")
	}
	for _, peer := range snap.Peers {
		if !peer.Muted {
			t.Fatalf("expected peer %s muted under force_mute", peer.UserID)
		}
	}

	// Unregistering A's session automatically removes A from voice
	hub.UnregisterSession("100001", "sA", "uA")
	lastMsg = inboxC[len(inboxC)-1]
	_ = json.Unmarshal(lastMsg.Payload, &snap)
	if len(snap.Peers) != 2 {
		t.Fatalf("expected 2 peers remaining after uA disconnect, got %d", len(snap.Peers))
	}

	// Cabin invite delivers voice_invite directly to target user's session
	if !hub.SendInvite("100001", "uB", VoiceInvitePayload{ToUserID: "uC", Channel: "cabin-2", FromName: "老陈", FromSeat: 2}) {
		t.Fatal("expected SendInvite uB -> uC to succeed")
	}
	gotInvite := false
	for _, m := range inboxC {
		if m.Type == "voice_invite" {
			var inv VoiceInvitePayload
			_ = json.Unmarshal(m.Payload, &inv)
			if inv.FromUserID == "uB" && inv.Channel == "cabin-2" && inv.FromSeat == 2 {
				gotInvite = true
			}
		}
	}
	if !gotInvite {
		t.Fatalf("expected uC to receive voice_invite from uB, inboxC=%+v", inboxC)
	}
}
