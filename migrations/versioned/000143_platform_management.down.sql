-- 保留历史模型绑定；降级前需另行核对已跨空间使用的模型引用。
DROP TABLE IF EXISTS platform_model_defaults;
ALTER TABLE models DROP COLUMN IF EXISTS enabled;
