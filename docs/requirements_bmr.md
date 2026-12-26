# 血染钟楼 auto-dm - 《黯月初升》（Bad Moon Rising）需求与系统规格文档

## 1. 剧本概述

- **剧本 ID**：`bmr`（Bad Moon Rising / 黯月初升）
- **角色总数**：25 个基础角色（13 镇民 / 4 外来者 / 4 爪牙 / 4 恶魔）
- **玩法特征**：与《暗流涌动》偏重信息推理不同，《黯月初升》的核心推理线索来自**死亡数量、保护免疫、复活与醉酒链**（一夜可能死 0~4 人，也可能因免死机制无人死亡）。
- **支持模式**：
  - **AI 自动说书人（Auto-DM + 局势平衡裁决器）**：自动处理全部 25 个角色的夜晚顺序、结算、醉酒判定（水手/旅店老板/侍臣/吟游诗人）、造谣者真假判定（LLM + 规则兜底）、和平主义者免死判定。
  - **真人说书人（Human Storyteller）**：夜晚收集完毕后暂停在 `night_ruling` 阶段，预览死亡与信息草稿（如祖母/侍女/造谣者），由真人说书人手工裁决后一键天亮。
  - **跨剧本自由混搭**：全部 25 个角色均已接入 `engine_mixed.go`，可与《暗流涌动》《梦殒春宵》任意混搭，并支持标准 BotC JSON 导入/导出。

---

## 2. 25 角色能力与引擎实现清单

### 2.1 镇民（13 名）

| 角色 ID | 中文名 | 唤醒时机 | 交互类型 | 引擎实现要点 |
|---|---|---|---|---|
| `grandmother` | 祖母 | 首夜 | `info` | 开局选定 1 名善良玩家作为孙子（`GrandchildID`）；首夜得知孙子座位与角色；若恶魔夜杀孙子，祖母随孙子殉情死亡 |
| `sailor` | 水手 | 每夜 | `select_one` | 选 1 名存活玩家，水手与目标之一醉酒至黄昏（`DrunkTurns`）；清醒水手免疫夜晚击杀与白天处决 |
| `chambermaid` | 侍女 | 每夜 | `select_two` | 选 2 名其他存活玩家，得知当晚因自身能力醒来的人数（读取 `WokeTonight`） |
| `exorcist` | 驱魔人 | 他夜 | `select_one` | 选 1 名不同于昨夜的玩家（`ExorcistLastTarget`）；若选中恶魔，恶魔得知驱魔人且当夜无法行动（`ExorcisedDemonTonight`） |
| `innkeeper` | 旅店老板 | 他夜 | `select_two` | 选 2 名玩家免受当夜死亡，但其中 1 人醉酒至下个黄昏 |
| `gambler` | 赌徒 | 他夜 | `select_one_and_role` | 选 1 名玩家并猜其角色，猜错则赌徒当夜死亡（`cause=gambler`） |
| `gossip` | 造谣者 | 白天 | `gossip_say` 命令 | 白天公开声明（`GossipStatement`）；黄昏/当夜由 AI 或规则判定真伪，若声明为真则当夜额外死 1 人 |
| `courtier` | 侍臣 | 每局一次（夜） | `select_role` | 选 1 个角色，若在场使其醉酒 3 天 3 夜（`DrunkTurns[uid]=3`，标记 `CourtierUsed`） |
| `professor` | 教授 | 每局一次（他夜） | `select_dead` | 选 1 名已死玩家，若是镇民则复活（`player.revived`，标记 `ProfessorUsed`） |
| `minstrel` | 吟游诗人 | 被动 | 无 | 爪牙被处决死亡时，除诗人外全员醉酒至次日黄昏（`MinstrelDrunkActive`） |
| `tealady` | 茶艺师 | 被动 | 无 | 两侧存活邻居均为善良时，两邻居免疫夜晚击杀与白天处决 |
| `pacifist` | 和平主义者 | 被动 | 无 | 善良玩家被处决时可能存活（`shouldPacifistSave`：AI 平衡裁决或兜底概率） |
| `fool` | 弄臣 | 被动 | 无 | 首次本应死亡时免死 1 次（`FoolUsed`） |

### 2.2 外来者（4 名）

| 角色 ID | 中文名 | 唤醒时机 | 引擎实现要点 |
|---|---|---|---|
| `goon` | 莽夫 | 被动 | 每夜首个对其使用能力的玩家醉酒至黄昏，且莽夫阵营转为该玩家阵营（`player.alignment.changed`） |
| `lunatic` | 疯子 | 每夜（以为是恶魔） | 开局感知角色为在场恶魔（`PerceivedRole=demonRoleID`）；夜间照常选击杀目标但无实际杀伤，真恶魔得知疯子身份与选择（`LunaticTargets`） |
| `tinker` | 修补匠 | 被动 | 可能在夜晚意外死亡（由结算层按局势触发 `cause=tinker`） |
| `moonchild` | 月之子 | 死亡触发 | 死亡后通过 `moonchild_choose` 公开指认 1 名存活玩家，若目标善良则当夜死亡（`PendingMoonchildTarget`） |

