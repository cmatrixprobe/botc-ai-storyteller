// Package bot 单个 Bot 玩家逻辑，性格驱动的自动决策
//
// [IN]  internal/types（Event 与 CommandEnvelope 类型）
// [OUT] api（Bot 管理端点）
// [POS] Bot 个体行为实现，根据性格参数自动参与游戏

package bot

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/types"
)

// Personality defines a bot's decision-making style.
type Personality string

const (
	PersonalityAggressive Personality = "aggressive" // Nominates often, votes yes frequently
	PersonalityCautious   Personality = "cautious"   // Rarely nominates, careful voter
	PersonalityRandom     Personality = "random"     // 50/50 on most decisions
	PersonalitySmart      Personality = "smart"      // Uses role info to make better decisions
)

var (
	botDefenseDelayMinMs    = 1000
	botDefenseDelayMaxMs    = 3000
	botNominationDelayMinMs = 3000
	botNominationDelayMaxMs = 8000
	botVoteDelayMinMs       = 800
	botVoteDelayMaxMs       = 1800
	botRandomChance         = randomChance
)

// BotConfig configures a bot player.
type BotConfig struct {
	UserID      string
	Name        string
	Personality Personality
	Logger      *slog.Logger
}

// Bot represents a bot player in a game.
type Bot struct {
	mu          sync.RWMutex
	userID      string
	name        string
	personality Personality
	logger      *slog.Logger
	dispatcher  CommandDispatcher
	roomID      string

	// Game knowledge
	role         string
	trueRole     string
	team         string
	alive        bool
	hasGhostVote bool
	demonID      string
	teammates    []string
	bluffs       []string
	phase        string
	dayCount     int
	hasVoted     bool
	voteActive   bool
	voteRound    int

	// Lifecycle cancellation for proxy removal / kick / room destroy
	ctx    context.Context
	cancel context.CancelFunc

	// Current nomination context (stored on nomination.created, used on defense.ended)
	lastNominator string
	lastNominee   string
	lastVoteOrder []string // sequential user_id order from vote_order seats
	knownPlayers  map[string]knownPlayer
}

type knownPlayer struct {
	Alive bool
}

// CommandDispatcher sends commands to the game engine.
type CommandDispatcher interface {
	DispatchAsync(cmd types.CommandEnvelope) error
}

// NewBot creates a new bot player.
func NewBot(cfg BotConfig) *Bot {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Personality == "" {
		cfg.Personality = PersonalityRandom
	}
	bCtx, bCancel := context.WithCancel(context.Background())
	return &Bot{
		userID:       cfg.UserID,
		name:         cfg.Name,
		personality:  cfg.Personality,
		logger:       cfg.Logger,
		alive:        true,
		ctx:          bCtx,
		cancel:       bCancel,
		hasGhostVote: true,
		knownPlayers: map[string]knownPlayer{
			cfg.UserID: {Alive: true},
		},
	}
}

// UserID returns the bot's user ID.
func (b *Bot) UserID() string { return b.userID }

// Name returns the bot's display name.
func (b *Bot) Name() string { return b.name }

// SetDispatcher sets the command dispatcher for the bot.
func (b *Bot) SetDispatcher(d CommandDispatcher, roomID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dispatcher = d
	b.roomID = roomID
}

// Stop cancels all pending asynchronous timers and loops belonging to this bot.
func (b *Bot) Stop() {
	if b.cancel != nil {
		b.cancel()
	}
}

func (b *Bot) scopedCtx(parent context.Context) context.Context {
	if b.ctx == nil {
		return parent
	}
	if parent == nil || parent.Done() == nil {
		return b.ctx
	}
	merged, cancel := context.WithCancel(b.ctx)
	stop := context.AfterFunc(parent, cancel)
	go func() {
		<-merged.Done()
		stop()
	}()
	return merged
}

