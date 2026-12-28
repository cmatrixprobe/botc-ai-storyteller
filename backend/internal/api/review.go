// Package api 局后复盘接口（参考 limpy01/townsquare 复盘视角与投票记录，结合事件溯源时间轴回放）
package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/engine"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/projection"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/stats"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/store"
)

// ReviewReminder represents a Storyteller reminder token shown on a player seat in review mode
// (inspired by limpy01/townsquare's stReminders).
type ReviewReminder struct {
	Text string `json:"text"`
	Kind string `json:"kind"` // "poison" | "drunk" | "protect" | "red_herring" | "master" | "demon" | "spy" | "dead"
}

// ReviewSeatRef identifies a player by seat and name.
type ReviewSeatRef struct {
	UserID     string `json:"user_id"`
	SeatNumber int    `json:"seat_number"`
	Name       string `json:"name"`
}

// ReviewPlayerSnapshot is a player's full Grimoire state at a given phase snapshot.
type ReviewPlayerSnapshot struct {
	UserID          string           `json:"user_id"`
	SeatNumber      int              `json:"seat_number"`
	Name            string           `json:"name"`
	TrueRole        string           `json:"true_role"`
	PerceivedRole   string           `json:"perceived_role"`
	RoleType        string           `json:"role_type"`
	Team            string           `json:"team"`
	Alive           bool             `json:"alive"`
	IsPoisoned      bool             `json:"is_poisoned"`
	IsDrunk         bool             `json:"is_drunk"`
	IsProtected     bool             `json:"is_protected"`
	IsDemon         bool             `json:"is_demon"`
	IsRedHerring    bool             `json:"is_red_herring"`
	ButlerMaster    int              `json:"butler_master_seat,omitempty"`
	SpyApparentRole string           `json:"spy_apparent_role,omitempty"`
	DeathCause      string           `json:"death_cause,omitempty"`
	DeathPhase      string           `json:"death_phase,omitempty"`
	StReminders     []ReviewReminder `json:"st_reminders"`
}

// ReviewPhaseSnapshot captures the full Grimoire circle at a specific milestone of the match.
type ReviewPhaseSnapshot struct {
	ID           string                 `json:"id"`
	Label        string                 `json:"label"`
	Phase        string                 `json:"phase"`
	NightCount   int                    `json:"night_count"`
	DayCount     int                    `json:"day_count"`
	Seq          int64                  `json:"seq"`
	Summary      string                 `json:"summary"`
	DemonID      string                 `json:"demon_id"`
	RedHerringID string                 `json:"red_herring_id,omitempty"`
	BluffRoles   []string               `json:"bluff_roles"`
	Players      []ReviewPlayerSnapshot `json:"players"`
}

// ReviewNightAction records one player's submitted night action.
type ReviewNightAction struct {
	UserID     string          `json:"user_id"`
	SeatNumber int             `json:"seat_number"`
	PlayerName string          `json:"player_name"`
	RoleID     string          `json:"role_id"`
	TrueRole   string          `json:"true_role"`
	Targets    []ReviewSeatRef `json:"targets"`
}

// ReviewNightEffect records one resolved night effect (poison, protect, kill, bounce, starpass, etc.).
type ReviewNightEffect struct {
	Type       string `json:"type"`
	UserID     string `json:"user_id"`
	SeatNumber int    `json:"seat_number"`
	PlayerName string `json:"player_name"`
	Detail     string `json:"detail"`
}

// ReviewNightInfo records one night.info message delivered to an info role.
type ReviewNightInfo struct {
	UserID     string `json:"user_id"`
	SeatNumber int    `json:"seat_number"`
	PlayerName string `json:"player_name"`
	RoleID     string `json:"role_id"`
	TrueRole   string `json:"true_role"`
	InfoType   string `json:"info_type"`
	Message    string `json:"message"`
	IsFalse    bool   `json:"is_false"`
	IsPoisoned bool   `json:"is_poisoned"`
	IsDrunk    bool   `json:"is_drunk"`
}

