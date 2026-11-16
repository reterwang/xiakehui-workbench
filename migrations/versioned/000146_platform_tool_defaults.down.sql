-- 保留共享记录与原发起者，回退后重新按双方成员关系判断可用性。
ALTER TABLE tool_shares DROP COLUMN is_platform_default;
DROP TABLE platform_tool_sources;
