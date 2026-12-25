package game

import "testing"

func TestGenerateBluffsExcludesDrunk(t *testing.T) {
	inPlay := []Role{
		{ID: "imp", Type: RoleDemon},
		{ID: "washerwoman", Type: RoleTownsfolk},
		{ID: "poisoner", Type: RoleMinion},
	}

	bluffs := generateBluffs(inPlay, GetRolesByType(RoleTownsfolk), GetRolesByType(RoleOutsider))

	for _, bluff := range bluffs {
		if bluff == "drunk" {
			t.Fatal("expected drunk to be excluded from demon bluff roles")
		}
	}
}

func TestGenerateBluffsStillReturnsAvailableOutsiders(t *testing.T) {
	inPlay := []Role{
		{ID: "imp", Type: RoleDemon},
		{ID: "recluse", Type: RoleOutsider},
		{ID: "saint", Type: RoleOutsider},
	}

	outsiders := []Role{
		{ID: "drunk", Type: RoleOutsider},
		{ID: "recluse", Type: RoleOutsider},
		{ID: "saint", Type: RoleOutsider},
		{ID: "butler", Type: RoleOutsider},
	}

	bluffs := generateBluffs(inPlay, nil, outsiders)

	for _, bluff := range bluffs {
		if bluff == "drunk" {
			t.Fatal("expected drunk to be excluded from demon bluff roles")
		}
	}

	if len(bluffs) != 1 || bluffs[0] != "butler" {
		t.Fatalf("expected butler to remain as the available outsider bluff, got %v", bluffs)
	}
}

func TestDrunkPerceivedRoleExcludesInPlayTownsfolk(t *testing.T) {
	agent := NewSetupAgent(SetupConfig{
		PlayerCount: 5,
		CustomRoles: []string{"imp", "poisoner", "drunk", "ravenkeeper", "chef"},
	})

	result, err := agent.GenerateAssignments(
		[]string{"u1", "u2", "u3", "u4", "u5"},
		[]int{1, 2, 3, 4, 5},
	)
	if err != nil {
		t.Fatalf("GenerateAssignments failed: %v", err)
	}

	if result.DrunkRole == "" {
		t.Fatal("expected drunk role to be assigned")
	}
	if result.DrunkRole == "ravenkeeper" || result.DrunkRole == "chef" {
		t.Fatalf("expected drunk role to exclude in-play townsfolk, got %q", result.DrunkRole)
	}
}

func TestNormalizeEditionRejectsUnsupportedEdition(t *testing.T) {
	if _, err := NormalizeEdition("unknown_custom"); err == nil {
		t.Fatal("expected unsupported edition to be rejected")
	}
	if ed, err := NormalizeEdition("bmr"); err != nil || ed != EditionBadMoonRising {
		t.Fatalf("expected bmr edition to be supported, got ed=%q err=%v", ed, err)
	}
	if ed, err := NormalizeEdition("snv"); err != nil || ed != EditionSectsAndViolet {
		t.Fatalf("expected snv edition to be supported, got ed=%q err=%v", ed, err)
	}
}

func TestBMRSetupAssignsLunaticPerceivedDemonAndGrandchild(t *testing.T) {
	agent := NewSetupAgent(SetupConfig{
		Edition:     "bmr",
		PlayerCount: 6,
		CustomRoles: []string{"pukka", "godfather", "lunatic", "grandmother", "sailor", "chambermaid"},
	})
	res, err := agent.GenerateAssignments(
		[]string{"u1", "u2", "u3", "u4", "u5", "u6"},
		[]int{1, 2, 3, 4, 5, 6},
	)
	if err != nil {
		t.Fatalf("BMR GenerateAssignments failed: %v", err)
	}
	if res.GrandchildID == "" {
		t.Fatal("expected Grandmother GrandchildID to be assigned")
	}
	foundLunatic := false
	for _, a := range res.Assignments {
		if a.TrueRole == "lunatic" {
			foundLunatic = true
			if a.PerceivedRole != "pukka" {
				t.Fatalf("expected Lunatic to perceive in-play demon pukka, got %q", a.PerceivedRole)
			}
		}
	}
	if !foundLunatic {
		t.Fatal("expected lunatic in assignments")
	}
}
