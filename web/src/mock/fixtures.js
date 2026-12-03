// 演示数据生成器：只在 mock 模式（地址栏 ?mock=1）下被使用。
// 所有数值都由证券代码与日期确定性推导，刷新页面不会随机跳动；
// 数据形状对齐 internal/marketdata/httpapi/openapi.yaml，字段缺失时按 null 而不是 0 处理。

const CATALOG = [
  ["600519.SH", "贵州茅台", "白酒", 1680],
  ["000858.SZ", "五粮液", "白酒", 152],
  ["000568.SZ", "泸州老窖", "白酒", 178],
  ["600809.SH", "山西汾酒", "白酒", 214],
  ["601318.SH", "中国平安", "保险", 48],
  ["600036.SH", "招商银行", "银行", 36],
  ["000001.SZ", "平安银行", "银行", 11.2],
  ["601398.SH", "工商银行", "银行", 6.4],
  ["601988.SH", "中国银行", "银行", 4.9],
  ["601288.SH", "农业银行", "银行", 4.6],
  ["601939.SH", "建设银行", "银行", 7.8],
  ["601166.SH", "兴业银行", "银行", 17.5],
  ["600000.SH", "浦发银行", "银行", 7.2],
  ["600030.SH", "中信证券", "证券", 27],
  ["300059.SZ", "东方财富", "证券", 15.6],
  ["300750.SZ", "宁德时代", "电池", 246],
  ["002594.SZ", "比亚迪", "汽车整车", 268],
  ["601633.SH", "长城汽车", "汽车整车", 24],
  ["600104.SH", "上汽集团", "汽车整车", 15.2],
  ["000625.SZ", "长安汽车", "汽车整车", 13.4],
  ["601238.SH", "广汽集团", "汽车整车", 8.6],
  ["600276.SH", "恒瑞医药", "化学制药", 52],
  ["603259.SH", "药明康德", "医疗服务", 58],
  ["300760.SZ", "迈瑞医疗", "医疗器械", 268],
  ["300015.SZ", "爱尔眼科", "医疗服务", 12.8],
  ["600196.SH", "复星医药", "化学制药", 24],
  ["000333.SZ", "美的集团", "白色家电", 66],
  ["000651.SZ", "格力电器", "白色家电", 38],
  ["600690.SH", "海尔智家", "白色家电", 27],
  ["600887.SH", "伊利股份", "乳品", 28],
  ["603288.SH", "海天味业", "调味品", 39],
  ["601888.SH", "中国中免", "旅游零售", 68],
  ["600900.SH", "长江电力", "电力", 28],
  ["601012.SH", "隆基绿能", "光伏设备", 18.6],
  ["600438.SH", "通威股份", "光伏设备", 22.4],
  ["002460.SZ", "赣锋锂业", "能源金属", 36],
  ["600111.SH", "北方稀土", "小金属", 21],
  ["601899.SH", "紫金矿业", "黄金", 18.2],
  ["600028.SH", "中国石化", "炼化贸易", 6.3],
  ["601857.SH", "中国石油", "油气开采", 8.4],
  ["601088.SH", "中国神华", "煤炭开采", 39],
  ["600309.SH", "万华化学", "化工", 78],
  ["600585.SH", "海螺水泥", "水泥", 24],
  ["002415.SZ", "海康威视", "安防设备", 31],
  ["000725.SZ", "京东方A", "面板", 4.2],
  ["002475.SZ", "立讯精密", "消费电子", 38],
  ["300124.SZ", "汇川技术", "工控设备", 58],
  ["002230.SZ", "科大讯飞", "软件开发", 44],
  ["600050.SH", "中国联通", "通信服务", 4.8],
  ["600941.SH", "中国移动", "通信服务", 108],
  ["601728.SH", "中国电信", "通信服务", 6.2],
  ["002027.SZ", "分众传媒", "广告营销", 6.8],
  ["000100.SZ", "TCL科技", "面板", 4.6],
  ["002714.SZ", "牧原股份", "养殖", 42],
  ["000002.SZ", "万科A", "房地产", 8.2],
  ["600048.SH", "保利发展", "房地产", 9.4],
  ["601668.SH", "中国建筑", "建筑装饰", 5.8],
  ["601390.SH", "中国中铁", "建筑装饰", 6.1]
];

