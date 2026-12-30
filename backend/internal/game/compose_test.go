package game

import (
	"context"
	"slices"
	"testing"
)

func TestSmartRandomComposerValidAcrossAllEditionsAndCounts(t *testing.T) {
	sc := NewSmartRandomComposer()
	for _, ed := range SupportedEditions() {
		allowed := map[string]bool{}
		for _, r := range GetRolesByEdition(ed) {
			allowed[r.ID] = true
		}
		maxO := len(GetRolesByEditionAndType(ed, RoleOutsider))

		for n := 5; n <= 15; n++ {
			dist := GetDistribution(n)
			for trial := 0; trial < 10; trial++ {
				res, err := sc.ComposeRoles(context.Background(), ComposeRequest{
					PlayerCount: n,
					Edition:     string(ed),
				})
				if err != nil {
					t.Fatalf("edition=%s n=%d ComposeRoles failed: %v", ed, n, err)
				}
				if len(res.Roles) != n {
					t.Fatalf("edition=%s n=%d expected %d roles, got %d (%v)", ed, n, n, len(res.Roles), res.Roles)
				}
				seen := map[string]bool{}
				counts := map[RoleType]int{}
				hasBaron, hasGF, hasFG, hasVig := false, false, false, false
				infoCount := 0
				for _, id := range res.Roles {
					if !allowed[id] {
						t.Fatalf("edition=%s n=%d out-of-edition role %q", ed, n, id)
					}
					if seen[id] {
						t.Fatalf("edition=%s n=%d duplicate role %q in %v", ed, n, id, res.Roles)
					}
					seen[id] = true
					r := GetRoleByID(id)
					counts[r.Type]++
					if r.Type == RoleTownsfolk && infoTownsfolkIDs[id] {
						infoCount++
					}
					switch id {
					case "baron":
						hasBaron = true
					case "godfather":
						hasGF = true
					case "fanggu":
						hasFG = true
					case "vigormortis":
						hasVig = true
					}
				}
				if counts[RoleDemon] != dist.Demons || counts[RoleMinion] != dist.Minions {
					t.Fatalf("edition=%s n=%d bad evil counts: %v", ed, n, counts)
				}
				clampO := func(v int) int {
					if v < 0 {
						return 0
					}
					if v > maxO {
						return maxO
					}
					if v > n-dist.Demons-dist.Minions {
						return n - dist.Demons - dist.Minions
					}
					return v
				}
				baseO := dist.Outsiders
				if hasBaron {
					baseO += 2
				}
				if hasFG {
					baseO++
				}
				if hasVig {
					baseO--
				}
				bases := []int{clampO(baseO)}
				if hasGF {
					bases = []int{clampO(baseO - 1), clampO(baseO + 1)}
				}
				validO := slices.Contains(bases, counts[RoleOutsider])
				if seen["balloonist"] {
					validO = validO || slices.Contains(bases, counts[RoleOutsider]-1)
				}
				if !validO {
					t.Fatalf("edition=%s n=%d invalid outsider count=%d for roles=%v", ed, n, counts[RoleOutsider], res.Roles)
				}
				if counts[RoleTownsfolk] >= 2 && infoCount < 1 {
					t.Fatalf("edition=%s n=%d expected >=1 info townsfolk when townsfolk=%d, got %v", ed, n, counts[RoleTownsfolk], res.Roles)
				}
			}
		}
	}
}

func TestSmartRandomComposerBalancedVarietyNoModeCollapse(t *testing.T) {
	sc := NewSmartRandomComposer()
	const runs = 200
	counts := map[string]int{}
	prevMinion := ""
	backToBackMinion := 0

	for i := 0; i < runs; i++ {
		res, err := sc.ComposeRoles(context.Background(), ComposeRequest{
			PlayerCount: 6,
			Edition:     "tb",
		})
		if err != nil {
			t.Fatalf("run %d failed: %v", i, err)
		}
		curMinion := ""
		for _, id := range res.Roles {
			counts[id]++
			if r := GetRoleByID(id); r != nil && r.Type == RoleMinion {
				curMinion = id
			}
		}
		if curMinion != "" && curMinion == prevMinion {
			backToBackMinion++
		}
		prevMinion = curMinion
	}

	// All 4 TB Minions must appear in healthy balanced range (not 100% poisoner!)
	for _, m := range []string{"poisoner", "spy", "scarletwoman", "baron"} {
		if counts[m] < 25 || counts[m] > 80 {
			t.Fatalf("unbalanced minion frequency for %s: %d/%d (all=%v)", m, counts[m], runs, counts)
		}
	}
	// All 4 TB Outsiders must appear in healthy balanced range (not 100% drunk!)
	for _, o := range []string{"drunk", "recluse", "saint", "butler"} {
		if counts[o] < 35 {
			t.Fatalf("outsider %s appeared too rarely: %d/%d", o, counts[o], runs)
		}
	}
	// Every TB Townsfolk (including investigator!) must appear regularly
	for _, tf := range GetRolesByEditionAndType(EditionTroubleBrewing, RoleTownsfolk) {
		if counts[tf.ID] < 10 {
			t.Fatalf("townsfolk %s appeared too rarely: %d/%d", tf.ID, counts[tf.ID], runs)
		}
	}
	// Soft recency weighting should keep back-to-back minion repeats well below uniform 25% (~50/200),
	// while still keeping repeat rate > 0 over 200 runs (no hard-ban metagaming)
	if backToBackMinion > 30 {
		t.Fatalf("expected recency weighting to reduce back-to-back minion repeats, got %d/%d", backToBackMinion, runs)
	}
}

func TestSmartRandomComposerBalloonistSetup(t *testing.T) {
	for _, edition := range SupportedEditions() {
		if !slices.ContainsFunc(GetRolesByEdition(edition), func(r Role) bool { return r.ID == "balloonist" }) {
			continue
		}
		minDelta, maxDelta := GetEditionSpec(edition).OutsiderDeltaRange("balloonist")
		if minDelta != 0 || maxDelta != 1 {
			t.Fatalf("%s: Balloonist setup range is [%d,%d], want [0,1]", edition, minDelta, maxDelta)
		}
	}

	// At 7 players the board has zero base Outsiders. Exclude other setup modifiers
	// so that any +1 in the sampled boards must be from Balloonist.
	composer := NewSmartRandomComposer()
	seen := [2]bool{}
	for i := 0; i < 512; i++ {
		res, err := composer.ComposeRoles(context.Background(), ComposeRequest{PlayerCount: 7, Edition: string(EditionCatfishing)})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(res.Roles, "balloonist") || slices.ContainsFunc(res.Roles, func(id string) bool {
			return id == "fanggu" || id == "vigormortis" || id == "godfather"
		}) {
			continue
		}
		roles, err := resolveCustomRoles(res.Roles, 7)
		if err != nil {
			t.Fatalf("composer returned an invalid setup: %v", err)
		}
		outsiders := 0
		for _, role := range roles {
			if role.Type == RoleOutsider {
				outsiders++
			}
		}
		if outsiders > 1 {
			t.Fatalf("Balloonist added %d Outsiders: %v", outsiders, res.Roles)
		}
		seen[outsiders] = true
		if seen[0] && seen[1] {
			return
		}
	}
	t.Fatalf("did not see both Balloonist setup branches: %v", seen)
}
