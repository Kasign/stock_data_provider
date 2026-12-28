import { getMarketBreadth, getMarketCapitalFlow, getMarketHotStocks, getMarketIndices, getMarketLimitPool, getMarketSentimentHistory, getMarketSectors, listNewsEvidence } from "./api.js";
import { describeApiError, finiteNumberOrNull, formatCompact, formatDateTime, formatPercent, formatPrice, qualityLabel } from "./format.js";
const $ = (s) => document.querySelector(s);
const KEYS = ["indices", "breadth", "sectors", "pool", "hot", "news"];
const REFRESH_OUTCOMES = new Set(["received", "unsupported", "provider_unavailable", "auth_failed", "failed", "cancelled"]);
let latestIndicesData = null;
let latestBreadthData = null;
let radarDimension = "sector";
export function isCurrentSentimentHistoryRequest(sequence, currentSequence, signal) {
 return sequence === currentSequence && signal?.aborted !== true;
}
export function summarizeMarketOverviewRefresh(outcomes) {
 const normalized = (Array.isArray(outcomes) ? outcomes : []).map(value => REFRESH_OUTCOMES.has(value) ? value : "failed");
 if (!normalized.length) return "本次未执行市场模块请求";
 const count = value => normalized.filter(item => item === value).length;
 const parts = [`本次收到 ${count("received")}/${normalized.length} 个模块响应`];
 if (count("unsupported")) parts.push(`接口尚未提供 ${count("unsupported")} 个`);
 if (count("provider_unavailable")) parts.push(`Provider 不可用 ${count("provider_unavailable")} 个`);
 if (count("auth_failed")) parts.push(`鉴权失败 ${count("auth_failed")} 个`);
 if (count("failed")) parts.push(`读取失败 ${count("failed")} 个`);
 if (count("cancelled")) parts.push(`已取消 ${count("cancelled")} 个`);
 if (count("received") === normalized.length) parts.push("请查看各模块来源时间与质量状态");
 return parts.join("；");
}
function el(tag, cls = "", text = "") { const n=document.createElement(tag); if(cls)n.className=cls; if(text!==undefined&&text!==null)n.textContent=String(text); return n; }
function isValidTradeDate(value) {
 const date=String(value??"");
 if(!/^\d{4}-\d{2}-\d{2}$/.test(date))return false;
 const timestamp=Date.parse(date+"T00:00:00Z");
 return Number.isFinite(timestamp)&&new Date(timestamp).toISOString().slice(0,10)===date;
}
export function validateMarketDateRange(start,end,maxCalendarDays=null) {
 if(!start||!end)return "请选择开始和结束日期。";
 if(!isValidTradeDate(start)||!isValidTradeDate(end))return "请选择有效的开始和结束日期。";
 if(start>end)return "开始日期不能晚于结束日期。";
 if(Number.isInteger(maxCalendarDays)&&maxCalendarDays>0){
  const startTime=Date.parse(start+"T00:00:00Z"),endTime=Date.parse(end+"T00:00:00Z");
  const days=Math.floor((endTime-startTime)/86400000)+1;
  if(days>maxCalendarDays)return "日期范围不能超过 "+maxCalendarDays+" 个自然日。";
 }
 return "";
}
function count(v) { const n=finiteNumberOrNull(v); return n!==null&&n>=0?Math.trunc(n).toLocaleString("zh-CN"):"—"; }
export function formatMarketSentimentCount(value,isLowerBound=false) {
 const formatted=count(value);
 return isLowerBound&&formatted!=="—"?"≥"+formatted:formatted;
}
function signed(v, fmt) { const n=finiteNumberOrNull(v); if(n===null)return "—";return (n>0?"+":"")+fmt(n); }
function dir(v) { const n=finiteNumberOrNull(v); if(n===null)return "market-data-unknown";return n>0?"market-data-positive":n<0?"market-data-negative":"market-data-flat"; }
function signedCount(v) { const n=finiteNumberOrNull(v); if(n===null)return "—";return (n>0?"+":"")+count(n); }
function sortedHistory(items) {
 return (Array.isArray(items)?items:[]).filter(item=>item&&isValidTradeDate(item.trade_date)).sort((a,b)=>String(a.trade_date).localeCompare(String(b.trade_date)));
}
export function describeBreadthIndexInsight(indicesData,breadthData) {
 const items=Array.isArray(indicesData?.items)?indicesData.items:[];
 const changes=items.map(item=>finiteNumberOrNull(item?.change_percent)).filter(value=>value!==null);
 const advancing=finiteNumberOrNull(breadthData?.advancing_count),declining=finiteNumberOrNull(breadthData?.declining_count);
 if(!changes.length||advancing===null||declining===null)return {ready:false,text:"等待核心指数与市场广度都返回后再做状态对照。"};
 const up=changes.filter(value=>value>0).length,down=changes.filter(value=>value<0).length;
 const breadthUp=advancing>declining,breadthDown=declining>advancing;
 let conclusion;
 if(up>down&&breadthDown)conclusion="指数多数上涨，但下跌家数更多：权重与个股广度存在背离。";
 else if(down>up&&breadthUp)conclusion="指数多数下跌，但上涨家数更多：权重指数与个股广度分化。";
 else if(up>down&&breadthUp)conclusion="指数与涨跌家数同向，市场广度支持指数表现。";
 else if(down>up&&breadthDown)conclusion="指数与涨跌家数同向，指数与个股广度均偏弱。";
 else conclusion="指数涨跌分化，需结合涨跌家数继续观察。";
 const chiNext=items.find(item=>/创业板/.test(String(item?.name||item?.code||item?.symbol||"")));
 const chiNextChange=chiNext?finiteNumberOrNull(chiNext.change_percent):null;
 const focus=chiNextChange===null?"":`创业板指 ${formatPercent(chiNextChange)}；`;
 return {ready:true,text:focus+conclusion};
}
export function summarizeSentimentReference(items) {
 const rows=sortedHistory(items),latest=rows[rows.length-1],previous=rows[rows.length-2];
 const empty={ratio:"—",ratioNote:"读取历史快照后计算",change:"—",changeNote:"读取历史快照后计算",fiveDay:"—",fiveDayNote:"读取历史快照后计算"};
 if(!latest)return empty;
 const latestAdv=finiteNumberOrNull(latest.advancing_count),latestDec=finiteNumberOrNull(latest.declining_count);
 const ratio=(latestAdv!==null&&latestDec!==null&&latestDec>0)?(latestAdv/latestDec).toFixed(2):"—";
 const ratioNote=ratio==="—"?"当前快照无法计算比值":`上涨 ${count(latestAdv)} / 下跌 ${count(latestDec)}`;
 let change="—",changeNote="前一交易日快照不可用";
 if(previous&&latestAdv!==null&&latestDec!==null){
  const prevAdv=finiteNumberOrNull(previous.advancing_count),prevDec=finiteNumberOrNull(previous.declining_count);
  if(prevAdv!==null&&prevDec!==null){change=`上涨 ${signedCount(latestAdv-prevAdv)}`;changeNote=`${latest.trade_date} 较 ${previous.trade_date} · 下跌 ${signedCount(latestDec-prevDec)}`;}
 }
 const sample=rows.slice(-5).map(item=>({adv:finiteNumberOrNull(item.advancing_count),dec:finiteNumberOrNull(item.declining_count)})).filter(item=>item.adv!==null&&item.dec!==null);
 let fiveDay="—",fiveDayNote="已保存快照不足，无法计算";
 if(sample.length){
  const advAvg=sample.reduce((sum,item)=>sum+item.adv,0)/sample.length;
  const decAvg=sample.reduce((sum,item)=>sum+item.dec,0)/sample.length;
  fiveDay=decAvg>0?(advAvg/decAvg).toFixed(2):"—";
  fiveDayNote=`上涨均值 ${count(Math.round(advAvg))} / 下跌均值 ${count(Math.round(decAvg))} · ${sample.length} 日样本`;
 }
 return {ratio,ratioNote,change,changeNote,fiveDay,fiveDayNote};
}
export function summarizeFlowReference(items) {
 const rows=sortedHistory(items).filter(item=>finiteNumberOrNull(item.net_amount_cny)!==null);
 const latest=rows[rows.length-1],previous=rows[rows.length-2];
 if(!latest)return {value:"—",note:"读取资金流历史后显示"};
 const latestNet=finiteNumberOrNull(latest.net_amount_cny),prevNet=previous?finiteNumberOrNull(previous.net_amount_cny):null;
 const value=(latestNet>0?"+":"")+formatCompact(latestNet)+" 元";
 const note=prevNet===null?`${latest.trade_date} · 无可比前一日`:`${latest.trade_date} · 较前一日 ${(latestNet-prevNet>0?"+":"")+formatCompact(latestNet-prevNet)} 元`;
 return {value,note};
}
export function formatMarketCapitalFlowAmount(value) {
 const amount=finiteNumberOrNull(value);
 return amount===null?"—":(amount>0?"+":"")+formatCompact(amount)+" 元";
}
export function buildMarketCapitalFlowRowModel(item) {
 return {
  netAmount:formatMarketCapitalFlowAmount(item?.net_amount_cny),
  extraLargeNetAmount:formatMarketCapitalFlowAmount(item?.extra_large_net_inflow_cny),
  extraLargeNetRate:formatPercent(item?.extra_large_net_inflow_rate_percent),
  largeNetAmount:formatMarketCapitalFlowAmount(item?.large_net_inflow_cny),
  largeNetRate:formatPercent(item?.large_net_inflow_rate_percent),
  mediumNetAmount:formatMarketCapitalFlowAmount(item?.medium_net_inflow_cny),
  mediumNetRate:formatPercent(item?.medium_net_inflow_rate_percent),
  smallNetAmount:formatMarketCapitalFlowAmount(item?.small_net_inflow_cny),
  smallNetRate:formatPercent(item?.small_net_inflow_rate_percent),
  netAmountRate:formatPercent(item?.net_amount_rate_percent)
 };
}
function marketCapitalFlowTierCell(row,amount,rate,directionValue) {
 const td=el("td",dir(directionValue));
 td.append(el("strong","market-table-primary",amount));
 td.append(el("small","market-table-secondary","比例 "+rate));
 row.append(td);
}
export function buildMarketCapitalFlowChartModel(items) {
 const rows=sortedHistory(items);
 const amounts=rows.map(item=>finiteNumberOrNull(item.net_amount_cny));
 const validAmounts=amounts.filter(value=>value!==null);
 const maxAbs=Math.max(0,...validAmounts.map(value=>Math.abs(value)));
 return {
  maxAbs,
  validCount:validAmounts.length,
  points:rows.map((item,index)=>{
   const amount=amounts[index];
   return {
    tradeDate:String(item.trade_date||""),
    amount,
    direction:amount===null?"missing":amount>0?"positive":amount<0?"negative":"flat",
    heightRatio:amount===null||maxAbs===0?0:Math.abs(amount)/maxAbs
   };
  })
 };
}
function setRadarFocus({label="当前维度聚焦",title="等待榜单读取",code="排名与涨跌幅来自服务端回包",value="—",detail="—",time="—"}={}) {
 const values={label,title,code,value,detail,time};
 for(const [key,val] of Object.entries(values)){const node=$("#market-radar-focus-"+key);if(node)node.textContent=val;}
}
function renderBreadthInsight() {
 const insight=describeBreadthIndexInsight(latestIndicesData,latestBreadthData);
 const node=$("#market-breadth-insight-text");
 if(node)node.textContent=insight.text;
}
function renderSentimentReference(items) {
 const summary=summarizeSentimentReference(items);
 const values={"adv-dec-ratio":summary.ratio,"adv-dec-note":summary.ratioNote,"sentiment-change":summary.change,"sentiment-change-note":summary.changeNote,"five-day":summary.fiveDay,"five-day-note":summary.fiveDayNote};
 for(const [key,value] of Object.entries(values)){const node=$("#market-v4-"+key);if(node)node.textContent=value;}
}
function renderFlowReference(items) {
 const summary=summarizeFlowReference(items);
 const value=$("#market-v4-flow-latest"),note=$("#market-v4-flow-note");
 if(value)value.textContent=summary.value;
 if(note)note.textContent=summary.note;
}
function badge(id,label,tone="pending",quality="") { const n=$("#"+id);if(!n)return;n.textContent=label;if(tone==="quality"){const q=["valid","degraded","stale","invalid","unknown"].includes(String(quality).toLowerCase())?String(quality).toLowerCase():"unknown";n.className="quality-pill quality-"+q;}else n.className="availability-pill "+(tone==="error"||tone==="warning"?"is-unavailable":tone==="success"?"is-local":"is-readonly"); }
function meta(id,parts) { const n=$("#"+id);if(n)n.textContent=parts.filter(v=>v!==null&&v!==undefined&&String(v).trim()).join(" · "); }
export function marketSnapshotEvidence(data,{reportDate=false,providerTime=false}={}) {
 const parts=["来源 "+(data?.source||"未报告")];
 if(reportDate)parts.push("源端报告日期 "+(data?.provider_report_date||"未提供"));
 parts.push("来源版本 "+(data?.source_version||"未报告"));
 if(providerTime)parts.push("源端准备时间 "+formatDateTime(data?.provider_time));
 parts.push("服务端采集时间 "+formatDateTime(data?.fetched_at));
 return parts;
}
function qualityReasons(id,values) { const d=$("#"+id),ul=d?.querySelector("ul");if(!d||!ul)return;ul.replaceChildren();const rows=Array.isArray(values)?values.filter(v=>String(v??"").trim()):[];d.hidden=!rows.length;rows.forEach(v=>ul.append(el("li","",v)));const s=d.querySelector("summary");if(s&&rows.length)s.textContent="数据质量说明（"+rows.length+"）"; }
function empty(root,msg) { root.replaceChildren(el("p","market-empty-state",msg)); }
function tableMessage(root,msg,colSpan=5) { root.replaceChildren();const tr=document.createElement("tr"),td=el("td","table-empty",msg);td.colSpan=colSpan;tr.append(td);root.append(tr); }
function cell(tr,value,cls="") { tr.append(el("td",cls,value===null||value===undefined||value===""?"—":value)); }
function pending(key,msg,tone="pending") {
 const ids={indices:"market-indices-status",breadth:"market-breadth-status",sectors:"market-sector-status",pool:"market-pool-status",hot:"market-hot-stocks-status"};
 const mids={indices:"market-indices-meta",breadth:"market-breadth-meta",sectors:"market-sector-meta",pool:"market-pool-meta",hot:"market-hot-stocks-meta"};
 const rids={indices:"market-indices-reasons",breadth:"market-breadth-reasons",sectors:"market-sector-reasons",pool:"market-pool-reasons",hot:"market-hot-stocks-reasons"};
 const label=tone==="error"?"读取失败":tone==="pending"?"加载中":"不可用";
 badge(ids[key],label,tone);meta(mids[key],[]);if(rids[key])qualityReasons(rids[key],[]);
 if(key==="indices"){latestIndicesData=null;renderBreadthInsight();empty($("#market-index-grid"),msg);}
 if(key==="breadth"){
  latestBreadthData=null;renderBreadthInsight();
  empty($("#market-breadth-values"),msg);
  ["#market-sentiment-advancing","#market-sentiment-declining","#market-sentiment-unchanged","#market-money-turnover"].forEach(id=>{const node=$(id);if(node)node.textContent="—";});
  const note=$("#market-money-turnover-note");if(note)note.textContent="本次市场广度数据不可用";
  const sentimentMeta=$("#market-sentiment-meta");if(sentimentMeta)sentimentMeta.textContent=msg;
 }
 if(key==="sectors"){tableMessage($("#market-sector-body"),msg);if(["sector","flow"].includes(radarDimension))setRadarFocus({label:radarDimension==="flow"?"行业资金 · 待接入":"板块表现 · 加载中",value:"—",detail:msg,time:"—"});}
 if(key==="pool"){tableMessage($("#market-pool-body"),msg);const node=$("#market-sentiment-pool");if(node)node.textContent="本次数据不可用";if(radarDimension==="pool")setRadarFocus({label:"涨停池 · 加载中",value:"—",detail:msg,time:"—"});}
 if(key==="hot"){tableMessage($("#market-hot-stocks-body"),msg);if(radarDimension==="hot")setRadarFocus({label:"个股人气 · 加载中",value:"—",detail:msg,time:"—"});}
 if(key==="news"){const status=$("#market-news-status");if(status){status.textContent=tone==="error"?"读取失败":tone==="pending"?"加载中":"不可用";status.className="availability-pill "+(tone==="error"?"is-unavailable":tone==="pending"?"is-readonly":"is-unavailable");}const empty=$("#market-news-empty"),list=$("#market-news-list");if(empty)empty.hidden=false;if(list){list.hidden=true;list.replaceChildren();}}
}
export function describeMarketOverviewError(err) {
 return describeApiError(err, "读取市场数据失败。");
}

