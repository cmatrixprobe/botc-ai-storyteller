// Package subagent AI 说书人平衡裁决器（StorytellerJudge 的 LLM 实现）
//
// [IN]  internal/agent/llm（OpenAI 兼容 / Gemini 路由）
// [IN]  internal/game（StorytellerJudge 接口与规则数据）
// [OUT] agent（judge_factory.go 实例化）
// [POS] 负责《暗流涌动》主观裁决点的动态平衡与硬规则校验
package subagent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/agent/llm"
	"github.com/qingchang/Blood-on-the-Clocktower-auto-dm/internal/game"
)

const (
	judgeCallTimeout  = 25 * time.Second
	setupJudgeTimeout = 10 * time.Second
)

const storytellerJudgeSystemPrompt = `你是一名经验丰富的《血染钟楼》（Blood on the Clocktower）资深说书人。

核心执裁原则（平衡局势 > 机械随机）：
1. 终极目标是让好人与邪恶阵营博弈胶着、最好能打到最后 3 人决赛圈（Final 3），避免任何一方前两天一边倒崩盘。
2. 每次做主观裁决前，先评估当前局势：
   - 看存活好人 vs 存活邪恶比例、关键好人信息位是否健在且清醒、爪牙或恶魔是否陷入劣势；
   - 如果好人信息过多占优 → 适度通过醉酒/中毒假信息、陌客误判、间谍伪装或镇长弹刀帮邪恶阵营制造迷雾；
   - 如果邪恶占优或好人几乎没有有效线索 → 给醉酒/中毒玩家温和/偏小的假信息（仍必须与真实答案不同，不要直接给出真实答案浪费投毒者行动）、减少陌客/间谍干扰，帮好人保留推理空间。
3. 假信息必须“合情合理、有迷惑性”，像真人说书人精心设计的误导，而不是一眼假；同时必须确实是与真实结果不同的假信息。
4. 严格遵守规则约束：所有返回的 user_id 和 role_id 必须严格来自输入提供的候选列表，禁止编造 ID。
5. 快速果断决策，避免冗长推演；reasoning 严格控制在 25 字以内；只输出单个纯 JSON 对象，不要附加 markdown 代码块或额外解释文字。`

// AIStorytellerJudge implements game.StorytellerJudge using an LLM router with strict validation.
type AIStorytellerJudge struct {
	router  *llm.Router
	timeout time.Duration
}

// NewAIStorytellerJudge creates a new LLM-backed Storyteller judge.
func NewAIStorytellerJudge(router *llm.Router) *AIStorytellerJudge {
	return &AIStorytellerJudge{
		router:  router,
		timeout: judgeCallTimeout,
	}
}

