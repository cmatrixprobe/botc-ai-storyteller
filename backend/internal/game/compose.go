// Package game 角色组合接口与智能规则随机实现
//
// [OUT] room（游戏启动时调用 Composer）
// [OUT] agent（composer_factory.go 实例化）
// [POS] 角色选择策略抽象层：支持 0 延迟智能加权轮换随机配板（防连局撞板 + 信息位保底）
package game

import (
	"context"
	"fmt"
	"sync"
)

const maxSmartComposerHistory = 3

// infoTownsfolkIDs lists information-gathering Townsfolk across all editions so Good
// never ends up with a zero-information board when multiple Townsfolk slots exist.
var infoTownsfolkIDs = map[string]bool{
	// Trouble Brewing
	"washerwoman": true, "librarian": true, "investigator": true, "chef": true,
	"empath": true, "fortuneteller": true, "undertaker": true, "ravenkeeper": true,
	// Bad Moon Rising
	"grandmother": true, "chambermaid": true, "gambler": true, "gossip": true,
	// Sects & Violets
	"clockmaker": true, "dreamer": true, "seamstress": true, "flowergirl": true,
	"towncrier": true, "oracle": true, "savant": true, "juggler": true,
	"artist": true, "sage": true, "mathematician": true,
	// Experimental / Mixed
	"balloonist": true, "cannibal": true, "amnesiac": true, "preacher": true,
}

// ComposeRequest contains parameters for role composition.
type ComposeRequest struct {
	PlayerCount int
	Edition     string   // "tb", "bmr", "snv", "bc", "ud", "cf"
	RecentRoles []string // Optional recently played role IDs to rotate away from
}

// ComposeResult contains the composed role list and reasoning.
type ComposeResult struct {
	Roles     []string // Role IDs (e.g., ["imp", "poisoner", "washerwoman", ...])
	Reasoning string   // Composition reasoning (logged, not shown to players)
}

// Composer generates a role list for a game session.
type Composer interface {
	ComposeRoles(ctx context.Context, req ComposeRequest) (*ComposeResult, error)
}

// FallbackComposer wraps a primary composer with a fallback.
type FallbackComposer struct {
	Primary  Composer
	Fallback Composer
}

// ComposeRoles tries primary, falls back on error.
func (fc *FallbackComposer) ComposeRoles(ctx context.Context, req ComposeRequest) (*ComposeResult, error) {
	result, err := fc.Primary.ComposeRoles(ctx, req)
	if err == nil {
		return result, nil
	}
	fbResult, fbErr := fc.Fallback.ComposeRoles(ctx, req)
	if fbErr != nil {
		return nil, fmt.Errorf("compose.Fallback: primary: %w, fallback: %v", err, fbErr)
	}
	fbResult.Reasoning = "fallback: " + fbResult.Reasoning
	return fbResult, nil
}

// RandomComposer picks roles uniformly at random using standard distribution rules.
type RandomComposer struct{}

// ComposeRoles selects roles randomly using the standard distribution for the requested edition.
func (rc *RandomComposer) ComposeRoles(_ context.Context, req ComposeRequest) (*ComposeResult, error) {
	dist := GetDistribution(req.PlayerCount)
	if dist == nil {
		return nil, fmt.Errorf("compose.ComposeRoles: no distribution for %d players", req.PlayerCount)
	}
	edition, err := NormalizeEdition(req.Edition)
	if err != nil {
		edition = EditionTroubleBrewing
	}

	roles, _, err := selectRolesRandomlyForEdition(edition, dist, req.PlayerCount)
	if err != nil {
		return nil, fmt.Errorf("compose.ComposeRoles: %w", err)
	}

	ids := make([]string, len(roles))
	for i, r := range roles {
		ids[i] = r.ID
	}

	return &ComposeResult{
		Roles:     ids,
		Reasoning: "random selection",
	}, nil
}

