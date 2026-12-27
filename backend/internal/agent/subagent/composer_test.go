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

func TestPickComposeAnchorsFeasibleAcrossAllEditionsAndPlayerCounts(t *testing.T) {
	for _, ed := range game.SupportedEditions() {
		townsfolk := game.GetRolesByEditionAndType(ed, game.RoleTownsfolk)
		outsiders := game.GetRolesByEditionAndType(ed, game.RoleOutsider)
		minions := game.GetRolesByEditionAndType(ed, game.RoleMinion)
		demons := game.GetRolesByEditionAndType(ed, game.RoleDemon)

		for n := 5; n <= 15; n++ {
			dist := game.GetDistribution(n)
			for trial := 0; trial < 15; trial++ {
				anchors := pickComposeAnchors(ed, n, dist, map[string]int{}, map[string]bool{})
				// Construct a valid board containing all anchors and confirm parseComposeResponseWithAnchors accepts it
				chosen := append([]string(nil), anchors...)
				seen := toSet(chosen)
				counts := map[game.RoleType]int{}
				hasBaron, hasGodfather, hasFangGu, hasVig := false, false, false, false
				for _, id := range chosen {
					r := game.GetRoleByID(id)
					if r == nil {
						t.Fatalf("edition=%s n=%d unknown anchor %q", ed, n, id)
					}
					counts[r.Type]++
					switch id {
					case "baron":
						hasBaron = true
					case "godfather":
						hasGodfather = true
					case "fanggu":
						hasFangGu = true
					case "vigormortis":
						hasVig = true
					}
				}
				fill := func(pool []game.Role, want int, avoidSpecial bool) {
					for _, r := range pool {
						if counts[r.Type] >= want {
							break
						}
						if seen[r.ID] {
							continue
						}
						if avoidSpecial && (r.ID == "baron" || r.ID == "godfather" || r.ID == "fanggu" || r.ID == "vigormortis") {
							continue
						}
						seen[r.ID] = true
						chosen = append(chosen, r.ID)
						counts[r.Type]++
					}
				}
				fill(demons, dist.Demons, true)
				fill(demons, dist.Demons, false)
				fill(minions, dist.Minions, true)
				fill(minions, dist.Minions, false)
				// Recompute flags in case a special role was forced
				for _, id := range chosen {
					switch id {
					case "baron":
						hasBaron = true
					case "godfather":
						hasGodfather = true
					case "fanggu":
						hasFangGu = true
					case "vigormortis":
						hasVig = true
					}
				}
				wantO := dist.Outsiders
				if hasBaron {
					wantO += 2
				}
				if hasFangGu {
					wantO++
				}
				if hasVig {
					wantO--
				}
				if hasGodfather {
					if wantO+1 <= len(outsiders) {
						wantO++
					} else if wantO-1 >= 0 {
						wantO--
					}
				}
				if wantO < 0 {
					wantO = 0
				}
				if wantO > len(outsiders) {
					wantO = len(outsiders)
				}
				wantT := n - dist.Demons - dist.Minions - wantO
				if counts[game.RoleOutsider] > wantO || counts[game.RoleTownsfolk] > wantT {
					t.Fatalf("edition=%s n=%d infeasible anchors=%v (counts=%v wantT=%d wantO=%d)", ed, n, anchors, counts, wantT, wantO)
				}
				fill(outsiders, wantO, false)
				fill(townsfolk, wantT, false)

				raw, _ := json.Marshal(map[string]interface{}{"roles": chosen, "reasoning": "测试"})
				if _, err := parseComposeResponseWithAnchors(string(raw), ed, n, anchors); err != nil {
					t.Fatalf("edition=%s n=%d anchors=%v failed validation on completed board=%v: %v", ed, n, anchors, chosen, err)
				}
			}
		}
	}
}

