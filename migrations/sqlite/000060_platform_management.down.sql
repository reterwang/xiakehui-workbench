-- 保留历史模型绑定；降级前需另行核对跨空间引用。
DROP TABLE IF EXISTS platform_model_defaults;
ALTER TABLE models DROP COLUMN enabled;
