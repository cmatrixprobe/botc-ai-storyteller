// engine_exp.go — 8 个实验角色（提线木偶/传教士/农夫/灵言师/寡妇/气球驾驶员/食人族/失忆者）完整结算引擎
//
// 支撑三大高口碑夯拉榜剧本：《残环碎轨》(bc)、《死无定数》(ud)、《瓦釜雷鸣》(cf) 以及 80 角色自由混搭。
package engine

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

var mezephelesWords = []string{
	"星辰", "钟摆", "乌鸦", "红月", "秘银", "烛火", "潮汐", "迷雾",
}

type amnesiacPreset struct {
	ID       string
	Desc     string
	Keywords []string
}

var amnesiacPresets = []amnesiacPreset{
	{
		ID:       "even_seat_evil",
		Desc:     "每夜得知所有偶数座位中共有几名邪恶玩家",
		Keywords: []string{"偶数", "双数", "邪恶", "坏人", "座位"},
	},
	{
		ID:       "alive_outsiders",
		Desc:     "每夜得知当前场上存活的外来者数量",
		Keywords: []string{"存活", "外来者", "数量", "几个"},
	},
	{
		ID:       "alive_townsfolk",
		Desc:     "每夜得知当前场上存活的镇民数量",
		Keywords: []string{"存活", "镇民", "好人", "数量"},
	},
	{
		ID:       "evil_pairs",
		Desc:     "每夜得知场上有多少对邪恶玩家彼此相邻",
		Keywords: []string{"相邻", "邪恶", "连座", "几对"},
	},
	{
		ID:       "neighbor_evil",
		Desc:     "每夜得知你两侧存活邻居中共有几名邪恶玩家",
		Keywords: []string{"邻居", "两侧", "邪恶", "共情"},
	},
	{
		ID:       "demon_seat_parity",
		Desc:     "每夜得知恶魔当前所在座位号是奇数还是偶数",
		Keywords: []string{"恶魔", "奇数", "偶数", "单数", "双数", "座位"},
	},
}

