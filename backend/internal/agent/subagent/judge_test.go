package subagent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

func newMockOpenAIRouter(t *testing.T, replyContent string, inspect ...func(*http.Request)) (*llm.Router, func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		for _, check := range inspect {
			check(r)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"id": "chatcmpl-test",
			"choices": []map[string]interface{}{
				{
					"index":         0,
					"finish_reason": "stop",
					"message": map[string]interface{}{
						"role":    "assistant",
						"content": replyContent,
					},
				},
			},
		})
	}))
	router := llm.NewRouter(llm.Config{
		BaseURL: srv.URL + "/v1",
		APIKey:  "test-key",
		Model:   "gpt-4o-mini",
	})
	return router, srv.Close
}

func TestAIStorytellerJudgeMalfunctionAndValidation(t *testing.T) {
	router, cleanup := newMockOpenAIRouter(t, `{"player_ids":["u3","u2"],"role_id":"chef","reasoning":"让邪恶方获得一点生存空间"}`)
	defer cleanup()

	judge := NewAIStorytellerJudge(router)
	dec, err := judge.JudgeMalfunctioningInfo(context.Background(), game.MalfunctionInfoRequest{
		ActorUserID:      "u1",
		ActorSeat:        1,
		RoleID:           "washerwoman",
		IsPoisoned:       true,
		CandidateUserIDs: []string{"u2", "u3", "u4"},
		AllowedRoleIDs:   []string{"chef", "empath", "monk"},
	})
	if err != nil {
		t.Fatalf("JudgeMalfunctioningInfo failed: %v", err)
	}
	if len(dec.PlayerIDs) != 2 || dec.PlayerIDs[0] != "u3" || dec.RoleID != "chef" {
		t.Fatalf("unexpected decision: %+v", dec)
	}

	// Reject out-of-pool hallucinated role IDs so engine safely falls back
	badRouter, badCleanup := newMockOpenAIRouter(t, `{"player_ids":["u3","u2"],"role_id":"imp","reasoning":"hallucinated demon"}`)
	defer badCleanup()
	badJudge := NewAIStorytellerJudge(badRouter)
	if _, err := badJudge.JudgeMalfunctioningInfo(context.Background(), game.MalfunctionInfoRequest{
		ActorUserID:      "u1",
		RoleID:           "washerwoman",
		CandidateUserIDs: []string{"u2", "u3"},
		AllowedRoleIDs:   []string{"chef", "empath"},
	}); err == nil {
		t.Fatal("expected invalid role_id to be rejected by validation")
	}
}

func TestAIStorytellerJudgeSetupAndMayorBounce(t *testing.T) {
	router, cleanup := newMockOpenAIRouter(t, `{"red_herring_id":"u4","bluff_roles":["monk","soldier","butler"],"spy_apparent_role":"chef","drunk_perceived_role":"empath","reasoning":"开局信息与防线均衡"}`)
	defer cleanup()

	judge := NewAIStorytellerJudge(router)
	dec, err := judge.JudgeSetup(context.Background(), game.SetupJudgeRequest{
		HasFortuneTeller:   true,
		HasSpy:             true,
		HasDrunk:           true,
		GoodRedHerringPool: []string{"u3", "u4"},
		OutOfPlayTownsfolk: []string{"monk", "soldier", "chef", "empath"},
		OutOfPlayOutsiders: []string{"butler", "saint"},
	})
	if err != nil {
		t.Fatalf("JudgeSetup failed: %v", err)
	}
	if dec.RedHerringID != "u4" || dec.DrunkPerceivedRole != "empath" || len(dec.BluffRoles) != 3 {
		t.Fatalf("unexpected setup decision: %+v", dec)
	}

	mayorRouter, mayorCleanup := newMockOpenAIRouter(t, `{"should_bounce":true,"bounce_target_id":"u5","reasoning":"保护镇长保留终局悬念"}`)
	defer mayorCleanup()
	mayorJudge := NewAIStorytellerJudge(mayorRouter)
	mDec, err := mayorJudge.JudgeMayorBounce(context.Background(), game.MayorBounceRequest{
		MayorUserID:        "u2",
		DemonUserID:        "u1",
		CandidateTargetIDs: []string{"u4", "u5"},
	})
	if err != nil {
		t.Fatalf("JudgeMayorBounce failed: %v", err)
	}
	if !mDec.ShouldBounce || mDec.BounceTargetID != "u5" {
		t.Fatalf("unexpected mayor decision: %+v", mDec)
	}
}

