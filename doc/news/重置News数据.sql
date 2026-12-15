-- News 数据重置（仅在明确接受清空 News 历史数据时执行）
-- 不删除表、不修改 Migration；不影响 Data、Researchflow、Quant 等其他模块。
-- 执行前请先备份需要保留的数据。
-- 按外键依赖顺序删除，保留正常外键检查。

START TRANSACTION;

DELETE FROM news_version_availability_decisions;
DELETE FROM news_version_availability_evidence;
DELETE FROM news_item_versions;
DELETE FROM news_observations;
DELETE FROM news_identifiers;
DELETE FROM news_evidence_snapshots;
DELETE FROM news_current_policy_versions;
DELETE FROM news_policy_versions;
DELETE FROM news_items;

COMMIT;