func (j *AIStorytellerJudge) callJSON(ctx context.Context, userPrompt string, dst interface{}) error {
	if j == nil || j.router == nil {
		return fmt.Errorf("storyteller judge router not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, j.timeout)
	defer cancel()

	raw, err := j.router.SimpleChat(callCtx, llm.TaskReasoning, storytellerJudgeSystemPrompt, userPrompt)
	if err != nil {
		return fmt.Errorf("judge llm call: %w", err)
	}
	jsonStr := extractJSON(raw)
	if err := json.Unmarshal([]byte(jsonStr), dst); err != nil {
		return fmt.Errorf("judge parse json: %w (raw=%q)", err, truncateStr(raw, 200))
	}
	return nil
}

// JudgeSetup asks the LLM to choose balanced opening parameters (red herring, bluffs, spy/drunk disguises).
func (j *AIStorytellerJudge) JudgeSetup(ctx context.Context, req game.SetupJudgeRequest) (*game.SetupJudgeDecision, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	setupCtx, cancel := context.WithTimeout(ctx, setupJudgeTimeout)
	defer cancel()
	ctx = setupCtx
	reqJSON, _ := json.Marshal(req)
	prompt := fmt.Sprintf(`当前任务：开局平衡布置（Setup）。
输入数据（JSON）：
%s

请你作为说书人完成以下平衡布置：
- bluff_roles：从 out_of_play_townsfolk 与 out_of_play_outsiders（不含 drunk）中挑选 3 个不重复的角色给恶魔做伪装，既能让邪恶方有合理身份可跳，又不要全给最强信息位导致好人无解。
- red_herring_id：仅当 has_fortune_teller=true 时，从 good_red_herring_pool 中选 1 个作为占卜师天敌（推荐选容易引发讨论但不至于毁掉好人推理的座位）。
- spy_apparent_role：仅当 has_spy=true 时，从 out_of_play_townsfolk 与 out_of_play_outsiders 中选 1 个作为间谍默认表观善良角色。
- drunk_perceived_role：仅当 has_drunk=true 时，从 out_of_play_townsfolk 中选 1 个作为酒鬼误以为的镇民角色（优选有互动乐趣的信息位或功能位）。

严格输出 JSON：
{
  "red_herring_id": "string或空",
  "bluff_roles": ["role1", "role2", "role3"],
  "spy_apparent_role": "string或空",
  "drunk_perceived_role": "string或空",
  "reasoning": "简短中文平衡理由（30字内）"
}`, string(reqJSON))

	var dec game.SetupJudgeDecision
	if err := j.callJSON(ctx, prompt, &dec); err != nil {
		return nil, err
	}

	// Sanitize and validate every field against legal candidate pools.
	goodPool := toSet(req.GoodRedHerringPool)
	if !req.HasFortuneTeller || !goodPool[dec.RedHerringID] {
		dec.RedHerringID = ""
	}

	townPool := toSet(req.OutOfPlayTownsfolk)
	goodOutPool := toSet(req.OutOfPlayTownsfolk)
	for _, id := range req.OutOfPlayOutsiders {
		if id != "drunk" {
			goodOutPool[id] = true
		}
	}

	if !req.HasDrunk || !townPool[dec.DrunkPerceivedRole] {
		dec.DrunkPerceivedRole = ""
	}
	// If Drunk takes a townsfolk role, avoid handing the exact same role as a demon bluff.
	if dec.DrunkPerceivedRole != "" {
		delete(goodOutPool, dec.DrunkPerceivedRole)
	}

	validBluffs := make([]string, 0, 3)
	seenBluff := make(map[string]bool)
	for _, id := range dec.BluffRoles {
		if goodOutPool[id] && !seenBluff[id] {
			seenBluff[id] = true
			validBluffs = append(validBluffs, id)
			if len(validBluffs) == 3 {
				break
			}
		}
	}
	dec.BluffRoles = validBluffs

	allGoodOutPool := toSet(req.OutOfPlayTownsfolk)
	for _, id := range req.OutOfPlayOutsiders {
		allGoodOutPool[id] = true
	}
	if !req.HasSpy || !allGoodOutPool[dec.SpyApparentRole] {
		dec.SpyApparentRole = ""
	}

	slog.Info("ai.judge: setup balanced",
		"red_herring", dec.RedHerringID,
		"bluffs", dec.BluffRoles,
		"drunk_role", dec.DrunkPerceivedRole,
		"spy_role", dec.SpyApparentRole,
		"reasoning", dec.Reasoning)
	return &dec, nil
}

// JudgeMalfunctioningInfo asks the LLM to craft believable, balancing info for a drunk/poisoned player.
func (j *AIStorytellerJudge) JudgeMalfunctioningInfo(ctx context.Context, req game.MalfunctionInfoRequest) (*game.MalfunctionInfoDecision, error) {
	reqJSON, _ := json.Marshal(req)

	var schemaHint string
	switch req.RoleID {
	case "washerwoman", "investigator":
		schemaHint = `返回 JSON：{"player_ids": ["uid1", "uid2"], "role_id": "从allowed_role_ids选1个", "reasoning": "中文平衡理由"}
要求：player_ids 必须包含 2 个不同的、来自 candidate_user_ids 的玩家ID（顺序也要自然，不要总把某类玩家放前面），且这 2 名玩家的真实角色都不能等于你选择的 role_id（确保是真正的假信息）。`
	case "librarian":
		schemaHint = `返回 JSON：{"no_outsiders": false, "player_ids": ["uid1", "uid2"], "role_id": "从allowed_role_ids选1个", "reasoning": "中文平衡理由"}
要求：若场上真实没有外来者，禁止返回 no_outsiders=true，必须伪造 2 名玩家和 1 个外来者；若 no_outsiders=false，则 player_ids 必须包含 2 个来自 candidate_user_ids 的不同玩家 ID，role_id 来自 allowed_role_ids，且这 2 名玩家的真实角色都不能等于 role_id。`
	case "chef":
		schemaHint = fmt.Sprintf(`返回 JSON：{"count": 整数(%d到%d之间), "reasoning": "中文平衡理由"}
要求：count 必须严格不等于真实相邻邪恶对数（给出合情合理的错误数字）。`, req.MinCount, req.MaxCount)
	case "empath":
		schemaHint = fmt.Sprintf(`返回 JSON：{"count": 整数(%d到%d之间), "reasoning": "中文平衡理由"}
要求：count 必须严格不等于真实邪恶邻座数！特别地，当真实值为 1 且邻座含恶魔或邪恶玩家时，优先考虑给 0 帮邪恶隐藏（或给 2 嫁祸善良邻座），禁止返回与真实值相同的数字。`, req.MinCount, req.MaxCount)
	case "fortuneteller":
		schemaHint = `返回 JSON：{"has_demon": true或false, "reasoning": "中文平衡理由"}
要求：has_demon 必须与真实查验结果相反。`
	case "undertaker", "ravenkeeper":
		schemaHint = `返回 JSON：{"role_id": "从allowed_role_ids选1个", "reasoning": "中文平衡理由"}
要求：role_id 必须来自 allowed_role_ids（已排除目标真实角色），选择合情合理的误导角色。`
	default:
		return nil, fmt.Errorf("unsupported malfunctioning role for judge: %s", req.RoleID)
	}

	prompt := fmt.Sprintf(`当前任务：醉酒/中毒信息位假信息平衡裁决。
角色 %s（座位 %d，醉酒=%v，中毒=%v）今晚触发信息能力，真实情况参考：%s。
完整魔典与候选范围（JSON）：
%s

硬性要求：你给出的结果必须与真实情况不同（禁止返回真实答案！），在此前提下根据当前局势选择最有迷惑性、最平衡的假信息。
%s`, req.RoleID, req.ActorSeat, req.IsDrunk, req.IsPoisoned, req.TrueSummary, string(reqJSON), schemaHint)

	var dec game.MalfunctionInfoDecision
	if err := j.callJSON(ctx, prompt, &dec); err != nil {
		return nil, err
	}

	if err := validateMalfunctionDecision(req, &dec); err != nil {
		return nil, err
	}

	slog.Info("ai.judge: malfunctioning info balanced",
		"role", req.RoleID, "actor", req.ActorUserID,
		"is_drunk", req.IsDrunk, "is_poisoned", req.IsPoisoned,
		"reasoning", dec.Reasoning)
	return &dec, nil
}

// JudgeMisregistration asks whether Recluse or Spy should misregister for an ability check.
func (j *AIStorytellerJudge) JudgeMisregistration(ctx context.Context, req game.MisregistrationRequest) (*game.MisregistrationDecision, error) {
	reqJSON, _ := json.Marshal(req)
	roleRule := "若 need_specific_role=true 且 should_misregister=true，则 apparent_role_id 必须从 allowed_role_ids 中选 1 个；否则留空。"
	prompt := fmt.Sprintf(`当前任务：%s（座位 %d）被 %s 探测时的误判裁决。
输入数据（JSON）：
%s

规则说明：
- 若 subject_role="recluse"（陌客）：你可以决定他本次是否被探测为邪恶/爪牙/恶魔（should_misregister=true 表示误判为邪恶）。
- 若 subject_role="spy"（间谍）：你可以决定他本次是否被探测为善良/村民/外来者（should_misregister=true 表示伪装为善良）。
- %s

请结合当前好坏阵营优势做出平衡裁决，严格输出 JSON：
{"should_misregister": true或false, "apparent_role_id": "string或空", "reasoning": "简短中文平衡理由（30字内）"}`,
		req.SubjectRole, req.SubjectSeat, req.ObserverRole, string(reqJSON), roleRule)

	var dec game.MisregistrationDecision
	if err := j.callJSON(ctx, prompt, &dec); err != nil {
		return nil, err
	}

	if dec.ShouldMisregister && req.NeedSpecificRole {
		allowed := toSet(req.AllowedRoleIDs)
		if !allowed[dec.ApparentRoleID] {
			return nil, fmt.Errorf("invalid apparent_role_id %q for %s", dec.ApparentRoleID, req.SubjectRole)
		}
	} else {
		dec.ApparentRoleID = ""
	}

	slog.Info("ai.judge: misregistration decided",
		"subject", req.SubjectRole, "observer", req.ObserverRole,
		"misregister", dec.ShouldMisregister, "apparent_role", dec.ApparentRoleID,
		"reasoning", dec.Reasoning)
	return &dec, nil
}

// JudgeMayorBounce asks whether an Imp attack on an unpoisoned Mayor bounces and to whom.
func (j *AIStorytellerJudge) JudgeMayorBounce(ctx context.Context, req game.MayorBounceRequest) (*game.MayorBounceDecision, error) {
	reqJSON, _ := json.Marshal(req)
	prompt := fmt.Sprintf(`当前任务：镇长（Mayor）夜晚被恶魔攻击时的弹刀裁决。
输入数据（JSON）：
%s

规则说明：
- 镇长在夜晚被恶魔攻击时，说书人可以决定是否将死亡转移给另一名存活玩家（should_bounce=true 且从 candidate_target_ids 中选 1 名 bounce_target_id），或让镇长本人死亡（should_bounce=false）。
- 平衡建议：通常在早期/中期弹刀给一名非核心或可制造悬念的存活玩家，保护镇长能力延续；若弹刀会导致邪恶阵营瞬间崩溃或好人直接靠 3 人镇长胜出过早终局，请审慎选择目标或允许镇长死亡。

严格输出 JSON：
{"should_bounce": true或false, "bounce_target_id": "candidate_target_ids之一或空", "reasoning": "简短中文平衡理由（30字内）"}`, string(reqJSON))

	var dec game.MayorBounceDecision
	if err := j.callJSON(ctx, prompt, &dec); err != nil {
		return nil, err
	}

	if dec.ShouldBounce {
		allowed := toSet(req.CandidateTargetIDs)
		if !allowed[dec.BounceTargetID] {
			return nil, fmt.Errorf("invalid mayor bounce target %q", dec.BounceTargetID)
		}
	} else {
		dec.BounceTargetID = ""
	}

	slog.Info("ai.judge: mayor bounce decided",
		"should_bounce", dec.ShouldBounce, "target", dec.BounceTargetID,
		"reasoning", dec.Reasoning)
	return &dec, nil
}

// JudgeBMRDecision handles subjective Bad Moon Rising Storyteller rulings with strict candidate validation.
func (j *AIStorytellerJudge) JudgeBMRDecision(ctx context.Context, req game.BMRDecisionRequest) (*game.BMRDecisionResult, error) {
	reqJSON, _ := json.Marshal(req)
	var taskDesc string
	switch req.Kind {
	case "sailor_drunk":
		taskDesc = `水手（Sailor）今晚与一名善良玩家共饮。请从 candidate_user_ids（水手本人或目标玩家）中选 1 人作为 chosen_user_id 使其醉酒直到黄昏，保持好坏阵营平衡。`
	case "innkeeper_drunk":
		taskDesc = `旅店老板（Innkeeper）今晚保护了 2 名玩家，必须使其中 1 人醉酒直到黄昏。请从 candidate_user_ids 中选 1 人作为 chosen_user_id。`
	case "gossip_truth":
		taskDesc = fmt.Sprintf(`造谣者（Gossip）今天公开声明：%q。请严格对照完整魔典事实判断该声明在今天发表时是否为真（bool_result=true 表示为真，false 表示为假）。若为真，请从 candidate_user_ids 中挑选 1 名最能平衡局势的存活玩家作为 chosen_user_id 今晚死亡；若为假，chosen_user_id 留空。`, req.Statement)
	case "pacifist_save":
		taskDesc = `一名善良玩家今天被处决，场上有清醒的和平主义者（Pacifist）。请决定是否发动和平主义者保下该善良玩家（bool_result=true 表示免死，false 表示正常处决死亡）。`
	case "shabaloth_regurgitate":
		taskDesc = `沙巴洛斯（Shabaloth）昨晚杀死的死亡玩家在 candidate_user_ids 中。请决定今晚是否反刍复活其中 1 人（bool_result=true 并填 chosen_user_id；不复活则 bool_result=false 且 chosen_user_id 留空）。`
	case "tinker_death":
		taskDesc = `场上有存活的修补匠（Tinker）。请决定今晚是否让修补匠意外死亡以制造死亡数悬念（bool_result=true 表示死亡，false 表示存活；不要在首夜或刚开局就轻易杀死）。`
	default:
		return nil, fmt.Errorf("unknown BMR judge kind: %s", req.Kind)
	}

	prompt := fmt.Sprintf(`当前任务：《黯月初升》（Bad Moon Rising）说书人平衡裁决（%s）。
%s

完整魔典与候选数据（JSON）：
%s

严格输出 JSON：
{"bool_result": true或false, "chosen_user_id": "candidate_user_ids之一或空", "reasoning": "简短中文平衡理由（30字内）"}`,
		req.Kind, taskDesc, string(reqJSON))

	var dec game.BMRDecisionResult
	if err := j.callJSON(ctx, prompt, &dec); err != nil {
		return nil, err
	}

	candSet := toSet(req.CandidateUserIDs)
	switch req.Kind {
	case "sailor_drunk", "innkeeper_drunk":
		if !candSet[dec.ChosenUserID] {
			return nil, fmt.Errorf("invalid chosen_user_id %q for %s", dec.ChosenUserID, req.Kind)
		}
	case "gossip_truth", "shabaloth_regurgitate":
		if dec.BoolResult && !candSet[dec.ChosenUserID] {
			return nil, fmt.Errorf("invalid chosen_user_id %q for %s", dec.ChosenUserID, req.Kind)
		}
		if !dec.BoolResult {
			dec.ChosenUserID = ""
		}
	}

	slog.Info("ai.judge: bmr decision made",
		"kind", req.Kind, "bool", dec.BoolResult, "chosen", dec.ChosenUserID, "reasoning", dec.Reasoning)
	return &dec, nil
}

// JudgeSnVDecision handles creative/subjective Sects & Violets rulings (Artist yes/no, Savant 2 statements, Madness).
func (j *AIStorytellerJudge) JudgeSnVDecision(ctx context.Context, req game.SnVDecisionRequest) (*game.SnVDecisionResult, error) {
	reqForPrompt := req
	reqForPrompt.RecentMessages = nil
	reqJSON, _ := json.Marshal(reqForPrompt)
	var taskDesc string
	switch req.Kind {
	case "artist_question":
		var answerRule string
		if req.VortoxActive || req.IsMalfunction {
			answerRule = "当前 vortox_active=true 或 is_malfunction=true：你必须返回与客观真实答案**相反**的错误答案（真实为是则返回 false，真实为否则返回 true）。"
		} else {
			answerRule = "当前 vortox_active=false 且 is_malfunction=false（即使魔典中存在涡流，其能力此刻也已失效/未生效）：你必须**严格返回客观真实答案**，绝对不要自行反转！"
		}
		taskDesc = fmt.Sprintf(`艺术家（Artist）向你私下提问：%q。
第一步：严格对照完整魔典的 true_role、team、seat_number、alive 事实得出客观真实答案（是=true / 否=false）。注意区分酒鬼的 true_role="drunk" 与 perceived_role。
第二步：%s
输出 JSON：{"bool_result": true或false, "reasoning": "简短中文理由"}`, req.Question, answerRule)
	case "savant_statements":
		ruleLine := "当前 vortox_active=false 且 is_malfunction=false（即使魔典中存在涡流，其能力此刻也未生效）：请生成恰好 2 条简短、有趣且有推理价值的中文陈述（放入 statements 数组）：**必须严格 1 条为真、1 条为假**（随机顺序，不要标注真假）。"
		if req.VortoxActive {
			ruleLine = "当前 vortox_active=true（涡流生效）：按规则镇民只能获得假信息，请生成恰好 2 条**全部为假**但听起来合理的中文陈述（放入 statements 数组）。"
		} else if req.IsMalfunction {
			ruleLine = "当前 is_malfunction=true（博学者醉酒/中毒）：请生成恰好 2 条违背「一真一假」规则的误导陈述（**两条全假**或**两条全真**，禁止给出一真一假，放入 statements 数组）。"
		}
		taskDesc = fmt.Sprintf(`博学者（Savant）今天白天拜访你。%s
陈述应围绕场上真实座位、阵营、角色或事件，具体且可验证（例如“邪恶玩家彼此不相邻”“今天提名的玩家里没有恶魔”“场上有两名外来者”）。
输出 JSON：{"statements": ["陈述1", "陈述2"], "reasoning": "简短中文说明哪条真哪条假及平衡意图"}`, ruleLine)
	case "madness_check":
		contextBlock := formatRecentChatContext(req.RecentMessages)
		if req.ExpectedRole == "outsider" {
			taskDesc = fmt.Sprintf(`请判断畸形秀演员（Mutant）在公屏的当前发言 %q 是否触发“外来者疯狂处决”规则：
- 规则：畸形秀演员不得试图证明或宣称自己是外来者（例如自称外来者、畸形秀演员、酒鬼、疯子、理发师、呆瓜等外来者身份，或明确暗示“我是外来者”）。
- 只有**当前这条发言**明确由该玩家本人自我宣称/证明自己是外来者时，才返回 bool_result=true。
- 以下情况一律返回 false：否定句（如“我不是外来者”）、转述或引用他人发言、假设/反问、讨论规则、吐槽/玩笑但没有明确自认、仅提到某个外来者角色名但未宣称自己是该角色。
- 最近上下文仅用于理解指代、反讽和对话走向，不要把上下文里的旧发言当作当前违规。
%s
输出 JSON：{"bool_result": true或false, "reasoning": "简短中文判断理由"}`, req.ChatMessage, contextBlock)
		} else {
			taskDesc = fmt.Sprintf(`请判断被洗脑师（Cerenovus）影响的玩家在公屏的当前发言 %q 是否违反“疯狂”规则：
- 该玩家今天必须疯狂宣称自己是角色 %q。
- 只有**当前这条发言**明确否认自己是 %q、明确宣称自己是其他真实角色、明确拒绝宣称该角色，或揭露自己被洗脑/被迫疯狂时，才返回 bool_result=true。
- 以下情况一律返回 false：配合宣称自己是 %q、仅做一般讨论、提到其他角色或其他玩家、转述/引用他人、假设或玩笑反问且没有明确否认自己的身份。
- 最近上下文仅用于理解指代、反讽和对话走向，不要把上下文里的旧发言当作当前违规。
%s
输出 JSON：{"bool_result": true或false, "reasoning": "简短中文判断理由"}`, req.ChatMessage, req.ExpectedRole, req.ExpectedRole, req.ExpectedRole, contextBlock)
		}
	default:
		return nil, fmt.Errorf("unknown SnV judge kind: %s", req.Kind)
	}

	prompt := fmt.Sprintf(`当前任务：《梦殒春宵》（Sects & Violets）说书人裁决（%s）。
%s

完整魔典数据（JSON）：
%s`, req.Kind, taskDesc, string(reqJSON))

	var dec game.SnVDecisionResult
	if err := j.callJSON(ctx, prompt, &dec); err != nil {
		return nil, err
	}
	if req.Kind == "savant_statements" && len(dec.Statements) != 2 {
		return nil, fmt.Errorf("savant_statements requires exactly 2 statements, got %d", len(dec.Statements))
	}

	slog.Info("ai.judge: snv decision made",
		"kind", req.Kind, "bool", dec.BoolResult, "stmts", len(dec.Statements), "reasoning", dec.Reasoning)
	return &dec, nil
}

func formatRecentChatContext(lines []game.ChatContextLine) string {
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n最近公屏上下文（按时间顺序，仅供理解语境，不是当前发言）：\n")
	for _, line := range lines {
		sender := strings.TrimSpace(line.SenderName)
		if line.SenderSeat > 0 {
			if sender != "" {
				sender = fmt.Sprintf("%d号 %s", line.SenderSeat, sender)
			} else {
				sender = fmt.Sprintf("%d号", line.SenderSeat)
			}
		}
		if sender == "" {
			sender = "未知玩家"
		}
		fmt.Fprintf(&b, "- %s：%s\n", sender, line.Message)
	}
	return b.String()
}

func validateMalfunctionDecision(req game.MalfunctionInfoRequest, dec *game.MalfunctionInfoDecision) error {
	candSet := toSet(req.CandidateUserIDs)
	roleSet := toSet(req.AllowedRoleIDs)

	switch req.RoleID {
	case "washerwoman", "investigator":
		if len(dec.PlayerIDs) != 2 || dec.PlayerIDs[0] == dec.PlayerIDs[1] {
			return fmt.Errorf("pair role requires 2 distinct player_ids, got %v", dec.PlayerIDs)
		}
		if !candSet[dec.PlayerIDs[0]] || !candSet[dec.PlayerIDs[1]] {
			return fmt.Errorf("player_ids %v outside candidates", dec.PlayerIDs)
		}
		if !roleSet[dec.RoleID] {
			return fmt.Errorf("role_id %q outside allowed roles", dec.RoleID)
		}
	case "librarian":
		if dec.NoOutsiders {
			dec.PlayerIDs = nil
			dec.RoleID = ""
			return nil
		}
		if len(dec.PlayerIDs) != 2 || dec.PlayerIDs[0] == dec.PlayerIDs[1] {
			return fmt.Errorf("librarian pair requires 2 distinct player_ids, got %v", dec.PlayerIDs)
		}
		if !candSet[dec.PlayerIDs[0]] || !candSet[dec.PlayerIDs[1]] {
			return fmt.Errorf("player_ids %v outside candidates", dec.PlayerIDs)
		}
		if !roleSet[dec.RoleID] {
			return fmt.Errorf("role_id %q outside allowed roles", dec.RoleID)
		}
	case "chef", "empath":
		if dec.Count == nil {
			return fmt.Errorf("missing count for %s", req.RoleID)
		}
		if *dec.Count < req.MinCount || *dec.Count > req.MaxCount {
			return fmt.Errorf("count %d out of range [%d,%d]", *dec.Count, req.MinCount, req.MaxCount)
		}
	case "fortuneteller":
		if dec.HasDemon == nil {
			return fmt.Errorf("missing has_demon for fortuneteller")
		}
	case "undertaker", "ravenkeeper":
		if !roleSet[dec.RoleID] {
			return fmt.Errorf("role_id %q outside allowed roles", dec.RoleID)
		}
	}
	return nil
}

func toSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		if s != "" {
			m[s] = true
		}
	}
	return m
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