// ReviewNightLog groups all night actions, resolved effects, and delivered infos for one night.
type ReviewNightLog struct {
	Night   int                 `json:"night"`
	Label   string              `json:"label"`
	Actions []ReviewNightAction `json:"actions"`
	Effects []ReviewNightEffect `json:"effects"`
	Infos   []ReviewNightInfo   `json:"infos"`
}

// ReviewVoteRecord mirrors limpy01/townsquare's VoteHistoryModal table row.
type ReviewVoteRecord struct {
	Day           int             `json:"day"`
	TimestampMs   int64           `json:"timestamp_ms"`
	Nominator     ReviewSeatRef   `json:"nominator"`
	Nominee       ReviewSeatRef   `json:"nominee"`
	VotesFor      int             `json:"votes_for"`
	VotesAgainst  int             `json:"votes_against"`
	Threshold     int             `json:"threshold"`
	Result        string          `json:"result"` // "on_the_block" | "not_on_the_block" | "tied" | "virgin_triggered"
	Executed      bool            `json:"executed"`
	YesVoters     []ReviewSeatRef `json:"yes_voters"`
	NoVoters      []ReviewSeatRef `json:"no_voters"`
}

// ReviewSlayerShot records a daytime Slayer claim/shot.
type ReviewSlayerShot struct {
	Day     int           `json:"day"`
	Shooter ReviewSeatRef `json:"shooter"`
	Target  ReviewSeatRef `json:"target"`
	Result  string        `json:"result"`
}

// ReviewReport is the complete post-game God-view review bundle.
type ReviewReport struct {
	RoomID       string                   `json:"room_id"`
	Edition      string                   `json:"edition"`
	Winner       string                   `json:"winner"`
	WinReason    string                   `json:"win_reason"`
	Recap        string                   `json:"recap"`
	BluffRoles   []string                 `json:"bluff_roles"`
	RedHerringID string                   `json:"red_herring_id,omitempty"`
	FinalDemonID string                   `json:"final_demon_id"`
	Snapshots    []ReviewPhaseSnapshot    `json:"snapshots"`
	NightLogs    []ReviewNightLog         `json:"night_logs"`
	VoteHistory  []ReviewVoteRecord       `json:"vote_history"`
	SlayerShots  []ReviewSlayerShot       `json:"slayer_shots"`
	AIDecisions  []engine.AIDecisionEntry `json:"ai_decisions"`
}

func (s *Server) fetchReview(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	roomID := chi.URLParam(r, "room_id")

	ok, _, _ := s.store.IsMember(r.Context(), roomID, userID)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	events, err := s.store.LoadEventsUpTo(r.Context(), roomID, 0)
	if err != nil {
		http.Error(w, "failed to load room events", http.StatusInternalServerError)
		return
	}

	finalState := engine.NewState(roomID)
	for _, e := range events {
		var payload map[string]string
		_ = json.Unmarshal([]byte(e.PayloadJSON), &payload)
		finalState.Reduce(engine.EventPayload{
			Seq:     e.Seq,
			Type:    e.EventType,
			Actor:   e.ActorUserID,
			Payload: payload,
		})
	}

	viewer := projection.ViewerForState(finalState, userID)
	if finalState.Phase != engine.PhaseEnded && !viewer.IsDM {
		http.Error(w, "review is only available after the game has ended", http.StatusForbidden)
		return
	}

	report := buildReviewReport(roomID, events)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(report)
}