// SmartRandomComposer selects balanced roles in 0ms without LLM calls:
//   - Follows exact player-count distribution and Baron / Godfather / Fang Gu / Vigormortis modifiers
//   - Softly down-weights recently played roles per edition (last 3 matches) so every role rotates fairly
//     while keeping every role non-zero probability (no metagame exclusion)
//   - Guarantees at least 1 information-gathering Townsfolk whenever >= 2 Townsfolk slots exist
type SmartRandomComposer struct {
	mu              sync.Mutex
	recentByEdition map[Edition][][]string
}

// NewSmartRandomComposer creates a new zero-latency smart rule-based composer.
func NewSmartRandomComposer() *SmartRandomComposer {
	return &SmartRandomComposer{
		recentByEdition: make(map[Edition][][]string),
	}
}

// ComposeRoles builds a fresh, rule-valid role set for the requested edition and player count.
func (sc *SmartRandomComposer) ComposeRoles(_ context.Context, req ComposeRequest) (*ComposeResult, error) {
	dist := GetDistribution(req.PlayerCount)
	if dist == nil {
		return nil, fmt.Errorf("compose.SmartRandomComposer: no distribution for %d players", req.PlayerCount)
	}
	edition, err := NormalizeEdition(req.Edition)
	if err != nil {
		edition = EditionTroubleBrewing
	}

	recentCounts, lastGame := sc.snapshotRecent(edition, req.RecentRoles)
	weightOf := func(roleID string) int {
		cnt := recentCounts[roleID]
		if cnt == 0 {
			return 100
		}
		if cnt >= 2 {
			return 8
		}
		if lastGame[roleID] {
			return 15
		}
		return 45
	}

	availableDemons := GetRolesByEditionAndType(edition, RoleDemon)
	availableMinions := GetRolesByEditionAndType(edition, RoleMinion)
	availableOutsiders := GetRolesByEditionAndType(edition, RoleOutsider)
	availableTownsfolk := GetRolesByEditionAndType(edition, RoleTownsfolk)

	selected := make([]Role, 0, req.PlayerCount)

	demons, err := selectWeightedRoles(availableDemons, dist.Demons, weightOf)
	if err != nil {
		return nil, fmt.Errorf("compose.SmartRandomComposer: selecting demons: %w", err)
	}
	selected = append(selected, demons...)

	minions, err := selectWeightedRoles(availableMinions, dist.Minions, weightOf)
	if err != nil {
		return nil, fmt.Errorf("compose.SmartRandomComposer: selecting minions: %w", err)
	}
	selected = append(selected, minions...)

	outsiderCount := dist.Outsiders
	for _, d := range demons {
		if d.ID == "fanggu" {
			outsiderCount++
		} else if d.ID == "vigormortis" {
			outsiderCount--
		}
	}
	for _, m := range minions {
		if m.ID == "baron" {
			outsiderCount += 2
		} else if m.ID == "godfather" {
			delta := 1
			if outsiderCount >= len(availableOutsiders) {
				delta = -1
			} else if outsiderCount > 0 {
				if n, _ := randInt(2); n == 0 {
					delta = -1
				}
			}
			outsiderCount += delta
		}
	}
	if outsiderCount < 0 {
		outsiderCount = 0
	}
	if outsiderCount > len(availableOutsiders) {
		outsiderCount = len(availableOutsiders)
	}
	maxOutsidersByCount := req.PlayerCount - len(selected)
	if outsiderCount > maxOutsidersByCount {
		outsiderCount = maxOutsidersByCount
	}

	outsiders, err := selectWeightedRoles(availableOutsiders, outsiderCount, weightOf)
	if err != nil {
		return nil, fmt.Errorf("compose.SmartRandomComposer: selecting outsiders: %w", err)
	}
	selected = append(selected, outsiders...)

	remaining := req.PlayerCount - len(selected)
	townsfolk, err := selectWeightedTownsfolkWithInfoGuard(availableTownsfolk, remaining, weightOf)
	if err != nil {
		return nil, fmt.Errorf("compose.SmartRandomComposer: selecting townsfolk: %w", err)
	}
	selected = append(selected, townsfolk...)

	// Balloonist is itself an info role, so the swap preserves the info guardrail.
	if _, err := maybeAddBalloonistOutsider(selected, availableOutsiders); err != nil {
		return nil, fmt.Errorf("compose.SmartRandomComposer: balloonist setup: %w", err)
	}

	ids := make([]string, len(selected))
	for i, r := range selected {
		ids[i] = r.ID
	}

	sc.recordRecent(edition, ids)

	return &ComposeResult{
		Roles:     ids,
		Reasoning: "smart random selection (weighted rotation + info guardrail)",
	}, nil
}

