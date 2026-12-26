# Experimental Characters (实验角色 — 8 名) Reference

These 8 experimental characters are fully implemented in `backend/internal/game/roles_experimental.go` and `backend/internal/engine/engine_exp.go`, powering **《残环碎轨》(`bc`)**, **《死无定数》(`ud`)**, **《瓦釜雷鸣》(`cf`)**, and 80-role cross-edition custom boards.

## Townsfolk (镇民 — 5)
- **Preacher (`preacher` · 传教士)**: First night & each night, choose 1 player; if you choose a Minion, they learn this and permanently lose their ability.
- **Farmer (`farmer` · 农夫)**: When you die at night, 1 living good player immediately becomes a new Farmer.
- **Balloonist (`balloonist` · 气球驾驶员)**: Each night, learn 1 player whose character type (Townsfolk/Outsider/Minion/Demon) differs from last night. [+0 or +1 Outsider]
- **Cannibal (`cannibal` · 食人族)**: Each night*, gain the ability of the most recently executed player; if they were evil, you are poisoned until a good player dies by execution.
- **Amnesiac (`amnesiac` · 失忆者)**: Bound to a hidden auto-evaluated ability at setup; receive cryptic clues each night and privately guess your ability once per day (`amnesiac_guess`) to learn how close you are.

## Minions (爪牙 — 3)
- **Marionette (`marionette` · 提线木偶)**: Always placed adjacent to the Demon during setup; believes they are an out-of-play Good Townsfolk and is excluded from evil team recognition, while the Demon learns who their Marionette is on Night 1.
- **Mezepheles (`mezepheles` · 灵言师)**: Learns a secret Chinese word on Night 1; the first living good player to say that word in daytime public chat silently turns evil that night.
- **Widow (`widow` · 寡妇)**: On Night 1, views the full Grimoire and permanently poisons 1 player (while Widow stays alive); 1 random good player is alerted that a Widow is in play.