// fetchStatsReview allows anyone authorized for /v1/stats/history (valid passcode or JWT)
// to re-open the full God-view Grimoire review of any ALREADY-ENDED room persisted on disk.
// - Strictly blocks rooms that have NEVER finished a match (403) so live roles cannot leak.
// - If a room finished a match and later clicked "Rematch" (room.reset), serves the latest
//   completed game segment up to its game.ended event (never leaking the live rematch).
// - If the raw event log was cleaned/missing (legacy matches), synthesizes a clean Grimoire
//   summary report from match_history.json so old matches can still be viewed & poster-exported.
func (s *Server) fetchStatsReview(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeStatsRequest(r) {
		http.Error(w, "访问口令错误或未填写", http.StatusForbidden)
		return
	}
	roomID := chi.URLParam(r, "room_id")
	events, err := s.store.LoadEventsUpTo(r.Context(), roomID, 0)
	if err != nil || len(events) == 0 {
		if s.history != nil {
			if rec, ok := s.history.FindLatestByRoomID(roomID); ok {
				report := buildReviewFromMatchRecord(rec)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(report)
				return
			}
		}
		http.Error(w, "该对局的完整事件记录已清理或不存在", http.StatusNotFound)
		return
	}

	finalState := engine.NewState(roomID)
	lastEndedIdx := -1
	for i, e := range events {
		var payload map[string]string
		_ = json.Unmarshal([]byte(e.PayloadJSON), &payload)
		finalState.Reduce(engine.EventPayload{
			Seq:     e.Seq,
			Type:    e.EventType,
			Actor:   e.ActorUserID,
			Payload: payload,
		})
		if e.EventType == "game.ended" {
			lastEndedIdx = i
		}
	}

	reviewEvents := events
	if finalState.Phase != engine.PhaseEnded {
		if lastEndedIdx >= 0 {
			// Room finished a match earlier and was later reset for rematch; safely review that finished match!
			reviewEvents = events[:lastEndedIdx+1]
		} else {
			http.Error(w, "该房间尚未结束，暂不可查看上帝视角复盘", http.StatusForbidden)
			return
		}
	}

	report := buildReviewReport(roomID, reviewEvents)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(report)
}

func buildReviewFromMatchRecord(rec stats.MatchRecord) ReviewReport {
	players := make([]ReviewPlayerSnapshot, 0, len(rec.Players))
	finalDemonID := ""
	for _, p := range rec.Players {
		if p.IsDM {
			continue
		}
		roleType := "townsfolk"
		isDemon := false
		if r := game.GetRoleByID(p.TrueRole); r != nil {
			roleType = string(r.Type)
			isDemon = r.Type == game.RoleDemon
		}
		if isDemon {
			finalDemonID = p.UserID
		}
		perceived := p.PerceivedRole
		if perceived == "" {
			perceived = p.TrueRole
		}
		players = append(players, ReviewPlayerSnapshot{
			UserID:        p.UserID,
			SeatNumber:    p.SeatNumber,
			Name:          p.Nickname,
			TrueRole:      p.TrueRole,
			PerceivedRole: perceived,
			RoleType:      roleType,
			Team:          p.Team,
			Alive:         p.Alive,
			IsDrunk:       p.TrueRole == "drunk",
			IsDemon:       isDemon,
			StReminders:   []ReviewReminder{},
		})
	}
	sort.Slice(players, func(i, j int) bool {
		return players[i].SeatNumber < players[j].SeatNumber
	})
	return ReviewReport{
		RoomID:       rec.RoomID,
		Edition:      rec.Edition,
		Winner:       rec.Winner,
		WinReason:    rec.WinReason,
		Recap:        "（该历史对局的完整分夜事件流已过期，以下为历史战绩档案还原的终局魔典，仍支持生成战报长图。）",
		BluffRoles:   []string{},
		FinalDemonID: finalDemonID,
		Snapshots: []ReviewPhaseSnapshot{
			{
				ID:         "final",
				Label:      "终局魔典",
				Phase:      "ended",
				NightCount: rec.NightCount,
				DayCount:   rec.DayCount,
				Summary:    rec.WinReason,
				DemonID:    finalDemonID,
				BluffRoles: []string{},
				Players:    players,
			},
		},
		NightLogs:   []ReviewNightLog{},
		VoteHistory: []ReviewVoteRecord{},
		SlayerShots: []ReviewSlayerShot{},
		AIDecisions: []engine.AIDecisionEntry{},
	}
}

