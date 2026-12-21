// 报告引用关系索引：仅使用服务端明确返回的 Evidence 引用建立关联。
export function buildReportReferenceIndex({ newsItems = [], newsClaims = [] }) {
  const newsByEvidenceRef = new Map();
  for (const item of newsItems) {
    const ref = item?.evidence_id;
    if (typeof ref !== "string" || !ref) continue;
    const matches = newsByEvidenceRef.get(ref) || [];
    matches.push(item);
    newsByEvidenceRef.set(ref, matches);
  }
  const claimsByEvidenceRef = new Map();
  for (const claim of newsClaims) {
    const refs = [...(claim?.supporting_evidence_refs || []), ...(claim?.contradicting_evidence_refs || [])];
    for (const ref of new Set(refs)) {
      const matches = claimsByEvidenceRef.get(ref) || [];
      matches.push(claim);
      claimsByEvidenceRef.set(ref, matches);
    }
  }
  return { newsByEvidenceRef, claimsByEvidenceRef };
}
