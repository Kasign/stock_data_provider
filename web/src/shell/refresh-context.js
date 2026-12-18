// 顶栏刷新按钮在各一级 Tab 下的语义与提示。
// 抽成模块后，视图切换只负责传入当前视图，不再在 app.js 里维护一份长常量。

export const REFRESH_BUTTON_CONTEXT = Object.freeze({
  market: { label: "刷新首页数据", title: "刷新核心指数、市场涨跌分布、行业/概念排行、涨跌停池、人气/飙升榜、龙虎榜与交易日历。" },
  stocks: { label: "重新查询个股行情", title: "使用当前输入的股票代码、日 K 数量、复权口径和日期范围重新查询。" },
  watchlist: { label: "刷新自选股列表", title: "重新读取当前浏览器本地保存的自选股，不会向服务器同步列表。" },
  research: { label: "刷新研究任务", title: "重新读取当前 Run 状态与阶段事件；研究任务不再占用独立入口。" },
  screening: { label: "检查服务连接（选股接口待接入）", title: "选股任务与候选 API 尚未接入；此操作只刷新行情与分析服务连接状态。" },
  quant: { label: "检查服务连接（回测接口待接入）", title: "因子、策略与回测接口尚未接入；此操作只刷新行情与分析服务连接状态。" },
  chat: { label: "检查服务连接（问股接口待接入）", title: "问股 API 尚未接入；此操作只刷新行情与分析服务连接状态。" },
  learn: { label: "检查服务连接（知识接口待接入）", title: "知识内容接口尚未接入；此操作只刷新行情与分析服务连接状态。" },
  system: { label: "重新运行系统检查", title: "刷新健康检查、后台任务、通知、告警与数据诊断；研究 Run 请到研究中心查看。" },
  settings: { label: "检查服务连接", title: "检查当前已保存的行情/分析 API；未保存的连接草稿可在设置中心的连接与服务分组中检查。" },
  stock: { label: "刷新当前标的", title: "重新读取当前股票的行情、日 K、技术指标与公司资料。" }
});

/**
 * @param {HTMLElement | null} button 顶栏刷新按钮
 * @param {string} view 当前一级视图
 */
export function syncRefreshButtonContext(button, view) {
  if (!button) return;
  const context = REFRESH_BUTTON_CONTEXT[view] || REFRESH_BUTTON_CONTEXT.market;
  button.setAttribute("aria-label", context.label);
  button.title = context.title;
}
