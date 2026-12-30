package game

import "slices"

// maybeAddBalloonistOutsider preserves the Balloonist and swaps one other Townsfolk
// for an unused Outsider when the +1 setup branch is selected and feasible.
func maybeAddBalloonistOutsider(dealt, outsiders []Role) (bool, error) {
	if !slices.ContainsFunc(dealt, func(r Role) bool { return r.ID == "balloonist" }) {
		return false, nil
	}
	var slots []int
	for i, r := range dealt {
		if r.Type == RoleTownsfolk && r.ID != "balloonist" {
			slots = append(slots, i)
		}
	}
	var available []Role
	for _, r := range outsiders {
		if !slices.ContainsFunc(dealt, func(d Role) bool { return r.ID == d.ID }) {
			available = append(available, r)
		}
	}
	if len(slots) == 0 || len(available) == 0 {
		return false, nil
	}
	branch, err := randInt(2)
	if err != nil || branch == 0 {
		return false, err
	}
	i, err := randInt(len(slots))
	if err != nil {
		return false, err
	}
	j, err := randInt(len(available))
	if err != nil {
		return false, err
	}
	dealt[slots[i]] = available[j]
	return true, nil
}
