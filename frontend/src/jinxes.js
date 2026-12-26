// 官方血染钟楼相克规则（Jinxes）表 — 覆盖当前已实现的 72 个角色（暗流涌动 + 黯月初升 + 梦殒春宵）
// 用于跨剧本自由混搭与 JSON 剧本导入时自动检测并高亮提示相克组合。

export const IMPLEMENTED_ROLE_IDS = new Set([
  // Trouble Brewing (22)
  "washerwoman", "librarian", "investigator", "chef", "empath", "fortuneteller",
  "undertaker", "monk", "ravenkeeper", "virgin", "slayer", "soldier", "mayor",
  "butler", "drunk", "recluse", "saint",
  "poisoner", "spy", "scarletwoman", "baron",
  "imp",
  // Bad Moon Rising (25)
  "grandmother", "sailor", "chambermaid", "exorcist", "innkeeper", "gambler",
  "gossip", "courtier", "professor", "minstrel", "tealady", "pacifist", "fool",
  "goon", "lunatic", "tinker", "moonchild",
  "godfather", "devilsadvocate", "assassin", "mastermind",
  "zombuul", "pukka", "shabaloth", "po",
  // Sects & Violets (25)
  "clockmaker", "dreamer", "snakecharmer", "mathematician", "flowergirl",
  "towncrier", "oracle", "savant", "seamstress", "philosopher", "artist",
  "juggler", "sage",
  "mutant", "sweetheart", "barber", "klutz",
  "eviltwin", "witch", "cerenovus", "pithag",
  "fanggu", "vigormortis", "nodashii", "vortox"
]);

export const JINX_RULES = [
  {
    a: "chambermaid",
    b: "mathematician",
    reason: "侍女会得知数学家今晚是否因自身能力醒来；若两者同在场，侍女在数学家之后行动。"
  },
  {
    a: "scarletwoman",
    b: "fanggu",
    reason: "若方古触发了跳车转生至外来者，红唇女郎不会在同一次死亡中变成方古。"
  },
  {
    a: "pithag",
    b: "goon",
    reason: "麻脸巫婆无法创造出邪恶的莽夫；若试图创造，其阵营变化按说书人平衡裁决。"
  },
  {
    a: "pithag",
    b: "goon",
    dedupKey: "pithag+lunatic",
    skip: true
  },
  {
    a: "spy",
    b: "fanggu",
    reason: "若间谍被当作外来者，方古无法通过攻击间谍完成跳车。"
  },
  {
    a: "recluse",
    b: "fanggu",
    reason: "陌客可能被方古视为外来者或爪牙，但是否触发跳车由说书人根据局势裁决。"
  },
  {
    a: "recluse",
    b: "sage",
    reason: "若陌客在夜间被处决/击杀触发贤者，说书人可将陌客当作恶魔给贤者提供信息。"
  },
  {
    a: "spy",
    b: "undertaker",
    reason: "间谍被处决后，送葬者可能得知其假冒的善良身份而非间谍。"
  },
  {
    a: "vortox",
    b: "clockmaker",
    reason: "涡流在场时，钟表匠收到的恶魔与爪牙最短距离必定是错误数字。"
  },
  {
    a: "philosopher",
    b: "drunk",
    reason: "哲学家无法获得「酒鬼」的能力，但若选择了与酒鬼假身份相同的镇民，原真镇民会醉酒。"
  },
  {
    a: "mastermind",
    b: "eviltwin",
    reason: "主谋在场且恶魔被处决进入额外一天时，邪恶双子的存活胜负判定仍同时生效。"
  },
  {
    a: "barber",
    b: "scarletwoman",
    reason: "若恶魔死亡同时触发理发师与红唇女郎，红唇女郎先继承恶魔身份，再决定是否交换角色。"
  },
  {
    a: "courtier",
    b: "vortox",
    reason: "侍臣使涡流醉酒期间，城镇信息恢复为真实信息，且当天无人处决不会导致邪恶获胜。"
  },
  {
    a: "exorcist",
    b: "pukka",
    reason: "驱魔人选中普卡的当晚，普卡无法下毒且原本昨晚被下毒的玩家当晚不会死亡。"
  }
].filter(r => !r.skip);

/**
 * Find all active Jinx rules whose both roles appear in roleIds.
 * @param {string[]} roleIds
 * @returns {Array<{a: string, b: string, reason: string}>}
 */
export function findActiveJinxes(roleIds) {
  if (!Array.isArray(roleIds) || roleIds.length < 2) return [];
  const set = new Set(roleIds.map(id => normalizeRoleId(id)));
  return JINX_RULES.filter(j => set.has(j.a) && set.has(j.b));
}

/**
 * Normalize community JSON role IDs (e.g. "fortune_teller", "scarlet-woman", "Pit-Hag") -> internal ID.
 */
export function normalizeRoleId(raw) {
  return String(raw || "")
    .toLowerCase()
    .replace(/[^a-z0-9]/g, "");
}
