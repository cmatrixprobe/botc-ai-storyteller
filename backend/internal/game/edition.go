// Package game 可插拔多剧本注册表（EditionSpec Registry）
//
// 统一管理不同剧本的角色池、人数配比、开局外来者数量修正器与信息角色清单，
// 后续新增《梦殒春宵》或自定义剧本只需注册一个新的 EditionSpec。
package game

// EditionSpec describes a playable Blood on the Clocktower script/edition.
type EditionSpec struct {
	ID            Edition
	Name          string
	NameCN        string
	Roles         []Role
	Distributions []PlayerDistribution
	// OutsiderDeltaRange returns allowed (minDelta, maxDelta) outsider adjustments for a setup-modifying role.
	OutsiderDeltaRange func(roleID string) (minDelta, maxDelta int)
}

var editionRegistry = map[Edition]*EditionSpec{}

func init() {
	registerEdition(&EditionSpec{
		ID:            EditionTroubleBrewing,
		Name:          "Trouble Brewing",
		NameCN:        "暗流涌动",
		Roles:         TroubleBrewingRoles,
		Distributions: TroubleBrewingDistributions,
		OutsiderDeltaRange: func(roleID string) (int, int) {
			if roleID == "baron" {
				return 2, 2
			}
			return 0, 0
		},
	})
	registerEdition(&EditionSpec{
		ID:            EditionBadMoonRising,
		Name:          "Bad Moon Rising",
		NameCN:        "黯月初升",
		Roles:         BadMoonRisingRoles,
		Distributions: TroubleBrewingDistributions, // Official BotC 5-15 player base distribution is identical across base editions
		OutsiderDeltaRange: func(roleID string) (int, int) {
			if roleID == "godfather" {
				return -1, 1
			}
			return 0, 0
		},
	})
	registerEdition(&EditionSpec{
		ID:            EditionSectsAndViolet,
		Name:          "Sects & Violets",
		NameCN:        "梦殒春宵",
		Roles:         SectsAndVioletsRoles,
		Distributions: TroubleBrewingDistributions,
		OutsiderDeltaRange: func(roleID string) (int, int) {
			switch roleID {
			case "fanggu":
				return 1, 1
			case "vigormortis":
				return -1, -1
			default:
				return 0, 0
			}
		},
	})

	// Register the 8 experimental roles into roleMap before composing curated scripts
	for i := range ExperimentalRoles {
		roleMap[ExperimentalRoles[i].ID] = &ExperimentalRoles[i]
	}

	registerEdition(&EditionSpec{
		ID:            EditionBrokenCircles,
		Name:          "Broken Circles",
		NameCN:        "残环碎轨",
		Roles:         composeRolesByIDs(BrokenCirclesRoleIDs),
		Distributions: TroubleBrewingDistributions,
		OutsiderDeltaRange: func(roleID string) (int, int) {
			switch roleID {
			case "godfather":
				return -1, 1
			case "vigormortis":
				return -1, -1
			default:
				return 0, 0
			}
		},
	})
	registerEdition(&EditionSpec{
		ID:            EditionUncertainDeath,
		Name:          "Uncertain Death",
		NameCN:        "死无定数",
		Roles:         composeRolesByIDs(UncertainDeathRoleIDs),
		Distributions: TroubleBrewingDistributions,
		OutsiderDeltaRange: func(roleID string) (int, int) {
			if roleID == "godfather" {
				return -1, 1
			}
			return 0, 0
		},
	})
	registerEdition(&EditionSpec{
		ID:            EditionCatfishing,
		Name:          "Catfishing",
		NameCN:        "瓦釜雷鸣",
		Roles:         composeRolesByIDs(CatfishingRoleIDs),
		Distributions: TroubleBrewingDistributions,
		OutsiderDeltaRange: func(roleID string) (int, int) {
			switch roleID {
			case "godfather":
				return -1, 1
			case "fanggu":
				return 1, 1
			case "vigormortis":
				return -1, -1
			case "balloonist":
				return 0, 1
			default:
				return 0, 0
			}
		},
	})
}

func composeRolesByIDs(ids []string) []Role {
	out := make([]Role, 0, len(ids))
	for _, id := range ids {
		if r := GetRoleByID(id); r != nil {
			out = append(out, *r)
		}
	}
	return out
}

func registerEdition(spec *EditionSpec) {
	editionRegistry[spec.ID] = spec
	if roleMap == nil {
		roleMap = make(map[string]*Role)
	}
	for i := range spec.Roles {
		roleMap[spec.Roles[i].ID] = &spec.Roles[i]
	}
}

// GetEditionSpec returns the EditionSpec for a normalized edition ID (defaults to Trouble Brewing).
func GetEditionSpec(edition Edition) *EditionSpec {
	if spec, ok := editionRegistry[edition]; ok {
		return spec
	}
	return editionRegistry[EditionTroubleBrewing]
}

// GetRolesByEdition returns all roles belonging to the given edition.
func GetRolesByEdition(edition Edition) []Role {
	return GetEditionSpec(edition).Roles
}

// GetRolesByEditionAndType filters an edition's roles by RoleType.
func GetRolesByEditionAndType(edition Edition, roleType RoleType) []Role {
	var out []Role
	for _, r := range GetRolesByEdition(edition) {
		if r.Type == roleType {
			out = append(out, r)
		}
	}
	return out
}

// IsDemonRole returns true if roleID is any Demon across all registered editions.
func IsDemonRole(roleID string) bool {
	r := GetRoleByID(roleID)
	return r != nil && r.Type == RoleDemon
}
