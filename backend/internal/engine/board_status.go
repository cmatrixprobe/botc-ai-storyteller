package engine

// boardMalfunctionStatus reports actual poison and drunkenness, without conflating
// them with false information (Vortox), a perceived role, or ability suppression.
func boardMalfunctionStatus(state State, uid string, p Player, noDashiiPoisoned bool) (isPoisoned, isDrunk bool) {
	isPoisoned = p.IsPoisoned || noDashiiPoisoned
	isDrunk = p.TrueRole == "drunk"
	if bmr := state.BMR; bmr != nil {
		isPoisoned = isPoisoned || bmr.PukkaPoisonedID == uid
		isDrunk = isDrunk || bmr.DrunkTurns[uid] > 0 || (bmr.MinstrelDrunkActive && p.TrueRole != "minstrel")
	}
	if snv := state.SnV; snv != nil {
		isPoisoned = isPoisoned || snv.SnakeCharmedOldDemonID == uid || snv.VigormortisPoisonedIDs[uid]
		isDrunk = isDrunk || snv.SweetheartDrunkID == uid || snv.PhilosopherDrunkID == uid
	}
	if exp := state.Exp; exp != nil {
		isPoisoned = isPoisoned || (exp.WidowPoisonedID == uid && isWidowActiveRaw(state)) ||
			(p.TrueRole == "cannibal" && exp.CannibalPoisoned)
	}
	return isPoisoned, isDrunk
}
