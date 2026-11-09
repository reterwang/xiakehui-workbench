-- 保留审核记录；未发布候选不进入官方版本历史。
CREATE TABLE wiki_review_retired_archive AS SELECT * FROM wiki_page_revisions WHERE review_state <> '';
DELETE FROM wiki_page_revisions WHERE review_state NOT IN ('', 'approved');