### 2.3 爪牙（4 名）

| 角色 ID | 中文名 | 唤醒时机 | 交互类型 | 引擎实现要点 |
|---|---|---|---|---|
| `godfather` | 教父 | 首夜 + 外来者被处决的次夜 | 首夜 `info` / 他夜 `select_one` | 配板可 ±1 外来者；首夜得知在场外来者；若白天有外来者被处决（`OutsiderExecutedToday`），当夜额外杀 1 人 |
| `devilsadvocate` | 魔鬼代言人 | 每夜 | `select_one` | 选 1 名不同于昨夜的存活玩家（`DALastTarget`），明天白天免疫处决（`DAProtectedID`） |
| `assassin` | 刺客 | 每局一次（他夜） | `select_one` | 选 1 名玩家必杀，**无视水手/茶艺师/旅店老板/弄臣等一切保护**（`AssassinUsed`） |
| `mastermind` | 主谋 | 被动 | 无 | 若恶魔死于白天处决，游戏不立刻结束而进入额外 1 天（`MastermindDayActive`）；额外一天若处决善良→邪恶胜，若无人处决→善良胜 |

### 2.4 恶魔（4 名）

| 角色 ID | 中文名 | 唤醒时机 | 交互类型 | 引擎实现要点 |
|---|---|---|---|---|
| `zombuul` | 僵怖 | 他夜（仅当天无人死时） | `select_one` | 白天有人死亡（`DiedToday`）则当夜不唤醒；首次死于处决进入假死状态（`ZombuulFakeDead`），仍可夜间行凶，需再次被处决/击杀才真正死亡 |
| `pukka` | 普卡 | 每夜（含首夜） | `select_one` | 每夜选 1 人下毒（`PukkaPoisonedID`），昨晚被毒目标今晚死亡并恢复清醒（延迟一晚毒杀） |
| `shabaloth` | 沙巴洛斯 | 他夜 | `select_two` | 每夜选 2 名玩家击杀（`ShabalothLastKills`）；次夜可能反刍复活昨晚被杀的 1 名玩家 |
| `po` | 珀 | 他夜 | `select_one`（可跳过蓄力）→ 次夜 `select_three` | 跳过击杀时进入蓄力状态（`PoCharged=true`），下一夜唤醒类型为 `select_three` 连续击杀 3 人 |

---

## 3. 状态机与事件规格

- **扩展状态结构**：`engine.State.BMR`（`*BMRState`），通过 `bmr.state.patch` 事件持久化，完全兼容事件溯源、磁盘镜像恢复与 `reset_room` 清零。
- **隐私投影安全**：`projection.ProjectedState` 对非说书人且未结束的对局自动清空 `cp.BMR = nil`，杜绝通过 `/state` 泄露疯子、假死僵怖、醉酒回合数或魔鬼代言人保护目标。
- **白天新增命令**：
  - `gossip_say`：`{ "statement": "..." }`（造谣者白天公开发言）
  - `moonchild_choose`：`{ "target": "<user_id>" }`（月之子死后公开指认）
- **黄昏处决（`resolveBMRExecutionAndDusk`）与防重入**：
  - 仅允许从 `day` / `nomination` 阶段调用 `advance_phase("night")`，杜绝连点导致夜数暴涨；
  - 依次检查魔鬼代言人保护 → 水手/茶艺师/弄臣免死 → 和平主义者拯救，存活时发射 `execution.resolved (result="survived")`；
  - 主谋在场且恶魔被处决时进入额外一天；若进入夜晚后无任何待唤醒角色，由 `emitQueuedNightOrAutoDawn` 自动推进天亮，永不卡夜。

---

## 4. 验收测试清单（已纳入自动化回归）

- [x] `TestBMRProtectionsAssassinBypassAndGrandmotherLink`：茶艺师/旅店老板保护、刺客破保护必杀、祖母孙子殉情
- [x] `TestBMRPoChargeTripleKillAndExorcistBlockAndGoonFlip`：珀蓄力 3 杀、驱魔人打断恶魔、莽夫阵营反转与反醉
- [x] `TestBMRZombuulFakeDeathMastermindExtraDayAndGossipAI`：僵怖假死、主谋额外一天、造谣者结算
- [x] `TestAudit_BMR_PukkaDelayedKill_DAImmunity_GamblerDeath`：普卡延迟毒杀、魔鬼代言人处决免死、赌徒猜错自毙
- [x] `TestHumanDMNightRulingDraftForSnVAndBMR`：真人说书人夜晚裁决草稿生成
- [x] `TestAdvancePhaseNightRejectsDoubleCallDuringNight`：黄昏 AI 裁决期间防连点重入
- [x] 线上 NAS 多阵容实测（7p 普卡局、8p 沙巴洛斯局、7p 珀+顶替 Bot 局）全流程通关与复盘验证