func TestParseComposeResponseValidatesBaronOutsiders(t *testing.T) {
	// 7 players with Baron requires 2 Outsiders (0 + 2), 3 Townsfolk, 1 Minion, 1 Demon
	bad := `{"roles":["imp","baron","washerwoman","librarian","chef","empath","monk"],"reasoning":"forgot baron +2"}`
	if _, err := parseComposeResponse(bad, 7); err == nil {
		t.Fatal("expected Baron with 0 outsiders to be rejected")
	}

	good := `{"roles":["imp","baron","drunk","recluse","washerwoman","chef","empath"],"reasoning":"valid baron setup"}`
	res, err := parseComposeResponse(good, 7)
	if err != nil {
		t.Fatalf("expected valid Baron 7-player setup to pass, got err: %v", err)
	}
	if len(res.Roles) != 7 {
		t.Fatalf("expected 7 roles, got %d", len(res.Roles))
	}
}

func TestArtistRequiresAnExplicitBooleanFromModel(t *testing.T) {
	for _, tt := range []struct {
		name, response string
		isRejected     bool
	}{
		{"missing", `{"cannot_answer":false}`, true},
		{"null", `{"bool_result":null}`, true},
		{"wrong type", `{"bool_result":"false"}`, true},
		{"explicit false", `{"bool_result":false}`, false},
		{"unanswerable", `{"cannot_answer":true}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			router, cleanup := newMockOpenAIRouter(t, tt.response)
			defer cleanup()
			dec, err := NewAIStorytellerJudge(router).JudgeSnVDecision(context.Background(), game.SnVDecisionRequest{Kind: "artist_question"})
			if (err != nil) != tt.isRejected {
				t.Fatalf("got decision %+v, error %v", dec, err)
			}
			if err == nil && !dec.CannotAnswer && (dec.ArtistTruth == nil || *dec.ArtistTruth) {
				t.Fatalf("expected explicit false, got %+v", dec)
			}
		})
	}
}

func TestSavantRejectsUnverifiedOrWrongTruthRatio(t *testing.T) {
	for _, tt := range []struct {
		response string
		isValid  bool
	}{
		{`{"statements":["", ""]}`, false},
		{`{"statement_ids":[1,3]}`, false}, // two true for the empty board
		{`{"statement_ids":[1,2]}`, false}, // same fact
		{`{"statement_ids":[4,999]}`, false},
		{`{"statement_ids":[1,4]}`, true},
	} {
		t.Run(tt.response, func(t *testing.T) {
			router, cleanup := newMockOpenAIRouter(t, tt.response)
			defer cleanup()
			_, err := NewAIStorytellerJudge(router).JudgeSnVDecision(context.Background(), game.SnVDecisionRequest{Kind: "savant_statements"})
			if (err == nil) != tt.isValid {
				t.Fatalf("isValid=%t, got %v", tt.isValid, err)
			}
		})
	}
}

func TestArtistPromptContainsObjectiveFactsOnly(t *testing.T) {
	const question = "1号还活着吗？"
	router, cleanup := newMockOpenAIRouter(t, `{"bool_result":true}`, func(r *http.Request) {
		var request struct {
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) == 0 {
			t.Errorf("missing model messages: %v", err)
			return
		}
		prompt := request.Messages[len(request.Messages)-1].Content
		_, raw, ok := strings.Cut(prompt, "完整魔典数据（JSON）：\n")
		if !ok {
			t.Errorf("missing board JSON in prompt: %s", prompt)
			return
		}
		var payload map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Errorf("invalid board payload: %v", err)
			return
		}
		if payload["vortox_active"] != nil || payload["is_malfunction"] != nil {
			t.Errorf("Artist model saw answer reversal flags: %s", raw)
		}
		if string(payload["question"]) != `"`+question+`"` || payload["board"] == nil {
			t.Errorf("Artist lost the question or board: %s", raw)
		}
	})
	defer cleanup()
	result, err := NewAIStorytellerJudge(router).JudgeSnVDecision(context.Background(), game.SnVDecisionRequest{
		Kind: "artist_question", Question: question, VortoxActive: true, IsMalfunction: true,
	})
	if err != nil || result == nil || result.ArtistTruth == nil || !*result.ArtistTruth {
		t.Fatalf("expected unchanged objective true answer: %+v, %v", result, err)
	}
}
