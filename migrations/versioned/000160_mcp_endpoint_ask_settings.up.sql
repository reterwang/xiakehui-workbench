-- Migration: 000160_mcp_endpoint_ask_settings
DO $$ BEGIN RAISE NOTICE '[Migration 000160] Adding ask prompt, length bounds, and plain text output settings to mcp_endpoints'; END $$;

ALTER TABLE mcp_endpoints
    ADD COLUMN IF NOT EXISTS ask_system_prompt TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS ask_min_chars INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS ask_max_chars INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS ask_plain_text BOOLEAN NOT NULL DEFAULT false;

COMMENT ON COLUMN mcp_endpoints.ask_system_prompt IS 'Optional endpoint-level system prompt appended at the final answer stage for the ask tool';
COMMENT ON COLUMN mcp_endpoints.ask_min_chars IS 'Optional minimum answer length in Unicode characters for the ask tool (0 disables)';
COMMENT ON COLUMN mcp_endpoints.ask_max_chars IS 'Optional maximum answer length in Unicode characters for the ask tool (0 disables)';
COMMENT ON COLUMN mcp_endpoints.ask_plain_text IS 'When true, disable inline citations and return plain answer text without Sources/session_id suffix in MCP text content';
