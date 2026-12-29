package game

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"sort"
)

// SavantCandidate is a statement whose truth was calculated by the game, not by the judge.
type SavantCandidate struct {
	ID     int    `json:"id"`
	Text   string `json:"text"`
	IsTrue bool   `json:"is_true"`
	fact   int
}

// SavantCandidates builds pairs of plausible counts from different current-board facts.
func SavantCandidates(board BoardSnapshot) []SavantCandidate {
	var candidates []SavantCandidate
	addCount := func(format string, count, maxCount int) {
		fact := len(candidates)
		for _, value := range []int{count - 1, count, count + 1} {
			if value >= 0 && value <= maxCount {
				candidates = append(candidates, SavantCandidate{
					ID: len(candidates) + 1, Text: fmt.Sprintf(format, value), IsTrue: value == count, fact: fact,
				})
			}
		}
	}
	players := append([]BoardPlayer(nil), board.Players...)
	sort.Slice(players, func(i, j int) bool { return players[i].SeatNumber < players[j].SeatNumber })
	outsiders, aliveOutsiders, deadEvil, aliveEvil := 0, 0, 0, 0
	for _, p := range players {
		if role := GetRoleByID(p.TrueRole); role != nil && role.Type == RoleOutsider {
			outsiders++
			if p.Alive {
				aliveOutsiders++
			}
		}
		if p.Team == "evil" {
			if p.Alive {
				aliveEvil++
			} else {
				deadEvil++
			}
		}
	}
	maxCount := max(1, len(players))
	addCount("当前场上恰好有 %d 名外来者（含已死亡玩家）", outsiders, maxCount)
	addCount("当前死亡玩家中恰好有 %d 名邪恶玩家", deadEvil, maxCount)
	addCount("当前存活玩家中恰好有 %d 名外来者", aliveOutsiders, maxCount)
	addCount("当前存活玩家中恰好有 %d 名邪恶玩家", aliveEvil, maxCount)
	addSavantSeatCounts(players, addCount)
	return candidates
}

func addSavantSeatCounts(players []BoardPlayer, addCount func(string, int, int)) {
	if len(players) < 3 {
		return
	}
	for i, p := range players {
		q := players[(i+1)%len(players)]
		if p.SeatNumber < 1 || q.SeatNumber < 1 || p.SeatNumber == q.SeatNumber {
			continue
		}
		count := 0
		for _, seat := range []BoardPlayer{p, q} {
			if seat.Team == "evil" {
				count++
			}
		}
		addCount(fmt.Sprintf("%d 号与 %d 号中恰好有 %%d 名邪恶玩家", p.SeatNumber, q.SeatNumber), count, 2)
	}
}

// ResolveSavantStatements verifies the judge's picks and renders them without truth labels.
func ResolveSavantStatements(req SnVDecisionRequest, ids []int) ([]string, error) {
	candidates := SavantCandidates(req.Board)
	if len(ids) != 2 || ids[0] < 1 || ids[1] < 1 || ids[0] > len(candidates) || ids[1] > len(candidates) {
		return nil, fmt.Errorf("savant requires two valid statement IDs")
	}
	a, b := candidates[ids[0]-1], candidates[ids[1]-1]
	if !validSavantPair(req, a, b) {
		return nil, fmt.Errorf("savant statements must cover distinct facts and satisfy the truth rule")
	}
	return []string{a.Text, b.Text}, nil
}

func validSavantPair(req SnVDecisionRequest, a, b SavantCandidate) bool {
	if a.fact == b.fact {
		return false
	}
	if req.VortoxActive {
		return !a.IsTrue && !b.IsTrue
	}
	if req.IsMalfunction {
		return a.IsTrue == b.IsTrue
	}
	return a.IsTrue != b.IsTrue
}

// FallbackSavantStatements uses the same verified pool even when the judge is absent or fails.
func FallbackSavantStatements(req SnVDecisionRequest) []string {
	candidates := SavantCandidates(req.Board)
	var pairs [][2]string
	for i, a := range candidates {
		for _, b := range candidates[i+1:] {
			if validSavantPair(req, a, b) {
				pairs = append(pairs, [2]string{a.Text, b.Text})
			}
		}
	}
	// The global counts always supply at least two distinct true and false facts.
	index, err := rand.Int(rand.Reader, big.NewInt(int64(2*len(pairs))))
	if err != nil {
		return pairs[0][:]
	}
	i := int(index.Int64())
	a, b := pairs[i/2][0], pairs[i/2][1]
	if i%2 != 0 {
		a, b = b, a
	}
	return []string{a, b}
}