// OnEvent processes a game event and may take action in response.
func (b *Bot) OnEvent(ctx context.Context, ev types.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()

	var payload map[string]string
	_ = json.Unmarshal(ev.Payload, &payload)
	if payload == nil {
		payload = map[string]string{}
	}

	switch ev.EventType {
	case "player.joined":
		b.knownPlayers[ev.ActorUserID] = knownPlayer{Alive: true}

	case "player.left":
		leftUID := payload["user_id"]
		if leftUID == "" {
			leftUID = ev.ActorUserID
		}
		delete(b.knownPlayers, leftUID)

	case "room.reset":
		b.role = ""
		b.trueRole = ""
		b.team = ""
		b.alive = true
		b.hasGhostVote = true
		b.demonID = ""
		b.teammates = nil
		b.bluffs = nil
		b.phase = "lobby"
		b.dayCount = 0
		b.hasVoted = false
		b.voteActive = false
		b.voteRound++
		b.lastNominator = ""
		b.lastNominee = ""
		b.lastVoteOrder = nil
		for uid, kp := range b.knownPlayers {
			kp.Alive = true
			b.knownPlayers[uid] = kp
		}

	case "role.assigned":
		if payload["user_id"] == b.userID {
			b.role = payload["role"]
			b.trueRole = payload["true_role"]
			b.team = payload["team"]
			b.logger.Info("bot assigned role", "bot", b.name, "role", b.role, "team", b.team)
		}

	case "bluffs.assigned":
		if b.trueRole == "imp" {
			var bluffs []string
			_ = json.Unmarshal([]byte(payload["bluffs"]), &bluffs)
			b.bluffs = bluffs
		}

	case "phase.day":
		b.phase = "day"
		b.dayCount++
		b.hasVoted = false
		b.lastNominator = ""
		b.lastNominee = ""
		// Maybe chat after a delay
		go b.maybeChatAfterDelay(b.scopedCtx(ctx))

	case "phase.nomination":
		b.phase = "nomination"
		// Maybe nominate after a delay
		go b.maybeNominateAfterDelay(b.scopedCtx(ctx))

	case "team.recognition":
		if payload["user_id"] == b.userID {
			if payload["demon_id"] != "" {
				b.demonID = payload["demon_id"]
			}
			var minions []string
			if err := json.Unmarshal([]byte(payload["minion_ids"]), &minions); err == nil {
				b.teammates = minions
			}
		}

	case "nomination.created":
		// Store nomination context for defense + later voting.
		b.hasVoted = false
		b.lastNominator = payload["nominator_user_id"]
		b.lastNominee = payload["nominee"]
		if b.userID == b.lastNominator {
			go b.maybeEndDefenseAfterDelay(b.scopedCtx(ctx))
		}

	case "defense.progress":
		// After the nominator ends, the nominee should end next.
		if b.lastNominee != "" && b.lastNominee != b.lastNominator &&
			payload["user_id"] == b.lastNominator && b.userID == b.lastNominee {
			go b.maybeEndDefenseAfterDelay(b.scopedCtx(ctx))
		}

	case "defense.ended":
		// Now voting phase starts — try to vote after delay
		nominee := b.lastNominee
		b.voteActive = true
		b.voteRound++
		round := b.voteRound
		go b.maybeVoteAfterDelay(b.scopedCtx(ctx), nominee, round)

	case "nomination.resolved":
		b.voteActive = false
		b.lastNominator = ""
		b.lastNominee = ""

	case "vote.cast":
		// Track our own vote result (and ghost vote consumption) from server confirmation
		if payload["voter_user_id"] == b.userID || ev.ActorUserID == b.userID {
			b.hasVoted = true
			if !b.alive && payload["vote"] == "yes" {
				b.hasGhostVote = false
			}
		}

	case "phase.night", "phase.first_night":
		b.phase = "night"
		b.voteActive = false
		// Bots now wait for night.action.prompt to act sequentially

	case "night.action.prompt":
		if payload["user_id"] == b.userID {
			go b.handleNightActionPrompt(b.scopedCtx(ctx), payload)
		}

	case "player.died", "player.executed":
		if deadUserID := payload["user_id"]; deadUserID != "" {
			player := b.knownPlayers[deadUserID]
			player.Alive = false
			b.knownPlayers[deadUserID] = player
		}
		if payload["user_id"] == b.userID {
			b.alive = false
			b.logger.Info("bot died", "bot", b.name, "cause", payload["cause"])
		}

	case "game.ended":
		b.voteActive = false
		b.logger.Info("game ended", "bot", b.name, "winner", payload["winner"])
	}
}

