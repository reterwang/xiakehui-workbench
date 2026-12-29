ALTER TABLE mcp_endpoints
    DROP COLUMN IF EXISTS ask_plain_text,
    DROP COLUMN IF EXISTS ask_max_chars,
    DROP COLUMN IF EXISTS ask_min_chars,
    DROP COLUMN IF EXISTS ask_system_prompt;
