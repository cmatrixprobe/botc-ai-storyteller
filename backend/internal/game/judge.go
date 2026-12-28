// Package game AI 说书人动态平衡裁决接口与数据结构
//
// 将《暗流涌动》中 5 类说书人主观平衡裁决点抽象为 StorytellerJudge 接口：
//   1. 开局布置（占卜师天敌、恶魔 3 伪装、间谍表观角色、酒鬼假扮角色）
//   2. 醉酒/中毒信息位定制假信息
//   3. 陌客（Recluse）动态误判
//   4. 间谍（Spy）动态误判
//   5. 镇长（Mayor）被刀弹刀目标
//
// 当未配置 AI 或调用超时/返回非法值时，调用方自动降级为安全的规则随机逻辑。
package game

import "context"

// BoardPlayer describes one seated player in the full Grimoire snapshot sent to the Storyteller judge.
type BoardPlayer struct {
	UserID        string `json:"user_id"`
	SeatNumber    int    `json:"seat_number"`
	Name          string `json:"name,omitempty"`
	TrueRole      string `json:"true_role"`
	PerceivedRole string `json:"perceived_role"`
	Team          string `json:"team"`
	Alive         bool   `json:"alive"`
	IsPoisoned    bool   `json:"is_poisoned"`
	IsDrunk       bool   `json:"is_drunk"`
	IsProtected   bool   `json:"is_protected"`
}

// BoardSnapshot summarizes the complete Grimoire state for Storyteller balancing decisions.
type BoardSnapshot struct {
	NightNumber   int           `json:"night_number"`
	DayNumber     int           `json:"day_number"`
	AliveGood     int           `json:"alive_good"`
	AliveEvil     int           `json:"alive_evil"`
	ExecutedToday string        `json:"executed_today,omitempty"`
	DemonID       string        `json:"demon_id,omitempty"`
	DrunkID       string        `json:"drunk_id,omitempty"`
	RedHerringID  string        `json:"red_herring_id,omitempty"`
	Players       []BoardPlayer `json:"players"`
}

// SetupJudgeRequest asks the Storyteller judge to configure opening balance parameters.
type SetupJudgeRequest struct {
	Players              []BoardPlayer `json:"players"`
	GoodRedHerringPool   []string      `json:"good_red_herring_pool,omitempty"`
	OutOfPlayTownsfolk   []string      `json:"out_of_play_townsfolk"`
	OutOfPlayOutsiders   []string      `json:"out_of_play_outsiders"`
	HasFortuneTeller     bool          `json:"has_fortune_teller"`
	HasSpy               bool          `json:"has_spy"`
	HasDrunk             bool          `json:"has_drunk"`
}

// SetupJudgeDecision holds the Storyteller's opening setup choices.
type SetupJudgeDecision struct {
	RedHerringID       string   `json:"red_herring_id,omitempty"`
	BluffRoles         []string `json:"bluff_roles,omitempty"`
	SpyApparentRole    string   `json:"spy_apparent_role,omitempty"`
	DrunkPerceivedRole string   `json:"drunk_perceived_role,omitempty"`
	Reasoning          string   `json:"reasoning"`
}

// MalfunctionInfoRequest asks the Storyteller judge to craft plausible info for a poisoned/drunk info role.
type MalfunctionInfoRequest struct {
	Board            BoardSnapshot `json:"board"`
	ActorUserID      string        `json:"actor_user_id"`
	ActorSeat        int           `json:"actor_seat"`
	RoleID           string        `json:"role_id"`
	IsPoisoned       bool          `json:"is_poisoned"`
	IsDrunk          bool          `json:"is_drunk"`
	TargetIDs        []string      `json:"target_ids,omitempty"`
	TrueSummary      string        `json:"true_summary"`
	CandidateUserIDs []string      `json:"candidate_user_ids,omitempty"`
	AllowedRoleIDs   []string      `json:"allowed_role_ids,omitempty"`
	MinCount         int           `json:"min_count,omitempty"`
	MaxCount         int           `json:"max_count,omitempty"`
}