export const MOCK_CATALOG = CATALOG.map(([symbol, name, industry, price]) => ({ symbol, name, industry, price }));

const INDUSTRIES = ["白酒", "银行", "证券", "电池", "汽车整车", "化学制药", "医疗服务", "白色家电", "光伏设备", "半导体", "软件开发", "通信服务", "煤炭开采", "房地产", "建筑装饰", "化工", "消费电子", "养殖"];
const CONCEPTS = ["人工智能", "算力租赁", "低空经济", "固态电池", "人形机器人", "数据要素", "合成生物", "可控核聚变", "车路云一体化", "国产替代"];

/** 简单确定性散列，保证同一代码每次生成同一组数值。 */
function seedOf(text) {
  let hash = 2166136261;
  for (const char of String(text)) {
    hash ^= char.codePointAt(0);
    hash = Math.imul(hash, 16777619);
  }
  return (hash >>> 0) || 1;
}

function rand(seed) {
  let state = seed;
  return () => {
    state ^= state << 13; state >>>= 0;
    state ^= state >> 17;
    state ^= state << 5; state >>>= 0;
    return state / 4294967296;
  };
}

const round = (value, digits = 2) => Number(Number(value).toFixed(digits));

function isoDaysAgo(days) {
  const date = new Date(Date.now() - days * 86400000);
  return date.toISOString();
}

function lastTradingDays(count) {
  const days = [];
  const cursor = new Date();
  while (days.length < count) {
    const weekday = cursor.getUTCDay();
    if (weekday !== 0 && weekday !== 6) days.push(cursor.toISOString().slice(0, 10));
    cursor.setUTCDate(cursor.getUTCDate() - 1);
  }
  return days.reverse();
}

function findStock(symbol) {
  const normalized = String(symbol || "").trim().toUpperCase();
  return MOCK_CATALOG.find((item) => item.symbol === normalized) || {
    symbol: normalized || "600519.SH",
    name: "演示标的",
    industry: "综合",
    price: 25
  };
}

/** 单只股票的日 K 序列：随机游走，但同一代码完全可复现。 */
export function mockBars(symbol, count = 120) {
  const stock = findStock(symbol);
  const random = rand(seedOf(stock.symbol + ":bars"));
  const dates = lastTradingDays(Math.max(20, Math.min(250, count)));
  let close = stock.price * (0.82 + random() * 0.2);
  const bars = dates.map((tradeDate, index) => {
    const drift = (random() - 0.48) * 0.035;
    const open = close * (1 + (random() - 0.5) * 0.012);
    close = Math.max(0.5, close * (1 + drift));
    const high = Math.max(open, close) * (1 + random() * 0.012);
    const low = Math.min(open, close) * (1 - random() * 0.012);
    const previous = index === 0 ? open : null;
    return {
      symbol: stock.symbol,
      trade_date: tradeDate,
      period: "1d",
      open: round(open),
      high: round(high),
      low: round(low),
      close: round(close),
      ma5: null,
      ma20: null,
      ma120: null,
      ma250: null,
      volume: Math.round(2_000_000 + random() * 18_000_000),
      amount: Math.round((2_000_000 + random() * 18_000_000) * close),
      change_percent: previous ? null : null,
      adjustment_basis: "forward_adjusted",
      source: "mock",
      source_version: "demo-1",
      fetched_at: isoDaysAgo(0),
      normalized_at: isoDaysAgo(0),
      volume_unit: "shares",
      amount_unit: "CNY",
      quality_status: "valid",
      normalization_version: "mock-1"
    };
  });

  // 补均线与涨跌幅，保持"前后自洽"。
  bars.forEach((bar, index) => {
    const window = (size) => {
      if (index + 1 < size) return null;
      const slice = bars.slice(index + 1 - size, index + 1);
      return round(slice.reduce((sum, item) => sum + item.close, 0) / size);
    };
    bar.ma5 = window(5);
    bar.ma20 = window(20);
    bar.ma120 = window(120);
    bar.ma250 = window(250);
    if (index > 0) {
      bar.change_percent = round(((bar.close - bars[index - 1].close) / bars[index - 1].close) * 100);
    }
  });
  return bars;
}

