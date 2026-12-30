// Package engine 游戏状态结构体定义与事件归约逻辑
//
// [OUT] api（状态查询与回放）
// [OUT] projection（状态脱敏）
// [OUT] room（状态管理与快照）
// [OUT] agent（状态视图）
// [POS] 游戏状态机的数据层，定义状态结构并实现 Reduce 归约
package engine

import (
	"encoding/json"
	"maps"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

type Phase string

const (
	PhaseLobby      Phase = "lobby"
	PhaseFirstNight Phase = "first_night"
	PhaseDay        Phase = "day"
	PhaseNomination Phase = "nomination"
	PhaseVoting     Phase = "voting"
	PhaseNight      Phase = "night"
	PhaseEnded      Phase = "ended"
)

type SubPhase string

const (
	SubPhaseNone           SubPhase = ""
	SubPhaseDiscussion     SubPhase = "discussion"
	SubPhaseNominationOpen SubPhase = "nomination_open"
	SubPhaseDefense        SubPhase = "defense"
	SubPhaseVoting         SubPhase = "voting"
	SubPhaseNightRuling    SubPhase = "night_ruling"
)

type Player struct {
	UserID          string            `json:"user_id"`
	Name            string            `json:"name"`
	SeatNumber      int               `json:"seat_number"`
	Role            string            `json:"role"`      // Perceived role
	TrueRole        string            `json:"true_role"` // Actual role (for drunk)
	Team            string            `json:"team"`      // "good" or "evil"
	Alive           bool              `json:"alive"`
	IsDM            bool              `json:"is_dm"`
	HasGhostVote    bool              `json:"has_ghost_vote"`
	HasNominated    bool              `json:"has_nominated"` // Has nominated today
	WasNominated    bool              `json:"was_nominated"` // Was nominated today
	IsPoisoned      bool              `json:"is_poisoned"`
	IsProtected     bool              `json:"is_protected"`
	ButlerMaster    string            `json:"butler_master,omitempty"`
	SpyApparentRole        string            `json:"spy_apparent_role,omitempty"`        // 间谍在信息角色面前显示的假身份
	PhilosopherAbilityRole string            `json:"philosopher_ability_role,omitempty"` // 仅投影给哲学家本人，用于解锁白天主动技能面板
	CerenovusMadRole          string            `json:"cerenovus_mad_role,omitempty"`          // 仅投影给当日被洗脑者本人，用于展示面杀破疯按钮
	CerenovusChallengePending bool              `json:"cerenovus_challenge_pending,omitempty"` // 仅投影给被洗脑者本人：洗脑师发起了匿名破疯二次确认
	CerenovusCanChallenge     bool              `json:"cerenovus_can_challenge,omitempty"`     // 仅投影给洗脑师本人：今日可向目标发起一次匿名破疯确认
	CerenovusTargetSeat       int               `json:"cerenovus_target_seat,omitempty"`       // 仅投影给洗脑师本人：昨晚选中的洗脑目标座位
	MezephelesWord            string            `json:"mezepheles_word,omitempty"`             // 仅投影给灵言师本人，用于展示密语与面杀听词确认按钮
	MezephelesConverted       bool              `json:"mezepheles_converted,omitempty"`        // 仅投影给灵言师本人，不含目标
	MezephelesUsed            bool              `json:"mezepheles_used,omitempty"`             // 仅投影给灵言师本人，标识密语转化是否已登记/生效
	Reminders              []string          `json:"reminders"`
	NightInfo       map[string]string `json:"night_info,omitempty"`
}

type Nomination struct {
	Nominator       string          `json:"nominator"`
	Nominee         string          `json:"nominee"`
	NominatorSeat   int             `json:"nominator_seat"`
	NomineeSeat     int             `json:"nominee_seat"`
	Votes           map[string]bool `json:"votes"`
	VoteOrder       []string        `json:"vote_order"`        // Planned voting sequence (user_ids, clockwise from nominee+1)
	CurrentVoterIdx int             `json:"current_voter_idx"` // Index into VoteOrder for who votes next
	Resolved        bool            `json:"resolved"`
	Result          string          `json:"result"` // "on_the_block", "not_on_the_block", "tied"
	VotesFor        int             `json:"votes_for"`
	VotesAgainst    int             `json:"votes_against"`
	Threshold       int             `json:"threshold"` // Votes needed for execution
	StartedAt       int64           `json:"started_at"`
	DefenseEndsAt   int64           `json:"defense_ends_at"`
	VotingEndsAt    int64           `json:"voting_ends_at"`
	NominatorEnded  bool            `json:"nominator_ended"`
	NomineeEnded    bool            `json:"nominee_ended"`
}

// OnTheBlockInfo tracks the player currently "about to die" (待处决).
// In official BotC rules, the nominee with the most votes (>= threshold)
// is "on the block". At end of day they are executed unless a subsequent
// nominee gets strictly more votes, or a tie clears the block.
type OnTheBlockInfo struct {
	UserID     string `json:"user_id"`
	VotesFor   int    `json:"votes_for"`
	SeatNumber int    `json:"seat_number"`
}

type NightAction struct {
	UserID     string   `json:"user_id"`
	RoleID     string   `json:"role_id"`
	Order      int      `json:"order"`
	ActionType string   `json:"action_type,omitempty"`
	Completed  bool     `json:"completed"`
	TargetIDs  []string `json:"target_ids,omitempty"`
	TargetRole string   `json:"target_role,omitempty"` // For Gambler / Courtier
	Result     string   `json:"result,omitempty"`
}

// BMRState holds Bad Moon Rising edition-specific state (persisted via bmr.state.patch events).
type BMRState struct {
	GrandchildID           string              `json:"grandchild_id,omitempty"`
	DrunkTurns             map[string]int      `json:"drunk_turns,omitempty"` // userID -> remaining dusk cycles (1 = tonight+tomorrow, 3 = courtier)
	CourtierUsed           bool                `json:"courtier_used,omitempty"`
	ProfessorUsed          bool                `json:"professor_used,omitempty"`
	AssassinUsed           bool                `json:"assassin_used,omitempty"`
	FoolUsed               bool                `json:"fool_used,omitempty"`
	MoonchildUsed          bool                `json:"moonchild_used,omitempty"`
	ExorcistLastTarget     string              `json:"exorcist_last_target,omitempty"`
	ExorcisedDemonTonight  bool                `json:"exorcised_demon_tonight,omitempty"`
	ExorcistUserID         string              `json:"exorcist_user_id,omitempty"`
	DALastTarget           string              `json:"da_last_target,omitempty"`
	DAProtectedID          string              `json:"da_protected_id,omitempty"`
	MinstrelDrunkActive    bool                `json:"minstrel_drunk_active,omitempty"`
	MinstrelTriggeredDay   int                 `json:"minstrel_triggered_day,omitempty"`
	PukkaPoisonedID        string              `json:"pukka_poisoned_id,omitempty"`
	PukkaPrevPoisonedID    string              `json:"pukka_prev_poisoned_id,omitempty"`
	PoCharged              bool                `json:"po_charged,omitempty"`
	ZombuulFakeDead        bool                `json:"zombuul_fake_dead,omitempty"`
	ShabalothLastKills     []string            `json:"shabaloth_last_kills,omitempty"`
	DiedToday              bool                `json:"died_today,omitempty"`
	OutsiderExecutedToday  bool                `json:"outsider_executed_today,omitempty"`
	GossipStatement        string              `json:"gossip_statement,omitempty"`
	GossipUserID           string              `json:"gossip_user_id,omitempty"`
	GossipBoard            *game.BoardSnapshot `json:"gossip_board,omitempty"`
	GossipSpeakerID        string              `json:"gossip_speaker_id,omitempty"` // Guest ID at declaration time, even after seat rebind.
	PendingMoonchildTarget string              `json:"pending_moonchild_target,omitempty"`
	MastermindDayActive    bool                `json:"mastermind_day_active,omitempty"`
	MastermindTriggered    bool                `json:"mastermind_triggered,omitempty"`
	MastermindExtraDay     int                 `json:"mastermind_extra_day,omitempty"`
	MastermindResolving    bool                `json:"mastermind_resolving,omitempty"`
	WokeTonight            map[string]bool     `json:"woke_tonight,omitempty"`
	LunaticID              string              `json:"lunatic_id,omitempty"`
	LunaticTargets         []string            `json:"lunatic_targets,omitempty"`
}

func (b *BMRState) Copy() *BMRState {
	if b == nil {
		return nil
	}
	cp := *b
	if b.GossipBoard != nil {
		board := *b.GossipBoard
		board.Players = append([]game.BoardPlayer(nil), board.Players...)
		cp.GossipBoard = &board
	}
	if b.DrunkTurns != nil {
		cp.DrunkTurns = make(map[string]int, len(b.DrunkTurns))
		for k, v := range b.DrunkTurns {
			cp.DrunkTurns[k] = v
		}
	}
	if b.WokeTonight != nil {
		cp.WokeTonight = make(map[string]bool, len(b.WokeTonight))
		for k, v := range b.WokeTonight {
			cp.WokeTonight[k] = v
		}
	}
	if b.ShabalothLastKills != nil {
		cp.ShabalothLastKills = append([]string(nil), b.ShabalothLastKills...)
	}
	if b.LunaticTargets != nil {
		cp.LunaticTargets = append([]string(nil), b.LunaticTargets...)
	}
	return &cp
}

type PendingDeath struct {
	UserID    string `json:"user_id"`
	Cause     string `json:"cause"` // "demon", "execution", "ability"
	Protected bool   `json:"protected"`
}

type State struct {
	RoomID                string            `json:"room_id"`
	Edition               string            `json:"edition"` // tb, bmr, snv
	MaxPlayers            int               `json:"max_players"`
	Phase                 Phase             `json:"phase"`
	SubPhase              SubPhase          `json:"sub_phase"`
	DayCount              int               `json:"day_count"`
	NightCount            int               `json:"night_count"`
	Players               map[string]Player `json:"players"`
	SeatOrder             []string          `json:"seat_order"` // UserIDs in seat order
	Nomination            *Nomination       `json:"nomination,omitempty"`
	NominationQueue       []Nomination      `json:"nomination_queue"`             // Past nominations today
	OnTheBlock            *OnTheBlockInfo   `json:"on_the_block,omitempty"`       // Player about to die
	HighestVotesToday     int               `json:"highest_votes_today,omitempty"` // Official BotC tie watermark
	NightActions          []NightAction     `json:"night_actions"`
	CurrentAction         int               `json:"current_action"` // Index in night actions
	PendingDeaths         []PendingDeath    `json:"pending_deaths"`
	DemonID               string            `json:"demon_id"`
	MinionIDs             []string          `json:"minion_ids"`
	BluffRoles            []string          `json:"bluff_roles"`                   // 3 bluffs for demon
	ExecutedToday          string            `json:"executed_today"`                     // UserID of player killed by execution today
	ExecutionOccurredToday bool              `json:"execution_occurred_today,omitempty"` // True if any execution happened today (even if survived)
	ExecutionTargetToday   string            `json:"execution_target_today,omitempty"`   // UserID executed today even if they survived (Mastermind rule)
	RedHerringID           string            `json:"red_herring_id"`                     // Good player that registers as demon to fortune teller
	ScarletWomanTriggered  bool              `json:"scarlet_woman_triggered"`            // 红唇女郎是否已继承，防重复触发
	AwaitingRavenkeeper    bool              `json:"awaiting_ravenkeeper"`               // 结算层等待守鸦人选择目标
	RavenkeeperPendingID   string            `json:"ravenkeeper_pending_id,omitempty"`   // 等待唤醒的守鸦人 UserID
	AwaitingBarberSwap     bool              `json:"awaiting_barber_swap,omitempty"`     // 结算层等待恶魔执行理发师换角
	BarberSwapDemonID      string            `json:"barber_swap_demon_id,omitempty"`     // 等待执行理发师换角的恶魔 UserID
	PendingNightDeathSeats []int             `json:"pending_night_death_seats,omitempty"` // 二段唤醒期间暂存本夜死亡座位号
	OwnerID               string            `json:"owner_id,omitempty"`      // First player to join becomes owner
	Winner                string            `json:"winner,omitempty"`        // "good" or "evil"
	WinReason             string            `json:"win_reason,omitempty"`
	GameRecap             string            `json:"game_recap,omitempty"`
	ChatSeq               int64             `json:"chat_seq"`
	LastSeq               int64             `json:"last_seq"`
	PhaseStartedAt        int64             `json:"phase_started_at"`
	PhaseEndsAt           int64             `json:"phase_ends_at"`
	ExtensionsUsed        int               `json:"extensions_used"`
	Config                GameConfig         `json:"config"`
	AIDecisionLog         []AIDecisionEntry  `json:"ai_decision_log"`
	PendingRuling         *NightRulingDraft  `json:"pending_ruling,omitempty"`
	PendingNightPrompt    *NightPromptInfo   `json:"pending_night_prompt,omitempty"` // Strictly projected only to the currently-prompted viewer
	BMR                   *BMRState          `json:"bmr,omitempty"`
	SnV                   *SnVState          `json:"snv,omitempty"`
	Exp                   *ExpState          `json:"exp,omitempty"`

	NightPreKillChoices  map[string]string `json:"night_pre_kill_choices,omitempty"`
	DaytimeDeath         bool `json:"daytime_death,omitempty"`
	DaytimeOutsiderDeath bool `json:"daytime_outsider_death,omitempty"`
}

// NightPromptInfo carries the viewer's own currently-active night prompt so page refreshes
// or dropped WebSocket frames immediately recover the wake panel instead of stalling on sleeping.
type NightPromptInfo struct {
	RoleID     string `json:"role_id"`
	ActionType string `json:"action_type"`
	Order      int    `json:"order,omitempty"`
}

// ExpState holds state for the 8 experimental characters used by Broken Circles (bc),
// Uncertain Death (ud), Catfishing (cf), and cross-edition 80-role mixed boards.
type ExpState struct {
	MarionetteID          string          `json:"marionette_id,omitempty"`
	PreachedMinions       map[string]bool `json:"preached_minions,omitempty"`
	PreachedTonightID     string          `json:"preached_tonight_id,omitempty"`
	WidowPoisonedID       string          `json:"widow_poisoned_id,omitempty"`
	WidowNotifiedGoodID   string          `json:"widow_notified_good_id,omitempty"`
	WidowGrimoireSent     bool            `json:"widow_grimoire_sent,omitempty"`
	WidowNoticeSent       bool            `json:"widow_notice_sent,omitempty"`
	MezephelesWord              string          `json:"mezepheles_word,omitempty"`
	MezephelesPendingID         string          `json:"mezepheles_pending_id,omitempty"`
	MezephelesRegistered        bool            `json:"mezepheles_registered,omitempty"` // private acknowledgement until this night resolves
	MezephelesConvertedID       string          `json:"mezepheles_converted_id,omitempty"`
	MezephelesWordSent          bool            `json:"mezepheles_word_sent,omitempty"`
	MezephelesConvertedNotified bool            `json:"mezepheles_converted_notified,omitempty"`
	FarmerConvertedID     string          `json:"farmer_converted_id,omitempty"`
	BalloonistLastType    string          `json:"balloonist_last_type,omitempty"`
	BalloonistSeenIDs     []string        `json:"balloonist_seen_ids,omitempty"`
	CannibalLastExecID    string          `json:"cannibal_last_exec_id,omitempty"`
	CannibalLastExecRole  string          `json:"cannibal_last_exec_role,omitempty"`
	CannibalPoisoned      bool            `json:"cannibal_poisoned,omitempty"`
	AmnesiacAbilityID     string          `json:"amnesiac_ability_id,omitempty"`
	AmnesiacAbilityDesc   string          `json:"amnesiac_ability_desc,omitempty"`
	AmnesiacKeywords      []string        `json:"amnesiac_keywords,omitempty"`
	AmnesiacLastGuessDay  int             `json:"amnesiac_last_guess_day,omitempty"`
}

func (ex *ExpState) Copy() *ExpState {
	if ex == nil {
		return nil
	}
	cp := *ex
	if ex.PreachedMinions != nil {
		cp.PreachedMinions = make(map[string]bool, len(ex.PreachedMinions))
		for k, v := range ex.PreachedMinions {
			cp.PreachedMinions[k] = v
		}
	}
	if ex.BalloonistSeenIDs != nil {
		cp.BalloonistSeenIDs = append([]string(nil), ex.BalloonistSeenIDs...)
	}
	if ex.AmnesiacKeywords != nil {
		cp.AmnesiacKeywords = append([]string(nil), ex.AmnesiacKeywords...)
	}
	return &cp
}

// JugglerGuess records one public role guess made by Juggler on Day 1.
type JugglerGuess struct {
	UserID string `json:"user_id"`
	RoleID string `json:"role_id"`
}

// SnVState holds Sects & Violets edition-specific state (persisted via snv.state.patch events).
type SnVState struct {
	GoodTwinID                string               `json:"good_twin_id,omitempty"`
	EvilTwinID                string               `json:"evil_twin_id,omitempty"`
	WitchCursedID             string               `json:"witch_cursed_id,omitempty"`
	CerenovusTargetID         string               `json:"cerenovus_target_id,omitempty"`
	CerenovusMadRole          string               `json:"cerenovus_mad_role,omitempty"`
	CerenovusActorID          string               `json:"cerenovus_actor_id,omitempty"`
	CerenovusChosenTargetID   string               `json:"cerenovus_chosen_target_id,omitempty"`
	CerenovusChallengePending bool                 `json:"cerenovus_challenge_pending,omitempty"`
	CerenovusChallengeDay     int                  `json:"cerenovus_challenge_day,omitempty"`
	SeamstressUsed            bool                 `json:"seamstress_used,omitempty"`
	PhilosopherUsed           bool                 `json:"philosopher_used,omitempty"`
	PhilosopherID             string               `json:"philosopher_id,omitempty"`
	PhilosopherAbilityRole    string               `json:"philosopher_ability_role,omitempty"`
	PhilosopherDrunkID        string               `json:"philosopher_drunk_id,omitempty"`
	ArtistUsed                bool                 `json:"artist_used,omitempty"`     // Legacy snapshots only
	SavantUsedDay             int                  `json:"savant_used_day,omitempty"` // Legacy snapshots only
	ArtistUsedBy              map[string]bool      `json:"artist_used_by,omitempty"`
	SavantUsedDayBy           map[string]int       `json:"savant_used_day_by,omitempty"`
	KlutzUsed                 bool                 `json:"klutz_used,omitempty"`
	SweetheartDrunkID         string               `json:"sweetheart_drunk_id,omitempty"`
	FangGuJumped              bool                 `json:"fang_gu_jumped,omitempty"`
	VigormortisKeptMinions    map[string]bool      `json:"vigormortis_kept_minions,omitempty"`
	VigormortisPoisonedIDs    map[string]bool      `json:"vigormortis_poisoned_ids,omitempty"`
	DemonVotedToday           bool                 `json:"demon_voted_today,omitempty"`
	MinionNominatedToday      bool                 `json:"minion_nominated_today,omitempty"`
	JugglerUserID             string               `json:"juggler_user_id,omitempty"`
	JugglerGuesses            []JugglerGuess       `json:"juggler_guesses,omitempty"`
	JugglerScored             bool                 `json:"juggler_scored,omitempty"`
	BarberDied                bool                 `json:"barber_died,omitempty"`
	SageKilledTonight         bool                 `json:"sage_killed_tonight,omitempty"`
	AbnormalCount             int                  `json:"abnormal_count,omitempty"`
	SnakeCharmedOldDemonID    string               `json:"snake_charmed_old_demon_id,omitempty"`
	DreamerHistory            map[string][2]string `json:"dreamer_history,omitempty"` // key "targetID:trueRole" or "targetID:false" -> [goodRole, evilRole]
}

func (sn *SnVState) Copy() *SnVState {
	if sn == nil {
		return nil
	}
	cp := *sn
	cp.ArtistUsedBy = maps.Clone(sn.ArtistUsedBy)
	cp.SavantUsedDayBy = maps.Clone(sn.SavantUsedDayBy)
	if sn.VigormortisKeptMinions != nil {
		cp.VigormortisKeptMinions = make(map[string]bool, len(sn.VigormortisKeptMinions))
		for k, v := range sn.VigormortisKeptMinions {
			cp.VigormortisKeptMinions[k] = v
		}
	}
	if sn.VigormortisPoisonedIDs != nil {
		cp.VigormortisPoisonedIDs = make(map[string]bool, len(sn.VigormortisPoisonedIDs))
		for k, v := range sn.VigormortisPoisonedIDs {
			cp.VigormortisPoisonedIDs[k] = v
		}
	}
	if sn.JugglerGuesses != nil {
		cp.JugglerGuesses = append([]JugglerGuess(nil), sn.JugglerGuesses...)
	}
	if sn.DreamerHistory != nil {
		cp.DreamerHistory = make(map[string][2]string, len(sn.DreamerHistory))
		for k, v := range sn.DreamerHistory {
			cp.DreamerHistory[k] = v
		}
	}
	return &cp
}

// NightRulingDraft holds the night resolution preview presented to a human Storyteller
// for manual judgment before dawn (Mayor bounce, drunk/poisoned fake info, Recluse/Spy misregistration).
type NightRulingDraft struct {
	NightNumber           int                   `json:"night_number"`
	IsFirstNight          bool                  `json:"is_first_night"`
	Actions               []RulingActionSummary `json:"actions"`
	MayorAttacked         bool                  `json:"mayor_attacked"`
	MayorUserID           string                `json:"mayor_user_id,omitempty"`
	MayorBounceCandidates []RulingSeatOption    `json:"mayor_bounce_candidates,omitempty"`
	DefaultMayorBounceID  string               `json:"default_mayor_bounce_id,omitempty"`
	InfoDrafts            []RulingInfoDraft    `json:"info_drafts"`
	PreviewDreamerHistory map[string][2]string `json:"preview_dreamer_history,omitempty"`
}

type RulingActionSummary struct {
	UserID       string   `json:"user_id"`
	SeatNumber   int      `json:"seat_number"`
	PlayerName   string   `json:"player_name"`
	RoleID       string   `json:"role_id"`
	TrueRole     string   `json:"true_role"`
	TargetIDs    []string `json:"target_ids"`
	TargetLabels []string `json:"target_labels"`
}

type RulingSeatOption struct {
	UserID     string `json:"user_id"`
	SeatNumber int    `json:"seat_number"`
	Name       string `json:"name"`
	TrueRole   string `json:"true_role"`
}

type RulingInfoDraft struct {
	UserID           string   `json:"user_id"`
	SeatNumber       int      `json:"seat_number"`
	PlayerName       string   `json:"player_name"`
	RoleID           string   `json:"role_id"`
	TrueRole         string   `json:"true_role"`
	InfoType         string   `json:"info_type"`
	SuggestedMessage string   `json:"suggested_message"`
	SuggestedContent string   `json:"suggested_content"`
	IsFalse          bool     `json:"is_false"`
	IsPoisoned       bool     `json:"is_poisoned"`
	IsDrunk          bool     `json:"is_drunk"`
	Warnings         []string `json:"warnings,omitempty"` // e.g. "酒鬼", "中毒", "涉及陌客", "涉及间谍"
}

type AIDecisionEntry struct {
	Night       int    `json:"night"`
	UserID      string `json:"user_id"`
	PlayerName  string `json:"player_name"`
	Role        string `json:"role"`
	Targets     string `json:"targets,omitempty"`
	TrueResult  string `json:"true_result"`
	GivenResult string `json:"given_result"`
	IsPoisoned  bool   `json:"is_poisoned"`
	IsDrunk     bool   `json:"is_drunk"`
	Timestamp   int64  `json:"timestamp"`
}

type GameConfig struct {
	DiscussionDurationSec      int `json:"discussion_duration_sec"`
	NominationTimeoutSec       int `json:"nomination_timeout_sec"`
	DefenseDurationSec         int `json:"defense_duration_sec"`
	VotingDurationSec          int `json:"voting_duration_sec"`
	NightActionTimeoutSec      int `json:"night_action_timeout_sec"`
	ExtensionDurationSec       int `json:"extension_duration_sec"`
	MaxExtensions              int `json:"max_extensions"`
	NominationPhaseDurationSec int `json:"nomination_phase_duration_sec"`
}

func DefaultGameConfig() GameConfig {
	return GameConfig{
		DiscussionDurationSec:      0,
		NominationTimeoutSec:       0,
		DefenseDurationSec:         0,
		VotingDurationSec:          0,
		NightActionTimeoutSec:      0,
		ExtensionDurationSec:       0,
		MaxExtensions:              0,
		NominationPhaseDurationSec: 0,
	}
}

func NewState(roomID string) State {
	return State{
		RoomID:          roomID,
		Phase:           PhaseLobby,
		Edition:         "tb",
		MaxPlayers:      7,
		Players:         make(map[string]Player),
		SeatOrder:       []string{},
		NominationQueue: []Nomination{},
		NightActions:    []NightAction{},
		PendingDeaths:   []PendingDeath{},
		MinionIDs:       []string{},
		BluffRoles:      []string{},
		Config:          DefaultGameConfig(),
		AIDecisionLog:   []AIDecisionEntry{},
	}
}

func (s State) Copy() State {
	cp := s
	cp.NightPreKillChoices = maps.Clone(s.NightPreKillChoices)
	cp.Players = make(map[string]Player, len(s.Players))
	for k, v := range s.Players {
		reminders := make([]string, len(v.Reminders))
		copy(reminders, v.Reminders)
		v.Reminders = reminders
		if v.NightInfo != nil {
			nightInfo := make(map[string]string, len(v.NightInfo))
			for nk, nv := range v.NightInfo {
				nightInfo[nk] = nv
			}
			v.NightInfo = nightInfo
		}
		cp.Players[k] = v
	}

	cp.SeatOrder = make([]string, len(s.SeatOrder))
	copy(cp.SeatOrder, s.SeatOrder)

	cp.MinionIDs = make([]string, len(s.MinionIDs))
	copy(cp.MinionIDs, s.MinionIDs)

	cp.BluffRoles = make([]string, len(s.BluffRoles))
	copy(cp.BluffRoles, s.BluffRoles)

	cp.NominationQueue = make([]Nomination, len(s.NominationQueue))
	for i, n := range s.NominationQueue {
		n.Votes = maps.Clone(n.Votes)
		if n.VoteOrder != nil {
			n.VoteOrder = append([]string(nil), n.VoteOrder...)
		}
		cp.NominationQueue[i] = n
	}

	if s.OnTheBlock != nil {
		otb := *s.OnTheBlock
		cp.OnTheBlock = &otb
	}

	cp.NightActions = make([]NightAction, len(s.NightActions))
	for i, na := range s.NightActions {
		if na.TargetIDs != nil {
			na.TargetIDs = append([]string(nil), na.TargetIDs...)
		}
		cp.NightActions[i] = na
	}

	cp.PendingDeaths = make([]PendingDeath, len(s.PendingDeaths))
	copy(cp.PendingDeaths, s.PendingDeaths)

	if s.PendingNightDeathSeats != nil {
		cp.PendingNightDeathSeats = append([]int(nil), s.PendingNightDeathSeats...)
	}

	cp.AIDecisionLog = make([]AIDecisionEntry, len(s.AIDecisionLog))
	copy(cp.AIDecisionLog, s.AIDecisionLog)

	if s.PendingRuling != nil {
		pr := *s.PendingRuling
		pr.Actions = make([]RulingActionSummary, len(s.PendingRuling.Actions))
		for i, a := range s.PendingRuling.Actions {
			if a.TargetIDs != nil {
				a.TargetIDs = append([]string(nil), a.TargetIDs...)
			}
			if a.TargetLabels != nil {
				a.TargetLabels = append([]string(nil), a.TargetLabels...)
			}
			pr.Actions[i] = a
		}
		pr.MayorBounceCandidates = append([]RulingSeatOption(nil), s.PendingRuling.MayorBounceCandidates...)
		pr.InfoDrafts = make([]RulingInfoDraft, len(s.PendingRuling.InfoDrafts))
		for i, d := range s.PendingRuling.InfoDrafts {
			if d.Warnings != nil {
				d.Warnings = append([]string(nil), d.Warnings...)
			}
			pr.InfoDrafts[i] = d
		}
		if s.PendingRuling.PreviewDreamerHistory != nil {
			pr.PreviewDreamerHistory = make(map[string][2]string, len(s.PendingRuling.PreviewDreamerHistory))
			for k, v := range s.PendingRuling.PreviewDreamerHistory {
				pr.PreviewDreamerHistory[k] = v
			}
		}
		cp.PendingRuling = &pr
	}
	if s.PendingNightPrompt != nil {
		pnp := *s.PendingNightPrompt
		cp.PendingNightPrompt = &pnp
	}
	cp.BMR = s.BMR.Copy()
	cp.SnV = s.SnV.Copy()
	cp.Exp = s.Exp.Copy()

	if s.Nomination != nil {
		votes := make(map[string]bool, len(s.Nomination.Votes))
		for k, v := range s.Nomination.Votes {
			votes[k] = v
		}
		voteOrder := make([]string, len(s.Nomination.VoteOrder))
		copy(voteOrder, s.Nomination.VoteOrder)
		cp.Nomination = &Nomination{
			Nominator:       s.Nomination.Nominator,
			Nominee:         s.Nomination.Nominee,
			NominatorSeat:   s.Nomination.NominatorSeat,
			NomineeSeat:     s.Nomination.NomineeSeat,
			Votes:           votes,
			VoteOrder:       voteOrder,
			CurrentVoterIdx: s.Nomination.CurrentVoterIdx,
			Resolved:        s.Nomination.Resolved,
			Result:          s.Nomination.Result,
			VotesFor:        s.Nomination.VotesFor,
			VotesAgainst:    s.Nomination.VotesAgainst,
			Threshold:       s.Nomination.Threshold,
			StartedAt:       s.Nomination.StartedAt,
			DefenseEndsAt:   s.Nomination.DefenseEndsAt,
			VotingEndsAt:    s.Nomination.VotingEndsAt,
			NominatorEnded:  s.Nomination.NominatorEnded,
			NomineeEnded:    s.Nomination.NomineeEnded,
		}
	}
	return cp
}

// Reduce is defined in state_reduce.go

type EventPayload struct {
	Seq        int64
	Type       string
	Actor      string
	Payload    map[string]string
	ServerTime time.Time
}

func MarshalState(s State) (string, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func UnmarshalState(raw string) (State, error) {
	var s State
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return State{}, err
	}
	return s, nil
}

// GetAliveCount returns the number of alive players.
func (s *State) GetAliveCount() int {
	count := 0
	for _, p := range s.Players {
		if p.Alive && !p.IsDM {
			count++
		}
	}
	return count
}

// GetAliveNeighbors returns the alive neighbors for a player.
func (s *State) GetAliveNeighbors(userID string) (left, right string) {
	idx := -1
	for i, uid := range s.SeatOrder {
		if uid == userID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return "", ""
	}

	// Find left neighbor
	for i := 1; i < len(s.SeatOrder); i++ {
		leftIdx := (idx - i + len(s.SeatOrder)) % len(s.SeatOrder)
		leftUID := s.SeatOrder[leftIdx]
		if p, ok := s.Players[leftUID]; ok && p.Alive {
			left = leftUID
			break
		}
	}

	// Find right neighbor
	for i := 1; i < len(s.SeatOrder); i++ {
		rightIdx := (idx + i) % len(s.SeatOrder)
		rightUID := s.SeatOrder[rightIdx]
		if p, ok := s.Players[rightUID]; ok && p.Alive {
			right = rightUID
			break
		}
	}

	return left, right
}

// CheckWinCondition checks if the game has ended.
func (s *State) CheckWinCondition() (ended bool, winner, reason string) {
	return s.checkWinConditionOpts(false)
}

// CheckWinConditionAtDusk evaluates end-of-day win conditions including Mayor's 3-alive no-execution victory.
func (s *State) CheckWinConditionAtDusk() (ended bool, winner, reason string) {
	return s.checkWinConditionOpts(true)
}

func (s *State) checkWinConditionOpts(atDusk bool) (ended bool, winner, reason string) {
	// Mastermind extra day (BMR):
	// When Demon dies by execution and Mastermind triggers, play 1 extra day (MastermindExtraDay).
	// Do NOT resolve on the triggering dusk or at dawn; resolve ONLY at dusk of the extra day (MastermindResolving).
	if s.BMR != nil && s.BMR.MastermindDayActive {
		if s.BMR.MastermindResolving {
			// Official BotC Mastermind rule (M-05): if ANY player is executed on the extra day —
			// even if they SURVIVE via DA / Fool / Sailor / Tea Lady / Pacifist — THEIR TEAM LOSES!
			execTarget := s.ExecutionTargetToday
			if execTarget == "" {
				execTarget = s.ExecutedToday
			}
			if execTarget != "" {
				if p, ok := s.Players[execTarget]; ok {
					if p.Team == "good" {
						return true, "evil", "主谋生效：额外白天善良玩家被处决"
					}
					return true, "good", "主谋生效：额外白天邪恶玩家被处决"
				}
			}
			return true, "good", "主谋额外白天无人被处决，善良阵营获胜"
		}
		// Still waiting for or playing through the Mastermind extra day
		return false, "", ""
	}

	// Evil Twin execution rule (SnV): if Good Twin is executed while Evil Twin's ability is active
	// (alive OR dead-but-kept-by-Vigormortis, and not malfunctioning), Evil wins immediately!
	if s.SnV != nil && s.SnV.GoodTwinID != "" && s.ExecutedToday == s.SnV.GoodTwinID {
		if isEvilTwinAbilityActive(*s) {
			return true, "evil", "镜像双子生效：善良双子被处决，邪恶阵营获胜"
		}
	}

	// Check for Saint execution (via ExecutedToday, sober & healthy)
	if s.ExecutedToday != "" {
		if p, ok := s.Players[s.ExecutedToday]; ok && p.TrueRole == "saint" && !isPlayerMalfunctioning(*s, s.ExecutedToday) {
			return true, "evil", "圣徒被处决"
		}
	}

	aliveCount := s.GetAliveCount()
	bothTwinsActive := isEvilTwinPairActive(*s)

	// Detect whether any real living Demon (or fake-dead Zombuul) remains on the board
	hasLivingDemon := false
	zombuulStillLiving := false
	hasAnyAssignedRole := false
	for _, p := range s.Players {
		if p.IsDM {
			continue
		}
		if p.TrueRole != "" {
			hasAnyAssignedRole = true
		}
		if isDemonRoleType(p.TrueRole) {
			if p.Alive {
				hasLivingDemon = true
			} else if p.TrueRole == "zombuul" && s.BMR != nil && s.BMR.ZombuulFakeDead {
				hasLivingDemon = true
				zombuulStillLiving = true
			}
		}
	}

	// Case 1: The recorded Demon died (accounting for Zombuul fake death, Evil Twin pair, and Scarlet Woman 5+ alive BEFORE death)
	if !hasLivingDemon && !bothTwinsActive {
		if demon, ok := s.Players[s.DemonID]; ok && !demon.Alive && isDemonRoleType(demon.TrueRole) {
			// Official BotC rule: Scarlet Woman triggers if there were 5+ players alive BEFORE the Demon died.
			// Since demon.Alive is already false here, aliveCount + 1 equals alive players at moment of Demon's death.
			aliveBeforeDemonDeath := aliveCount + 1
			hasScarletWoman := false
			for uid, p := range s.Players {
				if p.TrueRole == "scarletwoman" && p.Alive && !isPlayerMalfunctioning(*s, uid) {
					hasScarletWoman = true
					break
				}
			}
			if !hasScarletWoman || aliveBeforeDemonDeath < 5 {
				return true, "good", "恶魔已死亡"
			}
		} else if hasAnyAssignedRole && s.Phase != PhaseLobby {
			// Case 2: No living Demon exists (e.g. Pit-Hag turned the unique Demon into a non-Demon role).
			// Demon did not die, so Scarlet Woman does not trigger — Good wins immediately!
			return true, "good", "场上已无存活恶魔"
		}
	}

	// Mayor win: evaluated ONLY at dusk (closing day into night), exactly 3 alive, no execution today,
	// Mayor alive and healthy, and Evil Twin pair not blocking Good victory.
	if atDusk && !bothTwinsActive && aliveCount == 3 && !s.ExecutionOccurredToday && s.ExecutedToday == "" {
		for uid, p := range s.Players {
			if p.TrueRole == "mayor" && p.Alive && !isPlayerMalfunctioning(*s, uid) {
				return true, "good", "镇长在最后三人时达成胜利条件"
			}
		}
	}

	// Check if only 2 real players remain - evil wins (fake-dead Zombuul counts as 1 real living player!)
	realAliveCount := aliveCount
	if zombuulStillLiving {
		realAliveCount++
	}
	if realAliveCount <= 2 {
		return true, "evil", "只剩2名玩家存活"
	}

	return false, "", ""
}