func (b *Bot) handleNightActionPrompt(ctx context.Context, payload map[string]string) {
	delay := randomDuration(1000, 3000)
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return
	}

	b.mu.RLock()
	dispatcher := b.dispatcher
	roomID := b.roomID
	roleID := payload["role_id"]
	if roleID == "" {
		roleID = b.role
	}
	actionType := payload["action_type"]
	chosenTargets, chosenRole := b.selectNightTargetsAndRoleLocked(actionType, roleID)
	b.mu.RUnlock()

	if dispatcher == nil {
		return
	}

	targetsBytes, _ := json.Marshal(chosenTargets)
	payloadMap := map[string]string{
		"targets": string(targetsBytes),
	}
	if chosenRole != "" {
		payloadMap["target_role"] = chosenRole
	}
	cmdPayload, _ := json.Marshal(payloadMap)
	cmdID := fmt.Sprintf("bot-%s-ability-%d", b.userID, time.Now().UnixNano())
	err := dispatcher.DispatchAsync(types.CommandEnvelope{
		CommandID:      cmdID,
		IdempotencyKey: cmdID,
		RoomID:         roomID,
		Type:           "ability.use",
		ActorUserID:    b.userID,
		Payload:        cmdPayload,
	})
	if err != nil {
		b.logger.Warn("bot night action failed", "bot", b.name, "error", err)
	}
}