func TestAIComposerRotatesAllMinionsAndRejectsIgnoredAnchors(t *testing.T) {
	if strings.Contains(composerSystemPrompt, "Poisoner+Empath") || strings.Contains(composerSystemPrompt, "Drunk+Washerwoman") {
		t.Fatal("composerSystemPrompt should not hardcode Poisoner+Empath or Drunk+Washerwoman examples")
	}

	// Simulate 4 consecutive 6-player TB matches using an AI Composer that records recent history.
	// Verify all 4 TB Minions (poisoner, spy, scarletwoman, baron) are rotated as anchors across 4 games!
	comp := NewAIComposer(nil)
	dist6 := game.GetDistribution(6)
	seenMinions := map[string]bool{}
	seenOutsiders := map[string]bool{}
	prevMinion := ""

	for g := 0; g < 4; g++ {
		rc, lg := comp.snapshotRecentHistory(game.EditionTroubleBrewing, nil)
		anchors := pickComposeAnchors(game.EditionTroubleBrewing, 6, dist6, rc, lg)
		var mAnchor, oAnchor string
		for _, id := range anchors {
			r := game.GetRoleByID(id)
			if r.Type == game.RoleMinion {
				mAnchor = id
			} else if r.Type == game.RoleOutsider {
				oAnchor = id
			}
		}
		if mAnchor == "" {
			t.Fatalf("game %d: expected a minion anchor, got %v", g, anchors)
		}
		if mAnchor == prevMinion {
			t.Fatalf("game %d: minion anchor repeated back-to-back (%s)", g, mAnchor)
		}
		prevMinion = mAnchor
		seenMinions[mAnchor] = true
		if oAnchor != "" {
			seenOutsiders[oAnchor] = true
		}
		comp.recordRecentHistory(game.EditionTroubleBrewing, anchors)
	}
	if len(seenMinions) != 4 {
		t.Fatalf("expected all 4 TB minions to rotate across 4 consecutive games, got %+v", seenMinions)
	}
	if len(seenOutsiders) < 3 {
		t.Fatalf("expected varied TB outsider anchors across 4 games, got %+v", seenOutsiders)
	}

	// Verify anchor enforcement: if LLM ignores required anchor "investigator" and outputs the stale template, reject it!
	staleResp := `{"roles":["imp","poisoner","drunk","washerwoman","empath","monk"],"reasoning":"stale template"}`
	if _, err := parseComposeResponseWithAnchors(staleResp, game.EditionTroubleBrewing, 6, []string{"spy", "investigator"}); err == nil {
		t.Fatal("expected parseComposeResponseWithAnchors to reject response missing required anchors")
	}

	// End-to-end mock LLM obeying prompt anchors: verify AIComposer records history & updates prompt on next call
	var capturedPrompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		userPrompt := ""
		for _, m := range body.Messages {
			if m.Role == "user" {
				userPrompt = m.Content
			}
		}
		capturedPrompts = append(capturedPrompts, userPrompt)

		// Extract required anchors from the prompt line and construct a valid 6p TB response
		var anchors []string
		for _, line := range strings.Split(userPrompt, "\n") {
			if idx := strings.Index(line, "): "); idx > 0 && strings.Contains(line, "REQUIRED ANCHOR ROLES") {
				for _, part := range strings.Split(line[idx+3:], ",") {
					if s := strings.TrimSpace(part); s != "" {
						anchors = append(anchors, s)
					}
				}
			}
		}
		seen := toSet(anchors)
		roles := append([]string(nil), anchors...)
		if !seen["imp"] {
			roles = append(roles, "imp")
			seen["imp"] = true
		}
		wantO := 1
		if seen["baron"] {
			wantO = 3
		}
		oCnt, tCnt := 0, 0
		for _, id := range roles {
			if rl := game.GetRoleByID(id); rl != nil {
				if rl.Type == game.RoleOutsider {
					oCnt++
				} else if rl.Type == game.RoleTownsfolk {
					tCnt++
				}
			}
		}
		for _, rl := range game.GetRolesByEditionAndType(game.EditionTroubleBrewing, game.RoleOutsider) {
			if oCnt >= wantO {
				break
			}
			if !seen[rl.ID] {
				roles = append(roles, rl.ID)
				seen[rl.ID] = true
				oCnt++
			}
		}
		wantT := 6 - 1 - 1 - wantO
		for _, rl := range game.GetRolesByEditionAndType(game.EditionTroubleBrewing, game.RoleTownsfolk) {
			if tCnt >= wantT {
				break
			}
			if !seen[rl.ID] {
				roles = append(roles, rl.ID)
				seen[rl.ID] = true
				tCnt++
			}
		}
		replyJSON, _ := json.Marshal(map[string]interface{}{"roles": roles, "reasoning": "围绕锚点配板"})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"id": "chatcmpl-comp",
			"choices": []map[string]interface{}{
				{"index": 0, "finish_reason": "stop", "message": map[string]interface{}{"role": "assistant", "content": string(replyJSON)}},
			},
		})
	}))
	defer srv.Close()

	router := llm.NewRouter(llm.Config{BaseURL: srv.URL + "/v1", APIKey: "k", Model: "test"})
	aiComp := NewAIComposer(router)
	res1, err := aiComp.ComposeRoles(context.Background(), game.ComposeRequest{PlayerCount: 6, Edition: "tb"})
	if err != nil {
		t.Fatalf("ComposeRoles #1 failed: %v", err)
	}
	res2, err := aiComp.ComposeRoles(context.Background(), game.ComposeRequest{PlayerCount: 6, Edition: "tb"})
	if err != nil {
		t.Fatalf("ComposeRoles #2 failed: %v", err)
	}
	if len(res1.Roles) != 6 || len(res2.Roles) != 6 {
		t.Fatalf("unexpected role counts: %v / %v", res1.Roles, res2.Roles)
	}
	if len(capturedPrompts) != 2 || !strings.Contains(capturedPrompts[1], "Recently played roles") {
		t.Fatalf("expected second prompt to include Recently played roles list, got: %q", capturedPrompts[1])
	}
}