export function defaultMarketCapitalFlowDateRange(now = new Date()) {
 const parts = new Intl.DateTimeFormat("en-US", {
  timeZone: "Asia/Shanghai", year: "numeric", month: "2-digit", day: "2-digit"
 }).formatToParts(now);
 const value = type => parts.find(part => part.type === type)?.value || "";
 const end = value("year") + "-" + value("month") + "-" + value("day");
 const [year, month, day] = end.split("-").map(Number);
 const startDate = new Date(Date.UTC(year, month - 1, day - 89));
 const start = startDate.getUTCFullYear() + "-" + String(startDate.getUTCMonth() + 1).padStart(2, "0") + "-" + String(startDate.getUTCDate()).padStart(2, "0");
 return { start, end };
}
function errorMessage(err) { return describeMarketOverviewError(err); }
function renderIndices(data) {
 latestIndicesData=data;renderBreadthInsight();
 const root=$("#market-index-grid"),items=Array.isArray(data?.items)?data.items.filter(v=>v&&typeof v==="object"):[ ];root.replaceChildren();
 if(!items.length){empty(root,"接口已响应，但未返回可展示的指数明细。");badge("market-indices-status",qualityLabel(data?.quality_status),"quality",data?.quality_status);meta("market-indices-meta",marketSnapshotEvidence(data));qualityReasons("market-indices-reasons",data?.quality_reasons);return;}
 items.forEach(item=>{const card=el("article","market-index-card"),head=el("div","market-index-card-heading"),identity=el("div","market-index-identity");
 identity.append(el("h4","",item.name||item.code||item.symbol||"指数名称未报告"),el("small","",item.code||item.symbol||"代码未报告"));
 const q=["valid","degraded","stale","invalid","unknown"].includes(String(item.quality_status||"").toLowerCase())?String(item.quality_status).toLowerCase():"unknown";
 head.append(identity,el("span","quality-pill quality-"+q,qualityLabel(item.quality_status)));
 const changes=el("div","market-index-changes");changes.append(el("span",dir(item.change),"涨跌 "+signed(item.change,formatPrice)),el("strong",dir(item.change_percent),formatPercent(item.change_percent)));
 const footer=el("div","market-index-card-footer"),foot=[];if(item.quote_time)foot.push("行情时间 "+formatDateTime(item.quote_time));foot.push("来源 "+(item.source||data.source||"未报告"));footer.append(el("small","",foot.join(" · ")));
 if(Array.isArray(item.quality_reasons)&&item.quality_reasons.length)footer.append(el("small","market-index-reasons",item.quality_reasons.join("；")));
 card.append(head,el("div","market-index-price",formatPrice(item.latest_price)),changes,footer);root.append(card);});
 badge("market-indices-status",qualityLabel(data.quality_status),"quality",data.quality_status);meta("market-indices-meta",marketSnapshotEvidence(data));qualityReasons("market-indices-reasons",data?.quality_reasons);
}
function renderBreadth(data) {
 latestBreadthData=data;renderBreadthInsight();
 const root=$("#market-breadth-values"),fields=[["上涨",data?.advancing_count,"market-data-positive"],["下跌",data?.declining_count,"market-data-negative"],["平盘",data?.unchanged_count,"market-data-flat"],["未分类",data?.unclassified_count,"market-data-unknown"]];
 qualityReasons("market-breadth-reasons",data?.quality_reasons);
 if($("#market-sentiment-advancing"))$("#market-sentiment-advancing").textContent=count(data?.advancing_count);
 if($("#market-sentiment-declining"))$("#market-sentiment-declining").textContent=count(data?.declining_count);
 if($("#market-sentiment-unchanged"))$("#market-sentiment-unchanged").textContent=count(data?.unchanged_count);
 if($("#market-money-turnover"))$("#market-money-turnover").textContent=data?.total_amount_cny===null||data?.total_amount_cny===undefined?"未提供":formatCompact(data.total_amount_cny)+" 元";
 if($("#market-money-turnover-note"))$("#market-money-turnover-note").textContent="金额覆盖 "+count(data?.amount_coverage_count)+" / "+count(data?.covered_securities)+" 只 · 仅为成交额汇总";
 if($("#market-sentiment-meta"))$("#market-sentiment-meta").textContent=["报告样本 "+count(data?.total_securities)+" 只","覆盖 "+count(data?.covered_securities)+" 只",...marketSnapshotEvidence(data,{reportDate:true})].join(" · ");
 if(!data||!fields.some(([,v])=>v!==null&&v!==undefined&&v!=="")){empty(root,"接口未返回可展示的涨跌分布字段。");badge("market-breadth-status",data?.quality_status?"数据字段不完整 · "+qualityLabel(data.quality_status):"数据字段不完整",data?.quality_status?"quality":"warning",data?.quality_status);return;}
 root.replaceChildren();fields.forEach(([label,value,cls])=>{const m=el("div","market-breadth-metric");m.append(el("small","",label),el("strong",cls,count(value)));root.append(m);});
 badge("market-breadth-status",qualityLabel(data.quality_status),"quality",data.quality_status);
 const amount=data.total_amount_cny===null||data.total_amount_cny===undefined?"全市场成交额未由此接口提供":"成交额 "+formatCompact(data.total_amount_cny)+" 元";
 meta("market-breadth-meta",["报告样本 "+count(data.total_securities)+" 只","覆盖样本 "+count(data.covered_securities)+" 只",amount,...marketSnapshotEvidence(data,{reportDate:true})]);
}
function sectorMetricSortBy(metric) {
 return metric==="amount"?"amount":metric==="five-day"?"change_5d":"change_percent";
}
function sectorMetricLabel(sortBy) {
 return sortBy==="amount"?"成交额":sortBy==="change_5d"?"近 5 日涨幅":"今日涨幅";
}
function sectorMetricValue(item,sortBy) {
 if(sortBy==="amount"){
  const amount=finiteNumberOrNull(item.amount);
  return amount===null?"—":formatCompact(amount)+(item.amount_unit==="CNY"?" 元":"（单位未确认）");
 }
 return formatPercent(sortBy==="change_5d"?item.change_percent_5d:item.change_percent);
}
function renderSectors(data,metric="change",direction="up",requestedLimit=10) {
 const root=$("#market-sector-body"),items=Array.isArray(data?.items)?data.items.filter(v=>v&&typeof v==="object"):[ ];root.replaceChildren();
 const sortBy=["change_percent","amount","change_5d"].includes(data?.sort_by)?data.sort_by:sectorMetricSortBy(metric);
 const sortLabel=sectorMetricLabel(sortBy),directionLabel=(data?.direction||direction)==="down"?"从低到高":"从高到低";
 const heading=$("#market-sector-metric-heading");if(heading)heading.textContent=sortLabel;
 if(!items.length){tableMessage(root,"接口已响应，但没有返回板块记录；这不代表市场不存在相关板块。");badge("market-sector-status",qualityLabel(data?.quality_status),"quality",data?.quality_status);}
 else{items.forEach(item=>{const tr=document.createElement("tr");cell(tr,item.rank===null||item.rank===undefined?"—":count(item.rank),"market-rank-cell");const name=el("td");name.append(el("strong","market-table-primary",item.name||"名称未报告"),el("small","market-table-secondary",item.code||"代码未报告"));tr.append(name);const metricValue=sortBy==="amount"?finiteNumberOrNull(item.amount):sortBy==="change_5d"?item.change_percent_5d:item.change_percent;cell(tr,sectorMetricValue(item,sortBy),sortBy==="amount"?"market-rank-cell":dir(metricValue));cell(tr,item.leading_stock||"—");cell(tr,formatPercent(item.leader_change_percent),dir(item.leader_change_percent));root.append(tr);});badge("market-sector-status",qualityLabel(data.quality_status),"quality",data.quality_status);}
 meta("market-sector-meta",[(data?.category==="concept"?"概念":"行业")+"排行","排序维度 "+sortLabel,directionLabel,"请求上限 "+count(requestedLimit)+" 条","实际返回 "+count(items.length)+" 条","源端总数 "+count(data?.total),...marketSnapshotEvidence(data,{reportDate:true})]);qualityReasons("market-sector-reasons",data?.quality_reasons);
 if(items.length&&["sector","flow"].includes(radarDimension)){
  const first=items[0];setRadarFocus({label:"板块表现 · 第 1 名",title:first.name||"名称未报告",code:first.code||"代码未报告",value:sectorMetricValue(first,sortBy),detail:"领涨股 "+(first.leading_stock||"—")+" · 领涨幅 "+formatPercent(first.leader_change_percent),time:formatDateTime(data?.fetched_at)});
 }
}
function renderPool(data,requestedLimit=30) {
 const root=$("#market-pool-body"),items=Array.isArray(data?.items)?data.items.filter(v=>v&&typeof v==="object"):[ ];root.replaceChildren();
 if(!items.length){tableMessage(root,data?.has_data===false?"服务端未确认此池有可用数据；不能把当前空列表当作 0 只。":"接口未返回列表记录。");badge("market-pool-status",qualityLabel(data?.quality_status),"quality",data?.quality_status);}
 else{items.forEach(item=>{const tr=document.createElement("tr"),stock=el("td"),symbol=String(item.symbol||item.code||"").trim(),name=String(item.name||symbol||"名称未报告");stock.append(el("strong","market-table-primary",name),el("small","market-table-secondary",symbol||"代码未报告"));if(symbol){const actions=el("div","market-stock-entry-actions");[["stocks","查看行情"],["research","深度研究"]].forEach(([target,label])=>{const button=el("button","button button-secondary market-stock-entry-action",label);button.type="button";button.dataset.poolSymbol=symbol;button.dataset.poolName=name;button.dataset.poolAction=target;actions.append(button);});stock.append(actions);}tr.append(stock);cell(tr,formatPercent(item.change_percent),dir(item.change_percent));cell(tr,item.consecutive_boards===null||item.consecutive_boards===undefined?"—":count(item.consecutive_boards)+" 板");cell(tr,(item.first_touch_time||"—")+" / "+(item.last_touch_time||"—"),"market-touch-time");cell(tr,item.industry||"—");root.append(tr);});badge("market-pool-status",qualityLabel(data.quality_status),"quality",data.quality_status);}
 const label=data?.type==="down"?"跌停池":data?.type==="broken"?"炸板池":"涨停池";
 if($("#market-sentiment-pool"))$("#market-sentiment-pool").textContent=data?.has_data===false?"数据未确认":label+" · "+count(data?.total)+" 只";
 meta("market-pool-meta",[label,"交易日期 "+(data?.trade_date||poolDate||"中国时区当日（默认）"),"源端数量 "+count(data?.total),"请求上限 "+count(requestedLimit)+" 条","当前返回 "+count(items.length)+" 条",...marketSnapshotEvidence(data,{reportDate:true})]);qualityReasons("market-pool-reasons",data?.quality_reasons);
 if(items.length&&radarDimension==="pool"){
  const first=items[0];setRadarFocus({label:label+" · 第 1 名",title:first.name||first.symbol||first.code||"名称未报告",code:first.symbol||first.code||"代码未报告",value:formatPercent(first.change_percent),detail:"连板 "+(first.consecutive_boards===null||first.consecutive_boards===undefined?"—":count(first.consecutive_boards)+" 板")+" · 行业 "+(first.industry||"—"),time:formatDateTime(data?.fetched_at)});
 }
}
function renderHotStocks(data,requestedLimit=20) {
 const root=$("#market-hot-stocks-body"),items=Array.isArray(data?.items)?data.items.filter(item=>item&&typeof item==="object"):[];
 root.replaceChildren();
 if(!items.length) {
  tableMessage(root,"接口未返回人气榜/飙升榜记录；当前列表不是全市场证券的完整清单。");
  badge("market-hot-stocks-status",qualityLabel(data?.quality_status),"quality",data?.quality_status);
 } else {
  items.forEach(item=>{
   const tr=document.createElement("tr");
   cell(tr,item.rank===null||item.rank===undefined?"—":count(item.rank),"market-rank-cell");
   const stock=el("td"),button=el("button","market-hot-stock-link"),symbol=String(item.symbol||item.code||"").trim(),name=String(item.name||symbol||"名称未报告");
   button.type="button";button.dataset.hotSymbol=symbol;button.dataset.hotName=name;button.dataset.hotAction="stocks";button.disabled=!symbol;
   button.append(el("strong","market-table-primary",name),el("small","market-table-secondary",symbol||"代码未报告"));
   stock.append(button);
   if(symbol){const research=el("button","button button-secondary market-stock-entry-action","深度研究");research.type="button";research.dataset.hotSymbol=symbol;research.dataset.hotName=name;research.dataset.hotAction="research";stock.append(research);}
   tr.append(stock);
   const price=el("td");price.append(el("strong","market-table-primary",formatPrice(item.latest_price)),el("small","market-table-secondary","涨跌额 "+formatPrice(item.change)));tr.append(price);
   cell(tr,formatPercent(item.change_percent),dir(item.change_percent));
   cell(tr,item.rank_change===null||item.rank_change===undefined?"—":String(item.rank_change),"market-rank-cell");
   root.append(tr);
  });
  badge("market-hot-stocks-status",qualityLabel(data.quality_status),"quality",data.quality_status);
 }
 meta("market-hot-stocks-meta",[(data?.type==="surge"?"飙升榜":"人气榜"),"请求上限 "+count(requestedLimit)+" 条","实际返回 "+count(items.length)+" 条（非全市场总数）",...marketSnapshotEvidence(data,{providerTime:true}),"源端未提供可独立核验的行情快照时间"]);
 qualityReasons("market-hot-stocks-reasons",data?.quality_reasons);
 if(items.length&&radarDimension==="hot"){
  const first=items[0];setRadarFocus({label:(data?.type==="surge"?"飙升榜":"人气榜")+" · 第 1 名",title:first.name||first.symbol||first.code||"名称未报告",code:first.symbol||first.code||"代码未报告",value:formatPercent(first.change_percent),detail:"最新价 "+formatPrice(first.latest_price)+" · 排名变化 "+(first.rank_change===null||first.rank_change===undefined?"—":String(first.rank_change)),time:formatDateTime(data?.provider_time||data?.fetched_at)});
 }
}
function renderNews(data) {
 const root=$("#market-news-list"),empty=$("#market-news-empty"),status=$("#market-news-status");
 const items=Array.isArray(data?.items)?data.items.filter(item=>item&&typeof item==="object"):[];
 if(root){
  root.replaceChildren();
  items.forEach(item=>{
   const card=el("article","market-news-item");
   const title=String(item.title||"").trim();
   card.append(el("h3","market-news-item-title",title||"标题未报告"));
   const meta=el("div","market-news-item-meta");
   if(item.source_ref)meta.append(el("span","market-news-source",String(item.source_ref)));
   if(item.publisher_name)meta.append(el("span","",String(item.publisher_name)));
   if(item.published_at)meta.append(el("span","",formatDateTime(item.published_at)));
   if(item.availability_status==="unverified")meta.append(el("span","market-news-item-unverified","来源时间未核验"));
   card.append(meta);
   if(item.content_excerpt){
    const excerpt=el("p","market-news-item-excerpt",String(item.content_excerpt));
    card.append(excerpt);
   }
   root.append(card);
  });
 }
 if(empty)empty.hidden=items.length>0;
 if(root)root.hidden=items.length===0;
 if(status){
  if(items.length){status.textContent="已接入 "+items.length+" 条新闻证据";status.className="availability-pill is-local";}
  else{status.textContent="暂无可展示新闻";status.className="availability-pill is-readonly";}
 }
}
function renderMarketCapitalFlowChart(items) {
 const root=$("#market-capital-flow-chart");
 if(!root)return;
 const model=buildMarketCapitalFlowChartModel(items);
 root.replaceChildren();
 if(!model.points.length||model.validCount===0){
  empty(root,"该日期范围内没有可用的市场级净流入金额；缺失值不会按 0 处理。");
  return;
 }
 const bars=el("div","market-capital-flow-bars");
 bars.style.minWidth=Math.max(640,model.points.length*18)+"px";
 bars.setAttribute("aria-hidden","true");
 model.points.forEach((point,index)=>{
  const column=el("div","market-capital-flow-column");
  const amountLabel=point.amount===null?"未提供":(point.amount>0?"+":"")+formatCompact(point.amount)+" 元";
  column.title=point.tradeDate+" · "+amountLabel;
  const bar=el("span","market-capital-flow-bar is-"+point.direction);
  bar.style.height=(point.heightRatio*48).toFixed(2)+"px";
  bar.title=column.title;
  column.append(bar);
  if(index%5===0||index===model.points.length-1)column.append(el("span","market-capital-flow-date",point.tradeDate.slice(5)));
  bars.append(column);
 });
 root.append(bars);
}
function renderMarketCapitalFlow(data) {
 const root=$("#market-capital-flow-body"),items=Array.isArray(data?.items)?data.items.filter(item=>item&&typeof item==="object"):[];
 if(root){
  root.replaceChildren();
  if(!items.length)tableMessage(root,"接口已响应，但该日期范围内没有可展示的市场级资金流记录。",9);
  items.forEach(item=>{
   const row=document.createElement("tr");cell(row,item.trade_date||"—");
   const sh=el("td");sh.append(el("strong","market-table-primary",formatPrice(item.close_sh)),el("small","market-table-secondary","涨跌 "+formatPercent(item.change_percent_sh)));row.append(sh);
   const sz=el("td");sz.append(el("strong","market-table-primary",formatPrice(item.close_sz)),el("small","market-table-secondary","涨跌 "+formatPercent(item.change_percent_sz)));row.append(sz);
   const rowModel=buildMarketCapitalFlowRowModel(item);
   cell(row,rowModel.netAmount,dir(item.net_amount_cny));
   marketCapitalFlowTierCell(row,rowModel.extraLargeNetAmount,rowModel.extraLargeNetRate,item.extra_large_net_inflow_cny);
   marketCapitalFlowTierCell(row,rowModel.largeNetAmount,rowModel.largeNetRate,item.large_net_inflow_cny);
   marketCapitalFlowTierCell(row,rowModel.mediumNetAmount,rowModel.mediumNetRate,item.medium_net_inflow_cny);
   marketCapitalFlowTierCell(row,rowModel.smallNetAmount,rowModel.smallNetRate,item.small_net_inflow_cny);
   cell(row,rowModel.netAmountRate,dir(item.net_amount_rate_percent));root.append(row);
  });
 }
 badge("market-capital-flow-status",items.length?qualityLabel(data?.quality_status):"暂无历史记录",items.length?"quality":"warning",data?.quality_status);
 meta("market-capital-flow-meta",["请求 "+(data?.start_date||"未报告")+" 至 "+(data?.end_date||"未报告"),"返回 "+count(items.length)+" / "+count(data?.total)+" 条","来源 "+(data?.source||"未报告"),"版本 "+(data?.source_version||"未报告"),"采集时间 "+formatDateTime(data?.fetched_at)]);
 qualityReasons("market-capital-flow-reasons",data?.quality_reasons);
 renderFlowReference(items);
 renderMarketCapitalFlowChart(items);
}
export function bindMarketOverview(getSettings,onSelectStock) {
 const controllers={},generation={indices:0,breadth:0,sectors:0,pool:0,hot:0,news:0};let sectorType="industry",sectorMetric="change",sectorDirection="up",sectorLimit=10,poolType="up",poolDate="",poolLimit=30,hotType="popular",hotLimit=20,refreshGenerations=Object.create(null);
 let capitalFlowController=null,capitalFlowGeneration=0,sentimentHistoryController=null,sentimentHistoryGeneration=0;
 function showSectorMetricUnavailable(metric=sectorMetric){
  const root=$("#market-sector-body");
  if(root)tableMessage(root,"板块资金净流入需要真实板块级资金流接口，当前尚未接入；不会用成交额替代资金净流入。");
  badge("market-sector-status","接口待接入","warning");
  meta("market-sector-meta",["维度 资金净流入","当前为能力占位，不代表没有符合条件的板块"]);
  qualityReasons("market-sector-reasons",[]);
  setRadarFocus({label:"行业资金 · 接口待接入",title:"板块级资金流尚未接入",code:"不会用成交额替代资金净流入",value:"—",detail:"当前为能力占位，不代表没有符合条件的板块",time:"—"});
 }
 function safeOverviewUi(operation){try{operation();return true;}catch{return false;}}
 function safeOverviewError(error){try{return errorMessage(error);}catch{return "未知异常";}}
 function cancel(key){const controller=controllers[key];delete controllers[key];generation[key]++;try{controller?.abort();}catch{}}
 async function load(key){
  let seq=null,settings=null,ctl=null;
  try{
   cancel(key);seq=generation[key];settings=typeof getSettings==="function"?getSettings():null;
   if(key==="sectors"&&sectorMetric==="flow"){showSectorMetricUnavailable();return "unsupported";}
   ctl=new AbortController();controllers[key]=ctl;pending(key,"正在读取…","pending");
   let data;
   if(key==="indices")data=await getMarketIndices(settings,ctl.signal);
   else if(key==="breadth")data=await getMarketBreadth(settings,ctl.signal);
   else if(key==="sectors")data=await getMarketSectors(settings,{type:sectorType,limit:sectorLimit,direction:sectorDirection,sortBy:sectorMetricSortBy(sectorMetric),signal:ctl.signal});
   else if(key==="pool")data=await getMarketLimitPool(settings,{type:poolType,limit:poolLimit,date:poolDate,signal:ctl.signal});
   else if(key==="hot")data=await getMarketHotStocks(settings,{type:hotType,limit:hotLimit,signal:ctl.signal});
   else if(key==="news")data=await listNewsEvidence(settings,{page_size:20,filters:{}},ctl.signal);
   else return "failed";
   if(ctl.signal.aborted||generation[key]!==seq)return "cancelled";
   if(key==="indices")renderIndices(data);else if(key==="breadth")renderBreadth(data);else if(key==="sectors")renderSectors(data,sectorMetric,sectorDirection,sectorLimit);else if(key==="pool")renderPool(data,poolLimit);else if(key==="hot")renderHotStocks(data,hotLimit);else renderNews(data);
   return "received";
  }catch(error){
   if(ctl?.signal.aborted||(seq!==null&&generation[key]!==seq))return "cancelled";
   safeOverviewUi(()=>pending(key,safeOverviewError(error),"error"));
   const status=Number(error?.status);
   if(status===404)return "unsupported";if(status===503)return "provider_unavailable";
   if(status===401||status===403)return "auth_failed";
   return "failed";
  }finally{
   if(seq!==null&&generation[key]===seq)safeOverviewUi(()=>{if(controllers[key]===ctl)delete controllers[key];});
  }
 }
 async function refresh(keys=KEYS,statusSelector="#market-overview-updated"){
  const requested=Array.isArray(keys)?keys.filter(key=>KEYS.includes(key)):KEYS;
  const currentGeneration=(refreshGenerations[statusSelector]||0)+1;
  refreshGenerations[statusSelector]=currentGeneration;
  let status=null,settings=null;
  try{
   settings=typeof getSettings==="function"?getSettings():null;
   safeOverviewUi(()=>{status=$(statusSelector);if(status)status.textContent="正在刷新市场模块…";});
   const outcomes=await Promise.all(requested.map(load));
   if(currentGeneration!==refreshGenerations[statusSelector])return outcomes;
   safeOverviewUi(()=>{if(status)status.textContent=summarizeMarketOverviewRefresh(outcomes);});
   return outcomes;
  }catch(error){
   if(currentGeneration!==refreshGenerations[statusSelector])return [];
   const message="市场模块刷新失败："+safeOverviewError(error);
   safeOverviewUi(()=>{if(!status)status=$(statusSelector);if(status)status.textContent=message;});
   return [];
  }
 }
 function syncPressed(selector,datasetKey,value) {
  document.querySelectorAll(selector).forEach(item=>item.setAttribute("aria-pressed",String(item.dataset[datasetKey]===value)));
 }
 function syncSelect(selector,value) {
  const node=$(selector);
  if(node&&node.value!==value)node.value=value;
 }
 function setRadarDimension(next,reload=true) {
  radarDimension=["sector","flow","pool","hot"].includes(next)?next:"sector";
  syncPressed("[data-radar-dimension]","radarDimension",radarDimension);
  const activePanel=["sector","flow"].includes(radarDimension)?"sector":radarDimension;
  document.querySelectorAll("[data-radar-panel]").forEach(panel=>{panel.hidden=panel.dataset.radarPanel!==activePanel;});
  if(!reload)return;
  if(radarDimension==="sector"||radarDimension==="flow"){
   sectorType="industry";sectorMetric=radarDimension==="flow"?"flow":"change";
   syncSelect("#market-sector-type",sectorType);syncSelect("#market-sector-metric",sectorMetric);
   void load("sectors");
  }else if(radarDimension==="pool")void load("pool");
  else void load("hot");
 }
 function invalidateSentimentHistory(message="查询条件已变化，旧的历史情绪请求已取消；请重新读取。") {
  sentimentHistoryGeneration++;
  try{sentimentHistoryController?.abort();}catch{}
  sentimentHistoryController=null;
  const button=$("#load-market-sentiment-history");
  if(button){button.disabled=false;button.textContent="读取历史";}
  const status=$("#market-sentiment-history-status");
  if(status)status.textContent=message;
  const body=$("#market-sentiment-history-body");
  if(body){body.replaceChildren();const row=document.createElement("tr"),cell=el("td","table-empty",message);cell.colSpan=9;row.append(cell);body.append(row);}
  meta("market-sentiment-history-meta",[]);
  renderSentimentReference([]);
 }
 function invalidateCapitalFlow(statusMessage,bodyMessage=statusMessage){
  capitalFlowGeneration++;
  try{capitalFlowController?.abort();}catch{}
  capitalFlowController=null;
  safeOverviewUi(()=>{
   const status=$("#market-capital-flow-status"),body=$("#market-capital-flow-body"),button=$("#load-market-capital-flow");
   if(status){status.textContent=statusMessage;status.className="availability-pill is-readonly";}
   if(button){button.disabled=false;button.textContent="读取历史资金流";}
   if(body)tableMessage(body,bodyMessage,9);
   meta("market-capital-flow-meta",[]);qualityReasons("market-capital-flow-reasons",[]);renderFlowReference([]);renderMarketCapitalFlowChart([]);
  });
 }
 function invalidateConnection(){
  Object.keys(refreshGenerations).forEach(selector=>{refreshGenerations[selector]+=1;});
  KEYS.forEach(key=>{
   safeOverviewUi(()=>cancel(key));
   safeOverviewUi(()=>pending(key,"行情连接配置已变更，旧结果已清除，请重新刷新。","warning"));
  });
  invalidateCapitalFlow("连接已变更","行情连接配置已变更，请重新读取市场资金流。");
  invalidateSentimentHistory("行情连接配置已变更，旧的历史情绪请求已取消；请使用新配置重新读取。");
  ["#market-overview-updated","#market-data-updated"].forEach(selector=>safeOverviewUi(()=>{
   const node=$(selector);if(node)node.textContent="行情连接配置已变更，旧结果已清除，请重新刷新市场模块。";
  }));
 }

 $("#refresh-market-overview")?.addEventListener("click",()=>{void refresh(["indices","breadth"],"#market-overview-updated");});
 $("#refresh-market-data")?.addEventListener("click",()=>{void refresh(["sectors","pool","hot"],"#market-data-updated");});
 document.querySelectorAll("[data-radar-dimension]").forEach(button=>button.addEventListener("click",()=>setRadarDimension(button.dataset.radarDimension)));
 setRadarDimension("sector",false);
 const sectorTypeControl=$("#market-sector-type");
 sectorTypeControl?.addEventListener("change",event=>{sectorType=event.target.value==="concept"?"concept":"industry";syncSelect("#market-sector-type",sectorType);void load("sectors");});
 const sectorMetricControl=$("#market-sector-metric");
 sectorMetricControl?.addEventListener("change",event=>{sectorMetric=["change","amount","five-day","flow"].includes(event.target.value)?event.target.value:"change";syncSelect("#market-sector-metric",sectorMetric);radarDimension=sectorMetric==="flow"?"flow":"sector";syncPressed("[data-radar-dimension]","radarDimension",radarDimension);void load("sectors");});
 const sectorDirectionControl=$("#market-sector-direction");
 sectorDirectionControl?.addEventListener("change",event=>{sectorDirection=event.target.value==="down"?"down":"up";syncSelect("#market-sector-direction",sectorDirection);void load("sectors");});
 const sectorLimitControl=$("#market-sector-limit");
 sectorLimitControl?.addEventListener("change",event=>{const value=Number(event.target.value);sectorLimit=[10,20,50,100].includes(value)?value:10;if(sectorLimitControl.value!==String(sectorLimit))sectorLimitControl.value=String(sectorLimit);void load("sectors");});
 document.querySelectorAll("[data-pool-type]").forEach(button=>button.addEventListener("click",()=>{poolType=["up","down","broken"].includes(button.dataset.poolType)?button.dataset.poolType:"up";document.querySelectorAll("[data-pool-type]").forEach(item=>item.setAttribute("aria-pressed",String(item===button)));void load("pool");}));
 const poolLimitControl=$("#market-pool-limit");
 poolLimitControl?.addEventListener("change",event=>{const value=Number(event.target.value);poolLimit=[10,20,30,50,100].includes(value)?value:30;if(poolLimitControl.value!==String(poolLimit))poolLimitControl.value=String(poolLimit);void load("pool");});
 $("#market-pool-date")?.addEventListener("change",event=>{poolDate=String(event.target.value||"");void load("pool");});
 document.querySelectorAll("[data-hot-type]").forEach(button=>button.addEventListener("click",()=>{hotType=["popular","surge"].includes(button.dataset.hotType)?button.dataset.hotType:"popular";document.querySelectorAll("[data-hot-type]").forEach(item=>item.setAttribute("aria-pressed",String(item===button)));void load("hot");}));
 const hotLimitControl=$("#market-hot-stocks-limit");
 hotLimitControl?.addEventListener("change",event=>{const value=Number(event.target.value);hotLimit=[10,20,50,100].includes(value)?value:20;if(hotLimitControl.value!==String(hotLimit))hotLimitControl.value=String(hotLimit);void load("hot");});

 async function loadMarketCapitalFlow() {
  const status=$("#market-capital-flow-status"),body=$("#market-capital-flow-body");
  const start=$("#market-capital-flow-start")?.value||"",end=$("#market-capital-flow-end")?.value||"",button=$("#load-market-capital-flow");
  const rangeError=validateMarketDateRange(start,end,2000);
  if(rangeError){
   if(status){status.textContent=rangeError;status.className="availability-pill is-unavailable";}
   if(body)tableMessage(body,rangeError+" 本次未发起请求。",9);
   empty($("#market-capital-flow-chart"),rangeError+" 本次未发起请求。");
   meta("market-capital-flow-meta",[]);qualityReasons("market-capital-flow-reasons",[]);
   return;
  }
  const settings=typeof getSettings==="function"?getSettings():null;
  const sequence=++capitalFlowGeneration;
  try{capitalFlowController?.abort();}catch{}
  const controller=new AbortController();capitalFlowController=controller;
  if(button){button.disabled=true;button.textContent="读取中…";}
  if(status){status.textContent="正在读取市场级资金流…";status.className="availability-pill is-readonly";}
  if(body)tableMessage(body,"正在读取服务端市场级资金流历史…",9);
  empty($("#market-capital-flow-chart"),"正在读取市场级资金流历史…");
  meta("market-capital-flow-meta",[]);qualityReasons("market-capital-flow-reasons",[]);
  try{
   const data=await getMarketCapitalFlow(settings,{start,end,signal:controller.signal});
   if(controller.signal.aborted||sequence!==capitalFlowGeneration)return;
   renderMarketCapitalFlow(data);
  }catch(error){
   if(controller.signal.aborted||sequence!==capitalFlowGeneration)return;
   if(status){status.textContent=Number(error?.status)===503?"Provider 未启用或不可用":Number(error?.status)===502?"Provider 返回失败或无效数据":"读取失败";status.className="availability-pill is-unavailable";}
   if(body)tableMessage(body,"市场级资金流读取失败："+safeOverviewError(error),9);
   empty($("#market-capital-flow-chart"),"市场级资金流读取失败："+safeOverviewError(error));
   meta("market-capital-flow-meta",[]);qualityReasons("market-capital-flow-reasons",[]);
  }finally{
   if(sequence===capitalFlowGeneration){
    if(capitalFlowController===controller)capitalFlowController=null;
    if(button){button.disabled=false;button.textContent="读取历史资金流";}
   }
  }
 }
 const defaultFlowRange = defaultMarketCapitalFlowDateRange();
 const flowStart=$("#market-capital-flow-start"),flowEnd=$("#market-capital-flow-end");
 if(flowStart&&!flowStart.value)flowStart.value=defaultFlowRange.start;
 if(flowEnd&&!flowEnd.value)flowEnd.value=defaultFlowRange.end;
 [flowStart,flowEnd].forEach(input=>input?.addEventListener("change",()=>{
  invalidateCapitalFlow("日期范围已变更","日期范围已变更，旧结果已清除，请重新读取市场资金流。");
 }));
 $("#load-market-capital-flow")?.addEventListener("click",()=>{void loadMarketCapitalFlow();});

 async function loadSentimentHistory() {
  const status=$("#market-sentiment-history-status");
  const body=$("#market-sentiment-history-body");
  const start=$("#market-sentiment-history-start")?.value || "";
  const end=$("#market-sentiment-history-end")?.value || "";
  const rangeError=validateMarketDateRange(start,end);
  if(rangeError){
   if(status)status.textContent=rangeError;
   if(body){body.replaceChildren();const row=document.createElement("tr"),cell=el("td","table-empty",rangeError+" 本次未发起请求。");cell.colSpan=9;row.append(cell);body.append(row);}
   meta("market-sentiment-history-meta",[]);
   return;
  }
  const settings=typeof getSettings==="function"?getSettings():null;
  const button=$("#load-market-sentiment-history");
  const sequence=++sentimentHistoryGeneration;
  try{sentimentHistoryController?.abort();}catch{}
  const controller=new AbortController();
  sentimentHistoryController=controller;
  if(button){button.disabled=true;button.textContent="读取中…";}
  try{
   if(status)status.textContent="正在读取已持久化的情绪快照…";
   const data=await getMarketSentimentHistory(settings,{start,end,limit:120,signal:controller.signal});
   if(!isCurrentSentimentHistoryRequest(sequence,sentimentHistoryGeneration,controller.signal))return;
   const items=Array.isArray(data?.items)?data.items:[];
   if(body){
    body.replaceChildren();
    if(!items.length){const row=document.createElement("tr"),cell=el("td","table-empty","该日期范围内没有已保存的情绪快照；不会用当前行情补造历史。");cell.colSpan=9;row.append(cell);body.append(row);}
    items.forEach(item=>{
     const row=document.createElement("tr");
     row.append(el("td","",item.trade_date||"未报告"));
     [count(item.advancing_count),count(item.declining_count),count(item.unchanged_count),
      formatMarketSentimentCount(item.limit_up_count,item.limit_up_count_is_lower_bound),
      formatMarketSentimentCount(item.limit_down_count,item.limit_down_count_is_lower_bound),
      formatMarketSentimentCount(item.broken_board_count,item.broken_board_count_is_lower_bound)
     ].forEach(value=>row.append(el("td","",value)));
     const qualityCell=el("td","market-sentiment-history-quality");
     const quality=["valid","degraded","stale","invalid","unknown"].includes(String(item.quality_status||"").toLowerCase())?String(item.quality_status).toLowerCase():"unknown";
     qualityCell.append(el("span","quality-pill quality-"+quality,qualityLabel(quality)));
     const evidence=[];
     if(item.covered_securities!==null&&item.covered_securities!==undefined&&item.total_securities!==null&&item.total_securities!==undefined)evidence.push("覆盖 "+count(item.covered_securities)+" / "+count(item.total_securities));
     if(item.provider_report_date)evidence.push("源端日期 "+item.provider_report_date);
     if(item.source)evidence.push("来源 "+item.source);
     if(item.source_version)evidence.push("版本 "+item.source_version);
     if(item.fetched_at)evidence.push("采集 "+formatDateTime(item.fetched_at));
     if(evidence.length)qualityCell.append(el("small","market-table-secondary",evidence.join(" · ")));
     const reasons=Array.isArray(item.quality_reasons)?item.quality_reasons.filter(value=>String(value??"").trim()):[];
     if(reasons.length){
      const details=el("details","market-quality-reasons"),summary=el("summary","","数据质量说明（"+reasons.length+"）"),list=el("ul");
      reasons.forEach(reason=>list.append(el("li","",reason)));
      details.append(summary,list);qualityCell.append(details);
     }
     row.append(qualityCell);
     const actions=el("td","market-date-drilldown-actions"),tradeDate=String(item.trade_date||"");
     if(isValidTradeDate(tradeDate)){
      [["pool","up","涨停池"],["pool","down","跌停池"],["pool","broken","炸板池"],["dragon-tiger","","龙虎榜"]].forEach(([target,type,label])=>{const action=el("button","button button-secondary market-stock-entry-action",label);action.type="button";action.dataset.marketDate=tradeDate;action.dataset.marketDateTarget=target;if(type)action.dataset.marketDateType=type;actions.append(action);});
     }else actions.textContent="日期未报告，无法联动";
     row.append(actions);body.append(row);
    });
   }
   if(status)status.textContent="已读取 "+items.length+"/"+count(data?.total)+" 条持久化快照";
   meta("market-sentiment-history-meta",["请求 "+(data?.start_date||start)+" 至 "+(data?.end_date||end),"数据条数 "+count(data?.total),"按服务端已保存记录展示"]);
   renderSentimentReference(items);
  }catch(error){
   if(!isCurrentSentimentHistoryRequest(sequence,sentimentHistoryGeneration,controller.signal))return;
   if(status)status.textContent="读取失败："+safeOverviewError(error);
   if(body){body.replaceChildren();const row=document.createElement("tr"),cell=el("td","table-empty","历史快照读取失败；请检查数据库历史存储与行情服务状态。");cell.colSpan=7;row.append(cell);body.append(row);}
  }finally{
   if(sequence===sentimentHistoryGeneration){
    if(sentimentHistoryController===controller)sentimentHistoryController=null;
    if(button){button.disabled=false;button.textContent="读取历史";}
   }
  }
 }
 ["#market-sentiment-history-start","#market-sentiment-history-end"].forEach(selector=>{
  $(selector)?.addEventListener("change",()=>invalidateSentimentHistory());
 });
 $("#load-market-sentiment-history")?.addEventListener("click",()=>{void loadSentimentHistory();});
 $("#market-sentiment-history-body")?.addEventListener("click",event=>{
  const button=event.target.closest("button[data-market-date-target]");if(!button)return;
  const date=String(button.dataset.marketDate||"");if(!isValidTradeDate(date))return;
  if(button.dataset.marketDateTarget==="pool"){
   poolDate=date;const dateInput=$("#market-pool-date");if(dateInput)dateInput.value=date;
   poolType=["up","down","broken"].includes(button.dataset.marketDateType)?button.dataset.marketDateType:"up";
   document.querySelectorAll("[data-pool-type]").forEach(item=>item.setAttribute("aria-pressed",String(item.dataset.poolType===poolType)));
   // V4.2 涨跌停池在热点雷达内；历史下钻必须同时切换到对应面板，不能只加载隐藏数据。
   setRadarDimension("pool",false);
   void load("pool");$("#market-lists-panel")?.scrollIntoView({behavior:"smooth",block:"start"});
  }else if(button.dataset.marketDateTarget==="dragon-tiger"){
   window.dispatchEvent(new CustomEvent("market-date-selected",{detail:{date}}));
   $("#market-activity-panel")?.scrollIntoView({behavior:"smooth",block:"start"});
  }
 });

 $("#market-hot-stocks-body")?.addEventListener("click",event=>{const button=event.target.closest("button[data-hot-symbol]");if(!button||!button.dataset.hotSymbol||typeof onSelectStock!=="function")return;const targetView=button.dataset.hotAction==="research"?"research":"stocks";onSelectStock({symbol:button.dataset.hotSymbol,name:button.dataset.hotName||button.dataset.hotSymbol},"人气/飙升榜",targetView);});
 $("#market-pool-body")?.addEventListener("click",event=>{const button=event.target.closest("button[data-pool-symbol]");if(!button||!button.dataset.poolSymbol||typeof onSelectStock!=="function")return;const targetView=button.dataset.poolAction==="research"?"research":"stocks";onSelectStock({symbol:button.dataset.poolSymbol,name:button.dataset.poolName||button.dataset.poolSymbol},"涨跌停池",targetView);});
 return {refresh,invalidateConnection};
}