func (sc *SmartRandomComposer) snapshotRecent(edition Edition, extraRecent []string) (map[string]int, map[string]bool) {
	counts := make(map[string]int)
	lastGame := make(map[string]bool)

	sc.mu.Lock()
	history := sc.recentByEdition[edition]
	for idx, match := range history {
		isLast := idx == len(history)-1
		for _, rid := range match {
			counts[rid]++
			if isLast {
				lastGame[rid] = true
			}
		}
	}
	sc.mu.Unlock()

	for _, rid := range extraRecent {
		if rid != "" {
			counts[rid]++
			lastGame[rid] = true
		}
	}
	return counts, lastGame
}

func (sc *SmartRandomComposer) recordRecent(edition Edition, roles []string) {
	cp := append([]string(nil), roles...)
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.recentByEdition == nil {
		sc.recentByEdition = make(map[Edition][][]string)
	}
	h := append(sc.recentByEdition[edition], cp)
	if len(h) > maxSmartComposerHistory {
		h = h[len(h)-maxSmartComposerHistory:]
	}
	sc.recentByEdition[edition] = h
}

func selectWeightedTownsfolkWithInfoGuard(available []Role, count int, weightOf func(string) int) ([]Role, error) {
	if count <= 0 {
		return nil, nil
	}
	if count > len(available) {
		return nil, fmt.Errorf("not enough townsfolk: need %d, have %d", count, len(available))
	}
	if count < 2 {
		return selectWeightedRoles(available, count, weightOf)
	}

	var infoPool []Role
	for _, r := range available {
		if infoTownsfolkIDs[r.ID] {
			infoPool = append(infoPool, r)
		}
	}
	if len(infoPool) == 0 {
		return selectWeightedRoles(available, count, weightOf)
	}

	firstInfo, err := selectWeightedRoles(infoPool, 1, weightOf)
	if err != nil {
		return nil, err
	}
	restPool := make([]Role, 0, len(available)-1)
	for _, r := range available {
		if r.ID != firstInfo[0].ID {
			restPool = append(restPool, r)
		}
	}
	rest, err := selectWeightedRoles(restPool, count-1, weightOf)
	if err != nil {
		return nil, err
	}
	return append(firstInfo, rest...), nil
}

// selectWeightedRoles samples count distinct roles without replacement proportional to weightOf(role.ID).
func selectWeightedRoles(available []Role, count int, weightOf func(string) int) ([]Role, error) {
	if count <= 0 {
		return nil, nil
	}
	if count > len(available) {
		return nil, fmt.Errorf("not enough roles: need %d, have %d", count, len(available))
	}

	pool := make([]Role, len(available))
	copy(pool, available)
	selected := make([]Role, 0, count)

	for i := 0; i < count; i++ {
		totalWeight := 0
		weights := make([]int, len(pool))
		for idx, r := range pool {
			w := weightOf(r.ID)
			if w < 1 {
				w = 1
			}
			weights[idx] = w
			totalWeight += w
		}
		roll, err := randInt(totalWeight)
		if err != nil {
			return nil, err
		}
		pickedIdx := len(pool) - 1
		acc := 0
		for idx, w := range weights {
			acc += w
			if roll < acc {
				pickedIdx = idx
				break
			}
		}
		selected = append(selected, pool[pickedIdx])
		pool = append(pool[:pickedIdx], pool[pickedIdx+1:]...)
	}

	return selected, nil
}
