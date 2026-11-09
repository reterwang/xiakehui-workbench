-- 保留审核记录；未发布候选退出官方版本历史，避免被误读或占用后续版本号。
CREATE TABLE wiki_review_retired_archive (LIKE wiki_page_revisions INCLUDING ALL);
INSERT INTO wiki_review_retired_archive SELECT * FROM wiki_page_revisions WHERE review_state <> '';
DELETE FROM wiki_page_revisions WHERE review_state NOT IN ('', 'approved');
-- 已发布页面、原文、图谱和索引均不修改；旧审核字段及资料库表保留。