// MalfunctionInfoDecision holds the Storyteller's chosen fake/misleading info.
type MalfunctionInfoDecision struct {
	PlayerIDs   []string `json:"player_ids,omitempty"`
	RoleID      string   `json:"role_id,omitempty"`
	NoOutsiders bool     `json:"no_outsiders,omitempty"`
	Count       *int     `json:"count,omitempty"`
	HasDemon    *bool    `json:"has_demon,omitempty"`
	Reasoning   string   `json:"reasoning"`
}

// MisregistrationRequest asks whether Recluse or Spy should misregister to a specific observer ability.
type MisregistrationRequest struct {
	Board            BoardSnapshot `json:"board"`
	SubjectUserID    string        `json:"subject_user_id"`
	SubjectSeat      int           `json:"subject_seat"`
	SubjectRole      string        `json:"subject_role"` // "recluse" or "spy"
	ObserverUserID   string        `json:"observer_user_id"`
	ObserverRole     string        `json:"observer_role"`
	NeedSpecificRole bool          `json:"need_specific_role"`
	AllowedRoleIDs   []string      `json:"allowed_role_ids,omitempty"`
}

// MisregistrationDecision holds the Storyteller's registration ruling.
type MisregistrationDecision struct {
	ShouldMisregister bool   `json:"should_misregister"`
	ApparentRoleID    string `json:"apparent_role_id,omitempty"`
	Reasoning         string `json:"reasoning"`
}

// MayorBounceRequest asks whether and where to redirect an Imp attack on an unpoisoned Mayor.
type MayorBounceRequest struct {
	Board              BoardSnapshot `json:"board"`
	MayorUserID        string        `json:"mayor_user_id"`
	DemonUserID        string        `json:"demon_user_id"`
	CandidateTargetIDs []string      `json:"candidate_target_ids"`
}

// MayorBounceDecision holds the Storyteller's Mayor redirect ruling.
type MayorBounceDecision struct {
	ShouldBounce   bool   `json:"should_bounce"`
	BounceTargetID string `json:"bounce_target_id,omitempty"`
	Reasoning      string `json:"reasoning"`
}

// JudgeRecord captures a Storyteller balancing decision for audit / post-game replay.
type JudgeRecord struct {
	Kind        string
	UserID      string
	Role        string
	Targets     string
	TrueResult  string
	GivenResult string
	IsPoisoned  bool
	IsDrunk     bool
	Reasoning   string
}

// StorytellerJudge defines subjective Blood on the Clocktower Storyteller decisions
// that can be powered by an LLM to keep the game tense and balanced.
type StorytellerJudge interface {
	JudgeSetup(ctx context.Context, req SetupJudgeRequest) (*SetupJudgeDecision, error)
	JudgeMalfunctioningInfo(ctx context.Context, req MalfunctionInfoRequest) (*MalfunctionInfoDecision, error)
	JudgeMisregistration(ctx context.Context, req MisregistrationRequest) (*MisregistrationDecision, error)
	JudgeMayorBounce(ctx context.Context, req MayorBounceRequest) (*MayorBounceDecision, error)
}

// BMRDecisionRequest asks the AI Storyteller to make a Bad Moon Rising balancing ruling.
// Kind is one of: "sailor_drunk", "innkeeper_drunk", "gossip_truth", "pacifist_save",
// "shabaloth_regurgitate", "tinker_death".
type BMRDecisionRequest struct {
	Kind               string        `json:"kind"`
	Board              BoardSnapshot `json:"board"`
	ActorUserID        string        `json:"actor_user_id,omitempty"`
	CandidateUserIDs   []string      `json:"candidate_user_ids,omitempty"`
	Statement          string        `json:"statement,omitempty"` // For gossip_truth
}

// BMRDecisionResult holds the AI Storyteller's Bad Moon Rising ruling.
type BMRDecisionResult struct {
	BoolResult   bool   `json:"bool_result"`             // true/false for gossip_truth, pacifist_save, tinker_death
	ChosenUserID string `json:"chosen_user_id,omitempty"` // chosen drunk/victim/regurgitate target from CandidateUserIDs
	Reasoning    string `json:"reasoning"`
}

