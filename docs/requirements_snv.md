# 血染钟楼 auto-dm - 《梦殒春宵》（Sects & Violets）需求与系统规格文档

## 1. 剧本概述

- **剧本 ID**：`snv`（Sects & Violets / 梦殒春宵）
- **角色总数**：25 个基础角色（13 镇民 / 4 外来者 / 4 爪牙 / 4 恶魔）
- **玩法特征**：高信息密度、角色动态变换（麻脸巫婆/理发师/舞蛇人/方古跳车/哲学家）、以及「疯狂（Madness）」与全盘假信息（涡流）带来的强博弈。
- **支持模式**：
  - **AI 自动说书人**：自动结算全部 25 个角色（含博学者双陈述生成、艺术家是非问答、筑梦师防三角锁定一致性、涡流全镇民假信息与无处决判负、方古单次跳车、亡骨魔保留死爪牙技能、镜像双子胜负校验）。
  - **真人说书人（Human Storyteller）**：夜晚行动收集完成后暂停在 `night_ruling`，展示涡流/中毒/醉酒标记及全部信息位可编辑草稿，由真人裁决后一键天亮。
  - **跨剧本 72 角色混搭 + 官方相克规则（Jinxes）**：支持与《暗流涌动》《黯月初升》自由混搭与 BotC JSON 导入/导出，并在 `engine_mixed.go` 中支持全部 72 个角色在第 2 夜及以后的完整夜序与黄昏结算。

---

## 2. 25 角色能力与引擎实现清单

### 2.1 镇民（13 名）

| 角色 ID | 中文名 | 唤醒时机 | 交互类型 | 引擎实现要点 |
|---|---|---|---|---|
| `clockmaker` | 钟表匠 | 首夜 | `info` | 首夜得知恶魔与最近爪牙的最短座位距离（涡流/醉毒时给假数字） |
| `dreamer` | 筑梦师 | 每夜 | `select_one` | 选 1 名其他玩家得知一善一恶两个角色（其一为真）；同目标重复查验通过 `DreamerHistory` 持久化保持结果一致，防止连查两夜三角锁定，且查邪恶玩家时优先用恶魔 3 伪装 |
| `snakecharmer` | 舞蛇人 | 每夜 | `select_one` | 选 1 名存活玩家；若选中恶魔，双方互换角色与阵营且原恶魔从此中毒（`SnakeCharmedOldDemonID`） |
| `mathematician` | 数学家 | 每夜 | `info` | 得知自黎明以来因其他角色能力导致能力异常的玩家数（`AbnormalCount`） |
| `flowergirl` | 卖花女孩 | 他夜 | `info` | 得知今天白天恶魔是否投过赞成票（`DemonVotedToday`） |
| `towncrier` | 城镇公告员 | 他夜 | `info` | 得知今天白天是否有爪牙发起过提名（`MinionNominatedToday`） |
| `oracle` | 神谕者 | 他夜 | `info` | 得知当前死亡玩家中有几名邪恶阵营 |
| `savant` | 博学者 | 白天（每日一次） | `savant_visit` 命令 | 私下向说书人获取 2 条信息（1 真 1 假，标记 `SavantUsedDay`） |
| `seamstress` | 女裁缝 | 每局一次（夜） | `select_two` | 选 2 名其他玩家得知是否同阵营（标记 `SeamstressUsed`） |
| `philosopher` | 哲学家 | 每局一次（夜） | `select_role` | 选 1 个善良角色获得其能力（`PhilosopherAbilityRole`）；若该角色已在场则令原主醉酒（`PhilosopherDrunkID`） |
| `artist` | 艺术家 | 白天（每局一次） | `artist_ask` 命令 | 私下提出任意是非问题并获得回答（LLM/规则裁决，标记 `ArtistUsed`） |
| `juggler` | 杂耍艺人 | 首日公开猜 + 第2夜结算 | `juggler_guess` 命令 | 首日公开猜最多 5 名玩家角色（`JugglerGuesses`）；第 2 夜即便已死亡仍可收到命中数（`JugglerScored`） |
| `sage` | 贤者 | 被恶魔夜杀触发 | 自动 `info` | 夜晚被恶魔杀死时得知 2 名玩家中有 1 人是恶魔（`SageKilledTonight`） |

### 2.2 外来者（4 名）

| 角色 ID | 中文名 | 唤醒时机 | 引擎实现要点 |
|---|---|---|---|
| `mutant` | 畸形秀演员 | 被动（疯狂） | 公开宣称自己是外来者时可能被处决（支持真人说书人裁决及公屏风险提示） |
| `sweetheart` | 心上人 | 死亡触发 | 死亡时随机令 1 名存活善良玩家从此永久醉酒（`SweetheartDrunkID`） |
| `barber` | 理发师 | 死亡触发 | 死亡时标记 `BarberDied`，恶魔当夜可交换 2 名玩家角色 |
| `klutz` | 呆瓜 | 死亡触发 | 死亡后通过 `klutz_choose` 公开指认 1 名存活玩家，若目标邪恶则善良阵营立刻失败（`KlutzUsed`） |

### 2.3 爪牙（4 名）