func (b *Bot) selectNightTargetsAndRoleLocked(actionType, roleID string) ([]string, string) {
	bmrRolePool := []string{
		"grandmother", "sailor", "chambermaid", "exorcist", "innkeeper",
		"gambler", "gossip", "courtier", "professor", "minstrel", "tealady",
		"pacifist", "fool", "goon", "lunatic", "tinker", "moonchild",
		"godfather", "devilsadvocate", "assassin", "mastermind",
		"zombuul", "pukka", "shabaloth", "po",
	}
	snvGoodRolePool := []string{
		"clockmaker", "dreamer", "snakecharmer", "mathematician", "flowergirl",
		"towncrier", "oracle", "savant", "seamstress", "philosopher",
		"artist", "juggler", "sage", "mutant", "sweetheart", "barber", "klutz",
	}

	if actionType == "select_role" {
		if randomChance(50) {
			return []string{}, ""
		}
		if roleID == "philosopher" {
			return []string{}, snvGoodRolePool[randomInt(len(snvGoodRolePool))]
		}
		return []string{}, bmrRolePool[randomInt(len(bmrRolePool))]
	}

	if actionType != "select_one" && actionType != "select_two" &&
		actionType != "select_three" && actionType != "select_dead" &&
		actionType != "select_one_and_role" {
		return []string{}, ""
	}

	var others, allAlive, allDead []string
	evilSet := make(map[string]bool)
	if b.demonID != "" {
		evilSet[b.demonID] = true
	}
	for _, tid := range b.teammates {
		evilSet[tid] = true
	}
	for uid, p := range b.knownPlayers {
		if !p.Alive {
			allDead = append(allDead, uid)
			continue
		}
		allAlive = append(allAlive, uid)
		if uid != b.userID {
			others = append(others, uid)
		}
	}

	if actionType == "select_dead" {
		if len(allDead) == 0 {
			return []string{}, ""
		}
		return []string{allDead[randomInt(len(allDead))]}, ""
	}

	if actionType == "select_one_and_role" {
		if len(others) == 0 {
			return []string{}, ""
		}
		if roleID == "cerenovus" || roleID == "pithag" {
			return []string{others[randomInt(len(others))]}, snvGoodRolePool[randomInt(len(snvGoodRolePool))]
		}
		return []string{others[randomInt(len(others))]}, bmrRolePool[randomInt(len(bmrRolePool))]
	}

	pickN := func(pool []string, n int) []string {
		if len(pool) == 0 {
			return []string{}
		}
		cp := append([]string(nil), pool...)
		for i := len(cp) - 1; i > 0; i-- {
			j := randomInt(i + 1)
			cp[i], cp[j] = cp[j], cp[i]
		}
		if n > len(cp) {
			n = len(cp)
		}
		return cp[:n]
	}

	isEvilAttacker := roleID == "imp" || roleID == "poisoner" || roleID == "pukka" ||
		roleID == "zombuul" || roleID == "shabaloth" || roleID == "po" || roleID == "assassin" || roleID == "godfather" ||
		roleID == "fanggu" || roleID == "vigormortis" || roleID == "nodashii" || roleID == "vortox" || roleID == "witch"

	pool := others
	if isEvilAttacker && len(evilSet) > 0 {
		var goodTargets []string
		for _, uid := range others {
			if !evilSet[uid] {
				goodTargets = append(goodTargets, uid)
			}
		}
		if len(goodTargets) > 0 {
			pool = goodTargets
		}
	}

	switch actionType {
	case "select_one":
		// Po occasionally skips to charge for 3 attacks next night
		if roleID == "po" && randomChance(30) {
			return []string{}, ""
		}
		return pickN(pool, 1), ""
	case "select_two":
		if roleID == "fortuneteller" {
			return pickN(allAlive, 2), ""
		}
		return pickN(pool, 2), ""
	case "select_three":
		return pickN(pool, 3), ""
	}
	return []string{}, ""
}

func (b *Bot) maybeChatAfterDelay(ctx context.Context) {
	delay := randomDuration(2000, 5000)
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return
	}

	b.mu.RLock()
	alive := b.alive
	dispatcher := b.dispatcher
	roomID := b.roomID
	b.mu.RUnlock()

	if !alive || dispatcher == nil {
		return
	}

	msg := b.generateChat()
	if msg == "" {
		return
	}

	payload, _ := json.Marshal(map[string]string{
		"message": msg,
		"from":    b.name,
	})
	cmdID := fmt.Sprintf("bot-%s-chat-%d", b.userID, time.Now().UnixNano())
	_ = dispatcher.DispatchAsync(types.CommandEnvelope{
		CommandID:      cmdID,
		IdempotencyKey: cmdID,
		RoomID:         roomID,
		Type:           "public_chat",
		ActorUserID:    b.userID,
		Payload:        payload,
	})
}

func (b *Bot) maybeEndDefenseAfterDelay(ctx context.Context) {
	delay := randomDuration(botDefenseDelayMinMs, botDefenseDelayMaxMs)
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return
	}

	b.mu.RLock()
	dispatcher := b.dispatcher
	roomID := b.roomID
	userID := b.userID
	b.mu.RUnlock()

	if dispatcher == nil {
		return
	}

	cmdPayload, _ := json.Marshal(map[string]string{})
	cmdID := fmt.Sprintf("bot-%s-end-defense-%d", userID, time.Now().UnixNano())
	err := dispatcher.DispatchAsync(types.CommandEnvelope{
		CommandID:      cmdID,
		IdempotencyKey: cmdID,
		RoomID:         roomID,
		Type:           "end_defense",
		ActorUserID:    userID,
		Payload:        cmdPayload,
	})
	if err != nil {
		b.logger.Warn("bot end defense failed", "bot", b.name, "error", err)
	}
}