// BMRStorytellerJudge is an optional extension implemented by LLM judges for Bad Moon Rising subjective rulings.
type BMRStorytellerJudge interface {
	JudgeBMRDecision(ctx context.Context, req BMRDecisionRequest) (*BMRDecisionResult, error)
}

// ChatContextLine is one prior public-chat message supplied as conversational context
// to contextual Storyteller rulings such as Cerenovus / Mutant madness checks.
type ChatContextLine struct {
	SenderName string `json:"sender_name,omitempty"`
	SenderSeat int    `json:"sender_seat,omitempty"`
	Message    string `json:"message"`
}

// SnVDecisionRequest asks the AI Storyteller for a Sects & Violets creative/subjective ruling.
// Kind: "artist_question", "savant_statements", "madness_check".
type SnVDecisionRequest struct {
	Kind           string            `json:"kind"`
	Board          BoardSnapshot     `json:"board"`
	ActorUserID    string            `json:"actor_user_id,omitempty"`
	Question       string            `json:"question,omitempty"`        // For artist_question
	ChatMessage    string            `json:"chat_message,omitempty"`    // For madness_check
	RecentMessages []ChatContextLine `json:"recent_messages,omitempty"` // Prior public chat context for madness_check
	ExpectedRole   string            `json:"expected_role,omitempty"`   // For cerenovus madness
	VortoxActive   bool              `json:"vortox_active,omitempty"`   // All Townsfolk info must be false!
	IsMalfunction  bool              `json:"is_malfunction,omitempty"`  // Drunk/poisoned
}

// SnVDecisionResult holds the AI Storyteller's Sects & Violets output.
type SnVDecisionResult struct {
	BoolResult bool     `json:"bool_result"`          // Yes/No for artist_question, or brokeMadness for madness_check
	Statements []string `json:"statements,omitempty"` // 2 Chinese statements for savant_statements
	Reasoning  string   `json:"reasoning"`
}

// SnVStorytellerJudge is an optional extension implemented by LLM judges for Sects & Violets.
type SnVStorytellerJudge interface {
	JudgeSnVDecision(ctx context.Context, req SnVDecisionRequest) (*SnVDecisionResult, error)
}

// BuildBoardSnapshot converts a GameContext into a BoardSnapshot for the Storyteller judge.
func BuildBoardSnapshot(ctx *GameContext) BoardSnapshot {
	snap := BoardSnapshot{
		NightNumber:   ctx.NightNumber,
		DayNumber:     ctx.DayNumber,
		ExecutedToday: ctx.ExecutedToday,
		DemonID:       ctx.DemonID,
		DrunkID:       ctx.DrunkID,
		RedHerringID:  ctx.RedHerringID,
		Players:       make([]BoardPlayer, 0, len(ctx.Players)),
	}

	seen := make(map[string]bool, len(ctx.SeatOrder))
	addPlayer := func(uid string) {
		p := ctx.Players[uid]
		if p == nil || seen[uid] {
			return
		}
		seen[uid] = true
		team := "good"
		if p.Team == TeamEvil {
			team = "evil"
		}
		if p.IsAlive {
			if team == "evil" {
				snap.AliveEvil++
			} else {
				snap.AliveGood++
			}
		}
		perceived := p.Role
		if perceived == "" {
			perceived = p.TrueRole
		}
		snap.Players = append(snap.Players, BoardPlayer{
			UserID:        uid,
			SeatNumber:    p.SeatNumber,
			Name:          p.Name,
			TrueRole:      p.TrueRole,
			PerceivedRole: perceived,
			Team:          team,
			Alive:         p.IsAlive,
			IsPoisoned:    ctx.PoisonedIDs[uid],
			IsDrunk:       uid == ctx.DrunkID,
			IsProtected:   ctx.ProtectedIDs[uid],
		})
	}

	for _, uid := range ctx.SeatOrder {
		addPlayer(uid)
	}
	for uid := range ctx.Players {
		addPlayer(uid)
	}
	return snap
}