func buildReviewReport(roomID string, events []store.StoredEvent) ReviewReport {
	state := engine.NewState(roomID)
	deathCause := make(map[string]string)
	deathPhase := make(map[string]string)
	currentPhaseLabel := "开局"

	var snapshots []ReviewPhaseSnapshot
	nightLogMap := make(map[int]*ReviewNightLog)
	var nightNumbers []int
	getNightLog := func(n int) *ReviewNightLog {
		if n <= 0 {
			n = 1
		}
		if nl, ok := nightLogMap[n]; ok {
			return nl
		}
		label := fmt.Sprintf("第 %d 夜", n)
		if n == 1 {
			label = "第 1 夜（首夜）"
		}
		nl := &ReviewNightLog{
			Night:   n,
			Label:   label,
			Actions: []ReviewNightAction{},
			Effects: []ReviewNightEffect{},
			Infos:   []ReviewNightInfo{},
		}
		nightLogMap[n] = nl
		nightNumbers = append(nightNumbers, n)
		return nl
	}

	var voteHistory []ReviewVoteRecord
	var activeVote *ReviewVoteRecord
	var slayerShots []ReviewSlayerShot

	seatRef := func(uid string) ReviewSeatRef {
		p, ok := state.Players[uid]
		if !ok {
			return ReviewSeatRef{UserID: uid, Name: uid}
		}
		name := p.Name
		if name == "" {
			name = fmt.Sprintf("%d号", p.SeatNumber)
		}
		return ReviewSeatRef{
			UserID:     uid,
			SeatNumber: p.SeatNumber,
			Name:       name,
		}
	}

	var openingCaptured bool

	for _, e := range events {
		var payload map[string]string
		_ = json.Unmarshal([]byte(e.PayloadJSON), &payload)
		if payload == nil {
			payload = map[string]string{}
		}

		// When a room resets for a rematch, discard prior match review logs while keeping player roster in state
		if e.EventType == "room.reset" {
			state.Reduce(engine.EventPayload{
				Seq:     e.Seq,
				Type:    e.EventType,
				Actor:   e.ActorUserID,
				Payload: payload,
			})
			deathCause = make(map[string]string)
			deathPhase = make(map[string]string)
			currentPhaseLabel = "开局"
			snapshots = nil
			nightLogMap = make(map[int]*ReviewNightLog)
			nightNumbers = nil
			voteHistory = nil
			activeVote = nil
			slayerShots = nil
			openingCaptured = false
			continue
		}

		// Capture end-of-night snapshot right BEFORE phase.day resets/advances state
		if e.EventType == "phase.day" && state.NightCount > 0 {
			nLabel := fmt.Sprintf("第 %d 夜结算", state.NightCount)
			if state.NightCount == 1 {
				nLabel = "首夜结算"
			}
			snapshots = append(snapshots, capturePhaseSnapshot(
				fmt.Sprintf("night-%d", state.NightCount),
				nLabel,
				"night",
				state,
				e.Seq-1,
				buildNightSummary(nightLogMap[state.NightCount]),
				deathCause,
				deathPhase,
			))
		}

		// Capture end-of-day snapshot right BEFORE poison.cleared / phase.night clears day flags
		if e.EventType == "phase.night" && state.DayCount > 0 {
			dLabel := fmt.Sprintf("第 %d 天结算", state.DayCount)
			snapshots = append(snapshots, capturePhaseSnapshot(
				fmt.Sprintf("day-%d", state.DayCount),
				dLabel,
				"day",
				state,
				e.Seq-1,
				buildDaySummary(state.DayCount, state.ExecutedToday, state.Players),
				deathCause,
				deathPhase,
			))
		}

		state.Reduce(engine.EventPayload{
			Seq:     e.Seq,
			Type:    e.EventType,
			Actor:   e.ActorUserID,
			Payload: payload,
		})

		switch e.EventType {
		case "phase.first_night":
			currentPhaseLabel = "第 1 夜"
			if !openingCaptured {
				openingCaptured = true
				snapshots = append(snapshots, capturePhaseSnapshot(
					"setup",
					"开局身份",
					"setup",
					state,
					e.Seq,
					"全员初始身份、恶魔伪装与占卜师天敌分配完成",
					deathCause,
					deathPhase,
				))
			}

		case "phase.night":
			currentPhaseLabel = fmt.Sprintf("第 %d 夜", state.NightCount)

		case "phase.day":
			currentPhaseLabel = fmt.Sprintf("第 %d 天", state.DayCount)

		case "night.action.completed":
			uid := payload["user_id"]
			roleID := payload["role_id"]
			var targetIDs []string
			if rawTargets := payload["targets"]; rawTargets != "" {
				_ = json.Unmarshal([]byte(rawTargets), &targetIDs)
			}
			targets := make([]ReviewSeatRef, 0, len(targetIDs))
			for _, tid := range targetIDs {
				targets = append(targets, seatRef(tid))
			}
			p := state.Players[uid]
			nl := getNightLog(state.NightCount)
			nl.Actions = append(nl.Actions, ReviewNightAction{
				UserID:     uid,
				SeatNumber: p.SeatNumber,
				PlayerName: seatRef(uid).Name,
				RoleID:     roleID,
				TrueRole:   p.TrueRole,
				Targets:    targets,
			})

		case "player.poisoned":
			uid := payload["user_id"]
			ref := seatRef(uid)
			nl := getNightLog(state.NightCount)
			nl.Effects = append(nl.Effects, ReviewNightEffect{
				Type:       "poison",
				UserID:     uid,
				SeatNumber: ref.SeatNumber,
				PlayerName: ref.Name,
				Detail:     fmt.Sprintf("投毒者对 %d号(%s) 下毒", ref.SeatNumber, ref.Name),
			})

		case "poison.rollback":
			uid := payload["user_id"]
			ref := seatRef(uid)
			nl := getNightLog(state.NightCount)
			nl.Effects = append(nl.Effects, ReviewNightEffect{
				Type:       "poison_rollback",
				UserID:     uid,
				SeatNumber: ref.SeatNumber,
				PlayerName: ref.Name,
				Detail:     fmt.Sprintf("投毒者当晚死亡，%d号(%s) 中毒状态回滚", ref.SeatNumber, ref.Name),
			})

		case "player.protected":
			uid := payload["user_id"]
			ref := seatRef(uid)
			nl := getNightLog(state.NightCount)
			nl.Effects = append(nl.Effects, ReviewNightEffect{
				Type:       "protect",
				UserID:     uid,
				SeatNumber: ref.SeatNumber,
				PlayerName: ref.Name,
				Detail:     fmt.Sprintf("僧侣保护了 %d号(%s)", ref.SeatNumber, ref.Name),
			})

		case "player.died", "player.executed":
			uid := payload["user_id"]
			cause := payload["cause"]
			if e.EventType == "player.executed" && cause == "" {
				cause = "execution"
			}
			if deathCause[uid] == "" {
				deathCause[uid] = cause
				deathPhase[uid] = currentPhaseLabel
			}
			if state.Phase == engine.PhaseNight || state.Phase == engine.PhaseFirstNight {
				ref := seatRef(uid)
				nl := getNightLog(state.NightCount)
				nl.Effects = append(nl.Effects, ReviewNightEffect{
					Type:       "death",
					UserID:     uid,
					SeatNumber: ref.SeatNumber,
					PlayerName: ref.Name,
					Detail:     fmt.Sprintf("%d号(%s) 死亡（%s）", ref.SeatNumber, ref.Name, formatDeathCauseCN(cause)),
				})
			}

		case "demon.changed":
			oldRef := seatRef(payload["old_demon"])
			newRef := seatRef(payload["new_demon"])
			if state.Phase == engine.PhaseNight || state.Phase == engine.PhaseFirstNight {
				nl := getNightLog(state.NightCount)
				nl.Effects = append(nl.Effects, ReviewNightEffect{
					Type:       "demon_changed",
					UserID:     newRef.UserID,
					SeatNumber: newRef.SeatNumber,
					PlayerName: newRef.Name,
					Detail:     fmt.Sprintf("恶魔易主：%d号(%s) → %d号(%s) 成为新小恶魔", oldRef.SeatNumber, oldRef.Name, newRef.SeatNumber, newRef.Name),
				})
			}

		case "night.info":
			uid := payload["user_id"]
			p := state.Players[uid]
			nl := getNightLog(state.NightCount)
			nl.Infos = append(nl.Infos, ReviewNightInfo{
				UserID:     uid,
				SeatNumber: p.SeatNumber,
				PlayerName: seatRef(uid).Name,
				RoleID:     payload["role_id"],
				TrueRole:   p.TrueRole,
				InfoType:   payload["info_type"],
				Message:    payload["message"],
				IsFalse:    payload["is_false"] == "true",
				IsPoisoned: p.IsPoisoned,
				IsDrunk:    p.TrueRole == "drunk",
			})

		case "nomination.created":
			nominatorID := payload["nominator_user_id"]
			if nominatorID == "" {
				nominatorID = e.ActorUserID
			}
			nomineeID := payload["nominee"]
			threshold := 0
			if state.Nomination != nil {
				threshold = state.Nomination.Threshold
			}
			rec := ReviewVoteRecord{
				Day:         state.DayCount,
				TimestampMs: e.ServerTime.UnixMilli(),
				Nominator:   seatRef(nominatorID),
				Nominee:     seatRef(nomineeID),
				Threshold:   threshold,
				YesVoters:   []ReviewSeatRef{},
				NoVoters:    []ReviewSeatRef{},
			}
			activeVote = &rec

		case "vote.cast":
			if activeVote != nil {
				ref := seatRef(e.ActorUserID)
				if payload["vote"] == "yes" {
					activeVote.VotesFor++
					activeVote.YesVoters = append(activeVote.YesVoters, ref)
				} else {
					activeVote.VotesAgainst++
					activeVote.NoVoters = append(activeVote.NoVoters, ref)
				}
			}

		case "nomination.resolved":
			if activeVote != nil {
				res := payload["result"]
				if payload["reason"] == "virgin_triggered" {
					res = "virgin_triggered"
				}
				activeVote.Result = res
				if vf, err := strconv.Atoi(payload["votes_for"]); err == nil && vf > activeVote.VotesFor {
					activeVote.VotesFor = vf
				}
				voteHistory = append(voteHistory, *activeVote)
				activeVote = nil
			}

		case "execution.resolved":
			if payload["result"] == "executed" {
				execUID := payload["executed"]
				for i := len(voteHistory) - 1; i >= 0; i-- {
					if voteHistory[i].Day == state.DayCount && voteHistory[i].Nominee.UserID == execUID {
						voteHistory[i].Executed = true
						break
					}
				}
			}

		case "slayer.shot":
			slayerShots = append(slayerShots, ReviewSlayerShot{
				Day:     state.DayCount,
				Shooter: seatRef(e.ActorUserID),
				Target:  seatRef(payload["target"]),
				Result:  payload["result"],
			})
		}
	}

	// Capture final game-over snapshot
	finalSummary := fmt.Sprintf("%s（%s）", formatWinnerCN(state.Winner), state.WinReason)
	snapshots = append(snapshots, capturePhaseSnapshot(
		"ended",
		"终局魔典",
		"ended",
		state,
		state.LastSeq,
		finalSummary,
		deathCause,
		deathPhase,
	))

	sort.Ints(nightNumbers)
	nightLogs := make([]ReviewNightLog, 0, len(nightNumbers))
	for _, n := range nightNumbers {
		nightLogs = append(nightLogs, *nightLogMap[n])
	}

	if voteHistory == nil {
		voteHistory = []ReviewVoteRecord{}
	}
	if slayerShots == nil {
		slayerShots = []ReviewSlayerShot{}
	}
	aiDecisions := state.AIDecisionLog
	if aiDecisions == nil {
		aiDecisions = []engine.AIDecisionEntry{}
	}

	return ReviewReport{
		RoomID:       roomID,
		Edition:      state.Edition,
		Winner:       state.Winner,
		WinReason:    state.WinReason,
		Recap:        state.GameRecap,
		BluffRoles:   state.BluffRoles,
		RedHerringID: state.RedHerringID,
		FinalDemonID: state.DemonID,
		Snapshots:    snapshots,
		NightLogs:    nightLogs,
		VoteHistory:  voteHistory,
		SlayerShots:  slayerShots,
		AIDecisions:  aiDecisions,
	}
}

