// StatsService — 服务端持久化历史战绩与胜率榜查询客户端
//
// [IN]  services/ApiService（GET /v1/stats/history）
// [OUT] HomeScreen.vue / StatsModal.vue
// [POS] 统一封装服务端战绩拉取，所有对局由后端在 game.ended 时自动落盘至 DATA_DIR/match_history.json

import apiService from "./ApiService";

export function fetchServerStats(options = {}) {
  return apiService.getStatsHistory(options);
}

export function findPlayerInLeaderboard(statsData, nickname) {
  const nick = String(nickname || "").trim().toLowerCase();
  if (!nick || !statsData || !Array.isArray(statsData.leaderboard)) return null;
  return statsData.leaderboard.find(p => p && String(p.nickname || "").trim().toLowerCase() === nick) || null;
}