func (b *Bot) maybeNominateAfterDelay(ctx context.Context) {
	delay := randomDuration(botNominationDelayMinMs, botNominationDelayMaxMs)
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return
	}

	b.mu.RLock()
	alive := b.alive
	dispatcher := b.dispatcher
	personality := b.personality
	roomID := b.roomID
	targets := b.nominationTargetsLocked()
	b.mu.RUnlock()

	if !alive || dispatcher == nil || len(targets) == 0 {
		return
	}

	// Decide whether to nominate based on personality
	shouldNominate := false
	switch personality {
	case PersonalityAggressive:
		shouldNominate = botRandomChance(70)
	case PersonalityCautious:
		shouldNominate = botRandomChance(20)
	case PersonalityRandom:
		shouldNominate = botRandomChance(40)
	case PersonalitySmart:
		shouldNominate = botRandomChance(50)
	}

	if !shouldNominate {
		return
	}

	nominee := targets[randomInt(len(targets))]
	cmdPayload, _ := json.Marshal(map[string]string{
		"nominee": nominee,
	})
	cmdID := fmt.Sprintf("bot-%s-nominate-%d", b.userID, time.Now().UnixNano())
	if err := dispatcher.DispatchAsync(types.CommandEnvelope{
		CommandID:      cmdID,
		IdempotencyKey: cmdID,
		RoomID:         roomID,
		Type:           "nominate",
		ActorUserID:    b.userID,
		Payload:        cmdPayload,
	}); err != nil {
		b.logger.Warn("bot nomination failed", "bot", b.name, "error", err)
	}
}

func (b *Bot) maybeVoteAfterDelay(ctx context.Context, nominee string, round int) {
	// Sequential voting: keep polling cleanly while this nomination's voting round is active.
	// Supports both alive bots and dead bots with an unused ghost vote (otherwise sequential voting deadlocks!).
	for attempt := 0; attempt < 300; attempt++ {
		delay := randomDuration(botVoteDelayMinMs, botVoteDelayMaxMs)
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return
		}

		b.mu.RLock()
		alive := b.alive
		hasGhostVote := b.hasGhostVote
		dispatcher := b.dispatcher
		roomID := b.roomID
		team := b.team
		personality := b.personality
		hasVoted := b.hasVoted
		voteActive := b.voteActive && b.voteRound == round
		b.mu.RUnlock()

		if !voteActive || (!alive && !hasGhostVote) || dispatcher == nil || hasVoted {
			return
		}

		// Decide vote: dead bots conserve their one-time ghost vote more often,
		// but MUST still submit either "yes" or "no" when it's their turn.
		voteYes := false
		if alive {
			voteYes = b.decideVote(personality, team, nominee)
		} else {
			voteYes = randomChance(25)
		}

		voteStr := "no"
		if voteYes {
			voteStr = "yes"
		}

		payload, _ := json.Marshal(map[string]string{
			"vote": voteStr,
		})
		cmdID := fmt.Sprintf("bot-%s-vote-%d", b.userID, time.Now().UnixNano())
		err := dispatcher.DispatchAsync(types.CommandEnvelope{
			CommandID:      cmdID,
			IdempotencyKey: cmdID,
			RoomID:         roomID,
			Type:           "vote",
			ActorUserID:    b.userID,
			Payload:        payload,
		})

		if err == nil {
			// Vote accepted — hasVoted will be set by vote.cast event handler
			return
		}

		// Butler restriction: if voting "yes" was rejected because master hasn't voted yes, immediately vote "no".
		if voteStr == "yes" && strings.Contains(strings.ToLower(err.Error()), "butler") {
			noPayload, _ := json.Marshal(map[string]string{"vote": "no"})
			noCmdID := fmt.Sprintf("bot-%s-vote-no-%d", b.userID, time.Now().UnixNano())
			if noErr := dispatcher.DispatchAsync(types.CommandEnvelope{
				CommandID:      noCmdID,
				IdempotencyKey: noCmdID,
				RoomID:         roomID,
				Type:           "vote",
				ActorUserID:    b.userID,
				Payload:        noPayload,
			}); noErr == nil {
				return
			}
		}

		// Stop if nomination ended or we already voted / no ghost vote left
		errLower := strings.ToLower(err.Error())
		if strings.Contains(errLower, "already voted") ||
			strings.Contains(errLower, "no active nomination") ||
			strings.Contains(errLower, "not in voting phase") ||
			strings.Contains(errLower, "no ghost vote") ||
			strings.Contains(errLower, "game already ended") {
			return
		}

		// Vote rejected (not our turn yet in sequential voting) — retry
		b.logger.Debug("bot vote rejected, will retry",
			"bot", b.name, "attempt", attempt+1, "error", err)
	}
}