| 角色 ID | 中文名 | 唤醒时机 | 交互类型 | 引擎实现要点 |
|---|---|---|---|---|
| `eviltwin` | 镜像双子 | 首夜互认 + 被动 | 无 | 开局选定 1 名善良双子（`GoodTwinID`）互认；善良双子被处决→邪恶立刻胜；两人同存活时即便恶魔死亡善良也无法获胜（残局若出现空夜晚由 `emitQueuedNightOrAutoDawn` 自动天亮推进） |
| `witch` | 女巫 | 每夜 | `select_one` | 诅咒 1 名玩家（`WitchCursedID`），明天该玩家发起提名立刻死亡（存活 ≤ 3 人时失效） |
| `cerenovus` | 洗脑师 | 每夜 | `select_one_and_role` | 选 1 名玩家和 1 个善良角色（`CerenovusTargetID` / `CerenovusMadRole`），令目标次日「疯狂」宣称该角色 |
| `pithag` | 麻脸巫婆 | 他夜 | `select_one_and_role` | 选 1 名玩家和 1 个不在场角色使其变身；若创造出新恶魔则当夜死亡由说书人平衡裁决 |

### 2.4 恶魔（4 名）

| 角色 ID | 中文名 | 唤醒时机 | 交互类型 | 引擎实现要点 |
|---|---|---|---|---|
| `fanggu` | 方古 | 他夜 | `select_one` | 配板 `+1` 外来者；首次击杀外来者时该外来者变为新的邪恶方古且原方古死亡（`FangGuJumped=true`，**整局仅触发 1 次**；与红唇女郎混搭时遵守相克不重复继承） |
| `vigormortis` | 亡骨魔 | 他夜 | `select_one` | 配板 `-1` 外来者；击杀己方爪牙时该爪牙死后仍保留能力（`VigormortisKeptMinions`），并令其 1 名邻近镇民中毒（`VigormortisPoisonedIDs`） |
| `nodashii` | 诺-达鲺 | 他夜 | `select_one` | 两侧最近的各 1 名镇民邻居始终中毒（在复盘与说书人视图中准确标注中毒状态） |
| `vortox` | 涡流 | 他夜 | `select_one` | 所有镇民能力强制获得错误信息；若白天结束时无人被处决，邪恶阵营立即获胜 |

---

## 3. 状态机、命令与跨剧本混搭规格

- **扩展状态结构**：`engine.State.SnV`（`*SnVState`），经 `snv.state.patch` 事件持久化，`projection.ProjectedState` 对非说书人自动置空 `cp.SnV = nil`，`reset_room` 时彻底清空。
- **白天主动技能命令**：
  - `artist_ask`：`{ "question": "..." }`
  - `savant_visit`：`{}`
  - `juggler_guess`：`{ "guesses": [{"user_id":"...", "role_id":"..."}] }`
  - `klutz_choose`：`{ "target": "<user_id>" }`
- **跨三剧本 72 角色混搭（`engine_mixed.go`）与官方相克（`frontend/src/jinxes.js`）**：
  - 支持在自选板子中跨 TB / BMR / SnV 自由组板及导入/导出标准 BotC JSON；
  - `buildMixedNightOrder` 与 `resolveMixedExecutionAndDusk` 确保第 2 夜及以后所有三剧本角色均按序唤醒、黄昏规则完整生效；
  - 前端自动检测并展示官方相克规则（如侍女×数学家、方古×红唇女郎、侍臣×涡流、哲学家×酒鬼等）。

---

## 4. 验收测试清单（已纳入自动化回归）

- [x] `TestSnVClockmakerVortoxFalseInfoAndNoExecutionEvilWin`：钟表匠距离、涡流全镇民假信息与无处决邪恶胜
- [x] `TestSnVFangGuJumpSnakeCharmerSwapAndNoDashiiPoison`：方古跳车、舞蛇人换角、诺-达鲺双侧镇民中毒
- [x] `TestSnVArtistSavantWitchCurseAndKlutzEvilLoss`：艺术家问答、博学者双陈述、女巫诅咒提名即死、呆瓜选错判负
- [x] `TestSnVDreamerConsistentPairAcrossRepeatedChecks`：筑梦师多次查同一人信息一致且优先采用恶魔伪装
- [x] `TestSnVDeadJugglerStillLearnsCorrectCount`：杂耍艺人第 2 夜死亡仍获知首日猜测命中数
- [x] `TestSnVMalfunctionStatusNoDashiiNeighbour`：诺-达鲺邻座中毒复盘状态标记准确
- [x] `TestSnVEmptyNightAutoAdvancesToDay`：镜像双子残局恶魔死后空夜晚自动天亮不卡死
- [x] `TestAudit_SnV_EvilTwin_FangGuOnce_Vigor_Philosopher`：善双子处决判负、方古仅跳 1 次、亡骨魔保爪牙毒邻居、哲学家使原主醉酒
- [x] `TestAudit_Mixed_FangGuScarletWomanJinxAndNoDupTeamRecog` & `TestAudit_Mixed_Night2WakesAllThreeEditionsAndDuskRules`：跨三剧本 72 角色第 2 夜唤醒与相克验证
- [x] 线上 NAS 实测（7p 涡流局、8p 方古+双子双轮局、9p 诺-达鲺+AI 托管局、10p 跨三剧本混搭局、同房连打 `reset_room` 双局）全部通关