export function mockQuote(symbol) {
  const stock = findStock(symbol);
  const bars = mockBars(stock.symbol, 30);
  const last = bars[bars.length - 1];
  const prev = bars[bars.length - 2];
  const random = rand(seedOf(stock.symbol + ":quote"));
  return {
    symbol: stock.symbol,
    name: stock.name,
    current_price: last.close,
    change: round(last.close - prev.close),
    change_percent: round(((last.close - prev.close) / prev.close) * 100),
    open: last.open,
    high: last.high,
    low: last.low,
    prev_close: prev.close,
    volume: last.volume,
    amount: last.amount,
    volume_ratio: round(0.6 + random() * 1.8),
    turnover_rate: round(0.3 + random() * 3.4),
    quote_time: isoDaysAgo(0),
    quote_time_semantics: "provider_snapshot_time",
    fetched_at: isoDaysAgo(0),
    normalized_at: isoDaysAgo(0),
    source: "mock",
    source_version: "demo-1",
    volume_unit: "shares",
    amount_unit: "CNY",
    adjustment_basis: "forward_adjusted",
    quality_status: "valid",
    quality_reasons: [],
    normalization_version: "mock-1"
  };
}

export function mockBundle(symbol) {
  const stock = findStock(symbol);
  const quote = mockQuote(stock.symbol);
  return {
    symbol: stock.symbol,
    name: stock.name,
    quote,
    daily_bars: mockBars(stock.symbol, 120),
    sources: { quote: "mock", daily_bars: "mock", adjustment: "mock" },
    warnings: [],
    snapshot_id: "mock-" + stock.symbol.toLowerCase().replace(".", "-"),
    analysis_reference_time: isoDaysAgo(0),
    fetched_at: isoDaysAgo(0),
    quality_status: "valid"
  };
}

const INDEX_DEFS = [
  ["000001.SH", "上证指数", 3180],
  ["399001.SZ", "深证成指", 10120],
  ["399006.SZ", "创业板指", 2065],
  ["000300.SH", "沪深300", 3720],
  ["000688.SH", "科创50", 980],
  ["000905.SH", "中证500", 5680]
];

