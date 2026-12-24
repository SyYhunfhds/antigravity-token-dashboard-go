-- Antigravity Token Dashboard SQLite Schema (for gf gen dao)

-- 1. Team Usage local profile table (~/.antigravity-token-dashboard/team-usage.db)
CREATE TABLE IF NOT EXISTS profile (
    slot INTEGER PRIMARY KEY CHECK(slot = 1),
    secret TEXT NOT NULL,
    nickname TEXT NOT NULL,
    color TEXT,
    team_group TEXT
);

-- 2. Antigravity Conversation Summaries (~/.gemini/antigravity/conversation_summaries.db)
CREATE TABLE IF NOT EXISTS conversation_summaries (
    conversation_id TEXT PRIMARY KEY,
    title TEXT NOT NULL DEFAULT '',
    preview TEXT NOT NULL DEFAULT '',
    step_count INTEGER NOT NULL DEFAULT 0,
    last_modified_time DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    workspace_uris TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT '',
    project_id TEXT NOT NULL DEFAULT '',
    agent_name TEXT NOT NULL DEFAULT '',
    parent_conversation_id TEXT NOT NULL DEFAULT '',
    nesting_depth INTEGER NOT NULL DEFAULT 0
);

-- 3. Antigravity Conversation Steps (~/.gemini/antigravity/conversations/*.db)
CREATE TABLE IF NOT EXISTS steps (
    idx INTEGER PRIMARY KEY,
    step_type INTEGER NOT NULL DEFAULT 0,
    status INTEGER NOT NULL DEFAULT 0,
    has_subtrajectory NUMERIC NOT NULL DEFAULT 0,
    metadata BLOB,
    error_details BLOB,
    permissions BLOB,
    task_details BLOB,
    render_info BLOB,
    step_payload BLOB,
    step_format INTEGER NOT NULL DEFAULT 0
);

-- 4. Antigravity Generation Metadata (~/.gemini/antigravity/conversations/*.db)
CREATE TABLE IF NOT EXISTS gen_metadata (
    idx INTEGER PRIMARY KEY,
    data BLOB,
    size INTEGER NOT NULL DEFAULT 0
);

-- 5. Antigravity Trajectory Metadata Blob (~/.gemini/antigravity/conversations/*.db)
CREATE TABLE IF NOT EXISTS trajectory_metadata_blob (
    id TEXT PRIMARY KEY DEFAULT 'main',
    data BLOB
);