func capturePhaseSnapshot(
	id, label, phase string,
	state engine.State,
	seq int64,
	summary string,
	deathCause, deathPhase map[string]string,
) ReviewPhaseSnapshot {
	players := make([]ReviewPlayerSnapshot, 0, len(state.Players))
	for uid, p := range state.Players {
		if p.IsDM {
			continue
		}
		roleType := ""
		if r := game.GetRoleByID(p.TrueRole); r != nil {
			roleType = string(r.Type)
		}
		isDrunk := p.TrueRole == "drunk"
		isPoisoned := p.IsPoisoned
		if state.Edition == string(game.EditionSectsAndViolet) {
			// Sects & Violets keeps some malfunction state dynamically (No Dashii neighbours,
			// Vigormortis-poisoned, Snake-Charmed ex-Demon, Sweetheart/Philosopher drunk), so the
			// static IsPoisoned flag alone under-reports poison in the post-game review.
			if snvPoisoned, snvDrunk := engine.SnVMalfunctionStatus(state, uid); snvPoisoned || snvDrunk {
				isPoisoned = isPoisoned || snvPoisoned
				isDrunk = isDrunk || snvDrunk
			}
		}
		isDemon := uid == state.DemonID
		isRedHerring := uid == state.RedHerringID
		butlerMasterSeat := 0
		if p.ButlerMaster != "" {
			if mp, ok := state.Players[p.ButlerMaster]; ok {
				butlerMasterSeat = mp.SeatNumber
			}
		}

		// Build Storyteller reminder tokens (like limpy01/townsquare stReminders)
		var reminders []ReviewReminder
		if isDrunk {
			perceivedName := p.Role
			if r := game.GetRoleByID(p.Role); r != nil && r.NameCN != "" {
				perceivedName = r.NameCN
			}
			reminders = append(reminders, ReviewReminder{
				Text: fmt.Sprintf("醉酒→%s", perceivedName),
				Kind: "drunk",
			})
		}
		if isPoisoned {
			reminders = append(reminders, ReviewReminder{Text: "中毒", Kind: "poison"})
		}
		if p.IsProtected {
			reminders = append(reminders, ReviewReminder{Text: "被保护", Kind: "protect"})
		}
		if isRedHerring {
			reminders = append(reminders, ReviewReminder{Text: "占卜天敌", Kind: "red_herring"})
		}
		if butlerMasterSeat > 0 {
			reminders = append(reminders, ReviewReminder{
				Text: fmt.Sprintf("主人:%d号", butlerMasterSeat),
				Kind: "master",
			})
		}
		if p.TrueRole == "spy" && p.SpyApparentRole != "" {
			appName := p.SpyApparentRole
			if r := game.GetRoleByID(p.SpyApparentRole); r != nil && r.NameCN != "" {
				appName = r.NameCN
			}
			reminders = append(reminders, ReviewReminder{
				Text: fmt.Sprintf("伪装:%s", appName),
				Kind: "spy",
			})
		}
		if isDemon && p.TrueRole == "imp" {
			reminders = append(reminders, ReviewReminder{Text: "恶魔", Kind: "demon"})
		}
		if state.SnV != nil && state.SnV.CerenovusTargetID == uid && state.SnV.CerenovusMadRole != "" {
			madCN := state.SnV.CerenovusMadRole
			if r := game.GetRoleByID(madCN); r != nil && r.NameCN != "" {
				madCN = r.NameCN
			}
			reminders = append(reminders, ReviewReminder{
				Text: fmt.Sprintf("疯狂→%s", madCN),
				Kind: "poison",
			})
		}
		if p.TrueRole == "mutant" {
			reminders = append(reminders, ReviewReminder{
				Text: "忌跳外来者",
				Kind: "drunk",
			})
		}
		if p.TrueRole == "mezepheles" && state.Exp != nil && state.Exp.MezephelesWord != "" {
			reminders = append(reminders, ReviewReminder{
				Text: fmt.Sprintf("密语:%s", state.Exp.MezephelesWord),
				Kind: "spy",
			})
		}
		if state.Exp != nil && state.Exp.MezephelesConvertedID == uid {
			reminders = append(reminders, ReviewReminder{
				Text: "密语转邪",
				Kind: "demon",
			})
		}
		if !p.Alive && deathCause[uid] != "" {
			reminders = append(reminders, ReviewReminder{
				Text: formatDeathCauseCN(deathCause[uid]),
				Kind: "dead",
			})
		}
		if reminders == nil {
			reminders = []ReviewReminder{}
		}

		name := p.Name
		if name == "" {
			name = fmt.Sprintf("玩家%d", p.SeatNumber)
		}

		players = append(players, ReviewPlayerSnapshot{
			UserID:          uid,
			SeatNumber:      p.SeatNumber,
			Name:            name,
			TrueRole:        p.TrueRole,
			PerceivedRole:   p.Role,
			RoleType:        roleType,
			Team:            p.Team,
			Alive:           p.Alive,
			IsPoisoned:      isPoisoned,
			IsDrunk:         isDrunk,
			IsProtected:     p.IsProtected,
			IsDemon:         isDemon,
			IsRedHerring:    isRedHerring,
			ButlerMaster:    butlerMasterSeat,
			SpyApparentRole: p.SpyApparentRole,
			DeathCause:      deathCause[uid],
			DeathPhase:      deathPhase[uid],
			StReminders:     reminders,
		})
	}

	sort.Slice(players, func(i, j int) bool {
		return players[i].SeatNumber < players[j].SeatNumber
	})

	bluffs := make([]string, len(state.BluffRoles))
	copy(bluffs, state.BluffRoles)

	return ReviewPhaseSnapshot{
		ID:           id,
		Label:        label,
		Phase:        phase,
		NightCount:   state.NightCount,
		DayCount:     state.DayCount,
		Seq:          seq,
		Summary:      summary,
		DemonID:      state.DemonID,
		RedHerringID: state.RedHerringID,
		BluffRoles:   bluffs,
		Players:      players,
	}
}