func expRandInt(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

func ensureExpState(state *State) *ExpState {
	if state.Exp == nil {
		state.Exp = &ExpState{}
	}
	if state.Exp.PreachedMinions == nil {
		state.Exp.PreachedMinions = make(map[string]bool)
	}
	return state.Exp
}

func emitExpPatchEvent(cmd types.CommandEnvelope, ex *ExpState) types.Event {
	raw, _ := json.Marshal(ex)
	return newEvent(cmd, "exp.state.patch", map[string]string{
		"exp": string(raw),
	})
}

func hasExperimentalRoles(state State) bool {
	if state.SnV != nil && isExpRoleID(state.SnV.PhilosopherAbilityRole) {
		return true
	}
	for _, p := range state.Players {
		if p.IsDM {
			continue
		}
		if isExpRoleID(p.TrueRole) || isExpRoleID(p.Role) {
			return true
		}
	}
	return state.Exp != nil
}

func isExpRoleID(roleID string) bool {
	switch roleID {
	case "marionette", "preacher", "farmer", "mezepheles", "widow", "balloonist", "cannibal", "amnesiac":
		return true
	default:
		return false
	}
}

// buildExpInitEvents initializes ExpState on start_game when any of the 8 experimental roles is in play.
func buildExpInitEvents(cmd types.CommandEnvelope, result *game.SetupResult) []types.Event {
	if result == nil {
		return nil
	}
	hasMez, hasAmn, hasWidow, hasExp := false, false, false, result.MarionetteID != ""
	for _, a := range result.Assignments {
		if isExpRoleID(a.TrueRole) {
			hasExp = true
		}
		switch a.TrueRole {
		case "mezepheles":
			hasMez = true
		case "amnesiac":
			hasAmn = true
		case "widow":
			hasWidow = true
		}
	}
	if !hasExp {
		return nil
	}
	ex := &ExpState{
		MarionetteID:    result.MarionetteID,
		PreachedMinions: make(map[string]bool),
	}
	if hasMez {
		ex.MezephelesWord = mezephelesWords[expRandInt(len(mezephelesWords))]
	}
	if hasAmn {
		preset := amnesiacPresets[expRandInt(len(amnesiacPresets))]
		ex.AmnesiacAbilityID = preset.ID
		ex.AmnesiacAbilityDesc = preset.Desc
		ex.AmnesiacKeywords = append([]string(nil), preset.Keywords...)
	}
	if hasWidow {
		var goodUIDs []string
		for uid, a := range result.Assignments {
			if a.Team == game.TeamGood {
				goodUIDs = append(goodUIDs, uid)
			}
		}
		if len(goodUIDs) > 0 {
			ex.WidowNotifiedGoodID = goodUIDs[expRandInt(len(goodUIDs))]
		}
	}
	return []types.Event{emitExpPatchEvent(cmd, ex)}
}

func isExpPlayerMalfunctioning(state State, uid string) bool {
	if _, ok := state.Players[uid]; !ok {
		return true
	}
	return isPlayerMalfunctioning(state, uid)
}

func isWidowAliveAndActive(state State) bool {
	return isWidowActiveRaw(state)
}

func expSeatLabel(state State, uid string) string {
	p, ok := state.Players[uid]
	if !ok {
		return uid
	}
	if p.Name != "" && p.Name != "Player" {
		return fmt.Sprintf("%d号(%s)", p.SeatNumber, p.Name)
	}
	return fmt.Sprintf("%d号", p.SeatNumber)
}

// resolveNightExpPre runs BEFORE TB/BMR/SnV resolution so Preacher-disabled Minions and
// Widow permanent poison take effect BEFORE other roles resolve on the same night!
func resolveNightExpPre(state State, cmd types.CommandEnvelope) []types.Event {
	if !hasExperimentalRoles(state) {
		return nil
	}
	ex := ensureExpState(&state).Copy()
	ex.PreachedTonightID = ""
	ex.FarmerConvertedID = ""

	var events []types.Event

	// 1. Preacher: permanently disable chosen Minion (real Preacher / Philosopher / Cannibal only)
	if intent, ok := findFirstCompletedActionForRole(state, "preacher"); ok && len(intent.TargetIDs) > 0 {
		if !isExpPlayerMalfunctioning(state, intent.UserID) {
			tid := intent.TargetIDs[0]
			if target, exists := state.Players[tid]; exists {
				if r := game.GetRoleByID(target.TrueRole); r != nil && r.Type == game.RoleMinion {
					if ex.PreachedMinions == nil {
						ex.PreachedMinions = make(map[string]bool)
					}
					ex.PreachedMinions[tid] = true
					ex.PreachedTonightID = tid
				}
			}
		}
	}

	// 2. Widow: First Night selects permanent poison target; subsequent nights sustain poison while Widow lives
	if state.Phase == PhaseFirstNight {
		if intent, ok := findFirstCompletedActionForRole(state, "widow"); ok && len(intent.TargetIDs) > 0 {
			if !isExpPlayerMalfunctioning(state, intent.UserID) {
				tid := intent.TargetIDs[0]
				if _, exists := state.Players[tid]; exists {
					ex.WidowPoisonedID = tid
					events = append(events, newEvent(cmd, "player.poisoned", map[string]string{
						"user_id": tid,
					}))
				}
			}
		}
	} else if ex.WidowPoisonedID != "" && isWidowAliveAndActive(state) {
		if target, exists := state.Players[ex.WidowPoisonedID]; exists && target.Alive {
			events = append(events, newEvent(cmd, "player.poisoned", map[string]string{
				"user_id": ex.WidowPoisonedID,
			}))
		}
	}

	events = append(events, emitExpPatchEvent(cmd, ex))
	return events
}

// resolveNightExpPost runs AFTER TB/BMR/SnV demon kills so Mezepheles conversion and
// Farmer night-death replacement accurately see who died tonight.
func resolveNightExpPost(state State, cmd types.CommandEnvelope, preNightAlive map[string]bool) []types.Event {
	if !hasExperimentalRoles(state) {
		return nil
	}
	ex := ensureExpState(&state).Copy()
	var events []types.Event

	// 3. Mezepheles: convert first good player who spoke the secret word in daytime public chat
	if ex.MezephelesPendingID != "" && ex.MezephelesConvertedID == "" {
		mezAlive := false
		for uid, p := range state.Players {
			if p.TrueRole == "mezepheles" && p.Alive && !isExpPlayerMalfunctioning(state, uid) {
				mezAlive = true
				break
			}
		}
		if mezAlive {
			if target, exists := state.Players[ex.MezephelesPendingID]; exists && target.Team == "good" {
				ex.MezephelesConvertedID = ex.MezephelesPendingID
				ex.MezephelesPendingID = ""
				// Immediately update local state snapshot so Farmer below will NEVER pick this newly evil player! (E04)
				target.Team = "evil"
				state.Players[ex.MezephelesConvertedID] = target
				events = append(events, newEvent(cmd, "player.alignment.changed", map[string]string{
					"user_id": ex.MezephelesConvertedID,
					"team":    "evil",
					"reason":  "mezepheles_word",
				}))
			}
		}
	}

	// 4. Farmer: if a sober Farmer died tonight, convert 1 living Good non-Farmer player into a Farmer
	if state.Phase != PhaseFirstNight && preNightAlive != nil {
		for uid, p := range state.Players {
			if p.TrueRole == "farmer" && preNightAlive[uid] && !p.Alive && !isExpPlayerMalfunctioning(state, uid) {
				var goodCands []string
				for otherID, op := range state.Players {
					if otherID != uid && !op.IsDM && op.Alive && op.Team == "good" && op.TrueRole != "farmer" {
						goodCands = append(goodCands, otherID)
					}
				}
				if len(goodCands) > 0 {
					chosen := goodCands[expRandInt(len(goodCands))]
					ex.FarmerConvertedID = chosen
					events = append(events, newEvent(cmd, "role.changed", map[string]string{
						"user_id":   chosen,
						"role":      "farmer",
						"true_role": "farmer",
						"team":      "good",
						"reason":    "farmer_death",
					}))
				}
				break
			}
		}
	}

	events = append(events, emitExpPatchEvent(cmd, ex))
	return events
}

// buildWidowFirstNightGrimoireEvents emits the full unified Grimoire to Widow at First Night START
// BEFORE Widow chooses a poison target (official BotC rule: look at Grimoire, THEN choose poison target).
func buildWidowFirstNightGrimoireEvents(state State, cmd types.CommandEnvelope) []types.Event {
	if !hasExperimentalRoles(state) {
		return nil
	}
	ex := ensureExpState(&state).Copy()
	if ex.WidowGrimoireSent {
		return nil
	}
	for uid, p := range state.Players {
		if p.TrueRole == "widow" && p.Alive && !p.IsDM {
			ex.WidowGrimoireSent = true
			snap := buildUnifiedGrimoireJSON(state)
			return []types.Event{
				emitExpPatchEvent(cmd, ex),
				newEvent(cmd, "night.info", map[string]string{
					"user_id":   uid,
					"role_id":   "widow",
					"info_type": "grimoire",
					"content":   snap,
					"message":   "寡妇查看了完整魔典（请查看全员身份后再选择下毒目标）。",
				}),
			}
		}
	}
	return nil
}

// distributeNightInfoExp delivers private night.info events for Marionette(to Demon),
// Preacher(to Minion), Widow(Grimoire + Good alert), Mezepheles, Farmer, Balloonist, Cannibal, Amnesiac.
func distributeNightInfoExp(state State, cmd types.CommandEnvelope) []types.Event {
	if !hasExperimentalRoles(state) {
		return nil
	}
	ex := ensureExpState(&state).Copy()
	isFirstNight := state.Phase == PhaseFirstNight
	var events []types.Event
	stateDirty := false

	// 1. First Night: Demon learns who their adjacent Marionette is
	if isFirstNight && ex.MarionetteID != "" && state.DemonID != "" {
		events = append(events, newEvent(cmd, "night.info", map[string]string{
			"user_id":   state.DemonID,
			"role_id":   state.Players[state.DemonID].TrueRole,
			"info_type": "marionette",
			"message":   fmt.Sprintf("你的邻座 %s 是你的「提线木偶」（他以为自己是善良镇民，实际属于邪恶阵营）", expSeatLabel(state, ex.MarionetteID)),
		}))
	}

	// 2. Preacher notifies newly disabled Minion (once, then clear PreachedTonightID)
	if ex.PreachedTonightID != "" {
		if mp, ok := state.Players[ex.PreachedTonightID]; ok {
			events = append(events, newEvent(cmd, "night.info", map[string]string{
				"user_id":   ex.PreachedTonightID,
				"role_id":   mp.TrueRole,
				"info_type": "preached",
				"message":   "传教士今晚选中了你！从现在起你失去了爪牙能力。",
			}))
		}
		ex.PreachedTonightID = ""
		stateDirty = true
	}

	// 3. Widow First Night: fallback Grimoire (if not already sent before target selection) + Good player alert
	if isFirstNight && !ex.WidowNoticeSent {
		for uid, p := range state.Players {
			if p.TrueRole == "widow" && p.Alive {
				if !ex.WidowGrimoireSent {
					snap := buildUnifiedGrimoireJSON(state)
					events = append(events, newEvent(cmd, "night.info", map[string]string{
						"user_id":   uid,
						"role_id":   "widow",
						"info_type": "grimoire",
						"content":   snap,
						"message":   "寡妇查看了完整魔典（可在「我的」页随时回看全员身份）。你选中的目标已永久中毒。",
					}))
					ex.WidowGrimoireSent = true
				}
				if ex.WidowNotifiedGoodID != "" {
					events = append(events, newEvent(cmd, "night.info", map[string]string{
						"user_id":   ex.WidowNotifiedGoodID,
						"role_id":   state.Players[ex.WidowNotifiedGoodID].Role,
						"info_type": "widow_alert",
						"message":   "【警示】你敏锐地察觉到：本局场上存在「寡妇」！",
					}))
				}
				ex.WidowNoticeSent = true
				stateDirty = true
				break
			}
		}
	}

	// 4. Mezepheles First Night secret word + conversion notice
	if ex.MezephelesWord != "" {
		if !ex.MezephelesWordSent {
			for uid, p := range state.Players {
				if p.TrueRole == "mezepheles" && p.Alive {
					events = append(events, newEvent(cmd, "night.info", map[string]string{
						"user_id":   uid,
						"role_id":   "mezepheles",
						"info_type": "mezepheles_word",
						"content":   fmt.Sprintf(`{"word":%q}`, ex.MezephelesWord),
						"message":   fmt.Sprintf("你的灵言密语是【%s】：首位在白天公屏说出该词的善良玩家将在当晚转为邪恶阵营！", ex.MezephelesWord),
					}))
					ex.MezephelesWordSent = true
					stateDirty = true
					break
				}
			}
		}
		if ex.MezephelesConvertedID != "" && !ex.MezephelesConvertedNotified {
			if p, ok := state.Players[ex.MezephelesConvertedID]; ok && p.Team == "evil" {
				events = append(events, newEvent(cmd, "night.info", map[string]string{
					"user_id":   ex.MezephelesConvertedID,
					"role_id":   p.Role,
					"info_type": "mezepheles_converted",
					"message":   fmt.Sprintf("你在白天说出了灵言师的密语【%s】，现已转为邪恶阵营！请协助恶魔获胜。", ex.MezephelesWord),
				}))
				for uid, mez := range state.Players {
					if mez.TrueRole == "mezepheles" && !mez.IsDM {
						events = append(events, newEvent(cmd, "night.info", map[string]string{
							"user_id": uid, "role_id": "mezepheles", "info_type": "mezepheles_completed",
							"message": "灵言密语已生效。",
						}))
					}
				}
				ex.MezephelesConvertedNotified = true
				stateDirty = true
			}
		}
	}

	// 5. Newly transformed Farmer notification (deliver once, then clear FarmerConvertedID — N04)
	if ex.FarmerConvertedID != "" {
		events = append(events, newEvent(cmd, "night.info", map[string]string{
			"user_id":   ex.FarmerConvertedID,
			"role_id":   "farmer",
			"info_type": "farmer_converted",
			"message":   "由于昨夜有农夫死亡，你已变成新的「农夫」（善良镇民）！",
		}))
		ex.FarmerConvertedID = ""
		stateDirty = true
	}

	// 6. Balloonist: each night learn 1 player of a DIFFERENT character type than last night
	// Supports native Balloonist, Philosopher-Balloonist (G06), Cannibal-Balloonist (G07), and Drunk/Marionette fake Balloonist!
	for uid, p := range state.Players {
		if p.IsDM || !p.Alive {
			continue
		}
		isRealBalloonist := hasEffectiveAbility(state, uid, "balloonist")
		isFakeBalloonist := (p.TrueRole == "drunk" || p.TrueRole == "marionette") && p.Role == "balloonist"
		if isRealBalloonist || isFakeBalloonist {
			mal := isFakeBalloonist || isExpPlayerMalfunctioning(state, uid) || isVortoxActiveOnBoard(state)
			chosenID, chosenType := pickBalloonistTarget(state, uid, ex.BalloonistLastType, ex.BalloonistSeenIDs, mal)
			if chosenID != "" {
				if isRealBalloonist {
					ex.BalloonistLastType = chosenType
					ex.BalloonistSeenIDs = append(ex.BalloonistSeenIDs, chosenID)
					stateDirty = true
				}
				events = append(events, newEvent(cmd, "night.info", map[string]string{
					"user_id":   uid,
					"role_id":   "balloonist",
					"info_type": "balloonist",
					"is_false":  fmt.Sprintf("%v", mal),
					"message":   fmt.Sprintf("气球驾驶员观察到了 %s（其角色类型与你上一次看到的玩家不同）", expSeatLabel(state, chosenID)),
				}))
			}
		}
	}

	// 7. Cannibal: on Nights 2+, deliver passive info for recently executed player's role (when not already handled by Balloonist/Amnesiac/NightActions)
	if !isFirstNight && ex.CannibalLastExecRole != "" {
		for uid, p := range state.Players {
			if p.TrueRole == "cannibal" && p.Alive {
				isFalse := ex.CannibalPoisoned || isExpPlayerMalfunctioning(state, uid) || isVortoxActiveOnBoard(state)
				msg := buildCannibalNightInfo(state, uid, ex.CannibalLastExecRole, isFalse)
				if msg != "" {
					events = append(events, newEvent(cmd, "night.info", map[string]string{
						"user_id":   uid,
						"role_id":   "cannibal",
						"info_type": "cannibal",
						"is_false":  fmt.Sprintf("%v", isFalse),
						"message":   msg,
					}))
				}
			}
		}
	}

	// 8. Amnesiac: evaluate hidden preset ability each night (supports native, Philosopher-Amnesiac, Cannibal-Amnesiac, and Drunk/Marionette fake)
	if ex.AmnesiacAbilityID != "" {
		for uid, p := range state.Players {
			if p.IsDM || !p.Alive {
				continue
			}
			isRealAmn := hasEffectiveAbility(state, uid, "amnesiac")
			isFakeAmn := (p.TrueRole == "drunk" || p.TrueRole == "marionette") && p.Role == "amnesiac"
			if isRealAmn || isFakeAmn {
				isFalse := isFakeAmn || isExpPlayerMalfunctioning(state, uid) || isVortoxActiveOnBoard(state)
				msg := evaluateAmnesiacClue(state, uid, ex.AmnesiacAbilityID, isFalse)
				events = append(events, newEvent(cmd, "night.info", map[string]string{
					"user_id":   uid,
					"role_id":   "amnesiac",
					"info_type": "amnesiac",
					"is_false":  fmt.Sprintf("%v", isFalse),
					"message":   msg,
				}))
			}
		}
	}

	if stateDirty {
		events = append(events, emitExpPatchEvent(cmd, ex))
	}
	return events
}

// applyExpDuskTracking records the executed player for Cannibal at dusk.
func applyExpDuskTracking(state State, cmd types.CommandEnvelope) []types.Event {
	if !hasExperimentalRoles(state) || state.ExecutedToday == "" {
		return nil
	}
	execP, ok := state.Players[state.ExecutedToday]
	if !ok {
		return nil
	}
	ex := ensureExpState(&state).Copy()
	ex.CannibalLastExecID = execP.UserID
	ex.CannibalLastExecRole = execP.TrueRole
	ex.CannibalPoisoned = execP.Team == "evil"
	return []types.Event{emitExpPatchEvent(cmd, ex)}
}

// checkMezephelesPublicChat privately records the first living Good player who says Mezepheles' secret word in public chat.
func checkMezephelesPublicChat(state State, cmd types.CommandEnvelope, message string) []types.Event {
	if state.Exp == nil || state.Exp.MezephelesWord == "" || state.Exp.MezephelesConvertedID != "" || state.Exp.MezephelesPendingID != "" {
		return nil
	}
	p, ok := state.Players[cmd.ActorUserID]
	if !ok || p.IsDM || !p.Alive || p.Team != "good" {
		return nil
	}
	if !strings.Contains(message, state.Exp.MezephelesWord) {
		return nil
	}
	ex := state.Exp.Copy()
	ex.MezephelesPendingID = cmd.ActorUserID
	events := []types.Event{emitExpPatchEvent(cmd, ex)}
	for uid, actor := range state.Players {
		if !actor.IsDM && actor.TrueRole == "mezepheles" {
			events = append(events, newEvent(cmd, "night.info", map[string]string{
				"user_id": uid, "role_id": "mezepheles", "info_type": "mezepheles_confirm",
				"message": "已登记密语触发。",
			}))
		}
	}
	return events
}

// handleMezephelesConfirm lets Mezepheles confirm during an in-person / voice game which living player
// verbally spoke the secret word, arming night-time conversion cleanly without needing ASR.
func handleMezephelesConfirm(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if !isDaytimePhase(state.Phase) {
		return nil, nil, fmt.Errorf("灵言师只能在白天确认密语触发")
	}
	actor, ok := state.Players[cmd.ActorUserID]
	if !ok || !actor.Alive || actor.IsDM || actor.TrueRole != "mezepheles" {
		return nil, nil, fmt.Errorf("只有存活的灵言师可以使用此功能")
	}
	if state.Exp == nil || state.Exp.MezephelesWord == "" {
		return nil, nil, fmt.Errorf("当前局未配置灵言密语")
	}
	if state.Exp.MezephelesConvertedID != "" || state.Exp.MezephelesPendingID != "" {
		return nil, nil, fmt.Errorf("灵言密语转化已经登记或生效")
	}

	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	targetID := strings.TrimSpace(payload["target"])
	if targetID == "" || targetID == cmd.ActorUserID {
		return nil, nil, fmt.Errorf("请选择另一名说出密语的存活玩家")
	}
	target, exists := state.Players[targetID]
	if !exists || target.IsDM || !target.Alive {
		return nil, nil, fmt.Errorf("目标玩家必须存活")
	}

	var events []types.Event
	if !isExpPlayerMalfunctioning(state, cmd.ActorUserID) && target.Team == "good" {
		ex := state.Exp.Copy()
		ex.MezephelesPendingID = targetID
		events = append(events, emitExpPatchEvent(cmd, ex))
	}
	events = append(events, newEvent(cmd, "night.info", map[string]string{
		"user_id":   cmd.ActorUserID,
		"role_id":   "mezepheles",
		"info_type": "mezepheles_confirm",
		"message":   fmt.Sprintf("已登记 %d号玩家 说出密语【%s】（若对方为善良玩家且能力生效，将于今晚转为邪恶阵营）。", target.SeatNumber, state.Exp.MezephelesWord),
	}))
	return events, acceptedResult(cmd.CommandID), nil
}

// handleAmnesiacGuess allows the Amnesiac to privately guess their hidden ability once per day.
func handleAmnesiacGuess(state State, cmd types.CommandEnvelope) ([]types.Event, *types.CommandResult, error) {
	if state.Phase != PhaseDay && state.Phase != PhaseNomination {
		return nil, nil, fmt.Errorf("失忆者只能在白天私下猜测自己的能力")
	}
	p, ok := state.Players[cmd.ActorUserID]
	if !ok || !p.Alive || !hasEffectiveAbility(state, cmd.ActorUserID, "amnesiac") {
		return nil, nil, fmt.Errorf("只有存活的失忆者可以使用此功能")
	}
	ex := ensureExpState(&state).Copy()
	if ex.AmnesiacAbilityID == "" {
		preset := amnesiacPresets[expRandInt(len(amnesiacPresets))]
		ex.AmnesiacAbilityID = preset.ID
		ex.AmnesiacAbilityDesc = preset.Desc
		ex.AmnesiacKeywords = append([]string(nil), preset.Keywords...)
	}
	if ex.AmnesiacLastGuessDay == state.DayCount {
		return nil, nil, fmt.Errorf("你今天已经向说书人猜测过一次能力了，请明天再试")
	}
	var payload map[string]string
	_ = json.Unmarshal(cmd.Payload, &payload)
	guess := strings.TrimSpace(payload["guess"])
	if guess == "" {
		return nil, nil, fmt.Errorf("请输入你的能力猜测")
	}

	hits := 0
	for _, kw := range ex.AmnesiacKeywords {
		if kw != "" && strings.Contains(guess, kw) {
			hits++
		}
	}
	rating := "【极冷】方向还差得比较远，再结合每晚收到的数字仔细想想。"
	if hits >= 2 {
		rating = fmt.Sprintf("【完全命中！】你的能力正是：%s", ex.AmnesiacAbilityDesc)
	} else if hits == 1 {
		rating = "【温热】你已经摸到了关键方向！试着把触发对象或条件说得更具体一些。"
	}

	ex.AmnesiacLastGuessDay = state.DayCount
	events := []types.Event{
		emitExpPatchEvent(cmd, ex),
		newEvent(cmd, "night.info", map[string]string{
			"user_id":   cmd.ActorUserID,
			"role_id":   "amnesiac",
			"info_type": "amnesiac_guess",
			"message":   fmt.Sprintf("你猜测「%s」→ 说书人回复：%s", guess, rating),
		}),
	}
	return events, acceptedResult(cmd.CommandID), nil
}

func isVortoxActiveOnBoard(state State) bool {
	for uid, p := range state.Players {
		if p.TrueRole == "vortox" && p.Alive && !p.IsPoisoned && !isBMRMalfunctioning(state, uid) {
			return true
		}
	}
	return false
}

func pickBalloonistTarget(state State, selfID, lastType string, seen []string, mal bool) (string, string) {
	seenSet := make(map[string]bool, len(seen))
	for _, s := range seen {
		seenSet[s] = true
	}
	type cand struct {
		uid      string
		roleType string
	}
	var preferred, secondary, fallback []cand
	for uid, p := range state.Players {
		if uid == selfID || p.IsDM {
			continue
		}
		rt := "townsfolk"
		if r := game.GetRoleByID(p.TrueRole); r != nil {
			rt = string(r.Type)
		}
		entry := cand{uid, rt}
		if mal {
			// When poisoned/drunk/Vortox on nights 2+ (lastType != ""), intentionally pick a player
			// of the SAME character type so Balloonist's different-type rule is genuinely violated!
			if lastType != "" && rt == lastType {
				if !seenSet[uid] {
					preferred = append(preferred, entry)
				} else {
					secondary = append(secondary, entry)
				}
			} else {
				fallback = append(fallback, entry)
			}
			continue
		}
		if rt != lastType {
			if !seenSet[uid] {
				preferred = append(preferred, entry)
			} else {
				fallback = append(fallback, entry)
			}
		}
	}
	pool := preferred
	if len(pool) == 0 {
		pool = secondary
	}
	if len(pool) == 0 {
		pool = fallback
	}
	if len(pool) == 0 {
		return "", ""
	}
	pick := pool[expRandInt(len(pool))]
	return pick.uid, pick.roleType
}

func buildCannibalNightInfo(state State, cannibalUID, absorbedRole string, isFalse bool) string {
	// Roles whose abilities are natively executed via NightActions or dedicated distributors
	// (Balloonist, Amnesiac, Dreamer, Fortune Teller, Seamstress, Chambermaid, Flowergirl, Town Crier,
	// Oracle, Mathematician, Monk, Gambler, Exorcist, Sailor, Innkeeper, Snake Charmer, etc.)
	// should NOT receive a second fabricated summary here.
	// Passive/non-info roles (Soldier, Mayor, Virgin, Slayer, Farmer, Fool, Tea Lady, etc.) produce no night info.
	evilDead := 0
	for _, p := range state.Players {
		if !p.IsDM && p.Team == "evil" && !p.Alive {
			evilDead++
		}
	}
	switch absorbedRole {
	case "empath":
		val := countAdjacentEvilForUser(state, cannibalUID)
		if isFalse {
			val = pickFalseIntInRange(val, 0, 2)
		}
		return fmt.Sprintf("食人族继承了共情者的能力，今晚得知存活邻座中有 %d 名邪恶玩家", val)
	case "chef":
		val := computeChefAdjacentEvilPairs(state)
		if isFalse {
			hi := val + 1
			if hi < 2 {
				hi = 2
			}
			val = pickFalseIntInRange(val, 0, hi)
		}
		return fmt.Sprintf("食人族继承了厨师的能力，今晚得知全场共有 %d 对相邻的邪恶玩家", val)
	case "clockmaker":
		val := computeDemonToMinionDistance(state)
		if isFalse {
			maxD := len(state.SeatOrder) / 2
			if maxD < 2 {
				maxD = 2
			}
			val = pickFalseIntInRange(val, 1, maxD)
		}
		return fmt.Sprintf("食人族继承了钟表匠的能力，今晚得知恶魔与最近爪牙之间的距离为 %d 步", val)
	case "oracle":
		val := evilDead
		if isFalse {
			lo := val - 1
			if lo < 0 {
				lo = 0
			}
			val = pickFalseIntInRange(val, lo, val+1)
		}
		return fmt.Sprintf("食人族继承了神谕者的能力，今晚得知已死亡的邪恶玩家数为 %d", val)
	case "undertaker":
		if state.Exp != nil && state.Exp.CannibalLastExecID != "" {
			rName := roleNameCN(absorbedRole)
			if isFalse {
				rName = roleNameCN(pickRandomEditionRoleExcluding(state.Edition, absorbedRole))
			}
			return fmt.Sprintf("食人族继承了送葬者的能力，感应到昨日被处决者似为【%s】", rName)
		}
	case "washerwoman", "librarian", "investigator":
		// One-shot First Night info roles inherited by Cannibal: provide a truthful (or falsified) seat pair clue
		targetType := game.RoleTownsfolk
		typeCN := "镇民"
		if absorbedRole == "librarian" {
			targetType = game.RoleOutsider
			typeCN = "外来者"
		} else if absorbedRole == "investigator" {
			targetType = game.RoleMinion
			typeCN = "爪牙"
		}
		if isFalse {
			fakeRoleID := pickRandomEditionRoleByType(state.Edition, game.EditionTroubleBrewing, targetType, absorbedRole)
			if fakeRoleID != "" {
				var cands []string
				for uid, pl := range state.Players {
					if uid == cannibalUID || pl.IsDM || pl.TrueRole == fakeRoleID {
						continue
					}
					cands = append(cands, uid)
				}
				if len(cands) >= 2 {
					shuffleStringSlice(cands)
					return fmt.Sprintf("食人族继承了首夜查验能力，感应到 %s 或 %s 中有一人是【%s】（%s）",
						expSeatLabel(state, cands[0]), expSeatLabel(state, cands[1]), roleNameCN(fakeRoleID), typeCN)
				}
			}
			return ""
		}
		var matches, others []string
		for uid, pl := range state.Players {
			if uid == cannibalUID || pl.IsDM {
				continue
			}
			r := game.GetRoleByID(pl.TrueRole)
			if r != nil && r.Type == targetType {
				matches = append(matches, uid)
			} else {
				others = append(others, uid)
			}
		}
		if len(matches) > 0 && len(others) > 0 {
			matchUID := matches[expRandInt(len(matches))]
			otherUID := others[expRandInt(len(others))]
			pA, pB := matchUID, otherUID
			if expRandInt(2) == 1 {
				pA, pB = pB, pA
			}
			return fmt.Sprintf("食人族继承了首夜查验能力，感应到 %s 或 %s 中有一人是【%s】（%s）",
				expSeatLabel(state, pA), expSeatLabel(state, pB), roleNameCN(state.Players[matchUID].TrueRole), typeCN)
		}
	default:
		// Official BotC Cannibal rule (M-06): when poisoned by eating an Evil player,
		// deliver plausible false info mimicking a normal Good info role — NEVER reveal "evil aura" or poisoning!
		if isFalse && state.Exp != nil && state.Exp.CannibalPoisoned {
			fakeVal := pickFalseIntInRange(countAdjacentEvilForUser(state, cannibalUID), 0, 2)
			return fmt.Sprintf("食人族继承了共情者的能力，今晚得知存活邻座中有 %d 名邪恶玩家", fakeVal)
		}
		return ""
	}
	return ""
}

func countAdjacentEvilForUser(state State, uid string) int {
	n := len(state.SeatOrder)
	if n < 3 {
		return 0
	}
	idx := -1
	for i, id := range state.SeatOrder {
		if id == uid {
			idx = i
			break
		}
	}
	if idx < 0 {
		return 0
	}
	count := 0
	for _, step := range []int{-1, 1} {
		for k := 1; k < n; k++ {
			cand := state.SeatOrder[(idx+step*k+n*2)%n]
			if p, ok := state.Players[cand]; ok && !p.IsDM && p.Alive {
				if p.Team == "evil" {
					count++
				}
				break
			}
		}
	}
	return count
}

func evaluateAmnesiacClue(state State, uid, abilityID string, isFalse bool) string {
	switch abilityID {
	case "even_seat_evil":
		cnt := 0
		for _, p := range state.Players {
			if !p.IsDM && p.SeatNumber%2 == 0 && p.Team == "evil" {
				cnt++
			}
		}
		if isFalse {
			hi := cnt + 1
			if hi < 2 {
				hi = 2
			}
			cnt = pickFalseIntInRange(cnt, 0, hi)
		}
		return fmt.Sprintf("【失忆者神秘线索】今晚你脑海中浮现出数字：%d", cnt)
	case "alive_outsiders":
		cnt := 0
		for _, p := range state.Players {
			if !p.IsDM && p.Alive {
				if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleOutsider {
					cnt++
				}
			}
		}
		if isFalse {
			hi := cnt + 1
			if hi < 2 {
				hi = 2
			}
			cnt = pickFalseIntInRange(cnt, 0, hi)
		}
		return fmt.Sprintf("【失忆者神秘线索】今晚你脑海中浮现出数字：%d", cnt)
	case "alive_townsfolk":
		cnt := 0
		for _, p := range state.Players {
			if !p.IsDM && p.Alive {
				if r := game.GetRoleByID(p.TrueRole); r != nil && r.Type == game.RoleTownsfolk {
					cnt++
				}
			}
		}
		if isFalse {
			lo := cnt - 1
			if lo < 0 {
				lo = 0
			}
			cnt = pickFalseIntInRange(cnt, lo, cnt+1)
		}
		return fmt.Sprintf("【失忆者神秘线索】今晚你脑海中浮现出数字：%d", cnt)
	case "evil_pairs":
		pairs := 0
		n := len(state.SeatOrder)
		for i := 0; i < n; i++ {
			a := state.Players[state.SeatOrder[i]]
			b := state.Players[state.SeatOrder[(i+1)%n]]
			if !a.IsDM && !b.IsDM && a.Team == "evil" && b.Team == "evil" {
				pairs++
			}
		}
		if isFalse {
			hi := pairs + 1
			if hi < 2 {
				hi = 2
			}
			pairs = pickFalseIntInRange(pairs, 0, hi)
		}
		return fmt.Sprintf("【失忆者神秘线索】今晚你脑海中浮现出数字：%d", pairs)
	case "neighbor_evil":
		cnt := countAdjacentEvilForUser(state, uid)
		if isFalse {
			cnt = pickFalseIntInRange(cnt, 0, 2)
		}
		return fmt.Sprintf("【失忆者神秘线索】今晚你脑海中浮现出数字：%d", cnt)
	default: // demon_seat_parity
		isEven := false
		if dp, ok := state.Players[state.DemonID]; ok {
			isEven = dp.SeatNumber%2 == 0
		}
		if isFalse {
			isEven = !isEven
		}
		word := "奇"
		if isEven {
			word = "偶"
		}
		return fmt.Sprintf("【失忆者神秘线索】今晚你脑海中浮现出字样：「%s」", word)
	}
}

func buildGrimoireSummaryForWidow(state State) string {
	return buildUnifiedGrimoireJSON(state)
}
