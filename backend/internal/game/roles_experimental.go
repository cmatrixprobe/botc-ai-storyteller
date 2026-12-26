// Package game 定义 8 个高人气实验角色（支撑《残环碎轨》《死无定数》《瓦釜雷鸣》三本神剧与 80 角色自由混搭）
package game

// ExperimentalRoles contains the 8 iconic experimental characters added for
// Broken Circles (bc), Uncertain Death (ud), and Catfishing (cf).
var ExperimentalRoles = []Role{
	// === Townsfolk (5) ===
	{
		ID: "preacher", Name: "Preacher", NameCN: "传教士",
		Team: TeamGood, Type: RoleTownsfolk, AbilityType: AbilityNight,
		FirstNightOrder: 14, OtherNightOrder: 7,
		FirstNightActionType: ActionSelectOne, NightActionType: ActionSelectOne,
		Ability:   "Each night, choose a player: a Minion, if chosen, learns this. All chosen Minions have no ability.",
		AbilityCN: "每个夜晚，选择一名玩家：如果你选中了爪牙，他会得知被传教士选中，且从此失去自身能力。",
		Reminders: []string{"At a sermon"},
	},
	{
		ID: "farmer", Name: "Farmer", NameCN: "农夫",
		Team: TeamGood, Type: RoleTownsfolk, AbilityType: AbilityOnDeath,
		FirstNightOrder: 0, OtherNightOrder: 0,
		Ability:   "When you die at night, an alive good player becomes a Farmer.",
		AbilityCN: "当你在夜晚死亡时，一名存活的善良玩家会立刻变成农夫。",
	},
	{
		ID: "balloonist", Name: "Balloonist", NameCN: "气球驾驶员",
		Team: TeamGood, Type: RoleTownsfolk, AbilityType: AbilityNight,
		FirstNightOrder: 44, OtherNightOrder: 63,
		FirstNightActionType: ActionInfo, NightActionType: ActionInfo,
		Ability:   "Each night, you learn a player of a different character type than last night. [+0 or +1 Outsider]",
		AbilityCN: "每个夜晚，你会得知一名玩家，且他的角色类型（镇民/外来者/爪牙/恶魔）与你昨晚得知的玩家不同。[+0或+1外来者]",
		Reminders: []string{"Seen"},
	},
	{
		ID: "cannibal", Name: "Cannibal", NameCN: "食人族",
		Team: TeamGood, Type: RoleTownsfolk, AbilityType: AbilityNight,
		FirstNightOrder: 0, OtherNightOrder: 54,
		NightActionType: ActionInfo,
		Ability:   "You have the ability of the recently killed executee. If they are evil, you are poisoned until a good player dies by execution.",
		AbilityCN: "你拥有最近一名死于处决的玩家的能力；如果该玩家属于邪恶阵营，你进入中毒状态，直到下一名善良玩家死于处决。",
		Reminders: []string{"Poisoned", "Lunch"},
	},
	{
		ID: "amnesiac", Name: "Amnesiac", NameCN: "失忆者",
		Team: TeamGood, Type: RoleTownsfolk, AbilityType: AbilityNight,
		FirstNightOrder: 32, OtherNightOrder: 47,
		FirstNightActionType: ActionInfo, NightActionType: ActionInfo,
		Ability:   "You do not know what your ability is. Each day, privately guess what it is: you learn how accurate you are.",
		AbilityCN: "你不知道自己的具体能力是什么（每晚会收到神秘线索）。每个白天你可以私下向说书人猜测你的能力，并得知准确程度。",
		Reminders: []string{"?"},
	},

	// === Minions (3) ===
	{
		ID: "marionette", Name: "Marionette", NameCN: "提线木偶",
		Team: TeamEvil, Type: RoleMinion, AbilityType: AbilityPassive,
		FirstNightOrder: 0, OtherNightOrder: 0,
		Ability:   "You think you are a good character, but you are not. The Demon knows who you are. [You neighbor the Demon]",
		AbilityCN: "你以为自己是一个善良角色，但其实你是邪恶的提线木偶（不参与邪恶互认）。恶魔知道你是谁。[你必定与恶魔相邻]",
		Reminders: []string{"Is the Marionette"},
	},
	{
		ID: "mezepheles", Name: "Mezepheles", NameCN: "灵言师",
		Team: TeamEvil, Type: RoleMinion, AbilityType: AbilityNight,
		FirstNightOrder: 28, OtherNightOrder: 19,
		FirstNightActionType: ActionInfo, NightActionType: ActionInfo,
		Ability:   "You start knowing a secret word. The 1st good player to say this word becomes evil that night.",
		AbilityCN: "你在首个夜晚得知一个秘密词语。第一个在白天公屏说出该词的善良玩家会在当晚转为邪恶阵营。",
		Reminders: []string{"Turns evil", "No ability"},
	},
	{
		ID: "widow", Name: "Widow", NameCN: "寡妇",
		Team: TeamEvil, Type: RoleMinion, AbilityType: AbilityFirstNight,
		FirstNightOrder: 18, OtherNightOrder: 0,
		FirstNightActionType: ActionSelectOne,
		Ability:   "On your 1st night, look at the Grimoire & choose a player: they are poisoned. 1 good player knows a Widow is in play.",
		AbilityCN: "在首个夜晚，你会查看完整魔典并选择一名玩家使其永久中毒（只要你存活）。一名善良玩家会得知场上有寡妇。",
		Reminders: []string{"Poisoned", "Knows"},
	},
}

// BrokenCirclesRoleIDs defines the 25 roles of 【夯】《残环碎轨》(Broken Circles by Navean).
var BrokenCirclesRoleIDs = []string{
	// Townsfolk (13)
	"grandmother", "clockmaker", "preacher", "chambermaid", "monk", "seamstress",
	"gossip", "farmer", "minstrel", "artist", "oracle", "mayor", "slayer",
	// Outsiders (4)
	"tinker", "drunk", "sweetheart", "barber",
	// Minions (4)
	"witch", "godfather", "pithag", "mezepheles",
	// Demons (4)
	"pukka", "shabaloth", "vortox", "vigormortis",
}

// UncertainDeathRoleIDs defines the 23 roles of 【顶级】《死无定数》(Uncertain Death by Matt).
var UncertainDeathRoleIDs = []string{
	// Townsfolk (13)
	"clockmaker", "grandmother", "librarian", "empath", "fortuneteller", "flowergirl",
	"oracle", "undertaker", "monk", "exorcist", "seamstress", "artist", "slayer",
	// Outsiders (4)
	"lunatic", "recluse", "sweetheart", "mutant",
	// Minions (4)
	"godfather", "assassin", "scarletwoman", "marionette",
	// Demons (2)
	"nodashii", "pukka",
}

// CatfishingRoleIDs defines the 25 base roles of 【顶级】《瓦釜雷鸣》(Catfishing by Emily).
var CatfishingRoleIDs = []string{
	// Townsfolk (13)
	"investigator", "chef", "grandmother", "balloonist", "dreamer", "fortuneteller",
	"snakecharmer", "gambler", "savant", "philosopher", "ravenkeeper", "amnesiac", "cannibal",
	// Outsiders (5)
	"drunk", "recluse", "sweetheart", "mutant", "lunatic",
	// Minions (4)
	"godfather", "cerenovus", "pithag", "widow",
	// Demons (3)
	"imp", "vigormortis", "fanggu",
}