func buildNightSummary(nl *ReviewNightLog) string {
	if nl == nil {
		return "平安夜"
	}
	deaths := 0
	for _, ef := range nl.Effects {
		if ef.Type == "death" {
			deaths++
		}
	}
	if deaths == 0 {
		return fmt.Sprintf("平安夜 · 分发 %d 条信息", len(nl.Infos))
	}
	return fmt.Sprintf("当夜 %d 人死亡 · 分发 %d 条信息", deaths, len(nl.Infos))
}

func buildDaySummary(day int, executedUID string, players map[string]engine.Player) string {
	if executedUID == "" {
		return fmt.Sprintf("第 %d 天无处决", day)
	}
	if p, ok := players[executedUID]; ok {
		return fmt.Sprintf("第 %d 天处决了 %d号(%s)", day, p.SeatNumber, p.Name)
	}
	return fmt.Sprintf("第 %d 天发生处决", day)
}

func formatDeathCauseCN(cause string) string {
	switch cause {
	case "demon":
		return "恶魔夜杀"
	case "demon_mayor_bounce":
		return "镇长弹刀"
	case "starpass":
		return "恶魔自刀传位"
	case "execution":
		return "白天处决"
	case "slayer":
		return "猎手击杀"
	case "virgin_ability":
		return "贞洁者处决"
	case "assassin":
		return "刺客必杀"
	case "gambler":
		return "赌徒猜错死亡"
	case "gossip":
		return "造谣者生效死亡"
	case "godfather":
		return "教父复仇夜杀"
	case "grandmother":
		return "祖母随孙子殉情"
	case "moonchild":
		return "月之子指认死亡"
	case "madness":
		return "打破疯狂处决"
	case "tinker":
		return "修补匠意外死亡"
	case "witch_curse":
		return "女巫诅咒死亡"
	case "fanggu_jump":
		return "方古转生"
	case "storyteller":
		return "说书人裁决"
	default:
		if cause == "" {
			return "死亡"
		}
		return cause
	}
}

func formatWinnerCN(winner string) string {
	if winner == "good" {
		return "善良阵营获胜"
	}
	if winner == "evil" {
		return "邪恶阵营获胜"
	}
	return "对局结束"
}