export function mockMarketIndices() {
  const items = INDEX_DEFS.map(([code, name, base]) => {
    const random = rand(seedOf(code + ":index"));
    const percent = round((random() - 0.45) * 2.4);
    const change = round((base * percent) / 100);
    return {
      code,
      symbol: code,
      name,
      current_price: round(base + change),
      latest_price: round(base + change),
      change,
      change_percent: percent,
      quote_time: isoDaysAgo(0),
      source: "mock",
      quality_status: "valid"
    };
  });
  return {
    items,
    source: "mock",
    source_version: "demo-1",
    fetched_at: isoDaysAgo(0),
    provider_time: isoDaysAgo(0),
    provider_report_date: new Date().toISOString().slice(0, 10),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockBreadth() {
  return {
    advancing_count: 2864,
    declining_count: 1986,
    unchanged_count: 132,
    unclassified_count: 4,
    total_securities: 4986,
    covered_securities: 4986,
    amount_coverage_count: 4986,
    total_amount_cny: 812_400_000_000,
    provider_report_date: new Date().toISOString().slice(0, 10),
    fetched_at: isoDaysAgo(0),
    source: "mock",
    source_version: "demo-1",
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockSectors({ type = "industry", limit = 10, direction = "up", sortBy = "change_percent" } = {}) {
  const names = type === "concept" ? CONCEPTS : INDUSTRIES;
  const random = rand(seedOf(type + sortBy));
  const items = names.map((name, index) => {
    const percent = round((random() - 0.35) * 6);
    const leader = MOCK_CATALOG[(index * 7) % MOCK_CATALOG.length];
    return {
      rank: index + 1,
      code: (type === "concept" ? "BK" : "SI") + String(1000 + index),
      name,
      change_percent: percent,
      change_percent_5d: round(percent * 1.8 + (random() - 0.5) * 3),
      amount: Math.round(8_000_000_000 + random() * 60_000_000_000),
      amount_unit: "CNY",
      advancing_count: Math.round(6 + random() * 20),
      declining_count: Math.round(2 + random() * 12),
      leading_stock: leader.name,
      leader_change_percent: round(3 + random() * 7)
    };
  });
  const sorted = items.sort((left, right) => direction === "down"
    ? (left[sortBy] ?? left.change_percent) - (right[sortBy] ?? right.change_percent)
    : (right[sortBy] ?? right.change_percent) - (left[sortBy] ?? left.change_percent));
  const sliced = sorted.slice(0, Math.max(1, Math.min(50, Number(limit) || 10))).map((item, index) => ({ ...item, rank: index + 1 }));
  return {
    type,
    category: type,
    direction,
    sort_by: sortBy,
    total: items.length,
    items: sliced,
    source: "mock",
    source_version: "demo-1",
    fetched_at: isoDaysAgo(0),
    provider_report_date: new Date().toISOString().slice(0, 10),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockLimitPool({ type = "up", limit = 30 } = {}) {
  const random = rand(seedOf("pool:" + type));
  const items = MOCK_CATALOG.slice(0, Math.min(12, Number(limit) || 12)).map((stock, index) => ({
    symbol: stock.symbol,
    name: stock.name,
    industry: stock.industry,
    change_percent: type === "up" ? round(9.8 + random()) : round(-9.9 - random()),
    consecutive_boards: type === "up" ? 1 + (index % 4) : null,
    first_touch_time: "09:3" + (index % 10) + ":00",
    last_touch_time: "14:5" + (index % 10) + ":00"
  }));
  return {
    type,
    trade_date: new Date().toISOString().slice(0, 10),
    has_data: true,
    total: items.length,
    items,
    source: "mock",
    source_version: "demo-1",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockHotStocks({ type = "popular", limit = 20 } = {}) {
  const random = rand(seedOf("hot:" + type));
  const items = MOCK_CATALOG.slice(0, Math.min(20, Number(limit) || 20)).map((stock, index) => ({
    rank: index + 1,
    symbol: stock.symbol,
    name: stock.name,
    latest_price: round(stock.price),
    change_percent: round((random() - 0.4) * 8),
    rank_change: Math.round((random() - 0.5) * 12)
  }));
  return {
    type,
    items,
    source: "mock",
    source_version: "demo-1",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockMarketCapitalFlow({ start = "", end = "" } = {}) {
  const random = rand(seedOf("mcf"));
  const dates = lastTradingDays(20);
  const items = dates.map((tradeDate, index) => {
    const net = Math.round((random() - 0.45) * 60_000_000_000);
    return {
      trade_date: tradeDate,
      close_sh: round(3180 + index * 3 + (random() - 0.5) * 20),
      change_percent_sh: round((random() - 0.5) * 1.6),
      close_sz: round(10120 + index * 12 + (random() - 0.5) * 90),
      change_percent_sz: round((random() - 0.5) * 2),
      net_amount_cny: net,
      net_amount_rate_percent: round((net / 800_000_000_000) * 100)
    };
  });
  return {
    start_date: start || items[0].trade_date,
    end_date: end || items[items.length - 1].trade_date,
    total: items.length,
    items,
    source: "mock",
    source_version: "demo-1",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockMarketSentimentHistory({ start = "", end = "", limit = 120 } = {}) {
  const random = rand(seedOf("sentiment"));
  const dates = lastTradingDays(Math.min(60, Number(limit) || 60));
  const items = dates.map((tradeDate) => ({
    trade_date: tradeDate,
    score: round(35 + random() * 40, 1),
    advancing_count: Math.round(1800 + random() * 1800),
    declining_count: Math.round(1500 + random() * 1800),
    limit_up_count: Math.round(20 + random() * 60),
    limit_down_count: Math.round(2 + random() * 20)
  }));
  return {
    start_date: start || items[0].trade_date,
    end_date: end || items[items.length - 1].trade_date,
    total: items.length,
    items,
    source: "mock",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockMarketStocks({ page = 1, pageSize = 50 } = {}) {
  const size = Math.max(1, Math.min(100, Number(pageSize) || 50));
  const current = Math.max(1, Math.trunc(Number(page) || 1));
  const from = (current - 1) * size;
  const slice = MOCK_CATALOG.slice(from, from + size);
  const items = slice.map((stock) => {
    const quote = mockQuote(stock.symbol);
    return {
      symbol: stock.symbol,
      name: stock.name,
      quote,
      ma5: quote.current_price ? round(quote.current_price * 0.995) : null,
      ma20: quote.current_price ? round(quote.current_price * 0.98) : null,
      quality_status: "valid",
      quality_reasons: []
    };
  });
  return {
    page: current,
    page_size: size,
    total: MOCK_CATALOG.length,
    total_is_lower_bound: false,
    coverage_ratio: 1,
    quote_succeeded: items.length,
    quote_failed: 0,
    items,
    universe_source: "mock",
    universe_source_version: "demo-1",
    universe_fetched_at: isoDaysAgo(0),
    fetched_at: isoDaysAgo(0),
    ma_adjustment_basis: "forward_adjusted",
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockQuotes(symbols) {
  const list = String(symbols || "").split(",").map((item) => item.trim()).filter(Boolean);
  const items = list.map((symbol) => ({ symbol: findStock(symbol).symbol, quote: mockQuote(symbol), quality_status: "valid" }));
  return {
    items,
    total: items.length,
    succeeded: items.length,
    failed: 0,
    fetched_at: isoDaysAgo(0),
    quality_status: "valid"
  };
}

export function mockSearch(query) {
  const keyword = String(query || "").trim();
  const matched = MOCK_CATALOG.filter((stock) => !keyword || stock.symbol.includes(keyword) || stock.name.includes(keyword)).slice(0, 10);
  return {
    query: keyword,
    items: matched.map((stock) => ({ symbol: stock.symbol, name: stock.name, security_type: "stock", listing_status: "listed", industry: stock.industry })),
    total: matched.length,
    quality_status: "valid"
  };
}

export function mockProfile(symbol) {
  const stock = findStock(symbol);
  const random = rand(seedOf(stock.symbol + ":profile"));
  const shares = Math.round(1_000_000_000 + random() * 8_000_000_000);
  return {
    symbol: stock.symbol,
    name: stock.name,
    security_type: "stock",
    security_type_label: "A 股股票",
    listing_status: "listed",
    listing_status_label: "正常上市",
    ipo_date: "2001-08-27",
    out_date: null,
    industry: stock.industry,
    board_code: "BK" + String(1000 + (seedOf(stock.industry) % 400)),
    pe_dynamic: round(9 + random() * 40),
    pb: round(0.8 + random() * 8),
    market_cap_cny: Math.round(shares * stock.price),
    float_market_cap_cny: Math.round(shares * stock.price * 0.72),
    total_shares: shares,
    float_shares: Math.round(shares * 0.72),
    roe_percent: round(4 + random() * 22),
    net_profit_margin_percent: round(3 + random() * 35),
    gross_margin_percent: round(12 + random() * 60),
    net_profit_cny: Math.round(shares * stock.price * 0.06),
    normalization_version: "mock-1",
    source: "mock",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockBoards(symbol) {
  const stock = findStock(symbol);
  const items = [stock.industry, "融资融券", "沪股通", "沪深300"].map((name, index) => ({
    code: "BK" + String(2000 + index),
    name,
    change_percent: round(Number(((seedOf(stock.symbol + name) % 400) / 100 - 2).toFixed(2))),
    source: "mock",
    source_version: "demo-1",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  }));
  return {
    symbol: stock.symbol,
    has_data: true,
    total: items.length,
    items,
    source: "mock",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockFundamentals(symbol, { year, quarter } = {}) {
  const stock = findStock(symbol);
  const random = rand(seedOf(stock.symbol + ":fund"));
  const period = { year: Number(year) || 2025, quarter: Number(quarter) || 3 };
  const metric = (key, name, value, unit) => ({ key, name, value: round(value, 2), unit, source_field: "mock." + key });
  return {
    symbol: stock.symbol,
    year: period.year,
    quarter: period.quarter,
    has_data: true,
    sections: [
      {
        category: "profitability",
        report_date: `${period.year}-09-30`,
        publication_date: `${period.year}-10-28`,
        available_at: `${period.year}-10-28T00:00:00Z`,
        has_data: true,
        metrics: [
          metric("roe", "净资产收益率", 12 + random() * 12, "%"),
          metric("gross_margin", "销售毛利率", 25 + random() * 40, "%"),
          metric("net_margin", "销售净利率", 8 + random() * 25, "%")
        ],
        quality_status: "valid",
        quality_reasons: []
      },
      {
        category: "growth",
        report_date: `${period.year}-09-30`,
        publication_date: `${period.year}-10-28`,
        has_data: true,
        metrics: [
          metric("revenue_yoy", "营业收入同比", (random() - 0.3) * 30, "%"),
          metric("net_profit_yoy", "归母净利润同比", (random() - 0.3) * 40, "%")
        ],
        quality_status: "valid",
        quality_reasons: []
      },
      {
        category: "solvency",
        report_date: `${period.year}-09-30`,
        publication_date: `${period.year}-10-28`,
        has_data: true,
        metrics: [metric("debt_ratio", "资产负债率", 20 + random() * 50, "%")],
        quality_status: "valid",
        quality_reasons: []
      }
    ],
    source: "mock",
    source_version: "demo-1",
    fetched_at: isoDaysAgo(0),
    system_observed_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockAnnouncements(symbol, { page = 1, pageSize = 20 } = {}) {
  const stock = findStock(symbol);
  const titles = [
    "关于 2025 年第三季度报告的公告",
    "关于回购公司股份的进展公告",
    "关于召开 2025 年第二次临时股东大会的通知",
    "关于部分董事、监事减持计划期间届满的公告",
    "关于使用闲置自有资金进行现金管理的公告"
  ];
  const items = titles.map((title, index) => ({
    title,
    title_chinese: title,
    announcement_date: lastTradingDays(20)[19 - index * 2] || new Date().toISOString().slice(0, 10),
    published_at: isoDaysAgo(index * 2 + 1),
    category: index % 2 === 0 ? "定期报告" : "临时公告",
    source_url: "https://data.eastmoney.com/notices/detail/" + stock.symbol.slice(0, 6) + ".html",
    quality_status: "valid",
    quality_reasons: []
  }));
  return {
    symbol: stock.symbol,
    items,
    total: items.length,
    returned: items.length,
    has_more: false,
    page: Number(page) || 1,
    page_size: Math.max(1, Number(pageSize) || 20),
    source: "mock",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockChipDistribution(symbol) {
  const quote = mockQuote(symbol);
  const random = rand(seedOf(String(symbol) + ":chip"));
  const average = quote.current_price;
  return {
    symbol: quote.symbol,
    has_data: true,
    average_cost: round(average * 0.97),
    cost_90_low: round(average * 0.86),
    cost_90_high: round(average * 1.12),
    cost_70_low: round(average * 0.92),
    cost_70_high: round(average * 1.06),
    profit_ratio: round(0.45 + random() * 0.4, 4),
    concentration_90: round(0.05 + random() * 0.06, 4),
    concentration_70: round(0.03 + random() * 0.04, 4),
    data_date: new Date().toISOString().slice(0, 10),
    provider_report_date: new Date().toISOString().slice(0, 10),
    source: "mock",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockStockCapitalFlow(symbol) {
  const random = rand(seedOf(String(symbol) + ":flow"));
  return {
    symbol: findStock(symbol).symbol,
    has_data: true,
    main_net_inflow_yuan: Math.round((random() - 0.35) * 400_000_000),
    inflow_5d_yuan: Math.round((random() - 0.35) * 1_200_000_000),
    inflow_10d_yuan: Math.round((random() - 0.35) * 2_400_000_000),
    observations: 10,
    source: "mock",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockValuations(symbol) {
  const stock = findStock(symbol);
  const random = rand(seedOf(stock.symbol + ":val"));
  return {
    requested_symbols: [stock.symbol],
    items: [{
      symbol: stock.symbol,
      pe_ttm: round(9 + random() * 35),
      pe_mrq: round(9 + random() * 35),
      pb_mrq: round(0.8 + random() * 6),
      ps_ttm: round(1 + random() * 8),
      pcf_ttm: round(3 + random() * 20),
      source: "mock",
      quality_status: "valid",
      quality_reasons: []
    }],
    missing_symbols: [],
    source: "mock",
    fetched_at: isoDaysAgo(0),
    quality_status: "valid",
    quality_reasons: []
  };
}

export function mockDataSources() {
  const source = (id, name, overrides = {}) => ({
    id,
    name,
    status: "enabled",
    enabled: true,
    normalization_version: "mock-1",
    source_version: "demo-1",
    quote_capable: true,
    daily_bar_capable: true,
    stock_basic_capable: true,
    sector_ranking_capable: true,
    index_quote_capable: true,
    market_breadth_capable: true,
    limit_pool_capable: true,
    stock_boards_capable: true,
    fundamentals_capable: true,
    valuation_capable: true,
    hot_ranking_capable: true,
    chip_capable: true,
    capital_flow_capable: true,
    announcements_capable: true,
    dragon_tiger_capable: false,
    trading_calendar_capable: false,
    ...overrides
  });
  return {
    sources: [
      source("mock-market", "演示行情源"),
      source("mock-research", "演示研究源", { quote_capable: false, daily_bar_capable: false, hot_ranking_capable: false })
    ],
    normalization_version: "mock-1",
    quality_status: "valid"
  };
}

export function mockDiagnostics() {
  return {
    items: [
      { scope: "market.quotes", ok: true, status: "ok", value: 60, timed: 12, code: "" },
      { scope: "market.bars", ok: true, status: "ok", value: 120, timed: 18, code: "" },
      { scope: "stocks.profile", ok: true, status: "ok", value: 1, timed: 9, code: "" }
    ],
    total: 3,
    observed_from: "mock",
    quality_status: "valid"
  };
}

export function mockHealth() {
  return { status: "ok", checks: [], uptime_seconds: 86400, version: "mock" };
}

/** 研究 Run 演示聚合：四个 Stage 全部成功，结果只用于界面演示。 */
export function mockRunAggregate(runRef = "run-mock-0001", status = "succeeded") {
  const now = new Date().toISOString();
  const stageStatus = {
    running: ["running", "pending", "pending", "pending"],
    succeeded: ["succeeded", "succeeded", "succeeded", "succeeded"],
    cancelled: ["succeeded", "cancelled", "cancelled", "cancelled"],
    failed: ["succeeded", "failed", "blocked", "blocked"]
  }[status] || ["succeeded", "succeeded", "succeeded", "succeeded"];
  const run = {
    schema_version: "1.0.0",
    run_ref: runRef,
    status,
    version: 3,
    system_as_of: now,
    deadline_at: now,
    template_ref: "quant.research",
    template_version: "1.0.0",
    template_fingerprint: "mock-fingerprint",
    input_snapshot_refs: ["mock://snapshot/1"],
    result_summary_ref: "mock://summary/1",
    originating_request_id: "mock-request",
    correlation_id: "mock-correlation",
    termination_reason: null,
    created_at: now,
    started_at: now,
    finished_at: now
  };
  const stages = ["quant.sma20", "quant.factor", "quant.trend", "quant.risk"].map((code, index) => ({
    schema_version: "1.0.0",
    stage_ref: runRef + "-s" + (index + 1),
    run_ref: runRef,
    stage_code: code,
    status: stageStatus[index],
    version: 1,
    required: true,
    dependency_stage_refs: index === 0 ? [] : [runRef + "-s" + index],
    retry_policy_ref: "mock://retry/default",
    retry_at: null,
    output_ref: "mock://output/" + (index + 1),
    reason_codes: [],
    created_at: now,
    started_at: now,
    finished_at: now,
    quality_summary_ref: null,
    diagnostic_refs: []
  }));
  return {
    schema_version: "1.0.0",
    run,
    stages,
    result_summary: {
      stage_outcomes: Object.fromEntries(stages.map((stage) => [stage.stage_code, stage.status])),
      excluded_stages: [],
      missing_stage_codes: [],
      degraded_stage_codes: [],
      blocked_stage_codes: [],
      reason_codes: [],
      coverage: 1,
      quality_status: "valid",
      risk_gate_decisions: {},
      actionability_status: "actionable"
    }
  };
}

export function mockRunResults(runRef = "run-mock-0001") {
  const item = (resultType, id, payload) => ({
    result_type: resultType,
    result_id: id,
    result_status: "succeeded",
    quality_status: "valid",
    scope: { symbol: "600519.SH" },
    system_as_of: new Date().toISOString(),
    authorization_ref: "mock://authorization/" + id,
    ...(payload === undefined ? {} : { payload })
  });
  return {
    schema_version: "1.1.0",
    resource_kind: "authorized_domain_results",
    run_ref: runRef,
    results: [
      item("indicator", "mock-sma20", { metric: "ma20", value: 1521.34, unit: "CNY", window: 20 }),
      item("factor", "mock-momentum", { factor_code: "momentum_5d", value: 2.15, unit: "percent", window: 5 }),
      item("trend", "mock-trend", { direction: "up", strength: 0.62, window: 20 }),
      item("risk", "mock-risk")
    ]
  };
}