func (b *Bot) nominationTargetsLocked() []string {
	targets := make([]string, 0, len(b.knownPlayers))
	for userID, player := range b.knownPlayers {
		if userID == b.userID || !player.Alive {
			continue
		}
		targets = append(targets, userID)
	}
	return targets
}

func (b *Bot) decideVote(personality Personality, team, nominee string) bool {
	if b.cancel != nil {
		// keep context valid when reusing helper
	}
	b.mu.RLock()
	demonID := b.demonID
	b.mu.RUnlock()
	switch personality {
	case PersonalityAggressive:
		return randomChance(65)
	case PersonalityCautious:
		return randomChance(30)
	case PersonalityRandom:
		return randomChance(50)
	case PersonalitySmart:
		if team == "evil" && nominee == demonID {
			return false
		} else if team == "evil" {
			return randomChance(60)
		}
		return randomChance(45)
	default:
		return randomChance(50)
	}
}

func (b *Bot) generateChat() string {
	b.mu.RLock()
	personality := b.personality
	team := b.team
	dayCount := b.dayCount
	b.mu.RUnlock()

	if dayCount <= 1 {
		// First day: introductions
		msgs := []string{
			fmt.Sprintf("大家好，我是%s。", b.name),
			fmt.Sprintf("你们好！我是%s，请多关照。", b.name),
			fmt.Sprintf("我是%s，我们来找出恶魔吧！", b.name),
		}
		return msgs[randomInt(len(msgs))]
	}

	switch personality {
	case PersonalityAggressive:
		if team == "evil" {
			msgs := []string{
				"我觉得有人在说谎！",
				"我们得赶快投票处决可疑的人。",
				"信息对不上，一定有人是邪恶的！",
			}
			return msgs[randomInt(len(msgs))]
		}
		msgs := []string{
			"我们需要更果断地行动！",
			"赶快提名投票吧！",
			"不能再犹豫了！",
		}
		return msgs[randomInt(len(msgs))]
	case PersonalityCautious:
		msgs := []string{
			"我们还需要更多信息再做决定。",
			"别急，先分析一下局势。",
			"大家冷静一下，仔细想想。",
		}
		return msgs[randomInt(len(msgs))]
	default:
		msgs := []string{
			"嗯...让我想想。",
			"有什么新的线索吗？",
			"大家怎么看？",
		}
		return msgs[randomInt(len(msgs))]
	}
}

// randomChance returns true with the given probability (0-100).
func randomChance(percent int) bool {
	n, err := rand.Int(rand.Reader, big.NewInt(100))
	if err != nil {
		return false
	}
	return n.Int64() < int64(percent)
}

// randomInt returns a random int in [0, n).
func randomInt(n int) int {
	if n <= 0 {
		return 0
	}
	nBig, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(nBig.Int64())
}

// randomDuration returns a random duration between min and max milliseconds.
func randomDuration(minMs, maxMs int) time.Duration {
	rangeMs := maxMs - minMs
	if rangeMs <= 0 {
		return time.Duration(minMs) * time.Millisecond
	}
	extra := randomInt(rangeMs)
	return time.Duration(minMs+extra) * time.Millisecond
}
